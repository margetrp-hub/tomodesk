package installer

import (
	"encoding/json"
	"fmt"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/memory"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---------- 子系统 4：环境与配置整理引擎（统一工作目录 · 全景盘点 · 无损整理） ----------

type tidySubdirStatus struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

type TidyWorkspaceStatus struct {
	Path      string             `json:"path"`
	IsDefault bool               `json:"isDefault"`
	IsPrimary bool               `json:"isPrimary"`
	Exists    bool               `json:"exists"`
	Subdirs   []tidySubdirStatus `json:"subdirs"`
}

type TidyClientInventoryItem struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Group            string `json:"group"`
	CategoryLabel    string `json:"categoryLabel"`
	Installed        bool   `json:"installed"`
	ExecutablePath   string `json:"executablePath,omitempty"`
	ConfigPath       string `json:"configPath,omitempty"`
	ConfigExists     bool   `json:"configExists"`
	Configurable     bool   `json:"configurable"`
	Mode             string `json:"mode"`
	Configured       bool   `json:"configured"`
	KeyAligned       bool   `json:"keyAligned"`
	EffectiveKeyID   string `json:"effectiveKeyId,omitempty"`
	EffectiveKeyMask string `json:"effectiveKeyMask,omitempty"`
	HasBackup        bool   `json:"hasBackup"`
}

type tidyScanSummary struct {
	InstalledCount       int   `json:"installedCount"`
	ConfiguredCount      int   `json:"configuredCount"`
	UnalignedCount       int   `json:"unalignedCount"`
	BackupProtectedCount int   `json:"backupProtectedCount"`
	InstallerCacheBytes  int64 `json:"installerCacheBytes"`
	InstallerCacheFiles  int   `json:"installerCacheFiles"`
	ExpiredStashBytes    int64 `json:"expiredStashBytes"`
	ExpiredStashCount    int   `json:"expiredStashCount"`
	ClientHealthBytes    int64 `json:"clientHealthBytes"`
	ClientHealthFiles    int   `json:"clientHealthFiles"`
	WorkspaceCount       int   `json:"workspaceCount"`
	ReclaimableBytes     int64 `json:"reclaimableBytes"`
	EnvConflictCount     int   `json:"envConflictCount"`
}

func buildSingleTidyWorkspaceStatus(wsDir string, isDef, isPrimary bool) TidyWorkspaceStatus {
	st, err := os.Stat(wsDir)
	wsExists := err == nil && st.IsDir()

	specs := []struct {
		name  string
		label string
	}{
		{"projects", "项目代码目录"},
		{"chats", "对话与文档目录"},
		{"downloads", "安装包与手机端下载"},
	}
	subs := make([]tidySubdirStatus, 0, len(specs))
	for _, sp := range specs {
		p := filepath.Join(wsDir, sp.name)
		pst, perr := os.Stat(p)
		subs = append(subs, tidySubdirStatus{
			Name:   sp.name,
			Label:  sp.label,
			Path:   p,
			Exists: perr == nil && pst.IsDir(),
		})
	}
	return TidyWorkspaceStatus{
		Path:      wsDir,
		IsDefault: isDef,
		IsPrimary: isPrimary,
		Exists:    wsExists,
		Subdirs:   subs,
	}
}

func buildTidyWorkspaceStatus() TidyWorkspaceStatus {
	wsDir, isDef, _ := LoadUnifiedWorkspacePrefs()
	return buildSingleTidyWorkspaceStatus(wsDir, isDef, true)
}

func buildTidyWorkspacesStatus() []TidyWorkspaceStatus {
	primary, isDef, extras := LoadUnifiedWorkspacePrefs()
	out := make([]TidyWorkspaceStatus, 0, 1+len(extras))
	out = append(out, buildSingleTidyWorkspaceStatus(primary, isDef, true))
	for _, ex := range extras {
		out = append(out, buildSingleTidyWorkspaceStatus(ex, false, false))
	}
	return out
}

func resolveRecommendedGroupKeyForPlatform(platformID string, keys []coresettings.KeyEntry, boundMap map[string]string, curID string) (coresettings.KeyEntry, bool) {
	if bid := strings.TrimSpace(boundMap[platformID]); bid != "" {
		for _, k := range keys {
			if k.ID == bid && strings.TrimSpace(k.Key) != "" {
				return k, true
			}
		}
	}
	if meta, ok := platforms.FindPlatformMeta(platformID); ok {
		reqGrp, _ := platforms.RequiredGroupForPlatform(meta)
		if reqGrp != "" && reqGrp != "multi" {
			for _, k := range keys {
				if strings.TrimSpace(k.Key) == "" {
					continue
				}
				if platforms.NormalizeSub2APIGroupPlatform(k.GroupPlatform) == reqGrp {
					return k, true
				}
			}
		}
	}
	for _, k := range keys {
		if k.ID == curID && strings.TrimSpace(k.Key) != "" {
			return k, true
		}
	}
	for _, k := range keys {
		if strings.TrimSpace(k.Key) != "" {
			return k, true
		}
	}
	return coresettings.KeyEntry{}, false
}

func hasRunningBootstrapJob() bool {
	BootstrapJobsMu.Lock()
	defer BootstrapJobsMu.Unlock()
	for _, id := range BootstrapJobsOrd {
		if j := BootstrapJobsMap[id]; j != nil && j.Status == "running" {
			return true
		}
	}
	return false
}

func inspectInstallerCache() (totalBytes int64, fileCount int) {
	dlDir := bootstrapDownloadCacheDir()
	if st, err := os.Lstat(dlDir); err != nil || st.Mode()&os.ModeSymlink != 0 {
		return 0, 0
	}
	entries, err := os.ReadDir(dlDir)
	if err != nil {
		return 0, 0
	}
	jobRunning := hasRunningBootstrapJob()
	now := time.Now()
	for _, ent := range entries {
		if ent.IsDir() || ent.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, ierr := ent.Info()
		if ierr != nil {
			continue
		}
		if jobRunning && strings.HasSuffix(strings.ToLower(ent.Name()), ".part") && now.Sub(info.ModTime()) < 30*time.Minute {
			continue
		}
		totalBytes += info.Size()
		fileCount++
	}
	return totalBytes, fileCount
}

func inspectExpiredStashes(now time.Time) (totalBytes int64, itemCount int) {
	if deps.InspectExpiredProfileStashes != nil {
		b, c := deps.InspectExpiredProfileStashes(now)
		totalBytes += b
		itemCount += c
	}
	rtRoot := managedRuntimeRoot()
	if rtEntries, err := os.ReadDir(rtRoot); err == nil {
		for _, ent := range rtEntries {
			if !ent.IsDir() || !strings.HasPrefix(ent.Name(), "node.staging-") {
				continue
			}
			if info, ierr := ent.Info(); ierr == nil && now.Sub(info.ModTime()) > time.Hour {
				totalBytes += computeDirSizeBytes(filepath.Join(rtRoot, ent.Name()), 4)
				itemCount++
			}
		}
	}
	return totalBytes, itemCount
}

func computeDirSizeBytes(root string, maxDepth int) int64 {
	if maxDepth < 0 {
		return 0
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	var sum int64
	for _, ent := range entries {
		if ent.Type()&os.ModeSymlink != 0 {
			continue
		}
		full := filepath.Join(root, ent.Name())
		if ent.IsDir() {
			sum += computeDirSizeBytes(full, maxDepth-1)
		} else if info, ierr := ent.Info(); ierr == nil {
			sum += info.Size()
		}
	}
	return sum
}

func isBatchQuietSyncPlatform(platformID string) bool {
	if platformID == "cherry" {
		return false
	}
	if platformID == "magpie" && platforms.FindMagpieCLI() == "" {
		return false
	}
	return true
}

func collectTidyScanPayload() map[string]any {
	s := host.SettingsSnapshot()
	curID := s.CurrentID
	keys := s.Keys
	boundCopy := map[string]string{}
	for k, v := range s.PlatformKeys {
		boundCopy[k] = v
	}

	var defKey coresettings.KeyEntry
	hasDefKey := false
	for _, k := range keys {
		if k.ID == curID || (curID == "" && !hasDefKey) {
			defKey = k
			hasDefKey = strings.TrimSpace(k.Key) != ""
			if curID == "" {
				curID = k.ID
			}
		}
	}

	pStates := platforms.CollectPlatformsState()
	clients := make([]TidyClientInventoryItem, 0, len(pStates)+4)
	seenPaths := map[string]bool{}
	var summary tidyScanSummary

	for _, p := range pStates {
		exe := p.ExecutablePath
		if exe == "" {
			exe = DetectBootstrapAppExecutable(p.ID)
		}
		if exe != "" && p.ID != "roo-code" {
			seenPaths[strings.ToLower(filepath.Clean(exe))] = true
		}
		installed := p.Installed || exe != ""
		cfgExists := p.ConfigPath != "" && fsutil.Exists(p.ConfigPath)
		canBatchSync := isBatchQuietSyncPlatform(p.ID)
		aligned := false
		if installed {
			summary.InstalledCount++
			if p.Configured {
				summary.ConfiguredCount++
			}
			if p.HasBackup {
				summary.BackupProtectedCount++
			}
			recKey, hasRecKey := resolveRecommendedGroupKeyForPlatform(p.ID, keys, boundCopy, curID)
			if p.Configured && p.Mode == "gateway" && (!hasRecKey || p.EffectiveKeyID == recKey.ID) {
				aligned = true
			} else if !canBatchSync {
				aligned = p.Configured
			} else if hasRecKey {
				summary.UnalignedCount++
			}
		}
		catLabel := p.CategoryLabel
		if catLabel == "" {
			switch p.Group {
			case "chat":
				catLabel = "桌面对话"
			case "desktop":
				catLabel = "图形编程"
			default:
				catLabel = "终端工具"
			}
		}
		clients = append(clients, TidyClientInventoryItem{
			ID:               p.ID,
			Name:             p.Name,
			Group:            p.Group,
			CategoryLabel:    catLabel,
			Installed:        installed,
			ExecutablePath:   exe,
			ConfigPath:       p.ConfigPath,
			ConfigExists:     cfgExists,
			Configurable:     canBatchSync,
			Mode:             p.Mode,
			Configured:       p.Configured,
			KeyAligned:       aligned,
			EffectiveKeyID:   p.EffectiveKeyID,
			EffectiveKeyMask: p.EffectiveKeyMask,
			HasBackup:        p.HasBackup,
		})
	}

	// 附加展示本机已安装且尚未在上面计入的独立图形桌面客户端（防重复计数）
	for _, extraID := range []string{"claude-desktop", "opencode-desktop", "codex-desktop", "cursor", "vscode"} {
		exe := DetectBootstrapAppExecutable(extraID)
		if exe == "" {
			continue
		}
		normExe := strings.ToLower(filepath.Clean(exe))
		if seenPaths[normExe] {
			continue
		}
		seenPaths[normExe] = true
		meta, ok := LookupBootstrapCatalogItem(extraID)
		if !ok {
			continue
		}
		summary.InstalledCount++
		clients = append(clients, TidyClientInventoryItem{
			ID:             meta.AppID,
			Name:           meta.Name,
			Group:          "desktop",
			CategoryLabel:  "图形编程",
			Installed:      true,
			ExecutablePath: exe,
			Configurable:   false,
			Mode:           "standalone",
			Configured:     isBootstrapAppConfigured(meta),
			KeyAligned:     true,
		})
	}

	cacheBytes, cacheFiles := inspectInstallerCache()
	stashBytes, stashCount := inspectExpiredStashes(time.Now())
	envConflictCount := 0
	if deps.CountEnvConflicts != nil {
		envConflictCount = deps.CountEnvConflicts()
	}
	healthItems, healthCands, healthClients := memory.ScanMemoryHealthCandidates()
	var healthBytes int64
	for _, c := range healthCands {
		healthBytes += c.Size
	}
	workspaces := buildTidyWorkspacesStatus()

	summary.InstallerCacheBytes = cacheBytes
	summary.InstallerCacheFiles = cacheFiles
	summary.ExpiredStashBytes = stashBytes
	summary.ExpiredStashCount = stashCount
	summary.ClientHealthBytes = healthBytes
	summary.ClientHealthFiles = len(healthCands)
	summary.WorkspaceCount = len(workspaces)
	summary.ReclaimableBytes = cacheBytes + stashBytes + healthBytes
	summary.EnvConflictCount = envConflictCount

	_, _, _, nodeOK := resolveUsableNodeBinary()
	rtRoot := managedRuntimeRoot()
	var extraSessionDirs []string
	if deps.ConfiguredExtraSessionDirs != nil {
		extraSessionDirs = deps.ConfiguredExtraSessionDirs()
	}
	if extraSessionDirs == nil {
		extraSessionDirs = []string{}
	}

	return map[string]any{
		"ok":               true,
		"workspace":        workspaces[0],
		"workspaces":       workspaces,
		"extraSessionDirs": extraSessionDirs,
		"clientHealth": map[string]any{
			"items":      healthItems,
			"clients":    healthClients,
			"totalFiles": len(healthCands),
			"totalBytes": healthBytes,
		},
		"defaultKey": map[string]any{
			"configured": hasDefKey,
			"id":         defKey.ID,
			"label":      textutil.FirstNonEmpty(defKey.Label, "默认密钥"),
			"mask":       ternaryStr(hasDefKey, textutil.MaskKey(defKey.Key), ""),
		},
		"managedRuntime": map[string]any{
			"rootDir":       rtRoot,
			"nodeDir":       ManagedPortableNodeDir(),
			"npmGlobalDir":  managedNpmGlobalDir(),
			"nodeInstalled": nodeOK,
			"sizeBytes":     computeDirSizeBytes(rtRoot, 3),
		},
		"clients": clients,
		"summary": summary,
	}
}

// apiTidyScan GET /api/tidy/scan
func HandleTidyScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 GET 请求"})
		return
	}
	writeBootstrapJSON(w, http.StatusOK, collectTidyScanPayload())
}

// apiTidyWorkspace POST /api/tidy/workspace
func HandleTidyWorkspace(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		Action       string `json:"action"` // "" | "add" | "remove" | "setPrimary" | "open"
		Path         string `json:"path"`
		WorkspaceDir string `json:"workspaceDir"`
		ResetDefault bool   `json:"resetDefault"`
		InitSubdirs  *bool  `json:"initSubdirs"`
		OpenFolder   bool   `json:"openFolder"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}

	tidyMu.Lock()
	defer tidyMu.Unlock()

	act := strings.ToLower(strings.TrimSpace(req.Action))
	rawPath := textutil.FirstNonEmpty(strings.TrimSpace(req.Path), strings.TrimSpace(req.WorkspaceDir))
	primary, isDef, extras := LoadUnifiedWorkspacePrefs()
	persistedPrimary := ""
	if !isDef {
		persistedPrimary = primary
	}

	var openTarget string

	switch act {
	case "add":
		clean, err := validateCustomWorkspaceDirInput(rawPath)
		if err != nil {
			writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if !strings.EqualFold(filepath.Clean(primary), clean) {
			extras = append(extras, clean)
		}
		if err := saveUnifiedWorkspacePrefs(persistedPrimary, extras); err != nil {
			writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if req.InitSubdirs == nil || *req.InitSubdirs {
			if err := initUnifiedWorkspaceStructure(clean); err != nil {
				writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		openTarget = clean
	case "remove":
		target := filepath.Clean(rawPath)
		nextExtras := make([]string, 0, len(extras))
		for _, ex := range extras {
			if strings.EqualFold(filepath.Clean(ex), target) {
				continue
			}
			nextExtras = append(nextExtras, ex)
		}
		if err := saveUnifiedWorkspacePrefs(persistedPrimary, nextExtras); err != nil {
			writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
	case "setprimary":
		clean, err := validateCustomWorkspaceDirInput(rawPath)
		if err != nil {
			writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		nextExtras := make([]string, 0, len(extras)+1)
		if !strings.EqualFold(filepath.Clean(primary), clean) {
			nextExtras = append(nextExtras, primary)
		}
		for _, ex := range extras {
			if !strings.EqualFold(filepath.Clean(ex), clean) {
				nextExtras = append(nextExtras, ex)
			}
		}
		if err := saveUnifiedWorkspacePrefs(clean, nextExtras); err != nil {
			writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		openTarget = clean
	case "open":
		target := primary
		if rawPath != "" {
			clean, err := validateCustomWorkspaceDirInput(rawPath)
			if err != nil {
				writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			target = clean
		}
		if req.InitSubdirs == nil || *req.InitSubdirs {
			if err := initUnifiedWorkspaceStructure(target); err != nil {
				writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		if !textutil.IsRunningUnderGoTest() {
			host.OpenFolder(target)
		}
	default:
		if req.ResetDefault {
			if err := saveUnifiedWorkspacePrefs("", extras); err != nil {
				writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		} else if rawPath != "" {
			clean, err := validateCustomWorkspaceDirInput(rawPath)
			if err != nil {
				writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			if err := saveUnifiedWorkspacePrefs(clean, extras); err != nil {
				writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		wsDir, _ := ResolveUnifiedWorkspaceDir()
		shouldInit := req.InitSubdirs == nil || *req.InitSubdirs
		if shouldInit || req.OpenFolder {
			if err := initUnifiedWorkspaceStructure(wsDir); err != nil {
				writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		openTarget = wsDir
	}

	if req.OpenFolder && act != "open" && openTarget != "" && !textutil.IsRunningUnderGoTest() {
		host.OpenFolder(openTarget)
	}

	workspaces := buildTidyWorkspacesStatus()
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"workspace":  workspaces[0],
		"workspaces": workspaces,
	})
}

// apiTidyApply POST /api/tidy/apply
// 安全无损整理：绝不触碰任何用户会话记录、源码或 .bak-ohlao 备份文件
func HandleTidyApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		InitWorkspace         bool     `json:"initWorkspace"`
		UnifyKeys             bool     `json:"unifyKeys"`
		AlignByGroup          bool     `json:"alignByGroup"`
		TargetClients         []string `json:"targetClients,omitempty"`
		CleanInstallerCache   bool     `json:"cleanInstallerCache"`
		PruneExpiredStashes   bool     `json:"pruneExpiredStashes"`
		CleanClientHealth     bool     `json:"cleanClientHealth"`
		CleanHealthCategories []string `json:"cleanHealthCategories,omitempty"`
		CleanHealthClients    []string `json:"cleanHealthClients,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}

	tidyMu.Lock()
	defer tidyMu.Unlock()

	var actions []string
	var unifiedPlatforms []string
	var errs []string
	var reclaimedBytes int64

	if req.InitWorkspace {
		primary, _, extras := LoadUnifiedWorkspacePrefs()
		allWS := append([]string{primary}, extras...)
		okWS := 0
		for _, wsDir := range allWS {
			if err := initUnifiedWorkspaceStructure(wsDir); err != nil {
				errs = append(errs, fmt.Sprintf("初始化工作目录 %s 失败: %s", wsDir, err.Error()))
			} else {
				okWS++
			}
		}
		if okWS > 0 {
			actions = append(actions, fmt.Sprintf("已整理并初始化 %d 个工作目录", okWS))
		}
	}

	targetSet := map[string]bool{}
	for _, cid := range req.TargetClients {
		if norm := platforms.NormalizePlatformAlias(cid); norm != "" {
			targetSet[norm] = true
		}
	}

	if req.AlignByGroup {
		s := host.SettingsSnapshot()
		keysCopy := s.Keys
		curID := s.CurrentID
		boundCopy := map[string]string{}
		for k, v := range s.PlatformKeys {
			boundCopy[k] = v
		}

		pStates := platforms.CollectPlatformsState()
		for _, p := range pStates {
			if len(targetSet) > 0 && !targetSet[p.ID] {
				continue
			}
			if !isBatchQuietSyncPlatform(p.ID) {
				continue
			}
			exe := p.ExecutablePath
			if exe == "" {
				exe = DetectBootstrapAppExecutable(p.ID)
			}
			if !p.Installed && exe == "" {
				continue
			}
			recKey, hasRec := resolveRecommendedGroupKeyForPlatform(p.ID, keysCopy, boundCopy, curID)
			if !hasRec {
				continue
			}
			var prevBound string
			var hadPrev bool
			host.UpdateSettings(func(c *coresettings.Settings) {
				if c.PlatformKeys == nil {
					c.PlatformKeys = map[string]string{}
				}
				prevBound, hadPrev = c.PlatformKeys[p.ID]
				c.PlatformKeys[p.ID] = recKey.ID
			})

			if err := TidySyncSinglePlatformQuiet(p.ID); err != nil {
				host.UpdateSettings(func(c *coresettings.Settings) {
					if hadPrev {
						c.PlatformKeys[p.ID] = prevBound
					} else {
						delete(c.PlatformKeys, p.ID)
					}
				})
				errs = append(errs, fmt.Sprintf("%s: %s", p.Name, ScrubBootstrapSecret(err.Error(), "")))
				continue
			}
			unifiedPlatforms = append(unifiedPlatforms, p.Name)
		}
		host.SaveSettings()
		if len(unifiedPlatforms) > 0 {
			actions = append(actions, fmt.Sprintf("已按分组对齐 %d 个已安装客户端", len(unifiedPlatforms)))
		}
	} else if req.UnifyKeys {
		if strings.TrimSpace(host.CurrentKey()) == "" {
			errs = append(errs, "尚未设置默认密钥，无法执行统一对齐")
		} else {
			pStates := platforms.CollectPlatformsState()
			for _, p := range pStates {
				if len(targetSet) > 0 && !targetSet[p.ID] {
					continue
				}
				// 批量静默整理跳过仅支持外部协议弹窗的客户端（cherry 及无 CLI 的 magpie）
				if !isBatchQuietSyncPlatform(p.ID) {
					continue
				}
				exe := p.ExecutablePath
				if exe == "" {
					exe = DetectBootstrapAppExecutable(p.ID)
				}
				if !p.Installed && exe == "" {
					continue
				}

				var prevBound string
				var hadPrev bool
				host.UpdateSettings(func(c *coresettings.Settings) {
					if c.PlatformKeys != nil {
						prevBound, hadPrev = c.PlatformKeys[p.ID]
						delete(c.PlatformKeys, p.ID)
					}
				})

				if err := TidySyncSinglePlatformQuiet(p.ID); err != nil {
					if hadPrev {
						host.UpdateSettings(func(c *coresettings.Settings) {
							if c.PlatformKeys == nil {
								c.PlatformKeys = map[string]string{}
							}
							c.PlatformKeys[p.ID] = prevBound
						})
					}
					errs = append(errs, fmt.Sprintf("%s: %s", p.Name, ScrubBootstrapSecret(err.Error(), "")))
					continue
				}
				unifiedPlatforms = append(unifiedPlatforms, p.Name)
			}
			host.SaveSettings()
			if len(unifiedPlatforms) > 0 {
				actions = append(actions, fmt.Sprintf("已将 %d 个已安装客户端对齐至当前默认密钥", len(unifiedPlatforms)))
			}
		}
	}

	if req.CleanInstallerCache {
		removedBytes, removedFiles := cleanBootstrapDownloadCacheSafe()
		reclaimedBytes += removedBytes
		actions = append(actions, fmt.Sprintf("已清理安装包缓存 %d 项", removedFiles))
	}

	if req.PruneExpiredStashes {
		removedBytes, removedCount := pruneExpiredTempStashesSafe(time.Now())
		reclaimedBytes += removedBytes
		actions = append(actions, fmt.Sprintf("已清理过期临时暂存 %d 项", removedCount))
	}

	if req.CleanClientHealth {
		cats := req.CleanHealthCategories
		if len(cats) == 0 {
			cats = []string{"temp_files", "stale_backups", "large_logs"}
		}
		cleanedFiles, freedHealth := memory.CleanMemoryHealthCandidatesSafe(cats, req.CleanHealthClients)
		reclaimedBytes += freedHealth
		actions = append(actions, fmt.Sprintf("已清理多端缓存与过期备份 %d 项", cleanedFiles))
	}

	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":               len(errs) == 0,
		"actions":          actions,
		"unifiedPlatforms": unifiedPlatforms,
		"reclaimedBytes":   reclaimedBytes,
		"errors":           errs,
		"scan":             collectTidyScanPayload(),
	})
}

func cleanBootstrapDownloadCacheSafe() (reclaimed int64, count int) {
	dlClean := filepath.Clean(bootstrapDownloadCacheDir())
	if st, err := os.Lstat(dlClean); err != nil || st.Mode()&os.ModeSymlink != 0 {
		return 0, 0
	}
	entries, err := os.ReadDir(dlClean)
	if err != nil {
		return 0, 0
	}
	jobRunning := hasRunningBootstrapJob()
	now := time.Now()
	for _, ent := range entries {
		if ent.IsDir() || ent.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := ent.Name()
		if jobRunning && strings.HasSuffix(strings.ToLower(name), ".part") {
			if info, ierr := ent.Info(); ierr == nil && now.Sub(info.ModTime()) < 30*time.Minute {
				continue
			}
		}
		full := filepath.Clean(filepath.Join(dlClean, name))
		if filepath.Dir(full) != dlClean {
			continue
		}
		var sz int64
		if info, ierr := ent.Info(); ierr == nil {
			sz = info.Size()
		}
		if err := os.Remove(full); err == nil {
			reclaimed += sz
			count++
		}
	}
	return reclaimed, count
}

func pruneExpiredTempStashesSafe(now time.Time) (reclaimed int64, count int) {
	if deps.PruneExpiredProfileStashes != nil {
		b, c := deps.PruneExpiredProfileStashes(now)
		reclaimed += b
		count += c
	}

	if bootstrapNodeMu.TryLock() {
		rtClean := filepath.Clean(managedRuntimeRoot())
		if entries, err := os.ReadDir(rtClean); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 || !strings.HasPrefix(ent.Name(), "node.staging-") {
					continue
				}
				info, ierr := ent.Info()
				if ierr != nil || now.Sub(info.ModTime()) <= time.Hour {
					continue
				}
				full := filepath.Clean(filepath.Join(rtClean, ent.Name()))
				if filepath.Dir(full) == rtClean {
					sz := computeDirSizeBytes(full, 4)
					if os.RemoveAll(full) == nil {
						reclaimed += sz
						count++
					}
				}
			}
		}
		bootstrapNodeMu.Unlock()
	}
	return reclaimed, count
}

// SortedBootstrapAppIDs 返回按字母序排列的全部白名单客户端 ID
func SortedBootstrapAppIDs() []string {
	ids := make([]string, 0, len(BootstrapCatalogTemplate))
	for _, it := range BootstrapCatalogTemplate {
		ids = append(ids, it.AppID)
	}
	sort.Strings(ids)
	return ids
}
