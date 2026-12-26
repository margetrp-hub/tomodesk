//go:build !windows

package singleinstance

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// AcquireNamed is a stub on Unix; use AcquireFile.
func AcquireNamed(_ string) (bool, func()) {
	return false, nil
}

// AcquireFile acquires an exclusive non-blocking flock on lockPath.
func AcquireFile(lockPath string) (bool, func()) {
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
				return true, func() {
					once.Do(func() {
						_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
						_ = f.Close()
					})
				}
			}
			_ = f.Close()
		}
		if i+1 < maxAttempts {
			time.Sleep(100 * time.Millisecond)
		}
	}
	return false, nil
}
