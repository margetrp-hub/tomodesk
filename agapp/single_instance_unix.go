//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	singleInstMu          sync.Mutex
	singleInstReleaseFunc func()
)

func acquireSingleInstanceLock() (bool, func()) {
	lockPath := filepath.Join(appData(), appName, "app.lock")
	return acquireSingleInstanceLockAt(lockPath)
}

func acquireSingleInstanceLockNamed(_ string) (bool, func()) {
	return false, nil
}

func acquireSingleInstanceLockAt(lockPath string) (bool, func()) {
	_ = os.MkdirAll(filepath.Dir(lockPath), 0o700)
	maxAttempts := 1
	if strings.TrimSpace(os.Getenv("OHLAO_RELAUNCH")) == "1" {
		maxAttempts = 25
	}
	for i := 0; i < maxAttempts; i++ {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
		if err == nil {
			if ferr := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); ferr == nil {
				var once sync.Once
				rel := func() {
					once.Do(func() {
						_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
						_ = f.Close()
					})
				}
				singleInstMu.Lock()
				singleInstReleaseFunc = rel
				singleInstMu.Unlock()
				return true, rel
			}
			_ = f.Close()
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

func allowRunningInstanceForeground(_ int) {}
func focusWindowByPID(_ int) bool          { return false }
