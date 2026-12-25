//go:build !windows

package main

func startSystemTray()         {}
func stopSystemTray()          {}
func notifyTrayBalloon(_, _ string) {}
