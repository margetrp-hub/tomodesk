//! 纯 Rust Windows Media Foundation 原生 3D 桌宠视频解码器（零 WebView2 · 零 FFmpeg）。
//!
//! 从 `ohlao-core` `/api/pet/status`（或 `skin-diy.json` / `theme-patch/user/config.json` 的 `mascotVideoDir`）
//! 定位当前角色的 3D 动态 MP4/WebM（`idle` / `working` / `cheer` / `waking`），利用 Windows 系统自带的
//! `IMFSourceReader` 硬件解码并降采样为紧凑的 `128×128` RGBA 帧环（约 3~4 MB 内存，播放期 0 视频解码 CPU）。

use std::collections::HashMap;
use std::os::windows::ffi::OsStrExt;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::{Duration, Instant};

use windows::core::PCWSTR;
use windows::Win32::Media::MediaFoundation::{
    IMFAttributes, IMFSample, IMFSourceReader, MFCreateAttributes, MFCreateMediaType,
    MFCreateSourceReaderFromURL, MFMediaType_Video, MFShutdown, MFStartup, MFVideoFormat_RGB32,
    MFSTARTUP_NOSOCKET, MF_MT_DEFAULT_STRIDE, MF_MT_FRAME_SIZE, MF_MT_MAJOR_TYPE, MF_MT_SUBTYPE,
    MF_SOURCE_READERF_CURRENTMEDIATYPECHANGED, MF_SOURCE_READERF_ENDOFSTREAM,
    MF_SOURCE_READER_ALL_STREAMS, MF_SOURCE_READER_ENABLE_VIDEO_PROCESSING,
    MF_SOURCE_READER_FIRST_VIDEO_STREAM, MF_VERSION,
};
use windows::Win32::System::Com::{CoInitializeEx, CoUninitialize, COINIT_MULTITHREADED};

use crate::logging::logln;
use crate::sidecar::http_request;
use crate::state::Shared;
use crate::util::lock_or_recover;

pub const PET_VIDEO_DIM: u32 = 128;
const MAX_CLIP_FRAMES: usize = 72;
const MIN_FRAME_STEP_MS: i64 = 42; // ~24fps

#[derive(Clone)]
pub struct VideoFrame {
    pub rgba: Arc<Vec<u8>>,
    pub width: u32,
    pub height: u32,
}

#[derive(Clone)]
pub struct VideoClip {
    pub frames: Vec<VideoFrame>,
    pub fps: f64,
}

impl VideoClip {
    pub fn frame_at(&self, t: f64) -> Option<&VideoFrame> {
        if self.frames.is_empty() {
            return None;
        }
        let fps = self.fps.clamp(8.0, 30.0);
        let idx = ((t.max(0.0) * fps) as usize) % self.frames.len();
        self.frames.get(idx)
    }
}

#[derive(Clone, Default)]
pub struct LoadedVideoClips {
    pub idle: Option<VideoClip>,
    pub working: Option<VideoClip>,
    pub cheer: Option<VideoClip>,
}

impl LoadedVideoClips {
    pub fn has_any(&self) -> bool {
        self.idle.is_some() || self.working.is_some() || self.cheer.is_some()
    }
}

#[derive(Clone, Default)]
pub struct MemberVideoPaths {
    pub idle: Option<PathBuf>,
    pub working: Option<PathBuf>,
    pub cheer: Option<PathBuf>,
}

impl MemberVideoPaths {
    pub fn has_any(&self) -> bool {
        self.idle.is_some() || self.working.is_some() || self.cheer.is_some()
    }
}

#[derive(serde::Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct PetStatusVideosResp {
    ok: bool,
    video_files: HashMap<String, HashMap<String, String>>,
}

/// 将 Windows Media Foundation 解码出的 BGRA32（支持正/负 stride）居中裁切为正方形并双线性缩放到 `dst_dim×dst_dim` RGBA。
pub fn bgra_frame_to_square_rgba(
    src: &[u8],
    src_w: u32,
    src_h: u32,
    stride: i32,
    dst_dim: u32,
) -> Option<VideoFrame> {
    if src_w == 0 || src_h == 0 || dst_dim == 0 {
        return None;
    }
    let abs_stride = stride.unsigned_abs() as usize;
    let row_bytes = (src_w as usize) * 4;
    if abs_stride < row_bytes || src.len() < abs_stride * (src_h as usize) {
        return None;
    }
    let bottom_up = stride < 0;
    let side = src_w.min(src_h) as f32;
    let crop_x0 = (src_w as f32 - side) * 0.5;
    let crop_y0 = (src_h as f32 - side) * 0.5;
    let scale = side / dst_dim as f32;

    let mut out = vec![0u8; (dst_dim as usize) * (dst_dim as usize) * 4];

    let sample_px = |ix: u32, iy: u32| -> (f32, f32, f32) {
        let row = if bottom_up {
            (src_h - 1 - iy) as usize
        } else {
            iy as usize
        };
        let off = row * abs_stride + (ix as usize) * 4;
        // MFVideoFormat_RGB32 memory order on little-endian Windows is B, G, R, X
        let b = src[off] as f32;
        let g = src[off + 1] as f32;
        let r = src[off + 2] as f32;
        (r, g, b)
    };

    for dy in 0..dst_dim {
        let sy = (crop_y0 + (dy as f32 + 0.5) * scale - 0.5).clamp(0.0, (src_h - 1) as f32);
        let y0 = sy.floor() as u32;
        let y1 = (y0 + 1).min(src_h - 1);
        let ty = sy - y0 as f32;
        for dx in 0..dst_dim {
            let sx = (crop_x0 + (dx as f32 + 0.5) * scale - 0.5).clamp(0.0, (src_w - 1) as f32);
            let x0 = sx.floor() as u32;
            let x1 = (x0 + 1).min(src_w - 1);
            let tx = sx - x0 as f32;

            let c00 = sample_px(x0, y0);
            let c10 = sample_px(x1, y0);
            let c01 = sample_px(x0, y1);
            let c11 = sample_px(x1, y1);

            let lerp = |a: f32, b: f32, t: f32| a + (b - a) * t;
            let r = lerp(lerp(c00.0, c10.0, tx), lerp(c01.0, c11.0, tx), ty);
            let g = lerp(lerp(c00.1, c10.1, tx), lerp(c01.1, c11.1, tx), ty);
            let b = lerp(lerp(c00.2, c10.2, tx), lerp(c01.2, c11.2, tx), ty);

            let dst_off = ((dy * dst_dim + dx) as usize) * 4;
            out[dst_off] = r.clamp(0.0, 255.0) as u8;
            out[dst_off + 1] = g.clamp(0.0, 255.0) as u8;
            out[dst_off + 2] = b.clamp(0.0, 255.0) as u8;
            out[dst_off + 3] = 255;
        }
    }

    Some(VideoFrame {
        rgba: Arc::new(out),
        width: dst_dim,
        height: dst_dim,
    })
}

struct MfGuard {
    com_inited: bool,
    mf_started: bool,
}

impl Drop for MfGuard {
    fn drop(&mut self) {
        unsafe {
            if self.mf_started {
                let _ = MFShutdown();
            }
            if self.com_inited {
                CoUninitialize();
            }
        }
    }
}

/// 利用 Windows 内置 Media Foundation 解码 MP4/WebM 为循环帧环。
pub fn decode_video_clip(path: &Path) -> Result<VideoClip, String> {
    if !path.is_file() {
        return Err(format!("video not found: {}", path.display()));
    }
    unsafe {
        let co_hr = CoInitializeEx(None, COINIT_MULTITHREADED);
        let com_inited = co_hr.is_ok();
        let mut guard = MfGuard {
            com_inited,
            mf_started: false,
        };
        MFStartup(MF_VERSION, MFSTARTUP_NOSOCKET).map_err(|e| format!("MFStartup: {e}"))?;
        guard.mf_started = true;

        let mut attrs_opt: Option<IMFAttributes> = None;
        MFCreateAttributes(&mut attrs_opt, 1).map_err(|e| format!("MFCreateAttributes: {e}"))?;
        let attrs = attrs_opt.ok_or_else(|| "null IMFAttributes".to_string())?;
        let _ = attrs.SetUINT32(&MF_SOURCE_READER_ENABLE_VIDEO_PROCESSING, 1);

        let wide: Vec<u16> = path
            .as_os_str()
            .encode_wide()
            .chain(std::iter::once(0))
            .collect();
        let reader: IMFSourceReader = MFCreateSourceReaderFromURL(PCWSTR(wide.as_ptr()), &attrs)
            .map_err(|e| format!("MFCreateSourceReaderFromURL: {e}"))?;

        let all_streams = MF_SOURCE_READER_ALL_STREAMS.0 as u32;
        let vid_stream = MF_SOURCE_READER_FIRST_VIDEO_STREAM.0 as u32;
        let _ = reader.SetStreamSelection(all_streams, false);
        reader
            .SetStreamSelection(vid_stream, true)
            .map_err(|e| format!("SetStreamSelection: {e}"))?;

        let out_type = MFCreateMediaType().map_err(|e| format!("MFCreateMediaType: {e}"))?;
        out_type
            .SetGUID(&MF_MT_MAJOR_TYPE, &MFMediaType_Video)
            .map_err(|e| format!("SetGUID major: {e}"))?;
        out_type
            .SetGUID(&MF_MT_SUBTYPE, &MFVideoFormat_RGB32)
            .map_err(|e| format!("SetGUID RGB32: {e}"))?;
        reader
            .SetCurrentMediaType(vid_stream, None, &out_type)
            .map_err(|e| format!("SetCurrentMediaType RGB32: {e}"))?;

        let query_dims = |r: &IMFSourceReader| -> Result<(u32, u32, i32), String> {
            let cur = r
                .GetCurrentMediaType(vid_stream)
                .map_err(|e| format!("GetCurrentMediaType: {e}"))?;
            let packed = cur
                .GetUINT64(&MF_MT_FRAME_SIZE)
                .map_err(|e| format!("MF_MT_FRAME_SIZE: {e}"))?;
            let w = (packed >> 32) as u32;
            let h = (packed & 0xFFFF_FFFF) as u32;
            let stride = cur
                .GetUINT32(&MF_MT_DEFAULT_STRIDE)
                .map(|v| v as i32)
                .unwrap_or((w * 4) as i32);
            Ok((w, h, stride))
        };

        let (mut src_w, mut src_h, mut stride) = query_dims(&reader)?;
        let min_step_100ns = MIN_FRAME_STEP_MS * 10_000;
        let mut frames = Vec::with_capacity(MAX_CLIP_FRAMES);
        let mut first_ts: Option<i64> = None;
        let mut last_ts: i64 = -min_step_100ns;
        let mut last_accepted_ts: i64 = 0;

        for _ in 0..600 {
            if frames.len() >= MAX_CLIP_FRAMES {
                break;
            }
            let mut stream_idx = 0u32;
            let mut flags = 0u32;
            let mut ts = 0i64;
            let mut sample_opt: Option<IMFSample> = None;
            reader
                .ReadSample(
                    vid_stream,
                    0,
                    Some(&mut stream_idx),
                    Some(&mut flags),
                    Some(&mut ts),
                    Some(&mut sample_opt),
                )
                .map_err(|e| format!("ReadSample: {e}"))?;

            if (flags & (MF_SOURCE_READERF_CURRENTMEDIATYPECHANGED.0 as u32)) != 0 {
                if let Ok(dims) = query_dims(&reader) {
                    src_w = dims.0;
                    src_h = dims.1;
                    stride = dims.2;
                }
            }
            if (flags & (MF_SOURCE_READERF_ENDOFSTREAM.0 as u32)) != 0 {
                break;
            }
            let Some(sample) = sample_opt else {
                continue;
            };
            if !frames.is_empty() && ts > 0 && (ts - last_ts) < min_step_100ns {
                continue;
            }

            let media_buf = match sample.ConvertToContiguousBuffer() {
                Ok(b) => b,
                Err(_) => continue,
            };
            let mut ptr = std::ptr::null_mut();
            let mut cur_len = 0u32;
            if media_buf.Lock(&mut ptr, None, Some(&mut cur_len)).is_ok() {
                if !ptr.is_null() && cur_len > 0 {
                    let slice = std::slice::from_raw_parts(ptr as *const u8, cur_len as usize);
                    if let Some(frame) =
                        bgra_frame_to_square_rgba(slice, src_w, src_h, stride, PET_VIDEO_DIM)
                    {
                        if first_ts.is_none() {
                            first_ts = Some(ts);
                        }
                        last_ts = ts;
                        last_accepted_ts = ts;
                        frames.push(frame);
                    }
                }
                let _ = media_buf.Unlock();
            }
        }

        if frames.is_empty() {
            return Err("no video frames decoded".into());
        }
        let fps = match first_ts {
            Some(ft) if frames.len() > 1 && last_accepted_ts > ft => {
                let dur_secs = (last_accepted_ts - ft) as f64 / 10_000_000.0;
                ((frames.len() - 1) as f64 / dur_secs).clamp(12.0, 28.0)
            }
            _ => 20.0,
        };
        drop(reader);
        drop(guard);
        Ok(VideoClip { frames, fps })
    }
}

fn scan_member_videos_from_dir(dir: &Path, member_id: &str) -> MemberVideoPaths {
    let mut out = MemberVideoPaths::default();
    if !dir.is_dir() {
        return out;
    }
    let m_low = member_id.trim().to_ascii_lowercase();
    if m_low.is_empty() {
        return out;
    }
    let mut files: Vec<(String, PathBuf)> = Vec::new();
    let mut stack = vec![(dir.to_path_buf(), 0usize)];
    while let Some((cur, depth)) = stack.pop() {
        let Ok(entries) = std::fs::read_dir(&cur) else {
            continue;
        };
        for ent in entries.flatten() {
            let p = ent.path();
            if p.is_dir() {
                if depth < 2 {
                    stack.push((p, depth + 1));
                }
                continue;
            }
            let name = ent.file_name().to_string_lossy().to_ascii_lowercase();
            if (name.ends_with(".mp4") || name.ends_with(".webm")) && name.contains(&m_low) {
                files.push((name, p));
            }
        }
    }
    let pick = |tokens: &[&str]| -> Option<PathBuf> {
        for tok in tokens {
            if let Some((_, p)) = files.iter().find(|(n, _)| n.contains(tok)) {
                return Some(p.clone());
            }
        }
        None
    };
    out.idle = pick(&["idle", "waiting", "standby"]);
    out.working = pick(&["working", "making", "connecting", "thinking"]);
    out.cheer = pick(&["levelup", "cheer", "happy", "waking"]);
    if out.idle.is_none() && !files.is_empty() {
        out.idle = Some(files[0].1.clone());
    }
    out
}

fn read_video_dir_from_json(path: &Path) -> Option<PathBuf> {
    let raw = std::fs::read_to_string(path).ok()?;
    let val: serde_json::Value = serde_json::from_str(&raw).ok()?;
    let s = val.get("mascotVideoDir")?.as_str()?.trim();
    if s.is_empty() {
        return None;
    }
    let pb = PathBuf::from(s);
    pb.is_dir().then_some(pb)
}

/// 优先从 Go 核心 `/api/pet/status` 获取角色视频路径，并辅以本地配置文件兜底。
pub fn resolve_member_video_paths(shared: &Shared, member_id: &str) -> MemberVideoPaths {
    let m_low = member_id.trim().to_ascii_lowercase();
    if let Some((core_url, token)) = {
        let s = lock_or_recover(shared);
        s.url
            .clone()
            .map(|u| (u, s.core_token.clone().unwrap_or_default()))
    } {
        let mut headers: Vec<(&str, &str)> = Vec::new();
        if !token.is_empty() {
            headers.push(("X-AG-Token", &token));
        }
        if let Some((200, body)) = http_request(
            &core_url,
            "GET",
            "/api/pet/status",
            &headers,
            None,
            Duration::from_secs(2),
        ) {
            if let Ok(resp) = serde_json::from_str::<PetStatusVideosResp>(&body) {
                if resp.ok {
                    if let Some(m) = resp
                        .video_files
                        .get(member_id)
                        .or_else(|| resp.video_files.get(&m_low))
                    {
                        let to_pb = |k: &str| {
                            m.get(k)
                                .map(PathBuf::from)
                                .filter(|p| p.is_file())
                        };
                        let paths = MemberVideoPaths {
                            idle: to_pb("idle").or_else(|| to_pb("waking")),
                            working: to_pb("working"),
                            cheer: to_pb("cheer").or_else(|| to_pb("waking")),
                        };
                        if paths.has_any() {
                            return paths;
                        }
                    }
                }
            }
        }
    }

    let mut dirs: Vec<PathBuf> = Vec::new();
    if let Some(appdata) = std::env::var_os("APPDATA") {
        let aghub = PathBuf::from(appdata).join("AGHub");
        if let Some(d) = read_video_dir_from_json(&aghub.join("skin-diy.json")) {
            dirs.push(d);
        }
        dirs.push(aghub.join("mascot-videos"));
    }
    if let Some(home) = std::env::var_os("USERPROFILE") {
        let tp = PathBuf::from(home)
            .join(".gemini")
            .join("antigravity")
            .join("theme-patch")
            .join("user");
        if let Some(d) = read_video_dir_from_json(&tp.join("config.json")) {
            dirs.push(d);
        }
        dirs.push(tp.join("mascot"));
    }
    for d in dirs {
        let found = scan_member_videos_from_dir(&d, member_id);
        if found.has_any() {
            return found;
        }
    }
    MemberVideoPaths::default()
}

pub fn decode_member_clips_progressive(
    shared: &Shared,
    member_id: &str,
    on_update: impl Fn(Arc<LoadedVideoClips>),
) {
    let t0 = Instant::now();
    let paths = resolve_member_video_paths(shared, member_id);
    if !paths.has_any() {
        return;
    }
    let mut clips = LoadedVideoClips {
        idle: None,
        working: None,
        cheer: None,
    };

    if let Some(ref p) = paths.idle {
        match decode_video_clip(p) {
            Ok(c) => {
                clips.idle = Some(c);
                on_update(Arc::new(clips.clone()));
            }
            Err(e) => logln(&format!("SHELL_NATIVE_PET_VIDEO_ERR state=idle err={e}")),
        }
    }
    if let Some(ref p) = paths.working {
        if paths.idle.as_ref() != Some(p) {
            if let Ok(c) = decode_video_clip(p) {
                clips.working = Some(c);
            }
        }
    }
    if let Some(ref p) = paths.cheer {
        if paths.idle.as_ref() != Some(p) && paths.working.as_ref() != Some(p) {
            if let Ok(c) = decode_video_clip(p) {
                clips.cheer = Some(c);
            }
        }
    }
    if clips.has_any() {
        let idle_n = clips.idle.as_ref().map(|c| c.frames.len()).unwrap_or(0);
        let work_n = clips.working.as_ref().map(|c| c.frames.len()).unwrap_or(0);
        let cheer_n = clips.cheer.as_ref().map(|c| c.frames.len()).unwrap_or(0);
        let fps = clips.idle.as_ref().map(|c| c.fps).unwrap_or(20.0);
        on_update(Arc::new(clips));
        logln(&format!(
            "SHELL_NATIVE_PET_VIDEO_READY member={member_id} idle={idle_n} working={work_n} cheer={cheer_n} fps={fps:.1} decode_ms={}",
            t0.elapsed().as_millis()
        ));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bgra_frame_to_square_rgba_handles_top_down_and_bottom_up() {
        // 4x2 BGRA image where top row is pure red (BGR=0,0,255) and bottom row is pure blue (BGR=255,0,0)
        let mut src = vec![0u8; 4 * 2 * 4];
        for x in 0..4 {
            let off_top = x * 4;
            src[off_top] = 0;
            src[off_top + 1] = 0;
            src[off_top + 2] = 255;
            src[off_top + 3] = 255;
            let off_bot = (4 + x) * 4;
            src[off_bot] = 255;
            src[off_bot + 1] = 0;
            src[off_bot + 2] = 0;
            src[off_bot + 3] = 255;
        }
        let top_down = bgra_frame_to_square_rgba(&src, 4, 2, 16, 2).expect("top-down");
        assert_eq!((top_down.width, top_down.height), (2, 2));
        // Top pixel should be reddish (R > B)
        assert!(top_down.rgba[0] > 200 && top_down.rgba[2] < 50);

        let bottom_up = bgra_frame_to_square_rgba(&src, 4, 2, -16, 2).expect("bottom-up");
        // Flipped: top pixel should now be bluish (B > R)
        assert!(bottom_up.rgba[2] > 200 && bottom_up.rgba[0] < 50);
    }

    #[test]
    fn decode_real_3d_pet_video_if_present() {
        let Some(sample_os) = std::env::var_os("TOMODESK_TEST_VIDEO") else {
            return;
        };
        let sample = Path::new(&sample_os);
        if !sample.is_file() {
            return;
        }
        let clip = decode_video_clip(sample).expect("Media Foundation should decode gmei-idle-avatar.mp4");
        assert!(clip.frames.len() >= 10, "expected >=10 frames, got {}", clip.frames.len());
        assert_eq!(clip.frames[0].width, PET_VIDEO_DIM);
        assert_eq!(clip.frames[0].height, PET_VIDEO_DIM);
        // Verify frames actually animate (first frame != middle frame)
        let mid = clip.frames.len() / 2;
        assert_ne!(clip.frames[0].rgba, clip.frames[mid].rgba, "video frames must actually animate");
    }
}
