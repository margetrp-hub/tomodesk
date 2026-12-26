package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	codexPetMaxZipBytes    = 25 * 1024 * 1024
	codexPetMaxSpriteBytes = 22 * 1024 * 1024
	codexPetFrameW         = 192
	codexPetFrameH         = 208
	codexPetCols           = 8
)

var codexPetIDRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

type codexPetManifest struct {
	ID                  string `json:"id"`
	DisplayName         string `json:"displayName"`
	Description         string `json:"description"`
	SpriteVersionNumber int    `json:"spriteVersionNumber"`
	SpritesheetPath     string `json:"spritesheetPath"`
}

type codexPetItemDTO struct {
	ID                  string `json:"id"`
	DirName             string `json:"dirName"`
	DisplayName         string `json:"displayName"`
	Description         string `json:"description,omitempty"`
	SpriteVersionNumber int    `json:"spriteVersionNumber"`
	SpritesheetPath     string `json:"spritesheetPath"`
	SpriteURL           string `json:"spriteUrl"`
	FrameWidth          int    `json:"frameWidth"`
	FrameHeight         int    `json:"frameHeight"`
	Cols                int    `json:"cols"`
	Rows                int    `json:"rows"`
	Bytes               int64  `json:"bytes"`
	RootDir             string `json:"rootDir"`
}

func codexPetsDirs() []string {
	primary := filepath.Join(codexHomeDir(), "pets")
	fallback := filepath.Join(homeDir(), ".codex", "pets")
	dirs := []string{primary}
	if !strings.EqualFold(filepath.Clean(primary), filepath.Clean(fallback)) {
		dirs = append(dirs, fallback)
	}
	return dirs
}

func primaryCodexPetsDir() string {
	return filepath.Join(codexHomeDir(), "pets")
}

func sanitizeCodexPetID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), ".-_")
	if len(out) > 64 {
		out = out[:64]
	}
	if !codexPetIDRe.MatchString(out) {
		return ""
	}
	return out
}

func safeResolveCodexPetSprite(petDir, relPath string) (string, string, bool) {
	rel := strings.TrimSpace(relPath)
	if rel == "" {
		rel = "spritesheet.webp"
	}
	if filepath.IsAbs(rel) || strings.Contains(rel, "..") {
		return "", "", false
	}
	full := filepath.Join(petDir, filepath.FromSlash(rel))
	absDir, err1 := filepath.Abs(petDir)
	absFile, err2 := filepath.Abs(full)
	if err1 != nil || err2 != nil {
		return "", "", false
	}
	if !strings.HasPrefix(strings.ToLower(absFile), strings.ToLower(absDir+string(os.PathSeparator))) {
		return "", "", false
	}
	ext := strings.ToLower(filepath.Ext(absFile))
	var mime string
	switch ext {
	case ".webp":
		mime = "image/webp"
	case ".png":
		mime = "image/png"
	case ".gif":
		mime = "image/gif"
	default:
		return "", "", false
	}
	st, err := os.Stat(absFile)
	if err != nil || st.IsDir() || st.Size() <= 0 || st.Size() > codexPetMaxSpriteBytes {
		return "", "", false
	}
	return absFile, mime, true
}

func scanInstalledCodexPets() []codexPetItemDTO {
	seen := map[string]bool{}
	out := make([]codexPetItemDTO, 0)
	for _, root := range codexPetsDirs() {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			dirName := ent.Name()
			if !codexPetIDRe.MatchString(dirName) {
				continue
			}
			petDir := filepath.Join(root, dirName)
			rawManifest, err := os.ReadFile(filepath.Join(petDir, "pet.json"))
			if err != nil || len(rawManifest) == 0 || len(rawManifest) > 256*1024 {
				continue
			}
			var m codexPetManifest
			if json.Unmarshal(rawManifest, &m) != nil {
				continue
			}
			pid := sanitizeCodexPetID(m.ID)
			if pid == "" {
				pid = dirName
			}
			key := strings.ToLower(pid)
			if seen[key] {
				continue
			}
			spriteRel := strings.TrimSpace(m.SpritesheetPath)
			if spriteRel == "" {
				for _, cand := range []string{"spritesheet.webp", "spritesheet.png"} {
					if _, _, ok := safeResolveCodexPetSprite(petDir, cand); ok {
						spriteRel = cand
						break
					}
				}
			}
			spriteAbs, _, ok := safeResolveCodexPetSprite(petDir, spriteRel)
			if !ok {
				continue
			}
			st, _ := os.Stat(spriteAbs)
			var size int64
			if st != nil {
				size = st.Size()
			}
			ver := m.SpriteVersionNumber
			if ver != 2 {
				ver = 1
			}
			rows := 9
			if ver == 2 {
				rows = 11
			}
			disp := strings.TrimSpace(m.DisplayName)
			if disp == "" {
				disp = pid
			}
			seen[key] = true
			out = append(out, codexPetItemDTO{
				ID:                  pid,
				DirName:             dirName,
				DisplayName:         disp,
				Description:         strings.TrimSpace(m.Description),
				SpriteVersionNumber: ver,
				SpritesheetPath:     spriteRel,
				SpriteURL:           "/api/codex/pets/sprite?id=" + neturl.QueryEscape(dirName),
				FrameWidth:          codexPetFrameW,
				FrameHeight:         codexPetFrameH,
				Cols:                codexPetCols,
				Rows:                rows,
				Bytes:               size,
				RootDir:             root,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].DisplayName) < strings.ToLower(out[j].DisplayName)
	})
	return out
}

func isValidCodexSpriteMagic(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	// PNG
	if bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return true
	}
	// WEBP: RIFF....WEBP
	if bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return true
	}
	// GIF
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return true
	}
	return false
}

func installCodexPetFromZipBytes(zipBytes []byte, fallbackName string) (*codexPetItemDTO, error) {
	if len(zipBytes) == 0 || len(zipBytes) > codexPetMaxZipBytes {
		return nil, fmt.Errorf("宠物压缩包为空或超过 25MB 限制")
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, fmt.Errorf("无法解析 ZIP 压缩包: %w", err)
	}

	var manifestEntry *zip.File
	var manifestPrefix string
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(f.Name)), "./")
		if strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") || strings.HasPrefix(clean, "/") {
			return nil, fmt.Errorf("压缩包包含非法路径: %s", f.Name)
		}
		if strings.EqualFold(filepath.Base(clean), "pet.json") {
			dir := filepath.ToSlash(filepath.Dir(clean))
			if dir == "." {
				dir = ""
			} else {
				dir += "/"
			}
			// Prefer shallowest pet.json
			if manifestEntry == nil || len(dir) < len(manifestPrefix) {
				manifestEntry = f
				manifestPrefix = dir
			}
		}
	}
	if manifestEntry == nil {
		return nil, fmt.Errorf("压缩包中未找到 Codex 宠物清单 pet.json")
	}

	readZipFile := func(f *zip.File, maxBytes int64) ([]byte, error) {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		data, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > maxBytes {
			return nil, fmt.Errorf("文件 %s 超出大小限制", f.Name)
		}
		return data, nil
	}

	manifestBytes, err := readZipFile(manifestEntry, 256*1024)
	if err != nil {
		return nil, err
	}
	var m codexPetManifest
	if err := json.Unmarshal(manifestBytes, &m); err != nil {
		return nil, fmt.Errorf("pet.json 格式错误: %w", err)
	}
	spriteRel := strings.TrimSpace(m.SpritesheetPath)
	if spriteRel == "" {
		spriteRel = "spritesheet.webp"
	}
	if strings.Contains(spriteRel, "..") || filepath.IsAbs(spriteRel) {
		return nil, fmt.Errorf("非法 spritesheetPath: %s", spriteRel)
	}
	wantSpriteName := manifestPrefix + strings.TrimPrefix(filepath.ToSlash(spriteRel), "./")
	var spriteEntry *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(f.Name)), "./")
		if strings.EqualFold(clean, wantSpriteName) {
			spriteEntry = f
			break
		}
	}
	if spriteEntry == nil {
		return nil, fmt.Errorf("压缩包缺少 spritesheet 文件: %s", spriteRel)
	}
	spriteBytes, err := readZipFile(spriteEntry, codexPetMaxSpriteBytes)
	if err != nil {
		return nil, err
	}
	if !isValidCodexSpriteMagic(spriteBytes) {
		return nil, fmt.Errorf("精灵图必须是有效的 PNG/WebP/GIF 图像")
	}

	petID := sanitizeCodexPetID(m.ID)
	if petID == "" {
		petID = sanitizeCodexPetID(strings.TrimSuffix(filepath.Base(fallbackName), filepath.Ext(fallbackName)))
	}
	if petID == "" {
		petID = fmt.Sprintf("codex-pet-%d", time.Now().Unix())
	}
	m.ID = petID
	if strings.TrimSpace(m.DisplayName) == "" {
		m.DisplayName = petID
	}
	if m.SpriteVersionNumber != 2 {
		m.SpriteVersionNumber = 1
	}
	spriteBase := filepath.Base(spriteRel)
	m.SpritesheetPath = spriteBase
	normManifest, _ := json.MarshalIndent(m, "", "  ")

	targetDirs := []string{primaryCodexPetsDir()}
	defaultDotCodex := filepath.Join(homeDir(), ".codex")
	defaultPetsDir := filepath.Join(defaultDotCodex, "pets")
	if !strings.EqualFold(filepath.Clean(targetDirs[0]), filepath.Clean(defaultPetsDir)) && exists(defaultDotCodex) {
		targetDirs = append(targetDirs, defaultPetsDir)
	}

	for _, root := range targetDirs {
		dstDir := filepath.Join(root, petID)
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			return nil, fmt.Errorf("创建目录失败: %w", err)
		}
		if err := os.WriteFile(filepath.Join(dstDir, "pet.json"), normManifest, 0o600); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dstDir, spriteBase), spriteBytes, 0o600); err != nil {
			return nil, err
		}
	}

	items := scanInstalledCodexPets()
	for i := range items {
		if strings.EqualFold(items[i].DirName, petID) || strings.EqualFold(items[i].ID, petID) {
			cp := items[i]
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("宠物写入完成但扫描校验失败")
}

// GET /api/codex/pets
func apiCodexPetsList(w http.ResponseWriter, r *http.Request) {
	dirs := codexPetsDirs()
	installed := scanInstalledCodexPets()
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"petsDir":     dirs[0],
		"scannedDirs": dirs,
		"installed":   installed,
		"hatchCmd":    "$skill-installer hatch-pet",
		"spec":        "192×208 px · 8 列 · v1(9 行 57 帧) / v2(11 行 73 帧含 360° 视线跟随)",
	})
}

// GET /api/codex/pets/sprite?id=<dirName>
func apiCodexPetsSprite(w http.ResponseWriter, r *http.Request) {
	rawID := strings.TrimSpace(r.URL.Query().Get("id"))
	if !codexPetIDRe.MatchString(rawID) || strings.Contains(rawID, "..") || strings.ContainsAny(rawID, `/\`) {
		http.Error(w, "invalid pet id", http.StatusBadRequest)
		return
	}
	for _, root := range codexPetsDirs() {
		petDir := filepath.Join(root, rawID)
		rawManifest, err := os.ReadFile(filepath.Join(petDir, "pet.json"))
		if err != nil {
			continue
		}
		var m codexPetManifest
		if json.Unmarshal(rawManifest, &m) != nil {
			continue
		}
		spriteAbs, mime, ok := safeResolveCodexPetSprite(petDir, m.SpritesheetPath)
		if !ok {
			continue
		}
		data, derr := os.ReadFile(spriteAbs)
		if derr != nil || len(data) == 0 {
			continue
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=300")
		_, _ = w.Write(data)
		return
	}
	http.NotFound(w, r)
}

// POST /api/codex/pets/import
func apiCodexPetsImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ZipBase64 string `json:"zipBase64"`
		FileName  string `json:"fileName"`
		URL       string `json:"url"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, codexPetMaxZipBytes*2)).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	var zipBytes []byte
	fileName := strings.TrimSpace(body.FileName)

	if b64 := strings.TrimSpace(body.ZipBase64); b64 != "" {
		if idx := strings.Index(b64, ","); idx >= 0 && strings.HasPrefix(b64[:idx], "data:") {
			b64 = b64[idx+1:]
		}
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "Base64 解码失败"})
			return
		}
		zipBytes = raw
	} else if u := strings.TrimSpace(body.URL); u != "" {
		parsed, err := neturl.Parse(u)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || isPrivateOrLoopbackHost(parsed.Hostname()) {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "仅支持公网 HTTPS 宠物压缩包链接"})
			return
		}
		client := &http.Client{Timeout: 25 * time.Second}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u, nil)
		if err != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		req.Header.Set("User-Agent", appName+"/"+version)
		resp, err := client.Do(req)
		if err != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "下载宠物包失败: " + err.Error()})
			return
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, codexPetMaxZipBytes+1))
		resp.Body.Close()
		if rerr != nil || resp.StatusCode != http.StatusOK || len(raw) > codexPetMaxZipBytes {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": fmt.Sprintf("下载宠物包失败 (HTTP %d)", resp.StatusCode)})
			return
		}
		zipBytes = raw
		if fileName == "" {
			fileName = filepath.Base(parsed.Path)
		}
	} else {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请上传 .zip 宠物包或提供 HTTPS 链接"})
		return
	}

	pet, err := installCodexPetFromZipBytes(zipBytes, fileName)
	if err != nil {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"pet":       pet,
		"installed": scanInstalledCodexPets(),
	})
}

// POST /api/codex/pets/delete
func apiCodexPetsDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	rawID := strings.TrimSpace(body.ID)
	if !codexPetIDRe.MatchString(rawID) || strings.Contains(rawID, "..") || strings.ContainsAny(rawID, `/\`) {
		http.Error(w, "invalid pet id", http.StatusBadRequest)
		return
	}
	removed := false
	for _, root := range codexPetsDirs() {
		target := filepath.Join(root, rawID)
		absRoot, err1 := filepath.Abs(root)
		absTarget, err2 := filepath.Abs(target)
		if err1 != nil || err2 != nil {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(absTarget), strings.ToLower(absRoot+string(os.PathSeparator))) || filepath.Dir(absTarget) != absRoot {
			continue
		}
		if exists(absTarget) {
			if os.RemoveAll(absTarget) == nil {
				removed = true
			}
		}
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"removed":   removed,
		"installed": scanInstalledCodexPets(),
	})
}

// POST /api/codex/pets/open-dir
func apiCodexPetsOpenDir(w http.ResponseWriter, r *http.Request) {
	dir := primaryCodexPetsDir()
	_ = os.MkdirAll(dir, 0o755)
	openFolderInFileManager(dir)
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "petsDir": dir})
}

func isPrivateOrLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(strings.Trim(host, "[]")))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
	}
	return false
}
