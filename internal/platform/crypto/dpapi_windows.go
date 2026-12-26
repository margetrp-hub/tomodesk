//go:build windows

package crypto

import (
	"encoding/base64"
	"syscall"
	"unsafe"
)

var (
	crypt32DLL           = syscall.NewLazyDLL("crypt32.dll")
	kernel32DLL          = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtectData = crypt32DLL.NewProc("CryptProtectData")
	procCryptUnprotect   = crypt32DLL.NewProc("CryptUnprotectData")
	procLocalFree        = kernel32DLL.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func newBlob(b []byte) dataBlob {
	if len(b) == 0 {
		return dataBlob{}
	}
	return dataBlob{uint32(len(b)), &b[0]}
}

// VaultConfig configures platform secret storage (unused on Windows DPAPI).
type VaultConfig struct {
	Service string
	Account string
	KeyPath string
}

// Protect encrypts plaintext using the current Windows user's DPAPI context.
func Protect(plain []byte, _ VaultConfig) (string, error) {
	in := newBlob(plain)
	var out dataBlob
	r, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0x1, // CRYPTPROTECT_UI_FORBIDDEN
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return "", err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	buf := unsafe.Slice(out.pbData, out.cbData)
	return base64.StdEncoding.EncodeToString(buf), nil
}

// Unprotect decrypts a base64 DPAPI blob produced by Protect.
func Unprotect(enc string, _ VaultConfig) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return nil, err
	}
	in := newBlob(raw)
	var out dataBlob
	r, _, err := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0x1,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	res := make([]byte, out.cbData)
	copy(res, unsafe.Slice(out.pbData, out.cbData))
	return res, nil
}
