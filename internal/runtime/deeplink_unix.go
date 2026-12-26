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

func registerOhlaoProtocol() error {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return fmt.Errorf("无法获取当前程序路径")
	}
	if runtime.GOOS == "darwin" {
		// macOS .app 通过 Info.plist 的 CFBundleURLTypes 自动声明 ohlao:// 协议
		return nil
	}
	// Linux 注册用户级 .desktop + xdg-mime
	appsDir := filepath.Join(homeDir(), ".local", "share", "applications")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		return err
	}
	desktop := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=OHLAO Assistant\nExec=%q %%u\nTerminal=false\nMimeType=x-scheme-handler/ohlao;\nNoDisplay=true\n", exe)
	desktopPath := filepath.Join(appsDir, "ohlao-assistant.desktop")
	if err := os.WriteFile(desktopPath, []byte(desktop), 0o644); err != nil {
		return err
	}
	if xdg, err := exec.LookPath("xdg-mime"); err == nil {
		_ = exec.Command(xdg, "default", "ohlao-assistant.desktop", "x-scheme-handler/ohlao").Run()
	}
	return nil
}

func isOhlaoProtocolRegistered() bool {
	if runtime.GOOS == "darwin" {
		exe, err := os.Executable()
		return err == nil && strings.Contains(exe, ".app/")
	}
	return exists(filepath.Join(homeDir(), ".local", "share", "applications", "ohlao-assistant.desktop"))
}

func removeUserEnvVarWindows(_ string) error {
	return fmt.Errorf("请从当前 Shell 配置文件（~/.zshrc 或 ~/.bashrc）中移除对应 export 行")
}
