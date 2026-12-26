//go:build windows

package singleinstance

import (
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const winErrAlreadyExists = 183

var (
	kernel32DLL      = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW = kernel32DLL.NewProc("CreateMutexW")
	procCloseHandle  = kernel32DLL.NewProc("CloseHandle")
)

func tryAcquireMutex(name string) (bool, func()) {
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
	return true, func() {
		once.Do(func() {
			procCloseHandle.Call(h)
		})
	}
}

// AcquireNamed acquires a Windows named mutex. If OHLAO_RELAUNCH=1, retries up to 2.5s.
func AcquireNamed(name string) (bool, func()) {
	maxAttempts := 1
	if strings.TrimSpace(os.Getenv("OHLAO_RELAUNCH")) == "1" {
		maxAttempts = 25
	}
	for i := 0; i < maxAttempts; i++ {
		if ok, rel := tryAcquireMutex(name); ok {
			return true, rel
		}
		if i+1 < maxAttempts {
			time.Sleep(100 * time.Millisecond)
		}
	}
	return false, nil
}

// AcquireFile is a stub on Windows; use AcquireNamed.
func AcquireFile(_ string) (bool, func()) {
	return false, nil
}
