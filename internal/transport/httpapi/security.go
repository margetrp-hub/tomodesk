package httpapi

import (
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
)

// SecurityConfig defines loopback host/origin/token checks and HTTP method allowlists.
type SecurityConfig struct {
	HostAddr        string
	SessionToken    string
	GetOnlyPaths    map[string]bool
	GetOrPostPaths  map[string]bool
	GetOrPutPaths   map[string]bool
	QueryTokenPaths map[string]bool
}

func IsAllowedHost(r *http.Request, hostAddr string) bool {
	if hostAddr == "" || r.Host == "" {
		return r.Host == hostAddr
	}
	if strings.EqualFold(r.Host, hostAddr) {
		return true
	}
	if _, port, err := net.SplitHostPort(hostAddr); err == nil && strings.HasPrefix(hostAddr, "127.0.0.1:") {
		if strings.EqualFold(r.Host, "localhost:"+port) {
			return true
		}
	}
	return false
}

func IsAllowedOrigin(origin, hostAddr string) bool {
	if origin == "" {
		return true
	}
	if origin == "http://"+hostAddr {
		return true
	}
	if _, port, err := net.SplitHostPort(hostAddr); err == nil && strings.HasPrefix(hostAddr, "127.0.0.1:") {
		if origin == "http://localhost:"+port {
			return true
		}
	}
	return false
}

// WithSecurity enforces loopback Host/Origin checks, method restrictions, and constant-time X-AG-Token validation.
func WithSecurity(cfg SecurityConfig, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if !IsAllowedHost(r, cfg.HostAddr) || !IsAllowedOrigin(r.Header.Get("Origin"), cfg.HostAddr) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			switch {
			case cfg.GetOnlyPaths[r.URL.Path]:
				if r.Method != http.MethodGet {
					http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
					return
				}
			case cfg.GetOrPostPaths[r.URL.Path]:
				if r.Method != http.MethodGet && r.Method != http.MethodPost {
					http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
					return
				}
			case cfg.GetOrPutPaths[r.URL.Path]:
				if r.Method != http.MethodGet && r.Method != http.MethodPut {
					http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
					return
				}
			default:
				if r.Method != http.MethodPost {
					http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
					return
				}
			}
			tok := r.Header.Get("X-AG-Token")
			if tok == "" && cfg.QueryTokenPaths[r.URL.Path] {
				tok = r.URL.Query().Get("token")
			}
			if subtle.ConstantTimeCompare([]byte(tok), []byte(cfg.SessionToken)) != 1 {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
