package skins

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------- 8. 第二层 Electron 桌面壳安全探测与 ASAR/解包无损换肤 ----------

var ElectronFuseV1Sentinel = []byte("dL7pKGdnNz796PbbjQWNKmHXBZaB9tsX")

type skinElectronProbe struct {
	Installed    bool
	ResourcesDir string
	TargetFile   string
	IsASAR       bool
	SafeToInject bool
	Applied      bool
	CurrentTheme string
	Note         string
}

func skinDetectElectronResourcesCandidates(kind string) []string {
	var out []string
	lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	pf := strings.TrimSpace(os.Getenv("ProgramFiles"))
	home := host.HomeDir()

	switch kind {
	case "opencode-electron":
		if custom := strings.TrimSpace(os.Getenv("AG_SKIN_OPENCODE_RESOURCES")); custom != "" {
			return []string{custom}
		}
		if lad != "" {
			out = append(out,
				filepath.Join(lad, "Programs", "@opencode-aidesktop", "resources"),
				filepath.Join(lad, "Programs", "OpenCode", "resources"),
				filepath.Join(lad, "ai.opencode.desktop", "resources"),
			)
		}
		out = append(out,
			"/Applications/OpenCode.app/Contents/Resources",
			filepath.Join(home, "Applications", "OpenCode.app", "Contents", "Resources"),
			"/opt/OpenCode/resources",
		)
	case "codex-electron":
		if custom := strings.TrimSpace(os.Getenv("AG_SKIN_CODEX_RESOURCES")); custom != "" {
			return []string{custom}
		}
		if lad != "" {
			out = append(out, filepath.Join(lad, "Programs", "Codex", "resources"))
			msixAlias := filepath.Join(lad, "Microsoft", "WindowsApps", "Codex.exe")
			if fsutil.Exists(msixAlias) {
				out = append(out, filepath.Join(lad, "Microsoft", "WindowsApps", "OpenAI.Codex", "resources"))
			}
		}
		if pf != "" {
			if matches, _ := filepath.Glob(filepath.Join(pf, "WindowsApps", "OpenAI.Codex*", "app", "resources")); len(matches) > 0 {
				out = append(out, matches...)
			}
		}
		out = append(out,
			"/Applications/Codex.app/Contents/Resources",
			filepath.Join(home, "Applications", "Codex.app", "Contents", "Resources"),
		)
	}
	return out
}

func skinHasElectronAsarIntegrityFuse(resDir string) bool {
	appDir := filepath.Dir(resDir)
	entries, err := os.ReadDir(appDir)
	if err != nil {
		return false
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		low := strings.ToLower(name)
		if strings.HasPrefix(low, "uninstall") || low == "elevate.exe" {
			continue
		}
		if runtime.GOOS == "windows" && !strings.HasSuffix(low, ".exe") {
			continue
		}
		full := filepath.Join(appDir, name)
		if skinScanFileForAsarIntegrityFuse(full) {
			return true
		}
	}
	return false
}

func skinScanFileForAsarIntegrityFuse(exePath string) bool {
	f, err := os.Open(exePath)
	if err != nil {
		return false
	}
	defer f.Close()

	const chunkSize = 2 * 1024 * 1024
	overlap := len(ElectronFuseV1Sentinel) + 16
	buf := make([]byte, chunkSize+overlap)
	carry := 0
	for {
		n, rerr := f.Read(buf[carry : carry+chunkSize])
		total := carry + n
		if total >= overlap {
			data := buf[:total]
			if idx := bytes.Index(data, ElectronFuseV1Sentinel); idx >= 0 {
				after := idx + len(ElectronFuseV1Sentinel)
				if after+6 <= len(data) {
					fuseLen := int(data[after+1])
					fuses := data[after+2:]
					if fuseLen > 4 && len(fuses) > 4 && fuses[4] == '1' {
						return true
					}
				}
				return false
			}
			copy(buf[:overlap], data[total-overlap:total])
			carry = overlap
		}
		if rerr != nil {
			break
		}
	}
	return false
}

func skinFindUnpackedElectronCSS(appDir string) string {
	if !fsutil.Exists(appDir) {
		return ""
	}
	var best string
	_ = filepath.WalkDir(appDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			base := strings.ToLower(d.Name())
			if base == "node_modules" || base == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".css") {
			if best == "" || strings.Contains(strings.ToLower(d.Name()), "index") || strings.Contains(strings.ToLower(d.Name()), "main") {
				best = p
			}
		}
		return nil
	})
	return best
}

func skinIsCustomTestResourcesEnv(kind string) bool {
	switch kind {
	case "opencode-electron":
		return strings.TrimSpace(os.Getenv("AG_SKIN_OPENCODE_RESOURCES")) != ""
	case "codex-electron":
		return strings.TrimSpace(os.Getenv("AG_SKIN_CODEX_RESOURCES")) != ""
	}
	return false
}

func skinElectronProcessNames(kind string) []string {
	switch kind {
	case "opencode-electron":
		return []string{"OpenCode"}
	case "codex-electron":
		return []string{"Codex"}
	}
	return nil
}

func SkinProbeElectronTarget(kind string) skinElectronProbe {
	var resDir string
	for _, cand := range skinDetectElectronResourcesCandidates(kind) {
		lowSlash := strings.ToLower(filepath.ToSlash(cand))
		if strings.Contains(lowSlash, "/windowsapps/") {
			return skinElectronProbe{
				Installed:    true,
				ResourcesDir: cand,
				SafeToInject: false,
				Note:         "检测到 MSIX (WindowsApps) 系统签名只读容器保护，仅应用原生配置层",
			}
		}
		if fsutil.Exists(cand) {
			resDir = cand
			break
		}
	}

	if resDir == "" {
		return skinElectronProbe{
			Installed:    false,
			SafeToInject: false,
			Note:         "未检测到该桌面客户端安装目录",
		}
	}

	slashDir := filepath.ToSlash(resDir)
	lowSlash := strings.ToLower(slashDir)
	if strings.Contains(lowSlash, "/windowsapps/") {
		return skinElectronProbe{
			Installed:    true,
			ResourcesDir: resDir,
			SafeToInject: false,
			Note:         "检测到 MSIX (WindowsApps) 系统签名只读容器保护，仅应用原生配置层",
		}
	}

	if strings.Contains(lowSlash, ".app/contents/resources") {
		contentsDir := filepath.Dir(resDir)
		if fsutil.Exists(filepath.Join(contentsDir, "_CodeSignature")) {
			return skinElectronProbe{
				Installed:    true,
				ResourcesDir: resDir,
				SafeToInject: false,
				Note:         "检测到 macOS CodeSignature 严格签名保护，仅应用原生配置层",
			}
		}
	}

	unpackedCSS := skinFindUnpackedElectronCSS(filepath.Join(resDir, "app"))
	asarPath := filepath.Join(resDir, "app.asar")

	targetPath := unpackedCSS
	isASAR := false
	if targetPath == "" && fsutil.Exists(asarPath) {
		targetPath = asarPath
		isASAR = true
	}
	if targetPath == "" {
		return skinElectronProbe{
			Installed:    true,
			ResourcesDir: resDir,
			SafeToInject: false,
			Note:         "未找到可注入的 app/ 样式或 app.asar 资源包",
		}
	}

	applied := clientpaths.HasBackup(targetPath)
	curTheme := ""
	if applied {
		if !isASAR {
			curTheme = skinExtractPackIDFromCSS(fsutil.ReadFileString(targetPath))
		} else if cssText, err := SkinReadPatchedCSSFromASAR(targetPath); err == nil {
			curTheme = skinExtractPackIDFromCSS(cssText)
		}
	}

	if isASAR && skinHasElectronAsarIntegrityFuse(resDir) {
		return skinElectronProbe{
			Installed:    true,
			ResourcesDir: resDir,
			TargetFile:   targetPath,
			IsASAR:       true,
			SafeToInject: false,
			Applied:      applied,
			CurrentTheme: curTheme,
			Note:         "检测到 Electron ASAR 完整性熔断锁 (Fuse)，已阻断壳注入以防客户端无法启动",
		}
	}

	procChecker := getSkinProcessChecker()
	if !skinIsCustomTestResourcesEnv(kind) || os.Getenv("AG_SKIN_FORCE_PROC_CHECK") == "1" {
		for _, procName := range skinElectronProcessNames(kind) {
			if procChecker(procName) {
				return skinElectronProbe{
					Installed:    true,
					ResourcesDir: resDir,
					TargetFile:   targetPath,
					IsASAR:       isASAR,
					SafeToInject: false,
					Applied:      applied,
					CurrentTheme: curTheme,
					Note:         fmt.Sprintf("检测到 %s 正在运行中，为防锁死冲突已跳过壳注入（仅应用原生配置层）", procName),
				}
			}
		}
	}

	f, err := os.OpenFile(targetPath, os.O_RDWR, 0)
	if err != nil {
		return skinElectronProbe{
			Installed:    true,
			ResourcesDir: resDir,
			TargetFile:   targetPath,
			IsASAR:       isASAR,
			SafeToInject: false,
			Applied:      applied,
			CurrentTheme: curTheme,
			Note:         "目标资源只读或正被进程独占锁死，仅应用原生配置层",
		}
	}
	_ = f.Close()

	note := "可安全注入主题与 DIY 样式（自动创建 .bak-ohlao 字节级无损备份）"
	if applied {
		note = "已注入 Craft/DIY 深度样式（含 .bak-ohlao 字节级备份，可随时一键还原）"
	}
	return skinElectronProbe{
		Installed:    true,
		ResourcesDir: resDir,
		TargetFile:   targetPath,
		IsASAR:       isASAR,
		SafeToInject: true,
		Applied:      applied,
		CurrentTheme: curTheme,
		Note:         note,
	}
}

func skinExtractPackIDFromCSS(css string) string {
	idx := strings.Index(css, `--ohlao-skin-id: "`)
	if idx < 0 {
		return ""
	}
	sub := css[idx+len(`--ohlao-skin-id: "`):]
	end := strings.IndexByte(sub, '"')
	if end <= 0 {
		return ""
	}
	return "ohlao-" + sub[:end]
}

// ---------- 9. 纯 Go Electron ASAR 尾部无损追加式 CSS 注入与完整性重算 ----------

type skinASAREntryRef struct {
	relPath string
	node    map[string]any
	offset  int64
	size    int
}

func skinFindBestCSSInASARTree(filesMap map[string]any, prefix string) *skinASAREntryRef {
	var candidates []skinASAREntryRef
	var walk func(m map[string]any, cur string)
	walk = func(m map[string]any, cur string) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			rel := k
			if cur != "" {
				rel = cur + "/" + k
			}
			lowRel := strings.ToLower(rel)
			if lowRel == "node_modules" || strings.HasPrefix(lowRel, "node_modules/") || strings.Contains(lowRel, "/node_modules/") {
				continue
			}
			entry, ok := m[k].(map[string]any)
			if !ok {
				continue
			}
			if subFiles, hasSub := entry["files"].(map[string]any); hasSub {
				walk(subFiles, rel)
				continue
			}
			if unpacked, _ := entry["unpacked"].(bool); unpacked {
				continue
			}
			if !strings.HasSuffix(lowRel, ".css") {
				continue
			}
			offStr, okOff := entry["offset"].(string)
			szFloat, okSz := entry["size"].(float64)
			if !okOff || !okSz {
				continue
			}
			off, err := strconv.ParseInt(offStr, 10, 64)
			if err != nil || off < 0 {
				continue
			}
			candidates = append(candidates, skinASAREntryRef{
				relPath: rel,
				node:    entry,
				offset:  off,
				size:    int(szFloat),
			})
		}
	}
	walk(filesMap, prefix)
	if len(candidates) == 0 {
		return nil
	}
	bestIdx := 0
	bestScore := -1
	for i, c := range candidates {
		low := strings.ToLower(c.relPath)
		score := 1
		if strings.Contains(low, "renderer") || strings.Contains(low, "native-ui") || strings.Contains(low, "out/") || strings.Contains(low, "assets/") {
			score += 4
		}
		base := filepath.Base(low)
		if strings.HasPrefix(base, "index") || strings.HasPrefix(base, "main") || strings.HasPrefix(base, "app") {
			score += 3
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	chosen := candidates[bestIdx]
	return &chosen
}

func SkinReadASARHeader(f *os.File) (root map[string]any, payloadStart int64, payloadLen int64, err error) {
	st, err := f.Stat()
	if err != nil {
		return nil, 0, 0, err
	}
	if st.Size() < 16 {
		return nil, 0, 0, fmt.Errorf("ASAR 文件过小")
	}
	var hdr [16]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return nil, 0, 0, err
	}
	p0 := binary.LittleEndian.Uint32(hdr[0:4])
	h1 := binary.LittleEndian.Uint32(hdr[4:8])
	jsonLen := binary.LittleEndian.Uint32(hdr[12:16])
	if p0 != 4 || jsonLen == 0 || jsonLen > 64*1024*1024 {
		return nil, 0, 0, fmt.Errorf("非标准 Electron ASAR 头部")
	}
	payloadStart = 8 + int64(h1)
	if payloadStart > st.Size() || int64(16+jsonLen) > payloadStart {
		return nil, 0, 0, fmt.Errorf("ASAR 头部边界越界")
	}
	jsonBytes := make([]byte, jsonLen)
	if _, err := io.ReadFull(f, jsonBytes); err != nil {
		return nil, 0, 0, err
	}
	if err := json.Unmarshal(jsonBytes, &root); err != nil {
		return nil, 0, 0, fmt.Errorf("解析 ASAR 索引失败: %w", err)
	}
	return root, payloadStart, st.Size() - payloadStart, nil
}

func SkinComputeASARIntegrity(data []byte) map[string]any {
	const blockSize = 4 * 1024 * 1024
	full := skinSHA256Bytes(data)
	blocks := make([]string, 0, (len(data)/blockSize)+1)
	if len(data) == 0 {
		blocks = append(blocks, full)
	} else {
		for off := 0; off < len(data); off += blockSize {
			end := off + blockSize
			if end > len(data) {
				end = len(data)
			}
			blocks = append(blocks, skinSHA256Bytes(data[off:end]))
		}
	}
	return map[string]any{
		"algorithm": "SHA256",
		"hash":      full,
		"blockSize": blockSize,
		"blocks":    blocks,
	}
}

func SkinReadPatchedCSSFromASAR(asarPath string) (string, error) {
	f, err := os.Open(asarPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	root, payloadStart, payloadLen, err := SkinReadASARHeader(f)
	if err != nil {
		return "", err
	}
	filesMap, _ := root["files"].(map[string]any)
	ref := skinFindBestCSSInASARTree(filesMap, "")
	if ref == nil || ref.offset+int64(ref.size) > payloadLen {
		return "", fmt.Errorf("ASAR 中未找到样式表")
	}
	if _, err := f.Seek(payloadStart+ref.offset, io.SeekStart); err != nil {
		return "", err
	}
	buf := make([]byte, ref.size)
	if _, err := io.ReadFull(f, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

func skinRewriteASARCSS(asarPath string, transform func(origCSS, currentCSS string) (patched string, restoreFull bool)) (bool, error) {
	bak := fsutil.BackupPath(asarPath)
	if !fsutil.Exists(bak) {
		if err := fsutil.CopyFile(asarPath, bak); err != nil {
			return false, fmt.Errorf("创建 app.asar.bak-ohlao 备份失败: %w", err)
		}
	}
	curCSS := ""
	if cssNow, cerr := SkinReadPatchedCSSFromASAR(asarPath); cerr == nil {
		curCSS = cssNow
	}

	src, err := os.Open(bak)
	if err != nil {
		return false, err
	}

	root, payloadStart, payloadLen, err := SkinReadASARHeader(src)
	if err != nil {
		_ = src.Close()
		return false, err
	}
	filesMap, ok := root["files"].(map[string]any)
	if !ok {
		_ = src.Close()
		return false, fmt.Errorf("ASAR 缺少 files 树")
	}
	ref := skinFindBestCSSInASARTree(filesMap, "")
	if ref == nil {
		_ = src.Close()
		return false, fmt.Errorf("ASAR 内未找到可注入的 CSS 样式文件")
	}
	if ref.offset+int64(ref.size) > payloadLen || ref.size > 32*1024*1024 {
		_ = src.Close()
		return false, fmt.Errorf("ASAR 目标 CSS 大小异常")
	}
	if _, err := src.Seek(payloadStart+ref.offset, io.SeekStart); err != nil {
		_ = src.Close()
		return false, err
	}
	origCSS := make([]byte, ref.size)
	if _, err := io.ReadFull(src, origCSS); err != nil {
		_ = src.Close()
		return false, err
	}
	if curCSS == "" {
		curCSS = string(origCSS)
	}
	nextCSSStr, restoreFull := transform(string(origCSS), curCSS)
	if restoreFull {
		_ = src.Close()
		if err := fsutil.CopyFile(bak, asarPath); err != nil {
			return false, err
		}
		_ = os.Remove(bak)
		return true, nil
	}
	defer src.Close()
	patchedCSS := []byte(nextCSSStr)

	ref.node["offset"] = strconv.FormatInt(payloadLen, 10)
	ref.node["size"] = len(patchedCSS)
	ref.node["integrity"] = SkinComputeASARIntegrity(patchedCSS)

	var jsonBuf bytes.Buffer
	enc := json.NewEncoder(&jsonBuf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(root); err != nil {
		return false, err
	}
	newJSON := bytes.TrimSuffix(jsonBuf.Bytes(), []byte("\n"))
	jsonLen := uint32(len(newJSON))
	alignedLen := (jsonLen + 3) & ^uint32(3)

	var newHdr [16]byte
	binary.LittleEndian.PutUint32(newHdr[0:4], 4)
	binary.LittleEndian.PutUint32(newHdr[4:8], alignedLen+8)
	binary.LittleEndian.PutUint32(newHdr[8:12], alignedLen+4)
	binary.LittleEndian.PutUint32(newHdr[12:16], jsonLen)

	tmpPath := fmt.Sprintf("%s.tmp-ohlao-%d", asarPath, time.Now().UnixNano())
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return false, err
	}
	cleanupTmp := func() {
		_ = out.Close()
		_ = os.Remove(tmpPath)
	}

	if _, err := out.Write(newHdr[:]); err != nil {
		cleanupTmp()
		return false, err
	}
	if _, err := out.Write(newJSON); err != nil {
		cleanupTmp()
		return false, err
	}
	if pad := int(alignedLen - jsonLen); pad > 0 {
		if _, err := out.Write(make([]byte, pad)); err != nil {
			cleanupTmp()
			return false, err
		}
	}
	if _, err := src.Seek(payloadStart, io.SeekStart); err != nil {
		cleanupTmp()
		return false, err
	}
	if _, err := io.CopyN(out, src, payloadLen); err != nil {
		cleanupTmp()
		return false, err
	}
	if _, err := out.Write(patchedCSS); err != nil {
		cleanupTmp()
		return false, err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	if err := os.Rename(tmpPath, asarPath); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	return true, nil
}

func skinInjectCSSIntoASARWithScopes(asarPath string, pack CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet) error {
	_, err := skinRewriteASARCSS(asarPath, func(_, currentCSS string) (string, bool) {
		return injectOrReplaceScopedSkinCSS(currentCSS, pack, diy, scopes), false
	})
	return err
}

func skinInjectCSSIntoASAR(asarPath string, pack CraftSkinPack, diy SkinDIYConfig) error {
	return skinInjectCSSIntoASARWithScopes(asarPath, pack, diy, AllSkinScopeSet())
}
