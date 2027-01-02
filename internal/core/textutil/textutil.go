package textutil

import (
	"encoding/json"
	neturl "net/url"
	"os"
	"regexp"
	"strings"
)

var (
	secretKeyRe          = regexp.MustCompile(`sk-[A-Za-z0-9_-]{8,}`)
	bearerRe             = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._-]{8,}`)
	AccountJWTRe         = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)
	AccountPersonalKeyRe = regexp.MustCompile(`\b(?:uak|pak)[-_][A-Za-z0-9_-]{6,}`)
)

// AppendUniqueString appends item to list if non-blank and not already present.
func AppendUniqueString(list []string, item string) []string {
	if strings.TrimSpace(item) == "" {
		return list
	}
	for _, x := range list {
		if x == item {
			return list
		}
	}
	return append(list, item)
}

// RedactAllSecrets masks API keys, Bearer tokens, JWTs, and personal uak/pak tokens.
func RedactAllSecrets(s string) string {
	s = RedactSecrets(s)
	s = AccountJWTRe.ReplaceAllString(s, "[redacted]")
	return AccountPersonalKeyRe.ReplaceAllString(s, "[redacted]")
}

// SanitizeErrorSnippet redacts secrets, extracts structured JSON OAuth/API error messages,
// strips HTML error pages, and truncates to a concise single-line summary.
func SanitizeErrorSnippet(raw string) string {
	s := strings.TrimSpace(RedactAllSecrets(raw))
	if s == "" {
		return ""
	}
	if strings.Contains(strings.ToLower(s), "<html") || strings.Contains(strings.ToLower(s), "<!doctype") {
		return "官方接口返回异常页面"
	}
	if strings.HasPrefix(s, "{") {
		var doc map[string]any
		if json.Unmarshal([]byte(s), &doc) == nil && doc != nil {
			var parts []string
			if errStr, ok := doc["error"].(string); ok && strings.TrimSpace(errStr) != "" {
				parts = append(parts, strings.TrimSpace(errStr))
			} else if errObj, ok := doc["error"].(map[string]any); ok && errObj != nil {
				if status, ok := errObj["status"].(string); ok && strings.TrimSpace(status) != "" {
					parts = append(parts, strings.TrimSpace(status))
				}
				if msg, ok := errObj["message"].(string); ok && strings.TrimSpace(msg) != "" {
					parts = append(parts, strings.TrimSpace(msg))
				}
			}
			if desc, ok := doc["error_description"].(string); ok && strings.TrimSpace(desc) != "" {
				parts = append(parts, strings.TrimSpace(desc))
			} else if msg, ok := doc["message"].(string); ok && strings.TrimSpace(msg) != "" && len(parts) == 0 {
				parts = append(parts, strings.TrimSpace(msg))
			}
			if len(parts) > 0 {
				s = strings.Join(parts, ": ")
			}
		}
	}
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) > 120 {
		return string(runes[:120]) + "…"
	}
	return s
}

// FirstNonEmpty returns the first trimmed non-empty string in vals.
func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// MaskKey masks an API key while preserving a recognizable 6-char prefix and 4-char suffix.
func MaskKey(k string) string {
	k = strings.TrimSpace(k)
	if k == "" {
		return ""
	}
	if len(k) <= 10 {
		return k
	}
	return k[:6] + "••••" + k[len(k)-4:]
}

// RedactSecrets masks API keys and Bearer tokens inside log or diagnostic strings.
func RedactSecrets(s string) string {
	s = secretKeyRe.ReplaceAllString(s, "sk-***")
	return bearerRe.ReplaceAllString(s, "Bearer ***")
}

// NormalizeGatewayURL strips legacy /ag or trailing /v1 suffixes from a relay base URL.
func NormalizeGatewayURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	parsed, err := neturl.Parse(u)
	if err != nil || parsed.Host == "" {
		return strings.TrimRight(u, "/")
	}
	p := strings.TrimRight(parsed.Path, "/")
	if strings.EqualFold(p, "/ag") || strings.EqualFold(p, "/v1") {
		parsed.Path = ""
	} else {
		parsed.Path = p
	}
	return strings.TrimRight(parsed.String(), "/")
}

// StripURLHost extracts host[:port] from a URL string.
func StripURLHost(ep string) string {
	s := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(ep), "https://"), "http://")
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		return s[:idx]
	}
	return s
}

// IsRunningUnderGoTest detects whether the current executable is a `go test` binary.
func IsRunningUnderGoTest() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	low := strings.ToLower(exe)
	return strings.HasSuffix(low, ".test") || strings.HasSuffix(low, ".test.exe") || strings.Contains(low, "go-build")
}
