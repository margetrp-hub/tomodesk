package addons

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/jsonc"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
)

func addonHTTPUserAgent() string {
	app := "TomoDesk"
	ver := "dev"
	if host != nil {
		if host.AppName != nil && strings.TrimSpace(host.AppName()) != "" {
			app = strings.TrimSpace(host.AppName())
		}
		if host.Version != nil && strings.TrimSpace(host.Version()) != "" {
			ver = strings.TrimSpace(host.Version())
		}
	}
	return app + "/" + ver
}

type AddonState struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Badge          string   `json:"badge"`
	Desc           string   `json:"desc"`
	Kind           string   `json:"kind"`
	Scope          string   `json:"scope"`
	NeedsNode      bool     `json:"needsNode"`
	Items          []string `json:"items"`
	SyncedClients  []string `json:"syncedClients"`
	TargetClients  []string `json:"targetClients,omitempty"`
	Installed      bool     `json:"installed"`
	Partial        bool     `json:"partial"`
	InstalledCount int      `json:"installedCount"`
	TotalCount     int      `json:"totalCount"`
}

func PluginsRootDir() string {
	if custom := strings.TrimSpace(os.Getenv("AG_PLUGINS_DIR")); custom != "" {
		return custom
	}
	return filepath.Join(clientpaths.HomeDir(), ".gemini", "config", "plugins")
}

func SkillsRootDir() string {
	if custom := strings.TrimSpace(os.Getenv("AG_SKILLS_DIR")); custom != "" {
		return custom
	}
	return filepath.Join(clientpaths.HomeDir(), ".gemini", "config", "skills")
}

func addonItemTargetDir(item AddonItemSpec) string {
	if item.Kind == "plugin" {
		return filepath.Join(PluginsRootDir(), item.Name)
	}
	return filepath.Join(SkillsRootDir(), item.Name)
}

func addonItemAssetRoot(item AddonItemSpec) string {
	if item.Kind == "plugin" {
		return "assets/addons/plugins/" + item.Name
	}
	return "assets/addons/skills/" + item.Name
}

func addonItemInstalled(item AddonItemSpec) bool {
	return fsutil.Exists(filepath.Join(addonItemTargetDir(item), item.CheckFile))
}

func FindAddonPack(id string) (AddonPack, bool) {
	id = strings.TrimSpace(id)
	for _, p := range host.AddonCatalog() {
		if p.ID == id {
			return p, true
		}
	}
	return AddonPack{}, false
}

type localClientPluginInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ClientID string `json:"clientId"` // "antigravity" | "claude" | "codex" | "gemini" | "cursor" | "opencode"
	Version  string `json:"version,omitempty"`
	Desc     string `json:"desc,omitempty"`
	Path     string `json:"path"`
	Managed  bool   `json:"managed,omitempty"`
}

func readPluginMetaFromDir(dir string) (name, ver, desc string) {
	base := filepath.Base(dir)
	name = base
	for _, cand := range []string{"plugin.json", "manifest.json", "package.json", "gemini-extension.json"} {
		p := filepath.Join(dir, cand)
		raw, err := os.ReadFile(p)
		if err != nil || len(raw) == 0 || len(raw) > 512*1024 {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		if s, _ := doc["displayName"].(string); strings.TrimSpace(s) != "" {
			name = strings.TrimSpace(s)
		} else if s, _ := doc["name"].(string); strings.TrimSpace(s) != "" {
			name = strings.TrimSpace(s)
		}
		if s, _ := doc["version"].(string); strings.TrimSpace(s) != "" {
			ver = strings.TrimSpace(s)
		}
		if s, _ := doc["description"].(string); strings.TrimSpace(s) != "" {
			desc = strings.TrimSpace(s)
		}
		break
	}
	return name, ver, desc
}

func CollectLocalClientPlugins() []localClientPluginInfo {
	home := clientpaths.HomeDir()
	out := make([]localClientPluginInfo, 0, 12)
	scanDir := func(clientID, root string) {
		ents, err := os.ReadDir(root)
		if err != nil {
			return
		}
		for _, ent := range ents {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			low := strings.ToLower(ent.Name())
			if low == "marketplaces" || low == "store" || low == "cache" {
				continue
			}
			full := filepath.Join(root, ent.Name())
			name, ver, desc := readPluginMetaFromDir(full)
			managed := low == "agy-fast" || low == "chrome-devtools-plugin"
			out = append(out, localClientPluginInfo{
				ID:       clientID + ":" + ent.Name(),
				Name:     name,
				ClientID: clientID,
				Version:  ver,
				Desc:     desc,
				Path:     full,
				Managed:  managed,
			})
		}
	}

	// 1. Antigravity plugins (~/.gemini/config/plugins/*)
	scanDir("antigravity", PluginsRootDir())

	// 2. Claude Code plugins (~/.claude/plugins/installed_plugins.json or subdirs)
	claudePlugRoot := filepath.Join(home, ".claude", "plugins")
	seenClaude := map[string]bool{}
	if raw, err := os.ReadFile(filepath.Join(claudePlugRoot, "installed_plugins.json")); err == nil && len(raw) > 0 {
		var doc map[string]any
		if json.Unmarshal(raw, &doc) == nil {
			if pm, ok := doc["plugins"].(map[string]any); ok {
				for k, v := range pm {
					key := strings.TrimSpace(k)
					if key == "" || seenClaude[strings.ToLower(key)] {
						continue
					}
					seenClaude[strings.ToLower(key)] = true
					ver := ""
					instPath := claudePlugRoot
					if arr, ok := v.([]any); ok && len(arr) > 0 {
						if first, ok2 := arr[0].(map[string]any); ok2 {
							ver, _ = first["version"].(string)
							if ip, _ := first["installPath"].(string); strings.TrimSpace(ip) != "" {
								instPath = ip
							}
						}
					}
					out = append(out, localClientPluginInfo{
						ID:       "claude:" + key,
						Name:     key,
						ClientID: "claude",
						Version:  ver,
						Path:     instPath,
					})
				}
			}
		}
	}
	scanDir("claude", claudePlugRoot)

	// 3. Codex / Gemini CLI / Cursor / OpenCode local plugin/extension dirs
	scanDir("codex", filepath.Join(clientpaths.CodexHomeDir(), "plugins"))
	scanDir("gemini", filepath.Join(clientpaths.GeminiDir(), "extensions"))
	scanDir("cursor", filepath.Join(home, ".cursor", "plugins"))
	scanDir("opencode", filepath.Join(filepath.Dir(clientpaths.OpenCodeConfigPath()), "plugins"))

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ClientID != out[j].ClientID {
			return out[i].ClientID < out[j].ClientID
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func AddonsState() []AddonState {
	out := make([]AddonState, 0, len(host.AddonCatalog()))
	for _, p := range host.AddonCatalog() {
		names := make([]string, 0, len(p.Items))
		cnt := 0
		for _, it := range p.Items {
			names = append(names, it.Name)
			if addonItemInstalled(it) {
				cnt++
			}
		}
		total := len(p.Items)
		// 全部 5 组推荐包（4 组标准 SKILL.md 技能包 + chrome-devtools 标准 MCP 与 6 项技能）均归属全端复用层
		scope := "shared"
		synced := collectAddonSyncedClients(p)
		targets := collectAddonTargetClients(p)
		out = append(out, AddonState{
			ID:             p.ID,
			Name:           p.Name,
			Badge:          p.Badge,
			Desc:           p.Desc,
			Kind:           p.Kind,
			Scope:          scope,
			NeedsNode:      p.NeedsNode,
			Items:          names,
			SyncedClients:  synced,
			TargetClients:  targets,
			Installed:      total > 0 && cnt == total,
			Partial:        cnt > 0 && cnt < total,
			InstalledCount: cnt,
			TotalCount:     total,
		})
	}
	return out
}

func anyAddonInstalled() bool {
	for _, st := range AddonsState() {
		if st.InstalledCount > 0 {
			return true
		}
	}
	return false
}

// removeTargetSafe 安全清理目标目录或符号链接/联接点，绝不穿透删除符号链接指向的源目录。
func RemoveTargetSafe(dst string) error {
	fi, err := os.Lstat(dst)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return os.Remove(dst)
	}
	return os.RemoveAll(dst)
}

func resolveNpxCommand(nodeBin string) string {
	if strings.TrimSpace(nodeBin) != "" {
		names := []string{"npx", "npx.cmd"}
		if runtime.GOOS == "windows" {
			names = []string{"npx.cmd", "npx"}
		}
		for _, n := range names {
			cand := filepath.Join(filepath.Dir(nodeBin), n)
			if fsutil.Exists(cand) {
				return cand
			}
		}
	}
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("npx.cmd"); err == nil && strings.TrimSpace(p) != "" {
			return p
		}
	}
	if p, err := exec.LookPath("npx"); err == nil && strings.TrimSpace(p) != "" {
		return p
	}
	return "npx"
}

func patchChromeDevToolsMCPConfig(b []byte, npxCmd string) ([]byte, error) {
	if strings.TrimSpace(npxCmd) == "" {
		return b, nil
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	if servers, ok := root["mcpServers"].(map[string]any); ok {
		if cdp, ok := servers["chrome-devtools"].(map[string]any); ok {
			if rawArgs, ok := cdp["args"].([]any); ok && len(rawArgs) >= 2 {
				if first, _ := rawArgs[0].(string); strings.EqualFold(first, "/c") {
					if runtime.GOOS == "windows" {
						rawArgs[1] = npxCmd
						cdp["args"] = rawArgs
					} else {
						cdp["command"] = npxCmd
						cdp["args"] = rawArgs[2:]
					}
				}
			}
		}
	}
	return fsutil.MarshalJSONPrettyNoEscape(root)
}

type skillMirrorTarget struct {
	dir          string
	label        string
	alwaysCreate bool
}

func sharedSkillMirrorTargets() []skillMirrorTarget {
	if strings.TrimSpace(os.Getenv("AG_SKILLS_DIR")) != "" {
		return nil
	}
	home := clientpaths.HomeDir()
	return []skillMirrorTarget{
		{dir: filepath.Join(home, ".agents", "skills"), label: "全端通用 (~/.agents)", alwaysCreate: true},
		{dir: filepath.Join(home, ".claude", "skills"), label: "Claude Code"},
		{dir: filepath.Join(clientpaths.CodexHomeDir(), "skills"), label: "Codex"},
		{dir: filepath.Join(home, ".cursor", "skills"), label: "Cursor"},
		{dir: filepath.Join(home, ".config", "opencode", "skills"), label: "OpenCode"},
		{dir: filepath.Join(clientpaths.GeminiDir(), "skills"), label: "Gemini CLI"},
	}
}

func chromeDevToolsCrossClientEnabled() bool {
	return strings.TrimSpace(os.Getenv("AG_SKILLS_DIR")) == "" && strings.TrimSpace(os.Getenv("AG_PLUGINS_DIR")) == ""
}

func chromeDevToolsEmbeddedSkillNames() []string {
	if host.AddonsFS() == nil {
		return nil
	}
	entries, err := fs.ReadDir(host.AddonsFS(), "assets/addons/plugins/chrome-devtools-plugin/skills")
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && strings.TrimSpace(e.Name()) != "" {
			out = append(out, e.Name())
		}
	}
	return out
}

func copyEmbeddedDirSafe(embedRoot, dstDir string) error {
	if host.AddonsFS() == nil {
		return errors.New("bundled addons not available in this edition")
	}
	if err := RemoveTargetSafe(dstDir); err != nil {
		return err
	}
	return fs.WalkDir(host.AddonsFS(), embedRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, embedRoot), "/")
		if rel == "" {
			return os.MkdirAll(dstDir, 0o755)
		}
		dst := filepath.Join(dstDir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := fs.ReadFile(host.AddonsFS(), p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
}

const (
	codexChromeDevToolsStartMarker = "# ohlao:chrome-devtools:start"
	codexChromeDevToolsEndMarker   = "# ohlao:chrome-devtools:end"
)

func escapeTOMLBasicString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

func upsertJSONCNestedMCPServer(filePath, parentKey, serverKey string, valObj any) error {
	raw := fsutil.ReadFileString(filePath)
	if strings.TrimSpace(raw) == "" {
		raw = "{}\n"
	}
	valBytes, err := fsutil.MarshalJSONPrettyNoEscape(valObj)
	if err != nil {
		return err
	}
	parentRaw, hasParent := jsonc.GetRawField(raw, parentKey)
	if !hasParent || !strings.HasPrefix(strings.TrimSpace(parentRaw), "{") {
		parentRaw = "{}"
	}
	updatedParent, err := jsonc.SetRawField(parentRaw, serverKey, strings.TrimSpace(string(valBytes)), "    ")
	if err != nil {
		return err
	}
	updated, err := jsonc.SetRawField(raw, parentKey, updatedParent, "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(filePath, []byte(updated), 0o600)
}

func removeJSONCNestedMCPServer(filePath, parentKey, serverKey string) bool {
	if !fsutil.Exists(filePath) {
		return false
	}
	raw := fsutil.ReadFileString(filePath)
	parentRaw, hasParent := jsonc.GetRawField(raw, parentKey)
	if !hasParent || !strings.HasPrefix(strings.TrimSpace(parentRaw), "{") {
		return false
	}
	if _, hasKey := jsonc.GetRawField(parentRaw, serverKey); !hasKey {
		return false
	}
	cleanedParent, err := jsonc.DeleteField(parentRaw, serverKey)
	if err != nil {
		return false
	}
	updated, err := jsonc.SetRawField(raw, parentKey, cleanedParent, "  ")
	if err != nil {
		return false
	}
	_ = fsutil.AtomicWriteFile(filePath, []byte(updated), 0o600)
	return true
}

func HasJSONCNestedMCPServer(filePath, parentKey, serverKey string) bool {
	if !fsutil.Exists(filePath) {
		return false
	}
	parentRaw, hasParent := jsonc.GetRawField(fsutil.ReadFileString(filePath), parentKey)
	if !hasParent {
		return false
	}
	_, hasKey := jsonc.GetRawField(parentRaw, serverKey)
	return hasKey
}

func upsertCodexChromeDevToolsMCP(tomlPath, npxCmd string) error {
	raw := fsutil.ReadFileString(tomlPath)
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	block := fmt.Sprintf(
		"%s\n[mcp_servers.chrome-devtools]\ncommand = \"%s\"\nargs = [\"-y\", \"chrome-devtools-mcp@latest\", \"--autoConnect\"]\n%s",
		codexChromeDevToolsStartMarker,
		escapeTOMLBasicString(npxCmd),
		codexChromeDevToolsEndMarker,
	)
	var updated string
	if sIdx := strings.Index(norm, codexChromeDevToolsStartMarker); sIdx >= 0 {
		if eIdx := strings.Index(norm[sIdx:], codexChromeDevToolsEndMarker); eIdx >= 0 {
			endPos := sIdx + eIdx + len(codexChromeDevToolsEndMarker)
			updated = norm[:sIdx] + block + norm[endPos:]
		}
	}
	if updated == "" {
		if strings.TrimSpace(norm) == "" {
			updated = block + "\n"
		} else {
			sep := "\n\n"
			if strings.HasSuffix(norm, "\n\n") {
				sep = ""
			} else if strings.HasSuffix(norm, "\n") {
				sep = "\n"
			}
			updated = norm + sep + block + "\n"
		}
	}
	if err := os.MkdirAll(filepath.Dir(tomlPath), 0o755); err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(tomlPath, []byte(updated), 0o600)
}

func removeCodexChromeDevToolsMCP(tomlPath string) bool {
	if !fsutil.Exists(tomlPath) {
		return false
	}
	raw := fsutil.ReadFileString(tomlPath)
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	sIdx := strings.Index(norm, codexChromeDevToolsStartMarker)
	if sIdx < 0 {
		return false
	}
	eRel := strings.Index(norm[sIdx:], codexChromeDevToolsEndMarker)
	if eRel < 0 {
		return false
	}
	endPos := sIdx + eRel + len(codexChromeDevToolsEndMarker)
	if endPos < len(norm) && norm[endPos] == '\n' {
		endPos++
	}
	before := strings.TrimRight(norm[:sIdx], "\n")
	after := strings.TrimLeft(norm[endPos:], "\n")
	var updated string
	switch {
	case before == "" && after == "":
		updated = ""
	case before == "":
		updated = after
	case after == "":
		updated = before + "\n"
	default:
		updated = before + "\n\n" + after
	}
	_ = fsutil.AtomicWriteFile(tomlPath, []byte(updated), 0o600)
	return true
}

func syncChromeDevToolsCrossClientInstall(npxCmd string) {
	if !chromeDevToolsCrossClientEnabled() {
		return
	}
	if strings.TrimSpace(npxCmd) == "" {
		npxCmd = resolveNpxCommand("")
	}
	// 1. 分发内含 6 项标准 SKILL.md 到 ~/.agents/skills 及全部已检测客户端技能目录
	skillNames := chromeDevToolsEmbeddedSkillNames()
	for _, m := range sharedSkillMirrorTargets() {
		if !m.alwaysCreate && !fsutil.Exists(filepath.Dir(m.dir)) {
			continue
		}
		for _, sk := range skillNames {
			embedRoot := "assets/addons/plugins/chrome-devtools-plugin/skills/" + sk
			_ = copyEmbeddedDirSafe(embedRoot, filepath.Join(m.dir, sk))
		}
	}

	// 2. 无损合并原生 MCP 配置到各已检测客户端（仅写入 "chrome-devtools" 单键，100% 保留其他 MCP 与注释）
	home := clientpaths.HomeDir()
	stdEntry := map[string]any{
		"command": npxCmd,
		"args":    []string{"-y", "chrome-devtools-mcp@latest", "--autoConnect"},
	}
	// Claude Code: ~/.claude.json -> mcpServers["chrome-devtools"]
	claudeRootJSON := filepath.Join(home, ".claude.json")
	if fsutil.Exists(filepath.Join(home, ".claude")) || fsutil.Exists(claudeRootJSON) {
		_ = upsertJSONCNestedMCPServer(claudeRootJSON, "mcpServers", "chrome-devtools", stdEntry)
	}
	// Cursor: ~/.cursor/mcp.json -> mcpServers["chrome-devtools"]
	cursorDir := filepath.Join(home, ".cursor")
	if fsutil.Exists(cursorDir) {
		_ = upsertJSONCNestedMCPServer(filepath.Join(cursorDir, "mcp.json"), "mcpServers", "chrome-devtools", stdEntry)
	}
	// Codex (桌面端/CLI): $CODEX_HOME/config.toml -> [mcp_servers.chrome-devtools]
	if fsutil.Exists(clientpaths.CodexHomeDir()) {
		_ = upsertCodexChromeDevToolsMCP(filepath.Join(clientpaths.CodexHomeDir(), "config.toml"), npxCmd)
	}
	// OpenCode: ~/.config/opencode/opencode.json -> mcp["chrome-devtools"]
	ocPath := clientpaths.OpenCodeConfigPath()
	if fsutil.Exists(filepath.Dir(ocPath)) || fsutil.Exists(ocPath) {
		ocEntry := map[string]any{
			"type":    "local",
			"command": []string{npxCmd, "-y", "chrome-devtools-mcp@latest", "--autoConnect"},
		}
		_ = upsertJSONCNestedMCPServer(ocPath, "mcp", "chrome-devtools", ocEntry)
	}
	// Gemini CLI: ~/.gemini/settings.json -> mcpServers["chrome-devtools"]
	if fsutil.Exists(clientpaths.GeminiDir()) {
		_ = upsertJSONCNestedMCPServer(filepath.Join(clientpaths.GeminiDir(), "settings.json"), "mcpServers", "chrome-devtools", stdEntry)
	}
}

func syncChromeDevToolsCrossClientUninstall() bool {
	if !chromeDevToolsCrossClientEnabled() {
		return false
	}
	changed := false
	// 1. 清理 6 项镜像技能
	skillNames := chromeDevToolsEmbeddedSkillNames()
	for _, m := range sharedSkillMirrorTargets() {
		for _, sk := range skillNames {
			mirrorDst := filepath.Join(m.dir, sk)
			if _, err := os.Lstat(mirrorDst); err == nil {
				if RemoveTargetSafe(mirrorDst) == nil {
					changed = true
				}
			}
		}
	}
	// 2. 清理各端原生 "chrome-devtools" MCP 单键
	home := clientpaths.HomeDir()
	if removeJSONCNestedMCPServer(filepath.Join(home, ".claude.json"), "mcpServers", "chrome-devtools") {
		changed = true
	}
	if removeJSONCNestedMCPServer(filepath.Join(home, ".cursor", "mcp.json"), "mcpServers", "chrome-devtools") {
		changed = true
	}
	if removeCodexChromeDevToolsMCP(filepath.Join(clientpaths.CodexHomeDir(), "config.toml")) {
		changed = true
	}
	if removeJSONCNestedMCPServer(clientpaths.OpenCodeConfigPath(), "mcp", "chrome-devtools") {
		changed = true
	}
	if removeJSONCNestedMCPServer(filepath.Join(clientpaths.GeminiDir(), "settings.json"), "mcpServers", "chrome-devtools") {
		changed = true
	}
	return changed
}

func collectAddonTargetClients(p AddonPack) []string {
	if p.ID == "chrome-devtools" {
		if !chromeDevToolsCrossClientEnabled() {
			return []string{"Antigravity"}
		}
		targets := []string{"全端通用 (~/.agents)", "Antigravity"}
		for _, m := range sharedSkillMirrorTargets() {
			if m.alwaysCreate {
				continue
			}
			if fsutil.Exists(filepath.Dir(m.dir)) {
				targets = append(targets, m.label)
			}
		}
		return targets
	}
	if strings.TrimSpace(os.Getenv("AG_SKILLS_DIR")) != "" {
		return []string{"Antigravity"}
	}
	targets := []string{"全端通用 (~/.agents)", "Antigravity"}
	for _, m := range sharedSkillMirrorTargets() {
		if m.alwaysCreate {
			continue
		}
		if fsutil.Exists(filepath.Dir(m.dir)) {
			targets = append(targets, m.label)
		}
	}
	return targets
}

func collectAddonSyncedClients(p AddonPack) []string {
	synced := make([]string, 0, 7)
	if p.ID == "chrome-devtools" {
		if chromeDevToolsCrossClientEnabled() {
			home := clientpaths.HomeDir()
			if fsutil.Exists(filepath.Join(home, ".agents", "skills", "chrome-devtools", "SKILL.md")) {
				synced = append(synced, "全端通用 (~/.agents)")
			}
			if HasJSONCNestedMCPServer(filepath.Join(home, ".claude.json"), "mcpServers", "chrome-devtools") {
				synced = append(synced, "Claude Code")
			}
			if strings.Contains(fsutil.ReadFileString(filepath.Join(clientpaths.CodexHomeDir(), "config.toml")), codexChromeDevToolsStartMarker) {
				synced = append(synced, "Codex")
			}
			if HasJSONCNestedMCPServer(filepath.Join(home, ".cursor", "mcp.json"), "mcpServers", "chrome-devtools") {
				synced = append(synced, "Cursor")
			}
			if HasJSONCNestedMCPServer(clientpaths.OpenCodeConfigPath(), "mcp", "chrome-devtools") {
				synced = append(synced, "OpenCode")
			}
			if HasJSONCNestedMCPServer(filepath.Join(clientpaths.GeminiDir(), "settings.json"), "mcpServers", "chrome-devtools") {
				synced = append(synced, "Gemini CLI")
			}
		}
		if len(p.Items) > 0 && addonItemInstalled(p.Items[0]) {
			synced = append(synced, "Antigravity")
		}
		return synced
	}
	// 检查通用与各客户端镜像目录
	for _, m := range sharedSkillMirrorTargets() {
		if len(p.Items) == 0 {
			continue
		}
		present := true
		for _, it := range p.Items {
			if !fsutil.Exists(filepath.Join(m.dir, it.Name, it.CheckFile)) {
				present = false
				break
			}
		}
		if present {
			synced = append(synced, m.label)
		}
	}
	// 主技能目录 (~/.gemini/config/skills 或测试隔离目录 AG_SKILLS_DIR)
	if len(p.Items) > 0 {
		primaryOK := true
		for _, it := range p.Items {
			if !addonItemInstalled(it) {
				primaryOK = false
				break
			}
		}
		if primaryOK {
			synced = append(synced, "Antigravity")
		}
	}
	return synced
}

func installAddonItem(item AddonItemSpec, npxCmd string) error {
	dstDir := addonItemTargetDir(item)
	if err := copyAddonItemToDir(item, dstDir, npxCmd); err != nil {
		return err
	}
	// 所有开放标准 SKILL.md 通用技能自动同步至 ~/.agents/skills 及已检测到的全端客户端技能目录
	if item.Kind == "skill" {
		for _, m := range sharedSkillMirrorTargets() {
			if m.alwaysCreate || fsutil.Exists(filepath.Dir(m.dir)) {
				_ = copyAddonItemToDir(item, filepath.Join(m.dir, item.Name), npxCmd)
			}
		}
	} else if item.Kind == "plugin" && item.Name == "chrome-devtools-plugin" {
		syncChromeDevToolsCrossClientInstall(npxCmd)
	}
	return nil
}

func ohlaoSkillMirrorDirs() []string {
	targets := sharedSkillMirrorTargets()
	out := make([]string, 0, len(targets))
	for _, m := range targets {
		out = append(out, m.dir)
	}
	return out
}

func copyAddonItemToDir(item AddonItemSpec, dstDir, npxCmd string) error {
	if host.AddonsFS() == nil {
		return errors.New("bundled addons not available in this edition")
	}
	if err := RemoveTargetSafe(dstDir); err != nil {
		return err
	}
	root := addonItemAssetRoot(item)
	return fs.WalkDir(host.AddonsFS(), root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		if rel == "" {
			return os.MkdirAll(dstDir, 0o755)
		}
		dst := filepath.Join(dstDir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := fs.ReadFile(host.AddonsFS(), p)
		if err != nil {
			return err
		}
		if item.Kind == "plugin" && item.Name == "chrome-devtools-plugin" && rel == "mcp_config.json" {
			if patched, perr := patchChromeDevToolsMCPConfig(b, npxCmd); perr == nil {
				b = patched
			}
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
}

func InstallAddonPackWithNpx(pack AddonPack, npxCmd string) error {
	for _, item := range pack.Items {
		if err := installAddonItem(item, npxCmd); err != nil {
			return fmt.Errorf("%s: %w", item.Name, err)
		}
	}
	return nil
}

func UninstallAddonPack(pack AddonPack) (int, error) {
	removed := 0
	for _, item := range pack.Items {
		itemRemoved := false
		dstDir := addonItemTargetDir(item)
		if _, err := os.Lstat(dstDir); err == nil {
			if err := RemoveTargetSafe(dstDir); err != nil {
				return removed, fmt.Errorf("%s: %w", item.Name, err)
			}
			itemRemoved = true
		} else if !os.IsNotExist(err) {
			return removed, fmt.Errorf("%s: %w", item.Name, err)
		}
		if item.Kind == "skill" {
			for _, m := range sharedSkillMirrorTargets() {
				mirrorDst := filepath.Join(m.dir, item.Name)
				if _, err := os.Lstat(mirrorDst); err == nil {
					if rerr := RemoveTargetSafe(mirrorDst); rerr == nil {
						itemRemoved = true
					}
				}
			}
		} else if item.Kind == "plugin" && item.Name == "chrome-devtools-plugin" {
			if syncChromeDevToolsCrossClientUninstall() {
				itemRemoved = true
			}
		}
		if itemRemoved {
			removed++
		}
	}
	return removed, nil
}

func runAddonInstall(id string) {
	pack, ok := FindAddonPack(id)
	if !ok {
		host.EmitLog("未找到推荐技能或插件包: "+id, "err")
		return
	}
	npxCmd := "npx"
	nodeOk := true
	if pack.NeedsNode {
		nodeBin, _, ok := host.CheckNode22()
		nodeOk = ok
		npxCmd = resolveNpxCommand(nodeBin)
	}
	host.EmitLog(fmt.Sprintf("正在离线安装「%s」（%d 项）…", pack.Name, len(pack.Items)), "dim")
	if err := InstallAddonPackWithNpx(pack, npxCmd); err != nil {
		host.EmitLog(fmt.Sprintf("安装「%s」失败: %v", pack.Name, err), "err")
		return
	}
	if pack.NeedsNode && !nodeOk {
		host.EmitLog(fmt.Sprintf("「%s」已同步至已安装客户端（提示：MCP 运行依赖 Node 22+，可在设置里一键安装）", pack.Name), "ok")
		return
	}
	host.EmitLog(fmt.Sprintf("「%s」已同步至已安装客户端，重开会话或重启客户端即生效", pack.Name), "ok")
}

func RunAllAddonsInstall() {
	nodeBin, _, nodeOk := host.CheckNode22()
	npxCmd := resolveNpxCommand(nodeBin)
	host.EmitLog(fmt.Sprintf("开始离线安装全部全端通用技能与 MCP 工具库（共 %d 组）…", len(host.AddonCatalog())), "dim")
	okCnt := 0
	for _, pack := range host.AddonCatalog() {
		if err := InstallAddonPackWithNpx(pack, npxCmd); err != nil {
			host.EmitLog(fmt.Sprintf("安装「%s」失败: %v", pack.Name, err), "err")
			continue
		}
		okCnt++
		host.EmitLog(fmt.Sprintf("已安装：%s（%d 项）", pack.Name, len(pack.Items)), "ok")
	}
	if okCnt == len(host.AddonCatalog()) {
		if !nodeOk {
			host.EmitLog(fmt.Sprintf("全部 %d 组通用技能与 MCP 工具已同步至已安装客户端（Chrome DevTools MCP 需 Node 22+）", len(host.AddonCatalog())), "ok")
		} else {
			host.EmitLog(fmt.Sprintf("全部 %d 组通用技能与 MCP 工具已同步至已安装客户端，重开会话即生效", len(host.AddonCatalog())), "ok")
		}
	}
}

func runAddonUninstall(id string) {
	pack, ok := FindAddonPack(id)
	if !ok {
		host.EmitLog("未找到推荐插件包: "+id, "err")
		return
	}
	removed, err := UninstallAddonPack(pack)
	if err != nil {
		host.EmitLog(fmt.Sprintf("卸载「%s」失败: %v", pack.Name, err), "err")
		return
	}
	if removed == 0 {
		host.EmitLog(fmt.Sprintf("「%s」当前未安装", pack.Name), "dim")
		return
	}
	host.EmitLog(fmt.Sprintf("已卸载「%s」（移除 %d 项）", pack.Name, removed), "ok")
}

func runAllAddonsUninstall() {
	total := 0
	for _, pack := range host.AddonCatalog() {
		removed, err := UninstallAddonPack(pack)
		if err != nil {
			host.EmitLog(fmt.Sprintf("卸载「%s」失败: %v", pack.Name, err), "err")
			continue
		}
		total += removed
	}
	if total == 0 {
		host.EmitLog("推荐优化插件库当前均未安装", "dim")
		return
	}
	host.EmitLog(fmt.Sprintf("已卸载全部推荐优化插件库（共移除 %d 项）", total), "ok")
}

func HandleAddonInstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID  string `json:"id"`
		All bool   `json:"all"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !body.All {
		if _, ok := FindAddonPack(body.ID); !ok {
			http.Error(w, "unknown addon id", http.StatusBadRequest)
			return
		}
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer host.EmitDone()
		if body.All {
			RunAllAddonsInstall()
		} else {
			runAddonInstall(body.ID)
		}
	}()
}

func HandleAddonUninstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID  string `json:"id"`
		All bool   `json:"all"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !body.All {
		if _, ok := FindAddonPack(body.ID); !ok {
			http.Error(w, "unknown addon id", http.StatusBadRequest)
			return
		}
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
	go func() {
		defer host.EmitDone()
		if body.All {
			runAllAddonsUninstall()
		} else {
			runAddonUninstall(body.ID)
		}
	}()
}

// ---------- GitHub URL 跨端 Skill 一键安装与自装技能管理 ----------

const maxCustomSkillBytes = 256 * 1024

var (
	customSkillDirNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-_]{0,63}$`)
	// 仅供单元测试替换 GitHub Raw 根地址，生产默认使用 https://raw.githubusercontent.com
	GitHubSkillRawBaseURL = "https://raw.githubusercontent.com"
)

type customSkillInfo struct {
	Name          string   `json:"name"`
	Title         string   `json:"title"`
	Desc          string   `json:"desc"`
	SourceURL     string   `json:"sourceUrl,omitempty"`
	SyncedClients []string `json:"syncedClients,omitempty"`
}

func sanitizeCustomSkillDirName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, ".git")
	var sb strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('-')
		}
	}
	cleaned := strings.Trim(sb.String(), "-_")
	for strings.Contains(cleaned, "--") {
		cleaned = strings.ReplaceAll(cleaned, "--", "-")
	}
	if len(cleaned) > 64 {
		cleaned = cleaned[:64]
	}
	if !customSkillDirNameRe.MatchString(cleaned) {
		return ""
	}
	return cleaned
}

// resolveGitHubSkillRawCandidates 严格校验 GitHub URL（仅允许 github.com 或 raw.githubusercontent.com），
// 拦截 SSRF、路径穿越与非 GitHub 域名，返回候选 raw SKILL.md 地址与默认目录名。
func resolveGitHubSkillRawCandidates(rawURL string) (candidates []string, defaultName string, err error) {
	s := strings.TrimSpace(rawURL)
	if s == "" || strings.ContainsAny(s, " \t\r\n\x00\\") {
		return nil, "", errors.New("请输入有效的 GitHub Skill 链接")
	}
	u, perr := neturl.Parse(s)
	if perr != nil || u == nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil {
		return nil, "", errors.New("仅允许 https:// 开头的 GitHub 公开链接")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	segs := make([]string, 0, 8)
	for _, seg := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if seg == "" {
			continue
		}
		if seg == "." || seg == ".." || strings.Contains(seg, "..") {
			return nil, "", errors.New("链接路径不允许包含相对路径段")
		}
		segs = append(segs, seg)
	}
	base := strings.TrimRight(effectiveGitHubSkillRawBaseURL(), "/")

	switch host {
	case "raw.githubusercontent.com":
		// /<owner>/<repo>/<branch>/<path...>/SKILL.md
		if len(segs) < 4 || !strings.EqualFold(segs[len(segs)-1], "SKILL.md") {
			return nil, "", errors.New("raw.githubusercontent.com 链接必须指向 SKILL.md 文件")
		}
		nameHint := segs[len(segs)-2]
		if len(segs) == 4 {
			nameHint = segs[1]
		}
		defaultName = sanitizeCustomSkillDirName(nameHint)
		if defaultName == "" {
			defaultName = sanitizeCustomSkillDirName(segs[1])
		}
		candidates = []string{base + "/" + strings.Join(segs, "/")}
		return candidates, defaultName, nil

	case "github.com", "www.github.com":
		if len(segs) < 2 {
			return nil, "", errors.New("GitHub 链接格式应为 https://github.com/<owner>/<repo>")
		}
		owner := segs[0]
		repo := strings.TrimSuffix(segs[1], ".git")
		if len(segs) == 2 {
			defaultName = sanitizeCustomSkillDirName(repo)
			candidates = []string{
				fmt.Sprintf("%s/%s/%s/main/SKILL.md", base, owner, repo),
				fmt.Sprintf("%s/%s/%s/master/SKILL.md", base, owner, repo),
			}
			return candidates, defaultName, nil
		}
		if len(segs) >= 4 && (segs[2] == "blob" || segs[2] == "tree") {
			branch := segs[3]
			rest := segs[4:]
			if segs[2] == "blob" {
				if len(rest) == 0 || !strings.EqualFold(rest[len(rest)-1], "SKILL.md") {
					return nil, "", errors.New("GitHub 文件链接必须指向 SKILL.md")
				}
				nameHint := repo
				if len(rest) >= 2 {
					nameHint = rest[len(rest)-2]
				}
				defaultName = sanitizeCustomSkillDirName(nameHint)
				candidates = []string{fmt.Sprintf("%s/%s/%s/%s/%s", base, owner, repo, branch, strings.Join(rest, "/"))}
				return candidates, defaultName, nil
			}
			// tree/<branch>/<subpath...>
			nameHint := repo
			if len(rest) > 0 {
				nameHint = rest[len(rest)-1]
			}
			defaultName = sanitizeCustomSkillDirName(nameHint)
			relPath := "SKILL.md"
			if len(rest) > 0 {
				relPath = strings.Join(rest, "/") + "/SKILL.md"
			}
			candidates = []string{fmt.Sprintf("%s/%s/%s/%s/%s", base, owner, repo, branch, relPath)}
			return candidates, defaultName, nil
		}
		return nil, "", errors.New("不支持的 GitHub 路径格式，请提供仓库地址或 /tree/ /blob/.../SKILL.md 链接")

	default:
		return nil, "", errors.New("仅允许从 github.com 或 raw.githubusercontent.com 安装 Skill")
	}
}

func parseSkillMarkdownMeta(raw []byte, fallbackName string) (name, title, desc string) {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			t := strings.TrimSpace(lines[i])
			if t == "---" {
				break
			}
			if strings.HasPrefix(t, "name:") {
				name = strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "name:")), `"'`)
			} else if strings.HasPrefix(t, "description:") {
				desc = strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "description:")), `"'`)
			}
		}
	}
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "# ") {
			title = strings.TrimSpace(strings.TrimPrefix(t, "# "))
			break
		}
	}
	if name == "" {
		name = fallbackName
	}
	if title == "" {
		title = name
	}
	return name, title, desc
}

func builtinSkillNameSet() map[string]bool {
	m := map[string]bool{}
	for _, p := range host.AddonCatalog() {
		for _, it := range p.Items {
			if it.Kind == "skill" {
				m[strings.ToLower(it.Name)] = true
			}
		}
	}
	// chrome-devtools 嵌套技能也属于内置包
	if host.AddonsFS() != nil {
		if entries, err := fs.ReadDir(host.AddonsFS(), "assets/addons/plugins/chrome-devtools-plugin/skills"); err == nil {
			for _, ent := range entries {
				if ent.IsDir() {
					m[strings.ToLower(ent.Name())] = true
				}
			}
		}
	}
	return m
}

func CollectCustomSkillsState() []customSkillInfo {
	builtin := builtinSkillNameSet()
	type scanRoot struct {
		label string
		dir   string
	}
	roots := []scanRoot{
		{label: "Antigravity", dir: SkillsRootDir()},
	}
	for _, m := range sharedSkillMirrorTargets() {
		roots = append(roots, scanRoot{label: m.label, dir: m.dir})
	}
	if codexSkills := filepath.Join(clientpaths.CodexHomeDir(), "skills"); codexSkills != "" {
		roots = append(roots, scanRoot{label: "Codex", dir: codexSkills})
	}
	if home := clientpaths.HomeDir(); home != "" {
		roots = append(roots, scanRoot{label: "共享技能", dir: filepath.Join(home, ".agents", "skills")})
	}

	seen := map[string]*customSkillInfo{}
	seenClients := map[string]map[string]bool{}
	seenRoots := map[string]bool{}
	for _, sr := range roots {
		cleanDir := filepath.Clean(strings.TrimSpace(sr.dir))
		if cleanDir == "" || cleanDir == "." || seenRoots[strings.ToLower(cleanDir)] {
			continue
		}
		seenRoots[strings.ToLower(cleanDir)] = true
		entries, err := os.ReadDir(cleanDir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			dirName := ent.Name()
			if strings.HasPrefix(dirName, ".") || builtin[strings.ToLower(dirName)] || !customSkillDirNameRe.MatchString(dirName) {
				continue
			}
			fullDir := filepath.Join(cleanDir, dirName)
			// Follow symlinks/junctions on Windows so linked skills are detected accurately
			st, serr := os.Stat(fullDir)
			if serr != nil || !st.IsDir() {
				continue
			}
			skillPath := filepath.Join(fullDir, "SKILL.md")
			raw, rerr := os.ReadFile(skillPath)
			if rerr != nil || len(raw) == 0 {
				continue
			}
			key := strings.ToLower(dirName)
			if item, ok := seen[key]; ok {
				if !seenClients[key][sr.label] {
					seenClients[key][sr.label] = true
					item.SyncedClients = append(item.SyncedClients, sr.label)
				}
				continue
			}
			_, title, desc := parseSkillMarkdownMeta(raw, dirName)
			srcURL := strings.TrimSpace(fsutil.ReadFileString(filepath.Join(fullDir, ".ohlao-source")))
			item := &customSkillInfo{
				Name:          dirName,
				Title:         title,
				Desc:          desc,
				SourceURL:     srcURL,
				SyncedClients: []string{sr.label},
			}
			seen[key] = item
			seenClients[key] = map[string]bool{sr.label: true}
		}
	}

	out := make([]customSkillInfo, 0, len(seen))
	for _, it := range seen {
		out = append(out, *it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func installCustomSkillFromGitHub(rawURL string) (customSkillInfo, error) {
	candidates, defaultName, err := resolveGitHubSkillRawCandidates(rawURL)
	if err != nil {
		return customSkillInfo{}, err
	}
	client := &http.Client{Timeout: 12 * time.Second}
	var body []byte
	var fetchedURL string
	for _, cand := range candidates {
		req, rerr := http.NewRequest(http.MethodGet, cand, nil)
		if rerr != nil {
			continue
		}
		req.Header.Set("User-Agent", addonHTTPUserAgent())
		resp, derr := client.Do(req)
		if derr != nil {
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxCustomSkillBytes+1))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK && len(data) > 0 {
			if len(data) > maxCustomSkillBytes {
				return customSkillInfo{}, errors.New("SKILL.md 体积超过 256 KB 上限，已拒绝安装")
			}
			body = data
			fetchedURL = cand
			break
		}
	}
	if len(body) == 0 {
		return customSkillInfo{}, errors.New("未能从该 GitHub 地址获取到 SKILL.md，请确认仓库公开且路径正确")
	}
	if !utf8.Valid(body) {
		return customSkillInfo{}, errors.New("下载的 SKILL.md 不是有效的 UTF-8 文本")
	}
	metaName, title, desc := parseSkillMarkdownMeta(body, defaultName)
	dirName := sanitizeCustomSkillDirName(metaName)
	if dirName == "" {
		dirName = defaultName
	}
	if dirName == "" {
		return customSkillInfo{}, errors.New("无法推导合法的技能目录名")
	}

	// 写入主技能目录并跨端镜像同步
	primaryDir := filepath.Join(SkillsRootDir(), dirName)
	if err := fsutil.AtomicWriteFile(filepath.Join(primaryDir, "SKILL.md"), body, 0o644); err != nil {
		return customSkillInfo{}, err
	}
	_ = fsutil.AtomicWriteFile(filepath.Join(primaryDir, ".ohlao-source"), []byte(strings.TrimSpace(rawURL)+"\n"), 0o644)

	synced := []string{"Antigravity"}
	for _, m := range sharedSkillMirrorTargets() {
		if m.alwaysCreate || fsutil.Exists(filepath.Dir(m.dir)) {
			if err := fsutil.AtomicWriteFile(filepath.Join(m.dir, dirName, "SKILL.md"), body, 0o644); err == nil {
				synced = append(synced, m.label)
			}
		}
	}
	_ = fetchedURL
	return customSkillInfo{
		Name:          dirName,
		Title:         title,
		Desc:          desc,
		SourceURL:     strings.TrimSpace(rawURL),
		SyncedClients: synced,
	}, nil
}

func uninstallCustomSkill(name string) error {
	clean := strings.TrimSpace(name)
	if !customSkillDirNameRe.MatchString(clean) || strings.Contains(clean, "..") {
		return errors.New("非法的技能名称")
	}
	if builtinSkillNameSet()[strings.ToLower(clean)] {
		return errors.New("内置技能包请使用对应技能包卸载按钮")
	}
	primaryDir := filepath.Join(SkillsRootDir(), clean)
	if !fsutil.Exists(primaryDir) {
		return errors.New("未找到该自装技能")
	}
	if err := os.RemoveAll(primaryDir); err != nil {
		return err
	}
	for _, m := range sharedSkillMirrorTargets() {
		_ = os.RemoveAll(filepath.Join(m.dir, clean))
	}
	return nil
}

func HandleAddonInstallGitHub(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		URL string `json:"url"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	info, err := installCustomSkillFromGitHub(req.URL)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	host.EmitLog("已安装 GitHub 技能 "+info.Name+" 并同步至 "+strings.Join(info.SyncedClients, "、"), "ok")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"skill":        info,
		"customSkills": CollectCustomSkillsState(),
	})
}

func HandleAddonUninstallCustom(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Name string `json:"name"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	if err := uninstallCustomSkill(req.Name); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	host.EmitLog("已卸载自装技能 "+strings.TrimSpace(req.Name), "dim")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"name":         strings.TrimSpace(req.Name),
		"customSkills": CollectCustomSkillsState(),
	})
}

func HandleAddonOpenDir(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Path string `json:"path"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	want := filepath.Clean(strings.TrimSpace(req.Path))
	if want == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少插件目录路径"})
		return
	}
	allowed := ""
	for _, p := range CollectLocalClientPlugins() {
		if strings.EqualFold(filepath.Clean(p.Path), want) {
			allowed = p.Path
			break
		}
	}
	if allowed == "" {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "该目录不在已发现插件列表中"})
		return
	}
	if !textutil.IsRunningUnderGoTest() {
		host.OpenFolder(allowed)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "dir": allowed})
}
