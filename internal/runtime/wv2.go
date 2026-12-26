//go:build windows

package runtime

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

const (
	wmEraseBkgnd    = 0x0014
	wmGetMinMaxInfo = 0x0024
	wmNCCalcSize    = 0x0083
	wmNCActivate    = 0x0086
	gwlpWndProc    = ^uintptr(3) // -4 (GWLP_WNDPROC)
	gwlStyleIdx    = ^uintptr(15)
	wsCaption      = 0x00C00000
	wsThickFrame   = 0x00040000
	wsMaximizeBox  = 0x00010000
	wsMinimizeBox  = 0x00020000
	wsSysMenu      = 0x00080000
	swpNoSize      = 0x0001
	swpNoMove      = 0x0002
	swpNoZOrder    = 0x0004
	swpNoActivate  = 0x0010
	swpFrameChange = 0x0020

	dwmwaUseImmersiveDarkMode = 20
	dwmwaWindowCornerPref     = 33
	dwmwaBorderColor          = 34
	dwmwaCaptionColor         = 35

	monitorDefaultToNearest = 2
)

var (
	procGetCursorPos        = u32.NewProc("GetCursorPos")
	procGetAsyncKeyState    = u32.NewProc("GetAsyncKeyState")
	procGetWindowRect       = u32.NewProc("GetWindowRect")
	procGetClientRect       = u32.NewProc("GetClientRect")
	procSetWindowRgn        = u32.NewProc("SetWindowRgn")
	procIsZoomed            = u32.NewProc("IsZoomed")
	procSetWindowLongPtrW   = u32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW     = u32.NewProc("CallWindowProcW")
	procMonitorFromWindow   = u32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW     = u32.NewProc("GetMonitorInfoW")
	procFillRect            = u32.NewProc("FillRect")
	procInvalidateRect      = u32.NewProc("InvalidateRect")
	procRedrawWindow        = u32.NewProc("RedrawWindow")
	procRtlMoveMemory       = kernel32DLL.NewProc("RtlMoveMemory")
	gdi32                   = syscall.NewLazyDLL("gdi32.dll")
	procCreateRoundRgn2     = gdi32.NewProc("CreateRoundRectRgn")
	procCreateSolidBrush    = gdi32.NewProc("CreateSolidBrush")
	procDeleteObject        = gdi32.NewProc("DeleteObject")
	dwmapi                  = syscall.NewLazyDLL("dwmapi.dll")
	procDwmSetAttr          = dwmapi.NewProc("DwmSetWindowAttribute")
	procDwmExtendFrameInto  = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
	framelessWndProcMu      sync.RWMutex
	framelessOrigWndProcs   = map[uintptr]uintptr{}
	framelessCallbackOnce   sync.Once
	framelessCallbackAddr   uintptr
	framelessThemeMu        sync.Mutex
	framelessBgColorRef     uint32 = 0x00FAFAFA // BGR (#FAFAFA)
	framelessBgBrush        uintptr
	framelessDarkMode       bool
	framelessBorderColorRef uint32 = 0x00E7E4E4 // BGR (#E4E4E7)
)

type point struct{ X, Y int32 }
type winPoint struct{ X, Y int32 }
type winMinMaxInfo struct {
	PtReserved     winPoint
	PtMaxSize      winPoint
	PtMaxPosition  winPoint
	PtMinTrackSize winPoint
	PtMaxTrackSize winPoint
}
type winRect struct{ Left, Top, Right, Bottom int32 }

type ncCalcSizeParams struct {
	rgrc  [3]winRect
	lppos uintptr
}

type monitorInfo struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
}

type dwmMargins struct {
	cxLeftWidth    int32
	cxRightWidth   int32
	cyTopHeight    int32
	cyBottomHeight int32
}

func hexToWinColorRef(hexStr string, fallback uint32) uint32 {
	r, g, b, ok := parseHexRGBBytes(hexStr)
	if !ok {
		return fallback
	}
	return uint32(r) | (uint32(g) << 8) | (uint32(b) << 16)
}

func parseHexRGBBytes(hexStr string) (r, g, b byte, ok bool) {
	s := strings.TrimSpace(hexStr)
	s = strings.TrimPrefix(s, "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	parseByte := func(hi, lo byte) (byte, bool) {
		hv, ok1 := hexNibbleVal(hi)
		lv, ok2 := hexNibbleVal(lo)
		if !ok1 || !ok2 {
			return 0, false
		}
		return (hv << 4) | lv, true
	}
	var okR, okG, okB bool
	r, okR = parseByte(s[0], s[1])
	g, okG = parseByte(s[2], s[3])
	b, okB = parseByte(s[4], s[5])
	return r, g, b, okR && okG && okB
}

func hexNibbleVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

func getFramelessBgBrush() uintptr {
	framelessThemeMu.Lock()
	defer framelessThemeMu.Unlock()
	if framelessBgBrush == 0 {
		hbr, _, _ := procCreateSolidBrush.Call(uintptr(framelessBgColorRef))
		framelessBgBrush = hbr
	}
	return framelessBgBrush
}

func setFramelessBgColorRef(colorRef uint32) {
	framelessThemeMu.Lock()
	defer framelessThemeMu.Unlock()
	if framelessBgBrush != 0 && framelessBgColorRef == colorRef {
		return
	}
	framelessBgColorRef = colorRef
	newBrush, _, _ := procCreateSolidBrush.Call(uintptr(colorRef))
	oldBrush := framelessBgBrush
	framelessBgBrush = newBrush
	if oldBrush != 0 {
		_, _, _ = procDeleteObject.Call(oldBrush)
	}
}

func getFramelessWndProcCallback() uintptr {
	framelessCallbackOnce.Do(func() {
		framelessCallbackAddr = syscall.NewCallback(framelessWndProc)
	})
	return framelessCallbackAddr
}

func framelessWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmGetMinMaxInfo:
		// 先让原 WndProc 填充最小尺寸约束（如 800x620），再把最大化外框严格约束到当前显示器工作区 rcWork，
		// 避免无 WS_CAPTION 窗口最大化时按 rcMonitor 拉满并遮住 Windows 任务栏。
		framelessWndProcMu.RLock()
		orig := framelessOrigWndProcs[hwnd]
		framelessWndProcMu.RUnlock()
		if orig != 0 {
			_, _, _ = procCallWindowProcW.Call(orig, hwnd, msg, wp, lp)
		} else {
			_, _, _ = procDefWindowProcW.Call(hwnd, msg, wp, lp)
		}
		if lp != 0 {
			hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
			if hMon != 0 {
				var mi monitorInfo
				mi.cbSize = uint32(unsafe.Sizeof(mi))
				if ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
					var mmi winMinMaxInfo
					_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&mmi)), lp, unsafe.Sizeof(mmi))
					mmi.PtMaxPosition = winPoint{
						X: mi.rcWork.Left - mi.rcMonitor.Left,
						Y: mi.rcWork.Top - mi.rcMonitor.Top,
					}
					mmi.PtMaxSize = winPoint{
						X: mi.rcWork.Right - mi.rcWork.Left,
						Y: mi.rcWork.Bottom - mi.rcWork.Top,
					}
					if mmi.PtMaxTrackSize.X < mmi.PtMaxSize.X {
						mmi.PtMaxTrackSize.X = mmi.PtMaxSize.X
					}
					if mmi.PtMaxTrackSize.Y < mmi.PtMaxSize.Y {
						mmi.PtMaxTrackSize.Y = mmi.PtMaxSize.Y
					}
					_, _, _ = procRtlMoveMemory.Call(lp, uintptr(unsafe.Pointer(&mmi)), unsafe.Sizeof(mmi))
				}
			}
		}
		return 0

	case wmNCCalcSize:
		if wp != 0 && lp != 0 {
			zoomed, _, _ := procIsZoomed.Call(hwnd)
			if zoomed != 0 {
				hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
				if hMon != 0 {
					var mi monitorInfo
					mi.cbSize = uint32(unsafe.Sizeof(mi))
					ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
					if ok != 0 {
						// 使用 Win32 kernel32 RtlMoveMemory 将 mi.rcWork 写入 lParam 指向的 NCCALCSIZE_PARAMS.rgrc[0]（通过 go vet checkptr）
						_, _, _ = procRtlMoveMemory.Call(lp, uintptr(unsafe.Pointer(&mi.rcWork)), unsafe.Sizeof(mi.rcWork))
					}
				}
			}
			// 非最大化状态下保持 rgrc[0] 为完整 WindowRect，彻底消除顶部 ~6px 非客户区白条
			return 0
		}
		return 0

	case wmNCActivate:
		// 阻止系统在聚焦/失焦时重绘经典非客户区标题条
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, ^uintptr(0))
		return ret

	case wmEraseBkgnd:
		if wp != 0 {
			var rc winRect
			procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
			if hbr := getFramelessBgBrush(); hbr != 0 {
				_, _, _ = procFillRect.Call(wp, uintptr(unsafe.Pointer(&rc)), hbr)
			}
		}
		return 1

	case wmDestroy:
		framelessWndProcMu.Lock()
		orig := framelessOrigWndProcs[hwnd]
		delete(framelessOrigWndProcs, hwnd)
		framelessWndProcMu.Unlock()
		if orig != 0 {
			ret, _, _ := procCallWindowProcW.Call(orig, hwnd, msg, wp, lp)
			return ret
		}
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
		return ret
	}

	framelessWndProcMu.RLock()
	orig := framelessOrigWndProcs[hwnd]
	framelessWndProcMu.RUnlock()
	if orig != 0 {
		ret, _, _ := procCallWindowProcW.Call(orig, hwnd, msg, wp, lp)
		return ret
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return ret
}

func attachFramelessSubclass(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	cb := getFramelessWndProcCallback()
	framelessWndProcMu.Lock()
	if _, exists := framelessOrigWndProcs[hwnd]; exists {
		framelessWndProcMu.Unlock()
		return
	}
	prev, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, cb)
	if prev != 0 && prev != cb {
		framelessOrigWndProcs[hwnd] = prev
	}
	framelessWndProcMu.Unlock()
}

// applyWebView2BackgroundColor 尝试通过 go-webview2 的 ICoreWebView2Controller2 设置默认背景色，避免首帧白闪。
func applyWebView2BackgroundColor(w webview2.WebView, r, g, b byte) {
	applyWebView2BackgroundColorRGBA(w, 255, r, g, b)
}

func applyWebView2BackgroundColorRGBA(w webview2.WebView, a, r, g, b byte) {
	if w == nil {
		return
	}
	defer func() { recover() }()
	rv := reflect.ValueOf(w)
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return
	}
	browserField := rv.FieldByName("browser")
	if !browserField.IsValid() || browserField.IsNil() {
		return
	}
	chromiumVal := browserField.Elem()
	if chromiumVal.Kind() == reflect.Ptr {
		chromiumVal = chromiumVal.Elem()
	}
	if chromiumVal.Kind() != reflect.Struct {
		return
	}
	ctrlField := chromiumVal.FieldByName("controller")
	if !ctrlField.IsValid() || ctrlField.IsNil() {
		return
	}
	ctrlPtr := (*edge.ICoreWebView2Controller)(unsafe.Pointer(ctrlField.Pointer()))
	if ctrlPtr == nil {
		return
	}
	ctrl2 := ctrlPtr.GetICoreWebView2Controller2()
	if ctrl2 == nil {
		return
	}
	_ = ctrl2.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{
		A: a,
		R: r,
		G: g,
		B: b,
	})
}

func applyWindowThemeNative(mode, bgHex, borderHex string) {
	isDark := strings.EqualFold(strings.TrimSpace(mode), "dark")
	defaultBg := uint32(0x00FAFAFA)
	defaultBorder := uint32(0x00E7E4E4)
	if isDark {
		defaultBg = 0x00201C1B     // #1B1C20
		defaultBorder = 0x00332D2A // #2A2D33
	}
	bgRef := hexToWinColorRef(bgHex, defaultBg)
	borderRef := hexToWinColorRef(borderHex, defaultBorder)

	setFramelessBgColorRef(bgRef)
	framelessThemeMu.Lock()
	framelessDarkMode = isDark
	framelessBorderColorRef = borderRef
	framelessThemeMu.Unlock()

	if mainHwnd != 0 {
		applyWindowThemeToHwnd(mainHwnd, isDark, bgRef, borderRef)
	}
}

func applyWindowThemeToHwnd(hwnd uintptr, isDark bool, bgRef, borderRef uint32) {
	if hwnd == 0 {
		return
	}
	darkVal := int32(0)
	if isDark {
		darkVal = 1
	}
	_, _, _ = procDwmSetAttr.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&darkVal)), 4)
	_, _, _ = procDwmSetAttr.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&borderRef)), 4)
	_, _, _ = procDwmSetAttr.Call(hwnd, dwmwaCaptionColor, uintptr(unsafe.Pointer(&bgRef)), 4)
	_, _, _ = procInvalidateRect.Call(hwnd, 0, 1)
}

func initialStartupThemeSpec() (mode, bgHex, borderHex string) {
	skinMu.Lock()
	st := loadSkinPersistedState()
	diy := loadSkinDIYConfig()
	skinMu.Unlock()
	packID := firstNonEmptyStr(st.ActivePack, diy.PackID, "muse")
	pack, ok := findCraftSkinPack(packID)
	if !ok {
		pack, _ = findCraftSkinPack("muse")
	}
	if pack.Mode == "dark" {
		return "dark", firstNonEmptyStr(pack.Surface, "#17181C"), firstNonEmptyStr(pack.Border, "#2A2D33")
	}
	return "light", firstNonEmptyStr(pack.Surface, "#FAFAFA"), firstNonEmptyStr(pack.Border, "#E4E4E7")
}

// runWebview 用 WebView2 承载界面：零白条无边框窗口、DWM 系统圆角与主题色 1px 边框、支持自由拖拽缩放与最大化（默认 1180×780，最小 800×620）。
func runWebview(url string) bool {
	initMode, initBg, initBorder := initialStartupThemeSpec()
	applyWindowThemeNative(initMode, initBg, initBorder)

	var w webview2.WebView
	func() {
		defer func() { recover() }()
		w = webview2.NewWithOptions(webview2.WebViewOptions{
			Debug:     false,
			AutoFocus: true,
			DataPath:  filepath.Join(appData(), appName, "wv2"),
			WindowOptions: webview2.WindowOptions{
				Title:  windowTitle,
				Width:  winW,
				Height: winH,
				IconId: 1,
				Center: true,
			},
		})
	}()
	if w == nil {
		return false
	}

	hwnd := uintptr(w.Window())
	mainHwnd = hwnd

	if r, g, b, ok := parseHexRGBBytes(initBg); ok {
		applyWebView2BackgroundColor(w, r, g, b)
	}

	w.SetTitle(windowTitle)
	w.SetSize(minWinW, minWinH, webview2.HintMin)
	w.SetSize(winW, winH, webview2.HintNone)
	stripFrame(hwnd)
	applyWindowThemeNative(initMode, initBg, initBorder)

	w.Navigate(url)
	w.Run()
	return true
}

func stripFrame(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	// 先挂载子类化 WndProc，拦截 WM_NCCALCSIZE / WM_NCACTIVATE / WM_ERASEBKGND，确保 0px 顶部非客户区白条
	attachFramelessSubclass(hwnd)

	style, _, _ := procGetWindowLongW.Call(hwnd, gwlStyleIdx)
	// 去除 WS_CAPTION (0x00C00000)，保留 WS_THICKFRAME | WS_MAXIMIZEBOX | WS_MINIMIZEBOX | WS_SYSMENU
	style = (style &^ wsCaption) | wsThickFrame | wsMaximizeBox | wsMinimizeBox | wsSysMenu
	procSetWindowLongW.Call(hwnd, gwlStyleIdx, style)

	roundCorners(hwnd)

	framelessThemeMu.Lock()
	isDark := framelessDarkMode
	bgRef := framelessBgColorRef
	borderRef := framelessBorderColorRef
	framelessThemeMu.Unlock()
	applyWindowThemeToHwnd(hwnd, isDark, bgRef, borderRef)

	// 修正 go-webview2 SetSize 中 AdjustWindowRect 多加的标题栏高度，并立即触发 WM_NCCALCSIZE + WM_SIZE
	procSetWindowPos.Call(hwnd, 0, 0, 0, winW, winH, swpNoMove|swpNoZOrder|swpNoActivate|swpFrameChange)
}

// Win11 用 DWM 系统圆角（缩放时自动跟随）；Win10 用 DWM 阴影边宽保持柔和边界，不设固定 SetWindowRgn 以免拉伸窗口被裁剪
func roundCorners(hwnd uintptr) {
	pref := int32(2) // DWMWCP_ROUND
	_, _, _ = procDwmSetAttr.Call(hwnd, dwmwaWindowCornerPref, uintptr(unsafe.Pointer(&pref)), 4)
	// 1px 非侵入式 DWM 阴影边距（不侵入顶部客户区，无白条）
	margins := dwmMargins{cxLeftWidth: 0, cxRightWidth: 0, cyTopHeight: 0, cyBottomHeight: 1}
	_, _, _ = procDwmExtendFrameInto.Call(hwnd, uintptr(unsafe.Pointer(&margins)))
}

func toggleMaximizeWindow() bool {
	if mainHwnd == 0 {
		return false
	}
	zoomed, _, _ := procIsZoomed.Call(mainHwnd)
	if zoomed != 0 {
		procShowWindow.Call(mainHwnd, 9) // SW_RESTORE
		return false
	}
	procShowWindow.Call(mainHwnd, 3) // SW_MAXIMIZE
	return true
}

func isWindowMaximized() bool {
	if mainHwnd == 0 {
		return false
	}
	zoomed, _, _ := procIsZoomed.Call(mainHwnd)
	return zoomed != 0
}

// startResize：从自定义无边框窗口 8 个方向（n/s/e/w/ne/nw/se/sw）丝滑拖拽调整大小，严格守住 minWinW × minWinH。
func startResize(edge string) {
	if mainHwnd == 0 || isWindowMaximized() {
		return
	}
	var startPt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&startPt)))
	var startRect winRect
	procGetWindowRect.Call(mainHwnd, uintptr(unsafe.Pointer(&startRect)))

	go func() {
		for i := 0; i < 6000; i++ {
			st, _, _ := procGetAsyncKeyState.Call(0x01)
			if int32(st)&0x8000 == 0 {
				return
			}
			var cur point
			procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
			dx := cur.X - startPt.X
			dy := cur.Y - startPt.Y

			left := startRect.Left
			top := startRect.Top
			right := startRect.Right
			bottom := startRect.Bottom

			switch edge {
			case "e", "ne", "se":
				right = startRect.Right + dx
				if right-left < minWinW {
					right = left + minWinW
				}
			}
			switch edge {
			case "w", "nw", "sw":
				left = startRect.Left + dx
				if right-left < minWinW {
					left = right - minWinW
				}
			}
			switch edge {
			case "s", "se", "sw":
				bottom = startRect.Bottom + dy
				if bottom-top < minWinH {
					bottom = top + minWinH
				}
			}
			switch edge {
			case "n", "ne", "nw":
				top = startRect.Top + dy
				if bottom-top < minWinH {
					top = bottom - minWinH
				}
			}

			w := right - left
			h := bottom - top
			procSetWindowPos.Call(mainHwnd, 0,
				uintptr(left), uintptr(top), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate)
			time.Sleep(10 * time.Millisecond)
		}
	}()
}

// startDrag：按住顶部区域拖动窗口（最大化状态下拖曳自动先还原或忽略）
func startDrag() {
	if mainHwnd == 0 || isWindowMaximized() {
		return
	}
	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	var r winRect
	procGetWindowRect.Call(mainHwnd, uintptr(unsafe.Pointer(&r)))
	dx := int(p.X) - int(r.Left)
	dy := int(p.Y) - int(r.Top)

	go func() {
		for i := 0; i < 3000; i++ {
			st, _, _ := procGetAsyncKeyState.Call(0x01)
			if int32(st)&0x8000 == 0 {
				return
			}
			procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
			procSetWindowPos.Call(mainHwnd, 0,
				uintptr(int(p.X)-dx), uintptr(int(p.Y)-dy), 0, 0, swpNoSize|swpNoZOrder)
			time.Sleep(10 * time.Millisecond)
		}
	}()
}

var _ = os.Getenv
