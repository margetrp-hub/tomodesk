package runtime

import (
	"net/http"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/features/cockpit"
)

// Thin adapter delegating cockpit overview, snapshots, hotkey, tray billing alerts,
// Codex tuning, and skill sync to internal/features/cockpit.

const maxCockpitSnapshots = cockpit.MaxCockpitSnapshots

var (
	cockpitConfigureOnce sync.Once
	cockpitSnapMu        = &cockpit.CockpitSnapMu
)

type (
	cockpitClientMatrixItem = cockpit.CockpitClientMatrixItem
	cockpitContextHint      = cockpit.CockpitContextHint
	cockpitKeyMatrixItem    = cockpit.CockpitKeyMatrixItem
	cockpitKeySummary       = cockpit.CockpitKeySummary
	cockpitSnapshotView     = cockpit.CockpitSnapshotView
	hotkeyStatePayload      = cockpit.HotkeyStatePayload
	trayAlertTracker        = cockpit.TrayAlertTracker
)

func ensureCockpitConfigured() {
	ensurePlatformsConfigured()
	ensureAddonsConfigured()
	ensureMemoryConfigured()
	ensureSkinsConfigured()
	cockpitConfigureOnce.Do(func() {
		cockpit.Configure(runtimeHost, cockpit.Deps{
			ApplyGlobalHotkey:                    platformApplyGlobalHotkey,
			HotkeyStatus:                         platformHotkeyStatus,
			StopGlobalHotkey:                     platformStopGlobalHotkey,
			NotifyTrayBalloon:                    notifyTrayBalloon,
			ApplyConfigDefaultsWithOfficialMerge: applyConfigDefaultsWithOfficialMerge,
			InvalidateInsightsBillingCache:       invalidateInsightsBillingCache,
		})
	})
}

func collectCockpitKeyMatrix(skipBilling bool) ([]cockpitKeyMatrixItem, cockpitKeySummary, string, string) {
	ensureCockpitConfigured()
	return cockpit.CollectCockpitKeyMatrix(skipBilling)
}
func createCockpitSnapshot(note string) (cockpitSnapshotView, []cockpitSnapshotView, error) {
	ensureCockpitConfigured()
	return cockpit.CreateCockpitSnapshot(note)
}
func deleteCockpitSnapshotWithUndo(id string) (string, cockpitSnapshotView, []cockpitSnapshotView, error) {
	ensureCockpitConfigured()
	return cockpit.DeleteCockpitSnapshotWithUndo(id)
}
func listCockpitSnapshots() []cockpitSnapshotView {
	ensureCockpitConfigured()
	return cockpit.ListCockpitSnapshots()
}
func reloadSettingsSafeFromDisk() {
	ensureCockpitConfigured()
	cockpit.ReloadSettingsSafeFromDisk()
}
func scanCockpitClientMatrix() []cockpitClientMatrixItem {
	ensureCockpitConfigured()
	return cockpit.ScanCockpitClientMatrix()
}
func readCodexTuneState() cockpit.CockpitCodexTuneState {
	ensureCockpitConfigured()
	return cockpit.ReadCodexTuneState()
}
func evaluateTrayBillingAlert(keyID, keyLabel string, bill billingSummary, tracker *trayAlertTracker) (bool, string, string) {
	return cockpit.EvaluateTrayBillingAlert(keyID, keyLabel, bill, tracker)
}
func hotkeyPrefsFilePath() string {
	ensureCockpitConfigured()
	return cockpit.HotkeyPrefsFilePath()
}
func startGlobalHotkey() {
	ensureCockpitConfigured()
	cockpit.StartGlobalHotkey()
}
func stopGlobalHotkey() {
	ensureCockpitConfigured()
	cockpit.StopGlobalHotkey()
}
func startTrayAlertLoop() {
	ensureCockpitConfigured()
	cockpit.StartTrayAlertLoop()
}

func apiCockpitOverview(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleCockpitOverview(w, r)
}
func apiCockpitSnapshotCreate(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleCockpitSnapshotCreate(w, r)
}
func apiCockpitSnapshotRestore(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleCockpitSnapshotRestore(w, r)
}
func apiCockpitSnapshotDelete(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleCockpitSnapshotDelete(w, r)
}
func apiCockpitSnapshotUndo(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleCockpitSnapshotUndo(w, r)
}
func apiCockpitSyncSkill(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleCockpitSyncSkill(w, r)
}
func apiCockpitCodexTune(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleCockpitCodexTune(w, r)
}
func apiHotkeyState(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleHotkeyState(w, r)
}
func apiHotkeyToggle(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleHotkeyToggle(w, r)
}
