package platforms

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ohlao/tomodesk/internal/core/fsutil"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
)

var codexContextWindowRe = regexp.MustCompile(`(?m)^model_context_window\s*=\s*(\d+)`)

func CustomPlatformExecutable(id string) string {
	if host == nil || host.SettingsSnapshot == nil {
		return ""
	}
	norm := NormalizePlatformAlias(id)
	s := host.SettingsSnapshot()
	if s.PlatformLaunchPaths == nil {
		return ""
	}
	cand := strings.TrimSpace(s.PlatformLaunchPaths[norm])
	if cand == "" {
		return ""
	}
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}

func readCodexContextWindow() int {
	raw := fsutil.ReadFileString(filepath.Join(codexHomeDir(), "config.toml"))
	m := codexContextWindowRe.FindStringSubmatch(raw)
	if len(m) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

func patchCodexContextWindow(raw string, ctxTokens int) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines)+1)
	inTop := true
	replaced := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			if inTop && ctxTokens > 0 && !replaced {
				out = append(out, fmt.Sprintf("model_context_window = %d", ctxTokens))
				replaced = true
			}
			inTop = false
		}
		if inTop && strings.HasPrefix(trim, "model_context_window") && strings.Contains(trim, "=") {
			if ctxTokens > 0 {
				out = append(out, fmt.Sprintf("model_context_window = %d", ctxTokens))
				replaced = true
			}
			continue
		}
		out = append(out, line)
	}
	if inTop && ctxTokens > 0 && !replaced {
		out = append(out, fmt.Sprintf("model_context_window = %d", ctxTokens))
	}
	return strings.Join(out, "\n")
}

// HandlePlatformLaunchConfig reads or updates per-platform custom executable path and
// Codex launch preview parameters (context window override, protocol/wire_api, default model).
func HandlePlatformLaunchConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")

	if r.Method == http.MethodGet {
		pid := NormalizePlatformAlias(r.URL.Query().Get("platform"))
		if pid == "" {
			pid = "codex"
		}
		s := coresettings.Settings{}
		if host != nil && host.SettingsSnapshot != nil {
			s = host.SettingsSnapshot()
		}
		customPath := ""
		if s.PlatformLaunchPaths != nil {
			customPath = strings.TrimSpace(s.PlatformLaunchPaths[pid])
		}
		autoPath := detectPlatformExecutableAuto(pid)
		effective := CustomPlatformExecutable(pid)
		if effective == "" {
			effective = autoPath
		}
		resp := map[string]any{
			"ok":               true,
			"platform":         pid,
			"customPath":       customPath,
			"autoDetectedPath": autoPath,
			"executablePath":   effective,
			"protocol":         PlatformProto(pid),
			"defaultModel":     PlatformDefaultModel(pid),
		}
		if pid == "codex" {
			resp["contextWindow"] = readCodexContextWindow()
		}
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	var body struct {
		Platform      string  `json:"platform"`
		CustomPath    *string `json:"customPath"`
		ContextWindow *int    `json:"contextWindow"`
		Protocol      *string `json:"protocol"`
		DefaultModel  *string `json:"defaultModel"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 格式无效"})
		return
	}
	pid := NormalizePlatformAlias(body.Platform)
	if pid == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "缺少 platform 参数"})
		return
	}

	if body.CustomPath != nil {
		cp := strings.TrimSpace(strings.Trim(*body.CustomPath, `"'`))
		if cp != "" {
			if st, err := os.Stat(cp); err != nil || st.IsDir() {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "自定义可执行文件不存在：" + cp})
				return
			}
		}
		host.UpdateSettings(func(c *coresettings.Settings) {
			if c.PlatformLaunchPaths == nil {
				c.PlatformLaunchPaths = map[string]string{}
			}
			if cp == "" {
				delete(c.PlatformLaunchPaths, pid)
			} else {
				c.PlatformLaunchPaths[pid] = cp
			}
		})
	}

	if body.Protocol != nil {
		proto := NormalizePlatformProto(*body.Protocol)
		host.UpdateSettings(func(c *coresettings.Settings) {
			if c.PlatformProtos == nil {
				c.PlatformProtos = map[string]string{}
			}
			c.PlatformProtos[pid] = proto
		})
	}

	if body.DefaultModel != nil {
		m := strings.TrimSpace(*body.DefaultModel)
		host.UpdateSettings(func(c *coresettings.Settings) {
			if c.PlatformModels == nil {
				c.PlatformModels = map[string]string{}
			}
			if m == "" {
				delete(c.PlatformModels, pid)
			} else {
				c.PlatformModels[pid] = m
			}
		})
	}

	if pid == "codex" && body.ContextWindow != nil {
		val := *body.ContextWindow
		if val < 0 || val > 2000000 {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "上下文窗口数值超出有效范围 (0 ~ 2000000)"})
			return
		}
		tomlPath := filepath.Join(codexHomeDir(), "config.toml")
		_ = os.MkdirAll(filepath.Dir(tomlPath), 0o700)
		_ = backupOnce(tomlPath)
		nextToml := patchCodexContextWindow(fsutil.ReadFileString(tomlPath), val)
		if err := fsutil.AtomicWriteFile(tomlPath, []byte(nextToml), 0o600); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "写入 Codex config.toml 失败：" + err.Error()})
			return
		}
	}

	if host != nil && host.SaveSettings != nil {
		host.SaveSettings()
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":             true,
		"platform":       pid,
		"executablePath": DetectPlatformExecutable(pid),
		"contextWindow":  readCodexContextWindow(),
		"protocol":       PlatformProto(pid),
		"defaultModel":   PlatformDefaultModel(pid),
	})
}
