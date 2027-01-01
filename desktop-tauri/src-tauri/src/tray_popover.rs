//! 托盘弹出快捷面板（CC-Switch 风格无原生菜单浮窗）与轻量驻留模式切换。

use std::time::{Duration, Instant};

use tauri::{AppHandle, Manager, State, WebviewUrl, WebviewWindowBuilder, WindowEvent};
use tauri_plugin_autostart::ManagerExt as AutostartManagerExt;

use crate::logging::logln;
use crate::sidecar::{start_core, stop_core};
use crate::state::{
    shell_prefs, update_shell_prefs, Shared, SharedState, APP_TITLE, TRAY_COMPACT_W,
    TRAY_EXPANDED_W, TRAY_IDLE_DESTROY_SECS, TRAY_WIN_H,
};
use crate::util::lock_or_recover;
use crate::webview_mem::{
    resume_webview, set_webview_memory_low, suspend_webview, trim_process_working_set,
};
use crate::{open_log_dir, show_main_with_nav, toggle_main};

macro_rules! log {
    ($($arg:tt)*) => { logln(&format!($($arg)*)) };
}

const TRAY_POPOVER_BRIDGE_JS: &str = r#"
(function () {
  var invoke = function (cmd, args) {
    try {
      return window.__TAURI_INTERNALS__.invoke(cmd, args || {});
    } catch (e) {
      console.warn('[tray-popover]', cmd, e);
      return Promise.reject(e);
    }
  };
  window.ohlaoTrayHide = function () { return invoke('tray_popover_hide'); };
  window.ohlaoTraySetExpanded = function (expanded) { return invoke('tray_popover_set_expanded', { expanded: !!expanded }); };
  window.ohlaoTrayOpenMain = function (route) { return invoke('tray_popover_open_main', { routeJson: route ? JSON.stringify(route) : '' }); };
  window.ohlaoTrayGetState = function () { return invoke('tray_popover_get_state'); };
  window.ohlaoTraySetPet = function (visible) { return invoke(visible ? 'pet_show' : 'pet_hide'); };
  window.ohlaoTraySetLightweight = function (enabled) { return invoke('tray_popover_set_lightweight', { enabled: !!enabled }); };
  window.ohlaoTraySetClickThrough = function (enabled) { return invoke('pet_set_click_through', { enabled: !!enabled }); };
  window.ohlaoTrayToggleTop = function () { return invoke('tray_popover_toggle_top'); };
  window.ohlaoTraySetAutostart = function (enabled) { return invoke('shell_autostart_set', { enabled: !!enabled }); };
  window.ohlaoTrayRestartCore = function () { return invoke('tray_popover_restart_core'); };
  window.ohlaoTrayOpenLogs = function () { return invoke('tray_popover_open_logs'); };
  window.ohlaoTraySyncMain = function () { return invoke('tray_popover_sync_main'); };
  window.ohlaoTrayQuit = function () { return invoke('shell_win_quit'); };
})();
"#;

fn resolve_tray_anchor(app: &AppHandle, click_phys: Option<(f64, f64)>) -> (f64, f64, f64) {
    let monitors = app.available_monitors().unwrap_or_default();
    let target_mon = click_phys
        .and_then(|(cx, cy)| {
            monitors.iter().find(|m| {
                let p = m.position();
                let s = m.size();
                cx >= p.x as f64
                    && cx < p.x as f64 + s.width as f64
                    && cy >= p.y as f64
                    && cy < p.y as f64 + s.height as f64
            })
        })
        .cloned()
        .or_else(|| app.primary_monitor().ok().flatten());

    let Some(mon) = target_mon else {
        return (1200.0, 720.0, 0.0);
    };
    let scale = mon.scale_factor().max(0.5);
    let wa = mon.work_area();
    let wx = wa.position.x as f64 / scale;
    let wy = wa.position.y as f64 / scale;
    let ww = wa.size.width as f64 / scale;
    let wh = wa.size.height as f64 / scale;

    let max_right = wx + ww - 6.0;
    let min_right = wx + TRAY_COMPACT_W + 6.0;
    let anchor_right = match click_phys {
        Some((cx, _)) => (cx / scale + 72.0).clamp(min_right, max_right),
        None => max_right,
    };
    let anchor_bottom = (wy + wh - 4.0).max(wy + TRAY_WIN_H + 4.0);
    (anchor_right, anchor_bottom, wx)
}

fn position_tray_popover_win(
    win: &tauri::WebviewWindow,
    anchor_right: f64,
    anchor_bottom: f64,
    work_x: f64,
    expanded: bool,
) {
    let w = if expanded {
        TRAY_EXPANDED_W
    } else {
        TRAY_COMPACT_W
    };
    let h = TRAY_WIN_H;
    let x = (anchor_right - w).max(work_x + 6.0);
    let y = (anchor_bottom - h).max(6.0);
    let _ = win.set_size(tauri::LogicalSize::new(w, h));
    let _ = win.set_position(tauri::LogicalPosition::new(x, y));
}

pub fn ensure_tray_popover(app: &AppHandle, shared: &Shared) {
    let core_url = lock_or_recover(shared).url.clone();
    let Some(core_url) = core_url else {
        return;
    };
    let panel_url = format!("{}?trayPopover=1", core_url.trim_end_matches('/'));
    let Ok(url) = panel_url.parse::<tauri::Url>() else {
        return;
    };

    if let Some(existing) = app.get_webview_window("tray-panel") {
        let _ = existing.navigate(url);
        return;
    }

    let (ar, ab, wx) = resolve_tray_anchor(app, None);
    let init_x = (ar - TRAY_COMPACT_W).max(wx + 6.0);
    let init_y = (ab - TRAY_WIN_H).max(6.0);

    let built = WebviewWindowBuilder::new(app, "tray-panel", WebviewUrl::External(url))
        .title(format!("{APP_TITLE} 快捷面板"))
        .inner_size(TRAY_COMPACT_W, TRAY_WIN_H)
        .position(init_x, init_y)
        .transparent(true)
        .decorations(false)
        .always_on_top(true)
        .skip_taskbar(true)
        .resizable(false)
        .shadow(false)
        .visible(false)
        .initialization_script(TRAY_POPOVER_BRIDGE_JS)
        .build();

    match built {
        Ok(win) => {
            set_webview_memory_low(&win, true);
            log!("SHELL_TRAY_POPOVER_CREATED");
            let app2 = app.clone();
            let shared2 = shared.clone();
            win.on_window_event(move |event| match event {
                WindowEvent::Focused(false) => {
                    hide_tray_popover(&app2, &shared2);
                }
                WindowEvent::CloseRequested { api, .. } => {
                    api.prevent_close();
                    hide_tray_popover(&app2, &shared2);
                }
                _ => {}
            });
        }
        Err(e) => log!("SHELL_TRAY_POPOVER_CREATE_FAILED {e}"),
    }
}

pub fn hide_tray_popover(app: &AppHandle, shared: &Shared) {
    let was_visible = app
        .get_webview_window("tray-panel")
        .and_then(|w| w.is_visible().ok())
        .unwrap_or(false);
    let anchor = {
        let mut s = lock_or_recover(shared);
        s.tray_popover_expanded = false;
        if was_visible {
            s.tray_popover_last_hidden = Some(Instant::now());
        }
        s.tray_popover_anchor
    };
    if let Some(win) = app.get_webview_window("tray-panel") {
        let _ = win.hide();
        let _ = win.eval("window.dispatchEvent(new CustomEvent('ohlao:tray-popover-hide'));");
        suspend_webview(&win);
        if let Some((ar, ab, wx)) = anchor {
            position_tray_popover_win(&win, ar, ab, wx, false);
        }
        if was_visible {
            let idle_secs = if shell_prefs().lightweight_mode {
                12
            } else {
                TRAY_IDLE_DESTROY_SECS
            };
            let app_idle = app.clone();
            let shared_idle = shared.clone();
            std::thread::spawn(move || {
                std::thread::sleep(Duration::from_secs(idle_secs));
                let still_idle = {
                    let s = lock_or_recover(&shared_idle);
                    !s.shutting_down
                        && s.tray_popover_last_hidden
                            .is_some_and(|t| t.elapsed() >= Duration::from_secs(idle_secs.saturating_sub(1)))
                };
                if still_idle {
                    if let Some(w) = app_idle.get_webview_window("tray-panel") {
                        if !w.is_visible().unwrap_or(false) {
                            let _ = w.destroy();
                            trim_process_working_set();
                            log!("SHELL_TRAY_POPOVER_IDLE_DESTROYED");
                        }
                    }
                }
            });
        }
    }
}

pub fn toggle_tray_popover(app: &AppHandle, shared: &Shared, click_phys: Option<(f64, f64)>) {
    if app.get_webview_window("tray-panel").is_none() {
        ensure_tray_popover(app, shared);
    }
    let Some(win) = app.get_webview_window("tray-panel") else {
        toggle_main(app);
        return;
    };
    if win.is_visible().unwrap_or(false) {
        hide_tray_popover(app, shared);
        return;
    }
    let just_hidden = lock_or_recover(shared)
        .tray_popover_last_hidden
        .is_some_and(|t| t.elapsed() < Duration::from_millis(280));
    if just_hidden {
        return;
    }

    let (ar, ab, wx) = resolve_tray_anchor(app, click_phys);
    {
        let mut s = lock_or_recover(shared);
        s.tray_popover_anchor = Some((ar, ab, wx));
        s.tray_popover_expanded = false;
    }
    position_tray_popover_win(&win, ar, ab, wx, false);
    resume_webview(&win);
    set_webview_memory_low(&win, true);
    let _ = win.show();
    let _ = win.set_focus();
    let _ = win.eval("window.dispatchEvent(new CustomEvent('ohlao:tray-popover-show'));");
}

#[tauri::command]
pub fn tray_popover_hide(app: AppHandle, state: State<'_, SharedState>) {
    hide_tray_popover(&app, &state.0);
}

#[tauri::command]
pub fn tray_popover_set_expanded(
    app: AppHandle,
    state: State<'_, SharedState>,
    expanded: bool,
) -> Result<(), String> {
    let anchor = {
        let mut s = lock_or_recover(&state.0);
        if s.tray_popover_expanded == expanded {
            return Ok(());
        }
        s.tray_popover_expanded = expanded;
        s.tray_popover_anchor
    };
    let (ar, ab, wx) = anchor.unwrap_or_else(|| resolve_tray_anchor(&app, None));
    if let Some(win) = app.get_webview_window("tray-panel") {
        position_tray_popover_win(&win, ar, ab, wx, expanded);
    }
    Ok(())
}

#[tauri::command]
pub fn tray_popover_open_main(
    app: AppHandle,
    state: State<'_, SharedState>,
    route_json: Option<String>,
) {
    hide_tray_popover(&app, &state.0);
    show_main_with_nav(&app, route_json);
}

#[derive(serde::Serialize)]
#[serde(rename_all = "camelCase")]
pub struct TrayShellState {
    pub pet_visible: bool,
    pub pet_click_through: bool,
    pub lightweight_mode: bool,
    pub always_on_top: bool,
    pub autostart: bool,
}

#[tauri::command]
pub fn tray_popover_get_state(app: AppHandle, state: State<'_, SharedState>) -> TrayShellState {
    let prefs = shell_prefs();
    let always_on_top = app
        .get_webview_window("main")
        .and_then(|w| w.is_always_on_top().ok())
        .unwrap_or_else(|| lock_or_recover(&state.0).always_on_top);
    let autostart = app.autolaunch().is_enabled().unwrap_or(false);
    TrayShellState {
        pet_visible: prefs.pet_visible,
        pet_click_through: prefs.pet_click_through,
        lightweight_mode: prefs.lightweight_mode,
        always_on_top,
        autostart,
    }
}

#[tauri::command]
pub fn tray_popover_set_lightweight(app: AppHandle, enabled: bool) -> bool {
    update_shell_prefs(|p| p.lightweight_mode = enabled);
    log!("SHELL_LIGHTWEIGHT_MODE enabled={enabled}");
    // 若开启轻量驻留且主窗口当前已隐藏，立即销毁主窗 WebView2 归还内存
    if enabled {
        if let Some(w) = app.get_webview_window("main") {
            if !w.is_visible().unwrap_or(false) {
                let _ = w.destroy();
                trim_process_working_set();
                log!("SHELL_MAIN_DESTROYED_LIGHTWEIGHT via=toggle-on");
            }
        }
    }
    enabled
}

#[tauri::command]
pub fn tray_popover_toggle_top(app: AppHandle, state: State<'_, SharedState>) -> bool {
    let next = {
        let mut s = lock_or_recover(&state.0);
        let cur = app
            .get_webview_window("main")
            .and_then(|w| w.is_always_on_top().ok())
            .unwrap_or(s.always_on_top);
        s.always_on_top = !cur;
        s.always_on_top
    };
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.set_always_on_top(next);
    }
    log!("SHELL_ALWAYS_ON_TOP={next}");
    next
}

#[tauri::command]
pub fn tray_popover_restart_core(app: AppHandle, state: State<'_, SharedState>) {
    hide_tray_popover(&app, &state.0);
    log!("SHELL_CORE_MANUAL_RESTART");
    let app2 = app.clone();
    let shared2 = state.0.clone();
    std::thread::spawn(move || {
        stop_core(&shared2);
        start_core(&app2, &shared2, true);
    });
}

#[tauri::command]
pub fn tray_popover_open_logs(app: AppHandle, state: State<'_, SharedState>) {
    hide_tray_popover(&app, &state.0);
    open_log_dir();
}

#[tauri::command]
pub fn tray_popover_sync_main(app: AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.eval("window.dispatchEvent(new CustomEvent('ohlao:refresh-state'));");
    }
}
