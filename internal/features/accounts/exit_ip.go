package accounts

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

var (
	DefaultExitIPTraceURL         = "https://claude.ai/cdn-cgi/trace"
	DefaultExitIPFallbackTraceURL = "https://www.cloudflare.com/cdn-cgi/trace"
)

// HandleOfficialAccountsExitIP performs a privacy-safe outbound IP check via Cloudflare /cdn-cgi/trace.
// Strictly zero account credentials, cookies, or tokens are transmitted.
func (s *Service) HandleOfficialAccountsExitIP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	urls := []string{DefaultExitIPTraceURL, DefaultExitIPFallbackTraceURL}
	client := &http.Client{Timeout: 6 * time.Second}

	var lastErr string
	for _, traceURL := range urls {
		start := time.Now()
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, traceURL, nil)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		req.Header.Set("User-Agent", "OHLAO-Assistant/1.0")
		resp, err := client.Do(req)
		ms := time.Since(start).Milliseconds()
		if err != nil {
			lastErr = err.Error()
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || len(raw) == 0 {
			lastErr = "HTTP " + http.StatusText(resp.StatusCode)
			continue
		}
		kv := map[string]string{}
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if k, v, ok := strings.Cut(line, "="); ok {
				kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		if kv["ip"] == "" {
			lastErr = "响应缺少出口 IP 字段"
			continue
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        true,
			"ip":        kv["ip"],
			"loc":       kv["loc"],
			"colo":      kv["colo"],
			"warp":      kv["warp"],
			"tls":       kv["tls"],
			"host":      kv["h"],
			"latencyMs": ms,
		})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    false,
		"error": "出口 IP 探测失败：" + lastErr,
	})
}
