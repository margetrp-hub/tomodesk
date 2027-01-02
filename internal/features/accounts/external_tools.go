package accounts

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
	"github.com/ohlao/tomodesk/internal/core/textutil"
	"github.com/ohlao/tomodesk/internal/platform/sysutil"
)

// ExternalToolItemView is the secret-free public summary of one discovered external account or API key.
type ExternalToolItemView struct {
	Kind            string `json:"kind"` // "official" | "key"
	Source          string `json:"source"`
	Platform        string `json:"platform"` // antigravity | codex | claude | gemini | opencode
	Label           string `json:"label"`
	Email           string `json:"email,omitempty"`
	Plan            string `json:"plan,omitempty"`
	SiteHost        string `json:"siteHost,omitempty"`
	AlreadyImported bool   `json:"alreadyImported"`
	Dismissed       bool   `json:"dismissed,omitempty"`
}

// ExternalToolSourceView summarizes one detected external tool on this machine.
type ExternalToolSourceView struct {
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	Dir           string                 `json:"dir"`
	OfficialCount int                    `json:"officialCount"`
	KeyCount      int                    `json:"keyCount"`
	NewCount      int                    `json:"newCount"`
	Platforms     map[string]int         `json:"platforms"`
	Items         []ExternalToolItemView `json:"items"`
}

type externalDiscoveredEntry struct {
	Source   string
	Kind     string // "official" | "key"
	Platform string
	Official *officialAccountRecord
	KeyEntry *coresettings.KeyEntry
	SiteHost string
	DedupKey string
}

type cockpitEncryptedEnvelope struct {
	Version    int    `json:"version"`
	Kind       string `json:"kind"`
	Algorithm  string `json:"algorithm"`
	KeyID      string `json:"key_id"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

var (
	tomlBaseURLRe = regexp.MustCompile(`(?m)^\s*base_url\s*=\s*"([^"]+)"`)
	tomlModelRe   = regexp.MustCompile(`(?m)^\s*model\s*=\s*"([^"]+)"`)
)

func decodeFlexibleBase64(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("empty base64")
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawURLEncoding.DecodeString(s)
}

func loadCockpitStorageKeys(dir string) [][]byte {
	var keys [][]byte
	seen := map[string]bool{}
	for _, name := range []string{"secure-account-storage.key", "account-token.key"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		k, err := decodeFlexibleBase64(string(raw))
		if err != nil || (len(k) != 32 && len(k) != 16 && len(k) != 24) {
			continue
		}
		sig := string(k)
		if !seen[sig] {
			seen[sig] = true
			keys = append(keys, k)
		}
	}
	return keys
}

func decryptCockpitJSON(raw []byte, keys [][]byte) ([]byte, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	var env cockpitEncryptedEnvelope
	if json.Unmarshal(trimmed, &env) == nil && env.Ciphertext != "" && env.Nonce != "" {
		if !strings.EqualFold(strings.TrimSpace(env.Algorithm), "AES-256-GCM") && env.Algorithm != "" {
			return nil, false
		}
		nonce, nerr := decodeFlexibleBase64(env.Nonce)
		ct, cerr := decodeFlexibleBase64(env.Ciphertext)
		if nerr != nil || cerr != nil || len(nonce) == 0 || len(ct) < 16 {
			return nil, false
		}
		for _, key := range keys {
			blk, err := aes.NewCipher(key)
			if err != nil {
				continue
			}
			gcm, err := cipher.NewGCMWithNonceSize(blk, len(nonce))
			if err != nil {
				continue
			}
			if pt, err := gcm.Open(nil, nonce, ct, nil); err == nil && len(pt) > 0 {
				return pt, true
			}
		}
		return nil, false
	}
	return trimmed, true
}

func listPlainJSONFiles(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(ents))
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(strings.ToLower(name), ".json") {
			continue
		}
		out = append(out, filepath.Join(dir, name))
	}
	sort.Strings(out)
	return out
}

func hostFromURLString(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if u, err := neturl.Parse(s); err == nil && strings.TrimSpace(u.Host) != "" {
		return strings.ToLower(strings.TrimSpace(u.Host))
	}
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	return strings.ToLower(strings.TrimSpace(s))
}

func normalizeImportBaseURL(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimRight(s, "/")
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(strings.ToLower(s), "http://") && !strings.HasPrefix(strings.ToLower(s), "https://") {
		return ""
	}
	return s
}

func parseFlexibleInt64(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case int64:
		return t
	case json.Number:
		n, _ := t.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n
	default:
		return 0
	}
}

func parseAntigravityToolRecord(raw []byte) (officialAccountRecord, bool) {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return officialAccountRecord{}, false
	}
	tokObj, _ := doc["token"].(map[string]any)
	var at, rt, idTok, email string
	var expIn int64 = 3600
	if tokObj != nil {
		at, _ = tokObj["access_token"].(string)
		rt, _ = tokObj["refresh_token"].(string)
		idTok, _ = tokObj["id_token"].(string)
		email, _ = tokObj["email"].(string)
		if v := parseFlexibleInt64(tokObj["expires_in"]); v > 0 {
			expIn = v
		}
		if expTs := parseFlexibleInt64(tokObj["expiry_timestamp"]); expTs > time.Now().Unix() {
			expIn = expTs - time.Now().Unix()
		}
	}
	if strings.TrimSpace(at) == "" && strings.TrimSpace(rt) == "" {
		at2, rt2, _, em2 := extractAGOAuthTokens(raw)
		at, rt = at2, rt2
		if email == "" {
			email = em2
		}
	}
	at = strings.TrimSpace(at)
	rt = strings.TrimSpace(rt)
	if at == "" && rt == "" {
		return officialAccountRecord{}, false
	}
	if email == "" {
		email, _ = doc["email"].(string)
	}
	email = strings.TrimSpace(email)
	name, _ := doc["name"].(string)
	name = strings.TrimSpace(name)

	plan := "Google"
	if qObj, _ := doc["quota"].(map[string]any); qObj != nil {
		tier, _ := qObj["subscription_tier"].(string)
		tierID, _ := qObj["tier_id"].(string)
		if p := formatOfficialPlanLabel(textutil.FirstNonEmpty(tier, tierID)); p != "" {
			plan = p
		}
	}

	unified := updateAGOAuthTokenJSON(nil, email, at, rt, strings.TrimSpace(idTok), expIn)
	rec := officialAccountRecord{
		Platform:   "antigravity",
		Email:      email,
		Label:      textutil.FirstNonEmpty(name, email, "Antigravity 官方账号"),
		Plan:       plan,
		AccountUID: strings.ToLower(email),
		CapturedAt: time.Now().Unix(),
		Files: map[string][]byte{
			"antigravity-oauth-token-unified": unified,
		},
	}
	if email != "" {
		rec.Files["lastLoginUsername"] = []byte(email)
	}
	return rec, true
}

func parseCockpitCodexEntry(raw []byte) (*externalDiscoveredEntry, bool) {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return nil, false
	}
	authMode, _ := doc["auth_mode"].(string)
	apiKey, _ := doc["openai_api_key"].(string)
	apiKey = strings.TrimSpace(apiKey)

	if strings.EqualFold(strings.TrimSpace(authMode), "apikey") || apiKey != "" {
		if apiKey == "" {
			return nil, false
		}
		baseURL, _ := doc["api_base_url"].(string)
		baseURL = normalizeImportBaseURL(baseURL)
		if baseURL == "" {
			baseURL = "https://api.openai.com"
		}
		acctName, _ := doc["account_name"].(string)
		provName, _ := doc["api_provider_name"].(string)
		email, _ := doc["email"].(string)
		wireAPI, _ := doc["api_wire_api"].(string)
		proto := "responses"
		if strings.Contains(strings.ToLower(wireAPI), "chat") {
			proto = "openai"
		}
		var model string
		if cat, ok := doc["api_model_catalog"].([]any); ok {
			for _, it := range cat {
				if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
					model = strings.TrimSpace(s)
					break
				}
				if m, ok := it.(map[string]any); ok {
					if id, _ := m["id"].(string); strings.TrimSpace(id) != "" {
						model = strings.TrimSpace(id)
						break
					}
				}
			}
		}
		host := hostFromURLString(baseURL)
		label := textutil.FirstNonEmpty(strings.TrimSpace(acctName), strings.TrimSpace(provName), strings.TrimSpace(email), host, "Codex KEY")
		ke := &coresettings.KeyEntry{
			Key:           apiKey,
			Label:         label,
			OwnerPlatform: "codex",
			GroupPlatform: "openai",
			GroupName:     "Codex",
			BaseURL:       baseURL,
			Model:         model,
			Protocol:      proto,
			Note:          "Cockpit Tools 导入",
		}
		return &externalDiscoveredEntry{
			Source:   "cockpit",
			Kind:     "key",
			Platform: "codex",
			KeyEntry: ke,
			SiteHost: host,
			DedupKey: "key|openai|" + strings.ToLower(baseURL) + "|" + apiKey,
		}, true
	}

	tokObj, _ := doc["tokens"].(map[string]any)
	if tokObj == nil {
		return nil, false
	}
	at, _ := tokObj["access_token"].(string)
	rt, _ := tokObj["refresh_token"].(string)
	idTok, _ := tokObj["id_token"].(string)
	at, rt, idTok = strings.TrimSpace(at), strings.TrimSpace(rt), strings.TrimSpace(idTok)
	if at == "" && rt == "" {
		return nil, false
	}
	acctID, _ := doc["account_id"].(string)
	email, _ := doc["email"].(string)
	planType, _ := doc["plan_type"].(string)
	acctName, _ := doc["account_name"].(string)
	tokensMap := map[string]any{
		"access_token":  at,
		"refresh_token": rt,
		"id_token":      idTok,
	}
	if strings.TrimSpace(acctID) != "" {
		tokensMap["account_id"] = strings.TrimSpace(acctID)
	}
	authBytes, _ := json.MarshalIndent(map[string]any{
		"auth_mode":    "chatgpt",
		"tokens":       tokensMap,
		"last_refresh": time.Now().UTC().Format(time.RFC3339),
	}, "", "  ")
	_, parsedEmail, parsedPlan, parsedUID := extractCodexAuthMeta(authBytes)
	finalEmail := textutil.FirstNonEmpty(strings.TrimSpace(email), parsedEmail)
	finalPlan := textutil.FirstNonEmpty(formatCodexPlanLabel(planType), parsedPlan, "ChatGPT")
	finalUID := textutil.FirstNonEmpty(parsedUID, strings.TrimSpace(acctID), strings.ToLower(finalEmail))
	rec := officialAccountRecord{
		Platform:   "codex",
		Email:      finalEmail,
		Label:      textutil.FirstNonEmpty(strings.TrimSpace(acctName), finalEmail, "Codex 官方账号"),
		Plan:       finalPlan,
		AccountUID: finalUID,
		CapturedAt: time.Now().Unix(),
		Files: map[string][]byte{
			"auth.json": authBytes,
		},
	}
	return &externalDiscoveredEntry{
		Source:   "cockpit",
		Kind:     "official",
		Platform: "codex",
		Official: &rec,
		DedupKey: "official|codex|" + strings.ToLower(textutil.FirstNonEmpty(finalEmail, finalUID)),
	}, true
}

func parseCockpitGeminiEntry(raw []byte) (*externalDiscoveredEntry, bool) {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return nil, false
	}
	at, _ := doc["access_token"].(string)
	rt, _ := doc["refresh_token"].(string)
	at, rt = strings.TrimSpace(at), strings.TrimSpace(rt)
	rawCreds, _ := doc["gemini_auth_raw"].(map[string]any)
	if at == "" && rawCreds != nil {
		at, _ = rawCreds["access_token"].(string)
	}
	if rt == "" && rawCreds != nil {
		rt, _ = rawCreds["refresh_token"].(string)
	}
	at, rt = strings.TrimSpace(at), strings.TrimSpace(rt)
	if at == "" && rt == "" {
		return nil, false
	}
	email, _ := doc["email"].(string)
	email = strings.TrimSpace(email)
	name, _ := doc["name"].(string)
	planName, _ := doc["plan_name"].(string)
	tierID, _ := doc["tier_id"].(string)

	credsDoc := map[string]any{
		"access_token":  at,
		"refresh_token": rt,
	}
	if rawCreds != nil {
		for k, v := range rawCreds {
			credsDoc[k] = v
		}
		if at != "" {
			credsDoc["access_token"] = at
		}
		if rt != "" {
			credsDoc["refresh_token"] = rt
		}
	}
	credsBytes, _ := json.MarshalIndent(credsDoc, "", "  ")
	files := map[string][]byte{"oauth_creds.json": credsBytes}
	if email != "" {
		if gb, err := json.Marshal(map[string]any{"active": email}); err == nil {
			files["google_accounts.json"] = gb
		}
	}
	plan := textutil.FirstNonEmpty(formatOfficialPlanLabel(planName), formatOfficialPlanLabel(tierID), "Google")
	rec := officialAccountRecord{
		Platform:   "gemini",
		Email:      email,
		Label:      textutil.FirstNonEmpty(strings.TrimSpace(name), email, "Gemini 官方账号"),
		Plan:       plan,
		AccountUID: strings.ToLower(email),
		CapturedAt: time.Now().Unix(),
		Files:      files,
	}
	return &externalDiscoveredEntry{
		Source:   "cockpit",
		Kind:     "official",
		Platform: "gemini",
		Official: &rec,
		DedupKey: "official|gemini|" + strings.ToLower(textutil.FirstNonEmpty(email, rt)),
	}, true
}

func parseCockpitClaudeEntry(raw []byte) (*externalDiscoveredEntry, bool) {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return nil, false
	}
	email, _ := doc["email"].(string)
	email = strings.TrimSpace(email)
	name, _ := doc["name"].(string)
	planRaw, _ := doc["plan_type"].(string)
	if planRaw == "" {
		planRaw, _ = doc["subscription_type"].(string)
	}
	var credBytes []byte
	if _, ok := doc["claudeAiOauth"].(map[string]any); ok {
		credBytes = raw
	} else {
		at, _ := doc["access_token"].(string)
		if at == "" {
			at, _ = doc["accessToken"].(string)
		}
		rt, _ := doc["refresh_token"].(string)
		if rt == "" {
			rt, _ = doc["refreshToken"].(string)
		}
		at, rt = strings.TrimSpace(at), strings.TrimSpace(rt)
		if at == "" && rt == "" {
			return nil, false
		}
		credBytes, _ = json.MarshalIndent(map[string]any{
			"claudeAiOauth": map[string]any{
				"accessToken":  at,
				"refreshToken": rt,
				"expiresAt":    time.Now().Add(time.Hour).UnixMilli(),
			},
		}, "", "  ")
	}
	files := map[string][]byte{".credentials.json": credBytes}
	if email != "" {
		if oa, err := json.Marshal(map[string]any{"emailAddress": email}); err == nil {
			files["oauthAccount.json"] = oa
		}
	}
	rec := officialAccountRecord{
		Platform:   "claude",
		Email:      email,
		Label:      textutil.FirstNonEmpty(strings.TrimSpace(name), email, "Claude 官方账号"),
		Plan:       textutil.FirstNonEmpty(formatOfficialPlanLabel(planRaw), "Claude"),
		AccountUID: strings.ToLower(email),
		CapturedAt: time.Now().Unix(),
		Files:      files,
	}
	return &externalDiscoveredEntry{
		Source:   "cockpit",
		Kind:     "official",
		Platform: "claude",
		Official: &rec,
		DedupKey: "official|claude|" + strings.ToLower(textutil.FirstNonEmpty(email, string(credBytes[:min(32, len(credBytes))]))),
	}, true
}

func (s *Service) scanCockpitToolsEntries() (string, []externalDiscoveredEntry) {
	home := s.homeDir()
	candidates := []string{
		filepath.Join(home, ".antigravity_cockpit"),
		filepath.Join(home, ".cockpit_tools"),
	}
	var primaryDir string
	seen := map[string]bool{}
	var out []externalDiscoveredEntry

	for _, dir := range candidates {
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			continue
		}
		if primaryDir == "" {
			primaryDir = dir
		}
		keys := loadCockpitStorageKeys(dir)

		for _, fp := range listPlainJSONFiles(filepath.Join(dir, "accounts")) {
			raw, err := os.ReadFile(fp)
			if err != nil {
				continue
			}
			pt, ok := decryptCockpitJSON(raw, keys)
			if !ok {
				continue
			}
			rec, ok := parseAntigravityToolRecord(pt)
			if !ok {
				continue
			}
			dk := "official|antigravity|" + strings.ToLower(textutil.FirstNonEmpty(rec.Email, filepath.Base(fp)))
			if seen[dk] {
				continue
			}
			seen[dk] = true
			recCopy := rec
			out = append(out, externalDiscoveredEntry{
				Source:   "cockpit",
				Kind:     "official",
				Platform: "antigravity",
				Official: &recCopy,
				DedupKey: dk,
			})
		}

		for _, fp := range listPlainJSONFiles(filepath.Join(dir, "codex_accounts")) {
			raw, err := os.ReadFile(fp)
			if err != nil {
				continue
			}
			pt, ok := decryptCockpitJSON(raw, keys)
			if !ok {
				continue
			}
			ent, ok := parseCockpitCodexEntry(pt)
			if !ok || seen[ent.DedupKey] {
				continue
			}
			seen[ent.DedupKey] = true
			out = append(out, *ent)
		}

		for _, fp := range listPlainJSONFiles(filepath.Join(dir, "gemini_accounts")) {
			raw, err := os.ReadFile(fp)
			if err != nil {
				continue
			}
			pt, ok := decryptCockpitJSON(raw, keys)
			if !ok {
				continue
			}
			ent, ok := parseCockpitGeminiEntry(pt)
			if !ok || seen[ent.DedupKey] {
				continue
			}
			seen[ent.DedupKey] = true
			out = append(out, *ent)
		}

		for _, fp := range listPlainJSONFiles(filepath.Join(dir, "claude_accounts")) {
			raw, err := os.ReadFile(fp)
			if err != nil {
				continue
			}
			pt, ok := decryptCockpitJSON(raw, keys)
			if !ok {
				continue
			}
			ent, ok := parseCockpitClaudeEntry(pt)
			if !ok || seen[ent.DedupKey] {
				continue
			}
			seen[ent.DedupKey] = true
			out = append(out, *ent)
		}
	}
	return primaryDir, out
}

func (s *Service) scanAntigravityToolsEntries() (string, []externalDiscoveredEntry) {
	dir := filepath.Join(s.homeDir(), ".antigravity_tools")
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", nil
	}
	seen := map[string]bool{}
	var out []externalDiscoveredEntry
	for _, fp := range listPlainJSONFiles(filepath.Join(dir, "accounts")) {
		raw, err := os.ReadFile(fp)
		if err != nil {
			continue
		}
		rec, ok := parseAntigravityToolRecord(raw)
		if !ok {
			continue
		}
		dk := "official|antigravity|" + strings.ToLower(textutil.FirstNonEmpty(rec.Email, filepath.Base(fp)))
		if seen[dk] {
			continue
		}
		seen[dk] = true
		recCopy := rec
		out = append(out, externalDiscoveredEntry{
			Source:   "antigravity_tools",
			Kind:     "official",
			Platform: "antigravity",
			Official: &recCopy,
			DedupKey: dk,
		})
	}
	return dir, out
}

type ccSwitchProviderRow struct {
	ID             string  `json:"id"`
	AppType        string  `json:"app_type"`
	Name           string  `json:"name"`
	SettingsConfig string  `json:"settings_config"`
	WebsiteURL     string  `json:"website_url"`
	CostMultiplier float64 `json:"cost_multiplier"`
	Notes          string  `json:"notes"`
}

func runSilentOutputWithTimeout(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := sysutil.HiddenCmd(name, args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	select {
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
		return nil, ctx.Err()
	case err := <-done:
		return stdout.Bytes(), err
	}
}

func (s *Service) readCCSwitchProvidersSQLite(dbPath string) []ccSwitchProviderRow {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	// 1. Prefer Node 22+ built-in node:sqlite (readOnly, zero external packages).
	nodeBin := ""
	if s.host != nil && s.host.FindNode != nil {
		nodeBin = strings.TrimSpace(s.host.FindNode())
	}
	if nodeBin == "" {
		if p, err := exec.LookPath("node"); err == nil {
			nodeBin = p
		}
	}
	if nodeBin != "" {
		js := `const { DatabaseSync } = require("node:sqlite");
const db = new DatabaseSync(process.argv[1], { readOnly: true });
const rows = db.prepare("SELECT id, app_type, name, settings_config, COALESCE(website_url,'') AS website_url, COALESCE(cost_multiplier, 0) AS cost_multiplier, COALESCE(notes,'') AS notes FROM providers ORDER BY COALESCE(sort_index, 9999), created_at").all();
db.close();
process.stdout.write(JSON.stringify(rows));`
		if out, err := runSilentOutputWithTimeout(ctx, nodeBin, "--no-warnings", "-e", js, dbPath); err == nil {
			var rows []ccSwitchProviderRow
			if json.Unmarshal(bytes.TrimSpace(out), &rows) == nil && len(rows) > 0 {
				return rows
			}
		}
	}

	// 2. Fallback to Python 3 stdlib sqlite3 (strictly read-only URI).
	pyCode := `import json, sqlite3, sys, urllib.parse
p = sys.argv[1]
uri = "file:" + urllib.parse.quote(p.replace("\\", "/"), safe="/:") + "?mode=ro"
con = sqlite3.connect(uri, uri=True)
con.row_factory = sqlite3.Row
rows = [dict(r) for r in con.execute("SELECT id, app_type, name, settings_config, COALESCE(website_url,'') AS website_url, COALESCE(cost_multiplier, 0) AS cost_multiplier, COALESCE(notes,'') AS notes FROM providers ORDER BY COALESCE(sort_index, 9999), created_at").fetchall()]
con.close()
sys.stdout.write(json.dumps(rows, ensure_ascii=False))`
	for _, py := range []string{"python3", "python"} {
		if pyBin, err := exec.LookPath(py); err == nil {
			if out, err := runSilentOutputWithTimeout(ctx, pyBin, "-c", pyCode, dbPath); err == nil {
				var rows []ccSwitchProviderRow
				if json.Unmarshal(bytes.TrimSpace(out), &rows) == nil && len(rows) > 0 {
					return rows
				}
			}
		}
	}
	return nil
}

func parseCCSwitchProviderRow(row ccSwitchProviderRow) (*externalDiscoveredEntry, bool) {
	if strings.TrimSpace(row.SettingsConfig) == "" {
		return nil, false
	}
	var cfg map[string]any
	if json.Unmarshal([]byte(row.SettingsConfig), &cfg) != nil || cfg == nil {
		return nil, false
	}
	app := strings.ToLower(strings.TrimSpace(row.AppType))
	var platform, groupPlat, proto, apiKey, baseURL, model string
	var slots map[string]string

	switch app {
	case "claude", "claude-desktop":
		platform = "claude"
		groupPlat = "anthropic"
		proto = "anthropic"
		envMap, _ := cfg["env"].(map[string]any)
		if envMap != nil {
			apiKey = textutil.FirstNonEmpty(strVal(envMap["ANTHROPIC_AUTH_TOKEN"]), strVal(envMap["ANTHROPIC_API_KEY"]))
			baseURL = normalizeImportBaseURL(strVal(envMap["ANTHROPIC_BASE_URL"]))
			model = textutil.FirstNonEmpty(strVal(envMap["ANTHROPIC_MODEL"]), strVal(envMap["ANTHROPIC_DEFAULT_SONNET_MODEL"]))
			clSlots := map[string]string{
				"opus":      strVal(envMap["ANTHROPIC_DEFAULT_OPUS_MODEL"]),
				"sonnet":    strVal(envMap["ANTHROPIC_DEFAULT_SONNET_MODEL"]),
				"haiku":     strVal(envMap["ANTHROPIC_DEFAULT_HAIKU_MODEL"]),
				"smallFast": strVal(envMap["ANTHROPIC_SMALL_FAST_MODEL"]),
			}
			slots = coresettings.CloneClaudeSlots(clSlots)
		}
		if baseURL == "" {
			baseURL = normalizeImportBaseURL(row.WebsiteURL)
		}

	case "codex":
		platform = "codex"
		groupPlat = "openai"
		proto = "responses"
		if authMap, _ := cfg["auth"].(map[string]any); authMap != nil {
			apiKey = strVal(authMap["OPENAI_API_KEY"])
		}
		tomlStr := strVal(cfg["config"])
		if m := tomlBaseURLRe.FindStringSubmatch(tomlStr); len(m) >= 2 {
			baseURL = normalizeImportBaseURL(m[1])
		}
		if m := tomlModelRe.FindStringSubmatch(tomlStr); len(m) >= 2 {
			model = strings.TrimSpace(m[1])
		}
		if baseURL == "" {
			baseURL = normalizeImportBaseURL(row.WebsiteURL)
		}

	case "gemini":
		platform = "gemini"
		groupPlat = "gemini"
		proto = "gemini"
		if envMap, _ := cfg["env"].(map[string]any); envMap != nil {
			apiKey = textutil.FirstNonEmpty(strVal(envMap["GEMINI_API_KEY"]), strVal(envMap["GOOGLE_API_KEY"]))
			baseURL = normalizeImportBaseURL(textutil.FirstNonEmpty(strVal(envMap["GOOGLE_GEMINI_BASE_URL"]), strVal(envMap["GEMINI_BASE_URL"])))
			model = strVal(envMap["GEMINI_MODEL"])
		}
		if baseURL == "" {
			baseURL = normalizeImportBaseURL(row.WebsiteURL)
		}

	case "opencode":
		platform = "opencode"
		npmPkg := strings.ToLower(strVal(cfg["npm"]))
		if strings.Contains(npmPkg, "anthropic") {
			groupPlat = "anthropic"
			proto = "anthropic"
		} else {
			groupPlat = "openai"
			proto = "openai"
		}
		if optMap, _ := cfg["options"].(map[string]any); optMap != nil {
			apiKey = strVal(optMap["apiKey"])
			baseURL = normalizeImportBaseURL(strVal(optMap["baseURL"]))
		}
		if modelsMap, _ := cfg["models"].(map[string]any); modelsMap != nil {
			keys := make([]string, 0, len(modelsMap))
			for mk := range modelsMap {
				keys = append(keys, mk)
			}
			sort.Strings(keys)
			if len(keys) > 0 {
				model = keys[0]
			}
		}
	default:
		return nil, false
	}

	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" || strings.HasPrefix(apiKey, "${") || strings.EqualFold(apiKey, "placeholder") {
		return nil, false
	}
	host := hostFromURLString(baseURL)
	label := textutil.FirstNonEmpty(strings.TrimSpace(row.Name), host, strings.ToUpper(platform)+" KEY")
	ke := &coresettings.KeyEntry{
		Key:               apiKey,
		Label:             label,
		OwnerPlatform:     strings.ToLower(strings.TrimSpace(platform)),
		GroupPlatform:     groupPlat,
		GroupName:         strings.TrimSpace(row.Name),
		BaseURL:           baseURL,
		Model:             model,
		Protocol:          proto,
		ClaudeSlots:       slots,
		Note:              textutil.FirstNonEmpty(strings.TrimSpace(row.Notes), "CC-Switch 导入"),
		NominalMultiplier: row.CostMultiplier,
	}
	return &externalDiscoveredEntry{
		Source:   "cc_switch",
		Kind:     "key",
		Platform: platform,
		KeyEntry: ke,
		SiteHost: host,
		DedupKey: "key|" + groupPlat + "|" + strings.ToLower(baseURL) + "|" + apiKey,
	}, true
}

func strVal(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func (s *Service) scanCCSwitchEntries() (string, []externalDiscoveredEntry) {
	dir := filepath.Join(s.homeDir(), ".cc-switch")
	dbPath := filepath.Join(dir, "cc-switch.db")
	st, err := os.Stat(dbPath)
	if err != nil || st.IsDir() {
		return "", nil
	}
	rows := s.readCCSwitchProvidersSQLite(dbPath)
	if len(rows) == 0 {
		return dir, nil
	}
	seen := map[string]bool{}
	var out []externalDiscoveredEntry
	for _, r := range rows {
		ent, ok := parseCCSwitchProviderRow(r)
		if !ok || seen[ent.DedupKey] {
			continue
		}
		seen[ent.DedupKey] = true
		out = append(out, *ent)
	}
	return dir, out
}

func (s *Service) collectExternalToolsDiscovery() ([]ExternalToolSourceView, []externalDiscoveredEntry, int) {
	// Snapshot existing vault accounts & API keys so we accurately mark alreadyImported.
	s.officialAcctMu.Lock()
	vault := s.loadOfficialAccountsVaultLocked()
	existingOfficial := make([]officialAccountRecord, len(vault.Accounts))
	copy(existingOfficial, vault.Accounts)
	s.officialAcctMu.Unlock()

	var existingKeys []coresettings.KeyEntry
	var dismissed []string
	if s.host != nil && s.host.SettingsSnapshot != nil {
		snap := s.host.SettingsSnapshot()
		existingKeys = snap.Keys
		dismissed = snap.DismissedExternalAccounts
	}

	isOfficialDismissed := func(rec *officialAccountRecord) bool {
		if rec == nil || len(dismissed) == 0 {
			return false
		}
		return coresettings.HasAnyDismissedExternal(
			dismissed,
			coresettings.OfficialExternalFingerprints(rec.Platform, rec.AccountUID, rec.Email)...,
		)
	}

	isKeyDismissed := func(ke *coresettings.KeyEntry) bool {
		if ke == nil || len(dismissed) == 0 {
			return false
		}
		return coresettings.HasAnyDismissedExternal(
			dismissed,
			coresettings.KeyExternalFingerprints(ke.Key, ke.BaseURL)...,
		)
	}

	isOfficialPresent := func(rec *officialAccountRecord) bool {
		if rec == nil {
			return false
		}
		for _, cur := range existingOfficial {
			if cur.Platform != rec.Platform {
				continue
			}
			if rec.AccountUID != "" && strings.EqualFold(cur.AccountUID, rec.AccountUID) {
				return true
			}
			if rec.Email != "" && strings.EqualFold(cur.Email, rec.Email) {
				return true
			}
		}
		return false
	}

	isKeyPresent := func(ke *coresettings.KeyEntry) bool {
		if ke == nil {
			return false
		}
		normBase := strings.ToLower(strings.TrimRight(strings.TrimSpace(ke.BaseURL), "/"))
		for _, cur := range existingKeys {
			if strings.TrimSpace(cur.Key) != strings.TrimSpace(ke.Key) {
				continue
			}
			curBase := strings.ToLower(strings.TrimRight(strings.TrimSpace(cur.BaseURL), "/"))
			if curBase == normBase || strings.EqualFold(strings.TrimSpace(cur.GroupPlatform), strings.TrimSpace(ke.GroupPlatform)) {
				return true
			}
		}
		return false
	}

	type rawSource struct {
		id      string
		name    string
		dir     string
		entries []externalDiscoveredEntry
	}
	cockpitDir, cockpitEntries := s.scanCockpitToolsEntries()
	agToolsDir, agToolsEntries := s.scanAntigravityToolsEntries()
	ccSwitchDir, ccSwitchEntries := s.scanCCSwitchEntries()

	// Deduplicate Antigravity Tools entries already seen in Cockpit Tools.
	globalSeen := map[string]bool{}
	for _, e := range cockpitEntries {
		globalSeen[e.DedupKey] = true
	}
	filteredAGTools := make([]externalDiscoveredEntry, 0, len(agToolsEntries))
	for _, e := range agToolsEntries {
		if !globalSeen[e.DedupKey] {
			globalSeen[e.DedupKey] = true
			filteredAGTools = append(filteredAGTools, e)
		}
	}

	rawSources := []rawSource{
		{id: "cockpit", name: "Cockpit Tools", dir: cockpitDir, entries: cockpitEntries},
		{id: "antigravity_tools", name: "Antigravity Tools", dir: agToolsDir, entries: filteredAGTools},
		{id: "cc_switch", name: "CC-Switch", dir: ccSwitchDir, entries: ccSwitchEntries},
	}

	var sources []ExternalToolSourceView
	var allEntries []externalDiscoveredEntry
	totalNew := 0

	for _, rs := range rawSources {
		if rs.dir == "" || len(rs.entries) == 0 {
			continue
		}
		sv := ExternalToolSourceView{
			ID:        rs.id,
			Name:      rs.name,
			Dir:       rs.dir,
			Platforms: map[string]int{},
			Items:     make([]ExternalToolItemView, 0, len(rs.entries)),
		}
		for _, e := range rs.entries {
			allEntries = append(allEntries, e)
			sv.Platforms[e.Platform]++
			var already bool
			var isDismissed bool
			item := ExternalToolItemView{
				Kind:     e.Kind,
				Source:   rs.id,
				Platform: e.Platform,
				SiteHost: e.SiteHost,
			}
			if e.Kind == "official" && e.Official != nil {
				sv.OfficialCount++
				already = isOfficialPresent(e.Official)
				if !already {
					isDismissed = isOfficialDismissed(e.Official)
				}
				item.Label = e.Official.Label
				item.Email = e.Official.Email
				item.Plan = e.Official.Plan
			} else if e.Kind == "key" && e.KeyEntry != nil {
				sv.KeyCount++
				already = isKeyPresent(e.KeyEntry)
				if !already {
					isDismissed = isKeyDismissed(e.KeyEntry)
				}
				item.Label = e.KeyEntry.Label
			}
			item.AlreadyImported = already
			item.Dismissed = isDismissed
			if !already && !isDismissed {
				sv.NewCount++
				totalNew++
			}
			sv.Items = append(sv.Items, item)
		}
		sources = append(sources, sv)
	}
	return sources, allEntries, totalNew
}

// HandleExternalToolsScan handles GET /api/accounts/external-tools (read-only metadata scan, zero secrets).
func (s *Service) HandleExternalToolsScan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	sources, allEntries, totalNew := s.collectExternalToolsDiscovery()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"sources":    sources,
		"totalFound": len(allEntries),
		"totalNew":   totalNew,
	})
}

// HandleExternalToolsImport handles POST /api/accounts/external-tools/import.
func (s *Service) HandleExternalToolsImport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Sources          []string `json:"sources"`
		Platform         string   `json:"platform"`
		IncludeDismissed bool     `json:"includeDismissed"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req)
	}
	srcFilter := map[string]bool{}
	for _, id := range req.Sources {
		if v := strings.ToLower(strings.TrimSpace(id)); v != "" {
			srcFilter[v] = true
		}
	}
	platFilter := strings.ToLower(strings.TrimSpace(req.Platform))

	var dismissed []string
	if s.host != nil && s.host.SettingsSnapshot != nil {
		dismissed = s.host.SettingsSnapshot().DismissedExternalAccounts
	}

	_, entries, _ := s.collectExternalToolsDiscovery()
	importedOfficial := 0
	importedKeys := 0
	skipped := 0

	var newOfficials []officialAccountRecord
	var newKeys []coresettings.KeyEntry
	for _, e := range entries {
		if len(srcFilter) > 0 && !srcFilter[e.Source] {
			continue
		}
		if platFilter != "" && !strings.EqualFold(e.Platform, platFilter) {
			continue
		}
		if e.Kind == "official" && e.Official != nil {
			if !req.IncludeDismissed && len(dismissed) > 0 {
				fps := coresettings.OfficialExternalFingerprints(e.Official.Platform, e.Official.AccountUID, e.Official.Email)
				if coresettings.HasAnyDismissedExternal(dismissed, fps...) {
					skipped++
					continue
				}
			}
			newOfficials = append(newOfficials, *e.Official)
		} else if e.Kind == "key" && e.KeyEntry != nil {
			if !req.IncludeDismissed && len(dismissed) > 0 {
				fps := coresettings.KeyExternalFingerprints(e.KeyEntry.Key, e.KeyEntry.BaseURL)
				if coresettings.HasAnyDismissedExternal(dismissed, fps...) {
					skipped++
					continue
				}
			}
			newKeys = append(newKeys, *e.KeyEntry)
		}
	}

	if len(newOfficials) > 0 {
		s.officialAcctMu.Lock()
		vault := s.loadOfficialAccountsVaultLocked()
		dirty := false
		for _, rec := range newOfficials {
			existsAlready := false
			for _, cur := range vault.Accounts {
				if cur.Platform != rec.Platform {
					continue
				}
				if (rec.AccountUID != "" && strings.EqualFold(cur.AccountUID, rec.AccountUID)) ||
					(rec.Email != "" && strings.EqualFold(cur.Email, rec.Email)) {
					existsAlready = true
					break
				}
			}
			if existsAlready {
				skipped++
				continue
			}
			upsertOfficialAccountLocked(vault, rec)
			importedOfficial++
			dirty = true
		}
		var saveErr error
		if dirty {
			saveErr = s.saveOfficialAccountsVaultLocked(vault)
		}
		s.officialAcctMu.Unlock()
		if saveErr != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": saveErr.Error()})
			return
		}
	}

	if len(newKeys) > 0 && s.host != nil && s.host.UpdateSettings != nil {
		s.host.UpdateSettings(func(cfg *coresettings.Settings) {
			baseTs := time.Now().UnixNano()
			for idx, ke := range newKeys {
				normBase := strings.ToLower(strings.TrimRight(strings.TrimSpace(ke.BaseURL), "/"))
				dup := false
				for _, cur := range cfg.Keys {
					if strings.TrimSpace(cur.Key) != strings.TrimSpace(ke.Key) {
						continue
					}
					curBase := strings.ToLower(strings.TrimRight(strings.TrimSpace(cur.BaseURL), "/"))
					if curBase == normBase || strings.EqualFold(strings.TrimSpace(cur.GroupPlatform), strings.TrimSpace(ke.GroupPlatform)) {
						dup = true
						break
					}
				}
				if dup {
					skipped++
					continue
				}
				ke.ID = fmt.Sprintf("imp_%d_%d", baseTs, idx)
				cfg.Keys = append(cfg.Keys, ke)
				if ke.BaseURL != "" && !s.isOfficialSiteURL(ke.BaseURL) {
					hasSite := false
					for _, cs := range cfg.CustomSites {
						if strings.EqualFold(strings.TrimRight(cs, "/"), strings.TrimRight(ke.BaseURL, "/")) {
							hasSite = true
							break
						}
					}
					if !hasSite {
						cfg.CustomSites = append(cfg.CustomSites, ke.BaseURL)
					}
				}
				importedKeys++
			}
		})
		if importedKeys > 0 && s.host.SaveSettings != nil {
			s.host.SaveSettings()
		}
	}

	if importedOfficial > 0 && req.IncludeDismissed && s.host != nil && s.host.UpdateSettings != nil {
		var clearFps []string
		for _, rec := range newOfficials {
			clearFps = append(clearFps, coresettings.OfficialExternalFingerprints(rec.Platform, rec.AccountUID, rec.Email)...)
		}
		if len(clearFps) > 0 {
			s.host.UpdateSettings(func(cfg *coresettings.Settings) {
				cfg.DismissedExternalAccounts = coresettings.RemoveDismissedExternal(cfg.DismissedExternalAccounts, clearFps...)
			})
			if s.host.SaveSettings != nil {
				s.host.SaveSettings()
			}
		}
	}

	views, liveMap := s.CollectOfficialAccountsPublicState()
	sourcesAfter, _, totalNewAfter := s.collectExternalToolsDiscovery()
	if importedOfficial+importedKeys > 0 {
		s.emitLog(fmt.Sprintf("已从本机旧工具导入 %d 个官方账号、%d 个 API KEY", importedOfficial, importedKeys), "ok")
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":               true,
		"importedOfficial": importedOfficial,
		"importedKeys":     importedKeys,
		"skipped":          skipped,
		"accounts":         views,
		"live":             liveMap,
		"sources":          sourcesAfter,
		"totalNew":         totalNewAfter,
	})
}

// HandleExternalToolsDismiss handles POST /api/accounts/external-tools/dismiss.
// Persists secret-free fingerprints for currently discovered external items so they stop showing reminder banners.
func (s *Service) HandleExternalToolsDismiss(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Sources  []string `json:"sources"`
		Platform string   `json:"platform"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req)
	}
	srcFilter := map[string]bool{}
	for _, id := range req.Sources {
		if v := strings.ToLower(strings.TrimSpace(id)); v != "" {
			srcFilter[v] = true
		}
	}
	platFilter := strings.ToLower(strings.TrimSpace(req.Platform))

	_, entries, _ := s.collectExternalToolsDiscovery()
	var fps []string
	dismissedCount := 0
	for _, e := range entries {
		if len(srcFilter) > 0 && !srcFilter[e.Source] {
			continue
		}
		if platFilter != "" && !strings.EqualFold(e.Platform, platFilter) {
			continue
		}
		if e.Kind == "official" && e.Official != nil {
			f := coresettings.OfficialExternalFingerprints(e.Official.Platform, e.Official.AccountUID, e.Official.Email)
			if len(f) > 0 {
				fps = append(fps, f...)
				dismissedCount++
			}
		} else if e.Kind == "key" && e.KeyEntry != nil {
			f := coresettings.KeyExternalFingerprints(e.KeyEntry.Key, e.KeyEntry.BaseURL)
			if len(f) > 0 {
				fps = append(fps, f...)
				dismissedCount++
			}
		}
	}

	if len(fps) > 0 && s.host != nil && s.host.UpdateSettings != nil {
		s.host.UpdateSettings(func(cfg *coresettings.Settings) {
			cfg.DismissedExternalAccounts = coresettings.AppendDismissedExternal(cfg.DismissedExternalAccounts, fps...)
		})
		if s.host.SaveSettings != nil {
			s.host.SaveSettings()
		}
	}

	sourcesAfter, _, totalNewAfter := s.collectExternalToolsDiscovery()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"dismissed": dismissedCount,
		"sources":   sourcesAfter,
		"totalNew":  totalNewAfter,
	})
}

func (s *Service) isOfficialSiteURL(raw string) bool {
	if s.host != nil && s.host.IsOfficialSiteURL != nil {
		return s.host.IsOfficialSiteURL(raw)
	}
	return false
}
