//go:build !windows

package runtime

func startSystemTray()         {}
func stopSystemTray()          {}
func notifyTrayBalloon(_, _ string) {}
