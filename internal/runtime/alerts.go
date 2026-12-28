package runtime

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/features/alerts"
	"github.com/margetrp-hub/tomodesk/internal/features/insights"
)

// Thin wiring for the stage-2 alerts / notification center
// (internal/features/alerts): route registration plus the periodic
// evaluation loop. The core never talks to the Tauri shell directly —
// new notifications surface through GET /api/alerts and the frontend
// polls unread changes to raise shell_notify (or a toast outside the
// shell). See frontend NotificationCenter.

var (
	alertsSvcOnce sync.Once
	alertsSvc     *alerts.Service
)

// insightsLocalUsageCache memoizes the insights worker scan: QueryInsights
// spawns/queries the Node worker, and both /api/usage/summary and the
// 30-minute evaluator would otherwise pay that cost on every call.
// Local usage is an estimate, so a few minutes of staleness is honest;
// the gateway-real numbers are never cached here.
var insightsLocalUsageCache struct {
	mu      sync.Mutex
	at      time.Time
	value   map[string]alerts.LocalUsage
	err     error
	fetched bool
}

const insightsLocalUsageTTL = 5 * time.Minute

func alertsLocalUsage(_ context.Context) (map[string]alerts.LocalUsage, error) {
	insightsLocalUsageCache.mu.Lock()
	defer insightsLocalUsageCache.mu.Unlock()
	if insightsLocalUsageCache.fetched &&
		time.Since(insightsLocalUsageCache.at) < insightsLocalUsageTTL {
		return insightsLocalUsageCache.value, insightsLocalUsageCache.err
	}
	res, code := getInsightsService().QueryInsights(insights.QueryOpts{Client: "all", Range: "7d"})
	var (
		value map[string]alerts.LocalUsage
		err   error
	)
	if code != 200 {
		err = fmt.Errorf("insights %d", code)
	} else {
		value = alerts.LocalUsageFromInsightsResult(res, time.Now())
	}
	insightsLocalUsageCache.at = time.Now()
	insightsLocalUsageCache.value = value
	insightsLocalUsageCache.err = err
	insightsLocalUsageCache.fetched = true
	return value, err
}

func getAlertsService() *alerts.Service {
	alertsSvcOnce.Do(func() {
		alertsSvc = alerts.NewService(runtimeHost, alerts.Deps{
			LocalUsage: alertsLocalUsage,
			VersionChecks: alerts.SelfUpdateVersionChecks(
				selfUpdateMgr,
				func() string { return version },
				displayBrandName,
			),
		})
	})
	return alertsSvc
}

// registerAlertsRoutes mounts /api/alerts*, /api/usage/summary.
// Method allowlists live in main.go (apiGetOnlyPaths / apiGetOrPutPaths);
// session-token auth is the shared withSecurity wrapper, same as heal.
func registerAlertsRoutes(mux *http.ServeMux) {
	getAlertsService().RegisterRoutes(mux)
}

// Periodic evaluation: first run delayed so startup (window, tray,
// node probe) is never blocked by gateway/insight scans, then every
// 30 minutes. Started by the GUI shell (runMain) and the Tauri sidecar
// (cliSidecarServe); preview-serve deliberately does not evaluate.
const (
	alertsEvalInitialDelay = 60 * time.Second
	alertsEvalInterval     = 30 * time.Minute
	alertsEvalTimeout      = 2 * time.Minute
)

var (
	alertsEvalOnce sync.Once
	alertsEvalStop chan struct{}
)

func startAlertsEvaluator() {
	alertsEvalOnce.Do(func() {
		alertsEvalStop = make(chan struct{})
		stop := alertsEvalStop
		go func() {
			timer := time.NewTimer(alertsEvalInitialDelay)
			defer timer.Stop()
			for {
				select {
				case <-stop:
					return
				case <-timer.C:
				}
				ctx, cancel := context.WithTimeout(context.Background(), alertsEvalTimeout)
				if _, err := getAlertsService().Evaluate(ctx); err != nil {
					emit("预警评估保存通知失败："+err.Error(), "warn")
				}
				cancel()
				timer.Reset(alertsEvalInterval)
			}
		}()
	})
}

func stopAlertsEvaluator() {
	if alertsEvalStop != nil {
		select {
		case <-alertsEvalStop:
		default:
			close(alertsEvalStop)
		}
	}
}
