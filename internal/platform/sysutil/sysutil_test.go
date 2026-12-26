package sysutil

import "testing"

func TestHiddenCmdAndAppData(t *testing.T) {
	cmd := HiddenCmd("echo", "hi")
	if cmd == nil || len(cmd.Args) != 2 {
		t.Fatalf("unexpected HiddenCmd: %+v", cmd)
	}
	_ = NoConsoleCmd("echo", "hi")
	_ = NewConsoleCmd("echo", "hi")
	t.Setenv("APPDATA", t.TempDir())
	if AppDataDir() == "" {
		t.Fatal("expected non-empty AppDataDir")
	}
}
