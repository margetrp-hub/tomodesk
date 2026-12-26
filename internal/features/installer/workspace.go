package installer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/security"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/memory"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ---------- 托管运行时、用户私有下载缓存与统一工作目录安全防护 ----------

func managedRuntimeRoot() string {
	if custom := strings.TrimSpace(os.Getenv("OHLAO_RUNTIME_DIR")); custom != "" {
		return filepath.Clean(custom)
	}
	if BootstrapTargetOS == "windows" {
		lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if lad == "" {
			lad = filepath.Join(host.HomeDir(), "AppData", "Local")
		}
		return filepath.Join(lad, "OHLAO", "runtime")
	}
	return filepath.Join(host.HomeDir(), ".local", "share", "ohlao", "runtime")
}

func managedAppsRoot() string {
	if custom := strings.TrimSpace(os.Getenv("OHLAO_APPS_DIR")); custom != "" {
		return filepath.Clean(custom)
	}
	if BootstrapTargetOS == "windows" {
		lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if lad == "" {
			lad = filepath.Join(host.HomeDir(), "AppData", "Local")
		}
		return filepath.Join(lad, "OHLAO", "apps")
	}
	return filepath.Join(host.HomeDir(), ".local", "share", "ohlao", "apps")
}

// bootstrapDownloadCacheDir 使用当前用户私有 0700 目录（绝不使用共享 %TEMP% 或 /tmp）
func bootstrapDownloadCacheDir() string {
	if custom := strings.TrimSpace(os.Getenv("OHLAO_DL_CACHE_DIR")); custom != "" {
		return filepath.Clean(custom)
	}
	if BootstrapTargetOS == "windows" {
		lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if lad == "" {
			lad = filepath.Join(host.HomeDir(), "AppData", "Local")
		}
		return filepath.Join(lad, "OHLAO", "cache", "downloads")
	}
	if uc, err := os.UserCacheDir(); err == nil && strings.TrimSpace(uc) != "" {
		return filepath.Join(uc, "ohlao", "downloads")
	}
	return filepath.Join(host.HomeDir(), ".local", "share", "ohlao", "cache", "downloads")
}

func EnsureSafePrivateCacheDir() (string, error) {
	dlDir := bootstrapDownloadCacheDir()
	parent := filepath.Dir(dlDir)
	if st, err := os.Lstat(parent); err == nil && st.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("安全拦截：缓存父目录为符号链接")
	}
	if err := os.MkdirAll(dlDir, 0o700); err != nil {
		return "", err
	}
	st, err := os.Lstat(dlDir)
	if err != nil {
		return "", err
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return "", fmt.Errorf("安全拦截：下载缓存目录状态异常")
	}
	return dlDir, nil
}

func ManagedPortableNodeDir() string {
	return filepath.Join(managedRuntimeRoot(), "node")
}

func ManagedPortableNodeBinDir() string {
	if BootstrapTargetOS == "windows" {
		return ManagedPortableNodeDir()
	}
	return filepath.Join(ManagedPortableNodeDir(), "bin")
}

func managedNpmGlobalDir() string {
	return filepath.Join(managedRuntimeRoot(), "npm-global")
}

func ManagedNpmGlobalBinDir() string {
	if BootstrapTargetOS == "windows" {
		return managedNpmGlobalDir()
	}
	return filepath.Join(managedNpmGlobalDir(), "bin")
}

func workspacePrefsFilePath() string {
	return filepath.Join(host.AppDataDir(), host.AppName(), "workspace-prefs.json")
}

func defaultUnifiedWorkspaceDir() string {
	return filepath.Join(host.HomeDir(), "OHLAO-Workspace")
}

type unifiedWorkspacePrefs struct {
	WorkspaceDir string   `json:"workspaceDir"`
	ExtraDirs    []string `json:"extraDirs,omitempty"`
	UpdatedAt    string   `json:"updatedAt"`
}

func LoadUnifiedWorkspacePrefs() (primary string, isDefault bool, extras []string) {
	def := defaultUnifiedWorkspaceDir()
	raw, err := os.ReadFile(workspacePrefsFilePath())
	if err != nil {
		return def, true, nil
	}
	var prefs unifiedWorkspacePrefs
	if json.Unmarshal(raw, &prefs) != nil {
		return def, true, nil
	}
	primary = def
	isDefault = true
	if strings.TrimSpace(prefs.WorkspaceDir) != "" {
		if validated, verr := validateCustomWorkspaceDirInput(prefs.WorkspaceDir); verr == nil {
			primary = validated
			isDefault = strings.EqualFold(validated, filepath.Clean(def))
		}
	}
	seen := map[string]bool{strings.ToLower(filepath.Clean(primary)): true}
	for _, ex := range prefs.ExtraDirs {
		if v, verr := validateCustomWorkspaceDirInput(ex); verr == nil {
			k := strings.ToLower(filepath.Clean(v))
			if !seen[k] {
				seen[k] = true
				extras = append(extras, v)
			}
		}
	}
	return primary, isDefault, extras
}

func ResolveUnifiedWorkspaceDir() (dir string, isDefault bool) {
	p, isDef, _ := LoadUnifiedWorkspacePrefs()
	return p, isDef
}

func saveUnifiedWorkspacePrefs(primary string, extras []string) error {
	p := workspacePrefsFilePath()
	cleanPrimary := strings.TrimSpace(primary)
	cleanExtras := make([]string, 0, len(extras))
	seen := map[string]bool{}
	if cleanPrimary != "" {
		cleanPrimary = filepath.Clean(cleanPrimary)
		seen[strings.ToLower(cleanPrimary)] = true
	}
	for _, ex := range extras {
		s := strings.TrimSpace(ex)
		if s == "" {
			continue
		}
		c := filepath.Clean(s)
		k := strings.ToLower(c)
		if seen[k] {
			continue
		}
		seen[k] = true
		cleanExtras = append(cleanExtras, c)
	}
	if cleanPrimary == "" && len(cleanExtras) == 0 {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := fsutil.MarshalJSONPrettyNoEscape(unifiedWorkspacePrefs{
		WorkspaceDir: cleanPrimary,
		ExtraDirs:    cleanExtras,
		UpdatedAt:    time.Now().Format(time.RFC3339),
	})
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(p, b, 0o600)
}

func initUnifiedWorkspaceStructure(wsDir string) error {
	clean, err := validateCustomWorkspaceDirInput(wsDir)
	if err != nil {
		return err
	}
	for _, sub := range []string{"", "projects", "chats", "downloads"} {
		target := clean
		if sub != "" {
			target = filepath.Join(clean, sub)
		}
		if err := os.MkdirAll(target, 0o755); err != nil {
			return fmt.Errorf("创建目录 %s 失败: %w", target, err)
		}
	}
	return nil
}

func SaveUnifiedWorkspacePref(wsDir string) error {
	_, _, extras := LoadUnifiedWorkspacePrefs()
	return saveUnifiedWorkspacePrefs(wsDir, extras)
}

func isUNCOrDevicePath(p string) bool { return security.IsUNCOrDevicePath(p) }

func isDriveOrFilesystemRoot(clean string) bool { return security.IsDriveOrFilesystemRoot(clean) }

func forbiddenSystemRootPrefixes() []string { return security.ForbiddenSystemRootPrefixes() }

func pathFallsUnderForbiddenSystemDir(p string, forbidden []string) bool {
	return security.PathFallsUnderForbiddenSystemDir(p, forbidden)
}

func deepestExistingAncestor(cleanPath string) (string, string) {
	return security.DeepestExistingAncestor(cleanPath)
}

// validateCustomWorkspaceDirInput 委托 internal/core/security 严格校验本地工作目录路径。
func validateCustomWorkspaceDirInput(raw string) (string, error) {
	return security.ValidateCustomWorkspaceDirInput(raw)
}

func writeBootstrapJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

func ScrubBootstrapSecret(s string, extraSecret string) string {
	if s == "" {
		return ""
	}
	out := s
	trimmed := strings.TrimSpace(extraSecret)
	if len(trimmed) >= 6 {
		out = strings.ReplaceAll(out, trimmed, textutil.MaskKey(trimmed))
	}
	out = memory.RedactDiagnosticSecrets(out)
	out = gateSkTokenRe.ReplaceAllString(out, "[REDACTED_KEY]")
	out = gateBearerRe.ReplaceAllString(out, "Bearer [REDACTED]")
	out = gateBasicAuthURLRe.ReplaceAllString(out, "https://[REDACTED]@")
	return out
}

func isAllowedBootstrapHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if idx := strings.IndexByte(h, ':'); idx >= 0 {
		h = h[:idx]
	}
	if allowedBootstrapDownloadHosts[h] {
		return true
	}
	for _, suf := range []string{
		".githubusercontent.com",
		".npmmirror.com",
		".nodejs.org",
		".cursor.com",
		".claude.ai",
		".anthropic.com",
		".openai.com",
		".opencode.ai",
		".cherry-ai.com",
		".chatboxai.app",
		".zed.dev",
		".factory.ai",
		".codebuddy.ai",
		".kimi.com",
		".visualstudio.com",
	} {
		if strings.HasSuffix(h, suf) {
			return true
		}
	}
	return false
}

func ValidateBootstrapHTTPSURL(rawURL string) (*neturl.URL, error) {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("无效的官方地址")
	}
	if u.User != nil {
		return nil, fmt.Errorf("禁止包含凭据的下载链接")
	}
	if BootstrapAllowLoopbackHTTPInTest && strings.EqualFold(u.Scheme, "http") {
		hostOnly := strings.Split(u.Host, ":")[0]
		if hostOnly == "127.0.0.1" || hostOnly == "localhost" {
			return u, nil
		}
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("安全策略仅允许 HTTPS 下载源")
	}
	if !isAllowedBootstrapHost(u.Hostname()) {
		return nil, fmt.Errorf("下载源域名不在官方白名单内: %s", u.Hostname())
	}
	return u, nil
}

func newBootstrapHTTPClient(timeout time.Duration) *http.Client {
	tr := BootstrapHTTPTransport
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return fmt.Errorf("重定向次数过多")
			}
			_, err := ValidateBootstrapHTTPSURL(req.URL.String())
			return err
		},
	}
}

func bootstrapLookPath(name string) (string, error) {
	if BootstrapLookPathOverride != nil {
		return BootstrapLookPathOverride(name)
	}
	return exec.LookPath(name)
}

func buildEnvWithManagedPaths(extraEnv []string) []string {
	env := os.Environ()
	prepend := []string{
		ManagedPortableNodeBinDir(),
		ManagedNpmGlobalBinDir(),
		filepath.Join(host.HomeDir(), ".local", "bin"),
	}
	sep := string(os.PathListSeparator)
	pathIdx := -1
	curPath := ""
	for i, kv := range env {
		if eq := strings.IndexByte(kv, '='); eq > 0 && strings.EqualFold(kv[:eq], "PATH") {
			pathIdx = i
			curPath = kv[eq+1:]
			break
		}
	}
	merged := mergePathEntries(prepend, curPath, sep, BootstrapTargetOS == "windows")
	if pathIdx >= 0 {
		env[pathIdx] = "PATH=" + merged
	} else {
		env = append(env, "PATH="+merged)
	}
	if len(extraEnv) > 0 {
		env = append(env, extraEnv...)
	}
	return env
}

func mergePathEntries(prepend []string, existing string, sep string, caseInsensitive bool) string {
	seen := map[string]bool{}
	normKey := func(p string) string {
		c := strings.TrimRight(strings.TrimSpace(p), `\/`)
		if caseInsensitive {
			c = strings.ToLower(c)
		}
		return c
	}
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		k := normKey(p)
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, p)
	}
	for _, d := range prepend {
		add(d)
	}
	for _, part := range strings.Split(existing, sep) {
		add(part)
	}
	return strings.Join(out, sep)
}

// runBootstrapHiddenCmd 全程使用 hiddenCmd 无黑框执行，并在 ctx 取消时立即终止子进程
func runBootstrapHiddenCmd(ctx context.Context, name string, args []string, extraEnv []string) (string, error) {
	if BootstrapCmdRunnerOverride != nil {
		return BootstrapCmdRunnerOverride(ctx, name, args, extraEnv)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	cmd := sysutil.HiddenCmd(name, args...)
	cmd.Env = buildEnvWithManagedPaths(extraEnv)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	if err := cmd.Start(); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	select {
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
		return ScrubBootstrapSecret(buf.String(), ""), ctx.Err()
	case err := <-done:
		return ScrubBootstrapSecret(buf.String(), ""), err
	}
}

// ensureManagedDirsInPath 将托管 node 与 npm-global 加入当前进程 PATH，并通过原生 Win32 API 更新用户级 Path（零 reg.exe 调用，绝不触碰 HKLM）
func ensureManagedDirsInPath(dirs ...string) error {
	var valid []string
	for _, d := range dirs {
		if strings.TrimSpace(d) != "" {
			valid = append(valid, filepath.Clean(d))
		}
	}
	if len(valid) == 0 {
		return nil
	}
	sep := string(os.PathListSeparator)
	mergedProc := mergePathEntries(valid, os.Getenv("PATH"), sep, BootstrapTargetOS == "windows")
	_ = os.Setenv("PATH", mergedProc)

	if BootstrapPersistUserPathOverride != nil {
		return BootstrapPersistUserPathOverride(valid)
	}
	if textutil.IsRunningUnderGoTest() {
		return nil
	}
	if BootstrapTargetOS != "windows" {
		return persistUnixShellManagedPath(valid)
	}
	existingUserPath, _ := host.QueryUserEnv("Path")
	mergedUser := mergePathEntries(valid, existingUserPath, ";", true)
	if mergedUser == strings.TrimSpace(existingUserPath) || len(mergedUser) > 8000 {
		return nil
	}
	return host.SetUserEnv("Path", mergedUser, true)
}

func persistUnixShellManagedPath(dirs []string) error {
	if textutil.IsRunningUnderGoTest() {
		return nil
	}
	markerStart := "# >>> OHLAO-RUNTIME-PATH-START >>>"
	markerEnd := "# <<< OHLAO-RUNTIME-PATH-END <<<"
	var quoted []string
	for _, d := range dirs {
		quoted = append(quoted, strings.ReplaceAll(d, `"`, `\"`))
	}
	block := fmt.Sprintf("\n%s\nexport PATH=\"%s:$PATH\"\n%s\n", markerStart, strings.Join(quoted, ":"), markerEnd)
	rcName := ".zshrc"
	if BootstrapTargetOS != "darwin" {
		rcName = ".bashrc"
	}
	rcPath := filepath.Join(host.HomeDir(), rcName)
	raw, _ := os.ReadFile(rcPath)
	content := string(raw)
	if strings.Contains(content, markerStart) {
		return nil
	}
	return fsutil.AtomicWriteFile(rcPath, []byte(strings.TrimRight(content, "\n")+block), 0o644)
}

func openBootstrapURL(rawURL string) error {
	u, err := ValidateBootstrapHTTPSURL(rawURL)
	if err != nil {
		return err
	}
	if BootstrapOpenURLOverride != nil {
		return BootstrapOpenURLOverride(u.String())
	}
	if textutil.IsRunningUnderGoTest() {
		return nil
	}
	return host.OpenURI(u.String())
}

// createAppDesktopShortcut 使用原生 COM IShellLinkW / POSIX 软链创建快捷方式（零子进程调用）
func createAppDesktopShortcut(targetExe, shortcutTitle string) error {
	if BootstrapShortcutOverride != nil {
		return BootstrapShortcutOverride(targetExe, shortcutTitle)
	}
	if textutil.IsRunningUnderGoTest() {
		return nil
	}
	desktopDir := filepath.Join(host.HomeDir(), "Desktop")
	if !fsutil.Exists(desktopDir) {
		return nil
	}
	lnk := filepath.Join(desktopDir, shortcutTitle+".lnk")
	return host.CreatePlatformShortcut(lnk, targetExe, filepath.Dir(targetExe))
}
