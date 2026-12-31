package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func adminIPsHandler(t *testing.T, allowed ...string) (*Server, http.Handler) {
	t.Helper()
	s, _ := scopedTokenServer(t)
	s.Config.AdminAllowedIPs = allowed
	return s, s.withAdminAllowedIPs(s.withTokenLimits(s.setupRoutes()))
}

func fromIP(h http.Handler, method, target, remote string) int {
	r := httptest.NewRequest(method, target, nil)
	r.RemoteAddr = remote
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func TestAdminPath(t *testing.T) {
	for _, c := range []struct {
		method, target string
		want           bool
	}{
		{"GET", "/api/autodj", true},
		{"POST", "/api/autodj/next?mount=/auto", true},
		{"POST", "/api/autodj/%2Fauto/next", true},
		{"POST", "/api/tokens", true},
		{"GET", "/admin", true},
		{"GET", "/admin/events", true},
		{"POST", "/admin/update-fallback", true},
		{"POST", "/admin/metadata", true},
		{"GET", "/login", true},
		{"POST", "/setup/complete", true},
		{"GET", "/auth/github/callback", true},
		{"GET", "/metrics", true},
		{"GET", "/admin/metadata?mode=updinfo&mount=/live&song=x", false},
		{"GET", "/auto", false},
		{"GET", "/live-128", false},
		{"PUT", "/live", false},
		{"GET", "/status-json.xsl", false},
		{"GET", "/events", false},
		{"GET", "/", false},
		{"GET", "/player/auto", false},
		{"GET", "/assets/index.js", false},
		{"GET", "/administrator", false},
	} {
		r := httptest.NewRequest(c.method, c.target, nil)
		if got := adminPath(r); got != c.want {
			t.Errorf("adminPath(%s %s) = %v, want %v", c.method, c.target, got, c.want)
		}
	}
}

func TestAdminAllowedIPs(t *testing.T) {
	_, h := adminIPsHandler(t, "178.105.204.237", "172.18.0.0/16")

	// Not allowed: refused before auth, whatever the route.
	for _, target := range []string{"/api/autodj", "/admin", "/login"} {
		if code := fromIP(h, "GET", target, "198.51.100.12:1"); code != http.StatusForbidden {
			t.Errorf("GET %s from a stranger: %d, want 403", target, code)
		}
	}
	// Allowed: reaches the handler (401 without credentials).
	for _, remote := range []string{"178.105.204.237:5000", "172.18.0.2:5000", "127.0.0.1:5000", "[::1]:5000"} {
		if code := fromIP(h, "GET", "/api/autodj", remote); code != http.StatusUnauthorized {
			t.Errorf("GET /api/autodj from %s: %d, want 401", remote, code)
		}
	}
	// Public routes stay open to all.
	if code := fromIP(h, "GET", "/status-json.xsl", "198.51.100.12:1"); code != http.StatusOK {
		t.Errorf("GET /status-json.xsl from a stranger: %d, want 200", code)
	}
}

func TestAdminAllowedIPsIgnoresForwardedForFromUntrustedPeer(t *testing.T) {
	_, h := adminIPsHandler(t, "178.105.204.237")
	r := httptest.NewRequest("GET", "/api/autodj", nil)
	r.RemoteAddr = "198.51.100.12:1"
	r.Header.Set("X-Forwarded-For", "178.105.204.237")
	r.Header.Set("X-Real-IP", "178.105.204.237")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("spoofed X-Forwarded-For: %d, want 403", w.Code)
	}
}

func TestAdminAllowedIPsEmptyIsOff(t *testing.T) {
	_, h := adminIPsHandler(t)
	if code := fromIP(h, "GET", "/api/autodj", "198.51.100.12:1"); code != http.StatusUnauthorized {
		t.Errorf("no allowlist: %d, want 401", code)
	}
}
