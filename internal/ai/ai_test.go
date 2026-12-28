package ai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sitecraft/internal/ai"
	"sitecraft/internal/testutil"
)

func TestCrypto_EncryptDecrypt(t *testing.T) {
	plain := "sk-proj-super-secret-key-12345"

	encrypted, err := ai.Encrypt(plain)
	if err != nil {
		t.Fatalf("encryption failed: %v", err)
	}

	if !strings.HasPrefix(encrypted, "enc:v1:") {
		t.Fatalf("expected prefix 'enc:v1:', got: %s", encrypted)
	}

	decrypted, err := ai.Decrypt(encrypted)
	if err != nil {
		t.Fatalf("decryption failed: %v", err)
	}

	if decrypted != plain {
		t.Fatalf("expected %s, got %s", plain, decrypted)
	}

	// Plaintext backward compatibility test
	plainDecrypted, err := ai.Decrypt("raw-plain-key-without-prefix")
	if err != nil {
		t.Fatalf("decryption of plain text failed: %v", err)
	}
	if plainDecrypted != "raw-plain-key-without-prefix" {
		t.Fatalf("expected plain key unchanged, got %s", plainDecrypted)
	}
}

func TestPII_Masking_152FZ(t *testing.T) {
	tests := []struct {
		input    string
		contains string
	}{
		{
			input:    "Контакты клиента: +7 (999) 123-45-67 или 8 (916) 789-01-23",
			contains: "+7 (999) ***-45-67",
		},
		{
			input:    "Наш телефон 89991234567, пишите в WhatsApp",
			contains: "+7 (999) ***-45-67",
		},
		{
			input:    "Отправьте запрос на ivan.petrov@mail.ru или support@company.com",
			contains: "i***v@mail.ru",
		},
	}

	for _, tc := range tests {
		masked := ai.MaskPII(tc.input)
		if !strings.Contains(masked, tc.contains) {
			t.Errorf("MaskPII(%q) = %q, expected to contain %q", tc.input, masked, tc.contains)
		}
	}
}

func TestProviders_PresetFactory(t *testing.T) {
	presetOpenAI := ai.GetPreset("openai")
	if presetOpenAI.DefaultModel != "gpt-4o-mini" {
		t.Errorf("expected default model gpt-4o-mini, got %s", presetOpenAI.DefaultModel)
	}

	presetYandex := ai.GetPreset("yandex")
	if !presetYandex.Compliant152FZ {
		t.Errorf("expected Yandex to be 152-FZ compliant")
	}

	// Instantiate OpenAI provider
	p, err := ai.NewProvider(ai.Config{
		Provider: "openai",
		APIKey:   "dummy-key",
	})
	if err != nil {
		t.Fatalf("failed to create openai provider: %v", err)
	}
	if p.Name() != "openai" {
		t.Errorf("expected name openai, got %s", p.Name())
	}
}

func TestMCPServer_ProtocolAndDraftFirst(t *testing.T) {
	repo, _, _ := testutil.NewTestRepo(t)
	mcpServer := ai.NewMCPServer(repo, func(ctx context.Context) (ai.LLMProvider, error) {
		return nil, nil // Fallback SEO testing
	})

	// 1. Initialize
	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
	req := httptest.NewRequestWithContext(context.Background(), "POST", "/api/v1/mcp", bytes.NewBufferString(initReq))
	w := httptest.NewRecorder()
	mcpServer.HandleMessage(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var initResp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &initResp); err != nil {
		t.Fatalf("failed to parse JSON-RPC: %v", err)
	}
	res := initResp["result"].(map[string]interface{})
	if res["protocolVersion"] != "2024-11-05" {
		t.Errorf("expected protocolVersion 2024-11-05, got %v", res["protocolVersion"])
	}

	// 2. Tools List
	listReq := `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`
	req = httptest.NewRequestWithContext(context.Background(), "POST", "/api/v1/mcp", bytes.NewBufferString(listReq))
	w = httptest.NewRecorder()
	mcpServer.HandleMessage(w, req)

	if !strings.Contains(w.Body.String(), "sitecraft_create_article") {
		t.Errorf("expected tools list to contain sitecraft_create_article")
	}

	// 3. Tool Call: Create Article (Draft-First Verification)
	createReq := `{
		"jsonrpc": "2.0",
		"id": 3,
		"method": "tools/call",
		"params": {
			"name": "sitecraft_create_article",
			"arguments": {
				"title": "AI сгенерированная статья",
				"content": "<p>Текст статьи</p>",
				"slug": "ai-generated-article"
			}
		}
	}`
	req = httptest.NewRequestWithContext(context.Background(), "POST", "/api/v1/mcp", bytes.NewBufferString(createReq))
	w = httptest.NewRecorder()
	mcpServer.HandleMessage(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Draft-First") {
		t.Errorf("expected Draft-First notice in tool response: %s", w.Body.String())
	}

	// Verify article in DB is strictly draft (is_published = false)
	articles, err := repo.GetArticles(context.Background())
	if err != nil {
		t.Fatalf("failed to query articles: %v", err)
	}
	// Note: GetArticles returns published articles by default. If draft-first worked, it won't be returned by GetArticles!
	for _, a := range articles {
		if a.Slug == "ai-generated-article" {
			t.Fatalf("CRITICAL SECURITY VIOLATION: AI created article was automatically published!")
		}
	}

	// 4. Tool Call: Generate SEO
	seoReq := `{
		"jsonrpc": "2.0",
		"id": 4,
		"method": "tools/call",
		"params": {
			"name": "sitecraft_generate_seo",
			"arguments": {
				"text": "Ремонт стиральных машин в Москве с выездом мастера на дом. Гарантия 1 год."
			}
		}
	}`
	req = httptest.NewRequestWithContext(context.Background(), "POST", "/api/v1/mcp", bytes.NewBufferString(seoReq))
	w = httptest.NewRecorder()
	mcpServer.HandleMessage(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for SEO, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "title") || !strings.Contains(w.Body.String(), "description") {
		t.Errorf("expected SEO result with title and description: %s", w.Body.String())
	}

	// 5. Tool Call: Site Info (PII Masking verification)
	infoReq := `{
		"jsonrpc": "2.0",
		"id": 5,
		"method": "tools/call",
		"params": {
			"name": "sitecraft_get_site_info",
			"arguments": {}
		}
	}`
	req = httptest.NewRequestWithContext(context.Background(), "POST", "/api/v1/mcp", bytes.NewBufferString(infoReq))
	w = httptest.NewRecorder()
	mcpServer.HandleMessage(w, req)

	if !strings.Contains(w.Body.String(), "phone_masked") || !strings.Contains(w.Body.String(), "152-FZ") {
		t.Errorf("expected site info with 152-FZ masking: %s", w.Body.String())
	}
}

func TestOpenAPI_Specification(t *testing.T) {
	spec := ai.GenerateOpenAPISpec("https://sitecraft.example.com")
	if spec["openapi"] != "3.1.0" {
		t.Errorf("expected openapi 3.1.0, got %v", spec["openapi"])
	}
	paths := spec["paths"].(map[string]interface{})
	if _, ok := paths["/api/v1/agent/articles"]; !ok {
		t.Errorf("expected /api/v1/agent/articles path")
	}
}

func TestCrypto_ProductionRequiresSecretKey(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("SITECRAFT_SECRET_KEY", "")
	t.Setenv("ADMIN_SECRET_KEY", "")

	if _, err := ai.Encrypt("secret-payload"); err == nil {
		t.Fatalf("expected Encrypt to fail in production without SITECRAFT_SECRET_KEY")
	}

	t.Setenv("SITECRAFT_SECRET_KEY", "prod-master-secret-seed-32-chars!!")
	enc, err := ai.Encrypt("secret-payload")
	if err != nil {
		t.Fatalf("expected Encrypt to succeed with SITECRAFT_SECRET_KEY: %v", err)
	}
	dec, err := ai.Decrypt(enc)
	if err != nil || dec != "secret-payload" {
		t.Fatalf("Decrypt roundtrip failed: dec=%q err=%v", dec, err)
	}
}

func TestCrypto_InstanceKeyFile(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("SITECRAFT_SECRET_KEY", "")
	t.Setenv("ADMIN_SECRET_KEY", "")
	t.Cleanup(func() { ai.SetKeyDir("") })

	dir1 := t.TempDir()
	ai.SetKeyDir(dir1)
	enc, err := ai.Encrypt("instance-key-secret")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	keyPath := filepath.Join(dir1, ".sitecraft_master.key")
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("expected instance key file %s: %v", keyPath, err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("expected 0600 mode on %s, got %o", keyPath, info.Mode().Perm())
	}

	dec, err := ai.Decrypt(enc)
	if err != nil || dec != "instance-key-secret" {
		t.Fatalf("Decrypt with same key dir failed: dec=%q err=%v", dec, err)
	}

	// Different instance directory must generate a distinct key
	dir2 := t.TempDir()
	ai.SetKeyDir(dir2)
	if _, err := ai.Decrypt(enc); err == nil {
		t.Errorf("expected decryption with another instance's key file to fail")
	}
}

func TestMCPServer_AuthCheck(t *testing.T) {
	repo, _, _ := testutil.NewTestRepo(t)
	mcpServer := ai.NewMCPServer(repo, func(ctx context.Context) (ai.LLMProvider, error) {
		return nil, nil
	})
	mcpServer.SetAuthCheck(func(r *http.Request) bool {
		return r.Header.Get("Authorization") == "Bearer allow-me"
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	w := httptest.NewRecorder()
	mcpServer.HandleMessage(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when authCheck denies request, got %d", w.Code)
	}

	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	reqOK.Header.Set("Authorization", "Bearer allow-me")
	wOK := httptest.NewRecorder()
	mcpServer.HandleMessage(wOK, reqOK)
	if wOK.Code != http.StatusOK {
		t.Fatalf("expected 200 when authCheck allows request, got %d", wOK.Code)
	}
}
