package installer

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// ---------- 子系统 1：底层环境探测与免管理员便携 Node.js v22 LTS 自举 ----------

func PortableNodeExePath() string {
	if BootstrapTargetOS == "windows" {
		return filepath.Join(ManagedPortableNodeBinDir(), "node.exe")
	}
	return filepath.Join(ManagedPortableNodeBinDir(), "node")
}

func portableNpmExePath() string {
	if BootstrapTargetOS == "windows" {
		return filepath.Join(ManagedPortableNodeBinDir(), "npm.cmd")
	}
	return filepath.Join(ManagedPortableNodeBinDir(), "npm")
}

func probeBinaryVersion(binPath string, verArg string) (string, bool) {
	if strings.TrimSpace(binPath) == "" || !fsutil.Exists(binPath) {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()
	out, err := runBootstrapHiddenCmd(ctx, binPath, []string{verArg}, nil)
	if err != nil {
		return "", false
	}
	firstLine := strings.TrimSpace(strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")[0])
	if firstLine == "" {
		firstLine = "installed"
	}
	return firstLine, true
}

func resolveUsableNodeBinary() (binPath, version, source string, ok bool) {
	pNode := PortableNodeExePath()
	if ver, good := probeBinaryVersion(pNode, "-v"); good && parseMajorNodeVer(ver) >= 18 {
		return pNode, ver, "portable", true
	}
	var sysCandidates []string
	if lp, err := bootstrapLookPath("node"); err == nil && lp != "" {
		sysCandidates = append(sysCandidates, lp)
	}
	if BootstrapTargetOS == "windows" {
		sysCandidates = append(sysCandidates, filepath.Join(os.Getenv("ProgramFiles"), "nodejs", "node.exe"))
	} else {
		sysCandidates = append(sysCandidates, "/opt/homebrew/bin/node", "/usr/local/bin/node", "/usr/bin/node")
	}
	for _, cand := range sysCandidates {
		if cand == "" {
			continue
		}
		if ver, good := probeBinaryVersion(cand, "-v"); good && parseMajorNodeVer(ver) >= 18 {
			return cand, ver, "system", true
		}
	}
	legacy := host.ManagedNodePath()
	if ver, good := probeBinaryVersion(legacy, "-v"); good && parseMajorNodeVer(ver) >= 18 {
		return legacy, ver, "portable", true
	}
	return "", "", "", false
}

func resolveUsableNpmBinary() (binPath, version, source string, ok bool) {
	pNpm := portableNpmExePath()
	if ver, good := probeBinaryVersion(pNpm, "-v"); good {
		return pNpm, ver, "portable", true
	}
	var sysCandidates []string
	if lp, err := bootstrapLookPath("npm"); err == nil && lp != "" {
		sysCandidates = append(sysCandidates, lp)
	}
	if BootstrapTargetOS == "windows" {
		sysCandidates = append(sysCandidates, filepath.Join(os.Getenv("ProgramFiles"), "nodejs", "npm.cmd"))
	} else {
		sysCandidates = append(sysCandidates, "/opt/homebrew/bin/npm", "/usr/local/bin/npm", "/usr/bin/npm")
	}
	for _, cand := range sysCandidates {
		if cand == "" {
			continue
		}
		if ver, good := probeBinaryVersion(cand, "-v"); good {
			return cand, ver, "system", true
		}
	}
	return "", "", "", false
}

func parseMajorNodeVer(ver string) int {
	v := strings.TrimPrefix(strings.TrimSpace(ver), "v")
	parts := strings.SplitN(v, ".", 2)
	if len(parts) == 0 {
		return 0
	}
	n := 0
	for _, ch := range parts[0] {
		if ch < '0' || ch > '9' {
			break
		}
		n = n*10 + int(ch-'0')
	}
	return n
}

func findWinGetBinary() string {
	if BootstrapTargetOS != "windows" {
		return ""
	}
	if lp, err := bootstrapLookPath("winget"); err == nil && lp != "" && fsutil.Exists(lp) {
		return lp
	}
	cand := filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WindowsApps", "winget.exe")
	if fsutil.Exists(cand) {
		return cand
	}
	return ""
}

func findBrewBinary() string {
	if BootstrapTargetOS != "darwin" {
		return ""
	}
	for _, p := range []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew"} {
		if fsutil.Exists(p) {
			return p
		}
	}
	if lp, err := bootstrapLookPath("brew"); err == nil && lp != "" && fsutil.Exists(lp) {
		return lp
	}
	return ""
}

func findWindowsTerminalBinary() string {
	if BootstrapTargetOS != "windows" {
		return ""
	}
	if lp, err := bootstrapLookPath("wt.exe"); err == nil && lp != "" && fsutil.Exists(lp) {
		return lp
	}
	cand := filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WindowsApps", "wt.exe")
	if fsutil.Exists(cand) {
		return cand
	}
	return ""
}

func findGitBinary() (string, string, bool) {
	var cands []string
	if lp, err := bootstrapLookPath("git"); err == nil && lp != "" {
		cands = append(cands, lp)
	}
	if BootstrapTargetOS == "windows" {
		cands = append(cands,
			filepath.Join(os.Getenv("ProgramFiles"), "Git", "cmd", "git.exe"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Git", "cmd", "git.exe"),
		)
	} else {
		cands = append(cands, "/opt/homebrew/bin/git", "/usr/local/bin/git", "/usr/bin/git")
	}
	for _, c := range cands {
		if ver, ok := probeBinaryVersion(c, "--version"); ok {
			return c, strings.TrimSpace(strings.TrimPrefix(ver, "git version")), true
		}
	}
	return "", "", false
}

func collectBootstrapPrereqs() ([]BootstrapPrereqStatus, bool) {
	nodeBin, nodeVer, nodeSrc, nodeOK := resolveUsableNodeBinary()
	npmBin, npmVer, npmSrc, npmOK := resolveUsableNpmBinary()
	gitBin, gitVer, gitOK := findGitBinary()

	items := []BootstrapPrereqStatus{
		{
			ID:             "nodejs",
			Name:           "Node.js 运行时",
			PlainDesc:      "运行 Claude Code、Codex CLI、Gemini CLI 等命令行工具所需的基础环境（支持免管理员便携安装）",
			Installed:      nodeOK,
			Version:        nodeVer,
			Path:           nodeBin,
			Source:         nodeSrc,
			CanAutoInstall: true,
		},
		{
			ID:             "npm",
			Name:           "NPM 包管理器",
			PlainDesc:      "用于安装和更新命令行编程工具包（随便携 Node.js 一并配置）",
			Installed:      npmOK,
			Version:        npmVer,
			Path:           npmBin,
			Source:         npmSrc,
			CanAutoInstall: true,
		},
		{
			ID:             "git",
			Name:           "Git 版本控制",
			PlainDesc:      "用于代码版本管理与变更回退",
			Installed:      gitOK,
			Version:        gitVer,
			Path:           gitBin,
			Source:         ternaryStr(gitOK, "system", ""),
			CanAutoInstall: true,
		},
	}

	if BootstrapTargetOS == "windows" {
		wg := findWinGetBinary()
		wgVer := ""
		wgOK := false
		if wg != "" {
			wgVer, wgOK = probeBinaryVersion(wg, "--version")
		}
		items = append(items, BootstrapPrereqStatus{
			ID:             "winget",
			Name:           "WinGet 软件包管理",
			PlainDesc:      "Windows 系统应用安装组件（未安装时自动切换为官方安装包下载）",
			Installed:      wgOK,
			Version:        wgVer,
			Path:           wg,
			Source:         ternaryStr(wgOK, "system", ""),
			CanAutoInstall: false,
		})
		wt := findWindowsTerminalBinary()
		items = append(items, BootstrapPrereqStatus{
			ID:             "wt",
			Name:           "Windows Terminal",
			PlainDesc:      "多标签终端程序（未安装时自动使用独立控制台窗口）",
			Installed:      wt != "",
			Version:        ternaryStr(wt != "", "ready", ""),
			Path:           wt,
			Source:         ternaryStr(wt != "", "system", ""),
			CanAutoInstall: wgOK,
		})
	} else if BootstrapTargetOS == "darwin" {
		brew := findBrewBinary()
		brewVer := ""
		brewOK := false
		if brew != "" {
			brewVer, brewOK = probeBinaryVersion(brew, "--version")
		}
		items = append(items, BootstrapPrereqStatus{
			ID:             "brew",
			Name:           "Homebrew 包管理器",
			PlainDesc:      "macOS 常用软件安装工具（未安装时自动切换为便携包或官方安装包下载）",
			Installed:      brewOK,
			Version:        brewVer,
			Path:           brew,
			Source:         ternaryStr(brewOK, "system", ""),
			CanAutoInstall: false,
		})
	}

	return items, nodeOK && npmOK
}

func ternaryStr(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

// apiBootstrapPrereqs GET /api/bootstrap/prereqs
func HandleBootstrapPrereqs(w http.ResponseWriter, r *http.Request) {
	items, nodeReady := collectBootstrapPrereqs()
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"os":              BootstrapTargetOS,
		"arch":            BootstrapTargetArch,
		"managedNodeDir":  ManagedPortableNodeDir(),
		"npmGlobalDir":    managedNpmGlobalDir(),
		"nodeReadyForNpm": nodeReady,
		"items":           items,
	})
}

// apiBootstrapInstallPrereq POST /api/bootstrap/prereq
func HandleBootstrapInstallPrereq(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		ID    string `json:"id"`
		Async bool   `json:"async"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	id := strings.ToLower(strings.TrimSpace(req.ID))
	switch id {
	case "nodejs", "npm", "git", "wt":
	default:
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "不支持的环境组件标识"})
		return
	}

	if req.Async {
		job := enqueueCustomBootstrapJob("prereq-"+id, "运行环境 · "+strings.ToUpper(id), func(ctx context.Context, update func(pct int, stage, logLine string)) (BootstrapExecOutcome, error) {
			err := installPrereqByID(ctx, id, update)
			return BootstrapExecOutcome{}, err
		}, false)
		writeBootstrapJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
		return
	}

	var logs []string
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	err := installPrereqByID(ctx, id, func(_ int, stage, logLine string) {
		if logLine != "" {
			logs = append(logs, ScrubBootstrapSecret(logLine, ""))
		} else if stage != "" {
			logs = append(logs, ScrubBootstrapSecret(stage, ""))
		}
	})
	items, nodeReady := collectBootstrapPrereqs()
	if err != nil {
		writeBootstrapJSON(w, http.StatusOK, map[string]any{
			"ok":              false,
			"id":              id,
			"error":           ScrubBootstrapSecret(err.Error(), ""),
			"logs":            logs,
			"nodeReadyForNpm": nodeReady,
			"items":           items,
		})
		return
	}
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"id":              id,
		"logs":            logs,
		"nodeReadyForNpm": nodeReady,
		"items":           items,
	})
}

func installPrereqByID(ctx context.Context, id string, update func(pct int, stage, logLine string)) error {
	switch id {
	case "nodejs", "npm":
		return ensurePortableNodeAndNpm(ctx, update)
	case "git":
		if _, ver, ok := findGitBinary(); ok {
			update(100, "Git 已就绪", "检测到已安装 Git "+ver)
			return nil
		}
		if BootstrapTargetOS == "windows" {
			if wg := findWinGetBinary(); wg != "" {
				update(25, "正在通过 WinGet 静默安装 Git…", "执行官方源 Git.Git 安装")
				if _, err := runBootstrapHiddenCmd(ctx, wg, []string{
					"install", "--id", "Git.Git", "-e", "--silent",
					"--accept-package-agreements", "--accept-source-agreements",
				}, nil); err == nil {
					if _, ver, ok := findGitBinary(); ok {
						update(100, "Git 安装完成", "已就绪 Git "+ver)
						return nil
					}
				}
			}
		} else if BootstrapTargetOS == "darwin" {
			if brew := findBrewBinary(); brew != "" {
				update(25, "正在通过 Homebrew 安装 Git…", "执行 brew install git")
				if _, err := runBootstrapHiddenCmd(ctx, brew, []string{"install", "git"}, nil); err == nil {
					if _, ver, ok := findGitBinary(); ok {
						update(100, "Git 安装完成", "已就绪 Git "+ver)
						return nil
					}
				}
			}
		}
		_ = openBootstrapURL("https://git-scm.com/downloads")
		return fmt.Errorf("当前系统缺少自动包管理器，已打开 Git 官方下载页，安装后点击刷新即可")
	case "wt":
		if BootstrapTargetOS != "windows" {
			return fmt.Errorf("Windows Terminal 仅适用于 Windows 系统")
		}
		if findWindowsTerminalBinary() != "" {
			update(100, "Windows Terminal 已就绪", "检测到 wt.exe 已安装")
			return nil
		}
		wg := findWinGetBinary()
		if wg == "" {
			return fmt.Errorf("未检测到 WinGet，启动命令行工具时将自动弹出独立控制台窗口")
		}
		update(30, "正在安装 Windows Terminal…", "执行 Microsoft.WindowsTerminal 静默安装")
		if _, err := runBootstrapHiddenCmd(ctx, wg, []string{
			"install", "--id", "Microsoft.WindowsTerminal", "-e", "--silent",
			"--accept-package-agreements", "--accept-source-agreements",
		}, nil); err != nil {
			return fmt.Errorf("Windows Terminal 安装未成功: %v", err)
		}
		update(100, "Windows Terminal 安装完成", "Windows Terminal 已就绪")
		return nil
	default:
		return fmt.Errorf("未知组件: %s", id)
	}
}

func bootstrapNodeDistSources() []string {
	if len(BootstrapNodeDistSourcesOverride) > 0 {
		return append([]string{}, BootstrapNodeDistSourcesOverride...)
	}
	return []string{
		"https://nodejs.org/dist",
		"https://npmmirror.com/mirrors/node",
	}
}

func nodeArchiveFilenameForTarget(version, goos, goarch string) (string, bool, error) {
	switch goos {
	case "windows":
		switch goarch {
		case "amd64":
			return fmt.Sprintf("node-%s-win-x64.zip", version), true, nil
		case "arm64":
			return fmt.Sprintf("node-%s-win-arm64.zip", version), true, nil
		}
	case "darwin":
		switch goarch {
		case "arm64":
			return fmt.Sprintf("node-%s-darwin-arm64.tar.gz", version), false, nil
		case "amd64":
			return fmt.Sprintf("node-%s-darwin-x64.tar.gz", version), false, nil
		}
	case "linux":
		switch goarch {
		case "amd64":
			return fmt.Sprintf("node-%s-linux-x64.tar.gz", version), false, nil
		case "arm64":
			return fmt.Sprintf("node-%s-linux-arm64.tar.gz", version), false, nil
		}
	}
	return "", false, fmt.Errorf("暂不支持在 %s/%s 自动配置便携 Node.js", goos, goarch)
}

func isTruthyLTSField(v any) bool {
	switch val := v.(type) {
	case bool:
		return val
	case string:
		return strings.TrimSpace(val) != "" && !strings.EqualFold(strings.TrimSpace(val), "false")
	default:
		return false
	}
}

// ensurePortableNodeAndNpm 确保本机具备可用的 node + npm（优先尝试静默包管理器，失败自动拉取官方 v22 LTS + 强制 SHA-256 校验解压）
func ensurePortableNodeAndNpm(ctx context.Context, update func(pct int, stage, logLine string)) error {
	bootstrapNodeMu.Lock()
	defer bootstrapNodeMu.Unlock()

	if update == nil {
		update = func(int, string, string) {}
	}

	if _, nVer, _, nOK := resolveUsableNodeBinary(); nOK {
		if _, mVer, _, mOK := resolveUsableNpmBinary(); mOK {
			_ = os.MkdirAll(managedNpmGlobalDir(), 0o755)
			_ = ensureManagedDirsInPath(ManagedPortableNodeBinDir(), ManagedNpmGlobalBinDir())
			update(100, "Node.js 与 NPM 环境已就绪", fmt.Sprintf("检测到 Node %s / NPM %s", nVer, mVer))
			return nil
		}
	}

	if !textutil.IsRunningUnderGoTest() || BootstrapCmdRunnerOverride != nil {
		if BootstrapTargetOS == "windows" {
			if wg := findWinGetBinary(); wg != "" {
				update(12, "正在通过系统软件源安装 Node.js LTS…", "调用 WinGet 静默安装 OpenJS.NodeJS.LTS")
				_, _ = runBootstrapHiddenCmd(ctx, wg, []string{
					"install", "--id", "OpenJS.NodeJS.LTS", "-e", "--silent",
					"--accept-package-agreements", "--accept-source-agreements",
				}, nil)
			}
		} else if BootstrapTargetOS == "darwin" {
			if brew := findBrewBinary(); brew != "" {
				update(12, "正在通过 Homebrew 安装 Node.js…", "调用 brew install node")
				_, _ = runBootstrapHiddenCmd(ctx, brew, []string{"install", "node"}, nil)
			}
		}
		if _, nVer, _, nOK := resolveUsableNodeBinary(); nOK {
			if _, mVer, _, mOK := resolveUsableNpmBinary(); mOK {
				_ = os.MkdirAll(managedNpmGlobalDir(), 0o755)
				_ = ensureManagedDirsInPath(ManagedNpmGlobalBinDir())
				update(100, "Node.js 环境安装完成", fmt.Sprintf("软件源安装完成: Node %s / NPM %s", nVer, mVer))
				return nil
			}
		}
	}

	var errs []string
	for idx, distBase := range bootstrapNodeDistSources() {
		if err := ctx.Err(); err != nil {
			return err
		}
		base := strings.TrimRight(strings.TrimSpace(distBase), "/")
		update(18+idx*5, "正在获取官方 Node.js v22 LTS 版本清单…", "查询源: "+base)

		ver, archiveName, isZip, expectedSHA, err := resolveNode22ReleaseAndSHA(ctx, base)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", base, err))
			continue
		}

		archiveURL := fmt.Sprintf("%s/%s/%s", base, ver, archiveName)
		update(28, fmt.Sprintf("正在下载便携版 Node.js %s…", ver), "下载文件: "+archiveName)

		tmpFile, err := downloadVerifiedArchiveToTemp(ctx, archiveURL, expectedSHA, func(dlPct int) {
			mapped := 28 + (dlPct * 47 / 100)
			update(mapped, fmt.Sprintf("正在下载便携版 Node.js %s（%d%%）…", ver, dlPct), "")
		})
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s 下载或校验失败: %v", archiveName, err))
			continue
		}

		update(78, "SHA-256 校验通过，正在解压运行时文件…", "SHA-256 核验一致: "+expectedSHA[:12]+"…")
		extractErr := installExtractedPortableNode(tmpFile, isZip)
		_ = os.Remove(tmpFile)
		if extractErr != nil {
			errs = append(errs, fmt.Sprintf("解压失败: %v", extractErr))
			continue
		}

		if err := os.MkdirAll(managedNpmGlobalDir(), 0o755); err != nil {
			return fmt.Errorf("创建 npm-global 目录失败: %w", err)
		}
		_ = ensureManagedDirsInPath(ManagedPortableNodeBinDir(), ManagedNpmGlobalBinDir())

		update(100, fmt.Sprintf("便携版 Node.js %s 配置完成", ver), "运行目录: "+ManagedPortableNodeDir())
		return nil
	}

	return fmt.Errorf("便携 Node.js v22 配置未成功: %s", strings.Join(errs, " | "))
}

func resolveNode22ReleaseAndSHA(ctx context.Context, distBase string) (version, archiveName string, isZip bool, shaHex string, err error) {
	indexURL := distBase + "/index.json"
	rawIdx, err := fetchBootstrapSmallBytes(ctx, indexURL, 8*time.Second)
	if err != nil {
		return "", "", false, "", fmt.Errorf("读取 index.json 失败: %w", err)
	}
	var entries []struct {
		Version string `json:"version"`
		LTS     any    `json:"lts"`
	}
	if err := json.Unmarshal(rawIdx, &entries); err != nil {
		return "", "", false, "", fmt.Errorf("解析 index.json 失败: %w", err)
	}
	pickedVer := ""
	fallbackV22 := ""
	for _, e := range entries {
		v := strings.TrimSpace(e.Version)
		if !strings.HasPrefix(v, "v22.") {
			continue
		}
		if fallbackV22 == "" {
			fallbackV22 = v
		}
		if isTruthyLTSField(e.LTS) {
			pickedVer = v
			break
		}
	}
	if pickedVer == "" {
		pickedVer = fallbackV22
	}
	if pickedVer == "" {
		return "", "", false, "", fmt.Errorf("清单中未找到 v22 LTS 版本")
	}

	archiveName, isZip, err = nodeArchiveFilenameForTarget(pickedVer, BootstrapTargetOS, BootstrapTargetArch)
	if err != nil {
		return "", "", false, "", err
	}

	sumsURL := fmt.Sprintf("%s/%s/SHASUMS256.txt", distBase, pickedVer)
	rawSums, err := fetchBootstrapSmallBytes(ctx, sumsURL, 8*time.Second)
	if err != nil {
		return "", "", false, "", fmt.Errorf("读取 SHASUMS256.txt 失败: %w", err)
	}
	shaHex, ok := parseSHA256FromChecksumText(string(rawSums), archiveName)
	if !ok {
		return "", "", false, "", fmt.Errorf("SHASUMS256.txt 中缺少 %s 的有效 64 位校验值", archiveName)
	}
	return pickedVer, archiveName, isZip, shaHex, nil
}

func parseSHA256FromChecksumText(text, targetFile string) (string, bool) {
	want := strings.TrimSpace(targetFile)
	if want == "" {
		return "", false
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 1 && sha256HexExactRe.MatchString(fields[0]) {
			return strings.ToLower(fields[0]), true
		}
		if len(fields) < 2 {
			continue
		}
		hashTok := strings.TrimSpace(fields[0])
		nameTok := strings.TrimPrefix(strings.TrimSpace(fields[len(fields)-1]), "*")
		nameTok = strings.TrimPrefix(nameTok, "./")
		if path.Base(nameTok) == want && sha256HexExactRe.MatchString(hashTok) {
			return strings.ToLower(hashTok), true
		}
	}
	return "", false
}

func fetchBootstrapSmallBytes(ctx context.Context, rawURL string, timeout time.Duration) ([]byte, error) {
	u, err := ValidateBootstrapHTTPSURL(rawURL)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", installerUserAgent())
	resp, err := newBootstrapHTTPClient(timeout).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBootstrapMetaBytes))
}

func installerUserAgent() string {
	app := "TomoDesk"
	ver := "dev"
	if host != nil {
		if host.AppName != nil && strings.TrimSpace(host.AppName()) != "" {
			app = strings.TrimSpace(host.AppName())
		}
		if host.Version != nil && strings.TrimSpace(host.Version()) != "" {
			ver = strings.TrimSpace(host.Version())
		}
	}
	return app + "/" + ver
}

// downloadVerifiedArchiveToTemp 强制核验 64 位十六进制 SHA-256（缺失或格式非法立即拒绝）
func downloadVerifiedArchiveToTemp(ctx context.Context, rawURL, expectedSHA256 string, onPct func(int)) (string, error) {
	u, err := ValidateBootstrapHTTPSURL(rawURL)
	if err != nil {
		return "", err
	}
	if !sha256HexExactRe.MatchString(strings.TrimSpace(expectedSHA256)) {
		return "", fmt.Errorf("安全拦截：缺少有效的 64 位 SHA-256 校验摘要")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", installerUserAgent())
	client := newBootstrapHTTPClient(15 * time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载返回 HTTP %d", resp.StatusCode)
	}

	dlDir, err := EnsureSafePrivateCacheDir()
	if err != nil {
		return "", err
	}
	tmpF, err := os.CreateTemp(dlDir, "ohlao-dl-*.part")
	if err != nil {
		return "", err
	}
	tmpPath := tmpF.Name()
	cleanup := func() {
		_ = tmpF.Close()
		_ = os.Remove(tmpPath)
	}

	hasher := sha256.New()
	total := resp.ContentLength
	var written int64
	lastPct := -1
	buf := make([]byte, 64*1024)
	limited := io.LimitReader(resp.Body, maxBootstrapArchiveBytes+1)

	for {
		if err := ctx.Err(); err != nil {
			cleanup()
			return "", err
		}
		n, rerr := limited.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxBootstrapArchiveBytes {
				cleanup()
				return "", fmt.Errorf("下载文件超出安全体积上限")
			}
			if _, werr := tmpF.Write(buf[:n]); werr != nil {
				cleanup()
				return "", werr
			}
			_, _ = hasher.Write(buf[:n])
			if total > 0 && onPct != nil {
				pct := int(written * 100 / total)
				if pct > 100 {
					pct = 100
				}
				if pct != lastPct && (pct-lastPct >= 3 || pct == 100) {
					lastPct = pct
					onPct(pct)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			cleanup()
			return "", rerr
		}
	}
	if err := tmpF.Sync(); err != nil {
		cleanup()
		return "", err
	}
	if err := tmpF.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}

	gotHex := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(gotHex, strings.TrimSpace(expectedSHA256)) {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("文件完整性校验失败（SHA-256 不匹配：期望 %s…，实际 %s…），已拦截并清理", expectedSHA256[:12], gotHex[:12])
	}
	return tmpPath, nil
}

func installExtractedPortableNode(archivePath string, isZip bool) error {
	rtRoot := managedRuntimeRoot()
	if err := os.MkdirAll(rtRoot, 0o755); err != nil {
		return err
	}
	staging := filepath.Join(rtRoot, fmt.Sprintf("node.staging-%d", time.Now().UnixNano()))
	_ = os.RemoveAll(staging)
	defer os.RemoveAll(staging)

	if isZip {
		if err := extractPortableZip(archivePath, staging); err != nil {
			return err
		}
	} else {
		if err := ExtractPortableTarGz(archivePath, staging); err != nil {
			return err
		}
	}

	var wantNode, wantNpm string
	if BootstrapTargetOS == "windows" {
		wantNode = filepath.Join(staging, "node.exe")
		wantNpm = filepath.Join(staging, "npm.cmd")
	} else {
		wantNode = filepath.Join(staging, "bin", "node")
		wantNpm = filepath.Join(staging, "bin", "npm")
	}
	if !fsutil.Exists(wantNode) || !fsutil.Exists(wantNpm) {
		return fmt.Errorf("便携包结构异常，缺少 node 或 npm 可执行文件")
	}

	dest := ManagedPortableNodeDir()
	oldBackup := dest + ".old"
	_ = os.RemoveAll(oldBackup)
	if fsutil.Exists(dest) {
		if err := os.Rename(dest, oldBackup); err != nil {
			if rmErr := os.RemoveAll(dest); rmErr != nil {
				return fmt.Errorf("替换旧便携 Node 目录失败: %w", err)
			}
		}
	}
	if err := os.Rename(staging, dest); err != nil {
		if fsutil.Exists(oldBackup) {
			_ = os.Rename(oldBackup, dest)
		}
		return err
	}
	_ = os.RemoveAll(oldBackup)
	return nil
}

func stripNodeArchiveTopDir(rawName string) (string, bool) {
	norm := strings.ReplaceAll(strings.TrimSpace(rawName), `\`, "/")
	norm = strings.TrimPrefix(norm, "./")
	norm = strings.TrimPrefix(norm, "/")
	if norm == "" || strings.Contains(norm, "\x00") {
		return "", false
	}
	parts := strings.Split(norm, "/")
	for _, p := range parts {
		if p == ".." {
			return "", false
		}
	}
	if len(parts) >= 2 && strings.HasPrefix(strings.ToLower(parts[0]), "node-") {
		parts = parts[1:]
	}
	rel := strings.Join(parts, "/")
	if rel == "" || rel == "." {
		return "", false
	}
	return rel, true
}

func safeArchiveJoin(destRoot, relSlash string) (string, error) {
	destClean := filepath.Clean(destRoot)
	target := filepath.Clean(filepath.Join(destClean, filepath.FromSlash(relSlash)))
	if target != destClean && !strings.HasPrefix(target, destClean+string(os.PathSeparator)) {
		return "", fmt.Errorf("阻断越界解压路径: %s", relSlash)
	}
	return target, nil
}

func extractPortableZip(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	for _, f := range zr.File {
		rel, ok := stripNodeArchiveTopDir(f.Name)
		if !ok {
			continue
		}
		target, err := safeArchiveJoin(destDir, rel)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		perm := f.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		if strings.HasSuffix(strings.ToLower(target), ".exe") || strings.HasSuffix(strings.ToLower(target), ".cmd") {
			perm = 0o755
		}
		outF, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(outF, io.LimitReader(rc, maxBootstrapArchiveBytes))
		closeErr := outF.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

type deferredTarLink struct {
	target   string
	linkName string
	isHard   bool
}

func ExtractPortableTarGz(tgzPath, destDir string) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	destClean := filepath.Clean(destDir)
	tr := tar.NewReader(gz)
	var links []deferredTarLink

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		rel, ok := stripNodeArchiveTopDir(hdr.Name)
		if !ok {
			continue
		}
		target, err := safeArchiveJoin(destClean, rel)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			perm := os.FileMode(hdr.Mode) & 0o777
			if perm == 0 {
				perm = 0o644
			}
			outF, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(outF, io.LimitReader(tr, maxBootstrapArchiveBytes))
			closeErr := outF.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink:
			ln := strings.TrimSpace(hdr.Linkname)
			if ln == "" || filepath.IsAbs(ln) || strings.HasPrefix(ln, "/") || strings.HasPrefix(ln, `\`) {
				return fmt.Errorf("阻断绝对符号链接: %s", ln)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(target), filepath.FromSlash(ln)))
			if resolved != destClean && !strings.HasPrefix(resolved, destClean+string(os.PathSeparator)) {
				return fmt.Errorf("阻断越界符号链接: %s -> %s", rel, ln)
			}
			links = append(links, deferredTarLink{target: target, linkName: ln, isHard: false})
		case tar.TypeLink:
			relLink, ok := stripNodeArchiveTopDir(hdr.Linkname)
			if !ok {
				return fmt.Errorf("无效硬链接目标: %s", hdr.Linkname)
			}
			resolved, err := safeArchiveJoin(destClean, relLink)
			if err != nil {
				return err
			}
			links = append(links, deferredTarLink{target: target, linkName: resolved, isHard: true})
		}
	}

	for _, lk := range links {
		if err := os.MkdirAll(filepath.Dir(lk.target), 0o755); err != nil {
			return err
		}
		_ = os.Remove(lk.target)
		if lk.isHard {
			if err := os.Link(lk.linkName, lk.target); err != nil {
				if cpErr := copySmallLinkFallback(lk.linkName, lk.target); cpErr != nil {
					return err
				}
			}
			continue
		}
		if err := os.Symlink(lk.linkName, lk.target); err != nil {
			src := filepath.Clean(filepath.Join(filepath.Dir(lk.target), filepath.FromSlash(lk.linkName)))
			if cpErr := copySmallLinkFallback(src, lk.target); cpErr != nil {
				return err
			}
		}
	}
	return nil
}

func copySmallLinkFallback(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, raw, 0o755)
}
