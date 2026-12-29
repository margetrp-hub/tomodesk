package localproxy

import (
	"math"
	"sort"
	"strings"
	"time"
)

// resolveModelPlatform maps a requested model name (optionally prefixed with platform/)
// to an official subscription platform and normalized upstream model identifier.
func resolveModelPlatform(rawModel string) (platform, upstreamModel string) {
	m := strings.TrimSpace(rawModel)
	low := strings.ToLower(m)
	for _, prefix := range []string{"claude/", "codex/", "antigravity/", "gemini/"} {
		if strings.HasPrefix(low, prefix) {
			return strings.TrimSuffix(prefix, "/"), strings.TrimSpace(m[len(prefix):])
		}
	}
	switch {
	case strings.Contains(low, "claude") || strings.Contains(low, "sonnet") || strings.Contains(low, "opus") || strings.Contains(low, "haiku"):
		return "claude", m
	case strings.Contains(low, "gemini"):
		return "gemini", m
	case strings.HasPrefix(low, "gpt-") || strings.HasPrefix(low, "o1") || strings.HasPrefix(low, "o3") || strings.HasPrefix(low, "o4") || strings.Contains(low, "codex"):
		return "codex", m
	default:
		return "codex", m
	}
}

func (s *Service) isCoolingDown(accountID string, now time.Time) bool {
	s.cooldownMu.RLock()
	until, ok := s.cooldowns[accountID]
	s.cooldownMu.RUnlock()
	return ok && now.Before(until)
}

func (s *Service) markCooldown(accountID string, dur time.Duration) {
	if strings.TrimSpace(accountID) == "" {
		return
	}
	if dur <= 0 {
		dur = defaultCooldownDuration
	}
	s.cooldownMu.Lock()
	s.cooldowns[accountID] = time.Now().Add(dur)
	s.cooldownMu.Unlock()
}

func (s *Service) clearCooldown(accountID string) {
	s.cooldownMu.Lock()
	delete(s.cooldowns, accountID)
	s.cooldownMu.Unlock()
}

func (s *Service) selectCandidates(platform string) []AccountCandidate {
	if s.deps.ListAccounts == nil {
		return nil
	}
	all := s.deps.ListAccounts(platform)
	if len(all) == 0 && platform == "gemini" {
		// Fall back to Antigravity Google pool if no standalone Gemini CLI account is connected.
		all = s.deps.ListAccounts("antigravity")
	}
	if len(all) == 0 {
		return nil
	}

	s.mu.Lock()
	s.ensureConfigLocked()
	strategy := s.cfg.Strategy
	pinnedID := s.cfg.PinnedID
	s.mu.Unlock()

	now := time.Now()
	healthy := make([]AccountCandidate, 0, len(all))
	fallback := make([]AccountCandidate, 0, len(all))
	for _, a := range all {
		if strings.TrimSpace(a.AccessToken) == "" {
			continue
		}
		if s.isCoolingDown(a.ID, now) || a.QuotaStatus == "expired" || a.QuotaStatus == "rate_limited" {
			fallback = append(fallback, a)
			continue
		}
		healthy = append(healthy, a)
	}
	pool := healthy
	if len(pool) == 0 {
		pool = fallback
	}
	if len(pool) <= 1 {
		return pool
	}

	switch strategy {
	case "round-robin":
		sort.SliceStable(pool, func(i, j int) bool { return pool[i].ID < pool[j].ID })
		offset := int(s.rrCounter.Add(1)-1) % len(pool)
		rotated := make([]AccountCandidate, 0, len(pool))
		rotated = append(rotated, pool[offset:]...)
		rotated = append(rotated, pool[:offset]...)
		return rotated

	case "sticky":
		sort.SliceStable(pool, func(i, j int) bool {
			ai := (pinnedID != "" && pool[i].ID == pinnedID) || (pinnedID == "" && pool[i].Active)
			aj := (pinnedID != "" && pool[j].ID == pinnedID) || (pinnedID == "" && pool[j].Active)
			if ai != aj {
				return ai
			}
			return pool[i].MinRemainingPct > pool[j].MinRemainingPct
		})
		return pool

	default: // "smart-quota": highest remaining 5h/7d quota first, tie-break by Active then ID
		sort.SliceStable(pool, func(i, j int) bool {
			if pool[i].MinRemainingPct != pool[j].MinRemainingPct {
				return pool[i].MinRemainingPct > pool[j].MinRemainingPct
			}
			if pool[i].Active != pool[j].Active {
				return pool[i].Active
			}
			return pool[i].ID < pool[j].ID
		})
		return pool
	}
}

func (s *Service) poolCounts() []PoolPlatformCount {
	platforms := []string{"claude", "codex", "antigravity", "gemini"}
	out := make([]PoolPlatformCount, 0, len(platforms))
	now := time.Now()
	for _, pid := range platforms {
		c := PoolPlatformCount{Platform: pid}
		if s.deps.ListAccounts != nil {
			for _, a := range s.deps.ListAccounts(pid) {
				if strings.TrimSpace(a.AccessToken) == "" {
					continue
				}
				if s.isCoolingDown(a.ID, now) || a.QuotaStatus == "rate_limited" {
					c.Cooling++
				} else if a.QuotaStatus != "expired" {
					c.Ready++
				}
			}
		}
		out = append(out, c)
	}
	return out
}

func (s *Service) recordStats(accountID string, ok, failover bool, ttftMs, promptTok, cachedTok int64) {
	s.statsMu.Lock()
	s.totalRequests++
	if ok {
		s.successRequests++
	}
	if failover {
		s.failovers++
	}
	if ttftMs > 0 {
		s.totalTTFTMs += ttftMs
		s.ttftSamples++
	}
	if promptTok > 0 {
		s.promptTokens += promptTok
	}
	if cachedTok > 0 {
		s.cachedTokens += cachedTok
	}
	if accountID != "" {
		s.perAccountCalls[accountID]++
	}
	s.statsMu.Unlock()
}

func (s *Service) statsSnapshot() StatsSnapshot {
	s.statsMu.RLock()
	defer s.statsMu.RUnlock()
	snap := StatsSnapshot{
		TotalRequests:   s.totalRequests,
		SuccessRequests: s.successRequests,
		Failovers:       s.failovers,
		PromptTokens:    s.promptTokens,
		CachedTokens:    s.cachedTokens,
	}
	if s.ttftSamples > 0 {
		snap.AvgTTFTMs = s.totalTTFTMs / s.ttftSamples
	}
	if s.promptTokens > 0 {
		snap.CacheHitPct = math.Round((float64(s.cachedTokens)/float64(s.promptTokens))*1000) / 10
	}
	if len(s.perAccountCalls) > 0 {
		snap.PerAccountCalls = make(map[string]int64, len(s.perAccountCalls))
		for k, v := range s.perAccountCalls {
			snap.PerAccountCalls[k] = v
		}
	}
	return snap
}
