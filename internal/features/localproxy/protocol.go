package localproxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func (s *Service) buildProxyHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "service": "tomodesk-local-proxy"})
	})
	mux.HandleFunc("/v1/models", s.withClientAuth(s.handleModels))
	mux.HandleFunc("/v1/messages", s.withClientAuth(s.handleAnthropicMessages))
	mux.HandleFunc("/v1/chat/completions", s.withClientAuth(s.handleOpenAIChatCompletions))
	return mux
}

func (s *Service) withClientAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.ensureConfigLocked()
		expected := s.cfg.ClientKey
		s.mu.Unlock()

		provided := strings.TrimSpace(r.Header.Get("x-api-key"))
		if provided == "" {
			auth := strings.TrimSpace(r.Header.Get("Authorization"))
			if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
				provided = strings.TrimSpace(auth[7:])
			}
		}
		if expected == "" || len(provided) != len(expected) || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			writeOpenAIError(w, http.StatusUnauthorized, "authentication_error", "invalid local proxy api key")
			return
		}
		next(w, r)
	}
}

func writeOpenAIError(w http.ResponseWriter, code int, errType, msg string) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"type":    errType,
			"message": msg,
		},
	})
}

func (s *Service) handleModels(w http.ResponseWriter, _ *http.Request) {
	type modelObj struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		OwnedBy string `json:"owned_by"`
	}
	catalog := map[string][]string{
		"claude":      {"claude-sonnet-4-6", "claude-opus-4-6", "claude-haiku-4-5"},
		"codex":       {"gpt-5.4", "gpt-5.3-codex", "o3"},
		"antigravity": {"gemini-2.5-pro", "gemini-2.5-flash"},
		"gemini":      {"gemini-2.5-pro", "gemini-2.5-flash"},
	}
	seen := map[string]bool{}
	var data []modelObj
	addModel := func(id, owner string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		data = append(data, modelObj{ID: id, Object: "model", OwnedBy: owner})
	}
	if s.host != nil && s.host.SettingsSnapshot != nil {
		snap := s.host.SettingsSnapshot()
		for plat, m := range snap.PlatformModels {
			addModel(m, "configured-"+plat)
		}
		for _, k := range snap.Keys {
			addModel(k.Model, "configured-key")
		}
	}
	for _, p := range s.poolCounts() {
		if p.Ready+p.Cooling == 0 {
			continue
		}
		for _, id := range catalog[p.Platform] {
			addModel(id, "tomodesk-"+p.Platform)
		}
	}
	w.Header().Set("content-type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
}

// executeWithFailover runs an upstream request across ordered account candidates with
// single 401/403 refresh retry and automatic 429/529 cooldown failover.
func (s *Service) executeWithFailover(
	ctx context.Context,
	platform string,
	buildReq func(cand AccountCandidate, token string) (*http.Request, error),
) (*http.Response, AccountCandidate, bool, error) {
	cands := s.selectCandidates(platform)
	if len(cands) == 0 {
		return nil, AccountCandidate{}, false, fmt.Errorf("未找到可用的 %s 官方账号，请先在「官方号池」接入账号", platform)
	}
	client := s.httpClient()
	var lastResp *http.Response
	var lastErr error
	didFailover := false

	for idx, cand := range cands {
		if idx > 0 {
			didFailover = true
		}
		tok := cand.AccessToken
		for attempt := 0; attempt < 2; attempt++ {
			req, err := buildReq(cand, tok)
			if err != nil {
				return nil, cand, didFailover, err
			}
			resp, err := client.Do(req)
			if err != nil {
				lastErr = err
				break
			}
			if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && attempt == 0 && s.deps.RefreshAccount != nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				_ = resp.Body.Close()
				if fresh, rerr := s.deps.RefreshAccount(ctx, cand.ID); rerr == nil && strings.TrimSpace(fresh) != "" {
					tok = strings.TrimSpace(fresh)
					continue
				}
				lastErr = fmt.Errorf("account %s unauthorized (HTTP %d)", cand.ID, resp.StatusCode)
				break
			}
			if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 529 {
				s.markCooldown(cand.ID, defaultCooldownDuration)
				if idx < len(cands)-1 {
					_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
					_ = resp.Body.Close()
					break
				}
				return resp, cand, didFailover, nil
			}
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				s.clearCooldown(cand.ID)
			}
			return resp, cand, didFailover, nil
		}
	}
	if lastResp != nil {
		return lastResp, AccountCandidate{}, didFailover, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("所有 %s 官方账号均不可用", platform)
	}
	return nil, AccountCandidate{}, didFailover, lastErr
}

// handleAnthropicMessages serves POST /v1/messages directly against the Claude OAuth pool.
func (s *Service) handleAnthropicMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOpenAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "method not allowed")
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxProxyRequestBodyBytes))
	if err != nil || len(rawBody) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "empty request body")
		return
	}
	start := time.Now()
	upstreamURL := s.upstreams().ClaudeMessagesURL
	anthVer := strings.TrimSpace(r.Header.Get("anthropic-version"))
	if anthVer == "" {
		anthVer = "2023-06-01"
	}

	resp, cand, didFailover, err := s.executeWithFailover(r.Context(), "claude", func(_ AccountCandidate, tok string) (*http.Request, error) {
		req, rerr := http.NewRequestWithContext(r.Context(), http.MethodPost, upstreamURL, bytes.NewReader(rawBody))
		if rerr != nil {
			return nil, rerr
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("anthropic-version", anthVer)
		req.Header.Set("anthropic-beta", "oauth-2025-04-20")
		req.Header.Set("User-Agent", "claude-code/2.1.0")
		return req, nil
	})
	if err != nil {
		s.recordStats("", false, didFailover, 0, 0, 0)
		writeOpenAIError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	defer resp.Body.Close()

	ct := resp.Header.Get("Content-Type")
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("X-TomoDesk-Account", cand.ID)

	if strings.Contains(strings.ToLower(ct), "text/event-stream") {
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(resp.StatusCode)
		flusher, _ := w.(http.Flusher)
		var ttftMs, promptTok, cachedTok int64
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 2<<20)
		for sc.Scan() {
			line := sc.Text()
			if ttftMs == 0 && strings.HasPrefix(line, "data:") {
				ttftMs = time.Since(start).Milliseconds()
			}
			if strings.HasPrefix(line, "data:") {
				p, c := extractAnthropicUsage(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
				if p > promptTok {
					promptTok = p
				}
				if c > cachedTok {
					cachedTok = c
				}
			}
			_, _ = io.WriteString(w, line+"\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
		s.recordStats(cand.ID, resp.StatusCode >= 200 && resp.StatusCode < 300, didFailover, ttftMs, promptTok, cachedTok)
		return
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxProxyRequestBodyBytes))
	ttftMs := time.Since(start).Milliseconds()
	promptTok, cachedTok := extractAnthropicUsage(string(body))
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
	s.recordStats(cand.ID, resp.StatusCode >= 200 && resp.StatusCode < 300, didFailover, ttftMs, promptTok, cachedTok)
}

// handleOpenAIChatCompletions serves POST /v1/chat/completions across Codex, Claude (auto-translated), and Gemini/AG.
func (s *Service) handleOpenAIChatCompletions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOpenAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "method not allowed")
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxProxyRequestBodyBytes))
	if err != nil || len(rawBody) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "empty request body")
		return
	}
	var reqMeta struct {
		Model     string           `json:"model"`
		Stream    bool             `json:"stream"`
		MaxTokens int              `json:"max_tokens"`
		Messages  []map[string]any `json:"messages"`
	}
	if json.Unmarshal(rawBody, &reqMeta) != nil || strings.TrimSpace(reqMeta.Model) == "" {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "missing or invalid model")
		return
	}
	platform, upstreamModel := resolveModelPlatform(reqMeta.Model)
	if platform == "claude" {
		s.handleOpenAIToClaude(w, r, upstreamModel, reqMeta.Stream, reqMeta.MaxTokens, reqMeta.Messages)
		return
	}

	start := time.Now()
	upstreamURL := s.upstreams().CodexChatURL
	if platform == "gemini" || platform == "antigravity" {
		upstreamURL = s.upstreams().GoogleChatURL
	}
	forwardBody := rawBody
	if upstreamModel != reqMeta.Model {
		var m map[string]any
		if json.Unmarshal(rawBody, &m) == nil && m != nil {
			m["model"] = upstreamModel
			if b, merr := json.Marshal(m); merr == nil {
				forwardBody = b
			}
		}
	}

	resp, cand, didFailover, err := s.executeWithFailover(r.Context(), platform, func(c AccountCandidate, tok string) (*http.Request, error) {
		req, rerr := http.NewRequestWithContext(r.Context(), http.MethodPost, upstreamURL, bytes.NewReader(forwardBody))
		if rerr != nil {
			return nil, rerr
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		if c.Platform == "codex" && c.AccountID != "" {
			req.Header.Set("ChatGPT-Account-Id", c.AccountID)
		}
		return req, nil
	})
	if err != nil {
		s.recordStats("", false, didFailover, 0, 0, 0)
		writeOpenAIError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	defer resp.Body.Close()

	ct := resp.Header.Get("Content-Type")
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("X-TomoDesk-Account", cand.ID)

	if strings.Contains(strings.ToLower(ct), "text/event-stream") {
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(resp.StatusCode)
		flusher, _ := w.(http.Flusher)
		var ttftMs, promptTok, cachedTok int64
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 2<<20)
		for sc.Scan() {
			line := sc.Text()
			if ttftMs == 0 && strings.HasPrefix(line, "data:") {
				ttftMs = time.Since(start).Milliseconds()
			}
			if strings.HasPrefix(line, "data:") {
				p, c := extractOpenAIUsage(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
				if p > promptTok {
					promptTok = p
				}
				if c > cachedTok {
					cachedTok = c
				}
			}
			_, _ = io.WriteString(w, line+"\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
		s.recordStats(cand.ID, resp.StatusCode >= 200 && resp.StatusCode < 300, didFailover, ttftMs, promptTok, cachedTok)
		return
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxProxyRequestBodyBytes))
	ttftMs := time.Since(start).Milliseconds()
	promptTok, cachedTok := extractOpenAIUsage(string(body))
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
	s.recordStats(cand.ID, resp.StatusCode >= 200 && resp.StatusCode < 300, didFailover, ttftMs, promptTok, cachedTok)
}

func (s *Service) handleOpenAIToClaude(w http.ResponseWriter, r *http.Request, model string, stream bool, maxTokens int, messages []map[string]any) {
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	var sysParts []string
	var anthMsgs []map[string]any
	for _, msg := range messages {
		role, _ := msg["role"].(string)
		txt := extractMessageText(msg["content"])
		if strings.EqualFold(role, "system") {
			if txt != "" {
				sysParts = append(sysParts, txt)
			}
			continue
		}
		if role != "assistant" {
			role = "user"
		}
		anthMsgs = append(anthMsgs, map[string]any{"role": role, "content": txt})
	}
	payload := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"stream":     stream,
		"messages":   anthMsgs,
	}
	if len(sysParts) > 0 {
		payload["system"] = strings.Join(sysParts, "\n\n")
	}
	anthRaw, _ := json.Marshal(payload)

	start := time.Now()
	upstreamURL := s.upstreams().ClaudeMessagesURL
	resp, cand, didFailover, err := s.executeWithFailover(r.Context(), "claude", func(_ AccountCandidate, tok string) (*http.Request, error) {
		req, rerr := http.NewRequestWithContext(r.Context(), http.MethodPost, upstreamURL, bytes.NewReader(anthRaw))
		if rerr != nil {
			return nil, rerr
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("anthropic-beta", "oauth-2025-04-20")
		req.Header.Set("User-Agent", "claude-code/2.1.0")
		return req, nil
	})
	if err != nil {
		s.recordStats("", false, didFailover, 0, 0, 0)
		writeOpenAIError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	defer resp.Body.Close()

	w.Header().Set("X-TomoDesk-Account", cand.ID)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		s.recordStats(cand.ID, false, didFailover, time.Since(start).Milliseconds(), 0, 0)
		writeOpenAIError(w, resp.StatusCode, "upstream_error", string(errBody))
		return
	}

	if stream && strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		var ttftMs, promptTok, cachedTok int64
		chunkID := fmt.Sprintf("chatcmpl-tomo-%d", time.Now().UnixNano())
		created := time.Now().Unix()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 2<<20)
		for sc.Scan() {
			line := sc.Text()
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "" || data == "[DONE]" {
				continue
			}
			p, c := extractAnthropicUsage(data)
			if p > promptTok {
				promptTok = p
			}
			if c > cachedTok {
				cachedTok = c
			}
			var ev struct {
				Type  string `json:"type"`
				Delta *struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"delta"`
			}
			if json.Unmarshal([]byte(data), &ev) == nil && ev.Type == "content_block_delta" && ev.Delta != nil && ev.Delta.Text != "" {
				if ttftMs == 0 {
					ttftMs = time.Since(start).Milliseconds()
				}
				chunk, _ := json.Marshal(map[string]any{
					"id":      chunkID,
					"object":  "chat.completion.chunk",
					"created": created,
					"model":   model,
					"choices": []map[string]any{{
						"index": 0,
						"delta": map[string]any{"content": ev.Delta.Text},
					}},
				})
				_, _ = io.WriteString(w, "data: "+string(chunk)+"\n\n")
				if flusher != nil {
					flusher.Flush()
				}
			}
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		s.recordStats(cand.ID, true, didFailover, ttftMs, promptTok, cachedTok)
		return
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxProxyRequestBodyBytes))
	ttftMs := time.Since(start).Milliseconds()
	promptTok, cachedTok := extractAnthropicUsage(string(body))
	var parsed struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens          int64 `json:"input_tokens"`
			OutputTokens         int64 `json:"output_tokens"`
			CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	_ = json.Unmarshal(body, &parsed)
	var textParts []string
	for _, c := range parsed.Content {
		if c.Type == "text" && c.Text != "" {
			textParts = append(textParts, c.Text)
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":      parsed.ID,
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   model,
		"choices": []map[string]any{{
			"index":         0,
			"message":       map[string]any{"role": "assistant", "content": strings.Join(textParts, "")},
			"finish_reason": "stop",
		}},
		"usage": map[string]any{
			"prompt_tokens":     parsed.Usage.InputTokens,
			"completion_tokens": parsed.Usage.OutputTokens,
			"total_tokens":      parsed.Usage.InputTokens + parsed.Usage.OutputTokens,
			"prompt_tokens_details": map[string]any{
				"cached_tokens": parsed.Usage.CacheReadInputTokens,
			},
		},
	})
	s.recordStats(cand.ID, true, didFailover, ttftMs, promptTok, cachedTok)
}

func extractMessageText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				if txt, _ := m["text"].(string); txt != "" {
					parts = append(parts, txt)
				}
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

func extractAnthropicUsage(raw string) (promptTok, cachedTok int64) {
	if !strings.Contains(raw, "input_tokens") && !strings.Contains(raw, "cache_read_input_tokens") {
		return 0, 0
	}
	var doc struct {
		Usage *struct {
			InputTokens          int64 `json:"input_tokens"`
			CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
		Message *struct {
			Usage *struct {
				InputTokens          int64 `json:"input_tokens"`
				CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return 0, 0
	}
	if doc.Usage != nil {
		return doc.Usage.InputTokens + doc.Usage.CacheReadInputTokens, doc.Usage.CacheReadInputTokens
	}
	if doc.Message != nil && doc.Message.Usage != nil {
		return doc.Message.Usage.InputTokens + doc.Message.Usage.CacheReadInputTokens, doc.Message.Usage.CacheReadInputTokens
	}
	return 0, 0
}

func extractOpenAIUsage(raw string) (promptTok, cachedTok int64) {
	if !strings.Contains(raw, "prompt_tokens") {
		return 0, 0
	}
	var doc struct {
		Usage *struct {
			PromptTokens        int64 `json:"prompt_tokens"`
			PromptTokensDetails *struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if json.Unmarshal([]byte(raw), &doc) != nil || doc.Usage == nil {
		return 0, 0
	}
	var cached int64
	if doc.Usage.PromptTokensDetails != nil {
		cached = doc.Usage.PromptTokensDetails.CachedTokens
	}
	return doc.Usage.PromptTokens, cached
}
