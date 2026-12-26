package skins

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// ============================================================================
// OHLAO v2.7.0 统一 4 层主题模版引擎（WCAG AA 护眼校色 / 主图吸色 / 实时 SVG 预览 / 跨端下发）
// ============================================================================

type TemplateContrastReport struct {
	Body    float64 `json:"body"`
	Button  float64 `json:"button"`
	Comment float64 `json:"comment"`
	PassAA  bool    `json:"passAA"`
}

type templateDerivedPalette struct {
	Mode             string                 `json:"mode"`
	Source           string                 `json:"source"`
	Background       string                 `json:"background"`
	Surface          string                 `json:"surface"`
	Card             string                 `json:"card"`
	Foreground       string                 `json:"foreground"`
	Muted            string                 `json:"muted"`
	Accent           string                 `json:"accent"`
	AccentForeground string                 `json:"accentForeground"`
	Secondary        string                 `json:"secondary"`
	Border           string                 `json:"border"`
	Contrast         TemplateContrastReport `json:"contrast"`
	Seeds            map[string]any         `json:"seeds"`
	Syntax           map[string]any         `json:"syntax"`
}

func tplHexToRGB(raw string) (uint8, uint8, uint8, bool) {
	h := SanitizeSkinHexColor(raw)
	if len(h) != 7 || h[0] != '#' {
		return 0, 0, 0, false
	}
	var rv, gv, bv int
	if _, err := fmt.Sscanf(h, "#%02X%02X%02X", &rv, &gv, &bv); err != nil {
		return 0, 0, 0, false
	}
	return uint8(rv), uint8(gv), uint8(bv), true
}

func tplRGBToHex(r, g, b uint8) string {
	return fmt.Sprintf("#%02X%02X%02X", r, g, b)
}

func tplClamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func tplRGBToHSL(r8, g8, b8 uint8) (h, s, l float64) {
	r := float64(r8) / 255.0
	g := float64(g8) / 255.0
	b := float64(b8) / 255.0
	maxC := math.Max(r, math.Max(g, b))
	minC := math.Min(r, math.Min(g, b))
	l = (maxC + minC) / 2.0
	d := maxC - minC
	if d == 0 {
		return 0, 0, l
	}
	if l > 0.5 {
		s = d / (2.0 - maxC - minC)
	} else {
		s = d / (maxC + minC)
	}
	switch maxC {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60.0
	if h < 0 {
		h += 360.0
	}
	return h, s, l
}

func tplHSLToRGB(h, s, l float64) (uint8, uint8, uint8) {
	h = math.Mod(h, 360.0)
	if h < 0 {
		h += 360.0
	}
	s = tplClamp01(s)
	l = tplClamp01(l)
	if s == 0 {
		v := uint8(math.Round(l * 255.0))
		return v, v, v
	}
	var q float64
	if l < 0.5 {
		q = l * (1.0 + s)
	} else {
		q = l + s - l*s
	}
	p := 2.0*l - q
	hk := h / 360.0
	hue2rgb := func(t float64) float64 {
		if t < 0 {
			t += 1
		}
		if t > 1 {
			t -= 1
		}
		if t < 1.0/6.0 {
			return p + (q-p)*6.0*t
		}
		if t < 0.5 {
			return q
		}
		if t < 2.0/3.0 {
			return p + (q-p)*(2.0/3.0-t)*6.0
		}
		return p
	}
	r := uint8(math.Round(tplClamp01(hue2rgb(hk+1.0/3.0)) * 255.0))
	g := uint8(math.Round(tplClamp01(hue2rgb(hk)) * 255.0))
	b := uint8(math.Round(tplClamp01(hue2rgb(hk-1.0/3.0)) * 255.0))
	return r, g, b
}

func tplHSLToHex(h, s, l float64) string {
	r, g, b := tplHSLToRGB(h, s, l)
	return tplRGBToHex(r, g, b)
}

func tplSRGBToLinear(c8 uint8) float64 {
	v := float64(c8) / 255.0
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func tplRelativeLuminance(hexStr string) float64 {
	r, g, b, ok := tplHexToRGB(hexStr)
	if !ok {
		return 0
	}
	return 0.2126*tplSRGBToLinear(r) + 0.7152*tplSRGBToLinear(g) + 0.0722*tplSRGBToLinear(b)
}

func tplContrastRatio(hexA, hexB string) float64 {
	la := tplRelativeLuminance(hexA)
	lb := tplRelativeLuminance(hexB)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func tplRound2(v float64) float64 {
	return math.Round(v*100) / 100
}

// tplEnsureContrast 调整前景明度以保证与背景达到 WCAG 最低对比度 minRatio。
func tplEnsureContrast(fgHex, bgHex string, minRatio float64, preferLight bool) string {
	if tplContrastRatio(fgHex, bgHex) >= minRatio {
		return fgHex
	}
	r, g, b, ok := tplHexToRGB(fgHex)
	if !ok {
		if preferLight {
			return "#F4F6FA"
		}
		return "#111318"
	}
	h, s, l := tplRGBToHSL(r, g, b)
	step := 0.03
	if !preferLight {
		step = -0.03
	}
	curL := l
	for i := 0; i < 36; i++ {
		curL = tplClamp01(curL + step)
		// 极亮/极暗区间温和收窄饱和度避免刺眼色溢
		curS := s
		if curL > 0.85 || curL < 0.15 {
			curS = math.Min(curS, 0.35)
		}
		cand := tplHSLToHex(h, curS, curL)
		if tplContrastRatio(cand, bgHex) >= minRatio {
			return cand
		}
		if curL <= 0.01 || curL >= 0.99 {
			break
		}
	}
	if tplContrastRatio("#FFFFFF", bgHex) >= tplContrastRatio("#0E111B", bgHex) {
		return "#F4F6FA"
	}
	return "#111318"
}

// tplEnsureAccentAndButtonFG 同时保证强调色在背景上清晰可辨，且按钮文字与强调色对比度 >= 4.5:1（WCAG AA）。
func tplEnsureAccentAndButtonFG(accentHex, bgHex, mode string) (safeAccent, safeAccentFG string) {
	r, g, b, ok := tplHexToRGB(accentHex)
	if !ok {
		if mode == "light" {
			return "#1D4ED8", "#FFFFFF"
		}
		return "#7EB0FC", "#0E111B"
	}
	h, s, l := tplRGBToHSL(r, g, b)
	if s < 0.12 {
		s = 0.25
	}
	if mode == "dark" {
		// 深色模式按钮底色偏向柔和亮调（搭配深色字 #0E111B，对比度天然高且护眼）
		l = math.Max(0.58, math.Min(0.76, l))
		s = math.Min(0.78, math.Max(0.32, s))
	} else {
		// 浅色模式按钮底色偏向稳重深调（搭配纯白字 #FFFFFF）
		l = math.Max(0.30, math.Min(0.46, l))
		s = math.Min(0.76, math.Max(0.28, s))
	}
	cand := tplHSLToHex(h, s, l)

	pickFG := func(ac string) (string, float64) {
		cWhite := tplContrastRatio("#FFFFFF", ac)
		cDark := tplContrastRatio("#0E111B", ac)
		if cWhite >= cDark {
			return "#FFFFFF", cWhite
		}
		return "#0E111B", cDark
	}

	fg, ratio := pickFG(cand)
	if ratio >= 4.5 && tplContrastRatio(cand, bgHex) >= 3.0 {
		return cand, fg
	}
	// 逐步微调明度直至同时满足按钮 >= 4.5:1 且与背景 >= 3.0:1
	for i := 1; i <= 25; i++ {
		delta := float64(i) * 0.025
		var tryL float64
		if mode == "dark" {
			tryL = tplClamp01(l + delta)
		} else {
			tryL = tplClamp01(l - delta)
		}
		tryHex := tplHSLToHex(h, s, tryL)
		tryFG, tryRatio := pickFG(tryHex)
		if tryRatio >= 4.5 && tplContrastRatio(tryHex, bgHex) >= 3.0 {
			return tryHex, tryFG
		}
	}
	if mode == "dark" {
		return "#7EB0FC", "#0E111B"
	}
	return "#1D4ED8", "#FFFFFF"
}

// deriveTemplatePalette 根据模式与种子色推导全套满足 WCAG AA 护眼对比度的通用色板与 Antigravity seeds/syntax。
func deriveTemplatePalette(mode, bgSeed, accentSeed, secondarySeed, source string) templateDerivedPalette {
	normMode := strings.ToLower(strings.TrimSpace(mode))
	if normMode != "light" && normMode != "dark" {
		if bgSeed != "" {
			normMode = inferModeFromHex(bgSeed)
		} else {
			normMode = "dark"
		}
	}

	basePackID := "carbon-element"
	if normMode == "light" {
		basePackID = "muse"
	}
	basePack, _ := FindCraftSkinPack(basePackID)

	rawAccent := SanitizeSkinHexColor(accentSeed)
	if rawAccent == "" {
		rawAccent = basePack.Accent
	}
	ar, ag, ab, _ := tplHexToRGB(rawAccent)
	ah, as, _ := tplRGBToHSL(ar, ag, ab)

	rawSec := SanitizeSkinHexColor(secondarySeed)
	if rawSec == "" {
		rawSec = tplHSLToHex(ah+42, math.Max(0.35, math.Min(0.75, as)), 0.56)
	}

	// 推导低眩光护眼背景色与层级表面色
	var bgHex, surfaceHex, cardHex, borderHex, fgHex, mutedHex string
	if cleanBG := SanitizeSkinHexColor(bgSeed); cleanBG != "" {
		br, bgC, bb, _ := tplHexToRGB(cleanBG)
		bh, bs, bl := tplRGBToHSL(br, bgC, bb)
		if normMode == "dark" {
			// 若用户给的深色背景偏亮或高饱和，温和压入护眼深底区间
			bl = math.Max(0.06, math.Min(0.14, bl))
			bs = math.Min(0.24, bs)
			bgHex = tplHSLToHex(bh, bs, bl)
			surfaceHex = tplHSLToHex(bh, bs, math.Min(0.19, bl+0.03))
			cardHex = tplHSLToHex(bh, bs, math.Min(0.23, bl+0.06))
			borderHex = tplHSLToHex(bh, math.Min(0.22, bs+0.03), math.Min(0.30, bl+0.12))
		} else {
			bl = math.Max(0.94, math.Min(0.99, bl))
			bs = math.Min(0.20, bs)
			bgHex = tplHSLToHex(bh, bs, bl)
			surfaceHex = tplHSLToHex(bh, bs, math.Max(0.90, bl-0.025))
			cardHex = "#FFFFFF"
			borderHex = tplHSLToHex(bh, math.Min(0.18, bs+0.02), math.Max(0.82, bl-0.11))
		}
	} else {
		tintS := math.Min(0.16, as*0.25)
		if normMode == "dark" {
			bgHex = tplHSLToHex(ah, tintS, 0.10)
			surfaceHex = tplHSLToHex(ah, tintS, 0.13)
			cardHex = tplHSLToHex(ah, tintS, 0.16)
			borderHex = tplHSLToHex(ah, math.Min(0.20, tintS+0.03), 0.24)
		} else {
			bgHex = tplHSLToHex(ah, math.Min(0.14, tintS), 0.98)
			surfaceHex = tplHSLToHex(ah, math.Min(0.16, tintS), 0.95)
			cardHex = "#FFFFFF"
			borderHex = tplHSLToHex(ah, math.Min(0.15, tintS), 0.87)
		}
	}

	if normMode == "dark" {
		fgHex = tplEnsureContrast("#E8ECF4", bgHex, 7.0, true)
		mutedHex = tplEnsureContrast("#939EAE", bgHex, 3.5, true)
	} else {
		fgHex = tplEnsureContrast("#181A20", bgHex, 7.0, false)
		mutedHex = tplEnsureContrast("#5F6775", bgHex, 3.5, false)
	}

	safeAccent, safeAccentFG := tplEnsureAccentAndButtonFG(rawAccent, bgHex, normMode)
	safeSecondary := tplEnsureContrast(rawSec, bgHex, 3.2, normMode == "dark")

	pack := basePack
	pack.Mode = normMode
	pack.Background = bgHex
	pack.Surface = surfaceHex
	pack.Card = cardHex
	pack.Foreground = fgHex
	pack.Muted = mutedHex
	pack.Accent = safeAccent
	pack.AccentForeground = safeAccentFG
	pack.Secondary = safeSecondary
	pack.Border = borderHex
	pack.Syntax.Comment = mutedHex
	pack.Syntax.Keyword = safeAccent
	pack.Syntax.Function = safeSecondary

	bodyRatio := tplRound2(tplContrastRatio(fgHex, bgHex))
	btnRatio := tplRound2(tplContrastRatio(safeAccentFG, safeAccent))
	cmtRatio := tplRound2(tplContrastRatio(mutedHex, bgHex))

	return templateDerivedPalette{
		Mode:             normMode,
		Source:           FirstNonEmptyStr(source, "derived"),
		Background:       bgHex,
		Surface:          surfaceHex,
		Card:             cardHex,
		Foreground:       fgHex,
		Muted:            mutedHex,
		Accent:           safeAccent,
		AccentForeground: safeAccentFG,
		Secondary:        safeSecondary,
		Border:           borderHex,
		Contrast: TemplateContrastReport{
			Body:    bodyRatio,
			Button:  btnRatio,
			Comment: cmtRatio,
			PassAA:  bodyRatio >= 4.5 && btnRatio >= 4.5 && cmtRatio >= 3.0,
		},
		Seeds:  buildAntigravityThemeSeeds(pack),
		Syntax: buildAntigravityPrismSyntax(pack),
	}
}

// extractDominantColorsFromImageBytes 从 PNG/JPEG 字节采样提取主背景倾向、第一强调色与第二辅色。
func extractDominantColorsFromImageBytes(raw []byte) (bgHint, accentHex, secondaryHex string, ok bool) {
	if len(raw) == 0 || len(raw) > 16*1024*1024 {
		return "", "", "", false
	}
	cfgImg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfgImg.Width <= 0 || cfgImg.Height <= 0 || cfgImg.Width > 12000 || cfgImg.Height > 12000 {
		return "", "", "", false
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", "", "", false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return "", "", "", false
	}

	stepX := w / 48
	if stepX < 1 {
		stepX = 1
	}
	stepY := h / 48
	if stepY < 1 {
		stepY = 1
	}

	type hueBucket struct {
		weight float64
		sumR   float64
		sumG   float64
		sumB   float64
		hueDeg float64
	}
	buckets := make([]hueBucket, 24)
	var totalR, totalG, totalB, totalCount float64

	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r16, g16, b16, a16 := img.At(x, y).RGBA()
			if a16 < 0x4000 {
				continue
			}
			r8 := uint8(r16 >> 8)
			g8 := uint8(g16 >> 8)
			b8 := uint8(b16 >> 8)
			totalR += float64(r8)
			totalG += float64(g8)
			totalB += float64(b8)
			totalCount += 1.0

			hue, sat, lit := tplRGBToHSL(r8, g8, b8)
			if sat < 0.16 || lit < 0.10 || lit > 0.90 {
				continue
			}
			bin := int(math.Floor(hue/15.0)) % 24
			if bin < 0 {
				bin += 24
			}
			wt := sat * (1.0 - math.Abs(lit-0.52)*0.85)
			if wt < 0.05 {
				wt = 0.05
			}
			buckets[bin].weight += wt
			buckets[bin].sumR += float64(r8) * wt
			buckets[bin].sumG += float64(g8) * wt
			buckets[bin].sumB += float64(b8) * wt
			buckets[bin].hueDeg = float64(bin)*15.0 + 7.5
		}
	}
	if totalCount == 0 {
		return "", "", "", false
	}
	bgHint = tplRGBToHex(
		uint8(math.Round(totalR/totalCount)),
		uint8(math.Round(totalG/totalCount)),
		uint8(math.Round(totalB/totalCount)),
	)

	bestIdx := -1
	for i := range buckets {
		if buckets[i].weight > 0 && (bestIdx < 0 || buckets[i].weight > buckets[bestIdx].weight) {
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return bgHint, "", "", true
	}
	b1 := buckets[bestIdx]
	accentHex = tplRGBToHex(
		uint8(math.Round(b1.sumR/b1.weight)),
		uint8(math.Round(b1.sumG/b1.weight)),
		uint8(math.Round(b1.sumB/b1.weight)),
	)

	secIdx := -1
	for i := range buckets {
		if i == bestIdx || buckets[i].weight <= 0 {
			continue
		}
		diff := math.Abs(buckets[i].hueDeg - b1.hueDeg)
		if diff > 180 {
			diff = 360 - diff
		}
		if diff < 35 {
			continue
		}
		if secIdx < 0 || buckets[i].weight > buckets[secIdx].weight {
			secIdx = i
		}
	}
	if secIdx >= 0 {
		b2 := buckets[secIdx]
		secondaryHex = tplRGBToHex(
			uint8(math.Round(b2.sumR/b2.weight)),
			uint8(math.Round(b2.sumG/b2.weight)),
			uint8(math.Round(b2.sumB/b2.weight)),
		)
	}
	return bgHint, accentHex, secondaryHex, true
}

func extractDominantColorsFromImageFile(absPath string) (bgHint, accentHex, secondaryHex string, ok bool) {
	st, err := os.Stat(absPath)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 16*1024*1024 {
		return "", "", "", false
	}
	ext := strings.ToLower(filepath.Ext(absPath))
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
		return "", "", "", false
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return "", "", "", false
	}
	return extractDominantColorsFromImageBytes(raw)
}

func decodeSafeImageDataURL(dataURL string) ([]byte, bool) {
	s := strings.TrimSpace(dataURL)
	if len(s) == 0 || len(s) > 8*1024*1024 {
		return nil, false
	}
	low := strings.ToLower(s)
	if !strings.HasPrefix(low, "data:image/png;base64,") && !strings.HasPrefix(low, "data:image/jpeg;base64,") && !strings.HasPrefix(low, "data:image/jpg;base64,") {
		return nil, false
	}
	comma := strings.IndexByte(s, ',')
	if comma < 0 {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s[comma+1:]))
	if err != nil || len(raw) == 0 || len(raw) > 6*1024*1024 {
		return nil, false
	}
	return raw, true
}

// POST /api/skins/template/extract-palette
func HandleSkinsTemplateExtractPalette(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	var req struct {
		WallpaperPath string `json:"wallpaperPath"`
		WallpaperURL  string `json:"wallpaperUrl"`
		PresetID      string `json:"presetId"`
		PackID        string `json:"packId"`
		Mode          string `json:"mode"`
		Background    string `json:"background"`
		Accent        string `json:"accent"`
		Secondary     string `json:"secondary"`
		ImageDataURL  string `json:"imageDataUrl"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 8*1024*1024+1024)).Decode(&req); err != nil && err != io.EOF {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
			return
		}
	}

	source := "seed"
	extractedBG := ""
	extractedAccent := ""
	extractedSec := ""

	if rawImg, ok := decodeSafeImageDataURL(req.ImageDataURL); ok {
		if bgH, acH, secH, ok2 := extractDominantColorsFromImageBytes(rawImg); ok2 {
			extractedBG, extractedAccent, extractedSec = bgH, acH, secH
			source = "image-upload"
		}
	}

	if source == "seed" {
		if pid := sanitizeSkinWallpaperPreset(req.PresetID); pid != "" {
			if pngPath, err := EnsureBuiltinWallpaperPNG(pid); err == nil && pngPath != "" {
				if bgH, acH, secH, ok2 := extractDominantColorsFromImageFile(pngPath); ok2 {
					extractedBG, extractedAccent, extractedSec = bgH, acH, secH
					source = "preset:" + pid
				}
			}
		}
	}

	if source == "seed" {
		rawLocal := FirstNonEmptyStr(req.WallpaperPath, req.WallpaperURL)
		if rawLocal != "" {
			if safePath, _, err := validateSafeLocalMediaFile(rawLocal, false); err == nil && safePath != "" {
				if bgH, acH, secH, ok2 := extractDominantColorsFromImageFile(safePath); ok2 {
					extractedBG, extractedAccent, extractedSec = bgH, acH, secH
					source = "wallpaper-file"
				} else {
					source = "wallpaper-fallback"
				}
			}
		}
	}

	// 若未传任何显式颜色也未传图源，尝试按 packId 或当前 DIY 壁纸提取
	if source == "seed" && SanitizeSkinHexColor(req.Accent) == "" && SanitizeSkinHexColor(req.Background) == "" {
		if req.PackID != "" {
			if p, ok := FindCraftSkinPack(req.PackID); ok {
				extractedBG = p.Background
				extractedAccent = p.Accent
				extractedSec = p.Secondary
				if req.Mode == "" {
					req.Mode = p.Mode
				}
				source = "pack:" + p.ID
			}
		}
	}

	bgSeed := FirstNonEmptyStr(SanitizeSkinHexColor(req.Background), extractedBG)
	acSeed := FirstNonEmptyStr(SanitizeSkinHexColor(req.Accent), extractedAccent)
	secSeed := FirstNonEmptyStr(SanitizeSkinHexColor(req.Secondary), extractedSec)

	derived := deriveTemplatePalette(req.Mode, bgSeed, acSeed, secSeed, source)

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":               true,
		"mode":             derived.Mode,
		"source":           derived.Source,
		"background":       derived.Background,
		"surface":          derived.Surface,
		"card":             derived.Card,
		"foreground":       derived.Foreground,
		"muted":            derived.Muted,
		"accent":           derived.Accent,
		"accentForeground": derived.AccentForeground,
		"secondary":        derived.Secondary,
		"border":           derived.Border,
		"contrast":         derived.Contrast,
		"seeds":            derived.Seeds,
		"syntax":           derived.Syntax,
		"extracted": map[string]string{
			"background": extractedBG,
			"accent":     extractedAccent,
			"secondary":  extractedSec,
		},
		"palette": map[string]string{
			"background":       derived.Background,
			"surface":          derived.Surface,
			"card":             derived.Card,
			"foreground":       derived.Foreground,
			"muted":            derived.Muted,
			"accent":           derived.Accent,
			"accentForeground": derived.AccentForeground,
			"secondary":        derived.Secondary,
			"border":           derived.Border,
		},
	})
}

// GET / POST /api/skins/template/preview-svg
func HandleSkinsTemplatePreviewSVG(w http.ResponseWriter, r *http.Request) {
	var params struct {
		Style      string `json:"style"`
		Mode       string `json:"mode"`
		PackID     string `json:"packId"`
		Accent     string `json:"accent"`
		Secondary  string `json:"secondary"`
		BG         string `json:"bg"`
		Background string `json:"background"`
		FG         string `json:"fg"`
		Foreground string `json:"foreground"`
		Border     string `json:"border"`
		BadgeCode  string `json:"badgeCode"`
		BadgeLabel string `json:"badgeLabel"`
		Surface    string `json:"surface"`
	}
	if r.Method == http.MethodPost && r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&params)
	}
	q := r.URL.Query()
	pick := func(cur string, keys ...string) string {
		if strings.TrimSpace(cur) != "" {
			return strings.TrimSpace(cur)
		}
		for _, k := range keys {
			if v := strings.TrimSpace(q.Get(k)); v != "" {
				return v
			}
		}
		return ""
	}

	style := sanitizeSkinEnum(pick(params.Style, "style", "chatColumnStyle"), skinAllowedChatColumnStyles, "orbital")
	mode := strings.ToLower(pick(params.Mode, "mode"))
	packID := pick(params.PackID, "packId")
	surface := strings.ToLower(pick(params.Surface, "surface"))
	if surface != "chat" {
		surface = "chatColumn"
	}

	var basePack CraftSkinPack
	if packID != "" {
		if p, ok := FindCraftSkinPack(packID); ok {
			basePack = p
		}
	}
	if basePack.ID == "" {
		if mode == "light" {
			basePack, _ = FindCraftSkinPack("muse")
		} else {
			basePack, _ = FindCraftSkinPack("carbon-element")
		}
	}
	if mode == "light" || mode == "dark" {
		basePack.Mode = mode
	}
	if v := SanitizeSkinHexColor(pick(params.Background, "background", "bg")); v != "" {
		basePack.Background = v
	} else if v := SanitizeSkinHexColor(params.BG); v != "" {
		basePack.Background = v
	}
	if v := SanitizeSkinHexColor(pick(params.Foreground, "foreground", "fg")); v != "" {
		basePack.Foreground = v
	} else if v := SanitizeSkinHexColor(params.FG); v != "" {
		basePack.Foreground = v
	}
	if v := SanitizeSkinHexColor(pick(params.Accent, "accent", "primary")); v != "" {
		basePack.Accent = v
	}
	if v := SanitizeSkinHexColor(pick(params.Secondary, "secondary")); v != "" {
		basePack.Secondary = v
	}
	if v := SanitizeSkinHexColor(pick(params.Border, "border")); v != "" {
		basePack.Border = v
	}

	_, defCode, defLabel := defaultTemplateMetaForPack(basePack.ID)
	badgeCode := FirstNonEmptyStr(sanitizeSkinBadgeText(pick(params.BadgeCode, "badgeCode"), 16), defCode)
	badgeLabel := FirstNonEmptyStr(sanitizeSkinBadgeText(pick(params.BadgeLabel, "badgeLabel"), 24), defLabel)

	var svgText string
	if style == "none" && surface == "chatColumn" {
		svgText = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 480"></svg>`
	} else if surface == "chat" {
		svgText = BuildOhlaoChatBackdropSVG(basePack, style)
	} else {
		svgText = BuildOhlaoChatColumnSVGWithTemplate(basePack, style, badgeCode, badgeLabel)
	}
	if err := ValidateAGThemeSVGBytes([]byte(svgText), surface+".svg"); err != nil {
		http.Error(w, "generated svg rejected by safety validator", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(svgText))
}

// POST /api/skins/template/apply
func HandleSkinsTemplateApply(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	var req struct {
		Name             string                  `json:"name"`
		PackID           string                  `json:"packId"`
		Mode             string                  `json:"mode"`
		ChatColumnStyle  string                  `json:"chatColumnStyle"`
		BadgeCode        string                  `json:"badgeCode"`
		BadgeLabel       string                  `json:"badgeLabel"`
		HomeChatSplit    *bool                   `json:"homeChatSplit"`
		IncludePet       *bool                   `json:"includePet"`
		Palette          *skinDIYPaletteOverride `json:"palette"`
		AccentOverride   string                  `json:"accentOverride"`
		Secondary        string                  `json:"secondary"`
		WallpaperPreset  string                  `json:"wallpaperPreset"`
		WallpaperURL     string                  `json:"wallpaperUrl"`
		ChatWallpaperURL *string                 `json:"chatWallpaperUrl"`
		WallpaperFit     string                  `json:"wallpaperFit"`
		IncludeElectron  bool                    `json:"includeElectron"`
		Targets          *[]string               `json:"targets"`
		Scopes           []string                `json:"scopes"`
	}
	if r.Body == nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少请求体"})
		return
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	// 严格尊重显式空数组 targets: []，绝不悄悄回退覆盖全部客户端
	if req.Targets != nil && len(*req.Targets) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请至少勾选 1 个要下发的目标客户端"})
		return
	}

	SkinMu.Lock()
	curDIY := LoadSkinDIYConfig()
	curState := LoadSkinPersistedState()
	SkinMu.Unlock()

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	packID := strings.ToLower(strings.TrimSpace(req.PackID))
	if packID == "" {
		if mode == "light" {
			packID = "muse"
		} else if mode == "dark" {
			packID = "carbon-element"
		} else {
			packID = FirstNonEmptyStr(curState.ActivePack, curDIY.PackID, "muse")
		}
	}
	basePack, ok := FindCraftSkinPack(packID)
	if !ok {
		if mode == "dark" {
			basePack, _ = FindCraftSkinPack("carbon-element")
		} else {
			basePack, _ = FindCraftSkinPack("muse")
		}
		packID = basePack.ID
	}
	if mode != "light" && mode != "dark" {
		mode = basePack.Mode
	}

	// 合并模版字段（不破坏已有看板娘/启动动画/提示音/字体等其他独立字段）
	nextDIY := curDIY
	nextDIY.PackID = packID
	if nm := sanitizeSkinBadgeText(req.Name, 40); nm != "" {
		nextDIY.TemplateName = nm
	}
	_, defCode, defLabel := defaultTemplateMetaForPack(packID)
	if strings.TrimSpace(req.ChatColumnStyle) != "" {
		nextDIY.ChatColumnStyle = sanitizeSkinEnum(req.ChatColumnStyle, skinAllowedChatColumnStyles, "none")
	} else if nextDIY.ChatColumnStyle == "" {
		nextDIY.ChatColumnStyle = "none"
	}
	if strings.TrimSpace(req.BadgeCode) != "" {
		nextDIY.BadgeCode = sanitizeSkinBadgeText(req.BadgeCode, 16)
	} else if nextDIY.BadgeCode == "" {
		nextDIY.BadgeCode = defCode
	}
	if strings.TrimSpace(req.BadgeLabel) != "" {
		nextDIY.BadgeLabel = sanitizeSkinBadgeText(req.BadgeLabel, 24)
	} else if nextDIY.BadgeLabel == "" {
		nextDIY.BadgeLabel = defLabel
	}
	if req.HomeChatSplit != nil {
		nextDIY.HomeChatSplit = *req.HomeChatSplit
	}
	if req.IncludePet != nil {
		nextDIY.ComposerPetDisabled = !*req.IncludePet
	}
	if strings.TrimSpace(req.WallpaperPreset) != "" {
		nextDIY.WallpaperPreset = sanitizeSkinWallpaperPreset(req.WallpaperPreset)
		if req.WallpaperURL == "" {
			nextDIY.WallpaperURL = ""
		}
	}
	if strings.TrimSpace(req.WallpaperURL) != "" {
		nextDIY.WallpaperURL = SanitizeSkinWallpaperURL(req.WallpaperURL)
	}
	if req.ChatWallpaperURL != nil {
		nextDIY.ChatWallpaperURL = SanitizeSkinWallpaperURL(*req.ChatWallpaperURL)
	}
	if strings.TrimSpace(req.WallpaperFit) != "" {
		nextDIY.WallpaperFit = sanitizeSkinWallpaperFit(req.WallpaperFit)
	}

	// 推导或校正色板（若有自定义颜色则经 WCAG AA 校色保证对比度安全）
	var bgSeed, acSeed, secSeed string
	if req.Palette != nil {
		bgSeed = SanitizeSkinHexColor(FirstNonEmptyStr(req.Palette.Background, req.Palette.BG))
		acSeed = SanitizeSkinHexColor(FirstNonEmptyStr(req.Palette.Accent, req.Palette.Primary))
		secSeed = SanitizeSkinHexColor(req.Palette.Secondary)
	}
	if v := SanitizeSkinHexColor(req.AccentOverride); v != "" {
		acSeed = v
	}
	if v := SanitizeSkinHexColor(req.Secondary); v != "" {
		secSeed = v
	}
	derived := deriveTemplatePalette(mode, FirstNonEmptyStr(bgSeed, basePack.Background), FirstNonEmptyStr(acSeed, basePack.Accent), FirstNonEmptyStr(secSeed, basePack.Secondary), "template-apply")
	if req.Palette != nil || acSeed != "" || secSeed != "" {
		nextDIY.Palette = &skinDIYPaletteOverride{
			Background:       derived.Background,
			Surface:          derived.Surface,
			Card:             derived.Card,
			Foreground:       derived.Foreground,
			Muted:            derived.Muted,
			Accent:           derived.Accent,
			AccentForeground: derived.AccentForeground,
			Secondary:        derived.Secondary,
			Border:           derived.Border,
		}
		nextDIY.AccentOverride = derived.Accent
	}

	savedDIY, err := SaveSkinDIYConfig(nextDIY)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "保存模版配置失败: " + err.Error()})
		return
	}

	rawTargets := []string{"antigravity"}
	if req.Targets != nil {
		rawTargets = *req.Targets
	}
	rawScopes := req.Scopes
	if len(rawScopes) == 0 {
		rawScopes = []string{"theme", "wallpaper"}
	}

	res, code := executeSkinsApplyWithScopes(packID, "", rawTargets, req.IncludeElectron, rawScopes)
	res["template"] = buildOhlaoTemplateMetaMap(savedDIY, mode)
	res["palette"] = derived
	res["contrast"] = derived.Contrast
	res["diy"] = savedDIY
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(res)
}
