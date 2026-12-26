package clients

import "testing"

func TestSanitizeOrder(t *testing.T) {
	known := map[string]string{"claude": "claude", "codex": "codex", "antigravity": "antigravity"}
	got := SanitizeOrder([]string{" Claude ", "codex", "claude", "unknown", "antigravity"}, func(id string) (string, bool) {
		v, ok := known[id]
		return v, ok
	}, 64)
	if len(got) != 3 || got[0] != "claude" || got[1] != "codex" || got[2] != "antigravity" {
		t.Fatalf("unexpected sanitized order: %+v", got)
	}
}
