//go:build windows

package runtime

import (
	"fmt"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestFramelessStripFrameZeroTopWhiteBar(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandle.Call(0)
	clsName, err := syscall.UTF16PtrFromString(fmt.Sprintf("OhlaoFramelessTest_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatal(err)
	}
	titlePtr, err := syscall.UTF16PtrFromString("OHLAO Frameless Geometry Test")
	if err != nil {
		t.Fatal(err)
	}

	baseWndProc := syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
		return ret
	})

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   baseWndProc,
		hInstance:     hInst,
		lpszClassName: clsName,
	}
	atom, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		t.Fatalf("RegisterClassExW failed: %v", callErr)
	}

	// 创建一个位于屏幕外的真实 WS_OVERLAPPEDWINDOW (0x00CF0000)，复现 go-webview2 的初始状态
	hwnd, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(titlePtr)),
		0x00CF0000, // WS_OVERLAPPEDWINDOW
		uintptr(0xFFFFD8F0),
		uintptr(0xFFFFD8F0),
		winW,
		winH,
		0,
		0,
		hInst,
		0,
	)
	if hwnd == 0 {
		t.Fatalf("CreateWindowExW failed: %v", createErr)
	}
	defer func() {
		procDestroyWindow.Call(hwnd)
	}()

	// 应用 v2.6.0 stripFrame（挂载 WM_NCCALCSIZE 子类化 + 去除 WS_CAPTION + 触发 SWP_FRAMECHANGED）
	stripFrame(hwnd)

	var wRect, cRect winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wRect))); ok == 0 {
		t.Fatalf("GetWindowRect failed")
	}
	if ok, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cRect))); ok == 0 {
		t.Fatalf("GetClientRect failed")
	}

	winWidth := wRect.Right - wRect.Left
	winHeight := wRect.Bottom - wRect.Top
	cliWidth := cRect.Right - cRect.Left
	cliHeight := cRect.Bottom - cRect.Top

	diffW := winWidth - cliWidth
	diffH := winHeight - cliHeight
	if diffW != 0 || diffH != 0 {
		t.Fatalf("expected 0px non-client frame after stripFrame, got window=%dx%d client=%dx%d (diffW=%d diffH=%d)",
			winWidth, winHeight, cliWidth, cliHeight, diffW, diffH)
	}
	if cliWidth != winW || cliHeight != winH {
		t.Fatalf("expected exact client size %dx%d, got %dx%d", winW, winH, cliWidth, cliHeight)
	}

	// 验证 DWM 主题色转换与动态写入不崩溃（BGR 顺序严格核对）
	if got := hexToWinColorRef("#FAFAFA", 0); got != 0x00FAFAFA {
		t.Fatalf("unexpected BGR colorref for #FAFAFA: 0x%08X", got)
	}
	if got := hexToWinColorRef("#1B1C20", 0); got != 0x00201C1B {
		t.Fatalf("unexpected BGR colorref for #1B1C20: 0x%08X", got)
	}
	if got := hexToWinColorRef("#E4E4E7", 0); got != 0x00E7E4E4 {
		t.Fatalf("unexpected BGR colorref for #E4E4E7: 0x%08X", got)
	}
	applyWindowThemeToHwnd(hwnd, true, hexToWinColorRef("#17181C", 0), hexToWinColorRef("#2A2D33", 0))
	applyWindowThemeToHwnd(hwnd, false, hexToWinColorRef("#FAFAFA", 0), hexToWinColorRef("#E4E4E7", 0))

	// 验证最大化状态下 WM_NCCALCSIZE 将客户区精准约束在显示器工作区 mi.rcWork 内（不溢出 8px 缩放边框）
	procShowWindow.Call(hwnd, 3) // SW_MAXIMIZE
	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChange)

	hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if hMon != 0 {
		var mi monitorInfo
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		if ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			var maxClient winRect
			procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&maxClient)))
			workW := mi.rcWork.Right - mi.rcWork.Left
			workH := mi.rcWork.Bottom - mi.rcWork.Top
			maxCliW := maxClient.Right - maxClient.Left
			maxCliH := maxClient.Bottom - maxClient.Top
			if maxCliW != workW || maxCliH != workH {
				t.Fatalf("expected maximized client rect to match monitor rcWork %dx%d, got %dx%d",
					workW, workH, maxCliW, maxCliH)
			}
		}
	}
	procShowWindow.Call(hwnd, 0) // SW_HIDE
}

func TestFramelessMaximizeRespectsMonitorWorkArea(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandle.Call(0)
	clsName, err := syscall.UTF16PtrFromString(fmt.Sprintf("OhlaoMaxWorkAreaTest_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatal(err)
	}
	titlePtr, err := syscall.UTF16PtrFromString("OHLAO Maximize WorkArea Test")
	if err != nil {
		t.Fatal(err)
	}

	baseWndProc := syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
		return ret
	})

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   baseWndProc,
		hInstance:     hInst,
		lpszClassName: clsName,
	}
	if atom, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		t.Fatalf("RegisterClassExW failed: %v", callErr)
	}

	hwnd, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(titlePtr)),
		0x00CF0000, // WS_OVERLAPPEDWINDOW
		100,
		100,
		winW,
		winH,
		0,
		0,
		hInst,
		0,
	)
	if hwnd == 0 {
		t.Fatalf("CreateWindowExW failed: %v", createErr)
	}
	defer func() {
		procShowWindow.Call(hwnd, 0)
		procDestroyWindow.Call(hwnd)
	}()

	stripFrame(hwnd)
	procShowWindow.Call(hwnd, 3) // SW_MAXIMIZE
	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChange)

	hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if hMon == 0 {
		t.Fatalf("MonitorFromWindow returned 0")
	}
	var mi monitorInfo
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	if ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		t.Fatalf("GetMonitorInfoW failed")
	}

	var wRect, cRect winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wRect))); ok == 0 {
		t.Fatalf("GetWindowRect failed")
	}
	if ok, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cRect))); ok == 0 {
		t.Fatalf("GetClientRect failed")
	}

	workW := mi.rcWork.Right - mi.rcWork.Left
	workH := mi.rcWork.Bottom - mi.rcWork.Top
	winWidth := wRect.Right - wRect.Left
	winHeight := wRect.Bottom - wRect.Top
	cliWidth := cRect.Right - cRect.Left
	cliHeight := cRect.Bottom - cRect.Top

	if wRect.Bottom > mi.rcWork.Bottom {
		t.Fatalf("maximized window overlapped taskbar: win.Bottom=%d > rcWork.Bottom=%d (rcMonitor.Bottom=%d)",
			wRect.Bottom, mi.rcWork.Bottom, mi.rcMonitor.Bottom)
	}
	if wRect != mi.rcWork {
		t.Fatalf("expected maximized WindowRect == rcWork %+v, got %+v", mi.rcWork, wRect)
	}
	if winWidth != workW || winHeight != workH || cliWidth != workW || cliHeight != workH {
		t.Fatalf("expected win=%dx%d and cli=%dx%d to equal rcWork=%dx%d",
			winWidth, winHeight, cliWidth, cliHeight, workW, workH)
	}
}
