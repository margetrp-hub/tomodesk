package memory

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/addons"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

const (
	memoryRulesFileName   = "memory_rules.json"
	MemoryRuleMarkerStart = "<!-- OHLAO:GLOBAL_RULES:BEGIN -->"
	memoryRuleMarkerEnd   = "<!-- OHLAO:GLOBAL_RULES:END -->"
	memoryMaxRuleBytes    = 128 * 1024
	memoryStaleAge        = 14 * 24 * time.Hour
	memoryLargeLogBytes   = 5 * 1024 * 1024
)

var (
	MemoryHubMu    sync.Mutex
	memoryPresetRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-_]{0,63}$`)
)

// ---------- 1. 全局规则正本与多套预设跨端无损同步 ----------

type MemoryRulePreset struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Summary   string `json:"summary"`
	Content   string `json:"content"`
	BuiltIn   bool   `json:"builtIn"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

type memoryRulesStore struct {
	ActivePresetID string             `json:"activePresetId"`
	Presets        []MemoryRulePreset `json:"presets"`
}

type MemoryRuleTargetInfo struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Path           string `json:"path"`
	Installed      bool   `json:"installed"`
	Synced         bool   `json:"synced"`
	HasUserContent bool   `json:"hasUserContent"`
	SizeBytes      int64  `json:"sizeBytes"`
	UpdatedAt      int64  `json:"updatedAt,omitempty"`
}

var defaultMemoryRulePresets = []MemoryRulePreset{
	{
		ID:      "default-eng",
		Name:    "通用工程协作",
		Summary: "先查后改、小步验证、保留注释与原配置、禁止破坏性命令",
		BuiltIn: true,
		Content: strings.TrimSpace(`
## 全局工程协作约定
- 修改代码前先阅读相关上下文与现有实现，复用已有能力，避免重复造轮子。
- 保持改动最小且聚焦，保留原有注释与无关配置；修改后运行对应构建或测试验证。
- 禁止未经明确确认执行破坏性操作（如 force push、删库、批量清理未跟踪文件）。
- 回答简洁直接，给出文件路径与实测结果，不臆造未核验的事实。
`),
	},
	{
		ID:      "strict-review",
		Name:    "严格代码审查",
		Summary: "优先识别 P0/P1 安全、竞态、SSRF、密钥泄漏与边界条件缺陷",
		BuiltIn: true,
		Content: strings.TrimSpace(`
## 严格代码审查标准
- 审查时优先按严重程度分级（P0 阻断 / P1 重要 / P2 建议），直接指出文件与行号及最小复现路径。
- 重点核查：输入校验与 SSRF、路径穿越、密钥与令牌脱敏、并发锁与数据竞态、错误吞没及边界空值。
- 未亲自运行验证的结论必须显式标注，不以推测替代实测。
`),
	},
	{
		ID:      "lean-token",
		Name:    "精简省流模式",
		Summary: "控制上下文膨胀，按需分页读取文件，精简输出降低 Token 消耗",
		BuiltIn: true,
		Content: strings.TrimSpace(`
## 精简省流约定
- 检索大文件时优先精准定位行号再分片读取，避免整文件重复通读。
- 工具输出和最终回复保持精炼，避免大段复述已有代码或无信息量客套。
- 长任务阶段性沉淀关键决策，减少反复回溯导致的缓存失效。
`),
	},
}

func memoryRulesStorePath() string {
	return filepath.Join(sysutil.AppDataDir(), host.AppName(), memoryRulesFileName)
}

func loadMemoryRulesStoreLocked() memoryRulesStore {
	st := memoryRulesStore{
		ActivePresetID: "default-eng",
		Presets:        make([]MemoryRulePreset, 0, len(defaultMemoryRulePresets)),
	}
	byID := map[string]MemoryRulePreset{}
	for _, dp := range defaultMemoryRulePresets {
		byID[dp.ID] = dp
	}
	var disk memoryRulesStore
	if raw, err := os.ReadFile(memoryRulesStorePath()); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &disk)
	}
	if strings.TrimSpace(disk.ActivePresetID) != "" {
		st.ActivePresetID = strings.TrimSpace(disk.ActivePresetID)
	}
	// 内置预设始终存在（允许用户编辑其内容，但 BuiltIn 始终为 true 不可删）
	customs := make([]MemoryRulePreset, 0)
	for _, p := range disk.Presets {
		id := strings.TrimSpace(p.ID)
		if id == "" {
			continue
		}
		if def, isBuiltIn := byID[id]; isBuiltIn {
			p.BuiltIn = true
			if strings.TrimSpace(p.Name) == "" {
				p.Name = def.Name
			}
			byID[id] = p
		} else {
			p.BuiltIn = false
			customs = append(customs, p)
		}
	}
	for _, dp := range defaultMemoryRulePresets {
		st.Presets = append(st.Presets, byID[dp.ID])
	}
	st.Presets = append(st.Presets, customs...)
	return st
}

func saveMemoryRulesStoreLocked(st memoryRulesStore) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(memoryRulesStorePath(), raw, 0o600)
}

type memoryRuleTargetDef struct {
	ID   string
	Name string
}

var memoryRuleTargetOrder = []memoryRuleTargetDef{
	{ID: "claude", Name: "Claude Code"},
	{ID: "codex", Name: "Codex"},
	{ID: "gemini", Name: "Gemini CLI"},
	{ID: "antigravity", Name: "Antigravity"},
	{ID: "cursor", Name: "Cursor"},
	{ID: "opencode", Name: "OpenCode"},
	{ID: "qwen", Name: "Qwen Code"},
	{ID: "codebuddy", Name: "CodeBuddy CLI"},
}

func memoryRuleTargetPath(targetID string) string {
	home := clientpaths.HomeDir()
	switch targetID {
	case "claude":
		return filepath.Join(home, ".claude", "CLAUDE.md")
	case "codex":
		return filepath.Join(clientpaths.CodexHomeDir(), "AGENTS.md")
	case "gemini":
		return filepath.Join(clientpaths.GeminiDir(), "GEMINI.md")
	case "antigravity":
		return filepath.Join(home, ".gemini", "antigravity", "rules", "ohlao-global.md")
	case "cursor":
		return filepath.Join(home, ".cursor", "rules", "ohlao-global.mdc")
	case "opencode":
		return filepath.Join(filepath.Dir(clientpaths.OpenCodeConfigPath()), "AGENTS.md")
	case "qwen":
		return filepath.Join(filepath.Dir(clientpaths.QwenSettingsPath()), "QWEN.md")
	case "codebuddy":
		return filepath.Join(filepath.Dir(clientpaths.CodeBuddyModelsPath()), "CODEBUDDY.md")
	}
	return ""
}

func memoryRuleTargetInstalled(targetID string) bool {
	p := memoryRuleTargetPath(targetID)
	if p == "" {
		return false
	}
	if fsutil.Exists(p) {
		return true
	}
	home := clientpaths.HomeDir()
	switch targetID {
	case "claude":
		return fsutil.Exists(filepath.Join(home, ".claude"))
	case "codex":
		return fsutil.Exists(clientpaths.CodexHomeDir())
	case "gemini":
		return fsutil.Exists(clientpaths.GeminiDir())
	case "antigravity":
		return fsutil.Exists(filepath.Join(home, ".gemini", "antigravity")) || host.ResolveAGDir() != ""
	case "cursor":
		return fsutil.Exists(filepath.Join(home, ".cursor"))
	case "opencode":
		return fsutil.Exists(filepath.Dir(clientpaths.OpenCodeConfigPath())) || deps.DetectPlatformInstalled("opencode")
	case "qwen":
		return fsutil.Exists(filepath.Dir(clientpaths.QwenSettingsPath())) || deps.DetectPlatformInstalled("qwen")
	case "codebuddy":
		return fsutil.Exists(filepath.Dir(clientpaths.CodeBuddyModelsPath())) || deps.DetectPlatformInstalled("codebuddy")
	}
	return false
}

func hasMemoryRuleMarker(content string) bool {
	s := strings.Index(content, MemoryRuleMarkerStart)
	if s < 0 {
		return false
	}
	return strings.Index(content[s:], memoryRuleMarkerEnd) > 0
}

func stripMemoryRuleMarker(content string) string {
	norm := strings.ReplaceAll(content, "\r\n", "\n")
	s := strings.Index(norm, MemoryRuleMarkerStart)
	if s < 0 {
		return norm
	}
	eRel := strings.Index(norm[s:], memoryRuleMarkerEnd)
	if eRel < 0 {
		return norm
	}
	e := s + eRel + len(memoryRuleMarkerEnd)
	before := strings.TrimRight(norm[:s], "\n")
	after := strings.TrimLeft(norm[e:], "\n")
	if before == "" && after == "" {
		return ""
	}
	if before == "" {
		return after
	}
	if after == "" {
		return before + "\n"
	}
	return before + "\n\n" + after
}

func mergeMemoryRuleMarker(existing, ruleBody string) string {
	cleaned := stripMemoryRuleMarker(existing)
	body := strings.TrimSpace(strings.ReplaceAll(ruleBody, "\r\n", "\n"))
	if body == "" {
		return cleaned
	}
	block := MemoryRuleMarkerStart + "\n" + body + "\n" + memoryRuleMarkerEnd + "\n"
	if strings.TrimSpace(cleaned) == "" {
		return block
	}
	return strings.TrimRight(cleaned, "\n") + "\n\n" + block
}

func CollectMemoryRuleTargets() []MemoryRuleTargetInfo {
	out := make([]MemoryRuleTargetInfo, 0, len(memoryRuleTargetOrder))
	for _, def := range memoryRuleTargetOrder {
		p := memoryRuleTargetPath(def.ID)
		info := MemoryRuleTargetInfo{
			ID:        def.ID,
			Name:      def.Name,
			Path:      p,
			Installed: memoryRuleTargetInstalled(def.ID),
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			info.SizeBytes = st.Size()
			info.UpdatedAt = st.ModTime().Unix()
			raw := fsutil.ReadFileString(p)
			info.Synced = hasMemoryRuleMarker(raw)
			info.HasUserContent = strings.TrimSpace(stripMemoryRuleMarker(raw)) != ""
		}
		out = append(out, info)
	}
	return out
}

func extractMemoryRuleMarker(content string) string {
	norm := strings.ReplaceAll(content, "\r\n", "\n")
	s := strings.Index(norm, MemoryRuleMarkerStart)
	if s < 0 {
		return ""
	}
	eRel := strings.Index(norm[s:], memoryRuleMarkerEnd)
	if eRel < 0 {
		return ""
	}
	inner := norm[s+len(MemoryRuleMarkerStart) : s+eRel]
	return strings.TrimSpace(inner)
}

func HandleMemoryRulesRead(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	tid := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("target")))
	p := memoryRuleTargetPath(tid)
	if p == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的规则目标客户端：" + tid})
		return
	}
	var defName string
	for _, d := range memoryRuleTargetOrder {
		if d.ID == tid {
			defName = d.Name
			break
		}
	}
	raw := ""
	var sizeBytes int64
	var updatedAt int64
	fileExists := false
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		fileExists = true
		sizeBytes = st.Size()
		updatedAt = st.ModTime().Unix()
		if st.Size() <= 2*memoryMaxRuleBytes {
			raw = fsutil.ReadFileString(p)
		} else if b, rerr := os.ReadFile(p); rerr == nil {
			raw = string(b[:2*memoryMaxRuleBytes])
		}
	}

	// 若为 Antigravity，同步附带检测全局入口 ~/.gemini/GEMINI.md 及 ~/.gemini/antigravity/rules/ 下其他规则文件
	type relatedRuleFile struct {
		Name      string `json:"name"`
		Path      string `json:"path"`
		SizeBytes int64  `json:"sizeBytes"`
	}
	var related []relatedRuleFile
	if tid == "antigravity" {
		gemGlobal := filepath.Join(clientpaths.GeminiDir(), "GEMINI.md")
		if st, err := os.Stat(gemGlobal); err == nil && !st.IsDir() {
			related = append(related, relatedRuleFile{Name: "全局共享入口 (GEMINI.md)", Path: gemGlobal, SizeBytes: st.Size()})
		}
		rulesDir := filepath.Dir(p)
		if ents, err := os.ReadDir(rulesDir); err == nil {
			for _, ent := range ents {
				if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".md") {
					continue
				}
				full := filepath.Join(rulesDir, ent.Name())
				if strings.EqualFold(filepath.Clean(full), filepath.Clean(p)) {
					continue
				}
				if info, ierr := ent.Info(); ierr == nil {
					related = append(related, relatedRuleFile{Name: ent.Name(), Path: full, SizeBytes: info.Size()})
				}
			}
		}
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"target":       tid,
		"name":         defName,
		"path":         p,
		"exists":       fileExists,
		"installed":    memoryRuleTargetInstalled(tid),
		"sizeBytes":    sizeBytes,
		"updatedAt":    updatedAt,
		"hasBackup":    fsutil.Exists(fsutil.BackupPath(p)),
		"synced":       hasMemoryRuleMarker(raw),
		"rawContent":   raw,
		"userContent":  stripMemoryRuleMarker(raw),
		"syncedBlock":  extractMemoryRuleMarker(raw),
		"relatedFiles": related,
	})
}

func HandleMemoryRulesWriteTarget(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Target  string `json:"target"`
		Content string `json:"content"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 2*memoryMaxRuleBytes+8192)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	if len(req.Content) > 2*memoryMaxRuleBytes {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "规则正文超过 256 KB 上限"})
		return
	}
	tid := strings.ToLower(strings.TrimSpace(req.Target))
	p := memoryRuleTargetPath(tid)
	if p == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的规则目标客户端：" + tid})
		return
	}

	MemoryHubMu.Lock()
	defer MemoryHubMu.Unlock()
	if fsutil.Exists(p) {
		addons.EnsureMCPConfigBackup(p)
	}
	norm := strings.ReplaceAll(req.Content, "\r\n", "\n")
	if strings.TrimSpace(norm) == "" {
		if fsutil.Exists(p) {
			if err := os.Remove(p); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
	} else {
		if !strings.HasSuffix(norm, "\n") {
			norm += "\n"
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := fsutil.AtomicWriteFile(p, []byte(norm), 0o600); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
	}
	host.EmitLog("已保存 "+tid+" 原生全局规则文件", "ok")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"target":      tid,
		"path":        p,
		"rawContent":  norm,
		"userContent": stripMemoryRuleMarker(norm),
		"syncedBlock": extractMemoryRuleMarker(norm),
		"synced":      hasMemoryRuleMarker(norm),
		"targets":     CollectMemoryRuleTargets(),
	})
}

func HandleMemoryRulesOpen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Target string `json:"target"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	p := memoryRuleTargetPath(strings.ToLower(strings.TrimSpace(req.Target)))
	if p == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的目标客户端"})
		return
	}
	dir := filepath.Dir(p)
	_ = os.MkdirAll(dir, 0o755)
	if !textutil.IsRunningUnderGoTest() {
		host.OpenFolder(dir)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "dir": dir})
}

func HandleMemoryRulesState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	MemoryHubMu.Lock()
	st := loadMemoryRulesStoreLocked()
	targets := CollectMemoryRuleTargets()
	MemoryHubMu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"presets":        st.Presets,
		"activePresetId": st.ActivePresetID,
		"targets":        targets,
	})
}

func HandleMemoryRulesSave(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Summary string `json:"summary"`
		Content string `json:"content"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, memoryMaxRuleBytes+8192)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	if len(req.Content) > memoryMaxRuleBytes {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "规则正文超过 128 KB 上限"})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "预设名称不能为空"})
		return
	}

	MemoryHubMu.Lock()
	defer MemoryHubMu.Unlock()
	st := loadMemoryRulesStoreLocked()
	id := strings.ToLower(strings.TrimSpace(req.ID))
	now := time.Now().Unix()
	if id == "" {
		id = fmt.Sprintf("custom-%d", time.Now().UnixNano())
	} else if !memoryPresetRe.MatchString(id) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "预设 ID 格式无效"})
		return
	}
	found := false
	for i := range st.Presets {
		if st.Presets[i].ID == id {
			st.Presets[i].Name = name
			st.Presets[i].Summary = strings.TrimSpace(req.Summary)
			st.Presets[i].Content = strings.TrimSpace(req.Content)
			st.Presets[i].UpdatedAt = now
			found = true
			break
		}
	}
	if !found {
		st.Presets = append(st.Presets, MemoryRulePreset{
			ID:        id,
			Name:      name,
			Summary:   strings.TrimSpace(req.Summary),
			Content:   strings.TrimSpace(req.Content),
			BuiltIn:   false,
			UpdatedAt: now,
		})
	}
	st.ActivePresetID = id
	if err := saveMemoryRulesStoreLocked(st); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"id":             id,
		"presets":        st.Presets,
		"activePresetId": st.ActivePresetID,
		"targets":        CollectMemoryRuleTargets(),
	})
}

func HandleMemoryRulesSync(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		PresetID string   `json:"presetId"`
		Content  *string  `json:"content"`
		Targets  []string `json:"targets"`
		Clear    bool     `json:"clear"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, memoryMaxRuleBytes+8192)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}

	MemoryHubMu.Lock()
	defer MemoryHubMu.Unlock()
	st := loadMemoryRulesStoreLocked()

	body := ""
	if !req.Clear {
		if req.Content != nil {
			if len(*req.Content) > memoryMaxRuleBytes {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "规则正文超过 128 KB 上限"})
				return
			}
			body = strings.TrimSpace(*req.Content)
		} else {
			pid := strings.TrimSpace(req.PresetID)
			if pid == "" {
				pid = st.ActivePresetID
			}
			for _, p := range st.Presets {
				if p.ID == pid {
					body = p.Content
					st.ActivePresetID = pid
					break
				}
			}
		}
		if req.PresetID != "" {
			st.ActivePresetID = strings.TrimSpace(req.PresetID)
			_ = saveMemoryRulesStoreLocked(st)
		}
	}

	targetIDs := make([]string, 0, len(memoryRuleTargetOrder))
	if len(req.Targets) > 0 {
		for _, raw := range req.Targets {
			tid := strings.ToLower(strings.TrimSpace(raw))
			if memoryRuleTargetPath(tid) != "" {
				targetIDs = append(targetIDs, tid)
			}
		}
	} else {
		for _, def := range memoryRuleTargetOrder {
			if memoryRuleTargetInstalled(def.ID) {
				targetIDs = append(targetIDs, def.ID)
			}
		}
	}
	if len(targetIDs) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请至少选择 1 个同步目标客户端"})
		return
	}

	synced := make([]string, 0, len(targetIDs))
	for _, tid := range targetIDs {
		p := memoryRuleTargetPath(tid)
		if fsutil.Exists(p) {
			addons.EnsureMCPConfigBackup(p)
		}
		cur := fsutil.ReadFileString(p)
		next := mergeMemoryRuleMarker(cur, body)
		if strings.TrimSpace(next) == "" {
			if fsutil.Exists(p) {
				_ = os.Remove(p)
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
				return
			}
			if err := fsutil.AtomicWriteFile(p, []byte(next), 0o600); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		synced = append(synced, tid)
	}

	if req.Clear || body == "" {
		host.EmitLog("已从 "+strings.Join(synced, "、")+" 无损清除全局规则标记块", "dim")
	} else {
		host.EmitLog("已无损同步全局规则至 "+strings.Join(synced, "、"), "ok")
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"synced":         synced,
		"activePresetId": st.ActivePresetID,
		"targets":        CollectMemoryRuleTargets(),
	})
}

func HandleMemoryRulesDelete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		ID string `json:"id"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	id := strings.TrimSpace(req.ID)
	MemoryHubMu.Lock()
	defer MemoryHubMu.Unlock()
	st := loadMemoryRulesStoreLocked()
	kept := make([]MemoryRulePreset, 0, len(st.Presets))
	found := false
	for _, p := range st.Presets {
		if p.ID == id {
			if p.BuiltIn {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "内置默认预设不可删除"})
				return
			}
			found = true
			continue
		}
		kept = append(kept, p)
	}
	if !found {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应的自定义预设"})
		return
	}
	st.Presets = kept
	if st.ActivePresetID == id {
		st.ActivePresetID = "default-eng"
	}
	if err := saveMemoryRulesStoreLocked(st); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"id":             id,
		"presets":        st.Presets,
		"activePresetId": st.ActivePresetID,
	})
}

// ---------- 2. 跨端共享本地持久记忆库（Memory MCP） ----------

type MemoryMCPEngineStatus struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Desc       string          `json:"desc"`
	Command    string          `json:"command"`
	Args       []string        `json:"args"`
	Clients    map[string]bool `json:"clients"`
	AnyEnabled bool            `json:"anyEnabled"`
}

func SharedMemoryGraphFilePath() string {
	return filepath.Join(sysutil.AppDataDir(), host.AppName(), "memory", "knowledge-graph.json")
}

func inspectSharedMemoryGraph() (sizeBytes int64, entityCount int, relationCount int) {
	p := SharedMemoryGraphFilePath()
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return 0, 0, 0
	}
	sizeBytes = st.Size()
	raw, err := os.ReadFile(p)
	if err != nil || len(raw) == 0 {
		return sizeBytes, 0, 0
	}
	// @modelcontextprotocol/server-memory 使用 JSONL（每行一个 entity/relation 对象）或 JSON 对象
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(t), &obj) != nil {
			continue
		}
		typ, _ := obj["type"].(string)
		switch strings.ToLower(typ) {
		case "entity":
			entityCount++
		case "relation":
			relationCount++
		}
	}
	if entityCount == 0 && relationCount == 0 {
		var doc struct {
			Entities  []any `json:"entities"`
			Relations []any `json:"relations"`
		}
		if json.Unmarshal(raw, &doc) == nil {
			entityCount = len(doc.Entities)
			relationCount = len(doc.Relations)
		}
	}
	return sizeBytes, entityCount, relationCount
}

func memoryMCPSpecForEngine(engineID string) (addons.MCPServerSpec, bool) {
	switch engineID {
	case "memory":
		return addons.MCPServerSpec{
			Name:      "memory",
			Transport: "stdio",
			Command:   "npx",
			Args:      []string{"-y", "@modelcontextprotocol/server-memory"},
			Env:       map[string]string{"MEMORY_FILE_PATH": SharedMemoryGraphFilePath()},
			Enabled:   true,
		}, true
	case "claude-mem":
		return addons.MCPServerSpec{
			Name:      "claude-mem",
			Transport: "stdio",
			Command:   "npx",
			Args:      []string{"-y", "claude-mem", "mcp"},
			Enabled:   true,
		}, true
	}
	return addons.MCPServerSpec{}, false
}

func collectMemoryMCPStatusLocked() (engines []MemoryMCPEngineStatus, clients []addons.MCPClientMeta, graphPath string, graphBytes int64, entities int, relations int) {
	clients = addons.CollectMCPClientsMeta()
	defs := []struct{ id, name, desc string }{
		{"memory", "全端共享知识图谱 (Memory MCP)", "官方零云端本地持久化记忆，6 个客户端共享同一份 knowledge-graph.json"},
		{"claude-mem", "Claude-Mem 跨端记忆", "社区跨会话持久化记忆压缩引擎（按需启停）"},
	}
	engines = make([]MemoryMCPEngineStatus, 0, len(defs))
	for _, d := range defs {
		spec, _ := memoryMCPSpecForEngine(d.id)
		cMap := map[string]bool{}
		anyOn := false
		for _, cid := range addons.MCPClientOrder {
			if s, ok := addons.ReadClientMCPServers(cid)[d.id]; ok && s.Enabled {
				cMap[cid] = true
				anyOn = true
			}
		}
		engines = append(engines, MemoryMCPEngineStatus{
			ID:         d.id,
			Name:       d.name,
			Desc:       d.desc,
			Command:    spec.Command,
			Args:       spec.Args,
			Clients:    cMap,
			AnyEnabled: anyOn,
		})
	}
	graphPath = SharedMemoryGraphFilePath()
	graphBytes, entities, relations = inspectSharedMemoryGraph()
	return engines, clients, graphPath, graphBytes, entities, relations
}

func HandleMemoryMCPStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	addons.MCPHubMu.Lock()
	engines, clients, graphPath, graphBytes, entities, relations := collectMemoryMCPStatusLocked()
	addons.MCPHubMu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"engines":        engines,
		"graphPath":      graphPath,
		"graphSizeBytes": graphBytes,
		"entityCount":    entities,
		"relationCount":  relations,
		"clients":        clients,
	})
}

func HandleMemoryMCPToggle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Engine  string   `json:"engine"`
		Clients []string `json:"clients"`
		Enabled bool     `json:"enabled"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	engID := strings.ToLower(strings.TrimSpace(req.Engine))
	spec, ok := memoryMCPSpecForEngine(engID)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "仅支持 memory / claude-mem 持久记忆引擎"})
		return
	}

	addons.MCPHubMu.Lock()
	defer addons.MCPHubMu.Unlock()

	targets := make([]string, 0, len(addons.MCPClientOrder))
	if len(req.Clients) > 0 {
		for _, rawC := range req.Clients {
			cid := strings.ToLower(strings.TrimSpace(rawC))
			if addons.IsValidMCPClientID(cid) {
				targets = append(targets, cid)
			}
		}
	} else {
		for _, cid := range addons.MCPClientOrder {
			if addons.MCPClientInstalled(cid) {
				targets = append(targets, cid)
			}
		}
	}
	if len(targets) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请至少选择 1 个目标客户端"})
		return
	}

	if req.Enabled && engID == "memory" {
		_ = os.MkdirAll(filepath.Dir(SharedMemoryGraphFilePath()), 0o755)
	}
	for _, cid := range targets {
		if req.Enabled {
			if err := addons.WriteClientMCPServer(cid, spec); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
				return
			}
		} else {
			addons.RemoveClientMCPServer(cid, engID)
		}
	}

	engines, clients, graphPath, graphBytes, entities, relations := collectMemoryMCPStatusLocked()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"engine":         engID,
		"engines":        engines,
		"graphPath":      graphPath,
		"graphSizeBytes": graphBytes,
		"entityCount":    entities,
		"relationCount":  relations,
		"clients":        clients,
	})
}

// ---------- 2b. 共享知识图谱读写管理 & 各端原生持久记忆发现 ----------

type MemoryGraphEntity struct {
	Name         string   `json:"name"`
	EntityType   string   `json:"entityType"`
	Observations []string `json:"observations"`
}

type MemoryGraphRelation struct {
	From         string `json:"from"`
	To           string `json:"to"`
	RelationType string `json:"relationType"`
}

func ReadSharedMemoryGraphDoc() (entities []MemoryGraphEntity, relations []MemoryGraphRelation, sizeBytes int64, fileExists bool) {
	entities = make([]MemoryGraphEntity, 0)
	relations = make([]MemoryGraphRelation, 0)
	p := SharedMemoryGraphFilePath()
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return entities, relations, 0, false
	}
	fileExists = true
	sizeBytes = st.Size()
	raw, err := os.ReadFile(p)
	if err != nil || len(raw) == 0 {
		return entities, relations, sizeBytes, true
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(t), &obj) != nil {
			continue
		}
		typ, _ := obj["type"].(string)
		switch strings.ToLower(typ) {
		case "entity":
			var ent MemoryGraphEntity
			if json.Unmarshal([]byte(t), &ent) == nil && strings.TrimSpace(ent.Name) != "" {
				if ent.Observations == nil {
					ent.Observations = []string{}
				}
				entities = append(entities, ent)
			}
		case "relation":
			var rel MemoryGraphRelation
			if json.Unmarshal([]byte(t), &rel) == nil && strings.TrimSpace(rel.From) != "" && strings.TrimSpace(rel.To) != "" {
				relations = append(relations, rel)
			}
		}
	}
	if len(entities) == 0 && len(relations) == 0 {
		var doc struct {
			Entities  []MemoryGraphEntity   `json:"entities"`
			Relations []MemoryGraphRelation `json:"relations"`
		}
		if json.Unmarshal(raw, &doc) == nil {
			if doc.Entities != nil {
				entities = doc.Entities
			}
			if doc.Relations != nil {
				relations = doc.Relations
			}
		}
	}
	return entities, relations, sizeBytes, true
}

func WriteSharedMemoryGraphDoc(entities []MemoryGraphEntity, relations []MemoryGraphRelation) error {
	p := SharedMemoryGraphFilePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	var sb strings.Builder
	for _, ent := range entities {
		rec := map[string]any{
			"type":         "entity",
			"name":         ent.Name,
			"entityType":   textutil.FirstNonEmpty(ent.EntityType, "note"),
			"observations": ent.Observations,
		}
		b, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	for _, rel := range relations {
		rec := map[string]any{
			"type":         "relation",
			"from":         rel.From,
			"to":           rel.To,
			"relationType": textutil.FirstNonEmpty(rel.RelationType, "relates_to"),
		}
		b, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	return fsutil.AtomicWriteFile(p, []byte(sb.String()), 0o600)
}

func HandleMemoryGraphRead(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	MemoryHubMu.Lock()
	entities, relations, sizeBytes, fileExists := ReadSharedMemoryGraphDoc()
	MemoryHubMu.Unlock()
	p := SharedMemoryGraphFilePath()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"path":          p,
		"dir":           filepath.Dir(p),
		"exists":        fileExists,
		"sizeBytes":     sizeBytes,
		"entityCount":   len(entities),
		"relationCount": len(relations),
		"entities":      entities,
		"relations":     relations,
	})
}

func HandleMemoryGraphAdd(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Name         string   `json:"name"`
		EntityType   string   `json:"entityType"`
		Observations []string `json:"observations"`
		Observation  string   `json:"observation"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "记忆标题（实体名）不能为空"})
		return
	}
	obs := make([]string, 0, len(req.Observations)+1)
	for _, s := range req.Observations {
		if t := strings.TrimSpace(s); t != "" {
			obs = append(obs, t)
		}
	}
	if t := strings.TrimSpace(req.Observation); t != "" {
		obs = append(obs, t)
	}
	if len(obs) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请至少填写 1 条记忆内容"})
		return
	}
	et := textutil.FirstNonEmpty(strings.TrimSpace(req.EntityType), "preference")

	MemoryHubMu.Lock()
	defer MemoryHubMu.Unlock()
	entities, relations, _, _ := ReadSharedMemoryGraphDoc()
	merged := false
	for i := range entities {
		if strings.EqualFold(entities[i].Name, name) {
			if strings.TrimSpace(req.EntityType) != "" {
				entities[i].EntityType = et
			}
			for _, o := range obs {
				dup := false
				for _, cur := range entities[i].Observations {
					if cur == o {
						dup = true
						break
					}
				}
				if !dup {
					entities[i].Observations = append(entities[i].Observations, o)
				}
			}
			merged = true
			break
		}
	}
	if !merged {
		entities = append(entities, MemoryGraphEntity{
			Name:         name,
			EntityType:   et,
			Observations: obs,
		})
	}
	if err := WriteSharedMemoryGraphDoc(entities, relations); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	entities, relations, sizeBytes, fileExists := ReadSharedMemoryGraphDoc()
	host.EmitLog("已写入跨端共享记忆："+name, "ok")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"path":          SharedMemoryGraphFilePath(),
		"dir":           filepath.Dir(SharedMemoryGraphFilePath()),
		"exists":        fileExists,
		"sizeBytes":     sizeBytes,
		"entityCount":   len(entities),
		"relationCount": len(relations),
		"entities":      entities,
		"relations":     relations,
	})
}

func HandleMemoryGraphDelete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Name string `json:"name"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	target := strings.TrimSpace(req.Name)
	if target == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少要删除的记忆实体名称"})
		return
	}
	MemoryHubMu.Lock()
	defer MemoryHubMu.Unlock()
	entities, relations, _, _ := ReadSharedMemoryGraphDoc()
	keptEnts := make([]MemoryGraphEntity, 0, len(entities))
	found := false
	for _, e := range entities {
		if strings.EqualFold(e.Name, target) {
			found = true
			continue
		}
		keptEnts = append(keptEnts, e)
	}
	if !found {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应的记忆实体"})
		return
	}
	keptRels := make([]MemoryGraphRelation, 0, len(relations))
	for _, rel := range relations {
		if strings.EqualFold(rel.From, target) || strings.EqualFold(rel.To, target) {
			continue
		}
		keptRels = append(keptRels, rel)
	}
	if err := WriteSharedMemoryGraphDoc(keptEnts, keptRels); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	entities, relations, sizeBytes, fileExists := ReadSharedMemoryGraphDoc()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"path":          SharedMemoryGraphFilePath(),
		"dir":           filepath.Dir(SharedMemoryGraphFilePath()),
		"exists":        fileExists,
		"sizeBytes":     sizeBytes,
		"entityCount":   len(entities),
		"relationCount": len(relations),
		"entities":      entities,
		"relations":     relations,
	})
}

func HandleMemoryGraphOpen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	dir := filepath.Dir(SharedMemoryGraphFilePath())
	_ = os.MkdirAll(dir, 0o755)
	if !textutil.IsRunningUnderGoTest() {
		host.OpenFolder(dir)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "dir": dir, "path": SharedMemoryGraphFilePath()})
}

type NativeMemoryFileItem struct {
	ID         string `json:"id"`
	ClientID   string `json:"clientId"`
	ClientName string `json:"clientName"`
	Name       string `json:"name"`
	Title      string `json:"title,omitempty"`
	Excerpt    string `json:"excerpt,omitempty"`
	RelPath    string `json:"relPath"`
	Path       string `json:"path"`
	Kind       string `json:"kind"` // "memory" | "summary" | "knowledge" | "automation" | "rule"
	SizeBytes  int64  `json:"sizeBytes"`
	UpdatedAt  int64  `json:"updatedAt"`
}

func extractNativeMemoryPreview(fullPath, fallbackName string) (string, string) {
	base := filepath.Base(fullPath)
	lowBase := strings.ToLower(base)
	friendly := fallbackName
	switch lowBase {
	case "memory.md":
		friendly = "长期核心记忆 (MEMORY.md)"
	case "memory_summary.md":
		friendly = "压缩记忆摘要 (memory_summary.md)"
	case "raw_memories.md":
		friendly = "原始提炼记忆库 (raw_memories.md)"
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return friendly, ""
	}
	defer f.Close()
	buf := make([]byte, 4096)
	n, _ := f.Read(buf)
	if n <= 0 {
		return friendly, ""
	}
	text := strings.ReplaceAll(string(buf[:n]), "\r\n", "\n")
	if strings.HasSuffix(lowBase, ".json") {
		var meta struct {
			Title   string `json:"title"`
			Summary string `json:"summary"`
		}
		if json.Unmarshal([]byte(text), &meta) == nil {
			if strings.TrimSpace(meta.Title) != "" {
				friendly = strings.TrimSpace(meta.Title)
			}
			return friendly, strings.TrimSpace(meta.Summary)
		}
		return friendly, ""
	}
	title := friendly
	excerpt := ""
	inFrontmatter := false
	for idx, line := range strings.Split(text, "\n") {
		trim := strings.TrimSpace(line)
		if idx == 0 && trim == "---" {
			inFrontmatter = true
			continue
		}
		if inFrontmatter {
			if trim == "---" {
				inFrontmatter = false
			}
			continue
		}
		if trim == "" || strings.HasPrefix(trim, "```") {
			continue
		}
		if strings.HasPrefix(trim, "#") {
			h := strings.TrimSpace(strings.TrimLeft(trim, "#"))
			if h != "" && title == fallbackName {
				title = h
			}
			continue
		}
		clean := strings.TrimSpace(strings.TrimLeft(trim, "-*>• "))
		if len([]rune(clean)) >= 4 {
			rs := []rune(clean)
			if len(rs) > 96 {
				clean = string(rs[:96]) + "…"
			}
			excerpt = clean
			break
		}
	}
	return title, excerpt
}

type NativeMemoryClientSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	RootDir   string `json:"rootDir"`
	FileCount int    `json:"fileCount"`
	SizeBytes int64  `json:"sizeBytes"`
}

func CollectNativeMemoryFiles() ([]NativeMemoryClientSummary, []NativeMemoryFileItem) {
	home := clientpaths.HomeDir()
	cxHome := clientpaths.CodexHomeDir()
	gemRoot := clientpaths.GeminiDir()
	claudeRoot := filepath.Join(home, ".claude")
	if envC := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); envC != "" {
		claudeRoot = envC
	}
	agRoot := filepath.Join(home, ".gemini", "antigravity")
	ocDir := filepath.Dir(clientpaths.OpenCodeConfigPath())

	clientDefs := []struct {
		id, name, root string
	}{
		{"codex", "Codex", filepath.Join(cxHome, "memories")},
		{"antigravity", "Antigravity", filepath.Join(agRoot, "knowledge")},
		{"claude", "Claude Code", filepath.Join(claudeRoot, "projects")},
		{"gemini", "Gemini CLI", gemRoot},
		{"cursor", "Cursor", filepath.Join(home, ".cursor")},
		{"opencode", "OpenCode", ocDir},
	}

	items := make([]NativeMemoryFileItem, 0, 32)
	seen := map[string]bool{}
	addFile := func(cid, cname, baseDir, full, kind string, info os.FileInfo) {
		if info == nil || info.IsDir() || info.Size() == 0 || IsSymlinkOrReparse(info) {
			return
		}
		clean := filepath.Clean(full)
		baseName := filepath.Base(clean)
		stem := strings.TrimSuffix(baseName, filepath.Ext(baseName))
		// 过滤纯 UUID 会话元数据与备份文件，仅保留真正的持久记忆
		if uuidStemRe.MatchString(stem) || strings.Contains(strings.ToLower(baseName), ".before-") || strings.HasSuffix(strings.ToLower(baseName), ".bak") {
			return
		}
		key := strings.ToLower(clean)
		if seen[key] {
			return
		}
		seen[key] = true
		rel := baseName
		if baseDir != "" {
			if r, err := filepath.Rel(baseDir, clean); err == nil && !strings.HasPrefix(r, "..") {
				rel = filepath.ToSlash(r)
			}
		}
		title, excerpt := extractNativeMemoryPreview(clean, baseName)
		if kind == "automation" {
			autoName := filepath.Base(filepath.Dir(clean))
			if autoName != "" && autoName != "automations" {
				title = "自动化记忆 · " + autoName
			}
		}
		items = append(items, NativeMemoryFileItem{
			ID:         cid + ":" + rel,
			ClientID:   cid,
			ClientName: cname,
			Name:       baseName,
			Title:      title,
			Excerpt:    excerpt,
			RelPath:    rel,
			Path:       clean,
			Kind:       kind,
			SizeBytes:  info.Size(),
			UpdatedAt:  info.ModTime().Unix(),
		})
	}

	// 1. Codex: memories/*.md, memories/rollout_summaries/*.md, memories_v2/*.md, automations/*/memory.md
	codexRoots := []string{cxHome}
	defCx := filepath.Join(home, ".codex")
	if !strings.EqualFold(filepath.Clean(defCx), filepath.Clean(cxHome)) {
		codexRoots = append(codexRoots, defCx)
	}
	for _, r := range codexRoots {
		memDir := filepath.Join(r, "memories")
		walkDirNoFollow(memDir, 2, func(full string, info os.FileInfo) {
			low := strings.ToLower(filepath.Base(full))
			if !strings.HasSuffix(low, ".md") && !strings.HasSuffix(low, ".txt") {
				return
			}
			kind := "memory"
			if strings.Contains(strings.ToLower(full), "rollout_summaries") {
				kind = "summary"
			}
			addFile("codex", "Codex", r, full, kind, info)
		})
		walkDirNoFollow(filepath.Join(r, "memories_v2"), 2, func(full string, info os.FileInfo) {
			if strings.HasSuffix(strings.ToLower(full), ".md") {
				addFile("codex", "Codex", r, full, "memory", info)
			}
		})
		walkDirNoFollow(filepath.Join(r, "automations"), 2, func(full string, info os.FileInfo) {
			if strings.EqualFold(filepath.Base(full), "memory.md") {
				addFile("codex", "Codex", r, full, "automation", info)
			}
		})
	}

	// 2. Antigravity: 仅扫描 knowledge/**/*.(md|json) 与 memories/*.md（彻底排除 annotations/*.pbtxt 会话列表元数据）
	walkDirNoFollow(filepath.Join(agRoot, "knowledge"), 3, func(full string, info os.FileInfo) {
		low := strings.ToLower(filepath.Base(full))
		if strings.HasSuffix(low, ".md") || strings.HasSuffix(low, ".json") {
			addFile("antigravity", "Antigravity", agRoot, full, "knowledge", info)
		}
	})
	walkDirNoFollow(filepath.Join(agRoot, "memories"), 2, func(full string, info os.FileInfo) {
		if strings.HasSuffix(strings.ToLower(filepath.Base(full)), ".md") {
			addFile("antigravity", "Antigravity", agRoot, full, "memory", info)
		}
	})

	// 3. Claude Code: ~/.claude/projects/*/memory/*.md, ~/.claude/MEMORY.md
	claudeRoots := []string{filepath.Join(home, ".claude")}
	if !strings.EqualFold(filepath.Clean(claudeRoot), filepath.Clean(claudeRoots[0])) {
		claudeRoots = append(claudeRoots, claudeRoot)
	}
	for _, cr := range claudeRoots {
		if st, err := os.Lstat(filepath.Join(cr, "MEMORY.md")); err == nil && !st.IsDir() {
			addFile("claude", "Claude Code", cr, filepath.Join(cr, "MEMORY.md"), "memory", st)
		}
		walkDirNoFollow(filepath.Join(cr, "projects"), 3, func(full string, info os.FileInfo) {
			lowFull := strings.ToLower(filepath.ToSlash(full))
			if strings.HasSuffix(lowFull, ".md") && (strings.Contains(lowFull, "/memory/") || strings.HasSuffix(lowFull, "/memory.md")) {
				addFile("claude", "Claude Code", cr, full, "memory", info)
			}
		})
	}

	// 4. Gemini CLI: ~/.gemini/memories/*.md
	walkDirNoFollow(filepath.Join(gemRoot, "memories"), 2, func(full string, info os.FileInfo) {
		if strings.HasSuffix(strings.ToLower(full), ".md") {
			addFile("gemini", "Gemini CLI", gemRoot, full, "memory", info)
		}
	})

	// 5. Cursor: ~/.cursor/memories/*.md
	walkDirNoFollow(filepath.Join(home, ".cursor", "memories"), 2, func(full string, info os.FileInfo) {
		if strings.HasSuffix(strings.ToLower(full), ".md") || strings.HasSuffix(strings.ToLower(full), ".mdc") {
			addFile("cursor", "Cursor", filepath.Join(home, ".cursor"), full, "memory", info)
		}
	})

	// 6. OpenCode: <opencode>/memories/*.md
	walkDirNoFollow(filepath.Join(ocDir, "memories"), 2, func(full string, info os.FileInfo) {
		if strings.HasSuffix(strings.ToLower(full), ".md") {
			addFile("opencode", "OpenCode", ocDir, full, "memory", info)
		}
	})

	// Sort newest first & cap each client to top 40 items so UI stays crisp
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].UpdatedAt != items[j].UpdatedAt {
			return items[i].UpdatedAt > items[j].UpdatedAt
		}
		return items[i].Path < items[j].Path
	})

	countByClient := map[string]int{}
	sizeByClient := map[string]int64{}
	capped := make([]NativeMemoryFileItem, 0, len(items))
	for _, it := range items {
		countByClient[it.ClientID]++
		sizeByClient[it.ClientID] += it.SizeBytes
		if countByClient[it.ClientID] <= 40 {
			capped = append(capped, it)
		}
	}

	summaries := make([]NativeMemoryClientSummary, 0, len(clientDefs))
	for _, cd := range clientDefs {
		summaries = append(summaries, NativeMemoryClientSummary{
			ID:        cd.id,
			Name:      cd.name,
			RootDir:   cd.root,
			FileCount: countByClient[cd.id],
			SizeBytes: sizeByClient[cd.id],
		})
	}
	return summaries, capped
}

func HandleMemoryNativeList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	clients, items := CollectNativeMemoryFiles()
	var totalBytes int64
	totalFiles := 0
	for _, c := range clients {
		totalBytes += c.SizeBytes
		totalFiles += c.FileCount
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"clients":    clients,
		"items":      items,
		"totalFiles": totalFiles,
		"totalBytes": totalBytes,
	})
}

func HandleMemoryNativeRead(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	want := filepath.Clean(strings.TrimSpace(r.URL.Query().Get("path")))
	if want == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少文件路径参数"})
		return
	}
	_, items := CollectNativeMemoryFiles()
	var matched *NativeMemoryFileItem
	for i := range items {
		if strings.EqualFold(filepath.Clean(items[i].Path), want) {
			matched = &items[i]
			break
		}
	}
	if matched == nil {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "该文件不在受信任的原生记忆白名单内"})
		return
	}
	raw, err := os.ReadFile(matched.Path)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	truncated := false
	if len(raw) > memoryMaxRuleBytes {
		raw = raw[:memoryMaxRuleBytes]
		truncated = true
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"item":      matched,
		"content":   string(raw),
		"truncated": truncated,
	})
}

func HandleMemoryNativeOpen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Path     string `json:"path"`
		ClientID string `json:"clientId"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	clients, items := CollectNativeMemoryFiles()
	targetDir := ""
	if p := strings.TrimSpace(req.Path); p != "" {
		clean := filepath.Clean(p)
		for _, it := range items {
			if strings.EqualFold(filepath.Clean(it.Path), clean) {
				targetDir = filepath.Dir(it.Path)
				break
			}
		}
	}
	if targetDir == "" && strings.TrimSpace(req.ClientID) != "" {
		cid := strings.ToLower(strings.TrimSpace(req.ClientID))
		for _, c := range clients {
			if c.ID == cid {
				targetDir = c.RootDir
				break
			}
		}
	}
	if targetDir == "" {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未匹配到允许打开的原生记忆目录"})
		return
	}
	_ = os.MkdirAll(targetDir, 0o755)
	if !textutil.IsRunningUnderGoTest() {
		host.OpenFolder(targetDir)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "dir": targetDir})
}

// ---------- 3. 上下文健康体检与一键安全瘦身（全端多目录白名单 + 禁止跟随软链接/Junction） ----------

type memoryHealthItem struct {
	ID          string   `json:"id"`
	Category    string   `json:"category"` // "temp_files" | "stale_backups" | "large_logs"
	Label       string   `json:"label"`
	Desc        string   `json:"desc"`
	FileCount   int      `json:"fileCount"`
	SizeBytes   int64    `json:"sizeBytes"`
	SamplePaths []string `json:"samplePaths,omitempty"`
}

type memoryHealthClientSummary struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	FileCount  int            `json:"fileCount"`
	SizeBytes  int64          `json:"sizeBytes"`
	Categories map[string]int `json:"categories,omitempty"`
}

type memoryHealthRootSpec struct {
	ClientID   string
	ClientName string
	Dir        string
	OnlyTmpExt bool
	Depth      int
}

type memoryCleanCandidate struct {
	Category   string
	ClientID   string
	ClientName string
	Path       string
	Size       int64
}

func appendUniqueHealthRoot(dst *[]memoryHealthRootSpec, seen map[string]bool, spec memoryHealthRootSpec) {
	d := strings.TrimSpace(spec.Dir)
	if d == "" {
		return
	}
	clean := filepath.Clean(d)
	key := spec.ClientID + "|" + strings.ToLower(clean)
	if seen[key] {
		return
	}
	seen[key] = true
	spec.Dir = clean
	*dst = append(*dst, spec)
}

func memoryHealthWhitelistRoots() (tempDirs, backupDirs, logDirs []memoryHealthRootSpec) {
	home := clientpaths.HomeDir()
	codexDir := clientpaths.CodexHomeDir()
	defaultCodexDir := filepath.Join(home, ".codex")
	gemDir := clientpaths.GeminiDir()
	piDir := clientpaths.PiAgentDir()
	defaultPiDir := filepath.Join(home, ".pi", "agent")
	claudeCfgDir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR"))
	ocCfgDir := filepath.Dir(clientpaths.OpenCodeConfigPath())
	ocShareDir := filepath.Join(home, ".local", "share", "opencode")
	ocLocalDir := ""
	if local := clientpaths.LocalAppDataRoot(); local != "" {
		ocLocalDir = filepath.Join(local, "opencode")
	}

	seenTemp := map[string]bool{}
	seenBak := map[string]bool{}
	seenLog := map[string]bool{}

	addTemp := func(cid, cname, dir string, onlyTmp bool, depth int) {
		appendUniqueHealthRoot(&tempDirs, seenTemp, memoryHealthRootSpec{ClientID: cid, ClientName: cname, Dir: dir, OnlyTmpExt: onlyTmp, Depth: depth})
	}
	addBak := func(cid, cname, dir string) {
		appendUniqueHealthRoot(&backupDirs, seenBak, memoryHealthRootSpec{ClientID: cid, ClientName: cname, Dir: dir, Depth: 1})
	}
	addLog := func(cid, cname, dir string) {
		appendUniqueHealthRoot(&logDirs, seenLog, memoryHealthRootSpec{ClientID: cid, ClientName: cname, Dir: dir, Depth: 2})
	}

	// 1. Antigravity (+ Insiders)
	addTemp("antigravity", "Antigravity", filepath.Join(home, ".gemini", "antigravity", "brain"), true, 3)
	addTemp("antigravity", "Antigravity", filepath.Join(home, ".gemini", "antigravity-insiders", "brain"), true, 3)
	addBak("antigravity", "Antigravity", filepath.Join(home, ".gemini", "antigravity"))
	addBak("antigravity", "Antigravity", filepath.Join(home, ".gemini", "antigravity-insiders"))
	addLog("antigravity", "Antigravity", filepath.Join(home, ".gemini", "antigravity", "logs"))

	// 2. Claude Code (~/.claude + $CLAUDE_CONFIG_DIR)
	for _, cRoot := range []string{filepath.Join(home, ".claude"), claudeCfgDir} {
		if strings.TrimSpace(cRoot) == "" {
			continue
		}
		addTemp("claude", "Claude Code", filepath.Join(cRoot, "debug"), false, 3)
		addTemp("claude", "Claude Code", filepath.Join(cRoot, "tmp"), false, 3)
		addBak("claude", "Claude Code", cRoot)
		addLog("claude", "Claude Code", filepath.Join(cRoot, "logs"))
	}

	// 3. Codex ($CODEX_HOME + ~/.codex 双目录覆盖)
	for _, cxRoot := range []string{codexDir, defaultCodexDir} {
		if strings.TrimSpace(cxRoot) == "" {
			continue
		}
		addTemp("codex", "Codex", filepath.Join(cxRoot, "tmp"), false, 3)
		addTemp("codex", "Codex", filepath.Join(cxRoot, ".tmp"), false, 3)
		addBak("codex", "Codex", cxRoot)
		addLog("codex", "Codex", filepath.Join(cxRoot, "log"))
		addLog("codex", "Codex", filepath.Join(cxRoot, "logs"))
	}

	// 4. Gemini CLI
	addTemp("gemini", "Gemini CLI", filepath.Join(gemDir, "tmp"), true, 3)
	addBak("gemini", "Gemini CLI", gemDir)
	addLog("gemini", "Gemini CLI", filepath.Join(gemDir, "logs"))

	// 5. Cursor
	addTemp("cursor", "Cursor", filepath.Join(home, ".cursor", "tmp"), false, 3)
	addBak("cursor", "Cursor", filepath.Join(home, ".cursor"))
	addLog("cursor", "Cursor", filepath.Join(home, ".cursor", "logs"))

	// 6. OpenCode
	addBak("opencode", "OpenCode", ocCfgDir)
	addLog("opencode", "OpenCode", filepath.Join(ocShareDir, "log"))
	addLog("opencode", "OpenCode", filepath.Join(ocShareDir, "logs"))
	if ocLocalDir != "" {
		addLog("opencode", "OpenCode", filepath.Join(ocLocalDir, "log"))
	}

	// 7. Qwen Code
	qwenDir := filepath.Dir(clientpaths.QwenSettingsPath())
	addTemp("qwen", "Qwen Code", filepath.Join(qwenDir, "tmp"), true, 3)
	addBak("qwen", "Qwen Code", qwenDir)
	addLog("qwen", "Qwen Code", filepath.Join(qwenDir, "logs"))

	// 8. OpenClaw
	openclawDir := filepath.Dir(clientpaths.OpenClawConfigPath())
	addTemp("openclaw", "OpenClaw", filepath.Join(openclawDir, "tmp"), false, 3)
	addBak("openclaw", "OpenClaw", openclawDir)
	addLog("openclaw", "OpenClaw", filepath.Join(openclawDir, "logs"))

	// 9. CodeBuddy CLI
	cbDir := filepath.Dir(clientpaths.CodeBuddyModelsPath())
	addTemp("codebuddy", "CodeBuddy CLI", filepath.Join(cbDir, "tmp"), false, 3)
	addBak("codebuddy", "CodeBuddy CLI", cbDir)
	addLog("codebuddy", "CodeBuddy CLI", filepath.Join(cbDir, "logs"))

	// 10. Kimi Code
	kimiDir := filepath.Dir(clientpaths.KimiConfigPath())
	addTemp("kimi", "Kimi Code", filepath.Join(kimiDir, "tmp"), false, 3)
	addBak("kimi", "Kimi Code", kimiDir)
	addLog("kimi", "Kimi Code", filepath.Join(kimiDir, "logs"))

	// 11. Factory Droid
	droidDir := filepath.Dir(clientpaths.DroidSettingsPath())
	addTemp("droid", "Factory Droid", filepath.Join(droidDir, "tmp"), false, 3)
	addBak("droid", "Factory Droid", droidDir)
	addLog("droid", "Factory Droid", filepath.Join(droidDir, "logs"))

	// 12. Pi ($PI_CODING_AGENT_DIR + ~/.pi/agent)
	for _, pRoot := range []string{piDir, defaultPiDir} {
		if strings.TrimSpace(pRoot) == "" {
			continue
		}
		addTemp("pi", "Pi", filepath.Join(pRoot, "tmp"), false, 3)
		addBak("pi", "Pi", pRoot)
		addLog("pi", "Pi", filepath.Join(pRoot, "logs"))
	}

	// 13. Magpie / Zed / Roo Code / Nisoo / Chatbox（仅清理过期历史 .bak-*）
	addBak("magpie", "Magpie", filepath.Dir(clientpaths.MagpieProvidersPath()))
	addBak("zed", "Zed", filepath.Dir(clientpaths.ZedSettingsPath()))
	addBak("roo-code", "Roo Code / Cline", filepath.Dir(clientpaths.RooCodeProfilePath()))
	addBak("nisoo", "Nisoo · 阿栖", clientpaths.NisooDataDir())
	addBak("chatbox", "Chatbox", filepath.Dir(clientpaths.ChatboxConfigPath()))

	// 14. 用户自定义多目录扫描源（仅清理白名单 tmp/debug/.tmp/logs 与过期 .bak-*）
	for _, ex := range deps.ConfiguredExtraSessionDirs() {
		addTemp("custom", "自定义目录", filepath.Join(ex, "tmp"), false, 3)
		addTemp("custom", "自定义目录", filepath.Join(ex, ".tmp"), false, 3)
		addTemp("custom", "自定义目录", filepath.Join(ex, "debug"), false, 3)
		addBak("custom", "自定义目录", ex)
		addLog("custom", "自定义目录", filepath.Join(ex, "log"))
		addLog("custom", "自定义目录", filepath.Join(ex, "logs"))
	}

	return tempDirs, backupDirs, logDirs
}

func IsSymlinkOrReparse(info os.FileInfo) bool {
	if info == nil {
		return true
	}
	return info.Mode()&os.ModeSymlink != 0
}

func isSafeMemoryCleanFile(p string) bool {
	base := strings.ToLower(filepath.Base(p))
	// 永不删除任何加密保险箱、凭据、数据库或现役主配置
	if strings.HasSuffix(base, ".enc") ||
		strings.HasSuffix(base, ".sqlite") ||
		strings.HasSuffix(base, ".sqlite3") ||
		strings.HasSuffix(base, ".db") ||
		base == "settings.json" ||
		base == "config.toml" ||
		base == "config.json" ||
		base == "models.json" ||
		base == "providers.json" ||
		base == "opencode.json" ||
		base == "auth.json" ||
		base == ".credentials.json" ||
		base == "oauth_creds.json" {
		return false
	}
	info, err := os.Lstat(p)
	if err != nil || info.IsDir() || IsSymlinkOrReparse(info) {
		return false
	}
	return true
}

func walkDirNoFollow(root string, maxDepth int, fn func(fullPath string, info os.FileInfo)) {
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || IsSymlinkOrReparse(rootInfo) {
		return
	}
	var rec func(dir string, depth int)
	rec = func(dir string, depth int) {
		if depth > maxDepth {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, ent := range entries {
			full := filepath.Join(dir, ent.Name())
			info, lerr := os.Lstat(full)
			if lerr != nil || IsSymlinkOrReparse(info) {
				continue
			}
			if info.IsDir() {
				rec(full, depth+1)
				continue
			}
			fn(full, info)
		}
	}
	rec(root, 0)
}

func ScanMemoryHealthCandidates() ([]memoryHealthItem, []memoryCleanCandidate, []memoryHealthClientSummary) {
	now := time.Now()
	tempDirs, backupDirs, logDirs := memoryHealthWhitelistRoots()
	candidates := make([]memoryCleanCandidate, 0)
	seenPaths := map[string]bool{}
	addCand := func(c memoryCleanCandidate) {
		k := strings.ToLower(filepath.Clean(c.Path))
		if seenPaths[k] {
			return
		}
		seenPaths[k] = true
		candidates = append(candidates, c)
	}

	// 1. temp_files
	for _, spec := range tempDirs {
		walkDirNoFollow(spec.Dir, spec.Depth, func(full string, info os.FileInfo) {
			if !isSafeMemoryCleanFile(full) {
				return
			}
			if spec.OnlyTmpExt && !strings.HasSuffix(strings.ToLower(full), ".tmp") {
				return
			}
			addCand(memoryCleanCandidate{
				Category:   "temp_files",
				ClientID:   spec.ClientID,
				ClientName: spec.ClientName,
				Path:       full,
				Size:       info.Size(),
			})
		})
	}

	// 2. stale_backups（超过 14 天且绝不删最新的 .bak-ohlao）
	for _, spec := range backupDirs {
		walkDirNoFollow(spec.Dir, spec.Depth, func(full string, info os.FileInfo) {
			if !isSafeMemoryCleanFile(full) {
				return
			}
			low := strings.ToLower(filepath.Base(full))
			if strings.HasSuffix(low, ".bak-ohlao") {
				return
			}
			if !strings.Contains(low, ".bak-") {
				return
			}
			if now.Sub(info.ModTime()) < memoryStaleAge {
				return
			}
			addCand(memoryCleanCandidate{
				Category:   "stale_backups",
				ClientID:   spec.ClientID,
				ClientName: spec.ClientName,
				Path:       full,
				Size:       info.Size(),
			})
		})
	}

	// 3. large_logs（> 5 MB 且超过 14 天）
	for _, spec := range logDirs {
		walkDirNoFollow(spec.Dir, spec.Depth, func(full string, info os.FileInfo) {
			if !isSafeMemoryCleanFile(full) {
				return
			}
			if info.Size() <= memoryLargeLogBytes || now.Sub(info.ModTime()) < memoryStaleAge {
				return
			}
			addCand(memoryCleanCandidate{
				Category:   "large_logs",
				ClientID:   spec.ClientID,
				ClientName: spec.ClientName,
				Path:       full,
				Size:       info.Size(),
			})
		})
	}

	defs := []memoryHealthItem{
		{ID: "temp_files", Category: "temp_files", Label: "临时与调试缓存", Desc: "覆盖全部客户端的 debug/tmp 目录与残留 .tmp 文件，不碰源码与凭据"},
		{ID: "stale_backups", Category: "stale_backups", Label: "过期历史备份 (>14天)", Desc: "覆盖全部客户端超过 14 天的冗余 .bak-* 备份，始终保留最新 .bak-ohlao"},
		{ID: "large_logs", Category: "large_logs", Label: "超大归档日志 (>5MB · >14天)", Desc: "覆盖全部客户端超过 5 MB 且 14 天前的旧日志文件"},
	}
	idxByCat := map[string]int{"temp_files": 0, "stale_backups": 1, "large_logs": 2}
	byClient := map[string]*memoryHealthClientSummary{}
	for _, c := range candidates {
		i := idxByCat[c.Category]
		defs[i].FileCount++
		defs[i].SizeBytes += c.Size
		if len(defs[i].SamplePaths) < 5 {
			defs[i].SamplePaths = append(defs[i].SamplePaths, c.Path)
		}
		cs := byClient[c.ClientID]
		if cs == nil {
			cs = &memoryHealthClientSummary{
				ID:         c.ClientID,
				Name:       c.ClientName,
				Categories: map[string]int{},
			}
			byClient[c.ClientID] = cs
		}
		cs.FileCount++
		cs.SizeBytes += c.Size
		cs.Categories[c.Category]++
	}
	clientsOut := make([]memoryHealthClientSummary, 0, len(byClient))
	for _, cs := range byClient {
		clientsOut = append(clientsOut, *cs)
	}
	sort.Slice(clientsOut, func(i, j int) bool {
		if clientsOut[i].SizeBytes != clientsOut[j].SizeBytes {
			return clientsOut[i].SizeBytes > clientsOut[j].SizeBytes
		}
		return clientsOut[i].ID < clientsOut[j].ID
	})
	return defs, candidates, clientsOut
}

func CleanMemoryHealthCandidatesSafe(categories, clients []string) (cleaned int, freed int64) {
	wantedCats := map[string]bool{}
	for _, c := range categories {
		if s := strings.ToLower(strings.TrimSpace(c)); s != "" {
			wantedCats[s] = true
		}
	}
	if len(wantedCats) == 0 {
		return 0, 0
	}
	wantedClients := map[string]bool{}
	for _, cl := range clients {
		if s := strings.ToLower(strings.TrimSpace(cl)); s != "" && s != "all" {
			wantedClients[s] = true
		}
	}
	_, candidates, _ := ScanMemoryHealthCandidates()
	for _, c := range candidates {
		if !wantedCats[c.Category] {
			continue
		}
		if len(wantedClients) > 0 && !wantedClients[strings.ToLower(c.ClientID)] {
			continue
		}
		if !isSafeMemoryCleanFile(c.Path) {
			continue
		}
		if err := os.Remove(c.Path); err == nil {
			cleaned++
			freed += c.Size
		}
	}
	return cleaned, freed
}

func HandleMemoryHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	items, candidates, clientsOut := ScanMemoryHealthCandidates()
	var totalBytes int64
	for _, c := range candidates {
		totalBytes += c.Size
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"items":      items,
		"clients":    clientsOut,
		"totalFiles": len(candidates),
		"totalBytes": totalBytes,
		"scannedAt":  time.Now().Unix(),
	})
}

func HandleMemoryClean(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Categories []string `json:"categories"`
		Clients    []string `json:"clients,omitempty"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	if len(req.Categories) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请至少选择 1 项清理分类"})
		return
	}

	cleaned, freed := CleanMemoryHealthCandidatesSafe(req.Categories, req.Clients)
	items, rem, clientsOut := ScanMemoryHealthCandidates()
	var remBytes int64
	for _, c := range rem {
		remBytes += c.Size
	}
	host.EmitLog(fmt.Sprintf("上下文安全瘦身完成：已清理 %d 个文件", cleaned), "ok")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"cleanedFiles": cleaned,
		"freedBytes":   freed,
		"health": map[string]any{
			"items":      items,
			"clients":    clientsOut,
			"totalFiles": len(rem),
			"totalBytes": remBytes,
			"scannedAt":  time.Now().Unix(),
		},
	})
}
