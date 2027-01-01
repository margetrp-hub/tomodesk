//! WebView2 内存水位、进程参数、DWM Win11 圆角/明暗同步与延迟加载辅助。

use tauri::WebviewWindow;

/// 在 WebView2 初始化前注入极简内存/进程参数（OHLAO 工具型壳专用 Profile）：
/// - 同源 127.0.0.1 多窗口复用单渲染进程（合并 main / tray-panel / pet）
/// - 关闭 Edge OOUI/PDF/SmartScreen/Translate/MediaRouter/后台联网与无用 AudioService 进程
/// - 约束 V8 堆上限，防止空闲态内存膨胀
#[cfg(windows)]
pub fn configure_webview2_memory_profile() {
    if std::env::var_os("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS").is_none() {
        std::env::set_var(
            "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS",
            "--process-per-site --renderer-process-limit=1 --enable-low-end-device-mode --num-raster-threads=1 --gpu-program-cache-size-kb=1024 --disable-gpu-shader-disk-cache --js-flags=--max-old-space-size=64 --disable-extensions --disable-speech-api --disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection,Translate,OptimizationHints,MediaRouter,AudioServiceOutOfProcess --disable-background-networking --disable-component-update --disable-domain-reliability --disable-sync --mute-audio",
        );
    }
}

#[cfg(not(windows))]
pub fn configure_webview2_memory_profile() {}

/// 预加载 `runtime/WebView2Loader.dll`，使安装根目录仅露出 1 个主程序 EXE
#[cfg(windows)]
pub fn preload_runtime_webview2_loader() {
    use std::os::windows::ffi::OsStrExt;
    use windows::core::PCWSTR;
    use windows::Win32::System::LibraryLoader::LoadLibraryW;

    let Ok(exe) = std::env::current_exe() else {
        return;
    };
    let Some(dir) = exe.parent() else {
        return;
    };
    let dll = dir.join("runtime").join("WebView2Loader.dll");
    if !dll.is_file() {
        return;
    }
    let wide: Vec<u16> = dll.as_os_str().encode_wide().chain(Some(0)).collect();
    unsafe {
        let _ = LoadLibraryW(PCWSTR(wide.as_ptr()));
    }
}

#[cfg(not(windows))]
pub fn preload_runtime_webview2_loader() {}

/// 微软官方 WebView2 内存水位控制（ICoreWebView2_19::SetMemoryUsageTargetLevel）
#[cfg(windows)]
pub fn set_webview_memory_low(win: &WebviewWindow, low: bool) {
    use webview2_com::Microsoft::Web::WebView2::Win32::{
        ICoreWebView2_19, COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_LOW,
        COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_NORMAL,
    };
    use windows::core::Interface;
    let _ = win.with_webview(move |wv| unsafe {
        if let Ok(core) = wv.controller().CoreWebView2() {
            if let Ok(wv19) = core.cast::<ICoreWebView2_19>() {
                let level = if low {
                    COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_LOW
                } else {
                    COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_NORMAL
                };
                let _ = wv19.SetMemoryUsageTargetLevel(level);
            }
        }
    });
}

#[cfg(not(windows))]
pub fn set_webview_memory_low(_win: &WebviewWindow, _low: bool) {}

/// 隐藏到托盘时挂起 WebView2 渲染与定时器（ICoreWebView2_3::TrySuspend），唤醒 <15ms
#[cfg(windows)]
pub fn suspend_webview(win: &WebviewWindow) {
    use webview2_com::Microsoft::Web::WebView2::Win32::ICoreWebView2_3;
    use webview2_com::TrySuspendCompletedHandler;
    use windows::core::Interface;
    set_webview_memory_low(win, true);
    let _ = win.with_webview(move |wv| unsafe {
        if let Ok(core) = wv.controller().CoreWebView2() {
            if let Ok(wv3) = core.cast::<ICoreWebView2_3>() {
                let handler = TrySuspendCompletedHandler::create(Box::new(|_, _| Ok(())));
                let _ = wv3.TrySuspend(&handler);
            }
        }
    });
}

#[cfg(not(windows))]
pub fn suspend_webview(_win: &WebviewWindow) {}

/// 恢复已挂起的 WebView2（ICoreWebView2_3::Resume）
#[cfg(windows)]
pub fn resume_webview(win: &WebviewWindow) {
    use webview2_com::Microsoft::Web::WebView2::Win32::ICoreWebView2_3;
    use windows::core::Interface;
    set_webview_memory_low(win, false);
    let _ = win.with_webview(move |wv| unsafe {
        if let Ok(core) = wv.controller().CoreWebView2() {
            if let Ok(wv3) = core.cast::<ICoreWebView2_3>() {
                let _ = wv3.Resume();
            }
        }
    });
}

#[cfg(not(windows))]
pub fn resume_webview(_win: &WebviewWindow) {}

/// 最小化/隐藏/销毁窗口后主动归还壳进程未用物理页，降低任务管理器工作集
#[cfg(windows)]
pub fn trim_process_working_set() {
    use windows::Win32::System::ProcessStatus::K32EmptyWorkingSet;
    use windows::Win32::System::Threading::GetCurrentProcess;
    unsafe {
        let _ = K32EmptyWorkingSet(GetCurrentProcess());
    }
}

#[cfg(not(windows))]
pub fn trim_process_working_set() {}

/// 同步 Windows 11 原生圆角（DWMWCP_ROUND）与明暗边框，赋予无边框窗口原生桌面质感
#[cfg(windows)]
pub fn apply_win11_chrome(win: &WebviewWindow, dark: bool) {
    use windows::Win32::Foundation::HWND;
    use windows::Win32::Graphics::Dwm::{
        DwmSetWindowAttribute, DWMWA_USE_IMMERSIVE_DARK_MODE, DWMWA_WINDOW_CORNER_PREFERENCE,
        DWMWCP_ROUND,
    };
    if let Ok(hwnd_raw) = win.hwnd() {
        let hwnd = HWND(hwnd_raw.0);
        unsafe {
            let corner = DWMWCP_ROUND;
            let _ = DwmSetWindowAttribute(
                hwnd,
                DWMWA_WINDOW_CORNER_PREFERENCE,
                &corner as *const _ as *const std::ffi::c_void,
                std::mem::size_of_val(&corner) as u32,
            );
            let dark_val: i32 = if dark { 1 } else { 0 };
            let _ = DwmSetWindowAttribute(
                hwnd,
                DWMWA_USE_IMMERSIVE_DARK_MODE,
                (&dark_val as *const i32).cast(),
                std::mem::size_of::<i32>() as u32,
            );
        }
    }
}

#[cfg(not(windows))]
pub fn apply_win11_chrome(_win: &WebviewWindow, _dark: bool) {}
