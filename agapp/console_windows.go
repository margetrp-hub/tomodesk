//go:build windows

package main

import (
	"os"
	"syscall"
)

const (
	winAttachParentProcess = ^uintptr(0)
	winFileTypeUnknown     = 0
)

var (
	consoleKernel32        = syscall.NewLazyDLL("kernel32.dll")
	procWinAttachConsole   = consoleKernel32.NewProc("AttachConsole")
	procWinGetFileType     = consoleKernel32.NewProc("GetFileType")
	procWinSetOutputCP     = consoleKernel32.NewProc("SetConsoleOutputCP")
)

func winHasValidStdHandle(stdHandle int) bool {
	h, err := syscall.GetStdHandle(stdHandle)
	if err != nil || h == 0 || h == syscall.InvalidHandle {
		return false
	}
	ft, _, _ := procWinGetFileType.Call(uintptr(h))
	return ft != winFileTypeUnknown
}

// attachParentConsoleForCLI bridges a single-binary -H=windowsgui executable to
// its parent interactive terminal (PowerShell / cmd) when invoked with CLI args.
// Already-redirected pipes or files (e.g. Claude Code statusline/hooks, PowerShell
// subexpressions, Git Bash pipes) retain their inherited handles untouched.
func attachParentConsoleForCLI() func() {
	needOut := !winHasValidStdHandle(syscall.STD_OUTPUT_HANDLE)
	needErr := !winHasValidStdHandle(syscall.STD_ERROR_HANDLE)
	needIn := !winHasValidStdHandle(syscall.STD_INPUT_HANDLE)
	if !needOut && !needErr && !needIn {
		return func() {}
	}
	r, _, _ := procWinAttachConsole.Call(winAttachParentProcess)
	if r == 0 {
		return func() {}
	}
	_, _, _ = procWinSetOutputCP.Call(65001)
	var opened []*os.File
	if needOut {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout = f
			opened = append(opened, f)
		}
	}
	if needErr {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stderr = f
			opened = append(opened, f)
		}
	}
	if needIn {
		if f, err := os.OpenFile("CONIN$", os.O_RDONLY, 0); err == nil {
			os.Stdin = f
			opened = append(opened, f)
		}
	}
	return func() {
		for _, f := range opened {
			_ = f.Sync()
			_ = f.Close()
		}
	}
}
