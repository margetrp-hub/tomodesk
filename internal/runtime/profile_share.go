package runtime

import (
	"net/http"
	neturl "net/url"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/features/cockpit"
)

// Thin adapter delegating zero-secret profile export, import, diff, and undo
// to internal/features/cockpit.

const ohlaoProfileSchemaV1 = cockpit.OhlaoProfileSchemaV1

var (
	profileImportMu    = &cockpit.ProfileImportMu
	gateSkTokenRe      = cockpit.GateSkTokenRe
	gateBearerRe       = cockpit.GateBearerRe
	gateBasicAuthURLRe = cockpit.GateBasicAuthURLRe
	safeModelIdentRe   = cockpit.SafeModelIdentRe
)

type (
	ohlaoSharedProfile      = cockpit.OhlaoSharedProfile
	profileImportUndoRecord = cockpit.ProfileImportUndoRecord
)

func profileUndoStashesDir() string {
	ensureCockpitConfigured()
	return cockpit.ProfileUndoStashesDir()
}
func loadAndPruneProfileUndoRecordsLocked(now time.Time) []profileImportUndoRecord {
	ensureCockpitConfigured()
	return cockpit.LoadAndPruneProfileUndoRecordsLocked(now)
}
func readCurrentDIYAsMap() map[string]any {
	ensureCockpitConfigured()
	return cockpit.ReadCurrentDIYAsMap()
}
func readCurrentSkinPersisted() (string, bool) {
	ensureCockpitConfigured()
	return cockpit.ReadCurrentSkinPersisted()
}
func buildExportProfileBundle(name, description string) (ohlaoSharedProfile, []byte, error) {
	ensureCockpitConfigured()
	return cockpit.BuildExportProfileBundle(name, description)
}
func verifyZeroSecretsGate(rawJSON []byte) error {
	return cockpit.VerifyZeroSecretsGate(rawJSON)
}
func validateWhitelistedProfileURL(rawURL string) (*neturl.URL, error) {
	return cockpit.ValidateWhitelistedProfileURL(rawURL)
}
func decodeBase64ProfileData(encoded string) ([]byte, error) {
	return cockpit.DecodeBase64ProfileData(encoded)
}
func parseOhlaoProfileDocument(profileBytes []byte) (ohlaoSharedProfile, error) {
	return cockpit.ParseOhlaoProfileDocument(profileBytes)
}
func resolveIncomingProfileBytes(rawBody []byte) (ohlaoSharedProfile, bool, error) {
	ensureCockpitConfigured()
	return cockpit.ResolveIncomingProfileBytes(rawBody)
}
func computeProfileImportDiff(prof ohlaoSharedProfile) ([]cockpit.ProfileImportDiffItem, []cockpit.ProfileMCPChecklistItem) {
	ensureCockpitConfigured()
	return cockpit.ComputeProfileImportDiff(prof)
}
func applySharedProfileNow(prof ohlaoSharedProfile) ([]string, string, string, error) {
	ensureCockpitConfigured()
	return cockpit.ApplySharedProfileNow(prof)
}
func undoProfileImport(undoToken string) (string, error) {
	ensureCockpitConfigured()
	return cockpit.UndoProfileImport(undoToken)
}

func apiProfileExport(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleProfileExport(w, r)
}
func apiProfileImport(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleProfileImport(w, r)
}
func apiProfileImportUndo(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleProfileImportUndo(w, r)
}
