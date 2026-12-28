package server

import (
	"strings"
	"testing"

	"sitecraft/internal/i18n"
)

func FuzzSafeRedirectReferer(f *testing.F) {
	seeds := [][2]string{
		{"", "example.com"},
		{"/", "example.com"},
		{"/blog?page=2", "example.com"},
		{"https://example.com/shop?sort=asc", "example.com"},
		{"https://evil.example/phish", "example.com"},
		{"//evil.example/phish", "example.com"},
		{"/\\evil.example", "example.com"},
		{"javascript:alert(1)", "example.com"},
		{"https://example.com/blog\r\nSet-Cookie: a=b", "example.com"},
		{"http://[::1", "localhost"},
	}
	for _, pair := range seeds {
		f.Add(pair[0], pair[1])
	}

	f.Fuzz(func(t *testing.T, rawReferer string, requestHost string) {
		res := i18n.SafeLocalRedirect(rawReferer, requestHost)
		if !strings.HasPrefix(res, "/") {
			t.Fatalf("redirect target %q must start with '/' (input=%q, host=%q)", res, rawReferer, requestHost)
		}
		if strings.HasPrefix(res, "//") || strings.HasPrefix(res, `/\`) {
			t.Fatalf("redirect target %q enables scheme/backslash open redirect (input=%q)", res, rawReferer)
		}
		if strings.ContainsAny(res, "\r\n") {
			t.Fatalf("redirect target %q contains CR/LF characters", res)
		}
	})
}
