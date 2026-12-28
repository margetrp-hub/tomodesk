package runtime

import (
	"net/http"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/cockpit"
)

// Thin adapter delegating Doctor self-healing scanner, preview, apply, undo, and CLI fix
// to internal/features/cockpit.

const (
	healCatDeadProxy     = cockpit.HealCatDeadProxy
	healCatEnvConflict   = cockpit.HealCatEnvConflict
	healCatJSONSyntaxBOM = cockpit.HealCatJSONSyntaxBOM
	healCatPSUTF8Guard   = cockpit.HealCatPSUTF8Guard
	healCatStaleHook     = cockpit.HealCatStaleHook
)

var doctorHealMu = &cockpit.DoctorHealMu

type (
	doctorHealCategory    = cockpit.DoctorHealCategory
	doctorHealIssue       = cockpit.DoctorHealIssue
	doctorUserEnvProvider = cockpit.DoctorUserEnvProvider
)

func isRunningUnderGoTest() bool { return textutil.IsRunningUnderGoTest() }

func doctorHealRootDir() string {
	ensureCockpitConfigured()
	return cockpit.DoctorHealRootDir()
}
func defaultDoctorEnvProvider() doctorUserEnvProvider {
	ensureCockpitConfigured()
	return cockpit.DefaultDoctorEnvProvider()
}
func newWindowsHKCUEnvProvider(
	queryHKCU func(name string) (string, bool),
	deleteHKCU func(name string) error,
	setHKCU func(name, val string) error,
) doctorUserEnvProvider {
	return cockpit.NewWindowsHKCUEnvProvider(queryHKCU, deleteHKCU, setHKCU)
}
func scanDoctorHealIssues() []doctorHealIssue {
	ensureCockpitConfigured()
	return cockpit.ScanDoctorHealIssues()
}
func scanEnvConflictHealIssues(envProv doctorUserEnvProvider) []doctorHealIssue {
	ensureCockpitConfigured()
	return cockpit.ScanEnvConflictHealIssues(envProv)
}
func applyDoctorHealIssues(selectedIDs, selectedCategories []string) ([]doctorHealIssue, []string, string, []doctorHealIssue) {
	ensureCockpitConfigured()
	return cockpit.ApplyDoctorHealIssues(selectedIDs, selectedCategories)
}
func undoDoctorHealJournal(undoToken string) ([]string, []string, error) {
	ensureCockpitConfigured()
	return cockpit.UndoDoctorHealJournal(undoToken)
}
func buildPowerShellUTF8Block() string { return cockpit.BuildPowerShellUTF8Block() }
func hasPowerShellUTF8Protection(content string) bool {
	return cockpit.HasPowerShellUTF8Protection(content)
}
func mergePowerShellUTF8Content(existing string, enable bool) (string, bool) {
	return cockpit.MergePowerShellUTF8Content(existing, enable)
}
func resolvePowerShellProfileForHeal() string {
	ensureCockpitConfigured()
	return cockpit.ResolvePowerShellProfileForHeal()
}
func runDoctorFixCLI(dryRun, jsonOut bool) int {
	ensureCockpitConfigured()
	return cockpit.RunDoctorFixCLI(dryRun, jsonOut)
}

func apiDoctorHealPreview(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleDoctorHealPreview(w, r)
}
func apiDoctorHealApply(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleDoctorHealApply(w, r)
}
func apiDoctorHealUndo(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleDoctorHealUndo(w, r)
}

// Doctor wizard (stage 2): 136-item grouped diagnosis, batch fix and
// redacted report export. Same session-token auth list as heal
// (GET paths in apiGetOnlyPaths, fix is default POST).
func apiDoctorWizard(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleDoctorWizard(w, r)
}
func apiDoctorWizardFix(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleDoctorWizardFix(w, r)
}
func apiDoctorReport(w http.ResponseWriter, r *http.Request) {
	ensureCockpitConfigured()
	cockpit.HandleDoctorReport(w, r)
}
