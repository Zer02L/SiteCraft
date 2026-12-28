package models

import (
	"net/url"
	"strings"
)

// RedirectRule represents a URL redirection rule (e.g. 301 Moved Permanently)
// used to preserve SEO rankings during migrations from WordPress or legacy platforms.
type RedirectRule struct {
	ID         string `json:"id"`
	SourcePath string `json:"source_path"`
	TargetPath string `json:"target_path"`
	StatusCode int    `json:"status_code"`
	CreatedAt  string `json:"created_at"`
}

// IsSafeRedirectTarget validates that a redirect or cover URL is a safe relative path
// or an absolute http/https URL without control characters or backslashes.
func IsSafeRedirectTarget(target string) bool {
	if target == "" || strings.ContainsAny(target, "\r\n\x00\\") {
		return false
	}
	if strings.HasPrefix(target, "/") {
		return !strings.HasPrefix(target, "//")
	}
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	return (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && u.Host != ""
}
