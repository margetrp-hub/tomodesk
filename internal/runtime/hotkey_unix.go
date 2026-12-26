//go:build !windows

package runtime

func platformApplyGlobalHotkey(_ bool) (supported bool, registered bool, note string) {
	return false, false, "系统级全局热键仅在 Windows 桌面端受支持；当前系统可在助手窗口内按 Ctrl+K / ⌘K 打开命令面板"
}

func platformHotkeyStatus() (supported bool, registered bool) {
	return false, false
}

func platformStopGlobalHotkey() {}
