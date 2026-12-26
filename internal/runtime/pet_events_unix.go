//go:build !windows

package runtime

// playWAVBytesNative 在 macOS / Linux 下安全静音降级（零外部子进程调用）。
func playWAVBytesNative(_ []byte) bool {
	return false
}
