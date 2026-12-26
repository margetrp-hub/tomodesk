package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------- 1. 站点白名单、常量与状态结构 ----------

const (
	accountSessionFileName   = "account.enc"
	accountSessionVersion    = 1
	accountHTTPTimeout       = 15 * time.Second
	accountMaxRespBytes      = 4 << 20 // 4 MiB
	accountMaxReqBytes       = 1 << 20 // 1 MiB
	accountMaxKeyListPages   = 5
	accountCaptchaGuideError = "该站点已开启人机验证，请点「打开官网登录」获取令牌或使用官方网页一键直连"
)

var (
	// accountOfficialSites 官方预置站点白名单（开源版默认为空，-tags ohlao 预置官方站点）。
	accountOfficialSites = append([]string(nil), editionOfficialAccountSites...)

	accountOfficialHosts = func() map[string]bool {
		m := map[string]bool{}
		for _, raw := range editionOfficialAccountSites {
			if u, err := neturl.Parse(raw); err == nil && u.Hostname() != "" {
				m[strings.ToLower(u.Hostname())] = true
			}
		}
		return m
	}()

	errAccountNotLoggedIn    = errors.New("请先登录云端站点账号")
	errAccountSessionExpired = errors.New("登录会话已过期，请重新登录")

	accountMu            sync.Mutex
	accountRefreshMu     sync.Mutex
	accountCache         *accountSession
	accountLoadedPath    string
	accountGroupsCache   map[int64]accountGroupItem
	accountCloudLocalMap = map[int64]string{}
	accountLocalKeySeq   uint64

	// 仅供单元测试注入 httptest.NewServer 临时站点，生产路径永远为空。
	accountTestMu          sync.RWMutex
	accountTestAllowedURLs map[string]bool

	accountJWTRe         = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)
	accountPersonalKeyRe = regexp.MustCompile(`\b(?:uak|pak)[-_][A-Za-z0-9_-]{6,}`)
)

// accountSession 保存在内存与加密文件 account.enc 中；所有敏感令牌绝不以明文落盘或返回前端。
type accountSession struct {
	SiteURL      string  `json:"siteUrl"`
	AccessToken  string  `json:"accessToken"`
	RefreshToken string  `json:"refreshToken,omitempty"`
	TokenMode    string  `json:"tokenMode"` // "password" | "jwt" | "personal_key"
	UserID       int64   `json:"userId,omitempty"`
	Email        string  `json:"email,omitempty"`
	Username     string  `json:"username,omitempty"`
	Role         string  `json:"role,omitempty"`
	Balance      float64 `json:"balance,omitempty"`
	Status       string  `json:"status,omitempty"`
	ExpiresAt    int64   `json:"expiresAt,omitempty"`
	UpdatedAt    int64   `json:"updatedAt,omitempty"`
}

type accountSessionFile struct {
	Version int    `json:"version"`
	Enc     string `json:"enc"`
}

// accountStateView 对外暴露的账号脱敏状态视图（严禁包含任何令牌字段）。
type accountStateView struct {
	OK           bool     `json:"ok"`
	LoggedIn     bool     `json:"loggedIn"`
	SiteURL      string   `json:"siteUrl"`
	AllowedSites []string `json:"allowedSites"`
	UserID       int64    `json:"userId,omitempty"`
	Email        string   `json:"email,omitempty"`
	Username     string   `json:"username,omitempty"`
	Role         string   `json:"role,omitempty"`
	Balance      float64  `json:"balance"`
	Status       string   `json:"status,omitempty"`
	TokenMode    string   `json:"tokenMode,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// accountGroupItem 可用分组与实际倍率视图。
type accountGroupItem struct {
	ID                 int64   `json:"id"`
	Name               string  `json:"name"`
	Description        string  `json:"description"`
	Platform           string  `json:"platform"`
	RateMultiplier     float64 `json:"rateMultiplier"`
	BaseRateMultiplier float64 `json:"baseRateMultiplier,omitempty"`
	CustomRate         bool    `json:"customRate,omitempty"`
	SubscriptionType   string  `json:"subscriptionType"`
	Status             string  `json:"status"`
	IsExclusive        bool    `json:"isExclusive,omitempty"`
	ClaudeCodeOnly     bool    `json:"claudeCodeOnly,omitempty"`
}

// accountCloudKeyView 云端 API Key 脱敏视图（绝不包含明文 sk-... 密钥）。
type accountCloudKeyView struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	KeyMask        string  `json:"keyMask"`
	Status         string  `json:"status"`
	GroupID        *int64  `json:"groupId"`
	GroupName      string  `json:"groupName,omitempty"`
	GroupPlatform  string  `json:"groupPlatform,omitempty"`
	RateMultiplier float64 `json:"rateMultiplier,omitempty"`
	Quota          float64 `json:"quota"`
	QuotaUsed      float64 `json:"quotaUsed"`
	StickyMode     string  `json:"stickyMode,omitempty"`
	ExpiresAt      string  `json:"expiresAt,omitempty"`
	LastUsedAt     string  `json:"lastUsedAt,omitempty"`
	CreatedAt      string  `json:"createdAt,omitempty"`
	InLocalVault   bool    `json:"inLocalVault"`
	LocalKeyID     string  `json:"localKeyId,omitempty"`
	LocalLabel     string  `json:"localLabel,omitempty"`
	IsLocalCurrent bool    `json:"isLocalCurrent,omitempty"`
}

// ---------- 2. 上游 sub2api 响应解析结构体 ----------

type upstreamEnvelope struct {
	Code    *int            `json:"code"`
	Message string          `json:"message"`
	Error   string          `json:"error"`
	Reason  string          `json:"reason"`
	Data    json.RawMessage `json:"data"`
}

type upstreamUser struct {
	ID       int64   `json:"id"`
	Email    string  `json:"email"`
	Username string  `json:"username"`
	Role     string  `json:"role"`
	Balance  float64 `json:"balance"`
	Status   string  `json:"status"`
}

type upstreamLoginPayload struct {
	AccessToken     string        `json:"access_token"`
	RefreshToken    string        `json:"refresh_token"`
	ExpiresIn       int           `json:"expires_in"`
	TokenType       string        `json:"token_type"`
	User            *upstreamUser `json:"user"`
	Requires2FA     bool          `json:"requires_2fa"`
	TempToken       string        `json:"temp_token"`
	UserEmailMasked string        `json:"user_email_masked"`
	EmailMasked     string        `json:"email_masked"`
}

type upstreamRefreshPayload struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
}

type upstreamGroup struct {
	ID               int64   `json:"id"`
	Name             string  `json:"name"`
	Description      string  `json:"description"`
	Platform         string  `json:"platform"`
	RateMultiplier   float64 `json:"rate_multiplier"`
	SubscriptionType string  `json:"subscription_type"`
	Status           string  `json:"status"`
	IsExclusive      bool    `json:"is_exclusive"`
	ClaudeCodeOnly   bool    `json:"claude_code_only"`
}

type upstreamAPIKey struct {
	ID         int64          `json:"id"`
	UserID     int64          `json:"user_id"`
	Key        string         `json:"key"`
	Name       string         `json:"name"`
	GroupID    *int64         `json:"group_id"`
	Status     string         `json:"status"`
	Quota      float64        `json:"quota"`
	QuotaUsed  float64        `json:"quota_used"`
	StickyMode string         `json:"sticky_mode"`
	ExpiresAt  *string        `json:"expires_at"`
	LastUsedAt *string        `json:"last_used_at"`
	CreatedAt  string         `json:"created_at"`
	Group      *upstreamGroup `json:"group"`
}

type upstreamPaginatedKeys struct {
	Items    []upstreamAPIKey `json:"items"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
	Pages    int              `json:"pages"`
}

// ---------- 3. URL 白名单（防 SSRF）与脱敏工具 ----------

func officialAccountSitesCopy() []string {
	out := make([]string, len(accountOfficialSites))
	copy(out, accountOfficialSites)
	return out
}

func allowedAccountSitesCopy() []string {
	out := make([]string, 0, len(accountOfficialSites)+4)
	seen := map[string]bool{}
	for _, s := range accountOfficialSites {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	setMu.Lock()
	customs := append([]string(nil), cfg.CustomSites...)
	setMu.Unlock()
	for _, raw := range customs {
		if norm, err := validateCustomSub2APISiteURL(raw); err == nil && !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out
}

func isRegisteredCustomSiteURL(norm string) bool {
	want := strings.TrimRight(strings.TrimSpace(norm), "/")
	if want == "" {
		return false
	}
	setMu.Lock()
	customs := append([]string(nil), cfg.CustomSites...)
	setMu.Unlock()
	for _, raw := range customs {
		if cNorm, err := validateCustomSub2APISiteURL(raw); err == nil && strings.EqualFold(cNorm, want) {
			return true
		}
	}
	return false
}

func cachedAccountGroupsSnapshot() []accountGroupItem {
	accountMu.Lock()
	defer accountMu.Unlock()
	if len(accountGroupsCache) == 0 {
		return []accountGroupItem{}
	}
	out := make([]accountGroupItem, 0, len(accountGroupsCache))
	for _, g := range accountGroupsCache {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func isAccountTestURLAllowed(norm string) bool {
	accountTestMu.RLock()
	defer accountTestMu.RUnlock()
	return accountTestAllowedURLs != nil && accountTestAllowedURLs[norm]
}

// validateAccountSiteURL 严格校验上游站点 URL，仅放行官方 HTTPS 域名白名单或用户已显式登记的合法自定义 sub2api 站点，拦截一切 SSRF 向量。
func validateAccountSiteURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("站点地址不能为空")
	}
	if strings.ContainsAny(raw, " \t\r\n\x00\\") {
		return "", fmt.Errorf("站点地址包含非法字符")
	}
	u, err := neturl.Parse(raw)
	if err != nil || u == nil {
		return "", fmt.Errorf("站点地址格式无效")
	}
	if u.User != nil {
		return "", fmt.Errorf("站点地址不允许包含用户信息")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("站点地址不允许携带查询参数或锚点")
	}
	cleanPath := strings.TrimRight(u.Path, "/")
	if cleanPath != "" {
		return "", fmt.Errorf("站点地址仅允许根域名基址")
	}

	norm := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	if isAccountTestURLAllowed(norm) {
		return norm, nil
	}

	if !strings.EqualFold(u.Scheme, "https") {
		return "", fmt.Errorf("仅允许使用 HTTPS 官方站点")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	port := strings.TrimSpace(u.Port())
	if accountOfficialHosts[host] {
		if port != "" && port != "443" {
			return "", fmt.Errorf("不允许指定非标准端口")
		}
		return "https://" + host, nil
	}
	if customNorm, cerr := validateCustomSub2APISiteURL(raw); cerr == nil && isRegisteredCustomSiteURL(customNorm) {
		return customNorm, nil
	}
	if port != "" && port != "443" {
		return "", fmt.Errorf("不允许指定非标准端口")
	}
	return "", fmt.Errorf("站点 %q 不在官方可信域名白名单内", host)
}

// resolveAccountSiteURL 若用户指定了 siteUrl 则强制白名单校验；留空时回退至 activeRegister() 并同样校验。
func resolveAccountSiteURL(requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		return validateAccountSiteURL(requested)
	}
	if def := strings.TrimSpace(activeRegister()); def != "" {
		if norm, err := validateAccountSiteURL(def); err == nil {
			return norm, nil
		}
	}
	if len(accountOfficialSites) > 0 {
		return accountOfficialSites[0], nil
	}
	if sites := allowedAccountSitesCopy(); len(sites) > 0 {
		return sites[0], nil
	}
	return "", nil
}

func defaultAccountSiteURL() string {
	if norm, err := resolveAccountSiteURL(""); err == nil && norm != "" {
		return norm
	}
	if len(accountOfficialSites) > 0 {
		return accountOfficialSites[0]
	}
	return ""
}

// sanitizeAccountError 剥离错误消息中可能偶然回显的密钥、JWT 或个人令牌。
func sanitizeAccountError(s string) string {
	s = redactSecrets(s)
	s = accountJWTRe.ReplaceAllString(s, "[redacted-jwt]")
	s = accountPersonalKeyRe.ReplaceAllString(s, "[redacted-token]")
	return strings.TrimSpace(s)
}

func maskEmailAddress(email string) string {
	email = strings.TrimSpace(email)
	at := strings.IndexByte(email, '@')
	if at <= 0 || at >= len(email)-1 {
		if len(email) <= 2 {
			return "***"
		}
		return email[:1] + "***"
	}
	local, domain := email[:at], email[at+1:]
	if len(local) <= 2 {
		return local[:1] + "***@" + domain
	}
	return local[:2] + "***@" + domain
}

func isPersonalAPIKeyToken(tok string) bool {
	return strings.HasPrefix(tok, "uak_") || strings.HasPrefix(tok, "pak-") || strings.HasPrefix(tok, "pak_")
}

func normalizeIncomingToken(raw string) (token string, mode string, err error) {
	tok := strings.TrimSpace(raw)
	if len(tok) >= 7 && strings.EqualFold(tok[:7], "bearer ") {
		tok = strings.TrimSpace(tok[7:])
	}
	if tok == "" {
		return "", "", fmt.Errorf("令牌不能为空")
	}
	if len(tok) < 8 || len(tok) > 4096 || strings.ContainsAny(tok, " \t\r\n\x00") {
		return "", "", fmt.Errorf("令牌格式无效")
	}
	if isPersonalAPIKeyToken(tok) {
		return tok, "personal_key", nil
	}
	return tok, "jwt", nil
}

func isCaptchaError(message, reason, rawBody string) bool {
	combined := strings.ToLower(message + " " + reason + " " + rawBody)
	if strings.Contains(combined, "totp") || strings.Contains(combined, "2fa") {
		if !strings.Contains(combined, "captcha") && !strings.Contains(combined, "turnstile") && !strings.Contains(combined, "人机验证") {
			return false
		}
	}
	for _, kw := range []string{
		"captcha",
		"turnstile",
		"人机验证",
		"人机校验",
		"验证码",
		"滑块验证",
		"安全验证",
	} {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	return false
}

// ---------- 4. 本地加密会话持久化（account.enc，0600，零明文落盘） ----------

func accountSessionPath() string {
	return filepath.Join(appData(), appName, accountSessionFileName)
}

func cloneAccountSession(s *accountSession) *accountSession {
	if s == nil {
		return nil
	}
	cp := *s
	return &cp
}

func resetAccountSessionMemory() {
	accountMu.Lock()
	if accountCache != nil {
		accountCache.AccessToken = ""
		accountCache.RefreshToken = ""
	}
	accountCache = nil
	accountLoadedPath = ""
	accountGroupsCache = nil
	accountCloudLocalMap = map[int64]string{}
	accountMu.Unlock()
}

func loadAccountSession() *accountSession {
	p := accountSessionPath()
	accountMu.Lock()
	defer accountMu.Unlock()
	if accountLoadedPath == p {
		return cloneAccountSession(accountCache)
	}
	accountLoadedPath = p
	accountCache = nil
	accountGroupsCache = nil
	accountCloudLocalMap = map[int64]string{}

	raw, err := os.ReadFile(p)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var wrap accountSessionFile
	if err := json.Unmarshal(raw, &wrap); err != nil || strings.TrimSpace(wrap.Enc) == "" {
		return nil
	}
	plain, err := unprotect(wrap.Enc)
	if err != nil {
		return nil
	}
	var sess accountSession
	if err := json.Unmarshal(plain, &sess); err != nil {
		return nil
	}
	if strings.TrimSpace(sess.AccessToken) == "" {
		return nil
	}
	normSite, err := validateAccountSiteURL(sess.SiteURL)
	if err != nil {
		return nil
	}
	sess.SiteURL = normSite
	accountCache = &sess
	return cloneAccountSession(accountCache)
}

func saveAccountSession(sess *accountSession) error {
	if sess == nil || strings.TrimSpace(sess.AccessToken) == "" {
		return fmt.Errorf("无效会话")
	}
	normSite, err := validateAccountSiteURL(sess.SiteURL)
	if err != nil {
		return err
	}
	cp := *sess
	cp.SiteURL = normSite
	cp.UpdatedAt = time.Now().Unix()

	plain, err := json.Marshal(&cp)
	if err != nil {
		return err
	}
	enc, err := protect(plain)
	// 立即清零临时明文切片
	for i := range plain {
		plain[i] = 0
	}
	if err != nil {
		return fmt.Errorf("加密保存账号会话失败: %w", err)
	}
	payload, err := json.MarshalIndent(accountSessionFile{
		Version: accountSessionVersion,
		Enc:     enc,
	}, "", "  ")
	if err != nil {
		return err
	}

	p := accountSessionPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := atomicWriteFile(p, payload, 0o600); err != nil {
		return err
	}

	accountMu.Lock()
	accountCache = &cp
	accountLoadedPath = p
	accountMu.Unlock()
	return nil
}

func clearAccountSession() {
	p := accountSessionPath()
	accountMu.Lock()
	if accountCache != nil {
		accountCache.AccessToken = ""
		accountCache.RefreshToken = ""
	}
	accountCache = nil
	accountLoadedPath = p
	accountGroupsCache = nil
	accountCloudLocalMap = map[int64]string{}
	accountMu.Unlock()
	_ = os.Remove(p)
}

func sessionToStateView(sess *accountSession, ok bool, errMsg string) accountStateView {
	if sess == nil {
		return accountStateView{
			OK:           ok,
			LoggedIn:     false,
			SiteURL:      defaultAccountSiteURL(),
			AllowedSites: allowedAccountSitesCopy(),
			Error:        sanitizeAccountError(errMsg),
		}
	}
	return accountStateView{
		OK:           ok,
		LoggedIn:     true,
		SiteURL:      sess.SiteURL,
		AllowedSites: allowedAccountSitesCopy(),
		UserID:       sess.UserID,
		Email:        sess.Email,
		Username:     sess.Username,
		Role:         sess.Role,
		Balance:      sess.Balance,
		Status:       sess.Status,
		TokenMode:    sess.TokenMode,
		Error:        sanitizeAccountError(errMsg),
	}
}

func applyUserToSession(sess *accountSession, u *upstreamUser) bool {
	if sess == nil || u == nil {
		return false
	}
	changed := sess.UserID != u.ID ||
		sess.Email != u.Email ||
		sess.Username != u.Username ||
		sess.Role != u.Role ||
		sess.Balance != u.Balance ||
		sess.Status != u.Status
	sess.UserID = u.ID
	sess.Email = strings.TrimSpace(u.Email)
	sess.Username = strings.TrimSpace(u.Username)
	sess.Role = strings.TrimSpace(u.Role)
	sess.Balance = u.Balance
	sess.Status = strings.TrimSpace(u.Status)
	return changed
}

// ---------- 5. 安全上游 HTTP 客户端、JSON 外壳解包与 401 自动续签 ----------

func newAccountHTTPClient(baseSiteURL string) *http.Client {
	baseParsed, _ := neturl.Parse(baseSiteURL)
	return &http.Client{
		Timeout: accountHTTPTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("重定向次数过多")
			}
			// 禁止跨站重定向或降级协议，防止凭据外泄与重定向 SSRF
			if baseParsed == nil ||
				!strings.EqualFold(req.URL.Scheme, baseParsed.Scheme) ||
				!strings.EqualFold(req.URL.Host, baseParsed.Host) {
				return fmt.Errorf("已拦截跨站或非安全重定向")
			}
			return nil
		},
	}
}

// unwrapUpstreamJSON 同时兼容 sub2api 标准包裹格式 {"code":0,"message":"success","data":...} 与非包裹直接 JSON。
func unwrapUpstreamJSON(body []byte) (data json.RawMessage, envCode int, envMsg string, envReason string, hasEnvelope bool) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, 0, "", "", false
	}
	if trimmed[0] == '[' {
		return trimmed, 0, "", "", false
	}
	if trimmed[0] != '{' {
		return trimmed, 0, "", "", false
	}
	var env upstreamEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return trimmed, 0, "", "", false
	}
	dataTrim := bytes.TrimSpace(env.Data)
	hasData := len(dataTrim) > 0 && !bytes.Equal(dataTrim, []byte("null"))
	if env.Code != nil && (hasData || env.Message != "" || env.Reason != "" || env.Error != "") {
		hasEnvelope = true
		envCode = *env.Code
		envMsg = firstNonEmpty(env.Message, env.Error)
		envReason = env.Reason
		if hasData {
			return dataTrim, envCode, envMsg, envReason, true
		}
		return nil, envCode, envMsg, envReason, true
	}
	// 非包裹但含错误提示的直接 JSON（例如 {"error":"..."} 或 {"message":"..."}）
	envMsg = firstNonEmpty(env.Error, env.Message)
	envReason = env.Reason
	return trimmed, 0, envMsg, envReason, false
}

type upstreamRawResult struct {
	StatusCode  int
	RawBody     []byte
	Data        json.RawMessage
	EnvCode     int
	EnvMsg      string
	EnvReason   string
	HasEnvelope bool
}

func (u *upstreamRawResult) isSuccess() bool {
	if u.StatusCode < 200 || u.StatusCode >= 300 {
		return false
	}
	if u.HasEnvelope && u.EnvCode != 0 {
		return false
	}
	return true
}

func (u *upstreamRawResult) errMessage(fallback string) string {
	msg := firstNonEmpty(u.EnvMsg, u.EnvReason)
	if msg == "" {
		if u.StatusCode > 0 {
			msg = fmt.Sprintf("%s (HTTP %d)", fallback, u.StatusCode)
		} else {
			msg = fallback
		}
	}
	return sanitizeAccountError(msg)
}

func doAccountRequest(ctx context.Context, siteURL, method, path string, payload any, accessToken, tokenMode string) (*upstreamRawResult, error) {
	normSite, err := validateAccountSiteURL(siteURL)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	var bodyReader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, normSite+path, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OHLAO-Assistant/"+version)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok := strings.TrimSpace(accessToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
		if tokenMode == "personal_key" || isPersonalAPIKeyToken(tok) {
			req.Header.Set("X-User-API-Key", tok)
		}
	}

	resp, err := newAccountHTTPClient(normSite).Do(req)
	if err != nil {
		return nil, fmt.Errorf("网络请求失败: %s", sanitizeAccountError(err.Error()))
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, accountMaxRespBytes))
	if err != nil {
		return nil, fmt.Errorf("读取响应失败")
	}
	data, code, msg, reason, hasEnv := unwrapUpstreamJSON(raw)
	return &upstreamRawResult{
		StatusCode:  resp.StatusCode,
		RawBody:     raw,
		Data:        data,
		EnvCode:     code,
		EnvMsg:      msg,
		EnvReason:   reason,
		HasEnvelope: hasEnv,
	}, nil
}

// refreshAccountSessionIfNeeded 使用 accountRefreshMu 串行化静默续签，避免并发请求重复消费一次性 Refresh Token。
func refreshAccountSessionIfNeeded(ctx context.Context, failedAccessToken string) (*accountSession, error) {
	accountRefreshMu.Lock()
	defer accountRefreshMu.Unlock()

	cur := loadAccountSession()
	if cur == nil {
		return nil, errAccountNotLoggedIn
	}
	// 若已有其他并发请求抢先完成续签，直接复用最新令牌
	if cur.AccessToken != "" && cur.AccessToken != failedAccessToken {
		return cur, nil
	}
	if strings.TrimSpace(cur.RefreshToken) == "" || cur.TokenMode == "personal_key" {
		return nil, errAccountSessionExpired
	}

	res, err := doAccountRequest(ctx, cur.SiteURL, http.MethodPost, "/api/v1/auth/refresh", map[string]string{
		"refresh_token": cur.RefreshToken,
	}, "", "")
	if err != nil {
		// 瞬时网络失败不销毁本地会话
		return nil, err
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusBadRequest {
		clearAccountSession()
		return nil, errAccountSessionExpired
	}
	if !res.isSuccess() {
		return nil, fmt.Errorf("%s", res.errMessage("刷新令牌失败"))
	}

	var parsed upstreamRefreshPayload
	if err := json.Unmarshal(res.Data, &parsed); err != nil || strings.TrimSpace(parsed.AccessToken) == "" {
		return nil, fmt.Errorf("解析刷新令牌响应失败")
	}
	cur.AccessToken = strings.TrimSpace(parsed.AccessToken)
	if rt := strings.TrimSpace(parsed.RefreshToken); rt != "" {
		cur.RefreshToken = rt
	}
	if parsed.ExpiresIn > 0 {
		cur.ExpiresAt = time.Now().Add(time.Duration(parsed.ExpiresIn) * time.Second).Unix()
	}
	if err := saveAccountSession(cur); err != nil {
		return nil, err
	}
	return cur, nil
}

// doAuthedAccountRequest 自动携带会话令牌；遇 401 时静默调用 /api/v1/auth/refresh 续签并重试一次。
func doAuthedAccountRequest(ctx context.Context, method, path string, payload any) (*upstreamRawResult, *accountSession, error) {
	sess := loadAccountSession()
	if sess == nil || strings.TrimSpace(sess.AccessToken) == "" {
		return nil, nil, errAccountNotLoggedIn
	}
	res, err := doAccountRequest(ctx, sess.SiteURL, method, path, payload, sess.AccessToken, sess.TokenMode)
	if err != nil {
		return nil, sess, err
	}
	if res.StatusCode != http.StatusUnauthorized && !(res.HasEnvelope && res.EnvCode == http.StatusUnauthorized) {
		return res, sess, nil
	}

	// 尝试静默续签一次
	if strings.TrimSpace(sess.RefreshToken) != "" && sess.TokenMode != "personal_key" {
		refreshed, rerr := refreshAccountSessionIfNeeded(ctx, sess.AccessToken)
		if rerr != nil {
			return res, sess, rerr
		}
		res2, err2 := doAccountRequest(ctx, refreshed.SiteURL, method, path, payload, refreshed.AccessToken, refreshed.TokenMode)
		if err2 != nil {
			return nil, refreshed, err2
		}
		if res2.StatusCode == http.StatusUnauthorized || (res2.HasEnvelope && res2.EnvCode == http.StatusUnauthorized) {
			clearAccountSession()
			return res2, nil, errAccountSessionExpired
		}
		return res2, refreshed, nil
	}

	clearAccountSession()
	return res, nil, errAccountSessionExpired
}

func decodeUpstreamUser(data json.RawMessage) (*upstreamUser, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("用户信息为空")
	}
	// 先兼容嵌套 {"user": {...}} 格式
	var nested struct {
		User *upstreamUser `json:"user"`
	}
	if json.Unmarshal(data, &nested) == nil && nested.User != nil && (nested.User.Email != "" || nested.User.ID > 0 || nested.User.Username != "") {
		return nested.User, nil
	}
	var u upstreamUser
	if err := json.Unmarshal(data, &u); err != nil {
		return nil, err
	}
	if u.ID == 0 && u.Email == "" && u.Username == "" {
		return nil, fmt.Errorf("无法识别用户信息")
	}
	return &u, nil
}

func fetchUpstreamMeWithToken(ctx context.Context, siteURL, token, tokenMode string) (*upstreamUser, int, string, error) {
	res, err := doAccountRequest(ctx, siteURL, http.MethodGet, "/api/v1/auth/me", nil, token, tokenMode)
	if err != nil {
		return nil, 0, "", err
	}
	if !res.isSuccess() {
		return nil, res.StatusCode, res.errMessage("验证令牌失败"), fmt.Errorf("%s", res.errMessage("验证令牌失败"))
	}
	u, err := decodeUpstreamUser(res.Data)
	if err != nil {
		return nil, res.StatusCode, "解析用户信息失败", err
	}
	return u, res.StatusCode, "", nil
}

func fetchUpstreamGroupsAndRates(ctx context.Context) ([]accountGroupItem, map[string]float64, error) {
	res, _, err := doAuthedAccountRequest(ctx, http.MethodGet, "/api/v1/groups/available", nil)
	if err != nil {
		return nil, nil, err
	}
	if !res.isSuccess() {
		return nil, nil, fmt.Errorf("%s", res.errMessage("获取可用分组失败"))
	}

	var rawGroups []upstreamGroup
	if err := json.Unmarshal(res.Data, &rawGroups); err != nil {
		// 兼容 {"items": [...]} 或 {"groups": [...]}
		var wrapped struct {
			Items  []upstreamGroup `json:"items"`
			Groups []upstreamGroup `json:"groups"`
		}
		if werr := json.Unmarshal(res.Data, &wrapped); werr != nil {
			return nil, nil, fmt.Errorf("解析可用分组列表失败")
		}
		if len(wrapped.Items) > 0 {
			rawGroups = wrapped.Items
		} else {
			rawGroups = wrapped.Groups
		}
	}

	// 获取用户专属分组倍率（非致命，失败时沿用分组默认倍率）
	customRates := map[int64]float64{}
	rateRes, _, rateErr := doAuthedAccountRequest(ctx, http.MethodGet, "/api/v1/groups/rates", nil)
	if rateErr == nil && rateRes != nil && rateRes.isSuccess() && len(bytes.TrimSpace(rateRes.Data)) > 0 {
		var parsedRates map[int64]float64
		if json.Unmarshal(rateRes.Data, &parsedRates) == nil {
			customRates = parsedRates
		}
	}

	items := make([]accountGroupItem, 0, len(rawGroups))
	cacheMap := make(map[int64]accountGroupItem, len(rawGroups))
	ratesOut := make(map[string]float64, len(customRates))
	for gid, r := range customRates {
		ratesOut[fmt.Sprintf("%d", gid)] = r
	}
	for _, g := range rawGroups {
		item := accountGroupItem{
			ID:               g.ID,
			Name:             strings.TrimSpace(g.Name),
			Description:      strings.TrimSpace(g.Description),
			Platform:         strings.TrimSpace(g.Platform),
			RateMultiplier:   g.RateMultiplier,
			SubscriptionType: strings.TrimSpace(g.SubscriptionType),
			Status:           strings.TrimSpace(g.Status),
			IsExclusive:      g.IsExclusive,
			ClaudeCodeOnly:   g.ClaudeCodeOnly,
		}
		if r, ok := customRates[g.ID]; ok && r > 0 {
			item.BaseRateMultiplier = g.RateMultiplier
			item.RateMultiplier = r
			item.CustomRate = true
		}
		items = append(items, item)
		cacheMap[item.ID] = item
	}

	accountMu.Lock()
	accountGroupsCache = cacheMap
	accountMu.Unlock()

	return items, ratesOut, nil
}

func cachedGroupInfo(groupID *int64) (accountGroupItem, bool) {
	if groupID == nil || *groupID <= 0 {
		return accountGroupItem{}, false
	}
	accountMu.Lock()
	defer accountMu.Unlock()
	if accountGroupsCache == nil {
		return accountGroupItem{}, false
	}
	g, ok := accountGroupsCache[*groupID]
	return g, ok
}

// ---------- 6. 本地加密凭证池联动（入库 / 更新标签 / 删除 / 同步多端） ----------

func nextLocalKeyID() string {
	seq := atomic.AddUint64(&accountLocalKeySeq, 1)
	return fmt.Sprintf("k%d_%d", time.Now().UnixNano(), seq)
}

func buildLocalKeyLabel(name, groupName string) string {
	name = strings.TrimSpace(name)
	groupName = strings.TrimSpace(groupName)
	if name == "" && groupName == "" {
		return "OHLAO 云端 KEY"
	}
	if name == "" {
		return groupName
	}
	if groupName == "" || strings.Contains(name, groupName) {
		return name
	}
	return fmt.Sprintf("%s (%s)", name, groupName)
}

func resolveGroupMetaForKey(k *upstreamAPIKey) (groupName, groupPlatform string, rate float64) {
	if k == nil {
		return "", "", 0
	}
	if k.Group != nil {
		groupName = strings.TrimSpace(k.Group.Name)
		groupPlatform = strings.TrimSpace(k.Group.Platform)
		rate = k.Group.RateMultiplier
	}
	if cg, ok := cachedGroupInfo(k.GroupID); ok {
		if groupName == "" {
			groupName = cg.Name
		}
		if groupPlatform == "" {
			groupPlatform = cg.Platform
		}
		if cg.CustomRate && cg.RateMultiplier > 0 {
			rate = cg.RateMultiplier
		} else if rate == 0 {
			rate = cg.RateMultiplier
		}
	}
	return groupName, groupPlatform, rate
}

func rememberCloudLocalBinding(cloudID int64, localID string) {
	if cloudID <= 0 || strings.TrimSpace(localID) == "" {
		return
	}
	accountMu.Lock()
	if accountCloudLocalMap == nil {
		accountCloudLocalMap = map[int64]string{}
	}
	accountCloudLocalMap[cloudID] = localID
	accountMu.Unlock()
}

func lookupCloudLocalBinding(cloudID int64) string {
	if cloudID <= 0 {
		return ""
	}
	accountMu.Lock()
	defer accountMu.Unlock()
	if accountCloudLocalMap == nil {
		return ""
	}
	return accountCloudLocalMap[cloudID]
}

func forgetCloudLocalBinding(cloudID int64) {
	accountMu.Lock()
	delete(accountCloudLocalMap, cloudID)
	accountMu.Unlock()
}

// upsertLocalVaultKey 将云端密钥写入本地加密凭证池（通过 saveSettings() 走 DPAPI / AES-256-GCM 加密）。
func upsertLocalVaultKey(cloudID int64, secretKey, label string, setDefault bool, groupMeta ...string) (localID string, finalLabel string, alreadyExisted bool) {
	secretKey = strings.TrimSpace(secretKey)
	label = strings.TrimSpace(label)
	var groupPlatform, groupName string
	if len(groupMeta) > 0 {
		groupPlatform = normalizeSub2APIGroupPlatform(groupMeta[0])
	}
	if len(groupMeta) > 1 {
		groupName = strings.TrimSpace(groupMeta[1])
	}
	setMu.Lock()
	for i := range cfg.Keys {
		if strings.TrimSpace(cfg.Keys[i].Key) == secretKey {
			localID = cfg.Keys[i].ID
			alreadyExisted = true
			if label != "" {
				cfg.Keys[i].Label = label
			}
			if groupPlatform != "" {
				cfg.Keys[i].GroupPlatform = groupPlatform
			}
			if groupName != "" {
				cfg.Keys[i].GroupName = groupName
			}
			finalLabel = cfg.Keys[i].Label
			break
		}
	}
	if localID == "" {
		localID = nextLocalKeyID()
		finalLabel = label
		cfg.Keys = append(cfg.Keys, keyEntry{
			ID:            localID,
			Key:           secretKey,
			Label:         finalLabel,
			GroupPlatform: groupPlatform,
			GroupName:     groupName,
		})
	}
	if setDefault || cfg.CurrentID == "" {
		cfg.CurrentID = localID
		cfg.Key = ""
	}
	setMu.Unlock()
	saveSettings()
	rememberCloudLocalBinding(cloudID, localID)
	return localID, finalLabel, alreadyExisted
}

func updateLocalVaultLabel(cloudID int64, secretKey, newLabel string) (updated bool, localID string) {
	secretKey = strings.TrimSpace(secretKey)
	newLabel = strings.TrimSpace(newLabel)
	if newLabel == "" {
		return false, ""
	}
	boundLocalID := lookupCloudLocalBinding(cloudID)
	setMu.Lock()
	for i := range cfg.Keys {
		if (secretKey != "" && strings.TrimSpace(cfg.Keys[i].Key) == secretKey) ||
			(boundLocalID != "" && cfg.Keys[i].ID == boundLocalID) {
			cfg.Keys[i].Label = newLabel
			localID = cfg.Keys[i].ID
			updated = true
			break
		}
	}
	setMu.Unlock()
	if updated {
		saveSettings()
		rememberCloudLocalBinding(cloudID, localID)
	}
	return updated, localID
}

func removeLocalVaultKey(cloudID int64, secretKey, explicitLocalID string) (removed bool, localID string) {
	secretKey = strings.TrimSpace(secretKey)
	targetID := strings.TrimSpace(explicitLocalID)
	if targetID == "" {
		targetID = lookupCloudLocalBinding(cloudID)
	}
	setMu.Lock()
	out := make([]keyEntry, 0, len(cfg.Keys))
	for _, k := range cfg.Keys {
		match := (targetID != "" && k.ID == targetID) || (secretKey != "" && strings.TrimSpace(k.Key) == secretKey)
		if match && !removed {
			removed = true
			localID = k.ID
			continue
		}
		out = append(out, k)
	}
	if removed {
		cfg.Keys = out
		if cfg.CurrentID == localID {
			cfg.CurrentID = ""
			if len(cfg.Keys) > 0 {
				cfg.CurrentID = cfg.Keys[0].ID
			}
		}
		for pid, kid := range cfg.PlatformKeys {
			if kid == localID {
				delete(cfg.PlatformKeys, pid)
			}
		}
	}
	setMu.Unlock()
	if removed {
		saveSettings()
	}
	forgetCloudLocalBinding(cloudID)
	return removed, localID
}

func normalizeSyncPlatformTargets(rawList []string) []string {
	if len(rawList) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	addID := func(id string) {
		if _, ok := findPlatformMeta(id); ok && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, raw := range rawList {
		p := strings.ToLower(strings.TrimSpace(raw))
		switch p {
		case "":
			continue
		case "all":
			for _, m := range platformRegistry {
				addID(m.ID)
			}
		case "current":
			setMu.Lock()
			ap := strings.TrimSpace(cfg.ActivePlatform)
			setMu.Unlock()
			if ap == "" {
				ap = "antigravity"
			}
			addID(ap)
		case "claudecode", "claude-code":
			addID("claude")
		case "geminicli", "gemini-cli":
			addID("gemini")
		case "ag":
			addID("antigravity")
		default:
			addID(p)
		}
	}
	return out
}

// syncLocalKeyToPlatforms 将本地凭证池中的密钥绑定并同步至指定客户端列表（非致命，收集逐端结果）。
func syncLocalKeyToPlatforms(localKeyID, secretKey, label string, targets []string) (synced []string, errs []string) {
	pids := normalizeSyncPlatformTargets(targets)
	if len(pids) == 0 {
		return nil, nil
	}
	ep := activeEndpoint()
	reg := activeRegister()
	for _, pid := range pids {
		meta, ok := findPlatformMeta(pid)
		if !ok {
			continue
		}
		setMu.Lock()
		if cfg.PlatformKeys == nil {
			cfg.PlatformKeys = map[string]string{}
		}
		cfg.PlatformKeys[pid] = localKeyID
		setMu.Unlock()
		setPlatformMode(pid, "gateway")

		if pid == "antigravity" {
			dir := resolveDir()
			if dir == "" {
				errs = append(errs, "Antigravity 未检测到安装目录，已仅保存绑定")
				continue
			}
			if _, err := applyShim(dir); err != nil {
				errs = append(errs, "Antigravity 垫片写入失败: "+sanitizeAccountError(err.Error()))
				continue
			}
			if _, err := writeGatewayConfig(dir, ep, secretKey); err != nil {
				errs = append(errs, "Antigravity 通道写入失败: "+sanitizeAccountError(err.Error()))
				continue
			}
			_ = protectAutoUpdate(dir)
			synced = append(synced, pid)
			continue
		}

		if pid == "magpie" {
			mode := "uri"
			if findMagpieCLI() != "" {
				mode = "cli"
			}
			if err := applyMagpiePlatform(ep, reg, secretKey, mode, true); err != nil {
				errs = append(errs, "Magpie 同步失败: "+sanitizeAccountError(err.Error()))
				continue
			}
			synced = append(synced, pid)
			continue
		}

		var models []string
		if pid == "opencode" || pid == "pi" {
			models = fetchGatewayModels(ep, secretKey)
		}
		if err := applyNonAGPlatform(pid, ep, secretKey, label, platformProto(pid), models); err != nil {
			errs = append(errs, fmt.Sprintf("%s 同步失败: %s", meta.Name, sanitizeAccountError(err.Error())))
			continue
		}
		synced = append(synced, pid)
	}
	saveSettings()
	return synced, errs
}

func buildCloudKeyView(k *upstreamAPIKey, localBySecret map[string]keyEntry, localByID map[string]keyEntry, currentID string) accountCloudKeyView {
	groupName, groupPlatform, rate := resolveGroupMetaForKey(k)
	v := accountCloudKeyView{
		ID:             k.ID,
		Name:           strings.TrimSpace(k.Name),
		KeyMask:        maskKey(k.Key),
		Status:         strings.TrimSpace(k.Status),
		GroupID:        k.GroupID,
		GroupName:      groupName,
		GroupPlatform:  groupPlatform,
		RateMultiplier: rate,
		Quota:          k.Quota,
		QuotaUsed:      k.QuotaUsed,
		StickyMode:     strings.TrimSpace(k.StickyMode),
		CreatedAt:      strings.TrimSpace(k.CreatedAt),
	}
	if k.ExpiresAt != nil {
		v.ExpiresAt = strings.TrimSpace(*k.ExpiresAt)
	}
	if k.LastUsedAt != nil {
		v.LastUsedAt = strings.TrimSpace(*k.LastUsedAt)
	}
	secret := strings.TrimSpace(k.Key)
	if secret != "" {
		if lk, ok := localBySecret[secret]; ok {
			v.InLocalVault = true
			v.LocalKeyID = lk.ID
			v.LocalLabel = lk.Label
			v.IsLocalCurrent = lk.ID == currentID
			rememberCloudLocalBinding(k.ID, lk.ID)
			return v
		}
	}
	if boundID := lookupCloudLocalBinding(k.ID); boundID != "" {
		if lk, ok := localByID[boundID]; ok {
			v.InLocalVault = true
			v.LocalKeyID = lk.ID
			v.LocalLabel = lk.Label
			v.IsLocalCurrent = lk.ID == currentID
			if v.KeyMask == "" {
				v.KeyMask = maskKey(lk.Key)
			}
		}
	}
	return v
}

func snapshotLocalVaultIndex() (bySecret map[string]keyEntry, byID map[string]keyEntry, currentID string) {
	setMu.Lock()
	defer setMu.Unlock()
	bySecret = make(map[string]keyEntry, len(cfg.Keys))
	byID = make(map[string]keyEntry, len(cfg.Keys))
	for _, k := range cfg.Keys {
		byID[k.ID] = k
		if s := strings.TrimSpace(k.Key); s != "" {
			bySecret[s] = k
		}
	}
	currentID = cfg.CurrentID
	return bySecret, byID, currentID
}

// ---------- 7. JSON 读写辅助 ----------

func writeAccountJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if status != http.StatusOK && status != 0 {
		w.WriteHeader(status)
	}
	_ = json.NewEncoder(w).Encode(v)
}

// flexInt64 兼容数字与字符串（如 42 / "42" / "0" / "" / null）的弹性 int64 解码器，
// 并通过 Set 区分字段省略与显式传入 0/""/null（支持 groupId 解绑）。
type flexInt64 struct {
	Set   bool
	Value int64
}

func (f *flexInt64) UnmarshalJSON(data []byte) error {
	f.Set = true
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		f.Value = 0
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			f.Value = 0
			return nil
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid integer string: %w", err)
		}
		f.Value = v
		return nil
	}
	v, err := strconv.ParseInt(string(trimmed), 10, 64)
	if err != nil {
		return fmt.Errorf("invalid integer: %w", err)
	}
	f.Value = v
	return nil
}

func decodeAccountJSONBody(r *http.Request, dst any) error {
	if r == nil || r.Body == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, accountMaxReqBytes))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func accountErrorStatus(err error) int {
	if errors.Is(err, errAccountNotLoggedIn) || errors.Is(err, errAccountSessionExpired) {
		return http.StatusUnauthorized
	}
	return http.StatusBadGateway
}

// ---------- 8. 导出的 10 个 HTTP API 处理函数 ----------

// apiAccountState GET /api/account/state
// 返回当前 OHLAO 账号脱敏状态，并在线刷新 /api/v1/auth/me（401 时静默续签）。
func apiAccountState(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodGet {
		writeAccountJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	sess := loadAccountSession()
	if sess == nil {
		writeAccountJSON(w, http.StatusOK, sessionToStateView(nil, true, ""))
		return
	}

	res, activeSess, err := doAuthedAccountRequest(r.Context(), http.MethodGet, "/api/v1/auth/me", nil)
	if err != nil {
		if errors.Is(err, errAccountNotLoggedIn) || errors.Is(err, errAccountSessionExpired) {
			writeAccountJSON(w, http.StatusOK, sessionToStateView(nil, true, err.Error()))
			return
		}
		// 瞬时网络异常时保留本地登录态与上次缓存资料
		writeAccountJSON(w, http.StatusOK, sessionToStateView(sess, false, err.Error()))
		return
	}
	if !res.isSuccess() {
		writeAccountJSON(w, http.StatusOK, sessionToStateView(activeSess, false, res.errMessage("获取账号信息失败")))
		return
	}
	u, uerr := decodeUpstreamUser(res.Data)
	if uerr != nil {
		writeAccountJSON(w, http.StatusOK, sessionToStateView(activeSess, false, "解析账号信息失败"))
		return
	}
	if applyUserToSession(activeSess, u) {
		_ = saveAccountSession(activeSess)
	}
	writeAccountJSON(w, http.StatusOK, sessionToStateView(activeSess, true, ""))
}

// apiAccountLogin POST /api/account/login
// 支持账号密码直登（兼容 2FA 与人机验证友好降级）以及令牌直连（JWT / Personal API Key）。
func apiAccountLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodPost {
		writeAccountJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var body struct {
		SiteURL  string `json:"siteUrl"`
		Email    string `json:"email"`
		Password string `json:"password"`
		Token    string `json:"token"`
	}
	if err := decodeAccountJSONBody(r, &body); err != nil {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	siteURL, err := resolveAccountSiteURL(body.SiteURL)
	if err != nil {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": sanitizeAccountError(err.Error())})
		return
	}

	// 模式 A：令牌直连（浏览器 JWT 或 Personal API Key）
	if strings.TrimSpace(body.Token) != "" {
		tok, mode, terr := normalizeIncomingToken(body.Token)
		if terr != nil {
			writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": terr.Error()})
			return
		}
		u, status, errMsg, merr := fetchUpstreamMeWithToken(r.Context(), siteURL, tok, mode)
		if merr != nil {
			code := http.StatusUnauthorized
			if status == 0 || status >= 500 {
				code = http.StatusBadGateway
			}
			writeAccountJSON(w, code, map[string]any{
				"ok":    false,
				"error": sanitizeAccountError(firstNonEmpty(errMsg, merr.Error())),
			})
			return
		}
		sess := &accountSession{
			SiteURL:     siteURL,
			AccessToken: tok,
			TokenMode:   mode,
		}
		applyUserToSession(sess, u)
		if err := saveAccountSession(sess); err != nil {
			writeAccountJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": sanitizeAccountError(err.Error())})
			return
		}
		emit("OHLAO 账号已通过令牌登录："+maskEmailAddress(sess.Email), "ok")
		writeAccountJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"state": sessionToStateView(sess, true, ""),
		})
		return
	}

	// 模式 B：邮箱 + 密码直登
	email := strings.TrimSpace(body.Email)
	password := body.Password
	if email == "" || strings.TrimSpace(password) == "" {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请输入邮箱和密码，或直接粘贴访问令牌"})
		return
	}

	res, err := doAccountRequest(r.Context(), siteURL, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    email,
		"password": password,
	}, "", "")
	if err != nil {
		writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": sanitizeAccountError(err.Error())})
		return
	}

	// 严禁绕过人机验证：检测到 Turnstile / Captcha / 验证码报错时友好降级引导网页登录或令牌直连
	if !res.isSuccess() {
		if isCaptchaError(res.EnvMsg, res.EnvReason, string(res.RawBody)) {
			writeAccountJSON(w, http.StatusOK, map[string]any{
				"ok":          false,
				"needCaptcha": true,
				"siteUrl":     siteURL,
				"loginUrl":    siteURL + "/login",
				"error":       accountCaptchaGuideError,
			})
			return
		}
		httpStatus := http.StatusUnauthorized
		if res.StatusCode >= 500 {
			httpStatus = http.StatusBadGateway
		} else if res.StatusCode == http.StatusBadRequest {
			httpStatus = http.StatusBadRequest
		}
		writeAccountJSON(w, httpStatus, map[string]any{
			"ok":    false,
			"error": res.errMessage("登录失败，请检查邮箱和密码"),
		})
		return
	}

	var loginData upstreamLoginPayload
	if err := json.Unmarshal(res.Data, &loginData); err != nil {
		writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "解析登录响应失败"})
		return
	}

	if loginData.Requires2FA {
		masked := firstNonEmpty(loginData.UserEmailMasked, loginData.EmailMasked, maskEmailAddress(email))
		writeAccountJSON(w, http.StatusOK, map[string]any{
			"ok":          false,
			"requires2FA": true,
			"tempToken":   strings.TrimSpace(loginData.TempToken),
			"emailMasked": masked,
			"siteUrl":     siteURL,
		})
		return
	}

	if strings.TrimSpace(loginData.AccessToken) == "" {
		writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "上游登录响应缺少有效令牌"})
		return
	}

	sess := &accountSession{
		SiteURL:      siteURL,
		AccessToken:  strings.TrimSpace(loginData.AccessToken),
		RefreshToken: strings.TrimSpace(loginData.RefreshToken),
		TokenMode:    "password",
		Email:        email,
	}
	if loginData.ExpiresIn > 0 {
		sess.ExpiresAt = time.Now().Add(time.Duration(loginData.ExpiresIn) * time.Second).Unix()
	}
	if loginData.User != nil {
		applyUserToSession(sess, loginData.User)
	} else if u, _, _, merr := fetchUpstreamMeWithToken(r.Context(), siteURL, sess.AccessToken, sess.TokenMode); merr == nil && u != nil {
		applyUserToSession(sess, u)
	}

	if err := saveAccountSession(sess); err != nil {
		writeAccountJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": sanitizeAccountError(err.Error())})
		return
	}
	emit("OHLAO 账号已登录："+maskEmailAddress(sess.Email), "ok")
	writeAccountJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"state": sessionToStateView(sess, true, ""),
	})
}

// apiAccountLogin2FA POST /api/account/login-2fa
func apiAccountLogin2FA(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodPost {
		writeAccountJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var body struct {
		SiteURL   string `json:"siteUrl"`
		TempToken string `json:"tempToken"`
		TotpCode  string `json:"totpCode"`
	}
	if err := decodeAccountJSONBody(r, &body); err != nil {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	siteURL, err := resolveAccountSiteURL(body.SiteURL)
	if err != nil {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": sanitizeAccountError(err.Error())})
		return
	}
	tempToken := strings.TrimSpace(body.TempToken)
	totpCode := strings.TrimSpace(body.TotpCode)
	if tempToken == "" || totpCode == "" {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "缺少 2FA 临时会话令牌或动态验证码"})
		return
	}

	res, err := doAccountRequest(r.Context(), siteURL, http.MethodPost, "/api/v1/auth/login/2fa", map[string]string{
		"temp_token": tempToken,
		"totp_code":  totpCode,
	}, "", "")
	if err != nil {
		writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": sanitizeAccountError(err.Error())})
		return
	}
	if !res.isSuccess() {
		httpStatus := http.StatusUnauthorized
		if res.StatusCode == http.StatusBadRequest {
			httpStatus = http.StatusBadRequest
		} else if res.StatusCode >= 500 {
			httpStatus = http.StatusBadGateway
		}
		writeAccountJSON(w, httpStatus, map[string]any{
			"ok":    false,
			"error": res.errMessage("两步验证失败，请核对 6 位动态码"),
		})
		return
	}

	var loginData upstreamLoginPayload
	if err := json.Unmarshal(res.Data, &loginData); err != nil || strings.TrimSpace(loginData.AccessToken) == "" {
		writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "解析 2FA 登录响应失败"})
		return
	}

	sess := &accountSession{
		SiteURL:      siteURL,
		AccessToken:  strings.TrimSpace(loginData.AccessToken),
		RefreshToken: strings.TrimSpace(loginData.RefreshToken),
		TokenMode:    "password",
	}
	if loginData.ExpiresIn > 0 {
		sess.ExpiresAt = time.Now().Add(time.Duration(loginData.ExpiresIn) * time.Second).Unix()
	}
	if loginData.User != nil {
		applyUserToSession(sess, loginData.User)
	} else if u, _, _, merr := fetchUpstreamMeWithToken(r.Context(), siteURL, sess.AccessToken, sess.TokenMode); merr == nil && u != nil {
		applyUserToSession(sess, u)
	}

	if err := saveAccountSession(sess); err != nil {
		writeAccountJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": sanitizeAccountError(err.Error())})
		return
	}
	emit("OHLAO 账号已通过 2FA 登录："+maskEmailAddress(sess.Email), "ok")
	writeAccountJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"state": sessionToStateView(sess, true, ""),
	})
}

// apiAccountLogout POST /api/account/logout
func apiAccountLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodPost {
		writeAccountJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	clearAccountSession()
	emit("已退出 OHLAO 账号并清除本地加密会话", "dim")
	writeAccountJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"loggedIn": false,
		"state":    sessionToStateView(nil, true, ""),
	})
}

// apiAccountGroups GET /api/account/groups
func apiAccountGroups(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodGet {
		writeAccountJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	groups, rates, err := fetchUpstreamGroupsAndRates(r.Context())
	if err != nil {
		writeAccountJSON(w, accountErrorStatus(err), map[string]any{
			"ok":    false,
			"error": sanitizeAccountError(err.Error()),
		})
		return
	}
	writeAccountJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"groups": groups,
		"rates":  rates,
	})
}

// apiAccountKeys GET /api/account/keys
func apiAccountKeys(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodGet {
		writeAccountJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var allRaw []upstreamAPIKey
	total := int64(0)

	for page := 1; page <= accountMaxKeyListPages; page++ {
		path := fmt.Sprintf("/api/v1/keys?page=%d&page_size=100", page)
		res, _, err := doAuthedAccountRequest(r.Context(), http.MethodGet, path, nil)
		if err != nil {
			writeAccountJSON(w, accountErrorStatus(err), map[string]any{
				"ok":    false,
				"error": sanitizeAccountError(err.Error()),
			})
			return
		}
		if !res.isSuccess() {
			writeAccountJSON(w, http.StatusBadGateway, map[string]any{
				"ok":    false,
				"error": res.errMessage("获取云端 KEY 列表失败"),
			})
			return
		}

		// 兼容分页结构 {"items":[...],"total":N,"pages":P} 与纯数组 [...]
		trimmed := bytes.TrimSpace(res.Data)
		if len(trimmed) > 0 && trimmed[0] == '[' {
			var arr []upstreamAPIKey
			if err := json.Unmarshal(trimmed, &arr); err != nil {
				writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "解析云端 KEY 列表失败"})
				return
			}
			allRaw = append(allRaw, arr...)
			total = int64(len(allRaw))
			break
		}

		var pg upstreamPaginatedKeys
		if err := json.Unmarshal(trimmed, &pg); err != nil {
			writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "解析云端 KEY 分页失败"})
			return
		}
		allRaw = append(allRaw, pg.Items...)
		if pg.Total > 0 {
			total = pg.Total
		} else {
			total = int64(len(allRaw))
		}
		if pg.Pages <= page || len(pg.Items) == 0 {
			break
		}
	}

	bySecret, byID, currentID := snapshotLocalVaultIndex()
	views := make([]accountCloudKeyView, 0, len(allRaw))
	for i := range allRaw {
		views = append(views, buildCloudKeyView(&allRaw[i], bySecret, byID, currentID))
	}
	writeAccountJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"keys":  views,
		"total": total,
	})
}

// apiAccountKeyCreate POST /api/account/keys/create
func apiAccountKeyCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodPost {
		writeAccountJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var body struct {
		Name          string    `json:"name"`
		GroupID       flexInt64 `json:"groupId"`
		Quota         *float64  `json:"quota,omitempty"`
		ExpiresInDays *int      `json:"expiresInDays,omitempty"`
		StickyMode    string    `json:"stickyMode,omitempty"`
		SaveLocal     bool      `json:"saveLocal"`
		SetDefault    bool      `json:"setDefault"`
		SyncPlatforms []string  `json:"syncPlatforms,omitempty"`
	}
	if err := decodeAccountJSONBody(r, &body); err != nil {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "KEY 名称不能为空"})
		return
	}
	if len(name) > 128 {
		name = name[:128]
	}

	reqPayload := map[string]any{"name": name}
	if body.GroupID.Set {
		if body.GroupID.Value < 0 {
			writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "分组 ID 无效"})
			return
		}
		if body.GroupID.Value > 0 {
			reqPayload["group_id"] = body.GroupID.Value
		}
	}
	if body.Quota != nil {
		if math.IsNaN(*body.Quota) || math.IsInf(*body.Quota, 0) || *body.Quota < 0 {
			writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "配额限额必须为非负数值"})
			return
		}
		reqPayload["quota"] = *body.Quota
	}
	if body.ExpiresInDays != nil {
		if *body.ExpiresInDays <= 0 {
			writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "有效天数必须大于 0"})
			return
		}
		reqPayload["expires_in_days"] = *body.ExpiresInDays
	}
	if sm := strings.ToLower(strings.TrimSpace(body.StickyMode)); sm != "" {
		switch sm {
		case "session", "turn", "off":
			reqPayload["sticky_mode"] = sm
		default:
			writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "stickyMode 仅支持 session / turn / off"})
			return
		}
	}

	res, _, err := doAuthedAccountRequest(r.Context(), http.MethodPost, "/api/v1/keys", reqPayload)
	if err != nil {
		writeAccountJSON(w, accountErrorStatus(err), map[string]any{
			"ok":    false,
			"error": sanitizeAccountError(err.Error()),
		})
		return
	}
	if !res.isSuccess() {
		httpStatus := http.StatusBadGateway
		if res.StatusCode == http.StatusBadRequest {
			httpStatus = http.StatusBadRequest
		} else if res.StatusCode == http.StatusForbidden {
			httpStatus = http.StatusForbidden
		}
		writeAccountJSON(w, httpStatus, map[string]any{
			"ok":    false,
			"error": res.errMessage("创建云端 KEY 失败"),
		})
		return
	}

	var created upstreamAPIKey
	if err := json.Unmarshal(res.Data, &created); err != nil {
		writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "解析新建 KEY 响应失败"})
		return
	}

	groupName, groupPlatform, _ := resolveGroupMetaForKey(&created)
	label := buildLocalKeyLabel(created.Name, groupName)
	var localKeyID, localLabel string
	var syncedPlatforms, syncErrors []string
	savedLocal := false

	secret := strings.TrimSpace(created.Key)
	if body.SaveLocal && secret != "" {
		localKeyID, localLabel, _ = upsertLocalVaultKey(created.ID, secret, label, body.SetDefault, groupPlatform, groupName)
		savedLocal = true
		if len(body.SyncPlatforms) > 0 {
			syncedPlatforms, syncErrors = syncLocalKeyToPlatforms(localKeyID, secret, localLabel, body.SyncPlatforms)
		}
	}

	bySecret, byID, currentID := snapshotLocalVaultIndex()
	view := buildCloudKeyView(&created, bySecret, byID, currentID)
	emit(fmt.Sprintf("已新建云端 KEY「%s」(%s)", created.Name, view.KeyMask), "ok")

	writeAccountJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"key":             view,
		"keyMask":         view.KeyMask,
		"localKeyId":      localKeyID,
		"localLabel":      localLabel,
		"savedLocal":      savedLocal,
		"syncedPlatforms": syncedPlatforms,
		"syncErrors":      syncErrors,
	})
}

// apiAccountKeyUpdate POST /api/account/keys/update
func apiAccountKeyUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodPost {
		writeAccountJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var body struct {
		ID         flexInt64 `json:"id"`
		Name       *string   `json:"name,omitempty"`
		GroupID    flexInt64 `json:"groupId"`
		Status     *string   `json:"status,omitempty"`
		Quota      *float64  `json:"quota,omitempty"`
		StickyMode *string   `json:"stickyMode,omitempty"`
	}
	if err := decodeAccountJSONBody(r, &body); err != nil {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	keyID := body.ID.Value
	if keyID <= 0 {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "无效的 KEY ID"})
		return
	}

	reqPayload := map[string]any{}
	if body.Name != nil {
		n := strings.TrimSpace(*body.Name)
		if len(n) > 128 {
			n = n[:128]
		}
		if n != "" {
			reqPayload["name"] = n
		}
	}
	if body.GroupID.Set {
		if body.GroupID.Value < 0 {
			writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "无效的分组 ID"})
			return
		}
		// 0 合法透传 group_id: 0，用于解绑所属分组
		reqPayload["group_id"] = body.GroupID.Value
	}
	if body.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*body.Status))
		if st != "" {
			if st != "active" && st != "inactive" {
				writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "status 仅支持 active / inactive"})
				return
			}
			reqPayload["status"] = st
		}
	}
	if body.Quota != nil {
		if math.IsNaN(*body.Quota) || math.IsInf(*body.Quota, 0) || *body.Quota < 0 {
			writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "配额限额必须为非负数值"})
			return
		}
		reqPayload["quota"] = *body.Quota
	}
	if body.StickyMode != nil {
		sm := strings.ToLower(strings.TrimSpace(*body.StickyMode))
		if sm != "" {
			switch sm {
			case "session", "turn", "off":
				reqPayload["sticky_mode"] = sm
			default:
				writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "stickyMode 仅支持 session / turn / off"})
				return
			}
		}
	}
	if len(reqPayload) == 0 {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "未提供任何待更新字段"})
		return
	}

	path := fmt.Sprintf("/api/v1/keys/%d", keyID)
	res, _, err := doAuthedAccountRequest(r.Context(), http.MethodPut, path, reqPayload)
	if err != nil {
		writeAccountJSON(w, accountErrorStatus(err), map[string]any{
			"ok":    false,
			"error": sanitizeAccountError(err.Error()),
		})
		return
	}
	if !res.isSuccess() {
		httpStatus := http.StatusBadGateway
		if res.StatusCode == http.StatusBadRequest {
			httpStatus = http.StatusBadRequest
		} else if res.StatusCode == http.StatusNotFound {
			httpStatus = http.StatusNotFound
		} else if res.StatusCode == http.StatusForbidden {
			httpStatus = http.StatusForbidden
		}
		writeAccountJSON(w, httpStatus, map[string]any{
			"ok":    false,
			"error": res.errMessage("更新云端 KEY 失败"),
		})
		return
	}

	var updated upstreamAPIKey
	if err := json.Unmarshal(res.Data, &updated); err != nil {
		writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "解析更新 KEY 响应失败"})
		return
	}
	if updated.ID == 0 {
		updated.ID = keyID
	}

	groupName, _, _ := resolveGroupMetaForKey(&updated)
	newLabel := buildLocalKeyLabel(updated.Name, groupName)
	localUpdated, localKeyID := updateLocalVaultLabel(updated.ID, updated.Key, newLabel)

	bySecret, byID, currentID := snapshotLocalVaultIndex()
	view := buildCloudKeyView(&updated, bySecret, byID, currentID)
	emit(fmt.Sprintf("已更新云端 KEY「%s」分组/状态", firstNonEmpty(view.Name, fmt.Sprintf("#%d", updated.ID))), "ok")

	writeAccountJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"key":          view,
		"localUpdated": localUpdated,
		"localKeyId":   localKeyID,
		"localLabel":   newLabel,
	})
}

// apiAccountKeyDelete POST /api/account/keys/delete
func apiAccountKeyDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodPost {
		writeAccountJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var body struct {
		ID          flexInt64 `json:"id"`
		RemoveLocal bool      `json:"removeLocal"`
		LocalKeyID  string    `json:"localKeyId,omitempty"`
	}
	if err := decodeAccountJSONBody(r, &body); err != nil {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	keyID := body.ID.Value
	if keyID <= 0 {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "无效的 KEY ID"})
		return
	}

	// 若需同步移除本地凭证池且尚未绑定 localKeyId，删除前先尝试获取密钥文本以便精确匹配
	var secretToRemove string
	if body.RemoveLocal && strings.TrimSpace(body.LocalKeyID) == "" && lookupCloudLocalBinding(keyID) == "" {
		if getRes, _, gerr := doAuthedAccountRequest(r.Context(), http.MethodGet, fmt.Sprintf("/api/v1/keys/%d", keyID), nil); gerr == nil && getRes != nil && getRes.isSuccess() {
			var existing upstreamAPIKey
			if json.Unmarshal(getRes.Data, &existing) == nil {
				secretToRemove = strings.TrimSpace(existing.Key)
			}
		}
	}

	path := fmt.Sprintf("/api/v1/keys/%d", keyID)
	res, _, err := doAuthedAccountRequest(r.Context(), http.MethodDelete, path, nil)
	if err != nil {
		writeAccountJSON(w, accountErrorStatus(err), map[string]any{
			"ok":    false,
			"error": sanitizeAccountError(err.Error()),
		})
		return
	}
	if !res.isSuccess() {
		httpStatus := http.StatusBadGateway
		if res.StatusCode == http.StatusNotFound {
			httpStatus = http.StatusNotFound
		} else if res.StatusCode == http.StatusForbidden {
			httpStatus = http.StatusForbidden
		}
		writeAccountJSON(w, httpStatus, map[string]any{
			"ok":    false,
			"error": res.errMessage("删除云端 KEY 失败"),
		})
		return
	}

	removedLocal := false
	removedLocalID := ""
	if body.RemoveLocal {
		removedLocal, removedLocalID = removeLocalVaultKey(keyID, secretToRemove, body.LocalKeyID)
	} else {
		forgetCloudLocalBinding(keyID)
	}

	emit(fmt.Sprintf("已删除云端 KEY #%d", keyID), "ok")
	writeAccountJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"deletedId":    keyID,
		"removedLocal": removedLocal,
		"localKeyId":   removedLocalID,
	})
}

// apiAccountKeyImportLocal POST /api/account/keys/import-local
// 服务端内部拉取完整 KEY 后直接加密存入本地 cfg.Keys，响应绝不回传明文 sk-...。
func apiAccountKeyImportLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != "" && r.Method != http.MethodPost {
		writeAccountJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var body struct {
		ID            flexInt64 `json:"id"`
		SetDefault    bool      `json:"setDefault"`
		SyncPlatforms []string  `json:"syncPlatforms,omitempty"`
	}
	if err := decodeAccountJSONBody(r, &body); err != nil {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	keyID := body.ID.Value
	if keyID <= 0 {
		writeAccountJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "无效的 KEY ID"})
		return
	}

	path := fmt.Sprintf("/api/v1/keys/%d", keyID)
	res, _, err := doAuthedAccountRequest(r.Context(), http.MethodGet, path, nil)
	if err != nil {
		writeAccountJSON(w, accountErrorStatus(err), map[string]any{
			"ok":    false,
			"error": sanitizeAccountError(err.Error()),
		})
		return
	}
	if !res.isSuccess() {
		httpStatus := http.StatusBadGateway
		if res.StatusCode == http.StatusNotFound {
			httpStatus = http.StatusNotFound
		} else if res.StatusCode == http.StatusForbidden {
			httpStatus = http.StatusForbidden
		}
		writeAccountJSON(w, httpStatus, map[string]any{
			"ok":    false,
			"error": res.errMessage("获取云端 KEY 详情失败"),
		})
		return
	}

	var keyObj upstreamAPIKey
	if err := json.Unmarshal(res.Data, &keyObj); err != nil {
		writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "解析云端 KEY 详情失败"})
		return
	}
	secret := strings.TrimSpace(keyObj.Key)
	if secret == "" {
		writeAccountJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "云端未返回可用密钥内容"})
		return
	}
	if keyObj.ID == 0 {
		keyObj.ID = keyID
	}

	groupName, groupPlatform, _ := resolveGroupMetaForKey(&keyObj)
	label := buildLocalKeyLabel(keyObj.Name, groupName)
	localKeyID, finalLabel, alreadyExisted := upsertLocalVaultKey(keyObj.ID, secret, label, body.SetDefault, groupPlatform, groupName)

	var syncedPlatforms, syncErrors []string
	if len(body.SyncPlatforms) > 0 {
		syncedPlatforms, syncErrors = syncLocalKeyToPlatforms(localKeyID, secret, finalLabel, body.SyncPlatforms)
	}

	masked := maskKey(secret)
	emit(fmt.Sprintf("已将云端 KEY「%s」(%s) 加密导入本机凭证池", finalLabel, masked), "ok")

	writeAccountJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"localKeyId":      localKeyID,
		"label":           finalLabel,
		"keyMask":         masked,
		"alreadyExisted":  alreadyExisted,
		"syncedPlatforms": syncedPlatforms,
		"syncErrors":      syncErrors,
	})
}
