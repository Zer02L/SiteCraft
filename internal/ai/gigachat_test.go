package ai_test

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sitecraft/internal/ai"
)

func TestGigaChat_OAuthCachingAutoRefreshAndRetry(t *testing.T) {
	ai.ClearGigaChatTokenCache()
	t.Cleanup(ai.ClearGigaChatTokenCache)

	var oauthCalls atomic.Int32
	var chatCalls atomic.Int32
	var forceExpiredOnFirstCall atomic.Bool
	forceExpiredOnFirstCall.Store(true)

	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	oauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST for OAuth, got %s", r.Method)
		}
		if r.Header.Get("RqUID") == "" {
			t.Errorf("expected non-empty RqUID header")
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
			t.Errorf("expected Basic authorization header, got %q", r.Header.Get("Authorization"))
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("scope") != "GIGACHAT_API_PERS" {
			t.Errorf("expected scope GIGACHAT_API_PERS, got %q", r.FormValue("scope"))
		}

		n := oauthCalls.Add(1)
		tok := "giga-token-" + string(rune('0'+n))
		exp := now.Add(30 * time.Minute).UnixMilli()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"access_token": tok,
			"expires_at":   exp,
		})
	}))
	defer oauthSrv.Close()

	chatSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		callNum := chatCalls.Add(1)
		authHeader := r.Header.Get("Authorization")
		if callNum == 2 && forceExpiredOnFirstCall.Load() && authHeader == "Bearer giga-token-1" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"token expired"}`))
			return
		}
		if !strings.HasPrefix(authHeader, "Bearer giga-token-") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]string{"content": "Ответ от GigaChat: " + authHeader}},
			},
		})
	}))
	defer chatSrv.Close()

	client := ai.NewGigaChatClient(chatSrv.URL, "client_id:client_secret", "GigaChat-Pro", nil)
	client.SetAuthURL(oauthSrv.URL)
	client.SetClock(func() time.Time { return now })

	ctx := context.Background()

	// 1. First request exchanges OAuth token and uses token-1.
	res1, err := client.GenerateContent(ctx, "Привет", ai.GenerateOpts{})
	if err != nil {
		t.Fatalf("first GenerateContent failed: %v", err)
	}
	if !strings.Contains(res1, "giga-token-1") {
		t.Errorf("expected giga-token-1, got %q", res1)
	}
	if oauthCalls.Load() != 1 {
		t.Errorf("expected 1 OAuth call, got %d", oauthCalls.Load())
	}

	// 2. Second request returns 401 on cached token-1 -> invalidates, refreshes to token-2, and retries.
	res2, err := client.GenerateContent(ctx, "Повтор", ai.GenerateOpts{})
	if err != nil {
		t.Fatalf("second GenerateContent (401 retry) failed: %v", err)
	}
	if !strings.Contains(res2, "giga-token-2") {
		t.Errorf("expected refreshed giga-token-2, got %q", res2)
	}
	if oauthCalls.Load() != 2 {
		t.Errorf("expected 2 OAuth calls after 401 refresh, got %d", oauthCalls.Load())
	}

	// 3. Subsequent request within validity window reuses cached token-2 without OAuth call.
	res3, err := client.GenerateContent(ctx, "Кэш", ai.GenerateOpts{})
	if err != nil {
		t.Fatalf("third GenerateContent failed: %v", err)
	}
	if !strings.Contains(res3, "giga-token-2") {
		t.Errorf("expected cached giga-token-2, got %q", res3)
	}
	if oauthCalls.Load() != 2 {
		t.Errorf("expected OAuth calls to remain 2 on cache hit, got %d", oauthCalls.Load())
	}

	// 4. Advancing clock into 60s expiry buffer triggers automatic refresh before calling API.
	now = now.Add(29*time.Minute + 15*time.Second)
	res4, err := client.GenerateContent(ctx, "Обновление", ai.GenerateOpts{})
	if err != nil {
		t.Fatalf("fourth GenerateContent (proactive refresh) failed: %v", err)
	}
	if !strings.Contains(res4, "giga-token-3") {
		t.Errorf("expected proactively refreshed giga-token-3, got %q", res4)
	}
	if oauthCalls.Load() != 3 {
		t.Errorf("expected 3 OAuth calls after proactive refresh, got %d", oauthCalls.Load())
	}
}

func TestGigaChat_MinTsifryCustomCABundle(t *testing.T) {
	ai.ClearGigaChatTokenCache()
	t.Cleanup(ai.ClearGigaChatTokenCache)

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/oauth":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token": "ca-verified-token",
				"expires_at":   time.Now().Add(30 * time.Minute).UnixMilli(),
			})
		case "/chat/completions":
			if r.Header.Get("Authorization") != "Bearer ca-verified-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"choices": []map[string]interface{}{
					{"message": map[string]string{"content": "TLS OK"}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer tlsSrv.Close()

	caPath := filepath.Join(t.TempDir(), "mintsifry_ca.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: tlsSrv.Certificate().Raw,
	})
	if err := os.WriteFile(caPath, certPEM, 0600); err != nil {
		t.Fatalf("write CA bundle: %v", err)
	}

	tlsCfg, err := ai.BuildGigaChatTLSConfig(caPath, false)
	if err != nil {
		t.Fatalf("BuildGigaChatTLSConfig failed: %v", err)
	}
	if tlsCfg.InsecureSkipVerify {
		t.Errorf("expected InsecureSkipVerify=false when custom CA bundle is provided")
	}

	t.Setenv("GIGACHAT_CA_BUNDLE", caPath)
	t.Setenv("GIGACHAT_AUTH_URL", tlsSrv.URL+"/oauth")
	client := ai.NewGigaChatClient(tlsSrv.URL, "ZHVtbXk6a2V5", "GigaChat", nil)

	out, err := client.GenerateContent(context.Background(), "test TLS", ai.GenerateOpts{})
	if err != nil {
		t.Fatalf("GenerateContent via custom CA bundle failed: %v", err)
	}
	if out != "TLS OK" {
		t.Errorf("expected 'TLS OK', got %q", out)
	}
}
