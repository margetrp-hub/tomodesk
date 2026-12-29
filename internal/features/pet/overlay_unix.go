package pet

import (
	"github.com/margetrp-hub/tomodesk/internal/features/skins"
)

// Legacy Go Win32 WebView2 pet overlay retired: Rust + Tauri 2 shell owns the transparent
// click-through desktop pet window (?petOverlay=1) cross-platform.
func SetActiveServerAddrForPetOverlay(_ string)   {}
func startPetOverlayProcess()                     {}
func StopPetOverlayProcess()                      {}
func SyncPetOverlayWithDIY(_ skins.SkinDIYConfig) {}
func TryRunPetOverlayMode(_ []string) bool        { return false }
