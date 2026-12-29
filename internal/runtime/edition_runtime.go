package runtime

import (
	"io/fs"
	neturl "net/url"
	"path/filepath"
	"strings"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/core/security"
	"github.com/margetrp-hub/tomodesk/internal/embedded"
	platformconsole "github.com/margetrp-hub/tomodesk/internal/platform/console"
	platformcrypto "github.com/margetrp-hub/tomodesk/internal/platform/crypto"
	"github.com/margetrp-hub/tomodesk/pkg/edition"
	"github.com/margetrp-hub/tomodesk/web"
)

var (
	editionID                 = "oss"
	defaultVersion            = "1.2.0"
	appName                   = "TomoDesk"
	windowTitle               = "TomoDesk"
	displayBrandName          = "TomoDesk · 伴桌"
	cliBinaryName             = "tomo"
	deepLinkScheme            = "tomodesk"
	shortcutName              = "TomoDesk.lnk"
	keychainService           = "cv.nisoogo.tomodesk"
	singleInstanceMutexName   = `Local\TomoDeskSingleInstanceMutex`
	defaultEndpoint           = ""
	defaultRegisterURL        = ""
	defaultWorkshopOrigin     = "https://craft.nisoogo.cv"
	defaultWorkshopIndexURL   = "https://craft.nisoogo.cv/workshop-index.json"
	defaultThemeUpdateURL     = "https://craft.nisoogo.cv/updates/theme/latest.json"
	defaultAssistantUpdateURL = "https://tomo.nisoogo.cv/updates/latest.json"
	defaultHomeURL            = "https://tomo.nisoogo.cv"
	defaultRepoURL            = "https://github.com/margetrp-hub/tomodesk"
	editionSponsorEnabled     = true
	editionSponsorName        = "OHLAO API"
	editionSponsorURL         = "https://ohlaoai.com"
	editionSponsorEndpoint    = "https://api.ohlaoai.com"
	editionHasEmbeddedShim    = false
	editionLockOfficialSite   = false
	editionLocalProxyEnabled  = true
	editionLocalProxyPort     = 8317

	defaultConfigJSON           = []byte("{}")
	editionOfficialAccountSites []string
	editionAntigravityOAuth     edition.OAuthClientConfig
	editionGeminiOAuth          edition.OAuthClientConfig
	shimGz                      []byte
	addonsFS                    fs.FS
	addonCatalog                []addonPack
	activeEditionUIFS           fs.FS

	themeFS   = embedded.ThemeFS
	agyFastFS = embedded.AgyFastFS
	uiDistFS  = web.DistFS
)

// ApplyEdition injects a distribution's edition.Config into the runtime engine.
// Must be called before Run (or in tests switching between OSS and downstream editions).
func ApplyEdition(ed edition.Config) {
	if ed.ID != "" {
		editionID = ed.ID
	}
	if ed.Version != "" {
		defaultVersion = ed.Version
		version = ed.Version
	}
	if ed.AppName != "" {
		appName = ed.AppName
	}
	if ed.WindowTitle != "" {
		windowTitle = ed.WindowTitle
	}
	if ed.DisplayBrandName != "" {
		displayBrandName = ed.DisplayBrandName
	}
	if ed.CLIBinaryName != "" {
		cliBinaryName = ed.CLIBinaryName
	}
	// Scheme 由 edition 决定；空/非法回退厂商中立默认，绝不回退到某个厂商 scheme。
	deepLinkScheme = normalizeDeepLinkScheme(ed.DeepLinkScheme)
	if ed.ShortcutName != "" {
		shortcutName = ed.ShortcutName
	}
	if ed.KeychainService != "" {
		keychainService = ed.KeychainService
	}
	if ed.SingleInstanceMutexName != "" {
		singleInstanceMutexName = ed.SingleInstanceMutexName
	}
	defaultEndpoint = ed.DefaultEndpoint
	defaultRegisterURL = ed.DefaultRegisterURL
	if ed.DefaultWorkshopOrigin != "" {
		defaultWorkshopOrigin = ed.DefaultWorkshopOrigin
	}
	if ed.DefaultWorkshopIndexURL != "" {
		defaultWorkshopIndexURL = ed.DefaultWorkshopIndexURL
	}
	if ed.DefaultThemeUpdateURL != "" {
		defaultThemeUpdateURL = ed.DefaultThemeUpdateURL
	}
	if ed.DefaultAppUpdateURL != "" {
		defaultAssistantUpdateURL = ed.DefaultAppUpdateURL
	}
	if ed.DefaultHomeURL != "" {
		defaultHomeURL = ed.DefaultHomeURL
	}
	if ed.DefaultRepoURL != "" {
		defaultRepoURL = ed.DefaultRepoURL
	}
	editionSponsorEnabled = ed.Sponsor.Enabled
	editionSponsorName = ed.Sponsor.Name
	editionSponsorURL = ed.Sponsor.URL
	editionSponsorEndpoint = ed.Sponsor.Endpoint
	editionHasEmbeddedShim = ed.HasEmbeddedShim
	editionLockOfficialSite = ed.LockOfficialSite
	editionLocalProxyEnabled = ed.LocalProxy.Enabled
	if ed.LocalProxy.DefaultPort > 0 {
		editionLocalProxyPort = ed.LocalProxy.DefaultPort
	} else {
		editionLocalProxyPort = 8317
	}

	if len(ed.DefaultConfigJSON) > 0 {
		defaultConfigJSON = append([]byte(nil), ed.DefaultConfigJSON...)
	} else {
		defaultConfigJSON = []byte("{}")
	}

	editionOfficialAccountSites = append([]string(nil), ed.OfficialAccountSites...)
	editionAntigravityOAuth = ed.AntigravityOAuth
	editionGeminiOAuth = ed.GeminiOAuth
	accountOfficialSites = append([]string(nil), editionOfficialAccountSites...)
	hosts := map[string]bool{}
	for _, raw := range editionOfficialAccountSites {
		if u, err := neturl.Parse(raw); err == nil && u.Hostname() != "" {
			hosts[strings.ToLower(u.Hostname())] = true
		}
	}
	accountOfficialHosts = hosts

	shimGz = append([]byte(nil), ed.ShimGz...)
	shimBin = nil
	shimOnce = sync.Once{}

	addonsFS = ed.AddonsFS
	addonCatalog = make([]addonPack, 0, len(ed.AddonCatalog))
	for _, p := range ed.AddonCatalog {
		items := make([]addonItemSpec, 0, len(p.Items))
		for _, it := range p.Items {
			items = append(items, addonItemSpec{
				Kind:      it.Kind,
				Name:      it.Name,
				CheckFile: it.CheckFile,
			})
		}
		addonCatalog = append(addonCatalog, addonPack{
			ID:        p.ID,
			Name:      p.Name,
			Badge:     p.Badge,
			Desc:      p.Desc,
			Kind:      p.Kind,
			NeedsNode: p.NeedsNode,
			Items:     items,
		})
	}
	activeEditionUIFS = ed.UIFS
}

// Run applies the edition configuration and starts the application entrypoint.
func Run(ed edition.Config) {
	ApplyEdition(ed)
	runMain()
}

func attachParentConsoleForCLI() func() {
	return platformconsole.AttachParentForCLI()
}

func vaultConfig() platformcrypto.VaultConfig {
	return platformcrypto.VaultConfig{
		Service: keychainService,
		Account: "vault-key",
		KeyPath: filepath.Join(appData(), appName, ".vault.key"),
	}
}

func protect(plain []byte) (string, error) {
	return platformcrypto.Protect(plain, vaultConfig())
}

func unprotect(enc string) ([]byte, error) {
	return platformcrypto.Unprotect(enc, vaultConfig())
}

func isPrivateOrLoopbackHost(host string) bool {
	return security.IsPrivateOrLoopbackHost(host)
}

// normalizeDeepLinkScheme validates an edition-provided deeplink scheme
// (RFC 3986 scheme syntax, lowercased). Empty or invalid values fall back
// to the vendor-neutral default "tomodesk".
func normalizeDeepLinkScheme(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || len(s) > 32 {
		return "tomodesk"
	}
	for i, r := range s {
		ok := (r >= 'a' && r <= 'z') || (i > 0 && ((r >= '0' && r <= '9') || r == '+' || r == '-' || r == '.'))
		if !ok {
			return "tomodesk"
		}
	}
	return s
}
