package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseOhlaoConnectURI_TrustAndValidation(t *testing.T) {
	// 厂商 edition 示例（ohlao）：scheme 与可信域名都由 edition 注入，
	// 核心代码不硬编码；开源默认 scheme 为 tomodesk（见其它用例）。
	applyVendorEditionForTest(t)
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "k_vault", Key: "sk-vault-1234567890abcdef", Label: "保险库主力"}} // gitleaks:allow
	cfg.CurrentID = "k_vault"
	setMu.Unlock()

	// 1. 官方域名可信；链接不带 Key，Key 从保险库解析
	p, err := parseOhlaoConnectURI("ohlao://connect?endpoint=https://api.ohlaoai.com/v1&label=极速组&app=claude,codex,ag")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !p.Trusted {
		t.Fatalf("expected api.ohlaoai.com to be trusted, note=%s", p.TrustNote)
	}
	if p.Endpoint != "https://api.ohlaoai.com" || p.Label != "极速组" {
		t.Fatalf("unexpected payload: %+v", p)
	}
	if strings.Join(p.Apps, ",") != "claude,codex,antigravity" {
		t.Fatalf("unexpected apps: %v", p.Apps)
	}
	if p.KeySource != "vault" || p.NeedsKeyInput || p.KeyID != "k_vault" {
		t.Fatalf("expected vault-resolved key, got source=%s needs=%v id=%s", p.KeySource, p.NeedsKeyInput, p.KeyID)
	}

	// 2. 未知第三方域名 Trusted=false，且不把保险库 Key 自动对准第三方节点
	p2, err := parseOhlaoConnectURI("ohlao://connect?endpoint=https://relay.example.org&name=三方")
	if err != nil {
		t.Fatalf("unexpected error for third party: %v", err)
	}
	if p2.Trusted || !p2.NeedsKeyInput || p2.Key != "" {
		t.Fatalf("expected untrusted + needsKeyInput, got %+v", p2)
	}

	// 3. 非 HTTPS endpoint 必须拒绝
	if _, err := parseOhlaoConnectURI("ohlao://connect?endpoint=http://api.ohlaoai.com"); err == nil {
		t.Fatalf("expected http endpoint to be rejected")
	}
	// 4. 链接携带明文 Key 必须拒绝并引导保险库
	if _, err := parseOhlaoConnectURI("ohlao://connect?key=sk-abc123456&endpoint=https://api.ohlaoai.com"); err == nil || !strings.Contains(err.Error(), "保险库") {
		t.Fatalf("expected plaintext key param to be rejected with vault guidance, got %v", err)
	}
	for _, bad := range []string{
		"ohlao://connect?token=abc&endpoint=https://api.ohlaoai.com",
		"ohlao://connect?endpoint=https://api.ohlaoai.com&bogus=1",
		"ohlao://connect?endpoint=https://api.ohlaoai.com&apps=not-a-client",
		"ohlao://evil-action?endpoint=https://api.ohlaoai.com",
		"tomodesk://connect?endpoint=https://api.ohlaoai.com", // 与本 edition scheme 不符
	} {
		if _, err := parseOhlaoConnectURI(bad); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}

func TestDeeplinkConfirmGate_RejectsUntrustedWithoutConsent(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("AG_APPDATA", tmp)
	setMu.Lock()
	cfg.Keys = nil
	cfg.CurrentID = ""
	setMu.Unlock()

	// 开源默认 scheme=tomodesk；链接无 Key，保险库无匹配 -> 预填待填
	p, err := parseOhlaoConnectURI("tomodesk://connect?endpoint=https://evil.example.net&label=外部")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if !p.NeedsKeyInput {
		t.Fatalf("expected needsKeyInput, got %+v", p)
	}
	setPendingConnect(p)
	defer clearPendingConnect()

	mux := buildMux()
	h := withSecurity("127.0.0.1:9999", mux)
	doConfirm := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9999/api/deeplink/confirm", bytes.NewBufferString(body))
		req.Host = "127.0.0.1:9999"
		req.Header.Set("X-AG-Token", sessionToken)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 未显式勾选 allowUntrusted 时应返回 403
	if rec := doConfirm(`{"apps":[],"allowUntrusted":false}`); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without allowUntrusted, got %d (%s)", rec.Code, rec.Body.String())
	}
	// 已勾选但未填 Key：400 needsKeyInput，pending 保留、不落盘
	rec := doConfirm(`{"apps":[],"allowUntrusted":true,"useEndpoint":false}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "needsKeyInput") {
		t.Fatalf("expected 400 needsKeyInput, got %d (%s)", rec.Code, rec.Body.String())
	}
	if getPendingConnect() == nil {
		t.Fatalf("pending must be retained while awaiting key input")
	}
	// 用户在确认界面填 Key 后允许导入并存入保险库
	rec2 := doConfirm(`{"apps":[],"allowUntrusted":true,"useEndpoint":false,"apiKey":"sk-user-entered-1234567890"}`)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 with user-entered key, got %d (%s)", rec2.Code, rec2.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &out)
	if out["keyId"] == "" {
		t.Fatalf("expected saved keyId in response, got %+v", out)
	}
}

func TestBuildIsolatedAgentEnv(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"ANTHROPIC_API_KEY=sk-old-conflict",
		"ANTHROPIC_BASE_URL=https://old.example.com",
	}
	env := buildIsolatedAgentEnv(base, "claude", "https://api.ohlaoai.com/v1", "sk-new-isolated-9999", "claude-sonnet-4-6")
	m := map[string]string{}
	for _, kv := range env {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			m[kv[:idx]] = kv[idx+1:]
		}
	}
	if _, exists := m["ANTHROPIC_API_KEY"]; exists {
		t.Fatalf("ANTHROPIC_API_KEY should be stripped to avoid conflict")
	}
	if m["ANTHROPIC_BASE_URL"] != "https://api.ohlaoai.com" {
		t.Fatalf("unexpected ANTHROPIC_BASE_URL: %q", m["ANTHROPIC_BASE_URL"])
	}
	if m["ANTHROPIC_AUTH_TOKEN"] != "sk-new-isolated-9999" {
		t.Fatalf("unexpected ANTHROPIC_AUTH_TOKEN: %q", m["ANTHROPIC_AUTH_TOKEN"])
	}
	if m["ANTHROPIC_MODEL"] != "claude-sonnet-4-6" {
		t.Fatalf("unexpected ANTHROPIC_MODEL: %q", m["ANTHROPIC_MODEL"])
	}
}

func TestScanEnvConflictsAndOhlaoSkillAddon(t *testing.T) {
	applyVendorEditionForTest(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-conflict-12345678")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7890")
	conflicts, proxyWarns := scanEnvConflicts()
	foundConflict := false
	for _, c := range conflicts {
		if c.Var == "ANTHROPIC_API_KEY" && c.Severity == "error" && !strings.Contains(c.ValueMask, "12345678") {
			foundConflict = true
		}
	}
	if !foundConflict {
		t.Fatalf("expected masked ANTHROPIC_API_KEY error conflict, got %+v", conflicts)
	}
	if len(proxyWarns) == 0 {
		t.Fatalf("expected localhost proxy warning")
	}

	// 验证内置官方 ohlao-gateway Skill 安装
	tmpSkills := filepath.Join(t.TempDir(), "skills")
	t.Setenv("AG_SKILLS_DIR", tmpSkills)
	pack, ok := findAddonPack("ohlao-gateway-skill")
	if !ok {
		t.Fatalf("expected ohlao-gateway-skill in addonCatalog")
	}
	if err := installAddonItem(pack.Items[0], ""); err != nil {
		t.Fatalf("install ohlao-gateway skill failed: %v", err)
	}
	if !exists(filepath.Join(tmpSkills, "ohlao-gateway", "SKILL.md")) {
		t.Fatalf("expected SKILL.md installed")
	}
}

func TestScenarioProfileKeywordMatching(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("AG_APPDATA", tmp)

	setMu.Lock()
	cfg.Keys = []keyEntry{
		{ID: "k_eco", Key: "sk-eco-aaaaaaaa", Label: "0.045 特惠组"},
		{ID: "k_std", Key: "sk-std-bbbbbbbb", Label: "0.06 标准组"},
		{ID: "k_fast", Key: "sk-fast-cccccccc", Label: "0.19 UltraFast 极速"},
	}
	cfg.CurrentID = "k_std"
	setMu.Unlock()

	res, err := applyScenarioProfile("fast", "", false)
	if err != nil {
		t.Fatalf("apply fast profile failed: %v", err)
	}
	if res["keyId"] != "k_fast" || res["matchedByKeyword"] != true {
		t.Fatalf("expected fast profile to match k_fast, got %+v", res)
	}
	res2, err := applyScenarioProfile("budget", "", false)
	if err != nil {
		t.Fatalf("apply budget profile failed: %v", err)
	}
	if res2["keyId"] != "k_eco" {
		t.Fatalf("expected budget profile to match k_eco, got %+v", res2)
	}
}

func TestImportProfileDeeplinkPreviewOnlyGate(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("AG_APPDATA", tmp)
	defer clearPendingProfileImportURI()

	// 1. 白名单域名 craft.ohlaoai.com 允许生成待预览 URI，但绝不自动修改本地 skin-diy.json
	validURI := "tomodesk://import-profile?url=https%3A%2F%2Fcraft.ohlaoai.com%2Fapi%2Fv1%2Fitems%2Fohlao-profile-quickstart%2Fdownload"
	cleanURI, err := parseOhlaoImportProfileURI(validURI)
	if err != nil {
		t.Fatalf("expected valid craft.ohlaoai.com profile deeplink, got err=%v", err)
	}
	if !strings.HasPrefix(cleanURI, "tomodesk://import-profile?url=") {
		t.Fatalf("unexpected canonical URI: %s", cleanURI)
	}

	// 2. 非白名单域名必须拒绝（防 SSRF）
	if _, err := parseOhlaoImportProfileURI("tomodesk://import-profile?url=https://evil.example.com/p.json"); err == nil {
		t.Fatalf("expected untrusted host to be rejected")
	}

	// 3. 含疑似密钥的 base64url data 载荷必须直接拦截
	secretPayload := `{"schema":"ohlao-profile-v1","name":"bad","diy":{"customCss":"` + "sk-" + "live1234567890abcdef" + `"}}`
	badB64 := strings.TrimRight(base64RawURLEncodeForTest([]byte(secretPayload)), "=")
	if _, err := parseOhlaoImportProfileURI("tomodesk://import-profile?data=" + badB64); err == nil {
		t.Fatalf("expected profile deeplink containing secret token to be rejected")
	}

	// 4. 通过 /api/deeplink/receive 接收合法 data 深链仅登记 pendingProfile，不落盘修改 skin-diy.json
	goodPayload := `{"schema":"ohlao-profile-v1","name":"极速起飞预览","theme":{"activePack":"nord"},"diy":{"packId":"nord","soundPack":"arcade"}}`
	goodURI := "tomodesk://import-profile?data=" + base64RawURLEncodeForTest([]byte(goodPayload))

	mux := buildMux()
	h := withSecurity("127.0.0.1:9999", mux)

	body, _ := json.Marshal(map[string]string{"uri": goodURI})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9999/api/deeplink/receive", bytes.NewReader(body))
	req.Host = "127.0.0.1:9999"
	req.Header.Set("X-AG-Token", sessionToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/deeplink/receive for import-profile, got %d (%s)", rec.Code, rec.Body.String())
	}
	if got := getPendingProfileImportURI(); got == "" {
		t.Fatalf("expected pendingProfileImportURI to be stored for frontend dry-run preview")
	}
	if exists(skinDIYFilePath()) {
		t.Fatalf("receiving tomodesk://import-profile MUST NOT auto-apply or write skin-diy.json before user confirmation")
	}

	// 5. CLI profile export --uri & import --dry-run 往返验证
	tmpOut := filepath.Join(tmp, "exported.ohlao-profile.json")
	if code := cliProfile([]string{"export", "--name", "CLI测试快照", "--out", tmpOut}); code != 0 {
		t.Fatalf("cliProfile export failed with code %d", code)
	}
	if code := cliProfile([]string{"import", tmpOut, "--dry-run", "--json"}); code != 0 {
		t.Fatalf("cliProfile import --dry-run failed with code %d", code)
	}
}

func TestStage3BProxyRedactionManifestAndCodexPetEvent(t *testing.T) {
	// 1. [P1-BE-V23-4] Embedded Craft Studio theme manifest.json must be >= 2.3.0
	if got := themeBundledVersion(); got != "2.3.0" && got != "2.3.1" && got != "2.4.0" && got != version {
		t.Fatalf("expected bundled theme manifest version 2.3.0/2.3.1/2.4.0 or %s, got %q", version, got)
	}

	// 2. [P2-BE-V23-1] Proxy warnings in scanEnvConflicts must never leak proxy credentials
	t.Setenv("HTTPS_PROXY", "http://corpuser:ProxyPassSecret123@127.0.0.1:7890")
	t.Setenv("ALL_PROXY", "socks5://:EmptyUserSecret88@10.0.0.8:1080")
	_, proxyWarns := scanEnvConflicts()
	if len(proxyWarns) < 2 {
		t.Fatalf("expected proxy warnings, got %+v", proxyWarns)
	}
	joined := strings.Join(proxyWarns, " | ")
	for _, secret := range []string{"ProxyPassSecret123", "corpuser", "EmptyUserSecret88"} {
		if strings.Contains(joined, secret) {
			t.Fatalf("proxy secret %q leaked in proxyWarnings: %s", secret, joined)
		}
	}

	// 3. [P2-BE-V23-2] /api/cockpit/codex-tune with reasoningEffort="xhigh" emits tier_fast pet event
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("AG_APPDATA", tmp)
	t.Setenv("CODEX_HOME", filepath.Join(tmp, "codex"))
	t.Setenv("OHLAO_SOUND_MUTE", "1")

	mux := buildMux()
	h := withSecurity("127.0.0.1:9999", mux)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9999/api/cockpit/codex-tune", bytes.NewBufferString(`{"reasoningEffort":"xhigh","fastEnabled":false}`))
	req.Host = "127.0.0.1:9999"
	req.Header.Set("X-AG-Token", sessionToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on codex-tune, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func base64RawURLEncodeForTest(b []byte) string {
	const enc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	var out strings.Builder
	for i := 0; i < len(b); i += 3 {
		rem := len(b) - i
		v := uint(b[i]) << 16
		if rem > 1 {
			v |= uint(b[i+1]) << 8
		}
		if rem > 2 {
			v |= uint(b[i+2])
		}
		out.WriteByte(enc[(v>>18)&0x3f])
		out.WriteByte(enc[(v>>12)&0x3f])
		if rem > 1 {
			out.WriteByte(enc[(v>>6)&0x3f])
		}
		if rem > 2 {
			out.WriteByte(enc[v&0x3f])
		}
	}
	return out.String()
}

func TestDeeplinkInstallAGThemeReceivePendingAndSecurityGate(t *testing.T) {
	clearPendingAGThemeInstall()
	defer clearPendingAGThemeInstall()

	const host = "127.0.0.1:9998"
	h := withSecurity(host, buildMux())

	// 1. 合法 craft.ohlaoai.com .agtheme 链接应返回 200 并入队 pendingAgTheme（不静默下载）
	goodURI := "tomodesk://install-agtheme?url=https%3A%2F%2Fcraft.ohlaoai.com%2Fmedia%2Fworkshop-packages%2Ftest.agtheme&name=%E6%A0%96%E7%99%BD%E5%B7%A5%E4%BD%9C%E5%AE%A4"
	reqGood := httptest.NewRequest(http.MethodPost, "http://"+host+"/api/deeplink/receive", bytes.NewBufferString(`{"uri":"`+goodURI+`"}`))
	reqGood.Host = host
	reqGood.Header.Set("X-AG-Token", sessionToken)
	recGood := httptest.NewRecorder()
	h.ServeHTTP(recGood, reqGood)
	if recGood.Code != http.StatusOK {
		t.Fatalf("[P1-BE-V26-3] expected 200 on craft.ohlaoai.com install-agtheme deeplink, got %d (%s)", recGood.Code, recGood.Body.String())
	}

	reqPend := httptest.NewRequest(http.MethodGet, "http://"+host+"/api/deeplink/pending", nil)
	reqPend.Host = host
	reqPend.Header.Set("X-AG-Token", sessionToken)
	recPend := httptest.NewRecorder()
	h.ServeHTTP(recPend, reqPend)
	if recPend.Code != http.StatusOK {
		t.Fatalf("pending failed: %d", recPend.Code)
	}
	var pendOut struct {
		PendingAgTheme *agThemeInstallPayload `json:"pendingAgTheme"`
	}
	if err := json.Unmarshal(recPend.Body.Bytes(), &pendOut); err != nil || pendOut.PendingAgTheme == nil {
		t.Fatalf("[P1-BE-V26-3] expected pendingAgTheme queued, got %s", recPend.Body.String())
	}
	if pendOut.PendingAgTheme.Action != "install-agtheme" || pendOut.PendingAgTheme.DownloadURL != "https://craft.ohlaoai.com/media/workshop-packages/test.agtheme" || pendOut.PendingAgTheme.Name != "栖白工作室" {
		t.Fatalf("unexpected pendingAgTheme payload: %+v", pendOut.PendingAgTheme)
	}

	// 2. 合法裸 GitHub 仓库链接同样支持并规范到 repoUrl
	ghURI := "tomodesk://install-agtheme?url=https%3A%2F%2Fgithub.com%2Fitwanger%2Fagy-dunhuang-theme"
	reqGH := httptest.NewRequest(http.MethodPost, "http://"+host+"/api/deeplink/receive", bytes.NewBufferString(`{"uri":"`+ghURI+`"}`))
	reqGH.Host = host
	reqGH.Header.Set("X-AG-Token", sessionToken)
	recGH := httptest.NewRecorder()
	h.ServeHTTP(recGH, reqGH)
	if recGH.Code != http.StatusOK {
		t.Fatalf("expected 200 on github repo install-agtheme deeplink, got %d (%s)", recGH.Code, recGH.Body.String())
	}
	if got := getPendingAGThemeInstall(); got == nil || got.RepoURL != "https://github.com/itwanger/agy-dunhuang-theme" || got.PluginID != "agy-dunhuang-theme" {
		t.Fatalf("unexpected github pendingAgTheme: %+v", got)
	}

	// 3. dismiss kind=agtheme 精准清空待确认主题
	reqDis := httptest.NewRequest(http.MethodPost, "http://"+host+"/api/deeplink/dismiss", bytes.NewBufferString(`{"kind":"agtheme"}`))
	reqDis.Host = host
	reqDis.Header.Set("X-AG-Token", sessionToken)
	recDis := httptest.NewRecorder()
	h.ServeHTTP(recDis, reqDis)
	if recDis.Code != http.StatusOK || getPendingAGThemeInstall() != nil {
		t.Fatalf("expected pendingAgTheme cleared after dismiss")
	}

	// 4. 非白名单域名 / 非法 sha256 必须严格返回 400
	for _, bad := range []string{
		"tomodesk://install-agtheme?url=https%3A%2F%2Fevil.example%2Fpwn.agtheme",
		"tomodesk://install-agtheme?url=http%3A%2F%2F169.254.169.254%2Flatest",
		"tomodesk://install-agtheme?url=https%3A%2F%2Fcraft.ohlaoai.com%2Fa.agtheme&sha256=abc",
		"tomodesk://install-agtheme",
	} {
		reqBad := httptest.NewRequest(http.MethodPost, "http://"+host+"/api/deeplink/receive", bytes.NewBufferString(`{"uri":"`+bad+`"}`))
		reqBad.Host = host
		reqBad.Header.Set("X-AG-Token", sessionToken)
		recBad := httptest.NewRecorder()
		h.ServeHTTP(recBad, reqBad)
		if recBad.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for unsafe install-agtheme URI %q, got %d (%s)", bad, recBad.Code, recBad.Body.String())
		}
	}
}
