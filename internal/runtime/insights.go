package runtime

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	iofs "io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const embeddedInsightsScriptPath = "assets/theme/plugins/craft-token-analytics/sidecars/token_analytics/context_insights.mjs"

type insightsQueryOpts struct {
	Client          string `json:"client"`
	Range           string `json:"range"`
	StartDate       string `json:"startDate,omitempty"`
	EndDate         string `json:"endDate,omitempty"`
	Date            string `json:"date,omitempty"`
	Project         string `json:"project,omitempty"`
	Skill           string `json:"skill,omitempty"`
	Tool            string `json:"tool,omitempty"`
	ArchiveMode     string `json:"archiveMode,omitempty"`
	Archived        string `json:"archived,omitempty"`
	Q               string `json:"q,omitempty"`
	SortBy          string `json:"sortBy,omitempty"`
	IncludeArchived bool   `json:"includeArchived"`
	Force           bool   `json:"force,omitempty"`
	CacheFilePath   string   `json:"cacheFilePath,omitempty"`
	CustomHome      string   `json:"customHome,omitempty"`
	ExtraDirs       []string `json:"extraDirs,omitempty"`
}

type insightsWorkerState struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdout     *bufio.Reader
	scriptPath string
	nodePath   string
	idleTimer  *time.Timer
	reqSeq     uint64
}

var (
	globalInsightsWorker insightsWorkerState

	insightsBillingMu    sync.Mutex
	insightsBillingAt    time.Time
	insightsBillingKey   string
	insightsBillingCache map[string]any
)

func ensureInsightsRuntimeScript() (string, error) {
	raw, err := iofs.ReadFile(themeFS, embeddedInsightsScriptPath)
	if err != nil || len(raw) == 0 {
		return "", fmt.Errorf("内置用量统计脚本缺失: %w", err)
	}
	rtDir := filepath.Join(appData(), appName, "runtime")
	if err := os.MkdirAll(rtDir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(rtDir, "context_insights.mjs")
	wantSum := sha256.Sum256(raw)
	wantHex := hex.EncodeToString(wantSum[:])
	if cur, err := os.ReadFile(dst); err == nil {
		curSum := sha256.Sum256(cur)
		if hex.EncodeToString(curSum[:]) == wantHex {
			return dst, nil
		}
	}
	if err := atomicWriteFile(dst, raw, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}

func insightsCacheFilePath() string {
	return filepath.Join(appData(), appName, "runtime", "insights-index-v3.json")
}

func stopInsightsWorker() {
	globalInsightsWorker.mu.Lock()
	defer globalInsightsWorker.mu.Unlock()
	stopInsightsWorkerLocked()
}

func stopInsightsWorkerLocked() {
	if globalInsightsWorker.idleTimer != nil {
		globalInsightsWorker.idleTimer.Stop()
		globalInsightsWorker.idleTimer = nil
	}
	if globalInsightsWorker.stdin != nil {
		_ = globalInsightsWorker.stdin.Close()
		globalInsightsWorker.stdin = nil
	}
	if globalInsightsWorker.cmd != nil {
		if globalInsightsWorker.cmd.Process != nil {
			_ = globalInsightsWorker.cmd.Process.Kill()
		}
		_ = globalInsightsWorker.cmd.Wait()
	}
	globalInsightsWorker.cmd = nil
	globalInsightsWorker.stdout = nil
}

func (w *insightsWorkerState) resetIdleTimerLocked() {
	if w.idleTimer != nil {
		w.idleTimer.Stop()
	}
	w.idleTimer = time.AfterFunc(8*time.Minute, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		stopInsightsWorkerLocked()
	})
}

func (w *insightsWorkerState) ensureStartedLocked(nodePath, scriptPath string) error {
	if w.cmd != nil && w.stdin != nil && w.stdout != nil && w.nodePath == nodePath && w.scriptPath == scriptPath {
		if w.cmd.ProcessState == nil {
			return nil
		}
	}
	stopInsightsWorkerLocked()
	cmd := hiddenCmd(nodePath, "--disable-warning=ExperimentalWarning", scriptPath, "--daemon-stdio")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}
	w.cmd = cmd
	w.stdin = stdin
	w.stdout = bufio.NewReaderSize(stdoutPipe, 256*1024)
	w.nodePath = nodePath
	w.scriptPath = scriptPath
	return nil
}

type insightsHandoffOpts struct {
	Client     string   `json:"client"`
	ID         string   `json:"id"`
	CustomHome string   `json:"customHome,omitempty"`
	ExtraDirs  []string `json:"extraDirs,omitempty"`
}

type insightsSessionDetailOpts struct {
	ID         string   `json:"id"`
	Source     string   `json:"source,omitempty"`
	Client     string   `json:"client,omitempty"`
	CustomHome string   `json:"customHome,omitempty"`
	ExtraDirs  []string `json:"extraDirs,omitempty"`
}

func configuredExtraSessionDirs() []string {
	setMu.Lock()
	raw := append([]string(nil), cfg.ExtraSessionDirs...)
	setMu.Unlock()
	if len(raw) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		clean, err := validateCustomWorkspaceDirInput(d)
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

func apiInsightsSources(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method == http.MethodGet {
		extras := configuredExtraSessionDirs()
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
		Action string `json:"action"` // "add" | "remove" | "clear"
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
		clean, err := validateCustomWorkspaceDirInput(req.Path)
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
		setMu.Lock()
		existsAlready := false
		for _, cur := range cfg.ExtraSessionDirs {
			if strings.EqualFold(filepath.Clean(cur), clean) {
				existsAlready = true
				break
			}
		}
		if !existsAlready {
			cfg.ExtraSessionDirs = append(cfg.ExtraSessionDirs, clean)
		}
		setMu.Unlock()
		saveSettings()
	case "remove":
		target := filepath.Clean(strings.TrimSpace(req.Path))
		setMu.Lock()
		next := make([]string, 0, len(cfg.ExtraSessionDirs))
		for _, cur := range cfg.ExtraSessionDirs {
			if strings.EqualFold(filepath.Clean(cur), target) {
				continue
			}
			next = append(next, cur)
		}
		cfg.ExtraSessionDirs = next
		setMu.Unlock()
		saveSettings()
	case "clear":
		setMu.Lock()
		cfg.ExtraSessionDirs = nil
		setMu.Unlock()
		saveSettings()
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的操作类型：" + act})
		return
	}

	extras := configuredExtraSessionDirs()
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

var onInsightsCacheDropHook func(source, sessionID, title string, dropCount int)

func callInsightsWorker(nodePath, scriptPath string, opts insightsQueryOpts) (map[string]any, error) {
	return callInsightsWorkerAction(nodePath, scriptPath, "insights", opts)
}

func callInsightsWorkerAction(nodePath, scriptPath, action string, opts any) (map[string]any, error) {
	globalInsightsWorker.mu.Lock()
	defer globalInsightsWorker.mu.Unlock()

	if strings.TrimSpace(action) == "" {
		action = "insights"
	}

	for attempt := 0; attempt < 2; attempt++ {
		if err := globalInsightsWorker.ensureStartedLocked(nodePath, scriptPath); err != nil {
			if attempt == 1 {
				return nil, err
			}
			continue
		}
		reqID := atomic.AddUint64(&globalInsightsWorker.reqSeq, 1)
		payload, err := json.Marshal(map[string]any{
			"id":     reqID,
			"action": action,
			"opts":   opts,
		})
		if err != nil {
			return nil, err
		}
		payload = append(payload, '\n')
		if _, err := globalInsightsWorker.stdin.Write(payload); err != nil {
			stopInsightsWorkerLocked()
			continue
		}

		type readRes struct {
			line []byte
			err  error
		}
		ch := make(chan readRes, 1)
		rd := globalInsightsWorker.stdout
		go func() {
			b, rerr := rd.ReadBytes('\n')
			ch <- readRes{line: b, err: rerr}
		}()

		select {
		case rr := <-ch:
			if rr.err != nil {
				stopInsightsWorkerLocked()
				if attempt == 1 {
					return nil, fmt.Errorf("用量统计读取失败: %w", rr.err)
				}
				continue
			}
			globalInsightsWorker.resetIdleTimerLocked()
			var env struct {
				ID     uint64         `json:"id"`
				Result map[string]any `json:"result"`
				Error  string         `json:"error"`
			}
			if err := json.Unmarshal(bytes.TrimSpace(rr.line), &env); err != nil {
				stopInsightsWorkerLocked()
				if attempt == 1 {
					return nil, fmt.Errorf("用量统计输出解析失败: %w", err)
				}
				continue
			}
			if env.ID != reqID {
				stopInsightsWorkerLocked()
				if attempt == 1 {
					return nil, fmt.Errorf("用量统计响应序号错位 (got=%d want=%d)", env.ID, reqID)
				}
				continue
			}
			if env.Error != "" {
				return nil, fmt.Errorf("%s", env.Error)
			}
			if env.Result == nil {
				return nil, fmt.Errorf("用量统计返回空结果")
			}
			return env.Result, nil
		case <-time.After(75 * time.Second):
			stopInsightsWorkerLocked()
			return nil, fmt.Errorf("本地会话扫描超时（>75s）")
		}
	}
	return nil, fmt.Errorf("无法启动用量统计工作进程")
}

func fetchCachedGatewayAccountSnapshot(force bool) map[string]any {
	ep := activeEndpoint()
	setMu.Lock()
	curID := cfg.CurrentID
	keys := append([]keyEntry{}, cfg.Keys...)
	setMu.Unlock()

	var chosen keyEntry
	for _, k := range keys {
		if k.ID == curID {
			chosen = k
			break
		}
	}
	if chosen.Key == "" && len(keys) > 0 {
		chosen = keys[0]
	}
	if chosen.Key == "" {
		chosen.Key = currentKey()
	}
	sig := ep + "|" + chosen.ID + "|" + maskKey(chosen.Key)

	insightsBillingMu.Lock()
	if !force && insightsBillingCache != nil && insightsBillingKey == sig && time.Since(insightsBillingAt) < 25*time.Second {
		cached := insightsBillingCache
		insightsBillingMu.Unlock()
		return cached
	}
	insightsBillingMu.Unlock()

	if strings.TrimSpace(chosen.Key) == "" {
		snap := map[string]any{"configured": false}
		insightsBillingMu.Lock()
		insightsBillingKey = sig
		insightsBillingAt = time.Now()
		insightsBillingCache = snap
		insightsBillingMu.Unlock()
		return snap
	}

	b := fetchKeyBilling(ep, chosen.Key)
	snap := map[string]any{
		"configured":   true,
		"ok":           b.OK,
		"keyId":        chosen.ID,
		"label":        firstNonEmpty(chosen.Label, "默认主力 KEY"),
		"keyMask":      maskKey(chosen.Key),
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
	insightsBillingMu.Lock()
	insightsBillingKey = sig
	insightsBillingAt = time.Now()
	insightsBillingCache = snap
	insightsBillingMu.Unlock()
	return snap
}

func queryContextInsights(opts insightsQueryOpts) (map[string]any, int) {
	node := findNode()
	if node == "" {
		return map[string]any{
			"ok":       false,
			"needNode": true,
			"error":    "尚未检测到 Node.js 22+ 运行时，请先点击「一键安装内置运行环境」后即可统计全端本地会话。",
		}, http.StatusOK
	}
	scriptPath, err := ensureInsightsRuntimeScript()
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, http.StatusInternalServerError
	}
	if opts.CacheFilePath == "" {
		opts.CacheFilePath = insightsCacheFilePath()
	}
	if opts.Client == "" {
		opts.Client = "all"
	}
	if opts.Range == "" {
		opts.Range = "30d"
	}
	if len(opts.ExtraDirs) == 0 && strings.TrimSpace(opts.CustomHome) == "" {
		opts.ExtraDirs = configuredExtraSessionDirs()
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
		acct = fetchCachedGatewayAccountSnapshot(opts.Force)
	}()
	go func() {
		defer wg.Done()
		res, workErr = callInsightsWorker(node, scriptPath, opts)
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

func apiInsights(w http.ResponseWriter, r *http.Request) {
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
	opts := insightsQueryOpts{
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
	res, code := queryContextInsights(opts)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(res)
}

func apiInsightsOpenCwd(w http.ResponseWriter, r *http.Request) {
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
	openFolderInFileManager(target)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func queryInsightsHandoff(client, sessID string) (map[string]any, int) {
	client = strings.ToLower(strings.TrimSpace(client))
	sessID = strings.TrimSpace(sessID)
	if client == "" || sessID == "" {
		return map[string]any{"ok": false, "error": "缺少会话 client 或 id 参数"}, http.StatusBadRequest
	}
	node := findNode()
	if node == "" {
		return map[string]any{
			"ok":       false,
			"needNode": true,
			"error":    "尚未检测到 Node.js 22+ 运行时，请先点击「一键安装内置运行环境」。",
		}, http.StatusOK
	}
	scriptPath, err := ensureInsightsRuntimeScript()
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, http.StatusInternalServerError
	}
	res, err := callInsightsWorkerAction(node, scriptPath, "handoff", insightsHandoffOpts{
		Client:    client,
		ID:        sessID,
		ExtraDirs: configuredExtraSessionDirs(),
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, http.StatusInternalServerError
	}
	return res, http.StatusOK
}

func apiInsightsHandoff(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	client := firstNonEmpty(strings.TrimSpace(q.Get("client")), strings.TrimSpace(q.Get("source")))
	sessID := firstNonEmpty(strings.TrimSpace(q.Get("id")), strings.TrimSpace(q.Get("sessionId")))
	res, code := queryInsightsHandoff(client, sessID)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(res)
}

func queryInsightsSession(source, sessID, customHome string) (map[string]any, int) {
	source = strings.ToLower(strings.TrimSpace(source))
	sessID = strings.TrimSpace(sessID)
	if sessID == "" || strings.Contains(sessID, "..") || strings.ContainsAny(sessID, "/\\\x00") {
		return map[string]any{"ok": false, "error": "缺少或非法的会话 id 参数"}, http.StatusBadRequest
	}
	node := findNode()
	if node == "" {
		return map[string]any{
			"ok":       false,
			"needNode": true,
			"error":    "尚未检测到 Node.js 22+ 运行时，请先点击「一键安装内置运行环境」。",
		}, http.StatusOK
	}
	scriptPath, err := ensureInsightsRuntimeScript()
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, http.StatusInternalServerError
	}
	extraDirs := []string(nil)
	if strings.TrimSpace(customHome) == "" {
		extraDirs = configuredExtraSessionDirs()
	}
	res, err := callInsightsWorkerAction(node, scriptPath, "session_detail", insightsSessionDetailOpts{
		ID:         sessID,
		Source:     source,
		Client:     source,
		CustomHome: strings.TrimSpace(customHome),
		ExtraDirs:  extraDirs,
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, http.StatusInternalServerError
	}
	if okVal, _ := res["ok"].(bool); okVal && onInsightsCacheDropHook != nil {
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
				onInsightsCacheDropHook(firstNonEmpty(resolvedSrc, source), sessID, title, drops)
			}
		}
	}
	return res, http.StatusOK
}

func apiInsightsSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	source := firstNonEmpty(strings.TrimSpace(q.Get("source")), strings.TrimSpace(q.Get("client")))
	sessID := firstNonEmpty(strings.TrimSpace(q.Get("id")), strings.TrimSpace(q.Get("sessionId")))
	res, code := queryInsightsSession(source, sessID, "")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(res)
}

// ---------- 会话一键导出干净 Markdown ----------

func sanitizeMarkdownSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var sb strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else if r >= 0x4E00 && r <= 0x9FFF {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('-')
		}
	}
	cleaned := strings.Trim(sb.String(), "-_")
	for strings.Contains(cleaned, "--") {
		cleaned = strings.ReplaceAll(cleaned, "--", "-")
	}
	runes := []rune(cleaned)
	if len(runes) > 48 {
		cleaned = string(runes[:48])
	}
	if cleaned == "" {
		return "session-export"
	}
	return cleaned
}

func formatSessionDetailAsMarkdown(detail map[string]any, fallbackSource, fallbackID string) (filename, markdown string) {
	strVal := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	numStr := func(m map[string]any, k string) string {
		switch v := m[k].(type) {
		case float64:
			if v == float64(int64(v)) {
				return fmt.Sprintf("%d", int64(v))
			}
			return fmt.Sprintf("%.2f", v)
		case int:
			return fmt.Sprintf("%d", v)
		case int64:
			return fmt.Sprintf("%d", v)
		}
		return ""
	}

	title := redactSecrets(firstNonEmpty(strVal(detail, "title", "name"), "会话记录 "+fallbackID))
	source := firstNonEmpty(strVal(detail, "source", "client"), fallbackSource)
	model := strVal(detail, "model", "primaryModel")
	cwd := redactSecrets(strVal(detail, "cwd", "projectPath", "project"))
	sumMap, _ := detail["summary"].(map[string]any)
	turns, _ := detail["turns"].([]any)

	var sb strings.Builder
	sb.WriteString("# " + title + "\n\n")
	sb.WriteString("| 字段 | 值 |\n| --- | --- |\n")
	sb.WriteString("| 客户端 | " + firstNonEmpty(source, "-") + " |\n")
	sb.WriteString("| 会话 ID | `" + fallbackID + "` |\n")
	if model != "" {
		sb.WriteString("| 模型 | `" + model + "` |\n")
	}
	if cwd != "" {
		sb.WriteString("| 工作目录 | `" + cwd + "` |\n")
	}
	sb.WriteString(fmt.Sprintf("| 对话轮次 | %d |\n", len(turns)))
	if sumMap != nil {
		if tok := firstNonEmpty(numStr(sumMap, "totalTokens"), numStr(detail, "totalTokens")); tok != "" {
			sb.WriteString("| 总 Token | " + tok + " |\n")
		}
		if hr := numStr(sumMap, "cacheHitRate"); hr != "" {
			sb.WriteString("| 缓存命中率 | " + hr + "% |\n")
		}
	}
	sb.WriteString("\n---\n\n## 对话与工具摘要\n\n")
	if len(turns) == 0 {
		sb.WriteString("_（该会话暂无可导出的逐轮记录）_\n")
	} else {
		for idx, rawTurn := range turns {
			tm, ok := rawTurn.(map[string]any)
			if !ok {
				continue
			}
			sb.WriteString(fmt.Sprintf("### 第 %d 轮", idx+1))
			if m := strVal(tm, "model"); m != "" {
				sb.WriteString(" · `" + m + "`")
			}
			if hr := numStr(tm, "cacheHitRate"); hr != "" {
				sb.WriteString(" · 缓存 " + hr + "%")
			}
			sb.WriteString("\n\n")
			if prompt := strVal(tm, "userPrompt", "prompt", "user", "summary"); prompt != "" {
				sb.WriteString("**用户**：" + redactSecrets(prompt) + "\n\n")
			}
			if resp := strVal(tm, "assistantSummary", "assistant", "reply"); resp != "" {
				sb.WriteString("**助手**：" + redactSecrets(resp) + "\n\n")
			}
			if tools, ok := tm["tools"].([]any); ok && len(tools) > 0 {
				tNames := make([]string, 0, len(tools))
				for _, t := range tools {
					switch tv := t.(type) {
					case string:
						tNames = append(tNames, tv)
					case map[string]any:
						if tn := strVal(tv, "name", "tool"); tn != "" {
							tNames = append(tNames, tn)
						}
					}
				}
				if len(tNames) > 0 {
					sb.WriteString("**工具调用**：`" + strings.Join(tNames, "`, `") + "`\n\n")
				}
			}
		}
	}
	md := accountJWTRe.ReplaceAllString(redactSecrets(sb.String()), "[redacted]")
	md = accountPersonalKeyRe.ReplaceAllString(md, "[redacted]")
	slug := sanitizeMarkdownSlug(firstNonEmpty(strVal(detail, "title"), fallbackID))
	return slug + ".md", md
}

func apiInsightsExportMD(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	q := r.URL.Query()
	source := strings.ToLower(strings.TrimSpace(firstNonEmpty(q.Get("source"), q.Get("client"))))
	sessID := strings.TrimSpace(firstNonEmpty(q.Get("id"), q.Get("sessionId")))
	if sessID == "" || strings.Contains(sessID, "..") || strings.ContainsAny(sessID, "/\\\x00") {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少或非法的会话 id 参数"})
		return
	}
	res, code := queryInsightsSession(source, sessID, "")
	if code != http.StatusOK {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(res)
		return
	}
	okVal, _ := res["ok"].(bool)
	if !okVal {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": firstNonEmpty(fmt.Sprint(res["error"]), "未找到对应会话记录")})
		return
	}
	filename, md := formatSessionDetailAsMarkdown(res, source, sessID)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"filename": filename,
		"markdown": md,
	})
}
