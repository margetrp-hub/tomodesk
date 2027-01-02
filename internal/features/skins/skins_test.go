package skins

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ohlao/tomodesk/internal/core/appctx"
)

func TestBuiltInSkinPacksAndSanitizers(t *testing.T) {
	if len(CraftSkinPacks) < 10 {
		t.Fatalf("expected >=10 builtin skin packs, got %d", len(CraftSkinPacks))
	}
	if len(CoreBuiltinSkinPackIDs) != 4 {
		t.Fatalf("expected 4 curated core skin packs, got %d", len(CoreBuiltinSkinPackIDs))
	}
	if len(CoreBuiltinMascotIDs) != 2 {
		t.Fatalf("expected 2 curated core mascots, got %d", len(CoreBuiltinMascotIDs))
	}
	first := CraftSkinPacks[0]
	if p, ok := FindCraftSkinPack(first.ID); !ok || p.ID != first.ID {
		t.Fatalf("FindCraftSkinPack(%s) failed: %+v %v", first.ID, p, ok)
	}
	if got := SanitizeSkinHexColor("#38bdf8"); got != "#38BDF8" {
		t.Fatalf("SanitizeSkinHexColor failed: %q", got)
	}
	if got := SanitizeSkinHexColor("javascript:alert(1)"); got != "" {
		t.Fatalf("expected invalid hex rejected, got %q", got)
	}
	if got := SanitizeAGPluginID("My_Theme.v1"); got == "" {
		t.Fatalf("expected valid ag plugin id")
	}
}

func TestNormalizeSkinDIYConfigDefaults(t *testing.T) {
	d := NormalizeSkinDIYConfig(SkinDIYConfig{})
	if d.MascotMember == "" {
		t.Fatalf("expected default mascot member")
	}
}

func TestWorkshopModularInstallUninstallLifecycle(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("APPDATA", tmp)
	t.Setenv("LOCALAPPDATA", tmp)
	prevHost := host
	Configure(&appctx.Host{
		AppDataDir:            func() string { return tmp },
		HomeDir:               func() string { return tmp },
		AppName:               func() string { return "TomoDeskTest" },
		EmitLog:               func(string, string) {},
		DefaultWorkshopOrigin: func() string { return "https://craft.ohlaoai.com" },
		ResolveAGDir:          func() string { return "" },
		ThemeInstalled:        func() bool { return false },
	}, Deps{})
	defer Configure(prevHost, Deps{})

	// 1. Extension catalog contains non-core themes, wallpapers, and mascots
	exts := CatalogExtensionWorkshopItems()
	var themes, wps, mascots int
	for _, it := range exts {
		switch {
		case strings.HasPrefix(it.ID, "theme-pack:"):
			themes++
		case strings.HasPrefix(it.ID, "wallpaper-pack:"):
			wps++
		case strings.HasPrefix(it.ID, "mascot-pack:"):
			mascots++
		}
	}
	if themes != len(CraftSkinPacks)-len(CoreBuiltinSkinPackIDs) || wps != len(officialWallpaperPresets)-len(CoreBuiltinWallpaperIDs) || mascots != 5 {
		t.Fatalf("unexpected extension catalog counts: themes=%d wps=%d mascots=%d", themes, wps, mascots)
	}

	// 2. Install & uninstall a Workshop theme pack without altering active clients
	recInst := httptest.NewRecorder()
	HandleWorkshopInstall(recInst, httptest.NewRequest(http.MethodPost, "/api/workshop/install", strings.NewReader(`{"id":"theme-pack:tokyo-night","applyNow":false}`)))
	if recInst.Code != http.StatusOK {
		t.Fatalf("install theme-pack failed: %d %s", recInst.Code, recInst.Body.String())
	}
	st := LoadSkinPersistedState()
	found := false
	for _, id := range st.InstalledSkinPackIDs {
		if id == "tokyo-night" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected tokyo-night in InstalledSkinPackIDs, got %v", st.InstalledSkinPackIDs)
	}

	recUninst := httptest.NewRecorder()
	HandleWorkshopUninstall(recUninst, httptest.NewRequest(http.MethodPost, "/api/workshop/uninstall", strings.NewReader(`{"id":"theme-pack:tokyo-night"}`)))
	if recUninst.Code != http.StatusOK {
		t.Fatalf("uninstall theme-pack failed: %d %s", recUninst.Code, recUninst.Body.String())
	}
	for _, id := range LoadSkinPersistedState().InstalledSkinPackIDs {
		if id == "tokyo-night" {
			t.Fatalf("tokyo-night should be removed after uninstall")
		}
	}

	// 3. Install & activate mascot-pack:cmei, then uninstall -> auto-fallback to core mascot
	recM := httptest.NewRecorder()
	HandleWorkshopInstall(recM, httptest.NewRequest(http.MethodPost, "/api/workshop/install", strings.NewReader(`{"id":"mascot-pack:cmei","applyNow":true}`)))
	if recM.Code != http.StatusOK {
		t.Fatalf("install mascot-pack failed: %d %s", recM.Code, recM.Body.String())
	}
	if LoadSkinDIYConfig().MascotMember != "cmei" {
		t.Fatalf("expected mascot switched to cmei, got %q", LoadSkinDIYConfig().MascotMember)
	}
	recMU := httptest.NewRecorder()
	HandleWorkshopUninstall(recMU, httptest.NewRequest(http.MethodPost, "/api/workshop/uninstall", strings.NewReader(`{"id":"mascot-pack:cmei"}`)))
	if recMU.Code != http.StatusOK {
		t.Fatalf("uninstall mascot-pack failed: %d %s", recMU.Code, recMU.Body.String())
	}
	var unResp map[string]any
	_ = json.Unmarshal(recMU.Body.Bytes(), &unResp)
	if LoadSkinDIYConfig().MascotMember != CoreBuiltinMascotIDs[0] {
		t.Fatalf("expected fallback mascot %q after uninstall, got %q", CoreBuiltinMascotIDs[0], LoadSkinDIYConfig().MascotMember)
	}
}
