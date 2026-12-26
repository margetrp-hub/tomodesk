package insights

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	"github.com/margetrp-hub/tomodesk/internal/core/billing"
	"github.com/margetrp-hub/tomodesk/internal/core/security"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

// Deps supplies optional overrides for the Insights service (primarily for unit tests and hooks).
type Deps struct {
	RequestTimeout time.Duration
	IdleTimeout    time.Duration
	WorkerCommand  func(nodePath, scriptPath string) *exec.Cmd
	OnCacheDrop    func(source, sessionID, title string, dropCount int)
}

// Service manages local AI session scanning, Node stdio sidecar worker lifecycle,
// cached gateway billing snapshots, handoffs, and redacted Markdown session exports.
type Service struct {
	host   *appctx.Host
	deps   Deps
	worker workerState

	billingMu    sync.Mutex
	billingAt    time.Time
	billingKey   string
	billingCache map[string]any
}

func NewService(host *appctx.Host, deps Deps) *Service {
	return &Service{host: host, deps: deps}
}

func (s *Service) appDataDir() string {
	if s.host != nil && s.host.AppDataDir != nil {
		return s.host.AppDataDir()
	}
	return sysutil.AppDataDir()
}

func (s *Service) appName() string {
	if s.host != nil && s.host.AppName != nil {
		if n := strings.TrimSpace(s.host.AppName()); n != "" {
			return n
		}
	}
	return "TomoDesk"
}

func (s *Service) findNode() string {
	if s.host != nil && s.host.FindNode != nil {
		return s.host.FindNode()
	}
	return ""
}

// InvalidateBillingCache clears the cached gateway balance snapshot so the next query refreshes immediately.
func (s *Service) InvalidateBillingCache() {
	s.billingMu.Lock()
	s.billingCache = nil
	s.billingKey = ""
	s.billingMu.Unlock()
}

// ConfiguredExtraSessionDirs returns the deduplicated, validated custom session scan roots.
func (s *Service) ConfiguredExtraSessionDirs() []string {
	if s.host == nil || s.host.SettingsSnapshot == nil {
		return nil
	}
	raw := s.host.SettingsSnapshot().ExtraSessionDirs
	if len(raw) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		clean, err := security.ValidateCustomWorkspaceDirInput(d)
		if err != nil {
			continue
		}
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, clean)
	}
	return out
}

func (s *Service) FetchCachedGatewayAccountSnapshot(force bool) map[string]any {
	ep := ""
	if s.host != nil && s.host.ActiveEndpoint != nil {
		ep = s.host.ActiveEndpoint()
	}
	var snap coresettings.Settings
	if s.host != nil && s.host.SettingsSnapshot != nil {
		snap = s.host.SettingsSnapshot()
	}

	var chosen coresettings.KeyEntry
	for _, k := range snap.Keys {
		if k.ID == snap.CurrentID {
			chosen = k
			break
		}
	}
	if chosen.Key == "" && len(snap.Keys) > 0 {
		chosen = snap.Keys[0]
	}
	if chosen.Key == "" && s.host != nil && s.host.CurrentKey != nil {
		chosen.Key = s.host.CurrentKey()
	}
	sig := ep + "|" + chosen.ID + "|" + textutil.MaskKey(chosen.Key)

	s.billingMu.Lock()
	if !force && s.billingCache != nil && s.billingKey == sig && time.Since(s.billingAt) < 25*time.Second {
		cached := s.billingCache
		s.billingMu.Unlock()
		return cached
	}
	s.billingMu.Unlock()

	if strings.TrimSpace(chosen.Key) == "" {
		res := map[string]any{"configured": false}
		s.billingMu.Lock()
		s.billingKey = sig
		s.billingAt = time.Now()
		s.billingCache = res
		s.billingMu.Unlock()
		return res
	}

	b := billing.FetchKeyBilling(ep, chosen.Key)
	res := map[string]any{
		"configured":   true,
		"ok":           b.OK,
		"keyId":        chosen.ID,
		"label":        textutil.FirstNonEmpty(chosen.Label, "默认主力 KEY"),
		"keyMask":      textutil.MaskKey(chosen.Key),
		"endpoint":     ep,
		"planName":     b.PlanName,
		"status":       b.Status,
		"primary":      b.Primary,
		"detail":       b.Detail,
		"todayCost":    b.TodayCost,
		"cacheHitRate": b.CacheHitRate,
		"hasCacheStat": b.HasCacheStat,
		"needsTopup":   b.NeedsTopup,
		"error":        b.Error,
	}
	s.billingMu.Lock()
	s.billingKey = sig
	s.billingAt = time.Now()
	s.billingCache = res
	s.billingMu.Unlock()
	return res
}

func (s *Service) QueryInsights(opts QueryOpts) (map[string]any, int) {
	node := s.findNode()
	if node == "" {
		return map[string]any{
			"ok":       false,
			"needNode": true,
			"error":    "尚未检测到 Node.js 22+ 运行时，请先点击「一键安装内置运行环境」后即可统计全端本地会话。",
		}, http.StatusOK
	}
	scriptPath, err := s.EnsureRuntimeScript()
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, http.StatusInternalServerError
	}
	if opts.CacheFilePath == "" {
		opts.CacheFilePath = s.CacheFilePath()
	}
	if opts.Client == "" {
		opts.Client = "all"
	}
	if opts.Range == "" {
		opts.Range = "30d"
	}
	if len(opts.ExtraDirs) == 0 && strings.TrimSpace(opts.CustomHome) == "" {
		opts.ExtraDirs = s.ConfiguredExtraSessionDirs()
	}

	var (
		wg      sync.WaitGroup
		acct    map[string]any
		res     map[string]any
		workErr error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		acct = s.FetchCachedGatewayAccountSnapshot(opts.Force)
	}()
	go func() {
		defer wg.Done()
		res, workErr = s.CallWorker(node, scriptPath, opts)
	}()
	wg.Wait()

	if workErr != nil {
		return map[string]any{
			"ok":             false,
			"error":          workErr.Error(),
			"gatewayAccount": acct,
		}, http.StatusInternalServerError
	}
	res["gatewayAccount"] = acct
	res["extraDirs"] = opts.ExtraDirs
	return res, http.StatusOK
}

func (s *Service) QueryHandoff(client, sessID string) (map[string]any, int) {
	client = strings.ToLower(strings.TrimSpace(client))
	sessID = strings.TrimSpace(sessID)
	if client == "" || sessID == "" {
		return map[string]any{"ok": false, "error": "缺少会话 client 或 id 参数"}, http.StatusBadRequest
	}
	node := s.findNode()
	if node == "" {
		return map[string]any{
			"ok":       false,
			"needNode": true,
			"error":    "尚未检测到 Node.js 22+ 运行时，请先点击「一键安装内置运行环境」。",
		}, http.StatusOK
	}
	scriptPath, err := s.EnsureRuntimeScript()
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, http.StatusInternalServerError
	}
	res, err := s.CallWorkerAction(node, scriptPath, "handoff", HandoffOpts{
		Client:    client,
		ID:        sessID,
		ExtraDirs: s.ConfiguredExtraSessionDirs(),
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, http.StatusInternalServerError
	}
	return res, http.StatusOK
}

func (s *Service) QuerySession(source, sessID, customHome string) (map[string]any, int) {
	source = strings.ToLower(strings.TrimSpace(source))
	sessID = strings.TrimSpace(sessID)
	if sessID == "" || strings.Contains(sessID, "..") || strings.ContainsAny(sessID, "/\\\x00") {
		return map[string]any{"ok": false, "error": "缺少或非法的会话 id 参数"}, http.StatusBadRequest
	}
	node := s.findNode()
	if node == "" {
		return map[string]any{
			"ok":       false,
			"needNode": true,
			"error":    "尚未检测到 Node.js 22+ 运行时，请先点击「一键安装内置运行环境」。",
		}, http.StatusOK
	}
	scriptPath, err := s.EnsureRuntimeScript()
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, http.StatusInternalServerError
	}
	var extraDirs []string
	if strings.TrimSpace(customHome) == "" {
		extraDirs = s.ConfiguredExtraSessionDirs()
	}
	res, err := s.CallWorkerAction(node, scriptPath, "session_detail", SessionDetailOpts{
		ID:         sessID,
		Source:     source,
		Client:     source,
		CustomHome: strings.TrimSpace(customHome),
		ExtraDirs:  extraDirs,
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, http.StatusInternalServerError
	}
	if okVal, _ := res["ok"].(bool); okVal && s.deps.OnCacheDrop != nil {
		if sumMap, ok := res["summary"].(map[string]any); ok {
			var drops int
			switch v := sumMap["dropCount"].(type) {
			case float64:
				drops = int(v)
			case int:
				drops = v
			}
			if drops > 0 {
				resolvedSrc, _ := res["source"].(string)
				title, _ := res["title"].(string)
				s.deps.OnCacheDrop(textutil.FirstNonEmpty(resolvedSrc, source), sessID, title, drops)
			}
		}
	}
	return res, http.StatusOK
}

func (s *Service) HandleInsights(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rawArch := strings.ToLower(strings.TrimSpace(q.Get("archived")))
	rawMode := strings.ToLower(strings.TrimSpace(q.Get("archiveMode")))
	archiveMode := "all"
	includeArchived := true
	if rawMode == "archived" || rawArch == "only" || rawArch == "archived" {
		archiveMode = "archived"
		includeArchived = true
	} else if rawMode == "active" || rawArch == "0" || rawArch == "false" {
		archiveMode = "active"
		includeArchived = false
	}
	force := q.Get("force") == "1" || strings.EqualFold(q.Get("force"), "true")
	opts := QueryOpts{
		Client:          strings.TrimSpace(q.Get("client")),
		Range:           strings.TrimSpace(q.Get("range")),
		StartDate:       strings.TrimSpace(q.Get("startDate")),
		EndDate:         strings.TrimSpace(q.Get("endDate")),
		Date:            strings.TrimSpace(q.Get("date")),
		Project:         strings.TrimSpace(q.Get("project")),
		Skill:           strings.TrimSpace(q.Get("skill")),
		Tool:            strings.TrimSpace(q.Get("tool")),
		ArchiveMode:     archiveMode,
		Archived:        rawArch,
		Q:               strings.TrimSpace(q.Get("q")),
		SortBy:          strings.TrimSpace(q.Get("sortBy")),
		IncludeArchived: includeArchived,
		Force:           force,
	}
	res, code := s.QueryInsights(opts)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(res)
}

func (s *Service) HandleSources(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method == http.MethodGet {
		extras := s.ConfiguredExtraSessionDirs()
		items := make([]map[string]any, 0, len(extras))
		for _, p := range extras {
			st, err := os.Stat(p)
			items = append(items, map[string]any{
				"path":   p,
				"exists": err == nil && st.IsDir(),
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        true,
			"extraDirs": extras,
			"items":     items,
		})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var req struct {
		Action string `json:"action"`
		Path   string `json:"path"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	act := strings.ToLower(strings.TrimSpace(req.Action))
	if act == "" {
		act = "add"
	}

	switch act {
	case "add":
		clean, err := security.ValidateCustomWorkspaceDirInput(req.Path)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		st, serr := os.Stat(clean)
		if serr != nil || !st.IsDir() {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "目录不存在或不可访问：" + clean})
			return
		}
		s.host.UpdateSettings(func(c *coresettings.Settings) {
			for _, cur := range c.ExtraSessionDirs {
				if strings.EqualFold(filepath.Clean(cur), clean) {
					return
				}
			}
			c.ExtraSessionDirs = append(c.ExtraSessionDirs, clean)
		})
		s.host.SaveSettings()
	case "remove":
		target := filepath.Clean(strings.TrimSpace(req.Path))
		s.host.UpdateSettings(func(c *coresettings.Settings) {
			next := make([]string, 0, len(c.ExtraSessionDirs))
			for _, cur := range c.ExtraSessionDirs {
				if strings.EqualFold(filepath.Clean(cur), target) {
					continue
				}
				next = append(next, cur)
			}
			c.ExtraSessionDirs = next
		})
		s.host.SaveSettings()
	case "clear":
		s.host.UpdateSettings(func(c *coresettings.Settings) {
			c.ExtraSessionDirs = nil
		})
		s.host.SaveSettings()
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的操作类型：" + act})
		return
	}

	extras := s.ConfiguredExtraSessionDirs()
	items := make([]map[string]any, 0, len(extras))
	for _, p := range extras {
		st, err := os.Stat(p)
		items = append(items, map[string]any{
			"path":   p,
			"exists": err == nil && st.IsDir(),
		})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"extraDirs": extras,
		"items":     items,
	})
}

func (s *Service) HandleOpenCwd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cwd string `json:"cwd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	target := strings.TrimSpace(body.Cwd)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if target == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "该会话未记录本地工作目录"})
		return
	}
	st, err := os.Stat(target)
	if err != nil || !st.IsDir() {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "本地目录不存在或已被移动: " + target})
		return
	}
	if s.host != nil && s.host.OpenFolder != nil {
		s.host.OpenFolder(target)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func (s *Service) HandleHandoff(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	client := textutil.FirstNonEmpty(strings.TrimSpace(q.Get("client")), strings.TrimSpace(q.Get("source")))
	sessID := textutil.FirstNonEmpty(strings.TrimSpace(q.Get("id")), strings.TrimSpace(q.Get("sessionId")))
	res, code := s.QueryHandoff(client, sessID)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(res)
}

func (s *Service) HandleSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	source := textutil.FirstNonEmpty(strings.TrimSpace(q.Get("source")), strings.TrimSpace(q.Get("client")))
	sessID := textutil.FirstNonEmpty(strings.TrimSpace(q.Get("id")), strings.TrimSpace(q.Get("sessionId")))
	res, code := s.QuerySession(source, sessID, "")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(res)
}

func (s *Service) HandleExportMD(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	q := r.URL.Query()
	source := strings.ToLower(strings.TrimSpace(textutil.FirstNonEmpty(q.Get("source"), q.Get("client"))))
	sessID := strings.TrimSpace(textutil.FirstNonEmpty(q.Get("id"), q.Get("sessionId")))
	if sessID == "" || strings.Contains(sessID, "..") || strings.ContainsAny(sessID, "/\\\x00") {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少或非法的会话 id 参数"})
		return
	}
	res, code := s.QuerySession(source, sessID, "")
	if code != http.StatusOK {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(res)
		return
	}
	okVal, _ := res["ok"].(bool)
	if !okVal {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": textutil.FirstNonEmpty(fmt.Sprint(res["error"]), "未找到对应会话记录")})
		return
	}
	filename, md := FormatSessionDetailAsMarkdown(res, source, sessID)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"filename": filename,
		"markdown": md,
	})
}
