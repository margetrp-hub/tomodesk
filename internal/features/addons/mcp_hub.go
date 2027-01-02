package addons

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ohlao/tomodesk/internal/core/clientpaths"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/core/jsonc"
	"github.com/ohlao/tomodesk/internal/core/security"
	"github.com/ohlao/tomodesk/internal/core/textutil"
)

var (
	MCPHubMu    sync.Mutex
	mcpNameRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	mcpEnvKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,127}$`)
	mcpSecretKW = []string{"KEY", "TOKEN", "SECRET", "PASS", "AUTH", "CRED"}
)

type MCPClientMeta struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ShortName  string `json:"shortName"`
	Installed  bool   `json:"installed"`
	ConfigPath string `json:"configPath"`
}

type MCPServerSpec struct {
	Name      string            `json:"name"`
	Transport string            `json:"transport"` // "stdio" | "http" | "sse"
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	URL       string            `json:"url,omitempty"`
	Env       map[string]string `json:"-"` // 永不向前端明文序列化
	Enabled   bool              `json:"enabled"`
}

type MCPServerPublicView struct {
	Name               string            `json:"name"`
	Transport          string            `json:"transport"`
	Command            string            `json:"command,omitempty"`
	Args               []string          `json:"args,omitempty"`
	URL                string            `json:"url,omitempty"`
	EnvMasked          map[string]string `json:"envMasked,omitempty"`
	EnvKeys            []string          `json:"envKeys,omitempty"`
	EstTokens          int               `json:"estTokens"`
	Clients            map[string]bool   `json:"clients"` // clientID -> enabled
	DriftClients       []string          `json:"driftClients,omitempty"`
	HasDrift           bool              `json:"hasDrift,omitempty"`
	LastEnabledClients []string          `json:"lastEnabledClients,omitempty"`
	AnyEnabled         bool              `json:"anyEnabled"`
}

type MCPPresetItem struct {
	Name      string   `json:"name"`
	Title     string   `json:"title"`
	Category  string   `json:"category"`
	Desc      string   `json:"desc"`
	Transport string   `json:"transport"`
	Command   string   `json:"command"`
	Args      []string `json:"args"`
	EstTokens int      `json:"estTokens"`
}

var mcpPresetCatalog = []MCPPresetItem{
	{
		Name:      "context7",
		Title:     "Context7 实时文档",
		Category:  "文档检索",
		Desc:      "拉取主流开源库最新官方文档与 API 示例，避免幻觉过时写法",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "@upstash/context7-mcp@latest"},
		EstTokens: 900,
	},
	{
		Name:      "playwright",
		Title:     "Playwright 浏览器自动化",
		Category:  "浏览器",
		Desc:      "驱动真实浏览器执行页面交互、截图、DOM 检查与端到端回归测试",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "@playwright/mcp@latest"},
		EstTokens: 2800,
	},
	{
		Name:      "chrome-devtools",
		Title:     "Chrome DevTools 调试",
		Category:  "浏览器",
		Desc:      "直连本机 Chrome 调试协议，抓取控制台日志、网络请求与性能指标",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "chrome-devtools-mcp@latest", "--autoConnect"},
		EstTokens: 2400,
	},
	{
		Name:      "fetch",
		Title:     "Fetch 网页读取",
		Category:  "网络工具",
		Desc:      "轻量拉取网页正文并转换为干净 Markdown，极低启动上下文开销",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "@modelcontextprotocol/server-fetch"},
		EstTokens: 450,
	},
	{
		Name:      "sequential-thinking",
		Title:     "Sequential Thinking 推理链",
		Category:  "思考增强",
		Desc:      "结构化拆解复杂架构决策与多步骤排障推理过程",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "@modelcontextprotocol/server-sequential-thinking"},
		EstTokens: 600,
	},
	{
		Name:      "memory",
		Title:     "Memory 持久记忆",
		Category:  "持久化记忆",
		Desc:      "跨会话维护实体与关系知识图谱，沉淀你的编码偏好与项目长期约定",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "@modelcontextprotocol/server-memory"},
		EstTokens: 1200,
	},
	{
		Name:      "github",
		Title:     "GitHub 代码与 PR 协作",
		Category:  "研发协作",
		Desc:      "让 AI 直接读写 GitHub 仓库、查看 PR Diff、检索 Issue 与分析 Actions 日志",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "@modelcontextprotocol/server-github"},
		EstTokens: 1800,
	},
	{
		Name:      "filesystem",
		Title:     "Filesystem 安全文件读写",
		Category:  "本地工具",
		Desc:      "按白名单目录授权 AI 搜索、批量读取与整理本地代码与文档",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "@modelcontextprotocol/server-filesystem", "."},
		EstTokens: 700,
	},
	{
		Name:      "postgres",
		Title:     "PostgreSQL 只读查库",
		Category:  "数据库",
		Desc:      "直接读取 PostgreSQL 表结构并执行只读 SQL 排障分析（需填写连接串）",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "@modelcontextprotocol/server-postgres"},
		EstTokens: 900,
	},
	{
		Name:      "sqlite",
		Title:     "SQLite 本地库检索",
		Category:  "数据库",
		Desc:      "查询与分析本地 SQLite 数据库表结构和数据，适合调试客户端本地状态库",
		Transport: "stdio",
		Command:   "uvx",
		Args:      []string{"mcp-server-sqlite"},
		EstTokens: 800,
	},
	{
		Name:      "figma",
		Title:     "Figma 设计稿直连",
		Category:  "设计协作",
		Desc:      "拉取 Figma 设计稿组件结构、色值变量与布局参数，辅助精准还原前端 UI",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "figma-developer-mcp", "--stdio"},
		EstTokens: 1600,
	},
	{
		Name:      "time",
		Title:     "Time 时区与时间换算",
		Category:  "实用工具",
		Desc:      "提供准确当前时间与跨时区换算能力，极轻量零心智负担",
		Transport: "stdio",
		Command:   "uvx",
		Args:      []string{"mcp-server-time"},
		EstTokens: 250,
	},
}

func isMCPSecretEnvKey(k string) bool {
	up := strings.ToUpper(strings.TrimSpace(k))
	for _, kw := range mcpSecretKW {
		if strings.Contains(up, kw) {
			return true
		}
	}
	return false
}

func maskMCPEnvMap(env map[string]string) (map[string]string, []string) {
	if len(env) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	masked := make(map[string]string, len(keys))
	for _, k := range keys {
		if isMCPSecretEnvKey(k) {
			masked[k] = "•••已配置"
		} else {
			masked[k] = env[k]
		}
	}
	return masked, keys
}

func estimateMCPTokens(name string, transport string) int {
	low := strings.ToLower(strings.TrimSpace(name))
	for _, p := range mcpPresetCatalog {
		if strings.EqualFold(p.Name, low) {
			return p.EstTokens
		}
	}
	switch {
	case strings.Contains(low, "playwright") || strings.Contains(low, "browser") || strings.Contains(low, "chrome"):
		return 2400
	case strings.Contains(low, "github") || strings.Contains(low, "figma") || strings.Contains(low, "cloudflare"):
		return 1800
	case strings.Contains(low, "memory") || strings.Contains(low, "postgres") || strings.Contains(low, "sqlite"):
		return 1200
	case strings.Contains(low, "fetch") || strings.Contains(low, "time"):
		return 450
	case transport == "http" || transport == "sse":
		return 1100
	default:
		return 950
	}
}

func validateMCPName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if !mcpNameRe.MatchString(n) {
		return "", errors.New("MCP 名称仅允许字母/数字/点/下划线/短横线，且以字母或数字开头（最长 64 字符）")
	}
	if strings.Contains(n, "..") {
		return "", errors.New("MCP 名称不允许包含连续点号")
	}
	return n, nil
}

// validateMCPServerURL 严格校验 HTTP/SSE MCP 地址：允许合法公网 HTTPS 或显式本机 http://127.0.0.1 / http://localhost，
// 拦截 file:// / javascript: / 元数据 IP 169.254.169.254 / 废弃域名。
func validateMCPServerURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("HTTP / SSE MCP 必须填写服务端 URL")
	}
	if strings.ContainsAny(s, " \t\r\n\x00\\") {
		return "", errors.New("服务端 URL 包含非法字符")
	}
	u, err := neturl.Parse(s)
	if err != nil || u == nil || u.Host == "" {
		return "", errors.New("服务端 URL 格式无效")
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if u.User != nil {
		return "", errors.New("服务端 URL 不允许包含用户信息")
	}
	if host == "169.254.169.254" || strings.HasPrefix(host, "169.254.") {
		return "", errors.New("不允许指向云元数据或链路本地地址")
	}
	if scheme == "http" {
		if host != "127.0.0.1" && host != "localhost" && host != "::1" {
			return "", errors.New("HTTP 协议仅允许连接本机 localhost / 127.0.0.1，公网服务请使用 HTTPS")
		}
		return u.String(), nil
	}
	if scheme != "https" {
		return "", errors.New("仅支持 https:// 或本机 http://localhost / http://127.0.0.1 地址")
	}
	// 公网 HTTPS 复用 SSRF 校验逻辑（拆出 origin 校验）
	origin := "https://" + u.Host
	if _, err := security.ValidateCustomSub2APISiteURL(origin); err != nil {
		return "", err
	}
	return u.String(), nil
}

// ---------- 6 大客户端路径与安装探测 ----------

var MCPClientOrder = []string{"claude", "codex", "antigravity", "gemini", "cursor", "opencode"}

func mcpClientConfigPath(clientID string) string {
	home := clientpaths.HomeDir()
	switch clientID {
	case "claude":
		return filepath.Join(home, ".claude.json")
	case "codex":
		return filepath.Join(clientpaths.CodexHomeDir(), "config.toml")
	case "antigravity":
		return filepath.Join(home, ".gemini", "antigravity", "mcp_config.json")
	case "gemini":
		return filepath.Join(clientpaths.GeminiDir(), "settings.json")
	case "cursor":
		return filepath.Join(home, ".cursor", "mcp.json")
	case "opencode":
		return clientpaths.OpenCodeConfigPath()
	}
	return ""
}

func MCPClientInstalled(clientID string) bool {
	p := mcpClientConfigPath(clientID)
	if p == "" {
		return false
	}
	if fsutil.Exists(p) {
		return true
	}
	switch clientID {
	case "claude":
		return fsutil.Exists(filepath.Join(clientpaths.HomeDir(), ".claude"))
	case "codex":
		return fsutil.Exists(clientpaths.CodexHomeDir())
	case "antigravity":
		return fsutil.Exists(filepath.Join(clientpaths.HomeDir(), ".gemini", "antigravity")) ||
			(host != nil && host.ResolveAGDir != nil && host.ResolveAGDir() != "")
	case "gemini":
		return fsutil.Exists(clientpaths.GeminiDir())
	case "cursor":
		return fsutil.Exists(filepath.Join(clientpaths.HomeDir(), ".cursor"))
	case "opencode":
		return fsutil.Exists(filepath.Dir(p))
	}
	return false
}

func CollectMCPClientsMeta() []MCPClientMeta {
	defs := []struct{ id, name, short string }{
		{"claude", "Claude Code", "Claude"},
		{"codex", "Codex", "Codex"},
		{"antigravity", "Antigravity", "AG"},
		{"gemini", "Gemini CLI", "Gemini"},
		{"cursor", "Cursor", "Cursor"},
		{"opencode", "OpenCode", "OpenCode"},
	}
	out := make([]MCPClientMeta, 0, len(defs))
	for _, d := range defs {
		out = append(out, MCPClientMeta{
			ID:         d.id,
			Name:       d.name,
			ShortName:  d.short,
			Installed:  MCPClientInstalled(d.id),
			ConfigPath: mcpClientConfigPath(d.id),
		})
	}
	return out
}

func IsValidMCPClientID(id string) bool {
	for _, cid := range MCPClientOrder {
		if cid == id {
			return true
		}
	}
	return false
}

// ---------- JSONC / OpenCode / Codex TOML 无损读写 ----------

func EnsureMCPConfigBackup(filePath string) {
	if !fsutil.Exists(filePath) {
		return
	}
	bak := fsutil.BackupPath(filePath)
	if !fsutil.Exists(bak) {
		_ = fsutil.CopyFile(filePath, bak)
	}
}

func parseJSONStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func parseJSONStringMap(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		if s, ok := val.(string); ok {
			out[k] = s
		}
	}
	return out
}

func readJSONCMCPServers(filePath, parentKey string, isOpenCode bool) map[string]MCPServerSpec {
	out := map[string]MCPServerSpec{}
	if !fsutil.Exists(filePath) {
		return out
	}
	raw := fsutil.ReadFileString(filePath)
	parentRaw, ok := jsonc.GetRawField(raw, parentKey)
	if !ok || !strings.HasPrefix(strings.TrimSpace(parentRaw), "{") {
		return out
	}
	var m map[string]any
	if json.Unmarshal([]byte(jsonc.NormalizeToJSON(parentRaw)), &m) != nil || m == nil {
		return out
	}
	for name, val := range m {
		obj, ok := val.(map[string]any)
		if !ok || obj == nil {
			continue
		}
		spec := MCPServerSpec{Name: name, Enabled: true}
		if isOpenCode {
			typ, _ := obj["type"].(string)
			if en, has := obj["enabled"].(bool); has {
				spec.Enabled = en
			}
			if strings.EqualFold(typ, "remote") {
				spec.Transport = "http"
				spec.URL, _ = obj["url"].(string)
			} else {
				spec.Transport = "stdio"
				cmdArr := parseJSONStringSlice(obj["command"])
				if len(cmdArr) > 0 {
					spec.Command = cmdArr[0]
					if len(cmdArr) > 1 {
						spec.Args = cmdArr[1:]
					}
				}
			}
			spec.Env = parseJSONStringMap(obj["environment"])
		} else {
			if dis, has := obj["disabled"].(bool); has {
				spec.Enabled = !dis
			}
			if en, has := obj["enabled"].(bool); has {
				spec.Enabled = en
			}
			u, _ := obj["url"].(string)
			if u == "" {
				u, _ = obj["serverUrl"].(string)
			}
			if u != "" {
				spec.URL = u
				t, _ := obj["type"].(string)
				if strings.EqualFold(t, "sse") {
					spec.Transport = "sse"
				} else {
					spec.Transport = "http"
				}
			} else {
				spec.Transport = "stdio"
				spec.Command, _ = obj["command"].(string)
				spec.Args = parseJSONStringSlice(obj["args"])
			}
			spec.Env = parseJSONStringMap(obj["env"])
		}
		out[name] = spec
	}
	return out
}

func buildJSONCMCPObject(spec MCPServerSpec, isOpenCode bool) map[string]any {
	if isOpenCode {
		obj := map[string]any{
			"enabled": spec.Enabled,
		}
		if spec.Transport == "http" || spec.Transport == "sse" {
			obj["type"] = "remote"
			obj["url"] = spec.URL
		} else {
			obj["type"] = "local"
			cmd := make([]string, 0, 1+len(spec.Args))
			if spec.Command != "" {
				cmd = append(cmd, spec.Command)
			}
			cmd = append(cmd, spec.Args...)
			obj["command"] = cmd
		}
		if len(spec.Env) > 0 {
			obj["environment"] = spec.Env
		}
		return obj
	}
	obj := map[string]any{}
	if spec.Transport == "http" || spec.Transport == "sse" {
		obj["type"] = spec.Transport
		obj["url"] = spec.URL
	} else {
		obj["command"] = spec.Command
		if len(spec.Args) > 0 {
			obj["args"] = spec.Args
		} else {
			obj["args"] = []string{}
		}
	}
	if len(spec.Env) > 0 {
		obj["env"] = spec.Env
	}
	if !spec.Enabled {
		obj["disabled"] = true
	}
	return obj
}

// ---------- Codex TOML [mcp_servers.<name>] 无损解析与编辑 ----------

func parseTOMLSectionHeader(line string) (string, bool) {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "[") {
		return "", false
	}
	if idx := strings.Index(t, "]"); idx > 1 {
		rest := strings.TrimSpace(t[idx+1:])
		if rest == "" || strings.HasPrefix(rest, "#") {
			return strings.TrimSpace(t[1:idx]), true
		}
	}
	return "", false
}

func parseCodexMCPSectionName(header string) (serverName string, isEnv bool, ok bool) {
	const prefix = "mcp_servers."
	if !strings.HasPrefix(header, prefix) {
		return "", false, false
	}
	rem := header[len(prefix):]
	if strings.HasSuffix(rem, ".env") {
		rem = strings.TrimSuffix(rem, ".env")
		isEnv = true
	}
	rem = strings.Trim(rem, `"'`)
	if rem == "" {
		return "", false, false
	}
	return rem, isEnv, true
}

func parseTOMLKeyValLine(line string) (key, val string, ok bool) {
	t := strings.TrimSpace(line)
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "[") {
		return "", "", false
	}
	eq := strings.IndexByte(t, '=')
	if eq <= 0 {
		return "", "", false
	}
	key = strings.Trim(strings.TrimSpace(t[:eq]), `"'`)
	val = strings.TrimSpace(t[eq+1:])
	return key, val, key != ""
}

func unquoteTOMLString(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return s[1 : len(s)-1]
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	return s
}

func parseTOMLStringArray(raw string) []string {
	s := strings.TrimSpace(raw)
	var arr []string
	if json.Unmarshal([]byte(s), &arr) == nil {
		return arr
	}
	return nil
}

func readCodexMCPServers(tomlPath string) map[string]MCPServerSpec {
	out := map[string]MCPServerSpec{}
	if !fsutil.Exists(tomlPath) {
		return out
	}
	norm := strings.ReplaceAll(fsutil.ReadFileString(tomlPath), "\r\n", "\n")
	var curName string
	var curIsEnv bool
	for _, line := range strings.Split(norm, "\n") {
		if hdr, isHdr := parseTOMLSectionHeader(line); isHdr {
			if name, isEnv, ok := parseCodexMCPSectionName(hdr); ok {
				curName = name
				curIsEnv = isEnv
				if _, exists := out[name]; !exists {
					out[name] = MCPServerSpec{Name: name, Transport: "stdio", Enabled: true}
				}
			} else {
				curName = ""
				curIsEnv = false
			}
			continue
		}
		if curName == "" {
			continue
		}
		k, v, ok := parseTOMLKeyValLine(line)
		if !ok {
			continue
		}
		spec := out[curName]
		if curIsEnv {
			if spec.Env == nil {
				spec.Env = map[string]string{}
			}
			spec.Env[k] = unquoteTOMLString(v)
		} else {
			switch k {
			case "command":
				spec.Command = unquoteTOMLString(v)
				spec.Transport = "stdio"
			case "args":
				spec.Args = parseTOMLStringArray(v)
			case "url":
				spec.URL = unquoteTOMLString(v)
				if spec.URL != "" {
					spec.Transport = "http"
				}
			case "enabled":
				if strings.EqualFold(strings.TrimSpace(v), "false") {
					spec.Enabled = false
				} else if strings.EqualFold(strings.TrimSpace(v), "true") {
					spec.Enabled = true
				}
			}
		}
		out[curName] = spec
	}
	return out
}

func formatCodexMCPSectionKey(name string) string {
	if strings.ContainsAny(name, ".-") {
		return `"` + escapeTOMLBasicString(name) + `"`
	}
	return name
}

func renderCodexMCPTOMLBlock(spec MCPServerSpec) string {
	secKey := formatCodexMCPSectionKey(spec.Name)
	var sb strings.Builder
	sb.WriteString("[mcp_servers." + secKey + "]\n")
	if spec.Transport == "http" || spec.Transport == "sse" {
		sb.WriteString(fmt.Sprintf("url = \"%s\"\n", escapeTOMLBasicString(spec.URL)))
	} else {
		sb.WriteString(fmt.Sprintf("command = \"%s\"\n", escapeTOMLBasicString(spec.Command)))
		quotedArgs := make([]string, 0, len(spec.Args))
		for _, a := range spec.Args {
			quotedArgs = append(quotedArgs, `"`+escapeTOMLBasicString(a)+`"`)
		}
		sb.WriteString("args = [" + strings.Join(quotedArgs, ", ") + "]\n")
	}
	if !spec.Enabled {
		sb.WriteString("enabled = false\n")
	}
	if len(spec.Env) > 0 {
		sb.WriteString("[mcp_servers." + secKey + ".env]\n")
		keys := make([]string, 0, len(spec.Env))
		for k := range spec.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sb.WriteString(fmt.Sprintf("%s = \"%s\"\n", k, escapeTOMLBasicString(spec.Env[k])))
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

func stripCodexMCPSection(raw, targetName string) (string, bool) {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	out := make([]string, 0, len(lines))
	skipping := false
	removed := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if targetName == "chrome-devtools" && (trim == codexChromeDevToolsStartMarker || trim == codexChromeDevToolsEndMarker) {
			removed = true
			continue
		}
		if hdr, isHdr := parseTOMLSectionHeader(line); isHdr {
			if name, _, ok := parseCodexMCPSectionName(hdr); ok && name == targetName {
				skipping = true
				removed = true
				continue
			}
			skipping = false
		}
		if skipping {
			continue
		}
		out = append(out, line)
	}
	cleaned := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if cleaned != "" {
		cleaned += "\n"
	}
	return cleaned, removed
}

func upsertCodexMCPServer(tomlPath string, spec MCPServerSpec) error {
	EnsureMCPConfigBackup(tomlPath)
	raw := fsutil.ReadFileString(tomlPath)
	cleaned, _ := stripCodexMCPSection(raw, spec.Name)
	block := renderCodexMCPTOMLBlock(spec)
	var updated string
	if strings.TrimSpace(cleaned) == "" {
		updated = block + "\n"
	} else {
		updated = strings.TrimRight(cleaned, "\n") + "\n\n" + block + "\n"
	}
	if err := os.MkdirAll(filepath.Dir(tomlPath), 0o755); err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(tomlPath, []byte(updated), 0o600)
}

func deleteCodexMCPServer(tomlPath, name string) bool {
	if !fsutil.Exists(tomlPath) {
		return false
	}
	EnsureMCPConfigBackup(tomlPath)
	cleaned, removed := stripCodexMCPSection(fsutil.ReadFileString(tomlPath), name)
	if !removed {
		return false
	}
	_ = fsutil.AtomicWriteFile(tomlPath, []byte(cleaned), 0o600)
	return true
}

func ReadClientMCPServers(clientID string) map[string]MCPServerSpec {
	p := mcpClientConfigPath(clientID)
	switch clientID {
	case "codex":
		return readCodexMCPServers(p)
	case "opencode":
		return readJSONCMCPServers(p, "mcp", true)
	default:
		return readJSONCMCPServers(p, "mcpServers", false)
	}
}

func WriteClientMCPServer(clientID string, spec MCPServerSpec) error {
	p := mcpClientConfigPath(clientID)
	if p == "" {
		return fmt.Errorf("未知客户端: %s", clientID)
	}
	EnsureMCPConfigBackup(p)
	switch clientID {
	case "codex":
		return upsertCodexMCPServer(p, spec)
	case "opencode":
		return upsertJSONCNestedMCPServer(p, "mcp", spec.Name, buildJSONCMCPObject(spec, true))
	default:
		return upsertJSONCNestedMCPServer(p, "mcpServers", spec.Name, buildJSONCMCPObject(spec, false))
	}
}

func RemoveClientMCPServer(clientID, name string) bool {
	p := mcpClientConfigPath(clientID)
	if p == "" || !fsutil.Exists(p) {
		return false
	}
	EnsureMCPConfigBackup(p)
	switch clientID {
	case "codex":
		return deleteCodexMCPServer(p, name)
	case "opencode":
		return removeJSONCNestedMCPServer(p, "mcp", name)
	default:
		return removeJSONCNestedMCPServer(p, "mcpServers", name)
	}
}

// ---------- 聚合状态与 HTTP API ----------

func mcpSpecFingerprint(spec MCPServerSpec) string {
	tr := strings.ToLower(strings.TrimSpace(spec.Transport))
	if tr == "" {
		if strings.TrimSpace(spec.URL) != "" {
			tr = "http"
		} else {
			tr = "stdio"
		}
	}
	return tr + "|" + strings.TrimSpace(spec.Command) + "|" + strings.Join(spec.Args, "\x00") + "|" + strings.TrimRight(strings.TrimSpace(spec.URL), "/")
}

func collectMCPHubState() ([]MCPServerPublicView, []MCPClientMeta, int) {
	clients := CollectMCPClientsMeta()
	reg := loadMCPRegistry()
	regDirty := false

	byName := map[string]*MCPServerPublicView{}
	canonFP := map[string]string{}
	clientFP := map[string]map[string]string{}
	rawEnvByName := map[string]map[string]string{}
	liveActiveByName := map[string][]string{}

	for _, cid := range MCPClientOrder {
		servers := ReadClientMCPServers(cid)
		for name, spec := range servers {
			fp := mcpSpecFingerprint(spec)
			view, ok := byName[name]
			if !ok {
				view = &MCPServerPublicView{
					Name:      name,
					Transport: spec.Transport,
					Command:   spec.Command,
					Args:      append([]string(nil), spec.Args...),
					URL:       spec.URL,
					EstTokens: estimateMCPTokens(name, spec.Transport),
					Clients:   map[string]bool{},
				}
				byName[name] = view
				canonFP[name] = fp
			}
			view.Clients[cid] = spec.Enabled
			if spec.Enabled {
				view.AnyEnabled = true
				liveActiveByName[name] = append(liveActiveByName[name], cid)
				if clientFP[name] == nil {
					clientFP[name] = map[string]string{}
				}
				clientFP[name][cid] = fp
			}
			if len(spec.Env) > 0 {
				if rawEnvByName[name] == nil {
					rawEnvByName[name] = map[string]string{}
				}
				for k, v := range spec.Env {
					if _, has := rawEnvByName[name][k]; !has {
						rawEnvByName[name][k] = v
					}
				}
			}
		}
	}

	// Sync every live discovered MCP into local managed registry so turning off all clients
	// never loses the server definition or its previously enabled client list.
	now := time.Now().Unix()
	for name, view := range byName {
		prev, existed := reg[name]
		mergedEnv := mergeMCPEnv(prev.Spec.Env, rawEnvByName[name])
		if len(mergedEnv) > 0 {
			rawEnvByName[name] = mergedEnv
		}
		lastClients := normalizeMCPClientList(liveActiveByName[name])
		if len(lastClients) == 0 {
			lastClients = prev.LastEnabledClients
		}
		nextRec := mcpRegistryRecord{
			Spec: MCPServerSpec{
				Name:      name,
				Transport: view.Transport,
				Command:   view.Command,
				Args:      append([]string(nil), view.Args...),
				URL:       view.URL,
				Env:       mergedEnv,
				Enabled:   true,
			},
			LastEnabledClients: lastClients,
			UpdatedAt:          now,
		}
		if !existed || !mcpRegistryRecordEqual(prev, nextRec) {
			reg[name] = nextRec
			regDirty = true
		}
		if len(nextRec.LastEnabledClients) > 0 {
			view.LastEnabledClients = append([]string(nil), nextRec.LastEnabledClients...)
		}
	}

	// Include disabled servers stored in the local registry (0 active clients).
	for name, rec := range reg {
		if _, present := byName[name]; present {
			continue
		}
		view := &MCPServerPublicView{
			Name:               name,
			Transport:          rec.Spec.Transport,
			Command:            rec.Spec.Command,
			Args:               append([]string(nil), rec.Spec.Args...),
			URL:                rec.Spec.URL,
			EstTokens:          estimateMCPTokens(name, rec.Spec.Transport),
			Clients:            map[string]bool{},
			LastEnabledClients: append([]string(nil), rec.LastEnabledClients...),
			AnyEnabled:         false,
		}
		byName[name] = view
		if len(rec.Spec.Env) > 0 {
			rawEnvByName[name] = cloneStringMap(rec.Spec.Env)
		}
	}

	if regDirty {
		_ = saveMCPRegistry(reg)
	}

	list := make([]MCPServerPublicView, 0, len(byName))
	totalEst := 0
	for name, v := range byName {
		v.EnvMasked, v.EnvKeys = maskMCPEnvMap(rawEnvByName[name])
		if fps := clientFP[name]; len(fps) >= 2 {
			ref := canonFP[name]
			for cid, fp := range fps {
				if fp != ref {
					v.DriftClients = append(v.DriftClients, cid)
				}
			}
			if len(v.DriftClients) > 0 {
				sort.Strings(v.DriftClients)
				v.HasDrift = true
			}
		}
		if v.AnyEnabled {
			totalEst += v.EstTokens
		}
		list = append(list, *v)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].AnyEnabled != list[j].AnyEnabled {
			return list[i].AnyEnabled
		}
		return list[i].Name < list[j].Name
	})
	return list, clients, totalEst
}

func HandleMCPState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	MCPHubMu.Lock()
	servers, clients, totalEst := collectMCPHubState()
	MCPHubMu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"servers":        servers,
		"presets":        mcpPresetCatalog,
		"clients":        clients,
		"totalEstTokens": totalEst,
	})
}

func HandleMCPUpsert(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Name      string            `json:"name"`
		Transport string            `json:"transport"`
		Command   string            `json:"command"`
		Args      []string          `json:"args"`
		URL       string            `json:"url"`
		Env       map[string]string `json:"env"`
		Clients   []string          `json:"clients"`
		Enabled   *bool             `json:"enabled"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	name, err := validateMCPName(req.Name)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	transport := strings.ToLower(strings.TrimSpace(req.Transport))
	if transport == "" {
		if strings.TrimSpace(req.URL) != "" {
			transport = "http"
		} else {
			transport = "stdio"
		}
	}
	if transport != "stdio" && transport != "http" && transport != "sse" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "仅支持 stdio / http / sse 传输类型"})
		return
	}
	spec := MCPServerSpec{
		Name:      name,
		Transport: transport,
		Enabled:   req.Enabled == nil || *req.Enabled,
	}
	if transport == "stdio" {
		cmd := strings.TrimSpace(req.Command)
		if cmd == "" || strings.ContainsAny(cmd, "\r\n\x00") {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "stdio MCP 必须填写启动命令"})
			return
		}
		spec.Command = cmd
		for _, a := range req.Args {
			if strings.ContainsAny(a, "\r\n\x00") {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "启动参数包含非法换行或空字符"})
				return
			}
			spec.Args = append(spec.Args, a)
		}
	} else {
		validURL, uerr := validateMCPServerURL(req.URL)
		if uerr != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": uerr.Error()})
			return
		}
		spec.URL = validURL
	}

	MCPHubMu.Lock()
	defer MCPHubMu.Unlock()

	// 收集已有 env（包含本地停用快照），编辑时留空敏感键保留原值
	reg := loadMCPRegistry()
	existingEnv := map[string]string{}
	if prevRec, ok := reg[name]; ok {
		for k, v := range prevRec.Spec.Env {
			existingEnv[k] = v
		}
	}
	for _, cid := range MCPClientOrder {
		if prev, ok := ReadClientMCPServers(cid)[name]; ok {
			for k, v := range prev.Env {
				if _, has := existingEnv[k]; !has {
					existingEnv[k] = v
				}
			}
		}
	}
	if len(req.Env) > 0 {
		cleanEnv := map[string]string{}
		for k, v := range req.Env {
			ek := strings.TrimSpace(k)
			if !mcpEnvKeyRe.MatchString(ek) {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "环境变量名格式无效: " + ek})
				return
			}
			if strings.TrimSpace(v) == "" || v == "•••已配置" {
				if oldVal, ok := existingEnv[ek]; ok {
					cleanEnv[ek] = oldVal
				}
				continue
			}
			cleanEnv[ek] = v
		}
		spec.Env = cleanEnv
	}

	targetClients := make([]string, 0, len(req.Clients))
	if len(req.Clients) > 0 {
		for _, rawC := range req.Clients {
			cid := strings.ToLower(strings.TrimSpace(rawC))
			if IsValidMCPClientID(cid) {
				targetClients = append(targetClients, cid)
			}
		}
	} else {
		for _, cid := range MCPClientOrder {
			if MCPClientInstalled(cid) {
				targetClients = append(targetClients, cid)
			}
		}
	}
	if len(targetClients) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请至少选择 1 个目标客户端"})
		return
	}

	synced := make([]string, 0, len(targetClients))
	for _, cid := range targetClients {
		if err := WriteClientMCPServer(cid, spec); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": fmt.Sprintf("写入 %s MCP 配置失败: %v", cid, err)})
			return
		}
		synced = append(synced, cid)
	}

	reg[name] = mcpRegistryRecord{
		Spec:               spec,
		LastEnabledClients: normalizeMCPClientList(synced),
		UpdatedAt:          time.Now().Unix(),
	}
	_ = saveMCPRegistry(reg)

	servers, clients, totalEst := collectMCPHubState()
	if host != nil && host.EmitLog != nil {
		host.EmitLog("已同步 MCP "+name+" 至 "+strings.Join(synced, "、"), "ok")
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"name":           name,
		"synced":         synced,
		"servers":        servers,
		"presets":        mcpPresetCatalog,
		"clients":        clients,
		"totalEstTokens": totalEst,
	})
}

func HandleMCPToggle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Name    string   `json:"name"`
		Client  string   `json:"client"`
		Clients []string `json:"clients"`
		Enabled bool     `json:"enabled"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	name, err := validateMCPName(req.Name)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}

	MCPHubMu.Lock()
	defer MCPHubMu.Unlock()

	reg := loadMCPRegistry()

	// 查找该 MCP 的基准定义（live 配置 > 本地托管快照 > 预置模板）
	var templateSpec MCPServerSpec
	hasTemplate := false
	mergedEnv := map[string]string{}
	activeBefore := make([]string, 0, len(MCPClientOrder))
	presentBefore := make([]string, 0, len(MCPClientOrder))
	if rec, ok := reg[name]; ok {
		for k, v := range rec.Spec.Env {
			mergedEnv[k] = v
		}
	}
	for _, cid := range MCPClientOrder {
		if s, ok := ReadClientMCPServers(cid)[name]; ok {
			presentBefore = append(presentBefore, cid)
			if s.Enabled {
				activeBefore = append(activeBefore, cid)
			}
			if !hasTemplate {
				templateSpec = s
				hasTemplate = true
			}
			for k, v := range s.Env {
				mergedEnv[k] = v
			}
		}
	}
	if !hasTemplate {
		if rec, ok := reg[name]; ok {
			templateSpec = rec.Spec
			hasTemplate = true
		}
	}
	if !hasTemplate {
		for _, p := range mcpPresetCatalog {
			if p.Name == name {
				templateSpec = MCPServerSpec{
					Name:      p.Name,
					Transport: p.Transport,
					Command:   p.Command,
					Args:      append([]string(nil), p.Args...),
					Enabled:   true,
				}
				hasTemplate = true
				break
			}
		}
	}
	if !hasTemplate {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应的 MCP 服务器"})
		return
	}
	if len(mergedEnv) > 0 {
		templateSpec.Env = mergedEnv
	}

	// 确定目标客户端列表（支持单端 client、批量 clients，或总开关留空）
	var targets []string
	if len(req.Clients) > 0 {
		for _, rawC := range req.Clients {
			c := strings.ToLower(strings.TrimSpace(rawC))
			if !IsValidMCPClientID(c) {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的客户端: " + c})
				return
			}
			targets = append(targets, c)
		}
		targets = normalizeMCPClientList(targets)
	} else if cid := strings.ToLower(strings.TrimSpace(req.Client)); cid != "" {
		if !IsValidMCPClientID(cid) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的客户端: " + cid})
			return
		}
		targets = []string{cid}
	} else if req.Enabled {
		if rec, ok := reg[name]; ok && len(rec.LastEnabledClients) > 0 {
			targets = append([]string(nil), rec.LastEnabledClients...)
		} else {
			for _, c := range MCPClientOrder {
				if MCPClientInstalled(c) {
					targets = append(targets, c)
				}
			}
			if len(targets) == 0 {
				targets = append([]string(nil), MCPClientOrder...)
			}
		}
	} else {
		if len(presentBefore) > 0 {
			targets = presentBefore
		} else {
			targets = activeBefore
		}
	}

	// 在停用前将完整定义持久化到本地注册表，防止关闭后卡片消失且配置丢失
	remembered := reg[name].LastEnabledClients
	if len(activeBefore) > 0 {
		remembered = normalizeMCPClientList(activeBefore)
	}
	reg[name] = mcpRegistryRecord{
		Spec:               templateSpec,
		LastEnabledClients: remembered,
		UpdatedAt:          time.Now().Unix(),
	}
	_ = saveMCPRegistry(reg)

	if req.Enabled {
		for _, c := range targets {
			cur := templateSpec
			if existing, ok := ReadClientMCPServers(c)[name]; ok {
				cur = existing
				if len(templateSpec.Env) > 0 && len(cur.Env) == 0 {
					cur.Env = cloneStringMap(templateSpec.Env)
				}
			}
			cur.Enabled = true
			if err := WriteClientMCPServer(c, cur); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
	} else {
		for _, c := range targets {
			RemoveClientMCPServer(c, name)
		}
	}

	// 刷新 LastEnabledClients：仍有开启端则记录当前开启端；若已全部停用，则保留关闭前的开启端列表以便一键恢复
	activeAfter := make([]string, 0, len(MCPClientOrder))
	for _, c := range MCPClientOrder {
		if s, ok := ReadClientMCPServers(c)[name]; ok && s.Enabled {
			activeAfter = append(activeAfter, c)
		}
	}
	finalRemembered := remembered
	if len(activeAfter) > 0 {
		finalRemembered = normalizeMCPClientList(activeAfter)
	}
	reg[name] = mcpRegistryRecord{
		Spec:               templateSpec,
		LastEnabledClients: finalRemembered,
		UpdatedAt:          time.Now().Unix(),
	}
	_ = saveMCPRegistry(reg)

	servers, clients, totalEst := collectMCPHubState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"name":           name,
		"servers":        servers,
		"presets":        mcpPresetCatalog,
		"clients":        clients,
		"totalEstTokens": totalEst,
	})
}

func HandleMCPDelete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Name    string   `json:"name"`
		Clients []string `json:"clients"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	name, err := validateMCPName(req.Name)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}

	MCPHubMu.Lock()
	defer MCPHubMu.Unlock()

	targets := MCPClientOrder
	if len(req.Clients) > 0 {
		targets = make([]string, 0, len(req.Clients))
		for _, rawC := range req.Clients {
			cid := strings.ToLower(strings.TrimSpace(rawC))
			if IsValidMCPClientID(cid) {
				targets = append(targets, cid)
			}
		}
	}
	removedFrom := make([]string, 0, len(targets))
	for _, cid := range targets {
		if RemoveClientMCPServer(cid, name) {
			removedFrom = append(removedFrom, cid)
		}
	}

	// 仅显式删除时从本地托管注册表彻底移除（若只是按端移除且仍有其他端开启，则更新快照）
	reg := loadMCPRegistry()
	if _, inReg := reg[name]; inReg {
		remainingActive := make([]string, 0, len(MCPClientOrder))
		for _, c := range MCPClientOrder {
			if s, ok := ReadClientMCPServers(c)[name]; ok && s.Enabled {
				remainingActive = append(remainingActive, c)
			}
		}
		if len(req.Clients) == 0 || len(remainingActive) == 0 {
			delete(reg, name)
		} else {
			rec := reg[name]
			rec.LastEnabledClients = normalizeMCPClientList(remainingActive)
			rec.UpdatedAt = time.Now().Unix()
			reg[name] = rec
		}
		_ = saveMCPRegistry(reg)
	}

	servers, clients, totalEst := collectMCPHubState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"name":           name,
		"removedFrom":    removedFrom,
		"servers":        servers,
		"presets":        mcpPresetCatalog,
		"clients":        clients,
		"totalEstTokens": totalEst,
	})
}

// ---------- 在线发现订阅源（MCP 官方注册表 + OHLAO 创意工坊 + Anthropic/OpenAI 官方 Skills，10 分钟缓存） ----------

const (
	discoverCacheTTL     = 10 * time.Minute
	discoverHTTPTimeout  = 8 * time.Second
	discoverMaxRespBytes = 2 << 20
)

var (
	MCPOfficialRegistryBaseURL = "https://registry.modelcontextprotocol.io/v0.1/servers"
	WorkshopDiscoverIndexURL   = ""
	AnthropicSkillsAPIURL      = "https://api.github.com/repos/anthropics/skills/contents/skills"
	OpenAISkillsAPIURL         = "https://api.github.com/repos/openai/skills/contents/skills/.curated"

	discoverCacheMu  sync.Mutex
	mcpDiscoverMem   = map[string]mcpDiscoverCacheEntry{}
	skillDiscoverMem = map[string]skillDiscoverCacheEntry{}
)

type discoverSourceStatus struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Count int    `json:"count"`
	Error string `json:"error,omitempty"`
}

type mcpDiscoverItem struct {
	Name       string   `json:"name"`
	Title      string   `json:"title"`
	Desc       string   `json:"desc"`
	Version    string   `json:"version,omitempty"`
	Source     string   `json:"source"` // "official" | "workshop"
	SourceName string   `json:"sourceName"`
	RepoURL    string   `json:"repoUrl,omitempty"`
	Transport  string   `json:"transport"` // "stdio" | "http" | "sse"
	Command    string   `json:"command,omitempty"`
	Args       []string `json:"args,omitempty"`
	URL        string   `json:"url,omitempty"`
	EnvHints   []string `json:"envHints,omitempty"`
	EstTokens  int      `json:"estTokens"`
}

type mcpDiscoverCacheEntry struct {
	Items    []mcpDiscoverItem
	Sources  []discoverSourceStatus
	CachedAt int64
}

type skillDiscoverItem struct {
	Name       string `json:"name"`
	Title      string `json:"title"`
	Desc       string `json:"desc,omitempty"`
	Source     string `json:"source"` // "workshop" | "anthropic" | "openai"
	SourceName string `json:"sourceName"`
	InstallURL string `json:"installUrl"`
	RepoURL    string `json:"repoUrl,omitempty"`
	Installed  bool   `json:"installed"`
}

type skillDiscoverCacheEntry struct {
	Items    []skillDiscoverItem
	Sources  []discoverSourceStatus
	CachedAt int64
}

func resetDiscoverCachesForTest() {
	discoverCacheMu.Lock()
	mcpDiscoverMem = map[string]mcpDiscoverCacheEntry{}
	skillDiscoverMem = map[string]skillDiscoverCacheEntry{}
	discoverCacheMu.Unlock()
}

func httpGetJSONWithTimeout(urlStr string) ([]byte, error) {
	client := &http.Client{Timeout: discoverHTTPTimeout}
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", addonHTTPUserAgent())
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, discoverMaxRespBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func normalizeDiscoverMCPShortName(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.LastIndex(s, "/"); idx >= 0 && idx+1 < len(s) {
		s = s[idx+1:]
	}
	s = strings.ToLower(s)
	var sb strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('-')
		}
	}
	cleaned := strings.Trim(sb.String(), "-_.")
	if len(cleaned) > 64 {
		cleaned = cleaned[:64]
	}
	if _, err := validateMCPName(cleaned); err != nil {
		return ""
	}
	return cleaned
}

func fetchOfficialMCPRegistry(q string) ([]mcpDiscoverItem, error) {
	u := effectiveMCPOfficialRegistryBaseURL() + "?limit=24"
	if strings.TrimSpace(q) != "" {
		u += "&search=" + neturl.QueryEscape(strings.TrimSpace(q))
	}
	body, err := httpGetJSONWithTimeout(u)
	if err != nil {
		return nil, err
	}
	var root struct {
		Servers []json.RawMessage `json:"servers"`
	}
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, err
	}
	items := make([]mcpDiscoverItem, 0, len(root.Servers))
	seen := map[string]bool{}
	for _, rawEntry := range root.Servers {
		var wrap struct {
			Server json.RawMessage `json:"server"`
		}
		targetRaw := rawEntry
		if json.Unmarshal(rawEntry, &wrap) == nil && len(wrap.Server) > 2 {
			targetRaw = wrap.Server
		}
		var srv struct {
			Name        string `json:"name"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Version     string `json:"version"`
			Repository  *struct {
				URL string `json:"url"`
			} `json:"repository"`
			Packages []struct {
				RegistryType         string `json:"registryType"`
				RegistryName         string `json:"registry_name"`
				Identifier           string `json:"identifier"`
				Name                 string `json:"name"`
				EnvironmentVariables []struct {
					Name string `json:"name"`
				} `json:"environmentVariables"`
			} `json:"packages"`
			Remotes []struct {
				Type          string `json:"type"`
				TransportType string `json:"transport_type"`
				URL           string `json:"url"`
			} `json:"remotes"`
		}
		if json.Unmarshal(targetRaw, &srv) != nil || strings.TrimSpace(srv.Name) == "" {
			continue
		}
		shortName := normalizeDiscoverMCPShortName(srv.Name)
		if shortName == "" || seen[shortName] {
			continue
		}
		seen[shortName] = true

		item := mcpDiscoverItem{
			Name:       shortName,
			Title:      textutil.FirstNonEmpty(strings.TrimSpace(srv.Title), strings.TrimSpace(srv.Name)),
			Desc:       strings.TrimSpace(srv.Description),
			Version:    strings.TrimSpace(srv.Version),
			Source:     "official",
			SourceName: "MCP 官方",
			Transport:  "stdio",
		}
		if srv.Repository != nil {
			item.RepoURL = strings.TrimSpace(srv.Repository.URL)
		}
		// 优先解析 packages (npm / pypi)，其次 remotes (http / sse)
		for _, pkg := range srv.Packages {
			regType := strings.ToLower(strings.TrimSpace(textutil.FirstNonEmpty(pkg.RegistryType, pkg.RegistryName)))
			pkgID := strings.TrimSpace(textutil.FirstNonEmpty(pkg.Identifier, pkg.Name))
			if pkgID == "" {
				continue
			}
			for _, ev := range pkg.EnvironmentVariables {
				if en := strings.TrimSpace(ev.Name); en != "" {
					item.EnvHints = textutil.AppendUniqueString(item.EnvHints, en)
				}
			}
			if regType == "npm" && item.Command == "" {
				item.Transport = "stdio"
				item.Command = "npx"
				item.Args = []string{"-y", pkgID}
			} else if regType == "pypi" && item.Command == "" {
				item.Transport = "stdio"
				item.Command = "uvx"
				item.Args = []string{pkgID}
			}
		}
		if item.Command == "" {
			for _, rem := range srv.Remotes {
				ru := strings.TrimSpace(rem.URL)
				if ru == "" {
					continue
				}
				rt := strings.ToLower(strings.TrimSpace(textutil.FirstNonEmpty(rem.Type, rem.TransportType)))
				if strings.Contains(rt, "sse") {
					item.Transport = "sse"
				} else {
					item.Transport = "http"
				}
				item.URL = ru
				break
			}
		}
		item.EstTokens = estimateMCPTokens(item.Name, item.Transport)
		items = append(items, item)
	}
	return items, nil
}

func fetchWorkshopIndexRaw() ([]map[string]any, error) {
	body, err := httpGetJSONWithTimeout(effectiveWorkshopDiscoverIndexURL())
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(body, &wrap); err == nil && wrap.Items != nil {
		return wrap.Items, nil
	}
	var arr []map[string]any
	if err := json.Unmarshal(body, &arr); err == nil {
		return arr, nil
	}
	return nil, errors.New("工坊索引格式无效")
}

func fetchWorkshopMCPItems(q string) ([]mcpDiscoverItem, error) {
	rawItems, err := fetchWorkshopIndexRaw()
	if err != nil {
		return nil, err
	}
	ql := strings.ToLower(strings.TrimSpace(q))
	out := make([]mcpDiscoverItem, 0)
	for _, m := range rawItems {
		kind, _ := m["kind"].(string)
		if !strings.EqualFold(strings.TrimSpace(kind), "mcp") {
			continue
		}
		nameRaw, _ := m["name"].(string)
		if nameRaw == "" {
			nameRaw, _ = m["id"].(string)
		}
		shortName := normalizeDiscoverMCPShortName(nameRaw)
		if shortName == "" {
			continue
		}
		title, _ := m["title"].(string)
		desc, _ := m["description"].(string)
		if desc == "" {
			desc, _ = m["desc"].(string)
		}
		if ql != "" && !strings.Contains(strings.ToLower(shortName+" "+title+" "+desc), ql) {
			continue
		}
		transport, _ := m["transport"].(string)
		if transport == "" {
			transport = "stdio"
		}
		cmd, _ := m["command"].(string)
		u, _ := m["url"].(string)
		repoURL, _ := m["repoUrl"].(string)
		ver, _ := m["version"].(string)
		out = append(out, mcpDiscoverItem{
			Name:       shortName,
			Title:      textutil.FirstNonEmpty(strings.TrimSpace(title), shortName),
			Desc:       strings.TrimSpace(desc),
			Version:    strings.TrimSpace(ver),
			Source:     "workshop",
			SourceName: "创意工坊",
			RepoURL:    strings.TrimSpace(repoURL),
			Transport:  strings.ToLower(strings.TrimSpace(transport)),
			Command:    strings.TrimSpace(cmd),
			Args:       parseJSONStringSlice(m["args"]),
			URL:        strings.TrimSpace(u),
			EnvHints:   parseJSONStringSlice(m["envHints"]),
			EstTokens:  estimateMCPTokens(shortName, transport),
		})
	}
	return out, nil
}

func HandleMCPDiscover(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	src := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source")))
	if src == "" {
		src = "all"
	}
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	cacheKey := src + "|" + strings.ToLower(q)

	if !refresh {
		discoverCacheMu.Lock()
		ent, ok := mcpDiscoverMem[cacheKey]
		discoverCacheMu.Unlock()
		if ok && time.Since(time.Unix(ent.CachedAt, 0)) < discoverCacheTTL {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":       true,
				"items":    ent.Items,
				"sources":  ent.Sources,
				"cachedAt": ent.CachedAt,
			})
			return
		}
	}

	items := make([]mcpDiscoverItem, 0, 24)
	sources := make([]discoverSourceStatus, 0, 2)
	if src == "all" || src == "official" {
		if q == "" && src == "official" {
			// Avoid flooding users with unfiltered random spam from upstream registry on empty search.
			sources = append(sources, discoverSourceStatus{ID: "official", Name: "MCP 官方注册表", OK: true, Count: 0})
		} else {
			list, err := fetchOfficialMCPRegistry(q)
			if err != nil {
				sources = append(sources, discoverSourceStatus{ID: "official", Name: "MCP 官方注册表", OK: false, Error: textutil.SanitizeErrorSnippet(err.Error())})
			} else {
				sources = append(sources, discoverSourceStatus{ID: "official", Name: "MCP 官方注册表", OK: true, Count: len(list)})
				items = append(items, list...)
			}
		}
	}
	if src == "all" || src == "workshop" {
		list, err := fetchWorkshopMCPItems(q)
		if err != nil {
			sources = append(sources, discoverSourceStatus{ID: "workshop", Name: "创意工坊", OK: false, Error: textutil.SanitizeErrorSnippet(err.Error())})
		} else {
			sources = append(sources, discoverSourceStatus{ID: "workshop", Name: "创意工坊", OK: true, Count: len(list)})
			items = append(items, list...)
		}
	}
	nowUnix := time.Now().Unix()
	discoverCacheMu.Lock()
	mcpDiscoverMem[cacheKey] = mcpDiscoverCacheEntry{Items: items, Sources: sources, CachedAt: nowUnix}
	discoverCacheMu.Unlock()

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"items":    items,
		"sources":  sources,
		"cachedAt": nowUnix,
	})
}

func fetchGitHubSkillDirSource(apiURL, sourceID, sourceName, rawPrefix, repoPrefix string) ([]skillDiscoverItem, error) {
	body, err := httpGetJSONWithTimeout(apiURL)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Name    string `json:"name"`
		Type    string `json:"type"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, err
	}
	out := make([]skillDiscoverItem, 0, len(entries))
	for _, ent := range entries {
		if ent.Type != "dir" {
			continue
		}
		cleanName := sanitizeCustomSkillDirName(ent.Name)
		if cleanName == "" {
			continue
		}
		repoURL := strings.TrimSpace(ent.HTMLURL)
		if repoURL == "" {
			repoURL = repoPrefix + ent.Name
		}
		out = append(out, skillDiscoverItem{
			Name:       cleanName,
			Title:      ent.Name,
			Source:     sourceID,
			SourceName: sourceName,
			InstallURL: rawPrefix + ent.Name + "/SKILL.md",
			RepoURL:    repoURL,
		})
	}
	return out, nil
}

func fetchWorkshopSkillItems() ([]skillDiscoverItem, error) {
	rawItems, err := fetchWorkshopIndexRaw()
	if err != nil {
		return nil, err
	}
	out := make([]skillDiscoverItem, 0)
	for _, m := range rawItems {
		kind, _ := m["kind"].(string)
		kl := strings.ToLower(strings.TrimSpace(kind))
		if kl != "skill" && kl != "plugin" {
			continue
		}
		nameRaw, _ := m["name"].(string)
		if nameRaw == "" {
			nameRaw, _ = m["id"].(string)
		}
		cleanName := sanitizeCustomSkillDirName(nameRaw)
		if cleanName == "" {
			continue
		}
		installURL, _ := m["installUrl"].(string)
		if installURL == "" {
			installURL, _ = m["skillUrl"].(string)
		}
		if installURL == "" {
			installURL, _ = m["repoUrl"].(string)
		}
		if strings.TrimSpace(installURL) == "" {
			continue
		}
		title, _ := m["title"].(string)
		desc, _ := m["description"].(string)
		if desc == "" {
			desc, _ = m["desc"].(string)
		}
		repoURL, _ := m["repoUrl"].(string)
		out = append(out, skillDiscoverItem{
			Name:       cleanName,
			Title:      textutil.FirstNonEmpty(strings.TrimSpace(title), cleanName),
			Desc:       strings.TrimSpace(desc),
			Source:     "workshop",
			SourceName: "创意工坊",
			InstallURL: strings.TrimSpace(installURL),
			RepoURL:    strings.TrimSpace(repoURL),
		})
	}
	return out, nil
}

func HandleSkillsDiscover(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	src := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source")))
	if src == "" {
		src = "all"
	}
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")

	var rawItems []skillDiscoverItem
	var sources []discoverSourceStatus
	var cachedAt int64

	if !refresh {
		discoverCacheMu.Lock()
		ent, ok := skillDiscoverMem[src]
		discoverCacheMu.Unlock()
		if ok && time.Since(time.Unix(ent.CachedAt, 0)) < discoverCacheTTL {
			rawItems = ent.Items
			sources = ent.Sources
			cachedAt = ent.CachedAt
		}
	}

	if cachedAt == 0 {
		rawItems = make([]skillDiscoverItem, 0, 48)
		sources = make([]discoverSourceStatus, 0, 3)
		if src == "all" || src == "workshop" {
			list, err := fetchWorkshopSkillItems()
			if err != nil {
				sources = append(sources, discoverSourceStatus{ID: "workshop", Name: "创意工坊", OK: false, Error: textutil.SanitizeErrorSnippet(err.Error())})
			} else {
				sources = append(sources, discoverSourceStatus{ID: "workshop", Name: "创意工坊", OK: true, Count: len(list)})
				rawItems = append(rawItems, list...)
			}
		}
		if src == "all" || src == "anthropic" {
			list, err := fetchGitHubSkillDirSource(
				effectiveAnthropicSkillsAPIURL(),
				"anthropic",
				"Anthropic 官方",
				"https://raw.githubusercontent.com/anthropics/skills/main/skills/",
				"https://github.com/anthropics/skills/tree/main/skills/",
			)
			if err != nil {
				sources = append(sources, discoverSourceStatus{ID: "anthropic", Name: "Anthropic 官方", OK: false, Error: textutil.SanitizeErrorSnippet(err.Error())})
			} else {
				sources = append(sources, discoverSourceStatus{ID: "anthropic", Name: "Anthropic 官方", OK: true, Count: len(list)})
				rawItems = append(rawItems, list...)
			}
		}
		if src == "all" || src == "openai" {
			list, err := fetchGitHubSkillDirSource(
				effectiveOpenAISkillsAPIURL(),
				"openai",
				"OpenAI 官方",
				"https://raw.githubusercontent.com/openai/skills/main/skills/.curated/",
				"https://github.com/openai/skills/tree/main/skills/.curated/",
			)
			if err != nil {
				sources = append(sources, discoverSourceStatus{ID: "openai", Name: "OpenAI 官方", OK: false, Error: textutil.SanitizeErrorSnippet(err.Error())})
			} else {
				sources = append(sources, discoverSourceStatus{ID: "openai", Name: "OpenAI 官方", OK: true, Count: len(list)})
				rawItems = append(rawItems, list...)
			}
		}
		cachedAt = time.Now().Unix()
		discoverCacheMu.Lock()
		skillDiscoverMem[src] = skillDiscoverCacheEntry{Items: rawItems, Sources: sources, CachedAt: cachedAt}
		discoverCacheMu.Unlock()
	}

	// 实时标记本地已安装状态并按关键词过滤
	installedSet := builtinSkillNameSet()
	for _, cs := range CollectCustomSkillsState() {
		installedSet[strings.ToLower(cs.Name)] = true
	}
	ql := strings.ToLower(q)
	filtered := make([]skillDiscoverItem, 0, len(rawItems))
	for _, it := range rawItems {
		if ql != "" && !strings.Contains(strings.ToLower(it.Name+" "+it.Title+" "+it.Desc+" "+it.SourceName), ql) {
			continue
		}
		cp := it
		cp.Installed = installedSet[strings.ToLower(cp.Name)]
		filtered = append(filtered, cp)
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"items":    filtered,
		"sources":  sources,
		"cachedAt": cachedAt,
	})
}
