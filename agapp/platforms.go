package main

import (
	"bytes"
	"encoding/json"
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
	"time"
)

var (
	openURIFunc = shellExecuteOpenURI
)

type platformMeta struct {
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

func normalizeSub2APIGroupPlatform(raw string) string {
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
	switch normalizeSub2APIGroupPlatform(group) {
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

func requiredGroupForPlatform(meta platformMeta) (group, label string) {
	if g := normalizeSub2APIGroupPlatform(meta.RequiredGroup); g != "" {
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

var platformRegistry = []platformMeta{
	{
		ID:              "nisoo",
		Name:            "Nisoo · 阿栖",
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

type platformState struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Group              string            `json:"group"`
	CategoryLabel      string            `json:"categoryLabel"`
	RequiredGroup      string            `json:"requiredGroup"`
	RequiredGroupLabel string            `json:"requiredGroupLabel"`
	BeginnerBadge      string            `json:"beginnerBadge,omitempty"`
	PlainIntro       string            `json:"plainIntro"`
	ShortDesc        string            `json:"shortDesc"`
	OfficialURL      string            `json:"officialUrl"`
	DesktopURL       string            `json:"desktopUrl,omitempty"`
	Installed        bool              `json:"installed"`
	Configured       bool              `json:"configured"`
	HasBackup        bool              `json:"hasBackup"`
	Mode             string            `json:"mode"`
	KeyID            string            `json:"keyId"`
	EffectiveKeyID   string            `json:"effectiveKeyId"`
	EffectiveKeyMask string            `json:"effectiveKeyMask"`
	Protocol         string            `json:"protocol"`
	SupportsProto    bool              `json:"supportsProto"`
	DefaultModel     string            `json:"defaultModel"`
	ClaudeSlots      map[string]string `json:"claudeSlots,omitempty"`
	ConfigPath       string            `json:"configPath"`
	ExecutablePath   string            `json:"executablePath,omitempty"`
	InstallHint      string            `json:"installHint"`
	Detail           string            `json:"detail"`
	HasCLI           bool              `json:"hasCli"`
	CanAutoInstall   bool              `json:"canAutoInstall"`
	CanDirectLaunch  bool              `json:"canDirectLaunch"`
}

func findPlatformMeta(id string) (platformMeta, bool) {
	id = normalizePlatformAlias(id)
	for _, m := range platformRegistry {
		if m.ID == id {
			return m, true
		}
	}
	return platformMeta{}, false
}

func findKeyByID(id string) (keyEntry, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return keyEntry{}, false
	}
	setMu.Lock()
	defer setMu.Unlock()
	for _, k := range cfg.Keys {
		if k.ID == id {
			return k, true
		}
	}
	return keyEntry{}, false
}

func resolvePlatformKeyEntry(platformID string) (keyEntry, bool) {
	platformID = strings.ToLower(strings.TrimSpace(platformID))
	setMu.Lock()
	boundID := ""
	if cfg.PlatformKeys != nil {
		boundID = strings.TrimSpace(cfg.PlatformKeys[platformID])
	}
	curID := strings.TrimSpace(cfg.CurrentID)
	keysCopy := append([]keyEntry(nil), cfg.Keys...)
	legacyKey := strings.TrimSpace(cfg.Key)
	setMu.Unlock()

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
		return keyEntry{ID: "legacy", Key: legacyKey}, true
	}
	return keyEntry{}, false
}

func effectiveKeyForPlatform(platformID string) string {
	if k, ok := resolvePlatformKeyEntry(platformID); ok {
		return k.Key
	}
	return ""
}

func platformMode(platformID string) string {
	platformID = strings.ToLower(strings.TrimSpace(platformID))
	if platformID == "antigravity" {
		return activeMode()
	}
	setMu.Lock()
	m := ""
	if cfg.PlatformModes != nil {
		m = strings.TrimSpace(cfg.PlatformModes[platformID])
	}
	setMu.Unlock()
	if strings.EqualFold(m, "official") {
		return "official"
	}
	return "gateway"
}

func setPlatformMode(platformID, mode string) {
	platformID = strings.ToLower(strings.TrimSpace(platformID))
	next := "gateway"
	if strings.EqualFold(strings.TrimSpace(mode), "official") {
		next = "official"
	}
	setMu.Lock()
	if platformID == "antigravity" {
		cfg.Mode = next
	}
	if cfg.PlatformModes == nil {
		cfg.PlatformModes = map[string]string{}
	}
	cfg.PlatformModes[platformID] = next
	setMu.Unlock()
	saveSettings()
}

func normalizePlatformProto(raw string) string {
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

func platformProto(platformID string) string {
	platformID = strings.ToLower(strings.TrimSpace(platformID))
	meta, ok := findPlatformMeta(platformID)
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
	setMu.Lock()
	p := ""
	if cfg.PlatformProtos != nil {
		p = strings.TrimSpace(cfg.PlatformProtos[platformID])
	}
	setMu.Unlock()
	if p == "" {
		if meta.DefaultProto != "" {
			return meta.DefaultProto
		}
		return "all"
	}
	return normalizePlatformProto(p)
}

func platformDefaultModel(platformID string) string {
	platformID = strings.ToLower(strings.TrimSpace(platformID))
	setMu.Lock()
	defer setMu.Unlock()
	if cfg.PlatformModels == nil {
		return ""
	}
	return strings.TrimSpace(cfg.PlatformModels[platformID])
}

func claudeSlotsSnapshot() map[string]string {
	setMu.Lock()
	defer setMu.Unlock()
	out := map[string]string{}
	for _, k := range []string{"opus", "sonnet", "haiku", "smallFast"} {
		if cfg.ClaudeSlots != nil {
			if v := strings.TrimSpace(cfg.ClaudeSlots[k]); v != "" {
				out[k] = v
			}
		}
	}
	return out
}

var (
	ohlaoOpenCodeKeys = []string{"ohlao", "ohlao-anthropic", "ohlao-openai", "ohlao-gemini", "ohlao-compat"}
	ohlaoPiKeys       = []string{"ohlao", "ohlao-claude", "ohlao-openai", "ohlao-gemini", "ohlao-chat"}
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

// ---------- 路径解析 ----------

func claudeSettingsPath() string {
	return filepath.Join(homeDir(), ".claude", "settings.json")
}

func codexHomeDir() string {
	if d := strings.TrimSpace(os.Getenv("CODEX_HOME")); d != "" {
		return d
	}
	return filepath.Join(homeDir(), ".codex")
}

func geminiDir() string {
	return filepath.Join(homeDir(), ".gemini")
}

func opencodeConfigPath() string {
	return filepath.Join(homeDir(), ".config", "opencode", "opencode.json")
}

func dshHomeDir() string {
	if d := strings.TrimSpace(os.Getenv("DSH_HOME")); d != "" {
		return d
	}
	return filepath.Join(homeDir(), ".dsh")
}

func magpieProvidersPath() string {
	return filepath.Join(homeDir(), ".config", "magpie", "providers.json")
}

func piAgentDir() string {
	if d := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_DIR")); d != "" {
		return d
	}
	return filepath.Join(homeDir(), ".pi", "agent")
}

func platformConfigPrimaryPath(id string) string {
	switch id {
	case "nisoo":
		return nisooProviderConfigPath()
	case "cherry":
		return cherryMarkerPath()
	case "chatbox":
		return chatboxConfigPath()
	case "antigravity":
		if d := resolveDir(); d != "" {
			bin, _, _ := antigravityLSPaths(d)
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

func findMagpieCLI() string {
	if custom := strings.TrimSpace(os.Getenv("AG_MAGPIE_BIN")); custom != "" {
		if exists(custom) {
			return custom
		}
	}
	for _, n := range []string{"magpie.com", "magpie.exe", "magpie"} {
		if p, err := exec.LookPath(n); err == nil && p != "" {
			return p
		}
	}
	for _, c := range extraMagpieCandidates() {
		if exists(c) {
			return c
		}
	}
	return ""
}

func detectPlatformInstalled(id string) bool {
	switch id {
	case "nisoo":
		return detectNisooInstalled()
	case "cherry":
		return detectCherryInstalled()
	case "chatbox":
		return detectChatboxInstalled()
	case "antigravity":
		return resolveDir() != ""
	case "claude":
		return DetectPlatformExecutable("claude") != "" || exists(filepath.Dir(claudeSettingsPath())) || exists(filepath.Join(homeDir(), ".claude.json"))
	case "codex":
		return DetectPlatformExecutable("codex") != "" || exists(codexHomeDir()) || (platformLocalAppDir("Codex") != "" && exists(platformLocalAppDir("Codex")))
	case "gemini":
		return DetectPlatformExecutable("gemini") != "" || exists(filepath.Join(geminiDir(), "settings.json")) || exists(filepath.Join(geminiDir(), ".env"))
	case "opencode":
		return DetectPlatformExecutable("opencode") != "" || exists(filepath.Dir(opencodeConfigPath())) || (platformLocalAppDir("ai.opencode.desktop") != "" && exists(platformLocalAppDir("ai.opencode.desktop")))
	case "magpie":
		return DetectPlatformExecutable("magpie") != "" || exists(filepath.Dir(magpieProvidersPath())) || (platformLocalAppDir("magpie") != "" && exists(platformLocalAppDir("magpie"))) || exists("/Applications/Magpie.app")
	case "pi":
		return DetectPlatformExecutable("pi") != "" || exists(filepath.Join(homeDir(), ".pi")) || exists(piAgentDir())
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
	default:
		return false
	}
}

func detectPlatformConfigured(id string) (configured bool, hasBak bool, detail string) {
	switch id {
	case "nisoo":
		return detectNisooConfigured()
	case "cherry":
		return detectCherryConfigured()
	case "chatbox":
		return detectChatboxConfigured()
	case "antigravity":
		dir := resolveDir()
		if dir == "" {
			return false, false, "未检测到 Antigravity 客户端"
		}
		bin, _, orig := antigravityLSPaths(dir)
		gwFile := filepath.Join(bin, "ag-gateway.txt")
		hasBak = exists(orig)
		if exists(gwFile) && hasBak {
			return true, true, "垫片与加密网关已就绪"
		}
		if activeMode() == "official" {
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
				if strings.TrimSpace(u) != "" && strings.TrimSpace(tok) != "" && isOHLAOURL(u) {
					return true, hasBak, "已写入 " + cleanHostForDetail(u)
				}
			}
		}
		return false, hasBak, "未接入 OHLAO"

	case "codex":
		tomlPath := filepath.Join(codexHomeDir(), "config.toml")
		authPath := filepath.Join(codexHomeDir(), "auth.json")
		hasBak = hasBackup(tomlPath) || hasBackup(authPath)
		raw := readFileString(tomlPath)
		if strings.Contains(raw, "[model_providers.ohlao]") && hasTopLevelModelProvider(raw, "ohlao") {
			return true, hasBak, "已配置 model_provider=ohlao"
		}
		return false, hasBak, "未接入 OHLAO"

	case "gemini":
		envPath := filepath.Join(geminiDir(), ".env")
		setPath := filepath.Join(geminiDir(), "settings.json")
		hasBak = hasBackup(envPath) || hasBackup(setPath)
		envMap := parseEnvLines(readFileString(envPath))
		if u := envMap["GOOGLE_GEMINI_BASE_URL"]; u != "" && envMap["GEMINI_API_KEY"] != "" && isOHLAOURL(u) {
			return true, hasBak, "已写入 " + cleanHostForDetail(u)
		}
		return false, hasBak, "未接入 OHLAO"

	case "opencode":
		p := opencodeConfigPath()
		hasBak = hasBackup(p)
		if m, err := readJSONMap(p); err == nil {
			if provs, ok := m["provider"].(map[string]any); ok {
				cnt := 0
				for _, k := range ohlaoOpenCodeKeys {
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
			}
		}
		return false, hasBak, "未接入 OHLAO"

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
				for _, k := range ohlaoPiKeys {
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
	}
	return false, false, ""
}

func isOHLAOURL(u string) bool {
	lu := strings.ToLower(strings.TrimSpace(u))
	if lu == "" {
		return false
	}
	setMu.Lock()
	eps := append([]string{cfg.Endpoint, defaultEndpoint}, cfg.Endpoints...)
	setMu.Unlock()
	for _, ep := range eps {
		ne := strings.ToLower(normalizeGatewayURL(ep))
		if ne != "" && strings.HasPrefix(lu, ne) {
			return true
		}
	}
	return strings.Contains(lu, "ohlao") || strings.HasPrefix(lu, "http://127.0.0.1:") || strings.HasPrefix(lu, "http://localhost:")
}

func cleanHostForDetail(u string) string {
	u = strings.TrimSpace(u)
	u = strings.TrimPrefix(u, "https://")
	u = strings.TrimPrefix(u, "http://")
	return strings.TrimRight(u, "/")
}

func collectPlatformsState() []platformState {
	setMu.Lock()
	boundMap := make(map[string]string, len(cfg.PlatformKeys))
	for k, v := range cfg.PlatformKeys {
		boundMap[k] = v
	}
	setMu.Unlock()

	out := make([]platformState, 0, len(platformRegistry))
	for _, meta := range platformRegistry {
		installed := detectPlatformInstalled(meta.ID)
		configured, hasBak, detail := detectPlatformConfigured(meta.ID)
		effEntry, hasKey := resolvePlatformKeyEntry(meta.ID)
		effMask := ""
		effID := ""
		if hasKey {
			effID = effEntry.ID
			effMask = maskKey(effEntry.Key)
		}
		var cSlots map[string]string
		if meta.ID == "claude" {
			cSlots = claudeSlotsSnapshot()
		}
		reqGrp, reqGrpLabel := requiredGroupForPlatform(meta)
		out = append(out, platformState{
			ID:                 meta.ID,
			Name:               meta.Name,
			Group:              meta.Group,
			CategoryLabel:      meta.CategoryLabel,
			RequiredGroup:      reqGrp,
			RequiredGroupLabel: reqGrpLabel,
			BeginnerBadge:      meta.BeginnerBadge,
			PlainIntro:       meta.PlainIntro,
			ShortDesc:        meta.ShortDesc,
			OfficialURL:      meta.OfficialURL,
			DesktopURL:       meta.DesktopURL,
			Installed:        installed,
			Configured:       configured,
			HasBackup:        hasBak,
			Mode:             platformMode(meta.ID),
			KeyID:            boundMap[meta.ID],
			EffectiveKeyID:   effID,
			EffectiveKeyMask: effMask,
			Protocol:         platformProto(meta.ID),
			SupportsProto:    meta.SupportsProto,
			DefaultModel:     platformDefaultModel(meta.ID),
			ClaudeSlots:      cSlots,
			ConfigPath:       platformConfigPrimaryPath(meta.ID),
			ExecutablePath:   DetectPlatformExecutable(meta.ID),
			InstallHint:      meta.InstallHint,
			Detail:           detail,
			HasCLI:           meta.ID == "magpie" && findMagpieCLI() != "",
			CanAutoInstall:   meta.CanAutoInstall,
			CanDirectLaunch:  meta.CanDirectLaunch,
		})
	}
	return out
}

// ---------- 备份、模型发现与保格式局部合并工具 ----------

func backupPath(p string) string { return p + ".bak-ohlao" }

func hasBackup(p string) bool { return exists(backupPath(p)) }

func backupOnce(p string) error {
	if !exists(p) || hasBackup(p) {
		return nil
	}
	return copyFile(p, backupPath(p))
}

func fetchGatewayModelsStrict(endpoint, apiKey string) ([]string, error) {
	ep := normalizeGatewayURL(endpoint)
	if ep == "" {
		return nil, fmt.Errorf("未配置可用节点")
	}
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("未绑定有效 KEY")
	}
	req, err := http.NewRequest("GET", ep+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接节点超时或不可达")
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

func fetchGatewayModels(endpoint, apiKey string) []string {
	models, err := fetchGatewayModelsStrict(endpoint, apiKey)
	if err != nil || len(models) == 0 {
		return nil
	}
	return models
}

func readJSONMap(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("解析 JSON 失败 (%s): %w", filepath.Base(path), err)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func writeJSONMap(path string, m map[string]any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return err
	}
	return atomicWriteFile(path, buf.Bytes(), 0o600)
}

func ensureSubMap(parent map[string]any, key string) map[string]any {
	if v, ok := parent[key].(map[string]any); ok && v != nil {
		return v
	}
	child := map[string]any{}
	parent[key] = child
	return child
}

// ---------- .env 合并 ----------

func parseEnvLines(raw string) map[string]string {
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
	return atomicWriteFile(path, []byte(body), 0o600)
}

// ---------- Codex TOML 保注释局部编辑器 ----------

var tomlProviderLineRe = regexp.MustCompile(`^(\s*)model_provider\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)
var tomlModelLineRe = regexp.MustCompile(`^(\s*)model\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)
var tomlDisableRespStorageRe = regexp.MustCompile(`^\s*disable_response_storage\s*=`)

func extractTopLevelTOMLField(content string, re *regexp.Regexp) string {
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

func extractTopLevelModelProvider(content string) string {
	return extractTopLevelTOMLField(content, tomlProviderLineRe)
}

func extractTopLevelModel(content string) string {
	return extractTopLevelTOMLField(content, tomlModelLineRe)
}

func hasTopLevelModelProvider(content, target string) bool {
	return extractTopLevelModelProvider(content) == target
}

func patchCodexTOML(content, endpoint, defaultModel, restoreProvider, restoreModel string, remove bool) string {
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
		ep := normalizeGatewayURL(endpoint)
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

func applyNonAGPlatform(id, ep, apiKey, keyLabel, proto string, models []string) error {
	ep = normalizeGatewayURL(ep)
	defModel := platformDefaultModel(id)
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
		slots := claudeSlotsSnapshot()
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
		nextToml := patchCodexTOML(readFileString(tomlPath), ep, defModel, "", "", false)
		return atomicWriteFile(tomlPath, []byte(nextToml), 0o600)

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
		for _, oldK := range ohlaoOpenCodeKeys {
			delete(provs, oldK)
		}
		if len(models) == 0 && defModel != "" {
			models = []string{defModel}
		}
		proto = normalizePlatformProto(proto)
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
		for _, oldK := range ohlaoPiKeys {
			delete(provs, oldK)
		}
		if len(models) == 0 && defModel != "" {
			models = []string{defModel}
		}
		proto = normalizePlatformProto(proto)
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
		return applyDroidPlatform(ep, apiKey, defModel, proto, models)
	case "qwen":
		return applyQwenPlatform(ep, apiKey, defModel, models)
	case "codebuddy":
		return applyCodeBuddyPlatform(ep, apiKey, defModel, models)
	case "kimi":
		return applyKimiPlatform(ep, apiKey, defModel)
	case "aider":
		return applyAiderPlatform(ep, apiKey, defModel)
	}
	return fmt.Errorf("未知平台: %s", id)
}

func buildMagpieImportURL(ep, regURL, apiKey string, includeKey bool) string {
	ep = normalizeGatewayURL(ep)
	reg := strings.TrimRight(strings.TrimSpace(regURL), "/")
	if reg == "" {
		reg = strings.TrimRight(defaultRegisterURL, "/")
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

func applyMagpiePlatform(ep, regURL, apiKey, mode string, includeKey bool) error {
	uri := buildMagpieImportURL(ep, regURL, apiKey, includeKey)
	if strings.EqualFold(strings.TrimSpace(mode), "cli") {
		bin := findMagpieCLI()
		if bin == "" {
			return fmt.Errorf("未检测到 Magpie CLI，请改用「一键加入（唤起弹窗）」或先安装 Magpie")
		}
		out, err := hiddenCmd(bin, "import", "-y", uri).CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(redactSecrets(string(out)))
			if msg != "" {
				return fmt.Errorf("magpie import 执行失败: %s", msg)
			}
			return fmt.Errorf("magpie import 执行失败: %w", err)
		}
		return nil
	}
	return openURIFunc(uri)
}

func restoreNonAGPlatform(id string) error {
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
	case "claude":
		p := claudeSettingsPath()
		if !exists(p) {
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
							if s, _ := v.(string); !isOHLAOURL(s) {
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
			if err := copyFile(backupPath(authPath), authPath); err != nil {
				return err
			}
		} else if exists(authPath) {
			if m, err := readJSONMap(authPath); err == nil {
				delete(m, "auth_mode")
				delete(m, "OPENAI_API_KEY")
				if err := writeJSONMap(authPath, m); err != nil {
					return err
				}
			}
		}
		if exists(tomlPath) {
			restoreProv := ""
			restoreModel := ""
			if hasBackup(tomlPath) {
				bakRaw := readFileString(backupPath(tomlPath))
				restoreProv = extractTopLevelModelProvider(bakRaw)
				restoreModel = extractTopLevelModel(bakRaw)
			}
			next := patchCodexTOML(readFileString(tomlPath), "", "", restoreProv, restoreModel, true)
			return atomicWriteFile(tomlPath, []byte(next), 0o600)
		}
		return nil

	case "gemini":
		dir := geminiDir()
		envPath := filepath.Join(dir, ".env")
		setPath := filepath.Join(dir, "settings.json")
		if exists(envPath) {
			if err := upsertEnvFile(envPath, nil, []string{"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_KEY"}); err != nil {
				return err
			}
		}
		if exists(setPath) {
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
		if !exists(p) {
			return nil
		}
		m, err := readJSONMap(p)
		if err != nil {
			return err
		}
		if provs, ok := m["provider"].(map[string]any); ok {
			for _, k := range ohlaoOpenCodeKeys {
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
		if bin := findMagpieCLI(); bin != "" {
			out, err := hiddenCmd(bin, "provider", "rm", "ohlao").CombinedOutput()
			if err != nil {
				msg := strings.TrimSpace(redactSecrets(string(out)))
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
		if !exists(p) {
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
		if exists(mPath) {
			mm, err := readJSONMap(mPath)
			if err != nil {
				return err
			}
			if provs, ok := mm["providers"].(map[string]any); ok {
				for _, k := range ohlaoPiKeys {
					delete(provs, k)
				}
			}
			if err := writeJSONMap(mPath, mm); err != nil {
				return err
			}
		}
		if exists(sPath) {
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

func restoreExtraPlatformsSilent() {
	for _, meta := range platformRegistry {
		if meta.ID == "antigravity" {
			continue
		}
		if conf, _, _ := detectPlatformConfigured(meta.ID); conf {
			if err := restoreNonAGPlatform(meta.ID); err != nil {
				emit("还原 "+meta.Name+" 配置失败: "+err.Error(), "err")
			} else {
				emit("已还原 "+meta.Name+" 官方配置", "ok")
			}
		}
	}
}

// ---------- 连通性真实探针 ----------

type platformTestResult struct {
	OK         bool   `json:"ok"`
	Platform   string `json:"platform"`
	Endpoint   string `json:"endpoint"`
	StatusCode int    `json:"statusCode"`
	LatencyMs  int64  `json:"latencyMs"`
	ModelCount int    `json:"modelCount"`
	Message    string `json:"message"`
}

func testPlatformConnectivity(id string) platformTestResult {
	meta, ok := findPlatformMeta(id)
	if !ok {
		return platformTestResult{OK: false, Platform: id, Message: "未知平台"}
	}
	entry, hasKey := resolvePlatformKeyEntry(meta.ID)
	ep := normalizeGatewayURL(endpointForKeyEntry(entry))
	k := strings.TrimSpace(entry.Key)
	if !hasKey || k == "" {
		k = effectiveKeyForPlatform(meta.ID)
	}
	if strings.TrimSpace(k) == "" {
		return platformTestResult{OK: false, Platform: meta.ID, Endpoint: ep, Message: "未绑定有效 KEY"}
	}
	if ep == "" {
		return platformTestResult{OK: false, Platform: meta.ID, Message: "未配置可用节点"}
	}
	req, err := http.NewRequest("GET", ep+"/v1/models", nil)
	if err != nil {
		return platformTestResult{OK: false, Platform: meta.ID, Endpoint: ep, Message: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+k)
	if meta.ID == "claude" || platformProto(meta.ID) == "anthropic" {
		req.Header.Set("x-api-key", k)
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	start := time.Now()
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return platformTestResult{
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
			Data []any `json:"data"`
		}
		cnt := 0
		if json.Unmarshal(raw, &parsed) == nil {
			cnt = len(parsed.Data)
		}
		return platformTestResult{
			OK:         true,
			Platform:   meta.ID,
			Endpoint:   ep,
			StatusCode: 200,
			LatencyMs:  ms,
			ModelCount: cnt,
			Message:    fmt.Sprintf("连通正常 · %d 个模型 · %dms", cnt, ms),
		}
	case 401:
		return platformTestResult{
			OK:         false,
			Platform:   meta.ID,
			Endpoint:   ep,
			StatusCode: 401,
			LatencyMs:  ms,
			Message:    "KEY 无效或已失效 (401)",
		}
	case 403:
		return platformTestResult{
			OK:         false,
			Platform:   meta.ID,
			Endpoint:   ep,
			StatusCode: 403,
			LatencyMs:  ms,
			Message:    "余额不足或分组权限受限 (403)",
		}
	default:
		return platformTestResult{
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

func apiPlatforms(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"platforms": collectPlatformsState()})
}

func apiPlatformActive(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := findPlatformMeta(body.Platform)
	if !ok {
		http.Error(w, "unknown platform", http.StatusBadRequest)
		return
	}
	setMu.Lock()
	cfg.ActivePlatform = meta.ID
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "platform": meta.ID})
}

func apiPlatformOrder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Order []string `json:"order"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	seen := map[string]bool{}
	clean := make([]string, 0, len(body.Order))
	for _, raw := range body.Order {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id == "" || seen[id] {
			continue
		}
		meta, ok := findPlatformMeta(id)
		if !ok {
			continue
		}
		seen[meta.ID] = true
		clean = append(clean, meta.ID)
		if len(clean) >= 64 {
			break
		}
	}
	setMu.Lock()
	cfg.PlatformOrder = clean
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "order": clean})
}

func apiPlatformBindKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
		KeyID    string `json:"keyId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := findPlatformMeta(body.Platform)
	if !ok {
		http.Error(w, "unknown platform", http.StatusBadRequest)
		return
	}
	kid := strings.TrimSpace(body.KeyID)
	if kid != "" {
		if _, found := findKeyByID(kid); !found {
			http.Error(w, "key not found", http.StatusBadRequest)
			return
		}
	}
	setMu.Lock()
	if cfg.PlatformKeys == nil {
		cfg.PlatformKeys = map[string]string{}
	}
	if kid == "" {
		delete(cfg.PlatformKeys, meta.ID)
	} else {
		cfg.PlatformKeys[meta.ID] = kid
	}
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "platform": meta.ID, "keyId": kid})
}

func apiPlatformProto(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
		Protocol string `json:"protocol"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := findPlatformMeta(body.Platform)
	if !ok || !meta.SupportsProto {
		http.Error(w, "platform does not support protocol toggle", http.StatusBadRequest)
		return
	}
	proto := normalizePlatformProto(body.Protocol)
	setMu.Lock()
	if cfg.PlatformProtos == nil {
		cfg.PlatformProtos = map[string]string{}
	}
	cfg.PlatformProtos[meta.ID] = proto
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "platform": meta.ID, "protocol": proto})
}

func apiPlatformModels(w http.ResponseWriter, r *http.Request) {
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
	meta, ok := findPlatformMeta(pid)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "models": []string{}, "error": "unknown platform"})
		return
	}
	var ep string
	if rawBase := strings.TrimSpace(body.BaseURL); rawBase != "" {
		if isOfficialOhlaoNodeURL(rawBase) {
			ep = normalizeGatewayURL(rawBase)
		} else {
			normBase, err := validateCustomSub2APISiteURL(rawBase)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "models": []string{}, "error": err.Error()})
				return
			}
			ep = normalizeGatewayURL(normBase)
		}
	}
	k := strings.TrimSpace(body.Key)
	if keyID := strings.TrimSpace(body.KeyID); keyID != "" {
		if entry, found := findKeyByID(keyID); found {
			if k == "" {
				k = strings.TrimSpace(entry.Key)
			}
			if ep == "" {
				ep = endpointForKeyEntry(entry)
			}
		}
	}
	if k == "" || ep == "" {
		entry, hasKey := resolvePlatformKeyEntry(meta.ID)
		if k == "" {
			if hasKey {
				k = strings.TrimSpace(entry.Key)
			} else {
				k = effectiveKeyForPlatform(meta.ID)
			}
		}
		if ep == "" {
			ep = endpointForKeyEntry(entry)
		}
	}
	models, err := fetchGatewayModelsStrict(ep, k)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "models": []string{}, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "models": models})
}

func apiPlatformModelConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform     string            `json:"platform"`
		DefaultModel string            `json:"defaultModel"`
		ClaudeSlots  map[string]string `json:"claudeSlots"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := findPlatformMeta(body.Platform)
	if !ok {
		http.Error(w, "unknown platform", http.StatusBadRequest)
		return
	}
	setMu.Lock()
	if cfg.PlatformModels == nil {
		cfg.PlatformModels = map[string]string{}
	}
	dm := strings.TrimSpace(body.DefaultModel)
	if dm == "" {
		delete(cfg.PlatformModels, meta.ID)
	} else {
		cfg.PlatformModels[meta.ID] = dm
	}
	if meta.ID == "claude" && body.ClaudeSlots != nil {
		if cfg.ClaudeSlots == nil {
			cfg.ClaudeSlots = map[string]string{}
		}
		for _, slot := range []string{"opus", "sonnet", "haiku", "smallFast"} {
			v := strings.TrimSpace(body.ClaudeSlots[slot])
			if v == "" {
				delete(cfg.ClaudeSlots, slot)
			} else {
				cfg.ClaudeSlots[slot] = v
			}
		}
	}
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "platform": meta.ID, "defaultModel": dm})
}

func apiPlatformApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform   string `json:"platform"`
		KeyID      string `json:"keyId"`
		Protocol   string `json:"protocol"`
		MagpieMode string `json:"magpieMode"`
		IncludeKey *bool  `json:"includeKey"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := findPlatformMeta(body.Platform)
	if !ok {
		http.Error(w, "unknown platform", http.StatusBadRequest)
		return
	}
	if keyID := strings.TrimSpace(body.KeyID); keyID != "" {
		entry, found := findKeyByID(keyID)
		if !found {
			w.Header().Set("content-type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "指定的 KEY 不存在"})
			return
		}
		setMu.Lock()
		if cfg.PlatformKeys == nil {
			cfg.PlatformKeys = map[string]string{}
		}
		cfg.PlatformKeys[meta.ID] = entry.ID
		syncKeyEntryToPlatformLocked(meta.ID, entry)
		setMu.Unlock()
		saveSettings()
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer emitDone()
		if meta.ID == "antigravity" {
			setPlatformMode("antigravity", "gateway")
			runAll()
			return
		}
		if meta.ID == "magpie" {
			setPlatformMode("magpie", "gateway")
			includeKey := body.IncludeKey == nil || *body.IncludeKey
			entry, hasKey := resolvePlatformKeyEntry("magpie")
			if includeKey && (!hasKey || strings.TrimSpace(entry.Key) == "") {
				emit("Magpie: 请先添加或绑定 sk-... KEY，或点击「先导入（稍后贴 Key）」", "err")
				return
			}
			refreshNodes()
			ep := endpointForKeyEntry(entry)
			mode := strings.TrimSpace(body.MagpieMode)
			if mode == "" {
				mode = "deeplink"
			}
			if mode == "cli" {
				emit("正在通过 Magpie CLI 静默导入 OHLAO（节点 "+cleanHostForDetail(ep)+"）…", "dim")
				if err := applyMagpiePlatform(ep, activeRegister(), entry.Key, "cli", includeKey); err != nil {
					emit("Magpie 导入失败: "+err.Error(), "err")
					return
				}
				emit("Magpie 已静默写入 OHLAO 供应商（id=ohlao）", "ok")
				return
			}
			emit("正在唤起 Magpie 一键导入（节点 "+cleanHostForDetail(ep)+"）…", "dim")
			if err := applyMagpiePlatform(ep, activeRegister(), entry.Key, "deeplink", includeKey); err != nil {
				emit("唤起 Magpie 失败: "+err.Error(), "err")
				return
			}
			if includeKey {
				emit("已唤起 Magpie 导入弹窗，请在 Magpie 窗口点击确认添加", "ok")
			} else {
				emit("已唤起 Magpie 导入弹窗（未携带 KEY，可在 Magpie 内稍后补充）", "ok")
			}
			return
		}
		if meta.SupportsProto && strings.TrimSpace(body.Protocol) != "" {
			proto := normalizePlatformProto(body.Protocol)
			setMu.Lock()
			if cfg.PlatformProtos == nil {
				cfg.PlatformProtos = map[string]string{}
			}
			cfg.PlatformProtos[meta.ID] = proto
			setMu.Unlock()
		}
		setPlatformMode(meta.ID, "gateway")
		entry, hasKey := resolvePlatformKeyEntry(meta.ID)
		if !hasKey || strings.TrimSpace(entry.Key) == "" {
			emit(meta.Name+": 请先添加或绑定 sk-... KEY", "err")
			return
		}
		if !isRunningUnderGoTest() {
			refreshNodes()
		}
		ep := endpointForKeyEntry(entry)
		emit(fmt.Sprintf("正在为 %s 写入 OHLAO 配置（节点 %s）…", meta.Name, cleanHostForDetail(ep)), "dim")
		var models []string
		if shouldFetchGatewayModelsNow(meta.ID, ep) {
			models = fetchGatewayModels(ep, entry.Key)
			emit(fmt.Sprintf("已获取 %d 个可用模型", len(models)), "dim")
		}
		if err := applyNonAGPlatform(meta.ID, ep, entry.Key, entry.Label, platformProto(meta.ID), models); err != nil {
			emit(meta.Name+" 配置写入失败: "+err.Error(), "err")
			return
		}
		if meta.ID == "cherry" {
			emit("已唤起 Cherry Studio 一键导入弹窗，请在 Cherry Studio 窗口确认保存", "ok")
			return
		}
		emit(meta.Name+" 已接入 OHLAO（原配置已安全备份为 .bak-ohlao）", "ok")
	}()
}

func apiPlatformRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	meta, ok := findPlatformMeta(body.Platform)
	if !ok {
		http.Error(w, "unknown platform", http.StatusBadRequest)
		return
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer emitDone()
		setPlatformMode(meta.ID, "official")
		if meta.ID == "antigravity" {
			dir := resolveDir()
			if dir == "" {
				emit("未检测到 Antigravity 客户端", "err")
				return
			}
			changed, err := disableGatewayForOfficial(dir)
			if err != nil {
				emit("还原 Antigravity 官方启动文件失败: "+err.Error(), "err")
				return
			}
			if changed {
				emit("Antigravity 已无损还原官方启动文件（KEY 与插件已保留）", "ok")
			} else {
				emit("Antigravity 已处于官方模式", "dim")
			}
			return
		}
		if err := restoreNonAGPlatform(meta.ID); err != nil {
			emit(meta.Name+" 还原官方配置失败: "+err.Error(), "err")
			return
		}
		emit(meta.Name+" 已无损切回官方配置（已保留保存的 KEY）", "ok")
	}()
}

func apiPlatformTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	res := testPlatformConnectivity(body.Platform)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(res)
}

func apiPlatformSyncAll(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IncludeUnconfigured bool `json:"includeUnconfigured"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body)
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer emitDone()
		refreshNodes()
		ep := activeEndpoint()
		emit("开始同步全部已接入端至节点 "+cleanHostForDetail(ep)+"…", "dim")
		synced := 0
		modelCache := map[string][]string{}
		for _, meta := range platformRegistry {
			if platformMode(meta.ID) != "gateway" {
				continue
			}
			conf, _, _ := detectPlatformConfigured(meta.ID)
			if !conf {
				if !body.IncludeUnconfigured {
					continue
				}
				inst := (meta.ID == "antigravity" && resolveDir() != "") || (meta.ID != "antigravity" && detectPlatformInstalled(meta.ID))
				if !inst {
					continue
				}
			}
			entry, hasKey := resolvePlatformKeyEntry(meta.ID)
			if !hasKey || strings.TrimSpace(entry.Key) == "" {
				emit("跳过 "+meta.Name+"：未绑定有效 KEY", "dim")
				continue
			}
			epForEntry := endpointForKeyEntry(entry)
			if meta.ID == "antigravity" {
				dir := resolveDir()
				if dir != "" {
					if _, err := applyShim(dir); err != nil {
						emit("Antigravity 垫片写入失败: "+err.Error(), "err")
						continue
					}
					if _, err := writeGatewayConfig(dir, epForEntry, entry.Key); err != nil {
						emit("Antigravity 同步失败: "+err.Error(), "err")
					} else {
						_ = protectAutoUpdate(dir)
						synced++
					}
				}
				continue
			}
			if meta.ID == "magpie" {
				if findMagpieCLI() == "" {
					emit("跳过 Magpie：未检测到 CLI，请切至 Magpie 页点击「一键加入」弹窗更新", "dim")
					continue
				}
				if err := applyMagpiePlatform(epForEntry, activeRegister(), entry.Key, "cli", true); err != nil {
					emit("Magpie 同步失败: "+err.Error(), "err")
				} else {
					emit("Magpie 节点同步完成", "ok")
					synced++
				}
				continue
			}
			if meta.ID == "cherry" {
				emit("跳过 Cherry Studio：请切至 Cherry Studio 卡片点击「一键接入」弹窗更新", "dim")
				continue
			}
			var models []string
			if shouldFetchGatewayModelsNow(meta.ID, epForEntry) {
				cacheKey := epForEntry + "|" + entry.Key
				if cached, ok := modelCache[cacheKey]; ok {
					models = cached
				} else {
					models = fetchGatewayModels(epForEntry, entry.Key)
					modelCache[cacheKey] = models
				}
			}
			if err := applyNonAGPlatform(meta.ID, epForEntry, entry.Key, entry.Label, platformProto(meta.ID), models); err != nil {
				emit(meta.Name+" 同步失败: "+err.Error(), "err")
			} else {
				emit(meta.Name+" 节点同步完成", "ok")
				synced++
			}
		}
		if synced == 0 {
			emit("暂无需要同步的已接入平台", "dim")
		} else {
			emit(fmt.Sprintf("已同步 %d 个已接入平台", synced), "ok")
		}
	}()
}

type applyInstalledItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

type applyMissingGroupItem struct {
	ID                 string `json:"id"`
	Platform           string `json:"platform"`
	Name               string `json:"name"`
	RequiredGroup      string `json:"requiredGroup"`
	RequiredGroupLabel string `json:"requiredGroupLabel"`
	Reason             string `json:"reason"`
}

// POST /api/platform/apply-installed
// 严格按 sub2api 协议分组匹配，批量接入本机已安装的 AI 客户端（严禁跨组强写不匹配的客户端！）。
func apiPlatformApplyInstalled(w http.ResponseWriter, r *http.Request) {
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
	setMu.Lock()
	keysCopy := append([]keyEntry(nil), cfg.Keys...)
	curID := strings.TrimSpace(cfg.CurrentID)
	legacyKey := strings.TrimSpace(cfg.Key)
	boundCopy := make(map[string]string, len(cfg.PlatformKeys))
	for k, v := range cfg.PlatformKeys {
		boundCopy[k] = strings.TrimSpace(v)
	}
	setMu.Unlock()

	validKeys := make([]keyEntry, 0, len(keysCopy))
	keyByID := make(map[string]keyEntry, len(keysCopy))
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
	var explicitEntry keyEntry
	if explicitKeyID != "" {
		k, ok := keyByID[explicitKeyID]
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "指定的 KEY 不存在或无效"})
			return
		}
		explicitEntry = k
		if curID == "" {
			setMu.Lock()
			if strings.TrimSpace(cfg.CurrentID) == "" {
				cfg.CurrentID = explicitEntry.ID
			}
			setMu.Unlock()
			saveSettings()
		}
	}

	// 2. 筛选目标平台
	var candidates []platformMeta
	if len(req.Targets) > 0 {
		seen := map[string]bool{}
		for _, rawID := range req.Targets {
			norm := normalizePlatformAlias(rawID)
			if norm == "" || seen[norm] {
				continue
			}
			meta, ok := findPlatformMeta(norm)
			if !ok {
				continue
			}
			seen[norm] = true
			candidates = append(candidates, meta)
		}
	} else {
		for _, meta := range platformRegistry {
			installed := (meta.ID == "antigravity" && resolveDir() != "") || (meta.ID != "antigravity" && detectPlatformInstalled(meta.ID))
			if installed {
				candidates = append(candidates, meta)
			}
		}
	}

	isSingleExplicitTarget := len(req.Targets) == 1 && len(candidates) == 1

	// findMatchingGroupKey 仅返回 GroupPlatform 严格等于 reqGroup 的 KEY（优先默认选中 KEY）
	findMatchingGroupKey := func(reqGroup string) (keyEntry, bool) {
		want := normalizeSub2APIGroupPlatform(reqGroup)
		if want == "" || want == "multi" {
			return keyEntry{}, false
		}
		if curID != "" {
			if k, ok := keyByID[curID]; ok && normalizeSub2APIGroupPlatform(k.GroupPlatform) == want {
				return k, true
			}
		}
		for _, k := range validKeys {
			if normalizeSub2APIGroupPlatform(k.GroupPlatform) == want {
				return k, true
			}
		}
		return keyEntry{}, false
	}

	// resolveKeyForTarget 严格执行 sub2api 分组隔离，严禁跨组强写或无标签盲目广播
	resolveKeyForTarget := func(meta platformMeta, reqGroup, reqGroupLabel string) (entry keyEntry, ok bool, missingReason string) {
		if explicitKeyID != "" {
			kGrp := normalizeSub2APIGroupPlatform(explicitEntry.GroupPlatform)
			if kGrp != "" && reqGroup != "multi" && kGrp != reqGroup {
				return keyEntry{}, false, fmt.Sprintf("所选 KEY 属于 %s，无法写入需要 %s 的 %s", requiredGroupLabel(kGrp), reqGroupLabel, meta.Name)
			}
			if kGrp == "" && !isSingleExplicitTarget && boundCopy[meta.ID] != explicitEntry.ID {
				return keyEntry{}, false, fmt.Sprintf("未标记分组的手动 KEY 不可跨端批量写入，请先为 %s 绑定 %s KEY", meta.Name, reqGroupLabel)
			}
			return explicitEntry, true, ""
		}

		// 优先检查该平台已显式绑定的 KEY
		if bid := boundCopy[meta.ID]; bid != "" {
			if bk, existsKey := keyByID[bid]; existsKey {
				bGrp := normalizeSub2APIGroupPlatform(bk.GroupPlatform)
				if bGrp != "" && reqGroup != "multi" && bGrp != reqGroup {
					return keyEntry{}, false, fmt.Sprintf("已绑定 KEY 属于 %s，与 %s 所需的 %s 冲突", requiredGroupLabel(bGrp), meta.Name, reqGroupLabel)
				}
				return bk, true, ""
			}
		}

		// 未显式绑定时：仅自动匹配 GroupPlatform 严格一致的 KEY
		if reqGroup == "multi" {
			if isSingleExplicitTarget {
				if def, has := resolvePlatformKeyEntry(meta.ID); has && strings.TrimSpace(def.Key) != "" {
					return def, true, ""
				}
			}
			return keyEntry{}, false, "多协议端请先在配置抽屉中绑定对应分组 KEY"
		}

		if matched, found := findMatchingGroupKey(reqGroup); found {
			return matched, true, ""
		}

		// 单端显式调用且存在无分组标签手动 KEY 时允许使用；批量同步严禁盲目广播
		if isSingleExplicitTarget {
			if def, has := resolvePlatformKeyEntry(meta.ID); has && strings.TrimSpace(def.Key) != "" {
				dGrp := normalizeSub2APIGroupPlatform(def.GroupPlatform)
				if dGrp == "" || dGrp == reqGroup {
					return def, true, ""
				}
			}
		}
		return keyEntry{}, false, "未绑定 " + reqGroupLabel + " KEY"
	}

	// 3. 刷新优选节点并按 KEY 缓存模型列表，批量无损写入
	if !isRunningUnderGoTest() {
		refreshNodes()
	}
	ep := activeEndpoint()
	regURL := activeRegister()
	modelCache := map[string][]string{}

	applied := make([]applyInstalledItem, 0, len(candidates))
	missingGroup := make([]applyMissingGroupItem, 0)
	manualNeeded := make([]applyInstalledItem, 0)
	failed := make([]applyInstalledItem, 0)
	skipped := make([]applyInstalledItem, 0)

	for _, meta := range candidates {
		if platformMode(meta.ID) == "official" {
			if !req.ForceGateway {
				skipped = append(skipped, applyInstalledItem{
					ID:     meta.ID,
					Name:   meta.Name,
					Reason: "当前为官方账号模式",
				})
				continue
			}
			setPlatformMode(meta.ID, "gateway")
		}

		reqGroup, reqGroupLabel := requiredGroupForPlatform(meta)
		entry, okKey, missingReason := resolveKeyForTarget(meta, reqGroup, reqGroupLabel)
		if !okKey {
			missingGroup = append(missingGroup, applyMissingGroupItem{
				ID:                 meta.ID,
				Platform:           meta.ID,
				Name:               meta.Name,
				RequiredGroup:      reqGroup,
				RequiredGroupLabel: reqGroupLabel,
				Reason:             missingReason,
			})
			continue
		}

		epForEntry := endpointForKeyEntry(entry)
		switch meta.ID {
		case "antigravity":
			dir := resolveDir()
			if dir == "" {
				skipped = append(skipped, applyInstalledItem{
					ID:     meta.ID,
					Name:   meta.Name,
					Reason: "未检测到 Antigravity 安装目录",
				})
				continue
			}
			if _, err := applyShim(dir); err != nil {
				failed = append(failed, applyInstalledItem{ID: meta.ID, Name: meta.Name, Error: "垫片写入失败: " + err.Error()})
				continue
			}
			if _, err := writeGatewayConfig(dir, epForEntry, entry.Key); err != nil {
				failed = append(failed, applyInstalledItem{ID: meta.ID, Name: meta.Name, Error: "通道配置写入失败: " + err.Error()})
				continue
			}
			_ = protectAutoUpdate(dir)
			applied = append(applied, applyInstalledItem{ID: meta.ID, Name: meta.Name})

		case "magpie":
			if findMagpieCLI() == "" {
				manualNeeded = append(manualNeeded, applyInstalledItem{
					ID:     meta.ID,
					Name:   meta.Name,
					Reason: "未检测到 Magpie CLI，请在卡片点击「接入」唤起弹窗确认",
				})
				continue
			}
			if err := applyMagpiePlatform(epForEntry, regURL, entry.Key, "cli", true); err != nil {
				failed = append(failed, applyInstalledItem{ID: meta.ID, Name: meta.Name, Error: err.Error()})
				continue
			}
			applied = append(applied, applyInstalledItem{ID: meta.ID, Name: meta.Name})

		case "cherry":
			manualNeeded = append(manualNeeded, applyInstalledItem{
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
					models = fetchGatewayModels(epForEntry, entry.Key)
					modelCache[cacheKey] = models
				}
			}
			if err := applyNonAGPlatform(meta.ID, epForEntry, entry.Key, entry.Label, platformProto(meta.ID), models); err != nil {
				failed = append(failed, applyInstalledItem{ID: meta.ID, Name: meta.Name, Error: err.Error()})
				continue
			}
			applied = append(applied, applyInstalledItem{ID: meta.ID, Name: meta.Name})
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
		emit(msg, "ok")
	} else if len(missingGroup) > 0 {
		emit(fmt.Sprintf("未执行写入：%d 端缺少匹配的 sub2api 分组 KEY，请先为对应分组配置 KEY", len(missingGroup)), "dim")
	} else if len(manualNeeded) > 0 {
		emit(fmt.Sprintf("按分组同步提示：%d 端需在卡片弹窗确认", len(manualNeeded)), "dim")
	} else if len(failed) > 0 {
		emit(fmt.Sprintf("按分组同步部分失败：%d 端写入出错", len(failed)), "err")
	} else {
		emit("按分组同步：当前无待写入的已安装平台", "dim")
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
	meta, ok := findPlatformMeta(id)
	if !ok {
		return "", fmt.Errorf("unknown platform")
	}
	p := platformConfigPrimaryPath(meta.ID)
	if p == "" {
		return "", fmt.Errorf("未检测到安装或配置目录")
	}
	dir := filepath.Dir(p)
	if meta.ID == "antigravity" {
		if d := resolveDir(); d != "" {
			dir, _, _ = antigravityLSPaths(d)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func apiPlatformOpenConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	dir, err := resolvePlatformOpenDir(body.Platform)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	openFolderInFileManager(dir)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "dir": dir})
}
