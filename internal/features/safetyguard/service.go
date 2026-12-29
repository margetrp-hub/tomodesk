package safetyguard

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

const (
	ConfigFile    = "safety_guard.json"
	EventsFile    = "safety_guard_events.jsonl"
	MarkerStart   = "<!-- OHLAO:SAFETY_GUARD:BEGIN -->"
	MarkerEnd     = "<!-- OHLAO:SAFETY_GUARD:END -->"
	HookTag       = "--ohlao-safety-guard"
	MaxEventsKept = 100
)

// Event records a single blocked command interception in the local audit log.
type Event struct {
	Timestamp int64  `json:"timestamp"`
	Client    string `json:"client,omitempty"`
	RuleID    string `json:"ruleId"`
	RuleName  string `json:"ruleName"`
	Command   string `json:"command"`
	Reason    string `json:"reason"`
}

// Deps injects cross-feature helpers required by Safety Guard without coupling to internal/runtime.
type Deps struct {
	ClaudeSettingsPath       func() string
	CodexAgentsRulesPath     func() string
	GeminiRehydrateRulesPath func() string
	ResolveCLIExePath        func() string
	EnsureBackup             func(filePath string)
	Stdin                    io.Reader
	Stdout                   io.Writer
}

// Service manages safety guard configuration, event logs, client hook/marker installation, and HTTP/CLI entrypoints.
type Service struct {
	host *appctx.Host
	deps Deps
	mu   sync.Mutex
}

// NewService constructs a standalone Safety Guard service backed by host metadata and callbacks.
func NewService(host *appctx.Host, deps Deps) *Service {
	return &Service{
		host: host,
		deps: deps,
	}
}

func (s *Service) appName() string {
	if s.host != nil && s.host.AppName != nil {
		if name := strings.TrimSpace(s.host.AppName()); name != "" {
			return name
		}
	}
	return "TomoDesk"
}

func (s *Service) appDataDir() string {
	if s.host != nil && s.host.AppDataDir != nil {
		if dir := strings.TrimSpace(s.host.AppDataDir()); dir != "" {
			return dir
		}
	}
	return sysutil.AppDataDir()
}

func (s *Service) claudeSettingsPath() string {
	if s.deps.ClaudeSettingsPath != nil {
		return s.deps.ClaudeSettingsPath()
	}
	return clientpaths.ClaudeSettingsPath()
}

func (s *Service) codexAgentsRulesPath() string {
	if s.deps.CodexAgentsRulesPath != nil {
		return s.deps.CodexAgentsRulesPath()
	}
	return filepath.Join(clientpaths.CodexHomeDir(), "AGENTS.md")
}

func (s *Service) geminiRehydrateRulesPath() string {
	if s.deps.GeminiRehydrateRulesPath != nil {
		return s.deps.GeminiRehydrateRulesPath()
	}
	return filepath.Join(clientpaths.GeminiDir(), "GEMINI.md")
}

func (s *Service) antigravityGuardRulesPath() string {
	return filepath.Join(clientpaths.GeminiDir(), "antigravity", "rules", "ohlao-guard.md")
}

func (s *Service) opencodeAgentsRulesPath() string {
	return filepath.Join(filepath.Dir(clientpaths.OpenCodeConfigPath()), "AGENTS.md")
}

func (s *Service) cursorGuardRulesPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cursor", "rules", "ohlao-guard.mdc")
}

func (s *Service) resolveCLIExePath() string {
	if s.deps.ResolveCLIExePath != nil {
		return s.deps.ResolveCLIExePath()
	}
	return ""
}

func (s *Service) ensureBackup(filePath string) {
	if s.deps.EnsureBackup != nil {
		s.deps.EnsureBackup(filePath)
		return
	}
	_ = clientpaths.BackupOnce(filePath)
}

func (s *Service) stdin() io.Reader {
	if s.deps.Stdin != nil {
		return s.deps.Stdin
	}
	return os.Stdin
}

func (s *Service) stdout() io.Writer {
	if s.deps.Stdout != nil {
		return s.deps.Stdout
	}
	return os.Stdout
}

// ConfigPath returns the path to safety_guard.json under the application data directory.
func (s *Service) ConfigPath() string {
	return filepath.Join(s.appDataDir(), s.appName(), ConfigFile)
}

// EventsPath returns the path to safety_guard_events.jsonl under the application data directory.
func (s *Service) EventsPath() string {
	return filepath.Join(s.appDataDir(), s.appName(), EventsFile)
}

func (s *Service) loadConfigLocked() Config {
	var c Config
	if raw, err := os.ReadFile(s.ConfigPath()); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &c)
	}
	return c
}

func (s *Service) saveConfigLocked(c Config) error {
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(s.ConfigPath(), raw, 0o600)
}

// EvaluateCommand checks command against the provided config using the host brand name.
func (s *Service) EvaluateCommand(command string, cfg Config) CheckResult {
	return Evaluate(command, cfg, s.appName())
}

// SanitizeCommandForLog strips secrets, collapses newlines, and truncates long commands before logging.
func SanitizeCommandForLog(cmd string) string {
	s := strings.TrimSpace(textutil.RedactAllSecrets(cmd))
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	runes := []rune(s)
	if len(runes) > 200 {
		return string(runes[:200]) + "…"
	}
	return s
}

func (s *Service) appendEventLocked(ev Event) {
	ev.Command = SanitizeCommandForLog(ev.Command)
	ev.Reason = SanitizeCommandForLog(ev.Reason)
	if ev.Timestamp == 0 {
		ev.Timestamp = time.Now().Unix()
	}
	events := s.readEventsLocked()
	events = append(events, ev)
	if len(events) > MaxEventsKept {
		events = events[len(events)-MaxEventsKept:]
	}
	var sb strings.Builder
	for _, e := range events {
		if b, err := json.Marshal(e); err == nil {
			sb.Write(b)
			sb.WriteByte('\n')
		}
	}
	_ = fsutil.AtomicWriteFile(s.EventsPath(), []byte(sb.String()), 0o600)
}

func (s *Service) readEventsLocked() []Event {
	out := make([]Event, 0)
	f, err := os.Open(s.EventsPath())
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
		var ev Event
		if json.Unmarshal([]byte(line), &ev) == nil {
			out = append(out, ev)
		}
	}
	return out
}

// ---------- CLI 子命令：ohlao guard ----------

// RunCLIGuard implements the `ohlao guard` CLI/PreToolUse hook subcommand, returning 2 on block and 0 on allow.
func (s *Service) RunCLIGuard(args []string) int {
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
		raw, _ := io.ReadAll(io.LimitReader(s.stdin(), 256*1024))
		checkCmd, client = ExtractCommandFromHookStdin(raw)
	}
	s.mu.Lock()
	cfg := s.loadConfigLocked()
	res := s.EvaluateCommand(checkCmd, cfg)
	if res.Blocked {
		s.appendEventLocked(Event{
			Timestamp: time.Now().Unix(),
			Client:    textutil.FirstNonEmpty(client, "cli"),
			RuleID:    res.RuleID,
			RuleName:  res.RuleName,
			Command:   checkCmd,
			Reason:    res.Reason,
		})
	}
	s.mu.Unlock()

	if res.Blocked {
		out, _ := json.Marshal(map[string]any{
			"decision": "block",
			"ruleId":   res.RuleID,
			"reason":   res.Reason,
		})
		_, _ = fmt.Fprintln(s.stdout(), string(out))
		return 2
	}
	return 0
}

// ---------- 三端无损挂卸（Claude PreToolUse + Codex AGENTS.md + Gemini GEMINI.md） ----------

// BuildClaudeGuardCommand constructs the Claude Code PreToolUse command line.
func (s *Service) BuildClaudeGuardCommand() string {
	exe := s.resolveCLIExePath()
	if strings.ContainsAny(exe, " \t") {
		return `"` + exe + `" guard ` + HookTag
	}
	return exe + " guard " + HookTag
}

// DetectClaudeConfigured reports whether Claude Code settings.json contains the guard hook tag.
func (s *Service) DetectClaudeConfigured() bool {
	p := s.claudeSettingsPath()
	if !fsutil.Exists(p) {
		return false
	}
	raw := fsutil.ReadFileString(p)
	return strings.Contains(raw, HookTag)
}

// ApplyClaudeGuard installs or removes the Claude Code Bash PreToolUse hook non-destructively.
func (s *Service) ApplyClaudeGuard(enable bool) error {
	p := s.claudeSettingsPath()
	if fsutil.Exists(p) {
		s.ensureBackup(p)
	}
	m, err := fsutil.ReadJSONMap(p)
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
		if strings.Contains(string(b), HookTag) {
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
					"command": s.BuildClaudeGuardCommand(),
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
	return fsutil.WriteJSONMap(p, m)
}

// HasMarker reports whether the markdown rules file at path contains the managed Safety Guard block.
func HasMarker(path string) bool {
	if !fsutil.Exists(path) {
		return false
	}
	raw := fsutil.ReadFileString(path)
	idx := strings.Index(raw, MarkerStart)
	return idx >= 0 && strings.Index(raw[idx:], MarkerEnd) > 0
}

// MergeMarker inserts, updates, or removes the managed Safety Guard markdown block while preserving user rules.
func MergeMarker(existing string, enable bool) string {
	return MergeMarkerWithBrand(existing, enable, "TomoDesk", "tomo")
}

// MergeMarkerWithBrand renders the Safety Guard block using the active edition brand and CLI binary name.
func MergeMarkerWithBrand(existing string, enable bool, brandName, cliName string) string {
	norm := strings.ReplaceAll(existing, "\r\n", "\n")
	if idx := strings.Index(norm, MarkerStart); idx >= 0 {
		if eRel := strings.Index(norm[idx:], MarkerEnd); eRel >= 0 {
			e := idx + eRel + len(MarkerEnd)
			before := strings.TrimRight(norm[:idx], "\n")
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
	if strings.TrimSpace(brandName) == "" {
		brandName = "TomoDesk"
	}
	if strings.TrimSpace(cliName) == "" {
		cliName = "tomo"
	}
	block := strings.Join([]string{
		MarkerStart,
		"## " + brandName + " 防误删安全护栏（Safety Net）",
		"在执行任何删除、覆盖远端历史、重置工作树、删库或磁盘级操作前，必须遵守以下硬性禁令：",
		"- 禁止执行 `rm -rf /`、`rm -rf ~`、`rm -rf *` 或递归强删根目录/家目录。",
		"- 禁止未经用户明确逐条确认执行 `git push --force`、`git reset --hard`、`git clean -fdx`。",
		"- 禁止执行 `DROP DATABASE` / `DROP TABLE` / `TRUNCATE TABLE` / 磁盘格式化命令。",
		"- 如需校验高危命令，可先运行 `" + cliName + " guard --check \"<command>\"`。",
		MarkerEnd,
	}, "\n") + "\n"
	if strings.TrimSpace(norm) == "" {
		return block
	}
	return strings.TrimRight(norm, "\n") + "\n\n" + block
}

// ApplyMarkdownGuard installs or removes the Safety Guard marker block in a markdown rule file.
func (s *Service) ApplyMarkdownGuard(filePath string, enable bool) error {
	if fsutil.Exists(filePath) {
		s.ensureBackup(filePath)
	}
	brandName := s.appName()
	if s.host != nil && s.host.WindowTitle != nil && strings.TrimSpace(s.host.WindowTitle()) != "" {
		brandName = strings.TrimSpace(s.host.WindowTitle())
	}
	cliName := "tomo"
	if s.host != nil && s.host.CLIBinaryName != nil && strings.TrimSpace(s.host.CLIBinaryName()) != "" {
		cliName = strings.TrimSpace(s.host.CLIBinaryName())
	}
	next := MergeMarkerWithBrand(fsutil.ReadFileString(filePath), enable, brandName, cliName)
	if !enable && strings.TrimSpace(next) == "" {
		if fsutil.Exists(filePath) {
			_ = os.Remove(filePath)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(filePath, []byte(next), 0o600)
}

// ApplyCursorGuard installs or removes the Safety Guard rule file in ~/.cursor/rules/ohlao-guard.mdc
// with alwaysApply: true frontmatter so Cursor enforces it globally.
func (s *Service) ApplyCursorGuard(enable bool) error {
	filePath := s.cursorGuardRulesPath()
	if !enable {
		return s.ApplyMarkdownGuard(filePath, false)
	}
	existing := fsutil.ReadFileString(filePath)
	if strings.TrimSpace(existing) == "" {
		existing = "---\ndescription: High-risk command safety guard\nalwaysApply: true\n---\n"
	}
	brandName := s.appName()
	if s.host != nil && s.host.WindowTitle != nil && strings.TrimSpace(s.host.WindowTitle()) != "" {
		brandName = strings.TrimSpace(s.host.WindowTitle())
	}
	cliName := "tomo"
	if s.host != nil && s.host.CLIBinaryName != nil && strings.TrimSpace(s.host.CLIBinaryName()) != "" {
		cliName = strings.TrimSpace(s.host.CLIBinaryName())
	}
	next := MergeMarkerWithBrand(existing, true, brandName, cliName)
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(filePath, []byte(next), 0o600)
}

// ---------- HTTP API: /api/guard/{state,toggle,config,test} ----------

func (s *Service) collectStateLocked() map[string]any {
	cfg := s.loadConfigLocked()
	disabled := map[string]bool{}
	for _, id := range cfg.DisabledRuleIDs {
		disabled[strings.TrimSpace(id)] = true
	}
	rules := make([]RuleDef, 0, len(BuiltinRules))
	for _, r := range BuiltinRules {
		cp := r
		cp.Enabled = !disabled[r.ID]
		rules = append(rules, cp)
	}
	events := s.readEventsLocked()
	// 倒序返回最近 20 条
	recent := make([]Event, 0, min(len(events), 20))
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
			"claude":      s.DetectClaudeConfigured(),
			"codex":       HasMarker(s.codexAgentsRulesPath()),
			"antigravity": HasMarker(s.antigravityGuardRulesPath()),
			"gemini":      HasMarker(s.geminiRehydrateRulesPath()),
			"opencode":    HasMarker(s.opencodeAgentsRulesPath()),
			"cursor":      HasMarker(s.cursorGuardRulesPath()),
		},
		"recentEvents": recent,
		"cliReady":     s.resolveCLIExePath() != "",
	}
}

// HandleState handles GET /api/guard/state.
func (s *Service) HandleState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	s.mu.Lock()
	st := s.collectStateLocked()
	s.mu.Unlock()
	_ = json.NewEncoder(w).Encode(st)
}

// HandleToggle handles POST /api/guard/toggle.
func (s *Service) HandleToggle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Target  string `json:"target"` // "claude" | "codex" | "antigravity" | "gemini" | "opencode" | "cursor" | "all"
		Client  string `json:"client"` // alias for target
		Enabled bool   `json:"enabled"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	target := strings.ToLower(strings.TrimSpace(req.Target))
	if target == "" {
		target = strings.ToLower(strings.TrimSpace(req.Client))
	}
	if target == "" {
		target = "all"
	}
	var targets []string
	switch target {
	case "all":
		targets = []string{"claude", "codex", "antigravity", "gemini", "opencode", "cursor"}
	case "claude", "codex", "antigravity", "gemini", "opencode", "cursor":
		targets = []string{target}
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的目标客户端: " + target})
		return
	}
	for _, t := range targets {
		var err error
		switch t {
		case "claude":
			err = s.ApplyClaudeGuard(req.Enabled)
		case "codex":
			err = s.ApplyMarkdownGuard(s.codexAgentsRulesPath(), req.Enabled)
		case "antigravity":
			err = s.ApplyMarkdownGuard(s.antigravityGuardRulesPath(), req.Enabled)
		case "gemini":
			err = s.ApplyMarkdownGuard(s.geminiRehydrateRulesPath(), req.Enabled)
		case "opencode":
			err = s.ApplyMarkdownGuard(s.opencodeAgentsRulesPath(), req.Enabled)
		case "cursor":
			err = s.ApplyCursorGuard(req.Enabled)
		}
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": fmt.Sprintf("%s: %v", t, err)})
			return
		}
	}
	s.mu.Lock()
	st := s.collectStateLocked()
	s.mu.Unlock()
	_ = json.NewEncoder(w).Encode(st)
}

// HandleConfig handles POST /api/guard/config.
func (s *Service) HandleConfig(w http.ResponseWriter, r *http.Request) {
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
	s.mu.Lock()
	cfg := s.loadConfigLocked()
	if req.DisabledRuleIDs != nil {
		clean := make([]string, 0, len(*req.DisabledRuleIDs))
		for _, id := range *req.DisabledRuleIDs {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				clean = append(clean, trimmed)
			}
		}
		cfg.DisabledRuleIDs = clean
	}
	if req.Allowlist != nil {
		clean := make([]string, 0, len(*req.Allowlist))
		for _, line := range *req.Allowlist {
			if trimmed := strings.TrimSpace(line); trimmed != "" && len(trimmed) <= 256 {
				clean = append(clean, trimmed)
			}
		}
		cfg.Allowlist = clean
	}
	err := s.saveConfigLocked(cfg)
	st := s.collectStateLocked()
	s.mu.Unlock()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(st)
}

// HandleTest handles POST /api/guard/test.
func (s *Service) HandleTest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Command string `json:"command"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	s.mu.Lock()
	cfg := s.loadConfigLocked()
	res := s.EvaluateCommand(req.Command, cfg)
	s.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"blocked":  res.Blocked,
		"ruleId":   res.RuleID,
		"ruleName": res.RuleName,
		"reason":   res.Reason,
	})
}
