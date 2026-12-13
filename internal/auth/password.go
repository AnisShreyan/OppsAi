package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"

	"golang.org/x/crypto/argon2"
)

const passwordParameters = "$argon2id$v=19$m=65536,t=3,p=1$"
const dummyHash = passwordParameters + "AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{2,63}$`)

func ValidateUsername(username string) error {
	if !usernamePattern.MatchString(username) {
		return errors.New("username must be 3–64 letters, numbers, dots, underscores or hyphens and start with a letter or number")
	}
	return nil
}

func ValidatePassword(password string) error {
	if len(password) < 12 || len(password) > 1024 {
		return errors.New("password must be 12–1024 bytes")
	}
	return nil
}

func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, 3, 64*1024, 1, 32)
	return passwordParameters + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(hash), nil
}

func verifyPassword(encoded, password string) bool {
	if !strings.HasPrefix(encoded, passwordParameters) || len(password) > 1024 {
		return false
	}
	saltText, hashText, ok := strings.Cut(strings.TrimPrefix(encoded, passwordParameters), "$")
	if !ok {
		return false
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(saltText)
	hash, hashErr := base64.RawStdEncoding.DecodeString(hashText)
	if saltErr != nil || hashErr != nil || len(salt) != 16 || len(hash) != 32 {
		return false
	}
	return subtle.ConstantTimeCompare(hash, argon2.IDKey([]byte(password), salt, 3, 64*1024, 1, 32)) == 1
}
