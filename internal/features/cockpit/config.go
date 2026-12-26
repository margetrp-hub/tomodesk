package cockpit

import (
	"os"
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
)

// Deps supplies narrow runtime callbacks for OS tray/hotkey integration and settings defaults.
type Deps struct {
	ApplyGlobalHotkey                    func(enable bool) (supported bool, registered bool, note string)
	HotkeyStatus                         func() (supported bool, registered bool)
	StopGlobalHotkey                     func()
	NotifyTrayBalloon                    func(title, info string)
	ApplyConfigDefaultsWithOfficialMerge func(dst *coresettings.Settings, raw []byte, mergeOfficialEndpoints, mergeOfficialRegisters bool)
	InvalidateInsightsBillingCache       func()
}

var (
	host = &appctx.Host{}
	deps Deps
)

// Exported type aliases for thin runtime delegation and tests.
type (
	CockpitCodexTuneState   = cockpitCodexTuneState
	ProfileImportDiffItem   = profileImportDiffItem
	ProfileMCPChecklistItem = profileMCPChecklistItem
)

// Configure injects the shared runtime Host and OS/runtime callbacks.
func Configure(h *appctx.Host, d Deps) {
	if h != nil {
		host = h
	}
	deps = d
}

func fileSize(p string) int64 {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return 0
	}
	return st.Size()
}

func maskEnvValue(v string, isSecret bool) string {
	v = strings.TrimSpace(v)
	if isSecret {
		return textutil.MaskKey(v)
	}
	if len(v) > 64 {
		return v[:61] + "..."
	}
	return v
}
