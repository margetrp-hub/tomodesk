//! 壳级共享状态、构建期品牌常量与持久化偏好（`shell-prefs.json`）。

use std::path::PathBuf;
use std::process::{Child, ChildStdin};
use std::sync::{Arc, Mutex, OnceLock};
use std::time::{Duration, Instant};

use tauri::{tray::TrayIcon, AppHandle, Manager};
use tauri_plugin_global_shortcut::Shortcut;

use crate::logging::logln;
use crate::util::{atomic_write_file, lock_or_recover, PetRegionPayload};
#[cfg(windows)]
use crate::win_job;

pub const APP_TITLE: &str = env!("SHELL_APP_TITLE");
pub const CORE_NAME: &str = env!("SHELL_CORE_NAME");
pub const DEEP_LINK_SCHEME: &str = env!("DEEP_LINK_SCHEME");
pub const TARGET_TRIPLE: &str = env!("SHELL_TARGET_TRIPLE");

pub const MAX_RESTARTS: u32 = 3;
pub const STABLE_UPTIME: Duration = Duration::from_secs(60);
pub const READY_TIMEOUT: Duration = Duration::from_secs(20);
pub const PET_WIN_W: f64 = 440.0;
pub const PET_WIN_H: f64 = 390.0;
pub const TRAY_COMPACT_W: f64 = 356.0;
pub const TRAY_EXPANDED_W: f64 = 640.0;
pub const TRAY_WIN_H: f64 = 576.0;

pub struct Inner {
    pub child: Option<Child>,
    pub stdin: Option<ChildStdin>,
    #[cfg(windows)]
    pub job: Option<win_job::JobHandle>,
    pub core_path: Option<PathBuf>,
    pub url: Option<String>,
    pub core_token: Option<String>,
    pub restarts: u32,
    pub started_at: Option<Instant>,
    pub starting: bool,
    pub shutting_down: bool,
    pub dark_theme: bool,
    pub always_on_top: bool,
    pub pending_deeplinks: Vec<String>,
    pub pet_shapes: Option<PetRegionPayload>,
    pub pet_ignore_cursor: bool,
    pub pet_dragging: bool,
    pub pet_drag_guard_until: Option<Instant>,
    #[cfg(not(windows))]
    pub pet_pending_pos: Option<(f64, f64, Instant)>,
    pub last_deeplink: Option<(String, Instant)>,
    pub tray_popover_anchor: Option<(f64, f64, f64)>,
    pub tray_popover_expanded: bool,
    pub tray_popover_last_hidden: Option<Instant>,
    pub active_hotkey: Option<Shortcut>,
    pub last_geom_flush: Option<Instant>,
    pub last_maximized: Option<bool>,
    pub mini_mode: bool,
    pub pre_mini_maximized: bool,
    pub pre_mini_geom: Option<(i32, i32, u32, u32)>,
}

pub type Shared = Arc<Mutex<Inner>>;

pub struct SharedState(pub Shared);

pub fn new_shared() -> Shared {
    Arc::new(Mutex::new(Inner {
        child: None,
        stdin: None,
        #[cfg(windows)]
        job: None,
        core_path: None,
        url: None,
        core_token: None,
        restarts: 0,
        started_at: None,
        starting: false,
        shutting_down: false,
        dark_theme: false,
        always_on_top: false,
        pending_deeplinks: Vec::new(),
        pet_shapes: None,
        pet_ignore_cursor: false,
        pet_dragging: false,
        pet_drag_guard_until: None,
        #[cfg(not(windows))]
        pet_pending_pos: None,
        last_deeplink: None,
        tray_popover_anchor: None,
        tray_popover_expanded: false,
        tray_popover_last_hidden: None,
        active_hotkey: None,
        last_geom_flush: None,
        last_maximized: None,
        mini_mode: false,
        pre_mini_maximized: true,
        pre_mini_geom: None,
    }))
}

pub static TRAY_ICON: OnceLock<TrayIcon<tauri::Wry>> = OnceLock::new();

#[derive(Clone, serde::Serialize, serde::Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct ShellPrefs {
    pub pet_visible: bool,
    pub pet_click_through: bool,
    /// 轻量驻留模式（默认开启）：关闭/收起主窗口时彻底销毁主窗 WebView2 进程释放内存，
    /// 仅留 Rust 壳与 ohlao-core 常驻托盘（约 35-50 MB），打开主窗口时按需即时重建。
    pub lightweight_mode: bool,
    pub window_x: Option<i32>,
    pub window_y: Option<i32>,
    pub window_w: Option<u32>,
    pub window_h: Option<u32>,
    pub window_maximized: bool,
    pub hotkey_enabled: bool,
    pub hotkey_combo: String,
}

impl Default for ShellPrefs {
    fn default() -> Self {
        Self {
            pet_visible: true,
            pet_click_through: true,
            lightweight_mode: true,
            window_x: None,
            window_y: None,
            window_w: None,
            window_h: None,
            window_maximized: true,
            hotkey_enabled: true,
            hotkey_combo: "Ctrl+Alt+O".to_string(),
        }
    }
}

static PREFS: OnceLock<Mutex<ShellPrefs>> = OnceLock::new();
static PREFS_PATH: OnceLock<PathBuf> = OnceLock::new();

pub fn shell_prefs() -> ShellPrefs {
    lock_or_recover(PREFS.get_or_init(|| Mutex::new(ShellPrefs::default()))).clone()
}

pub fn save_shell_prefs() {
    if let Some(path) = PREFS_PATH.get() {
        if let Ok(json) = serde_json::to_string_pretty(&shell_prefs()) {
            let _ = atomic_write_file(path, json.as_bytes());
        }
    }
}

pub fn update_shell_prefs_in_memory(f: impl FnOnce(&mut ShellPrefs)) {
    let mut p = lock_or_recover(PREFS.get_or_init(|| Mutex::new(ShellPrefs::default())));
    f(&mut p);
}

pub fn update_shell_prefs(f: impl FnOnce(&mut ShellPrefs)) {
    update_shell_prefs_in_memory(f);
    save_shell_prefs();
}

pub fn init_shell_prefs(app: &AppHandle) {
    let dir = app
        .path()
        .app_config_dir()
        .unwrap_or_else(|_| PathBuf::from("."));
    let _ = std::fs::create_dir_all(&dir);
    let path = dir.join("shell-prefs.json");
    let prefs = std::fs::read_to_string(&path)
        .ok()
        .and_then(|s| serde_json::from_str::<ShellPrefs>(&s).ok())
        .unwrap_or_default();
    logln(&format!(
        "SHELL_PREFS pet_visible={} pet_click_through={} lightweight_mode={} hotkey_enabled={} hotkey_combo={} maximized={} path={}",
        prefs.pet_visible,
        prefs.pet_click_through,
        prefs.lightweight_mode,
        prefs.hotkey_enabled,
        prefs.hotkey_combo,
        prefs.window_maximized,
        path.display()
    ));
    let _ = PREFS.set(Mutex::new(prefs));
    let _ = PREFS_PATH.set(path);
}

pub fn pet_pos_path(app: &AppHandle) -> PathBuf {
    app.path()
        .app_config_dir()
        .unwrap_or_else(|_| PathBuf::from("."))
        .join("pet-pos.json")
}
