//go:build !windows

package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func focusMainWindow()  {}
func hideWindowToTray() {}

// registerDeepLinkProtocol registers the edition-configured scheme
// (deepLinkScheme; OSS default "tomodesk", downstream editions their own)
// as a user-level URL handler. No vendor scheme is hardcoded here.
func registerDeepLinkProtocol() error {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return fmt.Errorf("无法获取当前程序路径")
	}
	if runtime.GOOS == "darwin" {
		// macOS .app 通过 Info.plist 的 CFBundleURLTypes 声明 scheme（打包时由 edition 配置生成）
		return nil
	}
	scheme := deepLinkScheme
	appsDir := filepath.Join(homeDir(), ".local", "share", "applications")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		return err
	}
	desktopName := scheme + "-assistant.desktop"
	desktop := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=%s\nExec=%q %%u\nTerminal=false\nMimeType=x-scheme-handler/%s;\nNoDisplay=true\n", appName, exe, scheme)
	desktopPath := filepath.Join(appsDir, desktopName)
	if err := os.WriteFile(desktopPath, []byte(desktop), 0o644); err != nil {
		return err
	}
	if xdg, err := exec.LookPath("xdg-mime"); err == nil {
		_ = exec.Command(xdg, "default", desktopName, "x-scheme-handler/"+scheme).Run()
	}
	return nil
}

func isDeepLinkProtocolRegistered() bool {
	if runtime.GOOS == "darwin" {
		exe, err := os.Executable()
		return err == nil && strings.Contains(exe, ".app/")
	}
	return exists(filepath.Join(homeDir(), ".local", "share", "applications", deepLinkScheme+"-assistant.desktop"))
}

func removeUserEnvVarWindows(_ string) error {
	return fmt.Errorf("请从当前 Shell 配置文件（~/.zshrc 或 ~/.bashrc）中移除对应 export 行")
}
