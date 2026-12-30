package selfupdate

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

// AssetSpec describes one downloadable release binary and its SHA-256 digest.
type AssetSpec struct {
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Bytes    int64  `json:"bytes"`
	SHA256   string `json:"sha256"`
}

// Manifest matches latest.json published by TomoDesk / OHLAO update endpoints.
type Manifest struct {
	Version    string               `json:"version"`
	ReleasedAt string               `json:"releasedAt"`
	Changelog  []string             `json:"changelog"`
	ReleaseURL string               `json:"releaseUrl"`
	Assets     map[string]AssetSpec `json:"assets"`
}

// Config injects edition version, update manifest URL, and graceful shutdown hooks.
type Config struct {
	CurrentVersion func() string
	UpdateURL      func() string
	HomeURL        func() string
	CLIBinaryName  func() string
	EmitLog        func(text, kind string)
	EmitDone       func()
	BeforeRelaunch func()
}

// Manager handles version comparison, SHA-256 verified hot-swap staging, and HTTP update routes.
type Manager struct {
	cfg     Config
	mu      sync.Mutex
	running bool
	ver     string
	exe     string
	cliUp   bool
}

func NewManager(cfg Config) *Manager {
	return &Manager{cfg: cfg}
}

// TauriStagedResult describes a verified Tauri 2 update staged on disk
// for atomic swap & relaunch by the Rust shell.
type TauriStagedResult struct {
	Kind          string `json:"kind"` // "portable" | "nsis"
	NewVersion    string `json:"newVersion"`
	StagingDir    string `json:"stagingDir"`
	ShellPath     string `json:"shellPath,omitempty"`
	CorePath      string `json:"corePath,omitempty"`
	InstallerPath string `json:"installerPath,omitempty"`
	CLIUpgraded   bool   `json:"cliUpgraded,omitempty"`
}

// IsTauriShellMode reports whether the Go core was spawned as a sidecar by the Rust Tauri 2 shell.
func IsTauriShellMode() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("OHLAO_SHELL_KIND")), "tauri")
}

// TauriShellExePath returns the parent Rust shell executable path injected by the Tauri host.
func TauriShellExePath() string {
	return strings.TrimSpace(os.Getenv("OHLAO_SHELL_EXE"))
}

// ResolveTauriAsset picks the preferred Tauri 2 update asset for the current OS/arch.
// Prefers atomic portable zip (updates both shell + core cleanly in user-writable dir),
// falling back to NSIS installer when only installer is published.
func ResolveTauriAsset(man *Manifest) (assetKey string, kind string, asset AssetSpec, ok bool) {
	if man == nil || len(man.Assets) == 0 {
		return "", "", AssetSpec{}, false
	}
	prefix := runtime.GOOS + "-" + runtime.GOARCH
	candidates := []struct {
		key  string
		kind string
	}{
		{prefix + "-tauri-portable", "portable"},
		{prefix + "-tauri-nsis", "nsis"},
	}
	for _, c := range candidates {
		if spec, found := man.Assets[c.key]; found &&
			strings.TrimSpace(spec.URL) != "" &&
			len(strings.TrimSpace(spec.SHA256)) == 64 {
			return c.key, c.kind, spec, true
		}
	}
	return "", "", AssetSpec{}, false
}

func CleanupOldBinaryArtifacts(exePath string) {
	if strings.TrimSpace(exePath) == "" {
		return
	}
	_ = os.Remove(exePath + ".old")
	_ = os.Remove(exePath + ".new")
	dir := filepath.Dir(exePath)
	prefix := strings.ToLower(filepath.Base(exePath) + ".old.")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			if strings.HasPrefix(ent.Name(), ".update-staging-") {
				if info, ierr := ent.Info(); ierr == nil && time.Since(info.ModTime()) > time.Hour {
					_ = os.RemoveAll(filepath.Join(dir, ent.Name()))
				}
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(ent.Name()), prefix) {
			_ = os.Remove(filepath.Join(dir, ent.Name()))
		}
	}
}

func CleanupOldSelfUpgradeBinary() {
	exe, err := os.Executable()
	if err == nil && exe != "" {
		CleanupOldBinaryArtifacts(exe)
	}
	if shellExe := TauriShellExePath(); shellExe != "" {
		CleanupOldBinaryArtifacts(shellExe)
	}
	if runtime.GOOS == "windows" {
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			CleanupOldBinaryArtifacts(filepath.Join(localApp, "OHLAO", "bin", "ohlao.exe"))
		}
	}
}

func CompareSemverSimple(cur, remote string) int {
	parse := func(v string) [3]int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if idx := strings.IndexAny(v, "-+"); idx >= 0 {
			v = v[:idx]
		}
		parts := strings.Split(v, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			out[i], _ = strconv.Atoi(parts[i])
		}
		return out
	}
	a, b := parse(cur), parse(remote)
	for i := 0; i < 3; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}

func ResolveProtocolTargetExe(exe string) string {
	trimmed := strings.TrimSpace(exe)
	if trimmed == "" {
		return trimmed
	}
	if strings.EqualFold(filepath.Base(trimmed), "ohlao.exe") {
		guiSibling := filepath.Join(filepath.Dir(trimmed), "OHLAO 助手.exe")
		if st, err := os.Stat(guiSibling); err == nil && !st.IsDir() {
			return guiSibling
		}
	}
	return trimmed
}

func PlatformAssetKeyForExe(exePath string) (string, bool) {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(exePath)))
	if runtime.GOOS == "windows" && (base == "ohlao.exe" || strings.HasPrefix(base, "ohlao-v")) {
		return "windows-" + runtime.GOARCH + "-cli", true
	}
	return runtime.GOOS + "-" + runtime.GOARCH, false
}

func CurrentPlatformAssetKey() string {
	exe, _ := os.Executable()
	k, _ := PlatformAssetKeyForExe(exe)
	return k
}

func (m *Manager) curVersion() string {
	if m.cfg.CurrentVersion != nil {
		return m.cfg.CurrentVersion()
	}
	return ""
}

func (m *Manager) updateURL() string {
	if m.cfg.UpdateURL != nil {
		return strings.TrimSpace(m.cfg.UpdateURL())
	}
	return ""
}

func (m *Manager) FetchManifest() (*Manifest, error) {
	u := m.updateURL()
	if u == "" {
		return nil, nil
	}
	client := &http.Client{Timeout: 8 * time.Second}
	req, err := http.NewRequest("GET", fmt.Sprintf("%s?_cb=%d", u, time.Now().Unix()/60), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil, err
	}
	var man Manifest
	if err := json.Unmarshal(body, &man); err != nil {
		return nil, err
	}
	return &man, nil
}

func (m *Manager) GetStagedState() (ver, exe string, cliUpgraded bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ver, m.exe, m.cliUp
}

func (m *Manager) StageUpgrade(man *Manifest) (newVer string, exePath string, cliUpgraded bool, alreadyStaged bool, err error) {
	if man == nil {
		return "", "", false, false, fmt.Errorf("更新清单为空")
	}
	newVer = strings.TrimPrefix(strings.TrimSpace(man.Version), "v")
	if newVer == "" || CompareSemverSimple(m.curVersion(), newVer) >= 0 {
		return newVer, "", false, false, nil
	}

	m.mu.Lock()
	if m.ver != "" && CompareSemverSimple(m.ver, newVer) >= 0 && m.exe != "" {
		v, e, c := m.ver, m.exe, m.cliUp
		m.mu.Unlock()
		return v, e, c, true, nil
	}
	if m.running {
		m.mu.Unlock()
		return newVer, "", false, false, fmt.Errorf("后台正在自动同步新版本 v%s，请稍候", newVer)
	}
	m.running = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.running = false
		m.mu.Unlock()
	}()

	exePath, err = os.Executable()
	if err != nil || exePath == "" {
		return newVer, "", false, false, fmt.Errorf("无法定位当前程序路径")
	}
	lowerExe := strings.ToLower(exePath)
	if textutil.IsRunningUnderGoTest() || strings.HasSuffix(lowerExe, ".test.exe") || strings.Contains(lowerExe, `\go-build`) {
		return newVer, exePath, false, false, fmt.Errorf("开发/测试临时二进制跳过自动覆盖")
	}

	platKey, isWinCLI := PlatformAssetKeyForExe(exePath)
	asset, ok := man.Assets[platKey]
	if !ok || strings.TrimSpace(asset.URL) == "" || len(strings.TrimSpace(asset.SHA256)) != 64 {
		if isWinCLI {
			cliBin := "tomo.exe"
			if m.cfg.CLIBinaryName != nil && strings.TrimSpace(m.cfg.CLIBinaryName()) != "" {
				cliBin = strings.TrimSpace(m.cfg.CLIBinaryName()) + ".exe"
			}
			origin := ""
			if m.cfg.HomeURL != nil {
				origin = strings.TrimRight(strings.TrimSpace(m.cfg.HomeURL()), "/")
			}
			if origin == "" {
				if u, uerr := neturl.Parse(m.updateURL()); uerr == nil && u.Scheme != "" && u.Host != "" {
					origin = u.Scheme + "://" + u.Host
				}
			}
			if origin != "" {
				return newVer, exePath, false, false, fmt.Errorf("当前运行的是命令行版 %s，请在 PowerShell 执行 irm %s/install.ps1 | iex 升级 CLI", cliBin, origin)
			}
			return newVer, exePath, false, false, fmt.Errorf("当前运行的是命令行版 %s，请重新运行安装脚本升级 CLI", cliBin)
		}
		return newVer, exePath, false, false, fmt.Errorf("当前平台暂无在线热更包")
	}
	baseU, err1 := neturl.Parse(m.updateURL())
	dlU, err2 := neturl.Parse(asset.URL)
	if err1 != nil || err2 != nil || dlU.Scheme != "https" || !strings.EqualFold(baseU.Host, dlU.Host) {
		return newVer, exePath, false, false, fmt.Errorf("更新包域名校验未通过")
	}

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Get(asset.URL)
	if err != nil {
		return newVer, exePath, false, false, fmt.Errorf("下载更新包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return newVer, exePath, false, false, fmt.Errorf("下载返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024*1024))
	if err != nil {
		return newVer, exePath, false, false, fmt.Errorf("读取更新包失败")
	}
	sum := sha256.Sum256(data)
	gotSha := hex.EncodeToString(sum[:])
	if !strings.EqualFold(gotSha, strings.TrimSpace(asset.SHA256)) {
		return newVer, exePath, false, false, fmt.Errorf("SHA-256 完整性校验失败，已拒绝替换")
	}

	stamp := time.Now().Unix()
	tmpPath := fmt.Sprintf("%s.new.%d", exePath, stamp)
	oldPath := fmt.Sprintf("%s.old.%d", exePath, stamp)
	_ = os.Remove(tmpPath)
	if err := os.WriteFile(tmpPath, data, 0o755); err != nil {
		return newVer, exePath, false, false, fmt.Errorf("写入新版本失败: %w", err)
	}
	if err := os.Rename(exePath, oldPath); err != nil {
		_ = os.Remove(tmpPath)
		return newVer, exePath, false, false, fmt.Errorf("备份旧版本失败: %w", err)
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Rename(oldPath, exePath)
		_ = os.Remove(tmpPath)
		return newVer, exePath, false, false, fmt.Errorf("替换新版本失败: %w", err)
	}

	if runtime.GOOS == "windows" && !isWinCLI {
		cliUpgraded = syncUpgradeWindowsCLIBestEffort(man, baseU, exePath)
	}

	m.mu.Lock()
	m.ver = newVer
	m.exe = exePath
	m.cliUp = cliUpgraded
	m.mu.Unlock()
	return newVer, exePath, cliUpgraded, false, nil
}

func (m *Manager) TriggerBackgroundAutoStage(man *Manifest) {
	if man == nil || textutil.IsRunningUnderGoTest() {
		return
	}
	latestVer := strings.TrimPrefix(strings.TrimSpace(man.Version), "v")
	if latestVer == "" || CompareSemverSimple(m.curVersion(), latestVer) >= 0 {
		return
	}
	stagedVer, _, _ := m.GetStagedState()
	if stagedVer != "" && CompareSemverSimple(stagedVer, latestVer) >= 0 {
		return
	}
	go func(cp Manifest) {
		newVer, _, cliUpgraded, already, err := m.StageUpgrade(&cp)
		if err != nil || already || newVer == "" {
			return
		}
		note := fmt.Sprintf("已自动同步新版本 v%s 到本机（点右上角「重启生效」或下次打开即可直接启用）", newVer)
		if cliUpgraded {
			note = fmt.Sprintf("已自动同步新版本 v%s（桌面端 + CLI 已就绪，点右上角「重启生效」即可秒切）", newVer)
		}
		if m.cfg.EmitLog != nil {
			m.cfg.EmitLog(note, "ok")
		}
		if m.cfg.EmitDone != nil {
			m.cfg.EmitDone()
		}
	}(*man)
}

func (m *Manager) StartBackgroundLoop() {
	if textutil.IsRunningUnderGoTest() || m.updateURL() == "" {
		return
	}
	runOnce := func() {
		man, err := m.FetchManifest()
		if err != nil || man == nil {
			return
		}
		m.TriggerBackgroundAutoStage(man)
	}
	time.Sleep(8 * time.Second)
	runOnce()
	tk := time.NewTicker(15 * time.Minute)
	defer tk.Stop()
	for range tk.C {
		runOnce()
	}
}

func (m *Manager) HandleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	curVer := m.curVersion()
	if m.updateURL() == "" {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":              true,
			"enabled":         false,
			"currentVersion":  curVer,
			"updateAvailable": false,
			"hasUpdate":       false,
			"autoSyncEnabled": true,
		})
		return
	}
	man, err := m.FetchManifest()
	if err != nil || man == nil {
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":              false,
			"enabled":         true,
			"currentVersion":  curVer,
			"updateAvailable": false,
			"hasUpdate":       false,
			"autoSyncEnabled": true,
			"error":           errMsg,
		})
		return
	}
	latestVer := strings.TrimPrefix(strings.TrimSpace(man.Version), "v")
	newer := CompareSemverSimple(curVer, latestVer) < 0
	tauriMode := IsTauriShellMode()
	shellKind := "legacy"
	platKey := CurrentPlatformAssetKey()
	assetKind := "single-exe"
	canSelf := false
	if tauriMode {
		shellKind = "tauri"
		if tKey, tKind, _, ok := ResolveTauriAsset(man); ok {
			platKey = tKey
			assetKind = tKind
			canSelf = newer
		} else {
			platKey = runtime.GOOS + "-" + runtime.GOARCH + "-tauri-portable"
			assetKind = "tauri-portable"
		}
	} else {
		asset, hasAsset := man.Assets[platKey]
		canSelf = newer && hasAsset && asset.URL != "" && len(asset.SHA256) == 64
	}
	stagedVer, _, _ := m.GetStagedState()
	stagedReady := newer && stagedVer != "" && CompareSemverSimple(stagedVer, latestVer) >= 0
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":              true,
		"enabled":         true,
		"shellKind":       shellKind,
		"assetKind":       assetKind,
		"currentVersion":  curVer,
		"latestVersion":   latestVer,
		"updateAvailable": newer,
		"hasUpdate":       newer,
		"canSelfUpgrade":  canSelf,
		"stagedReady":     stagedReady,
		"stagedVersion":   stagedVer,
		"changelog":       man.Changelog,
		"releaseUrl":      man.ReleaseURL,
		"platform":        platKey,
	})
}

func (m *Manager) HandleSelfUpgrade(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if IsTauriShellMode() {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": "当前运行在 Tauri 2 桌面壳中，请通过 /api/app/stage-tauri-update 由桌面壳协同执行双文件原子升级",
		})
		return
	}
	if m.updateURL() == "" {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未配置在线升级源"})
		return
	}
	man, err := m.FetchManifest()
	if err != nil || man == nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "获取更新清单失败"})
		return
	}
	if CompareSemverSimple(m.curVersion(), man.Version) >= 0 {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "upgraded": false, "message": "当前已是最新版本"})
		return
	}

	newVer, exePath, cliUpgraded, alreadyStaged, err := m.StageUpgrade(man)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":         false,
			"error":      err.Error(),
			"releaseUrl": man.ReleaseURL,
		})
		return
	}
	msg := fmt.Sprintf("新版本 v%s 校验通过，正在自动重启…", newVer)
	if alreadyStaged {
		msg = fmt.Sprintf("新版本 v%s 已提前同步就绪，正在秒切重启…", newVer)
	} else if cliUpgraded {
		msg = fmt.Sprintf("新版本 v%s 校验通过（桌面端 + CLI 已同步更新），正在自动重启…", newVer)
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"upgraded":    true,
		"cliUpgraded": cliUpgraded,
		"newVersion":  newVer,
		"message":     msg,
	})
	go func() {
		time.Sleep(450 * time.Millisecond)
		if m.cfg.BeforeRelaunch != nil {
			m.cfg.BeforeRelaunch()
		}
		cmd := sysutil.NoConsoleCmd(exePath)
		cmd.Env = append(os.Environ(), "OHLAO_RELAUNCH=1")
		_ = cmd.Start()
		os.Exit(0)
	}()
}

// StageTauriUpgrade downloads, SHA-256 verifies, and stages a Tauri 2 portable zip
// or NSIS installer into a sibling `.update-staging-*` folder inside shellExe's directory
// so the Rust shell can atomically stop the core, swap both binaries, and relaunch.
func (m *Manager) StageTauriUpgrade(man *Manifest, shellExe string, coreExe string) (*TauriStagedResult, error) {
	if man == nil {
		return nil, fmt.Errorf("更新清单为空")
	}
	newVer := strings.TrimPrefix(strings.TrimSpace(man.Version), "v")
	if newVer == "" || CompareSemverSimple(m.curVersion(), newVer) >= 0 {
		return nil, nil
	}
	shellExe = strings.TrimSpace(shellExe)
	if shellExe == "" || !filepath.IsAbs(shellExe) {
		return nil, fmt.Errorf("缺少有效的 Tauri 壳可执行路径（OHLAO_SHELL_EXE）")
	}
	_, kind, asset, ok := ResolveTauriAsset(man)
	if !ok {
		return nil, fmt.Errorf("当前平台暂无 Tauri 2 在线升级包（需要 %s-%s-tauri-portable 或 tauri-nsis）", runtime.GOOS, runtime.GOARCH)
	}
	baseU, err1 := neturl.Parse(m.updateURL())
	dlU, err2 := neturl.Parse(asset.URL)
	if err1 != nil || err2 != nil || (dlU.Scheme != "https" && !isLoopbackTestHost(dlU.Host)) || !strings.EqualFold(baseU.Host, dlU.Host) {
		return nil, fmt.Errorf("更新包域名校验未通过")
	}

	client := &http.Client{Timeout: 180 * time.Second}
	resp, err := client.Get(asset.URL)
	if err != nil {
		return nil, fmt.Errorf("下载更新包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("读取更新包失败: %w", err)
	}
	sum := sha256.Sum256(data)
	gotSha := hex.EncodeToString(sum[:])
	if !strings.EqualFold(gotSha, strings.TrimSpace(asset.SHA256)) {
		return nil, fmt.Errorf("SHA-256 完整性校验失败，已拒绝升级")
	}

	shellDir := filepath.Dir(shellExe)
	safeVer := sanitizeVersionSegment(newVer)
	stagingDir := filepath.Join(shellDir, fmt.Sprintf(".update-staging-%s-%d", safeVer, time.Now().Unix()))
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建升级暂存目录失败（如安装在受保护目录请手动运行安装器）: %w", err)
	}

	if kind == "nsis" {
		installerPath := filepath.Join(stagingDir, "setup.exe")
		if err := os.WriteFile(installerPath, data, 0o755); err != nil {
			_ = os.RemoveAll(stagingDir)
			return nil, fmt.Errorf("写入安装器失败: %w", err)
		}
		return &TauriStagedResult{
			Kind:          "nsis",
			NewVersion:    newVer,
			StagingDir:    stagingDir,
			InstallerPath: installerPath,
		}, nil
	}

	// Portable ZIP: extract & verify both shell and core executables with ZipSlip guard.
	shellBase := filepath.Base(shellExe)
	coreBase := filepath.Base(strings.TrimSpace(coreExe))
	if coreBase == "" || coreBase == "." {
		if runtime.GOOS == "windows" {
			coreBase = "ohlao-core.exe"
		} else {
			coreBase = "ohlao-core"
		}
	}
	shellStaged, coreStaged, err := extractTauriPortableZip(data, stagingDir, shellBase, coreBase)
	if err != nil {
		_ = os.RemoveAll(stagingDir)
		return nil, err
	}
	cliUpgraded := false
	if runtime.GOOS == "windows" {
		cliUpgraded = syncUpgradeWindowsCLIBestEffort(man, baseU, shellExe)
	}
	return &TauriStagedResult{
		Kind:        "portable",
		NewVersion:  newVer,
		StagingDir:  stagingDir,
		ShellPath:   shellStaged,
		CorePath:    coreStaged,
		CLIUpgraded: cliUpgraded,
	}, nil
}

func (m *Manager) HandleStageTauriUpgrade(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !IsTauriShellMode() {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "仅 Tauri 2 桌面壳支持双文件暂存升级"})
		return
	}
	if m.updateURL() == "" {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未配置在线升级源"})
		return
	}
	man, err := m.FetchManifest()
	if err != nil || man == nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "获取更新清单失败"})
		return
	}
	if CompareSemverSimple(m.curVersion(), man.Version) >= 0 {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "upgraded": false, "message": "当前已是最新版本"})
		return
	}
	coreExe, _ := os.Executable()
	staged, err := m.StageTauriUpgrade(man, TauriShellExePath(), coreExe)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":         false,
			"error":      err.Error(),
			"releaseUrl": man.ReleaseURL,
		})
		return
	}
	if staged == nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "upgraded": false, "message": "当前已是最新版本"})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"staged":        true,
		"kind":          staged.Kind,
		"newVersion":    staged.NewVersion,
		"stagingDir":    staged.StagingDir,
		"shellPath":     staged.ShellPath,
		"corePath":      staged.CorePath,
		"installerPath": staged.InstallerPath,
		"cliUpgraded":   staged.CLIUpgraded,
	})
}

func isLoopbackTestHost(host string) bool {
	if !textutil.IsRunningUnderGoTest() {
		return false
	}
	h := strings.ToLower(host)
	return strings.HasPrefix(h, "127.0.0.1:") || strings.HasPrefix(h, "localhost:") || h == "127.0.0.1" || h == "localhost"
}

func sanitizeVersionSegment(v string) string {
	var b strings.Builder
	for _, r := range v {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "latest"
	}
	return b.String()
}

func extractTauriPortableZip(zipBytes []byte, stagingDir, shellBase, coreBase string) (string, string, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return "", "", fmt.Errorf("解压更新包失败: %w", err)
	}
	var shellOut, coreOut string
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return "", "", fmt.Errorf("拒绝含符号链接的更新包条目: %s", f.Name)
		}
		clean := filepath.Clean(f.Name)
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) || strings.Contains(clean, string(filepath.Separator)) {
			// Accept flat binaries at root or 1-level folder only if basename matches shell/core without traversal.
			if strings.Contains(clean, "..") || filepath.IsAbs(clean) {
				return "", "", fmt.Errorf("拒绝越界路径条目: %s", f.Name)
			}
		}
		base := filepath.Base(clean)
		var dstName string
		if strings.EqualFold(base, shellBase) || strings.EqualFold(base, "OHLAO 助手.exe") || strings.EqualFold(base, "ohlao-assistant.exe") || strings.EqualFold(base, "ohlao-assistant") {
			dstName = shellBase
		} else if strings.EqualFold(base, coreBase) || strings.EqualFold(base, "ohlao-core.exe") || strings.EqualFold(base, "ohlao-core") {
			dstName = coreBase
		} else {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", "", fmt.Errorf("读取压缩条目 %s 失败: %w", f.Name, err)
		}
		raw, rerr := io.ReadAll(io.LimitReader(rc, 96*1024*1024))
		_ = rc.Close()
		if rerr != nil || len(raw) == 0 {
			return "", "", fmt.Errorf("提取压缩条目 %s 失败", f.Name)
		}
		dst := filepath.Join(stagingDir, dstName)
		if err := os.WriteFile(dst, raw, 0o755); err != nil {
			return "", "", fmt.Errorf("写出暂存文件 %s 失败: %w", dstName, err)
		}
		if dstName == shellBase {
			shellOut = dst
		} else {
			coreOut = dst
		}
	}
	if shellOut == "" || coreOut == "" {
		return "", "", fmt.Errorf("便携更新包不完整：缺少桌面壳 (%s) 或核心 (%s)", shellBase, coreBase)
	}
	return shellOut, coreOut, nil
}

func syncUpgradeWindowsCLIBestEffort(m *Manifest, baseU *neturl.URL, guiExePath string) bool {
	if runtime.GOOS != "windows" || m == nil || baseU == nil {
		return false
	}
	cliKey := "windows-" + runtime.GOARCH + "-cli"
	cliAsset, ok := m.Assets[cliKey]
	if !ok || strings.TrimSpace(cliAsset.URL) == "" || len(strings.TrimSpace(cliAsset.SHA256)) != 64 {
		return false
	}
	dlU, err := neturl.Parse(cliAsset.URL)
	if err != nil || dlU.Scheme != "https" || !strings.EqualFold(baseU.Host, dlU.Host) {
		return false
	}

	candidates := make([]string, 0, 2)
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		candidates = append(candidates, filepath.Join(localApp, "OHLAO", "bin", "ohlao.exe"))
	}
	if guiExePath != "" {
		sib := filepath.Join(filepath.Dir(guiExePath), "ohlao.exe")
		if len(candidates) == 0 || !strings.EqualFold(sib, candidates[0]) {
			candidates = append(candidates, sib)
		}
	}
	var existingTargets []string
	for _, p := range candidates {
		if st, serr := os.Stat(p); serr == nil && !st.IsDir() {
			existingTargets = append(existingTargets, p)
		}
	}
	if len(existingTargets) == 0 {
		return false
	}

	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Get(cliAsset.URL)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024*1024))
	if err != nil || len(data) == 0 {
		return false
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimSpace(cliAsset.SHA256)) {
		return false
	}

	upgradedAny := false
	stamp := time.Now().Unix()
	for _, dst := range existingTargets {
		tmpPath := fmt.Sprintf("%s.new.%d", dst, stamp)
		oldPath := fmt.Sprintf("%s.old.%d", dst, stamp)
		if werr := os.WriteFile(tmpPath, data, 0o755); werr != nil {
			continue
		}
		if rerr := os.Rename(dst, oldPath); rerr != nil {
			_ = os.Remove(tmpPath)
			continue
		}
		if rerr := os.Rename(tmpPath, dst); rerr != nil {
			_ = os.Rename(oldPath, dst)
			_ = os.Remove(tmpPath)
			continue
		}
		_ = os.Remove(oldPath)
		upgradedAny = true
	}
	return upgradedAny
}
