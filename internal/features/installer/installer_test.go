package installer

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCatalogLookupAndSecretScrub(t *testing.T) {
	ids := SortedBootstrapAppIDs()
	if len(ids) < 15 {
		t.Fatalf("expected >=15 bootstrap catalog items, got %d", len(ids))
	}
	item, ok := LookupBootstrapCatalogItem("claude")
	if !ok || item.AppID != "claude" {
		t.Fatalf("expected claude catalog item, got %+v %v", item, ok)
	}
	scrubbed := ScrubBootstrapSecret("err Bearer abcdefgh123456 sk-secret12345678", "my-extra-secret")
	if strings.Contains(scrubbed, "sk-secret12345678") || strings.Contains(scrubbed, "abcdefgh123456") {
		t.Fatalf("secret not scrubbed: %q", scrubbed)
	}
}

func TestValidateBootstrapHTTPSURL(t *testing.T) {
	if _, err := ValidateBootstrapHTTPSURL("https://nodejs.org/dist/index.json"); err != nil {
		t.Fatalf("expected nodejs.org allowed: %v", err)
	}
	if _, err := ValidateBootstrapHTTPSURL("http://evil.example.com/a.exe"); err == nil {
		t.Fatalf("expected non-whitelisted http url rejected")
	}
}

func TestHandlePlatformRelaunch(t *testing.T) {
	// 1. Antigravity delegates to injected RelaunchAntigravity callback
	called := false
	origDeps := deps
	deps.RelaunchAntigravity = func() error {
		called = true
		return nil
	}
	defer func() { deps = origDeps }()

	req := httptest.NewRequest(http.MethodPost, "/api/platform/relaunch", strings.NewReader(`{"platform":"antigravity"}`))
	w := httptest.NewRecorder()
	HandlePlatformRelaunch(w, req)
	if w.Code != http.StatusOK || !called {
		t.Fatalf("expected 200 and callback invoked, got code=%d called=%v body=%s", w.Code, called, w.Body.String())
	}

	// 2. Rejects unknown appId cleanly with 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/platform/relaunch", strings.NewReader(`{"platform":"not-a-real-client"}`))
	wBad := httptest.NewRecorder()
	HandlePlatformRelaunch(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown app, got %d body=%s", wBad.Code, wBad.Body.String())
	}

	// 3. Companion desktop mapping & strict GUI process allowlist never includes shells/terminals
	if companionDesktopAppID("codex") != "codex-desktop" || companionDesktopAppID("claude") != "claude-desktop" {
		t.Fatalf("unexpected companion mapping")
	}
	for app, names := range relaunchGUIProcessNames {
		for _, n := range names {
			low := strings.ToLower(n)
			if low == "cmd" || low == "powershell" || low == "windowsterminal" || low == "node" || strings.Contains(low, "ohlao") {
				t.Fatalf("unsafe process %q in relaunch allowlist for %s", n, app)
			}
		}
	}

	var parsed map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &parsed); err != nil || parsed["ok"] != true {
		t.Fatalf("unexpected relaunch json: %s", w.Body.String())
	}
}
