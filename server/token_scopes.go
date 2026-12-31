package server

// Scoped API tokens (8beats fork, 8beats/tinyice#3).
//
// A limited token (APIToken.Mounts / APIToken.Scopes set) can only call the
// routes listed in tokenRouteScope, with the scope listed there, and only on
// its own mounts. Everything else is refused: deny by default, so a route
// added upstream stays closed to limited tokens until it is listed here.
//
// Two layers enforce it:
//   - withTokenLimits answers 403 before the router for a route the token's
//     scopes do not allow;
//   - checkAuth refuses the same requests (a backstop for any caller that is
//     not behind the middleware), and for allowed ones returns a restricted
//     copy of the user (role dj, Mounts = the token's mounts the user can
//     reach), so the handlers' existing hasAccess checks keep the token on
//     its mounts.

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/DatanoiseTV/tinyice/config"
)

// tokenRouteScope returns the scope a limited token needs for this request,
// or "" when no scope allows it.
func tokenRouteScope(r *http.Request) string {
	path := r.URL.RawPath
	if path == "" {
		path = r.URL.Path
	}
	get := r.Method == http.MethodGet
	post := r.Method == http.MethodPost

	switch path {
	case "/api/autodj", "/api/streams", "/api/stats":
		if get {
			return config.TokenScopeRead
		}
		return ""
	case "/api/autodj/queue":
		if get {
			return config.TokenScopeRead
		}
		if post {
			return config.TokenScopeAutoDJControl
		}
		return ""
	case "/api/autodj/next", "/api/autodj/scan":
		if post {
			return config.TokenScopeAutoDJControl
		}
		return ""
	case "/admin/metadata":
		// Only the authenticated (non-GET) branch of handleMetadata goes
		// through checkAuth; its GET branch is Icecast source auth.
		if post {
			return config.TokenScopeMetadata
		}
		return ""
	}

	// Path-based AutoDJ routes: /api/autodj/{mount}/{action}.
	if rest, ok := strings.CutPrefix(path, "/api/autodj/"); ok {
		switch {
		case strings.HasSuffix(rest, "/playlist/playnext"):
			if post {
				return config.TokenScopeAutoDJControl
			}
		case strings.HasSuffix(rest, "/queue"):
			if get {
				return config.TokenScopeRead
			}
			if post {
				return config.TokenScopeAutoDJControl
			}
		case strings.HasSuffix(rest, "/next"), strings.HasSuffix(rest, "/scan"):
			if post {
				return config.TokenScopeAutoDJControl
			}
		}
	}
	return ""
}

// tokenAllowsRequest reports whether a limited token may make this request.
// An unlimited token is never checked here.
func tokenAllowsRequest(tok *config.APIToken, r *http.Request) bool {
	scope := tokenRouteScope(r)
	return scope != "" && tok.HasScope(scope)
}

func tokenExpired(tok *config.APIToken) bool {
	if tok.ExpiresAt == "" {
		return false
	}
	exp, err := time.Parse(time.RFC3339, tok.ExpiresAt)
	return err == nil && time.Now().After(exp)
}

// bearerToken returns the API token the request's Bearer header matches.
func (s *Server) bearerToken(r *http.Request) *config.APIToken {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return nil
	}
	hash := hashToken(strings.TrimPrefix(auth, "Bearer "))
	for _, tok := range s.Config.APITokens {
		if tok.TokenHash == hash {
			return tok
		}
	}
	return nil
}

// restrictedTokenUser is the user a limited token acts as: role dj, and
// only the token's mounts that its user can reach.
func (s *Server) restrictedTokenUser(user *config.User, tok *config.APIToken) *config.User {
	mounts := make(map[string]string, len(tok.Mounts))
	for _, m := range tok.Mounts {
		if s.hasAccess(user, m) {
			mounts[m] = user.Mounts[m]
		}
	}
	return &config.User{Username: user.Username, Role: config.RoleDJ, Mounts: mounts}
}

// withTokenLimits answers 403 to a limited token on a route its scopes do
// not allow. Unknown, expired and unlimited tokens go through unchanged:
// checkAuth handles them as before.
func (s *Server) withTokenLimits(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tok := s.bearerToken(r); tok != nil && tok.Limited() && !tokenExpired(tok) && !tokenAllowsRequest(tok, r) {
			jsonError(w, "Forbidden: this API token's scopes do not allow this request", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// normalizeTokenLimits validates the optional mounts and scopes of a new
// token. Neither given: an unlimited token. One given: both are required.
func (s *Server) normalizeTokenLimits(user *config.User, mounts, scopes []string) ([]string, []string, error) {
	if len(mounts) == 0 && len(scopes) == 0 {
		return nil, nil, nil
	}
	if len(mounts) == 0 || len(scopes) == 0 {
		return nil, nil, fmt.Errorf("a limited token needs both mounts and scopes")
	}
	var outMounts, outScopes []string
	seen := map[string]bool{}
	for _, m := range mounts {
		m = strings.TrimSpace(m)
		if m == "" {
			return nil, nil, fmt.Errorf("empty mount")
		}
		if !strings.HasPrefix(m, "/") {
			m = "/" + m
		}
		if !s.hasAccess(user, m) {
			return nil, nil, fmt.Errorf("you have no access to mount %s", m)
		}
		if !seen[m] {
			seen[m] = true
			outMounts = append(outMounts, m)
		}
	}
	seen = map[string]bool{}
	for _, sc := range scopes {
		sc = strings.TrimSpace(sc)
		if !config.ValidTokenScope(sc) {
			return nil, nil, fmt.Errorf("unknown scope %q (known: %s, %s, %s)", sc,
				config.TokenScopeRead, config.TokenScopeAutoDJControl, config.TokenScopeMetadata)
		}
		if !seen[sc] {
			seen[sc] = true
			outScopes = append(outScopes, sc)
		}
	}
	return outMounts, outScopes, nil
}
