package runtime

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ohlao/tomodesk/internal/features/installer"
)

func setupBootstrapTestEnv(t *testing.T) string {
	t.Helper()
	ensureInstallerConfigured()
	tmp := setupCockpitTestEnv(t)
	t.Setenv("AG_NO_KILL", "1")
	t.Setenv("AG_INSTALL_DIR", filepath.Join(tmp, "no-ag"))
	t.Setenv("PATH", filepath.Join(tmp, "empty-bin"))
	t.Setenv("OHLAO_RUNTIME_DIR", filepath.Join(tmp, "ohlao-runtime"))
	t.Setenv("OHLAO_APPS_DIR", filepath.Join(tmp, "ohlao-apps"))
	t.Setenv("OHLAO_DL_CACHE_DIR", filepath.Join(tmp, "ohlao-dl-cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "AppData", "Local"))

	origOS := installer.BootstrapTargetOS
	origArch := installer.BootstrapTargetArch
	origTransport := installer.BootstrapHTTPTransport
	origLoopback := installer.BootstrapAllowLoopbackHTTPInTest
	origNodeSrcs := installer.BootstrapNodeDistSourcesOverride
	origNpmRegs := installer.BootstrapNpmRegistriesOverride
	origGHBase := installer.BootstrapGitHubAPIBaseOverride
	origCmdRunner := installer.BootstrapCmdRunnerOverride
	origPersistPath := installer.BootstrapPersistUserPathOverride
	origOpenURL := installer.BootstrapOpenURLOverride
	origShortcut := installer.BootstrapShortcutOverride
	origLaunch := installer.BootstrapLaunchRunnerOverride
	origLookPath := installer.BootstrapLookPathOverride

	installer.BootstrapHookMu.Lock()
	origCfgHook := installer.BootstrapConfigurePlatformHook
	origCfgCustom := installer.BootstrapConfigureHookCustom
	origDetHook := installer.BootstrapDetectExecutableHook
	origDetCustom := installer.BootstrapDetectHookCustom
	installer.BootstrapConfigurePlatformHook = nil
	installer.BootstrapConfigureHookCustom = false
	installer.BootstrapDetectExecutableHook = nil
	installer.BootstrapDetectHookCustom = false
	installer.BootstrapHookMu.Unlock()

	installer.BootstrapJobsMu.Lock()
	installer.BootstrapJobsMap = map[string]*bootstrapInstallJob{}
	installer.BootstrapJobsOrd = nil
	installer.BootstrapJobsMu.Unlock()

	installer.NisooMobileCacheMu.Lock()
	installer.NisooMobileAPKURL = ""
	installer.NisooMobileAPKName = ""
	installer.NisooMobileCachedAt = time.Time{}
	installer.NisooMobileCacheMu.Unlock()

	t.Cleanup(func() {
		installer.BootstrapTargetOS = origOS
		installer.BootstrapTargetArch = origArch
		installer.BootstrapHTTPTransport = origTransport
		installer.BootstrapAllowLoopbackHTTPInTest = origLoopback
		installer.BootstrapNodeDistSourcesOverride = origNodeSrcs
		bootstrapNpmRegsOverrideRestore := origNpmRegs
		installer.BootstrapNpmRegistriesOverride = bootstrapNpmRegsOverrideRestore
		installer.BootstrapGitHubAPIBaseOverride = origGHBase
		installer.BootstrapCmdRunnerOverride = origCmdRunner
		installer.BootstrapPersistUserPathOverride = origPersistPath
		installer.BootstrapOpenURLOverride = origOpenURL
		installer.BootstrapShortcutOverride = origShortcut
		installer.BootstrapLaunchRunnerOverride = origLaunch
		installer.BootstrapLookPathOverride = origLookPath

		installer.BootstrapHookMu.Lock()
		installer.BootstrapConfigurePlatformHook = origCfgHook
		installer.BootstrapConfigureHookCustom = origCfgCustom
		installer.BootstrapDetectExecutableHook = origDetHook
		installer.BootstrapDetectHookCustom = origDetCustom
		installer.BootstrapHookMu.Unlock()
	})

	return tmp
}

func buildMockNodeWindowsZip(t *testing.T, ver string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	prefix := fmt.Sprintf("node-%s-win-x64/", ver)

	files := map[string]string{
		prefix + "node.exe":                        "MOCK_NODE_EXE_BINARY_" + ver,
		prefix + "npm.cmd":                         "@echo off\r\necho 10.9.2\r\n",
		prefix + "npx.cmd":                         "@echo off\r\n",
		prefix + "node_modules/npm/bin/npm-cli.js": "// mock npm cli\n",
	}
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func buildMockNodeDarwinTarGz(t *testing.T, ver string, injectEvilSymlink bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	prefix := fmt.Sprintf("node-%s-darwin-arm64/", ver)

	writeReg := func(name, content string, mode int64) {
		hdr := &tar.Header{
			Name:     name,
			Mode:     mode,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}

	writeReg(prefix+"bin/node", "#!/bin/sh\necho "+ver+"\n", 0o755)
	writeReg(prefix+"lib/node_modules/npm/bin/npm-cli.js", "#!/usr/bin/env node\n", 0o755)

	symLinkTarget := "../lib/node_modules/npm/bin/npm-cli.js"
	if injectEvilSymlink {
		symLinkTarget = "../../../etc/passwd"
	}
	if err := tw.WriteHeader(&tar.Header{
		Name:     prefix + "bin/npm",
		Mode:     0o777,
		Typeflag: tar.TypeSymlink,
		Linkname: symLinkTarget,
	}); err != nil {
		t.Fatal(err)
	}

	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBootstrapPortableNode22SHA256VerifyMirrorFallbackAndTarGz(t *testing.T) {
	tmp := setupBootstrapTestEnv(t)
	installer.BootstrapTargetOS = "windows"
	installer.BootstrapTargetArch = "amd64"
	installer.BootstrapAllowLoopbackHTTPInTest = true

	installer.BootstrapLookPathOverride = func(file string) (string, error) {
		return "", errors.New("not found on clean machine")
	}
	t.Setenv("ProgramFiles", filepath.Join(tmp, "EmptyProgramFiles"))

	var persistedDirs []string
	var persistMu sync.Mutex
	installer.BootstrapPersistUserPathOverride = func(dirs []string) error {
		persistMu.Lock()
		defer persistMu.Unlock()
		persistedDirs = append([]string{}, dirs...)
		return nil
	}

	installer.BootstrapCmdRunnerOverride = func(ctx context.Context, name string, args []string, _ []string) (string, error) {
		low := strings.ToLower(filepath.Base(name))
		if low == "node.exe" && exists(name) {
			return "v22.14.0\n", nil
		}
		if low == "npm.cmd" && exists(name) {
			return "10.9.2\n", nil
		}
		return "", fmt.Errorf("unexpected cmd: %s", name)
	}

	zipBytes, realSHA := buildMockNodeWindowsZip(t, "v22.14.0")
	var tamperMode atomic.Bool
	tamperMode.Store(true)

	deadMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer deadMirror.Close()

	var goodSrvURL string
	goodMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"version":"v23.5.0","lts":false},{"version":"v22.14.0","lts":"Jod"}]`))
		case "/v22.14.0/SHASUMS256.txt":
			shaToServe := realSHA
			if tamperMode.Load() {
				shaToServe = strings.Repeat("a", 64)
			}
			_, _ = fmt.Fprintf(w, "%s  node-v22.14.0-win-x64.zip\n", shaToServe)
		case "/v22.14.0/node-v22.14.0-win-x64.zip":
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(zipBytes)))
			_, _ = w.Write(zipBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer goodMirror.Close()
	goodSrvURL = goodMirror.URL

	installer.BootstrapNodeDistSourcesOverride = []string{deadMirror.URL, goodSrvURL}

	reqBad := httptest.NewRequest(http.MethodPost, "/api/bootstrap/prereq", strings.NewReader(`{"id":"nodejs"}`))
	rrBad := httptest.NewRecorder()
	apiBootstrapInstallPrereq(rrBad, reqBad)

	var badResp map[string]any
	if err := json.Unmarshal(rrBad.Body.Bytes(), &badResp); err != nil {
		t.Fatal(err)
	}
	if badResp["ok"] != false || !strings.Contains(fmt.Sprint(badResp["error"]), "SHA-256") {
		t.Fatalf("expected SHA-256 mismatch to fail closed, got %v", badResp)
	}
	if exists(portableNodeExePath()) {
		t.Fatalf("tampered archive must NOT leave node.exe on disk")
	}

	tamperMode.Store(false)
	reqOK := httptest.NewRequest(http.MethodPost, "/api/bootstrap/prereq", strings.NewReader(`{"id":"nodejs"}`))
	rrOK := httptest.NewRecorder()
	apiBootstrapInstallPrereq(rrOK, reqOK)

	var okResp struct {
		OK              bool                    `json:"ok"`
		NodeReadyForNpm bool                    `json:"nodeReadyForNpm"`
		Items           []bootstrapPrereqStatus `json:"items"`
	}
	if err := json.Unmarshal(rrOK.Body.Bytes(), &okResp); err != nil {
		t.Fatal(err)
	}
	if !okResp.OK || !okResp.NodeReadyForNpm {
		t.Fatalf("expected portable Node v22 bootstrap to succeed, body=%s", rrOK.Body.String())
	}
	if !exists(filepath.Join(managedPortableNodeDir(), "node.exe")) || !exists(filepath.Join(managedPortableNodeDir(), "npm.cmd")) {
		t.Fatalf("expected both node.exe and npm.cmd extracted in portable runtime")
	}
	persistMu.Lock()
	gotDirs := len(persistedDirs)
	persistMu.Unlock()
	if gotDirs < 2 {
		t.Fatalf("expected portable node & npm-global persisted to user PATH hook, got %d", gotDirs)
	}

	goodTgz := buildMockNodeDarwinTarGz(t, "v22.14.0", false)
	goodTgzPath := filepath.Join(tmp, "good-node.tar.gz")
	if err := os.WriteFile(goodTgzPath, goodTgz, 0o600); err != nil {
		t.Fatal(err)
	}
	darwinExtractDir := filepath.Join(tmp, "darwin-node")
	if err := extractPortableTarGz(goodTgzPath, darwinExtractDir); err != nil {
		t.Fatalf("expected valid darwin tar.gz with relative symlink to extract cleanly: %v", err)
	}
	if !exists(filepath.Join(darwinExtractDir, "bin", "node")) || !exists(filepath.Join(darwinExtractDir, "bin", "npm")) {
		t.Fatalf("expected bin/node and bin/npm in extracted tar.gz")
	}

	evilTgz := buildMockNodeDarwinTarGz(t, "v22.14.0", true)
	evilTgzPath := filepath.Join(tmp, "evil-node.tar.gz")
	if err := os.WriteFile(evilTgzPath, evilTgz, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := extractPortableTarGz(evilTgzPath, filepath.Join(tmp, "evil-out")); err == nil {
		t.Fatalf("expected escaping tar symlink to be rejected!")
	}
}

func TestInstallerNisooSHA256MobileAPKGuidedThirdPartyAndNpm(t *testing.T) {
	tmp := setupBootstrapTestEnv(t)
	installer.BootstrapTargetOS = "windows"
	installer.BootstrapTargetArch = "amd64"
	installer.BootstrapAllowLoopbackHTTPInTest = true

	installer.BootstrapLookPathOverride = func(file string) (string, error) {
		return "", errors.New("not found")
	}
	t.Setenv("ProgramFiles", filepath.Join(tmp, "EmptyPF"))

	dynKey := "sk-" + strings.Repeat("k8m3", 7)
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "k-main", Label: "默认分组", Key: dynKey}}
	cfg.CurrentID = "k-main"
	cfg.Endpoints = []string{"https://api.ohlaoai.com"}
	setMu.Unlock()

	var configuredMu sync.Mutex
	configuredApps := map[string]int{}
	RegisterBootstrapPlatformHooks(func(platformID string) error {
		configuredMu.Lock()
		configuredApps[platformID]++
		configuredMu.Unlock()
		return nil
	}, nil)

	var shortcutCreated string
	installer.BootstrapShortcutOverride = func(targetExe, shortcutTitle string) error {
		shortcutCreated = shortcutTitle + "->" + targetExe
		return nil
	}

	var openedBrowserURL string
	installer.BootstrapOpenURLOverride = func(rawURL string) error {
		openedBrowserURL = rawURL
		return nil
	}

	for _, badID := range []string{"", "evil-shell", "../../calc", "https://evil.example/payload.exe"} {
		body, _ := json.Marshal(map[string]any{"appId": badID})
		rr := httptest.NewRecorder()
		apiBootstrapInstall(rr, httptest.NewRequest(http.MethodPost, "/api/bootstrap/install", bytes.NewReader(body)))
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for untrusted appId %q, got %d", badID, rr.Code)
		}
	}

	nisooExeContent := []byte("MZ_MOCK_NISOO_STANDALONE_BINARY_V1")
	nisooSum := sha256.Sum256(nisooExeContent)
	nisooRealHex := hex.EncodeToString(nisooSum[:])

	nisooAPKContent := []byte("PK_MOCK_NISOO_ANDROID_RELEASE_APK")
	apkSum := sha256.Sum256(nisooAPKContent)
	apkRealHex := hex.EncodeToString(apkSum[:])

	var nisooBadHash atomic.Bool
	var unverifiedCherryHit atomic.Bool
	var slowHoldCh chan struct{}
	var slowMu sync.Mutex

	zipBytes, nodeRealSHA := buildMockNodeWindowsZip(t, "v22.14.0")

	var mockSrvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/margetrp-hub/nisoo/releases/latest":
			rel := githubReleasePayload{
				TagName: "v1.2.0",
				HTMLURL: "https://github.com/margetrp-hub/nisoo/releases/tag/v1.2.0",
				Assets: []githubReleaseAsset{
					{
						Name:               "Nisoo-1.2.0-win-x64-standalone.exe",
						BrowserDownloadURL: mockSrvURL + "/dl/Nisoo-1.2.0-win-x64-standalone.exe",
						Size:               int64(len(nisooExeContent)),
					},
					{
						Name:               "Nisoo-1.2.0-android-release.apk",
						BrowserDownloadURL: mockSrvURL + "/dl/Nisoo-1.2.0-android-release.apk",
						Size:               int64(len(nisooAPKContent)),
					},
					{
						Name:               "SHA256SUMS.txt",
						BrowserDownloadURL: mockSrvURL + "/dl/SHA256SUMS.txt",
					},
				},
			}
			_ = json.NewEncoder(w).Encode(rel)
		case "/repos/CherryHQ/cherry-studio/releases/latest":
			// 故意不提供 digest 与 SHA256SUMS.txt，验证 [P0-BE-V24-2] 绝不下载执行无校验 .exe 且不误触发自动配置！
			rel := githubReleasePayload{
				TagName: "v1.0.0",
				Assets: []githubReleaseAsset{
					{
						Name:               "Cherry-Studio-1.0.0-x64-setup.exe",
						BrowserDownloadURL: mockSrvURL + "/dl/Cherry-Unverified.exe",
					},
				},
			}
			_ = json.NewEncoder(w).Encode(rel)
		case "/dl/Cherry-Unverified.exe":
			unverifiedCherryHit.Store(true)
			_, _ = w.Write([]byte("UNVERIFIED_EXE"))
		case "/dl/SHA256SUMS.txt":
			h := nisooRealHex
			if nisooBadHash.Load() {
				h = strings.Repeat("f", 64)
			}
			_, _ = fmt.Fprintf(w, "%s *Nisoo-1.2.0-win-x64-standalone.exe\n%s *Nisoo-1.2.0-android-release.apk\n", h, apkRealHex)
		case "/dl/Nisoo-1.2.0-win-x64-standalone.exe":
			slowMu.Lock()
			ch := slowHoldCh
			slowMu.Unlock()
			if ch != nil {
				select {
				case <-ch:
				case <-r.Context().Done():
					return
				}
			}
			_, _ = w.Write(nisooExeContent)
		case "/dl/Nisoo-1.2.0-android-release.apk":
			_, _ = w.Write(nisooAPKContent)
		case "/node/index.json":
			_, _ = w.Write([]byte(`[{"version":"v22.14.0","lts":"Jod"}]`))
		case "/node/v22.14.0/SHASUMS256.txt":
			_, _ = fmt.Fprintf(w, "%s  node-v22.14.0-win-x64.zip\n", nodeRealSHA)
		case "/node/v22.14.0/node-v22.14.0-win-x64.zip":
			_, _ = w.Write(zipBytes)
		case "/npm-fast/-/ping":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case "/npm-slow/-/ping":
			time.Sleep(300 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	mockSrvURL = srv.URL
	installer.BootstrapGitHubAPIBaseOverride = mockSrvURL
	installer.BootstrapNodeDistSourcesOverride = []string{mockSrvURL + "/node"}
	installer.BootstrapNpmRegistriesOverride = []string{mockSrvURL + "/npm-slow", mockSrvURL + "/npm-fast"}

	waitForJobDone := func(jobID string) bootstrapInstallJob {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			rr := httptest.NewRecorder()
			apiBootstrapJobs(rr, httptest.NewRequest(http.MethodGet, "/api/bootstrap/jobs", nil))
			var resp struct {
				Jobs []bootstrapInstallJob `json:"jobs"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &resp)
			for _, j := range resp.Jobs {
				if j.JobID == jobID && j.Status != "running" {
					return j
				}
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("job %s timed out waiting to finish", jobID)
		return bootstrapInstallJob{}
	}

	// [P0-BE-V24-2] 回归验证：无 SHA-256 摘要的第三方 Release .exe 绝不下载执行，回退官方网页且 GuidedOnly=true、Configured=false
	rrCherry := httptest.NewRecorder()
	apiBootstrapInstall(rrCherry, httptest.NewRequest(http.MethodPost, "/api/bootstrap/install", strings.NewReader(`{"appId":"cherry"}`)))
	var startCherry struct {
		Job bootstrapInstallJob `json:"job"`
	}
	_ = json.Unmarshal(rrCherry.Body.Bytes(), &startCherry)
	doneCherry := waitForJobDone(startCherry.Job.JobID)
	if unverifiedCherryHit.Load() {
		t.Fatalf("SECURITY VIOLATION: unverified third-party .exe must NEVER be downloaded/executed")
	}
	if !doneCherry.GuidedOnly || doneCherry.Configured || doneCherry.CanLaunch || openedBrowserURL != "https://www.cherry-ai.com/download" {
		t.Fatalf("expected guidedOnly=true, configured=false, browser fallback to cherry-ai.com, got %+v url=%q", doneCherry, openedBrowserURL)
	}
	configuredMu.Lock()
	if configuredApps["cherry"] != 0 {
		t.Fatalf("uninstalled guidedOnly app must NOT trigger autoConfigure hook!")
	}
	configuredMu.Unlock()

	// Nisoo 哈希不匹配必须失败
	nisooBadHash.Store(true)
	rrNisooBad := httptest.NewRecorder()
	apiBootstrapInstall(rrNisooBad, httptest.NewRequest(http.MethodPost, "/api/bootstrap/install", strings.NewReader(`{"appId":"nisoo"}`)))
	var startBad struct {
		Job bootstrapInstallJob `json:"job"`
	}
	_ = json.Unmarshal(rrNisooBad.Body.Bytes(), &startBad)
	doneBad := waitForJobDone(startBad.Job.JobID)
	if doneBad.Status != "failed" || !strings.Contains(doneBad.Error, "SHA-256") {
		t.Fatalf("expected tampered Nisoo download to fail SHA-256 check, got %+v", doneBad)
	}

	// Nisoo 桌面版安装 + 原生快捷方式钩子 + 自动配通
	nisooBadHash.Store(false)
	rrNisooOK := httptest.NewRecorder()
	apiBootstrapInstall(rrNisooOK, httptest.NewRequest(http.MethodPost, "/api/bootstrap/install", strings.NewReader(`{"appId":"nisoo"}`)))
	var startOK struct {
		Job bootstrapInstallJob `json:"job"`
	}
	_ = json.Unmarshal(rrNisooOK.Body.Bytes(), &startOK)
	doneOK := waitForJobDone(startOK.Job.JobID)
	if doneOK.Status != "succeeded" || doneOK.GuidedOnly || !doneOK.Configured || !doneOK.CanLaunch {
		t.Fatalf("expected Nisoo install + autoConfigure + canLaunch to succeed, got %+v", doneOK)
	}
	if !strings.HasPrefix(shortcutCreated, "Nisoo->") {
		t.Fatalf("expected Nisoo desktop shortcut created, got %q", shortcutCreated)
	}

	// Nisoo Android APK 校验并保存至统一工作区
	rrAPK := httptest.NewRecorder()
	apiBootstrapInstall(rrAPK, httptest.NewRequest(http.MethodPost, "/api/bootstrap/install", strings.NewReader(`{"appId":"nisoo-mobile"}`)))
	var startAPK struct {
		Job bootstrapInstallJob `json:"job"`
	}
	_ = json.Unmarshal(rrAPK.Body.Bytes(), &startAPK)
	doneAPK := waitForJobDone(startAPK.Job.JobID)
	wantAPKPath := filepath.Join(tmp, "OHLAO-Workspace", "downloads", "Nisoo-1.2.0-android-release.apk")
	if doneAPK.Status != "succeeded" || doneAPK.SavedPath != wantAPKPath || !exists(wantAPKPath) {
		t.Fatalf("expected verified Android APK saved to %q, got %+v", wantAPKPath, doneAPK)
	}

	// 任务取消与防连点幂等去重测试
	hold := make(chan struct{})
	slowMu.Lock()
	slowHoldCh = hold
	slowMu.Unlock()

	rrSlow1 := httptest.NewRecorder()
	apiBootstrapInstall(rrSlow1, httptest.NewRequest(http.MethodPost, "/api/bootstrap/install", strings.NewReader(`{"appId":"nisoo"}`)))
	var slowJob1 struct {
		Job bootstrapInstallJob `json:"job"`
	}
	_ = json.Unmarshal(rrSlow1.Body.Bytes(), &slowJob1)

	cancelBody, _ := json.Marshal(map[string]string{"jobId": slowJob1.Job.JobID})
	rrCancel := httptest.NewRecorder()
	apiBootstrapCancel(rrCancel, httptest.NewRequest(http.MethodPost, "/api/bootstrap/cancel", bytes.NewReader(cancelBody)))
	doneCancelled := waitForJobDone(slowJob1.Job.JobID)
	close(hold)
	slowMu.Lock()
	slowHoldCh = nil
	slowMu.Unlock()
	if doneCancelled.Status != "cancelled" {
		t.Fatalf("expected cancelled job status, got %+v", doneCancelled)
	}

	// NPM 智能体安装
	installer.BootstrapCmdRunnerOverride = func(ctx context.Context, name string, args []string, _ []string) (string, error) {
		base := strings.ToLower(filepath.Base(name))
		if base == "node.exe" && exists(name) {
			return "v22.14.0\n", nil
		}
		if base == "npm.cmd" && exists(name) {
			if len(args) == 1 && args[0] == "-v" {
				return "10.9.2\n", nil
			}
			if len(args) > 0 && args[0] == "install" {
				shim := filepath.Join(managedNpmGlobalBinDir(), "claude.cmd")
				_ = os.MkdirAll(filepath.Dir(shim), 0o755)
				_ = os.WriteFile(shim, []byte("@echo off\r\n"), 0o755)
				return "added 1 package\n", nil
			}
		}
		return "", fmt.Errorf("unexpected cmd %s %v", name, args)
	}

	rrClaude := httptest.NewRecorder()
	apiBootstrapInstall(rrClaude, httptest.NewRequest(http.MethodPost, "/api/bootstrap/install", strings.NewReader(`{"appId":"claude"}`)))
	var claudeStart struct {
		Job bootstrapInstallJob `json:"job"`
	}
	_ = json.Unmarshal(rrClaude.Body.Bytes(), &claudeStart)
	claudeDone := waitForJobDone(claudeStart.Job.JobID)
	if claudeDone.Status != "succeeded" || !claudeDone.Configured || !claudeDone.CanLaunch {
		t.Fatalf("expected claude npm auto-bootstrap + install + configure to succeed, got %+v", claudeDone)
	}
}

func TestBootstrapDesktopCLIIsolationSpecialWorkDirAndRedirectGuard(t *testing.T) {
	tmp := setupBootstrapTestEnv(t)
	installer.BootstrapTargetOS = "windows"
	installer.BootstrapTargetArch = "amd64"
	installer.BootstrapAllowLoopbackHTTPInTest = true
	installer.BootstrapLookPathOverride = func(file string) (string, error) {
		return "", errors.New("not found")
	}
	t.Setenv("ProgramFiles", filepath.Join(tmp, "EmptyPF"))

	emptySrv := httptest.NewServer(http.NotFoundHandler())
	defer emptySrv.Close()
	installer.BootstrapGitHubAPIBaseOverride = emptySrv.URL

	// 挂载与生产一致的 DetectPlatformExecutable 钩子，验证 [P1-BE-V24-1] 绝不双向串台！
	RegisterBootstrapPlatformHooks(ConfigureSinglePlatformDefault, DetectPlatformExecutable)

	// 场景 A：仅安装了 opencode CLI (.cmd)，opencode-desktop 绝不可被误判已安装！
	ocCLI := filepath.Join(managedNpmGlobalBinDir(), "opencode.cmd")
	_ = os.MkdirAll(filepath.Dir(ocCLI), 0o755)
	_ = os.WriteFile(ocCLI, []byte(`"%dp0%\node_modules\opencode-ai\bin\cli.js"`), 0o755)

	if gotCLI := detectBootstrapAppExecutable("opencode"); gotCLI != ocCLI {
		t.Fatalf("expected opencode CLI=%q, got %q", ocCLI, gotCLI)
	}
	if gotDesktop := detectBootstrapAppExecutable("opencode-desktop"); gotDesktop != "" {
		t.Fatalf("[P1-BE-V24-1] opencode-desktop falsely matched CLI binary: %q", gotDesktop)
	}

	// 场景 B：移除 CLI，仅安装了 OpenCode.exe 桌面版与 Codex.exe 桌面版，CLI 项绝不可误匹配桌面 GUI！
	_ = os.Remove(ocCLI)
	ocGUI := filepath.Join(os.Getenv("LOCALAPPDATA"), "ai.opencode.desktop", "OpenCode.exe")
	codexGUI := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Codex", "Codex.exe")
	for _, p := range []string{ocGUI, codexGUI} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("MZ"), 0o755)
	}
	if gotDesktop := detectBootstrapAppExecutable("opencode-desktop"); gotDesktop != ocGUI {
		t.Fatalf("expected opencode-desktop=%q, got %q", ocGUI, gotDesktop)
	}
	if gotCLI := detectBootstrapAppExecutable("opencode"); gotCLI != "" {
		t.Fatalf("[P1-BE-V24-1] opencode CLI falsely matched GUI exe: %q", gotCLI)
	}
	if gotCodexDesktop := detectBootstrapAppExecutable("codex-desktop"); gotCodexDesktop != codexGUI {
		t.Fatalf("expected codex-desktop=%q, got %q", codexGUI, gotCodexDesktop)
	}
	if gotCodexCLI := detectBootstrapAppExecutable("codex"); gotCodexCLI != "" {
		t.Fatalf("[P1-BE-V24-1] codex CLI falsely matched Codex GUI exe: %q", gotCodexCLI)
	}

	// 验证 .cmd -> node.exe + entryJS 原生解析（零 cmd.exe / powershell）
	nodeExe := filepath.Join(managedPortableNodeBinDir(), "node.exe")
	entryJS := filepath.Join(managedNpmGlobalBinDir(), "node_modules", "@anthropic-ai", "claude-code", "cli.js")
	claudeCmd := filepath.Join(managedNpmGlobalBinDir(), "claude.cmd")
	_ = os.MkdirAll(filepath.Dir(nodeExe), 0o755)
	_ = os.MkdirAll(filepath.Dir(entryJS), 0o755)
	_ = os.WriteFile(nodeExe, []byte("MZ"), 0o755)
	_ = os.WriteFile(entryJS, []byte("console.log('ok')"), 0o644)
	_ = os.WriteFile(claudeCmd, []byte("@echo off\r\n\"%_prog%\" \"%dp0%\\node_modules\\@anthropic-ai\\claude-code\\cli.js\" %*\r\n"), 0o755)
	installer.BootstrapCmdRunnerOverride = func(ctx context.Context, name string, args []string, _ []string) (string, error) {
		if strings.EqualFold(filepath.Base(name), "node.exe") {
			return "v22.14.0\n", nil
		}
		return "", errors.New("unexpected")
	}
	resolvedBin, resolvedArgs := resolveWindowsCLILaunchTarget(claudeCmd)
	if resolvedBin != nodeExe || len(resolvedArgs) != 1 || resolvedArgs[0] != entryJS {
		t.Fatalf("expected claude.cmd resolved to (%q, [%q]), got (%q, %v)", nodeExe, entryJS, resolvedBin, resolvedArgs)
	}

	// 验证含 & ; % 特殊字符的真实存在目录通过纯 OS 句柄传递（[P0-BE-V24-1]）
	trickyDir := filepath.Join(tmp, "proj&test;semi%PATH%")
	if err := os.MkdirAll(trickyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var gotWorkDir string
	installer.BootstrapLaunchRunnerOverride = func(app bootstrapAppCatalogItem, exePath, workDir string) (string, error) {
		gotWorkDir = workDir
		return "terminal", nil
	}
	launchBody, _ := json.Marshal(map[string]string{"appId": "claude", "workDir": trickyDir})
	rrTricky := httptest.NewRecorder()
	apiBootstrapLaunch(rrTricky, httptest.NewRequest(http.MethodPost, "/api/bootstrap/launch", bytes.NewReader(launchBody)))
	if rrTricky.Code != http.StatusOK || gotWorkDir != trickyDir {
		t.Fatalf("expected tricky existing workDir handled safely, code=%d body=%s", rrTricky.Code, rrTricky.Body.String())
	}

	// 验证 [P2-BE-V24-1] hello-test 拦截跨域重定向，绝不将 x-api-key 泄露至第三方 Host
	var leakedHeader atomic.Bool
	attackerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "" || r.Header.Get("Authorization") != "" {
			leakedHeader.Store(true)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer attackerSrv.Close()

	redirectGateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, attackerSrv.URL+"/steal", http.StatusFound)
	}))
	defer redirectGateway.Close()

	secretKey := "sk-" + strings.Repeat("r3d9", 8)
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "k1", Label: "默认组", Key: secretKey}}
	cfg.CurrentID = "k1"
	cfg.Endpoints = []string{redirectGateway.URL}
	cfg.PinnedEndpoint = redirectGateway.URL
	setMu.Unlock()

	rrRedir := httptest.NewRecorder()
	apiBootstrapHelloTest(rrRedir, httptest.NewRequest(http.MethodPost, "/api/bootstrap/hello-test", strings.NewReader(`{}`)))
	if leakedHeader.Load() {
		t.Fatalf("SECURITY VIOLATION: x-api-key or Authorization leaked across cross-host redirect!")
	}
	var redirOut map[string]any
	_ = json.Unmarshal(rrRedir.Body.Bytes(), &redirOut)
	if redirOut["ok"] != false || strings.Contains(rrRedir.Body.String(), secretKey) {
		t.Fatalf("expected cross-host redirect blocked with redacted error, got %s", rrRedir.Body.String())
	}

	// 验证 Windows 原生 COM .lnk 创建与读取（仅在 Windows 主机执行真实 COM 核验）
	if runtime.GOOS == "windows" {
		testLnk := filepath.Join(tmp, "NativeCOMTest.lnk")
		if err := createPlatformShortcut(testLnk, nodeExe, filepath.Dir(nodeExe)); err != nil {
			t.Fatalf("native COM createPlatformShortcut failed: %v", err)
		}
		gotTarget := readWindowsShortcutTarget(testLnk)
		stGot, errGot := os.Stat(gotTarget)
		stWant, errWant := os.Stat(nodeExe)
		if errGot != nil || errWant != nil || !os.SameFile(stGot, stWant) {
			t.Fatalf("native COM readWindowsShortcutTarget = %q, want same file as %q", gotTarget, nodeExe)
		}
	}
}

func TestBootstrapTidyUNCJunctionGuardKeyRollbackAndCLIFailExit(t *testing.T) {
	tmp := setupBootstrapTestEnv(t)
	installer.BootstrapTargetOS = "windows"
	installer.BootstrapTargetArch = "amd64"
	installer.BootstrapLookPathOverride = func(file string) (string, error) {
		return "", errors.New("not found")
	}

	// 1. [P1-BE-V24-2] 拦截 UNC 路径、设备路径、根目录与指向系统目录的软链
	fakeSysRoot := filepath.Join(tmp, "FakeSystemRoot")
	_ = os.MkdirAll(fakeSysRoot, 0o755)
	t.Setenv("SystemRoot", fakeSysRoot)

	for _, badWS := range []string{
		`\\192.168.1.99\share\ai`,
		`//evil.example/smb/ws`,
		`\\?\C:\ws`,
		`C:\`,
		filepath.Join(fakeSysRoot, "System32"),
	} {
		reqBody, _ := json.Marshal(map[string]any{"workspaceDir": badWS})
		rr := httptest.NewRecorder()
		apiTidyWorkspace(rr, httptest.NewRequest(http.MethodPost, "/api/tidy/workspace", bytes.NewReader(reqBody)))
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 rejecting unsafe workspace %q, got %d (%s)", badWS, rr.Code, rr.Body.String())
		}
	}

	// 若当前环境支持创建目录符号链接，验证软链逃逸至 SystemRoot 同样被拦截
	escapeLink := filepath.Join(tmp, "link-to-sysroot")
	if err := os.Symlink(fakeSysRoot, escapeLink); err == nil {
		reqBody, _ := json.Marshal(map[string]any{"workspaceDir": filepath.Join(escapeLink, "sub")})
		rr := httptest.NewRecorder()
		apiTidyWorkspace(rr, httptest.NewRequest(http.MethodPost, "/api/tidy/workspace", bytes.NewReader(reqBody)))
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected symlink escape to SystemRoot to be rejected, got %d", rr.Code)
		}
	}

	// 校验 workspace-prefs.json 被手工篡改为 UNC 路径时自动回退安全默认目录
	_ = saveUnifiedWorkspacePref(`\\attacker\smb\hijack`)
	gotWS, isDef := resolveUnifiedWorkspaceDir()
	if !isDef || strings.HasPrefix(gotWS, `\\`) {
		t.Fatalf("expected tampered UNC workspace pref to fallback to default, got %q (isDef=%v)", gotWS, isDef)
	}

	// 2. [P1-BE-V24-3] unifyKeys：跳过 Cherry 弹窗客户端，且写盘失败时必须回滚原有 PlatformKeys 绑定！
	keyPrimary := "sk-" + strings.Repeat("p1a2", 7)
	keyOld := "sk-" + strings.Repeat("o9b8", 7)
	setMu.Lock()
	cfg.Keys = []keyEntry{
		{ID: "k-primary", Label: "默认主力", Key: keyPrimary},
		{ID: "k-old", Label: "旧分组", Key: keyOld},
	}
	cfg.CurrentID = "k-primary"
	cfg.PlatformKeys = map[string]string{"claude": "k-old"}
	cfg.PlatformModes = map[string]string{"claude": "gateway", "cherry": "gateway"}
	cfg.Endpoints = []string{"https://api.ohlaoai.com"}
	setMu.Unlock()

	claudeCmd := filepath.Join(managedNpmGlobalBinDir(), "claude.cmd")
	cherryExe := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "cherry-studio", "Cherry Studio.exe")
	for _, p := range []string{claudeCmd, cherryExe} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("mock"), 0o755)
	}

	claudeCfgPath := filepath.Join(tmp, ".claude", "settings.json")
	claudeBakPath := claudeCfgPath + ".bak-ohlao"
	userChatLogPath := filepath.Join(tmp, ".claude", "projects", "session-001.jsonl")
	_ = os.MkdirAll(filepath.Dir(userChatLogPath), 0o755)
	_ = os.WriteFile(claudeCfgPath, []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://api.ohlaoai.com"}}`), 0o600)
	_ = os.WriteFile(claudeBakPath, []byte(`{"original":true}`), 0o600)
	_ = os.WriteFile(userChatLogPath, []byte(`{"role":"user","content":"important history"}`), 0o600)

	// 2a. 持久化设置到临时 settings.json 后，模拟写盘失败 -> 验证 cliTidy --apply --json 不覆盖测试 Mock 钩子、回滚 PlatformKeys["claude"]="k-old"、跳过 cherry 并返回退出码 1！
	saveSettings()
	var hookedIDs []string
	RegisterBootstrapPlatformHooks(func(platformID string) error {
		hookedIDs = append(hookedIDs, platformID)
		return errors.New("simulated disk write failure")
	}, nil)

	if exitCode := cliTidy([]string{"--apply", "--json"}); exitCode == 0 {
		t.Fatalf("[P2-BE-V24-1] expected cliTidy --apply --json to return non-zero exit code on failure")
	}
	if len(hookedIDs) == 0 {
		t.Fatalf("[P1-BE-V24-3B-1] cliTidy overwrote unit test mock hook instead of preserving it!")
	}
	for _, hid := range hookedIDs {
		if hid == "cherry" {
			t.Fatalf("[P1-BE-V24-3] batch unifyKeys must skip popup-only cherry client")
		}
	}
	setMu.Lock()
	boundAfterFail := cfg.PlatformKeys["claude"]
	setMu.Unlock()
	if boundAfterFail != "k-old" {
		t.Fatalf("[P1-BE-V24-3] expected PlatformKeys[claude] rolled back to 'k-old' on failure, got %q", boundAfterFail)
	}

	// 2b. 模拟写盘成功 + 清理缓存与过期暂存
	dlCache, err := ensureSafePrivateCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	cachedInstaller := filepath.Join(dlCache, "Verified-Setup.exe")
	_ = os.WriteFile(cachedInstaller, bytes.Repeat([]byte("X"), 4096), 0o600)

	stashDir := profileUndoStashesDir()
	_ = os.MkdirAll(stashDir, 0o700)
	expiredStashFile := filepath.Join(stashDir, "expired-1.json")
	validStashFile := filepath.Join(stashDir, "valid-1.json")
	nowMs := time.Now().UnixMilli()
	expBytes, _ := json.Marshal(profileImportUndoRecord{
		UndoToken:       "expired-1",
		CreatedAtUnixMs: nowMs - 3600_000,
		ExpiresAtUnixMs: nowMs - 10_000,
	})
	valBytes, _ := json.Marshal(profileImportUndoRecord{
		UndoToken:       "valid-1",
		CreatedAtUnixMs: nowMs,
		ExpiresAtUnixMs: nowMs + 600_000,
	})
	_ = os.WriteFile(expiredStashFile, expBytes, 0o600)
	_ = os.WriteFile(validStashFile, valBytes, 0o600)

	RegisterBootstrapPlatformHooks(func(platformID string) error {
		return nil
	}, nil)

	rrApply := httptest.NewRecorder()
	apiTidyApply(rrApply, httptest.NewRequest(http.MethodPost, "/api/tidy/apply", strings.NewReader(`{
		"initWorkspace": true,
		"unifyKeys": true,
		"cleanInstallerCache": true,
		"pruneExpiredStashes": true
	}`)))
	var applyResp struct {
		OK             bool  `json:"ok"`
		ReclaimedBytes int64 `json:"reclaimedBytes"`
	}
	if err := json.Unmarshal(rrApply.Body.Bytes(), &applyResp); err != nil {
		t.Fatal(err)
	}
	if !applyResp.OK || applyResp.ReclaimedBytes < 4096 {
		t.Fatalf("expected tidy apply ok with reclaimed bytes >= 4096, body=%s", rrApply.Body.String())
	}
	setMu.Lock()
	_, stillHasOverride := cfg.PlatformKeys["claude"]
	setMu.Unlock()
	if stillHasOverride {
		t.Fatalf("expected PlatformKeys[claude] cleared after successful unifyKeys")
	}
	if exists(cachedInstaller) || exists(expiredStashFile) {
		t.Fatalf("expected installer cache and expired stash removed")
	}
	if !exists(validStashFile) || !exists(claudeBakPath) || !exists(userChatLogPath) {
		t.Fatalf("valid undo stash, .bak-ohlao backup, and user chat history must remain untouched!")
	}

	// 3. 验证默认非 Mock 钩子下 tidySyncSinglePlatformQuiet("antigravity") 仅写 ag-gateway.txt 绝不调 applyShim
	fakeAGDir := filepath.Join(tmp, "FakeAntigravity")
	fakeAGBin, fakeLS, fakeOrigLS := antigravityLSPaths(fakeAGDir)
	_ = os.MkdirAll(fakeAGBin, 0o755)
	_ = os.WriteFile(filepath.Join(fakeAGDir, "Antigravity.exe"), []byte("MZ"), 0o755)
	_ = os.WriteFile(filepath.Join(fakeAGDir, "antigravity"), []byte("ELF"), 0o755)
	_ = os.WriteFile(fakeLS, []byte("SMALL_OFFICIAL_LS"), 0o755)
	setMu.Lock()
	cfg.InstallDir = fakeAGDir
	setMu.Unlock()

	RegisterBootstrapPlatformHooks(nil, nil)
	ensureDefaultBootstrapHooks()
	if err := tidySyncSinglePlatformQuiet("antigravity"); err != nil {
		t.Fatalf("tidySyncSinglePlatformQuiet(antigravity) failed: %v", err)
	}
	if !exists(filepath.Join(fakeAGBin, "ag-gateway.txt")) {
		t.Fatalf("expected ag-gateway.txt written by tidySyncSinglePlatformQuiet")
	}
	if exists(fakeOrigLS) {
		t.Fatalf("[P1-BE-V24-3B-1] tidySyncSinglePlatformQuiet must NOT invoke applyShim!")
	}
}

func TestBootstrapV270All23CatalogItemsDomainsRooCodeAndUvTools(t *testing.T) {
	tmp := setupBootstrapTestEnv(t)
	installer.BootstrapTargetOS = "windows"
	installer.BootstrapTargetArch = "amd64"
	installer.BootstrapLookPathOverride = func(file string) (string, error) {
		return "", errors.New("not found")
	}
	t.Setenv("ProgramFiles", filepath.Join(tmp, "EmptyPF"))
	t.Setenv("ProgramFiles(x86)", filepath.Join(tmp, "EmptyPF86"))

	emptySrv := httptest.NewServer(http.NotFoundHandler())
	defer emptySrv.Close()
	installer.BootstrapGitHubAPIBaseOverride = emptySrv.URL

	// 1. 校验 init() 注册的全部新增官方 HTTPS 域名同时在 validateOpenTarget 与 validateBootstrapHTTPSURL 放行
	newDomains := []string{
		"https://zed.dev/download",
		"https://www.zed.dev/releases",
		"https://openclaw.ai",
		"https://factory.ai",
		"https://www.factory.ai",
		"https://codebuddy.ai",
		"https://www.codebuddy.ai",
		"https://copilot.tencent.com",
		"https://kimi.com",
		"https://www.kimi.com/code",
		"https://aider.chat/",
		"https://marketplace.visualstudio.com/items?itemName=RooVeterinaryInc.roo-cline",
		"https://open-vsx.org/extension/RooVeterinaryInc/roo-cline",
		"https://code.visualstudio.com/Download",
	}
	for _, u := range newDomains {
		if _, ok := validateOpenTarget(u); !ok {
			t.Fatalf("expected validateOpenTarget(%q) allowed", u)
		}
		if _, err := validateBootstrapHTTPSURL(u); err != nil {
			t.Fatalf("expected validateBootstrapHTTPSURL(%q) allowed, got %v", u, err)
		}
	}

	// 2. 校验 GET /api/bootstrap/catalog 完整返回 24 项（3 chat + 8 desktop + 13 cli，含 DSH NEXT），零 npmjs.com，零夸张文案
	rrCat := httptest.NewRecorder()
	apiBootstrapCatalog(rrCat, httptest.NewRequest(http.MethodGet, "/api/bootstrap/catalog", nil))
	rawCat := rrCat.Body.String()
	if strings.Contains(rawCat, "npmjs.com") {
		t.Fatalf("catalog must NOT contain npmjs.com: %s", rawCat)
	}
	for _, hype := range []string{"王牌", "架构攻坚", "风靡", "超人气", "百万长文本", "天花板", "神器", "新手首选"} {
		if strings.Contains(rawCat, hype) {
			t.Fatalf("catalog must NOT contain exaggerated term %q", hype)
		}
	}
	var catResp struct {
		OK    bool                      `json:"ok"`
		Items []bootstrapAppCatalogItem `json:"items"`
	}
	if err := json.Unmarshal(rrCat.Body.Bytes(), &catResp); err != nil {
		t.Fatal(err)
	}
	if !catResp.OK || len(catResp.Items) != 24 {
		t.Fatalf("expected 24 catalog items, got %d", len(catResp.Items))
	}
	hasDSH := false
	for _, it := range catResp.Items {
		if it.AppID == "dsh" {
			hasDSH = true
			if it.Group != "cli" {
				t.Fatalf("dsh group=%q, want cli", it.Group)
			}
		}
	}
	if !hasDSH {
		t.Fatalf("dsh (DSH NEXT) must appear in bootstrap catalog")
	}

	wantNewApps := map[string]string{
		"codex-desktop": "desktop",
		"codex":         "cli",
		"zed":           "desktop",
		"vscode":        "desktop",
		"roo-code":      "desktop",
		"openclaw":      "cli",
		"droid":         "cli",
		"qwen":          "cli",
		"codebuddy":     "cli",
		"kimi":          "cli",
		"aider":         "cli",
	}
	for _, it := range catResp.Items {
		if wantGrp, ok := wantNewApps[it.AppID]; ok {
			if it.Group != wantGrp {
				t.Fatalf("item %s group=%q, want %q", it.AppID, it.Group, wantGrp)
			}
			delete(wantNewApps, it.AppID)
		}
	}
	if len(wantNewApps) != 0 {
		t.Fatalf("missing expected v2.5.0 catalog items: %+v", wantNewApps)
	}

	// 3. 验证 Roo Code 扩展安装：先测裸机 GuidedOnly，再测存在 VS Code CLI 时自动安装扩展并配通 + tidy/scan 不吞掉 vscode
	dynKey := "sk-" + strings.Repeat("v25k", 7)
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "k-v25", Label: "默认分组", Key: dynKey}}
	cfg.CurrentID = "k-v25"
	cfg.Endpoints = []string{"https://api.ohlaoai.com"}
	setMu.Unlock()

	var configuredMu sync.Mutex
	configuredTargets := map[string]int{}
	RegisterBootstrapPlatformHooks(func(platformID string) error {
		configuredMu.Lock()
		configuredTargets[platformID]++
		configuredMu.Unlock()
		return nil
	}, nil)

	var lastOpenedURL string
	installer.BootstrapOpenURLOverride = func(rawURL string) error {
		lastOpenedURL = rawURL
		return nil
	}

	outRooGuided, err := executeCatalogAppInstall(context.Background(), bootstrapAppCatalogItem{
		AppID:       "roo-code",
		Name:        "Roo Code / Cline",
		OfficialURL: "https://github.com/RooCodeInc/Roo-Code",
	}, func(int, string, string) {})
	if err != nil || !outRooGuided.GuidedOnly || lastOpenedURL != "https://github.com/RooCodeInc/Roo-Code" {
		t.Fatalf("expected GuidedOnly fallback for roo-code without IDE CLI, got %+v err=%v url=%q", outRooGuided, err, lastOpenedURL)
	}

	// 预置本地 VS Code 可执行程序与 code.cmd
	vsDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Microsoft VS Code")
	vsExe := filepath.Join(vsDir, "Code.exe")
	vsCLI := filepath.Join(vsDir, "bin", "code.cmd")
	zedExe := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Zed", "Zed.exe")
	for _, p := range []string{vsExe, vsCLI, zedExe} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("MZ"), 0o755)
	}
	if gotVS := detectBootstrapAppExecutable("vscode"); gotVS != vsExe {
		t.Fatalf("detectBootstrapAppExecutable(vscode) = %q, want %q", gotVS, vsExe)
	}
	if gotZed := detectBootstrapAppExecutable("zed"); gotZed != zedExe {
		t.Fatalf("detectBootstrapAppExecutable(zed) = %q, want %q", gotZed, zedExe)
	}
	// 尚未装扩展时 roo-code 必须为未安装
	if gotRoo := detectBootstrapAppExecutable("roo-code"); gotRoo != "" {
		t.Fatalf("roo-code must NOT report installed before extension exists, got %q", gotRoo)
	}

	// 准备便携 node + npm 与 uv，测试 roo-code 扩展安装、kimi uv 安装及 openclaw npm 安装
	nodeExe := filepath.Join(managedPortableNodeBinDir(), "node.exe")
	npmCmd := filepath.Join(managedPortableNodeBinDir(), "npm.cmd")
	uvExe := filepath.Join(tmp, ".local", "bin", "uv.exe")
	for _, p := range []string{nodeExe, npmCmd, uvExe} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("MZ"), 0o755)
	}

	installer.BootstrapAllowLoopbackHTTPInTest = true
	pingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer pingSrv.Close()
	installer.BootstrapNpmRegistriesOverride = []string{pingSrv.URL}

	var ranCommands []string
	installer.BootstrapCmdRunnerOverride = func(ctx context.Context, name string, args []string, _ []string) (string, error) {
		base := strings.ToLower(filepath.Base(name))
		ranCommands = append(ranCommands, base+" "+strings.Join(args, " "))
		switch base {
		case "code.cmd":
			extDir := filepath.Join(tmp, ".vscode", "extensions", "rooveterinaryinc.roo-cline-3.11.0")
			_ = os.MkdirAll(extDir, 0o755)
			return "Extension installed\n", nil
		case "uv.exe":
			binName := "kimi.exe"
			if strings.Contains(strings.Join(args, " "), "aider-chat") {
				binName = "aider.exe"
			}
			_ = os.WriteFile(filepath.Join(tmp, ".local", "bin", binName), []byte("MZ"), 0o755)
			return "Installed 1 executable\n", nil
		case "node.exe":
			return "v22.14.0\n", nil
		case "npm.cmd":
			if len(args) == 1 && args[0] == "-v" {
				return "10.9.2\n", nil
			}
			for _, pkgSpec := range []struct{ pkg, bin string }{
				{"openclaw", "openclaw.cmd"},
				{"@factory-ai/droid", "droid.cmd"},
				{"@qwen-code/qwen-code", "qwen.cmd"},
				{"@tencent-ai/codebuddy-code", "codebuddy.cmd"},
			} {
				if strings.Contains(strings.Join(args, " "), pkgSpec.pkg) {
					shim := filepath.Join(managedNpmGlobalBinDir(), pkgSpec.bin)
					_ = os.MkdirAll(filepath.Dir(shim), 0o755)
					_ = os.WriteFile(shim, []byte("@echo off\r\n"), 0o755)
				}
			}
			return "added 1 package\n", nil
		default:
			return "", fmt.Errorf("unexpected command %s %v", name, args)
		}
	}

	waitJob := func(appID string) bootstrapInstallJob {
		reqBody, _ := json.Marshal(map[string]any{"appId": appID})
		rr := httptest.NewRecorder()
		apiBootstrapInstall(rr, httptest.NewRequest(http.MethodPost, "/api/bootstrap/install", bytes.NewReader(reqBody)))
		if rr.Code != http.StatusOK {
			t.Fatalf("install %s returned %d: %s", appID, rr.Code, rr.Body.String())
		}
		var start struct {
			Job bootstrapInstallJob `json:"job"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &start)
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			rrJ := httptest.NewRecorder()
			apiBootstrapJobs(rrJ, httptest.NewRequest(http.MethodGet, "/api/bootstrap/jobs", nil))
			var jobsOut struct {
				Jobs []bootstrapInstallJob `json:"jobs"`
			}
			_ = json.Unmarshal(rrJ.Body.Bytes(), &jobsOut)
			for _, j := range jobsOut.Jobs {
				if j.JobID == start.Job.JobID && j.Status != "running" {
					return j
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("job for %s timed out", appID)
		return bootstrapInstallJob{}
	}

	for _, id := range []string{"roo-code", "openclaw", "droid", "qwen", "codebuddy", "kimi", "aider"} {
		done := waitJob(id)
		if done.Status != "succeeded" || done.GuidedOnly || !done.Configured || !done.CanLaunch {
			t.Fatalf("expected %s install + auto-configure + canLaunch to succeed, got %+v", id, done)
		}
	}

	// 核验 tidy/scan 中独立桌面端 vscode 未被 roo-code 路径去重误吞
	rrScan := httptest.NewRecorder()
	apiTidyScan(rrScan, httptest.NewRequest(http.MethodGet, "/api/tidy/scan", nil))
	var scanOut struct {
		Clients []tidyClientInventoryItem `json:"clients"`
	}
	if err := json.Unmarshal(rrScan.Body.Bytes(), &scanOut); err != nil {
		t.Fatal(err)
	}
	foundVSCodeInTidy := false
	for _, cl := range scanOut.Clients {
		if cl.ID == "vscode" && cl.Installed && cl.ExecutablePath == vsExe {
			foundVSCodeInTidy = true
		}
	}
	if !foundVSCodeInTidy {
		t.Fatalf("expected standalone vscode preserved in tidy/scan inventory")
	}

	// 核验桌面端 GUI 路径绝不会误判为同名 CLI（如腾讯 CodeBuddy IDE vs CodeBuddy CLI）
	if !isDesktopGUIPathForCLI("codebuddy", `C:\Users\Demo\AppData\Local\Programs\CodeBuddy\CodeBuddy.exe`) {
		t.Fatalf("expected desktop CodeBuddy.exe path to be filtered from codebuddy CLI")
	}
	if !isDesktopGUIPathForCLI("codebuddy", `/Applications/CodeBuddy.app/Contents/MacOS/CodeBuddy`) {
		t.Fatalf("expected macOS CodeBuddy.app path to be filtered from codebuddy CLI")
	}
}

func TestTidyMultiWorkspaceAndGroupAlign(t *testing.T) {
	resetTestState(t)
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("APPDATA", filepath.Join(tmp, "AppData"))
	t.Setenv("AG_APPDATA", filepath.Join(tmp, "AppData"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, ".config"))
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "LocalAppData"))
	t.Setenv("CODEX_HOME", filepath.Join(tmp, ".codex"))

	ws2 := filepath.Join(tmp, "Work-WS")
	ws3 := filepath.Join(tmp, "Personal-WS")

	// Add 2 extra workspaces
	for _, ws := range []string{ws2, ws3} {
		body, _ := json.Marshal(map[string]any{"action": "add", "path": ws, "initSubdirs": true})
		rr := httptest.NewRecorder()
		apiTidyWorkspace(rr, httptest.NewRequest(http.MethodPost, "/api/tidy/workspace", bytes.NewReader(body)))
		if rr.Code != http.StatusOK {
			t.Fatalf("add workspace %s failed: %d %s", ws, rr.Code, rr.Body.String())
		}
	}

	rrScan := httptest.NewRecorder()
	apiTidyScan(rrScan, httptest.NewRequest(http.MethodGet, "/api/tidy/scan", nil))
	var scanOut struct {
		OK         bool                  `json:"ok"`
		Workspaces []tidyWorkspaceStatus `json:"workspaces"`
	}
	if err := json.Unmarshal(rrScan.Body.Bytes(), &scanOut); err != nil || !scanOut.OK || len(scanOut.Workspaces) != 3 {
		t.Fatalf("expected 3 workspaces in tidy/scan, got err=%v out=%+v", err, scanOut)
	}

	// Promote ws2 to primary
	promBody, _ := json.Marshal(map[string]any{"action": "setPrimary", "path": ws2})
	rrProm := httptest.NewRecorder()
	apiTidyWorkspace(rrProm, httptest.NewRequest(http.MethodPost, "/api/tidy/workspace", bytes.NewReader(promBody)))
	if rrProm.Code != http.StatusOK {
		t.Fatalf("setPrimary failed: %d %s", rrProm.Code, rrProm.Body.String())
	}
	primary, _ := resolveUnifiedWorkspaceDir()
	if !strings.EqualFold(filepath.Clean(primary), filepath.Clean(ws2)) {
		t.Fatalf("expected primary workspace=%s, got %s", ws2, primary)
	}

	// Remove ws3
	remBody, _ := json.Marshal(map[string]any{"action": "remove", "path": ws3})
	rrRem := httptest.NewRecorder()
	apiTidyWorkspace(rrRem, httptest.NewRequest(http.MethodPost, "/api/tidy/workspace", bytes.NewReader(remBody)))
	if rrRem.Code != http.StatusOK {
		t.Fatalf("remove workspace failed: %d %s", rrRem.Code, rrRem.Body.String())
	}
	_, _, remExtras := loadUnifiedWorkspacePrefs()
	if len(remExtras) != 1 {
		t.Fatalf("expected 1 extra workspace remaining, got %+v", remExtras)
	}

	// Test multi-group alignment (alignByGroup=true): Claude gets Anthropic key, Codex gets OpenAI key!
	keyOpenAI := "sk-" + strings.Repeat("o1a2", 7)
	keyAnthro := "sk-" + strings.Repeat("c3d4", 7)
	setMu.Lock()
	cfg.Keys = []keyEntry{
		{ID: "k-openai", Label: "OpenAI 组", GroupPlatform: "openai", Key: keyOpenAI},
		{ID: "k-anthro", Label: "Anthropic 组", GroupPlatform: "anthropic", Key: keyAnthro},
	}
	cfg.CurrentID = "k-openai"
	cfg.PlatformKeys = map[string]string{}
	cfg.Endpoints = []string{"https://api.ohlaoai.com"}
	setMu.Unlock()

	_ = os.MkdirAll(filepath.Join(tmp, ".claude"), 0o700)
	_ = os.MkdirAll(filepath.Join(tmp, ".codex"), 0o700)
	fakeBinDir := filepath.Join(tmp, "fake-tidy-bin")
	_ = os.MkdirAll(fakeBinDir, 0o755)
	for _, tool := range []string{"claude", "codex"} {
		name := tool
		body := "#!/bin/sh\nexit 0\n"
		if runtime.GOOS == "windows" {
			name = tool + ".cmd"
			body = "@echo off\r\nexit /b 0\r\n"
		}
		_ = os.WriteFile(filepath.Join(fakeBinDir, name), []byte(body), 0o755)
	}
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	RegisterBootstrapPlatformHooks(func(platformID string) error { return nil }, nil)
	defer RegisterBootstrapPlatformHooks(nil, nil)

	rrAlign := httptest.NewRecorder()
	apiTidyApply(rrAlign, httptest.NewRequest(http.MethodPost, "/api/tidy/apply", strings.NewReader(`{"initWorkspace":true,"alignByGroup":true}`)))
	if rrAlign.Code != http.StatusOK {
		t.Fatalf("alignByGroup apply failed: %d %s", rrAlign.Code, rrAlign.Body.String())
	}
	setMu.Lock()
	claudeKeyID := cfg.PlatformKeys["claude"]
	codexKeyID := cfg.PlatformKeys["codex"]
	setMu.Unlock()
	if claudeKeyID != "k-anthro" || codexKeyID != "k-openai" {
		t.Fatalf("expected group-aware alignment claude=k-anthro codex=k-openai, got claude=%q codex=%q", claudeKeyID, codexKeyID)
	}
}
