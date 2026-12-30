package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DatanoiseTV/tinyice/config"
)

// scopedTokenServer is an AutoDJ server with /auto and /other, a superadmin
// "zamboni" and its tokens. Requests go through the real router and the
// token middleware, as in production.
func scopedTokenServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	s := newAutoDJTestServer(t,
		&config.AutoDJConfig{Name: "auto", Mount: "/auto", MusicDir: t.TempDir(), Format: "mp3", Bitrate: 128},
		&config.AutoDJConfig{Name: "other", Mount: "/other", MusicDir: t.TempDir(), Format: "mp3", Bitrate: 128},
	)
	s.Config.SetupComplete = true
	s.Config.Users["zamboni"] = &config.User{Username: "zamboni", Role: config.RoleSuperAdmin, Mounts: map[string]string{}}
	s.Config.Users["dj"] = &config.User{Username: "dj", Role: config.RoleDJ, Mounts: map[string]string{"/live": ""}}
	s.shell = NewShellRenderer()
	return s, s.withTokenLimits(s.setupRoutes())
}

func addToken(s *Server, raw, user string, mounts, scopes []string, expiresAt string) {
	s.Config.APITokens = append(s.Config.APITokens, &config.APIToken{
		ID: raw, Name: raw, TokenHash: hashToken(raw), Username: user,
		Mounts: mounts, Scopes: scopes, ExpiresAt: expiresAt,
	})
}

func bearer(h http.Handler, raw, method, target, body string) *httptest.ResponseRecorder {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, target, nil)
	} else {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("Authorization", "Bearer "+raw)
	r.RemoteAddr = "198.51.100.12:1"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var zamboniLimits = []string{config.TokenScopeRead, config.TokenScopeAutoDJControl}

// Zamboni's token: skip on /auto and read its state, nothing else.
func TestLimitedTokenCanSkipAndReadItsMount(t *testing.T) {
	s, h := scopedTokenServer(t)
	addToken(s, "ti_limited", "zamboni", []string{"/auto"}, zamboniLimits, "")

	for _, target := range []string{"/api/autodj/next?mount=/auto", "/api/autodj/%2Fauto/next"} {
		if w := bearer(h, "ti_limited", http.MethodPost, target, ""); w.Code != http.StatusOK {
			t.Errorf("POST %s: status %d, want 200 (%s)", target, w.Code, w.Body)
		}
	}
	for _, target := range []string{"/api/autodj/queue?mount=/auto", "/api/autodj/%2Fauto/queue"} {
		if w := bearer(h, "ti_limited", http.MethodGet, target, ""); w.Code != http.StatusOK {
			t.Errorf("GET %s: status %d, want 200 (%s)", target, w.Code, w.Body)
		}
	}

	w := bearer(h, "ti_limited", http.MethodGet, "/api/autodj", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/autodj: status %d, want 200", w.Code)
	}
	var djs []struct{ Mount string }
	if err := json.Unmarshal(w.Body.Bytes(), &djs); err != nil {
		t.Fatal(err)
	}
	if len(djs) != 1 || djs[0].Mount != "/auto" {
		t.Errorf("GET /api/autodj listed %+v, want only /auto", djs)
	}
}

func TestLimitedTokenIsRefusedEverywhereElse(t *testing.T) {
	s, h := scopedTokenServer(t)
	addToken(s, "ti_limited", "zamboni", []string{"/auto"}, zamboniLimits, "")
	addToken(s, "ti_other", "zamboni", nil, nil, "")

	for _, c := range []struct{ method, target, body string }{
		// Another mount.
		{http.MethodPost, "/api/autodj/next?mount=/other", ""},
		{http.MethodPost, "/api/autodj/%2Fother/next", ""},
		{http.MethodGet, "/api/autodj/queue?mount=/other", ""},
		// AutoDJ actions outside its scopes.
		{http.MethodPost, "/api/autodj/pause?mount=/auto", ""},
		{http.MethodDelete, "/api/autodj?mount=/auto", ""},
		{http.MethodPost, "/api/autodj/%2Fauto/playlist/clear", ""},
		// Config.
		{http.MethodGet, "/api/settings", ""},
		{http.MethodPut, "/api/settings", `{}`},
		// Users.
		{http.MethodGet, "/api/users", ""},
		{http.MethodPost, "/api/users", `{"username":"x","password":"longenoughpassword","role":"superadmin"}`},
		{http.MethodPut, "/api/users", `{"username":"zamboni","password":"longenoughpassword"}`},
		// Tokens.
		{http.MethodGet, "/api/tokens", ""},
		{http.MethodPost, "/api/tokens", `{"name":"more"}`},
		{http.MethodDelete, "/api/tokens?id=ti_other", ""},
		// Metadata without the metadata scope.
		{http.MethodPost, "/admin/metadata?mount=/auto&song=x", ""},
	} {
		if w := bearer(h, "ti_limited", c.method, c.target, c.body); w.Code != http.StatusForbidden {
			t.Errorf("%s %s: status %d, want 403", c.method, c.target, w.Code)
		}
	}
	if len(s.Config.Users) != 3 || len(s.Config.APITokens) != 2 {
		t.Errorf("users or tokens changed: %d users, %d tokens", len(s.Config.Users), len(s.Config.APITokens))
	}
}

// A read-only token cannot skip, even on its own mount.
func TestReadScopeCannotSkip(t *testing.T) {
	s, h := scopedTokenServer(t)
	addToken(s, "ti_read", "zamboni", []string{"/auto"}, []string{config.TokenScopeRead}, "")
	if w := bearer(h, "ti_read", http.MethodPost, "/api/autodj/next?mount=/auto", ""); w.Code != http.StatusForbidden {
		t.Errorf("skip with read only: status %d, want 403", w.Code)
	}
	if w := bearer(h, "ti_read", http.MethodGet, "/api/autodj", ""); w.Code != http.StatusOK {
		t.Errorf("read: status %d, want 200", w.Code)
	}
}

// A token never gets more than its user: a dj without /auto gets nothing
// on /auto, whatever the token lists.
func TestLimitedTokenStaysWithinItsUser(t *testing.T) {
	s, h := scopedTokenServer(t)
	addToken(s, "ti_dj", "dj", []string{"/auto"}, zamboniLimits, "")
	if w := bearer(h, "ti_dj", http.MethodPost, "/api/autodj/next?mount=/auto", ""); w.Code != http.StatusForbidden {
		t.Errorf("dj token on /auto: status %d, want 403", w.Code)
	}
}

// checkAuth is the backstop for a handler reached without the middleware.
func TestCheckAuthRestrictsLimitedTokens(t *testing.T) {
	s, _ := scopedTokenServer(t)
	addToken(s, "ti_limited", "zamboni", []string{"/auto", "/other"}, zamboniLimits, "")

	r := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	r.Header.Set("Authorization", "Bearer ti_limited")
	if _, ok := s.checkAuth(r); ok {
		t.Error("checkAuth accepted a limited token on /api/users")
	}

	r = httptest.NewRequest(http.MethodPost, "/api/autodj/next?mount=/auto", nil)
	r.Header.Set("Authorization", "Bearer ti_limited")
	u, ok := s.checkAuth(r)
	if !ok {
		t.Fatal("checkAuth refused a limited token on its own route")
	}
	if u.Role != config.RoleDJ || len(u.Mounts) != 2 {
		t.Errorf("restricted user = role %q mounts %v, want dj with /auto and /other", u.Role, u.Mounts)
	}
	if s.Config.Users["zamboni"].Role != config.RoleSuperAdmin {
		t.Error("the stored user was changed instead of copied")
	}
}

func TestUnlimitedTokenWorksAsBefore(t *testing.T) {
	s, h := scopedTokenServer(t)
	addToken(s, "ti_full", "zamboni", nil, nil, "")
	if w := bearer(h, "ti_full", http.MethodPost, "/api/autodj/next?mount=/other", ""); w.Code != http.StatusOK {
		t.Errorf("skip /other: status %d, want 200", w.Code)
	}
	if w := bearer(h, "ti_full", http.MethodGet, "/api/users", ""); w.Code != http.StatusOK {
		t.Errorf("GET /api/users: status %d, want 200", w.Code)
	}
	if w := bearer(h, "ti_full", http.MethodGet, "/api/tokens", ""); w.Code != http.StatusOK {
		t.Errorf("GET /api/tokens: status %d, want 200", w.Code)
	}
}

func TestExpiredLimitedTokenIsRefused(t *testing.T) {
	s, h := scopedTokenServer(t)
	addToken(s, "ti_old", "zamboni", []string{"/auto"}, zamboniLimits, time.Now().Add(-time.Hour).Format(time.RFC3339))
	if w := bearer(h, "ti_old", http.MethodPost, "/api/autodj/next?mount=/auto", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("skip: status %d, want 401", w.Code)
	}
	if w := bearer(h, "ti_old", http.MethodGet, "/api/autodj", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("read: status %d, want 401", w.Code)
	}
}

func TestCreateLimitedToken(t *testing.T) {
	s, h := scopedTokenServer(t)

	create := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, autoDJRequest(http.MethodPost, "/api/tokens", body))
		return w
	}
	for _, bad := range []string{
		`{"name":"x","mounts":["/auto"]}`,
		`{"name":"x","scopes":["read"]}`,
		`{"name":"x","mounts":["/auto"],"scopes":["admin"]}`,
	} {
		if w := create(bad); w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", bad, w.Code)
		}
	}
	if len(s.Config.APITokens) != 0 {
		t.Fatalf("an invalid request stored a token")
	}

	w := create(`{"name":"zamboni","mounts":["auto","/auto"],"scopes":["read","autodj:control","read"]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("create: status %d (%s)", w.Code, w.Body)
	}
	tok := s.Config.APITokens[0]
	if strings.Join(tok.Mounts, ",") != "/auto" || strings.Join(tok.Scopes, ",") != "read,autodj:control" {
		t.Errorf("stored mounts %v scopes %v", tok.Mounts, tok.Scopes)
	}

	// Unlimited, as before.
	if w := create(`{"name":"full"}`); w.Code != http.StatusOK || s.Config.APITokens[1].Limited() {
		t.Errorf("unlimited create: status %d, limited %v", w.Code, s.Config.APITokens[1].Limited())
	}

	// The list shows the limits, and nothing for an unlimited token.
	lw := httptest.NewRecorder()
	h.ServeHTTP(lw, autoDJRequest(http.MethodGet, "/api/tokens", ""))
	var list []map[string]any
	if err := json.Unmarshal(lw.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("listed %d tokens, want 2", len(list))
	}
	if _, ok := list[0]["scopes"]; !ok {
		t.Errorf("limited token listed without scopes: %v", list[0])
	}
	if _, ok := list[1]["scopes"]; ok {
		t.Errorf("unlimited token listed with scopes: %v", list[1])
	}
}

// Tokens stored before this change have no mounts or scopes and keep their
// user's full rights; the new fields survive a save and load.
func TestTokenLimitsPersist(t *testing.T) {
	var old config.APIToken
	if err := json.Unmarshal([]byte(`{"id":"a","token_hash":"h","username":"u","role":"superadmin"}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Limited() {
		t.Error("a stored token without limits became limited")
	}

	s, _ := scopedTokenServer(t)
	addToken(s, "ti_limited", "zamboni", []string{"/auto"}, zamboniLimits, "")
	if err := s.Config.SaveConfig(); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadConfig(s.Config.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.APITokens) != 1 || !loaded.APITokens[0].Limited() ||
		strings.Join(loaded.APITokens[0].Scopes, ",") != "read,autodj:control" {
		t.Errorf("loaded tokens %+v", loaded.APITokens)
	}
}
