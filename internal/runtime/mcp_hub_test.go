package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMCPHubSixClientsCRUDRedactionValidationAndTokens(t *testing.T) {
	resetTestState(t)
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, ".codex"))

	// 预置 6 大客户端的既有配置文件（验证无损读写 + 注释保留 + .bak-ohlao 备份）
	_ = os.MkdirAll(filepath.Join(tmpHome, ".claude"), 0o700)
	_ = os.WriteFile(filepath.Join(tmpHome, ".claude.json"), []byte("{\n  \"keepUser\": true,\n  \"mcpServers\": {}\n}\n"), 0o600)

	_ = os.MkdirAll(filepath.Join(tmpHome, ".codex"), 0o700)
	_ = os.WriteFile(filepath.Join(tmpHome, ".codex", "config.toml"), []byte("# keep-codex-comment\nmodel_provider = \"ohlao\"\nmodel = \"gpt-5.4\"\n"), 0o600)

	_ = os.MkdirAll(filepath.Join(tmpHome, ".gemini", "antigravity"), 0o700)
	_ = os.WriteFile(filepath.Join(tmpHome, ".gemini", "antigravity", "mcp_config.json"), []byte(`{"mcpServers":{}}`), 0o600)
	_ = os.WriteFile(filepath.Join(tmpHome, ".gemini", "settings.json"), []byte(`{"theme":"dark","mcpServers":{}}`), 0o600)

	_ = os.MkdirAll(filepath.Join(tmpHome, ".cursor"), 0o700)
	_ = os.WriteFile(filepath.Join(tmpHome, ".cursor", "mcp.json"), []byte(`{"mcpServers":{}}`), 0o600)

	ocPath := opencodeConfigPath()
	_ = os.MkdirAll(filepath.Dir(ocPath), 0o700)
	_ = os.WriteFile(ocPath, []byte("// keep-opencode-comment\n{\n  \"theme\": \"dark\"\n}\n"), 0o600)

	secured := withSecurity("127.0.0.1:0", buildMux())
	postJSON := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, bytes.NewReader(raw))
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}
	getAPI := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}

	// 1. 拦截非法名称与 SSRF URL
	for _, badName := range []string{"../evil", "bad space", "-leading", ""} {
		if w := postJSON("/api/mcp/upsert", map[string]any{"name": badName, "transport": "stdio", "command": "npx"}); w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad MCP name %q, got %d", badName, w.Code)
		}
	}
	for _, badURL := range []string{"file:///etc/passwd", "javascript:alert(1)", "http://169.254.169.254/latest", "https://169.254.169.254/x", "http://evil.example.com/mcp", "https://0177.0.0.1/mcp"} {
		if w := postJSON("/api/mcp/upsert", map[string]any{"name": "remote-bad", "transport": "http", "url": badURL, "clients": []string{"claude"}}); w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad MCP URL %q, got %d %s", badURL, w.Code, w.Body.String())
		}
	}

	// 2. 允许显式本机 http://127.0.0.1 MCP 服务
	if w := postJSON("/api/mcp/upsert", map[string]any{
		"name":      "local-mcp",
		"transport": "http",
		"url":       "http://127.0.0.1:8787/mcp",
		"clients":   []string{"claude", "opencode"},
	}); w.Code != http.StatusOK {
		t.Fatalf("expected local http://127.0.0.1 MCP allowed, got %d %s", w.Code, w.Body.String())
	}

	// 3. Upsert stdio MCP 到全部 6 客户端并验证环境变量密钥脱敏 + Codex TOML 注释保留
	secretVal := "ghp-mcp-secret-" + strings.Repeat("9", 14)
	wUp := postJSON("/api/mcp/upsert", map[string]any{
		"name":      "context7",
		"transport": "stdio",
		"command":   "npx",
		"args":      []string{"-y", "@upstash/context7-mcp@latest"},
		"env": map[string]string{
			"API_TOKEN": secretVal,
			"LOG_LEVEL": "info",
		},
		"clients": []string{"claude", "codex", "antigravity", "gemini", "cursor", "opencode"},
	})
	if wUp.Code != http.StatusOK {
		t.Fatalf("upsert context7 failed: %d %s", wUp.Code, wUp.Body.String())
	}
	if strings.Contains(wUp.Body.String(), secretVal) {
		t.Fatalf("upsert response leaked secret env value")
	}

	// 检查 GET /api/mcp/state：全 6 端生效、Token 估算 > 0、敏感 env 脱敏
	wSt := getAPI("/api/mcp/state")
	if wSt.Code != http.StatusOK || strings.Contains(wSt.Body.String(), secretVal) {
		t.Fatalf("GET /api/mcp/state failed or leaked secret: %d %s", wSt.Code, wSt.Body.String())
	}
	var stOut struct {
		OK             bool                  `json:"ok"`
		Servers        []mcpServerPublicView `json:"servers"`
		Presets        []mcpPresetItem       `json:"presets"`
		TotalEstTokens int                   `json:"totalEstTokens"`
	}
	if err := json.Unmarshal(wSt.Body.Bytes(), &stOut); err != nil || !stOut.OK || len(stOut.Presets) < 6 || stOut.TotalEstTokens < 1000 {
		t.Fatalf("unexpected /api/mcp/state: err=%v out=%+v", err, stOut)
	}
	var c7 *mcpServerPublicView
	for i := range stOut.Servers {
		if stOut.Servers[i].Name == "context7" {
			c7 = &stOut.Servers[i]
			break
		}
	}
	if c7 == nil || len(c7.Clients) != 6 || c7.EnvMasked["API_TOKEN"] != "•••已配置" || c7.EnvMasked["LOG_LEVEL"] != "info" {
		t.Fatalf("unexpected context7 public view: %+v", c7)
	}

	// 验证 Codex config.toml 保留注释与 model_provider 且生成 .bak-ohlao
	codexToml := readFileString(filepath.Join(tmpHome, ".codex", "config.toml"))
	if !strings.Contains(codexToml, "# keep-codex-comment") || !strings.Contains(codexToml, `model_provider = "ohlao"`) || !strings.Contains(codexToml, "[mcp_servers.context7]") {
		t.Fatalf("codex config.toml corrupted:\n%s", codexToml)
	}
	if !exists(backupPath(filepath.Join(tmpHome, ".codex", "config.toml"))) {
		t.Fatalf("expected .bak-ohlao created for codex config.toml")
	}

	// 验证 OpenCode 使用 {type:"local", command:[...], environment:{...}, enabled:true}
	ocRaw := readFileString(ocPath)
	if !strings.Contains(ocRaw, "// keep-opencode-comment") || !strings.Contains(ocRaw, `"type": "local"`) || !strings.Contains(ocRaw, `"environment"`) {
		t.Fatalf("opencode.json schema or comment mismatch:\n%s", ocRaw)
	}

	// 编辑时留空敏感 env 键，必须保留原密钥值
	wEdit := postJSON("/api/mcp/upsert", map[string]any{
		"name":      "context7",
		"transport": "stdio",
		"command":   "npx",
		"args":      []string{"-y", "@upstash/context7-mcp@latest"},
		"env": map[string]string{
			"API_TOKEN": "",
			"LOG_LEVEL": "debug",
		},
		"clients": []string{"claude"},
	})
	if wEdit.Code != http.StatusOK || strings.Contains(wEdit.Body.String(), secretVal) {
		t.Fatalf("edit context7 failed or leaked: %d %s", wEdit.Code, wEdit.Body.String())
	}
	if !strings.Contains(readFileString(filepath.Join(tmpHome, ".claude.json")), secretVal) {
		t.Fatalf("expected blank secret env key to preserve original secret on disk")
	}

	// Toggle 关闭 cursor，然后删除 context7
	if wTog := postJSON("/api/mcp/toggle", map[string]any{"name": "context7", "client": "cursor", "enabled": false}); wTog.Code != http.StatusOK {
		t.Fatalf("toggle cursor off failed: %d %s", wTog.Code, wTog.Body.String())
	}
	if hasJSONCNestedMCPServer(filepath.Join(tmpHome, ".cursor", "mcp.json"), "mcpServers", "context7") {
		t.Fatalf("expected context7 removed from cursor after toggle off")
	}
	// Toggle 关闭 local-mcp 全部客户端，卡片仍应保留在 /api/mcp/state（AnyEnabled=false），再次开启可恢复
	if wOff := postJSON("/api/mcp/toggle", map[string]any{"name": "local-mcp", "clients": []string{"claude", "opencode"}, "enabled": false}); wOff.Code != http.StatusOK {
		t.Fatalf("toggle local-mcp all off failed: %d %s", wOff.Code, wOff.Body.String())
	}
	wAfterOff := getAPI("/api/mcp/state")
	var offOut struct {
		Servers []mcpServerPublicView `json:"servers"`
	}
	_ = json.Unmarshal(wAfterOff.Body.Bytes(), &offOut)
	var keptLocal *mcpServerPublicView
	for i := range offOut.Servers {
		if offOut.Servers[i].Name == "local-mcp" {
			keptLocal = &offOut.Servers[i]
			break
		}
	}
	if keptLocal == nil || keptLocal.AnyEnabled {
		t.Fatalf("expected local-mcp preserved in disabled state after toggle off, got %+v", keptLocal)
	}

	if wDel := postJSON("/api/mcp/delete", map[string]any{"name": "context7"}); wDel.Code != http.StatusOK {
		t.Fatalf("delete context7 failed: %d %s", wDel.Code, wDel.Body.String())
	}
	if strings.Contains(readFileString(filepath.Join(tmpHome, ".codex", "config.toml")), "[mcp_servers.context7]") {
		t.Fatalf("expected context7 removed from codex config.toml")
	}
}

func TestAddonGitHubSkillInstallUninstallAndDiscoverSources(t *testing.T) {
	resetTestState(t)
	resetDiscoverCachesForTest()
	t.Cleanup(resetDiscoverCachesForTest)

	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, ".codex"))
	_ = os.MkdirAll(filepath.Join(tmpHome, ".claude"), 0o700)
	_ = os.MkdirAll(filepath.Join(tmpHome, ".codex"), 0o700)

	var mcpRegHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/raw/acme/cool-skill/main/SKILL.md":
			_, _ = w.Write([]byte("---\nname: cool-skill\ndescription: A cool GitHub skill\n---\n# Cool Skill\nUse wisely.\n"))
		case "/registry/servers":
			atomic.AddInt32(&mcpRegHits, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"servers": []map[string]any{
					{
						"server": map[string]any{
							"name":        "io.github.upstash/context7",
							"title":       "Context7",
							"description": "Live docs",
							"version":     "1.0.0",
							"packages": []map[string]any{
								{
									"registryType": "npm",
									"identifier":   "@upstash/context7-mcp",
									"environmentVariables": []map[string]any{
										{"name": "CONTEXT7_API_KEY"},
									},
								},
							},
						},
					},
					{
						"server": map[string]any{
							"name":        "io.example/remote-sse",
							"description": "Remote SSE MCP",
							"remotes": []map[string]any{
								{"type": "sse", "url": "https://mcp.example.com/sse"},
							},
						},
					},
				},
			})
		case "/workshop-index.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{"kind": "mcp", "name": "ohlao-mcp", "title": "OHLAO MCP", "description": "Workshop MCP", "command": "npx", "args": []string{"-y", "ohlao-mcp"}},
					{"kind": "skill", "name": "workshop-skill", "title": "Workshop Skill", "description": "Craft skill", "installUrl": "https://raw.githubusercontent.com/acme/ws/main/SKILL.md"},
				},
			})
		case "/anthropic-skills":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"name": "pdf-pro", "type": "dir", "html_url": "https://github.com/anthropics/skills/tree/main/skills/pdf-pro"},
				{"name": "README.md", "type": "file"},
			})
		case "/openai-skills":
			// 模拟单源失败，验证优雅降级
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	oldRaw, oldReg, oldWS, oldAnt, oldOAI := githubSkillRawBaseURL, mcpOfficialRegistryBaseURL, workshopDiscoverIndexURL, anthropicSkillsAPIURL, openaiSkillsAPIURL
	githubSkillRawBaseURL = srv.URL + "/raw"
	mcpOfficialRegistryBaseURL = srv.URL + "/registry/servers"
	workshopDiscoverIndexURL = srv.URL + "/workshop-index.json"
	anthropicSkillsAPIURL = srv.URL + "/anthropic-skills"
	openaiSkillsAPIURL = srv.URL + "/openai-skills"
	t.Cleanup(func() {
		githubSkillRawBaseURL = oldRaw
		mcpOfficialRegistryBaseURL = oldReg
		workshopDiscoverIndexURL = oldWS
		anthropicSkillsAPIURL = oldAnt
		openaiSkillsAPIURL = oldOAI
	})

	secured := withSecurity("127.0.0.1:0", buildMux())
	postJSON := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, bytes.NewReader(raw))
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}
	getAPI := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}

	// 1. SSRF / 非 GitHub 链接拦截
	for _, bad := range []string{"https://evil.com/a/b", "http://github.com/acme/cool-skill", "https://github.com/acme/../etc/passwd", "https://127.0.0.1/SKILL.md"} {
		if w := postJSON("/api/addon/install-github", map[string]any{"url": bad}); w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad GitHub skill URL %q, got %d", bad, w.Code)
		}
	}

	// 2. 合法 GitHub Skill 安装并跨端同步，验证 /api/state 透出 customSkills，再卸载
	wInst := postJSON("/api/addon/install-github", map[string]any{"url": "https://github.com/acme/cool-skill"})
	if wInst.Code != http.StatusOK || !strings.Contains(wInst.Body.String(), `"cool-skill"`) {
		t.Fatalf("install-github failed: %d %s", wInst.Code, wInst.Body.String())
	}
	if !exists(filepath.Join(tmpHome, ".claude", "skills", "cool-skill", "SKILL.md")) || !exists(filepath.Join(tmpHome, ".codex", "skills", "cool-skill", "SKILL.md")) {
		t.Fatalf("expected cool-skill synced to claude & codex")
	}
	wSt := getAPI("/api/state")
	if wSt.Code != http.StatusOK || !strings.Contains(wSt.Body.String(), `"customSkills"`) || !strings.Contains(wSt.Body.String(), `"cool-skill"`) {
		t.Fatalf("expected /api/state to include customSkills cool-skill")
	}
	if wUn := postJSON("/api/addon/uninstall-custom", map[string]any{"name": "cool-skill"}); wUn.Code != http.StatusOK {
		t.Fatalf("uninstall-custom failed: %d %s", wUn.Code, wUn.Body.String())
	}
	if exists(filepath.Join(tmpHome, ".claude", "skills", "cool-skill", "SKILL.md")) {
		t.Fatalf("expected cool-skill removed from claude after uninstall")
	}

	// 3. GET /api/mcp/discover 解析官方注册表 + 工坊 + 10 分钟缓存命中
	wM1 := getAPI("/api/mcp/discover?source=all&q=context")
	if wM1.Code != http.StatusOK || !strings.Contains(wM1.Body.String(), `"CONTEXT7_API_KEY"`) || !strings.Contains(wM1.Body.String(), `"remote-sse"`) {
		t.Fatalf("mcp discover failed: %d %s", wM1.Code, wM1.Body.String())
	}
	wM2 := getAPI("/api/mcp/discover?source=all&q=context")
	if wM2.Code != http.StatusOK || atomic.LoadInt32(&mcpRegHits) != 1 {
		t.Fatalf("expected cached mcp discover (hits=1), got hits=%d", atomic.LoadInt32(&mcpRegHits))
	}
	// refresh=1 强制拉新
	wM3 := getAPI("/api/mcp/discover?source=all&q=context&refresh=1")
	if wM3.Code != http.StatusOK || atomic.LoadInt32(&mcpRegHits) != 2 {
		t.Fatalf("expected refresh=1 to bypass cache (hits=2), got hits=%d", atomic.LoadInt32(&mcpRegHits))
	}

	// 4. GET /api/skills/discover 解析 3 源 + 单源降级 + 关键词过滤
	wS := getAPI("/api/skills/discover?source=all&q=pdf")
	if wS.Code != http.StatusOK {
		t.Fatalf("skills discover failed: %d %s", wS.Code, wS.Body.String())
	}
	var sOut struct {
		OK      bool                   `json:"ok"`
		Items   []skillDiscoverItem    `json:"items"`
		Sources []discoverSourceStatus `json:"sources"`
	}
	if err := json.Unmarshal(wS.Body.Bytes(), &sOut); err != nil || !sOut.OK || len(sOut.Items) != 1 || sOut.Items[0].Name != "pdf-pro" || len(sOut.Sources) != 3 {
		t.Fatalf("unexpected skills discover response: err=%v out=%+v body=%s", err, sOut, wS.Body.String())
	}
}
