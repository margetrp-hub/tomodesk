package runtime

import (
	"net/http"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/features/addons"
)

type (
	addonItemSpec = addons.AddonItemSpec
	addonPack     = addons.AddonPack
	addonState    = addons.AddonState
)

var (
	chromeDevToolsEmbeddedSkillNames = addons.ChromeDevToolsEmbeddedSkillNames
	githubSkillRawBaseURL            = addons.GitHubSkillRawBaseURL
	mcpOfficialRegistryBaseURL = addons.MCPOfficialRegistryBaseURL
	workshopDiscoverIndexURL   = defaultWorkshopIndexURL
	anthropicSkillsAPIURL      = addons.AnthropicSkillsAPIURL
	openaiSkillsAPIURL         = addons.OpenAISkillsAPIURL

	addonsCfgOnce sync.Once
)

func ensureAddonsConfigured() {
	addonsCfgOnce.Do(func() {
		addons.Configure(runtimeHost, addons.Deps{
			DiscoverURLs: func() addons.DiscoverURLOverrides {
				return addons.DiscoverURLOverrides{
					GitHubSkillRawBaseURL:      githubSkillRawBaseURL,
					MCPOfficialRegistryBaseURL: mcpOfficialRegistryBaseURL,
					WorkshopDiscoverIndexURL:   workshopDiscoverIndexURL,
					AnthropicSkillsAPIURL:      anthropicSkillsAPIURL,
					OpenAISkillsAPIURL:         openaiSkillsAPIURL,
				}
			},
		})
	})
}

func pluginsRootDir() string { ensureAddonsConfigured(); return addons.PluginsRootDir() }
func skillsRootDir() string  { ensureAddonsConfigured(); return addons.SkillsRootDir() }
func findAddonPack(id string) (addonPack, bool) {
	ensureAddonsConfigured()
	return addons.FindAddonPack(id)
}
func addonsState() []addonState { ensureAddonsConfigured(); return addons.AddonsState() }
func installAddonItem(item addonItemSpec, npxCmd string) error {
	ensureAddonsConfigured()
	return addons.InstallAddonItem(item, npxCmd)
}
func installAddonPackWithNpx(pack addonPack, npxCmd string) error {
	ensureAddonsConfigured()
	return addons.InstallAddonPackWithNpx(pack, npxCmd)
}
func uninstallAddonPack(pack addonPack) (int, error) {
	ensureAddonsConfigured()
	return addons.UninstallAddonPack(pack)
}
func removeTargetSafe(target string) error { ensureAddonsConfigured(); return addons.RemoveTargetSafe(target) }
func runAllAddonsInstall()                 { ensureAddonsConfigured(); addons.RunAllAddonsInstall() }
func collectLocalClientPlugins() []addons.LocalClientPluginInfo {
	ensureAddonsConfigured()
	return addons.CollectLocalClientPlugins()
}
func collectCustomSkillsState() []addons.CustomSkillInfo {
	ensureAddonsConfigured()
	return addons.CollectCustomSkillsState()
}

func apiAddonInstall(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleAddonInstall(w, r)
}
func apiAddonUninstall(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleAddonUninstall(w, r)
}
func apiAddonOpenDir(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleAddonOpenDir(w, r)
}
func apiAddonInstallGitHub(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleAddonInstallGitHub(w, r)
}
func apiAddonUninstallCustom(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleAddonUninstallCustom(w, r)
}
