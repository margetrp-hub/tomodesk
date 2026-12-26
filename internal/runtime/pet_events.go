package runtime

import (
	"net/http"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/features/pet"
)

// Thin adapter delegating mascot events, SSE stream, sound synthesizer, CLI banner/notify,
// custom mascots, and Windows transparent desktop pet overlay to internal/features/pet.

const maxPetEventsHistory = pet.MaxPetEventsHistory

var (
	petConfigureOnce       sync.Once
	supportedPetEventKinds = pet.SupportedPetEventKinds
)

type (
	petEventRecord           = pet.PetEventRecord
	localBannerSoundDIYPrefs = pet.LocalBannerSoundDIYPrefs
	customMascotMeta         = pet.CustomMascotMeta
)

func ensurePetConfigured() {
	ensureSkinsConfigured()
	ensureMemoryConfigured()
	petConfigureOnce.Do(func() {
		pet.Configure(runtimeHost)
	})
}

func EmitPetEvent(kind, title, message string, meta map[string]any) petEventRecord {
	ensurePetConfigured()
	return pet.EmitPetEvent(kind, title, message, meta)
}
func PlayOHLAOSound(pack, event string) bool {
	ensurePetConfigured()
	return pet.PlayOHLAOSound(pack, event)
}
func synthesizeOHLAOSoundWAV(pack, event string) []byte {
	return pet.SynthesizeOHLAOSoundWAV(pack, event)
}
func shouldUseBannerColor(forcePlain bool) bool {
	return pet.ShouldUseBannerColor(forcePlain)
}
func formatOHLAOBanner(prefs localBannerSoundDIYPrefs, useColor bool) string {
	ensurePetConfigured()
	return pet.FormatOHLAOBanner(prefs, useColor)
}
func runBannerCLI() int {
	ensurePetConfigured()
	return pet.RunBannerCLI()
}
func cliBanner(args []string) int {
	ensurePetConfigured()
	return pet.CliBanner(args)
}
func runNotifyCLI(event, title, detail string) int {
	ensurePetConfigured()
	return pet.RunNotifyCLI(event, title, detail)
}
func cliNotify(args []string) int {
	ensurePetConfigured()
	return pet.CliNotify(args)
}
func petEventsLogPath() string {
	ensurePetConfigured()
	return pet.PetEventsLogPath()
}
func loadLocalCustomMascots() []customMascotMeta {
	ensurePetConfigured()
	return pet.LoadLocalCustomMascots()
}
func setActiveServerAddrForPetOverlay(addr string) {
	ensurePetConfigured()
	pet.SetActiveServerAddrForPetOverlay(addr)
}
func stopPetOverlayProcess() {
	ensurePetConfigured()
	pet.StopPetOverlayProcess()
}
func syncPetOverlayWithDIY(diy skinDIYConfig) {
	ensurePetConfigured()
	pet.SyncPetOverlayWithDIY(diy)
}
func tryRunPetOverlayMode(args []string) bool {
	ensurePetConfigured()
	return pet.TryRunPetOverlayMode(args)
}

func apiPetStatus(w http.ResponseWriter, r *http.Request) {
	ensurePetConfigured()
	pet.HandlePetStatus(w, r)
}
func apiPetEmit(w http.ResponseWriter, r *http.Request) {
	ensurePetConfigured()
	pet.HandlePetEmit(w, r)
}
func apiPetEventsSSE(w http.ResponseWriter, r *http.Request) {
	ensurePetConfigured()
	pet.HandlePetEventsSSE(w, r)
}
func apiPetCustomMascot(w http.ResponseWriter, r *http.Request) {
	ensurePetConfigured()
	pet.HandlePetCustomMascot(w, r)
}
func apiPetMascotPack(w http.ResponseWriter, r *http.Request) {
	ensurePetConfigured()
	pet.HandlePetMascotPack(w, r)
}
func apiPetVideo(w http.ResponseWriter, r *http.Request) {
	ensurePetConfigured()
	pet.HandlePetVideo(w, r)
}
func apiSkinsSplashVideo(w http.ResponseWriter, r *http.Request) {
	ensurePetConfigured()
	pet.HandleSkinsSplashVideo(w, r)
}
func apiSkinsSplashVideos(w http.ResponseWriter, r *http.Request) {
	ensurePetConfigured()
	pet.HandleSkinsSplashVideos(w, r)
}
