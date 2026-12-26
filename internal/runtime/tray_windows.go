//go:build windows

package runtime

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmUser        = 0x0400
	wmTrayIcon    = wmUser + 42
	wmLButtonUp   = 0x0202
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205
	nimAdd        = 0x00000000
	nimModify     = 0x00000001
	nimDelete     = 0x00000002
	nifMessage          = 0x00000001
	nifIcon             = 0x00000002
	nifTip              = 0x00000004
	nifInfo             = 0x00000010
	niifInfo            = 0x00000001
	ninBalloonUserClick = wmUser + 5
	mfString      = 0x00000000
	mfSeparator   = 0x00000800
	tpmBottomAlign = 0x0020
	tpmLeftAlign   = 0x0000
	tpmRightButton = 0x0002

	trayCmdOpen      = 1001
	trayCmdQuick     = 1002
	trayCmdDoctor    = 1003
	trayCmdReinject  = 1004
	trayCmdQuit      = 1005
	trayCmdPalette   = 1006
)

var (
	kernel32DLL         = syscall.NewLazyDLL("kernel32.dll")
	procGetModuleHandle = kernel32DLL.NewProc("GetModuleHandleW")

	procRegisterClassExW    = u32.NewProc("RegisterClassExW")
	procCreateWindowExW     = u32.NewProc("CreateWindowExW")
	procDefWindowProcW      = u32.NewProc("DefWindowProcW")
	procGetMessageW         = u32.NewProc("GetMessageW")
	procTranslateMessage    = u32.NewProc("TranslateMessage")
	procDispatchMessageW    = u32.NewProc("DispatchMessageW")
	procPostMessageW        = u32.NewProc("PostMessageW")
	procPostQuitMessage     = u32.NewProc("PostQuitMessage")
	procDestroyWindow       = u32.NewProc("DestroyWindow")
	procLoadIconW           = u32.NewProc("LoadIconW")
	procCreatePopupMenu     = u32.NewProc("CreatePopupMenu")
	procAppendMenuW         = u32.NewProc("AppendMenuW")
	procTrackPopupMenu      = u32.NewProc("TrackPopupMenu")
	procDestroyMenu         = u32.NewProc("DestroyMenu")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")

	trayMu      sync.Mutex
	trayHwnd    uintptr
	trayActive  bool
	trayStarted bool
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

func startSystemTray() {
	trayMu.Lock()
	if trayStarted {
		trayMu.Unlock()
		return
	}
	trayStarted = true
	trayMu.Unlock()

	go runTrayMessageLoop()
}

func stopSystemTray() {
	trayMu.Lock()
	hwnd := trayHwnd
	active := trayActive
	trayActive = false
	trayHwnd = 0
	trayMu.Unlock()

	if active && hwnd != 0 {
		var nid notifyIconDataW
		nid.cbSize = uint32(unsafe.Sizeof(nid))
		nid.hWnd = hwnd
		nid.uID = 1
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		procPostMessageW.Call(hwnd, wmDestroy, 0, 0)
	}
}

func copyUTF16Fixed(dst []uint16, s string) {
	if len(dst) <= 1 {
		return
	}
	var clean []rune
	for _, r := range s {
		if r != 0 {
			clean = append(clean, r)
		}
	}
	if len(clean) == 0 {
		return
	}
	u16, err := syscall.UTF16FromString(string(clean))
	if err != nil || len(u16) == 0 {
		return
	}
	if u16[len(u16)-1] == 0 {
		u16 = u16[:len(u16)-1]
	}
	maxUnits := len(dst) - 1
	if len(u16) > maxUnits {
		u16 = u16[:maxUnits]
		if len(u16) > 0 && u16[len(u16)-1] >= 0xD800 && u16[len(u16)-1] <= 0xDBFF {
			u16 = u16[:len(u16)-1]
		}
	}
	copy(dst[:maxUnits], u16)
}

func notifyTrayBalloon(title, info string) {
	if info == "" {
		return
	}
	if title == "" {
		title = windowTitle
	}
	trayMu.Lock()
	hwnd := trayHwnd
	active := trayActive
	trayMu.Unlock()
	if !active || hwnd == 0 {
		return
	}

	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifInfo
	nid.dwInfoFlags = niifInfo
	copyUTF16Fixed(nid.szInfoTitle[:], title)
	copyUTF16Fixed(nid.szInfo[:], info)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func runTrayMessageLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandle.Call(0)
	clsName, _ := syscall.UTF16PtrFromString("OHLAOAssistantTrayWindowClass")
	winName, _ := syscall.UTF16PtrFromString("OHLAOAssistantTray")

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(trayWndProc),
		hInstance:     hInst,
		lpszClassName: clsName,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(winName)),
		0, 0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}

	hIcon, _, _ := procLoadIconW.Call(hInst, 1) // IDI_APP_ICON = 1 (from app.rc)
	if hIcon == 0 {
		hIcon, _, _ = procLoadIconW.Call(0, 32512) // IDI_APPLICATION
	}

	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayIcon
	nid.hIcon = hIcon
	tipUTF16, _ := syscall.UTF16FromString("OHLAO 助手 — 单击打开快捷切组面板")
	copy(nid.szTip[:], tipUTF16)

	ok, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if ok == 0 {
		procDestroyWindow.Call(hwnd)
		return
	}

	trayMu.Lock()
	trayHwnd = hwnd
	trayActive = true
	trayMu.Unlock()

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func showTrayContextMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	addItem := func(id uintptr, label string) {
		p, _ := syscall.UTF16PtrFromString(label)
		procAppendMenuW.Call(menu, mfString, id, uintptr(unsafe.Pointer(p)))
	}
	addItem(trayCmdPalette, "全局命令面板 (Ctrl+Shift+O)")
	addItem(trayCmdQuick, "快捷面板（实时余额与一键切组）")
	addItem(trayCmdOpen, "打开 OHLAO 主工作台")
	addItem(trayCmdDoctor, "运行环境一键体检（Doctor）")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	addItem(trayCmdReinject, "重注 Antigravity 主题与通道守护")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	addItem(trayCmdQuit, "彻底退出 OHLAO 助手")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(menu, tpmLeftAlign|tpmBottomAlign|tpmRightButton, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmTrayIcon:
		switch uint32(lParam) {
		case wmLButtonUp, wmLButtonDbl, ninBalloonUserClick:
			focusMainWindow()
			broadcastRawEvent(`{"trayAction":"quick"}`)
		case wmRButtonUp:
			showTrayContextMenu(hwnd)
		}
		return 0
	case wmCommand:
		switch uint32(wParam) & 0xFFFF {
		case trayCmdPalette:
			focusMainWindow()
			broadcastRawEvent(`{"trayAction":"palette"}`)
		case trayCmdOpen:
			focusMainWindow()
			broadcastRawEvent(`{"trayAction":"main"}`)
		case trayCmdQuick:
			focusMainWindow()
			broadcastRawEvent(`{"trayAction":"quick"}`)
		case trayCmdDoctor:
			focusMainWindow()
			broadcastRawEvent(`{"trayAction":"doctor"}`)
		case trayCmdReinject:
			go func() {
				defer emitDone()
				runThemeInstall()
			}()
		case trayCmdQuit:
			stopSystemTray()
			cleanupRuntimeInstance()
			quitAppNow()
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}
