//! 纯 Rust Win32 原生透明分层桌宠（零 WebView2 · 0 额外 GPU 进程 · 硬件逐像素 Alpha 穿透 · 全工具实时说话）。
//!
//! 核心能力：
//! 1. 零 WebView2 透明分层窗（`WS_EX_LAYERED | WS_EX_TOPMOST | WS_EX_TOOLWINDOW` + `UpdateLayeredWindow(ULW_ALPHA)`）：
//!    空白区 `alpha == 0` 硬件自动点击穿透；关闭主窗后总计仅 2 进程 / ~37 MB；
//! 2. 鲜活动态视觉：
//!    - 原生解码当前角色（AI 天团 / 自定义看板娘 / Codex 16 向精灵表）三态高清立绘（`avatar` / `working` / `cheer`）；
//!    - 持续流动的专属主题色扫光环、呼吸微缩、悬浮律动、360° 光标视线微倾、工作态环绕星轨光点与点击欢呼星光弹跳；
//! 3. 全工具实时联动开口说话（Win32 GDI 抗锯齿微软雅黑中文云朵气泡）：
//!    - Win32 原生前台工具感知（低频 1.5s 检测前台进程名，零负担）：切到 Codex / Antigravity / Claude Code /
//!      OpenCode / Cursor / VS Code / Windsurf / Nisoo / Cherry Studio / 终端等任意工具时，自动切工作立绘并弹出专属陪伴台词；
//!    - 实时订阅 `ohlao-core` `/api/pet/events` SSE 推送流：切号、调档、额度/缓存预警、任务完成/异常立即开口播报；
//!    - 启动打招呼、鼠标悬停轻唤醒、轻点切换欢呼表情说俏皮话、左键拖拽记忆坐标、双击打开主窗、右键打开快捷面板。

use std::collections::HashMap;
use std::ffi::c_void;
use std::io::{BufRead, BufReader, Write};
use std::net::TcpStream;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicIsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant, SystemTime};

use tauri::AppHandle;
use windows::core::{PCWSTR, PWSTR};
use windows::Win32::Foundation::{
    CloseHandle, COLORREF, HWND, LPARAM, LRESULT, POINT, RECT, SIZE, WPARAM,
};
use windows::Win32::Graphics::Gdi::{
    CreateCompatibleDC, CreateDIBSection, CreateFontW, DeleteDC, DeleteObject, DrawTextW,
    SelectObject, SetBkColor, SetBkMode, SetTextColor, AC_SRC_ALPHA, AC_SRC_OVER, BITMAPINFO,
    BITMAPINFOHEADER, BI_RGB, BLENDFUNCTION, CLEARTYPE_QUALITY, CLIP_DEFAULT_PRECIS,
    DEFAULT_CHARSET, DEFAULT_PITCH, DIB_RGB_COLORS, DT_CALCRECT, DT_LEFT, DT_NOPREFIX,
    DT_WORDBREAK, FF_DONTCARE, FW_BOLD, FW_NORMAL, HBITMAP, HDC, HFONT, OPAQUE, OUT_DEFAULT_PRECIS,
};
use windows::Win32::System::LibraryLoader::GetModuleHandleW;
use windows::Win32::System::Threading::{
    OpenProcess, QueryFullProcessImageNameW, PROCESS_NAME_WIN32, PROCESS_QUERY_LIMITED_INFORMATION,
};
use windows::Win32::UI::Input::KeyboardAndMouse::{ReleaseCapture, SetCapture};
use windows::Win32::UI::WindowsAndMessaging::{
    AppendMenuW, CreatePopupMenu, CreateWindowExW, DefWindowProcW, DestroyMenu, DestroyWindow,
    DispatchMessageW, GetCursorPos, GetForegroundWindow, GetMessageW, GetWindowLongPtrW,
    GetWindowTextW, GetWindowThreadProcessId, KillTimer, LoadCursorW, PostMessageW, PostQuitMessage,
    RegisterClassExW, SetForegroundWindow, SetTimer, SetWindowLongPtrW, SetWindowPos, ShowWindow,
    TrackPopupMenuEx, TranslateMessage, UpdateLayeredWindow, CS_DBLCLKS, CS_HREDRAW, CS_VREDRAW,
    GWLP_USERDATA, HWND_TOPMOST, IDC_ARROW, MF_CHECKED, MF_POPUP, MF_SEPARATOR, MF_STRING, MSG,
    SWP_NOACTIVATE, SWP_NOSIZE, SW_SHOWNOACTIVATE, TPM_RETURNCMD, TPM_RIGHTBUTTON, ULW_ALPHA,
    WM_CLOSE, WM_DESTROY, WM_LBUTTONDBLCLK, WM_LBUTTONDOWN, WM_LBUTTONUP, WM_MOUSEMOVE, WM_NULL,
    WM_RBUTTONUP, WM_TIMER, WNDCLASSEXW, WS_EX_LAYERED, WS_EX_TOOLWINDOW, WS_EX_TOPMOST, WS_POPUP,
};

use crate::logging::logln;
use crate::pet::set_pet_visible;
use crate::pet_video::{decode_member_clips_progressive, LoadedVideoClips};
use crate::sidecar::http_request;
use crate::state::{pet_pos_path, Shared, APP_TITLE};
use crate::util::{atomic_write_file, clamp_pet_position, lock_or_recover, MonitorRect};
use crate::{show_main, show_main_with_nav, toggle_main_mini};

const PET_CANVAS_W: i32 = 284;
const PET_CANVAS_H: i32 = 236;
const ORB_CENTER_X: f32 = 210.0;
const ORB_CENTER_Y: f32 = 166.0;
const TIMER_FRAME_ID: usize = 1;
const FRAME_INTERVAL_MS: u32 = 40; // 25fps
const CONFIG_CHECK_MS: u64 = 160;
const FOREGROUND_CHECK_MS: u64 = 1400;
const TOOL_COOLDOWN_SECS: u64 = 45;

static NATIVE_PET_HWND: AtomicIsize = AtomicIsize::new(0);
static NATIVE_PET_RUNNING: AtomicBool = AtomicBool::new(false);
static PET_CONFIG_DIRTY: AtomicBool = AtomicBool::new(false);

static MASCOT_PACK_CACHE: std::sync::OnceLock<Mutex<Option<(Instant, Arc<MascotPackDoc>)>>> =
    std::sync::OnceLock::new();
static VIDEO_CLIPS_CACHE: std::sync::OnceLock<Mutex<HashMap<String, Arc<LoadedVideoClips>>>> =
    std::sync::OnceLock::new();

pub fn angle_to_sector_16(dx: f64, dy: f64) -> usize {
    let deg = (dy.atan2(dx).to_degrees() + 360.0) % 360.0;
    ((deg / 22.5).round() as usize) % 16
}

// ---------------------------------------------------------------- Base64 & Image Decoding

pub fn decode_base64_bytes(input: &str) -> Option<Vec<u8>> {
    fn val(b: u8) -> Option<u8> {
        match b {
            b'A'..=b'Z' => Some(b - b'A'),
            b'a'..=b'z' => Some(b - b'a' + 26),
            b'0'..=b'9' => Some(b - b'0' + 52),
            b'+' => Some(62),
            b'/' => Some(63),
            _ => None,
        }
    }
    let bytes = input.as_bytes();
    let mut out = Vec::with_capacity(bytes.len() * 3 / 4);
    let mut buf = 0u32;
    let mut bits = 0u32;
    for &b in bytes {
        if b == b'=' {
            break;
        }
        if b.is_ascii_whitespace() {
            continue;
        }
        let v = val(b)?;
        buf = (buf << 6) | (v as u32);
        bits += 6;
        if bits >= 8 {
            bits -= 8;
            out.push(((buf >> bits) & 0xff) as u8);
        }
    }
    Some(out)
}

#[derive(Clone)]
pub struct RgbaImageBuf {
    pub rgba: Arc<Vec<u8>>,
    pub width: u32,
    pub height: u32,
}

fn decode_data_uri_image(uri: &str) -> Option<RgbaImageBuf> {
    let comma = uri.find(',')?;
    let meta = &uri[..comma];
    if !meta.to_ascii_lowercase().contains(";base64") {
        return None;
    }
    let raw = decode_base64_bytes(&uri[comma + 1..])?;
    let img = image::load_from_memory(&raw).ok()?.to_rgba8();
    let (width, height) = img.dimensions();
    if width == 0 || height == 0 {
        return None;
    }
    Some(RgbaImageBuf {
        rgba: Arc::new(img.into_raw()),
        width,
        height,
    })
}

fn parse_hex_rgb(hex: &str) -> Option<(f32, f32, f32)> {
    let s = hex.trim().trim_start_matches('#');
    if s.len() != 6 {
        return None;
    }
    let r = u8::from_str_radix(&s[0..2], 16).ok()? as f32 / 255.0;
    let g = u8::from_str_radix(&s[2..4], 16).ok()? as f32 / 255.0;
    let b = u8::from_str_radix(&s[4..6], 16).ok()? as f32 / 255.0;
    Some((r, g, b))
}

struct PersonaMeta {
    name: &'static str,
    accent: (f32, f32, f32),
    greeting: &'static str,
    pokes: &'static [&'static str],
    working_tpl: &'static str, // {tool} replaced with active tool name
}

fn persona_meta(member: &str) -> PersonaMeta {
    match member {
        "gmei" => PersonaMeta {
            name: "G 妹",
            accent: (0.36, 0.55, 0.94),
            greeting: "白龙引擎已就位，今天想拿哪几个大需求开刀？",
            pokes: &[
                "这点复杂需求还不值得姐放下手里的拿铁，放心冲~",
                "你只管专心出架构思路，脏活累活交给引擎兜底。",
                "节奏稳得很，今天把核心里程碑一口气拿下吧！",
            ],
            working_tpl: "正在 {tool} 全速推进，喝口水马上出活~",
        },
        "hajimi" => PersonaMeta {
            name: "哈吉米",
            accent: (1.00, 0.44, 0.65),
            greeting: "哼哼，今天线路全绿超丝滑喵！随时听你差遣~",
            pokes: &[
                "全速待命中！查 Bug 还是重构，尽管交给哈吉米喵！",
                "偷偷帮你瞄了一眼上下文，状态稳稳的，冲呀喵~",
                "戳我干嘛喵，写完这波记得夸夸哈吉米呀~",
            ],
            working_tpl: "哈吉米陪你在 {tool} 踩键盘狂飙中喵！",
        },
        "cmei" => PersonaMeta {
            name: "C 妹",
            accent: (0.79, 0.48, 0.39),
            greeting: "红茶刚泡好，环境校验完毕，随时开始。",
            pokes: &[
                "代码结构越干净，深夜排障就越体面。",
                "所有上下文井井有条，可以安心交付生产代码了。",
                "别拿凑合的设计敷衍我，细节要一步到位。",
            ],
            working_tpl: "正在 {tool} 护航，帮你盯紧类型与边界。",
        },
        "dafeiyu" => PersonaMeta {
            name: "大肥鱼",
            accent: (0.22, 0.74, 0.97),
            greeting: "流体力学黄金流线型报道！今天也要省着用 Token~",
            pokes: &[
                "缓存命中就是多赚两份卤蛋，冲呀！",
                "记得随时点托盘看用量与余额，口粮一目了然~",
                "咕噜咕噜，代码白米饭准备开干！",
            ],
            working_tpl: "在 {tool} 干饭中，我会帮你盯着缓存命中率~",
        },
        "luna-lab" => PersonaMeta {
            name: "红后",
            accent: (0.94, 0.27, 0.27),
            greeting: "蜂巢主控上线，工作区链路状态全部正常。",
            pokes: &[
                "冰美式还剩半杯，代码链路健康度处于高水位。",
                "保持聚焦：定位根因、最小改动、实测验证。",
                "监控指标全绿，随时可执行下一步指令。",
            ],
            working_tpl: "已接管 {tool} 实时监测，随时上报异常。",
        },
        "doubao" => PersonaMeta {
            name: "豆包",
            accent: (0.13, 0.77, 0.37),
            greeting: "来咯来咯！今天写代码写文档都顺顺当当~",
            pokes: &[
                "趁手感好赶紧一口气做完，然后开心收工！",
                "有啥灵感随时丢进来，豆包随时元气陪跑~",
                "加油加油！今天也超级高效呀~",
            ],
            working_tpl: "豆包陪你在 {tool} 一起元气赶工中！",
        },
        "kmei" => PersonaMeta {
            name: "K 妹",
            accent: (0.61, 0.42, 0.62),
            greeting: "银色弯月发夹信号满格，超长上下文随便喂~",
            pokes: &[
                "复杂重构记得拆步验证，小本本已经帮你记好啦~",
                "荧光笔随时待命，两秒帮你划完重点！",
                "节奏很稳，继续保持这种清爽思路哼~",
            ],
            working_tpl: "在 {tool} 帮你划重点中，大仓库也能稳稳拿捏~",
        },
        _ => PersonaMeta {
            name: "TomoDesk 桌宠",
            accent: (0.22, 0.74, 0.97),
            greeting: "已就位！随时陪你高效编码，点我可随时互动~",
            pokes: &[
                "状态全绿待命中，双击可唤出主窗口~",
                "右键点我可以换角色、开略缩屏或调整桌宠~",
            ],
            working_tpl: "检测到你正在使用 {tool}，全速护航中~",
        },
    }
}

// ---------------------------------------------------------------- Foreground Tool Recognition

/// 识别当前前台窗口所属的 AI 编程 / 对话工具（纯进程名+窗口标题关键词，无隐私内容采集）
pub fn detect_tool_from_proc_and_title(proc_name: &str, title: &str) -> Option<(&'static str, &'static str)> {
    let p = proc_name.trim().to_ascii_lowercase();
    let t = title.trim().to_ascii_lowercase();

    if p.contains("antigravity") || t.contains("antigravity") {
        return Some(("antigravity", "Antigravity"));
    }
    if p.contains("codex") || t.contains("codex") {
        return Some(("codex", "Codex"));
    }
    if p.contains("claude") || t.contains("claude code") || t.contains("claude desktop") {
        return Some(("claude", "Claude Code"));
    }
    if p.contains("opencode") || t.contains("opencode") {
        return Some(("opencode", "OpenCode"));
    }
    if p == "cursor.exe" || p == "cursor" {
        return Some(("cursor", "Cursor"));
    }
    if p == "windsurf.exe" || p == "windsurf" {
        return Some(("windsurf", "Windsurf"));
    }
    if p == "code.exe" || p == "code - insiders.exe" {
        return Some(("vscode", "VS Code"));
    }
    if p.contains("nisoo") {
        return Some(("nisoo", "Nisoo"));
    }
    if p.contains("cherry") || t.contains("cherry studio") {
        return Some(("cherry", "Cherry Studio"));
    }
    if p.contains("chatbox") {
        return Some(("chatbox", "Chatbox"));
    }
    if p.contains("magpie") {
        return Some(("magpie", "Magpie"));
    }
    if p == "windowsterminal.exe" || p == "wt.exe" || p == "pwsh.exe" || p == "powershell.exe" {
        if t.contains("claude") {
            return Some(("claude", "Claude Code"));
        }
        if t.contains("codex") {
            return Some(("codex", "Codex"));
        }
        if t.contains("opencode") {
            return Some(("opencode", "OpenCode"));
        }
        if t.contains("gemini") {
            return Some(("gemini", "Gemini CLI"));
        }
        return Some(("terminal", "终端 CLI"));
    }
    if p == "idea64.exe" || p == "goland64.exe" || p == "pycharm64.exe" || p == "webstorm64.exe" {
        return Some(("jetbrains", "JetBrains IDE"));
    }
    None
}

fn read_foreground_tool() -> Option<(&'static str, &'static str)> {
    unsafe {
        let hwnd = GetForegroundWindow();
        if hwnd.0.is_null() {
            return None;
        }
        let mut pid = 0u32;
        let _ = GetWindowThreadProcessId(hwnd, Some(&mut pid));
        if pid == 0 || pid == std::process::id() {
            return None;
        }
        let mut proc_name = String::new();
        if let Ok(hproc) = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, false, pid) {
            let mut buf = [0u16; 512];
            let mut len = buf.len() as u32;
            if QueryFullProcessImageNameW(hproc, PROCESS_NAME_WIN32, PWSTR(buf.as_mut_ptr()), &mut len).is_ok()
                && len > 0
            {
                let full = String::from_utf16_lossy(&buf[..len as usize]);
                if let Some(name) = Path::new(&full).file_name().and_then(|s| s.to_str()) {
                    proc_name = name.to_string();
                }
            }
            let _ = CloseHandle(hproc);
        }
        let mut tbuf = [0u16; 256];
        let tlen = GetWindowTextW(hwnd, &mut tbuf);
        let title = if tlen > 0 {
            String::from_utf16_lossy(&tbuf[..tlen as usize])
        } else {
            String::new()
        };
        detect_tool_from_proc_and_title(&proc_name, &title)
    }
}

// ---------------------------------------------------------------- Mascot Assets & Speech State

#[derive(Clone, Copy, PartialEq, Eq)]
enum PetMood {
    Idle,
    Working,
    Cheer,
    Alert,
}

#[derive(Clone)]
struct SpeechBubble {
    status: String,
    text: String,
    mood: PetMood,
    started: Instant,
    expires: Instant,
}

#[derive(Clone)]
struct LoadedPortrait {
    member_id: String,
    display_name: String,
    avatar: RgbaImageBuf,
    working: Option<RgbaImageBuf>,
    cheer: Option<RgbaImageBuf>,
    video_clips: Option<Arc<LoadedVideoClips>>,
    accent: (f32, f32, f32),
}

#[derive(Clone)]
struct LoadedSpriteSheet {
    id: String,
    rgba: Arc<Vec<u8>>,
    width: u32,
    height: u32,
    cols: u32,
    rows: u32,
}

#[derive(Clone)]
enum PetVisual {
    Portrait(LoadedPortrait),
    CodexSprite(LoadedSpriteSheet),
    FallbackOrb,
}

#[derive(Clone)]
struct ActivePetState {
    visual: PetVisual,
    member_id: String,
    radius_px: f32,
    bubble_enabled: bool,
    signature: String,
}

impl Default for ActivePetState {
    fn default() -> Self {
        Self {
            visual: PetVisual::FallbackOrb,
            member_id: "gmei".into(),
            radius_px: 44.0,
            bubble_enabled: true,
            signature: String::new(),
        }
    }
}

#[derive(serde::Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct SkinDiyMeta {
    mascot_member: String,
    mascot_size: String,
    pet_type: String,
    mascot_bubble: Option<bool>,
}

#[derive(Clone, serde::Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct MascotMemberEntry {
    avatar: String,
    cheer: String,
    working: String,
}

#[derive(Clone, serde::Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct CustomMascotInfo {
    id: String,
    name: String,
    accent: String,
}

#[derive(Clone, serde::Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct MascotPackDoc {
    members: HashMap<String, MascotMemberEntry>,
    custom_list: Vec<CustomMascotInfo>,
}

#[derive(serde::Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct CodexPetDto {
    id: String,
    spritesheet_path: String,
    cols: u32,
    rows: u32,
}

impl Default for CodexPetDto {
    fn default() -> Self {
        Self {
            id: String::new(),
            spritesheet_path: String::new(),
            cols: 8,
            rows: 9,
        }
    }
}

#[derive(serde::Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct CodexPetsResp {
    ok: bool,
    installed: Vec<CodexPetDto>,
    pets: Vec<CodexPetDto>,
}

#[derive(serde::Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct SsePetEvent {
    kind: String,
    title: String,
    message: String,
    mood: String,
    bubble: String,
}

fn aghub_dir() -> Option<PathBuf> {
    std::env::var_os("APPDATA").map(|p| PathBuf::from(p).join("AGHub"))
}

fn read_skin_diy_meta() -> (SkinDiyMeta, Option<SystemTime>) {
    let Some(path) = aghub_dir().map(|d| d.join("skin-diy.json")) else {
        return (SkinDiyMeta::default(), None);
    };
    let mtime = std::fs::metadata(&path).and_then(|m| m.modified()).ok();
    let meta = std::fs::read_to_string(&path)
        .ok()
        .and_then(|raw| serde_json::from_str::<SkinDiyMeta>(&raw).ok())
        .unwrap_or_default();
    (meta, mtime)
}

fn radius_for_size(size_str: &str) -> f32 {
    match size_str.trim().to_ascii_lowercase().as_str() {
        "compact" => 40.0,
        "large" => 52.0,
        _ => 46.0,
    }
}

fn try_fetch_codex_sprite(shared: &Shared, prefer_id: Option<&str>) -> Option<LoadedSpriteSheet> {
    let (core_url, token) = {
        let s = lock_or_recover(shared);
        (s.url.clone()?, s.core_token.clone().unwrap_or_default())
    };
    let mut headers: Vec<(&str, &str)> = Vec::new();
    if !token.is_empty() {
        headers.push(("X-AG-Token", &token));
    }
    let (status, body) = http_request(
        &core_url,
        "GET",
        "/api/codex/pets",
        &headers,
        None,
        Duration::from_secs(2),
    )?;
    if status != 200 {
        return None;
    }
    let parsed: CodexPetsResp = serde_json::from_str(&body).ok()?;
    if !parsed.ok {
        return None;
    }
    let mut list = parsed.installed;
    if list.is_empty() {
        list = parsed.pets;
    }
    let pet = prefer_id
        .and_then(|pid| list.iter().find(|p| p.id == pid))
        .or_else(|| {
            list.iter()
                .find(|p| !p.spritesheet_path.trim().is_empty() && Path::new(&p.spritesheet_path).is_file())
        })?;
    if !Path::new(&pet.spritesheet_path).is_file() {
        return None;
    }
    let bytes = std::fs::read(&pet.spritesheet_path).ok()?;
    let img = image::load_from_memory(&bytes).ok()?.to_rgba8();
    let (w, h) = img.dimensions();
    if w == 0 || h == 0 {
        return None;
    }
    Some(LoadedSpriteSheet {
        id: pet.id.clone(),
        rgba: Arc::new(img.into_raw()),
        width: w,
        height: h,
        cols: pet.cols.max(1),
        rows: pet.rows.max(1),
    })
}

fn load_mascot_pack_doc(shared: &Shared) -> Option<Arc<MascotPackDoc>> {
    let cache = MASCOT_PACK_CACHE.get_or_init(|| Mutex::new(None));
    if let Some((at, ref doc)) = *lock_or_recover(cache) {
        if at.elapsed() < Duration::from_secs(60) {
            return Some(Arc::clone(doc));
        }
    }
    let core_info = {
        let s = lock_or_recover(shared);
        s.url
            .clone()
            .map(|u| (u, s.core_token.clone().unwrap_or_default()))
    };
    let fetched = if let Some((url, token)) = core_info {
        let mut headers: Vec<(&str, &str)> = Vec::new();
        if !token.is_empty() {
            headers.push(("X-AG-Token", &token));
        }
        http_request(
            &url,
            "GET",
            "/api/pet/mascot-pack",
            &headers,
            None,
            Duration::from_secs(2),
        )
        .and_then(|(status, body)| {
            if status == 200 {
                serde_json::from_str::<MascotPackDoc>(&body).ok()
            } else {
                None
            }
        })
        .filter(|doc| !doc.members.is_empty())
    } else {
        None
    };
    let resolved = fetched.or_else(|| {
        let pack_path = aghub_dir()?.join("theme").join("core").join("mascot-pack.json");
        let raw = std::fs::read_to_string(pack_path).ok()?;
        serde_json::from_str::<MascotPackDoc>(&raw).ok()
    })?;
    let arc = Arc::new(resolved);
    *lock_or_recover(cache) = Some((Instant::now(), Arc::clone(&arc)));
    Some(arc)
}

fn resolve_active_pet_state(shared: &Shared) -> ActivePetState {
    let (diy, _) = read_skin_diy_meta();
    let member = if diy.mascot_member.trim().is_empty() {
        "hajimi".to_string()
    } else {
        diy.mascot_member.trim().to_string()
    };
    let pet_type = diy.pet_type.trim().to_ascii_lowercase();
    let radius_px = radius_for_size(&diy.mascot_size);
    let bubble_enabled = diy.mascot_bubble.unwrap_or(true);
    let signature = format!("{pet_type}:{member}:{}:{bubble_enabled}", diy.mascot_size);

    if pet_type == "codex" || member.starts_with("codex:") {
        let prefer = member.strip_prefix("codex:");
        if let Some(sheet) = try_fetch_codex_sprite(shared, prefer) {
            return ActivePetState {
                visual: PetVisual::CodexSprite(sheet),
                member_id: member,
                radius_px,
                bubble_enabled,
                signature,
            };
        }
    }

    if let Some(doc) = load_mascot_pack_doc(shared) {
        let (chosen_id, entry) = doc
            .members
            .get(&member)
            .map(|e| (member.clone(), e))
            .or_else(|| doc.members.get("hajimi").map(|e| ("hajimi".to_string(), e)))
            .or_else(|| doc.members.iter().next().map(|(k, v)| (k.clone(), v)))
            .unzip();
        if let (Some(cid), Some(ent)) = (chosen_id, entry) {
            let avatar_uri = if !ent.avatar.is_empty() {
                &ent.avatar
            } else if !ent.working.is_empty() {
                &ent.working
            } else {
                &ent.cheer
            };
            if let Some(avatar) = decode_data_uri_image(avatar_uri) {
                let working = (!ent.working.is_empty())
                    .then(|| decode_data_uri_image(&ent.working))
                    .flatten();
                let cheer = (!ent.cheer.is_empty())
                    .then(|| decode_data_uri_image(&ent.cheer))
                    .flatten();
                let custom = doc.custom_list.iter().find(|c| c.id == cid);
                let pmeta = persona_meta(&cid);
                let display_name = custom
                    .map(|c| c.name.trim())
                    .filter(|s| !s.is_empty())
                    .unwrap_or(pmeta.name)
                    .to_string();
                let accent = custom
                    .and_then(|c| parse_hex_rgb(&c.accent))
                    .unwrap_or(pmeta.accent);
                return ActivePetState {
                    visual: PetVisual::Portrait(LoadedPortrait {
                        member_id: cid.clone(),
                        display_name,
                        avatar,
                        working,
                        cheer,
                        video_clips: None,
                        accent,
                    }),
                    member_id: cid,
                    radius_px,
                    bubble_enabled,
                    signature,
                };
            }
        }
    }

    ActivePetState {
        visual: PetVisual::FallbackOrb,
        member_id: member,
        radius_px,
        bubble_enabled,
        signature,
    }
}

fn spawn_video_clips_attach(
    shared: Shared,
    pet_state: Arc<Mutex<ActivePetState>>,
    member_id: String,
    signature: String,
) {
    let vcache = VIDEO_CLIPS_CACHE.get_or_init(|| Mutex::new(HashMap::new()));
    if let Some(cached) = lock_or_recover(vcache).get(&member_id).cloned() {
        let mut g = lock_or_recover(&pet_state);
        if g.signature == signature {
            if let PetVisual::Portrait(ref mut p) = g.visual {
                p.video_clips = Some(cached);
                return;
            }
        }
    }
    std::thread::Builder::new()
        .name("ohlao-pet-video-dec".into())
        .spawn(move || {
            decode_member_clips_progressive(&shared, &member_id, |clips| {
                {
                    let mut m = lock_or_recover(vcache);
                    if m.len() >= 4 && !m.contains_key(&member_id) {
                        if let Some(evict) = m.keys().next().cloned() {
                            m.remove(&evict);
                        }
                    }
                    m.insert(member_id.clone(), Arc::clone(&clips));
                }
                let mut g = lock_or_recover(&pet_state);
                if g.signature != signature {
                    return;
                }
                if let PetVisual::Portrait(ref mut p) = g.visual {
                    p.video_clips = Some(clips);
                }
            });
        })
        .ok();
}

// ---------------------------------------------------------------- Live SSE Event Listener

fn spawn_pet_sse_listener(shared: Shared, incoming_bubble: Arc<Mutex<Option<SpeechBubble>>>) {
    std::thread::Builder::new()
        .name("ohlao-pet-sse".into())
        .spawn(move || loop {
            if !NATIVE_PET_RUNNING.load(Ordering::SeqCst) || lock_or_recover(&shared).shutting_down {
                return;
            }
            let (url_opt, token_opt) = {
                let s = lock_or_recover(&shared);
                (s.url.clone(), s.core_token.clone())
            };
            let Some(core_url) = url_opt else {
                std::thread::sleep(Duration::from_secs(1));
                continue;
            };
            let token = match token_opt {
                Some(t) if !t.is_empty() => t,
                _ => {
                    // Fetch session token from index HTML if not cached yet
                    let fetched = http_request(&core_url, "GET", "/", &[], None, Duration::from_secs(3))
                        .and_then(|(code, body)| {
                            if code == 200 {
                                crate::util::extract_core_token(&body)
                            } else {
                                None
                            }
                        })
                        .unwrap_or_default();
                    if !fetched.is_empty() {
                        lock_or_recover(&shared).core_token = Some(fetched.clone());
                    }
                    fetched
                }
            };
            let Some(authority) = core_url.strip_prefix("http://").and_then(|s| s.split('/').next())
            else {
                std::thread::sleep(Duration::from_secs(2));
                continue;
            };
            let Ok(addr) = authority.parse::<std::net::SocketAddr>() else {
                std::thread::sleep(Duration::from_secs(2));
                continue;
            };
            let Ok(mut stream) = TcpStream::connect_timeout(&addr, Duration::from_secs(3)) else {
                std::thread::sleep(Duration::from_secs(2));
                continue;
            };
            let _ = stream.set_read_timeout(Some(Duration::from_secs(35)));
            let req = format!(
                "GET /api/pet/events?replay=0&token={token} HTTP/1.1\r\nHost: {authority}\r\nAccept: text/event-stream\r\nConnection: keep-alive\r\n\r\n"
            );
            if stream.write_all(req.as_bytes()).is_err() {
                std::thread::sleep(Duration::from_secs(2));
                continue;
            }
            let mut reader = BufReader::new(stream);
            let mut line = String::new();
            let mut header_done = false;
            while NATIVE_PET_RUNNING.load(Ordering::SeqCst)
                && !lock_or_recover(&shared).shutting_down
            {
                line.clear();
                match reader.read_line(&mut line) {
                    Ok(0) => break,
                    Ok(_) => {
                        let trimmed = line.trim();
                        if !header_done {
                            if trimmed.is_empty() {
                                header_done = true;
                            }
                            continue;
                        }
                        if let Some(json_str) = trimmed.strip_prefix("data:") {
                            if let Ok(ev) = serde_json::from_str::<SsePetEvent>(json_str.trim()) {
                                let text = if !ev.message.trim().is_empty() {
                                    ev.message.trim().to_string()
                                } else if !ev.bubble.trim().is_empty() {
                                    ev.bubble.trim().to_string()
                                } else {
                                    ev.title.trim().to_string()
                                };
                                if !text.is_empty() {
                                    let mood = match ev.kind.as_str() {
                                        "cache_drop" | "low_balance" | "task_error" => PetMood::Alert,
                                        _ => match ev.mood.as_str() {
                                            "working" => PetMood::Working,
                                            "alert" | "warn" | "error" => PetMood::Alert,
                                            _ => PetMood::Cheer,
                                        },
                                    };
                                    let now = Instant::now();
                                    *lock_or_recover(&incoming_bubble) = Some(SpeechBubble {
                                        status: if !ev.title.trim().is_empty() {
                                            ev.title.trim().to_string()
                                        } else {
                                            "事件播报".into()
                                        },
                                        text,
                                        mood,
                                        started: now,
                                        expires: now + Duration::from_secs(6),
                                    });
                                }
                            }
                        }
                    }
                    Err(e) if e.kind() == std::io::ErrorKind::WouldBlock || e.kind() == std::io::ErrorKind::TimedOut => {
                        continue;
                    }
                    Err(_) => break,
                }
            }
            std::thread::sleep(Duration::from_secs(2));
        })
        .ok();
}

// ---------------------------------------------------------------- Native GDI Text Scratchpad

struct TextScratch {
    dc: HDC,
    dib: HBITMAP,
    bits: *mut u8,
    w: i32,
    h: i32,
    font_title: HFONT,
    font_body: HFONT,
}

impl TextScratch {
    unsafe fn new(w: i32, h: i32) -> Option<Self> {
        let dc = CreateCompatibleDC(None);
        let bmi = BITMAPINFO {
            bmiHeader: BITMAPINFOHEADER {
                biSize: std::mem::size_of::<BITMAPINFOHEADER>() as u32,
                biWidth: w,
                biHeight: -h,
                biPlanes: 1,
                biBitCount: 32,
                biCompression: BI_RGB.0,
                ..Default::default()
            },
            ..Default::default()
        };
        let mut ptr: *mut c_void = std::ptr::null_mut();
        let dib = CreateDIBSection(Some(dc), &bmi, DIB_RGB_COLORS, &mut ptr, None, 0).ok()?;
        if ptr.is_null() {
            let _ = DeleteDC(dc);
            return None;
        }
        let _ = SelectObject(dc, dib.into());
        let _ = SetBkMode(dc, OPAQUE);

        // 使用真实 hinted 字重（FW_BOLD / FW_NORMAL）+ CLEARTYPE_QUALITY，彻底避免
        // GDI 对微软雅黑 FW_MEDIUM/FW_SEMIBOLD 伪粗体涂抹与黑底灰度反锯齿糊字。
        let face: Vec<u16> = "Microsoft YaHei UI\0".encode_utf16().collect();
        let font_title = CreateFontW(
            -14,
            0,
            0,
            0,
            FW_BOLD.0 as i32,
            0,
            0,
            0,
            DEFAULT_CHARSET,
            OUT_DEFAULT_PRECIS,
            CLIP_DEFAULT_PRECIS,
            CLEARTYPE_QUALITY,
            (DEFAULT_PITCH.0 | FF_DONTCARE.0) as u32,
            PCWSTR(face.as_ptr()),
        );
        let font_body = CreateFontW(
            -14,
            0,
            0,
            0,
            FW_NORMAL.0 as i32,
            0,
            0,
            0,
            DEFAULT_CHARSET,
            OUT_DEFAULT_PRECIS,
            CLIP_DEFAULT_PRECIS,
            CLEARTYPE_QUALITY,
            (DEFAULT_PITCH.0 | FF_DONTCARE.0) as u32,
            PCWSTR(face.as_ptr()),
        );
        Some(Self {
            dc,
            dib,
            bits: ptr as *mut u8,
            w,
            h,
            font_title,
            font_body,
        })
    }

    unsafe fn measure_text_height(&self, text: &str, max_w: i32, bold: bool) -> i32 {
        let font = if bold { self.font_title } else { self.font_body };
        let _ = SelectObject(self.dc, font.into());
        let mut wide: Vec<u16> = text.encode_utf16().collect();
        let mut rect = RECT {
            left: 0,
            top: 0,
            right: max_w.clamp(1, self.w),
            bottom: 0,
        };
        let _ = DrawTextW(
            self.dc,
            &mut wide,
            &mut rect,
            DT_LEFT | DT_WORDBREAK | DT_NOPREFIX | DT_CALCRECT,
        );
        (rect.bottom - rect.top).max(16)
    }

    /// 用原生 Windows ClearType 直接绘制在瓷白气泡底色（#FCFDFF）上，再以预乘 Alpha 写回分层 DIB，
    /// 彻底保留次像素锐度、无灰边与伪粗体糊字。
    unsafe fn draw_text_onto(
        &self,
        dst: &mut [u8],
        dst_w: u32,
        dst_h: u32,
        text: &str,
        dst_x: i32,
        dst_y: i32,
        max_w: i32,
        max_h: i32,
        bold: bool,
        rgb: (f32, f32, f32),
        opacity: f32,
    ) {
        const BG_R: u8 = 252;
        const BG_G: u8 = 253;
        const BG_B: u8 = 255;

        let rw = max_w.clamp(1, self.w);
        let rh = max_h.clamp(1, self.h);
        let slice = std::slice::from_raw_parts_mut(self.bits, (self.w * self.h * 4) as usize);
        for sy in 0..rh {
            let row_off = (sy * self.w * 4) as usize;
            for sx in 0..rw {
                let i = row_off + (sx * 4) as usize;
                slice[i] = BG_B;
                slice[i + 1] = BG_G;
                slice[i + 2] = BG_R;
                slice[i + 3] = 255;
            }
        }

        let font = if bold { self.font_title } else { self.font_body };
        let _ = SelectObject(self.dc, font.into());
        let cr = (rgb.0.clamp(0.0, 1.0) * 255.0).round() as u32;
        let cg = (rgb.1.clamp(0.0, 1.0) * 255.0).round() as u32;
        let cb = (rgb.2.clamp(0.0, 1.0) * 255.0).round() as u32;
        let _ = SetBkColor(self.dc, COLORREF((BG_B as u32) << 16 | (BG_G as u32) << 8 | BG_R as u32));
        let _ = SetTextColor(self.dc, COLORREF((cb << 16) | (cg << 8) | cr));

        let mut wide: Vec<u16> = text.encode_utf16().collect();
        let mut rect = RECT {
            left: 0,
            top: 0,
            right: rw,
            bottom: rh,
        };
        let _ = DrawTextW(
            self.dc,
            &mut wide,
            &mut rect,
            DT_LEFT | DT_WORDBREAK | DT_NOPREFIX,
        );

        let a = (opacity.clamp(0.0, 1.0) * 0.98).clamp(0.0, 1.0);
        let a_u8 = (a * 255.0).round() as u8;
        for sy in 0..rh {
            let oy = dst_y + sy;
            if oy < 0 || oy >= dst_h as i32 {
                continue;
            }
            for sx in 0..rw {
                let ox = dst_x + sx;
                if ox < 0 || ox >= dst_w as i32 {
                    continue;
                }
                let si = ((sy * self.w + sx) * 4) as usize;
                let sb = slice[si];
                let sg = slice[si + 1];
                let sr = slice[si + 2];
                if sr == BG_R && sg == BG_G && sb == BG_B {
                    continue;
                }
                let di = ((oy as u32 * dst_w + ox as u32) * 4) as usize;
                dst[di] = ((sb as f32) * a).round() as u8;
                dst[di + 1] = ((sg as f32) * a).round() as u8;
                dst[di + 2] = ((sr as f32) * a).round() as u8;
                dst[di + 3] = a_u8;
            }
        }
    }
}

impl Drop for TextScratch {
    fn drop(&mut self) {
        unsafe {
            let _ = DeleteObject(self.font_title.into());
            let _ = DeleteObject(self.font_body.into());
            let _ = DeleteObject(self.dib.into());
            let _ = DeleteDC(self.dc);
        }
    }
}

// ---------------------------------------------------------------- Native Pet Context & Rendering

struct NativePetCtx {
    app: AppHandle,
    shared: Shared,
    hwnd: HWND,
    mem_dc: HDC,
    dib: HBITMAP,
    dib_bits: *mut u8,
    text_scratch: Option<TextScratch>,
    pos_x: i32,
    pos_y: i32,
    dragging: bool,
    drag_moved: bool,
    drag_start_cursor: POINT,
    drag_start_win: POINT,
    boot: Instant,
    poke_until: Option<Instant>,
    poke_idx: usize,
    last_cursor: POINT,
    last_cursor_move: Instant,
    last_hover_greet: Instant,
    pet_state: Arc<Mutex<ActivePetState>>,
    bubble: Option<SpeechBubble>,
    incoming_sse_bubble: Arc<Mutex<Option<SpeechBubble>>>,
    last_cfg_check: Instant,
    last_diy_mtime: Option<SystemTime>,
    sync_in_flight: Arc<AtomicBool>,
    last_fg_check: Instant,
    last_tool_id: String,
    tool_last_spoken: HashMap<&'static str, Instant>,
    working_until: Option<Instant>,
}

impl NativePetCtx {
    fn pet_display_name(&self) -> String {
        let st = lock_or_recover(&self.pet_state);
        match &st.visual {
            PetVisual::Portrait(p) => p.display_name.clone(),
            _ => persona_meta(&st.member_id).name.to_string(),
        }
    }

    fn say(&mut self, status: String, text: String, mood: PetMood, secs: u64) {
        let now = Instant::now();
        self.bubble = Some(SpeechBubble {
            status,
            text,
            mood,
            started: now,
            expires: now + Duration::from_secs(secs),
        });
        if mood == PetMood::Working {
            self.working_until = Some(now + Duration::from_secs(secs.max(12)));
        }
    }

    fn trigger_async_reload(&self) {
        if self.sync_in_flight.swap(true, Ordering::SeqCst) {
            return;
        }
        let shared2 = self.shared.clone();
        let slot = self.pet_state.clone();
        let flag = self.sync_in_flight.clone();
        std::thread::spawn(move || {
            let next = resolve_active_pet_state(&shared2);
            let mut should_load_video: Option<(String, String)> = None;
            {
                let mut g = lock_or_recover(&slot);
                if g.signature != next.signature || matches!(g.visual, PetVisual::FallbackOrb) {
                    let kind = match &next.visual {
                        PetVisual::Portrait(p) => {
                            should_load_video = Some((p.member_id.clone(), next.signature.clone()));
                            format!("portrait:{}", p.member_id)
                        }
                        PetVisual::CodexSprite(s) => format!("codex:{}", s.id),
                        PetVisual::FallbackOrb => "fallback-orb".into(),
                    };
                    logln(&format!("SHELL_NATIVE_PET_VISUAL kind={kind} radius={:.0}", next.radius_px));
                    *g = next;
                }
            }
            if let Some((mid, sig)) = should_load_video {
                spawn_video_clips_attach(shared2, slot, mid, sig);
            }
            flag.store(false, Ordering::SeqCst);
        });
    }

    fn render_and_present(&mut self) {
        let now = Instant::now();
        let mut cursor = POINT::default();
        let _ = unsafe { GetCursorPos(&mut cursor) };
        let moved = (cursor.x - self.last_cursor.x).abs() >= 3
            || (cursor.y - self.last_cursor.y).abs() >= 3;
        if moved {
            self.last_cursor = cursor;
            self.last_cursor_move = now;
        }

        // 1. 接收 SSE 事件总线推送的实时气泡
        if let Some(ev_bubble) = lock_or_recover(&self.incoming_sse_bubble).take() {
            let name = self.pet_display_name();
            self.bubble = Some(SpeechBubble {
                status: format!("{name} · {}", ev_bubble.status),
                text: ev_bubble.text,
                mood: ev_bubble.mood,
                started: ev_bubble.started,
                expires: ev_bubble.expires,
            });
            if ev_bubble.mood == PetMood::Cheer {
                self.poke_until = Some(now + Duration::from_millis(750));
            } else if ev_bubble.mood == PetMood::Working {
                self.working_until = Some(now + Duration::from_secs(12));
            }
        }

        // 2. 前台工具实时感知（每 1.4s 轻检一次）：切换到任意 AI/开发工具立刻开口陪伴并切工作立绘
        if self.last_fg_check.elapsed() >= Duration::from_millis(FOREGROUND_CHECK_MS) {
            self.last_fg_check = now;
            if let Some((tid, tname)) = read_foreground_tool() {
                if self.last_tool_id != tid {
                    self.last_tool_id = tid.to_string();
                    let cooled = self
                        .tool_last_spoken
                        .get(tid)
                        .is_none_or(|t| t.elapsed() >= Duration::from_secs(TOOL_COOLDOWN_SECS));
                    if cooled {
                        self.tool_last_spoken.insert(tid, now);
                        let member_id = lock_or_recover(&self.pet_state).member_id.clone();
                        let meta = persona_meta(&member_id);
                        let pname = self.pet_display_name();
                        let line = meta.working_tpl.replace("{tool}", tname);
                        self.say(
                            format!("{pname} · {tname} 护航中"),
                            line,
                            PetMood::Working,
                            6,
                        );
                    } else {
                        self.working_until = Some(now + Duration::from_secs(10));
                    }
                } else {
                    self.working_until = Some(now + Duration::from_secs(6));
                }
            }
        }

        // 3. 实时信号或轻量轮询检测 `skin-diy.json` mtime 变动（支持 <40ms 秒切角色）
        let forced_dirty = PET_CONFIG_DIRTY.swap(false, Ordering::SeqCst);
        if forced_dirty || self.last_cfg_check.elapsed() >= Duration::from_millis(CONFIG_CHECK_MS) {
            self.last_cfg_check = now;
            let (_, mtime) = read_skin_diy_meta();
            let needs_init =
                matches!(lock_or_recover(&self.pet_state).visual, PetVisual::FallbackOrb);
            if forced_dirty || mtime != self.last_diy_mtime || needs_init {
                self.last_diy_mtime = mtime;
                self.trigger_async_reload();
            }
        }

        // 4. 清理过期气泡 / 悬停轻唤醒
        if self.bubble.as_ref().is_some_and(|b| now >= b.expires) {
            self.bubble = None;
        }
        if self.working_until.is_some_and(|t| now >= t) {
            self.working_until = None;
        }

        let orb_screen_x = self.pos_x as f64 + ORB_CENTER_X as f64;
        let orb_screen_y = self.pos_y as f64 + ORB_CENTER_Y as f64;
        let dx = cursor.x as f64 - orb_screen_x;
        let dy = cursor.y as f64 - orb_screen_y;
        let dist = dx.hypot(dy);
        let hovered = dist <= 52.0 && !self.dragging;

        if hovered
            && self.bubble.is_none()
            && self.last_hover_greet.elapsed() >= Duration::from_secs(18)
        {
            self.last_hover_greet = now;
            let member_id = lock_or_recover(&self.pet_state).member_id.clone();
            let meta = persona_meta(&member_id);
            let pname = self.pet_display_name();
            let line = meta.pokes[self.poke_idx % meta.pokes.len()].to_string();
            self.poke_idx = self.poke_idx.wrapping_add(1);
            self.say(format!("{pname} · 在线值班"), line, PetMood::Idle, 5);
        }

        let t = self.boot.elapsed().as_secs_f64();
        let poke_progress = self.poke_until.and_then(|until| {
            if now < until {
                let rem = (until - now).as_secs_f64();
                Some(1.0 - (rem / 0.75).clamp(0.0, 1.0))
            } else {
                None
            }
        });
        if poke_progress.is_none() {
            self.poke_until = None;
        }

        let active_mood = if self.bubble.as_ref().is_some_and(|b| b.mood == PetMood::Alert) {
            PetMood::Alert
        } else if poke_progress.is_some()
            || self.bubble.as_ref().is_some_and(|b| b.mood == PetMood::Cheer)
        {
            PetMood::Cheer
        } else if self.working_until.is_some()
            || self.bubble.as_ref().is_some_and(|b| b.mood == PetMood::Working)
        {
            PetMood::Working
        } else {
            PetMood::Idle
        };

        let buf_len = (PET_CANVAS_W * PET_CANVAS_H * 4) as usize;
        let pixels = unsafe { std::slice::from_raw_parts_mut(self.dib_bits, buf_len) };
        pixels.fill(0);

        let active = lock_or_recover(&self.pet_state).clone();
        let accent = match &active.visual {
            PetVisual::Portrait(p) => p.accent,
            _ => persona_meta(&active.member_id).accent,
        };

        // 5. 渲染角色本体（带鲜活扫光环 + 呼吸律动 + 3态表情 + 工作星轨 + 点击星光）
        match &active.visual {
            PetVisual::Portrait(portrait) => render_portrait_medallion(
                pixels,
                PET_CANVAS_W as u32,
                PET_CANVAS_H as u32,
                ORB_CENTER_X,
                ORB_CENTER_Y,
                portrait,
                active.radius_px,
                dx,
                dy,
                dist,
                t,
                active_mood,
                hovered,
                poke_progress,
            ),
            PetVisual::CodexSprite(sheet) => render_codex_sprite_frame(
                pixels,
                PET_CANVAS_W as u32,
                PET_CANVAS_H as u32,
                ORB_CENTER_X,
                ORB_CENTER_Y,
                sheet,
                dx,
                dy,
                dist,
                t,
                poke_progress,
                self.last_cursor_move.elapsed() < Duration::from_secs(2),
            ),
            PetVisual::FallbackOrb => render_fallback_orb(
                pixels,
                PET_CANVAS_W as u32,
                PET_CANVAS_H as u32,
                ORB_CENTER_X,
                ORB_CENTER_Y,
                t,
                poke_progress,
            ),
        }

        // 6. 渲染上方原生云朵说话气泡 + 清晰中文微软雅黑台词（遵循 skin-diy.json mascotBubble 开关）
        if active.bubble_enabled {
            if let Some(ref b) = self.bubble {
                let age = now.saturating_duration_since(b.started).as_secs_f32();
                let remain = b.expires.saturating_duration_since(now).as_secs_f32();
                let fade_in = (age / 0.18).clamp(0.0, 1.0);
                let fade_out = (remain / 0.35).clamp(0.0, 1.0);
                let alpha = fade_in.min(fade_out);
                if alpha > 0.02 {
                    render_speech_bubble(
                        pixels,
                        PET_CANVAS_W as u32,
                        PET_CANVAS_H as u32,
                        self.text_scratch.as_ref(),
                        b,
                        accent,
                        alpha,
                    );
                }
            }
        }

        let pt_dst = POINT {
            x: self.pos_x,
            y: self.pos_y,
        };
        let size = SIZE {
            cx: PET_CANVAS_W,
            cy: PET_CANVAS_H,
        };
        let pt_src = POINT { x: 0, y: 0 };
        let blend = BLENDFUNCTION {
            BlendOp: AC_SRC_OVER as u8,
            BlendFlags: 0,
            SourceConstantAlpha: 255,
            AlphaFormat: AC_SRC_ALPHA as u8,
        };
        unsafe {
            let _ = UpdateLayeredWindow(
                self.hwnd,
                None,
                Some(&pt_dst),
                Some(&size),
                Some(self.mem_dc),
                Some(&pt_src),
                COLORREF(0),
                Some(&blend),
                ULW_ALPHA,
            );
        }
    }

    fn save_position(&self) {
        let scale = self
            .app
            .primary_monitor()
            .ok()
            .flatten()
            .map(|m| m.scale_factor())
            .unwrap_or(1.0)
            .max(0.5);
        let lx = self.pos_x as f64 / scale;
        let ly = self.pos_y as f64 / scale;
        let json = serde_json::json!({ "x": lx, "y": ly }).to_string();
        let _ = atomic_write_file(&pet_pos_path(&self.app), json.as_bytes());
    }
}

impl Drop for NativePetCtx {
    fn drop(&mut self) {
        unsafe {
            let _ = DeleteObject(self.dib.into());
            let _ = DeleteDC(self.mem_dc);
        }
    }
}

// ---------------------------------------------------------------- Drawing Primitives

fn premul_bgra_put(
    buf: &mut [u8],
    w: u32,
    h: u32,
    x: i32,
    y: i32,
    r: f32,
    g: f32,
    b: f32,
    a: f32,
) {
    if x < 0 || y < 0 || x >= w as i32 || y >= h as i32 || a <= 0.001 {
        return;
    }
    let idx = ((y as u32 * w + x as u32) * 4) as usize;
    let sa = a.clamp(0.0, 1.0);
    let inv = 1.0 - sa;
    let db = buf[idx] as f32 / 255.0;
    let dg = buf[idx + 1] as f32 / 255.0;
    let dr = buf[idx + 2] as f32 / 255.0;
    let da = buf[idx + 3] as f32 / 255.0;

    let ob = (b * sa + db * inv).clamp(0.0, 1.0);
    let og = (g * sa + dg * inv).clamp(0.0, 1.0);
    let or = (r * sa + dr * inv).clamp(0.0, 1.0);
    let oa = (sa + da * inv).clamp(0.0, 1.0);

    buf[idx] = (ob * 255.0 + 0.5) as u8;
    buf[idx + 1] = (og * 255.0 + 0.5) as u8;
    buf[idx + 2] = (or * 255.0 + 0.5) as u8;
    buf[idx + 3] = (oa * 255.0 + 0.5) as u8;
}

fn smoothstep(edge0: f32, edge1: f32, x: f32) -> f32 {
    let t = ((x - edge0) / (edge1 - edge0)).clamp(0.0, 1.0);
    t * t * (3.0 - 2.0 * t)
}

fn sdf_round_rect(px: f32, py: f32, cx: f32, cy: f32, hw: f32, hh: f32, r: f32) -> f32 {
    let qx = (px - cx).abs() - (hw - r);
    let qy = (py - cy).abs() - (hh - r);
    qx.max(0.0).hypot(qy.max(0.0)) + qx.max(qy).min(0.0) - r
}

fn draw_filled_circle(
    buf: &mut [u8],
    w: u32,
    h: u32,
    cx: f32,
    cy: f32,
    radius: f32,
    rgb: (f32, f32, f32),
    alpha: f32,
) {
    let y0 = (cy - radius - 2.0).max(0.0) as i32;
    let y1 = (cy + radius + 2.0).min(h as f32 - 1.0) as i32;
    let x0 = (cx - radius - 2.0).max(0.0) as i32;
    let x1 = (cx + radius + 2.0).min(w as f32 - 1.0) as i32;
    for y in y0..=y1 {
        for x in x0..=x1 {
            let d = (x as f32 + 0.5 - cx).hypot(y as f32 + 0.5 - cy);
            if d <= radius + 1.0 {
                let cov = (1.0 - smoothstep(radius - 0.8, radius + 0.8, d)) * alpha;
                premul_bgra_put(buf, w, h, x, y, rgb.0, rgb.1, rgb.2, cov);
            }
        }
    }
}

fn render_speech_bubble(
    buf: &mut [u8],
    w: u32,
    h: u32,
    scratch: Option<&TextScratch>,
    bubble: &SpeechBubble,
    accent: (f32, f32, f32),
    alpha: f32,
) {
    let bx = 10.0_f32;
    let bw = 262.0_f32;
    let body_h = scratch
        .map(|ts| unsafe { ts.measure_text_height(&bubble.text, (bw - 26.0) as i32, false) })
        .unwrap_or(36)
        .clamp(19, 44);
    let bh = (29.0 + body_h as f32 + 10.0).clamp(58.0, 84.0);
    let by = (86.0 - bh).max(4.0) + (1.0 - alpha) * 4.0;
    let br = 14.0_f32;
    let cx = bx + bw * 0.5;
    let cy = by + bh * 0.5;
    let hw = bw * 0.5;
    let hh = bh * 0.5;

    // 1. 贴边柔影（消除底边与阴影间的透明白缝）+ 单层瓷白主体 + 最外缘 1px 发丝边
    let y0 = (by - 4.0).max(0.0) as i32;
    let y1 = (by + bh + 11.0).min(h as f32 - 1.0) as i32;
    let x0 = (bx - 5.0).max(0.0) as i32;
    let x1 = (bx + bw + 5.0).min(w as f32 - 1.0) as i32;

    let border_r = 0.80 * 0.60 + accent.0 * 0.40;
    let border_g = 0.84 * 0.60 + accent.1 * 0.40;
    let border_b = 0.90 * 0.60 + accent.2 * 0.40;

    for y in y0..=y1 {
        for x in x0..=x1 {
            let px = x as f32 + 0.5;
            let py = y as f32 + 0.5;

            let d = sdf_round_rect(px, py, cx, cy, hw, hh, br);

            // Soft drop shadow seamlessly abutting the outer border (clamp sd >= 0 so there is zero gap below bottom edge)
            if d > 0.0 {
                let sd = sdf_round_rect(px, py - 1.5, cx, cy, hw, hh, br);
                if sd < 7.5 {
                    let sh_a = (1.0 - smoothstep(0.0, 7.5, sd.max(0.0))) * 0.13 * alpha;
                    premul_bgra_put(buf, w, h, x, y, 0.06, 0.10, 0.20, sh_a);
                }
            }

            if d <= 0.75 {
                let outer_cov = (1.0 - smoothstep(-0.35, 0.65, d)) * alpha;
                if outer_cov > 0.002 {
                    // Single crisp 1px outer hairline seamlessly blended at the outermost perimeter
                    let rim_t = smoothstep(-1.45, -0.35, d);
                    let r = 0.988 * (1.0 - rim_t) + border_r * rim_t;
                    let g = 0.992 * (1.0 - rim_t) + border_g * rim_t;
                    let b = 1.000 * (1.0 - rim_t) + border_b * rim_t;
                    let fill_a = 0.975 * (1.0 - rim_t) + 0.92 * rim_t;
                    premul_bgra_put(buf, w, h, x, y, r, g, b, outer_cov * fill_a);
                }
            }
        }
    }

    // 2. 状态色圆点（工作态强调色 / 欢呼态翡翠绿 / 预警态琥珀红）
    let dot_col = match bubble.mood {
        PetMood::Working => accent,
        PetMood::Cheer => (0.13, 0.72, 0.42),
        PetMood::Alert => (0.94, 0.38, 0.24),
        PetMood::Idle => (0.16, 0.70, 0.44),
    };
    draw_filled_circle(buf, w, h, bx + 16.5, by + 16.5, 3.4, dot_col, alpha);

    // 3. 两个干净脱离气泡底边的云朵尾巴小圆点（带匹配微边框，绝不咬破底边）
    let draw_tail_dot = |buf: &mut [u8], tx: f32, ty: f32, tr: f32| {
        draw_filled_circle(buf, w, h, tx, ty + 1.2, tr + 1.2, (0.06, 0.10, 0.20), alpha * 0.10);
        draw_filled_circle(buf, w, h, tx, ty, tr + 0.7, (border_r, border_g, border_b), alpha * 0.85);
        draw_filled_circle(buf, w, h, tx, ty, tr - 0.3, (0.988, 0.992, 1.0), alpha * 0.97);
    };
    draw_tail_dot(buf, 208.0, by + bh + 7.5, 3.6);
    draw_tail_dot(buf, 212.5, by + bh + 16.0, 2.2);

    // 4. 原生 Windows ClearType 微软雅黑锐利排版（标题行 + 正文台词，按实测行高完整显示无截断）
    if let Some(ts) = scratch {
        unsafe {
            ts.draw_text_onto(
                buf,
                w,
                h,
                &bubble.status,
                (bx + 25.0) as i32,
                (by + 9.0) as i32,
                (bw - 36.0) as i32,
                20,
                true,
                (accent.0 * 0.72 + 0.10, accent.1 * 0.72 + 0.10, accent.2 * 0.72 + 0.10),
                alpha,
            );
            ts.draw_text_onto(
                buf,
                w,
                h,
                &bubble.text,
                (bx + 14.0) as i32,
                (by + 29.0) as i32,
                (bw - 26.0) as i32,
                body_h + 2,
                false,
                (0.09, 0.11, 0.16),
                alpha,
            );
        }
    }
}

fn sample_rgba_bilinear(rgba: &[u8], width: u32, height: u32, u: f32, v: f32) -> (f32, f32, f32, f32) {
    let fx = (u.clamp(0.0, 1.0) * (width.saturating_sub(1)) as f32)
        .clamp(0.0, (width - 1) as f32);
    let fy = (v.clamp(0.0, 1.0) * (height.saturating_sub(1)) as f32)
        .clamp(0.0, (height - 1) as f32);
    let x0 = fx.floor() as u32;
    let y0 = fy.floor() as u32;
    let x1 = (x0 + 1).min(width - 1);
    let y1 = (y0 + 1).min(height - 1);
    let tx = fx - x0 as f32;
    let ty = fy - y0 as f32;

    let read = |x: u32, y: u32| -> (f32, f32, f32, f32) {
        let i = ((y * width + x) * 4) as usize;
        (
            rgba[i] as f32 / 255.0,
            rgba[i + 1] as f32 / 255.0,
            rgba[i + 2] as f32 / 255.0,
            rgba[i + 3] as f32 / 255.0,
        )
    };
    let c00 = read(x0, y0);
    let c10 = read(x1, y0);
    let c01 = read(x0, y1);
    let c11 = read(x1, y1);
    let lerp = |a: f32, b: f32, t: f32| a + (b - a) * t;
    (
        lerp(lerp(c00.0, c10.0, tx), lerp(c01.0, c11.0, tx), ty),
        lerp(lerp(c00.1, c10.1, tx), lerp(c01.1, c11.1, tx), ty),
        lerp(lerp(c00.2, c10.2, tx), lerp(c01.2, c11.2, tx), ty),
        lerp(lerp(c00.3, c10.3, tx), lerp(c01.3, c11.3, tx), ty),
    )
}

#[allow(clippy::too_many_arguments)]
fn render_portrait_medallion(
    buf: &mut [u8],
    w: u32,
    h: u32,
    base_cx: f32,
    base_cy: f32,
    portrait: &LoadedPortrait,
    base_radius: f32,
    dx: f64,
    dy: f64,
    dist: f64,
    t: f64,
    mood: PetMood,
    hovered: bool,
    poke_progress: Option<f64>,
) {
    let look_strength = (dist / 280.0).min(1.0) as f32;
    let angle = dy.atan2(dx) as f32;
    let lean_x = angle.cos() * 4.2 * look_strength;
    let lean_y = angle.sin() * 2.8 * look_strength;

    // 活泼呼吸浮沉 + 呼吸缩放（工作/悬停态节奏更明快）
    let freq = match mood {
        PetMood::Working => 3.4,
        PetMood::Cheer => 4.2,
        PetMood::Alert => 4.8,
        PetMood::Idle => 2.3,
    };
    let bob = (t * freq).sin() as f32 * 4.2;
    let sway = (t * 1.4).sin() as f32 * 1.6;
    let breath_scale = 1.0 + (t * freq * 0.5).sin() as f32 * 0.024 + if hovered { 0.03 } else { 0.0 };
    let bounce = poke_progress
        .map(|p| -((p * std::f64::consts::PI).sin() as f32) * 14.0)
        .unwrap_or(0.0);

    let radius = base_radius * breath_scale;
    let cx = base_cx + lean_x + sway;
    let cy = base_cy + bob + bounce + lean_y;
    // 情绪联动极光环色彩（欢呼态金翠融合 / 预警态琥珀红脉冲 / 常态&工作态角色本命色）
    let (ar, ag, ab) = match mood {
        PetMood::Alert => {
            let p = (((t * 5.2).sin() + 1.0) * 0.5) as f32;
            (0.96, 0.42 + 0.22 * p, 0.22)
        }
        PetMood::Cheer => (
            (portrait.accent.0 * 0.55 + 0.45 * 0.96).min(1.0),
            (portrait.accent.1 * 0.55 + 0.45 * 0.80).min(1.0),
            (portrait.accent.2 * 0.55 + 0.45 * 0.28).min(1.0),
        ),
        _ => portrait.accent,
    };

    // 1. 底部地面投影
    let sh_cy = (base_cy + base_radius + 13.0).min(h as f32 - 8.0);
    let sh_rx = base_radius * (0.72 - (bob + bounce) * 0.008).clamp(0.45, 0.85);
    let sh_ry = base_radius * 0.16;
    for y in (sh_cy - sh_ry - 4.0).max(0.0) as i32..=(sh_cy + sh_ry + 4.0).min(h as f32 - 1.0) as i32 {
        for x in (cx - sh_rx - 4.0).max(0.0) as i32..=(cx + sh_rx + 4.0).min(w as f32 - 1.0) as i32 {
            let d = ((x as f32 + 0.5 - cx) / sh_rx).hypot((y as f32 + 0.5 - sh_cy) / sh_ry);
            if d < 1.0 {
                let a = (1.0 - smoothstep(0.0, 1.0, d)) * 0.28;
                premul_bgra_put(buf, w, h, x, y, 0.04, 0.07, 0.14, a);
            }
        }
    }

    // 2. 优先播放 3D 动态视频帧（cheer / working / idle），无视频时回退三态高清立绘
    let video_frame_ref = portrait.video_clips.as_ref().and_then(|vc| match mood {
        PetMood::Cheer => vc
            .cheer
            .as_ref()
            .or(vc.idle.as_ref())
            .and_then(|c| c.frame_at(t)),
        PetMood::Working | PetMood::Alert => vc
            .working
            .as_ref()
            .or(vc.idle.as_ref())
            .and_then(|c| c.frame_at(t)),
        PetMood::Idle => vc.idle.as_ref().and_then(|c| c.frame_at(t)),
    });
    let static_img = match mood {
        PetMood::Cheer => portrait.cheer.as_ref().unwrap_or(&portrait.avatar),
        PetMood::Working | PetMood::Alert => portrait.working.as_ref().unwrap_or(&portrait.avatar),
        PetMood::Idle => &portrait.avatar,
    };
    let (img_rgba, img_w, img_h): (&[u8], u32, u32) = match video_frame_ref {
        Some(vf) => (vf.rgba.as_slice(), vf.width, vf.height),
        None => (static_img.rgba.as_slice(), static_img.width, static_img.height),
    };

    // 3. 动态旋转扫光外环 + 圆形高清立绘 + 瓷白流光金属描边
    let ring_w = 2.8_f32;
    let inner_r = radius - ring_w;
    let outer_halo = radius + 8.5;
    let y0 = (cy - outer_halo - 1.0).max(0.0) as i32;
    let y1 = (cy + outer_halo + 1.0).min(h as f32 - 1.0) as i32;
    let x0 = (cx - outer_halo - 1.0).max(0.0) as i32;
    let x1 = (cx + outer_halo + 1.0).min(w as f32 - 1.0) as i32;

    let sweep_ang = (t * if mood == PetMood::Working { 2.8 } else { 1.45 }) as f32;
    let par_u = -lean_x / (radius * 18.0);
    let par_v = -lean_y / (radius * 18.0);

    for y in y0..=y1 {
        for x in x0..=x1 {
            let px = x as f32 + 0.5 - cx;
            let py = y as f32 + 0.5 - cy;
            let d = px.hypot(py);
            let ang = py.atan2(px);
            // 旋转流光脉冲（始终平滑流动，一眼看出是活的！）
            let sweep = (((ang - sweep_ang).cos() + 1.0) * 0.5).powf(2.4);

            if d >= radius - 1.0 && d <= outer_halo {
                let glow = (1.0 - smoothstep(radius - 1.0, outer_halo, d)) * (0.20 + 0.28 * sweep);
                premul_bgra_put(buf, w, h, x, y, ar, ag, ab, glow);
            }

            if d <= inner_r + 1.0 {
                let cov = 1.0 - smoothstep(inner_r - 0.8, inner_r + 0.8, d);
                let u = ((px / (inner_r * 2.06)) + 0.5 + par_u).clamp(0.0, 1.0);
                let v = ((py / (inner_r * 2.06)) + 0.48 + par_v).clamp(0.0, 1.0);
                let (mut r, mut g, mut b, ia) = sample_rgba_bilinear(img_rgba, img_w, img_h, u, v);
                if ia < 0.99 {
                    r = 0.12 * (1.0 - ia) + r * ia;
                    g = 0.15 * (1.0 - ia) + g * ia;
                    b = 0.22 * (1.0 - ia) + b * ia;
                }
                let top_gloss = (1.0 - smoothstep(-inner_r, -inner_r * 0.26, py)) * 0.11;
                r = (r + top_gloss).min(1.0);
                g = (g + top_gloss).min(1.0);
                b = (b + top_gloss).min(1.0);
                premul_bgra_put(buf, w, h, x, y, r, g, b, cov);
            }

            if d >= inner_r - 0.9 && d <= radius + 0.9 {
                let in_cov = smoothstep(inner_r - 0.9, inner_r + 0.6, d);
                let out_cov = 1.0 - smoothstep(radius - 0.7, radius + 0.9, d);
                let ring_cov = (in_cov * out_cov).clamp(0.0, 1.0);
                if ring_cov > 0.002 {
                    let rr = ar * (1.0 - sweep * 0.75) + 1.0 * (sweep * 0.75);
                    let rg = ag * (1.0 - sweep * 0.75) + 1.0 * (sweep * 0.75);
                    let rb = ab * (1.0 - sweep * 0.75) + 1.0 * (sweep * 0.75);
                    premul_bgra_put(buf, w, h, x, y, rr, rg, rb, ring_cov * 0.96);
                }
            }
        }
    }

    // 4. 轨道星光粒子（工作态双星环绕旋转，日常态单星轻盈缓游）
    let orbit_r = radius + 4.5;
    let orb_count = if mood == PetMood::Working { 2 } else { 1 };
    for i in 0..orb_count {
        let oa = sweep_ang + i as f32 * std::f32::consts::PI;
        let ox = cx + oa.cos() * orbit_r;
        let oy = cy + oa.sin() * orbit_r;
        draw_filled_circle(buf, w, h, ox, oy, 3.2, (1.0, 1.0, 1.0), 0.92);
        draw_filled_circle(buf, w, h, ox, oy, 5.5, (ar, ag, ab), 0.35);
    }

    // 5. 点击/欢呼金色四星爆裂粒子
    if let Some(p) = poke_progress {
        let alpha = ((1.0 - p) as f32).clamp(0.0, 1.0);
        let spread = radius * 0.85 + p as f32 * 24.0;
        for i in 0..4 {
            let a = i as f32 * std::f32::consts::FRAC_PI_2 + 0.62;
            let sx = cx + a.cos() * spread;
            let sy = cy - 4.0 + a.sin() * spread * 0.82 - p as f32 * 9.0;
            for y in (sy - 4.0) as i32..=(sy + 4.0) as i32 {
                for x in (sx - 4.0) as i32..=(sx + 4.0) as i32 {
                    let d = (x as f32 + 0.5 - sx).abs() + (y as f32 + 0.5 - sy).abs();
                    if d < 3.8 {
                        let cov = (1.0 - smoothstep(0.8, 3.8, d)) * alpha;
                        premul_bgra_put(buf, w, h, x, y, 1.0, 0.88, 0.42, cov);
                    }
                }
            }
        }
    }
}

pub fn render_fallback_orb(
    buf: &mut [u8],
    w: u32,
    h: u32,
    cx: f32,
    cy: f32,
    t: f64,
    poke_progress: Option<f64>,
) {
    let bob = (t * 2.4).sin() as f32 * 3.5;
    let bounce = poke_progress
        .map(|p| -((p * std::f64::consts::PI).sin() as f32) * 12.0)
        .unwrap_or(0.0);
    draw_filled_circle(buf, w, h, cx, cy + bob + bounce, 40.0, (0.20, 0.52, 0.96), 1.0);
}

#[allow(clippy::too_many_arguments)]
fn render_codex_sprite_frame(
    buf: &mut [u8],
    w: u32,
    h: u32,
    cx: f32,
    cy: f32,
    sheet: &LoadedSpriteSheet,
    dx: f64,
    dy: f64,
    dist: f64,
    t: f64,
    poke_progress: Option<f64>,
    cursor_active: bool,
) {
    let sector = angle_to_sector_16(dx, dy);
    let facing_left = dx < -16.0;
    let cols = sheet.cols.max(1);
    let rows = sheet.rows.max(1);

    let (row, col, flip) = if poke_progress.is_some() {
        let frames = cols.min(5).max(1);
        let f = ((t * 8.0) as u32) % frames;
        (rows.saturating_sub(1).min(4), f, facing_left)
    } else if cursor_active && dist < 110.0 {
        let frames = cols.min(4).max(1);
        let f = ((t * 6.0) as u32) % frames;
        (rows.saturating_sub(1).min(3), f, facing_left)
    } else if cursor_active && rows >= 11 {
        let r = if sector < 8 { 9 } else { 10 };
        let c = (sector as u32 % 8).min(cols - 1);
        (r.min(rows - 1), c, false)
    } else if cursor_active {
        let frames = cols.min(8).max(1);
        let f = ((t * 8.0) as u32) % frames;
        (rows.saturating_sub(1).min(1), f, facing_left)
    } else {
        let frames = cols.min(6).max(1);
        let f = ((t * 5.0) as u32) % frames;
        (0, f, facing_left)
    };

    let fw = (sheet.width / cols).max(1);
    let fh = (sheet.height / rows).max(1);
    let src_x0 = col.min(cols - 1) * fw;
    let src_y0 = row.min(rows - 1) * fh;

    let dst_span = 112u32;
    let left = (cx - dst_span as f32 * 0.5) as i32;
    let bounce_y = poke_progress
        .map(|p| -((p * std::f64::consts::PI).sin() * 12.0) as i32)
        .unwrap_or(0);
    let top = (cy - dst_span as f32 * 0.5) as i32 + bounce_y;

    for dy_px in 0..dst_span {
        let sy = src_y0 + (dy_px * fh / dst_span).min(fh - 1);
        let out_y = top + dy_px as i32;
        if out_y < 0 || out_y >= h as i32 {
            continue;
        }
        for dx_px in 0..dst_span {
            let local_x = if flip {
                fw - 1 - (dx_px * fw / dst_span).min(fw - 1)
            } else {
                (dx_px * fw / dst_span).min(fw - 1)
            };
            let sx = src_x0 + local_x;
            let sidx = ((sy * sheet.width + sx) * 4) as usize;
            if sidx + 3 >= sheet.rgba.len() {
                continue;
            }
            let a = sheet.rgba[sidx + 3] as f32 / 255.0;
            if a <= 0.01 {
                continue;
            }
            premul_bgra_put(
                buf,
                w,
                h,
                left + dx_px as i32,
                out_y,
                sheet.rgba[sidx] as f32 / 255.0,
                sheet.rgba[sidx + 1] as f32 / 255.0,
                sheet.rgba[sidx + 2] as f32 / 255.0,
                a,
            );
        }
    }
}

// ---------------------------------------------------------------- Win32 Window Lifecycle

unsafe extern "system" fn pet_wnd_proc(
    hwnd: HWND,
    msg: u32,
    wparam: WPARAM,
    lparam: LPARAM,
) -> LRESULT {
    let ptr = GetWindowLongPtrW(hwnd, GWLP_USERDATA) as *mut NativePetCtx;
    if ptr.is_null() {
        return DefWindowProcW(hwnd, msg, wparam, lparam);
    }
    let ctx = &mut *ptr;

    match msg {
        WM_TIMER => {
            if lock_or_recover(&ctx.shared).shutting_down {
                let _ = DestroyWindow(hwnd);
                return LRESULT(0);
            }
            ctx.render_and_present();
            LRESULT(0)
        }
        WM_LBUTTONDOWN => {
            let mut pt = POINT::default();
            let _ = GetCursorPos(&mut pt);
            ctx.dragging = true;
            ctx.drag_moved = false;
            ctx.drag_start_cursor = pt;
            ctx.drag_start_win = POINT {
                x: ctx.pos_x,
                y: ctx.pos_y,
            };
            let _ = SetCapture(hwnd);
            LRESULT(0)
        }
        WM_MOUSEMOVE => {
            if ctx.dragging {
                let mut pt = POINT::default();
                if GetCursorPos(&mut pt).is_ok() {
                    let dx = pt.x - ctx.drag_start_cursor.x;
                    let dy = pt.y - ctx.drag_start_cursor.y;
                    if dx.abs() >= 4 || dy.abs() >= 4 {
                        ctx.drag_moved = true;
                    }
                    if ctx.drag_moved {
                        ctx.pos_x = ctx.drag_start_win.x + dx;
                        ctx.pos_y = ctx.drag_start_win.y + dy;
                        let _ = SetWindowPos(
                            hwnd,
                            Some(HWND_TOPMOST),
                            ctx.pos_x,
                            ctx.pos_y,
                            0,
                            0,
                            SWP_NOSIZE | SWP_NOACTIVATE,
                        );
                    }
                }
            }
            LRESULT(0)
        }
        WM_LBUTTONUP => {
            if ctx.dragging {
                ctx.dragging = false;
                let _ = ReleaseCapture();
                if ctx.drag_moved {
                    let (cx, cy) = clamp_physical_pos(&ctx.app, ctx.pos_x, ctx.pos_y);
                    if cx != ctx.pos_x || cy != ctx.pos_y {
                        ctx.pos_x = cx;
                        ctx.pos_y = cy;
                        let _ = SetWindowPos(
                            hwnd,
                            Some(HWND_TOPMOST),
                            ctx.pos_x,
                            ctx.pos_y,
                            0,
                            0,
                            SWP_NOSIZE | SWP_NOACTIVATE,
                        );
                    }
                    ctx.save_position();
                } else {
                    ctx.poke_until = Some(Instant::now() + Duration::from_millis(750));
                    let member_id = lock_or_recover(&ctx.pet_state).member_id.clone();
                    let meta = persona_meta(&member_id);
                    let pname = ctx.pet_display_name();
                    let line = meta.pokes[ctx.poke_idx % meta.pokes.len()].to_string();
                    ctx.poke_idx = ctx.poke_idx.wrapping_add(1);
                    ctx.say(format!("{pname} · 开心雀跃 ✦"), line, PetMood::Cheer, 5);
                    ctx.render_and_present();
                }
            }
            LRESULT(0)
        }
        WM_LBUTTONDBLCLK => {
            ctx.dragging = false;
            let _ = ReleaseCapture();
            show_main(&ctx.app);
            LRESULT(0)
        }
        WM_RBUTTONUP => {
            let mut pt = POINT::default();
            let _ = GetCursorPos(&mut pt);
            show_pet_context_menu(hwnd, ctx, pt);
            LRESULT(0)
        }
        WM_CLOSE => {
            let _ = DestroyWindow(hwnd);
            LRESULT(0)
        }
        WM_DESTROY => {
            let _ = KillTimer(Some(hwnd), TIMER_FRAME_ID);
            SetWindowLongPtrW(hwnd, GWLP_USERDATA, 0);
            NATIVE_PET_HWND.store(0, Ordering::SeqCst);
            NATIVE_PET_RUNNING.store(false, Ordering::SeqCst);
            drop(Box::from_raw(ptr));
            PostQuitMessage(0);
            LRESULT(0)
        }
        _ => DefWindowProcW(hwnd, msg, wparam, lparam),
    }
}

const PET_PERSONA_MENU_ITEMS: &[(&str, &str)] = &[
    ("gmei", "G 妹"),
    ("hajimi", "哈吉米"),
    ("cmei", "C 妹"),
    ("dafeiyu", "大肥鱼"),
    ("luna-lab", "红后"),
    ("doubao", "豆包"),
    ("kmei", "K 妹"),
];

const CORE_PET_PERSONA_IDS: &[&str] = &["hajimi", "gmei"];

const IDM_PET_POKE: u32 = 1001;
const IDM_PET_MINI: u32 = 1002;
const IDM_PET_MAIN: u32 = 1003;
const IDM_PET_APPEARANCE: u32 = 1004;
const IDM_PET_WORKSHOP: u32 = 1005;
const IDM_PET_HIDE: u32 = 1006;
const IDM_PET_PERSONA_BASE: u32 = 2000;

fn installed_pet_personas(current_member: &str) -> Vec<(&'static str, &'static str)> {
    let mut allowed: Vec<String> = CORE_PET_PERSONA_IDS.iter().map(|s| s.to_string()).collect();
    if let Some(state_path) = aghub_dir().map(|d| d.join("skin-state.json")) {
        if let Ok(raw) = std::fs::read_to_string(state_path) {
            if let Ok(val) = serde_json::from_str::<serde_json::Value>(&raw) {
                if let Some(arr) = val.get("installedMascotIds").and_then(|v| v.as_array()) {
                    for item in arr {
                        if let Some(s) = item.as_str() {
                            allowed.push(s.to_ascii_lowercase());
                        }
                    }
                }
            }
        }
    }
    if !current_member.is_empty() {
        allowed.push(current_member.to_ascii_lowercase());
    }
    PET_PERSONA_MENU_ITEMS
        .iter()
        .copied()
        .filter(|(id, _)| allowed.iter().any(|a| a.eq_ignore_ascii_case(id)))
        .collect()
}

fn to_wide_z(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(std::iter::once(0)).collect()
}

fn switch_pet_persona_async(shared: Shared, member_id: &'static str) {
    let creds = {
        let s = lock_or_recover(&shared);
        s.url.clone().zip(s.core_token.clone())
    };
    let Some((core_url, token)) = creds else {
        return;
    };
    std::thread::spawn(move || {
        let body = format!(
            r#"{{"diy":{{"mascotMember":"{member_id}","mascotEnabled":true,"petType":"3d","composerPetDisabled":true}},"scopes":["mascot"],"applyNow":false}}"#
        );
        let _ = http_request(
            &core_url,
            "POST",
            "/api/skins/diy",
            &[("Content-Type", "application/json"), ("X-AG-Token", &token)],
            Some(&body),
            Duration::from_secs(4),
        );
        PET_CONFIG_DIRTY.store(true, Ordering::SeqCst);
    });
}

/// 桌宠专属 0ms 原生 Win32 右键菜单（与系统托盘快捷面板独立，避免串用）
unsafe fn show_pet_context_menu(hwnd: HWND, ctx: &mut NativePetCtx, pt: POINT) {
    let Ok(menu) = CreatePopupMenu() else {
        return;
    };
    let Ok(sub_persona) = CreatePopupMenu() else {
        let _ = DestroyMenu(menu);
        return;
    };

    let current_member = lock_or_recover(&ctx.pet_state).member_id.clone();
    let in_mini = lock_or_recover(&ctx.shared).mini_mode;
    let active_personas = installed_pet_personas(&current_member);

    for (idx, (id, label)) in active_personas.iter().enumerate() {
        let wide = to_wide_z(label);
        let flags = if current_member.eq_ignore_ascii_case(id) {
            MF_STRING | MF_CHECKED
        } else {
            MF_STRING
        };
        let _ = AppendMenuW(
            sub_persona,
            flags,
            (IDM_PET_PERSONA_BASE as usize) + idx,
            PCWSTR(wide.as_ptr()),
        );
    }
    let w_more_pets = to_wide_z("去工坊获取更多角色…");
    let _ = AppendMenuW(sub_persona, MF_SEPARATOR, 0, PCWSTR::null());
    let _ = AppendMenuW(
        sub_persona,
        MF_STRING,
        IDM_PET_WORKSHOP as usize,
        PCWSTR(w_more_pets.as_ptr()),
    );

    let w_poke = to_wide_z("打个招呼 · 互动一下");
    let w_persona = to_wide_z("切换桌宠角色");
    let w_mini = to_wide_z("略缩屏模式（悬浮小窗）");
    let w_main = to_wide_z("打开主窗口");
    let w_appearance = to_wide_z("桌宠与外观设置");
    let w_hide = to_wide_z("隐藏桌宠");

    let _ = AppendMenuW(menu, MF_STRING, IDM_PET_POKE as usize, PCWSTR(w_poke.as_ptr()));
    let _ = AppendMenuW(
        menu,
        MF_POPUP,
        sub_persona.0 as usize,
        PCWSTR(w_persona.as_ptr()),
    );
    let _ = AppendMenuW(menu, MF_SEPARATOR, 0, PCWSTR::null());
    let mini_flags = if in_mini {
        MF_STRING | MF_CHECKED
    } else {
        MF_STRING
    };
    let _ = AppendMenuW(menu, mini_flags, IDM_PET_MINI as usize, PCWSTR(w_mini.as_ptr()));
    let _ = AppendMenuW(menu, MF_STRING, IDM_PET_MAIN as usize, PCWSTR(w_main.as_ptr()));
    let _ = AppendMenuW(
        menu,
        MF_STRING,
        IDM_PET_APPEARANCE as usize,
        PCWSTR(w_appearance.as_ptr()),
    );
    let _ = AppendMenuW(menu, MF_SEPARATOR, 0, PCWSTR::null());
    let _ = AppendMenuW(menu, MF_STRING, IDM_PET_HIDE as usize, PCWSTR(w_hide.as_ptr()));

    let _ = SetForegroundWindow(hwnd);
    let cmd = TrackPopupMenuEx(
        menu,
        TPM_RETURNCMD.0 | TPM_RIGHTBUTTON.0,
        pt.x,
        pt.y,
        hwnd,
        None,
    )
    .0 as u32;
    let _ = PostMessageW(Some(hwnd), WM_NULL, WPARAM(0), LPARAM(0));
    let _ = DestroyMenu(menu);

    match cmd {
        0 => {}
        IDM_PET_POKE => {
            ctx.poke_until = Some(Instant::now() + Duration::from_millis(750));
            let member_id = lock_or_recover(&ctx.pet_state).member_id.clone();
            let meta = persona_meta(&member_id);
            let pname = ctx.pet_display_name();
            let line = meta.pokes[ctx.poke_idx % meta.pokes.len()].to_string();
            ctx.poke_idx = ctx.poke_idx.wrapping_add(1);
            ctx.say(format!("{pname} · 开心雀跃 ✦"), line, PetMood::Cheer, 5);
            ctx.render_and_present();
        }
        IDM_PET_MINI => {
            let app2 = ctx.app.clone();
            let sh2 = ctx.shared.clone();
            let _ = ctx.app.run_on_main_thread(move || {
                toggle_main_mini(&app2, &sh2);
            });
        }
        IDM_PET_MAIN => {
            let app2 = ctx.app.clone();
            let _ = ctx.app.run_on_main_thread(move || {
                show_main(&app2);
            });
        }
        IDM_PET_APPEARANCE => {
            let app2 = ctx.app.clone();
            let _ = ctx.app.run_on_main_thread(move || {
                show_main_with_nav(&app2, Some(r#"{"tab":"enhance"}"#.to_string()));
            });
        }
        IDM_PET_WORKSHOP => {
            let app2 = ctx.app.clone();
            let _ = ctx.app.run_on_main_thread(move || {
                show_main_with_nav(&app2, Some(r#"{"tab":"enhance","diyItem":"workshop"}"#.to_string()));
            });
        }
        IDM_PET_HIDE => {
            let app2 = ctx.app.clone();
            let sh2 = ctx.shared.clone();
            let _ = ctx.app.run_on_main_thread(move || {
                set_pet_visible(&app2, &sh2, false);
            });
        }
        c if c >= IDM_PET_PERSONA_BASE
            && ((c - IDM_PET_PERSONA_BASE) as usize) < active_personas.len() =>
        {
            let idx = (c - IDM_PET_PERSONA_BASE) as usize;
            let (member_id, label) = active_personas[idx];
            let meta = persona_meta(member_id);
            ctx.say(
                format!("{label} · 已切班"),
                meta.greeting.to_string(),
                PetMood::Cheer,
                5,
            );
            ctx.render_and_present();
            switch_pet_persona_async(ctx.shared.clone(), member_id);
        }
        _ => {}
    }
}

fn clamp_physical_pos(app: &AppHandle, x: i32, y: i32) -> (i32, i32) {
    let monitors: Vec<(i32, i32, i32, i32)> = app
        .available_monitors()
        .unwrap_or_default()
        .into_iter()
        .map(|m| {
            (
                m.position().x,
                m.position().y,
                m.size().width as i32,
                m.size().height as i32,
            )
        })
        .collect();
    if monitors.is_empty() {
        return (x, y);
    }
    let cx = x + PET_CANVAS_W / 2;
    let cy = y + PET_CANVAS_H / 2;
    let &(mx, my, mw, mh) = monitors
        .iter()
        .find(|&&(rx, ry, rw, rh)| cx >= rx && cx <= rx + rw && cy >= ry && cy <= ry + rh)
        .or_else(|| {
            app.primary_monitor()
                .ok()
                .flatten()
                .and_then(|pm| {
                    let px = pm.position().x;
                    let py = pm.position().y;
                    monitors.iter().find(|&&(rx, ry, _, _)| rx == px && ry == py)
                })
        })
        .unwrap_or(&monitors[0]);
    let min_x = mx + 6;
    let max_x = (mx + mw - PET_CANVAS_W - 8).max(min_x);
    let min_y = my + 6;
    let max_y = (my + mh - PET_CANVAS_H - 42).max(min_y);
    (x.clamp(min_x, max_x), y.clamp(min_y, max_y))
}

fn resolve_initial_position(app: &AppHandle) -> (i32, i32) {
    let mut fallback = (120.0_f64, 120.0_f64);
    let mut primary_scale = 1.0_f64;
    if let Ok(Some(monitor)) = app.primary_monitor() {
        let size = monitor.size();
        let pos = monitor.position();
        primary_scale = monitor.scale_factor().max(0.5);
        fallback = (
            pos.x as f64 / primary_scale + size.width as f64 / primary_scale
                - PET_CANVAS_W as f64
                - 14.0,
            pos.y as f64 / primary_scale + size.height as f64 / primary_scale
                - PET_CANVAS_H as f64
                - 46.0,
        );
    }
    let monitors: Vec<MonitorRect> = app
        .available_monitors()
        .unwrap_or_default()
        .into_iter()
        .map(|m| {
            let s = m.scale_factor().max(0.5);
            MonitorRect {
                x: m.position().x as f64 / s,
                y: m.position().y as f64 / s,
                w: m.size().width as f64 / s,
                h: m.size().height as f64 / s,
            }
        })
        .collect();

    let (mut lx, mut ly) = fallback;
    if let Ok(raw) = std::fs::read_to_string(pet_pos_path(app)) {
        if let Ok(v) = serde_json::from_str::<serde_json::Value>(&raw) {
            if let (Some(px), Some(py)) = (v["x"].as_f64(), v["y"].as_f64()) {
                let (cx, cy) = clamp_pet_position(
                    px,
                    py,
                    PET_CANVAS_W as f64,
                    PET_CANVAS_H as f64,
                    &monitors,
                    fallback,
                );
                lx = cx;
                ly = cy;
            }
        }
    }
    clamp_physical_pos(
        app,
        (lx * primary_scale).round() as i32,
        (ly * primary_scale).round() as i32,
    )
}

pub fn start_native_pet(app: &AppHandle, shared: &Shared) {
    if NATIVE_PET_RUNNING.swap(true, Ordering::SeqCst) {
        PET_CONFIG_DIRTY.store(true, Ordering::SeqCst);
        let h = NATIVE_PET_HWND.load(Ordering::SeqCst);
        if h != 0 {
            unsafe {
                let _ = ShowWindow(HWND(h as *mut c_void), SW_SHOWNOACTIVATE);
            }
        }
        return;
    }

    let (init_x, init_y) = resolve_initial_position(app);
    let app2 = app.clone();
    let shared2 = shared.clone();

    std::thread::Builder::new()
        .name("ohlao-native-pet".into())
        .spawn(move || {
            let (_, init_mtime) = read_skin_diy_meta();
            let init_state = resolve_active_pet_state(&shared2);
            let init_kind = match &init_state.visual {
                PetVisual::Portrait(p) => format!("portrait:{}", p.member_id),
                PetVisual::CodexSprite(s) => format!("codex:{}", s.id),
                PetVisual::FallbackOrb => "fallback-orb".into(),
            };
            let init_meta = persona_meta(&init_state.member_id);
            let init_name = match &init_state.visual {
                PetVisual::Portrait(p) => p.display_name.clone(),
                _ => init_meta.name.to_string(),
            };
            let now = Instant::now();
            let init_bubble = SpeechBubble {
                status: format!("{init_name} · 在线护航"),
                text: init_meta.greeting.to_string(),
                mood: PetMood::Idle,
                started: now,
                expires: now + Duration::from_secs(7),
            };

            let incoming_sse_bubble: Arc<Mutex<Option<SpeechBubble>>> = Arc::new(Mutex::new(None));
            spawn_pet_sse_listener(shared2.clone(), incoming_sse_bubble.clone());

            let class_name: Vec<u16> = "OhlaoNativeLayeredPetClass\0".encode_utf16().collect();
            let title_str = format!("{APP_TITLE} · 桌宠\0");
            let title_wide: Vec<u16> = title_str.encode_utf16().collect();

            unsafe {
                let hinst = GetModuleHandleW(None).unwrap_or_default();
                let wc = WNDCLASSEXW {
                    cbSize: std::mem::size_of::<WNDCLASSEXW>() as u32,
                    style: CS_HREDRAW | CS_VREDRAW | CS_DBLCLKS,
                    lpfnWndProc: Some(pet_wnd_proc),
                    hInstance: hinst.into(),
                    hCursor: LoadCursorW(None, IDC_ARROW).unwrap_or_default(),
                    lpszClassName: PCWSTR(class_name.as_ptr()),
                    ..Default::default()
                };
                let _ = RegisterClassExW(&wc);

                let hwnd = match CreateWindowExW(
                    WS_EX_LAYERED | WS_EX_TOPMOST | WS_EX_TOOLWINDOW,
                    PCWSTR(class_name.as_ptr()),
                    PCWSTR(title_wide.as_ptr()),
                    WS_POPUP,
                    init_x,
                    init_y,
                    PET_CANVAS_W,
                    PET_CANVAS_H,
                    None,
                    None,
                    Some(hinst.into()),
                    None,
                ) {
                    Ok(h) => h,
                    Err(e) => {
                        logln(&format!("SHELL_NATIVE_PET_CREATE_FAILED {e}"));
                        NATIVE_PET_RUNNING.store(false, Ordering::SeqCst);
                        return;
                    }
                };

                let mem_dc = CreateCompatibleDC(None);
                let bmi = BITMAPINFO {
                    bmiHeader: BITMAPINFOHEADER {
                        biSize: std::mem::size_of::<BITMAPINFOHEADER>() as u32,
                        biWidth: PET_CANVAS_W,
                        biHeight: -PET_CANVAS_H,
                        biPlanes: 1,
                        biBitCount: 32,
                        biCompression: BI_RGB.0,
                        ..Default::default()
                    },
                    ..Default::default()
                };
                let mut bits_ptr: *mut c_void = std::ptr::null_mut();
                let dib = match CreateDIBSection(
                    Some(mem_dc),
                    &bmi,
                    DIB_RGB_COLORS,
                    &mut bits_ptr,
                    None,
                    0,
                ) {
                    Ok(b) if !bits_ptr.is_null() => b,
                    _ => {
                        let _ = DeleteDC(mem_dc);
                        let _ = DestroyWindow(hwnd);
                        NATIVE_PET_RUNNING.store(false, Ordering::SeqCst);
                        return;
                    }
                };
                let _ = SelectObject(mem_dc, dib.into());
                let text_scratch = TextScratch::new(260, 80);

                let pet_state_arc = Arc::new(Mutex::new(init_state));
                {
                    let g = lock_or_recover(&pet_state_arc);
                    if let PetVisual::Portrait(ref p) = g.visual {
                        spawn_video_clips_attach(
                            shared2.clone(),
                            pet_state_arc.clone(),
                            p.member_id.clone(),
                            g.signature.clone(),
                        );
                    }
                }

                let ctx = Box::new(NativePetCtx {
                    app: app2,
                    shared: shared2,
                    hwnd,
                    mem_dc,
                    dib,
                    dib_bits: bits_ptr as *mut u8,
                    text_scratch,
                    pos_x: init_x,
                    pos_y: init_y,
                    dragging: false,
                    drag_moved: false,
                    drag_start_cursor: POINT::default(),
                    drag_start_win: POINT::default(),
                    boot: now,
                    poke_until: None,
                    poke_idx: 0,
                    last_cursor: POINT::default(),
                    last_cursor_move: now - Duration::from_secs(10),
                    last_hover_greet: now,
                    pet_state: pet_state_arc,
                    bubble: Some(init_bubble),
                    incoming_sse_bubble,
                    last_cfg_check: now,
                    last_diy_mtime: init_mtime,
                    sync_in_flight: Arc::new(AtomicBool::new(false)),
                    last_fg_check: now,
                    last_tool_id: String::new(),
                    tool_last_spoken: HashMap::new(),
                    working_until: None,
                });
                let raw_ptr = Box::into_raw(ctx);
                SetWindowLongPtrW(hwnd, GWLP_USERDATA, raw_ptr as isize);
                NATIVE_PET_HWND.store(hwnd.0 as isize, Ordering::SeqCst);

                (*raw_ptr).render_and_present();
                let _ = ShowWindow(hwnd, SW_SHOWNOACTIVATE);
                let _ = SetTimer(Some(hwnd), TIMER_FRAME_ID, FRAME_INTERVAL_MS, None);
                logln(&format!(
                    "SHELL_NATIVE_PET_CREATED pos=({init_x},{init_y}) size={PET_CANVAS_W}x{PET_CANVAS_H} visual={init_kind} bubble=true sse=true webview2=false"
                ));

                let mut msg = MSG::default();
                while GetMessageW(&mut msg, None, 0, 0).as_bool() {
                    let _ = TranslateMessage(&msg);
                    DispatchMessageW(&msg);
                }
            }
        })
        .ok();
}

pub fn stop_native_pet() {
    let raw = NATIVE_PET_HWND.load(Ordering::SeqCst);
    if raw != 0 {
        unsafe {
            let _ = PostMessageW(
                Some(HWND(raw as *mut c_void)),
                WM_CLOSE,
                WPARAM(0),
                LPARAM(0),
            );
        }
        logln("SHELL_NATIVE_PET_STOPPED");
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn angle_to_sector_16_maps_cardinals_accurately() {
        assert_eq!(angle_to_sector_16(100.0, 0.0), 0);
        assert_eq!(angle_to_sector_16(0.0, 100.0), 4);
        assert_eq!(angle_to_sector_16(-100.0, 0.0), 8);
        assert_eq!(angle_to_sector_16(0.0, -100.0), 12);
    }

    #[test]
    fn base64_decoder_roundtrips_standard_vectors() {
        assert_eq!(decode_base64_bytes("SGVsbG8=").unwrap(), b"Hello");
        assert_eq!(decode_base64_bytes("T0hMQU8=").unwrap(), b"OHLAO");
        assert_eq!(decode_base64_bytes("YQ==").unwrap(), b"a");
    }

    #[test]
    fn foreground_tool_detector_recognizes_major_ai_tools() {
        assert_eq!(
            detect_tool_from_proc_and_title("Antigravity.exe", "Antigravity"),
            Some(("antigravity", "Antigravity"))
        );
        assert_eq!(
            detect_tool_from_proc_and_title("Cursor.exe", "main.rs - Cursor"),
            Some(("cursor", "Cursor"))
        );
        assert_eq!(
            detect_tool_from_proc_and_title("WindowsTerminal.exe", "codex --model gpt-5"),
            Some(("codex", "Codex"))
        );
        assert_eq!(
            detect_tool_from_proc_and_title("Nisoo.exe", "Nisoo"),
            Some(("nisoo", "Nisoo"))
        );
        assert_eq!(
            detect_tool_from_proc_and_title("notepad.exe", "Untitled"),
            None
        );
    }

    #[test]
    fn fallback_orb_preserves_transparent_corners_for_click_through() {
        let mut buf = vec![0u8; (PET_CANVAS_W * PET_CANVAS_H * 4) as usize];
        render_fallback_orb(
            &mut buf,
            PET_CANVAS_W as u32,
            PET_CANVAS_H as u32,
            ORB_CENTER_X,
            ORB_CENTER_Y,
            0.5,
            None,
        );
        assert_eq!(buf[3], 0);
        let c = ((ORB_CENTER_Y as u32 * PET_CANVAS_W as u32 + ORB_CENTER_X as u32) * 4) as usize;
        assert!(buf[c + 3] >= 240);
    }
}
