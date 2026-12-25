//go:build !windows

package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	keychainAccount = "vault-key"
)

func appData() string {
	if custom := strings.TrimSpace(os.Getenv("AG_APPDATA")); custom != "" {
		return custom
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(homeDir(), "Library", "Application Support")
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return xdg
	}
	return filepath.Join(homeDir(), ".config")
}

func getOrCreateVaultKey() ([]byte, error) {
	// 1. macOS 优先读写系统钥匙串（Keychain）
	if runtime.GOOS == "darwin" && os.Getenv("AG_DISABLE_KEYCHAIN") == "" {
		if out, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", keychainService, "-a", keychainAccount, "-w").Output(); err == nil {
			if key, derr := hex.DecodeString(strings.TrimSpace(string(out))); derr == nil && len(key) == 32 {
				return key, nil
			}
		}
	}
	// 2. 检查本机 0600 密钥文件
	keyDir := filepath.Join(appData(), appName)
	keyPath := filepath.Join(keyDir, ".vault.key")
	if raw, err := os.ReadFile(keyPath); err == nil {
		if key, derr := hex.DecodeString(strings.TrimSpace(string(raw))); derr == nil && len(key) == 32 {
			return key, nil
		}
	}
	// 3. 首次生成 32 字节随机 AES-256 密钥
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	hexKey := hex.EncodeToString(key)
	if runtime.GOOS == "darwin" && os.Getenv("AG_DISABLE_KEYCHAIN") == "" {
		if err := exec.Command("/usr/bin/security", "add-generic-password", "-U", "-s", keychainService, "-a", keychainAccount, "-w", hexKey).Run(); err == nil {
			// 同时保留一份 0600 密钥文件，确保无交互子进程（如 language_server 垫片）稳定读取
			_ = os.MkdirAll(keyDir, 0o700)
			_ = os.WriteFile(keyPath, []byte(hexKey+"\n"), 0o600)
			return key, nil
		}
	}
	if err := os.MkdirAll(keyDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(keyPath, []byte(hexKey+"\n"), 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

// protect 使用本机 AES-256-GCM 加密（macOS 结合 Keychain + 0600 密钥存储）
func protect(plain []byte) (string, error) {
	key, err := getOrCreateVaultKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plain, nil)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

func unprotect(enc string) ([]byte, error) {
	enc = strings.TrimSpace(enc)
	if !strings.HasPrefix(enc, "v1:") {
		return nil, fmt.Errorf("unsupported cipher format")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, "v1:"))
	if err != nil {
		return nil, err
	}
	key, err := getOrCreateVaultKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return nil, fmt.Errorf("ciphertext too short")
	}
	return gcm.Open(nil, raw[:ns], raw[ns:], nil)
}

func runWebview(_ string) bool                  { return false }
func startDrag()                                {}
func startResize(_ string)                      {}
func minimizeWindow()                           {}
func toggleMaximizeWindow() bool                { return false }
func isWindowMaximized() bool                   { return false }
func applyWindowThemeNative(_, _, _ string)     {}

func findChromiumAppBrowser() string {
	if runtime.GOOS == "darwin" {
		for _, p := range []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
		} {
			if exists(p) {
				return p
			}
		}
		return ""
	}
	for _, n := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

func openWindow(url string) {
	if browser := findChromiumAppBrowser(); browser != "" {
		cmd := exec.Command(browser,
			"--app="+url,
			fmt.Sprintf("--window-size=%d,%d", winW, winH),
			"--user-data-dir="+filepath.Join(appData(), appName, "browser-profile"),
			"--no-first-run",
			"--no-default-browser-check",
		)
		if err := cmd.Start(); err == nil {
			return
		}
	}
	openSystemTarget(url)
}

func shellExecuteOpenURI(uri string) error {
	trimmed := strings.TrimSpace(uri)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\x00") {
		return fmt.Errorf("不支持的协议链接")
	}
	lu := strings.ToLower(trimmed)
	if !strings.HasPrefix(lu, "magpie://") &&
		!strings.HasPrefix(lu, "https://") &&
		!strings.HasPrefix(lu, "cherrystudio://providers/api-keys?") {
		return fmt.Errorf("不支持的协议链接")
	}
	if u, err := neturl.Parse(trimmed); err != nil || u.User != nil {
		return fmt.Errorf("不支持或包含非法凭据的协议链接")
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	if err := exec.Command(opener, trimmed).Start(); err != nil {
		return fmt.Errorf("系统未能唤起目标协议: %w", err)
	}
	return nil
}

func shellExecuteInDir(targetPath, workDir string) error {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	cmd := exec.Command(opener, targetPath)
	if strings.TrimSpace(workDir) != "" {
		cmd.Dir = workDir
	}
	return cmd.Start()
}

func createPlatformShortcut(lnkPath, targetPath, _ string) error {
	dst := strings.TrimSuffix(lnkPath, ".lnk")
	_ = os.Remove(dst)
	return os.Symlink(targetPath, dst)
}

func readWindowsShortcutTarget(_ string) string {
	return ""
}

func platformQueryUserEnv(name string) (string, bool) {
	v, ok := os.LookupEnv(name)
	return v, ok && strings.TrimSpace(v) != ""
}

func platformSetUserEnv(name, val string, _ bool) error {
	return os.Setenv(name, val)
}

func platformDeleteUserEnv(name string) error {
	return os.Unsetenv(name)
}

func openSystemTarget(target string) {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	_ = exec.Command(opener, target).Start()
}

func openFolderInFileManager(dir string) {
	openSystemTarget(dir)
}

func pickDirectoryDialog() string {
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("osascript", "-e", `POSIX path of (choose folder with prompt "选择 Antigravity 应用目录")`).Output()
		if err == nil {
			return strings.TrimRight(strings.TrimSpace(string(out)), "/")
		}
	}
	return ""
}

func pickSkinMediaFileDialog(kind string) (string, error) {
	if runtime.GOOS == "darwin" {
		script := `POSIX path of (choose file of type {"png", "jpg", "jpeg", "webp", "gif"} with prompt "选择高清桌面背景图片")`
		switch strings.ToLower(strings.TrimSpace(kind)) {
		case "splash":
			script = `POSIX path of (choose file of type {"png", "jpg", "jpeg", "webp", "gif", "mp4", "webm"} with prompt "选择启动画面图片或视频")`
		case "agtheme":
			script = `POSIX path of (choose file of type {"agtheme", "zip"} with prompt "选择 .agtheme 或 ZIP 主题包")`
		}
		out, err := exec.Command("osascript", "-e", script).Output()
		if err != nil {
			return "", nil
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", nil
}

func skinMediaOpenFileStructSize() uintptr {
	return 0
}

func createDesktopShortcutImpl() error {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return fmt.Errorf("无法定位当前程序路径")
	}
	target := exe
	// 若运行在 .app 包内部，指向整个 .app 目录
	if idx := strings.Index(exe, ".app/"); idx > 0 {
		target = exe[:idx+4]
	}
	linkName := strings.TrimSuffix(shortcutName, ".lnk")
	dst := filepath.Join(homeDir(), "Desktop", linkName)
	_ = os.Remove(dst)
	return os.Symlink(target, dst)
}

func hiddenCmd(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

func noConsoleCmd(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

func newConsoleCmd(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

func isRunning(name string) bool {
	if err := exec.Command("pgrep", "-x", name).Run(); err == nil {
		return true
	}
	if runtime.GOOS == "darwin" {
		return exec.Command("pgrep", "-f", "/"+name+".app/").Run() == nil
	}
	return false
}

func killAppProcess(name string) {
	if runtime.GOOS == "darwin" {
		_ = exec.Command("osascript", "-e", fmt.Sprintf(`tell application "%s" to quit`, name)).Run()
	}
	_ = exec.Command("pkill", "-x", name).Run()
}

func hasThemeScheduledTask() bool { return false }
func deleteThemeScheduledTask()   {}

func antigravityResourcesDir(dir string) string {
	if runtime.GOOS == "darwin" && strings.HasSuffix(strings.ToLower(strings.TrimRight(dir, "/")), ".app") {
		return filepath.Join(dir, "Contents", "Resources")
	}
	return filepath.Join(dir, "resources")
}

func antigravityLSPaths(dir string) (binDir, lsPath, origPath string) {
	res := antigravityResourcesDir(dir)
	binDir = filepath.Join(res, "bin")
	lsPath = filepath.Join(binDir, "language_server")
	origPath = filepath.Join(binDir, "language_server.orig")
	// 兼容部分 macOS 版本位于 app/extensions/antigravity/bin 下
	if !exists(lsPath) && !exists(origPath) {
		altDir := filepath.Join(res, "app", "extensions", "antigravity", "bin")
		for _, cand := range []string{"language_server_macos_arm", "language_server_macos_x64", "language_server"} {
			p := filepath.Join(altDir, cand)
			if exists(p) || exists(filepath.Join(altDir, "language_server.orig")) {
				return altDir, p, filepath.Join(altDir, "language_server.orig")
			}
		}
	}
	return
}

func isInstallDir(p string) bool {
	if p == "" {
		return false
	}
	_, lsPath, origPath := antigravityLSPaths(p)
	return exists(lsPath) || exists(origPath)
}

func detectAntigravityInstallDir() string {
	candidates := []string{
		"/Applications/Antigravity.app",
		filepath.Join(homeDir(), "Applications", "Antigravity.app"),
	}
	for _, p := range candidates {
		if isInstallDir(p) {
			return p
		}
	}
	return ""
}

func launchAntigravityApp(dir string) error {
	if runtime.GOOS == "darwin" && strings.HasSuffix(strings.ToLower(strings.TrimRight(dir, "/")), ".app") {
		return exec.Command("open", "-a", dir).Start()
	}
	c := exec.Command(filepath.Join(dir, "antigravity"))
	c.Dir = dir
	return c.Start()
}

func resignAppIfNeeded(dir string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	if !strings.HasSuffix(strings.ToLower(strings.TrimRight(dir, "/")), ".app") {
		return nil
	}
	if _, err := exec.LookPath("codesign"); err != nil {
		return nil
	}
	out, err := exec.Command("codesign", "--force", "--deep", "--sign", "-", dir).CombinedOutput()
	if err != nil {
		return fmt.Errorf("codesign 重签失败: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func nodeBinName() string { return "node" }

func nodeArchiveSuffix() string {
	if runtime.GOOS == "darwin" {
		if runtime.GOARCH == "arm64" {
			return "-darwin-arm64.tar.gz"
		}
		return "-darwin-x64.tar.gz"
	}
	if runtime.GOARCH == "arm64" {
		return "-linux-arm64.tar.gz"
	}
	return "-linux-x64.tar.gz"
}

func extraNodeCandidates() []string {
	return []string{
		"/opt/homebrew/bin/node",
		"/usr/local/bin/node",
	}
}

func extractNode22Archive(archivePath, destExe string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)

	if err := os.MkdirAll(filepath.Dir(destExe), 0o755); err != nil {
		return err
	}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg && strings.HasSuffix(filepath.ToSlash(hdr.Name), "/bin/node") {
			tmpExe := destExe + ".tmp"
			out, err := os.OpenFile(tmpExe, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				os.Remove(tmpExe)
				return err
			}
			if err := out.Close(); err != nil {
				os.Remove(tmpExe)
				return err
			}
			return os.Rename(tmpExe, destExe)
		}
	}
	return fmt.Errorf("压缩包内未找到 bin/node")
}

func extraMagpieCandidates() []string {
	return []string{
		"/opt/homebrew/bin/magpie",
		"/usr/local/bin/magpie",
		filepath.Join(homeDir(), ".local", "bin", "magpie"),
		"/Applications/Magpie.app/Contents/MacOS/magpie",
		filepath.Join(homeDir(), "Applications", "Magpie.app", "Contents", "MacOS", "magpie"),
	}
}

func platformLocalAppDir(sub string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(homeDir(), "Library", "Application Support", sub)
	}
	return filepath.Join(homeDir(), ".local", "share", sub)
}

func officialManifestURL() string {
	if runtime.GOOS == "darwin" {
		if runtime.GOARCH == "arm64" {
			return "https://antigravity-hub-auto-updater-974169037036.us-central1.run.app/manifest/latest-arm64-mac.yml"
		}
		return "https://antigravity-hub-auto-updater-974169037036.us-central1.run.app/manifest/latest-x64-mac.yml"
	}
	return "https://antigravity-hub-auto-updater-974169037036.us-central1.run.app/manifest/latest-x64-win.yml"
}
