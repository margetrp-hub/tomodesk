#[cfg(windows)]
use std::os::windows::io::AsRawHandle;
#[cfg(windows)]
use std::process::Child;

#[cfg(windows)]
use windows::Win32::Foundation::{CloseHandle, HANDLE};
#[cfg(windows)]
use windows::Win32::System::JobObjects::{
    AssignProcessToJobObject, CreateJobObjectW, JobObjectExtendedLimitInformation,
    SetInformationJobObject, TerminateJobObject, JOBOBJECT_EXTENDED_LIMIT_INFORMATION,
    JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
};

/// HANDLE 本身不是 Send，包一层供 Mutex 持有；调用方经 Shared 的 Mutex 串行化。
/// 实现 Drop 确保任何错误分支或提前返回都不会泄漏 Windows Job Object 内核句柄。
#[cfg(windows)]
pub struct JobHandle(HANDLE);
#[cfg(windows)]
unsafe impl Send for JobHandle {}

#[cfg(windows)]
impl Drop for JobHandle {
    fn drop(&mut self) {
        unsafe {
            let _ = CloseHandle(self.0);
        }
    }
}

#[cfg(windows)]
pub fn attach(child: &Child) -> Result<JobHandle, String> {
    unsafe {
        let raw =
            CreateJobObjectW(None, None).map_err(|e| format!("CreateJobObjectW 失败：{e}"))?;
        let job = JobHandle(raw);
        let mut info = JOBOBJECT_EXTENDED_LIMIT_INFORMATION::default();
        info.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
        SetInformationJobObject(
            job.0,
            JobObjectExtendedLimitInformation,
            &info as *const _ as *const core::ffi::c_void,
            std::mem::size_of_val(&info) as u32,
        )
        .map_err(|e| format!("SetInformationJobObject 失败：{e}"))?;
        AssignProcessToJobObject(job.0, HANDLE(child.as_raw_handle()))
            .map_err(|e| format!("AssignProcessToJobObject 失败：{e}"))?;
        Ok(job)
    }
}

#[cfg(windows)]
pub fn terminate(job: &JobHandle) {
    unsafe {
        let _ = TerminateJobObject(job.0, 1);
    }
}

#[cfg(windows)]
pub fn close(job: JobHandle) {
    drop(job);
}
