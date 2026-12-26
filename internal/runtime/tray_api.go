package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
)

func quitAppNow() {
	stopInsightsWorker()
	stopSystemTray()
	stopPetOverlayProcess()
	cleanupRuntimeInstance()
	releaseActiveSingleInstanceLock()
	os.Exit(0)
}

// apiTraySummary 为常驻托盘快捷面板提供一站式聚合快照：
// 实时余额、所有已保存分组 KEY、当前线路节点、8 端运行模式与绑定分组、Antigravity 自愈状态。
func apiTraySummary(w http.ResponseWriter, r *http.Request) {
	ep := activeEndpoint()
	setMu.Lock()
	keys := append([]keyEntry{}, cfg.Keys...)
	curID := cfg.CurrentID
	eps := append([]string{}, cfg.Endpoints...)
	pinnedEP := cfg.PinnedEndpoint
	setMu.Unlock()

	type keySnap struct {
		ID      string         `json:"id"`
		Label   string         `json:"label"`
		Mask    string         `json:"mask"`
		Current bool           `json:"current"`
		Billing billingSummary `json:"billing"`
	}
	keySnaps := make([]keySnap, 0, len(keys))
	var primaryBill billingSummary
	if len(keys) == 0 {
		primaryBill = billingSummary{Empty: true}
	}
	for _, k := range keys {
		b := fetchKeyBilling(ep, k.Key)
		if k.ID == curID || (curID == "" && len(keySnaps) == 0) {
			primaryBill = b
		}
		keySnaps = append(keySnaps, keySnap{
			ID:      k.ID,
			Label:   firstNonEmpty(k.Label, "未命名 KEY"),
			Mask:    maskKey(k.Key),
			Current: k.ID == curID,
			Billing: b,
		})
	}

	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"endpoint":        ep,
		"endpoints":       eps,
		"pinnedEndpoint":  pinnedEP,
		"primaryBilling":  primaryBill,
		"keys":            keySnaps,
		"platforms":       collectPlatformsState(),
		"themeInstalled":  themeInstalled(),
		"themeVersion":    themeInstalledVersion(),
		"themeTaskActive": hasThemeScheduledTask(),
		"profiles":        scenarioProfiles,
	})
}

// apiTrayQuickSwitch 支持从托盘快捷面板一键切换指定端（或全部已接入端）的绑定分组 KEY / 模型并立即热写配置。
func apiTrayQuickSwitch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Platform string `json:"platform"` // "all" 或具体平台 ID
		KeyID    string `json:"keyId"`
		Model    string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	keyID := strings.TrimSpace(body.KeyID)
	if keyID != "" {
		if _, ok := findKeyByID(keyID); !ok {
			http.Error(w, "key not found", http.StatusBadRequest)
			return
		}
	}
	plat := strings.ToLower(strings.TrimSpace(body.Platform))
	if plat == "" {
		plat = "all"
	}

	ep := activeEndpoint()
	var targets []string
	if plat == "all" {
		if keyID != "" {
			setMu.Lock()
			cfg.CurrentID = keyID
			setMu.Unlock()
		}
		for _, m := range platformRegistry {
			if m.ID == "magpie" {
				continue
			}
			if platformMode(m.ID) == "gateway" && ((m.ID == "antigravity" && resolveDir() != "") || (m.ID != "antigravity" && detectPlatformInstalled(m.ID))) {
				targets = append(targets, m.ID)
			}
		}
	} else {
		if _, ok := findPlatformMeta(plat); !ok {
			http.Error(w, "unknown platform", http.StatusBadRequest)
			return
		}
		targets = []string{plat}
	}

	var synced []string
	var errs []string
	for _, pid := range targets {
		setMu.Lock()
		if keyID != "" {
			if cfg.PlatformKeys == nil {
				cfg.PlatformKeys = map[string]string{}
			}
			cfg.PlatformKeys[pid] = keyID
		}
		if strings.TrimSpace(body.Model) != "" {
			if cfg.PlatformModels == nil {
				cfg.PlatformModels = map[string]string{}
			}
			cfg.PlatformModels[pid] = strings.TrimSpace(body.Model)
		}
		setMu.Unlock()
		setPlatformMode(pid, "gateway")

		entry, hasKey := resolvePlatformKeyEntry(pid)
		if !hasKey || strings.TrimSpace(entry.Key) == "" {
			errs = append(errs, pid+": 未配置 KEY")
			continue
		}
		meta, _ := findPlatformMeta(pid)
		if pid == "antigravity" {
			dir := resolveDir()
			if dir == "" {
				errs = append(errs, "Antigravity 未检测到安装目录")
				continue
			}
			if _, err := writeGatewayConfig(dir, ep, entry.Key); err != nil {
				errs = append(errs, "Antigravity: "+err.Error())
				continue
			}
			synced = append(synced, meta.Name)
			continue
		}
		if pid == "magpie" {
			mode := "uri"
			if findMagpieCLI() != "" {
				mode = "cli"
			}
			if err := applyMagpiePlatform(ep, activeRegister(), entry.Key, mode, true); err != nil {
				errs = append(errs, "Magpie: "+err.Error())
				continue
			}
			synced = append(synced, meta.Name)
			continue
		}
		var models []string
		if pid == "opencode" || pid == "pi" {
			models = fetchGatewayModels(ep, entry.Key)
		}
		if err := applyNonAGPlatform(pid, ep, entry.Key, entry.Label, platformProto(pid), models); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %s", meta.Name, err.Error()))
			continue
		}
		synced = append(synced, meta.Name)
	}
	saveSettings()

	if len(synced) > 0 {
		emit("托盘快切已生效: "+strings.Join(synced, " / "), "ok")
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":     len(errs) == 0,
		"synced": synced,
		"errors": errs,
	})
}
