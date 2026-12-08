package server

import (
	"encoding/json"
	"encoding/xml"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"sitecraft/internal/auth"
	"sitecraft/internal/data"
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

	isAdmin := s.SessionMgr != nil && s.SessionMgr.GetBool(ctx, auth.SessionKeyAdminAuth)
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

	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.BlogPost(settings, content, articleItem, allArticles).Render(ctx, w)
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

func formatSitemapDate(raw, fallback string) string {
	if t := models.ParsePublishDate(raw); !t.IsZero() {
		return t.Format("2006-01-02")
	}
	return fallback
}

// HandleSitemap generates a dynamic XML sitemap including published articles and pages.
func (s *Server) HandleSitemap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	baseURL := s.requestBaseURL(r)
	today := time.Now().UTC().Format("2006-01-02")

	settings, _ := s.Repo.GetSiteSettings(ctx)

	seen := make(map[string]struct{})
	var urls []sitemapURL
	addURL := func(path, lastmod string) {
		if path == "" || path[0] != '/' {
			path = "/" + path
		}
		loc := baseURL + path
		if _, exists := seen[loc]; exists {
			return
		}
		seen[loc] = struct{}{}
		urls = append(urls, sitemapURL{Loc: loc, LastMod: lastmod})
	}

	addURL("/", today)
	addURL("/shop", today)
	if settings.EnableCareers {
		addURL("/careers", today)
	}
	if settings.EnableTracker {
		addURL("/track", today)
	}
	addURL("/privacy", today)
	addURL("/terms", today)

	if settings.EnableBlog {
		addURL("/blog", today)
		if articles, err := s.Repo.GetArticles(ctx); err == nil {
			for _, a := range articles {
				if !a.IsLive() || strings.TrimSpace(a.Slug) == "" {
					continue
				}
				addURL("/blog/"+a.Slug, formatSitemapDate(a.PublishedAt, today))
			}
		}
	}

	if customPages, err := s.Queries.ListPages(ctx); err == nil {
		for _, p := range customPages {
			slug := strings.Trim(strings.TrimSpace(p.Slug), "/")
			if p.IsPublished != 1 || slug == "" || slug == "home" {
				continue
			}
			addURL("/"+slug, formatSitemapDate(p.UpdatedAt, today))
		}
	}

	payload, err := xml.MarshalIndent(sitemapURLSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  urls,
	}, "", "  ")
	if err != nil {
		http.Error(w, "Failed to generate sitemap", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(payload)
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

	orderItem := &models.ServiceOrder{
		OrderCode:     order.OrderCode,
		ClientName:    order.ClientName,
		ClientPhone:   order.ClientPhone,
		ItemTitle:     order.ItemTitle,
		CurrentStage:  order.CurrentStage,
		TotalAmount:   order.TotalAmount,
		IsPaid:        order.IsPaid == 1,
		StagesHistory: stages,
		Notes:         order.Notes,
	}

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
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.LegalPage(settings, content, "privacy").Render(ctx, w)
}

// HandleTerms renders the terms of service page.
func (s *Server) HandleTerms(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.LegalPage(settings, content, "terms").Render(ctx, w)
}

// HandleCareers renders the careers page.
func (s *Server) HandleCareers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	vacancies, _ := s.Repo.GetVacancies(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.CareersPage(settings, content, vacancies).Render(ctx, w)
}

// HandleShop renders the public service/product catalog page.
func (s *Server) HandleShop(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	services, _ := s.Repo.GetServices(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ShopCatalog(settings, content, services).Render(ctx, w)
}

// HandleVIPClub renders the VIP club page.
func (s *Server) HandleVIPClub(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.VIPClub(settings, content, nil).Render(ctx, w)
}

// HandleRobotsTxt serves crawler directives for SEO and search engines.
func (s *Server) HandleRobotsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write([]byte("User-agent: *\nAllow: /\nDisallow: /admin/\nDisallow: /client/\n"))
}

// HandleFavicon responds cleanly so browser /favicon.ico requests do not log 404 console errors.
func (s *Server) HandleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusNoContent)
}
