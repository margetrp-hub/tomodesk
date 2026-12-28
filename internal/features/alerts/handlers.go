package alerts

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// RegisterRoutes mounts the alerts API on mux. Mainline wiring is one call;
// route paths are fixed by the stage-2 API contract:
//
//	GET  /api/alerts            notification list + unread count
//	POST /api/alerts/read       {id} or {all:true}
//	GET  /api/alerts/settings   thresholds
//	PUT  /api/alerts/settings   partial threshold update
//	POST /api/alerts/evaluate   run rules now, returns created notifications
//	GET  /api/usage/summary     19-client usage/balance aggregation
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/alerts", s.HandleAlerts)
	mux.HandleFunc("/api/alerts/read", s.HandleAlertsRead)
	mux.HandleFunc("/api/alerts/settings", s.HandleAlertsSettings)
	mux.HandleFunc("/api/alerts/evaluate", s.HandleAlertsEvaluate)
	mux.HandleFunc("/api/usage/summary", s.HandleUsageSummary)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

// HandleAlerts serves GET /api/alerts?limit=50&unreadOnly=1.
func (s *Service) HandleAlerts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	unreadOnly := r.URL.Query().Get("unreadOnly") == "1" ||
		strings.EqualFold(r.URL.Query().Get("unreadOnly"), "true")
	notes, unread := s.Notifications(limit, unreadOnly)
	if notes == nil {
		notes = []Notification{}
	}
	payload := map[string]any{"ok": true, "notifications": notes, "unreadCount": unread}
	if warn := s.LoadWarning(); warn != "" {
		payload["warning"] = warn
	}
	writeJSON(w, http.StatusOK, payload)
}

// HandleAlertsRead serves POST /api/alerts/read with {"id":"al-…"} or {"all":true}.
func (s *Service) HandleAlertsRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		ID  string `json:"id"`
		All bool   `json:"all"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req) != nil {
		writeErr(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	if !req.All && strings.TrimSpace(req.ID) == "" {
		writeErr(w, http.StatusBadRequest, "缺少通知 id（或传 all:true 全部已读）")
		return
	}
	changed, found, err := s.MarkRead(strings.TrimSpace(req.ID), req.All)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存已读状态失败："+err.Error())
		return
	}
	if !found {
		writeErr(w, http.StatusNotFound, "通知不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "updated": changed, "unreadCount": s.UnreadCount(),
	})
}

// HandleAlertsSettings serves GET/PUT /api/alerts/settings. PUT is a partial
// update: omitted fields keep their current values.
func (s *Service) HandleAlertsSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		payload := map[string]any{"ok": true, "settings": s.Settings()}
		if warn := s.LoadWarning(); warn != "" {
			payload["warning"] = warn
		}
		writeJSON(w, http.StatusOK, payload)
	case http.MethodPut:
		var patch struct {
			Enabled               *bool    `json:"enabled"`
			BalanceWarnUSD        *float64 `json:"balanceWarnUsd"`
			BalanceCriticalUSD    *float64 `json:"balanceCriticalUsd"`
			KeyExpiryWarnDays     *int     `json:"keyExpiryWarnDays"`
			KeyExpiryCriticalDays *int     `json:"keyExpiryCriticalDays"`
			CooldownHours         *int     `json:"cooldownHours"`
			NotifyClientUpdate    *bool    `json:"notifyClientUpdate"`
		}
		if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&patch) != nil {
			writeErr(w, http.StatusBadRequest, "请求格式无效")
			return
		}
		next := s.Settings()
		if patch.Enabled != nil {
			next.Enabled = *patch.Enabled
		}
		if patch.BalanceWarnUSD != nil {
			next.BalanceWarnUSD = *patch.BalanceWarnUSD
		}
		if patch.BalanceCriticalUSD != nil {
			next.BalanceCriticalUSD = *patch.BalanceCriticalUSD
		}
		if patch.KeyExpiryWarnDays != nil {
			next.KeyExpiryWarnDays = *patch.KeyExpiryWarnDays
		}
		if patch.KeyExpiryCriticalDays != nil {
			next.KeyExpiryCriticalDays = *patch.KeyExpiryCriticalDays
		}
		if patch.CooldownHours != nil {
			next.CooldownHours = *patch.CooldownHours
		}
		if patch.NotifyClientUpdate != nil {
			next.NotifyClientUpdate = *patch.NotifyClientUpdate
		}
		saved, err := s.UpdateSettings(next)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": saved})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// HandleAlertsEvaluate serves POST /api/alerts/evaluate.
func (s *Service) HandleAlertsEvaluate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	res, err := s.Evaluate(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存通知失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "evaluatedAt": res.EvaluatedAt, "created": res.Created,
		"unreadCount": res.UnreadCount, "checks": res.Checks, "summary": res.Summary,
	})
}

// HandleUsageSummary serves GET /api/usage/summary.
func (s *Service) HandleUsageSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "summary": s.Summary(r.Context())})
}
