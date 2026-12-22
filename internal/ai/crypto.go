package ai

import "sitecraft/internal/secrets"

// SetKeyDir sets the directory used to persist the per-instance master key file
// when SITECRAFT_SECRET_KEY is not configured.
func SetKeyDir(dir string) {
	secrets.SetKeyDir(dir)
}

// Encrypt encrypts plaintext using AES-256-GCM via internal/secrets.
func Encrypt(plaintext string) (string, error) {
	return secrets.Encrypt(plaintext)
}

// Decrypt decrypts an AES-256-GCM encrypted string via internal/secrets.
func Decrypt(ciphertext string) (string, error) {
	return secrets.Decrypt(ciphertext)
}
