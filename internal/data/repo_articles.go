package data

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"sitecraft/internal/db"
	"sitecraft/internal/models"

	"github.com/google/uuid"
)

func splitTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func articleFromDB(row db.Article) models.ArticleItem {
	return models.ArticleItem{
		ID:             row.ID,
		Title:          row.Title,
		Slug:           row.Slug,
		Excerpt:        row.Excerpt,
		Content:        row.Content,
		CoverImage:     row.CoverImage,
		AuthorName:     row.AuthorName,
		PublishedAt:    row.PublishedAt,
		IsPublished:    row.IsPublished == 1,
		IsDeleted:      row.IsDeleted == 1,
		DeletedAt:      row.DeletedAt,
		ViewsCount:     int(row.ViewsCount),
		SEOTitle:       row.SeoTitle,
		SEODescription: row.SeoDescription,
		Tags:           splitTags(row.Tags),
	}
}

// GetArticles returns published articles.
func (r *Repository) GetArticles(ctx context.Context) ([]models.ArticleItem, error) {
	c := r.Cache()
	if cached, ok := c.GetArticles(); ok {
		return cached, nil
	}

	rows, err := r.queries.ListPublishedArticles(ctx)
	if err != nil {
		return nil, err
	}

	articles := make([]models.ArticleItem, len(rows))
	for i, row := range rows {
		articles[i] = articleFromDB(row)
	}
	c.SetArticles(articles)
	return articles, nil
}

// GetAllArticles returns all non-deleted articles (including drafts and scheduled) for the admin panel.
func (r *Repository) GetAllArticles(ctx context.Context) ([]models.ArticleItem, error) {
	rows, err := r.queries.ListArticles(ctx)
	if err != nil {
		return nil, err
	}
	articles := make([]models.ArticleItem, len(rows))
	for i, row := range rows {
		articles[i] = articleFromDB(row)
	}
	return articles, nil
}

// GetTrashedArticles returns soft-deleted articles in the trash bin.
func (r *Repository) GetTrashedArticles(ctx context.Context) ([]models.ArticleItem, error) {
	rows, err := r.queries.ListDeletedArticles(ctx)
	if err != nil {
		return nil, err
	}
	articles := make([]models.ArticleItem, len(rows))
	for i, row := range rows {
		articles[i] = articleFromDB(row)
	}
	return articles, nil
}

// GetArticleByID returns an article by ID.
func (r *Repository) GetArticleByID(ctx context.Context, id string) (models.ArticleItem, error) {
	art, err := r.queries.GetArticleByID(ctx, id)
	if err != nil {
		return models.ArticleItem{}, err
	}
	return articleFromDB(art), nil
}

// SaveArticle creates or updates an article and invalidates articles cache.
func (r *Repository) SaveArticle(ctx context.Context, item models.ArticleItem) error {
	item.Content = SanitizeArticleHTML(item.Content)

	pubInt := int64(0)
	if item.IsPublished {
		pubInt = 1
	}
	tags := strings.Join(item.Tags, ",")

	var err error
	if item.ID != "" {
		_, err = r.queries.UpdateArticle(ctx, db.UpdateArticleParams{
			ID:             item.ID,
			Title:          item.Title,
			Slug:           item.Slug,
			Excerpt:        item.Excerpt,
			Content:        item.Content,
			CoverImage:     item.CoverImage,
			AuthorName:     item.AuthorName,
			PublishedAt:    item.PublishedAt,
			IsPublished:    pubInt,
			SeoTitle:       item.SEOTitle,
			SeoDescription: item.SEODescription,
			Tags:           tags,
		})
		if errors.Is(err, sql.ErrNoRows) {
			_, err = r.queries.CreateArticle(ctx, db.CreateArticleParams{
				ID:             item.ID,
				Title:          item.Title,
				Slug:           item.Slug,
				Excerpt:        item.Excerpt,
				Content:        item.Content,
				CoverImage:     item.CoverImage,
				AuthorName:     item.AuthorName,
				PublishedAt:    item.PublishedAt,
				IsPublished:    pubInt,
				SeoTitle:       item.SEOTitle,
				SeoDescription: item.SEODescription,
				Tags:           tags,
			})
		}
	} else {
		_, err = r.queries.CreateArticle(ctx, db.CreateArticleParams{
			ID:             uuid.New().String(),
			Title:          item.Title,
			Slug:           item.Slug,
			Excerpt:        item.Excerpt,
			Content:        item.Content,
			CoverImage:     item.CoverImage,
			AuthorName:     item.AuthorName,
			PublishedAt:    item.PublishedAt,
			IsPublished:    pubInt,
			SeoTitle:       item.SEOTitle,
			SeoDescription: item.SEODescription,
			Tags:           tags,
		})
	}
	if err != nil {
		return err
	}
	r.Cache().InvalidateArticles()
	return nil
}

// ToggleArticle toggles publication status of an article and invalidates articles cache.
func (r *Repository) ToggleArticle(ctx context.Context, id string) error {
	art, err := r.queries.GetArticleByID(ctx, id)
	if err != nil {
		return err
	}
	newPub := int64(1)
	if art.IsPublished == 1 {
		newPub = 0
	}
	_, err = r.queries.UpdateArticle(ctx, db.UpdateArticleParams{
		ID:             art.ID,
		Title:          art.Title,
		Slug:           art.Slug,
		Excerpt:        art.Excerpt,
		Content:        art.Content,
		CoverImage:     art.CoverImage,
		AuthorName:     art.AuthorName,
		PublishedAt:    art.PublishedAt,
		IsPublished:    newPub,
		SeoTitle:       art.SeoTitle,
		SeoDescription: art.SeoDescription,
		Tags:           art.Tags,
	})
	if err != nil {
		return err
	}
	r.Cache().InvalidateArticles()
	return nil
}

// SoftDeleteArticle soft deletes an article and invalidates articles cache.
func (r *Repository) SoftDeleteArticle(ctx context.Context, id string) error {
	if err := r.queries.SoftDeleteArticle(ctx, id); err != nil {
		return err
	}
	r.Cache().InvalidateArticles()
	return nil
}

// RestoreArticle restores a soft-deleted article from trash.
func (r *Repository) RestoreArticle(ctx context.Context, id string) error {
	if err := r.queries.RestoreArticle(ctx, id); err != nil {
		return err
	}
	r.Cache().InvalidateArticles()
	return nil
}

// DeleteArticlePermanent permanently removes an article by ID.
func (r *Repository) DeleteArticlePermanent(ctx context.Context, id string) error {
	if err := r.queries.DeleteArticle(ctx, id); err != nil {
		return err
	}
	r.Cache().InvalidateArticles()
	return nil
}

// EmptyArticlesTrash permanently removes all soft-deleted articles.
func (r *Repository) EmptyArticlesTrash(ctx context.Context) error {
	if err := r.queries.PurgeDeletedArticles(ctx); err != nil {
		return err
	}
	r.Cache().InvalidateArticles()
	return nil
}
