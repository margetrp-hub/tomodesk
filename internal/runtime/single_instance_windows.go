//go:build windows

package runtime

import (
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/margetrp-hub/tomodesk/internal/platform/singleinstance"
)

var (
	procAllowSetForegroundWindow = u32.NewProc("AllowSetForegroundWindow")
	procIsWindowVisible          = u32.NewProc("IsWindowVisible")
	procGetWindowThreadProcessId = u32.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW           = u32.NewProc("GetWindowTextW")
	procEnumWindows              = u32.NewProc("EnumWindows")
	procIsIconic                 = u32.NewProc("IsIconic")
	procShowWindow               = u32.NewProc("ShowWindow")
	procSetForegroundWindow      = u32.NewProc("SetForegroundWindow")

	singleInstMu          sync.Mutex
	singleInstReleaseFunc func()
)

func acquireSingleInstanceLock() (bool, func()) {
	return acquireSingleInstanceLockNamed(singleInstanceMutexName)
}

func acquireSingleInstanceLockNamed(name string) (bool, func()) {
	ok, rel := singleinstance.AcquireNamed(name)
	if ok && rel != nil {
		singleInstMu.Lock()
		singleInstReleaseFunc = rel
		singleInstMu.Unlock()
	}
	return ok, rel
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
