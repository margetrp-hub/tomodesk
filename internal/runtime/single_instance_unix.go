//go:build !windows

package runtime

import (
	"path/filepath"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/platform/singleinstance"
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
	ok, rel := singleinstance.AcquireFile(lockPath)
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

func allowRunningInstanceForeground(_ int) {}
func focusWindowByPID(_ int) bool          { return false }
