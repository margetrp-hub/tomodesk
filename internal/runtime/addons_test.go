package runtime

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAddonsCrossClientSkillsAndChromeDevToolsMCPPreserveComments(t *testing.T) {
	applyVendorEditionForTest(t)
	tmp := resetTestState(t)
	t.Setenv("AG_SKILLS_DIR", "")
	t.Setenv("AG_PLUGINS_DIR", "")
	t.Setenv("CODEX_HOME", filepath.Join(tmp, ".codex"))

	// 预先创建多端配置根目录并写入带注释与既有第三方 MCP 的配置文件
	for _, dir := range []string{
		filepath.Join(tmp, ".claude"),
		filepath.Join(tmp, ".codex"),
		filepath.Join(tmp, ".cursor"),
		filepath.Join(tmp, ".config", "opencode"),
		filepath.Join(tmp, ".gemini"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	claudeRootPath := filepath.Join(tmp, ".claude.json")
	origClaudeRoot := "{\n  \"theme\": \"dark\",\n  \"mcpServers\": {\n    \"user-mcp\": { \"command\": \"node\", \"args\": [\"keep.js\"] }\n  }\n}\n"
	cursorMCPPath := filepath.Join(tmp, ".cursor", "mcp.json")
	origCursorMCP := "{\n  \"mcpServers\": {\n    \"cursor-db\": { \"command\": \"uvx\", \"args\": [\"db-mcp\"] }\n  }\n}\n"
	codexTOMLPath := filepath.Join(tmp, ".codex", "config.toml")
	origCodexTOML := "# keep codex comment\nmodel = \"gpt-5.4\"\n\n[mcp_servers.user_srv]\ncommand = \"node\"\n"
	opencodePath := filepath.Join(tmp, ".config", "opencode", "opencode.json")
	origOpencode := "{\n  // keep opencode comment\n  \"theme\": \"ohlao-muse\",\n  \"mcp\": {\n    \"existing-mcp\": { \"type\": \"local\", \"command\": [\"node\", \"srv.js\"] }\n  }\n}\n"
	geminiPath := filepath.Join(tmp, ".gemini", "settings.json")
	origGemini := "{\n  \"theme\": \"Default\",\n  \"mcpServers\": {\n    \"gemini-mcp\": { \"command\": \"npx\", \"args\": [\"keep\"] }\n  }\n}\n"

	for p, body := range map[string]string{
		claudeRootPath: origClaudeRoot,
		cursorMCPPath:  origCursorMCP,
		codexTOMLPath:  origCodexTOML,
		opencodePath:   origOpencode,
		geminiPath:     origGemini,
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// 1. 校验全部 5 组 addonCatalog 统一归属 "shared"（全端复用层）
	stBefore := addonsState()
	if len(stBefore) != 4 {
		t.Fatalf("expected 4 addon packs, got %d", len(stBefore))
	}
	for _, s := range stBefore {
		if s.Scope != "shared" {
			t.Fatalf("addon pack %s expected scope=shared, got %q", s.ID, s.Scope)
		}
	}

	// 2. 安装通用技能包 (browser-tools)，验证跨端同步与安全卸载
	browserPack, ok := findAddonPack("browser-tools")
	if !ok {
		t.Fatal("missing browser-tools addon pack")
	}
	if err := installAddonPackWithNpx(browserPack, "npx"); err != nil {
		t.Fatalf("install browser-tools failed: %v", err)
	}
	expectedSkillFiles := []string{
		filepath.Join(tmp, ".gemini", "config", "skills", "playwright", "SKILL.md"),
		filepath.Join(tmp, ".agents", "skills", "playwright", "SKILL.md"),
		filepath.Join(tmp, ".claude", "skills", "playwright", "SKILL.md"),
		filepath.Join(tmp, ".codex", "skills", "playwright", "SKILL.md"),
		filepath.Join(tmp, ".cursor", "skills", "playwright", "SKILL.md"),
		filepath.Join(tmp, ".config", "opencode", "skills", "playwright", "SKILL.md"),
		filepath.Join(tmp, ".gemini", "skills", "playwright", "SKILL.md"),
	}
	for _, p := range expectedSkillFiles {
		if !exists(p) {
			t.Fatalf("expected cross-client skill synced to %s", p)
		}
	}
	var browserState addonState
	for _, s := range addonsState() {
		if s.ID == "browser-tools" {
			browserState = s
			break
		}
	}
	for _, wantLabel := range []string{"全端通用 (~/.agents)", "Claude Code", "Codex", "Cursor", "OpenCode", "Gemini CLI", "Antigravity"} {
		if !slices.Contains(browserState.SyncedClients, wantLabel) {
			t.Fatalf("expected browser-tools SyncedClients to contain %q, got %v", wantLabel, browserState.SyncedClients)
		}
	}
	if removed, err := uninstallAddonPack(browserPack); err != nil || removed != 2 {
		t.Fatalf("uninstall browser-tools failed: removed=%d err=%v", removed, err)
	}
	for _, p := range expectedSkillFiles {
		if exists(p) {
			t.Fatalf("expected modern-web mirror cleanly removed: %s", p)
		}
	}

	// 3. 安装 chrome-devtools（MCP + 6 项 SKILL.md），验证跨 6 端无损合并、保注释且零 cmd.exe
	cdpPack, ok := findAddonPack("chrome-devtools")
	if !ok {
		t.Fatal("missing chrome-devtools addon pack")
	}
	npxTestCmd := `C:\Tools\npx.cmd`
	if err := installAddonPackWithNpx(cdpPack, npxTestCmd); err != nil {
		t.Fatalf("install chrome-devtools failed: %v", err)
	}

	// 校验 6 项内嵌技能同步至全部客户端技能目录
	cdpSkills := chromeDevToolsEmbeddedSkillNames()
	if len(cdpSkills) != 6 {
		t.Fatalf("expected 6 embedded chrome-devtools skills, got %d (%v)", len(cdpSkills), cdpSkills)
	}
	skillRoots := []string{
		filepath.Join(tmp, ".agents", "skills"),
		filepath.Join(tmp, ".claude", "skills"),
		filepath.Join(tmp, ".codex", "skills"),
		filepath.Join(tmp, ".cursor", "skills"),
		filepath.Join(tmp, ".config", "opencode", "skills"),
		filepath.Join(tmp, ".gemini", "skills"),
	}
	for _, root := range skillRoots {
		for _, sk := range cdpSkills {
			if !exists(filepath.Join(root, sk, "SKILL.md")) {
				t.Fatalf("expected chrome-devtools skill %s synced to %s", sk, root)
			}
		}
	}

	// 校验 5 个外部客户端原生 MCP 配置均含 chrome-devtools、保留原有配置与注释、且无 cmd.exe
	claudeAfter := readFileString(claudeRootPath)
	if !strings.Contains(claudeAfter, `"chrome-devtools"`) || !strings.Contains(claudeAfter, `"user-mcp"`) || !strings.Contains(claudeAfter, `C:\\Tools\\npx.cmd`) {
		t.Fatalf("unexpected ~/.claude.json after install:\n%s", claudeAfter)
	}
	cursorAfter := readFileString(cursorMCPPath)
	if !strings.Contains(cursorAfter, `"chrome-devtools"`) || !strings.Contains(cursorAfter, `"cursor-db"`) {
		t.Fatalf("unexpected ~/.cursor/mcp.json after install:\n%s", cursorAfter)
	}
	codexAfter := readFileString(codexTOMLPath)
	if !strings.Contains(codexAfter, "[mcp_servers.chrome-devtools]") || !strings.Contains(codexAfter, "# keep codex comment") || !strings.Contains(codexAfter, "[mcp_servers.user_srv]") || !strings.Contains(codexAfter, `C:\\Tools\\npx.cmd`) {
		t.Fatalf("unexpected config.toml after install:\n%s", codexAfter)
	}
	opencodeAfter := readFileString(opencodePath)
	if !strings.Contains(opencodeAfter, `"chrome-devtools"`) || !strings.Contains(opencodeAfter, `"type": "local"`) || !strings.Contains(opencodeAfter, `// keep opencode comment`) || !strings.Contains(opencodeAfter, `"existing-mcp"`) {
		t.Fatalf("unexpected opencode.json after install:\n%s", opencodeAfter)
	}
	geminiAfter := readFileString(geminiPath)
	if !strings.Contains(geminiAfter, `"chrome-devtools"`) || !strings.Contains(geminiAfter, `"gemini-mcp"`) {
		t.Fatalf("unexpected gemini settings.json after install:\n%s", geminiAfter)
	}

	var cdpState addonState
	for _, s := range addonsState() {
		if s.ID == "chrome-devtools" {
			cdpState = s
			break
		}
	}
	if !cdpState.Installed {
		t.Fatalf("expected chrome-devtools Installed=true")
	}
	for _, wantLabel := range []string{"全端通用 (~/.agents)", "Claude Code", "Codex", "Cursor", "OpenCode", "Gemini CLI", "Antigravity"} {
		if !slices.Contains(cdpState.SyncedClients, wantLabel) {
			t.Fatalf("expected chrome-devtools SyncedClients to contain %q, got %v", wantLabel, cdpState.SyncedClients)
		}
	}

	// 4. 卸载 chrome-devtools：同步清理 Antigravity 插件、6 项技能镜像与 5 端原生 MCP 单键，100% 保留用户配置与注释
	if removed, err := uninstallAddonPack(cdpPack); err != nil || removed != 1 {
		t.Fatalf("uninstall chrome-devtools failed: removed=%d err=%v", removed, err)
	}
	if exists(filepath.Join(tmp, ".gemini", "config", "plugins", "chrome-devtools-plugin")) {
		t.Fatalf("expected Antigravity chrome-devtools-plugin dir removed")
	}
	for _, root := range skillRoots {
		for _, sk := range cdpSkills {
			if exists(filepath.Join(root, sk)) {
				t.Fatalf("expected chrome-devtools skill %s removed from %s", sk, root)
			}
		}
	}
	if strings.Contains(readFileString(claudeRootPath), `"chrome-devtools"`) || !strings.Contains(readFileString(claudeRootPath), `"user-mcp"`) {
		t.Fatalf("expected only chrome-devtools removed from ~/.claude.json:\n%s", readFileString(claudeRootPath))
	}
	if strings.Contains(readFileString(cursorMCPPath), `"chrome-devtools"`) || !strings.Contains(readFileString(cursorMCPPath), `"cursor-db"`) {
		t.Fatalf("expected only chrome-devtools removed from ~/.cursor/mcp.json:\n%s", readFileString(cursorMCPPath))
	}
	if readFileString(codexTOMLPath) != origCodexTOML {
		t.Fatalf("expected config.toml byte-identical after uninstall:\ngot:\n%q\nwant:\n%q", readFileString(codexTOMLPath), origCodexTOML)
	}
	if strings.Contains(readFileString(opencodePath), `"chrome-devtools"`) || !strings.Contains(readFileString(opencodePath), `// keep opencode comment`) || !strings.Contains(readFileString(opencodePath), `"existing-mcp"`) {
		t.Fatalf("expected only chrome-devtools removed while preserving comments in opencode.json:\n%s", readFileString(opencodePath))
	}
	if strings.Contains(readFileString(geminiPath), `"chrome-devtools"`) || !strings.Contains(readFileString(geminiPath), `"gemini-mcp"`) {
		t.Fatalf("expected only chrome-devtools removed from gemini settings.json:\n%s", readFileString(geminiPath))
	}

	// 5. 验证设置 AG_SKILLS_DIR 隔离目录时仅操作该隔离目录，绝不污染全局 ~/.agents 或其他客户端
	isolatedDir := filepath.Join(tmp, "isolated-skills")
	t.Setenv("AG_SKILLS_DIR", isolatedDir)
	if err := installAddonPackWithNpx(browserPack, "npx"); err != nil {
		t.Fatalf("isolated install failed: %v", err)
	}
	if !exists(filepath.Join(isolatedDir, "playwright", "SKILL.md")) {
		t.Fatalf("expected skill in isolated AG_SKILLS_DIR")
	}
	if exists(filepath.Join(tmp, ".agents", "skills", "playwright", "SKILL.md")) {
		t.Fatalf("AG_SKILLS_DIR isolation breached: mirrored to ~/.agents/skills")
	}
}

func TestCollectLocalClientPluginsAndOpenDirWhitelist(t *testing.T) {
	tmp := resetTestState(t)
	t.Setenv("AG_PLUGINS_DIR", "")
	t.Setenv("CODEX_HOME", filepath.Join(tmp, ".codex"))

	agPlug := filepath.Join(tmp, ".gemini", "config", "plugins", "demo-ag-plugin")
	_ = os.MkdirAll(agPlug, 0o755)
	_ = os.WriteFile(filepath.Join(agPlug, "plugin.json"), []byte(`{"name":"Demo AG","version":"1.2.3","description":"Test AG plugin"}`), 0o600)

	cxPlug := filepath.Join(tmp, ".codex", "plugins", "demo-codex-plugin")
	_ = os.MkdirAll(cxPlug, 0o755)
	_ = os.WriteFile(filepath.Join(cxPlug, "manifest.json"), []byte(`{"name":"Demo Codex","version":"0.9.0"}`), 0o600)

	list := collectLocalClientPlugins()
	seenAG, seenCX := false, false
	for _, p := range list {
		if p.ClientID == "antigravity" && p.Name == "Demo AG" && p.Version == "1.2.3" {
			seenAG = true
		}
		if p.ClientID == "codex" && p.Name == "Demo Codex" && p.Version == "0.9.0" {
			seenCX = true
		}
	}
	if !seenAG || !seenCX {
		t.Fatalf("expected both antigravity and codex plugins discovered, got %+v", list)
	}

	// Whitelist test on /api/addon/open-dir
	secured := withSecurity("127.0.0.1:0", buildMux())
	reqOK := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/addon/open-dir", bytes.NewReader([]byte(`{"path":`+jsonQuote(agPlug)+`}`)))
	reqOK.Host = "127.0.0.1:0"
	reqOK.Header.Set("X-AG-Token", sessionToken)
	wOK := httptest.NewRecorder()
	secured.ServeHTTP(wOK, reqOK)
	if wOK.Code != http.StatusOK {
		t.Fatalf("expected 200 opening discovered plugin dir, got %d %s", wOK.Code, wOK.Body.String())
	}

	reqDeny := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/addon/open-dir", bytes.NewReader([]byte(`{"path":`+jsonQuote(tmp)+`}`)))
	reqDeny.Host = "127.0.0.1:0"
	reqDeny.Header.Set("X-AG-Token", sessionToken)
	wDeny := httptest.NewRecorder()
	secured.ServeHTTP(wDeny, reqDeny)
	if wDeny.Code != http.StatusForbidden {
		t.Fatalf("expected 403 opening non-plugin dir, got %d %s", wDeny.Code, wDeny.Body.String())
	}
}
