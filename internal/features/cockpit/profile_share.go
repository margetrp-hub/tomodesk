package cockpit

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/addons"
	"github.com/margetrp-hub/tomodesk/internal/features/memory"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
	"github.com/margetrp-hub/tomodesk/internal/features/skins"
)

const (
	OhlaoProfileSchemaV1        = "ohlao-profile-v1"
	maxProfileImportDataChars   = 256 * 1024
	maxProfileImportDecodedSize = 256 * 1024
	maxProfileRemoteFetchBytes  = 512 * 1024
	maxProfileUndoStash         = 10
	profileUndoTTL              = 10 * time.Minute
)

// deepLinkScheme returns the edition-configured deeplink scheme via Host
// (vendor-neutral default "tomodesk"; downstream editions inject their own).
func deepLinkScheme() string {
	if host != nil && host.DeepLinkScheme != nil {
		if s := strings.ToLower(strings.TrimSpace(host.DeepLinkScheme())); s != "" {
			return s
		}
	}
	return "tomodesk"
}

var (
	allowedProfileImportHosts = map[string]bool{
		"craft.ohlaoai.com": true,
		"craft.nisoogo.cv":  true,
	}

	sensitiveKeyNameRe = regexp.MustCompile(`(?i)(key|token|secret|pass|pwd|auth|cookie|bearer|cred|private|jwt|sign|session)`)
	SafeModelIdentRe   = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,96}$`)

	// 导出前终极正则密钥门禁：一旦序列化结果命中任一疑似明文凭据或本机真实用户目录，直接拒绝导出/导入
	GateSkTokenRe        = regexp.MustCompile(`(?i)\b(?:sk|rk|pk|pak|uak|ak)[-_][A-Za-z0-9._-]{8,}`)
	gateJWTRe            = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
	gateVendorTokenRe    = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_]{10,}|github_pat_[A-Za-z0-9_]{12,}|AIza[0-9A-Za-z_-]{16,}|AKIA[0-9A-Z]{12,}|xox[baprs]-[A-Za-z0-9-]{10,}|hf_[A-Za-z0-9]{16,})\b`)
	GateBearerRe         = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)
	GateBasicAuthURLRe   = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^/\s"@]*:[^/\s"@]+@`)
	gatePEMPrivateKeyRe  = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	gateSensitiveKVRe    = regexp.MustCompile(`(?i)"[^"]*(?:api[_-]?key|auth[_-]?token|access[_-]?token|refresh[_-]?token|client[_-]?secret|password|passwd|private[_-]?key|cookie|jwt|bearer|authorization)"\s*:\s*"[^"]+"`)
	gateLeakedUserPathRe = regexp.MustCompile(`(?i)(?:[A-Za-z]:(?:\\\\|/)Users(?:\\\\|/)|file:///(?:[A-Za-z]:/)?Users/|file:///home/)[A-Za-z0-9._-]+`)

	reFileWinUsersSub  = regexp.MustCompile(`(?i)file:///[A-Za-z]:/Users/[^/,\s"';]+`)
	reFileUnixUsersSub = regexp.MustCompile(`(?i)file:///(?:Users|home)/[^/,\s"';]+`)
	reWinUsersSub      = regexp.MustCompile(`(?i)[A-Za-z]:(?:\\\\|[/\\])Users(?:\\\\|[/\\])[^/\\,\s"';]+`)
	reUnixUsersSub     = regexp.MustCompile(`(^|[\s=:"'(])/(?:Users|home)/[^/,\s"');]+`)

	allowedSoundPacks   = map[string]bool{"off": true, "mechanical": true, "arcade": true, "chime": true, "minimal": true}
	allowedSoundEvents  = map[string]bool{"task_done": true, "task_error": true, "low_balance": true, "cache_drop": true}
	allowedBannerStyles = map[string]bool{"none": true, "minimal": true, "arcade": true, "cyber": true, "crest": true}
	allowedPromptEngs   = map[string]bool{"off": true, "powershell": true, "starship": true, "oh-my-posh": true}
	allowedSplashHeroes = map[string]bool{"auto": true, "hajimi": true, "cmei": true, "gmei": true, "dafeiyu": true, "doubao": true, "kmei": true}

	allowedExportDIYKeys = map[string]bool{
		"packId":            true,
		"accentOverride":    true,
		"fontFamily":        true,
		"fontSize":          true,
		"fontLigatures":     true,
		"borderRadius":      true,
		"glassBlur":         true,
		"bgOpacity":         true,
		"wallpaperUrl":      true,
		"customCss":         true,
		"statuslineStyle":   true,
		"statuslineModules": true,
		"splashEnabled":     true,
		"splashPreset":      true,
		"splashDurationMs":  true,
		"splashTitle":       true,
		"splashMediaUrl":    true,
		"splashHero":        true,
		"splashRoster":      true,
		"cliBannerEnabled":  true,
		"cliBannerStyle":    true,
		"soundEnabled":      true,
		"soundPack":         true,
		"soundEvents":       true,
		"promptEngine":      true,
		"palette":           true,
	}

	ProfileImportMu      sync.Mutex
	profileUndoSeq       uint64
	ProfileImportStashes []ProfileImportUndoRecord
	ProfileHTTPTransport http.RoundTripper // 单测可注入受控 RoundTripper，生产为 nil 使用默认 Transport
)

type OhlaoSharedProfile struct {
	Schema          string                     `json:"schema"`
	ExportedAt      string                     `json:"exportedAt"`
	AppVersion      string                     `json:"appVersion"`
	Name            string                     `json:"name"`
	Description     string                     `json:"description,omitempty"`
	Theme           sharedThemeSpec            `json:"theme"`
	DIY             map[string]any             `json:"diy"`
	TerminalUX      sharedTerminalUXSpec       `json:"terminalUX"`
	MCPDeclarations map[string][]sharedMCPDecl `json:"mcpDeclarations"`
	RulesManifest   []sharedRuleManifestEntry  `json:"rulesManifest"`
	ScenarioSlots   sharedScenarioSlotsSpec    `json:"scenarioSlots"`
}

type sharedThemeSpec struct {
	ActivePack      string `json:"activePack"`
	IncludeElectron bool   `json:"includeElectron"`
}

type sharedTerminalUXSpec struct {
	StatuslineEnabled bool     `json:"statuslineEnabled"`
	StatuslineStyle   string   `json:"statuslineStyle"`
	StatuslineModules []string `json:"statuslineModules"`
	RehydrateTargets  []string `json:"rehydrateTargets"`
	SoundEnabled      bool     `json:"soundEnabled"`
	SoundPack         string   `json:"soundPack"`
	SoundEvents       []string `json:"soundEvents"`
	CLIBannerEnabled  bool     `json:"cliBannerEnabled"`
	CLIBannerStyle    string   `json:"cliBannerStyle"`
	PromptEngine      string   `json:"promptEngine"`
	HotkeyEnabled     bool     `json:"hotkeyEnabled"`
	HotkeyCombo       string   `json:"hotkeyCombo"`
}

type sharedMCPDecl struct {
	Name            string   `json:"name"`
	Transport       string   `json:"transport"` // "stdio" | "http" | "sse" | "plugin"
	Command         string   `json:"command,omitempty"`
	Args            []string `json:"args,omitempty"`
	EndpointHost    string   `json:"endpointHost,omitempty"`
	RequiredEnvKeys []string `json:"requiredEnvKeys,omitempty"`
	RedactedCount   int      `json:"redactedCount,omitempty"`
}

type sharedRuleManifestEntry struct {
	Client      string `json:"client"`
	ClientName  string `json:"clientName"`
	FileName    string `json:"fileName"`
	DisplayPath string `json:"displayPath"`
	Exists      bool   `json:"exists"`
	Lines       int    `json:"lines"`
}

type sharedKeySlotDescriptor struct {
	SlotName   string `json:"slotName"`
	TierBadge  string `json:"tierBadge"`
	RateHint   string `json:"rateHint"`
	IsHighRate bool   `json:"isHighRate"`
}

type sharedScenarioSlotsSpec struct {
	ActiveMode     string                    `json:"activeMode"`
	PlatformProtos map[string]string         `json:"platformProtos,omitempty"`
	PlatformModels map[string]string         `json:"platformModels,omitempty"`
	ClaudeSlots    map[string]string         `json:"claudeSlots,omitempty"`
	KeySlots       []sharedKeySlotDescriptor `json:"keySlots,omitempty"`
}

type profileImportDiffItem struct {
	Section string `json:"section"`
	Field   string `json:"field"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Desc    string `json:"desc"`
}

type profileMCPChecklistItem struct {
	Client        string   `json:"client"`
	ServerName    string   `json:"serverName"`
	InstalledHere bool     `json:"installedHere"`
	RequiredEnvs  []string `json:"requiredEnvs,omitempty"`
}

type ProfileImportUndoRecord struct {
	UndoToken          string                     `json:"undoToken"`
	SnapshotID         string                     `json:"snapshotId"`
	PrevSkinDIYExisted bool                       `json:"prevSkinDiyExisted"`
	PrevSkinDIYBytes   []byte                     `json:"prevSkinDiyBytes,omitempty"`
	PrevSkinStExisted  bool                       `json:"prevSkinStExisted"`
	PrevSkinStBytes    []byte                     `json:"prevSkinStBytes,omitempty"`
	PrevHotkeyExisted  bool                       `json:"prevHotkeyExisted"`
	PrevHotkeyBytes    []byte                     `json:"prevHotkeyBytes,omitempty"`
	PrevRehydrate      memory.HooksRehydrateState `json:"prevRehydrate"`
	PrevStatuslineOn   bool                       `json:"prevStatuslineOn"`
	PrevNotifyHookOn   bool                       `json:"prevNotifyHookOn"`
	CreatedAtUnixMs    int64                      `json:"createdAtUnixMs"`
	ExpiresAtUnixMs    int64                      `json:"expiresAtUnixMs"`
}

// ---------- 1. 零密钥清洗与终极正则门禁 ----------

func looksLikeSecretString(v string) bool {
	s := strings.TrimSpace(v)
	if s == "" {
		return false
	}
	return GateSkTokenRe.MatchString(s) ||
		gateJWTRe.MatchString(s) ||
		gateVendorTokenRe.MatchString(s) ||
		GateBearerRe.MatchString(s) ||
		GateBasicAuthURLRe.MatchString(s) ||
		gatePEMPrivateKeyRe.MatchString(s)
}

func replaceFoldAll(s, oldSub, newSub string) string {
	if oldSub == "" || len(s) < len(oldSub) {
		return s
	}
	var out strings.Builder
	i := 0
	n := len(s)
	m := len(oldSub)
	for i < n {
		if i+m <= n && strings.EqualFold(s[i:i+m], oldSub) {
			out.WriteString(newSub)
			i += m
			continue
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String()
}

// anonymizePortablePath 对任意字符串（含 --flag=C:\Users\foo、file:///C:/Users/foo 等内嵌路径）执行非锚定全局主目录脱敏。
func anonymizePortablePath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = reFileWinUsersSub.ReplaceAllString(s, "file:///~")
	s = reFileUnixUsersSub.ReplaceAllString(s, "file:///~")

	if h := strings.TrimSpace(host.HomeDir()); h != "" {
		hSlash := strings.ReplaceAll(h, `\`, "/")
		hBack := strings.ReplaceAll(h, "/", `\`)
		hEsc := strings.ReplaceAll(hBack, `\`, `\\`)
		s = replaceFoldAll(s, "file:///"+hSlash, "file:///~")
		s = replaceFoldAll(s, hEsc, "~")
		s = replaceFoldAll(s, hBack, "~")
		s = replaceFoldAll(s, hSlash, "~")
	}

	s = reWinUsersSub.ReplaceAllString(s, "~")
	s = reUnixUsersSub.ReplaceAllString(s, "${1}~")
	return s
}

func isHeaderCLIArgFlag(flagToken string) (isBareHeaderFlag bool, isInlineHeaderFlag bool) {
	low := strings.ToLower(strings.TrimSpace(flagToken))
	if low == "-h" && flagToken == "-H" {
		return true, false
	}
	if low == "--header" || low == "--headers" {
		return true, false
	}
	if strings.HasPrefix(flagToken, "-H") && len(flagToken) > 2 {
		return false, true
	}
	if strings.HasPrefix(low, "--header=") || strings.HasPrefix(low, "--headers=") {
		return false, true
	}
	return false, false
}

func isSensitiveHeaderOrKVArg(s string) bool {
	if eq := strings.IndexByte(s, '='); eq > 0 {
		lhs := strings.TrimSpace(s[:eq])
		rhs := strings.TrimSpace(s[eq+1:])
		if sensitiveKeyNameRe.MatchString(lhs) || looksLikeSecretString(rhs) {
			return true
		}
	}
	if col := strings.IndexByte(s, ':'); col > 1 {
		lhs := strings.TrimSpace(s[:col])
		rhs := strings.TrimSpace(s[col+1:])
		if !strings.ContainsAny(lhs, `/\`) && (sensitiveKeyNameRe.MatchString(lhs) || looksLikeSecretString(rhs)) {
			return true
		}
	}
	return false
}

func sanitizeMCPArgList(rawArgs []string) (clean []string, redacted int) {
	skipNextValue := false
	for _, arg := range rawArgs {
		t := strings.TrimSpace(arg)
		if skipNextValue {
			skipNextValue = false
			redacted++
			continue
		}
		if t == "" {
			continue
		}
		if bareHdr, inlineHdr := isHeaderCLIArgFlag(t); bareHdr {
			skipNextValue = true
			redacted++
			continue
		} else if inlineHdr {
			redacted++
			continue
		}
		// 检测 --api-key xxx 或 --token=xxx 形态
		if strings.HasPrefix(t, "-") {
			if eq := strings.IndexByte(t, '='); eq > 0 {
				flagName := t[:eq]
				flagVal := t[eq+1:]
				if sensitiveKeyNameRe.MatchString(flagName) || looksLikeSecretString(flagVal) || isSensitiveHeaderOrKVArg(flagVal) {
					redacted++
					continue
				}
			} else if sensitiveKeyNameRe.MatchString(t) {
				skipNextValue = true
				redacted++
				continue
			}
		}
		if looksLikeSecretString(t) || isSensitiveHeaderOrKVArg(t) {
			redacted++
			continue
		}
		clean = append(clean, anonymizePortablePath(t))
	}
	return clean, redacted
}

func sanitizeMCPEndpointHost(rawURL string) (hostOnly string, redacted int) {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return "", 0
	}
	u, err := neturl.Parse(s)
	if err != nil || u.Host == "" {
		if looksLikeSecretString(s) {
			return "", 1
		}
		return "", 0
	}
	if u.User != nil {
		redacted++
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k, vals := range q {
			if sensitiveKeyNameRe.MatchString(k) {
				redacted++
				continue
			}
			for _, v := range vals {
				if looksLikeSecretString(v) {
					redacted++
					break
				}
			}
		}
	}
	return u.Scheme + "://" + u.Hostname(), redacted
}

func extractSafeMCPDeclsFromJSON(path string, topKeys ...string) []sharedMCPDecl {
	m, err := parseJSONMapLenient(path)
	if err != nil || len(m) == 0 {
		return nil
	}
	var out []sharedMCPDecl
	for _, tk := range topKeys {
		srvMap, ok := m[tk].(map[string]any)
		if !ok {
			continue
		}
		names := make([]string, 0, len(srvMap))
		for k := range srvMap {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, name := range names {
			cleanName := strings.TrimSpace(name)
			if cleanName == "" || looksLikeSecretString(cleanName) {
				continue
			}
			sub, ok := srvMap[name].(map[string]any)
			if !ok || sub == nil {
				continue
			}
			if dis, ok := sub["disabled"].(bool); ok && dis {
				continue
			}
			if en, ok := sub["enabled"].(bool); ok && !en {
				continue
			}

			decl := sharedMCPDecl{
				Name:      cleanName,
				Transport: "stdio",
			}
			redacted := 0

			// OpenCode 支持 command 为 []string，标准 MCP 为 string + args []string
			switch cmdVal := sub["command"].(type) {
			case string:
				if looksLikeSecretString(cmdVal) {
					redacted++
				} else {
					decl.Command = anonymizePortablePath(cmdVal)
				}
			case []any:
				strSlice := make([]string, 0, len(cmdVal))
				for _, item := range cmdVal {
					if s, ok := item.(string); ok {
						strSlice = append(strSlice, s)
					}
				}
				if len(strSlice) > 0 {
					if looksLikeSecretString(strSlice[0]) {
						redacted++
					} else {
						decl.Command = anonymizePortablePath(strSlice[0])
					}
					if len(strSlice) > 1 {
						cArgs, rCnt := sanitizeMCPArgList(strSlice[1:])
						decl.Args = cArgs
						redacted += rCnt
					}
				}
			}

			if rawArgs, ok := sub["args"].([]any); ok {
				strArgs := make([]string, 0, len(rawArgs))
				for _, a := range rawArgs {
					if s, ok := a.(string); ok {
						strArgs = append(strArgs, s)
					}
				}
				cArgs, rCnt := sanitizeMCPArgList(strArgs)
				decl.Args = append(decl.Args, cArgs...)
				redacted += rCnt
			}

			for _, urlField := range []string{"url", "serverUrl", "httpUrl", "endpoint"} {
				if uStr, ok := sub[urlField].(string); ok && strings.TrimSpace(uStr) != "" {
					decl.Transport = "http"
					h, rCnt := sanitizeMCPEndpointHost(uStr)
					decl.EndpointHost = h
					redacted += rCnt
					break
				}
			}
			if tStr, ok := sub["type"].(string); ok && strings.EqualFold(tStr, "sse") {
				decl.Transport = "sse"
			}

			// headers 整块剥离，仅计数
			if hdrs, ok := sub["headers"].(map[string]any); ok && len(hdrs) > 0 {
				redacted += len(hdrs)
			}

			// env / environment：仅保留需要的环境变量键名清单，绝不导出任何值！
			envKeySet := map[string]bool{}
			for _, envField := range []string{"env", "environment"} {
				if envMap, ok := sub[envField].(map[string]any); ok {
					for ek, ev := range envMap {
						ek = strings.TrimSpace(ek)
						if ek == "" {
							continue
						}
						valStr := fmt.Sprintf("%v", ev)
						if sensitiveKeyNameRe.MatchString(ek) || looksLikeSecretString(valStr) {
							envKeySet[ek] = true
							redacted++
						} else {
							envKeySet[ek] = true
						}
					}
				}
			}
			if len(envKeySet) > 0 {
				keys := make([]string, 0, len(envKeySet))
				for k := range envKeySet {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				decl.RequiredEnvKeys = keys
			}
			decl.RedactedCount = redacted
			out = append(out, decl)
		}
	}
	return out
}

func extractSafeCodexTOMLMCPDecls(content string) []sharedMCPDecl {
	norm := strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n")
	byName := map[string]*sharedMCPDecl{}
	disabled := map[string]bool{}
	var order []string

	curSrv := ""
	curIsEnv := false
	curIsRoot := false
	kvLineRe := regexp.MustCompile(`^\s*([A-Za-z0-9_.-]+)\s*=\s*(.+)$`)

	for _, line := range strings.Split(norm, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if strings.HasPrefix(trim, "[") {
			curSrv, curIsEnv, curIsRoot = "", false, false
			if strings.HasPrefix(trim, "[[") {
				continue
			}
			closeIdx := strings.IndexByte(trim, ']')
			if closeIdx <= 1 {
				continue
			}
			inside := strings.TrimSpace(trim[1:closeIdx])
			if strings.HasPrefix(inside, "mcp_servers.") {
				name, isSub := parseTOMLMCPHeaderName(inside)
				if name != "" && !looksLikeSecretString(name) {
					if _, exists := byName[name]; !exists {
						byName[name] = &sharedMCPDecl{Name: name, Transport: "stdio"}
						order = append(order, name)
					}
					curSrv = name
					curIsRoot = !isSub
					curIsEnv = isSub && strings.HasSuffix(inside, ".env")
				}
			}
			continue
		}
		if curSrv == "" {
			continue
		}
		m := kvLineRe.FindStringSubmatch(trim)
		if len(m) != 3 {
			continue
		}
		k := strings.TrimSpace(m[1])
		vRaw := strings.TrimSpace(m[2])
		if hashIdx := strings.Index(vRaw, " #"); hashIdx >= 0 {
			vRaw = strings.TrimSpace(vRaw[:hashIdx])
		}
		vUnquoted := strings.Trim(vRaw, `"'`)
		decl := byName[curSrv]

		if curIsEnv {
			decl.RequiredEnvKeys = append(decl.RequiredEnvKeys, k)
			if sensitiveKeyNameRe.MatchString(k) || looksLikeSecretString(vUnquoted) {
				decl.RedactedCount++
			}
			continue
		}
		if !curIsRoot {
			continue
		}
		switch k {
		case "enabled":
			if strings.EqualFold(vUnquoted, "false") {
				disabled[curSrv] = true
			}
		case "command":
			if looksLikeSecretString(vUnquoted) {
				decl.RedactedCount++
			} else {
				decl.Command = anonymizePortablePath(vUnquoted)
			}
		case "url":
			decl.Transport = "http"
			h, rCnt := sanitizeMCPEndpointHost(vUnquoted)
			decl.EndpointHost = h
			decl.RedactedCount += rCnt
		case "env_vars", "bearer_token_env_var":
			if vUnquoted != "" && !strings.HasPrefix(vRaw, "[") {
				decl.RequiredEnvKeys = append(decl.RequiredEnvKeys, vUnquoted)
			}
		case "args":
			var parsedArgs []string
			if json.Unmarshal([]byte(vRaw), &parsedArgs) == nil {
				cArgs, rCnt := sanitizeMCPArgList(parsedArgs)
				decl.Args = cArgs
				decl.RedactedCount += rCnt
			}
		default:
			if sensitiveKeyNameRe.MatchString(k) || looksLikeSecretString(vUnquoted) {
				decl.RedactedCount++
			}
		}
	}

	out := make([]sharedMCPDecl, 0, len(order))
	for _, name := range order {
		if disabled[name] {
			continue
		}
		d := byName[name]
		d.RequiredEnvKeys = dedupSortedStrings(d.RequiredEnvKeys)
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func collectAllSafeMCPDeclarations() map[string][]sharedMCPDecl {
	res := map[string][]sharedMCPDecl{}

	// Antigravity
	var agDecls []sharedMCPDecl
	agDecls = append(agDecls, extractSafeMCPDeclsFromJSON(filepath.Join(clientpaths.GeminiDir(), "antigravity", "mcp_config.json"), "mcpServers", "mcp")...)
	if ents, err := os.ReadDir(addons.PluginsRootDir()); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				agDecls = append(agDecls, extractSafeMCPDeclsFromJSON(filepath.Join(addons.PluginsRootDir(), e.Name(), "mcp_config.json"), "mcpServers")...)
			}
		}
	}
	res["antigravity"] = dedupMCPDecls(agDecls)

	// Claude Code
	var claudeDecls []sharedMCPDecl
	claudeDecls = append(claudeDecls, extractSafeMCPDeclsFromJSON(filepath.Join(host.HomeDir(), ".claude.json"), "mcpServers")...)
	claudeDecls = append(claudeDecls, extractSafeMCPDeclsFromJSON(clientpaths.ClaudeSettingsPath(), "mcpServers")...)
	res["claude"] = dedupMCPDecls(claudeDecls)

	// Codex
	res["codex"] = extractSafeCodexTOMLMCPDecls(fsutil.ReadFileString(filepath.Join(clientpaths.CodexHomeDir(), "config.toml")))

	// OpenCode
	res["opencode"] = dedupMCPDecls(extractSafeMCPDeclsFromJSON(clientpaths.OpenCodeConfigPath(), "mcp", "mcpServers"))

	return res
}

func dedupMCPDecls(list []sharedMCPDecl) []sharedMCPDecl {
	seen := map[string]bool{}
	out := make([]sharedMCPDecl, 0, len(list))
	for _, item := range list {
		if item.Name == "" || seen[item.Name] {
			continue
		}
		seen[item.Name] = true
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// verifyZeroSecretsGate 对即将导出或待导入的序列化 JSON 字节执行硬性正则安全门禁。
func VerifyZeroSecretsGate(rawJSON []byte) error {
	s := string(rawJSON)
	switch {
	case GateSkTokenRe.MatchString(s):
		return fmt.Errorf("安全门禁拦截：检测到疑似 sk-/rk-/pk-/pak-/uak_ 明文密钥")
	case gateJWTRe.MatchString(s):
		return fmt.Errorf("安全门禁拦截：检测到疑似 JWT 令牌")
	case gateVendorTokenRe.MatchString(s):
		return fmt.Errorf("安全门禁拦截：检测到疑似第三方平台 API Token")
	case GateBearerRe.MatchString(s):
		return fmt.Errorf("安全门禁拦截：检测到疑似 Bearer 授权凭据")
	case GateBasicAuthURLRe.MatchString(s):
		return fmt.Errorf("安全门禁拦截：检测到含账号密码的连接串或代理 URL")
	case gatePEMPrivateKeyRe.MatchString(s):
		return fmt.Errorf("安全门禁拦截：检测到疑似私钥块")
	case gateSensitiveKVRe.MatchString(s):
		return fmt.Errorf("安全门禁拦截：检测到非空的敏感凭据键值字段")
	case gateLeakedUserPathRe.MatchString(s):
		return fmt.Errorf("安全门禁拦截：检测到未脱敏的本机用户目录路径")
	}
	return nil
}

// ---------- 2. DIY / 音效 / 横幅 / 提示符 / 场景槽位采集与清洗 ----------

func sanitizeSharedDIYMap(src map[string]any) map[string]any {
	out := map[string]any{}
	if len(src) == 0 {
		return out
	}
	for k, v := range src {
		if !allowedExportDIYKeys[k] || sensitiveKeyNameRe.MatchString(k) {
			continue
		}
		switch k {
		case "wallpaperUrl", "splashMediaUrl":
			// 仅保留公开 https:// 媒体链接，剥离本机私有文件路径
			if s, ok := v.(string); ok {
				s = strings.TrimSpace(s)
				if strings.HasPrefix(strings.ToLower(s), "https://") && !GateBasicAuthURLRe.MatchString(s) {
					if cleaned := skins.SanitizeSkinWallpaperURL(s); cleaned != "" {
						out[k] = cleaned
					}
				}
			}
		case "customCss":
			if s, ok := v.(string); ok {
				css := skins.SanitizeSkinCustomCSS(s)
				if !looksLikeSecretString(css) && css != "" {
					out[k] = css
				}
			}
		case "soundPack":
			if s, ok := v.(string); ok {
				s = strings.ToLower(strings.TrimSpace(s))
				if allowedSoundPacks[s] {
					out[k] = s
				}
			}
		case "soundEvents":
			var evs []string
			switch arr := v.(type) {
			case []any:
				for _, it := range arr {
					if s, ok := it.(string); ok && allowedSoundEvents[strings.ToLower(strings.TrimSpace(s))] {
						evs = append(evs, strings.ToLower(strings.TrimSpace(s)))
					}
				}
			case []string:
				for _, s := range arr {
					if allowedSoundEvents[strings.ToLower(strings.TrimSpace(s))] {
						evs = append(evs, strings.ToLower(strings.TrimSpace(s)))
					}
				}
			}
			if len(evs) > 0 {
				out[k] = dedupSortedStrings(evs)
			}
		case "cliBannerStyle":
			if s, ok := v.(string); ok {
				s = strings.ToLower(strings.TrimSpace(s))
				if allowedBannerStyles[s] {
					out[k] = s
				}
			}
		case "promptEngine":
			if s, ok := v.(string); ok {
				s = strings.ToLower(strings.TrimSpace(s))
				if allowedPromptEngs[s] {
					out[k] = s
				}
			}
		case "splashHero":
			if s, ok := v.(string); ok {
				s = strings.ToLower(strings.TrimSpace(s))
				if allowedSplashHeroes[s] {
					out[k] = s
				}
			}
		case "splashRoster":
			var roster []string
			switch arr := v.(type) {
			case []any:
				for _, it := range arr {
					if s, ok := it.(string); ok {
						sl := strings.ToLower(strings.TrimSpace(s))
						if sl != "auto" && allowedSplashHeroes[sl] {
							roster = append(roster, sl)
						}
					}
				}
			case []string:
				for _, s := range arr {
					sl := strings.ToLower(strings.TrimSpace(s))
					if sl != "auto" && allowedSplashHeroes[sl] {
						roster = append(roster, sl)
					}
				}
			}
			if len(roster) > 0 {
				out[k] = dedupSortedStrings(roster)
			}
		default:
			if s, ok := v.(string); ok && looksLikeSecretString(s) {
				continue
			}
			out[k] = v
		}
	}
	return out
}

func ReadCurrentDIYAsMap() map[string]any {
	skins.SkinMu.Lock()
	diyStruct := skins.LoadSkinDIYConfig()
	rawBytes, _ := os.ReadFile(skins.SkinDIYFilePath())
	skins.SkinMu.Unlock()

	merged := map[string]any{}
	if b, err := json.Marshal(diyStruct); err == nil {
		_ = json.Unmarshal(b, &merged)
	}
	if len(rawBytes) > 0 {
		var diskMap map[string]any
		if json.Unmarshal(rawBytes, &diskMap) == nil {
			for k, v := range diskMap {
				if _, exists := merged[k]; !exists {
					merged[k] = v
				}
			}
		}
	}
	return sanitizeSharedDIYMap(merged)
}

func ReadCurrentSkinPersisted() (activePack string, includeElectron bool) {
	skins.SkinMu.Lock()
	defer skins.SkinMu.Unlock()
	raw, err := os.ReadFile(skins.SkinStateFilePath())
	if err != nil {
		return "liquid", false
	}
	var st skins.SkinPersistedState
	if json.Unmarshal(raw, &st) != nil {
		return "liquid", false
	}
	return textutil.FirstNonEmpty(st.ActivePack, "liquid"), st.IncludeElectron
}

func BuildExportProfileBundle(name, description string) (OhlaoSharedProfile, []byte, error) {
	name = anonymizePortablePath(strings.TrimSpace(name))
	if name == "" {
		name = "OHLAO 极客工作台配置快照"
	}
	description = anonymizePortablePath(strings.TrimSpace(description))

	activePack, incElec := ReadCurrentSkinPersisted()
	diyMap := ReadCurrentDIYAsMap()

	claudeReh, statuslineOn := memory.DetectClaudeHooksConfigured()
	var rehTargets []string
	if claudeReh {
		rehTargets = append(rehTargets, "claude")
	}
	if memory.HasRehydrateMarkerBlock(memory.CodexAgentsRulesPath()) {
		rehTargets = append(rehTargets, "codex")
	}

	hk := currentHotkeyStateSnapshot()

	strFromDIY := func(k, def string) string {
		if v, ok := diyMap[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return def
	}
	boolFromDIY := func(k string, def bool) bool {
		if v, ok := diyMap[k].(bool); ok {
			return v
		}
		return def
	}
	sliceFromDIY := func(k string) []string {
		var out []string
		switch arr := diyMap[k].(type) {
		case []any:
			for _, it := range arr {
				if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
					out = append(out, strings.TrimSpace(s))
				}
			}
		case []string:
			out = append(out, arr...)
		}
		return out
	}

	tux := sharedTerminalUXSpec{
		StatuslineEnabled: statuslineOn,
		StatuslineStyle:   strFromDIY("statuslineStyle", "pill"),
		StatuslineModules: sliceFromDIY("statuslineModules"),
		RehydrateTargets:  rehTargets,
		SoundEnabled:      boolFromDIY("soundEnabled", false),
		SoundPack:         strFromDIY("soundPack", "off"),
		SoundEvents:       sliceFromDIY("soundEvents"),
		CLIBannerEnabled:  boolFromDIY("cliBannerEnabled", false),
		CLIBannerStyle:    strFromDIY("cliBannerStyle", "none"),
		PromptEngine:      strFromDIY("promptEngine", "off"),
		HotkeyEnabled:     hk.Enabled,
		HotkeyCombo:       hk.Combo,
	}

	// 规则文件清单（仅文件名与行数，绝不导出规则正文）
	matrix := ScanCockpitClientMatrix()
	rulesManifest := make([]sharedRuleManifestEntry, 0, len(matrix))
	for _, cm := range matrix {
		rulesManifest = append(rulesManifest, sharedRuleManifestEntry{
			Client:      cm.ID,
			ClientName:  cm.Name,
			FileName:    filepath.Base(cm.RulesFile),
			DisplayPath: cm.RulesFile,
			Exists:      cm.RulesExists,
			Lines:       cm.RulesLines,
		})
	}

	// 场景槽位名称 / 目标倍率 / 非敏感协议与模型映射（零密钥、零账号）
	s := host.SettingsSnapshot()
	mode := strings.TrimSpace(s.Mode)
	keysCopy := s.Keys
	protos := map[string]string{}
	for k, v := range s.PlatformProtos {
		if SafeModelIdentRe.MatchString(k) && SafeModelIdentRe.MatchString(v) {
			protos[k] = platforms.NormalizePlatformProto(v)
		}
	}
	models := map[string]string{}
	for k, v := range s.PlatformModels {
		v = strings.TrimSpace(v)
		if SafeModelIdentRe.MatchString(k) && SafeModelIdentRe.MatchString(v) && !looksLikeSecretString(v) {
			models[k] = v
		}
	}
	cSlots := map[string]string{}
	for k, v := range s.ClaudeSlots {
		v = strings.TrimSpace(v)
		if SafeModelIdentRe.MatchString(k) && SafeModelIdentRe.MatchString(v) && !looksLikeSecretString(v) {
			cSlots[k] = v
		}
	}

	if mode == "" {
		mode = "gateway"
	}
	keySlots := make([]sharedKeySlotDescriptor, 0, len(keysCopy))
	for idx, ke := range keysCopy {
		slotLabel := strings.TrimSpace(ke.Label)
		// 严防用户在 Label 中误粘贴 sk- 密钥
		if slotLabel == "" || looksLikeSecretString(slotLabel) {
			slotLabel = fmt.Sprintf("分组槽位 #%d", idx+1)
		}
		isHigh, badge, hint := classifyKeyRateTier(slotLabel, "")
		keySlots = append(keySlots, sharedKeySlotDescriptor{
			SlotName:   slotLabel,
			TierBadge:  badge,
			RateHint:   hint,
			IsHighRate: isHigh,
		})
	}

	prof := OhlaoSharedProfile{
		Schema:          OhlaoProfileSchemaV1,
		ExportedAt:      time.Now().Format(time.RFC3339),
		AppVersion:      host.Version(),
		Name:            name,
		Description:     description,
		Theme:           sharedThemeSpec{ActivePack: activePack, IncludeElectron: incElec},
		DIY:             diyMap,
		TerminalUX:      tux,
		MCPDeclarations: collectAllSafeMCPDeclarations(),
		RulesManifest:   rulesManifest,
		ScenarioSlots: sharedScenarioSlotsSpec{
			ActiveMode:     mode,
			PlatformProtos: protos,
			PlatformModels: models,
			ClaudeSlots:    cSlots,
			KeySlots:       keySlots,
		},
	}

	rawJSON, err := fsutil.MarshalJSONPrettyNoEscape(prof)
	if err != nil {
		return OhlaoSharedProfile{}, nil, err
	}
	if err := VerifyZeroSecretsGate(rawJSON); err != nil {
		return OhlaoSharedProfile{}, nil, err
	}
	return prof, rawJSON, nil
}

// ---------- 3. 白名单远端拉取 / <scheme>://import-profile 解析（严格防 SSRF） ----------

func ValidateWhitelistedProfileURL(rawURL string) (*neturl.URL, error) {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return nil, fmt.Errorf("导入 URL 为空")
	}
	u, err := neturl.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("无效的 URL 格式")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("仅允许 https:// 加密链接（已拒绝 %s://）", u.Scheme)
	}
	if u.User != nil {
		return nil, fmt.Errorf("禁止包含认证信息的 URL")
	}
	targetHost := strings.ToLower(strings.TrimSpace(u.Hostname()))
	allowed := allowedProfileImportHosts[targetHost]
	if !allowed && host != nil {
		for _, fn := range []func() string{host.ActiveWorkshopOrigin, host.DefaultWorkshopOrigin} {
			if fn == nil {
				continue
			}
			if wu, werr := neturl.Parse(strings.TrimSpace(fn())); werr == nil && strings.EqualFold(wu.Hostname(), targetHost) {
				allowed = true
				break
			}
		}
	}
	if !allowed {
		return nil, fmt.Errorf("域名不在安全白名单内（仅允许当前工坊或受信任工坊域名）: %s", targetHost)
	}
	if port := u.Port(); port != "" && port != "443" {
		return nil, fmt.Errorf("禁止非标准端口访问: %s", port)
	}
	return u, nil
}

func fetchWhitelistedProfileBytes(rawURL string) ([]byte, error) {
	u, err := ValidateWhitelistedProfileURL(rawURL)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Timeout:   8 * time.Second,
		Transport: ProfileHTTPTransport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("重定向次数过多")
			}
			if _, rerr := ValidateWhitelistedProfileURL(req.URL.String()); rerr != nil {
				return fmt.Errorf("拦截跨站重定向: %w", rerr)
			}
			return nil
		},
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取工坊配置失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("远端返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxProfileRemoteFetchBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取远端配置失败: %w", err)
	}
	if len(data) > maxProfileRemoteFetchBytes {
		return nil, fmt.Errorf("远端配置文件体积超出 512KB 安全上限")
	}
	return data, nil
}

func DecodeBase64ProfileData(encoded string) ([]byte, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return nil, fmt.Errorf("data 载荷为空")
	}
	if len(encoded) > maxProfileImportDataChars {
		return nil, fmt.Errorf("data 载荷超出安全长度上限")
	}
	for _, enc := range []*base64.Encoding{
		base64.RawURLEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.StdEncoding,
	} {
		if decoded, err := enc.DecodeString(encoded); err == nil {
			if len(decoded) > maxProfileImportDecodedSize {
				return nil, fmt.Errorf("解码后配置超出 256KB 上限")
			}
			return decoded, nil
		}
	}
	return nil, fmt.Errorf("无法解码 base64url 配置载荷")
}

func ParseOhlaoProfileDocument(profileBytes []byte) (OhlaoSharedProfile, error) {
	if err := VerifyZeroSecretsGate(profileBytes); err != nil {
		return OhlaoSharedProfile{}, err
	}

	var prof OhlaoSharedProfile
	if err := json.Unmarshal(profileBytes, &prof); err != nil {
		return OhlaoSharedProfile{}, fmt.Errorf("解析配置快照 JSON 失败: %w", err)
	}

	// 兼容工坊门户 .ohlao-profile.json 结构（顶层 schema="ohlao-profile-v1" + 嵌套 profile:{packId, diy, mcpServers, ...}）
	var workshopCompat struct {
		Schema  string `json:"schema"`
		PackID  string `json:"packId"`
		Profile *struct {
			Schema     string         `json:"schema"`
			PackID     string         `json:"packId"`
			Name       string         `json:"name"`
			DIY        map[string]any `json:"diy"`
			MCPServers []struct {
				Name      string   `json:"name"`
				Transport string   `json:"transport"`
				Command   string   `json:"command"`
				Args      []string `json:"args"`
				EnvKeys   []string `json:"envKeys"`
			} `json:"mcpServers"`
		} `json:"profile"`
		Payload *struct {
			Profile *struct {
				PackID string         `json:"packId"`
				DIY    map[string]any `json:"diy"`
			} `json:"profile"`
		} `json:"payload"`
	}
	_ = json.Unmarshal(profileBytes, &workshopCompat)

	effectiveSchema := strings.TrimSpace(prof.Schema)
	if effectiveSchema == "" && workshopCompat.Profile != nil {
		effectiveSchema = strings.TrimSpace(workshopCompat.Profile.Schema)
	}
	if effectiveSchema != OhlaoProfileSchemaV1 {
		return OhlaoSharedProfile{}, fmt.Errorf("不支持的配置快照版本: %s（需要 %s）", effectiveSchema, OhlaoProfileSchemaV1)
	}
	prof.Schema = OhlaoProfileSchemaV1

	if len(prof.DIY) == 0 && workshopCompat.Profile != nil && len(workshopCompat.Profile.DIY) > 0 {
		prof.DIY = workshopCompat.Profile.DIY
	} else if len(prof.DIY) == 0 && workshopCompat.Payload != nil && workshopCompat.Payload.Profile != nil && len(workshopCompat.Payload.Profile.DIY) > 0 {
		prof.DIY = workshopCompat.Payload.Profile.DIY
	}
	prof.DIY = sanitizeSharedDIYMap(prof.DIY)

	if strings.TrimSpace(prof.Name) == "" && workshopCompat.Profile != nil {
		prof.Name = strings.TrimSpace(workshopCompat.Profile.Name)
	}
	if strings.TrimSpace(prof.Name) == "" {
		prof.Name = "工坊导入配置快照"
	}

	if strings.TrimSpace(prof.Theme.ActivePack) == "" {
		diyPack, _ := prof.DIY["packId"].(string)
		nestedPack := ""
		if workshopCompat.Profile != nil {
			nestedPack = workshopCompat.Profile.PackID
		}
		prof.Theme.ActivePack = textutil.FirstNonEmpty(workshopCompat.PackID, nestedPack, diyPack, "liquid")
	}

	// 若未显式携带 terminalUX，从 diy 自动回填音效 / 横幅 / 提示符 / 状态栏字段
	if prof.TerminalUX.SoundPack == "" {
		if sp, ok := prof.DIY["soundPack"].(string); ok {
			prof.TerminalUX.SoundPack = sp
		}
		if se, ok := prof.DIY["soundEnabled"].(bool); ok {
			prof.TerminalUX.SoundEnabled = se
		}
	}
	if prof.TerminalUX.CLIBannerStyle == "" {
		if bs, ok := prof.DIY["cliBannerStyle"].(string); ok {
			prof.TerminalUX.CLIBannerStyle = bs
		}
		if be, ok := prof.DIY["cliBannerEnabled"].(bool); ok {
			prof.TerminalUX.CLIBannerEnabled = be
		}
	}
	if prof.TerminalUX.PromptEngine == "" {
		if pe, ok := prof.DIY["promptEngine"].(string); ok {
			prof.TerminalUX.PromptEngine = pe
		}
	}
	if prof.TerminalUX.StatuslineStyle == "" {
		if ss, ok := prof.DIY["statuslineStyle"].(string); ok {
			prof.TerminalUX.StatuslineStyle = ss
		}
	}

	if len(prof.MCPDeclarations) == 0 && workshopCompat.Profile != nil && len(workshopCompat.Profile.MCPServers) > 0 {
		decls := make([]sharedMCPDecl, 0, len(workshopCompat.Profile.MCPServers))
		for _, s := range workshopCompat.Profile.MCPServers {
			if strings.TrimSpace(s.Name) == "" || looksLikeSecretString(s.Name) {
				continue
			}
			cArgs, _ := sanitizeMCPArgList(s.Args)
			decls = append(decls, sharedMCPDecl{
				Name:            strings.TrimSpace(s.Name),
				Transport:       textutil.FirstNonEmpty(s.Transport, "stdio"),
				Command:         anonymizePortablePath(s.Command),
				Args:            cArgs,
				RequiredEnvKeys: dedupSortedStrings(s.EnvKeys),
			})
		}
		if len(decls) > 0 {
			prof.MCPDeclarations = map[string][]sharedMCPDecl{"claude": decls}
		}
	}

	return prof, nil
}

func ResolveIncomingProfileBytes(rawBody []byte) (OhlaoSharedProfile, bool, error) {
	var wrapper struct {
		URI     string          `json:"uri"`
		URL     string          `json:"url"`
		Data    string          `json:"data"`
		DryRun  bool            `json:"dryRun"`
		Profile json.RawMessage `json:"profile"`
		Schema  string          `json:"schema"`
	}
	if err := json.Unmarshal(rawBody, &wrapper); err != nil {
		return OhlaoSharedProfile{}, false, fmt.Errorf("请求 JSON 格式无效: %w", err)
	}

	var profileBytes []byte
	var err error

	switch {
	case strings.TrimSpace(wrapper.URI) != "":
		uriStr := strings.TrimSpace(wrapper.URI)
		u, perr := neturl.Parse(uriStr)
		if perr != nil || !strings.EqualFold(u.Scheme, deepLinkScheme()) {
			return OhlaoSharedProfile{}, wrapper.DryRun, fmt.Errorf("仅支持 %s://import-profile 协议链接", deepLinkScheme())
		}
		targetAction := strings.ToLower(strings.Trim(u.Host+u.Path, "/"))
		if targetAction != "import-profile" {
			return OhlaoSharedProfile{}, wrapper.DryRun, fmt.Errorf("不支持的 %s:// 动作: %s", deepLinkScheme(), targetAction)
		}
		for name := range u.Query() {
			if name != "url" && name != "data" {
				return OhlaoSharedProfile{}, wrapper.DryRun, fmt.Errorf("不支持的深链参数: %s", name)
			}
		}
		q := u.Query()
		if dataParam := strings.TrimSpace(q.Get("data")); dataParam != "" {
			profileBytes, err = DecodeBase64ProfileData(dataParam)
		} else if urlParam := strings.TrimSpace(q.Get("url")); urlParam != "" {
			profileBytes, err = fetchWhitelistedProfileBytes(urlParam)
		} else {
			return OhlaoSharedProfile{}, wrapper.DryRun, fmt.Errorf("%s://import-profile 缺少 url 或 data 参数", deepLinkScheme())
		}
		if err != nil {
			return OhlaoSharedProfile{}, wrapper.DryRun, err
		}

	case strings.TrimSpace(wrapper.URL) != "":
		profileBytes, err = fetchWhitelistedProfileBytes(wrapper.URL)
		if err != nil {
			return OhlaoSharedProfile{}, wrapper.DryRun, err
		}

	case strings.TrimSpace(wrapper.Data) != "":
		profileBytes, err = DecodeBase64ProfileData(wrapper.Data)
		if err != nil {
			return OhlaoSharedProfile{}, wrapper.DryRun, err
		}

	case strings.TrimSpace(wrapper.Schema) == OhlaoProfileSchemaV1:
		// 直接上传完整 .ohlao-profile.json 文件正文（即便内部同时带嵌套 profile 对象也按整包解析）
		profileBytes = rawBody

	case len(wrapper.Profile) > 0 && string(wrapper.Profile) != "null":
		profileBytes = wrapper.Profile

	case wrapper.Schema != "":
		profileBytes = rawBody

	default:
		return OhlaoSharedProfile{}, wrapper.DryRun, fmt.Errorf("未提供可导入的 profile、uri 或 url")
	}

	prof, err := ParseOhlaoProfileDocument(profileBytes)
	if err != nil {
		return OhlaoSharedProfile{}, wrapper.DryRun, err
	}
	return prof, wrapper.DryRun, nil
}

// ---------- 4. 差异预览 (DryRun) · 自动备份应用 · 一键撤销 ----------

func ComputeProfileImportDiff(prof OhlaoSharedProfile) ([]profileImportDiffItem, []profileMCPChecklistItem) {
	var diffs []profileImportDiffItem

	curPack, _ := ReadCurrentSkinPersisted()
	nextPack := textutil.FirstNonEmpty(prof.Theme.ActivePack, "liquid")
	if _, ok := skins.FindCraftSkinPack(nextPack); !ok {
		nextPack = curPack
	}
	if curPack != nextPack {
		diffs = append(diffs, profileImportDiffItem{
			Section: "theme",
			Field:   "activePack",
			Before:  curPack,
			After:   nextPack,
			Desc:    fmt.Sprintf("全端主题包从 %s 切换为 %s", curPack, nextPack),
		})
	}

	curDIY := ReadCurrentDIYAsMap()
	checkDIYStr := func(key, label string) {
		after, has := prof.DIY[key].(string)
		if !has || strings.TrimSpace(after) == "" {
			return
		}
		before, _ := curDIY[key].(string)
		if before != after {
			diffs = append(diffs, profileImportDiffItem{
				Section: "diy",
				Field:   key,
				Before:  textutil.FirstNonEmpty(before, "默认"),
				After:   after,
				Desc:    fmt.Sprintf("%s 调整为 %s", label, after),
			})
		}
	}
	checkDIYStr("fontFamily", "编程字体")
	checkDIYStr("statuslineStyle", "状态栏风格")
	checkDIYStr("splashPreset", "启动动画预设")
	checkDIYStr("splashHero", "小队主视觉角色")
	checkDIYStr("soundPack", "交互音效包")
	checkDIYStr("cliBannerStyle", "终端欢迎横幅")
	checkDIYStr("promptEngine", "终端提示符引擎")

	hkCur := currentHotkeyStateSnapshot()
	if hkCur.Enabled != prof.TerminalUX.HotkeyEnabled {
		diffs = append(diffs, profileImportDiffItem{
			Section: "hotkey",
			Field:   "enabled",
			Before:  fmt.Sprintf("%v", hkCur.Enabled),
			After:   fmt.Sprintf("%v", prof.TerminalUX.HotkeyEnabled),
			Desc:    "系统全局热键 Ctrl+Shift+O 开关状态变更",
		})
	}

	if len(prof.ScenarioSlots.PlatformModels) > 0 {
		diffs = append(diffs, profileImportDiffItem{
			Section: "scenarioSlots",
			Field:   "platformModels",
			Before:  "当前模型偏好",
			After:   fmt.Sprintf("%d 项端默认模型映射", len(prof.ScenarioSlots.PlatformModels)),
			Desc:    "同步非敏感模型槽位偏好（不修改任何 API KEY 与网关节点）",
		})
	}

	// MCP 声明只做本机就绪度核对清单，绝不自动执行外部未知命令（防 RCE）
	localMatrix := ScanCockpitClientMatrix()
	localMCPByClient := map[string]map[string]bool{}
	for _, cm := range localMatrix {
		m := map[string]bool{}
		for _, srv := range cm.MCPServers {
			m[srv] = true
		}
		localMCPByClient[cm.ID] = m
	}
	var checklist []profileMCPChecklistItem
	clientKeys := make([]string, 0, len(prof.MCPDeclarations))
	for cid := range prof.MCPDeclarations {
		clientKeys = append(clientKeys, cid)
	}
	sort.Strings(clientKeys)
	for _, cid := range clientKeys {
		for _, decl := range prof.MCPDeclarations[cid] {
			installed := localMCPByClient[cid][decl.Name]
			checklist = append(checklist, profileMCPChecklistItem{
				Client:        cid,
				ServerName:    decl.Name,
				InstalledHere: installed,
				RequiredEnvs:  decl.RequiredEnvKeys,
			})
		}
	}

	if diffs == nil {
		diffs = []profileImportDiffItem{}
	}
	if checklist == nil {
		checklist = []profileMCPChecklistItem{}
	}
	return diffs, checklist
}

func ProfileUndoStashesDir() string {
	return filepath.Join(host.AppDataDir(), host.AppName(), "profile-undo-stashes")
}

func resolveProfileUndoFileSafe(token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 128 || token == "." || token == ".." || strings.ContainsAny(token, `/\:`) || strings.Contains(token, "..") {
		return "", fmt.Errorf("无效的配置导入撤销令牌")
	}
	root := filepath.Clean(ProfileUndoStashesDir())
	full := filepath.Join(root, token+".json")
	if filepath.Dir(full) != root {
		return "", fmt.Errorf("配置撤销路径越界")
	}
	return full, nil
}

func LoadAndPruneProfileUndoRecordsLocked(now time.Time) []ProfileImportUndoRecord {
	root := ProfileUndoStashesDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	nowMs := now.UnixMilli()
	var valid []ProfileImportUndoRecord
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		p := filepath.Join(root, ent.Name())
		raw, rerr := os.ReadFile(p)
		if rerr != nil {
			continue
		}
		var rec ProfileImportUndoRecord
		if json.Unmarshal(raw, &rec) != nil || rec.UndoToken == "" {
			_ = os.Remove(p)
			continue
		}
		if rec.ExpiresAtUnixMs > 0 && nowMs > rec.ExpiresAtUnixMs {
			_ = os.Remove(p)
			continue
		}
		valid = append(valid, rec)
	}
	sort.Slice(valid, func(i, j int) bool {
		if valid[i].CreatedAtUnixMs != valid[j].CreatedAtUnixMs {
			return valid[i].CreatedAtUnixMs > valid[j].CreatedAtUnixMs
		}
		return valid[i].UndoToken > valid[j].UndoToken
	})
	if len(valid) > maxProfileUndoStash {
		for _, old := range valid[maxProfileUndoStash:] {
			if oldPath, oerr := resolveProfileUndoFileSafe(old.UndoToken); oerr == nil {
				_ = os.Remove(oldPath)
			}
		}
		valid = valid[:maxProfileUndoStash]
	}
	return valid
}

func saveProfileUndoRecordLocked(rec ProfileImportUndoRecord, now time.Time) error {
	_ = LoadAndPruneProfileUndoRecordsLocked(now)
	dst, err := resolveProfileUndoFileSafe(rec.UndoToken)
	if err != nil {
		return err
	}
	b, err := fsutil.MarshalJSONPrettyNoEscape(rec)
	if err != nil {
		return err
	}
	if err := writeSecureSnapshotFile(dst, b); err != nil {
		return err
	}
	_ = LoadAndPruneProfileUndoRecordsLocked(now)
	return nil
}

func consumeProfileUndoRecordLocked(undoToken string, now time.Time) (ProfileImportUndoRecord, error) {
	records := LoadAndPruneProfileUndoRecordsLocked(now)
	undoToken = strings.TrimSpace(undoToken)
	if undoToken == "" {
		if len(records) == 0 {
			return ProfileImportUndoRecord{}, fmt.Errorf("配置导入撤销令牌不存在或已过期")
		}
		chosen := records[0]
		if p, err := resolveProfileUndoFileSafe(chosen.UndoToken); err == nil {
			_ = os.Remove(p)
		}
		return chosen, nil
	}
	p, err := resolveProfileUndoFileSafe(undoToken)
	if err != nil {
		return ProfileImportUndoRecord{}, err
	}
	for _, item := range records {
		if item.UndoToken == undoToken {
			_ = os.Remove(p)
			return item, nil
		}
	}
	return ProfileImportUndoRecord{}, fmt.Errorf("配置导入撤销令牌不存在或已过期")
}

func ApplySharedProfileNow(prof OhlaoSharedProfile) (applied []string, snapID string, undoToken string, err error) {
	// 1. 应用前先保存原文件快照并创建一份 CCS 时光机快照（0600 落盘持久化，跨进程 CLI ohlao profile undo 可直接恢复）
	skinDIYPath := skins.SkinDIYFilePath()
	prevDIYBytes, diyErr := os.ReadFile(skinDIYPath)
	skinStPath := skins.SkinStateFilePath()
	prevStBytes, stErr := os.ReadFile(skinStPath)
	hkPath := HotkeyPrefsFilePath()
	prevHkBytes, hkErr := os.ReadFile(hkPath)

	claudeReh, statuslineOn := memory.DetectClaudeHooksConfigured()
	notifyHookOn := memory.DetectClaudeNotifyHookConfigured()
	prevReh := memory.HooksRehydrateState{
		Claude: claudeReh,
		Codex:  memory.HasRehydrateMarkerBlock(memory.CodexAgentsRulesPath()),
		DSH:    memory.HasRehydrateMarkerBlock(memory.DSHPromptInjectPath()),
	}

	snapView, _, snapErr := CreateCockpitSnapshot("导入配置快照前备份: " + textutil.FirstNonEmpty(prof.Name, "profile"))
	if snapErr != nil {
		return nil, "", "", fmt.Errorf("创建导入前安全快照失败: %w", snapErr)
	}
	snapID = snapView.ID

	ProfileImportMu.Lock()
	now := time.Now()
	profileUndoSeq++
	undoToken = fmt.Sprintf("prof-undo-%d-%d", now.UnixMilli(), profileUndoSeq)
	rec := ProfileImportUndoRecord{
		UndoToken:          undoToken,
		SnapshotID:         snapID,
		PrevSkinDIYExisted: diyErr == nil,
		PrevSkinDIYBytes:   prevDIYBytes,
		PrevSkinStExisted:  stErr == nil,
		PrevSkinStBytes:    prevStBytes,
		PrevHotkeyExisted:  hkErr == nil,
		PrevHotkeyBytes:    prevHkBytes,
		PrevRehydrate:      prevReh,
		PrevStatuslineOn:   statuslineOn,
		PrevNotifyHookOn:   notifyHookOn,
		CreatedAtUnixMs:    now.UnixMilli(),
		ExpiresAtUnixMs:    now.Add(profileUndoTTL).UnixMilli(),
	}
	if serr := saveProfileUndoRecordLocked(rec, now); serr != nil {
		ProfileImportMu.Unlock()
		return nil, "", "", fmt.Errorf("保存撤销凭证失败: %w", serr)
	}
	ProfileImportStashes = nil
	ProfileImportMu.Unlock()

	// 2. 应用主题与深度 DIY（默认强制 includeElectron=false 零侵入）
	targetPack := textutil.FirstNonEmpty(prof.Theme.ActivePack, "liquid")
	if _, ok := skins.FindCraftSkinPack(targetPack); !ok {
		targetPack = "liquid"
	}
	diyPayload := sanitizeSharedDIYMap(prof.DIY)
	if prof.TerminalUX.SoundPack != "" && allowedSoundPacks[prof.TerminalUX.SoundPack] {
		diyPayload["soundPack"] = prof.TerminalUX.SoundPack
		diyPayload["soundEnabled"] = prof.TerminalUX.SoundEnabled
	}
	if len(prof.TerminalUX.SoundEvents) > 0 {
		diyPayload["soundEvents"] = prof.TerminalUX.SoundEvents
	}
	if prof.TerminalUX.CLIBannerStyle != "" && allowedBannerStyles[prof.TerminalUX.CLIBannerStyle] {
		diyPayload["cliBannerStyle"] = prof.TerminalUX.CLIBannerStyle
		diyPayload["cliBannerEnabled"] = prof.TerminalUX.CLIBannerEnabled
	}
	if prof.TerminalUX.PromptEngine != "" && allowedPromptEngs[prof.TerminalUX.PromptEngine] {
		diyPayload["promptEngine"] = prof.TerminalUX.PromptEngine
	}
	if prof.TerminalUX.StatuslineStyle != "" {
		diyPayload["statuslineStyle"] = prof.TerminalUX.StatuslineStyle
	}
	if len(prof.TerminalUX.StatuslineModules) > 0 {
		diyPayload["statuslineModules"] = prof.TerminalUX.StatuslineModules
	}

	applyReqBody, _ := json.Marshal(map[string]any{
		"packId":          targetPack,
		"diy":             diyPayload,
		"includeElectron": false,
		"applyNow":        true,
	})
	diyReq := httptest.NewRequest(http.MethodPost, "/api/skins/diy", bytes.NewReader(applyReqBody))
	diyRec := httptest.NewRecorder()
	skins.HandleSkinsDIYApply(diyRec, diyReq)

	// 兼容合并尚未进入旧结构体字段的新增 v2.3 扩展键到 skin-diy.json
	skins.SkinMu.Lock()
	if curDisk, rerr := os.ReadFile(skinDIYPath); rerr == nil {
		var diskMap map[string]any
		if json.Unmarshal(curDisk, &diskMap) == nil && diskMap != nil {
			changedExtra := false
			for _, extKey := range []string{"soundPack", "soundEnabled", "soundEvents", "cliBannerStyle", "promptEngine", "splashHero", "splashRoster"} {
				if val, has := diyPayload[extKey]; has {
					diskMap[extKey] = val
					changedExtra = true
				}
			}
			if changedExtra {
				if mb, merr := fsutil.MarshalJSONPrettyNoEscape(diskMap); merr == nil {
					_ = fsutil.AtomicWriteFile(skinDIYPath, mb, 0o600)
				}
			}
		}
	}
	skins.SkinMu.Unlock()
	applied = append(applied, "theme+diy")

	// 3. 应用非敏感模型与协议槽位偏好（绝不触碰 Endpoint 与 Keys）
	if len(prof.ScenarioSlots.PlatformProtos) > 0 || len(prof.ScenarioSlots.PlatformModels) > 0 || len(prof.ScenarioSlots.ClaudeSlots) > 0 {
		host.UpdateSettings(func(c *coresettings.Settings) {
			if c.PlatformProtos == nil {
				c.PlatformProtos = map[string]string{}
			}
			for k, v := range prof.ScenarioSlots.PlatformProtos {
				if _, ok := platforms.FindPlatformMeta(k); ok {
					c.PlatformProtos[k] = platforms.NormalizePlatformProto(v)
				}
			}
			if c.PlatformModels == nil {
				c.PlatformModels = map[string]string{}
			}
			for k, v := range prof.ScenarioSlots.PlatformModels {
				v = strings.TrimSpace(v)
				if _, ok := platforms.FindPlatformMeta(k); ok && SafeModelIdentRe.MatchString(v) && !looksLikeSecretString(v) {
					c.PlatformModels[k] = v
				}
			}
			if c.ClaudeSlots == nil {
				c.ClaudeSlots = map[string]string{}
			}
			for _, slotName := range []string{"opus", "sonnet", "haiku", "smallFast"} {
				if v, has := prof.ScenarioSlots.ClaudeSlots[slotName]; has {
					v = strings.TrimSpace(v)
					if SafeModelIdentRe.MatchString(v) && !looksLikeSecretString(v) {
						c.ClaudeSlots[slotName] = v
					}
				}
			}
		})
		host.SaveSettings()
		applied = append(applied, "scenarioSlots")
	}

	// 4. 应用本机安全 StatusLine / Rehydrate 开关（仅绑定本机自有运行时脚本）
	if prof.TerminalUX.StatuslineEnabled && cockpitClientInstalled("claude") {
		_ = memory.ApplyClaudeStatusline(true)
		applied = append(applied, "statusline")
	}
	if len(prof.TerminalUX.RehydrateTargets) > 0 {
		if scriptPath, serr := memory.EnsureRehydrateRuntimeScript(); serr == nil && scriptPath != "" {
			for _, tgt := range prof.TerminalUX.RehydrateTargets {
				switch strings.ToLower(strings.TrimSpace(tgt)) {
				case "claude":
					if cockpitClientInstalled("claude") {
						_ = memory.ApplyClaudeRehydrateHook(true, scriptPath)
					}
				case "codex":
					if cockpitClientInstalled("codex") {
						_ = memory.ApplyCodexRehydrate(true, scriptPath)
					}
				}
			}
			applied = append(applied, "rehydrate")
		}
	}

	// 5. 同步全局热键开关
	HotkeyPrefMu.Lock()
	_ = saveHotkeyPrefsLocked(hotkeyPrefs{Enabled: prof.TerminalUX.HotkeyEnabled, Combo: defaultHotkeyCombo})
	_, _, note := HotkeyApplyBackend(prof.TerminalUX.HotkeyEnabled)
	HotkeyLastNote = note
	HotkeyPrefMu.Unlock()
	applied = append(applied, "hotkey")

	return applied, snapID, undoToken, nil
}

func UndoProfileImport(undoToken string) (string, error) {
	ProfileImportMu.Lock()
	rec, err := consumeProfileUndoRecordLocked(undoToken, time.Now())
	ProfileImportMu.Unlock()
	if err != nil {
		return "", err
	}

	// 1. 先清除本次导入可能注入的 PowerShell / Starship / Oh-My-Posh 提示符块
	_, _ = skins.RestoreSkinPromptEngines()
	if !rec.PrevSkinStExisted {
		_ = skins.ExecuteSkinsRestore(nil)
	}

	// 2. 回滚 CCS 时光机快照恢复 8 端配置与 settings.json
	if rec.SnapshotID != "" {
		_, _, _, _ = restoreCockpitSnapshot(rec.SnapshotID)
	}

	// 3. 精确恢复 skin-diy.json 与 skin-state.json，并按导入前原提示符/皮肤状态同步还原
	skins.SkinMu.Lock()
	if rec.PrevSkinDIYExisted {
		_ = fsutil.AtomicWriteFile(skins.SkinDIYFilePath(), rec.PrevSkinDIYBytes, 0o600)
	} else {
		_ = os.Remove(skins.SkinDIYFilePath())
	}
	if rec.PrevSkinStExisted {
		_ = fsutil.AtomicWriteFile(skins.SkinStateFilePath(), rec.PrevSkinStBytes, 0o600)
	} else {
		_ = os.Remove(skins.SkinStateFilePath())
	}
	prevDIY := skins.LoadSkinDIYConfig()
	var prevSt skins.SkinPersistedState
	if rec.PrevSkinStExisted {
		_ = json.Unmarshal(rec.PrevSkinStBytes, &prevSt)
	}
	skins.SkinMu.Unlock()

	if prevDIY.PromptEngine != "" && prevDIY.PromptEngine != "off" {
		if basePack, ok := skins.FindCraftSkinPack(textutil.FirstNonEmpty(prevSt.ActivePack, prevDIY.PackID, "liquid")); ok {
			_, _ = skins.SyncSkinPromptEngine(basePack, prevDIY)
		}
	}

	// 4. 恢复热键偏好与全部钩子状态
	HotkeyPrefMu.Lock()
	if rec.PrevHotkeyExisted {
		_ = fsutil.AtomicWriteFile(HotkeyPrefsFilePath(), rec.PrevHotkeyBytes, 0o600)
	} else {
		_ = os.Remove(HotkeyPrefsFilePath())
	}
	prefs := loadHotkeyPrefsLocked()
	_, _, note := HotkeyApplyBackend(prefs.Enabled)
	HotkeyLastNote = note
	HotkeyPrefMu.Unlock()

	scriptPath, _ := memory.EnsureRehydrateRuntimeScript()
	if cockpitClientInstalled("claude") {
		_ = memory.ApplyClaudeStatusline(rec.PrevStatuslineOn)
		_ = memory.ApplyClaudeNotifyHook(rec.PrevNotifyHookOn)
		_ = memory.ApplyClaudeRehydrateHook(rec.PrevRehydrate.Claude, scriptPath)
	}
	if cockpitClientInstalled("codex") {
		_ = memory.ApplyCodexRehydrate(rec.PrevRehydrate.Codex, scriptPath)
	}

	return rec.SnapshotID, nil
}

// ---------- 5. HTTP 接口导出 ----------

func HandleProfileExport(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	desc := strings.TrimSpace(r.URL.Query().Get("desc"))
	if r.Body != nil && r.Method == http.MethodPost {
		var body struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&body)
		name = textutil.FirstNonEmpty(body.Name, name)
		desc = textutil.FirstNonEmpty(body.Description, desc)
	}

	prof, rawJSON, err := BuildExportProfileBundle(name, desc)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}

	shareURI := ""
	compactJSON, cerr := json.Marshal(prof)
	if cerr == nil && len(compactJSON) <= 32768 {
		shareURI = deepLinkScheme() + "://import-profile?data=" + base64.RawURLEncoding.EncodeToString(compactJSON)
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"schema":   OhlaoProfileSchemaV1,
		"profile":  prof,
		"json":     string(rawJSON),
		"shareUri": shareURI,
	})
}

func HandleProfileImport(w http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxProfileRemoteFetchBytes+65536))
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "读取请求失败"})
		return
	}

	// 支持直接传 {"undoToken": "..."} 执行一键撤销
	var undoCheck struct {
		UndoToken string          `json:"undoToken"`
		Action    string          `json:"action"`
		URI       string          `json:"uri"`
		URL       string          `json:"url"`
		Profile   json.RawMessage `json:"profile"`
		Schema    string          `json:"schema"`
	}
	if json.Unmarshal(rawBody, &undoCheck) == nil && strings.TrimSpace(undoCheck.UndoToken) != "" &&
		(strings.EqualFold(undoCheck.Action, "undo") || (undoCheck.URI == "" && undoCheck.URL == "" && len(undoCheck.Profile) == 0 && undoCheck.Schema == "")) {
		snapID, uerr := UndoProfileImport(undoCheck.UndoToken)
		if uerr != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": uerr.Error()})
			return
		}
		host.EmitLog("已撤销配置快照导入并恢复原环境", "ok")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":         true,
			"undone":     true,
			"undoToken":  undoCheck.UndoToken,
			"snapshotId": snapID,
		})
		return
	}

	prof, dryRun, perr := ResolveIncomingProfileBytes(rawBody)
	if r.URL.Query().Get("dryRun") == "1" || strings.EqualFold(r.URL.Query().Get("dryRun"), "true") {
		dryRun = true
	}
	if perr != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": perr.Error()})
		return
	}

	diffs, mcpChecklist := ComputeProfileImportDiff(prof)
	if dryRun {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"dryRun":       true,
			"schema":       prof.Schema,
			"profileName":  prof.Name,
			"diff":         diffs,
			"changeCount":  len(diffs),
			"mcpChecklist": mcpChecklist,
		})
		return
	}

	applied, snapID, undoToken, aerr := ApplySharedProfileNow(prof)
	if aerr != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": aerr.Error()})
		return
	}
	host.EmitLog(fmt.Sprintf("已导入配置包「%s」（已自动生成配置备份快照 %s）", prof.Name, snapID), "ok")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"dryRun":       false,
		"schema":       prof.Schema,
		"profileName":  prof.Name,
		"applied":      applied,
		"diff":         diffs,
		"changeCount":  len(diffs),
		"mcpChecklist": mcpChecklist,
		"snapshotId":   snapID,
		"undoToken":    undoToken,
		"undoTtlMs":    profileUndoTTL.Milliseconds(),
	})
}

func HandleProfileImportUndo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UndoToken string `json:"undoToken"`
		UndoID    string `json:"undoId"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&body)
	}
	tok := textutil.FirstNonEmpty(body.UndoToken, body.UndoID)
	snapID, err := UndoProfileImport(tok)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	host.EmitLog("已撤销配置包导入并恢复原工作台状态", "ok")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"undone":     true,
		"undoToken":  tok,
		"snapshotId": snapID,
	})
}
