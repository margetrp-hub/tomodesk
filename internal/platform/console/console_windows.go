//go:build windows

package console

import (
	"os"
	"syscall"
)

const (
	winAttachParentProcess = ^uintptr(0)
	winFileTypeUnknown     = 0
)

var (
	kernel32DLL         = syscall.NewLazyDLL("kernel32.dll")
	procAttachConsole   = kernel32DLL.NewProc("AttachConsole")
	procGetFileType     = kernel32DLL.NewProc("GetFileType")
	procSetConsoleOutCP = kernel32DLL.NewProc("SetConsoleOutputCP")
)

func hasValidStdHandle(stdHandle int) bool {
	h, err := syscall.GetStdHandle(stdHandle)
	if err != nil || h == 0 || h == syscall.InvalidHandle {
		return false
	}
	ft, _, _ := procGetFileType.Call(uintptr(h))
	return ft != winFileTypeUnknown
}

// AttachParentForCLI bridges a single-binary -H=windowsgui executable to
// its parent interactive terminal (PowerShell / cmd) when invoked with CLI args.
// Inherited pipe/file handles (e.g. Claude Code hooks) are preserved untouched.
func AttachParentForCLI() func() {
	needOut := !hasValidStdHandle(syscall.STD_OUTPUT_HANDLE)
	needErr := !hasValidStdHandle(syscall.STD_ERROR_HANDLE)
	needIn := !hasValidStdHandle(syscall.STD_INPUT_HANDLE)
	if !needOut && !needErr && !needIn {
		return func() {}
	}
	r, _, _ := procAttachConsole.Call(winAttachParentProcess)
	if r == 0 {
		return func() {}
	}
	_, _, _ = procSetConsoleOutCP.Call(65001)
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
