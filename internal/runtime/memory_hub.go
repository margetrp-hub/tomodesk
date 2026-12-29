package runtime

import (
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/features/memory"
)

const (
	memoryRuleMarkerStart = memory.MemoryRuleMarkerStart
)

type (
	memoryRulePreset          = memory.MemoryRulePreset
	memoryRuleTargetInfo      = memory.MemoryRuleTargetInfo
	memoryGraphEntity         = memory.MemoryGraphEntity
	memoryGraphRelation       = memory.MemoryGraphRelation
	memoryMCPEngineStatus     = memory.MemoryMCPEngineStatus
	nativeMemoryClientSummary = memory.NativeMemoryClientSummary
	nativeMemoryFileItem      = memory.NativeMemoryFileItem
)

var (
	memoryHubMu   = &memory.MemoryHubMu
	memoryCfgOnce sync.Once
)

func ensureMemoryConfigured() {
	ensureAddonsConfigured()
	memoryCfgOnce.Do(func() {
		memory.Configure(runtimeHost, memory.Deps{
			DetectPlatformInstalled:    detectPlatformInstalled,
			ConfiguredExtraSessionDirs: configuredExtraSessionDirs,
			BillingFetcher: func(ep, key string) billingSummary {
				return statuslineBillingFetcher(ep, key)
			},
			ExeResolver: func() (string, error) {
				return statuslineExeResolver()
			},
			ResolveTranslateCredentials: resolveMemoryTranslateCredentials,
		})
	})
}

func resolveMemoryTranslateCredentials() []memory.TranslateCredential {
	setMu.Lock()
	curID := strings.TrimSpace(cfg.CurrentID)
	keysCopy := append([]keyEntry(nil), cfg.Keys...)
	setMu.Unlock()

	seen := map[string]bool{}
	out := make([]memory.TranslateCredential, 0, len(keysCopy))
	addEntry := func(k keyEntry) {
		apiKey := strings.TrimSpace(k.Key)
		if apiKey == "" {
			return
		}
		ep := strings.TrimSpace(endpointForKeyEntry(k))
		if ep == "" {
			return
		}
		dedupKey := ep + "|" + apiKey
		if seen[dedupKey] {
			return
		}
		seen[dedupKey] = true
		proto := strings.TrimSpace(k.Protocol)
		if proto == "" && strings.EqualFold(strings.TrimSpace(k.GroupPlatform), "anthropic") {
			proto = "anthropic"
		}
		out = append(out, memory.TranslateCredential{
			BaseURL:  ep,
			APIKey:   apiKey,
			Protocol: proto,
			Model:    strings.TrimSpace(k.Model),
		})
	}

	if curID != "" {
		for _, k := range keysCopy {
			if k.ID == curID {
				addEntry(k)
				break
			}
		}
	}
	for _, k := range keysCopy {
		if strings.TrimSpace(k.Model) != "" {
			addEntry(k)
		}
	}
	for _, k := range keysCopy {
		addEntry(k)
	}
	return out
}

func collectMemoryRuleTargets() []memoryRuleTargetInfo {
	ensureMemoryConfigured()
	return memory.CollectMemoryRuleTargets()
}
func collectNativeMemoryFiles() ([]nativeMemoryClientSummary, []nativeMemoryFileItem) {
	ensureMemoryConfigured()
	return memory.CollectNativeMemoryFiles()
}
func sharedMemoryGraphFilePath() string {
	ensureMemoryConfigured()
	return memory.SharedMemoryGraphFilePath()
}
func readSharedMemoryGraphDoc() ([]memoryGraphEntity, []memoryGraphRelation, int64, bool) {
	ensureMemoryConfigured()
	return memory.ReadSharedMemoryGraphDoc()
}
func writeSharedMemoryGraphDoc(entities []memoryGraphEntity, relations []memoryGraphRelation) error {
	ensureMemoryConfigured()
	return memory.WriteSharedMemoryGraphDoc(entities, relations)
}
func isSymlinkOrReparse(info os.FileInfo) bool { return memory.IsSymlinkOrReparse(info) }
func scanMemoryHealthCandidates() ([]memory.HealthItem, []memory.CleanCandidate, []memory.HealthClientSummary) {
	ensureMemoryConfigured()
	return memory.ScanMemoryHealthCandidates()
}
func cleanMemoryHealthCandidatesSafe(categories, clients []string) (int, int64) {
	ensureMemoryConfigured()
	return memory.CleanMemoryHealthCandidatesSafe(categories, clients)
}

func apiMemoryRulesState(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryRulesState(w, r)
}
func apiMemoryRulesRead(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryRulesRead(w, r)
}
func apiMemoryRulesSave(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryRulesSave(w, r)
}
func apiMemoryRulesWriteTarget(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryRulesWriteTarget(w, r)
}
func apiMemoryRulesSync(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryRulesSync(w, r)
}
func apiMemoryRulesDelete(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryRulesDelete(w, r)
}
func apiMemoryRulesOpen(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryRulesOpen(w, r)
}
func apiMemoryMCPStatus(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryMCPStatus(w, r)
}
func apiMemoryMCPToggle(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryMCPToggle(w, r)
}
func apiMemoryGraphRead(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryGraphRead(w, r)
}
func apiMemoryGraphAdd(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryGraphAdd(w, r)
}
func apiMemoryGraphDelete(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryGraphDelete(w, r)
}
func apiMemoryGraphOpen(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryGraphOpen(w, r)
}
func apiMemoryNativeList(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryNativeList(w, r)
}
func apiMemoryNativeRead(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryNativeRead(w, r)
}
func apiMemoryNativeOpen(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryNativeOpen(w, r)
}
func apiMemoryHealth(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryHealth(w, r)
}
func apiMemoryClean(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryClean(w, r)
}
func apiMemoryVaultList(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryVaultList(w, r)
}
func apiMemoryVaultSave(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryVaultSave(w, r)
}
func apiMemoryVaultDelete(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryVaultDelete(w, r)
}
func apiMemoryVaultDistill(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryVaultDistill(w, r)
}
func apiMemoryVaultSyncPinned(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryVaultSyncPinned(w, r)
}
func apiMemoryVaultOpen(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryVaultOpen(w, r)
}
func apiMemoryVaultTranslate(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleMemoryVaultTranslate(w, r)
}
