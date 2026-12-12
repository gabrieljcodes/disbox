package proxy

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAuthLoginSetsStateCookieAndQuery(t *testing.T) {
	srv := &Server{
		baseURL:         "https://disbox.example.com",
		discordClientID: "123456",
	}

	req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
	rec := httptest.NewRecorder()
	srv.handleAuthLogin(rec, req)

	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected 307, got %d", rec.Code)
	}

	loc := rec.Header().Get("Location")
	parsed, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("invalid redirect location %q: %v", loc, err)
	}
	state := parsed.Query().Get("state")
	if len(state) != 64 {
		t.Fatalf("expected 64-char hex state, got %q", state)
	}

	var stateCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == oauthStateCookieName {
			stateCookie = c
			break
		}
	}
	if stateCookie == nil {
		t.Fatalf("expected %s cookie to be set", oauthStateCookieName)
	}
	if stateCookie.Value != state {
		t.Fatalf("cookie state %q != query state %q", stateCookie.Value, state)
	}
	if !stateCookie.HttpOnly || !stateCookie.Secure || stateCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected cookie attributes: HttpOnly=%v Secure=%v SameSite=%v",
			stateCookie.HttpOnly, stateCookie.Secure, stateCookie.SameSite)
	}
}

func TestAuthCallbackValidation(t *testing.T) {
	srv := &Server{baseURL: "https://disbox.example.com"}

	t.Run("provider access_denied", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/callback?error=access_denied", nil)
		rec := httptest.NewRecorder()
		srv.handleAuthCallback(rec, req)

		if got := rec.Header().Get("Location"); got != "/dashboard?error=oauth_cancelled" {
			t.Fatalf("expected oauth_cancelled redirect, got %q", got)
		}
	})

	t.Run("missing state cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/callback?code=abc&state=xyz", nil)
		rec := httptest.NewRecorder()
		srv.handleAuthCallback(rec, req)

		if got := rec.Header().Get("Location"); got != "/dashboard?error=oauth_state_mismatch" {
			t.Fatalf("expected oauth_state_mismatch redirect, got %q", got)
		}
	})

	t.Run("mismatched state", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/callback?code=abc&state=wrong", nil)
		req.AddCookie(&http.Cookie{Name: oauthStateCookieName, Value: "expected"})
		rec := httptest.NewRecorder()
		srv.handleAuthCallback(rec, req)

		if got := rec.Header().Get("Location"); got != "/dashboard?error=oauth_state_mismatch" {
			t.Fatalf("expected oauth_state_mismatch redirect, got %q", got)
		}
	})

	t.Run("missing code with valid state", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/callback?state=good", nil)
		req.AddCookie(&http.Cookie{Name: oauthStateCookieName, Value: "good"})
		rec := httptest.NewRecorder()
		srv.handleAuthCallback(rec, req)

		if got := rec.Header().Get("Location"); got != "/dashboard?error=oauth_failed" {
			t.Fatalf("expected oauth_failed redirect, got %q", got)
		}
	})
}

func TestSecurityHeadersMiddleware(t *testing.T) {
	srv := &Server{baseURL: "http://localhost:8080"}
	handler := srv.withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	t.Run("http request omits HSTS", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://localhost:8080/dashboard", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		h := rec.Header()
		if h.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("missing nosniff header")
		}
		if h.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("missing X-Frame-Options: DENY")
		}
		if !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Fatalf("missing CSP frame-ancestors 'none'")
		}
		if h.Get("Strict-Transport-Security") != "" {
			t.Fatalf("HSTS should not be set on plain HTTP")
		}
	})

	t.Run("https forwarded request sets HSTS", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://localhost:8080/dashboard", nil)
		req.Header.Set("X-Forwarded-Proto", "https")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Header().Get("Strict-Transport-Security") == "" {
			t.Fatalf("expected HSTS header when X-Forwarded-Proto is https")
		}
	})
}

func TestSpeedtestRequiresAuth(t *testing.T) {
	srv := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/v1/speedtest?size=1024", nil)
	rec := httptest.NewRecorder()
	srv.handleSpeedtest(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized, got %d", rec.Code)
	}
}
