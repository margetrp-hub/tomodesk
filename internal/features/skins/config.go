package skins

import (
	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
)

// CustomMascotSummary carries the lightweight metadata skins needs from pet custom mascots
// without introducing a cyclic dependency between skins and pet.
type CustomMascotSummary struct {
	ID        string
	Name      string
	RoleTitle string
	Accent    string
	Greeting  string
}

// Deps injects optional pet-side callbacks into skins.
type Deps struct {
	ListCustomMascots     func() []CustomMascotSummary
	SyncPetOverlayWithDIY func(diy SkinDIYConfig)
}

var (
	host = &appctx.Host{}
	deps Deps
)

// Exported type aliases for thin runtime delegation and tests.
type (
	SkinScopeSet        = skinScopeSet
	SkinTargetStatus    = skinTargetStatus
	SkinElectronProbe   = skinElectronProbe
	SkinBackupManifest  = skinBackupManifest
	SkinReceiptItem     = skinReceiptItem
	CraftSuiteDTO       = craftSuiteDTO
	AgThemeImportResult = agThemeImportResult
)

// Configure wires the shared runtime Host and pet callbacks.
func Configure(h *appctx.Host, d Deps) {
	if h != nil {
		host = h
	}
	deps = d
}
