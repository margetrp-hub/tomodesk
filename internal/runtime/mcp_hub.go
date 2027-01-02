package runtime

import (
	"net/http"

	"github.com/ohlao/tomodesk/internal/features/addons"
)

type (
	mcpClientMeta       = addons.MCPClientMeta
	mcpServerSpec       = addons.MCPServerSpec
	mcpServerPublicView = addons.MCPServerPublicView
	mcpPresetItem       = addons.MCPPresetItem
	skillDiscoverItem    = addons.SkillDiscoverItem
	discoverSourceStatus = addons.DiscoverSourceStatus
)

var (
	mcpHubMu       = &addons.MCPHubMu
	mcpClientOrder = addons.MCPClientOrder
)

func resetDiscoverCachesForTest() { ensureAddonsConfigured(); addons.ResetDiscoverCachesForTest() }
func isValidMCPClientID(id string) bool    { ensureAddonsConfigured(); return addons.IsValidMCPClientID(id) }
func mcpClientInstalled(client string) bool { ensureAddonsConfigured(); return addons.MCPClientInstalled(client) }
func collectMCPClientsMeta() []mcpClientMeta {
	ensureAddonsConfigured()
	return addons.CollectMCPClientsMeta()
}
func ensureMCPConfigBackup(path string) { ensureAddonsConfigured(); addons.EnsureMCPConfigBackup(path) }
func readClientMCPServers(client string) map[string]mcpServerSpec {
	ensureAddonsConfigured()
	return addons.ReadClientMCPServers(client)
}
func writeClientMCPServer(client string, spec mcpServerSpec) error {
	ensureAddonsConfigured()
	return addons.WriteClientMCPServer(client, spec)
}
func removeClientMCPServer(client, name string) bool {
	ensureAddonsConfigured()
	return addons.RemoveClientMCPServer(client, name)
}
func hasJSONCNestedMCPServer(path, parentKey, name string) bool {
	ensureAddonsConfigured()
	return addons.HasJSONCNestedMCPServer(path, parentKey, name)
}

func apiMCPState(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleMCPState(w, r)
}
func apiMCPUpsert(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleMCPUpsert(w, r)
}
func apiMCPToggle(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleMCPToggle(w, r)
}
func apiMCPDelete(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleMCPDelete(w, r)
}
func apiMCPDiscover(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleMCPDiscover(w, r)
}
func apiSkillsDiscover(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleSkillsDiscover(w, r)
}
func apiSkillsMatrix(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleSkillsMatrix(w, r)
}
func apiSkillsToggle(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleSkillsToggle(w, r)
}
func apiSkillsMarketSearch(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleSkillsMarketSearch(w, r)
}
func apiAddonInstallLocal(w http.ResponseWriter, r *http.Request) {
	ensureAddonsConfigured()
	addons.HandleAddonInstallLocal(w, r)
}
