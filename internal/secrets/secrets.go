package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const (
	encPrefix                 = "enc:v1:"
	masterKeyFile             = ".sitecraft_master.key"
	minProductionSecretKeyLen = 32
)

var (
	masterKeyMu      sync.Mutex
	configuredKeyDir string
	ephemeralTestKey []byte
)

// SetKeyDir sets the directory used to persist the per-instance master key file
// when SITECRAFT_SECRET_KEY is not configured (primarily for non-production instances and tests).
func SetKeyDir(dir string) {
	masterKeyMu.Lock()
	defer masterKeyMu.Unlock()
	configuredKeyDir = strings.TrimSpace(dir)
}

// IsProductionEnv reports whether the process runs in production mode.
func IsProductionEnv() bool {
	return strings.EqualFold(os.Getenv("APP_ENV"), "production") ||
		strings.EqualFold(os.Getenv("SITECRAFT_ENV"), "production")
}

// getMasterKey resolves a 32-byte AES-256 key from environment variables or a per-instance key file.
func getMasterKey() ([]byte, error) {
	seed := strings.TrimSpace(os.Getenv("SITECRAFT_SECRET_KEY"))
	if seed == "" {
		seed = strings.TrimSpace(os.Getenv("ADMIN_SECRET_KEY"))
	}
	if seed != "" {
		if IsProductionEnv() && len(seed) < minProductionSecretKeyLen {
			return nil, fmt.Errorf("SITECRAFT_SECRET_KEY must be at least %d characters in production", minProductionSecretKeyLen)
		}
		hash := sha256.Sum256([]byte(seed))
		return hash[:], nil
	}

	if IsProductionEnv() {
		return nil, errors.New("SITECRAFT_SECRET_KEY environment variable is required in production")
	}

	masterKeyMu.Lock()
	defer masterKeyMu.Unlock()

	keyDir := configuredKeyDir
	if keyDir == "" {
		keyDir = strings.TrimSpace(os.Getenv("SITECRAFT_DATA_DIR"))
	}
	if keyDir == "" {
		if testing.Testing() {
			if len(ephemeralTestKey) != 32 {
				buf := make([]byte, 32)
				if _, err := io.ReadFull(rand.Reader, buf); err != nil {
					return nil, fmt.Errorf("failed to generate ephemeral test key: %w", err)
				}
				ephemeralTestKey = buf
			}
			out := make([]byte, 32)
			copy(out, ephemeralTestKey)
			return out, nil
		}
		keyDir = "data"
	}

	return loadOrCreateInstanceKey(filepath.Join(keyDir, masterKeyFile))
}

func loadOrCreateInstanceKey(keyPath string) ([]byte, error) {
	cleanPath := filepath.Clean(keyPath)
	if raw, err := os.ReadFile(cleanPath); err == nil { //nolint:gosec // G703: server-controlled data directory key file
		key, decErr := hex.DecodeString(strings.TrimSpace(string(raw)))
		if decErr != nil || len(key) != 32 {
			return nil, fmt.Errorf("invalid master key file %s", keyPath)
		}
		return key, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed to read master key file: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(cleanPath), 0o700); err != nil { //nolint:gosec // G703: server-controlled data directory key file
		return nil, fmt.Errorf("failed to create key directory: %w", err)
	}

	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("failed to generate master key: %w", err)
	}

	f, err := os.OpenFile(cleanPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G703: server-controlled data directory key file
	if err != nil {
		if os.IsExist(err) {
			raw, readErr := os.ReadFile(cleanPath) //nolint:gosec // G703: server-controlled data directory key file
			if readErr != nil {
				return nil, fmt.Errorf("failed to read existing master key: %w", readErr)
			}
			existing, decErr := hex.DecodeString(strings.TrimSpace(string(raw)))
			if decErr != nil || len(existing) != 32 {
				return nil, fmt.Errorf("invalid existing master key file %s", keyPath)
			}
			return existing, nil
		}
		return nil, fmt.Errorf("failed to create master key file: %w", err)
	}
	defer f.Close()

	if _, err := f.WriteString(hex.EncodeToString(key) + "\n"); err != nil {
		return nil, fmt.Errorf("failed to write master key file: %w", err)
	}
	return key, nil
}

// Encrypt encrypts plaintext using AES-256-GCM and returns a base64 string with prefix "enc:v1:".
// Empty strings and values already prefixed with "enc:v1:" are returned unchanged.
func Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if strings.HasPrefix(plaintext, encPrefix) {
		return plaintext, nil
	}

	key, err := getMasterKey()
	if err != nil {
		return "", err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, aesGCM.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	ciphertext := aesGCM.Seal(nonce, nonce, []byte(plaintext), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(ciphertext), nil
}

// Decrypt decrypts an AES-256-GCM encrypted string.
// Values without the "enc:v1:" prefix are returned raw for backward compatibility with legacy plaintext values.
func Decrypt(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if !strings.HasPrefix(ciphertext, encPrefix) {
		return ciphertext, nil
	}

	raw := strings.TrimPrefix(ciphertext, encPrefix)
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", err
	}

	key, err := getMasterKey()
	if err != nil {
		return "", err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonceSize := aesGCM.NonceSize()
	if len(data) < nonceSize {
		return "", errors.New("ciphertext too short")
	}

	nonce, encryptedMessage := data[:nonceSize], data[nonceSize:]
	plaintext, err := aesGCM.Open(nil, nonce, encryptedMessage, nil)
	if err != nil {
		return "", err
	}

	return string(plaintext), nil
}

// DeriveSubkey derives a domain-separated 32-byte key from the master key using HMAC-SHA256.
func DeriveSubkey(purpose string) ([]byte, error) {
	master, err := getMasterKey()
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, master)
	_, _ = mac.Write([]byte("sitecraft:subkey:" + purpose))
	return mac.Sum(nil), nil
}

// SignToken signs payload under a domain-separated purpose key and returns a base64url HMAC-SHA256 signature.
func SignToken(purpose, payload string) (string, error) {
	subkey, err := DeriveSubkey(purpose)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, subkey)
	_, _ = mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// VerifyToken verifies a base64url HMAC-SHA256 signature using constant-time comparison.
func VerifyToken(purpose, payload, sig string) bool {
	if sig == "" {
		return false
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return false
	}
	subkey, err := DeriveSubkey(purpose)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, subkey)
	_, _ = mac.Write([]byte(payload))
	return hmac.Equal(got, mac.Sum(nil))
}
