package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
)

// mockGateway serves a Sub2API-shaped /v1/usage payload. balance/days are
// pointers so tests can mutate them between evaluations.
func mockGateway(t *testing.T, balance *float64, daysUntilExpiry *int, hits *atomic.Int64) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		if r.URL.Path != "/v1/usage" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		doc := map[string]any{
			"balance": *balance,
			"usage": map[string]any{"today": map[string]any{
				"input_tokens": 1000, "cache_read_tokens": 3000, "actual_cost": 1.25,
			}},
		}
		if daysUntilExpiry != nil {
			doc["days_until_expiry"] = *daysUntilExpiry
			doc["expires_at"] = time.Now().Add(time.Duration(*daysUntilExpiry) * 24 * time.Hour).UTC().Format(time.RFC3339)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(doc)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func testBindings(endpoint string) func() []PlatformBinding {
	return func() []PlatformBinding {
		return []PlatformBinding{
			{ID: "claude", Name: "Claude Code", Group: "cli", Mode: "gateway", KeyID: "k1", KeyLabel: "主力", Endpoint: endpoint, APIKey: "sk-test"},
			{ID: "codex", Name: "Codex", Group: "desktop", Mode: "gateway", KeyID: "k1", KeyLabel: "主力", Endpoint: endpoint, APIKey: "sk-test"},
			{ID: "gemini", Name: "Gemini CLI", Group: "cli", Mode: "official"},
			{ID: "aider", Name: "Aider", Group: "cli", Mode: "gateway"},
		}
	}
}

// Full chain: mock gateway → costaudit balance + expiry → evaluate →
// grouped notifications → dedupe cooldown → read → persistence reload.
func TestEvaluateBalanceLowExpiryDedupeAndRead(t *testing.T) {
	balance := 3.20 // below warn 5, above critical 1
	days := 3       // within warn 7, above critical 1
	var hits atomic.Int64
	srv := mockGateway(t, &balance, &days, &hits)

	dir := t.TempDir()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	svc := NewService(nil, Deps{
		DataDir:   dir,
		Now:       func() time.Time { return now },
		Platforms: testBindings(srv.URL),
	})

	res, err := svc.Evaluate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 2 {
		t.Fatalf("created %d notifications, want 2 (balance_low + key_expiring): %+v", len(res.Created), res.Created)
	}
	byRule := map[string]Notification{}
	for _, n := range res.Created {
		byRule[n.Rule] = n
		if len(n.PlatformIDs) != 2 {
			t.Errorf("rule %s platformIds=%v, want both ends sharing the wallet grouped", n.Rule, n.PlatformIDs)
		}
		if n.Action != "/account" {
			t.Errorf("rule %s action=%q", n.Rule, n.Action)
		}
	}
	if byRule[RuleBalanceLow].Severity != SeverityWarning {
		t.Errorf("balance severity=%q", byRule[RuleBalanceLow].Severity)
	}
	if res.UnreadCount != 2 {
		t.Errorf("unread=%d want 2", res.UnreadCount)
	}
	// Summary: shared wallet counted once; official/no-key ends unknown.
	sum := res.Summary
	if sum.Totals.DistinctWallets != 1 || sum.Totals.BalanceUSD == nil || *sum.Totals.BalanceUSD != 3.20 {
		t.Errorf("totals=%+v", sum.Totals)
	}
	if sum.Totals.KnownCount != 2 || sum.Totals.UnknownCount != 2 {
		t.Errorf("known/unknown=%d/%d", sum.Totals.KnownCount, sum.Totals.UnknownCount)
	}
	for _, e := range sum.Platforms {
		switch e.PlatformID {
		case "claude":
			if e.Status != StatusLow || e.TodayCostUSD == nil || *e.TodayCostUSD != 1.25 ||
				e.BalanceSource != "sub2api_usage" || e.KeyDaysUntilExpiry == nil || *e.KeyDaysUntilExpiry != 3 {
				t.Errorf("claude entry=%+v", e)
			}
		case "gemini", "aider":
			if e.Status != StatusUnknown || e.BalanceUSD != nil || e.UnknownReason == "" {
				t.Errorf("%s must be honest unknown: %+v", e.PlatformID, e)
			}
		}
	}
	// Balance+expiry fetched once per distinct wallet per evaluate, not per end:
	// 2 requests total (one balance, one expiry) despite 2 ends sharing the key.
	if got := hits.Load(); got != 2 {
		t.Errorf("gateway hits=%d want 2 (deduped wallet)", got)
	}

	// Second evaluate inside cooldown: no duplicates.
	res2, err := svc.Evaluate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Created) != 0 {
		t.Fatalf("cooldown violated, created %+v", res2.Created)
	}

	// Escalation: balance drops below critical → new critical alert even
	// inside the warning cooldown.
	balance = 0.50
	res3, err := svc.Evaluate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res3.Created) != 1 || res3.Created[0].Rule != RuleBalanceCritical {
		t.Fatalf("escalation created=%+v", res3.Created)
	}

	// After cooldown expiry the warning-level rule can fire again (balance
	// back in warn band), proving LastFired is time-based, not permanent.
	now = now.Add(25 * time.Hour)
	balance = 4.00
	res4, err := svc.Evaluate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range res4.Created {
		if n.Rule == RuleBalanceLow {
			found = true
		}
	}
	if !found {
		t.Fatalf("after cooldown balance_low should refire, created=%+v", res4.Created)
	}

	// Mark one read, then all; unread count follows.
	notes, unread := svc.Notifications(0, false)
	if unread != len(notes) || unread == 0 {
		t.Fatalf("notes=%d unread=%d", len(notes), unread)
	}
	changed, foundID, err := svc.MarkRead(notes[0].ID, false)
	if err != nil || !foundID || changed != 1 {
		t.Fatalf("markRead changed=%d found=%v err=%v", changed, foundID, err)
	}
	if svc.UnreadCount() != unread-1 {
		t.Fatalf("unread after one read=%d", svc.UnreadCount())
	}
	if _, foundID, _ := svc.MarkRead("al-nope", false); foundID {
		t.Fatal("unknown id reported found")
	}

	// Persistence: a fresh service on the same dir sees settings,
	// notifications and read state.
	svc2 := NewService(nil, Deps{DataDir: dir, Platforms: testBindings(srv.URL)})
	notes2, unread2 := svc2.Notifications(0, false)
	if len(notes2) != len(notes) || unread2 != unread-1 {
		t.Fatalf("reloaded notes=%d unread=%d want %d/%d", len(notes2), unread2, len(notes), unread-1)
	}
	if _, err := os.Stat(filepath.Join(dir, "alerts.json")); err != nil {
		t.Fatal(err)
	}
}

// No expiry fields from the gateway → expiry rule unknown, never judged;
// healthy balance → no notifications; checks explain themselves.
func TestEvaluateUnknownExpiryAndHealthyBalance(t *testing.T) {
	balance := 100.0
	srv := mockGateway(t, &balance, nil, nil)
	svc := NewService(nil, Deps{DataDir: t.TempDir(), Platforms: testBindings(srv.URL)})

	res, err := svc.Evaluate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 0 {
		t.Fatalf("healthy gateway created %+v", res.Created)
	}
	checks := map[string]RuleCheck{}
	for _, c := range res.Checks {
		checks[c.Rule] = c
	}
	if checks[RuleBalanceLow].Status != "ok" {
		t.Errorf("balance check=%+v", checks[RuleBalanceLow])
	}
	if checks[RuleKeyExpiring].Status != "unknown" || checks[RuleKeyExpiring].Reason == "" {
		t.Errorf("expiry check must be unknown with reason: %+v", checks[RuleKeyExpiring])
	}
	if checks[RuleClientUpdate].Status != "unknown" {
		t.Errorf("update check without injection must be unknown: %+v", checks[RuleClientUpdate])
	}
	for _, e := range res.Summary.Platforms {
		if e.PlatformID == "claude" && (e.KeyDaysUntilExpiry != nil || e.KeyExpiryUnknown == "") {
			t.Errorf("expiry must stay unknown: %+v", e)
		}
	}
}

// Gateway without balance API (404 everywhere) → unknown with reason, no
// fabricated numbers, no notifications.
func TestSummaryGatewayWithoutBalanceAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	svc := NewService(nil, Deps{DataDir: t.TempDir(), Platforms: testBindings(srv.URL)})
	sum := svc.Summary(context.Background())
	for _, e := range sum.Platforms {
		if e.PlatformID == "claude" {
			if e.Status != StatusUnknown || e.BalanceUSD != nil || e.TodayCostUSD != nil || e.UnknownReason == "" {
				t.Errorf("must be unknown without numbers: %+v", e)
			}
		}
	}
	if sum.Totals.BalanceUSD != nil {
		t.Errorf("totals balance fabricated: %v", *sum.Totals.BalanceUSD)
	}
}

// Default bindings cover the full 19-client registry from settings alone.
func TestDefaultBindingsCoverRegistry(t *testing.T) {
	balance := 42.0
	srv := mockGateway(t, &balance, nil, nil)
	host := &appctx.Host{
		AppDataDir: func() string { return t.TempDir() },
		AppName:    func() string { return "OHLAO" },
		SettingsSnapshot: func() coresettings.Settings {
			return coresettings.Settings{
				Endpoint:  srv.URL,
				CurrentID: "k1",
				Keys:      []coresettings.KeyEntry{{ID: "k1", Key: "sk-test", Label: "主力"}},
			}
		},
		ActiveEndpoint: func() string { return srv.URL },
	}
	svc := NewService(host, Deps{})
	sum := svc.Summary(context.Background())
	if len(sum.Platforms) != len(platforms.PlatformRegistry) || len(sum.Platforms) != 19 {
		t.Fatalf("platforms=%d want 19", len(sum.Platforms))
	}
	if sum.Totals.KnownCount != 19 || sum.Totals.DistinctWallets != 1 {
		t.Errorf("known=%d wallets=%d (all ends share current key)", sum.Totals.KnownCount, sum.Totals.DistinctWallets)
	}
	// No insights wired → local unknown everywhere, gateway numbers intact.
	for _, e := range sum.Platforms {
		if e.LocalUnknownReason == "" || e.LocalTodayCostUSD != nil {
			t.Errorf("%s local must be unknown: %+v", e.PlatformID, e)
		}
	}
}

func TestSettingsPersistenceAndValidation(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(nil, Deps{DataDir: dir})
	if got := svc.Settings(); got != DefaultSettings() {
		t.Fatalf("defaults=%+v", got)
	}
	next := DefaultSettings()
	next.BalanceWarnUSD = 10
	next.CooldownHours = 6
	if _, err := svc.UpdateSettings(next); err != nil {
		t.Fatal(err)
	}
	svc2 := NewService(nil, Deps{DataDir: dir})
	if got := svc2.Settings(); got.BalanceWarnUSD != 10 || got.CooldownHours != 6 {
		t.Fatalf("reloaded settings=%+v", got)
	}
	bad := DefaultSettings()
	bad.BalanceCriticalUSD = 99 // above warn
	if _, err := svc.UpdateSettings(bad); err == nil {
		t.Fatal("invalid thresholds accepted")
	}
}

func TestClientUpdateRule(t *testing.T) {
	balance := 100.0
	srv := mockGateway(t, &balance, nil, nil)
	svc := NewService(nil, Deps{
		DataDir:   t.TempDir(),
		Platforms: testBindings(srv.URL),
		VersionChecks: func(ctx context.Context) ([]VersionCheck, error) {
			return []VersionCheck{
				{PlatformID: "ohlao-assistant", Name: "OHLAO 助手", CurrentVersion: "1.4.0", LatestVersion: "v1.5.0", Source: "selfupdate_manifest", Action: "/settings"},
				{PlatformID: "claude", Name: "Claude Code", CurrentVersion: "", LatestVersion: "2.0.0", Source: "x"},
				{PlatformID: "codex", Name: "Codex", CurrentVersion: "garbage", LatestVersion: "9.9.9", Source: "x"},
			}, nil
		},
	})
	res, err := svc.Evaluate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 1 || res.Created[0].Rule != RuleClientUpdate ||
		!strings.Contains(res.Created[0].Title, "1.5.0") {
		t.Fatalf("created=%+v (empty/garbage versions must not alert)", res.Created)
	}
	// Same latest version again → deduped by rule+platform+version.
	res2, _ := svc.Evaluate(context.Background())
	if len(res2.Created) != 0 {
		t.Fatalf("update alert duplicated: %+v", res2.Created)
	}
}

func TestLocalUsageFromInsightsResult(t *testing.T) {
	today := time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	res := map[string]any{
		"clients": []any{
			map[string]any{"id": "claude", "detected": true, "sessionCount": float64(3), "totalTokens": float64(9000)},
			map[string]any{"id": "cursor", "detected": true, "sessionCount": float64(1), "totalTokens": float64(5)},
		},
		"sessions": []any{
			map[string]any{"client": "claude", "daily": map[string]any{
				"2026-12-28": map[string]any{"tokens": float64(4000), "costUsd": 0.42},
				"2026-12-27": map[string]any{"tokens": float64(9999), "costUsd": 9.99},
			}},
			map[string]any{"client": "claude", "daily": map[string]any{
				"2026-12-28": map[string]any{"tokens": float64(1000), "costUsd": 0.08},
			}},
		},
	}
	out := LocalUsageFromInsightsResult(res, today)
	lu, ok := out["claude"]
	if !ok || lu.SessionCount != 3 || lu.TodayTokens == nil || *lu.TodayTokens != 5000 ||
		lu.TodayCostUSD == nil || fmt.Sprintf("%.2f", *lu.TodayCostUSD) != "0.50" {
		t.Fatalf("claude local=%+v", lu)
	}
	if _, ok := out["cursor"]; ok {
		t.Fatal("cursor is not in the 19-client registry and must be dropped")
	}
}

// HTTP contract: routes, shapes, partial settings PUT, read-all.
func TestHTTPHandlers(t *testing.T) {
	balance := 2.0
	days := 2
	srv := mockGateway(t, &balance, &days, nil)
	svc := NewService(nil, Deps{DataDir: t.TempDir(), Platforms: testBindings(srv.URL)})
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	api := httptest.NewServer(mux)
	defer api.Close()

	call := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		var rdr *strings.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		} else {
			rdr = strings.NewReader("")
		}
		req, _ := http.NewRequest(method, api.URL+path, rdr)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var doc map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
			t.Fatalf("%s %s decode: %v", method, path, err)
		}
		return resp.StatusCode, doc
	}

	code, doc := call("POST", "/api/alerts/evaluate", "")
	if code != 200 || doc["ok"] != true || len(doc["created"].([]any)) != 2 {
		t.Fatalf("evaluate code=%d doc=%v", code, doc)
	}
	code, doc = call("GET", "/api/alerts", "")
	if code != 200 || doc["unreadCount"].(float64) != 2 || len(doc["notifications"].([]any)) != 2 {
		t.Fatalf("list code=%d doc=%v", code, doc)
	}
	first := doc["notifications"].([]any)[0].(map[string]any)
	if first["action"] == "" || first["rule"] == "" || first["title"] == "" {
		t.Fatalf("notification shape=%v", first)
	}
	code, doc = call("POST", "/api/alerts/read", fmt.Sprintf(`{"id":%q}`, first["id"]))
	if code != 200 || doc["unreadCount"].(float64) != 1 {
		t.Fatalf("read one code=%d doc=%v", code, doc)
	}
	code, _ = call("POST", "/api/alerts/read", `{"id":"al-nope"}`)
	if code != 404 {
		t.Fatalf("read unknown code=%d want 404", code)
	}
	code, doc = call("POST", "/api/alerts/read", `{"all":true}`)
	if code != 200 || doc["unreadCount"].(float64) != 0 {
		t.Fatalf("read all code=%d doc=%v", code, doc)
	}
	code, doc = call("GET", "/api/usage/summary", "")
	summary := doc["summary"].(map[string]any)
	if code != 200 || len(summary["platforms"].([]any)) != 4 {
		t.Fatalf("summary code=%d doc=%v", code, doc)
	}
	// Partial PUT keeps other fields; invalid combo rejected.
	code, doc = call("PUT", "/api/alerts/settings", `{"balanceWarnUsd":8}`)
	settings := doc["settings"].(map[string]any)
	if code != 200 || settings["balanceWarnUsd"].(float64) != 8 || settings["balanceCriticalUsd"].(float64) != 1 {
		t.Fatalf("put settings code=%d doc=%v", code, doc)
	}
	code, _ = call("PUT", "/api/alerts/settings", `{"balanceCriticalUsd":99}`)
	if code != 400 {
		t.Fatalf("invalid settings code=%d want 400", code)
	}
	code, _ = call("DELETE", "/api/alerts", "")
	if code != 405 {
		t.Fatalf("method guard code=%d want 405", code)
	}
}
