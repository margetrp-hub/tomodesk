use std::fs::{File, OpenOptions};
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex, OnceLock};
use std::time::{SystemTime, UNIX_EPOCH};

use crate::util::lock_or_recover;

const MAX_LOG_BYTES: u64 = 5 * 1024 * 1024;

static SHELL_LOG: OnceLock<Mutex<Option<File>>> = OnceLock::new();
static CORE_LOG: OnceLock<Arc<Mutex<Option<File>>>> = OnceLock::new();
static LOG_DIR: OnceLock<PathBuf> = OnceLock::new();

fn open_rotated_log_with_limit(dir: &Path, filename: &str, max_bytes: u64) -> Option<File> {
    let path = dir.join(filename);
    if let Ok(meta) = std::fs::metadata(&path) {
        if meta.len() > max_bytes {
            let backup = dir.join(format!("{filename}.1"));
            let _ = std::fs::remove_file(&backup);
            let _ = std::fs::rename(&path, &backup);
        }
    }
    OpenOptions::new()
        .create(true)
        .append(true)
        .open(&path)
        .ok()
}

fn open_rotated_log(dir: &Path, filename: &str) -> Option<File> {
    open_rotated_log_with_limit(dir, filename, MAX_LOG_BYTES)
}

fn maybe_rotate_guard(guard: &mut Option<File>, filename: &str) {
    let needs_rotate = guard
        .as_ref()
        .and_then(|f| f.metadata().ok())
        .is_some_and(|m| m.len() > MAX_LOG_BYTES);
    if needs_rotate {
        // Drop handle before renaming so Windows does not fail with sharing violation.
        drop(guard.take());
        if let Some(dir) = LOG_DIR.get() {
            *guard = open_rotated_log(dir, filename);
        }
    }
}

pub fn init_log(dir: PathBuf) {
    let _ = std::fs::create_dir_all(&dir);
    let _ = SHELL_LOG.set(Mutex::new(open_rotated_log(&dir, "shell.log")));
    let _ = CORE_LOG.set(Arc::new(Mutex::new(open_rotated_log(&dir, "core.log"))));
    let _ = LOG_DIR.set(dir);
}

pub fn log_dir() -> Option<&'static PathBuf> {
    LOG_DIR.get()
}

pub fn logln(msg: &str) {
    let ts = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0);
    let line = format!("[{ts}] {msg}");
    println!("{line}");
    if let Some(f) = SHELL_LOG.get() {
        let mut guard = lock_or_recover(f);
        maybe_rotate_guard(&mut guard, "shell.log");
        if let Some(file) = guard.as_mut() {
            let _ = writeln!(file, "{line}");
            let _ = file.flush();
        }
    }
}

/// Shared rotated log writer for core stdout/stderr forwarding.
pub fn core_log_writer() -> Option<Arc<Mutex<Option<File>>>> {
    if let Some(existing) = CORE_LOG.get() {
        return Some(existing.clone());
    }
    let dir = LOG_DIR.get()?;
    let arc = Arc::new(Mutex::new(open_rotated_log(dir, "core.log")));
    let _ = CORE_LOG.set(arc.clone());
    Some(arc)
}

pub fn write_core_line(writer: &Option<Arc<Mutex<Option<File>>>>, prefix: &str, line: &str) {
    if let Some(w) = writer {
        let mut guard = lock_or_recover(w);
        maybe_rotate_guard(&mut guard, "core.log");
        if let Some(file) = guard.as_mut() {
            let _ = writeln!(file, "[{prefix}] {line}");
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn rotated_log_moves_oversized_file_to_backup() {
        let dir = crate::util::test_temp_dir("log-rotate");
        let active = dir.join("test.log");
        std::fs::write(&active, vec![b'x'; 64]).unwrap();

        let mut file = open_rotated_log_with_limit(&dir, "test.log", 32).expect("open rotated");
        writeln!(file, "fresh").unwrap();
        drop(file);

        assert_eq!(std::fs::metadata(dir.join("test.log.1")).unwrap().len(), 64);
        assert_eq!(std::fs::read_to_string(&active).unwrap().trim(), "fresh");
        let _ = std::fs::remove_dir_all(&dir);
    }
}
