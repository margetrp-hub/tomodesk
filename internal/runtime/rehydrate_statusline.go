package runtime

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/features/memory"
)

const (
	rehydrateMarkerStart = memory.RehydrateMarkerStart
	rehydrateMarkerEnd   = memory.RehydrateMarkerEnd
)

type (
	hooksRehydrateState   = memory.HooksRehydrateState
	hooksStateResponse    = memory.HooksStateResponse
	statuslineCacheData   = memory.StatuslineCacheData
	statuslineDIYPrefs    = memory.StatuslineDIYPrefs
	claudeStatuslineStdin = memory.ClaudeStatuslineStdin
)

var (
	statuslineBillingFetcher = memory.StatuslineBillingFetcher
	statuslineExeResolver    = memory.StatuslineExeResolver
)

func rehydrateRuntimeDir() string { ensureMemoryConfigured(); return memory.RehydrateRuntimeDir() }
func ensureRehydrateRuntimeScript() (string, error) {
	ensureMemoryConfigured()
	return memory.EnsureRehydrateRuntimeScript()
}
func resolveOhlaoCLIExePath() string {
	ensureMemoryConfigured()
	return memory.ResolveOhlaoCLIExePath()
}
func buildPortableShellCommandForOS(goos, exePath string, args []string, extra ...string) string {
	return memory.BuildPortableShellCommandForOS(goos, exePath, args, extra...)
}
func buildClaudeRehydrateCommand(nodeBin, scriptPath string) string {
	return memory.BuildClaudeRehydrateCommand(nodeBin, scriptPath)
}
func buildClaudeStatuslineCommand() string {
	ensureMemoryConfigured()
	return memory.BuildClaudeStatuslineCommand()
}
func isOhlaoRehydrateCommand(cmd string) bool   { return memory.IsOhlaoRehydrateCommand(cmd) }
func isOhlaoNotifyCommand(cmd string) bool      { return memory.IsOhlaoNotifyCommand(cmd) }
func isOhlaoStatusLineValue(v any) bool         { return memory.IsOhlaoStatusLineValue(v) }
func detectClaudeHooksConfigured() (bool, bool) { ensureMemoryConfigured(); return memory.DetectClaudeHooksConfigured() }
func detectClaudeNotifyHookConfigured() bool {
	ensureMemoryConfigured()
	return memory.DetectClaudeNotifyHookConfigured()
}
func applyClaudeRehydrateHook(enable bool, scriptPath string) error {
	ensureMemoryConfigured()
	return memory.ApplyClaudeRehydrateHook(enable, scriptPath)
}
func applyClaudeNotifyHook(enable bool) error {
	ensureMemoryConfigured()
	return memory.ApplyClaudeNotifyHook(enable)
}
func applyClaudeStatusline(enable bool) error {
	ensureMemoryConfigured()
	return memory.ApplyClaudeStatusline(enable)
}
func codexAgentsRulesPath() string            { return memory.CodexAgentsRulesPath() }
func codexRehydrateHelperScriptPath() string  { return memory.CodexRehydrateHelperScriptPath() }
func geminiRehydrateRulesPath() string        { return memory.GeminiRehydrateRulesPath() }
func dshPromptInjectPath() string             { return memory.DSHPromptInjectPath() }
func hasRehydrateMarkerBlock(path string) bool { return memory.HasRehydrateMarkerBlock(path) }
func applyCodexRehydrate(enable bool, scriptPath string) error {
	ensureMemoryConfigured()
	return memory.ApplyCodexRehydrate(enable, scriptPath)
}
func applyDSHRehydrate(enable bool, scriptPath string) error {
	ensureMemoryConfigured()
	return memory.ApplyDSHRehydrate(enable, scriptPath)
}
func collectHooksState() hooksStateResponse   { ensureMemoryConfigured(); return memory.CollectHooksState() }
func apiHooksState(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleHooksState(w, r)
}
func apiHooksToggle(w http.ResponseWriter, r *http.Request) {
	ensureMemoryConfigured()
	memory.HandleHooksToggle(w, r)
}

func statuslineCacheFilePath() string   { ensureMemoryConfigured(); return memory.StatuslineCacheFilePath() }
func statuslineSkinDIYFilePath() string { ensureMemoryConfigured(); return memory.StatuslineSkinDIYFilePath() }
func normalizeStatuslineTheme(raw string) string {
	return memory.NormalizeStatuslineTheme(raw)
}
func parseHexRGBSafe(hexStr string) (int, int, int, bool) {
	return memory.ParseHexRGBSafe(hexStr)
}
func cleanSingleLineSegment(s string) string { return memory.CleanSingleLineSegment(s) }
func readGitBranchFast(cwd string) string    { return memory.ReadGitBranchFast(cwd) }
func formatStatuslineWithDIY(cache statuslineCacheData, in claudeStatuslineStdin, diy statuslineDIYPrefs, useANSI, includeHint bool) string {
	return memory.FormatStatuslineWithDIY(cache, in, diy, useANSI, includeHint)
}
func peekStatuslinePreviewCache() statuslineCacheData {
	ensureMemoryConfigured()
	return memory.PeekStatuslinePreviewCache()
}
func renderStatuslineFromStdin(rawStdin []byte, useANSI bool) string {
	ensureMemoryConfigured()
	return memory.RenderStatuslineFromStdin(rawStdin, useANSI)
}
func cliStatusline(args []string) int {
	ensureMemoryConfigured()
	return memory.CLIStatusline(args)
}
func redactDiagnosticSecrets(s string) string { return memory.RedactDiagnosticSecrets(s) }

func formatDoctorMarkdown(rep doctorReport) string {
	var b strings.Builder

	healthBadge := "正常"
	if !rep.SummaryOK {
		healthBadge = "需关注"
	}
	protoBadge := "未注册"
	if rep.ProtocolRegistered {
		protoBadge = "已注册"
	}

	b.WriteString("# OHLAO 助手 · 环境诊断报告（已脱敏）\n\n")
	b.WriteString("> 本报告已自动剥离所有 API Key 与敏感凭据，可安全粘贴用于技术排障。\n\n")

	b.WriteString("## 1. 基础环境概览\n\n")
	b.WriteString(fmt.Sprintf("- **诊断时间**: `%s`\n", memory.CleanSingleLineSegment(firstNonEmpty(rep.Timestamp, time.Now().Format(time.RFC3339)))))
	b.WriteString(fmt.Sprintf("- **助手版本**: `v%s` (`%s/%s`)\n", memory.CleanSingleLineSegment(firstNonEmpty(rep.Version, version)), memory.CleanSingleLineSegment(rep.OS), memory.CleanSingleLineSegment(rep.Arch)))
	b.WriteString(fmt.Sprintf("- **健康评分**: **%d / 100**（%s）\n", rep.Score, healthBadge))
	b.WriteString(fmt.Sprintf("- **当前节点**: `%s`\n", memory.CleanSingleLineSegment(firstNonEmpty(rep.ActiveEndpoint, "未配置"))))
	b.WriteString(fmt.Sprintf("- **%s:// 协议**: %s\n\n", deepLinkScheme, protoBadge))

	b.WriteString("## 2. 环境变量冲突与代理检查\n\n")
	if len(rep.EnvConflicts) == 0 && len(rep.ProxyWarnings) == 0 {
		b.WriteString("- 未发现会覆盖本地配置文件的环境变量冲突或异常代理。\n\n")
	} else {
		for _, c := range rep.EnvConflicts {
			sev := "WARN"
			if strings.EqualFold(c.Severity, "error") {
				sev = "ERROR"
			}
			valSafe := memory.CleanSingleLineSegment(c.ValueMask)
			if strings.Contains(strings.ToUpper(c.Var), "KEY") || strings.Contains(strings.ToUpper(c.Var), "TOKEN") {
				valSafe = memory.FormatSafeKeyBadge(c.ValueMask)
			}
			b.WriteString(fmt.Sprintf("- **[%s]** `%s=%s`（影响 %s）：%s\n",
				sev,
				memory.CleanSingleLineSegment(c.Var),
				valSafe,
				memory.CleanSingleLineSegment(c.Affects),
				memory.CleanSingleLineSegment(c.Advice),
			))
		}
		for _, pw := range rep.ProxyWarnings {
			b.WriteString(fmt.Sprintf("- **[PROXY]** %s\n", memory.CleanSingleLineSegment(pw)))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 3. 节点连通性与延迟\n\n")
	if len(rep.Nodes) == 0 {
		b.WriteString("- 暂无节点测速记录。\n\n")
	} else {
		b.WriteString("| 节点地址 | 状态 | 延迟 | HTTP 状态码 |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for _, n := range rep.Nodes {
			st := "FAIL"
			lat := "不可达"
			if n.OK {
				st = "OK"
				lat = fmt.Sprintf("%d ms", n.MS)
			}
			b.WriteString(fmt.Sprintf("| `%s` | %s | %s | %d |\n",
				memory.MDEscapeCell(n.URL), st, lat, n.Code))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 4. 主力 KEY 与计费状态\n\n")
	keyBadge := memory.FormatSafeKeyBadge(rep.PrimaryKeyMask)
	if rep.PrimaryBilling.Empty {
		b.WriteString("- **状态**: 尚未配置主力 KEY\n\n")
	} else if rep.PrimaryBilling.OK {
		cacheNote := ""
		if rep.PrimaryBilling.HasCacheStat {
			cacheNote = fmt.Sprintf(" · 今日缓存命中率 `%.1f%%`", rep.PrimaryBilling.CacheHitRate)
		}
		b.WriteString(fmt.Sprintf("- **主力凭证**: `%s`\n", keyBadge))
		b.WriteString(fmt.Sprintf("- **套餐与额度**: %s · %s %s%s\n\n",
			memory.CleanSingleLineSegment(firstNonEmpty(rep.PrimaryBilling.PlanName, "标准通道")),
			memory.CleanSingleLineSegment(rep.PrimaryBilling.Primary),
			memory.CleanSingleLineSegment(rep.PrimaryBilling.Detail),
			cacheNote,
		))
	} else {
		b.WriteString(fmt.Sprintf("- **主力凭证**: `%s`\n", keyBadge))
		b.WriteString(fmt.Sprintf("- **异常信息**: %s\n\n", memory.CleanSingleLineSegment(firstNonEmpty(rep.PrimaryBilling.Error, "查询失败"))))
	}

	b.WriteString("## 5. 8 端接入矩阵\n\n")
	if len(rep.Platforms) == 0 {
		b.WriteString("- 暂无客户端检测数据。\n")
	} else {
		b.WriteString("| 客户端 | 安装状态 | 通道状态 | 模式 | 绑定凭证 | 详情 |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
		for _, p := range rep.Platforms {
			inst := "未安装"
			if p.Installed {
				inst = "已安装"
			}
			cfgSt := "未接管"
			if p.Configured {
				cfgSt = "已接管"
			}
			b.WriteString(fmt.Sprintf("| %s | %s | %s | `%s` | `%s` | %s |\n",
				memory.MDEscapeCell(p.Name),
				inst,
				cfgSt,
				memory.MDEscapeCell(firstNonEmpty(p.Mode, "-")),
				memory.MDEscapeCell(memory.FormatSafeKeyBadge(p.EffectiveKeyMask)),
				memory.MDEscapeCell(firstNonEmpty(p.Detail, "-")),
			))
		}
	}

	return memory.RedactDiagnosticSecrets(b.String())
}
