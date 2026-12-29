package runtime

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"io"
	"io/fs"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ---------- 流程 ----------

func runAll() {
	dir := resolveDir()
	if dir == "" {
		emit("没找到 Antigravity，请在设置里手动指定路径", "err")
		return
	}
	if activeMode() == "official" {
		emit("当前模式：官方 Google 账号", "dim")
		emit("Antigravity: "+dir, "dim")
		changed, err := disableGatewayForOfficial(dir)
		if err != nil {
			emit("还原官方文件失败: "+err.Error(), "err")
			return
		}
		if changed {
			emit("已还原官方启动文件（已保留 KEY、皮肤与 agy-fast）", "ok")
		} else {
			emit("当前已是官方启动环境", "dim")
		}
		launchApp(dir, changed)
		return
	}
	agEntry, _ := resolvePlatformKeyEntry("antigravity")
	key := strings.TrimSpace(agEntry.Key)
	if key == "" {
		key = keyForAntigravity()
	}
	refreshNodes()
	ep := endpointForKeyEntry(agEntry)
	emit("Antigravity: "+dir, "dim")
	if strings.TrimSpace(key) == "" {
		emit("还没填 KEY：这次只打开 Antigravity", "dim")
		launchApp(dir, false)
		return
	}
	shimChanged, err := applyShim(dir)
	if err != nil {
		emit("垫片写入失败: "+err.Error(), "err")
		return
	}
	cfgChanged, err := writeGatewayConfig(dir, ep, key)
	if err != nil {
		emit("通道配置写入失败: "+err.Error(), "err")
		return
	}
	emit("使用端点: "+ep, "dim")
	if err := protectAutoUpdate(dir); err != nil {
		emit("自动更新防护写入失败: "+err.Error(), "err")
	}
	restoreLegacyTokenIfBackedUp()
	if fp := agBuildFingerprint(dir); fp != "" {
		ver := agVersion(dir)
		setMu.Lock()
		changedVer := cfg.LastAGVer != fp
		cfg.LastAGVer = fp
		setMu.Unlock()
		saveSettings()
		if changedVer && themeInstalled() {
			if agSupportsNativeChinese(ver) {
				emit("检测到 Antigravity "+ver+" 已原生内置简体中文，已跳过旧版汉化补丁覆写（可在高级维护中一键卸载旧版补丁）", "dim")
			} else {
				emit("检测到 Antigravity "+firstNonEmpty(ver, fp)+"，刷新皮肤…", "dim")
				go runThemeInstall()
			}
		}
	}
	launchApp(dir, shimChanged || cfgChanged)
}

// relaunchAntigravity syncs official/gateway startup files and forcefully restarts Antigravity.
func relaunchAntigravity() error {
	dir := resolveDir()
	if dir == "" {
		return fmt.Errorf("未检测到 Antigravity 安装目录")
	}
	if activeMode() == "official" {
		if _, err := disableGatewayForOfficial(dir); err != nil {
			return fmt.Errorf("还原官方启动文件失败: %w", err)
		}
		launchApp(dir, true)
		return nil
	}
	agEntry, _ := resolvePlatformKeyEntry("antigravity")
	key := strings.TrimSpace(agEntry.Key)
	if key == "" {
		key = keyForAntigravity()
	}
	if strings.TrimSpace(key) != "" {
		ep := endpointForKeyEntry(agEntry)
		if _, err := applyShim(dir); err != nil {
			return fmt.Errorf("垫片写入失败: %w", err)
		}
		if _, err := writeGatewayConfig(dir, ep, key); err != nil {
			return fmt.Errorf("通道配置写入失败: %w", err)
		}
		_ = protectAutoUpdate(dir)
		restoreLegacyTokenIfBackedUp()
	}
	launchApp(dir, true)
	return nil
}

func runRepair() {
	dir := resolveDir()
	if dir == "" {
		emit("没找到 Antigravity", "err")
		return
	}
	if _, err := applyShim(dir); err != nil {
		emit("垫片修复失败: "+err.Error(), "err")
		return
	}
	ep := activeEndpoint()
	key := keyForAntigravity()
	if strings.TrimSpace(key) == "" {
		emit("还没填 KEY，请先添加 KEY", "err")
		return
	}
	if _, err := writeGatewayConfig(dir, ep, key); err != nil {
		emit("通道配置写入失败: "+err.Error(), "err")
		return
	}
	emit("使用端点: "+ep, "dim")
	if err := protectAutoUpdate(dir); err != nil {
		emit("自动更新防护写入失败: "+err.Error(), "err")
	}
	restoreLegacyTokenIfBackedUp()
	emit("修复完成", "ok")
}

type installOpts struct {
	Antigravity bool `json:"antigravity"`
	Channel     bool `json:"channel"`
	Theme       bool `json:"theme"`
	AgyFast     bool `json:"agyFast"`
	Addons      bool `json:"addons"`
	InstallNode bool `json:"installNode"`
	Shortcut    bool `json:"shortcut"`
}

func apiInstall(w http.ResponseWriter, r *http.Request) {
	var o installOpts
	json.NewDecoder(r.Body).Decode(&o)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer emitDone()
		runInstall(o)
	}()
}

func runInstall(o installOpts) {
	emit("开始安装…", "ok")
	if o.Antigravity {
		ensureAntigravity()
	}
	if o.Channel {
		dir := resolveDir()
		agKey := keyForAntigravity()
		if dir == "" {
			emit("未找到 Antigravity，跳过通道配置", "err")
		} else if strings.TrimSpace(agKey) == "" {
			emit("还没填 KEY，跳过通道配置", "dim")
		} else {
			if _, err := applyShim(dir); err != nil {
				emit("垫片写入失败: "+err.Error(), "err")
			} else {
				agEntry, _ := resolvePlatformKeyEntry("antigravity")
				ep := endpointForKeyEntry(agEntry)
				if _, err := writeGatewayConfig(dir, ep, agKey); err != nil {
					emit("通道配置写入失败: "+err.Error(), "err")
				} else {
					emit("使用端点: "+ep, "dim")
				}
				if err := protectAutoUpdate(dir); err != nil {
					emit("自动更新防护写入失败: "+err.Error(), "err")
				}
				restoreLegacyTokenIfBackedUp()
			}
		}
	}
	if (o.Theme || o.AgyFast) && o.InstallNode {
		if err := ensureNode22(); err != nil {
			emit("Node 22 安装失败: "+err.Error()+"，已跳过依赖 Node 的增强项", "err")
			o.Theme = false
			o.AgyFast = false
		}
	}
	if o.Theme {
		runThemeInstall()
	}
	if o.AgyFast {
		runAgyFastInstall(false)
	}
	if o.Addons {
		runAllAddonsInstall()
	}
	if o.Shortcut {
		createShortcut()
	}
	emit("安装流程结束", "ok")
	saveSettings()
}

// ensureAntigravity：有自定义镜像直链时静默安装，否则引导打开官方下载页。
func ensureAntigravity() {
	if resolveDir() != "" {
		emit("已检测到 Antigravity，跳过安装", "ok")
		return
	}
	setMu.Lock()
	u := strings.TrimSpace(cfg.DownloadURL)
	setMu.Unlock()

	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		emit("已打开 Antigravity 官网下载页，安装完成后回来点「重新检测」", "dim")
		openSystemTarget(officialPage)
		return
	}

	if runtime.GOOS == "windows" && strings.HasSuffix(strings.ToLower(u), ".exe") {
		emit("下载安装包（约 170MB）…", "dim")
		tmp := filepath.Join(os.TempDir(), "antigravity-setup.exe")
		if err := downloadFile(u, tmp); err != nil {
			emit("下载失败: "+err.Error(), "err")
			return
		}
		emit("静默安装中（1-2 分钟）…", "dim")
		c := exec.Command(tmp, "/S")
		if err := c.Run(); err != nil {
			emit("安装器返回: "+err.Error(), "err")
		}
		time.Sleep(3 * time.Second)
		if resolveDir() != "" {
			emit("Antigravity 安装完成", "ok")
		} else {
			emit("还没检测到安装结果，稍后点「重新检测」", "err")
		}
		return
	}

	emit("打开下载页："+u, "dim")
	openSystemTarget(u)
	emit("装好后回来点「重新检测」", "ok")
}

const (
	officialPage = "https://antigravity.google/download/"
)

// 从官方 electron-updater 清单里解析当前平台安装包直链
func officialInstaller() (string, string, error) {
	resp, err := (&http.Client{Timeout: 6 * time.Second}).Get(officialManifestURL())
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", "", fmt.Errorf("manifest HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", err
	}
	text := string(b)
	var url, version string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimSpace(strings.TrimPrefix(line, "-"))
		if strings.HasPrefix(line, "url:") && url == "" {
			url = strings.TrimSpace(strings.TrimPrefix(line, "url:"))
		}
		if strings.HasPrefix(line, "version:") && version == "" {
			version = strings.TrimSpace(strings.TrimPrefix(line, "version:"))
		}
	}
	if url == "" {
		return "", "", fmt.Errorf("manifest 里没有 url")
	}
	return url, version, nil
}

func downloadFile(rawURL, dst string) error {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return fmt.Errorf("仅允许 https 下载链接")
	}
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Get(u.String())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func createShortcut() {
	if err := createDesktopShortcutImpl(); err != nil {
		emit("快捷方式创建失败: "+err.Error(), "err")
		return
	}
	emit("桌面快捷方式已创建", "ok")
}

type themeInstallOpts struct {
	Modules  []string
	OnlyI18n bool
}

func apiTheme(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InstallNode bool     `json:"installNode"`
		Modules     []string `json:"modules"`
		OnlyI18n    bool     `json:"onlyI18n"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer emitDone()
		if body.InstallNode {
			if err := ensureNode22(); err != nil {
				emit("Node 22 安装失败: "+err.Error(), "err")
				return
			}
		}
		runThemeInstall(themeInstallOpts{Modules: body.Modules, OnlyI18n: body.OnlyI18n})
	}()
}

func runInstallNode() {
	if err := ensureNode22(); err != nil {
		emit("Node 22 安装失败: "+err.Error(), "err")
	}
}

func apiAgyFast(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InstallNode bool `json:"installNode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer emitDone()
		runAgyFastInstall(body.InstallNode)
	}()
}

func agyFastDir() string {
	if custom := strings.TrimSpace(os.Getenv("AG_PLUGINS_DIR")); custom != "" {
		return filepath.Join(custom, "agy-fast")
	}
	return filepath.Join(homeDir(), ".gemini", "config", "plugins", "agy-fast")
}

func agyFastInstalled() bool {
	d := agyFastDir()
	return exists(filepath.Join(d, "plugin.json")) && exists(filepath.Join(d, "dist", "mcp-server.mjs"))
}

func agyFastVersion() string {
	for _, b := range [][]byte{
		func() []byte {
			raw, _ := os.ReadFile(filepath.Join(agyFastDir(), "plugin.json"))
			return raw
		}(),
		func() []byte {
			raw, _ := agyFastFS.ReadFile("assets/agy-fast/plugin.json")
			return raw
		}(),
	} {
		if len(b) == 0 {
			continue
		}
		var meta struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(b, &meta) == nil && strings.TrimSpace(meta.Version) != "" {
			return strings.TrimSpace(meta.Version)
		}
	}
	return ""
}

func agyFastBundledVersion() string {
	raw, _ := agyFastFS.ReadFile("assets/agy-fast/plugin.json")
	if len(raw) == 0 {
		return ""
	}
	var meta struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &meta) == nil {
		return strings.TrimSpace(meta.Version)
	}
	return ""
}

func marshalJSONPrettyNoEscape(v any) ([]byte, error) {
	return fsutil.MarshalJSONPrettyNoEscape(v)
}

func patchAgyFastMCPConfig(b []byte, nodeBin string) ([]byte, error) {
	if strings.TrimSpace(nodeBin) == "" {
		return b, nil
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	if servers, ok := root["mcpServers"].(map[string]any); ok {
		if fast, ok := servers["fast"].(map[string]any); ok {
			fast["command"] = nodeBin
		}
	}
	return marshalJSONPrettyNoEscape(root)
}

func patchAgyFastHooks(b []byte, nodeBin string) ([]byte, error) {
	if strings.TrimSpace(nodeBin) == "" {
		return b, nil
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	if snap, ok := root["agy-fast-snapshot"].(map[string]any); ok {
		if arr, ok := snap["SessionStart"].([]any); ok {
			for _, item := range arr {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				cmd, _ := m["command"].(string)
				if strings.HasPrefix(cmd, "node -e ") {
					m["command"] = fmt.Sprintf(`"%s" -e %s`, nodeBin, strings.TrimPrefix(cmd, "node -e "))
				} else if idx := strings.Index(cmd, " -e "); idx > 0 {
					m["command"] = fmt.Sprintf(`"%s" -e %s`, nodeBin, cmd[idx+4:])
				}
			}
		}
	}
	return marshalJSONPrettyNoEscape(root)
}

func installAgyFastWithNode(nodeBin string) error {
	dir := agyFastDir()
	root := "assets/agy-fast"
	return fs.WalkDir(agyFastFS, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		if rel == "" {
			return os.MkdirAll(dir, 0o755)
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := agyFastFS.ReadFile(p)
		if err != nil {
			return err
		}
		switch rel {
		case "mcp_config.json":
			if patched, perr := patchAgyFastMCPConfig(b, nodeBin); perr == nil {
				b = patched
			}
		case "hooks.json":
			if patched, perr := patchAgyFastHooks(b, nodeBin); perr == nil {
				b = patched
			}
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
}

func runAgyFastInstall(installNode bool) {
	if installNode {
		if err := ensureNode22(); err != nil {
			emit("Node 22 安装失败: "+err.Error(), "err")
			return
		}
	}
	nodeBin, ver, ok := checkNode22()
	if !ok {
		emit(fmt.Sprintf("安装极速省流插件需要 Node.js 22+（当前: %s）", ver), "err")
		return
	}
	if err := installAgyFastWithNode(nodeBin); err != nil {
		emit("极速省流插件安装失败: "+err.Error(), "err")
		return
	}
	emit("极速省流插件（agy-fast）已安装，重启 Antigravity 生效", "ok")
}

func runAgyFastUninstall() {
	dir := agyFastDir()
	if !exists(dir) {
		emit("未检测到极速省流插件目录", "dim")
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		emit("卸载极速省流插件失败: "+err.Error(), "err")
		return
	}
	emit("极速省流插件（agy-fast）已卸载", "ok")
}

func ensureNode22() error {
	if _, ver, ok := checkNode22(); ok {
		emit("已检测到 Node "+ver, "ok")
		return nil
	}
	sources := []string{
		"https://registry.npmmirror.com/-/binary/node/latest-v22.x",
		"https://nodejs.org/dist/latest-v22.x",
	}
	if custom := strings.TrimSpace(os.Getenv("AG_NODE_BASE_URL")); custom != "" {
		sources = []string{custom}
	}
	dest := managedNodePath()
	var lastErr error
	for _, base := range sources {
		emit("正在查询 Node 22 下载清单…", "dim")
		zipURL, fname, sha, err := resolveNode22Zip(base)
		if err != nil {
			lastErr = err
			continue
		}
		emit("正在下载 "+fname+"（约 30MB）…", "dim")
		if err := installNode22FromURL(zipURL, sha, dest); err != nil {
			lastErr = err
			continue
		}
		if _, ver, ok := checkNode22(); ok {
			emit("独立版 Node "+ver+" 已就绪", "ok")
			return nil
		}
		lastErr = fmt.Errorf("已解压但 Node 版本校验未通过")
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("未找到可用的 Node 22 下载源")
	}
	return lastErr
}

func resolveNode22Zip(baseURL string) (string, string, string, error) {
	base := strings.TrimRight(baseURL, "/")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(base + "/SHASUMS256.txt")
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", "", "", fmt.Errorf("SHASUMS256 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return "", "", "", err
	}
	suffix := nodeArchiveSuffix()
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sha := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[1], "./")
		if len(sha) == 64 && strings.HasPrefix(name, "node-v22.") && strings.HasSuffix(name, suffix) {
			return base + "/" + name, name, sha, nil
		}
	}
	return "", "", "", fmt.Errorf("SHASUMS256 中未找到 node-v22.*%s", suffix)
}

func installNode22FromURL(zipURL, expectedSHA256, destExe string) error {
	resp, err := (&http.Client{Timeout: 120 * time.Second}).Get(zipURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("下载失败 HTTP %d", resp.StatusCode)
	}
	tmpZip, err := os.CreateTemp("", "aghub-node22-*"+nodeArchiveSuffix())
	if err != nil {
		return err
	}
	tmpZipPath := tmpZip.Name()
	defer os.Remove(tmpZipPath)

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmpZip, h), resp.Body); err != nil {
		tmpZip.Close()
		return err
	}
	if err := tmpZip.Close(); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, expectedSHA256) {
		return fmt.Errorf("SHA-256 校验失败: got %s want %s", actual, expectedSHA256)
	}

	return extractNode22Archive(tmpZipPath, destExe)
}

func buildThemeInstallArgs(opt themeInstallOpts) []string {
	var extraArgs []string
	if opt.OnlyI18n {
		return []string{"--only-i18n", "--no-auto-fonts"}
	}
	if len(opt.Modules) > 0 {
		cleanMods := make([]string, 0, len(opt.Modules))
		hasFonts := false
		for _, m := range opt.Modules {
			m = strings.TrimSpace(strings.ToLower(m))
			if m == "" {
				continue
			}
			cleanMods = append(cleanMods, m)
			if m == "fonts" || m == "autofonts" {
				hasFonts = true
			}
		}
		if len(cleanMods) > 0 {
			extraArgs = append(extraArgs, "--modules="+strings.Join(cleanMods, ","))
			if !hasFonts {
				extraArgs = append(extraArgs, "--no-auto-fonts")
			}
			return extraArgs
		}
	}
	// 当 Modules 为空且 !OnlyI18n 时不再默认强行注入 i18n（2.43+ 已原生内置简体中文）
	return []string{"--modules=quota,splash,browserSnip", "--no-auto-fonts"}
}

func runThemeInstall(opts ...themeInstallOpts) {
	var opt themeInstallOpts
	if len(opts) > 0 {
		opt = opts[0]
	}
	dir := resolveDir()
	if dir != "" && isRunning("Antigravity") {
		emit("先关闭 Antigravity 再安装补丁…", "dim")
		killAppProcess("Antigravity")
		time.Sleep(2 * time.Second)
	}
	extraArgs := buildThemeInstallArgs(opt)
	if err := themeRun("install", extraArgs...); err != nil {
		emit("安装失败: "+err.Error(), "err")
		return
	}
	setMu.Lock()
	cfg.ThemeDone = true
	setMu.Unlock()
	saveSettings()
	if opt.OnlyI18n {
		emit("纯中文汉化补丁已安装", "ok")
	} else {
		emit("Craft 增强套件已安装（全部设置位于左侧「扩展插件 → Craft 实验室」）", "ok")
	}
}

var (
	hasThemeScheduledTaskFn    = hasThemeScheduledTask
	deleteThemeScheduledTaskFn = deleteThemeScheduledTask
)

// removePathNoFollow 安全删除文件、目录或符号链接/NTFS 联接点，绝不穿透删除链接指向的外部目录。
func removePathNoFollow(dst string) error {
	fi, err := os.Lstat(dst)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return os.Remove(dst)
	}
	return os.RemoveAll(dst)
}

func stopLegacyThemeDaemonPIDFiles(tmpDir string) {
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if !strings.HasPrefix(name, "ag-theme-daemon-") || !strings.HasSuffix(name, ".pid") {
			continue
		}
		pidPath := filepath.Join(tmpDir, name)
		raw, rerr := os.ReadFile(pidPath)
		if rerr == nil {
			lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), "\n")
			if len(lines) > 0 {
				if pid, perr := strconv.Atoi(strings.TrimSpace(lines[0])); perr == nil && pid > 0 {
					// 发送协作 STOP 信号，等待守护进程自行退出并清理 pid 文件（零 LOLBins、防误杀复用 PID）
					_ = os.WriteFile(pidPath, []byte(fmt.Sprintf("%d\nSTOP\n", pid)), 0o600)
					for i := 0; i < 8; i++ {
						time.Sleep(50 * time.Millisecond)
						if !exists(pidPath) {
							break
						}
					}
				}
			}
		}
		_ = os.Remove(pidPath)
	}
}

func cleanLegacyCraftEntriesFromGeminiConfig(cfgPath string) error {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var doc map[string]any
	if err := json.Unmarshal(trimmed, &doc); err != nil || doc == nil {
		return nil
	}
	changed := false
	if plugins, ok := doc["plugins"].(map[string]any); ok {
		for _, k := range []string{"craft-studio-themes", "craft-token-analytics"} {
			if _, existsKey := plugins[k]; existsKey {
				delete(plugins, k)
				changed = true
			}
		}
	}
	if sidecars, ok := doc["sidecars"].(map[string]any); ok {
		for k := range sidecars {
			if k == "craft-token-analytics" || strings.HasPrefix(k, "craft-token-analytics/") {
				delete(sidecars, k)
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	out, err := marshalJSONPrettyNoEscape(doc)
	if err != nil {
		return err
	}
	return atomicWriteFile(cfgPath, out, 0o600)
}

// cleanupLegacyThemePatchFiles 原生 Go 兜底清理旧版 Craft 汉化补丁全部残留（零 LOLBins、不穿透符号链接、不触碰正常插件）。
func cleanupLegacyThemePatchFiles() error {
	home := homeDir()
	agPatchDir := filepath.Join(home, ".gemini", "antigravity", "theme-patch")
	userCfgPath := filepath.Join(agPatchDir, "user", "config.json")

	// 1. 先持久化把 user/config.json 设为 enabled: false（无损保留其他字段）
	if exists(userCfgPath) {
		raw := readFileString(userCfgPath)
		if updated, err := skinJSONCSetField(raw, "enabled", false, "  "); err == nil {
			_ = atomicWriteFile(userCfgPath, []byte(updated), 0o600)
		}
	}

	// 2. 协作停止并清理 %TEMP%/ag-theme-daemon-*.pid
	stopLegacyThemeDaemonPIDFiles(os.TempDir())

	// 3. 清理计划任务与 Windows Startup VBS
	deleteThemeScheduledTaskFn()
	if ad := strings.TrimSpace(appData()); ad != "" {
		vbs := filepath.Join(ad, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "AntigravityThemeDaemon.vbs")
		_ = removePathNoFollow(vbs)
	}

	// 4. 安全清理旧版 Craft 补丁文件、脚本与遗留插件目录（绝不触碰 agy-fast / gemini-chan-theme / ohlao-craft-themes 等正常插件）
	pluginsRoot := pluginsRootDir()
	targets := []string{
		filepath.Join(agPatchDir, "core"),
		filepath.Join(agPatchDir, "core.prev"),
		filepath.Join(agPatchDir, ".cache"),
		filepath.Join(agPatchDir, "plugins"),
		filepath.Join(agPatchDir, "install.mjs"),
		filepath.Join(agPatchDir, "AntigravityThemeDaemon.vbs"),
		filepath.Join(home, ".gemini", "antigravity", "scripts", "antigravity-font-daemon.mjs"),
		filepath.Join(home, ".antigravity-theme"),
		filepath.Join(pluginsRoot, "craft-studio-themes"),
		filepath.Join(pluginsRoot, "craft-token-analytics"),
	}
	var lockedPaths []string
	for _, p := range targets {
		if err := removePathNoFollow(p); err != nil {
			lockedPaths = append(lockedPaths, fmt.Sprintf("%s (%v)", p, err))
		}
	}

	// 5. 无损清理 ~/.gemini/config/config.json 中的旧版 craft-studio-themes / craft-token-analytics 记录
	geminiCfgPath := filepath.Join(filepath.Dir(pluginsRoot), "config.json")
	if err := cleanLegacyCraftEntriesFromGeminiConfig(geminiCfgPath); err != nil {
		lockedPaths = append(lockedPaths, fmt.Sprintf("%s (%v)", geminiCfgPath, err))
	}

	if len(lockedPaths) > 0 {
		return fmt.Errorf("部分旧版补丁文件仍被占用，请关闭相关后台进程后重试: %s", strings.Join(lockedPaths, "; "))
	}
	return nil
}

func runThemeUninstall() {
	// 无侵入 CDP 卸载无需强杀运行中的 Antigravity
	if _, _, nodeOk := checkNode22(); nodeOk {
		if err := themeRun("uninstall"); err != nil {
			emit("实时样式卸载提示: "+err.Error()+"（继续执行本地残留兜底清理…）", "dim")
		}
	}
	cleanupErr := cleanupLegacyThemePatchFiles()
	setMu.Lock()
	cfg.ThemeDone = false
	setMu.Unlock()
	saveSettings()

	if cleanupErr != nil {
		emit(cleanupErr.Error(), "err")
	}
	if themeInstalled() {
		var leftovers []string
		if hasThemeScheduledTaskFn() {
			leftovers = append(leftovers, "计划任务 AntigravityThemeDaemon")
		}
		for _, p := range []string{
			filepath.Join(homeDir(), ".gemini", "antigravity", "theme-patch", "core", "manifest.json"),
			filepath.Join(homeDir(), ".antigravity-theme"),
		} {
			if exists(p) {
				leftovers = append(leftovers, p)
			}
		}
		emit("旧版补丁仍有残余未能删除（可能被后台进程占用）: "+strings.Join(leftovers, "、"), "err")
		return
	}
	emit("已彻底卸载旧版 Craft 汉化补丁，Antigravity 已恢复官方原生外观", "ok")
}

func themeBundledVersion() string {
	raw, _ := themeFS.ReadFile("assets/theme/core/manifest.json")
	if len(raw) == 0 {
		return ""
	}
	var meta struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &meta) == nil {
		return strings.TrimSpace(meta.Version)
	}
	return ""
}

func themeInstalledVersion() string {
	candidates := []string{
		filepath.Join(homeDir(), ".gemini", "antigravity", "theme-patch", "core", "manifest.json"),
		filepath.Join(homeDir(), ".antigravity-theme", "core", "manifest.json"),
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var meta struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &meta) == nil && strings.TrimSpace(meta.Version) != "" {
			return strings.TrimSpace(meta.Version)
		}
	}
	return ""
}

// ensureTheme 把内嵌的皮肤包释放到 %APPDATA%\<appName>\theme，并在助手或补丁升级时自动刷新缓存。
func ensureTheme() string {
	bundledVer := themeBundledVersion()
	if bundledVer == "" {
		bundledVer = "ok"
	}
	cacheKey := bundledVer + "-app-" + version
	dir := filepath.Join(appData(), appName, "theme")
	marker := filepath.Join(dir, ".ok")
	if rawVer, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(rawVer)) == cacheKey && exists(filepath.Join(dir, "install.mjs")) {
		return dir
	}
	os.RemoveAll(dir)
	root := "assets/theme"
	err := fs.WalkDir(themeFS, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, root)
		rel = strings.TrimPrefix(rel, "/")
		dst := filepath.Join(dir, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := themeFS.ReadFile(p)
		if err != nil {
			return err
		}
		os.MkdirAll(filepath.Dir(dst), 0o755)
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		emit("释放皮肤包失败: "+err.Error(), "err")
		return ""
	}
	os.WriteFile(marker, []byte(cacheKey), 0o644)
	return dir
}

func checkNode22() (string, string, bool) {
	node := findNode()
	if node == "" {
		return "", "未安装", false
	}
	out, err := hiddenCmd(node, "-v").Output()
	if err != nil {
		return node, "未知", false
	}
	ver := strings.TrimSpace(string(out))
	majorStr := strings.TrimPrefix(ver, "v")
	if i := strings.IndexByte(majorStr, '.'); i >= 0 {
		majorStr = majorStr[:i]
	}
	major, err := strconv.Atoi(majorStr)
	if err != nil {
		return node, ver, false
	}
	return node, ver, major >= 22
}

func themeRun(cmd string, extraArgs ...string) error {
	themeDir := ensureTheme()
	script := filepath.Join(themeDir, "install.mjs")
	if !exists(script) {
		return fmt.Errorf("包里没有 theme/")
	}
	node, ver, ok := checkNode22()
	if !ok {
		return fmt.Errorf("需要 Node.js 22+（当前: %s），皮肤汉化为可选项，不影响通道正常使用", ver)
	}
	if cmd == "install" && defaultWorkshopIndexURL != "" {
		hasWorkshopArg := false
		for _, a := range extraArgs {
			if strings.HasPrefix(a, "--workshop-url") {
				hasWorkshopArg = true
				break
			}
		}
		if !hasWorkshopArg {
			extraArgs = append(extraArgs, "--workshop-url="+defaultWorkshopIndexURL)
		}
	}
	if cmd == "install" && defaultThemeUpdateURL != "" {
		hasUpdateArg := false
		for _, a := range extraArgs {
			if strings.HasPrefix(a, "--update-url") {
				hasUpdateArg = true
				break
			}
		}
		if !hasUpdateArg {
			extraArgs = append(extraArgs, "--update-url="+defaultThemeUpdateURL)
		}
	}
	emit("执行 install.mjs "+strings.TrimSpace(cmd+" "+strings.Join(extraArgs, " "))+" …", "dim")
	cmdArgs := append([]string{script, cmd}, extraArgs...)
	c := hiddenCmd(node, cmdArgs...)
	c.Dir = themeDir
	stdout, _ := c.StdoutPipe()
	c.Stderr = c.Stdout
	if err := c.Start(); err != nil {
		return err
	}
	buf := make([]byte, 4096)
	for {
		n, err := stdout.Read(buf)
		if n > 0 {
			for _, ln := range strings.Split(string(buf[:n]), "\n") {
				if ln = strings.TrimSpace(ln); ln != "" {
					emit("  "+ln, "dim")
				}
			}
		}
		if err != nil {
			break
		}
	}
	return c.Wait()
}

func parseAGSemver(ver string) (major, minor int, ok bool) {
	s := strings.TrimSpace(ver)
	if s == "" {
		return 0, 0, false
	}
	if strings.HasPrefix(s, "v") || strings.HasPrefix(s, "V") {
		s = strings.TrimSpace(s[1:])
	}
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 4 {
		return 0, 0, false
	}
	for _, p := range parts {
		if p == "" || len(p) > 5 {
			return 0, 0, false
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return 0, 0, false
			}
		}
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || maj < 0 || min < 0 {
		return 0, 0, false
	}
	return maj, min, true
}

// agSupportsNativeChinese 判断 Antigravity 版本是否已官方原生内置简体中文（>= 2.43.0）。
func agSupportsNativeChinese(ver string) bool {
	maj, min, ok := parseAGSemver(ver)
	if !ok {
		return false
	}
	return maj > 2 || (maj == 2 && min >= 43)
}

func readJSONVersionField(raw []byte) string {
	var pkg struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &pkg) != nil {
		return ""
	}
	v := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(pkg.Version, "v"), "V"))
	if _, _, ok := parseAGSemver(v); !ok {
		return ""
	}
	return v
}

func readVersionFromASAR(asarPath string) string {
	f, err := os.Open(asarPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	root, payloadStart, payloadLen, err := skinReadASARHeader(f)
	if err != nil {
		return ""
	}
	filesMap, _ := root["files"].(map[string]any)
	entry, _ := filesMap["package.json"].(map[string]any)
	if entry == nil {
		return ""
	}
	var off int64
	switch v := entry["offset"].(type) {
	case string:
		off, err = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	case float64:
		off = int64(v)
	default:
		return ""
	}
	if err != nil || off < 0 {
		return ""
	}
	sizeF, _ := entry["size"].(float64)
	sz := int64(sizeF)
	if sz <= 0 || sz > 256*1024 || off+sz > payloadLen {
		return ""
	}
	buf := make([]byte, sz)
	if _, err := f.ReadAt(buf, payloadStart+off); err != nil {
		return ""
	}
	return readJSONVersionField(buf)
}

func readVersionFromInfoPlist(plistPath string) string {
	raw, err := os.ReadFile(plistPath)
	if err != nil || len(raw) == 0 {
		return ""
	}
	s := string(raw)
	kIdx := strings.Index(s, "<key>CFBundleShortVersionString</key>")
	if kIdx < 0 {
		return ""
	}
	rest := s[kIdx+len("<key>CFBundleShortVersionString</key>"):]
	sStart := strings.Index(rest, "<string>")
	if sStart < 0 {
		return ""
	}
	rest = rest[sStart+len("<string>"):]
	sEnd := strings.Index(rest, "</string>")
	if sEnd < 0 {
		return ""
	}
	v := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(rest[:sEnd], "v"), "V"))
	if _, _, ok := parseAGSemver(v); !ok {
		return ""
	}
	return v
}

func agVersion(dir string) string {
	if dir == "" {
		return ""
	}
	resDir := antigravityResourcesDir(dir)
	if v := readVersionFromASAR(filepath.Join(resDir, "app.asar")); v != "" {
		return v
	}
	for _, pkgPath := range []string{
		filepath.Join(resDir, "app", "package.json"),
		filepath.Join(dir, "package.json"),
	} {
		if raw, err := os.ReadFile(pkgPath); err == nil {
			if v := readJSONVersionField(raw); v != "" {
				return v
			}
		}
	}
	if v := readVersionFromInfoPlist(filepath.Join(filepath.Dir(resDir), "Info.plist")); v != "" {
		return v
	}
	return ""
}

func agBuildFingerprint(dir string) string {
	if dir == "" {
		return ""
	}
	if v := agVersion(dir); v != "" {
		return v
	}
	st, err := os.Stat(filepath.Join(antigravityResourcesDir(dir), "app.asar"))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d.%d", st.Size(), st.ModTime().Unix())
}

func themeInstalled() bool {
	if hasThemeScheduledTaskFn() {
		return true
	}
	return exists(filepath.Join(homeDir(), ".gemini", "antigravity", "theme-patch", "core", "manifest.json")) ||
		exists(filepath.Join(homeDir(), ".antigravity-theme"))
}

// disableGatewayForOfficial 无损切回官方模式：还原 LS、移除 ag-gateway.txt 与更新锁，保留全部 KEY、皮肤与 agy-fast。
func disableGatewayForOfficial(dir string) (bool, error) {
	bin, ls, orig := antigravityLSPaths(dir)
	cfgFile := filepath.Join(bin, "ag-gateway.txt")
	changed := false

	if exists(orig) {
		if isRunning("Antigravity") && os.Getenv("AG_NO_KILL") == "" && !isRunningUnderGoTest() {
			emit("关闭 Antigravity 以还原官方文件…", "dim")
			killAppProcess("Antigravity")
			time.Sleep(2 * time.Second)
		}
		if err := copyFile(orig, ls); err != nil {
			return changed, err
		}
		_ = os.Chmod(ls, 0o755)
		_ = os.Remove(orig)
		_ = resignAppIfNeeded(dir)
		changed = true
	}
	if exists(cfgFile) {
		if err := os.Remove(cfgFile); err != nil {
			return changed, err
		}
		changed = true
	}
	if exists(filepath.Join(antigravityResourcesDir(dir), "app-update.yml.google")) {
		restoreAutoUpdate(dir)
		changed = true
	}
	restoreLegacyTokenIfBackedUp()
	return changed, nil
}

// runReset：还原官方 LS / 配置 / KEY 及已接入平台配置。
func runReset() {
	dir := resolveDir()
	if dir != "" {
		bin, ls, orig := antigravityLSPaths(dir)
		if isRunning("Antigravity") {
			emit("关闭 Antigravity…", "dim")
			killAppProcess("Antigravity")
			time.Sleep(2 * time.Second)
		}
		if exists(orig) {
			if err := copyFile(orig, ls); err != nil {
				emit("还原 language_server 失败: "+err.Error(), "err")
			} else {
				_ = os.Chmod(ls, 0o755)
				os.Remove(orig)
				_ = resignAppIfNeeded(dir)
				emit("已还原官方 language_server", "ok")
			}
		}
		os.Remove(filepath.Join(bin, "ag-gateway.txt"))
		emit("已删除端点配置", "ok")
		restoreAutoUpdate(dir)
		emit("已还原自动更新配置", "ok")
	}
	if restoreLegacyTokenIfBackedUp() {
		emit("已还原原 Google token", "ok")
	} else {
		tp := legacyTokenPath()
		if exists(tp) && strings.Contains(readFileString(tp), "ag-gateway.local") {
			os.Remove(tp)
			emit("已清理旧版伪造 token", "ok")
		}
	}
	restoreAllPlatformsOnReset()
	setMu.Lock()
	cfg.Keys = nil
	cfg.CurrentID = ""
	cfg.Key = ""
	cfg.ThemeDone = false
	cfg.Mode = "gateway"
	setMu.Unlock()
	saveSettings()
	emit("已清空保存的 KEY", "ok")
	emit("清理完成，已恢复官方状态", "ok")
}

func launchApp(dir string, restart bool) {
	if restart && isRunning("Antigravity") && os.Getenv("AG_NO_KILL") == "" {
		emit("配置有更新，重启 Antigravity 生效…", "dim")
		killAppProcess("Antigravity")
		time.Sleep(2500 * time.Millisecond)
	}
	if isRunning("Antigravity") && os.Getenv("AG_NO_KILL") == "" && !isRunningUnderGoTest() {
		emit("Antigravity 已在运行", "ok")
		return
	}
	emit("启动 Antigravity…", "ok")
	if err := launchAntigravityApp(dir); err != nil {
		emit("启动失败: "+err.Error(), "err")
		return
	}
	emit("已打开", "ok")
}

// ---------- 配置写入 ----------

func applyShim(dir string) (bool, error) {
	bin, ls, orig := antigravityLSPaths(dir)
	os.MkdirAll(bin, 0o755)
	if !exists(orig) {
		emit("备份官方 language_server…", "dim")
		if err := copyFile(ls, orig); err != nil {
			return false, err
		}
		_ = os.Chmod(orig, 0o755)
	}
	if len(shimBytes()) == 0 {
		return false, fmt.Errorf("垫片解压失败（当前平台未内嵌垫片）")
	}
	if fileSize(ls) == int64(len(shimBytes())) {
		emit("垫片已就位", "ok")
		return false, nil
	}
	if isRunning("Antigravity") && os.Getenv("AG_NO_KILL") == "" && !isRunningUnderGoTest() {
		emit("Antigravity 在运行，先关闭…", "dim")
		killAppProcess("Antigravity")
		time.Sleep(2500 * time.Millisecond)
	}
	if err := writeBytes(ls, shimBytes()); err != nil {
		return false, err
	}
	_ = os.Chmod(ls, 0o755)
	if err := resignAppIfNeeded(dir); err != nil {
		emit("应用签名提示: "+err.Error(), "dim")
	}
	emit("垫片已就位", "ok")
	return true, nil
}

// writeGatewayConfig 加密写入官方 Enterprise Gateway 环境变量配置（无明文 KEY 落盘）。
func writeGatewayConfig(dir, ep, key string) (bool, error) {
	ep = strings.TrimRight(strings.TrimSpace(ep), "/")
	key = strings.TrimSpace(key)
	if ep == "" {
		return false, fmt.Errorf("endpoint 为空")
	}
	if key == "" {
		return false, fmt.Errorf("KEY 为空")
	}
	gwURL := ep
	if !strings.HasSuffix(strings.ToLower(gwURL), "/v1") {
		gwURL += "/v1"
	}
	envMap := map[string]string{
		"AGY_LLM_GATEWAY_URL":           gwURL,
		"AGY_LLM_GATEWAY_API_KEY":       key,
		"AGY_LLM_GATEWAY_WIRE_PROTOCOL": "openai",
	}
	bin, _, _ := antigravityLSPaths(dir)
	cfgPath := filepath.Join(bin, "ag-gateway.txt")
	if cur, err := os.ReadFile(cfgPath); err == nil {
		cur = bytes.TrimPrefix(cur, []byte{0xEF, 0xBB, 0xBF})
		var existing struct {
			DisableTelemetry bool   `json:"disableTelemetry"`
			EnvEnc           string `json:"envEnc"`
		}
		if json.Unmarshal(cur, &existing) == nil && existing.DisableTelemetry && existing.EnvEnc != "" {
			if plain, uerr := unprotect(existing.EnvEnc); uerr == nil {
				var oldEnv map[string]string
				if json.Unmarshal(plain, &oldEnv) == nil && reflect.DeepEqual(oldEnv, envMap) {
					emit("通道配置已是最新", "ok")
					return false, nil
				}
			}
		}
	}
	rawEnv, err := json.Marshal(envMap)
	if err != nil {
		return false, err
	}
	enc, err := protect(rawEnv)
	if err != nil {
		return false, fmt.Errorf("DPAPI 加密配置失败: %w", err)
	}
	payload := map[string]any{
		"disableTelemetry": true,
		"envEnc":           enc,
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return false, err
	}
	if err := atomicWriteFile(cfgPath, b, 0o600); err != nil {
		return false, err
	}
	emit("通道与加密 KEY 已写入", "ok")
	return true, nil
}

// protectAutoUpdate 备份并接管 app-update.yml，防止官方自动更新覆盖垫片。
func protectAutoUpdate(dir string) error {
	resDir := antigravityResourcesDir(dir)
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		return err
	}
	upd := filepath.Join(resDir, "app-update.yml")
	bak := upd + ".google"
	if exists(upd) && !exists(bak) {
		if err := copyFile(upd, bak); err != nil {
			return err
		}
	}
	setMu.Lock()
	feed := strings.TrimSpace(cfg.FeedURL)
	setMu.Unlock()
	if !strings.HasPrefix(feed, "http://") && !strings.HasPrefix(feed, "https://") {
		feed = "http://127.0.0.1:1/disabled-by-aghub/"
	}
	content := fmt.Sprintf("provider: generic\nurl: %s\nupdaterCacheDirName: antigravity-updater\n", feed)
	if err := writeBytes(upd, []byte(content)); err != nil {
		return err
	}
	emit("已锁定自动更新通道", "ok")
	return nil
}

// restoreAutoUpdate 还原被接管的 app-update.yml。
func restoreAutoUpdate(dir string) {
	upd := filepath.Join(antigravityResourcesDir(dir), "app-update.yml")
	bak := upd + ".google"
	if exists(bak) {
		if err := copyFile(bak, upd); err == nil {
			os.Remove(bak)
		}
	}
}

func legacyTokenPath() string {
	if p := os.Getenv("AG_TOKEN_FILE"); p != "" {
		return p
	}
	return filepath.Join(homeDir(), ".gemini", "jetski-standalone-oauth-token")
}

// restoreLegacyTokenIfBackedUp 还原旧版助手备份的 Google OAuth token，避免干扰新直连模式。
func restoreLegacyTokenIfBackedUp() bool {
	p := legacyTokenPath()
	bak := p + ".bak-ag"
	if !exists(bak) {
		return false
	}
	if err := copyFile(bak, p); err == nil {
		os.Remove(bak)
		return true
	}
	return false
}

// ---------- 定位安装 ----------

func resolveDir() string {
	setMu.Lock()
	pinned := cfg.InstallDir
	setMu.Unlock()
	if pinned == "" {
		if envDir, hasEnv := os.LookupEnv("AG_INSTALL_DIR"); hasEnv {
			if envDir != "" && isInstallDir(envDir) {
				return envDir
			}
			if isRunningUnderGoTest() {
				return ""
			}
		}
	}
	if pinned != "" && isInstallDir(pinned) {
		return pinned
	}
	return detectAntigravityInstallDir()
}
