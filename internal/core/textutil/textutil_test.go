package textutil

import "testing"

func TestTextHelpers(t *testing.T) {
	if FirstNonEmpty("  ", "abc", "def") != "abc" {
		t.Fatal("FirstNonEmpty failed")
	}
	if MaskKey("sk-1234567890abcd") != "sk-123••••abcd" {
		t.Fatalf("unexpected MaskKey: %s", MaskKey("sk-1234567890abcd"))
	}
	if RedactSecrets("Authorization: Bearer tok_123456789 sk-abcdef12345") != "Authorization: Bearer *** sk-***" {
		t.Fatalf("unexpected RedactSecrets")
	}
	if NormalizeGatewayURL("https://relay.example.com/v1/") != "https://relay.example.com" {
		t.Fatalf("unexpected NormalizeGatewayURL")
	}
	if !IsRunningUnderGoTest() {
		t.Fatal("expected IsRunningUnderGoTest=true inside go test")
	}
}
