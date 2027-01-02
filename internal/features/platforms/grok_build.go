package platforms

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"

	"github.com/ohlao/tomodesk/internal/core/clientpaths"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/core/textutil"
)

// Grok Build (xAI Build Desktop) stores desktop config and BYOK credentials under
// $GROK_HOME/build-desktop/byok.json (default ~/.grok/build-desktop/byok.json).
// On Windows, its desktop/Start Menu shortcut "Grok Build.lnk" launches its Electron shell
// (which may reside on custom drives or share the Cursor shell directory).

func grokBuildHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("GROK_HOME")); env != "" {
		return env
	}
	return filepath.Join(clientpaths.HomeDir(), ".grok")
}

func grokBuildDesktopDir() string {
	return filepath.Join(grokBuildHomeDir(), "build-desktop")
}

func grokBuildByokPath() string {
	return filepath.Join(grokBuildDesktopDir(), "byok.json")
}

// extractWindowsLnkTarget parses standard MS-SHLLINK (.lnk) LinkInfo LocalBasePath /
// LocalBasePathUnicode without spawning PowerShell or WScript.
func extractWindowsLnkTarget(lnkPath string) string {
	raw, err := os.ReadFile(lnkPath)
	if err != nil || len(raw) < 76 {
		return ""
	}
	// HeaderSize must be 0x4C (76)
	if binary.LittleEndian.Uint32(raw[0:4]) != 0x4C {
		return ""
	}
	flags := binary.LittleEndian.Uint32(raw[20:24])
	hasLinkTargetIDList := (flags & 0x01) != 0
	hasLinkInfo := (flags & 0x02) != 0
	if !hasLinkInfo {
		return ""
	}

	off := 76
	if hasLinkTargetIDList {
		if off+2 > len(raw) {
			return ""
		}
		idListSize := int(binary.LittleEndian.Uint16(raw[off : off+2]))
		off += 2 + idListSize
	}
	if off+28 > len(raw) {
		return ""
	}
	linkInfoSize := int(binary.LittleEndian.Uint32(raw[off : off+4]))
	linkInfoHeaderSize := int(binary.LittleEndian.Uint32(raw[off+4 : off+8]))
	linkInfoFlags := binary.LittleEndian.Uint32(raw[off+8 : off+12])
	if linkInfoSize <= 0 || off+linkInfoSize > len(raw) || (linkInfoFlags&0x01) == 0 {
		return ""
	}

	// Prefer Unicode LocalBasePathOffsetUnicode when LinkInfoHeaderSize >= 0x24
	if linkInfoHeaderSize >= 0x24 && off+32 <= len(raw) {
		uniOff := int(binary.LittleEndian.Uint32(raw[off+28 : off+32]))
		if uniOff > 0 && off+uniOff < off+linkInfoSize {
			start := off + uniOff
			end := off + linkInfoSize
			var u16 []uint16
			for i := start; i+1 < end; i += 2 {
				v := binary.LittleEndian.Uint16(raw[i : i+2])
				if v == 0 {
					break
				}
				u16 = append(u16, v)
			}
			if s := strings.TrimSpace(string(utf16.Decode(u16))); s != "" {
				return s
			}
		}
	}

	// Fallback to ANSI LocalBasePathOffset
	ansiOff := int(binary.LittleEndian.Uint32(raw[off+16 : off+20]))
	if ansiOff > 0 && off+ansiOff < off+linkInfoSize {
		sub := raw[off+ansiOff : off+linkInfoSize]
		if nul := bytes.IndexByte(sub, 0); nul >= 0 {
			sub = sub[:nul]
		}
		if s := strings.TrimSpace(string(sub)); s != "" {
			return s
		}
	}
	return ""
}

func detectGrokBuildExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_GROK_BUILD_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}

	var cands []string
	if runtime.GOOS == "windows" {
		home := clientpaths.HomeDir()
		appData := strings.TrimSpace(os.Getenv("APPDATA"))
		if appData == "" && home != "" {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		progData := strings.TrimSpace(os.Getenv("ProgramData"))
		// 1. Resolve official "Grok Build.lnk" shortcuts (Desktop / Start Menu)
		lnkPaths := []string{
			filepath.Join(home, "Desktop", "Grok Build.lnk"),
			filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Grok Build", "Grok Build.lnk"),
			filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Grok Build.lnk"),
		}
		if progData != "" {
			lnkPaths = append(lnkPaths,
				filepath.Join(progData, "Microsoft", "Windows", "Start Menu", "Programs", "Grok Build", "Grok Build.lnk"),
				filepath.Join(progData, "Microsoft", "Windows", "Start Menu", "Programs", "Grok Build.lnk"),
			)
		}
		for _, lnk := range lnkPaths {
			if target := extractWindowsLnkTarget(lnk); target != "" {
				if st, err := os.Stat(target); err == nil && !st.IsDir() {
					return target
				}
			}
		}
		if local := localAppDataRoot(); local != "" {
			cands = append(cands,
				filepath.Join(local, "Programs", "Grok Build", "Grok Build.exe"),
				filepath.Join(local, "Programs", "grok-build", "Grok Build.exe"),
				filepath.Join(local, "Programs", "GrokBuild", "Grok Build.exe"),
			)
		}
		for _, envName := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if pf := strings.TrimSpace(os.Getenv(envName)); pf != "" {
				cands = append(cands,
					filepath.Join(pf, "Grok Build", "Grok Build.exe"),
					filepath.Join(pf, "GrokBuild", "Grok Build.exe"),
				)
			}
		}
	} else {
		cands = append(cands,
			"/Applications/Grok Build.app/Contents/MacOS/Grok Build",
			filepath.Join(clientpaths.HomeDir(), "Applications", "Grok Build.app", "Contents", "MacOS", "Grok Build"),
		)
	}

	if hit := firstExistingFile(cands...); hit != "" {
		return hit
	}
	return findManagedOrPathCLI("grok-build", ".cmd", ".exe")
}

func detectGrokBuildInstalled() bool {
	if detectGrokBuildExecutable() != "" {
		return true
	}
	if fsutil.Exists(grokBuildByokPath()) {
		return true
	}
	if st, err := os.Stat(grokBuildDesktopDir()); err == nil && st.IsDir() {
		return true
	}
	return false
}

func detectGrokBuildConfigured() (bool, bool, string) {
	p := grokBuildByokPath()
	hasBak := fsutil.Exists(p + ".bak-ohlao")
	if !fsutil.Exists(p) {
		return false, hasBak, ""
	}
	m, err := readJSONMap(p)
	if err != nil {
		return false, hasBak, ""
	}
	useOAI, _ := m["useOpenAIKey"].(bool)
	oaiKey, _ := m["openAIKey"].(string)
	oaiBase, _ := m["openAIBaseUrl"].(string)
	if useOAI && strings.TrimSpace(oaiKey) != "" {
		baseClean := strings.TrimSpace(oaiBase)
		if IsOHLAOURL(baseClean) {
			return true, hasBak, "已接入 OHLAO (" + baseClean + ")"
		}
		if baseClean != "" {
			return true, hasBak, "自定义 BYOK (" + baseClean + ")"
		}
		return true, hasBak, "已启用 OpenAI BYOK"
	}
	useClaude, _ := m["useClaudeKey"].(bool)
	claudeKey, _ := m["claudeKey"].(string)
	if useClaude && strings.TrimSpace(claudeKey) != "" {
		return true, hasBak, "已启用 Claude BYOK"
	}
	useGoogle, _ := m["useGoogleKey"].(bool)
	googleKey, _ := m["googleKey"].(string)
	if useGoogle && strings.TrimSpace(googleKey) != "" {
		return true, hasBak, "已启用 Google BYOK"
	}
	return false, hasBak, ""
}

func applyGrokBuildPlatform(endpoint, apiKey string) error {
	ep := textutil.NormalizeGatewayURL(endpoint)
	if ep == "" {
		return fmt.Errorf("未配置网关地址")
	}
	p := grokBuildByokPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if fsutil.Exists(p) && !fsutil.Exists(p+".bak-ohlao") {
		if orig, err := os.ReadFile(p); err == nil {
			_ = fsutil.AtomicWriteFile(p+".bak-ohlao", orig, 0o600)
		}
	}
	m, err := readJSONMap(p)
	if err != nil {
		m = map[string]any{}
	}
	baseV1 := strings.TrimRight(ep, "/") + "/v1"
	m["openAIKey"] = apiKey
	m["useOpenAIKey"] = true
	m["openAIBaseUrl"] = baseV1
	if err := writeJSONMap(p, m); err != nil {
		return err
	}
	return nil
}

func restoreGrokBuildPlatform() error {
	p := grokBuildByokPath()
	bak := p + ".bak-ohlao"
	if fsutil.Exists(bak) {
		raw, err := os.ReadFile(bak)
		if err == nil {
			if werr := fsutil.AtomicWriteFile(p, raw, 0o600); werr != nil {
				return werr
			}
			_ = os.Remove(bak)
			return nil
		}
	}
	if !fsutil.Exists(p) {
		return nil
	}
	m, err := readJSONMap(p)
	if err != nil {
		return err
	}
	m["openAIKey"] = ""
	m["useOpenAIKey"] = false
	m["openAIBaseUrl"] = nil
	return writeJSONMap(p, m)
}
