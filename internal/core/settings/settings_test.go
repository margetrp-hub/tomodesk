package settings

import "testing"

func TestCloneSettingsIsolation(t *testing.T) {
	orig := Settings{
		Keys:          []KeyEntry{{ID: "k1", ClaudeSlots: map[string]string{"opus": "claude-opus-4-6"}}},
		PlatformOrder: []string{"claude", "codex"},
		PlatformKeys:  map[string]string{"claude": "k1"},
	}
	cp := CloneSettings(orig)
	cp.Keys[0].ClaudeSlots["opus"] = "mutated"
	cp.PlatformKeys["claude"] = "mutated"
	cp.PlatformOrder[0] = "mutated"

	if orig.Keys[0].ClaudeSlots["opus"] != "claude-opus-4-6" || orig.PlatformKeys["claude"] != "k1" || orig.PlatformOrder[0] != "claude" {
		t.Fatal("CloneSettings failed to isolate nested collections")
	}
}
