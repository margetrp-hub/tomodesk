package memory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	iofs "io/fs"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/billing"
	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/addons"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

const (
	embeddedRehydrateScriptPath = "assets/theme/plugins/craft-token-analytics/sidecars/token_analytics/rehydrate_hook.mjs"
	RehydrateMarkerStart        = "<!-- OHLAO-REHYDRATE-START -->"
	RehydrateMarkerEnd          = "<!-- OHLAO-REHYDRATE-END -->"
	statuslineCacheTTL          = 30 * time.Second
	statuslineFetchTimeout      = 2 * time.Second

	rehydrateFeatureDesc = "当会话触发上下文压缩 CHECKPOINT / compact 后，自动在下一次调用前从本地原始日志提取并注入用户指令时间线、已编辑文件与 git 状态，防止 AI 失忆重做白烧额度"
)

var (
	reSkSecretPattern     = regexp.MustCompile(`(?i)\b(?:sk|rk|pk|pak|uak|ak)[-_][A-Za-z0-9._•*-]{2,}`)
	reBareJWTPattern      = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{6,}\.[A-Za-z0-9_-]{6,}(?:\.[A-Za-z0-9._-]{4,})?\b`)
	reCommonTokenPattern  = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_]{10,}|github_pat_[A-Za-z0-9_]{12,}|glpat-[A-Za-z0-9_-]{12,}|npm_[A-Za-z0-9]{12,}|AIza[0-9A-Za-z_-]{16,}|AKIA[0-9A-Z]{12,}|xox[baprs]-[A-Za-z0-9-]{10,})\b`)
	reBearerSecretPattern = regexp.MustCompile(`(?i)\b(Bearer\s+)[A-Za-z0-9._~+/=-]{6,}`)
	reURLBasicAuthPattern = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://[^/\s"@:]*:)[^/\s"@]+(@)`)
	reEnvSecretAssign     = regexp.MustCompile(`(?i)(["']?[A-Za-z0-9_-]*(?:API[-_]?KEY|AUTH[-_]?TOKEN|ACCESS[-_]?TOKEN|SECRET|PASSWORD|PASSWD|PRIVATE[-_]?KEY|COOKIE)[A-Za-z0-9_-]*["']?\s*[:=]\s*["']?)([^\s"',;}\]]+)`)

	// statuslineBillingFetcher 允许单测注入或验证超时行为，生产默认调用 fetchKeyBilling。
	StatuslineBillingFetcher = billing.FetchKeyBilling
	// statuslineExeResolver 允许单测验证同目录 ohlao.exe 优先解析逻辑。
	StatuslineExeResolver = os.Executable
)

type HooksRehydrateState struct {
	Antigravity     bool   `json:"antigravity"`
	Claude          bool   `json:"claude"`
	Codex           bool   `json:"codex"`
	Gemini          bool   `json:"gemini"`
	OpenCode        bool   `json:"opencode"`
	Cursor          bool   `json:"cursor"`
	DSH             bool   `json:"dsh,omitempty"`
	Enabled         bool   `json:"enabled"`
	AllEnabled      bool   `json:"allEnabled"`
	NodeReady       bool   `json:"nodeReady"`
	ScriptPath      string `json:"scriptPath"`
	AntigravityPath string `json:"antigravityPath,omitempty"`
	ClaudePath      string `json:"claudePath,omitempty"`
	CodexPath       string `json:"codexPath,omitempty"`
	GeminiPath      string `json:"geminiPath,omitempty"`
	OpenCodePath    string `json:"opencodePath,omitempty"`
	CursorPath      string `json:"cursorPath,omitempty"`
	Desc            string `json:"desc"`
}

type hooksStatuslineState struct {
	Claude      bool     `json:"claude"`
	Enabled     bool     `json:"enabled"`
	Command     string   `json:"command"`
	Style       string   `json:"style"`
	Theme       string   `json:"theme"`
	Modules     []string `json:"modules"`
	Preview     string   `json:"preview"`
	ANSIPreview string   `json:"ansiPreview"`
}

type hooksNotifyState struct {
	Claude  bool   `json:"claude"`
	Enabled bool   `json:"enabled"`
	Command string `json:"command"`
}

type HooksStateResponse struct {
	OK         bool                 `json:"ok"`
	Rehydrate  HooksRehydrateState  `json:"rehydrate"`
	Statusline hooksStatuslineState `json:"statusline"`
	Notify     hooksNotifyState     `json:"notify"`
}

type StatuslineCacheData struct {
	UpdatedAtUnixMs int64           `json:"updatedAtUnixMs"`
	Endpoint        string          `json:"endpoint"`
	KeyID           string          `json:"keyId"`
	KeyLabel        string          `json:"keyLabel"`
	KeyMask         string          `json:"keyMask"`
	Billing         billing.Summary `json:"billing"`
}

type ClaudeStatuslineStdin struct {
	Cwd       string `json:"cwd"`
	Workspace struct {
		CurrentDir string `json:"current_dir"`
		ProjectDir string `json:"project_dir"`
	} `json:"workspace"`
	Model struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"model"`
	ContextWindow struct {
		UsedPercentage *float64 `json:"used_percentage"`
	} `json:"context_window"`
	Cost struct {
		TotalCostUSD *float64 `json:"total_cost_usd"`
	} `json:"cost"`
}

type StatuslineDIYPrefs struct {
	Configured     bool
	Style          string
	Theme          string
	Modules        []string
	HasCustomMods  bool
	AccentOverride string
}

var defaultStatuslineModules = []string{
	"brand", "group", "cache", "balance", "model", "ctxbar", "git", "cost",
}

// ---------- 1. 运行时脚本释放与路径辅助 ----------

func RehydrateRuntimeDir() string {
	return filepath.Join(sysutil.AppDataDir(), host.AppName(), "runtime")
}

func rehydrateRuntimeScriptPath() string {
	return filepath.Join(RehydrateRuntimeDir(), "rehydrate_hook.mjs")
}

func StatuslineCacheFilePath() string {
	return filepath.Join(RehydrateRuntimeDir(), "statusline-cache.json")
}

func StatuslineSkinDIYFilePath() string {
	return filepath.Join(sysutil.AppDataDir(), host.AppName(), "skin-diy.json")
}

func claudeThirdPartyStatuslineBackupPath() string {
	return filepath.Join(RehydrateRuntimeDir(), "claude-statusline-prev.json")
}

func DSHPromptInjectPath() string {
	return filepath.Join(clientpaths.DSHHomeDir(), "prompt-inject.md")
}

func CodexAgentsRulesPath() string {
	return filepath.Join(clientpaths.CodexHomeDir(), "AGENTS.md")
}

func CodexRehydrateHelperScriptPath() string {
	return filepath.Join(clientpaths.CodexHomeDir(), "hooks", "ohlao-rehydrate.mjs")
}

func EnsureRehydrateRuntimeScript() (string, error) {
	raw, err := iofs.ReadFile(host.ThemeFS(), embeddedRehydrateScriptPath)
	if err != nil || len(raw) == 0 {
		return "", fmt.Errorf("内置记忆回灌脚本缺失: %w", err)
	}
	rtDir := RehydrateRuntimeDir()
	if err := os.MkdirAll(rtDir, 0o755); err != nil {
		return "", err
	}
	dst := rehydrateRuntimeScriptPath()
	wantSum := sha256.Sum256(raw)
	wantHex := hex.EncodeToString(wantSum[:])
	if cur, err := os.ReadFile(dst); err == nil {
		curSum := sha256.Sum256(cur)
		if hex.EncodeToString(curSum[:]) == wantHex {
			return dst, nil
		}
	}
	if err := fsutil.AtomicWriteFile(dst, raw, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}

func ResolveOhlaoCLIExePath() string {
	exeRes := StatuslineExeResolver
	if deps.ExeResolver != nil {
		exeRes = deps.ExeResolver
	}
	curExe, err := exeRes()
	curExe = strings.TrimSpace(curExe)
	curDir := ""
	if err == nil && curExe != "" {
		curDir = filepath.Dir(curExe)
	}
	if curDir == "" {
		curDir = host.ExeDir()
	}

	cliBase := "tomo"
	if host != nil && host.CLIBinaryName != nil && strings.TrimSpace(host.CLIBinaryName()) != "" {
		cliBase = strings.TrimSpace(host.CLIBinaryName())
	}
	appDir := "TomoDesk"
	if host != nil && host.AppName != nil && strings.TrimSpace(host.AppName()) != "" {
		appDir = strings.TrimSpace(host.AppName())
	}

	if runtime.GOOS == "windows" {
		names := []string{cliBase + ".exe"}
		if !strings.EqualFold(cliBase, "ohlao") {
			names = append(names, "ohlao.exe")
		}
		// 1. 优先选用同目录下的控制台版 CLI（避免 -H=windowsgui 子系统差异）
		if curDir != "" {
			for _, name := range names {
				sib := filepath.Join(curDir, name)
				if fsutil.Exists(sib) {
					return sib
				}
			}
		}
		// 2. 当前程序本身已是 CLI 二进制
		if curExe != "" && fsutil.Exists(curExe) {
			for _, name := range names {
				if strings.EqualFold(filepath.Base(curExe), name) {
					return curExe
				}
			}
		}
		// 3. 标准安装目录 %LOCALAPPDATA%\<AppName>\bin\<cli>.exe 或 PATH
		if lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); lad != "" {
			for _, dirName := range []string{appDir, "OHLAO"} {
				for _, name := range names {
					inst := filepath.Join(lad, dirName, "bin", name)
					if fsutil.Exists(inst) {
						return inst
					}
				}
			}
		}
		for _, name := range names {
			if lp, lerr := exec.LookPath(name); lerr == nil && strings.TrimSpace(lp) != "" && fsutil.Exists(lp) {
				return lp
			}
		}
		if curExe != "" {
			return curExe
		}
		return cliBase + ".exe"
	}

	if curDir != "" {
		for _, name := range []string{cliBase, "ohlao"} {
			sib := filepath.Join(curDir, name)
			if fsutil.Exists(sib) {
				return sib
			}
		}
	}
	if curExe != "" {
		return curExe
	}
	return cliBase
}

func quotePOSIXArg(s string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`").Replace(s)
	return `"` + escaped + `"`
}

// buildPortableShellCommandForOS 构造在目标平台全部主流 Shell（Windows: cmd /c、cmd /d /s /c、PowerShell -Command、Git Bash -c；Unix: sh/bash/zsh）下均可直接无损执行的单行命令。
func BuildPortableShellCommandForOS(goos, exeOrBin string, pathArgs []string, rawFlags ...string) string {
	bin := strings.TrimSpace(exeOrBin)
	if bin == "" {
		bin = "node"
	}
	if goos == "windows" {
		psSingleQuote := func(v string) string {
			s := strings.ReplaceAll(v, `\`, `/`)
			return `'` + strings.ReplaceAll(s, `'`, `''`) + `'`
		}
		binExpr := bin
		if filepath.IsAbs(bin) || strings.ContainsAny(bin, `\/ `+"\t") {
			binExpr = psSingleQuote(bin)
		}
		innerParts := make([]string, 0, 2+len(pathArgs)+len(rawFlags))
		innerParts = append(innerParts, "&", binExpr)
		for _, pa := range pathArgs {
			innerParts = append(innerParts, psSingleQuote(pa))
		}
		for _, rf := range rawFlags {
			if t := strings.TrimSpace(rf); t != "" {
				innerParts = append(innerParts, t)
			}
		}
		return fmt.Sprintf(`powershell.exe -NoProfile -NonInteractive -Command "%s"`, strings.Join(innerParts, " "))
	}

	parts := make([]string, 0, 1+len(pathArgs)+len(rawFlags))
	if filepath.IsAbs(bin) || strings.ContainsAny(bin, " \t\"'$`\\") {
		parts = append(parts, quotePOSIXArg(bin))
	} else {
		parts = append(parts, bin)
	}
	for _, pa := range pathArgs {
		parts = append(parts, quotePOSIXArg(pa))
	}
	for _, rf := range rawFlags {
		if t := strings.TrimSpace(rf); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

func BuildClaudeStatuslineCommand() string {
	return BuildPortableShellCommandForOS(runtime.GOOS, ResolveOhlaoCLIExePath(), nil, "statusline")
}

func buildClaudeNotifyCommand() string {
	return BuildPortableShellCommandForOS(runtime.GOOS, ResolveOhlaoCLIExePath(), nil, "notify", "task_done")
}

func IsOhlaoNotifyCommand(cmd string) bool {
	lc := strings.ToLower(strings.TrimSpace(cmd))
	if !strings.Contains(lc, "notify") {
		return false
	}
	return strings.Contains(lc, "ohlao") || strings.Contains(lc, "aghub") || strings.Contains(lc, "task_done")
}

func BuildClaudeRehydrateCommand(nodeBin, scriptPath string) string {
	return BuildPortableShellCommandForOS(runtime.GOOS, nodeBin, []string{scriptPath}, "--ohlao-rehydrate")
}

// ---------- 2. Claude / Codex / DSH 状态探测与无损注入 ----------

func IsOhlaoRehydrateCommand(cmd string) bool {
	lc := strings.ToLower(strings.TrimSpace(cmd))
	return strings.Contains(lc, "ohlao-rehydrate") || strings.Contains(lc, "rehydrate_hook.mjs")
}

func IsOhlaoStatusLineValue(v any) bool {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return false
	}
	cmd, _ := m["command"].(string)
	lc := strings.ToLower(strings.TrimSpace(cmd))
	if !strings.Contains(lc, "statusline") {
		return false
	}
	if strings.Contains(lc, "ohlao") || strings.Contains(lc, "aghub") {
		return true
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		base := strings.ToLower(filepath.Base(exe))
		if base != "" && strings.Contains(lc, base) {
			return true
		}
	}
	return false
}

func DetectClaudeHooksConfigured() (rehydrateOn bool, statuslineOn bool) {
	m, err := fsutil.ReadJSONMap(clientpaths.ClaudeSettingsPath())
	if err != nil || len(m) == 0 {
		return false, false
	}
	statuslineOn = IsOhlaoStatusLineValue(m["statusLine"])

	hooksMap, ok := m["hooks"].(map[string]any)
	if !ok || hooksMap == nil {
		return false, statuslineOn
	}
	if sessArr, ok := hooksMap["SessionStart"].([]any); ok {
		for _, entry := range sessArr {
			em, ok := entry.(map[string]any)
			if !ok || em == nil {
				continue
			}
			if cmd, ok := em["command"].(string); ok && IsOhlaoRehydrateCommand(cmd) {
				return true, statuslineOn
			}
			if inner, ok := em["hooks"].([]any); ok {
				for _, h := range inner {
					if hm, ok2 := h.(map[string]any); ok2 && hm != nil {
						if cmd, _ := hm["command"].(string); IsOhlaoRehydrateCommand(cmd) {
							return true, statuslineOn
						}
					}
				}
			}
		}
	}
	return false, statuslineOn
}

func DetectClaudeNotifyHookConfigured() bool {
	m, err := fsutil.ReadJSONMap(clientpaths.ClaudeSettingsPath())
	if err != nil || len(m) == 0 {
		return false
	}
	hooksMap, ok := m["hooks"].(map[string]any)
	if !ok || hooksMap == nil {
		return false
	}
	stopArr, ok := hooksMap["Stop"].([]any)
	if !ok {
		return false
	}
	for _, entry := range stopArr {
		em, ok := entry.(map[string]any)
		if !ok || em == nil {
			continue
		}
		if cmd, ok := em["command"].(string); ok && IsOhlaoNotifyCommand(cmd) {
			return true
		}
		if inner, ok := em["hooks"].([]any); ok {
			for _, h := range inner {
				if hm, ok2 := h.(map[string]any); ok2 && hm != nil {
					if cmd, _ := hm["command"].(string); IsOhlaoNotifyCommand(cmd) {
						return true
					}
				}
			}
		}
	}
	return false
}

func HasRehydrateMarkerBlock(filePath string) bool {
	raw := fsutil.ReadFileString(filePath)
	if raw == "" {
		return false
	}
	sIdx := strings.Index(raw, RehydrateMarkerStart)
	if sIdx < 0 {
		return false
	}
	eIdx := strings.Index(raw[sIdx:], RehydrateMarkerEnd)
	return eIdx > 0
}

func ApplyClaudeRehydrateHook(enable bool, scriptPath string) error {
	p := clientpaths.ClaudeSettingsPath()
	if !enable && !fsutil.Exists(p) {
		return nil
	}
	m, err := fsutil.ReadJSONMap(p)
	if err != nil {
		return err
	}

	var hooksMap map[string]any
	if hm, ok := m["hooks"].(map[string]any); ok && hm != nil {
		hooksMap = hm
	} else if enable {
		hooksMap = map[string]any{}
		m["hooks"] = hooksMap
	}

	if hooksMap != nil {
		if rawArr, ok := hooksMap["SessionStart"].([]any); ok {
			cleaned := make([]any, 0, len(rawArr))
			for _, item := range rawArr {
				em, ok := item.(map[string]any)
				if !ok || em == nil {
					cleaned = append(cleaned, item)
					continue
				}
				if cmd, hasDirectCmd := em["command"].(string); hasDirectCmd && IsOhlaoRehydrateCommand(cmd) {
					continue
				}
				if innerHooks, hasInner := em["hooks"].([]any); hasInner {
					keptInner := make([]any, 0, len(innerHooks))
					for _, h := range innerHooks {
						hm, ok2 := h.(map[string]any)
						if ok2 && hm != nil {
							if cmd, _ := hm["command"].(string); IsOhlaoRehydrateCommand(cmd) {
								continue
							}
						}
						keptInner = append(keptInner, h)
					}
					if len(keptInner) == 0 {
						continue
					}
					emCopy := make(map[string]any, len(em))
					for k, v := range em {
						emCopy[k] = v
					}
					emCopy["hooks"] = keptInner
					cleaned = append(cleaned, emCopy)
					continue
				}
				cleaned = append(cleaned, item)
			}
			if len(cleaned) > 0 {
				hooksMap["SessionStart"] = cleaned
			} else {
				delete(hooksMap, "SessionStart")
			}
		}

		if enable {
			cmdStr := BuildClaudeRehydrateCommand(host.FindNode(), scriptPath)
			ohlaoGroup := map[string]any{
				"matcher": "compact",
				"hooks": []any{
					map[string]any{
						"type":    "command",
						"command": cmdStr,
					},
				},
			}
			curArr, _ := hooksMap["SessionStart"].([]any)
			hooksMap["SessionStart"] = append(curArr, ohlaoGroup)
		}

		if len(hooksMap) == 0 {
			delete(m, "hooks")
		}
	}

	return fsutil.WriteJSONMap(p, m)
}

func ApplyClaudeNotifyHook(enable bool) error {
	p := clientpaths.ClaudeSettingsPath()
	if !enable && !fsutil.Exists(p) {
		return nil
	}
	m, err := fsutil.ReadJSONMap(p)
	if err != nil {
		return err
	}

	var hooksMap map[string]any
	if hm, ok := m["hooks"].(map[string]any); ok && hm != nil {
		hooksMap = hm
	} else if enable {
		hooksMap = map[string]any{}
		m["hooks"] = hooksMap
	}

	if hooksMap != nil {
		if rawArr, ok := hooksMap["Stop"].([]any); ok {
			cleaned := make([]any, 0, len(rawArr))
			for _, item := range rawArr {
				em, ok := item.(map[string]any)
				if !ok || em == nil {
					cleaned = append(cleaned, item)
					continue
				}
				if cmd, hasDirect := em["command"].(string); hasDirect && IsOhlaoNotifyCommand(cmd) {
					continue
				}
				if innerHooks, hasInner := em["hooks"].([]any); hasInner {
					keptInner := make([]any, 0, len(innerHooks))
					for _, h := range innerHooks {
						hm, ok2 := h.(map[string]any)
						if ok2 && hm != nil {
							if cmd, _ := hm["command"].(string); IsOhlaoNotifyCommand(cmd) {
								continue
							}
						}
						keptInner = append(keptInner, h)
					}
					if len(keptInner) == 0 {
						continue
					}
					emCopy := make(map[string]any, len(em))
					for k, v := range em {
						emCopy[k] = v
					}
					emCopy["hooks"] = keptInner
					cleaned = append(cleaned, emCopy)
					continue
				}
				cleaned = append(cleaned, item)
			}
			if len(cleaned) > 0 {
				hooksMap["Stop"] = cleaned
			} else {
				delete(hooksMap, "Stop")
			}
		}

		if enable {
			ohlaoStopGroup := map[string]any{
				"hooks": []any{
					map[string]any{
						"type":    "command",
						"command": buildClaudeNotifyCommand(),
					},
				},
			}
			curArr, _ := hooksMap["Stop"].([]any)
			hooksMap["Stop"] = append(curArr, ohlaoStopGroup)
		}

		if len(hooksMap) == 0 {
			delete(m, "hooks")
		}
	}

	return fsutil.WriteJSONMap(p, m)
}

func ApplyClaudeStatusline(enable bool) error {
	p := clientpaths.ClaudeSettingsPath()
	if !enable && !fsutil.Exists(p) {
		return nil
	}
	m, err := fsutil.ReadJSONMap(p)
	if err != nil {
		return err
	}

	bakPath := claudeThirdPartyStatuslineBackupPath()
	if enable {
		if existing, has := m["statusLine"]; has && existing != nil && !IsOhlaoStatusLineValue(existing) {
			if rawBak, merr := json.Marshal(existing); merr == nil {
				_ = fsutil.AtomicWriteFile(bakPath, rawBak, 0o600)
			}
		}
		m["statusLine"] = map[string]any{
			"type":    "command",
			"command": BuildClaudeStatuslineCommand(),
		}
	} else {
		if IsOhlaoStatusLineValue(m["statusLine"]) {
			restoredPrev := false
			if rawBak, rerr := os.ReadFile(bakPath); rerr == nil && len(bytes.TrimSpace(rawBak)) > 0 {
				var prev any
				if json.Unmarshal(rawBak, &prev) == nil && prev != nil {
					m["statusLine"] = prev
					restoredPrev = true
				}
				_ = os.Remove(bakPath)
			}
			if !restoredPrev {
				delete(m, "statusLine")
			}
		}
	}

	return fsutil.WriteJSONMap(p, m)
}

func mergeRehydrateMarkerContent(existing, block string, enable bool) (string, bool) {
	nl := "\n"
	if strings.Contains(existing, "\r\n") {
		nl = "\r\n"
		block = strings.ReplaceAll(strings.ReplaceAll(block, "\r\n", "\n"), "\n", "\r\n")
	}

	sIdx := strings.Index(existing, RehydrateMarkerStart)
	eIdx := -1
	if sIdx >= 0 {
		if rel := strings.Index(existing[sIdx:], RehydrateMarkerEnd); rel >= 0 {
			eIdx = sIdx + rel + len(RehydrateMarkerEnd)
		}
	}

	if !enable {
		if sIdx < 0 || eIdx < 0 {
			return existing, false
		}
		before := existing[:sIdx]
		after := existing[eIdx:]
		if strings.TrimSpace(after) == "" {
			hadTrailingNL := strings.HasSuffix(after, "\n")
			before = strings.TrimRight(before, " \t\r\n")
			if before == "" {
				return "", true
			}
			if hadTrailingNL {
				return before + nl, true
			}
			return before, true
		}
		if strings.TrimSpace(before) == "" {
			return strings.TrimLeft(after, "\r\n"), true
		}
		before = strings.TrimRight(before, " \t")
		after = strings.TrimLeft(after, "\r\n")
		return before + nl + after, true
	}

	// enable == true
	if sIdx >= 0 && eIdx >= 0 {
		updated := existing[:sIdx] + block + existing[eIdx:]
		return updated, updated != existing
	}

	trimmedRight := strings.TrimRight(existing, " \t\r\n")
	if trimmedRight == "" {
		return block + nl, true
	}
	return trimmedRight + nl + nl + block + nl, true
}

func buildDSHRehydrateBlock(scriptPath string) string {
	cmdLine := BuildPortableShellCommandForOS(runtime.GOOS, host.FindNode(), []string{scriptPath}, "--client", "dsh", "--plain", "--cwd", ".")
	return strings.Join([]string{
		RehydrateMarkerStart,
		"## [OHLAO 压缩后记忆回灌守则 (Post-Compaction Rehydrate)]",
		"当会话发生上下文压缩（`CHECKPOINT` / `compact` / 历史折叠摘要）后：",
		"1. 严禁凭印象重写已完成的文件修改、重复执行已通过的步骤或违背用户约束；",
		"2. 优先读取工作区 `.ohlao-rehydrate-summary.md`（若存在），或执行本机只读回灌脚本提取压缩前真实锚点：",
		fmt.Sprintf("   `%s`", cmdLine),
		"3. 对齐 `[1] 用户真实指令时间线`、`[2] 本会话已编辑文件与 git status`、`[3] 最近关键命令与待办锚点` 后继续执行。",
		RehydrateMarkerEnd,
	}, "\n")
}

func buildCodexRehydrateBlock(helperScriptPath string) string {
	cmdLine := BuildPortableShellCommandForOS(runtime.GOOS, host.FindNode(), []string{helperScriptPath}, "--cwd", ".")
	return strings.Join([]string{
		RehydrateMarkerStart,
		"## OHLAO 压缩后记忆回灌守则 (Rehydrate Guard)",
		"当当前会话发生上下文压缩（`compacted` / `context_compacted` / `CHECKPOINT`）后：",
		"1. 严禁失忆重做已落盘的文件修改或丢弃用户最新约束；",
		"2. 若工作目录存在 `.ohlao-rehydrate-summary.md` 请先读取，或运行本机零依赖只读回灌辅助钩子恢复压缩前上下文：",
		fmt.Sprintf("   `%s`", cmdLine),
		"3. 核对输出中的 `[1] 用户真实指令时间线`、`[2] 已编辑文件清单与 git status`、`[3] 最近关键命令与待办锚点` 后再继续推进。",
		RehydrateMarkerEnd,
	}, "\n")
}

func buildCodexHelperScriptContent(runtimeScriptPath string) string {
	scriptJSON, _ := json.Marshal(runtimeScriptPath)
	return fmt.Sprintf(`#!/usr/bin/env node
// %s
// OHLAO Codex Rehydrate Helper Hook — delegates to runtime rehydrate_hook.mjs
import fs from "node:fs";
import { pathToFileURL } from "node:url";

const runtimeScript = %s;
if (fs.existsSync(runtimeScript)) {
  try {
    const mod = await import(pathToFileURL(runtimeScript).href);
    const userArgs = process.argv.slice(2);
    const hasClient = userArgs.includes("--client") || userArgs.includes("-c");
    const finalArgs = hasClient ? userArgs : ["--client", "codex", "--plain", ...userArgs];
    const res = await mod.runRehydrate(finalArgs);
    if (res?.output) process.stdout.write(res.output + "\n");
  } catch {
    process.exitCode = 0;
  }
}
// %s
`, RehydrateMarkerStart, string(scriptJSON), RehydrateMarkerEnd)
}

func ApplyDSHRehydrate(enable bool, scriptPath string) error {
	p := DSHPromptInjectPath()
	existed := fsutil.Exists(p)
	if !enable && !existed {
		return nil
	}
	cur := fsutil.ReadFileString(p)
	updated, changed := mergeRehydrateMarkerContent(cur, buildDSHRehydrateBlock(scriptPath), enable)
	if !changed {
		return nil
	}
	if !enable && strings.TrimSpace(updated) == "" {
		_ = os.Remove(p)
		return nil
	}
	return fsutil.AtomicWriteFile(p, []byte(updated), 0o600)
}

func ApplyCodexRehydrate(enable bool, scriptPath string) error {
	agentsPath := CodexAgentsRulesPath()
	helperPath := CodexRehydrateHelperScriptPath()

	if enable {
		helperSrc := buildCodexHelperScriptContent(scriptPath)
		if err := fsutil.AtomicWriteFile(helperPath, []byte(helperSrc), 0o600); err != nil {
			return err
		}
		cur := fsutil.ReadFileString(agentsPath)
		updated, changed := mergeRehydrateMarkerContent(cur, buildCodexRehydrateBlock(helperPath), true)
		if changed {
			if err := fsutil.AtomicWriteFile(agentsPath, []byte(updated), 0o600); err != nil {
				return err
			}
		}
		return nil
	}

	// disable
	_ = os.Remove(helperPath)
	if entries, err := os.ReadDir(filepath.Dir(helperPath)); err == nil && len(entries) == 0 {
		_ = os.Remove(filepath.Dir(helperPath))
	}
	if fsutil.Exists(agentsPath) {
		cur := fsutil.ReadFileString(agentsPath)
		updated, changed := mergeRehydrateMarkerContent(cur, "", false)
		if changed {
			if strings.TrimSpace(updated) == "" {
				_ = os.Remove(agentsPath)
			} else if err := fsutil.AtomicWriteFile(agentsPath, []byte(updated), 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

func GeminiRehydrateRulesPath() string {
	return filepath.Join(clientpaths.GeminiDir(), "GEMINI.md")
}

func buildGeminiRehydrateBlock(scriptPath string) string {
	cmdLine := BuildPortableShellCommandForOS(runtime.GOOS, host.FindNode(), []string{scriptPath}, "--client", "gemini", "--plain", "--cwd", ".")
	return strings.Join([]string{
		RehydrateMarkerStart,
		"## OHLAO 压缩后记忆回灌（Gemini CLI · 只读本地脚本）",
		"当会话发生压缩或切换上下文后，请先运行下方只读命令补齐最近需求与改动文件：",
		"- `" + cmdLine + "`",
		RehydrateMarkerEnd,
	}, "\n")
}

func applyGeminiRehydrate(enable bool, scriptPath string) error {
	p := GeminiRehydrateRulesPath()
	if fsutil.Exists(p) {
		addons.EnsureMCPConfigBackup(p)
	}
	cur := fsutil.ReadFileString(p)
	block := ""
	if enable {
		block = buildGeminiRehydrateBlock(scriptPath)
	}
	updated, changed := mergeRehydrateMarkerContent(cur, block, enable)
	if !changed {
		return nil
	}
	if !enable && strings.TrimSpace(updated) == "" {
		_ = os.Remove(p)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(p, []byte(updated), 0o600)
}

func antigravityRehydrateRulesPath() string {
	return filepath.Join(clientpaths.HomeDir(), ".gemini", "antigravity", "rules", "ohlao-rehydrate.md")
}

func opencodeRehydrateRulesPath() string {
	return filepath.Join(filepath.Dir(clientpaths.OpenCodeConfigPath()), "AGENTS.md")
}

func cursorRehydrateRulesPath() string {
	return filepath.Join(clientpaths.HomeDir(), ".cursor", "rules", "ohlao-rehydrate.mdc")
}

func applyMarkerFileRehydrate(p, title, clientSlug, scriptPath string, enable bool) error {
	if fsutil.Exists(p) {
		addons.EnsureMCPConfigBackup(p)
	}
	cur := fsutil.ReadFileString(p)
	block := ""
	if enable {
		cmdLine := BuildPortableShellCommandForOS(runtime.GOOS, host.FindNode(), []string{scriptPath}, "--client", clientSlug, "--plain", "--cwd", ".")
		block = strings.Join([]string{
			RehydrateMarkerStart,
			"## OHLAO 压缩后记忆回灌（" + title + " · 只读本地脚本）",
			"当会话发生压缩（compact / CONTEXT_SUMMARY）或切换上下文后，请先运行下方只读命令补齐最近需求时间线、已改文件与 git 状态：",
			"- `" + cmdLine + "`",
			RehydrateMarkerEnd,
		}, "\n")
	}
	updated, changed := mergeRehydrateMarkerContent(cur, block, enable)
	if !changed {
		return nil
	}
	if !enable && strings.TrimSpace(updated) == "" {
		_ = os.Remove(p)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(p, []byte(updated), 0o600)
}

func applyAntigravityRehydrate(enable bool, scriptPath string) error {
	return applyMarkerFileRehydrate(antigravityRehydrateRulesPath(), "Antigravity 桌面端 / IDE / CLI", "antigravity", scriptPath, enable)
}

func applyOpenCodeRehydrate(enable bool, scriptPath string) error {
	return applyMarkerFileRehydrate(opencodeRehydrateRulesPath(), "OpenCode 桌面端与 CLI", "auto", scriptPath, enable)
}

func applyCursorRehydrate(enable bool, scriptPath string) error {
	return applyMarkerFileRehydrate(cursorRehydrateRulesPath(), "Cursor IDE", "auto", scriptPath, enable)
}

// ---------- 3. HTTP API: /api/hooks/state & /api/hooks/toggle ----------

func CollectHooksState() HooksStateResponse {
	scriptPath, err := EnsureRehydrateRuntimeScript()
	if err != nil || scriptPath == "" {
		scriptPath = rehydrateRuntimeScriptPath()
	}

	agPath := antigravityRehydrateRulesPath()
	clPath := clientpaths.ClaudeSettingsPath()
	cxPath := CodexAgentsRulesPath()
	gmPath := GeminiRehydrateRulesPath()
	ocPath := opencodeRehydrateRulesPath()
	crPath := cursorRehydrateRulesPath()

	agRehydrate := HasRehydrateMarkerBlock(agPath)
	claudeRehydrate, claudeStatusline := DetectClaudeHooksConfigured()
	claudeNotify := DetectClaudeNotifyHookConfigured()
	codexRehydrate := HasRehydrateMarkerBlock(cxPath)
	geminiRehydrate := HasRehydrateMarkerBlock(gmPath)
	opencodeRehydrate := HasRehydrateMarkerBlock(ocPath)
	cursorRehydrate := HasRehydrateMarkerBlock(crPath)

	diy := readStatuslineDIYPrefs()
	sampleIn := ClaudeStatuslineStdin{}
	samplePct := 42.0
	sampleIn.ContextWindow.UsedPercentage = &samplePct
	if diy.Configured {
		sampleIn.Model.DisplayName = "Opus 4.6"
		sampleCost := 0.28
		sampleIn.Cost.TotalCostUSD = &sampleCost
	}
	cacheSnap := PeekStatuslinePreviewCache()

	plainPreview := FormatStatuslineWithDIY(cacheSnap, sampleIn, diy, false, true)
	ansiPreview := FormatStatuslineWithDIY(cacheSnap, sampleIn, diy, true, true)

	effMods := diy.Modules
	if len(effMods) == 0 {
		effMods = append([]string(nil), defaultStatuslineModules...)
	}

	return HooksStateResponse{
		OK: true,
		Rehydrate: HooksRehydrateState{
			Antigravity:     agRehydrate,
			Claude:          claudeRehydrate,
			Codex:           codexRehydrate,
			Gemini:          geminiRehydrate,
			OpenCode:        opencodeRehydrate,
			Cursor:          cursorRehydrate,
			Enabled:         agRehydrate || claudeRehydrate || codexRehydrate || geminiRehydrate || opencodeRehydrate || cursorRehydrate,
			AllEnabled:      agRehydrate && claudeRehydrate && codexRehydrate && geminiRehydrate && opencodeRehydrate && cursorRehydrate,
			NodeReady:       host.FindNode() != "",
			ScriptPath:      scriptPath,
			AntigravityPath: agPath,
			ClaudePath:      clPath,
			CodexPath:       cxPath,
			GeminiPath:      gmPath,
			OpenCodePath:    ocPath,
			CursorPath:      crPath,
			Desc:            rehydrateFeatureDesc,
		},
		Statusline: hooksStatuslineState{
			Claude:      claudeStatusline,
			Enabled:     claudeStatusline,
			Command:     BuildClaudeStatuslineCommand(),
			Style:       diy.Style,
			Theme:       diy.Theme,
			Modules:     effMods,
			Preview:     plainPreview,
			ANSIPreview: ansiPreview,
		},
		Notify: hooksNotifyState{
			Claude:  claudeNotify,
			Enabled: claudeNotify,
			Command: buildClaudeNotifyCommand(),
		},
	}
}

func HandleHooksState(w http.ResponseWriter, r *http.Request) {
	st := CollectHooksState()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(st)
}

func HandleHooksToggle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind    string `json:"kind"`   // "rehydrate" | "statusline"
		Target  string `json:"target"` // "claude" | "codex" | "gemini" | "all"
		Enable  bool   `json:"enable"`
		Enabled *bool  `json:"enabled"`
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      false,
			"applied": []string{},
			"errors":  []string{"请求 JSON 格式无效: " + err.Error()},
		})
		return
	}
	if req.Enabled != nil {
		req.Enable = *req.Enabled
	}

	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	target := strings.ToLower(strings.TrimSpace(req.Target))
	applied := make([]string, 0, 3)
	errs := make([]string, 0)

	switch kind {
	case "rehydrate":
		if target == "" {
			target = "all"
		}
		scriptPath, err := EnsureRehydrateRuntimeScript()
		if err != nil {
			errs = append(errs, err.Error())
			break
		}
		var targets []string
		switch target {
		case "all":
			targets = []string{"antigravity", "claude", "codex", "gemini", "opencode", "cursor"}
		case "antigravity", "claude", "codex", "gemini", "opencode", "cursor":
			targets = []string{target}
		default:
			errs = append(errs, "不支持的回灌目标客户端: "+req.Target)
		}
		for _, t := range targets {
			var terr error
			switch t {
			case "antigravity":
				terr = applyAntigravityRehydrate(req.Enable, scriptPath)
			case "claude":
				terr = ApplyClaudeRehydrateHook(req.Enable, scriptPath)
			case "codex":
				terr = ApplyCodexRehydrate(req.Enable, scriptPath)
			case "gemini":
				terr = applyGeminiRehydrate(req.Enable, scriptPath)
			case "opencode":
				terr = applyOpenCodeRehydrate(req.Enable, scriptPath)
			case "cursor":
				terr = applyCursorRehydrate(req.Enable, scriptPath)
			case "dsh":
				terr = ApplyDSHRehydrate(req.Enable, scriptPath)
			}
			if terr != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", t, terr))
			} else {
				applied = append(applied, t)
			}
		}

	case "statusline":
		if target == "" || target == "all" {
			target = "claude"
		}
		if target != "claude" {
			errs = append(errs, "原生状态栏当前仅支持 Claude Code (target=claude)")
		} else {
			if err := ApplyClaudeStatusline(req.Enable); err != nil {
				errs = append(errs, "claude: "+err.Error())
			} else {
				applied = append(applied, "claude")
			}
		}

	case "notify":
		if target == "" || target == "all" {
			target = "claude"
		}
		if target != "claude" {
			errs = append(errs, "原生音效与桌宠完成钩子当前支持 Claude Code (target=claude)")
		} else {
			if err := ApplyClaudeNotifyHook(req.Enable); err != nil {
				errs = append(errs, "claude: "+err.Error())
			} else {
				applied = append(applied, "claude")
			}
		}

	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      false,
			"applied": []string{},
			"errors":  []string{"未知操作类型 kind=" + req.Kind + "（支持 rehydrate | statusline | notify）"},
		})
		return
	}

	state := CollectHooksState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      len(errs) == 0,
		"applied": applied,
		"errors":  errs,
		"state":   state,
	})
}

// ---------- 4. CLI 终端毫秒级状态栏: ohlao statusline ----------

// readStatuslineTargetCredentials 线程安全地读取当前生效节点与 KEY 元信息。
// 为避免并发写全局 cfg 或重入锁风险，磁盘回退（仅 CLI 冷启动使用）只在栈内局部解析，绝不无锁修改全局 cfg。
func readStatuslineTargetCredentials(allowDiskFallback bool) (ep, id, label, rawKey string) {
	snap := host.SettingsSnapshot()
	hasMemCfg := snap.Endpoint != "" || len(snap.Endpoints) > 0 || len(snap.Keys) > 0 || snap.Key != ""
	curID := strings.TrimSpace(snap.CurrentID)
	keysCopy := append([]coresettings.KeyEntry(nil), snap.Keys...)
	legacyKey := strings.TrimSpace(snap.Key)
	memEp := snap.PinnedEndpoint
	if memEp == "" {
		memEp = snap.BestEndpoint
	}
	if memEp == "" && len(snap.Endpoints) > 0 {
		memEp = snap.Endpoints[0]
	}
	if memEp == "" {
		memEp = snap.Endpoint
	}

	if !hasMemCfg && allowDiskFallback {
		if b, err := os.ReadFile(filepath.Join(sysutil.AppDataDir(), host.AppName(), "settings.json")); err == nil && len(b) > 0 {
			var diskCfg coresettings.Settings
			_ = json.Unmarshal(b, &diskCfg)
			var wrap struct {
				KeysEnc string                  `json:"keysEnc"`
				Keys    []coresettings.KeyEntry `json:"keys"`
			}
			if json.Unmarshal(b, &wrap) == nil {
				if wrap.KeysEnc != "" {
					if plain, uerr := host.Unprotect(wrap.KeysEnc); uerr == nil {
						_ = json.Unmarshal(plain, &diskCfg.Keys)
					}
				} else if len(wrap.Keys) > 0 {
					diskCfg.Keys = wrap.Keys
				}
			}
			curID = strings.TrimSpace(diskCfg.CurrentID)
			keysCopy = diskCfg.Keys
			legacyKey = strings.TrimSpace(diskCfg.Key)
			memEp = textutil.FirstNonEmpty(diskCfg.PinnedEndpoint, diskCfg.BestEndpoint)
			if memEp == "" && len(diskCfg.Endpoints) > 0 {
				memEp = diskCfg.Endpoints[0]
			}
			if memEp == "" {
				memEp = diskCfg.Endpoint
			}
		}
		if memEp == "" {
			memEp = host.DefaultEndpoint()
		}
	}

	ep = textutil.NormalizeGatewayURL(memEp)
	for _, k := range keysCopy {
		if k.ID == curID {
			return ep, k.ID, textutil.FirstNonEmpty(strings.TrimSpace(k.Label), k.ID, "主力组"), strings.TrimSpace(k.Key)
		}
	}
	if len(keysCopy) > 0 {
		k := keysCopy[0]
		return ep, k.ID, textutil.FirstNonEmpty(strings.TrimSpace(k.Label), k.ID, "主力组"), strings.TrimSpace(k.Key)
	}
	if legacyKey != "" {
		return ep, "default", "默认组", legacyKey
	}
	return ep, "", "未绑KEY", ""
}

// peekStatuslinePreviewCache 为 Web UI GET /api/hooks/state 提供零网络阻塞的瞬时预览数据。
func PeekStatuslinePreviewCache() StatuslineCacheData {
	ep, id, label, rawKey := readStatuslineTargetCredentials(false)
	if raw, err := os.ReadFile(StatuslineCacheFilePath()); err == nil && len(raw) > 0 {
		var cached StatuslineCacheData
		if json.Unmarshal(raw, &cached) == nil && cached.Billing.OK {
			if label != "" && label != "未绑KEY" {
				cached.KeyLabel = label
			}
			return cached
		}
	}
	// 无本地缓存时构造清晰的即时预览样条，避免阻塞 UI 渲染
	previewLabel := label
	if previewLabel == "" || previewLabel == "未绑KEY" {
		previewLabel = "主力组"
	}
	_ = id
	_ = rawKey
	return StatuslineCacheData{
		Endpoint: ep,
		KeyLabel: previewLabel,
		Billing: billing.Summary{
			OK:           true,
			Primary:      "余额就绪",
			CacheHitRate: 93,
			HasCacheStat: true,
		},
	}
}

func loadOrRefreshStatuslineCache() StatuslineCacheData {
	ep, id, label, rawKey := readStatuslineTargetCredentials(true)
	wantMask := textutil.MaskKey(rawKey)
	cacheFile := StatuslineCacheFilePath()

	var stale *StatuslineCacheData
	if raw, err := os.ReadFile(cacheFile); err == nil && len(raw) > 0 {
		var cached StatuslineCacheData
		if json.Unmarshal(raw, &cached) == nil {
			if cached.Endpoint == ep && cached.KeyMask == wantMask {
				age := time.Since(time.UnixMilli(cached.UpdatedAtUnixMs))
				if age >= 0 && age < statuslineCacheTTL {
					if label != "" {
						cached.KeyLabel = label
					}
					return cached
				}
				stale = &cached
			}
		}
	}

	if ep == "" || rawKey == "" {
		return StatuslineCacheData{
			UpdatedAtUnixMs: time.Now().UnixMilli(),
			Endpoint:        ep,
			KeyID:           id,
			KeyLabel:        label,
			KeyMask:         wantMask,
			Billing:         billing.Summary{Empty: true},
		}
	}

	ch := make(chan billing.Summary, 1)
	fetcher := StatuslineBillingFetcher
	if deps.BillingFetcher != nil {
		fetcher = deps.BillingFetcher
	}
	go func() {
		ch <- fetcher(ep, rawKey)
	}()

	var bill billing.Summary
	select {
	case b := <-ch:
		bill = b
	case <-time.After(statuslineFetchTimeout):
		if stale != nil {
			stale.KeyLabel = label
			return *stale
		}
		bill = billing.Summary{Error: "查询超时"}
	}

	fresh := StatuslineCacheData{
		UpdatedAtUnixMs: time.Now().UnixMilli(),
		Endpoint:        ep,
		KeyID:           id,
		KeyLabel:        label,
		KeyMask:         wantMask,
		Billing:         bill,
	}
	if enc, err := json.Marshal(fresh); err == nil {
		_ = fsutil.AtomicWriteFile(cacheFile, enc, 0o600)
	}
	return fresh
}

func readStdinNonBlockingBytes(maxWait time.Duration) []byte {
	fi, err := os.Stdin.Stat()
	if err != nil || (fi.Mode()&os.ModeCharDevice) != 0 {
		return nil
	}
	ch := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(io.LimitReader(os.Stdin, 64*1024))
		ch <- b
	}()
	select {
	case b := <-ch:
		return b
	case <-time.After(maxWait):
		return nil
	}
}

func CleanSingleLineSegment(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(RedactDiagnosticSecrets(s))
}

func NormalizeStatuslineTheme(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "obsidian", "nord", "amber", "mono":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "obsidian"
	}
}

func normalizeStatuslineStyle(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "powerline", "pill", "minimal", "neon":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "pill"
	}
}

func normalizeStatuslineModuleName(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "brand":
		return "brand"
	case "group", "key":
		return "group"
	case "cache":
		return "cache"
	case "balance", "quota", "primary":
		return "balance"
	case "model":
		return "model"
	case "ctxbar", "ctx":
		return "ctxbar"
	case "git", "branch":
		return "git"
	case "cost":
		return "cost"
	default:
		return ""
	}
}

// readStatuslineDIYPrefs 局部解析 %APPDATA%/AGHub/skin-diy.json 中的状态栏风格与积木模块配置（零依赖 multi_skin.go）。
func readStatuslineDIYPrefs() StatuslineDIYPrefs {
	out := StatuslineDIYPrefs{
		Style:   "pill",
		Theme:   "obsidian",
		Modules: append([]string(nil), defaultStatuslineModules...),
	}
	rawBytes, err := os.ReadFile(StatuslineSkinDIYFilePath())
	if err != nil || len(bytes.TrimSpace(rawBytes)) == 0 {
		return out
	}
	var raw struct {
		Style          string    `json:"statuslineStyle"`
		Theme          string    `json:"statuslineTheme"`
		Modules        *[]string `json:"statuslineModules"`
		AccentOverride string    `json:"accentOverride"`
	}
	if json.Unmarshal(rawBytes, &raw) != nil {
		return out
	}
	hasStyle := strings.TrimSpace(raw.Style) != ""
	hasTheme := strings.TrimSpace(raw.Theme) != ""
	out.Style = normalizeStatuslineStyle(raw.Style)
	out.Theme = NormalizeStatuslineTheme(raw.Theme)
	out.AccentOverride = strings.TrimSpace(raw.AccentOverride)
	if raw.Modules != nil {
		seen := make(map[string]bool, len(*raw.Modules))
		mods := make([]string, 0, len(*raw.Modules))
		for _, item := range *raw.Modules {
			norm := normalizeStatuslineModuleName(item)
			if norm != "" && !seen[norm] {
				seen[norm] = true
				mods = append(mods, norm)
			}
		}
		if len(mods) == 0 {
			mods = []string{"brand"}
		}
		out.Modules = mods
		out.HasCustomMods = true
	}
	out.Configured = hasStyle || hasTheme || out.HasCustomMods || out.AccentOverride != ""
	return out
}

// readGitBranchFast 直接读取 .git/HEAD（兼容常规仓库与 git worktree .git 文件），不派生任何子进程，耗时 <0.2ms。
func ReadGitBranchFast(startDir string) string {
	dir := strings.TrimSpace(startDir)
	if dir == "" {
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		}
	}
	if dir == "" {
		return ""
	}
	dir = filepath.Clean(dir)
	for depth := 0; depth < 10; depth++ {
		dotGit := filepath.Join(dir, ".git")
		if fi, err := os.Stat(dotGit); err == nil {
			headFile := ""
			if fi.IsDir() {
				headFile = filepath.Join(dotGit, "HEAD")
			} else if fi.Mode().IsRegular() && fi.Size() > 0 && fi.Size() <= 4096 {
				if rawPtr, rerr := os.ReadFile(dotGit); rerr == nil {
					line := strings.TrimSpace(string(rawPtr))
					if strings.HasPrefix(strings.ToLower(line), "gitdir:") {
						gitDir := strings.TrimSpace(line[len("gitdir:"):])
						if !filepath.IsAbs(gitDir) {
							gitDir = filepath.Join(dir, gitDir)
						}
						headFile = filepath.Join(gitDir, "HEAD")
					}
				}
			}
			if headFile != "" {
				if hb, herr := os.ReadFile(headFile); herr == nil && len(hb) > 0 {
					if len(hb) > 256 {
						hb = hb[:256]
					}
					headStr := strings.TrimSpace(string(hb))
					if strings.HasPrefix(headStr, "ref:") {
						ref := strings.TrimSpace(strings.TrimPrefix(headStr, "ref:"))
						ref = strings.TrimPrefix(ref, "refs/heads/")
						ref = strings.TrimPrefix(ref, "refs/tags/")
						return CleanSingleLineSegment(ref)
					}
					if len(headStr) >= 7 {
						return CleanSingleLineSegment(headStr[:7])
					}
				}
			}
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir || parent == "" {
			break
		}
		dir = parent
	}
	return ""
}

func buildCtxProgressBar(pct float64, width int) string {
	if width <= 0 {
		width = 6
	}
	clamped := pct
	if clamped < 0 {
		clamped = 0
	}
	if clamped > 100 {
		clamped = 100
	}
	filled := int(math.Round((clamped / 100.0) * float64(width)))
	if clamped > 0 && filled == 0 {
		filled = 1
	}
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled) + fmt.Sprintf(" %.0f%%", pct)
}

func ParseHexRGBSafe(hexStr string) (r, g, b int, ok bool) {
	s := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	rv, err1 := strconv.ParseUint(s[0:2], 16, 8)
	gv, err2 := strconv.ParseUint(s[2:4], 16, 8)
	bv, err3 := strconv.ParseUint(s[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return int(rv), int(gv), int(bv), true
}

type statuslineSegment struct {
	mod    string
	text   string
	ansiFg string
	plBg   [3]int
	plFg   [3]int
}

func formatStatuslineString(cache StatuslineCacheData, in ClaudeStatuslineStdin, useANSI bool) string {
	return FormatStatuslineWithDIY(cache, in, readStatuslineDIYPrefs(), useANSI, false)
}

func FormatStatuslineWithDIY(cache StatuslineCacheData, in ClaudeStatuslineStdin, diy StatuslineDIYPrefs, useANSI bool, isPreview bool) string {
	const (
		cReset       = "\x1b[0m"
		cBrand       = "\x1b[1;36m"
		cDim         = "\x1b[90m"
		cLabel       = "\x1b[1;37m"
		cGreen       = "\x1b[32m"
		cYellow      = "\x1b[33m"
		cRed         = "\x1b[31m"
		cBlue        = "\x1b[36m"
		cMagenta     = "\x1b[35m"
		cNeonCyan    = "\x1b[38;2;0;245;212;1m"
		cNeonPurple  = "\x1b[38;2;199;125;255m"
		cNeonMagenta = "\x1b[38;2;247;37;133m"
		cNeonAmber   = "\x1b[38;2;254;228;64m"
	)

	style := normalizeStatuslineStyle(diy.Style)
	theme := NormalizeStatuslineTheme(diy.Theme)
	mods := diy.Modules
	if len(mods) == 0 {
		mods = defaultStatuslineModules
	}

	brandColor := cBrand
	plBrandBg := [3]int{14, 116, 144}
	switch theme {
	case "nord":
		brandColor = "\x1b[38;2;136;192;208;1m"
		plBrandBg = [3]int{59, 66, 82}
	case "amber":
		brandColor = "\x1b[38;2;245;158;11;1m"
		plBrandBg = [3]int{120, 53, 15}
	case "mono":
		brandColor = "\x1b[38;2;212;212;216;1m"
		plBrandBg = [3]int{39, 39, 42}
	}
	if ar, ag, ab, ok := ParseHexRGBSafe(diy.AccentOverride); ok {
		brandColor = fmt.Sprintf("\x1b[38;2;%d;%d;%d;1m", ar, ag, ab)
		plBrandBg = [3]int{ar, ag, ab}
	} else if style == "neon" {
		brandColor = cNeonCyan
	}

	workCwd := textutil.FirstNonEmpty(in.Workspace.CurrentDir, in.Cwd, in.Workspace.ProjectDir)
	segs := make([]statuslineSegment, 0, len(mods))

	for _, mod := range mods {
		switch mod {
		case "brand":
			cliLow := "tomo"
			if host != nil && host.CLIBinaryName != nil && strings.TrimSpace(host.CLIBinaryName()) != "" {
				cliLow = strings.ToLower(strings.TrimSpace(host.CLIBinaryName()))
			}
			brandUp := strings.ToUpper(cliLow)
			txt := "⚡ " + brandUp
			switch style {
			case "minimal":
				txt = cliLow
			case "neon":
				txt = "✦ " + brandUp
			}
			segs = append(segs, statuslineSegment{
				mod:    "brand",
				text:   txt,
				ansiFg: brandColor,
				plBg:   plBrandBg,
				plFg:   [3]int{255, 255, 255},
			})

		case "group":
			lbl := CleanSingleLineSegment(textutil.FirstNonEmpty(cache.KeyLabel, "默认组"))
			fg := cLabel
			if style == "neon" {
				fg = cNeonPurple
			}
			segs = append(segs, statuslineSegment{
				mod:    "group",
				text:   lbl,
				ansiFg: fg,
				plBg:   [3]int{39, 39, 42},
				plFg:   [3]int{244, 244, 245},
			})

		case "cache":
			if cache.Billing.HasCacheStat {
				rate := cache.Billing.CacheHitRate
				col := cGreen
				plBg := [3]int{20, 83, 45}
				if rate < 50 {
					col = cYellow
					plBg = [3]int{113, 63, 18}
				} else if style == "neon" {
					col = cNeonCyan
				}
				segs = append(segs, statuslineSegment{
					mod:    "cache",
					text:   fmt.Sprintf("缓存 %.0f%%", rate),
					ansiFg: col,
					plBg:   plBg,
					plFg:   [3]int{240, 253, 244},
				})
			}

		case "balance":
			if cache.Billing.Empty {
				segs = append(segs, statuslineSegment{
					mod:    "balance",
					text:   "未配KEY",
					ansiFg: cYellow,
					plBg:   [3]int{113, 63, 18},
					plFg:   [3]int{254, 249, 195},
				})
			} else if cache.Billing.OK && strings.TrimSpace(cache.Billing.Primary) != "" {
				pCol := cGreen
				plBg := [3]int{21, 94, 117}
				if cache.Billing.NeedsTopup {
					pCol = cRed
					plBg = [3]int{127, 29, 29}
				} else if style == "neon" {
					pCol = cNeonAmber
				}
				segs = append(segs, statuslineSegment{
					mod:    "balance",
					text:   CleanSingleLineSegment(cache.Billing.Primary),
					ansiFg: pCol,
					plBg:   plBg,
					plFg:   [3]int{255, 255, 255},
				})
			} else if strings.TrimSpace(cache.Billing.Error) != "" {
				segs = append(segs, statuslineSegment{
					mod:    "balance",
					text:   CleanSingleLineSegment(cache.Billing.Error),
					ansiFg: cYellow,
					plBg:   [3]int{113, 63, 18},
					plFg:   [3]int{254, 249, 195},
				})
			}

		case "model":
			if mdl := CleanSingleLineSegment(textutil.FirstNonEmpty(in.Model.DisplayName, in.Model.ID)); mdl != "" {
				fg := cBlue
				if style == "neon" {
					fg = cNeonPurple
				}
				segs = append(segs, statuslineSegment{
					mod:    "model",
					text:   mdl,
					ansiFg: fg,
					plBg:   [3]int{49, 46, 129},
					plFg:   [3]int{224, 231, 255},
				})
			}

		case "ctxbar":
			if in.ContextWindow.UsedPercentage != nil {
				pct := *in.ContextWindow.UsedPercentage
				if pct < 0 {
					pct = 0
				}
				ctxCol := cGreen
				plBg := [3]int{30, 58, 138}
				if pct >= 85 {
					ctxCol = cRed
					plBg = [3]int{127, 29, 29}
				} else if pct >= 65 {
					ctxCol = cYellow
					plBg = [3]int{120, 53, 15}
				} else if style == "neon" {
					ctxCol = cNeonCyan
				}
				txt := fmt.Sprintf("Ctx %.0f%%", pct)
				if diy.Configured {
					bar := buildCtxProgressBar(pct, 10)
					if style == "minimal" {
						txt = "ctx " + bar
					} else {
						txt = "Ctx " + bar
					}
				}
				segs = append(segs, statuslineSegment{
					mod:    "ctxbar",
					text:   txt,
					ansiFg: ctxCol,
					plBg:   plBg,
					plFg:   [3]int{255, 255, 255},
				})
			}

		case "git":
			if !diy.Configured && !isPreview {
				// 未启用 DIY 文件时默认保持原紧凑行为，但若在 git 仓库且显式开启 DIY 则展示分支
				if workCwd == "" {
					continue
				}
			}
			branch := ReadGitBranchFast(workCwd)
			if branch == "" && isPreview && diy.Configured {
				branch = "main"
			}
			if branch != "" {
				txt := "⎇ " + branch
				fg := cMagenta
				if style == "minimal" {
					txt = "git:" + branch
				} else if style == "neon" {
					fg = cNeonMagenta
				}
				segs = append(segs, statuslineSegment{
					mod:    "git",
					text:   txt,
					ansiFg: fg,
					plBg:   [3]int{88, 28, 135},
					plFg:   [3]int{243, 232, 255},
				})
			}

		case "cost":
			if in.Cost.TotalCostUSD != nil && *in.Cost.TotalCostUSD > 0 {
				fg := cDim
				if style == "neon" {
					fg = cNeonAmber
				}
				segs = append(segs, statuslineSegment{
					mod:    "cost",
					text:   fmt.Sprintf("会话 $%.2f", *in.Cost.TotalCostUSD),
					ansiFg: fg,
					plBg:   [3]int{63, 63, 70},
					plFg:   [3]int{228, 228, 231},
				})
			}
		}
	}

	if len(segs) == 0 {
		brandUp := "TOMO"
		if host != nil && host.CLIBinaryName != nil && strings.TrimSpace(host.CLIBinaryName()) != "" {
			brandUp = strings.ToUpper(strings.TrimSpace(host.CLIBinaryName()))
		}
		return "⚡ " + brandUp
	}

	switch style {
	case "powerline":
		if !useANSI {
			parts := make([]string, len(segs))
			for i, sg := range segs {
				parts[i] = sg.text
			}
			return strings.Join(parts, " ▸ ")
		}
		var sb strings.Builder
		for i, sg := range segs {
			bg := sg.plBg
			fg := sg.plFg
			sb.WriteString(fmt.Sprintf("\x1b[48;2;%d;%d;%d;38;2;%d;%d;%dm %s ", bg[0], bg[1], bg[2], fg[0], fg[1], fg[2], sg.text))
			if i+1 < len(segs) {
				nbg := segs[i+1].plBg
				sb.WriteString(fmt.Sprintf("\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm", bg[0], bg[1], bg[2], nbg[0], nbg[1], nbg[2]))
			} else {
				sb.WriteString(fmt.Sprintf("\x1b[0m\x1b[38;2;%d;%d;%dm\x1b[0m", bg[0], bg[1], bg[2]))
			}
		}
		return sb.String()

	case "minimal":
		parts := make([]string, len(segs))
		for i, sg := range segs {
			if !useANSI {
				parts[i] = sg.text
			} else if sg.ansiFg == cRed {
				parts[i] = cRed + sg.text + cReset
			} else {
				parts[i] = "\x1b[37m" + sg.text + cReset
			}
		}
		sep := " | "
		if useANSI {
			sep = cDim + " | " + cReset
		}
		return strings.Join(parts, sep)

	case "neon":
		parts := make([]string, len(segs))
		for i, sg := range segs {
			if !useANSI {
				parts[i] = sg.text
			} else {
				parts[i] = sg.ansiFg + sg.text + cReset
			}
		}
		sep := " » "
		if useANSI {
			sep = cNeonMagenta + " » " + cReset
		}
		return strings.Join(parts, sep)

	default: // "pill"
		parts := make([]string, len(segs))
		for i, sg := range segs {
			if !useANSI {
				if diy.Configured && sg.mod == "brand" {
					parts[i] = "[" + sg.text + "]"
				} else {
					parts[i] = sg.text
				}
			} else if diy.Configured && sg.mod == "brand" {
				bg := sg.plBg
				parts[i] = fmt.Sprintf("\x1b[48;2;%d;%d;%d;38;2;255;255;255;1m %s \x1b[0m", bg[0], bg[1], bg[2], sg.text)
			} else {
				parts[i] = sg.ansiFg + sg.text + cReset
			}
		}
		sep := " · "
		if useANSI {
			sep = cDim + " · " + cReset
		}
		return strings.Join(parts, sep)
	}
}

func RenderStatuslineFromStdin(stdinRaw []byte, useANSI bool) string {
	var in ClaudeStatuslineStdin
	if trimmed := bytes.TrimSpace(stdinRaw); len(trimmed) > 0 && trimmed[0] == '{' {
		_ = json.Unmarshal(trimmed, &in)
	}
	cache := loadOrRefreshStatuslineCache()
	return formatStatuslineString(cache, in, useANSI)
}

func CLIStatusline(args []string) int {
	plain := hasFlag(args, "--plain") || hasFlag(args, "--no-color") || strings.TrimSpace(os.Getenv("NO_COLOR")) != ""
	rawStdin := readStdinNonBlockingBytes(250 * time.Millisecond)
	line := RenderStatuslineFromStdin(rawStdin, !plain)
	fmt.Fprintln(os.Stdout, line)
	return 0
}

// ---------- 5. 脱敏 Markdown 诊断摘要: formatDoctorMarkdown ----------

// redactDiagnosticSecrets 彻底剥离任何明文或半脱敏 sk-/pak-/uak_、裸 JWT、Bearer Token、通用协议 URI 密码与常见密钥前缀，确保日志与诊断文本零敏感残留。
func RedactDiagnosticSecrets(s string) string {
	if s == "" {
		return ""
	}
	out := reSkSecretPattern.ReplaceAllStringFunc(s, func(match string) string {
		clean := strings.TrimRight(match, ".,;:!?)")
		if len(clean) >= 12 {
			tail := clean[len(clean)-4:]
			lowTail := strings.ToLower(tail)
			if !strings.Contains(lowTail, "sk") && !strings.Contains(lowTail, "ak") && !strings.ContainsAny(tail, "-_") {
				return "[KEY:***" + tail + "]"
			}
		}
		return "[KEY:***REDACTED]"
	})
	out = reBareJWTPattern.ReplaceAllString(out, "[JWT:***REDACTED]")
	out = reCommonTokenPattern.ReplaceAllString(out, "[TOKEN:***REDACTED]")
	out = reBearerSecretPattern.ReplaceAllString(out, "${1}[REDACTED]")
	out = reURLBasicAuthPattern.ReplaceAllString(out, "${1}[REDACTED]${2}")
	out = reEnvSecretAssign.ReplaceAllStringFunc(out, func(m string) string {
		sub := reEnvSecretAssign.FindStringSubmatch(m)
		if len(sub) >= 3 {
			val := sub[2]
			if strings.HasPrefix(val, "[KEY:") || strings.HasPrefix(val, "[JWT:") || strings.HasPrefix(val, "[TOKEN:") || strings.HasPrefix(val, "[REDACTED]") {
				return m
			}
			return sub[1] + "[REDACTED]"
		}
		return "[REDACTED]"
	})
	return out
}

func FormatSafeKeyBadge(rawOrMasked string) string {
	s := strings.TrimSpace(rawOrMasked)
	if s == "" || s == "未配置" {
		return "未配置"
	}
	redacted := RedactDiagnosticSecrets(s)
	if strings.Contains(redacted, "[KEY:") {
		return redacted
	}
	if len(s) > 4 {
		return "[KEY:***" + s[len(s)-4:] + "]"
	}
	return "[KEY:***]"
}

func MDEscapeCell(s string) string {
	s = CleanSingleLineSegment(s)
	return strings.ReplaceAll(s, "|", `\|`)
}
