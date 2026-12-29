package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	translateTitleMarker = "<<<OHLAO_TITLE>>>"
	translateBodyMarker  = "<<<OHLAO_BODY>>>"
	translateMaxRunes    = 28000
	translateTimeout     = 45 * time.Second
)

// TranslateVaultResult holds the translated note output and metadata.
type TranslateVaultResult struct {
	Title      string `json:"title"`
	Content    string `json:"content"`
	TargetLang string `json:"targetLang"`
	Model      string `json:"model"`
}

// translateHTTPClient can be overridden in unit tests.
var translateHTTPClient *http.Client

func effectiveTranslateClient() *http.Client {
	if translateHTTPClient != nil {
		return translateHTTPClient
	}
	return &http.Client{Timeout: translateTimeout}
}

func HandleMemoryVaultTranslate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Title      string `json:"title"`
		Content    string `json:"content"`
		TargetLang string `json:"targetLang"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 128*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	title := strings.TrimSpace(req.Title)
	content := req.Content
	if title == "" && strings.TrimSpace(content) == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "标题与正文均为空，无需翻译"})
		return
	}
	if len([]rune(title))+len([]rune(content)) > translateMaxRunes {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "记忆内容过长（超过 28,000 字），请分段翻译"})
		return
	}

	targetLang := normalizeTranslateTargetLang(req.TargetLang)
	ctx, cancel := context.WithTimeout(r.Context(), translateTimeout)
	defer cancel()

	res, err := TranslateVaultNote(ctx, title, content, targetLang)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errNoTranslateCredential) {
			status = http.StatusPreconditionRequired
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"title":      res.Title,
		"content":    res.Content,
		"targetLang": res.TargetLang,
		"model":      res.Model,
	})
}

var errNoTranslateCredential = errors.New("未检测到可用 API KEY，请先在「我的工具」添加任意 API KEY 后使用一键翻译")

func normalizeTranslateTargetLang(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "en", "en-us", "english":
		return "en"
	default:
		return "zh-CN"
	}
}

// TranslateVaultNote translates a memory title and Markdown content using the user's configured API key.
func TranslateVaultNote(ctx context.Context, title, content, targetLang string) (TranslateVaultResult, error) {
	if deps.ResolveTranslateCredentials == nil {
		return TranslateVaultResult{}, errNoTranslateCredential
	}
	creds := deps.ResolveTranslateCredentials()
	if len(creds) == 0 {
		return TranslateVaultResult{}, errNoTranslateCredential
	}

	prompt := buildTranslatePrompt(title, content, targetLang)
	client := effectiveTranslateClient()
	var lastErr error
	for _, cred := range creds {
		ep := strings.TrimRight(strings.TrimSpace(cred.BaseURL), "/")
		apiKey := strings.TrimSpace(cred.APIKey)
		if ep == "" || apiKey == "" {
			continue
		}
		proto := normalizeTranslateProto(cred.Protocol, cred.Model)
		model := strings.TrimSpace(cred.Model)
		if model == "" {
			model = discoverFastTranslateModel(ctx, client, ep, apiKey, proto)
		}
		if model == "" {
			if proto == "anthropic" {
				model = "claude-haiku-4-5"
			} else {
				model = "gpt-4o-mini"
			}
		}

		rawOut, retModel, err := callTranslateWithFallback(ctx, client, ep, apiKey, proto, model, prompt)
		if err != nil {
			lastErr = err
			continue
		}
		parsedTitle, parsedBody := parseTranslateResponse(rawOut, title)
		usedModel := strings.TrimSpace(retModel)
		if usedModel == "" {
			usedModel = model
		}
		return TranslateVaultResult{
			Title:      parsedTitle,
			Content:    parsedBody,
			TargetLang: targetLang,
			Model:      usedModel,
		}, nil
	}
	if lastErr != nil {
		return TranslateVaultResult{}, fmt.Errorf("翻译请求失败：%v", lastErr)
	}
	return TranslateVaultResult{}, errNoTranslateCredential
}

func normalizeTranslateProto(rawProto, model string) string {
	p := strings.ToLower(strings.TrimSpace(rawProto))
	switch p {
	case "anthropic", "claude":
		return "anthropic"
	case "responses", "openai-responses":
		return "responses"
	case "openai", "chat", "chat/completions":
		return "openai"
	}
	ml := strings.ToLower(strings.TrimSpace(model))
	if strings.HasPrefix(ml, "claude") {
		return "anthropic"
	}
	if strings.Contains(ml, "codex") {
		return "responses"
	}
	return "openai"
}

func buildTranslatePrompt(title, content, targetLang string) string {
	var header string
	if targetLang == "en" {
		header = "Translate the following technical memory note into clear, natural English.\n" +
			"Strict rules:\n" +
			"1. Preserve all Markdown structure (headings, lists, tables, bold, blockquotes), fenced code blocks, inline code, CLI commands, file paths, URLs, [[wikilinks]], and #tags accurately.\n" +
			"2. Output ONLY the translation with no preamble or commentary.\n" +
			"3. Follow these exact delimiter tags verbatim:\n" +
			translateTitleMarker + "\n<translated title>\n" +
			translateBodyMarker + "\n<translated markdown body>\n\n"
	} else {
		header = "请将以下技术记忆笔记准确翻译为自然流畅的简体中文。\n" +
			"严格要求：\n" +
			"1. 完整保留所有 Markdown 语法结构（标题、列表、表格、加粗、引用）、代码块、行内代码、命令、文件路径、URL、[[双向链接]] 与 #标签。\n" +
			"2. 仅输出译文，不要附加任何前言、说明或总结。\n" +
			"3. 严格按以下分隔标记输出（不要修改或省略标记）：\n" +
			translateTitleMarker + "\n<翻译后的标题>\n" +
			translateBodyMarker + "\n<翻译后的 Markdown 正文>\n\n"
	}
	return header + translateTitleMarker + "\n" + title + "\n" + translateBodyMarker + "\n" + content
}

func parseTranslateResponse(raw, origTitle string) (string, string) {
	cleaned := strings.TrimSpace(raw)
	if strings.HasPrefix(cleaned, "```") {
		if nl := strings.IndexByte(cleaned, '\n'); nl > 0 {
			rest := cleaned[nl+1:]
			if strings.HasSuffix(strings.TrimSpace(rest), "```") {
				trimmed := strings.TrimSpace(rest)
				cleaned = strings.TrimSpace(strings.TrimSuffix(trimmed, "```"))
			}
		}
	}

	idxTitle := strings.Index(cleaned, translateTitleMarker)
	idxBody := strings.Index(cleaned, translateBodyMarker)
	if idxTitle >= 0 && idxBody > idxTitle {
		tPart := strings.TrimSpace(cleaned[idxTitle+len(translateTitleMarker) : idxBody])
		bPart := strings.TrimSpace(cleaned[idxBody+len(translateBodyMarker):])
		if tPart == "" {
			tPart = origTitle
		}
		return tPart, bPart
	}
	if idxBody >= 0 {
		bPart := strings.TrimSpace(cleaned[idxBody+len(translateBodyMarker):])
		return origTitle, bPart
	}
	return origTitle, cleaned
}

func discoverFastTranslateModel(ctx context.Context, client *http.Client, ep, apiKey, proto string) string {
	subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(subCtx, http.MethodGet, ep+"/v1/models", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	if proto == "anthropic" {
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	var doc struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&doc) != nil || len(doc.Data) == 0 {
		return ""
	}
	var candidates []string
	for _, item := range doc.Data {
		id := strings.TrimSpace(item.ID)
		low := strings.ToLower(id)
		if id == "" || strings.Contains(low, "embed") || strings.Contains(low, "whisper") || strings.Contains(low, "tts") || strings.Contains(low, "dall-e") || strings.Contains(low, "image") || strings.Contains(low, "moderation") {
			continue
		}
		candidates = append(candidates, id)
	}
	if len(candidates) == 0 {
		return ""
	}
	preferred := []string{"haiku", "mini", "flash", "sonnet", "gpt-4o", "gpt-5", "claude"}
	if proto == "anthropic" {
		preferred = []string{"claude-haiku", "claude-3-5-haiku", "claude-sonnet", "claude"}
	}
	for _, kw := range preferred {
		for _, id := range candidates {
			if strings.Contains(strings.ToLower(id), kw) {
				return id
			}
		}
	}
	return candidates[0]
}

func callTranslateWithFallback(ctx context.Context, client *http.Client, ep, apiKey, proto, model, prompt string) (string, string, error) {
	var order []string
	switch proto {
	case "anthropic":
		order = []string{"anthropic", "openai"}
	case "responses":
		order = []string{"responses", "openai"}
	default:
		order = []string{"openai", "responses", "anthropic"}
	}
	var lastErr error
	for _, p := range order {
		var txt, retModel string
		var err error
		switch p {
		case "anthropic":
			txt, retModel, err = callAnthropicTranslate(ctx, client, ep, apiKey, model, prompt)
		case "responses":
			txt, retModel, err = callResponsesTranslate(ctx, client, ep, apiKey, model, prompt)
		default:
			txt, retModel, err = callOpenAITranslate(ctx, client, ep, apiKey, model, prompt)
		}
		if err == nil && strings.TrimSpace(txt) != "" {
			return txt, retModel, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("上游返回空内容")
	}
	return "", "", lastErr
}

func callAnthropicTranslate(ctx context.Context, client *http.Client, ep, apiKey, model, prompt string) (string, string, error) {
	payload := map[string]any{
		"model":      model,
		"max_tokens": 4096,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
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
		return "", "", fmt.Errorf("网络请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, compactTranslateErr(body))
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
	for _, b := range doc.Content {
		if b.Type == "text" || b.Type == "" {
			sb.WriteString(b.Text)
		}
	}
	return sb.String(), doc.Model, nil
}

func callOpenAITranslate(ctx context.Context, client *http.Client, ep, apiKey, model, prompt string) (string, string, error) {
	payload := map[string]any{
		"model":       model,
		"temperature": 0.1,
		"max_tokens":  4096,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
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
		return "", "", fmt.Errorf("网络请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, compactTranslateErr(body))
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
	return extractTranslateContent(doc.Choices[0].Message.Content), doc.Model, nil
}

func callResponsesTranslate(ctx context.Context, client *http.Client, ep, apiKey, model, prompt string) (string, string, error) {
	payload := map[string]any{
		"model":             model,
		"input":             prompt,
		"max_output_tokens": 4096,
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
		return "", "", fmt.Errorf("网络请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, compactTranslateErr(body))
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

func extractTranslateContent(v any) string {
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

func compactTranslateErr(body []byte) string {
	s := strings.TrimSpace(string(body))
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	r := []rune(s)
	if len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return s
}
