use std::path::Path;
use std::sync::{Mutex, MutexGuard};

#[derive(Clone, serde::Deserialize)]
pub struct PetRegionShape {
    pub kind: String,
    pub left: f64,
    pub top: f64,
    pub right: f64,
    pub bottom: f64,
    #[allow(dead_code)]
    pub rx: f64,
}

#[derive(Clone, serde::Deserialize)]
pub struct PetRegionPayload {
    pub vw: f64,
    pub vh: f64,
    pub shapes: Vec<PetRegionShape>,
}

/// Logical monitor bounding box (in DIP / CSS pixels).
#[derive(Clone, Copy, Debug)]
pub struct MonitorRect {
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
}

/// Recover cleanly from a poisoned mutex instead of cascading panics.
pub fn lock_or_recover<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|e| e.into_inner())
}

/// Atomic file write via temp sibling + rename to prevent truncated JSON on power loss.
pub fn atomic_write_file(path: &Path, content: &[u8]) -> std::io::Result<()> {
    if let Some(parent) = path.parent().filter(|p| !p.as_os_str().is_empty()) {
        std::fs::create_dir_all(parent)?;
    }
    let tmp = path.with_extension("tmp");
    std::fs::write(&tmp, content)?;
    if let Err(err) = std::fs::rename(&tmp, path) {
        // Windows rename onto an existing target can fail if target exists; remove-then-rename fallback.
        let _ = std::fs::remove_file(path);
        if std::fs::rename(&tmp, path).is_err() {
            let _ = std::fs::remove_file(&tmp);
            return Err(err);
        }
    }
    Ok(())
}

pub fn html_escape(s: &str) -> String {
    s.replace('&', "&amp;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
}

pub fn percent_encode(s: &str) -> String {
    let mut out = String::with_capacity(s.len() * 2);
    for b in s.bytes() {
        match b {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => {
                out.push(b as char)
            }
            _ => out.push_str(&format!("%{b:02X}")),
        }
    }
    out
}

pub fn is_deeplink_url(s: &str, scheme: &str) -> bool {
    let prefix = format!("{scheme}://");
    s.len() <= 512 * 1024
        && !s.contains(['\r', '\n', '\0', ' '])
        && s.len() > prefix.len()
        && s.get(..prefix.len())
            .is_some_and(|head| head.eq_ignore_ascii_case(&prefix))
}

pub fn deeplink_action_for_log(uri: &str) -> String {
    let rest = uri.split("://").nth(1).unwrap_or("");
    rest.split(['?', '/'])
        .next()
        .unwrap_or("")
        .chars()
        .take(32)
        .collect()
}

pub fn extract_core_token(html: &str) -> Option<String> {
    for pat in ["name=\"ag-token\" content=\"", "content=\""] {
        if let Some(i) = html.find(pat) {
            let rest = &html[i + pat.len()..];
            if pat == "content=\""
                && !html[..i].ends_with("ag-token\" ")
                && !html[..i].contains("ag-token")
            {
                continue;
            }
            if let Some(end) = rest.find('"') {
                let tok = &rest[..end];
                if tok.len() >= 16 && tok != "__AG_SESSION_TOKEN__" {
                    return Some(tok.to_string());
                }
            }
        }
    }
    None
}

/// Zero-allocation hit test for pet click-through regions (with optional forgiving edge padding).
pub fn point_in_pet_shapes_padded(
    cx: f64,
    cy: f64,
    shapes: &[PetRegionShape],
    pad: f64,
) -> bool {
    shapes.iter().any(|s| {
        if s.kind == "ellipse" {
            let rx = (s.right - s.left) / 2.0 + pad;
            let ry = (s.bottom - s.top) / 2.0 + pad;
            if rx <= 0.0 || ry <= 0.0 {
                return false;
            }
            let mid_x = (s.left + s.right) / 2.0;
            let mid_y = (s.top + s.bottom) / 2.0;
            let dx = (cx - mid_x) / rx;
            let dy = (cy - mid_y) / ry;
            dx * dx + dy * dy <= 1.0
        } else {
            cx >= s.left - pad && cx <= s.right + pad && cy >= s.top - pad && cy <= s.bottom + pad
        }
    })
}

/// Parse status code and body from a raw HTTP/1.x response buffer.
pub fn parse_http_response(raw: &[u8]) -> Option<(u16, String)> {
    let text = String::from_utf8_lossy(raw);
    let status: u16 = text.split_whitespace().nth(1)?.parse().ok()?;
    let resp_body = text
        .split("\r\n\r\n")
        .nth(1)
        .or_else(|| text.split("\n\n").nth(1))
        .unwrap_or("")
        .to_string();
    Some((status, resp_body))
}

/// Validate a restored pet coordinate against all currently connected monitors.
/// If the saved monitor was disconnected and the pet would be off-screen, returns `fallback`.
pub fn clamp_pet_position(
    x: f64,
    y: f64,
    win_w: f64,
    win_h: f64,
    monitors: &[MonitorRect],
    fallback: (f64, f64),
) -> (f64, f64) {
    if !x.is_finite() || !y.is_finite() {
        return fallback;
    }
    if monitors.is_empty() {
        return (x, y);
    }
    let min_visible = 48.0;
    let visible = monitors.iter().any(|m| {
        let overlap_x = (x + win_w).min(m.x + m.w) - x.max(m.x);
        let overlap_y = (y + win_h).min(m.y + m.h) - y.max(m.y);
        overlap_x >= min_visible && overlap_y >= min_visible
    });
    if visible {
        (x, y)
    } else {
        fallback
    }
}

#[cfg(test)]
pub(crate) fn test_temp_dir(prefix: &str) -> std::path::PathBuf {
    use std::time::{SystemTime, UNIX_EPOCH};
    let uniq = format!(
        "{prefix}-{}-{}",
        std::process::id(),
        SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .unwrap_or_default()
            .as_nanos()
    );
    let target_root = std::env::var_os("CARGO_TARGET_DIR")
        .map(std::path::PathBuf::from)
        .unwrap_or_else(|| std::path::PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("target"));
    let dir = target_root.join("test-tmp").join(uniq);
    std::fs::create_dir_all(&dir).expect("create test temp dir");
    dir
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn deeplink_validation_and_action_scrub() {
        assert!(is_deeplink_url("ohlao://connect?token=secret", "ohlao"));
        assert!(is_deeplink_url("TOMODESK://profile?data=abc", "tomodesk"));
        assert!(!is_deeplink_url("ohlao://", "ohlao"));
        assert!(!is_deeplink_url("http://ohlao.com", "ohlao"));
        assert!(!is_deeplink_url("ohlao://bad url", "ohlao"));
        assert!(!is_deeplink_url("你好世界://connect", "ohlao"));
        assert_eq!(
            deeplink_action_for_log("tomodesk://connect?key=neverlog"),
            "connect"
        );
    }

    #[test]
    fn extract_core_token_parses_meta_and_rejects_placeholder() {
        let html = r#"<meta name="ag-token" content="0123456789abcdef0123">"#;
        assert_eq!(
            extract_core_token(html).as_deref(),
            Some("0123456789abcdef0123")
        );
        let placeholder = r#"<meta name="ag-token" content="__AG_SESSION_TOKEN__">"#;
        assert_eq!(extract_core_token(placeholder), None);
    }

    #[test]
    fn pet_shape_hit_testing_rect_and_ellipse() {
        let shapes = vec![
            PetRegionShape {
                kind: "rect".into(),
                left: 10.0,
                top: 10.0,
                right: 50.0,
                bottom: 50.0,
                rx: 0.0,
            },
            PetRegionShape {
                kind: "ellipse".into(),
                left: 100.0,
                top: 100.0,
                right: 140.0,
                bottom: 140.0,
                rx: 20.0,
            },
        ];
        assert!(point_in_pet_shapes_padded(25.0, 25.0, &shapes, 0.0));
        assert!(!point_in_pet_shapes_padded(5.0, 5.0, &shapes, 0.0));
        assert!(point_in_pet_shapes_padded(5.0, 5.0, &shapes, 6.0));
        assert!(!point_in_pet_shapes_padded(3.0, 3.0, &shapes, 6.0));
        assert!(point_in_pet_shapes_padded(120.0, 120.0, &shapes, 0.0));
        assert!(!point_in_pet_shapes_padded(101.0, 101.0, &shapes, 0.0)); // outside ellipse corner
        assert!(!point_in_pet_shapes_padded(96.0, 120.0, &shapes, 0.0));
        assert!(point_in_pet_shapes_padded(96.0, 120.0, &shapes, 6.0));
    }

    #[test]
    fn clamp_pet_position_recovers_disconnected_monitor() {
        let primary = MonitorRect {
            x: 0.0,
            y: 0.0,
            w: 1920.0,
            h: 1080.0,
        };
        let fallback = (1466.0, 678.0);
        // Valid on-screen position preserved
        assert_eq!(
            clamp_pet_position(300.0, 200.0, 440.0, 390.0, &[primary], fallback),
            (300.0, 200.0)
        );
        // Disconnected 2nd monitor on right (x=2500) -> falls back to primary
        assert_eq!(
            clamp_pet_position(2500.0, 200.0, 440.0, 390.0, &[primary], fallback),
            fallback
        );
        // NaN/Inf coordinates safely recover to fallback
        assert_eq!(
            clamp_pet_position(f64::NAN, 100.0, 440.0, 390.0, &[primary], fallback),
            fallback
        );
    }

    #[test]
    fn parse_http_response_handles_crlf_lf_and_head() {
        let ok = b"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\n\r\nhello world";
        assert_eq!(parse_http_response(ok), Some((200, "hello world".into())));

        let head = b"HTTP/1.1 204 No Content\r\nServer: core\r\n\r\n";
        assert_eq!(parse_http_response(head), Some((204, String::new())));

        let lf = b"HTTP/1.0 401 Unauthorized\nContent-Length: 4\n\ndeny";
        assert_eq!(parse_http_response(lf), Some((401, "deny".into())));

        assert_eq!(parse_http_response(b"INVALID"), None);
    }

    #[test]
    fn atomic_write_file_creates_and_overwrites_without_tmp_leftover() {
        let dir = test_temp_dir("atomic");
        let target = dir.join("prefs.json");
        atomic_write_file(&target, br#"{"v":1}"#).unwrap();
        assert_eq!(std::fs::read_to_string(&target).unwrap(), r#"{"v":1}"#);

        atomic_write_file(&target, br#"{"v":2}"#).unwrap();
        assert_eq!(std::fs::read_to_string(&target).unwrap(), r#"{"v":2}"#);
        assert!(!target.with_extension("tmp").exists());
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn html_escape_and_percent_encode_work() {
        assert_eq!(html_escape("a < b & c > d"), "a &lt; b &amp; c &gt; d");
        assert_eq!(percent_encode("A-z_0.9~ /?"), "A-z_0.9~%20%2F%3F");
    }
}
