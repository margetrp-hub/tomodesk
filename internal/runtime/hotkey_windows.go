//go:build windows

package runtime

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	wmHotkey       = 0x0312
	wmHotkeyApply  = wmUser + 91
	wmHotkeyStop   = wmUser + 92
	modControl     = 0x0002
	modShift       = 0x0004
	modNoRepeat    = 0x4000
	vkKeyO         = 0x4F
	globalHotkeyID = 0x4F48
	hwndMessage    = ^uintptr(2) // HWND_MESSAGE = (HWND)-3
)

type hotkeyApplyReq struct {
	enable bool
	reply  chan bool
}

var (
	procRegisterHotKey   = u32.NewProc("RegisterHotKey")
	procUnregisterHotKey = u32.NewProc("UnregisterHotKey")

	hotkeyWinMu      sync.Mutex
	hotkeyLoopActive bool
	hotkeyHwnd       uintptr
	hotkeyRegistered bool
	hotkeyReqCh      chan hotkeyApplyReq
	hotkeyDoneCh     chan struct{}
	hotkeyClassOnce  sync.Once
)

func registerHotkeyWindowClass(hInst uintptr, clsName *uint16) {
	hotkeyClassOnce.Do(func() {
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   syscall.NewCallback(hotkeyWndProc),
			hInstance:     hInst,
			lpszClassName: clsName,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})
}

func ensureHotkeyLoopRunning() (uintptr, chan hotkeyApplyReq, bool) {
	hotkeyWinMu.Lock()
	if hotkeyLoopActive && hotkeyHwnd != 0 {
		h := hotkeyHwnd
		ch := hotkeyReqCh
		hotkeyWinMu.Unlock()
		return h, ch, true
	}
	reqCh := make(chan hotkeyApplyReq, 8)
	doneCh := make(chan struct{})
	readyCh := make(chan uintptr, 1)
	hotkeyReqCh = reqCh
	hotkeyDoneCh = doneCh
	hotkeyLoopActive = true
	hotkeyWinMu.Unlock()

	go runHotkeyMessageLoop(reqCh, readyCh, doneCh)

	select {
	case hwnd := <-readyCh:
		if hwnd == 0 {
			return 0, nil, false
		}
		return hwnd, reqCh, true
	case <-time.After(1500 * time.Millisecond):
		return 0, nil, false
	}
}

func runHotkeyMessageLoop(reqCh chan hotkeyApplyReq, readyCh chan uintptr, doneCh chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(doneCh)

	hInst, _, _ := procGetModuleHandle.Call(0)
	clsName, _ := syscall.UTF16PtrFromString("OHLAOAssistantHotkeyMsgClass")
	winName, _ := syscall.UTF16PtrFromString("OHLAOAssistantHotkeyMsg")
	registerHotkeyWindowClass(hInst, clsName)

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(winName)),
		0, 0, 0, 0, 0,
		hwndMessage, 0, hInst, 0,
	)
	if hwnd == 0 {
		hotkeyWinMu.Lock()
		hotkeyLoopActive = false
		hotkeyHwnd = 0
		hotkeyRegistered = false
		hotkeyWinMu.Unlock()
		readyCh <- 0
		return
	}

	hotkeyWinMu.Lock()
	hotkeyHwnd = hwnd
	hotkeyWinMu.Unlock()
	readyCh <- hwnd

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	hotkeyWinMu.Lock()
	if hotkeyRegistered {
		procUnregisterHotKey.Call(hwnd, globalHotkeyID)
		hotkeyRegistered = false
	}
	if hotkeyHwnd == hwnd {
		hotkeyHwnd = 0
		hotkeyLoopActive = false
	}
	hotkeyWinMu.Unlock()
}

func drainHotkeyApplyRequests(hwnd uintptr) {
	hotkeyWinMu.Lock()
	ch := hotkeyReqCh
	hotkeyWinMu.Unlock()
	if ch == nil {
		return
	}
	for {
		select {
		case req := <-ch:
			hotkeyWinMu.Lock()
			wasReg := hotkeyRegistered
			hotkeyWinMu.Unlock()
			if wasReg {
				procUnregisterHotKey.Call(hwnd, globalHotkeyID)
			}
			nowReg := false
			if req.enable {
				r1, _, _ := procRegisterHotKey.Call(hwnd, globalHotkeyID, modControl|modShift|modNoRepeat, vkKeyO)
				if r1 == 0 {
					r1, _, _ = procRegisterHotKey.Call(hwnd, globalHotkeyID, modControl|modShift, vkKeyO)
				}
				nowReg = r1 != 0
			}
			hotkeyWinMu.Lock()
			hotkeyRegistered = nowReg
			hotkeyWinMu.Unlock()
			if req.reply != nil {
				req.reply <- nowReg
			}
		default:
			return
		}
	}
}

func hotkeyWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmHotkey:
		if wParam == globalHotkeyID {
			go func() {
				focusMainWindow()
				broadcastRawEvent(`{"trayAction":"palette"}`)
			}()
		}
		return 0
	case wmHotkeyApply:
		drainHotkeyApplyRequests(hwnd)
		return 0
	case wmHotkeyStop:
		hotkeyWinMu.Lock()
		if hotkeyRegistered {
			procUnregisterHotKey.Call(hwnd, globalHotkeyID)
			hotkeyRegistered = false
		}
		hotkeyWinMu.Unlock()
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func platformApplyGlobalHotkey(enable bool) (supported bool, registered bool, note string) {
	if !enable {
		hotkeyWinMu.Lock()
		active := hotkeyLoopActive && hotkeyHwnd != 0
		hotkeyWinMu.Unlock()
		if active {
			if hwnd, ch, ok := ensureHotkeyLoopRunning(); ok {
				reply := make(chan bool, 1)
				ch <- hotkeyApplyReq{enable: false, reply: reply}
				procPostMessageW.Call(hwnd, wmHotkeyApply, 0, 0)
				select {
				case <-reply:
				case <-time.After(800 * time.Millisecond):
				}
			}
		}
		return true, false, "系统全局热键已关闭（仍可在助手窗口内按 Ctrl+K 打开命令面板）"
	}

	hwnd, ch, ok := ensureHotkeyLoopRunning()
	if !ok || hwnd == 0 || ch == nil {
		return true, false, "当前桌面会话未创建热键消息窗口，已静默降级（窗口内 Ctrl+K 仍可用）"
	}
	reply := make(chan bool, 1)
	ch <- hotkeyApplyReq{enable: true, reply: reply}
	procPostMessageW.Call(hwnd, wmHotkeyApply, 0, 0)

	regOK := false
	select {
	case regOK = <-reply:
	case <-time.After(1200 * time.Millisecond):
	}
	if regOK {
		return true, true, "已就绪：在任意桌面窗口按 Ctrl+Shift+O 即可打开 OHLAO 全局命令面板"
	}
	return true, false, "Ctrl+Shift+O 当前已被其他程序占用，已自动静默降级（窗口内 Ctrl+K 仍可随时呼出）"
}

func platformHotkeyStatus() (supported bool, registered bool) {
	hotkeyWinMu.Lock()
	defer hotkeyWinMu.Unlock()
	return true, hotkeyLoopActive && hotkeyRegistered
}

func platformStopGlobalHotkey() {
	hotkeyWinMu.Lock()
	hwnd := hotkeyHwnd
	active := hotkeyLoopActive
	doneCh := hotkeyDoneCh
	hotkeyWinMu.Unlock()

	if !active || hwnd == 0 {
		return
	}
	procPostMessageW.Call(hwnd, wmHotkeyStop, 0, 0)
	if doneCh != nil {
		select {
		case <-doneCh:
		case <-time.After(500 * time.Millisecond):
		}
	}
}
