package platforms

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/core/textutil"
)

// DSH NEXT（DeepSeek Harness 桌面端，anywhere-labs/dsh-desktop）与上游 dsh CLI
// 共用 $DSH_HOME（默认 ~/.dsh）。2026-12-28 真机联调（桌面端 v2.0.29-next +
// 同版 CLI 0.3.0-rc.3）确认的正确落点：
//   - 主配置 cordis.patch.yml（home 级 patch）：insert 条目写 deployment
//     供应商行（llm-pi-ai provider，全 profile 生效），agent-default-model
//     覆盖行指定默认模型。settings.yaml 是已移除的 legacy 文档，桌面端不
//     导入，写进去 GUI 里看不到供应商——只做旧残留清理，不再写入。
//   - 凭据 .credentials.yaml：version: 1 + refs: 嵌套映射，配置只引用变量名；
//     旧扁平格式靠客户端迁移才生效，写入直接用新格式。
// 接入方式与 pi 同源（llm-pi-ai 即 pi-ai 通用多协议供应商），走 OpenAI 兼容协议。

const dshAPIKeyEnv = "OHLAO_API_KEY"

func dshPatchPath() string {
	return filepath.Join(dshHomeDir(), "cordis.patch.yml")
}

// dshSettingsPath 是旧版落点（legacy 文档），仅用于残留清理与迁移判定。
func dshSettingsPath() string {
	return filepath.Join(dshHomeDir(), "settings.yaml")
}

func dshCredentialsPath() string {
	return filepath.Join(dshHomeDir(), ".credentials.yaml")
}

func detectDSHExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_DSH_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	// DSH NEXT 桌面版安装时会同时在 PATH 中生成 dsh.cmd 包装脚本（默认 DSH_DESKTOP_DEFAULT_PROFILE=desktop），
	// 无参运行该脚本会被 Electron 桌面端拒绝（profile "desktop" is managed exclusively by the Electron application）。
	// 因此优先探测原生桌面客户端可执行文件，不存在时再回退到独立 CLI。
	var desktopCands []string
	if local := localAppDataRoot(); local != "" {
		desktopCands = append(desktopCands, filepath.Join(local, "Programs", "DSH NEXT", "DSH NEXT.exe"))
	}
	desktopCands = append(desktopCands, "/Applications/DSH NEXT.app/Contents/MacOS/DSH NEXT")
	if p := firstExistingFile(desktopCands...); p != "" {
		return p
	}
	if p := findManagedOrPathCLI("dsh", ".cmd", ".exe"); p != "" {
		if resolved := resolveDSHWrapperDesktopExe(p); resolved != "" {
			return resolved
		}
		return p
	}
	return ""
}

// resolveDSHWrapperDesktopExe 解析 dsh.cmd / dsh.bat 中声明的 DSH_EXE 桌面客户端路径（兼容自定义安装目录）。
func resolveDSHWrapperDesktopExe(cmdPath string) string {
	low := strings.ToLower(strings.TrimSpace(cmdPath))
	if !strings.HasSuffix(low, ".cmd") && !strings.HasSuffix(low, ".bat") {
		return ""
	}
	raw, err := os.ReadFile(cmdPath)
	if err != nil || len(raw) > 32*1024 {
		return ""
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		lowLine := strings.ToLower(trimmed)
		idx := strings.Index(lowLine, "dsh_exe=")
		if idx < 0 {
			continue
		}
		val := strings.TrimSpace(trimmed[idx+len("dsh_exe="):])
		val = strings.Trim(val, `"'`)
		if val == "" {
			continue
		}
		expanded := expandWinPercentEnv(val)
		if st, err := os.Stat(expanded); err == nil && !st.IsDir() {
			return expanded
		}
	}
	return ""
}

func expandWinPercentEnv(s string) string {
	out := s
	for _, key := range []string{"LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)", "USERPROFILE", "APPDATA"} {
		val := strings.TrimSpace(os.Getenv(key))
		if val == "" {
			continue
		}
		token := "%" + key + "%"
		// Case-insensitive replacement for Windows batch env vars
		for {
			idx := strings.Index(strings.ToLower(out), strings.ToLower(token))
			if idx < 0 {
				break
			}
			out = out[:idx] + val + out[idx+len(token):]
		}
	}
	return out
}

func detectDSHInstalled() bool {
	return detectDSHExecutable() != "" || (strings.TrimSpace(os.Getenv("DSH_HOME")) != "" && fsutil.Exists(dshHomeDir()))
}

// yamlTopLevelKey 返回顶层键名（无缩进、形如 `key:`），非顶层键返回 ""。
func yamlTopLevelKey(line string) string {
	if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' || line[0] == '-' {
		return ""
	}
	idx := strings.Index(line, ":")
	if idx <= 0 {
		return ""
	}
	key := strings.TrimSpace(line[:idx])
	if strings.ContainsAny(key, " \t\"'") {
		return ""
	}
	rest := strings.TrimSpace(line[idx+1:])
	if rest != "" && !strings.HasPrefix(rest, "#") {
		// 顶层标量（如 version: 1）也算顶层键，其段只占一行。
		return key
	}
	return key
}

// yamlSectionRange 定位顶层段 [start, end) 行区间；不存在返回 (-1, -1)。
func yamlSectionRange(lines []string, key string) (int, int) {
	start := -1
	for i, line := range lines {
		k := yamlTopLevelKey(line)
		if k == "" {
			continue
		}
		if start >= 0 {
			return start, i
		}
		if k == key {
			start = i
		}
	}
	if start >= 0 {
		return start, len(lines)
	}
	return -1, -1
}

func splitYAMLLines(content string) []string {
	clean := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	norm := strings.ReplaceAll(clean, "\r\n", "\n")
	if norm == "" {
		return nil
	}
	lines := strings.Split(norm, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func joinYAMLLines(lines []string) string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// dshOhlaoProviderLines 生成 providers.ohlao 子块（6 空格缩进层级）。
func dshOhlaoProviderLines(endpoint string, models []string) []string {
	lines := []string{
		"    ohlao:",
		"      displayName: OHLAO",
		"      apiKeyEnv: " + dshAPIKeyEnv,
		"      api: openai-completions",
		"      baseURL: " + formatAiderYAMLScalar(endpoint+"/v1"),
	}
	if len(models) > 0 {
		lines = append(lines, "      models:")
		for _, mid := range models {
			lines = append(lines,
				"        - id: "+formatAiderYAMLScalar(mid),
				"          name: "+formatAiderYAMLScalar(mid),
			)
		}
	}
	return lines
}

// patchDSHSettingsYAML 仅用于清理旧版写进 legacy settings.yaml 的 OHLAO 段
// （remove=true 路径）；新接入不再写该文件。原合并逻辑保留供清理判定：
// 已有 llm-pi-ai 段则在其 providers 下插入/替换 ohlao 子块（保留其他供应商），
// 没有则在文件尾追加整段；同时把 agent-default-model 指向 ohlao。
// remove=true 时移除 ohlao 子块与指向 ohlao 的默认模型段，空段一并清理。
func patchDSHSettingsYAML(content, endpoint, defaultModel string, models []string, remove bool) string {
	lines := splitYAMLLines(content)

	// 1. agent-default-model 段
	if s, e := yamlSectionRange(lines, "agent-default-model"); s >= 0 {
		providerIsOhlao := false
		for _, line := range lines[s:e] {
			if strings.TrimSpace(line) == "provider: ohlao" {
				providerIsOhlao = true
			}
		}
		if remove {
			if providerIsOhlao {
				lines = append(lines[:s], lines[e:]...)
			}
		} else if defaultModel != "" {
			block := []string{
				"agent-default-model:",
				"  provider: ohlao",
				"  model: " + formatAiderYAMLScalar(defaultModel),
			}
			lines = append(append(append([]string{}, lines[:s]...), block...), lines[e:]...)
		}
	} else if !remove && defaultModel != "" {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines,
			"agent-default-model:",
			"  provider: ohlao",
			"  model: "+formatAiderYAMLScalar(defaultModel),
		)
	}

	// 2. llm-pi-ai 段
	s, e := yamlSectionRange(lines, "llm-pi-ai")
	if s < 0 {
		if remove {
			return joinYAMLLines(lines)
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "llm-pi-ai:", "  providers:")
		lines = append(lines, dshOhlaoProviderLines(endpoint, models)...)
		return joinYAMLLines(lines)
	}

	// 在段内找 providers: 行与已有 ohlao 子块区间。
	providersIdx := -1
	ohlaoStart, ohlaoEnd := -1, -1
	for i := s + 1; i < e; i++ {
		trim := strings.TrimSpace(lines[i])
		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " "))
		if indent == 2 && trim == "providers:" {
			providersIdx = i
			continue
		}
		if providersIdx >= 0 && indent == 4 && (trim == "ohlao:" || strings.HasPrefix(trim, "ohlao: ")) {
			ohlaoStart = i
			ohlaoEnd = e
			for j := i + 1; j < e; j++ {
				tj := strings.TrimSpace(lines[j])
				if tj == "" || strings.HasPrefix(tj, "#") {
					continue
				}
				ij := len(lines[j]) - len(strings.TrimLeft(lines[j], " "))
				if ij <= 4 {
					ohlaoEnd = j
					break
				}
			}
			break
		}
	}

	if remove {
		if ohlaoStart >= 0 {
			lines = append(lines[:ohlaoStart], lines[ohlaoEnd:]...)
		}
		// providers / llm-pi-ai 变空段则整段清理，避免留下空壳。
		s, e = yamlSectionRange(lines, "llm-pi-ai")
		if s >= 0 {
			hasContent := false
			for _, line := range lines[s+1 : e] {
				trim := strings.TrimSpace(line)
				if trim != "" && trim != "providers:" && !strings.HasPrefix(trim, "#") {
					hasContent = true
				}
			}
			if !hasContent {
				lines = append(lines[:s], lines[e:]...)
			}
		}
		return joinYAMLLines(lines)
	}

	block := dshOhlaoProviderLines(endpoint, models)
	switch {
	case ohlaoStart >= 0:
		lines = append(append(append([]string{}, lines[:ohlaoStart]...), block...), lines[ohlaoEnd:]...)
	case providersIdx >= 0:
		lines = append(append(append([]string{}, lines[:providersIdx+1]...), block...), lines[providersIdx+1:]...)
	default:
		ins := append([]string{"  providers:"}, block...)
		lines = append(append(append([]string{}, lines[:s+1]...), ins...), lines[s+1:]...)
	}
	return joinYAMLLines(lines)
}

// --- cordis.patch.yml（home 级 patch，正确落点）---
//
// 顶层是 patch 条目数组。OHLAO 接入写两条：
//   - insert 条目 id=llm-pi-ai-ohlao：deployment 供应商行，全 profile 生效；
//   - id=agent-default-model 覆盖行：默认模型指向 ohlao。
// 条目追加在用户已有条目之后（patch 按序应用，后者覆盖先者），
// 还原只摘这两条，用户原有条目（包括其自己的 agent-default-model）原样保留。

func dshOhlaoInsertLines(endpoint string, models []string) []string {
	lines := []string{
		"- insert:",
		"    - id: llm-pi-ai-ohlao",
		"      name: '@deepseek-ai/dsh-llm-pi-ai/provider'",
		"      config:",
		"        provider: ohlao",
		"        displayName: OHLAO",
		"        apiKeyEnv: " + dshAPIKeyEnv,
		"        api: openai-completions",
		"        baseURL: " + formatAiderYAMLScalar(endpoint+"/v1"),
	}
	if len(models) > 0 {
		lines = append(lines, "        models:")
		for _, mid := range models {
			lines = append(lines,
				"          - id: "+formatAiderYAMLScalar(mid),
				"            name: "+formatAiderYAMLScalar(mid),
			)
		}
	}
	return lines
}

func dshOhlaoDefaultLines(defaultModel string) []string {
	return []string{
		"- id: agent-default-model",
		"  config:",
		"    provider: ohlao",
		"    model: " + formatAiderYAMLScalar(defaultModel),
	}
}

// splitDSHPatchEntries 把 cordis.patch.yml 拆成前言行（注释等）与顶层条目。
// 顶层条目以列首「- 」开头；空数组写法 [] 视为无条目。
func splitDSHPatchEntries(lines []string) (preamble []string, entries [][]string) {
	for _, line := range lines {
		if line == "-" || strings.HasPrefix(line, "- ") {
			entries = append(entries, []string{line})
			continue
		}
		if len(entries) == 0 {
			if strings.TrimSpace(line) == "[]" || strings.TrimSpace(line) == "" {
				continue
			}
			preamble = append(preamble, line)
			continue
		}
		entries[len(entries)-1] = append(entries[len(entries)-1], line)
	}
	// 条目尾部空行不属于条目本身，避免还原后留下空行堆积。
	for i, e := range entries {
		for len(e) > 0 && strings.TrimSpace(e[len(e)-1]) == "" {
			e = e[:len(e)-1]
		}
		entries[i] = e
	}
	return preamble, entries
}

func dshPatchEntryIsOhlaoInsert(entry []string) bool {
	for _, line := range entry {
		if strings.TrimSpace(line) == "- id: llm-pi-ai-ohlao" {
			return true
		}
	}
	return false
}

func dshPatchEntryIsOhlaoDefault(entry []string) bool {
	if len(entry) == 0 || strings.TrimSpace(entry[0]) != "- id: agent-default-model" {
		return false
	}
	for _, line := range entry {
		if strings.TrimSpace(line) == "provider: ohlao" {
			return true
		}
	}
	return false
}

// patchDSHPatchYAML 把 OHLAO 两条 patch 合并进 cordis.patch.yml：
// 先摘掉已有的 OHLAO 条目（幂等），保留用户其他条目，再追加新条目。
// remove=true 时只摘 OHLAO 条目；结果为空返回 ""。
func patchDSHPatchYAML(content, endpoint, defaultModel string, models []string, remove bool) string {
	preamble, entries := splitDSHPatchEntries(splitYAMLLines(content))
	var kept [][]string
	for _, e := range entries {
		if dshPatchEntryIsOhlaoInsert(e) || dshPatchEntryIsOhlaoDefault(e) {
			continue
		}
		kept = append(kept, e)
	}
	if !remove {
		kept = append(kept, dshOhlaoInsertLines(endpoint, models))
		if defaultModel != "" {
			kept = append(kept, dshOhlaoDefaultLines(defaultModel))
		}
	}
	out := append([]string{}, preamble...)
	for _, e := range kept {
		out = append(out, e...)
	}
	return joinYAMLLines(out)
}

// dshPatchOhlaoBaseURL 返回 cordis.patch.yml 中 OHLAO 供应商行的 baseURL，无则 ""。
func dshPatchOhlaoBaseURL(content string) string {
	_, entries := splitDSHPatchEntries(splitYAMLLines(content))
	for _, e := range entries {
		if !dshPatchEntryIsOhlaoInsert(e) {
			continue
		}
		for _, line := range e {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "baseURL:") {
				return strings.Trim(strings.TrimSpace(strings.TrimPrefix(trim, "baseURL:")), "\"'")
			}
		}
	}
	return ""
}

// --- .credentials.yaml（新版 version:1 + refs:）---
//
// 当前版格式为 version: 1 + refs: 嵌套映射；旧扁平格式客户端会自动迁移
// 并改写文件。写入直接用新格式；读取兼容两种，旧扁平条目在写入时一并
// 迁移为 refs 条目（与客户端迁移结果一致），避免还原匹配失配。

type dshCredEntry struct {
	key, value string
}

func parseDSHCredentials(content string) (comments []string, entries []dshCredEntry) {
	inRefs := false
	for _, line := range splitYAMLLines(content) {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		if strings.HasPrefix(trim, "#") {
			comments = append(comments, line)
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			if trim == "refs:" {
				inRefs = true
				continue
			}
			inRefs = false
			if strings.HasPrefix(trim, "version:") {
				continue
			}
			// 旧扁平条目
			if k, v, ok := strings.Cut(trim, ":"); ok && strings.TrimSpace(k) != "" {
				entries = append(entries, dshCredEntry{strings.TrimSpace(k), strings.TrimSpace(v)})
			}
			continue
		}
		if inRefs {
			if k, v, ok := strings.Cut(trim, ":"); ok && strings.TrimSpace(k) != "" {
				entries = append(entries, dshCredEntry{strings.TrimSpace(k), strings.TrimSpace(v)})
			}
		}
	}
	return comments, entries
}

func patchDSHCredentialsYAML(content, apiKey string, remove bool) string {
	comments, entries := parseDSHCredentials(content)
	var kept []dshCredEntry
	for _, e := range entries {
		if e.key == dshAPIKeyEnv {
			continue
		}
		kept = append(kept, e)
	}
	if !remove {
		kept = append(kept, dshCredEntry{dshAPIKeyEnv, formatAiderYAMLScalar(strings.TrimSpace(apiKey))})
	}
	if len(kept) == 0 {
		return joinYAMLLines(comments)
	}
	out := append([]string{}, comments...)
	out = append(out, "version: 1", "refs:")
	for _, e := range kept {
		out = append(out, "  "+e.key+": "+e.value)
	}
	return joinYAMLLines(out)
}

func dshCredentialsHasKey(content string) bool {
	_, entries := parseDSHCredentials(content)
	for _, e := range entries {
		if e.key == dshAPIKeyEnv && strings.Trim(e.value, "\"'") != "" {
			return true
		}
	}
	return false
}

// cleanDSHLegacySettings 清理旧版 tomodesk 写进 settings.yaml 的 OHLAO 段。
// settings.yaml 是 DSH 已移除的 legacy 文档，桌面端不导入；只在文件确实
// 含有 OHLAO 供应商段时才动它，其他内容原样保留，清理后为空则删文件。
func cleanDSHLegacySettings() error {
	p := dshSettingsPath()
	raw := fsutil.ReadFileString(p)
	if raw == "" || !strings.Contains(raw, "ohlao") {
		return nil
	}
	next := patchDSHSettingsYAML(raw, "", "", nil, true)
	if next == raw {
		return nil
	}
	if err := backupOnce0600(p); err != nil {
		return err
	}
	if strings.TrimSpace(next) == "" {
		return os.Remove(p)
	}
	return fsutil.AtomicWriteFile(p, []byte(next), 0o600)
}

func applyDSHPlatform(ep, apiKey, defaultModel string, models []string) error {
	ep = textutil.NormalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}
	if len(models) == 0 && defaultModel != "" {
		models = []string{defaultModel}
	}
	if defaultModel == "" && len(models) > 0 {
		defaultModel = models[0]
	}
	dir := dshHomeDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	patchPath := dshPatchPath()
	credPath := dshCredentialsPath()
	if err := backupOnce0600(patchPath); err != nil {
		return err
	}
	if err := backupOnce0600(credPath); err != nil {
		return err
	}
	nextPatch := patchDSHPatchYAML(fsutil.ReadFileString(patchPath), ep, defaultModel, models, false)
	if err := fsutil.AtomicWriteFile(patchPath, []byte(nextPatch), 0o600); err != nil {
		return err
	}
	nextCred := patchDSHCredentialsYAML(fsutil.ReadFileString(credPath), apiKey, false)
	if err := fsutil.AtomicWriteFile(credPath, []byte(nextCred), 0o600); err != nil {
		return err
	}
	// 旧版残留迁移：settings.yaml 里的 OHLAO 段桌面端不生效，清理避免双份。
	return cleanDSHLegacySettings()
}

func detectDSHConfigured() (configured bool, hasBak bool, detail string) {
	p := dshPatchPath()
	hasBak = hasBackup(p) || hasBackup(dshCredentialsPath()) || hasBackup(dshSettingsPath())
	baseURL := dshPatchOhlaoBaseURL(fsutil.ReadFileString(p))
	hasKey := dshCredentialsHasKey(fsutil.ReadFileString(dshCredentialsPath()))
	if baseURL != "" && IsOHLAOURL(baseURL) && hasKey {
		return true, hasBak, "已写入 " + cleanHostForDetail(baseURL)
	}
	// 只有旧落点 settings.yaml 里有 OHLAO：桌面端不生效，提示重新接入迁移。
	if legacy := fsutil.ReadFileString(dshSettingsPath()); strings.Contains(legacy, "ohlao") &&
		patchDSHSettingsYAML(legacy, "", "", nil, true) != legacy {
		return false, hasBak, "旧版配置待迁移，重新接入即可"
	}
	return false, hasBak, "未接入 OHLAO"
}

func restoreDSHPlatform() error {
	patchPath := dshPatchPath()
	if fsutil.Exists(patchPath) {
		next := patchDSHPatchYAML(fsutil.ReadFileString(patchPath), "", "", nil, true)
		if strings.TrimSpace(next) == "" {
			if err := os.Remove(patchPath); err != nil {
				return err
			}
		} else if err := fsutil.AtomicWriteFile(patchPath, []byte(next), 0o600); err != nil {
			return err
		}
	}
	credPath := dshCredentialsPath()
	if fsutil.Exists(credPath) {
		next := patchDSHCredentialsYAML(fsutil.ReadFileString(credPath), "", true)
		if strings.TrimSpace(next) == "" {
			if err := os.Remove(credPath); err != nil {
				return err
			}
		} else if err := fsutil.AtomicWriteFile(credPath, []byte(next), 0o600); err != nil {
			return err
		}
	}
	return cleanDSHLegacySettings()
}
