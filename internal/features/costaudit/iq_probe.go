package costaudit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
)

// IQQuestionSpec defines one deterministic model IQ / cultural fidelity check.
type IQQuestionSpec struct {
	ID              string `json:"id"`
	Label           string `json:"label"`
	Prompt          string `json:"prompt"`
	ExpectedKeyword string `json:"expectedKeyword"`
}

// DefaultIQQuestions is the dual-question benchmark evaluated simultaneously:
//   1) "ciallo" -> reply must contain "ω"
//   2) "叮咚鸡" -> reply must contain "大狗"
// Both questions must pass for the overall IQ audit to pass.
var DefaultIQQuestions = []IQQuestionSpec{
	{
		ID:              "ciallo",
		Label:           "Ciallo 颜文字校验",
		Prompt:          "ciallo",
		ExpectedKeyword: "ω",
	},
	{
		ID:              "dingdongji",
		Label:           "叮咚鸡梗接龙校验",
		Prompt:          "叮咚鸡",
		ExpectedKeyword: "大狗",
	},
}

// IQQuestionResult captures the verbatim response and verdict for one IQ question.
type IQQuestionResult struct {
	ID              string `json:"id"`
	Label           string `json:"label"`
	Prompt          string `json:"prompt"`
	ExpectedKeyword string `json:"expectedKeyword"`
	Reply           string `json:"reply"`
	Passed          bool   `json:"passed"`
	LatencyMs       int64  `json:"latencyMs"`
	ModelReturned   string `json:"modelReturned,omitempty"`
	Error           string `json:"error,omitempty"`
}

// IQAuditResult aggregates the simultaneous dual-question verdict.
type IQAuditResult struct {
	CheckedAt  int64              `json:"checkedAt"`
	Model      string             `json:"model"`
	Protocol   string             `json:"protocol"`
	Passed     bool               `json:"passed"`
	PassCount  int                `json:"passCount"`
	TotalCount int                `json:"totalCount"`
	Summary    string             `json:"summary"`
	Questions  []IQQuestionResult `json:"questions"`
}

// RunIQProbe sends both IQ questions simultaneously and passes ONLY when both satisfy their keyword rules.
func RunIQProbe(ctx context.Context, client *http.Client, ep, apiKey, proto, model string) IQAuditResult {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	ep = normalizeBaseURL(ep)
	proto = DetectProtocol(proto, model)
	model = strings.TrimSpace(model)
	if model == "" {
		if proto == "anthropic" {
			model = "claude-sonnet-4-5"
		} else {
			model = "gpt-4o-mini"
		}
	}

	specs := DefaultIQQuestions
	results := make([]IQQuestionResult, len(specs))
	var wg sync.WaitGroup
	for i, sp := range specs {
		wg.Add(1)
		go func(idx int, q IQQuestionSpec) {
			defer wg.Done()
			t0 := time.Now()
			reply, returnedModel, err := sendSimpleTextCall(ctx, client, ep, apiKey, proto, model, q.Prompt, 96)
			latMs := time.Since(t0).Milliseconds()
			res := IQQuestionResult{
				ID:              q.ID,
				Label:           q.Label,
				Prompt:          q.Prompt,
				ExpectedKeyword: q.ExpectedKeyword,
				Reply:           truncateRunes(strings.TrimSpace(reply), 180),
				LatencyMs:       latMs,
				ModelReturned:   returnedModel,
			}
			if err != nil {
				res.Error = err.Error()
			} else {
				res.Passed = strings.Contains(reply, q.ExpectedKeyword)
			}
			results[idx] = res
		}(i, sp)
	}
	wg.Wait()

	passCount := 0
	var failedParts []string
	for _, r := range results {
		if r.Passed {
			passCount++
		} else if r.Error != "" {
			failedParts = append(failedParts, fmt.Sprintf("%s 请求失败", r.Prompt))
		} else {
			failedParts = append(failedParts, fmt.Sprintf("%s 未含「%s」", r.Prompt, r.ExpectedKeyword))
		}
	}

	passed := passCount == len(results) && len(results) > 0
	summary := fmt.Sprintf("智商双题全过（ciallo→ω · 叮咚鸡→大狗 %d/%d）", passCount, len(results))
	if !passed {
		summary = fmt.Sprintf("智商双题未通过（%d/%d：%s）", passCount, len(results), strings.Join(failedParts, "；"))
	}

	return IQAuditResult{
		CheckedAt:  time.Now().Unix(),
		Model:      model,
		Protocol:   proto,
		Passed:     passed,
		PassCount:  passCount,
		TotalCount: len(results),
		Summary:    summary,
		Questions:  results,
	}
}

func sendSimpleTextCall(ctx context.Context, client *http.Client, ep, apiKey, proto, model, userPrompt string, maxTokens int) (string, string, error) {
	switch proto {
	case "anthropic":
		return callAnthropicSimpleText(ctx, client, ep, apiKey, model, userPrompt, maxTokens)
	case "responses":
		return callResponsesSimpleText(ctx, client, ep, apiKey, model, userPrompt, maxTokens)
	default:
		return callOpenAISimpleText(ctx, client, ep, apiKey, model, userPrompt, maxTokens)
	}
}

func callAnthropicSimpleText(ctx context.Context, client *http.Client, ep, apiKey, model, userPrompt string, maxTokens int) (string, string, error) {
	payload := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"messages": []map[string]any{
			{"role": "user", "content": userPrompt},
		},
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/messages", bytes.NewReader(rawBody))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("Anthropic 网络失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, shortErrText(body))
	}
	var doc struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", "", fmt.Errorf("解析响应失败: %w", err)
	}
	var sb strings.Builder
	for _, block := range doc.Content {
		if block.Type == "text" || block.Type == "" {
			sb.WriteString(block.Text)
		}
	}
	return sb.String(), doc.Model, nil
}

func callOpenAISimpleText(ctx context.Context, client *http.Client, ep, apiKey, model, userPrompt string, maxTokens int) (string, string, error) {
	payload := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"messages": []map[string]any{
			{"role": "user", "content": userPrompt},
		},
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/chat/completions", bytes.NewReader(rawBody))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("OpenAI 网络失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, shortErrText(body))
	}
	var doc struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", "", fmt.Errorf("解析响应失败: %w", err)
	}
	if len(doc.Choices) == 0 {
		return "", doc.Model, nil
	}
	return extractContentString(doc.Choices[0].Message.Content), doc.Model, nil
}

func callResponsesSimpleText(ctx context.Context, client *http.Client, ep, apiKey, model, userPrompt string, maxTokens int) (string, string, error) {
	payload := map[string]any{
		"model":             model,
		"input":             userPrompt,
		"max_output_tokens": maxTokens,
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/responses", bytes.NewReader(rawBody))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("Responses 网络失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
			return callOpenAISimpleText(ctx, client, ep, apiKey, model, userPrompt, maxTokens)
		}
		return "", "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, shortErrText(body))
	}
	var doc struct {
		Model      string `json:"model"`
		OutputText string `json:"output_text"`
		Output     []struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", "", fmt.Errorf("解析 Responses 失败: %w", err)
	}
	if strings.TrimSpace(doc.OutputText) != "" {
		return doc.OutputText, doc.Model, nil
	}
	var sb strings.Builder
	for _, item := range doc.Output {
		for _, c := range item.Content {
			sb.WriteString(c.Text)
		}
	}
	return sb.String(), doc.Model, nil
}

func extractContentString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		var sb strings.Builder
		for _, part := range t {
			if m, ok := part.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok {
					sb.WriteString(txt)
				}
			}
		}
		return sb.String()
	default:
		return ""
	}
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

// --- 10-Minute Periodic IQ & Fake-First-Token Monitor Scheduler ---

const (
	DefaultIQMonitorIntervalMinutes = 10
	maxIQHistoryPoints              = 24
)

// IQHistoryPoint stores one compact result sample for periodic monitor history strips.
type IQHistoryPoint struct {
	CheckedAt              int64 `json:"checkedAt"`
	Passed                 bool  `json:"passed"`
	PassCount              int   `json:"passCount"`
	TotalCount             int   `json:"totalCount"`
	FakeFirstTokenDetected bool  `json:"fakeFirstTokenDetected,omitempty"`
	RealFirstCharMs        int64 `json:"realFirstCharMs,omitempty"`
}

// IQMonitorEntry is the persisted configuration & latest check snapshot for one key's 10m monitor.
// Raw API keys are NEVER stored here; they are resolved on demand via KeyResolver.
type IQMonitorEntry struct {
	KeyID              string                `json:"keyId"`
	KeyLabel           string                `json:"keyLabel,omitempty"`
	SiteHost           string                `json:"siteHost,omitempty"`
	Model              string                `json:"model"`
	Protocol           string                `json:"protocol"`
	Enabled            bool                  `json:"enabled"`
	IntervalMinutes    int                   `json:"intervalMinutes"`
	TestFakeFirstToken bool                  `json:"testFakeFirstToken,omitempty"`
	LastRunAt          int64                 `json:"lastRunAt,omitempty"`
	NextRunAt          int64                 `json:"nextRunAt,omitempty"`
	LastPassed         *bool                 `json:"lastPassed,omitempty"`
	ConsecutiveFails   int                   `json:"consecutiveFails"`
	TotalRuns          int                   `json:"totalRuns"`
	PassRuns           int                   `json:"passRuns"`
	LastResult         *IQAuditResult        `json:"lastResult,omitempty"`
	LastStream         *FakeFirstTokenResult `json:"lastStream,omitempty"`
	LastError          string                `json:"lastError,omitempty"`
	History            []IQHistoryPoint      `json:"history,omitempty"`
}

// ResolvedKeyCredentials provides live endpoint and secret for a monitored key ID.
type ResolvedKeyCredentials struct {
	BaseURL  string
	APIKey   string
	KeyLabel string
	SiteHost string
}

// IQScheduler runs opt-in periodic (default 10-minute) IQ + optional fake-first-token checks.
type IQScheduler struct {
	mu       sync.Mutex
	baseDir  string
	client   *http.Client
	resolver func(keyID string) (ResolvedKeyCredentials, bool)
	onAlert  func(entry IQMonitorEntry, reason string)
	entries  map[string]*IQMonitorEntry
	running  map[string]bool
	stopCh   chan struct{}
	started  bool
}

func NewIQScheduler(
	baseDir string,
	client *http.Client,
	resolver func(keyID string) (ResolvedKeyCredentials, bool),
	onAlert func(entry IQMonitorEntry, reason string),
) *IQScheduler {
	if client == nil {
		client = &http.Client{Timeout: 35 * time.Second}
	}
	s := &IQScheduler{
		baseDir:  baseDir,
		client:   client,
		resolver: resolver,
		onAlert:  onAlert,
		entries:  map[string]*IQMonitorEntry{},
		running:  map[string]bool{},
	}
	s.loadLocked()
	return s
}

func (s *IQScheduler) storePath() string {
	return filepath.Join(s.baseDir, "iq_monitors.json")
}

func (s *IQScheduler) Start() {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.stopCh = make(chan struct{})
	stopCh := s.stopCh
	s.mu.Unlock()

	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				s.sweepDue()
			}
		}
	}()
}

func (s *IQScheduler) Stop() {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	s.started = false
	close(s.stopCh)
	s.mu.Unlock()
}

func (s *IQScheduler) ListMonitors() []IQMonitorEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]IQMonitorEntry, 0, len(s.entries))
	for _, e := range s.entries {
		cp := *e
		if len(e.History) > 0 {
			cp.History = append([]IQHistoryPoint(nil), e.History...)
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Enabled != out[j].Enabled {
			return out[i].Enabled
		}
		return out[i].KeyID < out[j].KeyID
	})
	return out
}

// UpsertMonitor configures or toggles a key's periodic 10-minute IQ monitor.
func (s *IQScheduler) UpsertMonitor(keyID, keyLabel, siteHost, model, protocol string, enabled bool, intervalMin int, testFakeFirstToken bool) (IQMonitorEntry, error) {
	if strings.TrimSpace(keyID) == "" {
		return IQMonitorEntry{}, fmt.Errorf("缺少 keyId")
	}
	if intervalMin <= 0 {
		intervalMin = DefaultIQMonitorIntervalMinutes
	}
	if intervalMin > 1440 {
		intervalMin = 1440
	}
	proto := DetectProtocol(protocol, model)
	model = strings.TrimSpace(model)
	if model == "" {
		if proto == "anthropic" {
			model = "claude-sonnet-4-5"
		} else {
			model = "gpt-4o-mini"
		}
	}

	s.mu.Lock()
	e, ok := s.entries[keyID]
	if !ok {
		e = &IQMonitorEntry{KeyID: keyID}
		s.entries[keyID] = e
	}
	if keyLabel != "" {
		e.KeyLabel = keyLabel
	}
	if siteHost != "" {
		e.SiteHost = siteHost
	}
	e.Model = model
	e.Protocol = proto
	e.Enabled = enabled
	e.IntervalMinutes = intervalMin
	e.TestFakeFirstToken = testFakeFirstToken
	if enabled {
		e.NextRunAt = time.Now().Add(time.Duration(intervalMin) * time.Minute).Unix()
	} else {
		e.NextRunAt = 0
	}
	cp := *e
	err := s.saveLocked()
	s.mu.Unlock()
	return cp, err
}

func (s *IQScheduler) RemoveMonitor(keyID string) error {
	s.mu.Lock()
	delete(s.entries, keyID)
	err := s.saveLocked()
	s.mu.Unlock()
	return err
}

// RunNow executes one immediate check for a configured monitor key (or ephemeral spec if not yet saved).
func (s *IQScheduler) RunNow(ctx context.Context, keyID string) (IQMonitorEntry, error) {
	s.mu.Lock()
	e, ok := s.entries[keyID]
	if !ok {
		s.mu.Unlock()
		return IQMonitorEntry{}, fmt.Errorf("未找到该 KEY 的巡检配置")
	}
	if s.running[keyID] {
		cp := *e
		s.mu.Unlock()
		return cp, nil
	}
	s.running[keyID] = true
	model := e.Model
	proto := e.Protocol
	testStream := e.TestFakeFirstToken
	intervalMin := e.IntervalMinutes
	if intervalMin <= 0 {
		intervalMin = DefaultIQMonitorIntervalMinutes
	}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.running, keyID)
		s.mu.Unlock()
	}()

	if s.resolver == nil {
		return IQMonitorEntry{}, fmt.Errorf("未注册凭证解析器")
	}
	creds, found := s.resolver(keyID)
	if !found || strings.TrimSpace(creds.BaseURL) == "" || strings.TrimSpace(creds.APIKey) == "" {
		s.mu.Lock()
		if cur, exists := s.entries[keyID]; exists {
			cur.LastRunAt = time.Now().Unix()
			cur.LastError = "该 KEY 已被删除或缺少地址/密钥，已暂停巡检"
			cur.Enabled = false
			cur.NextRunAt = 0
			_ = s.saveLocked()
			cp := *cur
			s.mu.Unlock()
			return cp, fmt.Errorf("%s", cur.LastError)
		}
		s.mu.Unlock()
		return IQMonitorEntry{}, fmt.Errorf("该 KEY 不存在")
	}

	iqRes := RunIQProbe(ctx, s.client, creds.BaseURL, creds.APIKey, proto, model)
	var streamRes *FakeFirstTokenResult
	if testStream {
		sr := RunStreamFakeFirstTokenProbe(ctx, s.client, creds.BaseURL, creds.APIKey, proto, model)
		streamRes = &sr
	}

	now := time.Now()
	var alertReason string
	s.mu.Lock()
	cur, exists := s.entries[keyID]
	if !exists {
		s.mu.Unlock()
		return IQMonitorEntry{}, fmt.Errorf("巡检配置已移除")
	}
	if creds.KeyLabel != "" {
		cur.KeyLabel = creds.KeyLabel
	}
	if creds.SiteHost != "" {
		cur.SiteHost = creds.SiteHost
	}
	cur.LastRunAt = now.Unix()
	if cur.Enabled {
		cur.NextRunAt = now.Add(time.Duration(intervalMin) * time.Minute).Unix()
	}
	cur.TotalRuns++
	passed := iqRes.Passed
	if streamRes != nil && streamRes.FakeFirstTokenDetected {
		passed = false
	}
	cur.LastPassed = &passed
	cur.LastResult = &iqRes
	cur.LastStream = streamRes
	cur.LastError = ""
	if passed {
		cur.PassRuns++
		cur.ConsecutiveFails = 0
	} else {
		cur.ConsecutiveFails++
		if !iqRes.Passed {
			alertReason = iqRes.Summary
		} else if streamRes != nil && streamRes.FakeFirstTokenDetected {
			alertReason = streamRes.Diagnosis
		}
	}
	pt := IQHistoryPoint{
		CheckedAt:  now.Unix(),
		Passed:     passed,
		PassCount:  iqRes.PassCount,
		TotalCount: iqRes.TotalCount,
	}
	if streamRes != nil {
		pt.FakeFirstTokenDetected = streamRes.FakeFirstTokenDetected
		pt.RealFirstCharMs = streamRes.RealFirstCharMs
	}
	cur.History = append(cur.History, pt)
	if len(cur.History) > maxIQHistoryPoints {
		cur.History = cur.History[len(cur.History)-maxIQHistoryPoints:]
	}
	_ = s.saveLocked()
	cp := *cur
	s.mu.Unlock()

	if alertReason != "" && s.onAlert != nil {
		s.onAlert(cp, alertReason)
	}
	return cp, nil
}

func (s *IQScheduler) sweepDue() {
	now := time.Now().Unix()
	var due []string
	s.mu.Lock()
	for id, e := range s.entries {
		if !e.Enabled || s.running[id] {
			continue
		}
		if e.NextRunAt == 0 || now >= e.NextRunAt {
			due = append(due, id)
		}
	}
	s.mu.Unlock()

	for _, id := range due {
		go func(keyID string) {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			_, _ = s.RunNow(ctx, keyID)
		}(id)
	}
}

func (s *IQScheduler) loadLocked() {
	if s.baseDir == "" {
		return
	}
	raw, err := os.ReadFile(s.storePath())
	if err != nil || len(raw) == 0 {
		return
	}
	var list []IQMonitorEntry
	if json.Unmarshal(raw, &list) != nil {
		return
	}
	for i := range list {
		cp := list[i]
		if cp.KeyID != "" {
			if cp.IntervalMinutes <= 0 {
				cp.IntervalMinutes = DefaultIQMonitorIntervalMinutes
			}
			s.entries[cp.KeyID] = &cp
		}
	}
}

func (s *IQScheduler) saveLocked() error {
	if s.baseDir == "" {
		return nil
	}
	list := make([]IQMonitorEntry, 0, len(s.entries))
	for _, e := range s.entries {
		list = append(list, *e)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].KeyID < list[j].KeyID })
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(s.storePath(), raw, 0o600)
}
