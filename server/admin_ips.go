package server

// Admin IP allowlist (8beats fork).
//
// When Config.AdminAllowedIPs is set, only those client addresses reach the
// API and the admin UI (adminPath). Everything else stays public: streams,
// sources (PUT/SOURCE), HLS, /events, /status-json.xsl, the landing page,
// players and assets. Authentication still applies on top.
//
// The client address is clientIP: the TCP peer, or X-Forwarded-For only when
// the peer is in TrustedProxies. Loopback is always allowed.

import (
	"net"
	"net/http"
	"strings"

	"github.com/DatanoiseTV/tinyice/logger"
)

// adminPath reports whether the request is for the API or the admin UI.
func adminPath(r *http.Request) bool {
	for _, p := range []string{r.URL.Path, r.URL.EscapedPath()} {
		switch {
		case strings.HasPrefix(p, "/api/"),
			strings.HasPrefix(p, "/auth/"), // OIDC
			strings.HasPrefix(p, "/setup"),
			strings.HasPrefix(p, "/webrtc/source-offer"),
			p == "/login", p == "/logout", p == "/kiosk", p == "/metrics":
			return true
		case p == "/admin" || strings.HasPrefix(p, "/admin/"):
			// Icecast source clients (BUTT, Mixxx...) send their metadata
			// with GET /admin/metadata?mode=updinfo and the source
			// password: they connect from anywhere, like the sources.
			if p == "/admin/metadata" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
				continue
			}
			return true
		}
	}
	return false
}

// adminIPAllowed reports whether ip may reach adminPath routes.
func (s *Server) adminIPAllowed(ipStr string) bool {
	if len(s.Config.AdminAllowedIPs) == 0 {
		return true
	}
	ip := net.ParseIP(stripPort(ipStr))
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	for _, a := range s.Config.AdminAllowedIPs {
		a = strings.TrimSpace(a)
		if strings.Contains(a, "/") {
			if _, ipnet, err := net.ParseCIDR(a); err == nil && ipnet.Contains(ip) {
				return true
			}
			continue
		}
		if allowed := net.ParseIP(a); allowed != nil && allowed.Equal(ip) {
			return true
		}
	}
	return false
}

// withAdminAllowedIPs answers 403 to an API or admin request from an
// address not in AdminAllowedIPs.
func (s *Server) withAdminAllowedIPs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if adminPath(r) {
			if ip := s.clientIP(r); !s.adminIPAllowed(ip) {
				logger.L.Debugw("Admin/API request refused: address not allowed", "ip", ip, "path", r.URL.Path)
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
