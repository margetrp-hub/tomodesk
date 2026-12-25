//go:build windows

package main

import (
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	winErrAlreadyExists = 183
	singleInstanceName  = singleInstanceMutexName
)

var (
	procCreateMutexW             = kernel32DLL.NewProc("CreateMutexW")
	procCloseHandle              = kernel32DLL.NewProc("CloseHandle")
	procAllowSetForegroundWindow = u32.NewProc("AllowSetForegroundWindow")
	procIsWindowVisible          = u32.NewProc("IsWindowVisible")

	singleInstMu          sync.Mutex
	singleInstReleaseFunc func()
)

func tryAcquireNamedMutex(name string) (bool, func()) {
	ptr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return true, func() {}
	}
	h, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(ptr)))
	if h == 0 {
		return true, func() {}
	}
	if errno, ok := callErr.(syscall.Errno); ok && uintptr(errno) == winErrAlreadyExists {
		procCloseHandle.Call(h)
		return false, nil
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			procCloseHandle.Call(h)
		})
	}
	return true, release
}

func acquireSingleInstanceLock() (bool, func()) {
	return acquireSingleInstanceLockNamed(singleInstanceName)
}

func acquireSingleInstanceLockNamed(name string) (bool, func()) {
	maxAttempts := 1
	if strings.TrimSpace(os.Getenv("OHLAO_RELAUNCH")) == "1" {
		maxAttempts = 25 // 自更新重启场景最多等待 2.5s 让旧进程释放锁
	}
	for i := 0; i < maxAttempts; i++ {
		if ok, rel := tryAcquireNamedMutex(name); ok {
			singleInstMu.Lock()
			singleInstReleaseFunc = rel
			singleInstMu.Unlock()
			return true, rel
		}
		if i+1 < maxAttempts {
			time.Sleep(100 * time.Millisecond)
		}
	}
	return false, nil
}

func releaseActiveSingleInstanceLock() {
	singleInstMu.Lock()
	fn := singleInstReleaseFunc
	singleInstReleaseFunc = nil
	singleInstMu.Unlock()
	if fn != nil {
		fn()
	}
}

func allowRunningInstanceForeground(pid int) {
	if pid > 0 {
		procAllowSetForegroundWindow.Call(uintptr(uint32(pid)))
	}
}

// focusWindowByPID 在旧版本实例尚未实现 /api/window/focus 时，直接按 PID 找到其主窗口并恢复置顶。
func focusWindowByPID(pid int) bool {
	if pid <= 0 {
		return false
	}
	allowRunningInstanceForeground(pid)
	var target uintptr
	var fallback uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var wpid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
		if int(wpid) != pid {
			return 1
		}
		buf := make([]uint16, 256)
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), 256)
		title := strings.TrimSpace(syscall.UTF16ToString(buf[:n]))
		if strings.Contains(title, windowTitle) || strings.Contains(title, "TomoDesk") || strings.Contains(title, "OHLAO") {
			target = hwnd
			return 0
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis != 0 && fallback == 0 {
			fallback = hwnd
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	if target == 0 {
		target = fallback
	}
	if target == 0 {
		return false
	}
	iconic, _, _ := procIsIconic.Call(target)
	if iconic != 0 {
		procShowWindow.Call(target, 9) // SW_RESTORE
	} else {
		procShowWindow.Call(target, 5) // SW_SHOW
	}
	procSetForegroundWindow.Call(target)
	return true
}
