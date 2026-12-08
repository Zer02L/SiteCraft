package exporter

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"sitecraft/internal/data"
	"sitecraft/ui"
	"sitecraft/ui/pages"
)

// ExportStaticSite renders the landing page and copies static assets into outputDir
func ExportStaticSite(repo *data.Repository, outputDir string) error {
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

	// 1. Render index.html via Templ
	var buf bytes.Buffer
	component := pages.Home(pages.HomePageData{
		Settings:    settings,
		Content:     content,
		Services:    services,
		BookedSlots: map[string][]string{"": bookedSlots},
		Blocks:      blocks,
		Resources:   resources,
		Reviews:     reviews,
		Branches:    branches,
		Vacancies:   vacancies,
	})
	if err := component.Render(ctx, &buf); err != nil {
		return fmt.Errorf("failed to render home page template: %w", err)
	}

	indexPath := filepath.Join(outputDir, "index.html")
	if err := os.WriteFile(indexPath, buf.Bytes(), 0644); err != nil { //nolint:gosec // G306: static site HTML must be web-server readable
		return fmt.Errorf("failed to write index.html: %w", err)
	}

	// 2. Render Blog and articles if enabled
	articles, _ := repo.GetArticles(ctx)
	if len(articles) > 0 {
		blogDir := filepath.Join(outputDir, "blog")
		_ = os.MkdirAll(blogDir, 0o750)

		var blogBuf bytes.Buffer
		if err := pages.BlogList(settings, content, articles, "").Render(ctx, &blogBuf); err == nil {
			_ = os.WriteFile(filepath.Join(blogDir, "index.html"), blogBuf.Bytes(), 0644) //nolint:gosec // G306: static site HTML must be web-server readable
		}

		for _, a := range articles {
			artDir := filepath.Join(blogDir, a.Slug)
			_ = os.MkdirAll(artDir, 0o750)
			var artBuf bytes.Buffer
			if err := pages.BlogPost(settings, content, a, articles).Render(ctx, &artBuf); err == nil {
				_ = os.WriteFile(filepath.Join(artDir, "index.html"), artBuf.Bytes(), 0644) //nolint:gosec // G306: static site HTML must be web-server readable
			}
		}
	}

	// 3. Copy static assets (ui.AssetsFS() -> outputDir/assets)
	assetsDst := filepath.Join(outputDir, "assets")
	if err := copyFS(ui.AssetsFS(), assetsDst); err != nil {
		return fmt.Errorf("failed to copy assets: %w", err)
	}

	return nil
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

		dstFile, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644) //nolint:gosec // G302: exported static assets must be web-server readable
		if err != nil {
			return err
		}
		defer dstFile.Close()

		_, err = io.Copy(dstFile, srcFile)
		return err
	})
}
