package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"sync"
	"syscall"
	"time"
)

// ---------- 正式 sidecar 模式（Tauri Rust 壳守护的 Go 核心） ----------
//
// 协议定版（docs/sidecar-mode.md）：
//   - 监听 127.0.0.1:0 随机端口，前端与 API 与 GUI 壳完全同构，零改动；
//   - stdout 只输出协议行，首行沿用 OHLAO_PREVIEW_URL=（spike 壳兼容），
//     第二行 OHLAO_SIDECAR_URL= 为正式名，第三行 OHLAO_SIDECAR_LOG= 给出
//     生命周期日志绝对路径；此后 stdout 不再输出任何内容；
//   - stdin 是存活管道：壳必须以管道方式持有 stdin，EOF（壳退出/崩溃/
//     主动关管道）即触发核心优雅退出；stdin 上的数据目前丢弃，保留给
//     将来的壳→核心命令通道；
//   - SIGINT/SIGTERM 同样优雅退出（http.Server.Shutdown 带超时）；
//   - 日志落现壳数据目录（appData()/appName，与 GUI 一致）：sidecar.log
//     记录生命周期，app.log 经 openLog()/emit() 与 GUI 共用；两者都在
//     启动时做大小轮转（>.1 覆盖保留一份）。
//
// --preview-serve 保留兼容：共用 runServeCore，但不看 stdin、不写日志
// 文件、只报首行 OHLAO_PREVIEW_URL，行为与旧版一致。

const (
	sidecarLogName     = "sidecar.log"
	sidecarLogMaxBytes = 2 << 20 // 2 MiB
	appLogMaxBytes     = 5 << 20 // 5 MiB
	serveShutdownGrace = 5 * time.Second
)

// serveCoreOptions 是 preview/sidecar 共用服务核心的注入点（便于单测）。
type serveCoreOptions struct {
	mode string // "preview" | "sidecar"，仅用于日志
	// stdin 非 nil 时监视其 EOF 作为退出触发；preview 传 nil 保持旧行为
	// （stdin 关闭/重定向 /dev/null 时不自退）。
	stdin io.Reader
	// signals 非 nil 时其中的信号触发优雅退出；preview 传 nil。
	signals <-chan os.Signal
	// report 接收协议行（生产为 os.Stdout）。
	report io.Writer
	// reportLines 按监听地址生成协议行，首行必须是 OHLAO_PREVIEW_URL=。
	reportLines func(addr string) []string
	// handlerFor 按监听地址构造 handler（生产为 withSecurity(addr, mux)）。
	handlerFor func(addr string) http.Handler
	// logf 记录生命周期事件，可为 nil。
	logf func(format string, args ...any)
	// shutdownTimeout 为 Shutdown 等待在途请求的上限，0 用默认值。
	shutdownTimeout time.Duration
}

func (o serveCoreOptions) log(format string, args ...any) {
	if o.logf != nil {
		o.logf(format, args...)
	}
}

func listenServeCore(mode string) (net.Listener, error) {
	// 正式 sidecar 模式优先绑定稳定本地环回端口段（48765..48779），
	// 确保 WebView2 Origin 跨重启稳定，避免 localStorage 与浏览器缓存漂移；
	// 冲突时自动顺延，全部被占或 preview/测试模式回退 127.0.0.1:0。
	if mode == "sidecar" && os.Getenv("OHLAO_EPHEMERAL_PORT") != "1" {
		for port := 48765; port <= 48779; port++ {
			if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
				return ln, nil
			}
		}
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

// runServeCore 监听本地端口、报协议行、服务至退出触发。
// 退出码：0 = stdin EOF / 信号触发的优雅退出；1 = 监听或服务异常。
func runServeCore(opts serveCoreOptions) int {
	// Sidecar memory budget: keep idle Go core lean (~18-28 MB) and promptly return freed pages to Windows
	if opts.mode == "sidecar" {
		if os.Getenv("GOMEMLIMIT") == "" {
			debug.SetMemoryLimit(36 << 20)
		}
		if os.Getenv("GOGC") == "" {
			debug.SetGCPercent(40)
		}
		go func() {
			time.Sleep(4 * time.Second)
			debug.FreeOSMemory()
		}()
	}
	ln, err := listenServeCore(opts.mode)
	if err != nil {
		opts.log("%s listen failed: %v", opts.mode, err)
		fmt.Fprintf(os.Stderr, "listen failed: %v\n", err)
		return 1
	}
	addr := ln.Addr().String()
	baseCtx, cancelBase := context.WithCancel(context.Background())
	defer cancelBase()
	srv := &http.Server{
		Handler:     opts.handlerFor(addr),
		BaseContext: func(net.Listener) context.Context { return baseCtx },
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	for _, line := range opts.reportLines(addr) {
		fmt.Fprintln(opts.report, line)
	}
	opts.log("%s serving http://%s/ (pid %d)", opts.mode, addr, os.Getpid())

	trigger := make(chan string, 2)
	if opts.stdin != nil {
		go func() {
			_, _ = io.Copy(io.Discard, opts.stdin)
			trigger <- "stdin EOF"
		}()
	}
	if opts.signals != nil {
		go func() {
			if sig, ok := <-opts.signals; ok {
				trigger <- "signal " + sig.String()
			}
		}()
	}

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			opts.log("%s serve error: %v", opts.mode, err)
			return 1
		}
		return 0
	case reason := <-trigger:
		opts.log("%s shutting down: %s", opts.mode, reason)
		// Cancel active SSE/long-poll request contexts first so srv.Shutdown completes immediately.
		cancelBase()
		timeout := opts.shutdownTimeout
		if timeout <= 0 {
			timeout = serveShutdownGrace
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		shutdownErr := srv.Shutdown(ctx)
		cancel()
		if shutdownErr != nil {
			opts.log("%s graceful shutdown timed out (%v), forcing close", opts.mode, shutdownErr)
			_ = srv.Close()
		}
		if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
			opts.log("%s serve error during shutdown: %v", opts.mode, err)
			return 1
		}
		opts.log("%s stopped", opts.mode)
		return 0
	}
}

// cliPreviewServe 保持旧行为：只报首行、不看 stdin、不写日志文件。
func cliPreviewServe(_ []string) int {
	_ = os.Setenv("AG_NO_KILL", "1")
	RegisterBootstrapPlatformHooks(ConfigureSinglePlatformDefault, DetectPlatformExecutable)
	loadSettings()
	mux := buildMux()
	defer stopInsightsWorker()
	return runServeCore(serveCoreOptions{
		mode:   "preview",
		report: os.Stdout,
		reportLines: func(addr string) []string {
			return []string{fmt.Sprintf("OHLAO_PREVIEW_URL=http://%s/", addr)}
		},
		handlerFor: func(addr string) http.Handler { return withSecurity(addr, mux) },
	})
}

// sidecarLogPath 与现壳数据目录一致：appData()/appName/sidecar.log
// （Windows %APPDATA%\<appName>，macOS ~/Library/Application Support/<appName>，
// Linux $XDG_CONFIG_HOME 或 ~/.config 下 <appName>；unix 可用 AG_APPDATA 覆盖，
// 与 settings/app.log 同一逻辑，数据路径不变）。
func sidecarLogPath() string {
	return filepath.Join(appData(), appName, sidecarLogName)
}

// rotateLogIfLarge 在启动时做简单轮转：文件超过上限则改名为 <path>.1
// （覆盖旧的一份）。失败静默——日志轮转绝不能挡住核心启动。
func rotateLogIfLarge(path string, maxBytes int64) {
	st, err := os.Stat(path)
	if err != nil || st.Size() <= maxBytes {
		return
	}
	_ = os.Rename(path, path+".1")
}

// sidecarLogger 把生命周期日志同时写 sidecar.log 与 stderr（壳可捕获）。
// stdout 是协议通道，绝不写日志。
type sidecarLogger struct {
	mu   sync.Mutex
	file *os.File
	path string
}

func openSidecarLogger() *sidecarLogger {
	path := sidecarLogPath()
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	rotateLogIfLarge(path, sidecarLogMaxBytes)
	l := &sidecarLogger{path: path}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		l.file = f
	}
	return l
}

func (l *sidecarLogger) logf(format string, args ...any) {
	line := time.Now().Format("2006-01-02 15:04:05") + " " + fmt.Sprintf(format, args...) + "\n"
	l.mu.Lock()
	if l.file != nil {
		_, _ = l.file.WriteString(line)
	}
	l.mu.Unlock()
	fmt.Fprint(os.Stderr, line)
}

func (l *sidecarLogger) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

// cliSidecarServe 是正式 sidecar 模式：壳（Tauri Rust）拉起并守护本进程。
// 与 GUI 壳的差异仅在生命周期与窗口：数据路径、前端、API 全部一致；
// 单实例/托盘/热键由壳持有，核心不再自管。
func cliSidecarServe(_ []string) int {
	_ = os.Setenv("AG_NO_KILL", "1")
	RegisterBootstrapPlatformHooks(ConfigureSinglePlatformDefault, DetectPlatformExecutable)
	loadSettings()

	logger := openSidecarLogger()
	defer logger.close()
	openLog() // emit() → app.log，与 GUI 壳同一文件同一逻辑
	logger.logf("sidecar starting (version %s, pid %d, log %s)", version, os.Getpid(), logger.path)

	mux := buildMux()
	defer stopInsightsWorker()
	startCostAuditScheduler() // 与 GUI 壳一致的后台调度，preview 不启
	defer stopCostAuditScheduler()
	startAlertsEvaluator() // 预警评估：首次延迟 60s，之后每 30min
	defer stopAlertsEvaluator()
	startOfficialQuotaBackgroundPoller() // 活跃官方号低频巡检：低水位/满血回笼主动通知桌宠
	defer stopOfficialQuotaBackgroundPoller()
	getLocalProxyService().ResumeIfAutoStart() // 若上次退出前本地网关处于运行态，重启后自动拉起

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	return runServeCore(serveCoreOptions{
		mode:    "sidecar",
		stdin:   os.Stdin,
		signals: sigCh,
		report:  os.Stdout,
		reportLines: func(addr string) []string {
			return []string{
				fmt.Sprintf("OHLAO_PREVIEW_URL=http://%s/", addr),
				fmt.Sprintf("OHLAO_SIDECAR_URL=http://%s/", addr),
				fmt.Sprintf("OHLAO_SIDECAR_LOG=%s", logger.path),
			}
		},
		handlerFor: func(addr string) http.Handler { return withSecurity(addr, mux) },
		logf:       logger.logf,
	})
}
