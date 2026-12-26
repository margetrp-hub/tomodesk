package httpapi

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSecurityMiddlewareAndServeUI(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		ServeUI(w, r, UIServerConfig{
			DistFS: func() fs.FS {
				return fstest.MapFS{
					"index.html": {Data: []byte(`<meta name="ag-token" content="__AG_SESSION_TOKEN__"/>`)},
				}
			},
			SessionToken:    "tok-secret-123",
			WorkshopOrigins: func() string { return "https://craft.nisoogo.cv" },
		})
	})
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	h := WithSecurity(SecurityConfig{
		HostAddr:     "127.0.0.1:4321",
		SessionToken: "tok-secret-123",
		GetOnlyPaths: map[string]bool{"/api/state": true},
	}, mux)

	// 1. Root injects token
	reqRoot := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4321/", nil)
	reqRoot.Host = "127.0.0.1:4321"
	wRoot := httptest.NewRecorder()
	h.ServeHTTP(wRoot, reqRoot)
	if wRoot.Code != http.StatusOK || !strings.Contains(wRoot.Body.String(), "tok-secret-123") {
		t.Fatalf("expected token injected in index.html, got %d %q", wRoot.Code, wRoot.Body.String())
	}

	// 2. Evil origin blocked
	reqEvil := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4321/api/state", nil)
	reqEvil.Host = "127.0.0.1:4321"
	reqEvil.Header.Set("Origin", "https://evil.example")
	reqEvil.Header.Set("X-AG-Token", "tok-secret-123")
	wEvil := httptest.NewRecorder()
	h.ServeHTTP(wEvil, reqEvil)
	if wEvil.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for evil origin, got %d", wEvil.Code)
	}
}
