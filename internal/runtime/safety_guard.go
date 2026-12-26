package runtime

import (
	"net/http"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/features/safetyguard"
)

const (
	safetyGuardMarkerStart = safetyguard.MarkerStart
	safetyGuardMarkerEnd   = safetyguard.MarkerEnd
	safetyGuardHookTag     = safetyguard.HookTag
)

type (
	safetyGuardRuleDef     = safetyguard.RuleDef
	safetyGuardConfig      = safetyguard.Config
	safetyGuardCheckResult = safetyguard.CheckResult
	safetyGuardEvent       = safetyguard.Event
)

var (
	builtinSafetyGuardRules = safetyguard.BuiltinRules

	safetyGuardSvcOnce sync.Once
	safetyGuardSvc     *safetyguard.Service
)

func getSafetyGuardService() *safetyguard.Service {
	safetyGuardSvcOnce.Do(func() {
		safetyGuardSvc = safetyguard.NewService(runtimeHost, safetyguard.Deps{
			ClaudeSettingsPath:       claudeSettingsPath,
			CodexAgentsRulesPath:     codexAgentsRulesPath,
			GeminiRehydrateRulesPath: geminiRehydrateRulesPath,
			ResolveCLIExePath:        resolveOhlaoCLIExePath,
			EnsureBackup:             ensureMCPConfigBackup,
		})
	})
	return safetyGuardSvc
}

func safetyGuardConfigPath() string                         { return getSafetyGuardService().ConfigPath() }
func safetyGuardEventsPath() string                         { return getSafetyGuardService().EventsPath() }
func cliGuard(args []string) int                            { return getSafetyGuardService().RunCLIGuard(args) }
func apiGuardState(w http.ResponseWriter, r *http.Request)  { getSafetyGuardService().HandleState(w, r) }
func apiGuardToggle(w http.ResponseWriter, r *http.Request) { getSafetyGuardService().HandleToggle(w, r) }
func apiGuardConfig(w http.ResponseWriter, r *http.Request) { getSafetyGuardService().HandleConfig(w, r) }
func apiGuardTest(w http.ResponseWriter, r *http.Request)   { getSafetyGuardService().HandleTest(w, r) }
