//! 透明悬浮桌宠窗口：Windows 走纯 Rust Win32 原生分层窗（零 WebView2），macOS/Linux 保留 WebView 桌宠。
#![allow(unused_imports, dead_code)]

use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use tauri::{AppHandle, Manager, State, WebviewUrl, WebviewWindowBuilder, WindowEvent};

use crate::logging::logln;
use crate::state::{
    pet_pos_path, shell_prefs, update_shell_prefs, Shared, SharedState, APP_TITLE, PET_WIN_H,
    PET_WIN_W,
};
use crate::util::{
    atomic_write_file, clamp_pet_position, lock_or_recover, point_in_pet_shapes_padded,
    MonitorRect, PetRegionPayload,
};
use crate::webview_mem::{set_webview_memory_low, trim_process_working_set};
use crate::show_main;

macro_rules! log {
    ($($arg:tt)*) => { logln(&format!($($arg)*)) };
}

#[cfg(windows)]
fn is_left_mouse_down() -> bool {
    use windows::Win32::UI::Input::KeyboardAndMouse::{GetAsyncKeyState, VK_LBUTTON};
    unsafe { (GetAsyncKeyState(VK_LBUTTON.0 as i32) as u16 & 0x8000) != 0 }
}

#[cfg(not(windows))]
fn is_left_mouse_down() -> bool {
    false
}

const PET_BRIDGE_JS: &str = r#"
(function () {
  var invoke = function (cmd, args) {
    try {
      var p = window.__TAURI_INTERNALS__.invoke(cmd, args || {});
      if (p && p.catch) p.catch(function (e) {
        console.warn('[pet-bridge]', cmd, e);
        if (cmd !== 'pet_bridge_log') {
          try { window.__TAURI_INTERNALS__.invoke('pet_bridge_log', { message: cmd + ' failed: ' + String(e) }); } catch (_) {}
        }
      });
      return p;
    } catch (e) { console.warn('[pet-bridge]', cmd, e); }
  };
  window.ohlaoPetDragWindow = function () { invoke('pet_drag_window'); };
  window.ohlaoPetSetDragging = function (active) { invoke('pet_set_dragging', { active: !!active }); };
  window.ohlaoPetSetRegions = function (payload) { invoke('pet_set_regions', { payload: payload }); };
  window.ohlaoPetCloseOverlay = function () { invoke('pet_close_overlay'); };
  window.ohlaoPetFocusMain = function () { invoke('pet_focus_main'); };
  window.ohlaoPetOnCursor = function (cb) { window.__ohlaoPetCursorCb = typeof cb === 'function' ? cb : null; };
  invoke('pet_bridge_log', { message: 'ready' });
})();
"#;

pub fn create_or_show_pet(app: &AppHandle, shared: &Shared) {
    #[cfg(windows)]
    {
        crate::pet_native::start_native_pet(app, shared);
        return;
    }
    #[cfg(not(windows))]
    create_or_show_webview_pet(app, shared);
}

#[cfg(not(windows))]
fn create_or_show_webview_pet(app: &AppHandle, shared: &Shared) {
    if let Some(win) = app.get_webview_window("pet") {
        let _ = win.show();
        log!("SHELL_PET_SHOWN existing=true");
        return;
    }
    let core_url = lock_or_recover(shared).url.clone();
    let Some(core_url) = core_url else {
        log!("SHELL_PET_DEFERRED reason=core-not-ready");
        return;
    };
    let pet_url = format!("{}/pet.html?petOverlay=1", core_url.trim_end_matches('/'));
    let url = match pet_url.parse() {
        Ok(u) => WebviewUrl::External(u),
        Err(e) => {
            log!("SHELL_PET_BAD_URL {e}");
            return;
        }
    };

    let mut fallback = (120.0f64, 120.0f64);
    if let Ok(Some(monitor)) = app.primary_monitor() {
        let size = monitor.size();
        let pos = monitor.position();
        let scale = monitor.scale_factor();
        fallback = (
            pos.x as f64 / scale + size.width as f64 / scale - PET_WIN_W - 14.0,
            pos.y as f64 / scale + size.height as f64 / scale - PET_WIN_H - 12.0,
        );
    }
    let monitors: Vec<MonitorRect> = app
        .available_monitors()
        .unwrap_or_default()
        .into_iter()
        .map(|m| {
            let s = m.scale_factor();
            MonitorRect {
                x: m.position().x as f64 / s,
                y: m.position().y as f64 / s,
                w: m.size().width as f64 / s,
                h: m.size().height as f64 / s,
            }
        })
        .collect();

    let (mut x, mut y) = fallback;
    if let Ok(raw) = std::fs::read_to_string(pet_pos_path(app)) {
        if let Ok(v) = serde_json::from_str::<serde_json::Value>(&raw) {
            if let (Some(px), Some(py)) = (v["x"].as_f64(), v["y"].as_f64()) {
                let (cx, cy) =
                    clamp_pet_position(px, py, PET_WIN_W, PET_WIN_H, &monitors, fallback);
                x = cx;
                y = cy;
            }
        }
    }

    let built = WebviewWindowBuilder::new(app, "pet", url)
        .title(format!("{APP_TITLE} 桌宠"))
        .inner_size(PET_WIN_W, PET_WIN_H)
        .position(x, y)
        .transparent(true)
        .decorations(false)
        .always_on_top(true)
        .skip_taskbar(true)
        .resizable(false)
        .shadow(false)
        .visible(false)
        .initialization_script(PET_BRIDGE_JS)
        .build();

    match built {
        Ok(win) => {
            set_webview_memory_low(&win, true);
            {
                let app3 = app.clone();
                std::thread::spawn(move || {
                    std::thread::sleep(Duration::from_secs(6));
                    if let Some(w) = app3.get_webview_window("pet") {
                        if !w.is_visible().unwrap_or(false) && shell_prefs().pet_visible {
                            let _ = w.show();
                            log!("SHELL_PET_SHOWN via=fallback-timeout");
                        }
                    }
                });
            }
            log!("SHELL_PET_CREATED url={pet_url} pos=({x:.0},{y:.0})");
            let app2 = app.clone();
            let last_save = Arc::new(Mutex::new(Instant::now() - Duration::from_secs(10)));
            win.on_window_event(move |event| match event {
                WindowEvent::CloseRequested { api, .. } => {
                    api.prevent_close();
                    set_pet_visible(&app2, &app2.state::<SharedState>().0, false);
                }
                WindowEvent::Moved(pos) => {
                    if let Some(w) = app2.get_webview_window("pet") {
                        let scale = w.scale_factor().unwrap_or(1.0);
                        let lx = pos.x as f64 / scale;
                        let ly = pos.y as f64 / scale;
                        if let Some(st) = app2.try_state::<SharedState>() {
                            lock_or_recover(&st.0).pet_pending_pos =
                                Some((lx, ly, Instant::now()));
                        }
                        let mut last = lock_or_recover(&last_save);
                        if last.elapsed() >= Duration::from_millis(400) {
                            *last = Instant::now();
                            let json = serde_json::json!({ "x": lx, "y": ly }).to_string();
                            let _ = atomic_write_file(&pet_pos_path(&app2), json.as_bytes());
                        }
                    }
                }
                _ => {}
            });
        }
        Err(e) => log!("SHELL_PET_CREATE_FAILED {e}"),
    }
}

pub fn set_pet_visible(app: &AppHandle, shared: &Shared, visible: bool) {
    update_shell_prefs(|p| p.pet_visible = visible);
    if visible {
        create_or_show_pet(app, shared);
    } else {
        #[cfg(windows)]
        {
            crate::pet_native::stop_native_pet();
            trim_process_working_set();
            return;
        }
        #[cfg(not(windows))]
        if let Some(win) = app.get_webview_window("pet") {
            let _ = win.destroy();
            lock_or_recover(shared).pet_shapes = None;
            trim_process_working_set();
            log!("SHELL_PET_DESTROYED");
        }
    }
}

pub fn set_pet_click_through(app: &AppHandle, enabled: bool) {
    update_shell_prefs(|p| p.pet_click_through = enabled);
    if !enabled {
        if let Some(win) = app.get_webview_window("pet") {
            let _ = win.set_ignore_cursor_events(false);
        }
        if let Some(state) = app.try_state::<SharedState>() {
            lock_or_recover(&state.0).pet_ignore_cursor = false;
        }
    }
    log!("SHELL_PET_CLICK_THROUGH enabled={enabled}");
}

pub fn spawn_pet_cursor_thread(app: AppHandle, shared: Shared) {
    #[cfg(windows)]
    {
        let _ = (app, shared);
        return;
    }
    #[cfg(not(windows))]
    std::thread::spawn(move || {
        let mut cursor_unavailable_logged = false;
        let mut last_cursor_sent: Option<(f64, f64)> = None;
        loop {
            if lock_or_recover(&shared).shutting_down {
                return;
            }
            let Some(win) = app.get_webview_window("pet") else {
                std::thread::sleep(Duration::from_millis(500));
                continue;
            };
            if !win.is_visible().unwrap_or(false) {
                std::thread::sleep(Duration::from_millis(500));
                continue;
            }

            let flush_pos = {
                let mut s = lock_or_recover(&shared);
                if let Some((px, py, at)) = s.pet_pending_pos {
                    if at.elapsed() >= Duration::from_millis(350) {
                        s.pet_pending_pos = None;
                        Some((px, py))
                    } else {
                        None
                    }
                } else {
                    None
                }
            };
            if let Some((px, py)) = flush_pos {
                let json = serde_json::json!({ "x": px, "y": py }).to_string();
                let _ = atomic_write_file(&pet_pos_path(&app), json.as_bytes());
            }

            let cursor = match app.cursor_position() {
                Ok(c) => c,
                Err(e) => {
                    if !cursor_unavailable_logged {
                        cursor_unavailable_logged = true;
                        log!("SHELL_PET_CURSOR_UNAVAILABLE {e}（区域穿透降级为不穿透）");
                    }
                    std::thread::sleep(Duration::from_millis(500));
                    continue;
                }
            };
            let (Ok(outer), Ok(scale)) = (win.outer_position(), win.scale_factor()) else {
                std::thread::sleep(Duration::from_millis(100));
                continue;
            };
            let cx = (cursor.x - outer.x as f64) / scale;
            let cy = (cursor.y - outer.y as f64) / scale;
            let mouse_down = is_left_mouse_down();
            let now = Instant::now();

            let (toggle_to, anchor_center) = {
                let mut s = lock_or_recover(&shared);
                let inner = &mut *s;
                if !mouse_down
                    && inner.pet_dragging
                    && inner.pet_drag_guard_until.is_none_or(|t| now >= t)
                {
                    inner.pet_dragging = false;
                }
                let drag_locked = mouse_down
                    || inner.pet_dragging
                    || inner.pet_drag_guard_until.is_some_and(|t| now < t);

                let anchor = inner
                    .pet_shapes
                    .as_ref()
                    .and_then(|p| p.shapes.first())
                    .map(|sh| ((sh.left + sh.right) * 0.5, (sh.top + sh.bottom) * 0.5))
                    .unwrap_or((PET_WIN_W - 72.0, PET_WIN_H - 72.0));

                let next_toggle = if !shell_prefs().pet_click_through || drag_locked {
                    if inner.pet_ignore_cursor {
                        inner.pet_ignore_cursor = false;
                        Some(false)
                    } else {
                        None
                    }
                } else if let Some(payload) = inner.pet_shapes.as_ref() {
                    let ignore = !point_in_pet_shapes_padded(cx, cy, &payload.shapes, 6.0);
                    if inner.pet_ignore_cursor != ignore {
                        inner.pet_ignore_cursor = ignore;
                        Some(ignore)
                    } else {
                        None
                    }
                } else {
                    None
                };
                (next_toggle, anchor)
            };

            if let Some(ignore) = toggle_to {
                let _ = win.set_ignore_cursor_events(ignore);
            }

            let moved_enough = match last_cursor_sent {
                Some((lx, ly)) => (cursor.x - lx).abs() >= 4.0 || (cursor.y - ly).abs() >= 4.0,
                None => true,
            };
            if moved_enough && !mouse_down {
                last_cursor_sent = Some((cursor.x, cursor.y));
                let dx = cx - anchor_center.0;
                let dy = cy - anchor_center.1;
                let dist = dx.hypot(dy);
                let js = format!(
                    "if(window.__ohlaoPetCursorCb)window.__ohlaoPetCursorCb({dx:.1},{dy:.1},{dist:.1});"
                );
                let _ = win.eval(&js);
            }

            std::thread::sleep(Duration::from_millis(45));
        }
    });
}

#[tauri::command]
pub fn pet_set_dragging(
    window: tauri::WebviewWindow,
    state: State<'_, SharedState>,
    active: bool,
) -> Result<(), String> {
    {
        let mut s = lock_or_recover(&state.0);
        s.pet_dragging = active;
        s.pet_drag_guard_until = Some(
            Instant::now()
                + if active {
                    Duration::from_secs(5)
                } else {
                    Duration::from_millis(250)
                },
        );
        if active {
            s.pet_ignore_cursor = false;
        }
    }
    if active {
        let _ = window.set_ignore_cursor_events(false);
    }
    Ok(())
}

#[tauri::command]
pub fn pet_drag_window(
    window: tauri::WebviewWindow,
    state: State<'_, SharedState>,
) -> Result<(), String> {
    {
        let mut s = lock_or_recover(&state.0);
        s.pet_dragging = true;
        s.pet_drag_guard_until = Some(Instant::now() + Duration::from_secs(3));
        s.pet_ignore_cursor = false;
    }
    let _ = window.set_ignore_cursor_events(false);
    window.start_dragging().map_err(|e| e.to_string())
}

#[tauri::command]
pub fn pet_set_regions(
    app: AppHandle,
    state: State<'_, SharedState>,
    payload: PetRegionPayload,
) -> Result<(), String> {
    if payload.shapes.len() > 64 || !payload.vw.is_finite() || !payload.vh.is_finite() {
        return Err("regions payload 非法".into());
    }
    let n = payload.shapes.len();
    lock_or_recover(&state.0).pet_shapes = Some(payload);
    if let Some(win) = app.get_webview_window("pet") {
        if !win.is_visible().unwrap_or(false) && shell_prefs().pet_visible {
            let _ = win.show();
            log!("SHELL_PET_SHOWN via=regions shapes={n}");
        }
    }
    Ok(())
}

#[tauri::command]
pub fn pet_close_overlay(app: AppHandle, state: State<'_, SharedState>) {
    set_pet_visible(&app, &state.0, false);
}

#[tauri::command]
pub fn pet_focus_main(app: AppHandle) {
    show_main(&app);
}

#[tauri::command]
pub fn pet_show(app: AppHandle, state: State<'_, SharedState>) {
    set_pet_visible(&app, &state.0, true);
}

#[tauri::command]
pub fn pet_hide(app: AppHandle, state: State<'_, SharedState>) {
    set_pet_visible(&app, &state.0, false);
}

#[tauri::command]
pub fn pet_bridge_log(message: String) {
    let msg: String = message.chars().take(300).collect();
    log!("SHELL_PET_BRIDGE {msg}");
}

#[tauri::command]
pub fn pet_set_click_through(app: AppHandle, enabled: bool) {
    set_pet_click_through(&app, enabled);
}
