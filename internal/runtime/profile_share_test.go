package runtime

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/features/cockpit"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestProfileExportStripsSecretsAndRegexGate(t *testing.T) {
	tmp := setupCockpitTestEnv(t)
	defer setSkinProcessCheckerForTest(func(string) bool { return false })()

	mustWrite := func(p, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	secGitHub := "ghp_" + strings.Repeat("a1B2", 8)
	secArgKey := "sk-" + "mcp-arg-secret-99999999"
	secCodexEnv := "sk-" + "codex-mcp-secret-88888888"
	secURLPass := "Super" + "Secret" + "Passw0rd"
	secQueryTok := "sk-" + "query-secret-77777777"
	secJWT := strings.Join([]string{"eyJhbGciOiJIUzI1NiJ9", "eyJzdWIiOiJ0ZXN0In0", "sig1234567890abcdef"}, ".")
	secPrimaryKey := "sk-" + "ohlao-primary-secret-66666666"
	secRuleBody := "INTERNAL_CORP_PRIVATE_RULE_DO_NOT_EXPORT"

	mustWrite(filepath.Join(tmp, ".claude.json"), `{
  "mcpServers": {
    "github": {
      "command": "`+strings.ReplaceAll(filepath.Join(tmp, "bin", "gh-mcp.exe"), `\`, `\\`)+`",
      "args": ["--api-key=`+secArgKey+`", "--token", "`+secArgKey+`", "--safe-flag", "ok"],
      "env": {
        "GITHUB_PERSONAL_ACCESS_TOKEN": "`+secGitHub+`",
        "NODE_NO_WARNINGS": "1"
      }
    }
  }
}`)
	mustWrite(filepath.Join(tmp, ".claude", "CLAUDE.md"), "# Rules\n"+secRuleBody+"\nLine 3\n")

	mustWrite(filepath.Join(tmp, ".codex", "config.toml"), `
model = "gpt-5.4"
[mcp_servers.custom]
command = "node"
args = ["server.js", "--secret=`+secCodexEnv+`"]
[mcp_servers.custom.env]
OPENAI_API_KEY = "`+secCodexEnv+`"
`)

	mustWrite(filepath.Join(tmp, ".config", "opencode", "opencode.json"), `{
  "mcp": {
    "remote-sse": {
      "type": "sse",
      "url": "https://admin:`+secURLPass+`@mcp.example.com/sse?token=`+secQueryTok+`",
      "headers": {
        "Authorization": "Bearer `+secJWT+`"
      },
      "enabled": true
    }
  }
}`)

	// 写入主题与 v2.3 终端 DIY 配置（含本机私有壁纸路径，导出时必须自动剥离私有本机路径）
	mustWrite(skinStateFilePath(), `{"activePack":"frost-gold","includeElectron":false}`)
	mustWrite(skinDIYFilePath(), `{
  "packId": "frost-gold",
  "fontFamily": "Maple Mono",
  "statuslineStyle": "powerline",
  "soundEnabled": true,
  "soundPack": "mechanical",
  "soundEvents": ["task_done", "low_balance"],
  "cliBannerEnabled": true,
  "cliBannerStyle": "arcade",
  "promptEngine": "starship",
  "splashHero": "hajimi",
  "wallpaperUrl": "C:\\Users\\PrivateUser\\Pictures\\wall.png"
}`)

	setMu.Lock()
	cfg.Keys = []keyEntry{
		{ID: "k1", Key: secPrimaryKey, Label: "0.06x 日常主力"},
		{ID: "k2", Key: "sk-ohlao-fast-55555555", Label: "0.19x UltraFast"},
	}
	cfg.CurrentID = "k1"
	cfg.PlatformModels = map[string]string{"claude": "claude-sonnet-4-6", "codex": "gpt-5.4"}
	setMu.Unlock()

	req := httptest.NewRequest(http.MethodGet, "/api/profile/export?name=极客全栈包", nil)
	rec := httptest.NewRecorder()
	apiProfileExport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", rec.Code, rec.Body.String())
	}

	rawOut := rec.Body.String()
	for _, forbidden := range []string{
		secGitHub, secArgKey, secCodexEnv, secURLPass, secQueryTok, secJWT, secPrimaryKey, secRuleBody, "PrivateUser",
	} {
		if strings.Contains(rawOut, forbidden) {
			t.Fatalf("SECURITY VIOLATION: exported profile leaked %q in:\n%s", forbidden, rawOut)
		}
	}

	var resp struct {
		OK       bool               `json:"ok"`
		Schema   string             `json:"schema"`
		ShareURI string             `json:"shareUri"`
		Profile  ohlaoSharedProfile `json:"profile"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.OK {
		t.Fatalf("decode export failed: %v", err)
	}
	if resp.Schema != ohlaoProfileSchemaV1 || !strings.HasPrefix(resp.ShareURI, "tomodesk://import-profile?data=") {
		t.Fatalf("unexpected schema/shareUri: schema=%q uri=%q", resp.Schema, resp.ShareURI)
	}
	if resp.Profile.TerminalUX.SoundPack != "mechanical" || resp.Profile.TerminalUX.PromptEngine != "starship" || resp.Profile.TerminalUX.CLIBannerStyle != "arcade" {
		t.Fatalf("expected v2.3 terminalUX preserved, got: %+v", resp.Profile.TerminalUX)
	}
	if len(resp.Profile.ScenarioSlots.KeySlots) != 2 || resp.Profile.ScenarioSlots.KeySlots[0].IsHighRate || !resp.Profile.ScenarioSlots.KeySlots[1].IsHighRate {
		t.Fatalf("unexpected scenario keySlots: %+v", resp.Profile.ScenarioSlots.KeySlots)
	}
	ghMCP := resp.Profile.MCPDeclarations["claude"]
	if len(ghMCP) != 1 || ghMCP[0].Name != "github" || ghMCP[0].RedactedCount < 2 {
		t.Fatalf("expected claude github MCP declaration with redacted secrets, got: %+v", ghMCP)
	}

	// 验证导出前终极正则密钥门禁：一旦描述中混入疑似明文 sk- 密钥，必须直接 422 拒绝导出！
	reqLeak := httptest.NewRequest(http.MethodPost, "/api/profile/export", bytes.NewBufferString(`{"name":"bad","description":"accidental sk-plaintextSecretKey123456"}`))
	recLeak := httptest.NewRecorder()
	apiProfileExport(recLeak, reqLeak)
	if recLeak.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 from regex secret gate when description contains sk- token, got %d: %s", recLeak.Code, recLeak.Body.String())
	}
	if strings.Contains(recLeak.Body.String(), "sk-plaintextSecretKey123456") {
		t.Fatalf("error response must not echo secret back")
	}
}

func TestProfileImportSSRFDryRunApplyAndUndo(t *testing.T) {
	tmp := setupCockpitTestEnv(t)
	defer stopGlobalHotkey()
	restoreProc := setSkinProcessCheckerForTest(func(string) bool { return false })
	defer restoreProc()

	if err := os.MkdirAll(filepath.Join(tmp, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, ".claude", "settings.json"), []byte(`{"theme":"light"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(skinStateFilePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skinStateFilePath(), []byte(`{"activePack":"liquid","includeElectron":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skinDIYFilePath(), []byte(`{"packId":"liquid","fontFamily":"Cascadia Code","soundPack":"off","promptEngine":"off"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	origKey := "sk-keep-my-local-key-safe-0001"
	setMu.Lock()
	cfg.Endpoint = "https://api.ohlaoai.com"
	cfg.Keys = []keyEntry{{ID: "k1", Key: origKey, Label: "本地主力"}}
	cfg.CurrentID = "k1"
	cfg.PlatformModels = map[string]string{"codex": "gpt-5.4"}
	setMu.Unlock()
	saveSettings()

	// 1. SSRF 防护矩阵测试（非白名单域名、HTTP 明文、内网回环、云元数据、跨站 302 重定向全部拦截）
	ssrfCases := []string{
		`{"uri":"tomodesk://import-profile?url=http://craft.ohlaoai.com/p.json"}`,
		`{"uri":"tomodesk://import-profile?url=https://127.0.0.1/p.json"}`,
		`{"uri":"tomodesk://import-profile?url=https://169.254.169.254/latest/meta-data"}`,
		`{"uri":"tomodesk://import-profile?url=https://craft.ohlaoai.com.evil.com/p.json"}`,
		`{"url":"https://user:pass@craft.ohlaoai.com/p.json"}`,
		`{"url":"https://craft.ohlaoai.com:8080/p.json"}`,
	}
	for _, payload := range ssrfCases {
		req := httptest.NewRequest(http.MethodPost, "/api/profile/import", bytes.NewBufferString(payload))
		rec := httptest.NewRecorder()
		apiProfileImport(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected SSRF payload %s rejected with 400, got %d: %s", payload, rec.Code, rec.Body.String())
		}
	}

	// 模拟白名单域名 302 跳转到内网地址，以及正常白名单返回
	validRemoteProfile := `{
  "schema": "ohlao-profile-v1",
  "name": "曜石极光极客包",
  "theme": { "activePack": "obsidian", "includeElectron": false },
  "diy": {
    "fontFamily": "JetBrains Mono",
    "statuslineStyle": "neon",
    "soundEnabled": true,
    "soundPack": "arcade",
    "cliBannerEnabled": true,
    "cliBannerStyle": "cyber",
    "promptEngine": "powershell",
    "splashHero": "gmei"
  },
  "terminalUX": {
    "statuslineEnabled": false,
    "soundEnabled": true,
    "soundPack": "arcade",
    "cliBannerEnabled": true,
    "cliBannerStyle": "cyber",
    "promptEngine": "powershell",
    "hotkeyEnabled": false,
    "hotkeyCombo": "Ctrl+Shift+O"
  },
  "mcpDeclarations": {
    "claude": [{ "name": "chrome-devtools", "transport": "stdio", "requiredEnvKeys": ["BROWSER_PATH"] }]
  },
  "scenarioSlots": {
    "activeMode": "gateway",
    "platformModels": { "codex": "gpt-6.3-astra" }
  }
}`

	origTransport := cockpit.ProfileHTTPTransport
	cockpit.ProfileHTTPTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/redirect-ssrf" {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"http://127.0.0.1:8080/internal"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    req,
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(validRemoteProfile)),
			Request:    req,
		}, nil
	})
	defer func() { cockpit.ProfileHTTPTransport = origTransport }()

	reqRedir := httptest.NewRequest(http.MethodPost, "/api/profile/import", bytes.NewBufferString(`{"uri":"tomodesk://import-profile?url=https://craft.ohlaoai.com/redirect-ssrf"}`))
	recRedir := httptest.NewRecorder()
	apiProfileImport(recRedir, reqRedir)
	if recRedir.Code != http.StatusBadRequest {
		t.Fatalf("expected 302 redirect to 127.0.0.1 blocked, got %d: %s", recRedir.Code, recRedir.Body.String())
	}

	// 2. DryRun 预览：返回差异列表，但磁盘与内存不发生任何变更
	reqDry := httptest.NewRequest(http.MethodPost, "/api/profile/import", bytes.NewBufferString(`{"uri":"tomodesk://import-profile?url=https://craft.ohlaoai.com/profiles/obsidian.json","dryRun":true}`))
	recDry := httptest.NewRecorder()
	apiProfileImport(recDry, reqDry)
	if recDry.Code != http.StatusOK {
		t.Fatalf("dryRun import failed: %d %s", recDry.Code, recDry.Body.String())
	}
	if packNow, _ := readCurrentSkinPersisted(); packNow != "liquid" {
		t.Fatalf("dryRun must not mutate activePack, got %s", packNow)
	}

	// 3. 正式应用导入：自动创建 CCS 时光机快照并返回 undoToken，保留原本地 KEY 不受污染
	reqApply := httptest.NewRequest(http.MethodPost, "/api/profile/import", bytes.NewBufferString(`{"uri":"tomodesk://import-profile?url=https://craft.ohlaoai.com/profiles/obsidian.json","dryRun":false}`))
	recApply := httptest.NewRecorder()
	apiProfileImport(recApply, reqApply)
	if recApply.Code != http.StatusOK {
		t.Fatalf("apply import failed: %d %s", recApply.Code, recApply.Body.String())
	}
	var applyOut struct {
		OK         bool   `json:"ok"`
		SnapshotID string `json:"snapshotId"`
		UndoToken  string `json:"undoToken"`
	}
	if err := json.Unmarshal(recApply.Body.Bytes(), &applyOut); err != nil || !applyOut.OK || applyOut.SnapshotID == "" || applyOut.UndoToken == "" {
		t.Fatalf("expected snapshotId & undoToken on import apply, got: %s", recApply.Body.String())
	}
	if packAfter, _ := readCurrentSkinPersisted(); packAfter != "obsidian" {
		t.Fatalf("expected activePack=obsidian after import, got %s", packAfter)
	}
	if currentKey() != origKey {
		t.Fatalf("import must never clobber local API key!")
	}
	if gotModel := platformDefaultModel("codex"); gotModel != "gpt-6.3-astra" {
		t.Fatalf("expected codex model updated to gpt-6.3-astra, got %s", gotModel)
	}
	diyAfter := readCurrentDIYAsMap()
	if diyAfter["soundPack"] != "arcade" || diyAfter["promptEngine"] != "powershell" {
		t.Fatalf("expected v2.3 DIY fields persisted in skin-diy.json, got: %+v", diyAfter)
	}

	// 4. 一键无损撤销（Undo）恢复导入前全部状态
	reqUndo := httptest.NewRequest(http.MethodPost, "/api/profile/undo", bytes.NewBufferString(`{"undoToken":"`+applyOut.UndoToken+`"}`))
	recUndo := httptest.NewRecorder()
	apiProfileImportUndo(recUndo, reqUndo)
	if recUndo.Code != http.StatusOK {
		t.Fatalf("undo profile import failed: %d %s", recUndo.Code, recUndo.Body.String())
	}
	if packRestored, _ := readCurrentSkinPersisted(); packRestored != "liquid" {
		t.Fatalf("expected activePack restored to liquid after undo, got %s", packRestored)
	}
	if gotModel := platformDefaultModel("codex"); gotModel != "gpt-5.4" {
		t.Fatalf("expected codex model restored to gpt-5.4 after undo, got %s", gotModel)
	}

	// 5. 兼容验证 craft-workshop 门户 /api/v1/items/ohlao-profile-quickstart/download 返回的嵌套 .ohlao-profile.json 结构
	workshopDownloadJSON := `{
  "schema": "ohlao-profile-v1",
  "id": "ohlao-profile-quickstart",
  "name": "零配置极速起飞",
  "profile": {
    "version": 1,
    "packId": "frost-gold",
    "diy": {
      "packId": "frost-gold",
      "fontFamily": "JetBrains Mono",
      "statuslineStyle": "powerline",
      "soundPack": "chime",
      "soundEnabled": true,
      "cliBannerStyle": "crest",
      "promptEngine": "starship",
      "splashHero": "auto",
      "splashRoster": ["hajimi","cmei","gmei","dafeiyu","doubao","kmei"]
    },
    "mcpServers": [
      {"name":"context7","transport":"stdio","command":"npx","args":["-y","@upstash/context7-mcp"],"envKeys":[]}
    ],
    "zeroSecretVerified": true
  }
}`
	reqWorkshop := httptest.NewRequest(http.MethodPost, "/api/profile/import?dryRun=1", bytes.NewBufferString(workshopDownloadJSON))
	recWorkshop := httptest.NewRecorder()
	apiProfileImport(recWorkshop, reqWorkshop)
	if recWorkshop.Code != http.StatusOK {
		t.Fatalf("expected workshop .ohlao-profile.json direct import dryRun 200 OK, got %d: %s", recWorkshop.Code, recWorkshop.Body.String())
	}
	if !strings.Contains(recWorkshop.Body.String(), "frost-gold") || !strings.Contains(recWorkshop.Body.String(), "context7") {
		t.Fatalf("expected frost-gold diff & context7 checklist from workshop profile, got: %s", recWorkshop.Body.String())
	}
}

func TestProfileExportBlocksAllAuditV23BypassVectors(t *testing.T) {
	tmp := setupCockpitTestEnv(t)
	defer setSkinProcessCheckerForTest(func(string) bool { return false })()

	pgSecret := "WinterDb" + "Secret2026"
	socksSecret := "Socks" + "Secret99"
	redisSecret := "Redis" + "Secret88"
	httpEmptyUserSec := "HttpEmptyUser" + "Secret77"
	hdrValSec := "9f8e7d6c5b4a" + "3210fedcba"
	hdrAuthSec := "CustomAuth" + "SecretVal42"
	pakTok := "pak-" + "ohlaoPersonalTok123456"
	uakTok := "uak_" + "ohlaoUserAccessTok654321"
	leakedUser := "RealHostAlice"

	claudeCfg := `{
  "mcpServers": {
    "audit-bypass-suite": {
      "command": "npx",
      "args": [
        "-y",
        "@playwright/mcp",
        "--user-data-dir=C:\\Users\\` + leakedUser + `\\AppData\\Local\\ms-playwright",
        "file:///C:/Users/` + leakedUser + `/workspace",
        "postgresql://admin:` + pgSecret + `@db.internal:5432/prod",
        "socks5://proxyuser:` + socksSecret + `@127.0.0.1:1080",
        "redis://:` + redisSecret + `@10.0.0.5:6379",
        "http://:` + httpEmptyUserSec + `@127.0.0.1:7890",
        "--header",
        "X-Api-Key: ` + hdrValSec + `",
        "-H",
        "Authorization: ` + hdrAuthSec + `",
        "` + pakTok + `",
        "` + uakTok + `"
      ]
    }
  }
}`
	if err := os.WriteFile(filepath.Join(tmp, ".claude.json"), []byte(claudeCfg), 0o600); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/profile/export", bytes.NewBufferString(`{"name":"对抗安全核验包"}`))
	rec := httptest.NewRecorder()
	apiProfileExport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export failed: %d %s", rec.Code, rec.Body.String())
	}

	var out struct {
		OK       bool   `json:"ok"`
		JSON     string `json:"json"`
		ShareURI string `json:"shareUri"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !out.OK {
		t.Fatalf("decode export failed: %v", err)
	}

	shareDataEnc := strings.TrimPrefix(out.ShareURI, "tomodesk://import-profile?data=")
	shareDecoded, err := base64.RawURLEncoding.DecodeString(shareDataEnc)
	if err != nil {
		t.Fatalf("decode shareUri failed: %v", err)
	}

	combined := rec.Body.String() + "\n" + string(shareDecoded)
	for _, mustNotExist := range []string{
		pgSecret, socksSecret, redisSecret, httpEmptyUserSec, hdrValSec, hdrAuthSec, pakTok, uakTok, leakedUser,
	} {
		if strings.Contains(combined, mustNotExist) {
			t.Fatalf("SECURITY VIOLATION: bypass vector %q leaked in exported JSON or shareUri!", mustNotExist)
		}
	}
	if !strings.Contains(out.JSON, "--user-data-dir=~") || !strings.Contains(out.JSON, "file:///~/workspace") {
		t.Fatalf("expected portable anonymized paths preserved, got:\n%s", out.JSON)
	}

	// 验证终极正则门禁直接拦截 pak- / uak_ / 通用连接串 / 未脱敏 C:\Users\ 路径
	for _, badRaw := range []string{
		`{"schema":"ohlao-profile-v1","note":"` + pakTok + `"}`,
		`{"schema":"ohlao-profile-v1","note":"` + uakTok + `"}`,
		`{"schema":"ohlao-profile-v1","note":"postgresql://u:` + pgSecret + `@localhost/db"}`,
		`{"schema":"ohlao-profile-v1","note":"redis://:` + redisSecret + `@localhost:6379"}`,
		`{"schema":"ohlao-profile-v1","note":"C:\\Users\\` + leakedUser + `\\secret"}`,
	} {
		if gerr := verifyZeroSecretsGate([]byte(badRaw)); gerr == nil {
			t.Fatalf("expected verifyZeroSecretsGate to block %s", badRaw)
		}
	}
}

func TestProfileUndoPersistsAcrossProcessAndCleansPromptEngine(t *testing.T) {
	tmp := setupCockpitTestEnv(t)
	defer stopGlobalHotkey()
	defer setSkinProcessCheckerForTest(func(string) bool { return false })()

	if err := os.MkdirAll(filepath.Dir(skinStateFilePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skinStateFilePath(), []byte(`{"activePack":"liquid","includeElectron":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skinDIYFilePath(), []byte(`{"packId":"liquid","promptEngine":"off"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 预先创建 PowerShell 5.1 与 PowerShell 7 两个 Profile 文件，验证导入与跨进程 Undo 后均无 OHLAO-PROMPT 残留
	ps5Path := filepath.Join(tmp, "Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1")
	ps7Path := filepath.Join(tmp, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1")
	for _, pp := range []string{ps5Path, ps7Path} {
		if err := os.MkdirAll(filepath.Dir(pp), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pp, []byte("# User original PS profile\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	importPayload := `{
  "schema": "ohlao-profile-v1",
  "name": "跨进程撤销与提示符清理测试",
  "theme": { "activePack": "obsidian", "includeElectron": false },
  "diy": { "packId": "obsidian", "promptEngine": "powershell" },
  "terminalUX": { "promptEngine": "powershell", "hotkeyEnabled": false }
}`
	prof, err := parseOhlaoProfileDocument([]byte(importPayload))
	if err != nil {
		t.Fatal(err)
	}
	_, _, undoTok, err := applySharedProfileNow(prof)
	if err != nil || undoTok == "" {
		t.Fatalf("applySharedProfileNow failed: err=%v tok=%q", err, undoTok)
	}

	// 模拟 CLI 第 1 进程退出、第 2 进程（ohlao profile undo <tok>）全新冷启动（清空内存切片）
	profileImportMu.Lock()
	cockpit.ProfileImportStashes = nil
	profileImportMu.Unlock()

	if _, err := undoProfileImport(undoTok); err != nil {
		t.Fatalf("cross-process undoProfileImport(%s) failed: %v", undoTok, err)
	}

	if gotPack, _ := readCurrentSkinPersisted(); gotPack != "liquid" {
		t.Fatalf("expected activePack restored to liquid, got %s", gotPack)
	}
	for _, pp := range []string{ps5Path, ps7Path} {
		content := readFileString(pp)
		if strings.Contains(content, "OHLAO-PROMPT-START") {
			t.Fatalf("expected OHLAO-PROMPT-START removed after undo in %s, got:\n%s", pp, content)
		}
	}
}
