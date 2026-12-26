package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAGSupportsNativeChineseBoundaries(t *testing.T) {
	cases := []struct {
		ver  string
		want bool
	}{
		{"", false},
		{"   ", false},
		{"invalid", false},
		{"v", false},
		{"2", false},
		{"2.42.9", false},
		{"2.42", false},
		{"1.99.9", false},
		{"0.43.0", false},
		{"2.43.0", true},
		{"2.43", true},
		{"v2.43.0", true},
		{"v2.43.0-rc1", true},
		{"2.43.0-beta.1", true},
		{"2.43.0+build.42", true},
		{"2.43.0.0", true},
		{"2.44.1", true},
		{"2.100.0", true},
		{"3.0.0", true},
		{"V3.1.2-alpha", true},
		{"8688903.1766512345", false}, // legacy file-size.mtime fingerprint must never match
		{"2.43.bad", false},
	}
	for _, tc := range cases {
		if got := agSupportsNativeChinese(tc.ver); got != tc.want {
			t.Errorf("agSupportsNativeChinese(%q) = %v, want %v", tc.ver, got, tc.want)
		}
	}
}

func TestAGVersionDetectionAndAPIStateNativeChinese(t *testing.T) {
	tmp := resetTestState(t)

	// 1. 构造模拟 Antigravity 安装目录（通过合法 app.asar 内 package.json 写入 2.43.0）
	agDir := filepath.Join(tmp, "Antigravity")
	if runtime.GOOS == "darwin" {
		agDir = filepath.Join(tmp, "Antigravity.app")
	}
	resDir := antigravityResourcesDir(agDir)
	binDir := filepath.Join(resDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 创建 Antigravity.exe 与 language_server 占位文件，确保 isInstallDir/resolveDir 命中测试沙箱目录
	_, lsPath, _ := antigravityLSPaths(agDir)
	if err := os.MkdirAll(filepath.Dir(lsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lsPath, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if err := os.WriteFile(filepath.Join(agDir, "Antigravity.exe"), []byte("MZ"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	asarPath := filepath.Join(resDir, "app.asar")
	buildTestASAR(t, asarPath, map[string][]byte{
		"package.json": []byte(`{"name":"antigravity","version":"2.43.0"}`),
	})

	setMu.Lock()
	cfg.InstallDir = agDir
	setMu.Unlock()

	if got := agVersion(agDir); got != "2.43.0" {
		t.Fatalf("agVersion(2.43.0 asar) = %q, want 2.43.0", got)
	}

	callState := func() (ver string, agVer string, nativeZh bool) {
		t.Helper()
		w := httptest.NewRecorder()
		apiState(w, httptest.NewRequest(http.MethodGet, "/api/state", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET /api/state status=%d body=%s", w.Code, w.Body.String())
		}
		var resp struct {
			Version         string `json:"version"`
			AGVersion       string `json:"agVersion"`
			AGNativeChinese bool   `json:"agNativeChinese"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Version, resp.AGVersion, resp.AGNativeChinese
	}

	appVer, agVer, nativeZh := callState()
	if appVer != version {
		t.Fatalf("expected version=%s, got %q", version, appVer)
	}
	if agVer != "2.43.0" || !nativeZh {
		t.Fatalf("expected agVersion=2.43.0 & agNativeChinese=true, got agVersion=%q agNativeChinese=%v", agVer, nativeZh)
	}

	// 2. 降级为 2.42.9，验证 agNativeChinese=false
	buildTestASAR(t, asarPath, map[string][]byte{
		"package.json": []byte(`{"name":"antigravity","version":"2.42.9"}`),
	})
	_, agVerOld, nativeZhOld := callState()
	if agVerOld != "2.42.9" || nativeZhOld {
		t.Fatalf("expected agVersion=2.42.9 & agNativeChinese=false, got agVersion=%q agNativeChinese=%v", agVerOld, nativeZhOld)
	}

	// 3. 验证 Info.plist 兜底解析
	plistPath := filepath.Join(tmp, "Info.plist")
	_ = os.WriteFile(plistPath, []byte(`<plist><dict><key>CFBundleShortVersionString</key><string>2.45.2</string></dict></plist>`), 0o644)
	if got := readVersionFromInfoPlist(plistPath); got != "2.45.2" {
		t.Fatalf("readVersionFromInfoPlist = %q, want 2.45.2", got)
	}
}

func TestBuildThemeInstallArgsSkipsDefaultI18n(t *testing.T) {
	// 默认空 Modules 且 !OnlyI18n 时绝不再强行注入 i18n
	defArgs := buildThemeInstallArgs(themeInstallOpts{})
	joinedDef := strings.Join(defArgs, " ")
	if !strings.Contains(joinedDef, "--modules=") || strings.Contains(joinedDef, "i18n") {
		t.Fatalf("default theme install args must exclude i18n, got: %v", defArgs)
	}

	// 显式模块照常传递
	modArgs := buildThemeInstallArgs(themeInstallOpts{Modules: []string{"quota", "splash", "browserSnip"}})
	if strings.Join(modArgs, " ") != "--modules=quota,splash,browsersnip --no-auto-fonts" {
		t.Fatalf("unexpected explicit modules args: %v", modArgs)
	}

	// 包含 fonts 时不追加 --no-auto-fonts
	fontArgs := buildThemeInstallArgs(themeInstallOpts{Modules: []string{"quota", "fonts"}})
	if strings.Join(fontArgs, " ") != "--modules=quota,fonts" {
		t.Fatalf("unexpected fonts modules args: %v", fontArgs)
	}

	// OnlyI18n 显式标志仍兼容保留
	i18nArgs := buildThemeInstallArgs(themeInstallOpts{OnlyI18n: true})
	if strings.Join(i18nArgs, " ") != "--only-i18n --no-auto-fonts" {
		t.Fatalf("unexpected only-i18n args: %v", i18nArgs)
	}
}

func TestCleanupLegacyThemePatchFilesCompleteUninstall(t *testing.T) {
	tmp := resetTestState(t)
	pluginsRoot := filepath.Join(tmp, ".gemini", "config", "plugins")
	t.Setenv("AG_PLUGINS_DIR", pluginsRoot)
	fakeTmp := filepath.Join(tmp, "tmp-pids")
	_ = os.MkdirAll(fakeTmp, 0o755)
	t.Setenv("TEMP", fakeTmp)
	t.Setenv("TMP", fakeTmp)
	t.Setenv("TMPDIR", fakeTmp)

	origHasTask := hasThemeScheduledTaskFn
	origDelTask := deleteThemeScheduledTaskFn
	taskPresent := true
	hasThemeScheduledTaskFn = func() bool { return taskPresent }
	deleteThemeScheduledTaskFn = func() { taskPresent = false }
	t.Cleanup(func() {
		hasThemeScheduledTaskFn = origHasTask
		deleteThemeScheduledTaskFn = origDelTask
	})

	mustWrite := func(rel string, body string) string {
		p := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 1. 构造完整旧版 Craft 补丁残留与正常插件共存环境
	manifestPath := mustWrite(".gemini/antigravity/theme-patch/core/manifest.json", `{"version":"2.4.0"}`)
	daemonPath := mustWrite(".gemini/antigravity/theme-patch/core/daemon.mjs", `// daemon`)
	prevPath := mustWrite(".gemini/antigravity/theme-patch/core.prev/old.mjs", `// prev`)
	cachePath := mustWrite(".gemini/antigravity/theme-patch/.cache/state.json", `{}`)
	patchPlugPath := mustWrite(".gemini/antigravity/theme-patch/plugins/craft-studio-themes/plugin.json", `{}`)
	installMjsPath := mustWrite(".gemini/antigravity/theme-patch/install.mjs", `// install`)
	localVbsPath := mustWrite(".gemini/antigravity/theme-patch/AntigravityThemeDaemon.vbs", `WScript.Echo 1`)
	userCfgPath := mustWrite(".gemini/antigravity/theme-patch/user/config.json", "{\n  \"enabled\": true,\n  \"customNote\": \"keep-user-note\"\n}\n")
	fontDaemonPath := mustWrite(".gemini/antigravity/scripts/antigravity-font-daemon.mjs", `// legacy launcher`)
	legacyHomeDir := mustWrite(".antigravity-theme/core/manifest.json", `{"version":"1.0.0"}`)

	startupVbsPath := filepath.Join(appData(), "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "AntigravityThemeDaemon.vbs")
	if err := os.MkdirAll(filepath.Dir(startupVbsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(startupVbsPath, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}

	pidFilePath := filepath.Join(fakeTmp, "ag-theme-daemon-test.pid")
	if err := os.WriteFile(pidFilePath, []byte("0\n1700000000000\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 旧版 Craft 插件 + 正常应保留的插件
	craftTokPath := mustWrite(".gemini/config/plugins/craft-token-analytics/sidecars/token_analytics/main.mjs", `// sidecar`)
	craftThemePath := mustWrite(".gemini/config/plugins/craft-studio-themes/plugin.json", `{"name":"craft-studio-themes"}`)
	agyFastKeep := mustWrite(".gemini/config/plugins/agy-fast/mcp_config.json", `{"mcpServers":{}}`)
	geminiChanKeep := mustWrite(".gemini/config/plugins/gemini-chan-theme/plugin.json", `{"name":"gemini-chan-theme"}`)
	ohlaoKeep := mustWrite(".gemini/config/plugins/ohlao-craft-themes/plugin.json", `{"name":"ohlao-craft-themes"}`)

	geminiCfgPath := mustWrite(".gemini/config/config.json", `{
  "plugins": {
    "craft-studio-themes": { "enabled": true },
    "craft-token-analytics": { "enabled": true },
    "agy-fast": { "enabled": true },
    "swarm": { "enabled": true }
  },
  "sidecars": {
    "craft-token-analytics/token_analytics": { "enabled": true },
    "other-plugin/worker": { "enabled": true }
  },
  "userSettings": {
    "language": "zh-CN",
    "theme": "gemini-chan"
  }
}`)

	if !themeInstalled() {
		t.Fatalf("expected themeInstalled()==true before cleanup")
	}

	// 2. 执行原生 Go 兜底清理
	if err := cleanupLegacyThemePatchFiles(); err != nil {
		t.Fatalf("cleanupLegacyThemePatchFiles failed: %v", err)
	}
	if themeInstalled() {
		t.Fatalf("expected themeInstalled()==false after cleanup")
	}

	// 3. 验证全部旧版 Craft 补丁文件、脚本、计划任务与遗留插件均已彻底删除
	for _, gone := range []string{
		manifestPath, daemonPath, prevPath, cachePath, patchPlugPath,
		installMjsPath, localVbsPath, fontDaemonPath, legacyHomeDir,
		startupVbsPath, pidFilePath, craftTokPath, craftThemePath,
		filepath.Join(tmp, ".gemini", "config", "plugins", "craft-token-analytics"),
		filepath.Join(tmp, ".gemini", "config", "plugins", "craft-studio-themes"),
	} {
		if exists(gone) {
			t.Fatalf("expected legacy artifact removed: %s", gone)
		}
	}

	// 4. 验证 user/config.json 保留且 enabled 持久写入为 false，其他字段完好
	var userCfg map[string]any
	if err := json.Unmarshal([]byte(readFileString(userCfgPath)), &userCfg); err != nil {
		t.Fatalf("unmarshal user/config.json failed: %v", err)
	}
	if en, ok := userCfg["enabled"].(bool); !ok || en {
		t.Fatalf("expected user/config.json enabled=false, got %+v", userCfg)
	}
	if userCfg["customNote"] != "keep-user-note" {
		t.Fatalf("expected user/config.json customNote preserved, got %+v", userCfg)
	}

	// 5. 验证正常插件与 ~/.gemini/config/config.json 其他字段 100% 完好无损
	for _, keep := range []string{agyFastKeep, geminiChanKeep, ohlaoKeep} {
		if !exists(keep) {
			t.Fatalf("normal plugin must NOT be touched: %s", keep)
		}
	}
	var gCfg map[string]any
	if err := json.Unmarshal([]byte(readFileString(geminiCfgPath)), &gCfg); err != nil {
		t.Fatalf("unmarshal .gemini/config/config.json failed: %v", err)
	}
	plugs, _ := gCfg["plugins"].(map[string]any)
	if _, has := plugs["craft-studio-themes"]; has {
		t.Fatalf("craft-studio-themes should be removed from config.json")
	}
	if _, has := plugs["craft-token-analytics"]; has {
		t.Fatalf("craft-token-analytics should be removed from config.json")
	}
	if _, has := plugs["agy-fast"]; !has {
		t.Fatalf("agy-fast must be preserved in config.json")
	}
	if _, has := plugs["swarm"]; !has {
		t.Fatalf("swarm must be preserved in config.json")
	}
	scs, _ := gCfg["sidecars"].(map[string]any)
	if _, has := scs["craft-token-analytics/token_analytics"]; has {
		t.Fatalf("craft-token-analytics sidecar should be removed from config.json")
	}
	if _, has := scs["other-plugin/worker"]; !has {
		t.Fatalf("other-plugin/worker sidecar must be preserved in config.json")
	}
	us, _ := gCfg["userSettings"].(map[string]any)
	if us["language"] != "zh-CN" || us["theme"] != "gemini-chan" {
		t.Fatalf("userSettings must be preserved in config.json, got %+v", us)
	}

	// 6. 验证 ensureTheme() 缓存键含 -app-<version>，升级助手版本必刷新缓存
	themeDir := ensureTheme()
	if themeDir == "" {
		t.Fatalf("ensureTheme returned empty dir")
	}
	okMarker := strings.TrimSpace(readFileString(filepath.Join(themeDir, ".ok")))
	if !strings.HasSuffix(okMarker, "-app-"+version) {
		t.Fatalf("expected ensureTheme .ok marker to end with -app-%s, got %q", version, okMarker)
	}
}
