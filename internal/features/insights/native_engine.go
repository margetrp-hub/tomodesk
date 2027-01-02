package insights

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ohlao/tomodesk/internal/core/fsutil"
)

const (
	nativeIndexVersion  = 3
	maxScanFilesPerRoot = 600
	maxFileBytesNative  = 128 << 20 // 128 MiB streaming cap for long transcripts
	maxLineBytesNative  = 4 << 20   // 4 MiB max single JSONL line
	nativeMemCacheTTL   = 20 * time.Second
)

type modelRate struct {
	input      float64
	output     float64
	cacheRead  float64
	cacheWrite float64
}

func resolveNativeModelRate(model string) (modelRate, bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return modelRate{}, false
	}
	switch {
	case strings.Contains(m, "opus-4") || strings.Contains(m, "claude-opus"):
		return modelRate{input: 15.0, output: 75.0, cacheRead: 1.5, cacheWrite: 18.75}, true
	case strings.Contains(m, "sonnet") || strings.Contains(m, "claude-3-5") || strings.Contains(m, "claude-3.7"):
		return modelRate{input: 3.0, output: 15.0, cacheRead: 0.3, cacheWrite: 3.75}, true
	case strings.Contains(m, "haiku"):
		return modelRate{input: 0.8, output: 4.0, cacheRead: 0.08, cacheWrite: 1.0}, true
	case strings.Contains(m, "gpt-5") || strings.Contains(m, "codex"):
		return modelRate{input: 1.25, output: 10.0, cacheRead: 0.125, cacheWrite: 1.25}, true
	case strings.Contains(m, "o3") || strings.Contains(m, "o4-mini"):
		return modelRate{input: 1.1, output: 4.4, cacheRead: 0.275, cacheWrite: 1.1}, true
	case strings.Contains(m, "gpt-4.1") || strings.Contains(m, "gpt-4o"):
		return modelRate{input: 2.0, output: 8.0, cacheRead: 0.5, cacheWrite: 2.0}, true
	case strings.Contains(m, "gemini-2.5-pro") || strings.Contains(m, "gemini-3") || strings.Contains(m, "gemini-4") || strings.Contains(m, "gemini-pro") || strings.Contains(m, "hydrogen") || strings.Contains(m, "neon") || strings.Contains(m, "helium"):
		return modelRate{input: 1.25, output: 10.0, cacheRead: 0.31, cacheWrite: 1.25}, true
	case strings.Contains(m, "gemini") || strings.Contains(m, "carbon"):
		return modelRate{input: 0.3, output: 2.5, cacheRead: 0.075, cacheWrite: 0.3}, true
	case strings.Contains(m, "deepseek"):
		return modelRate{input: 0.27, output: 1.1, cacheRead: 0.07, cacheWrite: 0.27}, true
	case strings.Contains(m, "qwen") || strings.Contains(m, "glm") || strings.Contains(m, "kimi") || strings.Contains(m, "minimax"):
		return modelRate{input: 0.4, output: 1.6, cacheRead: 0.1, cacheWrite: 0.4}, true
	default:
		return modelRate{input: 2.0, output: 8.0, cacheRead: 0.25, cacheWrite: 2.0}, false
	}
}

func calcNativeCost(rate modelRate, inTok, outTok, cacheRead, cacheWrite int64) float64 {
	return (float64(inTok)*rate.input +
		float64(outTok)*rate.output +
		float64(cacheRead)*rate.cacheRead +
		float64(cacheWrite)*rate.cacheWrite) / 1e6
}

type nativeDailyBucket struct {
	Tokens  int64   `json:"tokens"`
	CostUSD float64 `json:"costUsd"`
	Calls   int     `json:"calls"`
}

type nativeHourlyBucket struct {
	Tokens  int64   `json:"tokens"`
	CostUSD float64 `json:"costUsd"`
	Calls   int     `json:"calls"`
}

type nativeSessionRecord struct {
	ID                string                        `json:"id"`
	Client            string                        `json:"client"`
	FilePath          string                        `json:"filePath"`
	MtimeMs           int64                         `json:"mtimeMs"`
	FileSize          int64                         `json:"fileSize"`
	Title             string                        `json:"title"`
	LastMessage       string                        `json:"lastMessage"`
	Project           string                        `json:"project"`
	Cwd               string                        `json:"cwd"`
	Archived          bool                          `json:"archived"`
	UpdatedAtMs       int64                         `json:"updatedAtMs"`
	Turns             int                           `json:"turns"`
	ModelCalls        int                           `json:"modelCalls"`
	ToolCallsCount    int                           `json:"toolCallsCount"`
	InputTokens       int64                         `json:"inputTokens"`
	OutputTokens      int64                         `json:"outputTokens"`
	CacheReadTokens   int64                         `json:"cacheReadTokens"`
	CacheWriteTokens  int64                         `json:"cacheWriteTokens"`
	TotalTokens       int64                         `json:"totalTokens"`
	PeakContextTokens int64                         `json:"peakContextTokens"`
	CostUSD           float64                       `json:"costUsd"`
	Priced            bool                          `json:"priced"`
	PrimaryModel      string                        `json:"primaryModel"`
	Daily             map[string]*nativeDailyBucket `json:"daily"`
	TodayHourly       map[int]*nativeHourlyBucket   `json:"todayHourly,omitempty"`
	TodayDate         string                        `json:"todayDate,omitempty"`
	Tools             map[string]int                `json:"tools,omitempty"`
	Commands          map[string]int                `json:"commands,omitempty"`
	Skills            map[string]int                `json:"skills,omitempty"`
}

type nativeDiskIndex struct {
	Version int                             `json:"version"`
	Entries map[string]*nativeSessionRecord `json:"entries"`
}

type nativeCacheState struct {
	mu           sync.Mutex
	loadedPath   string
	index        map[string]*nativeSessionRecord
	legacyMtime  int64
	legacyRecs   []*nativeSessionRecord
	lastScanAt   time.Time
	lastScanKey  string
	lastSessions []*nativeSessionRecord
	lastSources  []string
}

type clientCatalogEntry struct {
	ID   string
	Name string
}

var nativeClientCatalog = []clientCatalogEntry{
	{ID: "claude", Name: "Claude Code"},
	{ID: "codex", Name: "Codex"},
	{ID: "antigravity", Name: "Antigravity"},
	{ID: "gemini", Name: "Gemini CLI"},
	{ID: "opencode", Name: "OpenCode"},
	{ID: "cursor", Name: "Cursor"},
	{ID: "nisoo", Name: "Nisoo"},
	{ID: "dsh", Name: "DSH NEXT"},
	{ID: "windsurf", Name: "Windsurf"},
	{ID: "cline", Name: "Cline / Roo"},
	{ID: "roo-code", Name: "Roo Code / Cline"},
	{ID: "qwen", Name: "Qwen Code"},
	{ID: "openclaw", Name: "OpenClaw"},
}

type scanTarget struct {
	client   string
	path     string
	archived bool
}

var (
	reSecretNative = regexp.MustCompile(`(?i)(sk-[a-z0-9_-]{12,}|AIza[0-9A-Za-z_-]{20,}|ghp_[0-9A-Za-z]{20,}|Bearer\s+[A-Za-z0-9._-]{16,})`)
	reSkillNative  = regexp.MustCompile(`(?:^|[\s/\\])([a-z0-9][a-z0-9_-]{1,36})[/\\]SKILL\.md\b`)
)

func redactNative(s string) string {
	return reSecretNative.ReplaceAllString(s, "[REDACTED]")
}

func cleanNativeSnippet(s string, maxRunes int) string {
	s = strings.TrimSpace(redactNative(s))
	if s == "" {
		return ""
	}
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return s
}

func projectNameFromCwd(cwd, fallback string) string {
	c := strings.TrimSpace(cwd)
	if c == "" {
		if fallback != "" {
			return fallback
		}
		return "未分类项目"
	}
	base := filepath.Base(strings.TrimRight(c, `/\`))
	if base == "" || base == "." || base == "/" || base == `\` {
		return c
	}
	return base
}

func parseFlexibleTimestamp(v any) time.Time {
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return time.Time{}
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, s); err == nil {
				return parsed.Local()
			}
		}
	case float64:
		if t > 1e12 {
			return time.UnixMilli(int64(t)).Local()
		}
		if t > 1e9 {
			return time.Unix(int64(t), 0).Local()
		}
	}
	return time.Time{}
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i
		}
		if f, err := n.Float64(); err == nil {
			return int64(f)
		}
	}
	return 0
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func addSessionBucket(rec *nativeSessionRecord, ts time.Time, tokens int64, cost float64, calls int, todayStr string) {
	if ts.IsZero() {
		ts = time.UnixMilli(rec.UpdatedAtMs).Local()
	}
	dk := ts.Format("2006-01-02")
	if rec.Daily == nil {
		rec.Daily = map[string]*nativeDailyBucket{}
	}
	b := rec.Daily[dk]
	if b == nil {
		b = &nativeDailyBucket{}
		rec.Daily[dk] = b
	}
	b.Tokens += tokens
	b.CostUSD += cost
	b.Calls += calls

	if dk == todayStr {
		if rec.TodayHourly == nil {
			rec.TodayHourly = map[int]*nativeHourlyBucket{}
		}
		rec.TodayDate = todayStr
		hr := ts.Hour()
		hb := rec.TodayHourly[hr]
		if hb == nil {
			hb = &nativeHourlyBucket{}
			rec.TodayHourly[hr] = hb
		}
		hb.Tokens += tokens
		hb.CostUSD += cost
		hb.Calls += calls
	}
}

func incNativeMap(m *map[string]int, key string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	if *m == nil {
		*m = map[string]int{}
	}
	(*m)[key]++
}

func extractTextFromContent(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var sb strings.Builder
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if txt := asString(m["text"]); txt != "" {
					if sb.Len() > 0 {
						sb.WriteByte(' ')
					}
					sb.WriteString(txt)
				}
			}
		}
		return sb.String()
	}
	return ""
}

func scanTextForSkills(rec *nativeSessionRecord, text string) {
	if !strings.Contains(text, "SKILL.md") {
		return
	}
	for _, m := range reSkillNative.FindAllStringSubmatch(text, 8) {
		if len(m) > 1 {
			incNativeMap(&rec.Skills, m[1])
		}
	}
}

func parseClaudeJSONLNative(path string, info fs.FileInfo, archived bool, todayStr string) (*nativeSessionRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	baseID := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	rec := &nativeSessionRecord{
		ID:          baseID,
		Client:      "claude",
		FilePath:    path,
		MtimeMs:     info.ModTime().UnixMilli(),
		FileSize:    info.Size(),
		Archived:    archived,
		UpdatedAtMs: info.ModTime().UnixMilli(),
		Daily:       map[string]*nativeDailyBucket{},
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), maxLineBytesNative)
	seenReq := map[string]bool{}
	var latestTs time.Time

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) < 2 || line[0] != '{' {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		ts := parseFlexibleTimestamp(obj["timestamp"])
		if ts.After(latestTs) {
			latestTs = ts
		}
		if sid := asString(obj["sessionId"]); sid != "" {
			rec.ID = sid
		}
		if cwd := asString(obj["cwd"]); cwd != "" && rec.Cwd == "" {
			rec.Cwd = cwd
		}

		msg, _ := obj["message"].(map[string]any)
		msgType := strings.ToLower(asString(obj["type"]))
		if msg != nil {
			role := strings.ToLower(asString(msg["role"]))
			if role == "" {
				role = msgType
			}
			txt := extractTextFromContent(msg["content"])
			if role == "user" && txt != "" {
				rec.Turns++
				scanTextForSkills(rec, txt)
				if rec.Title == "" && !strings.HasPrefix(txt, "<") {
					rec.Title = cleanNativeSnippet(txt, 72)
				}
				rec.LastMessage = cleanNativeSnippet(txt, 110)
			}
			if arr, ok := msg["content"].([]any); ok {
				for _, item := range arr {
					bm, ok := item.(map[string]any)
					if !ok {
						continue
					}
					if asString(bm["type"]) == "tool_use" {
						name := asString(bm["name"])
						if name != "" {
							rec.ToolCallsCount++
							incNativeMap(&rec.Tools, name)
							if inp, ok := bm["input"].(map[string]any); ok {
								if cmd := asString(inp["command"]); cmd != "" {
									fields := strings.Fields(cmd)
									if len(fields) > 0 {
										incNativeMap(&rec.Commands, filepath.Base(fields[0]))
									}
								}
							}
						}
					}
				}
			}
			if model := asString(msg["model"]); model != "" && model != "<synthetic>" {
				rec.PrimaryModel = model
			}
			if usage, ok := msg["usage"].(map[string]any); ok {
				reqID := asString(obj["requestId"])
				if reqID == "" {
					reqID = asString(msg["id"])
				}
				if reqID != "" {
					if seenReq[reqID] {
						continue
					}
					seenReq[reqID] = true
				}
				inTok := asInt64(usage["input_tokens"])
				outTok := asInt64(usage["output_tokens"])
				cRead := asInt64(usage["cache_read_input_tokens"])
				cWrite := asInt64(usage["cache_creation_input_tokens"])
				tot := inTok + outTok + cRead + cWrite
				if tot > 0 {
					rec.ModelCalls++
					rec.InputTokens += inTok
					rec.OutputTokens += outTok
					rec.CacheReadTokens += cRead
					rec.CacheWriteTokens += cWrite
					rec.TotalTokens += tot
					if ctx := inTok + cRead + cWrite; ctx > rec.PeakContextTokens {
						rec.PeakContextTokens = ctx
					}
					rate, priced := resolveNativeModelRate(rec.PrimaryModel)
					if priced {
						rec.Priced = true
					}
					cost := calcNativeCost(rate, inTok, outTok, cRead, cWrite)
					rec.CostUSD += cost
					addSessionBucket(rec, ts, tot, cost, 1, todayStr)
				}
			}
		}
	}

	if !latestTs.IsZero() {
		rec.UpdatedAtMs = latestTs.UnixMilli()
	}
	rec.Project = projectNameFromCwd(rec.Cwd, filepath.Base(filepath.Dir(path)))
	if rec.Title == "" {
		rec.Title = rec.Project + " · " + baseID[:minInt(8, len(baseID))]
	}
	if rec.TotalTokens == 0 && rec.Turns == 0 {
		return nil, nil
	}
	return rec, nil
}

func parseCodexJSONLNative(path string, info fs.FileInfo, archived bool, todayStr string) (*nativeSessionRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	baseID := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	rec := &nativeSessionRecord{
		ID:          baseID,
		Client:      "codex",
		FilePath:    path,
		MtimeMs:     info.ModTime().UnixMilli(),
		FileSize:    info.Size(),
		Archived:    archived,
		UpdatedAtMs: info.ModTime().UnixMilli(),
		Daily:       map[string]*nativeDailyBucket{},
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), maxLineBytesNative)
	var (
		latestTs               time.Time
		prevCumIn, prevCumOut  int64
		prevCumCache           int64
		hasCumulative          bool
	)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) < 2 || line[0] != '{' {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		ts := parseFlexibleTimestamp(obj["timestamp"])
		if ts.After(latestTs) {
			latestTs = ts
		}
		evType := strings.ToLower(asString(obj["type"]))
		payload, _ := obj["payload"].(map[string]any)

		switch evType {
		case "session_meta":
			if payload != nil {
				if id := asString(payload["id"]); id != "" {
					rec.ID = id
				}
				if cwd := asString(payload["cwd"]); cwd != "" {
					rec.Cwd = cwd
				}
				if m := asString(payload["model"]); m != "" {
					rec.PrimaryModel = m
				}
			}
		case "turn_context":
			if payload != nil {
				if cwd := asString(payload["cwd"]); cwd != "" && rec.Cwd == "" {
					rec.Cwd = cwd
				}
				if m := asString(payload["model"]); m != "" {
					rec.PrimaryModel = m
				}
			}
		case "response_item":
			if payload == nil {
				continue
			}
			pt := strings.ToLower(asString(payload["type"]))
			if pt == "message" && strings.ToLower(asString(payload["role"])) == "user" {
				txt := extractTextFromContent(payload["content"])
				if txt != "" {
					rec.Turns++
					scanTextForSkills(rec, txt)
					if rec.Title == "" && !strings.HasPrefix(txt, "<environment_context>") && !strings.HasPrefix(txt, "# AGENTS") {
						rec.Title = cleanNativeSnippet(txt, 72)
					}
					rec.LastMessage = cleanNativeSnippet(txt, 110)
				}
			} else if pt == "function_call" || pt == "custom_tool_call" {
				name := asString(payload["name"])
				if name != "" {
					rec.ToolCallsCount++
					incNativeMap(&rec.Tools, name)
				}
			}
		case "event_msg":
			if payload == nil {
				continue
			}
			pt := strings.ToLower(asString(payload["type"]))
			if pt == "user_message" {
				if txt := asString(payload["message"]); txt != "" {
					rec.Turns++
					scanTextForSkills(rec, txt)
					if rec.Title == "" {
						rec.Title = cleanNativeSnippet(txt, 72)
					}
					rec.LastMessage = cleanNativeSnippet(txt, 110)
				}
			} else if pt == "token_count" {
				infoMap, _ := payload["info"].(map[string]any)
				if infoMap == nil {
					continue
				}
				var dIn, dOut, dCache int64
				if lastU, ok := infoMap["last_token_usage"].(map[string]any); ok {
					rawIn := asInt64(lastU["input_tokens"])
					dCache = asInt64(lastU["cached_input_tokens"])
					dIn = rawIn - dCache
					if dIn < 0 {
						dIn = rawIn
					}
					dOut = asInt64(lastU["output_tokens"])
					if ctx := rawIn; ctx > rec.PeakContextTokens {
						rec.PeakContextTokens = ctx
					}
				} else if totU, ok := infoMap["total_token_usage"].(map[string]any); ok {
					cumRawIn := asInt64(totU["input_tokens"])
					cumCache := asInt64(totU["cached_input_tokens"])
					cumIn := cumRawIn - cumCache
					if cumIn < 0 {
						cumIn = cumRawIn
					}
					cumOut := asInt64(totU["output_tokens"])
					if hasCumulative {
						dIn = maxInt64(0, cumIn-prevCumIn)
						dOut = maxInt64(0, cumOut-prevCumOut)
						dCache = maxInt64(0, cumCache-prevCumCache)
					} else {
						dIn, dOut, dCache = cumIn, cumOut, cumCache
						hasCumulative = true
					}
					prevCumIn, prevCumOut, prevCumCache = cumIn, cumOut, cumCache
				}
				tot := dIn + dOut + dCache
				if tot > 0 {
					rec.ModelCalls++
					rec.InputTokens += dIn
					rec.OutputTokens += dOut
					rec.CacheReadTokens += dCache
					rec.TotalTokens += tot
					if rec.PrimaryModel == "" {
						rec.PrimaryModel = "gpt-5-codex"
					}
					rate, priced := resolveNativeModelRate(rec.PrimaryModel)
					if priced {
						rec.Priced = true
					}
					cost := calcNativeCost(rate, dIn, dOut, dCache, 0)
					rec.CostUSD += cost
					addSessionBucket(rec, ts, tot, cost, 1, todayStr)
				}
			}
		}
	}

	if !latestTs.IsZero() {
		rec.UpdatedAtMs = latestTs.UnixMilli()
	}
	rec.Project = projectNameFromCwd(rec.Cwd, "Codex")
	if rec.Title == "" {
		rec.Title = rec.Project + " · " + baseID[:minInt(12, len(baseID))]
	}
	if rec.TotalTokens == 0 && rec.Turns == 0 {
		return nil, nil
	}
	return rec, nil
}

func parseGeminiJSONNative(path string, info fs.FileInfo, todayStr string) (*nativeSessionRecord, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return nil, nil
	}
	msgs, _ := doc["messages"].([]any)
	if len(msgs) == 0 {
		return nil, nil
	}
	baseID := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	rec := &nativeSessionRecord{
		ID:          baseID,
		Client:      "gemini",
		FilePath:    path,
		MtimeMs:     info.ModTime().UnixMilli(),
		FileSize:    info.Size(),
		UpdatedAtMs: info.ModTime().UnixMilli(),
		Daily:       map[string]*nativeDailyBucket{},
	}
	if sid := asString(doc["sessionId"]); sid != "" {
		rec.ID = sid
	}
	if proj := asString(doc["projectHash"]); proj != "" {
		rec.Project = proj[:minInt(12, len(proj))]
	}
	var latestTs time.Time
	for _, m := range msgs {
		mm, ok := m.(map[string]any)
		if !ok {
			continue
		}
		ts := parseFlexibleTimestamp(mm["timestamp"])
		if ts.After(latestTs) {
			latestTs = ts
		}
		t := strings.ToLower(asString(mm["type"]))
		txt := extractTextFromContent(mm["content"])
		if t == "user" && txt != "" {
			rec.Turns++
			if rec.Title == "" {
				rec.Title = cleanNativeSnippet(txt, 72)
			}
			rec.LastMessage = cleanNativeSnippet(txt, 110)
		}
		if mdl := asString(mm["model"]); mdl != "" {
			rec.PrimaryModel = mdl
		}
		if tks, ok := mm["tokens"].(map[string]any); ok {
			inTok := asInt64(tks["input"])
			outTok := asInt64(tks["output"]) + asInt64(tks["thoughts"])
			cRead := asInt64(tks["cached"])
			tot := inTok + outTok + cRead
			if tot > 0 {
				rec.ModelCalls++
				rec.InputTokens += inTok
				rec.OutputTokens += outTok
				rec.CacheReadTokens += cRead
				rec.TotalTokens += tot
				if ctx := inTok + cRead; ctx > rec.PeakContextTokens {
					rec.PeakContextTokens = ctx
				}
				if rec.PrimaryModel == "" {
					rec.PrimaryModel = "gemini-2.5-pro"
				}
				rate, priced := resolveNativeModelRate(rec.PrimaryModel)
				if priced {
					rec.Priced = true
				}
				cost := calcNativeCost(rate, inTok, outTok, cRead, 0)
				rec.CostUSD += cost
				addSessionBucket(rec, ts, tot, cost, 1, todayStr)
			}
		}
	}
	if !latestTs.IsZero() {
		rec.UpdatedAtMs = latestTs.UnixMilli()
	}
	if rec.Project == "" {
		rec.Project = "Gemini CLI"
	}
	if rec.Title == "" {
		rec.Title = "Gemini · " + baseID[:minInt(10, len(baseID))]
	}
	if rec.TotalTokens == 0 && rec.Turns == 0 {
		return nil, nil
	}
	return rec, nil
}

func parseRooCodeJSONNative(path string, info fs.FileInfo, todayStr string) (*nativeSessionRecord, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var msgs []map[string]any
	if json.Unmarshal(raw, &msgs) != nil || len(msgs) == 0 {
		return nil, nil
	}
	taskID := filepath.Base(filepath.Dir(path))
	rec := &nativeSessionRecord{
		ID:          taskID,
		Client:      "roo-code",
		FilePath:    path,
		MtimeMs:     info.ModTime().UnixMilli(),
		FileSize:    info.Size(),
		UpdatedAtMs: info.ModTime().UnixMilli(),
		Daily:       map[string]*nativeDailyBucket{},
		Project:     "Roo Code / Cline",
	}
	var latestTs time.Time
	for _, m := range msgs {
		ts := parseFlexibleTimestamp(m["ts"])
		if ts.After(latestTs) {
			latestTs = ts
		}
		say := strings.ToLower(asString(m["say"]))
		txt := asString(m["text"])
		switch say {
		case "text":
			if txt != "" {
				rec.Turns++
				if rec.Title == "" {
					rec.Title = cleanNativeSnippet(txt, 72)
				}
				rec.LastMessage = cleanNativeSnippet(txt, 110)
			}
		case "api_req_started":
			if txt == "" {
				continue
			}
			var meta map[string]any
			if json.Unmarshal([]byte(txt), &meta) != nil {
				continue
			}
			inTok := asInt64(meta["tokensIn"])
			outTok := asInt64(meta["tokensOut"])
			cRead := asInt64(meta["cacheReads"])
			cWrite := asInt64(meta["cacheWrites"])
			tot := inTok + outTok + cRead + cWrite
			if mdl := asString(meta["model"]); mdl != "" {
				rec.PrimaryModel = mdl
			}
			cost, _ := meta["cost"].(float64)
			if cost <= 0 && tot > 0 {
				rate, priced := resolveNativeModelRate(rec.PrimaryModel)
				if priced {
					rec.Priced = true
				}
				cost = calcNativeCost(rate, inTok, outTok, cRead, cWrite)
			} else if cost > 0 {
				rec.Priced = true
			}
			if tot > 0 || cost > 0 {
				rec.ModelCalls++
				rec.InputTokens += inTok
				rec.OutputTokens += outTok
				rec.CacheReadTokens += cRead
				rec.CacheWriteTokens += cWrite
				rec.TotalTokens += tot
				rec.CostUSD += cost
				addSessionBucket(rec, ts, tot, cost, 1, todayStr)
			}
		}
	}
	if !latestTs.IsZero() {
		rec.UpdatedAtMs = latestTs.UnixMilli()
	}
	if rec.Title == "" {
		rec.Title = "Roo · " + taskID[:minInt(10, len(taskID))]
	}
	if rec.TotalTokens == 0 && rec.Turns == 0 {
		return nil, nil
	}
	return rec, nil
}

func parseGenericChatJSONLNative(client, path string, info fs.FileInfo, archived bool, todayStr string) (*nativeSessionRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	baseID := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	rec := &nativeSessionRecord{
		ID:          baseID,
		Client:      client,
		FilePath:    path,
		MtimeMs:     info.ModTime().UnixMilli(),
		FileSize:    info.Size(),
		Archived:    archived,
		UpdatedAtMs: info.ModTime().UnixMilli(),
		Daily:       map[string]*nativeDailyBucket{},
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), maxLineBytesNative)
	var latestTs time.Time
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) < 2 || line[0] != '{' {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		ts := parseFlexibleTimestamp(obj["timestamp"])
		if ts.After(latestTs) {
			latestTs = ts
		}
		if cwd := asString(obj["cwd"]); cwd != "" && rec.Cwd == "" {
			rec.Cwd = cwd
		}
		if mdl := asString(obj["model"]); mdl != "" {
			rec.PrimaryModel = mdl
		}
		role := strings.ToLower(asString(obj["role"]))
		txt := extractTextFromContent(obj["content"])
		if role == "user" && txt != "" {
			rec.Turns++
			if rec.Title == "" {
				rec.Title = cleanNativeSnippet(txt, 72)
			}
			rec.LastMessage = cleanNativeSnippet(txt, 110)
		}
		if usage, ok := obj["usage"].(map[string]any); ok {
			inTok := asInt64(usage["input_tokens"])
			if inTok == 0 {
				inTok = asInt64(usage["prompt_tokens"])
			}
			outTok := asInt64(usage["output_tokens"])
			if outTok == 0 {
				outTok = asInt64(usage["completion_tokens"])
			}
			cRead := asInt64(usage["cache_read_input_tokens"])
			if cRead == 0 {
				cRead = asInt64(usage["cached_tokens"])
			}
			tot := inTok + outTok + cRead
			if tot > 0 {
				rec.ModelCalls++
				rec.InputTokens += inTok
				rec.OutputTokens += outTok
				rec.CacheReadTokens += cRead
				rec.TotalTokens += tot
				rate, priced := resolveNativeModelRate(rec.PrimaryModel)
				if priced {
					rec.Priced = true
				}
				cost := calcNativeCost(rate, inTok, outTok, cRead, 0)
				rec.CostUSD += cost
				addSessionBucket(rec, ts, tot, cost, 1, todayStr)
			}
		}
	}
	if !latestTs.IsZero() {
		rec.UpdatedAtMs = latestTs.UnixMilli()
	}
	fallbackProj := client
	if client == "qwen" {
		fallbackProj = "Qwen Code"
	} else if client == "openclaw" {
		fallbackProj = "OpenClaw"
	}
	rec.Project = projectNameFromCwd(rec.Cwd, fallbackProj)
	if rec.Title == "" {
		rec.Title = rec.Project + " · " + baseID[:minInt(10, len(baseID))]
	}
	if rec.TotalTokens == 0 && rec.Turns == 0 {
		return nil, nil
	}
	return rec, nil
}

type agTranscriptStep struct {
	Source           string `json:"source"`
	Type             string `json:"type"`
	CreatedAt        string `json:"created_at"`
	Model            string `json:"model"`
	InputTokens      int64  `json:"input_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	Content          string `json:"content"`
	ToolCalls        []struct {
		Name string `json:"name"`
	} `json:"tool_calls"`
}

func cleanAntigravityUserSnippet(raw string, maxLen int) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, "<USER_REQUEST>"); idx >= 0 {
		s = s[idx+len("<USER_REQUEST>"):]
		if end := strings.Index(s, "</USER_REQUEST>"); end >= 0 {
			s = s[:end]
		}
	}
	return cleanNativeSnippet(s, maxLen)
}

func parseAntigravityTranscriptNative(path string, info fs.FileInfo, todayStr string) (*nativeSessionRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// Path structure: .../.gemini/antigravity/brain/<conv-id>/.system_generated/logs/transcript.jsonl
	convID := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(path))))
	if convID == "" || convID == "." || convID == string(filepath.Separator) {
		convID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	rec := &nativeSessionRecord{
		ID:          "ag-" + convID,
		Client:      "antigravity",
		FilePath:    path,
		MtimeMs:     info.ModTime().UnixMilli(),
		FileSize:    info.Size(),
		UpdatedAtMs: info.ModTime().UnixMilli(),
		Project:     "Antigravity",
		Daily:       map[string]*nativeDailyBucket{},
	}

	reader := bufio.NewReaderSize(f, 256*1024)
	var latestTs time.Time
	tokMarker := []byte(`"input_tokens"`)
	outMarker := []byte(`"output_tokens"`)
	userMarker := []byte(`"USER_INPUT"`)
	userSrcMarker := []byte(`"USER`)

	for {
		line, rerr := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 2 && trimmed[0] == '{' &&
				(bytes.Contains(trimmed, tokMarker) || bytes.Contains(trimmed, outMarker) || bytes.Contains(trimmed, userMarker) || bytes.Contains(trimmed, userSrcMarker)) {
				var step agTranscriptStep
				if json.Unmarshal(trimmed, &step) == nil {
					ts := parseFlexibleTimestamp(step.CreatedAt)
					if ts.IsZero() {
						ts = info.ModTime()
					}
					if ts.After(latestTs) {
						latestTs = ts
					}
					srcUp := strings.ToUpper(strings.TrimSpace(step.Source))
					if strings.EqualFold(step.Type, "USER_INPUT") || srcUp == "USER" || srcUp == "USER_EXPLICIT" {
						rec.Turns++
						txt := cleanAntigravityUserSnippet(step.Content, 110)
						if txt != "" {
							scanTextForSkills(rec, txt)
							if rec.Title == "" {
								rec.Title = cleanAntigravityUserSnippet(step.Content, 72)
							}
							rec.LastMessage = txt
						}
					}
					for _, tc := range step.ToolCalls {
						if name := strings.TrimSpace(tc.Name); name != "" {
							rec.ToolCallsCount++
							incNativeMap(&rec.Tools, name)
						}
					}
					tot := step.InputTokens + step.OutputTokens + step.CacheReadTokens + step.CacheWriteTokens
					if tot > 0 {
						rec.ModelCalls++
						rec.InputTokens += step.InputTokens
						rec.OutputTokens += step.OutputTokens
						rec.CacheReadTokens += step.CacheReadTokens
						rec.CacheWriteTokens += step.CacheWriteTokens
						rec.TotalTokens += tot
						if ctx := step.InputTokens + step.CacheReadTokens; ctx > rec.PeakContextTokens {
							rec.PeakContextTokens = ctx
						}
						if m := strings.TrimSpace(step.Model); m != "" {
							rec.PrimaryModel = m
						}
						modelName := rec.PrimaryModel
						if modelName == "" {
							modelName = "gemini-3-pro"
						}
						rate, priced := resolveNativeModelRate(modelName)
						if priced {
							rec.Priced = true
						}
						cost := calcNativeCost(rate, step.InputTokens, step.OutputTokens, step.CacheReadTokens, step.CacheWriteTokens)
						rec.CostUSD += cost
						addSessionBucket(rec, ts, tot, cost, 1, todayStr)
					}
				}
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			break
		}
	}

	if !latestTs.IsZero() {
		rec.UpdatedAtMs = latestTs.UnixMilli()
	}
	if rec.Title == "" {
		rec.Title = "Antigravity · " + convID[:minInt(8, len(convID))]
	}
	if rec.TotalTokens == 0 && rec.Turns == 0 {
		return nil, nil
	}
	return rec, nil
}

func discoverNativeScanTargets(home string, extraDirs []string) ([]scanTarget, []string) {
	var targets []scanTarget
	var sources []string
	seenDir := map[string]bool{}

	addWalk := func(client, root string, ext string, archived bool) {
		root = strings.TrimSpace(root)
		if root == "" {
			return
		}
		clean := filepath.Clean(root)
		key := strings.ToLower(client + "|" + clean)
		if seenDir[key] {
			return
		}
		info, err := os.Stat(clean)
		if err != nil || !info.IsDir() {
			return
		}
		seenDir[key] = true
		sources = append(sources, client+":"+clean)

		count := 0
		_ = filepath.WalkDir(clean, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if name == "node_modules" || name == ".git" || name == "subagents" {
					return filepath.SkipDir
				}
				return nil
			}
			if count >= maxScanFilesPerRoot {
				return filepath.SkipAll
			}
			if !strings.HasSuffix(strings.ToLower(d.Name()), ext) {
				return nil
			}
			targets = append(targets, scanTarget{client: client, path: p, archived: archived})
			count++
			return nil
		})
	}

	// Claude Code
	if envDir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); envDir != "" {
		addWalk("claude", filepath.Join(envDir, "projects"), ".jsonl", false)
	}
	addWalk("claude", filepath.Join(home, ".claude", "projects"), ".jsonl", false)

	// Codex
	if envCodex := strings.TrimSpace(os.Getenv("CODEX_HOME")); envCodex != "" {
		addWalk("codex", filepath.Join(envCodex, "sessions"), ".jsonl", false)
		addWalk("codex", filepath.Join(envCodex, "archived_sessions"), ".jsonl", true)
	}
	addWalk("codex", filepath.Join(home, ".codex", "sessions"), ".jsonl", false)
	addWalk("codex", filepath.Join(home, ".codex", "archived_sessions"), ".jsonl", true)

	// Gemini CLI
	addWalk("gemini", filepath.Join(home, ".gemini", "tmp"), ".json", false)

	// Antigravity (direct scan of ~/.gemini/antigravity/brain/<conv-id>/.system_generated/logs/transcript.jsonl)
	addAntigravityBrain := func(brainRoot string) {
		clean := filepath.Clean(strings.TrimSpace(brainRoot))
		if clean == "" {
			return
		}
		key := strings.ToLower("antigravity|" + clean)
		if seenDir[key] {
			return
		}
		entries, err := os.ReadDir(clean)
		if err != nil {
			return
		}
		seenDir[key] = true
		sources = append(sources, "antigravity:"+clean)
		count := 0
		for _, ent := range entries {
			if !ent.IsDir() || count >= maxScanFilesPerRoot {
				continue
			}
			p := filepath.Join(clean, ent.Name(), ".system_generated", "logs", "transcript.jsonl")
			if st, serr := os.Stat(p); serr == nil && !st.IsDir() && st.Size() > 0 {
				targets = append(targets, scanTarget{client: "antigravity", path: p, archived: false})
				count++
			}
		}
	}
	addAntigravityBrain(filepath.Join(home, ".gemini", "antigravity", "brain"))

	// Roo Code / Cline (VS Code globalStorage)
	var editorBase string
	switch runtime.GOOS {
	case "windows":
		editorBase = strings.TrimSpace(os.Getenv("APPDATA"))
		if editorBase == "" {
			editorBase = filepath.Join(home, "AppData", "Roaming")
		}
	case "darwin":
		editorBase = filepath.Join(home, "Library", "Application Support")
	default:
		editorBase = filepath.Join(home, ".config")
	}
	if editorBase != "" {
		addWalk("roo-code", filepath.Join(editorBase, "Code", "User", "globalStorage", "rooveterinaryinc.roo-cline", "tasks"), "ui_messages.json", false)
		addWalk("roo-code", filepath.Join(editorBase, "Code", "User", "globalStorage", "saoudrizwan.claude-dev", "tasks"), "ui_messages.json", false)
	}

	// Qwen Code & OpenClaw default roots
	addWalk("qwen", filepath.Join(home, ".qwen", "projects"), ".jsonl", false)
	addWalk("openclaw", filepath.Join(home, ".openclaw", "agents"), ".jsonl", false)

	// Custom extra directories (supports both home-like roots containing .qwen/.openclaw/.claude/.codex
	// and direct per-client session folders)
	for _, d := range extraDirs {
		matchedSub := false
		subChecks := []struct {
			client   string
			sub      string
			ext      string
			archived bool
		}{
			{"claude", filepath.Join(d, ".claude", "projects"), ".jsonl", false},
			{"codex", filepath.Join(d, ".codex", "sessions"), ".jsonl", false},
			{"codex", filepath.Join(d, ".codex", "archived_sessions"), ".jsonl", true},
			{"gemini", filepath.Join(d, ".gemini", "tmp"), ".json", false},
			{"qwen", filepath.Join(d, ".qwen", "projects"), ".jsonl", false},
			{"openclaw", filepath.Join(d, ".openclaw", "agents"), ".jsonl", false},
		}
		for _, sc := range subChecks {
			if st, err := os.Stat(sc.sub); err == nil && st.IsDir() {
				addWalk(sc.client, sc.sub, sc.ext, sc.archived)
				matchedSub = true
			}
		}
		if matchedSub {
			continue
		}
		low := strings.ToLower(d)
		switch {
		case strings.Contains(low, "codex"):
			addWalk("codex", d, ".jsonl", strings.Contains(low, "archived"))
		case strings.Contains(low, "gemini"):
			addWalk("gemini", d, ".json", false)
		case strings.Contains(low, "qwen"):
			addWalk("qwen", d, ".jsonl", false)
		case strings.Contains(low, "openclaw"):
			addWalk("openclaw", d, ".jsonl", false)
		case strings.Contains(low, "roo") || strings.Contains(low, "cline"):
			addWalk("roo-code", d, "ui_messages.json", false)
		default:
			addWalk("claude", d, ".jsonl", false)
		}
	}

	return targets, sources
}

func (s *Service) nativeCacheFilePath() string {
	return filepath.Join(s.appDataDir(), s.appName(), "runtime", "insights-index-go-v1.json")
}

func (s *Service) loadNativeIndexLocked(path string) {
	if s.native.loadedPath == path && s.native.index != nil {
		return
	}
	s.native.loadedPath = path
	s.native.index = map[string]*nativeSessionRecord{}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return
	}
	var disk nativeDiskIndex
	if json.Unmarshal(raw, &disk) == nil && disk.Version == nativeIndexVersion && disk.Entries != nil {
		s.native.index = disk.Entries
	}
}

func (s *Service) saveNativeIndex(path string, entries map[string]*nativeSessionRecord) {
	disk := nativeDiskIndex{Version: nativeIndexVersion, Entries: entries}
	raw, err := json.Marshal(disk)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = fsutil.AtomicWriteFile(path, raw, 0o644)
}

func (s *Service) loadLegacyV3NonNativeLocked() []*nativeSessionRecord {
	legacyPath := s.CacheFilePath()
	info, err := os.Stat(legacyPath)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > 32<<20 {
		return nil
	}
	mt := info.ModTime().UnixMilli()
	if s.native.legacyMtime == mt && s.native.legacyRecs != nil {
		return s.native.legacyRecs
	}
	raw, err := os.ReadFile(legacyPath)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var disk struct {
		Entries map[string]struct {
			Data *nativeSessionRecord `json:"data"`
		} `json:"entries"`
	}
	if json.Unmarshal(raw, &disk) != nil || len(disk.Entries) == 0 {
		return nil
	}
	out := make([]*nativeSessionRecord, 0, len(disk.Entries))
	for _, entry := range disk.Entries {
		rec := entry.Data
		if rec == nil || rec.ID == "" {
			continue
		}
		// Claude / Codex / Gemini / Antigravity are scanned live natively in Go; absorb other clients (opencode/dsh/cursor)
		if rec.Client == "claude" || rec.Client == "codex" || rec.Client == "gemini" || rec.Client == "antigravity" {
			continue
		}
		if rec.TotalTokens == 0 && rec.Turns == 0 {
			continue
		}
		out = append(out, rec)
	}
	s.native.legacyMtime = mt
	s.native.legacyRecs = out
	return out
}

func (s *Service) collectNativeSessions(opts QueryOpts) ([]*nativeSessionRecord, []string) {
	home := strings.TrimSpace(opts.CustomHome)
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	todayStr := time.Now().Format("2006-01-02")
	scanKey := strings.ToLower(home) + "|" + strings.Join(opts.ExtraDirs, ";") + "|" + todayStr

	s.native.mu.Lock()
	if !opts.Force && s.native.lastScanKey == scanKey && time.Since(s.native.lastScanAt) < nativeMemCacheTTL && s.native.lastSessions != nil {
		sessions := s.native.lastSessions
		sources := s.native.lastSources
		s.native.mu.Unlock()
		return sessions, sources
	}
	cachePath := s.nativeCacheFilePath()
	s.loadNativeIndexLocked(cachePath)
	prevIndex := make(map[string]*nativeSessionRecord, len(s.native.index))
	for k, v := range s.native.index {
		prevIndex[k] = v
	}
	s.native.mu.Unlock()

	targets, sources := discoverNativeScanTargets(home, opts.ExtraDirs)

	type parseJob struct {
		target scanTarget
		info   fs.FileInfo
		key    string
	}
	var jobs []parseJob
	nextIndex := make(map[string]*nativeSessionRecord, len(targets))
	var sessions []*nativeSessionRecord
	dirty := false

	for _, t := range targets {
		info, err := os.Stat(t.path)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxFileBytesNative {
			continue
		}
		key := strings.ToLower(t.path)
		if cached := prevIndex[key]; cached != nil &&
			cached.MtimeMs == info.ModTime().UnixMilli() &&
			cached.FileSize == info.Size() &&
			(cached.TodayDate == "" || cached.TodayDate == todayStr) {
			nextIndex[key] = cached
			sessions = append(sessions, cached)
			continue
		}
		jobs = append(jobs, parseJob{target: t, info: info, key: key})
	}

	if len(jobs) > 0 {
		dirty = true
		workers := runtime.NumCPU()
		if workers > 8 {
			workers = 8
		}
		if workers < 2 {
			workers = 2
		}
		if workers > len(jobs) {
			workers = len(jobs)
		}
		jobCh := make(chan parseJob, len(jobs))
		for _, j := range jobs {
			jobCh <- j
		}
		close(jobCh)

		var (
			wg  sync.WaitGroup
			mu  sync.Mutex
		)
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range jobCh {
					var rec *nativeSessionRecord
					var perr error
					switch j.target.client {
					case "claude":
						rec, perr = parseClaudeJSONLNative(j.target.path, j.info, j.target.archived, todayStr)
					case "codex":
						rec, perr = parseCodexJSONLNative(j.target.path, j.info, j.target.archived, todayStr)
					case "gemini":
						rec, perr = parseGeminiJSONNative(j.target.path, j.info, todayStr)
					case "antigravity":
						rec, perr = parseAntigravityTranscriptNative(j.target.path, j.info, todayStr)
					case "roo-code":
						rec, perr = parseRooCodeJSONNative(j.target.path, j.info, todayStr)
					case "qwen", "openclaw":
						rec, perr = parseGenericChatJSONLNative(j.target.client, j.target.path, j.info, j.target.archived, todayStr)
					}
					if perr == nil && rec != nil {
						mu.Lock()
						nextIndex[j.key] = rec
						sessions = append(sessions, rec)
						mu.Unlock()
					}
				}
			}()
		}
		wg.Wait()
	}

	if len(nextIndex) != len(prevIndex) {
		dirty = true
	}

	s.native.mu.Lock()
	var legacyRecs []*nativeSessionRecord
	if strings.TrimSpace(opts.CustomHome) == "" {
		legacyRecs = s.loadLegacyV3NonNativeLocked()
	}
	allCombined := sessions
	if len(legacyRecs) > 0 {
		allCombined = make([]*nativeSessionRecord, 0, len(sessions)+len(legacyRecs))
		allCombined = append(allCombined, sessions...)
		allCombined = append(allCombined, legacyRecs...)
	}
	s.native.index = nextIndex
	s.native.lastScanAt = time.Now()
	s.native.lastScanKey = scanKey
	s.native.lastSessions = allCombined
	s.native.lastSources = sources
	s.native.mu.Unlock()

	if dirty && strings.TrimSpace(opts.CustomHome) == "" {
		snapshot := make(map[string]*nativeSessionRecord, len(nextIndex))
		for k, v := range nextIndex {
			snapshot[k] = v
		}
		go s.saveNativeIndex(cachePath, snapshot)
	}

	return allCombined, sources
}

// QueryNativeInsights computes full multi-client local token/cost analytics in pure Go with zero Node.js dependency.
func (s *Service) QueryNativeInsights(opts QueryOpts) map[string]any {
	t0 := time.Now()
	clientFilter := strings.ToLower(strings.TrimSpace(opts.Client))
	if clientFilter == "" {
		clientFilter = "all"
	}
	rng := strings.ToLower(strings.TrimSpace(opts.Range))
	if rng == "" {
		rng = "30d"
	}
	archiveMode := strings.ToLower(strings.TrimSpace(opts.ArchiveMode))
	if archiveMode == "" {
		if opts.IncludeArchived {
			archiveMode = "all"
		} else {
			archiveMode = "active"
		}
	}
	sortBy := strings.ToLower(strings.TrimSpace(opts.SortBy))
	if sortBy == "" {
		sortBy = "recent"
	}

	now := time.Now()
	endDateStr := now.Format("2006-01-02")
	var startDateStr string
	switch rng {
	case "today", "1d":
		startDateStr = endDateStr
	case "7d":
		startDateStr = now.AddDate(0, 0, -6).Format("2006-01-02")
	case "90d":
		startDateStr = now.AddDate(0, 0, -89).Format("2006-01-02")
	case "all":
		startDateStr = "2020-01-01"
	default:
		if opts.StartDate != "" {
			startDateStr = opts.StartDate
		} else {
			startDateStr = now.AddDate(0, 0, -29).Format("2006-01-02")
		}
		if opts.EndDate != "" {
			endDateStr = opts.EndDate
		}
	}

	allSessions, discoveredSources := s.collectNativeSessions(opts)

	// Per-client summary (for clients[] filter bar & alerts.LocalUsageFromInsightsResult)
	type clientAgg struct {
		detected bool
		sessions int
		tokens   int64
		cost     float64
	}
	cAgg := map[string]*clientAgg{}
	for _, cat := range nativeClientCatalog {
		cAgg[cat.ID] = &clientAgg{}
	}
	for _, src := range discoveredSources {
		if idx := strings.IndexByte(src, ':'); idx > 0 {
			cid := src[:idx]
			if ca := cAgg[cid]; ca != nil {
				ca.detected = true
			}
		}
	}

	activityMap := map[string]map[string]any{}
	for _, rec := range allSessions {
		if ca := cAgg[rec.Client]; ca != nil {
			ca.detected = true
			ca.sessions++
			ca.tokens += rec.TotalTokens
			ca.cost += rec.CostUSD
		}
		for dk, dv := range rec.Daily {
			cell := activityMap[dk]
			if cell == nil {
				cell = map[string]any{"date": dk, "tokens": int64(0), "costUsd": 0.0, "sessions": 0}
				activityMap[dk] = cell
			}
			cell["tokens"] = cell["tokens"].(int64) + dv.Tokens
			cell["costUsd"] = cell["costUsd"].(float64) + dv.CostUSD
			cell["sessions"] = cell["sessions"].(int) + 1
		}
	}

	clientsOut := make([]any, 0, len(nativeClientCatalog))
	for _, cat := range nativeClientCatalog {
		ca := cAgg[cat.ID]
		clientsOut = append(clientsOut, map[string]any{
			"id":           cat.ID,
			"name":         cat.Name,
			"label":        cat.Name,
			"detected":     ca.detected,
			"sessionCount": ca.sessions,
			"totalTokens":  ca.tokens,
			"costUsd":      round4(ca.cost),
		})
	}

	var (
		totalSessions     int
		archivedSessions  int
		pricedSessions    int
		cacheHitSessions  int
		totalTokens       int64
		inputTokens       int64
		outputTokens      int64
		cacheReadTokens   int64
		cacheWriteTokens  int64
		totalTurns        int
		totalCostUSD      float64
		totalToolCalls    int
		totalModelCalls   int
	)

	rangeDailyMap := map[string]*nativeDailyBucket{}
	todayHourly := make([]nativeHourlyBucket, 24)
	projectsRank := map[string]map[string]any{}
	toolsRank := map[string]int{}
	commandsRank := map[string]int{}
	skillsRank := map[string]int{}

	var matched []*nativeSessionRecord
	searchQ := strings.ToLower(strings.TrimSpace(opts.Q))

	for _, rec := range allSessions {
		if clientFilter != "all" && rec.Client != clientFilter {
			continue
		}
		if archiveMode == "active" && rec.Archived {
			continue
		}
		if archiveMode == "archived" && !rec.Archived {
			continue
		}
		sessDate := time.UnixMilli(rec.UpdatedAtMs).Local().Format("2006-01-02")
		hasDay := false
		for dk := range rec.Daily {
			if dk >= startDateStr && dk <= endDateStr {
				hasDay = true
				break
			}
		}
		if !hasDay && (sessDate < startDateStr || sessDate > endDateStr) {
			continue
		}
		if opts.Date != "" && rec.Daily[opts.Date] == nil && sessDate != opts.Date {
			continue
		}
		if opts.Project != "" && rec.Project != opts.Project {
			continue
		}
		if opts.Tool != "" && rec.Tools[opts.Tool] == 0 {
			continue
		}
		if opts.Skill != "" && rec.Skills[opts.Skill] == 0 {
			continue
		}

		matched = append(matched, rec)
		totalSessions++
		if rec.Archived {
			archivedSessions++
		}
		if rec.Priced {
			pricedSessions++
		}
		if rec.CacheReadTokens > 0 {
			cacheHitSessions++
		}

		totalTokens += rec.TotalTokens
		inputTokens += rec.InputTokens
		outputTokens += rec.OutputTokens
		cacheReadTokens += rec.CacheReadTokens
		cacheWriteTokens += rec.CacheWriteTokens
		totalTurns += rec.Turns
		totalCostUSD += rec.CostUSD
		totalToolCalls += rec.ToolCallsCount
		totalModelCalls += rec.ModelCalls

		for dk, dv := range rec.Daily {
			if dk < startDateStr || dk > endDateStr {
				continue
			}
			if opts.Date != "" && dk != opts.Date {
				continue
			}
			rd := rangeDailyMap[dk]
			if rd == nil {
				rd = &nativeDailyBucket{}
				rangeDailyMap[dk] = rd
			}
			rd.Tokens += dv.Tokens
			rd.CostUSD += dv.CostUSD
			rd.Calls += dv.Calls
		}

		if rec.TodayDate == endDateStr && len(rec.TodayHourly) > 0 {
			for hr, hb := range rec.TodayHourly {
				if hr >= 0 && hr < 24 {
					todayHourly[hr].Tokens += hb.Tokens
					todayHourly[hr].CostUSD += hb.CostUSD
					todayHourly[hr].Calls += hb.Calls
				}
			}
		} else if sessDate == endDateStr {
			hr := time.UnixMilli(rec.UpdatedAtMs).Local().Hour()
			if daySlice := rec.Daily[endDateStr]; daySlice != nil {
				todayHourly[hr].Tokens += daySlice.Tokens
				todayHourly[hr].CostUSD += daySlice.CostUSD
				todayHourly[hr].Calls += daySlice.Calls
			} else {
				todayHourly[hr].Tokens += rec.TotalTokens
				todayHourly[hr].CostUSD += rec.CostUSD
				todayHourly[hr].Calls += maxInt(1, rec.ModelCalls)
			}
		}

		pe := projectsRank[rec.Project]
		if pe == nil {
			pe = map[string]any{"name": rec.Project, "dir": rec.Cwd, "sessions": 0, "tokens": int64(0)}
			projectsRank[rec.Project] = pe
		}
		pe["sessions"] = pe["sessions"].(int) + 1
		pe["tokens"] = pe["tokens"].(int64) + rec.TotalTokens

		for k, v := range rec.Tools {
			toolsRank[k] += v
		}
		for k, v := range rec.Commands {
			commandsRank[k] += v
		}
		for k, v := range rec.Skills {
			skillsRank[k] += v
		}
	}

	// Build sorted series
	rangeDates := make([]string, 0, len(rangeDailyMap))
	for dk := range rangeDailyMap {
		rangeDates = append(rangeDates, dk)
	}
	sort.Strings(rangeDates)
	rangeSeries := make([]any, 0, len(rangeDates))
	for _, dk := range rangeDates {
		dv := rangeDailyMap[dk]
		rangeSeries = append(rangeSeries, map[string]any{
			"date":    dk,
			"tokens":  dv.Tokens,
			"costUsd": round4(dv.CostUSD),
			"calls":   dv.Calls,
		})
	}

	nowHour := now.Hour()
	hourlySeries := make([]any, 0, nowHour+1)
	for hr := 0; hr <= nowHour; hr++ {
		hourlySeries = append(hourlySeries, map[string]any{
			"date":    fmt.Sprintf("%02d:00", hr),
			"tokens":  todayHourly[hr].Tokens,
			"costUsd": round4(todayHourly[hr].CostUSD),
			"calls":   todayHourly[hr].Calls,
		})
	}

	actDates := make([]string, 0, len(activityMap))
	for dk := range activityMap {
		actDates = append(actDates, dk)
	}
	sort.Strings(actDates)
	activityHeatmap := make([]any, 0, len(actDates))
	for _, dk := range actDates {
		activityHeatmap = append(activityHeatmap, activityMap[dk])
	}

	// Sort & filter session rows
	var filtered []*nativeSessionRecord
	for _, rec := range matched {
		if searchQ != "" {
			hay := strings.ToLower(rec.Title + " " + rec.Project + " " + rec.Cwd + " " + rec.PrimaryModel + " " + rec.LastMessage + " " + rec.Client + " " + rec.ID)
			if !strings.Contains(hay, searchQ) {
				continue
			}
		}
		filtered = append(filtered, rec)
	}
	sort.Slice(filtered, func(i, j int) bool {
		switch sortBy {
		case "tokens":
			if filtered[i].TotalTokens != filtered[j].TotalTokens {
				return filtered[i].TotalTokens > filtered[j].TotalTokens
			}
		case "context":
			if filtered[i].PeakContextTokens != filtered[j].PeakContextTokens {
				return filtered[i].PeakContextTokens > filtered[j].PeakContextTokens
			}
		}
		return filtered[i].UpdatedAtMs > filtered[j].UpdatedAtMs
	})

	totalMatched := len(filtered)
	if len(filtered) > 300 {
		filtered = filtered[:300]
	}

	sessionRows := make([]any, 0, len(filtered))
	for _, rec := range filtered {
		denom := rec.InputTokens + rec.CacheReadTokens
		hitRate := 0.0
		if denom > 0 {
			hitRate = math.Round(float64(rec.CacheReadTokens)*1000/float64(denom)) / 10
		}
		dailyAny := make(map[string]any, len(rec.Daily))
		for dk, dv := range rec.Daily {
			dailyAny[dk] = map[string]any{
				"tokens":  dv.Tokens,
				"costUsd": round4(dv.CostUSD),
				"calls":   dv.Calls,
			}
		}
		sessionRows = append(sessionRows, map[string]any{
			"id":                rec.ID,
			"client":            rec.Client,
			"title":             rec.Title,
			"lastMessage":       rec.LastMessage,
			"project":           rec.Project,
			"cwd":               rec.Cwd,
			"archived":          rec.Archived,
			"updatedAtMs":       rec.UpdatedAtMs,
			"turns":             rec.Turns,
			"totalTokens":       rec.TotalTokens,
			"peakContextTokens": rec.PeakContextTokens,
			"cacheHitRate":      hitRate,
			"costUsd":           round4(rec.CostUSD),
			"model":             rec.PrimaryModel,
			"toolCalls":         rec.ToolCallsCount,
			"daily":             dailyAny,
		})
	}

	cacheDenom := inputTokens + cacheReadTokens
	cacheHitRate := 0.0
	if cacheDenom > 0 {
		cacheHitRate = float64(cacheReadTokens) * 100 / float64(cacheDenom)
	}
	cacheSavedUSD := (float64(cacheReadTokens) / 1e6) * 2.2

	projList := make([]map[string]any, 0, len(projectsRank))
	for _, v := range projectsRank {
		projList = append(projList, v)
	}
	sort.Slice(projList, func(i, j int) bool {
		return projList[i]["tokens"].(int64) > projList[j]["tokens"].(int64)
	})
	if len(projList) > 20 {
		projList = projList[:20]
	}

	return map[string]any{
		"ok":                   true,
		"engine":               "native-go",
		"elapsedMs":            time.Since(t0).Milliseconds(),
		"archiveMode":          archiveMode,
		"sortBy":               sortBy,
		"totalMatchedSessions": totalMatched,
		"cacheAnomalies":       []any{},
		"range": map[string]any{
			"preset":     rng,
			"startDate":  startDateStr,
			"endDate":    endDateStr,
			"filterDate": nilIfEmpty(opts.Date),
		},
		"activeClient":      clientFilter,
		"clients":           clientsOut,
		"discoveredSources": discoveredSources,
		"kpi": map[string]any{
			"totalSessions":    totalSessions,
			"archivedSessions": archivedSessions,
			"pricedSessions":   pricedSessions,
			"cacheHitSessions": cacheHitSessions,
			"totalTokens":      totalTokens,
			"inputTokens":      inputTokens,
			"outputTokens":     outputTokens,
			"cacheReadTokens":  cacheReadTokens,
			"cacheWriteTokens": cacheWriteTokens,
			"totalTurns":       totalTurns,
			"estimatedCostUsd": round2(totalCostUSD),
			"cacheSavedUsd":    round2(cacheSavedUSD),
			"cacheHitRate":     round2(cacheHitRate),
			"totalToolCalls":   totalToolCalls,
			"toolExecMs":       0,
			"activeDurationMs": 0,
			"totalModelCalls":  totalModelCalls,
			"outputTokPerSec":  0,
		},
		"rangeSeries":     rangeSeries,
		"hourlySeries":    hourlySeries,
		"activityHeatmap": activityHeatmap,
		"tokenBreakdown": map[string]any{
			"input":      inputTokens,
			"output":     outputTokens,
			"cacheRead":  cacheReadTokens,
			"cacheWrite": cacheWriteTokens,
		},
		"timingBreakdown": map[string]any{
			"waitMs":     0,
			"thinkMs":    0,
			"replyMs":    0,
			"toolArgMs":  0,
			"toolExecMs": 0,
			"overheadMs": 0,
		},
		"rankings": map[string]any{
			"projects": projList,
			"skills":   buildRankBlock(skillsRank),
			"tools":    buildRankBlock(toolsRank),
			"commands": buildRankBlock(commandsRank),
		},
		"sessions": sessionRows,
	}
}

func buildRankBlock(m map[string]int) map[string]any {
	type kv struct {
		name  string
		count int
	}
	arr := make([]kv, 0, len(m))
	total := 0
	for k, v := range m {
		arr = append(arr, kv{name: k, count: v})
		total += v
	}
	sort.Slice(arr, func(i, j int) bool { return arr[i].count > arr[j].count })
	if len(arr) > 20 {
		arr = arr[:20]
	}
	items := make([]map[string]any, 0, len(arr))
	for _, it := range arr {
		items = append(items, map[string]any{"name": it.name, "count": it.count})
	}
	return map[string]any{
		"totalKinds": len(m),
		"totalLoads": total,
		"totalCalls": total,
		"totalRuns":  total,
		"items":      items,
	}
}

func (s *Service) findNativeSessionRecord(client, sessID, customHome string, extraDirs []string) *nativeSessionRecord {
	sessions, _ := s.collectNativeSessions(QueryOpts{
		Client:     "all",
		Range:      "all",
		CustomHome: customHome,
		ExtraDirs:  extraDirs,
	})
	wantClient := strings.ToLower(strings.TrimSpace(client))
	for _, rec := range sessions {
		if rec.ID == sessID && (wantClient == "" || wantClient == "all" || rec.Client == wantClient) {
			return rec
		}
	}
	for _, rec := range sessions {
		if rec.ID == sessID {
			return rec
		}
	}
	return nil
}

// QueryNativeHandoff builds a concise Markdown session handoff pack purely in Go (zero Node dependency).
func (s *Service) QueryNativeHandoff(client, sessID string, extraDirs []string) (map[string]any, bool) {
	rec := s.findNativeSessionRecord(client, sessID, "", extraDirs)
	if rec == nil {
		return nil, false
	}
	var sb strings.Builder
	sb.WriteString("# 会话接力包 · ")
	sb.WriteString(rec.Title)
	sb.WriteString("\n\n")
	sb.WriteString(fmt.Sprintf("- 客户端：`%s`\n", rec.Client))
	sb.WriteString(fmt.Sprintf("- 项目：`%s`", rec.Project))
	if rec.Cwd != "" {
		sb.WriteString(fmt.Sprintf("（`%s`）", rec.Cwd))
	}
	sb.WriteString("\n")
	if rec.PrimaryModel != "" {
		sb.WriteString(fmt.Sprintf("- 主模型：`%s`\n", rec.PrimaryModel))
	}
	sb.WriteString(fmt.Sprintf("- 统计：%d 轮对话 · %d 次模型调用 · 累计 %d Tokens（约 $%.2f）\n", rec.Turns, rec.ModelCalls, rec.TotalTokens, rec.CostUSD))
	if rec.LastMessage != "" {
		sb.WriteString("\n## 最近上下文\n\n")
		sb.WriteString(rec.LastMessage)
		sb.WriteString("\n")
	}
	return map[string]any{
		"ok":       true,
		"engine":   "native-go",
		"client":   rec.Client,
		"id":       rec.ID,
		"title":    rec.Title,
		"project":  rec.Project,
		"cwd":      rec.Cwd,
		"markdown": sb.String(),
	}, true
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
func nilIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}
