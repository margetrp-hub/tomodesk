package insights

import (
	"strings"
	"testing"
)

func TestMarkdownExportRedactsSecretsAndSanitizesSlug(t *testing.T) {
	slug := SanitizeMarkdownSlug("Fix Auth / Bug #123!")
	if slug != "fix-auth-bug-123" {
		t.Fatalf("unexpected slug: %q", slug)
	}
	fname, md := FormatSessionDetailAsMarkdown(map[string]any{
		"title":  "Inspect sk-1234567890abcdef token",
		"source": "claude",
		"turns": []any{
			map[string]any{
				"userPrompt": "Bearer secret_token_999999",
				"assistant":  "Cleaned",
			},
		},
	}, "claude", "s1")
	if !strings.HasSuffix(fname, ".md") || strings.Contains(md, "sk-1234567890abcdef") || strings.Contains(md, "secret_token_999999") {
		t.Fatalf("secret leaked in markdown export: %s", md)
	}
}
