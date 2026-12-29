package addons

import (
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	"github.com/margetrp-hub/tomodesk/pkg/edition"
)

// AddonItemSpec and AddonPack alias the public edition contract types directly.
type (
	AddonItemSpec         = edition.AddonItemSpec
	AddonPack             = edition.AddonPack
	LocalClientPluginInfo = localClientPluginInfo
	CustomSkillInfo       = customSkillInfo
	SkillDiscoverItem     = skillDiscoverItem
	DiscoverSourceStatus  = discoverSourceStatus
)

// DiscoverURLOverrides allows runtime/tests to override remote discovery endpoints.
type DiscoverURLOverrides struct {
	GitHubSkillRawBaseURL      string
	MCPOfficialRegistryBaseURL string
	WorkshopDiscoverIndexURL   string
	AnthropicSkillsAPIURL      string
	OpenAISkillsAPIURL         string
}

// Deps supplies optional overrides for the addons & MCP hub package.
type Deps struct {
	DiscoverURLs func() DiscoverURLOverrides
}

var (
	host = &appctx.Host{}
	deps Deps
)

func ResetDiscoverCachesForTest() {
	resetDiscoverCachesForTest()
}

func InstallAddonItem(item AddonItemSpec, npxCmd string) error {
	return installAddonItem(item, npxCmd)
}

var ChromeDevToolsEmbeddedSkillNames = chromeDevToolsEmbeddedSkillNames

// Configure injects the shared runtime host and optional overrides into the addons package.
func Configure(h *appctx.Host, d Deps) {
	if h != nil {
		host = h
	}
	deps = d
}

func effectiveGitHubSkillRawBaseURL() string {
	if deps.DiscoverURLs != nil {
		if v := strings.TrimSpace(deps.DiscoverURLs().GitHubSkillRawBaseURL); v != "" {
			return v
		}
	}
	return GitHubSkillRawBaseURL
}

func effectiveMCPOfficialRegistryBaseURL() string {
	if deps.DiscoverURLs != nil {
		if v := strings.TrimSpace(deps.DiscoverURLs().MCPOfficialRegistryBaseURL); v != "" {
			return v
		}
	}
	return MCPOfficialRegistryBaseURL
}

func effectiveWorkshopDiscoverIndexURL() string {
	if deps.DiscoverURLs != nil {
		if v := strings.TrimSpace(deps.DiscoverURLs().WorkshopDiscoverIndexURL); v != "" {
			return v
		}
	}
	if strings.TrimSpace(WorkshopDiscoverIndexURL) != "" {
		return WorkshopDiscoverIndexURL
	}
	if host != nil && host.ActiveWorkshopOrigin != nil {
		if origin := strings.TrimRight(strings.TrimSpace(host.ActiveWorkshopOrigin()), "/"); origin != "" {
			return origin + "/workshop-index.json"
		}
	}
	if host != nil && host.DefaultWorkshopIndexURL != nil {
		return host.DefaultWorkshopIndexURL()
	}
	return ""
}

func effectiveAnthropicSkillsAPIURL() string {
	if deps.DiscoverURLs != nil {
		if v := strings.TrimSpace(deps.DiscoverURLs().AnthropicSkillsAPIURL); v != "" {
			return v
		}
	}
	return AnthropicSkillsAPIURL
}

func effectiveOpenAISkillsAPIURL() string {
	if deps.DiscoverURLs != nil {
		if v := strings.TrimSpace(deps.DiscoverURLs().OpenAISkillsAPIURL); v != "" {
			return v
		}
	}
	return OpenAISkillsAPIURL
}
