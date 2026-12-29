package cockpit

// 接入诊断修复向导（阶段2，核心侧）。
//
// 与既有 doctor 的分工：
//   - /api/doctor（runtime cli.go）：环境冲突/代理/节点/账单/平台总览打分。
//   - doctor_heal.go：五类高频故障（冲突环境变量、死代理、JSON BOM/尾逗号、
//     PowerShell UTF-8、失效钩子）的 preview/apply/undo。
//   - 本文件：逐端（platforms 注册表 19 端）+ 全局项的接入检查清单，
//     覆盖未安装/未配置/配置落点错误/配置语法损坏/endpoint 不通/Key 失效/
//     版本太旧；可自动修复项复用 platforms apply 与 doctor_heal 能力，
//     修复前做带时间戳备份，修复后自动复检并报告前后状态；
//     并提供脱敏诊断报告（JSON/Markdown）供用户发给客服/开发者排查。
//
// 路由由主线挂载（本文件不改 main.go）：
//   GET  /api/doctor/wizard        -> HandleDoctorWizard
//   POST /api/doctor/wizard/fix    -> HandleDoctorWizardFix   {itemIds:[...]}
//   GET  /api/doctor/report        -> HandleDoctorReport      ?format=md|json
// 三个接口均支持 ?probe=0 跳过 endpoint/Key 探活（对应项记 unknown）。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
)

// ---------- 模型 ----------

type DoctorWizardStatus string

const (
	WizardOK      DoctorWizardStatus = "ok"
	WizardWarn    DoctorWizardStatus = "warn"
	WizardError   DoctorWizardStatus = "error"
	WizardUnknown DoctorWizardStatus = "unknown"
)

// 检查类型（kind）。逐端七类 + 全局三类（key/endpoint/heal）。
const (
	WizardKindInstalled      = "installed"       // 未安装
	WizardKindConfigured     = "configured"      // 未配置（未接入 OHLAO）
	WizardKindConfigLocation = "config_location" // 配置落点错误（旧落点残留等）
	WizardKindConfigSyntax   = "config_syntax"   // 配置损坏（JSON/YAML/TOML/env 语法）
	WizardKindEndpoint       = "endpoint"        // endpoint 不通
	WizardKindKey            = "key"             // Key 缺失/失效（401/403）
	WizardKindVersion        = "version"         // 版本太旧
	WizardKindGlobalKey      = "global_key"
	WizardKindGlobalEndpoint = "global_endpoint"
	WizardKindGlobalHeal     = "global_heal" // 复用 doctor_heal 五类故障
)

// 修复动作 id（fixActionId）。空表示不可自动修复，看 manualGuide。
const (
	WizardFixApplyPlatform = "apply_platform"       // 复用 platforms apply 重新写入接入配置
	WizardFixRepairSyntax  = "repair_config_syntax" // BOM/尾逗号精准修复，或备份后重置坏文件并重新接入
	WizardFixHeal          = "doctor_heal"          // 复用 ApplyDoctorHealIssues
)

type DoctorWizardItem struct {
	ID           string             `json:"id"`    // "<platformId>:<kind>" 或 "global:<...>"
	Scope        string             `json:"scope"` // "platform" | "global"
	PlatformID   string             `json:"platformId,omitempty"`
	PlatformName string             `json:"platformName,omitempty"`
	Kind         string             `json:"kind"`
	Title        string             `json:"title"`
	Status       DoctorWizardStatus `json:"status"`
	Detail       string             `json:"detail"`
	ConfigPath   string             `json:"configPath,omitempty"`   // 已脱敏（~ 开头）
	EndpointHost string             `json:"endpointHost,omitempty"` // 仅 scheme://host[:port]
	KeyMask      string             `json:"keyMask,omitempty"`
	Version      string             `json:"version,omitempty"`
	MinVersion   string             `json:"minVersion,omitempty"`
	AutoFixable  bool               `json:"autoFixable"`
	FixActionID  string             `json:"fixActionId,omitempty"`
	ManualGuide  string             `json:"manualGuide,omitempty"`

	// 内部修复上下文，不序列化。
	files       []DoctorWizardFile
	brokenFiles []DoctorWizardFile
	healIssueID string
}

type DoctorWizardPlatformRollup struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Installed   bool               `json:"installed"`
	Configured  bool               `json:"configured"`
	WorstStatus DoctorWizardStatus `json:"worstStatus"`
	ItemIDs     []string           `json:"itemIds"`
}

type DoctorWizardSummary struct {
	Total       int `json:"total"`
	OK          int `json:"ok"`
	Warn        int `json:"warn"`
	Error       int `json:"error"`
	Unknown     int `json:"unknown"`
	AutoFixable int `json:"autoFixable"` // 非 ok 且可自动修复的项数
}

type DoctorWizardResult struct {
	Schema      string                       `json:"schema"`
	GeneratedAt string                       `json:"generatedAt"`
	OS          string                       `json:"os"`
	Arch        string                       `json:"arch"`
	AppVersion  string                       `json:"appVersion,omitempty"`
	Summary     DoctorWizardSummary          `json:"summary"`
	Platforms   []DoctorWizardPlatformRollup `json:"platforms"`
	Items       []DoctorWizardItem           `json:"items"`
}

// DoctorWizardFile 是某端的一个配置文件（主配置或次配置）。
type DoctorWizardFile struct {
	Path   string
	Format string // "json" | "jsonc" | "yaml" | "toml" | "env" | "text"
	Role   string // "primary" | "secondary" | "legacy" | "credentials"
}

// DoctorProbeResult 是 endpoint/Key 探活结果（GET {endpoint}/v1/models）。
type DoctorProbeResult struct {
	StatusCode int // 0 表示连接层失败
	LatencyMs  int64
	ModelCount int
	Err        string // 连接层错误摘要（已脱敏）；StatusCode!=0 时为空
}

// DoctorWizardEnv 是向导的全部外部依赖，测试可注入 mock；
// 零值字段在 Diagnose/Fix 时由 DefaultDoctorWizardEnv 的对应实现补齐。
type DoctorWizardEnv struct {
	// Probe 探活 endpoint+Key。nil 用真实 HTTP 探活。
	Probe func(platformID, endpoint, apiKey string) DoctorProbeResult
	// SkipProbe 为 true 时不探活，endpoint/key 项记 unknown。
	SkipProbe bool
	// VersionProbe 返回某端已安装版本（如 "1.2.3"）。nil 用默认 CLI --version 探针。
	VersionProbe func(platformID, exePath string) (string, error)
	// MinVersions 是各端最低版本基线。无基线的端 version 项记 unknown（不臆测）。
	MinVersions map[string]string
	// Installed/Configured 覆盖 platforms 检测（known=false 表示无法判定）。
	Installed  func(platformID string) (installed, known bool)
	Configured func(platformID string) (configured bool, detail string, known bool)
	// Executable 返回可执行文件路径（版本探针用）。
	Executable func(platformID string) string
	// ConfigFiles 覆盖某端配置文件清单（默认按 clientpaths 解析）。
	ConfigFiles func(platformID string) []DoctorWizardFile
	// KeyForPlatform 返回某端生效的 endpoint 与 Key。
	KeyForPlatform func(platformID string) (endpoint, apiKey, label string, ok bool)
	// ApplyPlatform 覆盖默认接入写入（默认复用 platforms.ApplyNonAGPlatform 等）。
	ApplyPlatform func(platformID, endpoint, apiKey, label string) error
	// CanAutoApply 判断某端能否自动写入接入配置（magpie 无 CLI、antigravity 无垫片能力时为 false）。
	CanAutoApply func(platformID string) (bool, string)
	// FetchModels 接入写入前拉模型列表（opencode/pi/dsh 等需要）。nil 用 platforms.FetchGatewayModels。
	FetchModels func(platformID, endpoint, apiKey string) []string
	// HealScan/HealApply 覆盖 doctor_heal 扫描/修复。
	HealScan  func() []DoctorHealIssue
	HealApply func(ids []string) (fixed []DoctorHealIssue, errs []string, undoToken string, remaining []DoctorHealIssue)
	// BackupRoot 是修复前时间戳备份的根目录。空用 AppData 下 doctor-wizard-backups。
	BackupRoot string
	// HomeDir 用于路径脱敏。空用 host/clientpaths 解析。
	HomeDir string
	Now     func() time.Time

	// probeCache 仅在单次批量修复内共享，避免逐项复检重复探活同一节点。
	probeCache *wizardProbeCache
}

type wizardProbeCache struct {
	mu sync.Mutex
	m  map[string]DoctorProbeResult
}

// DoctorWizardEnvOverride 非 nil 时 HTTP handlers 使用它（测试注入点）。
var (
	DoctorWizardEnvOverride *DoctorWizardEnv
	doctorWizardMu          sync.Mutex
	doctorWizardBackupSeq   uint64
)

func wizardEnvOrDefault(env *DoctorWizardEnv) *DoctorWizardEnv {
	def := DefaultDoctorWizardEnv()
	if env == nil {
		return def
	}
	out := *env
	if out.Probe == nil {
		out.Probe = def.Probe
	}
	if out.VersionProbe == nil {
		out.VersionProbe = def.VersionProbe
	}
	if out.Installed == nil {
		out.Installed = def.Installed
	}
	if out.Configured == nil {
		out.Configured = def.Configured
	}
	if out.Executable == nil {
		out.Executable = def.Executable
	}
	if out.ConfigFiles == nil {
		out.ConfigFiles = def.ConfigFiles
	}
	if out.KeyForPlatform == nil {
		out.KeyForPlatform = def.KeyForPlatform
	}
	if out.ApplyPlatform == nil {
		out.ApplyPlatform = def.ApplyPlatform
	}
	if out.CanAutoApply == nil {
		out.CanAutoApply = def.CanAutoApply
	}
	if out.FetchModels == nil {
		out.FetchModels = def.FetchModels
	}
	if out.HealScan == nil {
		out.HealScan = def.HealScan
	}
	if out.HealApply == nil {
		out.HealApply = def.HealApply
	}
	if out.BackupRoot == "" {
		out.BackupRoot = def.BackupRoot
	}
	if out.HomeDir == "" {
		out.HomeDir = def.HomeDir
	}
	if out.Now == nil {
		out.Now = def.Now
	}
	return &out
}

// ---------- 默认实现（复用 platforms / doctor_heal，全部带 panic 隔离） ----------

// safeWizardCall 隔离单端检测/写入的 panic（如 host 未注入时 platforms 内部
// 调用 nil 回调），诊断工具绝不能因为某一端崩掉而整体不可用。
func safeWizardCall(fn func()) (panicked bool) {
	defer func() {
		if recover() != nil {
			panicked = true
		}
	}()
	fn()
	return false
}

func wizardHostString(fn func() string) string {
	if fn == nil {
		return ""
	}
	out := ""
	if safeWizardCall(func() { out = fn() }) {
		return ""
	}
	return strings.TrimSpace(out)
}

func DefaultDoctorWizardEnv() *DoctorWizardEnv {
	return &DoctorWizardEnv{
		Probe:        defaultDoctorProbe,
		VersionProbe: defaultDoctorVersionProbe,
		Installed: func(id string) (bool, bool) {
			installed := false
			if safeWizardCall(func() { installed = platforms.DetectPlatformInstalled(id) }) {
				return false, false
			}
			return installed, true
		},
		Configured: func(id string) (bool, string, bool) {
			configured, detail := false, ""
			if safeWizardCall(func() { configured, _, detail = platforms.DetectPlatformConfigured(id) }) {
				return false, "", false
			}
			return configured, detail, true
		},
		Executable: func(id string) string {
			exe := ""
			_ = safeWizardCall(func() { exe = platforms.DetectPlatformExecutable(id) })
			return exe
		},
		ConfigFiles: wizardConfigFiles,
		KeyForPlatform: func(id string) (string, string, string, bool) {
			ep, key, label := "", "", ""
			ok := false
			_ = safeWizardCall(func() {
				entry, has := platforms.ResolvePlatformKeyEntry(id)
				if !has || strings.TrimSpace(entry.Key) == "" {
					return
				}
				key, label = strings.TrimSpace(entry.Key), entry.Label
				if host.EndpointForKey != nil {
					ep = host.EndpointForKey(entry)
				}
				ok = true
			})
			if ep == "" {
				ep = wizardHostString(host.ActiveEndpoint)
			}
			if ep == "" {
				ep = wizardHostString(host.DefaultEndpoint)
			}
			return textutil.NormalizeGatewayURL(ep), key, label, ok
		},
		ApplyPlatform: defaultWizardApplyPlatform,
		CanAutoApply: func(id string) (bool, string) {
			switch id {
			case "magpie":
				cli := ""
				_ = safeWizardCall(func() { cli = platforms.FindMagpieCLI() })
				if cli == "" {
					return false, "未检测到 Magpie CLI，自动修复无法静默导入；请到 Magpie 页点击「一键加入」在弹窗中确认"
				}
			case "antigravity":
				if host.ResolveAGDir == nil || host.ApplyShim == nil || host.WriteGatewayConfig == nil {
					return false, "Antigravity 垫片能力未就绪，请在 Antigravity 页手动接入"
				}
				if wizardHostString(host.ResolveAGDir) == "" {
					return false, "未检测到 Antigravity 安装目录，请先安装后在 Antigravity 页接入"
				}
			}
			return true, ""
		},
		FetchModels: func(id, ep, key string) []string {
			switch id {
			case "opencode", "pi", "dsh", "zed", "roo-code", "openclaw", "droid", "qwen", "codebuddy", "chatbox":
			default:
				return nil
			}
			var models []string
			_ = safeWizardCall(func() { models = platforms.FetchGatewayModels(ep, key) })
			return models
		},
		HealScan: func() []DoctorHealIssue {
			// ScanDoctorHealIssues 依赖 host.HomeDir/AppDataDir；未注入时返回 nil 表示不可用，
			// 由诊断层记 unknown（生产由主线 ensureCockpitConfigured 后挂路由）。
			if host.HomeDir == nil || host.AppDataDir == nil || host.AppName == nil {
				return nil
			}
			var issues []DoctorHealIssue
			if safeWizardCall(func() { issues = ScanDoctorHealIssues() }) {
				return nil
			}
			if issues == nil {
				issues = []DoctorHealIssue{}
			}
			return issues
		},
		HealApply: func(ids []string) ([]DoctorHealIssue, []string, string, []DoctorHealIssue) {
			return ApplyDoctorHealIssues(ids, nil)
		},
		BackupRoot: wizardDefaultBackupRoot(),
		HomeDir:    wizardDefaultHomeDir(),
		Now:        time.Now,
	}
}

func wizardDefaultHomeDir() string {
	if h := wizardHostString(host.HomeDir); h != "" {
		return h
	}
	return clientpaths.HomeDir()
}

func wizardDefaultBackupRoot() string {
	if appData, appName := wizardHostString(host.AppDataDir), wizardHostString(host.AppName); appData != "" && appName != "" {
		return filepath.Join(appData, appName, "doctor-wizard-backups")
	}
	if h := clientpaths.HomeDir(); h != "" {
		return filepath.Join(h, ".ohlao", "doctor-wizard-backups")
	}
	return filepath.Join(os.TempDir(), "tomodesk-doctor-wizard-backups")
}

// defaultDoctorProbe 与 platforms.testPlatformConnectivity 同口径：
// GET {endpoint}/v1/models + Bearer Key，200/401/403 分别判定。
func defaultDoctorProbe(platformID, endpoint, apiKey string) DoctorProbeResult {
	ep := textutil.NormalizeGatewayURL(endpoint)
	if ep == "" {
		return DoctorProbeResult{Err: "未配置可用节点"}
	}
	if strings.TrimSpace(apiKey) == "" {
		return DoctorProbeResult{Err: "未绑定有效 KEY"}
	}
	req, err := http.NewRequest(http.MethodGet, ep+"/v1/models", nil)
	if err != nil {
		return DoctorProbeResult{Err: "endpoint 地址无效"}
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	if platformID == "claude" {
		req.Header.Set("x-api-key", strings.TrimSpace(apiKey))
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	start := time.Now()
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return DoctorProbeResult{LatencyMs: ms, Err: "连接超时或节点不可达"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	res := DoctorProbeResult{StatusCode: resp.StatusCode, LatencyMs: ms}
	if resp.StatusCode == http.StatusOK {
		var parsed struct {
			Data []any `json:"data"`
		}
		if json.Unmarshal(raw, &parsed) == nil {
			res.ModelCount = len(parsed.Data)
		}
	}
	return res
}

// defaultWizardApplyPlatform 复用现有各端 apply 能力，不重写各端逻辑。
func defaultWizardApplyPlatform(id, endpoint, apiKey, label string) error {
	// 切换为网关模式（与 HandlePlatformApply 同口径）；host 未注入时跳过。
	_ = safeWizardCall(func() { platforms.SetPlatformMode(id, "gateway") })
	switch id {
	case "antigravity":
		dir := wizardHostString(host.ResolveAGDir)
		if dir == "" || host.ApplyShim == nil || host.WriteGatewayConfig == nil {
			return fmt.Errorf("未检测到 Antigravity 安装目录或垫片能力未就绪")
		}
		if _, err := host.ApplyShim(dir); err != nil {
			return err
		}
		_, err := host.WriteGatewayConfig(dir, endpoint, apiKey)
		return err
	case "magpie":
		cli := ""
		_ = safeWizardCall(func() { cli = platforms.FindMagpieCLI() })
		if cli == "" {
			return fmt.Errorf("未检测到 Magpie CLI，请到 Magpie 页点击「一键加入」在弹窗中确认导入")
		}
		return platforms.ApplyMagpiePlatform(endpoint, wizardHostString(host.ActiveRegister), apiKey, "cli", true)
	default:
		proto := ""
		_ = safeWizardCall(func() { proto = platforms.PlatformProto(id) })
		if proto == "" {
			proto = "openai"
		}
		// 模型列表由 Diagnose/Fix 层经 env.FetchModels 注入到 wizardApplyModels，
		// 避免默认 apply 在测试/离线时擅自发网络请求之外的第二条路径。
		return platforms.ApplyNonAGPlatform(id, endpoint, apiKey, label, proto, wizardApplyModels)
	}
}

// wizardApplyModels 是单次修复内传递模型列表的临时槽位（修复全程持 doctorWizardMu）。
var wizardApplyModels []string

// ---------- 各端配置文件清单 ----------

func wizardConfigFiles(id string) []DoctorWizardFile {
	primary := ""
	_ = safeWizardCall(func() { primary = platforms.PlatformConfigPrimaryPath(id) })
	f := func(path, format, role string) DoctorWizardFile {
		return DoctorWizardFile{Path: path, Format: format, Role: role}
	}
	switch id {
	case "nisoo":
		return []DoctorWizardFile{
			f(clientpaths.NisooProviderConfigPath(), "json", "primary"),
			f(clientpaths.NisooManagedCredentialsPath(), "env", "credentials"),
		}
	case "cherry":
		// Cherry 真实配置在锁定的 LevelDB 内，助手只落脱敏标记；标记路径依赖 host.AppName。
		if primary == "" {
			return nil
		}
		return []DoctorWizardFile{f(primary, "json", "primary")}
	case "chatbox":
		return []DoctorWizardFile{f(clientpaths.ChatboxConfigPath(), "json", "primary")}
	case "antigravity":
		if primary == "" {
			return nil
		}
		return []DoctorWizardFile{f(primary, "text", "primary")}
	case "codex":
		return []DoctorWizardFile{
			f(filepath.Join(clientpaths.CodexHomeDir(), "config.toml"), "toml", "primary"),
			f(filepath.Join(clientpaths.CodexHomeDir(), "auth.json"), "json", "credentials"),
		}
	case "opencode":
		return []DoctorWizardFile{f(clientpaths.OpenCodeConfigPath(), "jsonc", "primary")}
	case "zed":
		return []DoctorWizardFile{
			f(clientpaths.ZedSettingsPath(), "jsonc", "primary"),
			f(clientpaths.ZedEnvFilePath(), "env", "credentials"),
		}
	case "roo-code":
		return []DoctorWizardFile{f(clientpaths.RooCodeProfilePath(), "json", "primary")}
	case "claude":
		return []DoctorWizardFile{f(clientpaths.ClaudeSettingsPath(), "json", "primary")}
	case "gemini":
		return []DoctorWizardFile{
			f(filepath.Join(clientpaths.GeminiDir(), ".env"), "env", "primary"),
			f(filepath.Join(clientpaths.GeminiDir(), "settings.json"), "json", "secondary"),
		}
	case "openclaw":
		return []DoctorWizardFile{f(clientpaths.OpenClawConfigPath(), "jsonc", "primary")}
	case "droid":
		return []DoctorWizardFile{f(clientpaths.DroidSettingsPath(), "json", "primary")}
	case "qwen":
		return []DoctorWizardFile{f(clientpaths.QwenSettingsPath(), "json", "primary")}
	case "codebuddy":
		return []DoctorWizardFile{f(clientpaths.CodeBuddyModelsPath(), "json", "primary")}
	case "kimi":
		return []DoctorWizardFile{f(clientpaths.KimiConfigPath(), "toml", "primary")}
	case "aider":
		return []DoctorWizardFile{f(clientpaths.AiderConfigPath(), "yaml", "primary")}
	case "dsh":
		dir := clientpaths.DSHHomeDir()
		return []DoctorWizardFile{
			f(filepath.Join(dir, "cordis.patch.yml"), "yaml", "primary"),
			f(filepath.Join(dir, ".credentials.yaml"), "yaml", "credentials"),
			f(filepath.Join(dir, "settings.yaml"), "yaml", "legacy"),
		}
	case "magpie":
		return []DoctorWizardFile{f(clientpaths.MagpieProvidersPath(), "json", "primary")}
	case "pi":
		return []DoctorWizardFile{
			f(filepath.Join(clientpaths.PiAgentDir(), "models.json"), "json", "primary"),
			f(filepath.Join(clientpaths.PiAgentDir(), "settings.json"), "json", "secondary"),
		}
	}
	if primary != "" {
		return []DoctorWizardFile{f(primary, "text", "primary")}
	}
	return nil
}

// ---------- 配置语法校验（轻量，无第三方 YAML/TOML 库） ----------

type wizardSyntaxProblem struct {
	File       DoctorWizardFile
	Reason     string
	Repairable bool // BOM/尾逗号/非标注释类，可精准修复不丢内容
	Warning    bool // env 畸形行等不阻断客户端的问题
}

func wizardCheckFileSyntax(file DoctorWizardFile) *wizardSyntaxProblem {
	if file.Path == "" || file.Format == "text" {
		return nil
	}
	raw, err := os.ReadFile(file.Path)
	if err != nil {
		return nil // 不存在/不可读由 configured/location 项表达，语法项不重复报错
	}
	if len(bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))) == 0 {
		return nil
	}
	if len(raw) > 8*1024*1024 {
		return &wizardSyntaxProblem{File: file, Reason: "配置文件超过 8MB，跳过语法校验", Warning: true}
	}
	switch file.Format {
	case "json", "jsonc":
		allowComments := file.Format == "jsonc"
		if _, needFix, reason := removeBOMAndTrailingCommasPreserveLayout(raw, allowComments); needFix {
			return &wizardSyntaxProblem{File: file, Reason: "含 " + reason, Repairable: true}
		}
		body := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		if json.Valid(body) {
			return nil
		}
		if allowComments && json.Valid(stripJSONCommentsAndTrailingCommas(body)) {
			return nil
		}
		return &wizardSyntaxProblem{File: file, Reason: "JSON 语法损坏，客户端无法解析"}
	case "yaml":
		if reason := wizardYAMLProblem(string(raw)); reason != "" {
			return &wizardSyntaxProblem{File: file, Reason: reason}
		}
	case "toml":
		if reason := wizardTOMLProblem(string(raw)); reason != "" {
			return &wizardSyntaxProblem{File: file, Reason: reason}
		}
	case "env":
		if reason := wizardEnvProblem(string(raw)); reason != "" {
			return &wizardSyntaxProblem{File: file, Reason: reason, Warning: true}
		}
	}
	return nil
}

var (
	wizardYAMLMappingRe = regexp.MustCompile(`^\s*(-\s+)?("[^"]+"|'[^']+'|[A-Za-z0-9_.\-/]+)\s*:(\s|$)`)
	wizardYAMLListRe    = regexp.MustCompile(`^\s*-\s+\S`)
)

// wizardYAMLProblem 只抓确定性损坏：Tab 缩进、既非映射/列表/注释/文档标记
// 又非块标量续行的行。不做完整 YAML 解析，避免误报合法复杂写法。
func wizardYAMLProblem(content string) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n"), "\n")
	blockScalarIndent := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if strings.ContainsRune(line[:indent], '\t') {
			return fmt.Sprintf("YAML 第 %d 行使用 Tab 缩进（YAML 禁止）", i+1)
		}
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "#") || trim == "---" || trim == "..." || trim == "[]" || trim == "{}" {
			continue
		}
		if blockScalarIndent >= 0 && indent > blockScalarIndent {
			continue // | / > 块标量续行
		}
		blockScalarIndent = -1
		if wizardYAMLMappingRe.MatchString(line) {
			if strings.HasSuffix(trim, "|") || strings.HasSuffix(trim, ">") ||
				strings.HasSuffix(trim, "|-") || strings.HasSuffix(trim, ">-") ||
				strings.HasSuffix(trim, "|+") || strings.HasSuffix(trim, ">+") {
				blockScalarIndent = indent
			}
			continue
		}
		if wizardYAMLListRe.MatchString(line) {
			continue
		}
		return fmt.Sprintf("YAML 第 %d 行不是合法的映射/列表结构", i+1)
	}
	return ""
}

var wizardTOMLKeyRe = regexp.MustCompile(`^\s*("[^"]+"|'[^']+'|[A-Za-z0-9_.\-]+)\s*=`)

func wizardTOMLProblem(content string) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n"), "\n")
	inMultiline := ""
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if inMultiline != "" {
			if strings.Contains(line, inMultiline) {
				inMultiline = ""
			}
			continue
		}
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if strings.HasPrefix(trim, "[") {
			if !strings.Contains(trim, "]") {
				return fmt.Sprintf("TOML 第 %d 行表头缺少闭合 ]", i+1)
			}
			continue
		}
		if !wizardTOMLKeyRe.MatchString(line) {
			return fmt.Sprintf("TOML 第 %d 行不是合法的键值/表头结构", i+1)
		}
		// 多行字符串起始（""" 或 ''' 且同行未闭合）
		for _, q := range []string{`"""`, `'''`} {
			if strings.Count(line, q) == 1 {
				inMultiline = q
			}
		}
	}
	if inMultiline != "" {
		return "TOML 多行字符串未闭合"
	}
	return ""
}

func wizardEnvProblem(content string) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n"), "\n")
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		trim = strings.TrimPrefix(trim, "export ")
		if idx := strings.IndexByte(trim, '='); idx <= 0 {
			return fmt.Sprintf("env 第 %d 行不是 KEY=VALUE 结构", i+1)
		}
	}
	return ""
}

// ---------- 版本探针与比较 ----------

var wizardSemverRe = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?`)

// 仅对 CLI 形态可执行文件跑 --version；桌面 GUI（Electron 等）跑 --version
// 可能拉起窗口，一律不探，记 unknown。basename 须与 CLI 名精确小写匹配
// （Codex.exe/OpenCode.exe 这类桌面端首字母大写会被排除）。
var wizardCLIVersionNames = map[string]map[string]bool{
	"claude":    {"claude": true},
	"codex":     {"codex": true},
	"gemini":    {"gemini": true},
	"opencode":  {"opencode": true},
	"openclaw":  {"openclaw": true},
	"droid":     {"droid": true, "factory": true},
	"qwen":      {"qwen": true},
	"codebuddy": {"codebuddy": true},
	"kimi":      {"kimi": true},
	"aider":     {"aider": true},
	"dsh":       {"dsh": true},
	"pi":        {"pi": true},
}

func defaultDoctorVersionProbe(platformID, exePath string) (string, error) {
	if platformID == "antigravity" && host.AGVersion != nil {
		if dir := wizardHostString(host.ResolveAGDir); dir != "" {
			if v := strings.TrimSpace(host.AGVersion(dir)); v != "" {
				return v, nil
			}
		}
		return "", fmt.Errorf("无法读取 Antigravity 版本")
	}
	names, isCLI := wizardCLIVersionNames[platformID]
	if !isCLI {
		return "", fmt.Errorf("桌面端无安全的命令行版本探针")
	}
	if exePath == "" {
		return "", fmt.Errorf("未定位到可执行文件")
	}
	base := filepath.Base(exePath)
	stem := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(base, ".exe"), ".cmd"), ".ps1")
	if !names[stem] || strings.Contains(exePath, ".app/") {
		return "", fmt.Errorf("可执行文件为桌面端形态，跳过 --version 探针")
	}
	for _, arg := range []string{"--version", "-v", "version"} {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := exec.CommandContext(ctx, exePath, arg).CombinedOutput()
		cancel()
		if err != nil && len(out) == 0 {
			continue
		}
		if m := wizardSemverRe.FindStringSubmatch(string(out)); m != nil {
			return strings.TrimPrefix(m[0], "v"), nil
		}
	}
	return "", fmt.Errorf("--version 输出中未解析到版本号")
}

// wizardCompareVersions 返回 -1/0/1；无法解析返回 0 且 ok=false。
func wizardCompareVersions(a, b string) (int, bool) {
	pa, oka := wizardParseVersion(a)
	pb, okb := wizardParseVersion(b)
	if !oka || !okb {
		return 0, false
	}
	for i := 0; i < 3; i++ {
		if pa.core[i] != pb.core[i] {
			if pa.core[i] < pb.core[i] {
				return -1, true
			}
			return 1, true
		}
	}
	// 同核心版本：正式版 > 预发布版；预发布之间按段比较（数字段数值比）。
	if pa.pre == "" && pb.pre == "" {
		return 0, true
	}
	if pa.pre == "" {
		return 1, true
	}
	if pb.pre == "" {
		return -1, true
	}
	as, bs := strings.Split(pa.pre, "."), strings.Split(pb.pre, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		an, aerr := strconv.Atoi(as[i])
		bn, berr := strconv.Atoi(bs[i])
		if aerr == nil && berr == nil {
			if an != bn {
				if an < bn {
					return -1, true
				}
				return 1, true
			}
			continue
		}
		if as[i] != bs[i] {
			if as[i] < bs[i] {
				return -1, true
			}
			return 1, true
		}
	}
	switch {
	case len(as) < len(bs):
		return -1, true
	case len(as) > len(bs):
		return 1, true
	}
	return 0, true
}

type wizardVersion struct {
	core [3]int
	pre  string
}

func wizardParseVersion(v string) (wizardVersion, bool) {
	m := wizardSemverRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return wizardVersion{}, false
	}
	var out wizardVersion
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return wizardVersion{}, false
		}
		out.core[i] = n
	}
	out.pre = m[4]
	return out, true
}

// ---------- 脱敏 ----------

var (
	wizardSensitiveKVRe = regexp.MustCompile(`(?i)\b(api[_-]?key|auth[_-]?token|access[_-]?token|refresh[_-]?token|client[_-]?secret|password|passwd|secret|token|cookie|authorization)\b(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;]+)`)
	wizardURLCredRe     = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^/\s"@]*:[^/\s"@]+@`)
)

// wizardSanitizeText 是报告/向导输出的统一脱敏：主目录 -> ~、
// Key/token/密码掩码、URL 内嵌凭据剥离。endpoint 只保留 host 由调用方保证。
func wizardSanitizeText(s, home string, secrets []string) string {
	if s == "" {
		return ""
	}
	for _, secret := range secrets {
		if len(strings.TrimSpace(secret)) >= 6 {
			s = strings.ReplaceAll(s, strings.TrimSpace(secret), textutil.MaskKey(secret))
		}
	}
	s = textutil.RedactAllSecrets(s)
	s = wizardURLCredRe.ReplaceAllString(s, "${1}***@")
	s = wizardSensitiveKVRe.ReplaceAllString(s, "${1}${2}***")
	if home = strings.TrimSpace(home); home != "" {
		slash := strings.ReplaceAll(home, `\`, "/")
		back := strings.ReplaceAll(home, "/", `\`)
		esc := strings.ReplaceAll(back, `\`, `\\`)
		s = replaceFoldAll(s, "file:///"+slash, "file:///~/")
		s = replaceFoldAll(s, esc, "~")
		s = replaceFoldAll(s, back, "~")
		s = replaceFoldAll(s, slash, "~")
	}
	s = reFileWinUsersSub.ReplaceAllString(s, "file:///~/")
	s = reFileUnixUsersSub.ReplaceAllString(s, "file:///~/")
	s = reWinUsersSub.ReplaceAllString(s, "~")
	s = reUnixUsersSub.ReplaceAllString(s, "${1}~")
	return s
}

func wizardEndpointHost(endpoint string) string {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return ""
	}
	u, err := neturl.Parse(ep)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "https"
	}
	return scheme + "://" + u.Host
}

func wizardDisplayPath(path, home string) string {
	if path == "" {
		return ""
	}
	return wizardSanitizeText(path, home, nil)
}

// ---------- 诊断 ----------

func wizardWorstStatus(a, b DoctorWizardStatus) DoctorWizardStatus {
	rank := map[DoctorWizardStatus]int{WizardOK: 0, WizardUnknown: 1, WizardWarn: 2, WizardError: 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// DiagnoseDoctorWizard 执行全量诊断：全局项 + 19 端逐端七类检查。
// endpoint/Key 探活按 (endpoint,Key) 去重，同一节点多端只探一次。
func DiagnoseDoctorWizard(env *DoctorWizardEnv) DoctorWizardResult {
	env = wizardEnvOrDefault(env)
	now := env.Now()
	result := DoctorWizardResult{
		Schema:      "tomodesk-doctor-wizard/v1",
		GeneratedAt: now.Format(time.RFC3339),
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		AppVersion:  wizardHostString(host.Version),
	}

	// 预解析各端 endpoint/Key（全局项与探活去重共用），收集明文仅供脱敏替换。
	type keyInfo struct {
		ep, key, label string
		ok             bool
	}
	keys := map[string]keyInfo{}
	var secrets []string
	anyKey, anyEndpoint := false, false
	globalEndpoint := ""
	for _, meta := range platforms.PlatformRegistry {
		ep, key, label, ok := env.KeyForPlatform(meta.ID)
		keys[meta.ID] = keyInfo{ep, key, label, ok}
		if ok && key != "" {
			anyKey = true
			secrets = append(secrets, key)
		}
		if ep != "" {
			anyEndpoint = true
			if globalEndpoint == "" {
				globalEndpoint = ep
			}
		}
	}
	sanitize := func(s string) string { return wizardSanitizeText(s, env.HomeDir, secrets) }

	// ---- 全局项 ----
	global := []DoctorWizardItem{}
	if anyKey {
		global = append(global, DoctorWizardItem{
			ID: "global:key", Scope: "global", Kind: WizardKindGlobalKey,
			Title: "OHLAO Key 已添加", Status: WizardOK,
			Detail: "已检测到可用的 OHLAO Key（报告中仅显示掩码）",
		})
	} else {
		global = append(global, DoctorWizardItem{
			ID: "global:key", Scope: "global", Kind: WizardKindGlobalKey,
			Title: "未添加 OHLAO Key", Status: WizardError,
			Detail:      "尚未登录账号或添加 API Key，各端无法接入",
			ManualGuide: "在助手首页登录 OHLAO 账号，或粘贴 sk- 开头的 Key 后再运行诊断",
		})
	}
	if anyEndpoint {
		global = append(global, DoctorWizardItem{
			ID: "global:endpoint", Scope: "global", Kind: WizardKindGlobalEndpoint,
			Title: "接入节点已配置", Status: WizardOK,
			Detail: "当前节点 " + wizardEndpointHost(globalEndpoint), EndpointHost: wizardEndpointHost(globalEndpoint),
		})
	} else {
		global = append(global, DoctorWizardItem{
			ID: "global:endpoint", Scope: "global", Kind: WizardKindGlobalEndpoint,
			Title: "未配置接入节点", Status: WizardError,
			Detail:      "没有可用的 endpoint 节点地址",
			ManualGuide: "在助手设置中选择或刷新节点后重试",
		})
	}
	healIssues := env.HealScan()
	switch {
	case healIssues == nil:
		global = append(global, DoctorWizardItem{
			ID: "global:heal", Scope: "global", Kind: WizardKindGlobalHeal,
			Title: "环境自愈检查不可用", Status: WizardUnknown,
			Detail: "doctor_heal 扫描未就绪（host 未注入），冲突环境变量/死代理等五类故障本次未检查",
		})
	case len(healIssues) == 0:
		global = append(global, DoctorWizardItem{
			ID: "global:heal", Scope: "global", Kind: WizardKindGlobalHeal,
			Title: "环境自愈检查通过", Status: WizardOK,
			Detail: "未发现冲突环境变量、死代理、JSON BOM/尾逗号、PowerShell 编码或失效钩子问题",
		})
	default:
		for _, iss := range healIssues {
			status := WizardWarn
			if iss.Severity == "error" {
				status = WizardError
			}
			global = append(global, DoctorWizardItem{
				ID: "global:heal:" + iss.ID, Scope: "global", Kind: WizardKindGlobalHeal,
				Title: iss.Title, Status: status,
				Detail:      sanitize(iss.Detail),
				AutoFixable: true, FixActionID: WizardFixHeal,
				ManualGuide: sanitize(iss.ActionDesc),
				healIssueID: iss.ID,
			})
		}
	}
	result.Items = append(result.Items, global...)

	// ---- 逐端 ----
	localProbeCache := map[string]DoctorProbeResult{}
	probe := func(platformID, ep, key string) DoctorProbeResult {
		cacheKey := ep + "\x00" + key
		if env.probeCache != nil {
			env.probeCache.mu.Lock()
			cached, hit := env.probeCache.m[cacheKey]
			env.probeCache.mu.Unlock()
			if hit {
				return cached
			}
		}
		if cached, hit := localProbeCache[cacheKey]; hit {
			return cached
		}
		res := env.Probe(platformID, ep, key)
		res.Err = sanitize(res.Err)
		localProbeCache[cacheKey] = res
		if env.probeCache != nil {
			env.probeCache.mu.Lock()
			env.probeCache.m[cacheKey] = res
			env.probeCache.mu.Unlock()
		}
		return res
	}

	for _, meta := range platforms.PlatformRegistry {
		rollup := DoctorWizardPlatformRollup{ID: meta.ID, Name: meta.Name, WorstStatus: WizardOK}
		ki := keys[meta.ID]
		files := env.ConfigFiles(meta.ID)
		primaryPath := ""
		for _, fl := range files {
			if fl.Role == "primary" {
				primaryPath = fl.Path
				break
			}
		}
		displayPath := wizardDisplayPath(primaryPath, env.HomeDir)
		installed, installedKnown := env.Installed(meta.ID)
		configured, configuredDetail, configuredKnown := env.Configured(meta.ID)
		rollup.Installed, rollup.Configured = installed, configured
		canApply, canApplyReason := env.CanAutoApply(meta.ID)
		applyFixable := canApply && ki.ok && ki.key != "" && ki.ep != ""
		applyManual := canApplyReason
		if applyManual == "" && !applyFixable {
			applyManual = "先添加/绑定 OHLAO Key 并确认节点可用，再点击自动修复或到该端页面一键接入"
		}

		add := func(item DoctorWizardItem) {
			item.Scope = "platform"
			item.PlatformID, item.PlatformName = meta.ID, meta.Name
			if item.ConfigPath == "" {
				item.ConfigPath = displayPath
			}
			item.Detail = sanitize(item.Detail)
			item.ManualGuide = sanitize(item.ManualGuide)
			item.files = files
			rollup.WorstStatus = wizardWorstStatus(rollup.WorstStatus, item.Status)
			rollup.ItemIDs = append(rollup.ItemIDs, item.ID)
			result.Items = append(result.Items, item)
		}
		skipRest := func(kind, title string) {
			add(DoctorWizardItem{
				ID: meta.ID + ":" + kind, Kind: kind, Title: title, Status: WizardUnknown,
				Detail:      "未安装，跳过此项检查",
				ManualGuide: meta.InstallHint,
			})
		}

		// 1. 安装
		switch {
		case !installedKnown:
			add(DoctorWizardItem{
				ID: meta.ID + ":" + WizardKindInstalled, Kind: WizardKindInstalled,
				Title: meta.Name + " 安装状态", Status: WizardUnknown,
				Detail: "无法判定是否已安装（检测能力未就绪）",
			})
		case installed:
			add(DoctorWizardItem{
				ID: meta.ID + ":" + WizardKindInstalled, Kind: WizardKindInstalled,
				Title: meta.Name + " 已安装", Status: WizardOK, Detail: "已检测到客户端",
			})
		default:
			add(DoctorWizardItem{
				ID: meta.ID + ":" + WizardKindInstalled, Kind: WizardKindInstalled,
				Title: meta.Name + " 未安装", Status: WizardWarn,
				Detail:      "未检测到客户端；不需要此端可忽略，其余检查已跳过",
				ManualGuide: meta.InstallHint,
			})
		}
		if installedKnown && !installed {
			skipRest(WizardKindConfigured, meta.Name+" 接入配置")
			skipRest(WizardKindConfigLocation, meta.Name+" 配置落点")
			skipRest(WizardKindConfigSyntax, meta.Name+" 配置语法")
			skipRest(WizardKindEndpoint, meta.Name+" 节点连通")
			skipRest(WizardKindKey, meta.Name+" Key 有效性")
			skipRest(WizardKindVersion, meta.Name+" 版本")
			result.Platforms = append(result.Platforms, rollup)
			continue
		}

		// 2. 已配置（接入 OHLAO）
		switch {
		case !configuredKnown:
			add(DoctorWizardItem{
				ID: meta.ID + ":" + WizardKindConfigured, Kind: WizardKindConfigured,
				Title: meta.Name + " 接入状态", Status: WizardUnknown,
				Detail: "无法判定是否已接入（检测能力未就绪）",
			})
		case configured:
			add(DoctorWizardItem{
				ID: meta.ID + ":" + WizardKindConfigured, Kind: WizardKindConfigured,
				Title: meta.Name + " 已接入 OHLAO", Status: WizardOK,
				Detail: configuredDetail,
			})
		default:
			detail := "未接入 OHLAO"
			if configuredDetail != "" {
				detail = configuredDetail
			}
			add(DoctorWizardItem{
				ID: meta.ID + ":" + WizardKindConfigured, Kind: WizardKindConfigured,
				Title: meta.Name + " 未配置", Status: WizardWarn, Detail: detail,
				AutoFixable: applyFixable, FixActionID: fixActionOrEmpty(applyFixable, WizardFixApplyPlatform),
				ManualGuide: manualOrEmpty(applyFixable, applyManual),
			})
		}

		// 3. 配置落点
		add(wizardLocationItem(meta, files, displayPath, applyFixable, applyManual))

		// 4. 配置语法
		add(wizardSyntaxItem(meta, files, configured, applyFixable, applyManual, env.HomeDir))

		// 5/6. endpoint 与 Key（一次探活，两项判定）
		epItem := DoctorWizardItem{
			ID: meta.ID + ":" + WizardKindEndpoint, Kind: WizardKindEndpoint,
			Title: meta.Name + " 节点连通", EndpointHost: wizardEndpointHost(ki.ep),
		}
		keyItem := DoctorWizardItem{
			ID: meta.ID + ":" + WizardKindKey, Kind: WizardKindKey,
			Title: meta.Name + " Key 有效性", KeyMask: textutil.MaskKey(ki.key),
			EndpointHost: wizardEndpointHost(ki.ep),
		}
		switch {
		case ki.ep == "":
			epItem.Status, epItem.Detail = WizardUnknown, "未配置节点地址，无法探活"
			epItem.ManualGuide = "在助手设置中选择或刷新节点后重试"
			keyItem.Status, keyItem.Detail = WizardUnknown, "无节点地址，无法验证 Key"
		case !ki.ok || ki.key == "":
			epItem.Status, epItem.Detail = WizardUnknown, "未绑定 Key，无法探活节点"
			keyItem.Status, keyItem.Detail = WizardError, "未绑定可用 Key"
			keyItem.ManualGuide = "登录 OHLAO 账号或为该端绑定 sk- 开头的 Key"
		case env.SkipProbe:
			epItem.Status, epItem.Detail = WizardUnknown, "本次诊断跳过探活（probe=0）"
			keyItem.Status, keyItem.Detail = WizardUnknown, "本次诊断跳过探活（probe=0），Key 未验证"
		default:
			res := probe(meta.ID, ki.ep, ki.key)
			switch {
			case res.StatusCode == http.StatusOK:
				epItem.Status = WizardOK
				epItem.Detail = fmt.Sprintf("节点 %s 可达 · %d 个模型 · %dms", wizardEndpointHost(ki.ep), res.ModelCount, res.LatencyMs)
				keyItem.Status = WizardOK
				keyItem.Detail = "Key 有效（探活 HTTP 200）"
			case res.StatusCode == http.StatusUnauthorized:
				epItem.Status = WizardOK
				epItem.Detail = fmt.Sprintf("节点 %s 可达（HTTP 401，问题在 Key）", wizardEndpointHost(ki.ep))
				keyItem.Status = WizardError
				keyItem.Detail = "Key 无效或已失效（探活 HTTP 401）"
				keyItem.ManualGuide = "确认 Key 未过期/未被删除，或换绑其他 Key；若刚充值稍等片刻再测"
			case res.StatusCode == http.StatusForbidden:
				epItem.Status = WizardOK
				epItem.Detail = fmt.Sprintf("节点 %s 可达（HTTP 403，问题在 Key 权限）", wizardEndpointHost(ki.ep))
				keyItem.Status = WizardWarn
				keyItem.Detail = "余额不足或分组权限受限（探活 HTTP 403）"
				keyItem.ManualGuide = "检查余额与 Key 所属分组是否匹配该端所需分组，或换绑对应分组的 Key"
			case res.StatusCode != 0:
				epItem.Status = WizardWarn
				epItem.Detail = fmt.Sprintf("节点 %s 返回 HTTP %d · %dms", wizardEndpointHost(ki.ep), res.StatusCode, res.LatencyMs)
				epItem.ManualGuide = "稍后重试；持续异常请切换节点或查看节点状态"
				keyItem.Status, keyItem.Detail = WizardUnknown, "节点返回异常状态，无法判定 Key"
			default:
				epItem.Status = WizardError
				epItem.Detail = fmt.Sprintf("节点 %s 不通：%s", wizardEndpointHost(ki.ep), res.Err)
				epItem.ManualGuide = "检查网络与代理（死代理可在全局自愈项修复），或切换其他节点后重试"
				keyItem.Status, keyItem.Detail = WizardUnknown, "节点不通，无法判定 Key 是否有效"
			}
		}
		add(epItem)
		add(keyItem)

		// 7. 版本
		add(wizardVersionItem(meta, env))

		result.Platforms = append(result.Platforms, rollup)
	}

	for _, item := range result.Items {
		result.Summary.Total++
		switch item.Status {
		case WizardOK:
			result.Summary.OK++
		case WizardWarn:
			result.Summary.Warn++
		case WizardError:
			result.Summary.Error++
		default:
			result.Summary.Unknown++
		}
		if item.AutoFixable && item.Status != WizardOK {
			result.Summary.AutoFixable++
		}
	}
	return result
}

func fixActionOrEmpty(fixable bool, action string) string {
	if fixable {
		return action
	}
	return ""
}

func manualOrEmpty(fixable bool, guide string) string {
	if fixable {
		return ""
	}
	return guide
}

// wizardLocationItem 检查配置落点：目前有确切旧落点知识的是 DSH
// （settings.yaml legacy 段、.credentials.yaml 旧扁平格式）；
// 其余端无已知旧落点，主配置路径可解析即 ok，不可解析记 unknown。
func wizardLocationItem(meta platforms.PlatformMeta, files []DoctorWizardFile, displayPath string, applyFixable bool, applyManual string) DoctorWizardItem {
	item := DoctorWizardItem{
		ID: meta.ID + ":" + WizardKindConfigLocation, Kind: WizardKindConfigLocation,
		Title: meta.Name + " 配置落点",
	}
	if meta.ID == "dsh" {
		var legacy, creds DoctorWizardFile
		for _, fl := range files {
			if fl.Role == "legacy" {
				legacy = fl
			}
			if fl.Role == "credentials" {
				creds = fl
			}
		}
		legacyRaw := fsutil.ReadFileString(legacy.Path)
		// 与 platforms.detectDSHConfigured 同口径：settings.yaml 含 OHLAO 供应商段
		// 即旧落点残留，桌面端不导入该文件，GUI 里看不到供应商。
		if strings.Contains(legacyRaw, "ohlao") && strings.Contains(legacyRaw, "providers") {
			item.Status = WizardError
			item.Title = "DSH NEXT 配置写在旧落点 settings.yaml"
			item.Detail = "旧版配置残留在 settings.yaml（legacy 文档，桌面端不导入），正确落点是 cordis.patch.yml；重新接入会自动迁移并清理旧段"
			item.ConfigPath = displayPath
			item.AutoFixable = applyFixable
			item.FixActionID = fixActionOrEmpty(applyFixable, WizardFixApplyPlatform)
			item.ManualGuide = manualOrEmpty(applyFixable, applyManual)
			return item
		}
		credRaw := fsutil.ReadFileString(creds.Path)
		if strings.Contains(credRaw, "OHLAO_API_KEY") && !strings.Contains(credRaw, "refs:") {
			item.Status = WizardWarn
			item.Title = "DSH NEXT 凭据为旧扁平格式"
			item.Detail = ".credentials.yaml 仍是旧扁平格式，当前版为 version: 1 + refs: 嵌套；重新接入会自动迁移"
			item.AutoFixable = applyFixable
			item.FixActionID = fixActionOrEmpty(applyFixable, WizardFixApplyPlatform)
			item.ManualGuide = manualOrEmpty(applyFixable, applyManual)
			return item
		}
		item.Status = WizardOK
		item.Detail = "主配置在 cordis.patch.yml，无旧落点残留"
		return item
	}
	if displayPath == "" {
		item.Status = WizardUnknown
		item.Detail = "无法解析主配置路径（客户端目录未定位），落点未判定"
		return item
	}
	item.Status = WizardOK
	item.Detail = "主配置落点 " + displayPath + "，无已知旧落点残留"
	return item
}

func wizardSyntaxItem(meta platforms.PlatformMeta, files []DoctorWizardFile, configured, applyFixable bool, applyManual, home string) DoctorWizardItem {
	item := DoctorWizardItem{
		ID: meta.ID + ":" + WizardKindConfigSyntax, Kind: WizardKindConfigSyntax,
		Title: meta.Name + " 配置语法",
	}
	if len(files) == 0 {
		item.Status = WizardUnknown
		item.Detail = "无可校验的配置文件（配置在客户端内部存储或路径未定位）"
		return item
	}
	var problems []*wizardSyntaxProblem
	checked := 0
	for _, fl := range files {
		if fl.Format == "text" || fl.Path == "" {
			continue
		}
		if _, err := os.Stat(fl.Path); err != nil {
			continue
		}
		checked++
		if p := wizardCheckFileSyntax(fl); p != nil {
			problems = append(problems, p)
		}
	}
	if len(problems) == 0 {
		item.Status = WizardOK
		if checked == 0 {
			item.Detail = "配置文件尚不存在（未接入时正常，接入时自动创建）"
		} else {
			item.Detail = fmt.Sprintf("已校验 %d 个配置文件，语法正常", checked)
		}
		return item
	}
	parts := make([]string, 0, len(problems))
	onlyWarnings := true
	for _, p := range problems {
		parts = append(parts, wizardDisplayPath(p.File.Path, home)+"："+p.Reason)
		if !p.Warning {
			onlyWarnings = false
		}
		item.brokenFiles = append(item.brokenFiles, p.File)
	}
	item.ConfigPath = wizardDisplayPath(problems[0].File.Path, home)
	if onlyWarnings {
		item.Status = WizardWarn
	} else {
		item.Status = WizardError
	}
	item.Title = meta.Name + " 配置文件损坏"
	item.Detail = strings.Join(parts, "；")
	// 可自动修复条件：全部为精准可修复（BOM/尾逗号）时无需 Key；
	// 含真损坏时需备份后重置并重新接入，必须有 Key 可重写。
	allRepairable := true
	for _, p := range problems {
		if !p.Repairable && !p.Warning {
			allRepairable = false
		}
	}
	if allRepairable || applyFixable {
		item.AutoFixable = true
		item.FixActionID = WizardFixRepairSyntax
		if !allRepairable {
			item.Detail += "；自动修复将先备份原文件，再重置损坏文件并重新写入接入配置（原内容可在备份中找回）"
		}
	} else {
		item.ManualGuide = "先添加/绑定 OHLAO Key 后可自动修复（备份后重置并重新接入）；或手动修正语法错误后重启客户端"
		if applyManual != "" && !strings.Contains(item.ManualGuide, applyManual) {
			item.ManualGuide += "。" + applyManual
		}
	}
	return item
}

func wizardVersionItem(meta platforms.PlatformMeta, env *DoctorWizardEnv) DoctorWizardItem {
	item := DoctorWizardItem{
		ID: meta.ID + ":" + WizardKindVersion, Kind: WizardKindVersion,
		Title: meta.Name + " 版本", MinVersion: env.MinVersions[meta.ID],
	}
	exe := env.Executable(meta.ID)
	version, err := env.VersionProbe(meta.ID, exe)
	version = strings.TrimSpace(version)
	item.Version = version
	switch {
	case err != nil || version == "":
		item.Status = WizardUnknown
		reason := "无法获取版本号"
		if err != nil {
			reason = err.Error()
		}
		item.Detail = reason + "，版本新旧未判定"
	case item.MinVersion == "":
		item.Status = WizardUnknown
		item.Detail = fmt.Sprintf("当前版本 %s；未设定该端最低版本基线，未判定新旧", version)
	default:
		cmp, ok := wizardCompareVersions(version, item.MinVersion)
		switch {
		case !ok:
			item.Status = WizardUnknown
			item.Detail = fmt.Sprintf("当前版本 %s 无法与基线 %s 比较", version, item.MinVersion)
		case cmp < 0:
			item.Status = WizardWarn
			item.Title = meta.Name + " 版本太旧"
			item.Detail = fmt.Sprintf("当前版本 %s，低于建议最低版本 %s，旧版可能不支持当前接入方式", version, item.MinVersion)
			item.ManualGuide = "在软件安装页更新到最新版，或按官方渠道升级后重新运行诊断；" + meta.InstallHint
		default:
			item.Status = WizardOK
			item.Detail = fmt.Sprintf("当前版本 %s，不低于建议最低版本 %s", version, item.MinVersion)
		}
	}
	return item
}

// ---------- 自动修复（备份 -> 修复 -> 复检） ----------

type DoctorWizardFixResult struct {
	ItemID       string             `json:"itemId"`
	FixActionID  string             `json:"fixActionId,omitempty"`
	Attempted    bool               `json:"attempted"`
	Success      bool               `json:"success"`
	BeforeStatus DoctorWizardStatus `json:"beforeStatus,omitempty"`
	AfterStatus  DoctorWizardStatus `json:"afterStatus,omitempty"`
	BeforeDetail string             `json:"beforeDetail,omitempty"`
	AfterDetail  string             `json:"afterDetail,omitempty"`
	BackupID     string             `json:"backupId,omitempty"` // 时间戳备份目录名
	BackupFiles  int                `json:"backupFiles,omitempty"`
	UndoToken    string             `json:"undoToken,omitempty"` // doctor_heal 修复的撤销凭证
	Message      string             `json:"message"`
	ManualGuide  string             `json:"manualGuide,omitempty"`
}

type DoctorWizardFixResponse struct {
	OK      bool                    `json:"ok"`
	Results []DoctorWizardFixResult `json:"results"`
	Summary DoctorWizardSummary     `json:"summary"` // 修复后全量复检汇总
}

// FixDoctorWizardItems 批量修复：逐项诊断->备份->修复->复检，
// 返回每项前后状态。不可自动修复/已正常/不存在的项不执行写入。
func FixDoctorWizardItems(env *DoctorWizardEnv, itemIDs []string) DoctorWizardFixResponse {
	env = wizardEnvOrDefault(env)
	env.probeCache = &wizardProbeCache{m: map[string]DoctorProbeResult{}}
	doctorWizardMu.Lock()
	defer doctorWizardMu.Unlock()

	// 批量修复按依赖排序：先修语法/落点，再重新接入，避免 configured 先于 syntax 失败。
	ordered := append([]string(nil), itemIDs...)
	priority := func(id string) int {
		switch {
		case strings.HasSuffix(id, ":config_syntax"):
			return 0
		case strings.HasSuffix(id, ":config_location"):
			return 1
		case strings.HasPrefix(id, "global:heal"):
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return priority(ordered[i]) < priority(ordered[j]) })

	resp := DoctorWizardFixResponse{OK: true, Results: []DoctorWizardFixResult{}}
	seen := map[string]bool{}
	for _, rawID := range ordered {
		id := strings.TrimSpace(rawID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		res := fixOneWizardItem(env, id)
		if !res.Success {
			resp.OK = false
		}
		resp.Results = append(resp.Results, res)
	}
	resp.Summary = DiagnoseDoctorWizard(env).Summary
	return resp
}

func findWizardItem(result DoctorWizardResult, id string) *DoctorWizardItem {
	for i := range result.Items {
		if result.Items[i].ID == id {
			return &result.Items[i]
		}
	}
	return nil
}

func fixOneWizardItem(env *DoctorWizardEnv, id string) DoctorWizardFixResult {
	before := DiagnoseDoctorWizard(env)
	item := findWizardItem(before, id)
	if item == nil {
		return DoctorWizardFixResult{
			ItemID: id, Success: false,
			Message: "未找到该诊断项（可能已恢复或 id 无效），请刷新诊断后重试",
		}
	}
	res := DoctorWizardFixResult{
		ItemID: id, FixActionID: item.FixActionID,
		BeforeStatus: item.Status, BeforeDetail: item.Detail,
		ManualGuide: item.ManualGuide,
	}
	if item.Status == WizardOK {
		res.Success = true
		res.AfterStatus, res.AfterDetail = item.Status, item.Detail
		res.Message = "该项已正常，无需修复"
		return res
	}
	if !item.AutoFixable || item.FixActionID == "" {
		res.AfterStatus, res.AfterDetail = item.Status, item.Detail
		res.Message = "该项不可自动修复，请按手动指引处理"
		return res
	}

	res.Attempted = true
	var fixErr error
	switch item.FixActionID {
	case WizardFixHeal:
		var errs []string
		var undo string
		_, errs, undo, _ = env.HealApply([]string{item.healIssueID})
		res.UndoToken = undo
		if len(errs) > 0 {
			fixErr = fmt.Errorf("%s", strings.Join(errs, "；"))
		}
	case WizardFixApplyPlatform, WizardFixRepairSyntax:
		backupID, backupFiles, berr := wizardBackupPlatformFiles(env, item)
		res.BackupID, res.BackupFiles = backupID, backupFiles
		if berr != nil {
			fixErr = fmt.Errorf("修复前备份失败，已中止写入: %w", berr)
			break
		}
		if item.FixActionID == WizardFixRepairSyntax {
			fixErr = wizardRepairSyntax(env, item)
		} else {
			fixErr = wizardApplyPlatform(env, item.PlatformID)
		}
	default:
		fixErr = fmt.Errorf("未知修复动作 %s", item.FixActionID)
	}

	after := DiagnoseDoctorWizard(env)
	afterItem := findWizardItem(after, id)
	if afterItem != nil {
		res.AfterStatus, res.AfterDetail = afterItem.Status, afterItem.Detail
		if res.ManualGuide == "" {
			res.ManualGuide = afterItem.ManualGuide
		}
	} else {
		// heal 项修复后从清单消失即视为通过。
		res.AfterStatus, res.AfterDetail = WizardOK, "复检未再发现该问题"
	}
	// 脱敏修复错误（apply 链路可能带 endpoint/Key 片段）。
	if fixErr != nil {
		_, key, _, _ := env.KeyForPlatform(item.PlatformID)
		res.Message = "修复失败：" + wizardSanitizeText(fixErr.Error(), env.HomeDir, []string{key})
		res.Success = false
		return res
	}
	res.Success = res.AfterStatus == WizardOK
	if res.Success {
		res.Message = "修复完成，复检通过"
		if res.BackupID != "" {
			res.Message += fmt.Sprintf("（原文件已备份至 %s，共 %d 个）", res.BackupID, res.BackupFiles)
		}
	} else {
		res.Message = "修复已执行但复检未通过，请查看复检说明或按手动指引处理"
		if res.BackupID != "" {
			res.Message += fmt.Sprintf("（原文件备份 %s）", res.BackupID)
		}
	}
	return res
}

func wizardApplyPlatform(env *DoctorWizardEnv, platformID string) error {
	ep, key, label, ok := env.KeyForPlatform(platformID)
	if !ok || key == "" {
		return fmt.Errorf("未绑定可用 Key，无法写入接入配置")
	}
	if ep == "" {
		return fmt.Errorf("未配置节点地址，无法写入接入配置")
	}
	if can, reason := env.CanAutoApply(platformID); !can {
		return fmt.Errorf("%s", reason)
	}
	wizardApplyModels = env.FetchModels(platformID, ep, key)
	defer func() { wizardApplyModels = nil }()
	var err error
	if safeWizardCall(func() { err = env.ApplyPlatform(platformID, ep, key, label) }) {
		return fmt.Errorf("接入写入异常（已隔离），请到该端页面手动一键接入")
	}
	return err
}

// wizardRepairSyntax：精准可修复的（BOM/尾逗号/非标注释）原样修复保留内容；
// 真损坏文件备份后重置为空结构，再重新写入接入配置。
func wizardRepairSyntax(env *DoctorWizardEnv, item *DoctorWizardItem) error {
	needReapply := false
	for _, fl := range item.brokenFiles {
		raw, err := os.ReadFile(fl.Path)
		if err != nil {
			continue
		}
		if fl.Format == "json" || fl.Format == "jsonc" {
			if repaired, need, _ := removeBOMAndTrailingCommasPreserveLayout(raw, fl.Format == "jsonc"); need {
				if err := fsutil.AtomicWriteFile(fl.Path, repaired, 0o600); err != nil {
					return err
				}
				continue
			}
		}
		if fl.Format == "env" {
			// env 畸形行不阻断：重新接入 upsert 正确键值即可，保留原行。
			needReapply = true
			continue
		}
		// 真损坏：重置为空结构（原内容已在时间戳备份中）。
		empty := []byte{}
		if fl.Format == "json" || fl.Format == "jsonc" {
			empty = []byte("{}\n")
		}
		if err := fsutil.AtomicWriteFile(fl.Path, empty, 0o600); err != nil {
			return err
		}
		needReapply = true
	}
	if needReapply {
		return wizardApplyPlatform(env, item.PlatformID)
	}
	return nil
}

// wizardBackupPlatformFiles 把该端现有配置文件复制到
// <BackupRoot>/<YYYYMMDD-HHMMSS>-<seq>-<platformId>/，并写 manifest.json。
// manifest 含真实路径仅供本机恢复（0600），不进入诊断报告。
func wizardBackupPlatformFiles(env *DoctorWizardEnv, item *DoctorWizardItem) (string, int, error) {
	var existing []DoctorWizardFile
	for _, fl := range item.files {
		if fl.Path == "" {
			continue
		}
		if st, err := os.Stat(fl.Path); err == nil && !st.IsDir() {
			existing = append(existing, fl)
		}
	}
	if len(existing) == 0 {
		return "", 0, nil
	}
	doctorWizardBackupSeq++
	backupID := fmt.Sprintf("%s-%d-%s", env.Now().Format("20060102-150405"), doctorWizardBackupSeq, item.PlatformID)
	dir := filepath.Join(env.BackupRoot, backupID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, err
	}
	type manifestEntry struct {
		Stored string `json:"stored"`
		Source string `json:"source"`
		Role   string `json:"role"`
	}
	manifest := struct {
		BackupID  string          `json:"backupId"`
		CreatedAt string          `json:"createdAt"`
		ItemID    string          `json:"itemId"`
		Files     []manifestEntry `json:"files"`
	}{BackupID: backupID, CreatedAt: env.Now().Format(time.RFC3339), ItemID: item.ID}
	for i, fl := range existing {
		raw, err := os.ReadFile(fl.Path)
		if err != nil {
			return "", 0, err
		}
		stored := fmt.Sprintf("f%02d-%s", i+1, filepath.Base(fl.Path))
		if err := writeSecureSnapshotFile(filepath.Join(dir, stored), raw); err != nil {
			return "", 0, err
		}
		manifest.Files = append(manifest.Files, manifestEntry{Stored: stored, Source: fl.Path, Role: fl.Role})
	}
	if raw, err := fsutil.MarshalJSONPrettyNoEscape(manifest); err == nil {
		_ = writeSecureSnapshotFile(filepath.Join(dir, "manifest.json"), raw)
	}
	return backupID, len(existing), nil
}

// ---------- 脱敏诊断报告 ----------

type DoctorReport struct {
	Schema      string                       `json:"schema"`
	GeneratedAt string                       `json:"generatedAt"`
	OS          string                       `json:"os"`
	Arch        string                       `json:"arch"`
	AppVersion  string                       `json:"appVersion,omitempty"`
	Summary     DoctorWizardSummary          `json:"summary"`
	Platforms   []DoctorWizardPlatformRollup `json:"platforms"`
	Items       []DoctorWizardItem           `json:"items"`
	Redaction   string                       `json:"redaction"`
}

// BuildDoctorReport 生成脱敏报告。诊断项在生成时已脱敏；
// 这里再对序列化结果做一遍密钥门禁校验，命中则进一步掩码后复检。
func BuildDoctorReport(env *DoctorWizardEnv) DoctorReport {
	res := DiagnoseDoctorWizard(env)
	return DoctorReport{
		Schema:      "tomodesk-doctor-report/v1",
		GeneratedAt: res.GeneratedAt,
		OS:          res.OS,
		Arch:        res.Arch,
		AppVersion:  res.AppVersion,
		Summary:     res.Summary,
		Platforms:   res.Platforms,
		Items:       res.Items,
		Redaction:   "Key/token/密码已掩码，用户主目录已替换为 ~，endpoint 仅保留 host；报告不含配置文件内容",
	}
}

func (r DoctorReport) JSON() ([]byte, error) {
	raw, err := fsutil.MarshalJSONPrettyNoEscape(r)
	if err != nil {
		return nil, err
	}
	if err := VerifyZeroSecretsGate(raw); err != nil {
		// 兜底：对疑似明文再掩码一轮；仍命中则拒绝输出，避免把明文发出去。
		raw = []byte(wizardSanitizeText(string(raw), "", nil))
		if err2 := VerifyZeroSecretsGate(raw); err2 != nil {
			return nil, fmt.Errorf("诊断报告脱敏门禁未通过，已拒绝生成: %w", err2)
		}
	}
	return raw, nil
}

func (r DoctorReport) Markdown() string {
	var b strings.Builder
	b.WriteString("# 接入诊断报告\n\n")
	fmt.Fprintf(&b, "- 生成时间：%s\n- 系统：%s/%s\n", r.GeneratedAt, r.OS, r.Arch)
	if r.AppVersion != "" {
		fmt.Fprintf(&b, "- 助手版本：%s\n", r.AppVersion)
	}
	fmt.Fprintf(&b, "- 汇总：共 %d 项，正常 %d，警告 %d，错误 %d，未判定 %d，其中可自动修复 %d 项\n",
		r.Summary.Total, r.Summary.OK, r.Summary.Warn, r.Summary.Error, r.Summary.Unknown, r.Summary.AutoFixable)
	b.WriteString("- 脱敏：" + r.Redaction + "\n")

	writeItems := func(title string, items []DoctorWizardItem) {
		if len(items) == 0 {
			return
		}
		b.WriteString("\n## " + title + "\n\n")
		b.WriteString("| 检查项 | 状态 | 说明 | 修复 |\n|---|---|---|---|\n")
		for _, item := range items {
			fix := "—"
			if item.AutoFixable && item.Status != WizardOK {
				fix = "可自动修复（" + item.FixActionID + "）"
			} else if item.ManualGuide != "" && item.Status != WizardOK {
				fix = "手动：" + item.ManualGuide
			}
			detail := item.Detail
			if item.ConfigPath != "" {
				detail += "（" + item.ConfigPath + "）"
			}
			if item.KeyMask != "" {
				detail += " Key " + item.KeyMask
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
				mdEscape(item.Title), item.Status, mdEscape(detail), mdEscape(fix))
		}
	}

	var global []DoctorWizardItem
	byPlatform := map[string][]DoctorWizardItem{}
	for _, item := range r.Items {
		if item.Scope == "global" {
			global = append(global, item)
		} else {
			byPlatform[item.PlatformID] = append(byPlatform[item.PlatformID], item)
		}
	}
	writeItems("全局", global)
	for _, p := range r.Platforms {
		title := fmt.Sprintf("%s（%s）", p.Name, p.ID)
		if p.Installed {
			title += " · 已安装"
		} else {
			title += " · 未安装"
		}
		if p.Configured {
			title += " · 已接入"
		}
		writeItems(title, byPlatform[p.ID])
	}
	b.WriteString("\n---\n由 " + cockpitBrandTitle() + " 诊断向导生成，可直接发给客服/开发者排查。\n")
	out := b.String()
	// Markdown 同样过脱敏兜底（诊断项已脱敏，这里防手动指引等拼接遗漏）。
	out = wizardSanitizeText(out, "", nil)
	return out
}

func mdEscape(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	return strings.ReplaceAll(s, "\n", " ")
}

// ---------- HTTP handlers（主线挂路由） ----------

func wizardHandlerEnv(r *http.Request) *DoctorWizardEnv {
	var env *DoctorWizardEnv
	if DoctorWizardEnvOverride != nil {
		cp := *DoctorWizardEnvOverride
		env = &cp
	} else {
		env = &DoctorWizardEnv{}
	}
	if r != nil {
		if p := strings.TrimSpace(r.URL.Query().Get("probe")); p == "0" || strings.EqualFold(p, "false") {
			env.SkipProbe = true
		}
	}
	return env
}

// HandleDoctorWizard GET /api/doctor/wizard[?probe=0]
func HandleDoctorWizard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	res := DiagnoseDoctorWizard(wizardHandlerEnv(r))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "wizard": res})
}

// HandleDoctorWizardFix POST /api/doctor/wizard/fix {itemIds:[...]}
func HandleDoctorWizardFix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ItemIDs []string `json:"itemIds"`
		IDs     []string `json:"ids"` // 兼容别名
	}
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&body); err != nil && err != io.EOF {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
			return
		}
	}
	ids := body.ItemIDs
	if len(ids) == 0 {
		ids = body.IDs
	}
	if len(ids) == 0 {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "itemIds 不能为空"})
		return
	}
	if len(ids) > 64 {
		ids = ids[:64]
	}
	resp := FixDoctorWizardItems(wizardHandlerEnv(r), ids)
	if host.EmitLog != nil {
		fixed := 0
		for _, res := range resp.Results {
			if res.Attempted && res.Success {
				fixed++
			}
		}
		if fixed > 0 {
			host.EmitLog(fmt.Sprintf("诊断向导已修复 %d 项（原文件已备份）", fixed), "ok")
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

// HandleDoctorReport GET /api/doctor/report?format=md|json[&probe=0]（下载）
func HandleDoctorReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "md"
	}
	report := BuildDoctorReport(wizardHandlerEnv(r))
	stamp := time.Now().Format("20060102-150405")
	switch format {
	case "json":
		raw, err := report.JSON()
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"tomodesk-doctor-report-%s.json\"", stamp))
		_, _ = w.Write(raw)
	case "md", "markdown":
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"tomodesk-doctor-report-%s.md\"", stamp))
		_, _ = io.WriteString(w, report.Markdown())
	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "format 仅支持 md 或 json"})
	}
}
