package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/core/textutil"
)

const (
	DefaultAGGoogleAuthorizeURL = "https://accounts.google.com/o/oauth2/v2/auth"
	DefaultAGGoogleTokenURL     = "https://oauth2.googleapis.com/token"
	DefaultAGGoogleUserInfoURL  = "https://www.googleapis.com/oauth2/v2/userinfo"
	DefaultAGClientID           = "1071006060591-tmhssin2h21lcre235vtolojh4g403ep.apps.googleusercontent.com"
	DefaultAGRedirectURI        = "http://localhost:8085/callback"
	DefaultAGScopes             = "https://www.googleapis.com/auth/cloud-platform " +
		"https://www.googleapis.com/auth/userinfo.email " +
		"https://www.googleapis.com/auth/userinfo.profile " +
		"https://www.googleapis.com/auth/cclog " +
		"https://www.googleapis.com/auth/experimentsandconfigs"

	DefaultCodexAuthorizeURL = "https://auth.openai.com/oauth/authorize"
	DefaultCodexTokenURL     = "https://auth.openai.com/oauth/token"
	DefaultCodexClientID     = "app_EMoamEEZ73f0CkXaXp7hrann"
	DefaultCodexRedirectURI  = "http://localhost:1455/auth/callback"
	DefaultCodexScopes       = "openid profile email offline_access"
	DefaultCodexRefreshScope = "openid profile email"

	DefaultClaudeAuthorizeURL = "https://claude.ai/oauth/authorize"
	DefaultClaudeTokenURL     = "https://platform.claude.com/v1/oauth/token"
	DefaultClaudeProfileURL   = "https://api.anthropic.com/api/oauth/profile"
	DefaultClaudeClientID     = "9d1c250a-e61b-44d9-88ed-5944d1962f5e"
	DefaultClaudeRedirectURI  = "http://localhost:54545/callback"
	DefaultClaudeScopes       = "org:create_api_key user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload"

	DefaultGeminiClientID    = "681255809395-oo8ft2oprdrnp9e3aqf6av3hmdib135j.apps.googleusercontent.com"
	DefaultGeminiRedirectURI = "https://codeassist.google.com/authcode"
	DefaultGeminiScopes      = "https://www.googleapis.com/auth/cloud-platform https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile"

	officialOAuthSessionTTL = 15 * time.Minute
)

var (
	errOAuthClientNotConfigured       = errors.New("未配置 Antigravity OAuth 客户端密钥")
	errGeminiOAuthClientNotConfigured = errors.New("未配置 Gemini CLI OAuth 客户端密钥")
	errOAuthInvalidGrant              = errors.New("官方授权令牌已失效，请重新授权")
)

type officialOAuthSession struct {
	ID                string
	Platform          string
	State             string
	CodeVerifier      string
	RedirectURI       string
	AuthURL           string
	CallbackListening bool
	TargetAccountID   string
	ExpectedEmail     string
	ExpectedUID       string
	Status            string // "pending" | "completed" | "error"
	Error             string
	AccountID         string
	Email             string
	Plan              string
	CreatedAt         time.Time
}

type oauthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
	Account      *struct {
		UUID         string `json:"uuid"`
		EmailAddress string `json:"email_address"`
	} `json:"account,omitempty"`
}

func (s *Service) resolveGeminiOAuthConfig() OAuthClientConfig {
	var cfg OAuthClientConfig
	if s.deps.GeminiOAuth != nil {
		cfg = s.deps.GeminiOAuth()
	}
	if v := firstEnvNonEmpty("TOMODESK_GEMINI_OAUTH_CLIENT_ID", "GEMINI_CLI_OAUTH_CLIENT_ID"); v != "" {
		cfg.ClientID = v
	}
	if v := firstEnvNonEmpty("TOMODESK_GEMINI_OAUTH_CLIENT_SECRET", "GEMINI_CLI_OAUTH_CLIENT_SECRET"); v != "" {
		cfg.ClientSecret = v
	}
	if v := firstEnvNonEmpty("TOMODESK_GEMINI_OAUTH_REDIRECT_URI", "GEMINI_CLI_OAUTH_REDIRECT_URI"); v != "" {
		cfg.RedirectURI = v
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		cfg.ClientID = DefaultGeminiClientID
	}
	if strings.TrimSpace(cfg.RedirectURI) == "" {
		cfg.RedirectURI = DefaultGeminiRedirectURI
	}
	cfg.ClientID = strings.TrimSpace(cfg.ClientID)
	cfg.ClientSecret = strings.TrimSpace(cfg.ClientSecret)
	cfg.RedirectURI = strings.TrimSpace(cfg.RedirectURI)
	return cfg
}

func (s *Service) resolveAntigravityOAuthConfig() OAuthClientConfig {
	var cfg OAuthClientConfig
	if s.deps.AntigravityOAuth != nil {
		cfg = s.deps.AntigravityOAuth()
	}
	if v := firstEnvNonEmpty("TOMODESK_ANTIGRAVITY_OAUTH_CLIENT_ID", "ANTIGRAVITY_OAUTH_CLIENT_ID"); v != "" {
		cfg.ClientID = v
	}
	if v := firstEnvNonEmpty("TOMODESK_ANTIGRAVITY_OAUTH_CLIENT_SECRET", "ANTIGRAVITY_OAUTH_CLIENT_SECRET"); v != "" {
		cfg.ClientSecret = v
	}
	if v := firstEnvNonEmpty("TOMODESK_ANTIGRAVITY_OAUTH_REDIRECT_URI", "ANTIGRAVITY_OAUTH_REDIRECT_URI"); v != "" {
		cfg.RedirectURI = v
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		cfg.ClientID = DefaultAGClientID
	}
	if strings.TrimSpace(cfg.RedirectURI) == "" {
		cfg.RedirectURI = DefaultAGRedirectURI
	}
	cfg.ClientID = strings.TrimSpace(cfg.ClientID)
	cfg.ClientSecret = strings.TrimSpace(cfg.ClientSecret)
	cfg.RedirectURI = strings.TrimSpace(cfg.RedirectURI)
	return cfg
}

func firstEnvNonEmpty(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func randomBase64URL(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func pkceChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// extractAGOAuthTokens extracts access_token, refresh_token, expiry, and email from either
// Antigravity's nested {"token": {...}} format or flat {"access_token", "refresh_token"} JSON.
func extractAGOAuthTokens(raw []byte) (accessTok, refreshTok string, expiry time.Time, email string) {
	var doc map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &doc) != nil || doc == nil {
		return "", "", time.Time{}, ""
	}
	email = extractAGOAuthEmail(raw)
	readStr := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	readExpiry := func(m map[string]any) time.Time {
		for _, k := range []string{"expiry", "expires_at", "expiry_date", "expiresAt"} {
			if rawVal, ok := m[k]; ok {
				if ts := parseFlexibleResetUnix(rawVal); ts > 0 {
					return time.Unix(ts, 0).UTC()
				}
			}
		}
		return time.Time{}
	}
	if tok, ok := doc["token"].(map[string]any); ok && tok != nil {
		accessTok = readStr(tok, "access_token", "accessToken")
		refreshTok = readStr(tok, "refresh_token", "refreshToken")
		expiry = readExpiry(tok)
	}
	if accessTok == "" {
		accessTok = readStr(doc, "access_token", "accessToken")
	}
	if refreshTok == "" {
		refreshTok = readStr(doc, "refresh_token", "refreshToken")
	}
	if expiry.IsZero() {
		expiry = readExpiry(doc)
	}
	return accessTok, refreshTok, expiry, email
}

func updateAGOAuthTokenJSON(existing []byte, email, accessTok, refreshTok, idTok string, expiresIn int64) []byte {
	doc := map[string]any{}
	if len(existing) > 0 {
		_ = json.Unmarshal(existing, &doc)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	if _, ok := doc["auth_method"]; !ok {
		doc["auth_method"] = "oauth"
	}
	doc["unified"] = true
	if strings.TrimSpace(email) != "" {
		doc["id_token_email"] = strings.TrimSpace(email)
	}
	if strings.TrimSpace(idTok) != "" {
		doc["id_token"] = strings.TrimSpace(idTok)
	}
	tok, _ := doc["token"].(map[string]any)
	if tok == nil {
		tok = map[string]any{}
	}
	if strings.TrimSpace(accessTok) != "" {
		tok["access_token"] = strings.TrimSpace(accessTok)
	}
	if strings.TrimSpace(refreshTok) != "" {
		tok["refresh_token"] = strings.TrimSpace(refreshTok)
	}
	tok["token_type"] = "Bearer"
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	tok["expiry"] = time.Now().UTC().Add(time.Duration(expiresIn) * time.Second).Format(time.RFC3339Nano)
	doc["token"] = tok
	out, _ := json.MarshalIndent(doc, "", "  ")
	return out
}

func (s *Service) refreshAntigravityAccessToken(ctx context.Context, client *http.Client, refreshTok string) (*oauthTokenResponse, error) {
	refreshTok = strings.TrimSpace(refreshTok)
	if refreshTok == "" {
		return nil, errors.New("缺少 refresh_token")
	}
	cfg := s.resolveAntigravityOAuthConfig()
	if cfg.ClientSecret == "" {
		return nil, errOAuthClientNotConfigured
	}
	params := neturl.Values{}
	params.Set("client_id", cfg.ClientID)
	params.Set("client_secret", cfg.ClientSecret)
	params.Set("refresh_token", refreshTok)
	params.Set("grant_type", "refresh_token")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.quotaEndpoints().AGTokenURL, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode != http.StatusOK {
		low := strings.ToLower(string(body))
		if strings.Contains(low, "invalid_grant") || strings.Contains(low, "invalid_token") {
			return nil, errOAuthInvalidGrant
		}
		return nil, fmt.Errorf("OAuth 刷新失败 (HTTP %d): %s", resp.StatusCode, textutil.SanitizeErrorSnippet(string(body)))
	}
	var out oauthTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.AccessToken) == "" {
		return nil, errors.New("OAuth 响应缺少 access_token")
	}
	if strings.TrimSpace(out.RefreshToken) == "" {
		out.RefreshToken = refreshTok
	}
	return &out, nil
}

func (s *Service) exchangeAntigravityAuthCode(ctx context.Context, client *http.Client, code, codeVerifier, redirectURI string) (*oauthTokenResponse, error) {
	cfg := s.resolveAntigravityOAuthConfig()
	if cfg.ClientSecret == "" {
		return nil, errOAuthClientNotConfigured
	}
	if strings.TrimSpace(redirectURI) == "" {
		redirectURI = cfg.RedirectURI
	}
	params := neturl.Values{}
	params.Set("client_id", cfg.ClientID)
	params.Set("client_secret", cfg.ClientSecret)
	params.Set("code", strings.TrimSpace(code))
	params.Set("redirect_uri", redirectURI)
	params.Set("grant_type", "authorization_code")
	if strings.TrimSpace(codeVerifier) != "" {
		params.Set("code_verifier", strings.TrimSpace(codeVerifier))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.quotaEndpoints().AGTokenURL, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("授权码换取令牌失败 (HTTP %d): %s", resp.StatusCode, textutil.SanitizeErrorSnippet(string(body)))
	}
	var out oauthTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.AccessToken) == "" {
		return nil, errors.New("OAuth 响应缺少 access_token")
	}
	return &out, nil
}

func (s *Service) fetchGoogleUserEmail(ctx context.Context, client *http.Client, accessTok string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.quotaEndpoints().AGUserInfoURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessTok))
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var info struct {
		Email string `json:"email"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&info) == nil {
		return strings.TrimSpace(info.Email)
	}
	return ""
}

func (s *Service) refreshCodexAccessToken(ctx context.Context, client *http.Client, refreshTok string) (*oauthTokenResponse, error) {
	refreshTok = strings.TrimSpace(refreshTok)
	if refreshTok == "" {
		return nil, errors.New("缺少 refresh_token")
	}
	params := neturl.Values{}
	params.Set("grant_type", "refresh_token")
	params.Set("refresh_token", refreshTok)
	params.Set("client_id", DefaultCodexClientID)
	params.Set("scope", DefaultCodexRefreshScope)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.quotaEndpoints().CodexTokenURL, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Codex 刷新失败 (HTTP %d)", resp.StatusCode)
	}
	var out oauthTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.AccessToken) == "" {
		return nil, errors.New("Codex 刷新响应缺少 access_token")
	}
	if strings.TrimSpace(out.RefreshToken) == "" {
		out.RefreshToken = refreshTok
	}
	return &out, nil
}

func (s *Service) exchangeCodexAuthCode(ctx context.Context, client *http.Client, code, codeVerifier, redirectURI string) (*oauthTokenResponse, error) {
	if strings.TrimSpace(redirectURI) == "" {
		redirectURI = DefaultCodexRedirectURI
	}
	params := neturl.Values{}
	params.Set("grant_type", "authorization_code")
	params.Set("client_id", DefaultCodexClientID)
	params.Set("code", strings.TrimSpace(code))
	params.Set("redirect_uri", redirectURI)
	params.Set("code_verifier", strings.TrimSpace(codeVerifier))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.quotaEndpoints().CodexTokenURL, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Codex 授权码换取失败 (HTTP %d): %s", resp.StatusCode, textutil.SanitizeErrorSnippet(string(body)))
	}
	var out oauthTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.AccessToken) == "" {
		return nil, errors.New("Codex 响应缺少 access_token")
	}
	return &out, nil
}

func (s *Service) exchangeClaudeAuthCode(ctx context.Context, client *http.Client, code, codeVerifier, state string) (*oauthTokenResponse, error) {
	reqBody := map[string]any{
		"code":          strings.TrimSpace(code),
		"grant_type":    "authorization_code",
		"client_id":     DefaultClaudeClientID,
		"redirect_uri":  DefaultClaudeRedirectURI,
		"code_verifier": strings.TrimSpace(codeVerifier),
	}
	if strings.TrimSpace(state) != "" {
		reqBody["state"] = strings.TrimSpace(state)
	}
	rawReq, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.quotaEndpoints().ClaudeTokenURL, strings.NewReader(string(rawReq)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", "axios/1.13.6")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Claude 授权码换取失败 (HTTP %d): %s", resp.StatusCode, textutil.SanitizeErrorSnippet(string(body)))
	}
	var out oauthTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.AccessToken) == "" {
		return nil, errors.New("Claude 响应缺少 access_token")
	}
	return &out, nil
}

func (s *Service) refreshClaudeAccessToken(ctx context.Context, client *http.Client, refreshTok string) (*oauthTokenResponse, error) {
	refreshTok = strings.TrimSpace(refreshTok)
	if refreshTok == "" {
		return nil, errors.New("缺少 refresh_token")
	}
	rawReq, _ := json.Marshal(map[string]any{
		"grant_type":    "refresh_token",
		"refresh_token": refreshTok,
		"client_id":     DefaultClaudeClientID,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.quotaEndpoints().ClaudeTokenURL, strings.NewReader(string(rawReq)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", "axios/1.13.6")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode != http.StatusOK {
		low := strings.ToLower(string(body))
		if strings.Contains(low, "invalid_grant") || strings.Contains(low, "invalid_token") {
			return nil, errOAuthInvalidGrant
		}
		return nil, fmt.Errorf("Claude 令牌刷新失败 (HTTP %d)", resp.StatusCode)
	}
	var out oauthTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.AccessToken) == "" {
		return nil, errors.New("Claude 刷新响应缺少 access_token")
	}
	if strings.TrimSpace(out.RefreshToken) == "" {
		out.RefreshToken = refreshTok
	}
	return &out, nil
}

func (s *Service) exchangeGeminiAuthCode(ctx context.Context, client *http.Client, code, codeVerifier, redirectURI string) (*oauthTokenResponse, error) {
	cfg := s.resolveGeminiOAuthConfig()
	if cfg.ClientSecret == "" {
		return nil, errGeminiOAuthClientNotConfigured
	}
	if strings.TrimSpace(redirectURI) == "" {
		redirectURI = cfg.RedirectURI
	}
	params := neturl.Values{}
	params.Set("grant_type", "authorization_code")
	params.Set("client_id", cfg.ClientID)
	params.Set("client_secret", cfg.ClientSecret)
	params.Set("code", strings.TrimSpace(code))
	params.Set("redirect_uri", redirectURI)
	if strings.TrimSpace(codeVerifier) != "" {
		params.Set("code_verifier", strings.TrimSpace(codeVerifier))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.quotaEndpoints().GeminiTokenURL, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Gemini 授权码换取失败 (HTTP %d): %s", resp.StatusCode, textutil.SanitizeErrorSnippet(string(body)))
	}
	var out oauthTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.AccessToken) == "" {
		return nil, errors.New("Gemini 响应缺少 access_token")
	}
	return &out, nil
}

func (s *Service) refreshGeminiAccessToken(ctx context.Context, client *http.Client, refreshTok string) (*oauthTokenResponse, error) {
	refreshTok = strings.TrimSpace(refreshTok)
	if refreshTok == "" {
		return nil, errors.New("缺少 refresh_token")
	}
	cfg := s.resolveGeminiOAuthConfig()
	if cfg.ClientSecret == "" {
		return nil, errGeminiOAuthClientNotConfigured
	}
	params := neturl.Values{}
	params.Set("grant_type", "refresh_token")
	params.Set("refresh_token", refreshTok)
	params.Set("client_id", cfg.ClientID)
	params.Set("client_secret", cfg.ClientSecret)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.quotaEndpoints().GeminiTokenURL, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode != http.StatusOK {
		low := strings.ToLower(string(body))
		if strings.Contains(low, "invalid_grant") || strings.Contains(low, "invalid_token") {
			return nil, errOAuthInvalidGrant
		}
		return nil, fmt.Errorf("Gemini 令牌刷新失败 (HTTP %d)", resp.StatusCode)
	}
	var out oauthTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.AccessToken) == "" {
		return nil, errors.New("Gemini 刷新响应缺少 access_token")
	}
	if strings.TrimSpace(out.RefreshToken) == "" {
		out.RefreshToken = refreshTok
	}
	return &out, nil
}

// extractOAuthCodeAndState parses a raw authorization code, Claude's "code#state" format, or a full callback URL.
func extractOAuthCodeAndState(raw string) (code, state string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	if strings.Contains(trimmed, "://") || strings.Contains(trimmed, "code=") {
		candidate := trimmed
		if !strings.Contains(candidate, "://") && !strings.HasPrefix(candidate, "?") {
			candidate = "http://localhost/callback?" + strings.TrimPrefix(candidate, "?")
		}
		if u, err := neturl.Parse(candidate); err == nil {
			q := u.Query()
			if c := strings.TrimSpace(q.Get("code")); c != "" {
				return c, strings.TrimSpace(q.Get("state"))
			}
		}
	}
	if idx := strings.Index(trimmed, "#"); idx > 0 {
		return strings.TrimSpace(trimmed[:idx]), strings.TrimSpace(trimmed[idx+1:])
	}
	return trimmed, ""
}

func (s *Service) stopOAuthLoopbackLocked(platform string) {
	if s.oauthServers == nil {
		return
	}
	if srv, ok := s.oauthServers[platform]; ok && srv != nil {
		delete(s.oauthServers, platform)
		go func(server *http.Server) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = server.Shutdown(ctx)
		}(srv)
	}
}

func (s *Service) pruneExpiredOAuthSessionsLocked(now time.Time) {
	for id, sess := range s.oauthSessions {
		if now.Sub(sess.CreatedAt) > officialOAuthSessionTTL {
			delete(s.oauthSessions, id)
		}
	}
}

func (s *Service) buildOfficialOAuthSession(platform string) (*officialOAuthSession, error) {
	pid := normalizeOfficialPlatform(platform)
	state, err := randomBase64URL(24)
	if err != nil {
		return nil, err
	}
	verifier, err := randomBase64URL(32)
	if err != nil {
		return nil, err
	}
	sid, err := randomHex(12)
	if err != nil {
		return nil, err
	}
	challenge := pkceChallengeS256(verifier)

	var authURL, redirectURI string
	switch pid {
	case "antigravity":
		cfg := s.resolveAntigravityOAuthConfig()
		if cfg.ClientSecret == "" {
			return nil, errOAuthClientNotConfigured
		}
		redirectURI = cfg.RedirectURI
		params := neturl.Values{}
		params.Set("client_id", cfg.ClientID)
		params.Set("redirect_uri", redirectURI)
		params.Set("response_type", "code")
		params.Set("scope", DefaultAGScopes)
		params.Set("state", state)
		params.Set("code_challenge", challenge)
		params.Set("code_challenge_method", "S256")
		params.Set("access_type", "offline")
		params.Set("prompt", "consent")
		params.Set("include_granted_scopes", "true")
		authURL = DefaultAGGoogleAuthorizeURL + "?" + params.Encode()

	case "codex":
		redirectURI = DefaultCodexRedirectURI
		params := neturl.Values{}
		params.Set("response_type", "code")
		params.Set("client_id", DefaultCodexClientID)
		params.Set("redirect_uri", redirectURI)
		params.Set("scope", DefaultCodexScopes)
		params.Set("code_challenge", challenge)
		params.Set("code_challenge_method", "S256")
		params.Set("id_token_add_organizations", "true")
		params.Set("codex_cli_simplified_flow", "true")
		params.Set("state", state)
		authURL = DefaultCodexAuthorizeURL + "?" + params.Encode()

	case "claude":
		redirectURI = DefaultClaudeRedirectURI
		encodedRedirect := neturl.QueryEscape(redirectURI)
		encodedScope := strings.ReplaceAll(neturl.QueryEscape(DefaultClaudeScopes), "%20", "+")
		authURL = fmt.Sprintf("%s?code=true&client_id=%s&response_type=code&redirect_uri=%s&scope=%s&code_challenge=%s&code_challenge_method=S256&state=%s",
			DefaultClaudeAuthorizeURL,
			DefaultClaudeClientID,
			encodedRedirect,
			encodedScope,
			challenge,
			state,
		)

	case "gemini":
		cfg := s.resolveGeminiOAuthConfig()
		if cfg.ClientSecret == "" {
			return nil, errGeminiOAuthClientNotConfigured
		}
		redirectURI = cfg.RedirectURI
		params := neturl.Values{}
		params.Set("response_type", "code")
		params.Set("client_id", cfg.ClientID)
		params.Set("redirect_uri", redirectURI)
		params.Set("scope", DefaultGeminiScopes)
		params.Set("state", state)
		params.Set("code_challenge", challenge)
		params.Set("code_challenge_method", "S256")
		params.Set("access_type", "offline")
		params.Set("prompt", "consent")
		params.Set("include_granted_scopes", "true")
		authURL = DefaultAGGoogleAuthorizeURL + "?" + params.Encode()

	default:
		return nil, fmt.Errorf("暂不支持平台 %s 的浏览器 OAuth", platform)
	}

	return &officialOAuthSession{
		ID:           sid,
		Platform:     pid,
		State:        state,
		CodeVerifier: verifier,
		RedirectURI:  redirectURI,
		AuthURL:      authURL,
		Status:       "pending",
		CreatedAt:    time.Now(),
	}, nil
}

func (s *Service) completeOfficialOAuthSession(ctx context.Context, sessionID, code, incomingState, label string) (officialAccountRecord, error) {
	s.oauthMu.Lock()
	sess := s.oauthSessions[sessionID]
	if sess == nil {
		s.oauthMu.Unlock()
		return officialAccountRecord{}, errors.New("授权会话不存在或已过期，请重新点击「打开浏览器授权」")
	}
	if time.Since(sess.CreatedAt) > officialOAuthSessionTTL {
		delete(s.oauthSessions, sessionID)
		s.oauthMu.Unlock()
		return officialAccountRecord{}, errors.New("授权会话已超时，请重新发起授权")
	}
	// Idempotent guard: if loopback callback already completed this session, never re-spend the single-use code!
	if sess.Status == "completed" && sess.AccountID != "" {
		accID := sess.AccountID
		s.oauthMu.Unlock()
		s.officialAcctMu.Lock()
		v := s.loadOfficialAccountsVaultLocked()
		for _, a := range v.Accounts {
			if a.ID == accID {
				s.officialAcctMu.Unlock()
				return a, nil
			}
		}
		s.officialAcctMu.Unlock()
		return officialAccountRecord{
			ID:       accID,
			Platform: sess.Platform,
			Email:    sess.Email,
			Plan:     sess.Plan,
		}, nil
	}
	if incomingState != "" && incomingState != sess.State {
		s.oauthMu.Unlock()
		return officialAccountRecord{}, errors.New("授权回调 state 校验不匹配，请确认粘贴的是本次授权链接")
	}
	cp := *sess
	s.oauthMu.Unlock()

	client := &http.Client{Timeout: officialQuotaHTTPTimeout}
	var rec officialAccountRecord

	switch cp.Platform {
	case "antigravity":
		tok, err := s.exchangeAntigravityAuthCode(ctx, client, code, cp.CodeVerifier, cp.RedirectURI)
		if err != nil {
			s.markOAuthSessionError(sessionID, err.Error())
			return officialAccountRecord{}, err
		}
		email := ""
		if tok.IDToken != "" {
			if claims := decodeJWTPayloadClaims(tok.IDToken); claims != nil {
				if em, _ := claims["email"].(string); strings.TrimSpace(em) != "" {
					email = strings.TrimSpace(em)
				}
			}
		}
		if email == "" {
			email = s.fetchGoogleUserEmail(ctx, client, tok.AccessToken)
		}
		unifiedBytes := updateAGOAuthTokenJSON(nil, email, tok.AccessToken, tok.RefreshToken, tok.IDToken, tok.ExpiresIn)
		rec = officialAccountRecord{
			Platform:   "antigravity",
			Email:      email,
			Label:      strings.TrimSpace(label),
			Plan:       "Google",
			AccountUID: strings.ToLower(email),
			CapturedAt: time.Now().Unix(),
			Files: map[string][]byte{
				"antigravity-oauth-token-unified": unifiedBytes,
			},
		}
		if email != "" {
			rec.Files["lastLoginUsername"] = []byte(email)
		}
		// Immediately sync live 5h/Weekly quota & real tier (Pro / Ultra / Free)
		q, tier := s.fetchAntigravityOfficialQuotaWithRefresh(ctx, client, &rec, time.Now())
		if q != nil {
			rec.Quota = q
		}
		if tier != "" {
			rec.Plan = tier
		}

	case "codex":
		tok, err := s.exchangeCodexAuthCode(ctx, client, code, cp.CodeVerifier, cp.RedirectURI)
		if err != nil {
			s.markOAuthSessionError(sessionID, err.Error())
			return officialAccountRecord{}, err
		}
		authDoc := map[string]any{
			"auth_mode": "chatgpt",
			"tokens": map[string]any{
				"access_token":  tok.AccessToken,
				"refresh_token": tok.RefreshToken,
				"id_token":      tok.IDToken,
			},
			"last_refresh": time.Now().UTC().Format(time.RFC3339),
		}
		authRaw, _ := json.MarshalIndent(authDoc, "", "  ")
		_, email, plan, uid := extractCodexAuthMeta(authRaw)
		rec = officialAccountRecord{
			Platform:   "codex",
			Email:      email,
			Label:      strings.TrimSpace(label),
			Plan:       textutil.FirstNonEmpty(plan, "ChatGPT"),
			AccountUID: uid,
			CapturedAt: time.Now().Unix(),
			Files:      map[string][]byte{"auth.json": authRaw},
		}
		q, tier := s.fetchCodexOfficialQuota(ctx, client, &rec, time.Now())
		if q != nil {
			rec.Quota = q
		}
		if tier != "" {
			rec.Plan = tier
		}

	case "claude":
		useState := incomingState
		if useState == "" {
			useState = cp.State
		}
		tok, err := s.exchangeClaudeAuthCode(ctx, client, code, cp.CodeVerifier, useState)
		if err != nil {
			s.markOAuthSessionError(sessionID, err.Error())
			return officialAccountRecord{}, err
		}
		expiresAtMs := time.Now().Add(time.Duration(maxInt64(tok.ExpiresIn, 3600)) * time.Second).UnixMilli()
		scopes := strings.Fields(tok.Scope)
		credDoc := map[string]any{
			"claudeAiOauth": map[string]any{
				"accessToken":  tok.AccessToken,
				"refreshToken": tok.RefreshToken,
				"expiresAt":    expiresAtMs,
				"scopes":       scopes,
			},
		}
		credRaw, _ := json.MarshalIndent(credDoc, "", "  ")
		email := ""
		uid := ""
		if tok.Account != nil {
			email = strings.TrimSpace(tok.Account.EmailAddress)
			uid = strings.TrimSpace(tok.Account.UUID)
		}
		files := map[string][]byte{".credentials.json": credRaw}
		if email != "" || uid != "" {
			if oaRaw, err := json.Marshal(map[string]any{"emailAddress": email, "accountUuid": uid}); err == nil {
				files["oauthAccount.json"] = oaRaw
			}
		}
		rec = officialAccountRecord{
			Platform:   "claude",
			Email:      email,
			Label:      strings.TrimSpace(label),
			Plan:       "Claude",
			AccountUID: textutil.FirstNonEmpty(uid, strings.ToLower(email)),
			CapturedAt: time.Now().Unix(),
			Files:      files,
		}
		q, tier := s.fetchClaudeOfficialQuota(ctx, client, &rec, time.Now())
		if q != nil {
			rec.Quota = q
		}
		if tier != "" {
			rec.Plan = tier
		}

	case "gemini":
		tok, err := s.exchangeGeminiAuthCode(ctx, client, code, cp.CodeVerifier, cp.RedirectURI)
		if err != nil {
			s.markOAuthSessionError(sessionID, err.Error())
			return officialAccountRecord{}, err
		}
		email := ""
		if tok.IDToken != "" {
			if claims := decodeJWTPayloadClaims(tok.IDToken); claims != nil {
				if em, _ := claims["email"].(string); strings.TrimSpace(em) != "" {
					email = strings.TrimSpace(em)
				}
			}
		}
		if email == "" {
			email = s.fetchGoogleUserEmail(ctx, client, tok.AccessToken)
		}
		expiryMs := time.Now().Add(time.Duration(maxInt64(tok.ExpiresIn, 3600)) * time.Second).UnixMilli()
		credDoc := map[string]any{
			"access_token":  tok.AccessToken,
			"refresh_token": tok.RefreshToken,
			"id_token":      tok.IDToken,
			"token_type":    textutil.FirstNonEmpty(tok.TokenType, "Bearer"),
			"scope":         textutil.FirstNonEmpty(tok.Scope, DefaultGeminiScopes),
			"expiry_date":   expiryMs,
		}
		credRaw, _ := json.MarshalIndent(credDoc, "", "  ")
		files := map[string][]byte{"oauth_creds.json": credRaw}
		if email != "" {
			if gRaw, err := json.Marshal(map[string]any{"active": email}); err == nil {
				files["google_accounts.json"] = gRaw
			}
		}
		rec = officialAccountRecord{
			Platform:   "gemini",
			Email:      email,
			Label:      strings.TrimSpace(label),
			Plan:       "Google",
			AccountUID: strings.ToLower(email),
			CapturedAt: time.Now().Unix(),
			Files:      files,
		}
		q, tier := s.fetchGeminiOfficialQuota(ctx, client, &rec, time.Now())
		if q != nil {
			rec.Quota = q
		}
		if tier != "" {
			rec.Plan = tier
		}

	default:
		return officialAccountRecord{}, fmt.Errorf("不支持的 OAuth 平台: %s", cp.Platform)
	}

	if rec.Label == "" {
		rec.Label = textutil.FirstNonEmpty(rec.Email, strings.ToUpper(cp.Platform[:1])+cp.Platform[1:]+" 官方账号")
	}

	// Re-authorization same-account guard (prevents overwriting account A with account B)
	if cp.TargetAccountID != "" {
		if cp.ExpectedEmail != "" && rec.Email != "" && !strings.EqualFold(cp.ExpectedEmail, rec.Email) {
			msg := fmt.Sprintf("授权账号（%s）与目标账号（%s）不一致，已拒绝覆盖原凭据", rec.Email, cp.ExpectedEmail)
			s.markOAuthSessionError(sessionID, msg)
			return officialAccountRecord{}, errors.New(msg)
		}
		if cp.ExpectedEmail == "" && cp.ExpectedUID != "" && rec.AccountUID != "" && !strings.EqualFold(cp.ExpectedUID, rec.AccountUID) {
			msg := "授权账号与目标账号不一致，已拒绝覆盖原凭据"
			s.markOAuthSessionError(sessionID, msg)
			return officialAccountRecord{}, errors.New(msg)
		}
		rec.ID = cp.TargetAccountID
	}

	s.officialAcctMu.Lock()
	v := s.loadOfficialAccountsVaultLocked()
	var saved officialAccountRecord
	if cp.TargetAccountID != "" {
		updated := false
		for i := range v.Accounts {
			if v.Accounts[i].ID == cp.TargetAccountID {
				cur := v.Accounts[i]
				if strings.TrimSpace(label) == "" && cur.Label != "" {
					rec.Label = cur.Label
				}
				if rec.LastUsedAt == 0 {
					rec.LastUsedAt = cur.LastUsedAt
				}
				if rec.Quota == nil {
					rec.Quota = cloneOfficialQuotaSnapshot(cur.Quota)
				}
				v.Accounts[i] = rec
				saved = rec
				updated = true
				break
			}
		}
		if !updated {
			saved = upsertOfficialAccountLocked(v, rec)
		}
	} else {
		saved = upsertOfficialAccountLocked(v, rec)
	}
	saveErr := s.saveOfficialAccountsVaultLocked(v)
	s.officialAcctMu.Unlock()
	if saveErr != nil {
		s.markOAuthSessionError(sessionID, saveErr.Error())
		return officialAccountRecord{}, saveErr
	}

	s.oauthMu.Lock()
	if cur := s.oauthSessions[sessionID]; cur != nil {
		cur.Status = "completed"
		cur.Error = ""
		cur.AccountID = saved.ID
		cur.Email = saved.Email
		cur.Plan = saved.Plan
	}
	s.stopOAuthLoopbackLocked(cp.Platform)
	s.oauthMu.Unlock()

	s.emitLog("已通过统一 OAuth 授权入库 "+saved.Platform+" 官方账号: "+textutil.FirstNonEmpty(saved.Email, saved.Label), "ok")
	return saved, nil
}

func (s *Service) markOAuthSessionError(sessionID, msg string) {
	s.oauthMu.Lock()
	if cur := s.oauthSessions[sessionID]; cur != nil && cur.Status == "pending" {
		cur.Status = "error"
		cur.Error = msg
	}
	s.oauthMu.Unlock()
}

func maxInt64(a, b int64) int64 {
	if a > 0 {
		return a
	}
	return b
}

func renderOAuthCallbackHTML(ok bool, title, detail, accountEmail string) string {
	escTitle := html.EscapeString(title)
	escDetail := html.EscapeString(detail)
	escEmail := html.EscapeString(accountEmail)
	badgeCls := "is-ok"
	iconSVG := `<svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>`
	if !ok {
		badgeCls = "is-err"
		iconSVG = `<svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M12 8v5"/><path d="M12 16h.01"/></svg>`
	}
	emailBlock := ""
	if escEmail != "" {
		emailBlock = `<div class="email-pill">` + escEmail + `</div>`
	}
	autoCloseJS := ""
	if ok {
		autoCloseJS = `<script>setTimeout(function(){try{window.close();}catch(e){}},2200);</script>`
	}
	return `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + escTitle + ` · OHLAO 助手</title><style>
:root{color-scheme:light dark;--bg:#f5f7fb;--card:rgba(255,255,255,.88);--border:rgba(15,23,42,.08);--text:#0f172a;--muted:#64748b;--ok-bg:rgba(16,185,129,.12);--ok-fg:#059669;--err-bg:rgba(239,68,68,.12);--err-fg:#dc2626;--pill:rgba(15,23,42,.05);--btn:#0f172a;--btn-fg:#fff}
@media(prefers-color-scheme:dark){:root{--bg:#0b0f17;--card:rgba(22,28,40,.86);--border:rgba(255,255,255,.1);--text:#f8fafc;--muted:#94a3b8;--ok-bg:rgba(16,185,129,.16);--ok-fg:#34d399;--err-bg:rgba(239,68,68,.16);--err-fg:#f87171;--pill:rgba(255,255,255,.07);--btn:#f8fafc;--btn-fg:#0f172a}}
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;padding:24px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC','Microsoft YaHei',sans-serif;background:radial-gradient(640px circle at 50% 0%,rgba(59,130,246,.12),transparent 62%),var(--bg);color:var(--text);-webkit-font-smoothing:antialiased}
.card{width:100%;max-width:420px;padding:34px 30px 28px;border-radius:20px;background:var(--card);border:1px solid var(--border);backdrop-filter:blur(16px);box-shadow:0 20px 48px -20px rgba(15,23,42,.24);text-align:center}
.ico{width:54px;height:54px;margin:0 auto 18px;border-radius:16px;display:grid;place-items:center}.ico.is-ok{background:var(--ok-bg);color:var(--ok-fg)}.ico.is-err{background:var(--err-bg);color:var(--err-fg)}
h1{margin:0 0 10px;font-size:20px;font-weight:650;letter-spacing:-.02em}
.email-pill{display:inline-flex;align-items:center;padding:5px 12px;margin:2px 0 14px;border-radius:999px;background:var(--pill);border:1px solid var(--border);font-family:ui-monospace,Consolas,monospace;font-size:12.5px;color:var(--text)}
p{margin:0 0 22px;font-size:13.5px;line-height:1.6;color:var(--muted)}
.btn{height:38px;padding:0 20px;border:0;border-radius:10px;background:var(--btn);color:var(--btn-fg);font-family:inherit;font-size:13px;font-weight:600;cursor:pointer;transition:opacity .15s ease}.btn:hover{opacity:.86}
.brand{margin-top:18px;font-size:11.5px;color:var(--muted);opacity:.72}
</style></head><body><main class="card"><div class="ico ` + badgeCls + `">` + iconSVG + `</div><h1>` + escTitle + `</h1>` + emailBlock + `<p>` + escDetail + `</p><button class="btn" onclick="window.close()">关闭此标签页</button><div class="brand">OHLAO 助手 · 账号状态已自动同步</div></main>` + autoCloseJS + `</body></html>`
}

func (s *Service) startOAuthLoopbackListener(sess *officialOAuthSession) bool {
	if textutil.IsRunningUnderGoTest() {
		return false
	}
	u, err := neturl.Parse(sess.RedirectURI)
	if err != nil || u.Port() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host != "localhost" && host != "127.0.0.1" {
		return false
	}
	addr := "127.0.0.1:" + u.Port()
	cbPath := u.Path
	if cbPath == "" {
		cbPath = "/callback"
	}
	s.oauthMu.Lock()
	s.stopOAuthLoopbackLocked(sess.Platform)
	s.oauthMu.Unlock()

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return false
	}

	mux := http.NewServeMux()
	mux.HandleFunc(cbPath, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errParam := strings.TrimSpace(q.Get("error")); errParam != "" {
			s.markOAuthSessionError(sess.ID, "用户取消或授权被拒绝: "+errParam)
			w.Header().Set("content-type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, renderOAuthCallbackHTML(false, "授权未完成", "已取消本次登录授权，请返回助手重新发起。", ""))
			return
		}
		code := strings.TrimSpace(q.Get("code"))
		state := strings.TrimSpace(q.Get("state"))
		if code == "" {
			w.WriteHeader(http.StatusBadRequest)
			w.Header().Set("content-type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, renderOAuthCallbackHTML(false, "回调参数缺失", "未检测到授权码，请关闭此页并返回助手重试。", ""))
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		saved, err := s.completeOfficialOAuthSession(ctx, sess.ID, code, state, "")
		w.Header().Set("content-type", "text/html; charset=utf-8")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, renderOAuthCallbackHTML(false, "授权失败", textutil.SanitizeErrorSnippet(err.Error()), ""))
			return
		}
		_, _ = io.WriteString(w, renderOAuthCallbackHTML(true, "授权成功", "账号凭据已安全入库并同步实时配额，返回助手即可使用。", saved.Email))
	})

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	s.oauthMu.Lock()
	if s.oauthServers == nil {
		s.oauthServers = map[string]*http.Server{}
	}
	s.oauthServers[sess.Platform] = srv
	s.oauthMu.Unlock()

	go func() {
		_ = srv.Serve(ln)
	}()
	go func(platform string, server *http.Server) {
		time.Sleep(officialOAuthSessionTTL)
		s.oauthMu.Lock()
		if s.oauthServers[platform] == server {
			delete(s.oauthServers, platform)
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = server.Shutdown(ctx)
			}()
		}
		s.oauthMu.Unlock()
	}(sess.Platform, srv)
	return true
}

// HandleOfficialAccountsOAuthStart POST /api/official-accounts/oauth/start
func (s *Service) HandleOfficialAccountsOAuthStart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Platform        string `json:"platform"`
		OpenBrowser     bool   `json:"openBrowser"`
		TargetAccountID string `json:"targetAccountId"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	var expectedEmail, expectedUID string
	targetID := strings.TrimSpace(req.TargetAccountID)
	platform := req.Platform
	if targetID != "" {
		s.officialAcctMu.Lock()
		v := s.loadOfficialAccountsVaultLocked()
		found := false
		for _, a := range v.Accounts {
			if a.ID == targetID {
				found = true
				expectedEmail = strings.TrimSpace(a.Email)
				expectedUID = strings.TrimSpace(a.AccountUID)
				if strings.TrimSpace(platform) == "" {
					platform = a.Platform
				}
				break
			}
		}
		s.officialAcctMu.Unlock()
		if !found {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到要重新授权的目标账号"})
			return
		}
	}
	sess, err := s.buildOfficialOAuthSession(platform)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	sess.TargetAccountID = targetID
	sess.ExpectedEmail = expectedEmail
	sess.ExpectedUID = expectedUID

	s.oauthMu.Lock()
	if s.oauthSessions == nil {
		s.oauthSessions = map[string]*officialOAuthSession{}
	}
	s.pruneExpiredOAuthSessionsLocked(time.Now())
	s.oauthSessions[sess.ID] = sess
	s.oauthMu.Unlock()

	listening := s.startOAuthLoopbackListener(sess)
	s.oauthMu.Lock()
	if cur := s.oauthSessions[sess.ID]; cur != nil {
		cur.CallbackListening = listening
	}
	s.oauthMu.Unlock()

	if req.OpenBrowser && !textutil.IsRunningUnderGoTest() && s.host != nil && s.host.OpenURI != nil {
		_ = s.host.OpenURI(sess.AuthURL)
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":                true,
		"sessionId":         sess.ID,
		"platform":          sess.Platform,
		"authUrl":           sess.AuthURL,
		"redirectUri":       sess.RedirectURI,
		"callbackListening": listening,
		"targetAccountId":   targetID,
		"expectedEmail":     expectedEmail,
	})
}

// HandleOfficialAccountsOAuthCancel POST /api/official-accounts/oauth/cancel
func (s *Service) HandleOfficialAccountsOAuthCancel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		SessionID string `json:"sessionId"`
		Platform  string `json:"platform"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req)
	}
	s.oauthMu.Lock()
	plat := normalizeOfficialPlatform(req.Platform)
	if sid := strings.TrimSpace(req.SessionID); sid != "" {
		if sess := s.oauthSessions[sid]; sess != nil {
			if plat == "" {
				plat = sess.Platform
			}
			delete(s.oauthSessions, sid)
		}
	}
	if plat != "" {
		s.stopOAuthLoopbackLocked(plat)
	}
	s.oauthMu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

// HandleOfficialAccountsOAuthStatus GET /api/official-accounts/oauth/status?sessionId=...
func (s *Service) HandleOfficialAccountsOAuthStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	w.Header().Set("cache-control", "no-store")
	sid := strings.TrimSpace(r.URL.Query().Get("sessionId"))
	if sid == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少 sessionId"})
		return
	}
	s.oauthMu.Lock()
	sess := s.oauthSessions[sid]
	var cp officialOAuthSession
	found := sess != nil
	if found {
		cp = *sess
	}
	s.oauthMu.Unlock()
	if !found {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "status": "expired", "error": "授权会话已过期"})
		return
	}
	resp := map[string]any{
		"ok":        true,
		"sessionId": cp.ID,
		"platform":  cp.Platform,
		"status":    cp.Status,
		"error":     cp.Error,
		"accountId": cp.AccountID,
		"email":     cp.Email,
		"plan":      cp.Plan,
	}
	if cp.Status == "completed" {
		views, liveMap := s.CollectOfficialAccountsPublicState()
		resp["accounts"] = views
		resp["live"] = liveMap
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// HandleOfficialAccountsOAuthExchange POST /api/official-accounts/oauth/exchange
func (s *Service) HandleOfficialAccountsOAuthExchange(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		SessionID string `json:"sessionId"`
		Code      string `json:"code"`
		CodeOrURL string `json:"codeOrUrl"`
		Label     string `json:"label"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	rawCode := textutil.FirstNonEmpty(req.CodeOrURL, req.Code)
	code, state := extractOAuthCodeAndState(rawCode)
	if code == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请粘贴 Google / OAuth 授权码或完整回调链接"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 22*time.Second)
	defer cancel()
	saved, err := s.completeOfficialOAuthSession(ctx, strings.TrimSpace(req.SessionID), code, state, req.Label)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	views, liveMap := s.CollectOfficialAccountsPublicState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"id":       saved.ID,
		"platform": saved.Platform,
		"email":    saved.Email,
		"label":    saved.Label,
		"plan":     saved.Plan,
		"accounts": views,
		"live":     liveMap,
	})
}

// syncActiveAntigravityTokenToDisk keeps the live on-disk unified token file fresh if it belongs to the same email.
func (s *Service) syncActiveAntigravityTokenToDisk(email string, unifiedBytes []byte) {
	if textutil.IsRunningUnderGoTest() || len(unifiedBytes) == 0 || strings.TrimSpace(email) == "" {
		return
	}
	p := filepath.Join(s.antigravityCLIDir(), "antigravity-oauth-token-unified")
	cur, err := os.ReadFile(p)
	if err != nil || len(cur) == 0 {
		return
	}
	if curEmail := extractAGOAuthEmail(cur); curEmail != "" && strings.EqualFold(curEmail, email) {
		_ = fsutil.AtomicWriteFile(p, unifiedBytes, 0o600)
	}
}
