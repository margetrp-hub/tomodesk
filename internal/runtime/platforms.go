package runtime

import (
	"net/http"
	"regexp"
	"sync"

	"github.com/ohlao/tomodesk/internal/core/clientpaths"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/features/platforms"
)

// Thin adapter delegating platform registry, detection, config patching, and HTTP handlers
// to internal/features/platforms.

var (
	platformsConfigureOnce sync.Once
	openURIFunc            = shellExecuteOpenURI
	platformRegistry       = platforms.PlatformRegistry
	ohlaoOpenCodeKeys      = platforms.OhlaoOpenCodeKeys
	ohlaoPiKeys            = platforms.OhlaoPiKeys
)

type (
	platformMeta          = platforms.PlatformMeta
	platformState         = platforms.PlatformState
	platformTestResult    = platforms.PlatformTestResult
	applyInstalledItem    = platforms.ApplyInstalledItem
	applyMissingGroupItem = platforms.ApplyMissingGroupItem
)

func ensurePlatformsConfigured() {
	platformsConfigureOnce.Do(func() {
		platforms.Configure(runtimeHost, platforms.Deps{
			OpenURI:          func(uri string) error { return openURIFunc(uri) },
			OpenCherryURI:    func(uri string) error { return openCherryURIFunc(uri) },
			ZedSetUserEnv:    func(name, val string) error { return zedSetUserEnvHook(name, val) },
			ZedDeleteUserEnv: func(name string) error { return zedDeleteUserEnvHook(name) },
		})
	})
}

func normalizeSub2APIGroupPlatform(raw string) string {
	return platforms.NormalizeSub2APIGroupPlatform(raw)
}
func requiredGroupForPlatform(meta platformMeta) (string, string) {
	return platforms.RequiredGroupForPlatform(meta)
}
func findPlatformMeta(id string) (platformMeta, bool) { return platforms.FindPlatformMeta(id) }
func findKeyByID(id string) (keyEntry, bool) {
	ensurePlatformsConfigured()
	return platforms.FindKeyByID(id)
}
func resolvePlatformKeyEntry(platformID string) (keyEntry, bool) {
	ensurePlatformsConfigured()
	return platforms.ResolvePlatformKeyEntry(platformID)
}
func effectiveKeyForPlatform(platformID string) string {
	ensurePlatformsConfigured()
	return platforms.EffectiveKeyForPlatform(platformID)
}
func platformMode(platformID string) string {
	ensurePlatformsConfigured()
	return platforms.PlatformMode(platformID)
}
func setPlatformMode(platformID, mode string) {
	ensurePlatformsConfigured()
	platforms.SetPlatformMode(platformID, mode)
}
func normalizePlatformProto(raw string) string { return platforms.NormalizePlatformProto(raw) }
func platformProto(platformID string) string {
	ensurePlatformsConfigured()
	return platforms.PlatformProto(platformID)
}
func platformDefaultModel(platformID string) string {
	ensurePlatformsConfigured()
	return platforms.PlatformDefaultModel(platformID)
}
func claudeSlotsSnapshot() map[string]string {
	ensurePlatformsConfigured()
	return platforms.ClaudeSlotsSnapshot()
}

// Config path helpers delegated to internal/core/clientpaths and internal/core/fsutil.
func claudeSettingsPath() string  { return clientpaths.ClaudeSettingsPath() }
func codexHomeDir() string        { return clientpaths.CodexHomeDir() }
func geminiDir() string           { return clientpaths.GeminiDir() }
func opencodeConfigPath() string  { return clientpaths.OpenCodeConfigPath() }
func magpieProvidersPath() string { return clientpaths.MagpieProvidersPath() }
func piAgentDir() string          { return clientpaths.PiAgentDir() }
func backupPath(p string) string  { return fsutil.BackupPath(p) }
func hasBackup(p string) bool     { return clientpaths.HasBackup(p) }
func backupOnce(p string) error   { return clientpaths.BackupOnce(p) }
func readJSONMap(p string) (map[string]any, error) {
	return fsutil.ReadJSONMap(p)
}
func writeJSONMap(p string, m map[string]any) error {
	return fsutil.WriteJSONMap(p, m)
}

func platformConfigPrimaryPath(id string) string {
	ensurePlatformsConfigured()
	return platforms.PlatformConfigPrimaryPath(id)
}
func findMagpieCLI() string {
	ensurePlatformsConfigured()
	return platforms.FindMagpieCLI()
}
func detectPlatformInstalled(id string) bool {
	ensurePlatformsConfigured()
	return platforms.DetectPlatformInstalled(id)
}
func detectPlatformConfigured(id string) (bool, bool, string) {
	ensurePlatformsConfigured()
	return platforms.DetectPlatformConfigured(id)
}
func isOHLAOURL(u string) bool {
	ensurePlatformsConfigured()
	return platforms.IsOHLAOURL(u)
}
func collectPlatformsState() []platformState {
	ensurePlatformsConfigured()
	return platforms.CollectPlatformsState()
}
func fetchGatewayModels(endpoint, apiKey string) []string {
	ensurePlatformsConfigured()
	return platforms.FetchGatewayModels(endpoint, apiKey)
}
func parseEnvLines(raw string) map[string]string { return platforms.ParseEnvLines(raw) }
func extractTopLevelTOMLField(content string, re *regexp.Regexp) string {
	return platforms.ExtractTopLevelTOMLField(content, re)
}
func extractTopLevelModelProvider(content string) string {
	return platforms.ExtractTopLevelModelProvider(content)
}
func extractTopLevelModel(content string) string { return platforms.ExtractTopLevelModel(content) }
func hasTopLevelModelProvider(content, target string) bool {
	return platforms.HasTopLevelModelProvider(content, target)
}
func patchCodexTOML(content, endpoint, defaultModel, restoreProvider, restoreModel string, remove bool) string {
	return platforms.PatchCodexTOML(content, endpoint, defaultModel, restoreProvider, restoreModel, remove)
}
func applyNonAGPlatform(id, ep, apiKey, keyLabel, proto string, models []string) error {
	ensurePlatformsConfigured()
	return platforms.ApplyNonAGPlatform(id, ep, apiKey, keyLabel, proto, models)
}
func buildMagpieImportURL(ep, regURL, apiKey string, includeKey bool) string {
	return platforms.BuildMagpieImportURL(ep, regURL, apiKey, includeKey)
}
func applyMagpiePlatform(ep, regURL, apiKey, mode string, includeKey bool) error {
	ensurePlatformsConfigured()
	return platforms.ApplyMagpiePlatform(ep, regURL, apiKey, mode, includeKey)
}
func restoreNonAGPlatform(id string) error {
	ensurePlatformsConfigured()
	return platforms.RestoreNonAGPlatform(id)
}
func restoreExtraPlatformsSilent() {
	ensurePlatformsConfigured()
	platforms.RestoreExtraPlatformsSilent()
}

func apiPlatforms(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatforms(w, r)
}
func apiPlatformActive(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformActive(w, r)
}
func apiPlatformOrder(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformOrder(w, r)
}
func apiPlatformBindKey(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformBindKey(w, r)
}
func apiPlatformProto(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformProto(w, r)
}
func apiPlatformModels(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformModels(w, r)
}
func apiPlatformModelConfig(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformModelConfig(w, r)
}
func apiPlatformApply(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformApply(w, r)
}
func apiPlatformRestore(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformRestore(w, r)
}
func apiPlatformTest(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformTest(w, r)
}
func apiPlatformSyncAll(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformSyncAll(w, r)
}
func apiPlatformApplyInstalled(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformApplyInstalled(w, r)
}
func apiPlatformOpenConfig(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformOpenConfig(w, r)
}
func apiPlatformLaunchConfig(w http.ResponseWriter, r *http.Request) {
	ensurePlatformsConfigured()
	platforms.HandlePlatformLaunchConfig(w, r)
}
