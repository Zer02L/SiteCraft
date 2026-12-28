package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"sitecraft/internal/data"
	"sitecraft/internal/models"
)

var validMCPPageSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

func marshalToolResult(v interface{}) mcpToolCallResult {
	outBytes, _ := json.MarshalIndent(v, "", "  ")
	return mcpToolCallResult{
		Content: []mcpContentItem{{Type: "text", Text: string(outBytes)}},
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

		return marshalToolResult(map[string]interface{}{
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
		}), nil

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
		return marshalToolResult(filtered), nil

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

		return marshalToolResult(found), nil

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

		return marshalToolResult(map[string]interface{}{
			"status":       "created",
			"slug":         slug,
			"is_published": false,
			"draft_policy": "Draft-First enforcement: Article saved strictly as draft (is_published=false) requiring admin moderation.",
		}), nil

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

		return marshalToolResult(map[string]interface{}{
			"status":       "updated",
			"id":           existing.ID,
			"is_published": existing.IsPublished,
		}), nil

	case "sitecraft_list_services":
		services, err := s.repo.GetServices(ctx)
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to list services: %w", err)
		}
		return marshalToolResult(services), nil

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

		return marshalToolResult(map[string]interface{}{
			"status":       "created",
			"title":        p.Title,
			"is_active":    false,
			"draft_policy": "Draft-First enforcement: Service created in inactive/draft mode.",
		}), nil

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
				return marshalToolResult(meta), nil
			}
			slog.Warn("AI provider failed for SEO generation, using fallback", "error", err)
		}

		return marshalToolResult(generateFallbackSEO(p.Text)), nil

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
		return marshalToolResult(blocks), nil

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
			if existing.Type == "rich_text" || existing.Type == "html" {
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
		return marshalToolResult(map[string]interface{}{
			"status":   "updated",
			"id":       existing.ID,
			"page_id":  existing.PageID,
			"revision": "saved",
		}), nil

	case "sitecraft_list_pages":
		pagesList, err := s.repo.ListPages(ctx)
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to list pages: %w", err)
		}
		return marshalToolResult(pagesList), nil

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
		return marshalToolResult(map[string]interface{}{
			"status":       "created",
			"id":           created.ID,
			"slug":         created.Slug,
			"is_published": false,
			"draft_policy": "Draft-First enforcement: Page saved strictly as draft (is_published=false).",
		}), nil

	case "sitecraft_list_redirects":
		redirects, err := s.repo.ListRedirects(ctx)
		if err != nil {
			return mcpToolCallResult{}, fmt.Errorf("failed to list redirects: %w", err)
		}
		return marshalToolResult(redirects), nil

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
		return marshalToolResult(created), nil

	case "sitecraft_list_media":
		var items []MCPMediaItem
		if s.mediaLister != nil {
			items = s.mediaLister(ctx)
		}
		if items == nil {
			items = []MCPMediaItem{}
		}
		return marshalToolResult(items), nil

	case "sitecraft_get_checklist":
		return marshalToolResult(s.getChecklistData(ctx)), nil

	default:
		return mcpToolCallResult{}, fmt.Errorf("unknown tool: %s", name)
	}
}

func truncateRunes(s string, maxRunes int) string {
	if len(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes])
}

func truncateRunesWithEllipsis(s string, maxRunes int) string {
	if maxRunes <= 3 || len(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-3]) + "..."
}

func generateSlug(title string) string {
	slug := strings.ToLower(title)
	slug = strings.ReplaceAll(slug, " ", "-")
	slug = strings.ReplaceAll(slug, "/", "-")
	slug = strings.ReplaceAll(slug, "?", "")
	slug = strings.ReplaceAll(slug, "!", "")
	slug = strings.Trim(slug, "-")
	slug = strings.TrimRight(truncateRunes(slug, 80), "-")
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
	firstLine = truncateRunesWithEllipsis(firstLine, 60)

	clean := strings.ReplaceAll(text, "\n", " ")
	clean = strings.TrimSpace(clean)
	clean = truncateRunesWithEllipsis(clean, 150)

	return SEOMeta{
		Title:       firstLine,
		Description: clean,
		Keywords:    []string{"sitecraft", "бизнес", "услуги", "статья"},
	}
}
