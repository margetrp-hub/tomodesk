package pet

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/memory"
	"github.com/margetrp-hub/tomodesk/internal/features/skins"
)

const (
	MaxPetEventsHistory       = 100
	defaultSoundThrottleGap   = 500 * time.Millisecond
	ohlaoSoundSampleRate      = 22050
	petSSEKeepaliveInterval   = 20 * time.Second
	defaultPetSSEReplayEvents = 5
)

var (
	SupportedPetEventKinds = []string{
		"task_done",
		"task_error",
		"low_balance",
		"cache_drop",
		"tier_fast",
		"hero_selected",
	}

	bannerSquadHeroMap = map[string]struct {
		Name  string
		Badge string
	}{
		"hajimi":  {Name: "哈吉米", Badge: "电子猫娘 · 算力甜心"},
		"cmei":    {Name: "C 妹", Badge: "高冷理工 · 架构洁癖"},
		"gmei":    {Name: "G 妹", Badge: "银发白龙 · 硬核靠山"},
		"dafeiyu": {Name: "大肥鱼", Badge: "干饭鲸鱼 · 省钱战神"},
		"doubao":  {Name: "豆包", Badge: "元气妹妹 · 秒回热场"},
		"kmei":    {Name: "K 妹", Badge: "学霸甜妹 · 超长记忆"},
	}

	bannerSquadHeroOrder = []string{"hajimi", "cmei", "gmei", "dafeiyu", "doubao", "kmei"}

	packBannerColors = map[string][2][3]int{
		"muse":             {{24, 24, 27}, {37, 99, 235}},
		"carbon-element":   {{76, 124, 240}, {226, 192, 125}},
		"liquid":           {{0, 122, 255}, {0, 102, 214}},
		"bento":            {{79, 70, 229}, {124, 58, 237}},
		"tonal":            {{37, 99, 235}, {14, 165, 233}},
		"frost-gold":       {{217, 182, 91}, {240, 210, 122}},
		"obsidian":         {{0, 245, 212}, {199, 125, 255}},
		"catppuccin-mocha": {{203, 166, 247}, {137, 180, 250}},
		"catppuccin-latte": {{136, 57, 239}, {30, 102, 245}},
		"tokyo-night":      {{122, 162, 247}, {187, 154, 247}},
		"dracula":          {{189, 147, 249}, {255, 121, 198}},
		"gruvbox-dark":     {{250, 189, 47}, {254, 128, 25}},
		"nord":             {{136, 192, 208}, {129, 161, 193}},
		"rose-pine":        {{235, 188, 186}, {196, 167, 231}},
		"kanagawa":         {{126, 156, 216}, {220, 165, 97}},
	}

	PetEventsMu   sync.Mutex
	PetSubs       = map[chan string]bool{}
	petEventSeq   uint64
	SoundStateMu  sync.Mutex
	LastSoundAt   time.Time
	SoundThrottle = defaultSoundThrottleGap

	// ohlaoWAVPlayer 允许单元测试拦截验证音频合成载荷而不打扰宿主机扬声器。
	OhlaoWAVPlayer = playWAVBytesNative
	// bannerStdoutIsTTY 允许单元测试确定性模拟 TTY 与管道非 TTY 降级。
	BannerStdoutIsTTY = detectStdoutTTY
)

type PetEventRecord struct {
	ID        string         `json:"id"`
	Seq       uint64         `json:"seq"`
	Timestamp string         `json:"timestamp"`
	UnixMs    int64          `json:"unixMs"`
	Kind      string         `json:"kind"`
	Title     string         `json:"title"`
	Message   string         `json:"message"`
	Mood      string         `json:"mood"`
	Bubble    string         `json:"bubble"`
	Meta      map[string]any `json:"meta,omitempty"`
}

type LocalBannerSoundDIYPrefs struct {
	PackID           string   `json:"packId"`
	AccentOverride   string   `json:"accentOverride"`
	CLIBannerEnabled bool     `json:"cliBannerEnabled"`
	CLIBannerStyle   string   `json:"cliBannerStyle"`
	SplashPreset     string   `json:"splashPreset"`
	SplashTitle      string   `json:"splashTitle"`
	SplashHero       string   `json:"splashHero"`
	SoundEnabled     *bool    `json:"soundEnabled"`
	SoundPack        string   `json:"soundPack"`
	SoundEvents      []string `json:"soundEvents"`
}

// ---------- 4A-1. 本地 DIY 外观/横幅/音效配置读取（零耦合 multi_skin.go） ----------

func readLocalBannerSoundPrefs() LocalBannerSoundDIYPrefs {
	var prefs LocalBannerSoundDIYPrefs
	if raw, err := os.ReadFile(memory.StatuslineSkinDIYFilePath()); err == nil && len(bytes.TrimSpace(raw)) > 0 {
		_ = json.Unmarshal(raw, &prefs)
	}
	if strings.TrimSpace(prefs.PackID) == "" {
		stPath := filepath.Join(host.AppDataDir(), host.AppName(), "skin-state.json")
		if rawSt, err := os.ReadFile(stPath); err == nil && len(bytes.TrimSpace(rawSt)) > 0 {
			var st struct {
				ActivePack string `json:"activePack"`
			}
			if json.Unmarshal(rawSt, &st) == nil {
				prefs.PackID = strings.TrimSpace(st.ActivePack)
			}
		}
	}
	return prefs
}

func detectStdoutTTY() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func ShouldUseBannerColor(forcePlain bool) bool {
	if forcePlain {
		return false
	}
	if strings.TrimSpace(os.Getenv("NO_COLOR")) != "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb") {
		return false
	}
	return BannerStdoutIsTTY()
}

func resolveBannerHeroDisplay(heroRaw string) (id, name, badge string) {
	h := strings.ToLower(strings.TrimSpace(heroRaw))
	if h == "" || h == "auto" || h == "random" {
		idx := int(time.Now().UnixNano()&0x7fffffff) % len(bannerSquadHeroOrder)
		h = bannerSquadHeroOrder[idx]
	}
	if meta, ok := bannerSquadHeroMap[h]; ok {
		return h, meta.Name, meta.Badge
	}
	return "hajimi", bannerSquadHeroMap["hajimi"].Name, bannerSquadHeroMap["hajimi"].Badge
}

func normalizeBannerStyle(styleRaw, splashPreset string) string {
	switch strings.ToLower(strings.TrimSpace(styleRaw)) {
	case "none", "off":
		return "none"
	case "minimal", "arcade", "cyber", "crest":
		return strings.ToLower(strings.TrimSpace(styleRaw))
	}
	switch strings.ToLower(strings.TrimSpace(splashPreset)) {
	case "arcade-squad":
		return "arcade"
	case "cyber-terminal":
		return "cyber"
	case "frost-gold-crest":
		return "crest"
	case "minimal-fade":
		return "minimal"
	default:
		return "crest"
	}
}

func resolveBannerRGBPair(packID, accentOverride string) ([3]int, [3]int) {
	p := strings.ToLower(strings.TrimSpace(packID))
	pair, ok := packBannerColors[p]
	if !ok {
		pair = [2][3]int{{56, 189, 248}, {199, 125, 255}}
	}
	if r, g, b, valid := memory.ParseHexRGBSafe(accentOverride); valid {
		pair[0] = [3]int{r, g, b}
	}
	return pair[0], pair[1]
}

func petBrandUpper() string {
	if host != nil && host.CLIBinaryName != nil && strings.TrimSpace(host.CLIBinaryName()) != "" {
		return strings.ToUpper(strings.TrimSpace(host.CLIBinaryName()))
	}
	return "TOMO"
}

func petWindowTitle() string {
	if host != nil && host.WindowTitle != nil && strings.TrimSpace(host.WindowTitle()) != "" {
		return strings.TrimSpace(host.WindowTitle()) + " 桌面桌宠"
	}
	return "TomoDesk 桌面桌宠"
}

// formatOHLAOBanner 根据 CliBannerStyle / SplashHero / PackID 生成终端欢迎徽章；非 TTY 或 NO_COLOR 自动降级为纯 ASCII。
func FormatOHLAOBanner(prefs LocalBannerSoundDIYPrefs, useColor bool) string {
	style := normalizeBannerStyle(prefs.CLIBannerStyle, prefs.SplashPreset)
	if style == "none" {
		return ""
	}

	c1, c2 := resolveBannerRGBPair(prefs.PackID, prefs.AccentOverride)
	wrap1 := func(s string) string {
		if !useColor || s == "" {
			return s
		}
		return fmt.Sprintf("\x1b[38;2;%d;%d;%d;1m%s\x1b[0m", c1[0], c1[1], c1[2], s)
	}
	wrap2 := func(s string) string {
		if !useColor || s == "" {
			return s
		}
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s\x1b[0m", c2[0], c2[1], c2[2], s)
	}
	wrapDim := func(s string) string {
		if !useColor || s == "" {
			return s
		}
		return "\x1b[90m" + s + "\x1b[0m"
	}

	brandTag := petBrandUpper()
	title := memory.CleanSingleLineSegment(textutil.FirstNonEmpty(prefs.SplashTitle, brandTag+" STUDIO"))
	packLabel := memory.CleanSingleLineSegment(textutil.FirstNonEmpty(prefs.PackID, "default"))
	_, heroName, heroBadge := resolveBannerHeroDisplay(prefs.SplashHero)

	switch style {
	case "minimal":
		return fmt.Sprintf("%s %s %s\n",
			wrap1("["+brandTag+" v"+host.Version()+"]"),
			wrap2(title),
			wrapDim("theme="+packLabel),
		)

	case "arcade":
		if !useColor {
			return strings.Join([]string{
				"+----------------------------------------------------------+",
				fmt.Sprintf("|  [ARCADE SQUAD] %-18s  v%-8s       |", title, host.Version()),
				fmt.Sprintf("|  HERO: %s (%s)  |  PACK: %-16s |", heroName, heroBadge, packLabel),
				"+----------------------------------------------------------+",
				"",
			}, "\n")
		}
		return strings.Join([]string{
			wrap2("╔══════════════════════════════════════════════════════════╗"),
			wrap2("║ ") + wrap1("  ___  _   _ _        _    ___    ") + wrapDim("ARCADE SQUAD v"+host.Version()) + wrap2("   ║"),
			wrap2("║ ") + wrap1(" / _ \\| | | | |      / \\  / _ \\   ") + wrap2(fmt.Sprintf("★ %s · %s", heroName, heroBadge)) + wrap2(" ║"),
			wrap2("║ ") + wrap1("| | | | |_| | |     / _ \\| | | |  ") + wrapDim("Pack: "+packLabel) + wrap2(" ║"),
			wrap2("║ ") + wrap1(" \\___/|_| |_|_____|/_/ \\_\\\\___/   ") + wrapDim(title) + wrap2(" ║"),
			wrap2("╚══════════════════════════════════════════════════════════╝"),
			"",
		}, "\n")

	case "cyber":
		if !useColor {
			return strings.Join([]string{
				"============================================================",
				fmt.Sprintf("  // %s CYBER MATRIX :: v%s :: %s", brandTag, host.Version(), title),
				fmt.Sprintf("  >> PACK=%s | ARCH=%s/%s | READY", packLabel, runtime.GOOS, runtime.GOARCH),
				"============================================================",
				"",
			}, "\n")
		}
		return strings.Join([]string{
			wrapDim("┌──────────────────────────────────────────────────────────┐"),
			wrapDim("│ ") + wrap1(":: "+brandTag+" // CYBER TERMINAL MATRIX") + wrapDim("        v"+host.Version()+" ") + wrapDim("│"),
			wrapDim("│ ") + wrap2(fmt.Sprintf(">> %s  [pack:%s]  [%s/%s]", title, packLabel, runtime.GOOS, runtime.GOARCH)) + wrapDim(" │"),
			wrapDim("└──────────────────────────────────────────────────────────┘"),
			"",
		}, "\n")

	default: // "crest"
		if !useColor {
			return strings.Join([]string{
				"+----------------------------------------------------------+",
				"   ___  _   _ _        _    ___   ",
				"  / _ \\| | | | |      / \\  / _ \\  " + title,
				" | | | | |_| | |     / _ \\| | | | v" + host.Version() + " (" + packLabel + ")",
				"  \\___/|_| |_|_____|/_/ \\_\\\\___/  Multi-Agent Gateway Hub",
				"+----------------------------------------------------------+",
				"",
			}, "\n")
		}
		return strings.Join([]string{
			wrap1("   ___  _   _ _        _    ___   ") + wrap2("  ◆ "+title),
			wrap1("  / _ \\| | | | |      / \\  / _ \\  ") + wrapDim(fmt.Sprintf("  v%s · %s/%s", host.Version(), runtime.GOOS, runtime.GOARCH)),
			wrap1(" | | | | |_| | |     / _ \\| | | | ") + wrap2("  Theme: "+packLabel),
			wrap1("  \\___/|_| |_|_____|/_/ \\_\\\\___/  ") + wrapDim("  8-Client Unified Gateway"),
			"",
		}, "\n")
	}
}

// runBannerCLI 根据当前 SkinDIYProfile 的 CliBannerStyle / SplashHero / PackID 渲染终端欢迎徽章。
func RunBannerCLI() int {
	return CliBanner(nil)
}

func CliBanner(args []string) int {
	prefs := readLocalBannerSoundPrefs()
	forcePlain := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--plain", "--no-color":
			forcePlain = true
		case "--style":
			if i+1 < len(args) {
				i++
				prefs.CLIBannerStyle = strings.TrimSpace(args[i])
			}
		case "--hero":
			if i+1 < len(args) {
				i++
				prefs.SplashHero = strings.TrimSpace(args[i])
			}
		case "--pack":
			if i+1 < len(args) {
				i++
				prefs.PackID = strings.TrimSpace(args[i])
			}
		}
	}
	out := FormatOHLAOBanner(prefs, ShouldUseBannerColor(forcePlain))
	if out != "" {
		fmt.Fprint(os.Stdout, out)
	}
	return 0
}

// ---------- 4A-2. 零黑框内存合成 WAV 原生音效引擎 ----------

type soundNoteSpec struct {
	freqHz   float64
	freq2Hz  float64
	durMs    int
	waveform string // "sine" | "square" | "click"
	gain     float64
}

func resolveSoundNotes(pack, event string) []soundNoteSpec {
	p := strings.ToLower(strings.TrimSpace(pack))
	ev := normalizePetEventKind(event)

	switch p {
	case "mechanical":
		switch ev {
		case "task_error":
			return []soundNoteSpec{
				{freqHz: 1800, durMs: 12, waveform: "click", gain: 0.38},
				{freqHz: 290, durMs: 55, waveform: "sine", gain: 0.35},
			}
		case "low_balance", "cache_drop":
			return []soundNoteSpec{
				{freqHz: 2100, durMs: 10, waveform: "click", gain: 0.34},
				{freqHz: 520, durMs: 42, waveform: "sine", gain: 0.30},
			}
		default: // task_done / tier_fast / hero_selected
			return []soundNoteSpec{
				{freqHz: 2400, durMs: 10, waveform: "click", gain: 0.36},
				{freqHz: 1450, durMs: 16, waveform: "click", gain: 0.30},
				{freqHz: 880, durMs: 38, waveform: "sine", gain: 0.24},
			}
		}

	case "arcade":
		switch ev {
		case "task_error":
			return []soundNoteSpec{
				{freqHz: 392.0, durMs: 45, waveform: "square", gain: 0.24},
				{freqHz: 311.1, durMs: 45, waveform: "square", gain: 0.24},
				{freqHz: 261.6, durMs: 65, waveform: "square", gain: 0.24},
			}
		case "low_balance", "cache_drop":
			return []soundNoteSpec{
				{freqHz: 440.0, durMs: 40, waveform: "square", gain: 0.22},
				{freqHz: 329.6, durMs: 55, waveform: "square", gain: 0.22},
			}
		case "tier_fast", "hero_selected":
			return []soundNoteSpec{
				{freqHz: 659.3, durMs: 32, waveform: "square", gain: 0.22},
				{freqHz: 987.8, durMs: 55, waveform: "square", gain: 0.24},
			}
		default: // task_done
			return []soundNoteSpec{
				{freqHz: 523.3, durMs: 30, waveform: "square", gain: 0.22},
				{freqHz: 659.3, durMs: 30, waveform: "square", gain: 0.22},
				{freqHz: 784.0, durMs: 30, waveform: "square", gain: 0.22},
				{freqHz: 1046.5, durMs: 60, waveform: "square", gain: 0.25},
			}
		}

	case "chime":
		switch ev {
		case "task_error":
			return []soundNoteSpec{
				{freqHz: 349.2, freq2Hz: 415.3, durMs: 120, waveform: "sine", gain: 0.30},
			}
		case "low_balance", "cache_drop":
			return []soundNoteSpec{
				{freqHz: 784.0, durMs: 55, waveform: "sine", gain: 0.26},
				{freqHz: 587.3, durMs: 75, waveform: "sine", gain: 0.26},
			}
		default:
			return []soundNoteSpec{
				{freqHz: 880.0, freq2Hz: 1318.5, durMs: 65, waveform: "sine", gain: 0.26},
				{freqHz: 1174.7, freq2Hz: 1760.0, durMs: 95, waveform: "sine", gain: 0.28},
			}
		}

	case "minimal":
		if ev == "task_error" || ev == "low_balance" || ev == "cache_drop" {
			return []soundNoteSpec{{freqHz: 440.0, durMs: 48, waveform: "sine", gain: 0.22}}
		}
		return []soundNoteSpec{{freqHz: 1046.5, durMs: 45, waveform: "sine", gain: 0.22}}

	default:
		return nil
	}
}

// synthesizeOHLAOSoundWAV 在内存中直接生成标准 16-bit 单声道 RIFF/WAVE PCM 音频（带软起音与指数衰减防爆音）。
func SynthesizeOHLAOSoundWAV(pack, event string) []byte {
	notes := resolveSoundNotes(pack, event)
	if len(notes) == 0 {
		return nil
	}
	totalSamples := 0
	for _, n := range notes {
		if n.durMs > 0 {
			totalSamples += (ohlaoSoundSampleRate * n.durMs) / 1000
		}
	}
	if totalSamples <= 0 {
		return nil
	}

	dataBytes := totalSamples * 2
	buf := make([]byte, 44+dataBytes)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataBytes))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)                     // PCM chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1)                      // AudioFormat = PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1)                      // NumChannels = 1
	binary.LittleEndian.PutUint32(buf[24:28], ohlaoSoundSampleRate)   // SampleRate
	binary.LittleEndian.PutUint32(buf[28:32], ohlaoSoundSampleRate*2) // ByteRate
	binary.LittleEndian.PutUint16(buf[32:34], 2)                      // BlockAlign
	binary.LittleEndian.PutUint16(buf[34:36], 16)                     // BitsPerSample
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataBytes))

	offset := 44
	attackSamples := (ohlaoSoundSampleRate * 3) / 1000 // 3ms anti-click fade-in
	if attackSamples < 1 {
		attackSamples = 1
	}

	for _, n := range notes {
		nSamples := (ohlaoSoundSampleRate * n.durMs) / 1000
		for i := 0; i < nSamples && offset+2 <= len(buf); i++ {
			t := float64(i) / float64(ohlaoSoundSampleRate)
			progress := float64(i) / float64(nSamples)

			env := math.Exp(-3.2 * progress)
			if i < attackSamples {
				env *= float64(i) / float64(attackSamples)
			}

			var sample float64
			switch n.waveform {
			case "square":
				s := math.Sin(2 * math.Pi * n.freqHz * t)
				if s >= 0 {
					sample = 0.7
				} else {
					sample = -0.7
				}
				sample += 0.3 * math.Sin(2*math.Pi*n.freqHz*t)
			case "click":
				sample = math.Sin(2*math.Pi*n.freqHz*t) * math.Exp(-14.0*progress)
			default: // sine
				sample = math.Sin(2 * math.Pi * n.freqHz * t)
				if n.freq2Hz > 0 {
					sample = 0.65*sample + 0.35*math.Sin(2*math.Pi*n.freq2Hz*t)
				}
			}

			val := sample * n.gain * env * 32767.0
			if val > 32767 {
				val = 32767
			} else if val < -32768 {
				val = -32768
			}
			binary.LittleEndian.PutUint16(buf[offset:offset+2], uint16(int16(val)))
			offset += 2
		}
	}
	return buf
}

func isAudioGloballyMuted() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("OHLAO_SOUND_MUTE")))
	return v == "1" || v == "true" || v == "yes"
}

func isSoundEventAllowedByPrefs(prefs LocalBannerSoundDIYPrefs, event string) (pack string, allowed bool) {
	if isAudioGloballyMuted() {
		return "", false
	}
	if prefs.SoundEnabled != nil && !*prefs.SoundEnabled {
		return "", false
	}
	p := strings.ToLower(strings.TrimSpace(prefs.SoundPack))
	if p == "" || p == "off" || p == "none" {
		return "", false
	}
	ev := normalizePetEventKind(event)
	if len(prefs.SoundEvents) > 0 {
		matched := false
		for _, item := range prefs.SoundEvents {
			if normalizePetEventKind(item) == ev || strings.EqualFold(strings.TrimSpace(item), "all") {
				matched = true
				break
			}
		}
		if !matched {
			return p, false
		}
	}
	return p, true
}

func prepareOHLAOSoundPlayback(pack, event string) (func([]byte) bool, []byte, bool) {
	if isAudioGloballyMuted() {
		return nil, nil, false
	}
	p := strings.ToLower(strings.TrimSpace(pack))
	if p == "" {
		prefs := readLocalBannerSoundPrefs()
		var ok bool
		p, ok = isSoundEventAllowedByPrefs(prefs, event)
		if !ok {
			return nil, nil, false
		}
	} else if p == "off" || p == "none" {
		return nil, nil, false
	}

	wav := SynthesizeOHLAOSoundWAV(p, event)
	if len(wav) == 0 {
		return nil, nil, false
	}

	SoundStateMu.Lock()
	now := time.Now()
	if !LastSoundAt.IsZero() && now.Sub(LastSoundAt) < SoundThrottle {
		SoundStateMu.Unlock()
		return nil, nil, false
	}
	LastSoundAt = now
	player := OhlaoWAVPlayer
	SoundStateMu.Unlock()

	if player == nil {
		return nil, nil, false
	}
	return player, wav, true
}

// PlayOHLAOSound 按指定音效包与事件类型无黑框播放短提示音（遵循全局静音开关与防抖节流）。
func PlayOHLAOSound(pack, event string) bool {
	player, wav, ok := prepareOHLAOSoundPlayback(pack, event)
	if !ok {
		return false
	}
	return player(wav)
}

// runNotifyCLI 触发桌宠联动事件并按用户音效配置播放无窗提示音（供 ohlao notify 调用）。
func RunNotifyCLI(event, title, detail string) int {
	kind := normalizePetEventKind(event)
	EmitPetEvent(kind, title, detail, map[string]any{"source": "cli"})
	prefs := readLocalBannerSoundPrefs()
	if pack, ok := isSoundEventAllowedByPrefs(prefs, kind); ok {
		PlayOHLAOSound(pack, kind)
	}
	return 0
}

func CliNotify(args []string) int {
	var event, title, detail string
	var pos []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--event", "-e":
			if i+1 < len(args) {
				i++
				event = args[i]
			}
		case "--title", "-t":
			if i+1 < len(args) {
				i++
				title = args[i]
			}
		case "--detail", "--message", "-m":
			if i+1 < len(args) {
				i++
				detail = args[i]
			}
		default:
			if !strings.HasPrefix(args[i], "-") {
				pos = append(pos, args[i])
			}
		}
	}
	if event == "" && len(pos) > 0 {
		event = pos[0]
	}
	if title == "" && len(pos) > 1 {
		title = pos[1]
	}
	if detail == "" && len(pos) > 2 {
		detail = strings.Join(pos[2:], " ")
	}
	return RunNotifyCLI(event, title, detail)
}

// ---------- 4B. 独立桌宠事件联动桥 (/api/pet/events, /api/pet/status, /api/pet/emit) ----------

func PetEventsLogPath() string {
	return filepath.Join(memory.RehydrateRuntimeDir(), "pet-events.jsonl")
}

func normalizePetEventKind(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "task_done"
	}
	switch s {
	case "done", "success", "complete":
		return "task_done"
	case "error", "fail", "failed":
		return "task_error"
	case "low_quota", "quota_low":
		return "low_balance"
	case "fast", "turbo":
		return "tier_fast"
	case "hero":
		return "hero_selected"
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
			if b.Len() >= 32 {
				break
			}
		}
	}
	if b.Len() == 0 {
		return "task_done"
	}
	return b.String()
}

func defaultPetMoodAndBubble(kind, title string) (mood, bubble string) {
	switch kind {
	case "task_done":
		return "happy", textutil.FirstNonEmpty(title, "任务顺利完成啦！")
	case "task_error":
		return "worried", textutil.FirstNonEmpty(title, "检测到执行异常，快看看诊断吧")
	case "low_balance":
		return "alert", textutil.FirstNonEmpty(title, "主力通道余额偏低，注意及时补充哦")
	case "cache_drop":
		return "thinking", textutil.FirstNonEmpty(title, "Prompt 缓存命中率骤降，留意上下文变动")
	case "tier_fast":
		return "turbo", textutil.FirstNonEmpty(title, "已切入极速推理档位，火力全开！")
	case "hero_selected":
		return "cheer", textutil.FirstNonEmpty(title, "新天团伙伴已就位！")
	case "quota_reset":
		return "cheer", textutil.FirstNonEmpty(title, "账号配额已满血重置，随时火力全开！")
	default:
		return "idle", textutil.FirstNonEmpty(title, "收到新动态")
	}
}

func isSensitiveMetaKeyName(k string) bool {
	uk := strings.ToUpper(strings.TrimSpace(k))
	for _, token := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "PASSWD", "PWD", "AUTH", "COOKIE", "CREDENTIAL", "BEARER"} {
		if strings.Contains(uk, token) {
			return true
		}
	}
	return false
}

func sanitizePetMetaValue(v any, depth int) any {
	if depth > 5 || v == nil {
		return nil
	}
	switch val := v.(type) {
	case string:
		s := memory.CleanSingleLineSegment(val)
		if len(s) > 240 {
			s = s[:237] + "..."
		}
		return s
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			ck := memory.CleanSingleLineSegment(k)
			if ck == "" {
				continue
			}
			if isSensitiveMetaKeyName(ck) {
				out[ck] = "[REDACTED]"
				continue
			}
			out[ck] = sanitizePetMetaValue(item, depth+1)
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(val))
		for k, item := range val {
			ck := memory.CleanSingleLineSegment(k)
			if ck == "" {
				continue
			}
			if isSensitiveMetaKeyName(ck) {
				out[ck] = "[REDACTED]"
				continue
			}
			out[ck] = sanitizePetMetaValue(item, depth+1)
		}
		return out
	case []any:
		limit := len(val)
		if limit > 20 {
			limit = 20
		}
		out := make([]any, 0, limit)
		for i := 0; i < limit; i++ {
			out = append(out, sanitizePetMetaValue(val[i], depth+1))
		}
		return out
	case []string:
		limit := len(val)
		if limit > 20 {
			limit = 20
		}
		out := make([]string, 0, limit)
		for i := 0; i < limit; i++ {
			out = append(out, memory.CleanSingleLineSegment(val[i]))
		}
		return out
	case bool, int, int64, float64, uint64:
		return val
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return memory.CleanSingleLineSegment(fmt.Sprintf("%v", val))
		}
		return memory.CleanSingleLineSegment(string(b))
	}
}

func readStoredPetEventsLocked(logFile string) []PetEventRecord {
	f, err := os.Open(logFile)
	if err != nil {
		return nil
	}
	defer f.Close()

	var out []PetEventRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 256*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var ev PetEventRecord
		if json.Unmarshal(line, &ev) == nil && ev.Kind != "" {
			out = append(out, ev)
		}
	}
	if len(out) > MaxPetEventsHistory {
		out = out[len(out)-MaxPetEventsHistory:]
	}
	return out
}

func appendBoundedPetEventLocked(logFile string, ev PetEventRecord) error {
	existing := readStoredPetEventsLocked(logFile)
	existing = append(existing, ev)
	if len(existing) > MaxPetEventsHistory {
		existing = existing[len(existing)-MaxPetEventsHistory:]
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	for _, item := range existing {
		if err := enc.Encode(item); err != nil {
			return err
		}
	}
	return fsutil.AtomicWriteFile(logFile, buf.Bytes(), 0o600)
}

// EmitPetEvent 向本地桌宠事件总线发送一条脱敏事件，实时推送给全部 SSE 订阅端并滚动落盘至 pet-events.jsonl（0600，上限 100 条）。
func EmitPetEvent(kind, title, message string, meta map[string]any) PetEventRecord {
	normKind := normalizePetEventKind(kind)
	safeTitle := memory.CleanSingleLineSegment(title)
	safeMsg := memory.CleanSingleLineSegment(message)
	if len(safeTitle) > 120 {
		safeTitle = safeTitle[:117] + "..."
	}
	if len(safeMsg) > 320 {
		safeMsg = safeMsg[:317] + "..."
	}
	mood, bubble := defaultPetMoodAndBubble(normKind, safeTitle)

	var safeMeta map[string]any
	if len(meta) > 0 {
		if m, ok := sanitizePetMetaValue(meta, 0).(map[string]any); ok && len(m) > 0 {
			safeMeta = m
			if customMood, ok2 := safeMeta["mood"].(string); ok2 && customMood != "" {
				mood = customMood
			}
			if customBubble, ok2 := safeMeta["bubble"].(string); ok2 && customBubble != "" {
				bubble = customBubble
			}
		}
	}

	now := time.Now()
	seq := atomic.AddUint64(&petEventSeq, 1)
	ev := PetEventRecord{
		ID:        fmt.Sprintf("pet-%d-%d", now.UnixMilli(), seq),
		Seq:       seq,
		Timestamp: now.UTC().Format(time.RFC3339),
		UnixMs:    now.UnixMilli(),
		Kind:      normKind,
		Title:     textutil.FirstNonEmpty(safeTitle, normKind),
		Message:   safeMsg,
		Mood:      mood,
		Bubble:    memory.CleanSingleLineSegment(bubble),
		Meta:      safeMeta,
	}

	encodedBytes, _ := json.Marshal(ev)
	encodedLine := string(encodedBytes)

	PetEventsMu.Lock()
	_ = appendBoundedPetEventLocked(PetEventsLogPath(), ev)
	for ch := range PetSubs {
		select {
		case ch <- encodedLine:
		default:
		}
	}
	PetEventsMu.Unlock()

	return ev
}

// apiPetEventsSSE 提供 GET /api/pet/events 实时 SSE 事件流推送（支持 ?replay=N 与 ?since=<unixMs>）。
func HandlePetEventsSSE(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	q := r.URL.Query()
	replayCount := defaultPetSSEReplayEvents
	if rv := strings.TrimSpace(q.Get("replay")); rv != "" {
		if n, err := strconv.Atoi(rv); err == nil {
			if n < 0 {
				n = 0
			} else if n > MaxPetEventsHistory {
				n = MaxPetEventsHistory
			}
			replayCount = n
		}
	}
	var sinceMs int64
	if sv := strings.TrimSpace(q.Get("since")); sv != "" {
		if ms, err := strconv.ParseInt(sv, 10, 64); err == nil && ms > 0 {
			sinceMs = ms
		}
	}

	ch := make(chan string, 32)
	PetEventsMu.Lock()
	stored := readStoredPetEventsLocked(PetEventsLogPath())
	PetSubs[ch] = true
	PetEventsMu.Unlock()

	defer func() {
		PetEventsMu.Lock()
		delete(PetSubs, ch)
		PetEventsMu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	_, _ = fmt.Fprintf(w, ": ohlao-pet-bus connected\n\n")
	if sinceMs > 0 {
		for _, ev := range stored {
			if ev.UnixMs > sinceMs {
				if raw, err := json.Marshal(ev); err == nil {
					_, _ = fmt.Fprintf(w, "id: %s\ndata: %s\n\n", ev.ID, string(raw))
				}
			}
		}
	} else if replayCount > 0 && len(stored) > 0 {
		start := len(stored) - replayCount
		if start < 0 {
			start = 0
		}
		for _, ev := range stored[start:] {
			if raw, err := json.Marshal(ev); err == nil {
				_, _ = fmt.Fprintf(w, "id: %s\ndata: %s\n\n", ev.ID, string(raw))
			}
		}
	}
	fl.Flush()

	ticker := time.NewTicker(petSSEKeepaliveInterval)
	defer ticker.Stop()

	for {
		select {
		case payload := <-ch:
			_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
			fl.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": ping %d\n\n", time.Now().Unix())
			fl.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// apiPetStatus 提供 GET /api/pet/status 查询桌宠联动桥当前订阅数、音效配置与最近事件快照。
func HandlePetStatus(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if lv := strings.TrimSpace(r.URL.Query().Get("limit")); lv != "" {
		if n, err := strconv.Atoi(lv); err == nil && n >= 0 {
			if n > MaxPetEventsHistory {
				n = MaxPetEventsHistory
			}
			limit = n
		}
	}

	logPath := PetEventsLogPath()
	PetEventsMu.Lock()
	all := readStoredPetEventsLocked(logPath)
	subCount := len(PetSubs)
	PetEventsMu.Unlock()

	recent := make([]PetEventRecord, 0, limit)
	if limit > 0 && len(all) > 0 {
		start := len(all) - limit
		if start < 0 {
			start = 0
		}
		recent = append(recent, all[start:]...)
	}

	prefs := readLocalBannerSoundPrefs()
	soundPack, soundAllowed := isSoundEventAllowedByPrefs(prefs, "task_done")
	if soundPack == "" {
		soundPack = textutil.FirstNonEmpty(strings.ToLower(strings.TrimSpace(prefs.SoundPack)), "off")
	}

	_, videoFileMap, videoDir := scanAllPetVideoFiles()
	videoFilesByMember := map[string]map[string]string{}
	for k, p := range videoFileMap {
		parts := strings.SplitN(k, ":", 2)
		if len(parts) != 2 {
			continue
		}
		if videoFilesByMember[parts[0]] == nil {
			videoFilesByMember[parts[0]] = map[string]string{}
		}
		videoFilesByMember[parts[0]][parts[1]] = p
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"logPath":        logPath,
		"subscribers":    subCount,
		"totalStored":    len(all),
		"maxHistory":     MaxPetEventsHistory,
		"supportedKinds": SupportedPetEventKinds,
		"soundEnabled":   soundAllowed,
		"soundPack":      soundPack,
		"recentEvents":   recent,
		"videoDir":       videoDir,
		"videoFiles":     videoFilesByMember,
	})
}

// apiPetEmit 提供 POST /api/pet/emit 外部/测试触发桌宠事件与可选音效试听。
func HandlePetEmit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind      string         `json:"kind"`
		Event     string         `json:"event"`
		Title     string         `json:"title"`
		Message   string         `json:"message"`
		Detail    string         `json:"detail"`
		Meta      map[string]any `json:"meta"`
		PlaySound *bool          `json:"playSound"`
		SoundPack string         `json:"soundPack"`
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": "请求 JSON 格式无效: " + err.Error(),
		})
		return
	}

	kind := textutil.FirstNonEmpty(req.Kind, req.Event, "task_done")
	msg := textutil.FirstNonEmpty(req.Message, req.Detail)
	ev := EmitPetEvent(kind, req.Title, msg, req.Meta)

	wantSound := false
	explicitPack := strings.TrimSpace(req.SoundPack)
	if req.PlaySound != nil {
		wantSound = *req.PlaySound
	} else {
		prefs := readLocalBannerSoundPrefs()
		if p, ok := isSoundEventAllowedByPrefs(prefs, ev.Kind); ok {
			wantSound = true
			if explicitPack == "" {
				explicitPack = p
			}
		}
	}

	soundQueued := false
	if wantSound {
		if player, wav, ok := prepareOHLAOSoundPlayback(explicitPack, ev.Kind); ok {
			soundQueued = true
			go func(fn func([]byte) bool, data []byte) {
				fn(data)
			}(player, wav)
		}
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"event":       ev,
		"soundPlayed": soundQueued,
	})
}

const (
	customMascotMaxBytes      = 8 * 1024 * 1024
	customMascotImageMaxBytes = 2 * 1024 * 1024
)

type CustomMascotMeta struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	RoleTitle string `json:"roleTitle"`
	Accent    string `json:"accent"`
	Greeting  string `json:"greeting,omitempty"`
	PetType   string `json:"petType,omitempty"`   // "3d" | "pixel" | "live2d"
	MediaKind string `json:"mediaKind,omitempty"` // "video" | "image"
	ImageFile string `json:"imageFile"`
	Mime      string `json:"mime"`
	CreatedAt int64  `json:"createdAt"`
}

var (
	petVideoStateHints = []struct {
		State string
		Hints []string
	}{
		{"idle", []string{"idle-avatar", "_idle", "idle"}},
		{"working", []string{"working-avatar", "_working", "working", "thinking"}},
		{"cheer", []string{"levelup-avatar", "_levelup", "happy", "cheer", "waking-avatar"}},
		{"waking", []string{"waking-avatar", "levelup-avatar", "making-avatar", "idle-avatar"}},
		{"making", []string{"making-avatar", "working-avatar", "idle-avatar"}},
		{"connecting", []string{"connecting-avatar", "_connecting", "waiting-avatar"}},
	}
	petBuiltinVideoMembers = []string{"hajimi", "cmei", "gmei", "dafeiyu", "luna-lab", "xiaoman", "doubao", "kmei"}
)

func readAGThemeMediaDirs() (mascotDir, splashDir string) {
	raw := fsutil.ReadFileString(skins.AgThemeUserConfigPath())
	if strings.TrimSpace(raw) != "" {
		if v, ok := skins.SkinJSONCGetStringField(raw, "mascotVideoDir"); ok && strings.TrimSpace(v) != "" {
			mascotDir = filepath.Clean(strings.TrimSpace(v))
		}
		if v, ok := skins.SkinJSONCGetStringField(raw, "splashVideoDir"); ok && strings.TrimSpace(v) != "" {
			splashDir = filepath.Clean(strings.TrimSpace(v))
		}
	}
	diy := skins.LoadSkinDIYConfig()
	if strings.TrimSpace(diy.MascotVideoDir) != "" {
		mascotDir = filepath.Clean(strings.TrimSpace(diy.MascotVideoDir))
	}
	if strings.TrimSpace(diy.SplashVideoDir) != "" {
		splashDir = filepath.Clean(strings.TrimSpace(diy.SplashVideoDir))
	}
	return mascotDir, splashDir
}

func scanAllPetVideoFiles() (routes map[string]map[string]string, fileMap map[string]string, activeDir string) {
	routes = map[string]map[string]string{}
	fileMap = map[string]string{}

	cfgMascotDir, _ := readAGThemeMediaDirs()
	candidateDirs := make([]string, 0, 4)
	addDir := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			for _, prev := range candidateDirs {
				if strings.EqualFold(filepath.Clean(prev), filepath.Clean(d)) {
					return
				}
			}
			candidateDirs = append(candidateDirs, filepath.Clean(d))
		}
	}
	addDir(cfgMascotDir)
	addDir(filepath.Join(filepath.Dir(skins.AgThemeUserConfigPath()), "mascot"))
	addDir(filepath.Join(skins.SkinDataRootDir(), "mascot-videos"))
	if len(candidateDirs) > 0 {
		activeDir = candidateDirs[0]
	}

	type vidFile struct {
		lowName  string
		fullPath string
	}
	var allFiles []vidFile
	var collect func(dir string, depth int)
	collect = func(dir string, depth int) {
		if depth > 2 {
			return
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range ents {
			fp := filepath.Join(dir, e.Name())
			if e.IsDir() {
				collect(fp, depth+1)
				continue
			}
			low := strings.ToLower(e.Name())
			if strings.HasSuffix(low, ".mp4") || strings.HasSuffix(low, ".webm") {
				allFiles = append(allFiles, vidFile{lowName: low, fullPath: fp})
			}
		}
	}
	for _, d := range candidateDirs {
		collect(d, 0)
	}

	for _, mid := range petBuiltinVideoMembers {
		mLow := strings.ToLower(mid)
		var mFiles []vidFile
		for _, f := range allFiles {
			if strings.Contains(f.lowName, mLow) {
				mFiles = append(mFiles, f)
			}
		}
		if len(mFiles) == 0 {
			continue
		}
		mRoutes := map[string]string{}
		for _, sh := range petVideoStateHints {
			var hit *vidFile
			for _, h := range sh.Hints {
				for i := range mFiles {
					if strings.Contains(mFiles[i].lowName, h) {
						hit = &mFiles[i]
						break
					}
				}
				if hit != nil {
					break
				}
			}
			if hit != nil {
				fileMap[mid+":"+sh.State] = hit.fullPath
				mRoutes[sh.State] = "/api/pet/video?member=" + neturl.QueryEscape(mid) + "&state=" + neturl.QueryEscape(sh.State)
			}
		}
		if len(mRoutes) > 0 {
			routes[mid] = mRoutes
		}
	}

	customDir := customMascotsDir()
	for _, cm := range LoadLocalCustomMascots() {
		if cm.MediaKind != "video" && !strings.HasPrefix(strings.ToLower(cm.Mime), "video/") {
			continue
		}
		fp := filepath.Join(customDir, filepath.Base(cm.ImageFile))
		if st, err := os.Stat(fp); err != nil || st.IsDir() || st.Size() == 0 {
			continue
		}
		fileMap[cm.ID+":idle"] = fp
		u := "/api/pet/video?member=" + neturl.QueryEscape(cm.ID) + "&state=idle"
		routes[cm.ID] = map[string]string{
			"idle":    u,
			"working": u,
			"waking":  u,
			"cheer":   u,
		}
	}
	return routes, fileMap, activeDir
}

// GET /api/pet/video?member=<id>&state=<idle|working|waking|cheer> — Range 流式输出 60fps 3D 桌宠动态视频
func HandlePetVideo(w http.ResponseWriter, r *http.Request) {
	member := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("member")))
	state := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("state")))
	if state == "" {
		state = "idle"
	}
	if member == "" || strings.ContainsAny(member, `/\..`) {
		http.Error(w, "invalid member", http.StatusBadRequest)
		return
	}
	_, fileMap, _ := scanAllPetVideoFiles()
	fp := fileMap[member+":"+state]
	if fp == "" {
		fp = fileMap[member+":idle"]
	}
	if fp == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(fp)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	ext := strings.ToLower(filepath.Ext(fp))
	if ext == ".webm" {
		w.Header().Set("Content-Type", "video/webm")
	} else {
		w.Header().Set("Content-Type", "video/mp4")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, filepath.Base(fp), st.ModTime(), f)
}

func scanSplashVideoCatalog() ([]map[string]any, map[string]string, string) {
	_, splashDir := readAGThemeMediaDirs()
	out := make([]map[string]any, 0, 16)
	byName := map[string]string{}
	if splashDir == "" {
		return out, byName, ""
	}
	ents, err := os.ReadDir(splashDir)
	if err != nil {
		return out, byName, splashDir
	}
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		low := strings.ToLower(name)
		if !strings.HasSuffix(low, ".mp4") && !strings.HasSuffix(low, ".webm") {
			continue
		}
		fp := filepath.Join(splashDir, name)
		st, err := os.Stat(fp)
		if err != nil || st.Size() < 4096 {
			continue
		}
		byName[name] = fp
		out = append(out, map[string]any{
			"name":      name,
			"sizeBytes": st.Size(),
			"url":       "/api/skins/splash-video?name=" + neturl.QueryEscape(name),
		})
	}
	return out, byName, splashDir
}

func HandleSkinsSplashVideos(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	list, _, dir := scanSplashVideoCatalog()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":     true,
		"dir":    dir,
		"videos": list,
	})
}

func HandleSkinsSplashVideo(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		http.Error(w, "invalid name", http.StatusBadRequest)
		return
	}
	_, byName, _ := scanSplashVideoCatalog()
	fp := byName[name]
	if fp == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(fp)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(strings.ToLower(name), ".webm") {
		w.Header().Set("Content-Type", "video/webm")
	} else {
		w.Header().Set("Content-Type", "video/mp4")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, name, st.ModTime(), f)
}

var customMascotMu sync.Mutex

func customMascotsDir() string {
	return filepath.Join(skins.SkinDataRootDir(), "custom-mascots")
}

func customMascotsManifestPath() string {
	return filepath.Join(customMascotsDir(), "manifest.json")
}

func LoadLocalCustomMascots() []CustomMascotMeta {
	customMascotMu.Lock()
	defer customMascotMu.Unlock()
	raw, err := os.ReadFile(customMascotsManifestPath())
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return []CustomMascotMeta{}
	}
	var list []CustomMascotMeta
	if json.Unmarshal(raw, &list) != nil {
		return []CustomMascotMeta{}
	}
	out := make([]CustomMascotMeta, 0, len(list))
	for _, it := range list {
		if strings.HasPrefix(it.ID, "custom-") && it.ImageFile != "" {
			out = append(out, it)
		}
	}
	return out
}

func detectSafeMascotMediaMagic(data []byte) (ext, mime, mediaKind string, ok bool) {
	if len(data) < 12 || len(data) > customMascotMaxBytes {
		return "", "", "", false
	}
	if len(data) <= customMascotImageMaxBytes {
		if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
			return ".png", "image/png", "image", true
		}
		if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
			return ".jpg", "image/jpeg", "image", true
		}
		if bytes.HasPrefix(data, []byte("RIFF")) && len(data) >= 12 && bytes.Equal(data[8:12], []byte("WEBP")) {
			return ".webp", "image/webp", "image", true
		}
	}
	if len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")) {
		return ".mp4", "video/mp4", "video", true
	}
	if len(data) >= 4 && data[0] == 0x1A && data[1] == 0x45 && data[2] == 0xDF && data[3] == 0xA3 {
		return ".webm", "video/webm", "video", true
	}
	return "", "", "", false
}

func mirrorCustomMascotsToAntigravity(list []CustomMascotMeta) {
	agDir := filepath.Dir(skins.AgThemeUserConfigPath())
	if agDir == "" {
		return
	}
	if st, err := os.Stat(agDir); err != nil || !st.IsDir() {
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, cm := range list {
		imgPath := filepath.Join(customMascotsDir(), filepath.Base(cm.ImageFile))
		raw, err := os.ReadFile(imgPath)
		if err != nil || len(raw) == 0 {
			continue
		}
		dataURL := "data:" + cm.Mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
		out = append(out, map[string]any{
			"id":        cm.ID,
			"name":      cm.Name,
			"roleTitle": cm.RoleTitle,
			"accent":    cm.Accent,
			"greeting":  cm.Greeting,
			"avatar":    dataURL,
		})
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return
	}
	_ = fsutil.AtomicWriteFile(filepath.Join(agDir, "custom-pets.json"), b, 0o600)
}

func buildCustomMascotsDTOs() ([]map[string]any, map[string]map[string]string) {
	list := LoadLocalCustomMascots()
	dtos := make([]map[string]any, 0, len(list))
	members := map[string]map[string]string{}
	dir := customMascotsDir()
	for _, cm := range list {
		raw, err := os.ReadFile(filepath.Join(dir, filepath.Base(cm.ImageFile)))
		if err != nil || len(raw) == 0 {
			continue
		}
		dataURL := ""
		videoURL := ""
		mKind := cm.MediaKind
		if mKind == "" {
			if strings.HasPrefix(strings.ToLower(cm.Mime), "video/") {
				mKind = "video"
			} else {
				mKind = "image"
			}
		}
		if mKind == "video" {
			videoURL = "/api/pet/video?member=" + neturl.QueryEscape(cm.ID) + "&state=idle"
		} else {
			dataURL = "data:" + cm.Mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
			members[cm.ID] = map[string]string{
				"avatar":  dataURL,
				"working": dataURL,
				"cheer":   dataURL,
			}
		}
		pt := strings.ToLower(strings.TrimSpace(cm.PetType))
		if pt != "3d" && pt != "pixel" && pt != "live2d" {
			pt = "3d"
		}
		dtos = append(dtos, map[string]any{
			"id":        cm.ID,
			"name":      cm.Name,
			"roleTitle": cm.RoleTitle,
			"accent":    cm.Accent,
			"greeting":  cm.Greeting,
			"petType":   pt,
			"mediaKind": mKind,
			"avatar":    dataURL,
			"videoUrl":  videoURL,
			"isCustom":  true,
		})
	}
	return dtos, members
}

// POST /api/pet/custom-mascot — 导入或删除自定义看板娘角色（PNG/JPEG/WebP 魔数校验 <=2 MiB）
func HandlePetCustomMascot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	var req struct {
		Action      string `json:"action"` // "add" | "delete"
		ID          string `json:"id"`
		Name        string `json:"name"`
		RoleTitle   string `json:"roleTitle"`
		Accent      string `json:"accent"`
		Greeting    string `json:"greeting"`
		PetType     string `json:"petType"` // "3d" | "pixel" | "live2d"
		ImageBase64 string `json:"imageBase64"`
		MediaBase64 string `json:"mediaBase64"`
	}
	if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 12*1024*1024)).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	act := strings.ToLower(strings.TrimSpace(req.Action))
	if act == "" {
		act = "add"
	}

	if act == "delete" {
		targetID := skins.SanitizeSkinMascotMember(req.ID)
		if !strings.HasPrefix(targetID, "custom-") {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "只能删除自定义角色（custom-*）"})
			return
		}
		customMascotMu.Lock()
		var list []CustomMascotMeta
		if raw, err := os.ReadFile(customMascotsManifestPath()); err == nil {
			_ = json.Unmarshal(raw, &list)
		}
		next := make([]CustomMascotMeta, 0, len(list))
		var removedFile string
		for _, it := range list {
			if it.ID == targetID {
				removedFile = it.ImageFile
				continue
			}
			next = append(next, it)
		}
		if removedFile != "" {
			_ = os.Remove(filepath.Join(customMascotsDir(), filepath.Base(removedFile)))
		}
		if b, err := json.MarshalIndent(next, "", "  "); err == nil {
			_ = fsutil.AtomicWriteFile(customMascotsManifestPath(), b, 0o600)
		}
		customMascotMu.Unlock()
		mirrorCustomMascotsToAntigravity(next)
		dtos, _ := buildCustomMascotsDTOs()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":            true,
			"deletedId":     targetID,
			"customMascots": dtos,
		})
		return
	}

	if act != "add" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "不支持的操作: " + act})
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请填写角色昵称"})
		return
	}
	if rs := []rune(name); len(rs) > 24 {
		name = string(rs[:24])
	}
	roleTitle := strings.TrimSpace(req.RoleTitle)
	if roleTitle == "" {
		roleTitle = "自定义看板娘"
	}
	if rs := []rune(roleTitle); len(rs) > 36 {
		roleTitle = string(rs[:36])
	}
	greeting := strings.TrimSpace(req.Greeting)
	if rs := []rune(greeting); len(rs) > 120 {
		greeting = string(rs[:120])
	}
	accent := skins.FirstNonEmptyStr(skins.SanitizeSkinHexColor(req.Accent), "#38BDF8")

	b64 := strings.TrimSpace(skins.FirstNonEmptyStr(req.MediaBase64, req.ImageBase64))
	if idx := strings.Index(b64, ","); idx > 0 && strings.HasPrefix(strings.ToLower(b64[:idx]), "data:") {
		b64 = b64[idx+1:]
	}
	imgBytes, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(imgBytes) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请上传有效的立绘图片或动态视频（PNG / JPG / WebP / MP4 / WebM）"})
		return
	}
	ext, mime, mediaKind, okMagic := detectSafeMascotMediaMagic(imgBytes)
	if !okMagic {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "仅支持 PNG/JPG/WebP（≤2 MiB）或 MP4/WebM 动态视频（≤8 MiB）"})
		return
	}
	petType := strings.ToLower(strings.TrimSpace(req.PetType))
	if petType != "3d" && petType != "pixel" && petType != "live2d" {
		petType = "3d"
	}

	slug := fmt.Sprintf("custom-%d", time.Now().UnixMilli())
	imgFile := slug + ext
	dir := customMascotsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := fsutil.AtomicWriteFile(filepath.Join(dir, imgFile), imgBytes, 0o600); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}

	meta := CustomMascotMeta{
		ID:        slug,
		Name:      name,
		RoleTitle: roleTitle,
		Accent:    accent,
		Greeting:  greeting,
		PetType:   petType,
		MediaKind: mediaKind,
		ImageFile: imgFile,
		Mime:      mime,
		CreatedAt: time.Now().Unix(),
	}

	customMascotMu.Lock()
	var list []CustomMascotMeta
	if raw, rerr := os.ReadFile(customMascotsManifestPath()); rerr == nil {
		_ = json.Unmarshal(raw, &list)
	}
	list = append(list, meta)
	if b, merr := json.MarshalIndent(list, "", "  "); merr == nil {
		_ = fsutil.AtomicWriteFile(customMascotsManifestPath(), b, 0o600)
	}
	customMascotMu.Unlock()
	mirrorCustomMascotsToAntigravity(list)

	dtos, _ := buildCustomMascotsDTOs()
	dataURL := ""
	videoURL := ""
	if mediaKind == "video" {
		videoURL = "/api/pet/video?member=" + neturl.QueryEscape(meta.ID) + "&state=idle"
	} else {
		dataURL = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(imgBytes)
	}
	host.EmitLog("已导入自定义桌宠: "+name, "ok")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok": true,
		"mascot": map[string]any{
			"id":        meta.ID,
			"name":      meta.Name,
			"roleTitle": meta.RoleTitle,
			"accent":    meta.Accent,
			"greeting":  meta.Greeting,
			"petType":   meta.PetType,
			"mediaKind": meta.MediaKind,
			"avatar":    dataURL,
			"videoUrl":  videoURL,
			"isCustom":  true,
		},
		"customMascots": dtos,
	})
}

// apiPetMascotPack 提供 GET /api/pet/mascot-pack，返回内嵌 AI 天团立绘 + 60fps 3D 动态视频路由 + 自定义桌宠。
func HandlePetMascotPack(w http.ResponseWriter, r *http.Request) {
	raw, err := fs.ReadFile(host.ThemeFS(), "assets/theme/core/mascot-pack.json")
	if err != nil || len(raw) == 0 {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      false,
			"error":   "未找到内置 AI 天团立绘资源",
			"members": map[string]any{},
		})
		return
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(raw)
		return
	}
	members, _ := doc["members"].(map[string]any)
	if members == nil {
		members = map[string]any{}
		doc["members"] = members
	}
	customList, customMembers := buildCustomMascotsDTOs()
	for id, portraits := range customMembers {
		members[id] = portraits
	}
	videoRoutes, _, videoDir := scanAllPetVideoFiles()
	doc["customList"] = customList
	doc["videos"] = videoRoutes
	doc["videoDir"] = videoDir
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_ = json.NewEncoder(w).Encode(doc)
}
