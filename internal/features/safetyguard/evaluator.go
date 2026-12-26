package safetyguard

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type RuleDef struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Desc     string           `json:"desc"`
	Severity string           `json:"severity"` // "high" | "critical"
	Enabled  bool             `json:"enabled"`
	Patterns []*regexp.Regexp `json:"-"`
}

type Config struct {
	DisabledRuleIDs []string `json:"disabledRuleIds,omitempty"`
	Allowlist       []string `json:"allowlist,omitempty"`
}

type CheckResult struct {
	Blocked  bool   `json:"blocked"`
	RuleID   string `json:"ruleId,omitempty"`
	RuleName string `json:"ruleName,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// BuiltinRules lists the curated high-risk command guard rules.
var BuiltinRules = []RuleDef{
	{
		ID:       "rm-root-or-home",
		Name:     "禁止销毁根目录或家目录",
		Desc:     "拦截 rm -rf /、rm -rf ~、rm -rf * 及 Remove-Item -Recurse -Force 根目录等毁灭性删除命令",
		Severity: "critical",
		Enabled:  true,
		Patterns: []*regexp.Regexp{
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
		Patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?i)\bgit\s+push\b[^\n]*(\s--force\b|\s-f\b|\s--force-with-lease\b)`),
		},
	},
	{
		ID:       "git-hard-reset",
		Name:     "禁止 Git 硬重置或强清工作树",
		Desc:     "拦截 git reset --hard 与 git clean -fdx 防止未提交改动永久丢失",
		Severity: "high",
		Enabled:  true,
		Patterns: []*regexp.Regexp{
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
		Patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?i)\b(drop\s+database|drop\s+schema|drop\s+table|truncate\s+table)\b`),
		},
	},
	{
		ID:       "disk-format-wipe",
		Name:     "禁止磁盘格式化与底层覆写",
		Desc:     "拦截 mkfs、dd if=、diskpart、format 分区等底层磁盘破坏命令",
		Severity: "critical",
		Enabled:  true,
		Patterns: []*regexp.Regexp{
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
		Patterns: []*regexp.Regexp{
			regexp.MustCompile(`(?i)\bchmod\b[^\n]*(-R|--recursive)[^\n]*777[^\n]*\s+/(\s|$)`),
			regexp.MustCompile(`(?i)\bchmod\s+777\s+/(\s|$)`),
			regexp.MustCompile(`(?i)\bchown\b[^\n]*(-R|--recursive)[^\n]*\s+/(\s|$)`),
		},
	},
}

// Evaluate checks command against allowlist and enabled rules.
func Evaluate(command string, cfg Config, brandPrefix string) CheckResult {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return CheckResult{Blocked: false}
	}
	cmdLower := strings.ToLower(cmd)
	for _, allow := range cfg.Allowlist {
		pat := strings.TrimSpace(allow)
		if pat == "" {
			continue
		}
		if strings.Contains(cmdLower, strings.ToLower(pat)) {
			return CheckResult{Blocked: false}
		}
		if re, err := regexp.Compile("(?i)" + pat); err == nil && re.MatchString(cmd) {
			return CheckResult{Blocked: false}
		}
	}
	disabled := map[string]bool{}
	for _, id := range cfg.DisabledRuleIDs {
		disabled[strings.TrimSpace(id)] = true
	}
	prefix := strings.TrimSpace(brandPrefix)
	if prefix == "" {
		prefix = "TomoDesk"
	}
	for _, rule := range BuiltinRules {
		if disabled[rule.ID] {
			continue
		}
		for _, re := range rule.Patterns {
			if re.MatchString(cmd) {
				return CheckResult{
					Blocked:  true,
					RuleID:   rule.ID,
					RuleName: rule.Name,
					Reason:   fmt.Sprintf("%s 安全护栏已拦截高危操作 [%s]：%s", prefix, rule.Name, rule.Desc),
				}
			}
		}
	}
	return CheckResult{Blocked: false}
}

// ExtractCommandFromHookStdin parses Claude Code / Gemini / CLI JSON hook payloads.
func ExtractCommandFromHookStdin(raw []byte) (command, client string) {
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
