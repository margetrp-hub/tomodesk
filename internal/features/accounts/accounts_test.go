package accounts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
)

func TestAccountsSiteWhitelistAndSSRFBlock(t *testing.T) {
	svc := NewService(&appctx.Host{
		OfficialAccountSites: func() []string { return []string{"https://ohlaoai.com"} },
		OfficialAccountHosts: func() map[string]bool { return map[string]bool{"ohlaoai.com": true} },
		SettingsSnapshot: func() coresettings.Settings {
			return coresettings.Settings{CustomSites: []string{"https://relay.example.com"}}
		},
	}, Deps{})

	if got, err := svc.ValidateSiteURL("HTTPS://OHLAOAI.COM/"); err != nil || got != "https://ohlaoai.com" {
		t.Fatalf("expected official site allowed, got (%q, %v)", got, err)
	}
	if got, err := svc.ValidateSiteURL("https://relay.example.com"); err != nil || got != "https://relay.example.com" {
		t.Fatalf("expected custom site allowed, got (%q, %v)", got, err)
	}
	if _, err := svc.ValidateSiteURL("http://127.0.0.1:8080"); err == nil {
		t.Fatal("expected loopback URL blocked")
	}
}

func newTestOfficialAccountsService(t *testing.T, srvURL string) *Service {
	t.Helper()
	tmp := t.TempDir()
	var cfg coresettings.Settings
	svc := NewService(&appctx.Host{
		AppName:          func() string { return "TomoDeskTest" },
		AppDataDir:       func() string { return tmp },
		HomeDir:          func() string { return tmp },
		SettingsSnapshot: func() coresettings.Settings { return cfg },
		UpdateSettings:   func(fn func(*coresettings.Settings)) { fn(&cfg) },
		SaveSettings:     func() {},
		Protect:          func(b []byte) (string, error) { return "enc:" + string(b), nil },
		Unprotect:        func(s string) ([]byte, error) { return []byte(strings.TrimPrefix(s, "enc:")), nil },
		EmitLog:          func(string, string) {},
	}, Deps{
		PlatformMode:    func(string) string { return "official" },
		SetPlatformMode: func(string, string) {},
		AntigravityOAuth: func() OAuthClientConfig {
			return OAuthClientConfig{
				ClientID:     "test-ag-client.apps.googleusercontent.com",
				ClientSecret: "test-ag-client-secret-fixture", // gitleaks:allow
				RedirectURI:  "http://localhost:8085/callback",
			}
		},
		GeminiOAuth: func() OAuthClientConfig {
			return OAuthClientConfig{
				ClientID:     "test-gem-client.apps.googleusercontent.com",
				ClientSecret: "test-gem-client-secret-fixture", // gitleaks:allow
				RedirectURI:  "https://codeassist.google.com/authcode",
			}
		},
	})
	svc.SetQuotaEndpoints(QuotaEndpoints{
		AGProdCloudCodeURL:  srvURL,
		AGDailyCloudCodeURL: srvURL,
		AGTokenURL:          srvURL + "/oauth/token",
		AGUserInfoURL:       srvURL + "/userinfo",
		GeminiCloudCodeURL:  srvURL,
		GeminiTokenURL:      srvURL + "/gemini/token",
		ClaudeUsageURL:      srvURL + "/claude/usage",
		ClaudeTokenURL:      srvURL + "/claude/token",
		CodexUsageURL:       srvURL + "/codex/usage",
		CodexTokenURL:       srvURL + "/codex/token",
	})
	return svc
}

func TestAntigravityAutoRefreshAnd5hWeeklyQuotaSummary(t *testing.T) {
	refreshCalled := 0
	summaryCalled := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			refreshCalled++
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "1//test-refresh-ok" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "fresh-access-tok",
				"expires_in":   3600,
				"token_type":   "Bearer",
			})
		case "/v1internal:loadCodeAssist":
			if r.Header.Get("Authorization") != "Bearer fresh-access-tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cloudaicompanionProject": "proj-123",
				"paidTier":                map[string]any{"id": "g1-pro-tier", "name": "Google AI Pro"},
			})
		case "/v1internal:retrieveUserQuotaSummary":
			summaryCalled++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"groups": []map[string]any{
					{
						"displayName": "Gemini 2.5 Pro",
						"buckets": []map[string]any{
							{"bucketId": "gemini-5h", "window": "5h", "remainingFraction": 1.0, "resetTime": time.Now().Add(4 * time.Hour).UTC().Format(time.RFC3339)},
							{"bucketId": "gemini-weekly", "window": "weekly", "remainingFraction": 0.85, "resetTime": time.Now().Add(36 * time.Hour).UTC().Format(time.RFC3339)},
						},
					},
					{
						"displayName": "Claude / 3P",
						"buckets": []map[string]any{
							{"bucketId": "claude-5h", "window": "5h", "remainingFraction": 0.6, "resetTime": time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)},
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := newTestOfficialAccountsService(t, srv.URL)
	expiredAt := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	rec := officialAccountRecord{
		Platform: "antigravity",
		Email:    "user@example.com",
		Files: map[string][]byte{
			"antigravity-oauth-token-unified": []byte(`{"id_token_email":"user@example.com","token":{"access_token":"stale-tok","refresh_token":"1//test-refresh-ok","expiry":"` + expiredAt + `"}}`),
		},
	}

	snap, tier := svc.fetchAntigravityOfficialQuotaWithRefresh(context.Background(), srv.Client(), &rec, time.Now())
	if snap == nil || snap.Status != "ok" {
		t.Fatalf("expected auto-refreshed ok quota, got %+v", snap)
	}
	if refreshCalled != 1 || summaryCalled != 1 {
		t.Fatalf("expected 1 refresh & 1 summary call, got refresh=%d summary=%d", refreshCalled, summaryCalled)
	}
	if tier != "Pro" {
		t.Fatalf("tier = %q, want Pro", tier)
	}
	if len(snap.Buckets) != 3 || snap.Buckets[0].Label != "Gemini 5h" || snap.Buckets[1].Label != "Gemini 周限" || snap.Buckets[1].RemainingPct != 85 {
		t.Fatalf("unexpected 5h/weekly buckets: %+v", snap.Buckets)
	}
	// Verify refreshed access_token was persisted back onto rec.Files
	at, rt, _, _ := extractAGOAuthTokens(rec.Files["antigravity-oauth-token-unified"])
	if at != "fresh-access-tok" || rt != "1//test-refresh-ok" {
		t.Fatalf("expected refreshed token persisted, got at=%q rt=%q", at, rt)
	}
}

func TestAntigravityOAuthStartExchangeAndRefreshTokenImport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") == "authorization_code" && r.Form.Get("code") == "4/test-auth-code" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "oauth-access-1",
					"refresh_token": "1//oauth-refresh-1",
					"expires_in":    3600,
					"token_type":    "Bearer",
				})
				return
			}
			if r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") == "1//imported-rt" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token": "imported-access-1",
					"expires_in":   3600,
					"token_type":   "Bearer",
				})
				return
			}
			w.WriteHeader(http.StatusBadRequest)
		case "/userinfo":
			if r.Header.Get("Authorization") == "Bearer oauth-access-1" {
				_ = json.NewEncoder(w).Encode(map[string]any{"email": "oauth-user@gmail.com"})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"email": "import-user@gmail.com"})
			}
		case "/v1internal:loadCodeAssist":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cloudaicompanionProject": "proj-x",
				"paidTier":                map[string]any{"id": "g1-ultra-tier"},
			})
		case "/v1internal:retrieveUserQuotaSummary":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"groups": []map[string]any{
					{"displayName": "Gemini", "buckets": []map[string]any{{"bucketId": "g5h", "window": "5h", "remainingFraction": 0.9}}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := newTestOfficialAccountsService(t, srv.URL)

	// 1. OAuth Start -> Exchange via pasted full callback URL
	recStart := httptest.NewRecorder()
	svc.HandleOfficialAccountsOAuthStart(recStart, httptest.NewRequest(http.MethodPost, "/api/official-accounts/oauth/start", strings.NewReader(`{"platform":"antigravity","openBrowser":false}`)))
	if recStart.Code != http.StatusOK {
		t.Fatalf("oauth start failed: %d %s", recStart.Code, recStart.Body.String())
	}
	var startResp struct {
		OK        bool   `json:"ok"`
		SessionID string `json:"sessionId"`
		AuthURL   string `json:"authUrl"`
	}
	_ = json.Unmarshal(recStart.Body.Bytes(), &startResp)
	if !startResp.OK || startResp.SessionID == "" || !strings.Contains(startResp.AuthURL, "code_challenge_method=S256") {
		t.Fatalf("unexpected oauth start resp: %+v", startResp)
	}

	recEx := httptest.NewRecorder()
	bodyEx := `{"sessionId":"` + startResp.SessionID + `","codeOrUrl":"http://localhost:8085/callback?code=4/test-auth-code"}`
	svc.HandleOfficialAccountsOAuthExchange(recEx, httptest.NewRequest(http.MethodPost, "/api/official-accounts/oauth/exchange", strings.NewReader(bodyEx)))
	if recEx.Code != http.StatusOK || !strings.Contains(recEx.Body.String(), "oauth-user@gmail.com") || !strings.Contains(recEx.Body.String(), `"plan":"Ultra"`) {
		t.Fatalf("oauth exchange failed: %d %s", recEx.Code, recEx.Body.String())
	}

	// 2. Direct refresh_token import
	recImp := httptest.NewRecorder()
	svc.HandleOfficialAccountsImport(recImp, httptest.NewRequest(http.MethodPost, "/api/official-accounts/import", strings.NewReader(`{"platform":"antigravity","payload":"1//imported-rt"}`)))
	if recImp.Code != http.StatusOK || !strings.Contains(recImp.Body.String(), "import-user@gmail.com") {
		t.Fatalf("antigravity refresh_token import failed: %d %s", recImp.Code, recImp.Body.String())
	}
}

func TestClaudeGeminiCodexOAuthExchangeAndAutoRefresh(t *testing.T) {
	claudeRefreshCount := 0
	geminiRefreshCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/claude/token":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["grant_type"] == "authorization_code" {
				if body["code"] != "cl-code-1" || body["state"] == "" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "cl-access-1",
					"refresh_token": "cl-refresh-1",
					"expires_in":    3600,
					"account":       map[string]any{"uuid": "u-cl-1", "email_address": "claude-user@example.com"},
				})
				return
			}
			if body["grant_type"] == "refresh_token" && body["refresh_token"] == "cl-refresh-stale" {
				claudeRefreshCount++
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "cl-access-fresh",
					"refresh_token": "cl-refresh-fresh",
					"expires_in":    3600,
				})
				return
			}
			w.WriteHeader(http.StatusBadRequest)
		case "/claude/usage":
			auth := r.Header.Get("Authorization")
			if auth != "Bearer cl-access-1" && auth != "Bearer cl-access-fresh" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"five_hour": map[string]any{"utilization": 25.0, "resets_at": time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339)},
			})
		case "/gemini/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") == "authorization_code" && r.Form.Get("code") == "gem-code-1" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "gem-access-1",
					"refresh_token": "1//gem-refresh-1",
					"expires_in":    3600,
				})
				return
			}
			if r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") == "1//gem-refresh-stale" {
				geminiRefreshCount++
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token": "gem-access-fresh",
					"expires_in":   3600,
				})
				return
			}
			w.WriteHeader(http.StatusBadRequest)
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "gemini-user@gmail.com"})
		case "/v1internal:loadCodeAssist":
			auth := r.Header.Get("Authorization")
			if auth != "Bearer gem-access-1" && auth != "Bearer gem-access-fresh" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cloudaicompanionProject": "gem-proj",
				"currentTier":             map[string]any{"id": "free-tier", "name": "Free"},
			})
		case "/v1internal:retrieveUserQuota":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"buckets": []map[string]any{
					{"modelId": "gemini-2.5-pro", "remainingFraction": 0.92},
				},
			})
		case "/codex/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") == "authorization_code" && r.Form.Get("code") == "cx-code-1" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "cx-access-1",
					"refresh_token": "rt_cx_1",
					"expires_in":    3600,
				})
				return
			}
			w.WriteHeader(http.StatusBadRequest)
		case "/codex/usage":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"plan_type": "plus",
				"rate_limit": map[string]any{
					"primary_window": map[string]any{"used_percent": 10.0, "limit_window_seconds": 18000},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := newTestOfficialAccountsService(t, srv.URL)

	// 1. Claude OAuth start + code#state exchange
	recClStart := httptest.NewRecorder()
	svc.HandleOfficialAccountsOAuthStart(recClStart, httptest.NewRequest(http.MethodPost, "/api/official-accounts/oauth/start", strings.NewReader(`{"platform":"claude","openBrowser":false}`)))
	if recClStart.Code != http.StatusOK {
		t.Fatalf("claude oauth start failed: %d %s", recClStart.Code, recClStart.Body.String())
	}
	var clStart struct {
		SessionID string `json:"sessionId"`
		AuthURL   string `json:"authUrl"`
	}
	_ = json.Unmarshal(recClStart.Body.Bytes(), &clStart)
	if !strings.Contains(clStart.AuthURL, DefaultClaudeAuthorizeURL) {
		t.Fatalf("unexpected claude authUrl: %s", clStart.AuthURL)
	}
	// Extract generated state from AuthURL to form code#state
	stateIdx := strings.Index(clStart.AuthURL, "state=")
	clState := clStart.AuthURL[stateIdx+len("state="):]
	recClEx := httptest.NewRecorder()
	svc.HandleOfficialAccountsOAuthExchange(recClEx, httptest.NewRequest(http.MethodPost, "/api/official-accounts/oauth/exchange",
		strings.NewReader(`{"sessionId":"`+clStart.SessionID+`","codeOrUrl":"cl-code-1#`+clState+`"}`)))
	if recClEx.Code != http.StatusOK || !strings.Contains(recClEx.Body.String(), "claude-user@example.com") {
		t.Fatalf("claude oauth exchange failed: %d %s", recClEx.Code, recClEx.Body.String())
	}

	// 2. Claude auto-refresh on expired accessToken
	clRec := officialAccountRecord{
		Platform: "claude",
		Email:    "claude-user@example.com",
		Files: map[string][]byte{
			".credentials.json": []byte(`{"claudeAiOauth":{"accessToken":"stale-cl","refreshToken":"cl-refresh-stale","expiresAt":1000}}`),
		},
	}
	clSnap, _ := svc.fetchClaudeOfficialQuota(context.Background(), srv.Client(), &clRec, time.Now())
	if clSnap == nil || clSnap.Status != "ok" || claudeRefreshCount != 1 {
		t.Fatalf("claude auto-refresh failed: snap=%+v refreshCount=%d", clSnap, claudeRefreshCount)
	}

	// 3. Gemini CLI OAuth start + exchange + auto-refresh
	recGemStart := httptest.NewRecorder()
	svc.HandleOfficialAccountsOAuthStart(recGemStart, httptest.NewRequest(http.MethodPost, "/api/official-accounts/oauth/start", strings.NewReader(`{"platform":"gemini","openBrowser":false}`)))
	if recGemStart.Code != http.StatusOK {
		t.Fatalf("gemini oauth start failed: %d %s", recGemStart.Code, recGemStart.Body.String())
	}
	var gemStart struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(recGemStart.Body.Bytes(), &gemStart)
	recGemEx := httptest.NewRecorder()
	svc.HandleOfficialAccountsOAuthExchange(recGemEx, httptest.NewRequest(http.MethodPost, "/api/official-accounts/oauth/exchange",
		strings.NewReader(`{"sessionId":"`+gemStart.SessionID+`","codeOrUrl":"gem-code-1"}`)))
	if recGemEx.Code != http.StatusOK || !strings.Contains(recGemEx.Body.String(), "gemini-user@gmail.com") {
		t.Fatalf("gemini oauth exchange failed: %d %s", recGemEx.Code, recGemEx.Body.String())
	}

	gemRec := officialAccountRecord{
		Platform: "gemini",
		Email:    "gemini-user@gmail.com",
		Files: map[string][]byte{
			"oauth_creds.json": []byte(`{"access_token":"stale-gem","refresh_token":"1//gem-refresh-stale","expiry_date":1000}`),
		},
	}
	gemSnap, _ := svc.fetchGeminiOfficialQuota(context.Background(), srv.Client(), &gemRec, time.Now())
	if gemSnap == nil || gemSnap.Status != "ok" || geminiRefreshCount != 1 {
		t.Fatalf("gemini auto-refresh failed: snap=%+v refreshCount=%d", gemSnap, geminiRefreshCount)
	}

	// 4. Codex OAuth start + exchange
	recCxStart := httptest.NewRecorder()
	svc.HandleOfficialAccountsOAuthStart(recCxStart, httptest.NewRequest(http.MethodPost, "/api/official-accounts/oauth/start", strings.NewReader(`{"platform":"codex","openBrowser":false}`)))
	var cxStart struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(recCxStart.Body.Bytes(), &cxStart)
	recCxEx := httptest.NewRecorder()
	svc.HandleOfficialAccountsOAuthExchange(recCxEx, httptest.NewRequest(http.MethodPost, "/api/official-accounts/oauth/exchange",
		strings.NewReader(`{"sessionId":"`+cxStart.SessionID+`","codeOrUrl":"http://localhost:1455/auth/callback?code=cx-code-1"}`)))
	if recCxEx.Code != http.StatusOK || !strings.Contains(recCxEx.Body.String(), `"plan":"Plus"`) {
		t.Fatalf("codex oauth exchange failed: %d %s", recCxEx.Code, recCxEx.Body.String())
	}
}
