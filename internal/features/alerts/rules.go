package alerts

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/selfupdate"
)

// RuleCheck reports whether one rule could actually be judged in an
// evaluation, so "no notification" is distinguishable from "no data".
type RuleCheck struct {
	Rule   string `json:"rule"`
	Status string `json:"status"` // ok | unknown | disabled
	Reason string `json:"reason,omitempty"`
}

// EvaluateResult is the POST /api/alerts/evaluate payload body.
type EvaluateResult struct {
	EvaluatedAt int64          `json:"evaluatedAt"`
	Created     []Notification `json:"created"`
	UnreadCount int            `json:"unreadCount"`
	Checks      []RuleCheck    `json:"checks"`
	Summary     UsageSummary   `json:"summary"`
}

// Evaluate runs every rule once against a fresh usage summary and stores any
// new notifications (subject to per-rule+target cooldown dedupe).
//
// Balance/expiry alerts are grouped by wallet/key: when several clients share
// one gateway key, one notification lists all affected ends instead of
// spamming one identical alert per client. The dedupe identity is
// rule + wallet, which also covers the single-client case (rule + that end's
// wallet).
func (s *Service) Evaluate(ctx context.Context) (EvaluateResult, error) {
	summary := s.Summary(ctx)
	settings := s.Settings()
	res := EvaluateResult{EvaluatedAt: s.now().Unix(), Summary: summary, Created: []Notification{}}
	if !settings.Enabled {
		for _, rule := range []string{RuleBalanceLow, RuleKeyExpiring, RuleClientUpdate} {
			res.Checks = append(res.Checks, RuleCheck{Rule: rule, Status: "disabled", Reason: "预警总开关已关闭"})
		}
		res.UnreadCount = s.UnreadCount()
		return res, nil
	}

	var candidates []Notification
	balanceCheck, expiryCheck := RuleCheck{Rule: RuleBalanceLow, Status: "unknown", Reason: "没有任何一端读到网关余额"},
		RuleCheck{Rule: RuleKeyExpiring, Status: "unknown", Reason: "网关未提供任何 Key 过期数据"}

	for _, g := range groupByWallet(summary.Platforms) {
		head := g[0]
		ids := make([]string, 0, len(g))
		names := make([]string, 0, len(g))
		for _, e := range g {
			ids = append(ids, e.PlatformID)
			names = append(names, e.Name)
		}
		wallet := textutil.NormalizeGatewayURL(head.Endpoint) + "|" + textutil.FirstNonEmpty(head.KeyID, head.KeyMask)
		keyLabel := textutil.FirstNonEmpty(head.KeyLabel, head.KeyMask, "默认 Key")

		if head.BalanceUSD != nil {
			balanceCheck = RuleCheck{Rule: RuleBalanceLow, Status: "ok"}
			bal := *head.BalanceUSD
			switch {
			case bal < settings.BalanceCriticalUSD:
				candidates = append(candidates, Notification{
					Rule: RuleBalanceCritical, Severity: SeverityCritical,
					PlatformID: head.PlatformID, PlatformIDs: ids,
					Title:  fmt.Sprintf("余额严重不足：$%.2f", bal),
					Body:   fmt.Sprintf("Key「%s」余额 $%.2f，已低于严重阈值 $%.2f。受影响客户端：%s。请尽快充值。", keyLabel, bal, settings.BalanceCriticalUSD, joinNames(names)),
					Action: "/account", DedupeKey: RuleBalanceCritical + "|" + wallet,
				})
			case bal < settings.BalanceWarnUSD:
				candidates = append(candidates, Notification{
					Rule: RuleBalanceLow, Severity: SeverityWarning,
					PlatformID: head.PlatformID, PlatformIDs: ids,
					Title:  fmt.Sprintf("余额偏低：$%.2f", bal),
					Body:   fmt.Sprintf("Key「%s」余额 $%.2f，已低于警告阈值 $%.2f。受影响客户端：%s。", keyLabel, bal, settings.BalanceWarnUSD, joinNames(names)),
					Action: "/account", DedupeKey: RuleBalanceLow + "|" + wallet,
				})
			}
		}

		if head.KeyDaysUntilExpiry != nil {
			expiryCheck = RuleCheck{Rule: RuleKeyExpiring, Status: "ok"}
			days := *head.KeyDaysUntilExpiry
			switch {
			case days < 0:
				candidates = append(candidates, Notification{
					Rule: RuleKeyExpired, Severity: SeverityCritical,
					PlatformID: head.PlatformID, PlatformIDs: ids,
					Title:  "API Key 已过期",
					Body:   fmt.Sprintf("Key「%s」已过期（%s）。受影响客户端：%s。请更换 Key。", keyLabel, expiryText(head), joinNames(names)),
					Action: "/account", DedupeKey: RuleKeyExpired + "|" + wallet,
				})
			case days <= settings.KeyExpiryCriticalDays:
				candidates = append(candidates, Notification{
					Rule: RuleKeyExpiring, Severity: SeverityCritical,
					PlatformID: head.PlatformID, PlatformIDs: ids,
					Title:  fmt.Sprintf("API Key 即将过期：剩余 %d 天", days),
					Body:   fmt.Sprintf("Key「%s」将于 %s 过期（剩余 %d 天）。受影响客户端：%s。", keyLabel, expiryText(head), days, joinNames(names)),
					Action: "/account", DedupeKey: RuleKeyExpiring + "|critical|" + wallet,
				})
			case days <= settings.KeyExpiryWarnDays:
				candidates = append(candidates, Notification{
					Rule: RuleKeyExpiring, Severity: SeverityWarning,
					PlatformID: head.PlatformID, PlatformIDs: ids,
					Title:  fmt.Sprintf("API Key 将过期：剩余 %d 天", days),
					Body:   fmt.Sprintf("Key「%s」将于 %s 过期（剩余 %d 天）。受影响客户端：%s。", keyLabel, expiryText(head), days, joinNames(names)),
					Action: "/account", DedupeKey: RuleKeyExpiring + "|warning|" + wallet,
				})
			}
		}
	}
	res.Checks = append(res.Checks, balanceCheck, expiryCheck)

	updateCheck := RuleCheck{Rule: RuleClientUpdate, Status: "unknown", Reason: "客户端版本数据源未接线（installer 目录暂无各端版本数据）"}
	if !settings.NotifyClientUpdate {
		updateCheck = RuleCheck{Rule: RuleClientUpdate, Status: "disabled", Reason: "客户端新版提醒已关闭"}
	} else if s.deps.VersionChecks != nil {
		checks, err := s.deps.VersionChecks(ctx)
		switch {
		case err != nil:
			updateCheck.Reason = "版本检查失败：" + err.Error()
		case len(checks) == 0:
			updateCheck.Reason = "版本数据源未返回任何客户端版本"
		default:
			judged := 0
			for _, vc := range checks {
				if !parseableVersion(vc.CurrentVersion) || !parseableVersion(vc.LatestVersion) {
					continue
				}
				judged++
				if selfupdate.CompareSemverSimple(vc.CurrentVersion, vc.LatestVersion) < 0 {
					candidates = append(candidates, Notification{
						Rule: RuleClientUpdate, Severity: SeverityInfo,
						PlatformID: vc.PlatformID, PlatformIDs: []string{vc.PlatformID},
						Title: fmt.Sprintf("%s 有新版本 %s", textutil.FirstNonEmpty(vc.Name, vc.PlatformID), strings.TrimPrefix(vc.LatestVersion, "v")),
						Body: fmt.Sprintf("当前版本 %s，最新版本 %s（来源：%s）。",
							strings.TrimPrefix(vc.CurrentVersion, "v"), strings.TrimPrefix(vc.LatestVersion, "v"),
							textutil.FirstNonEmpty(vc.Source, "版本检查")),
						Action:    textutil.FirstNonEmpty(vc.Action, "/installer"),
						DedupeKey: RuleClientUpdate + "|" + vc.PlatformID + "|" + strings.TrimPrefix(vc.LatestVersion, "v"),
					})
				}
			}
			if judged > 0 {
				updateCheck = RuleCheck{Rule: RuleClientUpdate, Status: "ok"}
			} else {
				updateCheck.Reason = "版本数据为空或无法解析，未作判断"
			}
		}
	}
	res.Checks = append(res.Checks, updateCheck)

	s.mu.Lock()
	added, err := s.addNotificationsLocked(candidates)
	s.mu.Unlock()
	if added != nil {
		res.Created = added
	}
	res.UnreadCount = s.UnreadCount()
	return res, err
}

func expiryText(e UsageEntry) string {
	if strings.TrimSpace(e.KeyExpiresAt) != "" {
		return e.KeyExpiresAt
	}
	return "网关报告日期"
}

// groupByWallet groups entries that share one gateway wallet/key, preserving
// first-seen order. Ends without a key/endpoint or in official mode cannot
// be judged and are excluded.
func groupByWallet(entries []UsageEntry) [][]UsageEntry {
	order := []string{}
	groups := map[string][]UsageEntry{}
	for _, e := range entries {
		if e.Mode == "official" || e.KeyMask == "" || e.Endpoint == "" {
			continue
		}
		id := textutil.NormalizeGatewayURL(e.Endpoint) + "|" + textutil.FirstNonEmpty(e.KeyID, e.KeyMask)
		if _, ok := groups[id]; !ok {
			order = append(order, id)
		}
		groups[id] = append(groups[id], e)
	}
	sort.Strings(order) // deterministic candidate order
	out := make([][]UsageEntry, 0, len(order))
	for _, id := range order {
		out = append(out, groups[id])
	}
	return out
}

// parseableVersion guards CompareSemverSimple, which maps garbage to 0.0.0
// and would otherwise invent "update available" alerts.
func parseableVersion(v string) bool {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	if v == "" {
		return false
	}
	for _, part := range strings.Split(v, ".") {
		if part == "" {
			return false
		}
		if _, err := strconv.Atoi(part); err != nil {
			return false
		}
	}
	return true
}
