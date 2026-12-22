package exporter

import (
	"context"
	"encoding/xml"
	"strings"
	"time"

	"sitecraft/internal/data"
	"sitecraft/internal/models"
)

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

// BuildSitemapXML generates a dynamic XML sitemap including published articles and custom pages.
func BuildSitemapXML(ctx context.Context, repo *data.Repository, baseURL string) ([]byte, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	today := time.Now().UTC().Format("2006-01-02")

	settings, _ := repo.GetSiteSettings(ctx)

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
		if articles, err := repo.GetArticles(ctx); err == nil {
			for _, a := range articles {
				if !a.IsLive() || strings.TrimSpace(a.Slug) == "" {
					continue
				}
				addURL("/blog/"+a.Slug, formatSitemapDate(a.PublishedAt, today))
			}
		}
	}

	if customPages, err := repo.ListPages(ctx); err == nil {
		for _, p := range customPages {
			slug := strings.Trim(strings.TrimSpace(p.Slug), "/")
			if !p.IsPublished || slug == "" || slug == "home" {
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
		return nil, err
	}
	out := make([]byte, 0, len(xml.Header)+len(payload))
	out = append(out, xml.Header...)
	out = append(out, payload...)
	return out, nil
}

// RobotsTxtContent renders crawler directives and optional sitemap reference.
func RobotsTxtContent(baseURL string) string {
	base := "User-agent: *\nAllow: /\nDisallow: /admin/\nDisallow: /client/\n"
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed != "" {
		base += "Sitemap: " + trimmed + "/sitemap.xml\n"
	}
	return base
}
