package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	neturl "net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------- 1. Antigravity 原生插件安全常量与辅助 ----------

const (
	agThemeMaxArchiveBytes    = 16 * 1024 * 1024
	agThemeMaxExtractedBytes  = 16 * 1024 * 1024
	agThemeMaxEntries         = 256
	agThemeMaxSVGBytes        = 512 * 1024
	agThemeMaxRasterBytes     = 4 * 1024 * 1024
	agThemeMaxJSONBytes       = 128 * 1024
	agThemeCommunityCacheTTL  = 10 * time.Minute
	agThemeDefaultRegistryURL = "https://cdn.jsdelivr.net/gh/yuzhiqiang1993/antigravity-themes@main/registry.json"
	agThemeFallbackRegURL     = "https://raw.githubusercontent.com/yuzhiqiang1993/antigravity-themes/main/registry.json"
)

var (
	agThemePluginIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

	agThemeReservedBoth = map[string]bool{
		"default":          true,
		"catppuccin":       true,
		"everforest":       true,
		"gruvbox material": true,
	}
	agThemeReservedLight = map[string]bool{
		"default light":   true,
		"legacy light":    true,
		"one light":       true,
		"solarized light": true,
	}
	agThemeReservedDark = map[string]bool{
		"default dark":   true,
		"legacy dark":    true,
		"dracula":        true,
		"monokai":        true,
		"nord":           true,
		"one dark pro":   true,
		"solarized dark": true,
		"tokyo night":    true,
		"vesper":         true,
	}

	agThemeSVGForbiddenPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)<\s*script\b`),
		regexp.MustCompile(`(?i)<\s*foreignObject\b`),
		regexp.MustCompile(`(?i)<\s*iframe\b`),
		regexp.MustCompile(`(?i)<\s*object\b`),
		regexp.MustCompile(`(?i)<\s*embed\b`),
		regexp.MustCompile(`(?i)\son[a-z]+\s*=`),
		regexp.MustCompile(`(?i)javascript\s*:`),
		regexp.MustCompile(`(?i)vbscript\s*:`),
		regexp.MustCompile(`(?i)<!\s*ENTITY\b`),
		regexp.MustCompile(`(?i)<!\s*DOCTYPE\b`),
		regexp.MustCompile(`(?i)@import\b`),
		regexp.MustCompile(`(?i)(?:href|src)\s*=\s*["']\s*https?:\/\/`),
		regexp.MustCompile(`(?i)url\(\s*["']?\s*https?:\/\/`),
	}

	agThemeAllowedRemoteHosts = map[string]bool{
		"cdn.jsdelivr.net":          true,
		"raw.githubusercontent.com": true,
		"codeload.github.com":       true,
		"github.com":                true,
		"craft.ohlaoai.com":         true,
	}

	agThemeRemoteCacheMu  sync.Mutex
	agThemeRemoteCacheAt  time.Time
	agThemeRemoteCacheVal []agThemeCommunityItemDTO

	agThemeHTTPClientHook func(timeout time.Duration) *http.Client
	agThemeRegistryURLsFn func() []string
)

func setAGThemeTestHooks(httpFn func(time.Duration) *http.Client, regURLsFn func() []string) func() {
	skinHookMu.Lock()
	prevHTTP := agThemeHTTPClientHook
	prevReg := agThemeRegistryURLsFn
	agThemeHTTPClientHook = httpFn
	agThemeRegistryURLsFn = regURLsFn
	skinHookMu.Unlock()

	agThemeRemoteCacheMu.Lock()
	agThemeRemoteCacheAt = time.Time{}
	agThemeRemoteCacheVal = nil
	agThemeRemoteCacheMu.Unlock()

	return func() {
		skinHookMu.Lock()
		agThemeHTTPClientHook = prevHTTP
		agThemeRegistryURLsFn = prevReg
		skinHookMu.Unlock()
		agThemeRemoteCacheMu.Lock()
		agThemeRemoteCacheAt = time.Time{}
		agThemeRemoteCacheVal = nil
		agThemeRemoteCacheMu.Unlock()
	}
}

func newAGThemeSafeHTTPClient(timeout time.Duration) *http.Client {
	skinHookMu.RLock()
	fn := agThemeHTTPClientHook
	skinHookMu.RUnlock()
	if fn != nil {
		return fn(timeout)
	}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("重定向次数过多")
			}
			if !isAllowedAGThemeRemoteURL(req.URL.String()) {
				return fmt.Errorf("拒绝跳转到非白名单域名: %s", req.URL.Host)
			}
			return nil
		},
	}
}

func getAGThemeRegistryURLs() []string {
	skinHookMu.RLock()
	fn := agThemeRegistryURLsFn
	skinHookMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return []string{agThemeDefaultRegistryURL, agThemeFallbackRegURL}
}

func isAllowedAGThemeRemoteURL(raw string) bool {
	u, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if isRunningUnderGoTest() && (host == "127.0.0.1" || host == "localhost") && (u.Scheme == "http" || u.Scheme == "https") {
		return true
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	return agThemeAllowedRemoteHosts[host]
}

func agPluginsRootDir() string {
	if custom := strings.TrimSpace(os.Getenv("AG_PLUGINS_DIR")); custom != "" {
		return custom
	}
	if customPlugin := strings.TrimSpace(os.Getenv("AG_SKIN_AG_PLUGIN_DIR")); customPlugin != "" {
		return filepath.Dir(customPlugin)
	}
	return filepath.Join(homeDir(), ".gemini", "config", "plugins")
}

func isReservedAGThemeLabel(label, mode string) bool {
	low := strings.ToLower(strings.TrimSpace(label))
	if low == "" {
		return false
	}
	if agThemeReservedBoth[low] {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(mode), "light") {
		return agThemeReservedLight[low]
	}
	return agThemeReservedDark[low]
}

func ensureNonReservedAGThemeLabel(label, mode string) string {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return "OHLAO Craft Theme"
	}
	if isReservedAGThemeLabel(trimmed, mode) {
		return trimmed + " (OHLAO)"
	}
	return trimmed
}

func sanitizeAGPluginID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '.' {
			b.WriteRune(r)
			lastDash = false
		} else if r == '-' || r == ' ' || r == '/' || r == '\\' {
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-._")
	if len(out) > 64 {
		out = strings.TrimRight(out[:64], "-._")
	}
	if !agThemePluginIDRe.MatchString(out) {
		return ""
	}
	return out
}

// ---------- 2. 颜色微调、零脚本动画 chat-column.svg 与 512x320 single-5x8 composerPet PNG 生成器 ----------

func skinDarkenHex(hexStr string, factor float64) string {
	r, g, b, _ := skinHexToRGBInts(hexStr, "#1B1C20")
	f := 1.0 - factor
	if f < 0 {
		f = 0
	}
	return fmt.Sprintf("#%02X%02X%02X",
		clampByteFloat(float64(r)*f),
		clampByteFloat(float64(g)*f),
		clampByteFloat(float64(b)*f))
}

func skinLightenHex(hexStr string, factor float64) string {
	r, g, b, _ := skinHexToRGBInts(hexStr, "#1B1C20")
	if factor < 0 {
		factor = 0
	}
	if factor > 1 {
		factor = 1
	}
	return fmt.Sprintf("#%02X%02X%02X",
		clampByteFloat(float64(r)+(255.0-float64(r))*factor),
		clampByteFloat(float64(g)+(255.0-float64(g))*factor),
		clampByteFloat(float64(b)+(255.0-float64(b))*factor))
}

func buildOhlaoTemplateMetaMap(diy skinDIYConfig, mode string) map[string]any {
	defStyle, defCode, defLabel := defaultTemplateMetaForPack(firstNonEmptyStr(diy.PackID, "muse"))
	style := sanitizeSkinEnum(diy.ChatColumnStyle, skinAllowedChatColumnStyles, defStyle)
	code := firstNonEmptyStr(sanitizeSkinBadgeText(diy.BadgeCode, 16), defCode)
	label := firstNonEmptyStr(sanitizeSkinBadgeText(diy.BadgeLabel, 24), defLabel)
	m := strings.ToLower(strings.TrimSpace(mode))
	if m != "light" && m != "dark" && m != "dual" {
		m = "dual"
	}
	return map[string]any{
		"version":         1,
		"chatColumnStyle": style,
		"badgeCode":       code,
		"badgeLabel":      label,
		"homeChatSplit":   diy.HomeChatSplit,
		"mode":            m,
	}
}

func escapeSVGText(raw string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;", "'", "&#39;")
	return r.Replace(strings.TrimSpace(raw))
}

// buildOhlaoChatColumnSVG 兼容旧调用，按色板默认骨架生成零脚本纯 CSS 动画侧栏 SVG。
func buildOhlaoChatColumnSVG(pack craftSkinPack) string {
	style, code, label := defaultTemplateMetaForPack(pack.ID)
	return buildOhlaoChatColumnSVGWithTemplate(pack, style, code, label)
}

// buildOhlaoChatColumnSVGWithTemplate 统一 4 层元素主题模版（Layer 3）：
// 生成 4 套参数化零脚本纯 CSS @keyframes 动画侧栏骨架（orbital / mural / petals / stardust），
// 全部零 <script> / 零外链 / 内置 prefers-reduced-motion 降级并通过 validateAGThemeSVGBytes 门禁。
func buildOhlaoChatColumnSVGWithTemplate(pack craftSkinPack, style, badgeCode, badgeLabel string) string {
	defStyle, defCode, defLabel := defaultTemplateMetaForPack(pack.ID)
	normStyle := sanitizeSkinEnum(style, skinAllowedChatColumnStyles, defStyle)
	code := escapeSVGText(firstNonEmptyStr(sanitizeSkinBadgeText(badgeCode, 16), defCode))
	label := escapeSVGText(firstNonEmptyStr(sanitizeSkinBadgeText(badgeLabel, 24), defLabel))

	accent := firstNonEmptyStr(sanitizeSkinHexColor(pack.Accent), "#7EB0FC")
	secondary := firstNonEmptyStr(sanitizeSkinHexColor(pack.Secondary), "#E2C07D")
	fg := firstNonEmptyStr(sanitizeSkinHexColor(pack.Foreground), "#D4D7DF")
	bg := firstNonEmptyStr(sanitizeSkinHexColor(pack.Background), "#1B1C20")
	border := firstNonEmptyStr(sanitizeSkinHexColor(pack.Border), "#2D3039")

	glowOpacity := "0.14"
	grainOpacity := "0.52"
	ringOpacity := "0.28"
	if pack.Mode == "light" {
		glowOpacity = "0.09"
		grainOpacity = "0.34"
		ringOpacity = "0.22"
	}

	switch normStyle {
	case "mural":
		// 浮雕纹饰（敦煌/国风骨架）：四角细腻线性回纹 + 右上角竖排印章微标 + 底部呼吸暖晕
		return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 900 900" preserveAspectRatio="xMidYMid meet">
  <defs>
    <radialGradient id="ohlao-mural-glow" cx="50%%" cy="100%%" r="58%%" fx="50%%" fy="96%%">
      <stop offset="0%%" stop-color="%s" stop-opacity="%s"/>
      <stop offset="50%%" stop-color="%s" stop-opacity="0.06"/>
      <stop offset="100%%" stop-color="%s" stop-opacity="0"/>
    </radialGradient>
    <style>
      .oh-m-breathe { animation: oh-m-breathe 9s ease-in-out infinite; transform-origin: 450px 860px; }
      .oh-m-seal    { animation: oh-m-seal 6.4s ease-in-out infinite; transform-origin: 842px 62px; }
      .oh-m-float   { animation: oh-m-float 13s ease-in-out infinite; }
      .oh-m-float2  { animation: oh-m-float 16s ease-in-out -5s infinite; }
      @keyframes oh-m-breathe {
        0%%, 100%% { opacity: 0.68; }
        50%% { opacity: 1; }
      }
      @keyframes oh-m-seal {
        0%%, 100%% { opacity: 0.78; }
        50%% { opacity: 1; }
      }
      @keyframes oh-m-float {
        0%%   { transform: translateY(24px); opacity: 0; }
        22%%  { opacity: %s; }
        78%%  { opacity: 0.24; }
        100%% { transform: translateY(-140px); opacity: 0; }
      }
      @media (prefers-reduced-motion: reduce) {
        .oh-m-breathe, .oh-m-seal, .oh-m-float, .oh-m-float2 { animation: none; }
      }
    </style>
  </defs>
  <g fill="none" stroke="%s" stroke-opacity="%s" stroke-width="1">
    <path d="M26 78 L26 26 L78 26 M36 62 L36 36 L62 36"/>
    <path d="M26 822 L26 874 L78 874 M36 838 L36 864 L62 864"/>
    <path d="M874 822 L874 874 L822 874 M864 838 L864 864 L838 864"/>
    <path d="M822 26 L874 26 L874 78" stroke="%s" stroke-opacity="%s"/>
  </g>
  <g class="oh-m-seal">
    <rect x="816" y="34" width="38" height="58" rx="4" fill="none" stroke="%s" stroke-opacity="0.56" stroke-width="1.1"/>
    <rect x="820" y="38" width="30" height="50" rx="2" fill="none" stroke="%s" stroke-opacity="0.28" stroke-width="0.8"/>
    <text x="835" y="59" text-anchor="middle" fill="%s" fill-opacity="0.82" font-family="ui-serif, Georgia, serif" font-size="11" letter-spacing="1">%s</text>
    <text x="835" y="77" text-anchor="middle" fill="%s" fill-opacity="0.48" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="6.8" letter-spacing="0.6">%s</text>
  </g>
  <ellipse class="oh-m-breathe" cx="450" cy="866" rx="430" ry="126" fill="url(#ohlao-mural-glow)"/>
  <g class="oh-m-float">
    <path d="M196 790 Q206 780 216 790 Q206 800 196 790 Z" fill="none" stroke="%s" stroke-width="0.9" stroke-opacity="0.55"/>
    <circle cx="520" cy="796" r="2.2" fill="%s" fill-opacity="0.48"/>
  </g>
  <g class="oh-m-float2">
    <path d="M674 788 Q684 778 694 788 Q684 798 674 788 Z" fill="none" stroke="%s" stroke-width="0.9" stroke-opacity="0.48"/>
    <circle cx="348" cy="792" r="2" fill="%s" fill-opacity="0.42"/>
  </g>
</svg>
`,
			secondary, glowOpacity, accent, bg,
			grainOpacity,
			secondary, ringOpacity, accent, ringOpacity,
			secondary, accent, secondary, code, fg, label,
			secondary, accent, accent, secondary,
		)

	case "petals":
		// 花瓣流光（和纸/二次元骨架）：右上角极简印标 + 斜向轻盈飘落花瓣与微光尘粒
		return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 900 900" preserveAspectRatio="xMidYMid meet">
  <defs>
    <radialGradient id="ohlao-petals-glow" cx="50%%" cy="100%%" r="56%%" fx="50%%" fy="98%%">
      <stop offset="0%%" stop-color="%s" stop-opacity="%s"/>
      <stop offset="55%%" stop-color="%s" stop-opacity="0.05"/>
      <stop offset="100%%" stop-color="%s" stop-opacity="0"/>
    </radialGradient>
    <style>
      .oh-p-breathe { animation: oh-p-breathe 8.2s ease-in-out infinite; transform-origin: 450px 860px; }
      .oh-p-drift-a { animation: oh-p-drift 14s linear infinite; }
      .oh-p-drift-b { animation: oh-p-drift 11.5s linear -4.2s infinite; }
      .oh-p-drift-c { animation: oh-p-drift 16.5s linear -8.8s infinite; }
      .oh-p-twinkle { animation: oh-p-twinkle 4.8s ease-in-out infinite; }
      @keyframes oh-p-breathe {
        0%%, 100%% { opacity: 0.72; }
        50%% { opacity: 1; }
      }
      @keyframes oh-p-drift {
        0%%   { transform: translate(32px, -36px) rotate(0deg); opacity: 0; }
        16%%  { opacity: %s; }
        82%%  { opacity: 0.34; }
        100%% { transform: translate(-86px, 240px) rotate(48deg); opacity: 0; }
      }
      @keyframes oh-p-twinkle {
        0%%, 100%% { opacity: 0.25; }
        50%% { opacity: 0.85; }
      }
      @media (prefers-reduced-motion: reduce) {
        .oh-p-breathe, .oh-p-drift-a, .oh-p-drift-b, .oh-p-drift-c, .oh-p-twinkle { animation: none; }
      }
    </style>
  </defs>
  <g>
    <rect x="748" y="32" width="118" height="28" rx="14" fill="none" stroke="%s" stroke-opacity="%s" stroke-width="0.9"/>
    <circle cx="764" cy="46" r="3.2" fill="%s" fill-opacity="0.72"/>
    <text x="774" y="44" fill="%s" fill-opacity="0.76" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="8.6" letter-spacing="1">%s</text>
    <text x="774" y="54" fill="%s" fill-opacity="0.42" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="6.8" letter-spacing="0.8">%s</text>
  </g>
  <g class="oh-p-drift-a">
    <path d="M680 110 C690 100 704 106 696 120 C688 130 674 122 680 110 Z" fill="%s" fill-opacity="0.52"/>
    <path d="M310 180 C318 172 329 177 322 188 C316 196 305 190 310 180 Z" fill="%s" fill-opacity="0.40"/>
  </g>
  <g class="oh-p-drift-b">
    <path d="M520 140 C529 131 541 137 534 149 C527 158 514 150 520 140 Z" fill="%s" fill-opacity="0.46"/>
    <path d="M790 210 C798 202 808 207 802 218 C796 226 785 220 790 210 Z" fill="%s" fill-opacity="0.38"/>
  </g>
  <g class="oh-p-drift-c">
    <path d="M210 128 C219 119 231 125 224 137 C217 146 204 138 210 128 Z" fill="%s" fill-opacity="0.44"/>
    <path d="M610 230 C618 222 628 227 622 238 C616 246 605 240 610 230 Z" fill="%s" fill-opacity="0.36"/>
  </g>
  <g class="oh-p-twinkle">
    <circle cx="240" cy="760" r="1.8" fill="%s"/>
    <circle cx="468" cy="790" r="1.6" fill="%s"/>
    <circle cx="712" cy="752" r="1.9" fill="%s"/>
  </g>
  <ellipse class="oh-p-breathe" cx="450" cy="862" rx="420" ry="118" fill="url(#ohlao-petals-glow)"/>
</svg>
`,
			accent, glowOpacity, secondary, bg,
			grainOpacity,
			accent, ringOpacity, accent, accent, code, fg, label,
			accent, secondary, secondary, accent, accent, secondary,
			accent, secondary, accent,
		)

	case "stardust":
		// 极简星尘（Nisoo 净白/工作室骨架）：右上角克制等宽微标 + 底部柔光呼吸与细密上升微点
		return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 900 900" preserveAspectRatio="xMidYMid meet">
  <defs>
    <radialGradient id="ohlao-dust-glow" cx="50%%" cy="100%%" r="52%%" fx="50%%" fy="98%%">
      <stop offset="0%%" stop-color="%s" stop-opacity="%s"/>
      <stop offset="55%%" stop-color="%s" stop-opacity="0.04"/>
      <stop offset="100%%" stop-color="%s" stop-opacity="0"/>
    </radialGradient>
    <style>
      .oh-d-breathe { animation: oh-d-breathe 9s ease-in-out infinite; transform-origin: 450px 865px; }
      .oh-d-rise-a  { animation: oh-d-rise 14s linear infinite; }
      .oh-d-rise-b  { animation: oh-d-rise 10.5s linear -4.5s infinite; }
      .oh-d-rise-c  { animation: oh-d-rise 12.2s linear -8.1s infinite; }
      @keyframes oh-d-breathe {
        0%%, 100%% { opacity: 0.65; }
        50%% { opacity: 1; }
      }
      @keyframes oh-d-rise {
        0%%   { transform: translateY(28px); opacity: 0; }
        20%%  { opacity: %s; }
        80%%  { opacity: 0.22; }
        100%% { transform: translateY(-160px); opacity: 0; }
      }
      @media (prefers-reduced-motion: reduce) {
        .oh-d-breathe, .oh-d-rise-a, .oh-d-rise-b, .oh-d-rise-c { animation: none; }
      }
    </style>
  </defs>
  <g>
    <line x1="742" y1="36" x2="742" y2="56" stroke="%s" stroke-opacity="0.45" stroke-width="1"/>
    <circle cx="742" cy="46" r="2.2" fill="%s" fill-opacity="0.72"/>
    <text x="754" y="43" fill="%s" fill-opacity="0.72" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="9" letter-spacing="1.2">%s</text>
    <text x="754" y="55" fill="%s" fill-opacity="0.42" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="7.2" letter-spacing="1">%s</text>
  </g>
  <ellipse class="oh-d-breathe" cx="450" cy="866" rx="400" ry="104" fill="url(#ohlao-dust-glow)"/>
  <g class="oh-d-rise-a">
    <circle cx="188" cy="792" r="1.7" fill="%s"/>
    <circle cx="492" cy="786" r="1.4" fill="%s"/>
    <circle cx="724" cy="794" r="1.6" fill="%s"/>
  </g>
  <g class="oh-d-rise-b">
    <circle cx="296" cy="788" r="1.4" fill="%s"/>
    <circle cx="614" cy="792" r="1.7" fill="%s"/>
  </g>
  <g class="oh-d-rise-c">
    <circle cx="384" cy="796" r="1.5" fill="%s"/>
    <circle cx="792" cy="788" r="1.3" fill="%s"/>
  </g>
</svg>
`,
			accent, glowOpacity, secondary, bg,
			grainOpacity,
			border, accent, fg, code, fg, label,
			accent, secondary, accent,
			secondary, accent,
			accent, secondary,
		)

	default: // "orbital" — 原子星轨（Gemini-chan 同款骨架）
		return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 900 900" preserveAspectRatio="xMidYMid meet">
  <defs>
    <radialGradient id="ohlao-col-glow" cx="50%%" cy="100%%" r="56%%" fx="50%%" fy="98%%">
      <stop offset="0%%" stop-color="%s" stop-opacity="%s"/>
      <stop offset="52%%" stop-color="%s" stop-opacity="0.05"/>
      <stop offset="100%%" stop-color="%s" stop-opacity="0"/>
    </radialGradient>
    <linearGradient id="ohlao-star-grad" x1="0%%" y1="0%%" x2="100%%" y2="100%%">
      <stop offset="0%%" stop-color="%s"/>
      <stop offset="100%%" stop-color="%s"/>
    </linearGradient>
    <style>
      .oh-breathe { animation: oh-breathe 8s ease-in-out infinite; transform-origin: 450px 860px; }
      .oh-orbit-a { animation: oh-spin 28s linear infinite; transform-origin: 742px 46px; }
      .oh-orbit-b { animation: oh-spin-rev 16s linear infinite; transform-origin: 742px 46px; }
      .oh-star    { animation: oh-pulse 5.2s ease-in-out infinite; transform-origin: 848px 46px; }
      .oh-g-far   { animation: oh-rise-far 15s linear infinite; }
      .oh-g-mid   { animation: oh-rise-mid 10.5s linear infinite; }
      .oh-g-low   { animation: oh-rise-low 8s ease-in-out infinite; }
      @keyframes oh-breathe {
        0%%, 100%% { opacity: 0.7; }
        50%% { opacity: 1; }
      }
      @keyframes oh-spin {
        from { transform: rotate(0deg); }
        to { transform: rotate(360deg); }
      }
      @keyframes oh-spin-rev {
        from { transform: rotate(360deg); }
        to { transform: rotate(0deg); }
      }
      @keyframes oh-pulse {
        0%%, 18%%, 82%%, 100%% { opacity: 0.18; transform: scale(0.8); }
        50%% { opacity: 0.92; transform: scale(1.06); }
      }
      @keyframes oh-rise-far {
        0%%   { transform: translateY(40px); opacity: 0; }
        16%%  { opacity: %s; }
        82%%  { opacity: 0.28; }
        100%% { transform: translateY(-250px); opacity: 0; }
      }
      @keyframes oh-rise-mid {
        0%%   { transform: translateY(34px); opacity: 0; }
        20%%  { opacity: %s; }
        78%%  { opacity: 0.24; }
        100%% { transform: translateY(-165px); opacity: 0; }
      }
      @keyframes oh-rise-low {
        0%%   { transform: translateY(26px); opacity: 0; }
        24%%  { opacity: %s; }
        74%%  { opacity: 0.20; }
        100%% { transform: translateY(-102px); opacity: 0; }
      }
      @media (prefers-reduced-motion: reduce) {
        .oh-breathe, .oh-orbit-a, .oh-orbit-b, .oh-star,
        .oh-g-far, .oh-g-mid, .oh-g-low { animation: none; }
      }
    </style>
  </defs>

  <g>
    <circle cx="742" cy="46" r="22" fill="none" stroke="%s" stroke-opacity="%s" stroke-width="0.9" stroke-dasharray="3 3"/>
    <circle cx="742" cy="46" r="12" fill="none" stroke="%s" stroke-opacity="%s" stroke-width="0.9"/>
    <circle cx="742" cy="46" r="2.6" fill="%s" fill-opacity="0.78"/>
    <g class="oh-orbit-a">
      <circle cx="742" cy="24" r="1.9" fill="%s"/>
      <circle cx="764" cy="46" r="1.7" fill="%s" fill-opacity="0.8"/>
      <circle cx="742" cy="68" r="1.9" fill="%s"/>
    </g>
    <g class="oh-orbit-b">
      <circle cx="742" cy="34" r="1.6" fill="%s"/>
      <circle cx="742" cy="58" r="1.6" fill="%s"/>
    </g>
    <text x="774" y="42" fill="%s" fill-opacity="0.68" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="9" letter-spacing="1.2">%s</text>
    <text x="774" y="54" fill="%s" fill-opacity="0.40" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="7.5" letter-spacing="0.9">%s</text>
    <g class="oh-star">
      <path d="M848,37 Q848,46 857,46 Q848,46 848,55 Q848,46 839,46 Q848,46 848,37 Z" fill="url(#ohlao-star-grad)"/>
    </g>
  </g>

  <ellipse class="oh-breathe" cx="450" cy="862" rx="420" ry="118" fill="url(#ohlao-col-glow)"/>

  <g class="oh-g-far" style="animation-duration:15.2s;animation-delay:-2.3s">
    <polygon points="154,792 158,785 162,792 158,799" fill="%s" fill-opacity="0.48"/>
  </g>
  <g class="oh-g-mid" style="animation-duration:10.4s;animation-delay:-5.8s">
    <polygon points="266,784 271,776 276,784 271,792" fill="none" stroke="%s" stroke-width="0.9" stroke-opacity="0.65"/>
  </g>
  <g class="oh-g-low" style="animation-duration:8.2s;animation-delay:-1.4s">
    <polygon points="374,794 377.5,788 381,794 377.5,800" fill="%s" fill-opacity="0.44"/>
  </g>
  <g class="oh-g-far" style="animation-duration:14.6s;animation-delay:-8.7s">
    <polygon points="512,786 516.5,778 521,786 516.5,794" fill="%s" fill-opacity="0.42"/>
  </g>
  <g class="oh-g-mid" style="animation-duration:11.0s;animation-delay:-3.9s">
    <polygon points="636,790 640,783 644,790 640,797" fill="none" stroke="%s" stroke-width="0.9" stroke-opacity="0.62"/>
  </g>
  <g class="oh-g-low" style="animation-duration:7.9s;animation-delay:-6.1s">
    <polygon points="752,793 755.5,787 759,793 755.5,799" fill="%s" fill-opacity="0.46"/>
  </g>
</svg>
`,
			secondary, glowOpacity, accent, bg,
			accent, secondary,
			grainOpacity, grainOpacity, grainOpacity,
			secondary, ringOpacity, accent, ringOpacity, secondary,
			secondary, secondary, secondary,
			accent, accent,
			secondary, code, fg, label,
			secondary, accent, accent, secondary, secondary, accent,
		)
	}
}

// buildOhlaoChatBackdropSVG 统一 4 层元素主题模版（Layer 2 · 主页/对话视觉分离）：
// 对话页让主角退场，生成极低干扰柔和氛围底纹 SVG（零脚本/零外链），确保无气泡正文与代码块 100% 清晰可读。
func buildOhlaoChatBackdropSVG(pack craftSkinPack, style string) string {
	normStyle := sanitizeSkinEnum(style, skinAllowedChatColumnStyles, "stardust")
	bg := firstNonEmptyStr(sanitizeSkinHexColor(pack.Background), "#1B1C20")
	accent := firstNonEmptyStr(sanitizeSkinHexColor(pack.Accent), "#7EB0FC")
	secondary := firstNonEmptyStr(sanitizeSkinHexColor(pack.Secondary), "#E2C07D")
	glowA := "0.09"
	glowB := "0.06"
	lineOp := "0.09"
	if pack.Mode == "light" {
		glowA = "0.06"
		glowB = "0.04"
		lineOp = "0.08"
	}

	var decor string
	switch normStyle {
	case "mural":
		decor = fmt.Sprintf(`<g fill="none" stroke="%s" stroke-opacity="%s" stroke-width="1">
    <path d="M40 120 L40 40 L120 40 M1560 120 L1560 40 L1480 40"/>
    <path d="M40 880 L40 960 L120 960 M1560 880 L1560 960 L1480 960"/>
  </g>`, secondary, lineOp)
	case "petals":
		decor = fmt.Sprintf(`<g fill="%s" fill-opacity="%s">
    <ellipse cx="148" cy="184" rx="22" ry="9" transform="rotate(-24 148 184)"/>
    <ellipse cx="1450" cy="240" rx="18" ry="8" transform="rotate(28 1450 240)"/>
    <ellipse cx="1420" cy="820" rx="24" ry="10" transform="rotate(-18 1420 820)"/>
  </g>`, accent, lineOp)
	case "stardust":
		decor = fmt.Sprintf(`<g fill="none" stroke="%s" stroke-opacity="%s" stroke-width="0.9">
    <circle cx="1440" cy="140" r="210"/>
    <circle cx="1440" cy="140" r="320" stroke-dasharray="4 6"/>
  </g>`, accent, lineOp)
	default: // orbital
		decor = fmt.Sprintf(`<g fill="none" stroke="%s" stroke-opacity="%s" stroke-width="1">
    <circle cx="1460" cy="160" r="190"/>
    <ellipse cx="1460" cy="160" rx="280" ry="92" transform="rotate(-18 1460 160)" stroke="%s" stroke-opacity="%s"/>
  </g>`, secondary, lineOp, accent, lineOp)
	}

	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1600 1000" preserveAspectRatio="xMidYMid slice">
  <defs>
    <radialGradient id="ohlao-chat-g1" cx="88%%" cy="12%%" r="46%%">
      <stop offset="0%%" stop-color="%s" stop-opacity="%s"/>
      <stop offset="100%%" stop-color="%s" stop-opacity="0"/>
    </radialGradient>
    <radialGradient id="ohlao-chat-g2" cx="12%%" cy="88%%" r="44%%">
      <stop offset="0%%" stop-color="%s" stop-opacity="%s"/>
      <stop offset="100%%" stop-color="%s" stop-opacity="0"/>
    </radialGradient>
  </defs>
  <rect width="1600" height="1000" fill="%s"/>
  <rect width="1600" height="1000" fill="url(#ohlao-chat-g1)"/>
  <rect width="1600" height="1000" fill="url(#ohlao-chat-g2)"/>
  %s
</svg>
`, accent, glowA, bg, secondary, glowB, bg, bg, decor)
}

// renderOhlaoComposerPetSpritePNG 程序化生成严格合规的 512x320（single-5x8，单格 64x64）透明像素精灵图（体积 <= 64 KiB）。
// Row 0: 待机呼吸 8 帧 · Row 1: 巡游步伐 8 帧 · Row 2: 干活敲击 8 帧 · Row 3: Col0 休眠 / Col1 异常 / Col2..7 思考(1->2->3点) · Row 4: 原地招手确认 8 帧。
func renderOhlaoComposerPetSpritePNG(pack craftSkinPack) []byte {
	const (
		cols   = 8
		rows   = 5
		cell   = 64
		width  = cols * cell // 512
		height = rows * cell // 320
	)
	img := image.NewNRGBA(image.Rect(0, 0, width, height))

	ar, ag, ab, _ := skinHexToRGBInts(firstNonEmptyStr(pack.Accent, "#4C7CF0"), "#4C7CF0")
	sr, sg, sb, _ := skinHexToRGBInts(firstNonEmptyStr(pack.Secondary, "#E2C07D"), "#E2C07D")

	outline := color.NRGBA{R: 28, G: 31, B: 38, A: 255}
	bodyMain := color.NRGBA{R: 244, G: 246, B: 250, A: 255}
	bodyShade := color.NRGBA{R: 214, G: 220, B: 232, A: 255}
	visorBg := color.NRGBA{R: 24, G: 27, B: 36, A: 255}
	accentCol := color.NRGBA{R: uint8(ar), G: uint8(ag), B: uint8(ab), A: 255}
	secondCol := color.NRGBA{R: uint8(sr), G: uint8(sg), B: uint8(sb), A: 255}
	eyeCol := color.NRGBA{R: 125, G: 228, B: 255, A: 255}
	errCol := color.NRGBA{R: 239, G: 68, B: 68, A: 255}
	shadowCol := color.NRGBA{R: 15, G: 23, B: 42, A: 56}
	if pack.Mode == "light" {
		eyeCol = accentCol
	}

	fillRect := func(ox, oy, x, y, w, h int, c color.NRGBA) {
		for dy := 0; dy < h; dy++ {
			py := oy + y + dy
			if py < oy || py >= oy+cell {
				continue
			}
			for dx := 0; dx < w; dx++ {
				px := ox + x + dx
				if px < ox || px >= ox+cell {
					continue
				}
				img.SetNRGBA(px, py, c)
			}
		}
	}

	drawPixelBot := func(row, col int) {
		ox := col * cell
		oy := row * cell

		// 脚底投影统一落在 y=56
		fillRect(ox, oy, 18, 56, 28, 3, shadowCol)

		bob := 0
		legShift := 0
		armWave := 0
		sleepMode := false
		errMode := false
		thinkDots := 0
		confirmSign := false
		workingSpark := false

		switch row {
		case 0: // 待机 8 帧：柔和呼吸 + 偶尔眨眼
			if col%4 == 1 || col%4 == 2 {
				bob = -1
			}
		case 1: // 巡游 8 帧：节奏小碎步
			bob = -(col % 2) * 2
			legShift = (col % 4) - 1
		case 2: // 干活 8 帧：身躯前倾 + 工具火花
			bob = -(col % 2)
			workingSpark = true
		case 3: // 表情：col0 休眠 / col1 异常 / col2..7 思考 1->2->3 点
			switch col {
			case 0:
				sleepMode = true
			case 1:
				errMode = true
			case 2, 3:
				thinkDots = 1
				bob = -(col % 2)
			case 4, 5:
				thinkDots = 2
				bob = -(col % 2)
			default:
				thinkDots = 3
				bob = -(col % 2)
			}
		case 4: // 等待确认 8 帧：原地停步转身招手 + 确认徽标
			bob = -(col % 2)
			armWave = (col % 4)
			confirmSign = true
		}

		// 头顶留白 y:0..9 专门供思考 1->2->3 点或待确认提示点
		if thinkDots > 0 {
			for i := 0; i < thinkDots; i++ {
				fillRect(ox, oy, 20+i*9, 3, 5, 5, secondCol)
				fillRect(ox, oy, 21+i*9, 4, 3, 3, bodyMain)
			}
		}
		if errMode {
			// 红色感叹号提示
			fillRect(ox, oy, 30, 2, 4, 7, errCol)
			fillRect(ox, oy, 30, 10, 4, 3, errCol)
		}
		if sleepMode {
			// 休眠 Z 字微标
			fillRect(ox, oy, 42, 10, 8, 2, secondCol)
			fillRect(ox, oy, 46, 12, 2, 2, secondCol)
			fillRect(ox, oy, 44, 14, 2, 2, secondCol)
			fillRect(ox, oy, 42, 16, 8, 2, secondCol)
		}
		if confirmSign {
			// 顶部暖金确认菱点
			fillRect(ox, oy, 29, 2+(col%2), 6, 6, secondCol)
			fillRect(ox, oy, 31, 4+(col%2), 2, 2, bodyMain)
		}

		baseY := 18 + bob
		if sleepMode {
			baseY = 25
		}

		// 天线与星轨珠
		fillRect(ox, oy, 31, baseY-6, 2, 6, outline)
		fillRect(ox, oy, 29, baseY-9, 6, 4, accentCol)
		fillRect(ox, oy, 31, baseY-8, 2, 2, secondCol)

		// 头部外壳（面朝左）
		fillRect(ox, oy, 16, baseY, 32, 22, outline)
		fillRect(ox, oy, 18, baseY+2, 28, 18, bodyMain)
		fillRect(ox, oy, 38, baseY+2, 8, 18, bodyShade)
		// 左侧面罩屏
		fillRect(ox, oy, 18, baseY+5, 20, 11, visorBg)

		// 眼部表情
		switch {
		case sleepMode:
			fillRect(ox, oy, 21, baseY+11, 5, 2, secondCol)
			fillRect(ox, oy, 29, baseY+11, 5, 2, secondCol)
		case errMode:
			fillRect(ox, oy, 21, baseY+8, 4, 4, errCol)
			fillRect(ox, oy, 29, baseY+8, 4, 4, errCol)
		case row == 0 && col == 6: // 眨眼帧
			fillRect(ox, oy, 21, baseY+10, 5, 2, eyeCol)
			fillRect(ox, oy, 29, baseY+10, 5, 2, eyeCol)
		default:
			fillRect(ox, oy, 21, baseY+8, 4, 5, eyeCol)
			fillRect(ox, oy, 29, baseY+8, 4, 5, eyeCol)
			fillRect(ox, oy, 21, baseY+8, 2, 2, bodyMain)
			fillRect(ox, oy, 29, baseY+8, 2, 2, bodyMain)
		}

		// 身体躯干与星标围巾
		torsoY := baseY + 21
		torsoH := 13
		if sleepMode {
			torsoH = 9
		}
		fillRect(ox, oy, 20, torsoY, 24, torsoH, outline)
		fillRect(ox, oy, 22, torsoY+2, 20, torsoH-4, accentCol)
		fillRect(ox, oy, 22, torsoY+2, 20, 3, secondCol)

		// 手臂（工作/招手动态）
		if confirmSign {
			waveY := torsoY - 4 - (armWave%2)*4
			fillRect(ox, oy, 12, waveY, 7, 10, outline)
			fillRect(ox, oy, 14, waveY+2, 3, 6, bodyMain)
			fillRect(ox, oy, 44, torsoY+2, 6, 8, outline)
		} else if workingSpark {
			fillRect(ox, oy, 12, torsoY+1+(col%2)*2, 8, 5, outline)
			fillRect(ox, oy, 8, torsoY-1+(col%3)*2, 4, 4, secondCol)
			fillRect(ox, oy, 44, torsoY+2, 6, 7, outline)
		} else if !sleepMode {
			fillRect(ox, oy, 15, torsoY+3, 5, 7, outline)
			fillRect(ox, oy, 44, torsoY+3, 5, 7, outline)
		}

		// 脚部稳落 y=55..56
		if sleepMode {
			fillRect(ox, oy, 20, 52, 10, 4, outline)
			fillRect(ox, oy, 34, 52, 10, 4, outline)
		} else {
			leftFootY := 51
			rightFootY := 51
			if legShift < 0 {
				leftFootY = 49
			} else if legShift > 0 {
				rightFootY = 49
			}
			fillRect(ox, oy, 22, leftFootY, 7, 56-leftFootY, outline)
			fillRect(ox, oy, 35, rightFootY, 7, 56-rightFootY, outline)
			fillRect(ox, oy, 23, leftFootY+1, 5, 3, bodyShade)
			fillRect(ox, oy, 36, rightFootY+1, 5, 3, bodyShade)
		}
	}

	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			drawPixelBot(r, c)
		}
	}

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}

// ---------- 3. JSONC 去注释清洗与 SVG / 光栅图安全校验器 ----------

func stripJSONCCommentsAndTrailingCommas(raw string) string {
	s := strings.TrimPrefix(raw, "\xEF\xBB\xBF")
	var b strings.Builder
	b.Grow(len(s))
	inStr := false
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr {
			b.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		if ch == '"' {
			inStr = true
			b.WriteByte(ch)
			continue
		}
		if ch == '/' && i+1 < len(s) && s[i+1] == '/' {
			i += 2
			for i < len(s) && s[i] != '\n' {
				i++
			}
			if i < len(s) {
				b.WriteByte('\n')
			}
			continue
		}
		if ch == '/' && i+1 < len(s) && s[i+1] == '*' {
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		b.WriteByte(ch)
	}
	noComments := b.String()
	// 去除对象或数组末尾尾随逗号（非字符串内）
	var out strings.Builder
	out.Grow(len(noComments))
	inStr = false
	escaped = false
	for i := 0; i < len(noComments); i++ {
		ch := noComments[i]
		if inStr {
			out.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		if ch == '"' {
			inStr = true
			out.WriteByte(ch)
			continue
		}
		if ch == ',' {
			j := i + 1
			for j < len(noComments) && (noComments[j] == ' ' || noComments[j] == '\t' || noComments[j] == '\r' || noComments[j] == '\n') {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out.WriteByte(ch)
	}
	return out.String()
}

func validateAGThemeSVGBytes(raw []byte, relPath string) error {
	if len(raw) == 0 || len(raw) > agThemeMaxSVGBytes {
		return fmt.Errorf("SVG 体积超限 (%d B): %s", len(raw), relPath)
	}
	text := string(raw)
	if !strings.Contains(strings.ToLower(text), "<svg") {
		return fmt.Errorf("无效 SVG 文件（缺少 <svg 根节点）: %s", relPath)
	}
	for _, pat := range agThemeSVGForbiddenPatterns {
		if pat.MatchString(text) {
			return fmt.Errorf("SVG 包含禁止的脚本或外链内容: %s", relPath)
		}
	}
	return nil
}

func validateAGThemeRasterBytes(raw []byte, ext, relPath string) error {
	if len(raw) == 0 || len(raw) > agThemeMaxRasterBytes {
		return fmt.Errorf("图片体积超限 (%d B): %s", len(raw), relPath)
	}
	switch ext {
	case ".png":
		if len(raw) < 8 || raw[0] != 0x89 || raw[1] != 0x50 || raw[2] != 0x4E || raw[3] != 0x47 {
			return fmt.Errorf("PNG 文件魔数校验失败: %s", relPath)
		}
	case ".jpg", ".jpeg":
		if len(raw) < 3 || raw[0] != 0xFF || raw[1] != 0xD8 || raw[2] != 0xFF {
			return fmt.Errorf("JPEG 文件魔数校验失败: %s", relPath)
		}
	case ".webp":
		if len(raw) < 12 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WEBP" {
			return fmt.Errorf("WebP 文件魔数校验失败: %s", relPath)
		}
	default:
		return fmt.Errorf("不支持的图片格式 %s: %s", ext, relPath)
	}
	return nil
}

func validateSafeLocalAGThemeArchive(rawPath string) (string, error) {
	abs := localFilePathFromMediaRef(rawPath)
	if abs == "" {
		return "", fmt.Errorf("无效或不受信任的本地主题包路径")
	}
	if realP, err := filepath.EvalSymlinks(abs); err == nil {
		if strings.HasPrefix(realP, `\\`) || strings.HasPrefix(realP, "//") {
			return "", fmt.Errorf("拒绝访问网络共享路径")
		}
		abs = realP
	}
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("主题包文件不存在或不是普通文件")
	}
	if st.Size() <= 4 || st.Size() > agThemeMaxArchiveBytes {
		return "", fmt.Errorf("主题包体积超出 16MB 安全上限")
	}
	ext := strings.ToLower(filepath.Ext(abs))
	if ext != ".agtheme" && ext != ".zip" {
		return "", fmt.Errorf("仅支持 .agtheme 或 .zip 格式的主题包")
	}
	f, err := os.Open(abs)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return "", fmt.Errorf("读取主题包头失败")
	}
	if magic[0] != 'P' || magic[1] != 'K' {
		return "", fmt.Errorf("主题包不是合法的 ZIP/.agtheme 归档")
	}
	return abs, nil
}

// ---------- 4. 数据结构：已安装主题插件 + 社区精选目录 ----------

type agThemeVariantDTO struct {
	ID             string            `json:"id"`
	Label          string            `json:"label"`
	Mode           string            `json:"mode"`
	File           string            `json:"file,omitempty"`
	CoverURL       string            `json:"coverUrl,omitempty"`
	CoverRendering string            `json:"coverRendering,omitempty"`
	HasWallpaper   bool              `json:"hasWallpaper"`
	HasChatColumn  bool              `json:"hasChatColumn"`
	Swatches       []string          `json:"swatches"`
	Preview        map[string]string `json:"preview"`
}

type agThemeInstalledPluginDTO struct {
	PluginID       string              `json:"pluginId"`
	Name           string              `json:"name"`
	DisplayName    string              `json:"displayName"`
	Version        string              `json:"version,omitempty"`
	Description    string              `json:"description,omitempty"`
	AuthorName     string              `json:"authorName,omitempty"`
	AuthorURL      string              `json:"authorUrl,omitempty"`
	Homepage       string              `json:"homepage,omitempty"`
	CoverURL       string              `json:"coverUrl,omitempty"`
	CoverRendering string              `json:"coverRendering,omitempty"`
	HasComposerPet bool                `json:"hasComposerPet"`
	HasChatColumn  bool                `json:"hasChatColumn"`
	IsOhlaoManaged bool                `json:"isOhlaoManaged"`
	EnabledInAG    bool                `json:"enabledInAg"`
	DisabledInAG   bool                `json:"disabledInAg"`
	Variants       []agThemeVariantDTO `json:"variants"`
}

type agThemeCommunityItemDTO struct {
	ID             string              `json:"id"`
	PluginID       string              `json:"pluginId"`
	Source         string              `json:"source"` // "gemini-chan" | "antigravity-themes"
	Name           string              `json:"name"`
	DisplayName    string              `json:"displayName"`
	Description    string              `json:"description"`
	Version        string              `json:"version"`
	AuthorName     string              `json:"authorName"`
	AuthorURL      string              `json:"authorUrl"`
	Homepage       string              `json:"homepage"`
	License        string              `json:"license"`
	DownloadURL    string              `json:"downloadUrl"`
	FallbackURL    string              `json:"fallbackUrl,omitempty"`
	SHA256         string              `json:"sha256,omitempty"`
	CoverURL       string              `json:"coverUrl,omitempty"`
	CoverLightURL  string              `json:"coverLightUrl,omitempty"`
	CoverDarkURL   string              `json:"coverDarkUrl,omitempty"`
	CoverRendering string              `json:"coverRendering,omitempty"`
	HasComposerPet bool                `json:"hasComposerPet"`
	HasChatColumn  bool                `json:"hasChatColumn"`
	HasWallpaper   bool                `json:"hasWallpaper"`
	Tags           []string            `json:"tags,omitempty"`
	Swatches       []string            `json:"swatches"`
	Variants       []agThemeVariantDTO `json:"variants"`
	Installed      bool                `json:"installed"`
}

type skinReceiptItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"` // "instant" | "restart" | "manual_preset" | "skipped"
	Detail      string `json:"detail"`
	PresetLabel string `json:"presetLabel,omitempty"`
}

func skinReceiptTargetName(id string) string {
	switch normalizeSkinTargetID(id) {
	case "antigravity":
		return "Antigravity"
	case "vscode":
		return "VS Code"
	case "cursor":
		return "Cursor"
	case "windows-terminal":
		return "Windows Terminal"
	case "cherry":
		return "Cherry Studio"
	case "nisoo":
		return "Nisoo · 阿栖"
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "gemini":
		return "Gemini CLI"
	case "opencode":
		return "OpenCode"
	case "pi":
		return "Pi"
	default:
		return id
	}
}

func buildSkinApplyReceipt(applied, skipped []string, agPresetLabel string, agDisabled bool) []skinReceiptItem {
	out := make([]skinReceiptItem, 0, len(applied)+len(skipped)+2)
	out = append(out, skinReceiptItem{
		ID:     "ohlao-assistant",
		Name:   "OHLAO 助手",
		Status: "instant",
		Detail: "助手配色/壁纸已实时生效",
	})
	seen := map[string]bool{"ohlao-assistant": true}
	if strings.TrimSpace(agPresetLabel) != "" {
		detail := fmt.Sprintf("在 Antigravity「设置 → 外观」选「%s」即生效", agPresetLabel)
		if agDisabled {
			detail = fmt.Sprintf("先在 Antigravity 插件列表启用，再选预设「%s」", agPresetLabel)
		}
		out = append(out, skinReceiptItem{
			ID:          "antigravity",
			Name:        "Antigravity",
			Status:      "manual_preset",
			Detail:      detail,
			PresetLabel: agPresetLabel,
		})
		seen["antigravity"] = true
	}
	for _, raw := range applied {
		id := normalizeSkinTargetID(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		switch id {
		case "antigravity":
			out = append(out, skinReceiptItem{
				ID:     id,
				Name:   "Antigravity",
				Status: "manual_preset",
				Detail: "已写入主题插件，在 Antigravity「设置 → 外观」切换预设生效",
			})
		case "vscode", "cursor", "windows-terminal", "cherry", "nisoo":
			out = append(out, skinReceiptItem{
				ID:     id,
				Name:   skinReceiptTargetName(id),
				Status: "instant",
				Detail: "配置已热写入，切回窗口即刻呈现",
			})
		default:
			out = append(out, skinReceiptItem{
				ID:     id,
				Name:   skinReceiptTargetName(id),
				Status: "restart",
				Detail: "主题/终端配置已写入，新开终端生效",
			})
		}
	}
	for _, raw := range skipped {
		trim := strings.TrimSpace(raw)
		if trim == "" {
			continue
		}
		idPart := trim
		reason := "未安装或未勾选"
		if idx := strings.IndexAny(trim, ":(（"); idx > 0 {
			idPart = strings.TrimSpace(trim[:idx])
			reason = strings.TrimSpace(strings.Trim(trim[idx+1:], " )）"))
		}
		norm := normalizeSkinTargetID(idPart)
		if norm != "" && seen[norm] {
			continue
		}
		out = append(out, skinReceiptItem{
			ID:     firstNonEmptyStr(norm, idPart),
			Name:   skinReceiptTargetName(firstNonEmptyStr(norm, idPart)),
			Status: "skipped",
			Detail: firstNonEmptyStr(reason, "已跳过"),
		})
	}
	return out
}

func extractAGWallpaperCoverRelPath(wallpapers map[string]any) string {
	if wallpapers == nil {
		return ""
	}
	for _, key := range []string{"home", "chat", "chatColumn"} {
		slot, ok := wallpapers[key]
		if !ok || slot == nil {
			continue
		}
		switch v := slot.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		case map[string]any:
			if src, ok := v["src"].(string); ok && strings.TrimSpace(src) != "" {
				return strings.TrimSpace(src)
			}
		}
	}
	return ""
}

func resolveSafeAGPluginAssetPath(pluginDir, relSrc string) (string, string, bool) {
	rel := strings.TrimSpace(relSrc)
	if rel == "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") || strings.Contains(rel, "://") {
		return "", "", false
	}
	cleanRel := path.Clean("/" + strings.ReplaceAll(rel, "\\", "/"))
	cleanRel = strings.TrimPrefix(cleanRel, "/")
	if cleanRel == "" || strings.HasPrefix(cleanRel, "..") || strings.Contains(cleanRel, "/..") {
		return "", "", false
	}
	ext := strings.ToLower(path.Ext(cleanRel))
	var mime string
	switch ext {
	case ".svg":
		mime = "image/svg+xml"
	case ".png":
		mime = "image/png"
	case ".jpg", ".jpeg":
		mime = "image/jpeg"
	case ".webp":
		mime = "image/webp"
	default:
		return "", "", false
	}
	absPlugin, err1 := filepath.Abs(pluginDir)
	if err1 != nil {
		return "", "", false
	}
	realPlugin, err2 := filepath.EvalSymlinks(absPlugin)
	if err2 != nil {
		realPlugin = absPlugin
	}
	candidate := filepath.Join(absPlugin, filepath.FromSlash(cleanRel))
	realCand, err3 := filepath.EvalSymlinks(candidate)
	if err3 != nil {
		return "", "", false
	}
	if !strings.HasPrefix(strings.ToLower(realCand), strings.ToLower(realPlugin+string(os.PathSeparator))) {
		return "", "", false
	}
	st, err4 := os.Stat(realCand)
	if err4 != nil || st.IsDir() || st.Size() <= 0 || st.Size() > agThemeMaxRasterBytes {
		return "", "", false
	}
	return realCand, mime, true
}

type agThemeParsedJSON struct {
	ID         string            `json:"id"`
	Label      string            `json:"label"`
	Mode       string            `json:"mode"`
	Seeds      map[string]string `json:"seeds"`
	Syntax     map[string]string `json:"syntax"`
	Wallpapers map[string]any    `json:"wallpapers"`
}

type agThemeManifestJSON struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	DisplaySnake string `json:"display_name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Homepage    string `json:"homepage"`
	Author      any    `json:"author"`
	ComposerPet any    `json:"composerPet"`
	I18n        map[string]struct {
		DisplayName string            `json:"displayName"`
		Description string            `json:"description"`
		Labels      map[string]string `json:"labels"`
	} `json:"i18n"`
}

func extractAGManifestAuthor(raw any) (name, url string) {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v), ""
	case map[string]any:
		n, _ := v["name"].(string)
		u, _ := v["url"].(string)
		return strings.TrimSpace(n), strings.TrimSpace(u)
	}
	return "", ""
}

func normalizeAGSeedHex(raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "#") {
		return ""
	}
	hexPart := s[1:]
	if len(hexPart) == 3 {
		return sanitizeSkinHexColor(s)
	}
	if len(hexPart) == 6 {
		return sanitizeSkinHexColor(s)
	}
	if len(hexPart) == 8 {
		// #RRGGBBAA -> 取不透明 6 位用于跨端主题转换
		return sanitizeSkinHexColor("#" + hexPart[:6])
	}
	return ""
}

// readAGPluginDisabledMap 只读解析 ~/.gemini/config/config.json，检测哪些插件被用户显式禁用。
func readAGPluginDisabledMap() map[string]bool {
	out := map[string]bool{}
	cfgPath := filepath.Join(filepath.Dir(agPluginsRootDir()), "config.json")
	raw, err := os.ReadFile(cfgPath)
	if err != nil || len(raw) == 0 || len(raw) > 2*1024*1024 {
		return out
	}
	var doc struct {
		Plugins map[string]struct {
			Enabled *bool `json:"enabled"`
		} `json:"plugins"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return out
	}
	for pid, meta := range doc.Plugins {
		if meta.Enabled != nil && !*meta.Enabled {
			out[pid] = true
		}
	}
	return out
}

func scanInstalledAGThemePlugins() []agThemeInstalledPluginDTO {
	root := agPluginsRootDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		return []agThemeInstalledPluginDTO{}
	}
	disabledMap := readAGPluginDisabledMap()
	out := make([]agThemeInstalledPluginDTO, 0, len(entries))
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		pid := ent.Name()
		if !agThemePluginIDRe.MatchString(pid) {
			continue
		}
		pluginDir := filepath.Join(root, pid)
		themesDir := filepath.Join(pluginDir, "themes")
		themeFiles, err := os.ReadDir(themesDir)
		if err != nil {
			continue
		}
		var variants []agThemeVariantDTO
		hasChatCol := false
		for _, tf := range themeFiles {
			if tf.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(tf.Name()))
			if ext != ".json" && ext != ".jsonc" {
				continue
			}
			rawBytes, rerr := os.ReadFile(filepath.Join(themesDir, tf.Name()))
			if rerr != nil || len(rawBytes) == 0 || len(rawBytes) > agThemeMaxJSONBytes {
				continue
			}
			clean := stripJSONCCommentsAndTrailingCommas(string(rawBytes))
			var td agThemeParsedJSON
			if json.Unmarshal([]byte(clean), &td) != nil {
				continue
			}
			if len(td.Seeds) == 0 {
				continue
			}
			bg := normalizeAGSeedHex(td.Seeds["background"])
			fg := normalizeAGSeedHex(td.Seeds["foreground"])
			pri := normalizeAGSeedHex(td.Seeds["primary"])
			surf := firstNonEmptyStr(normalizeAGSeedHex(td.Seeds["card"]), normalizeAGSeedHex(td.Seeds["sidebar"]), bg)
			if bg == "" || fg == "" {
				continue
			}
			mode := strings.ToLower(strings.TrimSpace(td.Mode))
			if mode != "light" && mode != "dark" {
				mode = inferModeFromHex(bg)
			}
			vid := strings.TrimSpace(td.ID)
			if vid == "" {
				vid = strings.TrimSuffix(tf.Name(), filepath.Ext(tf.Name()))
			}
			vLabel := firstNonEmptyStr(strings.TrimSpace(td.Label), vid)
			hasWP := len(td.Wallpapers) > 0
			vChatCol := false
			if td.Wallpapers != nil {
				if cc, ok := td.Wallpapers["chatColumn"]; ok && cc != nil {
					vChatCol = true
					hasChatCol = true
				}
			}
			sw := []string{bg, surf, firstNonEmptyStr(pri, fg), fg}
			vCoverURL := ""
			if wpRel := extractAGWallpaperCoverRelPath(td.Wallpapers); wpRel != "" {
				if _, _, okAsset := resolveSafeAGPluginAssetPath(pluginDir, wpRel); okAsset {
					vCoverURL = "/api/skins/agtheme/asset?pluginId=" + neturl.QueryEscape(pid) + "&variantId=" + neturl.QueryEscape(vid)
				}
			}
			variants = append(variants, agThemeVariantDTO{
				ID:            vid,
				Label:         vLabel,
				Mode:          mode,
				File:          tf.Name(),
				CoverURL:      vCoverURL,
				HasWallpaper:  hasWP,
				HasChatColumn: vChatCol,
				Swatches:      sw,
				Preview: map[string]string{
					"background": bg,
					"surface":    surf,
					"primary":    firstNonEmptyStr(pri, fg),
					"foreground": fg,
				},
			})
		}
		if len(variants) == 0 {
			continue
		}
		sort.Slice(variants, func(i, j int) bool {
			return variants[i].ID < variants[j].ID
		})

		var mf agThemeManifestJSON
		if mfBytes, merr := os.ReadFile(filepath.Join(pluginDir, "plugin.json")); merr == nil && len(mfBytes) > 0 && len(mfBytes) <= agThemeMaxJSONBytes {
			_ = json.Unmarshal([]byte(stripJSONCCommentsAndTrailingCommas(string(mfBytes))), &mf)
		}
		authorName, authorURL := extractAGManifestAuthor(mf.Author)
		dispName := firstNonEmptyStr(mf.DisplayName, mf.DisplaySnake, mf.Name, pid)
		desc := strings.TrimSpace(mf.Description)
		if zh, ok := mf.I18n["zh-CN"]; ok {
			if strings.TrimSpace(zh.DisplayName) != "" {
				dispName = strings.TrimSpace(zh.DisplayName)
			}
			if strings.TrimSpace(zh.Description) != "" {
				desc = strings.TrimSpace(zh.Description)
			}
		}

		isDisabled := disabledMap[pid]
		pluginCoverURL := ""
		for _, v := range variants {
			if v.CoverURL != "" {
				pluginCoverURL = v.CoverURL
				break
			}
		}
		out = append(out, agThemeInstalledPluginDTO{
			PluginID:       pid,
			Name:           firstNonEmptyStr(mf.Name, pid),
			DisplayName:    dispName,
			Version:        strings.TrimSpace(mf.Version),
			Description:    desc,
			AuthorName:     authorName,
			AuthorURL:      authorURL,
			Homepage:       strings.TrimSpace(mf.Homepage),
			CoverURL:       pluginCoverURL,
			HasComposerPet: mf.ComposerPet != nil,
			HasChatColumn:  hasChatCol,
			IsOhlaoManaged: pid == "ohlao-craft-themes" || pid == "craft-studio-themes",
			EnabledInAG:    !isDisabled,
			DisabledInAG:   isDisabled,
			Variants:       variants,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PluginID == "ohlao-craft-themes" {
			return true
		}
		if out[j].PluginID == "ohlao-craft-themes" {
			return false
		}
		return out[i].PluginID < out[j].PluginID
	})
	return out
}

func inferModeFromHex(hexStr string) string {
	r, g, b, _ := skinHexToRGBInts(hexStr, "#1B1C20")
	lum := 0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)
	if lum >= 145 {
		return "light"
	}
	return "dark"
}

// ---------- 5. 社区精选元数据（Gemini-chan + antigravity-themes 线上拉取 + 离线索引兜底） ----------

func geminiChanCommunityItem() agThemeCommunityItemDTO {
	return agThemeCommunityItemDTO{
		ID:             "gemini-chan-theme",
		PluginID:       "gemini-chan-theme",
		Source:         "gemini-chan",
		Name:           "gemini-chan-theme",
		DisplayName:    "Gemini-chan 三元素（Carbon / Neon / Helium）",
		Description:    "OrangeOrcaDraws 原创三元素主题：Carbon 暗石墨金、Neon 霓虹暗紫、Helium 浅冰银蓝，自带零脚本旋转原子轨道与上升晶粒 chatColumn 动效。",
		Version:        "2.0.1",
		AuthorName:     "OrangeOrcaDraws",
		AuthorURL:      "https://x.com/OrangeOrcaDraws",
		Homepage:       "https://github.com/OrangeOrcaDraws/gemini-chan-theme",
		License:        "MITNC-1.0 / CC BY-NC-SA 4.0",
		DownloadURL:    "https://codeload.github.com/OrangeOrcaDraws/gemini-chan-theme/zip/refs/heads/main",
		FallbackURL:    "https://github.com/OrangeOrcaDraws/gemini-chan-theme/archive/refs/heads/main.zip",
		CoverURL:       "https://cdn.jsdelivr.net/gh/OrangeOrcaDraws/gemini-chan-theme@main/assets/home-carbon.webp",
		CoverLightURL:  "https://cdn.jsdelivr.net/gh/OrangeOrcaDraws/gemini-chan-theme@main/assets/home-helium.webp",
		CoverDarkURL:   "https://cdn.jsdelivr.net/gh/OrangeOrcaDraws/gemini-chan-theme@main/assets/home-carbon.webp",
		HasComposerPet: false,
		HasChatColumn:  true,
		HasWallpaper:   true,
		Tags:           []string{"trilogy", "chatColumn", "animated", "light", "dark"},
		Swatches:       []string{"#1B1C20", "#3D6CD4", "#B84967", "#C4CDDB"},
		Variants: []agThemeVariantDTO{
			{
				ID: "gemini-carbon", Label: "Gemini · Carbon", Mode: "dark",
				HasWallpaper: true, HasChatColumn: true,
				Swatches: []string{"#1B1C20", "#212329", "#3D6CD4", "#E2C07D"},
				Preview:  map[string]string{"background": "#1B1C20", "surface": "#212329", "primary": "#3D6CD4", "foreground": "#C6C8CE"},
			},
			{
				ID: "gemini-neon", Label: "Gemini · Neon", Mode: "dark",
				HasWallpaper: true, HasChatColumn: true,
				Swatches: []string{"#1A1C25", "#202330", "#B84967", "#EB7C8E"},
				Preview:  map[string]string{"background": "#1A1C25", "surface": "#202330", "primary": "#B84967", "foreground": "#C6C8D2"},
			},
			{
				ID: "gemini-helium", Label: "Gemini · Helium", Mode: "light",
				HasWallpaper: true, HasChatColumn: true,
				Swatches: []string{"#C4CDDB", "#D8DFE9", "#3B71DC", "#262D40"},
				Preview:  map[string]string{"background": "#C4CDDB", "surface": "#D8DFE9", "primary": "#3B71DC", "foreground": "#262D40"},
			},
		},
	}
}

func dunhuangCommunityItem() agThemeCommunityItemDTO {
	return agThemeCommunityItemDTO{
		ID:             "agy-dunhuang-theme",
		PluginID:       "agy-dunhuang-theme",
		Source:         "github-community",
		Name:           "agy-dunhuang-theme",
		DisplayName:    "敦煌飞天（莫高双模式）",
		Description:    "itwanger 原创敦煌莫高窟矿物颜料主题：白天暖砂壁画浅色，夜里玄金石窟深色，配高清壁画背景。",
		Version:        "1.0.0",
		AuthorName:     "itwanger",
		AuthorURL:      "https://github.com/itwanger",
		Homepage:       "https://github.com/itwanger/agy-dunhuang-theme",
		License:        "MIT",
		DownloadURL:    "https://codeload.github.com/itwanger/agy-dunhuang-theme/zip/refs/heads/main",
		FallbackURL:    "https://codeload.github.com/itwanger/agy-dunhuang-theme/zip/refs/heads/master",
		CoverURL:       "https://cdn.jsdelivr.net/gh/itwanger/agy-dunhuang-theme@main/assets/home-dark.jpg",
		CoverLightURL:  "https://cdn.jsdelivr.net/gh/itwanger/agy-dunhuang-theme@main/assets/home-light.jpg",
		CoverDarkURL:   "https://cdn.jsdelivr.net/gh/itwanger/agy-dunhuang-theme@main/assets/home-dark.jpg",
		HasComposerPet: false,
		HasChatColumn:  false,
		HasWallpaper:   true,
		Tags:           []string{"dual", "light", "dark", "dunhuang", "chinese-art"},
		Swatches:       []string{"#F6EFE2", "#C45A34", "#1B1612", "#D6A24F"},
		Variants: []agThemeVariantDTO{
			{
				ID: "dunhuang-light", Label: "敦煌飞天 · 浅色", Mode: "light",
				HasWallpaper: true, HasChatColumn: false,
				Swatches: []string{"#F6EFE2", "#EFE4D0", "#C45A34", "#2E2118"},
				Preview:  map[string]string{"background": "#F6EFE2", "surface": "#EFE4D0", "primary": "#C45A34", "foreground": "#2E2118"},
			},
			{
				ID: "dunhuang-dark", Label: "敦煌飞天 · 深色", Mode: "dark",
				HasWallpaper: true, HasChatColumn: false,
				Swatches: []string{"#1B1612", "#261E18", "#D6A24F", "#F2E6D0"},
				Preview:  map[string]string{"background": "#1B1612", "surface": "#261E18", "primary": "#D6A24F", "foreground": "#F2E6D0"},
			},
		},
	}
}

func offlineAntigravityThemesCommunityItems() []agThemeCommunityItemDTO {
	const (
		cdnBase = "https://cdn.jsdelivr.net/gh/yuzhiqiang1993/antigravity-themes@main/"
		rawBase = "https://raw.githubusercontent.com/yuzhiqiang1993/antigravity-themes/main/"
		repoURL = "https://github.com/yuzhiqiang1993/antigravity-themes"
	)
	type seedRow struct {
		id, dispZH, descZH, author, authorURL, ver, archivePath, sha256, coverPath, coverRender string
		hasPet                                                                                  bool
		darkSw, lightSw                                                                         [4]string // bg, surf, pri, fg
	}
	rows := []seedRow{
		{"antigravity-studio-4a215d63", "小章爱划水", "日夜双色像素海洋与输入框互动章鱼伙伴。", "yuzhiqiang1993", "https://github.com/yuzhiqiang1993", "1.2.6", "dist/antigravity-studio-4a215d63.agtheme", "8fee35f0204511100507f50ced849305839bb2532dd80b668a80af9865988c6d", "themes/yuzhiqiang1993/antigravity-studio/assets/home-dark.svg", "pixelated", true, [4]string{"#080F20", "#101E36", "#5ADFFF", "#E8F4FF"}, [4]string{"#F4FAFF", "#F2F9FF", "#115ADC", "#0F2342"}},
		{"sakura-washi-ca7795f4", "樱雪和纸", "Rosé Pine 风格的日夜樱花主题：白天暖白宣纸与樱枝，夜里墨紫月幕与飘落夜樱。", "yuzhiqiang1993", "https://github.com/yuzhiqiang1993", "1.1.0", "dist/sakura-washi-ca7795f4.agtheme", "3233439de5e8c064ba002e6fc86617ee319b517a58944478e3a1e43b28fe05ed", "themes/yuzhiqiang1993/sakura-washi/assets/home.webp", "", false, [4]string{"#18131C", "#221B28", "#EA8CA3", "#F2E8EE"}, [4]string{"#FAF5F2", "#FDF1F4", "#A83E58", "#3C2D31"}},
		{"latte-cloud-4fc6a70a", "拿铁云窗", "Catppuccin 风格的日夜云窗主题：白天雾灰蓝天积云，夜里深靛星月。", "yuzhiqiang1993", "https://github.com/yuzhiqiang1993", "1.1.0", "dist/latte-cloud-4fc6a70a.agtheme", "b35c2f024a1e89495d4595f6b42d7c99976936663ef39c9a4a3300533d6c3b2a", "themes/yuzhiqiang1993/latte-cloud/assets/home.webp", "", false, [4]string{"#181B2A", "#21253A", "#8DA2FB", "#E6EBFA"}, [4]string{"#EFF1F5", "#F4F7FD", "#4F5BD5", "#383B52"}},
		{"matcha-mist-0c0fa1f6", "抹茶晨雾", "Everforest 风格的日夜竹林主题：白天米白宣纸与晨雾青竹，夜里深森灰绿与流萤。", "yuzhiqiang1993", "https://github.com/yuzhiqiang1993", "1.1.0", "dist/matcha-mist-0c0fa1f6.agtheme", "0dd4cc7d2b3be88db9683bd29ac2ba83fd3bc8ebd2fe678df4d6335e20b8f5d5", "themes/yuzhiqiang1993/matcha-mist/assets/home.webp", "", false, [4]string{"#1B221D", "#232C25", "#8FC483", "#E5EBD8"}, [4]string{"#F5F2E6", "#F5F8EF", "#3F6F46", "#364035"}},
		{"nordic-snow-1ad724f4", "初雪极境", "日夜双模式：浅灰蓝北欧雪岭与深蓝极夜动态极光落雪。", "yuzhiqiang1993", "https://github.com/yuzhiqiang1993", "1.0.1", "dist/nordic-snow-1ad724f4.agtheme", "80efe79d47d2620075116d7286053b298c90021bcaa63dfa2835e71ce3cca4c0", "themes/yuzhiqiang1993/nordic-snow/assets/home-light.webp", "", false, [4]string{"#141B26", "#1C2533", "#7CC4E6", "#E7EEF7"}, [4]string{"#F6F8FB", "#F1F7FC", "#276382", "#243242"}},
		{"floating-greenhouse-a5df1555", "浮空温室", "像素风浮空玻璃温室，日夜晴空流云与星空萤火。", "Antigravity Studio", "https://github.com/yuzhiqiang1993", "1.0.0", "dist/floating-greenhouse-a5df1555.agtheme", "5c3fae8ba850cd779854a641cc71baed546b8bffb0291a68b1dcf66e0fa0a2c9", "themes/yuzhiqiang1993/floating-greenhouse/assets/greenhouse-daylight.svg", "", false, [4]string{"#0A151C", "#12232C", "#34D399", "#E3F4EC"}, [4]string{"#EAF2EA", "#F7FBF7", "#15803D", "#1B3326"}},
		{"porcelain-ink-ee73972c", "青花山岚", "水墨青花日夜双模式，白天宣纸釉青，夜里月下墨山。", "Antigravity Studio", "https://github.com/yuzhiqiang1993", "1.0.0", "dist/porcelain-ink-ee73972c.agtheme", "30f352fba626f3c8d5f2df15f0fb6be78279383d674e79da26c4f59654681c21", "themes/yuzhiqiang1993/porcelain-ink/assets/porcelain-day.svg", "", false, [4]string{"#0B1018", "#131C29", "#60A5FA", "#E8EDF5"}, [4]string{"#F5F3EC", "#FBFAF6", "#1D4ED8", "#1B2432"}},
		{"iron-pink-90adab86", "猛男粉", "钛黑与冷瓷白骨架搭配电光粉与冰青撞色，附棱晶动态壁纸。", "yuzhiqiang1993", "https://github.com/yuzhiqiang1993", "1.0.1", "dist/iron-pink-90adab86.agtheme", "d68fd44a135e418b810e93605786b7e4d6a47b810c2429cd0c035a13544883b1", "themes/yuzhiqiang1993/iron-pink/assets/home-light.svg", "", false, [4]string{"#0F0C12", "#19141F", "#FF4D94", "#F5EEF3"}, [4]string{"#F8F4F7", "#FEF1F7", "#D61F69", "#1C1622"}},
		{"kyoto-midnight-rain-0f63387e", "京都夜雨", "日夜京都雨景：白天雾雨神社朱红鸟居，夜里暖黄灯笼与细雨涟漪。", "Antigravity Studio", "https://github.com/yuzhiqiang1993", "1.1.0", "dist/kyoto-midnight-rain-0f63387e.agtheme", "d826b6b1b985c316357653af4cc07a77d8aa6dbe8544f30d63474703d5010e53", "themes/yuzhiqiang1993/kyoto-midnight-rain/assets/kyoto-rain-light.svg", "", false, [4]string{"#0C0E17", "#151826", "#F59E0B", "#ECE7DF"}, [4]string{"#F7F3EC", "#FCF9F4", "#B45309", "#2E2826"}},
		{"abyssal-biolume-dc40e06a", "深渊荧光", "日夜海洋主题：浅海日光清透水母与深海青蓝荧光。", "Antigravity Studio", "https://github.com/yuzhiqiang1993", "1.1.0", "dist/abyssal-biolume-dc40e06a.agtheme", "90d723ec15205c6ec8b2abbd6eb354b861deb314a95cb15b85353939da92a81c", "themes/yuzhiqiang1993/abyssal-biolume/assets/abyssal-biolume-light.svg", "", false, [4]string{"#040D18", "#09192B", "#22D3EE", "#E2F5FB"}, [4]string{"#EEF7FB", "#F7FCFE", "#0B748F", "#143242"}},
		{"sunken-dragon-e141d72c", "沉渊火龙", "Monokai 风格日夜古堡火龙：暖羊皮纸暮霞与炭黑熔岩龙息。", "Antigravity Studio", "https://github.com/yuzhiqiang1993", "1.1.0", "dist/sunken-dragon-e141d72c.agtheme", "80e2ec2e2f16d9e4a154642914160d935633022556d1511e0221385c1dc5b574", "themes/yuzhiqiang1993/sunken-dragon/assets/sunken-dragon-light.svg", "", false, [4]string{"#131117", "#1D1A24", "#F97316", "#F4F1EA"}, [4]string{"#F8F4EE", "#FDFBF7", "#C2410C", "#2C2328"}},
		{"spacetime-d98e96ec", "时空 Spacetime", "宇宙引力漩涡与发光粒子动态 SVG 日夜双模式主题。", "Dellanio", "https://github.com/dellanio", "1.0.0", "dist/spacetime-d98e96ec.agtheme", "2fa390c95c3399ae7f0b7bcfd1b50aa5a4bc75badf84febf04d04a6fd6862f82", "themes/dellanio/spacetime/assets/home-spacetime.svg", "", false, [4]string{"#04070F", "#101525", "#38E8FF", "#EEF4FF"}, [4]string{"#EEF2FF", "#FFFFFF", "#0369A1", "#131A2E"}},
		{"forest-calico-c9be0801", "幽林三花", "晨光青苔小桥与三阶养成像素三花猫输入框伴游伙伴。", "msynannan", "https://github.com/msynannan", "1.1.0", "dist/forest-calico-c9be0801.agtheme", "4d7be1052ceb83408cefeeaaf744a74900c5185a6a73ad034c06ac3aee1b99af", "themes/msynannan/forest-calico/assets/home-light.svg", "pixelated", true, [4]string{"#1C2529", "#243035", "#A2E57B", "#F2FFFC"}, [4]string{"#F3ECDA", "#FAF5E6", "#226A3E", "#2B2319"}},
		{"dev-evolution-972f8faf", "码农进化论", "日夜双色写码工位与三阶演进输入框互动程序员伙伴。", "yuzhiqiang1993", "https://github.com/yuzhiqiang1993", "1.0.7", "dist/dev-evolution-972f8faf.agtheme", "b7ae20c0b6b25f55e77fc820701c95c52a879d210cd06723dff6a2c8168e25b5", "themes/yuzhiqiang1993/dev-evolution/assets/home-light.auto.svg", "", true, [4]string{"#16181D", "#1D2027", "#5FB8A8", "#DCE1E8"}, [4]string{"#FFFFFF", "#FFFFFF", "#2E6BE6", "#1A1D24"}},
		{"shiba-on-duty-24370ed5", "柴犬值班", "暖阳木廊与星空暖灯双模式，配红领巾像素柴犬输入框互动伙伴。", "yuzhiqiang1993", "https://github.com/yuzhiqiang1993", "1.1.2", "dist/shiba-on-duty-24370ed5.agtheme", "4d78382c4633ec51dc7819f876414ee3303507dc4e71d38785df61a13cca3827", "themes/yuzhiqiang1993/shiba-on-duty/assets/home-light.svg", "", true, [4]string{"#241F1C", "#2B2521", "#CF925C", "#D6C9B8"}, [4]string{"#EDE4D5", "#F2EADC", "#A35A32", "#4C3D31"}},
	}
	out := make([]agThemeCommunityItemDTO, 0, len(rows))
	for _, r := range rows {
		tags := []string{"dual", "light", "dark", "animated"}
		if r.hasPet {
			tags = append(tags, "composerPet")
		}
		coverURL := ""
		if r.coverPath != "" {
			coverURL = cdnBase + r.coverPath
		}
		out = append(out, agThemeCommunityItemDTO{
			ID:             r.id,
			PluginID:       r.id,
			Source:         "antigravity-themes",
			Name:           r.id,
			DisplayName:    r.dispZH,
			Description:    r.descZH,
			Version:        r.ver,
			AuthorName:     r.author,
			AuthorURL:      r.authorURL,
			Homepage:       repoURL,
			License:        "MIT",
			DownloadURL:    cdnBase + r.archivePath,
			FallbackURL:    rawBase + r.archivePath,
			SHA256:         r.sha256,
			CoverURL:       coverURL,
			CoverRendering: r.coverRender,
			HasComposerPet: r.hasPet,
			HasChatColumn:  true,
			HasWallpaper:   true,
			Tags:           tags,
			Swatches:       []string{r.lightSw[0], r.lightSw[2], r.darkSw[0], r.darkSw[2]},
			Variants: []agThemeVariantDTO{
				{
					ID: r.id + "-light", Label: r.dispZH + " · 浅色", Mode: "light",
					HasWallpaper: true, HasChatColumn: true,
					Swatches: []string{r.lightSw[0], r.lightSw[1], r.lightSw[2], r.lightSw[3]},
					Preview:  map[string]string{"background": r.lightSw[0], "surface": r.lightSw[1], "primary": r.lightSw[2], "foreground": r.lightSw[3]},
				},
				{
					ID: r.id + "-dark", Label: r.dispZH + " · 深色", Mode: "dark",
					HasWallpaper: true, HasChatColumn: true,
					Swatches: []string{r.darkSw[0], r.darkSw[1], r.darkSw[2], r.darkSw[3]},
					Preview:  map[string]string{"background": r.darkSw[0], "surface": r.darkSw[1], "primary": r.darkSw[2], "foreground": r.darkSw[3]},
				},
			},
		})
	}
	return out
}

func fetchAntigravityThemesCommunityRemote() ([]agThemeCommunityItemDTO, string, bool) {
	agThemeRemoteCacheMu.Lock()
	if len(agThemeRemoteCacheVal) > 0 && time.Since(agThemeRemoteCacheAt) < agThemeCommunityCacheTTL {
		cp := append([]agThemeCommunityItemDTO(nil), agThemeRemoteCacheVal...)
		agThemeRemoteCacheMu.Unlock()
		return cp, "cache", false
	}
	agThemeRemoteCacheMu.Unlock()

	if isRunningUnderGoTest() && agThemeHTTPClientHook == nil && agThemeRegistryURLsFn == nil {
		return offlineAntigravityThemesCommunityItems(), "offline-index", true
	}

	cli := newAGThemeSafeHTTPClient(5 * time.Second)
	for _, regURL := range getAGThemeRegistryURLs() {
		if !isAllowedAGThemeRemoteURL(regURL) {
			continue
		}
		req, err := http.NewRequest(http.MethodGet, regURL, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "OHLAO-Assistant/"+version)
		resp, err := cli.Do(req)
		if err != nil {
			continue
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		resp.Body.Close()
		if rerr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		parsed := parseAntigravityThemesRegistryJSON(raw)
		if len(parsed) > 0 {
			agThemeRemoteCacheMu.Lock()
			agThemeRemoteCacheVal = append([]agThemeCommunityItemDTO(nil), parsed...)
			agThemeRemoteCacheAt = time.Now()
			agThemeRemoteCacheMu.Unlock()
			return parsed, regURL, false
		}
	}
	return offlineAntigravityThemesCommunityItems(), "offline-index", true
}

func parseAntigravityThemesRegistryJSON(raw []byte) []agThemeCommunityItemDTO {
	var reg struct {
		Themes []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			DisplayName   string `json:"display_name"`
			DisplayNameZH string `json:"display_name_zh"`
			Description   string `json:"description"`
			DescriptionZH string `json:"description_zh"`
			Version       string `json:"version"`
			Homepage      string `json:"homepage"`
			Repository    string `json:"repository"`
			Tags          []string `json:"tags"`
			HasWallpaper   bool   `json:"has_wallpaper"`
			HasComposerPet bool   `json:"has_composer_pet"`
			ArchivePath    string `json:"archive_path"`
			SHA256         string `json:"sha256"`
			CoverPath      string `json:"cover_path"`
			CoverLightPath string `json:"cover_light_path"`
			CoverDarkPath  string `json:"cover_dark_path"`
			CoverRendering string `json:"cover_rendering"`
			Author         struct {
				Name string `json:"name"`
				URL  string `json:"url"`
			} `json:"author"`
			Variants []struct {
				ID           string            `json:"id"`
				Label        string            `json:"label"`
				LabelZH      string            `json:"label_zh"`
				Mode         string            `json:"mode"`
				HasWallpaper bool              `json:"has_wallpaper"`
				Preview      map[string]string `json:"preview"`
			} `json:"variants"`
		} `json:"themes"`
	}
	if json.Unmarshal(raw, &reg) != nil || len(reg.Themes) == 0 {
		return nil
	}
	const (
		cdnBase = "https://cdn.jsdelivr.net/gh/yuzhiqiang1993/antigravity-themes@main/"
		rawBase = "https://raw.githubusercontent.com/yuzhiqiang1993/antigravity-themes/main/"
	)
	out := make([]agThemeCommunityItemDTO, 0, len(reg.Themes))
	for _, t := range reg.Themes {
		pid := sanitizeAGPluginID(firstNonEmptyStr(t.ID, t.Name))
		arch := strings.TrimLeft(strings.TrimSpace(t.ArchivePath), "/")
		if pid == "" || arch == "" {
			continue
		}
		disp := firstNonEmptyStr(strings.TrimSpace(t.DisplayNameZH), strings.TrimSpace(t.DisplayName), pid)
		desc := firstNonEmptyStr(strings.TrimSpace(t.DescriptionZH), strings.TrimSpace(t.Description))
		variants := make([]agThemeVariantDTO, 0, len(t.Variants))
		var sw []string
		for _, v := range t.Variants {
			bg := normalizeAGSeedHex(v.Preview["background"])
			surf := firstNonEmptyStr(normalizeAGSeedHex(v.Preview["surface"]), normalizeAGSeedHex(v.Preview["sidebar"]), bg)
			pri := normalizeAGSeedHex(v.Preview["primary"])
			fg := normalizeAGSeedHex(v.Preview["foreground"])
			vSw := []string{bg, surf, pri, fg}
			if len(sw) < 4 {
				if bg != "" {
					sw = append(sw, bg)
				}
				if pri != "" {
					sw = append(sw, pri)
				}
			}
			variants = append(variants, agThemeVariantDTO{
				ID:            firstNonEmptyStr(strings.TrimSpace(v.ID), pid+"-"+v.Mode),
				Label:         firstNonEmptyStr(strings.TrimSpace(v.LabelZH), strings.TrimSpace(v.Label), disp),
				Mode:          firstNonEmptyStr(strings.ToLower(strings.TrimSpace(v.Mode)), "dark"),
				HasWallpaper:  v.HasWallpaper,
				HasChatColumn: v.HasWallpaper,
				Swatches:      vSw,
				Preview: map[string]string{
					"background": bg,
					"surface":    surf,
					"primary":    pri,
					"foreground": fg,
				},
			})
		}
		toCoverURL := func(rel string) string {
			clean := strings.TrimLeft(strings.TrimSpace(rel), "/")
			if clean == "" || strings.Contains(clean, "..") || strings.Contains(clean, "://") {
				return ""
			}
			return cdnBase + clean
		}
		coverURL := firstNonEmptyStr(toCoverURL(t.CoverPath), toCoverURL(t.CoverDarkPath), toCoverURL(t.CoverLightPath))
		coverRender := ""
		if strings.EqualFold(strings.TrimSpace(t.CoverRendering), "pixelated") {
			coverRender = "pixelated"
		}
		out = append(out, agThemeCommunityItemDTO{
			ID:             pid,
			PluginID:       pid,
			Source:         "antigravity-themes",
			Name:           firstNonEmptyStr(t.Name, pid),
			DisplayName:    disp,
			Description:    desc,
			Version:        firstNonEmptyStr(strings.TrimSpace(t.Version), "1.0.0"),
			AuthorName:     firstNonEmptyStr(strings.TrimSpace(t.Author.Name), "yuzhiqiang1993"),
			AuthorURL:      firstNonEmptyStr(strings.TrimSpace(t.Author.URL), "https://github.com/yuzhiqiang1993"),
			Homepage:       firstNonEmptyStr(strings.TrimSpace(t.Homepage), strings.TrimSpace(t.Repository), "https://github.com/yuzhiqiang1993/antigravity-themes"),
			License:        "MIT",
			DownloadURL:    cdnBase + arch,
			FallbackURL:    rawBase + arch,
			SHA256:         strings.ToLower(strings.TrimSpace(t.SHA256)),
			CoverURL:       coverURL,
			CoverLightURL:  toCoverURL(t.CoverLightPath),
			CoverDarkURL:   toCoverURL(t.CoverDarkPath),
			CoverRendering: coverRender,
			HasComposerPet: t.HasComposerPet,
			HasChatColumn:  t.HasWallpaper,
			HasWallpaper:   t.HasWallpaper,
			Tags:           append([]string(nil), t.Tags...),
			Swatches:       sw,
			Variants:       variants,
		})
	}
	return out
}

// ---------- 6. 安全解压与清洗导入引擎 (.agtheme / GitHub ZIP 自动剥壳) ----------

type agThemeImportResult struct {
	PluginID    string                     `json:"pluginId"`
	Plugin      agThemeInstalledPluginDTO  `json:"plugin"`
	FilesCount  int                        `json:"filesCount"`
	SyncResult  map[string]any             `json:"syncResult,omitempty"`
}

var (
	agThemeGitHubSegRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	agThemeGitHubBranchRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)
)

// isIgnorableRepoMetaFile 判定 GitHub 仓库 ZIP 内常见的无害仓库元文件/目录（不落盘，静默跳过，绝不放行任何脚本或可执行文件）。
func isIgnorableRepoMetaFile(rel string) bool {
	clean := path.Clean(strings.ReplaceAll(rel, `\`, "/"))
	low := strings.ToLower(clean)
	if strings.HasPrefix(low, ".github/") || low == ".github" {
		return true
	}
	base := strings.ToLower(path.Base(clean))
	switch base {
	case ".gitignore", ".gitattributes", ".editorconfig", ".ds_store", "thumbs.db":
		return true
	}
	return false
}

// resolveGitHubThemeRepoArchiveURLs 将任意 GitHub 主题仓链接（如 https://github.com/owner/repo[.git][/tree/branch]）
// 安全解析为 codeload.github.com ZIP 下载地址列表与默认插件 ID；非裸仓链接时返回 ok=false。
func resolveGitHubThemeRepoArchiveURLs(raw string) (urls []string, repoName string, ok bool, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, "", false, nil
	}
	u, perr := neturl.Parse(trimmed)
	if perr != nil || u.Host == "" || u.User != nil {
		return nil, "", false, fmt.Errorf("无效的 GitHub 仓库链接")
	}
	host := strings.ToLower(u.Hostname())
	if host != "github.com" && host != "www.github.com" {
		return nil, "", false, nil
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, "", false, fmt.Errorf("仅支持 https://github.com 主题仓库链接")
	}
	p := strings.Trim(u.Path, "/")
	if p == "" {
		return nil, "", false, fmt.Errorf("缺少 GitHub 仓库路径（格式：https://github.com/owner/repo）")
	}
	segs := strings.Split(p, "/")
	if len(segs) < 2 {
		return nil, "", false, fmt.Errorf("GitHub 仓库链接需包含 owner/repo")
	}
	// 若已是 archive/raw/releases 下载直链，交由常规直链下载逻辑处理
	if len(segs) >= 3 {
		third := strings.ToLower(segs[2])
		if third == "archive" || third == "releases" || third == "raw" {
			return nil, "", false, nil
		}
	}
	owner := segs[0]
	repo := strings.TrimSuffix(segs[1], ".git")
	if !agThemeGitHubSegRe.MatchString(owner) || !agThemeGitHubSegRe.MatchString(repo) || owner == ".." || repo == ".." {
		return nil, "", false, fmt.Errorf("GitHub 仓库 owner/repo 名称不合法")
	}
	branch := ""
	if len(segs) >= 4 && strings.EqualFold(segs[2], "tree") {
		branch = strings.Join(segs[3:], "/")
		if !agThemeGitHubBranchRe.MatchString(branch) || strings.Contains(branch, "..") {
			return nil, "", false, fmt.Errorf("GitHub 分支名不合法")
		}
	} else if len(segs) > 2 {
		return nil, "", false, fmt.Errorf("请粘贴仓库主页链接（如 https://github.com/%s/%s）或 /tree/<branch> 链接", owner, repo)
	}

	if branch != "" {
		return []string{
			fmt.Sprintf("https://codeload.github.com/%s/%s/zip/refs/heads/%s", owner, repo, branch),
		}, sanitizeAGPluginID(repo), true, nil
	}
	return []string{
		fmt.Sprintf("https://codeload.github.com/%s/%s/zip/refs/heads/main", owner, repo),
		fmt.Sprintf("https://codeload.github.com/%s/%s/zip/refs/heads/master", owner, repo),
	}, sanitizeAGPluginID(repo), true, nil
}

func isAllowedAGThemeFileName(rel string) bool {
	base := path.Base(rel)
	lowBase := strings.ToLower(base)
	if lowBase == "license" || lowBase == "license.txt" || lowBase == "license.md" {
		return true
	}
	ext := strings.ToLower(path.Ext(base))
	switch ext {
	case ".json", ".jsonc", ".svg", ".png", ".webp", ".jpg", ".jpeg", ".md", ".txt":
		return true
	}
	return false
}

func installAGThemeFromZipBytes(archiveBytes []byte, preferredID string, localizeZH bool) (agThemeImportResult, error) {
	return installAGThemeFromZipBytesWithFallback(archiveBytes, preferredID, "", localizeZH)
}

func installAGThemeFromZipBytesWithFallback(archiveBytes []byte, preferredID, fallbackID string, localizeZH bool) (agThemeImportResult, error) {
	if len(archiveBytes) < 22 || len(archiveBytes) > agThemeMaxArchiveBytes {
		return agThemeImportResult{}, fmt.Errorf("主题包体积超出允许范围（最大 16 MiB）")
	}
	zr, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return agThemeImportResult{}, fmt.Errorf("无法解析 .agtheme / ZIP 归档: %w", err)
	}
	if len(zr.File) == 0 || len(zr.File) > agThemeMaxEntries {
		return agThemeImportResult{}, fmt.Errorf("归档条目数异常 (%d)", len(zr.File))
	}

	// 检测是否包含顶层包装目录（如 GitHub ZIP: gemini-chan-theme-main/plugin.json），若全部文件共享唯一顶层目录且该目录下存在 plugin.json 或 themes/ 则自动剥壳
	type normalizedEntry struct {
		zf  *zip.File
		rel string
	}
	rawPaths := make([]string, 0, len(zr.File))
	validFiles := make([]*zip.File, 0, len(zr.File))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return agThemeImportResult{}, fmt.Errorf("安全拦截：主题包不得包含符号链接 (%s)", f.Name)
		}
		clean := path.Clean(strings.ReplaceAll(f.Name, `\`, "/"))
		clean = strings.TrimPrefix(clean, "./")
		if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
			return agThemeImportResult{}, fmt.Errorf("安全拦截：检测到越界路径 (%s)", f.Name)
		}
		// 跳过 macOS 归档垃圾目录
		if strings.HasPrefix(clean, "__MACOSX/") || path.Base(clean) == ".DS_Store" {
			continue
		}
		rawPaths = append(rawPaths, clean)
		validFiles = append(validFiles, f)
	}
	if len(validFiles) == 0 {
		return agThemeImportResult{}, fmt.Errorf("主题包为空")
	}

	stripPrefix := ""
	firstSeg := ""
	allShareTopDir := true
	for _, p := range rawPaths {
		idx := strings.IndexByte(p, '/')
		if idx <= 0 {
			allShareTopDir = false
			break
		}
		seg := p[:idx]
		if firstSeg == "" {
			firstSeg = seg
		} else if firstSeg != seg {
			allShareTopDir = false
			break
		}
	}
	if allShareTopDir && firstSeg != "" && firstSeg != "themes" && firstSeg != "assets" {
		stripPrefix = firstSeg + "/"
	}

	entries := make([]normalizedEntry, 0, len(validFiles))
	var totalBytes int64
	fileContents := map[string][]byte{}
	themeJSONCount := 0

	for i, f := range validFiles {
		rel := rawPaths[i]
		if stripPrefix != "" {
			rel = strings.TrimPrefix(rel, stripPrefix)
		}
		rel = path.Clean(rel)
		if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "../") {
			return agThemeImportResult{}, fmt.Errorf("安全拦截：规范化后路径非法 (%s)", f.Name)
		}
		// 静默跳过 GitHub 仓库常见无害元文件/目录（不落盘），绝不放行可执行或脚本文件
		if isIgnorableRepoMetaFile(rel) {
			continue
		}
		if !isAllowedAGThemeFileName(rel) {
			return agThemeImportResult{}, fmt.Errorf("安全拦截：主题包包含非白名单文件类型 (%s)", rel)
		}
		if f.UncompressedSize64 > agThemeMaxExtractedBytes {
			return agThemeImportResult{}, fmt.Errorf("安全拦截：单文件解压体积超限 (%s)", rel)
		}
		rc, oerr := f.Open()
		if oerr != nil {
			return agThemeImportResult{}, oerr
		}
		limit := int64(agThemeMaxExtractedBytes) - totalBytes + 1
		if limit <= 0 {
			rc.Close()
			return agThemeImportResult{}, fmt.Errorf("安全拦截：主题包解压总大小超过 16 MiB 上限")
		}
		data, rerr := io.ReadAll(io.LimitReader(rc, limit))
		rc.Close()
		if rerr != nil {
			return agThemeImportResult{}, rerr
		}
		totalBytes += int64(len(data))
		if totalBytes > agThemeMaxExtractedBytes {
			return agThemeImportResult{}, fmt.Errorf("安全拦截：主题包解压总大小超过 16 MiB 上限")
		}

		ext := strings.ToLower(path.Ext(rel))
		switch ext {
		case ".svg":
			if err := validateAGThemeSVGBytes(data, rel); err != nil {
				return agThemeImportResult{}, err
			}
		case ".png", ".jpg", ".jpeg", ".webp":
			if err := validateAGThemeRasterBytes(data, ext, rel); err != nil {
				return agThemeImportResult{}, err
			}
		case ".json", ".jsonc":
			if len(data) > agThemeMaxJSONBytes {
				return agThemeImportResult{}, fmt.Errorf("JSON 文件体积超限: %s", rel)
			}
			cleanJSON := stripJSONCCommentsAndTrailingCommas(string(data))
			var checkAny any
			if err := json.Unmarshal([]byte(cleanJSON), &checkAny); err != nil {
				return agThemeImportResult{}, fmt.Errorf("JSON 语法无效 (%s): %w", rel, err)
			}
			if strings.HasPrefix(rel, "themes/") && !strings.Contains(strings.TrimPrefix(rel, "themes/"), "/") {
				themeJSONCount++
			}
		}

		entries = append(entries, normalizedEntry{zf: f, rel: rel})
		fileContents[rel] = data
	}

	if themeJSONCount == 0 {
		return agThemeImportResult{}, fmt.Errorf("主题包缺少 themes/*.json 变体定义文件")
	}

	// 解析 plugin.json 获取 ID 与本地化元数据（显式 pluginId > plugin.json name > 文件名/顶层目录兜底）
	var mf agThemeManifestJSON
	if mfRaw, ok := fileContents["plugin.json"]; ok {
		_ = json.Unmarshal([]byte(stripJSONCCommentsAndTrailingCommas(string(mfRaw))), &mf)
	}
	pluginID := sanitizeAGPluginID(preferredID)
	if pluginID == "" {
		pluginID = sanitizeAGPluginID(mf.Name)
	}
	if pluginID == "" {
		pluginID = sanitizeAGPluginID(fallbackID)
	}
	if pluginID == "" && stripPrefix != "" {
		pluginID = sanitizeAGPluginID(strings.TrimSuffix(stripPrefix, "/"))
	}
	if pluginID == "" {
		pluginID = "imported-agtheme-" + fmt.Sprintf("%d", time.Now().Unix()%100000)
	}
	if pluginID == "agy-fast" || pluginID == "cloudflare" || pluginID == "gdrive" || pluginID == "chrome-devtools-plugin" {
		return agThemeImportResult{}, fmt.Errorf("拒绝覆盖受保护的功能插件目录: %s", pluginID)
	}

	// 若带有 i18n.zh-CN，按要求在主题 JSON 中将展示标签本地化为中文且绝不撞内置保留名
	zhLabels := map[string]string{}
	zhDisplay := ""
	if localizeZH {
		if zh, ok := mf.I18n["zh-CN"]; ok {
			zhDisplay = strings.TrimSpace(zh.DisplayName)
			for k, v := range zh.Labels {
				zhLabels[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
			}
		}
	}
	for rel, data := range fileContents {
		if !strings.HasPrefix(rel, "themes/") {
			continue
		}
		ext := strings.ToLower(path.Ext(rel))
		if ext != ".json" && ext != ".jsonc" {
			continue
		}
		var doc map[string]any
		if json.Unmarshal([]byte(stripJSONCCommentsAndTrailingCommas(string(data))), &doc) != nil {
			continue
		}
		mode, _ := doc["mode"].(string)
		origLabel, _ := doc["label"].(string)
		nextLabel := origLabel
		if localizeZH {
			if zhLbl := firstNonEmptyStr(zhLabels[strings.ToLower(strings.TrimSpace(mode))], zhLabels["*"], zhDisplay); zhLbl != "" {
				nextLabel = zhLbl
			}
		}
		safeLabel := ensureNonReservedAGThemeLabel(nextLabel, mode)
		if safeLabel != origLabel && safeLabel != "" {
			doc["label"] = safeLabel
			if updated, merr := marshalJSONPrettyNoEscape(doc); merr == nil {
				fileContents[rel] = updated
			}
		}
	}

	// 原子目录落地到 ~/.gemini/config/plugins/<pluginId>/
	pluginsRoot := agPluginsRootDir()
	if err := os.MkdirAll(pluginsRoot, 0o755); err != nil {
		return agThemeImportResult{}, err
	}
	targetDir := filepath.Join(pluginsRoot, pluginID)
	stageDir := filepath.Join(pluginsRoot, fmt.Sprintf(".%s.stage-%d", pluginID, time.Now().UnixNano()))
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return agThemeImportResult{}, err
	}
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = os.RemoveAll(stageDir)
		}
	}()

	for _, ent := range entries {
		dst := filepath.Join(stageDir, filepath.FromSlash(ent.rel))
		absStage, _ := filepath.Abs(stageDir)
		absDst, _ := filepath.Abs(dst)
		if !strings.HasPrefix(absDst, absStage+string(os.PathSeparator)) {
			return agThemeImportResult{}, fmt.Errorf("安全拦截：写入目标越界 (%s)", ent.rel)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return agThemeImportResult{}, err
		}
		if err := os.WriteFile(dst, fileContents[ent.rel], 0o644); err != nil {
			return agThemeImportResult{}, err
		}
	}

	// 若未提供 plugin.json，补写最小合法 plugin.json
	if _, hasMF := fileContents["plugin.json"]; !hasMF {
		minMF, _ := marshalJSONPrettyNoEscape(map[string]any{
			"name":        pluginID,
			"displayName": pluginID,
			"version":     "1.0.0",
			"description": "Imported Antigravity theme plugin",
		})
		_ = os.WriteFile(filepath.Join(stageDir, "plugin.json"), minMF, 0o644)
	}

	backupOld := ""
	if exists(targetDir) {
		backupOld = filepath.Join(pluginsRoot, fmt.Sprintf(".%s.old-%d", pluginID, time.Now().UnixNano()))
		if err := os.Rename(targetDir, backupOld); err != nil {
			return agThemeImportResult{}, fmt.Errorf("替换既有插件目录失败: %w", err)
		}
	}
	if err := os.Rename(stageDir, targetDir); err != nil {
		if backupOld != "" {
			_ = os.Rename(backupOld, targetDir)
		}
		return agThemeImportResult{}, fmt.Errorf("落盘主题插件目录失败: %w", err)
	}
	cleanupStage = false
	if backupOld != "" {
		_ = os.RemoveAll(backupOld)
	}

	var installedPlugin agThemeInstalledPluginDTO
	for _, p := range scanInstalledAGThemePlugins() {
		if p.PluginID == pluginID {
			installedPlugin = p
			break
		}
	}
	return agThemeImportResult{
		PluginID:   pluginID,
		Plugin:     installedPlugin,
		FilesCount: len(entries),
	}, nil
}

// ---------- 7. 跨 14 端色板同步：将任意已装 Antigravity 主题变体转换为 craftSkinPack 下发 ----------

func loadAGThemeVariantAsCraftPack(pluginID, variantID string) (craftSkinPack, error) {
	pid := sanitizeAGPluginID(pluginID)
	if pid == "" {
		return craftSkinPack{}, fmt.Errorf("无效的主题插件 ID")
	}
	themesDir := filepath.Join(agPluginsRootDir(), pid, "themes")
	files, err := os.ReadDir(themesDir)
	if err != nil {
		return craftSkinPack{}, fmt.Errorf("主题插件未安装或缺少 themes 目录: %s", pid)
	}

	var matched *agThemeParsedJSON
	var firstValid *agThemeParsedJSON
	wantVID := strings.ToLower(strings.TrimSpace(variantID))

	for _, f := range files {
		if f.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(f.Name()))
		if ext != ".json" && ext != ".jsonc" {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(themesDir, f.Name()))
		if rerr != nil || len(raw) == 0 || len(raw) > agThemeMaxJSONBytes {
			continue
		}
		var td agThemeParsedJSON
		if json.Unmarshal([]byte(stripJSONCCommentsAndTrailingCommas(string(raw))), &td) != nil {
			continue
		}
		if len(td.Seeds) == 0 {
			continue
		}
		if td.ID == "" {
			td.ID = strings.TrimSuffix(f.Name(), filepath.Ext(f.Name()))
		}
		cp := td
		if firstValid == nil {
			firstValid = &cp
		}
		if wantVID != "" && (strings.EqualFold(td.ID, wantVID) || strings.EqualFold(strings.TrimSuffix(f.Name(), filepath.Ext(f.Name())), wantVID)) {
			matched = &cp
			break
		}
	}
	if matched == nil {
		matched = firstValid
	}
	if matched == nil {
		return craftSkinPack{}, fmt.Errorf("主题插件 %s 中未找到有效变体色板", pid)
	}

	bg := firstNonEmptyStr(normalizeAGSeedHex(matched.Seeds["background"]), "#1B1C20")
	mode := strings.ToLower(strings.TrimSpace(matched.Mode))
	if mode != "light" && mode != "dark" {
		mode = inferModeFromHex(bg)
	}

	// 基于同深浅模式的内置色板为基底，全量覆盖来自插件 seeds 与 syntax 的色彩
	baseID := "carbon-element"
	if mode == "light" {
		baseID = "muse"
	}
	basePack, _ := findCraftSkinPack(baseID)
	p := basePack
	p.ID = sanitizeAGPluginID(matched.ID)
	if p.ID == "" {
		p.ID = pid
	}
	p.Category = "community"
	p.Name = firstNonEmptyStr(strings.TrimSpace(matched.Label), p.ID)
	p.Subtitle = "社区插件 · " + pid
	p.Mode = mode
	p.Background = bg
	if v := normalizeAGSeedHex(matched.Seeds["foreground"]); v != "" {
		p.Foreground = v
	}
	if v := firstNonEmptyStr(normalizeAGSeedHex(matched.Seeds["sidebar"]), normalizeAGSeedHex(matched.Seeds["sidebarStrong"])); v != "" {
		p.Surface = v
	}
	if v := firstNonEmptyStr(normalizeAGSeedHex(matched.Seeds["card"]), normalizeAGSeedHex(matched.Seeds["cardStrong"])); v != "" {
		p.Card = v
	}
	if v := normalizeAGSeedHex(matched.Seeds["primary"]); v != "" {
		p.Accent = v
	}
	if v := normalizeAGSeedHex(matched.Seeds["primaryForeground"]); v != "" {
		p.AccentForeground = v
	}
	if v := firstNonEmptyStr(normalizeAGSeedHex(matched.Seeds["link"]), normalizeAGSeedHex(matched.Seeds["homeGlow"])); v != "" {
		p.Secondary = v
	}
	if v := firstNonEmptyStr(normalizeAGSeedHex(matched.Seeds["border"]), normalizeAGSeedHex(matched.Seeds["cardBorder"])); v != "" {
		p.Border = v
	}
	if v := normalizeAGSeedHex(matched.Seeds["success"]); v != "" {
		p.Success = v
	}
	if v := normalizeAGSeedHex(matched.Seeds["warning"]); v != "" {
		p.Warning = v
	}
	if v := normalizeAGSeedHex(matched.Seeds["error"]); v != "" {
		p.Error = v
	}
	p.Swatches = []string{p.Background, p.Surface, p.Accent, p.Secondary}

	if matched.Syntax != nil {
		setSyn := func(dst *string, keys ...string) {
			for _, k := range keys {
				if c := normalizeAGSeedHex(matched.Syntax[k]); c != "" {
					*dst = c
					return
				}
			}
		}
		setSyn(&p.Syntax.Comment, "comment")
		setSyn(&p.Syntax.Keyword, "keyword")
		setSyn(&p.Syntax.String, "string", "attrValue")
		setSyn(&p.Syntax.Number, "number", "regex")
		setSyn(&p.Syntax.Function, "function", "builtin")
		setSyn(&p.Syntax.Type, "className", "type")
		setSyn(&p.Syntax.Variable, "variable")
		setSyn(&p.Syntax.Constant, "constant")
		setSyn(&p.Syntax.Operator, "operator")
		setSyn(&p.Syntax.Punctuation, "punctuation")
		setSyn(&p.Syntax.Tag, "tag")
		setSyn(&p.Syntax.Property, "property", "attrName")
		setSyn(&p.Syntax.DiffAdded, "inserted")
		setSyn(&p.Syntax.DiffRemoved, "deleted")
		if p.Syntax.Comment != "" {
			p.Muted = p.Syntax.Comment
		}
	}

	// 同步派生 16 色 ANSI 终端色板
	p.ANSI = makeSkinANSI([16]string{
		p.Surface, p.Error, p.Success, p.Warning,
		p.Accent, p.Syntax.Keyword, p.Secondary, p.Foreground,
		p.Muted, p.Error, p.Success, p.Warning,
		p.Accent, p.Syntax.Type, p.Secondary, p.Foreground,
	})
	return p, nil
}

func syncCraftPackPaletteToTargetsLocked(pack craftSkinPack, rawTargets []string) (map[string]any, int) {
	var selected []string
	seen := map[string]bool{}
	for _, rt := range rawTargets {
		norm := normalizeSkinTargetID(rt)
		if norm == "" || norm == "all" {
			continue
		}
		if norm == "prompt" {
			for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
				if !seen[pe] {
					seen[pe] = true
					selected = append(selected, pe)
				}
			}
			continue
		}
		if !seen[norm] {
			seen[norm] = true
			selected = append(selected, norm)
		}
	}
	if len(selected) == 0 {
		return map[string]any{
			"ok":      false,
			"error":   "请至少勾选 1 个要同步色板的目标客户端",
			"applied": []string{},
			"skipped": []string{},
			"errors":  []string{"请至少勾选 1 个要同步色板的目标客户端"},
		}, http.StatusBadRequest
	}

	diy := loadSkinDIYConfig()
	diy.Palette = &skinDIYPaletteOverride{
		Background: pack.Background,
		Surface:    pack.Surface,
		Card:       pack.Card,
		Foreground: pack.Foreground,
		Accent:     pack.Accent,
		Border:     pack.Border,
	}
	diy.AccentOverride = pack.Accent
	savedDIY, _ := saveSkinDIYConfig(diy)

	mf := loadSkinBackupManifest()
	st := loadSkinPersistedState()
	themeOnly := parseSkinScopes([]string{"theme"})

	applied := make([]string, 0, len(selected))
	skipped := make([]string, 0)
	errs := make([]string, 0)
	for _, tid := range selected {
		didApply, skipWhy, err := applySkinToSingleTargetWithScopes(pack, savedDIY, tid, false, themeOnly, &mf)
		if err != nil {
			errs = append(errs, tid+": "+err.Error())
			continue
		}
		if didApply {
			applied = append(applied, tid)
			st.AppliedTargets[tid] = pack.ID
		} else if skipWhy != "" {
			skipped = append(skipped, fmt.Sprintf("%s (%s)", tid, skipWhy))
		}
	}
	_ = saveSkinBackupManifest(mf)
	if len(applied) > 0 {
		if st.AppliedScopes == nil {
			st.AppliedScopes = map[string]bool{}
		}
		st.AppliedScopes["theme"] = true
		_ = saveSkinPersistedState(st)
		emit(fmt.Sprintf("已将社区主题 [%s] 色板同步至 %d 个客户端: %s", pack.Name, len(applied), strings.Join(applied, ", ")), "ok")
	}
	return map[string]any{
		"ok":      len(errs) == 0,
		"packId":  pack.ID,
		"name":    pack.Name,
		"mode":    pack.Mode,
		"applied": applied,
		"skipped": skipped,
		"errors":  errs,
		"state":   buildSkinsStateMap(),
	}, http.StatusOK
}

// ---------- 8. 导出标准双模式 .agtheme（light.json + dark.json + chat-column SVG + ohlao-pet.png + plugin.json） ----------

func buildExportAGThemeArchiveBytes(packID string) ([]byte, string, error) {
	skinMu.Lock()
	diy := loadSkinDIYConfig()
	st := loadSkinPersistedState()
	skinMu.Unlock()

	targetID := strings.TrimSpace(packID)
	if targetID == "" {
		targetID = firstNonEmptyStr(st.ActivePack, diy.PackID, "muse")
	}
	primaryPack, ok := findCraftSkinPack(targetID)
	if !ok {
		primaryPack, _ = findCraftSkinPack("muse")
	}
	primaryPack = effectivePackWithDIY(primaryPack, diy)

	// 配对生成标准日夜双模式（light + dark），符合 antigravity-themes 社区双模式规范
	var lightPack, darkPack craftSkinPack
	if primaryPack.Mode == "light" {
		lightPack = primaryPack
		darkPack, _ = findCraftSkinPack("carbon-element")
	} else {
		darkPack = primaryPack
		lightPack, _ = findCraftSkinPack("muse")
	}

	slug := sanitizeAGPluginID("ohlao-" + primaryPack.ID)
	if slug == "" {
		slug = "ohlao-muse"
	}

	_, defCode, defLabel := defaultTemplateMetaForPack(primaryPack.ID)
	colStyle := sanitizeSkinEnum(diy.ChatColumnStyle, skinAllowedChatColumnStyles, "none")
	bCode := firstNonEmptyStr(sanitizeSkinBadgeText(diy.BadgeCode, 16), defCode)
	bLabel := firstNonEmptyStr(sanitizeSkinBadgeText(diy.BadgeLabel, 24), defLabel)

	lightSVG := buildOhlaoChatColumnSVGWithTemplate(lightPack, colStyle, bCode, bLabel)
	darkSVG := buildOhlaoChatColumnSVGWithTemplate(darkPack, colStyle, bCode, bLabel)
	lightChatSVG := buildOhlaoChatBackdropSVG(lightPack, colStyle)
	darkChatSVG := buildOhlaoChatBackdropSVG(darkPack, colStyle)
	var petPNG []byte
	if !diy.ComposerPetDisabled {
		petPNG = renderOhlaoComposerPetSpritePNG(primaryPack)
	}

	lightWallpapers := map[string]any{}
	darkWallpapers := map[string]any{}
	if colStyle != "none" {
		lightWallpapers["chatColumn"] = map[string]any{
			"src":       "assets/chat-column-light.svg",
			"rendering": "auto",
			"opacity":   0.92,
		}
		darkWallpapers["chatColumn"] = map[string]any{
			"src":       "assets/chat-column-dark.svg",
			"rendering": "auto",
			"opacity":   0.92,
		}
	}
	if diy.HomeChatSplit {
		lightWallpapers["chat"] = map[string]any{
			"src":       "assets/chat-light.svg",
			"rendering": "auto",
			"opacity":   0.92,
		}
		darkWallpapers["chat"] = map[string]any{
			"src":       "assets/chat-dark.svg",
			"rendering": "auto",
			"opacity":   0.92,
		}
	}

	var chatCustomBytes []byte
	var chatCustomExt string
	if rawChat := strings.TrimSpace(diy.ChatWallpaperURL); rawChat != "" {
		if chatPath, _, cerr := validateSafeLocalMediaFile(rawChat, false); cerr == nil && chatPath != "" && exists(chatPath) {
			ext := strings.ToLower(filepath.Ext(chatPath))
			if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" {
				if raw, rerr := os.ReadFile(chatPath); rerr == nil && len(raw) > 0 && len(raw) <= agThemeMaxRasterBytes {
					chatCustomBytes = raw
					chatCustomExt = ext
					chatEntry := map[string]any{
						"src":       "assets/chat-custom" + ext,
						"rendering": "auto",
						"opacity":   0.32,
					}
					lightWallpapers["chat"] = chatEntry
					darkWallpapers["chat"] = chatEntry
				}
			}
		}
	}

	var homeWPBytes []byte
	var homeWPExt string
	if localWP, _ := resolveEffectiveWallpaperSource(diy); localWP != "" && exists(localWP) {
		ext := strings.ToLower(filepath.Ext(localWP))
		if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" {
			if raw, rerr := os.ReadFile(localWP); rerr == nil && len(raw) > 0 && len(raw) <= agThemeMaxRasterBytes {
				homeWPBytes = raw
				homeWPExt = ext
				homeEntry := map[string]any{
					"src":       "assets/home" + ext,
					"rendering": "auto",
					"opacity":   0.92,
				}
				lightWallpapers["home"] = homeEntry
				darkWallpapers["home"] = homeEntry
				if !diy.HomeChatSplit && len(chatCustomBytes) == 0 {
					chatLow := map[string]any{
						"src":       "assets/home" + ext,
						"rendering": "auto",
						"opacity":   0.12,
					}
					lightWallpapers["chat"] = chatLow
					darkWallpapers["chat"] = chatLow
				}
			}
		}
	}

	lightTheme := map[string]any{
		"id":         slug + "-light",
		"label":      ensureNonReservedAGThemeLabel("OHLAO · "+lightPack.Name, "light"),
		"mode":       "light",
		"seeds":      buildAntigravityThemeSeeds(lightPack),
		"syntax":     buildAntigravityPrismSyntax(lightPack),
		"wallpapers": lightWallpapers,
	}
	darkTheme := map[string]any{
		"id":         slug + "-dark",
		"label":      ensureNonReservedAGThemeLabel("OHLAO · "+darkPack.Name, "dark"),
		"mode":       "dark",
		"seeds":      buildAntigravityThemeSeeds(darkPack),
		"syntax":     buildAntigravityPrismSyntax(darkPack),
		"wallpapers": darkWallpapers,
	}

	displayName := "OHLAO · " + primaryPack.Name
	if strings.TrimSpace(diy.TemplateName) != "" {
		displayName = strings.TrimSpace(diy.TemplateName)
	}
	manifest := map[string]any{
		"name":        slug,
		"displayName": displayName,
		"version":     version,
		"description": firstNonEmptyStr(primaryPack.Desc, "Exported from OHLAO Assistant Craft Studio"),
		"author": map[string]string{
			"name": "OHLAO Craft",
			"url":  "https://craft.ohlaoai.com",
		},
		"tags": []string{"dual", "light", "dark", "ohlao", "animated", colStyle},
		"i18n": map[string]any{
			"zh-CN": map[string]any{
				"displayName": displayName,
				"description": firstNonEmptyStr(primaryPack.Desc, "由 OHLAO 助手外观工坊导出的日夜双模式主题包。"),
				"labels": map[string]string{
					"light": ensureNonReservedAGThemeLabel("OHLAO · "+lightPack.Name, "light"),
					"dark":  ensureNonReservedAGThemeLabel("OHLAO · "+darkPack.Name, "dark"),
				},
			},
			"en": map[string]any{
				"displayName": "OHLAO " + primaryPack.ID,
				"description": "Dual light/dark Antigravity theme exported by OHLAO Assistant.",
				"labels": map[string]string{
					"light": "OHLAO " + lightPack.ID,
					"dark":  "OHLAO " + darkPack.ID,
				},
			},
		},
		"ohlaoTemplate": buildOhlaoTemplateMetaMap(diy, "dual"),
	}
	if !diy.ComposerPetDisabled {
		manifest["composerPet"] = buildOhlaoComposerPetManifestConfig(primaryPack)
	}

	mfBytes, err := marshalJSONPrettyNoEscape(manifest)
	if err != nil {
		return nil, "", err
	}
	lightBytes, err := marshalJSONPrettyNoEscape(lightTheme)
	if err != nil {
		return nil, "", err
	}
	darkBytes, err := marshalJSONPrettyNoEscape(darkTheme)
	if err != nil {
		return nil, "", err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeZipFile := func(name string, content []byte) error {
		hdr := &zip.FileHeader{
			Name:   name,
			Method: zip.Deflate,
		}
		hdr.SetModTime(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}
	if err := writeZipFile("plugin.json", mfBytes); err != nil {
		return nil, "", err
	}
	if err := writeZipFile("themes/light.json", lightBytes); err != nil {
		return nil, "", err
	}
	if err := writeZipFile("themes/dark.json", darkBytes); err != nil {
		return nil, "", err
	}
	if colStyle != "none" {
		if err := writeZipFile("assets/chat-column-light.svg", []byte(lightSVG)); err != nil {
			return nil, "", err
		}
		if err := writeZipFile("assets/chat-column-dark.svg", []byte(darkSVG)); err != nil {
			return nil, "", err
		}
	}
	if diy.HomeChatSplit && len(chatCustomBytes) == 0 {
		if err := writeZipFile("assets/chat-light.svg", []byte(lightChatSVG)); err != nil {
			return nil, "", err
		}
		if err := writeZipFile("assets/chat-dark.svg", []byte(darkChatSVG)); err != nil {
			return nil, "", err
		}
	}
	if len(chatCustomBytes) > 0 {
		if err := writeZipFile("assets/chat-custom"+chatCustomExt, chatCustomBytes); err != nil {
			return nil, "", err
		}
	}
	if len(homeWPBytes) > 0 {
		if err := writeZipFile("assets/home"+homeWPExt, homeWPBytes); err != nil {
			return nil, "", err
		}
	}
	if len(petPNG) > 0 {
		if err := writeZipFile("assets/ohlao-pet.png", petPNG); err != nil {
			return nil, "", err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), slug + ".agtheme", nil
}

// ---------- 9. HTTP API 路由处理器 (/api/skins/agtheme/*) ----------

// GET /api/skins/agtheme/catalog
func apiSkinsAGThemeCatalog(w http.ResponseWriter, r *http.Request) {
	installed := scanInstalledAGThemePlugins()
	instSet := map[string]bool{}
	for _, p := range installed {
		instSet[p.PluginID] = true
	}

	remoteItems, source, offline := fetchAntigravityThemesCommunityRemote()
	community := make([]agThemeCommunityItemDTO, 0, 2+len(remoteItems))
	gc := geminiChanCommunityItem()
	gc.Installed = instSet[gc.PluginID]
	community = append(community, gc)
	dh := dunhuangCommunityItem()
	dh.Installed = instSet[dh.PluginID]
	community = append(community, dh)
	for _, it := range remoteItems {
		cp := it
		cp.Installed = instSet[cp.PluginID]
		if isAllowedAGRemoteCoverURL(cp.CoverURL) {
			cp.CoverURL = "/api/skins/agtheme/remote-cover?url=" + neturl.QueryEscape(cp.CoverURL)
		}
		community = append(community, cp)
	}

	st := loadSkinPersistedState()
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":              true,
		"pluginsDir":      agPluginsRootDir(),
		"activePluginId":  st.ActiveAgThemePlugin,
		"activeVariantId": st.ActiveAgThemeVariant,
		"installed":       installed,
		"community":       community,
		"source":          source,
		"offlineFallback": offline,
	})
}

func shortHexPrefix(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if maxLen <= 0 || len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func filterNonAGSyncTargets(pluginID string, raw []string) []string {
	if pluginID == "ohlao-craft-themes" || pluginID == "craft-studio-themes" {
		return raw
	}
	out := make([]string, 0, len(raw))
	for _, t := range raw {
		if normalizeSkinTargetID(t) == "antigravity" {
			continue
		}
		out = append(out, t)
	}
	return out
}

// POST /api/skins/agtheme/import
func apiSkinsAGThemeImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PickDialog    bool     `json:"pickDialog"`
		ArchiveBase64 string   `json:"archiveBase64"`
		FileName      string   `json:"fileName"`
		PluginID      string   `json:"pluginId"`
		SyncTargets   []string `json:"syncTargets"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, agThemeMaxArchiveBytes*2)).Decode(&body)
	}

	var archiveBytes []byte
	explicitID := strings.TrimSpace(body.PluginID)
	var fallbackFileID string

	if body.PickDialog {
		picker := getSkinPickFileFn()
		chosen, err := picker("agtheme")
		if err != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		chosen = strings.TrimSpace(chosen)
		if chosen == "" {
			w.Header().Set("content-type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "cancelled": true})
			return
		}
		cleanPath, verr := validateSafeLocalAGThemeArchive(chosen)
		if verr != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": verr.Error()})
			return
		}
		raw, rerr := os.ReadFile(cleanPath)
		if rerr != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "读取主题包失败: " + rerr.Error()})
			return
		}
		archiveBytes = raw
		fallbackFileID = strings.TrimSuffix(filepath.Base(cleanPath), filepath.Ext(cleanPath))
	} else {
		b64 := strings.TrimSpace(body.ArchiveBase64)
		if idx := strings.Index(b64, ";base64,"); idx >= 0 {
			b64 = b64[idx+len(";base64,"):]
		}
		if b64 == "" {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请提供 .agtheme / ZIP 文件内容或启用文件选择框"})
			return
		}
		raw, derr := base64.StdEncoding.DecodeString(b64)
		if derr != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "Base64 解码失败: " + derr.Error()})
			return
		}
		archiveBytes = raw
		fallbackFileID = strings.TrimSuffix(filepath.Base(strings.TrimSpace(body.FileName)), filepath.Ext(strings.TrimSpace(body.FileName)))
	}

	skinMu.Lock()
	res, err := installAGThemeFromZipBytesWithFallback(archiveBytes, explicitID, fallbackFileID, true)
	if err != nil {
		skinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if syncTargets := filterNonAGSyncTargets(res.PluginID, body.SyncTargets); len(syncTargets) > 0 && len(res.Plugin.Variants) > 0 {
		if pack, perr := loadAGThemeVariantAsCraftPack(res.PluginID, res.Plugin.Variants[0].ID); perr == nil {
			syncRes, _ := syncCraftPackPaletteToTargetsLocked(pack, syncTargets)
			res.SyncResult = syncRes
		}
	}
	installed := scanInstalledAGThemePlugins()
	skinMu.Unlock()

	emit(fmt.Sprintf("已安全导入 Antigravity 主题插件: %s（共 %d 个文件）", res.Plugin.DisplayName, res.FilesCount), "ok")
	respMap := map[string]any{
		"ok":         true,
		"pluginId":   res.PluginID,
		"plugin":     res.Plugin,
		"filesCount": res.FilesCount,
		"syncResult": res.SyncResult,
		"installed":  installed,
	}
	if res.SyncResult != nil && res.SyncResult["state"] != nil {
		respMap["state"] = res.SyncResult["state"]
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(respMap)
}

// POST /api/skins/agtheme/install-remote
func apiSkinsAGThemeInstallRemote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID          string   `json:"id"`
		RepoURL     string   `json:"repoUrl"`
		DownloadURL string   `json:"downloadUrl"`
		FallbackURL string   `json:"fallbackUrl"`
		SHA256      string   `json:"sha256"`
		PluginID    string   `json:"pluginId"`
		SyncTargets []string `json:"syncTargets"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&body)
	}

	wantID := strings.TrimSpace(body.ID)
	repoURL := strings.TrimSpace(body.RepoURL)
	dlURL := strings.TrimSpace(body.DownloadURL)
	fbURL := strings.TrimSpace(body.FallbackURL)
	wantSHA := strings.ToLower(strings.TrimSpace(body.SHA256))
	if wantSHA != "" && !isValidSHA256Hex(wantSHA) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": "sha256 参数必须为 64 位十六进制摘要",
		})
		return
	}
	pluginID := strings.TrimSpace(body.PluginID)

	// 若通过社区 ID 安装，自动解析官方 URL 与 SHA-256 摘要
	if wantID != "" {
		if strings.EqualFold(wantID, "gemini-chan-theme") {
			gc := geminiChanCommunityItem()
			dlURL = firstNonEmptyStr(dlURL, gc.DownloadURL)
			fbURL = firstNonEmptyStr(fbURL, gc.FallbackURL)
			pluginID = firstNonEmptyStr(pluginID, gc.PluginID)
		} else if strings.EqualFold(wantID, "agy-dunhuang-theme") {
			dh := dunhuangCommunityItem()
			dlURL = firstNonEmptyStr(dlURL, dh.DownloadURL)
			fbURL = firstNonEmptyStr(fbURL, dh.FallbackURL)
			pluginID = firstNonEmptyStr(pluginID, dh.PluginID)
		} else {
			remoteItems, _, _ := fetchAntigravityThemesCommunityRemote()
			for _, it := range remoteItems {
				if strings.EqualFold(it.ID, wantID) || strings.EqualFold(it.PluginID, wantID) {
					dlURL = firstNonEmptyStr(dlURL, it.DownloadURL)
					fbURL = firstNonEmptyStr(fbURL, it.FallbackURL)
					if wantSHA == "" {
						wantSHA = it.SHA256
					}
					pluginID = firstNonEmptyStr(pluginID, it.PluginID)
					break
				}
			}
		}
	}

	candidates := make([]string, 0, 3)
	// 支持直接粘贴任意 GitHub 主题仓链接（repoUrl 或 downloadUrl 为裸仓地址），自动转为 codeload ZIP 候选列表
	repoInput := firstNonEmptyStr(repoURL, dlURL)
	if repoInput != "" {
		ghURLs, ghRepoName, isGHRepo, ghErr := resolveGitHubThemeRepoArchiveURLs(repoInput)
		if ghErr != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": ghErr.Error()})
			return
		}
		if isGHRepo {
			candidates = append(candidates, ghURLs...)
			if pluginID == "" {
				pluginID = ghRepoName
			}
			// 若 repoUrl 单独传入且未额外指定直链，则不再重复拼接裸 repoUrl
			if repoURL != "" && dlURL == "" {
				dlURL = ""
			} else if repoInput == dlURL {
				dlURL = ""
			}
		} else if repoURL != "" {
			// 若 repoUrl 填的是其他白名单直链（如 craft.ohlaoai.com/*.agtheme），允许回落为 dlURL
			if dlURL == "" {
				dlURL = repoURL
			}
		}
	}

	if dlURL != "" {
		candidates = append(candidates, dlURL)
	}
	if fbURL != "" && fbURL != dlURL {
		candidates = append(candidates, fbURL)
	}
	if len(candidates) == 0 {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少有效的主题下载地址或社区主题 ID"})
		return
	}
	for _, u := range candidates {
		if !isAllowedAGThemeRemoteURL(u) {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "下载地址不在安全白名单内: " + u})
			return
		}
	}

	cli := newAGThemeSafeHTTPClient(25 * time.Second)
	var archiveBytes []byte
	var lastErr error
	for _, u := range candidates {
		req, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "OHLAO-Assistant/"+version)
		resp, err := cli.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, agThemeMaxArchiveBytes+1))
		resp.Body.Close()
		if rerr != nil {
			lastErr = rerr
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("HTTP %d (%s)", resp.StatusCode, u)
			continue
		}
		if len(raw) > agThemeMaxArchiveBytes {
			lastErr = fmt.Errorf("远端主题包超过 16 MiB 安全上限")
			continue
		}
		archiveBytes = raw
		lastErr = nil
		break
	}
	if len(archiveBytes) == 0 {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		errMsg := "下载社区主题包失败"
		if lastErr != nil {
			errMsg += ": " + lastErr.Error()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": errMsg})
		return
	}

	if wantSHA != "" {
		sum := sha256.Sum256(archiveBytes)
		gotSHA := hex.EncodeToString(sum[:])
		if !strings.EqualFold(gotSHA, wantSHA) {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":    false,
				"error": fmt.Sprintf("SHA-256 完整性校验失败（期望 %s，实际 %s），已中止安装", shortHexPrefix(wantSHA, 12), shortHexPrefix(gotSHA, 12)),
			})
			return
		}
	}

	skinMu.Lock()
	res, err := installAGThemeFromZipBytes(archiveBytes, firstNonEmptyStr(pluginID, wantID), true)
	if err != nil {
		skinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if syncTargets := filterNonAGSyncTargets(res.PluginID, body.SyncTargets); len(syncTargets) > 0 && len(res.Plugin.Variants) > 0 {
		if pack, perr := loadAGThemeVariantAsCraftPack(res.PluginID, res.Plugin.Variants[0].ID); perr == nil {
			syncRes, _ := syncCraftPackPaletteToTargetsLocked(pack, syncTargets)
			res.SyncResult = syncRes
		}
	}
	installed := scanInstalledAGThemePlugins()
	skinMu.Unlock()

	emit(fmt.Sprintf("已装入社区主题插件 [%s] 至 Antigravity", res.Plugin.DisplayName), "ok")
	respMap := map[string]any{
		"ok":         true,
		"pluginId":   res.PluginID,
		"plugin":     res.Plugin,
		"filesCount": res.FilesCount,
		"syncResult": res.SyncResult,
		"installed":  installed,
	}
	if res.SyncResult != nil && res.SyncResult["state"] != nil {
		respMap["state"] = res.SyncResult["state"]
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(respMap)
}

// POST /api/skins/agtheme/sync-palette
func apiSkinsAGThemeSyncPalette(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PluginID  string   `json:"pluginId"`
		VariantID string   `json:"variantId"`
		Targets   []string `json:"targets"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&body)
	}
	if len(body.Targets) == 0 {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": "请至少勾选 1 个要同步色板的目标客户端",
		})
		return
	}

	skinMu.Lock()
	pack, err := loadAGThemeVariantAsCraftPack(body.PluginID, body.VariantID)
	if err != nil {
		skinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	res, code := syncCraftPackPaletteToTargetsLocked(pack, body.Targets)
	skinMu.Unlock()

	w.Header().Set("content-type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(res)
}

// POST /api/skins/agtheme/activate — 一键启用已装 .agtheme 主题变体并可选同步色板至其他已装端
func apiSkinsAGThemeActivate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		PluginID   string   `json:"pluginId"`
		VariantID  string   `json:"variantId"`
		SyncOthers *bool    `json:"syncOthers"`
		Targets    []string `json:"targets"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&body)
	}
	pid := sanitizeAGPluginID(body.PluginID)
	if pid == "" {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请选择有效的主题插件"})
		return
	}

	skinMu.Lock()
	installed := scanInstalledAGThemePlugins()
	var matchedPlugin *agThemeInstalledPluginDTO
	for i := range installed {
		if installed[i].PluginID == pid {
			matchedPlugin = &installed[i]
			break
		}
	}
	if matchedPlugin == nil || len(matchedPlugin.Variants) == 0 {
		skinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到已安装的主题插件: " + pid})
		return
	}

	selectedVar := matchedPlugin.Variants[0]
	if wantVID := strings.TrimSpace(body.VariantID); wantVID != "" {
		for _, v := range matchedPlugin.Variants {
			if strings.EqualFold(v.ID, wantVID) {
				selectedVar = v
				break
			}
		}
	}

	pack, err := loadAGThemeVariantAsCraftPack(pid, selectedVar.ID)
	if err != nil {
		skinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}

	syncOthers := true
	if body.SyncOthers != nil {
		syncOthers = *body.SyncOthers
	}
	isManagedBridge := pid == "ohlao-craft-themes" || pid == "craft-studio-themes"
	effectiveTargets := make([]string, 0, 8)
	seenT := map[string]bool{}
	if isManagedBridge {
		effectiveTargets = append(effectiveTargets, "antigravity")
		seenT["antigravity"] = true
	} else {
		// 外部 .agtheme 插件本身即 Antigravity 原生主题，禁止回写 antigravity 造成 ohlao-craft-themes 重复克隆一套主题
		seenT["antigravity"] = true
	}
	if syncOthers {
		rawTargets := body.Targets
		if len(rawTargets) == 0 {
			for _, t := range collectSkinsTargetsState() {
				if t.Installed {
					rawTargets = append(rawTargets, t.ID)
				}
			}
		}
		for _, rt := range rawTargets {
			norm := normalizeSkinTargetID(rt)
			if norm == "" || norm == "all" || seenT[norm] {
				continue
			}
			seenT[norm] = true
			effectiveTargets = append(effectiveTargets, norm)
		}
	}

	var syncRes map[string]any
	if len(effectiveTargets) > 0 {
		syncRes, _ = syncCraftPackPaletteToTargetsLocked(pack, effectiveTargets)
	} else {
		syncRes = map[string]any{
			"ok":      true,
			"applied": []string{},
			"skipped": []string{},
			"state":   buildSkinsStateMap(),
		}
	}
	st := loadSkinPersistedState()
	st.ActiveAgThemePlugin = pid
	st.ActiveAgThemeVariant = selectedVar.ID
	_ = saveSkinPersistedState(st)
	installedAfter := scanInstalledAGThemePlugins()
	skinMu.Unlock()

	appliedList, _ := syncRes["applied"].([]string)
	modeLabel := "深色"
	if strings.EqualFold(selectedVar.Mode, "light") {
		modeLabel = "浅色"
	}
	syncSuffix := ""
	if len(appliedList) > 0 {
		syncSuffix = fmt.Sprintf("并同步色板至其他 %d 端；", len(appliedList))
	} else {
		syncSuffix = "；"
	}
	guide := fmt.Sprintf(
		"已启用「%s」%s在 Antigravity「设置 → 外观 → %s预设」选择「%s」即可生效",
		selectedVar.Label,
		syncSuffix,
		modeLabel,
		selectedVar.Label,
	)
	if matchedPlugin.DisabledInAG {
		guide = fmt.Sprintf(
			"请先在 Antigravity「自定义 → 插件」启用「%s」，再到「设置 → 外观 → %s预设」选择「%s」",
			matchedPlugin.DisplayName,
			modeLabel,
			selectedVar.Label,
		)
	}
	skippedList, _ := syncRes["skipped"].([]string)
	receipt := buildSkinApplyReceipt(appliedList, skippedList, selectedVar.Label, matchedPlugin.DisabledInAG)
	emit(guide, "ok")

	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":              true,
		"pluginId":        pid,
		"variantId":       selectedVar.ID,
		"variantLabel":    selectedVar.Label,
		"mode":            selectedVar.Mode,
		"modeLabel":       modeLabel,
		"disabledInAg":    matchedPlugin.DisabledInAG,
		"applied":         appliedList,
		"skipped":         syncRes["skipped"],
		"receipt":         receipt,
		"guide":           guide,
		"activePluginId":  pid,
		"activeVariantId": selectedVar.ID,
		"palette": map[string]string{
			"mode":             pack.Mode,
			"background":       pack.Background,
			"surface":          pack.Surface,
			"card":             pack.Card,
			"foreground":       pack.Foreground,
			"muted":            pack.Muted,
			"accent":           pack.Accent,
			"accentForeground": pack.AccentForeground,
			"border":           pack.Border,
		},
		"installed":       installedAfter,
		"state":           syncRes["state"],
	})
}

// POST /api/skins/agtheme/uninstall
func apiSkinsAGThemeUninstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PluginID string `json:"pluginId"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body)
	}
	rawID := strings.TrimSpace(body.PluginID)
	if rawID == "" || strings.ContainsAny(rawID, `/\`) || strings.Contains(rawID, "..") || !agThemePluginIDRe.MatchString(rawID) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "非法的主题插件目录名"})
		return
	}

	// 严格保护功能类插件与非主题插件，必须实际包含 themes/*.json 才允许卸载！
	pluginsRoot := agPluginsRootDir()
	targetDir := filepath.Join(pluginsRoot, rawID)
	absRoot, _ := filepath.Abs(pluginsRoot)
	absTarget, _ := filepath.Abs(targetDir)
	if !strings.HasPrefix(absTarget, absRoot+string(os.PathSeparator)) || filepath.Dir(absTarget) != absRoot {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "目标路径越界，已拒绝卸载"})
		return
	}

	themesDir := filepath.Join(targetDir, "themes")
	themeFiles, err := os.ReadDir(themesDir)
	hasThemeJSON := false
	if err == nil {
		for _, tf := range themeFiles {
			if tf.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(tf.Name()))
			if ext == ".json" || ext == ".jsonc" {
				hasThemeJSON = true
				break
			}
		}
	}
	if !hasThemeJSON {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "安全拦截：目标插件不含 themes/*.json，禁止误删功能插件"})
		return
	}

	// 若目录内含 MCP / hooks / dist 可执行脚本文件，则同样拦截防止误删混合功能插件
	for _, guardFile := range []string{"mcp_config.json", "hooks.json", "dist/mcp-server.mjs"} {
		if exists(filepath.Join(targetDir, filepath.FromSlash(guardFile))) {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "安全拦截：检测到功能插件文件，已拒绝删除"})
			return
		}
	}

	skinMu.Lock()
	rmErr := os.RemoveAll(targetDir)
	installed := scanInstalledAGThemePlugins()
	skinMu.Unlock()
	if rmErr != nil {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "卸载主题插件失败: " + rmErr.Error()})
		return
	}

	emit("已卸载 Antigravity 主题插件: "+rawID, "ok")
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"pluginId":  rawID,
		"installed": installed,
	})
}

// GET /api/skins/agtheme/asset?pluginId=<pid>&variantId=<vid> — 安全输出本地已装 .agtheme 主题的真实壁纸封面预览
func apiSkinsAGThemeAsset(w http.ResponseWriter, r *http.Request) {
	rawPID := strings.TrimSpace(r.URL.Query().Get("pluginId"))
	vid := strings.TrimSpace(r.URL.Query().Get("variantId"))
	if rawPID == "" || strings.ContainsAny(rawPID, `/\`) || strings.Contains(rawPID, "..") || !agThemePluginIDRe.MatchString(rawPID) {
		http.Error(w, "invalid pluginId", http.StatusBadRequest)
		return
	}
	pid := rawPID
	root := agPluginsRootDir()
	pluginDir := filepath.Join(root, pid)
	absRoot, _ := filepath.Abs(root)
	absPlugin, _ := filepath.Abs(pluginDir)
	if !strings.HasPrefix(strings.ToLower(absPlugin), strings.ToLower(absRoot+string(os.PathSeparator))) || filepath.Dir(absPlugin) != absRoot {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	themesDir := filepath.Join(pluginDir, "themes")
	files, err := os.ReadDir(themesDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var fallbackAsset, fallbackMime string
	for _, tf := range files {
		if tf.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(tf.Name()))
		if ext != ".json" && ext != ".jsonc" {
			continue
		}
		rawBytes, rerr := os.ReadFile(filepath.Join(themesDir, tf.Name()))
		if rerr != nil || len(rawBytes) == 0 || len(rawBytes) > agThemeMaxJSONBytes {
			continue
		}
		var td agThemeParsedJSON
		if json.Unmarshal([]byte(stripJSONCCommentsAndTrailingCommas(string(rawBytes))), &td) != nil {
			continue
		}
		relSrc := extractAGWallpaperCoverRelPath(td.Wallpapers)
		if relSrc == "" {
			continue
		}
		assetPath, mime, ok := resolveSafeAGPluginAssetPath(pluginDir, relSrc)
		if !ok {
			continue
		}
		curVID := strings.TrimSpace(td.ID)
		if curVID == "" {
			curVID = strings.TrimSuffix(tf.Name(), filepath.Ext(tf.Name()))
		}
		if fallbackAsset == "" {
			fallbackAsset = assetPath
			fallbackMime = mime
		}
		if vid == "" || strings.EqualFold(curVID, vid) {
			data, derr := os.ReadFile(assetPath)
			if derr != nil || len(data) == 0 {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", mime)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "private, max-age=300")
			_, _ = w.Write(data)
			return
		}
	}
	if fallbackAsset != "" {
		if data, derr := os.ReadFile(fallbackAsset); derr == nil && len(data) > 0 {
			w.Header().Set("Content-Type", fallbackMime)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "private, max-age=300")
			_, _ = w.Write(data)
			return
		}
	}
	http.NotFound(w, r)
}

func isAllowedAGRemoteCoverURL(raw string) bool {
	u := strings.TrimSpace(raw)
	if !strings.HasPrefix(u, "https://") {
		return false
	}
	allowedPrefixes := []string{
		"https://cdn.jsdelivr.net/gh/yuzhiqiang1993/antigravity-themes@",
		"https://raw.githubusercontent.com/yuzhiqiang1993/antigravity-themes/",
		"https://raw.githubusercontent.com/itwanger/",
		"https://craft.nisoogo.cv/",
		"https://craft.ohlaoai.com/",
	}
	for _, p := range allowedPrefixes {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}

func remoteCoverFallbackURL(u string) string {
	const (
		cdnPrefix = "https://cdn.jsdelivr.net/gh/yuzhiqiang1993/antigravity-themes@main/"
		rawPrefix = "https://raw.githubusercontent.com/yuzhiqiang1993/antigravity-themes/main/"
	)
	if strings.HasPrefix(u, cdnPrefix) {
		return rawPrefix + strings.TrimPrefix(u, cdnPrefix)
	}
	if strings.HasPrefix(u, rawPrefix) {
		return cdnPrefix + strings.TrimPrefix(u, rawPrefix)
	}
	return ""
}

func detectCoverContentType(rawURL string, data []byte) string {
	low := strings.ToLower(rawURL)
	if idx := strings.IndexByte(low, '?'); idx >= 0 {
		low = low[:idx]
	}
	switch {
	case strings.HasSuffix(low, ".svg"):
		return "image/svg+xml; charset=utf-8"
	case strings.HasSuffix(low, ".webp"):
		return "image/webp"
	case strings.HasSuffix(low, ".png"):
		return "image/png"
	case strings.HasSuffix(low, ".jpg"), strings.HasSuffix(low, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(low, ".gif"):
		return "image/gif"
	}
	if len(data) > 0 {
		trimmed := bytes.TrimSpace(data)
		if bytes.HasPrefix(trimmed, []byte("<svg")) || bytes.HasPrefix(trimmed, []byte("<?xml")) {
			return "image/svg+xml; charset=utf-8"
		}
		ct := http.DetectContentType(data)
		if strings.HasPrefix(ct, "image/") {
			return ct
		}
	}
	return ""
}

// GET /api/skins/agtheme/remote-cover?url=<whitelisted-https-url>
// 带磁盘缓存 + jsDelivr/GitHub Raw 自动回退的社区主题/像素宠封面代理，避免国内网络环境直连 CDN 裂图。
func apiSkinsAGThemeRemoteCover(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if !isAllowedAGRemoteCoverURL(rawURL) {
		http.Error(w, "forbidden cover url", http.StatusBadRequest)
		return
	}
	sum := sha256.Sum256([]byte(rawURL))
	cacheDir := filepath.Join(appData(), appName, "cover-cache")
	cacheKey := hex.EncodeToString(sum[:16])
	cachePath := filepath.Join(cacheDir, cacheKey+".bin")
	if cached, err := os.ReadFile(cachePath); err == nil && len(cached) > 0 {
		if ct := detectCoverContentType(rawURL, cached); ct != "" {
			w.Header().Set("Content-Type", ct)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "private, max-age=86400")
			_, _ = w.Write(cached)
			return
		}
	}

	candidates := []string{rawURL}
	if fb := remoteCoverFallbackURL(rawURL); fb != "" {
		candidates = append(candidates, fb)
	}
	client := &http.Client{Timeout: 6 * time.Second}
	for _, cand := range candidates {
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, cand, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", appName+"/"+version)
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		resp.Body.Close()
		if rerr != nil || resp.StatusCode != http.StatusOK || len(data) == 0 {
			continue
		}
		ct := detectCoverContentType(cand, data)
		if ct == "" {
			continue
		}
		_ = os.MkdirAll(cacheDir, 0o700)
		_ = os.WriteFile(cachePath, data, 0o600)
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		_, _ = w.Write(data)
		return
	}
	http.NotFound(w, r)
}

// GET /api/skins/agtheme/export?packId=...
func apiSkinsAGThemeExport(w http.ResponseWriter, r *http.Request) {
	packID := strings.TrimSpace(r.URL.Query().Get("packId"))
	data, fileName, err := buildExportAGThemeArchiveBytes(packID)
	if err != nil {
		http.Error(w, "导出 .agtheme 失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

var _ = math.Abs
