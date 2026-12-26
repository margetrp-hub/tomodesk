package safetyguard

import "testing"

func TestSafetyGuardEvaluateAndHookExtract(t *testing.T) {
	res := Evaluate("rm -rf /", Config{}, "TomoDesk")
	if !res.Blocked || res.RuleID != "rm-root-or-home" {
		t.Fatalf("expected rm -rf / blocked, got %+v", res)
	}
	resSafe := Evaluate("git status", Config{}, "TomoDesk")
	if resSafe.Blocked {
		t.Fatalf("expected git status allowed, got %+v", resSafe)
	}
	resAllow := Evaluate("git push --force origin feat", Config{Allowlist: []string{"origin feat"}}, "TomoDesk")
	if resAllow.Blocked {
		t.Fatalf("expected allowlisted command allowed, got %+v", resAllow)
	}
	cmd, client := ExtractCommandFromHookStdin([]byte(`{"tool_name":"Bash","tool_input":{"command":"DROP TABLE users"}}`))
	if cmd != "DROP TABLE users" || client != "claude" {
		t.Fatalf("unexpected hook extract: cmd=%q client=%q", cmd, client)
	}
}
