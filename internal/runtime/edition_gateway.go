package runtime

import (
	"net/http"
	"strings"
)

const (
	winW    = 1180
	winH    = 780
	minWinW = 800
	minWinH = 620
)

func activeWorkshopOrigin() string {
	setMu.Lock()
	custom := strings.TrimSpace(cfg.CustomWorkshopURL)
	setMu.Unlock()
	if custom != "" {
		return strings.TrimRight(custom, "/")
	}
	return strings.TrimRight(defaultWorkshopOrigin, "/")
}

func editionBrandMap() map[string]any {
	setMu.Lock()
	hideSponsor := cfg.HideSponsor
	setMu.Unlock()
	return map[string]any{
		"edition":          editionID,
		"appName":          windowTitle,
		"displayName":      displayBrandName,
		"cliName":          cliBinaryName,
		"deepLinkScheme":   deepLinkScheme,
		"homeUrl":          defaultHomeURL,
		"workshopUrl":      activeWorkshopOrigin(),
		"defaultWorkshop":  defaultWorkshopOrigin,
		"repoUrl":          defaultRepoURL,
		"hasShim":               editionHasEmbeddedShim,
		"lockOfficialSite":      editionLockOfficialSite,
		"localProxyEnabled":     editionLocalProxyEnabled,
		"localProxyDefaultPort": editionLocalProxyPort,
		"sponsor": map[string]any{
			"enabled":  editionSponsorEnabled && !hideSponsor,
			"hidden":   hideSponsor,
			"name":     editionSponsorName,
			"url":      editionSponsorURL,
			"endpoint": editionSponsorEndpoint,
		},
	}
}

func registerGatewayPlatformRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/platforms", apiPlatforms)
	mux.HandleFunc("/api/platform/apply", apiPlatformApply)
	mux.HandleFunc("/api/platform/restore", apiPlatformRestore)
	mux.HandleFunc("/api/platform/test", apiPlatformTest)
	mux.HandleFunc("/api/platform/bind-key", apiPlatformBindKey)
	mux.HandleFunc("/api/platform/active", apiPlatformActive)
	mux.HandleFunc("/api/platform/order", apiPlatformOrder)
	mux.HandleFunc("/api/platform/proto", apiPlatformProto)
	mux.HandleFunc("/api/platform/models", apiPlatformModels)
	mux.HandleFunc("/api/platform/model-config", apiPlatformModelConfig)
	mux.HandleFunc("/api/platform/sync-all", apiPlatformSyncAll)
	mux.HandleFunc("/api/platform/open-config", apiPlatformOpenConfig)
	mux.HandleFunc("/api/platform/relaunch", apiPlatformRelaunch)
	mux.HandleFunc("/api/platform/launch-config", apiPlatformLaunchConfig)
}

func appendGatewayPlatformState(resp map[string]any) {
	resp["platforms"] = collectPlatformsState()
	setMu.Lock()
	ap := strings.TrimSpace(cfg.ActivePlatform)
	setMu.Unlock()
	if ap == "" {
		ap = "antigravity"
	}
	resp["activePlatform"] = ap
}

func keyForAntigravity() string {
	return effectiveKeyForPlatform("antigravity")
}

func billingTarget(r *http.Request) (string, string) {
	if r != nil {
		if keyID := strings.TrimSpace(r.URL.Query().Get("keyId")); keyID != "" {
			if k, ok := findKeyByID(keyID); ok {
				return endpointForKeyEntry(k), k.Key
			}
		}
		if pid := strings.TrimSpace(r.URL.Query().Get("platform")); pid != "" {
			if k, ok := resolvePlatformKeyEntry(pid); ok && strings.TrimSpace(k.Key) != "" {
				return endpointForKeyEntry(k), k.Key
			}
			return activeEndpoint(), effectiveKeyForPlatform(pid)
		}
	}
	if k, ok := resolvePlatformKeyEntry("antigravity"); ok && strings.TrimSpace(k.Key) != "" {
		return endpointForKeyEntry(k), k.Key
	}
	return activeEndpoint(), currentKey()
}

func restoreAllPlatformsOnReset() {
	restoreExtraPlatformsSilent()
	setMu.Lock()
	cfg.PlatformKeys = nil
	cfg.PlatformModes = nil
	cfg.PlatformProtos = nil
	cfg.PlatformModels = nil
	cfg.ClaudeSlots = nil
	cfg.ActivePlatform = "antigravity"
	setMu.Unlock()
}
