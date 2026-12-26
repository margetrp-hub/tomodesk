package runtime

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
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

func init() {
	if allowedOpenHTTPSHosts == nil {
		allowedOpenHTTPSHosts = map[string]bool{}
	}
	for _, host := range []string{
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
	} {
		allowedOpenHTTPSHosts[host] = true
		allowedBootstrapDownloadHosts[host] = true
	}
}

var (
	sha256HexExactRe  = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
	npmCmdNodeEntryRe = regexp.MustCompile(`(?i)%(?:~dp0|dp0)%[\\/](node_modules[\\/][^"\r\n]+\.(?:c?js|mjs))`)

	bootstrapHookMu                sync.RWMutex
	bootstrapConfigurePlatformHook func(platformID string) error
	bootstrapConfigureHookCustom   bool
	bootstrapDetectExecutableHook  func(platformID string) string
	bootstrapDetectHookCustom      bool

	bootstrapNodeMu sync.Mutex
	tidyMu          sync.Mutex

	bootstrapJobsMu  sync.Mutex
	bootstrapJobSeq  uint64
	bootstrapJobsMap = map[string]*bootstrapInstallJob{}
	bootstrapJobsOrd []string

	nisooMobileCacheMu  sync.Mutex
	nisooMobileAPKURL   string
	nisooMobileAPKName  string
	nisooMobileCachedAt time.Time

	// 可注入测试接缝（生产环境保持默认安全实现，go test 下零系统副作用）
	bootstrapTargetOS                = runtime.GOOS
	bootstrapTargetArch              = runtime.GOARCH
	bootstrapHTTPTransport           http.RoundTripper
	bootstrapAllowLoopbackHTTPInTest bool
	bootstrapNodeDistSourcesOverride []string
	bootstrapNpmRegistriesOverride   []string
	bootstrapGitHubAPIBaseOverride   string
	bootstrapCmdRunnerOverride       func(ctx context.Context, name string, args []string, extraEnv []string) (string, error)
	bootstrapPersistUserPathOverride func(dirs []string) error
	bootstrapOpenURLOverride         func(rawURL string) error
	bootstrapShortcutOverride        func(targetExe, shortcutTitle string) error
	bootstrapLaunchRunnerOverride    func(app bootstrapAppCatalogItem, exePath, workDir string) (string, error)
	bootstrapLookPathOverride        func(file string) (string, error)
)

// RegisterBootstrapPlatformHooks 供单测或外部显式挂载（或还原）单平台配置与可执行路径探测钩子
func RegisterBootstrapPlatformHooks(configureFn func(platformID string) error, detectExeFn func(platformID string) string) {
	bootstrapHookMu.Lock()
	defer bootstrapHookMu.Unlock()
	bootstrapConfigurePlatformHook = configureFn
	bootstrapConfigureHookCustom = configureFn != nil
	bootstrapDetectExecutableHook = detectExeFn
	bootstrapDetectHookCustom = detectExeFn != nil
}

// ensureDefaultBootstrapHooks 仅在尚未注册自定义钩子时挂载默认实现，绝不覆盖单测注入的 Mock 钩子
func ensureDefaultBootstrapHooks() {
	bootstrapHookMu.Lock()
	defer bootstrapHookMu.Unlock()
	if bootstrapConfigurePlatformHook == nil {
		bootstrapConfigurePlatformHook = ConfigureSinglePlatformDefault
		bootstrapConfigureHookCustom = false
	}
	if bootstrapDetectExecutableHook == nil {
		bootstrapDetectExecutableHook = DetectPlatformExecutable
		bootstrapDetectHookCustom = false
	}
}

// tidySyncSinglePlatformQuiet 供环境整理批量静默对齐密钥使用：对 Antigravity 仅更新网关配置绝不调 applyShim 杀进程
func tidySyncSinglePlatformQuiet(platformID string) error {
	norm := strings.ToLower(strings.TrimSpace(platformID))
	bootstrapHookMu.RLock()
	hook := bootstrapConfigurePlatformHook
	isCustom := bootstrapConfigureHookCustom
	bootstrapHookMu.RUnlock()

	if isCustom && hook != nil {
		return hook(norm)
	}
	if norm == "antigravity" {
		dir := resolveDir()
		if dir == "" {
			return fmt.Errorf("未检测到 Antigravity 安装目录")
		}
		ep := normalizeGatewayURL(activeEndpoint())
		if ep == "" {
			ep = defaultEndpoint
		}
		entry, hasKey := resolvePlatformKeyEntry("antigravity")
		if !hasKey || strings.TrimSpace(entry.Key) == "" {
			k := strings.TrimSpace(currentKey())
			if k == "" {
				return fmt.Errorf("尚未配置默认密钥")
			}
			entry = keyEntry{Key: k, Label: "OHLAO"}
		}
		setPlatformMode("antigravity", "gateway")
		_, err := writeGatewayConfig(dir, ep, entry.Key)
		return err
	}
	return autoConfigureInstalledApp(norm)
}

// ---------- 数据契约定义 ----------

type bootstrapPrereqStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	PlainDesc      string `json:"plainDesc"`
	Installed      bool   `json:"installed"`
	Version        string `json:"version"`
	Path           string `json:"path"`
	Source         string `json:"source"` // "portable" | "system" | ""
	CanAutoInstall bool   `json:"canAutoInstall"`
}

type bootstrapAppCatalogItem struct {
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

type bootstrapExecOutcome struct {
	ExePath    string
	SavedPath  string
	GuidedOnly bool
	GuideNote  string
}

type bootstrapInstallJob struct {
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

func (j *bootstrapInstallJob) snapshot() bootstrapInstallJob {
	cp := *j
	cp.Logs = append([]string{}, j.Logs...)
	cp.cancel = nil
	return cp
}

// 硬编码桌面与终端客户端白名单目录（文案克制平实，全部指向真实官方地址）
var bootstrapCatalogTemplate = []bootstrapAppCatalogItem{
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

func lookupBootstrapCatalogItem(appID string) (bootstrapAppCatalogItem, bool) {
	norm := strings.ToLower(strings.TrimSpace(appID))
	for _, it := range bootstrapCatalogTemplate {
		if it.AppID == norm {
			return it, true
		}
	}
	if norm == "nisoo-mobile" {
		return bootstrapAppCatalogItem{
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
	return bootstrapAppCatalogItem{}, false
}

// ---------- 托管运行时、用户私有下载缓存与统一工作目录安全防护 ----------

func managedRuntimeRoot() string {
	if custom := strings.TrimSpace(os.Getenv("OHLAO_RUNTIME_DIR")); custom != "" {
		return filepath.Clean(custom)
	}
	if bootstrapTargetOS == "windows" {
		lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if lad == "" {
			lad = filepath.Join(homeDir(), "AppData", "Local")
		}
		return filepath.Join(lad, "OHLAO", "runtime")
	}
	return filepath.Join(homeDir(), ".local", "share", "ohlao", "runtime")
}

func managedAppsRoot() string {
	if custom := strings.TrimSpace(os.Getenv("OHLAO_APPS_DIR")); custom != "" {
		return filepath.Clean(custom)
	}
	if bootstrapTargetOS == "windows" {
		lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if lad == "" {
			lad = filepath.Join(homeDir(), "AppData", "Local")
		}
		return filepath.Join(lad, "OHLAO", "apps")
	}
	return filepath.Join(homeDir(), ".local", "share", "ohlao", "apps")
}

// bootstrapDownloadCacheDir 使用当前用户私有 0700 目录（绝不使用共享 %TEMP% 或 /tmp）
func bootstrapDownloadCacheDir() string {
	if custom := strings.TrimSpace(os.Getenv("OHLAO_DL_CACHE_DIR")); custom != "" {
		return filepath.Clean(custom)
	}
	if bootstrapTargetOS == "windows" {
		lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if lad == "" {
			lad = filepath.Join(homeDir(), "AppData", "Local")
		}
		return filepath.Join(lad, "OHLAO", "cache", "downloads")
	}
	if uc, err := os.UserCacheDir(); err == nil && strings.TrimSpace(uc) != "" {
		return filepath.Join(uc, "ohlao", "downloads")
	}
	return filepath.Join(homeDir(), ".local", "share", "ohlao", "cache", "downloads")
}

func ensureSafePrivateCacheDir() (string, error) {
	dlDir := bootstrapDownloadCacheDir()
	parent := filepath.Dir(dlDir)
	if st, err := os.Lstat(parent); err == nil && st.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("安全拦截：缓存父目录为符号链接")
	}
	if err := os.MkdirAll(dlDir, 0o700); err != nil {
		return "", err
	}
	st, err := os.Lstat(dlDir)
	if err != nil {
		return "", err
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return "", fmt.Errorf("安全拦截：下载缓存目录状态异常")
	}
	return dlDir, nil
}

func managedPortableNodeDir() string {
	return filepath.Join(managedRuntimeRoot(), "node")
}

func managedPortableNodeBinDir() string {
	if bootstrapTargetOS == "windows" {
		return managedPortableNodeDir()
	}
	return filepath.Join(managedPortableNodeDir(), "bin")
}

func managedNpmGlobalDir() string {
	return filepath.Join(managedRuntimeRoot(), "npm-global")
}

func managedNpmGlobalBinDir() string {
	if bootstrapTargetOS == "windows" {
		return managedNpmGlobalDir()
	}
	return filepath.Join(managedNpmGlobalDir(), "bin")
}

func workspacePrefsFilePath() string {
	return filepath.Join(appData(), appName, "workspace-prefs.json")
}

func defaultUnifiedWorkspaceDir() string {
	return filepath.Join(homeDir(), "OHLAO-Workspace")
}

type unifiedWorkspacePrefs struct {
	WorkspaceDir string   `json:"workspaceDir"`
	ExtraDirs    []string `json:"extraDirs,omitempty"`
	UpdatedAt    string   `json:"updatedAt"`
}

func loadUnifiedWorkspacePrefs() (primary string, isDefault bool, extras []string) {
	def := defaultUnifiedWorkspaceDir()
	raw, err := os.ReadFile(workspacePrefsFilePath())
	if err != nil {
		return def, true, nil
	}
	var prefs unifiedWorkspacePrefs
	if json.Unmarshal(raw, &prefs) != nil {
		return def, true, nil
	}
	primary = def
	isDefault = true
	if strings.TrimSpace(prefs.WorkspaceDir) != "" {
		if validated, verr := validateCustomWorkspaceDirInput(prefs.WorkspaceDir); verr == nil {
			primary = validated
			isDefault = strings.EqualFold(validated, filepath.Clean(def))
		}
	}
	seen := map[string]bool{strings.ToLower(filepath.Clean(primary)): true}
	for _, ex := range prefs.ExtraDirs {
		if v, verr := validateCustomWorkspaceDirInput(ex); verr == nil {
			k := strings.ToLower(filepath.Clean(v))
			if !seen[k] {
				seen[k] = true
				extras = append(extras, v)
			}
		}
	}
	return primary, isDefault, extras
}

func resolveUnifiedWorkspaceDir() (dir string, isDefault bool) {
	p, isDef, _ := loadUnifiedWorkspacePrefs()
	return p, isDef
}

func saveUnifiedWorkspacePrefs(primary string, extras []string) error {
	p := workspacePrefsFilePath()
	cleanPrimary := strings.TrimSpace(primary)
	cleanExtras := make([]string, 0, len(extras))
	seen := map[string]bool{}
	if cleanPrimary != "" {
		cleanPrimary = filepath.Clean(cleanPrimary)
		seen[strings.ToLower(cleanPrimary)] = true
	}
	for _, ex := range extras {
		s := strings.TrimSpace(ex)
		if s == "" {
			continue
		}
		c := filepath.Clean(s)
		k := strings.ToLower(c)
		if seen[k] {
			continue
		}
		seen[k] = true
		cleanExtras = append(cleanExtras, c)
	}
	if cleanPrimary == "" && len(cleanExtras) == 0 {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := marshalJSONPrettyNoEscape(unifiedWorkspacePrefs{
		WorkspaceDir: cleanPrimary,
		ExtraDirs:    cleanExtras,
		UpdatedAt:    time.Now().Format(time.RFC3339),
	})
	if err != nil {
		return err
	}
	return atomicWriteFile(p, b, 0o600)
}

func initUnifiedWorkspaceStructure(wsDir string) error {
	clean, err := validateCustomWorkspaceDirInput(wsDir)
	if err != nil {
		return err
	}
	for _, sub := range []string{"", "projects", "chats", "downloads"} {
		target := clean
		if sub != "" {
			target = filepath.Join(clean, sub)
		}
		if err := os.MkdirAll(target, 0o755); err != nil {
			return fmt.Errorf("创建目录 %s 失败: %w", target, err)
		}
	}
	return nil
}

func saveUnifiedWorkspacePref(wsDir string) error {
	_, _, extras := loadUnifiedWorkspacePrefs()
	return saveUnifiedWorkspacePrefs(wsDir, extras)
}

func isUNCOrDevicePath(p string) bool {
	s := strings.TrimSpace(p)
	if strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, `//`) {
		return true
	}
	vol := filepath.VolumeName(s)
	return strings.HasPrefix(vol, `\\`) || strings.HasPrefix(vol, `//`)
}

func isDriveOrFilesystemRoot(clean string) bool {
	vol := filepath.VolumeName(clean)
	return clean == "/" || clean == `\` || strings.EqualFold(clean, vol+`\`) || strings.EqualFold(clean, vol+"/")
}

func forbiddenSystemRootPrefixes() []string {
	rawList := []string{
		"c:/windows",
		"/etc",
		"/bin",
		"/sbin",
		"/usr",
		"/system",
		"/library/system",
		"/proc",
		"/sys",
		"/dev",
		"/var/root",
	}
	for _, envName := range []string{"SystemRoot", "WINDIR", "ProgramFiles", "ProgramFiles(x86)", "ProgramData"} {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			c := filepath.Clean(v)
			if !isDriveOrFilesystemRoot(c) {
				rawList = append(rawList, strings.ToLower(filepath.ToSlash(c)))
				if eval, err := filepath.EvalSymlinks(c); err == nil && !isDriveOrFilesystemRoot(eval) {
					rawList = append(rawList, strings.ToLower(filepath.ToSlash(filepath.Clean(eval))))
				}
			}
		}
	}
	return rawList
}

func pathFallsUnderForbiddenSystemDir(p string, forbidden []string) bool {
	low := strings.TrimRight(strings.ToLower(filepath.ToSlash(filepath.Clean(p))), "/")
	if low == "" {
		return true
	}
	for _, sysPrefix := range forbidden {
		sp := strings.TrimRight(sysPrefix, "/")
		if sp == "" {
			continue
		}
		if low == sp || strings.HasPrefix(low, sp+"/") {
			return true
		}
	}
	return false
}

func deepestExistingAncestor(cleanPath string) (ancestor string, relRest string) {
	cur := filepath.Clean(cleanPath)
	for {
		if _, err := os.Lstat(cur); err == nil {
			rel, rerr := filepath.Rel(cur, cleanPath)
			if rerr != nil || rel == "." {
				return cur, ""
			}
			return cur, rel
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return cur, ""
		}
		cur = parent
	}
}

// validateCustomWorkspaceDirInput 严格拦截 UNC 网络路径、设备路径、磁盘根目录以及指向系统目录的软链/Junction
func validateCustomWorkspaceDirInput(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("工作目录路径不能为空")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n") {
		return "", fmt.Errorf("路径包含非法字符")
	}
	if isUNCOrDevicePath(trimmed) {
		return "", fmt.Errorf("不支持使用网络共享路径（UNC）或设备路径作为工作目录")
	}
	if trimmed == "~" {
		trimmed = homeDir()
	} else if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		trimmed = filepath.Join(homeDir(), trimmed[2:])
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) || isUNCOrDevicePath(clean) {
		return "", fmt.Errorf("请填写有效的本地磁盘绝对路径")
	}
	if isDriveOrFilesystemRoot(clean) {
		return "", fmt.Errorf("请指定具体的子文件夹，不要直接使用磁盘根目录")
	}

	forbidden := forbiddenSystemRootPrefixes()
	if pathFallsUnderForbiddenSystemDir(clean, forbidden) {
		return "", fmt.Errorf("不允许将操作系统或程序安装目录设为工作目录")
	}

	// 对已存在祖先目录解析符号链接与 NTFS Junction，阻断软链逃逸至系统目录或 UNC 共享
	anc, relRest := deepestExistingAncestor(clean)
	if anc != "" {
		if evalAnc, err := filepath.EvalSymlinks(anc); err == nil {
			evalTarget := evalAnc
			if relRest != "" {
				evalTarget = filepath.Join(evalAnc, relRest)
			}
			evalTarget = filepath.Clean(evalTarget)
			if isUNCOrDevicePath(evalTarget) {
				return "", fmt.Errorf("安全拦截：目录符号链接指向外部网络路径")
			}
			if isDriveOrFilesystemRoot(evalTarget) || pathFallsUnderForbiddenSystemDir(evalTarget, forbidden) {
				return "", fmt.Errorf("安全拦截：目录符号链接指向受保护的系统目录")
			}
		}
	}

	if st, err := os.Stat(clean); err == nil && !st.IsDir() {
		return "", fmt.Errorf("目标路径是文件而非文件夹")
	}
	return clean, nil
}

func writeBootstrapJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

func scrubBootstrapSecret(s string, extraSecret string) string {
	if s == "" {
		return ""
	}
	out := s
	trimmed := strings.TrimSpace(extraSecret)
	if len(trimmed) >= 6 {
		out = strings.ReplaceAll(out, trimmed, maskKey(trimmed))
	}
	out = redactDiagnosticSecrets(out)
	out = gateSkTokenRe.ReplaceAllString(out, "[REDACTED_KEY]")
	out = gateBearerRe.ReplaceAllString(out, "Bearer [REDACTED]")
	out = gateBasicAuthURLRe.ReplaceAllString(out, "https://[REDACTED]@")
	return out
}

func isAllowedBootstrapHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if idx := strings.IndexByte(h, ':'); idx >= 0 {
		h = h[:idx]
	}
	if allowedBootstrapDownloadHosts[h] {
		return true
	}
	for _, suf := range []string{
		".githubusercontent.com",
		".npmmirror.com",
		".nodejs.org",
		".cursor.com",
		".claude.ai",
		".anthropic.com",
		".openai.com",
		".opencode.ai",
		".cherry-ai.com",
		".chatboxai.app",
		".zed.dev",
		".factory.ai",
		".codebuddy.ai",
		".kimi.com",
		".visualstudio.com",
	} {
		if strings.HasSuffix(h, suf) {
			return true
		}
	}
	return false
}

func validateBootstrapHTTPSURL(rawURL string) (*neturl.URL, error) {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("无效的官方地址")
	}
	if u.User != nil {
		return nil, fmt.Errorf("禁止包含凭据的下载链接")
	}
	if bootstrapAllowLoopbackHTTPInTest && strings.EqualFold(u.Scheme, "http") {
		hostOnly := strings.Split(u.Host, ":")[0]
		if hostOnly == "127.0.0.1" || hostOnly == "localhost" {
			return u, nil
		}
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("安全策略仅允许 HTTPS 下载源")
	}
	if !isAllowedBootstrapHost(u.Hostname()) {
		return nil, fmt.Errorf("下载源域名不在官方白名单内: %s", u.Hostname())
	}
	return u, nil
}

func newBootstrapHTTPClient(timeout time.Duration) *http.Client {
	tr := bootstrapHTTPTransport
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return fmt.Errorf("重定向次数过多")
			}
			_, err := validateBootstrapHTTPSURL(req.URL.String())
			return err
		},
	}
}

func bootstrapLookPath(name string) (string, error) {
	if bootstrapLookPathOverride != nil {
		return bootstrapLookPathOverride(name)
	}
	return exec.LookPath(name)
}

func buildEnvWithManagedPaths(extraEnv []string) []string {
	env := os.Environ()
	prepend := []string{
		managedPortableNodeBinDir(),
		managedNpmGlobalBinDir(),
		filepath.Join(homeDir(), ".local", "bin"),
	}
	sep := string(os.PathListSeparator)
	pathIdx := -1
	curPath := ""
	for i, kv := range env {
		if eq := strings.IndexByte(kv, '='); eq > 0 && strings.EqualFold(kv[:eq], "PATH") {
			pathIdx = i
			curPath = kv[eq+1:]
			break
		}
	}
	merged := mergePathEntries(prepend, curPath, sep, bootstrapTargetOS == "windows")
	if pathIdx >= 0 {
		env[pathIdx] = "PATH=" + merged
	} else {
		env = append(env, "PATH="+merged)
	}
	if len(extraEnv) > 0 {
		env = append(env, extraEnv...)
	}
	return env
}

func mergePathEntries(prepend []string, existing string, sep string, caseInsensitive bool) string {
	seen := map[string]bool{}
	normKey := func(p string) string {
		c := strings.TrimRight(strings.TrimSpace(p), `\/`)
		if caseInsensitive {
			c = strings.ToLower(c)
		}
		return c
	}
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		k := normKey(p)
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, p)
	}
	for _, d := range prepend {
		add(d)
	}
	for _, part := range strings.Split(existing, sep) {
		add(part)
	}
	return strings.Join(out, sep)
}

// runBootstrapHiddenCmd 全程使用 hiddenCmd 无黑框执行，并在 ctx 取消时立即终止子进程
func runBootstrapHiddenCmd(ctx context.Context, name string, args []string, extraEnv []string) (string, error) {
	if bootstrapCmdRunnerOverride != nil {
		return bootstrapCmdRunnerOverride(ctx, name, args, extraEnv)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	cmd := hiddenCmd(name, args...)
	cmd.Env = buildEnvWithManagedPaths(extraEnv)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	if err := cmd.Start(); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	select {
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
		return scrubBootstrapSecret(buf.String(), ""), ctx.Err()
	case err := <-done:
		return scrubBootstrapSecret(buf.String(), ""), err
	}
}

// ensureManagedDirsInPath 将托管 node 与 npm-global 加入当前进程 PATH，并通过原生 Win32 API 更新用户级 Path（零 reg.exe 调用，绝不触碰 HKLM）
func ensureManagedDirsInPath(dirs ...string) error {
	var valid []string
	for _, d := range dirs {
		if strings.TrimSpace(d) != "" {
			valid = append(valid, filepath.Clean(d))
		}
	}
	if len(valid) == 0 {
		return nil
	}
	sep := string(os.PathListSeparator)
	mergedProc := mergePathEntries(valid, os.Getenv("PATH"), sep, bootstrapTargetOS == "windows")
	_ = os.Setenv("PATH", mergedProc)

	if bootstrapPersistUserPathOverride != nil {
		return bootstrapPersistUserPathOverride(valid)
	}
	if isRunningUnderGoTest() {
		return nil
	}
	if bootstrapTargetOS != "windows" {
		return persistUnixShellManagedPath(valid)
	}
	existingUserPath, _ := platformQueryUserEnv("Path")
	mergedUser := mergePathEntries(valid, existingUserPath, ";", true)
	if mergedUser == strings.TrimSpace(existingUserPath) || len(mergedUser) > 8000 {
		return nil
	}
	return platformSetUserEnv("Path", mergedUser, true)
}

func persistUnixShellManagedPath(dirs []string) error {
	if isRunningUnderGoTest() {
		return nil
	}
	markerStart := "# >>> OHLAO-RUNTIME-PATH-START >>>"
	markerEnd := "# <<< OHLAO-RUNTIME-PATH-END <<<"
	var quoted []string
	for _, d := range dirs {
		quoted = append(quoted, strings.ReplaceAll(d, `"`, `\"`))
	}
	block := fmt.Sprintf("\n%s\nexport PATH=\"%s:$PATH\"\n%s\n", markerStart, strings.Join(quoted, ":"), markerEnd)
	rcName := ".zshrc"
	if bootstrapTargetOS != "darwin" {
		rcName = ".bashrc"
	}
	rcPath := filepath.Join(homeDir(), rcName)
	raw, _ := os.ReadFile(rcPath)
	content := string(raw)
	if strings.Contains(content, markerStart) {
		return nil
	}
	return atomicWriteFile(rcPath, []byte(strings.TrimRight(content, "\n")+block), 0o644)
}

func openBootstrapURL(rawURL string) error {
	u, err := validateBootstrapHTTPSURL(rawURL)
	if err != nil {
		return err
	}
	if bootstrapOpenURLOverride != nil {
		return bootstrapOpenURLOverride(u.String())
	}
	if isRunningUnderGoTest() {
		return nil
	}
	return shellExecuteOpenURI(u.String())
}

// createAppDesktopShortcut 使用原生 COM IShellLinkW / POSIX 软链创建快捷方式（零子进程调用）
func createAppDesktopShortcut(targetExe, shortcutTitle string) error {
	if bootstrapShortcutOverride != nil {
		return bootstrapShortcutOverride(targetExe, shortcutTitle)
	}
	if isRunningUnderGoTest() {
		return nil
	}
	desktopDir := filepath.Join(homeDir(), "Desktop")
	if !exists(desktopDir) {
		return nil
	}
	lnk := filepath.Join(desktopDir, shortcutTitle+".lnk")
	return createPlatformShortcut(lnk, targetExe, filepath.Dir(targetExe))
}

// ---------- 子系统 1：底层环境探测与免管理员便携 Node.js v22 LTS 自举 ----------

func portableNodeExePath() string {
	if bootstrapTargetOS == "windows" {
		return filepath.Join(managedPortableNodeBinDir(), "node.exe")
	}
	return filepath.Join(managedPortableNodeBinDir(), "node")
}

func portableNpmExePath() string {
	if bootstrapTargetOS == "windows" {
		return filepath.Join(managedPortableNodeBinDir(), "npm.cmd")
	}
	return filepath.Join(managedPortableNodeBinDir(), "npm")
}

func probeBinaryVersion(binPath string, verArg string) (string, bool) {
	if strings.TrimSpace(binPath) == "" || !exists(binPath) {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()
	out, err := runBootstrapHiddenCmd(ctx, binPath, []string{verArg}, nil)
	if err != nil {
		return "", false
	}
	firstLine := strings.TrimSpace(strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")[0])
	if firstLine == "" {
		firstLine = "installed"
	}
	return firstLine, true
}

func resolveUsableNodeBinary() (binPath, version, source string, ok bool) {
	pNode := portableNodeExePath()
	if ver, good := probeBinaryVersion(pNode, "-v"); good && parseMajorNodeVer(ver) >= 18 {
		return pNode, ver, "portable", true
	}
	var sysCandidates []string
	if lp, err := bootstrapLookPath("node"); err == nil && lp != "" {
		sysCandidates = append(sysCandidates, lp)
	}
	if bootstrapTargetOS == "windows" {
		sysCandidates = append(sysCandidates, filepath.Join(os.Getenv("ProgramFiles"), "nodejs", "node.exe"))
	} else {
		sysCandidates = append(sysCandidates, "/opt/homebrew/bin/node", "/usr/local/bin/node", "/usr/bin/node")
	}
	for _, cand := range sysCandidates {
		if cand == "" {
			continue
		}
		if ver, good := probeBinaryVersion(cand, "-v"); good && parseMajorNodeVer(ver) >= 18 {
			return cand, ver, "system", true
		}
	}
	legacy := managedNodePath()
	if ver, good := probeBinaryVersion(legacy, "-v"); good && parseMajorNodeVer(ver) >= 18 {
		return legacy, ver, "portable", true
	}
	return "", "", "", false
}

func resolveUsableNpmBinary() (binPath, version, source string, ok bool) {
	pNpm := portableNpmExePath()
	if ver, good := probeBinaryVersion(pNpm, "-v"); good {
		return pNpm, ver, "portable", true
	}
	var sysCandidates []string
	if lp, err := bootstrapLookPath("npm"); err == nil && lp != "" {
		sysCandidates = append(sysCandidates, lp)
	}
	if bootstrapTargetOS == "windows" {
		sysCandidates = append(sysCandidates, filepath.Join(os.Getenv("ProgramFiles"), "nodejs", "npm.cmd"))
	} else {
		sysCandidates = append(sysCandidates, "/opt/homebrew/bin/npm", "/usr/local/bin/npm", "/usr/bin/npm")
	}
	for _, cand := range sysCandidates {
		if cand == "" {
			continue
		}
		if ver, good := probeBinaryVersion(cand, "-v"); good {
			return cand, ver, "system", true
		}
	}
	return "", "", "", false
}

func parseMajorNodeVer(ver string) int {
	v := strings.TrimPrefix(strings.TrimSpace(ver), "v")
	parts := strings.SplitN(v, ".", 2)
	if len(parts) == 0 {
		return 0
	}
	n := 0
	for _, ch := range parts[0] {
		if ch < '0' || ch > '9' {
			break
		}
		n = n*10 + int(ch-'0')
	}
	return n
}

func findWinGetBinary() string {
	if bootstrapTargetOS != "windows" {
		return ""
	}
	if lp, err := bootstrapLookPath("winget"); err == nil && lp != "" && exists(lp) {
		return lp
	}
	cand := filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WindowsApps", "winget.exe")
	if exists(cand) {
		return cand
	}
	return ""
}

func findBrewBinary() string {
	if bootstrapTargetOS != "darwin" {
		return ""
	}
	for _, p := range []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew"} {
		if exists(p) {
			return p
		}
	}
	if lp, err := bootstrapLookPath("brew"); err == nil && lp != "" && exists(lp) {
		return lp
	}
	return ""
}

func findWindowsTerminalBinary() string {
	if bootstrapTargetOS != "windows" {
		return ""
	}
	if lp, err := bootstrapLookPath("wt.exe"); err == nil && lp != "" && exists(lp) {
		return lp
	}
	cand := filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WindowsApps", "wt.exe")
	if exists(cand) {
		return cand
	}
	return ""
}

func findGitBinary() (string, string, bool) {
	var cands []string
	if lp, err := bootstrapLookPath("git"); err == nil && lp != "" {
		cands = append(cands, lp)
	}
	if bootstrapTargetOS == "windows" {
		cands = append(cands,
			filepath.Join(os.Getenv("ProgramFiles"), "Git", "cmd", "git.exe"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Git", "cmd", "git.exe"),
		)
	} else {
		cands = append(cands, "/opt/homebrew/bin/git", "/usr/local/bin/git", "/usr/bin/git")
	}
	for _, c := range cands {
		if ver, ok := probeBinaryVersion(c, "--version"); ok {
			return c, strings.TrimSpace(strings.TrimPrefix(ver, "git version")), true
		}
	}
	return "", "", false
}

func collectBootstrapPrereqs() ([]bootstrapPrereqStatus, bool) {
	nodeBin, nodeVer, nodeSrc, nodeOK := resolveUsableNodeBinary()
	npmBin, npmVer, npmSrc, npmOK := resolveUsableNpmBinary()
	gitBin, gitVer, gitOK := findGitBinary()

	items := []bootstrapPrereqStatus{
		{
			ID:             "nodejs",
			Name:           "Node.js 运行时",
			PlainDesc:      "运行 Claude Code、Codex CLI、Gemini CLI 等命令行工具所需的基础环境（支持免管理员便携安装）",
			Installed:      nodeOK,
			Version:        nodeVer,
			Path:           nodeBin,
			Source:         nodeSrc,
			CanAutoInstall: true,
		},
		{
			ID:             "npm",
			Name:           "NPM 包管理器",
			PlainDesc:      "用于安装和更新命令行编程工具包（随便携 Node.js 一并配置）",
			Installed:      npmOK,
			Version:        npmVer,
			Path:           npmBin,
			Source:         npmSrc,
			CanAutoInstall: true,
		},
		{
			ID:             "git",
			Name:           "Git 版本控制",
			PlainDesc:      "用于代码版本管理与变更回退",
			Installed:      gitOK,
			Version:        gitVer,
			Path:           gitBin,
			Source:         ternaryStr(gitOK, "system", ""),
			CanAutoInstall: true,
		},
	}

	if bootstrapTargetOS == "windows" {
		wg := findWinGetBinary()
		wgVer := ""
		wgOK := false
		if wg != "" {
			wgVer, wgOK = probeBinaryVersion(wg, "--version")
		}
		items = append(items, bootstrapPrereqStatus{
			ID:             "winget",
			Name:           "WinGet 软件包管理",
			PlainDesc:      "Windows 系统应用安装组件（未安装时自动切换为官方安装包下载）",
			Installed:      wgOK,
			Version:        wgVer,
			Path:           wg,
			Source:         ternaryStr(wgOK, "system", ""),
			CanAutoInstall: false,
		})
		wt := findWindowsTerminalBinary()
		items = append(items, bootstrapPrereqStatus{
			ID:             "wt",
			Name:           "Windows Terminal",
			PlainDesc:      "多标签终端程序（未安装时自动使用独立控制台窗口）",
			Installed:      wt != "",
			Version:        ternaryStr(wt != "", "ready", ""),
			Path:           wt,
			Source:         ternaryStr(wt != "", "system", ""),
			CanAutoInstall: wgOK,
		})
	} else if bootstrapTargetOS == "darwin" {
		brew := findBrewBinary()
		brewVer := ""
		brewOK := false
		if brew != "" {
			brewVer, brewOK = probeBinaryVersion(brew, "--version")
		}
		items = append(items, bootstrapPrereqStatus{
			ID:             "brew",
			Name:           "Homebrew 包管理器",
			PlainDesc:      "macOS 常用软件安装工具（未安装时自动切换为便携包或官方安装包下载）",
			Installed:      brewOK,
			Version:        brewVer,
			Path:           brew,
			Source:         ternaryStr(brewOK, "system", ""),
			CanAutoInstall: false,
		})
	}

	return items, nodeOK && npmOK
}

func ternaryStr(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

// apiBootstrapPrereqs GET /api/bootstrap/prereqs
func apiBootstrapPrereqs(w http.ResponseWriter, r *http.Request) {
	items, nodeReady := collectBootstrapPrereqs()
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"os":              bootstrapTargetOS,
		"arch":            bootstrapTargetArch,
		"managedNodeDir":  managedPortableNodeDir(),
		"npmGlobalDir":    managedNpmGlobalDir(),
		"nodeReadyForNpm": nodeReady,
		"items":           items,
	})
}

// apiBootstrapInstallPrereq POST /api/bootstrap/prereq
func apiBootstrapInstallPrereq(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		ID    string `json:"id"`
		Async bool   `json:"async"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	id := strings.ToLower(strings.TrimSpace(req.ID))
	switch id {
	case "nodejs", "npm", "git", "wt":
	default:
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "不支持的环境组件标识"})
		return
	}

	if req.Async {
		job := enqueueCustomBootstrapJob("prereq-"+id, "运行环境 · "+strings.ToUpper(id), func(ctx context.Context, update func(pct int, stage, logLine string)) (bootstrapExecOutcome, error) {
			err := installPrereqByID(ctx, id, update)
			return bootstrapExecOutcome{}, err
		}, false)
		writeBootstrapJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
		return
	}

	var logs []string
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	err := installPrereqByID(ctx, id, func(_ int, stage, logLine string) {
		if logLine != "" {
			logs = append(logs, scrubBootstrapSecret(logLine, ""))
		} else if stage != "" {
			logs = append(logs, scrubBootstrapSecret(stage, ""))
		}
	})
	items, nodeReady := collectBootstrapPrereqs()
	if err != nil {
		writeBootstrapJSON(w, http.StatusOK, map[string]any{
			"ok":              false,
			"id":              id,
			"error":           scrubBootstrapSecret(err.Error(), ""),
			"logs":            logs,
			"nodeReadyForNpm": nodeReady,
			"items":           items,
		})
		return
	}
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"id":              id,
		"logs":            logs,
		"nodeReadyForNpm": nodeReady,
		"items":           items,
	})
}

func installPrereqByID(ctx context.Context, id string, update func(pct int, stage, logLine string)) error {
	switch id {
	case "nodejs", "npm":
		return ensurePortableNodeAndNpm(ctx, update)
	case "git":
		if _, ver, ok := findGitBinary(); ok {
			update(100, "Git 已就绪", "检测到已安装 Git "+ver)
			return nil
		}
		if bootstrapTargetOS == "windows" {
			if wg := findWinGetBinary(); wg != "" {
				update(25, "正在通过 WinGet 静默安装 Git…", "执行官方源 Git.Git 安装")
				if _, err := runBootstrapHiddenCmd(ctx, wg, []string{
					"install", "--id", "Git.Git", "-e", "--silent",
					"--accept-package-agreements", "--accept-source-agreements",
				}, nil); err == nil {
					if _, ver, ok := findGitBinary(); ok {
						update(100, "Git 安装完成", "已就绪 Git "+ver)
						return nil
					}
				}
			}
		} else if bootstrapTargetOS == "darwin" {
			if brew := findBrewBinary(); brew != "" {
				update(25, "正在通过 Homebrew 安装 Git…", "执行 brew install git")
				if _, err := runBootstrapHiddenCmd(ctx, brew, []string{"install", "git"}, nil); err == nil {
					if _, ver, ok := findGitBinary(); ok {
						update(100, "Git 安装完成", "已就绪 Git "+ver)
						return nil
					}
				}
			}
		}
		_ = openBootstrapURL("https://git-scm.com/downloads")
		return fmt.Errorf("当前系统缺少自动包管理器，已打开 Git 官方下载页，安装后点击刷新即可")
	case "wt":
		if bootstrapTargetOS != "windows" {
			return fmt.Errorf("Windows Terminal 仅适用于 Windows 系统")
		}
		if findWindowsTerminalBinary() != "" {
			update(100, "Windows Terminal 已就绪", "检测到 wt.exe 已安装")
			return nil
		}
		wg := findWinGetBinary()
		if wg == "" {
			return fmt.Errorf("未检测到 WinGet，启动命令行工具时将自动弹出独立控制台窗口")
		}
		update(30, "正在安装 Windows Terminal…", "执行 Microsoft.WindowsTerminal 静默安装")
		if _, err := runBootstrapHiddenCmd(ctx, wg, []string{
			"install", "--id", "Microsoft.WindowsTerminal", "-e", "--silent",
			"--accept-package-agreements", "--accept-source-agreements",
		}, nil); err != nil {
			return fmt.Errorf("Windows Terminal 安装未成功: %v", err)
		}
		update(100, "Windows Terminal 安装完成", "Windows Terminal 已就绪")
		return nil
	default:
		return fmt.Errorf("未知组件: %s", id)
	}
}

func bootstrapNodeDistSources() []string {
	if len(bootstrapNodeDistSourcesOverride) > 0 {
		return append([]string{}, bootstrapNodeDistSourcesOverride...)
	}
	return []string{
		"https://nodejs.org/dist",
		"https://npmmirror.com/mirrors/node",
	}
}

func nodeArchiveFilenameForTarget(version, goos, goarch string) (string, bool, error) {
	switch goos {
	case "windows":
		switch goarch {
		case "amd64":
			return fmt.Sprintf("node-%s-win-x64.zip", version), true, nil
		case "arm64":
			return fmt.Sprintf("node-%s-win-arm64.zip", version), true, nil
		}
	case "darwin":
		switch goarch {
		case "arm64":
			return fmt.Sprintf("node-%s-darwin-arm64.tar.gz", version), false, nil
		case "amd64":
			return fmt.Sprintf("node-%s-darwin-x64.tar.gz", version), false, nil
		}
	case "linux":
		switch goarch {
		case "amd64":
			return fmt.Sprintf("node-%s-linux-x64.tar.gz", version), false, nil
		case "arm64":
			return fmt.Sprintf("node-%s-linux-arm64.tar.gz", version), false, nil
		}
	}
	return "", false, fmt.Errorf("暂不支持在 %s/%s 自动配置便携 Node.js", goos, goarch)
}

func isTruthyLTSField(v any) bool {
	switch val := v.(type) {
	case bool:
		return val
	case string:
		return strings.TrimSpace(val) != "" && !strings.EqualFold(strings.TrimSpace(val), "false")
	default:
		return false
	}
}

// ensurePortableNodeAndNpm 确保本机具备可用的 node + npm（优先尝试静默包管理器，失败自动拉取官方 v22 LTS + 强制 SHA-256 校验解压）
func ensurePortableNodeAndNpm(ctx context.Context, update func(pct int, stage, logLine string)) error {
	bootstrapNodeMu.Lock()
	defer bootstrapNodeMu.Unlock()

	if update == nil {
		update = func(int, string, string) {}
	}

	if _, nVer, _, nOK := resolveUsableNodeBinary(); nOK {
		if _, mVer, _, mOK := resolveUsableNpmBinary(); mOK {
			_ = os.MkdirAll(managedNpmGlobalDir(), 0o755)
			_ = ensureManagedDirsInPath(managedPortableNodeBinDir(), managedNpmGlobalBinDir())
			update(100, "Node.js 与 NPM 环境已就绪", fmt.Sprintf("检测到 Node %s / NPM %s", nVer, mVer))
			return nil
		}
	}

	if !isRunningUnderGoTest() || bootstrapCmdRunnerOverride != nil {
		if bootstrapTargetOS == "windows" {
			if wg := findWinGetBinary(); wg != "" {
				update(12, "正在通过系统软件源安装 Node.js LTS…", "调用 WinGet 静默安装 OpenJS.NodeJS.LTS")
				_, _ = runBootstrapHiddenCmd(ctx, wg, []string{
					"install", "--id", "OpenJS.NodeJS.LTS", "-e", "--silent",
					"--accept-package-agreements", "--accept-source-agreements",
				}, nil)
			}
		} else if bootstrapTargetOS == "darwin" {
			if brew := findBrewBinary(); brew != "" {
				update(12, "正在通过 Homebrew 安装 Node.js…", "调用 brew install node")
				_, _ = runBootstrapHiddenCmd(ctx, brew, []string{"install", "node"}, nil)
			}
		}
		if _, nVer, _, nOK := resolveUsableNodeBinary(); nOK {
			if _, mVer, _, mOK := resolveUsableNpmBinary(); mOK {
				_ = os.MkdirAll(managedNpmGlobalDir(), 0o755)
				_ = ensureManagedDirsInPath(managedNpmGlobalBinDir())
				update(100, "Node.js 环境安装完成", fmt.Sprintf("软件源安装完成: Node %s / NPM %s", nVer, mVer))
				return nil
			}
		}
	}

	var errs []string
	for idx, distBase := range bootstrapNodeDistSources() {
		if err := ctx.Err(); err != nil {
			return err
		}
		base := strings.TrimRight(strings.TrimSpace(distBase), "/")
		update(18+idx*5, "正在获取官方 Node.js v22 LTS 版本清单…", "查询源: "+base)

		ver, archiveName, isZip, expectedSHA, err := resolveNode22ReleaseAndSHA(ctx, base)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", base, err))
			continue
		}

		archiveURL := fmt.Sprintf("%s/%s/%s", base, ver, archiveName)
		update(28, fmt.Sprintf("正在下载便携版 Node.js %s…", ver), "下载文件: "+archiveName)

		tmpFile, err := downloadVerifiedArchiveToTemp(ctx, archiveURL, expectedSHA, func(dlPct int) {
			mapped := 28 + (dlPct * 47 / 100)
			update(mapped, fmt.Sprintf("正在下载便携版 Node.js %s（%d%%）…", ver, dlPct), "")
		})
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s 下载或校验失败: %v", archiveName, err))
			continue
		}

		update(78, "SHA-256 校验通过，正在解压运行时文件…", "SHA-256 核验一致: "+expectedSHA[:12]+"…")
		extractErr := installExtractedPortableNode(tmpFile, isZip)
		_ = os.Remove(tmpFile)
		if extractErr != nil {
			errs = append(errs, fmt.Sprintf("解压失败: %v", extractErr))
			continue
		}

		if err := os.MkdirAll(managedNpmGlobalDir(), 0o755); err != nil {
			return fmt.Errorf("创建 npm-global 目录失败: %w", err)
		}
		_ = ensureManagedDirsInPath(managedPortableNodeBinDir(), managedNpmGlobalBinDir())

		update(100, fmt.Sprintf("便携版 Node.js %s 配置完成", ver), "运行目录: "+managedPortableNodeDir())
		return nil
	}

	return fmt.Errorf("便携 Node.js v22 配置未成功: %s", strings.Join(errs, " | "))
}

func resolveNode22ReleaseAndSHA(ctx context.Context, distBase string) (version, archiveName string, isZip bool, shaHex string, err error) {
	indexURL := distBase + "/index.json"
	rawIdx, err := fetchBootstrapSmallBytes(ctx, indexURL, 8*time.Second)
	if err != nil {
		return "", "", false, "", fmt.Errorf("读取 index.json 失败: %w", err)
	}
	var entries []struct {
		Version string `json:"version"`
		LTS     any    `json:"lts"`
	}
	if err := json.Unmarshal(rawIdx, &entries); err != nil {
		return "", "", false, "", fmt.Errorf("解析 index.json 失败: %w", err)
	}
	pickedVer := ""
	fallbackV22 := ""
	for _, e := range entries {
		v := strings.TrimSpace(e.Version)
		if !strings.HasPrefix(v, "v22.") {
			continue
		}
		if fallbackV22 == "" {
			fallbackV22 = v
		}
		if isTruthyLTSField(e.LTS) {
			pickedVer = v
			break
		}
	}
	if pickedVer == "" {
		pickedVer = fallbackV22
	}
	if pickedVer == "" {
		return "", "", false, "", fmt.Errorf("清单中未找到 v22 LTS 版本")
	}

	archiveName, isZip, err = nodeArchiveFilenameForTarget(pickedVer, bootstrapTargetOS, bootstrapTargetArch)
	if err != nil {
		return "", "", false, "", err
	}

	sumsURL := fmt.Sprintf("%s/%s/SHASUMS256.txt", distBase, pickedVer)
	rawSums, err := fetchBootstrapSmallBytes(ctx, sumsURL, 8*time.Second)
	if err != nil {
		return "", "", false, "", fmt.Errorf("读取 SHASUMS256.txt 失败: %w", err)
	}
	shaHex, ok := parseSHA256FromChecksumText(string(rawSums), archiveName)
	if !ok {
		return "", "", false, "", fmt.Errorf("SHASUMS256.txt 中缺少 %s 的有效 64 位校验值", archiveName)
	}
	return pickedVer, archiveName, isZip, shaHex, nil
}

func parseSHA256FromChecksumText(text, targetFile string) (string, bool) {
	want := strings.TrimSpace(targetFile)
	if want == "" {
		return "", false
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 1 && sha256HexExactRe.MatchString(fields[0]) {
			return strings.ToLower(fields[0]), true
		}
		if len(fields) < 2 {
			continue
		}
		hashTok := strings.TrimSpace(fields[0])
		nameTok := strings.TrimPrefix(strings.TrimSpace(fields[len(fields)-1]), "*")
		nameTok = strings.TrimPrefix(nameTok, "./")
		if path.Base(nameTok) == want && sha256HexExactRe.MatchString(hashTok) {
			return strings.ToLower(hashTok), true
		}
	}
	return "", false
}

func fetchBootstrapSmallBytes(ctx context.Context, rawURL string, timeout time.Duration) ([]byte, error) {
	u, err := validateBootstrapHTTPSURL(rawURL)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OHLAO-Assistant/2.4")
	resp, err := newBootstrapHTTPClient(timeout).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBootstrapMetaBytes))
}

// downloadVerifiedArchiveToTemp 强制核验 64 位十六进制 SHA-256（缺失或格式非法立即拒绝）
func downloadVerifiedArchiveToTemp(ctx context.Context, rawURL, expectedSHA256 string, onPct func(int)) (string, error) {
	u, err := validateBootstrapHTTPSURL(rawURL)
	if err != nil {
		return "", err
	}
	if !sha256HexExactRe.MatchString(strings.TrimSpace(expectedSHA256)) {
		return "", fmt.Errorf("安全拦截：缺少有效的 64 位 SHA-256 校验摘要")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "OHLAO-Assistant/2.4")
	client := newBootstrapHTTPClient(15 * time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载返回 HTTP %d", resp.StatusCode)
	}

	dlDir, err := ensureSafePrivateCacheDir()
	if err != nil {
		return "", err
	}
	tmpF, err := os.CreateTemp(dlDir, "ohlao-dl-*.part")
	if err != nil {
		return "", err
	}
	tmpPath := tmpF.Name()
	cleanup := func() {
		_ = tmpF.Close()
		_ = os.Remove(tmpPath)
	}

	hasher := sha256.New()
	total := resp.ContentLength
	var written int64
	lastPct := -1
	buf := make([]byte, 64*1024)
	limited := io.LimitReader(resp.Body, maxBootstrapArchiveBytes+1)

	for {
		if err := ctx.Err(); err != nil {
			cleanup()
			return "", err
		}
		n, rerr := limited.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxBootstrapArchiveBytes {
				cleanup()
				return "", fmt.Errorf("下载文件超出安全体积上限")
			}
			if _, werr := tmpF.Write(buf[:n]); werr != nil {
				cleanup()
				return "", werr
			}
			_, _ = hasher.Write(buf[:n])
			if total > 0 && onPct != nil {
				pct := int(written * 100 / total)
				if pct > 100 {
					pct = 100
				}
				if pct != lastPct && (pct-lastPct >= 3 || pct == 100) {
					lastPct = pct
					onPct(pct)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			cleanup()
			return "", rerr
		}
	}
	if err := tmpF.Sync(); err != nil {
		cleanup()
		return "", err
	}
	if err := tmpF.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}

	gotHex := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(gotHex, strings.TrimSpace(expectedSHA256)) {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("文件完整性校验失败（SHA-256 不匹配：期望 %s…，实际 %s…），已拦截并清理", expectedSHA256[:12], gotHex[:12])
	}
	return tmpPath, nil
}

func installExtractedPortableNode(archivePath string, isZip bool) error {
	rtRoot := managedRuntimeRoot()
	if err := os.MkdirAll(rtRoot, 0o755); err != nil {
		return err
	}
	staging := filepath.Join(rtRoot, fmt.Sprintf("node.staging-%d", time.Now().UnixNano()))
	_ = os.RemoveAll(staging)
	defer os.RemoveAll(staging)

	if isZip {
		if err := extractPortableZip(archivePath, staging); err != nil {
			return err
		}
	} else {
		if err := extractPortableTarGz(archivePath, staging); err != nil {
			return err
		}
	}

	var wantNode, wantNpm string
	if bootstrapTargetOS == "windows" {
		wantNode = filepath.Join(staging, "node.exe")
		wantNpm = filepath.Join(staging, "npm.cmd")
	} else {
		wantNode = filepath.Join(staging, "bin", "node")
		wantNpm = filepath.Join(staging, "bin", "npm")
	}
	if !exists(wantNode) || !exists(wantNpm) {
		return fmt.Errorf("便携包结构异常，缺少 node 或 npm 可执行文件")
	}

	dest := managedPortableNodeDir()
	oldBackup := dest + ".old"
	_ = os.RemoveAll(oldBackup)
	if exists(dest) {
		if err := os.Rename(dest, oldBackup); err != nil {
			if rmErr := os.RemoveAll(dest); rmErr != nil {
				return fmt.Errorf("替换旧便携 Node 目录失败: %w", err)
			}
		}
	}
	if err := os.Rename(staging, dest); err != nil {
		if exists(oldBackup) {
			_ = os.Rename(oldBackup, dest)
		}
		return err
	}
	_ = os.RemoveAll(oldBackup)
	return nil
}

func stripNodeArchiveTopDir(rawName string) (string, bool) {
	norm := strings.ReplaceAll(strings.TrimSpace(rawName), `\`, "/")
	norm = strings.TrimPrefix(norm, "./")
	norm = strings.TrimPrefix(norm, "/")
	if norm == "" || strings.Contains(norm, "\x00") {
		return "", false
	}
	parts := strings.Split(norm, "/")
	for _, p := range parts {
		if p == ".." {
			return "", false
		}
	}
	if len(parts) >= 2 && strings.HasPrefix(strings.ToLower(parts[0]), "node-") {
		parts = parts[1:]
	}
	rel := strings.Join(parts, "/")
	if rel == "" || rel == "." {
		return "", false
	}
	return rel, true
}

func safeArchiveJoin(destRoot, relSlash string) (string, error) {
	destClean := filepath.Clean(destRoot)
	target := filepath.Clean(filepath.Join(destClean, filepath.FromSlash(relSlash)))
	if target != destClean && !strings.HasPrefix(target, destClean+string(os.PathSeparator)) {
		return "", fmt.Errorf("阻断越界解压路径: %s", relSlash)
	}
	return target, nil
}

func extractPortableZip(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	for _, f := range zr.File {
		rel, ok := stripNodeArchiveTopDir(f.Name)
		if !ok {
			continue
		}
		target, err := safeArchiveJoin(destDir, rel)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		perm := f.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		if strings.HasSuffix(strings.ToLower(target), ".exe") || strings.HasSuffix(strings.ToLower(target), ".cmd") {
			perm = 0o755
		}
		outF, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(outF, io.LimitReader(rc, maxBootstrapArchiveBytes))
		closeErr := outF.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

type deferredTarLink struct {
	target   string
	linkName string
	isHard   bool
}

func extractPortableTarGz(tgzPath, destDir string) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	destClean := filepath.Clean(destDir)
	tr := tar.NewReader(gz)
	var links []deferredTarLink

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		rel, ok := stripNodeArchiveTopDir(hdr.Name)
		if !ok {
			continue
		}
		target, err := safeArchiveJoin(destClean, rel)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			perm := os.FileMode(hdr.Mode) & 0o777
			if perm == 0 {
				perm = 0o644
			}
			outF, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(outF, io.LimitReader(tr, maxBootstrapArchiveBytes))
			closeErr := outF.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink:
			ln := strings.TrimSpace(hdr.Linkname)
			if ln == "" || filepath.IsAbs(ln) || strings.HasPrefix(ln, "/") || strings.HasPrefix(ln, `\`) {
				return fmt.Errorf("阻断绝对符号链接: %s", ln)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(target), filepath.FromSlash(ln)))
			if resolved != destClean && !strings.HasPrefix(resolved, destClean+string(os.PathSeparator)) {
				return fmt.Errorf("阻断越界符号链接: %s -> %s", rel, ln)
			}
			links = append(links, deferredTarLink{target: target, linkName: ln, isHard: false})
		case tar.TypeLink:
			relLink, ok := stripNodeArchiveTopDir(hdr.Linkname)
			if !ok {
				return fmt.Errorf("无效硬链接目标: %s", hdr.Linkname)
			}
			resolved, err := safeArchiveJoin(destClean, relLink)
			if err != nil {
				return err
			}
			links = append(links, deferredTarLink{target: target, linkName: resolved, isHard: true})
		}
	}

	for _, lk := range links {
		if err := os.MkdirAll(filepath.Dir(lk.target), 0o755); err != nil {
			return err
		}
		_ = os.Remove(lk.target)
		if lk.isHard {
			if err := os.Link(lk.linkName, lk.target); err != nil {
				if cpErr := copySmallLinkFallback(lk.linkName, lk.target); cpErr != nil {
					return err
				}
			}
			continue
		}
		if err := os.Symlink(lk.linkName, lk.target); err != nil {
			src := filepath.Clean(filepath.Join(filepath.Dir(lk.target), filepath.FromSlash(lk.linkName)))
			if cpErr := copySmallLinkFallback(src, lk.target); cpErr != nil {
				return err
			}
		}
	}
	return nil
}

func copySmallLinkFallback(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, raw, 0o755)
}

// ---------- 子系统 2：软件安装目录（桌面端与 CLI 严格隔离探测）、异步任务队列与自动配置 ----------

func isStandaloneDesktopVariantID(norm string) bool {
	return norm == "claude-desktop" || norm == "opencode-desktop" || norm == "codex-desktop" || norm == "cursor" || norm == "vscode"
}

func isBootstrapCLIAgentID(norm string) bool {
	switch norm {
	case "claude", "codex", "gemini", "opencode", "openclaw", "droid", "qwen", "codebuddy", "kimi", "aider", "pi":
		return true
	default:
		return false
	}
}

func isDesktopGUIPathForCLI(cliAppID, candidate string) bool {
	low := strings.ToLower(filepath.ToSlash(strings.TrimSpace(candidate)))
	if low == "" {
		return false
	}
	if strings.Contains(low, ".app/") || strings.HasSuffix(low, ".app") || strings.HasPrefix(low, "/applications/") {
		return true
	}
	if cliAppID == "claude" && (strings.Contains(low, "anthropicclaude") || strings.Contains(low, "/programs/claude/")) {
		return true
	}
	if cliAppID == "codex" && (strings.Contains(low, "/programs/codex/") || strings.Contains(low, "/program files/codex/")) {
		return true
	}
	if cliAppID == "opencode" && (strings.Contains(low, "ai.opencode.desktop") || strings.Contains(low, "/programs/opencode/")) {
		return true
	}
	if cliAppID == "codebuddy" && (strings.Contains(low, "/programs/codebuddy") || strings.Contains(low, "/program files/codebuddy")) {
		return true
	}
	return false
}

func detectRooCodeExtensionInstalled() bool {
	var roots []string
	if custom := strings.TrimSpace(os.Getenv("OHLAO_IDE_EXTENSIONS_DIR")); custom != "" {
		roots = append(roots, filepath.Clean(custom))
	}
	h := homeDir()
	if h != "" {
		roots = append(roots,
			filepath.Join(h, ".vscode", "extensions"),
			filepath.Join(h, ".cursor", "extensions"),
		)
	}
	for _, r := range roots {
		entries, err := os.ReadDir(r)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			low := strings.ToLower(ent.Name())
			if strings.HasPrefix(low, "rooveterinaryinc.roo-cline") || strings.HasPrefix(low, "saoudrizwan.claude-dev") {
				return true
			}
		}
	}
	return false
}

func findIDEExtensionCLIs() []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || !exists(p) {
			return
		}
		k := strings.ToLower(filepath.Clean(p))
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, p)
	}
	if bootstrapTargetOS == "windows" {
		lad := os.Getenv("LOCALAPPDATA")
		pf := os.Getenv("ProgramFiles")
		pf86 := os.Getenv("ProgramFiles(x86)")
		add(filepath.Join(lad, "Programs", "cursor", "resources", "app", "bin", "cursor.cmd"))
		add(filepath.Join(pf, "Cursor", "resources", "app", "bin", "cursor.cmd"))
		add(filepath.Join(lad, "Programs", "Microsoft VS Code", "bin", "code.cmd"))
		add(filepath.Join(pf, "Microsoft VS Code", "bin", "code.cmd"))
		add(filepath.Join(pf86, "Microsoft VS Code", "bin", "code.cmd"))
	} else if bootstrapTargetOS == "darwin" {
		h := homeDir()
		add("/Applications/Cursor.app/Contents/Resources/app/bin/cursor")
		add(filepath.Join(h, "Applications", "Cursor.app", "Contents", "Resources", "app", "bin", "cursor"))
		add("/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code")
		add(filepath.Join(h, "Applications", "Visual Studio Code.app", "Contents", "Resources", "app", "bin", "code"))
	}
	for _, bin := range []string{"cursor", "code"} {
		if lp, err := bootstrapLookPath(bin); err == nil {
			add(lp)
		}
	}
	return out
}

// detectBootstrapAppExecutable 严格隔离图形桌面版（.exe/.app）与命令行工具（CLI）路径探测，防止双向串台
func detectBootstrapAppExecutable(appID string) string {
	norm := strings.ToLower(strings.TrimSpace(appID))
	isCLIAgent := isBootstrapCLIAgentID(norm)

	bootstrapHookMu.RLock()
	hook := bootstrapDetectExecutableHook
	isCustomHook := bootstrapDetectHookCustom
	bootstrapHookMu.RUnlock()

	if isCustomHook && hook != nil && !isStandaloneDesktopVariantID(norm) && !isCLIAgent {
		if p := strings.TrimSpace(hook(norm)); p != "" && exists(p) {
			return p
		}
	}
	if !isCustomHook && !isStandaloneDesktopVariantID(norm) && !isCLIAgent && norm != "roo-code" {
		if hook != nil {
			if p := strings.TrimSpace(hook(norm)); p != "" && exists(p) {
				return p
			}
		} else if !isRunningUnderGoTest() {
			if p := strings.TrimSpace(DetectPlatformExecutable(norm)); p != "" && exists(p) {
				return p
			}
		}
	}

	switch norm {
	case "nisoo":
		var cands []string
		if bootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(managedAppsRoot(), "nisoo", "Nisoo.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Nisoo", "Nisoo.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "nisoo", "Nisoo.exe"),
			)
		} else if bootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Nisoo.app", filepath.Join(homeDir(), "Applications", "Nisoo.app"))
		} else {
			cands = append(cands, filepath.Join(managedAppsRoot(), "nisoo", "nisoo"))
		}
		for _, c := range cands {
			if c != "" && exists(c) {
				return c
			}
		}
		if lp, err := bootstrapLookPath("nisoo"); err == nil && lp != "" && exists(lp) {
			return lp
		}
	case "cherry":
		var cands []string
		if bootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "cherry-studio", "Cherry Studio.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Cherry Studio", "Cherry Studio.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Cherry Studio", "Cherry Studio.exe"),
			)
		} else if bootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Cherry Studio.app", filepath.Join(homeDir(), "Applications", "Cherry Studio.app"))
		}
		for _, c := range cands {
			if c != "" && exists(c) {
				return c
			}
		}
		if lp, err := bootstrapLookPath("cherry-studio"); err == nil && lp != "" && exists(lp) {
			return lp
		}
	case "chatbox":
		var cands []string
		if bootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "chatbox", "Chatbox.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Chatbox", "Chatbox.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "chatbox", "Chatbox.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Chatbox", "Chatbox.exe"),
			)
		} else if bootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Chatbox.app", filepath.Join(homeDir(), "Applications", "Chatbox.app"))
		}
		for _, c := range cands {
			if c != "" && exists(c) {
				return c
			}
		}
		if lp, err := bootstrapLookPath("chatbox"); err == nil && lp != "" && exists(lp) {
			return lp
		}
	case "antigravity":
		if dir := resolveDir(); dir != "" {
			if bootstrapTargetOS == "windows" {
				exe := filepath.Join(dir, "Antigravity.exe")
				if exists(exe) {
					return exe
				}
			} else if bootstrapTargetOS == "darwin" {
				if strings.HasSuffix(strings.ToLower(dir), ".app") && exists(dir) {
					return dir
				}
				app := "/Applications/Antigravity.app"
				if exists(app) {
					return app
				}
			} else {
				exe := filepath.Join(dir, "antigravity")
				if exists(exe) {
					return exe
				}
			}
		}
	case "claude-desktop":
		var cands []string
		if bootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "AnthropicClaude", "claude.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Claude", "Claude.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Claude", "Claude.exe"),
			)
		} else if bootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Claude.app", filepath.Join(homeDir(), "Applications", "Claude.app"))
		}
		for _, c := range cands {
			if c != "" && exists(c) {
				return c
			}
		}
	case "opencode-desktop":
		var cands []string
		if bootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "ai.opencode.desktop", "OpenCode.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "OpenCode", "OpenCode.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "opencode-desktop", "OpenCode.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "OpenCode", "OpenCode.exe"),
			)
		} else if bootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/OpenCode.app", filepath.Join(homeDir(), "Applications", "OpenCode.app"))
		}
		for _, c := range cands {
			if c != "" && exists(c) {
				return c
			}
		}
	case "codex-desktop":
		var cands []string
		if bootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Codex", "Codex.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Codex", "Codex.exe"),
			)
		} else if bootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Codex.app", filepath.Join(homeDir(), "Applications", "Codex.app"))
		}
		for _, c := range cands {
			if c != "" && exists(c) {
				return c
			}
		}
	case "cursor":
		var cands []string
		if bootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "cursor", "Cursor.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Cursor", "Cursor.exe"),
			)
		} else if bootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Cursor.app", filepath.Join(homeDir(), "Applications", "Cursor.app"))
		} else {
			if lp, err := bootstrapLookPath("cursor"); err == nil && lp != "" && exists(lp) {
				return lp
			}
		}
		for _, c := range cands {
			if c != "" && exists(c) {
				return c
			}
		}
	case "zed":
		var cands []string
		if bootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Zed", "Zed.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Zed", "bin", "zed.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Zed", "Zed.exe"),
			)
		} else if bootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Zed.app", filepath.Join(homeDir(), "Applications", "Zed.app"))
		} else {
			cands = append(cands,
				filepath.Join(homeDir(), ".local", "bin", "zed"),
				"/usr/bin/zed",
				"/usr/local/bin/zed",
			)
			if lp, err := bootstrapLookPath("zed"); err == nil && lp != "" && exists(lp) {
				cands = append(cands, lp)
			}
		}
		for _, c := range cands {
			if c != "" && exists(c) {
				return c
			}
		}
	case "vscode":
		var cands []string
		if bootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Microsoft VS Code", "Code.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Microsoft VS Code", "Code.exe"),
				filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft VS Code", "Code.exe"),
			)
		} else if bootstrapTargetOS == "darwin" {
			cands = append(cands,
				"/Applications/Visual Studio Code.app",
				filepath.Join(homeDir(), "Applications", "Visual Studio Code.app"),
			)
		} else {
			cands = append(cands, "/usr/share/code/code", "/usr/bin/code")
			if lp, err := bootstrapLookPath("code"); err == nil && lp != "" && exists(lp) {
				cands = append(cands, lp)
			}
		}
		for _, c := range cands {
			if c != "" && exists(c) {
				return c
			}
		}
	case "roo-code":
		if detectRooCodeExtensionInstalled() {
			if curExe := detectBootstrapAppExecutable("cursor"); curExe != "" {
				return curExe
			}
			if vsExe := detectBootstrapAppExecutable("vscode"); vsExe != "" {
				return vsExe
			}
		}
	case "claude", "codex", "gemini", "opencode", "openclaw", "droid", "qwen", "codebuddy", "kimi", "aider", "pi":
		item, ok := lookupBootstrapCatalogItem(norm)
		if !ok || item.cliBinName == "" {
			return ""
		}
		bin := item.cliBinName
		var cands []string
		if bootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(managedNpmGlobalBinDir(), bin+".cmd"),
				filepath.Join(managedNpmGlobalBinDir(), bin+".exe"),
				filepath.Join(appData(), "npm", bin+".cmd"),
				filepath.Join(homeDir(), ".local", "bin", bin+".exe"),
				filepath.Join(homeDir(), ".local", "bin", bin+".cmd"),
				filepath.Join(homeDir(), ".cargo", "bin", bin+".exe"),
			)
		} else {
			cands = append(cands,
				filepath.Join(managedNpmGlobalBinDir(), bin),
				filepath.Join(homeDir(), ".npm-global", "bin", bin),
				filepath.Join(homeDir(), ".local", "bin", bin),
				filepath.Join(homeDir(), ".cargo", "bin", bin),
				filepath.Join(homeDir(), ".opencode", "bin", bin),
				"/opt/homebrew/bin/"+bin,
				"/usr/local/bin/"+bin,
			)
		}
		for _, c := range cands {
			if c != "" && exists(c) && !isDesktopGUIPathForCLI(norm, c) {
				return c
			}
		}
		if lp, err := bootstrapLookPath(bin); err == nil && lp != "" && exists(lp) && !isDesktopGUIPathForCLI(norm, lp) {
			return lp
		}
		if hook != nil {
			if p := strings.TrimSpace(hook(norm)); p != "" && exists(p) && !isDesktopGUIPathForCLI(norm, p) {
				return p
			}
		}
	case "magpie":
		if cli := findMagpieCLI(); cli != "" && exists(cli) {
			return cli
		}
		if bootstrapTargetOS == "darwin" && exists("/Applications/Magpie.app") {
			return "/Applications/Magpie.app"
		}
		if bootstrapTargetOS == "windows" {
			cand := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Magpie", "Magpie.exe")
			if exists(cand) {
				return cand
			}
		}
	}
	return ""
}

func isBootstrapAppConfigured(item bootstrapAppCatalogItem) bool {
	targetID := item.configTargetID
	if targetID == "" {
		targetID = item.AppID
	}
	if _, ok := findPlatformMeta(targetID); ok {
		conf, _, _ := detectPlatformConfigured(targetID)
		return conf && platformMode(targetID) == "gateway" && strings.TrimSpace(currentKey()) != ""
	}
	return false
}

func resolveNisooMobileAPKMeta(ctx context.Context) (apkURL string, apkName string) {
	nisooMobileCacheMu.Lock()
	if nisooMobileAPKURL != "" && time.Since(nisooMobileCachedAt) < nisooMobileMetaTTL {
		u, n := nisooMobileAPKURL, nisooMobileAPKName
		nisooMobileCacheMu.Unlock()
		return u, n
	}
	nisooMobileCacheMu.Unlock()

	fetchCtx, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
	defer cancel()
	rel, err := fetchLatestGitHubRelease(fetchCtx, "margetrp-hub/nisoo")
	if err == nil && rel != nil {
		if asset := pickNisooAndroidAPKAsset(rel); asset != nil && asset.BrowserDownloadURL != "" {
			nisooMobileCacheMu.Lock()
			nisooMobileAPKURL = asset.BrowserDownloadURL
			nisooMobileAPKName = asset.Name
			nisooMobileCachedAt = time.Now()
			nisooMobileCacheMu.Unlock()
			return asset.BrowserDownloadURL, asset.Name
		}
	}
	return "", ""
}

func pickNisooAndroidAPKAsset(rel *githubReleasePayload) *githubReleaseAsset {
	if rel == nil {
		return nil
	}
	for i := range rel.Assets {
		a := &rel.Assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if strings.HasPrefix(low, "nisoo-") && strings.HasSuffix(low, "-android-release.apk") {
			return a
		}
	}
	for i := range rel.Assets {
		a := &rel.Assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if strings.HasPrefix(low, "nisoo-") && strings.HasSuffix(low, ".apk") {
			return a
		}
	}
	return nil
}

func findDownloadedNisooAPKPath(preferredName string) string {
	wsDir, _ := resolveUnifiedWorkspaceDir()
	dlDir := filepath.Join(wsDir, "downloads")
	if preferredName != "" {
		cand := filepath.Join(dlDir, filepath.Base(preferredName))
		if exists(cand) {
			return cand
		}
	}
	entries, err := os.ReadDir(dlDir)
	if err != nil {
		return ""
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		low := strings.ToLower(ent.Name())
		if strings.HasPrefix(low, "nisoo-") && strings.HasSuffix(low, ".apk") {
			return filepath.Join(dlDir, ent.Name())
		}
	}
	return ""
}

func buildMobileCatalogItems(ctx context.Context) []bootstrapMobileAppItem {
	out := make([]bootstrapMobileAppItem, 0, len(bootstrapMobileCatalogTemplate))
	for _, tpl := range bootstrapMobileCatalogTemplate {
		it := tpl
		it.Platforms = append([]string{}, tpl.Platforms...)
		if it.AppID == "nisoo-mobile" {
			apkURL, apkName := resolveNisooMobileAPKMeta(ctx)
			if apkURL != "" {
				it.DownloadURL = apkURL
				it.QRURL = apkURL
			}
			it.DownloadedPath = findDownloadedNisooAPKPath(apkName)
		}
		out = append(out, it)
	}
	return out
}

func buildMobileConnectGuide() bootstrapMobileConnectGuide {
	ep := strings.TrimRight(strings.TrimSpace(activeEndpoint()), "/")
	if ep == "" {
		ep = defaultEndpoint
	}
	k := strings.TrimSpace(currentKey())
	mask := ""
	if k != "" {
		mask = maskKey(k)
	}
	var recModels []string
	defModel := ""
	setMu.Lock()
	for _, m := range cfg.PlatformModels {
		m = strings.TrimSpace(m)
		if m != "" {
			if defModel == "" {
				defModel = m
			}
			recModels = appendUniqueString(recModels, m)
		}
	}
	setMu.Unlock()
	if recModels == nil {
		recModels = []string{}
	}
	return bootstrapMobileConnectGuide{
		Endpoint:          ep,
		BaseURLOpenAI:     ep + "/v1",
		BaseURLAnthropic:  ep,
		BaseURLGemini:     ep,
		DefaultModel:      defModel,
		RecommendedModels: recModels,
		HasConfiguredKey:  k != "",
		KeyMask:           mask,
		Steps: []string{
			"1. 在手机端打开客户端「设置 -> 模型服务 / 自定义接口」",
			"2. 接口类型选择 OpenAI 兼容，API 地址填写上方 Base URL（以 /v1 结尾）",
			"3. 填入您个人的 OHLAO API 密钥并从模型列表拉取可用模型即可使用",
		},
	}
}

// apiBootstrapCatalog GET /api/bootstrap/catalog
func apiBootstrapCatalog(w http.ResponseWriter, r *http.Request) {
	items := make([]bootstrapAppCatalogItem, 0, len(bootstrapCatalogTemplate))
	for _, tpl := range bootstrapCatalogTemplate {
		it := tpl
		exe := detectBootstrapAppExecutable(it.AppID)
		it.ExePath = exe
		it.Installed = exe != "" || (it.AppID == "antigravity" && detectPlatformInstalled("antigravity"))
		it.Configured = isBootstrapAppConfigured(it)
		items = append(items, it)
	}
	_, nodeReady := collectBootstrapPrereqs()
	wsDir, _ := resolveUnifiedWorkspaceDir()
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"hasDefaultKey":      strings.TrimSpace(currentKey()) != "",
		"nodeReadyForNpm":    nodeReady,
		"workspaceDir":       wsDir,
		"items":              items,
		"mobileApps":         buildMobileCatalogItems(r.Context()),
		"mobileConnectGuide": buildMobileConnectGuide(),
	})
}

// apiBootstrapInstall POST /api/bootstrap/install
func apiBootstrapInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		AppID         string `json:"appId"`
		AutoConfigure *bool  `json:"autoConfigure"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	item, ok := lookupBootstrapCatalogItem(req.AppID)
	if !ok {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "不在官方白名单内的客户端标识"})
		return
	}
	autoCfg := true
	if req.AutoConfigure != nil {
		autoCfg = *req.AutoConfigure
	}
	if item.Group == "mobile" {
		autoCfg = false
	}

	bootstrapJobsMu.Lock()
	for _, jid := range bootstrapJobsOrd {
		if existing, existsJob := bootstrapJobsMap[jid]; existsJob && existing.AppID == item.AppID && existing.Status == "running" {
			snap := existing.snapshot()
			bootstrapJobsMu.Unlock()
			writeBootstrapJSON(w, http.StatusOK, map[string]any{"ok": true, "deduped": true, "job": snap})
			return
		}
	}
	bootstrapJobsMu.Unlock()

	job := enqueueCustomBootstrapJob(item.AppID, item.Name, func(ctx context.Context, update func(pct int, stage, logLine string)) (bootstrapExecOutcome, error) {
		return executeCatalogAppInstall(ctx, item, update)
	}, autoCfg)

	writeBootstrapJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
}

func enqueueCustomBootstrapJob(
	appID string,
	appName string,
	runner func(ctx context.Context, update func(pct int, stage, logLine string)) (bootstrapExecOutcome, error),
	autoCfg bool,
) bootstrapInstallJob {
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()

	bootstrapJobsMu.Lock()
	bootstrapJobSeq++
	jid := fmt.Sprintf("job-%d-%d", now.UnixMilli(), bootstrapJobSeq)
	job := &bootstrapInstallJob{
		JobID:         jid,
		AppID:         appID,
		AppName:       appName,
		Status:        "running",
		ProgressPct:   2,
		StageLabel:    "正在准备安装环境…",
		Logs:          []string{fmt.Sprintf("[%s] 开始准备 %s", now.Format("15:04:05"), appName)},
		AutoConfigure: autoCfg,
		StartedAt:     now.Format(time.RFC3339),
		UpdatedUnixMs: now.UnixMilli(),
		cancel:        cancel,
	}
	bootstrapJobsMap[jid] = job
	bootstrapJobsOrd = append(bootstrapJobsOrd, jid)
	if len(bootstrapJobsOrd) > maxBootstrapJobHistory {
		var kept []string
		for _, id := range bootstrapJobsOrd {
			j := bootstrapJobsMap[id]
			if j != nil && (j.Status == "running" || len(bootstrapJobsOrd)-len(kept) <= maxBootstrapJobHistory) {
				kept = append(kept, id)
			} else {
				delete(bootstrapJobsMap, id)
			}
		}
		bootstrapJobsOrd = kept
	}
	snap := job.snapshot()
	bootstrapJobsMu.Unlock()

	updateFn := func(pct int, stage, logLine string) {
		bootstrapJobsMu.Lock()
		defer bootstrapJobsMu.Unlock()
		if job.Status != "running" {
			return
		}
		if pct > job.ProgressPct && pct <= 100 {
			job.ProgressPct = pct
		}
		if strings.TrimSpace(stage) != "" {
			job.StageLabel = scrubBootstrapSecret(stage, "")
		}
		if strings.TrimSpace(logLine) != "" {
			entry := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), scrubBootstrapSecret(logLine, ""))
			job.Logs = append(job.Logs, entry)
			if len(job.Logs) > maxBootstrapJobLogs {
				job.Logs = append([]string{}, job.Logs[len(job.Logs)-maxBootstrapJobLogs:]...)
			}
		}
		job.UpdatedUnixMs = time.Now().UnixMilli()
	}

	go func() {
		defer cancel()
		outcome, err := runner(ctx, updateFn)

		isMobileTask := appID == "nisoo-mobile"
		isPrereqTask := strings.HasPrefix(appID, "prereq-")

		exePath := outcome.ExePath
		if exePath == "" && !isPrereqTask && !isMobileTask && !outcome.GuidedOnly {
			exePath = detectBootstrapAppExecutable(appID)
		}

		// 仅当程序确实安装到位（非仅打开网页/安装向导）时才触发自动写入配置
		var configured bool
		cfgNote := outcome.GuideNote
		if err == nil && autoCfg && !isPrereqTask && !isMobileTask && !outcome.GuidedOnly {
			if strings.TrimSpace(currentKey()) != "" {
				updateFn(94, "安装完成，正在写入接口配置…", "同步 OHLAO 接口与密钥配置")
				if cfgErr := autoConfigureInstalledApp(appID); cfgErr == nil {
					configured = true
					cfgNote = "已写入 OHLAO 接口配置，打开即可使用"
				} else {
					cfgNote = scrubBootstrapSecret(cfgErr.Error(), "")
				}
			} else {
				cfgNote = "配置默认密钥后可一键写入连接通道"
			}
		}

		bootstrapJobsMu.Lock()
		defer bootstrapJobsMu.Unlock()
		fin := time.Now()
		job.FinishedAt = fin.Format(time.RFC3339)
		job.UpdatedUnixMs = fin.UnixMilli()
		job.cancel = nil

		if job.Status == "cancelled" || errors.Is(err, context.Canceled) {
			job.Status = "cancelled"
			job.StageLabel = "已取消"
			job.Error = "任务已由用户取消"
			job.Logs = append(job.Logs, fmt.Sprintf("[%s] 任务已取消", fin.Format("15:04:05")))
			return
		}
		if err != nil {
			job.Status = "failed"
			cleanErr := scrubBootstrapSecret(err.Error(), "")
			job.Error = cleanErr
			job.StageLabel = "未完成：" + cleanErr
			job.Logs = append(job.Logs, fmt.Sprintf("[%s] 失败: %s", fin.Format("15:04:05"), cleanErr))
			return
		}
		job.Status = "succeeded"
		job.ProgressPct = 100
		job.Configured = configured
		job.ConfigNote = cfgNote
		job.GuidedOnly = outcome.GuidedOnly
		job.SavedPath = outcome.SavedPath

		if isMobileTask {
			job.CanLaunch = false
			job.StageLabel = "Android 安装包已下载并校验完成"
		} else if outcome.GuidedOnly {
			job.CanLaunch = false
			job.StageLabel = firstNonEmpty(cfgNote, "已打开官方安装引导，完成安装后返回此处写入配置")
		} else {
			job.ExePath = exePath
			job.CanLaunch = exePath != ""
			if configured {
				job.StageLabel = "安装并写入配置完成"
			} else {
				job.StageLabel = "安装完成"
			}
		}
		job.Logs = append(job.Logs, fmt.Sprintf("[%s] %s 完成", fin.Format("15:04:05"), appName))
	}()

	return snap
}

// apiBootstrapJobs GET /api/bootstrap/jobs
func apiBootstrapJobs(w http.ResponseWriter, r *http.Request) {
	bootstrapJobsMu.Lock()
	list := make([]bootstrapInstallJob, 0, len(bootstrapJobsOrd))
	for i := len(bootstrapJobsOrd) - 1; i >= 0; i-- {
		if j := bootstrapJobsMap[bootstrapJobsOrd[i]]; j != nil {
			list = append(list, j.snapshot())
		}
	}
	bootstrapJobsMu.Unlock()
	writeBootstrapJSON(w, http.StatusOK, map[string]any{"ok": true, "jobs": list})
}

// apiBootstrapCancel POST /api/bootstrap/cancel
func apiBootstrapCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		JobID string `json:"jobId"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.JobID) == "" {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "缺少有效的 jobId"})
		return
	}

	bootstrapJobsMu.Lock()
	job, ok := bootstrapJobsMap[strings.TrimSpace(req.JobID)]
	if !ok {
		bootstrapJobsMu.Unlock()
		writeBootstrapJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "未找到对应的任务"})
		return
	}
	cancelFn := job.cancel
	if job.Status == "running" {
		job.Status = "cancelled"
		job.StageLabel = "正在取消…"
		job.UpdatedUnixMs = time.Now().UnixMilli()
	}
	snap := job.snapshot()
	bootstrapJobsMu.Unlock()

	if cancelFn != nil {
		cancelFn()
	}
	writeBootstrapJSON(w, http.StatusOK, map[string]any{"ok": true, "job": snap})
}

func executeCatalogAppInstall(ctx context.Context, item bootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (bootstrapExecOutcome, error) {
	switch item.AppID {
	case "nisoo":
		exe, err := installNisooDesktop(ctx, item, update)
		return bootstrapExecOutcome{ExePath: exe}, err
	case "nisoo-mobile":
		saved, err := downloadNisooAndroidAPK(ctx, item, update)
		return bootstrapExecOutcome{SavedPath: saved}, err
	case "cherry", "chatbox", "cursor", "claude-desktop", "opencode-desktop", "codex-desktop", "zed", "vscode":
		return installDesktopPkgOrRelease(ctx, item, update)
	case "roo-code":
		return installRooCodeExtension(ctx, item, update)
	case "antigravity":
		return installAntigravityDesktop(ctx, item, update)
	case "claude", "codex", "gemini", "opencode", "openclaw", "droid", "qwen", "codebuddy", "pi":
		exe, err := installNpmCodingAgent(ctx, item, update)
		return bootstrapExecOutcome{ExePath: exe}, err
	case "kimi", "aider":
		return installPythonToolOrGuide(ctx, item, update)
	case "magpie":
		return installMagpieClient(ctx, item, update)
	default:
		return bootstrapExecOutcome{}, fmt.Errorf("未支持的安装项: %s", item.AppID)
	}
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
}

type githubReleasePayload struct {
	TagName string               `json:"tag_name"`
	HTMLURL string               `json:"html_url"`
	Assets  []githubReleaseAsset `json:"assets"`
}

func githubAPIBase() string {
	if custom := strings.TrimRight(strings.TrimSpace(bootstrapGitHubAPIBaseOverride), "/"); custom != "" {
		return custom
	}
	return "https://api.github.com"
}

func fetchLatestGitHubRelease(ctx context.Context, repo string) (*githubReleasePayload, error) {
	apiURL := fmt.Sprintf("%s/repos/%s/releases/latest", githubAPIBase(), repo)
	raw, err := fetchBootstrapSmallBytes(ctx, apiURL, 12*time.Second)
	if err != nil {
		return nil, err
	}
	var rel githubReleasePayload
	if err := json.Unmarshal(raw, &rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

func extractGitHubAssetDigestSHA256(a *githubReleaseAsset) string {
	if a == nil {
		return ""
	}
	d := strings.ToLower(strings.TrimSpace(a.Digest))
	if strings.HasPrefix(d, "sha256:") {
		hexPart := strings.TrimPrefix(d, "sha256:")
		if sha256HexExactRe.MatchString(hexPart) {
			return hexPart
		}
	}
	return ""
}

func installNisooDesktop(ctx context.Context, item bootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (string, error) {
	update(10, "正在查询 Nisoo · 阿栖 最新版本…", "查询官方仓库 margetrp-hub/nisoo")
	rel, err := fetchLatestGitHubRelease(ctx, item.githubRepo)
	if err != nil {
		return "", fmt.Errorf("查询 Nisoo 版本信息失败: %w", err)
	}

	if bootstrapTargetOS != "windows" {
		_ = openBootstrapURL(firstNonEmpty(rel.HTMLURL, item.OfficialURL))
		return "", fmt.Errorf("已打开 Nisoo 官方发布页，请下载对应系统版本后返回此处接入")
	}

	var targetAsset *githubReleaseAsset
	var sumsAsset *githubReleaseAsset
	wantArchKw := "win-x64"
	if bootstrapTargetArch == "arm64" {
		wantArchKw = "win-arm64"
	}

	for i := range rel.Assets {
		a := &rel.Assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if low == "sha256sums.txt" || low == "shasums256.txt" {
			sumsAsset = a
			continue
		}
		if strings.HasPrefix(low, "nisoo-") && strings.HasSuffix(low, "-standalone.exe") && strings.Contains(low, wantArchKw) {
			targetAsset = a
		}
	}
	if targetAsset == nil {
		for i := range rel.Assets {
			a := &rel.Assets[i]
			low := strings.ToLower(strings.TrimSpace(a.Name))
			if strings.HasPrefix(low, "nisoo-") && strings.HasSuffix(low, ".exe") && strings.Contains(low, "win") {
				targetAsset = a
				break
			}
		}
	}
	if targetAsset == nil {
		return "", fmt.Errorf("官方版本 (%s) 中未找到 Windows 程序包", rel.TagName)
	}
	if sumsAsset == nil {
		return "", fmt.Errorf("安全拦截：官方版本 (%s) 缺少 SHA256SUMS.txt 校验清单", rel.TagName)
	}

	update(20, "正在获取 SHA-256 校验清单…", "核验清单: "+sumsAsset.Name)
	rawSums, err := fetchBootstrapSmallBytes(ctx, sumsAsset.BrowserDownloadURL, 10*time.Second)
	if err != nil {
		return "", fmt.Errorf("下载 SHA256SUMS.txt 失败: %w", err)
	}
	expectedSHA, ok := parseSHA256FromChecksumText(string(rawSums), targetAsset.Name)
	if !ok {
		return "", fmt.Errorf("安全拦截：SHA256SUMS.txt 中未找到 %s 的 64 位 SHA-256 校验值", targetAsset.Name)
	}

	update(25, fmt.Sprintf("正在下载 Nisoo · 阿栖 %s…", rel.TagName), "下载文件: "+targetAsset.Name)
	tmpExe, err := downloadVerifiedArchiveToTemp(ctx, targetAsset.BrowserDownloadURL, expectedSHA, func(dlPct int) {
		update(25+(dlPct*60/100), fmt.Sprintf("正在下载 Nisoo · 阿栖 %s（%d%%）…", rel.TagName, dlPct), "")
	})
	if err != nil {
		return "", err
	}
	defer os.Remove(tmpExe)

	destDir := filepath.Join(managedAppsRoot(), "nisoo")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	destExe := filepath.Join(destDir, "Nisoo.exe")
	stageExe := destExe + ".staging"
	_ = os.Remove(stageExe)
	if err := moveOrCopyFile(tmpExe, stageExe, 0o755); err != nil {
		return "", fmt.Errorf("写入 Nisoo.exe 失败: %w", err)
	}
	if err := os.Rename(stageExe, destExe); err != nil {
		_ = os.Remove(destExe)
		if err2 := os.Rename(stageExe, destExe); err2 != nil {
			_ = os.Remove(stageExe)
			return "", fmt.Errorf("保存 Nisoo.exe 失败（若 Nisoo 正在运行请先关闭后重试）: %w", err2)
		}
	}

	update(90, "正在创建桌面快捷方式…", "保存路径: "+destExe)
	_ = createAppDesktopShortcut(destExe, "Nisoo · 阿栖")
	return destExe, nil
}

func downloadNisooAndroidAPK(ctx context.Context, item bootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (string, error) {
	update(10, "正在查询 Nisoo Android 最新安装包…", "查询官方仓库 margetrp-hub/nisoo")
	rel, err := fetchLatestGitHubRelease(ctx, item.githubRepo)
	if err != nil {
		return "", fmt.Errorf("查询 Nisoo Android 版本失败: %w", err)
	}

	apkAsset := pickNisooAndroidAPKAsset(rel)
	if apkAsset == nil {
		return "", fmt.Errorf("官方版本 (%s) 中未找到 Android APK 安装包", rel.TagName)
	}
	var sumsAsset *githubReleaseAsset
	for i := range rel.Assets {
		a := &rel.Assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if low == "sha256sums.txt" || low == "shasums256.txt" {
			sumsAsset = a
			break
		}
	}
	if sumsAsset == nil {
		return "", fmt.Errorf("安全拦截：官方版本 (%s) 缺少 SHA256SUMS.txt 校验清单", rel.TagName)
	}

	update(20, "正在获取 SHA-256 校验清单…", "核验清单: "+sumsAsset.Name)
	rawSums, err := fetchBootstrapSmallBytes(ctx, sumsAsset.BrowserDownloadURL, 10*time.Second)
	if err != nil {
		return "", fmt.Errorf("下载 SHA256SUMS.txt 失败: %w", err)
	}
	expectedSHA, ok := parseSHA256FromChecksumText(string(rawSums), apkAsset.Name)
	if !ok {
		return "", fmt.Errorf("安全拦截：SHA256SUMS.txt 中未找到 %s 的 64 位 SHA-256 校验值", apkAsset.Name)
	}

	update(25, fmt.Sprintf("正在下载 %s…", apkAsset.Name), "下载文件: "+apkAsset.Name)
	tmpAPK, err := downloadVerifiedArchiveToTemp(ctx, apkAsset.BrowserDownloadURL, expectedSHA, func(dlPct int) {
		update(25+(dlPct*65/100), fmt.Sprintf("正在下载 Nisoo Android APK（%d%%）…", dlPct), "")
	})
	if err != nil {
		return "", err
	}
	defer os.Remove(tmpAPK)

	wsDir, _ := resolveUnifiedWorkspaceDir()
	if err := initUnifiedWorkspaceStructure(wsDir); err != nil {
		return "", err
	}
	dlDir := filepath.Join(wsDir, "downloads")
	destAPK := filepath.Join(dlDir, filepath.Base(apkAsset.Name))
	stageAPK := destAPK + ".staging"
	_ = os.Remove(stageAPK)
	if err := moveOrCopyFile(tmpAPK, stageAPK, 0o644); err != nil {
		return "", fmt.Errorf("保存 APK 文件失败: %w", err)
	}
	if err := os.Rename(stageAPK, destAPK); err != nil {
		_ = os.Remove(destAPK)
		if err2 := os.Rename(stageAPK, destAPK); err2 != nil {
			_ = os.Remove(stageAPK)
			return "", fmt.Errorf("写入 APK 文件失败: %w", err2)
		}
	}

	nisooMobileCacheMu.Lock()
	nisooMobileAPKURL = apkAsset.BrowserDownloadURL
	nisooMobileAPKName = apkAsset.Name
	nisooMobileCachedAt = time.Now()
	nisooMobileCacheMu.Unlock()

	update(96, "APK 校验通过并已存入工作区 downloads 目录", "保存位置: "+destAPK)
	return destAPK, nil
}

func moveOrCopyFile(src, dst string, perm os.FileMode) error {
	if err := os.Rename(src, dst); err == nil {
		_ = os.Chmod(dst, perm)
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, cpErr := io.Copy(out, in)
	clErr := out.Close()
	if cpErr != nil {
		return cpErr
	}
	return clErr
}

// installDesktopPkgOrRelease 优先走 WinGet/Homebrew 静默安装；回退 GitHub Release 时强制核验 64 位 SHA-256（无校验摘要绝不执行二进制，改为打开官方下载页并返回诚实的 GuidedOnly 状态）
func installDesktopPkgOrRelease(ctx context.Context, item bootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (bootstrapExecOutcome, error) {
	if existing := detectBootstrapAppExecutable(item.AppID); existing != "" {
		update(90, item.Name+" 已安装，正在检查配置…", "检测到已有程序: "+existing)
		return bootstrapExecOutcome{ExePath: existing}, nil
	}

	if bootstrapTargetOS == "windows" && item.winGetID != "" {
		if wg := findWinGetBinary(); wg != "" {
			update(20, fmt.Sprintf("正在通过系统软件源安装 %s…", item.Name), "WinGet 安装 "+item.winGetID)
			if _, err := runBootstrapHiddenCmd(ctx, wg, []string{
				"install", "--id", item.winGetID, "-e", "--silent",
				"--accept-package-agreements", "--accept-source-agreements",
			}, nil); err == nil {
				if exe := detectBootstrapAppExecutable(item.AppID); exe != "" {
					return bootstrapExecOutcome{ExePath: exe}, nil
				}
			}
		}
	} else if bootstrapTargetOS == "darwin" && item.brewCask != "" {
		if brew := findBrewBinary(); brew != "" {
			update(20, fmt.Sprintf("正在通过 Homebrew 安装 %s…", item.Name), "brew install --cask "+item.brewCask)
			if _, err := runBootstrapHiddenCmd(ctx, brew, []string{"install", "--cask", item.brewCask}, nil); err == nil {
				if exe := detectBootstrapAppExecutable(item.AppID); exe != "" {
					return bootstrapExecOutcome{ExePath: exe}, nil
				}
			}
		}
	}

	if item.githubRepo != "" {
		update(35, fmt.Sprintf("正在查询 %s 官方版本校验信息…", item.Name), "查询 GitHub Release: "+item.githubRepo)
		if rel, err := fetchLatestGitHubRelease(ctx, item.githubRepo); err == nil {
			if asset, expectedSHA := resolveVerifiedDesktopReleaseInstaller(ctx, rel, item.preferAssetKw); asset != nil && expectedSHA != "" {
				update(45, fmt.Sprintf("正在下载并校验 %s 官方安装包…", item.Name), "下载: "+asset.Name)
				tmpPkg, dlErr := downloadVerifiedArchiveToTemp(ctx, asset.BrowserDownloadURL, expectedSHA, func(dlPct int) {
					update(45+(dlPct*40/100), fmt.Sprintf("正在下载 %s 安装包（%d%%）…", item.Name, dlPct), "")
				})
				if dlErr == nil {
					wsDir, _ := resolveUnifiedWorkspaceDir()
					_ = initUnifiedWorkspaceStructure(wsDir)
					finalPkg := filepath.Join(wsDir, "downloads", filepath.Base(asset.Name))
					_ = os.Remove(finalPkg)
					_ = moveOrCopyFile(tmpPkg, finalPkg, 0o755)
					_ = os.Remove(tmpPkg)
					if !isRunningUnderGoTest() {
						openSystemTarget(finalPkg)
					}
					if exe := detectBootstrapAppExecutable(item.AppID); exe != "" {
						return bootstrapExecOutcome{ExePath: exe, SavedPath: finalPkg}, nil
					}
					note := fmt.Sprintf("已校验 SHA-256 并打开 %s 安装向导（文件保存在 %s），安装完成后点击写入配置即可", item.Name, finalPkg)
					update(96, note, "安装程序路径: "+finalPkg)
					return bootstrapExecOutcome{
						SavedPath:  finalPkg,
						GuidedOnly: true,
						GuideNote:  note,
					}, nil
				}
			}
		}
	}

	if item.OfficialURL != "" {
		_ = openBootstrapURL(item.OfficialURL)
		note := fmt.Sprintf("已打开 %s 官方下载页面，完成安装后返回此处即可写入配置", item.Name)
		update(95, note, "官方下载页: "+item.OfficialURL)
		return bootstrapExecOutcome{
			GuidedOnly: true,
			GuideNote:  note,
		}, nil
	}
	return bootstrapExecOutcome{}, fmt.Errorf("未找到可用的 %s 官方安装源", item.Name)
}

// resolveVerifiedDesktopReleaseInstaller 仅返回同时具备官方 64 位 SHA-256 摘要（GitHub asset.digest 或同版本校验文件）的安装包
func resolveVerifiedDesktopReleaseInstaller(ctx context.Context, rel *githubReleasePayload, preferKw string) (*githubReleaseAsset, string) {
	if rel == nil {
		return nil, ""
	}
	var wantExts []string
	var archHints []string
	switch bootstrapTargetOS {
	case "windows":
		wantExts = []string{".exe", ".msi"}
		if bootstrapTargetArch == "arm64" {
			archHints = []string{"arm64"}
		} else {
			archHints = []string{"x64", "amd64", "win"}
		}
	case "darwin":
		wantExts = []string{".dmg", ".pkg"}
		if bootstrapTargetArch == "arm64" {
			archHints = []string{"arm64", "aarch64", "universal"}
		} else {
			archHints = []string{"x64", "intel", "universal"}
		}
	default:
		wantExts = []string{".appimage", ".deb"}
		archHints = []string{"x86_64", "amd64"}
	}

	kw := strings.ToLower(strings.TrimSpace(preferKw))
	matchAsset := func(requirePreferKw bool) *githubReleaseAsset {
		for _, hint := range archHints {
			for i := range rel.Assets {
				a := &rel.Assets[i]
				low := strings.ToLower(a.Name)
				if strings.Contains(low, "blockmap") {
					continue
				}
				if requirePreferKw && kw != "" && !strings.Contains(low, kw) {
					continue
				}
				for _, ext := range wantExts {
					if strings.HasSuffix(low, ext) && strings.Contains(low, hint) {
						return a
					}
				}
			}
		}
		return nil
	}

	picked := matchAsset(true)
	if picked == nil {
		picked = matchAsset(false)
	}
	if picked == nil {
		for i := range rel.Assets {
			a := &rel.Assets[i]
			low := strings.ToLower(a.Name)
			if strings.Contains(low, "blockmap") {
				continue
			}
			for _, ext := range wantExts {
				if strings.HasSuffix(low, ext) {
					picked = a
					break
				}
			}
			if picked != nil {
				break
			}
		}
	}
	if picked == nil {
		return nil, ""
	}

	// 1. 优先读取 GitHub Releases 原生返回的 sha256:<64hex> 摘要
	if digestHex := extractGitHubAssetDigestSHA256(picked); digestHex != "" {
		return picked, digestHex
	}

	// 2. 尝试读取同版本附带的 SHA256SUMS.txt / SHASUMS256.txt / <name>.sha256
	wantSidecar := strings.ToLower(picked.Name + ".sha256")
	for i := range rel.Assets {
		a := &rel.Assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if low == "sha256sums.txt" || low == "shasums256.txt" || low == "sha256sums" || low == wantSidecar {
			rawSums, err := fetchBootstrapSmallBytes(ctx, a.BrowserDownloadURL, 8*time.Second)
			if err != nil {
				continue
			}
			if shaHex, ok := parseSHA256FromChecksumText(string(rawSums), picked.Name); ok {
				return picked, shaHex
			}
		}
	}

	// 无可信 SHA-256 时严格拒绝自动下载执行
	return nil, ""
}

func installAntigravityDesktop(ctx context.Context, item bootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (bootstrapExecOutcome, error) {
	if exe := detectBootstrapAppExecutable("antigravity"); exe != "" {
		update(50, "已检测到 Antigravity，正在检查界面语言与主题配置…", "安装位置: "+exe)
		if !isRunningUnderGoTest() && !themeInstalled() {
			runThemeInstall(themeInstallOpts{})
		}
		return bootstrapExecOutcome{ExePath: exe}, nil
	}
	return installDesktopPkgOrRelease(ctx, item, update)
}

func bootstrapNpmRegistries() []string {
	if len(bootstrapNpmRegistriesOverride) > 0 {
		return append([]string{}, bootstrapNpmRegistriesOverride...)
	}
	return []string{
		"https://registry.npmjs.org",
		"https://registry.npmmirror.com",
	}
}

func pickFastestNpmRegistry(ctx context.Context) (fastest string, fallback string) {
	regs := bootstrapNpmRegistries()
	if len(regs) == 0 {
		return "https://registry.npmmirror.com", "https://registry.npmjs.org"
	}
	if len(regs) == 1 {
		return regs[0], regs[0]
	}

	raceCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	winCh := make(chan string, len(regs))
	for _, reg := range regs {
		rURL := strings.TrimRight(reg, "/")
		go func(base string) {
			pingURL := base + "/-/ping"
			if _, err := validateBootstrapHTTPSURL(pingURL); err != nil {
				return
			}
			req, err := http.NewRequestWithContext(raceCtx, http.MethodGet, pingURL, nil)
			if err != nil {
				return
			}
			resp, err := newBootstrapHTTPClient(2500 * time.Millisecond).Do(req)
			if err != nil {
				return
			}
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				select {
				case winCh <- base:
				default:
				}
			}
		}(rURL)
	}

	select {
	case winner := <-winCh:
		alt := regs[0]
		if strings.TrimRight(alt, "/") == winner && len(regs) > 1 {
			alt = regs[1]
		}
		return winner, strings.TrimRight(alt, "/")
	case <-raceCtx.Done():
		return strings.TrimRight(regs[len(regs)-1], "/"), strings.TrimRight(regs[0], "/")
	}
}

func installNpmCodingAgent(ctx context.Context, item bootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (string, error) {
	if item.npmPackage == "" {
		return "", fmt.Errorf("未配置 NPM 包白名单")
	}
	update(8, "正在检查 Node.js 运行时…", "检查 node 与 npm")
	if err := ensurePortableNodeAndNpm(ctx, func(subPct int, stage, logLine string) {
		mapped := 8 + (subPct * 40 / 100)
		update(mapped, stage, logLine)
	}); err != nil {
		return "", err
	}

	npmBin, _, _, ok := resolveUsableNpmBinary()
	if !ok {
		return "", fmt.Errorf("未能定位可用的 npm 安装器")
	}
	prefixDir := managedNpmGlobalDir()
	if err := os.MkdirAll(prefixDir, 0o755); err != nil {
		return "", err
	}

	update(52, "正在选择响应较快的软件镜像源…", "检测 NPM 官方源与镜像源延迟")
	primaryReg, backupReg := pickFastestNpmRegistry(ctx)

	runInstallWithReg := func(reg string) (string, error) {
		args := []string{
			"install", "-g", item.npmPackage,
			"--prefix", prefixDir,
			"--registry", reg,
			"--no-fund", "--no-audit", "--loglevel", "error",
		}
		return runBootstrapHiddenCmd(ctx, npmBin, args, nil)
	}

	update(60, fmt.Sprintf("正在安装 %s…", item.Name), fmt.Sprintf("npm install -g %s (源: %s)", item.npmPackage, primaryReg))
	out, err := runInstallWithReg(primaryReg)
	if err != nil && ctx.Err() == nil && backupReg != "" && backupReg != primaryReg {
		update(72, fmt.Sprintf("主下载源连接异常，切换备用源重试安装 %s…", item.Name), "切换备用源: "+backupReg)
		out, err = runInstallWithReg(backupReg)
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		tail := strings.TrimSpace(out)
		if len(tail) > 260 {
			tail = tail[len(tail)-260:]
		}
		return "", fmt.Errorf("NPM 安装 %s 未成功: %v %s", item.Name, err, tail)
	}

	_ = ensureManagedDirsInPath(managedPortableNodeBinDir(), managedNpmGlobalBinDir())
	exe := detectBootstrapAppExecutable(item.AppID)
	update(92, item.Name+" 安装完成", "可执行文件位置: "+firstNonEmpty(exe, managedNpmGlobalBinDir()))
	return exe, nil
}

func installMagpieClient(ctx context.Context, item bootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (bootstrapExecOutcome, error) {
	if exe := detectBootstrapAppExecutable("magpie"); exe != "" {
		return bootstrapExecOutcome{ExePath: exe}, nil
	}
	if bootstrapTargetOS == "darwin" {
		if brew := findBrewBinary(); brew != "" {
			update(30, "正在通过 Homebrew 安装 Magpie…", "brew install --cask magpie")
			if _, err := runBootstrapHiddenCmd(ctx, brew, []string{"install", "--cask", "magpie"}, nil); err == nil {
				if exe := detectBootstrapAppExecutable("magpie"); exe != "" {
					return bootstrapExecOutcome{ExePath: exe}, nil
				}
			}
		}
	}
	_ = openBootstrapURL(item.OfficialURL)
	note := "已打开 Magpie 官方网站，完成安装后返回此处即可接入"
	update(95, note, "打开: "+item.OfficialURL)
	return bootstrapExecOutcome{
		GuidedOnly: true,
		GuideNote:  note,
	}, nil
}

func installRooCodeExtension(ctx context.Context, item bootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (bootstrapExecOutcome, error) {
	if existing := detectBootstrapAppExecutable("roo-code"); existing != "" {
		update(90, "已检测到 Roo Code / Cline 扩展，正在检查接口配置…", "宿主编辑器: "+existing)
		return bootstrapExecOutcome{ExePath: existing}, nil
	}

	ideCLIs := findIDEExtensionCLIs()
	if len(ideCLIs) > 0 {
		var installedCount int
		var lastErr error
		for idx, cliBin := range ideCLIs {
			pct := 25 + idx*30
			update(pct, fmt.Sprintf("正在向本地编辑器安装 Roo Code 扩展 (%d/%d)…", idx+1, len(ideCLIs)), "执行 --install-extension rooveterinaryinc.roo-cline: "+cliBin)
			if _, err := runBootstrapHiddenCmd(ctx, cliBin, []string{"--install-extension", "rooveterinaryinc.roo-cline", "--force"}, nil); err != nil {
				if ctx.Err() != nil {
					return bootstrapExecOutcome{}, ctx.Err()
				}
				lastErr = err
				continue
			}
			installedCount++
		}
		if installedCount > 0 {
			hostExe := firstNonEmpty(detectBootstrapAppExecutable("cursor"), detectBootstrapAppExecutable("vscode"))
			update(92, "Roo Code 扩展安装完成", "已安装至本地编辑器")
			return bootstrapExecOutcome{ExePath: hostExe}, nil
		}
		if lastErr != nil {
			_ = openBootstrapURL(item.OfficialURL)
			note := fmt.Sprintf("自动安装扩展未成功（%v），已打开 Roo Code 官方页面查看手动安装说明", lastErr)
			update(95, note, item.OfficialURL)
			return bootstrapExecOutcome{GuidedOnly: true, GuideNote: note}, nil
		}
	}

	_ = openBootstrapURL(item.OfficialURL)
	note := "未检测到本地 VS Code 或 Cursor 命令行工具，已打开 Roo Code 官方页面（也可先安装 VS Code 或 Cursor 后重试）"
	update(95, note, "打开: "+item.OfficialURL)
	return bootstrapExecOutcome{
		GuidedOnly: true,
		GuideNote:  note,
	}, nil
}

func findPythonToolManagerBinary(toolName string) string {
	var cands []string
	if lp, err := bootstrapLookPath(toolName); err == nil && lp != "" {
		cands = append(cands, lp)
	}
	h := homeDir()
	if bootstrapTargetOS == "windows" {
		cands = append(cands,
			filepath.Join(h, ".local", "bin", toolName+".exe"),
			filepath.Join(h, ".cargo", "bin", toolName+".exe"),
			filepath.Join(appData(), "Python", "Scripts", toolName+".exe"),
		)
	} else {
		cands = append(cands,
			filepath.Join(h, ".local", "bin", toolName),
			filepath.Join(h, ".cargo", "bin", toolName),
			"/opt/homebrew/bin/"+toolName,
			"/usr/local/bin/"+toolName,
		)
	}
	for _, c := range cands {
		if c != "" && exists(c) {
			return c
		}
	}
	return ""
}

func installPythonToolOrGuide(ctx context.Context, item bootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (bootstrapExecOutcome, error) {
	if existing := detectBootstrapAppExecutable(item.AppID); existing != "" {
		update(90, item.Name+" 已安装，正在检查配置…", "可执行文件: "+existing)
		return bootstrapExecOutcome{ExePath: existing}, nil
	}
	if item.pyPackage == "" {
		return bootstrapExecOutcome{}, fmt.Errorf("未配置 Python 工具包白名单")
	}

	if uvBin := findPythonToolManagerBinary("uv"); uvBin != "" {
		update(25, fmt.Sprintf("正在通过 uv 安装 %s…", item.Name), fmt.Sprintf("uv tool install %s", item.pyPackage))
		if _, err := runBootstrapHiddenCmd(ctx, uvBin, []string{"tool", "install", "--upgrade", item.pyPackage}, nil); err == nil {
			_ = ensureManagedDirsInPath(filepath.Join(homeDir(), ".local", "bin"))
			if exe := detectBootstrapAppExecutable(item.AppID); exe != "" {
				update(92, item.Name+" 安装完成", "可执行文件: "+exe)
				return bootstrapExecOutcome{ExePath: exe}, nil
			}
		} else if ctx.Err() != nil {
			return bootstrapExecOutcome{}, ctx.Err()
		}
	}

	if pipxBin := findPythonToolManagerBinary("pipx"); pipxBin != "" {
		update(45, fmt.Sprintf("正在通过 pipx 安装 %s…", item.Name), fmt.Sprintf("pipx install %s", item.pyPackage))
		if _, err := runBootstrapHiddenCmd(ctx, pipxBin, []string{"install", item.pyPackage}, nil); err == nil {
			_ = ensureManagedDirsInPath(filepath.Join(homeDir(), ".local", "bin"))
			if exe := detectBootstrapAppExecutable(item.AppID); exe != "" {
				update(92, item.Name+" 安装完成", "可执行文件: "+exe)
				return bootstrapExecOutcome{ExePath: exe}, nil
			}
		} else if ctx.Err() != nil {
			return bootstrapExecOutcome{}, ctx.Err()
		}
	}

	_ = openBootstrapURL(item.OfficialURL)
	note := fmt.Sprintf("未检测到本地 uv 或 pipx 环境，已打开 %s 官方网站查看安装指南", item.Name)
	update(95, note, "官方地址: "+item.OfficialURL)
	return bootstrapExecOutcome{
		GuidedOnly: true,
		GuideNote:  note,
	}, nil
}

func autoConfigureInstalledApp(appID string) error {
	norm := strings.ToLower(strings.TrimSpace(appID))
	switch norm {
	case "cursor":
		return fmt.Errorf("Cursor 安装完成：可在 Cursor -> Settings -> Models 中填入接口地址与密钥，或安装 Roo Code 扩展")
	case "vscode":
		return fmt.Errorf("VS Code 安装完成：可继续安装 Roo Code / Cline 扩展以接入 OHLAO 接口")
	case "claude-desktop":
		return fmt.Errorf("Claude 桌面版安装完成：登录或在设置中配置本地工具即可使用")
	case "opencode-desktop":
		norm = "opencode"
	case "codex-desktop":
		norm = "codex"
	}

	bootstrapHookMu.RLock()
	hook := bootstrapConfigurePlatformHook
	bootstrapHookMu.RUnlock()
	if hook != nil {
		if err := hook(norm); err != nil {
			return err
		}
		if !isRunningUnderGoTest() {
			saveSettings()
		}
		return nil
	}
	if _, ok := findPlatformMeta(norm); ok {
		if err := ConfigureSinglePlatformDefault(norm); err != nil {
			return err
		}
		saveSettings()
		return nil
	}
	return fmt.Errorf("该软件暂不支持自动改写配置文件，请在软件设置中填入接口信息")
}

// ---------- 子系统 3：一键启动（原生独立控制台窗口，零壳层拼接防命令注入）与连接测试 ----------

func resolveOrInitBeginnerWorkspace(rawWorkDir string, autoCreateDefault bool) (string, error) {
	trimmed := strings.TrimSpace(rawWorkDir)
	if trimmed != "" {
		clean, err := validateCustomWorkspaceDirInput(trimmed)
		if err != nil {
			return "", err
		}
		st, err := os.Stat(clean)
		if err != nil || !st.IsDir() {
			return "", fmt.Errorf("指定的工作目录不存在或不是有效文件夹")
		}
		return clean, nil
	}
	if !autoCreateDefault {
		return "", nil
	}
	wsDir, _ := resolveUnifiedWorkspaceDir()
	if err := initUnifiedWorkspaceStructure(wsDir); err != nil {
		return "", fmt.Errorf("初始化统一工作目录失败: %w", err)
	}
	return filepath.Join(wsDir, "projects"), nil
}

// apiBootstrapLaunch POST /api/bootstrap/launch
func apiBootstrapLaunch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		AppID   string `json:"appId"`
		WorkDir string `json:"workDir"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	item, ok := lookupBootstrapCatalogItem(req.AppID)
	if !ok || item.Group == "mobile" {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "不在可启动白名单内的客户端标识"})
		return
	}

	workDir, err := resolveOrInitBeginnerWorkspace(req.WorkDir, item.Group == "cli")
	if err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	exePath := detectBootstrapAppExecutable(item.AppID)
	if exePath == "" {
		writeBootstrapJSON(w, http.StatusNotFound, map[string]any{
			"ok":    false,
			"appId": item.AppID,
			"error": fmt.Sprintf("尚未在电脑上检测到 %s，请先完成安装", item.Name),
		})
		return
	}

	launchMode, err := launchWhitelistedApp(item, exePath, workDir)
	if err != nil {
		writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{
			"ok":    false,
			"appId": item.AppID,
			"error": scrubBootstrapSecret("启动失败: "+err.Error(), ""),
		})
		return
	}

	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"appId":   item.AppID,
		"appName": item.Name,
		"mode":    launchMode,
		"exePath": exePath,
		"workDir": workDir,
		"message": fmt.Sprintf("已启动 %s", item.Name),
	})
}

// resolveWindowsCLILaunchTarget 解析 npm 生成的 .cmd 包装脚本指向的 node.exe + 入口 JS，直接以原生可执行进程启动
func resolveWindowsCLILaunchTarget(exePath string) (bin string, args []string) {
	low := strings.ToLower(strings.TrimSpace(exePath))
	if !strings.HasSuffix(low, ".cmd") && !strings.HasSuffix(low, ".bat") {
		return exePath, nil
	}
	raw, err := os.ReadFile(exePath)
	if err != nil || len(raw) > 32*1024 {
		return exePath, nil
	}
	m := npmCmdNodeEntryRe.FindStringSubmatch(string(raw))
	if len(m) < 2 {
		return exePath, nil
	}
	baseDir := filepath.Clean(filepath.Dir(exePath))
	relScript := filepath.FromSlash(strings.ReplaceAll(m[1], `\`, "/"))
	entryPath := filepath.Clean(filepath.Join(baseDir, relScript))
	if !strings.HasPrefix(entryPath, baseDir+string(os.PathSeparator)) || !exists(entryPath) {
		return exePath, nil
	}
	if nodeExe, _, _, ok := resolveUsableNodeBinary(); ok && nodeExe != "" {
		return nodeExe, []string{entryPath}
	}
	return exePath, nil
}

func launchWhitelistedApp(item bootstrapAppCatalogItem, exePath, workDir string) (string, error) {
	if bootstrapLaunchRunnerOverride != nil {
		return bootstrapLaunchRunnerOverride(item, exePath, workDir)
	}
	if isRunningUnderGoTest() {
		if item.Group == "cli" {
			return "terminal", nil
		}
		return "desktop", nil
	}

	extraLaunchEnv := PlatformExtraLaunchEnv(item.AppID)

	if item.Group != "cli" || strings.HasSuffix(strings.ToLower(exePath), ".app") {
		if bootstrapTargetOS == "darwin" && strings.HasSuffix(strings.ToLower(exePath), ".app") {
			args := []string{"-a", exePath}
			if workDir != "" && item.Group == "desktop" {
				args = append(args, workDir)
			}
			cmd := hiddenCmd("open", args...)
			cmd.Env = buildEnvWithManagedPaths(extraLaunchEnv)
			return "desktop", cmd.Start()
		}
		var args []string
		if workDir != "" && item.Group == "desktop" {
			args = append(args, workDir)
		}
		cmd := noConsoleCmd(exePath, args...)
		if workDir != "" {
			cmd.Dir = workDir
		} else {
			cmd.Dir = filepath.Dir(exePath)
		}
		cmd.Env = buildEnvWithManagedPaths(extraLaunchEnv)
		return "desktop", cmd.Start()
	}

	childEnv := buildEnvWithManagedPaths(extraLaunchEnv)
	switch bootstrapTargetOS {
	case "windows":
		launchBin, launchArgs := resolveWindowsCLILaunchTarget(exePath)
		if wt := findWindowsTerminalBinary(); wt != "" {
			var wtArgs []string
			if workDir != "" && !strings.ContainsAny(workDir, ";\r\n") {
				wtArgs = append(wtArgs, "-d", workDir)
			}
			wtArgs = append(wtArgs, launchBin)
			wtArgs = append(wtArgs, launchArgs...)
			cmd := exec.Command(wt, wtArgs...)
			cmd.Dir = workDir
			cmd.Env = childEnv
			if err := cmd.Start(); err == nil {
				return "terminal", nil
			}
		}
		if strings.HasSuffix(strings.ToLower(launchBin), ".exe") {
			cmd := newConsoleCmd(launchBin, launchArgs...)
			cmd.Dir = workDir
			cmd.Env = childEnv
			return "terminal", cmd.Start()
		}
		_ = ensureManagedDirsInPath(managedPortableNodeBinDir(), managedNpmGlobalBinDir(), filepath.Join(homeDir(), ".local", "bin"))
		return "terminal", shellExecuteInDir(exePath, workDir)

	case "darwin":
		shLine := fmt.Sprintf("export PATH=%s:$PATH; cd %s && exec %s",
			posixSingleQuote(managedPortableNodeBinDir()+":"+managedNpmGlobalBinDir()+":"+filepath.Join(homeDir(), ".local", "bin")),
			posixSingleQuote(workDir),
			posixSingleQuote(exePath),
		)
		osa := fmt.Sprintf(`tell application "Terminal"
	activate
	do script %s
end tell`, strconvQuoteAppleScript(shLine))
		cmd := exec.Command("osascript", "-e", osa)
		cmd.Env = childEnv
		return "terminal", cmd.Start()

	default:
		for _, term := range []string{"x-terminal-emulator", "gnome-terminal", "konsole", "xfce4-terminal"} {
			if tp, err := bootstrapLookPath(term); err == nil && tp != "" {
				var cmd *exec.Cmd
				if term == "gnome-terminal" {
					cmd = exec.Command(tp, "--working-directory="+workDir, "--", exePath)
				} else {
					cmd = exec.Command(tp, "-e", exePath)
					cmd.Dir = workDir
				}
				cmd.Env = childEnv
				if err := cmd.Start(); err == nil {
					return "terminal", nil
				}
			}
		}
		return "", fmt.Errorf("未检测到可用的桌面终端程序")
	}
}

func posixSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func strconvQuoteAppleScript(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

// apiBootstrapHelloTest POST /api/bootstrap/hello-test
func apiBootstrapHelloTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		Model string `json:"model"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	}

	ep := strings.TrimRight(strings.TrimSpace(activeEndpoint()), "/")
	key := strings.TrimSpace(currentKey())
	if ep == "" || key == "" {
		writeBootstrapJSON(w, http.StatusOK, map[string]any{
			"ok":       false,
			"endpoint": ep,
			"error":    "尚未配置 OHLAO 密钥，请先登录或粘贴 API 密钥",
		})
		return
	}
	epURL, parseErr := neturl.Parse(ep)
	if parseErr != nil || epURL.Host == "" {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "当前网关节点地址无效"})
		return
	}

	model := strings.TrimSpace(req.Model)
	if model != "" && !safeModelIdentRe.MatchString(model) {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "模型标识格式不合法"})
		return
	}
	if model == "" {
		model = "claude-haiku-4-5-20251001"
	}

	ctx, cancel := context.WithTimeout(r.Context(), bootstrapHelloTimeout)
	defer cancel()

	start := time.Now()
	client := &http.Client{
		Timeout:   bootstrapHelloTimeout,
		Transport: bootstrapHTTPTransport,
		CheckRedirect: func(redirectReq *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return fmt.Errorf("重定向次数超限")
			}
			// 严禁跨 Host 或降级协议重定向，防止 x-api-key 自定义请求头外泄
			if !strings.EqualFold(redirectReq.URL.Scheme, epURL.Scheme) || !strings.EqualFold(redirectReq.URL.Host, epURL.Host) {
				return fmt.Errorf("已拦截跨域或降级重定向")
			}
			return nil
		},
	}
	prompt := "请用一句20字以内的简短自然中文回复连接测试成功并打个招呼"

	reply, usedModel, oaiErr := tryOpenAIHelloGreeting(ctx, client, ep, key, model, prompt)
	if oaiErr == nil && strings.TrimSpace(reply) != "" {
		writeBootstrapJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"replyText": scrubBootstrapSecret(strings.TrimSpace(reply), key),
			"model":     firstNonEmpty(usedModel, model),
			"protocol":  "openai",
			"latencyMs": time.Since(start).Milliseconds(),
			"endpoint":  ep,
		})
		return
	}

	reply, usedModel, antErr := tryAnthropicHelloGreeting(ctx, client, ep, key, model, prompt)
	if antErr == nil && strings.TrimSpace(reply) != "" {
		writeBootstrapJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"replyText": scrubBootstrapSecret(strings.TrimSpace(reply), key),
			"model":     firstNonEmpty(usedModel, model),
			"protocol":  "anthropic",
			"latencyMs": time.Since(start).Milliseconds(),
			"endpoint":  ep,
		})
		return
	}

	combinedErr := firstNonEmpty(errStr(oaiErr), errStr(antErr))
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":        false,
		"model":     model,
		"latencyMs": time.Since(start).Milliseconds(),
		"endpoint":  ep,
		"error":     scrubBootstrapSecret("连接测试未通过: "+combinedErr, key),
	})
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func tryOpenAIHelloGreeting(ctx context.Context, client *http.Client, ep, key, model, prompt string) (string, string, error) {
	payload := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens": 60,
		"stream":     false,
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/chat/completions", bytes.NewReader(rawBody))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("User-Agent", "OHLAO-Assistant/2.4")

	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d (%s)", resp.StatusCode, summarizeUpstreamErr(respBytes, key))
	}

	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", "", err
	}
	if len(parsed.Choices) == 0 {
		return "", parsed.Model, fmt.Errorf("响应缺少 choices")
	}
	text := extractMessageContentText(parsed.Choices[0].Message.Content)
	if strings.TrimSpace(text) == "" {
		return "", parsed.Model, fmt.Errorf("返回文本为空")
	}
	return text, parsed.Model, nil
}

func tryAnthropicHelloGreeting(ctx context.Context, client *http.Client, ep, key, model, prompt string) (string, string, error) {
	payload := map[string]any{
		"model":      model,
		"max_tokens": 60,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/messages", bytes.NewReader(rawBody))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", key)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("User-Agent", "OHLAO-Assistant/2.4")

	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d (%s)", resp.StatusCode, summarizeUpstreamErr(respBytes, key))
	}

	var parsed struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", "", err
	}
	var parts []string
	for _, block := range parsed.Content {
		if strings.TrimSpace(block.Text) != "" {
			parts = append(parts, strings.TrimSpace(block.Text))
		}
	}
	joined := strings.Join(parts, " ")
	if joined == "" {
		return "", parsed.Model, fmt.Errorf("返回内容为空")
	}
	return joined, parsed.Model, nil
}

func extractMessageContentText(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case []any:
		var sb strings.Builder
		for _, item := range val {
			if m, ok := item.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok {
					sb.WriteString(txt)
				}
			}
		}
		return sb.String()
	default:
		return ""
	}
}

func summarizeUpstreamErr(raw []byte, secret string) string {
	var env struct {
		Error any `json:"error"`
	}
	msg := ""
	if json.Unmarshal(raw, &env) == nil && env.Error != nil {
		switch e := env.Error.(type) {
		case string:
			msg = e
		case map[string]any:
			if m, ok := e["message"].(string); ok {
				msg = m
			}
		}
	}
	if msg == "" {
		msg = strings.TrimSpace(string(raw))
	}
	msg = strings.ReplaceAll(strings.ReplaceAll(msg, "\r", " "), "\n", " ")
	if len(msg) > 160 {
		msg = msg[:160] + "…"
	}
	return scrubBootstrapSecret(msg, secret)
}

// ---------- 子系统 4：环境与配置整理引擎（统一工作目录 · 全景盘点 · 无损整理） ----------

type tidySubdirStatus struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

type tidyWorkspaceStatus struct {
	Path      string             `json:"path"`
	IsDefault bool               `json:"isDefault"`
	IsPrimary bool               `json:"isPrimary"`
	Exists    bool               `json:"exists"`
	Subdirs   []tidySubdirStatus `json:"subdirs"`
}

type tidyClientInventoryItem struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Group            string `json:"group"`
	CategoryLabel    string `json:"categoryLabel"`
	Installed        bool   `json:"installed"`
	ExecutablePath   string `json:"executablePath,omitempty"`
	ConfigPath       string `json:"configPath,omitempty"`
	ConfigExists     bool   `json:"configExists"`
	Configurable     bool   `json:"configurable"`
	Mode             string `json:"mode"`
	Configured       bool   `json:"configured"`
	KeyAligned       bool   `json:"keyAligned"`
	EffectiveKeyID   string `json:"effectiveKeyId,omitempty"`
	EffectiveKeyMask string `json:"effectiveKeyMask,omitempty"`
	HasBackup        bool   `json:"hasBackup"`
}

type tidyScanSummary struct {
	InstalledCount       int   `json:"installedCount"`
	ConfiguredCount      int   `json:"configuredCount"`
	UnalignedCount       int   `json:"unalignedCount"`
	BackupProtectedCount int   `json:"backupProtectedCount"`
	InstallerCacheBytes  int64 `json:"installerCacheBytes"`
	InstallerCacheFiles  int   `json:"installerCacheFiles"`
	ExpiredStashBytes    int64 `json:"expiredStashBytes"`
	ExpiredStashCount    int   `json:"expiredStashCount"`
	ClientHealthBytes    int64 `json:"clientHealthBytes"`
	ClientHealthFiles    int   `json:"clientHealthFiles"`
	WorkspaceCount       int   `json:"workspaceCount"`
	ReclaimableBytes     int64 `json:"reclaimableBytes"`
	EnvConflictCount     int   `json:"envConflictCount"`
}

func buildSingleTidyWorkspaceStatus(wsDir string, isDef, isPrimary bool) tidyWorkspaceStatus {
	st, err := os.Stat(wsDir)
	wsExists := err == nil && st.IsDir()

	specs := []struct {
		name  string
		label string
	}{
		{"projects", "项目代码目录"},
		{"chats", "对话与文档目录"},
		{"downloads", "安装包与手机端下载"},
	}
	subs := make([]tidySubdirStatus, 0, len(specs))
	for _, sp := range specs {
		p := filepath.Join(wsDir, sp.name)
		pst, perr := os.Stat(p)
		subs = append(subs, tidySubdirStatus{
			Name:   sp.name,
			Label:  sp.label,
			Path:   p,
			Exists: perr == nil && pst.IsDir(),
		})
	}
	return tidyWorkspaceStatus{
		Path:      wsDir,
		IsDefault: isDef,
		IsPrimary: isPrimary,
		Exists:    wsExists,
		Subdirs:   subs,
	}
}

func buildTidyWorkspaceStatus() tidyWorkspaceStatus {
	wsDir, isDef, _ := loadUnifiedWorkspacePrefs()
	return buildSingleTidyWorkspaceStatus(wsDir, isDef, true)
}

func buildTidyWorkspacesStatus() []tidyWorkspaceStatus {
	primary, isDef, extras := loadUnifiedWorkspacePrefs()
	out := make([]tidyWorkspaceStatus, 0, 1+len(extras))
	out = append(out, buildSingleTidyWorkspaceStatus(primary, isDef, true))
	for _, ex := range extras {
		out = append(out, buildSingleTidyWorkspaceStatus(ex, false, false))
	}
	return out
}

func resolveRecommendedGroupKeyForPlatform(platformID string, keys []keyEntry, boundMap map[string]string, curID string) (keyEntry, bool) {
	if bid := strings.TrimSpace(boundMap[platformID]); bid != "" {
		for _, k := range keys {
			if k.ID == bid && strings.TrimSpace(k.Key) != "" {
				return k, true
			}
		}
	}
	if meta, ok := findPlatformMeta(platformID); ok {
		reqGrp, _ := requiredGroupForPlatform(meta)
		if reqGrp != "" && reqGrp != "multi" {
			for _, k := range keys {
				if strings.TrimSpace(k.Key) == "" {
					continue
				}
				if normalizeSub2APIGroupPlatform(k.GroupPlatform) == reqGrp {
					return k, true
				}
			}
		}
	}
	for _, k := range keys {
		if k.ID == curID && strings.TrimSpace(k.Key) != "" {
			return k, true
		}
	}
	for _, k := range keys {
		if strings.TrimSpace(k.Key) != "" {
			return k, true
		}
	}
	return keyEntry{}, false
}

func hasRunningBootstrapJob() bool {
	bootstrapJobsMu.Lock()
	defer bootstrapJobsMu.Unlock()
	for _, id := range bootstrapJobsOrd {
		if j := bootstrapJobsMap[id]; j != nil && j.Status == "running" {
			return true
		}
	}
	return false
}

func inspectInstallerCache() (totalBytes int64, fileCount int) {
	dlDir := bootstrapDownloadCacheDir()
	if st, err := os.Lstat(dlDir); err != nil || st.Mode()&os.ModeSymlink != 0 {
		return 0, 0
	}
	entries, err := os.ReadDir(dlDir)
	if err != nil {
		return 0, 0
	}
	jobRunning := hasRunningBootstrapJob()
	now := time.Now()
	for _, ent := range entries {
		if ent.IsDir() || ent.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, ierr := ent.Info()
		if ierr != nil {
			continue
		}
		if jobRunning && strings.HasSuffix(strings.ToLower(ent.Name()), ".part") && now.Sub(info.ModTime()) < 30*time.Minute {
			continue
		}
		totalBytes += info.Size()
		fileCount++
	}
	return totalBytes, fileCount
}

func inspectExpiredStashes(now time.Time) (totalBytes int64, itemCount int) {
	nowMs := now.UnixMilli()
	stashDir := profileUndoStashesDir()
	if entries, err := os.ReadDir(stashDir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
				continue
			}
			full := filepath.Join(stashDir, ent.Name())
			info, ierr := ent.Info()
			raw, rerr := os.ReadFile(full)
			if ierr != nil || rerr != nil {
				continue
			}
			var rec profileImportUndoRecord
			if json.Unmarshal(raw, &rec) != nil || rec.UndoToken == "" || (rec.ExpiresAtUnixMs > 0 && nowMs > rec.ExpiresAtUnixMs) {
				totalBytes += info.Size()
				itemCount++
			}
		}
	}
	rtRoot := managedRuntimeRoot()
	if rtEntries, err := os.ReadDir(rtRoot); err == nil {
		for _, ent := range rtEntries {
			if !ent.IsDir() || !strings.HasPrefix(ent.Name(), "node.staging-") {
				continue
			}
			if info, ierr := ent.Info(); ierr == nil && now.Sub(info.ModTime()) > time.Hour {
				totalBytes += computeDirSizeBytes(filepath.Join(rtRoot, ent.Name()), 4)
				itemCount++
			}
		}
	}
	return totalBytes, itemCount
}

func computeDirSizeBytes(root string, maxDepth int) int64 {
	if maxDepth < 0 {
		return 0
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	var sum int64
	for _, ent := range entries {
		if ent.Type()&os.ModeSymlink != 0 {
			continue
		}
		full := filepath.Join(root, ent.Name())
		if ent.IsDir() {
			sum += computeDirSizeBytes(full, maxDepth-1)
		} else if info, ierr := ent.Info(); ierr == nil {
			sum += info.Size()
		}
	}
	return sum
}

func isBatchQuietSyncPlatform(platformID string) bool {
	if platformID == "cherry" {
		return false
	}
	if platformID == "magpie" && findMagpieCLI() == "" {
		return false
	}
	return true
}

func collectTidyScanPayload() map[string]any {
	setMu.Lock()
	curID := cfg.CurrentID
	keys := append([]keyEntry{}, cfg.Keys...)
	boundCopy := map[string]string{}
	for k, v := range cfg.PlatformKeys {
		boundCopy[k] = v
	}
	setMu.Unlock()

	var defKey keyEntry
	hasDefKey := false
	for _, k := range keys {
		if k.ID == curID || (curID == "" && !hasDefKey) {
			defKey = k
			hasDefKey = strings.TrimSpace(k.Key) != ""
			if curID == "" {
				curID = k.ID
			}
		}
	}

	pStates := collectPlatformsState()
	clients := make([]tidyClientInventoryItem, 0, len(pStates)+4)
	seenPaths := map[string]bool{}
	var summary tidyScanSummary

	for _, p := range pStates {
		exe := p.ExecutablePath
		if exe == "" {
			exe = detectBootstrapAppExecutable(p.ID)
		}
		if exe != "" && p.ID != "roo-code" {
			seenPaths[strings.ToLower(filepath.Clean(exe))] = true
		}
		installed := p.Installed || exe != ""
		cfgExists := p.ConfigPath != "" && exists(p.ConfigPath)
		canBatchSync := isBatchQuietSyncPlatform(p.ID)
		aligned := false
		if installed {
			summary.InstalledCount++
			if p.Configured {
				summary.ConfiguredCount++
			}
			if p.HasBackup {
				summary.BackupProtectedCount++
			}
			recKey, hasRecKey := resolveRecommendedGroupKeyForPlatform(p.ID, keys, boundCopy, curID)
			if p.Configured && p.Mode == "gateway" && (!hasRecKey || p.EffectiveKeyID == recKey.ID) {
				aligned = true
			} else if !canBatchSync {
				aligned = p.Configured
			} else if hasRecKey {
				summary.UnalignedCount++
			}
		}
		catLabel := p.CategoryLabel
		if catLabel == "" {
			switch p.Group {
			case "chat":
				catLabel = "桌面对话"
			case "desktop":
				catLabel = "图形编程"
			default:
				catLabel = "终端工具"
			}
		}
		clients = append(clients, tidyClientInventoryItem{
			ID:               p.ID,
			Name:             p.Name,
			Group:            p.Group,
			CategoryLabel:    catLabel,
			Installed:        installed,
			ExecutablePath:   exe,
			ConfigPath:       p.ConfigPath,
			ConfigExists:     cfgExists,
			Configurable:     canBatchSync,
			Mode:             p.Mode,
			Configured:       p.Configured,
			KeyAligned:       aligned,
			EffectiveKeyID:   p.EffectiveKeyID,
			EffectiveKeyMask: p.EffectiveKeyMask,
			HasBackup:        p.HasBackup,
		})
	}

	// 附加展示本机已安装且尚未在上面计入的独立图形桌面客户端（防重复计数）
	for _, extraID := range []string{"claude-desktop", "opencode-desktop", "codex-desktop", "cursor", "vscode"} {
		exe := detectBootstrapAppExecutable(extraID)
		if exe == "" {
			continue
		}
		normExe := strings.ToLower(filepath.Clean(exe))
		if seenPaths[normExe] {
			continue
		}
		seenPaths[normExe] = true
		meta, ok := lookupBootstrapCatalogItem(extraID)
		if !ok {
			continue
		}
		summary.InstalledCount++
		clients = append(clients, tidyClientInventoryItem{
			ID:             meta.AppID,
			Name:           meta.Name,
			Group:          "desktop",
			CategoryLabel:  "图形编程",
			Installed:      true,
			ExecutablePath: exe,
			Configurable:   false,
			Mode:           "standalone",
			Configured:     isBootstrapAppConfigured(meta),
			KeyAligned:     true,
		})
	}

	cacheBytes, cacheFiles := inspectInstallerCache()
	stashBytes, stashCount := inspectExpiredStashes(time.Now())
	envIssues := scanEnvConflictHealIssues(defaultDoctorEnvProvider())
	healthItems, healthCands, healthClients := scanMemoryHealthCandidates()
	var healthBytes int64
	for _, c := range healthCands {
		healthBytes += c.Size
	}
	workspaces := buildTidyWorkspacesStatus()

	summary.InstallerCacheBytes = cacheBytes
	summary.InstallerCacheFiles = cacheFiles
	summary.ExpiredStashBytes = stashBytes
	summary.ExpiredStashCount = stashCount
	summary.ClientHealthBytes = healthBytes
	summary.ClientHealthFiles = len(healthCands)
	summary.WorkspaceCount = len(workspaces)
	summary.ReclaimableBytes = cacheBytes + stashBytes + healthBytes
	summary.EnvConflictCount = len(envIssues)

	_, _, _, nodeOK := resolveUsableNodeBinary()
	rtRoot := managedRuntimeRoot()

	return map[string]any{
		"ok":               true,
		"workspace":        workspaces[0],
		"workspaces":       workspaces,
		"extraSessionDirs": configuredExtraSessionDirs(),
		"clientHealth": map[string]any{
			"items":      healthItems,
			"clients":    healthClients,
			"totalFiles": len(healthCands),
			"totalBytes": healthBytes,
		},
		"defaultKey": map[string]any{
			"configured": hasDefKey,
			"id":         defKey.ID,
			"label":      firstNonEmpty(defKey.Label, "默认密钥"),
			"mask":       ternaryStr(hasDefKey, maskKey(defKey.Key), ""),
		},
		"managedRuntime": map[string]any{
			"rootDir":       rtRoot,
			"nodeDir":       managedPortableNodeDir(),
			"npmGlobalDir":  managedNpmGlobalDir(),
			"nodeInstalled": nodeOK,
			"sizeBytes":     computeDirSizeBytes(rtRoot, 3),
		},
		"clients": clients,
		"summary": summary,
	}
}

// apiTidyScan GET /api/tidy/scan
func apiTidyScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 GET 请求"})
		return
	}
	writeBootstrapJSON(w, http.StatusOK, collectTidyScanPayload())
}

// apiTidyWorkspace POST /api/tidy/workspace
func apiTidyWorkspace(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		Action       string `json:"action"` // "" | "add" | "remove" | "setPrimary" | "open"
		Path         string `json:"path"`
		WorkspaceDir string `json:"workspaceDir"`
		ResetDefault bool   `json:"resetDefault"`
		InitSubdirs  *bool  `json:"initSubdirs"`
		OpenFolder   bool   `json:"openFolder"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}

	tidyMu.Lock()
	defer tidyMu.Unlock()

	act := strings.ToLower(strings.TrimSpace(req.Action))
	rawPath := firstNonEmpty(strings.TrimSpace(req.Path), strings.TrimSpace(req.WorkspaceDir))
	primary, isDef, extras := loadUnifiedWorkspacePrefs()
	persistedPrimary := ""
	if !isDef {
		persistedPrimary = primary
	}

	var openTarget string

	switch act {
	case "add":
		clean, err := validateCustomWorkspaceDirInput(rawPath)
		if err != nil {
			writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if !strings.EqualFold(filepath.Clean(primary), clean) {
			extras = append(extras, clean)
		}
		if err := saveUnifiedWorkspacePrefs(persistedPrimary, extras); err != nil {
			writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if req.InitSubdirs == nil || *req.InitSubdirs {
			if err := initUnifiedWorkspaceStructure(clean); err != nil {
				writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		openTarget = clean
	case "remove":
		target := filepath.Clean(rawPath)
		nextExtras := make([]string, 0, len(extras))
		for _, ex := range extras {
			if strings.EqualFold(filepath.Clean(ex), target) {
				continue
			}
			nextExtras = append(nextExtras, ex)
		}
		if err := saveUnifiedWorkspacePrefs(persistedPrimary, nextExtras); err != nil {
			writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
	case "setprimary":
		clean, err := validateCustomWorkspaceDirInput(rawPath)
		if err != nil {
			writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		nextExtras := make([]string, 0, len(extras)+1)
		if !strings.EqualFold(filepath.Clean(primary), clean) {
			nextExtras = append(nextExtras, primary)
		}
		for _, ex := range extras {
			if !strings.EqualFold(filepath.Clean(ex), clean) {
				nextExtras = append(nextExtras, ex)
			}
		}
		if err := saveUnifiedWorkspacePrefs(clean, nextExtras); err != nil {
			writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		openTarget = clean
	case "open":
		target := primary
		if rawPath != "" {
			clean, err := validateCustomWorkspaceDirInput(rawPath)
			if err != nil {
				writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			target = clean
		}
		if req.InitSubdirs == nil || *req.InitSubdirs {
			if err := initUnifiedWorkspaceStructure(target); err != nil {
				writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		if !isRunningUnderGoTest() {
			openFolderInFileManager(target)
		}
	default:
		if req.ResetDefault {
			if err := saveUnifiedWorkspacePrefs("", extras); err != nil {
				writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		} else if rawPath != "" {
			clean, err := validateCustomWorkspaceDirInput(rawPath)
			if err != nil {
				writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			if err := saveUnifiedWorkspacePrefs(clean, extras); err != nil {
				writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		wsDir, _ := resolveUnifiedWorkspaceDir()
		shouldInit := req.InitSubdirs == nil || *req.InitSubdirs
		if shouldInit || req.OpenFolder {
			if err := initUnifiedWorkspaceStructure(wsDir); err != nil {
				writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		openTarget = wsDir
	}

	if req.OpenFolder && act != "open" && openTarget != "" && !isRunningUnderGoTest() {
		openFolderInFileManager(openTarget)
	}

	workspaces := buildTidyWorkspacesStatus()
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"workspace":  workspaces[0],
		"workspaces": workspaces,
	})
}

// apiTidyApply POST /api/tidy/apply
// 安全无损整理：绝不触碰任何用户会话记录、源码或 .bak-ohlao 备份文件
func apiTidyApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		InitWorkspace         bool     `json:"initWorkspace"`
		UnifyKeys             bool     `json:"unifyKeys"`
		AlignByGroup          bool     `json:"alignByGroup"`
		TargetClients         []string `json:"targetClients,omitempty"`
		CleanInstallerCache   bool     `json:"cleanInstallerCache"`
		PruneExpiredStashes   bool     `json:"pruneExpiredStashes"`
		CleanClientHealth     bool     `json:"cleanClientHealth"`
		CleanHealthCategories []string `json:"cleanHealthCategories,omitempty"`
		CleanHealthClients    []string `json:"cleanHealthClients,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}

	tidyMu.Lock()
	defer tidyMu.Unlock()

	var actions []string
	var unifiedPlatforms []string
	var errs []string
	var reclaimedBytes int64

	if req.InitWorkspace {
		primary, _, extras := loadUnifiedWorkspacePrefs()
		allWS := append([]string{primary}, extras...)
		okWS := 0
		for _, wsDir := range allWS {
			if err := initUnifiedWorkspaceStructure(wsDir); err != nil {
				errs = append(errs, fmt.Sprintf("初始化工作目录 %s 失败: %s", wsDir, err.Error()))
			} else {
				okWS++
			}
		}
		if okWS > 0 {
			actions = append(actions, fmt.Sprintf("已整理并初始化 %d 个工作目录", okWS))
		}
	}

	targetSet := map[string]bool{}
	for _, cid := range req.TargetClients {
		if norm := normalizePlatformAlias(cid); norm != "" {
			targetSet[norm] = true
		}
	}

	if req.AlignByGroup {
		setMu.Lock()
		keysCopy := append([]keyEntry{}, cfg.Keys...)
		curID := cfg.CurrentID
		boundCopy := map[string]string{}
		for k, v := range cfg.PlatformKeys {
			boundCopy[k] = v
		}
		setMu.Unlock()

		pStates := collectPlatformsState()
		for _, p := range pStates {
			if len(targetSet) > 0 && !targetSet[p.ID] {
				continue
			}
			if !isBatchQuietSyncPlatform(p.ID) {
				continue
			}
			exe := p.ExecutablePath
			if exe == "" {
				exe = detectBootstrapAppExecutable(p.ID)
			}
			if !p.Installed && exe == "" {
				continue
			}
			recKey, hasRec := resolveRecommendedGroupKeyForPlatform(p.ID, keysCopy, boundCopy, curID)
			if !hasRec {
				continue
			}
			setMu.Lock()
			var prevBound string
			var hadPrev bool
			if cfg.PlatformKeys == nil {
				cfg.PlatformKeys = map[string]string{}
			}
			prevBound, hadPrev = cfg.PlatformKeys[p.ID]
			cfg.PlatformKeys[p.ID] = recKey.ID
			setMu.Unlock()

			if err := tidySyncSinglePlatformQuiet(p.ID); err != nil {
				setMu.Lock()
				if hadPrev {
					cfg.PlatformKeys[p.ID] = prevBound
				} else {
					delete(cfg.PlatformKeys, p.ID)
				}
				setMu.Unlock()
				errs = append(errs, fmt.Sprintf("%s: %s", p.Name, scrubBootstrapSecret(err.Error(), "")))
				continue
			}
			unifiedPlatforms = append(unifiedPlatforms, p.Name)
		}
		saveSettings()
		if len(unifiedPlatforms) > 0 {
			actions = append(actions, fmt.Sprintf("已按分组对齐 %d 个已安装客户端", len(unifiedPlatforms)))
		}
	} else if req.UnifyKeys {
		if strings.TrimSpace(currentKey()) == "" {
			errs = append(errs, "尚未设置默认密钥，无法执行统一对齐")
		} else {
			pStates := collectPlatformsState()
			for _, p := range pStates {
				if len(targetSet) > 0 && !targetSet[p.ID] {
					continue
				}
				// 批量静默整理跳过仅支持外部协议弹窗的客户端（cherry 及无 CLI 的 magpie）
				if !isBatchQuietSyncPlatform(p.ID) {
					continue
				}
				exe := p.ExecutablePath
				if exe == "" {
					exe = detectBootstrapAppExecutable(p.ID)
				}
				if !p.Installed && exe == "" {
					continue
				}

				setMu.Lock()
				var prevBound string
				var hadPrev bool
				if cfg.PlatformKeys != nil {
					prevBound, hadPrev = cfg.PlatformKeys[p.ID]
					delete(cfg.PlatformKeys, p.ID)
				}
				setMu.Unlock()

				if err := tidySyncSinglePlatformQuiet(p.ID); err != nil {
					if hadPrev {
						setMu.Lock()
						if cfg.PlatformKeys == nil {
							cfg.PlatformKeys = map[string]string{}
						}
						cfg.PlatformKeys[p.ID] = prevBound
						setMu.Unlock()
					}
					errs = append(errs, fmt.Sprintf("%s: %s", p.Name, scrubBootstrapSecret(err.Error(), "")))
					continue
				}
				unifiedPlatforms = append(unifiedPlatforms, p.Name)
			}
			saveSettings()
			if len(unifiedPlatforms) > 0 {
				actions = append(actions, fmt.Sprintf("已将 %d 个已安装客户端对齐至当前默认密钥", len(unifiedPlatforms)))
			}
		}
	}

	if req.CleanInstallerCache {
		removedBytes, removedFiles := cleanBootstrapDownloadCacheSafe()
		reclaimedBytes += removedBytes
		actions = append(actions, fmt.Sprintf("已清理安装包缓存 %d 项", removedFiles))
	}

	if req.PruneExpiredStashes {
		removedBytes, removedCount := pruneExpiredTempStashesSafe(time.Now())
		reclaimedBytes += removedBytes
		actions = append(actions, fmt.Sprintf("已清理过期临时暂存 %d 项", removedCount))
	}

	if req.CleanClientHealth {
		cats := req.CleanHealthCategories
		if len(cats) == 0 {
			cats = []string{"temp_files", "stale_backups", "large_logs"}
		}
		cleanedFiles, freedHealth := cleanMemoryHealthCandidatesSafe(cats, req.CleanHealthClients)
		reclaimedBytes += freedHealth
		actions = append(actions, fmt.Sprintf("已清理多端缓存与过期备份 %d 项", cleanedFiles))
	}

	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":               len(errs) == 0,
		"actions":          actions,
		"unifiedPlatforms": unifiedPlatforms,
		"reclaimedBytes":   reclaimedBytes,
		"errors":           errs,
		"scan":             collectTidyScanPayload(),
	})
}

func cleanBootstrapDownloadCacheSafe() (reclaimed int64, count int) {
	dlClean := filepath.Clean(bootstrapDownloadCacheDir())
	if st, err := os.Lstat(dlClean); err != nil || st.Mode()&os.ModeSymlink != 0 {
		return 0, 0
	}
	entries, err := os.ReadDir(dlClean)
	if err != nil {
		return 0, 0
	}
	jobRunning := hasRunningBootstrapJob()
	now := time.Now()
	for _, ent := range entries {
		if ent.IsDir() || ent.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := ent.Name()
		if jobRunning && strings.HasSuffix(strings.ToLower(name), ".part") {
			if info, ierr := ent.Info(); ierr == nil && now.Sub(info.ModTime()) < 30*time.Minute {
				continue
			}
		}
		full := filepath.Clean(filepath.Join(dlClean, name))
		if filepath.Dir(full) != dlClean {
			continue
		}
		var sz int64
		if info, ierr := ent.Info(); ierr == nil {
			sz = info.Size()
		}
		if err := os.Remove(full); err == nil {
			reclaimed += sz
			count++
		}
	}
	return reclaimed, count
}

func pruneExpiredTempStashesSafe(now time.Time) (reclaimed int64, count int) {
	profileImportMu.Lock()
	beforeBytes, beforeCount := inspectExpiredStashes(now)
	_ = loadAndPruneProfileUndoRecordsLocked(now)
	profileImportMu.Unlock()

	reclaimed += beforeBytes
	count += beforeCount

	if bootstrapNodeMu.TryLock() {
		rtClean := filepath.Clean(managedRuntimeRoot())
		if entries, err := os.ReadDir(rtClean); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 || !strings.HasPrefix(ent.Name(), "node.staging-") {
					continue
				}
				info, ierr := ent.Info()
				if ierr != nil || now.Sub(info.ModTime()) <= time.Hour {
					continue
				}
				full := filepath.Clean(filepath.Join(rtClean, ent.Name()))
				if filepath.Dir(full) == rtClean {
					_ = os.RemoveAll(full)
				}
			}
		}
		bootstrapNodeMu.Unlock()
	}
	return reclaimed, count
}

// SortedBootstrapAppIDs 返回按字母序排列的全部白名单客户端 ID
func SortedBootstrapAppIDs() []string {
	ids := make([]string, 0, len(bootstrapCatalogTemplate))
	for _, it := range bootstrapCatalogTemplate {
		ids = append(ids, it.AppID)
	}
	sort.Strings(ids)
	return ids
}
