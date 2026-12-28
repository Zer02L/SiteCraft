package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"sitecraft/internal/ai"
	"sitecraft/internal/importer"
	"sitecraft/internal/models"

	"github.com/google/uuid"
)

// HashBearerToken returns the lowercase hex SHA-256 digest of a Bearer token.
func HashBearerToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// SetAgentTokenHash configures the expected SHA-256 hex digest for MCP/Agent API auth.
func (s *Server) SetAgentTokenHash(hexHash string) {
	s.mcpMu.Lock()
	defer s.mcpMu.Unlock()
	s.mcpTokenHash = strings.ToLower(strings.TrimSpace(hexHash))
}

// SetAgentToken configures the expected raw Bearer token (stored as its SHA-256 hash).
func (s *Server) SetAgentToken(rawToken string) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		s.SetAgentTokenHash("")
		return
	}
	s.SetAgentTokenHash(HashBearerToken(rawToken))
}

func (s *Server) expectedAgentTokenHash() string {
	s.mcpMu.RLock()
	configured := s.mcpTokenHash
	s.mcpMu.RUnlock()
	if configured != "" {
		return configured
	}
	if h := strings.ToLower(strings.TrimSpace(os.Getenv("SITECRAFT_MCP_TOKEN_HASH"))); h != "" {
		return h
	}
	if tok := strings.TrimSpace(os.Getenv("SITECRAFT_MCP_TOKEN")); tok != "" {
		return HashBearerToken(tok)
	}
	return ""
}

func (s *Server) verifyAgentBearerToken(r *http.Request) bool {
	expected := s.expectedAgentTokenHash()
	if expected == "" {
		return false
	}
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	parts := strings.Fields(authHeader)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return false
	}
	actual := HashBearerToken(parts[1])
	return subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) == 1
}

// RequireAgentAuth enforces Bearer token authentication on MCP and Agent API endpoints.
func (s *Server) RequireAgentAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.verifyAgentBearerToken(r) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="sitecraft-agent"`)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized","message":"Valid Bearer token required"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// HandleAgentInfo returns site info and aggregate stats with 152-FZ PII masking.
func (s *Server) HandleAgentInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, err := s.Repo.GetSiteSettings(ctx)
	if err != nil {
		http.Error(w, "Failed to load settings", http.StatusInternalServerError)
		return
	}
	content, _ := s.Repo.GetSiteContent(ctx)
	articles, _ := s.Repo.GetArticles(ctx)
	services, _ := s.Repo.GetServices(ctx)

	info := map[string]interface{}{
		"site_name":      settings.SiteName,
		"tagline":        settings.Tagline,
		"theme":          settings.Theme,
		"phone_masked":   ai.MaskPII(content.Phone1),
		"email_masked":   ai.MaskPII(settings.ContactEmail),
		"articles_count": len(articles),
		"services_count": len(services),
		"draft_first":    true,
		"compliance":     "152-FZ Compliant",
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(info)
}

// HandleAgentListArticles returns articles for external AI agents.
func (s *Server) HandleAgentListArticles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	articles, err := s.Repo.GetArticles(ctx)
	if err != nil {
		http.Error(w, "Failed to list articles", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(articles)
}

// HandleAgentCreateArticle creates an article draft (Draft-First principle).
func (s *Server) HandleAgentCreateArticle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Title          string   `json:"title"`
		Content        string   `json:"content"`
		Excerpt        string   `json:"excerpt"`
		Slug           string   `json:"slug"`
		Tags           []string `json:"tags"`
		SEOTitle       string   `json:"seo_title"`
		SEODescription string   `json:"seo_description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Invalid JSON body", http.StatusBadRequest)
		return
	}
	if body.Title == "" || body.Content == "" {
		http.Error(w, "Title and content are required", http.StatusUnprocessableEntity)
		return
	}

	slugSource := body.Slug
	if strings.TrimSpace(slugSource) == "" {
		slugSource = body.Title
	}
	slug := importer.Slugify(slugSource)

	// DRAFT-FIRST GUARANTEE: is_published is strictly false
	art := models.ArticleItem{
		ID:             uuid.New().String(),
		Title:          body.Title,
		Slug:           slug,
		Excerpt:        body.Excerpt,
		Content:        body.Content,
		Tags:           body.Tags,
		SEOTitle:       body.SEOTitle,
		SEODescription: body.SEODescription,
		AuthorName:     "AI Agent",
		IsPublished:    false, // STRICTLY DRAFT
		PublishedAt:    time.Now().Format("2006-01-02 15:04"),
	}

	if err := s.Repo.SaveArticle(ctx, art); err != nil {
		http.Error(w, "Failed to save article draft", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":       "created",
		"id":           art.ID,
		"slug":         art.Slug,
		"is_published": false,
		"notice":       "Article created strictly as draft (Draft-First policy). Human review required before publishing.",
	})
}

// HandleAgentGenerateSEO generates SEO metadata via configured AI provider.
func (s *Server) HandleAgentGenerateSEO(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Invalid JSON body", http.StatusBadRequest)
		return
	}
	if body.Text == "" {
		http.Error(w, "Text is required", http.StatusUnprocessableEntity)
		return
	}

	provider, err := s.GetAIProvider(ctx)
	if err != nil {
		http.Error(w, "AI provider not configured: "+err.Error(), http.StatusBadGateway)
		return
	}

	meta, err := provider.GenerateSEO(ctx, body.Text)
	if err != nil {
		http.Error(w, "SEO generation failed: "+err.Error(), http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(meta)
}
