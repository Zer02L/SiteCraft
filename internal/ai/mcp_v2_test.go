package ai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"sitecraft/internal/ai"
	"sitecraft/internal/models"
	"sitecraft/internal/testutil"
)

func callMCP(t *testing.T, srv *ai.MCPServer, authed bool, payload map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal rpc: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if authed {
		req.Header.Set("Authorization", "Bearer test-token")
	}
	rr := httptest.NewRecorder()
	srv.HandleMessage(rr, req)
	return rr
}

func mcpText(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			Contents []struct {
				Text string `json:"text"`
			} `json:"contents"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode mcp response %q: %v", rr.Body.String(), err)
	}
	if len(env.Result.Content) > 0 {
		return env.Result.Content[0].Text
	}
	if len(env.Result.Contents) > 0 {
		return env.Result.Contents[0].Text
	}
	return rr.Body.String()
}

func TestMCPv2_DraftVisibilityToolsResourcesAndAuth(t *testing.T) {
	repo, _, _ := testutil.NewTestRepo(t)
	ctx := context.Background()

	st, _ := repo.GetSiteSettings(ctx)
	st.SiteName = "SiteCraft V2"
	st.ContactEmail = "owner@example.ru"
	st.TelegramBotToken = "SUPER_SECRET_TG_TOKEN"
	st.PaymentSecret = "SUPER_SECRET_PAY_KEY"
	st.TurnstileSecretKey = "SUPER_SECRET_TS_KEY"
	st.AIAPIKeyEncrypted = "enc:v1:SUPER_SECRET_AI_KEY"
	if err := repo.UpsertSiteSettings(ctx, st); err != nil {
		t.Fatalf("UpsertSiteSettings: %v", err)
	}

	blk, err := repo.CreatePageBlock(ctx, models.PageBlock{
		Type:    "faq",
		Title:   "Old Title",
		Content: "Initial",
		Order:   1,
		Active:  true,
	})
	if err != nil {
		t.Fatalf("CreatePageBlock: %v", err)
	}

	mcp := ai.NewMCPServer(repo, func(context.Context) (ai.LLMProvider, error) { return nil, nil })
	mcp.SetAuthCheck(func(r *http.Request) bool {
		return r.Header.Get("Authorization") == "Bearer test-token"
	})
	mcp.SetChecklistFunc(func(_ context.Context, _ models.SiteSettings) interface{} {
		return map[string]interface{}{"percentage": 80, "is_ready": true}
	})
	mcp.SetMediaLister(func(_ context.Context) []ai.MCPMediaItem {
		return []ai.MCPMediaItem{{Filename: "hero.png", URL: "/media/raw/hero.png", ThumbURL: "/media/thumb/hero.png"}}
	})

	// 1. Unauthenticated requests rejected with 401
	if rr := callMCP(t, mcp, false, map[string]interface{}{"jsonrpc": "2.0", "id": 1, "method": "resources/read", "params": map[string]string{"uri": "sitecraft://settings"}}); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", rr.Code)
	}
	if rr := callMCP(t, mcp, false, map[string]interface{}{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]interface{}{"name": "sitecraft_get_checklist", "arguments": map[string]interface{}{}}}); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for tool without bearer token, got %d", rr.Code)
	}

	// 2. Create draft article -> immediately visible via list & get by slug, excluded when status=published
	createRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]interface{}{
			"name": "sitecraft_create_article",
			"arguments": map[string]interface{}{
				"title":   "Draft Post",
				"slug":    "draft-post-v2",
				"content": "<p>Hello draft</p>",
			},
		},
	})
	if createRR.Code != http.StatusOK || !strings.Contains(mcpText(t, createRR), `"is_published": false`) {
		t.Fatalf("create draft failed: %d %s", createRR.Code, createRR.Body.String())
	}
	listRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 4, "method": "tools/call",
		"params": map[string]interface{}{"name": "sitecraft_list_articles", "arguments": map[string]interface{}{}},
	})
	if !strings.Contains(listRR.Body.String(), "draft-post-v2") {
		t.Fatalf("expected draft article in sitecraft_list_articles, got %s", listRR.Body.String())
	}
	pubListRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 5, "method": "tools/call",
		"params": map[string]interface{}{"name": "sitecraft_list_articles", "arguments": map[string]interface{}{"status": "published"}},
	})
	if strings.Contains(pubListRR.Body.String(), "draft-post-v2") {
		t.Fatalf("draft must not appear when status=published")
	}
	getRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 6, "method": "tools/call",
		"params": map[string]interface{}{"name": "sitecraft_get_article", "arguments": map[string]interface{}{"slug": "draft-post-v2"}},
	})
	if !strings.Contains(getRR.Body.String(), "Hello draft") {
		t.Fatalf("expected draft content in sitecraft_get_article, got %s", getRR.Body.String())
	}

	// 3. Blocks update records revision
	updBlkRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 7, "method": "tools/call",
		"params": map[string]interface{}{
			"name":      "sitecraft_update_block",
			"arguments": map[string]interface{}{"id": blk.ID, "title": "Updated By MCP"},
		},
	})
	if updBlkRR.Code != http.StatusOK || !strings.Contains(updBlkRR.Body.String(), "updated") {
		t.Fatalf("update block failed: %s", updBlkRR.Body.String())
	}
	revs, err := repo.ListBlockRevisions(ctx, blk.ID)
	if err != nil || len(revs) == 0 || revs[0].Title != "Old Title" {
		t.Fatalf("expected saved block revision with Old Title, got %+v (err=%v)", revs, err)
	}

	// 4. Pages Draft-First & reserved slug block
	badPageRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 8, "method": "tools/call",
		"params": map[string]interface{}{
			"name":      "sitecraft_create_page",
			"arguments": map[string]interface{}{"slug": "admin", "title": "Blocked"},
		},
	})
	if !strings.Contains(badPageRR.Body.String(), `"isError":true`) {
		t.Fatalf("expected reserved slug error, got %s", badPageRR.Body.String())
	}
	okPageRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 9, "method": "tools/call",
		"params": map[string]interface{}{
			"name":      "sitecraft_create_page",
			"arguments": map[string]interface{}{"slug": "seo-landing", "title": "SEO Landing"},
		},
	})
	if !strings.Contains(mcpText(t, okPageRR), `"is_published": false`) {
		t.Fatalf("expected draft custom page, got %s", okPageRR.Body.String())
	}

	// 5. Redirects, media, checklist
	redRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 10, "method": "tools/call",
		"params": map[string]interface{}{
			"name":      "sitecraft_create_redirect",
			"arguments": map[string]interface{}{"source_path": "/old", "target_path": "/new"},
		},
	})
	if !strings.Contains(redRR.Body.String(), "/old") {
		t.Fatalf("create redirect failed: %s", redRR.Body.String())
	}
	for _, badTarget := range []string{"javascript:alert(1)", "//evil.example/phish"} {
		badRedRR := callMCP(t, mcp, true, map[string]interface{}{
			"jsonrpc": "2.0", "id": 100, "method": "tools/call",
			"params": map[string]interface{}{
				"name":      "sitecraft_create_redirect",
				"arguments": map[string]interface{}{"source_path": "/bad", "target_path": badTarget},
			},
		})
		if !strings.Contains(badRedRR.Body.String(), `"isError":true`) {
			t.Fatalf("expected unsafe redirect %q to be rejected, got %s", badTarget, badRedRR.Body.String())
		}
	}
	if rr := callMCP(t, mcp, true, map[string]interface{}{"jsonrpc": "2.0", "id": 11, "method": "tools/call", "params": map[string]interface{}{"name": "sitecraft_list_media", "arguments": map[string]interface{}{}}}); !strings.Contains(rr.Body.String(), "hero.png") {
		t.Fatalf("expected hero.png in media list, got %s", rr.Body.String())
	}
	if rr := callMCP(t, mcp, true, map[string]interface{}{"jsonrpc": "2.0", "id": 12, "method": "tools/call", "params": map[string]interface{}{"name": "sitecraft_get_checklist", "arguments": map[string]interface{}{}}}); !strings.Contains(mcpText(t, rr), `"percentage": 80`) {
		t.Fatalf("expected checklist percentage 80, got %s", rr.Body.String())
	}

	// 6. Resources list & read (sanitized settings omit secrets & mask PII)
	resListRR := callMCP(t, mcp, true, map[string]interface{}{"jsonrpc": "2.0", "id": 13, "method": "resources/list"})
	if !strings.Contains(resListRR.Body.String(), "sitecraft://settings") || !strings.Contains(resListRR.Body.String(), "sitecraft://blocks") {
		t.Fatalf("unexpected resources/list: %s", resListRR.Body.String())
	}
	resReadRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 14, "method": "resources/read",
		"params": map[string]string{"uri": "sitecraft://settings"},
	})
	body := mcpText(t, resReadRR)
	for _, secret := range []string{"SUPER_SECRET_TG_TOKEN", "SUPER_SECRET_PAY_KEY", "SUPER_SECRET_TS_KEY", "SUPER_SECRET_AI_KEY", "owner@example.ru"} {
		if strings.Contains(body, secret) {
			t.Errorf("sitecraft://settings leaked %q: %s", secret, body)
		}
	}
	if !strings.Contains(body, `"has_telegram_token": true`) {
		t.Errorf("expected has_telegram_token boolean, got %s", body)
	}
}

func TestMCPv2_UTF8TruncationAndHTMLBlockSanitization(t *testing.T) {
	repo, _, _ := testutil.NewTestRepo(t)
	ctx := context.Background()

	blk, err := repo.CreatePageBlock(ctx, models.PageBlock{
		Type:    "html",
		Title:   "HTML Block",
		Content: "<p>Safe</p>",
		Order:   1,
		Active:  true,
	})
	if err != nil {
		t.Fatalf("CreatePageBlock: %v", err)
	}

	mcp := ai.NewMCPServer(repo, func(context.Context) (ai.LLMProvider, error) { return nil, nil })
	mcp.SetAuthCheck(func(r *http.Request) bool { return true })

	longTitle := strings.Repeat("ЮридическаяКонсультация", 6)
	createRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]interface{}{
			"name":      "sitecraft_create_article",
			"arguments": map[string]interface{}{"title": longTitle, "content": "<p>Текст</p>"},
		},
	})
	if createRR.Code != http.StatusOK {
		t.Fatalf("create article failed: %d %s", createRR.Code, createRR.Body.String())
	}
	var slugResp struct {
		Slug string `json:"slug"`
	}
	if err := json.Unmarshal([]byte(mcpText(t, createRR)), &slugResp); err != nil {
		t.Fatalf("decode slug response: %v", err)
	}
	if !utf8.ValidString(slugResp.Slug) || utf8.RuneCountInString(slugResp.Slug) > 80 {
		t.Fatalf("invalid or overly long UTF-8 slug: %q", slugResp.Slug)
	}

	seoText := strings.Repeat("Комплексное сопровождение сделок с недвижимостью и проверка документов. ", 5)
	seoRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]interface{}{
			"name":      "sitecraft_generate_seo",
			"arguments": map[string]interface{}{"text": seoText},
		},
	})
	var seo ai.SEOMeta
	if err := json.Unmarshal([]byte(mcpText(t, seoRR)), &seo); err != nil {
		t.Fatalf("decode seo response: %v", err)
	}
	if !utf8.ValidString(seo.Title) || !strings.HasSuffix(seo.Title, "...") || utf8.RuneCountInString(seo.Title) != 60 {
		t.Fatalf("unexpected fallback SEO title (%d runes): %q", utf8.RuneCountInString(seo.Title), seo.Title)
	}
	if !utf8.ValidString(seo.Description) || !strings.HasSuffix(seo.Description, "...") || utf8.RuneCountInString(seo.Description) != 150 {
		t.Fatalf("unexpected fallback SEO description (%d runes): %q", utf8.RuneCountInString(seo.Description), seo.Description)
	}

	updRR := callMCP(t, mcp, true, map[string]interface{}{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]interface{}{
			"name":      "sitecraft_update_block",
			"arguments": map[string]interface{}{"id": blk.ID, "content": `<p>OK</p><script>alert(1)</script>`},
		},
	})
	if updRR.Code != http.StatusOK {
		t.Fatalf("update html block failed: %d %s", updRR.Code, updRR.Body.String())
	}
	got, err := repo.GetPageBlockByID(ctx, blk.ID)
	if err != nil {
		t.Fatalf("GetPageBlockByID: %v", err)
	}
	if strings.Contains(got.Content, "<script") {
		t.Fatalf("expected script tag stripped from html block, got %q", got.Content)
	}
}
