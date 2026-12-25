//go:build !ohlao

package main

const (
	editionID                 = "oss"
	defaultVersion            = "1.0.0"
	appName                   = "TomoDesk"
	windowTitle               = "TomoDesk"
	displayBrandName          = "TomoDesk · 伴桌"
	cliBinaryName             = "tomo"
	shortcutName              = "TomoDesk.lnk"
	keychainService           = "cv.nisoogo.tomodesk"
	singleInstanceMutexName   = `Local\TomoDeskSingleInstanceMutex`
	defaultEndpoint           = ""
	defaultRegisterURL        = ""
	defaultWorkshopOrigin     = "https://craft.nisoogo.cv"
	defaultWorkshopIndexURL   = "https://craft.nisoogo.cv/workshop-index.json"
	defaultThemeUpdateURL     = "https://craft.nisoogo.cv/updates/theme/latest.json"
	defaultAssistantUpdateURL = "https://tomo.nisoogo.cv/updates/latest.json"
	defaultHomeURL            = "https://tomo.nisoogo.cv"
	defaultRepoURL            = "https://github.com/margetrp-hub/tomodesk"
	editionSponsorEnabled     = true
	editionSponsorName        = "OHLAO API"
	editionSponsorURL         = "https://ohlaoai.com"
	editionSponsorEndpoint    = "https://api.ohlaoai.com"
	editionHasEmbeddedShim    = false
	editionLockOfficialSite   = false
)

var defaultConfigJSON = []byte("{}")

var editionOfficialAccountSites []string
