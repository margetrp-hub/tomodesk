package runtime

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
	"github.com/ohlao/tomodesk/internal/transport/httpapi"
	"io"
	"io/fs"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var shimOnce sync.Once

var shimBin []byte

func shimBytes() []byte {
	shimOnce.Do(func() {
		r, err := gzip.NewReader(bytes.NewReader(shimGz))
		if err != nil {
			return
		}
		defer r.Close()
		shimBin, _ = io.ReadAll(r)
	})
	return shimBin
}

var version = defaultVersion

type keyEntry = coresettings.KeyEntry

func cloneClaudeSlots(src map[string]string) map[string]string {
	return coresettings.CloneClaudeSlots(src)
}

func normalizeKeyEntryBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if isOfficialOhlaoNodeURL(trimmed) {
		return "", nil
	}
	norm, err := validateCustomSub2APISiteURL(trimmed)
	if err != nil {
		return "", err
	}
	if isOfficialOhlaoNodeURL(norm) {
		return "", nil
	}
	return norm, nil
}

func endpointForKeyEntry(k keyEntry) string {
	if u := strings.TrimSpace(k.BaseURL); u != "" {
		return normalizeGatewayURL(u)
	}
	return activeEndpoint()
}

func syncKeyEntryToPlatformLocked(pid string, k keyEntry) {
	meta, ok := findPlatformMeta(pid)
	if !ok {
		return
	}
	if strings.TrimSpace(k.Model) != "" {
		if cfg.PlatformModels == nil {
			cfg.PlatformModels = map[string]string{}
		}
		cfg.PlatformModels[meta.ID] = strings.TrimSpace(k.Model)
	}
	if meta.SupportsProto && strings.TrimSpace(k.Protocol) != "" {
		if cfg.PlatformProtos == nil {
			cfg.PlatformProtos = map[string]string{}
		}
		cfg.PlatformProtos[meta.ID] = normalizePlatformProto(k.Protocol)
	}
	if meta.ID == "claude" && len(k.ClaudeSlots) > 0 {
		cfg.ClaudeSlots = cloneClaudeSlots(k.ClaudeSlots)
	}
}

type settings = coresettings.Settings

var (
	lastProbeMu  sync.Mutex
	lastProbeAt  time.Time
	setMu        sync.Mutex
	cfg          settings
	logMu        sync.Mutex
	subs         = map[chan string]bool{}
	logFile      *os.File
	sessionToken = initSessionToken()
)

func initSessionToken() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x%x", time.Now().UnixNano(), os.Getpid())
	}
	return hex.EncodeToString(b[:])
}

var (
	apiGetOnlyPaths = map[string]bool{
		"/api/state": true, "/api/billing": true, "/api/events": true, "/api/deeplink/pending": true,
		"/api/doctor": true, "/api/doctor/heal/preview": true, "/api/profiles": true, "/api/tray/summary": true,
		"/api/insights": true, "/api/insights/handoff": true, "/api/insights/session": true, "/api/insights/export-md": true,
		"/api/app/update": true, "/api/hooks/state": true, "/api/skins/state": true, "/api/skins/wallpaper-preview": true,
		"/api/skins/splash-videos": true, "/api/skins/splash-video": true, "/api/skins/agtheme/catalog": true,
		"/api/skins/agtheme/export": true, "/api/skins/agtheme/asset": true, "/api/skins/agtheme/remote-cover": true,
		"/api/workshop/items": true, "/api/cockpit/overview": true, "/api/codex/pets": true, "/api/codex/pets/sprite": true,
		"/api/account/state": true, "/api/account/groups": true, "/api/account/keys": true, "/api/official-accounts": true, "/api/official-accounts/oauth/status": true, "/api/official-accounts/exit-ip": true, "/api/accounts/external-tools": true,
		"/api/mcp/state": true, "/api/mcp/discover": true, "/api/skills/discover": true, "/api/skills/matrix": true, "/api/skills/market-search": true,
		"/api/memory/rules": true, "/api/memory/rules/read": true, "/api/memory/mcp-status": true, "/api/memory/graph": true,
		"/api/memory/native": true, "/api/memory/native/read": true, "/api/memory/health": true, "/api/memory/vault": true, "/api/guard/state": true,
		"/api/knowledge/graph": true, "/api/knowledge/node": true,
		"/api/pet/events": true, "/api/pet/status": true, "/api/pet/mascot-pack": true, "/api/pet/video": true,
		"/api/bootstrap/prereqs": true, "/api/bootstrap/catalog": true, "/api/bootstrap/jobs": true, "/api/tidy/scan": true,
		"/api/cost-audit/state": true,
		"/api/alerts":           true, "/api/usage/summary": true, "/api/usage/relay": true,
		"/api/doctor/wizard": true, "/api/doctor/report": true,
		"/api/local-proxy/status": true,
		"/api/billing/cache":      true,
		"/api/logs/recent":        true,
	}
	apiGetOrPostPaths = map[string]bool{
		"/api/hotkey": true, "/api/skins/diy": true, "/api/profile/export": true,
		"/api/skins/template/preview-svg": true, "/api/insights/sources": true, "/api/knowledge/vaults": true,
		"/api/ui-prefs": true, "/api/platform/launch-config": true,
	}
	apiGetOrPutPaths = map[string]bool{
		"/api/alerts/settings": true,
	}
	apiQueryTokenPaths = map[string]bool{
		"/api/events": true, "/api/pet/events": true, "/api/pet/video": true,
		"/api/skins/wallpaper-preview": true, "/api/skins/splash-video": true,
		"/api/skins/agtheme/export": true, "/api/skins/agtheme/asset": true,
		"/api/skins/agtheme/remote-cover": true, "/api/skins/template/preview-svg": true,
		"/api/codex/pets/sprite": true,
	}
)

func isAllowedHost(r *http.Request, hostAddr string) bool {
	return httpapi.IsAllowedHost(r, hostAddr)
}

func isAllowedOrigin(origin, hostAddr string) bool {
	return httpapi.IsAllowedOrigin(origin, hostAddr)
}

func withSecurity(hostAddr string, next http.Handler) http.Handler {
	return httpapi.WithSecurity(httpapi.SecurityConfig{
		HostAddr:        hostAddr,
		SessionToken:    sessionToken,
		GetOnlyPaths:    apiGetOnlyPaths,
		GetOrPostPaths:  apiGetOrPostPaths,
		GetOrPutPaths:   apiGetOrPutPaths,
		QueryTokenPaths: apiQueryTokenPaths,
	}, next)
}

// uiDistOverrideFS 仅供单元测试注入内存 fstest.MapFS；生产路径永远为空，使用内嵌 uiDistFS。
var uiDistOverrideFS fs.FS

func activeUIDistFS() fs.FS {
	if uiDistOverrideFS != nil {
		return uiDistOverrideFS
	}
	if activeEditionUIFS != nil {
		return activeEditionUIFS
	}
	sub, err := fs.Sub(uiDistFS, "dist")
	if err != nil {
		return nil
	}
	return sub
}

func serveIndexHTML(w http.ResponseWriter, r *http.Request) {
	serveUI(w, r)
}

func serveUI(w http.ResponseWriter, r *http.Request) {
	httpapi.ServeUI(w, r, httpapi.UIServerConfig{
		DistFS:          activeUIDistFS,
		SessionToken:    sessionToken,
		WorkshopOrigins: activeWorkshopOrigin,
		AppTitle:        func() string { return displayBrandName },
	})
}

func buildMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", serveUI)
	mux.HandleFunc("/api/state", apiState)
	mux.HandleFunc("/api/save", apiSave)
	mux.HandleFunc("/api/pick-dir", apiPickDir)
	mux.HandleFunc("/api/redetect", apiRedetect)
	mux.HandleFunc("/api/go", apiSimple(runAll))
	mux.HandleFunc("/api/theme", apiTheme)
	mux.HandleFunc("/api/theme/install", apiTheme)
	mux.HandleFunc("/api/theme-uninstall", apiSimple(runThemeUninstall))
	mux.HandleFunc("/api/theme/uninstall", apiSimple(runThemeUninstall))
	mux.HandleFunc("/api/agy-fast", apiAgyFast)
	mux.HandleFunc("/api/agy-fast-uninstall", apiSimple(runAgyFastUninstall))
	mux.HandleFunc("/api/addon/install", apiAddonInstall)
	mux.HandleFunc("/api/addon/uninstall", apiAddonUninstall)
	mux.HandleFunc("/api/addon/install-github", apiAddonInstallGitHub)
	mux.HandleFunc("/api/addon/install-local", apiAddonInstallLocal)
	mux.HandleFunc("/api/addon/uninstall-custom", apiAddonUninstallCustom)
	mux.HandleFunc("/api/addon/open-dir", apiAddonOpenDir)
	mux.HandleFunc("/api/mcp/state", apiMCPState)
	mux.HandleFunc("/api/mcp/discover", apiMCPDiscover)
	mux.HandleFunc("/api/mcp/upsert", apiMCPUpsert)
	mux.HandleFunc("/api/mcp/toggle", apiMCPToggle)
	mux.HandleFunc("/api/mcp/delete", apiMCPDelete)
	mux.HandleFunc("/api/skills/discover", apiSkillsDiscover)
	mux.HandleFunc("/api/skills/matrix", apiSkillsMatrix)
	mux.HandleFunc("/api/skills/toggle", apiSkillsToggle)
	mux.HandleFunc("/api/skills/market-search", apiSkillsMarketSearch)
	mux.HandleFunc("/api/memory/rules", apiMemoryRulesState)
	mux.HandleFunc("/api/memory/rules/read", apiMemoryRulesRead)
	mux.HandleFunc("/api/memory/rules/write-target", apiMemoryRulesWriteTarget)
	mux.HandleFunc("/api/memory/rules/open", apiMemoryRulesOpen)
	mux.HandleFunc("/api/memory/rules/save", apiMemoryRulesSave)
	mux.HandleFunc("/api/memory/rules/sync", apiMemoryRulesSync)
	mux.HandleFunc("/api/memory/rules/delete", apiMemoryRulesDelete)
	mux.HandleFunc("/api/memory/mcp-status", apiMemoryMCPStatus)
	mux.HandleFunc("/api/memory/mcp-toggle", apiMemoryMCPToggle)
	mux.HandleFunc("/api/memory/graph", apiMemoryGraphRead)
	mux.HandleFunc("/api/memory/graph/add", apiMemoryGraphAdd)
	mux.HandleFunc("/api/memory/graph/delete", apiMemoryGraphDelete)
	mux.HandleFunc("/api/memory/graph/open", apiMemoryGraphOpen)
	mux.HandleFunc("/api/memory/native", apiMemoryNativeList)
	mux.HandleFunc("/api/memory/native/read", apiMemoryNativeRead)
	mux.HandleFunc("/api/memory/native/open", apiMemoryNativeOpen)
	mux.HandleFunc("/api/memory/health", apiMemoryHealth)
	mux.HandleFunc("/api/memory/clean", apiMemoryClean)
	mux.HandleFunc("/api/memory/vault", apiMemoryVaultList)
	mux.HandleFunc("/api/memory/vault/save", apiMemoryVaultSave)
	mux.HandleFunc("/api/memory/vault/delete", apiMemoryVaultDelete)
	mux.HandleFunc("/api/memory/vault/distill", apiMemoryVaultDistill)
	mux.HandleFunc("/api/memory/vault/sync-pinned", apiMemoryVaultSyncPinned)
	mux.HandleFunc("/api/memory/vault/open", apiMemoryVaultOpen)
	mux.HandleFunc("/api/memory/vault/translate", apiMemoryVaultTranslate)
	mux.HandleFunc("/api/knowledge/graph", apiKnowledgeGraph)
	mux.HandleFunc("/api/knowledge/node", apiKnowledgeNodeDetail)
	mux.HandleFunc("/api/knowledge/vaults", apiKnowledgeVaults)
	mux.HandleFunc("/api/knowledge/relation", apiKnowledgeRelation)
	mux.HandleFunc("/api/knowledge/open", apiKnowledgeOpen)
	mux.HandleFunc("/api/guard/state", apiGuardState)
	mux.HandleFunc("/api/guard/toggle", apiGuardToggle)
	mux.HandleFunc("/api/guard/config", apiGuardConfig)
	mux.HandleFunc("/api/guard/test", apiGuardTest)
	mux.HandleFunc("/api/insights/export-md", apiInsightsExportMD)
	mux.HandleFunc("/api/install-node", apiSimple(runInstallNode))
	mux.HandleFunc("/api/install", apiInstall)
	mux.HandleFunc("/api/shortcut", apiSimple(createShortcut))
	mux.HandleFunc("/api/antigravity-url", func(w http.ResponseWriter, r *http.Request) {
		u, v, err := officialInstaller()
		w.Header().Set("content-type", "application/json")
		if err != nil {
			json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "page": officialPage})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"url": u, "version": v})
	})
	mux.HandleFunc("/api/reset", apiSimple(runReset))
	mux.HandleFunc("/api/events", apiEvents)
	mux.HandleFunc("/api/open", apiOpen)
	mux.HandleFunc("/api/drag", func(w http.ResponseWriter, r *http.Request) {
		startDrag()
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/api/resize", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Edge string `json:"edge"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		startResize(strings.ToLower(strings.TrimSpace(body.Edge)))
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/api/minimize", func(w http.ResponseWriter, r *http.Request) {
		minimizeWindow()
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/api/maximize", func(w http.ResponseWriter, r *http.Request) {
		maxed := toggleMaximizeWindow()
		w.Header().Set("content-type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "maximized": maxed})
	})
	mux.HandleFunc("/api/window/theme", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Mode      string `json:"mode"`
			BgHex     string `json:"bgHex"`
			BorderHex string `json:"borderHex"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
		}
		applyWindowThemeNative(body.Mode, body.BgHex, body.BorderHex)
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/api/app/update", apiAppUpdateCheck)
	mux.HandleFunc("/api/app/upgrade", apiAppSelfUpgrade)
	mux.HandleFunc("/api/app/stage-tauri-update", apiAppStageTauriUpgrade)
	mux.HandleFunc("/api/hide-tray", func(w http.ResponseWriter, r *http.Request) {
		hideWindowToTray()
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/api/window/focus", func(w http.ResponseWriter, r *http.Request) {
		focusMainWindow()
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		stopGlobalHotkey()
		quitAppNow()
	})

	onInsightsCacheDropHook = func(source, sessionID, title string, dropCount int) {
		msg := fmt.Sprintf("%s 会话检出 %d 次缓存掉线", firstNonEmpty(source, "终端"), dropCount)
		if strings.TrimSpace(title) != "" {
			msg += " · " + title
		}
		EmitPetEvent("cache_drop", "缓存掉线预警", msg, map[string]any{
			"source":    source,
			"sessionId": sessionID,
			"dropCount": dropCount,
		})
	}

	mux.HandleFunc("/api/deeplink/pending", apiDeeplinkPending)
	mux.HandleFunc("/api/deeplink/receive", apiDeeplinkReceive)
	mux.HandleFunc("/api/deeplink/confirm", apiDeeplinkConfirm)
	mux.HandleFunc("/api/deeplink/dismiss", apiDeeplinkDismiss)
	mux.HandleFunc("/api/protocol/register", apiProtocolRegister)
	mux.HandleFunc("/api/doctor", apiDoctor)
	mux.HandleFunc("/api/doctor/fix-env", apiDoctorFixEnv)
	mux.HandleFunc("/api/doctor/heal/preview", apiDoctorHealPreview)
	mux.HandleFunc("/api/doctor/heal/apply", apiDoctorHealApply)
	mux.HandleFunc("/api/doctor/heal/undo", apiDoctorHealUndo)
	mux.HandleFunc("/api/doctor/wizard", apiDoctorWizard)
	mux.HandleFunc("/api/doctor/wizard/fix", apiDoctorWizardFix)
	mux.HandleFunc("/api/doctor/report", apiDoctorReport)
	registerAlertsRoutes(mux)
	mux.HandleFunc("/api/profiles", apiProfiles)
	mux.HandleFunc("/api/profile/apply", apiProfileApply)
	mux.HandleFunc("/api/profile/export", apiProfileExport)
	mux.HandleFunc("/api/profile/import", apiProfileImport)
	mux.HandleFunc("/api/profile/undo", apiProfileImportUndo)
	mux.HandleFunc("/api/tray/summary", apiTraySummary)
	mux.HandleFunc("/api/tray/sync-quick", apiTrayQuickSwitch)
	mux.HandleFunc("/api/insights", apiInsights)
	mux.HandleFunc("/api/insights/sources", apiInsightsSources)
	mux.HandleFunc("/api/insights/handoff", apiInsightsHandoff)
	mux.HandleFunc("/api/insights/session", apiInsightsSession)
	mux.HandleFunc("/api/insights/open-cwd", apiInsightsOpenCwd)
	mux.HandleFunc("/api/hooks/state", apiHooksState)
	mux.HandleFunc("/api/hooks/toggle", apiHooksToggle)
	mux.HandleFunc("/api/pet/events", apiPetEventsSSE)
	mux.HandleFunc("/api/pet/status", apiPetStatus)
	mux.HandleFunc("/api/pet/mascot-pack", apiPetMascotPack)
	mux.HandleFunc("/api/pet/video", apiPetVideo)
	mux.HandleFunc("/api/pet/custom-mascot", apiPetCustomMascot)
	mux.HandleFunc("/api/pet/emit", apiPetEmit)
	mux.HandleFunc("/api/skins/state", apiSkinsState)
	mux.HandleFunc("/api/skins/apply", apiSkinsApply)
	mux.HandleFunc("/api/skins/restore", apiSkinsRestore)
	mux.HandleFunc("/api/skins/wallpaper-preview", apiSkinsWallpaperPreview)
	mux.HandleFunc("/api/skins/splash-videos", apiSkinsSplashVideos)
	mux.HandleFunc("/api/skins/splash-video", apiSkinsSplashVideo)
	mux.HandleFunc("/api/skins/pick-file", apiSkinsPickFile)
	mux.HandleFunc("/api/skins/upload-media", apiSkinsUploadMedia)
	mux.HandleFunc("/api/skins/agtheme/catalog", apiSkinsAGThemeCatalog)
	mux.HandleFunc("/api/skins/agtheme/asset", apiSkinsAGThemeAsset)
	mux.HandleFunc("/api/skins/agtheme/remote-cover", apiSkinsAGThemeRemoteCover)
	mux.HandleFunc("/api/codex/pets", apiCodexPetsList)
	mux.HandleFunc("/api/codex/pets/sprite", apiCodexPetsSprite)
	mux.HandleFunc("/api/codex/pets/import", apiCodexPetsImport)
	mux.HandleFunc("/api/codex/pets/delete", apiCodexPetsDelete)
	mux.HandleFunc("/api/codex/pets/open-dir", apiCodexPetsOpenDir)
	mux.HandleFunc("/api/skins/agtheme/import", apiSkinsAGThemeImport)
	mux.HandleFunc("/api/skins/agtheme/install-remote", apiSkinsAGThemeInstallRemote)
	mux.HandleFunc("/api/skins/agtheme/sync-palette", apiSkinsAGThemeSyncPalette)
	mux.HandleFunc("/api/skins/agtheme/activate", apiSkinsAGThemeActivate)
	mux.HandleFunc("/api/skins/agtheme/uninstall", apiSkinsAGThemeUninstall)
	mux.HandleFunc("/api/skins/agtheme/export", apiSkinsAGThemeExport)
	mux.HandleFunc("/api/skins/template/extract-palette", apiSkinsTemplateExtractPalette)
	mux.HandleFunc("/api/skins/template/preview-svg", apiSkinsTemplatePreviewSVG)
	mux.HandleFunc("/api/skins/template/apply", apiSkinsTemplateApply)
	mux.HandleFunc("/api/skins/diy", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			apiSkinsDIYGet(w, r)
			return
		}
		var peek struct {
			SplashHero   string `json:"splashHero"`
			MascotMember string `json:"mascotMember"`
		}
		if r.Body != nil {
			if raw, err := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024+1024)); err == nil {
				_ = json.Unmarshal(raw, &peek)
				r.Body = io.NopCloser(bytes.NewReader(raw))
			}
		}
		apiSkinsDIYApply(w, r)
		heroPick := strings.ToLower(strings.TrimSpace(firstNonEmpty(peek.MascotMember, peek.SplashHero)))
		if heroPick != "" {
			go func(heroID string) {
				if meta, ok := GetSquadHeroMeta(heroID); ok {
					EmitPetEvent("hero_selected", "角色选择 · "+meta.Name, meta.Quote, map[string]any{"hero": meta.ID, "code": meta.Code})
				} else if heroID == "auto" {
					EmitPetEvent("hero_selected", "角色随机轮换", "每次启动从 6 位角色中随机切换", map[string]any{"hero": "auto"})
				}
			}(heroPick)
		}
	})
	mux.HandleFunc("/api/workshop/items", apiWorkshopItems)
	mux.HandleFunc("/api/workshop/install", apiWorkshopInstall)
	mux.HandleFunc("/api/workshop/uninstall", apiWorkshopUninstall)
	mux.HandleFunc("/api/workshop/publish", apiWorkshopPublish)
	mux.HandleFunc("/api/account/state", apiAccountState)
	mux.HandleFunc("/api/account/login", apiAccountLogin)
	mux.HandleFunc("/api/account/login-2fa", apiAccountLogin2FA)
	mux.HandleFunc("/api/account/logout", apiAccountLogout)
	mux.HandleFunc("/api/account/groups", apiAccountGroups)
	mux.HandleFunc("/api/account/keys", apiAccountKeys)
	mux.HandleFunc("/api/account/keys/create", apiAccountKeyCreate)
	mux.HandleFunc("/api/account/keys/update", apiAccountKeyUpdate)
	mux.HandleFunc("/api/account/keys/delete", apiAccountKeyDelete)
	mux.HandleFunc("/api/account/keys/import-local", apiAccountKeyImportLocal)
	mux.HandleFunc("/api/cockpit/overview", apiCockpitOverview)
	mux.HandleFunc("/api/cockpit/snapshot/create", apiCockpitSnapshotCreate)
	mux.HandleFunc("/api/cockpit/snapshot/restore", apiCockpitSnapshotRestore)
	mux.HandleFunc("/api/cockpit/snapshot/delete", apiCockpitSnapshotDelete)
	mux.HandleFunc("/api/cockpit/snapshot/undo", apiCockpitSnapshotUndo)
	mux.HandleFunc("/api/cockpit/codex-tune", func(w http.ResponseWriter, r *http.Request) {
		var peek struct {
			Effort          string `json:"effort"`
			ReasoningEffort string `json:"reasoningEffort"`
			ServiceTier     string `json:"serviceTier"`
			FastEnabled     *bool  `json:"fastEnabled"`
		}
		if r.Body != nil {
			if raw, err := io.ReadAll(io.LimitReader(r.Body, 64*1024)); err == nil {
				_ = json.Unmarshal(raw, &peek)
				r.Body = io.NopCloser(bytes.NewReader(raw))
			}
		}
		apiCockpitCodexTune(w, r)
		eff := strings.ToLower(strings.TrimSpace(firstNonEmpty(peek.Effort, peek.ReasoningEffort)))
		tier := strings.ToLower(strings.TrimSpace(peek.ServiceTier))
		fastOn := peek.FastEnabled != nil && *peek.FastEnabled
		if tier == "" && fastOn {
			tier = "fast"
		}
		if fastOn || tier == "fast" || tier == "priority" || eff == "xhigh" || eff == "high" {
			go EmitPetEvent("tier_fast", "Codex 高优档位", fmt.Sprintf("推理强度 %s · 服务档位 %s", firstNonEmpty(eff, "medium"), firstNonEmpty(tier, "default")), map[string]any{
				"effort":      eff,
				"serviceTier": tier,
			})
		}
	})
	mux.HandleFunc("/api/cockpit/sync-skill", apiCockpitSyncSkill)
	mux.HandleFunc("/api/hotkey", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			apiHotkeyState(w, r)
			return
		}
		apiHotkeyToggle(w, r)
	})

	mux.HandleFunc("/api/key/add", apiKeyAdd)
	mux.HandleFunc("/api/key/update", apiKeyUpdate)
	mux.HandleFunc("/api/key/select", apiKeySelect)
	mux.HandleFunc("/api/key/delete", apiKeyDelete)
	mux.HandleFunc("/api/official-accounts", apiOfficialAccountsList)
	mux.HandleFunc("/api/official-accounts/capture", apiOfficialAccountsCapture)
	mux.HandleFunc("/api/official-accounts/import", apiOfficialAccountsImport)
	mux.HandleFunc("/api/official-accounts/login", apiOfficialAccountsLogin)
	mux.HandleFunc("/api/official-accounts/switch", apiOfficialAccountsSwitch)
	mux.HandleFunc("/api/official-accounts/update", apiOfficialAccountsUpdate)
	mux.HandleFunc("/api/official-accounts/delete", apiOfficialAccountsDelete)
	mux.HandleFunc("/api/official-accounts/quota", apiOfficialAccountsQuota)
	mux.HandleFunc("/api/official-accounts/oauth/start", apiOfficialAccountsOAuthStart)
	mux.HandleFunc("/api/official-accounts/oauth/status", apiOfficialAccountsOAuthStatus)
	mux.HandleFunc("/api/official-accounts/oauth/exchange", apiOfficialAccountsOAuthExchange)
	mux.HandleFunc("/api/official-accounts/oauth/cancel", apiOfficialAccountsOAuthCancel)
	mux.HandleFunc("/api/official-accounts/exit-ip", apiOfficialAccountsExitIP)
	mux.HandleFunc("/api/accounts/external-tools", apiExternalToolsScan)
	mux.HandleFunc("/api/accounts/external-tools/import", apiExternalToolsImport)
	mux.HandleFunc("/api/accounts/external-tools/dismiss", apiExternalToolsDismiss)
	mux.HandleFunc("/api/local-proxy/status", apiLocalProxyStatus)
	mux.HandleFunc("/api/local-proxy/start", apiLocalProxyStart)
	mux.HandleFunc("/api/local-proxy/stop", apiLocalProxyStop)
	mux.HandleFunc("/api/local-proxy/config", apiLocalProxyConfig)
	mux.HandleFunc("/api/local-proxy/regenerate-key", apiLocalProxyRegenerateKey)
	mux.HandleFunc("/api/repair", apiSimple(runRepair))
	mux.HandleFunc("/api/billing", apiBilling)
	mux.HandleFunc("/api/billing/cache", apiBillingCache)
	mux.HandleFunc("/api/ui-prefs", apiUIPrefs)
	mux.HandleFunc("/api/logs/recent", apiLogsRecent)
	mux.HandleFunc("/api/usage/relay", apiUsageRelay)
	mux.HandleFunc("/api/cost-audit/state", apiCostAuditState)
	mux.HandleFunc("/api/cost-audit/run", apiCostAuditRun)
	mux.HandleFunc("/api/cost-audit/monitor", apiCostAuditMonitor)
	mux.HandleFunc("/api/mode", apiMode)
	mux.HandleFunc("/api/probe", apiProbe)
	mux.HandleFunc("/api/pin", apiPin)
	mux.HandleFunc("/api/sites/custom", apiSitesCustom)
	mux.HandleFunc("/api/settings/workshop-url", apiSettingsWorkshopURL)
	mux.HandleFunc("/api/settings/sponsor", apiSettingsSponsor)
	ensureDefaultBootstrapHooks()
	mux.HandleFunc("/api/bootstrap/prereqs", apiBootstrapPrereqs)
	mux.HandleFunc("/api/bootstrap/prereq", apiBootstrapInstallPrereq)
	mux.HandleFunc("/api/bootstrap/catalog", apiBootstrapCatalog)
	mux.HandleFunc("/api/bootstrap/install", apiBootstrapInstall)
	mux.HandleFunc("/api/bootstrap/jobs", apiBootstrapJobs)
	mux.HandleFunc("/api/bootstrap/cancel", apiBootstrapCancel)
	mux.HandleFunc("/api/bootstrap/launch", apiBootstrapLaunch)
	mux.HandleFunc("/api/bootstrap/hello-test", apiBootstrapHelloTest)
	mux.HandleFunc("/api/tidy/scan", apiTidyScan)
	mux.HandleFunc("/api/tidy/apply", apiTidyApply)
	mux.HandleFunc("/api/tidy/workspace", apiTidyWorkspace)
	mux.HandleFunc("/api/platform/apply-installed", apiPlatformApplyInstalled)
	mux.HandleFunc("/api/platform/config-dir", apiPlatformConfigDir)
	registerGatewayPlatformRoutes(mux)
	return mux
}

// Legacy Go GUI shell retired: Tauri 2 desktop shell owns window/tray/hotkey/pet overlay natively.
func runWebview(_ string) bool              { return false }
func startDrag()                            {}
func startResize(_ string)                  {}
func minimizeWindow()                       {}
func toggleMaximizeWindow() bool            { return false }
func isWindowMaximized() bool               { return false }
func applyWindowThemeNative(_, _, _ string) {}

// tryLaunchSiblingTauriShell delegates interactive GUI startup to a sibling Tauri 2 shell
// executable when ohlao-core / tomo is launched directly without CLI subcommands.
func tryLaunchSiblingTauriShell() bool {
	if strings.TrimSpace(os.Getenv("OHLAO_NO_TAURI_DELEGATE")) == "1" {
		return false
	}
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return false
	}
	dir := filepath.Dir(exe)
	selfBase := strings.ToLower(filepath.Base(exe))
	searchDirs := []string{dir}
	if strings.EqualFold(filepath.Base(dir), "runtime") {
		if parent := filepath.Dir(dir); parent != "" && parent != dir {
			searchDirs = append(searchDirs, parent)
		}
	}
	candidates := []string{"ohlao-assistant", "tomodesk"}
	if runtime.GOOS == "windows" {
		candidates = []string{"OHLAO 助手.exe", "ohlao-assistant.exe", "tomodesk.exe"}
	}
	for _, sdir := range searchDirs {
		for _, name := range candidates {
			if strings.ToLower(name) == selfBase {
				continue
			}
			target := filepath.Join(sdir, name)
			if st, serr := os.Stat(target); serr == nil && !st.IsDir() {
				cmd := noConsoleCmd(target, os.Args[1:]...)
				if cmd.Start() == nil {
					return true
				}
			}
		}
	}
	return false
}

func runMain() {
	handled, deeplinkURI := tryRunCLI(os.Args)
	if handled {
		return
	}
	if tryLaunchSiblingTauriShell() {
		return
	}

	// 单实例保护：同一时间仅允许存在一个 OHLAO 助手桌面窗口，重复打开时直接唤醒已有窗口
	acquired, releaseSingleInstance := acquireSingleInstanceLock()
	if !acquired {
		for attempt := 0; attempt < 4; attempt++ {
			if deeplinkURI != "" {
				if forwardDeeplinkToRunningInstance(deeplinkURI) {
					return
				}
			} else if focusRunningInstance() {
				return
			}
			time.Sleep(150 * time.Millisecond)
		}
		return
	}
	defer releaseSingleInstance()

	cleanupOldSelfUpgradeBinary()
	loadSettings()

	if deeplinkURI != "" {
		if forwardDeeplinkToRunningInstance(deeplinkURI) {
			return
		}
		if isImportProfileURI(deeplinkURI) {
			if cleanProfURI, err := parseOhlaoImportProfileURI(deeplinkURI); err == nil {
				setPendingProfileImportURI(cleanProfURI)
			}
		} else if isInstallAGThemeURI(deeplinkURI) {
			if agReq, err := parseOhlaoInstallAGThemeURI(deeplinkURI); err == nil {
				setPendingAGThemeInstall(agReq)
			}
		} else if p, err := parseOhlaoConnectURI(deeplinkURI); err == nil {
			setPendingConnect(p)
		}
	} else if strings.TrimSpace(os.Getenv("OHLAO_RELAUNCH")) != "1" && focusRunningInstance() {
		// 兼容旧版未加系统互斥锁的常驻实例：检测到旧实例存活时直接唤醒并退出
		return
	}

	openLog()
	go func() { _ = registerDeepLinkProtocol() }()

	mux := buildMux()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	addr := ln.Addr().String()
	writeRuntimeInstance(addr)
	defer cleanupRuntimeInstance()
	setActiveServerAddrForPetOverlay(addr)
	defer stopPetOverlayProcess()
	startCostAuditScheduler()
	defer stopCostAuditScheduler()
	startAlertsEvaluator()
	defer stopAlertsEvaluator()

	url := "http://" + addr + "/"
	go http.Serve(ln, withSecurity(addr, mux))
	go func() { time.Sleep(800 * time.Millisecond); refreshNodes() }()
	go func() {
		time.Sleep(1200 * time.Millisecond)
		skinMu.Lock()
		diyInit := loadSkinDIYConfig()
		skinMu.Unlock()
		syncPetOverlayWithDIY(diyInit)
	}()
	startSystemTray()
	defer stopSystemTray()
	startGlobalHotkey()
	defer stopGlobalHotkey()
	startTrayAlertLoop()

	if runWebview(url) {
		return
	}
	go openWindow(url)
	select {}
}

// ---------- 窗口 ----------

func neturlParse(raw string) (*neturl.URL, error) { return neturl.Parse(raw) }
