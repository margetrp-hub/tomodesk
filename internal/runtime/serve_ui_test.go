package runtime

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestServeUIServesDistAssetsAndInjectsToken(t *testing.T) {
	oldOverride := uiDistOverrideFS
	uiDistOverrideFS = fstest.MapFS{
		"index.html": {
			Data: []byte(`<!doctype html><meta name="ag-token" content="__AG_SESSION_TOKEN__"><script type="module" src="./assets/main-abc.js"></script>`),
		},
		"assets/main-abc.js": {
			Data: []byte(`console.log("ohlao-ui");`),
		},
		"assets/main-abc.css": {
			Data: []byte(`body{color:#111}`),
		},
		".gitkeep": {
			Data: []byte(``),
		},
	}
	t.Cleanup(func() { uiDistOverrideFS = oldOverride })

	h := withSecurity("127.0.0.1:0", buildMux())

	// 1. GET / injects sessionToken, sets no-store & nosniff & CSP
	reqRoot := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/", nil)
	reqRoot.Host = "127.0.0.1:0"
	wRoot := httptest.NewRecorder()
	h.ServeHTTP(wRoot, reqRoot)
	if wRoot.Code != http.StatusOK {
		t.Fatalf("GET / expected 200, got %d", wRoot.Code)
	}
	if !strings.Contains(wRoot.Body.String(), sessionToken) || strings.Contains(wRoot.Body.String(), "__AG_SESSION_TOKEN__") {
		t.Fatalf("GET / did not inject sessionToken properly: %s", wRoot.Body.String())
	}
	if got := wRoot.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("GET / expected Cache-Control=no-store, got %q", got)
	}
	if got := wRoot.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("GET / expected X-Content-Type-Options=nosniff, got %q", got)
	}
	csp := wRoot.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self';") || strings.Contains(csp, "script-src 'self' 'unsafe-inline'") || !strings.Contains(csp, "font-src 'self' data:") {
		t.Fatalf("GET / expected strict script-src 'self' CSP without unsafe-inline, got %q", csp)
	}

	// 2. GET /assets/main-abc.js returns 200 + immutable + nosniff
	reqJS := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/assets/main-abc.js", nil)
	reqJS.Host = "127.0.0.1:0"
	wJS := httptest.NewRecorder()
	h.ServeHTTP(wJS, reqJS)
	if wJS.Code != http.StatusOK {
		t.Fatalf("GET /assets/main-abc.js expected 200, got %d", wJS.Code)
	}
	if !strings.Contains(wJS.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("GET /assets/* expected immutable Cache-Control, got %q", wJS.Header().Get("Cache-Control"))
	}
	if got := wJS.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("GET /assets/* expected nosniff, got %q", got)
	}
	if !strings.Contains(wJS.Body.String(), "ohlao-ui") {
		t.Fatalf("unexpected JS body: %s", wJS.Body.String())
	}

	// 3. Path traversal & .gitkeep & unknown asset blocked with 404 (direct serveUI check + mux check)
	for _, badPath := range []string{"/../main.go", "/assets/../../etc/passwd", "/.gitkeep", "/assets/missing.js"} {
		reqDirect := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+badPath, nil)
		wDirect := httptest.NewRecorder()
		serveUI(wDirect, reqDirect)
		if wDirect.Code != http.StatusNotFound {
			t.Fatalf("serveUI(%q) expected 404, got %d", badPath, wDirect.Code)
		}
		reqBad := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+badPath, nil)
		reqBad.Host = "127.0.0.1:0"
		wBad := httptest.NewRecorder()
		h.ServeHTTP(wBad, reqBad)
		if wBad.Code != http.StatusNotFound && wBad.Code != http.StatusMovedPermanently && wBad.Code != http.StatusTemporaryRedirect {
			t.Fatalf("mux GET %q expected 404/301/307, got %d", badPath, wBad.Code)
		}
	}

	// 4. Returns 503 when dist/index.html is absent (legacy uiHTML removed in Tier-B cleanup)
	uiDistOverrideFS = fstest.MapFS{".gitkeep": {Data: []byte("")}}
	wMissing := httptest.NewRecorder()
	h.ServeHTTP(wMissing, reqRoot)
	if wMissing.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when dist/index.html missing, got code=%d", wMissing.Code)
	}
}
