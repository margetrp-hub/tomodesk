package coverproxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCoverProxyGuardAndFallback(t *testing.T) {
	w := httptest.NewRecorder()
	ServeCachedCover(w, httptest.NewRequest(http.MethodGet, "/api/skins/agtheme/remote-cover?url=https://evil.example/a.png", nil), t.TempDir(), "test")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-whitelisted URL, got %d", w.Code)
	}
	fb := FallbackURL("https://cdn.jsdelivr.net/gh/yuzhiqiang1993/antigravity-themes@main/x.svg")
	if !strings.HasPrefix(fb, "https://raw.githubusercontent.com/yuzhiqiang1993/antigravity-themes/main/") {
		t.Fatalf("unexpected fallback: %q", fb)
	}
}
