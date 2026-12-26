package skins

import (
	"testing"
)

func TestBuiltInSkinPacksAndSanitizers(t *testing.T) {
	if len(CraftSkinPacks) < 10 {
		t.Fatalf("expected >=10 builtin skin packs, got %d", len(CraftSkinPacks))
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
