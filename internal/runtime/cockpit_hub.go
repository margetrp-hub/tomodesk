package runtime

import (
	"bytes"
	"encoding/json"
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
)

const (
	maxCockpitSnapshots     = 20
	maxSnapshotUndoStash    = 10
	cockpitEmbeddedSkillRel = "assets/addons/skills/ohlao-gateway/SKILL.md"
	trayAlertInterval       = 5 * time.Minute
	trayCostSpikeThreshold  = 5.0
	defaultHotkeyCombo      = "Ctrl+Shift+O"
)

var (
	tomlReasoningEffortRe = regexp.MustCompile(`^(\s*)model_reasoning_effort\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)
	tomlServiceTierRe     = regexp.MustCompile(`^(\s*)service_tier\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)

	cockpitSnapMu    sync.Mutex
	snapshotUndoTTL  = 45 * time.Second
	cockpitUndoSeq   uint64
	cockpitUndoStash []cockpitDeletedSnapshotStash

	hotkeyPrefMu       sync.Mutex
	hotkeyApplyBackend = platformApplyGlobalHotkey
	hotkeyStatBackend  = platformHotkeyStatus
	hotkeyStopBackend  = platformStopGlobalHotkey
	hotkeyLastNote     string

	trayAlertOnce   sync.Once
	trayAlertMu     sync.Mutex
	trayAlertState  trayAlertTracker
	trayNotifyFunc  = notifyTrayBalloon
	highRateKwSlice = []string{"ultrafast", "ultra", "promax", "0.19", "0.15", "0.12", "fast", "极速", "冲刺", "1.0x", "1x", "高倍"}
	budgetKwSlice   = []string{"0.06", "budget", "省流", "日常", "经济", "lite", "特惠"}
)

// ---------- 1. 多分组 KEY 实时额度 · 缓存率 · 今日实付并发矩阵 ----------

type cockpitKeyMatrixItem struct {
	ID             string         `json:"id"`
	Label          string         `json:"label"`
	Mask           string         `json:"mask"`
	Current        bool           `json:"current"`
	IsHighRate     bool           `json:"isHighRate"`
	TierBadge      string         `json:"tierBadge"`
	RateHint       string         `json:"rateHint"`
	BoundPlatforms []string       `json:"boundPlatforms"`
	Billing        billingSummary `json:"billing"`
}

type cockpitKeySummary struct {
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

func collectCockpitKeyMatrix(skipBilling bool) ([]cockpitKeyMatrixItem, cockpitKeySummary, string, string) {
	ep := activeEndpoint()
	setMu.Lock()
	keys := append([]keyEntry(nil), cfg.Keys...)
	curID := strings.TrimSpace(cfg.CurrentID)
	legacyKey := strings.TrimSpace(cfg.Key)
	setMu.Unlock()

	if len(keys) == 0 && legacyKey != "" {
		keys = []keyEntry{{ID: "legacy", Key: legacyKey, Label: "默认主力 KEY"}}
		curID = "legacy"
	}
	if curID == "" && len(keys) > 0 {
		curID = keys[0].ID
	}

	// 计算每个 KEY 当前实际生效绑定的客户端名称
	boundByKey := map[string][]string{}
	for _, meta := range platformRegistry {
		entry, ok := resolvePlatformKeyEntry(meta.ID)
		if !ok || entry.ID == "" {
			continue
		}
		if detectPlatformInstalled(meta.ID) {
			boundByKey[entry.ID] = append(boundByKey[entry.ID], meta.Name)
		}
	}

	items := make([]cockpitKeyMatrixItem, len(keys))
	if !skipBilling && len(keys) > 0 {
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for i, k := range keys {
			wg.Add(1)
			go func(idx int, ke keyEntry) {
				defer wg.Done()
				sem <- struct{}{}
				b := fetchKeyBilling(ep, ke.Key)
				<-sem
				isHigh, badge, hint := classifyKeyRateTier(ke.Label, b.PlanName)
				bound := boundByKey[ke.ID]
				if bound == nil {
					bound = []string{}
				}
				items[idx] = cockpitKeyMatrixItem{
					ID:             ke.ID,
					Label:          firstNonEmpty(ke.Label, "未命名 KEY"),
					Mask:           maskKey(ke.Key),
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
			items[i] = cockpitKeyMatrixItem{
				ID:             ke.ID,
				Label:          firstNonEmpty(ke.Label, "未命名 KEY"),
				Mask:           maskKey(ke.Key),
				Current:        ke.ID == curID,
				IsHighRate:     isHigh,
				TierBadge:      badge,
				RateHint:       hint,
				BoundPlatforms: bound,
				Billing:        billingSummary{Empty: skipBilling},
			}
		}
	}

	var sum cockpitKeySummary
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

type cockpitSnapshotView struct {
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
			ResolvePath: claudeSettingsPath,
		},
		{
			Slot:        "codex_config",
			Client:      "Codex",
			DisplayFile: "$CODEX_HOME/config.toml",
			ResolvePath: func() string { return filepath.Join(codexHomeDir(), "config.toml") },
		},
		{
			Slot:        "opencode_config",
			Client:      "OpenCode",
			DisplayFile: "~/.config/opencode/opencode.json",
			ResolvePath: opencodeConfigPath,
		},
		{
			Slot:        "gemini_env",
			Client:      "Gemini CLI",
			DisplayFile: "~/.gemini/.env",
			ResolvePath: func() string { return filepath.Join(geminiDir(), ".env") },
		},
		{
			Slot:        "gemini_settings",
			Client:      "Gemini CLI",
			DisplayFile: "~/.gemini/settings.json",
			ResolvePath: func() string { return filepath.Join(geminiDir(), "settings.json") },
		},
		{
			Slot:        "pi_models",
			Client:      "Pi",
			DisplayFile: "~/.pi/agent/models.json",
			ResolvePath: func() string { return filepath.Join(piAgentDir(), "models.json") },
		},
		{
			Slot:        "magpie_providers",
			Client:      "Magpie",
			DisplayFile: "~/.config/magpie/providers.json",
			ResolvePath: magpieProvidersPath,
		},
		{
			Slot:        "antigravity_gw",
			Client:      "Antigravity",
			DisplayFile: "antigravity/ag-gateway.txt",
			ResolvePath: func() string { return platformConfigPrimaryPath("antigravity") },
		},
		{
			Slot:        "cursor_mcp",
			Client:      "Cursor",
			DisplayFile: "~/.cursor/mcp.json",
			ResolvePath: func() string { return filepath.Join(homeDir(), ".cursor", "mcp.json") },
		},
		{
			Slot:        "qwen_settings",
			Client:      "Qwen Code",
			DisplayFile: "~/.qwen/settings.json",
			ResolvePath: qwenSettingsPath,
		},
		{
			Slot:        "openclaw_config",
			Client:      "OpenClaw",
			DisplayFile: "~/.openclaw/openclaw.json",
			ResolvePath: openclawConfigPath,
		},
		{
			Slot:        "codebuddy_models",
			Client:      "CodeBuddy CLI",
			DisplayFile: "~/.codebuddy/models.json",
			ResolvePath: codebuddyModelsPath,
		},
		{
			Slot:        "kimi_config",
			Client:      "Kimi Code",
			DisplayFile: "~/.kimi/config.toml",
			ResolvePath: kimiConfigPath,
		},
		{
			Slot:        "droid_settings",
			Client:      "Factory Droid",
			DisplayFile: "~/.factory/settings.json",
			ResolvePath: droidSettingsPath,
		},
		{
			Slot:        "zed_settings",
			Client:      "Zed",
			DisplayFile: "zed/settings.json",
			ResolvePath: zedSettingsPath,
		},
		{
			Slot:        "roo_code_profile",
			Client:      "Roo Code / Cline",
			DisplayFile: "roo-code/ohlao-profile.json",
			ResolvePath: rooCodeProfilePath,
		},
		{
			Slot:        "nisoo_provider",
			Client:      "Nisoo · 阿栖",
			DisplayFile: "nisoo/ohlao-provider.json",
			ResolvePath: nisooProviderConfigPath,
		},
		{
			Slot:        "chatbox_config",
			Client:      "Chatbox",
			DisplayFile: "chatbox/config.json",
			ResolvePath: chatboxConfigPath,
		},
		{
			Slot:        "aider_config",
			Client:      "Aider",
			DisplayFile: "~/.aider.conf.yml",
			ResolvePath: aiderConfigPath,
		},
		{
			Slot:        "aghub_settings",
			Client:      "OHLAO 助手",
			DisplayFile: "%APPDATA%/AGHub/settings.json",
			ResolvePath: func() string { return filepath.Join(appData(), appName, "settings.json") },
		},
	}
}

func cockpitSnapshotsRootDir() string {
	return filepath.Join(appData(), appName, "snapshots")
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

func manifestToSnapshotView(m cockpitSnapshotManifest) cockpitSnapshotView {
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
	note := firstNonEmpty(m.Note, "配置快照")
	return cockpitSnapshotView{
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

func listCockpitSnapshotsLocked() []cockpitSnapshotView {
	root := cockpitSnapshotsRootDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		return []cockpitSnapshotView{}
	}
	views := make([]cockpitSnapshotView, 0, len(entries))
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

func listCockpitSnapshots() []cockpitSnapshotView {
	cockpitSnapMu.Lock()
	defer cockpitSnapMu.Unlock()
	return listCockpitSnapshotsLocked()
}

func createCockpitSnapshot(note string) (cockpitSnapshotView, []cockpitSnapshotView, error) {
	cockpitSnapMu.Lock()
	defer cockpitSnapMu.Unlock()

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
		return cockpitSnapshotView{}, nil, fmt.Errorf("创建快照根目录失败: %w", err)
	}

	now := time.Now()
	ts := now.Format("20060102-150405")
	slug := sanitizeSnapshotSlug(note)
	id := fmt.Sprintf("%s-%s", ts, slug)
	snapDir := filepath.Join(root, id)
	for seq := 2; exists(snapDir); seq++ {
		id = fmt.Sprintf("%s-%02d-%s", ts, seq, slug)
		snapDir = filepath.Join(root, id)
	}

	filesDir := filepath.Join(snapDir, "files")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		return cockpitSnapshotView{}, nil, fmt.Errorf("创建快照目录失败: %w", err)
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
			_ = removeTargetSafe(snapDir)
			return cockpitSnapshotView{}, nil, fmt.Errorf("写入快照文件失败 (%s): %w", tgt.DisplayFile, err)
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
	mBytes, err := marshalJSONPrettyNoEscape(manifest)
	if err != nil {
		_ = removeTargetSafe(snapDir)
		return cockpitSnapshotView{}, nil, err
	}
	if err := writeSecureSnapshotFile(filepath.Join(snapDir, "manifest.json"), mBytes); err != nil {
		_ = removeTargetSafe(snapDir)
		return cockpitSnapshotView{}, nil, err
	}

	all := listCockpitSnapshotsLocked()
	if len(all) > maxCockpitSnapshots {
		for _, old := range all[maxCockpitSnapshots:] {
			if oldDir, err := resolveSnapshotDirSafe(old.ID); err == nil {
				_ = removeTargetSafe(oldDir)
			}
		}
		all = all[:maxCockpitSnapshots]
	}

	return manifestToSnapshotView(manifest), all, nil
}

func restoreCockpitSnapshot(id string) ([]string, []string, []cockpitSnapshotView, error) {
	cockpitSnapMu.Lock()
	defer cockpitSnapMu.Unlock()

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
		if err := atomicWriteFile(dstPath, data, 0o600); err != nil {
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
			if p != "" && exists(p) {
				_ = os.Remove(p)
				reloadedSettings = true
			}
		}
	}

	if reloadedSettings {
		reloadSettingsSafeFromDisk()
	}
	return restored, errs, listCockpitSnapshotsLocked(), nil
}

func applyConfigDefaultsIsolated(dst *settings, raw []byte) {
	applyConfigDefaultsWithOfficialMerge(dst, raw, true, true)
}

// reloadSettingsSafeFromDisk 先在全新零值 settings 实例上完成反序列化与解密（彻底消除快照后新增 Map 键残留），
// 再在 setMu 互斥锁保护下原子替换全局 cfg，避免与并发读写产生 Data Race 或与 loadSettings 内置锁重入死锁。
func reloadSettingsSafeFromDisk() {
	var next settings
	if b, err := os.ReadFile(filepath.Join(appData(), appName, "settings.json")); err == nil {
		_ = json.Unmarshal(b, &next)
		var wrap struct {
			KeysEnc string     `json:"keysEnc"`
			Keys    []keyEntry `json:"keys"`
		}
		if json.Unmarshal(b, &wrap) == nil {
			if wrap.KeysEnc != "" {
				if plain, err := unprotect(wrap.KeysEnc); err == nil {
					var decKeys []keyEntry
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
	if b, err := os.ReadFile(filepath.Join(exeDir(), "agconfig.json")); err == nil {
		var ext struct {
			Endpoints    []string `json:"endpoints"`
			RegisterURLs []string `json:"registerUrls"`
		}
		if json.Unmarshal(b, &ext) == nil {
			hasExternalEndpoints = len(ext.Endpoints) > 0
			hasExternalRegisters = len(ext.RegisterURLs) > 0
		}
		applyConfigDefaultsWithOfficialMerge(&next, b, false, false)
	}
	applyConfigDefaultsWithOfficialMerge(&next, defaultConfigJSON, !hasExternalEndpoints, !hasExternalRegisters)
	if next.Endpoint == "" {
		next.Endpoint = defaultEndpoint
	}
	next.Endpoint = normalizeGatewayURL(next.Endpoint)
	next.BestEndpoint = normalizeGatewayURL(next.BestEndpoint)
	next.PinnedEndpoint = normalizeGatewayURL(next.PinnedEndpoint)
	for i, ep := range next.Endpoints {
		next.Endpoints[i] = normalizeGatewayURL(ep)
	}
	if next.Key != "" && len(next.Keys) == 0 {
		next.Keys = []keyEntry{{ID: "k1", Key: next.Key}}
		next.CurrentID = "k1"
		next.Key = ""
	}
	if next.CurrentID == "" && len(next.Keys) > 0 {
		next.CurrentID = next.Keys[0].ID
	}
	if next.RegisterURL == "" {
		next.RegisterURL = defaultRegisterURL
	}

	setMu.Lock()
	cfg = next
	setMu.Unlock()

	insightsBillingMu.Lock()
	insightsBillingCache = nil
	insightsBillingKey = ""
	insightsBillingMu.Unlock()

	trayAlertMu.Lock()
	trayAlertState = trayAlertTracker{}
	trayAlertMu.Unlock()
}

type cockpitDeletedSnapshotStash struct {
	UndoID        string
	SnapshotID    string
	ManifestBytes []byte
	View          cockpitSnapshotView
	StoredFiles   map[string][]byte
	ExpiresAt     time.Time
}

func pruneExpiredSnapshotUndoLocked(now time.Time) {
	if len(cockpitUndoStash) == 0 {
		return
	}
	kept := cockpitUndoStash[:0]
	for _, item := range cockpitUndoStash {
		if now.Before(item.ExpiresAt) {
			kept = append(kept, item)
		}
	}
	cockpitUndoStash = kept
}

func deleteCockpitSnapshotWithUndo(id string) (string, cockpitSnapshotView, []cockpitSnapshotView, error) {
	cockpitSnapMu.Lock()
	defer cockpitSnapMu.Unlock()

	now := time.Now()
	pruneExpiredSnapshotUndoLocked(now)

	snapDir, err := resolveSnapshotDirSafe(id)
	if err != nil {
		return "", cockpitSnapshotView{}, nil, err
	}
	if !exists(snapDir) {
		return "", cockpitSnapshotView{}, nil, fmt.Errorf("快照不存在")
	}

	var undoID string
	var delView cockpitSnapshotView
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
					ExpiresAt:     now.Add(snapshotUndoTTL),
				}
				cockpitUndoStash = append([]cockpitDeletedSnapshotStash{stash}, cockpitUndoStash...)
				if len(cockpitUndoStash) > maxSnapshotUndoStash {
					cockpitUndoStash = cockpitUndoStash[:maxSnapshotUndoStash]
				}
			}
		}
	}

	if err := removeTargetSafe(snapDir); err != nil {
		return "", cockpitSnapshotView{}, nil, fmt.Errorf("删除快照失败: %w", err)
	}
	return undoID, delView, listCockpitSnapshotsLocked(), nil
}

func deleteCockpitSnapshot(id string) ([]cockpitSnapshotView, error) {
	_, _, list, err := deleteCockpitSnapshotWithUndo(id)
	return list, err
}

func undoCockpitSnapshotDelete(undoID string) (cockpitSnapshotView, []cockpitSnapshotView, error) {
	cockpitSnapMu.Lock()
	defer cockpitSnapMu.Unlock()

	now := time.Now()
	pruneExpiredSnapshotUndoLocked(now)

	undoID = strings.TrimSpace(undoID)
	idx := -1
	if undoID == "" && len(cockpitUndoStash) > 0 {
		idx = 0
	} else {
		for i, item := range cockpitUndoStash {
			if item.UndoID == undoID || item.SnapshotID == undoID {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		return cockpitSnapshotView{}, nil, fmt.Errorf("撤销记录不存在或已超过有效期")
	}

	stash := cockpitUndoStash[idx]
	targetID := stash.SnapshotID
	snapDir, err := resolveSnapshotDirSafe(targetID)
	if err != nil {
		return cockpitSnapshotView{}, nil, err
	}
	for seq := 2; exists(snapDir); seq++ {
		targetID = fmt.Sprintf("%s-r%d", stash.SnapshotID, seq)
		snapDir, err = resolveSnapshotDirSafe(targetID)
		if err != nil {
			return cockpitSnapshotView{}, nil, err
		}
	}

	if err := os.MkdirAll(filepath.Join(snapDir, "files"), 0o700); err != nil {
		return cockpitSnapshotView{}, nil, fmt.Errorf("重建快照目录失败: %w", err)
	}
	for rel, raw := range stash.StoredFiles {
		relClean := filepath.FromSlash(strings.TrimPrefix(rel, "/"))
		if strings.Contains(relClean, "..") {
			continue
		}
		if err := writeSecureSnapshotFile(filepath.Join(snapDir, relClean), raw); err != nil {
			_ = removeTargetSafe(snapDir)
			return cockpitSnapshotView{}, nil, fmt.Errorf("恢复快照备份文件失败: %w", err)
		}
	}

	var manifest cockpitSnapshotManifest
	_ = json.Unmarshal(stash.ManifestBytes, &manifest)
	manifest.ID = targetID
	mBytes, err := marshalJSONPrettyNoEscape(manifest)
	if err != nil {
		mBytes = stash.ManifestBytes
	}
	if err := writeSecureSnapshotFile(filepath.Join(snapDir, "manifest.json"), mBytes); err != nil {
		_ = removeTargetSafe(snapDir)
		return cockpitSnapshotView{}, nil, fmt.Errorf("恢复快照清单失败: %w", err)
	}

	cockpitUndoStash = append(cockpitUndoStash[:idx], cockpitUndoStash[idx+1:]...)
	return manifestToSnapshotView(manifest), listCockpitSnapshotsLocked(), nil
}

// ---------- 3. 跨端 MCP · 全局规则 · 官方 ohlao-gateway Skill 全景扫描与一键分发 ----------

type cockpitClientMatrixItem struct {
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
		return filepath.Join(geminiDir(), "antigravity", "skills", "ohlao-gateway"), "~/.gemini/antigravity/skills/ohlao-gateway/SKILL.md", true
	case "claude":
		return filepath.Join(homeDir(), ".claude", "skills", "ohlao-gateway"), "~/.claude/skills/ohlao-gateway/SKILL.md", true
	case "codex":
		return filepath.Join(codexHomeDir(), "skills", "ohlao-gateway"), "$CODEX_HOME/skills/ohlao-gateway/SKILL.md", true
	case "opencode":
		return filepath.Join(homeDir(), ".config", "opencode", "skills", "ohlao-gateway"), "~/.config/opencode/skills/ohlao-gateway/SKILL.md", true
	default:
		return "", "", false
	}
}

func cockpitClientInstalled(clientID string) bool {
	switch clientID {
	case "antigravity":
		return detectPlatformInstalled("antigravity") || exists(filepath.Join(geminiDir(), "antigravity"))
	default:
		return detectPlatformInstalled(clientID)
	}
}

func scanCockpitClientMatrix() []cockpitClientMatrixItem {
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
				names := extractJSONMCPServerNames(filepath.Join(geminiDir(), "antigravity", "mcp_config.json"), "mcpServers", "mcp")
				if ents, err := os.ReadDir(pluginsRootDir()); err == nil {
					for _, e := range ents {
						if e.IsDir() {
							names = append(names, extractJSONMCPServerNames(filepath.Join(pluginsRootDir(), e.Name(), "mcp_config.json"), "mcpServers")...)
						}
					}
				}
				return dedupSortedStrings(names)
			},
			rules: []ruleCandidate{
				{display: "~/.gemini/GEMINI.md", path: filepath.Join(geminiDir(), "GEMINI.md")},
				{display: "~/.gemini/antigravity/AGENTS.md", path: filepath.Join(geminiDir(), "antigravity", "AGENTS.md")},
			},
		},
		{
			id:   "claude",
			name: "Claude Code",
			mcpFn: func() []string {
				var names []string
				names = append(names, extractJSONMCPServerNames(filepath.Join(homeDir(), ".claude.json"), "mcpServers")...)
				names = append(names, extractJSONMCPServerNames(claudeSettingsPath(), "mcpServers")...)
				return dedupSortedStrings(names)
			},
			rules: []ruleCandidate{
				{display: "~/.claude/CLAUDE.md", path: filepath.Join(homeDir(), ".claude", "CLAUDE.md")},
				{display: "~/.claude/AGENTS.md", path: filepath.Join(homeDir(), ".claude", "AGENTS.md")},
			},
		},
		{
			id:   "codex",
			name: "Codex",
			mcpFn: func() []string {
				return extractCodexTOMLMCPServers(readFileString(filepath.Join(codexHomeDir(), "config.toml")))
			},
			rules: []ruleCandidate{
				{display: "$CODEX_HOME/AGENTS.md", path: filepath.Join(codexHomeDir(), "AGENTS.md")},
				{display: "$CODEX_HOME/instructions.md", path: filepath.Join(codexHomeDir(), "instructions.md")},
			},
		},
		{
			id:   "opencode",
			name: "OpenCode",
			mcpFn: func() []string {
				return dedupSortedStrings(extractJSONMCPServerNames(opencodeConfigPath(), "mcp", "mcpServers"))
			},
			rules: []ruleCandidate{
				{display: "~/.config/opencode/AGENTS.md", path: filepath.Join(homeDir(), ".config", "opencode", "AGENTS.md")},
				{display: "~/.config/opencode/CLAUDE.md", path: filepath.Join(homeDir(), ".config", "opencode", "CLAUDE.md")},
			},
		},
	}

	out := make([]cockpitClientMatrixItem, 0, len(specs))
	for _, sp := range specs {
		mcpList := sp.mcpFn()
		if mcpList == nil {
			mcpList = []string{}
		}
		rExists, rFile, rLines := pickClientRulesInfo(sp.rules)
		skillDir, skillDisp, _ := cockpitClientSkillTarget(sp.id)
		skillPath := filepath.Join(skillDir, "SKILL.md")
		skillOK := fileSize(skillPath) > 0
		out = append(out, cockpitClientMatrixItem{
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

func readEmbeddedOhlaoSkill() ([]byte, error) {
	if addonsFS == nil {
		return nil, fmt.Errorf("当前开源版未内置 ohlao-gateway SKILL.md")
	}
	b, err := fs.ReadFile(addonsFS, cockpitEmbeddedSkillRel)
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return nil, fmt.Errorf("内置 ohlao-gateway SKILL.md 缺失")
	}
	return b, nil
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
	return atomicWriteFile(filepath.Join(skillDir, "SKILL.md"), skillBytes, 0o644)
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
		if item.id == "antigravity" && exists(filepath.Dir(skillsRootDir())) {
			_ = writeSkillDirSafe(filepath.Join(skillsRootDir(), "ohlao-gateway"), skillBytes)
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

func readCodexTuneState() cockpitCodexTuneState {
	p := filepath.Join(codexHomeDir(), "config.toml")
	raw := readFileString(p)
	effort := extractTopLevelTOMLField(raw, tomlReasoningEffortRe)
	tier := extractTopLevelTOMLField(raw, tomlServiceTierRe)
	return cockpitCodexTuneState{
		ConfigPath:      p,
		Exists:          exists(p),
		Installed:       detectPlatformInstalled("codex"),
		Model:           extractTopLevelModel(raw),
		ModelProvider:   extractTopLevelModelProvider(raw),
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

type trayAlertTracker struct {
	lastKeyID     string
	lastLowSig    string
	hasPrevCost   bool
	prevTodayCost float64
}

func evaluateTrayBillingAlert(keyID, keyLabel string, bill billingSummary, tracker *trayAlertTracker) (shouldNotify bool, title, info string) {
	if !bill.OK || bill.Empty || tracker == nil {
		return false, "", ""
	}
	label := firstNonEmpty(keyLabel, "默认主力 KEY")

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
		primary := firstNonEmpty(bill.Primary, bill.PlanName, "请查看详情")
		if bill.NeedsTopup || statusLow == "exhausted" {
			return true, "OHLAO 助手 · 额度提醒", fmt.Sprintf("主力分组「%s」额度已耗尽（%s），可打开环境整理或快捷面板确认切换备用分组。", label, primary)
		}
		return true, "OHLAO 助手 · 低余额温和提醒", fmt.Sprintf("主力分组「%s」剩余额度偏低（%s），建议留意补充或按需切换分组。", label, primary)
	}

	if hasSpike {
		cacheNote := ""
		if bill.HasCacheStat {
			cacheNote = fmt.Sprintf("，缓存命中 %.0f%%", bill.CacheHitRate)
		}
		return true, "OHLAO 助手 · 短时消耗提醒", fmt.Sprintf("主力分组「%s」近 5 分钟实付增加 $%.2f（今日累计 $%.2f%s）。", label, costDelta, bill.TodayCost, cacheNote)
	}

	return false, "", ""
}

func checkTrayBillingOnce() {
	ep := activeEndpoint()
	setMu.Lock()
	curID := strings.TrimSpace(cfg.CurrentID)
	keys := append([]keyEntry(nil), cfg.Keys...)
	legacyKey := strings.TrimSpace(cfg.Key)
	setMu.Unlock()

	var chosen keyEntry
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
		chosen = keyEntry{ID: "legacy", Key: legacyKey, Label: "默认主力 KEY"}
	}
	if strings.TrimSpace(chosen.Key) == "" || strings.TrimSpace(ep) == "" {
		return
	}

	bill := fetchKeyBilling(ep, chosen.Key)

	trayAlertMu.Lock()
	notify, title, info := evaluateTrayBillingAlert(chosen.ID, chosen.Label, bill, &trayAlertState)
	fn := trayNotifyFunc
	trayAlertMu.Unlock()

	if notify && fn != nil {
		fn(title, info)
	}
}

func startTrayAlertLoop() {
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

type hotkeyStatePayload struct {
	OK         bool   `json:"ok"`
	Enabled    bool   `json:"enabled"`
	Registered bool   `json:"registered"`
	Combo      string `json:"combo"`
	Supported  bool   `json:"supported"`
	Note       string `json:"note"`
}

func hotkeyPrefsFilePath() string {
	return filepath.Join(appData(), appName, "hotkey-prefs.json")
}

func loadHotkeyPrefsLocked() hotkeyPrefs {
	p := hotkeyPrefs{
		Enabled: true,
		Combo:   defaultHotkeyCombo,
	}
	raw, err := os.ReadFile(hotkeyPrefsFilePath())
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
	b, err := marshalJSONPrettyNoEscape(p)
	if err != nil {
		return err
	}
	return atomicWriteFile(hotkeyPrefsFilePath(), b, 0o600)
}

func startGlobalHotkey() {
	hotkeyPrefMu.Lock()
	defer hotkeyPrefMu.Unlock()
	prefs := loadHotkeyPrefsLocked()
	if !prefs.Enabled {
		_, _, note := hotkeyApplyBackend(false)
		hotkeyLastNote = note
		return
	}
	_, _, note := hotkeyApplyBackend(true)
	hotkeyLastNote = note
}

func stopGlobalHotkey() {
	hotkeyPrefMu.Lock()
	defer hotkeyPrefMu.Unlock()
	hotkeyStopBackend()
	hotkeyLastNote = ""
}

func currentHotkeyStateSnapshot() hotkeyStatePayload {
	hotkeyPrefMu.Lock()
	defer hotkeyPrefMu.Unlock()
	prefs := loadHotkeyPrefsLocked()
	sup, reg := hotkeyStatBackend()
	if !prefs.Enabled {
		reg = false
	}
	note := strings.TrimSpace(hotkeyLastNote)
	if note == "" {
		if !sup {
			note = "系统级全局热键仅在 Windows 桌面端受支持；当前系统可在助手窗口内按 Ctrl+K / ⌘K 打开命令面板"
		} else if !prefs.Enabled {
			note = "系统全局热键已关闭（仍可在助手窗口内按 Ctrl+K 打开命令面板）"
		} else if reg {
			note = "已就绪：在任意桌面窗口按 Ctrl+Shift+O 即可打开 OHLAO 全局命令面板"
		} else {
			note = "启用后在任意桌面窗口按 Ctrl+Shift+O 即可打开命令面板（冲突时自动静默降级）"
		}
	}
	return hotkeyStatePayload{
		OK:         true,
		Enabled:    prefs.Enabled,
		Registered: reg,
		Combo:      firstNonEmpty(prefs.Combo, defaultHotkeyCombo),
		Supported:  sup,
		Note:       note,
	}
}

func apiHotkeyState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(currentHotkeyStateSnapshot())
}

func apiHotkeyToggle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
	}

	hotkeyPrefMu.Lock()
	prefs := loadHotkeyPrefsLocked()
	nextEnabled := !prefs.Enabled
	if body.Enabled != nil {
		nextEnabled = *body.Enabled
	}
	prefs.Enabled = nextEnabled
	prefs.Combo = defaultHotkeyCombo
	if err := saveHotkeyPrefsLocked(prefs); err != nil {
		hotkeyPrefMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "保存热键配置失败: " + err.Error()})
		return
	}
	sup, reg, note := hotkeyApplyBackend(nextEnabled)
	hotkeyLastNote = note
	resp := hotkeyStatePayload{
		OK:         true,
		Enabled:    nextEnabled,
		Registered: reg,
		Combo:      defaultHotkeyCombo,
		Supported:  sup,
		Note:       note,
	}
	hotkeyPrefMu.Unlock()

	if nextEnabled {
		if reg {
			emit("已开启全局热键 Ctrl+Shift+O", "ok")
		} else {
			emit(note, "dim")
		}
	} else {
		emit("已关闭全局热键 Ctrl+Shift+O", "dim")
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// ---------- 5c. 上下文感知建议引擎 (contextHints) ----------

type cockpitContextHint struct {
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
	keys []cockpitKeyMatrixItem,
	codexTune cockpitCodexTuneState,
	clientMatrix []cockpitClientMatrixItem,
	snapshots []cockpitSnapshotView,
) []cockpitContextHint {
	hints := make([]cockpitContextHint, 0, 6)

	if len(keys) == 0 {
		hints = append(hints, cockpitContextHint{
			ID:           "no-api-key",
			Severity:     "warn",
			Title:        "尚未添加 OHLAO 分组 KEY",
			Explain:      "添加至少一组 API KEY 后即可一键接管全端编码客户端，并实时展示缓存命中率与实付账单。",
			Intent:       "connect",
			ActionKind:   "navigate",
			ActionTarget: "main",
			ActionLabel:  "去添加 KEY",
		})
	} else {
		var cur *cockpitKeyMatrixItem
		var healthyBackup *cockpitKeyMatrixItem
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
				hints = append(hints, cockpitContextHint{
					ID:           "primary-key-exhausted-" + cur.ID,
					Severity:     "err",
					Title:        fmt.Sprintf("主力分组「%s」额度已耗尽", cur.Label),
					Explain:      fmt.Sprintf("当前主力分组（%s）不可用；检测到备用分组「%s」余额正常，可手动确认切换以避免请求报错。", firstNonEmpty(b.Primary, "余额不足"), healthyBackup.Label),
					Intent:       "switch-key",
					ActionKind:   "switch-key",
					ActionTarget: healthyBackup.ID,
					ActionLabel:  "切换备用分组",
				})
			} else {
				hints = append(hints, cockpitContextHint{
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
			hints = append(hints, cockpitContextHint{
				ID:           "primary-key-low-" + cur.ID,
				Severity:     "warn",
				Title:        fmt.Sprintf("主力分组「%s」剩余额度偏低", cur.Label),
				Explain:      fmt.Sprintf("当前剩余 %s，长会话编码建议提前确认备用分组或按需补充额度。", firstNonEmpty(b.Primary, "不足 10%")),
				Intent:       "quota-watch",
				ActionKind:   "navigate",
				ActionTarget: "cockpit",
				ActionLabel:  "查看额度矩阵",
			})
		}

		if b.OK && b.HasCacheStat && b.TodayCost >= 0.50 && b.CacheHitRate < 60.0 {
			hints = append(hints, cockpitContextHint{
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
		claudeReh, _ := detectClaudeHooksConfigured()
		codexReh := hasRehydrateMarkerBlock(codexAgentsRulesPath())
		if !(claudeReh || codexReh) {
			hints = append(hints, cockpitContextHint{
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
		if cm.Installed && !cm.SkillInstalled {
			missingSkillNames = append(missingSkillNames, cm.Name)
		}
	}
	if len(missingSkillNames) > 0 {
		hints = append(hints, cockpitContextHint{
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
		hints = append(hints, cockpitContextHint{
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

func apiCockpitOverview(w http.ResponseWriter, r *http.Request) {
	skipBilling := r.URL.Query().Get("skipBilling") == "1"
	keys, summary, ep, curKeyID := collectCockpitKeyMatrix(skipBilling)
	codexTune := readCodexTuneState()
	clientMatrix := scanCockpitClientMatrix()
	snapshots := listCockpitSnapshots()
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
		"maxSnapshots": maxCockpitSnapshots,
	})
}

func apiCockpitSnapshotCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Note  string `json:"note"`
		Label string `json:"label"`
		Name  string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	note := firstNonEmpty(body.Note, body.Label, body.Name)

	snap, list, err := createCockpitSnapshot(note)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	emit(fmt.Sprintf("已创建配置快照「%s」（含 %d 项配置文件）", snap.Note, snap.FileCount), "ok")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"snapshot":     snap,
		"snapshots":    list,
		"maxSnapshots": maxCockpitSnapshots,
	})
}

func apiCockpitSnapshotRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID         string `json:"id"`
		SnapshotID string `json:"snapshotId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	id := firstNonEmpty(body.ID, body.SnapshotID)
	restored, errs, list, err := restoreCockpitSnapshot(id)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	emit(fmt.Sprintf("配置备份快照恢复完成（已还原 %d 项配置）", len(restored)), "ok")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":            len(errs) == 0,
		"id":            id,
		"restoredFiles": restored,
		"restoredCount": len(restored),
		"errors":        errs,
		"snapshots":     list,
	})
}

func apiCockpitSnapshotDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID         string `json:"id"`
		SnapshotID string `json:"snapshotId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	id := firstNonEmpty(body.ID, body.SnapshotID)
	undoID, delView, list, err := deleteCockpitSnapshotWithUndo(id)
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
		"undoTtlMs":       snapshotUndoTTL.Milliseconds(),
		"deletedSnapshot": delView,
		"snapshots":       list,
	})
}

func apiCockpitSnapshotUndo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UndoID string `json:"undoId"`
		ID     string `json:"id"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	undoID := firstNonEmpty(body.UndoID, body.ID)
	restoredView, list, err := undoCockpitSnapshotDelete(undoID)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	emit(fmt.Sprintf("已撤销删除并恢复快照「%s」", restoredView.Note), "ok")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"undoId":    undoID,
		"id":        restoredView.ID,
		"snapshot":  restoredView,
		"snapshots": list,
	})
}

func apiCockpitCodexTune(w http.ResponseWriter, r *http.Request) {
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

	tomlPath := filepath.Join(codexHomeDir(), "config.toml")
	nextToml := patchCodexTuneTOML(readFileString(tomlPath), setEffort, effort, setTier, tier)
	if err := atomicWriteFile(tomlPath, []byte(nextToml), 0o600); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "写入 config.toml 失败: " + err.Error()})
		return
	}

	state := readCodexTuneState()
	emit(fmt.Sprintf("Codex 调优已生效：推理强度=%s，服务档位=%s", firstNonEmpty(state.ReasoningEffort, "默认"), firstNonEmpty(state.ServiceTier, "默认")), "ok")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"codexTune": state,
	})
}

func apiCockpitSyncSkill(w http.ResponseWriter, r *http.Request) {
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
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if len(syncedNames) > 0 {
		emit("官方 ohlao-gateway 技能已同步至: "+strings.Join(syncedNames, " / "), "ok")
	}
	json.NewEncoder(w).Encode(map[string]any{
		"ok":           len(errs) == 0,
		"synced":       syncedNames,
		"syncedIds":    syncedIDs,
		"skipped":      skipped,
		"errors":       errs,
		"clientMatrix": scanCockpitClientMatrix(),
	})
}
