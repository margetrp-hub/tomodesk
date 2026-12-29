package edition

import "io/fs"

// AddonItemSpec describes an individual skill or plugin entry inside a bundled addon pack.
type AddonItemSpec struct {
	Kind      string // "plugin" | "skill"
	Name      string
	CheckFile string // "plugin.json" | "SKILL.md"
}

// AddonPack describes an optional bundled addon group injected by a distribution edition.
// The open-source TomoDesk edition leaves AddonCatalog empty and discovers skills live.
type AddonPack struct {
	ID        string
	Name      string
	Badge     string
	Desc      string
	Kind      string // "plugin" | "skill"
	NeedsNode bool
	Items     []AddonItemSpec
}

// SponsorConfig configures an optional, user-dismissible sponsor badge in Settings.
type SponsorConfig struct {
	Enabled  bool
	Name     string
	URL      string
	Endpoint string
}

// OAuthClientConfig configures an optional native desktop OAuth client for
// authorizing and refreshing official accounts without embedding secrets in OSS core.
type OAuthClientConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURI  string
}

// LocalProxyConfig configures the optional local subscription proxy (e.g. 127.0.0.1:8317/v1).
// Enabled in open-source TomoDesk; kept disabled in commercial gateway distributions.
type LocalProxyConfig struct {
	Enabled     bool
	DefaultPort int
}

// Config is the single, strict contract injected by any distribution (OSS TomoDesk
// or downstream commercial distributions like OHLAO Assistant) into TomoDesk Core.
type Config struct {
	ID               string
	Version          string
	AppName          string
	WindowTitle      string
	DisplayBrandName string
	CLIBinaryName    string
	// DeepLinkScheme is the custom URL scheme this edition registers for
	// deeplinks (e.g. the vendor-neutral OSS edition uses "tomodesk";
	// a downstream distribution sets its own). Core code must never
	// hardcode a vendor scheme; empty/invalid falls back to "tomodesk".
	DeepLinkScheme          string
	ShortcutName            string
	KeychainService         string
	SingleInstanceMutexName string

	DefaultEndpoint         string
	DefaultRegisterURL      string
	DefaultWorkshopOrigin   string
	DefaultWorkshopIndexURL string
	DefaultThemeUpdateURL   string
	DefaultAppUpdateURL     string
	DefaultHomeURL          string
	DefaultRepoURL          string

	Sponsor SponsorConfig

	AntigravityOAuth OAuthClientConfig
	GeminiOAuth      OAuthClientConfig
	LocalProxy       LocalProxyConfig

	HasEmbeddedShim      bool
	LockOfficialSite     bool
	DefaultConfigJSON    []byte
	OfficialAccountSites []string
	ShimGz               []byte
	AddonsFS             fs.FS
	AddonCatalog         []AddonPack

	// Optional UIFS overrides the embedded default frontend dist/ filesystem.
	UIFS fs.FS
}
