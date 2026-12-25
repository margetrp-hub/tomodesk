package main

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
)

// ---------- 类 Obsidian 知识图谱聚合引擎（共享图谱 + 各端原生记忆 + 全局规则 + 本地 Markdown/Obsidian 知识库） ----------

const (
	kgMaxVaultFiles     = 450
	kgMaxReadBytes      = 128 * 1024
	kgMaxParseScanBytes = 64 * 1024
)

var (
	kgWikiLinkRe    = regexp.MustCompile(`\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|[^\]]*)?\]\]`)
	kgMdLinkRe      = regexp.MustCompile(`\[[^\]]+\]\(([^)#\s]+\.(?:md|markdown|mdc))(?:#[^)\s]*)?\)`)
	kgInlineTagRe   = regexp.MustCompile(`(?:^|[\s,(（\[])#([\p{L}\p{N}_\-\/]{2,36})`)
	kgHexColorRe    = regexp.MustCompile(`^[0-9a-fA-F]{3,8}$`)
	kgUUIDStemRe    = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	kgRolloutPrefRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}-[A-Za-z0-9]{3,8}-`)
	kgSkipVaultDir = map[string]bool{
		".git": true, ".obsidian": true, ".trash": true, ".vscode": true, ".idea": true,
		"node_modules": true, "dist": true, "build": true, ".next": true, "target": true,
		"__pycache__": true, ".venv": true, "venv": true, "vendor": true, "lab": true,
		".system_generated": true, "cache": true, "tmp": true, ".tmp": true,
	}
)

type kgNode struct {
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

type kgEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label,omitempty"`
	Kind   string `json:"kind"` // "wikilink" | "mdlink" | "relation" | "tag" | "cluster" | "mention"
}

type kgVaultInfo struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Exists    bool   `json:"exists"`
	NoteCount int    `json:"noteCount"`
}

type kgSnapshot struct {
	Nodes  []kgNode               `json:"nodes"`
	Edges  []kgEdge               `json:"edges"`
	Vaults []kgVaultInfo          `json:"vaults"`
	Tags   []kgTagStat            `json:"tags"`
	Stats  map[string]any         `json:"stats"`
	byID   map[string]kgNode      // internal whitelist lookup
}

type kgTagStat struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

type kgParsedMarkdown struct {
	Title     string
	Summary   string
	Tags      []string
	WikiLinks []string
	MdLinks   []string
}

func configuredKnowledgeVaults() []string {
	setMu.Lock()
	raw := append([]string(nil), cfg.KnowledgeVaults...)
	setMu.Unlock()
	if len(raw) == 0 {
		return []string{}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		clean, err := validateCustomWorkspaceDirInput(d)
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

func stripMarkdownFences(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var sb strings.Builder
	inFence := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			inFence = !inFence
			continue
		}
		if !inFence {
			sb.WriteString(line)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

func parseMarkdownMetadata(raw, fallbackTitle string) kgParsedMarkdown {
	res := kgParsedMarkdown{Title: fallbackTitle}
	if len(raw) > kgMaxParseScanBytes {
		raw = raw[:kgMaxParseScanBytes]
	}
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	body := norm

	tagSet := map[string]bool{}
	addTag := func(t string) {
		t = strings.TrimSpace(strings.TrimPrefix(t, "#"))
		t = strings.Trim(t, `"'[](),;`)
		if len(t) < 2 || len(t) > 36 || kgHexColorRe.MatchString(t) {
			return
		}
		low := strings.ToLower(t)
		if !tagSet[low] {
			tagSet[low] = true
			res.Tags = append(res.Tags, t)
		}
	}

	// Parse optional YAML frontmatter
	if strings.HasPrefix(norm, "---\n") {
		if endIdx := strings.Index(norm[4:], "\n---"); endIdx >= 0 {
			fm := norm[4 : 4+endIdx]
			body = norm[4+endIdx+4:]
			fmLines := strings.Split(fm, "\n")
			inTagsList := false
			for _, fl := range fmLines {
				trimmed := strings.TrimSpace(fl)
				if inTagsList {
					if strings.HasPrefix(trimmed, "- ") {
						addTag(strings.TrimPrefix(trimmed, "- "))
						continue
					}
					if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
						inTagsList = false
					}
				}
				low := strings.ToLower(trimmed)
				if strings.HasPrefix(low, "title:") {
					val := strings.Trim(strings.TrimSpace(trimmed[6:]), `"'`)
					if val != "" {
						res.Title = val
					}
				} else if strings.HasPrefix(low, "tags:") {
					rest := strings.TrimSpace(trimmed[5:])
					if rest == "" {
						inTagsList = true
					} else {
						rest = strings.Trim(rest, "[]")
						for _, part := range strings.Split(rest, ",") {
							addTag(part)
						}
					}
				}
			}
		}
	}

	cleanBody := stripMarkdownFences(body)

	// Extract first H1 heading & summary snippet
	for _, line := range strings.Split(cleanBody, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "# ") {
			h := strings.TrimSpace(strings.TrimPrefix(t, "# "))
			if h != "" && res.Title == fallbackTitle {
				res.Title = h
			}
			continue
		}
		if res.Summary == "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "<!--") && !strings.HasPrefix(t, "|") {
			s := strings.TrimLeft(t, "-*> ")
			runes := []rune(s)
			if len(runes) > 120 {
				s = string(runes[:120]) + "…"
			}
			res.Summary = s
		}
		if res.Summary != "" && res.Title != fallbackTitle {
			break
		}
	}

	// Extract [[wikilinks]]
	seenWL := map[string]bool{}
	for _, m := range kgWikiLinkRe.FindAllStringSubmatch(cleanBody, 80) {
		if len(m) > 1 {
			t := strings.TrimSpace(m[1])
			low := strings.ToLower(t)
			if t != "" && !seenWL[low] {
				seenWL[low] = true
				res.WikiLinks = append(res.WikiLinks, t)
			}
		}
	}

	// Extract [text](relative.md) links
	seenML := map[string]bool{}
	for _, m := range kgMdLinkRe.FindAllStringSubmatch(cleanBody, 80) {
		if len(m) > 1 {
			t := strings.TrimSpace(m[1])
			if strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") || strings.HasPrefix(t, "mailto:") {
				continue
			}
			low := strings.ToLower(t)
			if t != "" && !seenML[low] {
				seenML[low] = true
				res.MdLinks = append(res.MdLinks, t)
			}
		}
	}

	// Extract inline #tags (cap 12 per file to prevent noise)
	for _, m := range kgInlineTagRe.FindAllStringSubmatch(cleanBody, 24) {
		if len(m) > 1 {
			addTag(m[1])
			if len(res.Tags) >= 12 {
				break
			}
		}
	}

	return res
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
	if err != nil || !rootInfo.IsDir() || isSymlinkOrReparse(rootInfo) {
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
			if lerr != nil || isSymlinkOrReparse(info) {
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

func buildKnowledgeGraphSnapshot() kgSnapshot {
	nodes := make([]kgNode, 0, 128)
	edges := make([]kgEdge, 0, 256)
	byID := map[string]kgNode{}
	edgeSeen := map[string]bool{}

	addNode := func(n kgNode) {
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
		edges = append(edges, kgEdge{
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
	memoryHubMu.Lock()
	sharedEnts, sharedRels, _, _ := readSharedMemoryGraphDoc()
	memoryHubMu.Unlock()

	sharedHubID := "hub:shared"
	if len(sharedEnts) > 0 {
		addNode(kgNode{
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
		addNode(kgNode{
			ID:       nid,
			Label:    ent.Name,
			Group:    "shared",
			Subgroup: firstNonEmpty(ent.EntityType, "note"),
			Path:     sharedMemoryGraphFilePath(),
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
	_, nativeItems := collectNativeMemoryFiles()
	clientHubCreated := map[string]string{}
	ensureClientHub := func(cid, cname string) string {
		if hid, ok := clientHubCreated[cid]; ok {
			return hid
		}
		hid := "hub:client:" + cid
		addNode(kgNode{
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
		if kgUUIDStemRe.MatchString(stem) {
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
		addNode(kgNode{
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
	for _, rt := range collectMemoryRuleTargets() {
		if rt.SizeBytes <= 0 || !exists(rt.Path) {
			continue
		}
		nid := "rule:" + rt.ID
		raw := readFileString(rt.Path)
		stem := strings.TrimSuffix(filepath.Base(rt.Path), filepath.Ext(rt.Path))
		meta := parseMarkdownMetadata(raw, rt.Name+" · "+filepath.Base(rt.Path))
		label := rt.Name + " (" + filepath.Base(rt.Path) + ")"
		addNode(kgNode{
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

	// 4. User-Mounted Local Markdown / Obsidian Vaults
	vaultDirs := configuredKnowledgeVaults()
	vaultInfos := make([]kgVaultInfo, 0, len(vaultDirs))
	remainingBudget := kgMaxVaultFiles
	for _, vDir := range vaultDirs {
		st, err := os.Stat(vDir)
		vName := filepath.Base(vDir)
		if vName == "" || vName == "." || vName == string(filepath.Separator) {
			vName = vDir
		}
		info := kgVaultInfo{Path: vDir, Name: vName, Exists: err == nil && st.IsDir()}
		if info.Exists && remainingBudget > 0 {
			files := scanVaultMarkdownFiles(vDir, remainingBudget)
			info.NoteCount = len(files)
			remainingBudget -= len(files)

			vaultHubID := "hub:vault:" + kgShortHash(vDir)
			addNode(kgNode{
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
				addNode(kgNode{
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
						addNode(kgNode{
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
	tagStats := make([]kgTagStat, 0, len(tagCounts))
	for low, cnt := range tagCounts {
		tagStats = append(tagStats, kgTagStat{Tag: tagCanonical[low], Count: cnt})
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
		addNode(kgNode{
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

	return kgSnapshot{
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

func apiKnowledgeGraph(w http.ResponseWriter, r *http.Request) {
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

func apiKnowledgeNodeDetail(w http.ResponseWriter, r *http.Request) {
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
		memoryHubMu.Lock()
		ents, _, _, _ := readSharedMemoryGraphDoc()
		memoryHubMu.Unlock()
		for _, ent := range ents {
			if "shared:"+ent.Name == nodeID {
				observations = append([]string(nil), ent.Observations...)
				content = strings.Join(ent.Observations, "\n")
				break
			}
		}
	} else if node.Path != "" && (node.Group == "native" || node.Group == "rules" || node.Group == "vault") {
		if st, err := os.Lstat(node.Path); err == nil && !st.IsDir() && !isSymlinkOrReparse(st) {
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

func apiKnowledgeVaults(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	buildList := func() []kgVaultInfo {
		dirs := configuredKnowledgeVaults()
		out := make([]kgVaultInfo, 0, len(dirs))
		for _, d := range dirs {
			st, err := os.Stat(d)
			name := filepath.Base(d)
			if name == "" || name == "." {
				name = d
			}
			out = append(out, kgVaultInfo{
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
		if !isRunningUnderGoTest() {
			picked = strings.TrimSpace(pickDirectoryDialog())
		}
		if picked == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "cancelled": true, "vaults": buildList()})
			return
		}
		req.Path = picked
		fallthrough
	case "add":
		clean, err := validateCustomWorkspaceDirInput(req.Path)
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
		setMu.Lock()
		existsAlready := false
		for _, cur := range cfg.KnowledgeVaults {
			if strings.EqualFold(filepath.Clean(cur), clean) {
				existsAlready = true
				break
			}
		}
		if !existsAlready {
			cfg.KnowledgeVaults = append(cfg.KnowledgeVaults, clean)
		}
		setMu.Unlock()
		saveSettings()
		emit("已挂载本地知识库："+clean, "ok")
	case "remove":
		target := filepath.Clean(strings.TrimSpace(req.Path))
		setMu.Lock()
		next := make([]string, 0, len(cfg.KnowledgeVaults))
		for _, cur := range cfg.KnowledgeVaults {
			if strings.EqualFold(filepath.Clean(cur), target) {
				continue
			}
			next = append(next, cur)
		}
		cfg.KnowledgeVaults = next
		setMu.Unlock()
		saveSettings()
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

func apiKnowledgeRelation(w http.ResponseWriter, r *http.Request) {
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
	relType := firstNonEmpty(strings.TrimSpace(req.RelationType), "relates_to")
	if from == "" || to == "" || strings.EqualFold(from, to) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "起点与终点实体名不能为空且不能相同"})
		return
	}
	act := strings.ToLower(strings.TrimSpace(req.Action))
	if act == "" {
		act = "add"
	}

	memoryHubMu.Lock()
	defer memoryHubMu.Unlock()
	ents, rels, _, _ := readSharedMemoryGraphDoc()
	ensureEnt := func(name string) {
		for _, e := range ents {
			if strings.EqualFold(e.Name, name) {
				return
			}
		}
		ents = append(ents, memoryGraphEntity{Name: name, EntityType: "concept", Observations: []string{}})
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
			rels = append(rels, memoryGraphRelation{From: from, To: to, RelationType: relType})
		}
	case "delete":
		kept := make([]memoryGraphRelation, 0, len(rels))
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

	if err := writeSharedMemoryGraphDoc(ents, rels); err != nil {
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

func apiKnowledgeOpen(w http.ResponseWriter, r *http.Request) {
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
	if !isRunningUnderGoTest() {
		openFolderInFileManager(targetDir)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "dir": targetDir})
}
