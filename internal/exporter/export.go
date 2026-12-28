package exporter

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"sitecraft/internal/data"
	"sitecraft/internal/models"
	"sitecraft/ui"
	"sitecraft/ui/pages"

	"github.com/a-h/templ"
)

// ExportOptions configures full static site export output.
type ExportOptions struct {
	BaseURL  string
	MediaDir string
}

var mediaCacheAliases = map[string]string{
	"150x150":   "thumb",
	"320x240":   "sm",
	"640x480":   "md",
	"1200x800":  "lg",
	"1920x1280": "xl",
}

// ExportStaticSite renders the site into outputDir with default options.
func ExportStaticSite(repo *data.Repository, outputDir string) error {
	return ExportStaticSiteWithOptions(repo, outputDir, ExportOptions{})
}

// ExportStaticSiteWithOptions renders all public SSR pages, SEO files, embedded assets, and media into outputDir.
func ExportStaticSiteWithOptions(repo *data.Repository, outputDir string, opts ExportOptions) error {
	if err := os.MkdirAll(outputDir, 0o750); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	ctx := context.Background()
	settings, _ := repo.GetSiteSettings(ctx)
	content, _ := repo.GetSiteContent(ctx)
	services, _ := repo.GetServices(ctx)
	bookedSlots, _ := repo.GetBookedSlots(ctx)
	blocks, _ := repo.GetPageBlocks(ctx)
	resources, _ := repo.GetResources(ctx)
	reviews, _ := repo.GetReviews(ctx)
	branches, _ := repo.GetBranches(ctx)
	vacancies, _ := repo.GetVacancies(ctx)

	homeData := pages.HomePageData{
		Settings:    settings,
		Content:     content,
		Services:    services,
		BookedSlots: map[string][]string{"": bookedSlots},
		Blocks:      blocks,
		Resources:   resources,
		Reviews:     reviews,
		Branches:    branches,
		Vacancies:   vacancies,
	}

	// 1. Home page
	if err := writeTemplFile(ctx, filepath.Join(outputDir, "index.html"), pages.Home(homeData)); err != nil {
		return fmt.Errorf("failed to write index.html: %w", err)
	}

	// 2. Legal, shop, careers
	if err := writeTemplFile(ctx, filepath.Join(outputDir, "privacy", "index.html"), pages.LegalPage(settings, content, "privacy")); err != nil {
		return fmt.Errorf("failed to write privacy page: %w", err)
	}
	if err := writeTemplFile(ctx, filepath.Join(outputDir, "terms", "index.html"), pages.LegalPage(settings, content, "terms")); err != nil {
		return fmt.Errorf("failed to write terms page: %w", err)
	}
	if err := writeTemplFile(ctx, filepath.Join(outputDir, "shop", "index.html"), pages.ShopCatalog(settings, content, services)); err != nil {
		return fmt.Errorf("failed to write shop page: %w", err)
	}
	if settings.EnableCareers {
		if err := writeTemplFile(ctx, filepath.Join(outputDir, "careers", "index.html"), pages.CareersPage(settings, content, vacancies)); err != nil {
			return fmt.Errorf("failed to write careers page: %w", err)
		}
	}

	// 3. Blog and live articles
	articles, _ := repo.GetArticles(ctx)
	if settings.EnableBlog || len(articles) > 0 {
		var liveArticles []models.ArticleItem
		for _, a := range articles {
			if a.IsLive() && strings.TrimSpace(a.Slug) != "" {
				liveArticles = append(liveArticles, a)
			}
		}
		if err := writeTemplFile(ctx, filepath.Join(outputDir, "blog", "index.html"), pages.BlogList(settings, content, liveArticles, "")); err != nil {
			return fmt.Errorf("failed to write blog index: %w", err)
		}
		for _, a := range liveArticles {
			_ = writeTemplFile(ctx, filepath.Join(outputDir, "blog", a.Slug, "index.html"), pages.BlogPost(settings, content, a, liveArticles))
		}
	}

	// 4. Published custom pages
	if customPages, err := repo.ListPages(ctx); err == nil {
		for _, p := range customPages {
			slug := strings.Trim(strings.ToLower(strings.TrimSpace(p.Slug)), "/")
			if !p.IsPublished || slug == "" || models.IsReservedPageSlug(slug) {
				continue
			}
			pageBlocks, _ := repo.GetPageBlocksByPageID(ctx, p.ID)
			pageData := homeData
			pageData.Blocks = pageBlocks
			_ = writeTemplFile(ctx, filepath.Join(outputDir, slug, "index.html"), pages.CustomPage(pageData, p))
		}
	}

	// 5. sitemap.xml & robots.txt
	sitemapBase := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if sitemapBase == "" {
		sitemapBase = "https://localhost"
	}
	if xmlBytes, err := BuildSitemapXML(ctx, repo, sitemapBase); err == nil {
		if writeErr := os.WriteFile(filepath.Join(outputDir, "sitemap.xml"), xmlBytes, 0o644); writeErr != nil { //nolint:gosec // G306: static sitemap must be web-server readable
			return fmt.Errorf("failed to write sitemap.xml: %w", writeErr)
		}
	} else {
		return fmt.Errorf("failed to build sitemap.xml: %w", err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "robots.txt"), []byte(RobotsTxtContent(opts.BaseURL)), 0o644); err != nil { //nolint:gosec // G306: static robots.txt must be web-server readable
		return fmt.Errorf("failed to write robots.txt: %w", err)
	}
	const staticHeaders = `/*
  X-Content-Type-Options: nosniff
  X-Frame-Options: SAMEORIGIN
  Referrer-Policy: strict-origin-when-cross-origin
  Permissions-Policy: camera=(), microphone=(), geolocation=()
  Content-Security-Policy: frame-ancestors 'self'; object-src 'none'; base-uri 'self'; form-action 'self'
`
	if err := os.WriteFile(filepath.Join(outputDir, "_headers"), []byte(staticHeaders), 0o644); err != nil { //nolint:gosec // G306: static _headers must be web-server readable
		return fmt.Errorf("failed to write _headers: %w", err)
	}

	// 6. Copy embedded static assets
	assetsDst := filepath.Join(outputDir, "assets")
	if err := copyFS(ui.AssetsFS(), assetsDst); err != nil {
		return fmt.Errorf("failed to copy assets: %w", err)
	}

	// 7. Copy uploaded media & cached thumbnails
	if mediaDir := strings.TrimSpace(opts.MediaDir); mediaDir != "" {
		if err := copyMediaDir(mediaDir, filepath.Join(outputDir, "media")); err != nil {
			return fmt.Errorf("failed to copy media: %w", err)
		}
	}

	return nil
}

func writeTemplFile(ctx context.Context, path string, component templ.Component) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := component.Render(ctx, &buf); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644) //nolint:gosec // G306: static site HTML must be web-server readable
}

func copyMediaDir(srcMediaDir, dstMediaDir string) error {
	origDir := filepath.Join(srcMediaDir, "originals")
	if fi, err := os.Stat(origDir); err == nil && fi.IsDir() {
		if err := copyDir(origDir, filepath.Join(dstMediaDir, "raw")); err != nil {
			return err
		}
	}
	cacheDir := filepath.Join(srcMediaDir, "cache")
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		srcSub := filepath.Join(cacheDir, name)
		if err := copyDir(srcSub, filepath.Join(dstMediaDir, name)); err != nil {
			return err
		}
		if alias, ok := mediaCacheAliases[name]; ok {
			if err := copyDir(srcSub, filepath.Join(dstMediaDir, alias)); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyDir(src, dst string) error {
	return copyFS(os.DirFS(src), dst)
}

func copyFS(srcFS fs.FS, dst string) error {
	return fs.WalkDir(srcFS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		targetPath := filepath.Join(dst, path)
		if d.IsDir() {
			return os.MkdirAll(targetPath, 0o750)
		}

		srcFile, err := srcFS.Open(path)
		if err != nil {
			return err
		}
		defer srcFile.Close()

		if err := os.MkdirAll(filepath.Dir(targetPath), 0o750); err != nil {
			return err
		}

		dstFile, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644) //nolint:gosec // G302: exported static assets must be web-server readable
		if err != nil {
			return err
		}
		defer dstFile.Close()

		_, err = io.Copy(dstFile, srcFile)
		return err
	})
}
