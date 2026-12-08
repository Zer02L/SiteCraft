package data

import (
	"sitecraft/internal/typography"

	"github.com/microcosm-cc/bluemonday"
)

// NewArticleHTMLPolicy returns a bluemonday policy for sanitizing article HTML
// while preserving semantic editorial elements and safe attributes.
func NewArticleHTMLPolicy() *bluemonday.Policy {
	return typography.NewArticleHTMLPolicy()
}

// SanitizeArticleHTML sanitizes untrusted article HTML using the shared policy.
func SanitizeArticleHTML(raw string) string {
	return typography.SanitizeArticleHTML(raw)
}

// StripHTMLTags removes all HTML tags from text.
func StripHTMLTags(raw string) string {
	return typography.StripHTMLTags(raw)
}
