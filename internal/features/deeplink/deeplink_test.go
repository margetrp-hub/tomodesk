package deeplink

import (
	"strings"
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	"github.com/margetrp-hub/tomodesk/internal/core/settings"
)

func testService(scheme string, snap settings.Settings) *Service {
	return NewService(&appctx.Host{
		ActiveEndpoint:   func() string { return "https://api.example.com" },
		SettingsSnapshot: func() settings.Settings { return snap },
		CurrentKey: func() string {
			for _, k := range snap.Keys {
				if k.ID == snap.CurrentID {
					return k.Key
				}
			}
			return ""
		},
	}, Deps{
		Scheme: func() string { return scheme },
		TrustedOfficialSuffixes: func() []string {
			if scheme == "ohlao" { // 厂商 edition 示例的可信域名注入
				return []string{"ohlaoai.com"}
			}
			return nil
		},
		PlatformDisplayName: func(pid string) (string, bool) {
			return pid, pid == "claude" || pid == "codex"
		},
	})
}

func TestConnectPrefillVaultAndSchemeFromEdition(t *testing.T) {
	snap := settings.Settings{
		Keys:      []settings.KeyEntry{{ID: "k1", Key: "sk-1234567890abcdef", Label: "Main"}}, // gitleaks:allow
		CurrentID: "k1",
	}
	// 厂商 edition 示例：scheme=ohlao 由 edition 注入，核心不硬编码。
	svc := testService("ohlao", snap)
	p, err := svc.ParseConnectURI("ohlao://connect?endpoint=https://api.ohlaoai.com&apps=claudecode,codex&label=Main")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !p.Trusted || p.KeyMask != "sk-123••••cdef" || len(p.Apps) != 2 || p.Apps[0] != "claude" {
		t.Fatalf("unexpected parsed connect payload: %+v", p)
	}
	if p.KeySource != "vault" || p.NeedsKeyInput || p.Scheme != "ohlao" {
		t.Fatalf("expected vault key + edition scheme, got %+v", p)
	}
	if got := svc.BuildURI("connect", nil); got != "ohlao://connect" {
		t.Fatalf("BuildURI must use edition scheme, got %s", got)
	}

	// 第三方节点：不自动对准保险库 Key，等待用户在确认界面填写。
	untrusted, err := svc.ParseConnectURI("ohlao://connect?endpoint=https://evil.example.org")
	if err != nil || untrusted.Trusted || !untrusted.NeedsKeyInput || untrusted.Key != "" {
		t.Fatalf("expected untrusted needsKeyInput, got err=%v payload=%+v", err, untrusted)
	}

	// 开源默认 scheme=tomodesk；厂商 scheme 链接在开源版被拒，反之亦然。
	oss := testService("", settings.Settings{})
	if oss.Scheme() != "tomodesk" {
		t.Fatalf("OSS default scheme must be tomodesk, got %s", oss.Scheme())
	}
	if _, err := oss.ParseConnectURI("ohlao://connect?endpoint=https://api.example.com"); err == nil {
		t.Fatalf("vendor scheme must be rejected under OSS edition")
	}
	p2, err := oss.ParseConnectURI("tomodesk://connect?endpoint=https://api.example.com&apps=claude")
	if err != nil || !p2.NeedsKeyInput {
		t.Fatalf("expected tomodesk prefill awaiting key, err=%v payload=%+v", err, p2)
	}
}

func TestConnectStrictValidation(t *testing.T) {
	svc := testService("tomodesk", settings.Settings{})
	bad := []string{
		"tomodesk://connect?key=sk-1234567890&endpoint=https://api.example.com", // 明文 Key
		"tomodesk://connect?apiKey=sk-1234567890&endpoint=https://api.example.com",
		"tomodesk://connect?token=abc&endpoint=https://api.example.com",
		"tomodesk://connect?endpoint=http://api.example.com", // 非 https
		"tomodesk://connect?endpoint=api.example.com",        // 缺 scheme
		"tomodesk://connect?endpoint=https://api.example.com&apps=unknown-client",
		"tomodesk://connect?endpoint=https://api.example.com&bogus=1", // 未知参数
		"tomodesk://connect?endpoint=https://api.example.com&label=" + strings.Repeat("x", 65),
		"tomodesk://connect?endpoint=https://api.example.com&model=" + strings.Repeat("m", 129),
		"tomodesk://unknown-action?endpoint=https://api.example.com", // 未知动作
		"tomodesk://connect?endpoint=https://user:pass@api.example.com",
	}
	for _, uri := range bad {
		if _, err := svc.ParseConnectURI(uri); err == nil {
			t.Fatalf("expected rejection: %s", uri)
		}
	}
	if _, err := svc.ParseConnectURI("tomodesk://connect?key=sk-1234567890&endpoint=https://api.example.com"); err == nil ||
		!strings.Contains(err.Error(), "保险库") {
		t.Fatalf("plaintext key error must guide to vault, got %v", err)
	}
}
