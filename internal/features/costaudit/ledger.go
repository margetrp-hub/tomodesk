package costaudit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
)

const (
	maxAuditHistoryItems   = 80
	maxBalanceSnapshots    = 400
)

// BalanceSnapshot records a passive or active balance + upstream cache hit rate point.
type BalanceSnapshot struct {
	Timestamp           int64    `json:"timestamp"`
	KeyID               string   `json:"keyId"`
	KeyLabel            string   `json:"keyLabel,omitempty"`
	SiteHost            string   `json:"siteHost,omitempty"`
	Source              string   `json:"source,omitempty"`
	BalanceUSD          *float64 `json:"balanceUsd,omitempty"`
	QuotaUsedUSD        *float64 `json:"quotaUsedUsd,omitempty"`
	TodayActualCostUSD  *float64 `json:"todayActualCostUsd,omitempty"`
	UpstreamCacheHitPct *float64 `json:"upstreamCacheHitPct,omitempty"`
}

// KeyReconciliationSummary summarizes passive balance delta & latest audit state for one API key.
type KeyReconciliationSummary struct {
	KeyID                string       `json:"keyId"`
	KeyLabel             string       `json:"keyLabel,omitempty"`
	SiteHost             string       `json:"siteHost,omitempty"`
	SnapshotCount        int          `json:"snapshotCount"`
	ObservedDeductedUSD  float64      `json:"observedDeductedUsd"`
	LatestBalanceUSD     *float64     `json:"latestBalanceUsd,omitempty"`
	LatestTodayCostUSD   *float64     `json:"latestTodayCostUsd,omitempty"`
	LatestCacheHitPct    *float64     `json:"latestCacheHitPct,omitempty"`
	FirstSeenAt          int64        `json:"firstSeenAt,omitempty"`
	LastSeenAt           int64        `json:"lastSeenAt,omitempty"`
	LatestAudit          *AuditReport `json:"latestAudit,omitempty"`
}

// Ledger manages concurrency-safe persistence of cost-audit reports & passive balance snapshots.
type Ledger struct {
	mu      sync.Mutex
	baseDir string
}

func NewLedger(baseDir string) *Ledger {
	return &Ledger{baseDir: baseDir}
}

func (l *Ledger) recordsPath() string   { return filepath.Join(l.baseDir, "records.json") }
func (l *Ledger) snapshotsPath() string { return filepath.Join(l.baseDir, "balance_snapshots.json") }

func (l *Ledger) SaveReport(rep AuditReport) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	list := l.loadReportsLocked()
	list = append([]AuditReport{rep}, list...)
	if len(list) > maxAuditHistoryItems {
		list = list[:maxAuditHistoryItems]
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(l.recordsPath(), raw, 0o600)
}

func (l *Ledger) ListReports(keyID string) []AuditReport {
	l.mu.Lock()
	defer l.mu.Unlock()
	all := l.loadReportsLocked()
	if keyID == "" {
		return all
	}
	out := make([]AuditReport, 0)
	for _, r := range all {
		if r.KeyID == keyID {
			out = append(out, r)
		}
	}
	return out
}

func (l *Ledger) RecordSnapshot(snap BalanceSnapshot) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	list := l.loadSnapshotsLocked()
	// Deduplicate rapid identical readings (< 20s apart for same key)
	if n := len(list); n > 0 {
		last := list[n-1]
		if last.KeyID == snap.KeyID && snap.Timestamp-last.Timestamp < 20 &&
			floatPtrEq(last.BalanceUSD, snap.BalanceUSD) &&
			floatPtrEq(last.TodayActualCostUSD, snap.TodayActualCostUSD) {
			return nil
		}
	}
	list = append(list, snap)
	if len(list) > maxBalanceSnapshots {
		list = list[len(list)-maxBalanceSnapshots:]
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(l.snapshotsPath(), raw, 0o600)
}

// SummarizeReconciliation aggregates passive balance snapshots + latest audit per key.
func (l *Ledger) SummarizeReconciliation() []KeyReconciliationSummary {
	l.mu.Lock()
	defer l.mu.Unlock()
	reports := l.loadReportsLocked()
	snaps := l.loadSnapshotsLocked()

	byKey := map[string]*KeyReconciliationSummary{}
	ensure := func(keyID, label, host string) *KeyReconciliationSummary {
		if cur, ok := byKey[keyID]; ok {
			if cur.KeyLabel == "" && label != "" {
				cur.KeyLabel = label
			}
			if cur.SiteHost == "" && host != "" {
				cur.SiteHost = host
			}
			return cur
		}
		cur := &KeyReconciliationSummary{KeyID: keyID, KeyLabel: label, SiteHost: host}
		byKey[keyID] = cur
		return cur
	}

	// Group snapshots by key in chronological order to sum positive observed deductions
	snapGroups := map[string][]BalanceSnapshot{}
	for _, s := range snaps {
		if s.KeyID == "" {
			continue
		}
		snapGroups[s.KeyID] = append(snapGroups[s.KeyID], s)
	}
	for kid, list := range snapGroups {
		sort.Slice(list, func(i, j int) bool { return list[i].Timestamp < list[j].Timestamp })
		last := list[len(list)-1]
		sum := ensure(kid, last.KeyLabel, last.SiteHost)
		sum.SnapshotCount = len(list)
		sum.FirstSeenAt = list[0].Timestamp
		sum.LastSeenAt = last.Timestamp
		sum.LatestBalanceUSD = last.BalanceUSD
		sum.LatestTodayCostUSD = last.TodayActualCostUSD
		sum.LatestCacheHitPct = last.UpstreamCacheHitPct

		var observed float64
		for i := 1; i < len(list); i++ {
			prev := list[i-1]
			cur := list[i]
			if prev.QuotaUsedUSD != nil && cur.QuotaUsedUSD != nil && *cur.QuotaUsedUSD > *prev.QuotaUsedUSD {
				observed += *cur.QuotaUsedUSD - *prev.QuotaUsedUSD
			} else if prev.BalanceUSD != nil && cur.BalanceUSD != nil && *prev.BalanceUSD > *cur.BalanceUSD {
				observed += *prev.BalanceUSD - *cur.BalanceUSD
			} else if prev.TodayActualCostUSD != nil && cur.TodayActualCostUSD != nil && *cur.TodayActualCostUSD > *prev.TodayActualCostUSD {
				observed += *cur.TodayActualCostUSD - *prev.TodayActualCostUSD
			}
		}
		sum.ObservedDeductedUSD = round6(observed)
	}

	for i := range reports {
		r := reports[i]
		if r.KeyID == "" {
			continue
		}
		sum := ensure(r.KeyID, r.KeyLabel, r.SiteHost)
		if sum.LatestAudit == nil {
			cp := r
			sum.LatestAudit = &cp
		}
		if sum.LatestCacheHitPct == nil && r.CacheTested {
			pct := r.CacheHitRatePct
			sum.LatestCacheHitPct = &pct
		}
	}

	out := make([]KeyReconciliationSummary, 0, len(byKey))
	for _, v := range byKey {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		ti := out[i].LastSeenAt
		if out[i].LatestAudit != nil && out[i].LatestAudit.AuditedAt > ti {
			ti = out[i].LatestAudit.AuditedAt
		}
		tj := out[j].LastSeenAt
		if out[j].LatestAudit != nil && out[j].LatestAudit.AuditedAt > tj {
			tj = out[j].LatestAudit.AuditedAt
		}
		return ti > tj
	})
	return out
}

func (l *Ledger) loadReportsLocked() []AuditReport {
	raw, err := os.ReadFile(l.recordsPath())
	if err != nil || len(raw) == 0 {
		return []AuditReport{}
	}
	var list []AuditReport
	if json.Unmarshal(raw, &list) != nil {
		return []AuditReport{}
	}
	return list
}

func (l *Ledger) loadSnapshotsLocked() []BalanceSnapshot {
	raw, err := os.ReadFile(l.snapshotsPath())
	if err != nil || len(raw) == 0 {
		return []BalanceSnapshot{}
	}
	var list []BalanceSnapshot
	if json.Unmarshal(raw, &list) != nil {
		return []BalanceSnapshot{}
	}
	return list
}

func floatPtrEq(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	d := *a - *b
	return d > -1e-7 && d < 1e-7
}
