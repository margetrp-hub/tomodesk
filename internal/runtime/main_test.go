package runtime

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/ohlao/tomodesk/internal/features/installer"
)

func TestDPAPIRoundTrip(t *testing.T) {
	plain := []byte(`[{"id":"k1","key":"test_placeholder","label":"test"}]`)
	for i := 0; i < 10; i++ {
		enc, err := protect(plain)
		if err != nil {
			t.Fatalf("protect failed at %d: %v", i, err)
		}
		got, err := unprotect(enc)
		if err != nil {
			t.Fatalf("unprotect failed at %d: %v", i, err)
		}
		runtime.GC()
		if !bytes.Equal(got, plain) {
			t.Fatalf("roundtrip mismatch at %d: got=%q want=%q", i, string(got), string(plain))
		}
	}
}

func TestNormalizeGatewayURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://api.ohlaoai.com", "https://api.ohlaoai.com"},
		{"https://api.ohlaoai.com/", "https://api.ohlaoai.com"},
		{"https://api.ohlaoai.com/ag", "https://api.ohlaoai.com"},
		{"https://cn.ohlaoai.com/v1", "https://cn.ohlaoai.com"},
		{"https://cn.ohlaoai.com/v1/", "https://cn.ohlaoai.com"},
		{"http://127.0.0.1:18090", "http://127.0.0.1:18090"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := normalizeGatewayURL(tc.in); got != tc.want {
			t.Errorf("normalizeGatewayURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestProbeNodesGatewayStrict(t *testing.T) {
	ok401Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(401)
			w.Write([]byte(`{"code":"API_KEY_REQUIRED","message":"API key is required"}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer ok401Srv.Close()

	ok200Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(200)
			w.Write([]byte(`{"object":"list","data":[]}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer ok200Srv.Close()

	htmlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`<!doctype html><html></html>`))
	}))
	defer htmlSrv.Close()

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte(`internal error`))
	}))
	defer errSrv.Close()

	res := probeNodes([]string{htmlSrv.URL, errSrv.URL, ok401Srv.URL, ok200Srv.URL}, true)
	if len(res) != 4 {
		t.Fatalf("expected 4 results, got %d", len(res))
	}
	okCount := 0
	for _, r := range res {
		if r.OK {
			okCount++
			if r.URL != ok401Srv.URL && r.URL != ok200Srv.URL {
				t.Fatalf("unexpected OK server: %+v", r)
			}
		} else if r.URL != htmlSrv.URL && r.URL != errSrv.URL {
			t.Fatalf("expected JSON /v1/models server to be OK=true, got %+v", r)
		}
	}
	if okCount != 2 {
		t.Fatalf("expected exactly 2 OK gateway nodes, got %+v", res)
	}
}

func TestShimEndpointAndAutoUpdateLifecycle(t *testing.T) {
	applyVendorEditionForTest(t)
	tmp := t.TempDir()
	t.Setenv("AG_NO_KILL", "1")
	tokFile := filepath.Join(tmp, "home", ".gemini", "jetski-standalone-oauth-token")
	t.Setenv("AG_TOKEN_FILE", tokFile)
	if err := os.MkdirAll(filepath.Dir(tokFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokFile+".bak-ag", []byte(`{"orig":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	fakeDir := filepath.Join(tmp, "Antigravity")
	binDir := filepath.Join(fakeDir, "resources", "bin")
	resDir := filepath.Join(fakeDir, "resources")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	origLSContent := []byte("official-ls-binary-content")
	if err := os.WriteFile(lsPathForTest(fakeDir), origLSContent, 0o644); err != nil {
		t.Fatal(err)
	}
	origUpdContent := []byte("provider: generic\nurl: https://official.example/manifest/\n")
	if err := os.WriteFile(filepath.Join(resDir, "app-update.yml"), origUpdContent, 0o644); err != nil {
		t.Fatal(err)
	}

	changed, err := applyShim(fakeDir)
	if err != nil {
		t.Fatalf("applyShim failed: %v", err)
	}
	if !changed {
		t.Fatalf("expected applyShim to report changed=true on first install")
	}
	if gotOrig, err := os.ReadFile(origLSPathForTest(fakeDir)); err != nil || !bytes.Equal(gotOrig, origLSContent) {
		t.Fatalf("expected original language_server preserved, err=%v", err)
	}
	if gotShim, err := os.ReadFile(lsPathForTest(fakeDir)); err != nil || !bytes.Equal(gotShim, shimBytes()) {
		t.Fatalf("expected language_server replaced with shim, err=%v", err)
	}

	cfgChanged, err := writeGatewayConfig(fakeDir, "https://api.ohlaoai.com", "sk-test-token-123")
	if err != nil || !cfgChanged {
		t.Fatalf("writeGatewayConfig failed: changed=%v err=%v", cfgChanged, err)
	}
	cfgChanged2, err := writeGatewayConfig(fakeDir, "https://api.ohlaoai.com", "sk-test-token-123")
	if err != nil || cfgChanged2 {
		t.Fatalf("expected idempotent writeGatewayConfig to return changed=false, got changed=%v err=%v", cfgChanged2, err)
	}
	epRaw, err := os.ReadFile(filepath.Join(binDir, "ag-gateway.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(epRaw), "sk-test-token-123") {
		t.Fatalf("ag-gateway.txt must not contain plaintext API key, got: %s", string(epRaw))
	}
	var parsedCfg struct {
		DisableTelemetry bool              `json:"disableTelemetry"`
		EnvEnc           string            `json:"envEnc"`
		Env              map[string]string `json:"env"`
	}
	if err := json.Unmarshal(epRaw, &parsedCfg); err != nil {
		t.Fatalf("parse ag-gateway.txt failed: %v", err)
	}
	if !parsedCfg.DisableTelemetry || parsedCfg.EnvEnc == "" || len(parsedCfg.Env) != 0 {
		t.Fatalf("expected encrypted envEnc only, got: %+v", parsedCfg)
	}
	decBytes, err := unprotect(parsedCfg.EnvEnc)
	if err != nil {
		t.Fatalf("unprotect envEnc failed: %v", err)
	}
	var decEnv map[string]string
	if err := json.Unmarshal(decBytes, &decEnv); err != nil {
		t.Fatalf("unmarshal decrypted env failed: %v", err)
	}
	if decEnv["AGY_LLM_GATEWAY_URL"] != "https://api.ohlaoai.com/v1" ||
		decEnv["AGY_LLM_GATEWAY_API_KEY"] != "sk-test-token-123" ||
		decEnv["AGY_LLM_GATEWAY_WIRE_PROTOCOL"] != "openai" {
		t.Fatalf("unexpected decrypted gateway config: %+v", decEnv)
	}

	if !restoreLegacyTokenIfBackedUp() {
		t.Fatalf("expected restoreLegacyTokenIfBackedUp to restore .bak-ag")
	}
	tokRaw, err := os.ReadFile(tokFile)
	if err != nil || string(tokRaw) != `{"orig":true}` || exists(tokFile+".bak-ag") {
		t.Fatalf("unexpected restored token state: raw=%q err=%v", string(tokRaw), err)
	}

	// 1. 默认无 feedUrl 时阻断官方更新
	setMu.Lock()
	oldFeed := cfg.FeedURL
	cfg.FeedURL = ""
	setMu.Unlock()
	defer func() {
		setMu.Lock()
		cfg.FeedURL = oldFeed
		setMu.Unlock()
	}()

	if err := protectAutoUpdate(fakeDir); err != nil {
		t.Fatalf("protectAutoUpdate(default) failed: %v", err)
	}
	updRaw, _ := os.ReadFile(filepath.Join(resDir, "app-update.yml"))
	if !strings.Contains(string(updRaw), "http://127.0.0.1:1/disabled-by-aghub/") {
		t.Fatalf("expected disabled placeholder feed, got %s", string(updRaw))
	}
	bakRaw, err := os.ReadFile(filepath.Join(resDir, "app-update.yml.google"))
	if err != nil || !bytes.Equal(bakRaw, origUpdContent) {
		t.Fatalf("expected original app-update.yml backed up, err=%v", err)
	}

	// 2. 配置自定义 feedUrl 时写入自定义通道且不覆盖原备份
	setMu.Lock()
	cfg.FeedURL = "https://cdn.ohlaoai.com/ag-feed/"
	setMu.Unlock()
	if err := protectAutoUpdate(fakeDir); err != nil {
		t.Fatalf("protectAutoUpdate(custom) failed: %v", err)
	}
	updRaw2, _ := os.ReadFile(filepath.Join(resDir, "app-update.yml"))
	if !strings.Contains(string(updRaw2), "https://cdn.ohlaoai.com/ag-feed/") {
		t.Fatalf("expected custom feed url, got %s", string(updRaw2))
	}
	bakRaw2, _ := os.ReadFile(filepath.Join(resDir, "app-update.yml.google"))
	if !bytes.Equal(bakRaw2, origUpdContent) {
		t.Fatalf("expected backup not overwritten")
	}

	// 3. 还原
	restoreAutoUpdate(fakeDir)
	restored, _ := os.ReadFile(filepath.Join(resDir, "app-update.yml"))
	if !bytes.Equal(restored, origUpdContent) {
		t.Fatalf("expected app-update.yml restored, got %s", string(restored))
	}
	if exists(filepath.Join(resDir, "app-update.yml.google")) {
		t.Fatalf("expected .google backup deleted after restore")
	}
}

func TestEnsureNode22DownloadVerifyAndExtract(t *testing.T) {
	// 归档格式按平台：Windows 为 zip（node.exe），Unix 为 tar.gz（bin/node）。
	suffix := nodeArchiveSuffix()
	archiveName := "node-v22.14.0" + suffix
	fakeNodeBin := []byte("MZ-fake-node22-binary-payload")
	var archiveBuf bytes.Buffer
	if strings.HasSuffix(suffix, ".zip") {
		zw := zip.NewWriter(&archiveBuf)
		f, err := zw.Create("node-v22.14.0-win-x64/node.exe")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(fakeNodeBin); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		gz := gzip.NewWriter(&archiveBuf)
		tw := tar.NewWriter(gz)
		entry := strings.TrimSuffix(archiveName, ".tar.gz") + "/bin/node"
		if err := tw.WriteHeader(&tar.Header{Name: entry, Mode: 0o755, Size: int64(len(fakeNodeBin))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(fakeNodeBin); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
	}
	archiveBytes := archiveBuf.Bytes()
	sum := sha256.Sum256(archiveBytes)
	hexSum := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SHASUMS256.txt":
			w.Write([]byte("deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef  node-v22.14.0-linux-x64.tar.xz\n"))
			w.Write([]byte(hexSum + "  " + archiveName + "\n"))
		case "/" + archiveName:
			w.Write(archiveBytes)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	zipURL, fname, gotSum, err := resolveNode22Zip(srv.URL)
	if err != nil {
		t.Fatalf("resolveNode22Zip failed: %v", err)
	}
	if fname != archiveName || gotSum != hexSum || zipURL != srv.URL+"/"+archiveName {
		t.Fatalf("unexpected resolve result: url=%s fname=%s sha=%s", zipURL, fname, gotSum)
	}

	nodeDir := filepath.Join(t.TempDir(), "node")
	t.Setenv("AG_NODE_DIR", nodeDir)
	dest := managedNodePath()

	// 1. SHA-256 篡改校验拒绝写入
	if err := installNode22FromURL(zipURL, strings.Repeat("0", 64), dest); err == nil {
		t.Fatalf("expected sha256 mismatch error")
	}
	if exists(dest) {
		t.Fatalf("expected dest not created on sha256 mismatch")
	}

	// 2. 正确 SHA-256 解压成功且 findNode 优先命中
	if err := installNode22FromURL(zipURL, gotSum, dest); err != nil {
		t.Fatalf("installNode22FromURL failed: %v", err)
	}
	gotBin, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(gotBin, fakeNodeBin) {
		t.Fatalf("extracted node binary mismatch: err=%v len=%d", err, len(gotBin))
	}
	if p := findNode(); p != dest {
		t.Fatalf("expected findNode() = %s, got %s", dest, p)
	}
}

func TestEmbeddedDefaultConfig(t *testing.T) {
	applyVendorEditionForTest(t)
	setMu.Lock()
	oldCfg := cfg
	cfg = settings{}
	setMu.Unlock()
	defer func() {
		setMu.Lock()
		cfg = oldCfg
		setMu.Unlock()
	}()

	applyConfigDefaults(defaultConfigJSON)
	if cfg.Endpoint != "https://api.ohlaoai.com" {
		t.Fatalf("unexpected embedded endpoint: %q", cfg.Endpoint)
	}
	if len(cfg.Endpoints) != 3 {
		t.Fatalf("expected 3 embedded endpoints (ohlaoai.com), got %v", cfg.Endpoints)
	}
	for _, ep := range cfg.Endpoints {
		if strings.HasSuffix(ep, "/ag") || strings.HasSuffix(ep, "/v1") {
			t.Fatalf("expected clean root URL on %q", ep)
		}
	}
	if cfg.DownloadURL != "" {
		t.Fatalf("expected empty downloadUrl in embedded config, got %q", cfg.DownloadURL)
	}
}

func TestAgyFastInstallAndUninstall(t *testing.T) {
	pluginsRoot := t.TempDir()
	t.Setenv("AG_PLUGINS_DIR", pluginsRoot)
	targetDir := agyFastDir()

	// 预先放一个用户自定义 AGENTS.local.md，确认重装不会丢失
	localRule := filepath.Join(targetDir, "rules", "AGENTS.local.md")
	if err := os.MkdirAll(filepath.Dir(localRule), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(localRule, []byte("# personal override\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fakeNode := `C:\Users\Test User\AppData\Roaming\AGHub\node\node.exe`
	if err := installAgyFastWithNode(fakeNode); err != nil {
		t.Fatalf("installAgyFastWithNode failed: %v", err)
	}
	if !agyFastInstalled() {
		t.Fatalf("expected agyFastInstalled()=true")
	}
	if v := agyFastVersion(); v == "" {
		t.Fatalf("expected non-empty agyFastVersion")
	}
	for _, rel := range []string{
		"plugin.json", "mcp_config.json", "hooks.json", "LICENSE",
		filepath.Join("rules", "AGENTS.md"),
		filepath.Join("assets", "logo.svg"),
		filepath.Join("dist", "mcp-server.mjs"),
		filepath.Join("dist", "session-start.mjs"),
		filepath.Join("dist", "updater.mjs"),
		filepath.Join("scripts", "install.mjs"),
	} {
		if !exists(filepath.Join(targetDir, rel)) {
			t.Fatalf("expected %s to exist after install", rel)
		}
	}

	mcpRaw, err := os.ReadFile(filepath.Join(targetDir, "mcp_config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var mcpParsed struct {
		McpServers map[string]struct {
			Command string `json:"command"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(mcpRaw, &mcpParsed); err != nil || mcpParsed.McpServers["fast"].Command != fakeNode {
		t.Fatalf("expected mcp_config command=%q, err=%v raw=%s", fakeNode, err, string(mcpRaw))
	}

	hooksRaw, err := os.ReadFile(filepath.Join(targetDir, "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var hooksParsed map[string]map[string][]struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(hooksRaw, &hooksParsed); err != nil {
		t.Fatalf("parse hooks.json failed: %v", err)
	}
	hookCmd := hooksParsed["agy-fast-snapshot"]["SessionStart"][0].Command
	if !strings.Contains(hookCmd, fakeNode) || !strings.Contains(hookCmd, " -e ") {
		t.Fatalf("expected injected node path in hooks.json command, got %s", hookCmd)
	}

	if gotRule, err := os.ReadFile(localRule); err != nil || string(gotRule) != "# personal override\n" {
		t.Fatalf("expected AGENTS.local.md preserved, err=%v", err)
	}

	runAgyFastUninstall()
	if agyFastInstalled() || exists(targetDir) {
		t.Fatalf("expected agy-fast directory removed on uninstall")
	}
}

func TestFetchKeyBillingNormalization(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/usage" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("content-type", "application/json")
		switch r.Header.Get("Authorization") {
		case "Bearer sk-wallet-ok":
			w.Write([]byte(`{"balance":18.42}`))
		case "Bearer sk-wallet-zero":
			w.Write([]byte(`{"balance":0}`))
		case "Bearer sk-sub":
			w.Write([]byte(`{"planName":"Pro 月卡","balance":5.5,"subscription":{"daily_usage_usd":1.2,"daily_limit_usd":10,"monthly_usage_usd":12,"monthly_limit_usd":100}}`))
		case "Bearer sk-quota":
			w.Write([]byte(`{"mode":"quota_limited","status":"quota_exhausted","isValid":false,"days_until_expiry":3,"quota":{"used":50,"limit":50,"remaining":0}}`))
		default:
			w.WriteHeader(401)
			w.Write([]byte(`{"error":"invalid key"}`))
		}
	}))
	defer srv.Close()

	b1 := fetchKeyBilling(srv.URL, "sk-wallet-ok")
	if !b1.OK || b1.Status != "active" || b1.Primary != "余额 $18.42" || b1.NeedsTopup {
		t.Fatalf("unexpected wallet ok billing: %+v", b1)
	}
	b2 := fetchKeyBilling(srv.URL, "sk-wallet-zero")
	if !b2.OK || b2.Status != "exhausted" || !b2.NeedsTopup || b2.Primary != "余额 $0.00" {
		t.Fatalf("unexpected wallet zero billing: %+v", b2)
	}
	b3 := fetchKeyBilling(srv.URL, "sk-sub")
	if !b3.OK || b3.PlanName != "Pro 月卡" || b3.Status != "active" || !strings.Contains(b3.Primary, "$1.20/$10.00") || !strings.Contains(b3.Detail, "钱包 $5.50") {
		t.Fatalf("unexpected sub billing: %+v", b3)
	}
	b4 := fetchKeyBilling(srv.URL, "sk-quota")
	if !b4.OK || b4.Status != "exhausted" || !b4.NeedsTopup || !strings.Contains(b4.Detail, "剩余 3 天") {
		t.Fatalf("unexpected quota billing: %+v", b4)
	}
	b5 := fetchKeyBilling(srv.URL, "sk-invalid")
	if b5.OK || b5.Error == "" {
		t.Fatalf("expected 401 error summary, got %+v", b5)
	}
}

func TestSwitchOfficialModePreservesKeysAndRestoresLS(t *testing.T) {
	applyVendorEditionForTest(t)
	tmp := t.TempDir()
	t.Setenv("AG_NO_KILL", "1")
	tokFile := filepath.Join(tmp, "home", ".gemini", "jetski-standalone-oauth-token")
	t.Setenv("AG_TOKEN_FILE", tokFile)

	fakeDir := filepath.Join(tmp, "Antigravity")
	binDir := filepath.Join(fakeDir, "resources", "bin")
	resDir := filepath.Join(fakeDir, "resources")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	origLS := []byte("official-ls-v1.11.0")
	if err := os.WriteFile(lsPathForTest(fakeDir), origLS, 0o644); err != nil {
		t.Fatal(err)
	}
	origUpd := []byte("provider: generic\nurl: https://official.example/manifest/\n")
	if err := os.WriteFile(filepath.Join(resDir, "app-update.yml"), origUpd, 0o644); err != nil {
		t.Fatal(err)
	}

	if changed, err := applyShim(fakeDir); err != nil || !changed {
		t.Fatalf("applyShim failed: changed=%v err=%v", changed, err)
	}
	if _, err := writeGatewayConfig(fakeDir, "https://api.ohlaoai.com", "sk-keep-me"); err != nil {
		t.Fatal(err)
	}
	if err := protectAutoUpdate(fakeDir); err != nil {
		t.Fatal(err)
	}

	setMu.Lock()
	oldKeys, oldID, oldMode := cfg.Keys, cfg.CurrentID, cfg.Mode
	cfg.Keys = []keyEntry{{ID: "k1", Key: "sk-keep-me"}}
	cfg.CurrentID = "k1"
	cfg.Mode = "official"
	setMu.Unlock()
	defer func() {
		setMu.Lock()
		cfg.Keys, cfg.CurrentID, cfg.Mode = oldKeys, oldID, oldMode
		setMu.Unlock()
	}()

	changed, err := disableGatewayForOfficial(fakeDir)
	if err != nil || !changed {
		t.Fatalf("disableGatewayForOfficial failed: changed=%v err=%v", changed, err)
	}
	gotLS, err := os.ReadFile(lsPathForTest(fakeDir))
	if err != nil || !bytes.Equal(gotLS, origLS) {
		t.Fatalf("expected original LS restored, err=%v", err)
	}
	if exists(origLSPathForTest(fakeDir)) {
		t.Fatalf("expected original language_server backup removed")
	}
	if exists(filepath.Join(binDir, "ag-gateway.txt")) {
		t.Fatalf("expected ag-gateway.txt removed")
	}
	gotUpd, _ := os.ReadFile(filepath.Join(resDir, "app-update.yml"))
	if !bytes.Equal(gotUpd, origUpd) || exists(filepath.Join(resDir, "app-update.yml.google")) {
		t.Fatalf("expected app-update.yml restored and .google backup removed")
	}
	setMu.Lock()
	keysLen := len(cfg.Keys)
	setMu.Unlock()
	if keysLen != 1 {
		t.Fatalf("expected saved keys preserved, got len=%d", keysLen)
	}

	changed2, err := disableGatewayForOfficial(fakeDir)
	if err != nil || changed2 {
		t.Fatalf("expected idempotent disableGatewayForOfficial changed=false, got changed=%v err=%v", changed2, err)
	}
}

func TestSecurityMiddlewareAndOpenValidation(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", serveIndexHTML)
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/open", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/hotkey", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/insights/handoff", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/cockpit/snapshot/undo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/skins/diy", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/workshop/items", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/account/state", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/account/keys/create", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/insights/session", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/pet/events", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/pet/status", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/profile/export", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})
	mux.HandleFunc("/api/doctor/heal/preview", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	})

	hostAddr := "127.0.0.1:43210"
	handler := withSecurity(hostAddr, mux)

	doReq := func(method, target, host, origin, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		req.Host = host
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if token != "" {
			req.Header.Set("X-AG-Token", token)
		}
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		return rr
	}

	if rr := doReq("GET", "/api/state", hostAddr, "", ""); rr.Code != 403 {
		t.Fatalf("expected 403 without token, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/state", hostAddr, "", "wrong-token"); rr.Code != 403 {
		t.Fatalf("expected 403 with wrong token, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/state", hostAddr, "https://evil.example", sessionToken); rr.Code != 403 {
		t.Fatalf("expected 403 with evil origin, got %d", rr.Code)
	}
	if rr := doReq("GET", "/", "evil.example", "", ""); rr.Code != 403 {
		t.Fatalf("expected 403 with DNS rebinding host, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/open?u=/log", hostAddr, "", sessionToken); rr.Code != 405 {
		t.Fatalf("expected 405 for GET /api/open, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/hotkey", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for GET /api/hotkey, got %d", rr.Code)
	}
	if rr := doReq("POST", "/api/hotkey", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for POST /api/hotkey, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/pet/events?token="+sessionToken, hostAddr, "", ""); rr.Code != 200 {
		t.Fatalf("expected 200 for EventSource GET /api/pet/events?token=..., got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/pet/events", hostAddr, "", ""); rr.Code != 403 {
		t.Fatalf("expected 403 for unauthenticated GET /api/pet/events, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/insights/session?id=s1", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for GET /api/insights/session, got %d", rr.Code)
	}
	if rr := doReq("POST", "/api/insights/session?id=s1", hostAddr, "", sessionToken); rr.Code != 405 {
		t.Fatalf("expected 405 for POST /api/insights/session, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/profile/export", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for GET /api/profile/export, got %d", rr.Code)
	}
	if rr := doReq("POST", "/api/profile/export", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for POST /api/profile/export, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/doctor/heal/preview", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for GET /api/doctor/heal/preview, got %d", rr.Code)
	}
	if rr := doReq("PUT", "/api/hotkey", hostAddr, "", sessionToken); rr.Code != 405 {
		t.Fatalf("expected 405 for PUT /api/hotkey, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/insights/handoff?client=claude&id=s1", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for GET /api/insights/handoff, got %d", rr.Code)
	}
	if rr := doReq("POST", "/api/insights/handoff", hostAddr, "", sessionToken); rr.Code != 405 {
		t.Fatalf("expected 405 for POST /api/insights/handoff, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/cockpit/snapshot/undo", hostAddr, "", sessionToken); rr.Code != 405 {
		t.Fatalf("expected 405 for GET /api/cockpit/snapshot/undo, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/skins/diy", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for GET /api/skins/diy, got %d", rr.Code)
	}
	if rr := doReq("POST", "/api/skins/diy", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for POST /api/skins/diy, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/workshop/items", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for GET /api/workshop/items, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/account/state", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for GET /api/account/state, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/account/keys/create", hostAddr, "", sessionToken); rr.Code != 405 {
		t.Fatalf("expected 405 for GET /api/account/keys/create, got %d", rr.Code)
	}
	if rr := doReq("POST", "/api/account/keys/create", hostAddr, "", sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for POST /api/account/keys/create, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/state", hostAddr, "http://"+hostAddr, sessionToken); rr.Code != 200 {
		t.Fatalf("expected 200 for valid /api/state, got %d", rr.Code)
	}
	if rr := doReq("GET", "/api/events?token="+sessionToken, hostAddr, "", ""); rr.Code != 200 {
		t.Fatalf("expected 200 for /api/events with query token, got %d", rr.Code)
	}
	if rr := doReq("GET", "/", hostAddr, "", ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), sessionToken) || rr.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("expected index HTML with injected token and CSP, code=%d", rr.Code)
	}

	if got, ok := validateOpenTarget("/log"); !ok || got != logPath() {
		t.Fatalf("expected /log allowed, got ok=%v target=%q", ok, got)
	}
	if got, ok := validateOpenTarget("https://ohlaoai.com/"); !ok || got != "https://ohlaoai.com/" {
		t.Fatalf("expected https URL allowed, got ok=%v target=%q", ok, got)
	}
	for _, bad := range []string{"", "file:///C:/Windows/win.ini", "http://example.com", `\\127.0.0.1\c$`, "javascript:alert(1)", "https://ohlaoai.com/\n"} {
		if _, ok := validateOpenTarget(bad); ok {
			t.Fatalf("expected validateOpenTarget(%q) to reject", bad)
		}
	}
}

func TestRedactSecretsAndPinWhitelist(t *testing.T) {
	redacted := redactSecrets("Authorization: Bearer sk-secretkey12345678 failed and Bearer abcdefgh12345")
	if strings.Contains(redacted, "sk-secretkey12345678") || strings.Contains(redacted, "abcdefgh12345") {
		t.Fatalf("expected secrets redacted, got %q", redacted)
	}

	tmpAppData := t.TempDir()
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("AG_APPDATA", tmpAppData)
	setMu.Lock()
	oldCfg := cfg
	cfg.Endpoints = []string{"https://api.ohlaoai.com", "https://cn.ohlaoai.com"}
	cfg.RegisterURLs = []string{"https://ohlaoai.com/"}
	cfg.Keys = []keyEntry{{ID: "k1", Key: "sk-dpapi-persist-9999"}}
	cfg.CurrentID = "k1"
	cfg.Mode = "official"
	setMu.Unlock()
	defer func() {
		setMu.Lock()
		cfg = oldCfg
		setMu.Unlock()
	}()

	reqBad := httptest.NewRequest("POST", "/api/pin", strings.NewReader(`{"URL":"https://evil.example","Kind":"endpoint"}`))
	rrBad := httptest.NewRecorder()
	apiPin(rrBad, reqBad)
	if rrBad.Code != 400 {
		t.Fatalf("expected 400 for non-whitelist endpoint pin, got %d", rrBad.Code)
	}

	reqOk := httptest.NewRequest("POST", "/api/pin", strings.NewReader(`{"URL":"https://api.ohlaoai.com","Kind":"endpoint"}`))
	rrOk := httptest.NewRecorder()
	apiPin(rrOk, reqOk)
	if rrOk.Code != 200 {
		t.Fatalf("expected 200 for whitelist endpoint pin, got %d", rrOk.Code)
	}

	// 验证 settings.json 零明文且 Mode 字段被持久化
	rawSet, err := os.ReadFile(filepath.Join(tmpAppData, appName, "settings.json"))
	if err != nil {
		t.Fatalf("read settings.json failed: %v", err)
	}
	if strings.Contains(string(rawSet), "sk-dpapi-persist-9999") {
		t.Fatalf("settings.json leaked plaintext key: %s", string(rawSet))
	}
	setMu.Lock()
	cfg = settings{}
	setMu.Unlock()
	loadSettings()
	if activeMode() != "official" || currentKey() != "sk-dpapi-persist-9999" {
		t.Fatalf("expected mode=official and decrypted key restored, got mode=%s key=%q", activeMode(), currentKey())
	}
}

func TestSaveLoadSettingsConcurrentMapSafetyAndReset(t *testing.T) {
	tmpAppData := t.TempDir()
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("AG_APPDATA", tmpAppData)

	setMu.Lock()
	oldCfg := cloneSettingsLocked()
	cfg = settings{
		Endpoint:  "https://api.ohlaoai.com",
		Keys:      []keyEntry{{ID: "k1", Key: "test_placeholder", Label: "primary"}},
		CurrentID: "k1",
	}
	setMu.Unlock()
	defer func() {
		setMu.Lock()
		cfg = oldCfg
		setMu.Unlock()
	}()

	// 1. 先保存空绑定 Map 的初始快照 settings.json
	saveSettings()

	// 2. 并发执行 saveSettings / loadSettings / Map 读写，验证 -race 下零 DATA RACE、零 panic
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				setMu.Lock()
				if cfg.PlatformKeys == nil {
					cfg.PlatformKeys = map[string]string{}
				}
				if cfg.PlatformModes == nil {
					cfg.PlatformModes = map[string]string{}
				}
				if cfg.PlatformProtos == nil {
					cfg.PlatformProtos = map[string]string{}
				}
				if cfg.PlatformModels == nil {
					cfg.PlatformModels = map[string]string{}
				}
				if cfg.ClaudeSlots == nil {
					cfg.ClaudeSlots = map[string]string{}
				}
				cfg.PlatformKeys["claude"] = "k1"
				cfg.PlatformModes["codex"] = "gateway"
				cfg.PlatformProtos["opencode"] = "responses"
				cfg.PlatformModels["claude"] = "claude-opus-4-6"
				cfg.ClaudeSlots["opus"] = "claude-opus-4-6"
				setMu.Unlock()

				if j%4 == 0 {
					saveSettings()
				}
				if j == 0 && worker < 2 {
					rr := httptest.NewRecorder()
					req := httptest.NewRequest("GET", "/api/state", nil)
					apiState(rr, req)
				} else {
					setMu.Lock()
					snap := cloneSettingsLocked()
					setMu.Unlock()
					_, _ = json.Marshal(snap)
				}
			}
		}(i)
	}
	wg.Wait()

	// 3. 写入不含 PlatformKeys/Models/Slots 的初始快照后再向内存注入脏键，验证 loadSettings() 完整清空残留 Map
	cleanJSON := []byte(`{"endpoint":"https://api.ohlaoai.com","mode":"gateway"}`)
	if err := os.MkdirAll(filepath.Join(tmpAppData, appName), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpAppData, appName, "settings.json"), cleanJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	setMu.Lock()
	cfg.PlatformKeys = map[string]string{"claude": "k1", "codex": "k1"}
	cfg.PlatformModels = map[string]string{"claude": "gpt-5.4"}
	cfg.ClaudeSlots = map[string]string{"opus": "gpt-5.4"}
	setMu.Unlock()

	loadSettings()

	setMu.Lock()
	gotSnap := cloneSettingsLocked()
	setMu.Unlock()
	if len(gotSnap.PlatformKeys) != 0 || len(gotSnap.PlatformModels) != 0 || len(gotSnap.ClaudeSlots) != 0 {
		t.Fatalf("expected loadSettings() to clear stale maps, got keys=%v models=%v slots=%v",
			gotSnap.PlatformKeys, gotSnap.PlatformModels, gotSnap.ClaudeSlots)
	}
}

func TestWindowsCLISelfUpgradeGuardAndProtocolTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		if k, isCLI := platformAssetKeyForExe(`C:\Users\Admin\Desktop\ohlao.exe`); !isCLI || !strings.HasSuffix(k, "-cli") {
			t.Fatalf("expected ohlao.exe to map to *-cli asset key, got key=%q isCLI=%v", k, isCLI)
		}
		if k, isCLI := platformAssetKeyForExe(`C:\Users\Admin\Desktop\OHLAO 助手.exe`); isCLI || strings.HasSuffix(k, "-cli") {
			t.Fatalf("expected GUI exe to map to standard GUI asset key, got key=%q isCLI=%v", k, isCLI)
		}

		dir := t.TempDir()
		cliExe := filepath.Join(dir, "ohlao.exe")
		guiExe := filepath.Join(dir, "OHLAO 助手.exe")
		if err := os.WriteFile(cliExe, []byte("cli"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := resolveProtocolTargetExe(cliExe); got != cliExe {
			t.Fatalf("without GUI sibling expected %q, got %q", cliExe, got)
		}
		if err := os.WriteFile(guiExe, []byte("gui"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := resolveProtocolTargetExe(cliExe); got != guiExe {
			t.Fatalf("with GUI sibling expected %q, got %q", guiExe, got)
		}
	}
}

func TestInsightsHandoffRouteAndStdioWorker(t *testing.T) {
	defer stopInsightsWorker()

	reqMissing := httptest.NewRequest("GET", "/api/insights/handoff?client=claude", nil)
	rrMissing := httptest.NewRecorder()
	apiInsightsHandoff(rrMissing, reqMissing)
	if rrMissing.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when session id missing, got %d", rrMissing.Code)
	}

	node := findNode()
	if node == "" {
		t.Skip("node not installed in test env")
	}
	tmpAppData := t.TempDir()
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("XDG_CONFIG_HOME", tmpAppData)
	scriptPath, err := ensureInsightsRuntimeScript()
	if err != nil {
		t.Fatalf("ensureInsightsRuntimeScript failed: %v", err)
	}

	tmpHome := t.TempDir()
	projDir := filepath.Join(tmpHome, ".claude", "projects", "demo-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sessFile := filepath.Join(projDir, "sess-handoff-1.jsonl")
	lines := strings.Join([]string{
		`{"type":"user","cwd":"/workspace/demo","message":{"role":"user","content":"Implement handoff bridge and strip Authorization: Bearer demo_secret_tok_999"}}`,
		`{"type":"assistant","cwd":"/workspace/demo","message":{"role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/workspace/demo/main.go"}},{"type":"text","text":"Updated main.go route wiring."}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(sessFile, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := callInsightsWorkerAction(node, scriptPath, "handoff", insightsHandoffOpts{
		Client:     "claude",
		ID:         "sess-handoff-1",
		CustomHome: tmpHome,
	})
	if err != nil {
		t.Fatalf("callInsightsWorkerAction handoff failed: %v", err)
	}
	okVal, _ := res["ok"].(bool)
	md, _ := res["markdown"].(string)
	if !okVal || md == "" {
		t.Fatalf("expected ok=true and non-empty markdown, got %+v", res)
	}
	if strings.Contains(md, "demo_secret_tok_999") {
		t.Fatalf("expected bearer token redacted in handoff markdown: %s", md)
	}
}

func TestV240BootstrapRoutesSecurityGateAndCLI(t *testing.T) {
	tmp := setupCockpitTestEnv(t)
	t.Setenv("AG_NO_KILL", "1")
	t.Setenv("AG_INSTALL_DIR", filepath.Join(tmp, "no-ag"))
	t.Setenv("PATH", filepath.Join(tmp, "empty-bin"))
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "Local"))
	t.Setenv("OHLAO_RUNTIME_DIR", filepath.Join(tmp, "runtime"))
	t.Setenv("OHLAO_APPS_DIR", filepath.Join(tmp, "apps"))
	t.Setenv("OHLAO_DL_CACHE_DIR", filepath.Join(tmp, "dl-cache"))
	t.Setenv("OHLAO_SOUND_MUTE", "1")

	mux := buildMux()
	h := withSecurity("127.0.0.1:9999", mux)

	getPaths := []string{
		"/api/bootstrap/prereqs",
		"/api/bootstrap/catalog",
		"/api/bootstrap/jobs",
		"/api/tidy/scan",
	}
	postPaths := []string{
		"/api/bootstrap/prereq",
		"/api/bootstrap/install",
		"/api/bootstrap/cancel",
		"/api/bootstrap/launch",
		"/api/bootstrap/hello-test",
		"/api/tidy/apply",
		"/api/tidy/workspace",
		"/api/skins/pick-file",
		"/api/workshop/uninstall",
	}

	// 1. Missing X-AG-Token must return 403 Forbidden on all 8 routes
	for _, p := range getPaths {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9999"+p, nil)
		req.Host = "127.0.0.1:9999"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("GET %s without token expected 403, got %d", p, rec.Code)
		}
	}
	for _, p := range postPaths {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9999"+p, bytes.NewBufferString(`{}`))
		req.Host = "127.0.0.1:9999"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST %s without token expected 403, got %d", p, rec.Code)
		}
	}

	// 2. Wrong HTTP method must return 405 Method Not Allowed
	for _, p := range getPaths {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9999"+p, bytes.NewBufferString(`{}`))
		req.Host = "127.0.0.1:9999"
		req.Header.Set("X-AG-Token", sessionToken)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST on GET-only %s expected 405, got %d", p, rec.Code)
		}
	}
	for _, p := range postPaths {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9999"+p, nil)
		req.Host = "127.0.0.1:9999"
		req.Header.Set("X-AG-Token", sessionToken)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET on POST-only %s expected 405, got %d", p, rec.Code)
		}
	}

	// 3. Evil Origin or Host header must return 403 Forbidden
	evilReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9999/api/bootstrap/catalog", nil)
	evilReq.Host = "127.0.0.1:9999"
	evilReq.Header.Set("Origin", "https://evil.example.com")
	evilReq.Header.Set("X-AG-Token", sessionToken)
	evilRec := httptest.NewRecorder()
	h.ServeHTTP(evilRec, evilReq)
	if evilRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin request, got %d", evilRec.Code)
	}

	// 4. Valid GET token requests return 200 OK with valid JSON
	for _, p := range getPaths {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9999"+p, nil)
		req.Host = "127.0.0.1:9999"
		req.Header.Set("X-AG-Token", sessionToken)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s with valid token expected 200, got %d (%s)", p, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out["ok"] != true {
			t.Fatalf("GET %s returned invalid payload: err=%v body=%s", p, err, rec.Body.String())
		}
	}

	// 4b. v2.5.0 GET /api/skins/wallpaper-preview security gates (403 without token, 405 on POST, 200 PNG with ?token=)
	wpNoTokReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9999/api/skins/wallpaper-preview?id=frost-gold-atelier", nil)
	wpNoTokReq.Host = "127.0.0.1:9999"
	wpNoTokRec := httptest.NewRecorder()
	h.ServeHTTP(wpNoTokRec, wpNoTokReq)
	if wpNoTokRec.Code != http.StatusForbidden {
		t.Fatalf("GET /api/skins/wallpaper-preview without token expected 403, got %d", wpNoTokRec.Code)
	}

	// 4c. GET /api/official-accounts/oauth/status security gates (403 without token, 405 on POST, reaches handler on GET -> 400 when sessionId missing)
	oauthNoTokReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9999/api/official-accounts/oauth/status", nil)
	oauthNoTokReq.Host = "127.0.0.1:9999"
	oauthNoTokRec := httptest.NewRecorder()
	h.ServeHTTP(oauthNoTokRec, oauthNoTokReq)
	if oauthNoTokRec.Code != http.StatusForbidden {
		t.Fatalf("GET /api/official-accounts/oauth/status without token expected 403, got %d", oauthNoTokRec.Code)
	}
	oauthPostReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9999/api/official-accounts/oauth/status", bytes.NewBufferString(`{}`))
	oauthPostReq.Host = "127.0.0.1:9999"
	oauthPostReq.Header.Set("X-AG-Token", sessionToken)
	oauthPostRec := httptest.NewRecorder()
	h.ServeHTTP(oauthPostRec, oauthPostReq)
	if oauthPostRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/official-accounts/oauth/status expected 405, got %d", oauthPostRec.Code)
	}
	oauthGetReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9999/api/official-accounts/oauth/status", nil)
	oauthGetReq.Host = "127.0.0.1:9999"
	oauthGetReq.Header.Set("X-AG-Token", sessionToken)
	oauthGetRec := httptest.NewRecorder()
	h.ServeHTTP(oauthGetRec, oauthGetReq)
	if oauthGetRec.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/official-accounts/oauth/status without sessionId expected 400 (not 405), got %d (%s)", oauthGetRec.Code, oauthGetRec.Body.String())
	}

	wpPostReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9999/api/skins/wallpaper-preview?id=frost-gold-atelier", bytes.NewBufferString(`{}`))
	wpPostReq.Host = "127.0.0.1:9999"
	wpPostReq.Header.Set("X-AG-Token", sessionToken)
	wpPostRec := httptest.NewRecorder()
	h.ServeHTTP(wpPostRec, wpPostReq)
	if wpPostRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/skins/wallpaper-preview expected 405, got %d", wpPostRec.Code)
	}

	wpOkReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9999/api/skins/wallpaper-preview?id=frost-gold-atelier&token="+sessionToken, nil)
	wpOkReq.Host = "127.0.0.1:9999"
	wpOkRec := httptest.NewRecorder()
	h.ServeHTTP(wpOkRec, wpOkReq)
	if wpOkRec.Code != http.StatusOK || !strings.Contains(wpOkRec.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("GET /api/skins/wallpaper-preview with ?token= expected 200 image/png, got %d (%s)", wpOkRec.Code, wpOkRec.Header().Get("Content-Type"))
	}

	// 5. CLI subcommands: install --list, unknown app rejection, and hello-test against loopback gateway
	if code := cliBootstrapInstall([]string{"--list", "--json"}); code != 0 {
		t.Fatalf("cliBootstrapInstall --list expected exit 0, got %d", code)
	}
	if code := cliBootstrapInstall([]string{"evil;calc.exe"}); code == 0 {
		t.Fatalf("cliBootstrapInstall with unknown appId must fail")
	}

	helloSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"model":"claude-haiku-4-5-20251001","choices":[{"message":{"content":"嗨！欢迎来到 OHLAO AI 世界！"}}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer helloSrv.Close()

	setMu.Lock()
	oldCfg := cloneSettingsLocked()
	cfg.Endpoint = helloSrv.URL
	cfg.PinnedEndpoint = helloSrv.URL
	cfg.Endpoints = []string{helloSrv.URL}
	cfg.Keys = []keyEntry{{ID: "k_hello", Key: "sk-hello-test-redacted-9999", Label: "新手体验组"}}
	cfg.CurrentID = "k_hello"
	setMu.Unlock()
	saveSettings()
	defer func() {
		setMu.Lock()
		cfg = oldCfg
		setMu.Unlock()
	}()

	// Verify POST /api/bootstrap/hello-test returns 200 ok=true and zero plaintext key
	helloReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9999/api/bootstrap/hello-test", bytes.NewBufferString(`{}`))
	helloReq.Host = "127.0.0.1:9999"
	helloReq.Header.Set("X-AG-Token", sessionToken)
	helloRec := httptest.NewRecorder()
	h.ServeHTTP(helloRec, helloReq)
	if helloRec.Code != http.StatusOK {
		t.Fatalf("POST /api/bootstrap/hello-test expected 200, got %d (%s)", helloRec.Code, helloRec.Body.String())
	}
	if strings.Contains(helloRec.Body.String(), "sk-hello-test-redacted-9999") {
		t.Fatalf("hello-test response leaked plaintext key: %s", helloRec.Body.String())
	}
	var helloOut map[string]any
	_ = json.Unmarshal(helloRec.Body.Bytes(), &helloOut)
	if helloOut["ok"] != true {
		t.Fatalf("expected hello-test ok=true, got %+v", helloOut)
	}

	if code := cliBootstrapHello([]string{"--json"}); code != 0 {
		t.Fatalf("cliBootstrapHello expected exit 0, got %d", code)
	}

	// Verify cliBootstrapLaunch works with fake Nisoo executable in managed apps dir
	fakeNisooDir := filepath.Join(tmp, "apps", "nisoo")
	if err := os.MkdirAll(fakeNisooDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeExeName := "nisoo"
	if runtime.GOOS == "windows" {
		fakeExeName = "Nisoo.exe"
	} else if runtime.GOOS == "darwin" {
		fakeNisooDir = filepath.Join(tmp, "apps")
		fakeExeName = "Nisoo.app"
	}
	fakeExe := filepath.Join(fakeNisooDir, fakeExeName)
	if err := os.WriteFile(fakeExe, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	installer.BootstrapHookMu.Lock()
	prevCfgHook := installer.BootstrapConfigurePlatformHook
	prevCfgCustom := installer.BootstrapConfigureHookCustom
	prevDetHook := installer.BootstrapDetectExecutableHook
	installer.BootstrapHookMu.Unlock()
	RegisterBootstrapPlatformHooks(nil, func(pid string) string {
		if pid == "nisoo" {
			return fakeExe
		}
		return DetectPlatformExecutable(pid)
	})
	defer func() {
		installer.BootstrapHookMu.Lock()
		installer.BootstrapConfigurePlatformHook = prevCfgHook
		installer.BootstrapConfigureHookCustom = prevCfgCustom
		installer.BootstrapDetectExecutableHook = prevDetHook
		installer.BootstrapHookMu.Unlock()
	}()

	if code := cliBootstrapLaunch([]string{"nisoo", "--json"}); code != 0 {
		t.Fatalf("cliBootstrapLaunch nisoo expected exit 0, got %d", code)
	}
	if code := cliTidy([]string{"--json"}); code != 0 {
		t.Fatalf("cliTidy --json expected exit 0, got %d", code)
	}

	// 6. Verify validateOpenTarget whitelists all official desktop/mobile HTTPS download hosts & blocks untrusted hosts
	for _, okURL := range []string{
		"https://claude.ai/download",
		"https://claude.com/product/claude-code",
		"https://openai.com/codex/",
		"https://opencode.ai/download",
		"https://antigravity.google/download/",
		"https://www.cursor.com/downloads",
		"https://code.visualstudio.com/Download",
		"https://zed.dev/download",
		"https://factory.ai",
		"https://www.codebuddy.ai",
		"https://www.kimi.com/code",
		"https://aider.chat/",
		"https://www.cherry-ai.com/download",
		"https://chatboxai.app/zh#download",
		"https://github.com/margetrp-hub/nisoo/releases/latest",
		"https://opencat.app",
		"https://usemagpie.ai",
		"https://ai.google.dev",
		"https://craft.ohlaoai.com/",
		"/log",
	} {
		if _, ok := validateOpenTarget(okURL); !ok {
			t.Fatalf("expected validateOpenTarget(%q) to be allowed", okURL)
		}
	}
	for _, badURL := range []string{
		"http://claude.ai/download",
		"https://evil-phishing.example.com/setup.exe",
		"https://user:pass@github.com/margetrp-hub/nisoo",
		"javascript:alert(1)",
	} {
		if _, ok := validateOpenTarget(badURL); ok {
			t.Fatalf("expected validateOpenTarget(%q) to be rejected", badURL)
		}
	}
}

func TestBuildIsolatedAgentEnvNewCCSAgents(t *testing.T) {
	base := []string{"PATH=/usr/bin", "OPENAI_MODEL=stale-model", "AIDER_MODEL=stale-aider"}
	for _, agent := range []string{"openclaw", "droid", "qwen", "codebuddy", "kimi", "aider"} {
		got := buildIsolatedAgentEnv(base, agent, "https://api.ohlaoai.com/", "sk-iso-test-1234", "gpt-5.4")
		envMap := map[string]string{}
		for _, kv := range got {
			if idx := strings.IndexByte(kv, '='); idx > 0 {
				envMap[kv[:idx]] = kv[idx+1:]
			}
		}
		if envMap["OPENAI_BASE_URL"] != "https://api.ohlaoai.com/v1" || envMap["OPENAI_API_BASE"] != "https://api.ohlaoai.com/v1" {
			t.Fatalf("%s missing OPENAI_BASE_URL/OPENAI_API_BASE: %+v", agent, envMap)
		}
		if envMap["OPENAI_API_KEY"] != "sk-iso-test-1234" || envMap["ANTHROPIC_AUTH_TOKEN"] != "sk-iso-test-1234" || envMap["OHLAO_API_KEY"] != "sk-iso-test-1234" {
			t.Fatalf("%s missing isolated API keys: %+v", agent, envMap)
		}
		if envMap["OPENAI_MODEL"] != "gpt-5.4" || envMap["ANTHROPIC_MODEL"] != "gpt-5.4" {
			t.Fatalf("%s expected OPENAI_MODEL & ANTHROPIC_MODEL = gpt-5.4, got %+v", agent, envMap)
		}
		if agent == "aider" && envMap["AIDER_MODEL"] != "openai/gpt-5.4" {
			t.Fatalf("aider expected AIDER_MODEL=openai/gpt-5.4, got %q", envMap["AIDER_MODEL"])
		}
	}
}

func TestDomainSplitWorkshopAndNisooCV(t *testing.T) {
	sub := "craft"
	retiredHost := "https://" + sub + ".retired-workshop.invalid"
	if _, ok := validateOpenTarget(retiredHost + "/"); ok {
		t.Fatalf("retired workshop domain must be removed from validateOpenTarget")
	}
	if isAllowedWorkshopURL(retiredHost + "/assistant-index.json") {
		t.Fatalf("retired workshop domain must be rejected by isAllowedWorkshopURL")
	}
	if _, err := validateWhitelistedProfileURL(retiredHost + "/profiles/p.json"); err == nil {
		t.Fatalf("retired workshop domain must be rejected by validateWhitelistedProfileURL")
	}
	for _, mustAllow := range []string{
		"https://craft.ohlaoai.com/",
		"https://nisoogo.cv/",
		"https://www.nisoogo.cv/",
		"https://craft.nisoogo.cv/",
		"https://ohlaoai.com",
		"https://api.ohlaoai.com",
		"https://cn.ohlaoai.com",
		"https://studio.ohlaoai.com",
		"https://mail.ohlaoai.com",
	} {
		if _, ok := validateOpenTarget(mustAllow); !ok {
			t.Fatalf("expected %s to remain allowed in validateOpenTarget", mustAllow)
		}
	}
	if !isAllowedWorkshopURL("https://craft.ohlaoai.com/assistant-index.json") {
		t.Fatalf("expected craft.ohlaoai.com allowed in isAllowedWorkshopURL")
	}
	if _, err := validateWhitelistedProfileURL("https://craft.ohlaoai.com/profiles/p.json"); err != nil {
		t.Fatalf("expected craft.ohlaoai.com allowed in validateWhitelistedProfileURL: %v", err)
	}
}

func TestLegacySettingsAutoMergeOhlaoaiNodesAndPinRegister(t *testing.T) {
	applyVendorEditionForTest(t)
	tmp := t.TempDir()
	t.Setenv("AG_APPDATA", tmp)
	t.Setenv("APPDATA", tmp)
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)

	setMu.Lock()
	origCfg := cloneSettingsLocked()
	setMu.Unlock()
	defer func() {
		setMu.Lock()
		cfg = origCfg
		setMu.Unlock()
	}()

	settingsPath := filepath.Join(appData(), appName, "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 模拟老版本升级上来的 settings.json（含已下线历史旧节点 + 残留本地回环地址 + 误入全局的官方直连域名 + 1 个已登记自定义站点）
	legacyJSON := `{
  "endpoint": "http://127.0.0.1:18090",
  "customSites": [
    "https://custom-relay.example.com",
    "https://api.openai.com",
    "https://api.anthropic.com",
    "http://127.0.0.1:18090"
  ],
  "endpoints": [
    "https://custom-relay.example.com",
    "https://api.openai.com",
    "http://127.0.0.1:18090",
    "https://api.retired-legacy.example.com/",
    "https://cn.retired-legacy.example.com/v1"
  ],
  "registerUrl": "https://retired-legacy.example.com/",
  "registerUrls": [
    "https://retired-legacy.example.com/",
    "https://api.openai.com",
    "https://custom-relay.example.com"
  ],
  "pinnedEndpoint": "https://cn.retired-legacy.example.com"
}`
	if err := os.WriteFile(settingsPath, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	loadSettings()

	wantEndpoints := []string{
		"https://custom-relay.example.com",
		"https://api.ohlaoai.com",
		"https://cn.ohlaoai.com",
		"https://ohlaoai.com",
	}
	wantRegisters := []string{
		"https://custom-relay.example.com",
		"https://ohlaoai.com/",
		"https://cn.ohlaoai.com/",
	}

	setMu.Lock()
	gotEPs := append([]string(nil), cfg.Endpoints...)
	gotRegs := append([]string(nil), cfg.RegisterURLs...)
	gotPinnedEP := cfg.PinnedEndpoint
	gotEP := cfg.Endpoint
	setMu.Unlock()

	if !reflect.DeepEqual(gotEPs, wantEndpoints) {
		t.Fatalf("loadSettings endpoints mismatch:\ngot:  %#v\nwant: %#v", gotEPs, wantEndpoints)
	}
	if !reflect.DeepEqual(gotRegs, wantRegisters) {
		t.Fatalf("loadSettings registerUrls mismatch:\ngot:  %#v\nwant: %#v", gotRegs, wantRegisters)
	}
	if gotPinnedEP != "" {
		t.Fatalf("expected retired PinnedEndpoint cleared, got %q", gotPinnedEP)
	}
	if gotEP != "https://api.ohlaoai.com" {
		t.Fatalf("expected Endpoint migrated to https://api.ohlaoai.com, got %q", gotEP)
	}

	// 验证 reloadSettingsSafeFromDisk 同样自动补齐且无重复
	reloadSettingsSafeFromDisk()
	setMu.Lock()
	reloadEPs := append([]string(nil), cfg.Endpoints...)
	reloadRegs := append([]string(nil), cfg.RegisterURLs...)
	setMu.Unlock()
	if !reflect.DeepEqual(reloadEPs, wantEndpoints) || !reflect.DeepEqual(reloadRegs, wantRegisters) {
		t.Fatalf("reloadSettingsSafeFromDisk mismatch:\neps=%#v\nregs=%#v", reloadEPs, reloadRegs)
	}

	// 2. 验证 POST /api/pin 支持锁定与取消锁定 ohlaoai.com 注册站点（忽略尾部斜杠差异）
	mux := buildMux()
	h := withSecurity("127.0.0.1:9999", mux)

	pinReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9999/api/pin", bytes.NewBufferString(`{"URL":"https://ohlaoai.com","Kind":"register"}`))
	pinReq.Host = "127.0.0.1:9999"
	pinReq.Header.Set("X-AG-Token", sessionToken)
	pinRec := httptest.NewRecorder()
	h.ServeHTTP(pinRec, pinReq)
	if pinRec.Code != http.StatusOK {
		t.Fatalf("POST /api/pin Kind=register expected 200, got %d (%s)", pinRec.Code, pinRec.Body.String())
	}
	if gotActReg := activeRegister(); gotActReg != "https://ohlaoai.com/" {
		t.Fatalf("expected activeRegister() = https://ohlaoai.com/, got %q", gotActReg)
	}

	unpinReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9999/api/pin", bytes.NewBufferString(`{"URL":"","Kind":"register"}`))
	unpinReq.Host = "127.0.0.1:9999"
	unpinReq.Header.Set("X-AG-Token", sessionToken)
	unpinRec := httptest.NewRecorder()
	h.ServeHTTP(unpinRec, unpinReq)
	if unpinRec.Code != http.StatusOK || cfg.PinnedRegister != "" {
		t.Fatalf("unpin register failed: code=%d pinned=%q", unpinRec.Code, cfg.PinnedRegister)
	}

	// 3. 验证纯本地 127.0.0.1 测试配置绝对不会被官方节点列表污染
	mockLocalJSON := `{
  "endpoint": "http://127.0.0.1:18080",
  "endpoints": ["http://127.0.0.1:18080"],
  "registerUrl": "http://127.0.0.1:18081/",
  "registerUrls": ["http://127.0.0.1:18081/"]
}`
	if err := os.WriteFile(settingsPath, []byte(mockLocalJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	loadSettings()
	setMu.Lock()
	localEPs := append([]string(nil), cfg.Endpoints...)
	localRegs := append([]string(nil), cfg.RegisterURLs...)
	setMu.Unlock()
	if len(localEPs) != 1 || localEPs[0] != "http://127.0.0.1:18080" {
		t.Fatalf("pure loopback endpoints must not be polluted, got %#v", localEPs)
	}
	if len(localRegs) != 1 || localRegs[0] != "http://127.0.0.1:18081/" {
		t.Fatalf("pure loopback registerUrls must not be polluted, got %#v", localRegs)
	}
}
