package accounts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ohlao/tomodesk/internal/core/fsutil"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
	"github.com/ohlao/tomodesk/internal/core/textutil"
	"github.com/ohlao/tomodesk/internal/platform/sysutil"
)

const (
	officialAccountsFileName    = "official_accounts.enc"
	officialAccountsVersion     = 1
	officialAGWinCredTarget     = "gemini:antigravity-unified"
	officialAccountsMaxReqBytes = 2 << 20
)

const (
	DefaultCodexUsageURL       = "https://chatgpt.com/backend-api/wham/usage"
	DefaultClaudeUsageURL      = "https://api.anthropic.com/api/oauth/usage"
	DefaultAGDailyCloudCodeURL = "https://daily-cloudcode-pa.googleapis.com"
	DefaultAGProdCloudCodeURL  = "https://cloudcode-pa.googleapis.com"
	DefaultGeminiCloudCodeURL  = "https://cloudcode-pa.googleapis.com"
)

type OfficialQuotaBucket struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	RemainingPct int    `json:"remainingPct"`
	ResetAt      int64  `json:"resetAt,omitempty"`
	ResetLabel   string `json:"resetLabel,omitempty"`
}

type OfficialQuotaSnapshot struct {
	Status    string                `json:"status"` // "ok" | "expired" | "rate_limited" | "error"
	Summary   string                `json:"summary"`
	Tier      string                `json:"tier,omitempty"`
	ExtraText string                `json:"extraText,omitempty"`
	Buckets   []OfficialQuotaBucket `json:"buckets,omitempty"`
	FetchedAt int64                 `json:"fetchedAt"`
	Error     string                `json:"error,omitempty"`
}

func cloneOfficialQuotaSnapshot(q *OfficialQuotaSnapshot) *OfficialQuotaSnapshot {
	if q == nil {
		return nil
	}
	cp := *q
	if len(q.Buckets) > 0 {
		cp.Buckets = append([]OfficialQuotaBucket(nil), q.Buckets...)
	}
	return &cp
}

type officialAccountVault struct {
	Version  int                     `json:"version"`
	Accounts []officialAccountRecord `json:"accounts"`
}

type officialAccountFile struct {
	Version int    `json:"version"`
	Enc     string `json:"enc"`
}

// officialAccountRecord 加密保存单个官方客户端账号的凭据快照（绝不明文落盘，绝不向前端透出 Files/WinCredBlob）。
type officialAccountRecord struct {
	ID          string                 `json:"id"`
	Platform    string                 `json:"platform"` // antigravity | codex | claude | gemini
	Email       string                 `json:"email,omitempty"`
	Label       string                 `json:"label,omitempty"`
	Plan        string                 `json:"plan,omitempty"`
	AccountUID  string                 `json:"accountUid,omitempty"`
	CapturedAt  int64                  `json:"capturedAt"`
	LastUsedAt  int64                  `json:"lastUsedAt,omitempty"`
	Quota       *OfficialQuotaSnapshot `json:"quota,omitempty"`
	Files       map[string][]byte      `json:"files,omitempty"`
	WinCredBlob []byte                 `json:"winCredBlob,omitempty"`
}

// officialAccountPublicView 脱敏后的前端视图，零敏感令牌字段。
type OfficialAccountPublicView struct {
	ID         string                 `json:"id"`
	Platform   string                 `json:"platform"`
	Email      string                 `json:"email"`
	Label      string                 `json:"label"`
	Plan       string                 `json:"plan,omitempty"`
	AccountUID string                 `json:"accountUid,omitempty"`
	CapturedAt int64                  `json:"capturedAt"`
	LastUsedAt int64                  `json:"lastUsedAt,omitempty"`
	Active     bool                   `json:"active"`
	Quota      *OfficialQuotaSnapshot `json:"quota,omitempty"`
}

// officialLiveStatus 描述本机某客户端当前检测到的原生官方登录状态（纯只读探测）。
type OfficialLiveStatus struct {
	Platform   string `json:"platform"`
	LoggedIn   bool   `json:"loggedIn"`
	Email      string `json:"email,omitempty"`
	Plan       string `json:"plan,omitempty"`
	AccountUID string `json:"accountUid,omitempty"`
	Captured   bool   `json:"captured"`
	CapturedID string `json:"capturedId,omitempty"`
	Dismissed  bool   `json:"dismissed,omitempty"`
}

func isSupportedOfficialPlatform(p string) bool {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "antigravity", "codex", "claude", "gemini":
		return true
	default:
		return false
	}
}

func normalizeOfficialPlatform(p string) string {
	return strings.ToLower(strings.TrimSpace(p))
}

func (s *Service) OfficialAccountsVaultPath() string {
	return filepath.Join(s.appDataDir(), s.appName(), officialAccountsFileName)
}

func (s *Service) ResetOfficialAccountsMemory() {
	s.officialAcctMu.Lock()
	s.officialAcctVault = nil
	s.officialAcctLoadedPath = ""
	s.officialAcctMu.Unlock()
}

var officialAcctIDSeq uint64

func newOfficialAccountID(platform string) string {
	seq := atomic.AddUint64(&officialAcctIDSeq, 1)
	suffix := ""
	if rnd, err := randomHex(3); err == nil && rnd != "" {
		suffix = "_" + rnd
	}
	return fmt.Sprintf("oa_%s_%d_%d%s", platform, time.Now().UnixNano(), seq, suffix)
}

func (s *Service) loadOfficialAccountsVaultLocked() *officialAccountVault {
	p := s.OfficialAccountsVaultPath()
	if s.officialAcctVault != nil && s.officialAcctLoadedPath == p {
		return s.officialAcctVault
	}
	v := &officialAccountVault{Version: officialAccountsVersion}
	loadedFromDisk := false
	if raw, err := os.ReadFile(p); err == nil && len(raw) > 0 {
		var wrap officialAccountFile
		if json.Unmarshal(raw, &wrap) == nil && strings.TrimSpace(wrap.Enc) != "" {
			if plain, uerr := s.unprotect(wrap.Enc); uerr == nil {
				var parsed officialAccountVault
				if json.Unmarshal(plain, &parsed) == nil {
					if parsed.Version == 0 {
						parsed.Version = officialAccountsVersion
					}
					v = &parsed
					loadedFromDisk = true
				}
			}
		}
	}
	if loadedFromDisk && len(v.Accounts) > 0 {
		repaired := false
		// 1. Self-heal colliding IDs created by rapid batch imports on coarse Windows clocks.
		seenIDs := make(map[string]int, len(v.Accounts))
		collidingIDs := make(map[string]bool)
		for i := range v.Accounts {
			id := strings.TrimSpace(v.Accounts[i].ID)
			if id == "" {
				v.Accounts[i].ID = newOfficialAccountID(v.Accounts[i].Platform)
				repaired = true
				continue
			}
			if _, exists := seenIDs[id]; exists {
				collidingIDs[id] = true
			} else {
				seenIDs[id] = i
			}
		}
		if len(collidingIDs) > 0 {
			claimed := make(map[string]bool, len(collidingIDs))
			// First keep the original ID on any actively selected account if present.
			for i := range v.Accounts {
				id := strings.TrimSpace(v.Accounts[i].ID)
				if collidingIDs[id] && !claimed[id] && s.activeOfficialAccountID(v.Accounts[i].Platform) == id {
					claimed[id] = true
				}
			}
			for i := range v.Accounts {
				id := strings.TrimSpace(v.Accounts[i].ID)
				if !collidingIDs[id] {
					continue
				}
				if !claimed[id] {
					claimed[id] = true
					continue
				}
				v.Accounts[i].ID = newOfficialAccountID(v.Accounts[i].Platform)
				// Clear duplicated quota snapshot copied from the colliding sibling record.
				v.Accounts[i].Quota = nil
				repaired = true
			}
		}
		// 2. Self-heal any Antigravity record whose stored OAuth token email does not match rec.Email
		// (e.g. cross-contaminated by an earlier colliding-ID refresh), recovering original tokens from
		// local Cockpit/Antigravity Tools when available so accounts never silently share another token.
		var extCache []externalDiscoveredEntry
		extLoaded := false
		for i := range v.Accounts {
			a := &v.Accounts[i]
			if a.Platform != "antigravity" || strings.TrimSpace(a.Email) == "" || len(a.Files) == 0 {
				continue
			}
			rawTok := a.Files["antigravity-oauth-token-unified"]
			if len(rawTok) == 0 {
				continue
			}
			tokEmail := strings.TrimSpace(extractAGOAuthEmail(rawTok))
			if tokEmail == "" || strings.EqualFold(tokEmail, a.Email) {
				continue
			}
			if !extLoaded {
				extLoaded = true
				_, cockpitEntries := s.scanCockpitToolsEntries()
				_, agToolsEntries := s.scanAntigravityToolsEntries()
				extCache = append(extCache, cockpitEntries...)
				extCache = append(extCache, agToolsEntries...)
			}
			recovered := false
			for _, ent := range extCache {
				if ent.Kind != "official" || ent.Official == nil || ent.Official.Platform != "antigravity" {
					continue
				}
				if !strings.EqualFold(strings.TrimSpace(ent.Official.Email), strings.TrimSpace(a.Email)) {
					continue
				}
				candRaw := ent.Official.Files["antigravity-oauth-token-unified"]
				candEmail := strings.TrimSpace(extractAGOAuthEmail(candRaw))
				if len(candRaw) > 0 && (candEmail == "" || strings.EqualFold(candEmail, a.Email)) {
					a.Files = make(map[string][]byte, len(ent.Official.Files))
					for fk, fv := range ent.Official.Files {
						a.Files[fk] = append([]byte(nil), fv...)
					}
					a.Quota = nil
					recovered = true
					repaired = true
					break
				}
			}
			if !recovered {
				delete(a.Files, "antigravity-oauth-token-unified")
				a.Quota = &OfficialQuotaSnapshot{
					Status:    "expired",
					Summary:   "凭据曾因旧版 ID 冲突串号，请点击「重新授权」",
					Error:     "凭据邮箱不匹配",
					FetchedAt: time.Now().Unix(),
				}
				repaired = true
			}
		}
		// 3. Clear stale bogus "expired" cache caused by previously missing OAuth client secret
		// once the OAuth client configuration is now available.
		agReady := s.resolveAntigravityOAuthConfig().ClientSecret != ""
		gemReady := s.resolveGeminiOAuthConfig().ClientSecret != ""
		for i := range v.Accounts {
			q := v.Accounts[i].Quota
			if q == nil || q.Status != "expired" {
				continue
			}
			if v.Accounts[i].Platform == "antigravity" && agReady && strings.Contains(q.Error, errOAuthClientNotConfigured.Error()) {
				v.Accounts[i].Quota = nil
				repaired = true
			} else if v.Accounts[i].Platform == "gemini" && gemReady && strings.Contains(q.Error, errGeminiOAuthClientNotConfigured.Error()) {
				v.Accounts[i].Quota = nil
				repaired = true
			}
		}
		if repaired {
			_ = s.saveOfficialAccountsVaultLocked(v)
		}
	}
	s.officialAcctVault = v
	s.officialAcctLoadedPath = p
	return s.officialAcctVault
}

func (s *Service) saveOfficialAccountsVaultLocked(v *officialAccountVault) error {
	if v == nil {
		return errors.New("empty official account vault")
	}
	v.Version = officialAccountsVersion
	plain, err := json.Marshal(v)
	if err != nil {
		return err
	}
	enc, err := s.protect(plain)
	if err != nil {
		return fmt.Errorf("加密保存官方账号保险箱失败: %w", err)
	}
	wrapBytes, err := json.MarshalIndent(officialAccountFile{
		Version: officialAccountsVersion,
		Enc:     enc,
	}, "", "  ")
	if err != nil {
		return err
	}
	p := s.OfficialAccountsVaultPath()
	if err := fsutil.AtomicWriteFile(p, wrapBytes, 0o600); err != nil {
		return err
	}
	s.officialAcctVault = v
	s.officialAcctLoadedPath = p
	return nil
}

func (s *Service) activeOfficialAccountID(platform string) string {
	snap := s.settingsSnapshot()
	if snap.ActiveOfficialAccounts == nil {
		return ""
	}
	return strings.TrimSpace(snap.ActiveOfficialAccounts[normalizeOfficialPlatform(platform)])
}

func (s *Service) setActiveOfficialAccountID(platform, id string) {
	pid := normalizeOfficialPlatform(platform)
	s.updateSettings(func(c *coresettings.Settings) {
		if c.ActiveOfficialAccounts == nil {
			c.ActiveOfficialAccounts = map[string]string{}
		}
		if strings.TrimSpace(id) == "" {
			delete(c.ActiveOfficialAccounts, pid)
		} else {
			c.ActiveOfficialAccounts[pid] = strings.TrimSpace(id)
		}
	})
	s.saveSettings()
}

// ---------- JWT 无校验载荷解析（仅提取 email / sub / chatgpt_plan_type 用于展示与去重） ----------

func decodeJWTPayloadClaims(token string) map[string]any {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 {
		return nil
	}
	payload := parts[1]
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		raw, err = base64.URLEncoding.DecodeString(payload)
		if err != nil {
			return nil
		}
	}
	var claims map[string]any
	if json.Unmarshal(raw, &claims) != nil {
		return nil
	}
	return claims
}

func extractCodexAuthMeta(raw []byte) (loggedIn bool, email, plan, uid string) {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return false, "", "", ""
	}
	mode, _ := doc["auth_mode"].(string)
	tokens, _ := doc["tokens"].(map[string]any)
	var idTok, refTok, accID string
	if tokens != nil {
		idTok, _ = tokens["id_token"].(string)
		refTok, _ = tokens["refresh_token"].(string)
		accID, _ = tokens["account_id"].(string)
	}
	if !strings.EqualFold(strings.TrimSpace(mode), "chatgpt") && strings.TrimSpace(idTok) == "" && strings.TrimSpace(refTok) == "" {
		return false, "", "", ""
	}
	if claims := decodeJWTPayloadClaims(idTok); claims != nil {
		if e, _ := claims["email"].(string); strings.TrimSpace(e) != "" {
			email = strings.TrimSpace(e)
		}
		if sub, _ := claims["sub"].(string); strings.TrimSpace(sub) != "" {
			uid = strings.TrimSpace(sub)
		}
		if authObj, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
			if pt, _ := authObj["chatgpt_plan_type"].(string); strings.TrimSpace(pt) != "" {
				plan = formatOfficialPlanLabel(pt)
			}
			if aid, _ := authObj["chatgpt_account_id"].(string); strings.TrimSpace(aid) != "" && accID == "" {
				accID = strings.TrimSpace(aid)
			}
		}
	}
	if uid == "" {
		uid = strings.TrimSpace(accID)
	}
	if uid == "" {
		uid = strings.ToLower(email)
	}
	if plan == "" {
		plan = "ChatGPT"
	}
	return true, email, plan, uid
}

func formatOfficialPlanLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	switch strings.ToLower(s) {
	case "plus":
		return "Plus"
	case "prolite":
		return "Pro 5x"
	case "pro":
		return "Pro"
	case "self_serve_business_prolite":
		return "Business Premium"
	case "team":
		return "Team"
	case "enterprise":
		return "Enterprise"
	case "max":
		return "Max"
	case "free":
		return "Free"
	default:
		return strings.ToUpper(s[:1]) + s[1:]
	}
}

func formatCodexPlanLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	switch strings.ToLower(s) {
	case "prolite":
		return "Pro 5x"
	case "pro":
		return "Pro 20x"
	case "self_serve_business_prolite":
		return "Business Premium"
	default:
		return formatOfficialPlanLabel(s)
	}
}

func formatClaudeProfilePlan(orgType, rateLimitTier string) string {
	orgLow := strings.ToLower(strings.TrimSpace(orgType))
	tierLow := strings.ToLower(strings.TrimSpace(rateLimitTier))
	switch {
	case strings.Contains(tierLow, "20x"):
		return "Max 20x"
	case strings.Contains(tierLow, "5x"):
		return "Max 5x"
	case strings.Contains(orgLow, "max") || strings.Contains(tierLow, "max"):
		return "Max"
	case strings.Contains(orgLow, "pro") || strings.Contains(tierLow, "pro"):
		return "Pro"
	case strings.Contains(orgLow, "team"):
		return "Team"
	case strings.Contains(orgLow, "enterprise"):
		return "Enterprise"
	}
	base := strings.TrimSpace(strings.TrimPrefix(orgLow, "claude_"))
	if base == "" {
		return ""
	}
	return strings.ToUpper(base[:1]) + base[1:]
}

func (s *Service) claudeCredentialsPath() string {
	return filepath.Join(s.homeDir(), ".claude", ".credentials.json")
}

func (s *Service) claudeDotJSONPath() string {
	return filepath.Join(s.homeDir(), ".claude.json")
}

func (s *Service) geminiOAuthCredsPath() string {
	return filepath.Join(s.homeDir(), ".gemini", "oauth_creds.json")
}

func (s *Service) geminiGoogleAccountsPath() string {
	return filepath.Join(s.homeDir(), ".gemini", "google_accounts.json")
}

func (s *Service) antigravityAppStoragePath() string {
	return filepath.Join(s.appDataDir(), "Antigravity", "app_storage.json")
}

func (s *Service) antigravityCLIDir() string {
	return filepath.Join(s.homeDir(), ".gemini", "antigravity-cli")
}

func (s *Service) antigravityCredUserScopePath() string {
	return filepath.Join(s.appDataDir(), "Antigravity", "credential-user-scope")
}

// ---------- 四端原生登录探测与捕获 ----------

func (s *Service) probeOfficialLiveForPlatform(platform string) OfficialLiveStatus {
	pid := normalizeOfficialPlatform(platform)
	st := OfficialLiveStatus{Platform: pid}
	switch pid {
	case "codex":
		raw, err := os.ReadFile(filepath.Join(s.codexHomeDir(), "auth.json"))
		if err != nil {
			return st
		}
		ok, email, plan, uid := extractCodexAuthMeta(raw)
		if !ok {
			return st
		}
		st.LoggedIn = true
		st.Email = email
		st.Plan = plan
		st.AccountUID = uid

	case "claude":
		credRaw, err := os.ReadFile(s.claudeCredentialsPath())
		if err != nil || len(credRaw) == 0 {
			return st
		}
		var credDoc map[string]any
		if json.Unmarshal(credRaw, &credDoc) != nil {
			return st
		}
		oauthObj, _ := credDoc["claudeAiOauth"].(map[string]any)
		if oauthObj == nil {
			return st
		}
		accTok, _ := oauthObj["accessToken"].(string)
		refTok, _ := oauthObj["refreshToken"].(string)
		if strings.TrimSpace(accTok) == "" && strings.TrimSpace(refTok) == "" {
			return st
		}
		st.LoggedIn = true
		if subType, _ := oauthObj["subscriptionType"].(string); strings.TrimSpace(subType) != "" {
			st.Plan = formatOfficialPlanLabel(subType)
		} else {
			st.Plan = "Claude"
		}
		if dotRaw, derr := os.ReadFile(s.claudeDotJSONPath()); derr == nil {
			var dotDoc map[string]any
			if json.Unmarshal(dotRaw, &dotDoc) == nil {
				if oa, ok := dotDoc["oauthAccount"].(map[string]any); ok {
					if em, _ := oa["emailAddress"].(string); strings.TrimSpace(em) != "" {
						st.Email = strings.TrimSpace(em)
					}
					if uid, _ := oa["accountUuid"].(string); strings.TrimSpace(uid) != "" {
						st.AccountUID = strings.TrimSpace(uid)
					}
				}
			}
		}
		if st.AccountUID == "" {
			st.AccountUID = strings.ToLower(st.Email)
		}

	case "gemini":
		credRaw, err := os.ReadFile(s.geminiOAuthCredsPath())
		if err != nil || len(credRaw) == 0 {
			return st
		}
		var credDoc map[string]any
		if json.Unmarshal(credRaw, &credDoc) != nil {
			return st
		}
		accTok, _ := credDoc["access_token"].(string)
		refTok, _ := credDoc["refresh_token"].(string)
		idTok, _ := credDoc["id_token"].(string)
		if strings.TrimSpace(accTok) == "" && strings.TrimSpace(refTok) == "" && strings.TrimSpace(idTok) == "" {
			return st
		}
		st.LoggedIn = true
		st.Plan = "Google"
		if gRaw, gerr := os.ReadFile(s.geminiGoogleAccountsPath()); gerr == nil {
			var gDoc map[string]any
			if json.Unmarshal(gRaw, &gDoc) == nil {
				if act, _ := gDoc["active"].(string); strings.TrimSpace(act) != "" {
					st.Email = strings.TrimSpace(act)
				}
			}
		}
		if st.Email == "" && idTok != "" {
			if claims := decodeJWTPayloadClaims(idTok); claims != nil {
				if em, _ := claims["email"].(string); strings.TrimSpace(em) != "" {
					st.Email = strings.TrimSpace(em)
				}
			}
		}
		st.AccountUID = strings.ToLower(st.Email)

	case "antigravity":
		var email string
		if raw, err := os.ReadFile(s.antigravityAppStoragePath()); err == nil {
			var doc map[string]any
			if json.Unmarshal(raw, &doc) == nil {
				if v, _ := doc["agy.onboarding.lastLoginUsername"].(string); strings.TrimSpace(v) != "" {
					email = strings.TrimSpace(v)
				}
			}
		}
		if email == "" {
			for _, name := range []string{"antigravity-oauth-token-unified", "antigravity-oauth-token"} {
				if b, err := os.ReadFile(filepath.Join(s.antigravityCLIDir(), name)); err == nil && len(b) > 0 {
					if em := extractAGOAuthEmail(b); em != "" {
						email = em
						break
					}
				}
			}
		}
		hasFileCred := fsutil.Exists(filepath.Join(s.antigravityCLIDir(), "antigravity-oauth-token")) ||
			fsutil.Exists(filepath.Join(s.antigravityCLIDir(), "antigravity-oauth-token-unified")) ||
			fsutil.Exists(s.antigravityCredUserScopePath())
		hasWinCred := false
		if !textutil.IsRunningUnderGoTest() {
			_, hasWinCred = readGenericWinCredential(officialAGWinCredTarget)
		}
		if email == "" && !hasFileCred && !hasWinCred {
			return st
		}
		st.LoggedIn = true
		st.Email = email
		st.Plan = "Google"
		st.AccountUID = strings.ToLower(email)
	}
	return st
}

func (s *Service) captureOfficialAccountSnapshot(platform, label string) (officialAccountRecord, error) {
	pid := normalizeOfficialPlatform(platform)
	if !isSupportedOfficialPlatform(pid) {
		return officialAccountRecord{}, fmt.Errorf("暂不支持 %s 官方账号多号切换", platform)
	}
	now := time.Now().Unix()
	rec := officialAccountRecord{
		Platform:   pid,
		Label:      strings.TrimSpace(label),
		CapturedAt: now,
		Files:      map[string][]byte{},
	}
	switch pid {
	case "codex":
		authPath := filepath.Join(s.codexHomeDir(), "auth.json")
		raw, err := os.ReadFile(authPath)
		if err != nil {
			return rec, fmt.Errorf("未检测到 Codex 官方登录凭证（%s）", authPath)
		}
		ok, email, plan, uid := extractCodexAuthMeta(raw)
		if !ok {
			return rec, errors.New("当前 Codex auth.json 不是官方 ChatGPT OAuth 登录凭证")
		}
		rec.Email = email
		rec.Plan = plan
		rec.AccountUID = uid
		rec.Files["auth.json"] = raw

	case "claude":
		credRaw, err := os.ReadFile(s.claudeCredentialsPath())
		if err != nil {
			return rec, errors.New("未检测到 Claude Code 官方登录凭证（~/.claude/.credentials.json）")
		}
		var credDoc map[string]any
		if json.Unmarshal(credRaw, &credDoc) != nil {
			return rec, errors.New("Claude Code .credentials.json 格式无效")
		}
		oauthObj, _ := credDoc["claudeAiOauth"].(map[string]any)
		if oauthObj == nil {
			return rec, errors.New("当前 Claude Code 凭证缺少 claudeAiOauth 字段")
		}
		rec.Files[".credentials.json"] = credRaw
		if subType, _ := oauthObj["subscriptionType"].(string); strings.TrimSpace(subType) != "" {
			rec.Plan = formatOfficialPlanLabel(subType)
		} else {
			rec.Plan = "Claude"
		}
		if dotRaw, derr := os.ReadFile(s.claudeDotJSONPath()); derr == nil {
			var dotDoc map[string]any
			if json.Unmarshal(dotRaw, &dotDoc) == nil {
				if oa, ok := dotDoc["oauthAccount"].(map[string]any); ok {
					if em, _ := oa["emailAddress"].(string); strings.TrimSpace(em) != "" {
						rec.Email = strings.TrimSpace(em)
					}
					if uid, _ := oa["accountUuid"].(string); strings.TrimSpace(uid) != "" {
						rec.AccountUID = strings.TrimSpace(uid)
					}
					if oaBytes, merr := json.Marshal(oa); merr == nil {
						rec.Files["oauthAccount.json"] = oaBytes
					}
				}
			}
		}
		if rec.AccountUID == "" {
			rec.AccountUID = strings.ToLower(rec.Email)
		}

	case "gemini":
		credRaw, err := os.ReadFile(s.geminiOAuthCredsPath())
		if err != nil {
			return rec, errors.New("未检测到 Gemini CLI 官方登录凭证（~/.gemini/oauth_creds.json）")
		}
		var credDoc map[string]any
		if json.Unmarshal(credRaw, &credDoc) != nil {
			return rec, errors.New("Gemini CLI oauth_creds.json 格式无效")
		}
		rec.Files["oauth_creds.json"] = credRaw
		rec.Plan = "Google"
		if gRaw, gerr := os.ReadFile(s.geminiGoogleAccountsPath()); gerr == nil {
			rec.Files["google_accounts.json"] = gRaw
			var gDoc map[string]any
			if json.Unmarshal(gRaw, &gDoc) == nil {
				if act, _ := gDoc["active"].(string); strings.TrimSpace(act) != "" {
					rec.Email = strings.TrimSpace(act)
				}
			}
		}
		if rec.Email == "" {
			if idTok, _ := credDoc["id_token"].(string); idTok != "" {
				if claims := decodeJWTPayloadClaims(idTok); claims != nil {
					if em, _ := claims["email"].(string); strings.TrimSpace(em) != "" {
						rec.Email = strings.TrimSpace(em)
					}
				}
			}
		}
		rec.AccountUID = strings.ToLower(rec.Email)

	case "antigravity":
		rec.Plan = "Google"
		if raw, err := os.ReadFile(s.antigravityAppStoragePath()); err == nil {
			var doc map[string]any
			if json.Unmarshal(raw, &doc) == nil {
				if v, _ := doc["agy.onboarding.lastLoginUsername"].(string); strings.TrimSpace(v) != "" {
					rec.Email = strings.TrimSpace(v)
					rec.Files["lastLoginUsername"] = []byte(rec.Email)
				}
			}
		}
		var unifiedEmail string
		if b, err := os.ReadFile(filepath.Join(s.antigravityCLIDir(), "antigravity-oauth-token-unified")); err == nil && len(b) > 0 {
			rec.Files["antigravity-oauth-token-unified"] = b
			unifiedEmail = extractAGOAuthEmail(b)
			if unifiedEmail != "" {
				rec.Email = unifiedEmail
			}
		}
		if b, err := os.ReadFile(filepath.Join(s.antigravityCLIDir(), "antigravity-oauth-token")); err == nil && len(b) > 0 {
			legacyEmail := extractAGOAuthEmail(b)
			// 仅当不存在 unified 或邮箱一致时才一并归档旧版 token 文件，避免把两个不同 Google 账号混入同一快照
			if unifiedEmail == "" || legacyEmail == "" || strings.EqualFold(unifiedEmail, legacyEmail) {
				rec.Files["antigravity-oauth-token"] = b
				if rec.Email == "" && legacyEmail != "" {
					rec.Email = legacyEmail
				}
			}
		}
		if b, err := os.ReadFile(s.antigravityCredUserScopePath()); err == nil && len(b) > 0 {
			rec.Files["credential-user-scope"] = b
		}
		if !textutil.IsRunningUnderGoTest() {
			if blob, ok := readGenericWinCredential(officialAGWinCredTarget); ok && len(blob) > 0 {
				rec.WinCredBlob = blob
			}
		}
		if len(rec.Files) == 0 && len(rec.WinCredBlob) == 0 {
			return rec, errors.New("未检测到 Antigravity 官方 Google 登录凭据")
		}
		rec.AccountUID = strings.ToLower(rec.Email)
	}

	if rec.Label == "" {
		if rec.Email != "" {
			rec.Label = rec.Email
		} else {
			rec.Label = strings.ToUpper(pid[:1]) + pid[1:] + " 官方账号"
		}
	}
	return rec, nil
}

func upsertOfficialAccountLocked(v *officialAccountVault, rec officialAccountRecord) officialAccountRecord {
	now := time.Now().Unix()
	if rec.CapturedAt == 0 {
		rec.CapturedAt = now
	}
	for i := range v.Accounts {
		cur := v.Accounts[i]
		if cur.Platform != rec.Platform {
			continue
		}
		sameUID := rec.AccountUID != "" && strings.EqualFold(cur.AccountUID, rec.AccountUID)
		sameEmail := rec.Email != "" && strings.EqualFold(cur.Email, rec.Email)
		if sameUID || sameEmail {
			rec.ID = cur.ID
			if rec.Label == "" {
				rec.Label = cur.Label
			}
			if rec.LastUsedAt == 0 {
				rec.LastUsedAt = cur.LastUsedAt
			}
			if rec.Quota == nil {
				rec.Quota = cloneOfficialQuotaSnapshot(cur.Quota)
			}
			v.Accounts[i] = rec
			return rec
		}
	}
	if rec.ID == "" {
		rec.ID = newOfficialAccountID(rec.Platform)
	}
	v.Accounts = append(v.Accounts, rec)
	return rec
}

func (s *Service) CollectOfficialAccountsPublicState() ([]OfficialAccountPublicView, map[string]OfficialLiveStatus) {
	s.officialAcctMu.Lock()
	v := s.loadOfficialAccountsVaultLocked()
	accts := append([]officialAccountRecord(nil), v.Accounts...)
	s.officialAcctMu.Unlock()

	views := make([]OfficialAccountPublicView, 0, len(accts))
	for _, a := range accts {
		isAct := s.platformMode(a.Platform) == "official" && s.activeOfficialAccountID(a.Platform) == a.ID
		views = append(views, OfficialAccountPublicView{
			ID:         a.ID,
			Platform:   a.Platform,
			Email:      a.Email,
			Label:      a.Label,
			Plan:       a.Plan,
			AccountUID: a.AccountUID,
			CapturedAt: a.CapturedAt,
			LastUsedAt: a.LastUsedAt,
			Active:     isAct,
			Quota:      cloneOfficialQuotaSnapshot(a.Quota),
		})
	}
	sort.SliceStable(views, func(i, j int) bool {
		if views[i].Platform != views[j].Platform {
			return views[i].Platform < views[j].Platform
		}
		if views[i].LastUsedAt != views[j].LastUsedAt {
			return views[i].LastUsedAt > views[j].LastUsedAt
		}
		return views[i].CapturedAt > views[j].CapturedAt
	})

	var dismissed []string
	if s.host != nil && s.host.SettingsSnapshot != nil {
		dismissed = s.host.SettingsSnapshot().DismissedExternalAccounts
	}

	liveMap := make(map[string]OfficialLiveStatus, 4)
	for _, pid := range []string{"antigravity", "codex", "claude", "gemini"} {
		live := s.probeOfficialLiveForPlatform(pid)
		if live.LoggedIn {
			for _, a := range accts {
				if a.Platform != pid {
					continue
				}
				if (live.AccountUID != "" && strings.EqualFold(a.AccountUID, live.AccountUID)) ||
					(live.Email != "" && strings.EqualFold(a.Email, live.Email)) {
					live.Captured = true
					live.CapturedID = a.ID
					break
				}
			}
			if !live.Captured && len(dismissed) > 0 {
				fps := coresettings.OfficialExternalFingerprints(pid, live.AccountUID, live.Email)
				if coresettings.HasAnyDismissedExternal(dismissed, fps...) {
					live.Dismissed = true
				}
			}
		}
		liveMap[pid] = live
	}
	return views, liveMap
}

// ---------- 切号原子写入逻辑 ----------

func (s *Service) applyOfficialAccountSwitch(rec officialAccountRecord, relaunch bool) (string, error) {
	switch rec.Platform {
	case "codex":
		raw, ok := rec.Files["auth.json"]
		if !ok || len(raw) == 0 {
			return "", errors.New("该 Codex 官方账号快照缺少 auth.json")
		}
		// 先无损剥离 config.toml 里的 OHLAO model_provider，再原子写回目标 auth.json
		_ = s.restoreNonAGPlatform("codex")
		authPath := filepath.Join(s.codexHomeDir(), "auth.json")
		if err := fsutil.AtomicWriteFile(authPath, raw, 0o600); err != nil {
			return "", fmt.Errorf("写入 Codex auth.json 失败: %w", err)
		}
		s.setPlatformMode("codex", "official")
		s.setActiveOfficialAccountID("codex", rec.ID)
		return "已切换至 Codex 官方账号 " + textutil.FirstNonEmpty(rec.Email, rec.Label), nil

	case "claude":
		credRaw, ok := rec.Files[".credentials.json"]
		if !ok || len(credRaw) == 0 {
			return "", errors.New("该 Claude 官方账号快照缺少 .credentials.json")
		}
		// 清除 ~/.claude/settings.json 的 OHLAO 代理环境变量
		_ = s.restoreNonAGPlatform("claude")
		if err := fsutil.AtomicWriteFile(s.claudeCredentialsPath(), credRaw, 0o600); err != nil {
			return "", fmt.Errorf("写入 Claude .credentials.json 失败: %w", err)
		}
		if oaRaw, hasOA := rec.Files["oauthAccount.json"]; hasOA && len(oaRaw) > 0 {
			var oaVal any
			if json.Unmarshal(oaRaw, &oaVal) == nil {
				dotPath := s.claudeDotJSONPath()
				dotDoc, err := fsutil.ReadJSONMap(dotPath)
				if err != nil || dotDoc == nil {
					dotDoc = map[string]any{}
				}
				dotDoc["oauthAccount"] = oaVal
				if err := fsutil.WriteJSONMap(dotPath, dotDoc); err != nil {
					return "", fmt.Errorf("更新 ~/.claude.json oauthAccount 失败: %w", err)
				}
			}
		}
		s.setPlatformMode("claude", "official")
		s.setActiveOfficialAccountID("claude", rec.ID)
		return "已切换至 Claude Code 官方账号 " + textutil.FirstNonEmpty(rec.Email, rec.Label), nil

	case "gemini":
		credRaw, ok := rec.Files["oauth_creds.json"]
		if !ok || len(credRaw) == 0 {
			return "", errors.New("该 Gemini 官方账号快照缺少 oauth_creds.json")
		}
		_ = s.restoreNonAGPlatform("gemini")
		if err := fsutil.AtomicWriteFile(s.geminiOAuthCredsPath(), credRaw, 0o600); err != nil {
			return "", fmt.Errorf("写入 Gemini oauth_creds.json 失败: %w", err)
		}
		if gRaw, hasG := rec.Files["google_accounts.json"]; hasG && len(gRaw) > 0 {
			if err := fsutil.AtomicWriteFile(s.geminiGoogleAccountsPath(), gRaw, 0o600); err != nil {
				return "", fmt.Errorf("写入 Gemini google_accounts.json 失败: %w", err)
			}
		}
		// 确保 ~/.gemini/settings.json 认证模式切回 oauth-personal
		gSetPath := filepath.Join(s.homeDir(), ".gemini", "settings.json")
		if m, err := fsutil.ReadJSONMap(gSetPath); err == nil && m != nil {
			sec, _ := m["security"].(map[string]any)
			if sec == nil {
				sec = map[string]any{}
				m["security"] = sec
			}
			auth, _ := sec["auth"].(map[string]any)
			if auth == nil {
				auth = map[string]any{}
				sec["auth"] = auth
			}
			auth["selectedType"] = "oauth-personal"
			_ = fsutil.WriteJSONMap(gSetPath, m)
		}
		s.setPlatformMode("gemini", "official")
		s.setActiveOfficialAccountID("gemini", rec.ID)
		return "已切换至 Gemini CLI 官方账号 " + textutil.FirstNonEmpty(rec.Email, rec.Label), nil

	case "antigravity":
		if dir := s.resolveAGDir(); dir != "" {
			_, _ = s.disableGatewayForOfficial(dir)
		}
		for _, name := range []string{"antigravity-oauth-token", "antigravity-oauth-token-unified"} {
			if b, ok := rec.Files[name]; ok && len(b) > 0 {
				if err := fsutil.AtomicWriteFile(filepath.Join(s.antigravityCLIDir(), name), b, 0o600); err != nil {
					return "", fmt.Errorf("写入 %s 失败: %w", name, err)
				}
			}
		}
		if b, ok := rec.Files["credential-user-scope"]; ok && len(b) > 0 {
			if err := fsutil.AtomicWriteFile(s.antigravityCredUserScopePath(), b, 0o600); err != nil {
				return "", fmt.Errorf("写入 credential-user-scope 失败: %w", err)
			}
		}
		if len(rec.WinCredBlob) > 0 && !textutil.IsRunningUnderGoTest() {
			if err := writeGenericWinCredential(officialAGWinCredTarget, rec.WinCredBlob); err != nil {
				return "", fmt.Errorf("写回 Windows 凭据管理器失败: %w", err)
			}
		}
		if email := strings.TrimSpace(textutil.FirstNonEmpty(rec.Email, string(rec.Files["lastLoginUsername"]))); email != "" {
			stPath := s.antigravityAppStoragePath()
			doc, err := fsutil.ReadJSONMap(stPath)
			if err != nil || doc == nil {
				doc = map[string]any{}
			}
			doc["agy.onboarding.lastLoginUsername"] = email
			_ = fsutil.WriteJSONMap(stPath, doc)
		}
		s.setPlatformMode("antigravity", "official")
		s.setActiveOfficialAccountID("antigravity", rec.ID)
		if relaunch && !textutil.IsRunningUnderGoTest() && os.Getenv("AG_NO_KILL") == "" {
			if dir := s.resolveAGDir(); dir != "" {
				s.launchAGApp(dir, true)
			}
		}
		return "已切换 Antigravity 官方账号凭据（" + textutil.FirstNonEmpty(rec.Email, rec.Label) + "），重启 Antigravity 即可生效", nil
	}
	return "", fmt.Errorf("不支持的平台: %s", rec.Platform)
}

// ---------- HTTP API 处理器 ----------

func (s *Service) HandleOfficialAccountsList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	views, liveMap := s.CollectOfficialAccountsPublicState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"accounts": views,
		"live":     liveMap,
	})
}

func (s *Service) clearDismissedOfficialRecord(rec officialAccountRecord) {
	if s.host == nil || s.host.UpdateSettings == nil {
		return
	}
	fps := coresettings.OfficialExternalFingerprints(rec.Platform, rec.AccountUID, rec.Email)
	if len(fps) == 0 {
		return
	}
	s.host.UpdateSettings(func(cfg *coresettings.Settings) {
		cfg.DismissedExternalAccounts = coresettings.RemoveDismissedExternal(cfg.DismissedExternalAccounts, fps...)
	})
	if s.host.SaveSettings != nil {
		s.host.SaveSettings()
	}
}

// RefreshSingleOfficialAccountQuota refreshes quota for one official account ID silently (used by background poller).
func (s *Service) RefreshSingleOfficialAccountQuota(ctx context.Context, accountID string) (*OfficialQuotaSnapshot, error) {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return nil, errors.New("empty account id")
	}
	s.officialAcctMu.Lock()
	v := s.loadOfficialAccountsVaultLocked()
	var target *officialAccountRecord
	for i := range v.Accounts {
		if v.Accounts[i].ID == id {
			cp := v.Accounts[i]
			target = &cp
			break
		}
	}
	s.officialAcctMu.Unlock()
	if target == nil {
		return nil, errors.New("account not found")
	}
	snap, updatedPlan := s.fetchOfficialQuotaForRecord(ctx, target)
	if snap == nil {
		return nil, errors.New("quota unavailable")
	}
	s.officialAcctMu.Lock()
	v2 := s.loadOfficialAccountsVaultLocked()
	for i := range v2.Accounts {
		if v2.Accounts[i].ID == id {
			v2.Accounts[i].Quota = snap
			if strings.TrimSpace(updatedPlan) != "" {
				v2.Accounts[i].Plan = strings.TrimSpace(updatedPlan)
			}
			if len(target.Files) > 0 {
				if v2.Accounts[i].Files == nil {
					v2.Accounts[i].Files = map[string][]byte{}
				}
				for fk, fv := range target.Files {
					v2.Accounts[i].Files[fk] = fv
				}
			}
			if len(target.WinCredBlob) > 0 {
				v2.Accounts[i].WinCredBlob = target.WinCredBlob
			}
			break
		}
	}
	_ = s.saveOfficialAccountsVaultLocked(v2)
	s.officialAcctMu.Unlock()
	return snap, nil
}

func (s *Service) HandleOfficialAccountsCapture(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Platform string `json:"platform"`
		Label    string `json:"label"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	rec, err := s.captureOfficialAccountSnapshot(req.Platform, req.Label)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.officialAcctMu.Lock()
	v := s.loadOfficialAccountsVaultLocked()
	saved := upsertOfficialAccountLocked(v, rec)
	saveErr := s.saveOfficialAccountsVaultLocked(v)
	s.officialAcctMu.Unlock()
	if saveErr != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": saveErr.Error()})
		return
	}
	s.clearDismissedOfficialRecord(saved)
	views, liveMap := s.CollectOfficialAccountsPublicState()
	s.emitLog("已加密保存 "+saved.Platform+" 官方账号: "+textutil.FirstNonEmpty(saved.Email, saved.Label), "ok")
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

func (s *Service) HandleOfficialAccountsImport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Platform string `json:"platform"`
		Label    string `json:"label"`
		Email    string `json:"email"`
		Payload  string `json:"payload"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, officialAccountsMaxReqBytes)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	pid := normalizeOfficialPlatform(req.Platform)
	if pid != "antigravity" && pid != "codex" && pid != "claude" && pid != "gemini" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "仅支持导入 antigravity / codex / claude / gemini 官方凭证"})
		return
	}
	trimmedPayload := strings.TrimSpace(req.Payload)
	if trimmedPayload == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "凭证内容不能为空"})
		return
	}
	if pid == "antigravity" {
		s.handleImportAntigravityAccounts(w, r, trimmedPayload, strings.TrimSpace(req.Email), strings.TrimSpace(req.Label))
		return
	}
	if pid == "codex" || pid == "claude" || pid == "gemini" {
		s.handleImportClientAccounts(w, r, pid, trimmedPayload, strings.TrimSpace(req.Email), strings.TrimSpace(req.Label))
		return
	}
}

func (s *Service) handleImportClientAccounts(w http.ResponseWriter, r *http.Request, pid, payload, fallbackEmail, fallbackLabel string) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	client := &http.Client{Timeout: officialQuotaHTTPTimeout}

	var rawItems [][]byte
	var rawTokens []string
	if strings.HasPrefix(payload, "[") {
		var arr []json.RawMessage
		if json.Unmarshal([]byte(payload), &arr) != nil || len(arr) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "JSON 数组格式无效或为空"})
			return
		}
		for _, elem := range arr {
			if json.Valid(elem) {
				rawItems = append(rawItems, []byte(elem))
			}
		}
	} else if strings.HasPrefix(payload, "{") {
		if !json.Valid([]byte(payload)) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "凭证 JSON 格式无效"})
			return
		}
		rawItems = append(rawItems, []byte(payload))
	} else {
		for _, line := range strings.Split(strings.ReplaceAll(payload, "\r\n", "\n"), "\n") {
			tok := strings.TrimSpace(line)
			if tok != "" {
				rawTokens = append(rawTokens, tok)
			}
		}
	}

	buildRecordFromJSON := func(idx int, itemRaw []byte) (officialAccountRecord, error) {
		rec := officialAccountRecord{
			Platform:   pid,
			CapturedAt: time.Now().Unix(),
			Files:      map[string][]byte{},
		}
		if idx == 0 {
			rec.Email = fallbackEmail
			rec.Label = fallbackLabel
		}
		var doc map[string]any
		_ = json.Unmarshal(itemRaw, &doc)
		if doc != nil {
			if rec.Email == "" {
				if em, _ := doc["email"].(string); strings.TrimSpace(em) != "" {
					rec.Email = strings.TrimSpace(em)
				}
			}
			if rec.Label == "" {
				if lbl, _ := doc["label"].(string); strings.TrimSpace(lbl) != "" {
					rec.Label = strings.TrimSpace(lbl)
				}
			}
		}
		switch pid {
		case "codex":
			ok, email, plan, uid := extractCodexAuthMeta(itemRaw)
			if ok {
				if rec.Email == "" {
					rec.Email = email
				}
				rec.Plan = plan
				rec.AccountUID = uid
				rec.Files["auth.json"] = itemRaw
				return rec, nil
			}
			// Flat {"refresh_token": "...", "access_token": "..."} compatibility
			rt, _ := doc["refresh_token"].(string)
			at, _ := doc["access_token"].(string)
			if strings.TrimSpace(rt) == "" && strings.TrimSpace(at) == "" {
				return rec, errors.New("导入内容不是有效的 Codex 官方 OAuth auth.json 或 refresh_token")
			}
			idTok, _ := doc["id_token"].(string)
			if strings.TrimSpace(rt) != "" {
				if ref, rerr := s.refreshCodexAccessToken(ctx, client, rt); rerr == nil && ref != nil {
					at = ref.AccessToken
					rt = ref.RefreshToken
					if ref.IDToken != "" {
						idTok = ref.IDToken
					}
				}
			}
			authBytes, _ := json.MarshalIndent(map[string]any{
				"auth_mode": "chatgpt",
				"tokens": map[string]any{
					"access_token":  strings.TrimSpace(at),
					"refresh_token": strings.TrimSpace(rt),
					"id_token":      strings.TrimSpace(idTok),
				},
				"last_refresh": time.Now().UTC().Format(time.RFC3339),
			}, "", "  ")
			_, email2, plan2, uid2 := extractCodexAuthMeta(authBytes)
			rec.Email = textutil.FirstNonEmpty(rec.Email, email2)
			rec.Plan = textutil.FirstNonEmpty(plan2, "ChatGPT")
			rec.AccountUID = textutil.FirstNonEmpty(uid2, strings.ToLower(rec.Email))
			rec.Files["auth.json"] = authBytes
			return rec, nil

		case "claude":
			oauthObj, _ := doc["claudeAiOauth"].(map[string]any)
			if oauthObj != nil {
				if subType, _ := oauthObj["subscriptionType"].(string); strings.TrimSpace(subType) != "" {
					rec.Plan = formatOfficialPlanLabel(subType)
				} else {
					rec.Plan = "Claude"
				}
				rec.Files[".credentials.json"] = itemRaw
				if rec.Email != "" {
					rec.AccountUID = strings.ToLower(rec.Email)
				}
				return rec, nil
			}
			// Flat {"refresh_token": "...", "access_token": "..."} compatibility
			rt, _ := doc["refresh_token"].(string)
			if rt == "" {
				rt, _ = doc["refreshToken"].(string)
			}
			at, _ := doc["access_token"].(string)
			if at == "" {
				at, _ = doc["accessToken"].(string)
			}
			if strings.TrimSpace(rt) == "" && strings.TrimSpace(at) == "" {
				return rec, errors.New("导入内容缺少 claudeAiOauth 或 refresh_token 字段")
			}
			var expiresAtMs int64 = time.Now().Add(time.Hour).UnixMilli()
			var uid string
			if strings.TrimSpace(rt) != "" {
				if ref, rerr := s.refreshClaudeAccessToken(ctx, client, rt); rerr == nil && ref != nil {
					at = ref.AccessToken
					rt = ref.RefreshToken
					expiresAtMs = time.Now().Add(time.Duration(maxInt64(ref.ExpiresIn, 3600)) * time.Second).UnixMilli()
					if ref.Account != nil {
						rec.Email = textutil.FirstNonEmpty(rec.Email, strings.TrimSpace(ref.Account.EmailAddress))
						uid = strings.TrimSpace(ref.Account.UUID)
					}
				}
			}
			credBytes, _ := json.MarshalIndent(map[string]any{
				"claudeAiOauth": map[string]any{
					"accessToken":  strings.TrimSpace(at),
					"refreshToken": strings.TrimSpace(rt),
					"expiresAt":    expiresAtMs,
				},
			}, "", "  ")
			rec.Plan = "Claude"
			rec.AccountUID = textutil.FirstNonEmpty(uid, strings.ToLower(rec.Email))
			rec.Files[".credentials.json"] = credBytes
			if rec.Email != "" || uid != "" {
				if oaRaw, err := json.Marshal(map[string]any{"emailAddress": rec.Email, "accountUuid": uid}); err == nil {
					rec.Files["oauthAccount.json"] = oaRaw
				}
			}
			return rec, nil

		case "gemini":
			accTok, _ := doc["access_token"].(string)
			refTok, _ := doc["refresh_token"].(string)
			idTok, _ := doc["id_token"].(string)
			if strings.TrimSpace(accTok) == "" && strings.TrimSpace(refTok) == "" && strings.TrimSpace(idTok) == "" {
				return rec, errors.New("导入内容缺少 access_token / refresh_token")
			}
			if strings.TrimSpace(refTok) != "" && strings.TrimSpace(accTok) == "" {
				if ref, rerr := s.refreshGeminiAccessToken(ctx, client, refTok); rerr == nil && ref != nil {
					accTok = ref.AccessToken
					refTok = ref.RefreshToken
					if ref.IDToken != "" {
						idTok = ref.IDToken
					}
					doc["access_token"] = accTok
					doc["refresh_token"] = refTok
					if idTok != "" {
						doc["id_token"] = idTok
					}
					doc["expiry_date"] = time.Now().Add(time.Duration(maxInt64(ref.ExpiresIn, 3600)) * time.Second).UnixMilli()
					if updatedRaw, merr := json.MarshalIndent(doc, "", "  "); merr == nil {
						itemRaw = updatedRaw
					}
				}
			}
			rec.Plan = "Google"
			if rec.Email == "" && idTok != "" {
				if claims := decodeJWTPayloadClaims(idTok); claims != nil {
					if em, _ := claims["email"].(string); strings.TrimSpace(em) != "" {
						rec.Email = strings.TrimSpace(em)
					}
				}
			}
			if rec.Email == "" && strings.TrimSpace(accTok) != "" {
				rec.Email = s.fetchGoogleUserEmail(ctx, client, accTok)
			}
			rec.AccountUID = strings.ToLower(rec.Email)
			rec.Files["oauth_creds.json"] = itemRaw
			if rec.Email != "" {
				if gBytes, err := json.Marshal(map[string]any{"active": rec.Email}); err == nil {
					rec.Files["google_accounts.json"] = gBytes
				}
			}
			return rec, nil
		}
		return rec, fmt.Errorf("不支持的平台: %s", pid)
	}

	buildRecordFromToken := func(idx int, tok string) (officialAccountRecord, error) {
		flat, _ := json.Marshal(map[string]any{"refresh_token": tok})
		return buildRecordFromJSON(idx, flat)
	}

	var records []officialAccountRecord
	var firstErr error
	for idx, raw := range rawItems {
		rec, err := buildRecordFromJSON(idx, raw)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		records = append(records, rec)
	}
	for idx, tok := range rawTokens {
		rec, err := buildRecordFromToken(idx, tok)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		records = append(records, rec)
	}
	if len(records) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		msg := "未识别到有效的官方凭证内容"
		if firstErr != nil {
			msg = firstErr.Error()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": msg})
		return
	}

	var firstSaved officialAccountRecord
	savedCount := 0
	for _, rec := range records {
		if rec.Label == "" {
			rec.Label = textutil.FirstNonEmpty(rec.Email, strings.ToUpper(pid[:1])+pid[1:]+" 官方账号")
		}
		s.officialAcctMu.Lock()
		v := s.loadOfficialAccountsVaultLocked()
		saved := upsertOfficialAccountLocked(v, rec)
		saveErr := s.saveOfficialAccountsVaultLocked(v)
		s.officialAcctMu.Unlock()
		if saveErr != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": saveErr.Error()})
			return
		}
		s.clearDismissedOfficialRecord(saved)
		if savedCount == 0 {
			firstSaved = saved
		}
		savedCount++
	}
	views, liveMap := s.CollectOfficialAccountsPublicState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"id":       firstSaved.ID,
		"count":    savedCount,
		"platform": firstSaved.Platform,
		"email":    firstSaved.Email,
		"label":    firstSaved.Label,
		"plan":     firstSaved.Plan,
		"accounts": views,
		"live":     liveMap,
	})
}

func (s *Service) HandleOfficialAccountsLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Platform string `json:"platform"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	pid := normalizeOfficialPlatform(req.Platform)
	if !isSupportedOfficialPlatform(pid) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持该平台的官方账号登录"})
		return
	}

	// 登录新号前先静默备份当前已登录官方账号防丢失
	if liveRec, err := s.captureOfficialAccountSnapshot(pid, ""); err == nil {
		s.officialAcctMu.Lock()
		v := s.loadOfficialAccountsVaultLocked()
		upsertOfficialAccountLocked(v, liveRec)
		_ = s.saveOfficialAccountsVaultLocked(v)
		s.officialAcctMu.Unlock()
	}

	switch pid {
	case "codex":
		exe, err := exec.LookPath("codex")
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"mode":    "app_login",
				"message": "本机未检测到 codex CLI，请在 Codex 桌面端登录官方账号后点击「捕获当前登录入库」，或在下方导入 auth.json",
			})
			return
		}
		if !textutil.IsRunningUnderGoTest() {
			go func() {
				cmd := sysutil.HiddenCmd(exe, "login")
				_ = cmd.Run()
				if newRec, cerr := s.captureOfficialAccountSnapshot("codex", ""); cerr == nil {
					s.officialAcctMu.Lock()
					v := s.loadOfficialAccountsVaultLocked()
					saved := upsertOfficialAccountLocked(v, newRec)
					_ = s.saveOfficialAccountsVaultLocked(v)
					s.officialAcctMu.Unlock()
					s.clearDismissedOfficialRecord(saved)
					s.emitLog("已自动捕获新登录的 Codex 官方账号: "+textutil.FirstNonEmpty(saved.Email, saved.Label), "ok")
				}
			}()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"mode":    "cli_oauth",
			"message": "已自动备份旧账号并拉起 Codex 官方浏览器登录，完成授权后将自动入库",
		})

	case "claude":
		exe, err := exec.LookPath("claude")
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"mode":    "app_login",
				"message": "本机未检测到 claude CLI，请在终端登录 Claude Code 后点击「捕获当前登录入库」，或在下方导入 .credentials.json",
			})
			return
		}
		if !textutil.IsRunningUnderGoTest() {
			go func() {
				cmd := sysutil.HiddenCmd(exe, "auth", "login")
				_ = cmd.Run()
				if newRec, cerr := s.captureOfficialAccountSnapshot("claude", ""); cerr == nil {
					s.officialAcctMu.Lock()
					v := s.loadOfficialAccountsVaultLocked()
					saved := upsertOfficialAccountLocked(v, newRec)
					_ = s.saveOfficialAccountsVaultLocked(v)
					s.officialAcctMu.Unlock()
					s.clearDismissedOfficialRecord(saved)
					s.emitLog("已自动捕获新登录的 Claude Code 官方账号: "+textutil.FirstNonEmpty(saved.Email, saved.Label), "ok")
				}
			}()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"mode":    "cli_oauth",
			"message": "已自动备份旧账号并拉起 Claude Code 官方浏览器登录，完成授权后将自动入库",
		})

	case "gemini":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"mode":    "app_login",
			"message": "已自动备份旧账号；请在终端运行 gemini 完成 Google 官方登录后点击「捕获当前登录入库」，或在下方导入 oauth_creds.json",
		})

	case "antigravity":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"mode":    "app_login",
			"message": "已自动备份当前官方账号；请在 Antigravity 中登录新 Google 账号后点击「捕获当前登录入库」即可一键切号",
		})
	}
}

func (s *Service) HandleOfficialAccountsSwitch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Platform string `json:"platform"`
		ID       string `json:"id"`
		Relaunch bool   `json:"relaunch"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	id := strings.TrimSpace(req.ID)
	pid := normalizeOfficialPlatform(req.Platform)
	s.officialAcctMu.Lock()
	v := s.loadOfficialAccountsVaultLocked()
	idx := -1
	for i := range v.Accounts {
		if v.Accounts[i].ID == id && (pid == "" || v.Accounts[i].Platform == pid) {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.officialAcctMu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应的官方账号记录"})
		return
	}
	target := v.Accounts[idx]
	s.officialAcctMu.Unlock()

	msg, err := s.applyOfficialAccountSwitch(target, req.Relaunch)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}

	s.officialAcctMu.Lock()
	v = s.loadOfficialAccountsVaultLocked()
	for i := range v.Accounts {
		if v.Accounts[i].ID == target.ID {
			v.Accounts[i].LastUsedAt = time.Now().Unix()
			break
		}
	}
	_ = s.saveOfficialAccountsVaultLocked(v)
	s.officialAcctMu.Unlock()

	views, liveMap := s.CollectOfficialAccountsPublicState()
	s.emitLog(msg, "ok")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"id":       target.ID,
		"platform": target.Platform,
		"message":  msg,
		"accounts": views,
		"live":     liveMap,
	})
}

func (s *Service) HandleOfficialAccountsUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		ID    string  `json:"id"`
		Label *string `json:"label"`
		Plan  *string `json:"plan"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	id := strings.TrimSpace(req.ID)
	s.officialAcctMu.Lock()
	v := s.loadOfficialAccountsVaultLocked()
	found := false
	var updatedLabel, updatedPlan string
	for i := range v.Accounts {
		if v.Accounts[i].ID == id {
			if req.Label != nil {
				v.Accounts[i].Label = strings.TrimSpace(*req.Label)
			}
			if req.Plan != nil {
				v.Accounts[i].Plan = strings.TrimSpace(*req.Plan)
			}
			updatedLabel = v.Accounts[i].Label
			updatedPlan = v.Accounts[i].Plan
			found = true
			break
		}
	}
	if !found {
		s.officialAcctMu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应的官方账号记录"})
		return
	}
	err := s.saveOfficialAccountsVaultLocked(v)
	s.officialAcctMu.Unlock()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	views, liveMap := s.CollectOfficialAccountsPublicState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"id":       id,
		"label":    updatedLabel,
		"plan":     updatedPlan,
		"accounts": views,
		"live":     liveMap,
	})
}

func (s *Service) HandleOfficialAccountsDelete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		ID string `json:"id"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	id := strings.TrimSpace(req.ID)
	s.officialAcctMu.Lock()
	v := s.loadOfficialAccountsVaultLocked()
	var removedRec *officialAccountRecord
	kept := make([]officialAccountRecord, 0, len(v.Accounts))
	for _, a := range v.Accounts {
		if a.ID == id {
			cp := a
			removedRec = &cp
			continue
		}
		kept = append(kept, a)
	}
	if removedRec == nil {
		s.officialAcctMu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应的官方账号记录"})
		return
	}
	removedPlatform := removedRec.Platform
	v.Accounts = kept
	err := s.saveOfficialAccountsVaultLocked(v)
	s.officialAcctMu.Unlock()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	// Persist secret-free dismissed fingerprints so deleted external/live accounts stop triggering import banners.
	if fps := coresettings.OfficialExternalFingerprints(removedRec.Platform, removedRec.AccountUID, removedRec.Email); len(fps) > 0 && s.host != nil && s.host.UpdateSettings != nil {
		s.host.UpdateSettings(func(cfg *coresettings.Settings) {
			cfg.DismissedExternalAccounts = coresettings.AppendDismissedExternal(cfg.DismissedExternalAccounts, fps...)
		})
		if s.host.SaveSettings != nil {
			s.host.SaveSettings()
		}
	}
	if s.activeOfficialAccountID(removedPlatform) == id {
		s.setActiveOfficialAccountID(removedPlatform, "")
	}
	views, liveMap := s.CollectOfficialAccountsPublicState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"id":       id,
		"accounts": views,
		"live":     liveMap,
	})
}

// ---------- 四端官方账号实时额度同步引擎（零第三方 client_secret、12s 超时、竞态安全） ----------

const officialQuotaHTTPTimeout = 18 * time.Second

func extractAGOAuthEmail(raw []byte) string {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return ""
	}
	if em, _ := doc["id_token_email"].(string); strings.TrimSpace(em) != "" {
		return strings.TrimSpace(em)
	}
	if em, _ := doc["email"].(string); strings.TrimSpace(em) != "" {
		return strings.TrimSpace(em)
	}
	if tok, _ := doc["token"].(map[string]any); tok != nil {
		if idTok, _ := tok["id_token"].(string); idTok != "" {
			if claims := decodeJWTPayloadClaims(idTok); claims != nil {
				if em, _ := claims["email"].(string); strings.TrimSpace(em) != "" {
					return strings.TrimSpace(em)
				}
			}
		}
	}
	return ""
}

func extractAGOAuthAccessToken(raw []byte) string {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return ""
	}
	if tok, _ := doc["token"].(map[string]any); tok != nil {
		if at, _ := tok["access_token"].(string); strings.TrimSpace(at) != "" {
			return strings.TrimSpace(at)
		}
	}
	if at, _ := doc["access_token"].(string); strings.TrimSpace(at) != "" {
		return strings.TrimSpace(at)
	}
	if at, _ := doc["accessToken"].(string); strings.TrimSpace(at) != "" {
		return strings.TrimSpace(at)
	}
	return ""
}

func clampOfficialPct(v float64) int {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	n := int(math.Round(v))
	if n < 0 {
		return 0
	}
	if n > 100 {
		return 100
	}
	return n
}

func formatOfficialResetLabel(resetAt int64, now time.Time) string {
	if resetAt <= 0 {
		return ""
	}
	diff := time.Unix(resetAt, 0).Sub(now)
	if diff <= 0 {
		return "即将重置"
	}
	totalMins := int(diff.Minutes())
	if totalMins < 1 {
		return "1m 后重置"
	}
	if totalMins < 60 {
		return fmt.Sprintf("%dm 后重置", totalMins)
	}
	hours := totalMins / 60
	mins := totalMins % 60
	if hours < 24 {
		if mins == 0 {
			return fmt.Sprintf("%dh 后重置", hours)
		}
		return fmt.Sprintf("%dh %dm 后重置", hours, mins)
	}
	days := int(math.Ceil(diff.Hours() / 24.0))
	return fmt.Sprintf("%d天 后重置", days)
}

func buildOfficialQuotaSummary(buckets []OfficialQuotaBucket, fallback string) string {
	if len(buckets) == 0 {
		return fallback
	}
	parts := make([]string, 0, len(buckets))
	for i, b := range buckets {
		if i >= 3 {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %d%%", b.Label, b.RemainingPct))
	}
	return strings.Join(parts, " · ")
}

func parseFlexibleResetUnix(v any) int64 {
	switch t := v.(type) {
	case float64:
		if t > 1e12 {
			return int64(t / 1000)
		}
		if t > 0 {
			return int64(t)
		}
	case int64:
		if t > 1e12 {
			return t / 1000
		}
		return t
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return 0
		}
		if ts, err := time.Parse(time.RFC3339, s); err == nil {
			return ts.Unix()
		}
		if ts, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return ts.Unix()
		}
	}
	return 0
}

func (s *Service) refreshActiveOfficialRecordFromDisk(rec officialAccountRecord) officialAccountRecord {
	live := s.probeOfficialLiveForPlatform(rec.Platform)
	if !live.LoggedIn {
		return rec
	}
	sameUID := rec.AccountUID != "" && live.AccountUID != "" && strings.EqualFold(rec.AccountUID, live.AccountUID)
	sameEmail := rec.Email != "" && live.Email != "" && strings.EqualFold(rec.Email, live.Email)
	if !sameUID && !sameEmail {
		return rec
	}
	fresh, err := s.captureOfficialAccountSnapshot(rec.Platform, rec.Label)
	if err != nil {
		return rec
	}
	if len(fresh.Files) > 0 {
		rec.Files = fresh.Files
	}
	if len(fresh.WinCredBlob) > 0 {
		rec.WinCredBlob = fresh.WinCredBlob
	}
	if rec.Email == "" && fresh.Email != "" {
		rec.Email = fresh.Email
	}
	if rec.Plan == "" && fresh.Plan != "" {
		rec.Plan = fresh.Plan
	}
	return rec
}

func (s *Service) fetchOfficialQuotaForRecord(ctx context.Context, rec *officialAccountRecord) (*OfficialQuotaSnapshot, string) {
	now := time.Now()
	client := &http.Client{Timeout: officialQuotaHTTPTimeout}
	switch rec.Platform {
	case "codex":
		return s.fetchCodexOfficialQuota(ctx, client, rec, now)
	case "claude":
		return s.fetchClaudeOfficialQuota(ctx, client, rec, now)
	case "antigravity":
		return s.fetchAntigravityOfficialQuotaWithRefresh(ctx, client, rec, now)
	case "gemini":
		return s.fetchGeminiOfficialQuota(ctx, client, rec, now)
	default:
		return &OfficialQuotaSnapshot{
			Status:    "error",
			Summary:   "暂不支持该平台额度同步",
			FetchedAt: now.Unix(),
			Error:     "不支持的平台",
		}, ""
	}
}

func (s *Service) fetchCodexOfficialQuota(ctx context.Context, client *http.Client, rec *officialAccountRecord, now time.Time) (*OfficialQuotaSnapshot, string) {
	snap := &OfficialQuotaSnapshot{FetchedAt: now.Unix()}
	raw := rec.Files["auth.json"]
	var doc map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &doc) != nil {
		snap.Status = "error"
		snap.Summary = "缺少 Codex 官方凭据"
		snap.Error = "缺少 auth.json"
		return snap, ""
	}
	tokens, _ := doc["tokens"].(map[string]any)
	accessTok, _ := tokens["access_token"].(string)
	refreshTok, _ := tokens["refresh_token"].(string)
	accountID, _ := tokens["account_id"].(string)
	if strings.TrimSpace(accountID) == "" {
		if idTok, _ := tokens["id_token"].(string); idTok != "" {
			if claims := decodeJWTPayloadClaims(idTok); claims != nil {
				if authObj, _ := claims["https://api.openai.com/auth"].(map[string]any); authObj != nil {
					accountID, _ = authObj["chatgpt_account_id"].(string)
				}
			}
		}
	}
	tryRefreshCodex := func() bool {
		if strings.TrimSpace(refreshTok) == "" {
			return false
		}
		ref, rerr := s.refreshCodexAccessToken(ctx, client, refreshTok)
		if rerr != nil || ref == nil || strings.TrimSpace(ref.AccessToken) == "" {
			return false
		}
		accessTok = strings.TrimSpace(ref.AccessToken)
		if strings.TrimSpace(ref.RefreshToken) != "" {
			refreshTok = strings.TrimSpace(ref.RefreshToken)
		}
		if tokens == nil {
			tokens = map[string]any{}
			doc["tokens"] = tokens
		}
		tokens["access_token"] = accessTok
		tokens["refresh_token"] = refreshTok
		if strings.TrimSpace(ref.IDToken) != "" {
			tokens["id_token"] = strings.TrimSpace(ref.IDToken)
		}
		doc["last_refresh"] = time.Now().UTC().Format(time.RFC3339)
		if updatedRaw, merr := json.MarshalIndent(doc, "", "  "); merr == nil {
			if rec.Files == nil {
				rec.Files = map[string][]byte{}
			}
			rec.Files["auth.json"] = updatedRaw
		}
		return true
	}

	if strings.TrimSpace(accessTok) == "" && !tryRefreshCodex() {
		snap.Status = "expired"
		snap.Summary = "令牌已过期，请重新登录捕获"
		snap.Error = "缺少 access_token"
		return snap, ""
	}

	doCodexReq := func() (*http.Response, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.quotaEndpoints().CodexUsageURL, nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessTok))
		req.Header.Set("Accept", "application/json")
		if strings.TrimSpace(accountID) != "" {
			req.Header.Set("ChatGPT-Account-Id", strings.TrimSpace(accountID))
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, nil, err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		return resp, body, nil
	}

	resp, body, err := doCodexReq()
	if err != nil {
		snap.Status = "error"
		snap.Summary = "连接 Codex 官方接口失败"
		snap.Error = textutil.SanitizeErrorSnippet(err.Error())
		return snap, ""
	}
	if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && tryRefreshCodex() {
		if resp2, body2, err2 := doCodexReq(); err2 == nil {
			resp, body = resp2, body2
		}
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		snap.Status = "expired"
		snap.Summary = "登录令牌已过期，请重新登录捕获"
		snap.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return snap, ""
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		snap.Status = "rate_limited"
		snap.Summary = "请求过于频繁，请稍后重试"
		snap.Error = "HTTP 429"
		return snap, ""
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snap.Status = "error"
		snap.Summary = fmt.Sprintf("官方接口返回 HTTP %d", resp.StatusCode)
		snap.Error = textutil.SanitizeErrorSnippet(fmt.Sprintf("HTTP %d", resp.StatusCode))
		return snap, ""
	}

	var parsed struct {
		PlanType  string `json:"plan_type"`
		RateLimit *struct {
			Allowed       *bool `json:"allowed"`
			PrimaryWindow *struct {
				UsedPercent        float64 `json:"used_percent"`
				LimitWindowSeconds int64   `json:"limit_window_seconds"`
				ResetAfterSeconds  int64   `json:"reset_after_seconds"`
				ResetAt            any     `json:"reset_at"`
			} `json:"primary_window"`
			SecondaryWindow *struct {
				UsedPercent        float64 `json:"used_percent"`
				LimitWindowSeconds int64   `json:"limit_window_seconds"`
				ResetAfterSeconds  int64   `json:"reset_after_seconds"`
				ResetAt            any     `json:"reset_at"`
			} `json:"secondary_window"`
		} `json:"rate_limit"`
		Credits *struct {
			HasCredits bool            `json:"has_credits"`
			Balance    json.RawMessage `json:"balance"`
		} `json:"credits"`
		RateLimitResetCredits *struct {
			AvailableCount *int `json:"available_count"`
		} `json:"rate_limit_reset_credits"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		snap.Status = "error"
		snap.Summary = "解析 Codex 额度响应失败"
		snap.Error = textutil.SanitizeErrorSnippet(err.Error())
		return snap, ""
	}
	tier := formatCodexPlanLabel(parsed.PlanType)
	snap.Tier = tier
	var extraParts []string
	if parsed.Credits != nil && parsed.Credits.HasCredits && len(parsed.Credits.Balance) > 0 {
		var balStr string
		if json.Unmarshal(parsed.Credits.Balance, &balStr) != nil {
			balStr = strings.TrimSpace(string(parsed.Credits.Balance))
		}
		if bal, berr := strconv.ParseFloat(strings.TrimSpace(balStr), 64); berr == nil && bal >= 0 && !math.IsNaN(bal) && !math.IsInf(bal, 0) {
			if math.Abs(bal-math.Round(bal)) < 0.005 {
				extraParts = append(extraParts, fmt.Sprintf("积分 %.0f", bal))
			} else {
				extraParts = append(extraParts, fmt.Sprintf("积分 %.2f", bal))
			}
		}
	}
	if parsed.RateLimitResetCredits != nil && parsed.RateLimitResetCredits.AvailableCount != nil && *parsed.RateLimitResetCredits.AvailableCount > 0 {
		extraParts = append(extraParts, fmt.Sprintf("重置券 %d", *parsed.RateLimitResetCredits.AvailableCount))
	}
	if len(extraParts) > 0 {
		snap.ExtraText = strings.Join(extraParts, " · ")
	}
	if parsed.RateLimit != nil && parsed.RateLimit.Allowed != nil && !*parsed.RateLimit.Allowed {
		snap.Status = "error"
		snap.Summary = "账号受限或已停用"
		snap.Error = "账号受限或已停用"
		return snap, tier
	}

	windowLabel := func(secs int64, fallback string) string {
		if secs > 0 && secs <= 21600 {
			return "5h 窗口"
		}
		if secs >= 500000 {
			return "7d 周限"
		}
		return fallback
	}

	buckets := make([]OfficialQuotaBucket, 0, 2)
	if parsed.RateLimit != nil && parsed.RateLimit.PrimaryWindow != nil {
		pw := parsed.RateLimit.PrimaryWindow
		resetAt := parseFlexibleResetUnix(pw.ResetAt)
		if resetAt == 0 && pw.ResetAfterSeconds > 0 {
			resetAt = now.Unix() + pw.ResetAfterSeconds
		}
		buckets = append(buckets, OfficialQuotaBucket{
			Key:          "primary",
			Label:        windowLabel(pw.LimitWindowSeconds, "主窗口"),
			RemainingPct: clampOfficialPct(100 - pw.UsedPercent),
			ResetAt:      resetAt,
			ResetLabel:   formatOfficialResetLabel(resetAt, now),
		})
	}
	if parsed.RateLimit != nil && parsed.RateLimit.SecondaryWindow != nil {
		sw := parsed.RateLimit.SecondaryWindow
		resetAt := parseFlexibleResetUnix(sw.ResetAt)
		if resetAt == 0 && sw.ResetAfterSeconds > 0 {
			resetAt = now.Unix() + sw.ResetAfterSeconds
		}
		buckets = append(buckets, OfficialQuotaBucket{
			Key:          "secondary",
			Label:        windowLabel(sw.LimitWindowSeconds, "副窗口"),
			RemainingPct: clampOfficialPct(100 - sw.UsedPercent),
			ResetAt:      resetAt,
			ResetLabel:   formatOfficialResetLabel(resetAt, now),
		})
	}
	snap.Status = "ok"
	snap.Buckets = buckets
	snap.Summary = buildOfficialQuotaSummary(buckets, "额度正常")
	return snap, tier
}

func (s *Service) fetchClaudeOfficialQuota(ctx context.Context, client *http.Client, rec *officialAccountRecord, now time.Time) (*OfficialQuotaSnapshot, string) {
	snap := &OfficialQuotaSnapshot{FetchedAt: now.Unix()}
	raw := rec.Files[".credentials.json"]
	var doc map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &doc) != nil {
		snap.Status = "error"
		snap.Summary = "缺少 Claude 官方凭据"
		snap.Error = "缺少 .credentials.json"
		return snap, ""
	}
	oauthObj, _ := doc["claudeAiOauth"].(map[string]any)
	accessTok, _ := oauthObj["accessToken"].(string)
	refreshTok, _ := oauthObj["refreshToken"].(string)
	expUnix := parseFlexibleResetUnix(oauthObj["expiresAt"])

	refreshed := false
	tryRefreshClaude := func() bool {
		if refreshed || strings.TrimSpace(refreshTok) == "" {
			return false
		}
		refreshed = true
		ref, rerr := s.refreshClaudeAccessToken(ctx, client, refreshTok)
		if rerr != nil || ref == nil || strings.TrimSpace(ref.AccessToken) == "" {
			return false
		}
		accessTok = strings.TrimSpace(ref.AccessToken)
		if strings.TrimSpace(ref.RefreshToken) != "" {
			refreshTok = strings.TrimSpace(ref.RefreshToken)
		}
		if oauthObj == nil {
			oauthObj = map[string]any{}
			doc["claudeAiOauth"] = oauthObj
		}
		oauthObj["accessToken"] = accessTok
		oauthObj["refreshToken"] = refreshTok
		oauthObj["expiresAt"] = now.Add(time.Duration(maxInt64(ref.ExpiresIn, 3600)) * time.Second).UnixMilli()
		if updatedRaw, merr := json.MarshalIndent(doc, "", "  "); merr == nil {
			if rec.Files == nil {
				rec.Files = map[string][]byte{}
			}
			rec.Files[".credentials.json"] = updatedRaw
		}
		return true
	}

	if strings.TrimSpace(refreshTok) != "" && (strings.TrimSpace(accessTok) == "" || (expUnix > 0 && time.Unix(expUnix, 0).Before(now.Add(2*time.Minute)))) {
		_ = tryRefreshClaude()
	}
	if strings.TrimSpace(accessTok) == "" {
		snap.Status = "expired"
		snap.Summary = "令牌已过期，请点击「重新授权」"
		snap.Error = "缺少 accessToken"
		return snap, ""
	}

	doClaudeReq := func() (*http.Response, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.quotaEndpoints().ClaudeUsageURL, nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessTok))
		req.Header.Set("anthropic-beta", "oauth-2025-04-20")
		req.Header.Set("User-Agent", "claude-code/2.1.0")
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, nil, err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		return resp, body, nil
	}

	resp, body, err := doClaudeReq()
	if err != nil {
		snap.Status = "error"
		snap.Summary = "连接 Claude 官方接口失败"
		snap.Error = textutil.SanitizeErrorSnippet(err.Error())
		return snap, ""
	}
	if resp.StatusCode == http.StatusUnauthorized && tryRefreshClaude() {
		if resp2, body2, err2 := doClaudeReq(); err2 == nil {
			resp, body = resp2, body2
		}
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		snap.Status = "expired"
		snap.Summary = "登录令牌已过期，请重新登录捕获"
		snap.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return snap, ""
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		snap.Status = "rate_limited"
		snap.Summary = "请求过于频繁，请稍后重试"
		snap.Error = "HTTP 429"
		return snap, ""
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snap.Status = "error"
		snap.Summary = fmt.Sprintf("官方接口返回 HTTP %d", resp.StatusCode)
		snap.Error = textutil.SanitizeErrorSnippet(fmt.Sprintf("HTTP %d", resp.StatusCode))
		return snap, ""
	}

	type claudeWin struct {
		Utilization float64  `json:"utilization"`
		ResetsAt    any      `json:"resets_at"`
		IsEnabled   *bool    `json:"is_enabled"`
		UsedCredits *float64 `json:"used_credits"`
		Currency    string   `json:"currency"`
	}
	var parsed struct {
		FiveHour       *claudeWin `json:"five_hour"`
		SevenDay       *claudeWin `json:"seven_day"`
		SevenDaySonnet *claudeWin `json:"seven_day_sonnet"`
		SevenDayOpus   *claudeWin `json:"seven_day_opus"`
		ExtraUsage     *claudeWin `json:"extra_usage"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		snap.Status = "error"
		snap.Summary = "解析 Claude 额度响应失败"
		snap.Error = textutil.SanitizeErrorSnippet(err.Error())
		return snap, ""
	}
	buckets := make([]OfficialQuotaBucket, 0, 5)
	addWin := func(key, label string, w *claudeWin) {
		if w == nil {
			return
		}
		if key == "extra_usage" && (w.IsEnabled == nil || !*w.IsEnabled) {
			return
		}
		resetAt := parseFlexibleResetUnix(w.ResetsAt)
		buckets = append(buckets, OfficialQuotaBucket{
			Key:          key,
			Label:        label,
			RemainingPct: clampOfficialPct(100 - w.Utilization),
			ResetAt:      resetAt,
			ResetLabel:   formatOfficialResetLabel(resetAt, now),
		})
	}
	addWin("five_hour", "5h 窗口", parsed.FiveHour)
	addWin("seven_day", "7d 周限", parsed.SevenDay)
	addWin("seven_day_sonnet", "Sonnet 7d", parsed.SevenDaySonnet)
	addWin("seven_day_opus", "Opus 7d", parsed.SevenDayOpus)
	addWin("extra_usage", "扩展额度", parsed.ExtraUsage)

	if parsed.ExtraUsage != nil && parsed.ExtraUsage.IsEnabled != nil && *parsed.ExtraUsage.IsEnabled && parsed.ExtraUsage.UsedCredits != nil && *parsed.ExtraUsage.UsedCredits > 0 {
		curr := strings.TrimSpace(parsed.ExtraUsage.Currency)
		if curr == "" {
			curr = "USD"
		}
		snap.ExtraText = fmt.Sprintf("超额已用 %.2f %s", *parsed.ExtraUsage.UsedCredits/100.0, curr)
	}

	// Best-effort Claude profile lookup for exact plan tier (Pro / Max 5x / Max 20x / Team)
	detectedTier := ""
	if profURL := strings.TrimSpace(s.quotaEndpoints().ClaudeProfileURL); profURL != "" {
		if preq, perr := http.NewRequestWithContext(ctx, http.MethodGet, profURL, nil); perr == nil {
			preq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessTok))
			preq.Header.Set("anthropic-beta", "oauth-2025-04-20")
			preq.Header.Set("User-Agent", "claude-code/2.1.0")
			preq.Header.Set("Accept", "application/json")
			if presp, perr := client.Do(preq); perr == nil {
				pbody, _ := io.ReadAll(io.LimitReader(presp.Body, 128*1024))
				_ = presp.Body.Close()
				if presp.StatusCode >= 200 && presp.StatusCode < 300 {
					var prof struct {
						Organization struct {
							OrganizationType string `json:"organization_type"`
							RateLimitTier    string `json:"rate_limit_tier"`
						} `json:"organization"`
					}
					if json.Unmarshal(pbody, &prof) == nil {
						detectedTier = formatClaudeProfilePlan(prof.Organization.OrganizationType, prof.Organization.RateLimitTier)
					}
				}
			}
		}
	}

	snap.Status = "ok"
	snap.Tier = textutil.FirstNonEmpty(detectedTier, rec.Plan)
	snap.Buckets = buckets
	snap.Summary = buildOfficialQuotaSummary(buckets, "额度正常")
	return snap, detectedTier
}

func (s *Service) resolveAntigravityQuotaUserAgent() (ua, ideVer string) {
	ideVer = "2.43.1"
	if !textutil.IsRunningUnderGoTest() {
		if d := s.resolveAGDir(); d != "" {
			if v := strings.TrimSpace(s.agVersion(d)); v != "" {
				// 仅保留 x.y.z 格式主版本号
				parts := strings.Split(v, ".")
				if len(parts) >= 3 {
					ideVer = strings.TrimSpace(parts[0]) + "." + strings.TrimSpace(parts[1]) + "." + strings.TrimSpace(parts[2])
				}
			}
		}
	}
	return fmt.Sprintf("antigravity/hub/%s %s/%s", ideVer, runtime.GOOS, runtime.GOARCH), ideVer
}

func postGoogleCloudCodeJSON(ctx context.Context, client *http.Client, urlStr, accessTok, userAgent string, payload any) (int, []byte, error) {
	rawReq, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, urlStr, bytes.NewReader(rawReq))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessTok))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if strings.TrimSpace(userAgent) != "" {
		req.Header.Set("User-Agent", strings.TrimSpace(userAgent))
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return resp.StatusCode, body, nil
}

func classifyGoogleModelFamily(modelID string, includeThirdParty bool) (key, label string) {
	m := strings.ToLower(strings.TrimSpace(modelID))
	if strings.Contains(m, "flash") {
		return "gemini_flash", "Gemini Flash"
	}
	if strings.Contains(m, "gemini") || strings.Contains(m, "pro") {
		return "gemini_pro", "Gemini Pro"
	}
	if includeThirdParty {
		return "claude_3p", "Claude / 3P"
	}
	return "gemini_pro", "Gemini Pro"
}

func aggregateGoogleQuotaBuckets(entries []struct {
	ModelID           string
	RemainingFraction float64
	ResetAt           int64
}, includeThirdParty bool, now time.Time) []OfficialQuotaBucket {
	type agg struct {
		key    string
		label  string
		minPct int
		reset  int64
		has    bool
	}
	order := []string{"gemini_pro", "gemini_flash", "claude_3p"}
	byKey := map[string]*agg{}
	for _, e := range entries {
		k, lbl := classifyGoogleModelFamily(e.ModelID, includeThirdParty)
		pct := clampOfficialPct(e.RemainingFraction * 100.0)
		cur, ok := byKey[k]
		if !ok {
			byKey[k] = &agg{key: k, label: lbl, minPct: pct, reset: e.ResetAt, has: true}
			continue
		}
		if pct < cur.minPct {
			cur.minPct = pct
			if e.ResetAt > 0 {
				cur.reset = e.ResetAt
			}
		} else if cur.reset == 0 && e.ResetAt > 0 {
			cur.reset = e.ResetAt
		}
	}
	out := make([]OfficialQuotaBucket, 0, 3)
	for _, k := range order {
		if a, ok := byKey[k]; ok && a.has {
			out = append(out, OfficialQuotaBucket{
				Key:          a.key,
				Label:        a.label,
				RemainingPct: a.minPct,
				ResetAt:      a.reset,
				ResetLabel:   formatOfficialResetLabel(a.reset, now),
			})
			if len(out) >= 3 {
				break
			}
		}
	}
	return out
}

func mapGoogleTierLabel(id, name string) string {
	low := strings.ToLower(strings.TrimSpace(id))
	switch {
	case strings.HasPrefix(low, "g1-ultra"):
		return "Ultra"
	case strings.HasPrefix(low, "g1-pro"):
		return "Pro"
	case strings.HasPrefix(low, "g1-plus"):
		return "Plus"
	case low == "free-tier":
		return "Free"
	}
	if strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	return strings.TrimSpace(id)
}

func parseGoogleCloudCodeProjectAndTier(body []byte) (project, tier string) {
	var parsed struct {
		Project  any `json:"cloudaicompanionProject"`
		PaidTier *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"paidTier"`
		CurrentTier *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"currentTier"`
	}
	if json.Unmarshal(body, &parsed) != nil {
		return "", ""
	}
	switch p := parsed.Project.(type) {
	case string:
		project = strings.TrimSpace(p)
	case map[string]any:
		if id, _ := p["id"].(string); strings.TrimSpace(id) != "" {
			project = strings.TrimSpace(id)
		}
	}
	if parsed.PaidTier != nil {
		tier = mapGoogleTierLabel(parsed.PaidTier.ID, parsed.PaidTier.Name)
	}
	if tier == "" && parsed.CurrentTier != nil {
		tier = mapGoogleTierLabel(parsed.CurrentTier.ID, parsed.CurrentTier.Name)
	}
	return project, tier
}

var antigravityModelBlacklist = map[string]bool{
	"MODEL_CHAT_20706":                   true,
	"MODEL_CHAT_23310":                   true,
	"MODEL_GOOGLE_GEMINI_2_5_FLASH":      true,
	"MODEL_GOOGLE_GEMINI_2_5_FLASH_LITE": true,
	"MODEL_GOOGLE_GEMINI_2_5_PRO":        true,
	"MODEL_PLACEHOLDER_M19":              true,
	"MODEL_PLACEHOLDER_M9":               true,
	"MODEL_PLACEHOLDER_M12":              true,
}

func parseGoogleQuotaSummary(body []byte, now time.Time) []OfficialQuotaBucket {
	var root map[string]json.RawMessage
	if json.Unmarshal(body, &root) != nil || root == nil {
		return nil
	}
	rawGroups, ok := root["groups"]
	if !ok {
		if wrapped, hasResp := root["response"]; hasResp {
			var inner map[string]json.RawMessage
			if json.Unmarshal(wrapped, &inner) == nil && inner != nil {
				rawGroups, ok = inner["groups"]
			}
		}
	}
	if !ok || len(rawGroups) == 0 {
		return nil
	}
	var groups []struct {
		DisplayName string `json:"displayName"`
		Buckets     []struct {
			BucketID          string   `json:"bucketId"`
			DisplayName       string   `json:"displayName"`
			Window            string   `json:"window"`
			ResetTime         any      `json:"resetTime"`
			RemainingFraction *float64 `json:"remainingFraction"`
		} `json:"buckets"`
	}
	if json.Unmarshal(rawGroups, &groups) != nil || len(groups) == 0 {
		return nil
	}

	// Deterministic 4-bucket priority mapping for canonical Antigravity bucketIds
	canonicalSpec := map[string]struct {
		order int
		label string
	}{
		"gemini-5h":     {order: 0, label: "Gemini 5h"},
		"gemini-weekly": {order: 1, label: "Gemini 周限"},
		"3p-5h":         {order: 2, label: "Claude 5h"},
		"3p-weekly":     {order: 3, label: "Claude 周限"},
	}
	canonical := make([]*OfficialQuotaBucket, 4)
	canonicalCount := 0
	var fallback []OfficialQuotaBucket

	for gIdx, g := range groups {
		gLow := strings.ToLower(strings.TrimSpace(g.DisplayName))
		prefix := strings.TrimSpace(g.DisplayName)
		switch {
		case strings.Contains(gLow, "flash"):
			prefix = "Flash"
		case strings.Contains(gLow, "gemini"):
			prefix = "Gemini"
		case strings.Contains(gLow, "claude") || strings.Contains(gLow, "anthropic") || strings.Contains(gLow, "third") || strings.Contains(gLow, "3p"):
			prefix = "Claude"
		case prefix == "" && len(groups) == 1:
			prefix = "额度"
		case prefix == "":
			prefix = fmt.Sprintf("分组%d", gIdx+1)
		}
		for _, b := range g.Buckets {
			if b.RemainingFraction == nil {
				continue
			}
			resetAt := parseFlexibleResetUnix(b.ResetTime)
			pct := clampOfficialPct((*b.RemainingFraction) * 100.0)
			if spec, isCanon := canonicalSpec[strings.ToLower(strings.TrimSpace(b.BucketID))]; isCanon {
				if canonical[spec.order] == nil {
					canonical[spec.order] = &OfficialQuotaBucket{
						Key:          b.BucketID,
						Label:        spec.label,
						RemainingPct: pct,
						ResetAt:      resetAt,
						ResetLabel:   formatOfficialResetLabel(resetAt, now),
					}
					canonicalCount++
				}
				continue
			}
			winLow := strings.ToLower(strings.TrimSpace(b.Window))
			idLow := strings.ToLower(strings.TrimSpace(b.BucketID))
			winLbl := strings.TrimSpace(b.DisplayName)
			switch {
			case winLow == "5h" || strings.Contains(idLow, "5h"):
				winLbl = "5h"
			case winLow == "weekly" || strings.Contains(idLow, "weekly") || strings.Contains(idLow, "7d"):
				winLbl = "周限"
			case winLbl == "":
				winLbl = textutil.FirstNonEmpty(b.Window, b.BucketID, "配额")
			}
			label := strings.TrimSpace(prefix + " " + winLbl)
			key := textutil.FirstNonEmpty(b.BucketID, fmt.Sprintf("grp_%d_%s", gIdx, winLow))
			fallback = append(fallback, OfficialQuotaBucket{
				Key:          key,
				Label:        label,
				RemainingPct: pct,
				ResetAt:      resetAt,
				ResetLabel:   formatOfficialResetLabel(resetAt, now),
			})
		}
	}

	if canonicalCount > 0 {
		out := make([]OfficialQuotaBucket, 0, canonicalCount+len(fallback))
		for _, item := range canonical {
			if item != nil {
				out = append(out, *item)
			}
		}
		out = append(out, fallback...)
		return out
	}
	return fallback
}

func parseGoogleRetrieveUserQuota(body []byte, includeThirdParty bool, now time.Time) []OfficialQuotaBucket {
	var parsed struct {
		Buckets []struct {
			ModelID           string  `json:"modelId"`
			RemainingFraction float64 `json:"remainingFraction"`
			ResetTime         any     `json:"resetTime"`
		} `json:"buckets"`
	}
	if json.Unmarshal(body, &parsed) != nil || len(parsed.Buckets) == 0 {
		return nil
	}
	entries := make([]struct {
		ModelID           string
		RemainingFraction float64
		ResetAt           int64
	}, 0, len(parsed.Buckets))
	for _, b := range parsed.Buckets {
		entries = append(entries, struct {
			ModelID           string
			RemainingFraction float64
			ResetAt           int64
		}{
			ModelID:           b.ModelID,
			RemainingFraction: b.RemainingFraction,
			ResetAt:           parseFlexibleResetUnix(b.ResetTime),
		})
	}
	return aggregateGoogleQuotaBuckets(entries, includeThirdParty, now)
}

// OfficialAccountRecord is exported for runtime adapter & integration tests.
type OfficialAccountRecord = officialAccountRecord

// FetchAntigravityOfficialQuota queries Antigravity quota for one account record.
func (s *Service) FetchAntigravityOfficialQuota(ctx context.Context, client *http.Client, rec OfficialAccountRecord, now time.Time) (*OfficialQuotaSnapshot, string) {
	cp := rec
	return s.fetchAntigravityOfficialQuotaWithRefresh(ctx, client, &cp, now)
}

func (s *Service) fetchAntigravityOfficialQuotaWithRefresh(ctx context.Context, client *http.Client, rec *officialAccountRecord, now time.Time) (*OfficialQuotaSnapshot, string) {
	snap := &OfficialQuotaSnapshot{FetchedAt: now.Unix()}
	var accessTok, refreshTok string
	var expiry time.Time
	var sourceFileKey string
	var sourceRaw []byte

	// 优先精确匹配与当前账号邮箱一致的 token 文件，避免 unified/legacy 双账号混淆
	pickSource := func(matchEmail bool) {
		for _, name := range []string{"antigravity-oauth-token-unified", "antigravity-oauth-token"} {
			b := rec.Files[name]
			if len(b) == 0 {
				continue
			}
			at, rt, exp, em := extractAGOAuthTokens(b)
			if matchEmail && (strings.TrimSpace(rec.Email) == "" || em == "" || !strings.EqualFold(em, rec.Email)) {
				continue
			}
			if at != "" || rt != "" {
				accessTok, refreshTok, expiry = at, rt, exp
				sourceFileKey, sourceRaw = name, b
				return
			}
		}
	}
	pickSource(true)
	if accessTok == "" && refreshTok == "" {
		pickSource(false)
	}
	if accessTok == "" && refreshTok == "" && len(rec.WinCredBlob) > 0 {
		accessTok, refreshTok, expiry, _ = extractAGOAuthTokens(rec.WinCredBlob)
		sourceRaw = rec.WinCredBlob
	}

	refreshed := false
	var refreshErr error
	tryRefresh := func() bool {
		if refreshed || refreshTok == "" {
			return false
		}
		refreshed = true
		tok, err := s.refreshAntigravityAccessToken(ctx, client, refreshTok)
		if err != nil {
			refreshErr = err
			return false
		}
		accessTok = strings.TrimSpace(tok.AccessToken)
		if strings.TrimSpace(tok.RefreshToken) != "" {
			refreshTok = strings.TrimSpace(tok.RefreshToken)
		}
		if rec.Email == "" {
			if em := s.fetchGoogleUserEmail(ctx, client, accessTok); em != "" {
				rec.Email = em
				rec.AccountUID = strings.ToLower(em)
			}
		}
		updated := updateAGOAuthTokenJSON(sourceRaw, rec.Email, accessTok, refreshTok, tok.IDToken, tok.ExpiresIn)
		if rec.Files == nil {
			rec.Files = map[string][]byte{}
		}
		targetKey := sourceFileKey
		if targetKey == "" {
			targetKey = "antigravity-oauth-token-unified"
		}
		rec.Files[targetKey] = updated
		rec.Files["antigravity-oauth-token-unified"] = updated
		s.syncActiveAntigravityTokenToDisk(rec.Email, updated)
		return true
	}

	// 若 access_token 缺失或已过期/2分钟内过期，先通过 refresh_token 自动续期
	if refreshTok != "" && (accessTok == "" || (!expiry.IsZero() && expiry.Before(now.Add(2*time.Minute)))) {
		_ = tryRefresh()
	}

	if accessTok == "" {
		if errors.Is(refreshErr, errOAuthClientNotConfigured) {
			snap.Status = "error"
			snap.Summary = "未配置 Antigravity OAuth 刷新客户端，请检查发行配置"
			snap.Error = refreshErr.Error()
			return snap, ""
		}
		if refreshErr != nil {
			snap.Status = "expired"
			snap.Summary = "登录令牌已过期，请点击「重新授权」"
			snap.Error = textutil.SanitizeErrorSnippet(refreshErr.Error())
			return snap, ""
		}
		snap.Status = "expired"
		snap.Summary = "缺少 Antigravity OAuth 令牌，请点击「重新授权」"
		snap.Error = "缺少 access_token"
		return snap, ""
	}

	ua, ideVer := s.resolveAntigravityQuotaUserAgent()
	// 优先 daily-cloudcode-pa（支持最新 retrieveUserQuotaSummary 四桶），其次 cloudcode-pa
	bases := make([]string, 0, 2)
	if daily := strings.TrimRight(s.quotaEndpoints().AGDailyCloudCodeURL, "/"); daily != "" {
		bases = append(bases, daily)
	}
	if prod := strings.TrimRight(s.quotaEndpoints().AGProdCloudCodeURL, "/"); prod != "" && (len(bases) == 0 || prod != bases[0]) {
		bases = append(bases, prod)
	}

	callLoadCodeAssist := func() (activeBase, project, tier string, lastCode int, lastErr error) {
		for _, base := range bases {
			code, body, err := postGoogleCloudCodeJSON(ctx, client, base+"/v1internal:loadCodeAssist", accessTok, ua, map[string]any{
				"metadata": map[string]any{
					"ideType":    "ANTIGRAVITY",
					"ideVersion": ideVer,
					"ideName":    "antigravity",
				},
			})
			if err != nil {
				lastErr = err
				continue
			}
			lastCode = code
			if code == http.StatusUnauthorized || code == http.StatusTooManyRequests {
				return "", "", "", code, nil
			}
			if code >= 200 && code < 300 {
				project, tier = parseGoogleCloudCodeProjectAndTier(body)
				return base, project, tier, code, nil
			}
		}
		return "", "", "", lastCode, lastErr
	}

	activeBase, project, tier, lastCode, lastErr := callLoadCodeAssist()
	if (lastCode == http.StatusUnauthorized || lastCode == http.StatusForbidden) && tryRefresh() {
		activeBase, project, tier, lastCode, lastErr = callLoadCodeAssist()
	}
	if lastCode == http.StatusUnauthorized {
		snap.Status = "expired"
		snap.Summary = "登录令牌已过期，请点击「重新授权」"
		if refreshErr != nil {
			snap.Error = textutil.SanitizeErrorSnippet(refreshErr.Error())
		} else {
			snap.Error = "HTTP 401"
		}
		return snap, ""
	}
	if lastCode == http.StatusTooManyRequests {
		snap.Status = "rate_limited"
		snap.Summary = "请求过于频繁，请稍后重试"
		snap.Error = "HTTP 429"
		return snap, ""
	}
	if activeBase == "" {
		snap.Status = "error"
		if lastCode > 0 {
			snap.Summary = fmt.Sprintf("官方接口返回 HTTP %d", lastCode)
			snap.Error = fmt.Sprintf("HTTP %d", lastCode)
		} else if lastErr != nil {
			snap.Summary = "连接 Antigravity 官方接口失败"
			snap.Error = textutil.SanitizeErrorSnippet(lastErr.Error())
		} else {
			snap.Summary = "Antigravity 官方接口不可用"
			snap.Error = "接口不可用"
		}
		return snap, ""
	}

	reqPayload := map[string]any{}
	if project != "" {
		reqPayload["project"] = project
	}
	var buckets []OfficialQuotaBucket

	// 1. 优先拉取 retrieveUserQuotaSummary（同时提供 5h 窗口与 Weekly 周限）
	if sumCode, sumBody, sumErr := postGoogleCloudCodeJSON(ctx, client, activeBase+"/v1internal:retrieveUserQuotaSummary", accessTok, ua, reqPayload); sumErr == nil && sumCode >= 200 && sumCode < 300 {
		buckets = parseGoogleQuotaSummary(sumBody, now)
	}

	// 2. 若未返回分组窗口，则回退 fetchAvailableModels
	if len(buckets) == 0 {
		code, body, err := postGoogleCloudCodeJSON(ctx, client, activeBase+"/v1internal:fetchAvailableModels", accessTok, ua, reqPayload)
		if err == nil {
			if code == http.StatusUnauthorized {
				snap.Status = "expired"
				snap.Summary = "登录令牌已过期，请点击「重新授权」"
				snap.Error = "HTTP 401"
				return snap, tier
			}
			if code == http.StatusTooManyRequests {
				snap.Status = "rate_limited"
				snap.Summary = "请求过于频繁，请稍后重试"
				snap.Error = "HTTP 429"
				return snap, tier
			}
			if code >= 200 && code < 300 {
				var parsed struct {
					Models map[string]struct {
						QuotaInfo *struct {
							RemainingFraction float64 `json:"remainingFraction"`
							ResetTime         any     `json:"resetTime"`
						} `json:"quotaInfo"`
					} `json:"models"`
				}
				if json.Unmarshal(body, &parsed) == nil && len(parsed.Models) > 0 {
					entries := make([]struct {
						ModelID           string
						RemainingFraction float64
						ResetAt           int64
					}, 0, len(parsed.Models))
					for mid, info := range parsed.Models {
						if info.QuotaInfo == nil || antigravityModelBlacklist[mid] {
							continue
						}
						entries = append(entries, struct {
							ModelID           string
							RemainingFraction float64
							ResetAt           int64
						}{
							ModelID:           mid,
							RemainingFraction: info.QuotaInfo.RemainingFraction,
							ResetAt:           parseFlexibleResetUnix(info.QuotaInfo.ResetTime),
						})
					}
					buckets = aggregateGoogleQuotaBuckets(entries, true, now)
				}
			} else if code == http.StatusForbidden {
				lastCode = code
			}
		}
	}

	// 3. 兜底 retrieveUserQuota
	if len(buckets) == 0 {
		code2, body2, err2 := postGoogleCloudCodeJSON(ctx, client, activeBase+"/v1internal:retrieveUserQuota", accessTok, ua, reqPayload)
		if err2 == nil && code2 >= 200 && code2 < 300 {
			buckets = parseGoogleRetrieveUserQuota(body2, true, now)
		} else if err2 == nil && code2 == http.StatusUnauthorized {
			snap.Status = "expired"
			snap.Summary = "登录令牌已过期，请点击「重新授权」"
			snap.Error = "HTTP 401"
			return snap, tier
		} else if err2 == nil && code2 == http.StatusTooManyRequests {
			snap.Status = "rate_limited"
			snap.Summary = "请求过于频繁，请稍后重试"
			snap.Error = "HTTP 429"
			return snap, tier
		} else if err2 == nil && code2 == http.StatusForbidden && lastCode == http.StatusForbidden {
			snap.Status = "error"
			snap.Summary = "账号权限受限或尚未开通配额查询"
			snap.Error = "HTTP 403"
			return snap, tier
		}
	}

	snap.Status = "ok"
	snap.Tier = tier
	snap.Buckets = buckets
	snap.Summary = buildOfficialQuotaSummary(buckets, "额度正常")
	return snap, tier
}

func (s *Service) handleImportAntigravityAccounts(w http.ResponseWriter, r *http.Request, payload, fallbackEmail, fallbackLabel string) {
	type rawImportItem struct {
		Email        string
		Label        string
		AccessToken  string
		RefreshToken string
		IDToken      string
		RawJSON      []byte
	}
	var items []rawImportItem

	extractFromMap := func(m map[string]any, raw []byte) (rawImportItem, bool) {
		at, rt, _, em := extractAGOAuthTokens(raw)
		if em == "" {
			if v, _ := m["email"].(string); strings.TrimSpace(v) != "" {
				em = strings.TrimSpace(v)
			}
		}
		lbl, _ := m["label"].(string)
		if lbl == "" {
			lbl, _ = m["name"].(string)
		}
		idTok, _ := m["id_token"].(string)
		if at == "" && rt == "" {
			return rawImportItem{}, false
		}
		return rawImportItem{
			Email:        strings.TrimSpace(em),
			Label:        strings.TrimSpace(lbl),
			AccessToken:  at,
			RefreshToken: rt,
			IDToken:      strings.TrimSpace(idTok),
			RawJSON:      raw,
		}, true
	}

	if strings.HasPrefix(payload, "[") {
		var arr []json.RawMessage
		if json.Unmarshal([]byte(payload), &arr) != nil || len(arr) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "JSON 数组格式无效或为空"})
			return
		}
		for _, elem := range arr {
			var m map[string]any
			if json.Unmarshal(elem, &m) == nil && m != nil {
				if it, ok := extractFromMap(m, elem); ok {
					items = append(items, it)
				}
			}
		}
	} else if strings.HasPrefix(payload, "{") {
		var m map[string]any
		if json.Unmarshal([]byte(payload), &m) != nil || m == nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "JSON 格式无效"})
			return
		}
		if it, ok := extractFromMap(m, []byte(payload)); ok {
			items = append(items, it)
		}
	} else {
		// 支持直接粘贴单个 refresh_token（每行一个也可批量导入）
		for _, line := range strings.Split(strings.ReplaceAll(payload, "\r\n", "\n"), "\n") {
			tok := strings.TrimSpace(line)
			if tok == "" {
				continue
			}
			if strings.HasPrefix(tok, "1//") {
				items = append(items, rawImportItem{RefreshToken: tok})
			} else if strings.HasPrefix(tok, "ya29.") {
				items = append(items, rawImportItem{AccessToken: tok})
			}
		}
	}

	if len(items) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未识别到有效的 refresh_token（1//...）或 Antigravity 凭证 JSON"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	client := &http.Client{Timeout: officialQuotaHTTPTimeout}

	var savedIDs []string
	var firstSaved officialAccountRecord
	for idx, it := range items {
		em := textutil.FirstNonEmpty(it.Email, func() string {
			if idx == 0 {
				return fallbackEmail
			}
			return ""
		}())
		lbl := textutil.FirstNonEmpty(it.Label, func() string {
			if idx == 0 {
				return fallbackLabel
			}
			return ""
		}())
		at, rt, idTok := it.AccessToken, it.RefreshToken, it.IDToken
		var expIn int64 = 3600
		if rt != "" {
			if ref, rerr := s.refreshAntigravityAccessToken(ctx, client, rt); rerr == nil && ref != nil {
				at = ref.AccessToken
				rt = ref.RefreshToken
				if ref.IDToken != "" {
					idTok = ref.IDToken
				}
				if ref.ExpiresIn > 0 {
					expIn = ref.ExpiresIn
				}
			}
		}
		if em == "" && at != "" {
			em = s.fetchGoogleUserEmail(ctx, client, at)
		}
		unified := updateAGOAuthTokenJSON(it.RawJSON, em, at, rt, idTok, expIn)
		rec := officialAccountRecord{
			Platform:   "antigravity",
			Email:      em,
			Label:      textutil.FirstNonEmpty(lbl, em, "Antigravity 官方账号"),
			Plan:       "Google",
			AccountUID: strings.ToLower(em),
			CapturedAt: time.Now().Unix(),
			Files: map[string][]byte{
				"antigravity-oauth-token-unified": unified,
			},
		}
		if em != "" {
			rec.Files["lastLoginUsername"] = []byte(em)
		}
		if at != "" || rt != "" {
			q, tier := s.fetchAntigravityOfficialQuotaWithRefresh(ctx, client, &rec, time.Now())
			if q != nil {
				rec.Quota = q
			}
			if tier != "" {
				rec.Plan = tier
			}
		}
		s.officialAcctMu.Lock()
		v := s.loadOfficialAccountsVaultLocked()
		saved := upsertOfficialAccountLocked(v, rec)
		saveErr := s.saveOfficialAccountsVaultLocked(v)
		s.officialAcctMu.Unlock()
		if saveErr != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": saveErr.Error()})
			return
		}
		s.clearDismissedOfficialRecord(saved)
		if len(savedIDs) == 0 {
			firstSaved = saved
		}
		savedIDs = append(savedIDs, saved.ID)
	}

	views, liveMap := s.CollectOfficialAccountsPublicState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"id":       firstSaved.ID,
		"count":    len(savedIDs),
		"platform": "antigravity",
		"email":    firstSaved.Email,
		"label":    firstSaved.Label,
		"plan":     firstSaved.Plan,
		"accounts": views,
		"live":     liveMap,
	})
}

func (s *Service) fetchGeminiOfficialQuota(ctx context.Context, client *http.Client, rec *officialAccountRecord, now time.Time) (*OfficialQuotaSnapshot, string) {
	snap := &OfficialQuotaSnapshot{FetchedAt: now.Unix()}
	raw := rec.Files["oauth_creds.json"]
	var doc map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &doc) != nil {
		snap.Status = "error"
		snap.Summary = "缺少 Gemini 官方凭据"
		snap.Error = "缺少 oauth_creds.json"
		return snap, ""
	}
	accessTok, _ := doc["access_token"].(string)
	refreshTok, _ := doc["refresh_token"].(string)
	expUnix := parseFlexibleResetUnix(doc["expiry_date"])

	refreshed := false
	var refreshErr error
	tryRefreshGemini := func() bool {
		if refreshed || strings.TrimSpace(refreshTok) == "" {
			return false
		}
		refreshed = true
		ref, rerr := s.refreshGeminiAccessToken(ctx, client, refreshTok)
		if rerr != nil || ref == nil || strings.TrimSpace(ref.AccessToken) == "" {
			refreshErr = rerr
			return false
		}
		accessTok = strings.TrimSpace(ref.AccessToken)
		if strings.TrimSpace(ref.RefreshToken) != "" {
			refreshTok = strings.TrimSpace(ref.RefreshToken)
		}
		doc["access_token"] = accessTok
		doc["refresh_token"] = refreshTok
		if strings.TrimSpace(ref.IDToken) != "" {
			doc["id_token"] = strings.TrimSpace(ref.IDToken)
		}
		doc["expiry_date"] = now.Add(time.Duration(maxInt64(ref.ExpiresIn, 3600)) * time.Second).UnixMilli()
		if updatedRaw, merr := json.MarshalIndent(doc, "", "  "); merr == nil {
			if rec.Files == nil {
				rec.Files = map[string][]byte{}
			}
			rec.Files["oauth_creds.json"] = updatedRaw
		}
		return true
	}

	if strings.TrimSpace(refreshTok) != "" && (strings.TrimSpace(accessTok) == "" || (expUnix > 0 && time.Unix(expUnix, 0).Before(now.Add(2*time.Minute)))) {
		_ = tryRefreshGemini()
	}
	if strings.TrimSpace(accessTok) == "" {
		if errors.Is(refreshErr, errGeminiOAuthClientNotConfigured) {
			snap.Status = "error"
			snap.Summary = "未配置 Gemini CLI OAuth 刷新客户端，请检查发行配置"
			snap.Error = refreshErr.Error()
			return snap, ""
		}
		snap.Status = "expired"
		snap.Summary = "令牌已过期，请点击「重新授权」"
		if refreshErr != nil {
			snap.Error = textutil.SanitizeErrorSnippet(refreshErr.Error())
		} else {
			snap.Error = "缺少 access_token"
		}
		return snap, ""
	}

	base := strings.TrimRight(s.quotaEndpoints().GeminiCloudCodeURL, "/")
	gemUA := fmt.Sprintf("GeminiCLI/0.1.5 (%s; %s)", runtime.GOOS, runtime.GOARCH)
	code, body, err := postGoogleCloudCodeJSON(ctx, client, base+"/v1internal:loadCodeAssist", accessTok, gemUA, map[string]any{
		"metadata": map[string]any{"ideType": "GEMINI_CLI"},
	})
	if err == nil && code == http.StatusUnauthorized && tryRefreshGemini() {
		code, body, err = postGoogleCloudCodeJSON(ctx, client, base+"/v1internal:loadCodeAssist", accessTok, gemUA, map[string]any{
			"metadata": map[string]any{"ideType": "GEMINI_CLI"},
		})
	}
	if err != nil {
		snap.Status = "error"
		snap.Summary = "连接 Gemini 官方接口失败"
		snap.Error = textutil.SanitizeErrorSnippet(err.Error())
		return snap, ""
	}
	if code == http.StatusUnauthorized {
		snap.Status = "expired"
		snap.Summary = "登录令牌已过期，请重新登录捕获"
		snap.Error = "HTTP 401"
		return snap, ""
	}
	if code == http.StatusForbidden {
		snap.Status = "error"
		snap.Summary = "Gemini 官方接口权限受限"
		snap.Error = "HTTP 403"
		return snap, ""
	}
	if code == http.StatusTooManyRequests {
		snap.Status = "rate_limited"
		snap.Summary = "请求过于频繁，请稍后重试"
		snap.Error = "HTTP 429"
		return snap, ""
	}
	if code < 200 || code >= 300 {
		snap.Status = "error"
		snap.Summary = fmt.Sprintf("官方接口返回 HTTP %d", code)
		snap.Error = fmt.Sprintf("HTTP %d", code)
		return snap, ""
	}

	project, tier := parseGoogleCloudCodeProjectAndTier(body)
	reqPayload := map[string]any{}
	if project != "" {
		reqPayload["project"] = project
	}
	code2, body2, err2 := postGoogleCloudCodeJSON(ctx, client, base+"/v1internal:retrieveUserQuota", accessTok, gemUA, reqPayload)
	if err2 != nil {
		snap.Status = "error"
		snap.Summary = "拉取 Gemini 额度失败"
		snap.Error = textutil.SanitizeErrorSnippet(err2.Error())
		return snap, tier
	}
	if code2 == http.StatusUnauthorized {
		snap.Status = "expired"
		snap.Summary = "登录令牌已过期，请重新登录捕获"
		snap.Error = "HTTP 401"
		return snap, tier
	}
	if code2 == http.StatusForbidden {
		snap.Status = "error"
		snap.Summary = "Gemini 官方接口权限受限"
		snap.Error = "HTTP 403"
		return snap, tier
	}
	if code2 == http.StatusTooManyRequests {
		snap.Status = "rate_limited"
		snap.Summary = "请求过于频繁，请稍后重试"
		snap.Error = "HTTP 429"
		return snap, tier
	}
	if code2 < 200 || code2 >= 300 {
		snap.Status = "error"
		snap.Summary = fmt.Sprintf("官方接口返回 HTTP %d", code2)
		snap.Error = fmt.Sprintf("HTTP %d", code2)
		return snap, tier
	}

	buckets := parseGoogleRetrieveUserQuota(body2, false, now)
	snap.Status = "ok"
	snap.Tier = tier
	snap.Buckets = buckets
	snap.Summary = buildOfficialQuotaSummary(buckets, "额度正常")
	return snap, tier
}

func (s *Service) HandleOfficialAccountsQuota(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		ID       string `json:"id"`
		Platform string `json:"platform"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil && err != io.EOF {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
			return
		}
	}
	targetID := strings.TrimSpace(req.ID)
	targetPlatform := normalizeOfficialPlatform(req.Platform)

	s.officialAcctMu.Lock()
	v := s.loadOfficialAccountsVaultLocked()
	targets := make([]officialAccountRecord, 0, len(v.Accounts))
	for _, a := range v.Accounts {
		if targetID != "" {
			if a.ID == targetID {
				targets = append(targets, a)
				break
			}
			continue
		}
		if targetPlatform != "" && a.Platform != targetPlatform {
			continue
		}
		targets = append(targets, a)
	}
	s.officialAcctMu.Unlock()

	if targetID != "" && len(targets) == 0 {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应的官方账号记录"})
		return
	}

	type quotaResult struct {
		id    string
		rec   officialAccountRecord
		quota *OfficialQuotaSnapshot
		tier  string
	}
	results := make([]quotaResult, len(targets))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, rec := range targets {
		wg.Add(1)
		go func(idx int, r0 officialAccountRecord) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			rFresh := s.refreshActiveOfficialRecordFromDisk(r0)
			ctx, cancel := context.WithTimeout(r.Context(), officialQuotaHTTPTimeout)
			defer cancel()
			q, tier := s.fetchOfficialQuotaForRecord(ctx, &rFresh)
			results[idx] = quotaResult{
				id:    r0.ID,
				rec:   rFresh,
				quota: q,
				tier:  tier,
			}
		}(i, rec)
	}
	wg.Wait()

	synced := 0
	failed := 0
	if len(results) > 0 {
		byID := make(map[string]quotaResult, len(results))
		for _, res := range results {
			byID[res.id] = res
			if res.quota != nil && res.quota.Status == "ok" {
				synced++
			} else {
				failed++
			}
		}
		s.officialAcctMu.Lock()
		v = s.loadOfficialAccountsVaultLocked()
		for i := range v.Accounts {
			if res, ok := byID[v.Accounts[i].ID]; ok {
				if v.Accounts[i].Platform != res.rec.Platform {
					continue
				}
				if strings.TrimSpace(v.Accounts[i].Email) != "" && strings.TrimSpace(res.rec.Email) != "" &&
					!strings.EqualFold(strings.TrimSpace(v.Accounts[i].Email), strings.TrimSpace(res.rec.Email)) {
					continue
				}
				v.Accounts[i].Quota = cloneOfficialQuotaSnapshot(res.quota)
				if res.tier != "" {
					v.Accounts[i].Plan = res.tier
				}
				if len(res.rec.Files) > 0 {
					v.Accounts[i].Files = res.rec.Files
				}
				if len(res.rec.WinCredBlob) > 0 {
					v.Accounts[i].WinCredBlob = res.rec.WinCredBlob
				}
			}
		}
		_ = s.saveOfficialAccountsVaultLocked(v)
		s.officialAcctMu.Unlock()
	}

	views, liveMap := s.CollectOfficialAccountsPublicState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"synced":   synced,
		"failed":   failed,
		"accounts": views,
		"live":     liveMap,
	})
}
