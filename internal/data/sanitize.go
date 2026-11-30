package data

import "github.com/microcosm-cc/bluemonday"

// NewArticleHTMLPolicy returns a bluemonday policy for sanitizing article HTML
// while preserving semantic editorial elements and safe attributes.
func NewArticleHTMLPolicy() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowElements("figure", "figcaption", "article", "section", "header", "footer", "aside")
	p.AllowAttrs("class", "id").Globally()
	p.AllowStyles("text-align", "color", "background-color").Globally()
	p.AllowAttrs("src", "alt", "title", "width", "height", "loading").OnElements("img")
	p.AllowAttrs("href", "target", "rel", "title").OnElements("a")
	p.AllowAttrs("controls", "src", "preload").OnElements("audio", "video")
	p.AllowAttrs("colspan", "rowspan").OnElements("td", "th")
	return p
}

var (
	articleHTMLPolicy = NewArticleHTMLPolicy()
	strictTextPolicy  = bluemonday.StrictPolicy()
)

// SanitizeArticleHTML sanitizes untrusted article HTML using the shared policy.
func SanitizeArticleHTML(raw string) string {
	return articleHTMLPolicy.Sanitize(raw)
}

// StripHTMLTags removes all HTML tags from text.
func StripHTMLTags(raw string) string {
	return strictTextPolicy.Sanitize(raw)
}
