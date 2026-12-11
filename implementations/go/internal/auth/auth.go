package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AnisShreyan/OppsAi/implementations/go/internal/database/queries"
	"golang.org/x/crypto/argon2"
)

const (
	setupLifetime    = 15 * time.Minute
	SessionLifetime  = 12 * time.Hour
	minPasswordBytes = 12
	MaxPasswordBytes = 256
	algorithm        = "$argon2id$v=19$m=19456,t=2,p=1$"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidSession     = errors.New("invalid session")
	ErrPermissionDenied   = errors.New("permission denied")
	ErrInvalidInput       = errors.New("use a username of 3–32 ASCII letters, digits, underscores or hyphens and a password of 12–256 bytes")
	ErrSetupComplete      = errors.New("setup is already complete")
	ErrSetupRequired      = errors.New("create the administrator with opps setup before resetting the password")
	ErrInvalidPassword    = fmt.Errorf("password must be valid UTF-8 and %d–%d bytes", minPasswordBytes, MaxPasswordBytes)
	errSessionAlreadyGone = errors.New("session no longer stored")
	usernamePattern       = regexp.MustCompile("^[a-zA-Z0-9_-]{3,32}$")
	encoding              = base64.RawStdEncoding
)

type Service struct {
	db    *sql.DB
	store *queries.Queries
}

func New(db *sql.DB) *Service {
	return &Service{db: db, store: queries.New(db)}
}

func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	count, err := s.store.SetupRequired(ctx)
	return count != 0, err
}

func (s *Service) IssueSetupToken(ctx context.Context) (string, error) {
	token := rand.Text()
	err := s.withAuthAudit(ctx, auditSetupTokenIssue, func(q *queries.Queries) error {
		rows, err := q.IssueSetupToken(ctx, queries.IssueSetupTokenParams{
			Digest: digest(token), ExpiresAt: time.Now().Add(setupLifetime).Unix(),
		})
		if err != nil {
			return err
		}
		if rows == 0 {
			return ErrSetupComplete
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) ValidateSetupToken(ctx context.Context, token string) error {
	if len(token) < 26 || len(token) > 128 {
		return s.auditDenial(ctx, auditAdministratorSetup, ErrInvalidCredentials)
	}

	valid, err := s.store.CheckSetupToken(ctx, queries.CheckSetupTokenParams{
		Digest: digest(token), Now: time.Now().Unix(),
	})
	if err != nil {
		return err
	}
	if valid == 0 {
		return s.auditDenial(ctx, auditAdministratorSetup, ErrInvalidCredentials)
	}
	return nil
}

func (s *Service) CreateAdministrator(ctx context.Context, token, username, password string) error {
	if !usernamePattern.MatchString(username) || !validPassword(password) {
		return s.auditDenial(ctx, auditAdministratorSetup, ErrInvalidInput)
	}
	if err := s.ValidateSetupToken(ctx, token); err != nil {
		return err
	}

	tokenDigest := digest(token)
	hash := hashPassword(password)
	return s.withAuthAudit(ctx, auditAdministratorSetup, func(q *queries.Queries) error {
		rows, err := q.ConsumeSetupToken(ctx, queries.ConsumeSetupTokenParams{
			Digest: tokenDigest, Now: time.Now().Unix(),
		})
		if err != nil {
			return err
		}
		if rows != 1 {
			return ErrInvalidCredentials
		}
		return q.CreateAdministrator(ctx, queries.CreateAdministratorParams{Username: username, PasswordHash: hash})
	})
}

func (s *Service) CompleteSetup(ctx context.Context, token string, role Role, discoverySources []string) error {
	if !role.Allows(FinishSetup) {
		return ErrPermissionDenied
	}
	var discovery sql.NullString
	if discoverySources != nil {
		encoded, err := json.Marshal(discoverySources)
		if err != nil {
			return err
		}
		discovery = sql.NullString{String: string(encoded), Valid: true}
	}
	rows, err := s.store.CompleteSetup(ctx, queries.CompleteSetupParams{
		Role: string(role), Digest: digest(token), DiscoverySources: discovery,
	})
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrInvalidSession
	}
	return nil
}

func (s *Service) ResetPassword(ctx context.Context, password string) error {
	if !validPassword(password) {
		return s.auditDenial(ctx, auditPasswordReset, ErrInvalidPassword)
	}
	hash := hashPassword(password)
	return s.replacePassword(ctx, auditPasswordReset, ErrSetupRequired, func(q *queries.Queries) (int64, error) {
		return q.UpdateAdministratorPassword(ctx, hash)
	})
}

func (s *Service) ChangePassword(ctx context.Context, token, currentPassword, newPassword string) error {
	if len(token) < 26 || len(token) > 128 {
		return s.auditDenial(ctx, auditPasswordChange, ErrInvalidSession)
	}
	sessionDigest := digest(token)
	credentials, err := s.store.SessionPasswordHash(ctx, queries.SessionPasswordHashParams{
		Digest: sessionDigest, ExpiresAt: time.Now().Unix(),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return s.auditDenial(ctx, auditPasswordChange, ErrInvalidSession)
	}
	if err != nil {
		return err
	}
	if !Role(credentials.Role).Allows(ChangeOwnPassword) {
		return ErrPermissionDenied
	}
	if !validPassword(newPassword) {
		return s.auditDenial(ctx, auditPasswordChange, ErrInvalidPassword)
	}
	if len(currentPassword) > MaxPasswordBytes || !verify(currentPassword, credentials.PasswordHash) {
		return s.auditDenial(ctx, auditPasswordChange, ErrInvalidCredentials)
	}

	newHash := hashPassword(newPassword)
	// Recheck the verified hash, role, and live session in the write transaction.
	return s.replacePassword(ctx, auditPasswordChange, ErrInvalidSession, func(q *queries.Queries) (int64, error) {
		return q.ChangeAdministratorPassword(ctx, queries.ChangeAdministratorPasswordParams{
			NewHash: newHash, CurrentHash: credentials.PasswordHash, Role: credentials.Role,
			Digest: sessionDigest, Now: time.Now().Unix(),
		})
	})
}

func (s *Service) replacePassword(ctx context.Context, action auditAction, noMatch error, update func(*queries.Queries) (int64, error)) error {
	return s.withAuthAudit(ctx, action, func(q *queries.Queries) error {
		rows, err := update(q)
		if err != nil {
			return fmt.Errorf("update administrator password: %w", err)
		}
		if rows == 0 {
			return noMatch
		}
		if err := q.DeleteAdministratorSessions(ctx); err != nil {
			return fmt.Errorf("revoke administrator sessions: %w", err)
		}
		return nil
	})
}

func (s *Service) Login(ctx context.Context, username, password string) (string, error) {
	if !usernamePattern.MatchString(username) || len(password) > MaxPasswordBytes {
		return "", s.auditDenial(ctx, auditLogin, ErrInvalidCredentials)
	}

	encoded, err := s.store.AdministratorPasswordHash(ctx, username)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if errors.Is(err, sql.ErrNoRows) {
		derive(password, make([]byte, 16))
		return "", s.auditDenial(ctx, auditLogin, ErrInvalidCredentials)
	}
	if !verify(password, encoded) {
		return "", s.auditDenial(ctx, auditLogin, ErrInvalidCredentials)
	}

	token := rand.Text()
	err = s.withAuthAudit(ctx, auditLogin, func(q *queries.Queries) error {
		now := time.Now()
		// A reset may commit while Argon2id runs. Insert only for the hash we verified.
		rows, err := q.CreateSession(ctx, queries.CreateSessionParams{
			Digest: digest(token), ExpiresAt: now.Add(SessionLifetime).Unix(), PasswordHash: encoded,
		})
		if err != nil {
			return err
		}
		if rows == 0 {
			return ErrInvalidCredentials
		}
		return q.DeleteExpiredSessions(ctx, now.Unix())
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) Session(ctx context.Context, token string) (Principal, error) {
	if len(token) < 26 || len(token) > 128 {
		return Principal{}, ErrInvalidSession
	}
	row, err := s.store.SessionPrincipal(ctx, queries.SessionPrincipalParams{
		Digest: digest(token), ExpiresAt: time.Now().Unix(),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Principal{}, ErrInvalidSession
	}
	if err != nil {
		return Principal{}, err
	}
	principal := Principal{Username: row.Username, Role: Role(row.Role), SetupComplete: row.SetupComplete == 1}
	if row.DiscoverySources.Valid {
		if err := json.Unmarshal([]byte(row.DiscoverySources.String), &principal.DiscoverySources); err != nil {
			return Principal{}, fmt.Errorf("read discovery preferences: %w", err)
		}
	}
	return principal, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if len(token) < 26 || len(token) > 128 {
		return nil
	}
	err := s.withAuthAudit(ctx, auditLogout, func(q *queries.Queries) error {
		rows, err := q.DeleteSession(ctx, digest(token))
		if err != nil {
			return err
		}
		if rows == 0 {
			return errSessionAlreadyGone
		}
		return nil
	})
	if errors.Is(err, errSessionAlreadyGone) {
		return nil
	}
	return err
}

func digest(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func validPassword(password string) bool {
	return len(password) >= minPasswordBytes && len(password) <= MaxPasswordBytes && utf8.ValidString(password)
}

func hashPassword(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	return algorithm + encoding.EncodeToString(salt) + "$" + encoding.EncodeToString(derive(password, salt))
}

func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19456, 1, 32)
}

func verify(password, encoded string) bool {
	fields, ok := strings.CutPrefix(encoded, algorithm)
	if !ok {
		return false
	}
	saltText, hashText, ok := strings.Cut(fields, "$")
	if !ok {
		return false
	}
	salt, saltErr := encoding.DecodeString(saltText)
	hash, hashErr := encoding.DecodeString(hashText)
	return saltErr == nil && hashErr == nil && len(salt) == 16 && len(hash) == 32 &&
		subtle.ConstantTimeCompare(derive(password, salt), hash) == 1
}
