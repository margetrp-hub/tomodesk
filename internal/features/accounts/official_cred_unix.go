//go:build !windows

package accounts

// readGenericWinCredential 在非 Windows 平台优雅降级为文件快照。
func readGenericWinCredential(target string) ([]byte, bool) {
	return nil, false
}

// writeGenericWinCredential 在非 Windows 平台优雅降级为空操作。
func writeGenericWinCredential(target string, blob []byte) error {
	return nil
}
