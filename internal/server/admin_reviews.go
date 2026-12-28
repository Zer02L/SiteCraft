package server

import (
	"log/slog"
	"net/http"
	"strings"

	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
)

func (s *Server) HandleAdminTabReviews(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	reviews, _ := s.Repo.GetAllReviews(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ClientReviewsTab(reviews).Render(ctx, w)
}

func (s *Server) renderReviewsTabBody(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	reviews, _ := s.Repo.GetAllReviews(ctx)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.ReviewsTabContent(reviews).Render(ctx, w)
}

func (s *Server) HandleAdminToggleReview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.ToggleReview(ctx, id); err != nil {
		slog.Error("failed to toggle review", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось обновить статус отзыва","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "reviews")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Статус отзыва обновлён","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	// Keep #reviews-tab-root x-data mounted so Alpine does not lose filter scope on swap.
	s.renderReviewsTabBody(w, r)
}

func (s *Server) HandleAdminDeleteReview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := s.Repo.DeleteReview(ctx, id); err != nil {
		slog.Error("failed to delete review", "id", id, "error", err)
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Не удалось удалить отзыв","tone":"error"}}`)
	} else {
		s.publishSiteMutated(ctx, "reviews")
		w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Отзыв удалён","tone":"success"}}`)
	}
	w.Header().Set("HX-Trigger", "refreshChecklist")
	s.renderReviewsTabBody(w, r)
}

func (s *Server) HandleAdminReplyReview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if !parseFormSafe(w, r) {
		return
	}
	replyText := strings.TrimSpace(r.FormValue("reply"))
	slog.InfoContext(ctx, "moderator replied to review", "id", id, "reply_len", len(replyText))
	w.Header().Set("HX-Trigger-After-Settle", `{"admin-toast":{"message":"Ответ на отзыв сохранён","tone":"success"}}`)
	s.renderReviewsTabBody(w, r)
}
