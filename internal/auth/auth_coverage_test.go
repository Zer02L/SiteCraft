package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"sitecraft/internal/db"
)

func TestAuthCoverage_CSRFAndMiddleware(t *testing.T) {
	conn, _, err := db.Open("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	t.Setenv("APP_ENV", "production")
	sm := NewSessionManager(conn, false)
	if !sm.Cookie.Secure {
		t.Fatal("expected Secure cookie when APP_ENV=production")
	}
	CloseSessionManager(sm)
	CloseSessionManager(nil)

	t.Setenv("APP_ENV", "")
	t.Setenv("SITECRAFT_ENV", "production")
	sm = NewSessionManager(conn, false)
	if !sm.Cookie.Secure {
		t.Fatal("expected Secure cookie when SITECRAFT_ENV=production")
	}
	CloseSessionManager(sm)

	t.Setenv("SITECRAFT_ENV", "")
	t.Setenv("COOKIE_SECURE", "")
	sm = NewSessionManager(conn, false)
	defer CloseSessionManager(sm)

	protected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := CSRFTokenFromContext(r.Context())
		if tok == "" && CSRFToken(r) != "" {
			tok = CSRFToken(r)
		}
		if tok == "" {
			http.Error(w, "missing csrf", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})

	csrfMW := CSRFProtection("/api/custom-exempt")(protected)

	// Safe GET obtains token & CSRF cookie
	getReq := httptest.NewRequest(http.MethodGet, "/admin/login", nil)
	getRR := httptest.NewRecorder()
	csrfMW.ServeHTTP(getRR, getReq)
	if getRR.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", getRR.Code)
	}
	if getRR.Body.String() != "ok" {
		t.Fatalf("expected 'ok' body, got %q", getRR.Body.String())
	}

	// Unsafe POST without token -> 400
	postNoToken := httptest.NewRequest(http.MethodPost, "/admin/save", nil)
	postNoTokenRR := httptest.NewRecorder()
	csrfMW.ServeHTTP(postNoTokenRR, postNoToken)
	if postNoTokenRR.Code != http.StatusBadRequest {
		t.Fatalf("POST without CSRF status = %d, want 400", postNoTokenRR.Code)
	}

	// Unsafe POST to exempt prefixes -> 200
	for _, path := range []string{"/api/custom-exempt/hook", "/api/webhook/pay", "/api/telegram/bot"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		rr := httptest.NewRecorder()
		csrfMW.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("exempt POST %s status = %d, want 200", path, rr.Code)
		}
	}

	// RequireAdminAuth with HTMX header returns 401 + HX-Redirect
	authMW := sm.LoadAndSave(RequireAdminAuth(sm, "")(protected))
	htmxReq := httptest.NewRequest(http.MethodGet, "/admin/tab/leads", nil)
	htmxReq.Header.Set("HX-Request", "true")
	htmxRR := httptest.NewRecorder()
	authMW.ServeHTTP(htmxRR, htmxReq)
	if htmxRR.Code != http.StatusUnauthorized || htmxRR.Header().Get("HX-Redirect") != "/admin/login" {
		t.Fatalf("HTMX unauth got status=%d HX-Redirect=%q", htmxRR.Code, htmxRR.Header().Get("HX-Redirect"))
	}

	// Session login & clear lifecycle
	loginHandler := sm.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			if err := SetAdminSession(r.Context(), sm, "admin@test"); err != nil {
				t.Fatalf("SetAdminSession: %v", err)
			}
			return
		}
		if r.URL.Path == "/logout" {
			if err := ClearAdminSession(r.Context(), sm); err != nil {
				t.Fatalf("ClearAdminSession: %v", err)
			}
		}
	}))
	rec1 := httptest.NewRecorder()
	loginHandler.ServeHTTP(rec1, httptest.NewRequest(http.MethodPost, "/login", nil))
	cookies := rec1.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie after SetAdminSession")
	}

	req2 := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req2.AddCookie(cookies[0])
	rec2 := httptest.NewRecorder()
	loginHandler.ServeHTTP(rec2, req2)

	authCheckReq := httptest.NewRequest(http.MethodGet, "/admin/tab/leads", nil)
	for _, c := range rec2.Result().Cookies() {
		authCheckReq.AddCookie(c)
	}
	authCheckRR := httptest.NewRecorder()
	authMW.ServeHTTP(authCheckRR, authCheckReq)
	if authCheckRR.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 redirect after ClearAdminSession, got %d", authCheckRR.Code)
	}
}

func TestAuthCoverage_SQLStoreDeleteExpired(t *testing.T) {
	conn, _, err := db.Open("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	store := NewSQLStore(conn, false)
	defer store.Close()

	if err := store.Commit("expired-tok", []byte("old"), time.Now().Add(-10*time.Minute)); err != nil {
		t.Fatalf("Commit expired: %v", err)
	}
	if err := store.Commit("live-tok", []byte("new"), time.Now().Add(10*time.Minute)); err != nil {
		t.Fatalf("Commit live: %v", err)
	}
	if err := store.deleteExpired(); err != nil {
		t.Fatalf("deleteExpired: %v", err)
	}
	if _, found, err := store.Find("expired-tok"); err != nil || found {
		t.Fatalf("expired token should be gone (found=%v, err=%v)", found, err)
	}
	got, found, err := store.Find("live-tok")
	if err != nil || !found || string(got) != "new" {
		t.Fatalf("live token mismatch: got=(%q,%v,%v)", string(got), found, err)
	}
	if err := store.Delete("live-tok"); err != nil {
		t.Fatalf("Delete live token: %v", err)
	}
}
