package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// KeyEntry represents one locally stored API credential and its optional cost-audit metadata.
type KeyEntry struct {
	ID                string            `json:"id"`
	Key               string            `json:"key"`
	Label             string            `json:"label"`
	OwnerPlatform     string            `json:"ownerPlatform,omitempty"`
	GroupPlatform     string            `json:"groupPlatform,omitempty"`
	GroupName         string            `json:"groupName,omitempty"`
	BaseURL           string            `json:"baseUrl,omitempty"`
	Model             string            `json:"model,omitempty"`
	Protocol          string            `json:"protocol,omitempty"`
	ClaudeSlots       map[string]string `json:"claudeSlots,omitempty"`
	Note              string            `json:"note,omitempty"`
	NominalMultiplier float64           `json:"nominalMultiplier,omitempty"`
	QuotaCNYRate      float64           `json:"quotaCnyRate,omitempty"`
}

// Settings holds persisted user preferences, local key vault entries, and multi-client bindings.
type Settings struct {
	Endpoint               string            `json:"endpoint"`
	Keys                   []KeyEntry        `json:"keys"`
	CurrentID              string            `json:"currentId"`
	Key                    string            `json:"key"`
	RegisterURL            string            `json:"registerUrl"`
	InstallDir             string            `json:"installDir"`
	Dashboard              string            `json:"dashboard"`
	ThemeDone              bool              `json:"themeDone"`
	DownloadURL            string            `json:"downloadUrl"`
	FeedURL                string            `json:"feedUrl"`
	LastAGVer              string            `json:"lastAgVer"`
	Endpoints              []string          `json:"endpoints"`
	RegisterURLs           []string          `json:"registerUrls"`
	CustomSites            []string          `json:"customSites,omitempty"`
	PinnedEndpoint         string            `json:"pinnedEndpoint"`
	PinnedRegister         string            `json:"pinnedRegister"`
	BestEndpoint           string            `json:"bestEndpoint"`
	BestRegister           string            `json:"bestRegister"`
	Mode                   string            `json:"mode"`
	PlatformKeys           map[string]string `json:"platformKeys,omitempty"`
	PlatformModes          map[string]string `json:"platformModes,omitempty"`
	PlatformProtos         map[string]string `json:"platformProtos,omitempty"`
	PlatformModels         map[string]string `json:"platformModels,omitempty"`
	PlatformConfigDirs     map[string]string `json:"platformConfigDirs,omitempty"`
	PlatformLaunchPaths    map[string]string `json:"platformLaunchPaths,omitempty"`
	ClaudeSlots            map[string]string `json:"claudeSlots,omitempty"`
	ActivePlatform         string            `json:"activePlatform,omitempty"`
	PlatformOrder          []string          `json:"platformOrder,omitempty"`
	ActiveOfficialAccounts map[string]string `json:"activeOfficialAccounts,omitempty"`
	ExtraSessionDirs       []string          `json:"extraSessionDirs,omitempty"`
	KnowledgeVaults        []string          `json:"knowledgeVaults,omitempty"`
	CustomWorkshopURL         string            `json:"customWorkshopUrl,omitempty"`
	HideSponsor               bool              `json:"hideSponsor,omitempty"`
	DismissedExternalAccounts []string          `json:"dismissedExternalAccounts,omitempty"`
}

// CloneStringMap returns a shallow copy of m (or nil if empty).
func CloneStringMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// CloneClaudeSlots returns a sanitized copy of the 4 Claude model slot overrides.
func CloneClaudeSlots(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, slot := range []string{"opus", "sonnet", "haiku", "smallFast"} {
		if v := strings.TrimSpace(src[slot]); v != "" {
			out[slot] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// CloneSettings deep-copies all slice and map fields of src so callers can safely read without holding a lock.
func CloneSettings(src Settings) Settings {
	c := src
	if src.Keys != nil {
		c.Keys = make([]KeyEntry, len(src.Keys))
		for i, k := range src.Keys {
			k.ClaudeSlots = CloneClaudeSlots(k.ClaudeSlots)
			c.Keys[i] = k
		}
	}
	if src.Endpoints != nil {
		c.Endpoints = append([]string{}, src.Endpoints...)
	}
	if src.RegisterURLs != nil {
		c.RegisterURLs = append([]string{}, src.RegisterURLs...)
	}
	if src.CustomSites != nil {
		c.CustomSites = append([]string{}, src.CustomSites...)
	}
	if src.PlatformOrder != nil {
		c.PlatformOrder = append([]string{}, src.PlatformOrder...)
	}
	if src.ExtraSessionDirs != nil {
		c.ExtraSessionDirs = append([]string{}, src.ExtraSessionDirs...)
	}
	if src.KnowledgeVaults != nil {
		c.KnowledgeVaults = append([]string{}, src.KnowledgeVaults...)
	}
	if src.DismissedExternalAccounts != nil {
		c.DismissedExternalAccounts = append([]string{}, src.DismissedExternalAccounts...)
	}
	c.PlatformKeys = CloneStringMap(src.PlatformKeys)
	c.PlatformModes = CloneStringMap(src.PlatformModes)
	c.PlatformProtos = CloneStringMap(src.PlatformProtos)
	c.PlatformModels = CloneStringMap(src.PlatformModels)
	c.PlatformConfigDirs = CloneStringMap(src.PlatformConfigDirs)
	c.PlatformLaunchPaths = CloneStringMap(src.PlatformLaunchPaths)
	c.ClaudeSlots = CloneStringMap(src.ClaudeSlots)
	c.ActiveOfficialAccounts = CloneStringMap(src.ActiveOfficialAccounts)
	return c
}

// OfficialExternalFingerprints returns secret-free stable identifiers for an official account
// so deleting or dismissing an external-tool account suppresses future re-import reminders.
func OfficialExternalFingerprints(platform, accountUID, email string) []string {
	p := strings.ToLower(strings.TrimSpace(platform))
	if p == "" {
		return nil
	}
	var out []string
	if uid := strings.ToLower(strings.TrimSpace(accountUID)); uid != "" {
		out = append(out, "off:"+p+":uid:"+uid)
	}
	if em := strings.ToLower(strings.TrimSpace(email)); em != "" {
		out = append(out, "off:"+p+":email:"+em)
	}
	return out
}

// KeyExternalFingerprints returns secret-free SHA-256 hash fingerprints for an API key entry.
func KeyExternalFingerprints(secretKey, baseURL string) []string {
	k := strings.TrimSpace(secretKey)
	if k == "" {
		return nil
	}
	sum := sha256.Sum256([]byte(k))
	h := hex.EncodeToString(sum[:8])
	out := []string{"key:" + h}
	if nb := strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/")); nb != "" {
		out = append(out, "key:"+h+":"+nb)
	}
	return out
}

// AppendDismissedExternal merges fingerprints into existing without duplicates.
func AppendDismissedExternal(existing []string, fps ...string) []string {
	if len(fps) == 0 {
		return existing
	}
	seen := make(map[string]struct{}, len(existing)+len(fps))
	out := make([]string, 0, len(existing)+len(fps))
	for _, s := range existing {
		v := strings.ToLower(strings.TrimSpace(s))
		if v == "" {
			continue
		}
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	for _, s := range fps {
		v := strings.ToLower(strings.TrimSpace(s))
		if v == "" {
			continue
		}
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	return out
}

// RemoveDismissedExternal removes matching fingerprints when a user explicitly re-adds an account.
func RemoveDismissedExternal(existing []string, fps ...string) []string {
	if len(existing) == 0 || len(fps) == 0 {
		return existing
	}
	drop := make(map[string]struct{}, len(fps))
	for _, s := range fps {
		if v := strings.ToLower(strings.TrimSpace(s)); v != "" {
			drop[v] = struct{}{}
		}
	}
	out := make([]string, 0, len(existing))
	for _, s := range existing {
		v := strings.ToLower(strings.TrimSpace(s))
		if _, ok := drop[v]; ok {
			continue
		}
		out = append(out, s)
	}
	return out
}

// HasAnyDismissedExternal reports whether any fingerprint appears in dismissed.
func HasAnyDismissedExternal(dismissed []string, fps ...string) bool {
	if len(dismissed) == 0 || len(fps) == 0 {
		return false
	}
	set := make(map[string]struct{}, len(dismissed))
	for _, s := range dismissed {
		if v := strings.ToLower(strings.TrimSpace(s)); v != "" {
			set[v] = struct{}{}
		}
	}
	for _, fp := range fps {
		if _, ok := set[strings.ToLower(strings.TrimSpace(fp))]; ok {
			return true
		}
	}
	return false
}
