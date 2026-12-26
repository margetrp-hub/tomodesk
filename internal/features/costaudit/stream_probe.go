package costaudit

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// StreamChunkSample captures one key timing milestone in an SSE stream for UI diagnosis.
type StreamChunkSample struct {
	OffsetMs int64  `json:"offsetMs"`
	Kind     string `json:"kind"` // "first_sse" | "empty" | "reasoning" | "first_char" | "second_char" | "stall" | "done"
	Text     string `json:"text,omitempty"`
}

// FakeFirstTokenResult diagnoses fake-first-token (假首字) / fake-TTFT / buffered pseudo-streaming tricks.
type FakeFirstTokenResult struct {
	CheckedAt                 int64               `json:"checkedAt"`
	Model                     string              `json:"model"`
	Protocol                  string              `json:"protocol"`
	HeaderTTFBMs              int64               `json:"headerTtfbMs"`
	FirstSSEEventMs           int64               `json:"firstSseEventMs"`
	FirstReasoningMs          int64               `json:"firstReasoningMs,omitempty"`
	RealFirstCharMs           int64               `json:"realFirstCharMs"`
	SecondVisibleChunkMs      int64               `json:"secondVisibleChunkMs,omitempty"`
	SecondChunkGapMs          int64               `json:"secondChunkGapMs"`
	MaxInterChunkGapMs        int64               `json:"maxInterChunkGapMs"`
	TotalDurationMs           int64               `json:"totalDurationMs"`
	EmptyChunksBeforeRealChar int                 `json:"emptyChunksBeforeRealChar"`
	WhitespaceOnlyChunks      int                 `json:"whitespaceOnlyChunks"`
	VisibleChunks             int                 `json:"visibleChunks"`
	TotalChunks               int                 `json:"totalChunks"`
	OutputChars               int                 `json:"outputChars"`
	FirstVisibleText          string              `json:"firstVisibleText,omitempty"`
	OutputPreview             string              `json:"outputPreview,omitempty"`
	FakeFirstTokenDetected    bool                `json:"fakeFirstTokenDetected"`
	FakeType                  string              `json:"fakeType"` // "clean" | "empty_padding" | "first_char_stall" | "buffered_dump" | "unverified"
	Diagnosis                 string              `json:"diagnosis"`
	Timeline                  []StreamChunkSample `json:"timeline,omitempty"`
	Error                     string              `json:"error,omitempty"`
}

const fakeFirstTokenPrompt = "请连续输出数字 1 到 20，用中文逗号隔开，不要任何额外解释。"

// RunStreamFakeFirstTokenProbe opens a real SSE stream and measures header TTFB, first SSE packet,
// empty padding packets, real first visible character latency, and post-first-char stall gap.
func RunStreamFakeFirstTokenProbe(ctx context.Context, client *http.Client, ep, apiKey, proto, model string) FakeFirstTokenResult {
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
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

	res := FakeFirstTokenResult{
		CheckedAt: time.Now().Unix(),
		Model:     model,
		Protocol:  proto,
		FakeType:  "unverified",
	}

	req, err := buildStreamRequest(ctx, ep, apiKey, proto, model)
	if err != nil {
		res.Error = err.Error()
		res.Diagnosis = "构造流式探测请求失败"
		return res
	}

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		res.Error = fmt.Sprintf("流式探测网络失败: %v", err)
		res.Diagnosis = res.Error
		return res
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		if proto == "responses" {
			_ = resp.Body.Close()
			proto = "openai"
			res.Protocol = proto
			req2, err2 := buildStreamRequest(ctx, ep, apiKey, proto, model)
			if err2 != nil {
				res.Error = err2.Error()
				return res
			}
			start = time.Now()
			resp, err = client.Do(req2)
			if err != nil {
				res.Error = fmt.Sprintf("流式探测回退失败: %v", err)
				return res
			}
		}
	}
	defer resp.Body.Close()
	res.HeaderTTFBMs = time.Since(start).Milliseconds()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		res.Error = fmt.Sprintf("流式接口返回 HTTP %d: %s", resp.StatusCode, shortErrText(body))
		res.Diagnosis = res.Error
		return res
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)

	var (
		hasFirstSSE     bool
		hasRealFirst    bool
		hasSecondReal   bool
		hasReasoning    bool
		lastVisibleAtMs int64
		currentEvent    string
		fullOutput      strings.Builder
		timeline        []StreamChunkSample
	)

	addSample := func(offset int64, kind, txt string) {
		if len(timeline) < 10 {
			timeline = append(timeline, StreamChunkSample{
				OffsetMs: offset,
				Kind:     kind,
				Text:     truncateRunes(txt, 24),
			})
		}
	}

	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		nowMs := time.Since(start).Milliseconds()

		// SSE comment keepalive (e.g. ": keepalive" or ": ping")
		if strings.HasPrefix(line, ":") {
			res.TotalChunks++
			if !hasFirstSSE {
				hasFirstSSE = true
				res.FirstSSEEventMs = nowMs
				addSample(nowMs, "first_sse", "keepalive")
			}
			if !hasRealFirst {
				res.EmptyChunksBeforeRealChar++
			}
			continue
		}

		if strings.HasPrefix(line, "event:") {
			currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}

		if !strings.HasPrefix(line, "data:") {
			continue
		}
		dataStr := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if dataStr == "" {
			continue
		}
		if dataStr == "[DONE]" {
			addSample(nowMs, "done", "[DONE]")
			break
		}

		res.TotalChunks++
		if !hasFirstSSE {
			hasFirstSSE = true
			res.FirstSSEEventMs = nowMs
			addSample(nowMs, "first_sse", currentEvent)
		}

		visibleDelta, reasoningDelta, isStop := parseSSEDelta(proto, currentEvent, []byte(dataStr))
		if isStop {
			addSample(nowMs, "done", "stop")
			continue
		}

		if reasoningDelta != "" && !hasReasoning {
			hasReasoning = true
			res.FirstReasoningMs = nowMs
			addSample(nowMs, "reasoning", reasoningDelta)
		}

		if visibleDelta == "" {
			if !hasRealFirst {
				res.EmptyChunksBeforeRealChar++
			}
			continue
		}

		if strings.TrimSpace(visibleDelta) == "" {
			if !hasRealFirst {
				res.EmptyChunksBeforeRealChar++
				res.WhitespaceOnlyChunks++
			}
			fullOutput.WriteString(visibleDelta)
			continue
		}

		// Real visible non-whitespace character arrived!
		fullOutput.WriteString(visibleDelta)
		res.VisibleChunks++
		if !hasRealFirst {
			hasRealFirst = true
			res.RealFirstCharMs = nowMs
			res.FirstVisibleText = truncateRunes(visibleDelta, 24)
			lastVisibleAtMs = nowMs
			addSample(nowMs, "first_char", visibleDelta)
		} else {
			gap := nowMs - lastVisibleAtMs
			if gap > res.MaxInterChunkGapMs {
				res.MaxInterChunkGapMs = gap
			}
			if !hasSecondReal {
				hasSecondReal = true
				res.SecondVisibleChunkMs = nowMs
				res.SecondChunkGapMs = gap
				addSample(nowMs, "second_char", visibleDelta)
			} else if gap >= 2000 {
				addSample(nowMs, "stall", fmt.Sprintf("卡顿 %dms", gap))
			}
			lastVisibleAtMs = nowMs
		}
	}

	res.TotalDurationMs = time.Since(start).Milliseconds()
	outStr := strings.TrimSpace(fullOutput.String())
	res.OutputChars = len([]rune(outStr))
	res.OutputPreview = truncateRunes(outStr, 100)
	res.Timeline = timeline

	if err := scanner.Err(); err != nil && res.OutputChars == 0 {
		res.Error = fmt.Sprintf("读取 SSE 流失败: %v", err)
		res.Diagnosis = res.Error
		return res
	}

	classifyFakeFirstToken(&res)
	return res
}

func classifyFakeFirstToken(res *FakeFirstTokenResult) {
	if res.VisibleChunks == 0 {
		res.FakeType = "unverified"
		res.Diagnosis = "未在流式响应中解析到可见文本内容"
		return
	}

	emptyLag := res.RealFirstCharMs - res.FirstSSEEventMs
	headerLag := res.RealFirstCharMs - res.HeaderTTFBMs
	tailSpan := res.TotalDurationMs - res.RealFirstCharMs
	firstRunes := len([]rune(strings.TrimSpace(res.FirstVisibleText)))

	// Pattern 1: Empty SSE padding / keepalive / whitespace burst masking real latency
	// Guard: do NOT false-positive when a reasoning model is actively streaming thinking tokens.
	if res.FirstReasoningMs == 0 && (
		(emptyLag >= 1500 && res.EmptyChunksBeforeRealChar >= 2) ||
		(res.WhitespaceOnlyChunks >= 2 && emptyLag >= 800) ||
		(res.HeaderTTFBMs < 500 && res.FirstSSEEventMs < 600 && emptyLag >= 2000 && res.EmptyChunksBeforeRealChar >= 1)) {
		res.FakeFirstTokenDetected = true
		res.FakeType = "empty_padding"
		res.Diagnosis = fmt.Sprintf(
			"检测到「空包假首字」：首包 %dms 返回了 %d 个空/空白包，但真实首字直到 %dms 才出现（虚标提前 %dms）",
			res.FirstSSEEventMs, res.EmptyChunksBeforeRealChar, res.RealFirstCharMs, emptyLag,
		)
		return
	}

	// Pattern 2: Bait 1-3 chars fast, then stall >= 2.5s before 2nd visible chunk
	if res.SecondChunkGapMs >= 2500 && firstRunes <= 3 && res.VisibleChunks >= 2 {
		res.FakeFirstTokenDetected = true
		res.FakeType = "first_char_stall"
		res.Diagnosis = fmt.Sprintf(
			"检测到「假首字卡顿」：%dms 抢先吐出「%s」后卡顿 %dms 才继续输出第二包，典型伪装低首字手法",
			res.RealFirstCharMs, res.FirstVisibleText, res.SecondChunkGapMs,
		)
		return
	}

	// Pattern 3: Buffered pseudo-streaming dump (non-streaming upstream wrapped as fake SSE)
	if res.RealFirstCharMs >= 2000 && headerLag >= 1500 && res.VisibleChunks <= 2 && res.OutputChars >= 20 && tailSpan <= 120 {
		res.FakeFirstTokenDetected = true
		res.FakeType = "buffered_dump"
		res.Diagnosis = fmt.Sprintf(
			"检测到「伪流式整包回吐」：等待 %dms 后仅用 %d 包瞬间吐出全部 %d 字，疑似非流式缓冲转发",
			res.RealFirstCharMs, res.VisibleChunks, res.OutputChars,
		)
		return
	}

	res.FakeFirstTokenDetected = false
	res.FakeType = "clean"
	if res.FirstReasoningMs > 0 {
		res.Diagnosis = fmt.Sprintf(
			"真实流式正常（含推理过程：思考首包 %dms，可见首字 %dms，次包间隔 %dms）",
			res.FirstReasoningMs, res.RealFirstCharMs, res.SecondChunkGapMs,
		)
	} else {
		res.Diagnosis = fmt.Sprintf(
			"真实流式首字正常（真实首字 %dms，前置空包 %d 个，次包间隔 %dms，共 %d 包）",
			res.RealFirstCharMs, res.EmptyChunksBeforeRealChar, res.SecondChunkGapMs, res.VisibleChunks,
		)
	}
}

func buildStreamRequest(ctx context.Context, ep, apiKey, proto, model string) (*http.Request, error) {
	switch proto {
	case "anthropic":
		payload := map[string]any{
			"model":      model,
			"max_tokens": 128,
			"stream":     true,
			"messages": []map[string]any{
				{"role": "user", "content": fakeFirstTokenPrompt},
			},
		}
		raw, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/messages", bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		return req, nil

	case "responses":
		payload := map[string]any{
			"model":             model,
			"input":             fakeFirstTokenPrompt,
			"max_output_tokens": 128,
			"stream":            true,
		}
		raw, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/responses", bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Authorization", "Bearer "+apiKey)
		return req, nil

	default:
		payload := map[string]any{
			"model":      model,
			"max_tokens": 128,
			"stream":     true,
			"messages": []map[string]any{
				{"role": "user", "content": fakeFirstTokenPrompt},
			},
		}
		raw, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/chat/completions", bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Authorization", "Bearer "+apiKey)
		return req, nil
	}
}

func parseSSEDelta(proto, eventName string, data []byte) (visible string, reasoning string, isStop bool) {
	switch proto {
	case "anthropic":
		if eventName == "message_stop" {
			return "", "", true
		}
		var doc struct {
			Type  string `json:"type"`
			Delta struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			} `json:"delta"`
		}
		if json.Unmarshal(data, &doc) != nil {
			return "", "", false
		}
		if doc.Type == "message_stop" {
			return "", "", true
		}
		if doc.Type == "content_block_delta" {
			switch doc.Delta.Type {
			case "text_delta":
				return doc.Delta.Text, "", false
			case "thinking_delta":
				return "", doc.Delta.Thinking, false
			}
		}
		return "", "", false

	case "responses":
		var doc struct {
			Type  string `json:"type"`
			Delta string `json:"delta"`
		}
		if json.Unmarshal(data, &doc) != nil {
			return "", "", false
		}
		switch doc.Type {
		case "response.output_text.delta":
			return doc.Delta, "", false
		case "response.reasoning_summary_text.delta", "response.reasoning.delta":
			return "", doc.Delta, false
		case "response.completed":
			return "", "", true
		}
		return "", "", false

	default:
		var doc struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
		}
		if json.Unmarshal(data, &doc) != nil || len(doc.Choices) == 0 {
			return "", "", false
		}
		ch := doc.Choices[0]
		r := ch.Delta.ReasoningContent
		if r == "" {
			r = ch.Delta.Reasoning
		}
		if ch.Delta.Content == "" && r == "" && ch.FinishReason != nil && *ch.FinishReason != "" {
			return "", "", true
		}
		return ch.Delta.Content, r, false
	}
}
