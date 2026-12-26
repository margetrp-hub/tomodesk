package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSingleInstanceFocusRunningInstanceIPC(t *testing.T) {
	tmpAppData := t.TempDir()
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("XDG_CONFIG_HOME", tmpAppData)

	focused := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/window/focus" && r.Method == http.MethodPost && r.Header.Get("X-AG-Token") == "tok-single-test" {
			focused = true
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	inst := runtimeInstance{
		PID:       os.Getpid() + 99999,
		Addr:      addr,
		Token:     "tok-single-test",
		StartedAt: time.Now().Unix(),
	}
	b, _ := json.Marshal(inst)
	p := runtimeInstancePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}

	if !focusRunningInstance() {
		t.Fatalf("expected focusRunningInstance() to wake live instance")
	}
	if !focused {
		t.Fatalf("expected POST /api/window/focus to be invoked")
	}

	// Self PID must not trigger self-focus
	inst.PID = os.Getpid()
	b2, _ := json.Marshal(inst)
	_ = os.WriteFile(p, b2, 0o600)
	if focusRunningInstance() {
		t.Fatalf("expected focusRunningInstance() to ignore current PID")
	}
}

func TestSingleInstanceOSLockPreventsDuplicate(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows named mutex test")
	}
	name := fmt.Sprintf(`Local\OHLAOAssistantTestMutex_%d`, time.Now().UnixNano())
	ok1, rel1 := acquireSingleInstanceLockNamed(name)
	if !ok1 || rel1 == nil {
		t.Fatalf("first mutex acquire failed")
	}
	ok2, _ := acquireSingleInstanceLockNamed(name)
	if ok2 {
		rel1()
		t.Fatalf("second concurrent mutex acquire must be blocked")
	}
	rel1()

	ok3, rel3 := acquireSingleInstanceLockNamed(name)
	if !ok3 || rel3 == nil {
		t.Fatalf("re-acquire after release failed")
	}
	rel3()
}
