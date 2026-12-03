//! Current-process resident and physical memory footprint sampling via macOS `proc_pid_rusage`.

use serde::{Deserialize, Serialize};

/// Live process memory footprint snapshot reported to DevTools and VDP state dumps (#233 P5, #240).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ProcessMemorySnapshot {
    /// Current resident set size in bytes (`ri_resident_size`).
    pub rss_bytes: u64,
    /// Current physical footprint in bytes (`ri_phys_footprint`, matching macOS Activity Monitor / `footprint`).
    pub phys_footprint_bytes: u64,
    /// Lifetime peak physical footprint in bytes (`ri_lifetime_max_phys_footprint`).
    pub peak_phys_footprint_bytes: u64,
}

#[cfg(target_os = "macos")]
pub fn current_process_memory() -> Option<ProcessMemorySnapshot> {
    let mut info = std::mem::MaybeUninit::<libc::rusage_info_v4>::zeroed();
    // SAFETY: `proc_pid_rusage` writes an initialized `rusage_info_v4` for the current PID when returning 0.
    let rc = unsafe { libc::proc_pid_rusage(libc::getpid(), libc::RUSAGE_INFO_V4, info.as_mut_ptr().cast()) };
    if rc != 0 {
        return None;
    }
    // SAFETY: `rc == 0` guarantees the kernel initialized `info`.
    let info = unsafe { info.assume_init() };
    Some(ProcessMemorySnapshot {
        rss_bytes: info.ri_resident_size,
        phys_footprint_bytes: info.ri_phys_footprint,
        peak_phys_footprint_bytes: info.ri_lifetime_max_phys_footprint.max(info.ri_phys_footprint),
    })
}

#[cfg(not(target_os = "macos"))]
pub fn current_process_memory() -> Option<ProcessMemorySnapshot> {
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[cfg(target_os = "macos")]
    #[test]
    fn current_process_memory_reports_non_zero_footprint_and_rss() {
        let mem = current_process_memory().expect("macOS proc_pid_rusage succeeds for current PID");
        assert!(mem.rss_bytes > 0, "expected non-zero RSS: {mem:?}");
        assert!(mem.phys_footprint_bytes > 0, "expected non-zero phys_footprint: {mem:?}");
        assert!(
            mem.peak_phys_footprint_bytes >= mem.phys_footprint_bytes,
            "peak footprint should be >= current footprint: {mem:?}"
        );
    }
}
