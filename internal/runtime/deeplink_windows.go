//go:build windows

package runtime

import (
	"fmt"
	"os"
	"strings"
)

var (
	procSetForegroundWindow = u32.NewProc("SetForegroundWindow")
	procIsIconic            = u32.NewProc("IsIconic")
)

func focusMainWindow() {
	if mainHwnd == 0 {
		return
	}
	iconic, _, _ := procIsIconic.Call(mainHwnd)
	if iconic != 0 {
		procShowWindow.Call(mainHwnd, 9) // SW_RESTORE
	} else {
		procShowWindow.Call(mainHwnd, 5) // SW_SHOW
	}
	procSetForegroundWindow.Call(mainHwnd)
}

func hideWindowToTray() {
	if mainHwnd != 0 {
		procShowWindow.Call(mainHwnd, 0) // SW_HIDE
	}
}

// registerDeepLinkProtocol 在当前用户注册表 HKCU\Software\Classes\<scheme> 下注册 edition 配置的深链协议（纯 Win32 API，无需管理员权限）。
func registerDeepLinkProtocol() error {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return fmt.Errorf("无法获取当前程序路径")
	}
	lowerExe := strings.ToLower(exe)
	if strings.HasSuffix(lowerExe, ".test.exe") || strings.Contains(lowerExe, `\go-build`) {
		return nil
	}
	exe = resolveProtocolTargetExe(exe)
	cmdVal := fmt.Sprintf(`"%s" "%%1"`, exe)

	if err := winRegSetHKCUString(`Software\Classes\`+deepLinkScheme, "", "URL:"+appName+" Protocol", false); err != nil {
		return fmt.Errorf("注册 %s:// 协议失败: %w", deepLinkScheme, err)
	}
	if err := winRegSetHKCUString(`Software\Classes\`+deepLinkScheme, "URL Protocol", "", false); err != nil {
		return fmt.Errorf("注册 %s:// 协议标记失败: %w", deepLinkScheme, err)
	}
	if err := winRegSetHKCUString(`Software\Classes\`+deepLinkScheme+`\DefaultIcon`, "", fmt.Sprintf(`"%s",0`, exe), false); err != nil {
		return fmt.Errorf("注册 %s:// 图标失败: %w", deepLinkScheme, err)
	}
	if err := winRegSetHKCUString(`Software\Classes\`+deepLinkScheme+`\shell\open\command`, "", cmdVal, false); err != nil {
		return fmt.Errorf("注册 %s:// 启动命令失败: %w", deepLinkScheme, err)
	}
	return nil
}

func isDeepLinkProtocolRegistered() bool {
	val, ok := winRegQueryHKCUString(`Software\Classes\`+deepLinkScheme+`\shell\open\command`, "")
	return ok && strings.Contains(strings.ToLower(val), "%1")
}

// removeUserEnvVarWindows 移除冲突的 Windows 用户级环境变量（仅清理 HKCU\Environment，绝不碰系统级变量）。
func removeUserEnvVarWindows(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("环境变量名为空")
	}
	if err := platformDeleteUserEnv(name); err != nil {
		return fmt.Errorf("清理用户环境变量 %s 失败: %w", name, err)
	}
	_ = os.Unsetenv(name)
	return nil
}
