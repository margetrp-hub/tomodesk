package httpapi

import (
	"bytes"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

// UIServerConfig wires the embedded SPA bundle, session token injection, and CSP origins.
type UIServerConfig struct {
	DistFS          func() fs.FS
	SessionToken    string
	WorkshopOrigins func() string
	AppTitle        func() string
}

// ServeUI serves the embedded frontend SPA with strict CSP, path-traversal blocking, and session token injection.
func ServeUI(w http.ResponseWriter, r *http.Request, cfg UIServerConfig) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	reqPath := r.URL.Path
	if reqPath == "" {
		reqPath = "/"
	}
	if strings.HasPrefix(reqPath, "/api/") || reqPath == "/api" {
		http.NotFound(w, r)
		return
	}
	if strings.Contains(reqPath, "..") || strings.Contains(reqPath, "\\") || strings.ContainsRune(reqPath, 0) {
		http.NotFound(w, r)
		return
	}

	var distFS fs.FS
	if cfg.DistFS != nil {
		distFS = cfg.DistFS()
	}
	if reqPath == "/" || reqPath == "/index.html" || reqPath == "/pet.html" {
		if distFS == nil {
			http.Error(w, "UI bundle unavailable", http.StatusServiceUnavailable)
			return
		}
		targetFile := "index.html"
		if reqPath == "/pet.html" {
			targetFile = "pet.html"
		}
		rawHTML, err := fs.ReadFile(distFS, targetFile)
		if (err != nil || len(rawHTML) == 0) && targetFile != "index.html" {
			rawHTML, err = fs.ReadFile(distFS, "index.html")
		}
		if err != nil || len(rawHTML) == 0 {
			http.Error(w, "UI bundle not built (run frontend build)", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		extraOrigins := "https://craft.ohlaoai.com https://craft.nisoogo.cv"
		if cfg.WorkshopOrigins != nil {
			if custom := strings.TrimSpace(cfg.WorkshopOrigins()); custom != "" && !strings.Contains(extraOrigins, custom) {
				extraOrigins += " " + custom
			}
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: "+extraOrigins+"; media-src 'self' data: blob: "+extraOrigins+"; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'")
		if r.Method == http.MethodHead {
			return
		}
		appTitle := "TomoDesk"
		if cfg.AppTitle != nil {
			if t := strings.TrimSpace(cfg.AppTitle()); t != "" {
				appTitle = t
			}
		}
		if r.URL.Query().Get("trayPopover") == "1" {
			appTitle = appTitle + " · 快捷面板"
		}
		rendered := bytes.ReplaceAll(rawHTML, []byte("__AG_SESSION_TOKEN__"), []byte(cfg.SessionToken))
		rendered = bytes.ReplaceAll(rendered, []byte("__AG_APP_TITLE__"), []byte(appTitle))
		_, _ = w.Write(rendered)
		return
	}

	if distFS == nil {
		http.NotFound(w, r)
		return
	}
	cleanRel := strings.TrimPrefix(path.Clean("/"+reqPath), "/")
	if cleanRel == "" || cleanRel == "." || cleanRel == ".gitkeep" || strings.HasPrefix(cleanRel, "..") {
		http.NotFound(w, r)
		return
	}
	info, err := fs.Stat(distFS, cleanRel)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(distFS, cleanRel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if ct := mime.TypeByExtension(path.Ext(cleanRel)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if strings.HasPrefix(cleanRel, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}
