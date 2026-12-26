package runtime

import (
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/features/skins"
)

// Thin adapter delegating multi-client skin palettes, DIY engine, Electron ASAR injection,
// Antigravity .agtheme plugins, wallpapers, and creative workshop to internal/features/skins.

const (
	psPromptMarkerStart       = skins.PsPromptMarkerStart
	starshipPromptMarkerStart = skins.StarshipPromptMarkerStart
)

var (
	skinsConfigureOnce     sync.Once
	skinMu                 = &skins.SkinMu
	craftSkinPacks         = skins.CraftSkinPacks
	electronFuseV1Sentinel = skins.ElectronFuseV1Sentinel
)

type (
	craftSkinPack             = skins.CraftSkinPack
	skinDIYConfig             = skins.SkinDIYConfig
	SkinDIYProfile            = skins.SkinDIYProfile
	skinPersistedState        = skins.SkinPersistedState
	agThemeCommunityItemDTO   = skins.AgThemeCommunityItemDTO
	agThemeInstalledPluginDTO = skins.AgThemeInstalledPluginDTO
	templateContrastReport    = skins.TemplateContrastReport
	wallpaperPresetDTO        = skins.WallpaperPresetDTO
	workshopItemDTO           = skins.WorkshopItemDTO
)

func ensureSkinsConfigured() {
	ensurePlatformsConfigured()
	ensureMemoryConfigured()
	skinsConfigureOnce.Do(func() {
		skins.Configure(runtimeHost, skins.Deps{
			ListCustomMascots: func() []skins.CustomMascotSummary {
				list := loadLocalCustomMascots()
				out := make([]skins.CustomMascotSummary, 0, len(list))
				for _, cm := range list {
					out = append(out, skins.CustomMascotSummary{
						ID:        cm.ID,
						Name:      cm.Name,
						RoleTitle: cm.RoleTitle,
						Accent:    cm.Accent,
						Greeting:  cm.Greeting,
					})
				}
				return out
			},
			SyncPetOverlayWithDIY: func(diy skins.SkinDIYConfig) {
				syncPetOverlayWithDIY(diy)
			},
		})
	})
}

func appendUniqueString(list []string, item string) []string {
	return skins.AppendUniqueString(list, item)
}
func firstNonEmptyStr(vals ...string) string { return skins.FirstNonEmptyStr(vals...) }
func findCraftSkinPack(id string) (craftSkinPack, bool) {
	return skins.FindCraftSkinPack(id)
}
func GetSquadHeroMeta(heroID string) (skins.SquadHeroMeta, bool) {
	return skins.GetSquadHeroMeta(heroID)
}
func ResolveEffectiveSplashHero(hero string, roster []string) string {
	return skins.ResolveEffectiveSplashHero(hero, roster)
}
func defaultSkinDIYConfig() skinDIYConfig { return skins.DefaultSkinDIYConfig() }
func normalizeSkinDIYConfig(in skinDIYConfig) skinDIYConfig {
	return skins.NormalizeSkinDIYConfig(in)
}
func NormalizeSkinDIYProfile(p SkinDIYProfile) SkinDIYProfile {
	return skins.NormalizeSkinDIYProfile(p)
}
func loadSkinDIYConfig() skinDIYConfig {
	ensureSkinsConfigured()
	return skins.LoadSkinDIYConfig()
}
func LoadSkinDIYProfile() SkinDIYProfile {
	ensureSkinsConfigured()
	return skins.LoadSkinDIYProfile()
}
func saveSkinDIYConfig(diy skinDIYConfig) (skinDIYConfig, error) {
	ensureSkinsConfigured()
	return skins.SaveSkinDIYConfig(diy)
}
func SaveSkinDIYProfile(p SkinDIYProfile) (SkinDIYProfile, error) {
	ensureSkinsConfigured()
	return skins.SaveSkinDIYProfile(p)
}
func loadSkinPersistedState() skinPersistedState {
	ensureSkinsConfigured()
	return skins.LoadSkinPersistedState()
}
func loadSkinBackupManifest() skins.SkinBackupManifest {
	ensureSkinsConfigured()
	return skins.LoadSkinBackupManifest()
}
func skinDataRootDir() string {
	ensureSkinsConfigured()
	return skins.SkinDataRootDir()
}
func skinDIYFilePath() string {
	ensureSkinsConfigured()
	return skins.SkinDIYFilePath()
}
func skinStateFilePath() string {
	ensureSkinsConfigured()
	return skins.SkinStateFilePath()
}
func agNativeThemePluginDir() string {
	ensureSkinsConfigured()
	return skins.AgNativeThemePluginDir()
}
func agThemeUserConfigPath() string {
	ensureSkinsConfigured()
	return skins.AgThemeUserConfigPath()
}
func editorWallpaperCSSPath(targetID string) string {
	ensureSkinsConfigured()
	return skins.EditorWallpaperCSSPath(targetID)
}
func allSkinScopeSet() skins.SkinScopeSet       { return skins.AllSkinScopeSet() }
func parseSkinScopes(raw []string) skins.SkinScopeSet { return skins.ParseSkinScopes(raw) }
func hasCanonicalAppliedScope(m map[string]bool) bool { return skins.HasCanonicalAppliedScope(m) }
func buildSkinApplyReceipt(applied, skipped []string, agPresetLabel string, agDisabled bool) []skins.SkinReceiptItem {
	return skins.BuildSkinApplyReceipt(applied, skipped, agPresetLabel, agDisabled)
}
func builtinCraftSuites() []skins.CraftSuiteDTO      { return skins.BuiltinCraftSuites() }
func builtinFeaturedWorkshopItems() []workshopItemDTO { return skins.BuiltinFeaturedWorkshopItems() }
func builtinWallpaperPresets() []wallpaperPresetDTO  { return skins.BuiltinWallpaperPresets() }
func buildOhlaoChatBackdropSVG(pack craftSkinPack, style string) string {
	return skins.BuildOhlaoChatBackdropSVG(pack, style)
}
func buildOhlaoChatColumnSVGWithTemplate(pack craftSkinPack, style, badgeCode, badgeLabel string) string {
	return skins.BuildOhlaoChatColumnSVGWithTemplate(pack, style, badgeCode, badgeLabel)
}
func ensureBuiltinWallpaperPNG(presetID string) (string, error) {
	ensureSkinsConfigured()
	return skins.EnsureBuiltinWallpaperPNG(presetID)
}
func collectSkinsTargetsState() []skins.SkinTargetStatus {
	ensureSkinsConfigured()
	return skins.CollectSkinsTargetsState()
}
func executeSkinsApply(packID string, rawTargets []string, includeElectron bool) (map[string]any, int) {
	ensureSkinsConfigured()
	return skins.ExecuteSkinsApply(packID, rawTargets, includeElectron)
}
func executeSkinsRestore(rawTargets []string) map[string]any {
	ensureSkinsConfigured()
	return skins.ExecuteSkinsRestore(rawTargets)
}
func SyncSkinPromptEngine(basePack craftSkinPack, diy SkinDIYProfile) (string, error) {
	ensureSkinsConfigured()
	return skins.SyncSkinPromptEngine(basePack, diy)
}
func RestoreSkinPromptEngines() ([]string, error) {
	ensureSkinsConfigured()
	return skins.RestoreSkinPromptEngines()
}
func resolvePromptTargetPath(engine string) (string, error) {
	ensureSkinsConfigured()
	return skins.ResolvePromptTargetPath(engine)
}
func validateSafePromptPath(rawPath string, allowedExts ...string) (string, error) {
	ensureSkinsConfigured()
	return skins.ValidateSafePromptPath(rawPath, allowedExts...)
}
func syncAntigravityNativeThemePlugin(pack craftSkinPack, diy skinDIYConfig, scopes skins.SkinScopeSet) error {
	ensureSkinsConfigured()
	return skins.SyncAntigravityNativeThemePlugin(pack, diy, scopes)
}
func installAGThemeFromZipBytes(archiveBytes []byte, preferredID string, localizeZH bool) (skins.AgThemeImportResult, error) {
	ensureSkinsConfigured()
	return skins.InstallAGThemeFromZipBytes(archiveBytes, preferredID, localizeZH)
}
func scanInstalledAGThemePlugins() []agThemeInstalledPluginDTO {
	ensureSkinsConfigured()
	return skins.ScanInstalledAGThemePlugins()
}
func isAllowedAGRemoteCoverURL(raw string) bool { return skins.IsAllowedAGRemoteCoverURL(raw) }
func isAllowedAGThemeRemoteURL(raw string) bool { return skins.IsAllowedAGThemeRemoteURL(raw) }
func isAllowedWorkshopURL(rawURL string) bool {
	ensureSkinsConfigured()
	return skins.IsAllowedWorkshopURL(rawURL)
}
func remoteCoverFallbackURL(u string) string { return skins.RemoteCoverFallbackURL(u) }
func resolveGitHubThemeRepoArchiveURLs(raw string) ([]string, string, bool, error) {
	return skins.ResolveGitHubThemeRepoArchiveURLs(raw)
}
func sanitizeAGPluginID(raw string) string       { return skins.SanitizeAGPluginID(raw) }
func sanitizeSkinCustomCSS(raw string) string    { return skins.SanitizeSkinCustomCSS(raw) }
func sanitizeSkinHexColor(raw string) string     { return skins.SanitizeSkinHexColor(raw) }
func sanitizeSkinMascotMember(raw string) string { return skins.SanitizeSkinMascotMember(raw) }
func sanitizeSkinSplashMediaURL(raw string) string {
	return skins.SanitizeSkinSplashMediaURL(raw)
}
func sanitizeSkinWallpaperURL(raw string) string { return skins.SanitizeSkinWallpaperURL(raw) }
func validateAGThemeSVGBytes(raw []byte, relPath string) error {
	return skins.ValidateAGThemeSVGBytes(raw, relPath)
}
func skinJSONCGetStringField(content, key string) (string, bool) {
	return skins.SkinJSONCGetStringField(content, key)
}
func skinJSONCSetField(content, key string, val any, defaultIndent string) (string, error) {
	return skins.SkinJSONCSetField(content, key, val, defaultIndent)
}
func skinComputeASARIntegrity(data []byte) map[string]any {
	return skins.SkinComputeASARIntegrity(data)
}
func skinProbeElectronTarget(kind string) skins.SkinElectronProbe {
	ensureSkinsConfigured()
	return skins.SkinProbeElectronTarget(kind)
}
func skinReadASARHeader(f *os.File) (map[string]any, int64, int64, error) {
	return skins.SkinReadASARHeader(f)
}
func skinReadPatchedCSSFromASAR(asarPath string) (string, error) {
	return skins.SkinReadPatchedCSSFromASAR(asarPath)
}
func setAGThemeTestHooks(httpFn func(time.Duration) *http.Client, regURLsFn func() []string) func() {
	return skins.SetAGThemeTestHooks(httpFn, regURLsFn)
}
func setSkinLookPathForTest(fn func(string) (string, error)) func() {
	return skins.SetSkinLookPathForTest(fn)
}
func setSkinPickFileForTest(fn func(string) (string, error)) func() {
	return skins.SetSkinPickFileForTest(fn)
}
func setSkinProcessCheckerForTest(fn func(string) bool) func() {
	return skins.SetSkinProcessCheckerForTest(fn)
}
func setWorkshopOriginsForTest(origins []string, allowLoopback bool) func() {
	return skins.SetWorkshopOriginsForTest(origins, allowLoopback)
}
func cliSkin(args []string) int {
	ensureSkinsConfigured()
	return skins.CliSkin(args)
}

func apiSettingsSponsor(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSettingsSponsor(w, r)
}
func apiSettingsWorkshopURL(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSettingsWorkshopURL(w, r)
}
func apiSkinsState(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsState(w, r)
}
func apiSkinsApply(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsApply(w, r)
}
func apiSkinsRestore(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsRestore(w, r)
}
func apiSkinsDIYGet(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsDIYGet(w, r)
}
func apiSkinsDIYApply(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsDIYApply(w, r)
}
func apiSkinsPickFile(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsPickFile(w, r)
}
func apiSkinsUploadMedia(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsUploadMedia(w, r)
}
func apiSkinsWallpaperPreview(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsWallpaperPreview(w, r)
}
func apiSkinsTemplatePreviewSVG(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsTemplatePreviewSVG(w, r)
}
func apiSkinsTemplateExtractPalette(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsTemplateExtractPalette(w, r)
}
func apiSkinsTemplateApply(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsTemplateApply(w, r)
}
func apiSkinsAGThemeCatalog(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsAGThemeCatalog(w, r)
}
func apiSkinsAGThemeAsset(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsAGThemeAsset(w, r)
}
func apiSkinsAGThemeRemoteCover(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsAGThemeRemoteCover(w, r)
}
func apiSkinsAGThemeImport(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsAGThemeImport(w, r)
}
func apiSkinsAGThemeInstallRemote(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsAGThemeInstallRemote(w, r)
}
func apiSkinsAGThemeActivate(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsAGThemeActivate(w, r)
}
func apiSkinsAGThemeUninstall(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsAGThemeUninstall(w, r)
}
func apiSkinsAGThemeExport(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsAGThemeExport(w, r)
}
func apiSkinsAGThemeSyncPalette(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleSkinsAGThemeSyncPalette(w, r)
}
func apiWorkshopItems(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleWorkshopItems(w, r)
}
func apiWorkshopInstall(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleWorkshopInstall(w, r)
}
func apiWorkshopUninstall(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleWorkshopUninstall(w, r)
}
func apiWorkshopPublish(w http.ResponseWriter, r *http.Request) {
	ensureSkinsConfigured()
	skins.HandleWorkshopPublish(w, r)
}
