package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/features/installer"
)

// Thin adapter delegating bootstrap installation, portable Node.js, launch, hello-test,
// and unified workspace tidy flows to internal/features/installer.

var (
	installerConfigureOnce   sync.Once
	bootstrapCatalogTemplate = installer.BootstrapCatalogTemplate
)

type (
	bootstrapAppCatalogItem = installer.BootstrapAppCatalogItem
	bootstrapInstallJob     = installer.BootstrapInstallJob
	bootstrapPrereqStatus   = installer.BootstrapPrereqStatus
	githubReleaseAsset      = installer.GithubReleaseAsset
	githubReleasePayload    = installer.GithubReleasePayload
	tidyClientInventoryItem = installer.TidyClientInventoryItem
	tidyWorkspaceStatus     = installer.TidyWorkspaceStatus
)

func init() {
	installer.RegisterExtraAllowedOpenHosts(allowedOpenHTTPSHosts)
}

func ensureInstallerConfigured() {
	ensurePlatformsConfigured()
	ensureMemoryConfigured()
	installerConfigureOnce.Do(func() {
		installer.Configure(runtimeHost, installer.Deps{
			ConfiguredExtraSessionDirs: configuredExtraSessionDirs,
			CountEnvConflicts: func() int {
				return len(scanEnvConflictHealIssues(defaultDoctorEnvProvider()))
			},
			InspectExpiredProfileStashes: inspectExpiredProfileStashesForInstaller,
			PruneExpiredProfileStashes:   pruneExpiredProfileStashesForInstaller,
			RelaunchAntigravity:          relaunchAntigravity,
		})
	})
}

func inspectExpiredProfileStashesForInstaller(now time.Time) (totalBytes int64, itemCount int) {
	nowMs := now.UnixMilli()
	stashDir := profileUndoStashesDir()
	entries, err := os.ReadDir(stashDir)
	if err != nil {
		return 0, 0
	}
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		full := filepath.Join(stashDir, ent.Name())
		info, ierr := ent.Info()
		raw, rerr := os.ReadFile(full)
		if ierr != nil || rerr != nil {
			continue
		}
		var rec profileImportUndoRecord
		if json.Unmarshal(raw, &rec) != nil || rec.UndoToken == "" || (rec.ExpiresAtUnixMs > 0 && nowMs > rec.ExpiresAtUnixMs) {
			totalBytes += info.Size()
			itemCount++
		}
	}
	return totalBytes, itemCount
}

func pruneExpiredProfileStashesForInstaller(now time.Time) (reclaimed int64, count int) {
	profileImportMu.Lock()
	defer profileImportMu.Unlock()
	reclaimed, count = inspectExpiredProfileStashesForInstaller(now)
	_ = loadAndPruneProfileUndoRecordsLocked(now)
	return reclaimed, count
}

func RegisterBootstrapPlatformHooks(configureFn func(platformID string) error, detectFn func(platformID string) string) {
	ensureInstallerConfigured()
	installer.RegisterBootstrapPlatformHooks(configureFn, detectFn)
}
func ensureDefaultBootstrapHooks() {
	ensureInstallerConfigured()
	installer.EnsureDefaultBootstrapHooks()
}
func lookupBootstrapCatalogItem(appID string) (bootstrapAppCatalogItem, bool) {
	return installer.LookupBootstrapCatalogItem(appID)
}
func detectBootstrapAppExecutable(appID string) string {
	ensureInstallerConfigured()
	return installer.DetectBootstrapAppExecutable(appID)
}
func autoConfigureInstalledApp(appID string) error {
	ensureInstallerConfigured()
	return installer.AutoConfigureInstalledApp(appID)
}
func executeCatalogAppInstall(ctx context.Context, item bootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (installer.BootstrapExecOutcome, error) {
	ensureInstallerConfigured()
	return installer.ExecuteCatalogAppInstall(ctx, item, update)
}
func scrubBootstrapSecret(s, extraSecret string) string {
	return installer.ScrubBootstrapSecret(s, extraSecret)
}
func ensureSafePrivateCacheDir() (string, error) {
	ensureInstallerConfigured()
	return installer.EnsureSafePrivateCacheDir()
}
func extractPortableTarGz(archivePath, destDir string) error {
	return installer.ExtractPortableTarGz(archivePath, destDir)
}
func isDesktopGUIPathForCLI(cliAppID, candidate string) bool {
	return installer.IsDesktopGUIPathForCLI(cliAppID, candidate)
}
func loadUnifiedWorkspacePrefs() (string, bool, []string) {
	ensureInstallerConfigured()
	return installer.LoadUnifiedWorkspacePrefs()
}
func saveUnifiedWorkspacePref(dir string) error {
	ensureInstallerConfigured()
	return installer.SaveUnifiedWorkspacePref(dir)
}
func resolveUnifiedWorkspaceDir() (string, bool) {
	ensureInstallerConfigured()
	return installer.ResolveUnifiedWorkspaceDir()
}
func managedNpmGlobalBinDir() string {
	ensureInstallerConfigured()
	return installer.ManagedNpmGlobalBinDir()
}
func managedPortableNodeBinDir() string {
	ensureInstallerConfigured()
	return installer.ManagedPortableNodeBinDir()
}
func managedPortableNodeDir() string {
	ensureInstallerConfigured()
	return installer.ManagedPortableNodeDir()
}
func portableNodeExePath() string {
	ensureInstallerConfigured()
	return installer.PortableNodeExePath()
}
func resolveWindowsCLILaunchTarget(exePath string) (string, []string) {
	return installer.ResolveWindowsCLILaunchTarget(exePath)
}
func tidySyncSinglePlatformQuiet(platformID string) error {
	ensureInstallerConfigured()
	return installer.TidySyncSinglePlatformQuiet(platformID)
}
func validateBootstrapHTTPSURL(raw string) (*neturl.URL, error) {
	return installer.ValidateBootstrapHTTPSURL(raw)
}

func apiBootstrapPrereqs(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleBootstrapPrereqs(w, r)
}
func apiBootstrapInstallPrereq(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleBootstrapInstallPrereq(w, r)
}
func apiBootstrapCatalog(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleBootstrapCatalog(w, r)
}
func apiBootstrapInstall(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleBootstrapInstall(w, r)
}
func apiBootstrapJobs(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleBootstrapJobs(w, r)
}
func apiBootstrapCancel(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleBootstrapCancel(w, r)
}
func apiBootstrapLaunch(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleBootstrapLaunch(w, r)
}
func apiPlatformRelaunch(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandlePlatformRelaunch(w, r)
}
func apiBootstrapHelloTest(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleBootstrapHelloTest(w, r)
}
func apiTidyScan(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleTidyScan(w, r)
}
func apiTidyWorkspace(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleTidyWorkspace(w, r)
}
func apiTidyApply(w http.ResponseWriter, r *http.Request) {
	ensureInstallerConfigured()
	installer.HandleTidyApply(w, r)
}
