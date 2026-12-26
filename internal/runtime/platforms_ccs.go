package runtime

import (
	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
)

// Thin adapter delegating CCS-compatible client platform adapters (Zed, Roo Code, Droid, Qwen,
// OpenClaw, CodeBuddy, Kimi, Aider) to internal/features/platforms.

var (
	zedSetUserEnvHook    func(name, val string) error
	zedDeleteUserEnvHook func(name string) error
)

func init() {
	zedSetUserEnvHook = func(name, val string) error {
		ensurePlatformsConfigured()
		return platforms.DefaultZedSetUserEnv(name, val)
	}
	zedDeleteUserEnvHook = func(name string) error {
		ensurePlatformsConfigured()
		return platforms.DefaultZedDeleteUserEnv(name)
	}
}

func ccsReadJSONCMap(path string) (map[string]any, error) { return platforms.CCSReadJSONCMap(path) }
func zedSettingsPath() string                             { return clientpaths.ZedSettingsPath() }
func zedEnvFilePath() string                              { return clientpaths.ZedEnvFilePath() }
func rooCodeProfilePath() string                          { return clientpaths.RooCodeProfilePath() }
func droidSettingsPath() string                           { return clientpaths.DroidSettingsPath() }
func qwenSettingsPath() string                            { return clientpaths.QwenSettingsPath() }
func openclawConfigPath() string                          { return clientpaths.OpenClawConfigPath() }
func codebuddyModelsPath() string                         { return clientpaths.CodeBuddyModelsPath() }
func kimiConfigPath() string                              { return clientpaths.KimiConfigPath() }
func aiderConfigPath() string                             { return clientpaths.AiderConfigPath() }
func applyDroidPlatform(ep, apiKey, defaultModel, proto string, models []string) error {
	ensurePlatformsConfigured()
	return platforms.ApplyDroidPlatform(ep, apiKey, defaultModel, proto, models)
}
func normalizeAiderOpenAIModel(m string) string { return platforms.NormalizeAiderOpenAIModel(m) }
