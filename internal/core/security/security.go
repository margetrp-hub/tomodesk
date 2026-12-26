package security

import (
	"fmt"
	"net"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
)

// IsPrivateOrLoopbackHost reports whether host resolves to loopback, private, link-local,
// or internal DNS suffixes to guard against SSRF.
func IsPrivateOrLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(strings.Trim(host, "[]")))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
	}
	return false
}

// ValidatePublicHTTPSURL ensures raw is an HTTPS URL without userinfo or private/loopback host.
func ValidatePublicHTTPSURL(raw string) (*neturl.URL, error) {
	u, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return nil, fmt.Errorf("invalid URL")
	}
	if !strings.EqualFold(u.Scheme, "https") || strings.TrimSpace(u.Host) == "" {
		return nil, fmt.Errorf("only public HTTPS URLs are allowed")
	}
	if u.User != nil {
		return nil, fmt.Errorf("URL credentials are not allowed")
	}
	if IsPrivateOrLoopbackHost(u.Hostname()) {
		return nil, fmt.Errorf("loopback and private network hosts are blocked")
	}
	return u, nil
}

// IsValidSHA256Hex validates a 64-character hexadecimal SHA-256 digest.
func IsValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// SafeResolveWithin resolves rel inside rootDir and rejects path traversal escapes.
func SafeResolveWithin(rootDir, rel string) (string, error) {
	cleanRel := strings.TrimSpace(rel)
	if cleanRel == "" || filepath.IsAbs(cleanRel) || strings.Contains(cleanRel, "..") || strings.ContainsRune(cleanRel, 0) {
		return "", fmt.Errorf("invalid relative path")
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", err
	}
	target := filepath.Join(absRoot, filepath.FromSlash(cleanRel))
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	prefix := strings.ToLower(absRoot + string(os.PathSeparator))
	if !strings.HasPrefix(strings.ToLower(absTarget), prefix) {
		return "", fmt.Errorf("path escapes root directory")
	}
	return absTarget, nil
}
