package accounts

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleOfficialAccountsExitIP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("exit-ip probe must never transmit cookies or auth headers")
		}
		_, _ = w.Write([]byte("h=claude.ai\nip=203.0.113.42\nloc=US\ncolo=SJC\nwarp=off\ntls=TLSv1.3\n"))
	}))
	defer srv.Close()

	prevPrimary := DefaultExitIPTraceURL
	prevFallback := DefaultExitIPFallbackTraceURL
	DefaultExitIPTraceURL = srv.URL
	DefaultExitIPFallbackTraceURL = srv.URL
	t.Cleanup(func() {
		DefaultExitIPTraceURL = prevPrimary
		DefaultExitIPFallbackTraceURL = prevFallback
	})

	svc := &Service{}
	rec := httptest.NewRecorder()
	svc.HandleOfficialAccountsExitIP(rec, httptest.NewRequest(http.MethodGet, "/api/official-accounts/exit-ip?platform=claude", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", rec.Code)
	}
	var out struct {
		OK   bool   `json:"ok"`
		IP   string `json:"ip"`
		Loc  string `json:"loc"`
		Colo string `json:"colo"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !out.OK || out.IP != "203.0.113.42" || out.Loc != "US" || out.Colo != "SJC" {
		t.Fatalf("unexpected exit-ip response: %s", rec.Body.String())
	}
}
