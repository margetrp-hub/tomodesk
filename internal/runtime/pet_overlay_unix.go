//go:build !windows

package runtime

func setActiveServerAddrForPetOverlay(_ string) {}
func startPetOverlayProcess()                   {}
func stopPetOverlayProcess()                    {}
func syncPetOverlayWithDIY(_ skinDIYConfig)     {}
func tryRunPetOverlayMode(_ []string) bool      { return false }
