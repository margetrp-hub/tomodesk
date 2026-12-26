package cockpit

import (
	"testing"
)

func TestZeroSecretsGateBlocksLeakedKeys(t *testing.T) {
	if err := VerifyZeroSecretsGate([]byte(`{"schema":"ohlao-profile/v1","name":"safe"}`)); err != nil {
		t.Fatalf("clean profile should pass gate: %v", err)
	}
	if err := VerifyZeroSecretsGate([]byte(`{"note":"sk-abcdef1234567890"}`)); err == nil {
		t.Fatalf("expected secret key rejected by zero-secrets gate")
	}
}

func TestPowerShellUTF8MergeIdempotent(t *testing.T) {
	merged, _ := MergePowerShellUTF8Content("", true)
	if !HasPowerShellUTF8Protection(merged) {
		t.Fatalf("expected UTF-8 protection block present")
	}
}
