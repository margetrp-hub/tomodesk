//go:build windows

package accounts

import (
	"syscall"
	"unsafe"
)

const (
	winCredTypeGeneric         = 1
	winCredPersistLocalMachine = 2
	winCredPersistEnterprise   = 3
)

type winCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

var (
	advapi32DLL       = syscall.NewLazyDLL("advapi32.dll")
	procCredReadW     = advapi32DLL.NewProc("CredReadW")
	procCredWriteW    = advapi32DLL.NewProc("CredWriteW")
	procCredFree      = advapi32DLL.NewProc("CredFree")
	kernel32DLL       = syscall.NewLazyDLL("kernel32.dll")
	procRtlMoveMemory = kernel32DLL.NewProc("RtlMoveMemory")
)

// readGenericWinCredential 通过纯 Win32 advapi32.dll CredReadW 读取通用凭据（零 LOLBins）。
func readGenericWinCredential(target string) ([]byte, bool) {
	if target == "" {
		return nil, false
	}
	tPtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return nil, false
	}
	var credPtr uintptr
	r1, _, _ := procCredReadW.Call(
		uintptr(unsafe.Pointer(tPtr)),
		uintptr(winCredTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&credPtr)),
	)
	if r1 == 0 || credPtr == 0 {
		return nil, false
	}
	defer procCredFree.Call(credPtr)

	var cred winCredential
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&cred)), credPtr, unsafe.Sizeof(cred))
	if cred.CredentialBlobSize == 0 || cred.CredentialBlob == nil {
		return []byte{}, true
	}
	if cred.CredentialBlobSize > 4<<20 {
		return nil, false
	}
	out := make([]byte, cred.CredentialBlobSize)
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&out[0])), uintptr(unsafe.Pointer(cred.CredentialBlob)), uintptr(cred.CredentialBlobSize))
	return out, true
}

// writeGenericWinCredential 通过纯 Win32 advapi32.dll CredWriteW 写入通用凭据（零 LOLBins）。
func writeGenericWinCredential(target string, blob []byte) error {
	if target == "" {
		return nil
	}
	tPtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	cred := winCredential{
		Type:               winCredTypeGeneric,
		TargetName:         tPtr,
		CredentialBlobSize: uint32(len(blob)),
		Persist:            winCredPersistLocalMachine,
	}
	if len(blob) > 0 {
		cred.CredentialBlob = &blob[0]
	}
	r1, _, callErr := procCredWriteW.Call(uintptr(unsafe.Pointer(&cred)), 0)
	if r1 == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return callErr
		}
		return syscall.EINVAL
	}
	return nil
}
