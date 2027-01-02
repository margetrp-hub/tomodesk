//! 核心 sidecar 进程拉起、优雅退出、崩溃退避自愈、loopback HTTP 探活与深链转发。

use std::io::{BufRead, BufReader, Read, Write};
use std::net::TcpStream;
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{mpsc, OnceLock};
use std::time::{Duration, Instant};

use tauri::AppHandle;
use tauri_plugin_deep_link::DeepLinkExt;

use crate::logging::{core_log_writer, logln, write_core_line};
use crate::pet::create_or_show_pet;
use crate::state::{
    shell_prefs, Shared, SharedState, CORE_NAME, DEEP_LINK_SCHEME, MAX_RESTARTS, READY_TIMEOUT,
    STABLE_UPTIME, TARGET_TRIPLE,
};
use crate::util::{deeplink_action_for_log, extract_core_token, is_deeplink_url, lock_or_recover, parse_http_response};
#[cfg(windows)]
use crate::win_job;
use crate::{navigate_main, notify_internal, show_error_page, show_main};
use tauri::Manager;

pub static SIGNAL_QUIT: AtomicBool = AtomicBool::new(false);

macro_rules! log {
    ($($arg:tt)*) => { logln(&format!($($arg)*)) };
}

pub fn resolve_core_path() -> Result<PathBuf, String> {
    if let Ok(p) = std::env::var("OHLAO_CORE") {
        if !p.trim().is_empty() {
            return Ok(PathBuf::from(p));
        }
    }
    let exe = std::env::current_exe().map_err(|e| format!("无法确定壳 exe 路径：{e}"))?;
    let dir = exe.parent().ok_or("无法确定壳 exe 目录")?;
    let core_file = if cfg!(windows) {
        format!("{CORE_NAME}.exe")
    } else {
        CORE_NAME.to_string()
    };
    let runtime_core = dir.join("runtime").join(&core_file);
    if runtime_core.exists() {
        return Ok(runtime_core);
    }
    let plain = dir.join(&core_file);
    if plain.exists() {
        return Ok(plain);
    }
    let dev = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("binaries")
        .join(if cfg!(windows) {
            format!("{CORE_NAME}-{TARGET_TRIPLE}.exe")
        } else {
            format!("{CORE_NAME}-{TARGET_TRIPLE}")
        });
    if dev.exists() {
        return Ok(dev);
    }
    Err(format!(
        "找不到核心二进制 {CORE_NAME}（试过 {}、{} 与 {}）。请确认安装包完整，或用 OHLAO_CORE 环境变量指定核心路径。",
        runtime_core.display(),
        plain.display(),
        dev.display()
    ))
}

fn core_serve_arg(core: &Path) -> &'static str {
    static CACHED: OnceLock<&'static str> = OnceLock::new();
    CACHED.get_or_init(|| {
        match std::env::var("OHLAO_CORE_MODE")
            .unwrap_or_default()
            .as_str()
        {
            "sidecar" => return "--sidecar-serve",
            "preview" => return "--preview-serve",
            _ => {}
        }
        if probe_help_mentions_sidecar(core) {
            log!("SHELL_CORE_MODE sidecar（--help 探活命中 sidecar-serve）");
            "--sidecar-serve"
        } else {
            log!("SHELL_CORE_MODE preview（核心未提供 --sidecar-serve，用 --preview-serve）");
            "--preview-serve"
        }
    })
}

fn probe_help_mentions_sidecar(core: &Path) -> bool {
    let mut cmd = Command::new(core);
    cmd.arg("--help")
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());
    apply_spawn_flags(&mut cmd);
    let mut child = match cmd.spawn() {
        Ok(c) => c,
        Err(_) => return false,
    };
    let deadline = Instant::now() + Duration::from_secs(5);
    loop {
        match child.try_wait() {
            Ok(Some(_)) => break,
            Ok(None) if Instant::now() < deadline => {
                std::thread::sleep(Duration::from_millis(50));
            }
            _ => {
                let _ = child.kill();
                let _ = child.wait();
                return false;
            }
        }
    }
    let mut out = String::new();
    if let Some(mut so) = child.stdout.take() {
        let _ = so.read_to_string(&mut out);
    }
    if let Some(mut se) = child.stderr.take() {
        let mut err = String::new();
        let _ = se.read_to_string(&mut err);
        out.push_str(&err);
    }
    out.contains("sidecar-serve")
}

fn apply_spawn_flags(cmd: &mut Command) {
    #[cfg(unix)]
    {
        use std::os::unix::process::CommandExt;
        cmd.process_group(0);
    }
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        cmd.creation_flags(CREATE_NO_WINDOW);
    }
}

struct Spawned {
    child: Child,
    stdin: Option<ChildStdin>,
    #[cfg(windows)]
    job: Option<win_job::JobHandle>,
    core_path: PathBuf,
    url: String,
}

fn spawn_core() -> Result<Spawned, String> {
    let core = resolve_core_path()?;
    let arg = core_serve_arg(&core);
    log!("SHELL_CORE_SPAWN path={} arg={arg}", core.display());

    let mut cmd = Command::new(&core);
    cmd.arg(arg)
        .env("OHLAO_SHELL_KIND", "tauri")
        .env("OHLAO_SHELL_VERSION", env!("CARGO_PKG_VERSION"))
        .env("GOMEMLIMIT", "48MiB")
        .env("GOGC", "50")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());
    if let Ok(shell_exe) = std::env::current_exe() {
        cmd.env("OHLAO_SHELL_EXE", shell_exe);
    }
    apply_spawn_flags(&mut cmd);
    let mut child = cmd
        .spawn()
        .map_err(|e| format!("核心启动失败：无法执行 {}（{e}）", core.display()))?;

    #[cfg(windows)]
    let job = match win_job::attach(&child) {
        Ok(j) => Some(j),
        Err(e) => {
            log!("SHELL_JOB_OBJECT_FAILED {e}（降级为退出时显式 kill 核心）");
            None
        }
    };

    let stdin = child.stdin.take();
    let stdout = child.stdout.take().ok_or("核心 stdout 不可用")?;
    let stderr = child.stderr.take();

    if let Some(se) = stderr {
        let writer = core_log_writer();
        std::thread::spawn(move || {
            for line in BufReader::new(se).lines().map_while(Result::ok) {
                write_core_line(&writer, "core:stderr", &line);
            }
        });
    }

    let (tx, rx) = mpsc::channel::<String>();
    std::thread::spawn(move || {
        for line in BufReader::new(stdout).lines() {
            match line {
                Ok(line) => {
                    if tx.send(line).is_err() {
                        break;
                    }
                }
                Err(_) => break,
            }
        }
    });

    let deadline = Instant::now() + READY_TIMEOUT;
    let mut recent: Vec<String> = Vec::new();
    let url = loop {
        let remain = deadline.saturating_duration_since(Instant::now());
        if remain.is_zero() {
            kill_child_tree(
                &mut child,
                #[cfg(windows)]
                &job,
            );
            return Err(format!(
                "核心启动超时（{} 秒未报告服务地址）。最近输出：{}",
                READY_TIMEOUT.as_secs(),
                recent.join(" | ")
            ));
        }
        match rx.recv_timeout(remain.min(Duration::from_millis(500))) {
            Ok(line) => {
                let t = line.trim();
                if let Some(u) = t
                    .strip_prefix("OHLAO_SIDECAR_URL=")
                    .or_else(|| t.strip_prefix("OHLAO_PREVIEW_URL="))
                {
                    break u.trim().to_string();
                }
                recent.push(t.to_string());
                if recent.len() > 5 {
                    recent.remove(0);
                }
            }
            Err(mpsc::RecvTimeoutError::Timeout) => {
                if let Ok(Some(status)) = child.try_wait() {
                    while let Ok(line) = rx.recv_timeout(Duration::from_millis(200)) {
                        recent.push(line.trim().to_string());
                    }
                    return Err(format!(
                        "核心启动后立即退出（{status}）。最近输出：{}",
                        recent.join(" | ")
                    ));
                }
            }
            Err(mpsc::RecvTimeoutError::Disconnected) => {
                let status = child
                    .try_wait()
                    .ok()
                    .flatten()
                    .map(|s| s.to_string())
                    .unwrap_or_else(|| "未知".into());
                return Err(format!(
                    "核心未报告服务地址即关闭输出（退出状态 {status}）。最近输出：{}",
                    recent.join(" | ")
                ));
            }
        }
    };

    let writer = core_log_writer();
    std::thread::spawn(move || {
        while let Ok(line) = rx.recv() {
            if let Some(path) = line.trim().strip_prefix("OHLAO_SIDECAR_LOG=") {
                log!("SHELL_CORE_LOG_PATH {}", path.trim());
            }
            write_core_line(&writer, "core", &line);
        }
    });

    log!("SHELL_CORE_READY pid={} url={url}", child.id());
    Ok(Spawned {
        child,
        stdin,
        #[cfg(windows)]
        job,
        core_path: core,
        url,
    })
}

fn kill_child_tree(child: &mut Child, #[cfg(windows)] job: &Option<win_job::JobHandle>) {
    #[cfg(unix)]
    unsafe {
        libc::killpg(child.id() as i32, libc::SIGTERM);
    }
    #[cfg(windows)]
    if let Some(j) = job {
        win_job::terminate(j);
    }
    let deadline = Instant::now() + Duration::from_secs(3);
    loop {
        match child.try_wait() {
            Ok(Some(_)) => return,
            Ok(None) if Instant::now() < deadline => {
                std::thread::sleep(Duration::from_millis(100));
            }
            _ => break,
        }
    }
    #[cfg(unix)]
    unsafe {
        libc::killpg(child.id() as i32, libc::SIGKILL);
    }
    let _ = child.kill();
    let _ = child.wait();
}

pub fn stop_core(shared: &Shared) {
    #[cfg(windows)]
    let (child, _stdin, job) = {
        let mut s = lock_or_recover(shared);
        s.url = None;
        s.core_token = None;
        s.started_at = None;
        (s.child.take(), s.stdin.take(), s.job.take())
    };
    #[cfg(not(windows))]
    let (child, _stdin) = {
        let mut s = lock_or_recover(shared);
        s.url = None;
        s.core_token = None;
        s.started_at = None;
        (s.child.take(), s.stdin.take())
    };
    if let Some(mut child) = child {
        drop(_stdin);
        let deadline = Instant::now() + Duration::from_secs(8);
        let mut graceful = false;
        loop {
            match child.try_wait() {
                Ok(Some(status)) => {
                    log!("SHELL_CORE_EXITED status={status} via=stdin-eof");
                    graceful = true;
                    break;
                }
                Ok(None) if Instant::now() < deadline => {
                    std::thread::sleep(Duration::from_millis(50));
                }
                _ => break,
            }
        }
        if !graceful {
            log!("SHELL_CORE_GRACEFUL_TIMEOUT 强杀进程树兜底");
            kill_child_tree(
                &mut child,
                #[cfg(windows)]
                &job,
            );
        }
        #[cfg(windows)]
        if let Some(j) = job {
            win_job::close(j);
        }
        log!("SHELL_CORE_STOPPED");
    }
}

pub fn start_core(app: &AppHandle, shared: &Shared, reset_counter: bool) {
    {
        let mut s = lock_or_recover(shared);
        if s.starting || s.shutting_down {
            return;
        }
        s.starting = true;
        if reset_counter {
            s.restarts = 0;
        }
    }
    match spawn_core() {
        Ok(spawned) => {
            let url = spawned.url.clone();
            {
                let mut s = lock_or_recover(shared);
                s.child = Some(spawned.child);
                s.stdin = spawned.stdin;
                #[cfg(windows)]
                {
                    s.job = spawned.job;
                }
                s.core_path = Some(spawned.core_path);
                s.url = Some(url.clone());
                s.core_token = None;
                s.started_at = Some(Instant::now());
                s.starting = false;
            }
            navigate_main(app, &url);
            on_core_ready(app, shared);
        }
        Err(e) => {
            {
                let mut s = lock_or_recover(shared);
                s.starting = false;
            }
            log!("SHELL_CORE_START_FAILED {e}");
            show_error_page(app, "核心服务启动失败", &e);
        }
    }
}

fn probe_http(url: &str) -> bool {
    http_request(url, "HEAD", "/", &[], None, Duration::from_secs(2))
        .map(|(status, _)| status > 0)
        .unwrap_or(false)
}

pub fn spawn_monitor(app: AppHandle, shared: Shared) {
    std::thread::spawn(move || {
        let mut probe_failures = 0u32;
        let mut last_probe = Instant::now();
        loop {
            std::thread::sleep(Duration::from_millis(500));
            if SIGNAL_QUIT.load(Ordering::SeqCst) {
                log!("SHELL_SIGNAL_QUIT");
                {
                    let mut s = lock_or_recover(&shared);
                    s.shutting_down = true;
                }
                stop_core(&shared);
                app.exit(0);
                return;
            }

            enum CoreState {
                Idle,
                Alive,
                Crashed(String),
            }
            let state = {
                let mut s = lock_or_recover(&shared);
                if s.shutting_down || s.starting {
                    CoreState::Idle
                } else if let Some(child) = s.child.as_mut() {
                    match child.try_wait() {
                        Ok(Some(status)) => CoreState::Crashed(status.to_string()),
                        Ok(None) => CoreState::Alive,
                        Err(e) => CoreState::Crashed(format!("try_wait 失败：{e}")),
                    }
                } else {
                    CoreState::Idle
                }
            };

            let crash_reason = match state {
                CoreState::Idle => {
                    probe_failures = 0;
                    continue;
                }
                CoreState::Alive => {
                    if last_probe.elapsed() >= Duration::from_secs(5) {
                        last_probe = Instant::now();
                        let url = lock_or_recover(&shared).url.clone();
                        if let Some(url) = url {
                            if probe_http(&url) {
                                probe_failures = 0;
                                continue;
                            }
                            probe_failures += 1;
                            log!("SHELL_CORE_PROBE_FAILED count={probe_failures}");
                            if probe_failures < 3 {
                                continue;
                            }
                            probe_failures = 0;
                            Some("探活连续 3 次失败（进程在但 HTTP 无响应，判僵死）".to_string())
                        } else {
                            continue;
                        }
                    } else {
                        continue;
                    }
                }
                CoreState::Crashed(reason) => Some(format!("核心进程退出（{reason}）")),
            };

            let Some(reason) = crash_reason else { continue };

            let (restarts, uptime) = {
                let s = lock_or_recover(&shared);
                (
                    s.restarts,
                    s.started_at.map(|t| t.elapsed()).unwrap_or_default(),
                )
            };
            stop_core(&shared);
            let restarts = if uptime >= STABLE_UPTIME { 0 } else { restarts };
            if restarts >= MAX_RESTARTS {
                log!("SHELL_CORE_RESTART_EXHAUSTED {reason}");
                {
                    let mut s = lock_or_recover(&shared);
                    s.restarts = restarts;
                }
                show_error_page(
                    &app,
                    "核心服务反复崩溃，已停止自动重启",
                    &format!(
                        "{reason}\n已自动重启 {MAX_RESTARTS} 次仍未恢复。为避免无限重启，壳已停在此页；\
                         请查看日志后从托盘菜单「重启核心」手动重试。"
                    ),
                );
                continue;
            }
            let next = restarts + 1;
            {
                let mut s = lock_or_recover(&shared);
                s.restarts = next;
            }
            let backoff = Duration::from_secs(1 << (next - 1));
            log!("SHELL_CORE_CRASHED {reason} restart={next}/{MAX_RESTARTS} backoff={backoff:?}");
            std::thread::sleep(backoff);
            start_core(&app, &shared, false);
            last_probe = Instant::now();
        }
    });
}

// ---- DeepLink & Loopback HTTP ----

pub fn init_deeplink(app: &AppHandle, shared: &Shared) {
    match app.deep_link().register(DEEP_LINK_SCHEME) {
        Ok(()) => log!("SHELL_DEEPLINK_REGISTERED scheme={DEEP_LINK_SCHEME}://"),
        Err(e) => log!(
            "SHELL_DEEPLINK_REGISTER_FAILED scheme={DEEP_LINK_SCHEME} err={e}（打包安装时由安装器注册）"
        ),
    }
    let app2 = app.clone();
    app.deep_link().on_open_url(move |event| {
        for url in event.urls() {
            handle_deeplink(&app2, url.to_string());
        }
    });
    let mut cold: Vec<String> = Vec::new();
    if let Ok(Some(urls)) = app.deep_link().get_current() {
        cold.extend(urls.iter().map(|u| u.to_string()));
    }
    cold.extend(std::env::args().filter(|a| is_deeplink_url(a, DEEP_LINK_SCHEME)));
    for uri in cold {
        log!(
            "SHELL_DEEPLINK_COLD action={}",
            deeplink_action_for_log(&uri)
        );
        queue_or_forward_deeplink(app, shared, uri);
    }
}

pub fn handle_deeplink(app: &AppHandle, uri: String) {
    if !is_deeplink_url(&uri, DEEP_LINK_SCHEME) {
        log!("SHELL_DEEPLINK_REJECTED reason=scheme-or-format");
        return;
    }
    let Some(state) = app.try_state::<SharedState>() else {
        log!("SHELL_DEEPLINK_DROPPED reason=state-not-ready");
        return;
    };
    queue_or_forward_deeplink(app, &state.0, uri);
}

fn queue_or_forward_deeplink(app: &AppHandle, shared: &Shared, uri: String) {
    {
        let mut s = lock_or_recover(shared);
        if let Some((last, at)) = &s.last_deeplink {
            if *last == uri && at.elapsed() < Duration::from_secs(3) {
                log!(
                    "SHELL_DEEPLINK_DEDUP action={}",
                    deeplink_action_for_log(&uri)
                );
                return;
            }
        }
        s.last_deeplink = Some((uri.clone(), Instant::now()));
        if s.url.is_none() {
            s.pending_deeplinks.push(uri.clone());
            log!(
                "SHELL_DEEPLINK_QUEUED action={} pending={}",
                deeplink_action_for_log(&uri),
                s.pending_deeplinks.len()
            );
            show_main(app);
            return;
        }
    }
    let app2 = app.clone();
    let shared2 = shared.clone();
    std::thread::spawn(move || forward_deeplink(&app2, &shared2, &uri));
}

fn forward_deeplink(app: &AppHandle, shared: &Shared, uri: &str) {
    let core_url = lock_or_recover(shared).url.clone();
    let Some(core_url) = core_url else {
        lock_or_recover(shared)
            .pending_deeplinks
            .push(uri.to_string());
        return;
    };
    let action = deeplink_action_for_log(uri);
    let mut status = post_deeplink(shared, &core_url, uri, false);
    if status == Some(401) {
        status = post_deeplink(shared, &core_url, uri, true);
    }
    match status {
        Some(200) => log!("SHELL_DEEPLINK_FORWARDED action={action} status=200"),
        other => {
            log!("SHELL_DEEPLINK_FORWARD_FAILED action={action} status={other:?}");
            let _ = notify_internal(
                app,
                "深链处理失败",
                &format!("核心拒绝或未响应（{other:?}），链接可能已过期或参数不合法。"),
            );
        }
    }
    show_main(app);
}

fn post_deeplink(shared: &Shared, core_url: &str, uri: &str, refresh_token: bool) -> Option<u16> {
    let token = {
        let mut s = lock_or_recover(shared);
        if refresh_token {
            s.core_token = None;
        }
        s.core_token.clone()
    };
    let token = match token {
        Some(t) => t,
        None => {
            let fresh = fetch_core_token(core_url)?;
            lock_or_recover(shared).core_token = Some(fresh.clone());
            fresh
        }
    };
    let body = serde_json::json!({ "uri": uri }).to_string();
    let (status, _) = http_request(
        core_url,
        "POST",
        "/api/deeplink/receive",
        &[("Content-Type", "application/json"), ("X-AG-Token", &token)],
        Some(&body),
        Duration::from_secs(5),
    )?;
    Some(status)
}

fn fetch_core_token(core_url: &str) -> Option<String> {
    let (status, body) = http_request(core_url, "GET", "/", &[], None, Duration::from_secs(5))?;
    if status != 200 {
        return None;
    }
    extract_core_token(&body)
}

pub fn http_request(
    core_url: &str,
    method: &str,
    path: &str,
    headers: &[(&str, &str)],
    body: Option<&str>,
    timeout: Duration,
) -> Option<(u16, String)> {
    let authority = core_url.strip_prefix("http://")?.split('/').next()?;
    let addr: std::net::SocketAddr = authority.parse().ok()?;
    let mut stream = TcpStream::connect_timeout(&addr, timeout.min(Duration::from_secs(3))).ok()?;
    let _ = stream.set_write_timeout(Some(Duration::from_secs(3)));
    let _ = stream.set_read_timeout(Some(timeout));
    let mut req = format!("{method} {path} HTTP/1.0\r\nHost: {authority}\r\nConnection: close\r\n");
    for (k, v) in headers {
        req.push_str(&format!("{k}: {v}\r\n"));
    }
    if let Some(b) = body {
        req.push_str(&format!("Content-Length: {}\r\n", b.len()));
    }
    req.push_str("\r\n");
    if let Some(b) = body {
        req.push_str(b);
    }
    stream.write_all(req.as_bytes()).ok()?;

    let mut raw = Vec::new();
    let mut buf = [0u8; 8192];
    loop {
        match stream.read(&mut buf) {
            Ok(0) => break,
            Ok(n) => {
                raw.extend_from_slice(&buf[..n]);
                if raw.len() > 4 * 1024 * 1024 {
                    break;
                }
            }
            Err(_) => break,
        }
    }
    parse_http_response(&raw)
}

fn on_core_ready(app: &AppHandle, shared: &Shared) {
    let pending: Vec<String> = {
        let mut s = lock_or_recover(shared);
        std::mem::take(&mut s.pending_deeplinks)
    };
    for uri in pending {
        let app2 = app.clone();
        let shared2 = shared.clone();
        std::thread::spawn(move || forward_deeplink(&app2, &shared2, &uri));
    }
    if shell_prefs().pet_visible && std::env::var("OHLAO_SHELL_PET").as_deref() != Ok("0") {
        create_or_show_pet(app, shared);
    }
    // Pre-warm hidden tray popover 1.2s after core ready so right-clicking the tray pops up in <15ms
    let app_tray = app.clone();
    let shared_tray = shared.clone();
    std::thread::spawn(move || {
        std::thread::sleep(Duration::from_millis(1200));
        if !lock_or_recover(&shared_tray).shutting_down {
            crate::tray_popover::ensure_tray_popover(&app_tray, &shared_tray);
        }
    });
}
