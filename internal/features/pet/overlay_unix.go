//go:build !windows

package pet

import (
	"github.com/margetrp-hub/tomodesk/internal/features/skins"
)

func SetActiveServerAddrForPetOverlay(_ string)   {}
func startPetOverlayProcess()                     {}
func StopPetOverlayProcess()                      {}
func SyncPetOverlayWithDIY(_ skins.SkinDIYConfig) {}
func TryRunPetOverlayMode(_ []string) bool        { return false }
