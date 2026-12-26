//go:build windows

package runtime

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	winmmDLL       = syscall.NewLazyDLL("winmm.dll")
	procPlaySoundW = winmmDLL.NewProc("PlaySoundW")
)

const (
	winmmSndSync      = 0x0000
	winmmSndNoDefault = 0x0002
	winmmSndMemory    = 0x0004
)

// playWAVBytesNative 通过 winmm.dll PlaySoundW 直接播放内存中的 RIFF/WAVE 字节流。
// 零临时文件、零外部子进程、零 CMD 黑框闪烁；使用 SND_SYNC + runtime.KeepAlive 确保内存缓冲区生命周期安全。
func playWAVBytesNative(wav []byte) bool {
	if len(wav) < 44 {
		return false
	}
	if err := procPlaySoundW.Find(); err != nil {
		return false
	}
	ret, _, _ := procPlaySoundW.Call(
		uintptr(unsafe.Pointer(&wav[0])),
		0,
		uintptr(winmmSndMemory|winmmSndSync|winmmSndNoDefault),
	)
	runtime.KeepAlive(wav)
	return ret != 0
}
