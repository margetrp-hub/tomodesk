package security

import (
	"fmt"
	"net"
	neturl "net/url"
	"os"
	"path/filepath"
	"strconv"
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

// ValidateCustomSub2APISiteURL enforces public HTTPS root base URLs and blocks SSRF/private/CGNAT/non-standard IPs.
func ValidateCustomSub2APISiteURL(raw string) (string, error) {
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
	if !strings.EqualFold(u.Scheme, "https") {
		return "", fmt.Errorf("仅允许使用 https:// 开头的站点地址")
	}
	if u.User != nil {
		return "", fmt.Errorf("站点地址不允许包含用户信息")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("站点地址不允许携带查询参数或锚点")
	}
	if strings.TrimRight(u.Path, "/") != "" {
		return "", fmt.Errorf("站点地址仅允许填写根域名基址（例如 https://sub.example.com）")
	}

	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return "", fmt.Errorf("缺少主机名")
	}
	if port := strings.TrimSpace(u.Port()); port != "" {
		pNum, pErr := strconv.Atoi(port)
		if pErr != nil || pNum < 1 || pNum > 65535 {
			return "", fmt.Errorf("端口号无效")
		}
	}

	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".lan") ||
		strings.HasSuffix(host, ".localdomain") {
		return "", fmt.Errorf("不允许添加本机或内网域名")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return "", fmt.Errorf("不允许添加私网、回环或链路本地 IP 地址")
		}
		if ip4 := ip.To4(); ip4 != nil {
			if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
				return "", fmt.Errorf("不允许添加内网共享地址段 (100.64.0.0/10)")
			}
			if ip4[0] == 0 {
				return "", fmt.Errorf("不允许添加保留 IP 地址")
			}
		}
		hostOut := host
		if strings.Contains(hostOut, ":") {
			hostOut = "[" + hostOut + "]"
		}
		if port := strings.TrimSpace(u.Port()); port != "" && port != "443" {
			return "https://" + hostOut + ":" + port, nil
		}
		return "https://" + hostOut, nil
	}

	if !strings.Contains(host, ".") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return "", fmt.Errorf("请输入有效的公网域名")
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", fmt.Errorf("域名格式无效")
		}
		for i := 0; i < len(label); i++ {
			ch := label[i]
			if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-') {
				return "", fmt.Errorf("域名包含非法字符")
			}
		}
	}
	tld := labels[len(labels)-1]
	isValidTLD := len(tld) >= 2 && strings.HasPrefix(tld, "xn--") && len(tld) > 4
	if !isValidTLD && len(tld) >= 2 {
		allAlpha := true
		for i := 0; i < len(tld); i++ {
			if tld[i] < 'a' || tld[i] > 'z' {
				allAlpha = false
				break
			}
		}
		isValidTLD = allAlpha
	}
	if !isValidTLD {
		return "", fmt.Errorf("域名顶级后缀无效（拒绝非标准 IP 或非法主机名）")
	}
	if port := strings.TrimSpace(u.Port()); port != "" && port != "443" {
		return "https://" + host + ":" + port, nil
	}
	return "https://" + host, nil
}

func IsUNCOrDevicePath(p string) bool {
	s := strings.TrimSpace(p)
	if strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, `//`) {
		return true
	}
	vol := filepath.VolumeName(s)
	return strings.HasPrefix(vol, `\\`) || strings.HasPrefix(vol, `//`)
}

func IsDriveOrFilesystemRoot(clean string) bool {
	vol := filepath.VolumeName(clean)
	return clean == "/" || clean == `\` || strings.EqualFold(clean, vol+`\`) || strings.EqualFold(clean, vol+"/")
}

func ForbiddenSystemRootPrefixes() []string {
	rawList := []string{
		"c:/windows",
		"/etc",
		"/bin",
		"/sbin",
		"/usr",
		"/system",
		"/library/system",
		"/proc",
		"/sys",
		"/dev",
		"/var/root",
	}
	for _, envName := range []string{"SystemRoot", "WINDIR", "ProgramFiles", "ProgramFiles(x86)", "ProgramData"} {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			c := filepath.Clean(v)
			if !IsDriveOrFilesystemRoot(c) {
				rawList = append(rawList, strings.ToLower(filepath.ToSlash(c)))
				if eval, err := filepath.EvalSymlinks(c); err == nil && !IsDriveOrFilesystemRoot(eval) {
					rawList = append(rawList, strings.ToLower(filepath.ToSlash(filepath.Clean(eval))))
				}
			}
		}
	}
	return rawList
}

func PathFallsUnderForbiddenSystemDir(p string, forbidden []string) bool {
	low := strings.TrimRight(strings.ToLower(filepath.ToSlash(filepath.Clean(p))), "/")
	if low == "" {
		return true
	}
	for _, sysPrefix := range forbidden {
		sp := strings.TrimRight(sysPrefix, "/")
		if sp == "" {
			continue
		}
		if low == sp || strings.HasPrefix(low, sp+"/") {
			return true
		}
	}
	return false
}

func DeepestExistingAncestor(cleanPath string) (ancestor string, relRest string) {
	cur := filepath.Clean(cleanPath)
	for {
		if _, err := os.Lstat(cur); err == nil {
			rel, rerr := filepath.Rel(cur, cleanPath)
			if rerr != nil || rel == "." {
				return cur, ""
			}
			return cur, rel
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return cur, ""
		}
		cur = parent
	}
}

// ValidateCustomWorkspaceDirInput blocks UNC/device paths, drive roots, system dirs, and symlink escapes.
func ValidateCustomWorkspaceDirInput(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("工作目录路径不能为空")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n") {
		return "", fmt.Errorf("路径包含非法字符")
	}
	if IsUNCOrDevicePath(trimmed) {
		return "", fmt.Errorf("不支持使用网络共享路径（UNC）或设备路径作为工作目录")
	}
	home, _ := os.UserHomeDir()
	if trimmed == "~" {
		trimmed = home
	} else if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		trimmed = filepath.Join(home, trimmed[2:])
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) || IsUNCOrDevicePath(clean) {
		return "", fmt.Errorf("请填写有效的本地磁盘绝对路径")
	}
	if IsDriveOrFilesystemRoot(clean) {
		return "", fmt.Errorf("请指定具体的子文件夹，不要直接使用磁盘根目录")
	}

	forbidden := ForbiddenSystemRootPrefixes()
	if PathFallsUnderForbiddenSystemDir(clean, forbidden) {
		return "", fmt.Errorf("不允许将操作系统或程序安装目录设为工作目录")
	}

	anc, relRest := DeepestExistingAncestor(clean)
	if anc != "" {
		if evalAnc, err := filepath.EvalSymlinks(anc); err == nil {
			evalTarget := evalAnc
			if relRest != "" {
				evalTarget = filepath.Join(evalAnc, relRest)
			}
			evalTarget = filepath.Clean(evalTarget)
			if IsUNCOrDevicePath(evalTarget) {
				return "", fmt.Errorf("安全拦截：目录符号链接指向外部网络路径")
			}
			if IsDriveOrFilesystemRoot(evalTarget) || PathFallsUnderForbiddenSystemDir(evalTarget, forbidden) {
				return "", fmt.Errorf("安全拦截：目录符号链接指向受保护的系统目录")
			}
		}
	}

	if st, err := os.Stat(clean); err == nil && !st.IsDir() {
		return "", fmt.Errorf("目标路径是文件而非文件夹")
	}
	return clean, nil
}
