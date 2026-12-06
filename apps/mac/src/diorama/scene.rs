//! Pure-Rust 2:1 isometric pixel-art Jiangnan courtyard diorama backed by `v-diorama`
//! (`PixelRenderer` deferred 2D lighting) and painted into GPUI via a double-buffered frame mailbox.

use std::collections::{BTreeSet, HashMap};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::time::{Duration, Instant};
use v_core::sync::Mutex;

use serde_json::{Value, json};
use v_diorama::pick::pick;
use v_diorama::world::is_cutaway_building;
use v_diorama::{
    CameraPreset, DecorationSync, DioramaHit, DioramaWorld, HelperTaskSync, PixelRenderer, PixelSceneInput, PlotStage, PlotTicketSync, ScreenAnchor, TimeOfDay,
    WeatherKind, YardSnapshotSync, prepare_pixel_input,
};
use vibevalley_protocol::{
    Agent, AgentRole, BoardSlice, CallState, CollabSlice, Crop, FarmFrame, GameEffect, HostSoundName, InboxSlice, Issue, IssueStage, IssueStageKind,
    IssueStatus, PhaseView, SessionView, SessionsSlice, StuckReason,
};

use super::frame::{Frame, SessionExt};
use super::phone::Phone;

const IDLE_PACE_MS: u64 = 66;
const ACTIVE_PACE_MS: u64 = 16;
pub(super) const HIBERNATE_AFTER: Duration = Duration::from_secs(5);
const ANCHOR_SYNC_INTERVAL: Duration = Duration::from_millis(250);
pub const MAX_FARM_BEDS: usize = 24;

#[derive(Debug, Clone)]
pub struct BedSlot {
    pub index: usize,
    pub issue: Option<Issue>,
    pub session: Option<SessionView>,
}

#[derive(Debug, Clone)]
pub struct HelperBinding {
    pub helper_id: String,
    pub helper_name: String,
    pub role: String,
    pub agent_id: Option<String>,
    pub session: Option<SessionView>,
    pub issue: Option<Issue>,
}

pub fn place_of_action(action: &str) -> &'static str {
    match action {
        "read_file" | "search" => "library",
        "run_command" | "mcp" => "workshop",
        "web" => "mast",
        "wait" => "bench",
        _ => "plot",
    }
}

/// Returned RGBA frame buffer that returns its backing allocation to the worker's 3-slot pool on drop.
pub struct PooledFrameBuf {
    data: Option<Vec<u8>>,
    pool: Arc<Mutex<Vec<Vec<u8>>>>,
    expected_bytes: Arc<AtomicUsize>,
}

impl PooledFrameBuf {
    pub fn bytes(&self) -> &[u8] {
        self.data.as_deref().unwrap_or(&[])
    }
}

impl Drop for PooledFrameBuf {
    fn drop(&mut self) {
        if let Some(buf) = self.data.take() {
            let needed = self.expected_bytes.load(Ordering::Relaxed);
            if buf.capacity() >= needed && (needed == 0 || buf.capacity() <= needed.saturating_mul(2)) {
                let mut guard = self.pool.lock();
                if guard.is_empty() {
                    guard.push(buf);
                }
            }
        }
    }
}

#[derive(Debug, Clone, Copy, Default)]
pub struct TelemetrySnapshot {
    pub gpu_ms: f32,
    pub readback_ms: f32,
    pub draw_calls: u32,
    pub shadow_cached: bool,
    pub width: u32,
    pub height: u32,
}

pub struct RenderedFrame {
    pub width: u32,
    pub height: u32,
    pub bgra: PooledFrameBuf,
    pub telemetry: TelemetrySnapshot,
}

struct RenderRequest {
    scene_input: PixelSceneInput,
    width: u32,
    height: u32,
}

struct RenderWorker {
    renderer: Arc<Mutex<PixelRenderer>>,
    completed: Arc<Mutex<Option<RenderedFrame>>>,
    buf_pool: Arc<Mutex<Vec<Vec<u8>>>>,
    expected_bytes: Arc<AtomicUsize>,
    busy: Arc<AtomicBool>,
    alive: Arc<AtomicBool>,
}

impl RenderWorker {
    fn new() -> Self {
        Self {
            renderer: Arc::new(Mutex::new(PixelRenderer::new())),
            completed: Arc::new(Mutex::new(None)),
            buf_pool: Arc::new(Mutex::new(Vec::with_capacity(3))),
            expected_bytes: Arc::new(AtomicUsize::new(0)),
            busy: Arc::new(AtomicBool::new(false)),
            alive: Arc::new(AtomicBool::new(true)),
        }
    }

    fn submit(&self, req: RenderRequest) -> bool {
        if self.busy.compare_exchange(false, true, Ordering::AcqRel, Ordering::Acquire).is_err() {
            return false;
        }
        let renderer = self.renderer.clone();
        let completed = self.completed.clone();
        let buf_pool = self.buf_pool.clone();
        let expected_bytes = self.expected_bytes.clone();
        let busy = self.busy.clone();
        let alive = self.alive.clone();
        v_core::rt::current_or_global_handle().spawn_blocking(move || {
            struct BusyReset(Arc<AtomicBool>);
            impl Drop for BusyReset {
                fn drop(&mut self) {
                    self.0.store(false, Ordering::Release);
                }
            }
            let _guard = BusyReset(busy);
            if !alive.load(Ordering::Acquire) {
                return;
            }
            let mut guard = renderer.lock();
            if !alive.load(Ordering::Acquire) {
                return;
            }
            if guard.should_skip_frame(&req.scene_input, req.width, req.height) {
                let _ = guard.render_bgra_if_changed(&req.scene_input, req.width, req.height, Vec::new());
                return;
            }
            let needed_bytes = (req.width as usize) * (req.height as usize) * 4;
            expected_bytes.store(needed_bytes, Ordering::Relaxed);
            let reuse_buf = {
                let mut pool = buf_pool.lock();
                let mut found = None;
                while let Some(buf) = pool.pop() {
                    if buf.capacity() >= needed_bytes && buf.capacity() <= needed_bytes.saturating_mul(2) {
                        found = Some(buf);
                        break;
                    }
                }
                found.unwrap_or_default()
            };
            if let Ok(Some((stats, bgra))) = guard.render_bgra_if_changed(&req.scene_input, req.width, req.height, reuse_buf) {
                let mut out = completed.lock();
                *out = Some(RenderedFrame {
                    width: req.width,
                    height: req.height,
                    bgra: PooledFrameBuf {
                        data: Some(bgra),
                        pool: buf_pool,
                        expected_bytes,
                    },
                    telemetry: TelemetrySnapshot {
                        gpu_ms: stats.gpu_ms,
                        readback_ms: stats.readback_ms,
                        draw_calls: stats.draw_calls,
                        shadow_cached: stats.static_shadow_cached,
                        width: req.width,
                        height: req.height,
                    },
                });
            }
        });
        true
    }

    fn release_transient_targets(&self) -> usize {
        self.completed.lock().take();
        self.buf_pool.lock().clear();
        self.expected_bytes.store(0, Ordering::Relaxed);
        self.renderer.lock().release_transient_targets()
    }

    fn estimated_target_bytes(&self) -> usize {
        self.renderer.lock().estimated_target_bytes()
    }

    fn skipped_redundant_frames(&self) -> u64 {
        self.renderer.lock().skipped_redundant_frames()
    }
}

impl Drop for RenderWorker {
    fn drop(&mut self) {
        self.alive.store(false, Ordering::Release);
    }
}

#[derive(Debug, Clone, PartialEq)]
pub enum DioramaAction {
    OpenForm(Value),
    Route(String),
    OpenTerminal { cwd: String, title: String },
    OpenPhone,
    FocusedBuilding,
    None,
}

pub struct DioramaScene {
    pub world: DioramaWorld,
    pub frame: Frame,
    pub profiles: Vec<Agent>,
    pub repo: Option<String>,
    pub bed_slots: Vec<BedSlot>,
    pub helper_bindings: Vec<HelperBinding>,
    pub phone: Phone,
    pub manual_tod: Option<TimeOfDay>,
    pub hovered: Option<DioramaHit>,
    pub anchors: Vec<ScreenAnchor>,
    pub toast: Option<(String, Instant)>,
    pub view_size: (f32, f32),
    pub last_telemetry: TelemetrySnapshot,
    last_scale_factor: f32,
    frame_gen: u64,
    latest_frame: Option<RenderedFrame>,
    last_tick: Instant,
    last_activity: Instant,
    last_camera_motion: Instant,
    last_submit: Instant,
    last_submitted_fingerprint: Option<u64>,
    last_submitted_dims: Option<(u32, u32)>,
    skipped_idle_submits: u64,
    hibernated: bool,
    inactive_since: Option<Instant>,
    last_anchors_at: Instant,
    heard_farm: Option<u64>,
    heard_board: Option<u64>,
    heard_sessions: Option<u64>,
    heard_inbox: Option<u64>,
    sounds: Vec<HostSoundName>,
    worker: Option<RenderWorker>,
}

impl DioramaScene {
    pub fn load() -> Result<Self, String> {
        let mut world = DioramaWorld::new();
        world.camera.set_preset(CameraPreset::Village, true);
        world.set_show_routes(true);
        world.set_time_of_day(wall_clock_time_of_day(), true);
        let worker = RenderWorker::new();
        let now = Instant::now();
        let mut scene = Self {
            world,
            frame: Frame::default(),
            profiles: Vec::new(),
            repo: None,
            bed_slots: Vec::new(),
            helper_bindings: Vec::new(),
            phone: Phone::default(),
            manual_tod: None,
            hovered: None,
            anchors: Vec::new(),
            toast: None,
            view_size: (960.0, 640.0),
            last_telemetry: TelemetrySnapshot::default(),
            last_scale_factor: 1.0,
            frame_gen: 0,
            latest_frame: None,
            last_tick: now,
            last_activity: now,
            last_camera_motion: now,
            last_submit: now.checked_sub(Duration::from_millis(100)).unwrap_or(now),
            last_submitted_fingerprint: None,
            last_submitted_dims: None,
            skipped_idle_submits: 0,
            hibernated: false,
            inactive_since: None,
            last_anchors_at: now.checked_sub(ANCHOR_SYNC_INTERVAL).unwrap_or(now),
            heard_farm: None,
            heard_board: None,
            heard_sessions: None,
            heard_inbox: None,
            sounds: Vec::new(),
            worker: Some(worker),
        };
        scene.sync_from_frame();
        scene.refresh_anchors(true);
        Ok(scene)
    }

    #[cfg(test)]
    pub fn new_for_test(repo: Option<String>) -> Self {
        let mut world = DioramaWorld::new();
        world.camera.set_preset(CameraPreset::Village, true);
        let now = Instant::now();
        Self {
            world,
            frame: Frame::default(),
            profiles: Vec::new(),
            repo,
            bed_slots: Vec::new(),
            helper_bindings: Vec::new(),
            phone: Phone::default(),
            manual_tod: None,
            hovered: None,
            anchors: Vec::new(),
            toast: None,
            view_size: (960.0, 640.0),
            last_telemetry: TelemetrySnapshot::default(),
            last_scale_factor: 1.0,
            frame_gen: 0,
            latest_frame: None,
            last_tick: now,
            last_activity: now,
            last_camera_motion: now,
            last_submit: now,
            last_submitted_fingerprint: None,
            last_submitted_dims: None,
            skipped_idle_submits: 0,
            hibernated: false,
            inactive_since: None,
            last_anchors_at: now,
            heard_farm: None,
            heard_board: None,
            heard_sessions: None,
            heard_inbox: None,
            sounds: Vec::new(),
            worker: None,
        }
    }

    pub fn touch(&mut self) {
        self.last_activity = Instant::now();
        self.inactive_since = None;
        if self.hibernated {
            self.hibernated = false;
        }
    }

    /// Reclaims GPU render targets, shadow maps, and CPU readback buffers when the diorama
    /// is hidden or backgrounded. Next active render recreates targets automatically.
    pub fn hibernate(&mut self) -> usize {
        self.hibernated = true;
        self.latest_frame = None;
        self.last_submitted_fingerprint = None;
        self.last_submitted_dims = None;
        self.worker.as_ref().map_or(0, RenderWorker::release_transient_targets)
    }

    /// Wakes a hibernated scene so the next tick renders a fresh frame.
    pub fn wake(&mut self) -> bool {
        self.inactive_since = None;
        if self.hibernated {
            self.hibernated = false;
            self.touch();
            true
        } else {
            false
        }
    }

    pub fn is_hibernated(&self) -> bool {
        self.hibernated
    }

    pub fn estimated_target_bytes(&self) -> usize {
        self.worker.as_ref().map_or(0, RenderWorker::estimated_target_bytes)
    }

    pub fn skipped_redundant_frames(&self) -> u64 {
        self.worker.as_ref().map_or(0, RenderWorker::skipped_redundant_frames)
    }

    pub fn drain_sounds(&mut self) -> impl Iterator<Item = HostSoundName> + '_ {
        self.sounds.drain(..)
    }

    pub fn show_toast(&mut self, msg: impl Into<String>) {
        self.toast = Some((msg.into(), Instant::now() + Duration::from_secs(3)));
    }

    pub fn active_toast(&mut self) -> Option<&str> {
        if let Some((_, until)) = &self.toast
            && Instant::now() >= *until
        {
            self.toast = None;
        }
        self.toast.as_ref().map(|(m, _)| m.as_str())
    }

    pub fn set_time_of_day(&mut self, tod: TimeOfDay, snap: bool) {
        self.manual_tod = Some(tod);
        self.world.set_time_of_day(tod, snap);
        self.touch();
    }

    pub fn toggle_timelapse(&mut self) -> bool {
        let on = self.world.toggle_timelapse();
        self.sounds.push(HostSoundName::Tap);
        self.touch();
        on
    }

    pub fn cycle_weather(&mut self) -> WeatherKind {
        let next = self.world.cycle_weather();
        self.sounds.push(match next {
            WeatherKind::Rain => HostSoundName::Water,
            WeatherKind::Blossom | WeatherKind::Clear => HostSoundName::Tap,
        });
        self.touch();
        next
    }

    /// Smoothly glides the camera target to normalized `[0..1, 0..1]` island coordinates clicked on the minimap.
    pub fn pan_to_minimap(&mut self, norm_u: f32, norm_v: f32) {
        let wx = norm_u.clamp(0.0, 1.0) * 15.0 - 7.5;
        let wz = norm_v.clamp(0.0, 1.0) * 12.0 - 6.5;
        self.world.smooth_pan_camera_to(wx, wz);
        self.touch();
        self.refresh_anchors(true);
    }

    /// Returns normalized `[0..1, 0..1]` island coordinates of the current camera focus for the live minimap viewport box.
    pub fn minimap_camera_norm(&self) -> (f32, f32) {
        let target = self.world.camera.view_params(1.0).target;
        let nx = ((target.x + 7.5) / 15.0).clamp(0.04, 0.96);
        let ny = ((target.z + 6.5) / 12.0).clamp(0.04, 0.96);
        (nx, ny)
    }

    pub fn set_camera_preset(&mut self, preset: CameraPreset) {
        self.world.camera.clear_focus();
        self.world.camera.set_preset(preset, false);
        self.world.camera.reset_offsets();
        self.world.set_roof_cutaway(false);
        self.touch();
        self.refresh_anchors(true);
    }

    pub fn reset_camera(&mut self) {
        self.set_camera_preset(CameraPreset::Village);
    }

    pub fn toggle_cutaway(&mut self) -> bool {
        let open = self.world.toggle_roof_cutaway();
        self.sounds.push(if open { HostSoundName::Open } else { HostSoundName::Close });
        self.touch();
        self.refresh_anchors(true);
        open
    }

    pub fn exit_focus(&mut self) -> bool {
        if self.world.focused_building.is_none() && !self.world.camera.is_focused() {
            return false;
        }
        self.world.focused_building = None;
        self.world.camera.clear_focus();
        self.world.set_roof_cutaway(false);
        self.sounds.push(HostSoundName::Close);
        self.touch();
        self.refresh_anchors(true);
        true
    }

    pub fn apply_frame(&mut self, frame: Frame) {
        self.diff_farm_sounds(frame.seq, frame.effects());
        self.diff_board_sounds(frame.seq, frame.issues());
        self.diff_session_sounds(frame.seq, frame.sessions());
        self.diff_inbox_sounds(frame.seq, frame.call());
        self.frame = frame;
        self.sync_from_frame();
        self.touch();
    }

    pub fn apply_farm(&mut self, farm: Arc<FarmFrame>) {
        self.diff_farm_sounds(farm.seq.max(0) as u64, &farm.effects);
        self.frame.apply_farm(farm);
        self.sync_from_frame();
        self.touch();
    }

    pub fn apply_board(&mut self, board: Arc<BoardSlice>) {
        self.diff_board_sounds(board.seq.max(0) as u64, &board.issues);
        self.frame.apply_board(board);
        self.sync_from_frame();
        self.touch();
    }

    pub fn apply_sessions(&mut self, sessions: Arc<SessionsSlice>) {
        self.diff_session_sounds(sessions.seq.max(0) as u64, &sessions.sessions);
        self.frame.apply_sessions(sessions);
        self.sync_from_frame();
        self.touch();
    }

    pub fn apply_inbox(&mut self, inbox: Arc<InboxSlice>) {
        self.diff_inbox_sounds(inbox.seq.max(0) as u64, inbox.call);
        self.frame.apply_inbox(inbox);
    }

    pub fn apply_collab(&mut self, collab: Arc<CollabSlice>) {
        self.frame.apply_collab(collab);
    }

    pub fn set_profiles(&mut self, agents: Vec<Agent>) {
        self.profiles = agents;
        self.sync_from_frame();
        self.touch();
    }

    fn diff_farm_sounds(&mut self, seq: u64, effects: &[GameEffect]) {
        if self.heard_farm != Some(seq) {
            for effect in effects {
                match effect {
                    GameEffect::Reward(_) => self.sounds.push(HostSoundName::Coin),
                    GameEffect::LevelUp(_) => self.sounds.push(HostSoundName::LevelUp),
                    GameEffect::Achievement(_) => self.sounds.push(HostSoundName::Achievement),
                    GameEffect::Penalty(_) => {}
                }
            }
            self.heard_farm = Some(seq);
        }
    }

    fn diff_board_sounds(&mut self, seq: u64, issues: &[Issue]) {
        if self.heard_board != Some(seq) {
            if self.heard_board.is_some() {
                for issue in issues {
                    let Some(was) = self.frame.issues().iter().find(|i| i.id == issue.id).map(|i| &i.stage) else {
                        continue;
                    };
                    let now = &issue.stage;
                    if now.state == IssueStageKind::Reviewing && was.state != now.state {
                        self.sounds.push(HostSoundName::Ripe);
                    }
                    if now.state == IssueStageKind::Stuck
                        && matches!(now.stuck, Some(StuckReason::Failed | StuckReason::Conflict))
                        && (was.state != now.state || was.stuck != now.stuck)
                    {
                        self.sounds.push(HostSoundName::Bug);
                    }
                }
            }
            self.heard_board = Some(seq);
        }
    }

    fn diff_session_sounds(&mut self, seq: u64, sessions: &[SessionView]) {
        if self.heard_sessions != Some(seq) {
            if self.heard_sessions.is_some() {
                for session in sessions {
                    if !self.frame.sessions().iter().any(|s| s.id == session.id) {
                        self.sounds.push(HostSoundName::Arrive);
                    }
                }
            }
            self.heard_sessions = Some(seq);
        }
    }

    fn diff_inbox_sounds(&mut self, seq: u64, call: CallState) {
        if self.heard_inbox != Some(seq) {
            if self.heard_inbox.is_some() && self.frame.call() != call {
                if call == CallState::Live {
                    self.sounds.push(HostSoundName::VoiceOn);
                } else if call == CallState::Idle && matches!(self.frame.call(), CallState::Live | CallState::Ending) {
                    self.sounds.push(HostSoundName::VoiceOff);
                }
            }
            self.heard_inbox = Some(seq);
        }
    }

    fn is_active_issue(issue: &Issue) -> bool {
        matches!(issue.status, IssueStatus::InProgress | IssueStatus::InReview)
            || matches!(
                issue.stage.state,
                IssueStageKind::Working | IssueStageKind::Asking | IssueStageKind::Reviewing | IssueStageKind::Stuck | IssueStageKind::Queued
            )
    }

    pub fn sync_from_frame(&mut self) {
        let worker_sessions: Vec<&SessionView> = self
            .frame
            .sessions()
            .iter()
            .filter(|s| s.is_worker() && self.repo.as_deref().is_none_or(|r| s.repo_name() == Some(r)) && !matches!(s.phase, PhaseView::Closed(_)))
            .collect();

        let mut session_by_issue: HashMap<&str, &SessionView> = HashMap::new();
        for s in &worker_sessions {
            if let Some(iid) = vibevalley_protocol::session_issue_id(self.frame.issues(), &s.id)
                && session_by_issue.get(iid).is_none_or(|prev| s.hired_at >= prev.hired_at)
            {
                session_by_issue.insert(iid, *s);
            }
        }

        let mut entries: Vec<(Option<Issue>, Option<SessionView>)> = Vec::new();
        let mut seen_issues: BTreeSet<String> = BTreeSet::new();

        for issue in self.frame.issues() {
            if !self.repo.as_deref().is_none_or(|r| issue.repo.as_deref() == Some(r)) || !Self::is_active_issue(issue) {
                continue;
            }
            let session = session_by_issue.get(issue.id.as_str()).copied().cloned();
            seen_issues.insert(issue.id.clone());
            entries.push((Some(issue.clone()), session));
        }

        for s in &worker_sessions {
            if let Some(iid) = vibevalley_protocol::session_issue_id(self.frame.issues(), &s.id) {
                if seen_issues.contains(iid) {
                    continue;
                }
                seen_issues.insert(iid.to_string());
                let issue = self.frame.issues().iter().find(|i| i.id == iid).cloned();
                entries.push((issue, Some((*s).clone())));
            } else {
                entries.push((None, Some((*s).clone())));
            }
        }

        let mut occupied: Vec<Option<(Option<Issue>, Option<SessionView>)>> = vec![None; MAX_FARM_BEDS];
        let mut overflow = Vec::new();
        let mut max_used_plus_one = 0usize;

        for entry in entries {
            let preferred = entry.1.as_ref().map(|s| self.frame.station_of(s)).unwrap_or(-1);
            if (0..MAX_FARM_BEDS as i32).contains(&preferred) && occupied[preferred as usize].is_none() {
                let idx = preferred as usize;
                occupied[idx] = Some(entry);
                max_used_plus_one = max_used_plus_one.max(idx + 1);
            } else {
                overflow.push(entry);
            }
        }

        for entry in overflow {
            let Some(free_idx) = occupied.iter().position(Option::is_none) else {
                break;
            };
            occupied[free_idx] = Some(entry);
            max_used_plus_one = max_used_plus_one.max(free_idx + 1);
        }

        let total_beds = max_used_plus_one.next_multiple_of(3).clamp(9, MAX_FARM_BEDS);
        let grid = DioramaWorld::village_plot_grid(total_beds);

        let mut plots = Vec::with_capacity(total_beds);
        let mut bed_slots = Vec::with_capacity(total_beds);

        for (idx, (pos, size)) in grid.into_iter().enumerate() {
            let (issue, session) = occupied[idx].take().unwrap_or((None, None));
            if issue.is_some() || session.is_some() {
                let crop = session.as_ref().and_then(|s| self.frame.plot_of(s)).map(|p| p.crop);
                let stage = issue
                    .as_ref()
                    .map(|i| map_issue_to_plot_stage(&i.stage, crop))
                    .unwrap_or_else(|| map_crop_fallback(crop));
                let title = issue
                    .as_ref()
                    .map(|i| format!("#{} {}", i.number, i.title))
                    .or_else(|| session.as_ref().map(|s| s.name.clone()))
                    .unwrap_or_else(|| format!("{} 号地块", idx + 1));
                plots.push(PlotTicketSync {
                    index: idx,
                    stage,
                    title,
                    locked: Some(false),
                    pos: Some(pos),
                    size: Some(size),
                });
            } else {
                plots.push(PlotTicketSync {
                    index: idx,
                    stage: PlotStage::Empty,
                    title: format!("{} 号地块", idx + 1),
                    locked: Some(false),
                    pos: Some(pos),
                    size: Some(size),
                });
            }
            bed_slots.push(BedSlot { index: idx, issue, session });
        }
        self.bed_slots = bed_slots;

        let worker_helper_ids: [&str; 5] = ["architect", "coder", "reviewer", "tester", "designer"];
        let mut assigned_slots: Vec<Option<usize>> = vec![None; worker_helper_ids.len()];
        let mut used_bed_indices: BTreeSet<usize> = BTreeSet::new();

        let slot_agent_id = |slot: &BedSlot| -> Option<String> {
            slot.session
                .as_ref()
                .and_then(|s| s.profile.clone())
                .or_else(|| slot.issue.as_ref().and_then(|i| i.assignments.last().map(|a| a.agent.clone())))
        };

        for (h_idx, helper_id) in worker_helper_ids.iter().enumerate() {
            if let Some(slot) = self
                .bed_slots
                .iter()
                .find(|slot| (slot.issue.is_some() || slot.session.is_some()) && slot_agent_id(slot).as_deref() == Some(*helper_id))
            {
                assigned_slots[h_idx] = Some(slot.index);
                used_bed_indices.insert(slot.index);
            }
        }

        for (h_idx, assigned) in assigned_slots.iter_mut().enumerate() {
            if assigned.is_some() {
                continue;
            }
            if let Some(slot) = self
                .bed_slots
                .iter()
                .find(|slot| (slot.issue.is_some() || slot.session.is_some()) && !used_bed_indices.contains(&slot.index))
            {
                *assigned = Some(slot.index);
                used_bed_indices.insert(slot.index);
            } else {
                let _ = h_idx;
            }
        }

        let mut helpers = Vec::with_capacity(6);
        let mut helper_bindings = Vec::with_capacity(6);

        for (slot_idx, helper_id) in worker_helper_ids.iter().enumerate() {
            let bound_slot = assigned_slots[slot_idx].and_then(|idx| self.bed_slots.get(idx));
            let session = bound_slot.and_then(|s| s.session.clone());
            let issue = bound_slot.and_then(|s| s.issue.clone());
            let matched_agent_id = bound_slot.and_then(slot_agent_id);
            let profile = matched_agent_id
                .as_deref()
                .and_then(|aid| self.profiles.iter().find(|a| a.id == aid))
                .or_else(|| self.profiles.iter().find(|a| a.id == *helper_id));
            let world_helper = self.world.helpers.iter().find(|h| h.id == *helper_id);

            let helper_name = profile
                .map(|a| a.name.clone())
                .or_else(|| session.as_ref().map(|s| s.name.clone()))
                .or_else(|| world_helper.map(|h| h.name.clone()))
                .unwrap_or_else(|| (*helper_id).to_string());
            let role = profile
                .map(|a| a.duty.clone())
                .filter(|d| !d.is_empty())
                .or_else(|| world_helper.map(|h| h.role.clone()))
                .unwrap_or_else(|| "帮工".into());
            let agent_id = matched_agent_id
                .or_else(|| profile.map(|a| a.id.clone()))
                .or_else(|| Some((*helper_id).to_string()));
            let home_plot = bound_slot
                .map(|s| s.index)
                .unwrap_or_else(|| world_helper.map(|h| h.home_plot % total_beds).unwrap_or(slot_idx % total_beds));
            let default_spot = match session.as_ref().and_then(|s| s.doing()).map(place_of_action) {
                Some("library") => "skills".to_string(),
                Some("workshop") => "runtimes".to_string(),
                Some("mast") => "log".to_string(),
                Some("bench") => "manager".to_string(),
                Some(_) => "taskBoard".to_string(),
                None => world_helper.map(|h| h.default_spot.clone()).unwrap_or_else(|| "taskBoard".into()),
            };

            helpers.push(HelperTaskSync {
                id: (*helper_id).into(),
                home_plot: Some(home_plot),
                default_spot: Some(default_spot),
                name: Some(helper_name.clone()),
                role: Some(role.clone()),
            });
            helper_bindings.push(HelperBinding {
                helper_id: (*helper_id).into(),
                helper_name,
                role,
                agent_id,
                session,
                issue,
            });
        }

        let orc_profile = self.profiles.iter().find(|a| a.id == "orchestrator" || a.role == AgentRole::Orchestrator);
        let orc_world = self.world.helpers.iter().find(|h| h.id == "orchestrator");
        let orc_name = orc_profile
            .map(|a| a.name.clone())
            .or_else(|| orc_world.map(|h| h.name.clone()))
            .unwrap_or_else(|| "主助手".into());
        let orc_role = orc_world.map(|h| h.role.clone()).unwrap_or_else(|| "主助手".into());
        let orc_home = orc_world.map(|h| h.home_plot % total_beds).unwrap_or(3 % total_beds);
        helpers.push(HelperTaskSync {
            id: "orchestrator".into(),
            home_plot: Some(orc_home),
            default_spot: Some("manager".into()),
            name: Some(orc_name.clone()),
            role: Some(orc_role.clone()),
        });
        helper_bindings.push(HelperBinding {
            helper_id: "orchestrator".into(),
            helper_name: orc_name,
            role: orc_role,
            agent_id: orc_profile.map(|a| a.id.clone()).or_else(|| Some("orchestrator".into())),
            session: None,
            issue: None,
        });
        self.helper_bindings = helper_bindings;

        let decorations = self
            .frame
            .view()
            .decorations
            .iter()
            .map(|d| DecorationSync {
                id: d.id.clone(),
                asset: d.asset.clone(),
                x: d.x.0 as f32,
                z: d.z.0 as f32,
                yaw_deg: d.yaw_deg.0 as f32,
                scale: d.scale.0 as f32,
            })
            .collect();

        self.world.apply_domain_sync(YardSnapshotSync {
            plots,
            helpers,
            decorations,
            time_of_day: self.manual_tod.or_else(|| Some(wall_clock_time_of_day())),
        });
    }

    pub fn tick_and_submit(&mut self, view_w: f32, view_h: f32, scale_factor: f32, active: bool, animate: bool) {
        let now = Instant::now();
        if active {
            self.wake();
        } else if !self.changed_since_submit() && self.world.is_static_settled() {
            let since = *self.inactive_since.get_or_insert(now);
            if !self.hibernated && self.latest_frame.is_some() && now.duration_since(since) >= HIBERNATE_AFTER {
                self.hibernate();
            }
            if self.hibernated {
                self.last_tick = now;
                return;
            }
        } else {
            self.inactive_since = None;
            if self.hibernated {
                self.hibernated = false;
            }
        }

        let size = (view_w.max(1.0), view_h.max(1.0));
        let scale = scale_factor.clamp(1.0, 2.0);
        let resized = self.view_size != size;
        if resized || (self.last_scale_factor - scale).abs() > 0.01 || self.world.camera.is_moving() {
            self.last_camera_motion = now;
        }
        self.view_size = size;
        self.last_scale_factor = scale;
        let dt = now.duration_since(self.last_tick).as_secs_f32();
        self.last_tick = now;

        self.phone.tick(now);
        let stepped = if animate {
            self.world.step_if_active(dt)
        } else {
            self.world.settle_all();
            false
        };
        if resized || stepped || self.changed_since_submit() {
            self.refresh_anchors(resized);
        }

        let Some(worker) = &self.worker else { return };

        if let Some(done) = worker.completed.lock().take() {
            self.last_telemetry = done.telemetry;
            self.latest_frame = Some(done);
            self.frame_gen = self.frame_gen.wrapping_add(1).max(1);
        }

        if !active && self.latest_frame.is_some() && !self.changed_since_submit() && self.world.is_static_settled() {
            return;
        }

        let is_active_motion = self.is_active_motion();
        let pace = Duration::from_millis(if is_active_motion { ACTIVE_PACE_MS } else { IDLE_PACE_MS });
        if self.latest_frame.is_some() && now.duration_since(self.last_submit) < pace {
            return;
        }
        if worker.busy.load(Ordering::Acquire) {
            return;
        }

        // Keep crisp full-retina nearest-neighbor target constant across camera motion so
        // GPUI's Metal dynamic texture is updated in-place without resize destroy/recreate flashes.
        let (rw, rh) = align_render_dims(view_w, view_h, scale, true);
        if self.latest_frame.is_some() && !self.changed_since_submit() && self.world.is_static_settled() && self.last_submitted_dims == Some((rw, rh)) {
            self.skipped_idle_submits = self.skipped_idle_submits.saturating_add(1);
            return;
        }

        let aspect = self.view_size.0 / self.view_size.1.max(1.0);
        let scene_input = prepare_pixel_input(&self.world, aspect);
        let fp = scene_input.frame_fingerprint(rw, rh);
        if self.latest_frame.is_some() && self.last_submitted_fingerprint == Some(fp) {
            self.skipped_idle_submits = self.skipped_idle_submits.saturating_add(1);
            return;
        }

        // Zero-blank cold open: render the very first frame synchronously (~10ms) so opening
        // `/farm` never flashes an empty background while the worker thread warms up.
        if self.latest_frame.is_none() && !worker.busy.load(Ordering::Acquire) {
            let mut guard = worker.renderer.lock();
            if let Ok(Some((stats, bgra))) = guard.render_bgra_if_changed(&scene_input, rw, rh, Vec::new()) {
                let needed_bytes = (rw as usize) * (rh as usize) * 4;
                worker.expected_bytes.store(needed_bytes, Ordering::Relaxed);
                let telemetry = TelemetrySnapshot {
                    gpu_ms: stats.gpu_ms,
                    readback_ms: stats.readback_ms,
                    draw_calls: stats.draw_calls,
                    shadow_cached: stats.static_shadow_cached,
                    width: rw,
                    height: rh,
                };
                self.last_telemetry = telemetry;
                self.latest_frame = Some(RenderedFrame {
                    width: rw,
                    height: rh,
                    bgra: PooledFrameBuf {
                        data: Some(bgra),
                        pool: worker.buf_pool.clone(),
                        expected_bytes: worker.expected_bytes.clone(),
                    },
                    telemetry,
                });
                self.frame_gen = self.frame_gen.wrapping_add(1).max(1);
                self.last_submit = now;
                self.last_submitted_fingerprint = Some(fp);
                self.last_submitted_dims = Some((rw, rh));
                return;
            }
        }

        if worker.submit(RenderRequest {
            scene_input,
            width: rw,
            height: rh,
        }) {
            self.last_submit = now;
            self.last_submitted_fingerprint = Some(fp);
            self.last_submitted_dims = Some((rw, rh));
        }
    }

    pub fn has_pending_worker_frame(&self) -> bool {
        self.worker
            .as_ref()
            .is_some_and(|w| w.busy.load(Ordering::Acquire) || w.completed.lock().is_some())
    }

    pub fn is_active_motion(&self) -> bool {
        !self.hibernated && (self.latest_frame.is_none() || self.world.has_active_motion() || self.changed_since_submit())
    }

    pub fn changed_since_submit(&self) -> bool {
        self.last_activity > self.last_submit || self.last_camera_motion > self.last_submit
    }

    fn needs_settled_res_upgrade(&self, animate: bool) -> bool {
        if !animate || self.latest_frame.is_none() {
            return false;
        }
        let settled_dims = align_render_dims(self.view_size.0, self.view_size.1, self.last_scale_factor, true);
        self.last_submitted_dims != Some(settled_dims)
    }

    /// Returns `true` only when the view must schedule another 66ms pump tick.
    ///
    /// Returns `false` on settled static scenes and hibernated views so idle power/GPU
    /// usage drops to zero.
    pub fn needs_pump(&self, animate: bool) -> bool {
        if self.hibernated {
            return false;
        }
        self.latest_frame.is_none()
            || self.changed_since_submit()
            || self
                .worker
                .as_ref()
                .is_some_and(|w| w.busy.load(Ordering::Acquire) || w.completed.lock().is_some())
            || (animate && (self.world.has_active_motion() || self.phone.ringing.is_some()))
            || self.needs_settled_res_upgrade(animate)
    }

    pub fn latest_bgra(&self) -> Option<(u32, u32, u64, &[u8])> {
        self.latest_frame.as_ref().map(|f| (f.width, f.height, self.frame_gen, f.bgra.bytes()))
    }

    pub fn hover_at(&mut self, nx: f32, ny: f32) -> bool {
        let aspect = self.view_size.0 / self.view_size.1.max(1.0);
        let hit = pick(&self.world, nx.clamp(0.0, 1.0), ny.clamp(0.0, 1.0), aspect);
        let next = match hit {
            DioramaHit::Ground => None,
            other => Some(other),
        };
        let changed = self.hovered != next;
        let building_changed = !matches!(
            (&self.hovered, &next),
            (Some(DioramaHit::Building { id: a, .. }), Some(DioramaHit::Building { id: b, .. })) if a == b
        ) && (matches!(self.hovered, Some(DioramaHit::Building { .. })) || matches!(next, Some(DioramaHit::Building { .. })));
        self.world.hovered = next.clone();
        self.hovered = next;
        if changed {
            self.touch();
        }
        if building_changed {
            self.refresh_anchors(true);
        }
        changed
    }

    pub fn pan(&mut self, dx: f32, dy: f32) {
        self.world.camera.pan(dx, dy);
        self.touch();
        self.refresh_anchors(true);
    }

    pub fn zoom_at(&mut self, delta: f32, nx: f32, ny: f32) {
        let aspect = self.view_size.0 / self.view_size.1.max(1.0);
        self.world.camera.zoom_at(delta, nx.clamp(0.0, 1.0), ny.clamp(0.0, 1.0), aspect);
        self.touch();
        self.refresh_anchors(true);
    }

    pub fn click_at(&mut self, nx: f32, ny: f32, secondary: bool) -> DioramaAction {
        let aspect = self.view_size.0 / self.view_size.1.max(1.0);
        let hit = pick(&self.world, nx.clamp(0.0, 1.0), ny.clamp(0.0, 1.0), aspect);
        self.world.selected = Some(hit.clone());
        self.touch();
        match hit {
            DioramaHit::Plot { index, stage, .. } => self.handle_plot_click(index, stage, secondary),
            DioramaHit::Building { id, opens, .. } => {
                if secondary {
                    return DioramaAction::None;
                }
                let asset = self.world.buildings.iter().find(|b| b.id == id).map(|b| b.asset.as_str()).unwrap_or("");
                if is_cutaway_building(asset) && self.world.focus_building_interior(&id) {
                    self.sounds.push(HostSoundName::Open);
                    self.refresh_anchors(true);
                    return DioramaAction::FocusedBuilding;
                }
                self.dispatch_building_opens(&opens)
            }
            DioramaHit::Helper { id, name, .. } => self.handle_helper_click(&id, name, secondary),
            DioramaHit::Prop { id, label, .. } => {
                if !secondary {
                    self.world.trigger_prop_fx(&id);
                    let (sound, msg) = match id.as_str() {
                        "calico_cat" => (HostSoundName::Tap, "三花猫舒服地打起了呼噜 ~"),
                        "farm_well" => (HostSoundName::Water, "打起一桶清凉井水，水花四溅"),
                        "canal_boat" => (HostSoundName::Water, "乌篷船在运河上荡起阵阵涟漪"),
                        "waterwheel" => (HostSoundName::Water, "运河水车吱呀转动，激起清凉水雾"),
                        "waterside_pavilion" => (HostSoundName::Tap, "临水凉亭清风拂面，落樱缤纷"),
                        _ => (HostSoundName::Tap, label.as_str()),
                    };
                    self.sounds.push(sound);
                    self.show_toast(msg);
                }
                DioramaAction::None
            }
            DioramaHit::Ground => {
                self.world.selected = None;
                DioramaAction::None
            }
        }
    }

    pub fn activate_anchor(&mut self, anchor: &ScreenAnchor) -> DioramaAction {
        if let Some(plot_index) = anchor.plot_index {
            let stage = self.world.plots.get(plot_index).map(|p| p.stage).unwrap_or(PlotStage::Empty);
            self.handle_plot_click(plot_index, stage, false)
        } else if anchor.kind == "building" {
            if let Some((id, opens, asset)) = self
                .world
                .buildings
                .iter()
                .find(|b| b.id == anchor.id)
                .map(|b| (b.id.clone(), b.opens.clone(), b.asset.clone()))
            {
                if is_cutaway_building(&asset) && self.world.focus_building_interior(&id) {
                    self.sounds.push(HostSoundName::Open);
                    self.refresh_anchors(true);
                    return DioramaAction::FocusedBuilding;
                }
                return self.dispatch_building_opens(&opens);
            }
            DioramaAction::None
        } else {
            DioramaAction::None
        }
    }

    pub fn dispatch_building_opens(&mut self, opens: &str) -> DioramaAction {
        self.sounds.push(HostSoundName::Open);
        match opens {
            "chat" => DioramaAction::OpenPhone,
            "panel:log" => DioramaAction::Route("/runs".into()),
            "panel:warehouse" => DioramaAction::Route("/issues".into()),
            "panel:achievements" | "panel:graphs" => DioramaAction::Route("/agents".into()),
            "panel:shop" => DioramaAction::OpenForm(json!({ "kind": "shop", "repo": self.repo })),
            route if route.starts_with('/') => DioramaAction::Route(route.to_string()),
            other => DioramaAction::Route(other.to_string()),
        }
    }

    pub fn handle_helper_click(&mut self, id: &str, name: String, secondary: bool) -> DioramaAction {
        if secondary {
            return DioramaAction::None;
        }
        self.world.trigger_helper_fx(id);
        self.sounds.push(HostSoundName::Tap);
        let (display_name, payload) = {
            let binding = self.helper_bindings.iter().find(|b| b.helper_id == id);
            let display_name = binding.map(|b| b.helper_name.clone()).filter(|s| !s.is_empty()).unwrap_or(name);
            let role = binding.map(|b| b.role.as_str()).unwrap_or("");
            let agent_id = binding.and_then(|b| b.agent_id.as_deref());
            let session_id = binding.and_then(|b| b.session.as_ref().map(|s| s.id.as_str()));
            let issue_id = binding.and_then(|b| b.issue.as_ref().map(|i| i.id.as_str()));
            let payload = json!({
                "kind": "helper",
                "repo": self.repo,
                "helperId": id,
                "helperName": display_name,
                "helperRole": role,
                "agentId": agent_id,
                "session": session_id,
                "issue": issue_id,
            });
            (display_name, payload)
        };
        self.show_toast(display_name);
        DioramaAction::OpenForm(payload)
    }

    fn handle_plot_click(&mut self, index: usize, stage: PlotStage, secondary: bool) -> DioramaAction {
        let slot = self.bed_slots.iter().find(|s| s.index == index).cloned();

        if secondary {
            if let Some(slot) = slot
                && let Some(s) = slot.session
                && let Some(cwd) = s.cwd
            {
                let title = slot.issue.map(|i| format!("#{}", i.number)).unwrap_or_else(|| s.name);
                return DioramaAction::OpenTerminal { cwd, title };
            }
            return DioramaAction::None;
        }

        self.world.trigger_plot_fx(index, stage);

        if let Some(slot) = slot
            && (slot.issue.is_some() || slot.session.is_some())
        {
            let is_reviewing = stage == PlotStage::Reviewing
                || slot
                    .issue
                    .as_ref()
                    .is_some_and(|i| i.status == IssueStatus::InReview || i.stage.state == IssueStageKind::Reviewing);
            if is_reviewing && let Some(issue) = &slot.issue {
                self.sounds.push(HostSoundName::Harvest);
                return DioramaAction::Route(format!("/issues/{}", issue.id));
            }
            let kind = if stage == PlotStage::Asking { "water" } else { "inspect" };
            self.sounds.push(if stage == PlotStage::Asking {
                HostSoundName::Water
            } else {
                HostSoundName::Open
            });
            return DioramaAction::OpenForm(json!({
                "kind": kind,
                "repo": self.repo,
                "station": index,
                "session": slot.session.as_ref().map(|s| s.id.as_str()),
                "issue": slot.issue.as_ref().map(|i| i.id.as_str()),
            }));
        }

        if index < self.world.plots.len() {
            self.sounds.push(HostSoundName::Plant);
            return DioramaAction::OpenForm(json!({
                "kind": "sow",
                "station": index,
                "repo": self.repo,
            }));
        }

        DioramaAction::None
    }

    fn refresh_anchors(&mut self, force: bool) {
        let now = Instant::now();
        if !force && now.duration_since(self.last_anchors_at) < ANCHOR_SYNC_INTERVAL {
            return;
        }
        self.last_anchors_at = now;
        let aspect = self.view_size.0 / self.view_size.1.max(1.0);
        self.anchors = self.world.project_screen_anchors(aspect);
    }

    pub fn debug_state(&self) -> Value {
        json!({
            "renderer": "diorama-pixel",
            "timeOfDay": format!("{:?}", self.world.time_of_day),
            "todBlend": self.world.tod_blend,
            "timelapse": self.world.timelapse,
            "weather": self.world.weather.key(),
            "weatherBlend": self.world.weather_blend,
            "focusedBuilding": self.world.focused_building,
            "roofCutaway": self.world.roof_cutaway_open(),
            "plots": self.world.plots.len(),
            "helpers": self.world.helpers.len(),
            "hibernated": self.hibernated,
            "staticSettled": self.world.is_static_settled(),
            "skippedIdleSubmits": self.skipped_idle_submits,
            "skippedRedundantFrames": self.skipped_redundant_frames(),
            "targetBytes": self.estimated_target_bytes(),
            "telemetry": {
                "gpuMs": self.last_telemetry.gpu_ms,
                "readbackMs": self.last_telemetry.readback_ms,
                "drawCalls": self.last_telemetry.draw_calls,
                "shadowCached": self.last_telemetry.shadow_cached,
                "width": self.last_telemetry.width,
                "height": self.last_telemetry.height,
            },
        })
    }
}

pub fn wall_clock_time_of_day() -> TimeOfDay {
    let hour = u32::try_from(jiff::ZonedDateTime::now().hour()).unwrap_or(12);
    match hour {
        5..=8 => TimeOfDay::Dawn,
        9..=16 => TimeOfDay::Noon,
        17..=19 => TimeOfDay::Dusk,
        _ => TimeOfDay::Night,
    }
}

fn align_render_dims(view_w: f32, view_h: f32, scale_factor: f32, settled: bool) -> (u32, u32) {
    let (max_w, max_h) = if settled { (2048, 1312) } else { (1280, 832) };
    let scale = scale_factor.clamp(1.0, 2.0);
    let rw = view_w.max(128.0) * scale;
    let rh = view_h.max(96.0) * scale;
    let cap = (max_w as f32 / rw).min(max_h as f32 / rh).min(1.0);
    let w = ((rw * cap).round() as u32 & !1).clamp(128, max_w);
    let h = ((rh * cap).round() as u32 & !1).clamp(96, max_h);
    (w, h)
}

pub fn map_issue_to_plot_stage(stage: &IssueStage, crop: Option<Crop>) -> PlotStage {
    match stage.state {
        IssueStageKind::Draft | IssueStageKind::Queued => PlotStage::Seeded,
        IssueStageKind::Working => map_crop_fallback(crop),
        IssueStageKind::Asking => PlotStage::Asking,
        IssueStageKind::Reviewing => PlotStage::Reviewing,
        IssueStageKind::Stuck => match stage.stuck {
            Some(StuckReason::Conflict) => PlotStage::Conflict,
            Some(StuckReason::Failed) | None => PlotStage::Failed,
            Some(StuckReason::Quiet) => PlotStage::Asking,
            Some(StuckReason::Interrupted) => PlotStage::Weeds,
        },
        IssueStageKind::Done | IssueStageKind::Canceled => match crop {
            Some(Crop::Wheat) => PlotStage::Reviewing,
            Some(Crop::Carrot) => PlotStage::Failed,
            _ => PlotStage::Empty,
        },
    }
}

fn map_crop_fallback(crop: Option<Crop>) -> PlotStage {
    match crop {
        Some(Crop::Seeded) => PlotStage::Seeded,
        Some(Crop::Sprout) => PlotStage::Sprout,
        Some(Crop::Leafy) | None => PlotStage::Leafy,
        Some(Crop::Flowering) => PlotStage::Flowering,
        Some(Crop::Wheat) => PlotStage::Reviewing,
        Some(Crop::Carrot) => PlotStage::Failed,
        Some(Crop::Dry) => PlotStage::Asking,
        Some(Crop::Withered) => PlotStage::Conflict,
        Some(Crop::Weeds) => PlotStage::Weeds,
        Some(Crop::Empty | Crop::Harvested | Crop::Locked) => PlotStage::Empty,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn stage(kind: IssueStageKind, stuck: Option<StuckReason>) -> IssueStage {
        IssueStage {
            state: kind,
            since: None,
            stuck,
            lead: None,
            acts: vec![],
            prompt: None,
        }
    }

    #[test]
    fn issue_stage_mapping_covers_all_states_deterministically() {
        assert_eq!(map_issue_to_plot_stage(&stage(IssueStageKind::Draft, None), None), PlotStage::Seeded);
        assert_eq!(map_issue_to_plot_stage(&stage(IssueStageKind::Queued, None), None), PlotStage::Seeded);
        assert_eq!(
            map_issue_to_plot_stage(&stage(IssueStageKind::Working, None), Some(Crop::Sprout)),
            PlotStage::Sprout
        );
        assert_eq!(map_issue_to_plot_stage(&stage(IssueStageKind::Asking, None), None), PlotStage::Asking);
        assert_eq!(map_issue_to_plot_stage(&stage(IssueStageKind::Reviewing, None), None), PlotStage::Reviewing);
        assert_eq!(
            map_issue_to_plot_stage(&stage(IssueStageKind::Stuck, Some(StuckReason::Conflict)), None),
            PlotStage::Conflict
        );
        assert_eq!(
            map_issue_to_plot_stage(&stage(IssueStageKind::Stuck, Some(StuckReason::Failed)), None),
            PlotStage::Failed
        );
        assert_eq!(
            map_issue_to_plot_stage(&stage(IssueStageKind::Stuck, Some(StuckReason::Quiet)), None),
            PlotStage::Asking
        );
        assert_eq!(
            map_issue_to_plot_stage(&stage(IssueStageKind::Stuck, Some(StuckReason::Interrupted)), None),
            PlotStage::Weeds
        );
        assert_eq!(map_issue_to_plot_stage(&stage(IssueStageKind::Done, None), None), PlotStage::Empty);
        assert_eq!(map_issue_to_plot_stage(&stage(IssueStageKind::Canceled, None), None), PlotStage::Empty);
    }

    #[test]
    fn regression_retina_view_recovers_detail_after_camera_motion() {
        assert_eq!(align_render_dims(960.0, 600.0, 2.0, false), (1280, 800));
        assert_eq!(align_render_dims(960.0, 600.0, 2.0, true), (1920, 1200));
        assert_eq!(align_render_dims(1800.0, 1125.0, 2.0, true), (2048, 1280));
        assert_eq!(align_render_dims(960.0, 600.0, 1.0, true), (960, 600));
    }

    #[test]
    fn align_render_dims_preserves_aspect_and_bounds() {
        for (vw, vh, sf) in [(640.0, 400.0, 1.0), (1100.0, 720.0, 2.0), (2000.0, 1400.0, 2.0), (100.0, 80.0, 1.0)] {
            let (w, h) = align_render_dims(vw, vh, sf, false);
            assert!(w.is_multiple_of(2) && h.is_multiple_of(2));
            assert!((128..=1280).contains(&w));
            assert!((96..=832).contains(&h));
            let expected = vw.max(128.0) / vh.max(96.0);
            let actual = w as f32 / h as f32;
            assert!((expected - actual).abs() < 0.03, "aspect mismatch: {expected} vs {actual}");
        }
    }

    #[test]
    fn panel_shop_opens_shop_form_with_repo_and_syncs_unlocked_decorations() {
        let mut scene = DioramaScene::new_for_test(Some("demo".into()));
        let action = scene.dispatch_building_opens("panel:shop");
        assert_eq!(action, DioramaAction::OpenForm(json!({ "kind": "shop", "repo": "demo" })));
        scene.apply_farm(Arc::new(FarmFrame {
            seq: 5,
            view: vibevalley_protocol::FarmView {
                level: vibevalley_protocol::FarmLevel { level: 1, xp: 0, need: 10 },
                plots: Default::default(),
                plays: Default::default(),
                decorations: vec![vibevalley_protocol::YardDecoration {
                    id: "deco_stone_lantern".into(),
                    asset: "p_lantern".into(),
                    title: "Stone Lantern".into(),
                    x: vibevalley_protocol::JsNumber::from(2.15),
                    z: vibevalley_protocol::JsNumber::from(-1.85),
                    yaw_deg: vibevalley_protocol::JsNumber::from(12.0),
                    scale: vibevalley_protocol::JsNumber::from(1.15),
                }],
            },
            progress: None,
            effects: vec![],
        }));
        assert!(
            scene
                .world
                .props
                .iter()
                .any(|p| p.id == "shop_deco_deco_stone_lantern" && p.asset == "p_lantern"),
            "unlocked yard decoration must appear in diorama world props"
        );
    }

    #[test]
    fn syncs_ten_active_issues_and_handles_plot_review_and_helper_clicks() {
        let mut scene = DioramaScene::new_for_test(Some("demo".into()));
        assert_eq!(scene.world.camera.preset, CameraPreset::Village);

        let mut issues = Vec::new();
        for idx in 0..10 {
            let mut issue = Issue::new(format!("i-{idx}"), idx as i64 + 1, format!("Task {idx}"), 1_795_700_000_000 + idx as i64);
            issue.repo = Some("demo".into());
            if idx == 0 {
                issue.status = IssueStatus::InReview;
                issue.stage.state = IssueStageKind::Reviewing;
            } else {
                issue.status = IssueStatus::InProgress;
                issue.stage.state = IssueStageKind::Working;
            }
            issues.push(issue);
        }

        scene.apply_board(Arc::new(BoardSlice {
            seq: 1,
            issues,
            board_summary: Default::default(),
            commits: None,
            repo_health: vec![],
        }));
        assert_eq!(scene.world.plots.len(), 12, "10 active issues must expand 3x3 grid to 12 dry beds");
        assert!(scene.world.plots.iter().all(|p| !p.locked), "no locked beds");
        assert_eq!(scene.bed_slots.iter().filter(|s| s.issue.is_some()).count(), 10);

        let review_action = scene.handle_plot_click(0, PlotStage::Reviewing, false);
        assert_eq!(review_action, DioramaAction::Route("/issues/i-0".into()));

        let inspect_action = scene.handle_plot_click(7, PlotStage::Leafy, false);
        assert_eq!(
            inspect_action,
            DioramaAction::OpenForm(json!({
                "kind": "inspect",
                "repo": "demo",
                "station": 7,
                "session": Value::Null,
                "issue": "i-7",
            }))
        );

        let sow_action = scene.handle_plot_click(11, PlotStage::Empty, false);
        assert_eq!(
            sow_action,
            DioramaAction::OpenForm(json!({
                "kind": "sow",
                "station": 11,
                "repo": "demo",
            }))
        );

        let helper_action = scene.handle_helper_click("coder", "Fox Coder".into(), false);
        match helper_action {
            DioramaAction::OpenForm(val) => {
                assert_eq!(val["kind"], "helper");
                assert_eq!(val["helperId"], "coder");
                assert_eq!(val["repo"], "demo");
            }
            other => panic!("expected OpenForm(helper), got {other:?}"),
        }

        scene.set_camera_preset(CameraPreset::Town);
        assert_eq!(scene.world.camera.preset, CameraPreset::Town);
        scene.reset_camera();
        assert_eq!(scene.world.camera.preset, CameraPreset::Village);
    }

    fn seed_settled_frame(scene: &mut DioramaScene, w: u32, h: u32) {
        let pool = Arc::new(Mutex::new(Vec::new()));
        let expected_bytes = Arc::new(AtomicUsize::new((w * h * 4) as usize));
        let now = Instant::now();
        scene.world.settle_all();
        scene.view_size = (w as f32, h as f32);
        scene.last_scale_factor = 1.0;
        scene.last_activity = now.checked_sub(Duration::from_secs(1)).unwrap_or(now);
        scene.last_camera_motion = now.checked_sub(Duration::from_secs(1)).unwrap_or(now);
        scene.last_submit = now;
        scene.last_submitted_dims = Some((w, h));
        scene.latest_frame = Some(RenderedFrame {
            width: w,
            height: h,
            bgra: PooledFrameBuf {
                data: Some(vec![0u8; (w * h * 4) as usize]),
                pool,
                expected_bytes,
            },
            telemetry: TelemetrySnapshot {
                width: w,
                height: h,
                ..Default::default()
            },
        });
        scene.frame_gen = 1;
    }

    #[test]
    fn settled_scene_stops_idle_pump_and_wakes_on_interaction() {
        let mut scene = DioramaScene::new_for_test(Some("demo".into()));
        seed_settled_frame(&mut scene, 960, 640);

        assert!(scene.world.is_static_settled());
        assert!(!scene.is_active_motion());
        assert!(!scene.needs_pump(true), "settled static scene must not schedule 66ms pump");
        assert!(!scene.needs_pump(false));

        let elapsed_before = scene.world.elapsed;
        scene.tick_and_submit(960.0, 640.0, 1.0, true, true);
        assert_eq!(scene.world.elapsed, elapsed_before, "idle tick must not drift world.elapsed");
        assert!(!scene.needs_pump(true));

        // Any interaction wakes motion and re-arms the pump.
        scene.pan(18.0, 0.0);
        assert!(scene.is_active_motion());
        assert!(scene.needs_pump(true));

        // Resettling returns cleanly to idle zero-render.
        seed_settled_frame(&mut scene, 960, 640);
        assert!(!scene.needs_pump(true));

        // Time-of-day transition wakes pump cleanly.
        let next_tod = if scene.world.time_of_day == TimeOfDay::Night {
            TimeOfDay::Noon
        } else {
            TimeOfDay::Night
        };
        scene.set_time_of_day(next_tod, false);
        assert!(scene.needs_pump(true));
    }

    #[test]
    fn hibernate_releases_frame_and_auto_hibernates_after_background_grace() {
        let mut scene = DioramaScene::new_for_test(Some("demo".into()));
        seed_settled_frame(&mut scene, 960, 640);
        assert!(!scene.is_hibernated());
        assert!(scene.latest_bgra().is_some());

        // Explicit hibernation drops cached frame & stops pumping.
        let _ = scene.hibernate();
        assert!(scene.is_hibernated());
        assert!(scene.latest_bgra().is_none());
        assert!(!scene.needs_pump(true));
        assert!(!scene.is_active_motion());

        // Explicit wake restores rendering readiness.
        assert!(scene.wake());
        assert!(!scene.is_hibernated());
        assert!(scene.needs_pump(true));

        // Background inactivity past HIBERNATE_AFTER triggers automatic hibernation.
        seed_settled_frame(&mut scene, 960, 640);
        let past = Instant::now().checked_sub(HIBERNATE_AFTER + Duration::from_millis(50)).expect("past instant");
        scene.inactive_since = Some(past);
        scene.tick_and_submit(960.0, 640.0, 1.0, false, true);
        assert!(scene.is_hibernated(), "backgrounded scene must hibernate after grace period");
        assert!(scene.latest_bgra().is_none());
        assert!(!scene.needs_pump(true));

        // Returning active automatically wakes the scene.
        scene.tick_and_submit(960.0, 640.0, 1.0, true, true);
        assert!(!scene.is_hibernated());
        assert!(scene.needs_pump(true));
    }

    #[test]
    fn pixel_renderer_skips_duplicate_frames_and_hibernates_and_resumes_cleanly() {
        let mut scene = DioramaScene::load().expect("pure-rust pixel scene loads instantaneously");
        scene.world.settle_all();

        let worker = scene.worker.as_ref().expect("loaded scene has worker");
        let aspect = 640.0 / 400.0;
        let input = prepare_pixel_input(&scene.world, aspect);

        // First render allocates pixel G-buffers & produces BGRA pixels.
        let first = worker
            .renderer
            .lock()
            .render_bgra_if_changed(&input, 320, 200, Vec::new())
            .expect("first pixel render");
        assert!(first.is_some());
        let allocated_bytes = scene.estimated_target_bytes();
        assert!(allocated_bytes > 0, "first render must allocate pixel buffers");

        // Identical static frame skips shading & upscaling completely.
        let second = worker
            .renderer
            .lock()
            .render_bgra_if_changed(&input, 320, 200, Vec::new())
            .expect("second static check");
        assert!(second.is_none(), "identical static frame must be skipped");
        assert_eq!(scene.skipped_redundant_frames(), 1);

        // Hibernating reclaims all cached pixel G-buffers cleanly.
        let reclaimed = scene.hibernate();
        assert_eq!(reclaimed, allocated_bytes);
        assert_eq!(scene.estimated_target_bytes(), 0);
        assert!(scene.is_hibernated());

        // Waking and rendering recreates buffers cleanly.
        assert!(scene.wake());
        let resumed = scene
            .worker
            .as_ref()
            .unwrap()
            .renderer
            .lock()
            .render_bgra_if_changed(&input, 320, 200, Vec::new())
            .expect("resumed pixel render");
        assert!(resumed.is_some(), "post-hibernation frame must render fresh pixels");
        assert_eq!(scene.estimated_target_bytes(), allocated_bytes);
    }

    #[test]
    fn weather_cycle_toybox_props_and_minimap_pan_drive_game_feedback() {
        let mut scene = DioramaScene::new_for_test(Some("demo".into()));
        assert_eq!(scene.world.weather, WeatherKind::Clear);
        assert_eq!(scene.cycle_weather(), WeatherKind::Blossom);
        assert_eq!(scene.cycle_weather(), WeatherKind::Rain);
        assert_eq!(scene.cycle_weather(), WeatherKind::Clear);

        // Minimap click glides smoothly toward the clicked island corner
        let (x0, _) = scene.minimap_camera_norm();
        scene.pan_to_minimap(0.85, 0.25);
        let (x1, _) = scene.minimap_camera_norm();
        assert!(x1 > x0, "clicking East Bank on minimap should pan right: {x0} -> {x1}");
        assert!(scene.world.camera.is_moving());

        // Interactive world secrets spawn live FX particles & emotes + wake calico cat
        scene.world.fx.clear();
        scene.world.trigger_prop_fx("calico_cat");
        assert!(scene.world.fx.is_active());
        assert!(scene.world.cat_pet_timer >= 2.5);

        scene.world.fx.clear();
        scene.world.trigger_prop_fx("farm_well");
        assert!(scene.world.fx.is_active());

        // Smooth weather crossfade ramps weather_blend from 0.0 -> 1.0 over 1.6s
        scene.cycle_weather();
        assert_eq!(scene.world.weather_blend, 0.0);
        scene.world.step(0.05);
        assert!(scene.world.weather_blend > 0.0 && scene.world.weather_blend < 1.0);

        // Continuous timelapse glides across day-night phases without snapping
        assert!(scene.toggle_timelapse());
        let clock0 = scene.world.timelapse_clock;
        for _ in 0..40 {
            scene.world.step(0.05);
        }
        assert!(scene.world.timelapse_clock != clock0 && scene.world.has_active_motion());
    }
}
