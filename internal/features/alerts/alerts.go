// Package alerts implements quota/usage alerting and the notification center
// (OHLAO 助手阶段2, core side).
//
// Data honesty rules enforced throughout this package:
//   - Gateway balance / today-cost numbers come only from
//     costaudit.FetchGatewayBalance (Sub2API /v1/usage, NewAPI billing
//     fallback). Ends without a bound key, in official-account mode, or whose
//     gateway exposes no balance API are reported as status "unknown" with a
//     human-readable reason; numbers are never fabricated or estimated into
//     the real-balance fields.
//   - Local per-client session statistics (insights) are estimates and are
//     carried in separate local* fields with their own source label; they are
//     never merged into gateway balance/today-cost fields.
//   - Key expiry is judged only when the gateway actually returns expiry data
//     (/v1/usage expires_at / days_until_expiry, the same schema
//     internal/core/billing parses); otherwise it stays unknown.
//   - Client new-version checks run only over injected VersionChecks
//     (e.g. selfupdate manifest via SelfUpdateVersionChecks). The installer
//     catalog carries no per-client version data today, so without injection
//     that rule reports unknown instead of guessing.
//
// Persistence: core/settings.Settings has no alerts fields and
// internal/runtime saveSettings() whitelists persisted fields, so thresholds
// cannot ride the existing settings mechanism without touching runtime.
// Alerts therefore keep one self-owned JSON file in the app data directory
// (<AppDataDir>/<AppName>/alerts.json, atomic write, 0600) holding settings,
// notifications and dedupe cooldown state.
package alerts

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/costaudit"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

// Status values for one platform's usage entry.
const (
	StatusOK       = "ok"
	StatusLow      = "low"
	StatusCritical = "critical"
	StatusUnknown  = "unknown"
)

// Rule identifiers stored on notifications and used as dedupe keys.
const (
	RuleBalanceLow      = "balance_low"
	RuleBalanceCritical = "balance_critical"
	RuleKeyExpiring     = "key_expiring"
	RuleKeyExpired      = "key_expired"
	RuleClientUpdate    = "client_update"
)

// Severity values for notifications.
const (
	SeverityWarning  = "warning"
	SeverityCritical = "critical"
	SeverityInfo     = "info"
)

// PlatformBinding is the resolved per-client wiring the aggregator needs.
// APIKey is internal-only and must never be serialized to the frontend.
type PlatformBinding struct {
	ID         string
	Name       string
	Group      string
	Mode       string // "gateway" | "official"
	KeyID      string
	KeyLabel   string
	Endpoint   string
	APIKey     string `json:"-"`
	Installed  *bool
	Configured *bool
}

// LocalUsage is one client's local session statistics (insights estimate).
type LocalUsage struct {
	Detected      bool
	SessionCount  int64
	TotalTokens   int64
	TodayTokens   *int64
	TodayCostUSD  *float64 // local price-table estimate, not gateway billing
	Source        string   // e.g. "insights_local_estimate"
	UnknownReason string   // set when the client has no local data source
}

// KeyExpiry is gateway-reported key expiry. Known=false means the gateway
// returned no expiry data and the expiry rule must stay unknown.
type KeyExpiry struct {
	Known           bool
	ExpiresAt       string // raw gateway value (RFC3339 when present)
	DaysUntilExpiry *int
	Source          string // e.g. "sub2api_usage"
	UnknownReason   string
}

// VersionCheck is one client's current vs latest version pair. Either side
// empty/unparseable makes the check unknown rather than "up to date".
type VersionCheck struct {
	PlatformID     string `json:"platformId"`
	Name           string `json:"name"`
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	Source         string `json:"source"`
	Action         string `json:"action,omitempty"` // frontend route, default "/installer"
}

// Deps injects every external data source so handlers/rules are testable
// without a live gateway, Node insights worker, or update server.
type Deps struct {
	// Now is the clock; defaults to time.Now.
	Now func() time.Time
	// DataDir overrides the directory holding alerts.json.
	// Default: <host.AppDataDir>/<host.AppName>.
	DataDir string
	// HTTPClient is used by the default balance/expiry fetchers.
	HTTPClient *http.Client
	// FetchBalance defaults to costaudit.FetchGatewayBalance.
	FetchBalance func(ctx context.Context, baseURL, apiKey string) costaudit.BalanceReading
	// FetchKeyExpiry defaults to FetchGatewayKeyExpiry (/v1/usage expiry fields).
	FetchKeyExpiry func(ctx context.Context, baseURL, apiKey string) KeyExpiry
	// Platforms overrides the 19-client registry + settings resolution.
	Platforms func() []PlatformBinding
	// LocalUsage supplies insights local statistics keyed by platform ID.
	// Nil means not wired: every end reports local data unknown.
	LocalUsage func(ctx context.Context) (map[string]LocalUsage, error)
	// VersionChecks supplies client version pairs (see SelfUpdateVersionChecks).
	// Nil means not wired: the client-update rule reports unknown.
	VersionChecks func(ctx context.Context) ([]VersionCheck, error)
}

// Service is the alerts/notification-center core. Safe for concurrent use.
type Service struct {
	host *appctx.Host
	deps Deps

	mu       sync.Mutex
	loaded   bool
	loadWarn string
	state    storeState
}

// NewService builds the service. host may be nil when Deps fully override
// platform resolution and DataDir (tests).
func NewService(host *appctx.Host, deps Deps) *Service {
	return &Service{host: host, deps: deps}
}

func (s *Service) now() time.Time {
	if s.deps.Now != nil {
		return s.deps.Now()
	}
	return time.Now()
}

func (s *Service) dataDir() string {
	if strings.TrimSpace(s.deps.DataDir) != "" {
		return s.deps.DataDir
	}
	base := sysutil.AppDataDir()
	name := "TomoDesk"
	if s.host != nil {
		if s.host.AppDataDir != nil && strings.TrimSpace(s.host.AppDataDir()) != "" {
			base = s.host.AppDataDir()
		}
		if s.host.AppName != nil && strings.TrimSpace(s.host.AppName()) != "" {
			name = strings.TrimSpace(s.host.AppName())
		}
	}
	return filepath.Join(base, name)
}

func (s *Service) storePath() string { return filepath.Join(s.dataDir(), "alerts.json") }

func (s *Service) fetchBalance(ctx context.Context, baseURL, apiKey string) costaudit.BalanceReading {
	if s.deps.FetchBalance != nil {
		return s.deps.FetchBalance(ctx, baseURL, apiKey)
	}
	return costaudit.FetchGatewayBalance(ctx, s.deps.HTTPClient, baseURL, apiKey)
}

func (s *Service) fetchKeyExpiry(ctx context.Context, baseURL, apiKey string) KeyExpiry {
	if s.deps.FetchKeyExpiry != nil {
		return s.deps.FetchKeyExpiry(ctx, baseURL, apiKey)
	}
	return FetchGatewayKeyExpiry(ctx, s.deps.HTTPClient, baseURL, apiKey)
}

// defaultBindings resolves the 19-client registry against the settings
// snapshot: per-platform bound key, else current key, else first key, else
// legacy single key; endpoint from the key's BaseURL, else host endpoint.
func (s *Service) defaultBindings() []PlatformBinding {
	if s.deps.Platforms != nil {
		return s.deps.Platforms()
	}
	var snapKeys []struct{ id, key, label, baseURL string }
	platformKeys := map[string]string{}
	platformModes := map[string]string{}
	currentID, legacyKey, snapEndpoint, agMode := "", "", "", ""
	if s.host != nil && s.host.SettingsSnapshot != nil {
		snap := s.host.SettingsSnapshot()
		platformKeys = snap.PlatformKeys
		platformModes = snap.PlatformModes
		currentID = strings.TrimSpace(snap.CurrentID)
		legacyKey = strings.TrimSpace(snap.Key)
		snapEndpoint = snap.Endpoint
		agMode = snap.Mode
		for _, k := range snap.Keys {
			snapKeys = append(snapKeys, struct{ id, key, label, baseURL string }{
				strings.TrimSpace(k.ID), strings.TrimSpace(k.Key),
				strings.TrimSpace(k.Label), strings.TrimSpace(k.BaseURL),
			})
		}
	}
	activeEndpoint := snapEndpoint
	if s.host != nil && s.host.ActiveEndpoint != nil {
		if ep := strings.TrimSpace(s.host.ActiveEndpoint()); ep != "" {
			activeEndpoint = ep
		}
	}

	out := make([]PlatformBinding, 0, len(platforms.PlatformRegistry))
	for _, meta := range platforms.PlatformRegistry {
		b := PlatformBinding{ID: meta.ID, Name: meta.Name, Group: meta.Group, Mode: "gateway"}
		if strings.EqualFold(strings.TrimSpace(platformModes[meta.ID]), "official") ||
			(meta.ID == "antigravity" && strings.EqualFold(strings.TrimSpace(agMode), "official")) {
			b.Mode = "official"
		}
		wantID := strings.TrimSpace(platformKeys[meta.ID])
		var chosen *struct{ id, key, label, baseURL string }
		for i := range snapKeys {
			if wantID != "" && snapKeys[i].id == wantID {
				chosen = &snapKeys[i]
				break
			}
		}
		if chosen == nil {
			for i := range snapKeys {
				if currentID != "" && snapKeys[i].id == currentID {
					chosen = &snapKeys[i]
					break
				}
			}
		}
		if chosen == nil && len(snapKeys) > 0 {
			chosen = &snapKeys[0]
		}
		switch {
		case chosen != nil && chosen.key != "":
			b.KeyID, b.KeyLabel, b.APIKey = chosen.id, chosen.label, chosen.key
			b.Endpoint = textutil.FirstNonEmpty(chosen.baseURL, activeEndpoint)
		case legacyKey != "":
			b.KeyID, b.APIKey, b.Endpoint = "legacy", legacyKey, activeEndpoint
		}
		b.Endpoint = textutil.NormalizeGatewayURL(b.Endpoint)
		out = append(out, b)
	}
	return out
}

// UsageEntry is one client's aggregated usage/balance state.
type UsageEntry struct {
	PlatformID string `json:"platformId"`
	Name       string `json:"name"`
	Group      string `json:"group"`
	Mode       string `json:"mode"`
	Installed  *bool  `json:"installed,omitempty"`
	Configured *bool  `json:"configured,omitempty"`

	Status        string `json:"status"` // ok | low | critical | unknown
	UnknownReason string `json:"unknownReason,omitempty"`

	KeyID    string `json:"keyId,omitempty"`
	KeyLabel string `json:"keyLabel,omitempty"`
	KeyMask  string `json:"keyMask,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`

	// Gateway-real numbers (nil when unknown; never estimated).
	BalanceUSD        *float64 `json:"balanceUsd,omitempty"`
	QuotaUsedUSD      *float64 `json:"quotaUsedUsd,omitempty"`
	QuotaRemainingUSD *float64 `json:"quotaRemainingUsd,omitempty"`
	TodayCostUSD      *float64 `json:"todayCostUsd,omitempty"`
	TodayTokens       *int64   `json:"todayTokens,omitempty"`   // input + cache-read, gateway-reported
	BalanceSource     string   `json:"balanceSource,omitempty"` // sub2api_usage | newapi_billing
	BalanceError      string   `json:"balanceError,omitempty"`

	// Key expiry (only when the gateway reports it).
	KeyExpiresAt       string `json:"keyExpiresAt,omitempty"`
	KeyDaysUntilExpiry *int   `json:"keyDaysUntilExpiry,omitempty"`
	KeyExpirySource    string `json:"keyExpirySource,omitempty"`
	KeyExpiryUnknown   string `json:"keyExpiryUnknownReason,omitempty"`

	// Local insights estimate, kept separate from gateway numbers.
	LocalDetected      *bool    `json:"localDetected,omitempty"`
	LocalSessionCount  *int64   `json:"localSessionCount,omitempty"`
	LocalTotalTokens   *int64   `json:"localTotalTokens,omitempty"`
	LocalTodayTokens   *int64   `json:"localTodayTokens,omitempty"`
	LocalTodayCostUSD  *float64 `json:"localTodayCostUsd,omitempty"`
	LocalSource        string   `json:"localSource,omitempty"`
	LocalUnknownReason string   `json:"localUnknownReason,omitempty"`

	ReadAt int64 `json:"readAt"` // unix seconds
}

// UsageTotals aggregates over distinct wallets (endpoint+key), so a wallet
// shared by many clients is counted once, not once per client.
type UsageTotals struct {
	PlatformCount     int      `json:"platformCount"`
	KnownCount        int      `json:"knownCount"`
	UnknownCount      int      `json:"unknownCount"`
	DistinctWallets   int      `json:"distinctWallets"`
	BalanceUSD        *float64 `json:"balanceUsd,omitempty"`        // sum over distinct known wallets
	TodayCostUSD      *float64 `json:"todayCostUsd,omitempty"`      // sum over distinct wallets reporting it
	LocalTodayCostUSD *float64 `json:"localTodayCostUsd,omitempty"` // insights estimate sum
}

// UsageSummary is the GET /api/usage/summary payload body.
type UsageSummary struct {
	GeneratedAt int64        `json:"generatedAt"`
	Platforms   []UsageEntry `json:"platforms"`
	Totals      UsageTotals  `json:"totals"`
}

type walletResult struct {
	balance costaudit.BalanceReading
	expiry  KeyExpiry
}

func walletID(b PlatformBinding) string {
	return textutil.NormalizeGatewayURL(b.Endpoint) + "|" + textutil.FirstNonEmpty(b.KeyID, textutil.MaskKey(b.APIKey))
}

// Summary aggregates all clients. Distinct wallets are fetched once
// (concurrently, bounded); ends sharing a wallet share its reading.
func (s *Service) Summary(ctx context.Context) UsageSummary {
	now := s.now()
	settings := s.Settings()
	bindings := s.defaultBindings()

	// Fetch each distinct gateway wallet once.
	wallets := map[string]PlatformBinding{}
	for _, b := range bindings {
		if b.Mode == "official" || b.APIKey == "" || b.Endpoint == "" {
			continue
		}
		wallets[walletID(b)] = b
	}
	results := make(map[string]walletResult, len(wallets))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for id, b := range wallets {
		wg.Add(1)
		go func(id string, b PlatformBinding) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			bal := s.fetchBalance(ctx, b.Endpoint, b.APIKey)
			res := walletResult{balance: bal}
			// Expiry lives in the Sub2API /v1/usage payload; only spend the
			// second request when that source answered, unless a custom
			// expiry source was injected (it may know other gateways).
			if bal.OK && (bal.Source == "sub2api_usage" || s.deps.FetchKeyExpiry != nil) {
				res.expiry = s.fetchKeyExpiry(ctx, b.Endpoint, b.APIKey)
			} else {
				res.expiry = KeyExpiry{UnknownReason: "网关未提供 Key 过期数据"}
			}
			mu.Lock()
			results[id] = res
			mu.Unlock()
		}(id, b)
	}

	var local map[string]LocalUsage
	localErr := ""
	if s.deps.LocalUsage != nil {
		m, err := s.deps.LocalUsage(ctx)
		if err != nil {
			localErr = "本地 insights 统计读取失败：" + err.Error()
		} else {
			local = m
		}
	} else {
		localErr = "本地 insights 统计未接线"
	}
	wg.Wait()

	entries := make([]UsageEntry, 0, len(bindings))
	for _, b := range bindings {
		e := UsageEntry{
			PlatformID: b.ID, Name: b.Name, Group: b.Group, Mode: b.Mode,
			Installed: b.Installed, Configured: b.Configured,
			Status: StatusUnknown, ReadAt: now.Unix(),
			KeyID: b.KeyID, KeyLabel: b.KeyLabel, Endpoint: b.Endpoint,
		}
		if b.APIKey != "" {
			e.KeyMask = textutil.MaskKey(b.APIKey)
		}
		switch {
		case b.Mode == "official":
			e.UnknownReason = "官方账号模式，网关余额不适用"
			e.KeyExpiryUnknown = "官方账号模式，无网关 Key 过期数据"
		case b.APIKey == "":
			e.UnknownReason = "未绑定 API Key"
			e.KeyExpiryUnknown = "未绑定 API Key"
		case b.Endpoint == "":
			e.UnknownReason = "未配置网关地址"
			e.KeyExpiryUnknown = "未配置网关地址"
		default:
			res := results[walletID(b)]
			bal := res.balance
			e.BalanceSource = bal.Source
			if bal.ReadAt > 0 {
				e.ReadAt = bal.ReadAt
			}
			if !bal.OK {
				e.BalanceError = bal.Error
				e.UnknownReason = textutil.FirstNonEmpty(bal.Error, "网关未返回余额数据")
			} else {
				e.BalanceUSD = firstFloat(bal.BalanceUSD, bal.QuotaRemainingUSD)
				e.QuotaUsedUSD = bal.QuotaUsedUSD
				e.QuotaRemainingUSD = bal.QuotaRemainingUSD
				e.TodayCostUSD = bal.TodayActualCostUSD
				if bal.TodayInputTokens > 0 || bal.TodayCacheReadTokens > 0 {
					tok := bal.TodayInputTokens + bal.TodayCacheReadTokens
					e.TodayTokens = &tok
				}
				e.Status = balanceStatus(e.BalanceUSD, settings)
				if e.BalanceUSD == nil {
					e.Status = StatusUnknown
					e.UnknownReason = "网关返回了用量但无余额/剩余额度字段"
				}
			}
			if res.expiry.Known {
				e.KeyExpiresAt = res.expiry.ExpiresAt
				e.KeyDaysUntilExpiry = res.expiry.DaysUntilExpiry
				e.KeyExpirySource = res.expiry.Source
			} else {
				e.KeyExpiryUnknown = textutil.FirstNonEmpty(res.expiry.UnknownReason, "网关未提供 Key 过期数据")
			}
		}

		if lu, ok := local[b.ID]; ok && localErr == "" {
			if lu.UnknownReason != "" {
				e.LocalUnknownReason = lu.UnknownReason
			} else {
				det, sess, tot := lu.Detected, lu.SessionCount, lu.TotalTokens
				e.LocalDetected, e.LocalSessionCount, e.LocalTotalTokens = &det, &sess, &tot
				e.LocalTodayTokens = lu.TodayTokens
				e.LocalTodayCostUSD = lu.TodayCostUSD
				e.LocalSource = textutil.FirstNonEmpty(lu.Source, "insights_local_estimate")
			}
		} else {
			e.LocalUnknownReason = textutil.FirstNonEmpty(localErr, "该端无本地会话统计数据源")
		}
		entries = append(entries, e)
	}

	return UsageSummary{GeneratedAt: now.Unix(), Platforms: entries, Totals: totals(entries, bindings)}
}

func totals(entries []UsageEntry, bindings []PlatformBinding) UsageTotals {
	t := UsageTotals{PlatformCount: len(entries)}
	seenWallet := map[string]bool{}
	var balSum, todaySum, localSum float64
	var hasBal, hasToday, hasLocal bool
	for i, e := range entries {
		if e.Status == StatusUnknown {
			t.UnknownCount++
		} else {
			t.KnownCount++
		}
		if e.LocalTodayCostUSD != nil {
			localSum += *e.LocalTodayCostUSD
			hasLocal = true
		}
		if i >= len(bindings) || bindings[i].APIKey == "" || bindings[i].Mode == "official" {
			continue
		}
		id := walletID(bindings[i])
		if seenWallet[id] {
			continue
		}
		seenWallet[id] = true
		if e.BalanceUSD != nil {
			balSum += *e.BalanceUSD
			hasBal = true
			t.DistinctWallets++
		}
		if e.TodayCostUSD != nil {
			todaySum += *e.TodayCostUSD
			hasToday = true
		}
	}
	if hasBal {
		t.BalanceUSD = &balSum
	}
	if hasToday {
		t.TodayCostUSD = &todaySum
	}
	if hasLocal {
		t.LocalTodayCostUSD = &localSum
	}
	return t
}

func firstFloat(vals ...*float64) *float64 {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}

func balanceStatus(balance *float64, st Settings) string {
	if balance == nil {
		return StatusUnknown
	}
	switch {
	case *balance < st.BalanceCriticalUSD:
		return StatusCritical
	case *balance < st.BalanceWarnUSD:
		return StatusLow
	default:
		return StatusOK
	}
}
