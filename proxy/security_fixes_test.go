package proxy

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func newSecurityTestServer(t *testing.T, encKey string, admins ...string) (*Server, *Store, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	st := NewStore(db, encKey)
	if err := st.CreateTables(); err != nil {
		t.Fatalf("CreateTables: %v", err)
	}
	srv := &Server{
		baseURL:         "https://relais.example.com",
		discordClientID: "test-client",
		adminUsers:      admins,
		store:           st,
		downloads:       make(map[string]*DownloadEntry),
		apiRateLimits:   make(map[string]time.Time),
	}
	return srv, st, db
}

func TestCheckAccess_UUIDAndSnowflakeConsistency(t *testing.T) {
	srv, st, _ := newSecurityTestServer(t, "0123456789abcdef0123456789abcdef", "999888777")

	adminUUID, err := st.GetOrCreateUser("discord", "999888777", "admin", "")
	if err != nil {
		t.Fatalf("GetOrCreateUser admin: %v", err)
	}
	userUUID, err := st.GetOrCreateUser("discord", "111222333", "user", "")
	if err != nil {
		t.Fatalf("GetOrCreateUser user: %v", err)
	}

	// Admin recognized by both Snowflake and internal UUID even under whitelist
	_ = st.SetSetting("whitelist_enabled", "true")
	_ = st.SetSetting("blacklist_enabled", "false")
	if ok, _ := srv.CheckAccess("999888777"); !ok {
		t.Fatal("admin Snowflake should pass CheckAccess")
	}
	if ok, _ := srv.CheckAccess(adminUUID); !ok {
		t.Fatal("admin UUID should pass CheckAccess")
	}

	// Whitelist applies to both UUID and Snowflake
	if ok, _ := srv.CheckAccess("111222333"); ok {
		t.Fatal("non-whitelisted Snowflake should be denied")
	}
	if err := st.AddToAccessList(userUUID, "whitelist", "admin"); err != nil {
		t.Fatalf("AddToAccessList: %v", err)
	}
	if ok, _ := srv.CheckAccess("111222333"); !ok {
		t.Fatal("whitelisted Snowflake should be allowed")
	}
	if ok, _ := srv.CheckAccess(userUUID); !ok {
		t.Fatal("whitelisted UUID should be allowed")
	}

	// Blacklist blocks both UUID and Snowflake
	_ = st.SetSetting("whitelist_enabled", "false")
	_ = st.SetSetting("blacklist_enabled", "true")
	_ = st.AddToAccessList(userUUID, "blacklist", "admin")
	if ok, _ := srv.CheckAccess("111222333"); ok {
		t.Fatal("blacklisted Snowflake must be blocked")
	}
	if ok, _ := srv.CheckAccess(userUUID); ok {
		t.Fatal("blacklisted UUID must be blocked")
	}
}

func TestResolveUser_DeniesRevokedSession(t *testing.T) {
	srv, st, _ := newSecurityTestServer(t, "0123456789abcdef0123456789abcdef")
	_ = st.SetSetting("whitelist_enabled", "true")

	uid, err := st.GetOrCreateUser("discord", "222333444", "alice", "")
	if err != nil {
		t.Fatalf("GetOrCreateUser: %v", err)
	}
	_ = st.AddToAccessList(uid, "whitelist", "admin")
	if err := st.SaveSession("sess_revoked_test", uid); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "relais_session", Value: "sess_revoked_test"})
	w := httptest.NewRecorder()
	if gotID, ok := srv.resolveUser(w, req); !ok || gotID != uid {
		t.Fatalf("expected valid session before revocation, got ok=%v id=%q", ok, gotID)
	}

	st.RemoveFromAccessList(uid)
	w2 := httptest.NewRecorder()
	if _, ok := srv.resolveUser(w2, req); ok {
		t.Fatal("expected revoked session to be rejected by resolveUser")
	}
	if w2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for revoked session, got %d", w2.Code)
	}
}

func TestGetSessionUser_ExpiresAfterMaxAge(t *testing.T) {
	_, st, db := newSecurityTestServer(t, "0123456789abcdef0123456789abcdef")
	uid, _ := st.GetOrCreateUser("discord", "333444555", "bob", "")
	if err := st.SaveSession("sess_old", uid); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	expiredAt := time.Now().Add(-31 * 24 * time.Hour).UTC().Format("2006-01-02 15:04:05")
	if _, err := db.Exec("UPDATE user_sessions SET created_at = $1 WHERE session_token = 'sess_old'", expiredAt); err != nil {
		t.Fatalf("backdate session: %v", err)
	}
	if _, _, _, ok := st.GetSessionUser("sess_old"); ok {
		t.Fatal("expected expired session to be rejected")
	}
}

func TestCloudDecryptFailure_ReturnsErrorNotCiphertext(t *testing.T) {
	_, stA, db := newSecurityTestServer(t, "0123456789abcdef0123456789abcdef")
	stB := NewStore(db, "fedcba9876543210fedcba9876543210")

	uid, _ := stA.GetOrCreateUser("discord", "444555666", "carol", "")
	if err := stA.SaveCloudConfig(uid, CloudConfig{Google: "ya29.secret"}); err != nil {
		t.Fatalf("SaveCloudConfig: %v", err)
	}
	if _, err := stB.GetCloudConfig(uid); err == nil {
		t.Fatal("GetCloudConfig must fail when decryption fails")
	}
	if val, err := stB.GetCloudProviderToken(uid, "google_token"); err == nil || val != "" {
		t.Fatalf("GetCloudProviderToken must return empty+err on decrypt failure, got val=%q err=%v", val, err)
	}
}

func TestOAuthStateValidation(t *testing.T) {
	srv, _, _ := newSecurityTestServer(t, "0123456789abcdef0123456789abcdef")

	wLogin := httptest.NewRecorder()
	srv.handleAuthLogin(wLogin, httptest.NewRequest(http.MethodGet, "/auth/login", nil))
	loc := wLogin.Header().Get("Location")
	if !strings.Contains(loc, "state=") {
		t.Fatalf("expected state parameter in authorize URL, got %q", loc)
	}

	var stateCookie *http.Cookie
	for _, c := range wLogin.Result().Cookies() {
		if c.Name == "relais_oauth_state" {
			stateCookie = c
		}
	}
	if stateCookie == nil || stateCookie.Value == "" {
		t.Fatal("expected relais_oauth_state cookie")
	}

	wBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodGet, "/auth/callback?code=abc&state=wrong", nil)
	reqBad.AddCookie(stateCookie)
	srv.handleAuthCallback(wBad, reqBad)
	if !strings.Contains(wBad.Header().Get("Location"), "error=invalid_state") {
		t.Fatalf("expected invalid_state redirect, got %q", wBad.Header().Get("Location"))
	}
	wCancel := httptest.NewRecorder()
	reqCancel := httptest.NewRequest(http.MethodGet, "/auth/callback?error=access_denied&state="+stateCookie.Value, nil)
	reqCancel.AddCookie(stateCookie)
	srv.handleAuthCallback(wCancel, reqCancel)
	if !strings.Contains(wCancel.Header().Get("Location"), "error=oauth_cancelled") {
		t.Fatalf("expected oauth_cancelled redirect, got %q", wCancel.Header().Get("Location"))
	}
}

func TestSpeedtestRequiresAuth(t *testing.T) {
	srv, st, _ := newSecurityTestServer(t, "0123456789abcdef0123456789abcdef")
	w := httptest.NewRecorder()
	srv.handleSpeedtest(w, httptest.NewRequest(http.MethodGet, "/api/v1/relay/speedtest?size=1024", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 from unauthenticated speedtest, got %d", w.Code)
	}

	uid, _ := st.GetOrCreateUser("discord", "555666777", "dave", "")
	_ = st.SaveSession("sess_speed", uid)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/relay/speedtest?size=1024", nil)
	req.AddCookie(&http.Cookie{Name: "relais_session", Value: "sess_speed"})
	w1 := httptest.NewRecorder()
	srv.handleSpeedtest(w1, req)
	if w1.Code != http.StatusOK {
		t.Fatalf("expected 200 on first speedtest, got %d", w1.Code)
	}

	w2 := httptest.NewRecorder()
	srv.handleSpeedtest(w2, req)
	if w2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on immediate repeated speedtest, got %d", w2.Code)
	}
}

func TestSecurityHeadersMiddleware(t *testing.T) {
	srv := &Server{baseURL: "https://relais.example.com"}
	h := srv.securityHeadersMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing X-Content-Type-Options: nosniff")
	}
	if w.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatal("missing X-Frame-Options: SAMEORIGIN")
	}
	if w.Header().Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
		t.Fatal("missing Referrer-Policy")
	}
	if w.Header().Get("Permissions-Policy") == "" {
		t.Fatal("missing Permissions-Policy")
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'") {
		t.Fatal("missing CSP frame-ancestors 'self'")
	}
	if w.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("missing HSTS header on HTTPS baseURL")
	}
}

func TestMCPAuthFailureLimiter(t *testing.T) {
	l := newMCPAuthFailureLimiter()
	for i := 0; i < 20; i++ {
		if l.isBlocked("1.2.3.4") {
			t.Fatalf("should not be blocked after %d failures", i)
		}
		l.recordFailure("1.2.3.4")
	}
	if !l.isBlocked("1.2.3.4") {
		t.Fatal("expected IP to be blocked after 20 failures")
	}
	if l.isBlocked("5.6.7.8") {
		t.Fatal("unrelated IP should not be blocked")
	}
}
