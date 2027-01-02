package runtime

import (
	"encoding/json"
	"fmt"
	"github.com/ohlao/tomodesk/internal/core/security"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
	"github.com/ohlao/tomodesk/internal/core/textutil"
	"github.com/ohlao/tomodesk/internal/features/platforms"
	"io"
	"net/http"
	neturl "net/url"
	"runtime"
	"strings"
	"sync"
	"time"
)

type cachedRuntimeEnvProbe struct {
	dir        string
	nodeVer    string
	nodeOk     bool
	agVer      string
	protoReg   bool
	at         time.Time
}

var (
	runtimeEnvProbeMu sync.RWMutex
	runtimeEnvProbe   cachedRuntimeEnvProbe
)

const runtimeEnvProbeTTL = 45 * time.Second

func invalidateRuntimeEnvProbeCache() {
	runtimeEnvProbeMu.Lock()
	runtimeEnvProbe = cachedRuntimeEnvProbe{}
	runtimeEnvProbeMu.Unlock()
	platforms.InvalidatePlatformProbeCache()
}

func probeRuntimeEnvCached(dir string) (nodeVer string, nodeOk bool, agVer string, protoReg bool) {
	if !textutil.IsRunningUnderGoTest() {
		runtimeEnvProbeMu.RLock()
		if !runtimeEnvProbe.at.IsZero() && runtimeEnvProbe.dir == dir && time.Since(runtimeEnvProbe.at) < runtimeEnvProbeTTL {
			nv, nok, av, pr := runtimeEnvProbe.nodeVer, runtimeEnvProbe.nodeOk, runtimeEnvProbe.agVer, runtimeEnvProbe.protoReg
			runtimeEnvProbeMu.RUnlock()
			return nv, nok, av, pr
		}
		runtimeEnvProbeMu.RUnlock()
	}
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		_, nodeVer, nodeOk = checkNode22()
	}()
	go func() {
		defer wg.Done()
		agVer = agVersion(dir)
	}()
	go func() {
		defer wg.Done()
		protoReg = isDeepLinkProtocolRegistered()
	}()
	wg.Wait()
	if !textutil.IsRunningUnderGoTest() {
		runtimeEnvProbeMu.Lock()
		runtimeEnvProbe = cachedRuntimeEnvProbe{
			dir:      dir,
			nodeVer:  nodeVer,
			nodeOk:   nodeOk,
			agVer:    agVer,
			protoReg: protoReg,
			at:       time.Now(),
		}
		runtimeEnvProbeMu.Unlock()
	}
	return nodeVer, nodeOk, agVer, protoReg
}

// ---------- API ----------

func inferKeyOwnerPlatform(c settings, k keyEntry) string {
	if op := strings.ToLower(strings.TrimSpace(k.OwnerPlatform)); op != "" {
		return op
	}
	// 1. If explicitly bound to a client via PlatformKeys, attribute it to that client.
	if len(c.PlatformKeys) > 0 && strings.TrimSpace(k.ID) != "" {
		// Deterministic preference order if ever referenced in legacy settings.
		for _, meta := range platformRegistry {
			if strings.TrimSpace(c.PlatformKeys[meta.ID]) == k.ID {
				return meta.ID
			}
		}
		for pid, boundID := range c.PlatformKeys {
			if strings.TrimSpace(boundID) == k.ID && strings.TrimSpace(pid) != "" {
				return strings.ToLower(strings.TrimSpace(pid))
			}
		}
	}
	// 2. Fallback inference for legacy keys created before ownerPlatform existed.
	proto := strings.ToLower(strings.TrimSpace(k.Protocol))
	gp := normalizeSub2APIGroupPlatform(k.GroupPlatform)
	switch {
	case proto == "responses":
		return "codex"
	case proto == "anthropic" || gp == "anthropic" || len(k.ClaudeSlots) > 0:
		return "claude"
	case proto == "gemini" || gp == "gemini":
		return "gemini"
	case gp == "antigravity":
		return "antigravity"
	case gp == "openai":
		return "codex"
	default:
		return ""
	}
}

func apiState(w http.ResponseWriter, r *http.Request) {
	setMu.Lock()
	c := cloneSettingsLocked()
	setMu.Unlock()
	dir := resolveDir()
	type kv struct {
		ID                string            `json:"id"`
		Mask              string            `json:"mask"`
		Label             string            `json:"label"`
		OwnerPlatform     string            `json:"ownerPlatform,omitempty"`
		GroupPlatform     string            `json:"groupPlatform,omitempty"`
		GroupName         string            `json:"groupName,omitempty"`
		BaseURL           string            `json:"baseUrl,omitempty"`
		Model             string            `json:"model,omitempty"`
		Protocol          string            `json:"protocol,omitempty"`
		ClaudeSlots       map[string]string `json:"claudeSlots,omitempty"`
		Note              string            `json:"note,omitempty"`
		NominalMultiplier float64           `json:"nominalMultiplier,omitempty"`
		QuotaCNYRate      float64           `json:"quotaCnyRate,omitempty"`
	}
	list := make([]kv, 0, len(c.Keys))
	for _, k := range c.Keys {
		list = append(list, kv{
			ID:                k.ID,
			Mask:              maskKey(k.Key),
			Label:             k.Label,
			OwnerPlatform:     inferKeyOwnerPlatform(c, k),
			GroupPlatform:     normalizeSub2APIGroupPlatform(k.GroupPlatform),
			GroupName:         strings.TrimSpace(k.GroupName),
			BaseURL:           strings.TrimSpace(k.BaseURL),
			Model:             strings.TrimSpace(k.Model),
			Protocol:          strings.TrimSpace(k.Protocol),
			ClaudeSlots:       cloneClaudeSlots(k.ClaudeSlots),
			Note:              strings.TrimSpace(k.Note),
			NominalMultiplier: k.NominalMultiplier,
			QuotaCNYRate:      k.QuotaCNYRate,
		})
	}
	var (
		nodeVer       string
		nodeOk        bool
		agVer         string
		protoReg      bool
		officialAccts []officialAccountPublicView
		officialLive  map[string]officialLiveStatus
		addonsSnap    any
		pluginsSnap   any
		skillsSnap    any
		platSnap      any
	)
	var stateWG sync.WaitGroup
	stateWG.Add(4)
	go func() {
		defer stateWG.Done()
		nodeVer, nodeOk, agVer, protoReg = probeRuntimeEnvCached(dir)
	}()
	go func() {
		defer stateWG.Done()
		officialAccts, officialLive = collectOfficialAccountsPublicState()
	}()
	go func() {
		defer stateWG.Done()
		addonsSnap = addonsState()
		pluginsSnap = collectLocalClientPlugins()
		skillsSnap = collectCustomSkillsState()
	}()
	go func() {
		defer stateWG.Done()
		platSnap = collectPlatformsState()
	}()
	stateWG.Wait()

	w.Header().Set("content-type", "application/json")
	resp := map[string]any{
		"installed":             dir != "",
		"installDir":            dir,
		"theme":                 themeInstalled(),
		"themeVersion":          themeInstalledVersion(),
		"bundledThemeVersion":   themeBundledVersion(),
		"agyFast":               agyFastInstalled(),
		"agyFastVersion":        agyFastVersion(),
		"bundledAgyFastVersion": agyFastBundledVersion(),
		"addons":                addonsSnap,
		"clientPlugins":         pluginsSnap,
		"customSkills":          skillsSnap,
		"nodeOk":                nodeOk,
		"nodeVer":               nodeVer,
		"downloadUrl":           c.DownloadURL,
		"downloadLabel": func() string {
			u := strings.TrimSpace(c.DownloadURL)
			if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
				return "自定义镜像直链"
			}
			return "官网下载（需自行安装）"
		}(),
		"agVersion":            agVer,
		"agNativeChinese":      agSupportsNativeChinese(agVer),
		"auto":                 c.InstallDir == "",
		"version":              version,
		"os":                   runtime.GOOS,
		"protocolRegistered":   protoReg,
		"pendingConnect":       getPendingConnect(),
		"pendingProfileImport": getPendingProfileImportURI(),
		"keys":                 list,
		"currentId":            c.CurrentID,
		"keyMask":              maskKey(currentKey()),
		"registerUrl":          activeRegister(),
		"endpoint":             activeEndpoint(),
		"bestEndpoint":         activeEndpoint(),
		"bestRegister":         activeRegister(),
		"endpoints":            c.Endpoints,
		"registerUrls":         c.RegisterURLs,
		"customSites":          customSitesCopyFromSettings(c),
		"allowedSites":         allowedAccountSitesCopy(),
		"officialSites":        officialAccountSitesCopy(),
		"workshopUrl":          activeWorkshopOrigin(),
		"customWorkshopUrl":    c.CustomWorkshopURL,
		"hideSponsor":          c.HideSponsor,
		"brand":                editionBrandMap(),
		"accountGroups":        cachedAccountGroupsSnapshot(),
		"officialAccounts":     officialAccts,
		"officialLive":         officialLive,
		"platformOrder":        append([]string{}, c.PlatformOrder...),
		"pinnedEndpoint":       c.PinnedEndpoint,
		"pinnedRegister":       c.PinnedRegister,
		"mode":                 activeMode(),
		"platforms":            platSnap,
	}
	setMu.Lock()
	ap := strings.TrimSpace(cfg.ActivePlatform)
	setMu.Unlock()
	if ap == "" {
		ap = "antigravity"
	}
	resp["activePlatform"] = ap
	json.NewEncoder(w).Encode(resp)
}

func activeMode() string {
	setMu.Lock()
	m := strings.TrimSpace(cfg.Mode)
	setMu.Unlock()
	if strings.EqualFold(m, "official") {
		return "official"
	}
	return "gateway"
}

func apiMode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode string `json:"mode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	next := "gateway"
	if strings.EqualFold(strings.TrimSpace(body.Mode), "official") {
		next = "official"
	}
	setMu.Lock()
	cfg.Mode = next
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "mode": next})
}

func apiSave(w http.ResponseWriter, r *http.Request) {
	var body struct{ Key, InstallDir string }
	json.NewDecoder(r.Body).Decode(&body)
	if dir := strings.TrimSpace(body.InstallDir); dir != "" && !isInstallDir(dir) {
		http.Error(w, "invalid installDir", http.StatusBadRequest)
		return
	}
	setMu.Lock()
	if strings.TrimSpace(body.Key) != "" {
		cfg.Key = strings.TrimSpace(body.Key)
	}
	if strings.TrimSpace(body.InstallDir) != "" {
		cfg.InstallDir = strings.TrimSpace(body.InstallDir)
	}
	mask := maskKey(cfg.Key)
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "keyMask": mask})
}

func apiKeyAdd(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var body struct {
		Key               string            `json:"key"`
		Label             string            `json:"label"`
		OwnerPlatform     string            `json:"ownerPlatform"`
		GroupPlatform     string            `json:"groupPlatform"`
		GroupName         string            `json:"groupName"`
		BaseURL           string            `json:"baseUrl"`
		Model             string            `json:"model"`
		Protocol          string            `json:"protocol"`
		ClaudeSlots       map[string]string `json:"claudeSlots"`
		Note              string            `json:"note"`
		BindPlatform      string            `json:"bindPlatform"`
		NominalMultiplier float64           `json:"nominalMultiplier"`
		QuotaCNYRate      float64           `json:"quotaCnyRate"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&body) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	key := strings.TrimSpace(body.Key)
	if key == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "API Key 不能为空"})
		return
	}
	baseURL, err := normalizeKeyEntryBaseURL(body.BaseURL)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	id := fmt.Sprintf("k%d", time.Now().UnixNano())
	gp := normalizeSub2APIGroupPlatform(body.GroupPlatform)
	gn := strings.TrimSpace(body.GroupName)
	proto := ""
	if strings.TrimSpace(body.Protocol) != "" {
		proto = normalizePlatformProto(body.Protocol)
	}
	ownerPlat := strings.ToLower(strings.TrimSpace(body.OwnerPlatform))
	if ownerPlat == "" {
		ownerPlat = strings.ToLower(strings.TrimSpace(body.BindPlatform))
	}
	entry := keyEntry{
		ID:                id,
		Key:               key,
		Label:             strings.TrimSpace(body.Label),
		OwnerPlatform:     ownerPlat,
		GroupPlatform:     gp,
		GroupName:         gn,
		BaseURL:           baseURL,
		Model:             strings.TrimSpace(body.Model),
		Protocol:          proto,
		ClaudeSlots:       cloneClaudeSlots(body.ClaudeSlots),
		Note:              strings.TrimSpace(body.Note),
		NominalMultiplier: body.NominalMultiplier,
		QuotaCNYRate:      body.QuotaCNYRate,
	}
	setMu.Lock()
	cfg.Keys = append(cfg.Keys, entry)
	cfg.CurrentID = id
	cfg.Key = ""
	if baseURL != "" {
		cfg.CustomSites = appendUniqueFoldURL(cfg.CustomSites, baseURL)
		cfg.Endpoints = appendUniqueFoldURL(cfg.Endpoints, baseURL)
		cfg.RegisterURLs = appendUniqueFoldURL(cfg.RegisterURLs, baseURL)
	}
	if bp := strings.TrimSpace(body.BindPlatform); bp != "" {
		if meta, ok := findPlatformMeta(bp); ok {
			if cfg.PlatformKeys == nil {
				cfg.PlatformKeys = map[string]string{}
			}
			cfg.PlatformKeys[meta.ID] = id
			syncKeyEntryToPlatformLocked(meta.ID, entry)
		}
	}
	if fps := coresettings.KeyExternalFingerprints(entry.Key, entry.BaseURL); len(fps) > 0 {
		cfg.DismissedExternalAccounts = coresettings.RemoveDismissedExternal(cfg.DismissedExternalAccounts, fps...)
	}
	setMu.Unlock()
	saveSettings()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":                true,
		"id":                entry.ID,
		"label":             entry.Label,
		"mask":              maskKey(entry.Key),
		"ownerPlatform":     entry.OwnerPlatform,
		"groupPlatform":     entry.GroupPlatform,
		"groupName":         entry.GroupName,
		"baseUrl":           entry.BaseURL,
		"model":             entry.Model,
		"protocol":          entry.Protocol,
		"claudeSlots":       entry.ClaudeSlots,
		"note":              entry.Note,
		"nominalMultiplier": entry.NominalMultiplier,
		"quotaCnyRate":      entry.QuotaCNYRate,
	})
}

func apiKeyUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var body struct {
		ID                string             `json:"id"`
		Key               *string            `json:"key"`
		Label             *string            `json:"label"`
		OwnerPlatform     *string            `json:"ownerPlatform"`
		GroupPlatform     *string            `json:"groupPlatform"`
		GroupName         *string            `json:"groupName"`
		BaseURL           *string            `json:"baseUrl"`
		Model             *string            `json:"model"`
		Protocol          *string            `json:"protocol"`
		ClaudeSlots       *map[string]string `json:"claudeSlots"`
		Note              *string            `json:"note"`
		NominalMultiplier *float64           `json:"nominalMultiplier"`
		QuotaCNYRate      *float64           `json:"quotaCnyRate"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&body) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	id := strings.TrimSpace(body.ID)
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少 KEY ID"})
		return
	}
	var parsedBaseURL string
	if body.BaseURL != nil {
		var err error
		parsedBaseURL, err = normalizeKeyEntryBaseURL(*body.BaseURL)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
	}
	setMu.Lock()
	foundIdx := -1
	for i := range cfg.Keys {
		if cfg.Keys[i].ID == id {
			foundIdx = i
			break
		}
	}
	if foundIdx < 0 {
		setMu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应的本地 KEY"})
		return
	}
	if body.Key != nil && strings.TrimSpace(*body.Key) != "" {
		cfg.Keys[foundIdx].Key = strings.TrimSpace(*body.Key)
	}
	if body.Label != nil {
		cfg.Keys[foundIdx].Label = strings.TrimSpace(*body.Label)
	}
	if body.OwnerPlatform != nil {
		cfg.Keys[foundIdx].OwnerPlatform = strings.ToLower(strings.TrimSpace(*body.OwnerPlatform))
	}
	if body.GroupPlatform != nil {
		cfg.Keys[foundIdx].GroupPlatform = normalizeSub2APIGroupPlatform(*body.GroupPlatform)
	}
	if body.GroupName != nil {
		cfg.Keys[foundIdx].GroupName = strings.TrimSpace(*body.GroupName)
	}
	if body.BaseURL != nil {
		cfg.Keys[foundIdx].BaseURL = parsedBaseURL
		if parsedBaseURL != "" {
			cfg.CustomSites = appendUniqueFoldURL(cfg.CustomSites, parsedBaseURL)
			cfg.Endpoints = appendUniqueFoldURL(cfg.Endpoints, parsedBaseURL)
			cfg.RegisterURLs = appendUniqueFoldURL(cfg.RegisterURLs, parsedBaseURL)
		}
	}
	if body.Model != nil {
		cfg.Keys[foundIdx].Model = strings.TrimSpace(*body.Model)
	}
	if body.Protocol != nil {
		if strings.TrimSpace(*body.Protocol) == "" {
			cfg.Keys[foundIdx].Protocol = ""
		} else {
			cfg.Keys[foundIdx].Protocol = normalizePlatformProto(*body.Protocol)
		}
	}
	if body.ClaudeSlots != nil {
		cfg.Keys[foundIdx].ClaudeSlots = cloneClaudeSlots(*body.ClaudeSlots)
	}
	if body.Note != nil {
		cfg.Keys[foundIdx].Note = strings.TrimSpace(*body.Note)
	}
	if body.NominalMultiplier != nil {
		v := *body.NominalMultiplier
		if v < 0 {
			v = 0
		}
		cfg.Keys[foundIdx].NominalMultiplier = v
	}
	if body.QuotaCNYRate != nil {
		v := *body.QuotaCNYRate
		if v < 0 {
			v = 0
		}
		cfg.Keys[foundIdx].QuotaCNYRate = v
	}
	updated := cfg.Keys[foundIdx]
	for pid, boundID := range cfg.PlatformKeys {
		if boundID == updated.ID {
			if body.Model != nil {
				if cfg.PlatformModels == nil {
					cfg.PlatformModels = map[string]string{}
				}
				if updated.Model == "" {
					delete(cfg.PlatformModels, pid)
				} else {
					cfg.PlatformModels[pid] = updated.Model
				}
			}
			if body.Protocol != nil && updated.Protocol != "" {
				if meta, ok := findPlatformMeta(pid); ok && meta.SupportsProto {
					if cfg.PlatformProtos == nil {
						cfg.PlatformProtos = map[string]string{}
					}
					cfg.PlatformProtos[pid] = updated.Protocol
				}
			}
			if body.ClaudeSlots != nil && pid == "claude" {
				cfg.ClaudeSlots = cloneClaudeSlots(updated.ClaudeSlots)
			}
		}
	}
	setMu.Unlock()
	saveSettings()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":                true,
		"id":                updated.ID,
		"label":             updated.Label,
		"mask":              maskKey(updated.Key),
		"ownerPlatform":     updated.OwnerPlatform,
		"groupPlatform":     updated.GroupPlatform,
		"groupName":         updated.GroupName,
		"baseUrl":           updated.BaseURL,
		"model":             updated.Model,
		"protocol":          updated.Protocol,
		"claudeSlots":       updated.ClaudeSlots,
		"note":              updated.Note,
		"nominalMultiplier": updated.NominalMultiplier,
		"quotaCnyRate":      updated.QuotaCNYRate,
	})
}

func apiKeySelect(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	json.NewDecoder(r.Body).Decode(&body)
	setMu.Lock()
	for _, k := range cfg.Keys {
		if k.ID == body.ID {
			cfg.CurrentID = body.ID
			break
		}
	}
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func apiKeyDelete(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	json.NewDecoder(r.Body).Decode(&body)
	setMu.Lock()
	var removedKey *coresettings.KeyEntry
	out := cfg.Keys[:0]
	for _, k := range cfg.Keys {
		if k.ID == body.ID {
			cp := k
			removedKey = &cp
			continue
		}
		out = append(out, k)
	}
	cfg.Keys = out
	if removedKey != nil {
		if fps := coresettings.KeyExternalFingerprints(removedKey.Key, removedKey.BaseURL); len(fps) > 0 {
			cfg.DismissedExternalAccounts = coresettings.AppendDismissedExternal(cfg.DismissedExternalAccounts, fps...)
		}
	}
	if cfg.CurrentID == body.ID {
		cfg.CurrentID = ""
		if len(cfg.Keys) > 0 {
			cfg.CurrentID = cfg.Keys[0].ID
		}
	}
	for pid, kid := range cfg.PlatformKeys {
		if kid == body.ID {
			delete(cfg.PlatformKeys, pid)
		}
	}
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func apiRedetect(w http.ResponseWriter, r *http.Request) {
	invalidateRuntimeEnvProbeCache()
	setMu.Lock()
	cfg.InstallDir = ""
	setMu.Unlock()
	saveSettings()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"installDir": resolveDir()})
}

func apiPickDir(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"dir": pickDirectoryDialog()})
}

func apiSimple(fn func()) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true})
		go func() {
			defer emitDone()
			fn()
		}()
	}
}

func apiEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no flush", 500)
		return
	}
	ch := make(chan string, 128)
	logMu.Lock()
	subs[ch] = true
	logMu.Unlock()
	defer func() {
		logMu.Lock()
		delete(subs, ch)
		logMu.Unlock()
	}()
	w.Header().Set("content-type", "text/event-stream")
	w.Header().Set("cache-control", "no-cache")
	w.WriteHeader(200)
	for {
		select {
		case msg := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", msg)
			fl.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func redactSecrets(s string) string {
	return textutil.RedactSecrets(s)
}

var allowedOpenHTTPSHosts = map[string]bool{
	"ohlaoai.com":                          true,
	"cn.ohlaoai.com":                       true,
	"api.ohlaoai.com":                      true,
	"craft.ohlaoai.com":                    true,
	"nisoogo.cv":                           true,
	"www.nisoogo.cv":                       true,
	"craft.nisoogo.cv":                     true,
	"claude.ai":                            true,
	"www.claude.ai":                        true,
	"claude.com":                           true,
	"www.claude.com":                       true,
	"anthropic.com":                        true,
	"www.anthropic.com":                    true,
	"docs.anthropic.com":                   true,
	"openai.com":                           true,
	"www.openai.com":                       true,
	"platform.openai.com":                  true,
	"opencode.ai":                          true,
	"www.opencode.ai":                      true,
	"antigravity.google":                   true,
	"cursor.com":                           true,
	"www.cursor.com":                       true,
	"downloads.cursor.com":                 true,
	"cherry-ai.com":                        true,
	"www.cherry-ai.com":                    true,
	"chatboxai.app":                        true,
	"www.chatboxai.app":                    true,
	"download.chatboxai.app":               true,
	"github.com":                           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
	"opencat.app":                          true,
	"www.opencat.app":                      true,
	"usemagpie.ai":                         true,
	"www.usemagpie.ai":                     true,
	"ai.google.dev":                        true,
	"nodejs.org":                           true,
	"git-scm.com":                          true,
	"apps.apple.com":                       true,
	"play.google.com":                      true,
	"gitlab.com":                           true,
	"npmjs.com":                            true,
	"www.npmjs.com":                        true,
	"pypi.org":                             true,
	"modelcontextprotocol.io":              true,
	"registry.modelcontextprotocol.io":     true,
	"smithery.ai":                          true,
	"skills.sh":                            true,
	"cloudflare.com":                       true,
	"developers.cloudflare.com":            true,
	"supabase.com":                         true,
	"vercel.com":                           true,
	"notion.so":                            true,
	"www.notion.so":                        true,
	"figma.com":                            true,
	"www.figma.com":                        true,
	"linear.app":                           true,
	"docker.com":                           true,
	"hub.docker.com":                       true,
	"playwright.dev":                       true,
	"context7.com":                         true,
}

func isAllowedOpenHTTPSHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if allowedOpenHTTPSHosts[h] {
		return true
	}
	for _, suf := range []string{
		".ohlaoai.com", ".nisoogo.cv",
		".claude.ai", ".claude.com", ".anthropic.com",
		".openai.com", ".opencode.ai", ".antigravity.google",
		".cursor.com", ".cherry-ai.com", ".chatboxai.app",
		".github.com", ".githubusercontent.com", ".gitlab.com",
		".modelcontextprotocol.io", ".npmjs.com", ".cloudflare.com",
		".supabase.com", ".vercel.com", ".notion.so", ".figma.com",
		".opencat.app", ".usemagpie.ai",
	} {
		if strings.HasSuffix(h, suf) {
			return true
		}
	}
	setMu.Lock()
	customURLs := []string{cfg.RegisterURL, cfg.DownloadURL, cfg.Endpoint}
	customURLs = append(customURLs, cfg.RegisterURLs...)
	customURLs = append(customURLs, cfg.Endpoints...)
	customURLs = append(customURLs, cfg.CustomSites...)
	setMu.Unlock()
	for _, cu := range customURLs {
		if pu, err := neturl.Parse(strings.TrimSpace(cu)); err == nil && strings.EqualFold(pu.Scheme, "https") && strings.EqualFold(pu.Hostname(), h) {
			return true
		}
	}
	return false
}

func customSitesCopyFromSettings(c settings) []string {
	out := make([]string, 0, len(c.CustomSites))
	seen := map[string]bool{}
	for _, raw := range c.CustomSites {
		if norm, err := validateCustomSub2APISiteURL(raw); err == nil && !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out
}

// validateCustomSub2APISiteURL 严格校验用户自定义的 sub2api 站点 URL（委托 internal/core/security）。
func validateCustomSub2APISiteURL(raw string) (string, error) {
	return security.ValidateCustomSub2APISiteURL(raw)
}

func appendUniqueFoldURL(list []string, target string) []string {
	for _, item := range list {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(item), "/"), strings.TrimRight(target, "/")) {
			return list
		}
	}
	return append(list, target)
}

func removeFoldURL(list []string, target string) []string {
	out := make([]string, 0, len(list))
	want := strings.TrimRight(target, "/")
	for _, item := range list {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(item), "/"), want) {
			continue
		}
		out = append(out, item)
	}
	return out
}

// POST /api/sites/custom
// 支持用户安全添加、切换或移除自定义的 sub2api 站点地址。
func apiSitesCustom(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Action string `json:"action"` // "add" | "remove" | "use"
		URL    string `json:"url"`
		Pin    bool   `json:"pin"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "add"
	}

	switch action {
	case "add":
		norm, err := validateCustomSub2APISiteURL(req.URL)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if isOfficialOhlaoNodeURL(norm) {
			setMu.Lock()
			if req.Pin {
				cfg.PinnedEndpoint = ""
				cfg.PinnedRegister = ""
				cfg.Endpoint = defaultEndpoint
				cfg.RegisterURL = defaultRegisterURL
			}
			c := cloneSettingsLocked()
			setMu.Unlock()
			if req.Pin {
				saveSettings()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":           true,
				"url":          norm,
				"official":     true,
				"message":      "官方供应商已为内置默认站点",
				"customSites":  customSitesCopyFromSettings(c),
				"allowedSites": allowedAccountSitesCopy(),
				"endpoints":    c.Endpoints,
				"registerUrls": c.RegisterURLs,
			})
			return
		}
		setMu.Lock()
		cfg.CustomSites = appendUniqueFoldURL(cfg.CustomSites, norm)
		cfg.Endpoints = appendUniqueFoldURL(cfg.Endpoints, norm)
		cfg.RegisterURLs = appendUniqueFoldURL(cfg.RegisterURLs, norm)
		if req.Pin {
			cfg.PinnedEndpoint = norm
			cfg.PinnedRegister = norm
			cfg.Endpoint = norm
			cfg.RegisterURL = norm
		}
		c := cloneSettingsLocked()
		setMu.Unlock()
		saveSettings()
		emit("已添加自定义 sub2api 站点: "+norm, "ok")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"url":          norm,
			"customSites":  customSitesCopyFromSettings(c),
			"allowedSites": allowedAccountSitesCopy(),
			"endpoints":    c.Endpoints,
			"registerUrls": c.RegisterURLs,
		})

	case "use":
		norm, err := validateCustomSub2APISiteURL(req.URL)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if isOfficialOhlaoNodeURL(norm) {
			setMu.Lock()
			if req.Pin {
				cfg.PinnedEndpoint = norm
				cfg.PinnedRegister = norm
				cfg.Endpoint = norm
				cfg.RegisterURL = norm
			} else {
				cfg.PinnedEndpoint = ""
				cfg.PinnedRegister = ""
				if !isOfficialOhlaoNodeURL(cfg.Endpoint) {
					cfg.Endpoint = defaultEndpoint
				}
				if !isOfficialOhlaoNodeURL(cfg.RegisterURL) {
					cfg.RegisterURL = defaultRegisterURL
				}
			}
			c := cloneSettingsLocked()
			setMu.Unlock()
			saveSettings()
			emit("已切回官方默认供应商: "+norm, "ok")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":           true,
				"url":          norm,
				"official":     true,
				"customSites":  customSitesCopyFromSettings(c),
				"allowedSites": allowedAccountSitesCopy(),
				"endpoints":    c.Endpoints,
				"registerUrls": c.RegisterURLs,
			})
			return
		}
		setMu.Lock()
		cfg.CustomSites = appendUniqueFoldURL(cfg.CustomSites, norm)
		cfg.Endpoints = appendUniqueFoldURL(cfg.Endpoints, norm)
		cfg.RegisterURLs = appendUniqueFoldURL(cfg.RegisterURLs, norm)
		cfg.PinnedEndpoint = norm
		cfg.PinnedRegister = norm
		cfg.Endpoint = norm
		cfg.RegisterURL = norm
		c := cloneSettingsLocked()
		setMu.Unlock()
		saveSettings()
		emit("已切换至自定义站点: "+norm, "ok")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"url":          norm,
			"customSites":  customSitesCopyFromSettings(c),
			"allowedSites": allowedAccountSitesCopy(),
			"endpoints":    c.Endpoints,
			"registerUrls": c.RegisterURLs,
		})

	case "remove":
		norm, err := validateCustomSub2APISiteURL(req.URL)
		if err != nil {
			norm = strings.TrimRight(strings.TrimSpace(req.URL), "/")
		}
		if norm == "" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少要移除的站点地址"})
			return
		}
		if editionLockOfficialSite && isOfficialOhlaoNodeURL(norm) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "官方供应商为内置默认站点，不可删除"})
			return
		}
		setMu.Lock()
		cfg.CustomSites = removeFoldURL(cfg.CustomSites, norm)
		cfg.Endpoints = removeFoldURL(cfg.Endpoints, norm)
		cfg.RegisterURLs = removeFoldURL(cfg.RegisterURLs, norm)
		if strings.EqualFold(strings.TrimRight(cfg.PinnedEndpoint, "/"), norm) {
			cfg.PinnedEndpoint = ""
		}
		if strings.EqualFold(strings.TrimRight(cfg.PinnedRegister, "/"), norm) {
			cfg.PinnedRegister = ""
		}
		if strings.EqualFold(strings.TrimRight(cfg.Endpoint, "/"), norm) {
			cfg.Endpoint = ""
		}
		if strings.EqualFold(strings.TrimRight(cfg.RegisterURL, "/"), norm) {
			cfg.RegisterURL = ""
		}
		c := cloneSettingsLocked()
		setMu.Unlock()
		saveSettings()
		emit("已移除自定义站点: "+norm, "dim")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"url":          norm,
			"customSites":  customSitesCopyFromSettings(c),
			"allowedSites": allowedAccountSitesCopy(),
			"endpoints":    c.Endpoints,
			"registerUrls": c.RegisterURLs,
		})

	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的操作类型 action"})
	}
}

func validateOpenTarget(raw string) (string, bool) {
	if strings.ContainsAny(raw, "\r\n\x00") {
		return "", false
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if raw == "/log" {
		return logPath(), true
	}
	u, err := neturl.Parse(raw)
	if err != nil || u.User != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return "", false
	}
	if !isAllowedOpenHTTPSHost(u.Hostname()) {
		return "", false
	}
	return raw, true
}

func apiOpen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		U   string `json:"u"`
		URL string `json:"url"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	raw := strings.TrimSpace(body.U)
	if raw == "" {
		raw = strings.TrimSpace(body.URL)
	}
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("u"))
	}
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("url"))
	}
	target, ok := validateOpenTarget(raw)
	if !ok {
		http.Error(w, "invalid target", http.StatusBadRequest)
		return
	}
	openSystemTarget(target)
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func emit(text, kind string) {
	text = redactSecrets(text)
	b, _ := json.Marshal(map[string]string{"text": text, "kind": kind})
	logMu.Lock()
	if logFile != nil {
		logFile.WriteString(time.Now().Format("15:04:05") + " " + text + "\n")
	}
	for ch := range subs {
		select {
		case ch <- string(b):
		default:
		}
	}
	logMu.Unlock()
}

func emitDone() {
	logMu.Lock()
	for ch := range subs {
		select {
		case ch <- `{"done":true}`:
		default:
		}
	}
	logMu.Unlock()
}
