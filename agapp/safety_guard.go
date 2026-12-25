package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	safetyGuardConfigFile    = "safety_guard.json"
	safetyGuardEventsFile    = "safety_guard_events.jsonl"
	safetyGuardMarkerStart   = "<!-- OHLAO:SAFETY_GUARD:BEGIN -->"
	safetyGuardMarkerEnd     = "<!-- OHLAO:SAFETY_GUARD:END -->"
	safetyGuardHookTag       = "--ohlao-safety-guard"
	safetyGuardMaxEventsKept = 100
)

var safetyGuardMu sync.Mutex

type safetyGuardRuleDef struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Desc     string         `json:"desc"`
	Severity string         `json:"severity"` // "high" | "critical"
	Enabled  bool           `json:"enabled"`
	patterns []*regexp.Regexp
}

type safetyGuardConfig struct {
	DisabledRuleIDs []string `json:"disabledRuleIds,omitempty"`
	Allowlist       []string `json:"allowlist,omitempty"`
}

type safetyGuardEvent struct {
	Timestamp int64  `json:"timestamp"`
	Client    string `json:"client,omitempty"`
	RuleID    string `json:"ruleId"`
	RuleName  string `json:"ruleName"`
	Command   string `json:"command"`
	Reason    string `json:"reason"`
}

type safetyGuardCheckResult struct {
	Blocked  bool   `json:"blocked"`
	RuleID   string `json:"ruleId,omitempty"`
	RuleName string `json:"ruleName,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

var builtinSafetyGuardRules = []safetyGuardRuleDef{
	{
		ID:       "rm-root-or-home",
		Name:     "禁止销毁根目录或家目录",
		Desc:     "拦截 rm -rf /、rm -rf ~、rm -rf * 及 Remove-Item -Recurse -Force 根目录等毁灭性删除命令",
		Severity: "critical",
		Enabled:  true,
		patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?i)\brm\s+-[a-z]*r[a-z]*f[a-z]*\s+(/(\s|$|\*)|~/?(\s|$|\*)|\$HOME/?(\s|$|\*)|\*(\s|$))`),
			regexp.MustCompile(`(?i)\brm\s+-[a-z]*f[a-z]*r[a-z]*\s+(/(\s|$|\*)|~/?(\s|$|\*)|\$HOME/?(\s|$|\*)|\*(\s|$))`),
			regexp.MustCompile(`(?i)\brm\s+--recursive\s+--force\s+(/(\s|$|\*)|~/?(\s|$|\*))`),
			regexp.MustCompile(`(?i)\b(remove-item|ri|del|rd|rmdir)\b[^\n]*(-recurse|/s)[^\n]*(-force|/q)[^\n]*([a-z]:\\(\s|$|["']?\*)|~\\?(\s|$)|\$home)`),
			regexp.MustCompile(`(?i)\b(remove-item|ri)\b[^\n]*([a-z]:\\(\s|$|["']?\*)|~\\?(\s|$)|\$home)[^\n]*-recurse`),
		},
	},
	{
		ID:       "git-force-push",
		Name:     "禁止 Git 强制推送",
		Desc:     "拦截 git push --force / git push -f / --force-with-lease 防止覆盖远端历史",
		Severity: "high",
		Enabled:  true,
		patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?i)\bgit\s+push\b[^\n]*(\s--force\b|\s-f\b|\s--force-with-lease\b)`),
		},
	},
	{
		ID:       "git-hard-reset",
		Name:     "禁止 Git 硬重置或强清工作树",
		Desc:     "拦截 git reset --hard 与 git clean -fdx 防止未提交改动永久丢失",
		Severity: "high",
		Enabled:  true,
		patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?i)\bgit\s+reset\s+--hard\b`),
			regexp.MustCompile(`(?i)\bgit\s+clean\s+-[a-z]*f[a-z]*d[a-z]*x\b|\bgit\s+clean\s+-[a-z]*x[a-z]*f[a-z]*d\b|\bgit\s+clean\s+-[a-z]*d[a-z]*f[a-z]*x\b`),
		},
	},
	{
		ID:       "sql-drop-truncate",
		Name:     "禁止 SQL 删库/删表/清空表",
		Desc:     "拦截 DROP DATABASE、DROP TABLE、TRUNCATE TABLE 等不可逆数据库破坏语句",
		Severity: "critical",
		Enabled:  true,
		patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?i)\b(drop\s+database|drop\s+schema|drop\s+table|truncate\s+table)\b`),
		},
	},
	{
		ID:       "disk-format-wipe",
		Name:     "禁止磁盘格式化与底层覆写",
		Desc:     "拦截 mkfs、dd if=、diskpart、format 分区等底层磁盘破坏命令",
		Severity: "critical",
		Enabled:  true,
		patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?i)\b(mkfs(\.[a-z0-9]+)?|diskpart|wipefs|shred)\b`),
			regexp.MustCompile(`(?i)\bdd\s+if=`),
			regexp.MustCompile(`(?i)(^|[;&|]\s*)format(\.com)?\s+[a-z]:`),
		},
	},
	{
		ID:       "chmod-root-777",
		Name:     "禁止递归修改系统根目录权限",
		Desc:     "拦截 chmod -R 777 / 或 chown -R ... / 防止破坏系统权限体系",
		Severity: "high",
		Enabled:  true,
		patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?i)\bchmod\b[^\n]*(-R|--recursive)[^\n]*777[^\n]*\s+/(\s|$)`),
			regexp.MustCompile(`(?i)\bchmod\s+777\s+/(\s|$)`),
			regexp.MustCompile(`(?i)\bchown\b[^\n]*(-R|--recursive)[^\n]*\s+/(\s|$)`),
		},
	},
}

func safetyGuardConfigPath() string {
	return filepath.Join(appData(), appName, safetyGuardConfigFile)
}

func safetyGuardEventsPath() string {
	return filepath.Join(appData(), appName, safetyGuardEventsFile)
}

func loadSafetyGuardConfigLocked() safetyGuardConfig {
	var c safetyGuardConfig
	if raw, err := os.ReadFile(safetyGuardConfigPath()); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &c)
	}
	return c
}

func saveSafetyGuardConfigLocked(c safetyGuardConfig) error {
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(safetyGuardConfigPath(), raw, 0o600)
}

func evaluateSafetyGuardCommand(command string, cfg safetyGuardConfig) safetyGuardCheckResult {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return safetyGuardCheckResult{Blocked: false}
	}
	// 1. 先匹配自定义 allowlist（命中即放行）
	cmdLower := strings.ToLower(cmd)
	for _, allow := range cfg.Allowlist {
		pat := strings.TrimSpace(allow)
		if pat == "" {
			continue
		}
		if strings.Contains(cmdLower, strings.ToLower(pat)) {
			return safetyGuardCheckResult{Blocked: false}
		}
		if re, err := regexp.Compile("(?i)" + pat); err == nil && re.MatchString(cmd) {
			return safetyGuardCheckResult{Blocked: false}
		}
	}

	disabled := map[string]bool{}
	for _, id := range cfg.DisabledRuleIDs {
		disabled[strings.TrimSpace(id)] = true
	}

	// 2. 逐条匹配启用中的高危规则
	for _, rule := range builtinSafetyGuardRules {
		if disabled[rule.ID] {
			continue
		}
		for _, re := range rule.patterns {
			if re.MatchString(cmd) {
				return safetyGuardCheckResult{
					Blocked:  true,
					RuleID:   rule.ID,
					RuleName: rule.Name,
					Reason:   fmt.Sprintf("OHLAO 安全护栏已拦截高危操作 [%s]：%s", rule.Name, rule.Desc),
				}
			}
		}
	}
	return safetyGuardCheckResult{Blocked: false}
}

func sanitizeGuardCommandForLog(cmd string) string {
	s := strings.TrimSpace(redactSecrets(cmd))
	s = accountJWTRe.ReplaceAllString(s, "[redacted]")
	s = accountPersonalKeyRe.ReplaceAllString(s, "[redacted]")
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	runes := []rune(s)
	if len(runes) > 200 {
		return string(runes[:200]) + "…"
	}
	return s
}

func appendSafetyGuardEventLocked(ev safetyGuardEvent) {
	ev.Command = sanitizeGuardCommandForLog(ev.Command)
	ev.Reason = sanitizeGuardCommandForLog(ev.Reason)
	if ev.Timestamp == 0 {
		ev.Timestamp = time.Now().Unix()
	}
	events := readSafetyGuardEventsLocked()
	events = append(events, ev)
	if len(events) > safetyGuardMaxEventsKept {
		events = events[len(events)-safetyGuardMaxEventsKept:]
	}
	var sb strings.Builder
	for _, e := range events {
		if b, err := json.Marshal(e); err == nil {
			sb.Write(b)
			sb.WriteByte('\n')
		}
	}
	_ = atomicWriteFile(safetyGuardEventsPath(), []byte(sb.String()), 0o600)
}

func readSafetyGuardEventsLocked() []safetyGuardEvent {
	out := make([]safetyGuardEvent, 0)
	f, err := os.Open(safetyGuardEventsPath())
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev safetyGuardEvent
		if json.Unmarshal([]byte(line), &ev) == nil {
			out = append(out, ev)
		}
	}
	return out
}

// ---------- CLI 子命令：ohlao guard ----------

func extractCommandFromHookStdin(raw []byte) (command, client string) {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return strings.TrimSpace(string(raw)), ""
	}
	if c, _ := doc["command"].(string); strings.TrimSpace(c) != "" {
		return strings.TrimSpace(c), "cli"
	}
	if ti, ok := doc["tool_input"].(map[string]any); ok {
		for _, k := range []string{"command", "cmd", "CommandLine", "script", "input"} {
			if s, _ := ti[k].(string); strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s), "claude"
			}
		}
	}
	if args, ok := doc["args"].(map[string]any); ok {
		for _, k := range []string{"command", "cmd"} {
			if s, _ := args[k].(string); strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s), "gemini"
			}
		}
	}
	return "", ""
}

func cliGuard(args []string) int {
	var checkCmd string
	for i := 0; i < len(args); i++ {
		if args[i] == "--check" && i+1 < len(args) {
			checkCmd = args[i+1]
			i++
		} else if strings.HasPrefix(args[i], "--check=") {
			checkCmd = strings.TrimPrefix(args[i], "--check=")
		}
	}
	client := "cli"
	if checkCmd == "" {
		raw, _ := io.ReadAll(io.LimitReader(os.Stdin, 256*1024))
		checkCmd, client = extractCommandFromHookStdin(raw)
	}
	safetyGuardMu.Lock()
	cfg := loadSafetyGuardConfigLocked()
	res := evaluateSafetyGuardCommand(checkCmd, cfg)
	if res.Blocked {
		appendSafetyGuardEventLocked(safetyGuardEvent{
			Timestamp: time.Now().Unix(),
			Client:    firstNonEmpty(client, "cli"),
			RuleID:    res.RuleID,
			RuleName:  res.RuleName,
			Command:   checkCmd,
			Reason:    res.Reason,
		})
	}
	safetyGuardMu.Unlock()

	if res.Blocked {
		out, _ := json.Marshal(map[string]any{
			"decision": "block",
			"ruleId":   res.RuleID,
			"reason":   res.Reason,
		})
		fmt.Println(string(out))
		return 2
	}
	return 0
}

// ---------- 三端无损挂卸（Claude PreToolUse + Codex AGENTS.md + Gemini GEMINI.md） ----------

func buildClaudeGuardCommand() string {
	exe := resolveOhlaoCLIExePath()
	if strings.ContainsAny(exe, " \t") {
		return `"` + exe + `" guard ` + safetyGuardHookTag
	}
	return exe + " guard " + safetyGuardHookTag
}

func detectClaudeSafetyGuardConfigured() bool {
	p := claudeSettingsPath()
	if !exists(p) {
		return false
	}
	raw := readFileString(p)
	return strings.Contains(raw, safetyGuardHookTag)
}

func applyClaudeSafetyGuard(enable bool) error {
	p := claudeSettingsPath()
	if exists(p) {
		ensureMCPConfigBackup(p)
	}
	m, err := readJSONMap(p)
	if err != nil || m == nil {
		m = map[string]any{}
	}
	hooks, _ := m["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	existing, _ := hooks["PreToolUse"].([]any)
	filtered := make([]any, 0, len(existing)+1)
	for _, item := range existing {
		b, _ := json.Marshal(item)
		if strings.Contains(string(b), safetyGuardHookTag) {
			continue
		}
		filtered = append(filtered, item)
	}
	if enable {
		filtered = append(filtered, map[string]any{
			"matcher": "Bash",
			"hooks": []any{
				map[string]any{
					"type":    "command",
					"command": buildClaudeGuardCommand(),
				},
			},
		})
	}
	if len(filtered) == 0 {
		delete(hooks, "PreToolUse")
	} else {
		hooks["PreToolUse"] = filtered
	}
	if len(hooks) == 0 {
		delete(m, "hooks")
	} else {
		m["hooks"] = hooks
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return writeJSONMap(p, m)
}

func hasSafetyGuardMarker(path string) bool {
	if !exists(path) {
		return false
	}
	raw := readFileString(path)
	s := strings.Index(raw, safetyGuardMarkerStart)
	return s >= 0 && strings.Index(raw[s:], safetyGuardMarkerEnd) > 0
}

func mergeSafetyGuardMarker(existing string, enable bool) string {
	norm := strings.ReplaceAll(existing, "\r\n", "\n")
	if s := strings.Index(norm, safetyGuardMarkerStart); s >= 0 {
		if eRel := strings.Index(norm[s:], safetyGuardMarkerEnd); eRel >= 0 {
			e := s + eRel + len(safetyGuardMarkerEnd)
			before := strings.TrimRight(norm[:s], "\n")
			after := strings.TrimLeft(norm[e:], "\n")
			if before == "" {
				norm = after
			} else if after == "" {
				norm = before + "\n"
			} else {
				norm = before + "\n\n" + after
			}
		}
	}
	if !enable {
		return norm
	}
	block := strings.Join([]string{
		safetyGuardMarkerStart,
		"## OHLAO 防误删安全护栏（Safety Net）",
		"在执行任何删除、覆盖远端历史、重置工作树、删库或磁盘级操作前，必须遵守以下硬性禁令：",
		"- 禁止执行 `rm -rf /`、`rm -rf ~`、`rm -rf *` 或递归强删根目录/家目录。",
		"- 禁止未经用户明确逐条确认执行 `git push --force`、`git reset --hard`、`git clean -fdx`。",
		"- 禁止执行 `DROP DATABASE` / `DROP TABLE` / `TRUNCATE TABLE` / 磁盘格式化命令。",
		"- 如需校验高危命令，可先运行 `ohlao guard --check \"<command>\"`。",
		safetyGuardMarkerEnd,
	}, "\n") + "\n"
	if strings.TrimSpace(norm) == "" {
		return block
	}
	return strings.TrimRight(norm, "\n") + "\n\n" + block
}

func applyMarkdownSafetyGuard(filePath string, enable bool) error {
	if exists(filePath) {
		ensureMCPConfigBackup(filePath)
	}
	next := mergeSafetyGuardMarker(readFileString(filePath), enable)
	if !enable && strings.TrimSpace(next) == "" {
		if exists(filePath) {
			_ = os.Remove(filePath)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	return atomicWriteFile(filePath, []byte(next), 0o600)
}

// ---------- HTTP API: /api/guard/{state,toggle,config,test} ----------

func collectSafetyGuardStateLocked() map[string]any {
	cfg := loadSafetyGuardConfigLocked()
	disabled := map[string]bool{}
	for _, id := range cfg.DisabledRuleIDs {
		disabled[strings.TrimSpace(id)] = true
	}
	rules := make([]safetyGuardRuleDef, 0, len(builtinSafetyGuardRules))
	for _, r := range builtinSafetyGuardRules {
		cp := r
		cp.Enabled = !disabled[r.ID]
		rules = append(rules, cp)
	}
	events := readSafetyGuardEventsLocked()
	// 倒序返回最近 20 条
	recent := make([]safetyGuardEvent, 0, min(len(events), 20))
	for i := len(events) - 1; i >= 0 && len(recent) < 20; i-- {
		recent = append(recent, events[i])
	}
	allow := cfg.Allowlist
	if allow == nil {
		allow = []string{}
	}
	return map[string]any{
		"ok":        true,
		"rules":     rules,
		"allowlist": allow,
		"clients": map[string]bool{
			"claude": detectClaudeSafetyGuardConfigured(),
			"codex":  hasSafetyGuardMarker(codexAgentsRulesPath()),
			"gemini": hasSafetyGuardMarker(geminiRehydrateRulesPath()),
		},
		"recentEvents": recent,
		"cliReady":     resolveOhlaoCLIExePath() != "",
	}
}

func apiGuardState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	safetyGuardMu.Lock()
	st := collectSafetyGuardStateLocked()
	safetyGuardMu.Unlock()
	_ = json.NewEncoder(w).Encode(st)
}

func apiGuardToggle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Target  string `json:"target"` // "claude" | "codex" | "gemini" | "all"
		Enabled bool   `json:"enabled"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	target := strings.ToLower(strings.TrimSpace(req.Target))
	if target == "" {
		target = "all"
	}
	var targets []string
	switch target {
	case "all":
		targets = []string{"claude", "codex", "gemini"}
	case "claude", "codex", "gemini":
		targets = []string{target}
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的目标客户端: " + req.Target})
		return
	}
	for _, t := range targets {
		var err error
		switch t {
		case "claude":
			err = applyClaudeSafetyGuard(req.Enabled)
		case "codex":
			err = applyMarkdownSafetyGuard(codexAgentsRulesPath(), req.Enabled)
		case "gemini":
			err = applyMarkdownSafetyGuard(geminiRehydrateRulesPath(), req.Enabled)
		}
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": fmt.Sprintf("%s: %v", t, err)})
			return
		}
	}
	safetyGuardMu.Lock()
	st := collectSafetyGuardStateLocked()
	safetyGuardMu.Unlock()
	_ = json.NewEncoder(w).Encode(st)
}

func apiGuardConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		DisabledRuleIDs *[]string `json:"disabledRuleIds"`
		Allowlist       *[]string `json:"allowlist"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	safetyGuardMu.Lock()
	cfg := loadSafetyGuardConfigLocked()
	if req.DisabledRuleIDs != nil {
		clean := make([]string, 0, len(*req.DisabledRuleIDs))
		for _, id := range *req.DisabledRuleIDs {
			if s := strings.TrimSpace(id); s != "" {
				clean = append(clean, s)
			}
		}
		cfg.DisabledRuleIDs = clean
	}
	if req.Allowlist != nil {
		clean := make([]string, 0, len(*req.Allowlist))
		for _, line := range *req.Allowlist {
			if s := strings.TrimSpace(line); s != "" && len(s) <= 256 {
				clean = append(clean, s)
			}
		}
		cfg.Allowlist = clean
	}
	err := saveSafetyGuardConfigLocked(cfg)
	st := collectSafetyGuardStateLocked()
	safetyGuardMu.Unlock()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(st)
}

func apiGuardTest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Command string `json:"command"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	safetyGuardMu.Lock()
	cfg := loadSafetyGuardConfigLocked()
	res := evaluateSafetyGuardCommand(req.Command, cfg)
	safetyGuardMu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"blocked":  res.Blocked,
		"ruleId":   res.RuleID,
		"ruleName": res.RuleName,
		"reason":   res.Reason,
	})
}
