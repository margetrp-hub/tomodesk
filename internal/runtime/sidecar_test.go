package runtime

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startServeCoreForTest 以 sidecar 协议形态拉起 runServeCore，
// 返回协议行通道与退出码通道。
func startServeCoreForTest(t *testing.T, stdin io.Reader, signals <-chan os.Signal) (lines <-chan string, done <-chan int) {
	t.Helper()
	reportR, reportW := io.Pipe()
	lineCh := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(reportR)
		for sc.Scan() {
			lineCh <- sc.Text()
		}
		close(lineCh)
	}()
	doneCh := make(chan int, 1)
	go func() {
		doneCh <- runServeCore(serveCoreOptions{
			mode:    "sidecar",
			stdin:   stdin,
			signals: signals,
			report:  reportW,
			reportLines: func(addr string) []string {
				return []string{
					fmt.Sprintf("OHLAO_PREVIEW_URL=http://%s/", addr),
					fmt.Sprintf("OHLAO_SIDECAR_URL=http://%s/", addr),
					"OHLAO_SIDECAR_LOG=/tmp/sidecar.log",
				}
			},
			handlerFor: func(string) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
					_, _ = io.WriteString(w, "ok")
				})
			},
			shutdownTimeout: 2 * time.Second,
		})
		_ = reportW.Close()
	}()
	return lineCh, doneCh
}

func readProtocolLines(t *testing.T, lines <-chan string, n int) []string {
	t.Helper()
	out := make([]string, 0, n)
	deadline := time.After(10 * time.Second)
	for len(out) < n {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("protocol stream closed after %d lines: %v", len(out), out)
			}
			out = append(out, line)
		case <-deadline:
			t.Fatalf("timed out waiting for %d protocol lines, got %v", n, out)
		}
	}
	return out
}

func expectServeExit(t *testing.T, done <-chan int, want int) {
	t.Helper()
	select {
	case code := <-done:
		if code != want {
			t.Fatalf("runServeCore exit = %d, want %d", code, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("runServeCore did not exit in time")
	}
}

// 首行协议 + stdin EOF 自退：首行必须是 OHLAO_PREVIEW_URL（spike 壳兼容），
// 第二行 OHLAO_SIDECAR_URL 同址；服务可达；关 stdin 后优雅退出码 0。
func TestServeCoreProtocolAndStdinEOF(t *testing.T) {
	stdinR, stdinW := io.Pipe()
	lines, done := startServeCoreForTest(t, stdinR, nil)

	got := readProtocolLines(t, lines, 3)
	if !strings.HasPrefix(got[0], "OHLAO_PREVIEW_URL=http://127.0.0.1:") {
		t.Fatalf("first protocol line = %q, want OHLAO_PREVIEW_URL=http://127.0.0.1:...", got[0])
	}
	previewURL := strings.TrimPrefix(got[0], "OHLAO_PREVIEW_URL=")
	sidecarURL := strings.TrimPrefix(got[1], "OHLAO_SIDECAR_URL=")
	if sidecarURL != previewURL {
		t.Fatalf("sidecar URL %q != preview URL %q", sidecarURL, previewURL)
	}
	if !strings.HasPrefix(got[2], "OHLAO_SIDECAR_LOG=") {
		t.Fatalf("third protocol line = %q, want OHLAO_SIDECAR_LOG=...", got[2])
	}

	resp, err := http.Get(previewURL) //nolint:noctx // 测试内直连回环
	if err != nil {
		t.Fatalf("GET %s: %v", previewURL, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("GET = %d %q, want 200 ok", resp.StatusCode, body)
	}

	// 壳退出/崩溃关管道 → stdin EOF → 核心自退。
	_ = stdinW.Close()
	expectServeExit(t, done, 0)
}

// SIGINT/SIGTERM 通道触发同样的优雅退出。
func TestServeCoreSignalShutdown(t *testing.T) {
	sigCh := make(chan os.Signal, 1)
	lines, done := startServeCoreForTest(t, nil, sigCh)
	_ = readProtocolLines(t, lines, 3)
	sigCh <- os.Interrupt
	expectServeExit(t, done, 0)
}

// stdin 上的数据被丢弃、不触发退出；只有 EOF 才退（存活管道语义）。
func TestServeCoreStdinDataDoesNotExit(t *testing.T) {
	stdinR, stdinW := io.Pipe()
	lines, done := startServeCoreForTest(t, stdinR, nil)
	_ = readProtocolLines(t, lines, 3)
	if _, err := io.WriteString(stdinW, "ping\n"); err != nil {
		t.Fatalf("write stdin: %v", err)
	}
	select {
	case code := <-done:
		t.Fatalf("exited with %d on stdin data, want still serving", code)
	case <-time.After(300 * time.Millisecond):
	}
	_ = stdinW.Close()
	expectServeExit(t, done, 0)
}

// sidecar.log 落现壳数据目录（与 app.log 同目录）、有内容；
// 超限轮转为 .1，未超限不动。
func TestSidecarLogFileAndRotation(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("AG_APPDATA", tmp) // unix 数据目录覆盖
	t.Setenv("APPDATA", tmp)    // windows 数据目录
	if filepath.Dir(sidecarLogPath()) != filepath.Dir(logPath()) {
		t.Fatalf("sidecar log dir %q != app log dir %q", sidecarLogPath(), logPath())
	}
	if filepath.Base(sidecarLogPath()) != "sidecar.log" {
		t.Fatalf("sidecar log name = %q", sidecarLogPath())
	}

	logger := openSidecarLogger()
	logger.logf("sidecar test line %d", 42)
	logger.close()
	data, err := os.ReadFile(sidecarLogPath())
	if err != nil {
		t.Fatalf("read sidecar log: %v", err)
	}
	if !strings.Contains(string(data), "sidecar test line 42") {
		t.Fatalf("sidecar log content = %q", data)
	}

	// 轮转：超限 → .1 保留旧内容、原文件消失待重建；未超限不动。
	big := filepath.Join(tmp, "big.log")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	rotateLogIfLarge(big, 10)
	if _, err := os.Stat(big); !os.IsNotExist(err) {
		t.Fatalf("rotated log still exists: %v", err)
	}
	rotated, err := os.ReadFile(big + ".1")
	if err != nil || len(rotated) != 100 {
		t.Fatalf("rotated .1 = %d bytes, err %v", len(rotated), err)
	}
	small := filepath.Join(tmp, "small.log")
	if err := os.WriteFile(small, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	rotateLogIfLarge(small, 10)
	if _, err := os.Stat(small); err != nil {
		t.Fatalf("small log must not rotate: %v", err)
	}
	rotateLogIfLarge(filepath.Join(tmp, "missing.log"), 10) // 不存在不 panic
}
