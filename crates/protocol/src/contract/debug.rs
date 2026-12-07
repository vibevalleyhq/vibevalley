#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use std::collections::BTreeMap;

use super::*;
use crate::Millis;

crate::wire_enum! {
    pub enum DebugTimelineLane {
        CoreApply => "core_apply",
        BridgeRpc => "bridge_rpc",
        OarWire => "oar_wire",
        GpuiFrame => "gpui_frame",
    }
}

crate::wire_types! {
    pub struct DebugTimelineEvent {
        pub id: i64,
        pub time: Millis,
        pub lane: DebugTimelineLane,
        pub kind: String,
        pub trace_id: Option<String>,
        pub duration_us: Option<i64>,
        pub summary: String,
        #[cfg_attr(feature = "ts-gen", ts(optional, type = "unknown"))]
        pub detail: Option<serde_json::Value>,
        pub slow: Option<bool>,
    }

    #[derive(Default)]
    pub struct DebugTimelineQuery {
        pub lane: Option<DebugTimelineLane>,
        pub after_id: Option<i64>,
        pub limit: Option<u32>,
        pub search: Option<String>,
    }

    #[derive(Default)]
    pub struct DebugTimelinePage {
        pub events: Vec<DebugTimelineEvent>,
        pub latest_id: i64,
        pub dropped: i64,
    }
}

crate::wire_enum! {
    pub enum DebugTrajectoryKind {
        IssueSession => "issue_session",
        WorkspaceChat => "workspace_chat",
        Orchestrator => "orchestrator",
    }
}

crate::wire_types! {
    pub struct DebugTrajectorySummary {
        pub id: String,
        pub kind: DebugTrajectoryKind,
        pub title: String,
        pub runtime: String,
        pub status: String,
        pub updated_at: Millis,
        pub event_count: u32,
        pub has_voyage_record: bool,
        pub has_silent_error: bool,
        pub tokens: Option<EventTokens>,
    }

    #[derive(Default)]
    pub struct DebugTrajectoryRawEntry {
        pub seq: i64,
        pub time: Millis,
        pub kind: String,
        pub frame_type: Option<String>,
        pub agent_path: Vec<String>,
        pub trace_id: Option<String>,
        pub summary: String,
        pub payload: Option<String>,
        pub original_bytes: u32,
        pub truncated: bool,
    }

    #[derive(Default)]
    pub struct DebugTrajectoryTurn {
        pub index: u32,
        pub prompt: Option<String>,
        pub started_at: Millis,
        pub ended_at: Option<Millis>,
        pub duration_ms: Option<i64>,
        pub events: Vec<SessionEvent>,
        pub raw_entries: Vec<DebugTrajectoryRawEntry>,
        pub tokens: Option<EventTokens>,
        pub silent_errors: Vec<String>,
        #[serde(default)]
        pub trace_ids: Vec<String>,
    }

    #[derive(Default)]
    pub struct DebugTrajectorySubagentNode {
        pub id: String,
        pub parent_id: Option<String>,
        pub path: String,
        pub label: String,
        pub agent_name: Option<String>,
        pub status: Option<String>,
        pub turn_count: u32,
        pub event_count: u32,
        pub raw_count: u32,
        pub started_at: Option<Millis>,
        pub ended_at: Option<Millis>,
        #[serde(default)]
        pub trace_ids: Vec<String>,
    }

    pub struct DebugTrajectoryDetail {
        pub summary: DebugTrajectorySummary,
        pub system_prompt: Option<String>,
        pub turns: Vec<DebugTrajectoryTurn>,
        pub subagent_paths: Vec<String>,
        #[serde(default)]
        pub subagent_nodes: Vec<DebugTrajectorySubagentNode>,
        pub voyage_record_count: u32,
    }

    #[derive(Default)]
    pub struct DebugTrajectoryGetRequest {
        pub id: String,
        pub kind: Option<DebugTrajectoryKind>,
    }

    #[derive(Default)]
    pub struct DebugTrajectoryExportRequest {
        pub id: String,
        pub kind: Option<DebugTrajectoryKind>,
        pub out_dir: Option<String>,
    }

    #[derive(Default)]
    pub struct DebugTrajectoryExportResult {
        pub dir: String,
        pub replay_spec_path: String,
        pub conversation_id: String,
        pub source_kind: String,
        pub entries_exported: u32,
        pub tasks_exported: u32,
        pub conversations_exported: u32,
        pub inspect_cmd: String,
        pub replay_cmd: String,
    }

    #[derive(Default)]
    pub struct DebugRuntimeSummary {
        pub id: String,
        pub name: String,
        pub installed: bool,
        pub ready: bool,
        pub version: Option<String>,
    }

    #[derive(Default)]
    pub struct DebugOverview {
        pub channel: String,
        pub version: String,
        pub loopback_url: Option<String>,
        pub home_path: String,
        pub work_root: String,
        pub db_path: String,
        pub bundle_mode: Option<String>,
        pub boot_ms: Option<i64>,
        pub active_sessions: u32,
        pub active_clients: u32,
        pub active_subscriptions: u32,
        pub latest_seq: i64,
        pub last_frame_ms: Option<f64>,
        pub runtimes: Vec<DebugRuntimeSummary>,
    }

    #[derive(Default)]
    pub struct DebugGraphClient {
        pub id: String,
        pub kind: String,
        pub label: String,
        pub watches: Vec<String>,
        pub subscriptions: Vec<String>,
    }

    pub struct DebugGraphSession {
        pub session_id: String,
        pub issue_id: Option<i64>,
        pub title: String,
        pub runtime: String,
        pub status: String,
        pub cwd: Option<String>,
        pub kind: DebugTrajectoryKind,
    }

    #[derive(Default)]
    pub struct DebugGraph {
        pub clients: Vec<DebugGraphClient>,
        pub sessions: Vec<DebugGraphSession>,
    }

    #[derive(Default)]
    pub struct DebugCacheStat {
        pub name: String,
        pub entries: u32,
        pub detail: Option<String>,
    }

    #[derive(Default)]
    pub struct DebugStateCounts {
        pub issues: u32,
        pub sessions: u32,
        pub channels: u32,
        pub agents: u32,
        pub repos: u32,
        pub notes: u32,
        pub inbox: u32,
        pub media_jobs: u32,
    }

    #[derive(Default, Eq)]
    pub struct DebugCollabClock {
        pub peer_id: String,
        pub counter: i32,
    }

    #[derive(Default, Eq)]
    pub struct DebugCollabPresence {
        pub id: String,
        pub name: String,
        pub color: Option<String>,
        pub kind: String,
        pub status: Option<String>,
        pub node_id: Option<String>,
        pub path: Option<String>,
        pub offset: Option<u32>,
        pub end_offset: Option<u32>,
        pub session_id: Option<String>,
        pub updated_at: Millis,
    }

    #[derive(Default, Eq)]
    pub struct DebugCollabNoteState {
        pub note_id: String,
        pub title: String,
        pub note_type: String,
        pub seq: i64,
        pub snapshot_bytes: u32,
        pub frontiers: String,
        #[serde(default)]
        pub frontier_ids: Vec<DebugCollabClock>,
        pub version_vector: String,
        #[serde(default)]
        pub vv_entries: Vec<DebugCollabClock>,
        pub ephemeral_ttl_ms: i64,
        pub presence_count: u32,
        #[serde(default)]
        pub presence: Vec<DebugCollabPresence>,
        pub updated_at: Millis,
    }

    #[derive(Default)]
    pub struct DebugStateCache {
        pub seq: i64,
        pub slice_seqs: BTreeMap<String, i64>,
        pub slice_watchers: BTreeMap<String, u32>,
        pub counts: DebugStateCounts,
        pub caches: Vec<DebugCacheStat>,
        #[serde(default)]
        pub collab: Vec<DebugCollabNoteState>,
    }

    #[derive(Default)]
    pub struct DebugOverrideConfig {
        pub rpc_delay_ms: u32,
        pub slice_delay_ms: u32,
        pub target_filter: Option<String>,
        pub disconnect_topic: Option<String>,
    }

    #[derive(Default)]
    pub struct DebugBundleResult {
        pub path: String,
        pub size_bytes: i64,
        pub files: Vec<String>,
        pub redacted_count: u32,
    }

    #[derive(Default, Eq)]
    pub struct DebugRouteTab {
        #[serde(default)]
        pub id: Option<u64>,
        #[serde(default)]
        pub title: Option<String>,
        #[serde(default)]
        pub kind: Option<String>,
        #[serde(default)]
        pub active: Option<bool>,
        #[serde(default)]
        pub running: Option<bool>,
        #[serde(default)]
        pub running_state: Option<String>,
    }

    #[derive(Default, Eq)]
    pub struct DebugRouteProject {
        #[serde(default)]
        pub id: Option<i64>,
        #[serde(default)]
        pub name: Option<String>,
        #[serde(default)]
        pub path: Option<String>,
        #[serde(default)]
        pub root: Option<String>,
        #[serde(default)]
        pub active: Option<bool>,
        #[serde(default)]
        pub branch: Option<String>,
        #[serde(default)]
        pub tabs: Option<Vec<DebugRouteTab>>,
    }

    #[derive(Default, Eq)]
    pub struct DebugRouteDiorama {
        pub kind: String,
        pub frames_seen: u64,
    }

    #[derive(Default, Eq)]
    pub struct DebugRouteState {
        #[serde(default)]
        pub current: Option<String>,
        #[serde(default)]
        pub loaded: Option<bool>,
        #[serde(default)]
        pub native_workspace: Option<bool>,
        #[serde(default)]
        pub panel: Option<String>,
        #[serde(default)]
        pub sidebar_visible: Option<bool>,
        #[serde(default)]
        pub inspector_open: Option<bool>,
        #[serde(default)]
        pub active_project_id: Option<i64>,
        #[serde(default)]
        pub projects: Option<Vec<DebugRouteProject>>,
        #[serde(default)]
        pub active_diorama: Option<DebugRouteDiorama>,
    }

    #[derive(Default)]
    pub struct DebugPerfStatSummary {
        #[serde(default)]
        pub count: u64,
        #[serde(default)]
        pub mean_ms: f64,
        #[serde(default)]
        pub p50_ms: f64,
        #[serde(default)]
        pub p95_ms: f64,
        #[serde(default)]
        pub p99_ms: f64,
        #[serde(default)]
        pub max_ms: f64,
        #[serde(default)]
        pub one_pct_low_fps: Option<f64>,
        #[serde(default)]
        pub hitch_pct: Option<f64>,
    }

    #[derive(Default)]
    pub struct DebugHitchOffender {
        pub seq: u64,
        pub kind: String,
        pub label: String,
        pub ms: f64,
        pub route: String,
        pub at_ms: f64,
        pub severe: bool,
    }

    #[derive(Default)]
    pub struct DebugResponsiveness {
        pub status: DebugResponsivenessStatus,
        #[serde(default)]
        pub active_route: String,
        #[serde(default)]
        pub hitch_count_50ms: u64,
        #[serde(default)]
        pub severe_freeze_count_200ms: u64,
        #[serde(default)]
        pub input_to_paint: DebugPerfStatSummary,
        #[serde(default)]
        pub heartbeat_stalls: DebugPerfStatSummary,
        #[serde(default)]
        pub slow_host_ops: DebugPerfStatSummary,
        #[serde(default)]
        pub recent_offenders: Vec<DebugHitchOffender>,
    }

    #[derive(Default)]
    pub struct DebugSnapshot {
        pub overview: DebugOverview,
        pub routes: DebugRouteState,
        pub overrides: DebugOverrideConfig,
        pub graph: DebugGraph,
        pub state_cache: DebugStateCache,
        pub recent_timeline: Vec<DebugTimelineEvent>,
        #[serde(default)]
        pub responsiveness: Option<DebugResponsiveness>,
    }
}

crate::wire_enum! {
    #[derive(Default)]
    pub enum DebugResponsivenessStatus {
        #[default]
        Healthy => "healthy",
        Degraded => "degraded",
        Stalled => "stalled",
    }
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "debug";
    types: [DebugTimelineLane,
    DebugTimelineEvent,
    DebugTimelineQuery,
    DebugTimelinePage,
    DebugTrajectoryKind,
    DebugTrajectorySummary,
    DebugTrajectoryRawEntry,
    DebugTrajectoryTurn,
    DebugTrajectorySubagentNode,
    DebugTrajectoryDetail,
    DebugTrajectoryGetRequest,
    DebugTrajectoryExportRequest,
    DebugTrajectoryExportResult,
    DebugRuntimeSummary,
    DebugOverview,
    DebugGraphClient,
    DebugGraphSession,
    DebugGraph,
    DebugCacheStat,
    DebugCollabClock,
    DebugCollabPresence,
    DebugCollabNoteState,
    DebugStateCounts,
    DebugStateCache,
    DebugOverrideConfig,
    DebugBundleResult,
    DebugRouteTab,
    DebugRouteProject,
    DebugRouteDiorama,
    DebugRouteState,
    DebugResponsivenessStatus,
    DebugPerfStatSummary,
    DebugHitchOffender,
    DebugResponsiveness,
    DebugSnapshot];
    aliases: [];
}
