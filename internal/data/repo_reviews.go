package data

import (
	"context"

	"sitecraft/internal/db"
	"sitecraft/internal/models"
)

func reviewFromDB(row db.Review) models.ReviewItem {
	var photos []string
	if row.Photo != "" {
		photos = []string{row.Photo}
	}
	return models.ReviewItem{
		ID:          row.ID,
		AuthorName:  row.AuthorName,
		Rating:      int(row.Rating),
		Comment:     row.Comment,
		OrderID:     row.OrderID,
		Photos:      photos,
		IsPublished: row.IsPublished == 1,
		Source:      row.Source,
		CreatedAt:   row.CreatedAt,
	}
}

// GetReviews returns published reviews.
func (r *Repository) GetReviews(ctx context.Context) ([]models.ReviewItem, error) {
	rows, err := r.queries.ListPublishedReviews(ctx)
	if err != nil {
		return nil, err
	}

	reviews := make([]models.ReviewItem, len(rows))
	for i, row := range rows {
		reviews[i] = reviewFromDB(row)
	}
	return reviews, nil
}

// GetAllReviews returns all reviews (published and pending moderation) for the admin panel.
func (r *Repository) GetAllReviews(ctx context.Context) ([]models.ReviewItem, error) {
	rows, err := r.queries.ListReviews(ctx)
	if err != nil {
		return nil, err
	}

	reviews := make([]models.ReviewItem, len(rows))
	for i, row := range rows {
		reviews[i] = reviewFromDB(row)
	}
	return reviews, nil
}

func (r *Repository) ApproveReview(ctx context.Context, id string) error {
	_, err := r.queries.ApproveReview(ctx, id)
	return err
}

// ToggleReview toggles is_published between 1 and 0.
func (r *Repository) ToggleReview(ctx context.Context, id string) error {
	return r.queries.ToggleReview(ctx, id)
}

// DeleteReview deletes a review by ID.
func (r *Repository) DeleteReview(ctx context.Context, id string) error {
	return r.queries.DeleteReview(ctx, id)
}
