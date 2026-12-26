package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKnowledgeGraphVaultsWikilinksRelationsAndWhitelist(t *testing.T) {
	resetTestState(t)
	tmpHome := t.TempDir()
	tmpAppData := filepath.Join(tmpHome, "AppData")
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, "CodexHome"))

	// Seed a local Obsidian-style vault with [[wikilinks]], relative .md links, and #tags
	vaultDir := filepath.Join(tmpHome, "MyObsidianVault")
	_ = os.MkdirAll(filepath.Join(vaultDir, "notes"), 0o755)
	_ = os.WriteFile(filepath.Join(vaultDir, "index.md"), []byte("---\ntitle: 架构总览\ntags: [architecture, ohlao]\n---\n# 架构总览\n\n核心参考 [[知识图谱引擎]] 和 [设计规范](notes/design.md) #architecture\n"), 0o600)
	_ = os.WriteFile(filepath.Join(vaultDir, "notes", "知识图谱引擎.md"), []byte("# 知识图谱引擎\n\n关联 #architecture 与 #graph，见 [[design]]。\n"), 0o600)
	_ = os.WriteFile(filepath.Join(vaultDir, "notes", "design.md"), []byte("# 设计规范\n\n遵循 #ohlao 与 #architecture。\n"), 0o600)

	// Seed Codex native memory
	cxMem := filepath.Join(tmpHome, "CodexHome", "memories", "MEMORY.md")
	_ = os.MkdirAll(filepath.Dir(cxMem), 0o755)
	_ = os.WriteFile(cxMem, []byte("# Codex 持久记忆\n\n关注 #architecture 规范。\n"), 0o600)

	secured := withSecurity("127.0.0.1:0", buildMux())
	getAPI := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}
	postJSON := func(path string, body map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, bytes.NewReader(raw))
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}

	// 1. Mount vault via POST /api/knowledge/vaults
	wMount := postJSON("/api/knowledge/vaults", map[string]any{"action": "add", "path": vaultDir})
	if wMount.Code != http.StatusOK || !strings.Contains(wMount.Body.String(), "MyObsidianVault") {
		t.Fatalf("mount vault failed: %d %s", wMount.Code, wMount.Body.String())
	}

	// 2. Add shared entity & relation via /api/knowledge/relation
	wRel := postJSON("/api/knowledge/relation", map[string]any{
		"action":       "add",
		"from":         "OHLAO 助手",
		"to":           "知识图谱",
		"relationType": "内置模块",
	})
	if wRel.Code != http.StatusOK || !strings.Contains(wRel.Body.String(), `"relationCount":1`) {
		t.Fatalf("add relation failed: %d %s", wRel.Code, wRel.Body.String())
	}

	// 3. Fetch full graph & assert wikilink, mdlink, relation, and tag nodes exist
	wGraph := getAPI("/api/knowledge/graph")
	if wGraph.Code != http.StatusOK {
		t.Fatalf("GET /api/knowledge/graph failed: %d %s", wGraph.Code, wGraph.Body.String())
	}
	var gResp struct {
		OK    bool     `json:"ok"`
		Nodes []kgNode `json:"nodes"`
		Edges []kgEdge `json:"edges"`
	}
	if err := json.Unmarshal(wGraph.Body.Bytes(), &gResp); err != nil || !gResp.OK {
		t.Fatalf("decode graph failed: err=%v body=%s", err, wGraph.Body.String())
	}
	hasWikilink, hasMdlink, hasRel, hasTag := false, false, false, false
	var indexNodeID string
	for _, n := range gResp.Nodes {
		if n.Label == "架构总览" {
			indexNodeID = n.ID
		}
		if n.Group == "tag" && strings.EqualFold(n.Label, "#architecture") {
			hasTag = true
		}
	}
	for _, e := range gResp.Edges {
		switch e.Kind {
		case "wikilink":
			hasWikilink = true
		case "mdlink":
			hasMdlink = true
		case "relation":
			hasRel = true
		}
	}
	if !hasWikilink || !hasMdlink || !hasRel || !hasTag || indexNodeID == "" {
		t.Fatalf("expected wikilink=%v mdlink=%v relation=%v tag=%v indexNode=%q (nodes=%d edges=%d)",
			hasWikilink, hasMdlink, hasRel, hasTag, indexNodeID, len(gResp.Nodes), len(gResp.Edges))
	}

	// 4. Inspect node detail & verify non-existent node returns 404
	wDet := getAPI("/api/knowledge/node?id=" + neturl.QueryEscape(indexNodeID))
	if wDet.Code != http.StatusOK || !strings.Contains(wDet.Body.String(), "知识图谱引擎") {
		t.Fatalf("GET /api/knowledge/node failed: %d %s", wDet.Code, wDet.Body.String())
	}
	w404 := getAPI("/api/knowledge/node?id=vault:nonexistent")
	if w404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown node, got %d", w404.Code)
	}

	// 5. Remove vault cleanly
	wRm := postJSON("/api/knowledge/vaults", map[string]any{"action": "remove", "path": vaultDir})
	if wRm.Code != http.StatusOK || strings.Contains(wRm.Body.String(), "MyObsidianVault") {
		t.Fatalf("remove vault failed: %d %s", wRm.Code, wRm.Body.String())
	}

	// 6. Verify noisy Antigravity .pbtxt / UUID files are excluded and Codex rollout prefix is cleaned
	agAnnDir := filepath.Join(tmpHome, ".gemini", "antigravity", "annotations")
	_ = os.MkdirAll(agAnnDir, 0o755)
	_ = os.WriteFile(filepath.Join(agAnnDir, "f421e172-55b9-4f6c-92b8-8963f1a2b3c4.pbtxt"), []byte("conversation_id: test\n"), 0o600)
	_ = os.WriteFile(filepath.Join(agAnnDir, "72d3176a-9ab2-451a-af1b-401234567890.md"), []byte("# raw uuid\n"), 0o600)

	rollDir := filepath.Join(tmpHome, "CodexHome", "memories", "rollout_summaries")
	_ = os.MkdirAll(rollDir, 0o755)
	_ = os.WriteFile(filepath.Join(rollDir, "2026-12-25T10-20-30-a1b2-ohlao_graph_cleanup.md"), []byte("cleaned rollout note\n"), 0o600)

	wGraph2 := getAPI("/api/knowledge/graph")
	if wGraph2.Code != http.StatusOK {
		t.Fatalf("GET /api/knowledge/graph (denoise) failed: %d", wGraph2.Code)
	}
	var gResp2 struct {
		OK    bool     `json:"ok"`
		Nodes []kgNode `json:"nodes"`
	}
	if err := json.Unmarshal(wGraph2.Body.Bytes(), &gResp2); err != nil || !gResp2.OK {
		t.Fatalf("decode denoise graph failed: %v", err)
	}
	sawRolloutClean := false
	for _, n := range gResp2.Nodes {
		if strings.Contains(n.Label, "f421e172") || strings.Contains(n.Label, "72d3176a") || strings.HasSuffix(strings.ToLower(n.Path), ".pbtxt") {
			t.Fatalf("noisy Antigravity metadata should be filtered from knowledge graph: %+v", n)
		}
		if n.Label == "ohlao graph cleanup" {
			sawRolloutClean = true
		}
	}
	if !sawRolloutClean {
		t.Fatalf("expected cleaned Codex rollout summary title 'ohlao graph cleanup', got nodes=%+v", gResp2.Nodes)
	}
}
