package runtime

// Legacy Go system tray retired: Rust + Tauri 2 shell owns the native system tray cross-platform.
func startSystemTray()              {}
func stopSystemTray()               {}
func notifyTrayBalloon(_, _ string) {}
