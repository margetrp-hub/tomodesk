package addons

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ohlao/tomodesk/internal/core/appctx"
)

func TestSkillsMatrixToggleLocalAndMarketSearch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))

	prevHost := host
	Configure(&appctx.Host{
		HomeDir:      func() string { return home },
		AppDataDir:   func() string { return filepath.Join(home, "AppData", "Roaming", "AGHub") },
		ResolveAGDir: func() string { return "" },
		EmitLog:      func(string, string) {},
	}, Deps{})
	t.Cleanup(func() { Configure(prevHost, Deps{}) })

	// 1. Seed a local skill folder and import via HandleAddonInstallLocal
	srcDir := filepath.Join(home, "drop-skills", "demo-skill")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "SKILL.md"), []byte("---\nname: demo-skill\ndescription: Demo skill description\n---\n# Demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}

	rawBody, _ := json.Marshal(map[string]any{"path": srcDir, "clients": []string{"claude"}})
	recLoc := httptest.NewRecorder()
	HandleAddonInstallLocal(recLoc, httptest.NewRequest(http.MethodPost, "/api/addon/install-local", strings.NewReader(string(rawBody))))
	if recLoc.Code != http.StatusOK || !strings.Contains(recLoc.Body.String(), `"demo-skill"`) {
		t.Fatalf("HandleAddonInstallLocal failed: %d %s", recLoc.Code, recLoc.Body.String())
	}

	// 2. Toggle skill ON for codex via HandleSkillsToggle -> verify both claude & codex synced
	recOn := httptest.NewRecorder()
	HandleSkillsToggle(recOn, httptest.NewRequest(http.MethodPost, "/api/skills/toggle", strings.NewReader(`{"name":"demo-skill","client":"codex","enabled":true}`)))
	if recOn.Code != http.StatusOK {
		t.Fatalf("HandleSkillsToggle ON failed: %d %s", recOn.Code, recOn.Body.String())
	}
	var mat struct {
		OK     bool             `json:"ok"`
		Skills []SkillMatrixRow `json:"skills"`
	}
	if err := json.Unmarshal(recOn.Body.Bytes(), &mat); err != nil || !mat.OK || len(mat.Skills) != 1 {
		t.Fatalf("unexpected matrix after toggle on: %s", recOn.Body.String())
	}
	if !mat.Skills[0].Clients["claude"] || !mat.Skills[0].Clients["codex"] {
		t.Fatalf("expected both claude and codex synced, got %+v", mat.Skills[0].Clients)
	}

	// 3. Induce drift on codex SKILL.md and confirm HasDrift == true
	if err := os.WriteFile(filepath.Join(home, ".codex", "skills", "demo-skill", "SKILL.md"), []byte("# Modified copy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skills, _, driftCnt := CollectSkillsMatrixState()
	if driftCnt != 1 || !skills[0].HasDrift {
		t.Fatalf("expected drift detected, got driftCnt=%d skill=%+v", driftCnt, skills[0])
	}

	// 4. Mock skills.sh search server and verify HandleSkillsMarketSearch
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"skills":[{"id":"acme/skills/demo-skill","source":"acme/skills","skillId":"demo-skill","name":"demo-skill","installs":4200}]}`))
	}))
	defer srv.Close()
	prevURL := skillsShBaseURL
	skillsShBaseURL = srv.URL
	t.Cleanup(func() { skillsShBaseURL = prevURL })

	recSearch := httptest.NewRecorder()
	HandleSkillsMarketSearch(recSearch, httptest.NewRequest(http.MethodGet, "/api/skills/market-search?q=demo&refresh=1", nil))
	if recSearch.Code != http.StatusOK || !strings.Contains(recSearch.Body.String(), `"installed":true`) {
		t.Fatalf("HandleSkillsMarketSearch failed: %d %s", recSearch.Code, recSearch.Body.String())
	}
}
