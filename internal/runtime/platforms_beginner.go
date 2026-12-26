package runtime

import (
	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
)

// Thin adapter delegating beginner platform detection and configuration (Nisoo, Cherry Studio, Chatbox)
// to internal/features/platforms.

const chatboxOhlaoProviderID = platforms.ChatboxOhlaoProviderID

var openCherryURIFunc func(uri string) error

func init() {
	openCherryURIFunc = defaultOpenCherryURI
}

func defaultOpenCherryURI(uri string) error {
	ensurePlatformsConfigured()
	return platforms.DefaultOpenCherryURI(uri)
}

func localAppDataRoot() string            { return clientpaths.LocalAppDataRoot() }
func normalizePlatformAlias(r string) string { return platforms.NormalizePlatformAlias(r) }
func nisooDataDir() string                { return clientpaths.NisooDataDir() }
func nisooManagedCredentialsPath() string { return clientpaths.NisooManagedCredentialsPath() }
func nisooProviderConfigPath() string     { return clientpaths.NisooProviderConfigPath() }
func cherryUserDataDir() string           { return clientpaths.CherryUserDataDir() }
func cherryMarkerPath() string            { return platforms.CherryMarkerPath() }
func chatboxConfigPath() string           { return clientpaths.ChatboxConfigPath() }

func detectNisooInstalled() bool {
	ensurePlatformsConfigured()
	return platforms.DetectNisooInstalled()
}
func parseNisooManagedEnv(raw string) map[string]string { return platforms.ParseNisooManagedEnv(raw) }
func PlatformExtraLaunchEnv(platformID string) []string {
	ensurePlatformsConfigured()
	return platforms.PlatformExtraLaunchEnv(platformID)
}
func detectCherryInstalled() bool {
	ensurePlatformsConfigured()
	return platforms.DetectCherryInstalled()
}
func DetectPlatformExecutable(platformID string) string {
	ensurePlatformsConfigured()
	return platforms.DetectPlatformExecutable(platformID)
}
func ConfigureSinglePlatformDefault(platformID string) error {
	ensurePlatformsConfigured()
	return platforms.ConfigureSinglePlatformDefault(platformID)
}
