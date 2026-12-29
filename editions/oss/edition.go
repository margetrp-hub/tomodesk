package oss

import "github.com/margetrp-hub/tomodesk/pkg/edition"

// Version can be overridden at build time via:
// -ldflags "-X github.com/margetrp-hub/tomodesk/editions/oss.Version=26.1229.2"
var Version = "26.1229.2"

// Edition returns the 100% vendor-neutral MIT open-source TomoDesk edition config.
func Edition() edition.Config {
	return edition.Config{
		ID:                      "oss",
		Version:                 Version,
		AppName:                 "TomoDesk",
		WindowTitle:             "TomoDesk",
		DisplayBrandName:        "TomoDesk · 伴桌",
		CLIBinaryName:           "tomo",
		DeepLinkScheme:          "tomodesk",
		ShortcutName:            "TomoDesk.lnk",
		KeychainService:         "cv.nisoogo.tomodesk",
		SingleInstanceMutexName: `Local\TomoDeskSingleInstanceMutex`,
		DefaultEndpoint:         "",
		DefaultRegisterURL:      "",
		DefaultWorkshopOrigin:   "https://craft.nisoogo.cv",
		DefaultWorkshopIndexURL: "https://craft.nisoogo.cv/workshop-index.json",
		DefaultThemeUpdateURL:   "https://craft.nisoogo.cv/updates/theme/latest.json",
		DefaultAppUpdateURL:     "https://tomo.nisoogo.cv/updates/latest.json",
		DefaultHomeURL:          "https://tomo.nisoogo.cv",
		DefaultRepoURL:          "https://github.com/ohlao/tomodesk",
		Sponsor: edition.SponsorConfig{
			Enabled:  true,
			Name:     "OHLAO API",
			URL:      "https://ohlaoai.com",
			Endpoint: "https://api.ohlaoai.com",
		},
		HasEmbeddedShim:      false,
		LockOfficialSite:     false,
		LocalProxy: edition.LocalProxyConfig{
			Enabled:     true,
			DefaultPort: 8317,
		},
		DefaultConfigJSON:    []byte("{}"),
		OfficialAccountSites: nil,
		ShimGz:               nil,
		AddonsFS:             nil,
		AddonCatalog:         nil,
	}
}
