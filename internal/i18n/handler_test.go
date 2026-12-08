package i18n

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleSetLang_OpenRedirectProtection(t *testing.T) {
	cases := []struct {
		name    string
		referer string
		want    string
	}{
		{name: "empty referer", referer: "", want: "/"},
		{name: "local relative path", referer: "/blog?page=2&lang=en", want: "/blog?page=2"},
		{name: "same host absolute", referer: "https://example.com/shop?lang=ru&cat=1", want: "/shop?cat=1"},
		{name: "external domain blocked", referer: "https://evil.com/phish", want: "/"},
		{name: "protocol relative blocked", referer: "//evil.com/phish", want: "/"},
		{name: "backslash blocked", referer: `/\evil.com`, want: "/"},
		{name: "crlf blocked", referer: "/ok\r\nLocation: https://evil.com", want: "/"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/api/lang/en", nil)
			req.Host = "example.com"
			if tc.referer != "" {
				req.Header.Set("Referer", tc.referer)
			}
			req.SetPathValue("code", "en")

			rr := httptest.NewRecorder()
			HandleSetLang(rr, req)

			if rr.Code != http.StatusSeeOther {
				t.Fatalf("expected 303, got %d", rr.Code)
			}
			if got := rr.Header().Get("Location"); got != tc.want {
				t.Fatalf("Location = %q, want %q", got, tc.want)
			}
		})
	}
}
