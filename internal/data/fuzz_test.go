package data

import (
	"strings"
	"testing"
)

func FuzzSanitizeArticleHTML(f *testing.F) {
	seeds := []string{
		"",
		"<p>Normal paragraph</p>",
		`<script>alert(1)</script><p>ok</p>`,
		`<img src=x onerror="alert(1)">`,
		`<a href="javascript:alert(1)">click</a>`,
		`<a href="JaVaScRiPt:alert(1)">click</a>`,
		`<svg onload=alert(1)><script>evil()</script></svg>`,
		`<iframe src="https://evil.example"></iframe>`,
		`<object data="data:text/html,<script>alert(1)</script>"></object>`,
		`<div><!--[if gte IE 4]><script>alert(1)</script><![endif]--></div>`,
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		out := SanitizeArticleHTML(raw)
		lower := strings.ToLower(out)
		for _, forbidden := range []string{"<script", "<iframe", "<object", `href="javascript:`} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("SanitizeArticleHTML left dangerous markup %q in output %q", forbidden, out)
			}
		}
	})
}
