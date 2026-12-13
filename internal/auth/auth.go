package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"time"
)

const cookieName = "__Host-oppsai"
const sessionDuration = 12 * time.Hour

var ErrCredentials = errors.New("invalid username or password")
var ErrBusy = errors.New("authentication is busy")
var ErrSession = errors.New("session expired or revoked")

type Service struct {
	db        *sql.DB
	hashSlots chan struct{}
}

func New(db *sql.DB) *Service { return &Service{db: db, hashSlots: make(chan struct{}, 2)} }

type Session struct {
	ID         string    `json:"-"`
	Username   string    `json:"username"`
	CSRF       string    `json:"csrf"`
	ExpiresAt  time.Time `json:"expiresAt"`
	Onboarding bool      `json:"onboarding"`
}

type SessionInfo struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Current   bool      `json:"current"`
}

func (s *Service) Initialized(ctx context.Context) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id=1)").Scan(&exists)
	return exists, err
}

func (s *Service) Setup(ctx context.Context, username, password string) (bool, error) {
	if err := ValidateUsername(username); err != nil {
		return false, err
	}
	if err := ValidatePassword(password); err != nil {
		return false, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx, "INSERT INTO users(id,username,password_hash) VALUES(1,?,?) ON CONFLICT(id) DO NOTHING", username, hash)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (s *Service) Reset(ctx context.Context, password string) error {
	if err := ValidatePassword(password); err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "UPDATE users SET password_hash=? WHERE id=1", hash)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("run setup before resetting the password")
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
		return err
	}
	return tx.Commit()
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func csrf(token string) string { return digest("oppsai-csrf:" + token) }

func (s *Service) Login(ctx context.Context, username, password string) (string, Session, error) {
	select {
	case s.hashSlots <- struct{}{}:
		defer func() { <-s.hashSlots }()
	default:
		return "", Session{}, ErrBusy
	}
	var user, hash string
	err := s.db.QueryRowContext(ctx, "SELECT username,password_hash FROM users WHERE id=1").Scan(&user, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", Session{}, err
	}
	matched := err == nil && subtle.ConstantTimeCompare([]byte(user), []byte(username)) == 1
	if !matched {
		hash = dummyHash
	}
	if !verifyPassword(hash, password) || !matched {
		return "", Session{}, ErrCredentials
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", Session{}, err
	}
	defer tx.Rollback()
	var unchanged bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id=1 AND password_hash=? AND username=?)", hash, user).Scan(&unchanged); err != nil {
		return "", Session{}, err
	}
	if !unchanged {
		return "", Session{}, ErrCredentials
	}
	token, session, err := insertSession(ctx, tx, user)
	if err != nil {
		return "", Session{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", Session{}, err
	}
	return token, session, nil
}

func insertSession(ctx context.Context, tx *sql.Tx, username string) (string, Session, error) {
	token, id := rand.Text(), rand.Text()
	now := time.Now().UTC().Truncate(time.Second)
	session := Session{ID: id, Username: username, CSRF: csrf(token), ExpiresAt: now.Add(sessionDuration)}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at<=? OR id IN (SELECT id FROM sessions ORDER BY created_at DESC,id DESC LIMIT -1 OFFSET 63)", now.Unix()); err != nil {
		return "", Session{}, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT onboarding FROM settings WHERE singleton=1").Scan(&session.Onboarding); err != nil {
		return "", Session{}, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO sessions (id,token_hash,csrf_hash,user_id,created_at,expires_at) VALUES(?,?,?,1,?,?)", id, digest(token), digest(session.CSRF), now.Unix(), session.ExpiresAt.Unix()); err != nil {
		return "", Session{}, err
	}
	return token, session, nil
}

func (s *Service) Lookup(r *http.Request) (Session, error) {
	cookie, err := r.Cookie(cookieName)
	if err != nil || len(cookie.Value) < 26 || len(cookie.Value) > 128 {
		return Session{}, ErrSession
	}
	var session Session
	var csrfHash string
	var expires int64
	err = s.db.QueryRowContext(r.Context(), "SELECT sessions.id,users.username,sessions.csrf_hash,sessions.expires_at,settings.onboarding FROM sessions JOIN users ON users.id=sessions.user_id JOIN settings ON settings.singleton=1 WHERE token_hash=? AND expires_at>?", digest(cookie.Value), time.Now().Unix()).
		Scan(&session.ID, &session.Username, &csrfHash, &expires, &session.Onboarding)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrSession
	}
	if err != nil {
		return Session{}, err
	}
	session.CSRF = csrf(cookie.Value)
	if subtle.ConstantTimeCompare([]byte(csrfHash), []byte(digest(session.CSRF))) != 1 {
		return Session{}, ErrSession
	}
	session.ExpiresAt = time.Unix(expires, 0).UTC()
	return session, nil
}

func CheckCSRF(session Session, provided string) bool {
	return len(provided) != 0 && subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(provided)) == 1
}

func SetCookie(w http.ResponseWriter, token string, session Session) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", Expires: session.ExpiresAt, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (s *Service) Revoke(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE id=?", id)
	return err
}

func (s *Service) List(ctx context.Context, current string) ([]SessionInfo, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,created_at,expires_at FROM sessions WHERE expires_at>? ORDER BY created_at DESC", time.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []SessionInfo{}
	for rows.Next() {
		var record SessionInfo
		var created, expires int64
		if err := rows.Scan(&record.ID, &created, &expires); err != nil {
			return nil, err
		}
		record.CreatedAt, record.ExpiresAt, record.Current = time.Unix(created, 0).UTC(), time.Unix(expires, 0).UTC(), record.ID == current
		result = append(result, record)
	}
	return result, rows.Err()
}

func (s *Service) Change(ctx context.Context, current Session, oldPassword, newPassword string) (string, Session, error) {
	if err := ValidatePassword(newPassword); err != nil {
		return "", Session{}, err
	}
	return s.change(ctx, current, oldPassword, current.Username, newPassword)
}

func (s *Service) Rename(ctx context.Context, current Session, password, username string) (string, Session, error) {
	if err := ValidateUsername(username); err != nil {
		return "", Session{}, err
	}
	return s.change(ctx, current, password, username, "")
}

func (s *Service) change(ctx context.Context, current Session, password, username, newPassword string) (string, Session, error) {
	select {
	case s.hashSlots <- struct{}{}:
		defer func() { <-s.hashSlots }()
	default:
		return "", Session{}, ErrBusy
	}
	var hash string
	if err := s.db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id=1").Scan(&hash); err != nil {
		return "", Session{}, err
	}
	if !verifyPassword(hash, password) {
		return "", Session{}, ErrCredentials
	}
	replacement := hash
	if newPassword != "" {
		var err error
		replacement, err = hashPassword(newPassword)
		if err != nil {
			return "", Session{}, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", Session{}, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "UPDATE users SET password_hash=?,username=? WHERE id=1 AND password_hash=? AND username=? AND EXISTS(SELECT 1 FROM sessions WHERE id=? AND expires_at>?)", replacement, username, hash, current.Username, current.ID, time.Now().Unix())
	if err != nil {
		return "", Session{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return "", Session{}, err
	}
	if n != 1 {
		return "", Session{}, ErrSession
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
		return "", Session{}, err
	}
	token, session, err := insertSession(ctx, tx, username)
	if err != nil {
		return "", Session{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", Session{}, err
	}
	return token, session, nil
}
