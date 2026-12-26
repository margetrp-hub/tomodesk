package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// ---------- 保注释、零 BOM 的独立 JSON / JSONC 局部合并引擎 ----------

type ccsJSONCProp struct {
	key      string
	keyStart int
	valStart int
	valEnd   int
	hasComma bool
	commaPos int
}

func ccsJSONCSkipWSAndComments(s string, i int) int {
	n := len(s)
	for i < n {
		ch := s[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			i++
			continue
		}
		if ch == '/' && i+1 < n {
			if s[i+1] == '/' {
				i += 2
				for i < n && s[i] != '\n' {
					i++
				}
				continue
			}
			if s[i+1] == '*' {
				i += 2
				for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
					i++
				}
				if i+1 < n {
					i += 2
				} else {
					i = n
				}
				continue
			}
		}
		break
	}
	return i
}

func ccsJSONCScanString(s string, i int) (decoded string, endIdx int, ok bool) {
	if i >= len(s) || s[i] != '"' {
		return "", i, false
	}
	j := i + 1
	for j < len(s) {
		if s[j] == '\\' {
			j += 2
			continue
		}
		if s[j] == '"' {
			raw := s[i : j+1]
			var out string
			if err := json.Unmarshal([]byte(raw), &out); err != nil {
				out = s[i+1 : j]
			}
			return out, j + 1, true
		}
		j++
	}
	return "", len(s), false
}

func ccsJSONCScanValueEnd(s string, i int) (int, bool) {
	i = ccsJSONCSkipWSAndComments(s, i)
	if i >= len(s) {
		return i, false
	}
	switch s[i] {
	case '"':
		_, end, ok := ccsJSONCScanString(s, i)
		return end, ok
	case '{', '[':
		openCh := s[i]
		closeCh := byte('}')
		if openCh == '[' {
			closeCh = ']'
		}
		depth := 1
		j := i + 1
		for j < len(s) && depth > 0 {
			j = ccsJSONCSkipWSAndComments(s, j)
			if j >= len(s) {
				return len(s), false
			}
			if s[j] == '"' {
				_, end, ok := ccsJSONCScanString(s, j)
				if !ok {
					return len(s), false
				}
				j = end
				continue
			}
			if s[j] == openCh {
				depth++
			} else if s[j] == closeCh {
				depth--
				if depth == 0 {
					return j + 1, true
				}
			} else if s[j] == '{' || s[j] == '[' {
				subEnd, ok := ccsJSONCScanValueEnd(s, j)
				if !ok {
					return len(s), false
				}
				j = subEnd
				continue
			}
			j++
		}
		return len(s), false
	default:
		j := i
		for j < len(s) {
			ch := s[j]
			if ch == ',' || ch == '}' || ch == ']' || ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '/' {
				break
			}
			j++
		}
		if j == i {
			return i, false
		}
		return j, true
	}
}

func ccsNormalizeJSONCToJSON(s string) string {
	s = strings.TrimPrefix(s, "\xEF\xBB\xBF")
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == '"' {
			_, end, ok := ccsJSONCScanString(s, i)
			if !ok {
				b.WriteString(s[i:])
				break
			}
			b.WriteString(s[i:end])
			i = end
			continue
		}
		if s[i] == '/' && i+1 < len(s) {
			if s[i+1] == '/' {
				i += 2
				for i < len(s) && s[i] != '\n' {
					i++
				}
				continue
			}
			if s[i+1] == '*' {
				i += 2
				for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
					i++
				}
				if i+1 < len(s) {
					i += 2
				} else {
					i = len(s)
				}
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	noComm := b.String()
	var out strings.Builder
	out.Grow(len(noComm))
	for i = 0; i < len(noComm); i++ {
		if noComm[i] == '"' {
			_, end, ok := ccsJSONCScanString(noComm, i)
			if !ok {
				out.WriteString(noComm[i:])
				break
			}
			out.WriteString(noComm[i:end])
			i = end - 1
			continue
		}
		if noComm[i] == ',' {
			j := i + 1
			for j < len(noComm) && (noComm[j] == ' ' || noComm[j] == '\t' || noComm[j] == '\r' || noComm[j] == '\n') {
				j++
			}
			if j < len(noComm) && (noComm[j] == '}' || noComm[j] == ']') {
				continue
			}
		}
		out.WriteByte(noComm[i])
	}
	return out.String()
}

func ccsJSONCParseObject(s string) (openBrace, closeBrace int, props []ccsJSONCProp, err error) {
	s = strings.TrimPrefix(s, "\xEF\xBB\xBF")
	i := ccsJSONCSkipWSAndComments(s, 0)
	if i >= len(s) || s[i] != '{' {
		return 0, 0, nil, fmt.Errorf("JSON/JSONC 根节点不是对象")
	}
	openBrace = i
	i++
	for {
		i = ccsJSONCSkipWSAndComments(s, i)
		if i >= len(s) {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 对象未闭合")
		}
		if s[i] == '}' {
			return openBrace, i, props, nil
		}
		if s[i] != '"' {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 属性键格式非法")
		}
		keyStart := i
		keyName, keyEnd, ok := ccsJSONCScanString(s, i)
		if !ok {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 属性键未闭合")
		}
		colon := ccsJSONCSkipWSAndComments(s, keyEnd)
		if colon >= len(s) || s[colon] != ':' {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 属性缺少冒号 (%s)", keyName)
		}
		valStart := ccsJSONCSkipWSAndComments(s, colon+1)
		valEnd, ok := ccsJSONCScanValueEnd(s, valStart)
		if !ok {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 属性值非法 (%s)", keyName)
		}
		p := ccsJSONCProp{
			key:      keyName,
			keyStart: keyStart,
			valStart: valStart,
			valEnd:   valEnd,
		}
		after := ccsJSONCSkipWSAndComments(s, valEnd)
		if after < len(s) && s[after] == ',' {
			p.hasComma = true
			p.commaPos = after
			i = after + 1
		} else {
			i = after
		}
		props = append(props, p)
	}
}

func ccsJSONCDetectIndent(s string, pos int, fallback string) string {
	lineStart := strings.LastIndexByte(s[:pos], '\n')
	if lineStart < 0 {
		return fallback
	}
	prefix := s[lineStart+1 : pos]
	if strings.Trim(prefix, " \t") != "" {
		return fallback
	}
	return prefix
}

func ccsJSONCGetRawField(content, key string) (string, bool) {
	clean := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	if strings.TrimSpace(clean) == "" {
		return "", false
	}
	_, _, props, err := ccsJSONCParseObject(clean)
	if err != nil {
		return "", false
	}
	for _, p := range props {
		if p.key == key {
			return clean[p.valStart:p.valEnd], true
		}
	}
	return "", false
}

func ccsJSONCMarshalValue(v any, prefixIndent string) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent(prefixIndent, "  ")
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

func ccsJSONCSetRawField(content, key, rawValJSON, defaultIndent string) (string, error) {
	s := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(s, "\r\n") {
		nl = "\r\n"
	}
	if strings.TrimSpace(s) == "" {
		s = "{}" + nl
	}
	openBrace, closeBrace, props, err := ccsJSONCParseObject(s)
	if err != nil {
		return "", err
	}
	for _, p := range props {
		if p.key == key {
			return s[:p.valStart] + rawValJSON + s[p.valEnd:], nil
		}
	}

	keyBytes, _ := json.Marshal(key)
	keyLit := string(keyBytes)
	if defaultIndent == "" {
		defaultIndent = "  "
	}

	if len(props) == 0 {
		inner := s[openBrace+1 : closeBrace]
		closeIndent := strings.TrimSuffix(defaultIndent, "  ")
		if strings.TrimSpace(inner) == "" {
			return s[:openBrace+1] + nl + defaultIndent + keyLit + ": " + rawValJSON + nl + closeIndent + s[closeBrace:], nil
		}
		trimmedRight := strings.TrimRight(inner, " \t\r\n")
		return s[:openBrace+1] + trimmedRight + nl + defaultIndent + keyLit + ": " + rawValJSON + nl + closeIndent + s[closeBrace:], nil
	}

	last := props[len(props)-1]
	indent := ccsJSONCDetectIndent(s, last.keyStart, defaultIndent)
	closeIndent := ""
	if lineStart := strings.LastIndexByte(s[:closeBrace], '\n'); lineStart >= 0 {
		cand := s[lineStart+1 : closeBrace]
		if strings.Trim(cand, " \t") == "" {
			closeIndent = cand
		}
	}
	entry := indent + keyLit + ": " + rawValJSON
	if last.hasComma {
		beforeClose := strings.TrimRight(s[:closeBrace], " \t")
		if !strings.HasSuffix(beforeClose, "\n") {
			beforeClose += nl
		}
		return beforeClose + entry + nl + closeIndent + s[closeBrace:], nil
	}
	tail := s[last.valEnd:closeBrace]
	tailTrimRight := strings.TrimRight(tail, " \t")
	if !strings.HasSuffix(tailTrimRight, "\n") {
		tailTrimRight += nl
	}
	return s[:last.valEnd] + "," + tailTrimRight + entry + nl + closeIndent + s[closeBrace:], nil
}

func ccsJSONCSetField(content, key string, val any, defaultIndent string) (string, error) {
	if defaultIndent == "" {
		defaultIndent = "  "
	}
	// 若键已存在则对齐其当前行缩进
	prefixIndent := defaultIndent
	clean := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	if _, _, props, err := ccsJSONCParseObject(clean); err == nil {
		for _, p := range props {
			if p.key == key {
				prefixIndent = ccsJSONCDetectIndent(clean, p.keyStart, defaultIndent)
				break
			}
		}
		if len(props) > 0 && prefixIndent == defaultIndent {
			prefixIndent = ccsJSONCDetectIndent(clean, props[len(props)-1].keyStart, defaultIndent)
		}
	}
	raw, err := ccsJSONCMarshalValue(val, prefixIndent)
	if err != nil {
		return "", err
	}
	return ccsJSONCSetRawField(clean, key, raw, defaultIndent)
}

func ccsJSONCDeleteField(content, key string) (string, error) {
	s := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	if strings.TrimSpace(s) == "" {
		return s, nil
	}
	_, _, props, err := ccsJSONCParseObject(s)
	if err != nil {
		return "", err
	}
	idx := -1
	for i, p := range props {
		if p.key == key {
			idx = i
			break
		}
	}
	if idx < 0 {
		return s, nil
	}
	target := props[idx]
	delStart := target.keyStart
	if lineStart := strings.LastIndexByte(s[:delStart], '\n'); lineStart >= 0 {
		if strings.Trim(s[lineStart+1:delStart], " \t\r") == "" {
			delStart = lineStart
		}
	}
	delEnd := target.valEnd
	if target.hasComma {
		delEnd = target.commaPos + 1
	}
	// 若同一行末尾仅有空白（不含注释），顺带收起行尾空白
	restIdx := delEnd
	for restIdx < len(s) && (s[restIdx] == ' ' || s[restIdx] == '\t') {
		restIdx++
	}
	if delStart > 0 && s[delStart] == '\n' {
		if restIdx < len(s) && s[restIdx] == '\r' && restIdx+1 < len(s) && s[restIdx+1] == '\n' {
			delStart++
			delEnd = restIdx + 2
		} else if restIdx < len(s) && s[restIdx] == '\n' {
			delStart++
			delEnd = restIdx + 1
		}
	}

	// 删除最后一个属性且前一个属性带逗号时，移除前一个属性末尾逗号以保持严格 JSON 兼容
	if idx == len(props)-1 && idx > 0 && props[idx-1].hasComma {
		prevComma := props[idx-1].commaPos
		if prevComma < delStart {
			return s[:prevComma] + s[prevComma+1:delStart] + s[delEnd:], nil
		}
	}
	return s[:delStart] + s[delEnd:], nil
}

func ccsReadJSONCMap(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	clean := strings.TrimSpace(ccsNormalizeJSONCToJSON(string(raw)))
	if clean == "" {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(clean), &m); err != nil {
		return nil, fmt.Errorf("解析配置文件失败 (%s): %w", filepath.Base(path), err)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func ccsOrderedModelList(defaultModel string, models []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(m string) {
		m = strings.TrimSpace(m)
		if m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	add(defaultModel)
	for _, m := range models {
		add(m)
	}
	return out
}

func ccsPrimaryModel(defaultModel string, models []string) string {
	list := ccsOrderedModelList(defaultModel, models)
	if len(list) > 0 {
		return list[0]
	}
	return ""
}

func ccsIsReasoningModel(modelID string) bool {
	low := strings.ToLower(strings.TrimSpace(modelID))
	return strings.Contains(low, "opus") ||
		strings.Contains(low, "pro") ||
		strings.Contains(low, "r1") ||
		strings.Contains(low, "o1") ||
		strings.Contains(low, "o3") ||
		strings.Contains(low, "o4") ||
		strings.Contains(low, "gpt-5") ||
		strings.Contains(low, "thinking")
}

// ---------- 1. Zed（图形编程 · settings.json 保注释 + .ohlao.env + 用户环境变量） ----------

var (
	zedSetUserEnvHook    = defaultZedSetUserEnv
	zedDeleteUserEnvHook = defaultZedDeleteUserEnv
)

func defaultZedSetUserEnv(name, val string) error {
	if isRunningUnderGoTest() {
		return nil
	}
	return platformSetUserEnv(name, val, false)
}

func defaultZedDeleteUserEnv(name string) error {
	if isRunningUnderGoTest() {
		return nil
	}
	return platformDeleteUserEnv(name)
}

func zedConfigDir() string {
	if env := strings.TrimSpace(os.Getenv("AG_ZED_CONFIG_DIR")); env != "" {
		return env
	}
	if runtime.GOOS == "windows" {
		if ad := strings.TrimSpace(appData()); ad != "" {
			return filepath.Join(ad, "Zed")
		}
	}
	return filepath.Join(homeDir(), ".config", "zed")
}

func zedSettingsPath() string {
	return filepath.Join(zedConfigDir(), "settings.json")
}

func zedEnvFilePath() string {
	if env := strings.TrimSpace(os.Getenv("AG_ZED_CONFIG_DIR")); env != "" {
		return filepath.Join(env, ".ohlao.env")
	}
	return filepath.Join(homeDir(), ".config", "zed", ".ohlao.env")
}

func detectZedExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_ZED_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	var cands []string
	if local := localAppDataRoot(); local != "" {
		cands = append(cands,
			filepath.Join(local, "Programs", "Zed", "Zed.exe"),
			filepath.Join(local, "Programs", "Zed", "bin", "zed.exe"),
			filepath.Join(local, "Zed", "Zed.exe"),
		)
	}
	for _, envName := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if pf := strings.TrimSpace(os.Getenv(envName)); pf != "" {
			cands = append(cands,
				filepath.Join(pf, "Zed", "Zed.exe"),
				filepath.Join(pf, "Zed", "bin", "zed.exe"),
			)
		}
	}
	if h := homeDir(); h != "" {
		cands = append(cands,
			"/Applications/Zed.app/Contents/MacOS/zed",
			filepath.Join(h, "Applications", "Zed.app", "Contents", "MacOS", "zed"),
			filepath.Join(h, ".local", "zed.app", "bin", "zed"),
			"/usr/bin/zed",
		)
	}
	if hit := firstExistingFile(cands...); hit != "" {
		return hit
	}
	return findManagedOrPathCLI("zed", ".exe", ".cmd")
}

func detectZedInstalled() bool {
	if detectZedExecutable() != "" {
		return true
	}
	if exists("/Applications/Zed.app") || exists(zedSettingsPath()) {
		return true
	}
	return false
}

func applyZedPlatform(ep, apiKey, defaultModel string, models []string) error {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}
	setPath := zedSettingsPath()
	envPath := zedEnvFilePath()
	if err := os.MkdirAll(filepath.Dir(setPath), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(envPath), 0o700); err != nil {
		return err
	}
	if err := backupOnce0600(setPath); err != nil {
		return err
	}
	if err := backupOnce0600(envPath); err != nil {
		return err
	}

	modelList := ccsOrderedModelList(defaultModel, models)
	availModels := make([]map[string]any, 0, len(modelList))
	for _, mid := range modelList {
		availModels = append(availModels, map[string]any{
			"name":              mid,
			"display_name":      "OHLAO · " + mid,
			"max_tokens":        200000,
			"max_output_tokens": 16384,
			"capabilities": map[string]any{
				"tools":  true,
				"images": true,
			},
		})
	}
	ohlaoProvider := map[string]any{
		"api_url":          ep + "/v1",
		"available_models": availModels,
	}

	doc := readFileString(setPath)
	lmRaw, hasLM := ccsJSONCGetRawField(doc, "language_models")
	if !hasLM || strings.TrimSpace(lmRaw) == "" {
		lmRaw = "{}"
	}
	ocRaw, hasOC := ccsJSONCGetRawField(lmRaw, "openai_compatible")
	if !hasOC || strings.TrimSpace(ocRaw) == "" {
		ocRaw = "{}"
	}
	nextOC, err := ccsJSONCSetField(ocRaw, "OHLAO", ohlaoProvider, "      ")
	if err != nil {
		return fmt.Errorf("更新 Zed openai_compatible 失败: %w", err)
	}
	nextLM, err := ccsJSONCSetRawField(lmRaw, "openai_compatible", nextOC, "    ")
	if err != nil {
		return fmt.Errorf("更新 Zed language_models 失败: %w", err)
	}
	nextDoc, err := ccsJSONCSetRawField(doc, "language_models", nextLM, "  ")
	if err != nil {
		return fmt.Errorf("更新 Zed settings.json 失败: %w", err)
	}
	if err := atomicWriteFile(setPath, []byte(nextDoc), 0o600); err != nil {
		return err
	}

	if err := upsertEnvFile(envPath, map[string]string{
		"OHLAO_API_KEY": apiKey,
	}, nil); err != nil {
		return err
	}
	// 受限沙箱或企业组策略禁止写 HKCU\Environment 时非致命降级，保留 .ohlao.env 与启动自动注入
	_ = zedSetUserEnvHook("OHLAO_API_KEY", apiKey)
	return nil
}

func zedExtraLaunchEnv() []string {
	envMap := parseEnvLines(readFileString(zedEnvFilePath()))
	key := strings.TrimSpace(envMap["OHLAO_API_KEY"])
	if key == "" {
		key = strings.TrimSpace(effectiveKeyForPlatform("zed"))
	}
	if key == "" {
		return nil
	}
	return []string{"OHLAO_API_KEY=" + key}
}

func detectZedConfigured() (configured bool, hasBak bool, detail string) {
	setPath := zedSettingsPath()
	envPath := zedEnvFilePath()
	hasBak = hasBackup(setPath) || hasBackup(envPath)
	m, err := ccsReadJSONCMap(setPath)
	if err != nil {
		return false, hasBak, "未接入 OHLAO"
	}
	lm, _ := m["language_models"].(map[string]any)
	oc, _ := lm["openai_compatible"].(map[string]any)
	ohlao, _ := oc["OHLAO"].(map[string]any)
	apiURL, _ := ohlao["api_url"].(string)
	if strings.TrimSpace(apiURL) == "" || !isOHLAOURL(apiURL) {
		return false, hasBak, "未接入 OHLAO"
	}
	envMap := parseEnvLines(readFileString(envPath))
	if strings.TrimSpace(envMap["OHLAO_API_KEY"]) == "" {
		return false, hasBak, "缺少 .ohlao.env 密钥"
	}
	return true, hasBak, "已写入 " + cleanHostForDetail(apiURL)
}

func restoreZedPlatform() error {
	setPath := zedSettingsPath()
	envPath := zedEnvFilePath()

	if exists(setPath) {
		bakRaw := readFileString(backupPath(setPath))
		_, bakHadLM := ccsJSONCGetRawField(bakRaw, "language_models")
		bakHadOC := false
		if bakLM, ok := ccsJSONCGetRawField(bakRaw, "language_models"); ok {
			_, bakHadOC = ccsJSONCGetRawField(bakLM, "openai_compatible")
		}

		doc := readFileString(setPath)
		if lmRaw, hasLM := ccsJSONCGetRawField(doc, "language_models"); hasLM {
			if ocRaw, hasOC := ccsJSONCGetRawField(lmRaw, "openai_compatible"); hasOC {
				nextOC, err := ccsJSONCDeleteField(ocRaw, "OHLAO")
				if err != nil {
					return err
				}
				_, _, ocProps, perr := ccsJSONCParseObject(nextOC)
				var nextLM string
				if perr == nil && len(ocProps) == 0 && !bakHadOC {
					nextLM, err = ccsJSONCDeleteField(lmRaw, "openai_compatible")
				} else {
					nextLM, err = ccsJSONCSetRawField(lmRaw, "openai_compatible", nextOC, "    ")
				}
				if err != nil {
					return err
				}
				_, _, lmProps, lerr := ccsJSONCParseObject(nextLM)
				var nextDoc string
				if lerr == nil && len(lmProps) == 0 && !bakHadLM {
					nextDoc, err = ccsJSONCDeleteField(doc, "language_models")
				} else {
					nextDoc, err = ccsJSONCSetRawField(doc, "language_models", nextLM, "  ")
				}
				if err != nil {
					return err
				}
				if err := atomicWriteFile(setPath, []byte(nextDoc), 0o600); err != nil {
					return err
				}
			}
		}
	}

	if hasBackup(envPath) {
		raw, err := os.ReadFile(backupPath(envPath))
		if err != nil {
			return err
		}
		if err := atomicWriteFile(envPath, raw, 0o600); err != nil {
			return err
		}
	} else if exists(envPath) {
		if err := os.Remove(envPath); err != nil && !os.IsNotExist(err) {
			return err
		}
	}

	_ = zedDeleteUserEnvHook("OHLAO_API_KEY")
	return nil
}

// ---------- 2. Roo Code / Cline（双协议导入包 + VS Code / Cursor 保注释非敏感默认项） ----------

var rooCodeManagedEditorKeys = []string{
	"roo-cline.apiProvider",
	"roo-cline.openAiBaseUrl",
	"roo-cline.openAiModelId",
	"cline.apiProvider",
	"cline.openAiBaseUrl",
	"cline.apiModelId",
}

func rooCodeProfilePath() string {
	if custom := strings.TrimSpace(os.Getenv("AG_ROO_PROFILE_PATH")); custom != "" {
		return custom
	}
	if root := strings.TrimSpace(os.Getenv("AG_OHLAO_HOME")); root != "" {
		return filepath.Join(root, "profiles", "roo-code-provider.json")
	}
	return filepath.Join(homeDir(), ".ohlao", "profiles", "roo-code-provider.json")
}

func rooCodeEditorSettingsTargets() []string {
	var explicit []string
	for _, envKey := range []string{"AG_ROO_CURSOR_SETTINGS", "AG_ROO_VSCODE_SETTINGS"} {
		if p := strings.TrimSpace(os.Getenv(envKey)); p != "" {
			explicit = append(explicit, p)
		}
	}
	if len(explicit) > 0 {
		return explicit
	}
	base := appData()
	if runtime.GOOS == "darwin" {
		base = filepath.Join(homeDir(), "Library", "Application Support")
	} else if runtime.GOOS != "windows" {
		if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
			base = xdg
		} else {
			base = filepath.Join(homeDir(), ".config")
		}
	}
	if strings.TrimSpace(base) == "" {
		return nil
	}
	var targets []string
	for _, appFolder := range []string{"Cursor", "Code"} {
		root := filepath.Join(base, appFolder)
		setPath := filepath.Join(root, "User", "settings.json")
		if exists(setPath) || exists(root) {
			targets = append(targets, setPath)
		}
	}
	return targets
}

func detectRooCodeExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_ROO_EDITOR_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	var cands []string
	if local := localAppDataRoot(); local != "" {
		cands = append(cands,
			filepath.Join(local, "Programs", "cursor", "Cursor.exe"),
			filepath.Join(local, "Programs", "Cursor", "Cursor.exe"),
			filepath.Join(local, "Programs", "Microsoft VS Code", "Code.exe"),
		)
	}
	for _, envName := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if pf := strings.TrimSpace(os.Getenv(envName)); pf != "" {
			cands = append(cands,
				filepath.Join(pf, "Cursor", "Cursor.exe"),
				filepath.Join(pf, "Microsoft VS Code", "Code.exe"),
			)
		}
	}
	if h := homeDir(); h != "" {
		cands = append(cands,
			"/Applications/Cursor.app/Contents/MacOS/Cursor",
			filepath.Join(h, "Applications", "Cursor.app", "Contents", "MacOS", "Cursor"),
			"/Applications/Visual Studio Code.app/Contents/MacOS/Electron",
			filepath.Join(h, "Applications", "Visual Studio Code.app", "Contents", "MacOS", "Electron"),
		)
	}
	if hit := firstExistingFile(cands...); hit != "" {
		return hit
	}
	if p := findManagedOrPathCLI("cursor", ".cmd", ".exe"); p != "" {
		return p
	}
	return findManagedOrPathCLI("code", ".cmd", ".exe")
}

func detectRooCodeInstalled() bool {
	if detectRooCodeExecutable() != "" || exists(rooCodeProfilePath()) {
		return true
	}
	for _, extRoot := range []string{
		filepath.Join(homeDir(), ".vscode", "extensions"),
		filepath.Join(homeDir(), ".cursor", "extensions"),
	} {
		entries, err := os.ReadDir(extRoot)
		if err != nil {
			continue
		}
		for _, e := range entries {
			low := strings.ToLower(e.Name())
			if strings.Contains(low, "rooveterinaryinc.roo-cline") || strings.Contains(low, "saoudrizwan.claude-dev") {
				return true
			}
		}
	}
	return len(rooCodeEditorSettingsTargets()) > 0
}

func applyRooCodePlatform(ep, apiKey, defaultModel, proto string, models []string) error {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}

	primaryModel := ccsPrimaryModel(defaultModel, models)
	claudeModel := primaryModel
	if !strings.Contains(strings.ToLower(claudeModel), "claude") {
		claudeModel = "claude-sonnet-4-6"
	}
	normProto := normalizePlatformProto(proto)
	activeCfgName := "ohlao-openai"
	editorProvider := "openai"
	if normProto == "anthropic" {
		activeCfgName = "ohlao-anthropic"
		editorProvider = "anthropic"
	}

	profPath := rooCodeProfilePath()
	if err := os.MkdirAll(filepath.Dir(profPath), 0o700); err != nil {
		return err
	}
	if err := backupOnce0600(profPath); err != nil {
		return err
	}

	profileDoc := map[string]any{
		"providerProfiles": map[string]any{
			"currentApiConfigName": activeCfgName,
			"apiConfigs": map[string]any{
				"ohlao-openai": map[string]any{
					"id":                     "ohlao-openai",
					"apiProvider":            "openai",
					"openAiBaseUrl":          ep + "/v1",
					"openAiApiKey":           apiKey,
					"openAiModelId":          primaryModel,
					"openAiStreamingEnabled": true,
					"includeMaxTokens":       true,
					"modelMaxTokens":         16384,
				},
				"ohlao-anthropic": map[string]any{
					"id":               "ohlao-anthropic",
					"apiProvider":      "anthropic",
					"anthropicBaseUrl": ep,
					"apiKey":           apiKey,
					"apiModelId":       claudeModel,
					"includeMaxTokens": true,
					"modelMaxTokens":   16384,
				},
			},
		},
		"clineCompatible": map[string]any{
			"apiProvider":      editorProvider,
			"openAiBaseUrl":    ep + "/v1",
			"openAiApiKey":     apiKey,
			"openAiModelId":    primaryModel,
			"anthropicBaseUrl": ep,
			"anthropicModelId": claudeModel,
		},
		"managedBy": "ohlao-assistant",
	}
	if err := writeJSONMap(profPath, profileDoc); err != nil {
		return err
	}

	// 向共享编辑器 User/settings.json 仅保注释写入非敏感默认项，绝不暴露明文 API Key
	nonSensitiveKV := []struct {
		k string
		v string
	}{
		{"roo-cline.apiProvider", editorProvider},
		{"roo-cline.openAiBaseUrl", ep + "/v1"},
		{"roo-cline.openAiModelId", primaryModel},
		{"cline.apiProvider", editorProvider},
		{"cline.openAiBaseUrl", ep + "/v1"},
		{"cline.apiModelId", primaryModel},
	}
	for _, setPath := range rooCodeEditorSettingsTargets() {
		if err := os.MkdirAll(filepath.Dir(setPath), 0o700); err != nil {
			return err
		}
		if err := backupOnce0600(setPath); err != nil {
			return err
		}
		doc := readFileString(setPath)
		var err error
		for _, item := range nonSensitiveKV {
			doc, err = ccsJSONCSetField(doc, item.k, item.v, "  ")
			if err != nil {
				return fmt.Errorf("更新编辑器设置 %s 失败: %w", filepath.Base(setPath), err)
			}
		}
		if err := atomicWriteFile(setPath, []byte(doc), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func detectRooCodeConfigured() (configured bool, hasBak bool, detail string) {
	profPath := rooCodeProfilePath()
	hasBak = hasBackup(profPath)
	for _, setPath := range rooCodeEditorSettingsTargets() {
		if hasBackup(setPath) {
			hasBak = true
		}
	}
	m, err := readJSONMap(profPath)
	if err != nil {
		return false, hasBak, "未生成配置包"
	}
	pp, _ := m["providerProfiles"].(map[string]any)
	cfgs, _ := pp["apiConfigs"].(map[string]any)
	oai, _ := cfgs["ohlao-openai"].(map[string]any)
	baseURL, _ := oai["openAiBaseUrl"].(string)
	key, _ := oai["openAiApiKey"].(string)
	if strings.TrimSpace(baseURL) != "" && strings.TrimSpace(key) != "" && isOHLAOURL(baseURL) {
		return true, hasBak, "已生成双协议配置包 (" + cleanHostForDetail(baseURL) + ")"
	}
	return false, hasBak, "未接入 OHLAO"
}

func restoreRooCodePlatform() error {
	profPath := rooCodeProfilePath()
	if hasBackup(profPath) {
		raw, err := os.ReadFile(backupPath(profPath))
		if err != nil {
			return err
		}
		if err := atomicWriteFile(profPath, raw, 0o600); err != nil {
			return err
		}
	} else if exists(profPath) {
		if err := os.Remove(profPath); err != nil && !os.IsNotExist(err) {
			return err
		}
	}

	for _, setPath := range rooCodeEditorSettingsTargets() {
		if !exists(setPath) {
			continue
		}
		hadBak := hasBackup(setPath)
		bakDoc := readFileString(backupPath(setPath))
		doc := readFileString(setPath)
		var err error
		for _, k := range rooCodeManagedEditorKeys {
			if origRaw, ok := ccsJSONCGetRawField(bakDoc, k); hadBak && ok {
				doc, err = ccsJSONCSetRawField(doc, k, origRaw, "  ")
			} else {
				doc, err = ccsJSONCDeleteField(doc, k)
			}
			if err != nil {
				return err
			}
		}
		if !hadBak {
			if _, _, props, perr := ccsJSONCParseObject(doc); perr == nil && len(props) == 0 {
				_ = os.Remove(setPath)
				continue
			}
		}
		if err := atomicWriteFile(setPath, []byte(doc), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// ---------- 3. OpenClaw（~/.openclaw/openclaw.json · JSONC 保注释合并） ----------

func openclawHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("OPENCLAW_HOME")); env != "" {
		return env
	}
	return filepath.Join(homeDir(), ".openclaw")
}

func openclawConfigPath() string {
	return filepath.Join(openclawHomeDir(), "openclaw.json")
}

func detectOpenClawExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_OPENCLAW_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	return findManagedOrPathCLI("openclaw", ".cmd", ".exe", ".ps1")
}

func detectOpenClawInstalled() bool {
	return detectOpenClawExecutable() != "" || exists(openclawConfigPath()) || exists(openclawHomeDir())
}

func applyOpenClawPlatform(ep, apiKey, defaultModel string, models []string) error {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}
	p := openclawConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := backupOnce0600(p); err != nil {
		return err
	}

	modelList := ccsOrderedModelList(defaultModel, models)
	ocModels := make([]map[string]any, 0, len(modelList))
	for _, mid := range modelList {
		ocModels = append(ocModels, map[string]any{
			"id":            mid,
			"name":          "OHLAO · " + mid,
			"reasoning":     ccsIsReasoningModel(mid),
			"input":         []string{"text", "image"},
			"contextWindow": 200000,
			"maxTokens":     16384,
		})
	}
	ohlaoProv := map[string]any{
		"baseUrl": ep + "/v1",
		"apiKey":  apiKey,
		"api":     "openai-completions",
		"models":  ocModels,
	}

	doc := readFileString(p)
	modelsRaw, hasModels := ccsJSONCGetRawField(doc, "models")
	if !hasModels || strings.TrimSpace(modelsRaw) == "" {
		modelsRaw = "{}"
	}
	modelsRaw, err := ccsJSONCSetField(modelsRaw, "mode", "merge", "    ")
	if err != nil {
		return fmt.Errorf("更新 OpenClaw models.mode 失败: %w", err)
	}
	provsRaw, hasProvs := ccsJSONCGetRawField(modelsRaw, "providers")
	if !hasProvs || strings.TrimSpace(provsRaw) == "" {
		provsRaw = "{}"
	}
	nextProvs, err := ccsJSONCSetField(provsRaw, "ohlao", ohlaoProv, "      ")
	if err != nil {
		return fmt.Errorf("更新 OpenClaw models.providers.ohlao 失败: %w", err)
	}
	nextModels, err := ccsJSONCSetRawField(modelsRaw, "providers", nextProvs, "    ")
	if err != nil {
		return fmt.Errorf("更新 OpenClaw models.providers 失败: %w", err)
	}
	nextDoc, err := ccsJSONCSetRawField(doc, "models", nextModels, "  ")
	if err != nil {
		return fmt.Errorf("更新 OpenClaw openclaw.json 失败: %w", err)
	}
	return atomicWriteFile(p, []byte(nextDoc), 0o600)
}

func detectOpenClawConfigured() (configured bool, hasBak bool, detail string) {
	p := openclawConfigPath()
	hasBak = hasBackup(p)
	m, err := ccsReadJSONCMap(p)
	if err != nil {
		return false, hasBak, "未接入 OHLAO"
	}
	modelsObj, _ := m["models"].(map[string]any)
	provs, _ := modelsObj["providers"].(map[string]any)
	ohlao, _ := provs["ohlao"].(map[string]any)
	baseURL, _ := ohlao["baseUrl"].(string)
	apiKey, _ := ohlao["apiKey"].(string)
	if strings.TrimSpace(baseURL) != "" && strings.TrimSpace(apiKey) != "" && isOHLAOURL(baseURL) {
		return true, hasBak, "已写入 " + cleanHostForDetail(baseURL)
	}
	return false, hasBak, "未接入 OHLAO"
}

func restoreOpenClawPlatform() error {
	p := openclawConfigPath()
	if !exists(p) {
		return nil
	}
	bakRaw := readFileString(backupPath(p))
	bakModelsRaw, bakHadModels := ccsJSONCGetRawField(bakRaw, "models")
	bakHadProvs := false
	bakModeRaw := ""
	bakHadMode := false
	if bakHadModels {
		_, bakHadProvs = ccsJSONCGetRawField(bakModelsRaw, "providers")
		bakModeRaw, bakHadMode = ccsJSONCGetRawField(bakModelsRaw, "mode")
	}

	doc := readFileString(p)
	modelsRaw, hasModels := ccsJSONCGetRawField(doc, "models")
	if !hasModels {
		return nil
	}
	provsRaw, hasProvs := ccsJSONCGetRawField(modelsRaw, "providers")
	if hasProvs {
		nextProvs, err := ccsJSONCDeleteField(provsRaw, "ohlao")
		if err != nil {
			return err
		}
		_, _, provProps, perr := ccsJSONCParseObject(nextProvs)
		if perr == nil && len(provProps) == 0 && !bakHadProvs {
			modelsRaw, err = ccsJSONCDeleteField(modelsRaw, "providers")
		} else {
			modelsRaw, err = ccsJSONCSetRawField(modelsRaw, "providers", nextProvs, "    ")
		}
		if err != nil {
			return err
		}
	}
	if !bakHadModels {
		// 若原配置无 models 段，且移除 ohlao 后仅剩我们注入的 mode="merge"，则干净移除 models 段
		if _, _, mProps, merr := ccsJSONCParseObject(modelsRaw); merr == nil {
			if len(mProps) == 0 || (len(mProps) == 1 && mProps[0].key == "mode") {
				nextDoc, err := ccsJSONCDeleteField(doc, "models")
				if err != nil {
					return err
				}
				return atomicWriteFile(p, []byte(nextDoc), 0o600)
			}
		}
	} else if bakHadMode {
		if updated, merr := ccsJSONCSetRawField(modelsRaw, "mode", bakModeRaw, "    "); merr == nil {
			modelsRaw = updated
		}
	}
	nextDoc, err := ccsJSONCSetRawField(doc, "models", modelsRaw, "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(p, []byte(nextDoc), 0o600)
}

// ---------- 4. Factory Droid（~/.factory/settings.json · customModels 无损合并） ----------

func droidHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("FACTORY_HOME")); env != "" {
		return env
	}
	return filepath.Join(homeDir(), ".factory")
}

func droidSettingsPath() string {
	return filepath.Join(droidHomeDir(), "settings.json")
}

func detectDroidExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_DROID_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	return findManagedOrPathCLI("droid", ".cmd", ".exe", ".ps1")
}

func detectDroidInstalled() bool {
	return detectDroidExecutable() != "" || exists(droidSettingsPath()) || exists(droidHomeDir())
}

func isDroidOhlaoModelItem(pm map[string]any) bool {
	if dn, _ := pm["displayName"].(string); strings.HasPrefix(strings.TrimSpace(dn), "[OHLAO]") {
		return true
	}
	if id, _ := pm["id"].(string); strings.HasPrefix(strings.TrimSpace(id), "custom:OHLAO-") {
		return true
	}
	return false
}

func applyDroidPlatform(ep, apiKey, defaultModel, proto string, models []string) error {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}
	p := droidSettingsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := backupOnce0600(p); err != nil {
		return err
	}

	normProto := normalizePlatformProto(proto)
	modelList := ccsOrderedModelList(defaultModel, models)

	doc := readFileString(p)
	var kept []any
	if rawArr, ok := ccsJSONCGetRawField(doc, "customModels"); ok && strings.TrimSpace(rawArr) != "" {
		var existing []any
		if err := json.Unmarshal([]byte(ccsNormalizeJSONCToJSON(rawArr)), &existing); err != nil {
			return fmt.Errorf("解析 Droid customModels 失败: %w", err)
		}
		for _, item := range existing {
			if pm, ok2 := item.(map[string]any); ok2 && isDroidOhlaoModelItem(pm) {
				continue
			}
			kept = append(kept, item)
		}
	}

	for _, mid := range modelList {
		provType := "generic-chat-completion-api"
		baseURL := ep + "/v1"
		if normProto == "anthropic" || (normProto == "all" && strings.Contains(strings.ToLower(mid), "claude")) {
			provType = "anthropic"
			baseURL = ep
		}
		kept = append(kept, map[string]any{
			"model":           mid,
			"id":              "custom:OHLAO-" + mid,
			"displayName":     "[OHLAO] " + mid,
			"baseUrl":         baseURL,
			"apiKey":          apiKey,
			"provider":        provType,
			"maxOutputTokens": 64000,
		})
	}

	nextDoc, err := ccsJSONCSetField(doc, "customModels", kept, "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(p, []byte(nextDoc), 0o600)
}

func detectDroidConfigured() (configured bool, hasBak bool, detail string) {
	p := droidSettingsPath()
	hasBak = hasBackup(p)
	m, err := ccsReadJSONCMap(p)
	if err != nil {
		return false, hasBak, "未接入 OHLAO"
	}
	arr, ok := m["customModels"].([]any)
	if !ok {
		return false, hasBak, "未接入 OHLAO"
	}
	cnt := 0
	lastHost := ""
	for _, item := range arr {
		pm, ok2 := item.(map[string]any)
		if !ok2 || !isDroidOhlaoModelItem(pm) {
			continue
		}
		u, _ := pm["baseUrl"].(string)
		k, _ := pm["apiKey"].(string)
		if strings.TrimSpace(u) != "" && strings.TrimSpace(k) != "" && isOHLAOURL(u) {
			cnt++
			lastHost = cleanHostForDetail(u)
		}
	}
	if cnt > 0 {
		return true, hasBak, fmt.Sprintf("已写入 %d 个 [OHLAO] 模型 (%s)", cnt, lastHost)
	}
	return false, hasBak, "未接入 OHLAO"
}

func restoreDroidPlatform() error {
	p := droidSettingsPath()
	if !exists(p) {
		return nil
	}
	bakRaw := readFileString(backupPath(p))
	_, bakHadCustom := ccsJSONCGetRawField(bakRaw, "customModels")

	doc := readFileString(p)
	rawArr, ok := ccsJSONCGetRawField(doc, "customModels")
	if !ok || strings.TrimSpace(rawArr) == "" {
		return nil
	}
	var existing []any
	if err := json.Unmarshal([]byte(ccsNormalizeJSONCToJSON(rawArr)), &existing); err != nil {
		return err
	}
	kept := make([]any, 0, len(existing))
	for _, item := range existing {
		if pm, ok2 := item.(map[string]any); ok2 && isDroidOhlaoModelItem(pm) {
			continue
		}
		kept = append(kept, item)
	}
	var nextDoc string
	var err error
	if len(kept) == 0 && !bakHadCustom {
		nextDoc, err = ccsJSONCDeleteField(doc, "customModels")
	} else {
		nextDoc, err = ccsJSONCSetField(doc, "customModels", kept, "  ")
	}
	if err != nil {
		return err
	}
	return atomicWriteFile(p, []byte(nextDoc), 0o600)
}

// ---------- 5. Qwen Code（~/.qwen/settings.json · 无损合并与还原） ----------

func qwenHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("QWEN_HOME")); env != "" {
		return env
	}
	return filepath.Join(homeDir(), ".qwen")
}

func qwenSettingsPath() string {
	return filepath.Join(qwenHomeDir(), "settings.json")
}

func detectQwenExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_QWEN_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	return findManagedOrPathCLI("qwen", ".cmd", ".exe", ".ps1")
}

func detectQwenInstalled() bool {
	return detectQwenExecutable() != "" || exists(qwenSettingsPath()) || exists(qwenHomeDir())
}

func isQwenOhlaoProviderItem(pm map[string]any) bool {
	if name, _ := pm["name"].(string); strings.HasPrefix(strings.TrimSpace(name), "OHLAO ·") {
		return true
	}
	if u, _ := pm["baseUrl"].(string); strings.TrimSpace(u) != "" && isOHLAOURL(u) {
		return true
	}
	return false
}

func applyQwenPlatform(ep, apiKey, defaultModel string, models []string) error {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}
	p := qwenSettingsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := backupOnce0600(p); err != nil {
		return err
	}

	m, err := ccsReadJSONCMap(p)
	if err != nil {
		return err
	}

	modelList := ccsOrderedModelList(defaultModel, models)
	primaryModel := ""
	if len(modelList) > 0 {
		primaryModel = modelList[0]
	}
	baseURL := ep + "/v1"

	mpMap := ensureSubMap(m, "modelProviders")
	var nextOpenAI []any
	for _, mid := range modelList {
		nextOpenAI = append(nextOpenAI, map[string]any{
			"id":      mid,
			"name":    "OHLAO · " + mid,
			"baseUrl": baseURL,
			"envKey":  "OPENAI_API_KEY",
		})
	}
	if existingArr, ok := mpMap["openai"].([]any); ok {
		for _, item := range existingArr {
			if pm, ok2 := item.(map[string]any); ok2 && isQwenOhlaoProviderItem(pm) {
				continue
			}
			nextOpenAI = append(nextOpenAI, item)
		}
	}
	mpMap["openai"] = nextOpenAI

	envMap := ensureSubMap(m, "env")
	envMap["OPENAI_API_KEY"] = apiKey
	envMap["OPENAI_BASE_URL"] = baseURL
	if primaryModel != "" {
		envMap["OPENAI_MODEL"] = primaryModel
	}

	secMap := ensureSubMap(m, "security")
	authMap := ensureSubMap(secMap, "auth")
	authMap["selectedType"] = "openai"

	if primaryModel != "" {
		modelObj := ensureSubMap(m, "model")
		modelObj["name"] = primaryModel
	}

	return writeJSONMap(p, m)
}

func detectQwenConfigured() (configured bool, hasBak bool, detail string) {
	p := qwenSettingsPath()
	hasBak = hasBackup(p)
	m, err := ccsReadJSONCMap(p)
	if err != nil {
		return false, hasBak, "未接入 OHLAO"
	}
	envMap, _ := m["env"].(map[string]any)
	baseURL, _ := envMap["OPENAI_BASE_URL"].(string)
	apiKey, _ := envMap["OPENAI_API_KEY"].(string)
	if strings.TrimSpace(baseURL) != "" && strings.TrimSpace(apiKey) != "" && isOHLAOURL(baseURL) {
		return true, hasBak, "已写入 " + cleanHostForDetail(baseURL)
	}
	return false, hasBak, "未接入 OHLAO"
}

func restoreQwenPlatform() error {
	p := qwenSettingsPath()
	if !exists(p) {
		return nil
	}
	m, err := ccsReadJSONCMap(p)
	if err != nil {
		return err
	}
	var bakMap map[string]any
	if hasBackup(p) {
		bakMap, _ = ccsReadJSONCMap(backupPath(p))
	}

	if mpMap, ok := m["modelProviders"].(map[string]any); ok {
		if arr, ok2 := mpMap["openai"].([]any); ok2 {
			kept := make([]any, 0, len(arr))
			for _, item := range arr {
				if pm, ok3 := item.(map[string]any); ok3 && isQwenOhlaoProviderItem(pm) {
					continue
				}
				kept = append(kept, item)
			}
			if len(kept) == 0 {
				delete(mpMap, "openai")
			} else {
				mpMap["openai"] = kept
			}
		}
		if len(mpMap) == 0 {
			if bakMap == nil || bakMap["modelProviders"] == nil {
				delete(m, "modelProviders")
			}
		}
	}

	if envMap, ok := m["env"].(map[string]any); ok {
		var bakEnv map[string]any
		if bakMap != nil {
			bakEnv, _ = bakMap["env"].(map[string]any)
		}
		for _, k := range []string{"OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_MODEL"} {
			if bakEnv != nil {
				if origVal, existsOrig := bakEnv[k]; existsOrig {
					envMap[k] = origVal
					continue
				}
			}
			delete(envMap, k)
		}
		if len(envMap) == 0 && (bakMap == nil || bakMap["env"] == nil) {
			delete(m, "env")
		}
	}

	if secMap, ok := m["security"].(map[string]any); ok {
		if authMap, ok2 := secMap["auth"].(map[string]any); ok2 {
			var bakAuth map[string]any
			if bakMap != nil {
				if bs, ok3 := bakMap["security"].(map[string]any); ok3 {
					bakAuth, _ = bs["auth"].(map[string]any)
				}
			}
			if bakAuth != nil && bakAuth["selectedType"] != nil {
				authMap["selectedType"] = bakAuth["selectedType"]
			} else if cur, _ := authMap["selectedType"].(string); cur == "openai" {
				delete(authMap, "selectedType")
			}
			if len(authMap) == 0 && bakAuth == nil {
				delete(secMap, "auth")
			}
		}
		if len(secMap) == 0 && (bakMap == nil || bakMap["security"] == nil) {
			delete(m, "security")
		}
	}

	if modelObj, ok := m["model"].(map[string]any); ok {
		var bakModel map[string]any
		if bakMap != nil {
			bakModel, _ = bakMap["model"].(map[string]any)
		}
		if bakModel != nil && bakModel["name"] != nil {
			modelObj["name"] = bakModel["name"]
		} else {
			delete(modelObj, "name")
		}
		if len(modelObj) == 0 && bakModel == nil {
			delete(m, "model")
		}
	}

	return writeJSONMap(p, m)
}

// ---------- 6. CodeBuddy CLI（~/.codebuddy/models.json · vendor=="OHLAO" 无损合并） ----------

func codebuddyConfigDir() string {
	if env := strings.TrimSpace(os.Getenv("CODEBUDDY_CONFIG_DIR")); env != "" {
		return env
	}
	return filepath.Join(homeDir(), ".codebuddy")
}

func codebuddyModelsPath() string {
	return filepath.Join(codebuddyConfigDir(), "models.json")
}

func detectCodeBuddyExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_CODEBUDDY_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	return findManagedOrPathCLI("codebuddy", ".cmd", ".exe", ".ps1")
}

func detectCodeBuddyInstalled() bool {
	return detectCodeBuddyExecutable() != "" || exists(codebuddyModelsPath()) || exists(codebuddyConfigDir())
}

func isCodeBuddyOhlaoVendor(pm map[string]any) bool {
	v, _ := pm["vendor"].(string)
	return strings.EqualFold(strings.TrimSpace(v), "OHLAO")
}

func applyCodeBuddyPlatform(ep, apiKey, defaultModel string, models []string) error {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}
	p := codebuddyModelsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := backupOnce0600(p); err != nil {
		return err
	}

	modelList := ccsOrderedModelList(defaultModel, models)
	fullURL := ep + "/v1/chat/completions"

	doc := readFileString(p)
	var kept []any
	if rawArr, ok := ccsJSONCGetRawField(doc, "models"); ok && strings.TrimSpace(rawArr) != "" {
		var existing []any
		if err := json.Unmarshal([]byte(ccsNormalizeJSONCToJSON(rawArr)), &existing); err != nil {
			return fmt.Errorf("解析 CodeBuddy models.json 失败: %w", err)
		}
		for _, item := range existing {
			if pm, ok2 := item.(map[string]any); ok2 && isCodeBuddyOhlaoVendor(pm) {
				continue
			}
			kept = append(kept, item)
		}
	}

	for _, mid := range modelList {
		kept = append(kept, map[string]any{
			"id":               mid,
			"name":             "OHLAO · " + mid,
			"vendor":           "OHLAO",
			"apiKey":           apiKey,
			"url":              fullURL,
			"maxInputTokens":   200000,
			"maxOutputTokens":  16384,
			"supportsToolCall": true,
			"supportsImages":   true,
		})
	}

	nextDoc, err := ccsJSONCSetField(doc, "models", kept, "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(p, []byte(nextDoc), 0o600)
}

func detectCodeBuddyConfigured() (configured bool, hasBak bool, detail string) {
	p := codebuddyModelsPath()
	hasBak = hasBackup(p)
	m, err := ccsReadJSONCMap(p)
	if err != nil {
		return false, hasBak, "未接入 OHLAO"
	}
	arr, ok := m["models"].([]any)
	if !ok {
		return false, hasBak, "未接入 OHLAO"
	}
	for _, item := range arr {
		pm, ok2 := item.(map[string]any)
		if !ok2 || !isCodeBuddyOhlaoVendor(pm) {
			continue
		}
		u, _ := pm["url"].(string)
		k, _ := pm["apiKey"].(string)
		if strings.TrimSpace(u) != "" && strings.TrimSpace(k) != "" && isOHLAOURL(u) {
			return true, hasBak, "已写入 vendor=OHLAO (" + cleanHostForDetail(u) + ")"
		}
	}
	return false, hasBak, "未接入 OHLAO"
}

func restoreCodeBuddyPlatform() error {
	p := codebuddyModelsPath()
	if !exists(p) {
		return nil
	}
	bakRaw := readFileString(backupPath(p))
	_, bakHadModels := ccsJSONCGetRawField(bakRaw, "models")

	doc := readFileString(p)
	rawArr, ok := ccsJSONCGetRawField(doc, "models")
	if !ok || strings.TrimSpace(rawArr) == "" {
		return nil
	}
	var existing []any
	if err := json.Unmarshal([]byte(ccsNormalizeJSONCToJSON(rawArr)), &existing); err != nil {
		return err
	}
	kept := make([]any, 0, len(existing))
	for _, item := range existing {
		if pm, ok2 := item.(map[string]any); ok2 && isCodeBuddyOhlaoVendor(pm) {
			continue
		}
		kept = append(kept, item)
	}
	var nextDoc string
	var err error
	if len(kept) == 0 && !bakHadModels {
		nextDoc, err = ccsJSONCDeleteField(doc, "models")
	} else {
		nextDoc, err = ccsJSONCSetField(doc, "models", kept, "  ")
	}
	if err != nil {
		return err
	}
	return atomicWriteFile(p, []byte(nextDoc), 0o600)
}

// ---------- 7. Kimi Code（~/.kimi/config.toml · 保注释 TOML 段合并与还原） ----------

var kimiDefaultModelLineRe = regexp.MustCompile(`^(\s*)default_model\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)

func kimiHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("KIMI_HOME")); env != "" {
		return env
	}
	return filepath.Join(homeDir(), ".kimi")
}

func kimiConfigPath() string {
	return filepath.Join(kimiHomeDir(), "config.toml")
}

func detectPythonUserToolCLI(baseName string) string {
	var names []string
	if runtime.GOOS == "windows" {
		names = []string{baseName + ".exe", baseName + ".cmd", baseName + ".bat", baseName}
	} else {
		names = []string{baseName}
	}
	if p := findManagedOrPathCLI(baseName, ".exe", ".cmd", ".bat"); p != "" {
		return p
	}
	var dirs []string
	if ad := strings.TrimSpace(appData()); ad != "" {
		dirs = append(dirs, filepath.Join(ad, "uv", "tools", baseName, "Scripts"), filepath.Join(ad, "Python", "Scripts"))
	}
	if local := localAppDataRoot(); local != "" {
		dirs = append(dirs,
			filepath.Join(local, "uv", "tools", baseName, "Scripts"),
			filepath.Join(local, "pipx", "venvs", baseName, "Scripts"),
		)
	}
	for _, d := range dirs {
		for _, n := range names {
			cand := filepath.Join(d, n)
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
	}
	return ""
}

func detectKimiExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_KIMI_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	return detectPythonUserToolCLI("kimi")
}

func detectKimiInstalled() bool {
	return detectKimiExecutable() != "" || exists(kimiConfigPath()) || exists(kimiHomeDir())
}

func isKimiOhlaoTOMLSection(header string) bool {
	h := strings.TrimSpace(header)
	switch h {
	case "[providers.ohlao]", `[providers."ohlao"]`,
		"[models.ohlao-main]", `[models."ohlao-main"]`:
		return true
	default:
		return false
	}
}

func patchKimiTOML(content, endpoint, apiKey, model, restoreDefaultModel string, remove bool) string {
	norm := strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n")
	var lines []string
	if norm != "" {
		lines = strings.Split(norm, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}

	cleaned := make([]string, 0, len(lines))
	inOhlaoSec := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") && !strings.HasPrefix(trim, "#") {
			secHeader := trim
			if hashIdx := strings.IndexByte(secHeader, '#'); hashIdx > 0 {
				secHeader = strings.TrimSpace(secHeader[:hashIdx])
			}
			if isKimiOhlaoTOMLSection(secHeader) {
				inOhlaoSec = true
				continue
			}
			inOhlaoSec = false
		}
		if inOhlaoSec {
			continue
		}
		cleaned = append(cleaned, line)
	}

	firstSecIdx := len(cleaned)
	for i, line := range cleaned {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") && !strings.HasPrefix(trim, "#") {
			firstSecIdx = i
			break
		}
	}

	topLines := make([]string, 0, firstSecIdx+2)
	foundDefault := false
	for i := 0; i < firstSecIdx; i++ {
		line := cleaned[i]
		if m := kimiDefaultModelLineRe.FindStringSubmatch(line); len(m) == 4 {
			foundDefault = true
			if remove {
				if strings.Trim(m[2], `"'`) == "ohlao-main" {
					if restoreDefaultModel != "" && restoreDefaultModel != "ohlao-main" {
						topLines = append(topLines, fmt.Sprintf(`%sdefault_model = %s%s`, m[1], strconv.Quote(restoreDefaultModel), m[3]))
					}
					continue
				}
			} else {
				topLines = append(topLines, fmt.Sprintf(`%sdefault_model = "ohlao-main"%s`, m[1], m[3]))
				continue
			}
		}
		topLines = append(topLines, line)
	}

	if !remove && !foundDefault {
		insertAt := len(topLines)
		for insertAt > 0 && strings.TrimSpace(topLines[insertAt-1]) == "" {
			insertAt--
		}
		head := append([]string(nil), topLines[:insertAt]...)
		head = append(head, `default_model = "ohlao-main"`)
		head = append(head, topLines[insertAt:]...)
		topLines = head
	}

	merged := append(topLines, cleaned[firstSecIdx:]...)
	for len(merged) > 0 && strings.TrimSpace(merged[len(merged)-1]) == "" {
		merged = merged[:len(merged)-1]
	}

	if !remove {
		if len(merged) > 0 {
			merged = append(merged, "")
		}
		merged = append(merged,
			"[providers.ohlao]",
			`type = "openai_legacy"`,
			fmt.Sprintf("base_url = %s", strconv.Quote(endpoint+"/v1")),
			fmt.Sprintf("api_key = %s", strconv.Quote(apiKey)),
			"",
			"[models.ohlao-main]",
			`provider = "ohlao"`,
			fmt.Sprintf("model = %s", strconv.Quote(model)),
			"max_context_size = 200000",
		)
	}

	if len(merged) == 0 {
		return ""
	}
	return strings.Join(merged, "\n") + "\n"
}

func applyKimiPlatform(ep, apiKey, defaultModel string) error {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}
	model := strings.TrimSpace(defaultModel)
	if model == "" {
		model = "claude-sonnet-4-6"
	}

	p := kimiConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := backupOnce0600(p); err != nil {
		return err
	}
	next := patchKimiTOML(readFileString(p), ep, apiKey, model, "", false)
	return atomicWriteFile(p, []byte(next), 0o600)
}

func detectKimiConfigured() (configured bool, hasBak bool, detail string) {
	p := kimiConfigPath()
	hasBak = hasBackup(p)
	raw := readFileString(p)
	if raw == "" {
		return false, hasBak, "未接入 OHLAO"
	}
	if extractTopLevelTOMLField(raw, kimiDefaultModelLineRe) != "ohlao-main" {
		return false, hasBak, "未接入 OHLAO"
	}
	if !strings.Contains(raw, "[providers.ohlao]") || !strings.Contains(raw, "[models.ohlao-main]") {
		return false, hasBak, "未接入 OHLAO"
	}
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	inProv := false
	baseURL := ""
	apiKey := ""
	for _, line := range strings.Split(norm, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") && !strings.HasPrefix(trim, "#") {
			inProv = (trim == "[providers.ohlao]" || trim == `[providers."ohlao"]`)
			continue
		}
		if !inProv || trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if idx := strings.IndexByte(trim, '='); idx > 0 {
			k := strings.TrimSpace(trim[:idx])
			v := strings.Trim(strings.TrimSpace(trim[idx+1:]), `"'`)
			switch k {
			case "base_url":
				baseURL = v
			case "api_key":
				apiKey = v
			}
		}
	}
	if baseURL != "" && apiKey != "" && isOHLAOURL(baseURL) {
		return true, hasBak, "已配置 ohlao-main (" + cleanHostForDetail(baseURL) + ")"
	}
	return false, hasBak, "未接入 OHLAO"
}

func restoreKimiPlatform() error {
	p := kimiConfigPath()
	if !exists(p) {
		return nil
	}
	hadBak := hasBackup(p)
	restoreDef := ""
	if hadBak {
		restoreDef = extractTopLevelTOMLField(readFileString(backupPath(p)), kimiDefaultModelLineRe)
	}
	next := patchKimiTOML(readFileString(p), "", "", "", restoreDef, true)
	if strings.TrimSpace(next) == "" && !hadBak {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return atomicWriteFile(p, []byte(next), 0o600)
}

// ---------- 8. Aider（~/.aider.conf.yml · 保注释行级管理块写入与剥离） ----------

const (
	aiderManagedBegin = "# BEGIN OHLAO MANAGED"
	aiderManagedEnd   = "# END OHLAO MANAGED"
)

func aiderConfigPath() string {
	if env := strings.TrimSpace(os.Getenv("AIDER_CONF_PATH")); env != "" {
		return env
	}
	return filepath.Join(homeDir(), ".aider.conf.yml")
}

func detectAiderExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_AIDER_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	if p := detectPythonUserToolCLI("aider"); p != "" {
		return p
	}
	if _, err := exec.LookPath("aider"); err == nil {
		p, _ := exec.LookPath("aider")
		return p
	}
	return ""
}

func detectAiderInstalled() bool {
	return detectAiderExecutable() != "" || exists(aiderConfigPath())
}

func formatAiderYAMLScalar(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return `""`
	}
	if strings.ContainsAny(v, " \t\r\n#\"'{}[]&*!|>'%@`") ||
		strings.Contains(v, ": ") ||
		strings.HasSuffix(v, ":") {
		return strconv.Quote(v)
	}
	return v
}

func normalizeAiderOpenAIModel(m string) string {
	m = strings.TrimSpace(m)
	m = strings.TrimPrefix(m, "openai/")
	if m == "" {
		m = "claude-sonnet-4-6"
	}
	return "openai/" + m
}

func resolveAiderSmallModel(mainModel string) string {
	slots := claudeSlotsSnapshot()
	for _, k := range []string{"smallFast", "haiku"} {
		if v := strings.TrimSpace(slots[k]); v != "" {
			return normalizeAiderOpenAIModel(v)
		}
	}
	low := strings.ToLower(mainModel)
	if strings.Contains(low, "gpt") || strings.Contains(low, "o1") || strings.Contains(low, "o3") || strings.Contains(low, "o4") {
		return "openai/gpt-4o-mini"
	}
	return "openai/claude-haiku-4-5-20251001"
}

func patchAiderYAML(content, endpoint, apiKey, mainModel, weakModel string, remove bool) string {
	clean := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(clean, "\r\n") {
		nl = "\r\n"
	}
	norm := strings.ReplaceAll(clean, "\r\n", "\n")
	var lines []string
	if norm != "" {
		lines = strings.Split(norm, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}

	var kept []string
	inBlock := false
	inserted := false
	blockLines := []string{
		aiderManagedBegin,
		"openai-api-base: " + formatAiderYAMLScalar(endpoint+"/v1"),
		"openai-api-key: " + formatAiderYAMLScalar(apiKey),
		"model: " + formatAiderYAMLScalar(normalizeAiderOpenAIModel(mainModel)),
		"weak-model: " + formatAiderYAMLScalar(weakModel),
		aiderManagedEnd,
	}

	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == aiderManagedBegin {
			inBlock = true
			if !remove && !inserted {
				kept = append(kept, blockLines...)
				inserted = true
			}
			continue
		}
		if trim == aiderManagedEnd && inBlock {
			inBlock = false
			continue
		}
		if inBlock {
			continue
		}
		kept = append(kept, line)
	}

	if !remove && !inserted {
		if len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) != "" {
			kept = append(kept, "")
		}
		kept = append(kept, blockLines...)
	}

	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	if len(kept) == 0 {
		return ""
	}
	return strings.Join(kept, nl) + nl
}

func applyAiderPlatform(ep, apiKey, defaultModel string) error {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}
	mainModel := strings.TrimSpace(defaultModel)
	if mainModel == "" {
		mainModel = "claude-sonnet-4-6"
	}
	weakModel := resolveAiderSmallModel(mainModel)

	p := aiderConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := backupOnce0600(p); err != nil {
		return err
	}
	next := patchAiderYAML(readFileString(p), ep, apiKey, mainModel, weakModel, false)
	return atomicWriteFile(p, []byte(next), 0o600)
}

func detectAiderConfigured() (configured bool, hasBak bool, detail string) {
	p := aiderConfigPath()
	hasBak = hasBackup(p)
	raw := readFileString(p)
	if raw == "" {
		return false, hasBak, "未接入 OHLAO"
	}
	norm := strings.ReplaceAll(strings.TrimPrefix(raw, "\xEF\xBB\xBF"), "\r\n", "\n")
	inBlock := false
	apiBase := ""
	apiKey := ""
	for _, line := range strings.Split(norm, "\n") {
		trim := strings.TrimSpace(line)
		if trim == aiderManagedBegin {
			inBlock = true
			continue
		}
		if trim == aiderManagedEnd {
			inBlock = false
			continue
		}
		if !inBlock || trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if idx := strings.IndexByte(trim, ':'); idx > 0 {
			k := strings.TrimSpace(trim[:idx])
			v := strings.Trim(strings.TrimSpace(trim[idx+1:]), `"'`)
			switch k {
			case "openai-api-base":
				apiBase = v
			case "openai-api-key":
				apiKey = v
			}
		}
	}
	if apiBase != "" && apiKey != "" && isOHLAOURL(apiBase) {
		return true, hasBak, "已写入 " + cleanHostForDetail(apiBase)
	}
	return false, hasBak, "未接入 OHLAO"
}

func restoreAiderPlatform() error {
	p := aiderConfigPath()
	if !exists(p) {
		return nil
	}
	hadBak := hasBackup(p)
	next := patchAiderYAML(readFileString(p), "", "", "", "", true)
	if strings.TrimSpace(next) == "" && !hadBak {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return atomicWriteFile(p, []byte(next), 0o600)
}
