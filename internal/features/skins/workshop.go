package skins

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"regexp"
	"strings"
	"time"

	"github.com/ohlao/tomodesk/internal/core/security"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
)

// ---------- 11. 创意工坊直连桥（支持开放自定义源 + 严格 HTTPS 防 SSRF） ----------

var (
	workshopOriginsOverride   []string
	workshopAllowLoopbackTest bool
)

func defaultWorkshopOriginsList() []string {
	var def string
	if host.DefaultWorkshopOrigin != nil {
		def = host.DefaultWorkshopOrigin()
	}
	return []string{def, "https://craft.nisoogo.cv", "https://craft.ohlaoai.com"}
}

func getWorkshopOrigins() ([]string, bool) {
	skinHookMu.RLock()
	if len(workshopOriginsOverride) > 0 {
		out := append([]string(nil), workshopOriginsOverride...)
		allow := workshopAllowLoopbackTest
		skinHookMu.RUnlock()
		return out, allow
	}
	skinHookMu.RUnlock()

	out := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(raw string) {
		u := strings.TrimRight(strings.TrimSpace(raw), "/")
		if u == "" || seen[strings.ToLower(u)] {
			return
		}
		seen[strings.ToLower(u)] = true
		out = append(out, u)
	}
	s := host.SettingsSnapshot()
	custom := strings.TrimSpace(s.CustomWorkshopURL)
	if custom != "" {
		add(custom)
	}
	for _, o := range defaultWorkshopOriginsList() {
		add(o)
	}
	return out, false
}

func SetWorkshopOriginsForTest(origins []string, allowLoopback bool) func() {
	skinHookMu.Lock()
	prevO := workshopOriginsOverride
	prevL := workshopAllowLoopbackTest
	workshopOriginsOverride = append([]string(nil), origins...)
	workshopAllowLoopbackTest = allowLoopback
	skinHookMu.Unlock()
	return func() {
		skinHookMu.Lock()
		workshopOriginsOverride = prevO
		workshopAllowLoopbackTest = prevL
		skinHookMu.Unlock()
	}
}

func IsAllowedWorkshopURL(rawURL string) bool {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	origins, allowLoop := getWorkshopOrigins()
	host := strings.ToLower(u.Hostname())
	if strings.EqualFold(u.Scheme, "https") {
		if host == "craft.nisoogo.cv" || host == "tomo.nisoogo.cv" || host == "craft.ohlaoai.com" {
			return true
		}
		for _, o := range origins {
			if ou, oerr := neturl.Parse(o); oerr == nil && strings.EqualFold(ou.Hostname(), host) {
				return true
			}
		}
	}
	if allowLoop && (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && (host == "127.0.0.1" || host == "localhost") {
		return true
	}
	return false
}

// POST /api/settings/workshop-url — 配置或重置自定义创意工坊订阅源（严格 HTTPS + 防内网 SSRF）
func HandleSettingsWorkshopURL(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	var req struct {
		URL string `json:"url"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req)
	}
	raw := strings.TrimRight(strings.TrimSpace(req.URL), "/")
	if raw != "" {
		norm, err := security.ValidateCustomSub2APISiteURL(raw)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "工坊源地址无效：" + err.Error()})
			return
		}
		raw = norm
	}
	host.UpdateSettings(func(c *coresettings.Settings) {
		c.CustomWorkshopURL = raw
	})
	host.SaveSettings()
	if raw != "" {
		host.EmitLog("已切换创意工坊源: "+raw, "ok")
	} else {
		host.EmitLog("已恢复默认创意工坊源: "+host.DefaultWorkshopOrigin(), "dim")
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":                true,
		"workshopUrl":       host.ActiveWorkshopOrigin(),
		"customWorkshopUrl": raw,
	})
}

// POST /api/settings/sponsor — 切换开源版可选 Sponsor 推荐卡片显示状态
func HandleSettingsSponsor(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	var req struct {
		Hide bool `json:"hide"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	}
	host.UpdateSettings(func(c *coresettings.Settings) {
		c.HideSponsor = req.Hide
	})
	host.SaveSettings()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"hideSponsor": req.Hide,
		"brand":       host.EditionBrandMap(),
	})
}

func newWorkshopSafeHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("redirect limit exceeded")
			}
			if !IsAllowedWorkshopURL(req.URL.String()) {
				return fmt.Errorf("blocked redirect to untrusted host: %s", req.URL.Host)
			}
			return nil
		},
	}
}

type WorkshopItemDTO struct {
	ID               string         `json:"id"`
	App              string         `json:"app"`
	Kind             string         `json:"kind"`
	Name             string         `json:"name"`
	Author           string         `json:"author"`
	Version          string         `json:"version"`
	Mode             string         `json:"mode"`
	Summary          string         `json:"summary"`
	Tags             []string       `json:"tags"`
	Swatches         []string       `json:"swatches"`
	Featured         bool           `json:"featured"`
	Downloads        int            `json:"downloads"`
	Likes            int            `json:"likes"`
	Installed        bool           `json:"installed"`
	DefaultScopes    []string       `json:"defaultScopes,omitempty"`
	IncludedScopes   []string       `json:"includedScopes,omitempty"`
	SupportedClients []string       `json:"supportedClients,omitempty"`
	SelectedScopes   []string       `json:"selectedScopes,omitempty"`
	SelectedClients  []string       `json:"selectedClients,omitempty"`
	WallpaperPreview string         `json:"wallpaperPreview,omitempty"`
	DownloadURL      string         `json:"downloadUrl,omitempty"`
	Format           string         `json:"format,omitempty"`
	PackageURL       string         `json:"packageUrl,omitempty"`
	SHA256           string         `json:"sha256,omitempty"`
	PluginID         string         `json:"pluginId,omitempty"`
	PackID           string         `json:"packId,omitempty"`
	WallpaperID      string         `json:"wallpaperId,omitempty"`
	MascotID         string         `json:"mascotId,omitempty"`
	Theme            map[string]any `json:"theme,omitempty"`
	Payload          map[string]any `json:"payload,omitempty"`
	DIY              *SkinDIYConfig `json:"diy,omitempty"`
}

func BuiltinFeaturedWorkshopItems() []WorkshopItemDTO {
	mk := func(id, kind, name, author, mode, summary string, tags, swatches []string, diy SkinDIYConfig) WorkshopItemDTO {
		if diy.SplashPreset == "" {
			diy.SplashEnabled = true
			diy.SplashPreset = "minimal-fade"
		}
		d := NormalizeSkinDIYConfig(diy)
		defScopes := defaultScopesForWorkshopKind(kind)
		return WorkshopItemDTO{
			ID:               id,
			App:              "ohlao-assistant",
			Kind:             kind,
			Name:             name,
			Author:           author,
			Version:          "1.0.0",
			Mode:             mode,
			Summary:          summary,
			Tags:             tags,
			Swatches:         swatches,
			Featured:         true,
			Downloads:        120,
			Likes:            36,
			DefaultScopes:    defScopes,
			SupportedClients: append([]string(nil), defaultSuiteSupportedClients...),
			DIY:              &d,
		}
	}
	// 双向对齐 ohlao-workshop 4~7 字纯中文短名与 v2.5 四大结构化分类（兼容旧分类测试种子）
	return []WorkshopItemDTO{
		mk("suite-frost-gold", "suite", "霜降黑金套装", "官方精选", "dark",
			"曜黑暖金整套方案：流光背景、徽章启动动画、丝滑光标与胶囊状态栏",
			[]string{"主题套装", "霜降黑金", "成套"},
			[]string{"#0B0A08", "#191611", "#E2BE68", "#DCC080"},
			SkinDIYConfig{
				PackID: "frost-gold", WallpaperPreset: "frost-gold-atelier", WallpaperFit: "cover",
				FontFamily: "Maple Mono", FontSize: 14, FontLigatures: true, SmoothCursor: true, WindowAcrylic: true,
				BorderRadius: 12, GlassBlur: 14, BgOpacity: 92, StatuslineStyle: "pill",
				SplashEnabled: true, SplashPreset: "frost-gold-crest", SplashHero: "cmei", SplashTitle: "霜降黑金",
				CLIBannerEnabled: true, CliBannerStyle: "crest", SoundEnabled: true, SoundPack: "chime",
			}),
		mk("wallpaper-liquid-ice-aurora", "wallpaper", "液态冰晶背景", "官方精选", "light",
			"清爽冰蓝折射光斑桌面背景，仅替换背景图层不影响既有配色与状态栏",
			[]string{"桌面背景", "浅色毛玻璃", "独立模块"},
			[]string{"#F4F9FF", "#DFECFA", "#7CC4FA", "#007AFF"},
			SkinDIYConfig{
				PackID: "liquid", WallpaperPreset: "liquid-ice-aurora", WallpaperFit: "cover",
				GlassBlur: 14, BgOpacity: 90,
			}),
		mk("wallpaper-warm-paper-ink", "wallpaper", "素构水墨背景", "官方精选", "light",
			"暖米宣纸与远山淡墨层次桌面背景，适合长时间阅读与编码",
			[]string{"桌面背景", "宣纸水墨", "低眩光"},
			[]string{"#FAF7F2", "#EFE9DE", "#C9C0B1", "#78716C"},
			SkinDIYConfig{
				PackID: "bento", WallpaperPreset: "warm-paper-ink", WallpaperFit: "cover",
				GlassBlur: 8, BgOpacity: 92,
			}),
		mk("terminal-multi-statusline", "terminal", "多维信息状态栏", "官方精选", "dark",
			"分段展示模型、分组、缓存率、余额与上下文用量的终端状态栏配置",
			[]string{"终端状态栏", "Powerline", "独立模块"},
			[]string{"#1E1E2E", "#313244", "#CBA6F7", "#89B4FA"},
			SkinDIYConfig{
				PackID: "catppuccin-mocha", StatuslineStyle: "powerline",
				StatuslineModules: []string{"brand", "group", "model", "cache", "balance", "ctxbar", "git"},
			}),
		mk("catppuccin-mocha-suite", "terminal-diy", "摩卡薰衣暗夜", "开源移植 · 工坊", "dark",
			"柔和摩卡 16 色 ANSI、语法高亮与分段状态栏组合方案",
			[]string{"开源经典", "Catppuccin", "Powerline"},
			[]string{"#1E1E2E", "#313244", "#CBA6F7", "#89B4FA"},
			SkinDIYConfig{
				PackID: "catppuccin-mocha", FontFamily: "JetBrains Mono", FontSize: 14, FontLigatures: true,
				BorderRadius: 12, GlassBlur: 14, BgOpacity: 96, StatuslineStyle: "powerline",
				StatuslineModules: []string{"brand", "group", "model", "cache", "balance", "ctxbar", "git"},
			}),
		mk("tokyo-night-storm-suite", "terminal-diy", "东京夜雨霓虹", "开源移植 · 工坊", "dark",
			"东京暗夜蓝紫配色、JetBrains Mono 连字与霓虹状态栏方案",
			[]string{"开源经典", "Tokyo Night", "暗色"},
			[]string{"#1A1B26", "#24283B", "#7AA2F7", "#BB9AF7"},
			SkinDIYConfig{
				PackID: "tokyo-night", FontFamily: "JetBrains Mono", FontSize: 14, FontLigatures: true,
				BorderRadius: 10, GlassBlur: 16, BgOpacity: 94, StatuslineStyle: "neon",
				StatuslineModules: []string{"brand", "model", "cache", "ctxbar", "git", "cost"},
			}),
		mk("nord-frost-minimal", "terminal-diy", "北欧极地冰霜", "开源移植 · 工坊", "dark",
			"北欧冰川低饱和灰蓝与精简状态栏，专注长时间编码会话",
			[]string{"开源经典", "Nord", "护眼极简"},
			[]string{"#2E3440", "#3B4252", "#88C0D0", "#81A1C1"},
			SkinDIYConfig{
				PackID: "nord", FontFamily: "Cascadia Code", FontSize: 14, FontLigatures: true,
				BorderRadius: 8, GlassBlur: 8, BgOpacity: 100, StatuslineStyle: "minimal",
				StatuslineModules: []string{"brand", "cache", "balance", "ctxbar"},
			}),
		mk("dracula-pro-neon", "desktop-skin", "德古拉紫魅", "开源移植 · 工坊", "dark",
			"经典紫粉高对比配色、Fira Code 连字与桌面端卡片微光边框",
			[]string{"开源经典", "Dracula", "高对比"},
			[]string{"#282A36", "#343746", "#BD93F9", "#FF79C6"},
			SkinDIYConfig{
				PackID: "dracula", AccentOverride: "#FF79C6", FontFamily: "Fira Code", FontSize: 14, FontLigatures: true,
				BorderRadius: 12, GlassBlur: 12, BgOpacity: 96, StatuslineStyle: "neon",
				CustomCSS: ":root { --ohlao-glow: rgba(255, 121, 198, 0.22); }",
			}),
		mk("ohlao-frost-gold-luxury", "desktop-skin", "霜降黑金旗舰", "官方精选", "dark",
			"暖金暗色毛玻璃、14px 圆角与胶囊状态栏桌面加终端联动配置",
			[]string{"黑金配色", "毛玻璃", "深色"},
			[]string{"#0B0A08", "#191611", "#E2BE68", "#DCC080"},
			SkinDIYConfig{
				PackID: "frost-gold", FontFamily: "JetBrains Mono", FontSize: 14, FontLigatures: true,
				BorderRadius: 14, GlassBlur: 18, BgOpacity: 95, StatuslineStyle: "pill",
				StatuslineModules: []string{"brand", "group", "cache", "balance", "ctxbar", "cost"},
			}),
		mk("ohlao-cyber-statusline-pro", "statusline-preset", "极客全能状态栏", "官方精选", "dark",
			"模型、分组、缓存命中率、余额、上下文进度条与 Git 分支组合状态栏",
			[]string{"StatusLine", "效率工具", "多模块"},
			[]string{"#000000", "#090B10", "#38BDF8", "#A78BFA"},
			SkinDIYConfig{
				PackID: "obsidian", StatuslineStyle: "powerline",
				StatuslineModules: []string{"brand", "group", "model", "cache", "balance", "ctxbar", "git", "cost"},
			}),
		mk("ohlao-arcade-squad-splash", "splash", "街机选角天团", "官方精选", "dark",
			"6 人角色斜切街机选角启动画面，支持锁定指定角色或随机轮换。",
			[]string{"启动动画", "角色选角", "高帧率"},
			[]string{"#101223", "#1B1F3B", "#38BDF8", "#F472B6"},
			SkinDIYConfig{
				PackID: "obsidian", SplashEnabled: true, SplashPreset: "arcade-squad",
				SplashDurationMs: 2200, SplashTitle: "街机选角天团", SplashHero: "hajimi",
				SplashRoster:     []string{"hajimi", "cmei", "gmei", "dafeiyu", "doubao", "kmei"},
				CLIBannerEnabled: true, CliBannerStyle: "arcade", FontLigatures: true,
			}),
		mk("ohlao-frost-gold-crest-splash", "splash", "霜降黑金徽章", "官方精选", "dark",
			"黑金徽章样式启动画面，低眩光柔和过渡，适配霜降黑金主题",
			[]string{"启动动画", "霜降黑金", "徽章"},
			[]string{"#090A0D", "#141720", "#D9B65B", "#F0D27A"},
			SkinDIYConfig{
				PackID: "frost-gold", FontFamily: "Maple Mono", SplashEnabled: true, SplashPreset: "frost-gold-crest",
				SplashDurationMs: 1800, SplashTitle: "霜降黑金", CLIBannerEnabled: true, CliBannerStyle: "crest", FontLigatures: true,
			}),
		mk("ohlao-mech-sound-pack", "sound", "机械青轴音效", "官方精选", "dark",
			"清脆段落机械轴反馈音效，覆盖任务完成、报错提醒、余额预警与缓存掉线事件",
			[]string{"提示音效", "机械轴", "零黑框"},
			[]string{"#1E1E2E", "#313244", "#38BDF8", "#34D399"},
			SkinDIYConfig{
				PackID: "tokyo-night", SoundEnabled: true, SoundPack: "mechanical",
				SoundEvents: []string{"task_done", "task_error", "low_balance", "cache_drop"},
			}),
		mk("ohlao-geek-prompt-pack", "prompt", "极客终端提示符", "官方精选", "dark",
			"一键无损同步 Starship 调色板与赛博终端欢迎横幅，完整保留用户自定义模块",
			[]string{"终端提示符", "Starship", "无损同步"},
			[]string{"#1A1B26", "#24283B", "#7AA2F7", "#BB9AF7"},
			SkinDIYConfig{
				PackID: "tokyo-night", PromptEngine: "starship", CLIBannerEnabled: true, CliBannerStyle: "cyber",
			}),
		mk("ohlao-zero-cfg-profile", "profile", "推荐默认配置包", "官方精选", "dark",
			"不含密钥的常用开发界面配置：摩卡暗夜主题、状态栏、提示音与终端提示符组合",
			[]string{"开发配置", "零密钥", "快速应用"},
			[]string{"#1E1E2E", "#313244", "#CBA6F7", "#A6E3A1"},
			SkinDIYConfig{
				PackID: "catppuccin-mocha", FontFamily: "JetBrains Mono", FontSize: 14, FontLigatures: true,
				StatuslineStyle:   "powerline",
				StatuslineModules: []string{"brand", "group", "model", "cache", "balance", "ctxbar", "git"},
				SplashEnabled:     true, SplashPreset: "arcade-squad", SplashHero: "auto",
				CLIBannerEnabled: true, CliBannerStyle: "arcade",
				SoundEnabled: true, SoundPack: "arcade",
				SoundEvents: []string{"task_done", "task_error", "low_balance", "cache_drop"},
			}),
	}
}

// CatalogExtensionWorkshopItems exposes all non-core palettes, wallpapers, 3D mascots,
// and terminal/splash presets as clean, categorized Workshop items for on-demand install/uninstall.
func CatalogExtensionWorkshopItems() []WorkshopItemDTO {
	out := make([]WorkshopItemDTO, 0, 32)

	// 1. Non-core client color themes (11 classic Craft & Open-Source palettes)
	for _, p := range CraftSkinPacks {
		if IsCoreBuiltinSkinPack(p.ID) {
			continue
		}
		author := p.Author
		if author == "" {
			if p.Category == "opensource" {
				author = "开源经典"
			} else {
				author = "Craft Studio"
			}
		}
		tags := []string{"各端配色", p.Mode}
		if p.Category == "opensource" {
			tags = append(tags, "开源经典")
		} else {
			tags = append(tags, "Craft 扩展")
		}
		diy := NormalizeSkinDIYConfig(SkinDIYConfig{PackID: p.ID})
		out = append(out, WorkshopItemDTO{
			ID:               "theme-pack:" + p.ID,
			App:              "ohlao-assistant",
			Kind:             "theme",
			Name:             p.Name,
			Author:           author,
			Version:          "1.0.0",
			Mode:             p.Mode,
			Summary:          FirstNonEmptyStr(p.Desc, p.Subtitle),
			Tags:             tags,
			Swatches:         append([]string(nil), p.Swatches...),
			Featured:         true,
			DefaultScopes:    []string{"theme"},
			SupportedClients: append([]string(nil), defaultSuiteSupportedClients...),
			PackID:           p.ID,
			DIY:              &diy,
		})
	}

	// 2. Non-core 3D desktop companions (5 AI squad roles moved from built-in to Workshop)
	for _, m := range workshopMascotCatalog {
		out = append(out, WorkshopItemDTO{
			ID:            "mascot-pack:" + m.ID,
			App:           "pet",
			Kind:          "mascot",
			Name:          m.Name,
			Author:        "OHLAO 官方角色",
			Version:       "1.0.0",
			Mode:          "dark",
			Summary:       m.RoleTitle + " — " + m.Quote,
			Tags:          []string{"3D 桌宠", "官方角色", "按需安装"},
			Swatches:      []string{"#131722", "#1C2333", m.Accent, "#F8FAFC"},
			Featured:      true,
			DefaultScopes: []string{"mascot"},
			MascotID:      m.ID,
		})
	}

	// 3. Non-core wallpapers (6 extended atmospheric wallpapers)
	for _, wp := range officialWallpaperPresets {
		if IsCoreBuiltinWallpaper(wp.ID) {
			continue
		}
		diy := NormalizeSkinDIYConfig(SkinDIYConfig{
			PackID:          wp.PackID,
			WallpaperPreset: wp.ID,
			WallpaperFit:    "cover",
			GlassBlur:       14,
			BgOpacity:       90,
		})
		out = append(out, WorkshopItemDTO{
			ID:               "wallpaper-pack:" + wp.ID,
			App:              "ohlao-assistant",
			Kind:             "wallpaper",
			Name:             wp.Name,
			Author:           "Craft Studio",
			Version:          "1.0.0",
			Mode:             wp.Mode,
			Summary:          wp.Subtitle,
			Tags:             []string{"桌面壁纸", wp.Mode},
			Swatches:         append([]string(nil), wp.Colors...),
			Featured:         true,
			DefaultScopes:    []string{"wallpaper"},
			SupportedClients: append([]string(nil), defaultSuiteSupportedClients...),
			WallpaperPreview: wp.PreviewURL,
			WallpaperID:      wp.ID,
			DIY:              &diy,
		})
	}

	// 4. Modular terminal / splash / sound presets (from BuiltinFeaturedWorkshopItems)
	for _, it := range BuiltinFeaturedWorkshopItems() {
		switch it.ID {
		case "terminal-multi-statusline", "ohlao-arcade-squad-splash", "ohlao-mech-sound-pack", "ohlao-geek-prompt-pack":
			out = append(out, it)
		}
	}
	return out
}

func fetchWorkshopItemsOnline(kindFilter, queryFilter string) ([]WorkshopItemDTO, string, bool) {
	return fetchWorkshopCatalogItems("", kindFilter, queryFilter, false)
}

func fetchWorkshopCatalogItems(appFilter, kindFilter, queryFilter string, includeExtensions bool) ([]WorkshopItemDTO, string, bool) {
	origins, _ := getWorkshopOrigins()
	cli := newWorkshopSafeHTTPClient(5 * time.Second)
	af := strings.ToLower(strings.TrimSpace(appFilter))

	endpoints := []string{
		"/assistant-index.json",
		"/api/v1/index?app=ohlao-assistant",
		"/workshop-index.json",
	}
	if af == "pet" {
		endpoints = []string{"/api/v1/index?app=pet"}
	} else if af == "all" {
		endpoints = []string{"/api/v1/index", "/workshop-index.json"}
	}

	var onlineItems []WorkshopItemDTO
	source := "builtin-fallback"
	offline := true

	for _, origin := range origins {
		base := strings.TrimRight(origin, "/")
		for _, epPath := range endpoints {
			u := base + epPath
			if !IsAllowedWorkshopURL(u) {
				continue
			}
			resp, err := cli.Get(u)
			if err != nil {
				continue
			}
			body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
			resp.Body.Close()
			if rerr != nil || resp.StatusCode != http.StatusOK {
				continue
			}
			var parsed struct {
				Items []WorkshopItemDTO `json:"items"`
			}
			if json.Unmarshal(body, &parsed) != nil {
				continue
			}
			if len(parsed.Items) > 0 || af == "pet" {
				onlineItems = parsed.Items
				source = origin
				offline = false
				break
			}
		}
		if !offline {
			break
		}
	}

	if offline && !includeExtensions && af == "" {
		return filterWorkshopItemsWithApp(BuiltinFeaturedWorkshopItems(), af, kindFilter, queryFilter), "builtin-fallback", true
	}

	merged := make([]WorkshopItemDTO, 0, len(onlineItems)+32)
	seen := map[string]bool{}
	for _, it := range onlineItems {
		if it.ID != "" && !seen[it.ID] {
			seen[it.ID] = true
			merged = append(merged, it)
		}
	}
	if includeExtensions || af == "pet" || af == "all" {
		for _, ext := range CatalogExtensionWorkshopItems() {
			if !seen[ext.ID] {
				seen[ext.ID] = true
				merged = append(merged, ext)
			}
		}
	}
	return filterWorkshopItemsWithApp(merged, af, kindFilter, queryFilter), source, offline
}

func filterWorkshopItemsList(items []WorkshopItemDTO, kindFilter, queryFilter string) []WorkshopItemDTO {
	return filterWorkshopItemsWithApp(items, "", kindFilter, queryFilter)
}

func filterWorkshopItemsWithApp(items []WorkshopItemDTO, appFilter, kindFilter, queryFilter string) []WorkshopItemDTO {
	af := strings.ToLower(strings.TrimSpace(appFilter))
	kf := strings.ToLower(strings.TrimSpace(kindFilter))
	qf := strings.ToLower(strings.TrimSpace(queryFilter))
	diy := LoadSkinDIYConfig()
	st := LoadSkinPersistedState()

	installedWS := map[string]bool{}
	if diy.InstalledWorkshopID != "" {
		installedWS[diy.InstalledWorkshopID] = true
	}
	for _, id := range st.InstalledWorkshopIDs {
		if id != "" {
			installedWS[id] = true
		}
	}
	installedPacks := map[string]bool{}
	for _, id := range CoreBuiltinSkinPackIDs {
		installedPacks[id] = true
	}
	for _, id := range st.InstalledSkinPackIDs {
		installedPacks[id] = true
	}
	if st.ActivePack != "" {
		installedPacks[st.ActivePack] = true
	}
	if diy.PackID != "" {
		installedPacks[diy.PackID] = true
	}
	installedWPs := map[string]bool{}
	for _, id := range CoreBuiltinWallpaperIDs {
		installedWPs[id] = true
	}
	for _, id := range st.InstalledWallpaperIDs {
		installedWPs[id] = true
	}
	if st.ActiveWallpaperID != "" {
		installedWPs[st.ActiveWallpaperID] = true
	}
	installedMascots := map[string]bool{}
	for _, id := range CoreBuiltinMascotIDs {
		installedMascots[id] = true
	}
	for _, id := range st.InstalledMascotIDs {
		installedMascots[id] = true
	}
	if curM := strings.ToLower(strings.TrimSpace(diy.MascotMember)); curM != "" {
		installedMascots[curM] = true
	}

	out := make([]WorkshopItemDTO, 0, len(items))
	for _, it := range items {
		lapp := strings.ToLower(strings.TrimSpace(it.App))
		lk := strings.ToLower(strings.TrimSpace(it.Kind))
		isPetItem := lapp == "pet" || lk == "mascot" || lk == "pet-skin" || lk == "pet-motion"

		// Always isolate Nisoo items from assistant workshop
		if lapp == "nisoo" || lapp == "erdai" || lapp == "aqi" {
			continue
		}
		if af == "pet" {
			if !isPetItem {
				continue
			}
		} else if af == "" || af == "ohlao-assistant" {
			// Default assistant query excludes pet items to preserve backward compatibility
			if isPetItem {
				continue
			}
		}
		// af == "all" allows both assistant and pet items

		switch lk {
		case "suite", "wallpaper", "splash", "terminal", "theme", "terminal-diy", "statusline-preset", "opencode-theme", "desktop-skin", "background", "font", "bundle", "sound", "prompt", "profile", "mascot", "pet-skin", "pet-motion", "":
		default:
			continue
		}
		if kf != "" && kf != "all" {
			matched := false
			switch kf {
			case "suite":
				matched = lk == "suite" || lk == "desktop-skin" || lk == "bundle"
			case "theme":
				matched = lk == "theme"
			case "mascot", "pet":
				matched = lk == "mascot" || lk == "pet-skin" || lk == "pet-motion"
			case "wallpaper":
				matched = lk == "wallpaper" || lk == "background"
			case "terminal":
				matched = lk == "terminal" || lk == "terminal-diy" || lk == "statusline-preset" || lk == "sound" || lk == "prompt" || lk == "splash"
			default:
				matched = lk == kf
			}
			if !matched {
				continue
			}
		}
		if qf != "" {
			hay := strings.ToLower(it.ID + " " + it.Name + " " + it.Author + " " + it.Summary + " " + strings.Join(it.Tags, " "))
			if !strings.Contains(hay, qf) {
				continue
			}
		}
		if len(it.DefaultScopes) == 0 {
			it.DefaultScopes = defaultScopesForWorkshopKind(lk)
		}
		isInst := installedWS[it.ID]
		if !isInst && it.PackID != "" && installedPacks[it.PackID] {
			isInst = true
		}
		if !isInst && it.WallpaperID != "" && installedWPs[it.WallpaperID] {
			isInst = true
		}
		if !isInst && it.MascotID != "" && installedMascots[it.MascotID] {
			isInst = true
		}
		it.Installed = isInst
		out = append(out, it)
	}
	return out
}

func extractDIYFromWorkshopItem(item WorkshopItemDTO, current SkinDIYConfig) (SkinDIYConfig, string) {
	next := current
	if item.DIY != nil {
		if rawDIY, err := json.Marshal(item.DIY); err == nil {
			_ = json.Unmarshal(rawDIY, &next)
		}
	} else if len(item.Payload) > 0 {
		// 兼容 payload 内部嵌套 diy / profile.diy / terminalUX 或直接平铺 DIY / splash / sound / prompt 字段
		if subDIYRaw, err := json.Marshal(item.Payload["diy"]); err == nil && string(subDIYRaw) != "null" && len(subDIYRaw) > 2 {
			_ = json.Unmarshal(subDIYRaw, &next)
		} else if profMap, ok := item.Payload["profile"].(map[string]any); ok && len(profMap) > 0 {
			if pDIYRaw, err := json.Marshal(profMap["diy"]); err == nil && string(pDIYRaw) != "null" && len(pDIYRaw) > 2 {
				_ = json.Unmarshal(pDIYRaw, &next)
			}
			if tuxRaw, err := json.Marshal(profMap["terminalUX"]); err == nil && string(tuxRaw) != "null" && len(tuxRaw) > 2 {
				_ = json.Unmarshal(tuxRaw, &next)
			}
			if thmMap, okT := profMap["theme"].(map[string]any); okT {
				if ap, _ := thmMap["activePack"].(string); strings.TrimSpace(ap) != "" {
					next.PackID = strings.TrimSpace(ap)
				}
			}
		} else if fullRaw, err := json.Marshal(item.Payload); err == nil {
			_ = json.Unmarshal(fullRaw, &next)
		}
	}
	switch strings.ToLower(strings.TrimSpace(item.Kind)) {
	case "splash":
		next.SplashEnabled = true
		if next.SplashTitle == "" && item.Name != "" {
			next.SplashTitle = item.Name
		}
	case "sound":
		next.SoundEnabled = true
		if next.SoundPack == "" || next.SoundPack == "off" {
			next.SoundPack = "mechanical"
		}
	case "prompt":
		if next.PromptEngine == "" || next.PromptEngine == "off" {
			next.PromptEngine = "starship"
		}
	}

	// 兼容创意工坊标准 theme 作品（theme.vars / theme.customCss / theme.mode）
	if len(item.Theme) > 0 {
		if cssStr, ok := item.Theme["customCss"].(string); ok && strings.TrimSpace(cssStr) != "" && next.CustomCSS == "" {
			next.CustomCSS = cssStr
		}
		if varsMap, ok := item.Theme["vars"].(map[string]any); ok && len(varsMap) > 0 {
			getStr := func(k string) string {
				v, _ := varsMap[k].(string)
				return SanitizeSkinHexColor(v)
			}
			pal := &skinDIYPaletteOverride{
				Background: getStr("--background"),
				Surface:    getStr("--sidebar"),
				Card:       getStr("--card"),
				Foreground: getStr("--foreground"),
				Accent:     FirstNonEmptyStr(getStr("--primary"), getStr("--accent")),
				Border:     getStr("--border"),
			}
			if pal.Background != "" || pal.Accent != "" || pal.Foreground != "" {
				next.Palette = pal
				if next.AccentOverride == "" && pal.Accent != "" {
					next.AccentOverride = pal.Accent
				}
			}
		}
	}

	next = NormalizeSkinDIYConfig(next)
	// 安全隔离：外部创意工坊作品严禁设置本机盘符/file: 路径或非白名单外链媒体，仅放行白名单 https:// 工坊地址
	if !strings.HasPrefix(strings.ToLower(next.WallpaperURL), "https://") || !IsAllowedWorkshopURL(next.WallpaperURL) {
		next.WallpaperURL = ""
	}
	if !strings.HasPrefix(strings.ToLower(next.SplashMediaURL), "https://") || !IsAllowedWorkshopURL(next.SplashMediaURL) {
		next.SplashMediaURL = ""
	}
	next.InstalledWorkshopID = strings.TrimSpace(item.ID)

	packID := next.PackID
	if _, ok := FindCraftSkinPack(packID); !ok {
		// 若作品直接以内置包名前缀命名（如 catppuccin-mocha-suite）或按深浅模式智能匹配基底包
		for _, p := range CraftSkinPacks {
			if strings.HasPrefix(strings.ToLower(item.ID), p.ID) {
				packID = p.ID
				break
			}
		}
		if _, ok2 := FindCraftSkinPack(packID); !ok2 {
			if strings.EqualFold(item.Mode, "dark") {
				packID = "obsidian"
			} else {
				packID = "liquid"
			}
		}
	}
	next.PackID = packID
	return next, packID
}

var (
	publishSecretTokenRe     = regexp.MustCompile(`(?i)\b(?:(?:sk|pak|uak|rk|pk|ak)[-_][A-Za-z0-9._-]{6,}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}|gh[pousr]_[A-Za-z0-9_]{10,}|github_pat_[A-Za-z0-9_]{12,}|AIza[0-9A-Za-z_-]{16,}|AKIA[0-9A-Z]{12,}|xox[baprs]-[A-Za-z0-9-]{10,}|hf_[A-Za-z0-9]{16,}|Bearer\s+[A-Za-z0-9._~+/=-]{6,})`)
	publishGenericAuthURIRe  = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^/\s"@]*:[^/\s"@]+@`)
	publishPEMPrivateKeyRe   = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	publishSensitiveKVJSONRe = regexp.MustCompile(`(?i)"[^"]*(?:api[_-]?key|auth[_-]?token|access[_-]?token|refresh[_-]?token|session[_-]?token|client[_-]?secret|secret|password|passwd|private[_-]?key|cookie|authorization|bearer|jwt|credential|uak|pak)"\s*:\s*"[^"]+"`)
	publishProfileKeyNameRe  = regexp.MustCompile(`(?i)(?:^|[_-])(?:api[_-]?key|access[_-]?token|refresh[_-]?token|auth[_-]?token|secret|passwd|password|private[_-]?key|cookie|authorization|bearer|session[_-]?token|jwt|credential|client[_-]?secret|uak|pak)(?:$|[_-])`)
	publishEnvSecretKeyRe    = regexp.MustCompile(`(?i)(?:key|token|secret|pass|auth|cookie|bearer|jwt|credential|uak|pak)`)
	publishWinAbsPathRe      = regexp.MustCompile(`[A-Za-z]:\\[\\\S]+`)
	publishUnixHomeRe        = regexp.MustCompile(`(?:/Users/|/home/)[A-Za-z0-9._-]+(?:/[^\s"';)]*)?`)
)

func containsWorkshopProfileSecretLeak(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	if publishSecretTokenRe.Match(raw) || publishGenericAuthURIRe.Match(raw) || publishPEMPrivateKeyRe.Match(raw) || publishSensitiveKVJSONRe.Match(raw) {
		return true
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return false
	}
	var walk func(v any, inEnvLike bool, depth int) bool
	walk = func(v any, inEnvLike bool, depth int) bool {
		if depth > 16 || v == nil {
			return false
		}
		switch node := v.(type) {
		case string:
			b := []byte(node)
			return publishSecretTokenRe.Match(b) || publishGenericAuthURIRe.Match(b) || publishPEMPrivateKeyRe.Match(b)
		case []any:
			for _, item := range node {
				if walk(item, inEnvLike, depth+1) {
					return true
				}
			}
		case map[string]any:
			for k, sub := range node {
				kLow := strings.ToLower(strings.TrimSpace(k))
				nonEmpty := false
				switch sv := sub.(type) {
				case string:
					st := strings.TrimSpace(sv)
					nonEmpty = st != "" && !strings.EqualFold(st, "<REDACTED>") && !strings.EqualFold(st, "[REDACTED]")
				case float64, bool:
					nonEmpty = true
				case map[string]any:
					nonEmpty = len(sv) > 0
				case []any:
					nonEmpty = len(sv) > 0
				}
				if nonEmpty && kLow != "envkeys" && kLow != "requiredenvkeys" {
					if publishProfileKeyNameRe.MatchString(k) || (inEnvLike && publishEnvSecretKeyRe.MatchString(k)) {
						return true
					}
					// env / headers / secrets 容器内禁止携带任何非空明文字符串值
					if inEnvLike {
						if sVal, okS := sub.(string); okS && strings.TrimSpace(sVal) != "" && !strings.EqualFold(strings.TrimSpace(sVal), "<REDACTED>") {
							return true
						}
					}
				}
				nextEnvLike := inEnvLike || kLow == "env" || kLow == "headers" || kLow == "secrets"
				if walk(sub, nextEnvLike, depth+1) {
					return true
				}
			}
		}
		return false
	}
	return walk(parsed, false, 0)
}

func scrubWorkshopPublishString(s string) string {
	s = publishSecretTokenRe.ReplaceAllString(s, "[REDACTED]")
	s = publishGenericAuthURIRe.ReplaceAllString(s, "[REDACTED]@")
	s = publishPEMPrivateKeyRe.ReplaceAllString(s, "[REDACTED]")
	s = publishWinAbsPathRe.ReplaceAllString(s, "")
	s = publishUnixHomeRe.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}
