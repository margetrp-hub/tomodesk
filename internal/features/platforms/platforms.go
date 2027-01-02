package platforms

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ohlao/tomodesk/internal/core/clientpaths"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/features/clients"

	"github.com/ohlao/tomodesk/internal/core/security"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
	"github.com/ohlao/tomodesk/internal/core/textutil"
	"github.com/ohlao/tomodesk/internal/platform/sysutil"
)

var (
	OpenURIFunc = func(uri string) error { return host.OpenURI(uri) }
)

type PlatformMeta struct {
	ID              string
	Name            string
	Group           string // "chat" | "desktop" | "cli"
	CategoryLabel   string // "桌面对话" | "图形编程" | "终端工具"
	RequiredGroup   string // sub2api 分组："antigravity" | "anthropic" | "openai" | "gemini" | "multi"
	BeginnerBadge   string
	PlainIntro      string
	ShortDesc       string
	OfficialURL     string
	DesktopURL      string
	SupportsProto   bool
	DefaultProto    string
	InstallHint     string
	CanAutoInstall  bool
	CanDirectLaunch bool
}

func NormalizeSub2APIGroupPlatform(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "antigravity", "ag":
		return "antigravity"
	case "anthropic", "claude":
		return "anthropic"
	case "openai", "codex", "gpt":
		return "openai"
	case "gemini", "google":
		return "gemini"
	case "multi", "all":
		return "multi"
	default:
		return s
	}
}

func requiredGroupLabel(group string) string {
	switch NormalizeSub2APIGroupPlatform(group) {
	case "antigravity":
		return "Antigravity 分组"
	case "anthropic":
		return "Anthropic 分组"
	case "openai":
		return "OpenAI 分组"
	case "gemini":
		return "Gemini 分组"
	case "multi":
		return "多协议 · 按需选分组"
	default:
		if g := strings.TrimSpace(group); g != "" {
			return g + " 分组"
		}
		return "未指定分组"
	}
}

func RequiredGroupForPlatform(meta PlatformMeta) (group, label string) {
	if g := NormalizeSub2APIGroupPlatform(meta.RequiredGroup); g != "" {
		return g, requiredGroupLabel(g)
	}
	switch meta.ID {
	case "antigravity":
		return "antigravity", requiredGroupLabel("antigravity")
	case "claude":
		return "anthropic", requiredGroupLabel("anthropic")
	case "gemini":
		return "gemini", requiredGroupLabel("gemini")
	case "opencode", "roo-code", "droid", "pi":
		return "multi", requiredGroupLabel("multi")
	default:
		return "openai", requiredGroupLabel("openai")
	}
}

var PlatformRegistry = []PlatformMeta{
	{
		ID:              "nisoo",
		Name:            "Nisoo",
		Group:           "chat",
		CategoryLabel:   "桌面对话",
		BeginnerBadge:   "桌面端 · 角色对话",
		PlainIntro:      "支持角色对话、日常问答、待办记录与桌面悬浮窗形态",
		ShortDesc:       "桌面对话与待办客户端",
		OfficialURL:     "https://github.com/margetrp-hub/nisoo/releases/latest",
		DesktopURL:      "https://github.com/margetrp-hub/nisoo/releases/latest",
		InstallHint:     "可在软件安装页直接下载安装，或前往 GitHub Releases 下载",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "cherry",
		Name:            "Cherry Studio",
		Group:           "chat",
		CategoryLabel:   "桌面对话",
		BeginnerBadge:   "桌面端 · 知识库与多模型",
		PlainIntro:      "支持多模型对话、文档与图片上传以及本地知识库管理",
		ShortDesc:       "多模型对话与知识库桌面客户端",
		OfficialURL:     "https://www.cherry-ai.com/download",
		DesktopURL:      "https://www.cherry-ai.com/download",
		InstallHint:     "可在软件安装页直接安装，或访问 https://www.cherry-ai.com/download",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "chatbox",
		Name:            "Chatbox",
		Group:           "chat",
		CategoryLabel:   "桌面对话",
		BeginnerBadge:   "桌面端 · 跨平台对话",
		PlainIntro:      "跨平台桌面对话客户端，适合日常问答、文本整理与翻译",
		ShortDesc:       "跨平台 AI 对话桌面客户端",
		OfficialURL:     "https://chatboxai.app/zh#download",
		DesktopURL:      "https://chatboxai.app/zh#download",
		InstallHint:     "可在软件安装页直接安装，或访问 https://chatboxai.app/zh#download",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "antigravity",
		Name:            "Antigravity",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "代码编辑器 · 图形界面",
		PlainIntro:      "集成 AI 辅助的桌面代码编辑器，支持项目浏览、代码编写与运行调试",
		ShortDesc:       "AI 代码编辑器 · 网关垫片",
		OfficialURL:     "https://antigravity.google/download/",
		DesktopURL:      "https://antigravity.google/download/",
		InstallHint:     "前往官网 https://antigravity.google/download/ 下载安装",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "codex",
		Name:            "Codex",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "官方桌面端 · 兼容 CLI",
		PlainIntro:      "OpenAI 官方桌面编程端（与 CLI 共用 ~/.codex/config.toml），支持本地代码库可视化任务执行与终端协作",
		ShortDesc:       "OpenAI 官方桌面编程端（与 CLI 共用配置）",
		OfficialURL:     "https://openai.com/codex/",
		DesktopURL:      "https://openai.com/codex/",
		InstallHint:     "可在软件安装页安装 Codex 桌面版或命令行版，详情见官网 https://openai.com/codex/",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "opencode",
		Name:            "OpenCode",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "桌面版与终端版",
		PlainIntro:      "开源编程工具，同时提供图形桌面客户端与终端命令行版本",
		ShortDesc:       "开源桌面与终端编程工具",
		OfficialURL:     "https://opencode.ai/download",
		DesktopURL:      "https://opencode.ai/download",
		SupportsProto:   true,
		DefaultProto:    "all",
		InstallHint:     "前往官网 https://opencode.ai/download 下载桌面版，或在软件安装页安装",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "zed",
		Name:            "Zed",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "代码编辑器 · 图形界面",
		PlainIntro:      "基于 Rust 构建的图形代码编辑器，支持多模型对话面板与内联编辑",
		ShortDesc:       "Zed 图形代码编辑器",
		OfficialURL:     "https://zed.dev/download",
		DesktopURL:      "https://zed.dev/download",
		InstallHint:     "可在软件安装页直接安装，或前往 https://zed.dev/download 下载",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "roo-code",
		Name:            "Roo Code / Cline",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		BeginnerBadge:   "编辑器扩展 · 多协议",
		PlainIntro:      "适用于 VS Code 与 Cursor 的编程扩展，可导入 OpenAI 与 Anthropic 双协议配置",
		ShortDesc:       "VS Code 与 Cursor 编程扩展",
		OfficialURL:     "https://github.com/RooCodeInc/Roo-Code",
		DesktopURL:      "https://cursor.com/downloads",
		SupportsProto:   true,
		DefaultProto:    "all",
		InstallHint:     "可在软件安装页安装扩展，或在 VS Code / Cursor 扩展市场搜索 Roo Code",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "claude",
		Name:            "Claude Code",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "命令行 · 另有官方桌面版",
		PlainIntro:      "Anthropic 官方命令行编程工具，可在本地项目目录中读写代码与执行测试",
		ShortDesc:       "Anthropic 官方编程命令行工具",
		OfficialURL:     "https://claude.com/product/claude-code",
		DesktopURL:      "https://claude.ai/download",
		InstallHint:     "可在软件安装页直接安装，官方桌面版见 https://claude.ai/download",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "gemini",
		Name:            "Gemini CLI",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "命令行 · 开源工具",
		PlainIntro:      "Google 开源命令行工具，支持在终端内读取本地文档与代码目录进行问答",
		ShortDesc:       "Google Gemini 命令行工具",
		OfficialURL:     "https://github.com/google-gemini/gemini-cli",
		InstallHint:     "可在软件安装页直接安装，项目主页见 https://github.com/google-gemini/gemini-cli",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "openclaw",
		Name:            "OpenClaw",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "命令行 · 本地代理",
		PlainIntro:      "开源多通道 AI 代理工具，支持合并写入自定义模型供应商列表",
		ShortDesc:       "OpenClaw 命令行代理工具",
		OfficialURL:     "https://github.com/openclaw/openclaw",
		InstallHint:     "可在软件安装页直接安装，项目主页见 https://github.com/openclaw/openclaw",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "droid",
		Name:            "Factory Droid",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "命令行 · 多协议",
		PlainIntro:      "Factory 终端编程代理工具，支持接入 Anthropic 与 OpenAI 兼容自定义模型",
		ShortDesc:       "Factory Droid 终端编程工具",
		OfficialURL:     "https://factory.ai",
		SupportsProto:   true,
		DefaultProto:    "all",
		InstallHint:     "可在软件安装页直接安装，详情见官网 https://factory.ai",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "qwen",
		Name:            "Qwen Code",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "命令行 · 开源工具",
		PlainIntro:      "开源终端代码问答与编辑工具，兼容 OpenAI 协议接口与环境变量配置",
		ShortDesc:       "Qwen Code 命令行编程工具",
		OfficialURL:     "https://github.com/QwenLM/qwen-code",
		InstallHint:     "可在软件安装页直接安装，项目主页见 https://github.com/QwenLM/qwen-code",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "codebuddy",
		Name:            "CodeBuddy CLI",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "命令行 · 代码助手",
		PlainIntro:      "终端命令行代码辅助工具，支持在 models.json 中合并自定义模型供应商",
		ShortDesc:       "CodeBuddy 命令行编程工具",
		OfficialURL:     "https://www.codebuddy.ai",
		InstallHint:     "可在软件安装页直接安装，详情见官网 https://www.codebuddy.ai",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "kimi",
		Name:            "Kimi Code",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "命令行 · 代码工具",
		PlainIntro:      "Kimi 终端命令行编程工具，通过 config.toml 管理模型供应商与默认模型",
		ShortDesc:       "Kimi Code 命令行编程工具",
		OfficialURL:     "https://www.kimi.com/code",
		InstallHint:     "可在软件安装页安装，或访问 https://www.kimi.com/code 查看安装说明",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "aider",
		Name:            "Aider",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "命令行 · Git 协作",
		PlainIntro:      "基于终端与 Git 工作流的结对编程工具，支持同时配置主模型与辅助模型",
		ShortDesc:       "Aider 终端结对编程工具",
		OfficialURL:     "https://aider.chat/",
		InstallHint:     "可在软件安装页安装，或访问 https://aider.chat/ 查看文档",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "dsh",
		Name:            "DSH NEXT",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "命令行 · DeepSeek Harness",
		PlainIntro:      "DeepSeek Harness 桌面端与终端工具，支持在 cordis.patch.yml 中合并自定义模型供应商",
		ShortDesc:       "DSH NEXT 编程工具（DeepSeek Harness）",
		OfficialURL:     "https://github.com/anywhere-labs/dsh-desktop",
		DesktopURL:      "https://github.com/anywhere-labs/dsh-desktop/releases/latest",
		SupportsProto:   true,
		DefaultProto:    "openai",
		InstallHint:     "可在软件安装页直接安装命令行版本，桌面版见 https://github.com/anywhere-labs/dsh-desktop/releases/latest",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "grok-build",
		Name:            "Grok Build",
		Group:           "desktop",
		CategoryLabel:   "图形编程",
		RequiredGroup:   "openai",
		BeginnerBadge:   "桌面 IDE · xAI",
		PlainIntro:      "xAI Grok Build 桌面编程 IDE，支持在 ~/.grok/build-desktop/byok.json 中配置自定义 OpenAI 兼容网关",
		ShortDesc:       "xAI Grok Build 桌面编程工具",
		OfficialURL:     "https://x.ai/",
		DesktopURL:      "https://x.ai/",
		SupportsProto:   true,
		DefaultProto:    "openai",
		InstallHint:     "前往 xAI 官网安装 Grok Build 桌面端后将自动检测 ~/.grok/build-desktop/byok.json",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "magpie",
		Name:            "Magpie",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "本地路由工具",
		PlainIntro:      "本地模型路由与供应商管理工具，可集中配置接口供其他客户端调用",
		ShortDesc:       "本地多供应商路由工具",
		OfficialURL:     "https://usemagpie.ai",
		DesktopURL:      "https://usemagpie.ai",
		InstallHint:     "前往官网 https://usemagpie.ai 下载安装",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
	{
		ID:              "pi",
		Name:            "Pi",
		Group:           "cli",
		CategoryLabel:   "终端工具",
		BeginnerBadge:   "命令行 · 多协议",
		PlainIntro:      "命令行编程代理工具，支持按协议配置多个模型供应商",
		ShortDesc:       "Pi 命令行编程工具",
		OfficialURL:     "https://github.com/badlogic/pi-mono",
		SupportsProto:   true,
		DefaultProto:    "all",
		InstallHint:     "可在软件安装页直接安装命令行版本",
		CanAutoInstall:  true,
		CanDirectLaunch: true,
	},
}

// ClientCount 返回受支持客户端总数，文案与守卫测试以注册表为唯一口径。
func ClientCount() int { return len(PlatformRegistry) }

type PlatformState struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Group              string            `json:"group"`
	CategoryLabel      string            `json:"categoryLabel"`
	RequiredGroup      string            `json:"requiredGroup"`
	RequiredGroupLabel string            `json:"requiredGroupLabel"`
	BeginnerBadge      string            `json:"beginnerBadge,omitempty"`
	PlainIntro         string            `json:"plainIntro"`
	ShortDesc          string            `json:"shortDesc"`
	OfficialURL        string            `json:"officialUrl"`
	DesktopURL         string            `json:"desktopUrl,omitempty"`
	Installed          bool              `json:"installed"`
	Configured         bool              `json:"configured"`
	HasBackup          bool              `json:"hasBackup"`
	Mode               string            `json:"mode"`
	KeyID              string            `json:"keyId"`
	EffectiveKeyID     string            `json:"effectiveKeyId"`
	EffectiveKeyMask   string            `json:"effectiveKeyMask"`
	Protocol           string            `json:"protocol"`
	SupportsProto      bool              `json:"supportsProto"`
	DefaultModel       string            `json:"defaultModel"`
	ClaudeSlots        map[string]string `json:"claudeSlots,omitempty"`
	ConfigPath         string            `json:"configPath"`
	ExecutablePath     string            `json:"executablePath,omitempty"`
	InstallHint        string            `json:"installHint"`
	Detail             string            `json:"detail"`
	HasCLI             bool              `json:"hasCli"`
	CanAutoInstall     bool              `json:"canAutoInstall"`
	CanDirectLaunch    bool              `json:"canDirectLaunch"`
}

func FindPlatformMeta(id string) (PlatformMeta, bool) {
	id = NormalizePlatformAlias(id)
	for _, m := range PlatformRegistry {
		if m.ID == id {
			return m, true
		}
	}
	return PlatformMeta{}, false
}

func FindKeyByID(id string) (coresettings.KeyEntry, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return coresettings.KeyEntry{}, false
	}
	s := host.SettingsSnapshot()
	for _, k := range s.Keys {
		if k.ID == id {
			return k, true
		}
	}
	return coresettings.KeyEntry{}, false
}

func ResolvePlatformKeyEntry(platformID string) (coresettings.KeyEntry, bool) {
	platformID = strings.ToLower(strings.TrimSpace(platformID))
	s := host.SettingsSnapshot()
	boundID := ""
	if s.PlatformKeys != nil {
		boundID = strings.TrimSpace(s.PlatformKeys[platformID])
	}
	curID := strings.TrimSpace(s.CurrentID)
	keysCopy := s.Keys
	legacyKey := strings.TrimSpace(s.Key)

	if boundID != "" {
		for _, k := range keysCopy {
			if k.ID == boundID {
				return k, true
			}
		}
	}
	if curID != "" {
		for _, k := range keysCopy {
			if k.ID == curID {
				return k, true
			}
		}
	}
	if len(keysCopy) > 0 {
		return keysCopy[0], true
	}
	if legacyKey != "" {
		return coresettings.KeyEntry{ID: "legacy", Key: legacyKey}, true
	}
	return coresettings.KeyEntry{}, false
}

func EffectiveKeyForPlatform(platformID string) string {
	if k, ok := ResolvePlatformKeyEntry(platformID); ok {
		return k.Key
	}
	return ""
}

func PlatformMode(platformID string) string {
	platformID = strings.ToLower(strings.TrimSpace(platformID))
	if platformID == "antigravity" {
		return host.ActiveMode()
	}
	s := host.SettingsSnapshot()
	m := ""
	if s.PlatformModes != nil {
		m = strings.TrimSpace(s.PlatformModes[platformID])
	}
	if strings.EqualFold(m, "official") {
		return "official"
	}
	return "gateway"
}

func SetPlatformMode(platformID, mode string) {
	platformID = strings.ToLower(strings.TrimSpace(platformID))
	next := "gateway"
	if strings.EqualFold(strings.TrimSpace(mode), "official") {
		next = "official"
	}
	host.UpdateSettings(func(c *coresettings.Settings) {
		if platformID == "antigravity" {
			c.Mode = next
		}
		if c.PlatformModes == nil {
			c.PlatformModes = map[string]string{}
		}
		c.PlatformModes[platformID] = next
	})
	host.SaveSettings()
}

func NormalizePlatformProto(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "openai", "chat":
		return "openai"
	case "responses":
		return "responses"
	case "anthropic":
		return "anthropic"
	case "gemini":
		return "gemini"
	case "all":
		return "all"
	default:
		return "all"
	}
}

func PlatformProto(platformID string) string {
	platformID = strings.ToLower(strings.TrimSpace(platformID))
	meta, ok := FindPlatformMeta(platformID)
	if !ok {
		return "openai"
	}
	if !meta.SupportsProto {
		if platformID == "claude" {
			return "anthropic"
		}
		if platformID == "gemini" {
			return "gemini"
		}
		return "openai"
	}
	s := host.SettingsSnapshot()
	p := ""
	if s.PlatformProtos != nil {
		p = strings.TrimSpace(s.PlatformProtos[platformID])
	}
	if p == "" {
		if meta.DefaultProto != "" {
			return meta.DefaultProto
		}
		return "all"
	}
	return NormalizePlatformProto(p)
}

func PlatformDefaultModel(platformID string) string {
	platformID = strings.ToLower(strings.TrimSpace(platformID))
	s := host.SettingsSnapshot()
	if s.PlatformModels == nil {
		return ""
	}
	return strings.TrimSpace(s.PlatformModels[platformID])
}

func ClaudeSlotsSnapshot() map[string]string {
	s := host.SettingsSnapshot()
	out := map[string]string{}
	for _, k := range []string{"opus", "sonnet", "haiku", "smallFast"} {
		if s.ClaudeSlots != nil {
			if v := strings.TrimSpace(s.ClaudeSlots[k]); v != "" {
				out[k] = v
			}
		}
	}
	return out
}

var (
	OhlaoOpenCodeKeys = []string{"ohlao", "ohlao-anthropic", "ohlao-openai", "ohlao-gemini", "ohlao-compat"}
	OhlaoPiKeys       = []string{"ohlao", "ohlao-claude", "ohlao-openai", "ohlao-gemini", "ohlao-chat"}
	openAIModelPrefix = regexp.MustCompile(`^(gpt|chatgpt|codex|o[134]($|[-._]))`)
)

type modelFamilies struct {
	Claude []string
	OpenAI []string
	Gemini []string
	Other  []string
}

func classifyModelsByFamily(models []string) modelFamilies {
	var f modelFamilies
	for _, m := range models {
		id := strings.TrimSpace(m)
		if id == "" {
			continue
		}
		low := strings.ToLower(id)
		// 去掉可能存在的 provider/ 前缀来判断家族
		if idx := strings.LastIndex(low, "/"); idx >= 0 {
			low = low[idx+1:]
		}
		switch {
		case strings.Contains(low, "claude"):
			f.Claude = append(f.Claude, id)
		case strings.Contains(low, "gemini"):
			f.Gemini = append(f.Gemini, id)
		case openAIModelPrefix.MatchString(low) || strings.Contains(low, "codex"):
			f.OpenAI = append(f.OpenAI, id)
		default:
			f.Other = append(f.Other, id)
		}
	}
	return f
}

// ---------- 路径解析（委托 internal/core/clientpaths） ----------

func claudeSettingsPath() string  { return clientpaths.ClaudeSettingsPath() }
func codexHomeDir() string        { return clientpaths.CodexHomeDir() }
func geminiDir() string           { return clientpaths.GeminiDir() }
func opencodeConfigPath() string  { return clientpaths.OpenCodeConfigPath() }
func dshHomeDir() string          { return clientpaths.DSHHomeDir() }
func magpieProvidersPath() string { return clientpaths.MagpieProvidersPath() }
func piAgentDir() string          { return clientpaths.PiAgentDir() }

func PlatformConfigPrimaryPath(id string) string {
	switch id {
	case "nisoo":
		return nisooProviderConfigPath()
	case "cherry":
		return CherryMarkerPath()
	case "chatbox":
		return chatboxConfigPath()
	case "antigravity":
		if d := host.ResolveAGDir(); d != "" {
			bin, _, _ := host.AntigravityLSPaths(d)
			return filepath.Join(bin, "ag-gateway.txt")
		}
		return ""
	case "claude":
		return claudeSettingsPath()
	case "codex":
		return filepath.Join(codexHomeDir(), "config.toml")
	case "gemini":
		return filepath.Join(geminiDir(), ".env")
	case "opencode":
		return opencodeConfigPath()
	case "magpie":
		return magpieProvidersPath()
	case "pi":
		return filepath.Join(piAgentDir(), "models.json")
	case "zed":
		return zedSettingsPath()
	case "roo-code":
		return rooCodeProfilePath()
	case "openclaw":
		return openclawConfigPath()
	case "droid":
		return droidSettingsPath()
	case "qwen":
		return qwenSettingsPath()
	case "codebuddy":
		return codebuddyModelsPath()
	case "kimi":
		return kimiConfigPath()
	case "aider":
		return aiderConfigPath()
	case "dsh":
		return dshPatchPath()
	case "grok-build":
		return grokBuildByokPath()
	default:
		return ""
	}
}

func hasCommandAny(names ...string) bool {
	for _, n := range names {
		if _, err := exec.LookPath(n); err == nil {
			return true
		}
	}
	return false
}

func FindMagpieCLI() string {
	if custom := strings.TrimSpace(os.Getenv("AG_MAGPIE_BIN")); custom != "" {
		if fsutil.Exists(custom) {
			return custom
		}
	}
	for _, n := range []string{"magpie.com", "magpie.exe", "magpie"} {
		if p, err := exec.LookPath(n); err == nil && p != "" {
			return p
		}
	}
	if host != nil && host.ExtraMagpieCandidates != nil {
		for _, c := range host.ExtraMagpieCandidates() {
			if fsutil.Exists(c) {
				return c
			}
		}
	}
	return ""
}

func DetectPlatformInstalled(id string) bool {
	switch id {
	case "nisoo":
		return DetectNisooInstalled()
	case "cherry":
		return DetectCherryInstalled()
	case "chatbox":
		return detectChatboxInstalled()
	case "antigravity":
		return host.ResolveAGDir() != ""
	case "claude":
		return DetectPlatformExecutable("claude") != ""
	case "codex":
		return DetectPlatformExecutable("codex") != ""
	case "gemini":
		return DetectPlatformExecutable("gemini") != ""
	case "opencode":
		return DetectPlatformExecutable("opencode") != ""
	case "magpie":
		return DetectPlatformExecutable("magpie") != "" || fsutil.Exists("/Applications/Magpie.app")
	case "pi":
		return DetectPlatformExecutable("pi") != ""
	case "zed":
		return detectZedInstalled()
	case "roo-code":
		return detectRooCodeInstalled()
	case "openclaw":
		return detectOpenClawInstalled()
	case "droid":
		return detectDroidInstalled()
	case "qwen":
		return detectQwenInstalled()
	case "codebuddy":
		return detectCodeBuddyInstalled()
	case "kimi":
		return detectKimiInstalled()
	case "aider":
		return detectAiderInstalled()
	case "dsh":
		return detectDSHInstalled()
	case "grok-build":
		return detectGrokBuildInstalled()
	default:
		return false
	}
}

func DetectPlatformConfigured(id string) (configured bool, hasBak bool, detail string) {
	switch id {
	case "nisoo":
		return detectNisooConfigured()
	case "cherry":
		return detectCherryConfigured()
	case "chatbox":
		return detectChatboxConfigured()
	case "antigravity":
		dir := host.ResolveAGDir()
		if dir == "" {
			return false, false, "未检测到 Antigravity 客户端"
		}
		bin, _, orig := host.AntigravityLSPaths(dir)
		gwFile := filepath.Join(bin, "ag-gateway.txt")
		hasBak = fsutil.Exists(orig)
		if fsutil.Exists(gwFile) && hasBak {
			return true, true, "垫片与加密网关已就绪"
		}
		if host.ActiveMode() == "official" {
			return false, hasBak, "官方 Google 账号模式"
		}
		return false, hasBak, "未写入 OHLAO 通道配置"

	case "claude":
		p := claudeSettingsPath()
		hasBak = hasBackup(p)
		if m, err := readJSONMap(p); err == nil {
			if envMap, ok := m["env"].(map[string]any); ok {
				u, _ := envMap["ANTHROPIC_BASE_URL"].(string)
				tok, _ := envMap["ANTHROPIC_AUTH_TOKEN"].(string)
				apiKey, _ := envMap["ANTHROPIC_API_KEY"].(string)
				cred := strings.TrimSpace(tok)
				if cred == "" {
					cred = strings.TrimSpace(apiKey)
				}
				if strings.TrimSpace(u) != "" && cred != "" {
					if IsOHLAOURL(u) {
						return true, hasBak, "已写入 " + cleanHostForDetail(u)
					}
					return true, hasBak, "本地配置 · " + cleanHostForDetail(u)
				}
				if cred != "" {
					return true, hasBak, "已配置本地 API Key"
				}
			}
			if model, _ := m["model"].(string); strings.TrimSpace(model) != "" {
				return true, hasBak, "本地配置 · " + strings.TrimSpace(model)
			}
		}
		return false, hasBak, "未配置"

	case "codex":
		tomlPath := filepath.Join(codexHomeDir(), "config.toml")
		authPath := filepath.Join(codexHomeDir(), "auth.json")
		hasBak = hasBackup(tomlPath) || hasBackup(authPath)
		raw := fsutil.ReadFileString(tomlPath)
		if strings.Contains(raw, "[model_providers.ohlao]") && HasTopLevelModelProvider(raw, "ohlao") {
			return true, hasBak, "已配置 model_provider=ohlao"
		}
		cx := ParseCodexLocalConfig(raw)
		authHasKey, authOfficial := inspectCodexAuthJSON(authPath)
		if cx.Provider != "" && cx.BaseURL != "" {
			parts := []string{cx.Provider, cleanHostForDetail(cx.BaseURL)}
			if cx.Model != "" {
				parts = append(parts, cx.Model)
			}
			return true, hasBak, strings.Join(parts, " · ")
		}
		if authOfficial {
			detail := "已登录官方 ChatGPT"
			if cx.Model != "" {
				detail += " · " + cx.Model
			}
			return true, hasBak, detail
		}
		if authHasKey {
			detail := "本地 API Key"
			if cx.Provider != "" {
				detail = cx.Provider
			}
			if cx.Model != "" {
				detail += " · " + cx.Model
			}
			return true, hasBak, detail
		}
		return false, hasBak, "未配置"

	case "gemini":
		envPath := filepath.Join(geminiDir(), ".env")
		setPath := filepath.Join(geminiDir(), "settings.json")
		hasBak = hasBackup(envPath) || hasBackup(setPath)
		envMap := ParseEnvLines(fsutil.ReadFileString(envPath))
		if u := strings.TrimSpace(envMap["GOOGLE_GEMINI_BASE_URL"]); u != "" && strings.TrimSpace(envMap["GEMINI_API_KEY"]) != "" {
			if IsOHLAOURL(u) {
				return true, hasBak, "已写入 " + cleanHostForDetail(u)
			}
			return true, hasBak, "本地配置 · " + cleanHostForDetail(u)
		}
		if strings.TrimSpace(envMap["GEMINI_API_KEY"]) != "" {
			return true, hasBak, "已配置本地 GEMINI_API_KEY"
		}
		if fsutil.Exists(filepath.Join(geminiDir(), "oauth_creds.json")) {
			return true, hasBak, "已登录官方 Google OAuth"
		}
		return false, hasBak, "未配置"

	case "opencode":
		p := opencodeConfigPath()
		hasBak = hasBackup(p)
		if m, err := readJSONMap(p); err == nil {
			if provs, ok := m["provider"].(map[string]any); ok {
				cnt := 0
				for _, k := range OhlaoOpenCodeKeys {
					if _, exists := provs[k]; exists {
						cnt++
					}
				}
				if cnt > 0 {
					if cnt > 1 {
						return true, hasBak, fmt.Sprintf("已分流接入 %d 组协议", cnt)
					}
					return true, hasBak, "已写入 OHLAO 配置"
				}
				if len(provs) > 0 {
					names := make([]string, 0, len(provs))
					for k := range provs {
						names = append(names, k)
					}
					sort.Strings(names)
					return true, hasBak, fmt.Sprintf("本地配置 · %s", strings.Join(names[:minInt(2, len(names))], ", "))
				}
			}
		}
		return false, hasBak, "未配置"

	case "magpie":
		p := magpieProvidersPath()
		hasBak = hasBackup(p)
		if m, err := readJSONMap(p); err == nil {
			if arr, ok := m["providers"].([]any); ok {
				for _, item := range arr {
					if pm, ok2 := item.(map[string]any); ok2 && pm["id"] == "ohlao" {
						return true, hasBak, "已导入 OHLAO 供应商"
					}
				}
			} else if provMap, ok := m["providers"].(map[string]any); ok {
				if _, ok2 := provMap["ohlao"]; ok2 {
					return true, hasBak, "已导入 OHLAO 供应商"
				}
			}
		}
		return false, hasBak, "通过 magpie://import 一键加入"

	case "pi":
		mPath := filepath.Join(piAgentDir(), "models.json")
		sPath := filepath.Join(piAgentDir(), "settings.json")
		hasBak = hasBackup(mPath) || hasBackup(sPath)
		if m, err := readJSONMap(mPath); err == nil {
			if provs, ok := m["providers"].(map[string]any); ok {
				cnt := 0
				for _, k := range OhlaoPiKeys {
					if _, exists := provs[k]; exists {
						cnt++
					}
				}
				if cnt > 0 {
					if cnt > 1 {
						return true, hasBak, fmt.Sprintf("已分流写入 %d 组协议", cnt)
					}
					return true, hasBak, "已写入 providers.ohlao"
				}
			}
		}
		return false, hasBak, "未接入 OHLAO"

	case "zed":
		return detectZedConfigured()
	case "roo-code":
		return detectRooCodeConfigured()
	case "openclaw":
		return detectOpenClawConfigured()
	case "droid":
		return detectDroidConfigured()
	case "qwen":
		return detectQwenConfigured()
	case "codebuddy":
		return detectCodeBuddyConfigured()
	case "kimi":
		return detectKimiConfigured()
	case "aider":
		return detectAiderConfigured()
	case "dsh":
		return detectDSHConfigured()
	case "grok-build":
		return detectGrokBuildConfigured()
	}
	return false, false, ""
}

func IsOHLAOURL(u string) bool {
	lu := strings.ToLower(strings.TrimSpace(u))
	if lu == "" {
		return false
	}
	if host.SettingsSnapshot != nil {
		s := host.SettingsSnapshot()
		eps := append([]string{s.Endpoint}, s.Endpoints...)
		eps = append(eps, s.CustomSites...)
		for _, k := range s.Keys {
			if strings.TrimSpace(k.BaseURL) != "" {
				eps = append(eps, k.BaseURL)
			}
		}
		if host.DefaultEndpoint != nil {
			eps = append(eps, host.DefaultEndpoint())
		}
		for _, ep := range eps {
			ne := strings.ToLower(textutil.NormalizeGatewayURL(ep))
			if ne != "" && strings.HasPrefix(lu, ne) {
				return true
			}
		}
	}
	return strings.Contains(lu, "ohlao") || strings.HasPrefix(lu, "http://127.0.0.1:") || strings.HasPrefix(lu, "http://localhost:")
}

// CodexLocalConfig captures active non-secret settings scanned from config.toml.
type CodexLocalConfig struct {
	Provider        string
	Model           string
	ReasoningEffort string
	BaseURL         string
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func unquoteTOMLValue(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, " #"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// ParseCodexLocalConfig scans top-level provider/model/effort and matching [model_providers.<name>] base_url.
func ParseCodexLocalConfig(raw string) CodexLocalConfig {
	var out CodexLocalConfig
	providerURLs := map[string]string{}
	curSection := ""
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if strings.HasPrefix(trim, "[") && strings.HasSuffix(trim, "]") {
			curSection = strings.TrimSpace(trim[1 : len(trim)-1])
			continue
		}
		eq := strings.IndexByte(trim, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(trim[:eq])
		val := unquoteTOMLValue(trim[eq+1:])
		if curSection == "" {
			switch key {
			case "model_provider":
				out.Provider = val
			case "model":
				out.Model = val
			case "model_reasoning_effort":
				out.ReasoningEffort = val
			}
		} else if strings.HasPrefix(curSection, "model_providers.") && key == "base_url" {
			provName := strings.Trim(strings.TrimPrefix(curSection, "model_providers."), `"' `)
			if provName != "" && val != "" {
				providerURLs[provName] = val
			}
		}
	}
	if out.Provider != "" {
		out.BaseURL = providerURLs[out.Provider]
	}
	return out
}

func inspectCodexAuthJSON(authPath string) (hasAPIKey bool, isOfficial bool) {
	m, err := readJSONMap(authPath)
	if err != nil || m == nil {
		return false, false
	}
	if k, _ := m["OPENAI_API_KEY"].(string); strings.TrimSpace(k) != "" {
		hasAPIKey = true
	}
	if mode, _ := m["auth_mode"].(string); strings.EqualFold(strings.TrimSpace(mode), "chatgpt") {
		if toks, ok := m["tokens"].(map[string]any); ok && len(toks) > 0 {
			isOfficial = true
		}
	}
	return hasAPIKey, isOfficial
}

func detectLocalDiskDefaultModel(id string) string {
	switch id {
	case "codex":
		raw := fsutil.ReadFileString(filepath.Join(codexHomeDir(), "config.toml"))
		return ParseCodexLocalConfig(raw).Model
	case "claude":
		if m, err := readJSONMap(claudeSettingsPath()); err == nil {
			if model, _ := m["model"].(string); strings.TrimSpace(model) != "" {
				return strings.TrimSpace(model)
			}
		}
	}
	return ""
}

func cleanHostForDetail(u string) string {
	u = strings.TrimSpace(u)
	u = strings.TrimPrefix(u, "https://")
	u = strings.TrimPrefix(u, "http://")
	return strings.TrimRight(u, "/")
}

type cachedPlatformProbe struct {
	installed bool
	exePath   string
	hasCLI    bool
	at        time.Time
}

var (
	platformProbeMu    sync.RWMutex
	platformProbeCache = map[string]cachedPlatformProbe{}
)

const platformProbeTTL = 20 * time.Second

// InvalidatePlatformProbeCache clears cached executable/install probes after install, uninstall, or redetect.
func InvalidatePlatformProbeCache() {
	platformProbeMu.Lock()
	platformProbeCache = map[string]cachedPlatformProbe{}
	platformProbeMu.Unlock()
}

func probePlatformInstallCached(id string) (installed bool, exePath string, hasCLI bool) {
	if !textutil.IsRunningUnderGoTest() {
		platformProbeMu.RLock()
		if c, ok := platformProbeCache[id]; ok && time.Since(c.at) < platformProbeTTL {
			platformProbeMu.RUnlock()
			return c.installed, c.exePath, c.hasCLI
		}
		platformProbeMu.RUnlock()
	}
	installed = DetectPlatformInstalled(id)
	exePath = DetectPlatformExecutable(id)
	hasCLI = id == "magpie" && FindMagpieCLI() != ""
	if !textutil.IsRunningUnderGoTest() {
		platformProbeMu.Lock()
		platformProbeCache[id] = cachedPlatformProbe{
			installed: installed,
			exePath:   exePath,
			hasCLI:    hasCLI,
			at:        time.Now(),
		}
		platformProbeMu.Unlock()
	}
	return installed, exePath, hasCLI
}

func CollectPlatformsState() []PlatformState {
	s := host.SettingsSnapshot()
	boundMap := make(map[string]string, len(s.PlatformKeys))
	for k, v := range s.PlatformKeys {
		boundMap[k] = v
	}

	out := make([]PlatformState, len(PlatformRegistry))
	var wg sync.WaitGroup
	for i, meta := range PlatformRegistry {
		wg.Add(1)
		go func(idx int, m PlatformMeta) {
			defer wg.Done()
			installed, exePath, hasCLI := probePlatformInstallCached(m.ID)
			configured, hasBak, detail := DetectPlatformConfigured(m.ID)
			effEntry, hasKey := ResolvePlatformKeyEntry(m.ID)
			effMask := ""
			effID := ""
			if hasKey {
				effID = effEntry.ID
				effMask = textutil.MaskKey(effEntry.Key)
			}
			var cSlots map[string]string
			if m.ID == "claude" {
				cSlots = ClaudeSlotsSnapshot()
			}
			reqGrp, reqGrpLabel := RequiredGroupForPlatform(m)
			out[idx] = PlatformState{
				ID:                 m.ID,
				Name:               m.Name,
				Group:              m.Group,
				CategoryLabel:      m.CategoryLabel,
				RequiredGroup:      reqGrp,
				RequiredGroupLabel: reqGrpLabel,
				BeginnerBadge:      m.BeginnerBadge,
				PlainIntro:         m.PlainIntro,
				ShortDesc:          m.ShortDesc,
				OfficialURL:        m.OfficialURL,
				DesktopURL:         m.DesktopURL,
				Installed:          installed,
				Configured:         configured,
				HasBackup:          hasBak,
				Mode:               PlatformMode(m.ID),
				KeyID:              boundMap[m.ID],
				EffectiveKeyID:     effID,
				EffectiveKeyMask:   effMask,
				Protocol:           PlatformProto(m.ID),
				SupportsProto:      m.SupportsProto,
				DefaultModel:       textutil.FirstNonEmpty(PlatformDefaultModel(m.ID), detectLocalDiskDefaultModel(m.ID)),
				ClaudeSlots:        cSlots,
				ConfigPath:         PlatformConfigPrimaryPath(m.ID),
				ExecutablePath:     exePath,
				InstallHint:        m.InstallHint,
				Detail:             detail,
				HasCLI:             hasCLI,
				CanAutoInstall:     m.CanAutoInstall,
				CanDirectLaunch:    m.CanDirectLaunch,
			}
		}(i, meta)
	}
	wg.Wait()
	return out
}

// ---------- 备份、模型发现与保格式局部合并工具 ----------

func backupPath(p string) string { return fsutil.BackupPath(p) }

func hasBackup(p string) bool   { return clientpaths.HasBackup(p) }
func backupOnce(p string) error { return clientpaths.BackupOnce(p) }

func fetchGatewayModelsStrict(endpoint, apiKey string) ([]string, error) {
	ep := textutil.NormalizeGatewayURL(endpoint)
	if ep == "" {
		return nil, fmt.Errorf("未配置可用节点")
	}
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil, fmt.Errorf("未绑定有效 KEY")
	}
	modelsURL := ep + "/v1/models"
	if strings.HasSuffix(strings.ToLower(ep), "/v1") {
		modelsURL = ep + "/models"
	}
	doReq := func(useAnthropicHeader bool) (*http.Response, error) {
		req, err := http.NewRequest("GET", modelsURL, nil)
		if err != nil {
			return nil, err
		}
		if useAnthropicHeader {
			req.Header.Set("x-api-key", key)
			req.Header.Set("anthropic-version", "2023-06-01")
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		req.Header.Set("Accept", "application/json")
		client := &http.Client{Timeout: 8 * time.Second}
		return client.Do(req)
	}
	resp, err := doReq(false)
	if err != nil {
		return nil, fmt.Errorf("连接节点超时或不可达")
	}
	if resp.StatusCode == 401 || resp.StatusCode == 400 {
		_ = resp.Body.Close()
		if altResp, altErr := doReq(true); altErr == nil {
			resp = altResp
		} else {
			return nil, fmt.Errorf("KEY 无效或已失效 (401)")
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return nil, fmt.Errorf("KEY 无效或已失效 (401)")
	}
	if resp.StatusCode == 403 {
		return nil, fmt.Errorf("余额不足或分组受限 (403)")
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("节点返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("解析模型列表失败")
	}
	seen := map[string]bool{}
	models := make([]string, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		id := strings.TrimSpace(item.ID)
		if id != "" && !seen[id] {
			seen[id] = true
			models = append(models, id)
		}
	}
	sort.Strings(models)
	return models, nil
}

func FetchGatewayModels(endpoint, apiKey string) []string {
	models, err := fetchGatewayModelsStrict(endpoint, apiKey)
	if err != nil || len(models) == 0 {
		return nil
	}
	return models
}

func readJSONMap(path string) (map[string]any, error) {
	return fsutil.ReadJSONMap(path)
}

func writeJSONMap(path string, m map[string]any) error {
	return fsutil.WriteJSONMap(path, m)
}

func ensureSubMap(parent map[string]any, key string) map[string]any {
	return fsutil.EnsureSubMap(parent, key)
}

// ---------- .env 合并 ----------

func ParseEnvLines(raw string) map[string]string {
	out := map[string]string{}
	raw = strings.TrimPrefix(raw, "\xEF\xBB\xBF")
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		idx := strings.IndexByte(trim, '=')
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(trim[:idx])
		v := strings.TrimSpace(trim[idx+1:])
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		out[k] = v
	}
	return out
}

func upsertEnvFile(path string, updates map[string]string, removeKeys []string) error {
	var lines []string
	if raw, err := os.ReadFile(path); err == nil {
		s := strings.TrimPrefix(string(raw), "\xEF\xBB\xBF")
		s = strings.ReplaceAll(s, "\r\n", "\n")
		lines = strings.Split(s, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}
	rmSet := map[string]bool{}
	for _, k := range removeKeys {
		rmSet[k] = true
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(lines)+len(updates))
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			out = append(out, line)
			continue
		}
		idx := strings.IndexByte(trim, '=')
		if idx <= 0 {
			out = append(out, line)
			continue
		}
		k := strings.TrimSpace(trim[:idx])
		if rmSet[k] {
			continue
		}
		if nv, ok := updates[k]; ok {
			out = append(out, fmt.Sprintf(`%s="%s"`, k, nv))
			seen[k] = true
			continue
		}
		out = append(out, line)
	}
	keys := make([]string, 0, len(updates))
	for k := range updates {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, fmt.Sprintf(`%s="%s"`, k, updates[k]))
	}
	body := strings.Join(out, "\n")
	if body != "" {
		body += "\n"
	}
	return fsutil.AtomicWriteFile(path, []byte(body), 0o600)
}

// ---------- Codex TOML 保注释局部编辑器 ----------

var tomlProviderLineRe = regexp.MustCompile(`^(\s*)model_provider\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)
var tomlModelLineRe = regexp.MustCompile(`^(\s*)model\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)
var tomlDisableRespStorageRe = regexp.MustCompile(`^\s*disable_response_storage\s*=`)

func ExtractTopLevelTOMLField(content string, re *regexp.Regexp) string {
	norm := strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n")
	for _, line := range strings.Split(norm, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			break
		}
		if strings.HasPrefix(trim, "#") || trim == "" {
			continue
		}
		if m := re.FindStringSubmatch(line); len(m) == 4 {
			return strings.Trim(m[2], `"'`)
		}
	}
	return ""
}

func ExtractTopLevelModelProvider(content string) string {
	return ExtractTopLevelTOMLField(content, tomlProviderLineRe)
}

func ExtractTopLevelModel(content string) string {
	return ExtractTopLevelTOMLField(content, tomlModelLineRe)
}

func HasTopLevelModelProvider(content, target string) bool {
	return ExtractTopLevelModelProvider(content) == target
}

func PatchCodexTOML(content, endpoint, defaultModel, restoreProvider, restoreModel string, remove bool) string {
	norm := strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n")
	var lines []string
	if norm != "" {
		lines = strings.Split(norm, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}

	// 1. 移除旧的 [model_providers.ohlao] section
	cleaned := make([]string, 0, len(lines))
	inOhlaoSection := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") && !strings.HasPrefix(trim, "#") {
			if trim == "[model_providers.ohlao]" {
				inOhlaoSection = true
				continue
			}
			inOhlaoSection = false
		}
		if inOhlaoSection {
			continue
		}
		cleaned = append(cleaned, line)
	}

	// 2. 更新顶层（第一个 section 之前）的 model_provider 与 model
	firstSecIdx := len(cleaned)
	for i, line := range cleaned {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") && !strings.HasPrefix(trim, "#") {
			firstSecIdx = i
			break
		}
	}

	topLines := make([]string, 0, firstSecIdx+3)
	foundProvider := false
	foundModel := false
	hasDisableStorage := false
	dm := strings.TrimSpace(defaultModel)

	for i := 0; i < firstSecIdx; i++ {
		line := cleaned[i]
		if tomlDisableRespStorageRe.MatchString(line) {
			hasDisableStorage = true
		}
		if m := tomlProviderLineRe.FindStringSubmatch(line); len(m) == 4 {
			foundProvider = true
			if remove {
				if strings.Trim(m[2], `"'`) == "ohlao" {
					if restoreProvider != "" && restoreProvider != "ohlao" {
						topLines = append(topLines, fmt.Sprintf(`%smodel_provider = "%s"%s`, m[1], restoreProvider, m[3]))
					}
					continue
				}
			} else {
				topLines = append(topLines, fmt.Sprintf(`%smodel_provider = "ohlao"%s`, m[1], m[3]))
				continue
			}
		}
		if m := tomlModelLineRe.FindStringSubmatch(line); len(m) == 4 {
			foundModel = true
			if remove {
				if restoreModel != "" {
					topLines = append(topLines, fmt.Sprintf(`%smodel = "%s"%s`, m[1], restoreModel, m[3]))
					continue
				}
			} else if dm != "" {
				topLines = append(topLines, fmt.Sprintf(`%smodel = "%s"%s`, m[1], dm, m[3]))
				continue
			}
		}
		topLines = append(topLines, line)
	}

	if !remove && (!foundProvider || !hasDisableStorage || (dm != "" && !foundModel)) {
		insertAt := len(topLines)
		for insertAt > 0 && strings.TrimSpace(topLines[insertAt-1]) == "" {
			insertAt--
		}
		head := append([]string(nil), topLines[:insertAt]...)
		if !foundProvider {
			head = append(head, `model_provider = "ohlao"`)
		}
		if dm != "" && !foundModel {
			head = append(head, fmt.Sprintf(`model = "%s"`, dm))
		}
		if !hasDisableStorage {
			head = append(head, `disable_response_storage = true`)
		}
		head = append(head, topLines[insertAt:]...)
		topLines = head
	}

	merged := append(topLines, cleaned[firstSecIdx:]...)
	for len(merged) > 0 && strings.TrimSpace(merged[len(merged)-1]) == "" {
		merged = merged[:len(merged)-1]
	}

	if !remove {
		ep := textutil.NormalizeGatewayURL(endpoint)
		if len(merged) > 0 {
			merged = append(merged, "")
		}
		merged = append(merged,
			`[model_providers.ohlao]`,
			`name = "OHLAO"`,
			fmt.Sprintf(`base_url = "%s/v1"`, ep),
			fmt.Sprintf(`model_catalog_url = "%s/v1/models"`, ep),
			`wire_api = "responses"`,
			`requires_openai_auth = true`,
		)
		merged = upsertCodexFeatures(merged, map[string]string{
			"api_key_model_discovery": "true",
			"goals":                   "true",
		})
	}
	if len(merged) == 0 {
		return ""
	}
	return strings.Join(merged, "\n") + "\n"
}

// upsertCodexFeatures 确保 ~/.codex/config.toml 的 [features] 区块启用指定布尔开关
// （如 api_key_model_discovery、goals），保留用户在同一区块下的其他键与注释。
func upsertCodexFeatures(lines []string, desired map[string]string) []string {
	keys := []string{"api_key_model_discovery", "goals"}
	foundSection := -1
	sectionEnd := len(lines)
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") && !strings.HasPrefix(trim, "#") {
			if foundSection >= 0 {
				sectionEnd = i
				break
			}
			if trim == "[features]" {
				foundSection = i
			}
		}
	}
	if foundSection < 0 {
		out := append([]string(nil), lines...)
		if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
			out = append(out, "")
		}
		out = append(out, `[features]`)
		for _, k := range keys {
			if v, ok := desired[k]; ok {
				out = append(out, fmt.Sprintf(`%s = %s`, k, v))
			}
		}
		return out
	}

	seen := map[string]bool{}
	out := make([]string, 0, len(lines)+len(keys))
	out = append(out, lines[:foundSection+1]...)
	for i := foundSection + 1; i < sectionEnd; i++ {
		line := lines[i]
		trim := strings.TrimSpace(line)
		replaced := false
		if trim != "" && !strings.HasPrefix(trim, "#") {
			if eq := strings.IndexByte(trim, '='); eq > 0 {
				k := strings.TrimSpace(trim[:eq])
				if v, ok := desired[k]; ok {
					indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
					comment := ""
					if hash := strings.IndexByte(trim[eq+1:], '#'); hash >= 0 {
						comment = " " + strings.TrimSpace(trim[eq+1+hash:])
					}
					out = append(out, fmt.Sprintf(`%s%s = %s%s`, indent, k, v, comment))
					seen[k] = true
					replaced = true
				}
			}
		}
		if !replaced {
			out = append(out, line)
		}
	}
	// 在 [features] 区块最后一个非空行后追加缺失的开关，保留区块后原有的空行分隔。
	tailBlankStart := len(out)
	for tailBlankStart > foundSection+1 && strings.TrimSpace(out[tailBlankStart-1]) == "" {
		tailBlankStart--
	}
	trailingBlanks := append([]string(nil), out[tailBlankStart:]...)
	out = out[:tailBlankStart]
	for _, k := range keys {
		if !seen[k] {
			if v, ok := desired[k]; ok {
				out = append(out, fmt.Sprintf(`%s = %s`, k, v))
			}
		}
	}
	out = append(out, trailingBlanks...)
	out = append(out, lines[sectionEnd:]...)
	return out
}

// ---------- 7 端非 Antigravity 写入与还原逻辑 ----------

var claudeSlotEnvMap = map[string]string{
	"opus":      "ANTHROPIC_DEFAULT_OPUS_MODEL",
	"sonnet":    "ANTHROPIC_DEFAULT_SONNET_MODEL",
	"haiku":     "ANTHROPIC_DEFAULT_HAIKU_MODEL",
	"smallFast": "ANTHROPIC_SMALL_FAST_MODEL",
}

func buildOpenCodeProviderEntry(ep, apiKey, proto, displayName string, models []string) map[string]any {
	npmPkg := "@ai-sdk/openai-compatible"
	baseURL := ep + "/v1"
	isResp := false
	switch proto {
	case "anthropic":
		npmPkg = "@ai-sdk/anthropic"
		baseURL = ep + "/v1"
	case "responses":
		npmPkg = "@ai-sdk/openai"
		baseURL = ep + "/v1"
		isResp = true
	case "gemini":
		npmPkg = "@ai-sdk/google"
		baseURL = ep + "/v1beta"
	}
	ocModels := map[string]any{}
	for _, mid := range models {
		entry := map[string]any{"name": mid}
		if isResp {
			entry["options"] = map[string]any{"store": false}
		}
		ocModels[mid] = entry
	}
	return map[string]any{
		"npm":  npmPkg,
		"name": displayName,
		"options": map[string]any{
			"baseURL": baseURL,
			"apiKey":  apiKey,
		},
		"models": ocModels,
	}
}

func buildPiProviderEntry(ep, apiKey, proto string, models []string) map[string]any {
	apiType := "openai-completions"
	baseURL := ep + "/v1"
	switch proto {
	case "anthropic":
		apiType = "anthropic-messages"
		baseURL = ep
	case "responses":
		apiType = "openai-responses"
		baseURL = ep + "/v1"
	case "gemini":
		apiType = "google-generative-ai"
		baseURL = ep + "/v1beta"
	}
	piModels := make([]any, 0, len(models))
	for _, mid := range models {
		low := strings.ToLower(mid)
		piModels = append(piModels, map[string]any{
			"id":            mid,
			"name":          mid,
			"reasoning":     strings.Contains(low, "opus") || strings.Contains(low, "pro") || strings.Contains(low, "r1") || strings.Contains(low, "o1") || strings.Contains(low, "o3") || strings.Contains(low, "o4") || strings.Contains(low, "gpt-5"),
			"input":         []string{"text", "image"},
			"contextWindow": 200000,
			"maxTokens":     16384,
		})
	}
	return map[string]any{
		"baseUrl": baseURL,
		"api":     apiType,
		"apiKey":  apiKey,
		"models":  piModels,
	}
}

func ApplyNonAGPlatform(id, ep, apiKey, keyLabel, proto string, models []string) error {
	ep = textutil.NormalizeGatewayURL(ep)
	defModel := PlatformDefaultModel(id)
	switch id {
	case "nisoo":
		return applyNisooPlatform(ep, apiKey, defModel)
	case "cherry":
		return applyCherryStudioPlatform(ep, apiKey)
	case "chatbox":
		return applyChatboxPlatform(ep, apiKey, defModel, models)
	case "claude":
		p := claudeSettingsPath()
		if err := backupOnce(p); err != nil {
			return err
		}
		m, err := readJSONMap(p)
		if err != nil {
			return err
		}
		envMap := ensureSubMap(m, "env")
		envMap["ANTHROPIC_BASE_URL"] = ep
		envMap["ANTHROPIC_AUTH_TOKEN"] = apiKey
		envMap["CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"] = "1"
		delete(envMap, "ANTHROPIC_API_KEY")
		if defModel != "" {
			envMap["ANTHROPIC_MODEL"] = defModel
		} else {
			delete(envMap, "ANTHROPIC_MODEL")
		}
		slots := ClaudeSlotsSnapshot()
		for slotKey, envName := range claudeSlotEnvMap {
			if v := strings.TrimSpace(slots[slotKey]); v != "" {
				envMap[envName] = v
			} else {
				delete(envMap, envName)
			}
		}
		return writeJSONMap(p, m)

	case "codex":
		dir := codexHomeDir()
		tomlPath := filepath.Join(dir, "config.toml")
		authPath := filepath.Join(dir, "auth.json")
		if err := backupOnce(tomlPath); err != nil {
			return err
		}
		if err := backupOnce(authPath); err != nil {
			return err
		}
		authMap, err := readJSONMap(authPath)
		if err != nil {
			return err
		}
		authMap["auth_mode"] = "apikey"
		authMap["OPENAI_API_KEY"] = apiKey
		if err := writeJSONMap(authPath, authMap); err != nil {
			return err
		}
		nextToml := PatchCodexTOML(fsutil.ReadFileString(tomlPath), ep, defModel, "", "", false)
		return fsutil.AtomicWriteFile(tomlPath, []byte(nextToml), 0o600)

	case "gemini":
		dir := geminiDir()
		envPath := filepath.Join(dir, ".env")
		setPath := filepath.Join(dir, "settings.json")
		if err := backupOnce(envPath); err != nil {
			return err
		}
		if err := backupOnce(setPath); err != nil {
			return err
		}
		if err := upsertEnvFile(envPath, map[string]string{
			"GOOGLE_GEMINI_BASE_URL": ep,
			"GEMINI_API_KEY":         apiKey,
		}, nil); err != nil {
			return err
		}
		m, err := readJSONMap(setPath)
		if err != nil {
			return err
		}
		sec := ensureSubMap(m, "security")
		auth := ensureSubMap(sec, "auth")
		auth["selectedType"] = "gemini-api-key"
		return writeJSONMap(setPath, m)

	case "opencode":
		p := opencodeConfigPath()
		if err := backupOnce(p); err != nil {
			return err
		}
		m, err := readJSONMap(p)
		if err != nil {
			return err
		}
		if _, ok := m["$schema"]; !ok {
			m["$schema"] = "https://opencode.ai/config.json"
		}
		provs := ensureSubMap(m, "provider")
		for _, oldK := range OhlaoOpenCodeKeys {
			delete(provs, oldK)
		}
		if len(models) == 0 && defModel != "" {
			models = []string{defModel}
		}
		proto = NormalizePlatformProto(proto)
		modelProviderMap := map[string]string{}
		firstFullModel := ""
		if proto == "all" {
			fam := classifyModelsByFamily(models)
			if len(fam.Claude) > 0 {
				provs["ohlao-anthropic"] = buildOpenCodeProviderEntry(ep, apiKey, "anthropic", "OHLAO Anthropic", fam.Claude)
				for _, mid := range fam.Claude {
					modelProviderMap[mid] = "ohlao-anthropic"
					if firstFullModel == "" {
						firstFullModel = "ohlao-anthropic/" + mid
					}
				}
			}
			if len(fam.OpenAI) > 0 {
				provs["ohlao-openai"] = buildOpenCodeProviderEntry(ep, apiKey, "responses", "OHLAO OpenAI", fam.OpenAI)
				for _, mid := range fam.OpenAI {
					modelProviderMap[mid] = "ohlao-openai"
					if firstFullModel == "" {
						firstFullModel = "ohlao-openai/" + mid
					}
				}
			}
			if len(fam.Gemini) > 0 {
				provs["ohlao-gemini"] = buildOpenCodeProviderEntry(ep, apiKey, "gemini", "OHLAO Gemini", fam.Gemini)
				for _, mid := range fam.Gemini {
					modelProviderMap[mid] = "ohlao-gemini"
					if firstFullModel == "" {
						firstFullModel = "ohlao-gemini/" + mid
					}
				}
			}
			if len(fam.Other) > 0 {
				provs["ohlao-compat"] = buildOpenCodeProviderEntry(ep, apiKey, "openai", "OHLAO OpenAI Compatible", fam.Other)
				for _, mid := range fam.Other {
					modelProviderMap[mid] = "ohlao-compat"
					if firstFullModel == "" {
						firstFullModel = "ohlao-compat/" + mid
					}
				}
			}
			if firstFullModel == "" {
				provs["ohlao"] = buildOpenCodeProviderEntry(ep, apiKey, "openai", "OHLAO", models)
				if len(models) > 0 {
					firstFullModel = "ohlao/" + models[0]
				}
			}
		} else {
			provs["ohlao"] = buildOpenCodeProviderEntry(ep, apiKey, proto, "OHLAO", models)
			for _, mid := range models {
				modelProviderMap[mid] = "ohlao"
			}
			if len(models) > 0 {
				firstFullModel = "ohlao/" + models[0]
			}
		}
		if proto == "responses" {
			agentCfg := ensureSubMap(m, "agent")
			for _, agName := range []string{"build", "plan"} {
				ag := ensureSubMap(agentCfg, agName)
				opts := ensureSubMap(ag, "options")
				opts["store"] = false
			}
		}
		if defModel != "" {
			if strings.Contains(defModel, "/") {
				m["model"] = defModel
			} else if provID, ok := modelProviderMap[defModel]; ok {
				m["model"] = provID + "/" + defModel
			} else if proto == "all" {
				m["model"] = "ohlao-compat/" + defModel
			} else {
				m["model"] = "ohlao/" + defModel
			}
		} else if curModel, _ := m["model"].(string); strings.TrimSpace(curModel) == "" || strings.HasPrefix(curModel, "ohlao") {
			if firstFullModel != "" {
				m["model"] = firstFullModel
			}
		}
		return writeJSONMap(p, m)

	case "pi":
		dir := piAgentDir()
		mPath := filepath.Join(dir, "models.json")
		sPath := filepath.Join(dir, "settings.json")
		if err := backupOnce(mPath); err != nil {
			return err
		}
		if err := backupOnce(sPath); err != nil {
			return err
		}
		mm, err := readJSONMap(mPath)
		if err != nil {
			return err
		}
		provs := ensureSubMap(mm, "providers")
		for _, oldK := range OhlaoPiKeys {
			delete(provs, oldK)
		}
		if len(models) == 0 && defModel != "" {
			models = []string{defModel}
		}
		proto = NormalizePlatformProto(proto)
		modelProviderMap := map[string]string{}
		firstProv := ""
		firstModel := ""
		if proto == "all" {
			fam := classifyModelsByFamily(models)
			if len(fam.Claude) > 0 {
				provs["ohlao-claude"] = buildPiProviderEntry(ep, apiKey, "anthropic", fam.Claude)
				for _, mid := range fam.Claude {
					modelProviderMap[mid] = "ohlao-claude"
					if firstProv == "" {
						firstProv, firstModel = "ohlao-claude", mid
					}
				}
			}
			if len(fam.OpenAI) > 0 {
				provs["ohlao-openai"] = buildPiProviderEntry(ep, apiKey, "responses", fam.OpenAI)
				for _, mid := range fam.OpenAI {
					modelProviderMap[mid] = "ohlao-openai"
					if firstProv == "" {
						firstProv, firstModel = "ohlao-openai", mid
					}
				}
			}
			if len(fam.Gemini) > 0 {
				provs["ohlao-gemini"] = buildPiProviderEntry(ep, apiKey, "gemini", fam.Gemini)
				for _, mid := range fam.Gemini {
					modelProviderMap[mid] = "ohlao-gemini"
					if firstProv == "" {
						firstProv, firstModel = "ohlao-gemini", mid
					}
				}
			}
			if len(fam.Other) > 0 {
				provs["ohlao-chat"] = buildPiProviderEntry(ep, apiKey, "openai", fam.Other)
				for _, mid := range fam.Other {
					modelProviderMap[mid] = "ohlao-chat"
					if firstProv == "" {
						firstProv, firstModel = "ohlao-chat", mid
					}
				}
			}
			if firstProv == "" {
				provs["ohlao"] = buildPiProviderEntry(ep, apiKey, "openai", models)
				firstProv = "ohlao"
				if len(models) > 0 {
					firstModel = models[0]
				}
			}
		} else {
			provs["ohlao"] = buildPiProviderEntry(ep, apiKey, proto, models)
			for _, mid := range models {
				modelProviderMap[mid] = "ohlao"
			}
			firstProv = "ohlao"
			if len(models) > 0 {
				firstModel = models[0]
			}
		}
		if err := writeJSONMap(mPath, mm); err != nil {
			return err
		}

		sm, err := readJSONMap(sPath)
		if err != nil {
			return err
		}
		if defModel != "" {
			if pName, ok := modelProviderMap[defModel]; ok {
				sm["defaultProvider"] = pName
			} else if firstProv != "" {
				sm["defaultProvider"] = firstProv
			}
			sm["defaultModel"] = defModel
		} else if curProv, _ := sm["defaultProvider"].(string); strings.TrimSpace(curProv) == "" || strings.HasPrefix(curProv, "ohlao") {
			if firstProv != "" {
				sm["defaultProvider"] = firstProv
				sm["defaultModel"] = firstModel
			}
		}
		return writeJSONMap(sPath, sm)

	case "zed":
		return applyZedPlatform(ep, apiKey, defModel, models)
	case "roo-code":
		return applyRooCodePlatform(ep, apiKey, defModel, proto, models)
	case "openclaw":
		return applyOpenClawPlatform(ep, apiKey, defModel, models)
	case "droid":
		return ApplyDroidPlatform(ep, apiKey, defModel, proto, models)
	case "qwen":
		return applyQwenPlatform(ep, apiKey, defModel, models)
	case "codebuddy":
		return applyCodeBuddyPlatform(ep, apiKey, defModel, models)
	case "kimi":
		return applyKimiPlatform(ep, apiKey, defModel)
	case "aider":
		return applyAiderPlatform(ep, apiKey, defModel)
	case "dsh":
		return applyDSHPlatform(ep, apiKey, defModel, models)
	case "grok-build":
		return applyGrokBuildPlatform(ep, apiKey)
	}
	return fmt.Errorf("未知平台: %s", id)
}

func BuildMagpieImportURL(ep, regURL, apiKey string, includeKey bool) string {
	ep = textutil.NormalizeGatewayURL(ep)
	reg := strings.TrimRight(strings.TrimSpace(regURL), "/")
	if reg == "" {
		reg = strings.TrimRight(host.DefaultRegisterURL(), "/")
	}
	q := neturl.Values{}
	q.Set("name", "OHLAO")
	q.Set("id", "ohlao")
	q.Set("chat", ep+"/v1")
	q.Set("responses", ep+"/v1")
	q.Set("anthropic", ep)
	q.Set("gemini", ep+"/v1beta")
	q.Set("website", reg)
	q.Set("keys", reg+"/keys")
	if includeKey && strings.TrimSpace(apiKey) != "" {
		q.Set("key", strings.TrimSpace(apiKey))
	}
	return "magpie://import?" + q.Encode()
}

func ApplyMagpiePlatform(ep, regURL, apiKey, mode string, includeKey bool) error {
	uri := BuildMagpieImportURL(ep, regURL, apiKey, includeKey)
	if strings.EqualFold(strings.TrimSpace(mode), "cli") {
		bin := FindMagpieCLI()
		if bin == "" {
			return fmt.Errorf("未检测到 Magpie CLI，请改用「一键加入（唤起弹窗）」或先安装 Magpie")
		}
		out, err := sysutil.HiddenCmd(bin, "import", "-y", uri).CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(textutil.RedactSecrets(string(out)))
			if msg != "" {
				return fmt.Errorf("magpie import 执行失败: %s", msg)
			}
			return fmt.Errorf("magpie import 执行失败: %w", err)
		}
		return nil
	}
	return callOpenURI(uri)
}

func RestoreNonAGPlatform(id string) error {
	switch id {
	case "nisoo":
		return restoreNisooPlatform()
	case "cherry":
		return restoreCherryStudioPlatform()
	case "chatbox":
		return restoreChatboxPlatform()
	case "zed":
		return restoreZedPlatform()
	case "roo-code":
		return restoreRooCodePlatform()
	case "openclaw":
		return restoreOpenClawPlatform()
	case "droid":
		return restoreDroidPlatform()
	case "qwen":
		return restoreQwenPlatform()
	case "codebuddy":
		return restoreCodeBuddyPlatform()
	case "kimi":
		return restoreKimiPlatform()
	case "aider":
		return restoreAiderPlatform()
	case "dsh":
		return restoreDSHPlatform()
	case "grok-build":
		return restoreGrokBuildPlatform()
	case "claude":
		p := claudeSettingsPath()
		if !fsutil.Exists(p) {
			return nil
		}
		m, err := readJSONMap(p)
		if err != nil {
			return err
		}
		if envMap, ok := m["env"].(map[string]any); ok {
			restoreKeys := []string{
				"ANTHROPIC_BASE_URL",
				"ANTHROPIC_AUTH_TOKEN",
				"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC",
				"ANTHROPIC_API_KEY",
				"ANTHROPIC_MODEL",
				"ANTHROPIC_DEFAULT_OPUS_MODEL",
				"ANTHROPIC_DEFAULT_SONNET_MODEL",
				"ANTHROPIC_DEFAULT_HAIKU_MODEL",
				"ANTHROPIC_SMALL_FAST_MODEL",
			}
			for _, k := range restoreKeys {
				delete(envMap, k)
			}
			if bakMap, berr := readJSONMap(backupPath(p)); berr == nil {
				if bakEnv, ok2 := bakMap["env"].(map[string]any); ok2 {
					for _, k := range restoreKeys {
						if v, has := bakEnv[k]; has {
							if s, _ := v.(string); !IsOHLAOURL(s) {
								envMap[k] = v
							}
						}
					}
				}
			}
			if len(envMap) == 0 {
				delete(m, "env")
			}
		}
		return writeJSONMap(p, m)

	case "codex":
		dir := codexHomeDir()
		tomlPath := filepath.Join(dir, "config.toml")
		authPath := filepath.Join(dir, "auth.json")
		if hasBackup(authPath) {
			if err := fsutil.CopyFile(backupPath(authPath), authPath); err != nil {
				return err
			}
		} else if fsutil.Exists(authPath) {
			if m, err := readJSONMap(authPath); err == nil {
				delete(m, "auth_mode")
				delete(m, "OPENAI_API_KEY")
				if err := writeJSONMap(authPath, m); err != nil {
					return err
				}
			}
		}
		if fsutil.Exists(tomlPath) {
			restoreProv := ""
			restoreModel := ""
			if hasBackup(tomlPath) {
				bakRaw := fsutil.ReadFileString(backupPath(tomlPath))
				restoreProv = ExtractTopLevelModelProvider(bakRaw)
				restoreModel = ExtractTopLevelModel(bakRaw)
			}
			next := PatchCodexTOML(fsutil.ReadFileString(tomlPath), "", "", restoreProv, restoreModel, true)
			return fsutil.AtomicWriteFile(tomlPath, []byte(next), 0o600)
		}
		return nil

	case "gemini":
		dir := geminiDir()
		envPath := filepath.Join(dir, ".env")
		setPath := filepath.Join(dir, "settings.json")
		if fsutil.Exists(envPath) {
			if err := upsertEnvFile(envPath, nil, []string{"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_KEY"}); err != nil {
				return err
			}
		}
		if fsutil.Exists(setPath) {
			m, err := readJSONMap(setPath)
			if err != nil {
				return err
			}
			var bakType string
			hasBakType := false
			if bakMap, berr := readJSONMap(backupPath(setPath)); berr == nil {
				if sec, ok := bakMap["security"].(map[string]any); ok {
					if auth, ok2 := sec["auth"].(map[string]any); ok2 {
						if s, ok3 := auth["selectedType"].(string); ok3 {
							bakType = s
							hasBakType = true
						}
					}
				}
			}
			if sec, ok := m["security"].(map[string]any); ok {
				if auth, ok2 := sec["auth"].(map[string]any); ok2 {
					if hasBakType {
						auth["selectedType"] = bakType
					} else {
						delete(auth, "selectedType")
					}
				}
			}
			return writeJSONMap(setPath, m)
		}
		return nil

	case "opencode":
		p := opencodeConfigPath()
		if !fsutil.Exists(p) {
			return nil
		}
		m, err := readJSONMap(p)
		if err != nil {
			return err
		}
		if provs, ok := m["provider"].(map[string]any); ok {
			for _, k := range OhlaoOpenCodeKeys {
				delete(provs, k)
			}
			if len(provs) == 0 {
				delete(m, "provider")
			}
		}
		if curModel, _ := m["model"].(string); strings.HasPrefix(curModel, "ohlao") {
			delete(m, "model")
			if bakMap, berr := readJSONMap(backupPath(p)); berr == nil {
				if bm, ok := bakMap["model"].(string); ok && bm != "" && !strings.HasPrefix(bm, "ohlao") {
					m["model"] = bm
				}
			}
		}
		return writeJSONMap(p, m)

	case "magpie":
		if bin := FindMagpieCLI(); bin != "" {
			out, err := sysutil.HiddenCmd(bin, "provider", "rm", "ohlao").CombinedOutput()
			if err != nil {
				msg := strings.TrimSpace(textutil.RedactSecrets(string(out)))
				if !strings.Contains(strings.ToLower(msg), "not found") && !strings.Contains(strings.ToLower(msg), "no such") {
					if msg != "" {
						return fmt.Errorf("magpie provider rm 失败: %s", msg)
					}
					return err
				}
			}
			return nil
		}
		p := magpieProvidersPath()
		if !fsutil.Exists(p) {
			return fmt.Errorf("未检测到 Magpie CLI，请在 Magpie 桌面端手动移除 OHLAO 供应商")
		}
		m, err := readJSONMap(p)
		if err != nil {
			return err
		}
		if rawList, ok := m["providers"].([]any); ok {
			nextProvs := make([]any, 0, len(rawList))
			for _, item := range rawList {
				if pm, ok2 := item.(map[string]any); ok2 && pm["id"] == "ohlao" {
					continue
				}
				nextProvs = append(nextProvs, item)
			}
			m["providers"] = nextProvs
		} else if provMap, ok := m["providers"].(map[string]any); ok {
			delete(provMap, "ohlao")
		}
		if rawOrd, ok := m["order"].([]any); ok {
			nextOrd := make([]any, 0, len(rawOrd))
			for _, o := range rawOrd {
				if s, ok2 := o.(string); ok2 && s == "ohlao" {
					continue
				}
				nextOrd = append(nextOrd, o)
			}
			m["order"] = nextOrd
		}
		return writeJSONMap(p, m)

	case "pi":
		dir := piAgentDir()
		mPath := filepath.Join(dir, "models.json")
		sPath := filepath.Join(dir, "settings.json")
		if fsutil.Exists(mPath) {
			mm, err := readJSONMap(mPath)
			if err != nil {
				return err
			}
			if provs, ok := mm["providers"].(map[string]any); ok {
				for _, k := range OhlaoPiKeys {
					delete(provs, k)
				}
			}
			if err := writeJSONMap(mPath, mm); err != nil {
				return err
			}
		}
		if fsutil.Exists(sPath) {
			sm, err := readJSONMap(sPath)
			if err != nil {
				return err
			}
			if curProv, _ := sm["defaultProvider"].(string); strings.HasPrefix(curProv, "ohlao") {
				delete(sm, "defaultProvider")
				delete(sm, "defaultModel")
				if bakMap, berr := readJSONMap(backupPath(sPath)); berr == nil {
					if bp, ok := bakMap["defaultProvider"].(string); ok && bp != "" && !strings.HasPrefix(bp, "ohlao") {
						sm["defaultProvider"] = bp
						if bm, ok2 := bakMap["defaultModel"].(string); ok2 && bm != "" {
							sm["defaultModel"] = bm
						}
					}
				}
				return writeJSONMap(sPath, sm)
			}
		}
		return nil
	}
	return fmt.Errorf("未知平台: %s", id)
}

func RestoreExtraPlatformsSilent() {
	for _, meta := range PlatformRegistry {
		if meta.ID == "antigravity" {
			continue
		}
		if conf, _, _ := DetectPlatformConfigured(meta.ID); conf {
			if err := RestoreNonAGPlatform(meta.ID); err != nil {
				host.EmitLog("还原 "+meta.Name+" 配置失败: "+err.Error(), "err")
			} else {
				host.EmitLog("已还原 "+meta.Name+" 官方配置", "ok")
			}
		}
	}
}

// ---------- 连通性真实探针 ----------

type PlatformTestResult struct {
	OK         bool   `json:"ok"`
	Platform   string `json:"platform"`
	Endpoint   string `json:"endpoint"`
	StatusCode int    `json:"statusCode"`
	LatencyMs  int64  `json:"latencyMs"`
	ModelCount int    `json:"modelCount"`
	Message    string `json:"message"`
}

func testPlatformConnectivity(id string) PlatformTestResult {
	return testPlatformConnectivityWithKey(id, "")
}

func testPlatformConnectivityWithKey(id, keyID string) PlatformTestResult {
	meta, ok := FindPlatformMeta(id)
	if !ok {
		return PlatformTestResult{OK: false, Platform: id, Message: "未知平台"}
	}
	var entry coresettings.KeyEntry
	var hasKey bool
	keyID = strings.TrimSpace(keyID)
	if keyID != "" {
		entry, hasKey = FindKeyByID(keyID)
		if !hasKey {
			return PlatformTestResult{OK: false, Platform: meta.ID, Message: "未找到指定 KEY"}
		}
	} else {
		entry, hasKey = ResolvePlatformKeyEntry(meta.ID)
	}
	ep := textutil.NormalizeGatewayURL(host.EndpointForKey(entry))
	k := strings.TrimSpace(entry.Key)
	if !hasKey || k == "" {
		if keyID != "" {
			return PlatformTestResult{OK: false, Platform: meta.ID, Endpoint: ep, Message: "指定 KEY 内容为空"}
		}
		k = EffectiveKeyForPlatform(meta.ID)
	}
	if strings.TrimSpace(k) == "" {
		return PlatformTestResult{OK: false, Platform: meta.ID, Endpoint: ep, Message: "未绑定有效 KEY"}
	}
	if ep == "" {
		return PlatformTestResult{OK: false, Platform: meta.ID, Message: "未配置可用节点"}
	}
	proto := strings.ToLower(strings.TrimSpace(entry.Protocol))
	if proto == "" {
		proto = strings.ToLower(strings.TrimSpace(PlatformProto(meta.ID)))
	}
	isGemini := meta.ID == "gemini" || proto == "gemini"
	probeURL := ep + "/v1/models"
	if isGemini {
		probeURL = ep + "/v1beta/models"
	}
	req, err := http.NewRequest("GET", probeURL, nil)
	if err != nil {
		return PlatformTestResult{OK: false, Platform: meta.ID, Endpoint: ep, Message: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+k)
	if meta.ID == "claude" || proto == "anthropic" {
		req.Header.Set("x-api-key", k)
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	if isGemini {
		req.Header.Set("x-goog-api-key", k)
	}
	start := time.Now()
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return PlatformTestResult{
			OK:        false,
			Platform:  meta.ID,
			Endpoint:  ep,
			LatencyMs: ms,
			Message:   "连接超时或节点不可达",
		}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	switch resp.StatusCode {
	case 200:
		var parsed struct {
			Data   []any `json:"data"`
			Models []any `json:"models"`
		}
		cnt := 0
		if json.Unmarshal(raw, &parsed) == nil {
			cnt = len(parsed.Data)
			if cnt == 0 {
				cnt = len(parsed.Models)
			}
		}
		return PlatformTestResult{
			OK:         true,
			Platform:   meta.ID,
			Endpoint:   ep,
			StatusCode: 200,
			LatencyMs:  ms,
			ModelCount: cnt,
			Message:    fmt.Sprintf("连通正常 · %d 个模型 · %dms", cnt, ms),
		}
	case 401:
		return PlatformTestResult{
			OK:         false,
			Platform:   meta.ID,
			Endpoint:   ep,
			StatusCode: 401,
			LatencyMs:  ms,
			Message:    "KEY 无效或已失效 (401)",
		}
	case 403:
		return PlatformTestResult{
			OK:         false,
			Platform:   meta.ID,
			Endpoint:   ep,
			StatusCode: 403,
			LatencyMs:  ms,
			Message:    "余额不足或分组权限受限 (403)",
		}
	default:
		return PlatformTestResult{
			OK:         false,
			Platform:   meta.ID,
			Endpoint:   ep,
			StatusCode: resp.StatusCode,
			LatencyMs:  ms,
			Message:    fmt.Sprintf("节点返回 HTTP %d (%dms)", resp.StatusCode, ms),
		}
	}
}

// ---------- HTTP API 处理函数 ----------

func HandlePlatforms(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"platforms": CollectPlatformsState()})
}

func HandlePlatformActive(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := FindPlatformMeta(body.Platform)
	if !ok {
		http.Error(w, "unknown platform", http.StatusBadRequest)
		return
	}
	host.UpdateSettings(func(c *coresettings.Settings) {
		c.ActivePlatform = meta.ID
	})
	host.SaveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "platform": meta.ID})
}

func HandlePlatformOrder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Order []string `json:"order"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	clean := clients.SanitizeOrder(body.Order, func(id string) (string, bool) {
		meta, ok := FindPlatformMeta(id)
		if !ok {
			return "", false
		}
		return meta.ID, true
	}, 64)
	host.UpdateSettings(func(c *coresettings.Settings) {
		c.PlatformOrder = clean
	})
	host.SaveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "order": clean})
}

func HandlePlatformBindKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
		KeyID    string `json:"keyId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := FindPlatformMeta(body.Platform)
	if !ok {
		http.Error(w, "unknown platform", http.StatusBadRequest)
		return
	}
	kid := strings.TrimSpace(body.KeyID)
	if kid != "" {
		if _, found := FindKeyByID(kid); !found {
			http.Error(w, "key not found", http.StatusBadRequest)
			return
		}
	}
	host.UpdateSettings(func(c *coresettings.Settings) {
		if c.PlatformKeys == nil {
			c.PlatformKeys = map[string]string{}
		}
		if kid == "" {
			delete(c.PlatformKeys, meta.ID)
		} else {
			c.PlatformKeys[meta.ID] = kid
		}
	})
	host.SaveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "platform": meta.ID, "keyId": kid})
}

func HandlePlatformProto(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
		Protocol string `json:"protocol"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := FindPlatformMeta(body.Platform)
	if !ok || !meta.SupportsProto {
		http.Error(w, "platform does not support protocol toggle", http.StatusBadRequest)
		return
	}
	proto := NormalizePlatformProto(body.Protocol)
	host.UpdateSettings(func(c *coresettings.Settings) {
		if c.PlatformProtos == nil {
			c.PlatformProtos = map[string]string{}
		}
		c.PlatformProtos[meta.ID] = proto
	})
	host.SaveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "platform": meta.ID, "protocol": proto})
}

func HandlePlatformModels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var body struct {
		Platform string `json:"platform"`
		KeyID    string `json:"keyId"`
		Key      string `json:"key"`
		BaseURL  string `json:"baseUrl"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&body)
	}
	pid := strings.TrimSpace(body.Platform)
	if pid == "" {
		pid = strings.TrimSpace(r.URL.Query().Get("platform"))
	}
	if pid == "" {
		pid = "antigravity"
	}
	meta, ok := FindPlatformMeta(pid)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "models": []string{}, "error": "unknown platform"})
		return
	}
	var ep string
	if rawBase := strings.TrimSpace(body.BaseURL); rawBase != "" {
		if host.IsOfficialSiteURL(rawBase) {
			ep = textutil.NormalizeGatewayURL(rawBase)
		} else {
			normBase, err := security.ValidateCustomSub2APISiteURL(rawBase)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "models": []string{}, "error": err.Error()})
				return
			}
			ep = textutil.NormalizeGatewayURL(normBase)
		}
	}
	k := strings.TrimSpace(body.Key)
	if keyID := strings.TrimSpace(body.KeyID); keyID != "" {
		if entry, found := FindKeyByID(keyID); found {
			if k == "" {
				k = strings.TrimSpace(entry.Key)
			}
			if ep == "" {
				ep = host.EndpointForKey(entry)
			}
		}
	}
	if k == "" || ep == "" {
		entry, hasKey := ResolvePlatformKeyEntry(meta.ID)
		if k == "" {
			if hasKey {
				k = strings.TrimSpace(entry.Key)
			} else {
				k = EffectiveKeyForPlatform(meta.ID)
			}
		}
		if ep == "" {
			ep = host.EndpointForKey(entry)
		}
	}
	models, err := fetchGatewayModelsStrict(ep, k)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "models": []string{}, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "models": models})
}

func HandlePlatformModelConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform     string            `json:"platform"`
		DefaultModel string            `json:"defaultModel"`
		ClaudeSlots  map[string]string `json:"claudeSlots"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := FindPlatformMeta(body.Platform)
	if !ok {
		http.Error(w, "unknown platform", http.StatusBadRequest)
		return
	}
	dm := strings.TrimSpace(body.DefaultModel)
	host.UpdateSettings(func(c *coresettings.Settings) {
		if c.PlatformModels == nil {
			c.PlatformModels = map[string]string{}
		}
		if dm == "" {
			delete(c.PlatformModels, meta.ID)
		} else {
			c.PlatformModels[meta.ID] = dm
		}
		if meta.ID == "claude" && body.ClaudeSlots != nil {
			if c.ClaudeSlots == nil {
				c.ClaudeSlots = map[string]string{}
			}
			for _, slot := range []string{"opus", "sonnet", "haiku", "smallFast"} {
				v := strings.TrimSpace(body.ClaudeSlots[slot])
				if v == "" {
					delete(c.ClaudeSlots, slot)
				} else {
					c.ClaudeSlots[slot] = v
				}
			}
		}
	})
	host.SaveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "platform": meta.ID, "defaultModel": dm})
}

func HandlePlatformApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform   string `json:"platform"`
		KeyID      string `json:"keyId"`
		Protocol   string `json:"protocol"`
		MagpieMode string `json:"magpieMode"`
		IncludeKey *bool  `json:"includeKey"`
		Sync       bool   `json:"sync"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := FindPlatformMeta(body.Platform)
	if !ok {
		http.Error(w, "unknown platform", http.StatusBadRequest)
		return
	}
	if keyID := strings.TrimSpace(body.KeyID); keyID != "" {
		entry, found := FindKeyByID(keyID)
		if !found {
			w.Header().Set("content-type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "指定的 KEY 不存在"})
			return
		}
		host.UpdateSettings(func(c *coresettings.Settings) {
			if c.PlatformKeys == nil {
				c.PlatformKeys = map[string]string{}
			}
			c.PlatformKeys[meta.ID] = entry.ID
			host.SyncKeyToPlatformLocked(meta.ID, entry)
		})
		host.SaveSettings()
	}

	runApply := func() error {
		defer host.EmitDone()
		if meta.ID == "antigravity" {
			SetPlatformMode("antigravity", "gateway")
			host.RunAll()
			return nil
		}
		if meta.ID == "magpie" {
			SetPlatformMode("magpie", "gateway")
			includeKey := body.IncludeKey == nil || *body.IncludeKey
			entry, hasKey := ResolvePlatformKeyEntry("magpie")
			if includeKey && (!hasKey || strings.TrimSpace(entry.Key) == "") {
				msg := "Magpie: 请先添加或绑定 sk-... KEY，或点击「先导入（稍后贴 Key）」"
				host.EmitLog(msg, "err")
				return errors.New(msg)
			}
			host.RefreshNodes()
			ep := host.EndpointForKey(entry)
			mode := strings.TrimSpace(body.MagpieMode)
			if mode == "" {
				mode = "deeplink"
			}
			if mode == "cli" {
				host.EmitLog("正在通过 Magpie CLI 静默导入 OHLAO（节点 "+cleanHostForDetail(ep)+"）…", "dim")
				if err := ApplyMagpiePlatform(ep, host.ActiveRegister(), entry.Key, "cli", includeKey); err != nil {
					host.EmitLog("Magpie 导入失败: "+err.Error(), "err")
					return err
				}
				host.EmitLog("Magpie 已静默写入 OHLAO 供应商（id=ohlao）", "ok")
				return nil
			}
			host.EmitLog("正在唤起 Magpie 一键导入（节点 "+cleanHostForDetail(ep)+"）…", "dim")
			if err := ApplyMagpiePlatform(ep, host.ActiveRegister(), entry.Key, "deeplink", includeKey); err != nil {
				host.EmitLog("唤起 Magpie 失败: "+err.Error(), "err")
				return err
			}
			if includeKey {
				host.EmitLog("已唤起 Magpie 导入弹窗，请在 Magpie 窗口点击确认添加", "ok")
			} else {
				host.EmitLog("已唤起 Magpie 导入弹窗（未携带 KEY，可在 Magpie 内稍后补充）", "ok")
			}
			return nil
		}
		if meta.SupportsProto && strings.TrimSpace(body.Protocol) != "" {
			proto := NormalizePlatformProto(body.Protocol)
			host.UpdateSettings(func(c *coresettings.Settings) {
				if c.PlatformProtos == nil {
					c.PlatformProtos = map[string]string{}
				}
				c.PlatformProtos[meta.ID] = proto
			})
		}
		SetPlatformMode(meta.ID, "gateway")
		entry, hasKey := ResolvePlatformKeyEntry(meta.ID)
		if !hasKey || strings.TrimSpace(entry.Key) == "" {
			msg := meta.Name + ": 请先添加或绑定 sk-... KEY"
			host.EmitLog(msg, "err")
			return errors.New(msg)
		}
		if !textutil.IsRunningUnderGoTest() && !body.Sync {
			host.RefreshNodes()
		}
		ep := host.EndpointForKey(entry)
		host.EmitLog(fmt.Sprintf("正在为 %s 写入 OHLAO 配置（节点 %s）…", meta.Name, cleanHostForDetail(ep)), "dim")
		var models []string
		if !body.Sync && shouldFetchGatewayModelsNow(meta.ID, ep) {
			models = FetchGatewayModels(ep, entry.Key)
			host.EmitLog(fmt.Sprintf("已获取 %d 个可用模型", len(models)), "dim")
		}
		if err := ApplyNonAGPlatform(meta.ID, ep, entry.Key, entry.Label, PlatformProto(meta.ID), models); err != nil {
			host.EmitLog(meta.Name+" 配置写入失败: "+err.Error(), "err")
			return err
		}
		if meta.ID == "cherry" {
			host.EmitLog("已唤起 Cherry Studio 一键导入弹窗，请在 Cherry Studio 窗口确认保存", "ok")
			return nil
		}
		host.EmitLog(meta.Name+" 已接入 OHLAO（原配置已安全备份为 .bak-ohlao）", "ok")
		return nil
	}

	w.Header().Set("content-type", "application/json; charset=utf-8")
	if body.Sync {
		if err := runApply(); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "synced": true})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() { _ = runApply() }()
}

func HandlePlatformRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
		Sync     bool   `json:"sync"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := FindPlatformMeta(body.Platform)
	if !ok {
		http.Error(w, "unknown platform", http.StatusBadRequest)
		return
	}
	runRestore := func() error {
		defer host.EmitDone()
		SetPlatformMode(meta.ID, "official")
		if meta.ID == "antigravity" {
			dir := host.ResolveAGDir()
			if dir == "" {
				host.EmitLog("未检测到 Antigravity 客户端", "err")
				return errors.New("未检测到 Antigravity 客户端")
			}
			changed, err := host.DisableGatewayForOfficial(dir)
			if err != nil {
				host.EmitLog("还原 Antigravity 官方启动文件失败: "+err.Error(), "err")
				return err
			}
			if changed {
				host.EmitLog("Antigravity 已无损还原官方启动文件（KEY 与插件已保留）", "ok")
			} else {
				host.EmitLog("Antigravity 已处于官方模式", "dim")
			}
			return nil
		}
		if err := RestoreNonAGPlatform(meta.ID); err != nil {
			host.EmitLog(meta.Name+" 还原官方配置失败: "+err.Error(), "err")
			return err
		}
		host.EmitLog(meta.Name+" 已无损切回官方配置（已保留保存的 KEY）", "ok")
		return nil
	}

	w.Header().Set("content-type", "application/json; charset=utf-8")
	if body.Sync {
		if err := runRestore(); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "synced": true})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() { _ = runRestore() }()
}

func HandlePlatformTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
		KeyID    string `json:"keyId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	res := testPlatformConnectivityWithKey(body.Platform, body.KeyID)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(res)
}

func HandlePlatformSyncAll(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IncludeUnconfigured bool `json:"includeUnconfigured"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body)
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer host.EmitDone()
		host.RefreshNodes()
		ep := host.ActiveEndpoint()
		host.EmitLog("开始同步全部已接入端至节点 "+cleanHostForDetail(ep)+"…", "dim")
		synced := 0
		modelCache := map[string][]string{}
		for _, meta := range PlatformRegistry {
			if PlatformMode(meta.ID) != "gateway" {
				continue
			}
			conf, _, _ := DetectPlatformConfigured(meta.ID)
			if !conf {
				if !body.IncludeUnconfigured {
					continue
				}
				inst := (meta.ID == "antigravity" && host.ResolveAGDir() != "") || (meta.ID != "antigravity" && DetectPlatformInstalled(meta.ID))
				if !inst {
					continue
				}
			}
			entry, hasKey := ResolvePlatformKeyEntry(meta.ID)
			if !hasKey || strings.TrimSpace(entry.Key) == "" {
				host.EmitLog("跳过 "+meta.Name+"：未绑定有效 KEY", "dim")
				continue
			}
			epForEntry := host.EndpointForKey(entry)
			if meta.ID == "antigravity" {
				dir := host.ResolveAGDir()
				if dir != "" {
					if _, err := host.ApplyShim(dir); err != nil {
						host.EmitLog("Antigravity 垫片写入失败: "+err.Error(), "err")
						continue
					}
					if _, err := host.WriteGatewayConfig(dir, epForEntry, entry.Key); err != nil {
						host.EmitLog("Antigravity 同步失败: "+err.Error(), "err")
					} else {
						_ = host.ProtectAutoUpdate(dir)
						synced++
					}
				}
				continue
			}
			if meta.ID == "magpie" {
				if FindMagpieCLI() == "" {
					host.EmitLog("跳过 Magpie：未检测到 CLI，请切至 Magpie 页点击「一键加入」弹窗更新", "dim")
					continue
				}
				if err := ApplyMagpiePlatform(epForEntry, host.ActiveRegister(), entry.Key, "cli", true); err != nil {
					host.EmitLog("Magpie 同步失败: "+err.Error(), "err")
				} else {
					host.EmitLog("Magpie 节点同步完成", "ok")
					synced++
				}
				continue
			}
			if meta.ID == "cherry" {
				host.EmitLog("跳过 Cherry Studio：请切至 Cherry Studio 卡片点击「一键接入」弹窗更新", "dim")
				continue
			}
			var models []string
			if shouldFetchGatewayModelsNow(meta.ID, epForEntry) {
				cacheKey := epForEntry + "|" + entry.Key
				if cached, ok := modelCache[cacheKey]; ok {
					models = cached
				} else {
					models = FetchGatewayModels(epForEntry, entry.Key)
					modelCache[cacheKey] = models
				}
			}
			if err := ApplyNonAGPlatform(meta.ID, epForEntry, entry.Key, entry.Label, PlatformProto(meta.ID), models); err != nil {
				host.EmitLog(meta.Name+" 同步失败: "+err.Error(), "err")
			} else {
				host.EmitLog(meta.Name+" 节点同步完成", "ok")
				synced++
			}
		}
		if synced == 0 {
			host.EmitLog("暂无需要同步的已接入平台", "dim")
		} else {
			host.EmitLog(fmt.Sprintf("已同步 %d 个已接入平台", synced), "ok")
		}
	}()
}

type ApplyInstalledItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

type ApplyMissingGroupItem struct {
	ID                 string `json:"id"`
	Platform           string `json:"platform"`
	Name               string `json:"name"`
	RequiredGroup      string `json:"requiredGroup"`
	RequiredGroupLabel string `json:"requiredGroupLabel"`
	Reason             string `json:"reason"`
}

// POST /api/platform/apply-installed
// 严格按 sub2api 协议分组匹配，批量接入本机已安装的 AI 客户端（严禁跨组强写不匹配的客户端！）。
func HandlePlatformApplyInstalled(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Targets      []string `json:"targets"`
		KeyID        string   `json:"keyId"`
		ForceGateway bool     `json:"forceGateway"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req); err != nil && err != io.EOF {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
			return
		}
	}

	// 1. 快照本地凭证池与显式平台绑定
	s := host.SettingsSnapshot()
	keysCopy := s.Keys
	curID := strings.TrimSpace(s.CurrentID)
	legacyKey := strings.TrimSpace(s.Key)
	boundCopy := make(map[string]string, len(s.PlatformKeys))
	for k, v := range s.PlatformKeys {
		boundCopy[k] = strings.TrimSpace(v)
	}

	validKeys := make([]coresettings.KeyEntry, 0, len(keysCopy))
	keyByID := make(map[string]coresettings.KeyEntry, len(keysCopy))
	for _, k := range keysCopy {
		if strings.TrimSpace(k.Key) == "" {
			continue
		}
		validKeys = append(validKeys, k)
		keyByID[k.ID] = k
	}
	if len(validKeys) == 0 && legacyKey == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请先登录账号或粘贴至少一个 OHLAO KEY"})
		return
	}

	explicitKeyID := strings.TrimSpace(req.KeyID)
	var explicitEntry coresettings.KeyEntry
	if explicitKeyID != "" {
		k, ok := keyByID[explicitKeyID]
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "指定的 KEY 不存在或无效"})
			return
		}
		explicitEntry = k
		if curID == "" {
			host.UpdateSettings(func(c *coresettings.Settings) {
				if strings.TrimSpace(c.CurrentID) == "" {
					c.CurrentID = explicitEntry.ID
				}
			})
			host.SaveSettings()
		}
	}

	// 2. 筛选目标平台
	var candidates []PlatformMeta
	if len(req.Targets) > 0 {
		seen := map[string]bool{}
		for _, rawID := range req.Targets {
			norm := NormalizePlatformAlias(rawID)
			if norm == "" || seen[norm] {
				continue
			}
			meta, ok := FindPlatformMeta(norm)
			if !ok {
				continue
			}
			seen[norm] = true
			candidates = append(candidates, meta)
		}
	} else {
		for _, meta := range PlatformRegistry {
			installed := (meta.ID == "antigravity" && host.ResolveAGDir() != "") || (meta.ID != "antigravity" && DetectPlatformInstalled(meta.ID))
			if installed {
				candidates = append(candidates, meta)
			}
		}
	}

	isSingleExplicitTarget := len(req.Targets) == 1 && len(candidates) == 1

	// findMatchingGroupKey 仅返回 GroupPlatform 严格等于 reqGroup 的 KEY（优先默认选中 KEY）
	findMatchingGroupKey := func(reqGroup string) (coresettings.KeyEntry, bool) {
		want := NormalizeSub2APIGroupPlatform(reqGroup)
		if want == "" || want == "multi" {
			return coresettings.KeyEntry{}, false
		}
		if curID != "" {
			if k, ok := keyByID[curID]; ok && NormalizeSub2APIGroupPlatform(k.GroupPlatform) == want {
				return k, true
			}
		}
		for _, k := range validKeys {
			if NormalizeSub2APIGroupPlatform(k.GroupPlatform) == want {
				return k, true
			}
		}
		return coresettings.KeyEntry{}, false
	}

	// resolveKeyForTarget 严格执行 sub2api 分组隔离，严禁跨组强写或无标签盲目广播
	resolveKeyForTarget := func(meta PlatformMeta, reqGroup, reqGroupLabel string) (entry coresettings.KeyEntry, ok bool, missingReason string) {
		if explicitKeyID != "" {
			kGrp := NormalizeSub2APIGroupPlatform(explicitEntry.GroupPlatform)
			if kGrp != "" && reqGroup != "multi" && kGrp != reqGroup {
				return coresettings.KeyEntry{}, false, fmt.Sprintf("所选 KEY 属于 %s，无法写入需要 %s 的 %s", requiredGroupLabel(kGrp), reqGroupLabel, meta.Name)
			}
			if kGrp == "" && !isSingleExplicitTarget && boundCopy[meta.ID] != explicitEntry.ID {
				return coresettings.KeyEntry{}, false, fmt.Sprintf("未标记分组的手动 KEY 不可跨端批量写入，请先为 %s 绑定 %s KEY", meta.Name, reqGroupLabel)
			}
			return explicitEntry, true, ""
		}

		// 优先检查该平台已显式绑定的 KEY
		if bid := boundCopy[meta.ID]; bid != "" {
			if bk, existsKey := keyByID[bid]; existsKey {
				bGrp := NormalizeSub2APIGroupPlatform(bk.GroupPlatform)
				if bGrp != "" && reqGroup != "multi" && bGrp != reqGroup {
					return coresettings.KeyEntry{}, false, fmt.Sprintf("已绑定 KEY 属于 %s，与 %s 所需的 %s 冲突", requiredGroupLabel(bGrp), meta.Name, reqGroupLabel)
				}
				return bk, true, ""
			}
		}

		// 未显式绑定时：仅自动匹配 GroupPlatform 严格一致的 KEY
		if reqGroup == "multi" {
			if isSingleExplicitTarget {
				if def, has := ResolvePlatformKeyEntry(meta.ID); has && strings.TrimSpace(def.Key) != "" {
					return def, true, ""
				}
			}
			return coresettings.KeyEntry{}, false, "多协议端请先在配置抽屉中绑定对应分组 KEY"
		}

		if matched, found := findMatchingGroupKey(reqGroup); found {
			return matched, true, ""
		}

		// 单端显式调用且存在无分组标签手动 KEY 时允许使用；批量同步严禁盲目广播
		if isSingleExplicitTarget {
			if def, has := ResolvePlatformKeyEntry(meta.ID); has && strings.TrimSpace(def.Key) != "" {
				dGrp := NormalizeSub2APIGroupPlatform(def.GroupPlatform)
				if dGrp == "" || dGrp == reqGroup {
					return def, true, ""
				}
			}
		}
		return coresettings.KeyEntry{}, false, "未绑定 " + reqGroupLabel + " KEY"
	}

	// 3. 刷新优选节点并按 KEY 缓存模型列表，批量无损写入
	if !textutil.IsRunningUnderGoTest() {
		host.RefreshNodes()
	}
	ep := host.ActiveEndpoint()
	regURL := host.ActiveRegister()
	modelCache := map[string][]string{}

	applied := make([]ApplyInstalledItem, 0, len(candidates))
	missingGroup := make([]ApplyMissingGroupItem, 0)
	manualNeeded := make([]ApplyInstalledItem, 0)
	failed := make([]ApplyInstalledItem, 0)
	skipped := make([]ApplyInstalledItem, 0)

	for _, meta := range candidates {
		if PlatformMode(meta.ID) == "official" {
			if !req.ForceGateway {
				skipped = append(skipped, ApplyInstalledItem{
					ID:     meta.ID,
					Name:   meta.Name,
					Reason: "当前为官方账号模式",
				})
				continue
			}
			SetPlatformMode(meta.ID, "gateway")
		}

		reqGroup, reqGroupLabel := RequiredGroupForPlatform(meta)
		entry, okKey, missingReason := resolveKeyForTarget(meta, reqGroup, reqGroupLabel)
		if !okKey {
			missingGroup = append(missingGroup, ApplyMissingGroupItem{
				ID:                 meta.ID,
				Platform:           meta.ID,
				Name:               meta.Name,
				RequiredGroup:      reqGroup,
				RequiredGroupLabel: reqGroupLabel,
				Reason:             missingReason,
			})
			continue
		}

		epForEntry := host.EndpointForKey(entry)
		switch meta.ID {
		case "antigravity":
			dir := host.ResolveAGDir()
			if dir == "" {
				skipped = append(skipped, ApplyInstalledItem{
					ID:     meta.ID,
					Name:   meta.Name,
					Reason: "未检测到 Antigravity 安装目录",
				})
				continue
			}
			if _, err := host.ApplyShim(dir); err != nil {
				failed = append(failed, ApplyInstalledItem{ID: meta.ID, Name: meta.Name, Error: "垫片写入失败: " + err.Error()})
				continue
			}
			if _, err := host.WriteGatewayConfig(dir, epForEntry, entry.Key); err != nil {
				failed = append(failed, ApplyInstalledItem{ID: meta.ID, Name: meta.Name, Error: "通道配置写入失败: " + err.Error()})
				continue
			}
			_ = host.ProtectAutoUpdate(dir)
			applied = append(applied, ApplyInstalledItem{ID: meta.ID, Name: meta.Name})

		case "magpie":
			if FindMagpieCLI() == "" {
				manualNeeded = append(manualNeeded, ApplyInstalledItem{
					ID:     meta.ID,
					Name:   meta.Name,
					Reason: "未检测到 Magpie CLI，请在卡片点击「接入」唤起弹窗确认",
				})
				continue
			}
			if err := ApplyMagpiePlatform(epForEntry, regURL, entry.Key, "cli", true); err != nil {
				failed = append(failed, ApplyInstalledItem{ID: meta.ID, Name: meta.Name, Error: err.Error()})
				continue
			}
			applied = append(applied, ApplyInstalledItem{ID: meta.ID, Name: meta.Name})

		case "cherry":
			manualNeeded = append(manualNeeded, ApplyInstalledItem{
				ID:     meta.ID,
				Name:   meta.Name,
				Reason: "请在 Cherry Studio 卡片点击「接入」唤起弹窗确认",
			})

		default:
			var models []string
			if shouldFetchGatewayModelsNow(meta.ID, epForEntry) {
				cacheKey := epForEntry + "|" + entry.Key
				if cached, ok := modelCache[cacheKey]; ok {
					models = cached
				} else {
					models = FetchGatewayModels(epForEntry, entry.Key)
					modelCache[cacheKey] = models
				}
			}
			if err := ApplyNonAGPlatform(meta.ID, epForEntry, entry.Key, entry.Label, PlatformProto(meta.ID), models); err != nil {
				failed = append(failed, ApplyInstalledItem{ID: meta.ID, Name: meta.Name, Error: err.Error()})
				continue
			}
			applied = append(applied, ApplyInstalledItem{ID: meta.ID, Name: meta.Name})
		}
	}

	if len(applied) > 0 {
		names := make([]string, 0, len(applied))
		for _, it := range applied {
			names = append(names, it.Name)
		}
		msg := fmt.Sprintf("按分组同步完成：已接入 %d 端（%s）· 节点 %s", len(applied), strings.Join(names, "、"), cleanHostForDetail(ep))
		if len(missingGroup) > 0 {
			msg += fmt.Sprintf("；另有 %d 端缺少对应分组 KEY 已跳过", len(missingGroup))
		}
		host.EmitLog(msg, "ok")
	} else if len(missingGroup) > 0 {
		host.EmitLog(fmt.Sprintf("未执行写入：%d 端缺少匹配的 sub2api 分组 KEY，请先为对应分组配置 KEY", len(missingGroup)), "dim")
	} else if len(manualNeeded) > 0 {
		host.EmitLog(fmt.Sprintf("按分组同步提示：%d 端需在卡片弹窗确认", len(manualNeeded)), "dim")
	} else if len(failed) > 0 {
		host.EmitLog(fmt.Sprintf("按分组同步部分失败：%d 端写入出错", len(failed)), "err")
	} else {
		host.EmitLog("按分组同步：当前无待写入的已安装平台", "dim")
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":           len(failed) == 0,
		"endpoint":     ep,
		"applied":      applied,
		"missingGroup": missingGroup,
		"manualNeeded": manualNeeded,
		"failed":       failed,
		"skipped":      skipped,
	})
}

func resolvePlatformOpenDir(id string) (string, error) {
	meta, ok := FindPlatformMeta(id)
	if !ok {
		return "", fmt.Errorf("unknown platform")
	}
	p := PlatformConfigPrimaryPath(meta.ID)
	if p == "" {
		return "", fmt.Errorf("未检测到安装或配置目录")
	}
	dir := filepath.Dir(p)
	if meta.ID == "antigravity" {
		if d := host.ResolveAGDir(); d != "" {
			dir, _, _ = host.AntigravityLSPaths(d)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func HandlePlatformOpenConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	dir, err := resolvePlatformOpenDir(body.Platform)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	host.OpenFolder(dir)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "dir": dir})
}
