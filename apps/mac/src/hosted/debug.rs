use std::collections::VecDeque;
use std::sync::{Arc, Weak};

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

use super::bundle::workbench_bundle_mode;
use super::hub::ClientsProvider;

pub const MAX_DEBUG_FRAMES: usize = 128;
pub const MAX_DEBUG_VIEW_COMMITS: usize = 64;
pub const SLOW_FRAME_US: u64 = 16_000;
/// Main-thread or view-commit long-task threshold (`50ms`, #233 P1/P4).
pub const LONG_TASK_US: u64 = 50_000;
/// Always-on severe stall logging threshold (`300ms`, #233 P4).
pub const SEVERE_STALL_MS: f64 = 300.0;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DebugFrameRecord {
    pub seq: u64,
    pub time: i64,
    pub duration_us: u64,
    pub slow: bool,
    pub summary: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DebugViewCommitRecord {
    pub seq: u64,
    pub time: i64,
    pub view: String,
    pub route: String,
    pub commit_ms: f64,
    pub slow: bool,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DebugCacheEntry {
    pub name: String,
    pub entries: u32,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub detail: Option<String>,
}

struct ShellDebugInner {
    routes: vibevalley_protocol::DebugRouteState,
    caches: Vec<DebugCacheEntry>,
    bundle_mode: Option<&'static str>,
    loopback_url: Option<String>,
    boot_ms: Option<u64>,
    last_frame_ms: Option<f64>,
    last_view_commit_ms: Option<f64>,
    next_frame_seq: u64,
    frames: VecDeque<DebugFrameRecord>,
    next_view_commit_seq: u64,
    view_commits: VecDeque<DebugViewCommitRecord>,
    clients: Option<Weak<ClientsProvider>>,
}

/// Lightweight GPUI shell state snapshot exposed to `Server::host_debug()`.
#[derive(Clone)]
pub struct ShellDebugHandle {
    inner: Arc<v_core::sync::RwLock<ShellDebugInner>>,
}

impl gpui::Global for ShellDebugHandle {}

impl Default for ShellDebugHandle {
    fn default() -> Self {
        Self::new()
    }
}

fn now_millis() -> i64 {
    v_core::time::now_ms()
}

fn parse_loopback_port(url: &str) -> Option<u16> {
    let rest = url.rsplit_once(':')?.1;
    rest.split('/').next()?.parse::<u16>().ok()
}

impl ShellDebugHandle {
    pub fn new() -> Self {
        Self {
            inner: Arc::new(v_core::sync::RwLock::new(ShellDebugInner {
                routes: vibevalley_protocol::DebugRouteState {
                    current: Some("/issues".into()),
                    native_workspace: Some(false),
                    panel: Some("files".into()),
                    inspector_open: Some(false),
                    projects: Some(Vec::new()),
                    ..Default::default()
                },
                caches: Vec::new(),
                bundle_mode: None,
                loopback_url: None,
                boot_ms: None,
                last_frame_ms: None,
                last_view_commit_ms: None,
                next_frame_seq: 0,
                frames: VecDeque::with_capacity(MAX_DEBUG_FRAMES),
                next_view_commit_seq: 0,
                view_commits: VecDeque::with_capacity(MAX_DEBUG_VIEW_COMMITS),
                clients: None,
            })),
        }
    }

    pub fn update_shell(&self, routes: vibevalley_protocol::DebugRouteState, caches: Vec<DebugCacheEntry>) {
        let mut guard = self.inner.write();
        guard.routes = routes;
        guard.caches = caches;
    }

    pub fn set_boot_info(&self, loopback_url: String, boot_ms: u64) {
        let mut guard = self.inner.write();
        guard.loopback_url = Some(loopback_url);
        guard.boot_ms = Some(boot_ms);
    }

    #[cfg(test)]
    pub fn set_bundle_mode(&self, mode: &'static str) {
        self.inner.write().bundle_mode = Some(mode);
    }

    pub fn attach_clients(&self, provider: &Arc<ClientsProvider>) {
        self.inner.write().clients = Some(Arc::downgrade(provider));
    }

    pub fn loopback_port(&self) -> Option<u16> {
        self.inner.read().loopback_url.as_deref().and_then(parse_loopback_port)
    }

    pub fn loopback_url(&self) -> Option<String> {
        self.inner.read().loopback_url.clone()
    }

    pub fn last_frame_ms(&self) -> Option<f64> {
        self.inner.read().last_frame_ms
    }

    pub fn set_last_frame_ms(&self, ms: f64) {
        self.inner.write().last_frame_ms = Some(ms);
    }

    pub fn record_frame(&self, duration_us: u64, summary: &str) -> DebugFrameRecord {
        let mut guard = self.inner.write();
        guard.next_frame_seq += 1;
        let record = DebugFrameRecord {
            seq: guard.next_frame_seq,
            time: now_millis(),
            duration_us,
            slow: duration_us >= SLOW_FRAME_US,
            summary: summary.to_string(),
        };
        guard.last_frame_ms = Some(duration_us as f64 / 1000.0);
        if guard.frames.len() >= MAX_DEBUG_FRAMES {
            guard.frames.pop_front();
        }
        guard.frames.push_back(record.clone());
        record
    }

    /// Records a host-observed view-layer commit latency for a route switch (`navigate` → `AppView` commit, #233 P1/P4).
    /// Commits at or above [`LONG_TASK_US`] are also appended to `frames` so DevTools surfaces view-layer stalls.
    pub fn record_view_commit(&self, view: &str, route: &str, commit_us: u64) -> DebugViewCommitRecord {
        let mut guard = self.inner.write();
        guard.next_view_commit_seq += 1;
        let commit_ms = (commit_us as f64 / 10.0).round() / 100.0;
        let slow = commit_us >= LONG_TASK_US;
        let record = DebugViewCommitRecord {
            seq: guard.next_view_commit_seq,
            time: now_millis(),
            view: view.to_string(),
            route: route.to_string(),
            commit_ms,
            slow,
        };
        guard.last_view_commit_ms = Some(commit_ms);
        if guard.view_commits.len() >= MAX_DEBUG_VIEW_COMMITS {
            guard.view_commits.pop_front();
        }
        guard.view_commits.push_back(record.clone());
        if slow {
            guard.next_frame_seq += 1;
            let frame = DebugFrameRecord {
                seq: guard.next_frame_seq,
                time: record.time,
                duration_us: commit_us,
                slow: true,
                summary: format!("view_commit:{view}:{route}"),
            };
            if guard.frames.len() >= MAX_DEBUG_FRAMES {
                guard.frames.pop_front();
            }
            guard.frames.push_back(frame);
        }
        record
    }
}

impl vibevalley_server::HostDebugBridge for ShellDebugHandle {
    fn snapshot_json(&self) -> String {
        let (routes, caches, bundle_mode, loopback_url, boot_ms, last_frame_ms, last_view_commit_ms, frames, view_commits, provider) = {
            let guard = self.inner.read();
            (
                guard.routes.clone(),
                guard.caches.clone(),
                guard.bundle_mode.unwrap_or_else(workbench_bundle_mode),
                guard.loopback_url.clone(),
                guard.boot_ms,
                guard.last_frame_ms,
                guard.last_view_commit_ms,
                guard.frames.iter().cloned().collect::<Vec<_>>(),
                guard.view_commits.iter().cloned().collect::<Vec<_>>(),
                guard.clients.as_ref().and_then(Weak::upgrade),
            )
        };
        let clients: Vec<Value> = provider
            .map(|p| {
                p().into_iter()
                    .map(|c| {
                        json!({
                            "id": c.identity.id,
                            "kind": c.identity.kind.as_str(),
                            "label": c.identity.label,
                            "watches": c.watches,
                            "subscriptions": c.subscriptions,
                        })
                    })
                    .collect()
            })
            .unwrap_or_default();
        let memory = crate::platform::memory_ffi::current_process_memory();
        json!({
            "routes": routes,
            "clients": clients,
            "bundleMode": bundle_mode,
            "loopbackUrl": loopback_url,
            "bootMs": boot_ms,
            "lastFrameMs": last_frame_ms,
            "lastViewCommitMs": last_view_commit_ms,
            "frames": frames,
            "viewCommits": view_commits,
            "caches": caches,
            "memory": memory,
            "perf": crate::platform::perf::snapshot(),
        })
        .to_string()
    }
}
