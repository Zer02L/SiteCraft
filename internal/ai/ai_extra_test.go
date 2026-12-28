package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMaskPII_PhonesAndEmails(t *testing.T) {
	if got := MaskPII(""); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}

	input := "Клиент: +7 (999) 123-45-67, запасной 89997654321, почта ivan.petrov@example.com и ab@test.ru"
	masked := MaskPII(input)

	if strings.Contains(masked, "123-45-67") || strings.Contains(masked, "7654321") {
		t.Fatalf("phone digits leaked in %q", masked)
	}
	if !strings.Contains(masked, "+7 (999) ***-45-67") {
		t.Fatalf("expected masked first phone, got %q", masked)
	}
	if strings.Contains(masked, "ivan.petrov@example.com") {
		t.Fatalf("email leaked in %q", masked)
	}
	if !strings.Contains(masked, "i***v@example.com") {
		t.Fatalf("expected masked long email, got %q", masked)
	}
	if !strings.Contains(masked, "**@test.ru") {
		t.Fatalf("expected masked short email, got %q", masked)
	}
}

func TestCryptoRoundTrip(t *testing.T) {
	t.Setenv("SITECRAFT_SECRET_KEY", "test-master-secret-key-32-chars!!")
	SetKeyDir(t.TempDir())

	plain := "sk-live-secret-token-12345"
	enc, err := Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if enc == plain || enc == "" {
		t.Fatalf("expected encrypted ciphertext, got %q", enc)
	}

	dec, err := Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if dec != plain {
		t.Fatalf("expected %q, got %q", plain, dec)
	}
}

func TestHandleOpenAPI(t *testing.T) {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "https://example.com/api/v1/agent/openapi.json", nil)
	rr := httptest.NewRecorder()
	HandleOpenAPI(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	var doc map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &doc); err != nil {
		t.Fatalf("invalid openapi json: %v", err)
	}
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("expected openapi 3.1.0, got %v", doc["openapi"])
	}
}

func TestGeminiClient_SendsAPIKeyInHeader(t *testing.T) {
	const secretKey = "AIzaSecretHeaderKeyTest"
	var gotHeader, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("x-goog-api-key")
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	}))
	defer srv.Close()

	client := NewGeminiClient(srv.URL, secretKey, "gemini-2.0-flash", srv.Client())
	got, err := client.GenerateContent(context.Background(), "hello", GenerateOpts{})
	if err != nil {
		t.Fatalf("GenerateContent failed: %v", err)
	}
	if got != "ok" {
		t.Fatalf("expected 'ok', got %q", got)
	}
	if gotHeader != secretKey {
		t.Errorf("expected x-goog-api-key header %q, got %q", secretKey, gotHeader)
	}
	if strings.Contains(gotQuery, secretKey) || strings.Contains(gotQuery, "key=") {
		t.Errorf("API key must not appear in URL query: %q", gotQuery)
	}
}
