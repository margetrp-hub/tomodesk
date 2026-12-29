package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
)

// ProxyAccountCandidate is an in-memory projection of an encrypted official account
// for use exclusively by the local loopback subscription proxy. Never serialized to UI.
type ProxyAccountCandidate struct {
	ID              string
	Platform        string
	Email           string
	Label           string
	Plan            string
	AccessToken     string
	AccountID       string
	QuotaStatus     string
	MinRemainingPct int
	Active          bool
}

// ListProxyCandidates returns live in-memory token snapshots for the requested platform
// (or all 4 official platforms when platform == "").
func (s *Service) ListProxyCandidates(platform string) []ProxyAccountCandidate {
	wantPlat := normalizeOfficialPlatform(platform)
	s.officialAcctMu.Lock()
	v := s.loadOfficialAccountsVaultLocked()
	activeMap := s.settingsSnapshot().ActiveOfficialAccounts
	out := make([]ProxyAccountCandidate, 0, len(v.Accounts))
	for _, rec := range v.Accounts {
		pid := normalizeOfficialPlatform(rec.Platform)
		if wantPlat != "" && pid != wantPlat {
			continue
		}
		tok, acctID := extractProxyTokens(pid, rec)
		if strings.TrimSpace(tok) == "" {
			continue
		}
		minPct := 100
		qStatus := ""
		if rec.Quota != nil {
			qStatus = rec.Quota.Status
			if len(rec.Quota.Buckets) > 0 {
				minPct = 100
				for _, b := range rec.Quota.Buckets {
					if b.RemainingPct < minPct {
						minPct = b.RemainingPct
					}
				}
			}
		}
		out = append(out, ProxyAccountCandidate{
			ID:              rec.ID,
			Platform:        pid,
			Email:           rec.Email,
			Label:           textutil.FirstNonEmpty(rec.Label, rec.Email, rec.ID),
			Plan:            rec.Plan,
			AccessToken:     tok,
			AccountID:       acctID,
			QuotaStatus:     qStatus,
			MinRemainingPct: minPct,
			Active:          activeMap != nil && activeMap[pid] == rec.ID,
		})
	}
	s.officialAcctMu.Unlock()
	return out
}

func extractProxyTokens(pid string, rec officialAccountRecord) (accessTok, accountID string) {
	switch pid {
	case "claude":
		var doc map[string]any
		if json.Unmarshal(rec.Files[".credentials.json"], &doc) == nil && doc != nil {
			if oa, _ := doc["claudeAiOauth"].(map[string]any); oa != nil {
				accessTok, _ = oa["accessToken"].(string)
			}
		}
	case "codex":
		var doc map[string]any
		if json.Unmarshal(rec.Files["auth.json"], &doc) == nil && doc != nil {
			if toks, _ := doc["tokens"].(map[string]any); toks != nil {
				accessTok, _ = toks["access_token"].(string)
				accountID, _ = toks["account_id"].(string)
			}
			if accessTok == "" {
				accessTok, _ = doc["access_token"].(string)
			}
		}
	case "antigravity":
		for _, k := range []string{"antigravity-oauth-token-unified", "antigravity-oauth-token"} {
			if raw := rec.Files[k]; len(raw) > 0 {
				if at, _, _, _ := extractAGOAuthTokens(raw); at != "" {
					accessTok = at
					break
				}
			}
		}
	case "gemini":
		var doc map[string]any
		if json.Unmarshal(rec.Files["oauth_creds.json"], &doc) == nil && doc != nil {
			accessTok, _ = doc["access_token"].(string)
		}
	}
	return strings.TrimSpace(accessTok), strings.TrimSpace(accountID)
}

// RefreshProxyAccountToken refreshes an official account's OAuth access token via its
// stored refresh_token, persists the updated record to the encrypted vault, and returns the fresh token.
func (s *Service) RefreshProxyAccountToken(ctx context.Context, accountID string) (string, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return "", errors.New("missing account id")
	}
	s.officialAcctMu.Lock()
	v := s.loadOfficialAccountsVaultLocked()
	idx := -1
	for i := range v.Accounts {
		if v.Accounts[i].ID == accountID {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.officialAcctMu.Unlock()
		return "", errors.New("account not found")
	}
	rec := v.Accounts[idx]
	filesCopy := make(map[string][]byte, len(rec.Files))
	for k, val := range rec.Files {
		filesCopy[k] = append([]byte(nil), val...)
	}
	rec.Files = filesCopy
	s.officialAcctMu.Unlock()

	client := &http.Client{Timeout: officialQuotaHTTPTimeout}
	var freshAccess string
	var updatedKey string
	var updatedBytes []byte

	switch normalizeOfficialPlatform(rec.Platform) {
	case "claude":
		var doc map[string]any
		if json.Unmarshal(rec.Files[".credentials.json"], &doc) != nil || doc == nil {
			return "", errors.New("missing claude credentials")
		}
		oa, _ := doc["claudeAiOauth"].(map[string]any)
		rt, _ := oa["refreshToken"].(string)
		ref, err := s.refreshClaudeAccessToken(ctx, client, rt)
		if err != nil {
			return "", err
		}
		freshAccess = strings.TrimSpace(ref.AccessToken)
		oa["accessToken"] = freshAccess
		if strings.TrimSpace(ref.RefreshToken) != "" {
			oa["refreshToken"] = strings.TrimSpace(ref.RefreshToken)
		}
		oa["expiresAt"] = time.Now().Add(time.Duration(maxInt64(ref.ExpiresIn, 3600)) * time.Second).UnixMilli()
		doc["claudeAiOauth"] = oa
		updatedKey = ".credentials.json"
		updatedBytes, _ = json.MarshalIndent(doc, "", "  ")

	case "codex":
		var doc map[string]any
		if json.Unmarshal(rec.Files["auth.json"], &doc) != nil || doc == nil {
			return "", errors.New("missing codex auth.json")
		}
		toks, _ := doc["tokens"].(map[string]any)
		if toks == nil {
			return "", errors.New("missing codex tokens")
		}
		rt, _ := toks["refresh_token"].(string)
		ref, err := s.refreshCodexAccessToken(ctx, client, rt)
		if err != nil {
			return "", err
		}
		freshAccess = strings.TrimSpace(ref.AccessToken)
		toks["access_token"] = freshAccess
		if strings.TrimSpace(ref.RefreshToken) != "" {
			toks["refresh_token"] = strings.TrimSpace(ref.RefreshToken)
		}
		if strings.TrimSpace(ref.IDToken) != "" {
			toks["id_token"] = strings.TrimSpace(ref.IDToken)
		}
		doc["tokens"] = toks
		doc["last_refresh"] = time.Now().UTC().Format(time.RFC3339)
		updatedKey = "auth.json"
		updatedBytes, _ = json.MarshalIndent(doc, "", "  ")

	case "antigravity":
		raw := rec.Files["antigravity-oauth-token-unified"]
		if len(raw) == 0 {
			raw = rec.Files["antigravity-oauth-token"]
		}
		_, rt, _, email := extractAGOAuthTokens(raw)
		ref, err := s.refreshAntigravityAccessToken(ctx, client, rt)
		if err != nil {
			return "", err
		}
		freshAccess = strings.TrimSpace(ref.AccessToken)
		updatedKey = "antigravity-oauth-token-unified"
		updatedBytes = updateAGOAuthTokenJSON(raw, textutil.FirstNonEmpty(email, rec.Email), freshAccess, ref.RefreshToken, ref.IDToken, ref.ExpiresIn)

	case "gemini":
		var doc map[string]any
		if json.Unmarshal(rec.Files["oauth_creds.json"], &doc) != nil || doc == nil {
			return "", errors.New("missing gemini oauth_creds.json")
		}
		rt, _ := doc["refresh_token"].(string)
		ref, err := s.refreshGeminiAccessToken(ctx, client, rt)
		if err != nil {
			return "", err
		}
		freshAccess = strings.TrimSpace(ref.AccessToken)
		doc["access_token"] = freshAccess
		if strings.TrimSpace(ref.RefreshToken) != "" {
			doc["refresh_token"] = strings.TrimSpace(ref.RefreshToken)
		}
		doc["expiry_date"] = time.Now().Add(time.Duration(maxInt64(ref.ExpiresIn, 3600)) * time.Second).UnixMilli()
		updatedKey = "oauth_creds.json"
		updatedBytes, _ = json.MarshalIndent(doc, "", "  ")

	default:
		return "", errors.New("unsupported platform")
	}

	if updatedKey != "" && len(updatedBytes) > 0 {
		s.officialAcctMu.Lock()
		v2 := s.loadOfficialAccountsVaultLocked()
		for i := range v2.Accounts {
			if v2.Accounts[i].ID == accountID {
				if v2.Accounts[i].Files == nil {
					v2.Accounts[i].Files = map[string][]byte{}
				}
				v2.Accounts[i].Files[updatedKey] = updatedBytes
				_ = s.saveOfficialAccountsVaultLocked(v2)
				break
			}
		}
		s.officialAcctMu.Unlock()
	}
	return freshAccess, nil
}
