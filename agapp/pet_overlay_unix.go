//go:build !windows

package main

func setActiveServerAddrForPetOverlay(_ string) {}
func startPetOverlayProcess()                   {}
func stopPetOverlayProcess()                    {}
func syncPetOverlayWithDIY(_ skinDIYConfig)     {}
func tryRunPetOverlayMode(_ []string) bool      { return false }
