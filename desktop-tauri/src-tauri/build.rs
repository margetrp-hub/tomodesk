use tauri_build::{AppManifest, Attributes};

fn main() {
    // Edition & target build-time configuration (zero hardcoded brand or target triple table in src/).
    for key in ["DEEP_LINK_SCHEME", "SHELL_APP_TITLE", "SHELL_CORE_NAME"] {
        println!("cargo:rerun-if-env-changed={key}");
    }

    let scheme = std::env::var("DEEP_LINK_SCHEME")
        .unwrap_or_else(|_| "tomodesk".to_string())
        .trim()
        .to_lowercase();
    assert!(
        !scheme.is_empty()
            && scheme.len() <= 32
            && scheme
                .chars()
                .next()
                .is_some_and(|c| c.is_ascii_lowercase())
            && scheme
                .chars()
                .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || "+-.".contains(c)),
        "DEEP_LINK_SCHEME 非法: {scheme}"
    );
    println!("cargo:rustc-env=DEEP_LINK_SCHEME={scheme}");

    let app_title = std::env::var("SHELL_APP_TITLE")
        .ok()
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| "TomoDesk".to_string());
    println!("cargo:rustc-env=SHELL_APP_TITLE={app_title}");

    let core_name = std::env::var("SHELL_CORE_NAME")
        .ok()
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| "tomodesk-core".to_string());
    assert!(
        core_name
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_'),
        "SHELL_CORE_NAME 非法: {core_name}"
    );
    println!("cargo:rustc-env=SHELL_CORE_NAME={core_name}");

    let target_triple = std::env::var("TARGET").unwrap_or_else(|_| "unknown-triple".to_string());
    println!("cargo:rustc-env=SHELL_TARGET_TRIPLE={target_triple}");

    // Windows GNU builds dynamically link WebView2Loader.dll; generate a delay-load import library
    // so main() can preload `runtime\WebView2Loader.dll` before WebView2 initializes, leaving only
    // one visible executable at the application root.
    setup_windows_gnu_webview2_delayload();

    // 自定义 command 的 ACL 权限生成（capabilities/default.json 引用 allow-*）。
    const COMMANDS: &[&str] = &[
        "shell_notify",
        "shell_autostart_get",
        "shell_autostart_set",
        "shell_hotkey_get",
        "shell_hotkey_set",
        "shell_deeplink_scheme",
        "shell_win_drag",
        "shell_win_resize",
        "shell_win_minimize",
        "shell_win_toggle_maximize",
        "shell_win_toggle_mini",
        "shell_win_hide_tray",
        "shell_win_quit",
        "shell_apply_staged_update",
        "shell_refresh_tray",
        "shell_set_theme_mode",
        "pet_drag_window",
        "pet_set_dragging",
        "pet_set_regions",
        "pet_close_overlay",
        "pet_focus_main",
        "pet_show",
        "pet_hide",
        "pet_set_click_through",
        "pet_bridge_log",
        "tray_popover_hide",
        "tray_popover_set_expanded",
        "tray_popover_open_main",
        "tray_popover_get_state",
        "tray_popover_set_lightweight",
        "tray_popover_toggle_top",
        "tray_popover_restart_core",
        "tray_popover_open_logs",
        "tray_popover_sync_main",
    ];
    tauri_build::try_build(Attributes::new().app_manifest(AppManifest::new().commands(COMMANDS)))
        .expect("tauri-build 失败");
}

fn setup_windows_gnu_webview2_delayload() {
    let target_os = std::env::var("CARGO_CFG_TARGET_OS").unwrap_or_default();
    let target_env = std::env::var("CARGO_CFG_TARGET_ENV").unwrap_or_default();
    if target_os != "windows" || target_env != "gnu" {
        return;
    }
    let Ok(out_dir) = std::env::var("OUT_DIR") else {
        return;
    };
    let delay_dir = std::path::PathBuf::from(out_dir).join("delaylib");
    if std::fs::create_dir_all(&delay_dir).is_err() {
        return;
    }
    let def_path = delay_dir.join("WebView2Loader.def");
    let def_content = "\
LIBRARY WebView2Loader.dll
EXPORTS
    CompareBrowserVersions
    CreateCoreWebView2Environment
    CreateCoreWebView2EnvironmentWithOptions
    GetAvailableCoreWebView2BrowserVersionString
    GetAvailableCoreWebView2BrowserVersionStringWithOptions
";
    if std::fs::write(&def_path, def_content).is_err() {
        return;
    }
    let lib_path = delay_dir.join("libWebView2Loader.dll.a");
    let temp_prefix = delay_dir.join("wv2tmp");
    let candidates = [
        "dlltool",
        "x86_64-w64-mingw32-dlltool",
    ];
    let mut built = false;
    for tool in candidates {
        if let Ok(status) = std::process::Command::new(tool)
            .current_dir(&delay_dir)
            .env("TMP", &delay_dir)
            .env("TEMP", &delay_dir)
            .arg("--input-def")
            .arg(&def_path)
            .arg("--dllname")
            .arg("WebView2Loader.dll")
            .arg("--temp-prefix")
            .arg(&temp_prefix)
            .arg("--output-delaylib")
            .arg(&lib_path)
            .status()
        {
            if status.success() && lib_path.exists() {
                built = true;
                break;
            }
        }
    }
    if built {
        println!("cargo:rustc-link-search=native={}", delay_dir.display());
        println!("cargo:rustc-link-lib=delayimp");
    } else {
        println!("cargo:warning=WebView2Loader delaylib generation skipped (dlltool unavailable)");
    }
}
