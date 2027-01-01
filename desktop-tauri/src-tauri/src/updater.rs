use std::path::{Path, PathBuf};
use std::process::Command;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use crate::logging::logln;

#[derive(Clone, Debug, serde::Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct StagedUpdatePayload {
    pub kind: String, // "portable" | "nsis"
    pub new_version: String,
    pub staging_dir: String,
    pub shell_path: Option<String>,
    pub core_path: Option<String>,
    pub installer_path: Option<String>,
}

/// Remove `.old.*` backups and stale `.update-staging-*` directories inside `dir`.
pub fn cleanup_old_update_artifacts_in(dir: &Path, stale_after: Duration) {
    let Ok(entries) = std::fs::read_dir(dir) else {
        return;
    };
    let now = SystemTime::now();
    for ent in entries.flatten() {
        let name = ent.file_name().to_string_lossy().to_string();
        let path = ent.path();
        if path.is_dir() {
            if name.starts_with(".update-staging-") {
                let stale = ent
                    .metadata()
                    .and_then(|m| m.modified())
                    .ok()
                    .and_then(|t| now.duration_since(t).ok())
                    .is_some_and(|age| age >= stale_after);
                if stale {
                    let _ = std::fs::remove_dir_all(&path);
                }
            }
            continue;
        }
        let lower = name.to_ascii_lowercase();
        if lower.contains(".exe.old.") || lower.ends_with(".exe.old") || lower.contains(".old.") {
            let _ = std::fs::remove_file(&path);
        }
    }
}

pub fn cleanup_old_update_artifacts() {
    if let Ok(exe) = std::env::current_exe() {
        if let Some(dir) = exe.parent() {
            cleanup_old_update_artifacts_in(dir, Duration::from_secs(3600));
            let runtime_dir = dir.join("runtime");
            if runtime_dir.is_dir() {
                cleanup_old_update_artifacts_in(&runtime_dir, Duration::from_secs(3600));
            }
        }
    }
}

/// Ensure `staging_dir` is strictly a direct `.update-staging-*` child inside `exe_dir`.
pub fn validate_staging_dir(exe_dir: &Path, staging_dir: &Path) -> Result<PathBuf, String> {
    let canon_exe_dir = std::fs::canonicalize(exe_dir)
        .map_err(|e| format!("无法规范化程序目录 {}: {e}", exe_dir.display()))?;
    let canon_stage = std::fs::canonicalize(staging_dir)
        .map_err(|e| format!("升级暂存目录不存在 {}: {e}", staging_dir.display()))?;
    if !canon_stage.is_dir() {
        return Err("升级暂存路径不是目录".into());
    }
    let parent = canon_stage
        .parent()
        .ok_or_else(|| "升级暂存目录无父目录".to_string())?;
    if parent != canon_exe_dir {
        return Err("安全拦截：升级暂存目录不在当前程序目录内".into());
    }
    let name = canon_stage
        .file_name()
        .and_then(|n| n.to_str())
        .unwrap_or("");
    if !name.starts_with(".update-staging-") {
        return Err(format!("安全拦截：非法的升级暂存目录名 {name}"));
    }
    Ok(canon_stage)
}

pub fn validate_file_inside_dir(dir: &Path, file: &Path) -> Result<PathBuf, String> {
    let canon_dir =
        std::fs::canonicalize(dir).map_err(|e| format!("无法规范化目录 {}: {e}", dir.display()))?;
    let canon_file = std::fs::canonicalize(file)
        .map_err(|e| format!("暂存文件不存在 {}: {e}", file.display()))?;
    if !canon_file.is_file() || canon_file.parent() != Some(canon_dir.as_path()) {
        return Err(format!("安全拦截：暂存文件越界 {}", file.display()));
    }
    Ok(canon_file)
}

fn replace_file_with_backup(dst: &Path, src: &Path, stamp: u64) -> Result<PathBuf, String> {
    let dst_name = dst
        .file_name()
        .and_then(|n| n.to_str())
        .ok_or_else(|| format!("非法目标文件名 {}", dst.display()))?;
    let backup = dst.with_file_name(format!("{dst_name}.old.{stamp}"));
    let _ = std::fs::remove_file(&backup);
    if dst.exists() {
        std::fs::rename(dst, &backup)
            .map_err(|e| format!("备份旧文件 {} 失败: {e}", dst.display()))?;
    }
    if let Err(e) = std::fs::rename(src, dst) {
        // Fallback copy across filesystems if rename fails, else restore backup.
        if let Err(ce) = std::fs::copy(src, dst) {
            if backup.exists() {
                let _ = std::fs::rename(&backup, dst);
            }
            return Err(format!(
                "替换 {} 失败 (rename={e}, copy={ce})",
                dst.display()
            ));
        }
        let _ = std::fs::remove_file(src);
    }
    Ok(backup)
}

fn rollback_from_backup(dst: &Path, backup: &Path) {
    if backup.exists() {
        let _ = std::fs::remove_file(dst);
        let _ = std::fs::rename(backup, dst);
    }
}

/// Atomically swap both `core_dst` and `shell_dst` with rollback if the second swap fails.
pub fn swap_binary_pair(
    shell_dst: &Path,
    shell_src: &Path,
    core_dst: &Path,
    core_src: &Path,
    stamp: u64,
) -> Result<(PathBuf, PathBuf), String> {
    let core_backup = replace_file_with_backup(core_dst, core_src, stamp)?;
    match replace_file_with_backup(shell_dst, shell_src, stamp) {
        Ok(shell_backup) => Ok((shell_backup, core_backup)),
        Err(e) => {
            rollback_from_backup(core_dst, &core_backup);
            Err(format!("桌面壳替换失败，已自动回滚核心文件：{e}"))
        }
    }
}

/// Spawn a silent detached helper that waits for `old_pid` to exit (releasing single-instance lock)
/// before launching `exe_path` with `OHLAO_RELAUNCH=1`.
pub fn spawn_relaunch_after_exit(exe_path: &Path, old_pid: u32) -> Result<(), String> {
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        const DETACHED_PROCESS: u32 = 0x0000_0008;
        let script = format!(
            "try {{ Wait-Process -Id {old_pid} -Timeout 12 -ErrorAction SilentlyContinue }} catch {{}}; \
             Start-Sleep -Milliseconds 250; \
             $env:OHLAO_RELAUNCH='1'; \
             Start-Process -FilePath $env:OHLAO_RELAUNCH_EXE"
        );
        Command::new("powershell.exe")
            .args(["-NoProfile", "-WindowStyle", "Hidden", "-Command", &script])
            .env("OHLAO_RELAUNCH_EXE", exe_path)
            .creation_flags(CREATE_NO_WINDOW | DETACHED_PROCESS)
            .spawn()
            .map_err(|e| format!("拉起重启助手失败: {e}"))?;
        Ok(())
    }
    #[cfg(not(windows))]
    {
        Command::new("sh")
            .args([
                "-c",
                "for _ in $(seq 1 100); do kill -0 \"$1\" 2>/dev/null || break; sleep 0.1; done; OHLAO_RELAUNCH=1 \"$2\" >/dev/null 2>&1 &",
                "sh",
                &old_pid.to_string(),
                &exe_path.to_string_lossy(),
            ])
            .spawn()
            .map_err(|e| format!("拉起重启助手失败: {e}"))?;
        Ok(())
    }
}

/// Spawn a silent detached helper that waits for `old_pid` to exit, then launches NSIS installer `/S`.
pub fn spawn_nsis_installer_after_exit(installer_path: &Path, old_pid: u32) -> Result<(), String> {
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        const DETACHED_PROCESS: u32 = 0x0000_0008;
        let script = format!(
            "try {{ Wait-Process -Id {old_pid} -Timeout 12 -ErrorAction SilentlyContinue }} catch {{}}; \
             Start-Sleep -Milliseconds 300; \
             Start-Process -FilePath $env:OHLAO_INSTALLER_EXE -ArgumentList '/S'"
        );
        Command::new("powershell.exe")
            .args(["-NoProfile", "-WindowStyle", "Hidden", "-Command", &script])
            .env("OHLAO_INSTALLER_EXE", installer_path)
            .creation_flags(CREATE_NO_WINDOW | DETACHED_PROCESS)
            .spawn()
            .map_err(|e| format!("启动安装器失败: {e}"))?;
        Ok(())
    }
    #[cfg(not(windows))]
    {
        let _ = (installer_path, old_pid);
        Err("NSIS 安装器仅支持 Windows 平台".into())
    }
}

pub fn now_unix_secs() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0)
}

pub fn log_update_event(msg: &str) {
    logln(&format!("SHELL_UPDATE {msg}"));
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::util::test_temp_dir;

    #[test]
    fn validate_staging_dir_accepts_direct_child_and_blocks_escape() {
        let root = test_temp_dir("upd-validate");
        let ok_dir = root.join(".update-staging-26.1230.1-123");
        let bad_name = root.join("other-dir");
        let outside = test_temp_dir("upd-outside");
        std::fs::create_dir_all(&ok_dir).unwrap();
        std::fs::create_dir_all(&bad_name).unwrap();

        assert!(validate_staging_dir(&root, &ok_dir).is_ok());
        assert!(validate_staging_dir(&root, &bad_name).is_err());
        assert!(validate_staging_dir(&root, &outside).is_err());

        let _ = std::fs::remove_dir_all(&root);
        let _ = std::fs::remove_dir_all(&outside);
    }

    #[test]
    fn swap_binary_pair_replaces_both_and_keeps_backups() {
        let root = test_temp_dir("upd-swap-ok");
        let stage = root.join(".update-staging-26.1230.1-1");
        std::fs::create_dir_all(&stage).unwrap();

        let shell_dst = root.join("ohlao-assistant.exe");
        let core_dst = root.join("ohlao-core.exe");
        let shell_src = stage.join("ohlao-assistant.exe");
        let core_src = stage.join("ohlao-core.exe");

        std::fs::write(&shell_dst, b"OLD_SHELL").unwrap();
        std::fs::write(&core_dst, b"OLD_CORE").unwrap();
        std::fs::write(&shell_src, b"NEW_SHELL").unwrap();
        std::fs::write(&core_src, b"NEW_CORE").unwrap();

        let (shell_bak, core_bak) =
            swap_binary_pair(&shell_dst, &shell_src, &core_dst, &core_src, 999).unwrap();
        assert_eq!(std::fs::read(&shell_dst).unwrap(), b"NEW_SHELL");
        assert_eq!(std::fs::read(&core_dst).unwrap(), b"NEW_CORE");
        assert_eq!(std::fs::read(&shell_bak).unwrap(), b"OLD_SHELL");
        assert_eq!(std::fs::read(&core_bak).unwrap(), b"OLD_CORE");

        let _ = std::fs::remove_dir_all(&root);
    }

    #[test]
    fn swap_binary_pair_rolls_back_core_if_shell_swap_fails() {
        let root = test_temp_dir("upd-swap-rb");
        let stage = root.join(".update-staging-26.1230.1-2");
        std::fs::create_dir_all(&stage).unwrap();

        let shell_dst = root.join("ohlao-assistant.exe");
        let core_dst = root.join("ohlao-core.exe");
        let missing_shell_src = stage.join("does-not-exist.exe");
        let core_src = stage.join("ohlao-core.exe");

        std::fs::write(&shell_dst, b"OLD_SHELL").unwrap();
        std::fs::write(&core_dst, b"OLD_CORE").unwrap();
        std::fs::write(&core_src, b"NEW_CORE").unwrap();

        let res = swap_binary_pair(&shell_dst, &missing_shell_src, &core_dst, &core_src, 1000);
        assert!(res.is_err());
        assert_eq!(std::fs::read(&shell_dst).unwrap(), b"OLD_SHELL");
        assert_eq!(std::fs::read(&core_dst).unwrap(), b"OLD_CORE");

        let _ = std::fs::remove_dir_all(&root);
    }

    #[test]
    fn cleanup_old_update_artifacts_removes_backups_and_preserves_live_binaries() {
        let root = test_temp_dir("upd-cleanup");
        let live = root.join("ohlao-assistant.exe");
        let old = root.join("ohlao-assistant.exe.old.12345");
        let stale_stage = root.join(".update-staging-26.1229.1-1");
        std::fs::write(&live, b"LIVE").unwrap();
        std::fs::write(&old, b"OLD").unwrap();
        std::fs::create_dir_all(&stale_stage).unwrap();

        cleanup_old_update_artifacts_in(&root, Duration::ZERO);
        assert!(live.exists());
        assert!(!old.exists());
        assert!(!stale_stage.exists());

        let _ = std::fs::remove_dir_all(&root);
    }

    #[test]
    fn swap_binary_pair_supports_runtime_subdir_core() {
        let root = test_temp_dir("upd-swap-runtime");
        let runtime_dir = root.join("runtime");
        let stage = root.join(".update-staging-26.1230.1-3");
        std::fs::create_dir_all(&runtime_dir).unwrap();
        std::fs::create_dir_all(&stage).unwrap();

        let shell_dst = root.join("OHLAO 助手.exe");
        let core_dst = runtime_dir.join("ohlao-core.exe");
        let shell_src = stage.join("OHLAO 助手.exe");
        let core_src = stage.join("ohlao-core.exe");

        std::fs::write(&shell_dst, b"OLD_SHELL").unwrap();
        std::fs::write(&core_dst, b"OLD_CORE").unwrap();
        std::fs::write(&shell_src, b"NEW_SHELL").unwrap();
        std::fs::write(&core_src, b"NEW_CORE").unwrap();

        let (shell_bak, core_bak) =
            swap_binary_pair(&shell_dst, &shell_src, &core_dst, &core_src, 1001).unwrap();
        assert_eq!(std::fs::read(&shell_dst).unwrap(), b"NEW_SHELL");
        assert_eq!(std::fs::read(&core_dst).unwrap(), b"NEW_CORE");
        assert_eq!(std::fs::read(&shell_bak).unwrap(), b"OLD_SHELL");
        assert_eq!(std::fs::read(&core_bak).unwrap(), b"OLD_CORE");

        cleanup_old_update_artifacts_in(&root, Duration::ZERO);
        cleanup_old_update_artifacts_in(&runtime_dir, Duration::ZERO);
        assert!(!shell_bak.exists());
        assert!(!core_bak.exists());

        let _ = std::fs::remove_dir_all(&root);
    }
}
