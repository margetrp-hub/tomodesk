package insights

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

const EmbeddedScriptPath = "assets/theme/plugins/craft-token-analytics/sidecars/token_analytics/context_insights.mjs"

type QueryOpts struct {
	Client          string   `json:"client"`
	Range           string   `json:"range"`
	StartDate       string   `json:"startDate,omitempty"`
	EndDate         string   `json:"endDate,omitempty"`
	Date            string   `json:"date,omitempty"`
	Project         string   `json:"project,omitempty"`
	Skill           string   `json:"skill,omitempty"`
	Tool            string   `json:"tool,omitempty"`
	ArchiveMode     string   `json:"archiveMode,omitempty"`
	Archived        string   `json:"archived,omitempty"`
	Q               string   `json:"q,omitempty"`
	SortBy          string   `json:"sortBy,omitempty"`
	IncludeArchived bool     `json:"includeArchived"`
	Force           bool     `json:"force,omitempty"`
	CacheFilePath   string   `json:"cacheFilePath,omitempty"`
	CustomHome      string   `json:"customHome,omitempty"`
	ExtraDirs       []string `json:"extraDirs,omitempty"`
}

type HandoffOpts struct {
	Client     string   `json:"client"`
	ID         string   `json:"id"`
	CustomHome string   `json:"customHome,omitempty"`
	ExtraDirs  []string `json:"extraDirs,omitempty"`
}

type SessionDetailOpts struct {
	ID         string   `json:"id"`
	Source     string   `json:"source,omitempty"`
	Client     string   `json:"client,omitempty"`
	CustomHome string   `json:"customHome,omitempty"`
	ExtraDirs  []string `json:"extraDirs,omitempty"`
}

type workerState struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdout     *bufio.Reader
	scriptPath string
	nodePath   string
	idleTimer  *time.Timer
	reqSeq     uint64
}

func (w *workerState) stopLocked() {
	if w.idleTimer != nil {
		w.idleTimer.Stop()
		w.idleTimer = nil
	}
	if w.stdin != nil {
		_ = w.stdin.Close()
		w.stdin = nil
	}
	if w.cmd != nil {
		if w.cmd.Process != nil {
			_ = w.cmd.Process.Kill()
		}
		_ = w.cmd.Wait()
	}
	w.cmd = nil
	w.stdout = nil
}

func (w *workerState) resetIdleTimerLocked(d time.Duration) {
	if w.idleTimer != nil {
		w.idleTimer.Stop()
	}
	w.idleTimer = time.AfterFunc(d, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.stopLocked()
	})
}

func (w *workerState) ensureStartedLocked(nodePath, scriptPath string, cmdFactory func(nodePath, scriptPath string) *exec.Cmd) error {
	if w.cmd != nil && w.stdin != nil && w.stdout != nil && w.nodePath == nodePath && w.scriptPath == scriptPath {
		if w.cmd.ProcessState == nil {
			return nil
		}
	}
	w.stopLocked()
	var cmd *exec.Cmd
	if cmdFactory != nil {
		cmd = cmdFactory(nodePath, scriptPath)
	} else {
		cmd = sysutil.HiddenCmd(nodePath, "--max-old-space-size=96", "--disable-warning=ExperimentalWarning", scriptPath, "--daemon-stdio")
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}
	w.cmd = cmd
	w.stdin = stdin
	w.stdout = bufio.NewReaderSize(stdoutPipe, 256*1024)
	w.nodePath = nodePath
	w.scriptPath = scriptPath
	return nil
}

// EnsureRuntimeScript unpacks the embedded context_insights.mjs into appData/<appName>/runtime if missing or outdated.
func (s *Service) EnsureRuntimeScript() (string, error) {
	if s.host == nil || s.host.ThemeFS == nil {
		return "", fmt.Errorf("内置用量统计脚本缺失: themeFS 未初始化")
	}
	tfs := s.host.ThemeFS()
	if tfs == nil {
		return "", fmt.Errorf("内置用量统计脚本缺失: themeFS 为空")
	}
	raw, err := iofs.ReadFile(tfs, EmbeddedScriptPath)
	if err != nil || len(raw) == 0 {
		return "", fmt.Errorf("内置用量统计脚本缺失: %w", err)
	}
	rtDir := filepath.Join(s.appDataDir(), s.appName(), "runtime")
	if err := os.MkdirAll(rtDir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(rtDir, "context_insights.mjs")
	wantSum := sha256.Sum256(raw)
	wantHex := hex.EncodeToString(wantSum[:])
	if cur, err := os.ReadFile(dst); err == nil {
		curSum := sha256.Sum256(cur)
		if hex.EncodeToString(curSum[:]) == wantHex {
			return dst, nil
		}
	}
	if err := fsutil.AtomicWriteFile(dst, raw, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}

// CacheFilePath returns the persistent JSON index path used by the Node sidecar.
func (s *Service) CacheFilePath() string {
	return filepath.Join(s.appDataDir(), s.appName(), "runtime", "insights-index-v3.json")
}

// StopWorker gracefully tears down the persistent stdio insights worker process.
func (s *Service) StopWorker() {
	s.worker.mu.Lock()
	defer s.worker.mu.Unlock()
	s.worker.stopLocked()
}

// CallWorker executes the default "insights" action against the persistent stdio worker.
func (s *Service) CallWorker(nodePath, scriptPath string, opts QueryOpts) (map[string]any, error) {
	return s.CallWorkerAction(nodePath, scriptPath, "insights", opts)
}

// CallWorkerAction sends a sequenced JSON-line RPC request to the stdio worker with one transparent restart retry.
func (s *Service) CallWorkerAction(nodePath, scriptPath, action string, opts any) (map[string]any, error) {
	s.worker.mu.Lock()
	defer s.worker.mu.Unlock()

	if strings.TrimSpace(action) == "" {
		action = "insights"
	}
	reqTimeout := s.deps.RequestTimeout
	if reqTimeout <= 0 {
		reqTimeout = 75 * time.Second
	}
	idleTimeout := s.deps.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = 25 * time.Second
	}

	for attempt := 0; attempt < 2; attempt++ {
		if err := s.worker.ensureStartedLocked(nodePath, scriptPath, s.deps.WorkerCommand); err != nil {
			if attempt == 1 {
				return nil, err
			}
			continue
		}
		reqID := atomic.AddUint64(&s.worker.reqSeq, 1)
		payload, err := json.Marshal(map[string]any{
			"id":     reqID,
			"action": action,
			"opts":   opts,
		})
		if err != nil {
			return nil, err
		}
		payload = append(payload, '\n')
		if _, err := s.worker.stdin.Write(payload); err != nil {
			s.worker.stopLocked()
			continue
		}

		type readRes struct {
			line []byte
			err  error
		}
		ch := make(chan readRes, 1)
		rd := s.worker.stdout
		go func() {
			b, rerr := rd.ReadBytes('\n')
			ch <- readRes{line: b, err: rerr}
		}()

		select {
		case rr := <-ch:
			if rr.err != nil {
				s.worker.stopLocked()
				if attempt == 1 {
					return nil, fmt.Errorf("用量统计读取失败: %w", rr.err)
				}
				continue
			}
			s.worker.resetIdleTimerLocked(idleTimeout)
			var env struct {
				ID     uint64         `json:"id"`
				Result map[string]any `json:"result"`
				Error  string         `json:"error"`
			}
			if err := json.Unmarshal(bytes.TrimSpace(rr.line), &env); err != nil {
				s.worker.stopLocked()
				if attempt == 1 {
					return nil, fmt.Errorf("用量统计输出解析失败: %w", err)
				}
				continue
			}
			if env.ID != reqID {
				s.worker.stopLocked()
				if attempt == 1 {
					return nil, fmt.Errorf("用量统计响应序号错位 (got=%d want=%d)", env.ID, reqID)
				}
				continue
			}
			if env.Error != "" {
				return nil, fmt.Errorf("%s", env.Error)
			}
			if env.Result == nil {
				return nil, fmt.Errorf("用量统计返回空结果")
			}
			return env.Result, nil
		case <-time.After(reqTimeout):
			s.worker.stopLocked()
			return nil, fmt.Errorf("本地会话扫描超时（>75s）")
		}
	}
	return nil, fmt.Errorf("无法启动用量统计工作进程")
}
