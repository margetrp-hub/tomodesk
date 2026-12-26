//go:build windows

package sysutil

import (
	"os"
	"os/exec"
	"syscall"
)

const (
	createNoWindow   = 0x08000000
	createNewConsole = 0x00000010
)

// AppDataDir returns the per-user application data directory on Windows.
func AppDataDir() string {
	return os.Getenv("APPDATA")
}

// HiddenCmd creates a console child command with HideWindow + CREATE_NO_WINDOW.
func HiddenCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	return c
}

// NoConsoleCmd creates a command with CREATE_NO_WINDOW while allowing GUI dialogs.
func NoConsoleCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow,
	}
	return c
}

// NewConsoleCmd creates an interactive command with its own visible console window.
func NewConsoleCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewConsole,
	}
	return c
}
