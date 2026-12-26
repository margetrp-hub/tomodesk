//go:build !windows

package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// VaultConfig configures Keychain & local 0600 AES-256 key fallback on Unix.
type VaultConfig struct {
	Service string
	Account string
	KeyPath string
}

func getOrCreateVaultKey(cfg VaultConfig) ([]byte, error) {
	account := strings.TrimSpace(cfg.Account)
	if account == "" {
		account = "vault-key"
	}
	if runtime.GOOS == "darwin" && os.Getenv("AG_DISABLE_KEYCHAIN") == "" && strings.TrimSpace(cfg.Service) != "" {
		if out, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", cfg.Service, "-a", account, "-w").Output(); err == nil {
			if key, derr := hex.DecodeString(strings.TrimSpace(string(out))); derr == nil && len(key) == 32 {
				return key, nil
			}
		}
	}
	if raw, err := os.ReadFile(cfg.KeyPath); err == nil {
		if key, derr := hex.DecodeString(strings.TrimSpace(string(raw))); derr == nil && len(key) == 32 {
			return key, nil
		}
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	hexKey := hex.EncodeToString(key)
	keyDir := filepath.Dir(cfg.KeyPath)
	if runtime.GOOS == "darwin" && os.Getenv("AG_DISABLE_KEYCHAIN") == "" && strings.TrimSpace(cfg.Service) != "" {
		if err := exec.Command("/usr/bin/security", "add-generic-password", "-U", "-s", cfg.Service, "-a", account, "-w", hexKey).Run(); err == nil {
			_ = os.MkdirAll(keyDir, 0o700)
			_ = os.WriteFile(cfg.KeyPath, []byte(hexKey+"\n"), 0o600)
			return key, nil
		}
	}
	if err := os.MkdirAll(keyDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(cfg.KeyPath, []byte(hexKey+"\n"), 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

// Protect encrypts plaintext with AES-256-GCM using the user's Keychain / 0600 vault key.
func Protect(plain []byte, cfg VaultConfig) (string, error) {
	key, err := getOrCreateVaultKey(cfg)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plain, nil)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

// Unprotect decrypts a "v1:" AES-256-GCM payload created by Protect.
func Unprotect(enc string, cfg VaultConfig) ([]byte, error) {
	enc = strings.TrimSpace(enc)
	if !strings.HasPrefix(enc, "v1:") {
		return nil, fmt.Errorf("unsupported cipher format")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, "v1:"))
	if err != nil {
		return nil, err
	}
	key, err := getOrCreateVaultKey(cfg)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return nil, fmt.Errorf("ciphertext too short")
	}
	return gcm.Open(nil, raw[:ns], raw[ns:], nil)
}
