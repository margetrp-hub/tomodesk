package runtime

import (
	"net/http"
	neturl "net/url"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/deeplink"
)

type connectPayload = deeplink.ConnectPayload
type runtimeInstance = deeplink.RuntimeInstance
type agThemeInstallPayload = deeplink.AGThemeInstallPayload

var (
	deeplinkSvcOnce sync.Once
	deeplinkSvc     *deeplink.Service
)

func getDeeplinkService() *deeplink.Service {
	deeplinkSvcOnce.Do(func() {
		deeplinkSvc = deeplink.NewService(runtimeHost, deeplink.Deps{
			Scheme: func() string { return deepLinkScheme },
			TrustedOfficialSuffixes: func() []string {
				hosts := make([]string, 0, len(editionOfficialAccountSites))
				for _, raw := range editionOfficialAccountSites {
					if u, err := neturl.Parse(raw); err == nil && u.Hostname() != "" {
						hosts = append(hosts, u.Hostname())
					}
				}
				return hosts
			},
			AllPlatformIDs: func() []string {
				out := make([]string, 0, len(platformRegistry))
				for _, p := range platformRegistry {
					out = append(out, p.ID)
				}
				return out
			},
			PlatformDisplayName: func(pid string) (string, bool) {
				m, ok := findPlatformMeta(pid)
				return m.Name, ok
			},
			SetPlatformMode:                setPlatformMode,
			PlatformProto:                  platformProto,
			FetchGatewayModels:             fetchGatewayModels,
			FindMagpieCLI:                  findMagpieCLI,
			ApplyMagpiePlatform:            applyMagpiePlatform,
			ApplyNonAGPlatform:             applyNonAGPlatform,
			SanitizeAGPluginID:             sanitizeAGPluginID,
			IsAllowedAGThemeRemoteURL:      isAllowedAGThemeRemoteURL,
			ResolveGitHubThemeRepoArchives: resolveGitHubThemeRepoArchiveURLs,
			DecodeBase64ProfileData:        decodeBase64ProfileData,
			ValidateProfileDocument: func(raw []byte) error {
				_, err := parseOhlaoProfileDocument(raw)
				return err
			},
			ValidateWhitelistedProfileURL:  validateWhitelistedProfileURL,
			FocusMainWindow:                focusMainWindow,
			AllowRunningInstanceForeground: allowRunningInstanceForeground,
			FocusWindowByPID:               focusWindowByPID,
			RegisterProtocol:               registerDeepLinkProtocol,
			IsProtocolRegistered:           isDeepLinkProtocolRegistered,
		})
	})
	return deeplinkSvc
}

func firstNonEmpty(vals ...string) string { return textutil.FirstNonEmpty(vals...) }

func isTrustedGatewayEndpoint(raw string) (bool, string) {
	return getDeeplinkService().IsTrustedGatewayEndpoint(raw)
}
func parseOhlaoConnectURI(raw string) (*connectPayload, error) {
	return getDeeplinkService().ParseConnectURI(raw)
}
func parseConnectApps(raw string) []string {
	return getDeeplinkService().ParseConnectApps(raw)
}
func setPendingConnect(p *connectPayload) { getDeeplinkService().SetPendingConnect(p) }
func getPendingConnect() *connectPayload  { return getDeeplinkService().GetPendingConnect() }
func clearPendingConnect()                { getDeeplinkService().ClearPendingConnect() }
func isInstallAGThemeURI(raw string) bool { return getDeeplinkService().IsInstallAGThemeURI(raw) }
func parseOhlaoInstallAGThemeURI(raw string) (*agThemeInstallPayload, error) {
	return getDeeplinkService().ParseInstallAGThemeURI(raw)
}
func setPendingAGThemeInstall(p *agThemeInstallPayload) {
	getDeeplinkService().SetPendingAGThemeInstall(p)
}
func getPendingAGThemeInstall() *agThemeInstallPayload {
	return getDeeplinkService().GetPendingAGThemeInstall()
}
func clearPendingAGThemeInstall()        { getDeeplinkService().ClearPendingAGThemeInstall() }
func isImportProfileURI(raw string) bool { return getDeeplinkService().IsImportProfileURI(raw) }
func parseOhlaoImportProfileURI(raw string) (string, error) {
	return getDeeplinkService().ParseImportProfileURI(raw)
}
func setPendingProfileImportURI(cleanURI string) {
	getDeeplinkService().SetPendingProfileImportURI(cleanURI)
}
func getPendingProfileImportURI() string { return getDeeplinkService().GetPendingProfileImportURI() }
func clearPendingProfileImportURI()      { getDeeplinkService().ClearPendingProfileImportURI() }

func broadcastRawEvent(rawJSON string) {
	logMu.Lock()
	for ch := range subs {
		select {
		case ch <- rawJSON:
		default:
		}
	}
	logMu.Unlock()
}

func runtimeInstancePath() string      { return getDeeplinkService().RuntimeInstancePath() }
func writeRuntimeInstance(addr string) { getDeeplinkService().WriteRuntimeInstance(addr) }
func cleanupRuntimeInstance()          { getDeeplinkService().CleanupRuntimeInstance() }
func forwardDeeplinkToRunningInstance(rawURI string) bool {
	return getDeeplinkService().ForwardToRunningInstance(rawURI)
}
func focusRunningInstance() bool { return getDeeplinkService().FocusRunningInstance() }
func applyConfirmedConnect(p *connectPayload, targetApps []string, setAsPrimary bool, useEndpoint bool) (string, []string, []string) {
	return getDeeplinkService().ApplyConfirmedConnect(p, targetApps, setAsPrimary, useEndpoint)
}

func apiDeeplinkPending(w http.ResponseWriter, r *http.Request) {
	getDeeplinkService().HandlePending(w, r)
}
func apiDeeplinkReceive(w http.ResponseWriter, r *http.Request) {
	getDeeplinkService().HandleReceive(w, r)
}
func apiDeeplinkConfirm(w http.ResponseWriter, r *http.Request) {
	getDeeplinkService().HandleConfirm(w, r)
}
func apiDeeplinkDismiss(w http.ResponseWriter, r *http.Request) {
	getDeeplinkService().HandleDismiss(w, r)
}
func apiProtocolRegister(w http.ResponseWriter, r *http.Request) {
	getDeeplinkService().HandleProtocolRegister(w, r)
}

// keep neturl referenced only if needed by ValidateWhitelistedProfileURL signature
var _ func(string) (*neturl.URL, error)

// buildDeepLinkURI builds a deeplink with the edition-configured scheme.
func buildDeepLinkURI(action string, q neturl.Values) string {
	return getDeeplinkService().BuildURI(action, q)
}

func deeplinkValidateUserKey(key string) error { return deeplink.ValidateUserEnteredKey(key) }
