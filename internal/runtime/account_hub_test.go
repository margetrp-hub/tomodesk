package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// setupAccountTestEnv 隔离 APPDATA / HOME / cfg / 会话内存缓存，绝不污染宿主环境。
func setupAccountTestEnv(t *testing.T) (appDataDir, homeDirPath string) {
	t.Helper()
	tmp := t.TempDir()
	appDataDir = filepath.Join(tmp, "appdata")
	homeDirPath = filepath.Join(tmp, "home")
	if err := os.MkdirAll(appDataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(homeDirPath, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPDATA", appDataDir)
	t.Setenv("AG_APPDATA", appDataDir)
	t.Setenv("XDG_CONFIG_HOME", appDataDir)
	t.Setenv("HOME", homeDirPath)
	t.Setenv("USERPROFILE", homeDirPath)
	t.Setenv("CODEX_HOME", filepath.Join(homeDirPath, ".codex"))

	setMu.Lock()
	origCfg := cfg
	cfg = settings{
		Endpoint:     "https://api.ohlaoai.com",
		RegisterURL:  "https://ohlaoai.com/",
		RegisterURLs: []string{"https://ohlaoai.com/", "https://cn.ohlaoai.com/"},
	}
	setMu.Unlock()

	resetAccountSessionMemory()

	t.Cleanup(func() {
		resetAccountSessionMemory()
		setMu.Lock()
		cfg = origCfg
		setMu.Unlock()
	})
	return appDataDir, homeDirPath
}

func registerAccountTestSite(t *testing.T, baseURL string) {
	t.Helper()
	norm := strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	accountTestMu.Lock()
	if accountTestAllowedURLs == nil {
		accountTestAllowedURLs = map[string]bool{}
	}
	accountTestAllowedURLs[norm] = true
	accountTestMu.Unlock()
	t.Cleanup(func() {
		accountTestMu.Lock()
		delete(accountTestAllowedURLs, norm)
		accountTestMu.Unlock()
	})
}

func callAccountHandler(t *testing.T, h http.HandlerFunc, method, target string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body *bytes.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func assertNoSecretLeak(t *testing.T, contextName, content string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if s == "" {
			continue
		}
		if strings.Contains(content, s) {
			t.Fatalf("%s leaked plaintext secret %q in output:\n%s", contextName, s, content)
		}
	}
}

func TestAccountSSRFWhitelistAndRedirectBlock(t *testing.T) {
	applyVendorEditionForTest(t)
	setupAccountTestEnv(t)

	// 官方白名单 HTTPS 站点均应放行并规范化
	allowed := map[string]string{
		"https://ohlaoai.com":      "https://ohlaoai.com",
		"https://ohlaoai.com/":     "https://ohlaoai.com",
		"HTTPS://OHLAOAI.COM/":     "https://ohlaoai.com",
		"https://cn.ohlaoai.com":   "https://cn.ohlaoai.com",
		"https://cn.ohlaoai.com/":  "https://cn.ohlaoai.com",
		"https://ohlaoai.com:443/": "https://ohlaoai.com",
	}
	for in, want := range allowed {
		got, err := validateAccountSiteURL(in)
		if err != nil || got != want {
			t.Fatalf("validateAccountSiteURL(%q) = (%q, %v), want (%q, nil)", in, got, err, want)
		}
	}

	// 空字符串调用底层 validateAccountSiteURL 必须报错
	if got, err := validateAccountSiteURL(""); err == nil {
		t.Fatalf("expected validateAccountSiteURL(\"\") to fail, got %q", got)
	}

	// 非白名单域名、降级 HTTP、内网 IP、用户信息、非标端口、路径注入均应严格拦截（绝不发出外网请求）
	blocked := []string{
		"http://ohlaoai.com",
		"https://evil.com",
		"https://ohlaoai.com.evil.com",
		"https://evil-ohlaoai.com",
		"https://sub.ohlaoai.com",
		"https://127.0.0.1",
		"https://169.254.169.254",
		"https://[::1]",
		"https://user:pass@ohlaoai.com",
		"https://ohlaoai.com@evil.com",
		"https://ohlaoai.com:8443",
		"https://ohlaoai.com/api/v1",
		"https://ohlaoai.com/?next=https://evil.com",
		"file:///etc/passwd",
		"javascript:alert(1)",
	}
	for _, raw := range blocked {
		if got, err := validateAccountSiteURL(raw); err == nil {
			t.Fatalf("expected validateAccountSiteURL(%q) to fail, got %q", raw, got)
		}
		rec := callAccountHandler(t, apiAccountLogin, http.MethodPost, "/api/account/login", map[string]any{
			"siteUrl":  raw,
			"email":    "alice@example.com",
			"password": "demo-password-001",
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("login with blocked siteUrl %q: got HTTP %d, want 400 (body=%s)", raw, rec.Code, rec.Body.String())
		}
	}

	// 拦截上游 302 跨站重定向 SSRF
	var metadataHit int32
	metadataSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&metadataHit, 1)
		w.WriteHeader(200)
		w.Write([]byte("secret-metadata"))
	}))
	defer metadataSrv.Close()

	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, metadataSrv.URL+"/latest/meta-data/", http.StatusFound)
	}))
	defer redirSrv.Close()
	registerAccountTestSite(t, redirSrv.URL)

	rec := callAccountHandler(t, apiAccountLogin, http.MethodPost, "/api/account/login", map[string]any{
		"siteUrl":  redirSrv.URL,
		"email":    "alice@example.com",
		"password": "demo-password-001",
	})
	if rec.Code == http.StatusOK {
		t.Fatalf("expected redirect SSRF to fail, got 200: %s", rec.Body.String())
	}
	if atomic.LoadInt32(&metadataHit) != 0 {
		t.Fatalf("cross-host redirect SSRF target was hit %d times!", atomic.LoadInt32(&metadataHit))
	}
}

func TestAccountEmailLoginPersistenceAndLogout(t *testing.T) {
	setupAccountTestEnv(t)

	const (
		demoPass    = "demo-pass-unit-99"
		demoAccess  = "mock-access-token-email-01"
		demoRefresh = "mock-refresh-token-email-01"
		demoEmail   = "alice@ohlao.test"
	)

	var balanceVal float64 = 18.75
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/login":
			var req struct {
				Email    string `json:"email"`
				Password string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Email != demoEmail || req.Password != demoPass {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "message": "邮箱或密码错误"})
				return
			}
			// 测试标准 sub2api 包裹格式 {"code":0,"message":"success","data":{...}}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data": map[string]any{
					"access_token":  demoAccess,
					"refresh_token": demoRefresh,
					"expires_in":    3600,
					"token_type":    "Bearer",
					"user": map[string]any{
						"id":       42,
						"email":    demoEmail,
						"username": "alice",
						"role":     "user",
						"balance":  12.50,
						"status":   "active",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/auth/me":
			if r.Header.Get("Authorization") != "Bearer "+demoAccess {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "message": "unauthorized"})
				return
			}
			mu.Lock()
			bal := balanceVal
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data": map[string]any{
					"id":       42,
					"email":    demoEmail,
					"username": "alice",
					"role":     "user",
					"balance":  bal,
					"status":   "active",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	registerAccountTestSite(t, srv.URL)

	// 捕获 SSE 日志检查零泄露
	logCh := make(chan string, 64)
	logMu.Lock()
	subs[logCh] = true
	logMu.Unlock()
	defer func() {
		logMu.Lock()
		delete(subs, logCh)
		logMu.Unlock()
	}()

	// 1. 邮箱密码直登
	rec := callAccountHandler(t, apiAccountLogin, http.MethodPost, "/api/account/login", map[string]any{
		"siteUrl":  srv.URL,
		"email":    demoEmail,
		"password": demoPass,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: HTTP %d body=%s", rec.Code, rec.Body.String())
	}
	assertNoSecretLeak(t, "login response", rec.Body.String(), demoAccess, demoRefresh, demoPass)

	var loginResp struct {
		OK    bool             `json:"ok"`
		State accountStateView `json:"state"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if !loginResp.OK || !loginResp.State.LoggedIn || loginResp.State.Email != demoEmail || loginResp.State.TokenMode != "password" {
		t.Fatalf("unexpected login state: %+v", loginResp)
	}

	// 2. 验证 account.enc 已加密落盘且无任何明文凭据
	encPath := accountSessionPath()
	rawDisk, err := os.ReadFile(encPath)
	if err != nil {
		t.Fatalf("account.enc missing: %v", err)
	}
	assertNoSecretLeak(t, "account.enc on disk", string(rawDisk), demoAccess, demoRefresh, demoPass, demoEmail)
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(encPath); err == nil && st.Mode().Perm() != 0o600 {
			t.Fatalf("account.enc perm = %o, want 0600", st.Mode().Perm())
		}
	}

	// 3. 清空内存缓存，验证从 account.enc 恢复并在 GET /api/account/state 在线刷新余额
	resetAccountSessionMemory()
	stRec := callAccountHandler(t, apiAccountState, http.MethodGet, "/api/account/state", nil)
	if stRec.Code != http.StatusOK {
		t.Fatalf("state failed: HTTP %d body=%s", stRec.Code, stRec.Body.String())
	}
	assertNoSecretLeak(t, "state response", stRec.Body.String(), demoAccess, demoRefresh, demoPass)

	var st accountStateView
	if err := json.Unmarshal(stRec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if !st.OK || !st.LoggedIn || st.Balance != 18.75 || st.Username != "alice" {
		t.Fatalf("unexpected refreshed state: %+v", st)
	}

	// 4. 退出登录并验证 account.enc 已清除
	outRec := callAccountHandler(t, apiAccountLogout, http.MethodPost, "/api/account/logout", nil)
	if outRec.Code != http.StatusOK {
		t.Fatalf("logout failed: HTTP %d body=%s", outRec.Code, outRec.Body.String())
	}
	if exists(encPath) {
		t.Fatalf("expected account.enc to be deleted after logout")
	}
	stAfter := callAccountHandler(t, apiAccountState, http.MethodGet, "/api/account/state", nil)
	var st2 accountStateView
	_ = json.Unmarshal(stAfter.Body.Bytes(), &st2)
	if st2.LoggedIn {
		t.Fatalf("expected loggedIn=false after logout, got %+v", st2)
	}

	// 检查全部 SSE 日志零泄露
	var logs strings.Builder
	for {
		select {
		case msg := <-logCh:
			logs.WriteString(msg)
		default:
			goto doneLogs
		}
	}
doneLogs:
	assertNoSecretLeak(t, "SSE emit logs", logs.String(), demoAccess, demoRefresh, demoPass)
}

func TestAccountLogin2FAAndCaptchaFallback(t *testing.T) {
	setupAccountTestEnv(t)

	const (
		tempTok    = "temp-2fa-session-abc"
		totpCode   = "654321"
		access2FA  = "mock-access-token-2fa-99"
		refresh2FA = "mock-refresh-token-2fa-99"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/login":
			var req struct {
				Email    string `json:"email"`
				Password string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Email == "captcha@ohlao.test" {
				// 模拟开启 Turnstile / 阿里云人机验证
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code":    400,
					"reason":  "TURNSTILE_VERIFICATION_FAILED",
					"message": "Turnstile captcha verification failed",
				})
				return
			}
			if req.Email == "cn-captcha@ohlao.test" {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": "请先完成安全验证码校验",
				})
				return
			}
			// 模拟开启 2FA（直接非包裹 JSON，验证双格式兼容！）
			_ = json.NewEncoder(w).Encode(map[string]any{
				"requires_2fa":      true,
				"temp_token":        tempTok,
				"user_email_masked": "bo***@ohlao.test",
			})
		case "/api/v1/auth/login/2fa":
			var req struct {
				TempToken string `json:"temp_token"`
				TotpCode  string `json:"totp_code"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.TempToken != tempTok || req.TotpCode != totpCode {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 400, "message": "Invalid TOTP code"})
				return
			}
			// 非包裹 JSON 成功返回
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  access2FA,
				"refresh_token": refresh2FA,
				"expires_in":    7200,
				"user": map[string]any{
					"id":       77,
					"email":    "bob@ohlao.test",
					"username": "bob",
					"balance":  33.25,
					"status":   "active",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	registerAccountTestSite(t, srv.URL)

	// 1. Turnstile 人机验证友好降级（严禁绕过）
	for _, em := range []string{"captcha@ohlao.test", "cn-captcha@ohlao.test"} {
		capRec := callAccountHandler(t, apiAccountLogin, http.MethodPost, "/api/account/login", map[string]any{
			"siteUrl":  srv.URL,
			"email":    em,
			"password": "demo-password-captcha",
		})
		if capRec.Code != http.StatusOK {
			t.Fatalf("captcha fallback (%s): got HTTP %d body=%s", em, capRec.Code, capRec.Body.String())
		}
		var capResp struct {
			OK          bool   `json:"ok"`
			NeedCaptcha bool   `json:"needCaptcha"`
			LoginURL    string `json:"loginUrl"`
			Error       string `json:"error"`
		}
		_ = json.Unmarshal(capRec.Body.Bytes(), &capResp)
		if capResp.OK || !capResp.NeedCaptcha || capResp.LoginURL != srv.URL+"/login" || !strings.Contains(capResp.Error, "人机验证") {
			t.Fatalf("unexpected captcha fallback for %s: %+v", em, capResp)
		}
		if exists(accountSessionPath()) {
			t.Fatalf("account.enc should not exist after captcha block")
		}
	}

	// 2. 2FA 登录第一阶段
	step1 := callAccountHandler(t, apiAccountLogin, http.MethodPost, "/api/account/login", map[string]any{
		"siteUrl":  srv.URL,
		"email":    "bob@ohlao.test",
		"password": "demo-password-2fa",
	})
	if step1.Code != http.StatusOK {
		t.Fatalf("2FA step1 HTTP %d body=%s", step1.Code, step1.Body.String())
	}
	var s1Resp struct {
		OK          bool   `json:"ok"`
		Requires2FA bool   `json:"requires2FA"`
		TempToken   string `json:"tempToken"`
		EmailMasked string `json:"emailMasked"`
	}
	_ = json.Unmarshal(step1.Body.Bytes(), &s1Resp)
	if s1Resp.OK || !s1Resp.Requires2FA || s1Resp.TempToken != tempTok || s1Resp.EmailMasked != "bo***@ohlao.test" {
		t.Fatalf("unexpected 2FA step1 response: %+v", s1Resp)
	}

	// 3. 2FA 第二阶段完成登录
	step2 := callAccountHandler(t, apiAccountLogin2FA, http.MethodPost, "/api/account/login-2fa", map[string]any{
		"siteUrl":   srv.URL,
		"tempToken": s1Resp.TempToken,
		"totpCode":  totpCode,
	})
	if step2.Code != http.StatusOK {
		t.Fatalf("2FA step2 HTTP %d body=%s", step2.Code, step2.Body.String())
	}
	assertNoSecretLeak(t, "2FA login response", step2.Body.String(), access2FA, refresh2FA)
	var s2Resp struct {
		OK    bool             `json:"ok"`
		State accountStateView `json:"state"`
	}
	_ = json.Unmarshal(step2.Body.Bytes(), &s2Resp)
	if !s2Resp.OK || !s2Resp.State.LoggedIn || s2Resp.State.Email != "bob@ohlao.test" || s2Resp.State.Balance != 33.25 {
		t.Fatalf("unexpected 2FA step2 state: %+v", s2Resp)
	}
}

func TestAccountTokenLoginJWTAndPersonalKey(t *testing.T) {
	setupAccountTestEnv(t)

	const (
		validJWT = "mock-browser-jwt-token-888"
		validPAK = "pak-personal-key-demo-777"
		validUAK = "uak_personal_key_demo_666"
	)

	var lastAuthHeader, lastPersonalHeader string
	var hdrMu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v1/auth/me" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		hdrMu.Lock()
		lastAuthHeader = r.Header.Get("Authorization")
		lastPersonalHeader = r.Header.Get("X-User-API-Key")
		hdrMu.Unlock()

		auth := r.Header.Get("Authorization")
		pk := r.Header.Get("X-User-API-Key")
		switch {
		case auth == "Bearer "+validJWT && pk == "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       101,
				"email":    "jwt@ohlao.test",
				"username": "jwtuser",
				"balance":  5.5,
				"status":   "active",
			})
		case auth == "Bearer "+validPAK && pk == validPAK:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data": map[string]any{
					"id":       102,
					"email":    "pak@ohlao.test",
					"username": "pakuser",
					"balance":  99.0,
					"status":   "active",
				},
			})
		case auth == "Bearer "+validUAK && pk == validUAK:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data": map[string]any{
					"id":       103,
					"email":    "uak@ohlao.test",
					"username": "uakuser",
					"balance":  66.0,
					"status":   "active",
				},
			})
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "message": "Invalid token"})
		}
	}))
	defer srv.Close()
	registerAccountTestSite(t, srv.URL)

	// 1. 无效令牌应被拦截且不落盘
	bad := callAccountHandler(t, apiAccountLogin, http.MethodPost, "/api/account/login", map[string]any{
		"siteUrl": srv.URL,
		"token":   "invalid-token-999999",
	})
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad token, got %d body=%s", bad.Code, bad.Body.String())
	}
	if exists(accountSessionPath()) {
		t.Fatalf("account.enc should not exist after failed token login")
	}

	// 2. 粘贴带 Bearer 前缀的浏览器 JWT（非包裹响应）
	jwtRec := callAccountHandler(t, apiAccountLogin, http.MethodPost, "/api/account/login", map[string]any{
		"siteUrl": srv.URL,
		"token":   "Bearer " + validJWT,
	})
	if jwtRec.Code != http.StatusOK {
		t.Fatalf("JWT token login failed: %d %s", jwtRec.Code, jwtRec.Body.String())
	}
	assertNoSecretLeak(t, "JWT login response", jwtRec.Body.String(), validJWT)
	var jwtResp struct {
		OK    bool             `json:"ok"`
		State accountStateView `json:"state"`
	}
	_ = json.Unmarshal(jwtRec.Body.Bytes(), &jwtResp)
	if !jwtResp.OK || jwtResp.State.TokenMode != "jwt" || jwtResp.State.Email != "jwt@ohlao.test" {
		t.Fatalf("unexpected JWT login state: %+v", jwtResp)
	}
	hdrMu.Lock()
	if lastAuthHeader != "Bearer "+validJWT || lastPersonalHeader != "" {
		hdrMu.Unlock()
		t.Fatalf("unexpected JWT headers: auth=%q personal=%q", lastAuthHeader, lastPersonalHeader)
	}
	hdrMu.Unlock()

	// 3. Personal API Key (pak-... 与 uak_...)
	for _, tc := range []struct {
		tok   string
		email string
	}{
		{validPAK, "pak@ohlao.test"},
		{validUAK, "uak@ohlao.test"},
	} {
		rec := callAccountHandler(t, apiAccountLogin, http.MethodPost, "/api/account/login", map[string]any{
			"siteUrl": srv.URL,
			"token":   tc.tok,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("personal key login (%s) failed: %d %s", tc.email, rec.Code, rec.Body.String())
		}
		assertNoSecretLeak(t, "personal key response", rec.Body.String(), tc.tok)
		var resp struct {
			OK    bool             `json:"ok"`
			State accountStateView `json:"state"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		if !resp.OK || resp.State.TokenMode != "personal_key" || resp.State.Email != tc.email {
			t.Fatalf("unexpected personal key state: %+v", resp)
		}
		rawDisk, _ := os.ReadFile(accountSessionPath())
		assertNoSecretLeak(t, "account.enc personal key", string(rawDisk), tc.tok)
	}
}

func TestAccountAutoRefreshOn401AndConcurrentSingleFlight(t *testing.T) {
	setupAccountTestEnv(t)

	const (
		expiredAccess  = "mock-expired-access-01"
		rotatedAccess  = "mock-rotated-access-02"
		initialRefresh = "mock-refresh-rt-01"
		rotatedRefresh = "mock-refresh-rt-02"
	)

	var refreshCalls int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/refresh":
			n := atomic.AddInt32(&refreshCalls, 1)
			var req struct {
				RefreshToken string `json:"refresh_token"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.RefreshToken != initialRefresh || n > 1 {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "message": "refresh token reused or invalid"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data": map[string]any{
					"access_token":  rotatedAccess,
					"refresh_token": rotatedRefresh,
					"expires_in":    3600,
					"token_type":    "Bearer",
				},
			})
		case "/api/v1/auth/me":
			if r.Header.Get("Authorization") != "Bearer "+rotatedAccess {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "message": "Token has expired"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data": map[string]any{
					"id":       9,
					"email":    "refresh@ohlao.test",
					"username": "refresher",
					"balance":  42.0,
					"status":   "active",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	registerAccountTestSite(t, srv.URL)

	// 预置一个已过期的访问令牌 + 有效刷新令牌
	if err := saveAccountSession(&accountSession{
		SiteURL:      srv.URL,
		AccessToken:  expiredAccess,
		RefreshToken: initialRefresh,
		TokenMode:    "password",
		Email:        "refresh@ohlao.test",
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	// 并发 6 个请求同时遇到 401，验证 single-flight 只调用一次 /api/v1/auth/refresh 且全部成功
	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := callAccountHandler(t, apiAccountState, http.MethodGet, "/api/account/state", nil)
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("HTTP %d: %s", rec.Code, rec.Body.String())
				return
			}
			var st accountStateView
			if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
				errs <- err
				return
			}
			if !st.OK || !st.LoggedIn || st.Balance != 42.0 {
				errs <- fmt.Errorf("unexpected state: %+v", st)
				return
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent refresh worker failed: %v", err)
	}

	if got := atomic.LoadInt32(&refreshCalls); got != 1 {
		t.Fatalf("expected exactly 1 refresh call under concurrency, got %d", got)
	}

	// 验证磁盘上 account.enc 已更新为轮换后的新令牌（且不以明文出现）
	resetAccountSessionMemory()
	loaded := loadAccountSession()
	if loaded == nil || loaded.AccessToken != rotatedAccess || loaded.RefreshToken != rotatedRefresh {
		t.Fatalf("expected rotated tokens persisted, got %+v", loaded)
	}
	rawDisk, _ := os.ReadFile(accountSessionPath())
	assertNoSecretLeak(t, "rotated account.enc", string(rawDisk), expiredAccess, rotatedAccess, initialRefresh, rotatedRefresh)

	// 验证当 Refresh Token 彻底失效时，静默清理本地 account.enc 并返回未登录态
	if err := saveAccountSession(&accountSession{
		SiteURL:      srv.URL,
		AccessToken:  "mock-expired-access-dead",
		RefreshToken: "mock-revoked-refresh-dead",
		TokenMode:    "password",
		Email:        "refresh@ohlao.test",
	}); err != nil {
		t.Fatalf("seed dead session: %v", err)
	}
	deadRec := callAccountHandler(t, apiAccountState, http.MethodGet, "/api/account/state", nil)
	if deadRec.Code != http.StatusOK {
		t.Fatalf("expired refresh state HTTP %d: %s", deadRec.Code, deadRec.Body.String())
	}
	var deadState accountStateView
	_ = json.Unmarshal(deadRec.Body.Bytes(), &deadState)
	if deadState.LoggedIn {
		t.Fatalf("expected loggedIn=false after revoked refresh token, got %+v", deadState)
	}
	if exists(accountSessionPath()) {
		t.Fatalf("expected account.enc removed after revoked refresh token")
	}
}

func TestAccountGroupsKeysCRUDLocalVaultAndImport(t *testing.T) {
	appDir, homePath := setupAccountTestEnv(t)

	const (
		demoAccess    = "mock-access-crud-01"
		cloudKey1Sec  = "sk-mockcloudkey-alpha-1111"
		cloudKey2Sec  = "sk-mockcloudkey-beta-2222"
		createdKeySec = "sk-mockcreated-gamma-3333"
	)

	var mu sync.Mutex
	gid1 := int64(10)
	gid2 := int64(20)
	groups := []map[string]any{
		{
			"id":                gid1,
			"name":              "Claude 省流组",
			"description":       "日常省流主力",
			"platform":          "anthropic",
			"rate_multiplier":   0.10,
			"subscription_type": "standard",
			"status":            "active",
		},
		{
			"id":                gid2,
			"name":              "Claude 极速组",
			"description":       "高并发冲刺通道",
			"platform":          "anthropic",
			"rate_multiplier":   0.19,
			"subscription_type": "standard",
			"status":            "active",
		},
	}
	keysByID := map[int64]map[string]any{
		1: {
			"id":          int64(1),
			"name":        "已有主力KEY",
			"key":         cloudKey1Sec,
			"group_id":    gid1,
			"status":      "active",
			"quota":       50.0,
			"quota_used":  3.2,
			"sticky_mode": "session",
			"group":       groups[0],
		},
		2: {
			"id":          int64(2),
			"name":        "备用云端KEY",
			"key":         cloudKey2Sec,
			"group_id":    gid2,
			"status":      "active",
			"quota":       20.0,
			"quota_used":  0.5,
			"sticky_mode": "turn",
			"group":       groups[1],
		},
	}
	nextID := int64(3)

	findGroup := func(id int64) map[string]any {
		for _, g := range groups {
			if g["id"].(int64) == id {
				return g
			}
		}
		return nil
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer "+demoAccess {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "message": "unauthorized"})
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/groups/available":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "success", "data": groups})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/groups/rates":
			// 覆盖分组 10 的专属倍率为 0.06
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data":    map[string]float64{"10": 0.06},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/keys":
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			if page <= 0 {
				page = 1
			}
			mu.Lock()
			var list []map[string]any
			// 测试两页分页合并
			if page == 1 {
				if k, ok := keysByID[1]; ok {
					list = append(list, k)
				}
			} else if page == 2 {
				for id := int64(2); id < nextID; id++ {
					if k, ok := keysByID[id]; ok {
						list = append(list, k)
					}
				}
			}
			tot := len(keysByID)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data": map[string]any{
					"items":     list,
					"total":     tot,
					"page":      page,
					"page_size": 100,
					"pages":     2,
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/keys":
			var req struct {
				Name          string   `json:"name"`
				GroupID       *int64   `json:"group_id"`
				Quota         *float64 `json:"quota"`
				ExpiresInDays *int     `json:"expires_in_days"`
				StickyMode    string   `json:"sticky_mode"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			id := nextID
			nextID++
			var grp map[string]any
			if req.GroupID != nil {
				grp = findGroup(*req.GroupID)
			}
			quota := 0.0
			if req.Quota != nil {
				quota = *req.Quota
			}
			item := map[string]any{
				"id":          id,
				"name":        req.Name,
				"key":         createdKeySec,
				"group_id":    req.GroupID,
				"status":      "active",
				"quota":       quota,
				"quota_used":  0.0,
				"sticky_mode": req.StickyMode,
				"group":       grp,
			}
			keysByID[id] = item
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "success", "data": item})

		case strings.HasPrefix(r.URL.Path, "/api/v1/keys/"):
			idStr := strings.TrimPrefix(r.URL.Path, "/api/v1/keys/")
			id, err := strconv.ParseInt(idStr, 10, 64)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			item, exists := keysByID[id]
			if !exists {
				mu.Unlock()
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 404, "message": "API key not found"})
				return
			}
			switch r.Method {
			case http.MethodGet:
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "success", "data": item})
			case http.MethodPut:
				var req struct {
					Name       string   `json:"name"`
					GroupID    *int64   `json:"group_id"`
					Status     string   `json:"status"`
					Quota      *float64 `json:"quota"`
					StickyMode string   `json:"sticky_mode"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				if req.Name != "" {
					item["name"] = req.Name
				}
				if req.GroupID != nil {
					item["group_id"] = *req.GroupID
					item["group"] = findGroup(*req.GroupID)
				}
				if req.Status != "" {
					item["status"] = req.Status
				}
				if req.Quota != nil {
					item["quota"] = *req.Quota
				}
				if req.StickyMode != "" {
					item["sticky_mode"] = req.StickyMode
				}
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "success", "data": item})
			case http.MethodDelete:
				delete(keysByID, id)
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "success", "data": map[string]string{"message": "deleted"}})
			default:
				mu.Unlock()
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	registerAccountTestSite(t, srv.URL)

	// 预先往本地凭证池放入 cloudKey1Sec（模拟此前已在本地）
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "k_existing_1", Key: cloudKey1Sec, Label: "本地已有1"}}
	cfg.CurrentID = "k_existing_1"
	setMu.Unlock()
	saveSettings()

	if err := saveAccountSession(&accountSession{
		SiteURL:     srv.URL,
		AccessToken: demoAccess,
		TokenMode:   "jwt",
		Email:       "crud@ohlao.test",
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	// 1. 拉取分组并合并专属倍率（分组 10 应从 0.10 覆盖为 0.06）
	grpRec := callAccountHandler(t, apiAccountGroups, http.MethodGet, "/api/account/groups", nil)
	if grpRec.Code != http.StatusOK {
		t.Fatalf("groups failed: HTTP %d %s", grpRec.Code, grpRec.Body.String())
	}
	var grpResp struct {
		OK     bool               `json:"ok"`
		Groups []accountGroupItem `json:"groups"`
	}
	_ = json.Unmarshal(grpRec.Body.Bytes(), &grpResp)
	if !grpResp.OK || len(grpResp.Groups) != 2 {
		t.Fatalf("unexpected groups response: %+v", grpResp)
	}
	if grpResp.Groups[0].RateMultiplier != 0.06 || !grpResp.Groups[0].CustomRate || grpResp.Groups[0].BaseRateMultiplier != 0.10 {
		t.Fatalf("expected custom rate 0.06 merged on group 10, got %+v", grpResp.Groups[0])
	}
	if grpResp.Groups[1].RateMultiplier != 0.19 || grpResp.Groups[1].CustomRate {
		t.Fatalf("expected default rate 0.19 on group 20, got %+v", grpResp.Groups[1])
	}

	// 2. 拉取云端 KEY 列表：跨页获取全部、识别本地已入库、绝不泄露任何明文 sk-...
	listRec := callAccountHandler(t, apiAccountKeys, http.MethodGet, "/api/account/keys", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("keys list failed: HTTP %d %s", listRec.Code, listRec.Body.String())
	}
	assertNoSecretLeak(t, "keys list response", listRec.Body.String(), demoAccess, cloudKey1Sec, cloudKey2Sec)
	var listResp struct {
		OK    bool                  `json:"ok"`
		Keys  []accountCloudKeyView `json:"keys"`
		Total int64                 `json:"total"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &listResp)
	if !listResp.OK || len(listResp.Keys) != 2 {
		t.Fatalf("expected 2 keys across 2 pages, got %+v", listResp)
	}
	if !listResp.Keys[0].InLocalVault || listResp.Keys[0].LocalKeyID != "k_existing_1" || listResp.Keys[0].RateMultiplier != 0.06 {
		t.Fatalf("key 1 local/rate detection mismatch: %+v", listResp.Keys[0])
	}
	if listResp.Keys[1].InLocalVault || listResp.Keys[1].LocalKeyID != "" {
		t.Fatalf("key 2 should not be in local vault yet: %+v", listResp.Keys[1])
	}

	// 3. 新建云端 KEY + 自动加密入本地凭证池 + 同步至 Claude Code（零明文响应）
	createRec := callAccountHandler(t, apiAccountKeyCreate, http.MethodPost, "/api/account/keys/create", map[string]any{
		"name":          "办公专用KEY",
		"groupId":       gid1,
		"quota":         25.0,
		"expiresInDays": 30,
		"stickyMode":    "session",
		"saveLocal":     true,
		"setDefault":    true,
		"syncPlatforms": []string{"claude"},
	})
	if createRec.Code != http.StatusOK {
		t.Fatalf("create key failed: HTTP %d %s", createRec.Code, createRec.Body.String())
	}
	assertNoSecretLeak(t, "create key response", createRec.Body.String(), demoAccess, createdKeySec)
	var createResp struct {
		OK              bool                `json:"ok"`
		Key             accountCloudKeyView `json:"key"`
		KeyMask         string              `json:"keyMask"`
		LocalKeyID      string              `json:"localKeyId"`
		SavedLocal      bool                `json:"savedLocal"`
		SyncedPlatforms []string            `json:"syncedPlatforms"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	if !createResp.OK || !createResp.SavedLocal || createResp.LocalKeyID == "" || createResp.KeyMask != maskKey(createdKeySec) {
		t.Fatalf("unexpected create key response: %+v", createResp)
	}
	if len(createResp.SyncedPlatforms) != 1 || createResp.SyncedPlatforms[0] != "claude" {
		t.Fatalf("expected claude synced, got %+v", createResp.SyncedPlatforms)
	}

	// 验证新 KEY 已入 cfg.Keys 且成为默认 KEY，settings.json 零明文，且 ~/.claude/settings.json 已同步
	if gotCur := currentKey(); gotCur != createdKeySec {
		t.Fatalf("expected currentKey to be newly created key")
	}
	settingsRaw, err := os.ReadFile(filepath.Join(appDir, appName, "settings.json"))
	if err != nil {
		t.Fatalf("settings.json missing: %v", err)
	}
	assertNoSecretLeak(t, "settings.json on disk", string(settingsRaw), cloudKey1Sec, createdKeySec)

	claudeCfgRaw, err := os.ReadFile(filepath.Join(homePath, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("claude settings.json not synced: %v", err)
	}
	if !strings.Contains(string(claudeCfgRaw), createdKeySec) {
		t.Fatalf("expected claude settings.json to contain synced key")
	}

	// 4. 修改新建 KEY 所属分组 (10 -> 20) 与状态，并验证本地凭证池标签自动联动更新
	updRec := callAccountHandler(t, apiAccountKeyUpdate, http.MethodPost, "/api/account/keys/update", map[string]any{
		"id":      createResp.Key.ID,
		"groupId": gid2,
		"status":  "inactive",
	})
	if updRec.Code != http.StatusOK {
		t.Fatalf("update key failed: HTTP %d %s", updRec.Code, updRec.Body.String())
	}
	assertNoSecretLeak(t, "update key response", updRec.Body.String(), demoAccess, createdKeySec)
	var updResp struct {
		OK           bool                `json:"ok"`
		Key          accountCloudKeyView `json:"key"`
		LocalUpdated bool                `json:"localUpdated"`
		LocalKeyID   string              `json:"localKeyId"`
		LocalLabel   string              `json:"localLabel"`
	}
	_ = json.Unmarshal(updRec.Body.Bytes(), &updResp)
	if !updResp.OK || !updResp.LocalUpdated || updResp.Key.Status != "inactive" || updResp.Key.GroupID == nil || *updResp.Key.GroupID != gid2 {
		t.Fatalf("unexpected update response: %+v", updResp)
	}
	if lk, ok := findKeyByID(createResp.LocalKeyID); !ok || !strings.Contains(lk.Label, "Claude 极速组") {
		t.Fatalf("expected local vault label updated with new group name, got %+v", lk)
	}

	// 5. 云端已有 KEY #2 一键导入本地加密凭证池（响应绝不回传明文 sk-...）
	impRec := callAccountHandler(t, apiAccountKeyImportLocal, http.MethodPost, "/api/account/keys/import-local", map[string]any{
		"id":         int64(2),
		"setDefault": false,
	})
	if impRec.Code != http.StatusOK {
		t.Fatalf("import local failed: HTTP %d %s", impRec.Code, impRec.Body.String())
	}
	assertNoSecretLeak(t, "import-local response", impRec.Body.String(), demoAccess, cloudKey2Sec)
	var impResp struct {
		OK         bool   `json:"ok"`
		LocalKeyID string `json:"localKeyId"`
		Label      string `json:"label"`
		KeyMask    string `json:"keyMask"`
	}
	_ = json.Unmarshal(impRec.Body.Bytes(), &impResp)
	if !impResp.OK || impResp.LocalKeyID == "" || impResp.KeyMask != maskKey(cloudKey2Sec) || !strings.Contains(impResp.Label, "备用云端KEY") {
		t.Fatalf("unexpected import-local response: %+v", impResp)
	}
	if lk, ok := findKeyByID(impResp.LocalKeyID); !ok || lk.Key != cloudKey2Sec {
		t.Fatalf("imported key not saved into local vault properly")
	}
	settingsRaw2, _ := os.ReadFile(filepath.Join(appDir, appName, "settings.json"))
	assertNoSecretLeak(t, "settings.json after import", string(settingsRaw2), cloudKey1Sec, cloudKey2Sec, createdKeySec)

	// 6. 删除云端新建 KEY #3 并联动移除本地凭证池条目
	delRec := callAccountHandler(t, apiAccountKeyDelete, http.MethodPost, "/api/account/keys/delete", map[string]any{
		"id":          createResp.Key.ID,
		"removeLocal": true,
	})
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete key failed: HTTP %d %s", delRec.Code, delRec.Body.String())
	}
	var delResp struct {
		OK           bool   `json:"ok"`
		DeletedID    int64  `json:"deletedId"`
		RemovedLocal bool   `json:"removedLocal"`
		LocalKeyID   string `json:"localKeyId"`
	}
	_ = json.Unmarshal(delRec.Body.Bytes(), &delResp)
	if !delResp.OK || !delResp.RemovedLocal || delResp.LocalKeyID != createResp.LocalKeyID {
		t.Fatalf("unexpected delete response: %+v", delResp)
	}
	if _, stillExists := findKeyByID(createResp.LocalKeyID); stillExists {
		t.Fatalf("deleted key still present in local vault")
	}
}

func TestAccountUnauthenticatedGuardsAndValidation(t *testing.T) {
	setupAccountTestEnv(t)

	// 未登录访问受保护接口均应返回 401
	protected := []struct {
		name   string
		h      http.HandlerFunc
		method string
		path   string
		body   any
	}{
		{"groups", apiAccountGroups, http.MethodGet, "/api/account/groups", nil},
		{"keys", apiAccountKeys, http.MethodGet, "/api/account/keys", nil},
		{"create", apiAccountKeyCreate, http.MethodPost, "/api/account/keys/create", map[string]any{"name": "k"}},
		{"update", apiAccountKeyUpdate, http.MethodPost, "/api/account/keys/update", map[string]any{"id": 1, "status": "active"}},
		{"delete", apiAccountKeyDelete, http.MethodPost, "/api/account/keys/delete", map[string]any{"id": 1}},
		{"import", apiAccountKeyImportLocal, http.MethodPost, "/api/account/keys/import-local", map[string]any{"id": 1}},
	}
	for _, tc := range protected {
		rec := callAccountHandler(t, tc.h, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s when logged out: got HTTP %d, want 401 (body=%s)", tc.name, rec.Code, rec.Body.String())
		}
	}

	// 参数边界校验（400）
	badCreate := callAccountHandler(t, apiAccountKeyCreate, http.MethodPost, "/api/account/keys/create", map[string]any{
		"name":          "bad-quota",
		"quota":         -5.0,
		"expiresInDays": 0,
	})
	if badCreate.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on negative quota, got %d", badCreate.Code)
	}
	badUpdate := callAccountHandler(t, apiAccountKeyUpdate, http.MethodPost, "/api/account/keys/update", map[string]any{
		"id":     1,
		"status": "deleted",
	})
	if badUpdate.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid status, got %d", badUpdate.Code)
	}
}

// TestAccountFlexInt64AndGroupUnbindRegression 回归验证 [P0-V22-1]：
// 兼容前端传数字与字符串（42 / "42" / "0" / "" / null）的 id 与 groupId，
// 并允许 apiAccountKeyUpdate 透传 group_id: 0 解绑分组。
func TestAccountFlexInt64AndGroupUnbindRegression(t *testing.T) {
	setupAccountTestEnv(t)

	const (
		demoAccess = "mock-access-flex-01"
		key42Sec   = "sk-mockflexkey-42-demo9999"
	)

	var (
		mu             sync.Mutex
		lastCreateBody map[string]any
		lastUpdatePath string
		lastUpdateBody map[string]any
		lastImportPath string
		lastDeletePath string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer "+demoAccess {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "message": "unauthorized"})
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/keys":
			var raw map[string]any
			_ = json.NewDecoder(r.Body).Decode(&raw)
			mu.Lock()
			lastCreateBody = raw
			mu.Unlock()
			var gid *int64
			if v, ok := raw["group_id"].(float64); ok && v > 0 {
				iv := int64(v)
				gid = &iv
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data": map[string]any{
					"id":       int64(42),
					"name":     raw["name"],
					"key":      key42Sec,
					"group_id": gid,
					"status":   "active",
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/keys/42":
			var raw map[string]any
			_ = json.NewDecoder(r.Body).Decode(&raw)
			mu.Lock()
			lastUpdatePath = r.URL.Path
			lastUpdateBody = raw
			mu.Unlock()
			var gid *int64
			if v, ok := raw["group_id"].(float64); ok && v > 0 {
				iv := int64(v)
				gid = &iv
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data": map[string]any{
					"id":       int64(42),
					"name":     "弹性测试KEY",
					"key":      key42Sec,
					"group_id": gid,
					"status":   "active",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/keys/42":
			mu.Lock()
			lastImportPath = r.URL.Path
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data": map[string]any{
					"id":     int64(42),
					"name":   "弹性测试KEY",
					"key":    key42Sec,
					"status": "active",
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/keys/42":
			mu.Lock()
			lastDeletePath = r.URL.Path
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    0,
				"message": "success",
				"data":    map[string]string{"message": "deleted"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	registerAccountTestSite(t, srv.URL)

	if err := saveAccountSession(&accountSession{
		SiteURL:     srv.URL,
		AccessToken: demoAccess,
		TokenMode:   "jwt",
		Email:       "flex@ohlao.test",
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	// 1. Create 支持字符串 groupId（"10"）与空串/0（未绑定分组，不透传 group_id）
	rec := callAccountHandler(t, apiAccountKeyCreate, http.MethodPost, "/api/account/keys/create", map[string]any{
		"name":    "StrGroupCreate",
		"groupId": "10",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create with string groupId failed: HTTP %d %s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	if got, ok := lastCreateBody["group_id"].(float64); !ok || int64(got) != 10 {
		mu.Unlock()
		t.Fatalf("expected upstream create group_id=10, got %+v", lastCreateBody)
	}
	mu.Unlock()

	for _, emptyVal := range []any{"", 0, "0", nil} {
		rec = callAccountHandler(t, apiAccountKeyCreate, http.MethodPost, "/api/account/keys/create", map[string]any{
			"name":    "UnboundCreate",
			"groupId": emptyVal,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("create with groupId=%#v failed: HTTP %d %s", emptyVal, rec.Code, rec.Body.String())
		}
		mu.Lock()
		if _, exists := lastCreateBody["group_id"]; exists {
			mu.Unlock()
			t.Fatalf("expected group_id omitted on create for %#v, got %+v", emptyVal, lastCreateBody)
		}
		mu.Unlock()
	}

	// Create 负数与非法字符串 groupId 仍须返回 400
	for _, badVal := range []any{-1, "-5", "abc"} {
		rec = callAccountHandler(t, apiAccountKeyCreate, http.MethodPost, "/api/account/keys/create", map[string]any{
			"name":    "BadGroupCreate",
			"groupId": badVal,
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for create groupId=%#v, got HTTP %d %s", badVal, rec.Code, rec.Body.String())
		}
	}

	// 2. Update 兼容字符串 id ("42") 与数字/字符串 groupId (5 / "5")
	for _, tc := range []struct {
		id  any
		gid any
		exp int64
	}{
		{"42", 5, 5},
		{"42", "7", 7},
		{42, "9", 9},
		// 解绑分组：0 / "0" / "" / null 均透传 group_id: 0
		{42, 0, 0},
		{"42", "0", 0},
		{"42", "", 0},
		{"42", nil, 0},
	} {
		rec = callAccountHandler(t, apiAccountKeyUpdate, http.MethodPost, "/api/account/keys/update", map[string]any{
			"id":      tc.id,
			"groupId": tc.gid,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("update id=%#v groupId=%#v failed: HTTP %d %s", tc.id, tc.gid, rec.Code, rec.Body.String())
		}
		assertNoSecretLeak(t, "flex update response", rec.Body.String(), demoAccess, key42Sec)
		mu.Lock()
		gotPath := lastUpdatePath
		gotVal, hasGID := lastUpdateBody["group_id"].(float64)
		mu.Unlock()
		if gotPath != "/api/v1/keys/42" || !hasGID || int64(gotVal) != tc.exp {
			t.Fatalf("update id=%#v groupId=%#v: upstream path=%q body=%+v, want group_id=%d", tc.id, tc.gid, gotPath, lastUpdateBody, tc.exp)
		}
	}

	// Update 省略 groupId 时不应透传 group_id
	rec = callAccountHandler(t, apiAccountKeyUpdate, http.MethodPost, "/api/account/keys/update", map[string]any{
		"id":     "42",
		"status": "inactive",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status only failed: HTTP %d %s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	if _, hasGID := lastUpdateBody["group_id"]; hasGID {
		mu.Unlock()
		t.Fatalf("expected group_id omitted when not provided, got %+v", lastUpdateBody)
	}
	mu.Unlock()

	// Update 非法 id 或负数 groupId 仍返回 400
	for _, payload := range []map[string]any{
		{"id": "", "groupId": 5},
		{"id": "abc", "groupId": 5},
		{"id": "42", "groupId": -1},
		{"id": "42", "groupId": "not-int"},
	} {
		rec = callAccountHandler(t, apiAccountKeyUpdate, http.MethodPost, "/api/account/keys/update", payload)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad update %+v, got HTTP %d %s", payload, rec.Code, rec.Body.String())
		}
	}

	// 3. ImportLocal 兼容字符串 id ("42") 且零明文回传
	impRec := callAccountHandler(t, apiAccountKeyImportLocal, http.MethodPost, "/api/account/keys/import-local", map[string]any{
		"id":         "42",
		"setDefault": true,
	})
	if impRec.Code != http.StatusOK {
		t.Fatalf("import-local string id failed: HTTP %d %s", impRec.Code, impRec.Body.String())
	}
	assertNoSecretLeak(t, "flex import-local response", impRec.Body.String(), demoAccess, key42Sec)
	mu.Lock()
	if lastImportPath != "/api/v1/keys/42" {
		mu.Unlock()
		t.Fatalf("expected GET /api/v1/keys/42, got %q", lastImportPath)
	}
	mu.Unlock()
	if currentKey() != key42Sec {
		t.Fatalf("expected imported key #42 to become current local key")
	}

	// 4. Delete 兼容字符串 id ("42") 并联动清理本地凭证池
	delRec := callAccountHandler(t, apiAccountKeyDelete, http.MethodPost, "/api/account/keys/delete", map[string]any{
		"id":          "42",
		"removeLocal": true,
		"localKeyId":  "",
	})
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete string id failed: HTTP %d %s", delRec.Code, delRec.Body.String())
	}
	mu.Lock()
	if lastDeletePath != "/api/v1/keys/42" {
		mu.Unlock()
		t.Fatalf("expected DELETE /api/v1/keys/42, got %q", lastDeletePath)
	}
	mu.Unlock()
	var delResp struct {
		OK           bool  `json:"ok"`
		DeletedID    int64 `json:"deletedId"`
		RemovedLocal bool  `json:"removedLocal"`
	}
	_ = json.Unmarshal(delRec.Body.Bytes(), &delResp)
	if !delResp.OK || delResp.DeletedID != 42 || !delResp.RemovedLocal {
		t.Fatalf("unexpected delete response: %+v", delResp)
	}
	if currentKey() == key42Sec {
		t.Fatalf("expected key #42 removed from local vault after delete")
	}
}
