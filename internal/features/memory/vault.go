package memory

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

const (
	VaultDirName           = "memory-vault"
	PinnedMemMarkerStart   = "<!-- OHLAO:PINNED_MEMORY:BEGIN -->"
	pinnedMemMarkerEnd     = "<!-- OHLAO:PINNED_MEMORY:END -->"
	vaultMaxFileBytes      = 256 * 1024
)

var (
	vaultIDRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,79}$`)
	wikiLinkRe   = regexp.MustCompile(`\[\[([^\]|#]+)(?:[|#][^\]]*)?\]\]`)
	inlineTagRe  = regexp.MustCompile(`(?:^|\s)#([A-Za-z0-9\p{Han}_/-]{1,32})`)
)

// VaultMemoryItem represents one persistent cross-client Markdown memory note.
type VaultMemoryItem struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Category  string   `json:"category"` // preference | project | decision | workflow | fact
	Scope     string   `json:"scope"`    // global | client:<id> | project:<name>
	Content   string   `json:"content"`
	Tags      []string `json:"tags"`
	Links     []string `json:"links"`
	Pinned    bool     `json:"pinned"`
	Source    string   `json:"source"` // manual | distilled | imported
	Path      string   `json:"path"`
	EstTokens int      `json:"estTokens"`
	UpdatedAt int64    `json:"updatedAt"`
}

// VaultDir returns the Obsidian-compatible Markdown directory storing cross-client persistent memories.
func VaultDir() string {
	app := "TomoDesk"
	if host != nil && host.AppName != nil && strings.TrimSpace(host.AppName()) != "" {
		app = strings.TrimSpace(host.AppName())
	}
	return filepath.Join(sysutil.AppDataDir(), app, VaultDirName)
}

func normalizeVaultCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "preference", "project", "decision", "workflow", "fact":
		return strings.ToLower(strings.TrimSpace(cat))
	default:
		return "preference"
	}
}

func normalizeVaultID(raw, title string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if vaultIDRe.MatchString(s) {
		return s
	}
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if r == ' ' || r == '-' || r == '_' {
			if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
				b.WriteByte('-')
			}
		}
		if b.Len() >= 32 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	suffix := hex.EncodeToString(rnd[:])
	if slug == "" {
		return "mem-" + suffix
	}
	return slug + "-" + suffix
}

func dedupeCleanStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		v := strings.TrimSpace(strings.TrimPrefix(s, "#"))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func extractWikiLinks(content string) []string {
	matches := wikiLinkRe.FindAllStringSubmatch(content, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) >= 2 {
			out = append(out, m[1])
		}
	}
	return dedupeCleanStrings(out)
}

func estimateMemoryTokens(text string) int {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0
	}
	cjk, other := 0, 0
	for _, r := range trimmed {
		if r >= 0x4e00 && r <= 0x9fff {
			cjk++
		} else {
			other++
		}
	}
	n := int(float64(cjk)*0.65 + float64(other)*0.28)
	if n < 1 {
		n = 1
	}
	return n
}

func renderVaultMarkdown(item VaultMemoryItem) string {
	tags := dedupeCleanStrings(item.Tags)
	tagList := "[]"
	if len(tags) > 0 {
		quoted := make([]string, 0, len(tags))
		for _, t := range tags {
			quoted = append(quoted, fmt.Sprintf("%q", t))
		}
		tagList = "[" + strings.Join(quoted, ", ") + "]"
	}
	scope := strings.TrimSpace(item.Scope)
	if scope == "" {
		scope = "global"
	}
	source := strings.TrimSpace(item.Source)
	if source == "" {
		source = "manual"
	}
	ts := time.Unix(item.UpdatedAt, 0).UTC().Format(time.RFC3339)
	return fmt.Sprintf("---\nid: %q\ntitle: %q\ncategory: %q\nscope: %q\ntags: %s\npinned: %t\nsource: %q\nupdatedAt: %q\n---\n\n%s\n",
		item.ID,
		strings.TrimSpace(item.Title),
		normalizeVaultCategory(item.Category),
		scope,
		tagList,
		item.Pinned,
		source,
		ts,
		strings.TrimSpace(item.Content),
	)
}

func parseVaultMarkdown(path string, raw string, modTime int64) VaultMemoryItem {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	item := VaultMemoryItem{
		ID:        stem,
		Title:     stem,
		Category:  "preference",
		Scope:     "global",
		Source:    "manual",
		Path:      path,
		UpdatedAt: modTime,
	}
	text := strings.ReplaceAll(strings.TrimPrefix(raw, "\xEF\xBB\xBF"), "\r\n", "\n")
	body := text
	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---\n"); end >= 0 {
			fm := text[4 : 4+end]
			body = strings.TrimSpace(text[4+end+5:])
			for _, line := range strings.Split(fm, "\n") {
				idx := strings.IndexByte(line, ':')
				if idx <= 0 {
					continue
				}
				k := strings.ToLower(strings.TrimSpace(line[:idx]))
				v := strings.TrimSpace(line[idx+1:])
				unq := strings.Trim(v, `"'`)
				switch k {
				case "id":
					if vaultIDRe.MatchString(unq) {
						item.ID = unq
					}
				case "title":
					if unq != "" {
						item.Title = unq
					}
				case "category":
					item.Category = normalizeVaultCategory(unq)
				case "scope":
					if unq != "" {
						item.Scope = unq
					}
				case "source":
					if unq != "" {
						item.Source = unq
					}
				case "pinned":
					item.Pinned = strings.EqualFold(unq, "true")
				case "updatedat":
					if t, err := time.Parse(time.RFC3339, unq); err == nil {
						item.UpdatedAt = t.Unix()
					}
				case "tags":
					if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
						inner := strings.TrimSpace(v[1 : len(v)-1])
						if inner != "" {
							parts := strings.Split(inner, ",")
							for i := range parts {
								parts[i] = strings.Trim(strings.TrimSpace(parts[i]), `"'`)
							}
							item.Tags = append(item.Tags, parts...)
						}
					}
				}
			}
		}
	}
	item.Content = strings.TrimSpace(body)
	// Also pick up inline #tags and [[wikilinks]]
	for _, m := range inlineTagRe.FindAllStringSubmatch(item.Content, -1) {
		if len(m) >= 2 {
			item.Tags = append(item.Tags, m[1])
		}
	}
	item.Tags = dedupeCleanStrings(item.Tags)
	item.Links = extractWikiLinks(item.Content)
	item.EstTokens = estimateMemoryTokens(item.Title + "\n" + item.Content)
	return item
}

// ListVaultMemories lists all persistent Markdown memory notes from VaultDir.
func ListVaultMemories() ([]VaultMemoryItem, string) {
	dir := VaultDir()
	_ = os.MkdirAll(dir, 0o755)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []VaultMemoryItem{}, dir
	}
	items := make([]VaultMemoryItem, 0, len(entries))
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".md") {
			continue
		}
		p := filepath.Join(dir, ent.Name())
		info, serr := ent.Info()
		if serr != nil || info.Size() > vaultMaxFileBytes {
			continue
		}
		raw, rerr := os.ReadFile(p)
		if rerr != nil {
			continue
		}
		items = append(items, parseVaultMarkdown(p, string(raw), info.ModTime().Unix()))
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Pinned != items[j].Pinned {
			return items[i].Pinned
		}
		if items[i].UpdatedAt != items[j].UpdatedAt {
			return items[i].UpdatedAt > items[j].UpdatedAt
		}
		return items[i].Title < items[j].Title
	})
	return items, dir
}

// SaveVaultMemory persists a Markdown + Frontmatter memory note atomically.
func SaveVaultMemory(in VaultMemoryItem) (VaultMemoryItem, error) {
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" {
		return VaultMemoryItem{}, errors.New("记忆标题不能为空")
	}
	if content == "" {
		return VaultMemoryItem{}, errors.New("记忆内容不能为空")
	}
	dir := VaultDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return VaultMemoryItem{}, err
	}
	in.ID = normalizeVaultID(in.ID, title)
	in.Title = title
	in.Content = content
	in.Category = normalizeVaultCategory(in.Category)
	if strings.TrimSpace(in.Scope) == "" {
		in.Scope = "global"
	}
	if strings.TrimSpace(in.Source) == "" {
		in.Source = "manual"
	}
	in.Tags = dedupeCleanStrings(in.Tags)
	in.Links = extractWikiLinks(content)
	in.UpdatedAt = time.Now().Unix()
	in.Path = filepath.Join(dir, in.ID+".md")
	in.EstTokens = estimateMemoryTokens(in.Title + "\n" + in.Content)

	md := renderVaultMarkdown(in)
	if err := fsutil.AtomicWriteFile(in.Path, []byte(md), 0o644); err != nil {
		return VaultMemoryItem{}, err
	}
	return in, nil
}

// DeleteVaultMemory deletes a Markdown memory file by validated ID.
func DeleteVaultMemory(id string) error {
	clean := strings.ToLower(strings.TrimSpace(id))
	if !vaultIDRe.MatchString(clean) {
		return errors.New("无效的记忆 ID")
	}
	p := filepath.Join(VaultDir(), clean+".md")
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func mergePinnedMemoryBlock(existing, body string) string {
	block := ""
	if strings.TrimSpace(body) != "" {
		block = PinnedMemMarkerStart + "\n" + strings.TrimSpace(body) + "\n" + pinnedMemMarkerEnd
	}
	s := strings.ReplaceAll(existing, "\r\n", "\n")
	if start := strings.Index(s, PinnedMemMarkerStart); start >= 0 {
		if end := strings.Index(s[start:], pinnedMemMarkerEnd); end >= 0 {
			endIdx := start + end + len(pinnedMemMarkerEnd)
			before := strings.TrimRight(s[:start], "\n")
			after := strings.TrimLeft(s[endIdx:], "\n")
			parts := make([]string, 0, 3)
			if before != "" {
				parts = append(parts, before)
			}
			if block != "" {
				parts = append(parts, block)
			}
			if after != "" {
				parts = append(parts, after)
			}
			return strings.Join(parts, "\n\n") + "\n"
		}
	}
	if block == "" {
		return existing
	}
	trimmed := strings.TrimRight(s, "\n")
	if trimmed == "" {
		return block + "\n"
	}
	return trimmed + "\n\n" + block + "\n"
}

// SyncPinnedMemoriesToClients compiles pinned Vault memories into a compact Markdown digest
// and losslessly injects it into the selected clients' rule files.
func SyncPinnedMemoriesToClients(targetIDs []string) (synced []string, pinnedCount int, err error) {
	items, _ := ListVaultMemories()
	var lines []string
	lines = append(lines, "## 跨端置顶持久记忆（自动同步）")
	for _, it := range items {
		if !it.Pinned {
			continue
		}
		pinnedCount++
		oneLine := strings.ReplaceAll(strings.TrimSpace(it.Content), "\n", " ")
		if len([]rune(oneLine)) > 240 {
			oneLine = string([]rune(oneLine)[:240]) + "…"
		}
		lines = append(lines, fmt.Sprintf("- **%s**：%s", it.Title, oneLine))
	}
	digest := ""
	if pinnedCount > 0 {
		digest = strings.Join(lines, "\n")
	}

	want := map[string]bool{}
	for _, id := range targetIDs {
		want[strings.ToLower(strings.TrimSpace(id))] = true
	}
	targets := CollectMemoryRuleTargets()
	for _, t := range targets {
		if len(want) > 0 && !want["all"] && !want[t.ID] {
			continue
		}
		if len(want) == 0 && !t.Installed {
			continue
		}
		existing := fsutil.ReadFileString(t.Path)
		next := mergePinnedMemoryBlock(existing, digest)
		if err := os.MkdirAll(filepath.Dir(t.Path), 0o755); err != nil {
			continue
		}
		if err := fsutil.AtomicWriteFile(t.Path, []byte(next), 0o644); err == nil {
			synced = append(synced, t.Name)
		}
	}
	return synced, pinnedCount, nil
}

// DistillFromNativeMemories imports non-empty native AI memory files into the Markdown Vault (skipping duplicates).
func DistillFromNativeMemories() (imported int, skipped int) {
	existing, _ := ListVaultMemories()
	seenTitles := map[string]bool{}
	for _, it := range existing {
		seenTitles[strings.ToLower(strings.TrimSpace(it.Title))] = true
	}
	_, natives := CollectNativeMemoryFiles()
	for _, nf := range natives {
		if nf.Kind == "rule" || nf.SizeBytes <= 20 || nf.SizeBytes > 128*1024 {
			continue
		}
		title := strings.TrimSpace(nf.Title)
		if title == "" {
			title = strings.TrimSuffix(filepath.Base(nf.Path), filepath.Ext(nf.Path))
		}
		if seenTitles[strings.ToLower(title)] {
			skipped++
			continue
		}
		raw, err := os.ReadFile(nf.Path)
		if err != nil {
			continue
		}
		body := strings.TrimSpace(string(raw))
		if len([]rune(body)) > 2000 {
			body = string([]rune(body)[:2000]) + "\n\n（已截断，原文见 " + nf.Path + "）"
		}
		if body == "" {
			continue
		}
		cat := "project"
		if nf.Kind == "memory" {
			cat = "preference"
		}
		if _, err := SaveVaultMemory(VaultMemoryItem{
			Title:    title,
			Category: cat,
			Scope:    "client:" + nf.ClientID,
			Content:  body,
			Tags:     []string{nf.ClientName, "原生导入"},
			Pinned:   false,
			Source:   "distilled",
		}); err == nil {
			seenTitles[strings.ToLower(title)] = true
			imported++
			if imported >= 20 {
				break
			}
		}
	}
	return imported, skipped
}

func HandleMemoryVaultList(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	items, dir := ListVaultMemories()
	pinnedCount := 0
	totalTokens := 0
	for _, it := range items {
		if it.Pinned {
			pinnedCount++
		}
		totalTokens += it.EstTokens
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"vaultDir":    dir,
		"items":       items,
		"count":       len(items),
		"pinnedCount": pinnedCount,
		"totalTokens": totalTokens,
	})
}

func HandleMemoryVaultSave(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req VaultMemoryItem
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求格式错误"})
		return
	}
	saved, err := SaveVaultMemory(req)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "item": saved})
}

func HandleMemoryVaultDelete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求格式错误"})
		return
	}
	if err := DeleteVaultMemory(req.ID); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func HandleMemoryVaultDistill(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	imported, skipped := DistillFromNativeMemories()
	items, dir := ListVaultMemories()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"imported": imported,
		"skipped":  skipped,
		"vaultDir": dir,
		"items":    items,
	})
}

func HandleMemoryVaultSyncPinned(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Targets []string `json:"targets"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	synced, pinnedCount, err := SyncPinnedMemoriesToClients(req.Targets)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"synced":      synced,
		"pinnedCount": pinnedCount,
	})
}

func HandleMemoryVaultOpen(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	dir := VaultDir()
	_ = os.MkdirAll(dir, 0o755)
	if host != nil {
		host.OpenFolder(dir)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "vaultDir": dir})
}
