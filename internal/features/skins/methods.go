package skins

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
)

// ---------- 按端 DIY 方法说明书 ----------
//
// 外观 DIY 按端组织：每端每项 DIY 都要说清三件事——用什么方法、侵入等级、
// 官方属性，外加还原方式。元数据在后端下发，前端只渲染不硬编码。
//
// Intrusion: "none" 非侵入（官方主题/插件目录放自有文件）
//            "light" 轻侵入（改对方用户配置的官方字段，原值快照）
//            "heavy" 重侵入（注入 CSS 进应用本体、自定义 CSS 粘贴、依赖第三方扩展）
// Official:  "recommended" 官方推荐（官方文档给的主题接口）
//            "tolerated"   官方容忍（官方配置字段的正常使用）
//            "community"   社区方案（自定义 CSS、ASAR 注入、第三方扩展）
// Status:    "active" 真生效 | "manual" 生成后需手动一步 | "nominal" 名义支持（写了但无人消费/依赖未装）
//            "guide" 仅说明（官方设置内调整） | "unsupported" 无接口
// Support:   "full" 真支持 | "partial" 部分/名义 | "manual" 手动一步 | "guide" 说明卡

type skinMethodMeta struct {
	Scope     string `json:"scope"`
	Label     string `json:"label"`
	Method    string `json:"method"`
	Intrusion string `json:"intrusion"`
	Official  string `json:"official"`
	Restore   string `json:"restore"`
	Status    string `json:"status"`
	Note      string `json:"note,omitempty"`
}

type skinTargetMeta struct {
	Category string // chat | graphic | cli | host-editor | host-terminal
	Support  string // full | partial | manual | guide
	Methods  []skinMethodMeta
}

func m(scope, label, method, intrusion, official, restore, status string) skinMethodMeta {
	return skinMethodMeta{Scope: scope, Label: label, Method: method, Intrusion: intrusion, Official: official, Restore: restore, Status: status}
}

func mn(scope, label, method, intrusion, official, restore, status, note string) skinMethodMeta {
	out := m(scope, label, method, intrusion, official, restore, status)
	out.Note = note
	return out
}

var skinTargetMetas = map[string]skinTargetMeta{
	// ----- 桌面对话 -----
	"nisoo": {Category: "chat", Support: "full", Methods: []skinMethodMeta{
		m("theme", "主题色板", "写自有 ohlao-appearance.json（schema v1）", "none", "recommended", "逐字段快照恢复", "active"),
		m("wallpaper", "桌面壁纸", "同一外观 JSON 的 wallpaper 字段", "none", "recommended", "逐字段快照恢复", "active"),
	}},
	"cherry": {Category: "chat", Support: "manual", Methods: []skinMethodMeta{
		mn("theme", "配色 CSS", "生成 cherry-studio-craft.css，需手动粘贴进 Cherry「外观 → 自定义 CSS」", "heavy", "community", "清空粘贴内容，助手侧删生成文件", "manual", "助手无法自动下发；生成文件存在不等于已生效，粘贴后才算装上"),
		mn("wallpaper", "玻璃壁纸", "同一份生成 CSS 的壁纸段，随粘贴一起生效", "heavy", "community", "清空粘贴内容，助手侧删生成文件", "manual", "与配色同一步手动粘贴"),
	}},
	"chatbox": {Category: "chat", Support: "guide", Methods: []skinMethodMeta{
		mn("theme", "深/浅与配色", "无公开主题文件接口，在 Chatbox 设置内调整深/浅、字号与自定义深色配色", "none", "recommended", "设置内切回", "guide", "助手不侵入其内部存储"),
		mn("wallpaper", "聊天壁纸", "Chatbox 设置内的官方壁纸项", "none", "recommended", "设置内清除", "guide", ""),
	}},

	// ----- 图形编程 -----
	"antigravity": {Category: "graphic", Support: "full", Methods: []skinMethodMeta{
		m("theme", "主题预设", "原生 .agtheme 插件目录 ohlao-craft-themes，在 Antigravity「设置 → 外观 → 预设」选用", "none", "recommended", "删插件文件并恢复 config 原字段", "active"),
		m("wallpaper", "home/chat 壁纸", "随原生主题插件下发双壁纸", "none", "recommended", "删插件文件", "active"),
		m("splash", "开屏动画", "theme-patch user/config.json 的 splash 字段", "light", "tolerated", "逐字段快照恢复", "active"),
		mn("editor", "字体与 CSS 变量", "config.json themeVars 字段；深度效果走 custom.css 标记块注入", "heavy", "community", "恢复 themeVars 原值并删 custom.css 标记块", "active", "三层方法并存：插件层官方、config 层容忍、custom.css 层社区注入"),
	}},
	"codex": {Category: "graphic", Support: "full", Methods: []skinMethodMeta{
		mn("theme", "TUI 配色", "写 $CODEX_HOME/themes/ohlao-*.tmTheme + 保注释改 config.toml [tui] 主题字段", "light", "tolerated", "恢复 [tui] 原值并删 tmTheme 文件", "active", "桌面壳深度换肤在端页折叠区，默认关"),
	}},
	"opencode": {Category: "graphic", Support: "full", Methods: []skinMethodMeta{
		m("theme", "24-bit 主题", "官方 themes/ohlao-<pack>.json + 保注释改配置 theme 字段", "none", "recommended", "切回原 theme 并删主题文件", "active"),
		m("editor", "字体", "主题 JSON 内字体定义随主题下发", "none", "recommended", "随主题一并还原", "active"),
	}},
	"zed": {Category: "graphic", Support: "full", Methods: []skinMethodMeta{
		m("theme", "完整主题", "官方本地主题目录 themes/ohlao-<pack>.json + settings.json theme 字段", "none", "recommended", "切回原 theme 并删主题文件", "active"),
		m("editor", "字体", "settings.json buffer_font_family / ui_font_family 官方字段", "light", "recommended", "逐字段快照恢复", "active"),
	}},
	"roo-code": {Category: "graphic", Support: "guide", Methods: []skinMethodMeta{
		mn("theme", "随宿主主题", "Roo Code / Cline 是 VS Code / Cursor 扩展，无独立外观，随宿主主题与配色", "none", "recommended", "随宿主还原", "guide", "去「编辑器宿主」里的 VS Code / Cursor 端页换装"),
	}},

	// ----- 终端工具 -----
	"claude": {Category: "cli", Support: "partial", Methods: []skinMethodMeta{
		mn("theme", "深/浅模式", "改 settings.json theme 为 dark/light（官方字段）", "light", "tolerated", "恢复 theme 原值", "active", "只有深/浅真生效；色板文件 themes/ohlao-*.json 目前无人消费"),
		mn("terminal", "状态栏", "官方 statusLine 命令配置尚未接通，当前只写 ohlaoSkin 元数据", "light", "tolerated", "清除 ohlaoSkin 元数据", "nominal", "名义支持：写了不生效，状态栏请先用 CLI 状态栏面板的 HUD"),
		mn("sound", "提示音", "官方 hooks 尚未接通，当前只写 ohlaoSkin 元数据", "light", "tolerated", "清除 ohlaoSkin 元数据", "nominal", "名义支持：写了不生效"),
		mn("splash", "开屏横幅", "只写 ohlaoSkin 元数据与本地 banner 文件，无人消费", "light", "community", "清除元数据与 banner 文件", "nominal", "名义支持：写了不生效"),
	}},
	"gemini": {Category: "cli", Support: "full", Methods: []skinMethodMeta{
		m("theme", "自定义主题色板", "~/.gemini/settings.json 的 ui.customThemes + theme 字段", "light", "recommended", "恢复原字段", "active"),
	}},
	"qwen": {Category: "cli", Support: "full", Methods: []skinMethodMeta{
		m("theme", "自定义主题色板", "~/.qwen/settings.json 的 ui.customThemes + ui.theme 字段（与 Gemini 同格式）", "light", "recommended", "恢复原字段", "active"),
	}},
	"kimi": {Category: "cli", Support: "full", Methods: []skinMethodMeta{
		m("theme", "自定义主题", "官方 ~/.kimi-code/themes/ohlao-<pack>.json + tui.toml theme 字段", "none", "recommended", "切回 auto/dark 并删主题文件", "active"),
	}},
	"pi": {Category: "cli", Support: "full", Methods: []skinMethodMeta{
		m("theme", "24-bit 主题", "官方 ~/.pi/agent/themes/ohlao-<pack>.json + settings.json theme 字段", "none", "recommended", "切回原 theme 并删主题文件", "active"),
		mn("editor", "字体", "settings.json ohlaoFontFamily 字段", "light", "tolerated", "逐字段快照恢复", "active", ""),
	}},
	"openclaw": {Category: "cli", Support: "guide", Methods: []skinMethodMeta{
		mn("theme", "深/浅两档", "官方仅 OPENCLAW_THEME=light/dark 环境变量，无自定义色板", "none", "recommended", "删除环境变量", "guide", "只有两档，不做主题生成；跟随终端深浅即可"),
	}},
	"droid": {Category: "cli", Support: "guide", Methods: []skinMethodMeta{
		mn("sound", "完成提示音", "~/.factory/settings.json 官方提示音字段（含自定义文件）", "light", "recommended", "恢复字段", "guide", "无颜色主题接口；提示音包接入排在小映射批次"),
		mn("theme", "深/浅与字体", "桌面端设置内调整，无主题文件接口", "none", "recommended", "设置内切回", "guide", ""),
	}},
	"codebuddy": {Category: "cli", Support: "guide", Methods: []skinMethodMeta{
		mn("theme", "深/浅/跟随系统", "~/.codebuddy/settings.json 官方字段，/config 切换；无自定义色板", "light", "recommended", "恢复字段", "guide", "状态栏预设接入排在小映射批次"),
	}},
	"aider": {Category: "cli", Support: "guide", Methods: []skinMethodMeta{
		mn("theme", "逐元素颜色", "~/.aider.conf.yml 颜色项 + code-theme 高亮主题，无主题文件概念", "light", "recommended", "删除颜色项", "guide", "逐元素映射接入排在小映射批次"),
	}},
	"dsh": {Category: "cli", Support: "guide", Methods: []skinMethodMeta{
		mn("theme", "外观接口待核实", "接入已通（$DSH_HOME/cordis.patch.yml），未查到公开主题机制", "none", "community", "—", "unsupported", "核实到官方接口后再接，不臆测"),
	}},
	"magpie": {Category: "cli", Support: "guide", Methods: []skinMethodMeta{
		mn("theme", "外观接口待核实", "本地多供应商路由工具，未查到公开主题机制", "none", "community", "—", "unsupported", "核实后再决定，不臆测"),
	}},

	// ----- 编辑器宿主 -----
	"cursor": {Category: "host-editor", Support: "partial", Methods: []skinMethodMeta{
		m("theme", "配色", "settings.json workbench.colorCustomizations 官方字段", "light", "tolerated", "逐字段快照恢复", "active"),
		m("editor", "字体与光标", "settings.json 字体/光标官方字段", "light", "tolerated", "逐字段快照恢复", "active"),
		mn("wallpaper", "壁纸", "写 background.* 设置键，依赖第三方 background 扩展渲染", "heavy", "community", "删除 background.* 键", "nominal", "助手不代装该扩展；未自装扩展时壁纸不显示"),
	}},
	"vscode": {Category: "host-editor", Support: "partial", Methods: []skinMethodMeta{
		m("theme", "配色", "settings.json workbench.colorCustomizations 官方字段", "light", "tolerated", "逐字段快照恢复", "active"),
		m("editor", "字体与光标", "settings.json 字体/光标官方字段", "light", "tolerated", "逐字段快照恢复", "active"),
		mn("wallpaper", "壁纸", "写 background.* 设置键，依赖第三方 background 扩展渲染", "heavy", "community", "删除 background.* 键", "nominal", "助手不代装该扩展；未自装扩展时壁纸不显示"),
	}},

	// ----- 终端宿主 -----
	"windows-terminal": {Category: "host-terminal", Support: "full", Methods: []skinMethodMeta{
		m("theme", "16 色方案", "settings.json 保注释合并配色方案", "light", "recommended", "逐字段快照恢复", "active"),
		m("wallpaper", "背景图/亚克力/CRT", "settings.json 背景与特效官方字段", "light", "recommended", "逐字段快照恢复", "active"),
		m("editor", "字体与光标", "settings.json 字体/光标官方字段", "light", "recommended", "逐字段快照恢复", "active"),
	}},
	"powershell": {Category: "host-terminal", Support: "full", Methods: []skinMethodMeta{
		mn("terminal", "提示符", "PowerShell profile 标记块注入", "heavy", "community", "删除标记块", "active", "profile 可执行，标记块可整段删除还原"),
	}},
	"starship": {Category: "host-terminal", Support: "full", Methods: []skinMethodMeta{
		m("terminal", "提示符配色", "starship.toml palette 字段", "light", "recommended", "恢复原 palette", "active"),
	}},
	"oh-my-posh": {Category: "host-terminal", Support: "full", Methods: []skinMethodMeta{
		mn("terminal", "提示符主题", "声明式主题 JSON palette 字段（禁 command 段）", "light", "recommended", "恢复原 palette", "active", "含可执行 command 段的配置会被安全门禁拒绝"),
	}},

	// ----- 桌面壳深度层（收进对应端页折叠区，不单列卡） -----
	"opencode-electron": {Category: "graphic", Support: "partial", Methods: []skinMethodMeta{
		mn("theme", "桌面壳深度换肤", "ASAR 内 CSS 注入，签名/MSIX 保护时自动跳过", "heavy", "community", "备份文件回滚", "active", "应用更新后可能失效需重注；默认关"),
	}},
	"codex-electron": {Category: "graphic", Support: "partial", Methods: []skinMethodMeta{
		mn("theme", "桌面壳深度换肤", "ASAR 内 CSS 注入，签名/MSIX 保护时自动跳过", "heavy", "community", "备份文件回滚", "active", "应用更新后可能失效需重注；默认关"),
	}},
}

// attachSkinTargetMeta 把方法说明书挂到状态上。未知目标给空说明书，
// 前端按 support=guide 渲染说明卡，不硬编码。
func attachSkinTargetMeta(st *skinTargetStatus) {
	if meta, ok := skinTargetMetas[st.ID]; ok {
		st.Category = meta.Category
		st.Support = meta.Support
		st.Methods = meta.Methods
		return
	}
	if st.Category == "" {
		st.Category = "cli"
	}
	if st.Support == "" {
		st.Support = "guide"
	}
	if st.Methods == nil {
		st.Methods = []skinMethodMeta{}
	}
}

// guideOnlySkinTargetIDs 是 19 端里暂无真 DIY 的端：仍要出现在端卡墙上
// 说明为什么、官方在哪调——消失正是此前「乱」的一部分。
var guideOnlySkinTargets = []struct {
	ID   string
	Name string
}{
	{"chatbox", "Chatbox"},
	{"roo-code", "Roo Code / Cline"},
	{"openclaw", "OpenClaw"},
	{"droid", "Factory Droid"},
	{"codebuddy", "CodeBuddy CLI"},
	{"aider", "Aider"},
	{"dsh", "DSH NEXT"},
	{"magpie", "Magpie"},
}

func collectGuideOnlyTargetStatuses() []skinTargetStatus {
	out := make([]skinTargetStatus, 0, len(guideOnlySkinTargets))
	for _, g := range guideOnlySkinTargets {
		inst := platforms.DetectPlatformInstalled(g.ID)
		if !inst {
			// 配置目录存在也算装过（与其它端同一口径）。
			switch g.ID {
			case "chatbox":
				inst = fsutil.Exists(filepath.Dir(clientpaths.ChatboxConfigPath()))
			case "openclaw":
				inst = fsutil.Exists(clientpaths.OpenClawHomeDir())
			case "droid":
				inst = fsutil.Exists(clientpaths.DroidHomeDir())
			case "codebuddy":
				inst = fsutil.Exists(clientpaths.CodeBuddyConfigDir())
			case "aider":
				inst = fsutil.Exists(clientpaths.AiderConfigPath())
			case "dsh":
				inst = fsutil.Exists(clientpaths.DSHHomeDir())
			case "magpie":
				inst = fsutil.Exists(filepath.Dir(clientpaths.MagpieProvidersPath()))
			}
		}
		note := ""
		if meta, ok := skinTargetMetas[g.ID]; ok && len(meta.Methods) > 0 {
			note = meta.Methods[0].Method
			if meta.Methods[0].Note != "" {
				note += "。" + meta.Methods[0].Note
			}
		}
		st := skinTargetStatus{
			ID:           g.ID,
			Name:         g.Name,
			Layer:        "native",
			Group:        "cli",
			Capabilities: []string{},
			Installed:    inst,
			Applied:      false,
			Note:         note,
		}
		attachSkinTargetMeta(&st)
		out = append(out, st)
	}
	return out
}

func isGuideOnlySkinTarget(targetID string) bool {
	meta, ok := skinTargetMetas[targetID]
	return ok && meta.Support == "guide"
}

// guideOnlySkipReason 显式对说明卡端下发时的人话原因。
func guideOnlySkipReason(targetID string) string {
	if meta, ok := skinTargetMetas[targetID]; ok && len(meta.Methods) > 0 {
		return "该端暂无可下发的外观接口：" + meta.Methods[0].Method
	}
	return "该端暂无可下发的外观接口"
}

// 环境变量覆盖（测试隔离用，与其它端 AG_SKIN_* 同口径）。
func skinEnvOverride(name string) string {
	return strings.TrimSpace(os.Getenv(name))
}
