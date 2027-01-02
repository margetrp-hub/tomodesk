package platforms

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ohlao/tomodesk/internal/core/appctx"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
)

// TestAll20PlatformsEndToEndRoundTrip verifies every single registered client adapter
// across BOTH official OHLAO gateway URLs and third-party custom relay URLs:
// Apply -> valid config on disk -> DetectPlatformConfigured == true -> Restore -> DetectPlatformConfigured == false.
func TestAll20PlatformsEndToEndRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("DSH_HOME", filepath.Join(home, ".dsh"))
	t.Setenv("GROK_HOME", filepath.Join(home, ".grok"))

	// Seed fake Cherry Studio binary inside sandbox so DetectCherryInstalled() passes cross-platform.
	fakeCherry := filepath.Join(home, "cherry-studio-bin")
	if err := os.WriteFile(fakeCherry, []byte("stub"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AG_CHERRY_BIN", fakeCherry)

	// Stub OpenURIFunc & OpenCherryURI so URI-based clients (cherry, magpie) never spawn an OS window during tests.
	prevOpenURI := OpenURIFunc
	var capturedURIs []string
	captureURI := func(uri string) error {
		capturedURIs = append(capturedURIs, uri)
		return nil
	}
	OpenURIFunc = captureURI
	t.Cleanup(func() { OpenURIFunc = prevOpenURI })

	state := coresettings.Settings{
		Endpoint: "https://api.ohlaoai.com",
		Endpoints: []string{
			"https://api.ohlaoai.com",
			"https://cn.ohlaoai.com",
		},
		Keys: []coresettings.KeyEntry{
			{ID: "k-ohlao", Label: "OHLAO", Key: "test-ohlao-placeholder-key", BaseURL: "https://api.ohlaoai.com"},
			{ID: "k-third", Label: "ThirdRelay", Key: "test-third-placeholder-key", BaseURL: "https://relay.example.com"},
		},
	}

	prevHost := host
	Configure(&appctx.Host{
		HomeDir:                   func() string { return home },
		AppDataDir:                func() string { return filepath.Join(home, "AppData", "Roaming", "AGHub") },
		AppName:                   func() string { return "AGHub" },
		ActiveEndpoint:            func() string { return state.Endpoint },
		DefaultEndpoint:           func() string { return "https://api.ohlaoai.com" },
		DefaultRegisterURL:        func() string { return "https://ohlaoai.com" },
		ActiveRegister:            func() string { return "https://ohlaoai.com" },
		ActiveMode:                func() string { return "gateway" },
		ResolveAGDir:              func() string { return "" },
		AntigravityLSPaths:        func(string) (string, string, string) { return "", "", "" },
		ExtraMagpieCandidates:     func() []string { return nil },
		SettingsSnapshot:          func() coresettings.Settings { return coresettings.CloneSettings(state) },
		UpdateSettings:            func(fn func(*coresettings.Settings)) { fn(&state) },
		SaveSettings:              func() {},
		EndpointForKey:            func(k coresettings.KeyEntry) string { if k.BaseURL != "" { return k.BaseURL }; return state.Endpoint },
		CurrentKey:                func() string { return state.Keys[0].Key },
		EmitLog:                   func(string, string) {},
		EmitDone:                  func() {},
		RefreshNodes:              func() {},
		ApplyShim:                 func(string) (bool, error) { return true, nil },
		WriteGatewayConfig:        func(string, string, string) (bool, error) { return true, nil },
		ProtectAutoUpdate:         func(string) error { return nil },
		DisableGatewayForOfficial: func(string) (bool, error) { return false, nil },
	}, Deps{OpenCherryURI: captureURI})
	t.Cleanup(func() { Configure(prevHost, Deps{}) })

	// Every registered platform must be accounted for in this matrix.
	if len(PlatformRegistry) != 20 {
		t.Fatalf("expected 20 platforms in PlatformRegistry, got %d", len(PlatformRegistry))
	}

	sampleModels := []string{"gpt-5.4", "claude-sonnet-4-6", "gemini-2.5-pro"}
	endpoints := []struct {
		name string
		url  string
		key  string
	}{
		{name: "ohlao", url: "https://api.ohlaoai.com", key: "test-ohlao-placeholder-key"},
		{name: "third_party_relay", url: "https://relay.example.com", key: "test-third-placeholder-key"},
	}

	for _, meta := range PlatformRegistry {
		meta := meta
		t.Run(meta.ID, func(t *testing.T) {
			switch meta.ID {
			case "antigravity":
				// Antigravity uses language_server shim + ag-gateway.txt (tested separately in runtime tests).
				if meta.Name == "" || meta.Group != "desktop" {
					t.Fatalf("unexpected antigravity meta: %+v", meta)
				}
				return

			case "cherry":
				for _, ep := range endpoints {
					capturedURIs = nil
					if err := ApplyNonAGPlatform("cherry", ep.url, ep.key, ep.name, "openai", sampleModels); err != nil {
						t.Fatalf("cherry apply (%s) failed: %v", ep.name, err)
					}
					if len(capturedURIs) != 1 || !strings.HasPrefix(capturedURIs[0], "cherrystudio://") {
						t.Fatalf("cherry apply (%s) did not emit cherrystudio:// URI: %v", ep.name, capturedURIs)
					}
					if cfg, _, detail := DetectPlatformConfigured("cherry"); !cfg {
						t.Fatalf("cherry not detected as configured after apply (%s): detail=%q", ep.name, detail)
					}
					if err := RestoreNonAGPlatform("cherry"); err != nil {
						t.Fatalf("cherry restore (%s) failed: %v", ep.name, err)
					}
					if cfg, _, detail := DetectPlatformConfigured("cherry"); cfg {
						t.Fatalf("cherry still detected as configured after restore (%s): detail=%q", ep.name, detail)
					}
				}
				return

			case "magpie":
				for _, ep := range endpoints {
					uri := BuildMagpieImportURL(ep.url, "https://ohlaoai.com", ep.key, true)
					if !strings.HasPrefix(uri, "magpie://import?") || !strings.Contains(uri, "key="+ep.key) {
						t.Fatalf("invalid magpie URI (%s): %s", ep.name, uri)
					}
					if !strings.Contains(uri, strings.ReplaceAll(strings.TrimPrefix(ep.url, "https://"), "/", "")) {
						t.Fatalf("magpie URI missing endpoint host (%s): %s", ep.name, uri)
					}
				}
				return
			}

			// All 17 direct file-writing client adapters:
			// Must succeed on Apply, write valid file, DetectPlatformConfigured == true,
			// Restore cleanly, and flip DetectPlatformConfigured == false — for BOTH OHLAO and third-party relays!
			for _, ep := range endpoints {
				if err := ApplyNonAGPlatform(meta.ID, ep.url, ep.key, ep.name, meta.DefaultProto, sampleModels); err != nil {
					t.Fatalf("%s apply (%s) failed: %v", meta.ID, ep.name, err)
				}
				cfg, _, detail := DetectPlatformConfigured(meta.ID)
				if !cfg {
					t.Fatalf("%s (%s): DetectPlatformConfigured() = false after Apply (detail=%q)", meta.ID, ep.name, detail)
				}
				cfgPath := PlatformConfigPrimaryPath(meta.ID)
				if cfgPath != "" {
					raw, err := os.ReadFile(cfgPath)
					if err != nil {
						t.Fatalf("%s (%s): expected config file %q to exist after Apply: %v", meta.ID, ep.name, cfgPath, err)
					}
					if strings.HasSuffix(strings.ToLower(cfgPath), ".json") {
						var parsed any
						if err := json.Unmarshal(raw, &parsed); err != nil {
							t.Fatalf("%s (%s): wrote invalid JSON to %s: %v", meta.ID, ep.name, cfgPath, err)
						}
					}
				}
				if err := RestoreNonAGPlatform(meta.ID); err != nil {
					t.Fatalf("%s restore (%s) failed: %v", meta.ID, ep.name, err)
				}
				if cfg2, _, detail2 := DetectPlatformConfigured(meta.ID); cfg2 {
					t.Fatalf("%s (%s): DetectPlatformConfigured() still true after Restore (detail=%q)", meta.ID, ep.name, detail2)
				}
			}
		})
	}
}

func TestHandlePlatformTestHonorsExplicitKeyIDAndProtocols(t *testing.T) {
	// Mock 3 distinct upstream servers:
	// 1) Good OpenAI-compatible relay (200 + 2 models)
	// 2) Bad key server (401 Unauthorized)
	// 3) Gemini v1beta server (200 + 3 models, checks x-goog-api-key)
	srvGood := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer test-good-placeholder" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5.4"},{"id":"claude-sonnet-4-6"}]}`))
	}))
	defer srvGood.Close()

	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srvBad.Close()

	srvGemini := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models" || r.Header.Get("x-goog-api-key") != "test-gem-placeholder" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-pro"},{"name":"models/gemini-2.5-flash"},{"name":"models/gemini-3"}]}`))
	}))
	defer srvGemini.Close()

	state := coresettings.Settings{
		Endpoint: srvGood.URL,
		Keys: []coresettings.KeyEntry{
			{ID: "k-good", Key: "test-good-placeholder", BaseURL: srvGood.URL},
			{ID: "k-bad", Key: "test-bad-placeholder", BaseURL: srvBad.URL},
			{ID: "k-gem", Key: "test-gem-placeholder", BaseURL: srvGemini.URL, Protocol: "gemini"},
		},
		PlatformKeys: map[string]string{
			"codex": "k-good",
		},
	}

	prevHost := host
	Configure(&appctx.Host{
		SettingsSnapshot: func() coresettings.Settings { return coresettings.CloneSettings(state) },
		EndpointForKey:   func(k coresettings.KeyEntry) string { return k.BaseURL },
		CurrentKey:       func() string { return state.Keys[0].Key },
		ActiveEndpoint:   func() string { return state.Endpoint },
		DefaultEndpoint:  func() string { return state.Endpoint },
	}, Deps{})
	t.Cleanup(func() { Configure(prevHost, Deps{}) })

	// 1) Explicit bad keyId on codex MUST hit srvBad and fail with 401 (never silently fall back to k-good!)
	recBad := httptest.NewRecorder()
	HandlePlatformTest(recBad, httptest.NewRequest(http.MethodPost, "/api/platform/test", strings.NewReader(`{"platform":"codex","keyId":"k-bad"}`)))
	var outBad PlatformTestResult
	if err := json.Unmarshal(recBad.Body.Bytes(), &outBad); err != nil {
		t.Fatal(err)
	}
	if outBad.OK || outBad.StatusCode != 401 || outBad.Endpoint != srvBad.URL {
		t.Fatalf("expected explicit bad keyId to hit srvBad and fail 401, got %+v", outBad)
	}

	// 2) Explicit good keyId succeeds with 2 models
	recGood := httptest.NewRecorder()
	HandlePlatformTest(recGood, httptest.NewRequest(http.MethodPost, "/api/platform/test", strings.NewReader(`{"platform":"codex","keyId":"k-good"}`)))
	var outGood PlatformTestResult
	if err := json.Unmarshal(recGood.Body.Bytes(), &outGood); err != nil {
		t.Fatal(err)
	}
	if !outGood.OK || outGood.ModelCount != 2 || outGood.Endpoint != srvGood.URL {
		t.Fatalf("expected good keyId ok with 2 models, got %+v", outGood)
	}

	// 3) Gemini platform/key probes /v1beta/models with x-goog-api-key and parses .models count
	recGem := httptest.NewRecorder()
	HandlePlatformTest(recGem, httptest.NewRequest(http.MethodPost, "/api/platform/test", strings.NewReader(`{"platform":"gemini","keyId":"k-gem"}`)))
	var outGem PlatformTestResult
	if err := json.Unmarshal(recGem.Body.Bytes(), &outGem); err != nil {
		t.Fatal(err)
	}
	if !outGem.OK || outGem.ModelCount != 3 || outGem.Endpoint != srvGemini.URL {
		t.Fatalf("expected gemini /v1beta/models ok with 3 models, got %+v", outGem)
	}
}
