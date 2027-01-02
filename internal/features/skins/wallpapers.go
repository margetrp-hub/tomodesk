package skins

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ohlao/tomodesk/internal/core/clientpaths"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
)

const (
	builtinWallpaperWidth  = 1280
	builtinWallpaperHeight = 800
)

type WallpaperPresetDTO struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Subtitle   string   `json:"subtitle"`
	Mode       string   `json:"mode"` // "light" | "dark"
	PackID     string   `json:"packId"`
	Colors     []string `json:"colors"`
	PreviewURL string   `json:"previewUrl"`
	Installed  bool     `json:"installed"`
}

type craftSuiteDTO struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Subtitle         string   `json:"subtitle"`
	Summary          string   `json:"summary"`
	Mode             string   `json:"mode"`
	PackID           string   `json:"packId"`
	WallpaperPreset  string   `json:"wallpaperPreset"`
	WallpaperFit     string   `json:"wallpaperFit"`
	ChatColumnStyle  string   `json:"chatColumnStyle"`
	BadgeCode        string   `json:"badgeCode"`
	BadgeLabel       string   `json:"badgeLabel"`
	HomeChatSplit    bool     `json:"homeChatSplit"`
	BgOpacity        int      `json:"bgOpacity"`
	GlassBlur        int      `json:"glassBlur"`
	SplashPreset     string   `json:"splashPreset"`
	SplashHero       string   `json:"splashHero"`
	SplashTitle      string   `json:"splashTitle"`
	CliBannerStyle   string   `json:"cliBannerStyle"`
	FontFamily       string   `json:"fontFamily"`
	SmoothCursor     bool     `json:"smoothCursor"`
	WindowAcrylic    bool     `json:"windowAcrylic"`
	CursorShape      string   `json:"cursorShape"`
	StatuslineStyle  string   `json:"statuslineStyle"`
	SoundPack        string   `json:"soundPack"`
	PromptEngine     string   `json:"promptEngine"`
	Swatches         []string `json:"swatches"`
	DefaultScopes    []string `json:"defaultScopes"`
	SupportedClients []string `json:"supportedClients"`
	PreviewURL       string   `json:"previewUrl"`
	Installed        bool     `json:"installed"`
}

var (
	wallpaperGenMu        sync.Mutex
	approvedPickedMediaMu sync.RWMutex
	approvedPickedMedia   = map[string]string{}
	skinPickFileFn        func(string) (string, error)
)

func SetSkinPickFileForTest(fn func(string) (string, error)) func() {
	skinHookMu.Lock()
	prev := skinPickFileFn
	skinPickFileFn = fn
	skinHookMu.Unlock()
	return func() {
		skinHookMu.Lock()
		skinPickFileFn = prev
		skinHookMu.Unlock()
	}
}

func getSkinPickFileFn() func(string) (string, error) {
	skinHookMu.RLock()
	fn := skinPickFileFn
	skinHookMu.RUnlock()
	if fn == nil {
		return host.PickSkinMediaFile
	}
	return fn
}

var officialWallpaperPresets = []WallpaperPresetDTO{
	{
		ID:         "muse-porcelain-mist",
		Name:       "栖白瓷雾",
		Subtitle:   "纯净瓷白 · 极细晨雾光晕",
		Mode:       "light",
		PackID:     "muse",
		Colors:     []string{"#FFFFFF", "#FAFAFA", "#E4E4E7", "#18181B"},
		PreviewURL: "/api/skins/wallpaper-preview?id=muse-porcelain-mist",
	},
	{
		ID:         "carbon-orbital-glow",
		Name:       "石墨星轨",
		Subtitle:   "柔石墨暗底 · 暖金与靛蓝星轨",
		Mode:       "dark",
		PackID:     "carbon-element",
		Colors:     []string{"#17181C", "#1B1C20", "#4C7CF0", "#E2C07D"},
		PreviewURL: "/api/skins/wallpaper-preview?id=carbon-orbital-glow",
	},
	{
		ID:         "frost-gold-atelier",
		Name:       "霜降黑金流光",
		Subtitle:   "深曜黑底 · 暖金斜切微光",
		Mode:       "dark",
		PackID:     "frost-gold",
		Colors:     []string{"#0B0A08", "#19150E", "#E2BE68", "#8C6D32"},
		PreviewURL: "/api/skins/wallpaper-preview?id=frost-gold-atelier",
	},
	{
		ID:         "liquid-ice-aurora",
		Name:       "液态冰晶折光",
		Subtitle:   "冰蓝浅底 · 柔光玻璃折射",
		Mode:       "light",
		PackID:     "liquid",
		Colors:     []string{"#F4F9FF", "#DFECFA", "#7CC4FA", "#007AFF"},
		PreviewURL: "/api/skins/wallpaper-preview?id=liquid-ice-aurora",
	},
	{
		ID:         "arcade-cyber-grid",
		Name:       "街机赛博网格",
		Subtitle:   "极夜深黑 · 紫青透视网格",
		Mode:       "dark",
		PackID:     "obsidian",
		Colors:     []string{"#05060D", "#120E29", "#A78BFA", "#38BDF8"},
		PreviewURL: "/api/skins/wallpaper-preview?id=arcade-cyber-grid",
	},
	{
		ID:         "warm-paper-ink",
		Name:       "素构宣纸水墨",
		Subtitle:   "暖米宣纸 · 远山淡墨层次",
		Mode:       "light",
		PackID:     "bento",
		Colors:     []string{"#FAF7F2", "#EFE9DE", "#C9C0B1", "#78716C"},
		PreviewURL: "/api/skins/wallpaper-preview?id=warm-paper-ink",
	},
	{
		ID:         "mocha-starlight",
		Name:       "摩卡暗夜星云",
		Subtitle:   "丝绒摩卡 · 薰衣草柔雾星云",
		Mode:       "dark",
		PackID:     "catppuccin-mocha",
		Colors:     []string{"#181825", "#1E1E2E", "#CBA6F7", "#89B4FA"},
		PreviewURL: "/api/skins/wallpaper-preview?id=mocha-starlight",
	},
	{
		ID:         "tokyo-neon-rain",
		Name:       "东京极夜微光",
		Subtitle:   "靛青夜幕 · 斜向霓虹散景",
		Mode:       "dark",
		PackID:     "tokyo-night",
		Colors:     []string{"#16161E", "#24283B", "#7AA2F7", "#BB9AF7"},
		PreviewURL: "/api/skins/wallpaper-preview?id=tokyo-neon-rain",
	},
	{
		ID:         "nord-glacier",
		Name:       "北欧极地冰川",
		Subtitle:   "极地岩灰 · 冰川冷蓝层峦",
		Mode:       "dark",
		PackID:     "nord",
		Colors:     []string{"#242933", "#2E3440", "#88C0D0", "#5E81AC"},
		PreviewURL: "/api/skins/wallpaper-preview?id=nord-glacier",
	},
	{
		ID:         "rose-pine-dusk",
		Name:       "松烟玫瑰暮色",
		Subtitle:   "松烟暗紫 · 暮粉柔和天际",
		Mode:       "dark",
		PackID:     "rose-pine",
		Colors:     []string{"#191724", "#26233A", "#EBBCBA", "#C4A7E7"},
		PreviewURL: "/api/skins/wallpaper-preview?id=rose-pine-dusk",
	},
}

// CoreBuiltinWallpaperIDs defines the 4 curated core wallpapers pre-installed locally.
// Additional wallpapers are offered on-demand via the Workshop.
var CoreBuiltinWallpaperIDs = []string{
	"muse-porcelain-mist",
	"carbon-orbital-glow",
	"liquid-ice-aurora",
	"frost-gold-atelier",
}

// CoreBuiltinSuiteIDs defines the 4 curated core full-client suites matching CoreBuiltinSkinPackIDs.
var CoreBuiltinSuiteIDs = []string{
	"suite-muse-porcelain",
	"suite-carbon-element",
	"suite-liquid-ice",
	"suite-frost-gold",
}

func IsCoreBuiltinWallpaper(id string) bool {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, cid := range CoreBuiltinWallpaperIDs {
		if cid == norm {
			return true
		}
	}
	return false
}

func IsCoreBuiltinSuite(id string) bool {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, cid := range CoreBuiltinSuiteIDs {
		if cid == norm {
			return true
		}
	}
	return false
}

func BuiltinWallpaperPresets() []WallpaperPresetDTO {
	out := make([]WallpaperPresetDTO, len(officialWallpaperPresets))
	for i, p := range officialWallpaperPresets {
		cp := p
		cp.Colors = append([]string(nil), p.Colors...)
		out[i] = cp
	}
	return out
}

func findWallpaperPreset(id string) (WallpaperPresetDTO, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, p := range officialWallpaperPresets {
		if p.ID == norm {
			cp := p
			cp.Colors = append([]string(nil), p.Colors...)
			return cp, true
		}
	}
	return WallpaperPresetDTO{}, false
}

var defaultSuiteSupportedClients = []string{
	"antigravity", "cursor", "vscode", "windows-terminal", "cherry", "nisoo",
	"claude", "codex", "gemini", "opencode", "pi",
}

func BuiltinCraftSuites() []craftSuiteDTO {
	mk := func(id, name, subtitle, summary, mode, packID, wpPreset, colStyle, badgeCode, badgeLabel, splashPreset, hero, splashTitle, bannerStyle, font, statusStyle, soundPack string, swatches []string) craftSuiteDTO {
		return craftSuiteDTO{
			ID:               id,
			Name:             name,
			Subtitle:         subtitle,
			Summary:          summary,
			Mode:             mode,
			PackID:           packID,
			WallpaperPreset:  wpPreset,
			WallpaperFit:     "cover",
			ChatColumnStyle:  colStyle,
			BadgeCode:        badgeCode,
			BadgeLabel:       badgeLabel,
			HomeChatSplit:    true,
			BgOpacity:        92,
			GlassBlur:        14,
			SplashPreset:     splashPreset,
			SplashHero:       hero,
			SplashTitle:      splashTitle,
			CliBannerStyle:   bannerStyle,
			FontFamily:       font,
			SmoothCursor:     true,
			WindowAcrylic:    true,
			CursorShape:      "bar",
			StatuslineStyle:  statusStyle,
			SoundPack:        soundPack,
			PromptEngine:     "off",
			Swatches:         swatches,
			DefaultScopes:    []string{"all"},
			SupportedClients: append([]string(nil), defaultSuiteSupportedClients...),
			PreviewURL:       "/api/skins/wallpaper-preview?id=" + wpPreset,
		}
	}
	return []craftSuiteDTO{
		mk("suite-muse-porcelain", "栖白工作室套装", "纯净瓷白 · 发丝灰边 · 极简专注",
			"Nisoo 同源净白浅色画布，配栖白瓷雾壁纸、墨黑高对比主色与清爽无干扰排版。",
			"light", "muse", "muse-porcelain-mist", "stardust", "01 M", "MUSE", "minimal-fade", "cmei", "栖白工作室", "minimal",
			"JetBrains Mono", "minimal", "minimal", []string{"#FFFFFF", "#FAFAFA", "#18181B", "#E4E4E7"}),
		mk("suite-carbon-element", "石墨光谱套装", "柔石墨暗色 · 星轨微光 · 低眩光护眼",
			"低眩光石墨深灰基底搭配星轨光晕壁纸、蓝金点缀与沉静护眼语法高亮。",
			"dark", "carbon-element", "carbon-orbital-glow", "orbital", "06 C", "CARBON", "aurora-pulse", "gmei", "石墨光谱", "minimal",
			"JetBrains Mono", "pill", "chime", []string{"#1B1C20", "#212329", "#7EB0FC", "#E2C07D"}),
		mk("suite-frost-gold", "霜降黑金套装", "暖金深色 · 流光壁纸 · 徽章启动",
			"曜黑底色搭配暖金斜切微光背景、黑金徽章启动画面与胶囊状态栏。",
			"dark", "frost-gold", "frost-gold-atelier", "orbital", "79 Au", "FROST GOLD", "frost-gold-crest", "cmei", "霜降黑金", "crest",
			"Maple Mono", "pill", "chime", []string{"#0B0A08", "#191611", "#E2BE68", "#DCC080"}),
		mk("suite-liquid-ice", "液态冰晶套装", "清透冰蓝 · 折光壁纸 · 极简淡入",
			"清爽冰蓝毛玻璃浅色界面，搭配液态冰晶背景与清晰等宽连字排版。",
			"light", "liquid", "liquid-ice-aurora", "stardust", "02 He", "LIQUID ICE", "minimal-fade", "doubao", "液态冰晶", "minimal",
			"JetBrains Mono", "pill", "minimal", []string{"#F8FBFF", "#E6EEFB", "#007AFF", "#0066D6"}),
		mk("suite-arcade-cyber", "曜石赛博套装", "纯黑霓虹 · 透视网格 · 街机选角",
			"高对比纯黑极光配色，包含赛博透视网格壁纸、角色选角启动动画与霓虹状态栏。",
			"dark", "obsidian", "arcade-cyber-grid", "orbital", "10 Ne", "OBSIDIAN", "arcade-squad", "hajimi", "街机选角", "arcade",
			"JetBrains Mono", "neon", "arcade", []string{"#000000", "#090B10", "#A78BFA", "#38BDF8"}),
		mk("suite-warm-paper", "素构水墨套装", "暖米护眼 · 宣纸水墨 · 温润排版",
			"低对比度暖米色基底搭配远山淡墨壁纸与霞鹜文楷，适合长时间文档与代码阅读。",
			"light", "bento", "warm-paper-ink", "mural", "印 墨", "PAPER INK", "minimal-fade", "kmei", "素构水墨", "minimal",
			"LXGW WenKai", "minimal", "minimal", []string{"#FAF7F2", "#F3EEE6", "#4F46E5", "#7C3AED"}),
		mk("suite-mocha-starlight", "摩卡星云套装", "粉紫暗夜 · 星云壁纸 · 分段状态栏",
			"Catppuccin Mocha 柔和暗夜色板，结合薰衣草星云背景与 Powerline 状态栏。",
			"dark", "catppuccin-mocha", "mocha-starlight", "petals", "08 M", "MOCHA", "aurora-pulse", "kmei", "摩卡星云", "minimal",
			"JetBrains Mono", "powerline", "mechanical", []string{"#1E1E2E", "#313244", "#CBA6F7", "#89B4FA"}),
		mk("suite-tokyo-neon", "东京极夜套装", "靛蓝暗夜 · 微光散景 · 终端脉冲",
			"Tokyo Night 靛蓝底色搭配极夜散景壁纸、终端脉冲启动画面与机械轴提示音。",
			"dark", "tokyo-night", "tokyo-neon-rain", "orbital", "10 Ne", "TOKYO", "cyber-terminal", "gmei", "东京极夜", "cyber",
			"JetBrains Mono", "neon", "mechanical", []string{"#1A1B26", "#24283B", "#7AA2F7", "#BB9AF7"}),
		mk("suite-nord-glacier", "北欧冰川套装", "低饱和灰蓝 · 极地层峦 · 沉浸极简",
			"Nord 极地灰蓝护眼配色，搭配冰川层峦背景与无干扰极简状态栏。",
			"dark", "nord", "nord-glacier", "stardust", "07 N", "NORD", "minimal-fade", "dafeiyu", "北欧冰川", "minimal",
			"Cascadia Code", "minimal", "off", []string{"#2E3440", "#3B4252", "#88C0D0", "#81A1C1"}),
		mk("suite-rose-pine", "松烟暮色套装", "松烟柔紫 · 暮色天际 · 柔和对比",
			"Rosé Pine 松烟暗紫底色结合玫瑰暮色背景，降低夜间编码视觉疲劳。",
			"dark", "rose-pine", "rose-pine-dusk", "petals", "09 R", "ROSE PINE", "aurora-pulse", "cmei", "松烟暮色", "minimal",
			"Fira Code", "pill", "chime", []string{"#191724", "#26233A", "#EBBCBA", "#C4A7E7"}),
	}
}

func findCraftSuite(id string) (craftSuiteDTO, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	switch norm {
	case "suite-arcade-squad":
		norm = "suite-arcade-cyber"
	case "suite-mocha-night":
		norm = "suite-mocha-starlight"
	case "suite-tokyo-night":
		norm = "suite-tokyo-neon"
	}
	for _, s := range BuiltinCraftSuites() {
		if s.ID == norm {
			return s, true
		}
	}
	return craftSuiteDTO{}, false
}

// skinWallpapersDir 返回内置高清 PNG 壁纸与衍生样式的本地存储目录（Windows: %LOCALAPPDATA%\OHLAO\wallpapers）。
func skinWallpapersDir() string {
	if custom := strings.TrimSpace(os.Getenv("AG_SKIN_WALLPAPER_DIR")); custom != "" {
		return custom
	}
	if runtime.GOOS == "windows" {
		if lad := strings.TrimSpace(clientpaths.LocalAppDataRoot()); lad != "" {
			return filepath.Join(lad, "OHLAO", "wallpapers")
		}
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(host.AppDataDir(), "OHLAO", "wallpapers")
	}
	return filepath.Join(host.HomeDir(), ".local", "share", "ohlao", "wallpapers")
}

type rgbFloat struct {
	r, g, b float64
}

func parseRGBFloat(hexStr string) rgbFloat {
	rv, gv, bv, _ := skinHexToRGBInts(hexStr, "#1E1E2E")
	return rgbFloat{r: float64(rv), g: float64(gv), b: float64(bv)}
}

func lerpRGB(a, b rgbFloat, t float64) rgbFloat {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return rgbFloat{
		r: a.r + (b.r-a.r)*t,
		g: a.g + (b.g-a.g)*t,
		b: a.b + (b.b-a.b)*t,
	}
}

func blendRGB(dst, src rgbFloat, alpha float64) rgbFloat {
	if alpha <= 0 {
		return dst
	}
	if alpha >= 1 {
		return src
	}
	return lerpRGB(dst, src, alpha)
}

func clampByteFloat(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

var bayer4x4 = [4][4]float64{
	{-0.75, 0.25, -0.50, 0.50},
	{0.75, -0.25, 1.00, 0.00},
	{-0.375, 0.625, -0.625, 0.375},
	{0.875, -0.125, 0.625, -0.375},
}

func radialFalloff(nx, ny, cx, cy, rx, ry float64) float64 {
	dx := (nx - cx) / rx
	dy := (ny - cy) / ry
	d2 := dx*dx + dy*dy
	if d2 >= 1.0 {
		return 0
	}
	t := 1.0 - d2
	return t * t
}

func renderBuiltinWallpaperImage(presetID string) *image.NRGBA {
	const w = builtinWallpaperWidth
	const h = builtinWallpaperHeight
	img := image.NewNRGBA(image.Rect(0, 0, w, h))

	var cTL, cTR, cBL, cBR rgbFloat
	var glow1C, glow2C, accentC rgbFloat
	switch presetID {
	case "muse-porcelain-mist":
		cTL = parseRGBFloat("#FFFFFF")
		cTR = parseRGBFloat("#FAFAFA")
		cBL = parseRGBFloat("#F7F7F9")
		cBR = parseRGBFloat("#F1F2F6")
		glow1C = parseRGBFloat("#FFFFFF")
		glow2C = parseRGBFloat("#E4E4E7")
		accentC = parseRGBFloat("#A1A1AA")
	case "carbon-orbital-glow":
		cTL = parseRGBFloat("#17181C")
		cTR = parseRGBFloat("#1D1F26")
		cBL = parseRGBFloat("#191A20")
		cBR = parseRGBFloat("#23252E")
		glow1C = parseRGBFloat("#E2C07D")
		glow2C = parseRGBFloat("#4C7CF0")
		accentC = parseRGBFloat("#89A8FF")
	case "frost-gold-atelier":
		cTL = parseRGBFloat("#090806")
		cTR = parseRGBFloat("#17130C")
		cBL = parseRGBFloat("#0E0C09")
		cBR = parseRGBFloat("#1E1810")
		glow1C = parseRGBFloat("#E2BE68")
		glow2C = parseRGBFloat("#9F7B38")
		accentC = parseRGBFloat("#F4D993")
	case "liquid-ice-aurora":
		cTL = parseRGBFloat("#F7FBFF")
		cTR = parseRGBFloat("#E1EFFD")
		cBL = parseRGBFloat("#EBF4FE")
		cBR = parseRGBFloat("#D5E7FB")
		glow1C = parseRGBFloat("#60B8FF")
		glow2C = parseRGBFloat("#FFFFFF")
		accentC = parseRGBFloat("#007AFF")
	case "arcade-cyber-grid":
		cTL = parseRGBFloat("#04050B")
		cTR = parseRGBFloat("#0E0B20")
		cBL = parseRGBFloat("#090D1C")
		cBR = parseRGBFloat("#171030")
		glow1C = parseRGBFloat("#A78BFA")
		glow2C = parseRGBFloat("#38BDF8")
		accentC = parseRGBFloat("#67E8F9")
	case "warm-paper-ink":
		cTL = parseRGBFloat("#FBF8F3")
		cTR = parseRGBFloat("#F4EFE6")
		cBL = parseRGBFloat("#EFE9DD")
		cBR = parseRGBFloat("#E6DFD1")
		glow1C = parseRGBFloat("#FFFFFF")
		glow2C = parseRGBFloat("#D9D1C3")
		accentC = parseRGBFloat("#8C8478")
	case "mocha-starlight":
		cTL = parseRGBFloat("#11111B")
		cTR = parseRGBFloat("#1E1E2E")
		cBL = parseRGBFloat("#181825")
		cBR = parseRGBFloat("#27273D")
		glow1C = parseRGBFloat("#CBA6F7")
		glow2C = parseRGBFloat("#89B4FA")
		accentC = parseRGBFloat("#F5E0DC")
	case "tokyo-neon-rain":
		cTL = parseRGBFloat("#13141C")
		cTR = parseRGBFloat("#1F2335")
		cBL = parseRGBFloat("#1A1B26")
		cBR = parseRGBFloat("#292E42")
		glow1C = parseRGBFloat("#7AA2F7")
		glow2C = parseRGBFloat("#BB9AF7")
		accentC = parseRGBFloat("#7DCFFF")
	case "nord-glacier":
		cTL = parseRGBFloat("#212630")
		cTR = parseRGBFloat("#2E3440")
		cBL = parseRGBFloat("#292F3A")
		cBR = parseRGBFloat("#3B4252")
		glow1C = parseRGBFloat("#88C0D0")
		glow2C = parseRGBFloat("#81A1C1")
		accentC = parseRGBFloat("#A3BE8C")
	default: // rose-pine-dusk
		cTL = parseRGBFloat("#16141F")
		cTR = parseRGBFloat("#231F33")
		cBL = parseRGBFloat("#1F1D2E")
		cBR = parseRGBFloat("#2E2842")
		glow1C = parseRGBFloat("#EBBCBA")
		glow2C = parseRGBFloat("#C4A7E7")
		accentC = parseRGBFloat("#EA9A97")
	}

	invW := 1.0 / float64(w-1)
	invH := 1.0 / float64(h-1)

	// Precompute X sin tables for mountain/aurora curves to avoid redundant trig inside inner loop.
	sinWave1 := make([]float64, w)
	sinWave2 := make([]float64, w)
	sinWave3 := make([]float64, w)
	for x := 0; x < w; x++ {
		nx := float64(x) * invW
		sinWave1[x] = math.Sin(nx*math.Pi*2.2+0.4)*0.045 + math.Sin(nx*math.Pi*5.1)*0.018
		sinWave2[x] = math.Sin(nx*math.Pi*1.7+1.9)*0.055 + math.Cos(nx*math.Pi*4.3)*0.020
		sinWave3[x] = math.Cos(nx*math.Pi*2.8+0.9)*0.038 + math.Sin(nx*math.Pi*6.4)*0.012
	}

	pix := img.Pix
	stride := img.Stride

	for y := 0; y < h; y++ {
		ny := float64(y) * invH
		topRow := lerpRGB(cTL, cTR, 0)
		_ = topRow
		rowOff := y * stride
		ditherRow := bayer4x4[y&3]

		for x := 0; x < w; x++ {
			nx := float64(x) * invW
			top := lerpRGB(cTL, cTR, nx)
			bot := lerpRGB(cBL, cBR, nx)
			col := lerpRGB(top, bot, ny)

			switch presetID {
			case "muse-porcelain-mist":
				// 栖白工作室极简瓷雾：柔和白雾光晕 + 极细建筑几何弧线
				g1 := radialFalloff(nx, ny, 0.28, 0.24, 0.60, 0.56) * 0.45
				g2 := radialFalloff(nx, ny, 0.78, 0.72, 0.56, 0.52) * 0.22
				col = blendRGB(col, glow1C, g1)
				col = blendRGB(col, glow2C, g2)
				dxC := (nx - 0.76) * 1.6
				dyC := ny - 0.30
				rad := math.Sqrt(dxC*dxC + dyC*dyC)
				if d := math.Abs(rad - 0.34); d < 0.0024 {
					col = blendRGB(col, accentC, (1.0-d/0.0024)*0.16)
				}
				if d := math.Abs(rad - 0.48); d < 0.0020 {
					col = blendRGB(col, accentC, (1.0-d/0.0020)*0.10)
				}

			case "carbon-orbital-glow":
				// 石墨光谱：柔和底侧暖金呼吸光 + 右上精致同心星轨
				g1 := radialFalloff(nx, ny, 0.50, 0.94, 0.68, 0.36) * 0.16
				g2 := radialFalloff(nx, ny, 0.80, 0.22, 0.48, 0.46) * 0.15
				col = blendRGB(col, glow1C, g1)
				col = blendRGB(col, glow2C, g2)
				dxO := (nx - 0.78) * 1.6
				dyO := ny - 0.26
				rad := math.Sqrt(dxO*dxO + dyO*dyO)
				if d := math.Abs(rad - 0.19); d < 0.0022 {
					col = blendRGB(col, accentC, (1.0-d/0.0022)*0.30)
				}
				if d := math.Abs(rad - 0.31); d < 0.0020 {
					col = blendRGB(col, glow1C, (1.0-d/0.0020)*0.24)
				}
				if d := math.Abs(rad - 0.44); d < 0.0018 {
					col = blendRGB(col, glow2C, (1.0-d/0.0018)*0.15)
				}

			case "frost-gold-atelier":
				g1 := radialFalloff(nx, ny, 0.78, 0.22, 0.62, 0.58) * 0.24
				g2 := radialFalloff(nx, ny, 0.20, 0.82, 0.55, 0.48) * 0.14
				col = blendRGB(col, glow1C, g1)
				col = blendRGB(col, glow2C, g2)
				// Diagonal warm-gold light beam & fine architectural hairline
				diag := nx*0.72 + ny*0.48
				beam := 1.0 - math.Abs(diag-0.64)/0.11
				if beam > 0 {
					col = blendRGB(col, glow1C, beam*beam*0.13)
				}
				line1 := math.Abs((nx*0.68 - ny*0.42) - 0.26)
				if line1 < 0.0022 {
					col = blendRGB(col, accentC, (1.0-line1/0.0022)*0.28)
				}
				line2 := math.Abs((nx*0.68 - ny*0.42) - 0.285)
				if line2 < 0.0016 {
					col = blendRGB(col, glow1C, (1.0-line2/0.0016)*0.18)
				}

			case "liquid-ice-aurora":
				g1 := radialFalloff(nx, ny, 0.26, 0.24, 0.58, 0.52) * 0.34
				g2 := radialFalloff(nx, ny, 0.76, 0.70, 0.54, 0.50) * 0.26
				col = blendRGB(col, glow2C, g1)
				col = blendRGB(col, glow1C, g2)
				// Soft refractive caustic ribbon
				curve := 0.46 + sinWave1[x]*1.5
				dist := math.Abs(ny - curve)
				if dist < 0.14 {
					t := 1.0 - dist/0.14
					col = blendRGB(col, glow2C, t*t*0.42)
				}
				if dist < 0.003 {
					col = blendRGB(col, accentC, (1.0-dist/0.003)*0.14)
				}

			case "arcade-cyber-grid":
				horizon := 0.58
				g1 := radialFalloff(nx, ny, 0.50, horizon, 0.65, 0.38) * 0.30
				g2 := radialFalloff(nx, ny, 0.80, 0.20, 0.45, 0.38) * 0.16
				col = blendRGB(col, glow1C, g1)
				col = blendRGB(col, glow2C, g2)
				if math.Abs(ny-horizon) < 0.004 {
					col = blendRGB(col, accentC, (1.0-math.Abs(ny-horizon)/0.004)*0.45)
				}
				if ny > horizon {
					depth := (ny - horizon) / (1.0 - horizon)
					fade := depth * (1.0 - depth*0.25)
					// Horizontal perspective lines
					invZ := 1.0 / (depth + 0.08)
					hPhase := invZ * 2.4
					hFrac := hPhase - math.Floor(hPhase)
					if hFrac < 0.045 {
						col = blendRGB(col, glow2C, (1.0-hFrac/0.045)*fade*0.32)
					}
					// Perspective radial lines from vanishing point (0.5, horizon)
					vx := (nx - 0.5) / (depth + 0.06)
					vPhase := math.Abs(vx) * 3.2
					vFrac := vPhase - math.Floor(vPhase)
					if vFrac < 0.035 {
						col = blendRGB(col, glow1C, (1.0-vFrac/0.035)*fade*0.28)
					}
				}

			case "warm-paper-ink":
				// Soft sun halo & 3 misty ink mountain silhouettes
				sun := radialFalloff(nx, ny, 0.74, 0.28, 0.22, 0.30) * 0.45
				col = blendRGB(col, glow1C, sun)
				ridge1 := 0.62 + sinWave1[x]
				ridge2 := 0.73 + sinWave2[x]
				ridge3 := 0.84 + sinWave3[x]
				if ny > ridge1 {
					mist := math.Min(1.0, (ny-ridge1)/0.14)
					col = blendRGB(col, glow2C, (1.0-mist*0.45)*0.42)
				}
				if ny > ridge2 {
					mist := math.Min(1.0, (ny-ridge2)/0.14)
					col = blendRGB(col, parseRGBFloat("#C4BAAA"), (1.0-mist*0.40)*0.46)
				}
				if ny > ridge3 {
					col = blendRGB(col, accentC, 0.26)
				}

			case "mocha-starlight":
				g1 := radialFalloff(nx, ny, 0.34, 0.38, 0.52, 0.44) * 0.22
				g2 := radialFalloff(nx, ny, 0.72, 0.58, 0.48, 0.42) * 0.18
				col = blendRGB(col, glow1C, g1)
				col = blendRGB(col, glow2C, g2)
				// Deterministic subtle starfield via spatial hash on 16x16 cells
				cellX, cellY := x>>4, y>>4
				hash := uint32(cellX*73856093 ^ cellY*19349663 ^ 0x5A17)
				if hash%29 == 0 {
					sx := float64((cellX<<4)+int(hash>>4)&15) + 0.5
					sy := float64((cellY<<4)+int(hash>>9)&15) + 0.5
					dx := float64(x) - sx
					dy := float64(y) - sy
					d2 := dx*dx + dy*dy
					if d2 < 2.6 {
						col = blendRGB(col, accentC, (1.0-d2/2.6)*0.55)
					}
				}

			case "tokyo-neon-rain":
				g1 := radialFalloff(nx, ny, 0.25, 0.68, 0.46, 0.42) * 0.22
				g2 := radialFalloff(nx, ny, 0.78, 0.30, 0.48, 0.44) * 0.20
				col = blendRGB(col, glow1C, g1)
				col = blendRGB(col, glow2C, g2)
				// Soft bokeh orbs
				b1 := radialFalloff(nx, ny, 0.64, 0.48, 0.09, 0.14) * 0.20
				b2 := radialFalloff(nx, ny, 0.38, 0.34, 0.07, 0.11) * 0.16
				col = blendRGB(col, accentC, b1)
				col = blendRGB(col, glow2C, b2)
				// Subtle diagonal rain light streaks
				u := nx*42.0 + ny*14.0
				uCol := int(math.Floor(u))
				frac := u - float64(uCol)
				if (uint32(uCol*2654435761)%11 == 0) && frac < 0.09 {
					vMask := math.Sin(ny * math.Pi)
					col = blendRGB(col, accentC, (1.0-frac/0.09)*vMask*0.14)
				}

			case "nord-glacier":
				// Northern aurora ribbon + crisp glacier ridges
				auroraY := 0.30 + sinWave2[x]*1.3
				ad := math.Abs(ny - auroraY)
				if ad < 0.16 {
					t := 1.0 - ad/0.16
					col = blendRGB(col, glow1C, t*t*0.24)
					col = blendRGB(col, accentC, t*t*t*0.10)
				}
				ridge1 := 0.68 + sinWave1[x]*1.2
				ridge2 := 0.79 + sinWave3[x]*1.4
				if ny > ridge1 {
					col = blendRGB(col, glow2C, 0.16)
				}
				if ny > ridge2 {
					col = blendRGB(col, parseRGBFloat("#1D222B"), 0.42)
				}

			default: // rose-pine-dusk
				g1 := radialFalloff(nx, ny, 0.56, 0.72, 0.68, 0.46) * 0.26
				g2 := radialFalloff(nx, ny, 0.24, 0.28, 0.50, 0.44) * 0.16
				col = blendRGB(col, glow1C, g1)
				col = blendRGB(col, glow2C, g2)
				duskCurve := 0.70 + sinWave1[x]*0.8
				if ny > duskCurve {
					col = blendRGB(col, accentC, math.Min(0.18, (ny-duskCurve)*0.6))
				}
			}

			d := ditherRow[x&3]
			off := rowOff + x*4
			pix[off+0] = clampByteFloat(col.r + d)
			pix[off+1] = clampByteFloat(col.g + d)
			pix[off+2] = clampByteFloat(col.b + d)
			pix[off+3] = 255
		}
	}

	// Ensure a crisp 1px subtle border highlight doesn't occur; image is ready.
	_ = color.NRGBA{}
	return img
}

// ensureBuiltinWallpaperPNG 按需生成并缓存指定预设的 1280x800 高清 PNG 壁纸，返回本地绝对路径。
func EnsureBuiltinWallpaperPNG(presetID string) (string, error) {
	preset, ok := findWallpaperPreset(presetID)
	if !ok {
		return "", fmt.Errorf("未知内置壁纸预设: %s", presetID)
	}

	wallpaperGenMu.Lock()
	defer wallpaperGenMu.Unlock()

	dir := skinWallpapersDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	outPath := filepath.Join(dir, preset.ID+".png")
	if st, err := os.Stat(outPath); err == nil && st.Mode().IsRegular() && st.Size() > 1024 {
		abs, aerr := filepath.Abs(outPath)
		if aerr == nil {
			return abs, nil
		}
		return outPath, nil
	}

	img := renderBuiltinWallpaperImage(preset.ID)
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return "", err
	}
	if err := fsutil.AtomicWriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return "", err
	}
	abs, aerr := filepath.Abs(outPath)
	if aerr == nil {
		return abs, nil
	}
	return outPath, nil
}

func localFilePathFromMediaRef(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//") {
		return ""
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "data:") {
		return ""
	}
	if strings.HasPrefix(low, "file:") {
		u, err := neturl.Parse(s)
		if err != nil || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) {
			return ""
		}
		dec, err := neturl.PathUnescape(u.Path)
		if err != nil || dec == "" {
			return ""
		}
		if runtime.GOOS == "windows" && len(dec) >= 3 && dec[0] == '/' && isWindowsDriveLocalPath(dec[1:]) {
			dec = dec[1:]
		}
		s = filepath.FromSlash(dec)
	}
	if strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//") {
		return ""
	}
	for _, seg := range strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return ""
		}
	}
	abs, err := filepath.Abs(filepath.Clean(s))
	if err != nil || strings.HasPrefix(abs, `\\`) {
		return ""
	}
	return abs
}

func validateSafeLocalMediaFile(rawPath string, allowVideo bool) (string, string, error) {
	abs := localFilePathFromMediaRef(rawPath)
	if abs == "" {
		return "", "", fmt.Errorf("无效或不受信任的本地媒体路径")
	}
	if realP, err := filepath.EvalSymlinks(abs); err == nil {
		if strings.HasPrefix(realP, `\\`) || strings.HasPrefix(realP, "//") {
			return "", "", fmt.Errorf("拒绝访问网络共享路径")
		}
		abs = realP
	}
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		return "", "", fmt.Errorf("目标媒体文件不存在或不是普通文件")
	}
	if st.Size() <= 0 || st.Size() > 32*1024*1024 {
		return "", "", fmt.Errorf("媒体文件体积超出 32MB 安全上限")
	}
	ext := strings.ToLower(filepath.Ext(abs))
	switch ext {
	case ".png":
		return abs, "image/png", nil
	case ".jpg", ".jpeg":
		return abs, "image/jpeg", nil
	case ".webp":
		return abs, "image/webp", nil
	case ".gif":
		return abs, "image/gif", nil
	case ".mp4":
		if allowVideo {
			return abs, "video/mp4", nil
		}
	case ".webm":
		if allowVideo {
			return abs, "video/webm", nil
		}
	}
	return "", "", fmt.Errorf("不支持的媒体文件扩展名: %s", ext)
}

func rememberApprovedPickedMedia(kind, absPath string) {
	approvedPickedMediaMu.Lock()
	approvedPickedMedia[kind] = absPath
	approvedPickedMediaMu.Unlock()
}

func getApprovedPickedMedia(kind string) string {
	approvedPickedMediaMu.RLock()
	p := approvedPickedMedia[kind]
	approvedPickedMediaMu.RUnlock()
	return p
}

// apiSkinsWallpaperPreview 提供内置 8 款高清壁纸与用户已选本地壁纸的浏览器安全预览流。
// GET /api/skins/wallpaper-preview?id=<presetId|custom|picked-wallpaper|picked-splash>
func HandleSkinsWallpaperPreview(w http.ResponseWriter, r *http.Request) {
	id := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("id")))
	if id == "" {
		http.Error(w, "missing wallpaper id", http.StatusBadRequest)
		return
	}

	var targetPath string
	var mimeType string
	allowVideo := false

	if _, isPreset := findWallpaperPreset(id); isPreset {
		p, err := EnsureBuiltinWallpaperPNG(id)
		if err != nil {
			http.Error(w, "generate wallpaper failed", http.StatusInternalServerError)
			return
		}
		targetPath = p
		mimeType = "image/png"
	} else {
		var rawCandidate string
		switch id {
		case "custom":
			SkinMu.Lock()
			diy := LoadSkinDIYConfig()
			SkinMu.Unlock()
			if diy.WallpaperURL != "" {
				rawCandidate = diy.WallpaperURL
			} else if diy.WallpaperPreset != "" && diy.WallpaperPreset != "custom" {
				if p, err := EnsureBuiltinWallpaperPNG(diy.WallpaperPreset); err == nil {
					targetPath = p
					mimeType = "image/png"
				}
			} else {
				rawCandidate = getApprovedPickedMedia("wallpaper")
			}
		case "picked-wallpaper":
			rawCandidate = getApprovedPickedMedia("wallpaper")
		case "picked-splash":
			rawCandidate = getApprovedPickedMedia("splash")
			allowVideo = true
		case "uploaded-wallpaper":
			rawCandidate = resolveUploadedMediaPath("wallpaper", false)
		case "uploaded-chat-wallpaper":
			rawCandidate = resolveUploadedMediaPath("chat-wallpaper", false)
		case "uploaded-splash":
			rawCandidate = resolveUploadedMediaPath("splash", true)
			allowVideo = true
		default:
			http.Error(w, "invalid wallpaper id", http.StatusBadRequest)
			return
		}

		if targetPath == "" {
			if rawCandidate == "" {
				http.NotFound(w, r)
				return
			}
			validPath, validMime, verr := validateSafeLocalMediaFile(rawCandidate, allowVideo)
			if verr != nil {
				http.Error(w, verr.Error(), http.StatusBadRequest)
				return
			}
			targetPath = validPath
			mimeType = validMime
		}
	}

	data, err := os.ReadFile(targetPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func skinUploadsDir() string {
	if local := clientpaths.LocalAppDataRoot(); local != "" {
		return filepath.Join(local, "OHLAO", "skins", "uploads")
	}
	return filepath.Join(SkinDataRootDir(), "uploads")
}

func resolveUploadedMediaPath(kind string, allowVideo bool) string {
	if p := getApprovedPickedMedia("uploaded-" + kind); p != "" && fsutil.Exists(p) {
		return p
	}
	exts := []string{".png", ".jpg", ".jpeg", ".webp", ".gif"}
	if allowVideo {
		exts = append(exts, ".mp4", ".webm")
	}
	dir := skinUploadsDir()
	for _, ext := range exts {
		cand := filepath.Join(dir, kind+ext)
		if fsutil.Exists(cand) {
			return cand
		}
	}
	return ""
}

func detectSafeUploadedMediaMagic(raw []byte, allowVideo bool) (ext, mime string, ok bool) {
	if len(raw) < 12 {
		return "", "", false
	}
	// PNG
	if bytes.HasPrefix(raw, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return ".png", "image/png", true
	}
	// JPEG
	if raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF {
		return ".jpg", "image/jpeg", true
	}
	// WebP: RIFF....WEBP
	if bytes.Equal(raw[0:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP")) {
		return ".webp", "image/webp", true
	}
	// GIF87a / GIF89a
	if bytes.HasPrefix(raw, []byte("GIF87a")) || bytes.HasPrefix(raw, []byte("GIF89a")) {
		return ".gif", "image/gif", true
	}
	if allowVideo {
		// MP4: ....ftyp
		if bytes.Equal(raw[4:8], []byte("ftyp")) {
			return ".mp4", "video/mp4", true
		}
		// WebM / Matroska EBML
		if raw[0] == 0x1A && raw[1] == 0x45 && raw[2] == 0xDF && raw[3] == 0xA3 {
			return ".webm", "video/webm", true
		}
	}
	return "", "", false
}

// apiSkinsUploadMedia 接收前端拖拽/选择的自定义壁纸或开屏媒体，经文件头魔数与体积校验后落盘至本机受控目录并返回安全预览链接。
// POST /api/skins/upload-media (支持 JSON {kind, fileName, dataBase64} 或 multipart/form-data)
func HandleSkinsUploadMedia(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	var kind, fileName string
	var raw []byte

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(26 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "解析上传表单失败: " + err.Error()})
			return
		}
		kind = strings.ToLower(strings.TrimSpace(r.FormValue("kind")))
		file, hdr, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未收到上传文件字段 file"})
			return
		}
		defer file.Close()
		if hdr != nil {
			fileName = hdr.Filename
		}
		b, err := io.ReadAll(io.LimitReader(file, (24<<20)+1))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "读取上传文件失败"})
			return
		}
		raw = b
	} else {
		var req struct {
			Kind       string `json:"kind"`
			FileName   string `json:"fileName"`
			DataBase64 string `json:"dataBase64"`
		}
		// Base64 膨胀约 4/3，24 MiB 视频对应 ~33 MiB
		if err := json.NewDecoder(io.LimitReader(r.Body, 35<<20)).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
			return
		}
		kind = strings.ToLower(strings.TrimSpace(req.Kind))
		fileName = req.FileName
		b64 := strings.TrimSpace(req.DataBase64)
		if idx := strings.IndexByte(b64, ','); idx >= 0 && strings.HasPrefix(strings.ToLower(b64[:idx]), "data:") {
			b64 = strings.TrimSpace(b64[idx+1:])
		}
		dec, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "Base64 编码无效"})
			return
		}
		raw = dec
	}

	switch kind {
	case "", "wallpaper":
		kind = "wallpaper"
	case "chat-wallpaper", "splash":
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的媒体类型 kind（仅支持 wallpaper / chat-wallpaper / splash）"})
		return
	}

	allowVideo := kind == "splash"
	maxBytes := int64(12 << 20)
	if allowVideo {
		maxBytes = int64(24 << 20)
	}
	if len(raw) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "上传内容为空"})
		return
	}
	if int64(len(raw)) > maxBytes {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": fmt.Sprintf("文件体积超出限制（最大 %d MB）", maxBytes>>20)})
		return
	}

	ext, mime, ok := detectSafeUploadedMediaMagic(raw, allowVideo)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "文件头校验未通过，请上传标准 PNG/JPEG/WebP/GIF（开屏支持 MP4/WebM）"})
		return
	}

	uploadsDir := skinUploadsDir()
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "创建上传目录失败"})
		return
	}
	// 清理同 kind 的旧后缀文件，保证预览解析唯一
	for _, oldExt := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".mp4", ".webm"} {
		if oldExt != ext {
			_ = os.Remove(filepath.Join(uploadsDir, kind+oldExt))
		}
	}
	outPath := filepath.Join(uploadsDir, kind+ext)
	if err := fsutil.AtomicWriteFile(outPath, raw, 0o644); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "写入媒体文件失败: " + err.Error()})
		return
	}

	rememberApprovedPickedMedia("uploaded-"+kind, outPath)
	if kind == "wallpaper" || kind == "splash" {
		rememberApprovedPickedMedia(kind, outPath)
	}

	cleanName := filepath.Base(strings.ReplaceAll(strings.TrimSpace(fileName), `\`, "/"))
	if cleanName == "" || cleanName == "." || cleanName == "/" || strings.Contains(cleanName, "..") {
		cleanName = kind + ext
	}
	previewURL := fmt.Sprintf("/api/skins/wallpaper-preview?id=uploaded-%s&t=%d", kind, time.Now().UnixMilli())
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"kind":       kind,
		"path":       outPath,
		"fileName":   cleanName,
		"mime":       mime,
		"size":       len(raw),
		"previewUrl": previewURL,
	})
}

// apiSkinsPickFile 唤起原生系统文件选择框（Windows 采用纯 Win32 comdlg32.dll GetOpenFileNameW，零子进程）。
// POST /api/skins/pick-file  {"kind": "wallpaper" | "splash"}
func HandleSkinsPickFile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind string `json:"kind"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
	}
	kind := strings.ToLower(strings.TrimSpace(body.Kind))
	switch kind {
	case "splash", "agtheme":
	default:
		kind = "wallpaper"
	}

	picker := getSkinPickFileFn()
	chosen, err := picker(kind)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}
	chosen = strings.TrimSpace(chosen)
	if chosen == "" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        true,
			"cancelled": true,
			"kind":      kind,
			"path":      "",
		})
		return
	}

	if kind == "agtheme" {
		cleanAbs, verr := validateSafeLocalAGThemeArchive(chosen)
		if verr != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":    false,
				"error": verr.Error(),
			})
			return
		}
		rememberApprovedPickedMedia(kind, cleanAbs)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        true,
			"cancelled": false,
			"kind":      kind,
			"path":      cleanAbs,
			"fileName":  filepath.Base(cleanAbs),
			"mimeType":  "application/zip",
		})
		return
	}

	cleanAbs, mimeType, verr := validateSafeLocalMediaFile(chosen, kind == "splash")
	if verr != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": verr.Error(),
		})
		return
	}
	rememberApprovedPickedMedia(kind, cleanAbs)

	slash := filepath.ToSlash(cleanAbs)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	fileURI := "file://" + slash

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"cancelled":  false,
		"kind":       kind,
		"path":       cleanAbs,
		"fileName":   filepath.Base(cleanAbs),
		"mimeType":   mimeType,
		"fileUri":    fileURI,
		"previewUrl": "/api/skins/wallpaper-preview?id=picked-" + kind,
	})
}
