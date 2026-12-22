package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sitecraft/internal/models"
)

const defaultTurnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

var turnstileHTTPClient = &http.Client{
	Timeout: 3 * time.Second,
}

func (s *Server) verifyTurnstile(ctx context.Context, settings models.SiteSettings, r *http.Request) bool {
	if !settings.EnableTurnstile || strings.TrimSpace(settings.TurnstileSecretKey) == "" {
		return true
	}
	token := strings.TrimSpace(r.FormValue("cf-turnstile-response"))
	if token == "" {
		return false
	}

	verifyURL := s.turnstileVerifyURL
	if verifyURL == "" {
		verifyURL = defaultTurnstileVerifyURL
	}

	form := url.Values{
		"secret":   {settings.TurnstileSecretKey},
		"response": {token},
	}
	if ip := extractClientIP(r); ip != "" {
		form.Set("remoteip", ip)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		slog.Warn("failed to build turnstile verify request", "error", err)
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := turnstileHTTPClient.Do(req)
	if err != nil {
		slog.Warn("turnstile verification request failed", "error", err)
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		slog.Warn("turnstile verification unexpected status", "status", resp.StatusCode)
		return false
	}

	var result struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		slog.Warn("turnstile verification decode failed", "error", err)
		return false
	}
	return result.Success
}
