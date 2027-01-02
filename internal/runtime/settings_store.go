package runtime

import (
	"github.com/ohlao/tomodesk/internal/core/clientpaths"
	"encoding/json"
	"fmt"
	"github.com/ohlao/tomodesk/internal/core/billing"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
	"github.com/ohlao/tomodesk/internal/core/textutil"
	"github.com/ohlao/tomodesk/internal/features/selfupdate"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------- 杂项 ----------

func cloneStringMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneSettingsLocked() settings {
	return coresettings.CloneSettings(cfg)
}

func loadSettings() {
	setMu.Lock()
	cfg = settings{}
	settingsFile := filepath.Join(appData(), appName, "settings.json")
	hadSettingsFile := false
	var beforeEndpoint string
	var beforeCustomCount int
	if b, err := os.ReadFile(settingsFile); err == nil {
		hadSettingsFile = true
		json.Unmarshal(b, &cfg)
		beforeEndpoint = strings.TrimSpace(cfg.Endpoint)
		beforeCustomCount = len(cfg.CustomSites)
		var wrap struct {
			KeysEnc string     `json:"keysEnc"`
			Keys    []keyEntry `json:"keys"`
		}
		if json.Unmarshal(b, &wrap) == nil {
			if wrap.KeysEnc != "" {
				if plain, err := unprotect(wrap.KeysEnc); err == nil {
					json.Unmarshal(plain, &cfg.Keys)
				}
			} else if len(wrap.Keys) > 0 {
				cfg.Keys = wrap.Keys
			}
		}
	}
	var hasExternalEndpoints, hasExternalRegisters bool
	if b, err := os.ReadFile(filepath.Join(exeDir(), "agconfig.json")); err == nil {
		var ext struct {
			Endpoints    []string `json:"endpoints"`
			RegisterURLs []string `json:"registerUrls"`
		}
		if json.Unmarshal(b, &ext) == nil {
			hasExternalEndpoints = len(ext.Endpoints) > 0
			hasExternalRegisters = len(ext.RegisterURLs) > 0
		}
		applyConfigDefaultsWithOfficialMerge(&cfg, b, false, false)
	}
	applyConfigDefaultsWithOfficialMerge(&cfg, defaultConfigJSON, !hasExternalEndpoints, !hasExternalRegisters)
	if cfg.Endpoint == "" {
		cfg.Endpoint = defaultEndpoint
	}
	cfg.Endpoint = normalizeGatewayURL(cfg.Endpoint)
	cfg.BestEndpoint = normalizeGatewayURL(cfg.BestEndpoint)
	cfg.PinnedEndpoint = normalizeGatewayURL(cfg.PinnedEndpoint)
	for i, ep := range cfg.Endpoints {
		cfg.Endpoints[i] = normalizeGatewayURL(ep)
	}
	if cfg.Key != "" && len(cfg.Keys) == 0 {
		cfg.Keys = []keyEntry{{ID: "k1", Key: cfg.Key}}
		cfg.CurrentID = "k1"
		cfg.Key = ""
	}
	if cfg.CurrentID == "" && len(cfg.Keys) > 0 {
		cfg.CurrentID = cfg.Keys[0].ID
	}
	if cfg.RegisterURL == "" {
		cfg.RegisterURL = defaultRegisterURL
	}
	clientpaths.SetOverrides(cfg.PlatformConfigDirs)
	needPersistCleaned := hadSettingsFile &&
		(len(cfg.CustomSites) != beforeCustomCount ||
			(beforeEndpoint != "" && !strings.EqualFold(beforeEndpoint, cfg.Endpoint) && isLoopbackNodeURL(beforeEndpoint)))
	setMu.Unlock()
	if needPersistCleaned {
		saveSettings()
	}
}

func isOfficialOhlaoNodeURL(rawURL string) bool {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host == "ohlaoai.com" || strings.HasSuffix(host, ".ohlaoai.com")
}

func isLoopbackNodeURL(rawURL string) bool {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

// isNonRelayUpstreamHost 识别官方模型厂商直连 API 域名。
// 这类地址只应保存在单条 API Key 自身的 baseUrl 中，绝不应进入全局中转站点（CustomSites/Endpoints/RegisterURLs）。
func isNonRelayUpstreamHost(rawURL string) bool {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	switch host {
	case "api.openai.com",
		"api.anthropic.com",
		"generativelanguage.googleapis.com",
		"api.x.ai",
		"api.deepseek.com",
		"api.moonshot.cn",
		"openrouter.ai":
		return true
	default:
		return false
	}
}

func isAllLoopbackURLs(list []string) bool {
	if len(list) == 0 {
		return false
	}
	for _, u := range list {
		if !isLoopbackNodeURL(u) {
			return false
		}
	}
	return true
}

// stripRetiredEndpoints 清洗老版本 settings.json 中已下线的历史节点、误入全局的官方直连域名与残留回环地址：
// 仅保留当前官方内置 ohlaoai.com 节点与用户显式登记的合法自定义中转站点，
// 丢弃所有既非官方又未在 CustomSites 登记的历史旧节点以及残留的 127.0.0.1/localhost 调试地址。
func stripRetiredEndpoints(dst *settings) {
	if dst == nil {
		return
	}
	if isAllLoopbackURLs(dst.Endpoints) && (len(dst.RegisterURLs) == 0 || isAllLoopbackURLs(dst.RegisterURLs)) {
		return
	}
	customSet := map[string]bool{}
	cleanCustom := make([]string, 0, len(dst.CustomSites))
	for _, raw := range customSitesCopyFromSettings(*dst) {
		if isOfficialOhlaoNodeURL(raw) || isLoopbackNodeURL(raw) || isNonRelayUpstreamHost(raw) {
			continue
		}
		k := strings.ToLower(strings.TrimRight(raw, "/"))
		if !customSet[k] {
			customSet[k] = true
			cleanCustom = append(cleanCustom, raw)
		}
	}
	dst.CustomSites = cleanCustom

	isAllowed := func(rawURL string) bool {
		if isOfficialOhlaoNodeURL(rawURL) {
			return true
		}
		if isLoopbackNodeURL(rawURL) || isNonRelayUpstreamHost(rawURL) {
			return false
		}
		k := strings.ToLower(strings.TrimRight(normalizeGatewayURL(rawURL), "/"))
		return k != "" && customSet[k]
	}

	if len(dst.Endpoints) > 0 {
		kept := make([]string, 0, len(dst.Endpoints))
		for _, ep := range dst.Endpoints {
			if isAllowed(ep) {
				kept = append(kept, ep)
			}
		}
		dst.Endpoints = kept
	}
	if len(dst.RegisterURLs) > 0 {
		kept := make([]string, 0, len(dst.RegisterURLs))
		for _, reg := range dst.RegisterURLs {
			if isAllowed(reg) {
				kept = append(kept, reg)
			}
		}
		dst.RegisterURLs = kept
	}
	if dst.Endpoint != "" && !isAllowed(dst.Endpoint) {
		dst.Endpoint = ""
	}
	if dst.RegisterURL != "" && !isAllowed(dst.RegisterURL) {
		dst.RegisterURL = ""
	}
	if dst.BestEndpoint != "" && !isAllowed(dst.BestEndpoint) {
		dst.BestEndpoint = ""
	}
	if dst.BestRegister != "" && !isAllowed(dst.BestRegister) {
		dst.BestRegister = ""
	}
	if dst.PinnedEndpoint != "" && !isAllowed(dst.PinnedEndpoint) {
		dst.PinnedEndpoint = ""
	}
	if dst.PinnedRegister != "" && !isAllowed(dst.PinnedRegister) {
		dst.PinnedRegister = ""
	}
}

func normalizeRegisterCompareKey(u string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(u)), "/")
}

// applyConfigDefaults 用外置或内嵌的默认配置补齐缺失字段，自动清理历史下线节点并保证官方 ohlaoai.com 节点完整存在。
func applyConfigDefaults(raw []byte) {
	applyConfigDefaultsWithOfficialMerge(&cfg, raw, true, true)
}

func applyConfigDefaultsWithOfficialMerge(dst *settings, raw []byte, mergeOfficialEndpoints, mergeOfficialRegisters bool) {
	if len(raw) == 0 || dst == nil {
		return
	}
	var d struct {
		Endpoint     string   `json:"endpoint"`
		RegisterURL  string   `json:"registerUrl"`
		Endpoints    []string `json:"endpoints"`
		RegisterURLs []string `json:"registerUrls"`
		DownloadURL  string   `json:"downloadUrl"`
		FeedURL      string   `json:"feedUrl"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return
	}
	pureLoopback := isAllLoopbackURLs(dst.Endpoints) && (len(dst.RegisterURLs) == 0 || isAllLoopbackURLs(dst.RegisterURLs))
	if (mergeOfficialEndpoints || mergeOfficialRegisters) && !pureLoopback {
		stripRetiredEndpoints(dst)
	}
	if len(dst.Endpoints) == 0 && len(d.Endpoints) > 0 {
		dst.Endpoints = append([]string(nil), d.Endpoints...)
	} else if mergeOfficialEndpoints && !pureLoopback && len(d.Endpoints) > 0 {
		seen := make(map[string]bool, len(dst.Endpoints)+len(d.Endpoints))
		for _, existing := range dst.Endpoints {
			if k := strings.ToLower(normalizeGatewayURL(existing)); k != "" {
				seen[k] = true
			}
		}
		for _, defEP := range d.Endpoints {
			norm := normalizeGatewayURL(defEP)
			k := strings.ToLower(norm)
			if k != "" && !seen[k] {
				seen[k] = true
				dst.Endpoints = append(dst.Endpoints, norm)
			}
		}
	}
	if len(dst.RegisterURLs) == 0 && len(d.RegisterURLs) > 0 {
		dst.RegisterURLs = append([]string(nil), d.RegisterURLs...)
	} else if mergeOfficialRegisters && !pureLoopback && len(d.RegisterURLs) > 0 {
		seen := make(map[string]bool, len(dst.RegisterURLs)+len(d.RegisterURLs))
		for _, existing := range dst.RegisterURLs {
			if k := normalizeRegisterCompareKey(existing); k != "" {
				seen[k] = true
			}
		}
		for _, defReg := range d.RegisterURLs {
			trimmed := strings.TrimSpace(defReg)
			k := normalizeRegisterCompareKey(trimmed)
			if k != "" && !seen[k] {
				seen[k] = true
				dst.RegisterURLs = append(dst.RegisterURLs, trimmed)
			}
		}
	}
	if dst.Endpoint == "" && d.Endpoint != "" {
		dst.Endpoint = d.Endpoint
	}
	if dst.RegisterURL == "" && d.RegisterURL != "" {
		dst.RegisterURL = d.RegisterURL
	}
	if dst.DownloadURL == "" && d.DownloadURL != "" {
		dst.DownloadURL = d.DownloadURL
	}
	if dst.FeedURL == "" && d.FeedURL != "" {
		dst.FeedURL = d.FeedURL
	}
}

// normalizeGatewayURL 剥离旧版配置残留的 /ag 或尾部 /v1，返回干净的中转站基地址。
func normalizeGatewayURL(u string) string {
	return textutil.NormalizeGatewayURL(u)
}

func saveSettings() {
	setMu.Lock()
	c := cloneSettingsLocked()
	setMu.Unlock()
	// keys 单独用 DPAPI 加密后存放，配置文件里绝不降级写入明文 KEY
	var m map[string]any
	rawKeys, _ := json.Marshal(c.Keys)
	plain, _ := json.Marshal(settings{
		Endpoint: c.Endpoint, RegisterURL: c.RegisterURL,
		InstallDir: c.InstallDir, Dashboard: c.Dashboard, ThemeDone: c.ThemeDone,
		DownloadURL: c.DownloadURL, FeedURL: c.FeedURL, LastAGVer: c.LastAGVer,
		Endpoints: c.Endpoints, RegisterURLs: c.RegisterURLs, CustomSites: c.CustomSites,
		PinnedEndpoint: c.PinnedEndpoint, PinnedRegister: c.PinnedRegister,
		BestEndpoint: c.BestEndpoint, BestRegister: c.BestRegister,
		Mode:                   c.Mode,
		PlatformKeys:           c.PlatformKeys,
		PlatformModes:          c.PlatformModes,
		PlatformProtos:         c.PlatformProtos,
		PlatformModels:         c.PlatformModels,
		ClaudeSlots:            c.ClaudeSlots,
		ActivePlatform:         c.ActivePlatform,
		ActiveOfficialAccounts: c.ActiveOfficialAccounts,
	})
	json.Unmarshal(plain, &m)
	enc, err := protect(rawKeys)
	if err != nil {
		emit("DPAPI 加密配置失败，已拒绝写入明文 KEY: "+err.Error(), "err")
		return
	}
	m["keysEnc"] = enc
	m["currentId"] = c.CurrentID
	b, _ := json.MarshalIndent(m, "", "  ")
	_ = atomicWriteFile(filepath.Join(appData(), appName, "settings.json"), b, 0o600)
}

func currentKey() string {
	setMu.Lock()
	defer setMu.Unlock()
	for _, k := range cfg.Keys {
		if k.ID == cfg.CurrentID {
			return k.Key
		}
	}
	if len(cfg.Keys) > 0 {
		return cfg.Keys[0].Key
	}
	return cfg.Key
}

type nodeResult struct {
	URL  string `json:"url"`
	MS   int64  `json:"ms"`
	OK   bool   `json:"ok"`
	Code int    `json:"code"`
}

func activeEndpoint() string {
	setMu.Lock()
	defer setMu.Unlock()
	if cfg.PinnedEndpoint != "" {
		return cfg.PinnedEndpoint
	}
	if cfg.BestEndpoint != "" {
		return cfg.BestEndpoint
	}
	if len(cfg.Endpoints) > 0 {
		return cfg.Endpoints[0]
	}
	return cfg.Endpoint
}

func activeRegister() string {
	setMu.Lock()
	defer setMu.Unlock()
	if cfg.PinnedRegister != "" {
		return cfg.PinnedRegister
	}
	if cfg.BestRegister != "" {
		return cfg.BestRegister
	}
	if len(cfg.RegisterURLs) > 0 {
		return cfg.RegisterURLs[0]
	}
	if cfg.RegisterURL != "" {
		return cfg.RegisterURL
	}
	return defaultRegisterURL
}

// probeAll 对通用站点执行可达性探测。
func probeAll(urls []string) []nodeResult {
	return probeNodes(urls, false)
}

// probeNodes 并发探测节点延迟；网关模式校验 /v1/models 返回 JSON（200 或 401 API_KEY_REQUIRED）。
func probeNodes(urls []string, isGateway bool) []nodeResult {
	out := make([]nodeResult, len(urls))
	var wg sync.WaitGroup
	for i, u := range urls {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			cli := &http.Client{Timeout: 2500 * time.Millisecond}
			best := int64(1 << 62)
			ok := false
			code := 0
			target := strings.TrimRight(u, "/") + "/"
			if isGateway {
				target = strings.TrimRight(u, "/") + "/v1/models"
			}
			for attempt := 0; attempt < 2; attempt++ {
				start := time.Now()
				resp, err := cli.Get(target)
				ms := time.Since(start).Milliseconds()
				if err != nil {
					continue
				}
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
				resp.Body.Close()
				code = resp.StatusCode
				pass := code >= 200 && code < 400
				if isGateway {
					trimmed := strings.TrimSpace(string(body))
					pass = (code == 200 || code == 401) && (strings.HasPrefix(trimmed, "{") || strings.Contains(trimmed, "API_KEY_REQUIRED") || strings.Contains(trimmed, `"data"`))
				}
				if pass {
					ok = true
					if ms < best {
						best = ms
					}
				}
			}
			if !ok {
				best = 0
			}
			out[i] = nodeResult{URL: u, MS: best, OK: ok, Code: code}
		}(i, u)
	}
	wg.Wait()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].OK != out[j].OK {
			return out[i].OK
		}
		return out[i].MS < out[j].MS
	})
	return out
}

func refreshNodes() {
	lastProbeMu.Lock()
	if time.Since(lastProbeAt) < 10*time.Minute && lastProbeAt.Unix() > 0 {
		lastProbeMu.Unlock()
		return
	}
	lastProbeAt = time.Now()
	lastProbeMu.Unlock()

	setMu.Lock()
	eps := append([]string{}, cfg.Endpoints...)
	regs := append([]string{}, cfg.RegisterURLs...)
	setMu.Unlock()

	if len(eps) > 0 {
		res := probeNodes(eps, true)
		best, bestMS := "", int64(1<<62)
		for _, r := range res {
			if r.OK && r.MS < bestMS {
				best, bestMS = r.URL, r.MS
			}
		}
		if best != "" {
			setMu.Lock()
			cfg.BestEndpoint = best
			setMu.Unlock()
			emit(fmt.Sprintf("通道节点：%s（%dms）", best, bestMS), "ok")
		} else {
			emit("通道节点探测全部失败，沿用上一个", "err")
		}
	}
	if len(regs) > 0 {
		res := probeNodes(regs, false)
		best, bestMS := "", int64(1<<62)
		for _, r := range res {
			if r.OK && r.MS < bestMS {
				best, bestMS = r.URL, r.MS
			}
		}
		if best != "" {
			setMu.Lock()
			cfg.BestRegister = best
			setMu.Unlock()
			emit(fmt.Sprintf("注册节点：%s（%dms）", best, bestMS), "ok")
		}
	}
	saveSettings()
}

func apiProbe(w http.ResponseWriter, r *http.Request) {
	setMu.Lock()
	eps := append([]string{}, cfg.Endpoints...)
	regs := append([]string{}, cfg.RegisterURLs...)
	setMu.Unlock()
	type resp struct {
		Endpoints []nodeResult `json:"endpoints"`
		Registers []nodeResult `json:"registers"`
	}
	out := resp{probeNodes(eps, true), probeNodes(regs, false)}
	pick := func(list []nodeResult) string {
		best, bestMS := "", int64(1<<62)
		for _, n := range list {
			if n.OK && n.MS < bestMS {
				best, bestMS = n.URL, n.MS
			}
		}
		return best
	}
	if b := pick(out.Endpoints); b != "" {
		setMu.Lock()
		cfg.BestEndpoint = b
		setMu.Unlock()
	}
	if b := pick(out.Registers); b != "" {
		setMu.Lock()
		cfg.BestRegister = b
		setMu.Unlock()
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(out)
	saveSettings()
}

type billingSummary = billing.Summary

func fetchKeyBilling(ep, key string) billingSummary {
	return billing.FetchKeyBilling(ep, key)
}

func apiBilling(w http.ResponseWriter, r *http.Request) {
	ep, k := billingTarget(r)
	res := fetchKeyBilling(ep, k)
	recordPassiveBillingSnapshot(r, ep, res)
	if kid := strings.TrimSpace(r.URL.Query().Get("keyId")); kid != "" && res.OK {
		saveCachedBillingEntry(kid, res)
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(res)
}

func apiPin(w http.ResponseWriter, r *http.Request) {
	var body struct{ URL, Kind string }
	json.NewDecoder(r.Body).Decode(&body)
	target := strings.TrimSpace(body.URL)
	setMu.Lock()
	if body.Kind == "register" {
		wantKey := normalizeRegisterCompareKey(target)
		canonical := ""
		allowed := wantKey == ""
		if !allowed && wantKey == normalizeRegisterCompareKey(cfg.RegisterURL) {
			allowed = true
			canonical = cfg.RegisterURL
		}
		if !allowed {
			for _, u := range cfg.RegisterURLs {
				if wantKey == normalizeRegisterCompareKey(u) {
					allowed = true
					canonical = u
					break
				}
			}
		}
		if !allowed {
			setMu.Unlock()
			http.Error(w, "url not in register whitelist", http.StatusBadRequest)
			return
		}
		cfg.PinnedRegister = canonical
	} else {
		norm := normalizeGatewayURL(target)
		allowed := norm == ""
		if !allowed {
			for _, u := range cfg.Endpoints {
				if norm == normalizeGatewayURL(u) {
					allowed = true
					break
				}
			}
		}
		if !allowed {
			setMu.Unlock()
			http.Error(w, "url not in endpoint whitelist", http.StatusBadRequest)
			return
		}
		cfg.PinnedEndpoint = norm
	}
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func maskKey(k string) string {
	return textutil.MaskKey(k)
}

func managedNodePath() string {
	if d := strings.TrimSpace(os.Getenv("AG_NODE_DIR")); d != "" {
		return filepath.Join(d, nodeBinName())
	}
	return filepath.Join(appData(), appName, "node", nodeBinName())
}

func findNode() string {
	if p := managedNodePath(); exists(p) {
		return p
	}
	if p := filepath.Join(exeDir(), "node", nodeBinName()); exists(p) {
		return p
	}
	if p, err := exec.LookPath(nodeBinName()); err == nil {
		return p
	}
	if p, err := exec.LookPath("node"); err == nil {
		return p
	}
	for _, cand := range extraNodeCandidates() {
		if exists(cand) {
			return cand
		}
	}
	return ""
}

func readFileString(p string) string { return fsutil.ReadFileString(p) }

func openLog() {
	os.MkdirAll(filepath.Join(appData(), appName), 0o700)
	rotateLogIfLarge(logPath(), appLogMaxBytes)
	if f, err := os.OpenFile(logPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		logFile = f
	}
}

func logPath() string { return filepath.Join(appData(), appName, "app.log") }

func homeDir() string { h, _ := os.UserHomeDir(); return h }

func exeDir() string { p, _ := os.Executable(); return filepath.Dir(p) }

func exists(p string) bool { return fsutil.Exists(p) }

func fileSize(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return -1
}

func writeBytes(p string, b []byte) error {
	os.MkdirAll(filepath.Dir(p), 0o755)
	return os.WriteFile(p, b, 0o644)
}

func atomicWriteFile(p string, b []byte, perm os.FileMode) error {
	return fsutil.AtomicWriteFile(p, b, perm)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// ---------- 客户端在线自动更新与 SHA-256 校验自升级（委托 internal/features/selfupdate） ----------

type assistantAssetSpec = selfupdate.AssetSpec

type assistantUpdateManifest = selfupdate.Manifest

var selfUpdateMgr = selfupdate.NewManager(selfupdate.Config{
	CurrentVersion: func() string { return version },
	UpdateURL:      func() string { return defaultAssistantUpdateURL },
	HomeURL:        func() string { return defaultHomeURL },
	CLIBinaryName:  func() string { return cliBinaryName },
	EmitLog:        emit,
	EmitDone:       emitDone,
	BeforeRelaunch: func() {
		if localProxySvc != nil {
			_ = localProxySvc.Stop()
		}
		stopInsightsWorker()
		stopGlobalHotkey()
		stopSystemTray()
		stopPetOverlayProcess()
		cleanupRuntimeInstance()
		releaseActiveSingleInstanceLock()
	},
})

func cleanupOldSelfUpgradeBinary() { selfupdate.CleanupOldSelfUpgradeBinary() }

func compareSemverSimple(cur, remote string) int { return selfupdate.CompareSemverSimple(cur, remote) }

func resolveProtocolTargetExe(exe string) string { return selfupdate.ResolveProtocolTargetExe(exe) }

func platformAssetKeyForExe(exePath string) (string, bool) {
	return selfupdate.PlatformAssetKeyForExe(exePath)
}

func startBackgroundAutoSyncUpgradeLoop() { selfUpdateMgr.StartBackgroundLoop() }

func apiPlatformConfigDir(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Platform string `json:"platform"`
		Action   string `json:"action"` // "pick" | "set" | "reset"
		Dir      string `json:"dir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求参数格式错误"})
		return
	}
	pid := strings.ToLower(strings.TrimSpace(req.Platform))
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if pid == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少平台 ID"})
		return
	}

	if action == "reset" {
		setMu.Lock()
		if pid == "antigravity" {
			cfg.InstallDir = ""
		}
		if cfg.PlatformConfigDirs != nil {
			delete(cfg.PlatformConfigDirs, pid)
		}
		clientpaths.SetOverrides(cfg.PlatformConfigDirs)
		setMu.Unlock()
		saveSettings()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "mode": "auto", "dir": ""})
		return
	}

	chosen := strings.TrimSpace(req.Dir)
	if action == "pick" {
		chosen = strings.TrimSpace(pickDirectoryDialog())
		if chosen == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "cancelled": true})
			return
		}
	}
	if chosen == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "目录不能为空"})
		return
	}
	st, err := os.Stat(chosen)
	if err != nil || !st.IsDir() {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "所选路径不存在或不是有效目录：" + chosen})
		return
	}

	setMu.Lock()
	if pid == "antigravity" {
		cfg.InstallDir = chosen
	} else {
		if cfg.PlatformConfigDirs == nil {
			cfg.PlatformConfigDirs = map[string]string{}
		}
		cfg.PlatformConfigDirs[pid] = chosen
	}
	clientpaths.SetOverrides(cfg.PlatformConfigDirs)
	setMu.Unlock()
	saveSettings()
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "mode": "manual", "dir": chosen})
}

func apiAppUpdateCheck(w http.ResponseWriter, r *http.Request) { selfUpdateMgr.HandleUpdateCheck(w, r) }

func apiAppSelfUpgrade(w http.ResponseWriter, r *http.Request) { selfUpdateMgr.HandleSelfUpgrade(w, r) }

func apiAppStageTauriUpgrade(w http.ResponseWriter, r *http.Request) {
	selfUpdateMgr.HandleStageTauriUpgrade(w, r)
}
