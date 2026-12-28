package platforms

import (
	"os"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestClientCountMatchesReadmeCopy(t *testing.T) {
	if ClientCount() != 19 {
		t.Fatalf("ClientCount() = %d, want 19 (含 DSH NEXT)", ClientCount())
	}
	if _, ok := FindPlatformMeta("dsh-next"); !ok {
		t.Fatalf("dsh-next alias must resolve to dsh platform")
	}
	for _, name := range []string{"README.md", "README.zh-CN.md"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		want := strconv.Itoa(ClientCount())
		if !strings.Contains(string(raw), want+" AI") && !strings.Contains(string(raw), want+" 款") {
			t.Fatalf("%s must state %s clients to match registry", name, want)
		}
		if strings.Contains(string(raw), "12+") {
			t.Fatalf("%s still contains stale 12+ client count", name)
		}
	}
}

func TestPatchDSHSettingsYAMLRoundTrip(t *testing.T) {
	orig := "llm-pi-ai:\n  providers:\n    bailian:\n      api: openai-completions\n      baseURL: https://example.com/v1\n      apiKeyEnv: BAILIAN_API_KEY\n      models:\n        - id: qwen3.7-plus\nagent-default-model:\n  provider: bailian\n  model: qwen3.7-plus\n"
	patched := patchDSHSettingsYAML(orig, "https://api.ohlaoai.com", "gpt-5.3-codex", []string{"gpt-5.3-codex", "claude-sonnet-4-6"}, false)
	for _, want := range []string{
		"bailian:", "BAILIAN_API_KEY", // 其他供应商保留
		"    ohlao:", "apiKeyEnv: OHLAO_API_KEY", "api: openai-completions",
		"baseURL: https://api.ohlaoai.com/v1",
		"- id: gpt-5.3-codex", "- id: claude-sonnet-4-6",
		"agent-default-model:\n  provider: ohlao\n  model: gpt-5.3-codex",
	} {
		if !strings.Contains(patched, want) {
			t.Fatalf("patched settings missing %q:\n%s", want, patched)
		}
	}
	if strings.Count(patched, "llm-pi-ai:") != 1 || strings.Count(patched, "    ohlao:") != 1 {
		t.Fatalf("duplicate sections in patched settings:\n%s", patched)
	}
	// 幂等：重复 apply 不产生重复 ohlao 子块
	again := patchDSHSettingsYAML(patched, "https://api.ohlaoai.com", "gpt-5.3-codex", []string{"gpt-5.3-codex"}, false)
	if strings.Count(again, "    ohlao:") != 1 {
		t.Fatalf("re-apply duplicated ohlao provider:\n%s", again)
	}
	// 还原：ohlao 移除、bailian 保留、默认模型段（指向 ohlao）移除
	restored := patchDSHSettingsYAML(patched, "", "", nil, true)
	if strings.Contains(restored, "ohlao") {
		t.Fatalf("restored settings still mention ohlao:\n%s", restored)
	}
	if !strings.Contains(restored, "bailian:") {
		t.Fatalf("restored settings lost bailian provider:\n%s", restored)
	}
}

func TestPatchDSHSettingsYAMLEmptyAndRemove(t *testing.T) {
	patched := patchDSHSettingsYAML("", "https://api.ohlaoai.com", "deepseek-chat", []string{"deepseek-chat"}, false)
	if !strings.Contains(patched, "llm-pi-ai:\n  providers:\n    ohlao:") {
		t.Fatalf("empty settings patch wrong:\n%s", patched)
	}
	if got := patchDSHSettingsYAML(patched, "", "", nil, true); strings.TrimSpace(got) != "" {
		t.Fatalf("remove from scratch settings should leave empty, got:\n%s", got)
	}
}

func TestPatchDSHCredentialsYAML(t *testing.T) {
	orig := "BAILIAN_API_KEY: sk-bailian\nOHLAO_API_KEY: sk-old\n"
	next := patchDSHCredentialsYAML(orig, "sk-new", false)
	if !strings.Contains(next, "BAILIAN_API_KEY: sk-bailian") || !strings.Contains(next, "OHLAO_API_KEY: sk-new") || strings.Contains(next, "sk-old") {
		t.Fatalf("credentials patch wrong:\n%s", next)
	}
	removed := patchDSHCredentialsYAML(next, "", true)
	if strings.Contains(removed, "OHLAO_API_KEY") || !strings.Contains(removed, "BAILIAN_API_KEY") {
		t.Fatalf("credentials remove wrong:\n%s", removed)
	}
}

func TestApplyDetectRestoreDSH(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DSH_HOME", dir)
	Configure(&appctx.Host{
		SettingsSnapshot: func() coresettings.Settings {
			return coresettings.Settings{Endpoint: "https://api.ohlaoai.com"}
		},
		DefaultEndpoint: func() string { return "https://api.ohlaoai.com" },
		AppName:         func() string { return "OHLAO" },
	}, Deps{})
	if err := applyDSHPlatform("https://api.ohlaoai.com", "sk-test", "gpt-5.3-codex", []string{"gpt-5.3-codex"}); err != nil {
		t.Fatal(err)
	}
	if !detectDSHInstalled() {
		t.Fatalf("dsh should be detected installed via DSH_HOME")
	}
	configured, _, detail := detectDSHConfigured()
	if !configured {
		t.Fatalf("dsh should be configured, detail=%q", detail)
	}
	credRaw, err := os.ReadFile(filepath.Join(dir, ".credentials.yaml"))
	if err != nil || !strings.Contains(string(credRaw), "OHLAO_API_KEY: sk-test") {
		t.Fatalf("credentials not written: %v %s", err, credRaw)
	}
	if st, err := os.Stat(filepath.Join(dir, ".credentials.yaml")); err == nil && st.Mode().Perm() != 0o600 {
		t.Fatalf("credentials perm = %v, want 0600", st.Mode().Perm())
	}
	if err := restoreDSHPlatform(); err != nil {
		t.Fatal(err)
	}
	if configured, _, _ := detectDSHConfigured(); configured {
		t.Fatalf("dsh should not be configured after restore")
	}
}
