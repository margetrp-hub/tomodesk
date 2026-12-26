//go:build !windows

package sysutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// AppDataDir returns the per-user application data directory on macOS/Linux.
func AppDataDir() string {
	if custom := strings.TrimSpace(os.Getenv("AG_APPDATA")); custom != "" {
		return custom
	}
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support")
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return xdg
	}
	return filepath.Join(home, ".config")
}

// HiddenCmd creates a non-interactive child command on Unix systems.
func HiddenCmd(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

// NoConsoleCmd creates a child command on Unix systems.
func NoConsoleCmd(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}

// NewConsoleCmd creates a child command on Unix systems.
func NewConsoleCmd(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}
