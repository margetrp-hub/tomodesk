package platforms

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/ohlao/tomodesk/internal/core/appctx"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
)

func TestClientCountMatchesReadmeCopy(t *testing.T) {
	if ClientCount() != 20 {
		t.Fatalf("ClientCount() = %d, want 20 (含 DSH NEXT + Grok Build)", ClientCount())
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

func TestPatchDSHPatchYAMLRoundTrip(t *testing.T) {
	// 用户已有条目：其他供应商 insert + 自己的 agent-default-model。
	orig := "- insert:\n    - id: llm-pi-ai-bailian\n      name: '@deepseek-ai/dsh-llm-pi-ai/provider'\n      config:\n        provider: bailian\n        apiKeyEnv: BAILIAN_API_KEY\n        api: openai-completions\n        baseURL: https://example.com/v1\n- id: agent-default-model\n  config:\n    provider: bailian\n    model: qwen3.7-plus\n"
	patched := patchDSHPatchYAML(orig, "https://api.ohlaoai.com", "gpt-5.3-codex", []string{"gpt-5.3-codex", "claude-sonnet-4-6"}, false)
	for _, want := range []string{
		"llm-pi-ai-bailian", "BAILIAN_API_KEY", // 其他供应商保留
		"- insert:", "- id: llm-pi-ai-ohlao",
		"name: '@deepseek-ai/dsh-llm-pi-ai/provider'",
		"provider: ohlao", "displayName: OHLAO", "apiKeyEnv: OHLAO_API_KEY",
		"api: openai-completions", "baseURL: https://api.ohlaoai.com/v1",
		"- id: gpt-5.3-codex", "- id: claude-sonnet-4-6",
		"- id: agent-default-model\n  config:\n    provider: ohlao\n    model: gpt-5.3-codex",
	} {
		if !strings.Contains(patched, want) {
			t.Fatalf("patched cordis.patch.yml missing %q:\n%s", want, patched)
		}
	}
	if strings.Count(patched, "llm-pi-ai-ohlao") != 1 {
		t.Fatalf("duplicate ohlao insert entries:\n%s", patched)
	}
	// OHLAO 条目在用户条目之后，默认模型覆盖才生效。
	if strings.Index(patched, "provider: bailian\n    model:") > strings.Index(patched, "provider: ohlao\n    model:") {
		t.Fatalf("ohlao default-model entry must come after user's:\n%s", patched)
	}
	// 幂等：重复 apply 不产生重复条目，结果稳定。
	again := patchDSHPatchYAML(patched, "https://api.ohlaoai.com", "gpt-5.3-codex", []string{"gpt-5.3-codex", "claude-sonnet-4-6"}, false)
	if again != patched {
		t.Fatalf("re-apply not idempotent:\nfirst:\n%s\nsecond:\n%s", patched, again)
	}
	// 还原：OHLAO 两条移除，用户条目（含其默认模型）无损保留。
	restored := patchDSHPatchYAML(patched, "", "", nil, true)
	if restored != orig {
		t.Fatalf("restore not lossless:\nwant:\n%s\ngot:\n%s", orig, restored)
	}
}

func TestPatchDSHPatchYAMLEmptyAndRemove(t *testing.T) {
	for _, empty := range []string{"", "[]\n"} {
		patched := patchDSHPatchYAML(empty, "https://api.ohlaoai.com", "deepseek-chat", []string{"deepseek-chat"}, false)
		if !strings.Contains(patched, "- id: llm-pi-ai-ohlao") || strings.Contains(patched, "[]") {
			t.Fatalf("empty patch %q wrong:\n%s", empty, patched)
		}
		if got := patchDSHPatchYAML(patched, "", "", nil, true); strings.TrimSpace(got) != "" {
			t.Fatalf("remove from scratch patch should leave empty, got:\n%s", got)
		}
	}
}

func TestPatchDSHCredentialsYAMLNewFormat(t *testing.T) {
	// 旧扁平格式：写入时迁移为 version:1 + refs:，其他密钥保留。
	orig := "BAILIAN_API_KEY: sk-bailian\nOHLAO_API_KEY: sk-old\n"
	next := patchDSHCredentialsYAML(orig, "sk-new", false)
	for _, want := range []string{"version: 1", "refs:", "  BAILIAN_API_KEY: sk-bailian", "  OHLAO_API_KEY: sk-new"} {
		if !strings.Contains(next, want) {
			t.Fatalf("credentials patch missing %q:\n%s", want, next)
		}
	}
	if strings.Contains(next, "sk-old") || strings.Contains(next, "\nOHLAO_API_KEY:") {
		t.Fatalf("credentials patch kept flat/old entry:\n%s", next)
	}
	// 新格式幂等。
	if again := patchDSHCredentialsYAML(next, "sk-new", false); again != next {
		t.Fatalf("credentials re-apply not idempotent:\n%s\n---\n%s", next, again)
	}
	removed := patchDSHCredentialsYAML(next, "", true)
	if strings.Contains(removed, "OHLAO_API_KEY") || !strings.Contains(removed, "  BAILIAN_API_KEY: sk-bailian") {
		t.Fatalf("credentials remove wrong:\n%s", removed)
	}
	// 客户端已迁移的新格式文件也能正确还原（联调发现的失配场景）。
	migrated := "version: 1\nrefs:\n  OHLAO_API_KEY: sk-x\n"
	if got := patchDSHCredentialsYAML(migrated, "", true); strings.TrimSpace(got) != "" {
		t.Fatalf("remove sole migrated credential should leave empty, got:\n%s", got)
	}
	if !dshCredentialsHasKey(migrated) || !dshCredentialsHasKey("OHLAO_API_KEY: sk-x\n") {
		t.Fatalf("hasKey must accept both credential formats")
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
	// 旧版残留：settings.yaml 里有 OHLAO 段 + 用户其他内容。
	legacy := "llm-pi-ai:\n  providers:\n    ohlao:\n      api: openai-completions\n      baseURL: https://api.ohlaoai.com/v1\n      apiKeyEnv: OHLAO_API_KEY\nagent-default-model:\n  provider: ohlao\n  model: gpt-5.3-codex\nui:\n  theme: dark\n"
	if err := os.WriteFile(filepath.Join(dir, "settings.yaml"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	if configured, _, detail := detectDSHConfigured(); configured || !strings.Contains(detail, "待迁移") {
		t.Fatalf("legacy-only config must report migration needed, configured=%v detail=%q", configured, detail)
	}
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
	patchRaw, err := os.ReadFile(filepath.Join(dir, "cordis.patch.yml"))
	if err != nil || !strings.Contains(string(patchRaw), "- id: llm-pi-ai-ohlao") {
		t.Fatalf("cordis.patch.yml not written: %v %s", err, patchRaw)
	}
	credRaw, err := os.ReadFile(filepath.Join(dir, ".credentials.yaml"))
	if err != nil || !strings.Contains(string(credRaw), "version: 1\nrefs:\n  OHLAO_API_KEY: sk-test") {
		t.Fatalf("credentials not written in new format: %v %s", err, credRaw)
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(filepath.Join(dir, ".credentials.yaml")); err == nil && st.Mode().Perm() != 0o600 {
			t.Fatalf("credentials perm = %v, want 0600", st.Mode().Perm())
		}
	}
	// 旧 settings.yaml 的 OHLAO 段已清理，用户其他内容保留。
	legacyAfter, err := os.ReadFile(filepath.Join(dir, "settings.yaml"))
	if err != nil || strings.Contains(string(legacyAfter), "ohlao") || !strings.Contains(string(legacyAfter), "theme: dark") {
		t.Fatalf("legacy settings not cleaned losslessly: %v %s", err, legacyAfter)
	}
	// 重复 apply 幂等。
	if err := applyDSHPlatform("https://api.ohlaoai.com", "sk-test", "gpt-5.3-codex", []string{"gpt-5.3-codex"}); err != nil {
		t.Fatal(err)
	}
	patchRaw2, _ := os.ReadFile(filepath.Join(dir, "cordis.patch.yml"))
	if string(patchRaw2) != string(patchRaw) {
		t.Fatalf("second apply changed patch file:\n%s\n---\n%s", patchRaw, patchRaw2)
	}
	if err := restoreDSHPlatform(); err != nil {
		t.Fatal(err)
	}
	if configured, _, _ := detectDSHConfigured(); configured {
		t.Fatalf("dsh should not be configured after restore")
	}
	if _, err := os.Stat(filepath.Join(dir, "cordis.patch.yml")); !os.IsNotExist(err) {
		t.Fatalf("cordis.patch.yml should be removed after restore from scratch, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".credentials.yaml")); !os.IsNotExist(err) {
		t.Fatalf(".credentials.yaml should be removed after restore from scratch, err=%v", err)
	}
}

func TestDetectDSHExecutablePrefersDesktopOverWrapper(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("AG_DSH_BIN", "")
	t.Setenv("LOCALAPPDATA", tmp)

	// 1. Both dsh.cmd wrapper in PATH and DSH NEXT.exe in LOCALAPPDATA exist -> must prefer DSH NEXT.exe
	binDir := filepath.Join(tmp, "bin")
	desktopDir := filepath.Join(tmp, "Programs", "DSH NEXT")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	desktopExe := filepath.Join(desktopDir, "DSH NEXT.exe")
	if err := os.WriteFile(desktopExe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	wrapperPath := filepath.Join(binDir, "dsh.cmd")
	wrapperBody := "@echo off\r\nset \"DSH_EXE=%LOCALAPPDATA%\\Programs\\DSH NEXT\\DSH NEXT.exe\"\r\n"
	if err := os.WriteFile(wrapperPath, []byte(wrapperBody), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)

	if got := detectDSHExecutable(); !strings.EqualFold(filepath.Clean(got), filepath.Clean(desktopExe)) {
		t.Fatalf("detectDSHExecutable() = %q, want desktop exe %q", got, desktopExe)
	}

	// 2. Wrapper pointing to a custom desktop directory resolves to desktop exe
	customExe := filepath.Join(tmp, "CustomDSH", "DSH NEXT.exe")
	if err := os.MkdirAll(filepath.Dir(customExe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(customExe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	customWrapper := filepath.Join(binDir, "dsh-custom.cmd")
	if err := os.WriteFile(customWrapper, []byte("@echo off\r\nset \"DSH_EXE="+customExe+"\"\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveDSHWrapperDesktopExe(customWrapper); !strings.EqualFold(filepath.Clean(got), filepath.Clean(customExe)) {
		t.Fatalf("resolveDSHWrapperDesktopExe() = %q, want %q", got, customExe)
	}
}
