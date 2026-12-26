// agapp：Antigravity 助手。单文件 GUI（本地 HTTP + Edge app 模式渲染）。
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed all:assets/theme
var themeFS embed.FS

//go:embed all:assets/agy-fast
var agyFastFS embed.FS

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

type keyEntry struct {
	ID            string            `json:"id"`
	Key           string            `json:"key"`
	Label         string            `json:"label"`
	GroupPlatform string            `json:"groupPlatform,omitempty"`
	GroupName     string            `json:"groupName,omitempty"`
	BaseURL       string            `json:"baseUrl,omitempty"`
	Model         string            `json:"model,omitempty"`
	Protocol      string            `json:"protocol,omitempty"`
	ClaudeSlots   map[string]string `json:"claudeSlots,omitempty"`
	Note          string            `json:"note,omitempty"`
}

func cloneClaudeSlots(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, slot := range []string{"opus", "sonnet", "haiku", "smallFast"} {
		if v := strings.TrimSpace(src[slot]); v != "" {
			out[slot] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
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

type settings struct {
	Endpoint       string            `json:"endpoint"`
	Keys           []keyEntry        `json:"keys"`
	CurrentID      string            `json:"currentId"`
	Key            string            `json:"key"`
	RegisterURL    string            `json:"registerUrl"`
	InstallDir     string            `json:"installDir"`
	Dashboard      string            `json:"dashboard"`
	ThemeDone      bool              `json:"themeDone"`
	DownloadURL    string            `json:"downloadUrl"`
	FeedURL        string            `json:"feedUrl"`
	LastAGVer      string            `json:"lastAgVer"`
	Endpoints      []string          `json:"endpoints"`
	RegisterURLs   []string          `json:"registerUrls"`
	CustomSites    []string          `json:"customSites,omitempty"`
	PinnedEndpoint string            `json:"pinnedEndpoint"`
	PinnedRegister string            `json:"pinnedRegister"`
	BestEndpoint   string            `json:"bestEndpoint"`
	BestRegister   string            `json:"bestRegister"`
	Mode           string            `json:"mode"`
	PlatformKeys   map[string]string `json:"platformKeys,omitempty"`
	PlatformModes  map[string]string `json:"platformModes,omitempty"`
	PlatformProtos map[string]string `json:"platformProtos,omitempty"`
	PlatformModels map[string]string `json:"platformModels,omitempty"`
	ClaudeSlots            map[string]string `json:"claudeSlots,omitempty"`
	ActivePlatform         string            `json:"activePlatform,omitempty"`
	PlatformOrder          []string          `json:"platformOrder,omitempty"`
	ActiveOfficialAccounts map[string]string `json:"activeOfficialAccounts,omitempty"`
	ExtraSessionDirs       []string          `json:"extraSessionDirs,omitempty"`
	KnowledgeVaults        []string          `json:"knowledgeVaults,omitempty"`
	CustomWorkshopURL      string            `json:"customWorkshopUrl,omitempty"`
	HideSponsor            bool              `json:"hideSponsor,omitempty"`
}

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

func isAllowedHost(r *http.Request, hostAddr string) bool {
	if hostAddr == "" || r.Host == "" {
		return r.Host == hostAddr
	}
	if strings.EqualFold(r.Host, hostAddr) {
		return true
	}
	if _, port, err := net.SplitHostPort(hostAddr); err == nil && strings.HasPrefix(hostAddr, "127.0.0.1:") {
		if strings.EqualFold(r.Host, "localhost:"+port) {
			return true
		}
	}
	return false
}

func isAllowedOrigin(origin, hostAddr string) bool {
	if origin == "" {
		return true
	}
	if origin == "http://"+hostAddr {
		return true
	}
	if _, port, err := net.SplitHostPort(hostAddr); err == nil && strings.HasPrefix(hostAddr, "127.0.0.1:") {
		if origin == "http://localhost:"+port {
			return true
		}
	}
	return false
}

func withSecurity(hostAddr string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if !isAllowedHost(r, hostAddr) || !isAllowedOrigin(r.Header.Get("Origin"), hostAddr) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			switch r.URL.Path {
			case "/api/state", "/api/billing", "/api/events", "/api/deeplink/pending", "/api/doctor", "/api/doctor/heal/preview", "/api/profiles", "/api/tray/summary", "/api/insights", "/api/insights/handoff", "/api/insights/session", "/api/insights/export-md", "/api/app/update",
				"/api/hooks/state", "/api/skins/state", "/api/skins/wallpaper-preview", "/api/skins/splash-videos", "/api/skins/splash-video", "/api/skins/agtheme/catalog", "/api/skins/agtheme/export", "/api/skins/agtheme/asset", "/api/skins/agtheme/remote-cover", "/api/workshop/items", "/api/cockpit/overview",
				"/api/codex/pets", "/api/codex/pets/sprite",
				"/api/account/state", "/api/account/groups", "/api/account/keys", "/api/official-accounts", "/api/mcp/state", "/api/mcp/discover", "/api/skills/discover",
				"/api/memory/rules", "/api/memory/rules/read", "/api/memory/mcp-status", "/api/memory/graph", "/api/memory/native", "/api/memory/native/read", "/api/memory/health", "/api/guard/state",
				"/api/knowledge/graph", "/api/knowledge/node",
				"/api/pet/events", "/api/pet/status", "/api/pet/mascot-pack", "/api/pet/video",
				"/api/bootstrap/prereqs", "/api/bootstrap/catalog", "/api/bootstrap/jobs",
				"/api/tidy/scan":
				if r.Method != http.MethodGet {
					http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
					return
				}
			case "/api/hotkey", "/api/skins/diy", "/api/profile/export", "/api/skins/template/preview-svg", "/api/insights/sources", "/api/knowledge/vaults":
				if r.Method != http.MethodGet && r.Method != http.MethodPost {
					http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
					return
				}
			default:
				if r.Method != http.MethodPost {
					http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
					return
				}
			}
			tok := r.Header.Get("X-AG-Token")
			if tok == "" && (r.URL.Path == "/api/events" || r.URL.Path == "/api/pet/events" || r.URL.Path == "/api/pet/video" || r.URL.Path == "/api/skins/wallpaper-preview" || r.URL.Path == "/api/skins/splash-video" || r.URL.Path == "/api/skins/agtheme/export" || r.URL.Path == "/api/skins/agtheme/asset" || r.URL.Path == "/api/skins/agtheme/remote-cover" || r.URL.Path == "/api/skins/template/preview-svg" || r.URL.Path == "/api/codex/pets/sprite") {
				tok = r.URL.Query().Get("token")
			}
			if subtle.ConstantTimeCompare([]byte(tok), []byte(sessionToken)) != 1 {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// uiDistOverrideFS 仅供单元测试注入内存 fstest.MapFS；生产路径永远为空，使用内嵌 uiDistFS。
var uiDistOverrideFS fs.FS

func activeUIDistFS() fs.FS {
	if uiDistOverrideFS != nil {
		return uiDistOverrideFS
	}
	sub, err := fs.Sub(uiDistFS, "ui/dist")
	if err != nil {
		return nil
	}
	return sub
}

func serveIndexHTML(w http.ResponseWriter, r *http.Request) {
	serveUI(w, r)
}

func serveUI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	reqPath := r.URL.Path
	if reqPath == "" {
		reqPath = "/"
	}
	if strings.HasPrefix(reqPath, "/api/") || reqPath == "/api" {
		http.NotFound(w, r)
		return
	}
	if strings.Contains(reqPath, "..") || strings.Contains(reqPath, "\\") || strings.ContainsRune(reqPath, 0) {
		http.NotFound(w, r)
		return
	}

	distFS := activeUIDistFS()
	if reqPath == "/" || reqPath == "/index.html" {
		if distFS == nil {
			http.Error(w, "UI bundle unavailable", http.StatusServiceUnavailable)
			return
		}
		rawHTML, err := fs.ReadFile(distFS, "index.html")
		if err != nil || len(rawHTML) == 0 {
			http.Error(w, "UI bundle not built (run frontend build)", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		workshopOrigin := activeWorkshopOrigin()
		extraOrigins := "https://craft.ohlaoai.com https://craft.nisoogo.cv"
		if workshopOrigin != "" && !strings.Contains(extraOrigins, workshopOrigin) {
			extraOrigins += " " + workshopOrigin
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: "+extraOrigins+"; media-src 'self' data: blob: "+extraOrigins+"; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(bytes.ReplaceAll(rawHTML, []byte("__AG_SESSION_TOKEN__"), []byte(sessionToken)))
		return
	}

	if distFS == nil {
		http.NotFound(w, r)
		return
	}
	cleanRel := strings.TrimPrefix(path.Clean("/"+reqPath), "/")
	if cleanRel == "" || cleanRel == "." || cleanRel == ".gitkeep" || strings.HasPrefix(cleanRel, "..") {
		http.NotFound(w, r)
		return
	}
	info, err := fs.Stat(distFS, cleanRel)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(distFS, cleanRel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if ct := mime.TypeByExtension(path.Ext(cleanRel)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if strings.HasPrefix(cleanRel, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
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
	mux.HandleFunc("/api/addon/uninstall-custom", apiAddonUninstallCustom)
	mux.HandleFunc("/api/addon/open-dir", apiAddonOpenDir)
	mux.HandleFunc("/api/mcp/state", apiMCPState)
	mux.HandleFunc("/api/mcp/discover", apiMCPDiscover)
	mux.HandleFunc("/api/mcp/upsert", apiMCPUpsert)
	mux.HandleFunc("/api/mcp/toggle", apiMCPToggle)
	mux.HandleFunc("/api/mcp/delete", apiMCPDelete)
	mux.HandleFunc("/api/skills/discover", apiSkillsDiscover)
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
	mux.HandleFunc("/api/repair", apiSimple(runRepair))
	mux.HandleFunc("/api/billing", apiBilling)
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
	registerGatewayPlatformRoutes(mux)
	return mux
}

func main() {
	if tryRunPetOverlayMode(os.Args) {
		return
	}
	handled, deeplinkURI := tryRunCLI(os.Args)
	if handled {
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
	go func() { _ = registerOhlaoProtocol() }()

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

// ---------- API ----------

func apiState(w http.ResponseWriter, r *http.Request) {
	setMu.Lock()
	c := cloneSettingsLocked()
	setMu.Unlock()
	dir := resolveDir()
	type kv struct {
		ID            string            `json:"id"`
		Mask          string            `json:"mask"`
		Label         string            `json:"label"`
		GroupPlatform string            `json:"groupPlatform,omitempty"`
		GroupName     string            `json:"groupName,omitempty"`
		BaseURL       string            `json:"baseUrl,omitempty"`
		Model         string            `json:"model,omitempty"`
		Protocol      string            `json:"protocol,omitempty"`
		ClaudeSlots   map[string]string `json:"claudeSlots,omitempty"`
		Note          string            `json:"note,omitempty"`
	}
	list := make([]kv, 0, len(c.Keys))
	for _, k := range c.Keys {
		list = append(list, kv{
			ID:            k.ID,
			Mask:          maskKey(k.Key),
			Label:         k.Label,
			GroupPlatform: normalizeSub2APIGroupPlatform(k.GroupPlatform),
			GroupName:     strings.TrimSpace(k.GroupName),
			BaseURL:       strings.TrimSpace(k.BaseURL),
			Model:         strings.TrimSpace(k.Model),
			Protocol:      strings.TrimSpace(k.Protocol),
			ClaudeSlots:   cloneClaudeSlots(k.ClaudeSlots),
			Note:          strings.TrimSpace(k.Note),
		})
	}
	_, nodeVer, nodeOk := checkNode22()
	agVer := agVersion(dir)
	officialAccts, officialLive := collectOfficialAccountsPublicState()
	w.Header().Set("content-type", "application/json")
	resp := map[string]any{
		"installed":             dir != "",
		"installDir":            dir,
		"theme":                 themeInstalled(),
		"themeVersion":          themeInstalledVersion(),
		"bundledThemeVersion":   themeBundledVersion(),
		"agyFast":               agyFastInstalled(),
		"agyFastVersion":        agyFastVersion(),
		"bundledAgyFastVersion": agyFastBundledVersion(),
		"addons":                addonsState(),
		"clientPlugins":         collectLocalClientPlugins(),
		"customSkills":          collectCustomSkillsState(),
		"nodeOk":                nodeOk,
		"nodeVer":               nodeVer,
		"downloadUrl":           c.DownloadURL,
		"downloadLabel": func() string {
			u := strings.TrimSpace(c.DownloadURL)
			if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
				return "自定义镜像直链"
			}
			return "官网下载（需自行安装）"
		}(),
		"agVersion":       agVer,
		"agNativeChinese": agSupportsNativeChinese(agVer),
		"auto":           c.InstallDir == "",
		"version":        version,
		"os":                 runtime.GOOS,
		"protocolRegistered":   isOhlaoProtocolRegistered(),
		"pendingConnect":       getPendingConnect(),
		"pendingProfileImport": getPendingProfileImportURI(),
		"keys":               list,
		"currentId":      c.CurrentID,
		"keyMask":        maskKey(currentKey()),
		"registerUrl":    activeRegister(),
		"endpoint":       activeEndpoint(),
		"bestEndpoint":   activeEndpoint(),
		"bestRegister":   activeRegister(),
		"endpoints":      c.Endpoints,
		"registerUrls":   c.RegisterURLs,
		"customSites":    customSitesCopyFromSettings(c),
		"allowedSites":      allowedAccountSitesCopy(),
		"officialSites":     officialAccountSitesCopy(),
		"workshopUrl":       activeWorkshopOrigin(),
		"customWorkshopUrl": c.CustomWorkshopURL,
		"hideSponsor":       c.HideSponsor,
		"brand":             editionBrandMap(),
		"accountGroups":    cachedAccountGroupsSnapshot(),
		"officialAccounts": officialAccts,
		"officialLive":     officialLive,
		"platformOrder":    append([]string{}, c.PlatformOrder...),
		"pinnedEndpoint":   c.PinnedEndpoint,
		"pinnedRegister": c.PinnedRegister,
		"mode":           activeMode(),
	}
	appendGatewayPlatformState(resp)
	json.NewEncoder(w).Encode(resp)
}

func activeMode() string {
	setMu.Lock()
	m := strings.TrimSpace(cfg.Mode)
	setMu.Unlock()
	if strings.EqualFold(m, "official") {
		return "official"
	}
	return "gateway"
}

func apiMode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode string `json:"mode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	next := "gateway"
	if strings.EqualFold(strings.TrimSpace(body.Mode), "official") {
		next = "official"
	}
	setMu.Lock()
	cfg.Mode = next
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "mode": next})
}

func apiSave(w http.ResponseWriter, r *http.Request) {
	var body struct{ Key, InstallDir string }
	json.NewDecoder(r.Body).Decode(&body)
	if dir := strings.TrimSpace(body.InstallDir); dir != "" && !isInstallDir(dir) {
		http.Error(w, "invalid installDir", http.StatusBadRequest)
		return
	}
	setMu.Lock()
	if strings.TrimSpace(body.Key) != "" {
		cfg.Key = strings.TrimSpace(body.Key)
	}
	if strings.TrimSpace(body.InstallDir) != "" {
		cfg.InstallDir = strings.TrimSpace(body.InstallDir)
	}
	mask := maskKey(cfg.Key)
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "keyMask": mask})
}

func apiKeyAdd(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var body struct {
		Key           string            `json:"key"`
		Label         string            `json:"label"`
		GroupPlatform string            `json:"groupPlatform"`
		GroupName     string            `json:"groupName"`
		BaseURL       string            `json:"baseUrl"`
		Model         string            `json:"model"`
		Protocol      string            `json:"protocol"`
		ClaudeSlots   map[string]string `json:"claudeSlots"`
		Note          string            `json:"note"`
		BindPlatform  string            `json:"bindPlatform"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&body) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	key := strings.TrimSpace(body.Key)
	if key == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "API Key 不能为空"})
		return
	}
	baseURL, err := normalizeKeyEntryBaseURL(body.BaseURL)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	id := fmt.Sprintf("k%d", time.Now().UnixNano())
	gp := normalizeSub2APIGroupPlatform(body.GroupPlatform)
	gn := strings.TrimSpace(body.GroupName)
	proto := ""
	if strings.TrimSpace(body.Protocol) != "" {
		proto = normalizePlatformProto(body.Protocol)
	}
	entry := keyEntry{
		ID:            id,
		Key:           key,
		Label:         strings.TrimSpace(body.Label),
		GroupPlatform: gp,
		GroupName:     gn,
		BaseURL:       baseURL,
		Model:         strings.TrimSpace(body.Model),
		Protocol:      proto,
		ClaudeSlots:   cloneClaudeSlots(body.ClaudeSlots),
		Note:          strings.TrimSpace(body.Note),
	}
	setMu.Lock()
	cfg.Keys = append(cfg.Keys, entry)
	cfg.CurrentID = id
	cfg.Key = ""
	if baseURL != "" {
		cfg.CustomSites = appendUniqueFoldURL(cfg.CustomSites, baseURL)
		cfg.Endpoints = appendUniqueFoldURL(cfg.Endpoints, baseURL)
		cfg.RegisterURLs = appendUniqueFoldURL(cfg.RegisterURLs, baseURL)
	}
	if bp := strings.TrimSpace(body.BindPlatform); bp != "" {
		if meta, ok := findPlatformMeta(bp); ok {
			if cfg.PlatformKeys == nil {
				cfg.PlatformKeys = map[string]string{}
			}
			cfg.PlatformKeys[meta.ID] = id
			syncKeyEntryToPlatformLocked(meta.ID, entry)
		}
	}
	setMu.Unlock()
	saveSettings()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"id":            entry.ID,
		"label":         entry.Label,
		"mask":          maskKey(entry.Key),
		"groupPlatform": entry.GroupPlatform,
		"groupName":     entry.GroupName,
		"baseUrl":       entry.BaseURL,
		"model":         entry.Model,
		"protocol":      entry.Protocol,
		"claudeSlots":   entry.ClaudeSlots,
		"note":          entry.Note,
	})
}

func apiKeyUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var body struct {
		ID            string             `json:"id"`
		Key           *string            `json:"key"`
		Label         *string            `json:"label"`
		GroupPlatform *string            `json:"groupPlatform"`
		GroupName     *string            `json:"groupName"`
		BaseURL       *string            `json:"baseUrl"`
		Model         *string            `json:"model"`
		Protocol      *string            `json:"protocol"`
		ClaudeSlots   *map[string]string `json:"claudeSlots"`
		Note          *string            `json:"note"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&body) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	id := strings.TrimSpace(body.ID)
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少 KEY ID"})
		return
	}
	var parsedBaseURL string
	if body.BaseURL != nil {
		var err error
		parsedBaseURL, err = normalizeKeyEntryBaseURL(*body.BaseURL)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
	}
	setMu.Lock()
	foundIdx := -1
	for i := range cfg.Keys {
		if cfg.Keys[i].ID == id {
			foundIdx = i
			break
		}
	}
	if foundIdx < 0 {
		setMu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应的本地 KEY"})
		return
	}
	if body.Key != nil && strings.TrimSpace(*body.Key) != "" {
		cfg.Keys[foundIdx].Key = strings.TrimSpace(*body.Key)
	}
	if body.Label != nil {
		cfg.Keys[foundIdx].Label = strings.TrimSpace(*body.Label)
	}
	if body.GroupPlatform != nil {
		cfg.Keys[foundIdx].GroupPlatform = normalizeSub2APIGroupPlatform(*body.GroupPlatform)
	}
	if body.GroupName != nil {
		cfg.Keys[foundIdx].GroupName = strings.TrimSpace(*body.GroupName)
	}
	if body.BaseURL != nil {
		cfg.Keys[foundIdx].BaseURL = parsedBaseURL
		if parsedBaseURL != "" {
			cfg.CustomSites = appendUniqueFoldURL(cfg.CustomSites, parsedBaseURL)
			cfg.Endpoints = appendUniqueFoldURL(cfg.Endpoints, parsedBaseURL)
			cfg.RegisterURLs = appendUniqueFoldURL(cfg.RegisterURLs, parsedBaseURL)
		}
	}
	if body.Model != nil {
		cfg.Keys[foundIdx].Model = strings.TrimSpace(*body.Model)
	}
	if body.Protocol != nil {
		if strings.TrimSpace(*body.Protocol) == "" {
			cfg.Keys[foundIdx].Protocol = ""
		} else {
			cfg.Keys[foundIdx].Protocol = normalizePlatformProto(*body.Protocol)
		}
	}
	if body.ClaudeSlots != nil {
		cfg.Keys[foundIdx].ClaudeSlots = cloneClaudeSlots(*body.ClaudeSlots)
	}
	if body.Note != nil {
		cfg.Keys[foundIdx].Note = strings.TrimSpace(*body.Note)
	}
	updated := cfg.Keys[foundIdx]
	for pid, boundID := range cfg.PlatformKeys {
		if boundID == updated.ID {
			if body.Model != nil {
				if cfg.PlatformModels == nil {
					cfg.PlatformModels = map[string]string{}
				}
				if updated.Model == "" {
					delete(cfg.PlatformModels, pid)
				} else {
					cfg.PlatformModels[pid] = updated.Model
				}
			}
			if body.Protocol != nil && updated.Protocol != "" {
				if meta, ok := findPlatformMeta(pid); ok && meta.SupportsProto {
					if cfg.PlatformProtos == nil {
						cfg.PlatformProtos = map[string]string{}
					}
					cfg.PlatformProtos[pid] = updated.Protocol
				}
			}
			if body.ClaudeSlots != nil && pid == "claude" {
				cfg.ClaudeSlots = cloneClaudeSlots(updated.ClaudeSlots)
			}
		}
	}
	setMu.Unlock()
	saveSettings()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"id":            updated.ID,
		"label":         updated.Label,
		"mask":          maskKey(updated.Key),
		"groupPlatform": updated.GroupPlatform,
		"groupName":     updated.GroupName,
		"baseUrl":       updated.BaseURL,
		"model":         updated.Model,
		"protocol":      updated.Protocol,
		"claudeSlots":   updated.ClaudeSlots,
		"note":          updated.Note,
	})
}

func apiKeySelect(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	json.NewDecoder(r.Body).Decode(&body)
	setMu.Lock()
	for _, k := range cfg.Keys {
		if k.ID == body.ID {
			cfg.CurrentID = body.ID
			break
		}
	}
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func apiKeyDelete(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	json.NewDecoder(r.Body).Decode(&body)
	setMu.Lock()
	out := cfg.Keys[:0]
	for _, k := range cfg.Keys {
		if k.ID != body.ID {
			out = append(out, k)
		}
	}
	cfg.Keys = out
	if cfg.CurrentID == body.ID {
		cfg.CurrentID = ""
		if len(cfg.Keys) > 0 {
			cfg.CurrentID = cfg.Keys[0].ID
		}
	}
	for pid, kid := range cfg.PlatformKeys {
		if kid == body.ID {
			delete(cfg.PlatformKeys, pid)
		}
	}
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func apiRedetect(w http.ResponseWriter, r *http.Request) {
	setMu.Lock()
	cfg.InstallDir = ""
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"installDir": resolveDir()})
}

func apiPickDir(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"dir": pickDirectoryDialog()})
}

func apiSimple(fn func()) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true})
		go func() {
			defer emitDone()
			fn()
		}()
	}
}

func apiEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no flush", 500)
		return
	}
	ch := make(chan string, 128)
	logMu.Lock()
	subs[ch] = true
	logMu.Unlock()
	defer func() {
		logMu.Lock()
		delete(subs, ch)
		logMu.Unlock()
	}()
	w.Header().Set("content-type", "text/event-stream")
	w.Header().Set("cache-control", "no-cache")
	w.WriteHeader(200)
	for {
		select {
		case msg := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", msg)
			fl.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

var (
	secretKeyRe = regexp.MustCompile(`sk-[A-Za-z0-9_-]{8,}`)
	bearerRe    = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._-]{8,}`)
)

func redactSecrets(s string) string {
	s = secretKeyRe.ReplaceAllString(s, "sk-***")
	return bearerRe.ReplaceAllString(s, "Bearer ***")
}

var allowedOpenHTTPSHosts = map[string]bool{
	"ohlaoai.com":                          true,
	"cn.ohlaoai.com":                       true,
	"api.ohlaoai.com":                      true,
	"craft.ohlaoai.com":                    true,
	"nisoogo.cv":                           true,
	"www.nisoogo.cv":                       true,
	"craft.nisoogo.cv":                     true,
	"claude.ai":                            true,
	"www.claude.ai":                        true,
	"claude.com":                           true,
	"www.claude.com":                       true,
	"anthropic.com":                        true,
	"www.anthropic.com":                    true,
	"docs.anthropic.com":                   true,
	"openai.com":                           true,
	"www.openai.com":                       true,
	"platform.openai.com":                  true,
	"opencode.ai":                          true,
	"www.opencode.ai":                      true,
	"antigravity.google":                   true,
	"cursor.com":                           true,
	"www.cursor.com":                       true,
	"downloads.cursor.com":                 true,
	"cherry-ai.com":                        true,
	"www.cherry-ai.com":                    true,
	"chatboxai.app":                        true,
	"www.chatboxai.app":                    true,
	"download.chatboxai.app":               true,
	"github.com":                           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
	"opencat.app":                          true,
	"www.opencat.app":                      true,
	"usemagpie.ai":                         true,
	"www.usemagpie.ai":                     true,
	"ai.google.dev":                        true,
	"nodejs.org":                           true,
	"git-scm.com":                          true,
	"apps.apple.com":                       true,
	"play.google.com":                      true,
}

func isAllowedOpenHTTPSHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if allowedOpenHTTPSHosts[h] {
		return true
	}
	for _, suf := range []string{
		".ohlaoai.com", ".nisoogo.cv",
		".claude.ai", ".claude.com", ".anthropic.com",
		".openai.com", ".opencode.ai", ".antigravity.google",
		".cursor.com", ".cherry-ai.com", ".chatboxai.app",
		".github.com", ".githubusercontent.com",
		".opencat.app", ".usemagpie.ai",
	} {
		if strings.HasSuffix(h, suf) {
			return true
		}
	}
	setMu.Lock()
	customURLs := []string{cfg.RegisterURL, cfg.DownloadURL, cfg.Endpoint}
	customURLs = append(customURLs, cfg.RegisterURLs...)
	customURLs = append(customURLs, cfg.Endpoints...)
	customURLs = append(customURLs, cfg.CustomSites...)
	setMu.Unlock()
	for _, cu := range customURLs {
		if pu, err := neturl.Parse(strings.TrimSpace(cu)); err == nil && strings.EqualFold(pu.Scheme, "https") && strings.EqualFold(pu.Hostname(), h) {
			return true
		}
	}
	return false
}

func customSitesCopyFromSettings(c settings) []string {
	out := make([]string, 0, len(c.CustomSites))
	seen := map[string]bool{}
	for _, raw := range c.CustomSites {
		if norm, err := validateCustomSub2APISiteURL(raw); err == nil && !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out
}

// validateCustomSub2APISiteURL 严格校验用户自定义的 sub2api 站点 URL（仅允许公网 HTTPS 基址，严防 SSRF）。
func validateCustomSub2APISiteURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("站点地址不能为空")
	}
	if strings.ContainsAny(raw, " \t\r\n\x00\\") {
		return "", fmt.Errorf("站点地址包含非法字符")
	}
	u, err := neturl.Parse(raw)
	if err != nil || u == nil {
		return "", fmt.Errorf("站点地址格式无效")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", fmt.Errorf("仅允许使用 https:// 开头的站点地址")
	}
	if u.User != nil {
		return "", fmt.Errorf("站点地址不允许包含用户信息")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("站点地址不允许携带查询参数或锚点")
	}
	if strings.TrimRight(u.Path, "/") != "" {
		return "", fmt.Errorf("站点地址仅允许填写根域名基址（例如 https://sub.example.com）")
	}

	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return "", fmt.Errorf("缺少主机名")
	}
	if port := strings.TrimSpace(u.Port()); port != "" {
		pNum, pErr := strconv.Atoi(port)
		if pErr != nil || pNum < 1 || pNum > 65535 {
			return "", fmt.Errorf("端口号无效")
		}
	}

	// 严格防 SSRF：拦截本机、内网保留域名与私网/回环/链路本地/未指定/CGNAT IP
	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".lan") ||
		strings.HasSuffix(host, ".localdomain") {
		return "", fmt.Errorf("不允许添加本机或内网域名")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return "", fmt.Errorf("不允许添加私网、回环或链路本地 IP 地址")
		}
		if ip4 := ip.To4(); ip4 != nil {
			// RFC 6598 CGNAT 100.64.0.0/10
			if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
				return "", fmt.Errorf("不允许添加内网共享地址段 (100.64.0.0/10)")
			}
			// 0.0.0.0/8
			if ip4[0] == 0 {
				return "", fmt.Errorf("不允许添加保留 IP 地址")
			}
		}
		hostOut := host
		if strings.Contains(hostOut, ":") {
			hostOut = "[" + hostOut + "]"
		}
		if port := strings.TrimSpace(u.Port()); port != "" && port != "443" {
			return "https://" + hostOut + ":" + port, nil
		}
		return "https://" + hostOut, nil
	}

	// 域名语法校验：至少包含一个点，仅允许 [a-z0-9.-]，首尾不能为点或短横线
	if !strings.Contains(host, ".") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return "", fmt.Errorf("请输入有效的公网域名")
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", fmt.Errorf("域名格式无效")
		}
		for i := 0; i < len(label); i++ {
			ch := label[i]
			if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-') {
				return "", fmt.Errorf("域名包含非法字符")
			}
		}
	}
	// RFC 1123 / ICANN 顶域校验：TLD 必须为纯字母（长度 >= 2）或 xn-- 国际化顶域，
	// 一次性彻底封堵八进制/十六进制/缩写 IPv4（如 0177.0.0.1、0x7f.0.0.1、127.1、0xa9.0xfe.0xa9.0xfe）SSRF 绕过。
	tld := labels[len(labels)-1]
	isValidTLD := len(tld) >= 2 && strings.HasPrefix(tld, "xn--") && len(tld) > 4
	if !isValidTLD && len(tld) >= 2 {
		allAlpha := true
		for i := 0; i < len(tld); i++ {
			if tld[i] < 'a' || tld[i] > 'z' {
				allAlpha = false
				break
			}
		}
		isValidTLD = allAlpha
	}
	if !isValidTLD {
		return "", fmt.Errorf("域名顶级后缀无效（拒绝非标准 IP 或非法主机名）")
	}
	if port := strings.TrimSpace(u.Port()); port != "" && port != "443" {
		return "https://" + host + ":" + port, nil
	}
	return "https://" + host, nil
}

func appendUniqueFoldURL(list []string, target string) []string {
	for _, item := range list {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(item), "/"), strings.TrimRight(target, "/")) {
			return list
		}
	}
	return append(list, target)
}

func removeFoldURL(list []string, target string) []string {
	out := make([]string, 0, len(list))
	want := strings.TrimRight(target, "/")
	for _, item := range list {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(item), "/"), want) {
			continue
		}
		out = append(out, item)
	}
	return out
}

// POST /api/sites/custom
// 支持用户安全添加、切换或移除自定义的 sub2api 站点地址。
func apiSitesCustom(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Action string `json:"action"` // "add" | "remove" | "use"
		URL    string `json:"url"`
		Pin    bool   `json:"pin"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "add"
	}

	switch action {
	case "add":
		norm, err := validateCustomSub2APISiteURL(req.URL)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if isOfficialOhlaoNodeURL(norm) {
			setMu.Lock()
			if req.Pin {
				cfg.PinnedEndpoint = ""
				cfg.PinnedRegister = ""
				cfg.Endpoint = defaultEndpoint
				cfg.RegisterURL = defaultRegisterURL
			}
			c := cloneSettingsLocked()
			setMu.Unlock()
			if req.Pin {
				saveSettings()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":           true,
				"url":          norm,
				"official":     true,
				"message":      "OHLAO 官方供应商已为内置默认站点",
				"customSites":  customSitesCopyFromSettings(c),
				"allowedSites": allowedAccountSitesCopy(),
				"endpoints":    c.Endpoints,
				"registerUrls": c.RegisterURLs,
			})
			return
		}
		setMu.Lock()
		cfg.CustomSites = appendUniqueFoldURL(cfg.CustomSites, norm)
		cfg.Endpoints = appendUniqueFoldURL(cfg.Endpoints, norm)
		cfg.RegisterURLs = appendUniqueFoldURL(cfg.RegisterURLs, norm)
		if req.Pin {
			cfg.PinnedEndpoint = norm
			cfg.PinnedRegister = norm
			cfg.Endpoint = norm
			cfg.RegisterURL = norm
		}
		c := cloneSettingsLocked()
		setMu.Unlock()
		saveSettings()
		emit("已添加自定义 sub2api 站点: "+norm, "ok")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"url":          norm,
			"customSites":  customSitesCopyFromSettings(c),
			"allowedSites": allowedAccountSitesCopy(),
			"endpoints":    c.Endpoints,
			"registerUrls": c.RegisterURLs,
		})

	case "use":
		norm, err := validateCustomSub2APISiteURL(req.URL)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if isOfficialOhlaoNodeURL(norm) {
			setMu.Lock()
			if req.Pin {
				cfg.PinnedEndpoint = norm
				cfg.PinnedRegister = norm
				cfg.Endpoint = norm
				cfg.RegisterURL = norm
			} else {
				cfg.PinnedEndpoint = ""
				cfg.PinnedRegister = ""
				if !isOfficialOhlaoNodeURL(cfg.Endpoint) {
					cfg.Endpoint = defaultEndpoint
				}
				if !isOfficialOhlaoNodeURL(cfg.RegisterURL) {
					cfg.RegisterURL = defaultRegisterURL
				}
			}
			c := cloneSettingsLocked()
			setMu.Unlock()
			saveSettings()
			emit("已切回 OHLAO 官方默认供应商: "+norm, "ok")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":           true,
				"url":          norm,
				"official":     true,
				"customSites":  customSitesCopyFromSettings(c),
				"allowedSites": allowedAccountSitesCopy(),
				"endpoints":    c.Endpoints,
				"registerUrls": c.RegisterURLs,
			})
			return
		}
		setMu.Lock()
		cfg.CustomSites = appendUniqueFoldURL(cfg.CustomSites, norm)
		cfg.Endpoints = appendUniqueFoldURL(cfg.Endpoints, norm)
		cfg.RegisterURLs = appendUniqueFoldURL(cfg.RegisterURLs, norm)
		cfg.PinnedEndpoint = norm
		cfg.PinnedRegister = norm
		cfg.Endpoint = norm
		cfg.RegisterURL = norm
		c := cloneSettingsLocked()
		setMu.Unlock()
		saveSettings()
		emit("已切换至自定义站点: "+norm, "ok")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"url":          norm,
			"customSites":  customSitesCopyFromSettings(c),
			"allowedSites": allowedAccountSitesCopy(),
			"endpoints":    c.Endpoints,
			"registerUrls": c.RegisterURLs,
		})

	case "remove":
		norm, err := validateCustomSub2APISiteURL(req.URL)
		if err != nil {
			norm = strings.TrimRight(strings.TrimSpace(req.URL), "/")
		}
		if norm == "" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少要移除的站点地址"})
			return
		}
		if editionLockOfficialSite && isOfficialOhlaoNodeURL(norm) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "OHLAO 官方供应商为内置默认站点，不可删除"})
			return
		}
		setMu.Lock()
		cfg.CustomSites = removeFoldURL(cfg.CustomSites, norm)
		cfg.Endpoints = removeFoldURL(cfg.Endpoints, norm)
		cfg.RegisterURLs = removeFoldURL(cfg.RegisterURLs, norm)
		if strings.EqualFold(strings.TrimRight(cfg.PinnedEndpoint, "/"), norm) {
			cfg.PinnedEndpoint = ""
		}
		if strings.EqualFold(strings.TrimRight(cfg.PinnedRegister, "/"), norm) {
			cfg.PinnedRegister = ""
		}
		if strings.EqualFold(strings.TrimRight(cfg.Endpoint, "/"), norm) {
			cfg.Endpoint = ""
		}
		if strings.EqualFold(strings.TrimRight(cfg.RegisterURL, "/"), norm) {
			cfg.RegisterURL = ""
		}
		c := cloneSettingsLocked()
		setMu.Unlock()
		saveSettings()
		emit("已移除自定义站点: "+norm, "dim")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"url":          norm,
			"customSites":  customSitesCopyFromSettings(c),
			"allowedSites": allowedAccountSitesCopy(),
			"endpoints":    c.Endpoints,
			"registerUrls": c.RegisterURLs,
		})

	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的操作类型 action"})
	}
}

func validateOpenTarget(raw string) (string, bool) {
	if strings.ContainsAny(raw, "\r\n\x00") {
		return "", false
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if raw == "/log" {
		return logPath(), true
	}
	u, err := neturl.Parse(raw)
	if err != nil || u.User != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return "", false
	}
	if !isAllowedOpenHTTPSHost(u.Hostname()) {
		return "", false
	}
	return raw, true
}

func apiOpen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		U string `json:"u"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	raw := body.U
	if raw == "" {
		raw = r.URL.Query().Get("u")
	}
	target, ok := validateOpenTarget(raw)
	if !ok {
		http.Error(w, "invalid target", http.StatusBadRequest)
		return
	}
	openSystemTarget(target)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func emit(text, kind string) {
	text = redactSecrets(text)
	b, _ := json.Marshal(map[string]string{"text": text, "kind": kind})
	logMu.Lock()
	if logFile != nil {
		logFile.WriteString(time.Now().Format("15:04:05") + " " + text + "\n")
	}
	for ch := range subs {
		select {
		case ch <- string(b):
		default:
		}
	}
	logMu.Unlock()
}

func emitDone() {
	logMu.Lock()
	for ch := range subs {
		select {
		case ch <- `{"done":true}`:
		default:
		}
	}
	logMu.Unlock()
}

// ---------- 流程 ----------

func runAll() {
	dir := resolveDir()
	if dir == "" {
		emit("没找到 Antigravity，请在设置里手动指定路径", "err")
		return
	}
	if activeMode() == "official" {
		emit("当前模式：官方 Google 账号", "dim")
		emit("Antigravity: " + dir, "dim")
		changed, err := disableGatewayForOfficial(dir)
		if err != nil {
			emit("还原官方文件失败: "+err.Error(), "err")
			return
		}
		if changed {
			emit("已还原官方启动文件（已保留 KEY、皮肤与 agy-fast）", "ok")
		} else {
			emit("当前已是官方启动环境", "dim")
		}
		launchApp(dir, changed)
		return
	}
	agEntry, _ := resolvePlatformKeyEntry("antigravity")
	key := strings.TrimSpace(agEntry.Key)
	if key == "" {
		key = keyForAntigravity()
	}
	refreshNodes()
	ep := endpointForKeyEntry(agEntry)
	emit("Antigravity: " + dir, "dim")
	if strings.TrimSpace(key) == "" {
		emit("还没填 KEY：这次只打开 Antigravity", "dim")
		launchApp(dir, false)
		return
	}
	shimChanged, err := applyShim(dir)
	if err != nil {
		emit("垫片写入失败: " + err.Error(), "err")
		return
	}
	cfgChanged, err := writeGatewayConfig(dir, ep, key)
	if err != nil {
		emit("通道配置写入失败: " + err.Error(), "err")
		return
	}
	emit("使用端点: "+ep, "dim")
	if err := protectAutoUpdate(dir); err != nil {
		emit("自动更新防护写入失败: "+err.Error(), "err")
	}
	restoreLegacyTokenIfBackedUp()
	if fp := agBuildFingerprint(dir); fp != "" {
		ver := agVersion(dir)
		setMu.Lock()
		changedVer := cfg.LastAGVer != fp
		cfg.LastAGVer = fp
		setMu.Unlock()
		saveSettings()
		if changedVer && themeInstalled() {
			if agSupportsNativeChinese(ver) {
				emit("检测到 Antigravity "+ver+" 已原生内置简体中文，已跳过旧版汉化补丁覆写（可在高级维护中一键卸载旧版补丁）", "dim")
			} else {
				emit("检测到 Antigravity "+firstNonEmpty(ver, fp)+"，刷新皮肤…", "dim")
				go runThemeInstall()
			}
		}
	}
	launchApp(dir, shimChanged || cfgChanged)
}

func runRepair() {
	dir := resolveDir()
	if dir == "" {
		emit("没找到 Antigravity", "err")
		return
	}
	if _, err := applyShim(dir); err != nil {
		emit("垫片修复失败: " + err.Error(), "err")
		return
	}
	ep := activeEndpoint()
	key := keyForAntigravity()
	if strings.TrimSpace(key) == "" {
		emit("还没填 KEY，请先添加 KEY", "err")
		return
	}
	if _, err := writeGatewayConfig(dir, ep, key); err != nil {
		emit("通道配置写入失败: "+err.Error(), "err")
		return
	}
	emit("使用端点: "+ep, "dim")
	if err := protectAutoUpdate(dir); err != nil {
		emit("自动更新防护写入失败: "+err.Error(), "err")
	}
	restoreLegacyTokenIfBackedUp()
	emit("修复完成", "ok")
}

type installOpts struct {
	Antigravity bool `json:"antigravity"`
	Channel     bool `json:"channel"`
	Theme       bool `json:"theme"`
	AgyFast     bool `json:"agyFast"`
	Addons      bool `json:"addons"`
	InstallNode bool `json:"installNode"`
	Shortcut    bool `json:"shortcut"`
}

func apiInstall(w http.ResponseWriter, r *http.Request) {
	var o installOpts
	json.NewDecoder(r.Body).Decode(&o)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer emitDone()
		runInstall(o)
	}()
}

func runInstall(o installOpts) {
	emit("开始安装…", "ok")
	if o.Antigravity {
		ensureAntigravity()
	}
	if o.Channel {
		dir := resolveDir()
		agKey := keyForAntigravity()
		if dir == "" {
			emit("未找到 Antigravity，跳过通道配置", "err")
		} else if strings.TrimSpace(agKey) == "" {
			emit("还没填 KEY，跳过通道配置", "dim")
		} else {
			if _, err := applyShim(dir); err != nil {
				emit("垫片写入失败: "+err.Error(), "err")
			} else {
				agEntry, _ := resolvePlatformKeyEntry("antigravity")
				ep := endpointForKeyEntry(agEntry)
				if _, err := writeGatewayConfig(dir, ep, agKey); err != nil {
					emit("通道配置写入失败: "+err.Error(), "err")
				} else {
					emit("使用端点: "+ep, "dim")
				}
				if err := protectAutoUpdate(dir); err != nil {
					emit("自动更新防护写入失败: "+err.Error(), "err")
				}
				restoreLegacyTokenIfBackedUp()
			}
		}
	}
	if (o.Theme || o.AgyFast) && o.InstallNode {
		if err := ensureNode22(); err != nil {
			emit("Node 22 安装失败: "+err.Error()+"，已跳过依赖 Node 的增强项", "err")
			o.Theme = false
			o.AgyFast = false
		}
	}
	if o.Theme {
		runThemeInstall()
	}
	if o.AgyFast {
		runAgyFastInstall(false)
	}
	if o.Addons {
		runAllAddonsInstall()
	}
	if o.Shortcut {
		createShortcut()
	}
	emit("安装流程结束", "ok")
	saveSettings()
}

// ensureAntigravity：有自定义镜像直链时静默安装，否则引导打开官方下载页。
func ensureAntigravity() {
	if resolveDir() != "" {
		emit("已检测到 Antigravity，跳过安装", "ok")
		return
	}
	setMu.Lock()
	u := strings.TrimSpace(cfg.DownloadURL)
	setMu.Unlock()

	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		emit("已打开 Antigravity 官网下载页，安装完成后回来点「重新检测」", "dim")
		openSystemTarget(officialPage)
		return
	}

	if runtime.GOOS == "windows" && strings.HasSuffix(strings.ToLower(u), ".exe") {
		emit("下载安装包（约 170MB）…", "dim")
		tmp := filepath.Join(os.TempDir(), "antigravity-setup.exe")
		if err := downloadFile(u, tmp); err != nil {
			emit("下载失败: "+err.Error(), "err")
			return
		}
		emit("静默安装中（1-2 分钟）…", "dim")
		c := exec.Command(tmp, "/S")
		if err := c.Run(); err != nil {
			emit("安装器返回: "+err.Error(), "err")
		}
		time.Sleep(3 * time.Second)
		if resolveDir() != "" {
			emit("Antigravity 安装完成", "ok")
		} else {
			emit("还没检测到安装结果，稍后点「重新检测」", "err")
		}
		return
	}

	emit("打开下载页："+u, "dim")
	openSystemTarget(u)
	emit("装好后回来点「重新检测」", "ok")
}

const (
	officialPage = "https://antigravity.google/download/"
)

// 从官方 electron-updater 清单里解析当前平台安装包直链
func officialInstaller() (string, string, error) {
	resp, err := (&http.Client{Timeout: 6 * time.Second}).Get(officialManifestURL())
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", "", fmt.Errorf("manifest HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", err
	}
	text := string(b)
	var url, version string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimSpace(strings.TrimPrefix(line, "-"))
		if strings.HasPrefix(line, "url:") && url == "" {
			url = strings.TrimSpace(strings.TrimPrefix(line, "url:"))
		}
		if strings.HasPrefix(line, "version:") && version == "" {
			version = strings.TrimSpace(strings.TrimPrefix(line, "version:"))
		}
	}
	if url == "" {
		return "", "", fmt.Errorf("manifest 里没有 url")
	}
	return url, version, nil
}

func downloadFile(rawURL, dst string) error {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return fmt.Errorf("仅允许 https 下载链接")
	}
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Get(u.String())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func createShortcut() {
	if err := createDesktopShortcutImpl(); err != nil {
		emit("快捷方式创建失败: "+err.Error(), "err")
		return
	}
	emit("桌面快捷方式已创建", "ok")
}

type themeInstallOpts struct {
	Modules  []string
	OnlyI18n bool
}

func apiTheme(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InstallNode bool     `json:"installNode"`
		Modules     []string `json:"modules"`
		OnlyI18n    bool     `json:"onlyI18n"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer emitDone()
		if body.InstallNode {
			if err := ensureNode22(); err != nil {
				emit("Node 22 安装失败: "+err.Error(), "err")
				return
			}
		}
		runThemeInstall(themeInstallOpts{Modules: body.Modules, OnlyI18n: body.OnlyI18n})
	}()
}

func runInstallNode() {
	if err := ensureNode22(); err != nil {
		emit("Node 22 安装失败: "+err.Error(), "err")
	}
}

func apiAgyFast(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InstallNode bool `json:"installNode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer emitDone()
		runAgyFastInstall(body.InstallNode)
	}()
}

func agyFastDir() string {
	if custom := strings.TrimSpace(os.Getenv("AG_PLUGINS_DIR")); custom != "" {
		return filepath.Join(custom, "agy-fast")
	}
	return filepath.Join(homeDir(), ".gemini", "config", "plugins", "agy-fast")
}

func agyFastInstalled() bool {
	d := agyFastDir()
	return exists(filepath.Join(d, "plugin.json")) && exists(filepath.Join(d, "dist", "mcp-server.mjs"))
}

func agyFastVersion() string {
	for _, b := range [][]byte{
		func() []byte {
			raw, _ := os.ReadFile(filepath.Join(agyFastDir(), "plugin.json"))
			return raw
		}(),
		func() []byte {
			raw, _ := agyFastFS.ReadFile("assets/agy-fast/plugin.json")
			return raw
		}(),
	} {
		if len(b) == 0 {
			continue
		}
		var meta struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(b, &meta) == nil && strings.TrimSpace(meta.Version) != "" {
			return strings.TrimSpace(meta.Version)
		}
	}
	return ""
}

func agyFastBundledVersion() string {
	raw, _ := agyFastFS.ReadFile("assets/agy-fast/plugin.json")
	if len(raw) == 0 {
		return ""
	}
	var meta struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &meta) == nil {
		return strings.TrimSpace(meta.Version)
	}
	return ""
}

func marshalJSONPrettyNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func patchAgyFastMCPConfig(b []byte, nodeBin string) ([]byte, error) {
	if strings.TrimSpace(nodeBin) == "" {
		return b, nil
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	if servers, ok := root["mcpServers"].(map[string]any); ok {
		if fast, ok := servers["fast"].(map[string]any); ok {
			fast["command"] = nodeBin
		}
	}
	return marshalJSONPrettyNoEscape(root)
}

func patchAgyFastHooks(b []byte, nodeBin string) ([]byte, error) {
	if strings.TrimSpace(nodeBin) == "" {
		return b, nil
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	if snap, ok := root["agy-fast-snapshot"].(map[string]any); ok {
		if arr, ok := snap["SessionStart"].([]any); ok {
			for _, item := range arr {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				cmd, _ := m["command"].(string)
				if strings.HasPrefix(cmd, "node -e ") {
					m["command"] = fmt.Sprintf(`"%s" -e %s`, nodeBin, strings.TrimPrefix(cmd, "node -e "))
				} else if idx := strings.Index(cmd, " -e "); idx > 0 {
					m["command"] = fmt.Sprintf(`"%s" -e %s`, nodeBin, cmd[idx+4:])
				}
			}
		}
	}
	return marshalJSONPrettyNoEscape(root)
}

func installAgyFastWithNode(nodeBin string) error {
	dir := agyFastDir()
	root := "assets/agy-fast"
	return fs.WalkDir(agyFastFS, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		if rel == "" {
			return os.MkdirAll(dir, 0o755)
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := agyFastFS.ReadFile(p)
		if err != nil {
			return err
		}
		switch rel {
		case "mcp_config.json":
			if patched, perr := patchAgyFastMCPConfig(b, nodeBin); perr == nil {
				b = patched
			}
		case "hooks.json":
			if patched, perr := patchAgyFastHooks(b, nodeBin); perr == nil {
				b = patched
			}
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
}

func runAgyFastInstall(installNode bool) {
	if installNode {
		if err := ensureNode22(); err != nil {
			emit("Node 22 安装失败: "+err.Error(), "err")
			return
		}
	}
	nodeBin, ver, ok := checkNode22()
	if !ok {
		emit(fmt.Sprintf("安装极速省流插件需要 Node.js 22+（当前: %s）", ver), "err")
		return
	}
	if err := installAgyFastWithNode(nodeBin); err != nil {
		emit("极速省流插件安装失败: "+err.Error(), "err")
		return
	}
	emit("极速省流插件（agy-fast）已安装，重启 Antigravity 生效", "ok")
}

func runAgyFastUninstall() {
	dir := agyFastDir()
	if !exists(dir) {
		emit("未检测到极速省流插件目录", "dim")
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		emit("卸载极速省流插件失败: "+err.Error(), "err")
		return
	}
	emit("极速省流插件（agy-fast）已卸载", "ok")
}

func ensureNode22() error {
	if _, ver, ok := checkNode22(); ok {
		emit("已检测到 Node "+ver, "ok")
		return nil
	}
	sources := []string{
		"https://registry.npmmirror.com/-/binary/node/latest-v22.x",
		"https://nodejs.org/dist/latest-v22.x",
	}
	if custom := strings.TrimSpace(os.Getenv("AG_NODE_BASE_URL")); custom != "" {
		sources = []string{custom}
	}
	dest := managedNodePath()
	var lastErr error
	for _, base := range sources {
		emit("正在查询 Node 22 下载清单…", "dim")
		zipURL, fname, sha, err := resolveNode22Zip(base)
		if err != nil {
			lastErr = err
			continue
		}
		emit("正在下载 "+fname+"（约 30MB）…", "dim")
		if err := installNode22FromURL(zipURL, sha, dest); err != nil {
			lastErr = err
			continue
		}
		if _, ver, ok := checkNode22(); ok {
			emit("独立版 Node "+ver+" 已就绪", "ok")
			return nil
		}
		lastErr = fmt.Errorf("已解压但 Node 版本校验未通过")
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("未找到可用的 Node 22 下载源")
	}
	return lastErr
}

func resolveNode22Zip(baseURL string) (string, string, string, error) {
	base := strings.TrimRight(baseURL, "/")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(base + "/SHASUMS256.txt")
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", "", "", fmt.Errorf("SHASUMS256 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return "", "", "", err
	}
	suffix := nodeArchiveSuffix()
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sha := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[1], "./")
		if len(sha) == 64 && strings.HasPrefix(name, "node-v22.") && strings.HasSuffix(name, suffix) {
			return base + "/" + name, name, sha, nil
		}
	}
	return "", "", "", fmt.Errorf("SHASUMS256 中未找到 node-v22.*%s", suffix)
}

func installNode22FromURL(zipURL, expectedSHA256, destExe string) error {
	resp, err := (&http.Client{Timeout: 120 * time.Second}).Get(zipURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("下载失败 HTTP %d", resp.StatusCode)
	}
	tmpZip, err := os.CreateTemp("", "aghub-node22-*"+nodeArchiveSuffix())
	if err != nil {
		return err
	}
	tmpZipPath := tmpZip.Name()
	defer os.Remove(tmpZipPath)

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmpZip, h), resp.Body); err != nil {
		tmpZip.Close()
		return err
	}
	if err := tmpZip.Close(); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, expectedSHA256) {
		return fmt.Errorf("SHA-256 校验失败: got %s want %s", actual, expectedSHA256)
	}

	return extractNode22Archive(tmpZipPath, destExe)
}

func buildThemeInstallArgs(opt themeInstallOpts) []string {
	var extraArgs []string
	if opt.OnlyI18n {
		return []string{"--only-i18n", "--no-auto-fonts"}
	}
	if len(opt.Modules) > 0 {
		cleanMods := make([]string, 0, len(opt.Modules))
		hasFonts := false
		for _, m := range opt.Modules {
			m = strings.TrimSpace(strings.ToLower(m))
			if m == "" {
				continue
			}
			cleanMods = append(cleanMods, m)
			if m == "fonts" || m == "autofonts" {
				hasFonts = true
			}
		}
		if len(cleanMods) > 0 {
			extraArgs = append(extraArgs, "--modules="+strings.Join(cleanMods, ","))
			if !hasFonts {
				extraArgs = append(extraArgs, "--no-auto-fonts")
			}
			return extraArgs
		}
	}
	// 当 Modules 为空且 !OnlyI18n 时不再默认强行注入 i18n（2.43+ 已原生内置简体中文）
	return []string{"--modules=quota,splash,browserSnip", "--no-auto-fonts"}
}

func runThemeInstall(opts ...themeInstallOpts) {
	var opt themeInstallOpts
	if len(opts) > 0 {
		opt = opts[0]
	}
	dir := resolveDir()
	if dir != "" && isRunning("Antigravity") {
		emit("先关闭 Antigravity 再安装补丁…", "dim")
		killAppProcess("Antigravity")
		time.Sleep(2 * time.Second)
	}
	extraArgs := buildThemeInstallArgs(opt)
	if err := themeRun("install", extraArgs...); err != nil {
		emit("安装失败: "+err.Error(), "err")
		return
	}
	setMu.Lock()
	cfg.ThemeDone = true
	setMu.Unlock()
	saveSettings()
	if opt.OnlyI18n {
		emit("纯中文汉化补丁已安装", "ok")
	} else {
		emit("Craft 增强套件已安装（全部设置位于左侧「扩展插件 → Craft 实验室」）", "ok")
	}
}

var (
	hasThemeScheduledTaskFn    = hasThemeScheduledTask
	deleteThemeScheduledTaskFn = deleteThemeScheduledTask
)

// removePathNoFollow 安全删除文件、目录或符号链接/NTFS 联接点，绝不穿透删除链接指向的外部目录。
func removePathNoFollow(dst string) error {
	fi, err := os.Lstat(dst)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return os.Remove(dst)
	}
	return os.RemoveAll(dst)
}

func stopLegacyThemeDaemonPIDFiles(tmpDir string) {
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if !strings.HasPrefix(name, "ag-theme-daemon-") || !strings.HasSuffix(name, ".pid") {
			continue
		}
		pidPath := filepath.Join(tmpDir, name)
		raw, rerr := os.ReadFile(pidPath)
		if rerr == nil {
			lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), "\n")
			if len(lines) > 0 {
				if pid, perr := strconv.Atoi(strings.TrimSpace(lines[0])); perr == nil && pid > 0 {
					// 发送协作 STOP 信号，等待守护进程自行退出并清理 pid 文件（零 LOLBins、防误杀复用 PID）
					_ = os.WriteFile(pidPath, []byte(fmt.Sprintf("%d\nSTOP\n", pid)), 0o600)
					for i := 0; i < 8; i++ {
						time.Sleep(50 * time.Millisecond)
						if !exists(pidPath) {
							break
						}
					}
				}
			}
		}
		_ = os.Remove(pidPath)
	}
}

func cleanLegacyCraftEntriesFromGeminiConfig(cfgPath string) error {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var doc map[string]any
	if err := json.Unmarshal(trimmed, &doc); err != nil || doc == nil {
		return nil
	}
	changed := false
	if plugins, ok := doc["plugins"].(map[string]any); ok {
		for _, k := range []string{"craft-studio-themes", "craft-token-analytics"} {
			if _, existsKey := plugins[k]; existsKey {
				delete(plugins, k)
				changed = true
			}
		}
	}
	if sidecars, ok := doc["sidecars"].(map[string]any); ok {
		for k := range sidecars {
			if k == "craft-token-analytics" || strings.HasPrefix(k, "craft-token-analytics/") {
				delete(sidecars, k)
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	out, err := marshalJSONPrettyNoEscape(doc)
	if err != nil {
		return err
	}
	return atomicWriteFile(cfgPath, out, 0o600)
}

// cleanupLegacyThemePatchFiles 原生 Go 兜底清理旧版 Craft 汉化补丁全部残留（零 LOLBins、不穿透符号链接、不触碰正常插件）。
func cleanupLegacyThemePatchFiles() error {
	home := homeDir()
	agPatchDir := filepath.Join(home, ".gemini", "antigravity", "theme-patch")
	userCfgPath := filepath.Join(agPatchDir, "user", "config.json")

	// 1. 先持久化把 user/config.json 设为 enabled: false（无损保留其他字段）
	if exists(userCfgPath) {
		raw := readFileString(userCfgPath)
		if updated, err := skinJSONCSetField(raw, "enabled", false, "  "); err == nil {
			_ = atomicWriteFile(userCfgPath, []byte(updated), 0o600)
		}
	}

	// 2. 协作停止并清理 %TEMP%/ag-theme-daemon-*.pid
	stopLegacyThemeDaemonPIDFiles(os.TempDir())

	// 3. 清理计划任务与 Windows Startup VBS
	deleteThemeScheduledTaskFn()
	if ad := strings.TrimSpace(appData()); ad != "" {
		vbs := filepath.Join(ad, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "AntigravityThemeDaemon.vbs")
		_ = removePathNoFollow(vbs)
	}

	// 4. 安全清理旧版 Craft 补丁文件、脚本与遗留插件目录（绝不触碰 agy-fast / gemini-chan-theme / ohlao-craft-themes 等正常插件）
	pluginsRoot := pluginsRootDir()
	targets := []string{
		filepath.Join(agPatchDir, "core"),
		filepath.Join(agPatchDir, "core.prev"),
		filepath.Join(agPatchDir, ".cache"),
		filepath.Join(agPatchDir, "plugins"),
		filepath.Join(agPatchDir, "install.mjs"),
		filepath.Join(agPatchDir, "AntigravityThemeDaemon.vbs"),
		filepath.Join(home, ".gemini", "antigravity", "scripts", "antigravity-font-daemon.mjs"),
		filepath.Join(home, ".antigravity-theme"),
		filepath.Join(pluginsRoot, "craft-studio-themes"),
		filepath.Join(pluginsRoot, "craft-token-analytics"),
	}
	var lockedPaths []string
	for _, p := range targets {
		if err := removePathNoFollow(p); err != nil {
			lockedPaths = append(lockedPaths, fmt.Sprintf("%s (%v)", p, err))
		}
	}

	// 5. 无损清理 ~/.gemini/config/config.json 中的旧版 craft-studio-themes / craft-token-analytics 记录
	geminiCfgPath := filepath.Join(filepath.Dir(pluginsRoot), "config.json")
	if err := cleanLegacyCraftEntriesFromGeminiConfig(geminiCfgPath); err != nil {
		lockedPaths = append(lockedPaths, fmt.Sprintf("%s (%v)", geminiCfgPath, err))
	}

	if len(lockedPaths) > 0 {
		return fmt.Errorf("部分旧版补丁文件仍被占用，请关闭相关后台进程后重试: %s", strings.Join(lockedPaths, "; "))
	}
	return nil
}

func runThemeUninstall() {
	// 无侵入 CDP 卸载无需强杀运行中的 Antigravity
	if _, _, nodeOk := checkNode22(); nodeOk {
		if err := themeRun("uninstall"); err != nil {
			emit("实时样式卸载提示: "+err.Error()+"（继续执行本地残留兜底清理…）", "dim")
		}
	}
	cleanupErr := cleanupLegacyThemePatchFiles()
	setMu.Lock()
	cfg.ThemeDone = false
	setMu.Unlock()
	saveSettings()

	if cleanupErr != nil {
		emit(cleanupErr.Error(), "err")
	}
	if themeInstalled() {
		var leftovers []string
		if hasThemeScheduledTaskFn() {
			leftovers = append(leftovers, "计划任务 AntigravityThemeDaemon")
		}
		for _, p := range []string{
			filepath.Join(homeDir(), ".gemini", "antigravity", "theme-patch", "core", "manifest.json"),
			filepath.Join(homeDir(), ".antigravity-theme"),
		} {
			if exists(p) {
				leftovers = append(leftovers, p)
			}
		}
		emit("旧版补丁仍有残余未能删除（可能被后台进程占用）: "+strings.Join(leftovers, "、"), "err")
		return
	}
	emit("已彻底卸载旧版 Craft 汉化补丁，Antigravity 已恢复官方原生外观", "ok")
}

func themeBundledVersion() string {
	raw, _ := themeFS.ReadFile("assets/theme/core/manifest.json")
	if len(raw) == 0 {
		return ""
	}
	var meta struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &meta) == nil {
		return strings.TrimSpace(meta.Version)
	}
	return ""
}

func themeInstalledVersion() string {
	candidates := []string{
		filepath.Join(homeDir(), ".gemini", "antigravity", "theme-patch", "core", "manifest.json"),
		filepath.Join(homeDir(), ".antigravity-theme", "core", "manifest.json"),
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var meta struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &meta) == nil && strings.TrimSpace(meta.Version) != "" {
			return strings.TrimSpace(meta.Version)
		}
	}
	return ""
}

// ensureTheme 把内嵌的皮肤包释放到 %APPDATA%\<appName>\theme，并在助手或补丁升级时自动刷新缓存。
func ensureTheme() string {
	bundledVer := themeBundledVersion()
	if bundledVer == "" {
		bundledVer = "ok"
	}
	cacheKey := bundledVer + "-app-" + version
	dir := filepath.Join(appData(), appName, "theme")
	marker := filepath.Join(dir, ".ok")
	if rawVer, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(rawVer)) == cacheKey && exists(filepath.Join(dir, "install.mjs")) {
		return dir
	}
	os.RemoveAll(dir)
	root := "assets/theme"
	err := fs.WalkDir(themeFS, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, root)
		rel = strings.TrimPrefix(rel, "/")
		dst := filepath.Join(dir, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := themeFS.ReadFile(p)
		if err != nil {
			return err
		}
		os.MkdirAll(filepath.Dir(dst), 0o755)
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		emit("释放皮肤包失败: "+err.Error(), "err")
		return ""
	}
	os.WriteFile(marker, []byte(cacheKey), 0o644)
	return dir
}

func checkNode22() (string, string, bool) {
	node := findNode()
	if node == "" {
		return "", "未安装", false
	}
	out, err := hiddenCmd(node, "-v").Output()
	if err != nil {
		return node, "未知", false
	}
	ver := strings.TrimSpace(string(out))
	majorStr := strings.TrimPrefix(ver, "v")
	if i := strings.IndexByte(majorStr, '.'); i >= 0 {
		majorStr = majorStr[:i]
	}
	major, err := strconv.Atoi(majorStr)
	if err != nil {
		return node, ver, false
	}
	return node, ver, major >= 22
}

func themeRun(cmd string, extraArgs ...string) error {
	themeDir := ensureTheme()
	script := filepath.Join(themeDir, "install.mjs")
	if !exists(script) {
		return fmt.Errorf("包里没有 theme/")
	}
	node, ver, ok := checkNode22()
	if !ok {
		return fmt.Errorf("需要 Node.js 22+（当前: %s），皮肤汉化为可选项，不影响通道正常使用", ver)
	}
	if cmd == "install" && defaultWorkshopIndexURL != "" {
		hasWorkshopArg := false
		for _, a := range extraArgs {
			if strings.HasPrefix(a, "--workshop-url") {
				hasWorkshopArg = true
				break
			}
		}
		if !hasWorkshopArg {
			extraArgs = append(extraArgs, "--workshop-url="+defaultWorkshopIndexURL)
		}
	}
	if cmd == "install" && defaultThemeUpdateURL != "" {
		hasUpdateArg := false
		for _, a := range extraArgs {
			if strings.HasPrefix(a, "--update-url") {
				hasUpdateArg = true
				break
			}
		}
		if !hasUpdateArg {
			extraArgs = append(extraArgs, "--update-url="+defaultThemeUpdateURL)
		}
	}
	emit("执行 install.mjs "+strings.TrimSpace(cmd+" "+strings.Join(extraArgs, " "))+" …", "dim")
	cmdArgs := append([]string{script, cmd}, extraArgs...)
	c := hiddenCmd(node, cmdArgs...)
	c.Dir = themeDir
	stdout, _ := c.StdoutPipe()
	c.Stderr = c.Stdout
	if err := c.Start(); err != nil {
		return err
	}
	buf := make([]byte, 4096)
	for {
		n, err := stdout.Read(buf)
		if n > 0 {
			for _, ln := range strings.Split(string(buf[:n]), "\n") {
				if ln = strings.TrimSpace(ln); ln != "" {
					emit("  "+ln, "dim")
				}
			}
		}
		if err != nil {
			break
		}
	}
	return c.Wait()
}

func parseAGSemver(ver string) (major, minor int, ok bool) {
	s := strings.TrimSpace(ver)
	if s == "" {
		return 0, 0, false
	}
	if strings.HasPrefix(s, "v") || strings.HasPrefix(s, "V") {
		s = strings.TrimSpace(s[1:])
	}
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 4 {
		return 0, 0, false
	}
	for _, p := range parts {
		if p == "" || len(p) > 5 {
			return 0, 0, false
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return 0, 0, false
			}
		}
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || maj < 0 || min < 0 {
		return 0, 0, false
	}
	return maj, min, true
}

// agSupportsNativeChinese 判断 Antigravity 版本是否已官方原生内置简体中文（>= 2.43.0）。
func agSupportsNativeChinese(ver string) bool {
	maj, min, ok := parseAGSemver(ver)
	if !ok {
		return false
	}
	return maj > 2 || (maj == 2 && min >= 43)
}

func readJSONVersionField(raw []byte) string {
	var pkg struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &pkg) != nil {
		return ""
	}
	v := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(pkg.Version, "v"), "V"))
	if _, _, ok := parseAGSemver(v); !ok {
		return ""
	}
	return v
}

func readVersionFromASAR(asarPath string) string {
	f, err := os.Open(asarPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	root, payloadStart, payloadLen, err := skinReadASARHeader(f)
	if err != nil {
		return ""
	}
	filesMap, _ := root["files"].(map[string]any)
	entry, _ := filesMap["package.json"].(map[string]any)
	if entry == nil {
		return ""
	}
	var off int64
	switch v := entry["offset"].(type) {
	case string:
		off, err = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	case float64:
		off = int64(v)
	default:
		return ""
	}
	if err != nil || off < 0 {
		return ""
	}
	sizeF, _ := entry["size"].(float64)
	sz := int64(sizeF)
	if sz <= 0 || sz > 256*1024 || off+sz > payloadLen {
		return ""
	}
	buf := make([]byte, sz)
	if _, err := f.ReadAt(buf, payloadStart+off); err != nil {
		return ""
	}
	return readJSONVersionField(buf)
}

func readVersionFromInfoPlist(plistPath string) string {
	raw, err := os.ReadFile(plistPath)
	if err != nil || len(raw) == 0 {
		return ""
	}
	s := string(raw)
	kIdx := strings.Index(s, "<key>CFBundleShortVersionString</key>")
	if kIdx < 0 {
		return ""
	}
	rest := s[kIdx+len("<key>CFBundleShortVersionString</key>"):]
	sStart := strings.Index(rest, "<string>")
	if sStart < 0 {
		return ""
	}
	rest = rest[sStart+len("<string>"):]
	sEnd := strings.Index(rest, "</string>")
	if sEnd < 0 {
		return ""
	}
	v := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(rest[:sEnd], "v"), "V"))
	if _, _, ok := parseAGSemver(v); !ok {
		return ""
	}
	return v
}

func agVersion(dir string) string {
	if dir == "" {
		return ""
	}
	resDir := antigravityResourcesDir(dir)
	if v := readVersionFromASAR(filepath.Join(resDir, "app.asar")); v != "" {
		return v
	}
	for _, pkgPath := range []string{
		filepath.Join(resDir, "app", "package.json"),
		filepath.Join(dir, "package.json"),
	} {
		if raw, err := os.ReadFile(pkgPath); err == nil {
			if v := readJSONVersionField(raw); v != "" {
				return v
			}
		}
	}
	if v := readVersionFromInfoPlist(filepath.Join(filepath.Dir(resDir), "Info.plist")); v != "" {
		return v
	}
	return ""
}

func agBuildFingerprint(dir string) string {
	if dir == "" {
		return ""
	}
	if v := agVersion(dir); v != "" {
		return v
	}
	st, err := os.Stat(filepath.Join(antigravityResourcesDir(dir), "app.asar"))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d.%d", st.Size(), st.ModTime().Unix())
}

func themeInstalled() bool {
	if hasThemeScheduledTaskFn() {
		return true
	}
	return exists(filepath.Join(homeDir(), ".gemini", "antigravity", "theme-patch", "core", "manifest.json")) ||
		exists(filepath.Join(homeDir(), ".antigravity-theme"))
}

// disableGatewayForOfficial 无损切回官方模式：还原 LS、移除 ag-gateway.txt 与更新锁，保留全部 KEY、皮肤与 agy-fast。
func disableGatewayForOfficial(dir string) (bool, error) {
	bin, ls, orig := antigravityLSPaths(dir)
	cfgFile := filepath.Join(bin, "ag-gateway.txt")
	changed := false

	if exists(orig) {
		if isRunning("Antigravity") && os.Getenv("AG_NO_KILL") == "" && !isRunningUnderGoTest() {
			emit("关闭 Antigravity 以还原官方文件…", "dim")
			killAppProcess("Antigravity")
			time.Sleep(2 * time.Second)
		}
		if err := copyFile(orig, ls); err != nil {
			return changed, err
		}
		_ = os.Chmod(ls, 0o755)
		_ = os.Remove(orig)
		_ = resignAppIfNeeded(dir)
		changed = true
	}
	if exists(cfgFile) {
		if err := os.Remove(cfgFile); err != nil {
			return changed, err
		}
		changed = true
	}
	if exists(filepath.Join(antigravityResourcesDir(dir), "app-update.yml.google")) {
		restoreAutoUpdate(dir)
		changed = true
	}
	restoreLegacyTokenIfBackedUp()
	return changed, nil
}

// runReset：还原官方 LS / 配置 / KEY 及已接入平台配置。
func runReset() {
	dir := resolveDir()
	if dir != "" {
		bin, ls, orig := antigravityLSPaths(dir)
		if isRunning("Antigravity") {
			emit("关闭 Antigravity…", "dim")
			killAppProcess("Antigravity")
			time.Sleep(2 * time.Second)
		}
		if exists(orig) {
			if err := copyFile(orig, ls); err != nil {
				emit("还原 language_server 失败: "+err.Error(), "err")
			} else {
				_ = os.Chmod(ls, 0o755)
				os.Remove(orig)
				_ = resignAppIfNeeded(dir)
				emit("已还原官方 language_server", "ok")
			}
		}
		os.Remove(filepath.Join(bin, "ag-gateway.txt"))
		emit("已删除端点配置", "ok")
		restoreAutoUpdate(dir)
		emit("已还原自动更新配置", "ok")
	}
	if restoreLegacyTokenIfBackedUp() {
		emit("已还原原 Google token", "ok")
	} else {
		tp := legacyTokenPath()
		if exists(tp) && strings.Contains(readFileString(tp), "ag-gateway.local") {
			os.Remove(tp)
			emit("已清理旧版伪造 token", "ok")
		}
	}
	restoreAllPlatformsOnReset()
	setMu.Lock()
	cfg.Keys = nil
	cfg.CurrentID = ""
	cfg.Key = ""
	cfg.ThemeDone = false
	cfg.Mode = "gateway"
	setMu.Unlock()
	saveSettings()
	emit("已清空保存的 KEY", "ok")
	emit("清理完成，已恢复官方状态", "ok")
}

func launchApp(dir string, restart bool) {
	if restart && isRunning("Antigravity") && os.Getenv("AG_NO_KILL") == "" {
		emit("配置有更新，重启 Antigravity 生效…", "dim")
		killAppProcess("Antigravity")
		time.Sleep(2500 * time.Millisecond)
	}
	if isRunning("Antigravity") && os.Getenv("AG_NO_KILL") == "" && !isRunningUnderGoTest() {
		emit("Antigravity 已在运行", "ok")
		return
	}
	emit("启动 Antigravity…", "ok")
	if err := launchAntigravityApp(dir); err != nil {
		emit("启动失败: "+err.Error(), "err")
		return
	}
	emit("已打开", "ok")
}

// ---------- 配置写入 ----------

func applyShim(dir string) (bool, error) {
	bin, ls, orig := antigravityLSPaths(dir)
	os.MkdirAll(bin, 0o755)
	if !exists(orig) {
		emit("备份官方 language_server…", "dim")
		if err := copyFile(ls, orig); err != nil {
			return false, err
		}
		_ = os.Chmod(orig, 0o755)
	}
	if len(shimBytes()) == 0 {
		return false, fmt.Errorf("垫片解压失败（当前平台未内嵌垫片）")
	}
	if fileSize(ls) == int64(len(shimBytes())) {
		emit("垫片已就位", "ok")
		return false, nil
	}
	if isRunning("Antigravity") && os.Getenv("AG_NO_KILL") == "" && !isRunningUnderGoTest() {
		emit("Antigravity 在运行，先关闭…", "dim")
		killAppProcess("Antigravity")
		time.Sleep(2500 * time.Millisecond)
	}
	if err := writeBytes(ls, shimBytes()); err != nil {
		return false, err
	}
	_ = os.Chmod(ls, 0o755)
	if err := resignAppIfNeeded(dir); err != nil {
		emit("应用签名提示: "+err.Error(), "dim")
	}
	emit("垫片已就位", "ok")
	return true, nil
}

// writeGatewayConfig 加密写入官方 Enterprise Gateway 环境变量配置（无明文 KEY 落盘）。
func writeGatewayConfig(dir, ep, key string) (bool, error) {
	ep = strings.TrimRight(strings.TrimSpace(ep), "/")
	key = strings.TrimSpace(key)
	if ep == "" {
		return false, fmt.Errorf("endpoint 为空")
	}
	if key == "" {
		return false, fmt.Errorf("KEY 为空")
	}
	gwURL := ep
	if !strings.HasSuffix(strings.ToLower(gwURL), "/v1") {
		gwURL += "/v1"
	}
	envMap := map[string]string{
		"AGY_LLM_GATEWAY_URL":           gwURL,
		"AGY_LLM_GATEWAY_API_KEY":       key,
		"AGY_LLM_GATEWAY_WIRE_PROTOCOL": "openai",
	}
	bin, _, _ := antigravityLSPaths(dir)
	cfgPath := filepath.Join(bin, "ag-gateway.txt")
	if cur, err := os.ReadFile(cfgPath); err == nil {
		cur = bytes.TrimPrefix(cur, []byte{0xEF, 0xBB, 0xBF})
		var existing struct {
			DisableTelemetry bool   `json:"disableTelemetry"`
			EnvEnc           string `json:"envEnc"`
		}
		if json.Unmarshal(cur, &existing) == nil && existing.DisableTelemetry && existing.EnvEnc != "" {
			if plain, uerr := unprotect(existing.EnvEnc); uerr == nil {
				var oldEnv map[string]string
				if json.Unmarshal(plain, &oldEnv) == nil && reflect.DeepEqual(oldEnv, envMap) {
					emit("通道配置已是最新", "ok")
					return false, nil
				}
			}
		}
	}
	rawEnv, err := json.Marshal(envMap)
	if err != nil {
		return false, err
	}
	enc, err := protect(rawEnv)
	if err != nil {
		return false, fmt.Errorf("DPAPI 加密配置失败: %w", err)
	}
	payload := map[string]any{
		"disableTelemetry": true,
		"envEnc":           enc,
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return false, err
	}
	if err := atomicWriteFile(cfgPath, b, 0o600); err != nil {
		return false, err
	}
	emit("通道与加密 KEY 已写入", "ok")
	return true, nil
}

// protectAutoUpdate 备份并接管 app-update.yml，防止官方自动更新覆盖垫片。
func protectAutoUpdate(dir string) error {
	resDir := antigravityResourcesDir(dir)
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		return err
	}
	upd := filepath.Join(resDir, "app-update.yml")
	bak := upd + ".google"
	if exists(upd) && !exists(bak) {
		if err := copyFile(upd, bak); err != nil {
			return err
		}
	}
	setMu.Lock()
	feed := strings.TrimSpace(cfg.FeedURL)
	setMu.Unlock()
	if !strings.HasPrefix(feed, "http://") && !strings.HasPrefix(feed, "https://") {
		feed = "http://127.0.0.1:1/disabled-by-aghub/"
	}
	content := fmt.Sprintf("provider: generic\nurl: %s\nupdaterCacheDirName: antigravity-updater\n", feed)
	if err := writeBytes(upd, []byte(content)); err != nil {
		return err
	}
	emit("已锁定自动更新通道", "ok")
	return nil
}

// restoreAutoUpdate 还原被接管的 app-update.yml。
func restoreAutoUpdate(dir string) {
	upd := filepath.Join(antigravityResourcesDir(dir), "app-update.yml")
	bak := upd + ".google"
	if exists(bak) {
		if err := copyFile(bak, upd); err == nil {
			os.Remove(bak)
		}
	}
}

func legacyTokenPath() string {
	if p := os.Getenv("AG_TOKEN_FILE"); p != "" {
		return p
	}
	return filepath.Join(homeDir(), ".gemini", "jetski-standalone-oauth-token")
}

// restoreLegacyTokenIfBackedUp 还原旧版助手备份的 Google OAuth token，避免干扰新直连模式。
func restoreLegacyTokenIfBackedUp() bool {
	p := legacyTokenPath()
	bak := p + ".bak-ag"
	if !exists(bak) {
		return false
	}
	if err := copyFile(bak, p); err == nil {
		os.Remove(bak)
		return true
	}
	return false
}

// ---------- 定位安装 ----------

func resolveDir() string {
	setMu.Lock()
	pinned := cfg.InstallDir
	setMu.Unlock()
	if pinned == "" {
		if envDir, hasEnv := os.LookupEnv("AG_INSTALL_DIR"); hasEnv {
			if envDir != "" && isInstallDir(envDir) {
				return envDir
			}
			if isRunningUnderGoTest() {
				return ""
			}
		}
	}
	if pinned != "" && isInstallDir(pinned) {
		return pinned
	}
	return detectAntigravityInstallDir()
}

// ---------- 杂项 ----------

func cloneStringMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneSettingsLocked() settings {
	c := cfg
	if cfg.Keys != nil {
		c.Keys = append([]keyEntry{}, cfg.Keys...)
	}
	if cfg.Endpoints != nil {
		c.Endpoints = append([]string{}, cfg.Endpoints...)
	}
	if cfg.RegisterURLs != nil {
		c.RegisterURLs = append([]string{}, cfg.RegisterURLs...)
	}
	if cfg.CustomSites != nil {
		c.CustomSites = append([]string{}, cfg.CustomSites...)
	}
	if cfg.PlatformOrder != nil {
		c.PlatformOrder = append([]string{}, cfg.PlatformOrder...)
	}
	c.PlatformKeys = cloneStringMap(cfg.PlatformKeys)
	c.PlatformModes = cloneStringMap(cfg.PlatformModes)
	c.PlatformProtos = cloneStringMap(cfg.PlatformProtos)
	c.PlatformModels = cloneStringMap(cfg.PlatformModels)
	c.ClaudeSlots = cloneStringMap(cfg.ClaudeSlots)
	c.ActiveOfficialAccounts = cloneStringMap(cfg.ActiveOfficialAccounts)
	return c
}

func loadSettings() {
	setMu.Lock()
	defer setMu.Unlock()
	cfg = settings{}
	if b, err := os.ReadFile(filepath.Join(appData(), appName, "settings.json")); err == nil {
		json.Unmarshal(b, &cfg)
		var wrap struct {
			KeysEnc string     `json:"keysEnc"`
			Keys    []keyEntry `json:"keys"`
		}
		if json.Unmarshal(b, &wrap) == nil {
			if wrap.KeysEnc != "" {
				if plain, err := unprotect(wrap.KeysEnc); err == nil {
					json.Unmarshal(plain, &cfg.Keys)
				}
			} else if len(wrap.Keys) > 0 {
				cfg.Keys = wrap.Keys
			}
		}
	}
	var hasExternalEndpoints, hasExternalRegisters bool
	if b, err := os.ReadFile(filepath.Join(exeDir(), "agconfig.json")); err == nil {
		var ext struct {
			Endpoints    []string `json:"endpoints"`
			RegisterURLs []string `json:"registerUrls"`
		}
		if json.Unmarshal(b, &ext) == nil {
			hasExternalEndpoints = len(ext.Endpoints) > 0
			hasExternalRegisters = len(ext.RegisterURLs) > 0
		}
		applyConfigDefaultsWithOfficialMerge(&cfg, b, false, false)
	}
	applyConfigDefaultsWithOfficialMerge(&cfg, defaultConfigJSON, !hasExternalEndpoints, !hasExternalRegisters)
	if cfg.Endpoint == "" {
		cfg.Endpoint = defaultEndpoint
	}
	cfg.Endpoint = normalizeGatewayURL(cfg.Endpoint)
	cfg.BestEndpoint = normalizeGatewayURL(cfg.BestEndpoint)
	cfg.PinnedEndpoint = normalizeGatewayURL(cfg.PinnedEndpoint)
	for i, ep := range cfg.Endpoints {
		cfg.Endpoints[i] = normalizeGatewayURL(ep)
	}
	if cfg.Key != "" && len(cfg.Keys) == 0 {
		cfg.Keys = []keyEntry{{ID: "k1", Key: cfg.Key}}
		cfg.CurrentID = "k1"
		cfg.Key = ""
	}
	if cfg.CurrentID == "" && len(cfg.Keys) > 0 {
		cfg.CurrentID = cfg.Keys[0].ID
	}
	if cfg.RegisterURL == "" {
		cfg.RegisterURL = defaultRegisterURL
	}
}

func isOfficialOhlaoNodeURL(rawURL string) bool {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host == "ohlaoai.com" || strings.HasSuffix(host, ".ohlaoai.com")
}

func isLoopbackNodeURL(rawURL string) bool {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func isAllLoopbackURLs(list []string) bool {
	if len(list) == 0 {
		return false
	}
	for _, u := range list {
		if !isLoopbackNodeURL(u) {
			return false
		}
	}
	return true
}

// stripRetiredEndpoints 清洗老版本 settings.json 中已下线的历史节点：
// 仅保留当前官方内置 ohlaoai.com 节点、用户在 CustomSites 中登记的自定义站点以及纯本地回环测试地址，
// 丢弃所有既非官方又未在 CustomSites 登记的历史旧节点，并清理失效的 Endpoint/PinnedEndpoint/BestEndpoint。
func stripRetiredEndpoints(dst *settings) {
	if dst == nil {
		return
	}
	if isAllLoopbackURLs(dst.Endpoints) && (len(dst.RegisterURLs) == 0 || isAllLoopbackURLs(dst.RegisterURLs)) {
		return
	}
	customSet := map[string]bool{}
	cleanCustom := make([]string, 0, len(dst.CustomSites))
	for _, raw := range customSitesCopyFromSettings(*dst) {
		if isOfficialOhlaoNodeURL(raw) {
			continue
		}
		k := strings.ToLower(strings.TrimRight(raw, "/"))
		if !customSet[k] {
			customSet[k] = true
			cleanCustom = append(cleanCustom, raw)
		}
	}
	dst.CustomSites = cleanCustom

	isAllowed := func(rawURL string) bool {
		if isOfficialOhlaoNodeURL(rawURL) || isLoopbackNodeURL(rawURL) {
			return true
		}
		k := strings.ToLower(strings.TrimRight(normalizeGatewayURL(rawURL), "/"))
		return k != "" && customSet[k]
	}

	if len(dst.Endpoints) > 0 {
		kept := make([]string, 0, len(dst.Endpoints))
		for _, ep := range dst.Endpoints {
			if isAllowed(ep) {
				kept = append(kept, ep)
			}
		}
		dst.Endpoints = kept
	}
	if len(dst.RegisterURLs) > 0 {
		kept := make([]string, 0, len(dst.RegisterURLs))
		for _, reg := range dst.RegisterURLs {
			if isAllowed(reg) {
				kept = append(kept, reg)
			}
		}
		dst.RegisterURLs = kept
	}
	if dst.Endpoint != "" && !isAllowed(dst.Endpoint) {
		dst.Endpoint = ""
	}
	if dst.RegisterURL != "" && !isAllowed(dst.RegisterURL) {
		dst.RegisterURL = ""
	}
	if dst.BestEndpoint != "" && !isAllowed(dst.BestEndpoint) {
		dst.BestEndpoint = ""
	}
	if dst.BestRegister != "" && !isAllowed(dst.BestRegister) {
		dst.BestRegister = ""
	}
	if dst.PinnedEndpoint != "" && !isAllowed(dst.PinnedEndpoint) {
		dst.PinnedEndpoint = ""
	}
	if dst.PinnedRegister != "" && !isAllowed(dst.PinnedRegister) {
		dst.PinnedRegister = ""
	}
}

func normalizeRegisterCompareKey(u string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(u)), "/")
}

// applyConfigDefaults 用外置或内嵌的默认配置补齐缺失字段，自动清理历史下线节点并保证官方 ohlaoai.com 节点完整存在。
func applyConfigDefaults(raw []byte) {
	applyConfigDefaultsWithOfficialMerge(&cfg, raw, true, true)
}

func applyConfigDefaultsWithOfficialMerge(dst *settings, raw []byte, mergeOfficialEndpoints, mergeOfficialRegisters bool) {
	if len(raw) == 0 || dst == nil {
		return
	}
	var d struct {
		Endpoint     string   `json:"endpoint"`
		RegisterURL  string   `json:"registerUrl"`
		Endpoints    []string `json:"endpoints"`
		RegisterURLs []string `json:"registerUrls"`
		DownloadURL  string   `json:"downloadUrl"`
		FeedURL      string   `json:"feedUrl"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return
	}
	pureLoopback := isAllLoopbackURLs(dst.Endpoints) && (len(dst.RegisterURLs) == 0 || isAllLoopbackURLs(dst.RegisterURLs))
	if (mergeOfficialEndpoints || mergeOfficialRegisters) && !pureLoopback {
		stripRetiredEndpoints(dst)
	}
	if len(dst.Endpoints) == 0 && len(d.Endpoints) > 0 {
		dst.Endpoints = append([]string(nil), d.Endpoints...)
	} else if mergeOfficialEndpoints && !pureLoopback && len(d.Endpoints) > 0 {
		seen := make(map[string]bool, len(dst.Endpoints)+len(d.Endpoints))
		for _, existing := range dst.Endpoints {
			if k := strings.ToLower(normalizeGatewayURL(existing)); k != "" {
				seen[k] = true
			}
		}
		for _, defEP := range d.Endpoints {
			norm := normalizeGatewayURL(defEP)
			k := strings.ToLower(norm)
			if k != "" && !seen[k] {
				seen[k] = true
				dst.Endpoints = append(dst.Endpoints, norm)
			}
		}
	}
	if len(dst.RegisterURLs) == 0 && len(d.RegisterURLs) > 0 {
		dst.RegisterURLs = append([]string(nil), d.RegisterURLs...)
	} else if mergeOfficialRegisters && !pureLoopback && len(d.RegisterURLs) > 0 {
		seen := make(map[string]bool, len(dst.RegisterURLs)+len(d.RegisterURLs))
		for _, existing := range dst.RegisterURLs {
			if k := normalizeRegisterCompareKey(existing); k != "" {
				seen[k] = true
			}
		}
		for _, defReg := range d.RegisterURLs {
			trimmed := strings.TrimSpace(defReg)
			k := normalizeRegisterCompareKey(trimmed)
			if k != "" && !seen[k] {
				seen[k] = true
				dst.RegisterURLs = append(dst.RegisterURLs, trimmed)
			}
		}
	}
	if dst.Endpoint == "" && d.Endpoint != "" {
		dst.Endpoint = d.Endpoint
	}
	if dst.RegisterURL == "" && d.RegisterURL != "" {
		dst.RegisterURL = d.RegisterURL
	}
	if dst.DownloadURL == "" && d.DownloadURL != "" {
		dst.DownloadURL = d.DownloadURL
	}
	if dst.FeedURL == "" && d.FeedURL != "" {
		dst.FeedURL = d.FeedURL
	}
}

// normalizeGatewayURL 剥离旧版配置残留的 /ag 或尾部 /v1，返回干净的中转站基地址。
func normalizeGatewayURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	parsed, err := neturl.Parse(u)
	if err != nil || parsed.Host == "" {
		return strings.TrimRight(u, "/")
	}
	p := strings.TrimRight(parsed.Path, "/")
	if strings.EqualFold(p, "/ag") || strings.EqualFold(p, "/v1") {
		parsed.Path = ""
	} else {
		parsed.Path = p
	}
	return strings.TrimRight(parsed.String(), "/")
}

func saveSettings() {
	setMu.Lock()
	c := cloneSettingsLocked()
	setMu.Unlock()
	// keys 单独用 DPAPI 加密后存放，配置文件里绝不降级写入明文 KEY
	var m map[string]any
	rawKeys, _ := json.Marshal(c.Keys)
	plain, _ := json.Marshal(settings{
		Endpoint: c.Endpoint, RegisterURL: c.RegisterURL,
		InstallDir: c.InstallDir, Dashboard: c.Dashboard, ThemeDone: c.ThemeDone,
		DownloadURL: c.DownloadURL, FeedURL: c.FeedURL, LastAGVer: c.LastAGVer,
		Endpoints: c.Endpoints, RegisterURLs: c.RegisterURLs, CustomSites: c.CustomSites,
		PinnedEndpoint: c.PinnedEndpoint, PinnedRegister: c.PinnedRegister,
		BestEndpoint: c.BestEndpoint, BestRegister: c.BestRegister,
		Mode:           c.Mode,
		PlatformKeys:   c.PlatformKeys,
		PlatformModes:  c.PlatformModes,
		PlatformProtos: c.PlatformProtos,
		PlatformModels:         c.PlatformModels,
		ClaudeSlots:            c.ClaudeSlots,
		ActivePlatform:         c.ActivePlatform,
		ActiveOfficialAccounts: c.ActiveOfficialAccounts,
	})
	json.Unmarshal(plain, &m)
	enc, err := protect(rawKeys)
	if err != nil {
		emit("DPAPI 加密配置失败，已拒绝写入明文 KEY: "+err.Error(), "err")
		return
	}
	m["keysEnc"] = enc
	m["currentId"] = c.CurrentID
	b, _ := json.MarshalIndent(m, "", "  ")
	_ = atomicWriteFile(filepath.Join(appData(), appName, "settings.json"), b, 0o600)
}

func currentKey() string {
	setMu.Lock()
	defer setMu.Unlock()
	for _, k := range cfg.Keys {
		if k.ID == cfg.CurrentID {
			return k.Key
		}
	}
	if len(cfg.Keys) > 0 {
		return cfg.Keys[0].Key
	}
	return cfg.Key
}

type nodeResult struct {
	URL string `json:"url"`
	MS  int64  `json:"ms"`
	OK  bool   `json:"ok"`
	Code int   `json:"code"`
}

func activeEndpoint() string {
	setMu.Lock()
	defer setMu.Unlock()
	if cfg.PinnedEndpoint != "" {
		return cfg.PinnedEndpoint
	}
	if cfg.BestEndpoint != "" {
		return cfg.BestEndpoint
	}
	if len(cfg.Endpoints) > 0 {
		return cfg.Endpoints[0]
	}
	return cfg.Endpoint
}

func activeRegister() string {
	setMu.Lock()
	defer setMu.Unlock()
	if cfg.PinnedRegister != "" {
		return cfg.PinnedRegister
	}
	if cfg.BestRegister != "" {
		return cfg.BestRegister
	}
	if len(cfg.RegisterURLs) > 0 {
		return cfg.RegisterURLs[0]
	}
	if cfg.RegisterURL != "" {
		return cfg.RegisterURL
	}
	return defaultRegisterURL
}

// probeAll 对通用站点执行可达性探测。
func probeAll(urls []string) []nodeResult {
	return probeNodes(urls, false)
}

// probeNodes 并发探测节点延迟；网关模式校验 /v1/models 返回 JSON（200 或 401 API_KEY_REQUIRED）。
func probeNodes(urls []string, isGateway bool) []nodeResult {
	out := make([]nodeResult, len(urls))
	var wg sync.WaitGroup
	for i, u := range urls {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			cli := &http.Client{Timeout: 2500 * time.Millisecond}
			best := int64(1 << 62)
			ok := false
			code := 0
			target := strings.TrimRight(u, "/") + "/"
			if isGateway {
				target = strings.TrimRight(u, "/") + "/v1/models"
			}
			for attempt := 0; attempt < 2; attempt++ {
				start := time.Now()
				resp, err := cli.Get(target)
				ms := time.Since(start).Milliseconds()
				if err != nil {
					continue
				}
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
				resp.Body.Close()
				code = resp.StatusCode
				pass := code >= 200 && code < 400
				if isGateway {
					trimmed := strings.TrimSpace(string(body))
					pass = (code == 200 || code == 401) && (strings.HasPrefix(trimmed, "{") || strings.Contains(trimmed, "API_KEY_REQUIRED") || strings.Contains(trimmed, `"data"`))
				}
				if pass {
					ok = true
					if ms < best {
						best = ms
					}
				}
			}
			if !ok {
				best = 0
			}
			out[i] = nodeResult{URL: u, MS: best, OK: ok, Code: code}
		}(i, u)
	}
	wg.Wait()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].OK != out[j].OK {
			return out[i].OK
		}
		return out[i].MS < out[j].MS
	})
	return out
}

func refreshNodes() {
	lastProbeMu.Lock()
	if time.Since(lastProbeAt) < 10*time.Minute && lastProbeAt.Unix() > 0 {
		lastProbeMu.Unlock()
		return
	}
	lastProbeAt = time.Now()
	lastProbeMu.Unlock()

	setMu.Lock()
	eps := append([]string{}, cfg.Endpoints...)
	regs := append([]string{}, cfg.RegisterURLs...)
	setMu.Unlock()

	if len(eps) > 0 {
		res := probeNodes(eps, true)
		best, bestMS := "", int64(1<<62)
		for _, r := range res {
			if r.OK && r.MS < bestMS {
				best, bestMS = r.URL, r.MS
			}
		}
		if best != "" {
			setMu.Lock()
			cfg.BestEndpoint = best
			setMu.Unlock()
			emit(fmt.Sprintf("通道节点：%s（%dms）", best, bestMS), "ok")
		} else {
			emit("通道节点探测全部失败，沿用上一个", "err")
		}
	}
	if len(regs) > 0 {
		res := probeNodes(regs, false)
		best, bestMS := "", int64(1<<62)
		for _, r := range res {
			if r.OK && r.MS < bestMS {
				best, bestMS = r.URL, r.MS
			}
		}
		if best != "" {
			setMu.Lock()
			cfg.BestRegister = best
			setMu.Unlock()
			emit(fmt.Sprintf("注册节点：%s（%dms）", best, bestMS), "ok")
		}
	}
	saveSettings()
}

func apiProbe(w http.ResponseWriter, r *http.Request) {
	setMu.Lock()
	eps := append([]string{}, cfg.Endpoints...)
	regs := append([]string{}, cfg.RegisterURLs...)
	setMu.Unlock()
	type resp struct {
		Endpoints []nodeResult `json:"endpoints"`
		Registers []nodeResult `json:"registers"`
	}
	out := resp{probeNodes(eps, true), probeNodes(regs, false)}
	pick := func(list []nodeResult) string {
		best, bestMS := "", int64(1<<62)
		for _, n := range list {
			if n.OK && n.MS < bestMS {
				best, bestMS = n.URL, n.MS
			}
		}
		return best
	}
	if b := pick(out.Endpoints); b != "" {
		setMu.Lock()
		cfg.BestEndpoint = b
		setMu.Unlock()
	}
	if b := pick(out.Registers); b != "" {
		setMu.Lock()
		cfg.BestRegister = b
		setMu.Unlock()
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(out)
	saveSettings()
}

type billingSummary struct {
	OK           bool    `json:"ok"`
	Empty        bool    `json:"empty,omitempty"`
	Mode         string  `json:"mode,omitempty"`
	PlanName     string  `json:"planName,omitempty"`
	Status       string  `json:"status,omitempty"`
	Primary      string  `json:"primary,omitempty"`
	Detail       string  `json:"detail,omitempty"`
	CacheHitRate float64 `json:"cacheHitRate,omitempty"`
	HasCacheStat bool    `json:"hasCacheStat,omitempty"`
	TodayCost    float64 `json:"todayCost,omitempty"`
	NeedsTopup   bool    `json:"needsTopup,omitempty"`
	Error        string  `json:"error,omitempty"`
}

func fetchKeyBilling(ep, key string) billingSummary {
	ep = normalizeGatewayURL(ep)
	key = strings.TrimSpace(key)
	if ep == "" || key == "" {
		return billingSummary{Empty: true}
	}
	req, err := http.NewRequest("GET", ep+"/v1/usage", nil)
	if err != nil {
		return billingSummary{Error: "请求地址无效"}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return billingSummary{Error: "网络查询失败"}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return billingSummary{Error: "读取响应失败"}
	}
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return billingSummary{Error: "KEY 无效或已禁用"}
	}
	if resp.StatusCode != 200 {
		return billingSummary{Error: fmt.Sprintf("查询失败 (HTTP %d)", resp.StatusCode)}
	}

	var raw struct {
		Mode            string   `json:"mode"`
		Status          string   `json:"status"`
		IsValid         *bool    `json:"isValid"`
		PlanName        string   `json:"planName"`
		Balance         *float64 `json:"balance"`
		ExpiresAt       string   `json:"expires_at"`
		DaysUntilExpiry *int     `json:"days_until_expiry"`
		Quota           *struct {
			Used      float64 `json:"used"`
			Limit     float64 `json:"limit"`
			Remaining float64 `json:"remaining"`
		} `json:"quota"`
		Subscription *struct {
			DailyUsageUSD   float64  `json:"daily_usage_usd"`
			DailyLimitUSD   *float64 `json:"daily_limit_usd"`
			WeeklyUsageUSD  float64  `json:"weekly_usage_usd"`
			WeeklyLimitUSD  *float64 `json:"weekly_limit_usd"`
			MonthlyUsageUSD float64  `json:"monthly_usage_usd"`
			MonthlyLimitUSD *float64 `json:"monthly_limit_usd"`
		} `json:"subscription"`
		Usage *struct {
			Today *struct {
				InputTokens     int64   `json:"input_tokens"`
				CacheReadTokens int64   `json:"cache_read_tokens"`
				ActualCost      float64 `json:"actual_cost"`
			} `json:"today"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return billingSummary{Error: "响应解析失败"}
	}

	var cacheHitRate float64
	var hasCacheStat bool
	var todayCost float64
	if raw.Usage != nil && raw.Usage.Today != nil {
		todayCost = raw.Usage.Today.ActualCost
		denom := raw.Usage.Today.InputTokens + raw.Usage.Today.CacheReadTokens
		if denom > 0 {
			cacheHitRate = float64(raw.Usage.Today.CacheReadTokens) * 100.0 / float64(denom)
			hasCacheStat = true
		}
	}
	withCache := func(s billingSummary) billingSummary {
		s.CacheHitRate = cacheHitRate
		s.HasCacheStat = hasCacheStat
		s.TodayCost = todayCost
		return s
	}

	if raw.Mode == "quota_limited" && raw.Quota != nil {
		plan := strings.TrimSpace(raw.PlanName)
		if plan == "" {
			plan = "额度卡"
		}
		q := raw.Quota
		status := "active"
		needsTopup := false
		if q.Remaining <= 0 || raw.Status == "quota_exhausted" || raw.Status == "expired" || (raw.IsValid != nil && !*raw.IsValid) {
			status = "exhausted"
			needsTopup = true
		} else if q.Limit > 0 && q.Remaining < q.Limit*0.1 {
			status = "low"
		}
		detail := ""
		if raw.DaysUntilExpiry != nil {
			if *raw.DaysUntilExpiry > 0 {
				detail = fmt.Sprintf("剩余 %d 天", *raw.DaysUntilExpiry)
			} else if *raw.DaysUntilExpiry == 0 {
				detail = "今日到期"
			} else {
				detail = "已过期"
			}
		}
		return withCache(billingSummary{
			OK:         true,
			Mode:       raw.Mode,
			PlanName:   plan,
			Status:     status,
			Primary:    fmt.Sprintf("剩余 $%.2f / $%.2f", q.Remaining, q.Limit),
			Detail:     detail,
			NeedsTopup: needsTopup,
		})
	}

	if raw.Subscription != nil {
		plan := strings.TrimSpace(raw.PlanName)
		if plan == "" {
			plan = "订阅套餐"
		}
		sub := raw.Subscription
		type period struct {
			label string
			used  float64
			limit *float64
		}
		var parts []string
		periodFull, periodNear := false, false
		for _, p := range []period{
			{"今日", sub.DailyUsageUSD, sub.DailyLimitUSD},
			{"本周", sub.WeeklyUsageUSD, sub.WeeklyLimitUSD},
			{"本月", sub.MonthlyUsageUSD, sub.MonthlyLimitUSD},
		} {
			if p.limit != nil && *p.limit > 0 {
				parts = append(parts, fmt.Sprintf("%s $%.2f/$%.2f", p.label, p.used, *p.limit))
				if p.used >= *p.limit {
					periodFull = true
				} else if p.used >= (*p.limit)*0.9 {
					periodNear = true
				}
			}
		}
		primary := ""
		var detailParts []string
		if len(parts) > 0 {
			primary = parts[0]
			detailParts = append(detailParts, parts[1:]...)
		}
		if raw.Balance != nil {
			balStr := fmt.Sprintf("钱包 $%.2f", *raw.Balance)
			if primary == "" {
				primary = balStr
			} else {
				detailParts = append(detailParts, balStr)
			}
		}
		if primary == "" {
			primary = "套餐有效"
		}
		status := "active"
		needsTopup := false
		if periodFull && (raw.Balance == nil || *raw.Balance <= 0) {
			status = "exhausted"
			needsTopup = true
		} else if periodNear {
			status = "low"
		}
		return withCache(billingSummary{
			OK:         true,
			Mode:       raw.Mode,
			PlanName:   plan,
			Status:     status,
			Primary:    primary,
			Detail:     strings.Join(detailParts, " · "),
			NeedsTopup: needsTopup,
		})
	}

	if raw.Balance != nil {
		plan := strings.TrimSpace(raw.PlanName)
		if plan == "" {
			plan = "钱包余额"
		}
		status := "active"
		needsTopup := false
		if *raw.Balance <= 0 {
			status = "exhausted"
			needsTopup = true
		} else if *raw.Balance < 1.0 {
			status = "low"
		}
		return withCache(billingSummary{
			OK:         true,
			Mode:       raw.Mode,
			PlanName:   plan,
			Status:     status,
			Primary:    fmt.Sprintf("$%.2f", *raw.Balance),
			NeedsTopup: needsTopup,
		})
	}

	return withCache(billingSummary{
		OK:       true,
		Mode:     raw.Mode,
		PlanName: strings.TrimSpace(raw.PlanName),
		Status:   "active",
		Primary:  "可用",
	})
}

func apiBilling(w http.ResponseWriter, r *http.Request) {
	ep, k := billingTarget(r)
	res := fetchKeyBilling(ep, k)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(res)
}

func apiPin(w http.ResponseWriter, r *http.Request) {
	var body struct{ URL, Kind string }
	json.NewDecoder(r.Body).Decode(&body)
	target := strings.TrimSpace(body.URL)
	setMu.Lock()
	if body.Kind == "register" {
		wantKey := normalizeRegisterCompareKey(target)
		canonical := ""
		allowed := wantKey == ""
		if !allowed && wantKey == normalizeRegisterCompareKey(cfg.RegisterURL) {
			allowed = true
			canonical = cfg.RegisterURL
		}
		if !allowed {
			for _, u := range cfg.RegisterURLs {
				if wantKey == normalizeRegisterCompareKey(u) {
					allowed = true
					canonical = u
					break
				}
			}
		}
		if !allowed {
			setMu.Unlock()
			http.Error(w, "url not in register whitelist", http.StatusBadRequest)
			return
		}
		cfg.PinnedRegister = canonical
	} else {
		norm := normalizeGatewayURL(target)
		allowed := norm == ""
		if !allowed {
			for _, u := range cfg.Endpoints {
				if norm == normalizeGatewayURL(u) {
					allowed = true
					break
				}
			}
		}
		if !allowed {
			setMu.Unlock()
			http.Error(w, "url not in endpoint whitelist", http.StatusBadRequest)
			return
		}
		cfg.PinnedEndpoint = norm
	}
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func maskKey(k string) string {
	k = strings.TrimSpace(k)
	if k == "" {
		return ""
	}
	if len(k) <= 10 {
		return k
	}
	return k[:6] + "••••" + k[len(k)-4:]
}

func managedNodePath() string {
	if d := strings.TrimSpace(os.Getenv("AG_NODE_DIR")); d != "" {
		return filepath.Join(d, nodeBinName())
	}
	return filepath.Join(appData(), appName, "node", nodeBinName())
}

func findNode() string {
	if p := managedNodePath(); exists(p) {
		return p
	}
	if p := filepath.Join(exeDir(), "node", nodeBinName()); exists(p) {
		return p
	}
	if p, err := exec.LookPath(nodeBinName()); err == nil {
		return p
	}
	if p, err := exec.LookPath("node"); err == nil {
		return p
	}
	for _, cand := range extraNodeCandidates() {
		if exists(cand) {
			return cand
		}
	}
	return ""
}

func readFileString(p string) string { b, _ := os.ReadFile(p); return string(b) }

func openLog() {
	os.MkdirAll(filepath.Join(appData(), appName), 0o700)
	if f, err := os.OpenFile(logPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		logFile = f
	}
}

func logPath() string      { return filepath.Join(appData(), appName, "app.log") }
func homeDir() string      { h, _ := os.UserHomeDir(); return h }
func exeDir() string       { p, _ := os.Executable(); return filepath.Dir(p) }
func exists(p string) bool { _, err := os.Stat(p); return err == nil }
func fileSize(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return -1
}

func writeBytes(p string, b []byte) error {
	os.MkdirAll(filepath.Dir(p), 0o755)
	return os.WriteFile(p, b, 0o644)
}

func atomicWriteFile(p string, b []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d", p, time.Now().UnixNano())
	if err := os.WriteFile(tmp, b, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// ---------- 客户端在线自动更新与 SHA-256 校验自升级 ----------

type assistantAssetSpec struct {
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Bytes    int64  `json:"bytes"`
	SHA256   string `json:"sha256"`
}

type assistantUpdateManifest struct {
	Version    string                        `json:"version"`
	ReleasedAt string                        `json:"releasedAt"`
	Changelog  []string                      `json:"changelog"`
	ReleaseURL string                        `json:"releaseUrl"`
	Assets     map[string]assistantAssetSpec `json:"assets"`
}

func cleanupOldBinaryArtifacts(exePath string) {
	if strings.TrimSpace(exePath) == "" {
		return
	}
	_ = os.Remove(exePath + ".old")
	_ = os.Remove(exePath + ".new")
	dir := filepath.Dir(exePath)
	prefix := strings.ToLower(filepath.Base(exePath) + ".old.")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		if strings.HasPrefix(strings.ToLower(ent.Name()), prefix) {
			_ = os.Remove(filepath.Join(dir, ent.Name()))
		}
	}
}

func cleanupOldSelfUpgradeBinary() {
	exe, err := os.Executable()
	if err == nil && exe != "" {
		cleanupOldBinaryArtifacts(exe)
	}
	if runtime.GOOS == "windows" {
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			cleanupOldBinaryArtifacts(filepath.Join(localApp, "OHLAO", "bin", "ohlao.exe"))
		}
	}
}

func compareSemverSimple(cur, remote string) int {
	parse := func(v string) [3]int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if idx := strings.IndexAny(v, "-+"); idx >= 0 {
			v = v[:idx]
		}
		parts := strings.Split(v, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			out[i], _ = strconv.Atoi(parts[i])
		}
		return out
	}
	a, b := parse(cur), parse(remote)
	for i := 0; i < 3; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}

func fetchAssistantManifest() (*assistantUpdateManifest, error) {
	u := strings.TrimSpace(defaultAssistantUpdateURL)
	if u == "" {
		return nil, nil
	}
	client := &http.Client{Timeout: 8 * time.Second}
	req, err := http.NewRequest("GET", fmt.Sprintf("%s?_cb=%d", u, time.Now().Unix()/60), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil, err
	}
	var m assistantUpdateManifest
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func resolveProtocolTargetExe(exe string) string {
	trimmed := strings.TrimSpace(exe)
	if trimmed == "" {
		return trimmed
	}
	if strings.EqualFold(filepath.Base(trimmed), "ohlao.exe") {
		guiSibling := filepath.Join(filepath.Dir(trimmed), "OHLAO 助手.exe")
		if st, err := os.Stat(guiSibling); err == nil && !st.IsDir() {
			return guiSibling
		}
	}
	return trimmed
}

func platformAssetKeyForExe(exePath string) (string, bool) {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(exePath)))
	if runtime.GOOS == "windows" && (base == "ohlao.exe" || strings.HasPrefix(base, "ohlao-v")) {
		return "windows-" + runtime.GOARCH + "-cli", true
	}
	return runtime.GOOS + "-" + runtime.GOARCH, false
}

func currentPlatformAssetKey() string {
	exe, _ := os.Executable()
	k, _ := platformAssetKeyForExe(exe)
	return k
}

var (
	autoUpgradeMu      sync.Mutex
	autoUpgradeRunning bool
	stagedUpgradeVer   string
	stagedUpgradeExe   string
	stagedUpgradeCLI   bool
)

func getStagedUpgradeState() (ver, exe string, cliUpgraded bool) {
	autoUpgradeMu.Lock()
	defer autoUpgradeMu.Unlock()
	return stagedUpgradeVer, stagedUpgradeExe, stagedUpgradeCLI
}

// stageUpgradeFromManifest 下载、SHA-256 校验并静默热替换磁盘上的桌面端与 CLI 二进制，供立即重启或下次启动直接生效。
func stageUpgradeFromManifest(m *assistantUpdateManifest) (newVer string, exePath string, cliUpgraded bool, alreadyStaged bool, err error) {
	if m == nil {
		return "", "", false, false, fmt.Errorf("更新清单为空")
	}
	newVer = strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
	if newVer == "" || compareSemverSimple(version, newVer) >= 0 {
		return newVer, "", false, false, nil
	}

	autoUpgradeMu.Lock()
	if stagedUpgradeVer != "" && compareSemverSimple(stagedUpgradeVer, newVer) >= 0 && stagedUpgradeExe != "" {
		v, e, c := stagedUpgradeVer, stagedUpgradeExe, stagedUpgradeCLI
		autoUpgradeMu.Unlock()
		return v, e, c, true, nil
	}
	if autoUpgradeRunning {
		autoUpgradeMu.Unlock()
		return newVer, "", false, false, fmt.Errorf("后台正在自动同步新版本 v%s，请稍候", newVer)
	}
	autoUpgradeRunning = true
	autoUpgradeMu.Unlock()
	defer func() {
		autoUpgradeMu.Lock()
		autoUpgradeRunning = false
		autoUpgradeMu.Unlock()
	}()

	exePath, err = os.Executable()
	if err != nil || exePath == "" {
		return newVer, "", false, false, fmt.Errorf("无法定位当前程序路径")
	}
	lowerExe := strings.ToLower(exePath)
	if isRunningUnderGoTest() || strings.HasSuffix(lowerExe, ".test.exe") || strings.Contains(lowerExe, `\go-build`) {
		return newVer, exePath, false, false, fmt.Errorf("开发/测试临时二进制跳过自动覆盖")
	}

	platKey, isWinCLI := platformAssetKeyForExe(exePath)
	asset, ok := m.Assets[platKey]
	if !ok || strings.TrimSpace(asset.URL) == "" || len(strings.TrimSpace(asset.SHA256)) != 64 {
		if isWinCLI {
			return newVer, exePath, false, false, fmt.Errorf("当前运行的是命令行版 ohlao.exe，请在 PowerShell 执行 irm https://craft.ohlaoai.com/install.ps1 | iex 升级 CLI")
		}
		return newVer, exePath, false, false, fmt.Errorf("当前平台暂无在线热更包")
	}
	baseU, err1 := neturl.Parse(defaultAssistantUpdateURL)
	dlU, err2 := neturl.Parse(asset.URL)
	if err1 != nil || err2 != nil || dlU.Scheme != "https" || !strings.EqualFold(baseU.Host, dlU.Host) {
		return newVer, exePath, false, false, fmt.Errorf("更新包域名校验未通过")
	}

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Get(asset.URL)
	if err != nil {
		return newVer, exePath, false, false, fmt.Errorf("下载更新包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return newVer, exePath, false, false, fmt.Errorf("下载返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024*1024))
	if err != nil {
		return newVer, exePath, false, false, fmt.Errorf("读取更新包失败")
	}
	sum := sha256.Sum256(data)
	gotSha := hex.EncodeToString(sum[:])
	if !strings.EqualFold(gotSha, strings.TrimSpace(asset.SHA256)) {
		return newVer, exePath, false, false, fmt.Errorf("SHA-256 完整性校验失败，已拒绝替换")
	}

	stamp := time.Now().Unix()
	tmpPath := fmt.Sprintf("%s.new.%d", exePath, stamp)
	oldPath := fmt.Sprintf("%s.old.%d", exePath, stamp)
	_ = os.Remove(tmpPath)
	if err := os.WriteFile(tmpPath, data, 0o755); err != nil {
		return newVer, exePath, false, false, fmt.Errorf("写入新版本失败: %w", err)
	}
	if err := os.Rename(exePath, oldPath); err != nil {
		_ = os.Remove(tmpPath)
		return newVer, exePath, false, false, fmt.Errorf("备份旧版本失败: %w", err)
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Rename(oldPath, exePath)
		_ = os.Remove(tmpPath)
		return newVer, exePath, false, false, fmt.Errorf("替换新版本失败: %w", err)
	}

	if runtime.GOOS == "windows" && !isWinCLI {
		cliUpgraded = syncUpgradeWindowsCLIBestEffort(m, baseU, exePath)
	}

	autoUpgradeMu.Lock()
	stagedUpgradeVer = newVer
	stagedUpgradeExe = exePath
	stagedUpgradeCLI = cliUpgraded
	autoUpgradeMu.Unlock()
	return newVer, exePath, cliUpgraded, false, nil
}

func triggerBackgroundAutoStage(m *assistantUpdateManifest) {
	if m == nil || isRunningUnderGoTest() {
		return
	}
	latestVer := strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
	if latestVer == "" || compareSemverSimple(version, latestVer) >= 0 {
		return
	}
	stagedVer, _, _ := getStagedUpgradeState()
	if stagedVer != "" && compareSemverSimple(stagedVer, latestVer) >= 0 {
		return
	}
	go func(man assistantUpdateManifest) {
		newVer, _, cliUpgraded, already, err := stageUpgradeFromManifest(&man)
		if err != nil || already || newVer == "" {
			return
		}
		note := fmt.Sprintf("已自动同步新版本 v%s 到本机（点右上角「重启生效」或下次打开即可直接启用）", newVer)
		if cliUpgraded {
			note = fmt.Sprintf("已自动同步新版本 v%s（桌面端 + CLI 已就绪，点右上角「重启生效」即可秒切）", newVer)
		}
		emit(note, "ok")
		emitDone()
	}(*m)
}

func startBackgroundAutoSyncUpgradeLoop() {
	if isRunningUnderGoTest() || strings.TrimSpace(defaultAssistantUpdateURL) == "" {
		return
	}
	runOnce := func() {
		m, err := fetchAssistantManifest()
		if err != nil || m == nil {
			return
		}
		triggerBackgroundAutoStage(m)
	}
	time.Sleep(8 * time.Second)
	runOnce()
	tk := time.NewTicker(15 * time.Minute)
	defer tk.Stop()
	for range tk.C {
		runOnce()
	}
}

func apiAppUpdateCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	if strings.TrimSpace(defaultAssistantUpdateURL) == "" {
		json.NewEncoder(w).Encode(map[string]any{
			"ok":              true,
			"enabled":         false,
			"currentVersion":  version,
			"updateAvailable": false,
			"hasUpdate":       false,
			"autoSyncEnabled": true,
		})
		return
	}
	m, err := fetchAssistantManifest()
	if err != nil || m == nil {
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		json.NewEncoder(w).Encode(map[string]any{
			"ok":              false,
			"enabled":         true,
			"currentVersion":  version,
			"updateAvailable": false,
			"hasUpdate":       false,
			"autoSyncEnabled": true,
			"error":           errMsg,
		})
		return
	}
	platKey := currentPlatformAssetKey()
	asset, hasAsset := m.Assets[platKey]
	latestVer := strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
	newer := compareSemverSimple(version, latestVer) < 0
	canSelf := newer && hasAsset && asset.URL != "" && len(asset.SHA256) == 64
	stagedVer, _, _ := getStagedUpgradeState()
	stagedReady := newer && stagedVer != "" && compareSemverSimple(stagedVer, latestVer) >= 0
	json.NewEncoder(w).Encode(map[string]any{
		"ok":              true,
		"enabled":         true,
		"currentVersion":  version,
		"latestVersion":   latestVer,
		"updateAvailable": newer,
		"hasUpdate":       newer,
		"canSelfUpgrade":  canSelf,
		"stagedReady":     stagedReady,
		"stagedVersion":   stagedVer,
		"changelog":       m.Changelog,
		"releaseUrl":      m.ReleaseURL,
		"platform":        platKey,
	})
}

func syncUpgradeWindowsCLIBestEffort(m *assistantUpdateManifest, baseU *neturl.URL, guiExePath string) bool {
	if runtime.GOOS != "windows" || m == nil || baseU == nil {
		return false
	}
	cliKey := "windows-" + runtime.GOARCH + "-cli"
	cliAsset, ok := m.Assets[cliKey]
	if !ok || strings.TrimSpace(cliAsset.URL) == "" || len(strings.TrimSpace(cliAsset.SHA256)) != 64 {
		return false
	}
	dlU, err := neturl.Parse(cliAsset.URL)
	if err != nil || dlU.Scheme != "https" || !strings.EqualFold(baseU.Host, dlU.Host) {
		return false
	}

	candidates := make([]string, 0, 2)
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		candidates = append(candidates, filepath.Join(localApp, "OHLAO", "bin", "ohlao.exe"))
	}
	if guiExePath != "" {
		sib := filepath.Join(filepath.Dir(guiExePath), "ohlao.exe")
		if len(candidates) == 0 || !strings.EqualFold(sib, candidates[0]) {
			candidates = append(candidates, sib)
		}
	}
	var existingTargets []string
	for _, p := range candidates {
		if st, serr := os.Stat(p); serr == nil && !st.IsDir() {
			existingTargets = append(existingTargets, p)
		}
	}
	if len(existingTargets) == 0 {
		return false
	}

	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Get(cliAsset.URL)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024*1024))
	if err != nil || len(data) == 0 {
		return false
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimSpace(cliAsset.SHA256)) {
		return false
	}

	upgradedAny := false
	stamp := time.Now().Unix()
	for _, dst := range existingTargets {
		tmpPath := fmt.Sprintf("%s.new.%d", dst, stamp)
		oldPath := fmt.Sprintf("%s.old.%d", dst, stamp)
		if werr := os.WriteFile(tmpPath, data, 0o755); werr != nil {
			continue
		}
		if rerr := os.Rename(dst, oldPath); rerr != nil {
			_ = os.Remove(tmpPath)
			continue
		}
		if rerr := os.Rename(tmpPath, dst); rerr != nil {
			_ = os.Rename(oldPath, dst)
			_ = os.Remove(tmpPath)
			continue
		}
		_ = os.Remove(oldPath)
		upgradedAny = true
	}
	return upgradedAny
}

func apiAppSelfUpgrade(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if strings.TrimSpace(defaultAssistantUpdateURL) == "" {
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未配置在线升级源"})
		return
	}
	m, err := fetchAssistantManifest()
	if err != nil || m == nil {
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "获取更新清单失败"})
		return
	}
	if compareSemverSimple(version, m.Version) >= 0 {
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "upgraded": false, "message": "当前已是最新版本"})
		return
	}

	newVer, exePath, cliUpgraded, alreadyStaged, err := stageUpgradeFromManifest(m)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]any{
			"ok":         false,
			"error":      err.Error(),
			"releaseUrl": m.ReleaseURL,
		})
		return
	}
	msg := fmt.Sprintf("新版本 v%s 校验通过，正在自动重启…", newVer)
	if alreadyStaged {
		msg = fmt.Sprintf("新版本 v%s 已提前同步就绪，正在秒切重启…", newVer)
	} else if cliUpgraded {
		msg = fmt.Sprintf("新版本 v%s 校验通过（桌面端 + CLI 已同步更新），正在自动重启…", newVer)
	}

	json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"upgraded":    true,
		"cliUpgraded": cliUpgraded,
		"newVersion":  newVer,
		"message":     msg,
	})
	go func() {
		time.Sleep(450 * time.Millisecond)
		stopInsightsWorker()
		stopGlobalHotkey()
		stopSystemTray()
		stopPetOverlayProcess()
		cleanupRuntimeInstance()
		releaseActiveSingleInstanceLock()
		cmd := noConsoleCmd(exePath)
		cmd.Env = append(os.Environ(), "OHLAO_RELAUNCH=1")
		_ = cmd.Start()
		os.Exit(0)
	}()
}
