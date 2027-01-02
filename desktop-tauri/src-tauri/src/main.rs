//! 桌面壳（Tauri 2 + Rust）：模块化主入口，守护 Go 核心 sidecar（`--sidecar-serve`）。
//!
//! 模块边界：
//! - `state`        共享状态、构建期品牌常量与持久化偏好（含轻量驻留开关）
//! - `webview_mem`  WebView2 内存水位、进程参数、Win11 DWM 圆角/暗色同步、delay-load
//! - `sidecar`      Go 核心进程拉起、优雅退出、指数退避自愈、深链转发
//! - `pet`          16 向透明悬浮桌宠、区域点击穿透与拖拽零断触保护
//! - `tray_popover` 无原生灰菜单的托盘快捷面板（配置/用量/维护）
//! - `updater`      原子双文件替换升级与自动回滚
//! - `logging` / `util` / `win_job`
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod logging;
mod pet;
#[cfg(windows)]
mod pet_native;
#[cfg(windows)]
mod pet_video;
mod sidecar;
mod state;
mod tray_popover;
mod updater;
mod util;
mod webview_mem;
#[cfg(windows)]
mod win_job;

use std::path::{Path, PathBuf};
use std::process::Command;
#[cfg(unix)]
use std::sync::atomic::Ordering;
use std::time::{Duration, Instant};

use tauri::{
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    AppHandle, LogicalSize, Manager, PhysicalPosition, PhysicalSize, State, WebviewUrl,
    WebviewWindow, WebviewWindowBuilder, WindowEvent,
};
use tauri_plugin_autostart::{MacosLauncher, ManagerExt as AutostartManagerExt};
use tauri_plugin_global_shortcut::{Code, GlobalShortcutExt, Modifiers, Shortcut, ShortcutState};
use tauri_plugin_notification::NotificationExt;
use tauri_runtime::ResizeDirection;

use logging::{init_log, log_dir, logln};
use pet::{
    pet_bridge_log, pet_close_overlay, pet_drag_window, pet_focus_main, pet_hide,
    pet_set_click_through, pet_set_dragging, pet_set_regions, pet_show, set_pet_click_through,
    spawn_pet_cursor_thread,
};
#[cfg(unix)]
use sidecar::SIGNAL_QUIT;
use sidecar::{handle_deeplink, init_deeplink, spawn_monitor, start_core, stop_core};
use state::{
    init_shell_prefs, new_shared, save_shell_prefs, shell_prefs, update_shell_prefs,
    update_shell_prefs_in_memory, Shared, SharedState, APP_TITLE, CORE_NAME, DEEP_LINK_SCHEME,
    TARGET_TRIPLE, TRAY_ICON,
};
use tray_popover::{
    toggle_tray_popover, tray_popover_get_state, tray_popover_hide, tray_popover_open_logs,
    tray_popover_open_main, tray_popover_restart_core, tray_popover_set_expanded,
    tray_popover_set_lightweight, tray_popover_sync_main, tray_popover_toggle_top,
};
use util::{html_escape, is_deeplink_url, lock_or_recover, percent_encode};
use webview_mem::{
    apply_win11_chrome, configure_webview2_memory_profile, preload_runtime_webview2_loader,
    resume_webview, suspend_webview, trim_process_working_set,
};

macro_rules! log {
    ($($arg:tt)*) => { logln(&format!($($arg)*)) };
}

// ---------------------------------------------------------------- 信号处理

#[cfg(unix)]
extern "C" fn on_signal(_sig: i32) {
    SIGNAL_QUIT.store(true, Ordering::SeqCst);
}

#[cfg(unix)]
fn install_signal_handlers() {
    let handler = on_signal as *const () as usize;
    unsafe {
        libc::signal(libc::SIGTERM, handler);
        libc::signal(libc::SIGINT, handler);
    }
}

#[cfg(not(unix))]
fn install_signal_handlers() {}

// ---------------------------------------------------------------- 全局热键解析与统一管理

#[derive(Clone, serde::Serialize)]
#[serde(rename_all = "camelCase")]
struct ShellHotkeyState {
    enabled: bool,
    combo: String,
    registered: bool,
}

fn parse_hotkey_combo(raw: &str) -> Result<(String, Shortcut), String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return Err("快捷键不能为空".into());
    }
    let mut mods = Modifiers::empty();
    let mut key_code: Option<Code> = None;
    let mut key_label = String::new();
    for part in trimmed.split('+').map(|p| p.trim()).filter(|p| !p.is_empty()) {
        match part.to_ascii_lowercase().as_str() {
            "ctrl" | "control" => mods |= Modifiers::CONTROL,
            "alt" | "option" => mods |= Modifiers::ALT,
            "shift" => mods |= Modifiers::SHIFT,
            "meta" | "win" | "super" | "cmd" | "command" => mods |= Modifiers::META,
            other => {
                if key_code.is_some() {
                    return Err(format!("不支持多个主键: {trimmed}"));
                }
                let (c, lbl) = match other {
                    "a" => (Code::KeyA, "A"),
                    "b" => (Code::KeyB, "B"),
                    "c" => (Code::KeyC, "C"),
                    "d" => (Code::KeyD, "D"),
                    "e" => (Code::KeyE, "E"),
                    "f" => (Code::KeyF, "F"),
                    "g" => (Code::KeyG, "G"),
                    "h" => (Code::KeyH, "H"),
                    "i" => (Code::KeyI, "I"),
                    "j" => (Code::KeyJ, "J"),
                    "k" => (Code::KeyK, "K"),
                    "l" => (Code::KeyL, "L"),
                    "m" => (Code::KeyM, "M"),
                    "n" => (Code::KeyN, "N"),
                    "o" => (Code::KeyO, "O"),
                    "p" => (Code::KeyP, "P"),
                    "q" => (Code::KeyQ, "Q"),
                    "r" => (Code::KeyR, "R"),
                    "s" => (Code::KeyS, "S"),
                    "t" => (Code::KeyT, "T"),
                    "u" => (Code::KeyU, "U"),
                    "v" => (Code::KeyV, "V"),
                    "w" => (Code::KeyW, "W"),
                    "x" => (Code::KeyX, "X"),
                    "y" => (Code::KeyY, "Y"),
                    "z" => (Code::KeyZ, "Z"),
                    "space" => (Code::Space, "Space"),
                    "f1" => (Code::F1, "F1"),
                    "f2" => (Code::F2, "F2"),
                    "f3" => (Code::F3, "F3"),
                    "f4" => (Code::F4, "F4"),
                    "f5" => (Code::F5, "F5"),
                    "f6" => (Code::F6, "F6"),
                    "f7" => (Code::F7, "F7"),
                    "f8" => (Code::F8, "F8"),
                    "f9" => (Code::F9, "F9"),
                    "f10" => (Code::F10, "F10"),
                    "f11" => (Code::F11, "F11"),
                    "f12" => (Code::F12, "F12"),
                    _ => return Err(format!("不支持的按键: {part}")),
                };
                key_code = Some(c);
                key_label = lbl.to_string();
            }
        }
    }
    let Some(code) = key_code else {
        return Err(format!("快捷键缺少主键: {trimmed}"));
    };
    if mods.is_empty() {
        return Err("全局快捷键至少需要包含 Ctrl / Alt / Shift 之一".into());
    }
    let mut parts = Vec::new();
    if mods.contains(Modifiers::CONTROL) {
        parts.push("Ctrl");
    }
    if mods.contains(Modifiers::ALT) {
        parts.push("Alt");
    }
    if mods.contains(Modifiers::SHIFT) {
        parts.push("Shift");
    }
    if mods.contains(Modifiers::META) {
        parts.push("Meta");
    }
    parts.push(key_label.as_str());
    Ok((parts.join("+"), Shortcut::new(Some(mods), code)))
}

fn apply_shell_hotkey(
    app: &AppHandle,
    shared: &Shared,
    enabled: bool,
    combo_raw: &str,
) -> Result<ShellHotkeyState, String> {
    let prev = {
        let mut s = lock_or_recover(shared);
        s.active_hotkey.take()
    };
    if let Some(old) = prev {
        let _ = app.global_shortcut().unregister(old);
    }

    let fallback_combo = shell_prefs().hotkey_combo;
    let target_raw = if combo_raw.trim().is_empty() {
        fallback_combo.as_str()
    } else {
        combo_raw.trim()
    };
    let (canonical, shortcut) = parse_hotkey_combo(target_raw)?;

    if !enabled {
        update_shell_prefs(|p| {
            p.hotkey_enabled = false;
            p.hotkey_combo = canonical.clone();
        });
        log!("SHELL_HOTKEY_DISABLED combo={canonical}");
        return Ok(ShellHotkeyState {
            enabled: false,
            combo: canonical,
            registered: false,
        });
    }

    if let Err(e) = app.global_shortcut().register(shortcut) {
        if let Some(old) = prev {
            if app.global_shortcut().register(old).is_ok() {
                lock_or_recover(shared).active_hotkey = Some(old);
            }
        }
        log!("SHELL_HOTKEY_FAILED combo={canonical} err={e}");
        return Err(format!("注册全局快捷键 {canonical} 失败（可能已被其他程序占用）: {e}"));
    }

    lock_or_recover(shared).active_hotkey = Some(shortcut);
    update_shell_prefs(|p| {
        p.hotkey_enabled = true;
        p.hotkey_combo = canonical.clone();
    });
    log!("SHELL_HOTKEY_REGISTERED {canonical}");
    Ok(ShellHotkeyState {
        enabled: true,
        combo: canonical,
        registered: true,
    })
}

// ---------------------------------------------------------------- 主窗口几何边界夹紧与持久化

const DEFAULT_RESTORE_LOGICAL_W: f64 = 1040.0;
const DEFAULT_RESTORE_LOGICAL_H: f64 = 680.0;
const MIN_WINDOW_LOGICAL_W: f64 = 800.0;
const MIN_WINDOW_LOGICAL_H: f64 = 600.0;
const MINI_WIN_LOGICAL_W: f64 = 420.0;
const MINI_WIN_LOGICAL_H: f64 = 640.0;
const MINI_MIN_LOGICAL_W: f64 = 360.0;
const MINI_MIN_LOGICAL_H: f64 = 480.0;

fn mini_window_geometry(mx: i32, my: i32, mw: u32, mh: u32, scale: f64) -> (i32, i32, u32, u32) {
    let s = if scale.is_finite() && scale > 0.25 {
        scale
    } else {
        1.0
    };
    let mon_lw = (mw as f64) / s;
    let mon_lh = (mh as f64) / s;
    let lw = MINI_WIN_LOGICAL_W.min((mon_lw * 0.42).max(MINI_MIN_LOGICAL_W));
    let lh = MINI_WIN_LOGICAL_H.min((mon_lh * 0.82).max(MINI_MIN_LOGICAL_H));
    let pw = (lw * s).round().clamp(340.0, mw.max(340) as f64) as u32;
    let ph = (lh * s).round().clamp(440.0, mh.max(440) as f64) as u32;
    let margin = (22.0 * s).round() as u32;
    let px = mx + mw.saturating_sub(pw + margin) as i32;
    let py = my + (mh.saturating_sub(ph) / 2) as i32;
    (px, py, pw, ph)
}

fn emit_mini_state(win: &WebviewWindow, is_mini: bool) {
    let flag = if is_mini { "true" } else { "false" };
    let script = format!(
        "window.__OHLAO_WIN_MINI__={flag};window.dispatchEvent(new CustomEvent('ohlao:win-mini',{{detail:{{mini:{flag}}}}}));"
    );
    let _ = win.eval(&script);
}

fn is_oversized_restore_rect(w: u32, h: u32, monitor_w: u32, monitor_h: u32) -> bool {
    if monitor_w == 0 || monitor_h == 0 {
        return false;
    }
    (w as u64) * 100 >= (monitor_w as u64) * 84 || (h as u64) * 100 >= (monitor_h as u64) * 84
}

fn compact_restore_geometry(
    mx: i32,
    my: i32,
    mw: u32,
    mh: u32,
    scale: f64,
) -> (i32, i32, u32, u32) {
    let s = if scale.is_finite() && scale > 0.25 {
        scale
    } else {
        1.0
    };
    let mon_lw = (mw as f64) / s;
    let mon_lh = (mh as f64) / s;
    let min_lw = MIN_WINDOW_LOGICAL_W.min((mon_lw * 0.80).max(640.0));
    let min_lh = MIN_WINDOW_LOGICAL_H.min((mon_lh * 0.80).max(480.0));
    let target_lw = DEFAULT_RESTORE_LOGICAL_W
        .min(mon_lw * 0.72)
        .max(min_lw);
    let target_lh = DEFAULT_RESTORE_LOGICAL_H
        .min(mon_lh * 0.74)
        .max(min_lh);
    let pw = (target_lw * s).round().clamp(640.0, mw.max(640) as f64) as u32;
    let ph = (target_lh * s).round().clamp(480.0, mh.max(480) as f64) as u32;
    let px = mx + (mw.saturating_sub(pw) / 2) as i32;
    let py = my + (mh.saturating_sub(ph) / 2) as i32;
    (px, py, pw, ph)
}

fn active_monitor_info(win: &WebviewWindow) -> Option<(i32, i32, u32, u32, f64)> {
    let m = win
        .current_monitor()
        .ok()
        .flatten()
        .or_else(|| win.primary_monitor().ok().flatten())?;
    let p = m.position();
    let s = m.size();
    Some((p.x, p.y, s.width, s.height, m.scale_factor()))
}

fn emit_maximized_state(win: &WebviewWindow, is_max: bool) {
    let flag = if is_max { "true" } else { "false" };
    let script = format!(
        "window.__OHLAO_WIN_MAXIMIZED__={flag};window.dispatchEvent(new CustomEvent('ohlao:win-maximized',{{detail:{{maximized:{flag}}}}}));"
    );
    let _ = win.eval(&script);
}

fn clamp_window_geometry(
    x: i32,
    y: i32,
    w: u32,
    h: u32,
    monitors: &[(i32, i32, u32, u32)],
) -> (i32, i32, u32, u32) {
    if monitors.is_empty() {
        return (x, y, w.max(800), h.max(620));
    }
    let cx = x as i64 + (w as i64) / 2;
    let cy = y as i64 + (h as i64) / 2;
    let target = monitors
        .iter()
        .copied()
        .find(|&(mx, my, mw, mh)| {
            cx >= mx as i64
                && cx < mx as i64 + mw as i64
                && cy >= my as i64
                && cy < my as i64 + mh as i64
        })
        .unwrap_or(monitors[0]);

    let (mx, my, mw, mh) = target;
    let max_w = mw.max(800);
    let max_h = mh.max(620);
    let cw = w.clamp(800, max_w);
    let ch = h.clamp(620, max_h);
    let max_x = mx + mw.saturating_sub(cw) as i32;
    let max_y = my + mh.saturating_sub(ch) as i32;
    let cx_clamped = x.clamp(mx, max_x.max(mx));
    let cy_clamped = y.clamp(my, max_y.max(my));
    (cx_clamped, cy_clamped, cw, ch)
}

fn collect_monitor_rects(app: &AppHandle) -> Vec<(i32, i32, u32, u32)> {
    let mut rects = Vec::new();
    if let Ok(Some(primary)) = app.primary_monitor() {
        let p = primary.position();
        let s = primary.size();
        rects.push((p.x, p.y, s.width, s.height));
    }
    if let Ok(list) = app.available_monitors() {
        for m in list {
            let p = m.position();
            let s = m.size();
            let rect = (p.x, p.y, s.width, s.height);
            if !rects.contains(&rect) {
                rects.push(rect);
            }
        }
    }
    rects
}

fn capture_main_window_geometry(win: &WebviewWindow, shared: &Shared, force_flush: bool) {
    if win.is_minimized().unwrap_or(false) || lock_or_recover(shared).mini_mode {
        return;
    }
    let is_max = win.is_maximized().unwrap_or(false);
    let max_changed = {
        let mut s = lock_or_recover(shared);
        let changed = s.last_maximized != Some(is_max);
        s.last_maximized = Some(is_max);
        changed
    };
    if max_changed {
        emit_maximized_state(win, is_max);
    }
    if is_max {
        update_shell_prefs_in_memory(|p| {
            p.window_maximized = true;
        });
    } else if let (Ok(pos), Ok(size)) = (win.outer_position(), win.inner_size()) {
        // 过滤 Windows 最小化/异常坐标 (-32000, -32000)、退化尺寸，以及最大化过渡期的近全屏尺寸污染
        let oversized = active_monitor_info(win)
            .map(|(_, _, mw, mh, _)| is_oversized_restore_rect(size.width, size.height, mw, mh))
            .unwrap_or(false);
        if pos.x > -16000 && pos.y > -16000 && size.width >= 640 && size.height >= 480 {
            update_shell_prefs_in_memory(|p| {
                if !oversized {
                    p.window_x = Some(pos.x);
                    p.window_y = Some(pos.y);
                    p.window_w = Some(size.width);
                    p.window_h = Some(size.height);
                }
                p.window_maximized = false;
            });
        }
    }
    let should_flush = if force_flush {
        true
    } else {
        let mut s = lock_or_recover(shared);
        let due = s
            .last_geom_flush
            .map(|t| t.elapsed() >= Duration::from_millis(800))
            .unwrap_or(true);
        if due {
            s.last_geom_flush = Some(Instant::now());
        }
        due
    };
    if should_flush {
        if force_flush {
            lock_or_recover(shared).last_geom_flush = Some(Instant::now());
        }
        save_shell_prefs();
    }
}

// ---------------------------------------------------------------- 主窗口生命周期（支持轻量驻留按需销毁/重建）

fn build_main_window(
    app: &AppHandle,
    shared: &Shared,
    init_nav_json: Option<&str>,
) -> tauri::Result<WebviewWindow> {
    let (core_url, dark, always_on_top) = {
        let s = lock_or_recover(shared);
        (s.url.clone(), s.dark_theme, s.always_on_top)
    };
    let target_url = core_url
        .as_deref()
        .and_then(|u| u.parse::<tauri::Url>().ok())
        .map(WebviewUrl::External)
        .unwrap_or_else(|| WebviewUrl::App("index.html".into()));

    let prefs = shell_prefs();
    let has_saved_geom = prefs.window_x.is_some()
        && prefs.window_y.is_some()
        && prefs.window_w.is_some()
        && prefs.window_h.is_some();

    let mut builder = WebviewWindowBuilder::new(app, "main", target_url)
        .title(APP_TITLE)
        .decorations(false)
        .shadow(true)
        .inner_size(DEFAULT_RESTORE_LOGICAL_W, DEFAULT_RESTORE_LOGICAL_H)
        .min_inner_size(MIN_WINDOW_LOGICAL_W, MIN_WINDOW_LOGICAL_H)
        .always_on_top(always_on_top)
        .visible(false);

    let init_max_flag = if prefs.window_maximized { "true" } else { "false" };
    let max_init_script = format!("window.__OHLAO_WIN_MAXIMIZED__={init_max_flag};window.__OHLAO_WIN_MINI__=false;");
    builder = builder.initialization_script(&max_init_script);

    if let Some(safe_json) = init_nav_json {
        let script = format!(
            "(function(){{\
               var detail={safe_json};\
               var fire=function(){{window.dispatchEvent(new CustomEvent('ohlao:tray-nav',{{detail:detail}}));}};\
               window.addEventListener('DOMContentLoaded',function(){{setTimeout(fire,320);setTimeout(fire,900);}},{{once:true}});\
             }})();"
        );
        builder = builder.initialization_script(&script);
    }

    let win = builder.build()?;
    let mut restored_geom_applied = false;
    if has_saved_geom {
        let rects = collect_monitor_rects(app);
        let (cx, cy, cw, ch) = clamp_window_geometry(
            prefs.window_x.unwrap_or(0),
            prefs.window_y.unwrap_or(0),
            prefs.window_w.unwrap_or(DEFAULT_RESTORE_LOGICAL_W as u32),
            prefs.window_h.unwrap_or(DEFAULT_RESTORE_LOGICAL_H as u32),
            &rects,
        );
        let target_mon = rects
            .iter()
            .copied()
            .find(|&(mx, my, mw, mh)| {
                let mid_x = cx as i64 + (cw as i64) / 2;
                let mid_y = cy as i64 + (ch as i64) / 2;
                mid_x >= mx as i64
                    && mid_x < mx as i64 + mw as i64
                    && mid_y >= my as i64
                    && mid_y < my as i64 + mh as i64
            })
            .or_else(|| rects.first().copied());
        let saved_oversized = target_mon
            .map(|(_, _, mw, mh)| is_oversized_restore_rect(cw, ch, mw, mh))
            .unwrap_or(false);
        if !saved_oversized {
            let _ = win.set_size(PhysicalSize::new(cw, ch));
            let _ = win.set_position(PhysicalPosition::new(cx, cy));
            restored_geom_applied = true;
        }
    }
    if !restored_geom_applied {
        if let Some((mx, my, mw, mh, scale)) = active_monitor_info(&win) {
            let (px, py, pw, ph) = compact_restore_geometry(mx, my, mw, mh, scale);
            let _ = win.set_size(PhysicalSize::new(pw, ph));
            let _ = win.set_position(PhysicalPosition::new(px, py));
            update_shell_prefs_in_memory(|p| {
                p.window_x = Some(px);
                p.window_y = Some(py);
                p.window_w = Some(pw);
                p.window_h = Some(ph);
            });
            save_shell_prefs();
        }
    }
    apply_win11_chrome(&win, dark);
    {
        let mut s = lock_or_recover(shared);
        s.last_maximized = Some(prefs.window_maximized);
        s.mini_mode = false;
    }
    let _ = win.show();
    if prefs.window_maximized {
        let _ = win.maximize();
    }
    emit_maximized_state(&win, prefs.window_maximized);

    let app_handle = app.clone();
    let shared_ev = shared.clone();
    let win_ev = win.clone();
    win.on_window_event(move |event| match event {
        WindowEvent::CloseRequested { api, .. } => {
            if lock_or_recover(&shared_ev).shutting_down {
                return;
            }
            api.prevent_close();
            hide_or_destroy_main(&app_handle);
        }
        WindowEvent::Moved(_) | WindowEvent::Resized(_) => {
            capture_main_window_geometry(&win_ev, &shared_ev, false);
        }
        _ => {}
    });

    log!("SHELL_WINDOW_CREATED");
    Ok(win)
}

pub fn hide_or_destroy_main(app: &AppHandle) {
    let Some(w) = app.get_webview_window("main") else {
        return;
    };
    if let Some(st) = app.try_state::<SharedState>() {
        capture_main_window_geometry(&w, &st.0, true);
    }
    if shell_prefs().lightweight_mode {
        let _ = w.destroy();
        trim_process_working_set();
        log!("SHELL_MAIN_DESTROYED_LIGHTWEIGHT");
    } else {
        let _ = w.hide();
        suspend_webview(&w);
        trim_process_working_set();
        log!("SHELL_HIDDEN_TO_TRAY");
    }
}

pub fn navigate_main(app: &AppHandle, url: &str) {
    if let Some(win) = app.get_webview_window("main") {
        match url.parse() {
            Ok(u) => {
                if let Err(e) = win.navigate(u) {
                    log!("SHELL_NAVIGATE_FAILED {e}");
                }
            }
            Err(e) => log!("SHELL_NAVIGATE_BAD_URL {url} {e}"),
        }
    }
}

pub fn show_main(app: &AppHandle) {
    show_main_with_nav(app, None);
}

pub fn show_main_with_nav(app: &AppHandle, route_json: Option<String>) {
    let safe_nav = route_json
        .filter(|s| !s.trim().is_empty())
        .and_then(|raw| serde_json::from_str::<serde_json::Value>(&raw).ok())
        .and_then(|val| serde_json::to_string(&val).ok());

    if let Some(win) = app.get_webview_window("main") {
        resume_webview(&win);
        let want_max = shell_prefs().window_maximized
            && app
                .try_state::<SharedState>()
                .map(|st| !lock_or_recover(&st.0).mini_mode)
                .unwrap_or(false);
        let _ = win.show();
        let _ = win.unminimize();
        if want_max {
            let _ = win.maximize();
        }
        let _ = win.set_focus();
        if let Some(safe) = safe_nav {
            let _ = win.eval(format!(
                "window.dispatchEvent(new CustomEvent('ohlao:tray-nav', {{ detail: {safe} }}));"
            ));
        }
        return;
    }

    // 轻量驻留模式下主窗口已被销毁：按需即时重建主窗口并透传目标路由
    if let Some(state) = app.try_state::<SharedState>() {
        match build_main_window(app, &state.0, safe_nav.as_deref()) {
            Ok(win) => {
                // build_main_window 已按偏好完成 show 与 maximize，切勿再次调用 win.show() 避免 Windows 还原最大化
                let _ = win.set_focus();
                log!("SHELL_MAIN_RECREATED_ON_DEMAND");
            }
            Err(e) => log!("SHELL_MAIN_RECREATE_FAILED {e}"),
        }
    }
}

pub fn toggle_main(app: &AppHandle) {
    if let Some(win) = app.get_webview_window("main") {
        if win.is_visible().unwrap_or(false) {
            hide_or_destroy_main(app);
            log!("SHELL_WINDOW_HIDDEN");
        } else {
            show_main(app);
            log!("SHELL_WINDOW_SHOWN");
        }
    } else {
        show_main(app);
        log!("SHELL_WINDOW_SHOWN via=recreate");
    }
}

pub fn show_error_page(app: &AppHandle, title: &str, detail: &str) {
    let log_hint = log_dir()
        .map(|d| d.display().to_string())
        .unwrap_or_else(|| "（日志目录未知）".into());
    let html = format!(
        "<!doctype html><html lang=\"zh-CN\"><head><meta charset=\"utf-8\">\
         <title>{}</title><style>\
         html,body{{margin:0;height:100%;background:#0b1020;color:#e8ecf8;\
         font-family:system-ui,-apple-system,'Segoe UI','Microsoft YaHei',sans-serif}}\
         .wrap{{max-width:640px;margin:10vh auto;padding:0 28px;line-height:1.7}}\
         .bar{{height:38px;display:flex;align-items:center;justify-content:space-between;\
         padding:0 14px;background:#101730;border-bottom:1px solid #222e55;user-select:none}}\
         .bar button{{background:transparent;border:0;color:#c4cdea;cursor:pointer;font-size:14px;padding:4px 8px}}\
         h1{{font-size:22px}} .detail{{background:#141c38;border:1px solid #26325a;\
         border-radius:10px;padding:14px 16px;white-space:pre-wrap;word-break:break-all;\
         font-size:13px;color:#c4cdea}} .hint{{color:#9aa7c7;font-size:13px}}\
         </style></head><body>\
         <div class=\"bar\" onmousedown=\"if(!event.target.closest('button'))window.__TAURI_INTERNALS__&&window.__TAURI_INTERNALS__.invoke('shell_win_drag')\">\
         <span>{}</span>\
         <button onclick=\"window.__TAURI_INTERNALS__&&window.__TAURI_INTERNALS__.invoke('shell_win_hide_tray')\">✕</button>\
         </div>\
         <div class=\"wrap\">\
         <h1>{}</h1><div class=\"detail\">{}</div>\
         <p class=\"hint\">可从系统托盘面板选择「重启服务」重试，或「退出」后重新打开。\
         详细日志：{}（shell.log / core.log）。</p>\
         </div></body></html>",
        html_escape(APP_TITLE),
        html_escape(APP_TITLE),
        html_escape(title),
        html_escape(detail),
        html_escape(&log_hint),
    );
    let url = format!("data:text/html;charset=utf-8,{}", percent_encode(&html));
    show_main(app);
    navigate_main(app, &url);
}

pub fn open_log_dir() {
    if let Some(dir) = log_dir() {
        #[cfg(target_os = "windows")]
        let _ = Command::new("explorer").arg(dir).spawn();
        #[cfg(target_os = "macos")]
        let _ = Command::new("open").arg(dir).spawn();
        #[cfg(target_os = "linux")]
        let _ = Command::new("xdg-open").arg(dir).spawn();
    }
}

fn quit_app(app: &AppHandle, shared: &Shared) {
    if let Some(w) = app.get_webview_window("main") {
        capture_main_window_geometry(&w, shared, true);
    }
    {
        let mut s = lock_or_recover(shared);
        s.shutting_down = true;
    }
    #[cfg(windows)]
    pet_native::stop_native_pet();
    stop_core(shared);
    log!("SHELL_QUIT");
    app.exit(0);
}

pub fn notify_internal(app: &AppHandle, title: &str, body: &str) -> Result<(), String> {
    let title: String = title.chars().take(120).collect();
    let body: String = body.chars().take(500).collect();
    if title.trim().is_empty() {
        return Err("通知标题为空".into());
    }
    app.notification()
        .builder()
        .title(&title)
        .body(&body)
        .show()
        .map_err(|e| format!("系统通知失败: {e}"))?;
    log!("SHELL_NOTIFY title={title}");
    Ok(())
}

fn set_autostart(app: &AppHandle, enabled: bool) -> Result<(), String> {
    let mgr = app.autolaunch();
    if enabled { mgr.enable() } else { mgr.disable() }
        .map_err(|e| format!("自启动设置失败: {e}"))?;
    Ok(())
}

// ---------------------------------------------------------------- Shell Commands

#[tauri::command]
fn shell_notify(app: AppHandle, title: String, body: String) -> Result<(), String> {
    notify_internal(&app, &title, &body)
}

#[tauri::command]
fn shell_refresh_tray(app: AppHandle) {
    if let Some(w) = app.get_webview_window("tray-panel") {
        let _ = w.eval("window.dispatchEvent(new CustomEvent('ohlao:tray-refresh'));");
    }
}

#[tauri::command]
fn shell_set_theme_mode(app: AppHandle, state: State<'_, SharedState>, dark: bool) {
    lock_or_recover(&state.0).dark_theme = dark;
    if let Some(w) = app.get_webview_window("main") {
        apply_win11_chrome(&w, dark);
    }
}

#[tauri::command]
fn shell_autostart_get(app: AppHandle) -> Result<bool, String> {
    app.autolaunch().is_enabled().map_err(|e| e.to_string())
}

#[tauri::command]
fn shell_autostart_set(app: AppHandle, enabled: bool) -> Result<(), String> {
    set_autostart(&app, enabled)?;
    log!("SHELL_AUTOSTART_SET enabled={enabled} via=command");
    Ok(())
}

#[tauri::command]
fn shell_hotkey_get(state: State<'_, SharedState>) -> ShellHotkeyState {
    let prefs = shell_prefs();
    let registered = lock_or_recover(&state.0).active_hotkey.is_some();
    ShellHotkeyState {
        enabled: prefs.hotkey_enabled,
        combo: prefs.hotkey_combo,
        registered,
    }
}

#[tauri::command]
fn shell_hotkey_set(
    app: AppHandle,
    state: State<'_, SharedState>,
    enabled: bool,
    combo: Option<String>,
) -> Result<ShellHotkeyState, String> {
    let next_combo = combo.unwrap_or_else(|| shell_prefs().hotkey_combo);
    apply_shell_hotkey(&app, &state.0, enabled, &next_combo)
}

#[tauri::command]
fn shell_deeplink_scheme() -> String {
    DEEP_LINK_SCHEME.to_string()
}

#[tauri::command]
fn shell_win_drag(window: WebviewWindow) -> Result<(), String> {
    window.start_dragging().map_err(|e| e.to_string())
}

#[tauri::command]
fn shell_win_resize(window: WebviewWindow, edge: String) -> Result<(), String> {
    let dir = match edge.as_str() {
        "n" => ResizeDirection::North,
        "s" => ResizeDirection::South,
        "w" => ResizeDirection::West,
        "e" => ResizeDirection::East,
        "nw" => ResizeDirection::NorthWest,
        "ne" => ResizeDirection::NorthEast,
        "sw" => ResizeDirection::SouthWest,
        "se" => ResizeDirection::SouthEast,
        _ => return Err(format!("未知缩放方向: {edge}")),
    };
    window
        .as_ref()
        .window()
        .start_resize_dragging(dir)
        .map_err(|e| e.to_string())
}

#[tauri::command]
fn shell_win_minimize(window: WebviewWindow) -> Result<(), String> {
    window.minimize().map_err(|e| e.to_string())
}

fn exit_mini_mode_inner(
    window: &WebviewWindow,
    shared: &Shared,
    force_maximize: Option<bool>,
) -> Result<bool, String> {
    let (want_max, saved_geom, orig_top) = {
        let mut s = lock_or_recover(shared);
        s.mini_mode = false;
        let wm = force_maximize.unwrap_or(s.pre_mini_maximized);
        let g = s.pre_mini_geom.take();
        (wm, g, s.always_on_top)
    };
    let _ = window.set_always_on_top(orig_top);
    let _ = window.set_min_size(Some(LogicalSize::new(
        MIN_WINDOW_LOGICAL_W,
        MIN_WINDOW_LOGICAL_H,
    )));
    if let Some((x, y, w, h)) = saved_geom {
        let _ = window.set_size(PhysicalSize::new(w, h));
        let _ = window.set_position(PhysicalPosition::new(x, y));
    } else if let Some((mx, my, mw, mh, scale)) = active_monitor_info(window) {
        let (px, py, pw, ph) = compact_restore_geometry(mx, my, mw, mh, scale);
        let _ = window.set_size(PhysicalSize::new(pw, ph));
        let _ = window.set_position(PhysicalPosition::new(px, py));
    }
    if want_max {
        window.maximize().map_err(|e| e.to_string())?;
    }
    update_shell_prefs(|p| {
        p.window_maximized = want_max;
    });
    lock_or_recover(shared).last_maximized = Some(want_max);
    emit_mini_state(window, false);
    emit_maximized_state(window, want_max);
    Ok(want_max)
}

#[tauri::command]
fn shell_win_toggle_maximize(
    window: WebviewWindow,
    state: State<'_, SharedState>,
) -> Result<bool, String> {
    if lock_or_recover(&state.0).mini_mode {
        return exit_mini_mode_inner(&window, &state.0, Some(true));
    }
    let is_max = window.is_maximized().map_err(|e| e.to_string())?;
    if is_max {
        window.unmaximize().map_err(|e| e.to_string())?;
        if let Some((mx, my, mw, mh, scale)) = active_monitor_info(&window) {
            let needs_compact = window
                .inner_size()
                .map(|sz| is_oversized_restore_rect(sz.width, sz.height, mw, mh))
                .unwrap_or(true);
            if needs_compact {
                let (px, py, pw, ph) = compact_restore_geometry(mx, my, mw, mh, scale);
                let _ = window.set_size(PhysicalSize::new(pw, ph));
                let _ = window.set_position(PhysicalPosition::new(px, py));
                update_shell_prefs(|p| {
                    p.window_x = Some(px);
                    p.window_y = Some(py);
                    p.window_w = Some(pw);
                    p.window_h = Some(ph);
                    p.window_maximized = false;
                });
            }
        }
        emit_maximized_state(&window, false);
        Ok(false)
    } else {
        window.maximize().map_err(|e| e.to_string())?;
        update_shell_prefs(|p| {
            p.window_maximized = true;
        });
        emit_maximized_state(&window, true);
        Ok(true)
    }
}

pub fn toggle_mini_window(window: &WebviewWindow, shared: &Shared) -> Result<bool, String> {
    let currently_mini = lock_or_recover(shared).mini_mode;
    if currently_mini {
        let _ = exit_mini_mode_inner(window, shared, None)?;
        return Ok(false);
    }

    let is_max = window.is_maximized().unwrap_or(false);
    let saved_geom = if !is_max {
        if let (Ok(pos), Ok(sz)) = (window.outer_position(), window.inner_size()) {
            let oversized = active_monitor_info(window)
                .map(|(_, _, mw, mh, _)| is_oversized_restore_rect(sz.width, sz.height, mw, mh))
                .unwrap_or(false);
            if !oversized && pos.x > -16000 && pos.y > -16000 {
                Some((pos.x, pos.y, sz.width, sz.height))
            } else {
                None
            }
        } else {
            None
        }
    } else {
        let p = shell_prefs();
        match (p.window_x, p.window_y, p.window_w, p.window_h) {
            (Some(x), Some(y), Some(w), Some(h)) => Some((x, y, w, h)),
            _ => None,
        }
    };

    {
        let mut s = lock_or_recover(shared);
        s.mini_mode = true;
        s.pre_mini_maximized = is_max;
        s.pre_mini_geom = saved_geom;
        s.last_maximized = Some(false);
    }

    if is_max {
        let _ = window.unmaximize();
    }
    let _ = window.set_min_size(Some(LogicalSize::new(
        MINI_MIN_LOGICAL_W,
        MINI_MIN_LOGICAL_H,
    )));
    if let Some((mx, my, mw, mh, scale)) = active_monitor_info(window) {
        let (px, py, pw, ph) = mini_window_geometry(mx, my, mw, mh, scale);
        let _ = window.set_size(PhysicalSize::new(pw, ph));
        let _ = window.set_position(PhysicalPosition::new(px, py));
    }
    let _ = window.set_always_on_top(true);
    emit_maximized_state(window, false);
    emit_mini_state(window, true);
    Ok(true)
}

pub fn toggle_main_mini(app: &AppHandle, shared: &Shared) {
    if app.get_webview_window("main").is_none() {
        show_main(app);
    }
    if let Some(win) = app.get_webview_window("main") {
        resume_webview(&win);
        let _ = win.show();
        let _ = win.unminimize();
        let _ = toggle_mini_window(&win, shared);
        let _ = win.set_focus();
    }
}

#[tauri::command]
fn shell_win_toggle_mini(
    window: WebviewWindow,
    state: State<'_, SharedState>,
) -> Result<bool, String> {
    toggle_mini_window(&window, &state.0)
}

#[tauri::command]
fn shell_win_hide_tray(app: AppHandle) -> Result<(), String> {
    hide_or_destroy_main(&app);
    Ok(())
}

#[tauri::command]
fn shell_win_quit(app: AppHandle, state: State<'_, SharedState>) {
    quit_app(&app, &state.0);
}

#[tauri::command]
fn shell_apply_staged_update(
    app: AppHandle,
    state: State<'_, SharedState>,
    payload: updater::StagedUpdatePayload,
) -> Result<(), String> {
    let shell_exe = std::env::current_exe().map_err(|e| format!("无法定位当前壳路径: {e}"))?;
    let exe_dir = shell_exe
        .parent()
        .ok_or_else(|| "无法定位当前程序目录".to_string())?;
    let staging_dir = updater::validate_staging_dir(exe_dir, Path::new(&payload.staging_dir))?;

    let kind = payload.kind.trim().to_ascii_lowercase();
    let old_pid = std::process::id();

    if kind == "nsis" {
        let raw_installer = payload
            .installer_path
            .as_deref()
            .ok_or_else(|| "缺少 NSIS 安装器路径".to_string())?;
        let installer = updater::validate_file_inside_dir(&staging_dir, Path::new(raw_installer))?;
        updater::log_update_event(&format!(
            "applying nsis v{} installer={}",
            payload.new_version,
            installer.display()
        ));
        let app2 = app.clone();
        let shared2 = state.0.clone();
        std::thread::spawn(move || {
            {
                let mut s = lock_or_recover(&shared2);
                s.shutting_down = true;
            }
            stop_core(&shared2);
            if let Err(e) = updater::spawn_nsis_installer_after_exit(&installer, old_pid) {
                updater::log_update_event(&format!("nsis launch failed: {e}"));
                return;
            }
            app2.exit(0);
        });
        return Ok(());
    }

    if kind != "portable" {
        return Err(format!("不支持的升级包类型: {kind}"));
    }

    let raw_shell = payload
        .shell_path
        .as_deref()
        .ok_or_else(|| "缺少暂存桌面壳文件".to_string())?;
    let raw_core = payload
        .core_path
        .as_deref()
        .ok_or_else(|| "缺少暂存核心文件".to_string())?;
    let staged_shell = updater::validate_file_inside_dir(&staging_dir, Path::new(raw_shell))?;
    let staged_core = updater::validate_file_inside_dir(&staging_dir, Path::new(raw_core))?;
    let core_dst = lock_or_recover(&state.0)
        .core_path
        .clone()
        .unwrap_or_else(|| {
            let core_file = if cfg!(windows) {
                format!("{CORE_NAME}.exe")
            } else {
                CORE_NAME.to_string()
            };
            let runtime_path = exe_dir.join("runtime").join(&core_file);
            if runtime_path.exists() {
                runtime_path
            } else {
                exe_dir.join(core_file)
            }
        });

    updater::log_update_event(&format!(
        "applying portable v{} shell={} core={}",
        payload.new_version,
        shell_exe.display(),
        core_dst.display()
    ));

    let app2 = app.clone();
    let shared2 = state.0.clone();
    let new_ver = payload.new_version.clone();
    std::thread::spawn(move || {
        {
            let mut s = lock_or_recover(&shared2);
            s.shutting_down = true;
        }
        stop_core(&shared2);
        let stamp = updater::now_unix_secs();
        match updater::swap_binary_pair(&shell_exe, &staged_shell, &core_dst, &staged_core, stamp) {
            Ok(_) => {
                let _ = std::fs::remove_dir_all(&staging_dir);
                updater::log_update_event(&format!("swapped v{new_ver}, spawning relaunch"));
                if let Err(e) = updater::spawn_relaunch_after_exit(&shell_exe, old_pid) {
                    updater::log_update_event(&format!("relaunch failed: {e}"));
                }
                app2.exit(0);
            }
            Err(e) => {
                updater::log_update_event(&format!("swap failed: {e}"));
                {
                    let mut s = lock_or_recover(&shared2);
                    s.shutting_down = false;
                }
                start_core(&app2, &shared2, true);
                let _ = notify_internal(&app2, "升级失败已回滚", &e);
            }
        }
    });
    Ok(())
}

// ---------------------------------------------------------------- 主入口 & 测试钩子

fn main() {
    configure_webview2_memory_profile();
    preload_runtime_webview2_loader();
    install_signal_handlers();
    let shared = new_shared();
    let shared_hotkey = shared.clone();
    let shared_setup = shared.clone();
    let shared_exit = shared.clone();

    let app = tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, args, _cwd| {
            log!("SHELL_SINGLE_INSTANCE_SECOND_LAUNCH args={}", args.len());
            for a in &args {
                if is_deeplink_url(a, DEEP_LINK_SCHEME) {
                    handle_deeplink(app, a.clone());
                }
            }
            show_main(app);
        }))
        .plugin(tauri_plugin_deep_link::init())
        .plugin(tauri_plugin_autostart::init(
            MacosLauncher::LaunchAgent,
            Some(vec!["--autostart"]),
        ))
        .plugin(tauri_plugin_notification::init())
        .invoke_handler(tauri::generate_handler![
            shell_notify,
            shell_autostart_get,
            shell_autostart_set,
            shell_hotkey_get,
            shell_hotkey_set,
            shell_deeplink_scheme,
            shell_win_drag,
            shell_win_resize,
            shell_win_minimize,
            shell_win_toggle_maximize,
            shell_win_toggle_mini,
            shell_win_hide_tray,
            shell_win_quit,
            shell_apply_staged_update,
            shell_refresh_tray,
            shell_set_theme_mode,
            pet_drag_window,
            pet_set_dragging,
            pet_set_regions,
            pet_close_overlay,
            pet_focus_main,
            pet_show,
            pet_hide,
            pet_set_click_through,
            pet_bridge_log,
            tray_popover_hide,
            tray_popover_set_expanded,
            tray_popover_open_main,
            tray_popover_get_state,
            tray_popover_set_lightweight,
            tray_popover_toggle_top,
            tray_popover_restart_core,
            tray_popover_open_logs,
            tray_popover_sync_main
        ])
        .plugin(
            tauri_plugin_global_shortcut::Builder::new()
                .with_handler(move |app, shortcut, event| {
                    if event.state() == ShortcutState::Pressed {
                        let matched = lock_or_recover(&shared_hotkey)
                            .active_hotkey
                            .as_ref()
                            .is_some_and(|cur| cur == shortcut);
                        if matched {
                            log!("SHELL_HOTKEY_PRESSED {}", shell_prefs().hotkey_combo);
                            toggle_main(app);
                        }
                    }
                })
                .build(),
        )
        .setup(move |app| {
            let dir = app
                .path()
                .app_log_dir()
                .unwrap_or_else(|_| PathBuf::from("."));
            init_log(dir.clone());
            updater::cleanup_old_update_artifacts();
            log!(
                "SHELL_START title={} version={} target={} log_dir={} deeplink_scheme={DEEP_LINK_SCHEME}://",
                APP_TITLE,
                env!("CARGO_PKG_VERSION"),
                TARGET_TRIPLE,
                dir.display()
            );
            app.manage(SharedState(shared_setup.clone()));
            init_shell_prefs(app.handle());
            init_deeplink(app.handle(), &shared_setup);
            log!(
                "SHELL_AUTOSTART_STATE enabled={}",
                app.autolaunch().is_enabled().unwrap_or(false)
            );

            let silent_autostart = std::env::args().any(|a| a == "--autostart");
            if silent_autostart {
                log!("SHELL_SILENT_AUTOSTART_BOOT");
            } else {
                build_main_window(app.handle(), &shared_setup, None)?;
            }

            std::thread::spawn(|| {
                std::thread::sleep(Duration::from_secs(5));
                trim_process_working_set();
            });

            let shared_tray_click = shared_setup.clone();
            let tray = TrayIconBuilder::new()
                .icon(app.default_window_icon().cloned().expect("默认窗口图标"))
                .tooltip(APP_TITLE)
                .on_tray_icon_event(move |tray, event| {
                    if let TrayIconEvent::Click {
                        button: MouseButton::Left | MouseButton::Right,
                        button_state: MouseButtonState::Up,
                        position,
                        ..
                    } = event
                    {
                        toggle_tray_popover(
                            tray.app_handle(),
                            &shared_tray_click,
                            Some((position.x, position.y)),
                        );
                    }
                })
                .build(app)?;
            let _ = TRAY_ICON.set(tray);
            log!("SHELL_TRAY_READY");

            let init_prefs = shell_prefs();
            if init_prefs.hotkey_enabled {
                if let Err(e) = apply_shell_hotkey(
                    app.handle(),
                    &shared_setup,
                    true,
                    &init_prefs.hotkey_combo,
                ) {
                    log!("SHELL_HOTKEY_INIT_WARN {e}");
                }
            } else {
                log!("SHELL_HOTKEY_SKIPPED disabled=true");
            }

            {
                let app2 = app.handle().clone();
                let shared2 = shared_setup.clone();
                std::thread::spawn(move || start_core(&app2, &shared2, false));
            }
            spawn_monitor(app.handle().clone(), shared_setup.clone());
            spawn_pet_cursor_thread(app.handle().clone(), shared_setup.clone());
            install_test_hooks(app.handle().clone(), shared_setup.clone());
            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("Tauri 壳构建失败");

    app.run(move |_app, event| match event {
        // 关键：轻量驻留模式销毁主窗 WebView2 时，无活跃窗口会触发 ExitRequested；
        // 只要不是用户显式退出，就阻止进程退出，让纯 Rust 托盘 + ohlao-core 以 ~40MB 静默常驻。
        tauri::RunEvent::ExitRequested { api, .. } => {
            if !lock_or_recover(&shared_exit).shutting_down {
                api.prevent_exit();
            }
        }
        tauri::RunEvent::Exit => {
            stop_core(&shared_exit);
            log!("SHELL_EXIT");
        }
        _ => {}
    });
}

fn install_test_hooks(app: AppHandle, shared: Shared) {
    if let Ok(secs) = std::env::var("OHLAO_SHELL_TEST_CLOSE_AFTER_SECS") {
        if let Ok(n) = secs.parse::<u64>() {
            let app2 = app.clone();
            std::thread::spawn(move || {
                std::thread::sleep(Duration::from_secs(n));
                if let Some(w) = app2.get_webview_window("main") {
                    log!(
                        "SHELL_TEST_CLOSE visible_before={}",
                        w.is_visible().unwrap_or(false)
                    );
                    let _ = w.close();
                    std::thread::sleep(Duration::from_secs(2));
                    let exists_after = app2.get_webview_window("main").is_some();
                    log!(
                        "SHELL_TEST_CLOSE_RESULT exists_after={exists_after} lightweight={}",
                        shell_prefs().lightweight_mode
                    );
                    if std::env::var("OHLAO_SHELL_TEST_SKIP_REOPEN").as_deref() != Ok("1") {
                        show_main(&app2);
                        std::thread::sleep(Duration::from_secs(1));
                        log!(
                            "SHELL_TEST_REOPEN_RESULT exists={}",
                            app2.get_webview_window("main").is_some()
                        );
                    }
                }
            });
        }
    }
    if let Ok(secs) = std::env::var("OHLAO_SHELL_TEST_NOTIFY_AFTER_SECS") {
        if let Ok(n) = secs.parse::<u64>() {
            let app2 = app.clone();
            std::thread::spawn(move || {
                std::thread::sleep(Duration::from_secs(n));
                let title = format!("{APP_TITLE} 测试通知");
                match notify_internal(&app2, &title, "系统通知调用链验证") {
                    Ok(()) => log!("SHELL_TEST_NOTIFY_OK"),
                    Err(e) => log!("SHELL_TEST_NOTIFY_FAILED {e}"),
                }
            });
        }
    }
    if let Ok(mode) = std::env::var("OHLAO_SHELL_TEST_AUTOSTART") {
        let app2 = app.clone();
        std::thread::spawn(move || {
            std::thread::sleep(Duration::from_secs(2));
            let want = mode == "enable";
            match set_autostart(&app2, want) {
                Ok(()) => log!(
                    "SHELL_TEST_AUTOSTART enabled={} readback={}",
                    want,
                    app2.autolaunch().is_enabled().unwrap_or(false)
                ),
                Err(e) => log!("SHELL_TEST_AUTOSTART_FAILED {e}"),
            }
        });
    }
    if let Ok(mode) = std::env::var("OHLAO_SHELL_TEST_PET_CLICKTHROUGH") {
        let app2 = app.clone();
        std::thread::spawn(move || {
            std::thread::sleep(Duration::from_secs(3));
            set_pet_click_through(&app2, mode == "on");
            log!("SHELL_TEST_PET_CLICKTHROUGH mode={mode}");
        });
    }
    if let Ok(uri) = std::env::var("OHLAO_SHELL_TEST_DEEPLINK") {
        let app2 = app.clone();
        std::thread::spawn(move || {
            std::thread::sleep(Duration::from_secs(4));
            handle_deeplink(&app2, uri);
        });
    }
    if let Ok(secs) = std::env::var("OHLAO_SHELL_AUTOQUIT_SECS") {
        if let Ok(n) = secs.parse::<u64>() {
            std::thread::spawn(move || {
                std::thread::sleep(Duration::from_secs(n));
                log!("SHELL_AUTOQUIT");
                quit_app(&app, &shared);
            });
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_parse_hotkey_combo_variants() {
        let (lbl, sc) = parse_hotkey_combo("ctrl+alt+o").expect("valid Ctrl+Alt+O");
        assert_eq!(lbl, "Ctrl+Alt+O");
        assert_eq!(
            sc,
            Shortcut::new(Some(Modifiers::CONTROL | Modifiers::ALT), Code::KeyO)
        );

        let (lbl2, _) = parse_hotkey_combo("Alt + Shift + k").expect("valid Alt+Shift+K");
        assert_eq!(lbl2, "Alt+Shift+K");

        let (lbl3, _) = parse_hotkey_combo("Ctrl+Shift+F9").expect("valid F9");
        assert_eq!(lbl3, "Ctrl+Shift+F9");

        assert!(parse_hotkey_combo("").is_err());
        assert!(parse_hotkey_combo("O").is_err());
        assert!(parse_hotkey_combo("Ctrl+Alt+").is_err());
    }

    #[test]
    fn test_clamp_window_geometry_monitors() {
        let monitors = vec![(0, 0, 1920, 1080), (1920, 0, 2560, 1440)];
        // Detached off-screen window snaps safely onto primary monitor
        let (x, y, w, h) = clamp_window_geometry(-4000, -2000, 1200, 800, &monitors);
        assert_eq!((x, y, w, h), (0, 0, 1200, 800));

        // Window on secondary monitor stays on secondary monitor
        let (x2, y2, w2, h2) = clamp_window_geometry(2100, 120, 1280, 820, &monitors);
        assert_eq!((x2, y2, w2, h2), (2100, 120, 1280, 820));

        // Oversized window shrinks to primary monitor bounds
        let (x3, y3, w3, h3) = clamp_window_geometry(100, 100, 3000, 2000, &[(0, 0, 1920, 1080)]);
        assert_eq!((x3, y3, w3, h3), (0, 0, 1920, 1080));
    }

    #[test]
    fn test_default_maximized_and_compact_restore_geometry() {
        // Fresh default launches maximized
        assert!(state::ShellPrefs::default().window_maximized);

        // Near-fullscreen polluted restore rect (e.g. 1920x1032 on 1920x1080) is caught as oversized
        assert!(is_oversized_restore_rect(1920, 1032, 1920, 1080));
        assert!(!is_oversized_restore_rect(1040, 680, 1920, 1080));

        // 1080p @ 100% centers cleanly at 1040x680
        let (x, y, w, h) = compact_restore_geometry(0, 0, 1920, 1080, 1.0);
        assert_eq!((w, h), (1040, 680));
        assert_eq!((x, y), (440, 200));

        // 1080p @ 150% (1280x720 logical) stays compact and centered without touching edges
        let (x2, y2, w2, h2) = compact_restore_geometry(0, 0, 1920, 1080, 1.5);
        assert!(w2 < 1920 * 80 / 100 && h2 < 1080 * 84 / 100);
        assert!(x2 > 100 && y2 > 60);

        // Mini-screen mode docks cleanly on right edge of monitor at 420x640
        let (mx, my, mw, mh) = mini_window_geometry(0, 0, 1920, 1080, 1.0);
        assert_eq!((mw, mh), (420, 640));
        assert_eq!((mx, my), (1478, 220));
    }
}
