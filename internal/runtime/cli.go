package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// ---------- 1. 环境体检 Doctor ----------

type doctorEnvConflict struct {
	Var       string `json:"var"`
	ValueMask string `json:"valueMask"`
	Affects   string `json:"affects"`
	Severity  string `json:"severity"` // "error" | "warn"
	Advice    string `json:"advice"`
	CanFixWin bool   `json:"canFixWin"`
}

type doctorReport struct {
	Timestamp          string              `json:"timestamp"`
	OS                 string              `json:"os"`
	Arch               string              `json:"arch"`
	Version            string              `json:"version"`
	ActiveEndpoint     string              `json:"activeEndpoint"`
	ProtocolRegistered bool                `json:"protocolRegistered"`
	EnvConflicts       []doctorEnvConflict `json:"envConflicts"`
	ProxyWarnings      []string            `json:"proxyWarnings"`
	Nodes              []nodeResult        `json:"nodes"`
	PrimaryKeyMask     string              `json:"primaryKeyMask"`
	PrimaryBilling     billingSummary      `json:"primaryBilling"`
	Platforms          []platformState     `json:"platforms"`
	SummaryOK          bool                `json:"summaryOk"`
	Score              int                 `json:"score"`
}

var trackedConflictEnvs = []struct {
	name     string
	affects  string
	isSecret bool
	severity string
	advice   string
}{
	{"ANTHROPIC_BASE_URL", "Claude Code", false, "error", "环境变量会覆盖 ~/.claude/settings.json，导致助手配置不生效"},
	{"ANTHROPIC_AUTH_TOKEN", "Claude Code", true, "error", "环境变量会覆盖 ~/.claude/settings.json 中的中转 KEY"},
	{"ANTHROPIC_API_KEY", "Claude Code", true, "error", "与 ANTHROPIC_AUTH_TOKEN 冲突，会导致 Claude Code 报 401/Auth conflict"},
	{"OPENAI_BASE_URL", "Codex / OpenCode", false, "error", "环境变量可能覆盖 config.toml 中的 OHLAO 节点地址"},
	{"OPENAI_API_KEY", "Codex / OpenCode", true, "warn", "若指向官方或旧中转 KEY，可能覆盖本地配置文件"},
	{"GEMINI_API_KEY", "Gemini CLI", true, "warn", "环境变量优先级高于 ~/.gemini/.env"},
	{"GOOGLE_GEMINI_BASE_URL", "Gemini CLI", false, "warn", "环境变量会覆盖 ~/.gemini/.env 中的节点"},
}

var proxyAuthURIRe = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/\s"@]*:[^/\s"@]+@`)

func maskProxyEnvValue(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if u, err := neturl.Parse(s); err == nil && u != nil && u.User != nil {
		u.User = nil
		rebuilt := u.String()
		if idx := strings.Index(rebuilt, "://"); idx > 0 {
			s = rebuilt[:idx+3] + "***@" + rebuilt[idx+3:]
		} else {
			s = rebuilt
		}
	}
	s = proxyAuthURIRe.ReplaceAllString(s, "${1}***@")
	s = redactSecrets(s)
	return maskEnvValue(s, false)
}

func maskEnvValue(v string, isSecret bool) string {
	v = strings.TrimSpace(v)
	if isSecret {
		return maskKey(v)
	}
	if len(v) > 64 {
		return v[:61] + "..."
	}
	return v
}

func scanEnvConflicts() ([]doctorEnvConflict, []string) {
	conflicts := make([]doctorEnvConflict, 0)
	for _, spec := range trackedConflictEnvs {
		val := strings.TrimSpace(os.Getenv(spec.name))
		if val == "" {
			continue
		}
		// 若值本身已指向 OHLAO 节点，则降级为提示而非报错
		sev := spec.severity
		adv := spec.advice
		if !spec.isSecret && isOHLAOURL(val) {
			sev = "warn"
			adv = "环境变量当前已指向 OHLAO，若需自由切换节点建议移除该全局覆盖"
		}
		conflicts = append(conflicts, doctorEnvConflict{
			Var:       spec.name,
			ValueMask: maskEnvValue(val, spec.isSecret),
			Affects:   spec.affects,
			Severity:  sev,
			Advice:    adv,
			CanFixWin: runtime.GOOS == "windows",
		})
	}

	proxyWarnings := make([]string, 0)
	for _, pvar := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy"} {
		v := strings.TrimSpace(os.Getenv(pvar))
		if v == "" {
			continue
		}
		lv := strings.ToLower(v)
		maskedProxy := maskProxyEnvValue(v)
		if strings.Contains(lv, "127.0.0.1") || strings.Contains(lv, "localhost") {
			proxyWarnings = append(proxyWarnings, fmt.Sprintf("检测到本地代理 %s=%s：如遇 Prompt Cache 命中率偏低或流式卡顿，请确认代理未篡改请求头/超时断流，或在 NO_PROXY 中放行 ohlaoai.com", pvar, maskedProxy))
		} else {
			proxyWarnings = append(proxyWarnings, fmt.Sprintf("检测到系统代理 %s=%s", pvar, maskedProxy))
		}
	}
	return conflicts, proxyWarnings
}

func runDoctor() doctorReport {
	setMu.Lock()
	eps := append([]string{}, cfg.Endpoints...)
	setMu.Unlock()
	ep := activeEndpoint()
	if len(eps) == 0 && ep != "" {
		eps = []string{ep}
	}
	conflicts, proxyWarns := scanEnvConflicts()
	nodes := probeNodes(eps, true)
	key := currentKey()
	bill := fetchKeyBilling(ep, key)
	plats := collectPlatformsState()

	score := 100
	hasErrConflict := false
	for _, c := range conflicts {
		if c.Severity == "error" {
			score -= 20
			hasErrConflict = true
		} else {
			score -= 6
		}
	}
	anyNodeOK := false
	for _, n := range nodes {
		if n.OK {
			anyNodeOK = true
			break
		}
	}
	if !anyNodeOK {
		score -= 35
	}
	if bill.Empty {
		score -= 15
	} else if !bill.OK || bill.NeedsTopup {
		score -= 20
	}
	if len(proxyWarns) > 0 {
		score -= 5
	}
	if score < 0 {
		score = 0
	}

	return doctorReport{
		Timestamp:          time.Now().Format(time.RFC3339),
		OS:                 runtime.GOOS,
		Arch:               runtime.GOARCH,
		Version:            version,
		ActiveEndpoint:     ep,
		ProtocolRegistered: isDeepLinkProtocolRegistered(),
		EnvConflicts:       conflicts,
		ProxyWarnings:      proxyWarns,
		Nodes:              nodes,
		PrimaryKeyMask:     maskKey(key),
		PrimaryBilling:     bill,
		Platforms:          plats,
		SummaryOK:          !hasErrConflict && anyNodeOK && (bill.OK || bill.Empty),
		Score:              score,
	}
}

func apiDoctor(w http.ResponseWriter, r *http.Request) {
	rep := runDoctor()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(rep)
}

func apiDoctorFixEnv(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Vars []string `json:"vars"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	allowed := map[string]bool{}
	for _, s := range trackedConflictEnvs {
		allowed[s.name] = true
	}
	var fixed []string
	var errs []string
	for _, name := range body.Vars {
		name = strings.TrimSpace(name)
		if !allowed[name] {
			errs = append(errs, "拒绝修改白名单外变量: "+name)
			continue
		}
		if err := removeUserEnvVarWindows(name); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		fixed = append(fixed, name)
	}
	if len(fixed) > 0 {
		emit("已清理冲突用户环境变量: "+strings.Join(fixed, ", ")+"（新开终端即生效）", "ok")
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":     len(errs) == 0,
		"fixed":  fixed,
		"errors": errs,
	})
}

// ---------- 2. 场景化一键 Profile（省钱 / 稳定 / 极速） ----------

type scenarioProfile struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Badge       string            `json:"badge"`
	Desc        string            `json:"desc"`
	Hint        string            `json:"hint"`
	Keywords    []string          `json:"keywords"`
	AuxKeywords []string          `json:"auxKeywords,omitempty"`
	ModelHints  map[string]string `json:"modelHints"`
}

var scenarioProfiles = []scenarioProfile{
	{
		ID:         "budget",
		Name:       "省钱特惠",
		Badge:      "0.045× 优先",
		Desc:       "优先绑定含「特惠 / 省钱 / 0.045 / 股东 / budget」标签的 KEY，高频辅助与日常编码最省成本",
		Hint:       "适合高频轻量对话、批量脚本与预算敏感场景",
		Keywords:   []string{"特惠", "省钱", "0.045", "0.05", "budget", "eco", "股东", "低价"},
		ModelHints: map[string]string{"codex": "gpt-6.1-sol"},
	},
	{
		ID:          "stable",
		Name:        "均衡稳定",
		Badge:       "0.06× 主力",
		Desc:        "主对话绑定「标准 / 稳定 / Plus / Pro / 0.06」标签 KEY，Claude 轻量化槽位（Haiku/SmallFast）自动复用特惠 KEY",
		Hint:        "日常主力开发推荐，缓存命中与稳定性最均衡",
		Keywords:    []string{"标准", "稳定", "0.06", "plus", "stable", "主力", "默认"},
		AuxKeywords: []string{"特惠", "省钱", "0.045", "budget"},
		ModelHints:  map[string]string{"codex": "gpt-6.1-sol"},
	},
	{
		ID:         "fast",
		Name:       "高优分组",
		Badge:      "0.12×~0.19× 高优",
		Desc:       "优先绑定含「Fast / Ultra / ProMax / 高优 / 0.12 / 0.19」标签的 KEY，适合深度重构与长上下文任务",
		Hint:       "适合复杂工程重构与长上下文推理（按所选分组实际倍率计费）",
		Keywords:   []string{"ultrafast", "ultra", "promax", "0.19", "fast", "极速", "高优", "0.12", "pro"},
		ModelHints: map[string]string{"codex": "gpt-6.3-astra"},
	},
}

func matchKeyByKeywords(keys []keyEntry, kws []string) (keyEntry, bool) {
	for _, kw := range kws {
		lkw := strings.ToLower(strings.TrimSpace(kw))
		if lkw == "" {
			continue
		}
		for _, k := range keys {
			if strings.Contains(strings.ToLower(k.Label), lkw) {
				return k, true
			}
		}
	}
	return keyEntry{}, false
}

func applyScenarioProfile(profileID string, overrideKeyID string, syncNow bool) (map[string]any, error) {
	var prof *scenarioProfile
	for i := range scenarioProfiles {
		if strings.EqualFold(scenarioProfiles[i].ID, strings.TrimSpace(profileID)) {
			prof = &scenarioProfiles[i]
			break
		}
	}
	if prof == nil {
		return nil, fmt.Errorf("未知场景预设: %s", profileID)
	}

	setMu.Lock()
	keys := append([]keyEntry{}, cfg.Keys...)
	curID := cfg.CurrentID
	setMu.Unlock()

	if len(keys) == 0 {
		return nil, fmt.Errorf("尚未添加任何 API KEY，请先添加 KEY 后再应用预设")
	}

	chosenID := strings.TrimSpace(overrideKeyID)
	chosenLabel := ""
	matchedByKeyword := false
	if chosenID != "" {
		if k, ok := findKeyByID(chosenID); ok {
			chosenLabel = k.Label
		} else {
			return nil, fmt.Errorf("指定的 KEY 不存在")
		}
	} else if k, ok := matchKeyByKeywords(keys, prof.Keywords); ok {
		chosenID = k.ID
		chosenLabel = k.Label
		matchedByKeyword = true
	} else {
		chosenID = curID
		if chosenID == "" {
			chosenID = keys[0].ID
		}
		if k, ok := findKeyByID(chosenID); ok {
			chosenLabel = k.Label
		}
	}

	setMu.Lock()
	cfg.CurrentID = chosenID
	if cfg.PlatformKeys == nil {
		cfg.PlatformKeys = map[string]string{}
	}
	if cfg.PlatformModels == nil {
		cfg.PlatformModels = map[string]string{}
	}
	// 所有核心编码端统一切换至该场景主 KEY
	for _, pid := range []string{"antigravity", "claude", "codex", "gemini", "opencode", "pi"} {
		cfg.PlatformKeys[pid] = chosenID
	}
	for pid, m := range prof.ModelHints {
		if strings.TrimSpace(cfg.PlatformModels[pid]) == "" {
			cfg.PlatformModels[pid] = m
		}
	}
	setMu.Unlock()
	saveSettings()

	synced := []string{}
	syncErrs := []string{}
	if syncNow {
		ep := activeEndpoint()
		for _, meta := range platformRegistry {
			if meta.ID == "magpie" || platformMode(meta.ID) != "gateway" {
				continue
			}
			installed := meta.ID == "antigravity" && resolveDir() != "" || meta.ID != "antigravity" && detectPlatformInstalled(meta.ID)
			if !installed {
				continue
			}
			entry, hasKey := resolvePlatformKeyEntry(meta.ID)
			if !hasKey || strings.TrimSpace(entry.Key) == "" {
				continue
			}
			if meta.ID == "antigravity" {
				if dir := resolveDir(); dir != "" {
					if _, err := writeGatewayConfig(dir, ep, entry.Key); err == nil {
						synced = append(synced, meta.Name)
					} else {
						syncErrs = append(syncErrs, meta.Name+": "+err.Error())
					}
				}
				continue
			}
			var models []string
			if meta.ID == "opencode" || meta.ID == "pi" {
				models = fetchGatewayModels(ep, entry.Key)
			}
			if err := applyNonAGPlatform(meta.ID, ep, entry.Key, entry.Label, platformProto(meta.ID), models); err != nil {
				syncErrs = append(syncErrs, meta.Name+": "+err.Error())
			} else {
				synced = append(synced, meta.Name)
			}
		}
	}

	msg := fmt.Sprintf("已切换至「%s」预设（主 KEY：%s）", prof.Name, firstNonEmpty(chosenLabel, chosenID))
	if len(synced) > 0 {
		msg += "，已同步 " + strings.Join(synced, " / ")
	}
	emit(msg, "ok")

	return map[string]any{
		"ok":               len(syncErrs) == 0,
		"profile":          prof.ID,
		"profileName":      prof.Name,
		"keyId":            chosenID,
		"keyLabel":         chosenLabel,
		"matchedByKeyword": matchedByKeyword,
		"synced":           synced,
		"errors":           syncErrs,
	}, nil
}

func apiProfiles(w http.ResponseWriter, r *http.Request) {
	setMu.Lock()
	keys := append([]keyEntry{}, cfg.Keys...)
	setMu.Unlock()
	type item struct {
		scenarioProfile
		MatchedKeyID    string `json:"matchedKeyId,omitempty"`
		MatchedKeyLabel string `json:"matchedKeyLabel,omitempty"`
	}
	out := make([]item, 0, len(scenarioProfiles))
	for _, p := range scenarioProfiles {
		it := item{scenarioProfile: p}
		if k, ok := matchKeyByKeywords(keys, p.Keywords); ok {
			it.MatchedKeyID = k.ID
			it.MatchedKeyLabel = k.Label
		}
		out = append(out, it)
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"profiles": out})
}

func apiProfileApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProfileID string `json:"profileId"`
		KeyID     string `json:"keyId"`
		SyncNow   *bool  `json:"syncNow"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	syncNow := true
	if body.SyncNow != nil {
		syncNow = *body.SyncNow
	}
	res, err := applyScenarioProfile(body.ProfileID, body.KeyID, syncNow)
	w.Header().Set("content-type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(res)
}

// ---------- 3. 单二进制内置 CLI 调度器 ----------

// tryRunCLI 检查命令行参数：
// - 若为 <scheme>://... 深链（scheme 由 edition 配置），返回 (false, uri) 交由 GUI/单实例转发流程处理；
// - 若命中子命令（doctor/quota/nodes/keys/connect/profile/claude/codex/gemini/opencode/pi/help/version），直接执行并退出返回 (true, "")。
func tryRunCLI(args []string) (handled bool, deeplinkURI string) {
	if len(args) <= 1 {
		return false, ""
	}
	first := strings.TrimSpace(args[1])
	if strings.HasPrefix(strings.ToLower(first), deepLinkScheme+"://") {
		return false, first
	}
	cmd := strings.ToLower(first)
	rest := args[2:]
	isKnownCLI := false
	switch cmd {
	case "doctor", "check", "quota", "balance", "usage", "nodes", "ping", "keys",
		"connect", "import", "profile", "statusline", "guard", "banner", "notify",
		"skin", "skins", "install", "bootstrap", "launch", "open", "hello", "hello-test",
		"tidy", "--preview-serve", "preview-serve", "--sidecar-serve", "sidecar-serve",
		"claude", "codex", "gemini", "opencode", "pi", "openclaw", "droid", "qwen", "codebuddy", "kimi", "aider", "dsh",
		"version", "-v", "--version", "help", "-h", "--help":
		isKnownCLI = true
	}
	if !isKnownCLI {
		return false, ""
	}
	cleanupConsole := attachParentConsoleForCLI()
	exitCLI := func(code int) {
		cleanupConsole()
		os.Exit(code)
	}
	switch cmd {
	case "doctor", "check":
		exitCLI(cliDoctor(rest))
	case "quota", "balance", "usage":
		exitCLI(cliQuota(rest))
	case "nodes", "ping":
		exitCLI(cliNodes(rest))
	case "keys":
		exitCLI(cliKeys(rest))
	case "connect", "import":
		exitCLI(cliConnect(rest))
	case "profile":
		exitCLI(cliProfile(rest))
	case "statusline":
		exitCLI(cliStatusline(rest))
	case "guard":
		exitCLI(cliGuard(rest))
	case "banner":
		exitCLI(cliBanner(rest))
	case "notify":
		exitCLI(cliNotify(rest))
	case "skin", "skins":
		exitCLI(cliSkin(rest))
	case "install", "bootstrap":
		RegisterBootstrapPlatformHooks(ConfigureSinglePlatformDefault, DetectPlatformExecutable)
		exitCLI(cliBootstrapInstall(rest))
	case "launch", "open":
		RegisterBootstrapPlatformHooks(ConfigureSinglePlatformDefault, DetectPlatformExecutable)
		exitCLI(cliBootstrapLaunch(rest))
	case "hello", "hello-test":
		exitCLI(cliBootstrapHello(rest))
	case "tidy":
		RegisterBootstrapPlatformHooks(ConfigureSinglePlatformDefault, DetectPlatformExecutable)
		exitCLI(cliTidy(rest))
	case "--preview-serve", "preview-serve":
		exitCLI(cliPreviewServe(rest))
	case "--sidecar-serve", "sidecar-serve":
		exitCLI(cliSidecarServe(rest))
	case "claude", "codex", "gemini", "opencode", "pi", "openclaw", "droid", "qwen", "codebuddy", "kimi", "aider", "dsh":
		exitCLI(cliLaunchIsolatedAgent(cmd, rest))
	case "version", "-v", "--version":
		fmt.Printf("%s %s (%s/%s)\n", cliBinaryName, version, runtime.GOOS, runtime.GOARCH)
		exitCLI(0)
	case "help", "-h", "--help":
		printCLIHelp()
		exitCLI(0)
	}
	return false, ""
}

func printCLIHelp() {
	help := fmt.Sprintf(`OHLAO 助手 CLI (`+version+`) — 多端统一直连中转站与诊断工具

用法:
  ohlao                          启动图形界面与系统托盘快捷面板
  ohlao install <appId|--list> [--no-config]
                                 零命令行一键下载安装客户端（自动补齐便携 Node v22 并在有默认 KEY 时配通通道）
  ohlao launch <appId> [--dir 路径]
                                 一键打开桌面客户端或在指定工作目录拉起终端编程智能体开始对话
  ohlao hello [--model 模型] [--json]
                                 发送测试消息检查当前 OHLAO 线路与 KEY 连通性
  ohlao tidy [--apply] [--json]  盘点统一工作目录与多软件配置状态，或一键对齐默认密钥并清理安装包缓存
  ohlao --sidecar-serve          正式 sidecar 模式（桌面壳守护：stdout 报 URL、stdin EOF 自退、日志落数据目录）
  ohlao doctor [--fix] [--dry-run] [--json|--markdown]
                                 全面诊断 %d 端环境冲突、代理、节点 RTT，或修复常见配置故障
  ohlao quota [--key 名称] [--json]  查询已保存 KEY 的实时余额、套餐与到期信息
  ohlao statusline [--plain]     输出终端实时彩色状态栏（<10ms 30s 缓存，供 Claude Code statusLine 调用）
  ohlao banner [--style 样式] [--hero 角色] [--plain]
                                 输出终端彩色欢迎横幅（跟随当前 DIY 主题与 6 人天团选角）
  ohlao notify <event> [title] [detail]
                                 触发零黑框原生提示音与独立桌宠 SSE 事件联动桥
  ohlao skin [packId|suiteId|remove|--list|--restore] [--scope=...] [--target=...] [--electron]
                                 按模块勾选或成套同步主题/桌面背景/启动动画/光标字体，或一键无损还原
  ohlao nodes [--json]           实时测速全部 OHLAO 官方节点（ohlaoai.com）
  ohlao keys                     列出本地加密凭证池中已保存的 KEY（脱敏）
  ohlao connect <SCHEME://...> [-y]   在终端确认并预填 SCHEME://connect 连接链接（链接不带 Key，Key 取自保险库或终端填写）
  ohlao profile <budget|stable|fast> 切换省钱 / 稳定 / 高优分组预设并同步已安装客户端
  ohlao profile export [--out 文件] [--uri]
                                 导出无密钥开发环境配置模板 (.ohlao-profile.json) 或深链
  ohlao profile import <文件|URL|SCHEME://...> [--dry-run] [-y]
                                 预览或导入无密钥开发环境配置模板（自动创建本地配置备份）
  ohlao <claude|codex|gemini|opencode|openclaw|droid|qwen|codebuddy|kimi|aider|dsh|pi> [--key 名称|ID] [--model 模型] [-- 参数...]
                                 会话级环境变量隔离启动指定 Agent，不污染全局配置文件\n`, len(platformRegistry))
	fmt.Print(strings.ReplaceAll(help, "SCHEME", deepLinkScheme))
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func cliDoctor(args []string) int {
	loadSettings()
	if hasFlag(args, "--fix") {
		return runDoctorFixCLI(hasFlag(args, "--dry-run"), hasFlag(args, "--json"))
	}
	rep := runDoctor()
	if hasFlag(args, "--json") {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		if rep.SummaryOK {
			return 0
		}
		return 1
	}
	if hasFlag(args, "--markdown") || hasFlag(args, "-md") {
		out := formatDoctorMarkdown(rep)
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		fmt.Print(out)
		if rep.SummaryOK {
			return 0
		}
		return 1
	}

	fmt.Printf("OHLAO Doctor v%s (%s/%s) — 健康分: %d/100\n", rep.Version, rep.OS, rep.Arch, rep.Score)
	fmt.Printf("当前节点: %s | %s:// 协议: %v\n", rep.ActiveEndpoint, deepLinkScheme, rep.ProtocolRegistered)
	fmt.Println("\n[1] 环境变量冲突检查")
	if len(rep.EnvConflicts) == 0 {
		fmt.Println("  OK  未发现会覆盖配置文件的环境变量冲突")
	} else {
		for _, c := range rep.EnvConflicts {
			tag := "WARN"
			if c.Severity == "error" {
				tag = "ERR "
			}
			fmt.Printf("  %s %s=%s (影响 %s) — %s\n", tag, c.Var, c.ValueMask, c.Affects, c.Advice)
		}
	}
	for _, pw := range rep.ProxyWarnings {
		fmt.Printf("  INFO %s\n", pw)
	}

	fmt.Println("\n[2] 节点连通性与延迟")
	for _, n := range rep.Nodes {
		if n.OK {
			fmt.Printf("  OK   %-32s %4dms\n", n.URL, n.MS)
		} else {
			fmt.Printf("  FAIL %-32s 不可达\n", n.URL)
		}
	}

	fmt.Println("\n[3] 主力 KEY 状态")
	if rep.PrimaryBilling.Empty {
		fmt.Println("  WARN 尚未配置主力 KEY")
	} else if rep.PrimaryBilling.OK {
		fmt.Printf("  OK   %s | %s | %s %s\n", rep.PrimaryKeyMask, rep.PrimaryBilling.PlanName, rep.PrimaryBilling.Primary, rep.PrimaryBilling.Detail)
	} else {
		fmt.Printf("  ERR  %s | %s\n", rep.PrimaryKeyMask, rep.PrimaryBilling.Error)
	}

	fmt.Printf("\n[4] %d 端接入状态\n", len(rep.Platforms))
	for _, p := range rep.Platforms {
		inst := "未装"
		if p.Installed {
			inst = "已装"
		}
		cfgSt := "未接管"
		if p.Configured {
			cfgSt = "已接管"
		}
		fmt.Printf("  %-12s [%s / %-3s] 模式=%-7s KEY=%s  %s\n", p.Name, inst, cfgSt, p.Mode, firstNonEmpty(p.EffectiveKeyMask, "未配置"), p.Detail)
	}

	if rep.SummaryOK {
		return 0
	}
	return 1
}

func cliQuota(args []string) int {
	loadSettings()
	filter := ""
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--json":
			asJSON = true
		case "--key", "-k":
			if i+1 < len(args) {
				i++
				filter = strings.TrimSpace(args[i])
			}
		}
	}
	ep := activeEndpoint()
	setMu.Lock()
	keys := append([]keyEntry{}, cfg.Keys...)
	curID := cfg.CurrentID
	setMu.Unlock()

	type row struct {
		ID      string         `json:"id"`
		Label   string         `json:"label"`
		Mask    string         `json:"mask"`
		Current bool           `json:"current"`
		Billing billingSummary `json:"billing"`
	}
	rows := make([]row, 0, len(keys))
	for _, k := range keys {
		if filter != "" && !strings.EqualFold(k.ID, filter) && !strings.Contains(strings.ToLower(k.Label), strings.ToLower(filter)) {
			continue
		}
		rows = append(rows, row{
			ID:      k.ID,
			Label:   firstNonEmpty(k.Label, k.ID),
			Mask:    maskKey(k.Key),
			Current: k.ID == curID,
			Billing: fetchKeyBilling(ep, k.Key),
		})
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"endpoint": ep, "keys": rows})
		return 0
	}
	fmt.Printf("OHLAO 实时额度查询（节点: %s）\n", ep)
	if len(rows) == 0 {
		fmt.Printf("  暂无匹配的 KEY。可通过桌面端添加，或用 `%s connect %s://connect?...` 预填后填写。\n", cliBinaryName, deepLinkScheme)
		return 1
	}
	for _, r := range rows {
		mark := " "
		if r.Current {
			mark = "*"
		}
		if r.Billing.OK {
			cacheStr := ""
			if r.Billing.HasCacheStat {
				cacheStr = fmt.Sprintf(" | 今日缓存 %.1f%%", r.Billing.CacheHitRate)
			}
			fmt.Printf(" %s %-14s (%s) | %-8s | %s %s%s\n", mark, r.Label, r.Mask, r.Billing.PlanName, r.Billing.Primary, r.Billing.Detail, cacheStr)
		} else {
			fmt.Printf(" %s %-14s (%s) | ERR: %s\n", mark, r.Label, r.Mask, r.Billing.Error)
		}
	}
	return 0
}

func cliNodes(args []string) int {
	loadSettings()
	setMu.Lock()
	eps := append([]string{}, cfg.Endpoints...)
	setMu.Unlock()
	res := probeNodes(eps, true)
	if hasFlag(args, "--json") {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
		return 0
	}
	fmt.Println("OHLAO 节点实时测速:")
	for _, n := range res {
		if n.OK {
			fmt.Printf("  OK   %-32s %4dms\n", n.URL, n.MS)
		} else {
			fmt.Printf("  FAIL %-32s 不可达\n", n.URL)
		}
	}
	return 0
}

func cliKeys(_ []string) int {
	loadSettings()
	setMu.Lock()
	keys := append([]keyEntry{}, cfg.Keys...)
	curID := cfg.CurrentID
	setMu.Unlock()
	if len(keys) == 0 {
		fmt.Println("本地凭证池为空。")
		return 0
	}
	for _, k := range keys {
		mark := " "
		if k.ID == curID {
			mark = "*"
		}
		fmt.Printf(" %s %-16s %-16s %s\n", mark, k.ID, firstNonEmpty(k.Label, "(未命名)"), maskKey(k.Key))
	}
	return 0
}

func cliConnect(args []string) int {
	loadSettings()
	rawURI := ""
	yes := false
	for _, a := range args {
		if a == "-y" || a == "--yes" {
			yes = true
		} else if rawURI == "" {
			rawURI = a
		}
	}
	p, err := parseOhlaoConnectURI(rawURI)
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		return 1
	}
	keyDesc := p.KeyMask + "（取自本地保险库）"
	if p.NeedsKeyInput {
		keyDesc = "保险库无匹配凭证，确认时需手动填写（链接本身不带 Key）"
	}
	fmt.Printf("准备确认连接预填:\n  标签: %s\n  KEY : %s\n  节点: %s (%s)\n  目标: %s\n",
		p.Label, keyDesc, p.Endpoint, p.TrustNote, firstNonEmpty(strings.Join(p.Apps, ", "), "仅保存至凭证池"))
	if p.NeedsKeyInput {
		if yes {
			fmt.Fprintln(os.Stderr, "错误: 保险库无匹配 KEY 且 -y 模式无法填写；请先在桌面端添加 KEY，或去掉 -y 在终端填写。")
			return 1
		}
		fmt.Print("请输入 API Key（仅本次确认使用，确认后存入加密保险库）: ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		entered := strings.TrimSpace(line)
		if err := deeplinkValidateUserKey(entered); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			return 1
		}
		p.Key = entered
		p.NeedsKeyInput = false
	}
	if !yes {
		fmt.Print("确认导入？[y/N]: ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Println("已取消。")
			return 1
		}
	}
	if !p.Trusted && !yes {
		fmt.Print("警告：该节点不在 OHLAO 官方白名单内，确定信任并导入？[y/N]: ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Println("已取消。")
			return 1
		}
	}
	_, applied, errs := applyConfirmedConnect(p, p.Apps, true, p.Trusted)
	fmt.Printf("导入完成！已同步客户端: %s\n", firstNonEmpty(strings.Join(applied, ", "), "无"))
	for _, e := range errs {
		fmt.Fprintf(os.Stderr, "警告: %s\n", e)
	}
	if len(errs) > 0 {
		return 1
	}
	return 0
}

func cliProfile(args []string) int {
	loadSettings()
	if len(args) == 0 {
		fmt.Println("可用预设: budget（省钱特惠） | stable（均衡稳定） | fast（高优分组） | export | import | undo")
		return 0
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "export":
		var outPath, name, desc string
		onlyURI := false
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "--out", "-o":
				if i+1 < len(args) {
					i++
					outPath = strings.TrimSpace(args[i])
				}
			case "--name":
				if i+1 < len(args) {
					i++
					name = strings.TrimSpace(args[i])
				}
			case "--desc", "--description":
				if i+1 < len(args) {
					i++
					desc = strings.TrimSpace(args[i])
				}
			case "--uri":
				onlyURI = true
			}
		}
		prof, rawJSON, err := buildExportProfileBundle(name, desc)
		if err != nil {
			fmt.Fprintf(os.Stderr, "导出失败: %v\n", err)
			return 1
		}
		if onlyURI {
			compactJSON, cerr := json.Marshal(prof)
			if cerr != nil {
				fmt.Fprintf(os.Stderr, "序列化失败: %v\n", cerr)
				return 1
			}
			fmt.Println(buildDeepLinkURI("import-profile", neturl.Values{"data": {base64.RawURLEncoding.EncodeToString(compactJSON)}}))
			return 0
		}
		if outPath != "" {
			if err := atomicWriteFile(outPath, rawJSON, 0o600); err != nil {
				fmt.Fprintf(os.Stderr, "写入文件失败: %v\n", err)
				return 1
			}
			fmt.Fprintf(os.Stderr, "✓ 已导出零密钥配置快照至 %s\n", outPath)
			return 0
		}
		fmt.Println(string(rawJSON))
		return 0

	case "import":
		var src string
		dryRun := false
		yes := false
		asJSON := false
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "--dry-run":
				dryRun = true
			case "-y", "--yes":
				yes = true
			case "--json":
				asJSON = true
			default:
				if !strings.HasPrefix(args[i], "-") && src == "" {
					src = strings.TrimSpace(args[i])
				}
			}
		}
		if src == "" {
			fmt.Fprintf(os.Stderr, "用法: %s profile import <文件路径 | https://... | %s://import-profile?...> [--dry-run] [-y]\n", cliBinaryName, deepLinkScheme)
			return 1
		}
		var reqBytes []byte
		lsrc := strings.ToLower(src)
		if strings.HasPrefix(lsrc, deepLinkScheme+"://") {
			reqBytes, _ = json.Marshal(map[string]any{"uri": src, "dryRun": dryRun})
		} else if strings.HasPrefix(lsrc, "https://") || strings.HasPrefix(lsrc, "http://") {
			reqBytes, _ = json.Marshal(map[string]any{"url": src, "dryRun": dryRun})
		} else {
			fileBytes, ferr := os.ReadFile(src)
			if ferr != nil {
				fmt.Fprintf(os.Stderr, "读取快照文件失败: %v\n", ferr)
				return 1
			}
			reqBytes = fileBytes
		}
		prof, _, perr := resolveIncomingProfileBytes(reqBytes)
		if perr != nil {
			fmt.Fprintf(os.Stderr, "校验配置快照失败: %v\n", perr)
			return 1
		}
		diffs, mcpChecklist := computeProfileImportDiff(prof)
		if dryRun {
			if asJSON {
				b, _ := json.MarshalIndent(map[string]any{
					"ok":           true,
					"dryRun":       true,
					"profileName":  prof.Name,
					"changeCount":  len(diffs),
					"diff":         diffs,
					"mcpChecklist": mcpChecklist,
				}, "", "  ")
				fmt.Println(string(b))
				return 0
			}
			fmt.Printf("[预览] 配置快照「%s」共 %d 项变更（零密钥安全校验通过）:\n", prof.Name, len(diffs))
			for _, d := range diffs {
				fmt.Printf("  - [%s] %s: %s -> %s\n", d.Section, d.Field, d.Before, d.After)
			}
			return 0
		}
		if !yes {
			fmt.Printf("准备导入配置快照「%s」（共 %d 项变更，将自动创建配置备份）。确认应用？[y/N]: ", prof.Name, len(diffs))
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			ans := strings.ToLower(strings.TrimSpace(line))
			if ans != "y" && ans != "yes" {
				fmt.Println("已取消。")
				return 1
			}
		}
		applied, snapID, undoTok, aerr := applySharedProfileNow(prof)
		if aerr != nil {
			fmt.Fprintf(os.Stderr, "应用快照失败: %v\n", aerr)
			return 1
		}
		if asJSON {
			b, _ := json.MarshalIndent(map[string]any{
				"ok":          true,
				"profileName": prof.Name,
				"applied":     applied,
				"snapshotId":  snapID,
				"undoToken":   undoTok,
			}, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		fmt.Printf("✓ 已应用配置快照「%s」（配置备份: %s | 撤销令牌: %s）\n", prof.Name, snapID, undoTok)
		return 0

	case "undo":
		tok := ""
		if len(args) > 1 {
			tok = strings.TrimSpace(args[1])
		}
		snapID, err := undoProfileImport(tok)
		if err != nil {
			fmt.Fprintf(os.Stderr, "撤销失败: %v\n", err)
			return 1
		}
		fmt.Printf("✓ 已撤销配置导入并恢复快照 %s\n", snapID)
		return 0
	}

	res, err := applyScenarioProfile(args[0], "", true)
	if err != nil {
		fmt.Fprintf(os.Stderr, "切换失败: %v\n", err)
		return 1
	}
	b, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(b))
	return 0
}

// buildIsolatedAgentEnv 构造指定 Agent 的会话级隔离环境变量，不触碰任何全局磁盘配置。
func buildIsolatedAgentEnv(baseEnv []string, agent, ep, apiKey, model string) []string {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	drop := map[string]bool{}
	set := map[string]string{}

	switch agent {
	case "claude":
		drop["ANTHROPIC_API_KEY"] = true
		set["ANTHROPIC_BASE_URL"] = ep
		set["ANTHROPIC_AUTH_TOKEN"] = apiKey
		if model != "" {
			set["ANTHROPIC_MODEL"] = model
		}
	case "codex":
		set["OPENAI_BASE_URL"] = ep + "/v1"
		set["OPENAI_API_KEY"] = apiKey
		if model != "" {
			set["OPENAI_MODEL"] = model
		}
	case "gemini":
		set["GOOGLE_GEMINI_BASE_URL"] = ep
		set["GEMINI_API_KEY"] = apiKey
		if model != "" {
			set["GEMINI_MODEL"] = model
		}
	default:
		set["OPENAI_BASE_URL"] = ep + "/v1"
		set["OPENAI_API_BASE"] = ep + "/v1"
		set["OPENAI_API_KEY"] = apiKey
		set["ANTHROPIC_BASE_URL"] = ep
		set["ANTHROPIC_AUTH_TOKEN"] = apiKey
		set["OHLAO_API_KEY"] = apiKey
		if m := strings.TrimSpace(model); m != "" {
			set["OPENAI_MODEL"] = m
			set["ANTHROPIC_MODEL"] = m
			if strings.EqualFold(agent, "aider") {
				set["AIDER_MODEL"] = normalizeAiderOpenAIModel(m)
			}
		}
	}

	out := make([]string, 0, len(baseEnv)+len(set))
	for _, kv := range baseEnv {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			out = append(out, kv)
			continue
		}
		k := kv[:idx]
		uk := strings.ToUpper(k)
		if drop[uk] {
			continue
		}
		if _, replaced := set[uk]; replaced {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range set {
		out = append(out, k+"="+v)
	}
	return out
}

func resolveKeyByHint(agent, keyHint string) (string, string, error) {
	setMu.Lock()
	keys := append([]keyEntry{}, cfg.Keys...)
	setMu.Unlock()
	if keyHint == "" {
		k := effectiveKeyForPlatform(agent)
		if k == "" {
			return "", "", fmt.Errorf("未配置可用的 API KEY，请先在桌面端添加或运行 `ohlao connect`")
		}
		return k, "当前绑定", nil
	}
	// 1. 直接允许传入 sk-... 明文仅用于临时会话
	if strings.HasPrefix(keyHint, "sk-") {
		return keyHint, maskKey(keyHint), nil
	}
	// 2. 精确 ID 或标签模糊匹配
	for _, k := range keys {
		if strings.EqualFold(k.ID, keyHint) || strings.EqualFold(k.Label, keyHint) {
			return k.Key, firstNonEmpty(k.Label, k.ID), nil
		}
	}
	lhint := strings.ToLower(keyHint)
	for _, k := range keys {
		if strings.Contains(strings.ToLower(k.Label), lhint) {
			return k.Key, firstNonEmpty(k.Label, k.ID), nil
		}
	}
	return "", "", fmt.Errorf("未在本地凭证池找到名为 %q 的 KEY", keyHint)
}

func cliLaunchIsolatedAgent(agent string, args []string) int {
	loadSettings()
	var keyHint, model, epOverride string
	var passArgs []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			passArgs = append(passArgs, args[i+1:]...)
			break
		}
		switch args[i] {
		case "--key", "-k":
			if i+1 < len(args) {
				i++
				keyHint = strings.TrimSpace(args[i])
			}
		case "--model", "-m":
			if i+1 < len(args) {
				i++
				model = strings.TrimSpace(args[i])
			}
		case "--endpoint", "-e":
			if i+1 < len(args) {
				i++
				epOverride = strings.TrimSpace(args[i])
			}
		default:
			passArgs = append(passArgs, args[i])
		}
	}

	ep := activeEndpoint()
	if epOverride != "" {
		if u, err := neturl.Parse(epOverride); err != nil || !strings.EqualFold(u.Scheme, "https") {
			fmt.Fprintf(os.Stderr, "节点地址必须为合法 HTTPS URL: %s\n", epOverride)
			return 1
		}
		ep = normalizeGatewayURL(epOverride)
	}
	apiKey, keyLabel, err := resolveKeyByHint(agent, keyHint)
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		return 1
	}

	binName := agent
	binPath, err := exec.LookPath(binName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "未在 PATH 中找到 %s，请先安装该 CLI 工具\n", binName)
		return 1
	}

	fmt.Fprintf(os.Stderr, "[OHLAO 隔离会话] 启动 %s | 节点=%s | KEY=%s（零修改全局配置）\n", agent, ep, keyLabel)
	cmd := exec.Command(binPath, passArgs...)
	cmd.Env = buildIsolatedAgentEnv(os.Environ(), agent, ep, apiKey, model)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "启动失败: %v\n", err)
		return 1
	}
	return 0
}

type cliCaptureWriter struct {
	hdr  http.Header
	body bytes.Buffer
	code int
}

func newCLICaptureWriter() *cliCaptureWriter {
	return &cliCaptureWriter{hdr: make(http.Header), code: http.StatusOK}
}

func (w *cliCaptureWriter) Header() http.Header         { return w.hdr }
func (w *cliCaptureWriter) WriteHeader(statusCode int)  { w.code = statusCode }
func (w *cliCaptureWriter) Write(p []byte) (int, error) { return w.body.Write(p) }

func normalizeBootstrapCLIAppID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "nisoo-desktop", "erdai":
		return "nisoo"
	case "cherry-studio":
		return "cherry"
	case "chatbox-ai":
		return "chatbox"
	case "ag":
		return "antigravity"
	case "cursor-ide":
		return "cursor"
	case "claude-code":
		return "claude"
	case "openai-codex":
		return "codex"
	case "gemini-cli":
		return "gemini"
	case "opencode-ai":
		return "opencode"
	case "pi-coding-agent":
		return "pi"
	case "node":
		return "nodejs"
	default:
		return s
	}
}

func cliBootstrapInstall(args []string) int {
	loadSettings()
	ensureDefaultBootstrapHooks()

	autoCfg := true
	listOnly := false
	asJSON := false
	targetID := ""
	for _, a := range args {
		switch strings.TrimSpace(a) {
		case "--list", "-l":
			listOnly = true
		case "--no-config":
			autoCfg = false
		case "--json":
			asJSON = true
		default:
			if !strings.HasPrefix(a, "-") && targetID == "" {
				targetID = normalizeBootstrapCLIAppID(a)
			}
		}
	}

	if listOnly || targetID == "" {
		if asJSON {
			cw := newCLICaptureWriter()
			req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/api/bootstrap/catalog", nil)
			apiBootstrapCatalog(cw, req)
			fmt.Print(cw.body.String())
		} else {
			fmt.Println("OHLAO 一键安装支持客户端列表（用法: ohlao install <appId>）:")
			for _, tpl := range bootstrapCatalogTemplate {
				inst := "未装"
				if detectBootstrapAppExecutable(tpl.AppID) != "" {
					inst = "已装"
				}
				fmt.Printf("  %-13s [%-2s · %s] %s — %s\n", tpl.AppID, inst, tpl.CategoryLabel, tpl.Name, tpl.PlainIntro)
			}
			fmt.Println("  底层环境补齐: ohlao install nodejs | git | wt")
		}
		if listOnly {
			return 0
		}
		return 1
	}

	// 支持直接补齐底层运行库（如 ohlao install nodejs）
	if targetID == "nodejs" || targetID == "npm" || targetID == "git" || targetID == "wt" {
		if !asJSON {
			fmt.Printf("[OHLAO 软件安装] 正在检查并配置运行环境 %s …\n", targetID)
		}
		rawReq, _ := json.Marshal(map[string]any{"id": targetID, "async": false})
		cw := newCLICaptureWriter()
		req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1/api/bootstrap/prereq", bytes.NewReader(rawReq))
		req.Header.Set("Content-Type", "application/json")
		apiBootstrapInstallPrereq(cw, req)
		if asJSON {
			fmt.Print(cw.body.String())
		}
		var out struct {
			OK    bool     `json:"ok"`
			Error string   `json:"error"`
			Logs  []string `json:"logs"`
		}
		_ = json.Unmarshal(cw.body.Bytes(), &out)
		if !asJSON {
			for _, lg := range out.Logs {
				fmt.Printf("  %s\n", lg)
			}
		}
		if !out.OK {
			if !asJSON {
				fmt.Fprintf(os.Stderr, "安装运行库失败: %s\n", firstNonEmpty(out.Error, "未知错误"))
			}
			return 1
		}
		if !asJSON {
			fmt.Printf("✓ 运行环境 %s 已就绪\n", targetID)
		}
		return 0
	}

	item, ok := lookupBootstrapCatalogItem(targetID)
	if !ok {
		fmt.Fprintf(os.Stderr, "错误: 不在官方白名单内的客户端标识 %q（运行 `ohlao install --list` 查看全部可安装软件）\n", targetID)
		return 1
	}

	lastStage := ""
	updateFn := func(pct int, stage, logLine string) {
		if asJSON {
			return
		}
		cleanStage := scrubBootstrapSecret(strings.TrimSpace(stage), "")
		cleanLog := scrubBootstrapSecret(strings.TrimSpace(logLine), "")
		if cleanStage != "" && cleanStage != lastStage {
			lastStage = cleanStage
			fmt.Printf("[%3d%%] %s\n", pct, cleanStage)
		} else if cleanLog != "" {
			fmt.Printf("       %s\n", cleanLog)
		}
	}

	if !asJSON {
		fmt.Printf("[OHLAO 软件安装] 开始准备 %s (%s)…\n", item.Name, item.AppID)
	}
	outcome, err := executeCatalogAppInstall(context.Background(), item, updateFn)
	if err != nil {
		cleanErr := scrubBootstrapSecret(err.Error(), "")
		if asJSON {
			b, _ := json.MarshalIndent(map[string]any{"ok": false, "appId": item.AppID, "error": cleanErr}, "", "  ")
			fmt.Println(string(b))
		} else {
			fmt.Fprintf(os.Stderr, "安装失败: %s\n", cleanErr)
		}
		return 1
	}
	exePath := outcome.ExePath
	if exePath == "" && !outcome.GuidedOnly && item.Group != "mobile" {
		exePath = detectBootstrapAppExecutable(item.AppID)
	}

	configured := false
	cfgNote := outcome.GuideNote
	if !outcome.GuidedOnly && item.Group != "mobile" && autoCfg && strings.TrimSpace(currentKey()) != "" {
		targetID := firstNonEmpty(item.ConfigTargetID(), item.AppID)
		if _, hasMeta := findPlatformMeta(targetID); hasMeta {
			if !asJSON {
				fmt.Printf("[ 95%%] 正在写入 %s 的 OHLAO 接口配置…\n", item.Name)
			}
			if cfgErr := autoConfigureInstalledApp(item.AppID); cfgErr == nil {
				configured = true
				cfgNote = "已写入 OHLAO 接口配置"
			} else {
				cfgNote = scrubBootstrapSecret(cfgErr.Error(), "")
			}
		}
	}

	if asJSON {
		b, _ := json.MarshalIndent(map[string]any{
			"ok":         true,
			"appId":      item.AppID,
			"appName":    item.Name,
			"exePath":    exePath,
			"savedPath":  outcome.SavedPath,
			"guidedOnly": outcome.GuidedOnly,
			"configured": configured,
			"configNote": cfgNote,
		}, "", "  ")
		fmt.Println(string(b))
		return 0
	}

	if outcome.GuidedOnly {
		fmt.Printf("[引导安装] %s\n", firstNonEmpty(cfgNote, "已打开官方安装引导，完成安装后可重新执行 ohlao install "+item.AppID+" 写入配置"))
		return 0
	}

	fmt.Printf("[100%%] ✓ %s 完成\n", item.Name)
	if outcome.SavedPath != "" {
		fmt.Printf("  保存位置: %s\n", outcome.SavedPath)
	} else if exePath != "" {
		fmt.Printf("  程序路径: %s\n", exePath)
	}
	if cfgNote != "" {
		fmt.Printf("  配置状态: %s\n", cfgNote)
	}
	if item.Group != "mobile" {
		fmt.Printf("  启动命令: ohlao launch %s\n", item.AppID)
	}
	return 0
}

func cliBootstrapLaunch(args []string) int {
	loadSettings()
	ensureDefaultBootstrapHooks()

	appID := ""
	workDir := ""
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dir", "-d":
			if i+1 < len(args) {
				i++
				workDir = strings.TrimSpace(args[i])
			}
		case "--json":
			asJSON = true
		default:
			if !strings.HasPrefix(args[i], "-") && appID == "" {
				appID = normalizeBootstrapCLIAppID(args[i])
			}
		}
	}
	if appID == "" {
		fmt.Fprintln(os.Stderr, "用法: ohlao launch <appId> [--dir <工作目录>]")
		return 1
	}

	rawBody, _ := json.Marshal(map[string]string{"appId": appID, "workDir": workDir})
	cw := newCLICaptureWriter()
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1/api/bootstrap/launch", bytes.NewReader(rawBody))
	req.Header.Set("Content-Type", "application/json")
	apiBootstrapLaunch(cw, req)

	if asJSON {
		fmt.Print(cw.body.String())
	}
	var res struct {
		OK      bool   `json:"ok"`
		AppName string `json:"appName"`
		Mode    string `json:"mode"`
		ExePath string `json:"exePath"`
		WorkDir string `json:"workDir"`
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	_ = json.Unmarshal(cw.body.Bytes(), &res)
	if !res.OK {
		if !asJSON {
			fmt.Fprintf(os.Stderr, "启动失败: %s\n", firstNonEmpty(res.Error, "未能启动客户端"))
		}
		return 1
	}
	if !asJSON {
		fmt.Printf("✓ %s\n", firstNonEmpty(res.Message, "已启动 "+res.AppName))
		if res.WorkDir != "" {
			fmt.Printf("  工作目录: %s\n", res.WorkDir)
		}
	}
	return 0
}

func cliBootstrapHello(args []string) int {
	loadSettings()
	model := ""
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--model", "-m":
			if i+1 < len(args) {
				i++
				model = strings.TrimSpace(args[i])
			}
		case "--json":
			asJSON = true
		}
	}

	rawBody, _ := json.Marshal(map[string]string{"model": model})
	cw := newCLICaptureWriter()
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1/api/bootstrap/hello-test", bytes.NewReader(rawBody))
	req.Header.Set("Content-Type", "application/json")
	apiBootstrapHelloTest(cw, req)

	if asJSON {
		fmt.Print(cw.body.String())
	}
	var res struct {
		OK        bool   `json:"ok"`
		ReplyText string `json:"replyText"`
		Model     string `json:"model"`
		Protocol  string `json:"protocol"`
		LatencyMs int64  `json:"latencyMs"`
		Endpoint  string `json:"endpoint"`
		Error     string `json:"error"`
	}
	_ = json.Unmarshal(cw.body.Bytes(), &res)
	if !res.OK {
		if !asJSON {
			fmt.Fprintf(os.Stderr, "首句验通未通过: %s\n", firstNonEmpty(res.Error, "连接异常"))
		}
		return 1
	}
	if !asJSON {
		fmt.Printf("✓ OHLAO 连通测试通过（节点: %s | 模型: %s | 协议: %s | 延迟: %dms）\n",
			res.Endpoint, res.Model, res.Protocol, res.LatencyMs)
		fmt.Printf("  回复内容: %s\n", res.ReplyText)
	}
	return 0
}

func cliTidy(args []string) int {
	loadSettings()
	ensureDefaultBootstrapHooks()
	asJSON := hasFlag(args, "--json")
	doApply := hasFlag(args, "--apply") || hasFlag(args, "-y")

	if doApply {
		rawReq, _ := json.Marshal(map[string]any{
			"initWorkspace":       true,
			"unifyKeys":           true,
			"cleanInstallerCache": true,
			"pruneExpiredStashes": true,
		})
		cw := newCLICaptureWriter()
		req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1/api/tidy/apply", bytes.NewReader(rawReq))
		req.Header.Set("Content-Type", "application/json")
		apiTidyApply(cw, req)
		var out struct {
			OK             bool     `json:"ok"`
			Actions        []string `json:"actions"`
			ReclaimedBytes int64    `json:"reclaimedBytes"`
			Errors         []string `json:"errors"`
		}
		_ = json.Unmarshal(cw.body.Bytes(), &out)
		if asJSON {
			fmt.Print(cw.body.String())
			if !out.OK {
				return 1
			}
			return 0
		}
		for _, a := range out.Actions {
			fmt.Printf("  ✓ %s\n", a)
		}
		for _, e := range out.Errors {
			fmt.Fprintf(os.Stderr, "  ! %s\n", e)
		}
		if !out.OK {
			return 1
		}
		fmt.Printf("整理完成（释放缓存 %d 字节）\n", out.ReclaimedBytes)
		return 0
	}

	cw := newCLICaptureWriter()
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/api/tidy/scan", nil)
	apiTidyScan(cw, req)
	if asJSON {
		fmt.Print(cw.body.String())
		return 0
	}
	var scan struct {
		Workspace struct {
			Path string `json:"path"`
		} `json:"workspace"`
		Summary struct {
			InstalledCount   int   `json:"installedCount"`
			ConfiguredCount  int   `json:"configuredCount"`
			UnalignedCount   int   `json:"unalignedCount"`
			ReclaimableBytes int64 `json:"reclaimableBytes"`
		} `json:"summary"`
	}
	_ = json.Unmarshal(cw.body.Bytes(), &scan)
	fmt.Printf("OHLAO 环境盘点:\n  统一工作目录: %s\n  已装软件: %d 款 | 已接入: %d 款 | 待对齐密钥: %d 款 | 可清理安装缓存: %d 字节\n  运行 `ohlao tidy --apply` 可执行无损整理。\n",
		scan.Workspace.Path, scan.Summary.InstalledCount, scan.Summary.ConfiguredCount, scan.Summary.UnalignedCount, scan.Summary.ReclaimableBytes)
	return 0
}
