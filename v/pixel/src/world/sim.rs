//! Isometric Jiangnan courtyard world simulation, dynamic plot tiling, actor pathfinding,
//! pointer hit-testing, and screen anchor projection.

use std::collections::hash_map::DefaultHasher;
use std::hash::{Hash, Hasher};

use crate::domain::{PlayerIntent, PlotActionOutcome, ScreenAnchor, YardSnapshotSync};
use crate::foley::SoundKind;
use crate::render::iso::{iso_f, screen_to_iso};
use crate::render::{art_to_viewport_norm, viewport_norm_to_art};

use super::types::{BUILDINGS, CHIBI_SWATCHES, CameraPreset, DioramaHit, HelperActor, PlotBed, PlotStage, PropInstance, TimeOfDay};

/// Maximum active plots displayed in the lower terraced garden.
pub const MAX_PLOT_BEDS: usize = 24;

#[derive(Debug, Clone)]
pub struct DioramaWorld {
    pub time_of_day: TimeOfDay,
    pub camera_preset: CameraPreset,
    pub cam_pan_x: f32,
    pub cam_pan_y: f32,
    pub cam_zoom: f32,
    target_pan_x: f32,
    target_pan_y: f32,
    target_zoom: f32,
    pub sim_time: f32,
    pub rain_enabled: bool,
    pub plots: Vec<PlotBed>,
    pub helpers: Vec<HelperActor>,
    pub props: Vec<PropInstance>,
    pub hovered: Option<DioramaHit>,
    pub selected: Option<DioramaHit>,
    pub total_harvests: u32,
    motion_settled: bool,
}

impl Default for DioramaWorld {
    fn default() -> Self {
        Self::new()
    }
}

impl DioramaWorld {
    /// Creates an empty 6-plot Jiangnan pixel courtyard ready for live VibeValley slice synchronization.
    pub fn new() -> Self {
        let plots = build_plot_grid(6);
        let helpers = default_helpers();
        Self {
            time_of_day: TimeOfDay::Noon,
            camera_preset: CameraPreset::Overview,
            cam_pan_x: 0.0,
            cam_pan_y: 0.0,
            cam_zoom: 1.0,
            target_pan_x: 0.0,
            target_pan_y: 0.0,
            target_zoom: 1.0,
            sim_time: 0.0,
            rain_enabled: false,
            plots,
            helpers,
            props: Vec::new(),
            hovered: None,
            selected: None,
            total_harvests: 0,
            motion_settled: false,
        }
    }

    /// Creates a richly populated demo courtyard (used for opening splash backdrops & visual tests).
    pub fn new_demo() -> Self {
        let mut world = Self::new();
        let demo_stages = [
            (PlotStage::Growing, "工单 · 频道修复"),
            (PlotStage::Flowering, "工单 · 待验收"),
            (PlotStage::Seeding, "工单 · 排期中"),
            (PlotStage::Waiting, "工单 · 待确认"),
            (PlotStage::Harvested, "工单 · 已合入"),
            (PlotStage::Empty, "空地预约"),
        ];
        for (i, &(stage, title)) in demo_stages.iter().enumerate() {
            if let Some(plot) = world.plots.get_mut(i) {
                plot.stage = stage;
                plot.title = title.to_owned();
            }
        }
        world
    }

    /// Computes `(cols, rows)` layout on the lower farm terrace (`u: 0.55..7.0, v: 5.65..10.0`).
    pub fn village_plot_grid(total_beds: usize) -> (usize, usize) {
        let count = total_beds.clamp(6, MAX_PLOT_BEDS);
        if count <= 6 {
            (3, 2)
        } else if count <= 9 {
            (3, 3)
        } else if count <= 12 {
            (4, 3)
        } else if count <= 16 {
            (4, 4)
        } else if count <= 20 {
            (5, 4)
        } else {
            (6, 4)
        }
    }

    pub fn set_time_of_day(&mut self, tod: TimeOfDay, _snap: bool) {
        self.time_of_day = tod;
        self.motion_settled = false;
    }

    pub fn set_rain(&mut self, enabled: bool) {
        self.rain_enabled = enabled;
        self.motion_settled = false;
    }

    pub fn toggle_rain(&mut self) -> bool {
        self.rain_enabled = !self.rain_enabled;
        self.motion_settled = false;
        self.rain_enabled
    }

    pub fn set_camera_preset(&mut self, preset: CameraPreset, snap: bool) {
        self.camera_preset = preset;
        let (px, py, zoom) = preset.pan_and_zoom();
        self.target_pan_x = px;
        self.target_pan_y = py;
        self.target_zoom = zoom;
        self.motion_settled = false;
        if snap {
            self.cam_pan_x = px;
            self.cam_pan_y = py;
            self.cam_zoom = zoom;
        }
    }

    pub fn reset_camera(&mut self) {
        self.set_camera_preset(CameraPreset::Overview, false);
        self.selected = None;
    }

    pub fn pan(&mut self, dx: f32, dy: f32) {
        let scale = 1.0 / self.cam_zoom.max(0.75);
        self.target_pan_x = (self.target_pan_x + dx * scale * 0.45).clamp(-150.0, 150.0);
        self.target_pan_y = (self.target_pan_y + dy * scale * 0.45).clamp(-95.0, 95.0);
        self.cam_pan_x = self.target_pan_x;
        self.cam_pan_y = self.target_pan_y;
        self.motion_settled = false;
    }

    pub fn zoom_at(&mut self, delta: f32, _nx: f32, _ny: f32) {
        let next = (self.target_zoom * (1.0 + delta * 0.12)).clamp(0.85, 2.2);
        self.target_zoom = next;
        self.cam_zoom = next;
        self.motion_settled = false;
    }

    pub fn settle_all(&mut self) {
        self.cam_pan_x = self.target_pan_x;
        self.cam_pan_y = self.target_pan_y;
        self.cam_zoom = self.target_zoom;
        self.motion_settled = true;
    }

    pub fn is_static_settled(&self) -> bool {
        self.motion_settled && !self.is_camera_moving()
    }

    pub fn has_active_motion(&self) -> bool {
        !self.motion_settled || self.is_camera_moving()
    }

    pub fn step_if_active(&mut self, dt: f32) -> bool {
        if self.is_static_settled() {
            return false;
        }
        self.step(dt, true);
        true
    }

    pub fn is_camera_moving(&self) -> bool {
        (self.cam_pan_x - self.target_pan_x).abs() > 0.2 || (self.cam_pan_y - self.target_pan_y).abs() > 0.2 || (self.cam_zoom - self.target_zoom).abs() > 0.005
    }

    /// Advances actor patrol, crop sway, particles, and smooth camera interpolation.
    pub fn step(&mut self, dt: f32, animate: bool) {
        let dt = dt.clamp(0.0, 0.1);
        if animate {
            self.sim_time += dt;
            for (i, helper) in self.helpers.iter_mut().enumerate() {
                if helper.waypoints.is_empty() {
                    continue;
                }
                if !helper.working {
                    let (tu, tv, th) = helper.waypoints[helper.wp_index % helper.waypoints.len()];
                    let du = tu - helper.u;
                    let dv = tv - helper.v;
                    let dist = (du * du + dv * dv).sqrt();
                    if dist <= 0.08 {
                        helper.u = tu;
                        helper.v = tv;
                        helper.h = th;
                        helper.wp_index = (helper.wp_index + 1) % helper.waypoints.len();
                        helper.working = true;
                        helper.wait_timer = 1.6 + (i % 3) as f32 * 0.7;
                    } else {
                        let step = dist.min(helper.speed * dt);
                        helper.u += (du / dist) * step;
                        helper.v += (dv / dist) * step;
                        helper.h += (th - helper.h) * (dt * 6.0).min(1.0);
                        let sx_delta = du - dv;
                        if sx_delta.abs() > 0.02 {
                            helper.dir_x = if sx_delta >= 0.0 { 1 } else { -1 };
                        }
                        helper.phase = (helper.phase + dt * 1.65).fract();
                    }
                } else {
                    helper.phase = (helper.phase + dt * 0.8).fract();
                    helper.wait_timer -= dt;
                    if helper.wait_timer <= 0.0 {
                        helper.working = false;
                    }
                }
            }
        }

        let lerp = if animate { (dt * 10.0).min(1.0) } else { 1.0 };
        self.cam_pan_x += (self.target_pan_x - self.cam_pan_x) * lerp;
        self.cam_pan_y += (self.target_pan_y - self.cam_pan_y) * lerp;
        self.cam_zoom += (self.target_zoom - self.cam_zoom) * lerp;
    }

    /// Synchronizes live VibeValley plots, agents, and mood idempotently into the pixel courtyard.
    pub fn apply_domain_sync(&mut self, sync: &YardSnapshotSync) {
        if let Some(tod) = sync.time_of_day {
            self.time_of_day = tod;
        }
        let target_beds = sync.plots.len().clamp(6, MAX_PLOT_BEDS);
        if self.plots.len() != target_beds {
            self.plots = build_plot_grid(target_beds);
        }
        for plot in &mut self.plots {
            plot.stage = PlotStage::Empty;
            plot.title.clear();
        }
        for item in &sync.plots {
            if let Some(plot) = self.plots.get_mut(item.index) {
                plot.stage = if item.locked == Some(true) { PlotStage::Locked } else { item.stage };
                plot.title = item.title.clone();
            }
        }

        if !sync.helpers.is_empty() {
            let mut next_helpers = Vec::with_capacity(sync.helpers.len());
            for (idx, h) in sync.helpers.iter().enumerate() {
                let existing = self.helpers.iter().find(|cur| cur.id == h.id);
                let waypoints = helper_waypoints(&self.plots, h.home_plot, h.default_spot.as_deref(), idx);
                let (u0, v0, h0) = existing.map_or(waypoints[0], |cur| (cur.u, cur.v, cur.h));
                let is_orch = h.role.as_deref().is_some_and(|r| r.eq_ignore_ascii_case("orchestrator"));
                next_helpers.push(HelperActor {
                    id: h.id.clone(),
                    name: h.name.clone().unwrap_or_else(|| h.id.clone()),
                    role: h.role.clone().unwrap_or_else(|| "worker".to_owned()),
                    home_plot: h.home_plot,
                    default_spot: h.default_spot.clone().unwrap_or_else(|| "study".to_owned()),
                    u: u0,
                    v: v0,
                    h: h0,
                    waypoints,
                    wp_index: existing.map_or(1, |cur| cur.wp_index),
                    dir_x: existing.map_or(1, |cur| cur.dir_x),
                    phase: existing.map_or((idx as f32 * 0.25).fract(), |cur| cur.phase),
                    wait_timer: existing.map_or(0.8 + idx as f32 * 0.4, |cur| cur.wait_timer),
                    working: existing.map_or(h.home_plot.is_some(), |cur| cur.working),
                    speed: if is_orch { 1.05 } else { 1.12 },
                    has_hat: !is_orch && h.home_plot.is_some(),
                    colors: CHIBI_SWATCHES[idx % CHIBI_SWATCHES.len()],
                });
            }
            self.helpers = next_helpers;
        }
        self.props = sync
            .decorations
            .iter()
            .enumerate()
            .map(|(idx, d)| PropInstance {
                id: format!("shop_deco_{}", d.id),
                asset: d.asset.clone(),
                u: (3.8 + (idx % 4) as f32 * 0.85).clamp(0.8, 10.2),
                v: (2.6 + (idx / 4) as f32 * 0.65).clamp(1.2, 4.0),
            })
            .collect();
        self.motion_settled = false;
    }
    pub fn interact_plot(&mut self, index: usize) -> Option<PlotActionOutcome> {
        let plot = self.plots.get_mut(index)?;
        let prev_stage = plot.stage;
        let title = if plot.title.is_empty() {
            format!("地块 #{}", index + 1)
        } else {
            plot.title.clone()
        };

        let (next_stage, harvest_delta, sound, intent, summary) = match prev_stage {
            PlotStage::Flowering => {
                plot.harvest_count = plot.harvest_count.saturating_add(1);
                self.total_harvests = self.total_harvests.saturating_add(1);
                (
                    PlotStage::Harvested,
                    1,
                    SoundKind::HarvestChime,
                    PlayerIntent::HarvestPlot {
                        index,
                        title: title.clone(),
                        harvest_count: plot.harvest_count,
                    },
                    format!("收获「{title}」"),
                )
            }
            PlotStage::Waiting => (
                PlotStage::Waiting,
                0,
                SoundKind::AlertSoft,
                PlayerIntent::ResolveAskingPlot { index, title: title.clone() },
                format!("查看待确认工单「{title}」"),
            ),
            PlotStage::Broken => (
                PlotStage::Broken,
                0,
                SoundKind::AlertSoft,
                PlayerIntent::RepairPlot { index, title: title.clone() },
                format!("排查异常工单「{title}」"),
            ),
            PlotStage::Weedy => (
                PlotStage::Growing,
                0,
                SoundKind::CardTap,
                PlayerIntent::CleanWeedsPlot { index, title: title.clone() },
                format!("清理田垄「{title}」"),
            ),
            PlotStage::Empty | PlotStage::Harvested | PlotStage::Locked => (
                prev_stage,
                0,
                SoundKind::CardTap,
                PlayerIntent::SeedPlot { index, title: title.clone() },
                format!("在 #{} 播种新工单", index + 1),
            ),
            PlotStage::Seeding | PlotStage::Growing => (
                prev_stage,
                0,
                SoundKind::CardTap,
                PlayerIntent::SeedPlot { index, title: title.clone() },
                format!("查看进行中工单「{title}」"),
            ),
        };
        plot.stage = next_stage;
        Some(PlotActionOutcome {
            index,
            prev_stage,
            next_stage,
            harvest_delta,
            harvest_count: plot.harvest_count,
            summary,
            sound,
            intent,
        })
    }

    /// Exact 2:1 isometric hit-testing from normalized viewport coordinates `(nx, ny)` in `[0.0, 1.0]`.
    pub fn pick(&self, nx: f32, ny: f32, view_w: f32, view_h: f32) -> DioramaHit {
        let (ax, ay) = viewport_norm_to_art(nx, ny, view_w, view_h, self.cam_pan_x, self.cam_pan_y, self.cam_zoom);

        // 1. Chibi teammates first (screen-space sprite bounds).
        for helper in &self.helpers {
            let (sx, sy) = iso_f(helper.u, helper.v, helper.h);
            if ax >= sx - 8.0 && ax <= sx + 8.0 && ay >= sy - 20.0 && ay <= sy + 3.0 {
                return DioramaHit::Helper {
                    id: helper.id.clone(),
                    name: helper.name.clone(),
                };
            }
        }

        // 2. Isometric diamond farm plots.
        let (gu_farm, gv_farm) = screen_to_iso(ax, ay, 6.0);
        for plot in &self.plots {
            if gu_farm >= plot.u - 0.10 && gu_farm <= plot.u + plot.du + 0.10 && gv_farm >= plot.v - 0.10 && gv_farm <= plot.v + plot.dv + 0.10 {
                return DioramaHit::Plot {
                    index: plot.index,
                    stage: plot.stage,
                    title: if plot.title.is_empty() {
                        format!("地块 #{}", plot.index + 1)
                    } else {
                        plot.title.clone()
                    },
                };
            }
        }

        // 3. Upper courtyard buildings & canal bridge.
        for b in BUILDINGS {
            let (gu, gv) = screen_to_iso(ax, ay, b.h + 14.0);
            if gu >= b.u - 0.25 && gu <= b.u + b.du + 0.25 && gv >= b.v - 0.25 && gv <= b.v + b.dv + 0.25 {
                return DioramaHit::Building {
                    id: b.id.to_owned(),
                    label: b.label.to_owned(),
                    opens: b.opens.to_owned(),
                };
            }
        }

        DioramaHit::Ground
    }

    /// Projects active plot & building HUD anchors into normalized viewport coordinates `[0.0, 1.0]`.
    pub fn project_anchors(&self, view_w: f32, view_h: f32) -> Vec<ScreenAnchor> {
        let mut anchors = Vec::new();
        for plot in &self.plots {
            let (badge, tone, urgent) = plot.stage.badge();
            if badge.is_empty() || plot.title.is_empty() {
                continue;
            }
            let (ax, ay) = iso_f(plot.u + plot.du * 0.5, plot.v + plot.dv * 0.5, plot.h + 18.0);
            let (nx, ny) = art_to_viewport_norm(ax, ay, view_w, view_h, self.cam_pan_x, self.cam_pan_y, self.cam_zoom);
            if (0.04..=0.96).contains(&nx) && (0.06..=0.94).contains(&ny) {
                anchors.push(ScreenAnchor {
                    kind: "plot".to_owned(),
                    id: format!("plot-{}", plot.index),
                    label: plot.title.clone(),
                    badge: badge.to_owned(),
                    tone: tone.to_owned(),
                    x: nx,
                    y: ny,
                    plot_index: Some(plot.index),
                    urgent,
                });
            }
        }
        anchors
    }

    /// Fingerprint of static baked courtyard geometry (changes only on mood or plot bed layout/crates).
    pub fn static_layout_fingerprint(&self) -> u64 {
        let mut h = DefaultHasher::new();
        self.time_of_day.hash(&mut h);
        self.plots.len().hash(&mut h);
        self.props.len().hash(&mut h);
        for plot in &self.plots {
            matches!(plot.stage, PlotStage::Waiting | PlotStage::Broken).hash(&mut h);
            matches!(plot.stage, PlotStage::Empty | PlotStage::Locked).hash(&mut h);
            (plot.stage == PlotStage::Harvested).hash(&mut h);
            (plot.stage == PlotStage::Locked).hash(&mut h);
        }
        h.finish()
    }

    /// Fingerprint of the full dynamic frame (quantized at 60Hz animation ticks).
    pub fn frame_fingerprint(&self) -> u64 {
        let mut h = DefaultHasher::new();
        self.static_layout_fingerprint().hash(&mut h);
        self.rain_enabled.hash(&mut h);
        ((self.sim_time * 30.0).round() as i64).hash(&mut h);
        (self.cam_pan_x.round() as i32).hash(&mut h);
        (self.cam_pan_y.round() as i32).hash(&mut h);
        ((self.cam_zoom * 100.0).round() as i32).hash(&mut h);
        for plot in &self.plots {
            plot.stage.hash(&mut h);
        }
        self.helpers.len().hash(&mut h);
        for helper in &self.helpers {
            ((helper.u * 20.0).round() as i32).hash(&mut h);
            ((helper.v * 20.0).round() as i32).hash(&mut h);
            helper.working.hash(&mut h);
        }
        if let Some(hov) = &self.hovered {
            format!("{hov:?}").hash(&mut h);
        }
        if let Some(sel) = &self.selected {
            format!("{sel:?}").hash(&mut h);
        }
        h.finish()
    }
}

/// Tiles `count` isometric diamond plot beds cleanly across the lower farm terrace (`u: 0.55..7.0, v: 5.65..10.0`).
fn build_plot_grid(count: usize) -> Vec<PlotBed> {
    let (cols, rows) = DioramaWorld::village_plot_grid(count);
    let total = count.clamp(6, MAX_PLOT_BEDS);
    if total == 6 {
        // Exact iconic 2×3 layout from the curated Jiangnan pixel-farm prototype.
        let coords = [(0.60, 5.70), (2.85, 5.70), (5.10, 5.70), (0.60, 8.10), (2.85, 8.10), (5.10, 8.10)];
        return coords
            .iter()
            .enumerate()
            .map(|(index, &(u, v))| PlotBed {
                index,
                u,
                v,
                du: 1.85,
                dv: 1.85,
                h: 4.0,
                stage: PlotStage::Empty,
                title: String::new(),
                harvest_count: 0,
            })
            .collect();
    }

    let u0 = 0.55f32;
    let v0 = 5.60f32;
    let span_u = 6.45f32;
    let span_v = 4.45f32;
    let gap = 0.24f32;
    let du = ((span_u - gap * (cols.saturating_sub(1)) as f32) / cols as f32).max(0.7);
    let dv = ((span_v - gap * (rows.saturating_sub(1)) as f32) / rows as f32).max(0.7);
    let mut beds = Vec::with_capacity(total);
    for idx in 0..total {
        let r = idx / cols;
        let c = idx % cols;
        beds.push(PlotBed {
            index: idx,
            u: u0 + c as f32 * (du + gap),
            v: v0 + r as f32 * (dv + gap),
            du,
            dv,
            h: 4.0,
            stage: PlotStage::Empty,
            title: String::new(),
            harvest_count: 0,
        });
    }
    beds
}

fn helper_waypoints(plots: &[PlotBed], home_plot: Option<usize>, spot: Option<&str>, idx: usize) -> Vec<(f32, f32, f32)> {
    if let Some(pidx) = home_plot
        && let Some(p) = plots.get(pidx)
    {
        let u_left = (p.u - 0.18).max(0.35);
        let u_right = (p.u + p.du + 0.12).min(7.05);
        let v_top = (p.v - 0.16).max(5.1);
        let v_bot = (p.v + p.dv + 0.12).min(10.2);
        return vec![(u_right, v_top, 4.0), (u_right, v_bot, 4.0), (u_left, v_bot, 4.0), (u_left, v_top, 4.0)];
    }
    match spot.unwrap_or("study") {
        "workshop" | "radio" => vec![(7.1, 3.9, 10.0), (9.4, 3.9, 10.0), (9.8, 3.4, 10.0), (7.1, 3.9, 10.0)],
        "bench" | "canal" => vec![(6.8, 5.2, 4.0), (6.9, 7.6, 4.0), (6.9, 9.4, 4.0), (6.8, 7.2, 4.0)],
        _ => {
            let offset = (idx % 3) as f32 * 0.45;
            vec![
                (4.2 + offset, 3.8, 10.0),
                (5.8 + offset, 3.8, 10.0),
                (5.8 + offset, 2.1, 10.0),
                (4.2 + offset, 2.1, 10.0),
            ]
        }
    }
}

fn default_helpers() -> Vec<HelperActor> {
    vec![
        HelperActor {
            id: "ag-orch".to_owned(),
            name: "主助手".to_owned(),
            role: "orchestrator".to_owned(),
            home_plot: None,
            default_spot: "study".to_owned(),
            u: 4.6,
            v: 3.7,
            h: 10.0,
            waypoints: vec![(4.4, 3.8, 10.0), (6.0, 3.8, 10.0), (6.0, 2.0, 10.0), (4.4, 2.0, 10.0)],
            wp_index: 1,
            dir_x: 1,
            phase: 0.0,
            wait_timer: 0.8,
            working: false,
            speed: 1.05,
            has_hat: false,
            colors: CHIBI_SWATCHES[0],
        },
        HelperActor {
            id: "ag-worker-1".to_owned(),
            name: "W-01".to_owned(),
            role: "worker".to_owned(),
            home_plot: Some(0),
            default_spot: "plot".to_owned(),
            u: 2.55,
            v: 6.2,
            h: 4.0,
            waypoints: vec![(2.6, 5.5, 4.0), (2.6, 7.8, 4.0), (0.4, 7.8, 4.0), (0.4, 5.5, 4.0)],
            wp_index: 1,
            dir_x: -1,
            phase: 0.25,
            wait_timer: 1.5,
            working: true,
            speed: 1.15,
            has_hat: true,
            colors: CHIBI_SWATCHES[1],
        },
        HelperActor {
            id: "ag-worker-2".to_owned(),
            name: "W-02".to_owned(),
            role: "worker".to_owned(),
            home_plot: None,
            default_spot: "workshop".to_owned(),
            u: 7.4,
            v: 3.9,
            h: 10.0,
            waypoints: vec![(7.1, 3.9, 10.0), (9.4, 3.9, 10.0), (9.8, 3.5, 10.0), (7.1, 3.9, 10.0)],
            wp_index: 1,
            dir_x: 1,
            phase: 0.5,
            wait_timer: 1.1,
            working: false,
            speed: 1.0,
            has_hat: false,
            colors: CHIBI_SWATCHES[2],
        },
        HelperActor {
            id: "ag-worker-3".to_owned(),
            name: "W-03".to_owned(),
            role: "worker".to_owned(),
            home_plot: Some(1),
            default_spot: "plot".to_owned(),
            u: 4.8,
            v: 6.4,
            h: 4.0,
            waypoints: vec![(4.85, 5.5, 4.0), (4.85, 7.8, 4.0), (2.7, 7.8, 4.0), (2.7, 5.5, 4.0)],
            wp_index: 1,
            dir_x: -1,
            phase: 0.75,
            wait_timer: 1.3,
            working: false,
            speed: 0.92,
            has_hat: false,
            colors: CHIBI_SWATCHES[3],
        },
    ]
}
