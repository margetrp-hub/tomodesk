//go:build windows

package pet

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/skins"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

const (
	petOverlayWinW    = 440
	petOverlayWinH    = 390
	gwlStyleIdx       = ^uintptr(15) // -16 (GWL_STYLE)
	gwlExStyleIdx     = ^uintptr(19) // -20 (GWL_EXSTYLE)
	wsPopup           = 0x80000000
	wsVisible         = 0x10000000
	wsExTopmost       = 0x00000008
	wsExToolWindow    = 0x00000080
	wsExLayered       = 0x00080000
	hwndTopmost       = ^uintptr(0)
	swpNoSize         = 0x0001
	swpNoActivate     = 0x0010
	swpFrameChange    = 0x0020
	spiGetWorkArea    = 0x0030
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79
	rgnOr             = 2
	swHide            = 0
	swShowNoActivate  = 4
)

type point struct{ X, Y int32 }
type winRect struct{ Left, Top, Right, Bottom int32 }

var (
	u32                       = syscall.NewLazyDLL("user32.dll")
	gdi32                     = syscall.NewLazyDLL("gdi32.dll")
	procGetWindowLongW        = u32.NewProc("GetWindowLongW")
	procSetWindowLongW        = u32.NewProc("SetWindowLongW")
	procSetWindowPos          = u32.NewProc("SetWindowPos")
	procShowWindow            = u32.NewProc("ShowWindow")
	procGetCursorPos          = u32.NewProc("GetCursorPos")
	procGetAsyncKeyState      = u32.NewProc("GetAsyncKeyState")
	procGetWindowRect         = u32.NewProc("GetWindowRect")
	procGetClientRect         = u32.NewProc("GetClientRect")
	procSetWindowRgn          = u32.NewProc("SetWindowRgn")
	procSystemParametersInfoW = u32.NewProc("SystemParametersInfoW")
	procGetSystemMetrics      = u32.NewProc("GetSystemMetrics")
	procCreateRoundRgn2       = gdi32.NewProc("CreateRoundRectRgn")
	procCreateEllipticRgn     = gdi32.NewProc("CreateEllipticRgn")
	procCreateRectRgn         = gdi32.NewProc("CreateRectRgn")
	procCombineRgn            = gdi32.NewProc("CombineRgn")
	procDeleteObject          = gdi32.NewProc("DeleteObject")

	petOverlayMu   sync.Mutex
	petOverlayCmd  *exec.Cmd
	petOverlayAddr string

	petIsDragging atomic.Bool
)

type petRegionShape struct {
	Kind   string  `json:"kind"` // "ellipse" | "roundrect"
	Left   float64 `json:"left"`
	Top    float64 `json:"top"`
	Right  float64 `json:"right"`
	Bottom float64 `json:"bottom"`
	Rx     float64 `json:"rx"`
}

type petRegionPayload struct {
	VW     float64          `json:"vw"`
	VH     float64          `json:"vh"`
	Shapes []petRegionShape `json:"shapes"`
}

type petOverlayPosFile struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

func petOverlayPosPath() string {
	return filepath.Join(host.AppDataDir(), host.AppName(), "pet-overlay-pos.json")
}

func loadPetOverlayPos() (int32, int32, bool) {
	raw, err := os.ReadFile(petOverlayPosPath())
	if err != nil || len(raw) == 0 {
		return 0, 0, false
	}
	var p petOverlayPosFile
	if json.Unmarshal(raw, &p) != nil {
		return 0, 0, false
	}
	vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	vw, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	vh, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	minX := int32(vx) - petOverlayWinW/2
	minY := int32(vy) - petOverlayWinH/2
	maxX := int32(vx) + int32(vw) - 60
	maxY := int32(vy) + int32(vh) - 60
	if int32(vw) > 0 && int32(vh) > 0 {
		if p.X < minX || p.X > maxX || p.Y < minY || p.Y > maxY {
			return 0, 0, false
		}
	}
	return p.X, p.Y, true
}

func savePetOverlayPos(x, y int32) {
	b, err := json.Marshal(petOverlayPosFile{X: x, Y: y})
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(petOverlayPosPath()), 0o700)
	_ = fsutil.AtomicWriteFile(petOverlayPosPath(), b, 0o600)
}

func SetActiveServerAddrForPetOverlay(addr string) {
	petOverlayMu.Lock()
	petOverlayAddr = addr
	petOverlayMu.Unlock()
}

func isPetOverlayProcessRunningLocked() bool {
	if petOverlayCmd == nil || petOverlayCmd.Process == nil {
		return false
	}
	if petOverlayCmd.ProcessState != nil && petOverlayCmd.ProcessState.Exited() {
		return false
	}
	return true
}

func startPetOverlayProcess() {
	if textutil.IsRunningUnderGoTest() {
		return
	}
	petOverlayMu.Lock()
	defer petOverlayMu.Unlock()
	if isPetOverlayProcessRunningLocked() || petOverlayAddr == "" {
		return
	}
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return
	}
	cmd := sysutil.NoConsoleCmd(exe, "--pet-overlay", "--addr", petOverlayAddr, "--token", host.SessionToken())
	if err := cmd.Start(); err != nil {
		return
	}
	petOverlayCmd = cmd
	go func(c *exec.Cmd) {
		_ = c.Wait()
		petOverlayMu.Lock()
		if petOverlayCmd == c {
			petOverlayCmd = nil
		}
		petOverlayMu.Unlock()
	}(cmd)
}

func StopPetOverlayProcess() {
	petOverlayMu.Lock()
	cmd := petOverlayCmd
	petOverlayCmd = nil
	petOverlayMu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func SyncPetOverlayWithDIY(diy skins.SkinDIYConfig) {
	if textutil.IsRunningUnderGoTest() {
		return
	}
	wantOverlay := diy.MascotEnabled && diy.DesktopOverlay && diy.PetType != "pixel" && diy.PetType != "off"
	if wantOverlay {
		startPetOverlayProcess()
	} else {
		StopPetOverlayProcess()
	}
}

func TryRunPetOverlayMode(args []string) bool {
	isOverlay := false
	addr := ""
	tok := ""
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--pet-overlay":
			isOverlay = true
		case "--addr":
			if i+1 < len(args) {
				i++
				addr = strings.TrimSpace(args[i])
			}
		case "--token":
			if i+1 < len(args) {
				i++
				tok = strings.TrimSpace(args[i])
			}
		}
	}
	if !isOverlay || addr == "" || tok == "" {
		return false
	}
	runPetOverlayWebview(addr, tok)
	return true
}

func startPetOverlayWindowDrag(hwnd uintptr) {
	if hwnd == 0 || !petIsDragging.CompareAndSwap(false, true) {
		return
	}
	var startCursor point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&startCursor)))
	var startRect winRect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&startRect)))
	dx := startCursor.X - startRect.Left
	dy := startCursor.Y - startRect.Top

	go func() {
		defer petIsDragging.Store(false)
		lastX := startRect.Left
		lastY := startRect.Top
		for i := 0; i < 6000; i++ {
			st, _, _ := procGetAsyncKeyState.Call(0x01) // VK_LBUTTON
			if int32(st)&0x8000 == 0 {
				break
			}
			var cur point
			procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
			nx := cur.X - dx
			ny := cur.Y - dy
			if nx != lastX || ny != lastY {
				lastX = nx
				lastY = ny
				procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(nx), uintptr(ny), 0, 0, swpNoSize|swpNoActivate)
			}
			time.Sleep(10 * time.Millisecond)
		}
		savePetOverlayPos(lastX, lastY)
	}()
}

// applyPetOverlayWindowRegion 用精确的 Win32 HRGN 裁切出圆形立绘 + 胶囊栏 + 圆角气泡 + 选择器：
// 区域外 100% 彻底透明且由 Windows 内核原生鼠标穿透，零白底、零色键紫边、零轮询开销。
func applyPetOverlayWindowRegion(hwnd uintptr, payload petRegionPayload) bool {
	if hwnd == 0 || len(payload.Shapes) == 0 {
		return false
	}
	var cr winRect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
	cw := float64(cr.Right - cr.Left)
	ch := float64(cr.Bottom - cr.Top)
	if cw <= 0 {
		cw = petOverlayWinW
	}
	if ch <= 0 {
		ch = petOverlayWinH
	}
	sx := 1.0
	sy := 1.0
	if payload.VW > 10 {
		sx = cw / payload.VW
	}
	if payload.VH > 10 {
		sy = ch / payload.VH
	}

	var combined uintptr
	for _, s := range payload.Shapes {
		l := int32(math.Floor(s.Left * sx))
		t := int32(math.Floor(s.Top * sy))
		r := int32(math.Ceil(s.Right * sx))
		b := int32(math.Ceil(s.Bottom * sy))
		if r-l < 2 || b-t < 2 {
			continue
		}
		var sub uintptr
		if s.Kind == "ellipse" {
			sub, _, _ = procCreateEllipticRgn.Call(uintptr(l), uintptr(t), uintptr(r+1), uintptr(b+1))
		} else {
			diamX := int32(math.Round(s.Rx * 2 * sx))
			diamY := int32(math.Round(s.Rx * 2 * sy))
			if diamX < 2 {
				diamX = 2
			}
			if diamY < 2 {
				diamY = 2
			}
			sub, _, _ = procCreateRoundRgn2.Call(uintptr(l), uintptr(t), uintptr(r+1), uintptr(b+1), uintptr(diamX), uintptr(diamY))
		}
		if sub == 0 {
			continue
		}
		if combined == 0 {
			combined = sub
		} else {
			procCombineRgn.Call(combined, combined, sub, rgnOr)
			procDeleteObject.Call(sub)
		}
	}
	if combined == 0 {
		return false
	}
	// SetWindowRgn 成功后系统接管 combined 句柄，不再手动 DeleteObject
	ret, _, _ := procSetWindowRgn.Call(hwnd, combined, 1)
	if ret == 0 {
		procDeleteObject.Call(combined)
		return false
	}
	return true
}

func runPetOverlayWebview(addr, tok string) {
	var w webview2.WebView
	func() {
		defer func() { recover() }()
		w = webview2.NewWithOptions(webview2.WebViewOptions{
			Debug:     false,
			AutoFocus: false,
			DataPath:  filepath.Join(host.AppDataDir(), host.AppName(), "wv2-pet"),
			WindowOptions: webview2.WindowOptions{
				Title:  petWindowTitle(),
				Width:  petOverlayWinW,
				Height: petOverlayWinH,
				IconId: 1,
				Center: false,
			},
		})
	}()
	if w == nil {
		return
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	applyPetOverlayWindowStyle(hwnd)

	var shownOnce atomic.Bool

	_ = w.Bind("ohlaoPetDragWindow", func() {
		startPetOverlayWindowDrag(hwnd)
	})
	_ = w.Bind("ohlaoPetSetRegions", func(payload petRegionPayload) {
		w.Dispatch(func() {
			if applyPetOverlayWindowRegion(hwnd, payload) {
				if shownOnce.CompareAndSwap(false, true) {
					procShowWindow.Call(hwnd, swShowNoActivate)
				}
			}
		})
	})
	_ = w.Bind("ohlaoPetCloseOverlay", func() {
		w.Terminate()
	})
	_ = w.Bind("ohlaoPetFocusMain", func() {
		req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/api/window/focus", nil)
		if err == nil {
			req.Header.Set("X-AG-Token", tok)
			cli := &http.Client{Timeout: 1200 * time.Millisecond}
			if resp, derr := cli.Do(req); derr == nil {
				resp.Body.Close()
			}
		}
	})

	// 心跳守卫：主进程退出后 5 秒内自动关闭桌宠子进程，不留孤儿进程
	stopCh := make(chan struct{})
	defer close(stopCh)
	go func() {
		cli := &http.Client{Timeout: 1500 * time.Millisecond}
		fails := 0
		for {
			select {
			case <-stopCh:
				return
			case <-time.After(2500 * time.Millisecond):
			}
			req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/api/pet/status?limit=1", nil)
			if err != nil {
				continue
			}
			req.Header.Set("X-AG-Token", tok)
			resp, err := cli.Do(req)
			if err != nil || resp.StatusCode != http.StatusOK {
				if resp != nil {
					resp.Body.Close()
				}
				fails++
				if fails >= 2 {
					w.Dispatch(func() { w.Terminate() })
					return
				}
			} else {
				resp.Body.Close()
				fails = 0
			}
		}
	}()

	url := fmt.Sprintf("http://%s/?petOverlay=1&token=%s", addr, tok)
	w.Navigate(url)
	w.Run()
}

func applyPetOverlayWindowStyle(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	// 启动阶段先隐身 + 0×0 空裁切，等前端首帧完成并上报精确形状区域后再现身，杜绝首帧白框闪烁
	procShowWindow.Call(hwnd, swHide)
	procSetWindowLongW.Call(hwnd, gwlStyleIdx, uintptr(wsPopup))
	exStyle, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyleIdx)
	exStyle = (exStyle | wsExTopmost | wsExToolWindow) &^ wsExLayered
	procSetWindowLongW.Call(hwnd, gwlExStyleIdx, exStyle)

	emptyRgn, _, _ := procCreateRectRgn.Call(0, 0, 0, 0)
	if emptyRgn != 0 {
		if ret, _, _ := procSetWindowRgn.Call(hwnd, emptyRgn, 0); ret == 0 {
			procDeleteObject.Call(emptyRgn)
		}
	}

	// 恢复上次拖拽位置；首次定位主屏幕右下角工作区
	x, y, okPos := loadPetOverlayPos()
	if !okPos {
		var work winRect
		procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0)
		x = work.Right - petOverlayWinW - 14
		y = work.Bottom - petOverlayWinH - 12
		if x < 0 {
			x = 120
		}
		if y < 0 {
			y = 120
		}
	}
	procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(y), petOverlayWinW, petOverlayWinH, swpFrameChange|swpNoActivate)
}
