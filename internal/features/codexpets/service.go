package codexpets

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/security"
)

const (
	MaxZipBytes    = 25 * 1024 * 1024
	MaxSpriteBytes = 22 * 1024 * 1024
	FrameWidth     = 192
	FrameHeight    = 208
	SpriteCols     = 8
)

var petIDRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

type Manifest struct {
	ID                  string `json:"id"`
	DisplayName         string `json:"displayName"`
	Description         string `json:"description"`
	SpriteVersionNumber int    `json:"spriteVersionNumber"`
	SpritesheetPath     string `json:"spritesheetPath"`
}

type PetDTO struct {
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

// Deps provides all external environment hooks needed by Codex Pets without globals.
type Deps struct {
	CodexHomeDir func() string
	HomeDir      func() string
	UserAgent    func() string
	OpenFolder   func(dir string)
}

type Service struct {
	deps Deps
}

func NewService(deps Deps) *Service {
	return &Service{deps: deps}
}

func (s *Service) PetsDirs() []string {
	primary := filepath.Join(s.deps.CodexHomeDir(), "pets")
	fallback := filepath.Join(s.deps.HomeDir(), ".codex", "pets")
	dirs := []string{primary}
	if !strings.EqualFold(filepath.Clean(primary), filepath.Clean(fallback)) {
		dirs = append(dirs, fallback)
	}
	return dirs
}

func (s *Service) PrimaryPetsDir() string {
	return filepath.Join(s.deps.CodexHomeDir(), "pets")
}

func SanitizeID(raw string) string {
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
	if !petIDRe.MatchString(out) {
		return ""
	}
	return out
}

func safeResolveSprite(petDir, relPath string) (string, string, bool) {
	rel := strings.TrimSpace(relPath)
	if rel == "" {
		rel = "spritesheet.webp"
	}
	absFile, err := security.SafeResolveWithin(petDir, rel)
	if err != nil {
		return "", "", false
	}
	var mime string
	switch strings.ToLower(filepath.Ext(absFile)) {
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
	if err != nil || st.IsDir() || st.Size() <= 0 || st.Size() > MaxSpriteBytes {
		return "", "", false
	}
	return absFile, mime, true
}

func IsValidSpriteMagic(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	if bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return true
	}
	if bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return true
	}
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return true
	}
	return false
}

func (s *Service) ScanInstalled() []PetDTO {
	seen := map[string]bool{}
	out := make([]PetDTO, 0)
	for _, root := range s.PetsDirs() {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() || !petIDRe.MatchString(ent.Name()) {
				continue
			}
			dirName := ent.Name()
			petDir := filepath.Join(root, dirName)
			rawManifest, err := os.ReadFile(filepath.Join(petDir, "pet.json"))
			if err != nil || len(rawManifest) == 0 || len(rawManifest) > 256*1024 {
				continue
			}
			var m Manifest
			if json.Unmarshal(rawManifest, &m) != nil {
				continue
			}
			pid := SanitizeID(m.ID)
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
					if _, _, ok := safeResolveSprite(petDir, cand); ok {
						spriteRel = cand
						break
					}
				}
			}
			spriteAbs, _, ok := safeResolveSprite(petDir, spriteRel)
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
			out = append(out, PetDTO{
				ID:                  pid,
				DirName:             dirName,
				DisplayName:         disp,
				Description:         strings.TrimSpace(m.Description),
				SpriteVersionNumber: ver,
				SpritesheetPath:     spriteRel,
				SpriteURL:           "/api/codex/pets/sprite?id=" + neturl.QueryEscape(dirName),
				FrameWidth:          FrameWidth,
				FrameHeight:         FrameHeight,
				Cols:                SpriteCols,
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

func (s *Service) InstallFromZipBytes(zipBytes []byte, fallbackName string) (*PetDTO, error) {
	if len(zipBytes) == 0 || len(zipBytes) > MaxZipBytes {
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
	var m Manifest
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
	spriteBytes, err := readZipFile(spriteEntry, MaxSpriteBytes)
	if err != nil {
		return nil, err
	}
	if !IsValidSpriteMagic(spriteBytes) {
		return nil, fmt.Errorf("精灵图必须是有效的 PNG/WebP/GIF 图像")
	}

	petID := SanitizeID(m.ID)
	if petID == "" {
		petID = SanitizeID(strings.TrimSuffix(filepath.Base(fallbackName), filepath.Ext(fallbackName)))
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

	targetDirs := []string{s.PrimaryPetsDir()}
	defaultDotCodex := filepath.Join(s.deps.HomeDir(), ".codex")
	defaultPetsDir := filepath.Join(defaultDotCodex, "pets")
	if !strings.EqualFold(filepath.Clean(targetDirs[0]), filepath.Clean(defaultPetsDir)) && fsutil.Exists(defaultDotCodex) {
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
	for _, it := range s.ScanInstalled() {
		if strings.EqualFold(it.DirName, petID) || strings.EqualFold(it.ID, petID) {
			cp := it
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("宠物写入完成但扫描校验失败")
}

func (s *Service) HandleList(w http.ResponseWriter, _ *http.Request) {
	dirs := s.PetsDirs()
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"petsDir":     dirs[0],
		"scannedDirs": dirs,
		"installed":   s.ScanInstalled(),
		"hatchCmd":    "$skill-installer hatch-pet",
		"spec":        "192×208 px · 8 列 · v1(9 行 57 帧) / v2(11 行 73 帧含 360° 视线跟随)",
	})
}

func (s *Service) HandleSprite(w http.ResponseWriter, r *http.Request) {
	rawID := strings.TrimSpace(r.URL.Query().Get("id"))
	if !petIDRe.MatchString(rawID) || strings.Contains(rawID, "..") || strings.ContainsAny(rawID, `/\`) {
		http.Error(w, "invalid pet id", http.StatusBadRequest)
		return
	}
	for _, root := range s.PetsDirs() {
		petDir := filepath.Join(root, rawID)
		rawManifest, err := os.ReadFile(filepath.Join(petDir, "pet.json"))
		if err != nil {
			continue
		}
		var m Manifest
		if json.Unmarshal(rawManifest, &m) != nil {
			continue
		}
		spriteAbs, mime, ok := safeResolveSprite(petDir, m.SpritesheetPath)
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

func (s *Service) HandleImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ZipBase64 string `json:"zipBase64"`
		FileName  string `json:"fileName"`
		URL       string `json:"url"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, MaxZipBytes*2)).Decode(&body); err != nil {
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
		parsed, err := security.ValidatePublicHTTPSURL(u)
		if err != nil {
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
		if s.deps.UserAgent != nil {
			req.Header.Set("User-Agent", s.deps.UserAgent())
		}
		resp, err := client.Do(req)
		if err != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "下载宠物包失败: " + err.Error()})
			return
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, MaxZipBytes+1))
		resp.Body.Close()
		if rerr != nil || resp.StatusCode != http.StatusOK || len(raw) > MaxZipBytes {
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

	pet, err := s.InstallFromZipBytes(zipBytes, fileName)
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
		"installed": s.ScanInstalled(),
	})
}

func (s *Service) HandleDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	rawID := strings.TrimSpace(body.ID)
	if !petIDRe.MatchString(rawID) || strings.Contains(rawID, "..") || strings.ContainsAny(rawID, `/\`) {
		http.Error(w, "invalid pet id", http.StatusBadRequest)
		return
	}
	removed := false
	for _, root := range s.PetsDirs() {
		absTarget, err := security.SafeResolveWithin(root, rawID)
		if err != nil {
			continue
		}
		absRoot, _ := filepath.Abs(root)
		if filepath.Dir(absTarget) != absRoot {
			continue
		}
		if fsutil.Exists(absTarget) && os.RemoveAll(absTarget) == nil {
			removed = true
		}
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"removed":   removed,
		"installed": s.ScanInstalled(),
	})
}

func (s *Service) HandleOpenDir(w http.ResponseWriter, _ *http.Request) {
	dir := s.PrimaryPetsDir()
	_ = os.MkdirAll(dir, 0o755)
	if s.deps.OpenFolder != nil {
		s.deps.OpenFolder(dir)
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "petsDir": dir})
}
