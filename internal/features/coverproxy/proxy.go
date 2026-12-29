package coverproxy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var allowedPrefixes = []string{
	"https://cdn.jsdelivr.net/gh/yuzhiqiang1993/antigravity-themes@",
	"https://raw.githubusercontent.com/yuzhiqiang1993/antigravity-themes/",
	"https://raw.githubusercontent.com/itwanger/",
	"https://craft.nisoogo.cv/",
	"https://craft.ohlaoai.com/",
}

// IsAllowedURL checks whether raw is a whitelisted HTTPS remote cover asset URL.
func IsAllowedURL(raw string) bool {
	return IsAllowedURLWithOrigin(raw, "")
}

// IsAllowedURLWithOrigin additionally permits HTTPS cover URLs served from the active workshop origin.
func IsAllowedURLWithOrigin(raw, activeWorkshopOrigin string) bool {
	u := strings.TrimSpace(raw)
	if !strings.HasPrefix(u, "https://") {
		return false
	}
	for _, p := range allowedPrefixes {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	if origin := strings.TrimRight(strings.TrimSpace(activeWorkshopOrigin), "/"); strings.HasPrefix(origin, "https://") {
		if strings.HasPrefix(u, origin+"/") {
			return true
		}
	}
	return false
}

// FallbackURL switches between jsDelivr and raw.githubusercontent.com for antigravity-themes.
func FallbackURL(u string) string {
	const (
		cdnPrefix = "https://cdn.jsdelivr.net/gh/yuzhiqiang1993/antigravity-themes@main/"
		rawPrefix = "https://raw.githubusercontent.com/yuzhiqiang1993/antigravity-themes/main/"
	)
	if strings.HasPrefix(u, cdnPrefix) {
		return rawPrefix + strings.TrimPrefix(u, cdnPrefix)
	}
	if strings.HasPrefix(u, rawPrefix) {
		return cdnPrefix + strings.TrimPrefix(u, rawPrefix)
	}
	return ""
}

// DetectContentType infers safe image MIME types by extension or magic header.
func DetectContentType(rawURL string, data []byte) string {
	low := strings.ToLower(rawURL)
	if idx := strings.IndexByte(low, '?'); idx >= 0 {
		low = low[:idx]
	}
	switch {
	case strings.HasSuffix(low, ".svg"):
		return "image/svg+xml; charset=utf-8"
	case strings.HasSuffix(low, ".webp"):
		return "image/webp"
	case strings.HasSuffix(low, ".png"):
		return "image/png"
	case strings.HasSuffix(low, ".jpg"), strings.HasSuffix(low, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(low, ".gif"):
		return "image/gif"
	}
	if len(data) > 0 {
		trimmed := bytes.TrimSpace(data)
		if bytes.HasPrefix(trimmed, []byte("<svg")) || bytes.HasPrefix(trimmed, []byte("<?xml")) {
			return "image/svg+xml; charset=utf-8"
		}
		if ct := http.DetectContentType(data); strings.HasPrefix(ct, "image/") {
			return ct
		}
	}
	return ""
}

// ServeCachedCover serves whitelisted remote theme/pet covers with local disk cache & fallback.
func ServeCachedCover(w http.ResponseWriter, r *http.Request, cacheDir, userAgent string) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if !IsAllowedURL(rawURL) {
		http.Error(w, "forbidden cover url", http.StatusBadRequest)
		return
	}
	sum := sha256.Sum256([]byte(rawURL))
	cachePath := filepath.Join(cacheDir, hex.EncodeToString(sum[:16])+".bin")
	if cached, err := os.ReadFile(cachePath); err == nil && len(cached) > 0 {
		if ct := DetectContentType(rawURL, cached); ct != "" {
			w.Header().Set("Content-Type", ct)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "private, max-age=86400")
			_, _ = w.Write(cached)
			return
		}
	}

	candidates := []string{rawURL}
	if fb := FallbackURL(rawURL); fb != "" {
		candidates = append(candidates, fb)
	}
	client := &http.Client{Timeout: 6 * time.Second}
	for _, cand := range candidates {
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, cand, nil)
		if err != nil {
			continue
		}
		if userAgent != "" {
			req.Header.Set("User-Agent", userAgent)
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		resp.Body.Close()
		if rerr != nil || resp.StatusCode != http.StatusOK || len(data) == 0 {
			continue
		}
		ct := DetectContentType(cand, data)
		if ct == "" {
			continue
		}
		_ = os.MkdirAll(cacheDir, 0o700)
		_ = os.WriteFile(cachePath, data, 0o600)
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		_, _ = w.Write(data)
		return
	}
	http.NotFound(w, r)
}
