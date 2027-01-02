package skins

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---------- 12. 导出的 HTTP 接口与 CLI 命令入口 ----------

func HandleSkinsState(w http.ResponseWriter, r *http.Request) {
	SkinMu.Lock()
	resp := buildSkinsStateMap()
	SkinMu.Unlock()
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func HandleSkinsApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PackID          string    `json:"packId"`
		SuiteID         string    `json:"suiteId"`
		Targets         *[]string `json:"targets"`
		Scopes          []string  `json:"scopes"`
		IncludeElectron bool      `json:"includeElectron"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body.Targets != nil && len(*body.Targets) == 0 {
		SkinMu.Lock()
		stateSnap := buildSkinsStateMap()
		SkinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      false,
			"error":   "请至少勾选 1 个要下发的目标客户端",
			"errors":  []string{"请至少勾选 1 个要下发的目标客户端"},
			"applied": []string{},
			"skipped": []string{},
			"state":   stateSnap,
		})
		return
	}
	var rawTargets []string
	if body.Targets != nil {
		rawTargets = *body.Targets
	}
	resp, code := executeSkinsApplyWithScopes(body.PackID, body.SuiteID, rawTargets, body.IncludeElectron, body.Scopes)
	w.Header().Set("content-type", "application/json")
	if code != http.StatusOK {
		w.WriteHeader(code)
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func HandleSkinsRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Targets *[]string `json:"targets"`
		Scopes  []string  `json:"scopes"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body.Targets != nil && len(*body.Targets) == 0 {
		SkinMu.Lock()
		stateSnap := buildSkinsStateMap()
		SkinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":       false,
			"error":    "请至少勾选 1 个要还原的目标客户端",
			"errors":   []string{"请至少勾选 1 个要还原的目标客户端"},
			"restored": []string{},
			"state":    stateSnap,
		})
		return
	}
	var rawTargets []string
	if body.Targets != nil {
		rawTargets = *body.Targets
	}
	resp := executeSkinsRestoreWithScopes(rawTargets, body.Scopes)
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func HandleSkinsDIYGet(w http.ResponseWriter, r *http.Request) {
	SkinMu.Lock()
	diy := LoadSkinDIYConfig()
	SkinMu.Unlock()
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":                true,
		"diy":               diy,
		"suites":            BuiltinCraftSuites(),
		"wallpapers":        BuiltinWallpaperPresets(),
		"statuslinePreview": renderSkinStatuslinePreview(diy),
		"options": map[string]any{
			"fonts":             recommendedDIYFonts,
			"wallpaperPresets":  BuiltinWallpaperPresets(),
			"wallpaperFits":     skinAllowedWallpaperFits,
			"chatColumnStyles":  skinAllowedChatColumnStyles,
			"cursorShapes":      skinAllowedCursorShapes,
			"scopes":            skinCanonicalScopes,
			"statuslineStyles":  allowedStatuslineStyles,
			"statuslineThemes":  allowedStatuslineThemes,
			"statuslineModules": allowedStatuslineMods,
			"splashPresets":     allowedSplashPresets,
			"splashHeroes":      skinAllowedSplashHeroes,
			"squadRoster":       skinAllowedSquadHeroIDs,
			"squadHeroes":       squadHeroCatalog,
			"soundPacks":        skinAllowedSoundPacks,
			"soundEvents":       skinAllowedSoundEvents,
			"cliBannerStyles":   skinAllowedCliBannerStyles,
			"promptEngines":     skinAllowedPromptEngines,
			"mascotSizes":       skinAllowedMascotSizes,
			"mascotMembers":     skinAllowedSquadHeroIDs,
			"customMascots":     loadCustomMascotsFromAntigravity(),
			"workshopKinds":     skinAllowedWorkshopKinds,
		},
	})
}

func HandleSkinsDIYApply(w http.ResponseWriter, r *http.Request) {
	rawBody, _ := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))

	SkinMu.Lock()
	defer SkinMu.Unlock()

	curDIY := LoadSkinDIYConfig()
	var env struct {
		DIYRaw          json.RawMessage `json:"diy"`
		PackID          string          `json:"packId"`
		SuiteID         string          `json:"suiteId"`
		Targets         *[]string       `json:"targets"`
		Scopes          []string        `json:"scopes"`
		IncludeElectron *bool           `json:"includeElectron"`
		ApplyNow        *bool           `json:"applyNow"`
		Reset           bool            `json:"reset"`
	}
	_ = json.Unmarshal(rawBody, &env)

	applyNow := !env.Reset
	if env.ApplyNow != nil {
		applyNow = *env.ApplyNow
	}
	if applyNow && env.Targets != nil && len(*env.Targets) == 0 {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      false,
			"error":   "请至少勾选 1 个要下发的目标客户端",
			"errors":  []string{"请至少勾选 1 个要下发的目标客户端"},
			"applied": []string{},
			"skipped": []string{},
			"state":   buildSkinsStateMap(),
		})
		return
	}

	scopes := ParseSkinScopes(env.Scopes)
	hasExplicitScopes := len(env.Scopes) > 0

	var candidateDIY SkinDIYConfig
	if env.Reset {
		candidateDIY = DefaultSkinDIYConfig()
	} else if env.SuiteID != "" {
		if suite, okS := findCraftSuite(env.SuiteID); okS {
			candidateDIY = suiteToDIYConfig(suite, curDIY)
		} else {
			candidateDIY = curDIY
		}
		if len(env.DIYRaw) > 0 && string(env.DIYRaw) != "null" {
			_ = json.Unmarshal(env.DIYRaw, &candidateDIY)
		}
	} else if len(env.DIYRaw) > 0 && string(env.DIYRaw) != "null" {
		candidateDIY = curDIY
		_ = json.Unmarshal(env.DIYRaw, &candidateDIY)
	} else {
		// 支持前端直接平铺传 DIY 字段，未传字段沿用当前已存配置
		candidateDIY = curDIY
		_ = json.Unmarshal(rawBody, &candidateDIY)
	}
	if strings.TrimSpace(env.PackID) != "" {
		candidateDIY.PackID = strings.TrimSpace(env.PackID)
	}

	// 显式提交 mascotEnabled 但未提交 petType 时，同步 petType，避免继承的
	// petType=3d 在 Normalize 中把显式关闭的看板娘重新打开（反之亦然）。
	if enabled, present, petTypePresent := rawJSONMascotEnabledOverride(rawBody); present && !petTypePresent && !env.Reset {
		if !enabled {
			candidateDIY.PetType = "off"
		} else if candidateDIY.PetType == "off" || candidateDIY.PetType == "" {
			candidateDIY.PetType = "3d"
		}
	}

	hasMascotKeys := rawJSONHasAnyMascotKey(rawBody)
	var nextDIY SkinDIYConfig
	if env.Reset || !hasExplicitScopes {
		nextDIY = candidateDIY
	} else {
		nextDIY = mergeDIYByScopes(curDIY, candidateDIY, scopes)
		if hasMascotKeys {
			nextDIY.MascotEnabled = candidateDIY.MascotEnabled
			nextDIY.MascotMember = candidateDIY.MascotMember
			nextDIY.MascotQuickSwitch = candidateDIY.MascotQuickSwitch
			nextDIY.MascotHoverBar = candidateDIY.MascotHoverBar
			nextDIY.MascotBubble = candidateDIY.MascotBubble
			nextDIY.MascotSize = candidateDIY.MascotSize
			nextDIY.PetType = candidateDIY.PetType
			nextDIY.CodexPetID = candidateDIY.CodexPetID
			nextDIY.PixelPetPluginID = candidateDIY.PixelPetPluginID
			nextDIY.DesktopOverlay = candidateDIY.DesktopOverlay
			nextDIY = NormalizeSkinDIYConfig(nextDIY)
		}
	}

	savedDIY, err := SaveSkinDIYConfig(nextDIY)
	if err != nil {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error(), "errors": []string{err.Error()}})
		return
	}
	if env.Reset || scopes.Splash {
		if savedDIY.CLIBannerEnabled {
			bannerText := fmt.Sprintf("✦ %s · OHLAO Multi-Terminal Studio (%s)\n", savedDIY.SplashTitle, FirstNonEmptyStr(savedDIY.PackID, "craft"))
			_ = fsutil.AtomicWriteFile(filepath.Join(SkinDataRootDir(), "cli-banner.txt"), []byte(bannerText), 0o600)
		} else {
			_ = os.Remove(filepath.Join(SkinDataRootDir(), "cli-banner.txt"))
		}
	}

	applied := []string{}
	skipped := []string{}
	errs := []string{}
	st := LoadSkinPersistedState()
	incElec := st.IncludeElectron
	if env.IncludeElectron != nil {
		incElec = *env.IncludeElectron
	}
	targetPack := FirstNonEmptyStr(env.PackID, savedDIY.PackID, st.ActivePack, "liquid")
	if env.Reset || (scopes.Terminal && savedDIY.PromptEngine == "off") {
		mf := LoadSkinBackupManifest()
		cleanedAny := false
		for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
			if _, has := mf.Records[pe]; has {
				if did, _ := restoreSkinSingleTarget(pe, &mf); did {
					cleanedAny = true
					delete(st.AppliedTargets, pe)
				}
			}
		}
		if cleanedAny {
			_ = saveSkinBackupManifest(mf)
			_ = saveSkinPersistedState(st)
		}
	}
	if applyNow {
		if _, ok := FindCraftSkinPack(targetPack); !ok {
			targetPack = "liquid"
		}
		var targetsForApply []string
		if env.Targets != nil {
			targetsForApply = append([]string(nil), (*env.Targets)...)
		}
		applyRes, _ := executeSkinsApplyWithScopesLocked(targetPack, env.SuiteID, targetsForApply, incElec, savedDIY, scopes)
		if a, ok := applyRes["applied"].([]string); ok {
			applied = a
		}
		if s, ok := applyRes["skipped"].([]string); ok {
			skipped = s
		}
		if e, ok := applyRes["errors"].([]string); ok {
			errs = e
		}
	}
	// 当请求显式提交了看板娘设置且本轮尚未通过 scopes.All 对 antigravity 写入看板娘字段时，立即将 6 项看板娘偏好写入 user/config.json 并对齐时间戳
	if !env.Reset && hasMascotKeys {
		agAppliedInList := false
		for _, a := range applied {
			if a == "antigravity" {
				agAppliedInList = true
				break
			}
		}
		agMascotAlreadySynced := applyNow && scopes.All && agAppliedInList
		if !agMascotAlreadySynced && (env.Targets == nil || sliceHasNormalizedTarget(*env.Targets, "antigravity")) {
			if merr := syncMascotPrefsToAntigravityLocked(savedDIY); merr != nil {
				errs = append(errs, "antigravity mascot: "+merr.Error())
			} else if !agAppliedInList {
				applied = append(applied, "antigravity")
			}
		}
		if refreshed, rerr := SaveSkinDIYConfig(savedDIY); rerr == nil {
			savedDIY = refreshed
		}
	} else {
		for _, a := range applied {
			if a == "antigravity" {
				if refreshed, rerr := SaveSkinDIYConfig(savedDIY); rerr == nil {
					savedDIY = refreshed
				}
				break
			}
		}
	}

	agPresetLabel := ""
	for _, a := range applied {
		if a == "antigravity" {
			if p, ok := FindCraftSkinPack(targetPack); ok {
				agPresetLabel = "OHLAO Craft · " + p.Name
			}
			break
		}
	}
	if deps.SyncPetOverlayWithDIY != nil {
		go deps.SyncPetOverlayWithDIY(savedDIY)
	}
	// 仅更新桌宠配置（scopes=["mascot"] 且 applyNow=false）时跳过耗时的 12 端全盘状态扫描，
	// 让角色/尺寸/气泡切换延迟从 ~950ms 降至 <10ms（前端 diyStore.ts 已原生兼容仅返回 diy）。
	isFastMascotOnly := !applyNow && !env.Reset && hasExplicitScopes &&
		len(env.Scopes) == 1 && strings.EqualFold(strings.TrimSpace(env.Scopes[0]), "mascot")
	resp := map[string]any{
		"ok":                len(errs) == 0,
		"diy":               savedDIY,
		"scopes":            scopes.List,
		"statuslinePreview": renderSkinStatuslinePreview(savedDIY),
		"applied":           applied,
		"skipped":           skipped,
		"receipt":           BuildSkinApplyReceipt(applied, skipped, agPresetLabel, false),
		"errors":            errs,
	}
	if !isFastMascotOnly {
		resp["state"] = buildSkinsStateMap()
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func sliceHasNormalizedTarget(list []string, want string) bool {
	for _, x := range list {
		n := normalizeSkinTargetID(x)
		if n == want || n == "all" {
			return true
		}
	}
	return false
}

func HandleWorkshopItems(w http.ResponseWriter, r *http.Request) {
	appParam := r.URL.Query().Get("app")
	kind := r.URL.Query().Get("kind")
	q := r.URL.Query().Get("q")
	includeCatalog := r.URL.Query().Get("includeCatalog") == "1" || strings.EqualFold(appParam, "pet") || strings.EqualFold(appParam, "all")
	items, source, offline := fetchWorkshopCatalogItems(appParam, kind, q, includeCatalog)

	SkinMu.Lock()
	diy := LoadSkinDIYConfig()
	st := LoadSkinPersistedState()
	SkinMu.Unlock()

	installedIDs := append([]string(nil), st.InstalledWorkshopIDs...)
	if diy.InstalledWorkshopID != "" {
		installedIDs = AppendUniqueString(installedIDs, diy.InstalledWorkshopID)
	}
	if installedIDs == nil {
		installedIDs = []string{}
	}

	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":              true,
		"source":          source,
		"offlineFallback": offline,
		"installedId":     diy.InstalledWorkshopID,
		"installedIds":    installedIDs,
		"count":           len(items),
		"items":           items,
	})
}

func HandleWorkshopInstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID              string           `json:"id"`
		Item            *WorkshopItemDTO `json:"item"`
		Targets         *[]string        `json:"targets"`
		Scopes          []string         `json:"scopes"`
		IncludeElectron *bool            `json:"includeElectron"`
		ApplyNow        *bool            `json:"applyNow"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 2*1024*1024)).Decode(&body)
	}
	wantApply := body.ApplyNow == nil || *body.ApplyNow

	// Fast-path: modular catalog extensions (theme-pack:*, wallpaper-pack:*, mascot-pack:*)
	trimID := strings.TrimSpace(body.ID)
	if strings.HasPrefix(trimID, "theme-pack:") {
		packID := strings.TrimPrefix(trimID, "theme-pack:")
		pk, ok := FindCraftSkinPack(packID)
		if !ok {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到配色主题: " + packID})
			return
		}
		SkinMu.Lock()
		st := LoadSkinPersistedState()
		st.InstalledSkinPackIDs = AppendUniqueString(st.InstalledSkinPackIDs, pk.ID)
		st.InstalledWorkshopIDs = AppendUniqueString(st.InstalledWorkshopIDs, "theme-pack:"+pk.ID)
		_ = saveSkinPersistedState(st)
		var applyRes map[string]any
		diy := LoadSkinDIYConfig()
		if wantApply {
			diy.PackID = pk.ID
			diy, _ = SaveSkinDIYConfig(diy)
			var tgs []string
			if body.Targets != nil {
				tgs = append([]string(nil), (*body.Targets)...)
			}
			applyRes, _ = executeSkinsApplyWithScopesLocked(pk.ID, "", tgs, st.IncludeElectron, diy, ParseSkinScopes([]string{"theme"}))
		}
		snap := buildSkinsStateMap()
		SkinMu.Unlock()
		host.EmitLog(fmt.Sprintf("已从工坊安装配色主题「%s」", pk.Name), "ok")
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":          true,
			"installedId": "theme-pack:" + pk.ID,
			"packId":      pk.ID,
			"applied":     applyRes["applied"],
			"diy":         diy,
			"state":       snap,
		})
		return
	}

	if strings.HasPrefix(trimID, "wallpaper-pack:") {
		wpID := strings.TrimPrefix(trimID, "wallpaper-pack:")
		wp, ok := findWallpaperPreset(wpID)
		if !ok {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到壁纸: " + wpID})
			return
		}
		SkinMu.Lock()
		st := LoadSkinPersistedState()
		st.InstalledWallpaperIDs = AppendUniqueString(st.InstalledWallpaperIDs, wp.ID)
		st.InstalledWorkshopIDs = AppendUniqueString(st.InstalledWorkshopIDs, "wallpaper-pack:"+wp.ID)
		_ = saveSkinPersistedState(st)
		diy := LoadSkinDIYConfig()
		var applyRes map[string]any
		if wantApply {
			diy.WallpaperPreset = wp.ID
			diy.WallpaperURL = ""
			diy, _ = SaveSkinDIYConfig(diy)
			var tgs []string
			if body.Targets != nil {
				tgs = append([]string(nil), (*body.Targets)...)
			}
			applyRes, _ = executeSkinsApplyWithScopesLocked(FirstNonEmptyStr(diy.PackID, wp.PackID), "", tgs, st.IncludeElectron, diy, ParseSkinScopes([]string{"wallpaper"}))
		}
		snap := buildSkinsStateMap()
		SkinMu.Unlock()
		host.EmitLog(fmt.Sprintf("已从工坊安装壁纸「%s」", wp.Name), "ok")
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":          true,
			"installedId": "wallpaper-pack:" + wp.ID,
			"wallpaperId": wp.ID,
			"applied":     applyRes["applied"],
			"diy":         diy,
			"state":       snap,
		})
		return
	}

	if strings.HasPrefix(trimID, "mascot-pack:") {
		memberID := strings.TrimPrefix(trimID, "mascot-pack:")
		meta, ok := FindWorkshopMascotMeta(memberID)
		if !ok && !IsCoreBuiltinMascot(memberID) {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到桌宠角色: " + memberID})
			return
		}
		SkinMu.Lock()
		st := LoadSkinPersistedState()
		st.InstalledMascotIDs = AppendUniqueString(st.InstalledMascotIDs, memberID)
		st.InstalledWorkshopIDs = AppendUniqueString(st.InstalledWorkshopIDs, "mascot-pack:"+memberID)
		_ = saveSkinPersistedState(st)
		diy := LoadSkinDIYConfig()
		if wantApply {
			diy.PetType = "3d"
			diy.MascotEnabled = true
			diy.MascotMember = memberID
			diy.ComposerPetDisabled = true
			diy.PixelPetPluginID = ""
			diy, _ = SaveSkinDIYConfig(diy)
		}
		snap := buildSkinsStateMap()
		SkinMu.Unlock()
		if wantApply && deps.SyncPetOverlayWithDIY != nil {
			deps.SyncPetOverlayWithDIY(diy)
		}
		name := meta.Name
		if name == "" {
			name = memberID
		}
		host.EmitLog(fmt.Sprintf("已从工坊安装 3D 桌宠「%s」", name), "ok")
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":          true,
			"installedId": "mascot-pack:" + memberID,
			"mascotId":    memberID,
			"diy":         diy,
			"state":       snap,
		})
		return
	}

	if body.Targets != nil && len(*body.Targets) == 0 {
		SkinMu.Lock()
		stateSnap := buildSkinsStateMap()
		SkinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      false,
			"error":   "请至少勾选 1 个要下发的目标客户端",
			"errors":  []string{"请至少勾选 1 个要下发的目标客户端"},
			"applied": []string{},
			"skipped": []string{},
			"state":   stateSnap,
		})
		return
	}

	var chosen *WorkshopItemDTO
	if body.Item != nil && (body.Item.ID != "" || body.Item.Name != "") {
		c := *body.Item
		if c.ID == "" {
			c.ID = "workshop-custom"
		}
		chosen = &c
	} else {
		wantID := strings.TrimSpace(body.ID)
		if wantID == "" {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "errors": []string{"缺少工坊作品 id"}})
			return
		}
		// 1. 先尝试从白名单云端下载单品详情，失败则查索引及离线内置库
		origins, _ := getWorkshopOrigins()
		cli := newWorkshopSafeHTTPClient(5 * time.Second)
		for _, origin := range origins {
			dlURL := strings.TrimRight(origin, "/") + "/api/v1/items/" + neturl.PathEscape(wantID) + "/download"
			if !IsAllowedWorkshopURL(dlURL) {
				continue
			}
			resp, err := cli.Get(dlURL)
			if err != nil {
				continue
			}
			raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
			resp.Body.Close()
			if rerr == nil && resp.StatusCode == http.StatusOK {
				var it WorkshopItemDTO
				if json.Unmarshal(raw, &it) == nil && it.ID != "" {
					chosen = &it
					break
				}
			}
		}
		if chosen == nil {
			items, _, _ := fetchWorkshopItemsOnline("all", "")
			for i := range items {
				if items[i].ID == wantID {
					chosen = &items[i]
					break
				}
			}
		}
		if chosen == nil {
			for _, b := range BuiltinFeaturedWorkshopItems() {
				if b.ID == wantID {
					bCopy := b
					chosen = &bCopy
					break
				}
			}
		}
	}

	if chosen == nil {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "errors": []string{"未找到指定的创意工坊作品: " + body.ID}})
		return
	}

	SkinMu.Lock()
	defer SkinMu.Unlock()

	rawScopes := body.Scopes
	if len(rawScopes) == 0 && len(chosen.SelectedScopes) > 0 {
		rawScopes = chosen.SelectedScopes
	}
	if len(rawScopes) == 0 && len(chosen.DefaultScopes) > 0 {
		rawScopes = chosen.DefaultScopes
	}
	if len(rawScopes) == 0 {
		rawScopes = defaultScopesForWorkshopKind(chosen.Kind)
	}
	effScopes := ParseSkinScopes(rawScopes)

	curDIY := LoadSkinDIYConfig()
	candidateDIY, packID := extractDIYFromWorkshopItem(*chosen, curDIY)
	nextDIY := mergeDIYByScopes(curDIY, candidateDIY, effScopes)
	nextDIY.InstalledWorkshopID = strings.TrimSpace(chosen.ID)
	savedDIY, err := SaveSkinDIYConfig(nextDIY)
	if err != nil {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "errors": []string{err.Error()}})
		return
	}

	if effScopes.Splash && (savedDIY.CLIBannerEnabled || (savedDIY.CliBannerStyle != "" && savedDIY.CliBannerStyle != "none")) {
		bannerText := fmt.Sprintf("✦ %s · OHLAO Multi-Terminal Studio (%s)\n", savedDIY.SplashTitle, FirstNonEmptyStr(savedDIY.PackID, packID))
		_ = fsutil.AtomicWriteFile(filepath.Join(SkinDataRootDir(), "cli-banner.txt"), []byte(bannerText), 0o600)
	}
	st := LoadSkinPersistedState()
	incElec := st.IncludeElectron
	if body.IncludeElectron != nil {
		incElec = *body.IncludeElectron
	}
	var installTargets []string
	if body.Targets != nil {
		installTargets = append([]string(nil), (*body.Targets)...)
	} else if len(chosen.SelectedClients) > 0 {
		installTargets = append([]string(nil), chosen.SelectedClients...)
	}

	suiteID := ""
	if strings.EqualFold(chosen.Kind, "suite") {
		suiteID = chosen.ID
	}
	applyRes, _ := executeSkinsApplyWithScopesLocked(packID, suiteID, installTargets, incElec, savedDIY, effScopes)

	// 持久化记录该工坊作品已安装状态及其生效模块，供卡片 [一键卸载] 秒级回退
	st = LoadSkinPersistedState()
	st.InstalledWorkshopIDs = AppendUniqueString(st.InstalledWorkshopIDs, chosen.ID)
	if st.WorkshopItemScopes == nil {
		st.WorkshopItemScopes = map[string][]string{}
	}
	st.WorkshopItemScopes[chosen.ID] = effScopes.List
	_ = saveSkinPersistedState(st)

	host.EmitLog(fmt.Sprintf("已从创意工坊安装「%s」（%s）", FirstNonEmptyStr(chosen.Name, chosen.ID), strings.Join(effScopes.List, "+")), "ok")
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          applyRes["ok"],
		"installedId": chosen.ID,
		"packId":      packID,
		"scopes":      effScopes.List,
		"applied":     applyRes["applied"],
		"skipped":     applyRes["skipped"],
		"errors":      applyRes["errors"],
		"diy":         savedDIY,
		"state":       buildSkinsStateMap(),
	})
}

func HandleWorkshopPublish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title         string          `json:"title"`
		Name          string          `json:"name"`
		Author        string          `json:"author"`
		Summary       string          `json:"summary"`
		Kind          string          `json:"kind"`
		App           string          `json:"app"`
		PetType       string          `json:"petType"`
		Format        string          `json:"format"`
		SourceRepoURL string          `json:"sourceRepoUrl"`
		MediaBase64   string          `json:"mediaBase64"`
		MediaExt      string          `json:"mediaExt"`
		Targets       []string        `json:"targets"`
		Tags          []string        `json:"tags"`
		PackID        string          `json:"packId"`
		DIYRaw        json.RawMessage `json:"diy"`
		ProfileRaw    json.RawMessage `json:"profile"`
	}
	var rawBody []byte
	if r.Body != nil {
		// 对齐 apiSkinsDIYApply 的 8MB 上限（兼容 6MB Base64 自定义启动媒体与 JSON 封装开销）
		var rerr error
		rawBody, rerr = io.ReadAll(io.LimitReader(r.Body, 8*1024*1024+1))
		if rerr != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "读取投稿请求失败"})
			return
		}
		if len(rawBody) > 8*1024*1024 {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "投稿载荷超过 8MB 上限，请压缩启动媒体后重试"})
			return
		}
		if len(bytes.TrimSpace(rawBody)) > 0 {
			if jerr := json.Unmarshal(rawBody, &body); jerr != nil {
				w.Header().Set("content-type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "无效的 JSON 请求格式"})
				return
			}
		}
	}

	kind := strings.ToLower(strings.TrimSpace(body.Kind))
	switch kind {
	case "suite", "wallpaper", "splash", "terminal", "terminal-diy", "statusline-preset", "opencode-theme", "desktop-skin", "theme", "sound", "prompt", "profile", "bundle", "mascot", "pet-skin", "pet-motion", "font", "background":
	case "editor":
		kind = "font"
	case "statusline":
		kind = "statusline-preset"
	case "chat-column":
		kind = "suite"
	default:
		kind = "suite"
	}

	// profile 快照投稿执行严格二次密钥扫描门禁：一旦发现 sk- / JWT / 敏感键直接 400 阻断
	if kind == "profile" && (containsWorkshopProfileSecretLeak(rawBody) || containsWorkshopProfileSecretLeak(body.ProfileRaw)) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "安全门禁阻断：检测到 profile 载荷包含疑似明文密钥或敏感凭据"})
		return
	}
	if len(body.ProfileRaw) > 0 && containsWorkshopProfileSecretLeak(body.ProfileRaw) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "安全门禁阻断：检测到 profile 字段包含疑似明文密钥或敏感凭据"})
		return
	}

	title := scrubWorkshopPublishString(FirstNonEmptyStr(body.Title, body.Name))
	if title == "" {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请填写作品标题"})
		return
	}
	author := scrubWorkshopPublishString(FirstNonEmptyStr(body.Author, "OHLAO 社区创作者"))
	summary := scrubWorkshopPublishString(body.Summary)

	SkinMu.Lock()
	st := LoadSkinPersistedState()
	diy := LoadSkinDIYConfig()
	SkinMu.Unlock()

	// 优先合并前端请求实时传入的 diy 草稿与 packId，避免未点击保存即投稿时丢失当前表单修改
	if len(body.DIYRaw) > 0 && string(bytes.TrimSpace(body.DIYRaw)) != "null" {
		_ = json.Unmarshal(body.DIYRaw, &diy)
	}
	reqPackID := strings.TrimSpace(body.PackID)
	if reqPackID != "" {
		diy.PackID = reqPackID
	}
	diy = NormalizeSkinDIYConfig(diy)

	baseID := FirstNonEmptyStr(reqPackID, diy.PackID, st.ActivePack, "liquid")
	basePack, ok := FindCraftSkinPack(baseID)
	if !ok {
		basePack = CraftSkinPacks[0]
	}
	diy.PackID = basePack.ID
	effPack := effectivePackWithDIY(basePack, diy)

	// 严禁携带任何本机绝对路径或非白名单媒体路径
	pubDIY := diy
	pubDIY.InstalledWorkshopID = ""
	pubDIY.UpdatedAt = ""
	if !strings.HasPrefix(strings.ToLower(pubDIY.WallpaperURL), "https://") {
		pubDIY.WallpaperURL = ""
	}
	if !IsAllowedWorkshopURL(pubDIY.SplashMediaURL) {
		pubDIY.SplashMediaURL = ""
	}
	pubDIY.SplashMediaDataURL = ""
	pubDIY.SplashTitle = scrubWorkshopPublishString(pubDIY.SplashTitle)
	pubDIY.CustomCSS = scrubWorkshopPublishString(SanitizeSkinCustomCSS(pubDIY.CustomCSS))

	cleanTags := make([]string, 0, len(body.Tags)+2)
	for _, t := range body.Tags {
		ct := scrubWorkshopPublishString(t)
		if ct != "" && len(cleanTags) < 6 {
			cleanTags = append(cleanTags, ct)
		}
	}
	if len(cleanTags) == 0 {
		switch kind {
		case "sound":
			cleanTags = []string{"提示音效", effPack.Name}
		case "prompt":
			cleanTags = []string{"终端提示符", effPack.Name}
		case "profile":
			cleanTags = []string{"开发快照", effPack.Name}
		default:
			cleanTags = []string{"终端DIY", effPack.Name}
		}
	}

	payloadEnvelope := map[string]any{
		"diy": pubDIY,
	}
	if kind == "profile" {
		if len(body.ProfileRaw) > 0 && string(bytes.TrimSpace(body.ProfileRaw)) != "null" {
			var parsedProf map[string]any
			if json.Unmarshal(body.ProfileRaw, &parsedProf) == nil && len(parsedProf) > 0 {
				payloadEnvelope["profile"] = parsedProf
			}
		}
		if _, hasProf := payloadEnvelope["profile"]; !hasProf {
			payloadEnvelope["profile"] = map[string]any{
				"schema": "ohlao-profile-v1",
				"theme":  map[string]any{"activePack": effPack.ID, "includeElectron": false},
				"diy":    pubDIY,
			}
		}
	}

	vars := buildAntigravityThemeVars(effPack, pubDIY)
	submitApp := "ohlao-assistant"
	if kind == "mascot" || kind == "pet-skin" || kind == "pet-motion" {
		submitApp = "pet"
	}
	submitPayload := map[string]any{
		"app":           submitApp,
		"kind":          kind,
		"name":          title,
		"author":        author,
		"version":       "1.0.0",
		"mode":          effPack.Mode,
		"summary":       summary,
		"tags":          cleanTags,
		"swatches":      effPack.Swatches,
		"defaultScopes": defaultScopesForWorkshopKind(kind),
		"diy":           pubDIY,
		"payload":       payloadEnvelope,
		"theme": map[string]any{
			"mode":      effPack.Mode,
			"vars":      vars,
			"customCss": pubDIY.CustomCSS,
		},
	}
	if strings.TrimSpace(body.Format) != "" {
		submitPayload["format"] = strings.ToLower(strings.TrimSpace(body.Format))
	}
	if srcRepo := strings.TrimSpace(body.SourceRepoURL); strings.HasPrefix(strings.ToLower(srcRepo), "https://") {
		submitPayload["sourceRepoUrl"] = srcRepo
		submitPayload["sourceUrl"] = srcRepo
		submitPayload["attribution"] = true
	}
	if len(body.Targets) > 0 {
		submitPayload["supportedClients"] = body.Targets
	}
	if submitApp == "pet" {
		pt := strings.ToLower(strings.TrimSpace(body.PetType))
		if pt != "3d" && pt != "pixel" && pt != "live2d" {
			pt = "3d"
		}
		submitPayload["pet"] = map[string]any{
			"schema":    "ohlao-pet-v1",
			"name":      title,
			"petType":   pt,
			"roleTitle": FirstNonEmptyStr(summary, "社区桌宠角色"),
			"tagline":   FirstNonEmptyStr(summary, title),
			"accent":    effPack.Accent,
			"motions":   []string{"idle", "waking", "working", "cheer"},
		}
	}
	if mb := strings.TrimSpace(body.MediaBase64); mb != "" {
		submitPayload["mediaBase64"] = mb
		ext := strings.ToLower(strings.TrimSpace(body.MediaExt))
		if ext == "" {
			if comma := strings.IndexByte(mb, ','); comma > 0 {
				hdr := strings.ToLower(mb[:comma])
				switch {
				case strings.Contains(hdr, "image/png"):
					ext = ".png"
				case strings.Contains(hdr, "image/jpeg"), strings.Contains(hdr, "image/jpg"):
					ext = ".jpg"
				case strings.Contains(hdr, "image/webp"):
					ext = ".webp"
				case strings.Contains(hdr, "image/gif"):
					ext = ".gif"
				case strings.Contains(hdr, "video/mp4"):
					ext = ".mp4"
				case strings.Contains(hdr, "video/webm"):
					ext = ".webm"
				case strings.Contains(hdr, "application/zip"), strings.Contains(hdr, "octet-stream"):
					ext = ".agtheme"
				}
			}
		}
		if ext != "" {
			submitPayload["mediaExt"] = ext
		}
	} else if kind == "splash" && diy.SplashMediaDataURL != "" {
		if comma := strings.IndexByte(diy.SplashMediaDataURL, ','); comma > 0 {
			hdr := strings.ToLower(diy.SplashMediaDataURL[:comma])
			submitPayload["mediaBase64"] = diy.SplashMediaDataURL
			switch {
			case strings.Contains(hdr, "image/png"):
				submitPayload["mediaExt"] = ".png"
			case strings.Contains(hdr, "image/jpeg") || strings.Contains(hdr, "image/jpg"):
				submitPayload["mediaExt"] = ".jpg"
			case strings.Contains(hdr, "image/webp"):
				submitPayload["mediaExt"] = ".webp"
			case strings.Contains(hdr, "video/mp4"):
				submitPayload["mediaExt"] = ".mp4"
			case strings.Contains(hdr, "video/webm"):
				submitPayload["mediaExt"] = ".webm"
			}
		}
	}

	origins, _ := getWorkshopOrigins()
	cli := newWorkshopSafeHTTPClient(6 * time.Second)
	var lastErr string

	postOnce := func(origin string, payload map[string]any) (int, map[string]any, error) {
		submitURL := strings.TrimRight(origin, "/") + "/api/v1/submit"
		if !IsAllowedWorkshopURL(submitURL) {
			return 0, nil, fmt.Errorf("blocked workshop url: %s", submitURL)
		}
		rawBytes, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		req, err := http.NewRequest(http.MethodPost, submitURL, bytes.NewReader(rawBytes))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := cli.Do(req)
		if err != nil {
			return 0, nil, err
		}
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		resp.Body.Close()
		var parsed map[string]any
		_ = json.Unmarshal(respBytes, &parsed)
		return resp.StatusCode, parsed, nil
	}

	for _, origin := range origins {
		code, parsed, err := postOnce(origin, submitPayload)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		errCode, _ := parsed["error"].(string)
		// 仅当远端旧版节点明确返回 unsupported_kind 时才回退为 theme 信封，且严禁将 app 改为 shared 以防跨专区污染；
		// 凡 profile_contains_secret / invalid_media_signature 等业务或安全校验 400 一律原样返回阻断！
		if code == http.StatusBadRequest && strings.EqualFold(strings.TrimSpace(errCode), "unsupported_kind") && kind != "theme" {
			compatPayload := map[string]any{
				"app":      "ohlao-assistant",
				"kind":     "theme",
				"name":     title,
				"author":   author,
				"version":  "1.0.0",
				"mode":     effPack.Mode,
				"summary":  summary,
				"tags":     cleanTags,
				"swatches": effPack.Swatches,
				"theme":    submitPayload["theme"],
			}
			code, parsed, err = postOnce(origin, compatPayload)
			if err != nil {
				lastErr = err.Error()
				continue
			}
			errCode, _ = parsed["error"].(string)
		}
		if code >= 200 && code < 300 {
			idStr, _ := parsed["id"].(string)
			statusStr, _ := parsed["status"].(string)
			msgStr, _ := parsed["message"].(string)
			host.EmitLog("已提交 DIY 作品「"+title+"」至创意工坊", "ok")
			w.Header().Set("content-type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"id":      idStr,
				"status":  FirstNonEmptyStr(statusStr, "pending"),
				"message": FirstNonEmptyStr(msgStr, "投稿已提交至创意工坊，审核通过后展示"),
				"origin":  origin,
			})
			return
		}
		errDetail, _ := parsed["detail"].(string)
		errMsg, _ := parsed["message"].(string)
		resolvedErr := FirstNonEmptyStr(errDetail, errMsg, errCode, fmt.Sprintf("HTTP %d", code))
		// 4xx 客户端校验/安全拦截属于确定性拒绝，直接透传状态码与错误详情，不再盲试备用节点
		if code >= 400 && code < 500 {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(code)
			respMap := map[string]any{
				"ok":    false,
				"error": resolvedErr,
			}
			if errCode != "" {
				respMap["code"] = errCode
			}
			_ = json.NewEncoder(w).Encode(respMap)
			return
		}
		lastErr = resolvedErr
	}

	w.Header().Set("content-type", "application/json")
	w.WriteHeader(http.StatusBadGateway)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    false,
		"error": FirstNonEmptyStr(lastErr, "连接创意工坊服务器失败"),
	})
}

func CliSkin(args []string) int {
	host.LoadSettings()
	asJSON := false
	doList := false
	doRestore := false
	includeElectron := false
	var targets []string
	var scopes []string
	var packArg string

	addCSV := func(dst *[]string, val string) {
		for _, part := range strings.Split(val, ",") {
			if p := strings.TrimSpace(part); p != "" {
				*dst = append(*dst, p)
			}
		}
	}

	for i := 0; i < len(args); i++ {
		a := strings.TrimSpace(args[i])
		switch {
		case a == "--json":
			asJSON = true
		case a == "--list" || a == "-l" || a == "list":
			doList = true
		case a == "--restore" || a == "-r" || a == "restore" || a == "reset" || a == "remove" || a == "uninstall" || a == "--remove" || a == "--uninstall":
			doRestore = true
		case a == "--include-electron" || a == "--electron":
			includeElectron = true
		case a == "--target" || a == "--targets" || a == "-t":
			if i+1 < len(args) {
				i++
				addCSV(&targets, args[i])
			}
		case strings.HasPrefix(a, "--target="):
			addCSV(&targets, strings.TrimPrefix(a, "--target="))
		case strings.HasPrefix(a, "--targets="):
			addCSV(&targets, strings.TrimPrefix(a, "--targets="))
		case a == "--scope" || a == "--scopes" || a == "-s":
			if i+1 < len(args) {
				i++
				addCSV(&scopes, args[i])
			}
		case strings.HasPrefix(a, "--scope="):
			addCSV(&scopes, strings.TrimPrefix(a, "--scope="))
		case strings.HasPrefix(a, "--scopes="):
			addCSV(&scopes, strings.TrimPrefix(a, "--scopes="))
		case a == "--help" || a == "-h" || a == "help":
			fmt.Println(`用法:
  ohlao skin --list [--json]                                       列出主题套装、13 套配色库与客户端状态
  ohlao skin <packId|suiteId> [--scope all|wallpaper|splash]       按所选模块与目标客户端下发配置
  ohlao skin remove [--scope wallpaper|splash|all] [--target id]   一键卸载指定模块或完整还原原始外观`)
			return 0
		case a == "apply":
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(os.Stderr, "未知参数: %s\n", a)
				return 1
			}
			if packArg == "" {
				packArg = a
			}
		}
	}

	if len(args) == 0 || (doList && !doRestore && packArg == "") {
		SkinMu.Lock()
		st := buildSkinsStateMap()
		SkinMu.Unlock()
		if asJSON {
			b, _ := fsutil.MarshalJSONPrettyNoEscape(st)
			fmt.Println(string(b))
			return 0
		}
		active, _ := st["activePack"].(string)
		fmt.Println("OHLAO 外观与换肤中心 — 内置 13 套配色库 (Craft 原创 + 开源经典):")
		for _, p := range CraftSkinPacks {
			mark := " "
			if p.ID == active {
				mark = "*"
			}
			modeLabel := "浅色"
			if p.Mode == "dark" {
				modeLabel = "深色"
			}
			catLabel := "Craft"
			if p.Category == "opensource" {
				catLabel = "开源 "
			}
			fmt.Printf("  %s %-18s [%s/%s] %s — %s (主色 %s / 背景 %s)\n",
				mark, p.ID, catLabel, modeLabel, p.Name, p.Subtitle, p.Accent, p.Background)
		}
		fmt.Println("\n目标客户端检测:")
		if tlist, ok := st["targets"].([]skinTargetStatus); ok {
			for _, t := range tlist {
				inst := "未装"
				if t.Installed {
					inst = "已装"
				}
				layerLabel := "原生层"
				if t.Layer == "electron" {
					layerLabel = "桌面壳"
				}
				cur := FirstNonEmptyStr(t.CurrentTheme, "默认")
				fmt.Printf("  %-22s [%s/%s] 当前=%-24s %s\n", t.Name+" ("+t.ID+")", inst, layerLabel, cur, t.Note)
			}
		}
		return 0
	}

	if doRestore {
		res := executeSkinsRestoreWithScopes(targets, scopes)
		if asJSON {
			b, _ := fsutil.MarshalJSONPrettyNoEscape(res)
			fmt.Println(string(b))
		} else {
			restored, _ := res["restored"].([]string)
			errs, _ := res["errors"].([]string)
			if len(restored) > 0 {
				fmt.Printf("已无损还原: %s\n", strings.Join(restored, ", "))
			} else {
				fmt.Println("无需还原（当前未检测到匹配模块的换肤改动）")
			}
			for _, e := range errs {
				fmt.Fprintf(os.Stderr, "错误: %s\n", e)
			}
		}
		if ok, _ := res["ok"].(bool); !ok {
			return 1
		}
		return 0
	}

	res, code := executeSkinsApplyWithScopes(packArg, "", targets, includeElectron, scopes)
	if asJSON {
		b, _ := fsutil.MarshalJSONPrettyNoEscape(res)
		fmt.Println(string(b))
	} else {
		applied, _ := res["applied"].([]string)
		skipped, _ := res["skipped"].([]string)
		errs, _ := res["errors"].([]string)
		if code == http.StatusOK {
			fmt.Printf("已应用外观 [%s] -> 生效: %s\n", packArg, FirstNonEmptyStr(strings.Join(applied, ", "), "无"))
			if len(skipped) > 0 {
				fmt.Printf("已跳过: %s\n", strings.Join(skipped, "; "))
			}
		}
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "错误: %s\n", e)
		}
	}
	if ok, _ := res["ok"].(bool); !ok || code != http.StatusOK {
		return 1
	}
	return 0
}
