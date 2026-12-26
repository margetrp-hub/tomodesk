package cockpit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"

	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/features/addons"
	"github.com/margetrp-hub/tomodesk/internal/features/memory"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
)

const (
	psUTF8MarkerStart     = "# >>> OHLAO-UTF8-GUARD-START >>>"
	psUTF8MarkerEnd       = "# <<< OHLAO-UTF8-GUARD-END <<<"
	maxDoctorHealJournals = 15
)

type DoctorHealCategory string

const (
	HealCatEnvConflict   DoctorHealCategory = "env_conflict"
	HealCatDeadProxy     DoctorHealCategory = "dead_local_proxy"
	HealCatJSONSyntaxBOM DoctorHealCategory = "json_syntax_bom"
	HealCatPSUTF8Guard   DoctorHealCategory = "powershell_utf8"
	HealCatStaleHook     DoctorHealCategory = "stale_rehydrate_hook"
)

type DoctorHealIssue struct {
	ID          string             `json:"id"`
	Category    DoctorHealCategory `json:"category"`
	Severity    string             `json:"severity"` // "error" | "warn" | "info"
	Title       string             `json:"title"`
	Target      string             `json:"target"`
	Detail      string             `json:"detail"`
	ActionDesc  string             `json:"actionDesc"`
	Reversible  bool               `json:"reversible"`
	envVarName  string
	filePath    string
	hookSubKind string // "claude_rehydrate" | "claude_statusline" | "claude_notify" | "codex_rehydrate"
	allowJSONC  bool
}

type doctorHealBackupItem struct {
	Kind        string `json:"kind"` // "env" | "file"
	Target      string `json:"target"`
	Existed     bool   `json:"existed"`
	ValueEnc    string `json:"valueEnc,omitempty"`
	StoredRel   string `json:"storedRel,omitempty"`
	DisplayDesc string `json:"displayDesc"`
}

type doctorHealJournal struct {
	UndoToken string                 `json:"undoToken"`
	CreatedAt string                 `json:"createdAt"`
	UnixMs    int64                  `json:"unixMs"`
	FixedIDs  []string               `json:"fixedIds"`
	Items     []doctorHealBackupItem `json:"items"`
}

type DoctorUserEnvProvider struct {
	Get    func(name string) (val string, present bool)
	Delete func(name string) error
	Set    func(name, val string) error
}

var (
	DoctorHealMu      sync.Mutex
	doctorHealSeq     uint64
	DoctorEnvOverride *DoctorUserEnvProvider
	singleQuoteTokRe  = regexp.MustCompile(`'([^']+)'`)
	doubleQuoteTokRe  = regexp.MustCompile(`"([^"]+)"`)
)

func IsRunningUnderGoTest() bool {
	return textutil.IsRunningUnderGoTest()
}

func queryWindowsHKCUEnvValue(name string) (string, bool) {
	return host.QueryUserEnv(name)
}

// newWindowsHKCUEnvProvider 严格仅面向 HKCU\Environment 用户级注册表工作：
// 绝不将仅存在于父进程内存或系统 HKLM 的变量误判为可清理项，亦绝不在 Undo 时把非 HKCU 变量写入用户注册表。
func NewWindowsHKCUEnvProvider(
	queryHKCU func(name string) (string, bool),
	deleteHKCU func(name string) error,
	setHKCU func(name, val string) error,
) DoctorUserEnvProvider {
	return DoctorUserEnvProvider{
		Get: func(name string) (string, bool) {
			v, ok := queryHKCU(name)
			if !ok || strings.TrimSpace(v) == "" {
				return "", false
			}
			return v, true
		},
		Delete: func(name string) error {
			if _, ok := queryHKCU(name); !ok {
				return nil
			}
			if err := deleteHKCU(name); err != nil {
				return err
			}
			_ = os.Unsetenv(name)
			return nil
		},
		Set: func(name, val string) error {
			if err := setHKCU(name, val); err != nil {
				return err
			}
			_ = os.Setenv(name, val)
			return nil
		},
	}
}

func DefaultDoctorEnvProvider() DoctorUserEnvProvider {
	if DoctorEnvOverride != nil {
		return *DoctorEnvOverride
	}
	if runtime.GOOS == "windows" && !IsRunningUnderGoTest() {
		return NewWindowsHKCUEnvProvider(
			queryWindowsHKCUEnvValue,
			func(name string) error {
				if strings.TrimSpace(name) == "" {
					return fmt.Errorf("环境变量名为空")
				}
				if err := host.DeleteUserEnv(name); err != nil {
					return fmt.Errorf("清理用户环境变量 %s 失败: %w", name, err)
				}
				return nil
			},
			func(name, val string) error {
				if err := host.SetUserEnv(name, val, strings.Contains(val, "%")); err != nil {
					return fmt.Errorf("恢复用户环境变量 %s 失败: %w", name, err)
				}
				return nil
			},
		)
	}
	// 测试环境或非 Windows 进程内安全沙箱回退
	return DoctorUserEnvProvider{
		Get: func(name string) (string, bool) {
			v, ok := os.LookupEnv(name)
			if !ok || strings.TrimSpace(v) == "" {
				return "", false
			}
			return v, true
		},
		Delete: func(name string) error {
			return os.Unsetenv(name)
		},
		Set: func(name, val string) error {
			return os.Setenv(name, val)
		},
	}
}

// ---------- 1. 五类高频故障探测 ----------

var healableConflictEnvSpecs = []struct {
	name     string
	affects  string
	isSecret bool
	reason   string
}{
	{"OPENAI_BASE_URL", "Codex / OpenCode", false, "残留全局地址会覆盖客户端配置文件中的 OHLAO 节点"},
	{"OPENAI_API_BASE", "OpenAI SDK / CLI", false, "旧版全局 API 地址可能劫持本地转发请求"},
	{"OPENAI_API_KEY", "Codex / OpenCode", true, "全局环境变量优先级高于客户端本地分组配置"},
	{"ANTHROPIC_BASE_URL", "Claude Code", false, "全局地址会覆盖 ~/.claude/settings.json 网关节点"},
	{"ANTHROPIC_API_KEY", "Claude Code", true, "与 ANTHROPIC_AUTH_TOKEN 冲突易触发 401 Auth conflict"},
	{"ANTHROPIC_AUTH_TOKEN", "Claude Code", true, "全局 Token 会锁定单一分组，使助手一键切组失效"},
	{"GEMINI_API_BASE", "Gemini CLI", false, "残留全局 Gemini 地址会覆盖 ~/.gemini/.env"},
	{"GOOGLE_GEMINI_BASE_URL", "Gemini CLI", false, "全局地址优先级高于 ~/.gemini/.env"},
	{"GEMINI_API_KEY", "Gemini CLI", true, "全局密钥优先级高于 ~/.gemini/.env"},
}

func ScanEnvConflictHealIssues(envProv DoctorUserEnvProvider) []DoctorHealIssue {
	var out []DoctorHealIssue
	for _, sp := range healableConflictEnvSpecs {
		val, ok := envProv.Get(sp.name)
		if !ok || strings.TrimSpace(val) == "" {
			continue
		}
		sev := "error"
		if !sp.isSecret && platforms.IsOHLAOURL(val) {
			sev = "warn"
		}
		masked := maskEnvValue(val, sp.isSecret)
		out = append(out, DoctorHealIssue{
			ID:         "env_conflict:" + sp.name,
			Category:   HealCatEnvConflict,
			Severity:   sev,
			Title:      fmt.Sprintf("冲突环境变量 %s", sp.name),
			Target:     sp.name,
			Detail:     fmt.Sprintf("当前值 %s（影响 %s）：%s", masked, sp.affects, sp.reason),
			ActionDesc: fmt.Sprintf("加密备份原值后清理用户级环境变量 %s，释放客户端配置优先级", sp.name),
			Reversible: true,
			envVarName: sp.name,
		})
	}
	return out
}

func parseLoopbackProxyEndpoint(raw string) (host, port string, isLoopback bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", false
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := neturl.Parse(s)
	if err != nil || u.Host == "" {
		return "", "", false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	p := strings.TrimSpace(u.Port())
	if p == "" {
		return "", "", false
	}
	if h == "127.0.0.1" || h == "localhost" || h == "::1" {
		return h, p, true
	}
	return h, p, false
}

func isLocalPortListening(host, port string) bool {
	dialHost := host
	if dialHost == "localhost" {
		dialHost = "127.0.0.1"
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(dialHost, port), 300*time.Millisecond)
	if err != nil {
		if host == "localhost" {
			if c6, err6 := net.DialTimeout("tcp", net.JoinHostPort("::1", port), 200*time.Millisecond); err6 == nil {
				_ = c6.Close()
				return true
			}
		}
		return false
	}
	_ = conn.Close()
	return true
}

func scanDeadProxyHealIssues(envProv DoctorUserEnvProvider) []DoctorHealIssue {
	var out []DoctorHealIssue
	seenUpper := map[string]bool{}
	for _, pvar := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy"} {
		if runtime.GOOS == "windows" {
			up := strings.ToUpper(pvar)
			if seenUpper[up] {
				continue
			}
		}
		val, ok := envProv.Get(pvar)
		if !ok || strings.TrimSpace(val) == "" {
			continue
		}
		host, port, isLoop := parseLoopbackProxyEndpoint(val)
		if !isLoop {
			continue
		}
		if isLocalPortListening(host, port) {
			continue
		}
		if runtime.GOOS == "windows" {
			seenUpper[strings.ToUpper(pvar)] = true
		}
		safeDisp := fmt.Sprintf("%s:%s", host, port)
		out = append(out, DoctorHealIssue{
			ID:         "dead_local_proxy:" + pvar,
			Category:   HealCatDeadProxy,
			Severity:   "error",
			Title:      fmt.Sprintf("失效本机死代理 %s", pvar),
			Target:     pvar,
			Detail:     fmt.Sprintf("%s 指向本机未监听端口 %s，会导致全端 API 请求直接连接被拒或超时", pvar, safeDisp),
			ActionDesc: fmt.Sprintf("加密备份并清理失效代理变量 %s（随时可一键恢复）", pvar),
			Reversible: true,
			envVarName: pvar,
		})
	}
	return out
}

// removeBOMAndTrailingCommasPreserveLayout 仅剥离 UTF-8 BOM 与对象/数组闭括号前的非法尾逗号，原样保留缩进与键顺序。
func removeBOMAndTrailingCommasPreserveLayout(raw []byte, allowComments bool) (repaired []byte, needFix bool, reason string) {
	if len(raw) == 0 {
		return raw, false, ""
	}
	hasBOM := bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	body := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if len(bytes.TrimSpace(body)) == 0 {
		return raw, false, ""
	}

	if !hasBOM && json.Valid(body) {
		return raw, false, ""
	}

	// 扫描并移除非字符串、非注释上下文中的尾随逗号
	var clean bytes.Buffer
	inStr := false
	escaped := false
	removedComma := false
	n := len(body)

	for i := 0; i < n; i++ {
		c := body[i]
		if inStr {
			clean.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			clean.WriteByte(c)
			continue
		}
		if allowComments && c == '/' && i+1 < n && body[i+1] == '/' {
			start := i
			i += 2
			for i < n && body[i] != '\n' {
				i++
			}
			clean.Write(body[start:i])
			if i < n {
				clean.WriteByte('\n')
			}
			continue
		}
		if allowComments && c == '/' && i+1 < n && body[i+1] == '*' {
			start := i
			i += 2
			for i+1 < n && !(body[i] == '*' && body[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			clean.Write(body[start:i])
			i--
			continue
		}
		if c == ',' {
			j := i + 1
			for j < n {
				if body[j] == ' ' || body[j] == '\t' || body[j] == '\r' || body[j] == '\n' {
					j++
					continue
				}
				if body[j] == '/' && j+1 < n && body[j+1] == '/' {
					j += 2
					for j < n && body[j] != '\n' {
						j++
					}
					continue
				}
				if body[j] == '/' && j+1 < n && body[j+1] == '*' {
					j += 2
					for j+1 < n && !(body[j] == '*' && body[j+1] == '/') {
						j++
					}
					if j+1 < n {
						j += 2
					}
					continue
				}
				break
			}
			if j < n && (body[j] == '}' || body[j] == ']') {
				removedComma = true
				continue
			}
		}
		clean.WriteByte(c)
	}

	candidate := clean.Bytes()
	validAfter := false
	if allowComments {
		validAfter = json.Valid(stripJSONCommentsAndTrailingCommas(candidate))
	} else {
		validAfter = json.Valid(candidate)
		if !validAfter {
			// 标准严格 JSON 文件中若混入 // 注释导致客户端崩溃，剥离注释后再验
			strippedAll := stripJSONCommentsAndTrailingCommas(body)
			if json.Valid(strippedAll) {
				candidate = strippedAll
				validAfter = true
				removedComma = true
			}
		}
	}

	if !validAfter || (!hasBOM && !removedComma) {
		return raw, false, ""
	}

	var reasons []string
	if hasBOM {
		reasons = append(reasons, "UTF-8 BOM 头")
	}
	if removedComma {
		reasons = append(reasons, "JSON 尾随逗号/非标注释")
	}
	return candidate, true, strings.Join(reasons, "与")
}

func scanJSONConfigHealIssues() []DoctorHealIssue {
	candidates := []struct {
		id         string
		display    string
		path       string
		allowJSONC bool
	}{
		{"claude_settings", "~/.claude/settings.json", clientpaths.ClaudeSettingsPath(), false},
		{"claude_root", "~/.claude.json", filepath.Join(host.HomeDir(), ".claude.json"), false},
		{"opencode_cfg", "~/.config/opencode/opencode.json", clientpaths.OpenCodeConfigPath(), true},
		{"gemini_settings", "~/.gemini/settings.json", filepath.Join(clientpaths.GeminiDir(), "settings.json"), false},
		{"ag_mcp", "~/.gemini/antigravity/mcp_config.json", filepath.Join(clientpaths.GeminiDir(), "antigravity", "mcp_config.json"), false},
		{"cursor_mcp", "~/.cursor/mcp.json", filepath.Join(host.HomeDir(), ".cursor", "mcp.json"), false},
		{"qwen_settings", "~/.qwen/settings.json", clientpaths.QwenSettingsPath(), false},
		{"openclaw_cfg", "~/.openclaw/openclaw.json", clientpaths.OpenClawConfigPath(), true},
		{"codebuddy_models", "~/.codebuddy/models.json", clientpaths.CodeBuddyModelsPath(), false},
		{"droid_settings", "~/.factory/settings.json", clientpaths.DroidSettingsPath(), false},
		{"zed_settings", "zed/settings.json", clientpaths.ZedSettingsPath(), true},
		{"chatbox_cfg", "chatbox/config.json", clientpaths.ChatboxConfigPath(), false},
		{"nisoo_prov", "nisoo/ohlao-provider.json", clientpaths.NisooProviderConfigPath(), false},
		{"pi_models", "~/.pi/agent/models.json", filepath.Join(clientpaths.PiAgentDir(), "models.json"), false},
		{"pi_settings", "~/.pi/agent/settings.json", filepath.Join(clientpaths.PiAgentDir(), "settings.json"), false},
		{"magpie_prov", "~/.config/magpie/providers.json", clientpaths.MagpieProvidersPath(), false},
	}

	var out []DoctorHealIssue
	for _, c := range candidates {
		fi, err := os.Stat(c.path)
		if err != nil || fi.IsDir() || fi.Size() == 0 || fi.Size() > 8*1024*1024 {
			continue
		}
		raw, err := os.ReadFile(c.path)
		if err != nil {
			continue
		}
		_, needFix, reason := removeBOMAndTrailingCommasPreserveLayout(raw, c.allowJSONC)
		if !needFix {
			continue
		}
		out = append(out, DoctorHealIssue{
			ID:         "json_syntax_bom:" + c.id,
			Category:   HealCatJSONSyntaxBOM,
			Severity:   "error",
			Title:      fmt.Sprintf("修复 %s 的 %s", c.display, reason),
			Target:     c.display,
			Detail:     fmt.Sprintf("检测到 %s 含 %s，可能导致客户端启动报 JSON 解析错误或配置失效", c.display, reason),
			ActionDesc: fmt.Sprintf("原样备份 %s 后精准剥离 %s，保留全部键顺序与配置项", c.display, reason),
			Reversible: true,
			filePath:   c.path,
			allowJSONC: c.allowJSONC,
		})
	}
	return out
}

func ResolvePowerShellProfileForHeal() string {
	if custom := strings.TrimSpace(os.Getenv("AG_PS_PROFILE_PATH")); custom != "" {
		return custom
	}
	if runtime.GOOS != "windows" {
		return ""
	}
	h := strings.TrimSpace(host.HomeDir())
	if h == "" {
		return ""
	}
	return filepath.Join(h, "Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1")
}

func BuildPowerShellUTF8Block() string {
	return strings.Join([]string{
		psUTF8MarkerStart,
		"[Console]::InputEncoding  = [System.Text.UTF8Encoding]::new($false)",
		"[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)",
		"$OutputEncoding = [Console]::OutputEncoding",
		psUTF8MarkerEnd,
	}, "\r\n")
}

func HasPowerShellUTF8Protection(content string) bool {
	if strings.Contains(content, psUTF8MarkerStart) && strings.Contains(content, psUTF8MarkerEnd) {
		return true
	}
	low := strings.ToLower(content)
	return strings.Contains(low, "[console]::outputencoding") && strings.Contains(low, "utf8")
}

func MergePowerShellUTF8Content(existing string, enable bool) (string, bool) {
	sIdx := strings.Index(existing, psUTF8MarkerStart)
	eIdx := -1
	if sIdx >= 0 {
		if rel := strings.Index(existing[sIdx:], psUTF8MarkerEnd); rel >= 0 {
			eIdx = sIdx + rel + len(psUTF8MarkerEnd)
		}
	}
	nl := "\r\n"
	if existing != "" && !strings.Contains(existing, "\r\n") {
		nl = "\n"
	}
	block := strings.ReplaceAll(BuildPowerShellUTF8Block(), "\r\n", nl)

	if !enable {
		if sIdx < 0 || eIdx < 0 {
			return existing, false
		}
		before := strings.TrimRight(existing[:sIdx], " \t\r\n")
		after := strings.TrimLeft(existing[eIdx:], "\r\n")
		if before == "" && after == "" {
			return "", true
		}
		if before == "" {
			return after, true
		}
		if after == "" {
			return before + nl, true
		}
		return before + nl + after, true
	}

	if HasPowerShellUTF8Protection(existing) {
		return existing, false
	}
	trimmed := strings.TrimRight(existing, " \t\r\n")
	if trimmed == "" {
		return block + nl, true
	}
	return trimmed + nl + nl + block + nl, true
}

func scanPowerShellUTF8HealIssues() []DoctorHealIssue {
	psPath := ResolvePowerShellProfileForHeal()
	if psPath == "" {
		return nil
	}
	raw := fsutil.ReadFileString(psPath)
	if HasPowerShellUTF8Protection(raw) {
		return nil
	}
	disp := anonymizePortablePath(psPath)
	return []DoctorHealIssue{
		{
			ID:         "powershell_utf8:profile",
			Category:   HealCatPSUTF8Guard,
			Severity:   "warn",
			Title:      "PowerShell 终端缺少 UTF-8 乱码防护",
			Target:     disp,
			Detail:     "Windows PowerShell 默认使用本地代码页（如 GBK/CP936），易导致 Claude Code / Codex 管道与钩子中文输出乱码",
			ActionDesc: fmt.Sprintf("向 %s 幂等追加带标记的 UTF-8 无 BOM 编码守护块（支持一键无损撤销）", disp),
			Reversible: true,
			filePath:   psPath,
		},
	}
}

func commandHasMissingPathToken(cmd string) (bool, string) {
	checkToken := func(raw string) (bool, string) {
		tok := strings.TrimSpace(raw)
		if tok == "" || strings.HasPrefix(tok, "& ") || strings.HasPrefix(tok, "-") {
			return false, ""
		}
		norm := filepath.FromSlash(tok)
		low := strings.ToLower(norm)
		looksLikeFile := filepath.IsAbs(norm) ||
			strings.HasSuffix(low, ".exe") ||
			strings.HasSuffix(low, ".mjs") ||
			strings.HasSuffix(low, ".js")
		if !looksLikeFile {
			return false, ""
		}
		if !fsutil.Exists(norm) {
			return true, anonymizePortablePath(norm)
		}
		return false, ""
	}

	for _, m := range singleQuoteTokRe.FindAllStringSubmatch(cmd, -1) {
		if len(m) == 2 {
			if missing, bad := checkToken(m[1]); missing {
				return true, bad
			}
		}
	}
	for _, m := range doubleQuoteTokRe.FindAllStringSubmatch(cmd, -1) {
		if len(m) == 2 {
			if missing, bad := checkToken(m[1]); missing {
				return true, bad
			}
		}
	}
	return false, ""
}

func scanStaleRehydrateHookIssues() []DoctorHealIssue {
	var out []DoctorHealIssue

	// 1. 检查 Claude Code settings.json 中的 OHLAO SessionStart 与 statusLine 路径是否失效
	claudePath := clientpaths.ClaudeSettingsPath()
	if m, err := fsutil.ReadJSONMap(claudePath); err == nil && len(m) > 0 {
		if memory.IsOhlaoStatusLineValue(m["statusLine"]) {
			if sm, ok := m["statusLine"].(map[string]any); ok {
				cmd, _ := sm["command"].(string)
				if missing, badPath := commandHasMissingPathToken(cmd); missing {
					out = append(out, DoctorHealIssue{
						ID:          "stale_rehydrate_hook:claude_statusline",
						Category:    HealCatStaleHook,
						Severity:    "error",
						Title:       "Claude Code 状态栏命令指向失效旧路径",
						Target:      "~/.claude/settings.json (statusLine)",
						Detail:      fmt.Sprintf("检测到原可执行路径已不存在：%s", badPath),
						ActionDesc:  "备份 ~/.claude/settings.json 后自动重指向当前有效的 ohlao 可执行程序",
						Reversible:  true,
						filePath:    claudePath,
						hookSubKind: "claude_statusline",
					})
				}
			}
		}

		if hooksMap, ok := m["hooks"].(map[string]any); ok && hooksMap != nil {
			if sessArr, ok := hooksMap["SessionStart"].([]any); ok {
				staleReh := false
				staleReason := ""
				for _, entry := range sessArr {
					em, ok := entry.(map[string]any)
					if !ok || em == nil {
						continue
					}
					if cmd, ok := em["command"].(string); ok && memory.IsOhlaoRehydrateCommand(cmd) {
						if missing, bp := commandHasMissingPathToken(cmd); missing {
							staleReh, staleReason = true, bp
							break
						}
					}
					if inner, ok := em["hooks"].([]any); ok {
						for _, h := range inner {
							if hm, ok2 := h.(map[string]any); ok2 && hm != nil {
								if cmd, _ := hm["command"].(string); memory.IsOhlaoRehydrateCommand(cmd) {
									if missing, bp := commandHasMissingPathToken(cmd); missing {
										staleReh, staleReason = true, bp
										break
									}
								}
							}
						}
					}
				}
				if staleReh {
					out = append(out, DoctorHealIssue{
						ID:          "stale_rehydrate_hook:claude_rehydrate",
						Category:    HealCatStaleHook,
						Severity:    "error",
						Title:       "Claude Code 记忆回灌 Hook 指向失效旧路径",
						Target:      "~/.claude/settings.json (hooks.SessionStart)",
						Detail:      fmt.Sprintf("检测到 Hook 引用的路径已失效：%s", staleReason),
						ActionDesc:  "备份配置文件并重指向当前有效的 Node.js 与内置 rehydrate_hook.mjs",
						Reversible:  true,
						filePath:    claudePath,
						hookSubKind: "claude_rehydrate",
					})
				}
			}

			if stopArr, ok := hooksMap["Stop"].([]any); ok {
				staleStop := false
				staleStopReason := ""
				for _, entry := range stopArr {
					em, ok := entry.(map[string]any)
					if !ok || em == nil {
						continue
					}
					if cmd, ok := em["command"].(string); ok && memory.IsOhlaoNotifyCommand(cmd) {
						if missing, bp := commandHasMissingPathToken(cmd); missing {
							staleStop, staleStopReason = true, bp
							break
						}
					}
					if inner, ok := em["hooks"].([]any); ok {
						for _, h := range inner {
							if hm, ok2 := h.(map[string]any); ok2 && hm != nil {
								if cmd, _ := hm["command"].(string); memory.IsOhlaoNotifyCommand(cmd) {
									if missing, bp := commandHasMissingPathToken(cmd); missing {
										staleStop, staleStopReason = true, bp
										break
									}
								}
							}
						}
					}
				}
				if staleStop {
					out = append(out, DoctorHealIssue{
						ID:          "stale_rehydrate_hook:claude_notify",
						Category:    HealCatStaleHook,
						Severity:    "warn",
						Title:       "Claude Code 完工音效通知 Hook (hooks.Stop) 指向失效旧路径",
						Target:      "~/.claude/settings.json (hooks.Stop)",
						Detail:      fmt.Sprintf("检测到 ohlao notify 引用的可执行路径已失效：%s", staleStopReason),
						ActionDesc:  "备份 ~/.claude/settings.json 后自动重指向当前有效的 ohlao 可执行程序",
						Reversible:  true,
						filePath:    claudePath,
						hookSubKind: "claude_notify",
					})
				}
			}
		}
	}

	// 2. 检查 Codex AGENTS.md + hooks/ohlao-rehydrate.mjs
	codexAgents := memory.CodexAgentsRulesPath()
	if memory.HasRehydrateMarkerBlock(codexAgents) {
		rawAgents := fsutil.ReadFileString(codexAgents)
		sIdx := strings.Index(rawAgents, memory.RehydrateMarkerStart)
		eIdx := strings.Index(rawAgents, memory.RehydrateMarkerEnd)
		block := ""
		if sIdx >= 0 && eIdx > sIdx {
			block = rawAgents[sIdx : eIdx+len(memory.RehydrateMarkerEnd)]
		}
		helperPath := memory.CodexRehydrateHelperScriptPath()
		stale := !fsutil.Exists(helperPath)
		bad := anonymizePortablePath(helperPath)
		if !stale {
			if m, bp := commandHasMissingPathToken(block); m {
				stale, bad = true, bp
			} else if m2, bp2 := commandHasMissingPathToken(fsutil.ReadFileString(helperPath)); m2 {
				stale, bad = true, bp2
			}
		}
		if stale {
			out = append(out, DoctorHealIssue{
				ID:          "stale_rehydrate_hook:codex_rehydrate",
				Category:    HealCatStaleHook,
				Severity:    "warn",
				Title:       "Codex 记忆回灌辅助脚本路径已失效",
				Target:      "$CODEX_HOME/AGENTS.md",
				Detail:      fmt.Sprintf("检测到旧路径不存在：%s", bad),
				ActionDesc:  "自动重新释放运行时回灌脚本并修正 $CODEX_HOME/AGENTS.md 标记块路径",
				Reversible:  true,
				filePath:    codexAgents,
				hookSubKind: "codex_rehydrate",
			})
		}
	}

	return out
}

func ScanDoctorHealIssues() []DoctorHealIssue {
	envProv := DefaultDoctorEnvProvider()
	var issues []DoctorHealIssue
	issues = append(issues, ScanEnvConflictHealIssues(envProv)...)
	issues = append(issues, scanDeadProxyHealIssues(envProv)...)
	issues = append(issues, scanJSONConfigHealIssues()...)
	issues = append(issues, scanPowerShellUTF8HealIssues()...)
	issues = append(issues, scanStaleRehydrateHookIssues()...)
	if issues == nil {
		issues = []DoctorHealIssue{}
	}
	return issues
}

// ---------- 2. 持久化自愈备份日志与一键修复 / 一键撤销 ----------

func DoctorHealRootDir() string {
	return filepath.Join(host.AppDataDir(), host.AppName(), "doctor-heal-backups")
}

func resolveDoctorJournalDirSafe(token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 128 || token == "." || token == ".." || strings.ContainsAny(token, `/\:`) || strings.Contains(token, "..") {
		return "", fmt.Errorf("无效的环境修复撤销令牌")
	}
	root := filepath.Clean(DoctorHealRootDir())
	full := filepath.Join(root, token)
	if filepath.Dir(full) != root {
		return "", fmt.Errorf("环境修复备份路径越界")
	}
	return full, nil
}

func listDoctorHealJournalsLocked() []doctorHealJournal {
	entries, err := os.ReadDir(DoctorHealRootDir())
	if err != nil {
		return nil
	}
	var out []doctorHealJournal
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(DoctorHealRootDir(), e.Name(), "manifest.json"))
		if rerr != nil {
			continue
		}
		var j doctorHealJournal
		if json.Unmarshal(raw, &j) == nil && j.UndoToken != "" {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UnixMs != out[j].UnixMs {
			return out[i].UnixMs > out[j].UnixMs
		}
		return out[i].UndoToken > out[j].UndoToken
	})
	return out
}

func ApplyDoctorHealIssues(selectedIDs []string, selectedCategories []string) (fixed []DoctorHealIssue, errs []string, undoToken string, remaining []DoctorHealIssue) {
	DoctorHealMu.Lock()
	defer DoctorHealMu.Unlock()

	all := ScanDoctorHealIssues()
	if len(all) == 0 {
		return []DoctorHealIssue{}, []string{}, "", []DoctorHealIssue{}
	}

	idFilter := map[string]bool{}
	for _, id := range selectedIDs {
		if t := strings.TrimSpace(id); t != "" {
			idFilter[t] = true
		}
	}
	catFilter := map[string]bool{}
	for _, c := range selectedCategories {
		if t := strings.TrimSpace(c); t != "" {
			catFilter[t] = true
		}
	}
	matchAll := len(idFilter) == 0 && len(catFilter) == 0

	var toFix []DoctorHealIssue
	for _, iss := range all {
		if matchAll || idFilter[iss.ID] || catFilter[string(iss.Category)] {
			toFix = append(toFix, iss)
		}
	}
	if len(toFix) == 0 {
		return []DoctorHealIssue{}, []string{}, "", all
	}

	now := time.Now()
	doctorHealSeq++
	token := fmt.Sprintf("heal-%s-%d", now.Format("20060102-150405"), doctorHealSeq)
	jDir, err := resolveDoctorJournalDirSafe(token)
	if err != nil {
		return []DoctorHealIssue{}, []string{err.Error()}, "", all
	}
	filesDir := filepath.Join(jDir, "files")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		return []DoctorHealIssue{}, []string{"创建修复备份目录失败: " + err.Error()}, "", all
	}

	envProv := DefaultDoctorEnvProvider()
	backedUpFiles := map[string]bool{}
	var backupItems []doctorHealBackupItem
	fileSlotIdx := 0

	backupFileOnce := func(path, desc string) error {
		cleanP := filepath.Clean(path)
		if backedUpFiles[cleanP] {
			return nil
		}
		raw, rerr := os.ReadFile(cleanP)
		if rerr != nil {
			if os.IsNotExist(rerr) {
				backedUpFiles[cleanP] = true
				backupItems = append(backupItems, doctorHealBackupItem{
					Kind:        "file",
					Target:      cleanP,
					Existed:     false,
					DisplayDesc: desc,
				})
				return nil
			}
			return rerr
		}
		fileSlotIdx++
		rel := fmt.Sprintf("files/f%02d.bak", fileSlotIdx)
		if werr := writeSecureSnapshotFile(filepath.Join(jDir, filepath.FromSlash(rel)), raw); werr != nil {
			return werr
		}
		backedUpFiles[cleanP] = true
		backupItems = append(backupItems, doctorHealBackupItem{
			Kind:        "file",
			Target:      cleanP,
			Existed:     true,
			StoredRel:   rel,
			DisplayDesc: desc,
		})
		return nil
	}

	backupEnvOnce := func(varName string) error {
		val, present := envProv.Get(varName)
		if !present {
			return nil
		}
		enc, perr := host.Protect([]byte(val))
		if perr != nil {
			return fmt.Errorf("加密备份环境变量 %s 失败: %w", varName, perr)
		}
		backupItems = append(backupItems, doctorHealBackupItem{
			Kind:        "env",
			Target:      varName,
			Existed:     true,
			ValueEnc:    enc,
			DisplayDesc: "环境变量 " + varName,
		})
		return nil
	}

	var fixedIDs []string
	for _, iss := range toFix {
		switch iss.Category {
		case HealCatEnvConflict, HealCatDeadProxy:
			if berr := backupEnvOnce(iss.envVarName); berr != nil {
				errs = append(errs, berr.Error())
				continue
			}
			if derr := envProv.Delete(iss.envVarName); derr != nil {
				errs = append(errs, derr.Error())
				continue
			}
			fixed = append(fixed, iss)
			fixedIDs = append(fixedIDs, iss.ID)

		case HealCatJSONSyntaxBOM:
			raw, rerr := os.ReadFile(iss.filePath)
			if rerr != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", iss.Target, rerr))
				continue
			}
			repaired, need, _ := removeBOMAndTrailingCommasPreserveLayout(raw, iss.allowJSONC)
			if !need {
				continue
			}
			if berr := backupFileOnce(iss.filePath, iss.Target); berr != nil {
				errs = append(errs, fmt.Sprintf("备份 %s 失败: %v", iss.Target, berr))
				continue
			}
			_ = clientpaths.BackupOnce(iss.filePath)
			if werr := fsutil.AtomicWriteFile(iss.filePath, repaired, 0o600); werr != nil {
				errs = append(errs, fmt.Sprintf("写入 %s 失败: %v", iss.Target, werr))
				continue
			}
			fixed = append(fixed, iss)
			fixedIDs = append(fixedIDs, iss.ID)

		case HealCatPSUTF8Guard:
			if berr := backupFileOnce(iss.filePath, iss.Target); berr != nil {
				errs = append(errs, fmt.Sprintf("备份 PowerShell Profile 失败: %v", berr))
				continue
			}
			cur := fsutil.ReadFileString(iss.filePath)
			updated, changed := MergePowerShellUTF8Content(cur, true)
			if changed {
				if werr := fsutil.AtomicWriteFile(iss.filePath, []byte(updated), 0o600); werr != nil {
					errs = append(errs, fmt.Sprintf("更新 PowerShell Profile 失败: %v", werr))
					continue
				}
			}
			fixed = append(fixed, iss)
			fixedIDs = append(fixedIDs, iss.ID)

		case HealCatStaleHook:
			needScript := iss.hookSubKind != "claude_statusline" && iss.hookSubKind != "claude_notify"
			var scriptPath string
			if needScript {
				var serr error
				scriptPath, serr = memory.EnsureRehydrateRuntimeScript()
				if serr != nil {
					errs = append(errs, fmt.Sprintf("释放回灌运行时脚本失败: %v", serr))
					continue
				}
			}
			if berr := backupFileOnce(iss.filePath, iss.Target); berr != nil {
				errs = append(errs, fmt.Sprintf("备份 %s 失败: %v", iss.Target, berr))
				continue
			}
			if iss.hookSubKind == "codex_rehydrate" {
				_ = backupFileOnce(memory.CodexRehydrateHelperScriptPath(), "$CODEX_HOME/hooks/ohlao-rehydrate.mjs")
			}
			var herr error
			switch iss.hookSubKind {
			case "claude_statusline":
				herr = memory.ApplyClaudeStatusline(true)
			case "claude_notify":
				herr = memory.ApplyClaudeNotifyHook(true)
			case "claude_rehydrate":
				herr = memory.ApplyClaudeRehydrateHook(true, scriptPath)
			case "codex_rehydrate":
				herr = memory.ApplyCodexRehydrate(true, scriptPath)
			case "dsh_rehydrate":
				herr = memory.ApplyDSHRehydrate(true, scriptPath)
			}
			if herr != nil {
				errs = append(errs, fmt.Sprintf("重指向 %s 失败: %v", iss.Target, herr))
				continue
			}
			fixed = append(fixed, iss)
			fixedIDs = append(fixedIDs, iss.ID)
		}
	}

	if len(fixed) == 0 {
		_ = addons.RemoveTargetSafe(jDir)
		return []DoctorHealIssue{}, errs, "", ScanDoctorHealIssues()
	}

	journal := doctorHealJournal{
		UndoToken: token,
		CreatedAt: now.Format(time.RFC3339),
		UnixMs:    now.UnixMilli(),
		FixedIDs:  fixedIDs,
		Items:     backupItems,
	}
	if jb, jerr := fsutil.MarshalJSONPrettyNoEscape(journal); jerr == nil {
		_ = writeSecureSnapshotFile(filepath.Join(jDir, "manifest.json"), jb)
	}

	// 裁剪最老的自愈日志，最多保留 15 份
	journals := listDoctorHealJournalsLocked()
	if len(journals) > maxDoctorHealJournals {
		for _, old := range journals[maxDoctorHealJournals:] {
			if oldDir, oerr := resolveDoctorJournalDirSafe(old.UndoToken); oerr == nil {
				_ = addons.RemoveTargetSafe(oldDir)
			}
		}
	}

	if fixed == nil {
		fixed = []DoctorHealIssue{}
	}
	if errs == nil {
		errs = []string{}
	}
	return fixed, errs, token, ScanDoctorHealIssues()
}

func UndoDoctorHealJournal(undoToken string) (restored []string, errs []string, err error) {
	DoctorHealMu.Lock()
	defer DoctorHealMu.Unlock()

	undoToken = strings.TrimSpace(undoToken)
	if undoToken == "" {
		journals := listDoctorHealJournalsLocked()
		if len(journals) == 0 {
			return nil, nil, fmt.Errorf("当前没有可撤销的自动修复记录")
		}
		undoToken = journals[0].UndoToken
	}

	jDir, err := resolveDoctorJournalDirSafe(undoToken)
	if err != nil {
		return nil, nil, err
	}
	mRaw, rerr := os.ReadFile(filepath.Join(jDir, "manifest.json"))
	if rerr != nil {
		return nil, nil, fmt.Errorf("自动修复撤销记录不存在或已过期: %s", undoToken)
	}
	var journal doctorHealJournal
	if jerr := json.Unmarshal(mRaw, &journal); jerr != nil {
		return nil, nil, fmt.Errorf("解析自动修复撤销清单失败")
	}

	envProv := DefaultDoctorEnvProvider()
	// 逆序回放还原，保证同一文件多次操作回到最原始状态
	for i := len(journal.Items) - 1; i >= 0; i-- {
		it := journal.Items[i]
		switch it.Kind {
		case "env":
			if !it.Existed || it.ValueEnc == "" {
				continue
			}
			plain, uerr := host.Unprotect(it.ValueEnc)
			if uerr != nil {
				errs = append(errs, fmt.Sprintf("%s: 解密原值失败", it.DisplayDesc))
				continue
			}
			if serr := envProv.Set(it.Target, string(plain)); serr != nil {
				errs = append(errs, serr.Error())
				continue
			}
			restored = append(restored, it.DisplayDesc)

		case "file":
			if !it.Existed {
				// 若原文件不存在（如新建的 PowerShell Profile），若仅含守护块则删除，否则仅剥离守护块
				if cur := fsutil.ReadFileString(it.Target); cur != "" {
					stripped, changed := MergePowerShellUTF8Content(cur, false)
					if changed && strings.TrimSpace(stripped) != "" {
						_ = fsutil.AtomicWriteFile(it.Target, []byte(stripped), 0o600)
					} else {
						_ = os.Remove(it.Target)
					}
				}
				restored = append(restored, it.DisplayDesc)
				continue
			}
			relClean := filepath.FromSlash(strings.TrimPrefix(it.StoredRel, "/"))
			if strings.Contains(relClean, "..") {
				continue
			}
			origBytes, berr := os.ReadFile(filepath.Join(jDir, relClean))
			if berr != nil {
				errs = append(errs, fmt.Sprintf("%s: 读取备份文件失败", it.DisplayDesc))
				continue
			}
			if werr := fsutil.AtomicWriteFile(it.Target, origBytes, 0o600); werr != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", it.DisplayDesc, werr))
				continue
			}
			restored = append(restored, it.DisplayDesc)
		}
	}

	_ = addons.RemoveTargetSafe(jDir)
	if restored == nil {
		restored = []string{}
	}
	if errs == nil {
		errs = []string{}
	}
	return restored, errs, nil
}

// ---------- 3. HTTP 接口与 CLI 自愈入口 ----------

func HandleDoctorHealPreview(w http.ResponseWriter, r *http.Request) {
	issues := ScanDoctorHealIssues()
	DoctorHealMu.Lock()
	journals := listDoctorHealJournalsLocked()
	lastUndo := ""
	if len(journals) > 0 {
		lastUndo = journals[0].UndoToken
	}
	DoctorHealMu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"count":      len(issues),
		"healthy":    len(issues) == 0,
		"issues":     issues,
		"latestUndo": lastUndo,
		"checkedAt":  time.Now().Format(time.RFC3339),
	})
}

func HandleDoctorHealApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs        []string `json:"ids"`
		Categories []string `json:"categories"`
		DryRun     bool     `json:"dryRun"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&body)
	}
	w.Header().Set("Content-Type", "application/json")

	if body.DryRun {
		issues := ScanDoctorHealIssues()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"dryRun":  true,
			"count":   len(issues),
			"healthy": len(issues) == 0,
			"issues":  issues,
		})
		return
	}

	fixed, errs, undoToken, remaining := ApplyDoctorHealIssues(body.IDs, body.Categories)
	if len(fixed) > 0 {
		host.EmitLog(fmt.Sprintf("环境检查已完成 %d 项自动修复（支持随时撤销）", len(fixed)), "ok")
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         len(errs) == 0,
		"fixedCount": len(fixed),
		"fixed":      fixed,
		"errors":     errs,
		"undoToken":  undoToken,
		"remaining":  remaining,
	})
}

func HandleDoctorHealUndo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UndoToken string `json:"undoToken"`
		UndoID    string `json:"undoId"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&body)
	}
	tok := textutil.FirstNonEmpty(body.UndoToken, body.UndoID)
	restored, errs, err := UndoDoctorHealJournal(tok)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	host.EmitLog(fmt.Sprintf("已撤销环境修复操作（还原 %d 项）", len(restored)), "ok")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            len(errs) == 0,
		"restored":      restored,
		"restoredCount": len(restored),
		"errors":        errs,
		"issues":        ScanDoctorHealIssues(),
	})
}

func RunDoctorFixCLI(dryRun bool, jsonOut bool) int {
	ReloadSettingsSafeFromDisk()

	if dryRun {
		issues := ScanDoctorHealIssues()
		if jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{
				"ok":      true,
				"dryRun":  true,
				"count":   len(issues),
				"healthy": len(issues) == 0,
				"issues":  issues,
			})
			return 0
		}
		if len(issues) == 0 {
			fmt.Println("✓ OHLAO Doctor 环境检查通过：未发现需要修复的环境变量、死代理、损坏 JSON、编码乱码或失效钩子。")
			return 0
		}
		fmt.Printf("OHLAO Doctor 自动修复预览（共发现 %d 项可自动修复项，--dry-run 未执行修改）：\n\n", len(issues))
		for i, iss := range issues {
			fmt.Printf("  [%d] (%s/%s) %s\n", i+1, strings.ToUpper(iss.Severity), iss.Category, iss.Title)
			fmt.Printf("      原因: %s\n", iss.Detail)
			fmt.Printf("      方案: %s\n", iss.ActionDesc)
		}
		fmt.Println("\n运行 `ohlao doctor --fix` 即可自动备份并一键完成修复。")
		return 0
	}

	fixed, errs, undoToken, remaining := ApplyDoctorHealIssues(nil, nil)
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"ok":         len(errs) == 0,
			"dryRun":     false,
			"fixedCount": len(fixed),
			"fixed":      fixed,
			"errors":     errs,
			"undoToken":  undoToken,
			"remaining":  remaining,
		})
		if len(errs) > 0 {
			return 1
		}
		return 0
	}

	if len(fixed) == 0 && len(errs) == 0 {
		fmt.Println("✓ OHLAO Doctor 环境检查完成：当前环境正常，无需修复。")
		return 0
	}
	fmt.Printf("✓ OHLAO Doctor 已完成 %d 项自动修复：\n", len(fixed))
	for _, f := range fixed {
		fmt.Printf("  - [%s] %s (%s)\n", f.Category, f.Title, f.Target)
	}
	if undoToken != "" {
		fmt.Printf("  备份撤销凭证: %s\n", undoToken)
	}
	for _, e := range errs {
		fmt.Printf("  ! 错误: %s\n", e)
	}
	if len(errs) > 0 {
		return 1
	}
	return 0
}
