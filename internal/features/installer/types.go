package installer

import (
	"context"
	"fmt"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
	"net/http"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	maxBootstrapArchiveBytes = 320 << 20 // 320 MB 硬上限，防止异常超大响应占满磁盘
	maxBootstrapMetaBytes    = 8 << 20   // 8 MB 清单/校验文件上限
	maxBootstrapJobLogs      = 120
	maxBootstrapJobHistory   = 40
	bootstrapHelloTimeout    = 12 * time.Second
	nisooMobileMetaTTL       = 10 * time.Minute
)

// 允许直连下载或打开的官方受信任 HTTPS 域名白名单（严禁前端自定义 URL）
var allowedBootstrapDownloadHosts = map[string]bool{
	"nodejs.org":                           true,
	"npmmirror.com":                        true,
	"cdn.npmmirror.com":                    true,
	"registry.npmjs.org":                   true,
	"registry.npmmirror.com":               true,
	"api.github.com":                       true,
	"github.com":                           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
	"codeload.github.com":                  true,
	"claude.ai":                            true,
	"www.claude.ai":                        true,
	"claude.com":                           true,
	"www.claude.com":                       true,
	"anthropic.com":                        true,
	"www.anthropic.com":                    true,
	"storage.googleapis.com":               true,
	"openai.com":                           true,
	"www.openai.com":                       true,
	"cdn.openai.com":                       true,
	"opencode.ai":                          true,
	"www.opencode.ai":                      true,
	"cherry-ai.com":                        true,
	"www.cherry-ai.com":                    true,
	"chatboxai.app":                        true,
	"www.chatboxai.app":                    true,
	"download.chatboxai.app":               true,
	"antigravity.google":                   true,
	"dl.google.com":                        true,
	"ai.google.dev":                        true,
	"www.cursor.com":                       true,
	"cursor.com":                           true,
	"downloads.cursor.com":                 true,
	"opencat.app":                          true,
	"www.opencat.app":                      true,
	"usemagpie.ai":                         true,
	"deepseek.com":                         true,
	"www.deepseek.com":                     true,
	"platform.deepseek.com":                true,
	"zed.dev":                              true,
	"www.zed.dev":                          true,
	"openclaw.ai":                          true,
	"www.openclaw.ai":                      true,
	"factory.ai":                           true,
	"www.factory.ai":                       true,
	"app.factory.ai":                       true,
	"codebuddy.ai":                         true,
	"www.codebuddy.ai":                     true,
	"copilot.tencent.com":                  true,
	"kimi.com":                             true,
	"www.kimi.com":                         true,
	"aider.chat":                           true,
	"www.aider.chat":                       true,
	"marketplace.visualstudio.com":         true,
	"open-vsx.org":                         true,
	"code.visualstudio.com":                true,
	"update.code.visualstudio.com":         true,
	"git-scm.com":                          true,
	"craft.ohlaoai.com":                    true,
	"nisoogo.cv":                           true,
	"www.nisoogo.cv":                       true,
	"craft.nisoogo.cv":                     true,
}

var extraBootstrapAllowedHosts = []string{
	"zed.dev",
	"www.zed.dev",
	"openclaw.ai",
	"www.openclaw.ai",
	"factory.ai",
	"www.factory.ai",
	"app.factory.ai",
	"codebuddy.ai",
	"www.codebuddy.ai",
	"copilot.tencent.com",
	"kimi.com",
	"www.kimi.com",
	"aider.chat",
	"www.aider.chat",
	"marketplace.visualstudio.com",
	"open-vsx.org",
	"code.visualstudio.com",
	"update.code.visualstudio.com",
}

func init() {
	for _, h := range extraBootstrapAllowedHosts {
		allowedBootstrapDownloadHosts[h] = true
	}
}

var (
	sha256HexExactRe  = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
	npmCmdNodeEntryRe = regexp.MustCompile(`(?i)%(?:~dp0|dp0)%[\\/](node_modules[\\/][^"\r\n]+\.(?:c?js|mjs))`)

	BootstrapHookMu                sync.RWMutex
	BootstrapConfigurePlatformHook func(platformID string) error
	BootstrapConfigureHookCustom   bool
	BootstrapDetectExecutableHook  func(platformID string) string
	BootstrapDetectHookCustom      bool

	bootstrapNodeMu sync.Mutex
	tidyMu          sync.Mutex

	BootstrapJobsMu  sync.Mutex
	bootstrapJobSeq  uint64
	BootstrapJobsMap = map[string]*BootstrapInstallJob{}
	BootstrapJobsOrd []string

	NisooMobileCacheMu  sync.Mutex
	NisooMobileAPKURL   string
	NisooMobileAPKName  string
	NisooMobileCachedAt time.Time

	// 可注入测试接缝（生产环境保持默认安全实现，go test 下零系统副作用）
	BootstrapTargetOS                = runtime.GOOS
	BootstrapTargetArch              = runtime.GOARCH
	BootstrapHTTPTransport           http.RoundTripper
	BootstrapAllowLoopbackHTTPInTest bool
	BootstrapNodeDistSourcesOverride []string
	BootstrapNpmRegistriesOverride   []string
	BootstrapGitHubAPIBaseOverride   string
	BootstrapCmdRunnerOverride       func(ctx context.Context, name string, args []string, extraEnv []string) (string, error)
	BootstrapPersistUserPathOverride func(dirs []string) error
	BootstrapOpenURLOverride         func(rawURL string) error
	BootstrapShortcutOverride        func(targetExe, shortcutTitle string) error
	BootstrapLaunchRunnerOverride    func(app BootstrapAppCatalogItem, exePath, workDir string) (string, error)
	BootstrapLookPathOverride        func(file string) (string, error)
)

// RegisterBootstrapPlatformHooks 供单测或外部显式挂载（或还原）单平台配置与可执行路径探测钩子
func RegisterBootstrapPlatformHooks(configureFn func(platformID string) error, detectExeFn func(platformID string) string) {
	BootstrapHookMu.Lock()
	defer BootstrapHookMu.Unlock()
	BootstrapConfigurePlatformHook = configureFn
	BootstrapConfigureHookCustom = configureFn != nil
	BootstrapDetectExecutableHook = detectExeFn
	BootstrapDetectHookCustom = detectExeFn != nil
}

// ensureDefaultBootstrapHooks 仅在尚未注册自定义钩子时挂载默认实现，绝不覆盖单测注入的 Mock 钩子
func EnsureDefaultBootstrapHooks() {
	BootstrapHookMu.Lock()
	defer BootstrapHookMu.Unlock()
	if BootstrapConfigurePlatformHook == nil {
		BootstrapConfigurePlatformHook = platforms.ConfigureSinglePlatformDefault
		BootstrapConfigureHookCustom = false
	}
	if BootstrapDetectExecutableHook == nil {
		BootstrapDetectExecutableHook = platforms.DetectPlatformExecutable
		BootstrapDetectHookCustom = false
	}
}

// tidySyncSinglePlatformQuiet 供环境整理批量静默对齐密钥使用：对 Antigravity 仅更新网关配置绝不调 applyShim 杀进程
func TidySyncSinglePlatformQuiet(platformID string) error {
	norm := strings.ToLower(strings.TrimSpace(platformID))
	BootstrapHookMu.RLock()
	hook := BootstrapConfigurePlatformHook
	isCustom := BootstrapConfigureHookCustom
	BootstrapHookMu.RUnlock()

	if isCustom && hook != nil {
		return hook(norm)
	}
	if norm == "antigravity" {
		dir := host.ResolveAGDir()
		if dir == "" {
			return fmt.Errorf("未检测到 Antigravity 安装目录")
		}
		ep := textutil.NormalizeGatewayURL(host.ActiveEndpoint())
		if ep == "" {
			ep = host.DefaultEndpoint()
		}
		entry, hasKey := platforms.ResolvePlatformKeyEntry("antigravity")
		if !hasKey || strings.TrimSpace(entry.Key) == "" {
			k := strings.TrimSpace(host.CurrentKey())
			if k == "" {
				return fmt.Errorf("尚未配置默认密钥")
			}
			entry = coresettings.KeyEntry{Key: k, Label: "OHLAO"}
		}
		platforms.SetPlatformMode("antigravity", "gateway")
		_, err := host.WriteGatewayConfig(dir, ep, entry.Key)
		return err
	}
	return AutoConfigureInstalledApp(norm)
}

// ---------- 数据契约定义 ----------

type BootstrapPrereqStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	PlainDesc      string `json:"plainDesc"`
	Installed      bool   `json:"installed"`
	Version        string `json:"version"`
	Path           string `json:"path"`
	Source         string `json:"source"` // "portable" | "system" | ""
	CanAutoInstall bool   `json:"canAutoInstall"`
}

type BootstrapAppCatalogItem struct {
	AppID           string `json:"appId"`
	Name            string `json:"name"`
	Group           string `json:"group"`         // "chat" | "desktop" | "cli" | "mobile"
	CategoryLabel   string `json:"categoryLabel"` // "桌面对话" | "图形编程" | "终端工具"
	BeginnerBadge   string `json:"beginnerBadge"`
	PlainIntro      string `json:"plainIntro"`
	InstallMethod   string `json:"installMethod"` // "github_release_verified" | "pkg_or_release" | "npm_global" | "official_guide"
	NeedsNode       bool   `json:"needsNode"`
	CanAutoInstall  bool   `json:"canAutoInstall"`
	CanDirectLaunch bool   `json:"canDirectLaunch"`
	Installed       bool   `json:"installed"`
	Configured      bool   `json:"configured"`
	ExePath         string `json:"exePath,omitempty"`
	OfficialURL     string `json:"officialUrl,omitempty"`
	DesktopURL      string `json:"desktopUrl,omitempty"`

	// 内部白名单元数据（绝不由前端传入）
	winGetID       string
	brewFormula    string
	brewCask       string
	npmPackage     string
	pyPackage      string
	cliBinName     string
	githubRepo     string
	requireSHA     bool
	preferAssetKw  string
	configTargetID string
}

type bootstrapMobileAppItem struct {
	AppID                string   `json:"appId"`
	Name                 string   `json:"name"`
	Platforms            []string `json:"platforms"`
	Badge                string   `json:"badge"`
	PlainIntro           string   `json:"plainIntro"`
	OfficialURL          string   `json:"officialUrl"`
	DownloadURL          string   `json:"downloadUrl"`
	QRURL                string   `json:"qrUrl"`
	APKDownloadSupported bool     `json:"apkDownloadSupported"`
	DownloadedPath       string   `json:"downloadedPath,omitempty"`
}

type bootstrapMobileConnectGuide struct {
	Endpoint          string   `json:"endpoint"`
	BaseURLOpenAI     string   `json:"baseUrlOpenAI"`
	BaseURLAnthropic  string   `json:"baseUrlAnthropic"`
	BaseURLGemini     string   `json:"baseUrlGemini"`
	DefaultModel      string   `json:"defaultModel"`
	RecommendedModels []string `json:"recommendedModels"`
	HasConfiguredKey  bool     `json:"hasConfiguredKey"`
	KeyMask           string   `json:"keyMask,omitempty"`
	Steps             []string `json:"steps"`
}

// ConfigTargetID returns the underlying platform config target ID.
func (it BootstrapAppCatalogItem) ConfigTargetID() string { return it.configTargetID }

type BootstrapExecOutcome struct {
	ExePath    string
	SavedPath  string
	GuidedOnly bool
	GuideNote  string
}

type BootstrapInstallJob struct {
	JobID         string   `json:"jobId"`
	AppID         string   `json:"appId"`
	AppName       string   `json:"appName"`
	Status        string   `json:"status"` // "running" | "succeeded" | "failed" | "cancelled"
	ProgressPct   int      `json:"progressPct"`
	StageLabel    string   `json:"stageLabel"`
	Logs          []string `json:"logs"`
	Error         string   `json:"error,omitempty"`
	AutoConfigure bool     `json:"autoConfigure"`
	Configured    bool     `json:"configured"`
	ConfigNote    string   `json:"configNote,omitempty"`
	GuidedOnly    bool     `json:"guidedOnly,omitempty"`
	CanLaunch     bool     `json:"canLaunch"`
	ExePath       string   `json:"exePath,omitempty"`
	SavedPath     string   `json:"savedPath,omitempty"`
	StartedAt     string   `json:"startedAt"`
	FinishedAt    string   `json:"finishedAt,omitempty"`
	UpdatedUnixMs int64    `json:"updatedUnixMs"`

	cancel context.CancelFunc
}

func (j *BootstrapInstallJob) snapshot() BootstrapInstallJob {
	cp := *j
	cp.Logs = append([]string{}, j.Logs...)
	cp.cancel = nil
	return cp
}

// 硬编码桌面与终端客户端白名单目录（文案克制平实，全部指向真实官方地址）
var BootstrapCatalogTemplate = []BootstrapAppCatalogItem{
	{
		AppID:           "nisoo",
		Name:            "Nisoo · 阿栖",
		Group:           "chat",
		CategoryLabel:   "桌面对话",
		BeginnerBadge:   "桌面对话",
		PlainIntro:      "轻量 AI 桌面对话客户端，安装后可直接进行日常问答、文本写作与资料整理。",
		InstallMethod:   "github_release_verified",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://github.com/margetrp-hub/nisoo/releases/latest",
		githubRepo:      "margetrp-hub/nisoo",
		requireSHA:      true,
		configTargetID:  "nisoo",
	},
	{
		AppID:           "cherry",
		Name:            "Cherry Studio",
		Group:           "chat",
		CategoryLabel:   "桌面对话",
		BeginnerBadge:   "知识库与对话",
		PlainIntro:      "支持本地知识库检索、文档问答、翻译与多模型切换的桌面对话软件。",
		InstallMethod:   "pkg_or_release",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://www.cherry-ai.com/download",
		winGetID:        "CherryHQ.CherryStudio",
		brewCask:        "cherry-studio",
		githubRepo:      "CherryHQ/cherry-studio",
		configTargetID:  "cherry",
	},
	{
		AppID:           "chatbox",
		Name:            "Chatbox",
		Group:           "chat",
		CategoryLabel:   "桌面对话",
		BeginnerBadge:   "轻量客户端",
		PlainIntro:      "界面简洁的跨平台桌面对话客户端，支持自定义接口地址与本地会话保存。",
		InstallMethod:   "pkg_or_release",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://chatboxai.app/zh#download",
		winGetID:        "Bin-Huang.Chatbox",
		brewCask:        "chatbox",
		githubRepo:      "chatboxai/chatbox",
		configTargetID:  "chatbox",
	},
	{
		AppID:           "antigravity",
		Name:            "Antigravity",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "官方桌面版",
		PlainIntro:      "Google 推出的图形界面 AI 编程工作台，支持自然语言生成项目与编辑代码。",
		InstallMethod:   "pkg_or_release",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://antigravity.google/download/",
		DesktopURL:      "https://antigravity.google/download/",
		winGetID:        "Google.Antigravity",
		brewCask:        "antigravity",
		configTargetID:  "antigravity",
	},
	{
		AppID:           "codex-desktop",
		Name:            "Codex 桌面版",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "官方桌面版",
		PlainIntro:      "OpenAI Codex 官方桌面编程端（与 CLI 共用 ~/.codex/config.toml），支持本地代码库可视化任务执行与变更审阅。",
		InstallMethod:   "pkg_or_release",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://openai.com/codex/",
		DesktopURL:      "https://openai.com/codex/",
		brewCask:        "codex",
		configTargetID:  "codex",
	},
	{
		AppID:           "claude-desktop",
		Name:            "Claude 桌面版",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "官方桌面版",
		PlainIntro:      "Anthropic 官方图形桌面客户端，支持直接对话、文件分析与本地 MCP 工具连接。",
		InstallMethod:   "pkg_or_release",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://claude.ai/download",
		DesktopURL:      "https://claude.ai/download",
		winGetID:        "Anthropic.Claude",
		brewCask:        "claude",
	},
	{
		AppID:           "opencode-desktop",
		Name:            "OpenCode 桌面版",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "官方桌面版",
		PlainIntro:      "OpenCode 官方独立图形桌面程序，提供可视化项目工作区与多会话管理。",
		InstallMethod:   "pkg_or_release",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://opencode.ai/download",
		DesktopURL:      "https://opencode.ai/download",
		brewCask:        "opencode",
		githubRepo:      "anomalyco/opencode",
		preferAssetKw:   "desktop",
		configTargetID:  "opencode",
	},
	{
		AppID:           "cursor",
		Name:            "Cursor 编辑器",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "代码编辑器",
		PlainIntro:      "集成 AI 对话与多文件协同修改功能的桌面代码编辑器。",
		InstallMethod:   "pkg_or_release",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://www.cursor.com/downloads",
		DesktopURL:      "https://www.cursor.com/downloads",
		winGetID:        "Anysphere.Cursor",
		brewCask:        "cursor",
	},
	{
		AppID:           "zed",
		Name:            "Zed",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "代码编辑器",
		PlainIntro:      "基于 Rust 构建的图形代码编辑器，内置多模型对话与代码内联编辑面板。",
		InstallMethod:   "pkg_or_release",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://zed.dev/download",
		DesktopURL:      "https://zed.dev/download",
		winGetID:        "ZedIndustries.Zed",
		brewCask:        "zed",
		githubRepo:      "zed-industries/zed",
		configTargetID:  "zed",
	},
	{
		AppID:           "vscode",
		Name:            "VS Code",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "官方桌面版",
		PlainIntro:      "Microsoft 官方图形代码编辑器，可搭配 Roo Code、Cline 等扩展连接大模型。",
		InstallMethod:   "pkg_or_release",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://code.visualstudio.com/Download",
		DesktopURL:      "https://code.visualstudio.com/Download",
		winGetID:        "Microsoft.VisualStudioCode",
		brewCask:        "visual-studio-code",
	},
	{
		AppID:           "roo-code",
		Name:            "Roo Code / Cline",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "编辑器扩展",
		PlainIntro:      "适用于 VS Code 与 Cursor 的开源自主编程扩展，支持双协议接口配置与多文件修改。",
		InstallMethod:   "ide_extension",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://github.com/RooCodeInc/Roo-Code",
		DesktopURL:      "https://code.visualstudio.com/Download",
		configTargetID:  "roo-code",
	},
	{
		AppID:           "claude",
		Name:            "Claude Code",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "Anthropic 官方命令行编程工具，支持读取本地工程目录、编辑文件与执行测试。",
		InstallMethod:   "npm_global",
		NeedsNode:       true,
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://claude.com/product/claude-code",
		DesktopURL:      "https://claude.ai/download",
		npmPackage:      "@anthropic-ai/claude-code",
		cliBinName:      "claude",
		configTargetID:  "claude",
	},
	{
		AppID:           "codex",
		Name:            "OpenAI Codex CLI",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "OpenAI 官方命令行编程工具，支持在本地代码目录中进行代码生成、重构与检查。",
		InstallMethod:   "npm_global",
		NeedsNode:       true,
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://openai.com/codex/",
		DesktopURL:      "https://openai.com/codex/",
		npmPackage:      "@openai/codex",
		cliBinName:      "codex",
		configTargetID:  "codex",
	},
	{
		AppID:           "gemini",
		Name:            "Gemini CLI",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "Google 官方开源命令行工具，适合长文档分析与多文件代码库辅助开发。",
		InstallMethod:   "npm_global",
		NeedsNode:       true,
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://github.com/google-gemini/gemini-cli",
		npmPackage:      "@google/gemini-cli",
		cliBinName:      "gemini",
		configTargetID:  "gemini",
	},
	{
		AppID:           "opencode",
		Name:            "OpenCode CLI",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "开源终端交互式编程工具，提供终端分屏面板与多模型切换。",
		InstallMethod:   "npm_global",
		NeedsNode:       true,
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://opencode.ai/download",
		DesktopURL:      "https://opencode.ai/download",
		npmPackage:      "opencode-ai",
		cliBinName:      "opencode",
		configTargetID:  "opencode",
	},
	{
		AppID:           "openclaw",
		Name:            "OpenClaw",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "开源终端智能体工具，支持多服务商模型合并配置与本地任务自动化执行。",
		InstallMethod:   "npm_global",
		NeedsNode:       true,
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://github.com/openclaw/openclaw",
		npmPackage:      "openclaw",
		cliBinName:      "openclaw",
		configTargetID:  "openclaw",
	},
	{
		AppID:           "droid",
		Name:            "Factory Droid",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "Factory 推出的终端软件工程智能体，支持自定义 Anthropic 与 OpenAI 兼容模型。",
		InstallMethod:   "npm_global",
		NeedsNode:       true,
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://factory.ai",
		npmPackage:      "@factory-ai/droid",
		cliBinName:      "droid",
		configTargetID:  "droid",
	},
	{
		AppID:           "qwen",
		Name:            "Qwen Code",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "通义千问开源命令行编程工具，支持代码库检索、多文件编辑与终端命令协作。",
		InstallMethod:   "npm_global",
		NeedsNode:       true,
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://github.com/QwenLM/qwen-code",
		npmPackage:      "@qwen-code/qwen-code",
		cliBinName:      "qwen",
		configTargetID:  "qwen",
	},
	{
		AppID:           "codebuddy",
		Name:            "CodeBuddy CLI",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "腾讯推出的命令行代码辅助工具，支持在终端内直接配置自定义模型服务商。",
		InstallMethod:   "npm_global",
		NeedsNode:       true,
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://www.codebuddy.ai",
		npmPackage:      "@tencent-ai/codebuddy-code",
		cliBinName:      "codebuddy",
		configTargetID:  "codebuddy",
	},
	{
		AppID:           "kimi",
		Name:            "Kimi Code",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "月之暗面推出的命令行编程工具，支持通过 Python 工具链安装与自定义网关配置。",
		InstallMethod:   "python_tool_or_guide",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://www.kimi.com/code",
		pyPackage:       "kimi-cli",
		cliBinName:      "kimi",
		configTargetID:  "kimi",
	},
	{
		AppID:           "aider",
		Name:            "Aider",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "基于 Git 版本管理的开源终端结对编程工具，每次修改可自动生成清晰的提交记录。",
		InstallMethod:   "python_tool_or_guide",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://aider.chat/",
		pyPackage:       "aider-chat",
		cliBinName:      "aider",
		configTargetID:  "aider",
	},
	{
		AppID:           "pi",
		Name:            "Pi Coding Agent",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "精简型命令行编码工具，支持自定义模型配置与本地文件操作。",
		InstallMethod:   "npm_global",
		NeedsNode:       true,
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://github.com/badlogic/pi-mono",
		npmPackage:      "@mariozechner/pi-coding-agent",
		cliBinName:      "pi",
		configTargetID:  "pi",
	},
	{
		AppID:           "dsh",
		Name:            "DSH NEXT",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "终端工具",
		PlainIntro:      "DeepSeek Harness 桌面端与命令行编程工具，支持自定义模型供应商与插件扩展。",
		InstallMethod:   "npm_global",
		NeedsNode:       true,
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://github.com/anywhere-labs/dsh-desktop",
		npmPackage:      "@deepseek-ai/dsh",
		cliBinName:      "dsh",
		configTargetID:  "dsh",
	},
	{
		AppID:           "magpie",
		Name:            "Magpie",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "协作工具",
		PlainIntro:      "支持多模型连接与协议导入的开发辅助工具。",
		InstallMethod:   "official_guide",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
		OfficialURL:     "https://usemagpie.ai",
		brewCask:        "magpie",
		cliBinName:      "magpie",
		configTargetID:  "magpie",
	},
}

// 手机端 App 官方白名单（Android / iOS）
var bootstrapMobileCatalogTemplate = []bootstrapMobileAppItem{
	{
		AppID:                "nisoo-mobile",
		Name:                 "Nisoo · 阿栖 手机版",
		Platforms:            []string{"Android"},
		Badge:                "Android 安装包",
		PlainIntro:           "Nisoo 官方 Android 客户端，支持手机端日常问答、拍照识图与随身记录。",
		OfficialURL:          "https://github.com/margetrp-hub/nisoo/releases/latest",
		DownloadURL:          "https://github.com/margetrp-hub/nisoo/releases/latest",
		QRURL:                "https://github.com/margetrp-hub/nisoo/releases/latest",
		APKDownloadSupported: true,
	},
	{
		AppID:                "chatbox-mobile",
		Name:                 "Chatbox 移动版",
		Platforms:            []string{"iOS", "Android"},
		Badge:                "iOS / Android",
		PlainIntro:           "Chatbox 官方移动端应用，支持填入自定义 OpenAI 兼容接口地址与模型。",
		OfficialURL:          "https://chatboxai.app/zh#download",
		DownloadURL:          "https://chatboxai.app/zh#download",
		QRURL:                "https://chatboxai.app/zh#download",
		APKDownloadSupported: false,
	},
	{
		AppID:                "cherry-mobile",
		Name:                 "Cherry Studio 移动版",
		Platforms:            []string{"Android", "iOS"},
		Badge:                "Android / iOS",
		PlainIntro:           "Cherry Studio 官方移动端应用，支持多模型对话与常用助手同步。",
		OfficialURL:          "https://www.cherry-ai.com/download",
		DownloadURL:          "https://www.cherry-ai.com/download",
		QRURL:                "https://www.cherry-ai.com/download",
		APKDownloadSupported: false,
	},
	{
		AppID:                "rikkahub",
		Name:                 "RikkaHub",
		Platforms:            []string{"Android"},
		Badge:                "Android 开源端",
		PlainIntro:           "原生 Android 对话客户端，支持 OpenAI、Anthropic 与 Gemini 接口协议。",
		OfficialURL:          "https://github.com/rikkahub/rikkahub/releases/latest",
		DownloadURL:          "https://github.com/rikkahub/rikkahub/releases/latest",
		QRURL:                "https://github.com/rikkahub/rikkahub/releases/latest",
		APKDownloadSupported: false,
	},
	{
		AppID:                "kelivo",
		Name:                 "Kelivo",
		Platforms:            []string{"Android", "iOS"},
		Badge:                "Android / iOS",
		PlainIntro:           "跨平台移动对话客户端，支持自定义服务商地址、流式输出与多模态识图。",
		OfficialURL:          "https://github.com/Chevey339/kelivo/releases/latest",
		DownloadURL:          "https://github.com/Chevey339/kelivo/releases/latest",
		QRURL:                "https://github.com/Chevey339/kelivo/releases/latest",
		APKDownloadSupported: false,
	},
	{
		AppID:                "opencat",
		Name:                 "OpenCat",
		Platforms:            []string{"iOS", "iPadOS", "macOS"},
		Badge:                "Apple 设备端",
		PlainIntro:           "面向 iPhone 与 iPad 的原生对话客户端，支持自定义接口地址连接。",
		OfficialURL:          "https://opencat.app",
		DownloadURL:          "https://opencat.app",
		QRURL:                "https://opencat.app",
		APKDownloadSupported: false,
	},
}

func LookupBootstrapCatalogItem(appID string) (BootstrapAppCatalogItem, bool) {
	norm := strings.ToLower(strings.TrimSpace(appID))
	for _, it := range BootstrapCatalogTemplate {
		if it.AppID == norm {
			return it, true
		}
	}
	if norm == "nisoo-mobile" {
		return BootstrapAppCatalogItem{
			AppID:         "nisoo-mobile",
			Name:          "Nisoo · 阿栖 Android 安装包",
			Group:         "mobile",
			CategoryLabel: "手机端应用",
			BeginnerBadge: "Android 安装包",
			PlainIntro:    "下载经过 SHA-256 校验的 Nisoo Android APK 至本地统一工作目录 downloads 文件夹。",
			InstallMethod: "github_release_verified",
			OfficialURL:   "https://github.com/margetrp-hub/nisoo/releases/latest",
			githubRepo:    "margetrp-hub/nisoo",
			requireSHA:    true,
		}, true
	}
	return BootstrapAppCatalogItem{}, false
}
