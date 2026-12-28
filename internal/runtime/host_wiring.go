package runtime

import (
	"io/fs"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/pkg/edition"
)

// runtimeHost exposes a single dependency-injected Host contract consumed by extracted
// internal/features/* packages without ever importing internal/runtime.
var runtimeHost = &appctx.Host{}

func init() {
	*runtimeHost = appctx.Host{
	AppName:                 func() string { return appName },
	Version:                 func() string { return version },
	EditionID:               func() string { return editionID },
	WindowTitle:             func() string { return windowTitle },
	CLIBinaryName:           func() string { return cliBinaryName },
	DeepLinkScheme:          func() string { return deepLinkScheme },
	ShortcutName:            func() string { return shortcutName },
	DefaultEndpoint:         func() string { return defaultEndpoint },
	DefaultRegisterURL:      func() string { return defaultRegisterURL },
	DefaultWorkshopOrigin:   func() string { return defaultWorkshopOrigin },
	DefaultWorkshopIndexURL: func() string { return defaultWorkshopIndexURL },
	ActiveWorkshopOrigin:    func() string { return activeWorkshopOrigin() },
	OfficialAccountSites:    func() []string { return append([]string(nil), editionOfficialAccountSites...) },
	OfficialAccountHosts: func() map[string]bool {
		out := make(map[string]bool, len(accountOfficialHosts))
		for k, v := range accountOfficialHosts {
			out[k] = v
		}
		return out
	},
	EditionBrandMap:   func() map[string]any { return editionBrandMap() },
	DefaultConfigJSON: func() []byte { return append([]byte(nil), defaultConfigJSON...) },
	HasEmbeddedShim:   func() bool { return editionHasEmbeddedShim },
	LockOfficialSite:  func() bool { return editionLockOfficialSite },
	ThemeFS:           func() fs.FS { return themeFS },
	AddonsFS:          func() fs.FS { return addonsFS },
	AddonCatalog: func() []edition.AddonPack {
		out := make([]edition.AddonPack, 0, len(addonCatalog))
		for _, p := range addonCatalog {
			items := make([]edition.AddonItemSpec, 0, len(p.Items))
			for _, it := range p.Items {
				items = append(items, edition.AddonItemSpec{
					Kind:      it.Kind,
					Name:      it.Name,
					CheckFile: it.CheckFile,
				})
			}
			out = append(out, edition.AddonPack{
				ID:        p.ID,
				Name:      p.Name,
				Badge:     p.Badge,
				Desc:      p.Desc,
				Kind:      p.Kind,
				NeedsNode: p.NeedsNode,
				Items:     items,
			})
		}
		return out
	},

	SettingsSnapshot: func() coresettings.Settings {
		setMu.Lock()
		defer setMu.Unlock()
		return cloneSettingsLocked()
	},
	UpdateSettings: func(fn func(*coresettings.Settings)) {
		setMu.Lock()
		defer setMu.Unlock()
		fn(&cfg)
	},
	SaveSettings:            saveSettings,
	LoadSettings:            loadSettings,
	ActiveEndpoint:          activeEndpoint,
	ActiveRegister:          activeRegister,
	CurrentKey:              currentKey,
	ActiveMode:              activeMode,
	FindKeyByID:             findKeyByID,
	EndpointForKey:          endpointForKeyEntry,
	IsOfficialSiteURL:       isOfficialOhlaoNodeURL,
	SyncKeyToPlatformLocked: syncKeyEntryToPlatformLocked,

	AppDataDir:             appData,
	HomeDir:                homeDir,
	ExeDir:                 exeDir,
	SessionToken:           func() string { return sessionToken },
	EmitLog:                emit,
	EmitDone:               emitDone,
	BroadcastRawEvent:      broadcastRawEvent,
	EmitPetEvent: func(kind, title, msg string, extra map[string]any) {
		EmitPetEvent(kind, title, msg, extra)
	},
	OpenFolder:             openFolderInFileManager,
	OpenSystemTarget:       openSystemTarget,
	OpenURI:                func(uri string) error { return openURIFunc(uri) },
	PickDirectory:          pickDirectoryDialog,
	PickSkinMediaFile:      pickSkinMediaFileDialog,
	Protect:                protect,
	Unprotect:              unprotect,
	IsProcessRunning:       isRunning,
	QueryUserEnv:           platformQueryUserEnv,
	SetUserEnv:             platformSetUserEnv,
	DeleteUserEnv:          platformDeleteUserEnv,
	CreatePlatformShortcut: createPlatformShortcut,
	ShellExecuteInDir:      shellExecuteInDir,

	ResolveAGDir:              resolveDir,
	AGVersion:                 agVersion,
	ThemeInstalled:            themeInstalled,
	WriteGatewayConfig:        writeGatewayConfig,
	ApplyShim:                 applyShim,
	DisableGatewayForOfficial: disableGatewayForOfficial,
	ProtectAutoUpdate:         protectAutoUpdate,
	LaunchAGApp:               launchApp,
	RunAll:                    runAll,
	RefreshNodes:              refreshNodes,
	RunThemeInstall: func() {
		runThemeInstall()
	},
	FindNode:              findNode,
	ManagedNodePath:       managedNodePath,
	CheckNode22:           checkNode22,
	AntigravityLSPaths:    antigravityLSPaths,
	ExtraMagpieCandidates: extraMagpieCandidates,
	PlatformLocalAppDir:   platformLocalAppDir,
	AllowedOpenHTTPSHosts: func() map[string]bool { return allowedOpenHTTPSHosts },
	}
}
