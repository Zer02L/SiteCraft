package importer

import (
	"encoding/xml"
	"strings"
	"testing"

	"sitecraft/internal/data"
)

func FuzzWordPressImport(f *testing.F) {
	seeds := []string{
		"",
		`<item><title>Тест</title><wp:post_type>post</wp:post_type><wp:status>publish</wp:status><content:encoded><![CDATA[<!-- wp:paragraph --><p>Привет</p><!-- /wp:paragraph -->[caption]<img>Подпись[/caption][embed]https://example.com[/embed]]]></content:encoded></item>`,
		`<item><title><unclosed></title></item>`,
		`<item><wp:postmeta><wp:meta_key>_yoast_wpseo_title</wp:meta_key><wp:meta_value>SEO</wp:meta_value></wp:postmeta></item>`,
		"<p onclick='alert(1)'>text</p><script>bad()</script>",
		"   Привет   Мир --- 2026!   ",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	policy := data.NewArticleHTMLPolicy()
	f.Fuzz(func(t *testing.T, raw string) {
		dec := xml.NewDecoder(strings.NewReader(raw))
		var item WXRItem
		_ = dec.Decode(&item)

		cleaned := CleanContent(raw, true, true, policy)
		if strings.Contains(strings.ToLower(cleaned), "<script") {
			t.Fatalf("CleanContent left <script in output %q", cleaned)
		}

		slug := Slugify(raw)
		if slug == "" {
			t.Fatalf("Slugify returned empty string for input %q", raw)
		}
	})
}
