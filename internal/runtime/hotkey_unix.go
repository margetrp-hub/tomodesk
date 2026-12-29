package runtime

// Legacy Go global hotkey retired: Rust + Tauri 2 shell natively registers Ctrl+Alt+O cross-platform.
func platformApplyGlobalHotkey(_ bool) (supported bool, registered bool, note string) {
	return false, false, "系统级全局热键（Ctrl+Alt+O）已由 Rust + Tauri 2 桌面壳原生跨平台托管"
}

func platformHotkeyStatus() (supported bool, registered bool) {
	return false, false
}

func platformStopGlobalHotkey() {}
