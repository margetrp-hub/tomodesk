//go:build windows

package runtime

import "testing"

func TestHiddenCmdFlags(t *testing.T) {
	hc := hiddenCmd("cmd", "/c", "echo")
	if hc.SysProcAttr == nil || !hc.SysProcAttr.HideWindow || hc.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("expected hiddenCmd to set HideWindow=true and CREATE_NO_WINDOW, got %+v", hc.SysProcAttr)
	}
	nc := noConsoleCmd("powershell", "-NoProfile")
	if nc.SysProcAttr == nil || nc.SysProcAttr.HideWindow || nc.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("expected noConsoleCmd to set HideWindow=false and CREATE_NO_WINDOW, got %+v", nc.SysProcAttr)
	}
}
