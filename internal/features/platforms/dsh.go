package platforms

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
)

// DSH NEXT（DeepSeek Harness 桌面端，anywhere-labs/dsh-desktop）与上游 dsh CLI
// 共用 $DSH_HOME（默认 ~/.dsh）：
//   - 主配置 settings.yaml：llm-pi-ai.providers.<id> 自定义供应商
//     （api / baseURL / apiKeyEnv / models），agent-default-model 指定默认模型；
//   - 凭据 .credentials.yaml：扁平的「环境变量名: 密钥」映射，配置里只引用变量名。
// 接入方式与 pi 同源（llm-pi-ai 即 pi-ai 通用多协议供应商），走 OpenAI 兼容协议。

const dshAPIKeyEnv = "OHLAO_API_KEY"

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
	return findManagedOrPathCLI("dsh", ".cmd", ".exe")
}

func detectDSHInstalled() bool {
	return detectDSHExecutable() != "" || fsutil.Exists(dshHomeDir())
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

// patchDSHSettingsYAML 把 OHLAO 供应商合并进 settings.yaml：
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

// patchDSHCredentialsYAML 在扁平凭据映射中写入/移除 OHLAO_API_KEY。
func patchDSHCredentialsYAML(content, apiKey string, remove bool) string {
	lines := splitYAMLLines(content)
	var kept []string
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), dshAPIKeyEnv+":") {
			continue
		}
		kept = append(kept, line)
	}
	if !remove {
		kept = append(kept, dshAPIKeyEnv+": "+strings.TrimSpace(apiKey))
	}
	return joinYAMLLines(kept)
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
	settingsPath := dshSettingsPath()
	credPath := dshCredentialsPath()
	if err := backupOnce0600(settingsPath); err != nil {
		return err
	}
	if err := backupOnce0600(credPath); err != nil {
		return err
	}
	nextSettings := patchDSHSettingsYAML(fsutil.ReadFileString(settingsPath), ep, defaultModel, models, false)
	if err := fsutil.AtomicWriteFile(settingsPath, []byte(nextSettings), 0o600); err != nil {
		return err
	}
	nextCred := patchDSHCredentialsYAML(fsutil.ReadFileString(credPath), apiKey, false)
	return fsutil.AtomicWriteFile(credPath, []byte(nextCred), 0o600)
}

func detectDSHConfigured() (configured bool, hasBak bool, detail string) {
	p := dshSettingsPath()
	hasBak = hasBackup(p) || hasBackup(dshCredentialsPath())
	raw := fsutil.ReadFileString(p)
	if raw == "" {
		return false, hasBak, "未接入 OHLAO"
	}
	lines := splitYAMLLines(raw)
	s, e := yamlSectionRange(lines, "llm-pi-ai")
	if s < 0 {
		return false, hasBak, "未接入 OHLAO"
	}
	inOhlao := false
	baseURL := ""
	for _, line := range lines[s:e] {
		trim := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 4 && trim == "ohlao:" {
			inOhlao = true
			continue
		}
		if inOhlao && indent <= 4 && trim != "" {
			inOhlao = false
		}
		if inOhlao && strings.HasPrefix(trim, "baseURL:") {
			baseURL = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trim, "baseURL:")), "\"'")
		}
	}
	cred := fsutil.ReadFileString(dshCredentialsPath())
	hasKey := false
	for _, line := range splitYAMLLines(cred) {
		if strings.HasPrefix(strings.TrimSpace(line), dshAPIKeyEnv+":") &&
			strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), dshAPIKeyEnv+":")) != "" {
			hasKey = true
		}
	}
	if baseURL != "" && IsOHLAOURL(baseURL) && hasKey {
		return true, hasBak, "已写入 " + cleanHostForDetail(baseURL)
	}
	return false, hasBak, "未接入 OHLAO"
}

func restoreDSHPlatform() error {
	settingsPath := dshSettingsPath()
	if fsutil.Exists(settingsPath) {
		next := patchDSHSettingsYAML(fsutil.ReadFileString(settingsPath), "", "", nil, true)
		if err := fsutil.AtomicWriteFile(settingsPath, []byte(next), 0o600); err != nil {
			return err
		}
	}
	credPath := dshCredentialsPath()
	if fsutil.Exists(credPath) {
		next := patchDSHCredentialsYAML(fsutil.ReadFileString(credPath), "", true)
		if err := fsutil.AtomicWriteFile(credPath, []byte(next), 0o600); err != nil {
			return err
		}
	}
	return nil
}
