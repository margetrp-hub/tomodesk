package appctx

import (
	"io/fs"

	"github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/pkg/edition"
)

// Host provides decoupled, dependency-injected access to runtime state, edition metadata,
// settings persistence, credential vaulting, logging, and OS integration for all feature packages.
type Host struct {
	// Edition & Identity
	AppName                 func() string
	Version                 func() string
	EditionID               func() string
	WindowTitle             func() string
	CLIBinaryName           func() string
	DeepLinkScheme          func() string
	ShortcutName            func() string
	DefaultEndpoint         func() string
	DefaultRegisterURL      func() string
	DefaultWorkshopOrigin   func() string
	DefaultWorkshopIndexURL func() string
	ActiveWorkshopOrigin    func() string
	OfficialAccountSites    func() []string
	OfficialAccountHosts    func() map[string]bool
	EditionBrandMap         func() map[string]any
	DefaultConfigJSON       func() []byte
	HasEmbeddedShim         func() bool
	LockOfficialSite        func() bool
	ThemeFS                 func() fs.FS
	AddonsFS                func() fs.FS
	AddonCatalog            func() []edition.AddonPack

	// Settings & Key Store
	SettingsSnapshot        func() settings.Settings
	UpdateSettings          func(fn func(*settings.Settings))
	SaveSettings            func()
	LoadSettings            func()
	ActiveEndpoint          func() string
	ActiveRegister          func() string
	CurrentKey              func() string
	ActiveMode              func() string
	FindKeyByID             func(id string) (settings.KeyEntry, bool)
	EndpointForKey          func(k settings.KeyEntry) string
	IsOfficialSiteURL       func(raw string) bool
	SyncKeyToPlatformLocked func(pid string, k settings.KeyEntry)

	// OS, Vault, Logging & Events
	AppDataDir             func() string
	HomeDir                func() string
	ExeDir                 func() string
	SessionToken           func() string
	EmitLog                func(text, kind string)
	EmitDone               func()
	BroadcastRawEvent      func(line string)
	EmitPetEvent           func(kind, title, msg string, extra map[string]any)
	OpenFolder             func(dir string)
	OpenSystemTarget       func(target string)
	OpenURI                func(uri string) error
	PickDirectory          func() string
	PickSkinMediaFile      func(kind string) (string, error)
	Protect                func(plain []byte) (string, error)
	Unprotect              func(enc string) ([]byte, error)
	IsProcessRunning       func(name string) bool
	QueryUserEnv           func(name string) (string, bool)
	SetUserEnv             func(name, val string, expandSZ bool) error
	DeleteUserEnv          func(name string) error
	CreatePlatformShortcut func(lnkPath, targetPath, workDir string) error
	ShellExecuteInDir      func(targetPath, workDir string) error

	// Antigravity & Managed Node Helpers
	ResolveAGDir              func() string
	AGVersion                 func(dir string) string
	ThemeInstalled            func() bool
	WriteGatewayConfig        func(dir, ep, key string) (bool, error)
	ApplyShim                 func(dir string) (bool, error)
	DisableGatewayForOfficial func(dir string) (bool, error)
	ProtectAutoUpdate         func(dir string) error
	LaunchAGApp               func(dir string, restart bool)
	RunAll                    func()
	RefreshNodes              func()
	RunThemeInstall           func()
	FindNode                  func() string
	ManagedNodePath           func() string
	CheckNode22               func() (string, string, bool)
	AntigravityLSPaths        func(dir string) (binDir, lsPath, origPath string)
	ExtraMagpieCandidates     func() []string
	PlatformLocalAppDir       func(sub string) string
	AllowedOpenHTTPSHosts     func() map[string]bool
}
