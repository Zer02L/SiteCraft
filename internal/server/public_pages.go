package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"sitecraft/internal/auth"
	"sitecraft/internal/data"
	"sitecraft/internal/exporter"
	"sitecraft/internal/i18n"
	"sitecraft/internal/models"
	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
)

// HandleHome renders the main landing page via Templ SSR with SQLite data.
func (s *Server) HandleHome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, err := s.Repo.GetSiteSettings(ctx)
	if err != nil {
		slog.Error("failed to load site settings", "error", err)
	}
	content, _ := s.Repo.GetSiteContent(ctx)
	services, _ := s.Repo.GetServices(ctx)
	bookedSlots, _ := s.Repo.GetBookedSlots(ctx)
	blocks, _ := s.Repo.GetPageBlocks(ctx)
	resources, _ := s.Repo.GetResources(ctx)
	reviews, _ := s.Repo.GetReviews(ctx)
	branches, _ := s.Repo.GetBranches(ctx)
	vacancies, _ := s.Repo.GetVacancies(ctx)

	// Localize if needed
	content = i18n.LocalizeContent(ctx, content)
	services = i18n.LocalizeServices(ctx, services)

	// A/B test variant B override
	abVariant := GetABVariant(ctx)
	if abVariant == "B" {
		if content.HeroTitleB != "" {
			content.HeroTitle = content.HeroTitleB
		}
		if content.HeroSubtitleB != "" {
			content.HeroSubtitle = content.HeroSubtitleB
		}
		if content.HeroBadge != "" && content.HeroTitleB == "" {
			content.HeroBadge = "⚡ Акция: Быстрый прием без очередей"
		}
	}

	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.Home(pages.HomePageData{
		Settings:    settings,
		Content:     content,
		Services:    services,
		BookedSlots: map[string][]string{"": bookedSlots},
		Blocks:      blocks,
		Resources:   resources,
		Reviews:     reviews,
		Branches:    branches,
		Vacancies:   vacancies,
	}).Render(ctx, w)
}

// HandleBlogList renders the public blog index page.
func (s *Server) HandleBlogList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	articles, _ := s.Repo.GetArticles(ctx)
	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.BlogList(settings, content, articles, "").Render(ctx, w)
}

// HandleBlogPost renders a single blog post, hiding drafts from unauthenticated visitors.
func (s *Server) HandleBlogPost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slug := chi.URLParam(r, "slug")
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)

	art, err := s.Queries.GetArticleBySlug(ctx, slug)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	isAdmin := s.isAdminRequest(r)
	if art.IsDeleted == 1 || (art.IsPublished == 0 && !isAdmin) {
		http.NotFound(w, r)
		return
	}

	if art.IsPublished == 0 {
		w.Header().Set("Cache-Control", "private, no-cache, no-store, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
	}

	// Do not increment views on Live Preview or unpublished drafts
	isPreview := r.URL.Query().Get("preview") == "1" || r.Header.Get("X-Preview") == "1"
	viewsCount := int(art.ViewsCount)
	if !isPreview && art.IsPublished == 1 {
		_ = s.Queries.IncrementArticleViews(ctx, art.ID)
		viewsCount++
	}

	var tags []string
	if art.Tags != "" {
		for _, t := range strings.Split(art.Tags, ",") {
			t = strings.TrimSpace(t)
			if t != "" {
				tags = append(tags, t)
			}
		}
	}

	articleItem := models.ArticleItem{
		ID:             art.ID,
		Title:          art.Title,
		Slug:           art.Slug,
		Excerpt:        art.Excerpt,
		Content:        data.SanitizeArticleHTML(art.Content),
		CoverImage:     art.CoverImage,
		AuthorName:     art.AuthorName,
		PublishedAt:    art.PublishedAt,
		IsPublished:    art.IsPublished == 1,
		ViewsCount:     viewsCount,
		SEOTitle:       art.SeoTitle,
		SEODescription: art.SeoDescription,
		Tags:           tags,
	}

	allArticles, _ := s.Repo.GetArticles(ctx)

	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.BlogPost(settings, content, articleItem, allArticles).Render(ctx, w)
}

// HandleSitemap generates a dynamic XML sitemap including published articles and pages.
func (s *Server) HandleSitemap(w http.ResponseWriter, r *http.Request) {
	payload, err := exporter.BuildSitemapXML(r.Context(), s.Repo, s.requestBaseURL(r))
	if err != nil {
		http.Error(w, "Failed to generate sitemap", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(payload) //nolint:gosec // G705: XML-marshaled sitemap served with application/xml Content-Type
}

func maskPersonName(full string) string {
	fields := strings.Fields(strings.TrimSpace(full))
	if len(fields) == 0 {
		return ""
	}
	if len(fields) == 1 {
		return fields[0]
	}
	surnameRunes := []rune(fields[1])
	return fields[0] + " " + string(surnameRunes[:1]) + "."
}

func maskPhone(phone string) string {
	digits := make([]rune, 0, len(phone))
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
		}
	}
	if len(digits) < 4 {
		return "***"
	}
	last4 := string(digits[len(digits)-4:])
	prefix := ""
	if strings.HasPrefix(strings.TrimSpace(phone), "+") {
		prefix = "+" + string(digits[:1]) + " "
	}
	return prefix + "*** ***-" + last4[:2] + "-" + last4[2:]
}

func (s *Server) isAdminRequest(r *http.Request) bool {
	return s.SessionMgr != nil && s.SessionMgr.GetBool(r.Context(), auth.SessionKeyAdminAuth)
}

func (s *Server) renderTrackOrderByCode(w http.ResponseWriter, r *http.Request, code string) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	order, err := s.Queries.GetOrderByCode(ctx, code)
	if err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = pages.TrackerPage(settings, content, nil, code, true).Render(ctx, w)
		return
	}

	var stages []models.OrderStageHistory
	_ = json.Unmarshal([]byte(order.StagesHistory), &stages)

	clientName := order.ClientName
	clientPhone := order.ClientPhone
	notes := order.Notes
	if !s.isAdminRequest(r) {
		clientName = maskPersonName(clientName)
		clientPhone = maskPhone(clientPhone)
		notes = ""
		for i := range stages {
			stages[i].Comment = ""
		}
	}

	orderItem := &models.ServiceOrder{
		OrderCode:     order.OrderCode,
		ClientName:    clientName,
		ClientPhone:   clientPhone,
		ItemTitle:     order.ItemTitle,
		CurrentStage:  order.CurrentStage,
		TotalAmount:   order.TotalAmount,
		IsPaid:        order.IsPaid == 1,
		StagesHistory: stages,
		Notes:         notes,
	}

	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.TrackerPage(settings, content, orderItem, code, false).Render(ctx, w)
}

// HandleTrackerPage renders the order status tracker page.
func (s *Server) HandleTrackerPage(w http.ResponseWriter, r *http.Request) {
	if code := strings.TrimSpace(r.URL.Query().Get("code")); code != "" {
		s.renderTrackOrderByCode(w, r, code)
		return
	}
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.TrackerPage(settings, content, nil, "", false).Render(ctx, w)
}

// HandleTrackOrder renders the order status tracker page for a specific order code.
func (s *Server) HandleTrackOrder(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(chi.URLParam(r, "code"))
	s.renderTrackOrderByCode(w, r, code)
}

// HandlePrivacy renders the privacy policy page.
func (s *Server) HandlePrivacy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.LegalPage(settings, content, "privacy").Render(ctx, w)
}

// HandleTerms renders the terms of service page.
func (s *Server) HandleTerms(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.LegalPage(settings, content, "terms").Render(ctx, w)
}

// HandleCareers renders the careers page.
func (s *Server) HandleCareers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	vacancies, _ := s.Repo.GetVacancies(ctx)
	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.CareersPage(settings, content, vacancies).Render(ctx, w)
}

// HandleShop renders the public service/product catalog page.
func (s *Server) HandleShop(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	services, _ := s.Repo.GetServices(ctx)
	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ShopCatalog(settings, content, services).Render(ctx, w)
}

// HandleVIPClub renders the VIP club page.
func (s *Server) HandleVIPClub(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.VIPClub(settings, content, nil).Render(ctx, w)
}

// HandleRobotsTxt serves crawler directives for SEO and search engines.
func (s *Server) HandleRobotsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write([]byte(exporter.RobotsTxtContent(s.requestBaseURL(r)))) //nolint:gosec // G705: plain-text robots.txt served with text/plain Content-Type
}

// HandleFavicon responds cleanly so browser /favicon.ico requests do not log 404 console errors.
func (s *Server) HandleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusNoContent)
}

// HandleCustomPage renders an admin-managed standalone page routed at /{slug}.
func (s *Server) HandleCustomPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slug := strings.Trim(strings.ToLower(strings.TrimSpace(chi.URLParam(r, "slug"))), "/")
	if models.IsReservedPageSlug(slug) {
		http.NotFound(w, r)
		return
	}

	page, err := s.Repo.GetPageBySlug(ctx, slug)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	isAdmin := s.isAdminRequest(r)
	if !page.IsPublished && !isAdmin {
		http.NotFound(w, r)
		return
	}
	if !page.IsPublished {
		w.Header().Set("Cache-Control", "private, no-cache, no-store, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
	}

	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	services, _ := s.Repo.GetServices(ctx)
	bookedSlots, _ := s.Repo.GetBookedSlots(ctx)
	blocks, _ := s.Repo.GetPageBlocksByPageID(ctx, page.ID)
	resources, _ := s.Repo.GetResources(ctx)
	reviews, _ := s.Repo.GetReviews(ctx)
	branches, _ := s.Repo.GetBranches(ctx)
	vacancies, _ := s.Repo.GetVacancies(ctx)

	content = i18n.LocalizeContent(ctx, content)
	services = i18n.LocalizeServices(ctx, services)

	setReportOnlyCSP(w, settings, content.MapIframe)
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.CustomPage(pages.HomePageData{
		Settings:    settings,
		Content:     content,
		Services:    services,
		BookedSlots: map[string][]string{"": bookedSlots},
		Blocks:      blocks,
		Resources:   resources,
		Reviews:     reviews,
		Branches:    branches,
		Vacancies:   vacancies,
	}, page).Render(ctx, w)
}
