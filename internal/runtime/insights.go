package runtime

import (
	"net/http"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/features/insights"
)

type (
	insightsQueryOpts         = insights.QueryOpts
	insightsHandoffOpts       = insights.HandoffOpts
	insightsSessionDetailOpts = insights.SessionDetailOpts
)

var (
	onInsightsCacheDropHook func(source, sessionID, title string, dropCount int)

	insightsSvcOnce sync.Once
	insightsSvc     *insights.Service
)

func getInsightsService() *insights.Service {
	insightsSvcOnce.Do(func() {
		insightsSvc = insights.NewService(runtimeHost, insights.Deps{
			OnCacheDrop: func(source, sessionID, title string, dropCount int) {
				if onInsightsCacheDropHook != nil {
					onInsightsCacheDropHook(source, sessionID, title, dropCount)
				}
			},
		})
	})
	return insightsSvc
}

func stopInsightsWorker()                           { getInsightsService().StopWorker() }
func ensureInsightsRuntimeScript() (string, error) { return getInsightsService().EnsureRuntimeScript() }
func callInsightsWorkerAction(nodePath, scriptPath, action string, opts any) (map[string]any, error) {
	return getInsightsService().CallWorkerAction(nodePath, scriptPath, action, opts)
}
func invalidateInsightsBillingCache()               { getInsightsService().InvalidateBillingCache() }
func configuredExtraSessionDirs() []string          { return getInsightsService().ConfiguredExtraSessionDirs() }
func queryContextInsights(o insightsQueryOpts) (map[string]any, int) {
	return getInsightsService().QueryInsights(o)
}
func queryInsightsSession(source, sessID, customHome string) (map[string]any, int) {
	return getInsightsService().QuerySession(source, sessID, customHome)
}
func formatSessionDetailAsMarkdown(detail map[string]any, fallbackSource, fallbackID string) (string, string) {
	return insights.FormatSessionDetailAsMarkdown(detail, fallbackSource, fallbackID)
}

func apiInsights(w http.ResponseWriter, r *http.Request)         { getInsightsService().HandleInsights(w, r) }
func apiInsightsSources(w http.ResponseWriter, r *http.Request)  { getInsightsService().HandleSources(w, r) }
func apiInsightsOpenCwd(w http.ResponseWriter, r *http.Request)  { getInsightsService().HandleOpenCwd(w, r) }
func apiInsightsHandoff(w http.ResponseWriter, r *http.Request)  { getInsightsService().HandleHandoff(w, r) }
func apiInsightsSession(w http.ResponseWriter, r *http.Request)  { getInsightsService().HandleSession(w, r) }
func apiInsightsExportMD(w http.ResponseWriter, r *http.Request) { getInsightsService().HandleExportMD(w, r) }
