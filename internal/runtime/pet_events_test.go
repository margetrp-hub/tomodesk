package runtime

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/features/pet"
)

func withMockWAVPlayer(t *testing.T, gap time.Duration) *int32 {
	t.Helper()
	var count int32
	pet.SoundStateMu.Lock()
	origPlayer := pet.OhlaoWAVPlayer
	origThrottle := pet.SoundThrottle
	origLast := pet.LastSoundAt
	pet.SoundThrottle = gap
	pet.LastSoundAt = time.Time{}
	pet.OhlaoWAVPlayer = func(wav []byte) bool {
		if len(wav) >= 44 && string(wav[0:4]) == "RIFF" && string(wav[8:12]) == "WAVE" {
			atomic.AddInt32(&count, 1)
			return true
		}
		return false
	}
	pet.SoundStateMu.Unlock()

	t.Cleanup(func() {
		pet.SoundStateMu.Lock()
		pet.OhlaoWAVPlayer = origPlayer
		pet.SoundThrottle = origThrottle
		pet.LastSoundAt = origLast
		pet.SoundStateMu.Unlock()
	})
	return &count
}

func TestBannerCLIStylesHeroesNoColorAndNonTTY(t *testing.T) {
	_ = setupRehydrateTestEnv(t)

	origTTY := pet.BannerStdoutIsTTY
	defer func() { pet.BannerStdoutIsTTY = origTTY }()

	// 1. TTY 彩色模式：遍历 4 种可见横幅风格 + 6 位天团角色 + 主题配色
	pet.BannerStdoutIsTTY = func() bool { return true }
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")

	for _, hero := range []string{"hajimi", "cmei", "gmei", "dafeiyu", "doubao", "kmei", "auto"} {
		out := formatOHLAOBanner(localBannerSoundDIYPrefs{
			PackID:         "tokyo-night",
			CLIBannerStyle: "arcade",
			SplashTitle:    "街机选角天团",
			SplashHero:     hero,
		}, shouldUseBannerColor(false))
		if !strings.Contains(out, "\x1b[38;2;") {
			t.Fatalf("expected 24-bit ANSI colors on TTY for hero=%s, got:\n%s", hero, out)
		}
		if !strings.Contains(out, "ARCADE SQUAD") {
			t.Fatalf("expected ARCADE SQUAD header for hero=%s, got:\n%s", hero, out)
		}
	}

	for _, st := range []string{"minimal", "cyber", "crest"} {
		out := formatOHLAOBanner(localBannerSoundDIYPrefs{
			PackID:         "frost-gold",
			AccentOverride: "#D9B65B",
			CLIBannerStyle: st,
			SplashTitle:    "霜降黑金",
		}, true)
		if out == "" || !strings.Contains(out, "\x1b[38;2;217;182;91") {
			t.Fatalf("expected custom accent RGB in style=%s, got:\n%s", st, out)
		}
	}

	if noneOut := formatOHLAOBanner(localBannerSoundDIYPrefs{CLIBannerStyle: "none"}, true); noneOut != "" {
		t.Fatalf("expected empty output when cliBannerStyle=none, got %q", noneOut)
	}

	// 2. 非 TTY 自动降级：零 ANSI 转义符，纯 ASCII 边框
	pet.BannerStdoutIsTTY = func() bool { return false }
	nonTTYOut := formatOHLAOBanner(localBannerSoundDIYPrefs{
		PackID:         "catppuccin-mocha",
		CLIBannerStyle: "arcade",
		SplashHero:     "kmei",
		SplashTitle:    "极客天团",
	}, shouldUseBannerColor(false))
	if strings.Contains(nonTTYOut, "\x1b[") {
		t.Fatalf("expected non-TTY banner to strip ANSI codes, got:\n%s", nonTTYOut)
	}
	if !strings.Contains(nonTTYOut, "K 妹") || !strings.Contains(nonTTYOut, "+---") {
		t.Fatalf("expected plain ASCII box and hero K 妹 in non-TTY banner:\n%s", nonTTYOut)
	}

	// 3. NO_COLOR 环境变量强制降级（即使处于 TTY）
	pet.BannerStdoutIsTTY = func() bool { return true }
	t.Setenv("NO_COLOR", "1")
	if shouldUseBannerColor(false) {
		t.Fatalf("expected shouldUseBannerColor=false when NO_COLOR=1")
	}

	// 4. 捕获 runBannerCLI() 真实 stdout 输出
	diyBytes, _ := json.Marshal(map[string]any{
		"packId":         "obsidian",
		"cliBannerStyle": "cyber",
		"splashTitle":    "OHLAO V2.3",
	})
	if err := atomicWriteFile(statuslineSkinDIYFilePath(), diyBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	origStdout := os.Stdout
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = wPipe
	exitCode := runBannerCLI()
	_ = wPipe.Close()
	os.Stdout = origStdout
	captured, _ := io.ReadAll(rPipe)
	_ = rPipe.Close()

	if exitCode != 0 || !strings.Contains(string(captured), "OHLAO V2.3") || strings.Contains(string(captured), "\x1b[") {
		t.Fatalf("unexpected runBannerCLI output (exit=%d):\n%s", exitCode, string(captured))
	}
}

func TestNotifyCLIAndOHLAOSoundEngine(t *testing.T) {
	_ = setupRehydrateTestEnv(t)

	// 1. 校验全部 4 套音效包 × 6 类事件内存 RIFF/WAVE PCM 合成合法性
	for _, pack := range []string{"mechanical", "arcade", "chime", "minimal"} {
		for _, ev := range supportedPetEventKinds {
			wav := synthesizeOHLAOSoundWAV(pack, ev)
			if len(wav) <= 44 {
				t.Fatalf("expected valid WAV bytes for pack=%s event=%s, len=%d", pack, ev, len(wav))
			}
			if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || string(wav[36:40]) != "data" {
				t.Fatalf("invalid RIFF/WAVE header for pack=%s event=%s", pack, ev)
			}
			dataLen := int(binary.LittleEndian.Uint32(wav[40:44]))
			if 44+dataLen != len(wav) {
				t.Fatalf("WAV data chunk size mismatch: 44+%d != %d", dataLen, len(wav))
			}
			hasNonZeroSample := false
			for off := 44; off+2 <= len(wav); off += 2 {
				if int16(binary.LittleEndian.Uint16(wav[off:off+2])) != 0 {
					hasNonZeroSample = true
					break
				}
			}
			if !hasNonZeroSample {
				t.Fatalf("WAV contained all-zero silent samples for pack=%s event=%s", pack, ev)
			}
		}
	}

	// 2. 验证防抖节流与全局静音开关
	playedCount := withMockWAVPlayer(t, 120*time.Millisecond)
	t.Setenv("OHLAO_SOUND_MUTE", "")

	if !PlayOHLAOSound("arcade", "task_done") {
		t.Fatalf("expected first PlayOHLAOSound to play")
	}
	if PlayOHLAOSound("arcade", "task_done") {
		t.Fatalf("expected immediate second PlayOHLAOSound within throttle window to be suppressed")
	}
	if atomic.LoadInt32(playedCount) != 1 {
		t.Fatalf("expected playedCount=1 after throttle, got %d", *playedCount)
	}

	// 重置节流窗口后验证 OHLAO_SOUND_MUTE=1 全局静音
	pet.SoundStateMu.Lock()
	pet.LastSoundAt = time.Time{}
	pet.SoundStateMu.Unlock()
	t.Setenv("OHLAO_SOUND_MUTE", "1")
	if PlayOHLAOSound("chime", "task_done") {
		t.Fatalf("expected PlayOHLAOSound=false when OHLAO_SOUND_MUTE=1")
	}
	t.Setenv("OHLAO_SOUND_MUTE", "")

	// 3. 验证 runNotifyCLI 读取 skin-diy.json SoundEvents 过滤并同步落盘桌宠事件
	soundCounter2 := withMockWAVPlayer(t, 0)
	enabled := true
	diySound, _ := json.Marshal(map[string]any{
		"soundEnabled": enabled,
		"soundPack":    "mechanical",
		"soundEvents":  []string{"task_done", "low_balance"},
	})
	_ = atomicWriteFile(statuslineSkinDIYFilePath(), diySound, 0o600)

	leakFrag := "notify" + "secret" + "889900"
	code1 := runNotifyCLI("task_done", "构建完成", "耗时 3.2s 凭据 sk-"+"live-"+leakFrag)
	if code1 != 0 || atomic.LoadInt32(soundCounter2) != 1 {
		t.Fatalf("expected runNotifyCLI(task_done) to play 1 sound, got code=%d count=%d", code1, *soundCounter2)
	}
	// cache_drop 不在 soundEvents 白名单中：应落盘桌宠事件但不发声
	_ = cliNotify([]string{"--event", "cache_drop", "--title", "缓存波动", "--detail", "命中率下降 31%"})
	if atomic.LoadInt32(soundCounter2) != 1 {
		t.Fatalf("expected cache_drop excluded by soundEvents to not play audio, count=%d", *soundCounter2)
	}

	rawLog := readFileString(petEventsLogPath())
	if strings.Contains(rawLog, leakFrag) || strings.Contains(strings.ToLower(rawLog), "sk-") {
		t.Fatalf("pet-events.jsonl leaked secret from runNotifyCLI:\n%s", rawLog)
	}
	if !strings.Contains(rawLog, `"kind":"task_done"`) || !strings.Contains(rawLog, `"kind":"cache_drop"`) {
		t.Fatalf("expected both task_done and cache_drop recorded in pet-events.jsonl:\n%s", rawLog)
	}
}

func TestPetEventsBusSSERollingCapAndSecretRedaction(t *testing.T) {
	_ = setupRehydrateTestEnv(t)
	_ = withMockWAVPlayer(t, 0)

	// 1. 连续写入 125 条含敏感键干扰的事件，验证 pet-events.jsonl 严格滚动保留最近 100 条且 100% 脱敏
	secToken := "pet" + "leak" + "44556677"
	for i := 1; i <= 125; i++ {
		EmitPetEvent(
			supportedPetEventKinds[i%len(supportedPetEventKinds)],
			fmt.Sprintf("事件 #%d", i),
			"测试消息 Bearer "+"eyJ"+secToken,
			map[string]any{
				"index":         i,
				"apiKey":        "sk-" + "proj-" + secToken,
				"auth_token":    secToken,
				"safeWorkspace": "ag-gateway",
			},
		)
	}

	logRaw := readFileString(petEventsLogPath())
	if strings.Contains(logRaw, secToken) || strings.Contains(strings.ToLower(logRaw), "sk-") {
		t.Fatalf("pet-events.jsonl leaked secret token!\n%s", logRaw)
	}
	lines := strings.Split(strings.TrimSpace(logRaw), "\n")
	if len(lines) != maxPetEventsHistory {
		t.Fatalf("expected rolling cap %d lines in pet-events.jsonl, got %d", maxPetEventsHistory, len(lines))
	}
	var firstKept, lastKept petEventRecord
	_ = json.Unmarshal([]byte(lines[0]), &firstKept)
	_ = json.Unmarshal([]byte(lines[len(lines)-1]), &lastKept)
	if firstKept.Title != "事件 #26" || lastKept.Title != "事件 #125" {
		t.Fatalf("unexpected rolling window bounds: first=%q last=%q", firstKept.Title, lastKept.Title)
	}

	// 2. 验证 GET /api/pet/status
	stRec := httptest.NewRecorder()
	apiPetStatus(stRec, httptest.NewRequest(http.MethodGet, "/api/pet/status?limit=5", nil))
	if stRec.Code != http.StatusOK {
		t.Fatalf("apiPetStatus HTTP %d", stRec.Code)
	}
	var stBody struct {
		OK           bool             `json:"ok"`
		TotalStored  int              `json:"totalStored"`
		RecentEvents []petEventRecord `json:"recentEvents"`
	}
	if err := json.Unmarshal(stRec.Body.Bytes(), &stBody); err != nil {
		t.Fatal(err)
	}
	if !stBody.OK || stBody.TotalStored != 100 || len(stBody.RecentEvents) != 5 {
		t.Fatalf("unexpected apiPetStatus payload: %+v", stBody)
	}

	// 3. 验证 GET /api/pet/events SSE 实时流（replay=2 + POST /api/pet/emit 实时广播 + 断连清理）
	mux := http.NewServeMux()
	mux.HandleFunc("/api/pet/events", apiPetEventsSSE)
	mux.HandleFunc("/api/pet/emit", apiPetEmit)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	reqSSE, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/pet/events?replay=2", nil)
	respSSE, err := http.DefaultClient.Do(reqSSE)
	if err != nil {
		t.Fatalf("connect SSE failed: %v", err)
	}
	defer respSSE.Body.Close()

	dataCh := make(chan petEventRecord, 10)
	var readerWG sync.WaitGroup
	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		sc := bufio.NewScanner(respSSE.Body)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "data: ") {
				var ev petEventRecord
				if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) == nil {
					dataCh <- ev
				}
			}
		}
	}()

	// 接收 2 条历史回放（#124, #125）
	for wantIdx := 124; wantIdx <= 125; wantIdx++ {
		select {
		case ev := <-dataCh:
			if ev.Title != fmt.Sprintf("事件 #%d", wantIdx) {
				t.Fatalf("expected replay 事件 #%d, got %q", wantIdx, ev.Title)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timeout waiting for SSE replay #%d", wantIdx)
		}
	}

	// 通过 POST /api/pet/emit 触发实时 hero_selected 事件并校验 SSE 秒级收到
	emitBody := `{"kind":"hero_selected","title":"切换大飞鱼","message":"深潜算力已挂载","playSound":true,"soundPack":"arcade"}`
	respEmit, err := http.Post(srv.URL+"/api/pet/emit", "application/json", strings.NewReader(emitBody))
	if err != nil {
		t.Fatalf("POST /api/pet/emit failed: %v", err)
	}
	_ = respEmit.Body.Close()
	if respEmit.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/pet/emit HTTP %d", respEmit.StatusCode)
	}

	select {
	case liveEv := <-dataCh:
		if liveEv.Kind != "hero_selected" || liveEv.Mood != "cheer" || liveEv.Title != "切换大飞鱼" {
			t.Fatalf("unexpected live SSE pet event: %+v", liveEv)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timeout waiting for live SSE pet event")
	}

	cancel()
	readerWG.Wait()

	// 确认客户端断开后订阅表已归零无泄漏
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		pet.PetEventsMu.Lock()
		n := len(pet.PetSubs)
		pet.PetEventsMu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	pet.PetEventsMu.Lock()
	remSubs := len(pet.PetSubs)
	pet.PetEventsMu.Unlock()
	if remSubs != 0 {
		t.Fatalf("expected 0 SSE subscribers after disconnect, got %d", remSubs)
	}
}

func TestStatusLineAndNotifyHookToggle(t *testing.T) {
	_ = setupRehydrateTestEnv(t)

	// 预置第三方 Stop hook，验证 kind="notify" 无损合并与精准剥离
	p := claudeSettingsPath()
	_ = writeJSONMap(p, map[string]any{
		"hooks": map[string]any{
			"Stop": []any{
				map[string]any{
					"hooks": []any{
						map[string]any{"type": "command", "command": "echo user-stop-hook"},
					},
				},
			},
		},
	})

	reqOn := httptest.NewRequest(http.MethodPost, "/api/hooks/toggle", strings.NewReader(`{"kind":"notify","target":"claude","enable":true}`))
	recOn := httptest.NewRecorder()
	apiHooksToggle(recOn, reqOn)
	if recOn.Code != http.StatusOK {
		t.Fatalf("toggle notify on HTTP %d: %s", recOn.Code, recOn.Body.String())
	}
	stOn := collectHooksState()
	if !stOn.Notify.Claude || !stOn.Notify.Enabled {
		t.Fatalf("expected Notify.Claude=true after enable, got %+v", stOn.Notify)
	}

	reqOff := httptest.NewRequest(http.MethodPost, "/api/hooks/toggle", strings.NewReader(`{"kind":"notify","target":"claude","enable":false}`))
	recOff := httptest.NewRecorder()
	apiHooksToggle(recOff, reqOff)
	stOff := collectHooksState()
	if stOff.Notify.Claude {
		t.Fatalf("expected Notify.Claude=false after disable")
	}
	afterRaw := readFileString(p)
	if !strings.Contains(afterRaw, "user-stop-hook") || strings.Contains(afterRaw, "task_done") {
		t.Fatalf("expected third-party Stop hook preserved and OHLAO notify removed:\n%s", afterRaw)
	}
}

func TestPetAndDoctorRedactionBareJWTPakAndGenericURI(t *testing.T) {
	_ = setupRehydrateTestEnv(t)

	// 构造 #112 [P2-BE-V23-1] 检出的全部边界凭据样式（分段拼接防静态扫描误报）
	bareJWT := "eyJhbGciOiJIUzI1NiJ9." + "eyJzdWIiOiJ1c2VyXzEyMyIsInJvbGUiOiJhZG1pbiJ9." + "SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
	pakTok := "pak-" + "ohlaoPersonalAccess" + "99887766"
	uakTok := "uak_" + "ohlaoUserAccess" + "55443322"
	socksPass := "Socks" + "Pass" + "9911"
	pgPass := "Winter" + "Db" + "2026"
	emptyUserPass := "Empty" + "User" + "7788"

	dirtyMsg := strings.Join([]string{
		"jwt=" + bareJWT,
		"pak=" + pakTok,
		"uak=" + uakTok,
		"socks5://proxyu:" + socksPass + "@127.0.0.1:1080",
		"postgresql://admin:" + pgPass + "@db.internal:5432/prod",
		"http://:" + emptyUserPass + "@127.0.0.1:7890",
		"normal=https://api.ohlaoai.com:8443/v1",
	}, " | ")

	ev := EmitPetEvent("task_error", "连接异常 "+pakTok, dirtyMsg, map[string]any{
		"proxy":  "socks5://u:" + socksPass + "@127.0.0.1:1080",
		"rawJwt": bareJWT,
		"uak":    uakTok,
	})

	diskRaw := readFileString(petEventsLogPath())
	rep := doctorReport{
		Timestamp:      "2026-12-20T16:15:00Z",
		OS:             "windows",
		Arch:           "amd64",
		Version:        "2.3.0",
		ActiveEndpoint: "https://api.ohlaoai.com:8443",
		Score:          75,
		PrimaryKeyMask: pakTok,
		ProxyWarnings: []string{
			"ALL_PROXY=socks5://u:" + socksPass + "@127.0.0.1:1080",
			"HTTP_PROXY=http://:" + emptyUserPass + "@127.0.0.1:7890",
		},
		PrimaryBilling: billingSummary{
			OK:    false,
			Error: "upstream token " + bareJWT + " / " + uakTok + " / postgresql://admin:" + pgPass + "@db.internal:5432/prod",
		},
	}
	docMD := formatDoctorMarkdown(rep)

	for _, checkTarget := range []struct {
		name string
		text string
	}{
		{"ev.Message", ev.Message},
		{"ev.Title", ev.Title},
		{"pet-events.jsonl", diskRaw},
		{"formatDoctorMarkdown", docMD},
	} {
		for _, forbidden := range []string{
			"eyJhbGci",
			"SflKxwRJ",
			"pak-",
			"uak_",
			"ohlaoPersonalAccess",
			"ohlaoUserAccess",
			socksPass,
			pgPass,
			emptyUserPass,
		} {
			if strings.Contains(checkTarget.text, forbidden) {
				t.Fatalf("[%s] leaked forbidden credential fragment %q!\ncontent:\n%s", checkTarget.name, forbidden, checkTarget.text)
			}
		}
	}

	// 确认正常无凭据带端口 URL 不被误伤
	if !strings.Contains(ev.Message, "https://api.ohlaoai.com:8443/v1") {
		t.Fatalf("expected normal URL https://api.ohlaoai.com:8443/v1 preserved, got: %s", ev.Message)
	}
}

func TestPetMascotPackEndpointServesEmbeddedPortraits(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/pet/mascot-pack", nil)
	rec := httptest.NewRecorder()
	apiPetMascotPack(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /api/pet/mascot-pack, got %d: %s", rec.Code, rec.Body.String())
	}
	var pack struct {
		Version int `json:"version"`
		Members map[string]struct {
			Avatar  string `json:"avatar"`
			Working string `json:"working"`
			Cheer   string `json:"cheer"`
		} `json:"members"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pack); err != nil {
		t.Fatalf("decode mascot-pack failed: %v", err)
	}
	for _, id := range []string{"hajimi", "cmei", "gmei", "dafeiyu", "luna-lab", "doubao", "kmei"} {
		m, ok := pack.Members[id]
		if !ok || !strings.HasPrefix(m.Avatar, "data:image/webp;base64,") {
			t.Fatalf("expected embedded webp avatar for %q, got ok=%v prefix=%q", id, ok, m.Avatar[:min(24, len(m.Avatar))])
		}
	}
	if got := sanitizeSkinMascotMember("luna-lab"); got != "luna-lab" {
		t.Fatalf("expected sanitizeSkinMascotMember(luna-lab) == luna-lab, got %q", got)
	}
}
