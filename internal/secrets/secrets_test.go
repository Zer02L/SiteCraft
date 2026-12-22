package secrets_test

import (
	"strings"
	"testing"

	"sitecraft/internal/secrets"
)

func TestEncryptDecryptRoundTripAndLegacyFallback(t *testing.T) {
	plain := "super-secret-bot-token:123456"
	enc, err := secrets.Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if !strings.HasPrefix(enc, "enc:v1:") {
		t.Fatalf("expected enc:v1: prefix, got %q", enc)
	}
	dec, err := secrets.Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if dec != plain {
		t.Fatalf("expected %q, got %q", plain, dec)
	}

	// Already encrypted stays unchanged
	enc2, err := secrets.Encrypt(enc)
	if err != nil || enc2 != enc {
		t.Fatalf("re-encrypting ciphertext should be idempotent, got %q (err=%v)", enc2, err)
	}

	// Legacy plaintext fallback
	raw, err := secrets.Decrypt("legacy-plaintext-value")
	if err != nil || raw != "legacy-plaintext-value" {
		t.Fatalf("expected legacy plaintext passthrough, got %q (err=%v)", raw, err)
	}
}

func TestSignAndVerifyToken(t *testing.T) {
	payload := "lead-123|cancel|1900000000"
	sig, err := secrets.SignToken("booking_action", payload)
	if err != nil {
		t.Fatalf("SignToken: %v", err)
	}
	if !secrets.VerifyToken("booking_action", payload, sig) {
		t.Fatalf("expected valid signature to pass")
	}
	if secrets.VerifyToken("booking_action", payload+"x", sig) {
		t.Fatalf("expected tampered payload to fail")
	}
	if secrets.VerifyToken("other_purpose", payload, sig) {
		t.Fatalf("expected wrong purpose to fail")
	}
	if secrets.VerifyToken("booking_action", payload, "invalid!") {
		t.Fatalf("expected malformed signature to fail")
	}
	if secrets.VerifyToken("booking_action", payload, "") {
		t.Fatalf("expected empty signature to fail")
	}
}
