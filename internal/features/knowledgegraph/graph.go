package knowledgegraph

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/security"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/memory"
)

// ---------- 类 Obsidian 知识图谱聚合引擎（共享图谱 + 各端原生记忆 + 全局规则 + 本地 Markdown/Obsidian 知识库） ----------

const (
	kgMaxVaultFiles     = 450
	kgMaxReadBytes      = 128 * 1024
	kgMaxParseScanBytes = 64 * 1024
)

var (
	UUIDStemRe      = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	kgRolloutPrefRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}-[A-Za-z0-9]{3,8}-`)
	kgSkipVaultDir  = map[string]bool{
		".git": true, ".obsidian": true, ".trash": true, ".vscode": true, ".idea": true,
		"node_modules": true, "dist": true, "build": true, ".next": true, "target": true,
		"__pycache__": true, ".venv": true, "venv": true, "vendor": true, "lab": true,
		".system_generated": true, "cache": true, "tmp": true, ".tmp": true,
	}
)

type Node struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Group     string   `json:"group"` // "shared" | "native" | "rules" | "vault" | "tag" | "hub"
	Subgroup  string   `json:"subgroup,omitempty"`
	Path      string   `json:"path,omitempty"`
	RelPath   string   `json:"relPath,omitempty"`
	VaultName string   `json:"vaultName,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	SizeBytes int64    `json:"sizeBytes,omitempty"`
	UpdatedAt int64    `json:"updatedAt,omitempty"`
	Degree    int      `json:"degree"`
	ObsCount  int      `json:"obsCount,omitempty"`
}

type Edge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label,omitempty"`
	Kind   string `json:"kind"` // "wikilink" | "mdlink" | "relation" | "tag" | "cluster" | "mention"
}

type VaultInfo struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Exists    bool   `json:"exists"`
	NoteCount int    `json:"noteCount"`
}

type Snapshot struct {
	Nodes  []Node          `json:"nodes"`
	Edges  []Edge          `json:"edges"`
	Vaults []VaultInfo     `json:"vaults"`
	Tags   []TagStat       `json:"tags"`
	Stats  map[string]any  `json:"stats"`
	byID   map[string]Node // internal whitelist lookup
}

type TagStat struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

type kgParsedMarkdown = ParsedMarkdown

func configuredKnowledgeVaults() []string {
	raw := append([]string(nil), host.SettingsSnapshot().KnowledgeVaults...)
	if len(raw) == 0 {
		return []string{}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		clean, err := security.ValidateCustomWorkspaceDirInput(d)
		if err != nil {
			continue
		}
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, clean)
	}
	return out
}

func kgShortHash(s string) string {
	h := sha1.Sum([]byte(strings.ToLower(filepath.Clean(s))))
	return hex.EncodeToString(h[:6])
}

func parseMarkdownMetadata(raw, fallbackTitle string) kgParsedMarkdown {
	return ParseMarkdown(raw, fallbackTitle)
}

type kgFileEntry struct {
	nodeID    string
	group     string
	subgroup  string
	vaultRoot string
	vaultName string
	path      string
	relPath   string
	baseStem  string
	meta      kgParsedMarkdown
}

func scanVaultMarkdownFiles(vaultRoot string, limit int) []string {
	rootInfo, err := os.Lstat(vaultRoot)
	if err != nil || !rootInfo.IsDir() || memory.IsSymlinkOrReparse(rootInfo) {
		return nil
	}
	type cand struct {
		path  string
		mtime int64
	}
	found := make([]cand, 0, 128)
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > 6 || len(found) >= limit*2 {
			return
		}
		ents, rerr := os.ReadDir(dir)
		if rerr != nil {
			return
		}
		for _, ent := range ents {
			name := ent.Name()
			if strings.HasPrefix(name, ".") && name != ".wiki-schema.md" {
				continue
			}
			full := filepath.Join(dir, name)
			info, lerr := os.Lstat(full)
			if lerr != nil || memory.IsSymlinkOrReparse(info) {
				continue
			}
			if info.IsDir() {
				if kgSkipVaultDir[strings.ToLower(name)] {
					continue
				}
				walk(full, depth+1)
				continue
			}
			low := strings.ToLower(name)
			if strings.HasSuffix(low, ".md") || strings.HasSuffix(low, ".markdown") {
				if info.Size() > 0 && info.Size() <= 2*1024*1024 {
					found = append(found, cand{path: full, mtime: info.ModTime().Unix()})
				}
			}
		}
	}
	walk(vaultRoot, 0)
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].mtime != found[j].mtime {
			return found[i].mtime > found[j].mtime
		}
		return found[i].path < found[j].path
	})
	if len(found) > limit {
		found = found[:limit]
	}
	out := make([]string, len(found))
	for i, c := range found {
		out[i] = c.path
	}
	return out
}

func buildKnowledgeGraphSnapshot() Snapshot {
	nodes := make([]Node, 0, 128)
	edges := make([]Edge, 0, 256)
	byID := map[string]Node{}
	edgeSeen := map[string]bool{}

	addNode := func(n Node) {
		if _, exists := byID[n.ID]; exists {
			return
		}
		byID[n.ID] = n
		nodes = append(nodes, n)
	}
	addEdge := func(src, dst, label, kind string) {
		if src == "" || dst == "" || src == dst {
			return
		}
		if _, ok1 := byID[src]; !ok1 {
			return
		}
		if _, ok2 := byID[dst]; !ok2 {
			return
		}
		// Deduplicate undirected for tag/cluster/mention, directed for link/relation
		key := src + "->" + dst + "|" + kind
		if kind == "tag" || kind == "cluster" {
			if src > dst {
				key = dst + "<->" + src + "|" + kind
			} else {
				key = src + "<->" + dst + "|" + kind
			}
		}
		if edgeSeen[key] {
			return
		}
		edgeSeen[key] = true
		edges = append(edges, Edge{
			ID:     fmt.Sprintf("e%d", len(edges)+1),
			Source: src,
			Target: dst,
			Label:  label,
			Kind:   kind,
		})
	}

	// Lookup indexes for [[wikilink]] and relative .md link resolution
	byAbsPath := map[string]string{}
	byStem := map[string]string{}
	byRelNoExt := map[string]string{}
	byLabelLow := map[string]string{}
	fileEntries := make([]kgFileEntry, 0, 128)

	registerLookup := func(nodeID, absPath, relPath, label string) {
		if absPath != "" {
			byAbsPath[strings.ToLower(filepath.Clean(absPath))] = nodeID
		}
		stem := strings.TrimSuffix(filepath.Base(absPath), filepath.Ext(absPath))
		if stem != "" {
			low := strings.ToLower(stem)
			if _, ok := byStem[low]; !ok {
				byStem[low] = nodeID
			}
		}
		if relPath != "" {
			rNoExt := strings.ToLower(strings.TrimSuffix(filepath.ToSlash(relPath), filepath.Ext(relPath)))
			if _, ok := byRelNoExt[rNoExt]; !ok {
				byRelNoExt[rNoExt] = nodeID
			}
		}
		if label != "" {
			low := strings.ToLower(strings.TrimSpace(label))
			if _, ok := byLabelLow[low]; !ok {
				byLabelLow[low] = nodeID
			}
		}
	}

	// 1. Shared Knowledge Graph Entities & Relations
	memory.MemoryHubMu.Lock()
	sharedEnts, sharedRels, _, _ := memory.ReadSharedMemoryGraphDoc()
	memory.MemoryHubMu.Unlock()

	sharedHubID := "hub:shared"
	if len(sharedEnts) > 0 {
		addNode(Node{
			ID:       sharedHubID,
			Label:    "跨端共享图谱",
			Group:    "hub",
			Subgroup: "shared",
			Summary:  "跨 6 个 AI 客户端共享的本地持久化知识图谱",
		})
	}
	for _, ent := range sharedEnts {
		nid := "shared:" + ent.Name
		summary := ""
		if len(ent.Observations) > 0 {
			summary = ent.Observations[0]
		}
		tags := []string{}
		if strings.TrimSpace(ent.EntityType) != "" {
			tags = append(tags, ent.EntityType)
		}
		addNode(Node{
			ID:       nid,
			Label:    ent.Name,
			Group:    "shared",
			Subgroup: textutil.FirstNonEmpty(ent.EntityType, "note"),
			Path:     memory.SharedMemoryGraphFilePath(),
			Tags:     tags,
			Summary:  summary,
			ObsCount: len(ent.Observations),
		})
		registerLookup(nid, "", "", ent.Name)
	}
	for _, rel := range sharedRels {
		srcID := "shared:" + rel.From
		dstID := "shared:" + rel.To
		addEdge(srcID, dstID, rel.RelationType, "relation")
	}
	// Connect isolated shared entities to shared hub if they have no custom relations
	sharedHasRel := map[string]bool{}
	for _, rel := range sharedRels {
		sharedHasRel["shared:"+rel.From] = true
		sharedHasRel["shared:"+rel.To] = true
	}
	for _, ent := range sharedEnts {
		nid := "shared:" + ent.Name
		if !sharedHasRel[nid] {
			addEdge(sharedHubID, nid, ent.EntityType, "cluster")
		}
	}

	// 2. Native Per-Client Persistent Memories
	_, nativeItems := memory.CollectNativeMemoryFiles()
	clientHubCreated := map[string]string{}
	ensureClientHub := func(cid, cname string) string {
		if hid, ok := clientHubCreated[cid]; ok {
			return hid
		}
		hid := "hub:client:" + cid
		addNode(Node{
			ID:       hid,
			Label:    cname,
			Group:    "hub",
			Subgroup: cid,
			Summary:  cname + " 本地记忆与全局规则枢纽",
		})
		clientHubCreated[cid] = hid
		return hid
	}

	for _, it := range nativeItems {
		// 跳过 Antigravity 内部会话标注 .pbtxt 与纯 UUID 元数据，保持知识图谱仅收录人类可读知识文档
		lowName := strings.ToLower(it.Name)
		if it.Kind == "annotation" || strings.HasSuffix(lowName, ".pbtxt") {
			continue
		}
		stem := strings.TrimSuffix(it.Name, filepath.Ext(it.Name))
		if UUIDStemRe.MatchString(stem) {
			continue
		}
		cleanStem := kgRolloutPrefRe.ReplaceAllString(stem, "")
		cleanStem = strings.ReplaceAll(cleanStem, "_", " ")
		if strings.TrimSpace(cleanStem) == "" {
			cleanStem = stem
		}
		nid := "native:" + kgShortHash(it.Path)
		raw := ""
		if b, err := os.ReadFile(it.Path); err == nil {
			if len(b) > kgMaxParseScanBytes {
				b = b[:kgMaxParseScanBytes]
			}
			raw = string(b)
		}
		meta := parseMarkdownMetadata(raw, cleanStem)
		addNode(Node{
			ID:        nid,
			Label:     meta.Title,
			Group:     "native",
			Subgroup:  it.ClientID,
			Path:      it.Path,
			RelPath:   it.RelPath,
			VaultName: it.ClientName,
			Tags:      meta.Tags,
			Summary:   meta.Summary,
			SizeBytes: it.SizeBytes,
			UpdatedAt: it.UpdatedAt,
		})
		registerLookup(nid, it.Path, it.RelPath, meta.Title)
		fileEntries = append(fileEntries, kgFileEntry{
			nodeID: nid, group: "native", subgroup: it.ClientID,
			path: it.Path, relPath: it.RelPath, baseStem: stem, meta: meta,
		})
		hid := ensureClientHub(it.ClientID, it.ClientName)
		addEdge(hid, nid, it.Kind, "cluster")
	}

	// 3. Global Rules per Client (only existing files)
	for _, rt := range memory.CollectMemoryRuleTargets() {
		if rt.SizeBytes <= 0 || !fsutil.Exists(rt.Path) {
			continue
		}
		nid := "rule:" + rt.ID
		raw := fsutil.ReadFileString(rt.Path)
		stem := strings.TrimSuffix(filepath.Base(rt.Path), filepath.Ext(rt.Path))
		meta := parseMarkdownMetadata(raw, rt.Name+" · "+filepath.Base(rt.Path))
		label := rt.Name + " (" + filepath.Base(rt.Path) + ")"
		addNode(Node{
			ID:        nid,
			Label:     label,
			Group:     "rules",
			Subgroup:  rt.ID,
			Path:      rt.Path,
			RelPath:   filepath.Base(rt.Path),
			VaultName: rt.Name,
			Tags:      meta.Tags,
			Summary:   meta.Summary,
			SizeBytes: rt.SizeBytes,
			UpdatedAt: rt.UpdatedAt,
		})
		registerLookup(nid, rt.Path, filepath.Base(rt.Path), stem)
		fileEntries = append(fileEntries, kgFileEntry{
			nodeID: nid, group: "rules", subgroup: rt.ID,
			path: rt.Path, relPath: filepath.Base(rt.Path), baseStem: stem, meta: meta,
		})
		hid := ensureClientHub(rt.ID, rt.Name)
		addEdge(hid, nid, "rules", "cluster")
	}

	// 4. Built-in Persistent Memory Vault + User-Mounted Local Markdown / Obsidian Vaults
	vaultDirs := make([]string, 0, 4)
	builtinVault := memory.VaultDir()
	if st, err := os.Stat(builtinVault); err == nil && st.IsDir() {
		vaultDirs = append(vaultDirs, builtinVault)
	}
	for _, d := range configuredKnowledgeVaults() {
		if !strings.EqualFold(filepath.Clean(d), filepath.Clean(builtinVault)) {
			vaultDirs = append(vaultDirs, d)
		}
	}
	vaultInfos := make([]VaultInfo, 0, len(vaultDirs))
	remainingBudget := kgMaxVaultFiles
	for _, vDir := range vaultDirs {
		st, err := os.Stat(vDir)
		vName := filepath.Base(vDir)
		if strings.EqualFold(filepath.Clean(vDir), filepath.Clean(builtinVault)) {
			vName = "持久记忆库"
		} else if vName == "" || vName == "." || vName == string(filepath.Separator) {
			vName = vDir
		}
		info := VaultInfo{Path: vDir, Name: vName, Exists: err == nil && st.IsDir()}
		if info.Exists && remainingBudget > 0 {
			files := scanVaultMarkdownFiles(vDir, remainingBudget)
			info.NoteCount = len(files)
			remainingBudget -= len(files)

			vaultHubID := "hub:vault:" + kgShortHash(vDir)
			addNode(Node{
				ID:        vaultHubID,
				Label:     vName,
				Group:     "hub",
				Subgroup:  "vault",
				Path:      vDir,
				VaultName: vName,
				Summary:   fmt.Sprintf("本地知识库 · %d 篇 Markdown 文档", len(files)),
			})

			folderHubs := map[string]string{}
			for _, f := range files {
				fst, ferr := os.Stat(f)
				if ferr != nil {
					continue
				}
				rel, rerr := filepath.Rel(vDir, f)
				if rerr != nil {
					rel = filepath.Base(f)
				}
				relSlash := filepath.ToSlash(rel)
				nid := "vault:" + kgShortHash(f)
				raw := ""
				if b, berr := os.ReadFile(f); berr == nil {
					if len(b) > kgMaxParseScanBytes {
						b = b[:kgMaxParseScanBytes]
					}
					raw = string(b)
				}
				stem := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
				meta := parseMarkdownMetadata(raw, stem)
				addNode(Node{
					ID:        nid,
					Label:     meta.Title,
					Group:     "vault",
					Subgroup:  vName,
					Path:      f,
					RelPath:   relSlash,
					VaultName: vName,
					Tags:      meta.Tags,
					Summary:   meta.Summary,
					SizeBytes: fst.Size(),
					UpdatedAt: fst.ModTime().Unix(),
				})
				registerLookup(nid, f, relSlash, meta.Title)
				fileEntries = append(fileEntries, kgFileEntry{
					nodeID: nid, group: "vault", subgroup: vName,
					vaultRoot: vDir, vaultName: vName,
					path: f, relPath: relSlash, baseStem: stem, meta: meta,
				})

				// Connect top-level folder hubs so vault hierarchy forms natural Obsidian clusters
				parts := strings.Split(relSlash, "/")
				if len(parts) >= 2 {
					topDir := parts[0]
					fKey := vDir + "|" + strings.ToLower(topDir)
					fHubID, ok := folderHubs[fKey]
					if !ok {
						fHubID = "hub:dir:" + kgShortHash(fKey)
						folderHubs[fKey] = fHubID
						addNode(Node{
							ID:        fHubID,
							Label:     topDir,
							Group:     "hub",
							Subgroup:  "folder",
							Path:      filepath.Join(vDir, topDir),
							VaultName: vName,
							Summary:   vName + " / " + topDir + " 分区",
						})
						addEdge(vaultHubID, fHubID, "dir", "cluster")
					}
					addEdge(fHubID, nid, "", "cluster")
				} else {
					addEdge(vaultHubID, nid, "", "cluster")
				}
			}
		}
		vaultInfos = append(vaultInfos, info)
	}

	// 5. Resolve [[wikilinks]], [text](relative.md), and Tag Nodes
	tagCounts := map[string]int{}
	tagCanonical := map[string]string{}

	resolveTarget := func(fe kgFileEntry, rawLink string, isMdLink bool) string {
		clean := strings.TrimSpace(rawLink)
		if clean == "" {
			return ""
		}
		// Relative path resolution against current file's directory or vault root
		if isMdLink || strings.ContainsAny(clean, `/\`) {
			cand1 := filepath.Clean(filepath.Join(filepath.Dir(fe.path), filepath.FromSlash(clean)))
			if id, ok := byAbsPath[strings.ToLower(cand1)]; ok {
				return id
			}
			if !strings.HasSuffix(strings.ToLower(cand1), ".md") {
				if id, ok := byAbsPath[strings.ToLower(cand1+".md")]; ok {
					return id
				}
			}
			if fe.vaultRoot != "" {
				cand2 := filepath.Clean(filepath.Join(fe.vaultRoot, filepath.FromSlash(clean)))
				if id, ok := byAbsPath[strings.ToLower(cand2)]; ok {
					return id
				}
				if !strings.HasSuffix(strings.ToLower(cand2), ".md") {
					if id, ok := byAbsPath[strings.ToLower(cand2+".md")]; ok {
						return id
					}
				}
			}
		}
		noExt := strings.ToLower(strings.TrimSuffix(filepath.ToSlash(clean), filepath.Ext(clean)))
		if id, ok := byRelNoExt[noExt]; ok {
			return id
		}
		base := strings.ToLower(strings.TrimSuffix(filepath.Base(clean), filepath.Ext(clean)))
		if id, ok := byStem[base]; ok {
			return id
		}
		if id, ok := byLabelLow[strings.ToLower(clean)]; ok {
			return id
		}
		return ""
	}

	for _, fe := range fileEntries {
		for _, wl := range fe.meta.WikiLinks {
			if dst := resolveTarget(fe, wl, false); dst != "" {
				addEdge(fe.nodeID, dst, "", "wikilink")
			}
		}
		for _, ml := range fe.meta.MdLinks {
			if dst := resolveTarget(fe, ml, true); dst != "" {
				addEdge(fe.nodeID, dst, "", "mdlink")
			}
		}
		for _, t := range fe.meta.Tags {
			low := strings.ToLower(t)
			tagCounts[low]++
			if _, ok := tagCanonical[low]; !ok {
				tagCanonical[low] = t
			}
		}
	}
	for _, ent := range sharedEnts {
		if et := strings.TrimSpace(ent.EntityType); et != "" {
			low := strings.ToLower(et)
			tagCounts[low]++
			if _, ok := tagCanonical[low]; !ok {
				tagCanonical[low] = et
			}
		}
	}

	// Build Tag nodes (only tags used >= 2 times, or top 40 tags, to avoid visual clutter)
	tagStats := make([]TagStat, 0, len(tagCounts))
	for low, cnt := range tagCounts {
		tagStats = append(tagStats, TagStat{Tag: tagCanonical[low], Count: cnt})
	}
	sort.SliceStable(tagStats, func(i, j int) bool {
		if tagStats[i].Count != tagStats[j].Count {
			return tagStats[i].Count > tagStats[j].Count
		}
		return tagStats[i].Tag < tagStats[j].Tag
	})
	activeTagNodes := map[string]string{}
	for idx, ts := range tagStats {
		if idx >= 45 {
			break
		}
		if ts.Count < 2 && len(nodes) > 25 {
			continue
		}
		low := strings.ToLower(ts.Tag)
		tid := "tag:" + low
		activeTagNodes[low] = tid
		addNode(Node{
			ID:      tid,
			Label:   "#" + ts.Tag,
			Group:   "tag",
			Summary: fmt.Sprintf("标签 #%s · 关联 %d 个节点", ts.Tag, ts.Count),
		})
	}
	for _, fe := range fileEntries {
		for _, t := range fe.meta.Tags {
			if tid, ok := activeTagNodes[strings.ToLower(t)]; ok {
				addEdge(fe.nodeID, tid, "", "tag")
			}
		}
	}
	for _, ent := range sharedEnts {
		if tid, ok := activeTagNodes[strings.ToLower(ent.EntityType)]; ok {
			addEdge("shared:"+ent.Name, tid, "", "tag")
		}
	}

	// Compute node degrees & refresh byID
	deg := map[string]int{}
	for _, e := range edges {
		deg[e.Source]++
		deg[e.Target]++
	}
	countsByGroup := map[string]int{}
	for i := range nodes {
		nodes[i].Degree = deg[nodes[i].ID]
		byID[nodes[i].ID] = nodes[i]
		countsByGroup[nodes[i].Group]++
	}

	return Snapshot{
		Nodes:  nodes,
		Edges:  edges,
		Vaults: vaultInfos,
		Tags:   tagStats,
		Stats: map[string]any{
			"totalNodes":  len(nodes),
			"totalEdges":  len(edges),
			"sharedCount": countsByGroup["shared"],
			"nativeCount": countsByGroup["native"],
			"rulesCount":  countsByGroup["rules"],
			"vaultCount":  countsByGroup["vault"],
			"tagCount":    countsByGroup["tag"],
			"hubCount":    countsByGroup["hub"],
		},
		byID: byID,
	}
}

func HandleGraph(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	snap := buildKnowledgeGraphSnapshot()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":     true,
		"nodes":  snap.Nodes,
		"edges":  snap.Edges,
		"vaults": snap.Vaults,
		"tags":   snap.Tags,
		"stats":  snap.Stats,
	})
}

func HandleNodeDetail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	nodeID := strings.TrimSpace(r.URL.Query().Get("id"))
	if nodeID == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少节点 id"})
		return
	}
	snap := buildKnowledgeGraphSnapshot()
	node, ok := snap.byID[nodeID]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "未找到对应知识节点"})
		return
	}

	type neighborRef struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		Group string `json:"group"`
		Kind  string `json:"kind"`
		Edge  string `json:"edge,omitempty"`
	}
	outlinks := make([]neighborRef, 0)
	backlinks := make([]neighborRef, 0)
	for _, e := range snap.Edges {
		if e.Source == nodeID {
			if dst, exists := snap.byID[e.Target]; exists {
				outlinks = append(outlinks, neighborRef{ID: dst.ID, Label: dst.Label, Group: dst.Group, Kind: e.Kind, Edge: e.Label})
			}
		} else if e.Target == nodeID {
			if src, exists := snap.byID[e.Source]; exists {
				backlinks = append(backlinks, neighborRef{ID: src.ID, Label: src.Label, Group: src.Group, Kind: e.Kind, Edge: e.Label})
			}
		}
	}

	content := ""
	truncated := false
	var observations []string

	if node.Group == "shared" {
		memory.MemoryHubMu.Lock()
		ents, _, _, _ := memory.ReadSharedMemoryGraphDoc()
		memory.MemoryHubMu.Unlock()
		for _, ent := range ents {
			if "shared:"+ent.Name == nodeID {
				observations = append([]string(nil), ent.Observations...)
				content = strings.Join(ent.Observations, "\n")
				break
			}
		}
	} else if node.Group == "hub" {
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("%s 共关联 %d 条记忆与规则：\n\n", node.Label, len(outlinks)+len(backlinks)))
		for i, nb := range outlinks {
			if i >= 15 {
				sb.WriteString(fmt.Sprintf("… 其余 %d 项请点击上方关联条目查看\n", len(outlinks)-15))
				break
			}
			sb.WriteString(fmt.Sprintf("- %s\n", nb.Label))
		}
		if len(outlinks) == 0 && len(backlinks) == 0 {
			sb.WriteString("暂无关联条目，可在「持久记忆 → 记忆库」新建记忆并添加 [[双链]]。")
		}
		content = sb.String()
	} else if node.Path != "" && (node.Group == "native" || node.Group == "rules" || node.Group == "vault") {
		if st, err := os.Lstat(node.Path); err == nil && !st.IsDir() && !memory.IsSymlinkOrReparse(st) {
			if raw, rerr := os.ReadFile(node.Path); rerr == nil {
				if len(raw) > kgMaxReadBytes {
					raw = raw[:kgMaxReadBytes]
					truncated = true
				}
				content = string(raw)
			}
		}
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":           true,
		"node":         node,
		"content":      content,
		"truncated":    truncated,
		"observations": observations,
		"outlinks":     outlinks,
		"backlinks":    backlinks,
	})
}

func HandleVaults(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	buildList := func() []VaultInfo {
		dirs := configuredKnowledgeVaults()
		out := make([]VaultInfo, 0, len(dirs))
		for _, d := range dirs {
			st, err := os.Stat(d)
			name := filepath.Base(d)
			if name == "" || name == "." {
				name = d
			}
			out = append(out, VaultInfo{
				Path:   d,
				Name:   name,
				Exists: err == nil && st.IsDir(),
			})
		}
		return out
	}

	if r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":     true,
			"vaults": buildList(),
		})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var req struct {
		Action string `json:"action"` // "add" | "remove" | "pick"
		Path   string `json:"path"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	act := strings.ToLower(strings.TrimSpace(req.Action))
	if act == "" {
		act = "add"
	}

	switch act {
	case "pick":
		picked := ""
		if !textutil.IsRunningUnderGoTest() {
			picked = strings.TrimSpace(host.PickDirectory())
		}
		if picked == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "cancelled": true, "vaults": buildList()})
			return
		}
		req.Path = picked
		fallthrough
	case "add":
		clean, err := security.ValidateCustomWorkspaceDirInput(req.Path)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		st, serr := os.Stat(clean)
		if serr != nil || !st.IsDir() {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "知识库目录不存在或不可访问：" + clean})
			return
		}
		host.UpdateSettings(func(c *coresettings.Settings) {
			for _, cur := range c.KnowledgeVaults {
				if strings.EqualFold(filepath.Clean(cur), clean) {
					return
				}
			}
			c.KnowledgeVaults = append(c.KnowledgeVaults, clean)
		})
		host.SaveSettings()
		host.EmitLog("已挂载本地知识库："+clean, "ok")
	case "remove":
		target := filepath.Clean(strings.TrimSpace(req.Path))
		host.UpdateSettings(func(c *coresettings.Settings) {
			next := make([]string, 0, len(c.KnowledgeVaults))
			for _, cur := range c.KnowledgeVaults {
				if strings.EqualFold(filepath.Clean(cur), target) {
					continue
				}
				next = append(next, cur)
			}
			c.KnowledgeVaults = next
		})
		host.SaveSettings()
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的操作类型：" + act})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":     true,
		"vaults": buildList(),
	})
}

func HandleRelation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		Action       string `json:"action"` // "add" | "delete"
		From         string `json:"from"`
		To           string `json:"to"`
		RelationType string `json:"relationType"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	from := strings.TrimSpace(strings.TrimPrefix(req.From, "shared:"))
	to := strings.TrimSpace(strings.TrimPrefix(req.To, "shared:"))
	relType := textutil.FirstNonEmpty(strings.TrimSpace(req.RelationType), "relates_to")
	if from == "" || to == "" || strings.EqualFold(from, to) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "起点与终点实体名不能为空且不能相同"})
		return
	}
	act := strings.ToLower(strings.TrimSpace(req.Action))
	if act == "" {
		act = "add"
	}

	memory.MemoryHubMu.Lock()
	defer memory.MemoryHubMu.Unlock()
	ents, rels, _, _ := memory.ReadSharedMemoryGraphDoc()
	ensureEnt := func(name string) {
		for _, e := range ents {
			if strings.EqualFold(e.Name, name) {
				return
			}
		}
		ents = append(ents, memory.MemoryGraphEntity{Name: name, EntityType: "concept", Observations: []string{}})
	}

	switch act {
	case "add":
		ensureEnt(from)
		ensureEnt(to)
		dup := false
		for _, rel := range rels {
			if strings.EqualFold(rel.From, from) && strings.EqualFold(rel.To, to) && strings.EqualFold(rel.RelationType, relType) {
				dup = true
				break
			}
		}
		if !dup {
			rels = append(rels, memory.MemoryGraphRelation{From: from, To: to, RelationType: relType})
		}
	case "delete":
		kept := make([]memory.MemoryGraphRelation, 0, len(rels))
		for _, rel := range rels {
			if strings.EqualFold(rel.From, from) && strings.EqualFold(rel.To, to) && (strings.TrimSpace(req.RelationType) == "" || strings.EqualFold(rel.RelationType, relType)) {
				continue
			}
			kept = append(kept, rel)
		}
		rels = kept
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的关系操作：" + act})
		return
	}

	if err := memory.WriteSharedMemoryGraphDoc(ents, rels); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"entityCount":   len(ents),
		"relationCount": len(rels),
	})
}

func HandleOpen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	var req struct {
		ID string `json:"id"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	snap := buildKnowledgeGraphSnapshot()
	node, ok := snap.byID[strings.TrimSpace(req.ID)]
	if !ok || node.Path == "" {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "该节点没有对应的本地文件目录"})
		return
	}
	targetDir := node.Path
	if st, err := os.Stat(targetDir); err != nil || !st.IsDir() {
		targetDir = filepath.Dir(targetDir)
	}
	_ = os.MkdirAll(targetDir, 0o755)
	if !textutil.IsRunningUnderGoTest() {
		host.OpenFolder(targetDir)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "dir": targetDir})
}
