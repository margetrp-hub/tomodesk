package insights

import (
	"fmt"
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
)

// SanitizeMarkdownSlug normalizes a session title or ID into a filesystem-safe markdown filename stem.
func SanitizeMarkdownSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var sb strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else if r >= 0x4E00 && r <= 0x9FFF {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('-')
		}
	}
	cleaned := strings.Trim(sb.String(), "-_")
	for strings.Contains(cleaned, "--") {
		cleaned = strings.ReplaceAll(cleaned, "--", "-")
	}
	runes := []rune(cleaned)
	if len(runes) > 48 {
		cleaned = string(runes[:48])
	}
	if cleaned == "" {
		return "session-export"
	}
	return cleaned
}

// FormatSessionDetailAsMarkdown converts a session detail payload into a redacted clean Markdown document.
func FormatSessionDetailAsMarkdown(detail map[string]any, fallbackSource, fallbackID string) (filename, markdown string) {
	strVal := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	numStr := func(m map[string]any, k string) string {
		switch v := m[k].(type) {
		case float64:
			if v == float64(int64(v)) {
				return fmt.Sprintf("%d", int64(v))
			}
			return fmt.Sprintf("%.2f", v)
		case int:
			return fmt.Sprintf("%d", v)
		case int64:
			return fmt.Sprintf("%d", v)
		}
		return ""
	}

	title := textutil.RedactSecrets(textutil.FirstNonEmpty(strVal(detail, "title", "name"), "会话记录 "+fallbackID))
	source := textutil.FirstNonEmpty(strVal(detail, "source", "client"), fallbackSource)
	model := strVal(detail, "model", "primaryModel")
	cwd := textutil.RedactSecrets(strVal(detail, "cwd", "projectPath", "project"))
	sumMap, _ := detail["summary"].(map[string]any)
	turns, _ := detail["turns"].([]any)

	var sb strings.Builder
	sb.WriteString("# " + title + "\n\n")
	sb.WriteString("| 字段 | 值 |\n| --- | --- |\n")
	sb.WriteString("| 客户端 | " + textutil.FirstNonEmpty(source, "-") + " |\n")
	sb.WriteString("| 会话 ID | `" + fallbackID + "` |\n")
	if model != "" {
		sb.WriteString("| 模型 | `" + model + "` |\n")
	}
	if cwd != "" {
		sb.WriteString("| 工作目录 | `" + cwd + "` |\n")
	}
	sb.WriteString(fmt.Sprintf("| 对话轮次 | %d |\n", len(turns)))
	if sumMap != nil {
		if tok := textutil.FirstNonEmpty(numStr(sumMap, "totalTokens"), numStr(detail, "totalTokens")); tok != "" {
			sb.WriteString("| 总 Token | " + tok + " |\n")
		}
		if hr := numStr(sumMap, "cacheHitRate"); hr != "" {
			sb.WriteString("| 缓存命中率 | " + hr + "% |\n")
		}
	}
	sb.WriteString("\n---\n\n## 对话与工具摘要\n\n")
	if len(turns) == 0 {
		sb.WriteString("_（该会话暂无可导出的逐轮记录）_\n")
	} else {
		for idx, rawTurn := range turns {
			tm, ok := rawTurn.(map[string]any)
			if !ok {
				continue
			}
			sb.WriteString(fmt.Sprintf("### 第 %d 轮", idx+1))
			if m := strVal(tm, "model"); m != "" {
				sb.WriteString(" · `" + m + "`")
			}
			if hr := numStr(tm, "cacheHitRate"); hr != "" {
				sb.WriteString(" · 缓存 " + hr + "%")
			}
			sb.WriteString("\n\n")
			if prompt := strVal(tm, "userPrompt", "prompt", "user", "summary"); prompt != "" {
				sb.WriteString("**用户**：" + textutil.RedactSecrets(prompt) + "\n\n")
			}
			if resp := strVal(tm, "assistantSummary", "assistant", "reply"); resp != "" {
				sb.WriteString("**助手**：" + textutil.RedactSecrets(resp) + "\n\n")
			}
			if tools, ok := tm["tools"].([]any); ok && len(tools) > 0 {
				tNames := make([]string, 0, len(tools))
				for _, t := range tools {
					switch tv := t.(type) {
					case string:
						tNames = append(tNames, tv)
					case map[string]any:
						if tn := strVal(tv, "name", "tool"); tn != "" {
							tNames = append(tNames, tn)
						}
					}
				}
				if len(tNames) > 0 {
					sb.WriteString("**工具调用**：`" + strings.Join(tNames, "`, `") + "`\n\n")
				}
			}
		}
	}
	md := textutil.RedactAllSecrets(sb.String())
	slug := SanitizeMarkdownSlug(textutil.FirstNonEmpty(strVal(detail, "title"), fallbackID))
	return slug + ".md", md
}
