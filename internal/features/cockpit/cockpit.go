package cockpit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/billing"
	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/addons"
	"github.com/margetrp-hub/tomodesk/internal/features/memory"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
)

const (
	MaxCockpitSnapshots     = 20
	maxSnapshotUndoStash    = 10
	cockpitEmbeddedSkillRel = "assets/addons/skills/ohlao-gateway/SKILL.md"
	trayAlertInterval       = 5 * time.Minute
	trayCostSpikeThreshold  = 5.0
	defaultHotkeyCombo      = "Ctrl+Shift+O"
)

var (
	tomlReasoningEffortRe = regexp.MustCompile(`^(\s*)model_reasoning_effort\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)
	tomlServiceTierRe     = regexp.MustCompile(`^(\s*)service_tier\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)

	CockpitSnapMu    sync.Mutex
	SnapshotUndoTTL  = 45 * time.Second
	cockpitUndoSeq   uint64
	CockpitUndoStash []cockpitDeletedSnapshotStash

	HotkeyPrefMu       sync.Mutex
	HotkeyApplyBackend = func(enable bool) (bool, bool, string) {
		if deps.ApplyGlobalHotkey != nil {
			return deps.ApplyGlobalHotkey(enable)
		}
		return false, false, ""
	}
	HotkeyStatBackend = func() (bool, bool) {
		if deps.HotkeyStatus != nil {
			return deps.HotkeyStatus()
		}
		return false, false
	}
	HotkeyStopBackend = func() {
		if deps.StopGlobalHotkey != nil {
			deps.StopGlobalHotkey()
		}
	}
	HotkeyLastNote string

	trayAlertOnce  sync.Once
	trayAlertMu    sync.Mutex
	trayAlertState TrayAlertTracker
	TrayNotifyFunc = func(title, info string) {
		if deps.NotifyTrayBalloon != nil {
			deps.NotifyTrayBalloon(title, info)
		}
	}
	highRateKwSlice = []string{"ultrafast", "ultra", "promax", "0.19", "0.15", "0.12", "fast", "极速", "冲刺", "1.0x", "1x", "高倍"}
	budgetKwSlice   = []string{"0.06", "budget", "省流", "日常", "经济", "lite", "特惠"}
)

// ---------- 1. 多分组 KEY 实时额度 · 缓存率 · 今日实付并发矩阵 ----------

type CockpitKeyMatrixItem struct {
	ID             string          `json:"id"`
	Label          string          `json:"label"`
	Mask           string          `json:"mask"`
	Current        bool            `json:"current"`
	IsHighRate     bool            `json:"isHighRate"`
	TierBadge      string          `json:"tierBadge"`
	RateHint       string          `json:"rateHint"`
	BoundPlatforms []string        `json:"boundPlatforms"`
	Billing        billing.Summary `json:"billing"`
}

type CockpitKeySummary struct {
	TotalKeys       int     `json:"totalKeys"`
	ActiveKeys      int     `json:"activeKeys"`
	LowKeys         int     `json:"lowKeys"`
	ExhaustedKeys   int     `json:"exhaustedKeys"`
	TotalTodayCost  float64 `json:"totalTodayCost"`
	AvgCacheHitRate float64 `json:"avgCacheHitRate"`
	HasCacheStat    bool    `json:"hasCacheStat"`
}

func classifyKeyRateTier(label, planName string) (isHigh bool, badge, hint string) {
	combined := strings.ToLower(strings.TrimSpace(label + " " + planName))
	for _, kw := range highRateKwSlice {
		if strings.Contains(combined, kw) {
			return true, "⚡ 极速高倍", "高倍率/极速分组（切换前建议确认计费倍率）"
		}
	}
	for _, kw := range budgetKwSlice {
		if strings.Contains(combined, kw) {
			return false, "🌱 省流经济", "低倍率日常省流分组"
		}
	}
	return false, "🛡️ 主力均衡", "标准主力分组"
}

func CollectCockpitKeyMatrix(skipBilling bool) ([]CockpitKeyMatrixItem, CockpitKeySummary, string, string) {
	ep := host.ActiveEndpoint()
	s := host.SettingsSnapshot()
	keys := s.Keys
	curID := strings.TrimSpace(s.CurrentID)
	legacyKey := strings.TrimSpace(s.Key)

	if len(keys) == 0 && legacyKey != "" {
		keys = []coresettings.KeyEntry{{ID: "legacy", Key: legacyKey, Label: "默认主力 KEY"}}
		curID = "legacy"
	}
	if curID == "" && len(keys) > 0 {
		curID = keys[0].ID
	}

	// 计算每个 KEY 当前实际生效绑定的客户端名称
	boundByKey := map[string][]string{}
	for _, meta := range platforms.PlatformRegistry {
		entry, ok := platforms.ResolvePlatformKeyEntry(meta.ID)
		if !ok || entry.ID == "" {
			continue
		}
		if platforms.DetectPlatformInstalled(meta.ID) {
			boundByKey[entry.ID] = append(boundByKey[entry.ID], meta.Name)
		}
	}

	items := make([]CockpitKeyMatrixItem, len(keys))
	if !skipBilling && len(keys) > 0 {
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for i, k := range keys {
			wg.Add(1)
			go func(idx int, ke coresettings.KeyEntry) {
				defer wg.Done()
				sem <- struct{}{}
				b := billing.FetchKeyBilling(ep, ke.Key)
				<-sem
				isHigh, badge, hint := classifyKeyRateTier(ke.Label, b.PlanName)
				bound := boundByKey[ke.ID]
				if bound == nil {
					bound = []string{}
				}
				items[idx] = CockpitKeyMatrixItem{
					ID:             ke.ID,
					Label:          textutil.FirstNonEmpty(ke.Label, "未命名 KEY"),
					Mask:           textutil.MaskKey(ke.Key),
					Current:        ke.ID == curID,
					IsHighRate:     isHigh,
					TierBadge:      badge,
					RateHint:       hint,
					BoundPlatforms: bound,
					Billing:        b,
				}
			}(i, k)
		}
		wg.Wait()
	} else {
		for i, ke := range keys {
			isHigh, badge, hint := classifyKeyRateTier(ke.Label, "")
			bound := boundByKey[ke.ID]
			if bound == nil {
				bound = []string{}
			}
			items[i] = CockpitKeyMatrixItem{
				ID:             ke.ID,
				Label:          textutil.FirstNonEmpty(ke.Label, "未命名 KEY"),
				Mask:           textutil.MaskKey(ke.Key),
				Current:        ke.ID == curID,
				IsHighRate:     isHigh,
				TierBadge:      badge,
				RateHint:       hint,
				BoundPlatforms: bound,
				Billing:        billing.Summary{Empty: skipBilling},
			}
		}
	}

	var sum CockpitKeySummary
	sum.TotalKeys = len(items)
	var cacheSum float64
	var cacheCnt int
	for _, it := range items {
		b := it.Billing
		if b.OK {
			switch strings.ToLower(b.Status) {
			case "exhausted":
				sum.ExhaustedKeys++
			case "low":
				sum.LowKeys++
			default:
				if b.NeedsTopup {
					sum.ExhaustedKeys++
				} else {
					sum.ActiveKeys++
				}
			}
			sum.TotalTodayCost += b.TodayCost
			if b.HasCacheStat {
				cacheSum += b.CacheHitRate
				cacheCnt++
			}
		}
	}
	if cacheCnt > 0 {
		sum.AvgCacheHitRate = cacheSum / float64(cacheCnt)
		sum.HasCacheStat = true
	}
	return items, sum, ep, curID
}

// ---------- 2. CCS 级 8 端配置「时光机快照」备份与 1 秒无损回滚 ----------

type cockpitSnapshotTarget struct {
	Slot        string
	Client      string
	DisplayFile string
	ResolvePath func() string
}

type cockpitSnapshotFileEntry struct {
	Slot        string `json:"slot"`
	Client      string `json:"client"`
	DisplayFile string `json:"displayFile"`
	StoredRel   string `json:"storedRel"`
	Size        int64  `json:"size"`
}

type cockpitSnapshotManifest struct {
	ID          string                     `json:"id"`
	Note        string                     `json:"note"`
	CreatedAt   string                     `json:"createdAt"`
	UnixMs      int64                      `json:"unixMs"`
	Files       []cockpitSnapshotFileEntry `json:"files"`
	AbsentSlots []string                   `json:"absentSlots,omitempty"`
}

type CockpitSnapshotView struct {
	ID         string   `json:"id"`
	Note       string   `json:"note"`
	Label      string   `json:"label"`
	CreatedAt  string   `json:"createdAt"`
	UnixMs     int64    `json:"unixMs"`
	FileCount  int      `json:"fileCount"`
	TotalBytes int64    `json:"totalBytes"`
	Files      []string `json:"files"`
	Clients    []string `json:"clients"`
}

func cockpitSnapshotTargets() []cockpitSnapshotTarget {
	return []cockpitSnapshotTarget{
		{
			Slot:        "claude_settings",
			Client:      "Claude Code",
			DisplayFile: "~/.claude/settings.json",
			ResolvePath: clientpaths.ClaudeSettingsPath,
		},
		{
			Slot:        "codex_config",
			Client:      "Codex",
			DisplayFile: "$CODEX_HOME/config.toml",
			ResolvePath: func() string { return filepath.Join(clientpaths.CodexHomeDir(), "config.toml") },
		},
		{
			Slot:        "opencode_config",
			Client:      "OpenCode",
			DisplayFile: "~/.config/opencode/opencode.json",
			ResolvePath: clientpaths.OpenCodeConfigPath,
		},
		{
			Slot:        "gemini_env",
			Client:      "Gemini CLI",
			DisplayFile: "~/.gemini/.env",
			ResolvePath: func() string { return filepath.Join(clientpaths.GeminiDir(), ".env") },
		},
		{
			Slot:        "gemini_settings",
			Client:      "Gemini CLI",
			DisplayFile: "~/.gemini/settings.json",
			ResolvePath: func() string { return filepath.Join(clientpaths.GeminiDir(), "settings.json") },
		},
		{
			Slot:        "pi_models",
			Client:      "Pi",
			DisplayFile: "~/.pi/agent/models.json",
			ResolvePath: func() string { return filepath.Join(clientpaths.PiAgentDir(), "models.json") },
		},
		{
			Slot:        "magpie_providers",
			Client:      "Magpie",
			DisplayFile: "~/.config/magpie/providers.json",
			ResolvePath: clientpaths.MagpieProvidersPath,
		},
		{
			Slot:        "antigravity_gw",
			Client:      "Antigravity",
			DisplayFile: "antigravity/ag-gateway.txt",
			ResolvePath: func() string { return platforms.PlatformConfigPrimaryPath("antigravity") },
		},
		{
			Slot:        "cursor_mcp",
			Client:      "Cursor",
			DisplayFile: "~/.cursor/mcp.json",
			ResolvePath: func() string { return filepath.Join(host.HomeDir(), ".cursor", "mcp.json") },
		},
		{
			Slot:        "ohlao_ui_prefs",
			Client:      "OHLAO 助手",
			DisplayFile: "AGHub/ui-prefs.json",
			ResolvePath: func() string { return filepath.Join(host.AppDataDir(), host.AppName(), "ui-prefs.json") },
		},
		{
			Slot:        "qwen_settings",
			Client:      "Qwen Code",
			DisplayFile: "~/.qwen/settings.json",
			ResolvePath: clientpaths.QwenSettingsPath,
		},
		{
			Slot:        "openclaw_config",
			Client:      "OpenClaw",
			DisplayFile: "~/.openclaw/openclaw.json",
			ResolvePath: clientpaths.OpenClawConfigPath,
		},
		{
			Slot:        "codebuddy_models",
			Client:      "CodeBuddy CLI",
			DisplayFile: "~/.codebuddy/models.json",
			ResolvePath: clientpaths.CodeBuddyModelsPath,
		},
		{
			Slot:        "kimi_config",
			Client:      "Kimi Code",
			DisplayFile: "~/.kimi/config.toml",
			ResolvePath: clientpaths.KimiConfigPath,
		},
		{
			Slot:        "droid_settings",
			Client:      "Factory Droid",
			DisplayFile: "~/.factory/settings.json",
			ResolvePath: clientpaths.DroidSettingsPath,
		},
		{
			Slot:        "zed_settings",
			Client:      "Zed",
			DisplayFile: "zed/settings.json",
			ResolvePath: clientpaths.ZedSettingsPath,
		},
		{
			Slot:        "roo_code_profile",
			Client:      "Roo Code / Cline",
			DisplayFile: "roo-code/ohlao-profile.json",
			ResolvePath: clientpaths.RooCodeProfilePath,
		},
		{
			Slot:        "nisoo_provider",
			Client:      "Nisoo",
			DisplayFile: "nisoo/ohlao-provider.json",
			ResolvePath: clientpaths.NisooProviderConfigPath,
		},
		{
			Slot:        "chatbox_config",
			Client:      "Chatbox",
			DisplayFile: "chatbox/config.json",
			ResolvePath: clientpaths.ChatboxConfigPath,
		},
		{
			Slot:        "aider_config",
			Client:      "Aider",
			DisplayFile: "~/.aider.conf.yml",
			ResolvePath: clientpaths.AiderConfigPath,
		},
		{
			Slot:        "aghub_settings",
			Client:      cockpitBrandTitle(),
			DisplayFile: "%APPDATA%/" + cockpitAppDirName() + "/settings.json",
			ResolvePath: func() string { return filepath.Join(host.AppDataDir(), host.AppName(), "settings.json") },
		},
	}
}

func cockpitBrandTitle() string {
	if host != nil && host.WindowTitle != nil && strings.TrimSpace(host.WindowTitle()) != "" {
		return strings.TrimSpace(host.WindowTitle())
	}
	return "TomoDesk"
}

func cockpitAppDirName() string {
	if host != nil && host.AppName != nil && strings.TrimSpace(host.AppName()) != "" {
		return strings.TrimSpace(host.AppName())
	}
	return "TomoDesk"
}

func cockpitSnapshotsRootDir() string {
	return filepath.Join(host.AppDataDir(), host.AppName(), "snapshots")
}

func sanitizeSnapshotSlug(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastDash := false
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 28 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "snap"
	}
	return slug
}

func writeSecureSnapshotFile(p string, data []byte) error {
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d", p, time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func resolveSnapshotDirSafe(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 128 || id == "." || id == ".." || strings.ContainsAny(id, `/\:`) || strings.Contains(id, "..") {
		return "", fmt.Errorf("无效的快照 ID")
	}
	root := filepath.Clean(cockpitSnapshotsRootDir())
	full := filepath.Join(root, id)
	if filepath.Dir(full) != root {
		return "", fmt.Errorf("快照路径越界")
	}
	return full, nil
}

func manifestToSnapshotView(m cockpitSnapshotManifest) CockpitSnapshotView {
	files := make([]string, 0, len(m.Files))
	clientSeen := map[string]bool{}
	clients := make([]string, 0, len(m.Files))
	var totalBytes int64
	for _, f := range m.Files {
		files = append(files, f.DisplayFile)
		totalBytes += f.Size
		if f.Client != "" && !clientSeen[f.Client] {
			clientSeen[f.Client] = true
			clients = append(clients, f.Client)
		}
	}
	note := textutil.FirstNonEmpty(m.Note, "配置快照")
	return CockpitSnapshotView{
		ID:         m.ID,
		Note:       note,
		Label:      note,
		CreatedAt:  m.CreatedAt,
		UnixMs:     m.UnixMs,
		FileCount:  len(files),
		TotalBytes: totalBytes,
		Files:      files,
		Clients:    clients,
	}
}

func listCockpitSnapshotsLocked() []CockpitSnapshotView {
	root := cockpitSnapshotsRootDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		return []CockpitSnapshotView{}
	}
	views := make([]CockpitSnapshotView, 0, len(entries))
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		mPath := filepath.Join(root, ent.Name(), "manifest.json")
		raw, err := os.ReadFile(mPath)
		if err != nil {
			continue
		}
		var m cockpitSnapshotManifest
		if err := json.Unmarshal(raw, &m); err != nil || m.ID == "" {
			continue
		}
		m.ID = ent.Name()
		views = append(views, manifestToSnapshotView(m))
	}
	sort.Slice(views, func(i, j int) bool {
		if views[i].UnixMs != views[j].UnixMs {
			return views[i].UnixMs > views[j].UnixMs
		}
		return views[i].ID > views[j].ID
	})
	return views
}

func ListCockpitSnapshots() []CockpitSnapshotView {
	CockpitSnapMu.Lock()
	defer CockpitSnapMu.Unlock()
	return listCockpitSnapshotsLocked()
}

func CreateCockpitSnapshot(note string) (CockpitSnapshotView, []CockpitSnapshotView, error) {
	CockpitSnapMu.Lock()
	defer CockpitSnapMu.Unlock()

	note = strings.TrimSpace(note)
	if len([]rune(note)) > 80 {
		r := []rune(note)
		note = string(r[:80])
	}
	if note == "" {
		note = "手动配置快照"
	}

	root := cockpitSnapshotsRootDir()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return CockpitSnapshotView{}, nil, fmt.Errorf("创建快照根目录失败: %w", err)
	}

	now := time.Now()
	ts := now.Format("20060102-150405")
	slug := sanitizeSnapshotSlug(note)
	id := fmt.Sprintf("%s-%s", ts, slug)
	snapDir := filepath.Join(root, id)
	for seq := 2; fsutil.Exists(snapDir); seq++ {
		id = fmt.Sprintf("%s-%02d-%s", ts, seq, slug)
		snapDir = filepath.Join(root, id)
	}

	filesDir := filepath.Join(snapDir, "files")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		return CockpitSnapshotView{}, nil, fmt.Errorf("创建快照目录失败: %w", err)
	}

	targets := cockpitSnapshotTargets()
	recorded := make([]cockpitSnapshotFileEntry, 0, len(targets))
	absentSlots := make([]string, 0, len(targets))
	for _, tgt := range targets {
		srcPath := strings.TrimSpace(tgt.ResolvePath())
		if srcPath == "" {
			continue
		}
		fi, err := os.Stat(srcPath)
		if err != nil || fi.IsDir() {
			if os.IsNotExist(err) {
				absentSlots = append(absentSlots, tgt.Slot)
			}
			continue
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			continue
		}
		storedName := tgt.Slot + ".bak"
		dstPath := filepath.Join(filesDir, storedName)
		if err := writeSecureSnapshotFile(dstPath, data); err != nil {
			_ = addons.RemoveTargetSafe(snapDir)
			return CockpitSnapshotView{}, nil, fmt.Errorf("写入快照文件失败 (%s): %w", tgt.DisplayFile, err)
		}
		recorded = append(recorded, cockpitSnapshotFileEntry{
			Slot:        tgt.Slot,
			Client:      tgt.Client,
			DisplayFile: tgt.DisplayFile,
			StoredRel:   "files/" + storedName,
			Size:        int64(len(data)),
		})
	}

	// 确保单调递增毫秒时间戳，方便同秒内连续创建的快照稳定按最新排序
	unixMs := now.UnixMilli()
	existing := listCockpitSnapshotsLocked()
	if len(existing) > 0 && unixMs <= existing[0].UnixMs {
		unixMs = existing[0].UnixMs + 1
	}

	manifest := cockpitSnapshotManifest{
		ID:          id,
		Note:        note,
		CreatedAt:   now.Format(time.RFC3339),
		UnixMs:      unixMs,
		Files:       recorded,
		AbsentSlots: absentSlots,
	}
	mBytes, err := fsutil.MarshalJSONPrettyNoEscape(manifest)
	if err != nil {
		_ = addons.RemoveTargetSafe(snapDir)
		return CockpitSnapshotView{}, nil, err
	}
	if err := writeSecureSnapshotFile(filepath.Join(snapDir, "manifest.json"), mBytes); err != nil {
		_ = addons.RemoveTargetSafe(snapDir)
		return CockpitSnapshotView{}, nil, err
	}

	all := listCockpitSnapshotsLocked()
	if len(all) > MaxCockpitSnapshots {
		for _, old := range all[MaxCockpitSnapshots:] {
			if oldDir, err := resolveSnapshotDirSafe(old.ID); err == nil {
				_ = addons.RemoveTargetSafe(oldDir)
			}
		}
		all = all[:MaxCockpitSnapshots]
	}

	return manifestToSnapshotView(manifest), all, nil
}

func restoreCockpitSnapshot(id string) ([]string, []string, []CockpitSnapshotView, error) {
	CockpitSnapMu.Lock()
	defer CockpitSnapMu.Unlock()

	snapDir, err := resolveSnapshotDirSafe(id)
	if err != nil {
		return nil, nil, nil, err
	}
	mRaw, err := os.ReadFile(filepath.Join(snapDir, "manifest.json"))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("快照不存在或已损坏")
	}
	var manifest cockpitSnapshotManifest
	if err := json.Unmarshal(mRaw, &manifest); err != nil {
		return nil, nil, nil, fmt.Errorf("解析快照清单失败")
	}

	slotMap := map[string]cockpitSnapshotTarget{}
	for _, t := range cockpitSnapshotTargets() {
		slotMap[t.Slot] = t
	}

	restored := make([]string, 0, len(manifest.Files))
	errs := make([]string, 0)
	reloadedSettings := false

	for _, entry := range manifest.Files {
		tgt, ok := slotMap[entry.Slot]
		if !ok {
			continue
		}
		relClean := filepath.FromSlash(strings.TrimPrefix(entry.StoredRel, "/"))
		if strings.Contains(relClean, "..") {
			continue
		}
		backupFile := filepath.Join(snapDir, relClean)
		data, err := os.ReadFile(backupFile)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: 读取备份失败", tgt.DisplayFile))
			continue
		}
		dstPath := strings.TrimSpace(tgt.ResolvePath())
		if dstPath == "" {
			continue
		}
		if err := fsutil.AtomicWriteFile(dstPath, data, 0o600); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", tgt.DisplayFile, err))
			continue
		}
		restored = append(restored, tgt.DisplayFile)
		if entry.Slot == "aghub_settings" {
			reloadedSettings = true
		}
	}

	for _, absent := range manifest.AbsentSlots {
		if absent != "aghub_settings" {
			continue
		}
		if tgt, ok := slotMap["aghub_settings"]; ok {
			p := strings.TrimSpace(tgt.ResolvePath())
			if p != "" && fsutil.Exists(p) {
				_ = os.Remove(p)
				reloadedSettings = true
			}
		}
	}

	if reloadedSettings {
		ReloadSettingsSafeFromDisk()
	}
	return restored, errs, listCockpitSnapshotsLocked(), nil
}

func applyConfigDefaultsIsolated(dst *coresettings.Settings, raw []byte) {
	if deps.ApplyConfigDefaultsWithOfficialMerge != nil {
		deps.ApplyConfigDefaultsWithOfficialMerge(dst, raw, true, true)
	}
}

// reloadSettingsSafeFromDisk 先在全新零值 settings 实例上完成反序列化与解密（彻底消除快照后新增 Map 键残留），
// 再在 setMu 互斥锁保护下原子替换全局 cfg，避免与并发读写产生 Data Race 或与 loadSettings 内置锁重入死锁。
func ReloadSettingsSafeFromDisk() {
	var next coresettings.Settings
	if b, err := os.ReadFile(filepath.Join(host.AppDataDir(), host.AppName(), "settings.json")); err == nil {
		_ = json.Unmarshal(b, &next)
		var wrap struct {
			KeysEnc string                  `json:"keysEnc"`
			Keys    []coresettings.KeyEntry `json:"keys"`
		}
		if json.Unmarshal(b, &wrap) == nil {
			if wrap.KeysEnc != "" {
				if plain, err := host.Unprotect(wrap.KeysEnc); err == nil {
					var decKeys []coresettings.KeyEntry
					if json.Unmarshal(plain, &decKeys) == nil {
						next.Keys = decKeys
					}
				}
			} else if len(wrap.Keys) > 0 {
				next.Keys = wrap.Keys
			}
		}
	}
	var hasExternalEndpoints, hasExternalRegisters bool
	if b, err := os.ReadFile(filepath.Join(host.ExeDir(), "agconfig.json")); err == nil {
		var ext struct {
			Endpoints    []string `json:"endpoints"`
			RegisterURLs []string `json:"registerUrls"`
		}
		if json.Unmarshal(b, &ext) == nil {
			hasExternalEndpoints = len(ext.Endpoints) > 0
			hasExternalRegisters = len(ext.RegisterURLs) > 0
		}
		if deps.ApplyConfigDefaultsWithOfficialMerge != nil {
			deps.ApplyConfigDefaultsWithOfficialMerge(&next, b, false, false)
		}
	}
	if deps.ApplyConfigDefaultsWithOfficialMerge != nil {
		deps.ApplyConfigDefaultsWithOfficialMerge(&next, host.DefaultConfigJSON(), !hasExternalEndpoints, !hasExternalRegisters)
	}
	if next.Endpoint == "" {
		next.Endpoint = host.DefaultEndpoint()
	}
	next.Endpoint = textutil.NormalizeGatewayURL(next.Endpoint)
	next.BestEndpoint = textutil.NormalizeGatewayURL(next.BestEndpoint)
	next.PinnedEndpoint = textutil.NormalizeGatewayURL(next.PinnedEndpoint)
	for i, ep := range next.Endpoints {
		next.Endpoints[i] = textutil.NormalizeGatewayURL(ep)
	}
	if next.Key != "" && len(next.Keys) == 0 {
		next.Keys = []coresettings.KeyEntry{{ID: "k1", Key: next.Key}}
		next.CurrentID = "k1"
		next.Key = ""
	}
	if next.CurrentID == "" && len(next.Keys) > 0 {
		next.CurrentID = next.Keys[0].ID
	}
	if next.RegisterURL == "" {
		next.RegisterURL = host.DefaultRegisterURL()
	}

	host.UpdateSettings(func(c *coresettings.Settings) {
		*c = next
	})

	if deps.InvalidateInsightsBillingCache != nil {
		deps.InvalidateInsightsBillingCache()
	}

	trayAlertMu.Lock()
	trayAlertState = TrayAlertTracker{}
	trayAlertMu.Unlock()
}

type cockpitDeletedSnapshotStash struct {
	UndoID        string
	SnapshotID    string
	ManifestBytes []byte
	View          CockpitSnapshotView
	StoredFiles   map[string][]byte
	ExpiresAt     time.Time
}

func pruneExpiredSnapshotUndoLocked(now time.Time) {
	if len(CockpitUndoStash) == 0 {
		return
	}
	kept := CockpitUndoStash[:0]
	for _, item := range CockpitUndoStash {
		if now.Before(item.ExpiresAt) {
			kept = append(kept, item)
		}
	}
	CockpitUndoStash = kept
}

func DeleteCockpitSnapshotWithUndo(id string) (string, CockpitSnapshotView, []CockpitSnapshotView, error) {
	CockpitSnapMu.Lock()
	defer CockpitSnapMu.Unlock()

	now := time.Now()
	pruneExpiredSnapshotUndoLocked(now)

	snapDir, err := resolveSnapshotDirSafe(id)
	if err != nil {
		return "", CockpitSnapshotView{}, nil, err
	}
	if !fsutil.Exists(snapDir) {
		return "", CockpitSnapshotView{}, nil, fmt.Errorf("快照不存在")
	}

	var undoID string
	var delView CockpitSnapshotView
	if mRaw, merr := os.ReadFile(filepath.Join(snapDir, "manifest.json")); merr == nil {
		var manifest cockpitSnapshotManifest
		if json.Unmarshal(mRaw, &manifest) == nil {
			manifest.ID = strings.TrimSpace(id)
			delView = manifestToSnapshotView(manifest)
			stored := make(map[string][]byte, len(manifest.Files))
			allReadOK := true
			for _, f := range manifest.Files {
				relClean := filepath.FromSlash(strings.TrimPrefix(f.StoredRel, "/"))
				if strings.Contains(relClean, "..") {
					continue
				}
				b, rerr := os.ReadFile(filepath.Join(snapDir, relClean))
				if rerr != nil {
					allReadOK = false
					break
				}
				stored[f.StoredRel] = b
			}
			if allReadOK {
				cockpitUndoSeq++
				undoID = fmt.Sprintf("undo-%d-%d", now.UnixMilli(), cockpitUndoSeq)
				stash := cockpitDeletedSnapshotStash{
					UndoID:        undoID,
					SnapshotID:    manifest.ID,
					ManifestBytes: mRaw,
					View:          delView,
					StoredFiles:   stored,
					ExpiresAt:     now.Add(SnapshotUndoTTL),
				}
				CockpitUndoStash = append([]cockpitDeletedSnapshotStash{stash}, CockpitUndoStash...)
				if len(CockpitUndoStash) > maxSnapshotUndoStash {
					CockpitUndoStash = CockpitUndoStash[:maxSnapshotUndoStash]
				}
			}
		}
	}

	if err := addons.RemoveTargetSafe(snapDir); err != nil {
		return "", CockpitSnapshotView{}, nil, fmt.Errorf("删除快照失败: %w", err)
	}
	return undoID, delView, listCockpitSnapshotsLocked(), nil
}

func deleteCockpitSnapshot(id string) ([]CockpitSnapshotView, error) {
	_, _, list, err := DeleteCockpitSnapshotWithUndo(id)
	return list, err
}

func undoCockpitSnapshotDelete(undoID string) (CockpitSnapshotView, []CockpitSnapshotView, error) {
	CockpitSnapMu.Lock()
	defer CockpitSnapMu.Unlock()

	now := time.Now()
	pruneExpiredSnapshotUndoLocked(now)

	undoID = strings.TrimSpace(undoID)
	idx := -1
	if undoID == "" && len(CockpitUndoStash) > 0 {
		idx = 0
	} else {
		for i, item := range CockpitUndoStash {
			if item.UndoID == undoID || item.SnapshotID == undoID {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		return CockpitSnapshotView{}, nil, fmt.Errorf("撤销记录不存在或已超过有效期")
	}

	stash := CockpitUndoStash[idx]
	targetID := stash.SnapshotID
	snapDir, err := resolveSnapshotDirSafe(targetID)
	if err != nil {
		return CockpitSnapshotView{}, nil, err
	}
	for seq := 2; fsutil.Exists(snapDir); seq++ {
		targetID = fmt.Sprintf("%s-r%d", stash.SnapshotID, seq)
		snapDir, err = resolveSnapshotDirSafe(targetID)
		if err != nil {
			return CockpitSnapshotView{}, nil, err
		}
	}

	if err := os.MkdirAll(filepath.Join(snapDir, "files"), 0o700); err != nil {
		return CockpitSnapshotView{}, nil, fmt.Errorf("重建快照目录失败: %w", err)
	}
	for rel, raw := range stash.StoredFiles {
		relClean := filepath.FromSlash(strings.TrimPrefix(rel, "/"))
		if strings.Contains(relClean, "..") {
			continue
		}
		if err := writeSecureSnapshotFile(filepath.Join(snapDir, relClean), raw); err != nil {
			_ = addons.RemoveTargetSafe(snapDir)
			return CockpitSnapshotView{}, nil, fmt.Errorf("恢复快照备份文件失败: %w", err)
		}
	}

	var manifest cockpitSnapshotManifest
	_ = json.Unmarshal(stash.ManifestBytes, &manifest)
	manifest.ID = targetID
	mBytes, err := fsutil.MarshalJSONPrettyNoEscape(manifest)
	if err != nil {
		mBytes = stash.ManifestBytes
	}
	if err := writeSecureSnapshotFile(filepath.Join(snapDir, "manifest.json"), mBytes); err != nil {
		_ = addons.RemoveTargetSafe(snapDir)
		return CockpitSnapshotView{}, nil, fmt.Errorf("恢复快照清单失败: %w", err)
	}

	CockpitUndoStash = append(CockpitUndoStash[:idx], CockpitUndoStash[idx+1:]...)
	return manifestToSnapshotView(manifest), listCockpitSnapshotsLocked(), nil
}

// ---------- 3. 跨端 MCP · 全局规则 · 官方 ohlao-gateway Skill 全景扫描与一键分发 ----------

type CockpitClientMatrixItem struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Installed      bool     `json:"installed"`
	MCPCount       int      `json:"mcpCount"`
	MCPServers     []string `json:"mcpServers"`
	RulesExists    bool     `json:"rulesExists"`
	RulesFile      string   `json:"rulesFile"`
	RulesLines     int      `json:"rulesLines"`
	SkillInstalled bool     `json:"skillInstalled"`
	SkillFile      string   `json:"skillFile"`
}

func stripJSONCommentsAndTrailingCommas(src []byte) []byte {
	var out bytes.Buffer
	inStr := false
	escaped := false
	n := len(src)
	for i := 0; i < n; i++ {
		c := src[i]
		if inStr {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			if i < n {
				out.WriteByte('\n')
			}
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		out.WriteByte(c)
	}
	// 清理对象/数组末尾多余逗号
	raw := out.Bytes()
	var clean bytes.Buffer
	inStr = false
	escaped = false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inStr {
			clean.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			clean.WriteByte(c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(raw) && (raw[j] == ' ' || raw[j] == '\t' || raw[j] == '\r' || raw[j] == '\n') {
				j++
			}
			if j < len(raw) && (raw[j] == '}' || raw[j] == ']') {
				continue
			}
		}
		clean.WriteByte(c)
	}
	return clean.Bytes()
}

func parseJSONMapLenient(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF}))
	if len(b) == 0 {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err == nil {
		return m, nil
	}
	cleaned := stripJSONCommentsAndTrailingCommas(b)
	if err := json.Unmarshal(cleaned, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func extractJSONMCPServerNames(path string, topKeys ...string) []string {
	m, err := parseJSONMapLenient(path)
	if err != nil || len(m) == 0 {
		return nil
	}
	var names []string
	for _, tk := range topKeys {
		srvMap, ok := m[tk].(map[string]any)
		if !ok {
			continue
		}
		for name, val := range srvMap {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if sub, ok := val.(map[string]any); ok {
				if dis, ok := sub["disabled"].(bool); ok && dis {
					continue
				}
				if en, ok := sub["enabled"].(bool); ok && !en {
					continue
				}
			}
			names = append(names, name)
		}
	}
	return names
}

func parseTOMLMCPHeaderName(headerBody string) (srvName string, isSubTable bool) {
	rest := strings.TrimSpace(strings.TrimPrefix(headerBody, "mcp_servers."))
	if rest == "" || rest == headerBody {
		return "", false
	}
	if rest[0] == '"' || rest[0] == '\'' {
		q := rest[0]
		end := strings.IndexByte(rest[1:], q)
		if end < 0 {
			return "", false
		}
		name := strings.TrimSpace(rest[1 : 1+end])
		after := strings.TrimSpace(rest[2+end:])
		return name, strings.HasPrefix(after, ".")
	}
	if dot := strings.IndexByte(rest, '.'); dot >= 0 {
		return strings.TrimSpace(rest[:dot]), true
	}
	return rest, false
}

func extractCodexTOMLMCPServers(content string) []string {
	norm := strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n")
	seen := map[string]bool{}
	disabled := map[string]bool{}
	var order []string

	curSrv := ""
	curIsRoot := false
	enabledFalseRe := regexp.MustCompile(`^\s*enabled\s*=\s*false(\s*(#.*)?)$`)

	for _, line := range strings.Split(norm, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if strings.HasPrefix(trim, "[") {
			curSrv = ""
			curIsRoot = false
			if strings.HasPrefix(trim, "[[") {
				continue
			}
			closeIdx := strings.IndexByte(trim, ']')
			if closeIdx <= 1 {
				continue
			}
			inside := strings.TrimSpace(trim[1:closeIdx])
			if strings.HasPrefix(inside, "mcp_servers.") {
				name, isSub := parseTOMLMCPHeaderName(inside)
				if name != "" {
					if !seen[name] {
						seen[name] = true
						order = append(order, name)
					}
					curSrv = name
					curIsRoot = !isSub
				}
			}
			continue
		}
		if curIsRoot && curSrv != "" && enabledFalseRe.MatchString(trim) {
			disabled[curSrv] = true
		}
	}

	out := make([]string, 0, len(order))
	for _, n := range order {
		if !disabled[n] {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func dedupSortedStrings(items []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func countFileLines(path string) (exists bool, lines int) {
	b, err := os.ReadFile(path)
	if err != nil {
		return false, 0
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	if len(bytes.TrimSpace(b)) == 0 {
		return true, 0
	}
	norm := bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	norm = bytes.TrimRight(norm, "\n")
	return true, bytes.Count(norm, []byte("\n")) + 1
}

type ruleCandidate struct {
	display string
	path    string
}

func pickClientRulesInfo(cands []ruleCandidate) (exists bool, display string, lineCount int) {
	for _, c := range cands {
		if ok, n := countFileLines(c.path); ok {
			return true, c.display, n
		}
	}
	if len(cands) > 0 {
		return false, cands[0].display, 0
	}
	return false, "", 0
}

func cockpitClientSkillTarget(clientID string) (skillDir, displayFile string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(clientID)) {
	case "antigravity":
		return filepath.Join(clientpaths.GeminiDir(), "antigravity", "skills", "ohlao-gateway"), "~/.gemini/antigravity/skills/ohlao-gateway/SKILL.md", true
	case "claude":
		return filepath.Join(host.HomeDir(), ".claude", "skills", "ohlao-gateway"), "~/.claude/skills/ohlao-gateway/SKILL.md", true
	case "codex":
		return filepath.Join(clientpaths.CodexHomeDir(), "skills", "ohlao-gateway"), "$CODEX_HOME/skills/ohlao-gateway/SKILL.md", true
	case "opencode":
		return filepath.Join(host.HomeDir(), ".config", "opencode", "skills", "ohlao-gateway"), "~/.config/opencode/skills/ohlao-gateway/SKILL.md", true
	default:
		return "", "", false
	}
}

func cockpitClientInstalled(clientID string) bool {
	switch clientID {
	case "antigravity":
		return platforms.DetectPlatformInstalled("antigravity") || fsutil.Exists(filepath.Join(clientpaths.GeminiDir(), "antigravity"))
	default:
		return platforms.DetectPlatformInstalled(clientID)
	}
}

func ScanCockpitClientMatrix() []CockpitClientMatrixItem {
	specs := []struct {
		id    string
		name  string
		mcpFn func() []string
		rules []ruleCandidate
	}{
		{
			id:   "antigravity",
			name: "Antigravity",
			mcpFn: func() []string {
				names := extractJSONMCPServerNames(filepath.Join(clientpaths.GeminiDir(), "antigravity", "mcp_config.json"), "mcpServers", "mcp")
				if ents, err := os.ReadDir(addons.PluginsRootDir()); err == nil {
					for _, e := range ents {
						if e.IsDir() {
							names = append(names, extractJSONMCPServerNames(filepath.Join(addons.PluginsRootDir(), e.Name(), "mcp_config.json"), "mcpServers")...)
						}
					}
				}
				return dedupSortedStrings(names)
			},
			rules: []ruleCandidate{
				{display: "~/.gemini/GEMINI.md", path: filepath.Join(clientpaths.GeminiDir(), "GEMINI.md")},
				{display: "~/.gemini/antigravity/AGENTS.md", path: filepath.Join(clientpaths.GeminiDir(), "antigravity", "AGENTS.md")},
			},
		},
		{
			id:   "claude",
			name: "Claude Code",
			mcpFn: func() []string {
				var names []string
				names = append(names, extractJSONMCPServerNames(filepath.Join(host.HomeDir(), ".claude.json"), "mcpServers")...)
				names = append(names, extractJSONMCPServerNames(clientpaths.ClaudeSettingsPath(), "mcpServers")...)
				return dedupSortedStrings(names)
			},
			rules: []ruleCandidate{
				{display: "~/.claude/CLAUDE.md", path: filepath.Join(host.HomeDir(), ".claude", "CLAUDE.md")},
				{display: "~/.claude/AGENTS.md", path: filepath.Join(host.HomeDir(), ".claude", "AGENTS.md")},
			},
		},
		{
			id:   "codex",
			name: "Codex",
			mcpFn: func() []string {
				return extractCodexTOMLMCPServers(fsutil.ReadFileString(filepath.Join(clientpaths.CodexHomeDir(), "config.toml")))
			},
			rules: []ruleCandidate{
				{display: "$CODEX_HOME/AGENTS.md", path: filepath.Join(clientpaths.CodexHomeDir(), "AGENTS.md")},
				{display: "$CODEX_HOME/instructions.md", path: filepath.Join(clientpaths.CodexHomeDir(), "instructions.md")},
			},
		},
		{
			id:   "dsh",
			name: "DSH NEXT",
			mcpFn: func() []string {
				return extractJSONMCPServerNames(filepath.Join(clientpaths.DSHHomeDir(), "mcp.json"), "mcpServers", "mcp")
			},
			rules: []ruleCandidate{
				{display: "~/.dsh/prompt-inject.md", path: filepath.Join(clientpaths.DSHHomeDir(), "prompt-inject.md")},
			},
		},
		{
			id:   "opencode",
			name: "OpenCode",
			mcpFn: func() []string {
				return dedupSortedStrings(extractJSONMCPServerNames(clientpaths.OpenCodeConfigPath(), "mcp", "mcpServers"))
			},
			rules: []ruleCandidate{
				{display: "~/.config/opencode/AGENTS.md", path: filepath.Join(host.HomeDir(), ".config", "opencode", "AGENTS.md")},
				{display: "~/.config/opencode/CLAUDE.md", path: filepath.Join(host.HomeDir(), ".config", "opencode", "CLAUDE.md")},
			},
		},
	}

	out := make([]CockpitClientMatrixItem, 0, len(specs))
	for _, sp := range specs {
		mcpList := sp.mcpFn()
		if mcpList == nil {
			mcpList = []string{}
		}
		rExists, rFile, rLines := pickClientRulesInfo(sp.rules)
		skillDir, skillDisp, hasSkillTarget := cockpitClientSkillTarget(sp.id)
		skillOK := hasSkillTarget && fileSize(filepath.Join(skillDir, "SKILL.md")) > 0
		out = append(out, CockpitClientMatrixItem{
			ID:             sp.id,
			Name:           sp.name,
			Installed:      cockpitClientInstalled(sp.id),
			MCPCount:       len(mcpList),
			MCPServers:     mcpList,
			RulesExists:    rExists,
			RulesFile:      rFile,
			RulesLines:     rLines,
			SkillInstalled: skillOK,
			SkillFile:      skillDisp,
		})
	}
	return out
}

// errSkillNotBundled 表示当前发行版未内置 ohlao-gateway 技能包。
// SKILL.md 是厂商版（ohlao edition）经 AddonsFS 注入的资产；开源版按设计
// 保持厂商中立（AddonsFS=nil），因此缺失是预期状态而非服务器故障，
// 调用方应降级提示而不是返回 500。
var errSkillNotBundled = errors.New("当前版本未内置 ohlao-gateway 技能包（开源版不含厂商技能资产），无法一键分发；请使用 OHLAO 助手发行版，或在插件页通过 GitHub 链接手动安装 SKILL.md")

func readEmbeddedOhlaoSkill() ([]byte, error) {
	if host.AddonsFS() == nil {
		return nil, errSkillNotBundled
	}
	b, err := fs.ReadFile(host.AddonsFS(), cockpitEmbeddedSkillRel)
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return nil, errSkillNotBundled
	}
	return b, nil
}

// ohlaoSkillBundled 报告当前发行版是否内置了可分发的 ohlao-gateway 技能。
func ohlaoSkillBundled() bool {
	_, err := readEmbeddedOhlaoSkill()
	return err == nil
}

// writeSkillDirSafe 安全写入客户端技能目录；若目标 ohlao-gateway 本身为符号链接或 NTFS 联接点，仅摘除链接本身而不穿透删除源目录。
func writeSkillDirSafe(skillDir string, skillBytes []byte) error {
	if fi, err := os.Lstat(skillDir); err == nil {
		if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			if rerr := os.Remove(skillDir); rerr != nil {
				return rerr
			}
		} else if !fi.IsDir() {
			if rerr := os.Remove(skillDir); rerr != nil {
				return rerr
			}
		}
	}
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(filepath.Join(skillDir, "SKILL.md"), skillBytes, 0o644)
}

func syncOhlaoSkillToClients(requestedTargets []string) (syncedNames []string, syncedIDs []string, skipped []string, errs []string, err error) {
	skillBytes, err := readEmbeddedOhlaoSkill()
	if err != nil {
		return nil, nil, nil, nil, err
	}

	allOrder := []struct {
		id   string
		name string
	}{
		{"antigravity", "Antigravity"},
		{"claude", "Claude Code"},
		{"codex", "Codex"},
		{"opencode", "OpenCode"},
	}

	explicit := map[string]bool{}
	syncAllInstalled := len(requestedTargets) == 0
	for _, raw := range requestedTargets {
		t := strings.ToLower(strings.TrimSpace(raw))
		if t == "" {
			continue
		}
		if t == "all" {
			syncAllInstalled = true
			break
		}
		explicit[t] = true
	}

	syncedNames = []string{}
	syncedIDs = []string{}
	skipped = []string{}
	errs = []string{}

	for _, item := range allOrder {
		if syncAllInstalled {
			if !cockpitClientInstalled(item.id) {
				skipped = append(skipped, item.name)
				continue
			}
		} else if !explicit[item.id] {
			continue
		}

		skillDir, _, ok := cockpitClientSkillTarget(item.id)
		if !ok {
			continue
		}
		if werr := writeSkillDirSafe(skillDir, skillBytes); werr != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", item.name, werr))
			continue
		}
		// 若同步 Antigravity 且 ~/.gemini/config 已存在，同步刷新 config/skills 镜像
		if item.id == "antigravity" && fsutil.Exists(filepath.Dir(addons.SkillsRootDir())) {
			_ = writeSkillDirSafe(filepath.Join(addons.SkillsRootDir(), "ohlao-gateway"), skillBytes)
		}
		syncedNames = append(syncedNames, item.name)
		syncedIDs = append(syncedIDs, item.id)
	}
	return syncedNames, syncedIDs, skipped, errs, nil
}

// ---------- 4. Codex 推理强度 & Fast 服务档位保注释无损调优 ----------

type cockpitCodexTuneState struct {
	ConfigPath      string   `json:"configPath"`
	Exists          bool     `json:"exists"`
	Installed       bool     `json:"installed"`
	Model           string   `json:"model"`
	ModelProvider   string   `json:"modelProvider"`
	ReasoningEffort string   `json:"reasoningEffort"`
	ServiceTier     string   `json:"serviceTier"`
	FastEnabled     bool     `json:"fastEnabled"`
	EffortOptions   []string `json:"effortOptions"`
	TierOptions     []string `json:"tierOptions"`
}

func ReadCodexTuneState() cockpitCodexTuneState {
	p := filepath.Join(clientpaths.CodexHomeDir(), "config.toml")
	raw := fsutil.ReadFileString(p)
	effort := platforms.ExtractTopLevelTOMLField(raw, tomlReasoningEffortRe)
	tier := platforms.ExtractTopLevelTOMLField(raw, tomlServiceTierRe)
	return cockpitCodexTuneState{
		ConfigPath:      p,
		Exists:          fsutil.Exists(p),
		Installed:       platforms.DetectPlatformInstalled("codex"),
		Model:           platforms.ExtractTopLevelModel(raw),
		ModelProvider:   platforms.ExtractTopLevelModelProvider(raw),
		ReasoningEffort: effort,
		ServiceTier:     tier,
		FastEnabled:     strings.EqualFold(tier, "fast") || strings.EqualFold(tier, "priority"),
		EffortOptions:   []string{"low", "medium", "high", "xhigh"},
		TierOptions:     []string{"default", "fast", "priority", "flex"},
	}
}

func patchCodexTuneTOML(content string, setEffort bool, effort string, setTier bool, tier string) string {
	norm := strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n")
	var lines []string
	if norm != "" {
		lines = strings.Split(norm, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}

	firstSecIdx := len(lines)
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			firstSecIdx = i
			break
		}
	}

	topLines := make([]string, 0, firstSecIdx+2)
	foundEffort := false
	foundTier := false

	for i := 0; i < firstSecIdx; i++ {
		line := lines[i]
		if setEffort {
			if m := tomlReasoningEffortRe.FindStringSubmatch(line); len(m) == 4 {
				if effort != "" && !foundEffort {
					topLines = append(topLines, fmt.Sprintf(`%smodel_reasoning_effort = "%s"%s`, m[1], effort, m[3]))
				}
				foundEffort = true
				continue
			}
		}
		if setTier {
			if m := tomlServiceTierRe.FindStringSubmatch(line); len(m) == 4 {
				if tier != "" && !foundTier {
					topLines = append(topLines, fmt.Sprintf(`%sservice_tier = "%s"%s`, m[1], tier, m[3]))
				}
				foundTier = true
				continue
			}
		}
		topLines = append(topLines, line)
	}

	needInsertEffort := setEffort && effort != "" && !foundEffort
	needInsertTier := setTier && tier != "" && !foundTier
	if needInsertEffort || needInsertTier {
		insertAt := len(topLines)
		for insertAt > 0 && strings.TrimSpace(topLines[insertAt-1]) == "" {
			insertAt--
		}
		head := append([]string(nil), topLines[:insertAt]...)
		if needInsertEffort {
			head = append(head, fmt.Sprintf(`model_reasoning_effort = "%s"`, effort))
		}
		if needInsertTier {
			head = append(head, fmt.Sprintf(`service_tier = "%s"`, tier))
		}
		tail := topLines[insertAt:]
		if len(tail) == 0 && firstSecIdx < len(lines) {
			head = append(head, "")
		} else {
			head = append(head, tail...)
		}
		topLines = head
	}

	merged := append(topLines, lines[firstSecIdx:]...)
	if len(merged) == 0 {
		return ""
	}
	return strings.Join(merged, "\n") + "\n"
}

func normalizeCodexTuneParams(rawEffort *string, rawTier *string, fastFlag *bool) (setEffort bool, effort string, setTier bool, tier string, err error) {
	if rawEffort != nil {
		e := strings.ToLower(strings.TrimSpace(*rawEffort))
		switch e {
		case "":
			// 空字符串表示本次不改动该字段
		case "clear", "unset", "default", "none":
			setEffort = true
			effort = ""
		case "minimal", "low", "medium", "high", "xhigh", "max":
			setEffort = true
			effort = e
		default:
			return false, "", false, "", fmt.Errorf("不支持的推理强度档位: %s（可选 low / medium / high / xhigh）", *rawEffort)
		}
	}

	if rawTier != nil {
		t := strings.ToLower(strings.TrimSpace(*rawTier))
		switch t {
		case "":
			// 空字符串表示由 fastFlag 决定或不修改
		case "default", "standard", "off", "none", "clear", "normal":
			setTier = true
			tier = ""
		case "fast", "priority", "flex":
			setTier = true
			tier = t
		default:
			return false, "", false, "", fmt.Errorf("不支持的服务档位: %s（可选 default / fast / priority / flex）", *rawTier)
		}
	}

	if !setTier && fastFlag != nil {
		setTier = true
		if *fastFlag {
			tier = "fast"
		} else {
			tier = ""
		}
	}

	if !setEffort && !setTier {
		return false, "", false, "", fmt.Errorf("未提供需要调整的参数")
	}
	return setEffort, effort, setTier, tier, nil
}

// ---------- 5. Magpie 级系统托盘低余额 & 短时烧钱突增温和气泡预警 ----------

type TrayAlertTracker struct {
	lastKeyID     string
	lastLowSig    string
	hasPrevCost   bool
	prevTodayCost float64
}

func EvaluateTrayBillingAlert(keyID, keyLabel string, bill billing.Summary, tracker *TrayAlertTracker) (shouldNotify bool, title, info string) {
	if !bill.OK || bill.Empty || tracker == nil {
		return false, "", ""
	}
	label := textutil.FirstNonEmpty(keyLabel, "默认主力 KEY")

	// 若用户切换了主力 KEY，重置基线避免把新旧两个 KEY 的今日账单差误判为激增
	if tracker.lastKeyID != keyID {
		tracker.lastKeyID = keyID
		tracker.lastLowSig = ""
		tracker.hasPrevCost = true
		tracker.prevTodayCost = bill.TodayCost
	}

	var costDelta float64
	hasSpike := false
	if tracker.hasPrevCost {
		if bill.TodayCost < tracker.prevTodayCost {
			// 跨零点重置
			tracker.prevTodayCost = bill.TodayCost
		} else {
			costDelta = bill.TodayCost - tracker.prevTodayCost
			if costDelta >= trayCostSpikeThreshold {
				hasSpike = true
			}
			tracker.prevTodayCost = bill.TodayCost
		}
	} else {
		tracker.hasPrevCost = true
		tracker.prevTodayCost = bill.TodayCost
	}

	statusLow := strings.ToLower(strings.TrimSpace(bill.Status))
	isLowOrExhausted := bill.NeedsTopup || statusLow == "low" || statusLow == "exhausted"
	hasNewLowAlert := false
	if isLowOrExhausted {
		sig := fmt.Sprintf("%s|%s|%v", keyID, statusLow, bill.NeedsTopup)
		if tracker.lastLowSig != sig {
			tracker.lastLowSig = sig
			hasNewLowAlert = true
		}
	} else {
		tracker.lastLowSig = ""
	}

	if hasNewLowAlert {
		primary := textutil.FirstNonEmpty(bill.Primary, bill.PlanName, "请查看详情")
		if bill.NeedsTopup || statusLow == "exhausted" {
			return true, cockpitBrandTitle() + " · 额度提醒", fmt.Sprintf("主力分组「%s」额度已耗尽（%s），可打开环境整理或快捷面板确认切换备用分组。", label, primary)
		}
		return true, cockpitBrandTitle() + " · 低余额温和提醒", fmt.Sprintf("主力分组「%s」剩余额度偏低（%s），建议留意补充或按需切换分组。", label, primary)
	}

	if hasSpike {
		cacheNote := ""
		if bill.HasCacheStat {
			cacheNote = fmt.Sprintf("，缓存命中 %.0f%%", bill.CacheHitRate)
		}
		return true, cockpitBrandTitle() + " · 短时消耗提醒", fmt.Sprintf("主力分组「%s」近 5 分钟实付增加 $%.2f（今日累计 $%.2f%s）。", label, costDelta, bill.TodayCost, cacheNote)
	}

	return false, "", ""
}

func checkTrayBillingOnce() {
	ep := host.ActiveEndpoint()
	s := host.SettingsSnapshot()
	curID := strings.TrimSpace(s.CurrentID)
	keys := s.Keys
	legacyKey := strings.TrimSpace(s.Key)

	var chosen coresettings.KeyEntry
	for _, k := range keys {
		if k.ID == curID {
			chosen = k
			break
		}
	}
	if chosen.Key == "" && len(keys) > 0 {
		chosen = keys[0]
	}
	if chosen.Key == "" && legacyKey != "" {
		chosen = coresettings.KeyEntry{ID: "legacy", Key: legacyKey, Label: "默认主力 KEY"}
	}
	if strings.TrimSpace(chosen.Key) == "" || strings.TrimSpace(ep) == "" {
		return
	}

	bill := billing.FetchKeyBilling(ep, chosen.Key)

	trayAlertMu.Lock()
	notify, title, info := EvaluateTrayBillingAlert(chosen.ID, chosen.Label, bill, &trayAlertState)
	fn := TrayNotifyFunc
	trayAlertMu.Unlock()

	if notify && fn != nil {
		fn(title, info)
	}
}

func StartTrayAlertLoop() {
	trayAlertOnce.Do(func() {
		go func() {
			time.Sleep(25 * time.Second)
			checkTrayBillingOnce()
			ticker := time.NewTicker(trayAlertInterval)
			defer ticker.Stop()
			for range ticker.C {
				checkTrayBillingOnce()
			}
		}()
	})
}

// ---------- 5b. 全局热键偏好持久化与启停控制 (Ctrl+Shift+O) ----------

type hotkeyPrefs struct {
	Enabled bool   `json:"enabled"`
	Combo   string `json:"combo"`
}

type HotkeyStatePayload struct {
	OK         bool   `json:"ok"`
	Enabled    bool   `json:"enabled"`
	Registered bool   `json:"registered"`
	Combo      string `json:"combo"`
	Supported  bool   `json:"supported"`
	Note       string `json:"note"`
}

func HotkeyPrefsFilePath() string {
	return filepath.Join(host.AppDataDir(), host.AppName(), "hotkey-prefs.json")
}

func loadHotkeyPrefsLocked() hotkeyPrefs {
	p := hotkeyPrefs{
		Enabled: true,
		Combo:   defaultHotkeyCombo,
	}
	raw, err := os.ReadFile(HotkeyPrefsFilePath())
	if err != nil {
		return p
	}
	var parsed struct {
		Enabled *bool  `json:"enabled"`
		Combo   string `json:"combo"`
	}
	if json.Unmarshal(raw, &parsed) == nil {
		if parsed.Enabled != nil {
			p.Enabled = *parsed.Enabled
		}
		if strings.TrimSpace(parsed.Combo) != "" {
			p.Combo = strings.TrimSpace(parsed.Combo)
		}
	}
	return p
}

func saveHotkeyPrefsLocked(p hotkeyPrefs) error {
	if strings.TrimSpace(p.Combo) == "" {
		p.Combo = defaultHotkeyCombo
	}
	b, err := fsutil.MarshalJSONPrettyNoEscape(p)
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(HotkeyPrefsFilePath(), b, 0o600)
}

func StartGlobalHotkey() {
	HotkeyPrefMu.Lock()
	defer HotkeyPrefMu.Unlock()
	prefs := loadHotkeyPrefsLocked()
	if !prefs.Enabled {
		_, _, note := HotkeyApplyBackend(false)
		HotkeyLastNote = note
		return
	}
	_, _, note := HotkeyApplyBackend(true)
	HotkeyLastNote = note
}

func StopGlobalHotkey() {
	HotkeyPrefMu.Lock()
	defer HotkeyPrefMu.Unlock()
	HotkeyStopBackend()
	HotkeyLastNote = ""
}

func currentHotkeyStateSnapshot() HotkeyStatePayload {
	HotkeyPrefMu.Lock()
	defer HotkeyPrefMu.Unlock()
	prefs := loadHotkeyPrefsLocked()
	sup, reg := HotkeyStatBackend()
	if !prefs.Enabled {
		reg = false
	}
	note := strings.TrimSpace(HotkeyLastNote)
	if note == "" {
		if !sup {
			note = "系统级全局热键仅在 Windows 桌面端受支持；当前系统可在助手窗口内按 Ctrl+K / ⌘K 打开命令面板"
		} else if !prefs.Enabled {
			note = "系统全局热键已关闭（仍可在助手窗口内按 Ctrl+K 打开命令面板）"
		} else if reg {
			note = "已就绪：在任意桌面窗口按 Ctrl+Shift+O 即可打开 " + cockpitBrandTitle() + " 全局命令面板"
		} else {
			note = "启用后在任意桌面窗口按 Ctrl+Shift+O 即可打开命令面板（冲突时自动静默降级）"
		}
	}
	return HotkeyStatePayload{
		OK:         true,
		Enabled:    prefs.Enabled,
		Registered: reg,
		Combo:      textutil.FirstNonEmpty(prefs.Combo, defaultHotkeyCombo),
		Supported:  sup,
		Note:       note,
	}
}

func HandleHotkeyState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(currentHotkeyStateSnapshot())
}

func HandleHotkeyToggle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
	}

	HotkeyPrefMu.Lock()
	prefs := loadHotkeyPrefsLocked()
	nextEnabled := !prefs.Enabled
	if body.Enabled != nil {
		nextEnabled = *body.Enabled
	}
	prefs.Enabled = nextEnabled
	prefs.Combo = defaultHotkeyCombo
	if err := saveHotkeyPrefsLocked(prefs); err != nil {
		HotkeyPrefMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "保存热键配置失败: " + err.Error()})
		return
	}
	sup, reg, note := HotkeyApplyBackend(nextEnabled)
	HotkeyLastNote = note
	resp := HotkeyStatePayload{
		OK:         true,
		Enabled:    nextEnabled,
		Registered: reg,
		Combo:      defaultHotkeyCombo,
		Supported:  sup,
		Note:       note,
	}
	HotkeyPrefMu.Unlock()

	if nextEnabled {
		if reg {
			host.EmitLog("已开启全局热键 Ctrl+Shift+O", "ok")
		} else {
			host.EmitLog(note, "dim")
		}
	} else {
		host.EmitLog("已关闭全局热键 Ctrl+Shift+O", "dim")
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// ---------- 5c. 上下文感知建议引擎 (contextHints) ----------

type CockpitContextHint struct {
	ID           string `json:"id"`
	Severity     string `json:"severity"` // "err" | "warn" | "info"
	Title        string `json:"title"`
	Explain      string `json:"explain"`
	Intent       string `json:"intent"`
	ActionKind   string `json:"actionKind"`
	ActionTarget string `json:"actionTarget"`
	ActionLabel  string `json:"actionLabel"`
}

func buildCockpitContextHints(
	keys []CockpitKeyMatrixItem,
	codexTune cockpitCodexTuneState,
	clientMatrix []CockpitClientMatrixItem,
	snapshots []CockpitSnapshotView,
) []CockpitContextHint {
	hints := make([]CockpitContextHint, 0, 6)

	if len(keys) == 0 {
		hints = append(hints, CockpitContextHint{
			ID:           "no-api-key",
			Severity:     "warn",
			Title:        "尚未添加分组 API KEY",
			Explain:      "添加至少一组 API KEY 后即可一键接管全端编码客户端，并实时展示缓存命中率与实付账单。",
			Intent:       "connect",
			ActionKind:   "navigate",
			ActionTarget: "main",
			ActionLabel:  "去添加 KEY",
		})
	} else {
		var cur *CockpitKeyMatrixItem
		var healthyBackup *CockpitKeyMatrixItem
		for i := range keys {
			if keys[i].Current {
				cur = &keys[i]
			} else if healthyBackup == nil && keys[i].Billing.OK && !keys[i].Billing.NeedsTopup && strings.EqualFold(keys[i].Billing.Status, "active") {
				healthyBackup = &keys[i]
			}
		}
		if cur == nil {
			cur = &keys[0]
		}
		b := cur.Billing
		statusLow := strings.ToLower(strings.TrimSpace(b.Status))
		if b.OK && (b.NeedsTopup || statusLow == "exhausted") {
			if healthyBackup != nil {
				hints = append(hints, CockpitContextHint{
					ID:           "primary-key-exhausted-" + cur.ID,
					Severity:     "err",
					Title:        fmt.Sprintf("主力分组「%s」额度已耗尽", cur.Label),
					Explain:      fmt.Sprintf("当前主力分组（%s）不可用；检测到备用分组「%s」余额正常，可手动确认切换以避免请求报错。", textutil.FirstNonEmpty(b.Primary, "余额不足"), healthyBackup.Label),
					Intent:       "switch-key",
					ActionKind:   "switch-key",
					ActionTarget: healthyBackup.ID,
					ActionLabel:  "切换备用分组",
				})
			} else {
				hints = append(hints, CockpitContextHint{
					ID:           "primary-key-exhausted-" + cur.ID,
					Severity:     "err",
					Title:        fmt.Sprintf("主力分组「%s」额度已耗尽", cur.Label),
					Explain:      "当前主力分组额度已用完且暂无可用备用分组，建议补充余额或新增备用 KEY。",
					Intent:       "topup-key",
					ActionKind:   "navigate",
					ActionTarget: "main",
					ActionLabel:  "管理分组 KEY",
				})
			}
		} else if b.OK && statusLow == "low" {
			hints = append(hints, CockpitContextHint{
				ID:           "primary-key-low-" + cur.ID,
				Severity:     "warn",
				Title:        fmt.Sprintf("主力分组「%s」剩余额度偏低", cur.Label),
				Explain:      fmt.Sprintf("当前剩余 %s，长会话编码建议提前确认备用分组或按需补充额度。", textutil.FirstNonEmpty(b.Primary, "不足 10%")),
				Intent:       "quota-watch",
				ActionKind:   "navigate",
				ActionTarget: "cockpit",
				ActionLabel:  "查看额度矩阵",
			})
		}

		if b.OK && b.HasCacheStat && b.TodayCost >= 0.50 && b.CacheHitRate < 60.0 {
			hints = append(hints, CockpitContextHint{
				ID:           "primary-low-cache",
				Severity:     "warn",
				Title:        fmt.Sprintf("今日主力分组缓存命中率偏低（%.0f%%）", b.CacheHitRate),
				Explain:      "频繁重开短会话或本地代理改写请求头会削弱 Prompt Cache 复用，可在用量统计查看低缓存高消耗会话。",
				Intent:       "diagnose-cache",
				ActionKind:   "navigate",
				ActionTarget: "insights",
				ActionLabel:  "查看低缓存会话",
			})
		}
	}

	_ = codexTune
	_ = keys

	claudeInst := cockpitClientInstalled("claude")
	codexInst := cockpitClientInstalled("codex")
	if claudeInst || codexInst {
		claudeReh, _ := memory.DetectClaudeHooksConfigured()
		codexReh := memory.HasRehydrateMarkerBlock(memory.CodexAgentsRulesPath())
		if !(claudeReh || codexReh) {
			hints = append(hints, CockpitContextHint{
				ID:           "enable-rehydrate-hook",
				Severity:     "info",
				Title:        "尚未启用压缩后记忆回灌钩子",
				Explain:      "开启后仅向客户端配置注入本地只读回灌钩子，在会话 compact 压缩后自动补齐需求时间线与已改文件，随时可无损卸载。",
				Intent:       "prevent-amnesia",
				ActionKind:   "enable-rehydrate",
				ActionTarget: "all",
				ActionLabel:  "开启记忆回灌",
			})
		}
	}

	var missingSkillNames []string
	for _, cm := range clientMatrix {
		// SkillFile 为空 = 该端无可靠技能目录格式（如 DSH），不计入待分发名单。
		if cm.Installed && !cm.SkillInstalled && cm.SkillFile != "" {
			missingSkillNames = append(missingSkillNames, cm.Name)
		}
	}
	// 未内置技能包的发行版（开源版）不推送一键分发提示，避免点了必然失败。
	if len(missingSkillNames) > 0 && ohlaoSkillBundled() {
		hints = append(hints, CockpitContextHint{
			ID:           "sync-ohlao-skill",
			Severity:     "info",
			Title:        fmt.Sprintf("%d 款已装客户端尚未分发 ohlao-gateway 官方技能", len(missingSkillNames)),
			Explain:      fmt.Sprintf("将 SKILL.md 同步至 %s 的本地 skills 目录后，可在对话内直接让 AI 查余额、测节点与脱敏排障。", strings.Join(missingSkillNames, "、")),
			Intent:       "sync-skill",
			ActionKind:   "sync-skill",
			ActionTarget: "all",
			ActionLabel:  "一键分发技能",
		})
	}

	if len(keys) > 0 && len(snapshots) == 0 {
		hints = append(hints, CockpitContextHint{
			ID:           "create-baseline-snapshot",
			Severity:     "info",
			Title:        "建议创建首份多端配置备份快照",
			Explain:      "将现有各端配置以 0700/0600 权限离线保存至本地备份目录，后续调整主题、参数或切换分组后均可无损恢复。",
			Intent:       "backup",
			ActionKind:   "create-snapshot",
			ActionTarget: "初始基线快照",
			ActionLabel:  "一键备份当前配置",
		})
	}

	sevRank := func(s string) int {
		switch s {
		case "err":
			return 0
		case "warn":
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(hints, func(i, j int) bool {
		return sevRank(hints[i].Severity) < sevRank(hints[j].Severity)
	})
	if len(hints) > 6 {
		hints = hints[:6]
	}
	return hints
}

// ---------- 6. HTTP 路由导出接口 ----------

func HandleCockpitOverview(w http.ResponseWriter, r *http.Request) {
	skipBilling := r.URL.Query().Get("skipBilling") == "1"
	keys, summary, ep, curKeyID := CollectCockpitKeyMatrix(skipBilling)
	codexTune := ReadCodexTuneState()
	clientMatrix := ScanCockpitClientMatrix()
	snapshots := ListCockpitSnapshots()
	contextHints := buildCockpitContextHints(keys, codexTune, clientMatrix, snapshots)
	_, skillErr := readEmbeddedOhlaoSkill()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"endpoint":     ep,
		"currentKeyId": curKeyID,
		"summary":      summary,
		"keys":         keys,
		"codexTune":    codexTune,
		"clientMatrix": clientMatrix,
		"contextHints": contextHints,
		"hotkey":       currentHotkeyStateSnapshot(),
		"skillBundled": skillErr == nil,
		"snapshots":    snapshots,
		"maxSnapshots": MaxCockpitSnapshots,
	})
}

func HandleCockpitSnapshotCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Note  string `json:"note"`
		Label string `json:"label"`
		Name  string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	note := textutil.FirstNonEmpty(body.Note, body.Label, body.Name)

	snap, list, err := CreateCockpitSnapshot(note)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	host.EmitLog(fmt.Sprintf("已创建配置快照「%s」（含 %d 项配置文件）", snap.Note, snap.FileCount), "ok")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"snapshot":     snap,
		"snapshots":    list,
		"maxSnapshots": MaxCockpitSnapshots,
	})
}

func HandleCockpitSnapshotRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID         string `json:"id"`
		SnapshotID string `json:"snapshotId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	id := textutil.FirstNonEmpty(body.ID, body.SnapshotID)
	restored, errs, list, err := restoreCockpitSnapshot(id)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	host.EmitLog(fmt.Sprintf("配置备份快照恢复完成（已还原 %d 项配置）", len(restored)), "ok")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":            len(errs) == 0,
		"id":            id,
		"restoredFiles": restored,
		"restoredCount": len(restored),
		"errors":        errs,
		"snapshots":     list,
	})
}

func HandleCockpitSnapshotDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID         string `json:"id"`
		SnapshotID string `json:"snapshotId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	id := textutil.FirstNonEmpty(body.ID, body.SnapshotID)
	undoID, delView, list, err := DeleteCockpitSnapshotWithUndo(id)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]any{
		"ok":              true,
		"id":              id,
		"undoId":          undoID,
		"undoTtlMs":       SnapshotUndoTTL.Milliseconds(),
		"deletedSnapshot": delView,
		"snapshots":       list,
	})
}

func HandleCockpitSnapshotUndo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UndoID string `json:"undoId"`
		ID     string `json:"id"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	undoID := textutil.FirstNonEmpty(body.UndoID, body.ID)
	restoredView, list, err := undoCockpitSnapshotDelete(undoID)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	host.EmitLog(fmt.Sprintf("已撤销删除并恢复快照「%s」", restoredView.Note), "ok")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"undoId":    undoID,
		"id":        restoredView.ID,
		"snapshot":  restoredView,
		"snapshots": list,
	})
}

func HandleCockpitCodexTune(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ReasoningEffort      *string `json:"reasoningEffort"`
		Effort               *string `json:"effort"`
		ModelReasoningEffort *string `json:"modelReasoningEffort"`
		ServiceTier          *string `json:"serviceTier"`
		Tier                 *string `json:"tier"`
		FastEnabled          *bool   `json:"fastEnabled"`
		Fast                 *bool   `json:"fast"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	effPtr := body.ReasoningEffort
	if effPtr == nil {
		effPtr = body.Effort
	}
	if effPtr == nil {
		effPtr = body.ModelReasoningEffort
	}
	tierPtr := body.ServiceTier
	if tierPtr == nil {
		tierPtr = body.Tier
	}
	fastPtr := body.FastEnabled
	if fastPtr == nil {
		fastPtr = body.Fast
	}

	setEffort, effort, setTier, tier, err := normalizeCodexTuneParams(effPtr, tierPtr, fastPtr)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}

	tomlPath := filepath.Join(clientpaths.CodexHomeDir(), "config.toml")
	nextToml := patchCodexTuneTOML(fsutil.ReadFileString(tomlPath), setEffort, effort, setTier, tier)
	if err := fsutil.AtomicWriteFile(tomlPath, []byte(nextToml), 0o600); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "写入 config.toml 失败: " + err.Error()})
		return
	}

	state := ReadCodexTuneState()
	host.EmitLog(fmt.Sprintf("Codex 调优已生效：推理强度=%s，服务档位=%s", textutil.FirstNonEmpty(state.ReasoningEffort, "默认"), textutil.FirstNonEmpty(state.ServiceTier, "默认")), "ok")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"codexTune": state,
	})
}

func HandleCockpitSyncSkill(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Targets []string `json:"targets"`
		Client  string   `json:"client"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	targets := body.Targets
	if len(targets) == 0 && strings.TrimSpace(body.Client) != "" {
		targets = []string{body.Client}
	}

	syncedNames, syncedIDs, skipped, errs, err := syncOhlaoSkillToClients(targets)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		if errors.Is(err, errSkillNotBundled) {
			// 预期内的发行版差异：409 + 可行动说明，前端会原样展示 error。
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]any{
				"ok":           false,
				"code":         "skill_not_bundled",
				"error":        err.Error(),
				"clientMatrix": ScanCockpitClientMatrix(),
			})
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if len(syncedNames) > 0 {
		host.EmitLog("官方 ohlao-gateway 技能已同步至: "+strings.Join(syncedNames, " / "), "ok")
	}
	json.NewEncoder(w).Encode(map[string]any{
		"ok":           len(errs) == 0,
		"synced":       syncedNames,
		"syncedIds":    syncedIDs,
		"skipped":      skipped,
		"errors":       errs,
		"clientMatrix": ScanCockpitClientMatrix(),
	})
}
