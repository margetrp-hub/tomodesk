package addons

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ohlao/tomodesk/internal/core/clientpaths"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
)

// SkillMatrixClient describes one AI client column in the cross-client Skills sync matrix.
type SkillMatrixClient struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ShortName  string `json:"shortName"`
	Dir        string `json:"dir"`
	Installed  bool   `json:"installed"`
	SkillCount int    `json:"skillCount"`
}

// SkillMatrixRow represents one discovered skill across all clients with drift detection.
type SkillMatrixRow struct {
	Name          string          `json:"name"`
	Title         string          `json:"title"`
	Desc          string          `json:"desc"`
	SourceURL     string          `json:"sourceUrl,omitempty"`
	Clients       map[string]bool `json:"clients"`
	SharedClients map[string]bool `json:"sharedClients,omitempty"`
	DriftClients  []string        `json:"driftClients,omitempty"`
	HasDrift      bool            `json:"hasDrift,omitempty"`
	SyncedCount   int             `json:"syncedCount"`
	Installed     bool            `json:"installed"`
}

// SkillsShItem represents one search result from https://skills.sh/api/search.
type SkillsShItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Source     string `json:"source"`
	SkillID    string `json:"skillId"`
	Installs   int    `json:"installs"`
	InstallURL string `json:"installUrl"`
	RepoURL    string `json:"repoUrl"`
	Installed  bool   `json:"installed"`
}

type skillClientDef struct {
	id        string
	name      string
	shortName string
	dirFn     func() string
	existsFn  func() bool
}

func skillMatrixClientDefs() []skillClientDef {
	home := clientpaths.HomeDir()
	return []skillClientDef{
		{
			id: "claude", name: "Claude Code", shortName: "Claude",
			dirFn:    func() string { return filepath.Join(home, ".claude", "skills") },
			existsFn: func() bool { return fsutil.Exists(filepath.Join(home, ".claude")) },
		},
		{
			id: "codex", name: "Codex", shortName: "Codex",
			dirFn:    func() string { return filepath.Join(clientpaths.CodexHomeDir(), "skills") },
			existsFn: func() bool { return fsutil.Exists(clientpaths.CodexHomeDir()) },
		},
		{
			id: "antigravity", name: "Antigravity", shortName: "AG",
			dirFn:    func() string { return SkillsRootDir() },
			existsFn: func() bool { return host.ResolveAGDir != nil && host.ResolveAGDir() != "" || fsutil.Exists(filepath.Join(home, ".gemini")) },
		},
		{
			id: "opencode", name: "OpenCode", shortName: "OpenCode",
			dirFn:    func() string { return filepath.Join(home, ".config", "opencode", "skills") },
			existsFn: func() bool { return fsutil.Exists(filepath.Join(home, ".config", "opencode")) },
		},
		{
			id: "cursor", name: "Cursor", shortName: "Cursor",
			dirFn:    func() string { return filepath.Join(home, ".cursor", "skills") },
			existsFn: func() bool { return fsutil.Exists(filepath.Join(home, ".cursor")) },
		},
		{
			id: "vscode", name: "VS Code", shortName: "VS Code",
			dirFn:    func() string { return filepath.Join(home, ".vscode", "skills") },
			existsFn: func() bool { return fsutil.Exists(filepath.Join(home, ".vscode")) },
		},
		{
			id: "windsurf", name: "Windsurf", shortName: "Windsurf",
			dirFn:    func() string { return filepath.Join(home, ".codeium", "windsurf", "skills") },
			existsFn: func() bool { return fsutil.Exists(filepath.Join(home, ".codeium", "windsurf")) },
		},
		{
			id: "gemini", name: "Gemini CLI", shortName: "Gemini",
			dirFn:    func() string { return filepath.Join(home, ".gemini", "skills") },
			existsFn: func() bool { return fsutil.Exists(filepath.Join(home, ".gemini")) },
		},
	}
}

func sharedAgentsSkillsDir() string {
	home := clientpaths.HomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".agents", "skills")
}

func hashBytesShort(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// CollectSkillsMatrixState scans all client skill directories plus the shared ~/.agents/skills pool
// and computes exact per-client sync status and content drift across clients.
func CollectSkillsMatrixState() ([]SkillMatrixRow, []SkillMatrixClient, int) {
	defs := skillMatrixClientDefs()
	clients := make([]SkillMatrixClient, 0, len(defs))
	for _, d := range defs {
		dir := strings.TrimSpace(d.dirFn())
		clients = append(clients, SkillMatrixClient{
			ID:        d.id,
			Name:      d.name,
			ShortName: d.shortName,
			Dir:       dir,
			Installed: d.existsFn(),
		})
	}

	// Scan shared ~/.agents/skills first to tag shared-pool skills
	sharedHashes := map[string]string{}
	sharedMeta := map[string]struct {
		name, title, desc, srcURL string
	}{}
	if sharedDir := sharedAgentsSkillsDir(); sharedDir != "" {
		if entries, err := os.ReadDir(sharedDir); err == nil {
			for _, ent := range entries {
				dn := ent.Name()
				if strings.HasPrefix(dn, ".") || !customSkillDirNameRe.MatchString(dn) {
					continue
				}
				raw, rerr := os.ReadFile(filepath.Join(sharedDir, dn, "SKILL.md"))
				if rerr != nil || len(raw) == 0 {
					continue
				}
				key := strings.ToLower(dn)
				sharedHashes[key] = hashBytesShort(raw)
				_, title, desc := parseSkillMarkdownMeta(raw, dn)
				srcURL := strings.TrimSpace(fsutil.ReadFileString(filepath.Join(sharedDir, dn, ".ohlao-source")))
				sharedMeta[key] = struct{ name, title, desc, srcURL string }{dn, title, desc, srcURL}
			}
		}
	}

	type rowState struct {
		row       *SkillMatrixRow
		hashes    map[string]string
		canonHash string
	}
	rows := map[string]*rowState{}

	ensureRow := func(dirName string, raw []byte, fullDir string) *rowState {
		key := strings.ToLower(dirName)
		if rs, ok := rows[key]; ok {
			return rs
		}
		_, title, desc := parseSkillMarkdownMeta(raw, dirName)
		srcURL := strings.TrimSpace(fsutil.ReadFileString(filepath.Join(fullDir, ".ohlao-source")))
		rs := &rowState{
			row: &SkillMatrixRow{
				Name:          dirName,
				Title:         title,
				Desc:          desc,
				SourceURL:     srcURL,
				Clients:       map[string]bool{},
				SharedClients: map[string]bool{},
			},
			hashes:    map[string]string{},
			canonHash: hashBytesShort(raw),
		}
		rows[key] = rs
		return rs
	}

	for ci := range clients {
		c := &clients[ci]
		if c.Dir == "" {
			continue
		}
		entries, err := os.ReadDir(c.Dir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			dn := ent.Name()
			if strings.HasPrefix(dn, ".") || !customSkillDirNameRe.MatchString(dn) {
				continue
			}
			fullDir := filepath.Join(c.Dir, dn)
			st, serr := os.Stat(fullDir)
			if serr != nil || !st.IsDir() {
				continue
			}
			raw, rerr := os.ReadFile(filepath.Join(fullDir, "SKILL.md"))
			if rerr != nil || len(raw) == 0 {
				continue
			}
			rs := ensureRow(dn, raw, fullDir)
			rs.row.Clients[c.ID] = true
			rs.hashes[c.ID] = hashBytesShort(raw)
			c.SkillCount++
		}
	}

	// Ensure shared-only skills (present in ~/.agents/skills) are also surfaced
	sharedDir := sharedAgentsSkillsDir()
	for key, meta := range sharedMeta {
		rs, exists := rows[key]
		if !exists {
			rs = &rowState{
				row: &SkillMatrixRow{
					Name:          meta.name,
					Title:         meta.title,
					Desc:          meta.desc,
					SourceURL:     meta.srcURL,
					Clients:       map[string]bool{},
					SharedClients: map[string]bool{},
				},
				hashes:    map[string]string{},
				canonHash: sharedHashes[key],
			}
			rows[key] = rs
		}
		// Clients that natively read ~/.agents/skills without requiring a duplicate copy
		if sharedDir != "" {
			for _, sharedCID := range []string{"codex", "antigravity", "cursor", "vscode"} {
				if !rs.row.Clients[sharedCID] {
					rs.row.SharedClients[sharedCID] = true
				}
			}
		}
	}

	out := make([]SkillMatrixRow, 0, len(rows))
	driftCount := 0
	for _, rs := range rows {
		rs.row.SyncedCount = len(rs.row.Clients)
		rs.row.Installed = rs.row.SyncedCount > 0 || len(rs.row.SharedClients) > 0
		if len(rs.hashes) >= 2 {
			// Compare against canonical hash; mark divergent clients
			ref := rs.canonHash
			for cid, h := range rs.hashes {
				if h != ref {
					rs.row.DriftClients = append(rs.row.DriftClients, cid)
				}
			}
			if len(rs.row.DriftClients) > 0 {
				sort.Strings(rs.row.DriftClients)
				rs.row.HasDrift = true
				driftCount++
			}
		}
		if len(rs.row.SharedClients) == 0 {
			rs.row.SharedClients = nil
		}
		out = append(out, *rs.row)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, clients, driftCount
}

func findCanonicalSkillDir(skillName string) string {
	safe := sanitizeCustomSkillDirName(skillName)
	if safe == "" {
		return ""
	}
	for _, d := range skillMatrixClientDefs() {
		cand := filepath.Join(d.dirFn(), safe)
		if fsutil.Exists(filepath.Join(cand, "SKILL.md")) {
			return cand
		}
	}
	if shared := sharedAgentsSkillsDir(); shared != "" {
		cand := filepath.Join(shared, safe)
		if fsutil.Exists(filepath.Join(cand, "SKILL.md")) {
			return cand
		}
	}
	return ""
}

func copySkillDirBounded(srcDir, dstDir string) error {
	const maxFiles = 64
	const maxTotalBytes = 2 * 1024 * 1024
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	filesCopied := 0
	var totalBytes int64
	return filepath.WalkDir(srcDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		// Never traverse symlinks or hidden VCS dirs
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			if strings.EqualFold(d.Name(), ".git") || strings.EqualFold(d.Name(), "node_modules") {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dstDir, rel), 0o755)
		}
		filesCopied++
		if filesCopied > maxFiles {
			return errors.New("技能目录文件数超过 64 个上限")
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		totalBytes += info.Size()
		if totalBytes > maxTotalBytes {
			return errors.New("技能目录总大小超过 2 MB 上限")
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		return fsutil.AtomicWriteFile(filepath.Join(dstDir, rel), data, 0o644)
	})
}

func HandleSkillsMatrix(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	skills, clients, driftCount := CollectSkillsMatrixState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"clients":    clients,
		"skills":     skills,
		"driftCount": driftCount,
	})
}

func HandleSkillsToggle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Name    string `json:"name"`
		Client  string `json:"client"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	safeName := sanitizeCustomSkillDirName(req.Name)
	if safeName == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "技能名称无效"})
		return
	}
	var targetDir string
	for _, d := range skillMatrixClientDefs() {
		if d.id == strings.ToLower(strings.TrimSpace(req.Client)) {
			targetDir = d.dirFn()
			break
		}
	}
	if targetDir == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的目标客户端"})
		return
	}

	dstDir := filepath.Join(targetDir, safeName)
	if req.Enabled {
		srcDir := findCanonicalSkillDir(safeName)
		if srcDir == "" {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到技能源文件目录"})
			return
		}
		if !strings.EqualFold(filepath.Clean(srcDir), filepath.Clean(dstDir)) {
			if err := copySkillDirBounded(srcDir, dstDir); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
	} else {
		// Prevent accidentally destroying the only copy on disk unless user uses explicit Uninstall
		skills, _, _ := CollectSkillsMatrixState()
		otherCopyExists := false
		for _, sk := range skills {
			if strings.EqualFold(sk.Name, safeName) {
				for cid := range sk.Clients {
					if cid != strings.ToLower(strings.TrimSpace(req.Client)) {
						otherCopyExists = true
						break
					}
				}
				if len(sk.SharedClients) > 0 {
					otherCopyExists = true
				}
			}
		}
		if !otherCopyExists {
			// Preserve a backup copy in ~/.agents/skills so turning off the last toggle doesn't lose the skill
			if shared := sharedAgentsSkillsDir(); shared != "" && fsutil.Exists(filepath.Join(dstDir, "SKILL.md")) {
				_ = copySkillDirBounded(dstDir, filepath.Join(shared, safeName))
			}
		}
		if fsutil.Exists(dstDir) {
			if err := RemoveTargetSafe(dstDir); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
	}

	skills, clients, driftCount := CollectSkillsMatrixState()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"clients":    clients,
		"skills":     skills,
		"driftCount": driftCount,
	})
}

func HandleAddonInstallLocal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Path    string   `json:"path"`
		Clients []string `json:"clients"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	rawPath := strings.TrimSpace(strings.Trim(req.Path, `"'`))
	if rawPath == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请输入本机技能文件夹或 SKILL.md 路径"})
		return
	}
	clean := filepath.Clean(rawPath)
	st, err := os.Stat(clean)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "路径不存在或无法读取"})
		return
	}
	srcDir := clean
	if !st.IsDir() {
		if !strings.EqualFold(filepath.Base(clean), "SKILL.md") {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请选择包含 SKILL.md 的目录或 SKILL.md 文件本身"})
			return
		}
		srcDir = filepath.Dir(clean)
	}
	skillMD := filepath.Join(srcDir, "SKILL.md")
	rawMD, rerr := os.ReadFile(skillMD)
	if rerr != nil || len(rawMD) == 0 || !utf8.Valid(rawMD) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "目录中缺少有效的 UTF-8 编码 SKILL.md"})
		return
	}
	dirName := sanitizeCustomSkillDirName(filepath.Base(srcDir))
	if dirName == "" {
		metaName, _, _ := parseSkillMarkdownMeta(rawMD, "local-skill")
		dirName = sanitizeCustomSkillDirName(metaName)
	}
	if dirName == "" {
		dirName = "local-skill"
	}

	defs := skillMatrixClientDefs()
	wantSet := map[string]bool{}
	for _, c := range req.Clients {
		if lc := strings.ToLower(strings.TrimSpace(c)); lc != "" {
			wantSet[lc] = true
		}
	}
	synced := []string{}
	for _, d := range defs {
		if len(wantSet) > 0 {
			if !wantSet[d.id] {
				continue
			}
		} else if !d.existsFn() {
			continue
		}
		dst := filepath.Join(d.dirFn(), dirName)
		if strings.EqualFold(filepath.Clean(srcDir), filepath.Clean(dst)) {
			synced = append(synced, d.name)
			continue
		}
		if err := copySkillDirBounded(srcDir, dst); err == nil {
			synced = append(synced, d.name)
		}
	}
	if len(synced) == 0 {
		// Always sync into Antigravity skills root as baseline if no client detected
		dst := filepath.Join(SkillsRootDir(), dirName)
		if err := copySkillDirBounded(srcDir, dst); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		synced = append(synced, "Antigravity")
	}
	_, title, desc := parseSkillMarkdownMeta(rawMD, dirName)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok": true,
		"skill": customSkillInfo{
			Name:          dirName,
			Title:         title,
			Desc:          desc,
			SyncedClients: synced,
		},
	})
}

var (
	skillsShBaseURL = "https://skills.sh"
	skillsShCacheMu sync.Mutex
	skillsShCache   = map[string]struct {
		at    time.Time
		items []SkillsShItem
	}{}
)

func HandleSkillsMarketSearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		q = "agent"
	}
	cacheKey := strings.ToLower(q)
	refresh := r.URL.Query().Get("refresh") == "1"

	var rawItems []SkillsShItem
	if !refresh {
		skillsShCacheMu.Lock()
		if ent, ok := skillsShCache[cacheKey]; ok && time.Since(ent.at) < 5*time.Minute {
			rawItems = append([]SkillsShItem(nil), ent.items...)
		}
		skillsShCacheMu.Unlock()
	}

	if rawItems == nil {
		apiURL := fmt.Sprintf("%s/api/search?q=%s&limit=20", strings.TrimRight(skillsShBaseURL, "/"), neturl.QueryEscape(q))
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, apiURL, nil)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		req.Header.Set("User-Agent", addonHTTPUserAgent())
		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "连接 skills.sh 失败：" + err.Error(), "items": []SkillsShItem{}})
			return
		}
		defer resp.Body.Close()
		var parsed struct {
			Skills []struct {
				ID       string `json:"id"`
				Source   string `json:"source"`
				SkillID  string `json:"skillId"`
				Name     string `json:"name"`
				Installs int    `json:"installs"`
			} `json:"skills"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&parsed); err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "解析 skills.sh 响应失败", "items": []SkillsShItem{}})
			return
		}
		rawItems = make([]SkillsShItem, 0, len(parsed.Skills))
		for _, it := range parsed.Skills {
			src := strings.Trim(strings.TrimSpace(it.Source), "/")
			sid := strings.Trim(strings.TrimSpace(it.SkillID), "/")
			name := strings.TrimSpace(it.Name)
			if name == "" {
				name = sid
			}
			// Only expose installable GitHub owner/repo sources cleanly
			installURL := ""
			repoURL := ""
			if strings.Count(src, "/") == 1 && !strings.Contains(src, ".") {
				repoURL = "https://github.com/" + src
				if sid != "" {
					installURL = fmt.Sprintf("https://github.com/%s/tree/main/skills/%s", src, sid)
				} else {
					installURL = repoURL
				}
			}
			rawItems = append(rawItems, SkillsShItem{
				ID:         it.ID,
				Name:       name,
				Source:     src,
				SkillID:    sid,
				Installs:   it.Installs,
				InstallURL: installURL,
				RepoURL:    repoURL,
			})
		}
		skillsShCacheMu.Lock()
		skillsShCache[cacheKey] = struct {
			at    time.Time
			items []SkillsShItem
		}{at: time.Now(), items: rawItems}
		skillsShCacheMu.Unlock()
	}

	// Mark already-installed skills against current disk scan
	localSkills, _, _ := CollectSkillsMatrixState()
	localSet := map[string]bool{}
	for _, sk := range localSkills {
		localSet[strings.ToLower(sk.Name)] = true
	}
	out := make([]SkillsShItem, len(rawItems))
	for i, it := range rawItems {
		it.Installed = localSet[strings.ToLower(it.SkillID)] || localSet[strings.ToLower(it.Name)]
		out[i] = it
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    true,
		"query": q,
		"items": out,
	})
}
