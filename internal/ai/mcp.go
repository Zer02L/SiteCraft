package ai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"sitecraft/internal/data"
	"sitecraft/internal/models"
)

var validMCPPageSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

// MCP JSON-RPC 2.0 structures
type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      interface{}   `json:"id"`
	Result  interface{}   `json:"result,omitempty"`
	Error   *jsonRPCError `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

type mcpToolDefinition struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	InputSchema interface{} `json:"inputSchema"`
}

type mcpResourceDefinition struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

type mcpToolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type mcpContentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpToolCallResult struct {
	Content []mcpContentItem `json:"content"`
	IsError bool             `json:"isError,omitempty"`
}

// MCPMediaItem describes a media library asset exposed to MCP clients.
type MCPMediaItem struct {
	Filename   string `json:"filename"`
	URL        string `json:"url"`
	ThumbURL   string `json:"thumb_url"`
	SizeStr    string `json:"size"`
	Dimensions string `json:"dimensions,omitempty"`
	AltText    string `json:"alt_text,omitempty"`
	UsageCount int    `json:"usage_count"`
}

// MCPServer manages incoming Model Context Protocol connections over SSE and HTTP.
type MCPServer struct {
	repo        *data.Repository
	getProvider func(ctx context.Context) (LLMProvider, error)
	authCheck   func(r *http.Request) bool
	checklistFn func(ctx context.Context, settings models.SiteSettings) interface{}
	mediaLister func(ctx context.Context) []MCPMediaItem
	sessions    sync.Map // sessionId -> chan []byte
	tools       []mcpToolDefinition
	resources   []mcpResourceDefinition
}

// SetAuthCheck registers an authorization predicate checked by HandleSSE and HandleMessage.
func (s *MCPServer) SetAuthCheck(fn func(r *http.Request) bool) {
	s.authCheck = fn
}

// SetChecklistFunc injects launch readiness checklist evaluation without breaking layer isolation.
func (s *MCPServer) SetChecklistFunc(fn func(ctx context.Context, settings models.SiteSettings) interface{}) {
	s.checklistFn = fn
}

// SetMediaLister injects media library listing without breaking layer isolation.
func (s *MCPServer) SetMediaLister(fn func(ctx context.Context) []MCPMediaItem) {
	s.mediaLister = fn
}

func (s *MCPServer) authorize(w http.ResponseWriter, r *http.Request) bool {
	if s.authCheck != nil && !s.authCheck(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="sitecraft-mcp"`)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized","message":"Valid Bearer token required"}`))
		return false
	}
	return true
}

// NewMCPServer instantiates an MCP Server instance.
func NewMCPServer(repo *data.Repository, getProvider func(ctx context.Context) (LLMProvider, error)) *MCPServer {
	server := &MCPServer{
		repo:        repo,
		getProvider: getProvider,
	}
	server.initTools()
	server.initResources()
	return server
}

func (s *MCPServer) initResources() {
	s.resources = []mcpResourceDefinition{
		{
			URI:         "sitecraft://settings",
			Name:        "Site Settings (Sanitized)",
			Description: "Настройки сайта без секретных ключей и с маскированием ПДн по 152-ФЗ.",
			MimeType:    "application/json",
		},
		{
			URI:         "sitecraft://checklist",
			Name:        "Launch Checklist",
			Description: "Статус готовности сайта к запуску.",
			MimeType:    "application/json",
		},
		{
			URI:         "sitecraft://blocks",
			Name:        "Homepage Blocks",
			Description: "Список всех блоков главной страницы.",
			MimeType:    "application/json",
		},
	}
}

func (s *MCPServer) initTools() {
	s.tools = []mcpToolDefinition{
		{
			Name:        "sitecraft_get_site_info",
			Description: "Получить общее состояние сайта, настройки и агрегированную статистику. Персональные данные маскируются по 152-ФЗ РФ.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "sitecraft_list_articles",
			Description: "Получить список статей блога (включая черновики по умолчанию). Можно фильтровать через include_drafts и status (all|published|draft).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"include_drafts": map[string]interface{}{"type": "boolean", "description": "Включать черновики (по умолчанию true)"},
					"status":         map[string]interface{}{"type": "string", "description": "Фильтр статуса: all, published, draft"},
				},
			},
		},
		{
			Name:        "sitecraft_get_article",
			Description: "Получить полный текст и метаданные конкретной статьи (включая черновики) по ID или slug.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"id":   map[string]interface{}{"type": "string", "description": "ID статьи"},
					"slug": map[string]interface{}{"type": "string", "description": "URL-slug статьи"},
				},
			},
		},
		{
			Name:        "sitecraft_create_article",
			Description: "Создать новую статью в блоге. ПРИНЦИП DRAFT-FIRST: статья сохраняется строго как черновик (is_published = false) для обязательной проверки человеком.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"title":           map[string]interface{}{"type": "string", "description": "Заголовок статьи"},
					"content":         map[string]interface{}{"type": "string", "description": "HTML или Markdown контент статьи"},
					"excerpt":         map[string]interface{}{"type": "string", "description": "Краткое превью"},
					"slug":            map[string]interface{}{"type": "string", "description": "URL slug (если не указан, сформируется автоматически)"},
					"tags":            map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}, "description": "Теги"},
					"seo_title":       map[string]interface{}{"type": "string", "description": "SEO Title"},
					"seo_description": map[string]interface{}{"type": "string", "description": "SEO Description"},
				},
				"required": []string{"title", "content"},
			},
		},
		{
			Name:        "sitecraft_update_article",
			Description: "Обновить существующую статью (заголовок, контент, теги, SEO). Не публикует автоматически черновики.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"id":              map[string]interface{}{"type": "string", "description": "ID статьи"},
					"title":           map[string]interface{}{"type": "string", "description": "Новый заголовок"},
					"content":         map[string]interface{}{"type": "string", "description": "Новый контент"},
					"excerpt":         map[string]interface{}{"type": "string", "description": "Новое превью"},
					"tags":            map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}},
					"seo_title":       map[string]interface{}{"type": "string", "description": "SEO Title"},
					"seo_description": map[string]interface{}{"type": "string", "description": "SEO Description"},
				},
				"required": []string{"id"},
			},
		},
		{
			Name:        "sitecraft_list_services",
			Description: "Получить каталог услуг/товаров с ценами и описанием.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "sitecraft_create_service",
			Description: "Создать услугу/товар в каталоге. ПРИНЦИП DRAFT-FIRST: создается в неактивном режиме (is_active = false).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"title":       map[string]interface{}{"type": "string", "description": "Название услуги/товара"},
					"price":       map[string]interface{}{"type": "number", "description": "Цена в рублях"},
					"description": map[string]interface{}{"type": "string", "description": "Описание услуги"},
					"category":    map[string]interface{}{"type": "string", "description": "Категория"},
				},
				"required": []string{"title", "price"},
			},
		},
		{
			Name:        "sitecraft_generate_seo",
			Description: "Сгенерировать SEO Title, Meta Description и Keywords для переданного текста.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"text": map[string]interface{}{"type": "string", "description": "Исходный текст статьи или страницы"},
				},
				"required": []string{"text"},
			},
		},
		{
			Name:        "sitecraft_list_blocks",
			Description: "Получить список блоков главной страницы или указанной пользовательской страницы (page_id).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"page_id": map[string]interface{}{"type": "string", "description": "ID страницы (пусто для главной)"},
				},
			},
		},
		{
			Name:        "sitecraft_update_block",
			Description: "Обновить блок страницы (заголовок, контент, payload, активность). Автоматически сохраняет снимок предыдущей версии для Undo.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"id":      map[string]interface{}{"type": "string", "description": "ID блока"},
					"title":   map[string]interface{}{"type": "string", "description": "Новый заголовок"},
					"content": map[string]interface{}{"type": "string", "description": "Новый контент"},
					"payload": map[string]interface{}{"type": "object", "description": "JSON payload блока"},
					"active":  map[string]interface{}{"type": "boolean", "description": "Видимость блока"},
				},
				"required": []string{"id"},
			},
		},
		{
			Name:        "sitecraft_list_pages",
			Description: "Получить список пользовательских SEO-страниц.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "sitecraft_create_page",
			Description: "Создать пользовательскую страницу. ПРИНЦИП DRAFT-FIRST: страница создается строго как черновик (is_published = false).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"slug":            map[string]interface{}{"type": "string", "description": "URL slug (строчные латинские буквы, цифры, дефис)"},
					"title":           map[string]interface{}{"type": "string", "description": "Заголовок страницы"},
					"seo_title":       map[string]interface{}{"type": "string", "description": "SEO Title"},
					"seo_description": map[string]interface{}{"type": "string", "description": "SEO Description"},
				},
				"required": []string{"slug", "title"},
			},
		},
		{
			Name:        "sitecraft_list_redirects",
			Description: "Получить список правил 301/302 редиректов.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "sitecraft_create_redirect",
			Description: "Создать правило редиректа (по умолчанию 301).",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"source_path": map[string]interface{}{"type": "string", "description": "Исходный путь (например /old-page)"},
					"target_path": map[string]interface{}{"type": "string", "description": "Целевой путь (например /new-page)"},
					"status_code": map[string]interface{}{"type": "integer", "description": "HTTP код (301, 302, 307, 308)"},
				},
				"required": []string{"source_path", "target_path"},
			},
		},
		{
			Name:        "sitecraft_list_media",
			Description: "Получить список файлов медиатеки с размерами, alt-текстом и количеством использований.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "sitecraft_get_checklist",
			Description: "Получить статус чек-листа готовности сайта к запуску.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
	}
}

// HandleSSE handles incoming SSE stream for MCP clients (Cursor, Claude Desktop, Windsurf, Zed).
func (s *MCPServer) HandleSSE(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	sessionID := generateSessionID()
	msgChan := make(chan []byte, 16)
	s.sessions.Store(sessionID, msgChan)
	defer s.sessions.Delete(sessionID)

	endpointURL := fmt.Sprintf("/api/v1/mcp/message?sessionId=%s", sessionID)
	_, _ = fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", endpointURL)
	flusher.Flush()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-msgChan:
			_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", string(msg))
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

// HandleMessage handles incoming JSON-RPC 2.0 messages from MCP clients via POST.
func (s *MCPServer) HandleMessage(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.WriteHeader(http.StatusOK)
		return
	}
	if !s.authorize(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		s.writeJSONRPCError(w, nil, -32700, "Parse error: unable to read body")
		return
	}

	var req jsonRPCRequest
	if err := json.Unmarshal(body, &req); err != nil {
		s.writeJSONRPCError(w, nil, -32700, "Parse error: invalid JSON")
		return
	}

	res := s.processRequest(r.Context(), req)
	if res != nil {
		respBytes, _ := json.Marshal(res)
		sessionID := r.URL.Query().Get("sessionId")
		if sessionID != "" {
			if chVal, ok := s.sessions.Load(sessionID); ok {
				ch := chVal.(chan []byte)
				select {
				case ch <- respBytes:
				default:
				}
			}
		}
		_, _ = w.Write(respBytes)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *MCPServer) processRequest(ctx context.Context, req jsonRPCRequest) *jsonRPCResponse {
	switch req.Method {
	case "initialize":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"protocolVersion": "2024-11-05",
				"capabilities": map[string]interface{}{
					"tools": map[string]interface{}{
						"listChanged": false,
					},
					"resources": map[string]interface{}{
						"subscribe":   false,
						"listChanged": false,
					},
				},
				"serverInfo": map[string]interface{}{
					"name":    "sitecraft-mcp",
					"version": "2.0.0",
				},
			},
		}

	case "notifications/initialized":
		return nil

	case "ping":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]interface{}{},
		}

	case "tools/list":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"tools": s.tools,
			},
		}

	case "resources/list":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"resources": s.resources,
			},
		}

	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.URI) == "" {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: "Invalid params for resources/read"},
			}
		}
		dataObj, err := s.readResource(ctx, strings.TrimSpace(params.URI))
		if err != nil {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: err.Error()},
			}
		}
		textBytes, _ := json.MarshalIndent(dataObj, "", "  ")
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"contents": []map[string]interface{}{
					{
						"uri":      params.URI,
						"mimeType": "application/json",
						"text":     string(textBytes),
					},
				},
			},
		}

	case "tools/call":
		var params mcpToolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error: &jsonRPCError{
					Code:    -32602,
					Message: "Invalid params for tools/call",
				},
			}
		}

		callRes, err := s.executeTool(ctx, params.Name, params.Arguments)
		if err != nil {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: mcpToolCallResult{
					Content: []mcpContentItem{{Type: "text", Text: fmt.Sprintf("Error: %v", err)}},
					IsError: true,
				},
			}
		}

		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  callRes,
		}

	default:
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error: &jsonRPCError{
				Code:    -32601,
				Message: fmt.Sprintf("Method not found: %s", req.Method),
			},
		}
	}
}

func (s *MCPServer) sanitizedSettings(ctx context.Context) (map[string]interface{}, error) {
	settings, err := s.repo.GetSiteSettings(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"site_name":             settings.SiteName,
		"tagline":               settings.Tagline,
		"theme":                 settings.Theme,
		"default_lang":          settings.DefaultLang,
		"booking_mode":          settings.BookingMode,
		"enable_blog":           settings.EnableBlog,
		"enable_cart":           settings.EnableCart,
		"enable_tracker":        settings.EnableTracker,
		"enable_careers":        settings.EnableCareers,
		"enable_live_chat":      settings.EnableLiveChat,
		"enable_tma":            settings.EnableTMA,
		"enable_payment":        settings.EnablePayment,
		"enable_turnstile":      settings.EnableTurnstile,
		"enable_cookie_consent": settings.EnableCookieConsent,
		"contact_email_masked":  MaskPII(settings.ContactEmail),
		"legal_entity":          settings.LegalEntity,
		"legal_address_masked":  MaskPII(settings.LegalAddress),
		"inn_masked":            MaskPII(settings.INN),
		"kpp_masked":            MaskPII(settings.KPP),
		"ogrn_masked":           MaskPII(settings.OGRN),
		"bank_account_masked":   MaskPII(settings.BankAccount),
		"bank_corr_masked":      MaskPII(settings.BankCorr),
		"whatsapp_masked":       MaskPII(settings.WhatsappPhone),
		"telegram_masked":       MaskPII(settings.TelegramContact),
		"has_telegram_token":    settings.TelegramBotToken != "",
		"has_payment_secret":    settings.PaymentSecret != "",
		"has_turnstile_secret":  settings.TurnstileSecretKey != "",
		"has_ai_api_key":        settings.AIAPIKeyEncrypted != "",
		"ai_provider":           settings.AIProvider,
		"ai_model_name":         settings.AIModelName,
		"compliance":            "152-FZ PII Masked, Secrets Omitted",
	}, nil
}

func (s *MCPServer) getChecklistData(ctx context.Context) interface{} {
	settings, _ := s.repo.GetSiteSettings(ctx)
	if s.checklistFn != nil {
		return s.checklistFn(ctx, settings)
	}
	return map[string]interface{}{
		"status": "unavailable",
		"note":   "Checklist callback is not configured",
	}
}

func (s *MCPServer) readResource(ctx context.Context, uri string) (interface{}, error) {
	switch uri {
	case "sitecraft://settings":
		return s.sanitizedSettings(ctx)
	case "sitecraft://checklist":
		return s.getChecklistData(ctx), nil
	case "sitecraft://blocks":
		return s.repo.GetAllPageBlocks(ctx)
	default:
		return nil, fmt.Errorf("unknown resource URI: %s", uri)
	}
}

func (s *MCPServer) executeTool(ctx context.Context, name string, argsRaw json.RawMessage) (mcpToolCallResult, error) {
	switch name {
	case "sitecraft_get_site_info":
		settings, err := s.repo.GetSiteSettings(ctx)
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to get site settings: %w", err)
		}
		content, _ := s.repo.GetSiteContent(ctx)
		articles, _ := s.repo.GetAllArticles(ctx)
		services, _ := s.repo.GetServices(ctx)
		leads, _ := s.repo.GetLeads(ctx)

		info := map[string]interface{}{
			"site_name":      settings.SiteName,
			"tagline":        settings.Tagline,
			"theme":          settings.Theme,
			"phone_masked":   MaskPII(content.Phone1),
			"email_masked":   MaskPII(settings.ContactEmail),
			"articles_count": len(articles),
			"services_count": len(services),
			"leads_count":    len(leads),
			"modules": map[string]bool{
				"blog":     settings.EnableBlog,
				"cart":     settings.EnableCart,
				"chat":     settings.EnableLiveChat,
				"fleet":    settings.EnableFleet,
				"tracking": settings.EnableTracker,
			},
			"compliance": "152-FZ PII Masked, Draft-First Policy Active",
		}

		outBytes, _ := json.MarshalIndent(info, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_list_articles":
		var p struct {
			IncludeDrafts *bool  `json:"include_drafts"`
			Status        string `json:"status"`
		}
		if len(argsRaw) > 0 {
			_ = json.Unmarshal(argsRaw, &p)
		}
		includeDrafts := true
		if p.IncludeDrafts != nil {
			includeDrafts = *p.IncludeDrafts
		}
		statusFilter := strings.ToLower(strings.TrimSpace(p.Status))

		allArticles, err := s.repo.GetAllArticles(ctx)
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to list articles: %w", err)
		}
		filtered := make([]models.ArticleItem, 0, len(allArticles))
		for _, a := range allArticles {
			switch statusFilter {
			case "published":
				if !a.IsPublished {
					continue
				}
			case "draft":
				if a.IsPublished {
					continue
				}
			default:
				if !includeDrafts && !a.IsPublished {
					continue
				}
			}
			filtered = append(filtered, a)
		}
		outBytes, _ := json.MarshalIndent(filtered, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_get_article":
		var p struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		}
		_ = json.Unmarshal(argsRaw, &p)

		if p.ID == "" && p.Slug == "" {
			return mcpToolCallResult{}, fmt.Errorf("either 'id' or 'slug' must be provided")
		}

		var found models.ArticleItem
		var err error
		if p.ID != "" {
			found, err = s.repo.GetArticleByID(ctx, p.ID)
		} else {
			all, listErr := s.repo.GetAllArticles(ctx)
			if listErr != nil {
				return mcpToolCallResult{}, listErr
			}
			matched := false
			for _, a := range all {
				if a.Slug == p.Slug {
					found = a
					matched = true
					break
				}
			}
			if !matched {
				return mcpToolCallResult{}, fmt.Errorf("article with slug %q not found", p.Slug)
			}
		}

		if err != nil {
			return mcpToolCallResult{}, err
		}

		outBytes, _ := json.MarshalIndent(found, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_create_article":
		var p struct {
			Title          string   `json:"title"`
			Content        string   `json:"content"`
			Excerpt        string   `json:"excerpt"`
			Slug           string   `json:"slug"`
			Tags           []string `json:"tags"`
			SEOTitle       string   `json:"seo_title"`
			SEODescription string   `json:"seo_description"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("invalid arguments: %w", err)
		}

		if p.Title == "" || p.Content == "" {
			return mcpToolCallResult{}, fmt.Errorf("title and content are required")
		}

		slug := p.Slug
		if slug == "" {
			slug = generateSlug(p.Title)
		}

		art := models.ArticleItem{
			Title:          p.Title,
			Slug:           slug,
			Excerpt:        p.Excerpt,
			Content:        p.Content,
			Tags:           p.Tags,
			SEOTitle:       p.SEOTitle,
			SEODescription: p.SEODescription,
			AuthorName:     "AI Assistant",
			IsPublished:    false, // STRICTLY DRAFT
			PublishedAt:    time.Now().Format("2006-01-02 15:04"),
		}

		if err := s.repo.SaveArticle(ctx, art); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to save article draft: %w", err)
		}

		res := map[string]interface{}{
			"status":       "created",
			"slug":         slug,
			"is_published": false,
			"draft_policy": "Draft-First enforcement: Article saved strictly as draft (is_published=false) requiring admin moderation.",
		}
		outBytes, _ := json.MarshalIndent(res, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_update_article":
		var p struct {
			ID             string   `json:"id"`
			Title          string   `json:"title"`
			Content        string   `json:"content"`
			Excerpt        string   `json:"excerpt"`
			Tags           []string `json:"tags"`
			SEOTitle       string   `json:"seo_title"`
			SEODescription string   `json:"seo_description"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("invalid arguments: %w", err)
		}

		existing, err := s.repo.GetArticleByID(ctx, p.ID)
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("article not found: %w", err)
		}

		if p.Title != "" {
			existing.Title = p.Title
		}
		if p.Content != "" {
			existing.Content = p.Content
		}
		if p.Excerpt != "" {
			existing.Excerpt = p.Excerpt
		}
		if len(p.Tags) > 0 {
			existing.Tags = p.Tags
		}
		if p.SEOTitle != "" {
			existing.SEOTitle = p.SEOTitle
		}
		if p.SEODescription != "" {
			existing.SEODescription = p.SEODescription
		}

		if err := s.repo.SaveArticle(ctx, existing); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to update article: %w", err)
		}

		res := map[string]interface{}{
			"status":       "updated",
			"id":           existing.ID,
			"is_published": existing.IsPublished,
		}
		outBytes, _ := json.MarshalIndent(res, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_list_services":
		services, err := s.repo.GetServices(ctx)
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to list services: %w", err)
		}
		outBytes, _ := json.MarshalIndent(services, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_create_service":
		var p struct {
			Title       string      `json:"title"`
			Price       interface{} `json:"price"`
			Description string      `json:"description"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("invalid arguments: %w", err)
		}

		priceStr := fmt.Sprintf("%v", p.Price)
		if p.Price == nil || priceStr == "" || priceStr == "<nil>" {
			priceStr = "0 ₽"
		}

		srv := models.ServiceItem{
			Title:       p.Title,
			Price:       priceStr,
			Description: p.Description,
			Active:      false, // STRICTLY DRAFT
		}

		if err := s.repo.SaveService(ctx, srv); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to save service: %w", err)
		}

		res := map[string]interface{}{
			"status":       "created",
			"title":        p.Title,
			"is_active":    false,
			"draft_policy": "Draft-First enforcement: Service created in inactive/draft mode.",
		}
		outBytes, _ := json.MarshalIndent(res, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_generate_seo":
		var p struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("invalid arguments: %w", err)
		}

		if p.Text == "" {
			return mcpToolCallResult{}, fmt.Errorf("text cannot be empty")
		}

		provider, err := s.getProvider(ctx)
		if err == nil && provider != nil {
			meta, err := provider.GenerateSEO(ctx, p.Text)
			if err == nil {
				outBytes, _ := json.MarshalIndent(meta, "", "  ")
				return mcpToolCallResult{
					Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
				}, nil
			}
			slog.Warn("AI provider failed for SEO generation, using fallback", "error", err)
		}

		fallbackMeta := generateFallbackSEO(p.Text)
		outBytes, _ := json.MarshalIndent(fallbackMeta, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_list_blocks":
		var p struct {
			PageID string `json:"page_id"`
		}
		if len(argsRaw) > 0 {
			_ = json.Unmarshal(argsRaw, &p)
		}
		var (
			blocks []models.PageBlock
			err    error
		)
		if strings.TrimSpace(p.PageID) != "" {
			blocks, err = s.repo.GetAllPageBlocksByPageID(ctx, strings.TrimSpace(p.PageID))
		} else {
			blocks, err = s.repo.GetAllPageBlocks(ctx)
		}
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to list blocks: %w", err)
		}
		outBytes, _ := json.MarshalIndent(blocks, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_update_block":
		var p struct {
			ID      string                 `json:"id"`
			Title   *string                `json:"title"`
			Content *string                `json:"content"`
			Payload map[string]interface{} `json:"payload"`
			Active  *bool                  `json:"active"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("invalid arguments: %w", err)
		}
		if strings.TrimSpace(p.ID) == "" {
			return mcpToolCallResult{}, fmt.Errorf("block id is required")
		}
		existing, err := s.repo.GetPageBlockByID(ctx, strings.TrimSpace(p.ID))
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("block not found: %w", err)
		}
		if p.Title != nil {
			existing.Title = *p.Title
		}
		if p.Content != nil {
			if existing.Type == "rich_text" {
				existing.Content = data.SanitizeArticleHTML(*p.Content)
			} else {
				existing.Content = *p.Content
			}
		}
		if p.Payload != nil {
			existing.Payload = p.Payload
		}
		if p.Active != nil {
			existing.Active = *p.Active
		}
		if err := s.repo.UpdatePageBlock(ctx, existing); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to update block: %w", err)
		}
		res := map[string]interface{}{
			"status":   "updated",
			"id":       existing.ID,
			"page_id":  existing.PageID,
			"revision": "saved",
		}
		outBytes, _ := json.MarshalIndent(res, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_list_pages":
		pagesList, err := s.repo.ListPages(ctx)
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to list pages: %w", err)
		}
		outBytes, _ := json.MarshalIndent(pagesList, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_create_page":
		var p struct {
			Slug           string `json:"slug"`
			Title          string `json:"title"`
			SEOTitle       string `json:"seo_title"`
			SEODescription string `json:"seo_description"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("invalid arguments: %w", err)
		}
		slug := strings.Trim(strings.ToLower(strings.TrimSpace(p.Slug)), "/")
		title := strings.TrimSpace(p.Title)
		if title == "" || !validMCPPageSlugPattern.MatchString(slug) || models.IsReservedPageSlug(slug) {
			return mcpToolCallResult{}, fmt.Errorf("invalid or reserved page slug %q", p.Slug)
		}
		// DRAFT-FIRST GUARANTEE: is_published is strictly 0.
		created, err := s.repo.CreatePage(ctx, slug, title, strings.TrimSpace(p.SEOTitle), strings.TrimSpace(p.SEODescription), 0)
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to create page: %w", err)
		}
		res := map[string]interface{}{
			"status":       "created",
			"id":           created.ID,
			"slug":         created.Slug,
			"is_published": false,
			"draft_policy": "Draft-First enforcement: Page saved strictly as draft (is_published=false).",
		}
		outBytes, _ := json.MarshalIndent(res, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_list_redirects":
		redirects, err := s.repo.ListRedirects(ctx)
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to list redirects: %w", err)
		}
		outBytes, _ := json.MarshalIndent(redirects, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_create_redirect":
		var p struct {
			SourcePath string `json:"source_path"`
			TargetPath string `json:"target_path"`
			StatusCode int    `json:"status_code"`
		}
		if err := json.Unmarshal(argsRaw, &p); err != nil {
			return mcpToolCallResult{}, fmt.Errorf("invalid arguments: %w", err)
		}
		code := p.StatusCode
		if code == 0 {
			code = 301
		}
		switch code {
		case 301, 302, 307, 308:
		default:
			return mcpToolCallResult{}, fmt.Errorf("unsupported redirect status_code %d", code)
		}
		created, err := s.repo.CreateRedirect(ctx, models.RedirectRule{
			SourcePath: p.SourcePath,
			TargetPath: p.TargetPath,
			StatusCode: code,
		})
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to create redirect: %w", err)
		}
		outBytes, _ := json.MarshalIndent(created, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_list_media":
		var items []MCPMediaItem
		if s.mediaLister != nil {
			items = s.mediaLister(ctx)
		}
		if items == nil {
			items = []MCPMediaItem{}
		}
		outBytes, _ := json.MarshalIndent(items, "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	case "sitecraft_get_checklist":
		outBytes, _ := json.MarshalIndent(s.getChecklistData(ctx), "", "  ")
		return mcpToolCallResult{
			Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
		}, nil

	default:
		return mcpToolCallResult{}, fmt.Errorf("unknown tool: %s", name)
	}
}

func (s *MCPServer) writeJSONRPCError(w http.ResponseWriter, id interface{}, code int, message string) {
	resp := jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error: &jsonRPCError{
			Code:    code,
			Message: message,
		},
	}
	respBytes, _ := json.Marshal(resp)
	_, _ = w.Write(respBytes)
}

func generateSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func generateSlug(title string) string {
	slug := strings.ToLower(title)
	slug = strings.ReplaceAll(slug, " ", "-")
	slug = strings.ReplaceAll(slug, "/", "-")
	slug = strings.ReplaceAll(slug, "?", "")
	slug = strings.ReplaceAll(slug, "!", "")
	slug = strings.Trim(slug, "-")
	if len(slug) > 80 {
		slug = slug[:80]
	}
	if slug == "" {
		slug = fmt.Sprintf("post-%d", time.Now().Unix())
	}
	return slug
}

func generateFallbackSEO(text string) SEOMeta {
	lines := strings.Split(text, "\n")
	firstLine := ""
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" {
			firstLine = l
			break
		}
	}
	if len(firstLine) > 60 {
		firstLine = firstLine[:57] + "..."
	}

	clean := strings.ReplaceAll(text, "\n", " ")
	clean = strings.TrimSpace(clean)
	if len(clean) > 150 {
		clean = clean[:147] + "..."
	}

	return SEOMeta{
		Title:       firstLine,
		Description: clean,
		Keywords:    []string{"sitecraft", "бизнес", "услуги", "статья"},
	}
}
