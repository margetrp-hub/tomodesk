package skins

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/core/jsonc"
	"github.com/ohlao/tomodesk/internal/core/textutil"
	"github.com/ohlao/tomodesk/internal/features/memory"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ---------- 2. 深度 DIY 配置引擎 (%APPDATA%/AGHub/skin-diy.json) ----------

type SquadHeroMeta struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	RoleTitle string `json:"roleTitle"`
	Quote     string `json:"quote"`
	Accent    string `json:"accent"`
}

var (
	allowedStatuslineStyles     = []string{"pill", "powerline", "minimal", "neon"}
	allowedStatuslineThemes     = []string{"obsidian", "nord", "amber", "mono"}
	allowedStatuslineMods       = []string{"brand", "group", "cache", "balance", "model", "ctxbar", "git", "cost"}
	allowedSplashPresets        = []string{"minimal-fade", "arcade-squad", "aurora-pulse", "frost-gold-crest", "cyber-terminal", "custom"}
	skinAllowedSquadHeroIDs     = []string{"hajimi", "cmei", "gmei", "dafeiyu", "doubao", "kmei"}
	skinAllowedSplashHeroes     = []string{"auto", "hajimi", "cmei", "gmei", "dafeiyu", "doubao", "kmei"}
	skinAllowedSoundPacks       = []string{"off", "mechanical", "arcade", "chime", "minimal"}
	skinAllowedSoundEvents      = []string{"task_done", "task_error", "low_balance", "cache_drop"}
	skinAllowedCliBannerStyles  = []string{"none", "minimal", "arcade", "cyber", "crest"}
	skinAllowedPromptEngines    = []string{"off", "powershell", "starship", "oh-my-posh"}
	skinAllowedMascotSizes      = []string{"compact", "standard", "large"}
	skinAllowedWallpaperFits    = []string{"cover", "contain", "bottom-right"}
	skinAllowedCursorShapes     = []string{"bar", "filledBox", "vintage"}
	skinAllowedChatColumnStyles = []string{"none", "orbital", "mural", "petals", "stardust"}
	skinAllowedWorkshopKinds    = []string{"suite", "wallpaper", "splash", "terminal", "terminal-diy", "statusline-preset", "opencode-theme", "desktop-skin", "theme", "sound", "prompt", "profile", "bundle"}
	recommendedDIYFonts         = []string{"JetBrains Mono", "Cascadia Code", "Maple Mono", "Fira Code", "LXGW WenKai", "Sarasa Mono SC"}
	hexColorStrictRe            = regexp.MustCompile(`^#([0-9a-fA-F]{6}|[0-9a-fA-F]{3})$`)
	safeMediaDataURIRe          = regexp.MustCompile(`(?is)^data:(image/(?:png|jpeg|jpg|webp|gif)|video/(?:mp4|webm));base64,[A-Za-z0-9+/=\s]+$`)
	skinCustomMascotIDRe        = regexp.MustCompile(`^custom-[a-z0-9_-]{1,64}$`)

	// CoreBuiltinMascotIDs defines the 2 default built-in 3D desktop companions.
	// Additional AI squad roles are installable/uninstallable via the Workshop.
	CoreBuiltinMascotIDs = []string{"hajimi", "gmei"}

	squadHeroCatalog = []SquadHeroMeta{
		{ID: "hajimi", Code: "01", Name: "哈吉米", RoleTitle: "电子猫娘 · 算力助手", Quote: "四色星发夹就绪，算力通道连接正常。", Accent: "#FF70A6"},
		{ID: "cmei", Code: "02", Name: "C 妹", RoleTitle: "严谨工程 · 架构校核", Quote: "红茶已备妥，架构内核校验 100% 通过。", Accent: "#C97B63"},
		{ID: "gmei", Code: "03", Name: "G 妹", RoleTitle: "银发白龙 · 多端调度", Quote: "多端调度引擎就绪，上下文同步稳定。", Accent: "#5B8DEF"},
		{ID: "dafeiyu", Code: "04", Name: "大肥鱼", RoleTitle: "轻量并发 · 额度管家", Quote: "流式加速已开启，缓存命中状态良好。", Accent: "#38BDF8"},
		{ID: "doubao", Code: "05", Name: "豆包", RoleTitle: "日常协作 · 快速响应", Quote: "日常对话与终端辅助随时待命。", Accent: "#22C55E"},
		{ID: "kmei", Code: "06", Name: "K 妹", RoleTitle: "长文检索 · 上下文记忆", Quote: "长上下文索引已就绪，随时继续会话。", Accent: "#8B5CF6"},
	}

	// Full 3D mascot extension catalog available in Workshop (non-core roles).
	workshopMascotCatalog = []SquadHeroMeta{
		{ID: "cmei", Code: "02", Name: "C 妹", RoleTitle: "严谨工程 · 架构校核", Quote: "红茶已备妥，架构内核校验 100% 通过。", Accent: "#C97B63"},
		{ID: "dafeiyu", Code: "04", Name: "大肥鱼", RoleTitle: "轻量并发 · 额度管家", Quote: "流式加速已开启，缓存命中状态良好。", Accent: "#38BDF8"},
		{ID: "luna-lab", Code: "05", Name: "红后", RoleTitle: "蜂巢主控 · 链路哨兵", Quote: "蜂巢主控上线，工作区链路状态全部正常。", Accent: "#EF4444"},
		{ID: "doubao", Code: "06", Name: "豆包", RoleTitle: "日常协作 · 快速响应", Quote: "日常对话与终端辅助随时待命。", Accent: "#22C55E"},
		{ID: "kmei", Code: "07", Name: "K 妹", RoleTitle: "长文检索 · 上下文记忆", Quote: "长上下文索引已就绪，随时继续会话。", Accent: "#8B5CF6"},
	}
)

func IsCoreBuiltinMascot(id string) bool {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, cid := range CoreBuiltinMascotIDs {
		if cid == norm {
			return true
		}
	}
	return false
}

func FindWorkshopMascotMeta(id string) (SquadHeroMeta, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, m := range workshopMascotCatalog {
		if m.ID == norm {
			return m, true
		}
	}
	return SquadHeroMeta{}, false
}

// GetSquadHeroMeta 返回 6 人角色元数据（与 ohlao-workshop squad-assets 双向对齐）。
func GetSquadHeroMeta(heroID string) (SquadHeroMeta, bool) {
	norm := strings.ToLower(strings.TrimSpace(heroID))
	for _, h := range squadHeroCatalog {
		if h.ID == norm {
			return h, true
		}
	}
	return SquadHeroMeta{}, false
}

// ResolveEffectiveSplashHero 在 auto / random 随机轮换模式下从白名单阵容中选取角色，固定角色直接返回。
func ResolveEffectiveSplashHero(hero string, roster []string) string {
	h := sanitizeSkinSplashHero(hero)
	cleanRoster := sanitizeSkinSplashRoster(roster, h)
	if h != "auto" {
		return h
	}
	if len(cleanRoster) == 0 {
		return "hajimi"
	}
	idx := int(time.Now().UnixNano()&0x7fffffff) % len(cleanRoster)
	return cleanRoster[idx]
}

type skinDIYPaletteOverride struct {
	Background       string `json:"background,omitempty"`
	BG               string `json:"bg,omitempty"`
	Surface          string `json:"surface,omitempty"`
	Sidebar          string `json:"sidebar,omitempty"`
	Card             string `json:"card,omitempty"`
	Foreground       string `json:"foreground,omitempty"`
	FG               string `json:"fg,omitempty"`
	Muted            string `json:"muted,omitempty"`
	Primary          string `json:"primary,omitempty"`
	Accent           string `json:"accent,omitempty"`
	AccentForeground string `json:"accentForeground,omitempty"`
	Secondary        string `json:"secondary,omitempty"`
	Border           string `json:"border,omitempty"`
}

type SkinDIYConfig struct {
	PackID                    string                  `json:"packId,omitempty"`
	TemplateName              string                  `json:"templateName,omitempty"`
	AccentOverride            string                  `json:"accentOverride"`
	FontFamily                string                  `json:"fontFamily"`
	FontSize                  int                     `json:"fontSize"`
	FontLigatures             bool                    `json:"fontLigatures"`
	BorderRadius              int                     `json:"borderRadius"`
	GlassBlur                 int                     `json:"glassBlur"`
	BgOpacity                 int                     `json:"bgOpacity"`
	WallpaperPreset           string                  `json:"wallpaperPreset"`
	WallpaperURL              string                  `json:"wallpaperUrl"`
	ChatWallpaperURL          string                  `json:"chatWallpaperUrl,omitempty"`
	WallpaperFit              string                  `json:"wallpaperFit"`
	ChatColumnStyle           string                  `json:"chatColumnStyle,omitempty"`
	BadgeCode                 string                  `json:"badgeCode,omitempty"`
	BadgeLabel                string                  `json:"badgeLabel,omitempty"`
	HomeChatSplit             bool                    `json:"homeChatSplit"`
	ComposerPetDisabled       bool                    `json:"composerPetDisabled,omitempty"`
	SmoothCursor              bool                    `json:"smoothCursor"`
	WindowAcrylic             bool                    `json:"windowAcrylic"`
	RetroCRT                  bool                    `json:"retroCrt"`
	CursorShape               string                  `json:"cursorShape"`
	CustomCSS                 string                  `json:"customCss"`
	StatuslineStyle           string                  `json:"statuslineStyle"`
	StatuslineTheme           string                  `json:"statuslineTheme,omitempty"`
	StatuslineModules         []string                `json:"statuslineModules"`
	SplashEnabled             bool                    `json:"splashEnabled"`
	SplashPreset              string                  `json:"splashPreset"`
	SplashDurationMs          int                     `json:"splashDurationMs"`
	SplashTitle               string                  `json:"splashTitle"`
	SplashHero                string                  `json:"splashHero"`
	SplashRoster              []string                `json:"splashRoster"`
	SplashMediaDataURL        string                  `json:"splashMediaDataUrl,omitempty"`
	SplashMediaURL            string                  `json:"splashMediaUrl,omitempty"`
	CLIBannerEnabled          bool                    `json:"cliBannerEnabled"`
	CliBannerStyle            string                  `json:"cliBannerStyle"`
	SoundEnabled              bool                    `json:"soundEnabled"`
	SoundPack                 string                  `json:"soundPack"`
	SoundEvents               []string                `json:"soundEvents"`
	PromptEngine              string                  `json:"promptEngine"`
	MascotEnabled             bool                    `json:"mascotEnabled"`
	MascotMember              string                  `json:"mascotMember"`
	MascotQuickSwitch         bool                    `json:"mascotQuickSwitch"`
	MascotHoverBar            bool                    `json:"mascotHoverBar"`
	MascotBubble              bool                    `json:"mascotBubble"`
	MascotSize                string                  `json:"mascotSize"`
	PetType                   string                  `json:"petType,omitempty"`          // "3d" | "codex" | "pixel" | "live2d" | "off" (单选互斥)
	CodexPetID                string                  `json:"codexPetId,omitempty"`       // 启用 Codex 精灵表全屏桌宠时的宠物 ID
	PixelPetPluginID          string                  `json:"pixelPetPluginId,omitempty"` // 启用像素桌宠时的目标插件 ID
	DesktopOverlay            bool                    `json:"desktopOverlay"`             // 全电脑屏幕透明置顶独立桌宠窗口
	MascotVideoDir            string                  `json:"mascotVideoDir,omitempty"`
	SplashVideoDir            string                  `json:"splashVideoDir,omitempty"`
	SplashVideoFile           string                  `json:"splashVideoFile,omitempty"`
	Palette                   *skinDIYPaletteOverride `json:"palette,omitempty"`
	InstalledWorkshopID       string                  `json:"installedWorkshopId,omitempty"`
	MigratedV26Default        bool                    `json:"migratedV26Default,omitempty"`
	MigratedV35DesktopOverlay bool                    `json:"migratedV35DesktopOverlay,omitempty"`
	UpdatedAt                 string                  `json:"updatedAt,omitempty"`
}

// UnmarshalJSON 保证旧版 JSON 或部分字段草稿缺省看板娘布尔开关时默认继承 true，绝不在升级或局部更新时误关看板娘与快速切换条。
func (c *SkinDIYConfig) UnmarshalJSON(data []byte) error {
	type skinDIYAlias SkinDIYConfig
	var tmp skinDIYAlias
	if c != nil {
		tmp = skinDIYAlias(*c)
		if tmp.MascotMember == "" && tmp.MascotSize == "" && !tmp.MascotEnabled && !tmp.MascotQuickSwitch && !tmp.MascotHoverBar && !tmp.MascotBubble {
			tmp.MascotEnabled = true
			tmp.MascotMember = "hajimi"
			tmp.MascotQuickSwitch = true
			tmp.MascotHoverBar = true
			tmp.MascotBubble = true
			tmp.MascotSize = "standard"
			tmp.PetType = "3d"
			tmp.DesktopOverlay = true
		}
		if tmp.ChatColumnStyle == "" && tmp.BadgeCode == "" && tmp.BadgeLabel == "" && !tmp.HomeChatSplit {
			tmp.HomeChatSplit = true
		}
	}
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	*c = SkinDIYConfig(tmp)
	return nil
}

// SkinDIYProfile 为全端深度 DIY 档案统一导出类型别名，与 skinDIYConfig 100% 互通。
type SkinDIYProfile = SkinDIYConfig

func DefaultSkinDIYConfig() SkinDIYConfig {
	return SkinDIYConfig{
		PackID:            "muse",
		AccentOverride:    "",
		FontFamily:        "",
		FontSize:          14,
		FontLigatures:     true,
		BorderRadius:      10,
		GlassBlur:         12,
		BgOpacity:         100,
		WallpaperPreset:   "",
		WallpaperURL:      "",
		WallpaperFit:      "cover",
		ChatColumnStyle:   "none",
		BadgeCode:         "01 M",
		BadgeLabel:        "MUSE",
		HomeChatSplit:     true,
		SmoothCursor:      false,
		WindowAcrylic:     false,
		RetroCRT:          false,
		CursorShape:       "bar",
		CustomCSS:         "",
		StatuslineStyle:   "pill",
		StatuslineTheme:   "obsidian",
		StatuslineModules: []string{"brand", "group", "cache", "balance", "ctxbar"},
		SplashEnabled:     true,
		SplashPreset:      "minimal-fade",
		SplashDurationMs:  1600,
		SplashTitle:       skinBrandUpper() + " STUDIO",
		SplashHero:        "auto",
		SplashRoster:      append([]string(nil), skinAllowedSquadHeroIDs...),
		CLIBannerEnabled:  false,
		CliBannerStyle:    "none",
		SoundEnabled:      false,
		SoundPack:         "off",
		SoundEvents:       append([]string(nil), skinAllowedSoundEvents...),
		PromptEngine:      "off",
		MascotEnabled:     true,
		MascotMember:      "hajimi",
		MascotQuickSwitch: true,
		MascotHoverBar:    true,
		MascotBubble:      true,
		MascotSize:        "standard",
		PetType:           "3d",
		DesktopOverlay:    true,
	}
}

func DefaultSkinDIYProfile() SkinDIYProfile {
	return DefaultSkinDIYConfig()
}

func LoadSkinDIYProfile() SkinDIYProfile {
	return LoadSkinDIYConfig()
}

func SaveSkinDIYProfile(p SkinDIYProfile) (SkinDIYProfile, error) {
	return SaveSkinDIYConfig(p)
}

func NormalizeSkinDIYProfile(p SkinDIYProfile) SkinDIYProfile {
	return NormalizeSkinDIYConfig(p)
}

func SanitizeSkinHexColor(raw string) string {
	s := strings.TrimSpace(raw)
	if !hexColorStrictRe.MatchString(s) {
		return ""
	}
	if len(s) == 4 {
		s = fmt.Sprintf("#%c%c%c%c%c%c", s[1], s[1], s[2], s[2], s[3], s[3])
	}
	return strings.ToUpper(s)
}

func sanitizeSkinFontFamily(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) > 80 {
		s = s[:80]
	}
	s = strings.Trim(s, `"'`)
	if s == "" {
		return ""
	}
	for _, ch := range s {
		if ch == ';' || ch == '{' || ch == '}' || ch == '<' || ch == '>' || ch == '\\' || ch == '\n' || ch == '\r' || ch == '"' || ch == '\'' || ch == ')' || ch == '(' {
			return ""
		}
	}
	low := strings.ToLower(s)
	if strings.Contains(low, "javascript:") || strings.Contains(low, "expression") || strings.Contains(low, "@import") {
		return ""
	}
	return s
}

func isWindowsDriveLocalPath(s string) bool {
	if len(s) < 3 {
		return false
	}
	c := s[0]
	isDrive := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	return isDrive && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

// sanitizeLocalMediaPathOrFileURI 校验本机壁纸/启动媒体路径或 RFC 8089 file: URI，
// 严格拦截 file://<host>/share 等远程 Authority / UNC 变体，杜绝 WebView / Electron NTLM 凭据外泄。
func sanitizeLocalMediaPathOrFileURI(s string, allowedExts ...string) string {
	if strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//") {
		return ""
	}
	low := strings.ToLower(s)
	extTarget := s
	if strings.HasPrefix(low, "file:") {
		// 仅允许标准本机 file:///... 或 file://localhost/...，拒绝 file://attacker.com/... 及反斜杠混淆
		if strings.Contains(s, `\`) {
			return ""
		}
		if !strings.HasPrefix(low, "file:///") && !strings.HasPrefix(low, "file://localhost/") {
			return ""
		}
		u, err := neturl.Parse(s)
		if err != nil || !strings.EqualFold(u.Scheme, "file") || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" {
			return ""
		}
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return ""
		}
		decodedPath, uerr := neturl.PathUnescape(u.Path)
		if uerr != nil || decodedPath == "" {
			return ""
		}
		normPath := strings.ReplaceAll(decodedPath, `\`, "/")
		rawNormPath := strings.ReplaceAll(u.Path, `\`, "/")
		if strings.HasPrefix(normPath, "//") || strings.HasPrefix(rawNormPath, "//") {
			return ""
		}
		if len(normPath) >= 3 && normPath[0] == '/' && normPath[2] == ':' {
			normPath = normPath[1:]
		}
		extTarget = normPath
	} else {
		// 非 file: 且非 https:// 时，仅允许本机盘符路径或无协议相对/绝对路径，拦截一切其他 URI Scheme
		if strings.Contains(s, ":") && !isWindowsDriveLocalPath(s) {
			return ""
		}
		if strings.HasPrefix(strings.ReplaceAll(s, `\`, "/"), "//") {
			return ""
		}
	}

	ext := strings.ToLower(filepath.Ext(extTarget))
	if ext == "" {
		return ""
	}
	for _, allow := range allowedExts {
		if ext == allow {
			return s
		}
	}
	return ""
}

func SanitizeSkinWallpaperURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 1024 {
		return ""
	}
	if strings.ContainsAny(s, "\"'()<>;{}\r\n\x00") {
		return ""
	}
	// 严禁 Windows UNC 网络共享路径（防止 WebView/Electron 触发 NTLM 凭据外泄）
	if strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//") {
		return ""
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "https://") {
		u, err := neturl.Parse(s)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil {
			return ""
		}
		return u.String()
	}
	return sanitizeLocalMediaPathOrFileURI(s, ".png", ".jpg", ".jpeg", ".webp", ".gif")
}

var (
	cssCloseStyleRe = regexp.MustCompile(`(?i)<\s*/\s*style`)
	cssImportRe     = regexp.MustCompile(`(?i)@import\b[^;{}]*(?:;|$)`)
	cssExpressionRe = regexp.MustCompile(`(?i)expression\s*\(`)
	cssBehaviorRe   = regexp.MustCompile(`(?i)(?:behavior|-moz-binding|-webkit-binding)\s*:`)
	cssUnsafeURLRe  = regexp.MustCompile(`(?i)url\s*\(\s*['"]?\s*(?:javascript\s*:|vbscript\s*:|file\s*:|http\s*://|\\\\|//|data\s*:\s*text/html)[^)]*\)?`)
)

// sanitizeSkinCustomCSS 严格清洗用户或创意工坊自定义 CSS，阻断 XSS / 远程加载 / 表达式执行。
func SanitizeSkinCustomCSS(raw string) string {
	s := strings.ReplaceAll(raw, "\x00", "")
	if len(s) > 65536 {
		s = s[:65536]
	}
	s = cssCloseStyleRe.ReplaceAllString(s, "")
	s = cssImportRe.ReplaceAllString(s, "")
	s = cssExpressionRe.ReplaceAllString(s, "/*blocked*/(")
	s = cssBehaviorRe.ReplaceAllString(s, "/*blocked*/:")
	s = cssUnsafeURLRe.ReplaceAllString(s, "url(about:blank)")
	return strings.TrimSpace(s)
}

func clampSkinInt(v, minV, maxV, defV int) int {
	if v == 0 && defV > 0 && minV > 0 {
		return defV
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func sanitizeSkinSplashTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return skinBrandUpper() + " STUDIO"
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if r < 32 || r == '<' || r == '>' || r == '"' || r == '\'' || r == '`' {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= 48 {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return skinBrandUpper() + " STUDIO"
	}
	return out
}

func sanitizeSkinSplashDataURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 6*1024*1024 {
		return ""
	}
	if !safeMediaDataURIRe.MatchString(s) {
		return ""
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "")
}

func SanitizeSkinSplashMediaURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 1024 {
		return ""
	}
	if strings.ContainsAny(s, "\"'()<>;{}\r\n\x00") || strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//") {
		return ""
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "https://") {
		if IsAllowedWorkshopURL(s) {
			return s
		}
		return ""
	}
	return sanitizeLocalMediaPathOrFileURI(s, ".png", ".jpg", ".jpeg", ".webp", ".gif", ".mp4", ".webm")
}

func sanitizeSkinSplashHero(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "auto" || s == "random" {
		return "auto"
	}
	for _, id := range skinAllowedSquadHeroIDs {
		if s == id {
			return id
		}
	}
	return "auto"
}

func sanitizeSkinSplashRoster(raw []string, hero string) []string {
	validSet := map[string]bool{}
	for _, id := range skinAllowedSquadHeroIDs {
		validSet[id] = true
	}
	out := make([]string, 0, len(skinAllowedSquadHeroIDs))
	seen := map[string]bool{}
	for _, item := range raw {
		id := strings.ToLower(strings.TrimSpace(item))
		if validSet[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		out = append(out, skinAllowedSquadHeroIDs...)
		seen = map[string]bool{}
		for _, id := range out {
			seen[id] = true
		}
	}
	if hero != "" && hero != "auto" && validSet[hero] && !seen[hero] {
		if len(out) < len(skinAllowedSquadHeroIDs) {
			out = append(out, hero)
		} else {
			out[len(out)-1] = hero
		}
	}
	return out
}

func sanitizeSkinEnum(raw string, allowed []string, fallback string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	for _, a := range allowed {
		if s == a {
			return a
		}
	}
	return fallback
}

func sanitizeSkinSoundEvents(raw []string, def []string) []string {
	if raw == nil {
		return append([]string(nil), def...)
	}
	if len(raw) == 0 {
		return []string{}
	}
	allow := map[string]bool{}
	for _, ev := range skinAllowedSoundEvents {
		allow[ev] = true
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, item := range raw {
		ev := strings.ToLower(strings.TrimSpace(item))
		if allow[ev] && !seen[ev] {
			seen[ev] = true
			out = append(out, ev)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), def...)
	}
	return out
}

func SanitizeSkinMascotMember(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "hajimi"
	}
	for _, id := range skinAllowedSquadHeroIDs {
		if s == id {
			return id
		}
	}
	if s == "luna-lab" || s == "xiaoman" {
		return s
	}
	if skinCustomMascotIDRe.MatchString(s) {
		return s
	}
	return "hajimi"
}

func sanitizeSkinMascotSize(raw string) string {
	return sanitizeSkinEnum(raw, skinAllowedMascotSizes, "standard")
}

func sanitizeSkinWallpaperPreset(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "none" || s == "off" {
		return ""
	}
	if s == "custom" {
		return "custom"
	}
	if _, ok := findWallpaperPreset(s); ok {
		return s
	}
	return ""
}

func sanitizeSkinChatColumnStyle(raw string) string {
	return sanitizeSkinEnum(raw, skinAllowedChatColumnStyles, "none")
}

func sanitizeSkinBadgeText(raw string, maxRunes int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if r < 32 || r == '<' || r == '>' || r == '"' || r == '\'' || r == '`' || r == '&' {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= maxRunes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func defaultTemplateMetaForPack(packID string) (style, code, label string) {
	switch strings.ToLower(strings.TrimSpace(packID)) {
	case "muse":
		return "stardust", "01 M", "MUSE"
	case "carbon-element":
		return "orbital", "06 C", "CARBON"
	case "frost-gold":
		return "orbital", "79 Au", "FROST GOLD"
	case "liquid":
		return "stardust", "02 He", "LIQUID"
	case "obsidian":
		return "orbital", "10 Ne", "OBSIDIAN"
	case "bento":
		return "mural", "印 墨", "PAPER INK"
	case "tonal":
		return "stardust", "03 M3", "TONAL"
	case "catppuccin-mocha", "catppuccin-latte":
		return "petals", "08 M", "MOCHA"
	case "tokyo-night":
		return "orbital", "10 Ne", "TOKYO"
	case "nord":
		return "stardust", "07 N", "NORD"
	case "rose-pine":
		return "petals", "09 R", "ROSE PINE"
	case "kanagawa":
		return "mural", "浮 世", "KANAGAWA"
	case "gruvbox-dark":
		return "mural", "05 G", "GRUVBOX"
	case "dracula":
		return "orbital", "04 D", "DRACULA"
	default:
		return "stardust", "01 O", "OHLAO"
	}
}

func sanitizeSkinWallpaperFit(raw string) string {
	return sanitizeSkinEnum(raw, skinAllowedWallpaperFits, "cover")
}

func sanitizeSkinCursorShape(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "filledbox", "block", "box":
		return "filledBox"
	case "vintage", "underscore":
		return "vintage"
	default:
		return "bar"
	}
}

func NormalizeSkinDIYConfig(in SkinDIYConfig) SkinDIYConfig {
	def := DefaultSkinDIYConfig()
	// 当通过未初始化看板娘字段的 Go 结构体字面量传入时，自动赋予默认开启态
	mascotEnabled := in.MascotEnabled
	mascotQuickSwitch := in.MascotQuickSwitch
	mascotHoverBar := in.MascotHoverBar
	mascotBubble := in.MascotBubble
	if strings.TrimSpace(in.MascotMember) == "" && strings.TrimSpace(in.MascotSize) == "" &&
		!in.MascotEnabled && !in.MascotQuickSwitch && !in.MascotHoverBar && !in.MascotBubble {
		mascotEnabled = true
		mascotQuickSwitch = true
		mascotHoverBar = true
		mascotBubble = true
	}
	mascotMember := SanitizeSkinMascotMember(in.MascotMember)
	mascotSize := sanitizeSkinMascotSize(in.MascotSize)

	splashPreset := sanitizeSkinEnum(in.SplashPreset, allowedSplashPresets, def.SplashPreset)
	splashHero := sanitizeSkinSplashHero(in.SplashHero)
	splashRoster := sanitizeSkinSplashRoster(in.SplashRoster, splashHero)

	rawBannerStyle := strings.ToLower(strings.TrimSpace(in.CliBannerStyle))
	cliBannerStyle := sanitizeSkinEnum(rawBannerStyle, skinAllowedCliBannerStyles, "")
	cliBannerEnabled := in.CLIBannerEnabled
	if cliBannerStyle == "" {
		if cliBannerEnabled {
			switch splashPreset {
			case "arcade-squad":
				cliBannerStyle = "arcade"
			case "frost-gold-crest":
				cliBannerStyle = "crest"
			case "cyber-terminal":
				cliBannerStyle = "cyber"
			default:
				cliBannerStyle = "minimal"
			}
		} else {
			cliBannerStyle = "none"
		}
	} else if cliBannerStyle == "none" {
		if rawBannerStyle == "none" {
			cliBannerEnabled = false
		} else if cliBannerEnabled {
			cliBannerStyle = "minimal"
		}
	} else {
		cliBannerEnabled = true
	}

	soundPack := sanitizeSkinEnum(in.SoundPack, skinAllowedSoundPacks, def.SoundPack)
	soundEnabled := in.SoundEnabled
	soundEvents := sanitizeSkinSoundEvents(in.SoundEvents, def.SoundEvents)
	promptEngine := sanitizeSkinEnum(in.PromptEngine, skinAllowedPromptEngines, def.PromptEngine)

	chatColStyle := strings.ToLower(strings.TrimSpace(in.ChatColumnStyle))
	badgeCode := sanitizeSkinBadgeText(in.BadgeCode, 16)
	badgeLabel := sanitizeSkinBadgeText(in.BadgeLabel, 24)
	homeChatSplit := in.HomeChatSplit
	if chatColStyle == "" && badgeCode == "" && badgeLabel == "" && !in.HomeChatSplit {
		homeChatSplit = true
	}
	_, defCode, defLabel := defaultTemplateMetaForPack(FirstNonEmptyStr(in.PackID, def.PackID))
	if chatColStyle == "" {
		chatColStyle = "none"
	} else {
		chatColStyle = sanitizeSkinEnum(chatColStyle, skinAllowedChatColumnStyles, "none")
	}
	if badgeCode == "" {
		badgeCode = defCode
	}
	if badgeLabel == "" {
		badgeLabel = defLabel
	}

	petType := strings.ToLower(strings.TrimSpace(in.PetType))
	switch petType {
	case "3d":
		mascotEnabled = true
		in.ComposerPetDisabled = true
	case "codex":
		mascotEnabled = true
		in.ComposerPetDisabled = true
	case "pixel":
		mascotEnabled = false
		in.ComposerPetDisabled = false
	case "live2d":
		mascotEnabled = true
		in.ComposerPetDisabled = true
	case "off":
		mascotEnabled = false
		in.ComposerPetDisabled = true
	default:
		if mascotEnabled {
			petType = "3d"
			in.ComposerPetDisabled = true
		} else if !in.ComposerPetDisabled && strings.TrimSpace(in.PixelPetPluginID) != "" {
			petType = "pixel"
		} else {
			petType = "off"
		}
	}

	out := SkinDIYConfig{
		PackID:                    strings.ToLower(strings.TrimSpace(in.PackID)),
		TemplateName:              sanitizeSkinBadgeText(in.TemplateName, 40),
		AccentOverride:            SanitizeSkinHexColor(in.AccentOverride),
		FontFamily:                sanitizeSkinFontFamily(in.FontFamily),
		FontSize:                  clampSkinInt(in.FontSize, 12, 18, def.FontSize),
		FontLigatures:             in.FontLigatures,
		BorderRadius:              clampSkinInt(in.BorderRadius, 0, 18, 0),
		GlassBlur:                 clampSkinInt(in.GlassBlur, 0, 24, 0),
		BgOpacity:                 clampSkinInt(in.BgOpacity, 50, 100, 100),
		WallpaperPreset:           sanitizeSkinWallpaperPreset(in.WallpaperPreset),
		WallpaperURL:              SanitizeSkinWallpaperURL(in.WallpaperURL),
		ChatWallpaperURL:          SanitizeSkinWallpaperURL(in.ChatWallpaperURL),
		WallpaperFit:              sanitizeSkinWallpaperFit(in.WallpaperFit),
		ChatColumnStyle:           chatColStyle,
		BadgeCode:                 badgeCode,
		BadgeLabel:                badgeLabel,
		HomeChatSplit:             homeChatSplit,
		ComposerPetDisabled:       in.ComposerPetDisabled,
		SmoothCursor:              in.SmoothCursor,
		WindowAcrylic:             in.WindowAcrylic,
		RetroCRT:                  in.RetroCRT,
		CursorShape:               sanitizeSkinCursorShape(in.CursorShape),
		CustomCSS:                 SanitizeSkinCustomCSS(in.CustomCSS),
		SplashEnabled:             in.SplashEnabled,
		SplashPreset:              splashPreset,
		SplashDurationMs:          clampSkinInt(in.SplashDurationMs, 800, 5000, def.SplashDurationMs),
		SplashTitle:               sanitizeSkinSplashTitle(in.SplashTitle),
		SplashHero:                splashHero,
		SplashRoster:              splashRoster,
		SplashMediaDataURL:        sanitizeSkinSplashDataURL(in.SplashMediaDataURL),
		SplashMediaURL:            SanitizeSkinSplashMediaURL(in.SplashMediaURL),
		CLIBannerEnabled:          cliBannerEnabled,
		CliBannerStyle:            cliBannerStyle,
		SoundEnabled:              soundEnabled,
		SoundPack:                 soundPack,
		SoundEvents:               soundEvents,
		PromptEngine:              promptEngine,
		MascotEnabled:             mascotEnabled,
		MascotMember:              mascotMember,
		MascotQuickSwitch:         mascotQuickSwitch,
		MascotHoverBar:            mascotHoverBar,
		MascotBubble:              mascotBubble,
		MascotSize:                mascotSize,
		PetType:                   petType,
		CodexPetID:                sanitizeSkinBadgeText(in.CodexPetID, 64),
		PixelPetPluginID:          SanitizeAGPluginID(in.PixelPetPluginID),
		DesktopOverlay:            in.DesktopOverlay,
		MascotVideoDir:            strings.TrimSpace(in.MascotVideoDir),
		SplashVideoDir:            strings.TrimSpace(in.SplashVideoDir),
		SplashVideoFile:           filepath.Base(strings.TrimSpace(in.SplashVideoFile)),
		InstalledWorkshopID:       strings.TrimSpace(in.InstalledWorkshopID),
		MigratedV26Default:        in.MigratedV26Default,
		MigratedV35DesktopOverlay: in.MigratedV35DesktopOverlay,
	}

	if out.SplashVideoFile == "." || out.SplashVideoFile == string(os.PathSeparator) {
		out.SplashVideoFile = ""
	}
	style := strings.ToLower(strings.TrimSpace(in.StatuslineStyle))
	validStyle := false
	for _, s := range allowedStatuslineStyles {
		if style == s {
			validStyle = true
			break
		}
	}
	if !validStyle {
		style = def.StatuslineStyle
	}
	out.StatuslineStyle = style
	out.StatuslineTheme = memory.NormalizeStatuslineTheme(in.StatuslineTheme)

	allowedModSet := map[string]bool{}
	for _, m := range allowedStatuslineMods {
		allowedModSet[m] = true
	}
	if in.StatuslineModules == nil {
		out.StatuslineModules = append([]string(nil), def.StatuslineModules...)
	} else {
		mods := make([]string, 0, len(in.StatuslineModules))
		seen := map[string]bool{}
		for _, m := range in.StatuslineModules {
			nm := strings.ToLower(strings.TrimSpace(m))
			if allowedModSet[nm] && !seen[nm] {
				seen[nm] = true
				mods = append(mods, nm)
			}
		}
		if len(mods) == 0 {
			mods = append([]string(nil), def.StatuslineModules...)
		}
		out.StatuslineModules = mods
	}

	if in.Palette != nil {
		pal := &skinDIYPaletteOverride{
			Background:       SanitizeSkinHexColor(FirstNonEmptyStr(in.Palette.Background, in.Palette.BG)),
			Surface:          SanitizeSkinHexColor(FirstNonEmptyStr(in.Palette.Surface, in.Palette.Sidebar)),
			Card:             SanitizeSkinHexColor(in.Palette.Card),
			Foreground:       SanitizeSkinHexColor(FirstNonEmptyStr(in.Palette.Foreground, in.Palette.FG)),
			Muted:            SanitizeSkinHexColor(in.Palette.Muted),
			Accent:           SanitizeSkinHexColor(FirstNonEmptyStr(in.Palette.Primary, in.Palette.Accent)),
			AccentForeground: SanitizeSkinHexColor(in.Palette.AccentForeground),
			Secondary:        SanitizeSkinHexColor(in.Palette.Secondary),
			Border:           SanitizeSkinHexColor(in.Palette.Border),
		}
		if pal.Background != "" || pal.Surface != "" || pal.Card != "" || pal.Foreground != "" || pal.Muted != "" || pal.Accent != "" || pal.AccentForeground != "" || pal.Secondary != "" || pal.Border != "" {
			out.Palette = pal
		}
	}
	return out
}

func SkinDIYFilePath() string {
	return filepath.Join(SkinDataRootDir(), "skin-diy.json")
}

// rawJSONMascotEnabledOverride 提取请求中显式提交的 mascotEnabled（顶层或 diy 子对象），
// 并报告是否同时显式提交了 petType。显式开关与继承的 petType 冲突时以显式开关为准。
func rawJSONMascotEnabledOverride(raw []byte) (enabled bool, present bool, petTypePresent bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false, false, false
	}
	check := func(obj map[string]json.RawMessage) {
		if v, ok := obj["mascotEnabled"]; ok {
			var bv bool
			if json.Unmarshal(v, &bv) == nil {
				enabled, present = bv, true
			}
		}
		if _, ok := obj["petType"]; ok {
			petTypePresent = true
		}
	}
	check(m)
	if subRaw, ok := m["diy"]; ok && len(subRaw) > 2 {
		var sub map[string]json.RawMessage
		if json.Unmarshal(subRaw, &sub) == nil {
			check(sub)
		}
	}
	return enabled, present, petTypePresent
}

func rawJSONHasAnyMascotKey(raw []byte) bool {
	if len(bytes.TrimSpace(raw)) == 0 {
		return false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	checkMap := func(obj map[string]json.RawMessage) bool {
		for _, k := range []string{"mascotEnabled", "mascotMember", "mascotQuickSwitch", "mascotHoverBar", "mascotBubble", "mascotSize", "petType", "codexPetId", "pixelPetPluginId", "desktopOverlay"} {
			if _, ok := obj[k]; ok {
				return true
			}
		}
		return false
	}
	if checkMap(m) {
		return true
	}
	if subRaw, ok := m["diy"]; ok && len(subRaw) > 2 {
		var sub map[string]json.RawMessage
		if json.Unmarshal(subRaw, &sub) == nil && checkMap(sub) {
			return true
		}
	}
	return false
}

// overlayMascotPrefsFromAntigravityJSON 从 Antigravity user/config.json 读取看板娘字段并无损叠加至 DIY 配置，实现双向一致。
func overlayMascotPrefsFromAntigravityJSON(rawAG string, dst *SkinDIYConfig) {
	if strings.TrimSpace(rawAG) == "" || dst == nil {
		return
	}
	if v, ok := SkinJSONCGetStringField(rawAG, "mascotMember"); ok && strings.TrimSpace(v) != "" {
		dst.MascotMember = SanitizeSkinMascotMember(v)
	}
	if v, ok := SkinJSONCGetStringField(rawAG, "mascotSize"); ok && strings.TrimSpace(v) != "" {
		dst.MascotSize = sanitizeSkinMascotSize(v)
	}
	parseBoolField := func(doc, key string) (bool, bool) {
		r, ok := skinJSONCGetRawField(doc, key)
		if !ok {
			return false, false
		}
		var bv bool
		if json.Unmarshal([]byte(r), &bv) != nil {
			return false, false
		}
		return bv, true
	}
	if bv, ok := parseBoolField(rawAG, "mascotQuickSwitch"); ok {
		dst.MascotQuickSwitch = bv
	}
	if bv, ok := parseBoolField(rawAG, "mascotHoverBar"); ok {
		dst.MascotHoverBar = bv
	}
	if bv, ok := parseBoolField(rawAG, "mascotBubble"); ok {
		dst.MascotBubble = bv
	}
	if modRaw, hasMod := skinJSONCGetRawField(rawAG, "modules"); hasMod && strings.TrimSpace(modRaw) != "" {
		if bv, ok := parseBoolField(modRaw, "mascotPet"); ok {
			dst.MascotEnabled = bv
		}
	}
}

func loadCustomMascotsFromAntigravity() []map[string]any {
	byID := map[string]map[string]any{}
	order := make([]string, 0, 8)
	addItem := func(id, name, roleTitle, accent, greeting string) {
		cleanID := SanitizeSkinMascotMember(id)
		if !strings.HasPrefix(cleanID, "custom-") {
			return
		}
		if _, exists := byID[cleanID]; !exists {
			order = append(order, cleanID)
		}
		byID[cleanID] = map[string]any{
			"id":        cleanID,
			"name":      FirstNonEmptyStr(name, "自定义看板娘"),
			"roleTitle": FirstNonEmptyStr(roleTitle, "自定义角色"),
			"accent":    FirstNonEmptyStr(SanitizeSkinHexColor(accent), "#38BDF8"),
			"greeting":  strings.TrimSpace(greeting),
			"isCustom":  true,
		}
	}
	if deps.ListCustomMascots != nil {
		for _, cm := range deps.ListCustomMascots() {
			addItem(cm.ID, cm.Name, cm.RoleTitle, cm.Accent, cm.Greeting)
		}
	}
	petsPath := filepath.Join(filepath.Dir(AgThemeUserConfigPath()), "custom-pets.json")
	if raw, err := os.ReadFile(petsPath); err == nil && len(bytes.TrimSpace(raw)) > 0 {
		var list []map[string]any
		if json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF")), &list) == nil {
			for _, it := range list {
				idStr, _ := it["id"].(string)
				nameStr, _ := it["name"].(string)
				roleStr, _ := it["roleTitle"].(string)
				accStr, _ := it["accent"].(string)
				greetStr, _ := it["greeting"].(string)
				if _, exists := byID[SanitizeSkinMascotMember(idStr)]; !exists {
					addItem(idStr, nameStr, roleStr, accStr, greetStr)
				}
			}
		}
	}
	out := make([]map[string]any, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out
}

func LoadSkinDIYConfig() SkinDIYConfig {
	p := SkinDIYFilePath()
	cfgDIY := DefaultSkinDIYConfig()

	diyStat, diyStatErr := os.Stat(p)
	var rawDIYBytes []byte
	hadFile := false
	if diyStatErr == nil {
		if b, rerr := os.ReadFile(p); rerr == nil {
			rawDIYBytes = b
			if json.Unmarshal(b, &cfgDIY) == nil {
				hadFile = true
			} else {
				cfgDIY = DefaultSkinDIYConfig()
			}
		}
	}

	// v2.6.0 一次性安全平滑迁移：旧配置若仍停留在老默认值 "liquid"（或空）且未手动安装工坊项，
	// 仅迁移一次至默认 "muse" 并标记 MigratedV26Default=true，用户后续可随时自由切回 "liquid"。
	if hadFile && !cfgDIY.MigratedV26Default {
		needSave := false
		if (cfgDIY.PackID == "" || strings.EqualFold(cfgDIY.PackID, "liquid")) && strings.TrimSpace(cfgDIY.InstalledWorkshopID) == "" {
			cfgDIY.PackID = "muse"
			needSave = true
		}
		cfgDIY.MigratedV26Default = true
		if needSave {
			_, _ = SaveSkinDIYConfig(cfgDIY)
		}
	}

	// v3.5.1 一次性平滑迁移：老配置文件未写入 desktopOverlay 字段时默认开启全电脑屏幕透明悬浮桌宠，
	// 用户后续在「外观 → 桌宠」手动关闭后不再覆盖。
	if hadFile && !cfgDIY.MigratedV35DesktopOverlay {
		if cfgDIY.MascotEnabled && cfgDIY.PetType != "pixel" && cfgDIY.PetType != "off" {
			cfgDIY.DesktopOverlay = true
		}
		cfgDIY.MigratedV35DesktopOverlay = true
		_, _ = SaveSkinDIYConfig(cfgDIY)
	}

	// 双向对齐：当 Antigravity user/config.json 存在且比 skin-diy.json 更新（用户在内置 Craft 面板改了看板娘设置），
	// 或旧版 skin-diy.json 尚未写入看板娘字段时，自动从 user/config.json 同步最新看板娘状态。
	agPath := AgThemeUserConfigPath()
	if agStat, agErr := os.Stat(agPath); agErr == nil {
		diyHasMascot := rawJSONHasAnyMascotKey(rawDIYBytes)
		if diyStatErr != nil || !diyHasMascot || agStat.ModTime().After(diyStat.ModTime()) {
			overlayMascotPrefsFromAntigravityJSON(fsutil.ReadFileString(agPath), &cfgDIY)
		}
	}

	return NormalizeSkinDIYConfig(cfgDIY)
}

func SaveSkinDIYConfig(diy SkinDIYConfig) (SkinDIYConfig, error) {
	clean := NormalizeSkinDIYConfig(diy)
	clean.MigratedV26Default = true
	clean.MigratedV35DesktopOverlay = true
	clean.UpdatedAt = time.Now().Format(time.RFC3339)
	b, err := fsutil.MarshalJSONPrettyNoEscape(clean)
	if err != nil {
		return clean, err
	}
	if err := fsutil.AtomicWriteFile(SkinDIYFilePath(), b, 0o600); err != nil {
		return clean, err
	}
	return clean, nil
}

func effectivePackWithDIY(base CraftSkinPack, diy SkinDIYConfig) CraftSkinPack {
	p := base
	p.Swatches = append([]string(nil), base.Swatches...)
	p.ANSI.Palette = append([]string(nil), base.ANSI.Palette...)

	if diy.Palette != nil {
		if diy.Palette.Background != "" {
			p.Background = diy.Palette.Background
			if len(p.Swatches) > 0 {
				p.Swatches[0] = p.Background
			}
		}
		if diy.Palette.Surface != "" {
			p.Surface = diy.Palette.Surface
			if len(p.Swatches) > 1 {
				p.Swatches[1] = p.Surface
			}
		}
		if diy.Palette.Card != "" {
			p.Card = diy.Palette.Card
		}
		if diy.Palette.Foreground != "" {
			p.Foreground = diy.Palette.Foreground
		}
		if diy.Palette.Muted != "" {
			p.Muted = diy.Palette.Muted
		}
		if diy.Palette.Border != "" {
			p.Border = diy.Palette.Border
		}
		if diy.Palette.Accent != "" {
			p.Accent = diy.Palette.Accent
			if len(p.Swatches) > 2 {
				p.Swatches[2] = p.Accent
			}
		}
		if diy.Palette.AccentForeground != "" {
			p.AccentForeground = diy.Palette.AccentForeground
		}
		if diy.Palette.Secondary != "" {
			p.Secondary = diy.Palette.Secondary
			if len(p.Swatches) > 3 {
				p.Swatches[3] = p.Secondary
			}
		}
	}
	if diy.AccentOverride != "" {
		p.Accent = diy.AccentOverride
		if len(p.Swatches) > 2 {
			p.Swatches[2] = diy.AccentOverride
		}
	}
	return p
}

func renderSkinStatuslinePreview(diy SkinDIYConfig) string {
	modelSample := "active-model"
	s := host.SettingsSnapshot()
	for _, m := range s.PlatformModels {
		if strings.TrimSpace(m) != "" {
			modelSample = strings.TrimSpace(m)
			break
		}
	}
	brandTag := skinBrandUpper()
	sample := map[string]string{
		"brand":   brandTag,
		"group":   "主力组",
		"cache":   "缓存 93%",
		"balance": "余额 $48.50",
		"model":   modelSample,
		"ctxbar":  "████░░ 42%",
		"git":     "git:main",
		"cost":    "今日 $0.36",
	}
	parts := make([]string, 0, len(diy.StatuslineModules))
	for _, m := range diy.StatuslineModules {
		if txt, ok := sample[m]; ok {
			parts = append(parts, txt)
		}
	}
	if len(parts) == 0 {
		parts = []string{brandTag, "主力组", "缓存 93%"}
	}
	switch diy.StatuslineStyle {
	case "powerline":
		return " " + strings.Join(parts, "  ") + " "
	case "minimal":
		return strings.Join(parts, " | ")
	case "neon":
		return "✦ [" + strings.Join(parts, "] · [") + "]"
	default: // pill
		return "⚡ " + strings.Join(parts, " · ")
	}
}

// ---------- 3. 状态持久化与备份清单 (%APPDATA%/AGHub/skin-*) ----------

var (
	SkinMu                    sync.Mutex
	skinHookMu                sync.RWMutex
	skinCheckProcessRunningFn func(string) bool
)

func getSkinProcessChecker() func(string) bool {
	skinHookMu.RLock()
	fn := skinCheckProcessRunningFn
	skinHookMu.RUnlock()
	if fn == nil {
		return host.IsProcessRunning
	}
	return fn
}

func SetSkinProcessCheckerForTest(fn func(string) bool) func() {
	skinHookMu.Lock()
	prev := skinCheckProcessRunningFn
	skinCheckProcessRunningFn = fn
	skinHookMu.Unlock()
	return func() {
		skinHookMu.Lock()
		skinCheckProcessRunningFn = prev
		skinHookMu.Unlock()
	}
}

type SkinPersistedState struct {
	ActivePack           string              `json:"activePack"`
	ActiveSuiteID        string              `json:"activeSuiteId,omitempty"`
	ActiveWallpaperID    string              `json:"activeWallpaperId,omitempty"`
	ActiveSplashID       string              `json:"activeSplashId,omitempty"`
	ActiveAgThemePlugin  string              `json:"activeAgThemePlugin,omitempty"`
	ActiveAgThemeVariant string              `json:"activeAgThemeVariant,omitempty"`
	IncludeElectron      bool                `json:"includeElectron"`
	AppliedTargets       map[string]string   `json:"appliedTargets,omitempty"`
	AppliedScopes        map[string]bool     `json:"appliedScopes,omitempty"`
	InstalledWorkshopIDs  []string            `json:"installedWorkshopIds,omitempty"`
	InstalledSkinPackIDs  []string            `json:"installedSkinPackIds,omitempty"`
	InstalledWallpaperIDs []string            `json:"installedWallpaperIds,omitempty"`
	InstalledMascotIDs    []string            `json:"installedMascotIds,omitempty"`
	WorkshopItemScopes    map[string][]string `json:"workshopItemScopes,omitempty"`
	UpdatedAt             string              `json:"updatedAt,omitempty"`
}

type skinBackupRecord struct {
	TargetID                 string            `json:"targetId"`
	ConfigPath               string            `json:"configPath"`
	Existed                  bool              `json:"existed"`
	BackupFile               string            `json:"backupFile,omitempty"`
	SecondaryPath            string            `json:"secondaryPath,omitempty"`
	SecondaryExisted         bool              `json:"secondaryExisted,omitempty"`
	SecondaryBackupFile      string            `json:"secondaryBackupFile,omitempty"`
	OrigTheme                string            `json:"origTheme,omitempty"`
	OrigHadTheme             bool              `json:"origHadTheme,omitempty"`
	OrigPreset               string            `json:"origPreset,omitempty"`
	OrigHadPreset            bool              `json:"origHadPreset,omitempty"`
	OrigDarkPreset           string            `json:"origDarkPreset,omitempty"`
	OrigHadDarkPreset        bool              `json:"origHadDarkPreset,omitempty"`
	OrigSplashPreset         string            `json:"origSplashPreset,omitempty"`
	OrigHadSplashPreset      bool              `json:"origHadSplashPreset,omitempty"`
	OrigThemeVarsRaw         string            `json:"origThemeVarsRaw,omitempty"`
	OrigHadThemeVars         bool              `json:"origHadThemeVars,omitempty"`
	OrigDarkThemeVarsRaw     string            `json:"origDarkThemeVarsRaw,omitempty"`
	OrigHadDarkThemeVars     bool              `json:"origDarkThemeVarsRawPresent,omitempty"`
	OrigSplashRaw            string            `json:"origSplashRaw,omitempty"`
	OrigHadSplash            bool              `json:"origHadSplash,omitempty"`
	OrigBootSplashRaw        string            `json:"origBootSplashRaw,omitempty"`
	OrigHadBootSplash        bool              `json:"origHadBootSplash,omitempty"`
	OrigHadEnabled           bool              `json:"origHadEnabled,omitempty"`
	OrigHadModules           bool              `json:"origHadModules,omitempty"`
	OrigMascotPetRaw         string            `json:"origMascotPetRaw,omitempty"`
	OrigHadMascotPet         bool              `json:"origHadMascotPet,omitempty"`
	OrigMascotMemberRaw      string            `json:"origMascotMemberRaw,omitempty"`
	OrigHadMascotMember      bool              `json:"origHadMascotMember,omitempty"`
	OrigMascotQuickSwitchRaw string            `json:"origMascotQuickSwitchRaw,omitempty"`
	OrigHadMascotQuickSwitch bool              `json:"origHadMascotQuickSwitch,omitempty"`
	OrigMascotHoverBarRaw    string            `json:"origMascotHoverBarRaw,omitempty"`
	OrigHadMascotHoverBar    bool              `json:"origHadMascotHoverBar,omitempty"`
	OrigMascotBubbleRaw      string            `json:"origMascotBubbleRaw,omitempty"`
	OrigHadMascotBubble      bool              `json:"origHadMascotBubble,omitempty"`
	OrigMascotSizeRaw        string            `json:"origMascotSizeRaw,omitempty"`
	OrigHadMascotSize        bool              `json:"origHadMascotSize,omitempty"`
	OrigOMPPaletteRaw        string            `json:"origOmpPaletteRaw,omitempty"`
	OrigHadOMPPalette        bool              `json:"origHadOmpPalette,omitempty"`
	RecordedOrigFields       map[string]bool   `json:"recordedOrigFields,omitempty"`
	OrigPresentFields        map[string]bool   `json:"origPresentFields,omitempty"`
	OrigRawFields            map[string]string `json:"origRawFields,omitempty"`
	AppliedScopes            map[string]bool   `json:"appliedScopes,omitempty"`
	SecondaryLastSHA256      string            `json:"secondaryLastSha256,omitempty"`
	LastWrittenSHA256        string            `json:"lastWrittenSha256,omitempty"`
	CreatedFiles             []string          `json:"createdFiles,omitempty"`
	ElectronBackupPath       string            `json:"electronBackupPath,omitempty"`
	ElectronTargetPath       string            `json:"electronTargetPath,omitempty"`
	SavedAt                  string            `json:"savedAt"`
}

type skinBackupManifest struct {
	Records map[string]skinBackupRecord `json:"records"`
}

func SkinDataRootDir() string {
	base := strings.TrimSpace(host.AppDataDir())
	if base == "" {
		if runtime.GOOS == "windows" {
			base = filepath.Join(host.HomeDir(), "AppData", "Roaming")
		} else {
			base = filepath.Join(host.HomeDir(), ".config")
		}
	}
	return filepath.Join(base, host.AppName())
}

func SkinStateFilePath() string {
	return filepath.Join(SkinDataRootDir(), "skin-state.json")
}

func skinBackupsDir() string {
	return filepath.Join(SkinDataRootDir(), "skin-backups")
}

func skinManifestPath() string {
	return filepath.Join(skinBackupsDir(), "manifest.json")
}

func LoadSkinPersistedState() SkinPersistedState {
	var st SkinPersistedState
	if b, err := os.ReadFile(SkinStateFilePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.AppliedTargets == nil {
		st.AppliedTargets = map[string]string{}
	}
	if st.AppliedScopes == nil {
		st.AppliedScopes = map[string]bool{}
	}
	if st.WorkshopItemScopes == nil {
		st.WorkshopItemScopes = map[string][]string{}
	}
	return st
}

func saveSkinPersistedState(st SkinPersistedState) error {
	st.UpdatedAt = time.Now().Format(time.RFC3339)
	b, err := fsutil.MarshalJSONPrettyNoEscape(st)
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(SkinStateFilePath(), b, 0o600)
}

func LoadSkinBackupManifest() skinBackupManifest {
	var m skinBackupManifest
	if b, err := os.ReadFile(skinManifestPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	if m.Records == nil {
		m.Records = map[string]skinBackupRecord{}
	}
	return m
}

func saveSkinBackupManifest(m skinBackupManifest) error {
	if m.Records == nil {
		m.Records = map[string]skinBackupRecord{}
	}
	b, err := fsutil.MarshalJSONPrettyNoEscape(m)
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(skinManifestPath(), b, 0o600)
}

func skinSHA256Bytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func skinSHA256File(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return skinSHA256Bytes(b)
}

func AppendUniqueString(list []string, item string) []string {
	return textutil.AppendUniqueString(list, item)
}

func ensureSkinConfigBackup(mf *skinBackupManifest, targetID, cfgPath string) (skinBackupRecord, error) {
	if rec, ok := mf.Records[targetID]; ok {
		if rec.ConfigPath == "" {
			rec.ConfigPath = cfgPath
		}
		return rec, nil
	}
	rec := skinBackupRecord{
		TargetID:   targetID,
		ConfigPath: cfgPath,
		SavedAt:    time.Now().Format(time.RFC3339),
	}
	if cfgPath != "" && fsutil.Exists(cfgPath) {
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			return rec, err
		}
		if err := os.MkdirAll(skinBackupsDir(), 0o700); err != nil {
			return rec, err
		}
		bakFile := filepath.Join(skinBackupsDir(), targetID+"_"+filepath.Base(cfgPath)+".orig")
		if err := fsutil.AtomicWriteFile(bakFile, raw, 0o600); err != nil {
			return rec, err
		}
		rec.Existed = true
		rec.BackupFile = bakFile
	}
	mf.Records[targetID] = rec
	return rec, nil
}

func ensureSkinSecondaryBackup(rec *skinBackupRecord, targetID, secPath string) error {
	if rec.SecondaryPath != "" {
		return nil
	}
	rec.SecondaryPath = secPath
	if secPath != "" && fsutil.Exists(secPath) {
		raw, err := os.ReadFile(secPath)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(skinBackupsDir(), 0o700); err != nil {
			return err
		}
		bakFile := filepath.Join(skinBackupsDir(), targetID+"_sec_"+filepath.Base(secPath)+".orig")
		if err := fsutil.AtomicWriteFile(bakFile, raw, 0o600); err != nil {
			return err
		}
		rec.SecondaryExisted = true
		rec.SecondaryBackupFile = bakFile
	}
	return nil
}

// ---------- 4. 保注释、保未知字段 JSON / JSONC 顶层局部编辑器（委托 internal/core/jsonc） ----------

func skinNormalizeJSONCToJSON(s string) string { return jsonc.NormalizeToJSON(s) }

func skinJSONCParseObject(s string) (int, int, []jsonc.Prop, error) { return jsonc.ParseObject(s) }

func skinMarshalInlineValue(v any, indent string) (string, error) {
	return jsonc.MarshalInlineValue(v, indent)
}

func skinJSONCGetRawField(content, key string) (string, bool) { return jsonc.GetRawField(content, key) }

func SkinJSONCGetStringField(content, key string) (string, bool) {
	return jsonc.GetStringField(content, key)
}

func skinJSONCSetRawField(content, key, rawValJSON, defaultIndent string) (string, error) {
	return jsonc.SetRawField(content, key, rawValJSON, defaultIndent)
}

func SkinJSONCSetField(content, key string, val any, defaultIndent string) (string, error) {
	return jsonc.SetField(content, key, val, defaultIndent)
}

func skinJSONCDeleteField(content, key string) (string, error) {
	return jsonc.DeleteField(content, key)
}
