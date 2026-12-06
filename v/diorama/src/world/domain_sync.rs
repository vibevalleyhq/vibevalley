use std::collections::BTreeMap;

use crate::asset::{SceneSpec, default_jiangnan_scene};
use crate::camera::CameraRig;
use crate::domain::{DecorationSync, PlayerIntent, PlotActionOutcome, ScreenAnchor, YardSnapshotSync};
use crate::foley::SoundKind;
use crate::math::Vec3;
use crate::nav::{NavGraph, surface_height_at};
use crate::pixel::{iso_art::plot_iso_rect, project_pixel_anchors};
use crate::rig::PuppetAnimState;
use crate::spring::FlapSpring;
use v_pixel::{EmoteKind, FxSystem, WeatherKind};

use super::DioramaWorld;
use super::layout::{build_scene_entities, village_plot_grid};
use super::types::{DioramaHit, EditAction, EditorCursor, HelperAnimSummary, PlotStage, PlotState, PropState, TimeOfDay, is_cutaway_building};

impl Default for DioramaWorld {
    fn default() -> Self {
        Self::new()
    }
}

impl DioramaWorld {
    pub fn new() -> Self {
        Self::from_scene(default_jiangnan_scene(), 16.0)
    }

    pub fn from_scene(scene: SceneSpec, ground_size: f32) -> Self {
        let (plots, buildings, props, mut helpers) = build_scene_entities(&scene);
        let nav = NavGraph::build(&plots, &buildings, &props);

        // Seed realistic road/bridge patrol routes so animals visibly climb over Bridge #1 & Bridge #2!
        for h in &mut helpers {
            h.pos.y = surface_height_at(&props, h.pos.x, h.pos.z);
            if h.id == "designer" {
                if let Some(start_idx) = nav.node_by_tag("bridge_1_w") {
                    let start = nav.nodes[start_idx].pos;
                    h.pos = start;
                    h.target_pos = start;
                    if let Some(goal_idx) = nav.node_by_tag("bldg_shop").or_else(|| nav.node_by_tag("bridge_1_e")) {
                        h.path = nav.find_path_to_node(start, goal_idx);
                        h.going_to_building = true;
                        h.wait_timer = 0.0;
                    }
                }
            } else if h.id == "coder" {
                if let Some(start_idx) = nav.node_by_tag("bridge_2_w") {
                    let start = nav.nodes[start_idx].pos;
                    h.pos = start;
                    h.target_pos = start;
                    if let Some(goal_idx) = nav.node_by_tag("bldg_runtimes").or_else(|| nav.node_by_tag("bridge_2_e")) {
                        h.path = nav.find_path_to_node(start, goal_idx);
                        h.going_to_building = true;
                        h.wait_timer = 0.0;
                    }
                }
            } else if h.id == "reviewer"
                && let Some(start_idx) = nav.node_by_tag("plaza_center")
            {
                let start = nav.nodes[start_idx].pos;
                h.pos = start;
                h.target_pos = start;
                h.yaw_rad = std::f32::consts::PI;
                if let Some(goal_idx) = nav.node_by_tag("bldg_agents").or_else(|| nav.node_by_tag("bldg_taskBoard")) {
                    h.path = nav.find_path_to_node(start, goal_idx);
                    h.going_to_building = true;
                    h.wait_timer = 0.0;
                }
            }
        }

        let mut roof_cutaway_spring = FlapSpring::new(0.0, 0.0, 0.0);
        roof_cutaway_spring.stiffness = 165.0;
        roof_cutaway_spring.damping = 16.0;
        Self {
            plots,
            buildings,
            props,
            helpers,
            camera: CameraRig::default(),
            time_of_day: TimeOfDay::Noon,
            prev_tod: TimeOfDay::Noon,
            tod_blend: 1.0,
            weather: WeatherKind::Clear,
            prev_weather: WeatherKind::Clear,
            weather_blend: 1.0,
            timelapse: false,
            timelapse_clock: 1.0,
            fx: FxSystem::new(),
            cat_pet_timer: 0.0,
            hovered: None,
            selected: None,
            editor_cursor: None,
            elapsed: 0.0,
            pending_sounds: Vec::new(),
            ground_size: if ground_size > 1.0 { ground_size } else { 16.0 },
            active_preset: "fullTown".into(),
            roof_cutaway_open: false,
            roof_cutaway_spring,
            show_routes: false,
            nav,
            harvest_count: 0,
            focused_building: None,
            base_scene: scene,
            undo_stack: Vec::new(),
            redo_stack: Vec::new(),
            atlas_cache: BTreeMap::new(),
            next_dynamic_seq: 1,
        }
    }

    pub fn rebuild_nav(&mut self) {
        self.nav = NavGraph::build(&self.plots, &self.buildings, &self.props);
    }

    /// Rebuilds the navigation graph and immediately clears stale helper routes & snaps Y elevation
    /// so helpers never keep walking over a removed bridge or clip through a newly placed building.
    pub fn rebuild_nav_and_repath(&mut self) {
        self.nav = NavGraph::build(&self.plots, &self.buildings, &self.props);
        for h in &mut self.helpers {
            h.path.clear();
            h.pos.y = surface_height_at(&self.props, h.pos.x, h.pos.z);
            h.target_pos = h.pos;
            h.slope_pitch = 0.0;
            h.wait_timer = h.wait_timer.min(0.6);
        }
    }

    /// Recalls any helper assigned to `plot_index` back to that plot when a ticket becomes urgent.
    pub fn recall_helper_to_plot(&mut self, plot_index: usize) {
        if self.plots.is_empty() {
            return;
        }
        let Some(plot) = self.plots.get(plot_index) else {
            return;
        };
        let plot_pos = plot.pos;
        let Some(goal_node) = self.nav.node_by_tag(&format!("plot_{}", plot.index)) else {
            return;
        };
        let plot_len = self.plots.len();
        for h in &mut self.helpers {
            if h.home_plot % plot_len != plot_index {
                continue;
            }
            let dist = (h.pos.x - plot_pos.x).hypot(h.pos.z - plot_pos.z);
            if dist > 1.75 {
                let route = self.nav.find_path_to_node(h.pos, goal_node);
                if !route.is_empty() {
                    h.target_pos = route[0];
                    h.path = route;
                    h.going_to_building = false;
                    h.wait_timer = 0.0;
                }
            }
        }
    }

    /// Executes a semantic Play Mode action on `plots[index]` (harvest ripe crop, resolve asking
    /// prompt, repair failed/conflict plot, clean weeds, or seed an empty bed).
    pub fn interact_plot(&mut self, index: usize) -> Option<PlotActionOutcome> {
        let (prev_stage, title) = {
            let p = self.plots.get(index)?;
            (p.stage, p.title.clone())
        };
        let (next_stage, harvest_delta, summary, sound, intent) = match prev_stage {
            PlotStage::Reviewing => {
                self.harvest_count = self.harvest_count.saturating_add(1);
                let count = self.harvest_count;
                (
                    PlotStage::Empty,
                    1,
                    format!("验收收获「{title}」+1"),
                    SoundKind::HarvestChime,
                    PlayerIntent::HarvestPlot {
                        index,
                        title: title.clone(),
                        harvest_count: count,
                    },
                )
            }
            PlotStage::Asking => (
                PlotStage::Flowering,
                0,
                format!("已回应「{title}」，工单继续推进"),
                SoundKind::FoldUp,
                PlayerIntent::ResolveAskingPlot { index, title: title.clone() },
            ),
            PlotStage::Conflict | PlotStage::Failed => (
                PlotStage::Leafy,
                0,
                format!("已派工排查「{title}」"),
                SoundKind::FoldUp,
                PlayerIntent::RepairPlot { index, title: title.clone() },
            ),
            PlotStage::Weeds => (
                PlotStage::Empty,
                0,
                format!("已清理地块 #{} 杂草", index + 1),
                SoundKind::CardTap,
                PlayerIntent::CleanWeedsPlot { index, title: title.clone() },
            ),
            PlotStage::Empty => (
                PlotStage::Seeded,
                0,
                format!("已在地块 #{} 播下新工单", index + 1),
                SoundKind::FoldUp,
                PlayerIntent::SeedPlot { index, title: title.clone() },
            ),
            _ => {
                if let Some(p) = self.plots.get_mut(index) {
                    p.crop_spring.impulse(5.0);
                    p.sign_spring.impulse(6.0);
                }
                self.pending_sounds.push(SoundKind::CardTap);
                return None;
            }
        };

        if let Some(p) = self.plots.get_mut(index) {
            p.stage = next_stage;
            p.crop_spring.fold_down_and_rise(0.0);
            p.sign_spring.fold_down_and_rise(0.06);
            self.selected = Some(DioramaHit::Plot {
                index: p.index,
                stage: p.stage,
                title: p.title.clone(),
            });
        }
        self.pending_sounds.push(sound);

        let plot_len = self.plots.len().max(1);
        if prev_stage == PlotStage::Reviewing {
            for h in &mut self.helpers {
                if h.home_plot % plot_len == index {
                    h.rig.set_state(PuppetAnimState::Celebrate);
                    h.rig.trigger_cardboard_flip();
                    h.spring.impulse(6.4);
                    h.celebrate_timer = 2.4;
                    h.wait_timer = 3.2;
                }
            }
        } else if matches!(prev_stage, PlotStage::Asking | PlotStage::Conflict | PlotStage::Failed) {
            self.recall_helper_to_plot(index);
        }

        Some(PlotActionOutcome {
            index,
            prev_stage,
            next_stage,
            harvest_delta,
            harvest_count: self.harvest_count,
            summary,
            sound,
            intent,
        })
    }

    /// Returns responsive WestFarm dry-land plot positions & sizes for `9..=24` plots.
    pub fn village_plot_grid(total_plots: usize) -> Vec<([f32; 3], [f32; 2])> {
        village_plot_grid(total_plots)
    }

    /// Idempotent host-to-diorama snapshot sync (`YardSnapshotSync`).
    pub fn apply_domain_sync(&mut self, sync: YardSnapshotSync) {
        let mut urgent_plots: Vec<usize> = Vec::new();
        let mut nav_dirty = false;

        if !sync.plots.is_empty() {
            let is_full_snapshot = sync.plots.iter().enumerate().all(|(i, pt)| pt.index == i) && (sync.plots.len() >= 2 || self.plots.len() <= 1);
            let target_len = if is_full_snapshot {
                sync.plots.len()
            } else {
                self.plots.len().max(sync.plots.iter().map(|pt| pt.index + 1).max().unwrap_or(0))
            };
            let fallback_grid = village_plot_grid(target_len);

            for pt in &sync.plots {
                if let Some((slot, p)) = self.plots.iter_mut().enumerate().find(|(_, p)| p.index == pt.index) {
                    let stage_changed = p.stage != pt.stage;
                    p.stage = pt.stage;
                    if !pt.title.is_empty() {
                        p.title = pt.title.clone();
                    }
                    if let Some(locked) = pt.locked {
                        p.locked = locked;
                    }
                    if let Some(pos) = pt.pos {
                        let next_pos = Vec3::new(pos[0], pos[1], pos[2]);
                        if (p.pos.x - next_pos.x).abs() > 1e-4 || (p.pos.y - next_pos.y).abs() > 1e-4 || (p.pos.z - next_pos.z).abs() > 1e-4 {
                            p.pos = next_pos;
                            nav_dirty = true;
                        }
                    }
                    if let Some(size) = pt.size {
                        p.size = size;
                    }
                    if stage_changed {
                        p.crop_spring.fold_down_and_rise(0.0);
                        p.sign_spring.fold_down_and_rise(0.06);
                        if matches!(p.stage, PlotStage::Asking | PlotStage::Reviewing | PlotStage::Conflict | PlotStage::Failed) {
                            urgent_plots.push(slot);
                        }
                    }
                } else {
                    let (fb_pos, fb_size) = fallback_grid
                        .get(pt.index)
                        .copied()
                        .unwrap_or_else(|| fallback_grid[pt.index % fallback_grid.len()]);
                    let pos_arr = pt.pos.unwrap_or(fb_pos);
                    let size = pt.size.unwrap_or(fb_size);
                    let mut crop_spring = FlapSpring::new(0.0, (pt.index as f32) * 0.4, 0.025);
                    crop_spring.fold_down_and_rise(0.04);
                    let mut sign_spring = FlapSpring::new(0.0, (pt.index as f32) * 0.4 + 0.2, 0.045);
                    sign_spring.fold_down_and_rise(0.08);
                    let slot = self.plots.len();
                    self.plots.push(PlotState {
                        index: pt.index,
                        pos: Vec3::new(pos_arr[0], pos_arr[1], pos_arr[2]),
                        size,
                        stage: pt.stage,
                        title: if pt.title.is_empty() {
                            format!("{} 号地块", pt.index + 1)
                        } else {
                            pt.title.clone()
                        },
                        crop_spring,
                        sign_spring,
                        locked: pt.locked.unwrap_or(false),
                    });
                    nav_dirty = true;
                    if matches!(pt.stage, PlotStage::Asking | PlotStage::Reviewing | PlotStage::Conflict | PlotStage::Failed) {
                        urgent_plots.push(slot);
                    }
                }
            }

            if is_full_snapshot {
                let before_len = self.plots.len();
                self.plots.sort_by_key(|p| p.index);
                self.plots.retain(|p| p.index < sync.plots.len());
                if self.plots.len() != before_len {
                    nav_dirty = true;
                }
            }
        }

        if nav_dirty {
            self.rebuild_nav();
        }
        for ht in sync.helpers {
            if let Some(h) = self.helpers.iter_mut().find(|h| h.id == ht.id) {
                if let Some(hp) = ht.home_plot {
                    h.home_plot = hp;
                }
                if let Some(spot) = ht.default_spot {
                    h.default_spot = spot;
                }
                if let Some(name) = ht.name.filter(|s| !s.is_empty()) {
                    h.name = name;
                }
                if let Some(role) = ht.role.filter(|s| !s.is_empty()) {
                    h.role = role;
                }
            }
        }
        if !self.timelapse
            && let Some(tod) = sync.time_of_day
        {
            self.set_time_of_day(tod, false);
        }
        self.apply_decorations_sync(sync.decorations);
        for slot in urgent_plots {
            self.recall_helper_to_plot(slot);
        }
    }

    fn apply_decorations_sync(&mut self, decorations: Vec<DecorationSync>) {
        let mut wanted = std::collections::HashSet::with_capacity(decorations.len());
        for deco in &decorations {
            wanted.insert(format!("shop_deco_{}", deco.id));
        }
        self.props.retain(|p| !p.id.starts_with("shop_deco_") || wanted.contains(&p.id));
        for deco in decorations {
            let prop_id = format!("shop_deco_{}", deco.id);
            let is_lamp = deco.asset.contains("lantern") || deco.asset.contains("lamp");
            let yaw_rad = deco.yaw_deg.to_radians();
            let scale = if deco.scale > 0.1 { deco.scale } else { 1.0 };
            let pos = Vec3::new(deco.x, 0.0, deco.z);
            if let Some(existing) = self.props.iter_mut().find(|p| p.id == prop_id) {
                existing.asset = deco.asset;
                existing.pos = pos;
                existing.scale = scale;
                existing.yaw_rad = yaw_rad;
                existing.is_lamp = is_lamp;
                continue;
            }
            let sway = if is_lamp { 0.0 } else { 0.035 };
            let mut spring = FlapSpring::new(0.0, 0.4, sway);
            spring.fold_down_and_rise(0.0);
            self.props.push(PropState {
                id: prop_id,
                asset: deco.asset,
                pos,
                scale,
                yaw_rad,
                is_lamp,
                spring,
                is_dynamic: false,
            });
        }
    }

    /// Smoothly flies the camera into a building (opening its hinged cutaway roof when supported).
    pub fn focus_building_interior(&mut self, id: &str) -> bool {
        let Some((b_id, b_label, b_opens, b_asset, b_pos)) = self.buildings.iter_mut().find(|b| b.id == id).map(|b| {
            b.spring.impulse(3.6);
            (b.id.clone(), b.label.clone(), b.opens.clone(), b.asset.clone(), b.pos)
        }) else {
            return false;
        };
        let cutaway = is_cutaway_building(&b_asset);
        let (target, dist, pitch, yaw) = match b_asset.as_str() {
            "b_workshop" => (Vec3::new(b_pos.x - 0.18, 0.68, b_pos.z + 0.12), 7.4, 43.0, -26.0),
            "b_guild_hall" => (Vec3::new(b_pos.x, 0.72, b_pos.z + 0.15), 7.6, 44.0, 10.0),
            "b_library" => (Vec3::new(b_pos.x, 0.70, b_pos.z + 0.15), 7.6, 44.0, -18.0),
            _ => (Vec3::new(b_pos.x, 0.65, b_pos.z + 0.10), 9.6, 38.0, -8.0),
        };
        self.camera.focus_target(target, dist, pitch, yaw);
        if cutaway {
            self.set_roof_cutaway(true);
        } else {
            self.pending_sounds.push(SoundKind::CardTap);
        }
        self.focused_building = Some(b_id.clone());
        self.selected = Some(DioramaHit::Building {
            id: b_id,
            label: b_label,
            opens: b_opens,
        });
        true
    }

    /// Smoothly flies back out of building interior focus and closes the hinged cutaway roof.
    pub fn exit_interior_focus(&mut self) -> bool {
        if self.focused_building.is_none() && !self.camera.is_focused() {
            return false;
        }
        self.focused_building = None;
        self.camera.clear_focus();
        if self.roof_cutaway_open {
            self.set_roof_cutaway(false);
        }
        true
    }

    /// Projects urgent plot status badges and hovered building plaques into normalized viewport `[0..1]` space
    /// using the exact same 2:1 isometric projection as [`crate::pixel::PixelRenderer`].
    pub fn project_screen_anchors(&self, aspect: f32) -> Vec<ScreenAnchor> {
        project_pixel_anchors(self, aspect)
    }

    pub fn set_show_routes(&mut self, show: bool) {
        self.show_routes = show;
    }

    pub fn toggle_show_routes(&mut self) -> bool {
        self.show_routes = !self.show_routes;
        self.pending_sounds.push(SoundKind::CardTap);
        self.show_routes
    }

    pub fn show_routes(&self) -> bool {
        self.show_routes
    }

    /// Live world position of Rabbit Lead's handheld mini glowing paper lantern (when present).
    pub fn rabbit_lantern_pos(&self) -> Option<Vec3> {
        self.helpers
            .iter()
            .find(|h| h.asset == "h_rabbit")
            .map(|h| Vec3::new(h.pos.x + 0.14, h.pos.y + 0.45, h.pos.z + 0.16))
    }

    /// Opens or closes hinged cutaway roofs (`b_workshop`, `b_guild_hall`, `b_library`) smoothly on a `FlapSpring`.
    pub fn set_roof_cutaway(&mut self, open: bool) {
        self.set_roof_cutaway_snap(open, false);
    }

    /// Sets cutaway roof state with optional instant snap (useful for still captures in `render_shots.rs`).
    pub fn set_roof_cutaway_snap(&mut self, open: bool, snap: bool) {
        self.roof_cutaway_open = open;
        let target = if open { 1.0 } else { 0.0 };
        self.roof_cutaway_spring.set_target(target, 0.0);
        if snap {
            self.roof_cutaway_spring.settle();
        } else {
            self.pending_sounds.push(if open { SoundKind::FoldUp } else { SoundKind::CardTap });
            self.fx.trauma.add(0.28);
            let seed = (self.elapsed * 60.0) as u32;
            self.fx
                .spawn_burst(2.4, 2.0, 26.0, 10.0, 10, &[0xe8decb, 0x98aecb, 0xf2c258], 2.2, 22.0, false, seed);
            self.fx
                .spawn_burst(15.4, 2.0, 24.0, 10.0, 10, &[0xc48b5c, 0x98aecb, 0xffe284], 2.2, 22.0, false, seed + 7);
        }
    }

    pub fn toggle_roof_cutaway(&mut self) -> bool {
        let next = !self.roof_cutaway_open;
        self.set_roof_cutaway(next);
        if next && !self.camera.is_focused() && self.camera.zoom_scale > 0.82 {
            self.camera.set_target_zoom(0.76);
        } else if !next && self.focused_building.is_some() {
            self.focused_building = None;
            self.camera.clear_focus();
        }
        next
    }

    pub fn roof_cutaway_open(&self) -> bool {
        self.roof_cutaway_open
    }

    pub fn helper_anim_summary(&self) -> Vec<HelperAnimSummary> {
        self.helpers
            .iter()
            .map(|h| HelperAnimSummary {
                id: h.id.clone(),
                name: h.name.clone(),
                role: h.role.clone(),
                state: h.rig.state,
                label: h.rig.state.label().into(),
            })
            .collect()
    }

    pub fn set_time_of_day(&mut self, tod: TimeOfDay, snap: bool) {
        self.timelapse = false;
        self.timelapse_clock = match tod {
            TimeOfDay::Dawn => 0.0,
            TimeOfDay::Noon => 1.0,
            TimeOfDay::Dusk => 2.0,
            TimeOfDay::Night => 3.0,
        };
        if self.time_of_day == tod && !snap {
            return;
        }
        self.prev_tod = self.time_of_day;
        self.time_of_day = tod;
        self.tod_blend = if snap { 1.0 } else { 0.0 };
    }

    pub fn set_timelapse(&mut self, enabled: bool) {
        if self.timelapse == enabled {
            return;
        }
        self.timelapse = enabled;
        if enabled {
            self.timelapse_clock = match self.time_of_day {
                TimeOfDay::Dawn => 0.0,
                TimeOfDay::Noon => 1.0,
                TimeOfDay::Dusk => 2.0,
                TimeOfDay::Night => 3.0,
            };
        }
    }

    pub fn toggle_timelapse(&mut self) -> bool {
        let next = !self.timelapse;
        self.set_timelapse(next);
        next
    }

    pub fn set_weather(&mut self, weather: WeatherKind) {
        if self.weather == weather {
            return;
        }
        self.prev_weather = self.weather;
        self.weather = weather;
        self.weather_blend = 0.0;
        self.pending_sounds.push(SoundKind::CardTap);
    }

    pub fn cycle_weather(&mut self) -> WeatherKind {
        let next = self.weather.next();
        self.set_weather(next);
        next
    }

    /// Triggers tactile world-space particles, floating pixel emote, and subtle camera trauma for a plot click.
    pub fn trigger_plot_fx(&mut self, index: usize, stage: PlotStage) {
        let total = self.plots.len().clamp(1, 24);
        let (pu, pv, pdu, pdv) = plot_iso_rect(index, total);
        let cu = pu + pdu * 0.5;
        let cv = pv + pdv * 0.5;
        let seed = (self.elapsed * 60.0) as u32 + index as u32 * 13;
        match stage {
            PlotStage::Reviewing => {
                self.fx
                    .spawn_burst(cu, cv, 10.0, 5.8, 16, &[0xffe284, 0xffd252, 0xfff8d4], 2.6, 36.0, true, seed);
                self.fx.spawn_emote(cu, cv, 12.0, EmoteKind::Star);
                self.fx.trauma.add(0.42);
            }
            PlotStage::Asking => {
                self.fx
                    .spawn_burst(cu, cv, 9.0, 5.8, 12, &[0x86dcf8, 0x60afc0, 0xdcf8ff], 2.1, 30.0, false, seed);
                self.fx.spawn_emote(cu, cv, 11.0, EmoteKind::WaterDrop);
                self.fx.spawn_ripple(cu, cv, 6.2, 11.0, 0x86dcf8);
            }
            PlotStage::Empty => {
                self.fx
                    .spawn_burst(cu, cv, 7.0, 5.8, 10, &[0x825537, 0x8ecf54, 0xc4ea78], 1.8, 24.0, false, seed);
                self.fx.spawn_emote(cu, cv, 10.0, EmoteKind::Sparkle);
            }
            _ => {
                self.fx
                    .spawn_burst(cu, cv, 8.0, 5.8, 8, &[0x8ecf54, 0xffe284, 0xf2b0be], 1.6, 22.0, false, seed);
                self.fx.spawn_emote(cu, cv, 10.0, EmoteKind::Sparkle);
            }
        }
    }

    /// Triggers joyful Paper-Mario jump/flip & heart/note VFX when interacting with an animal teammate.
    pub fn trigger_helper_fx(&mut self, id: &str) {
        let seed = (self.elapsed * 60.0) as u32;
        if let Some(h) = self.helpers.iter_mut().find(|h| h.id == id) {
            h.rig.trigger_cardboard_flip();
            h.celebrate_timer = h.celebrate_timer.max(1.4);
            h.spring.impulse(5.5);
            let (u, v, elev) = crate::pixel::actors::helper_world_to_iso(h.pos.x, h.pos.z);
            self.fx
                .spawn_burst(u, v, elev + 12.0, elev, 10, &[0xf29aa6, 0xffe484, 0xfff8d4], 1.8, 28.0, true, seed);
            self.fx.spawn_emote(u, v, elev + 16.0, EmoteKind::Heart);
        }
    }

    /// Triggers interactive world-toybox secrets (petting the calico cat, canal splash, well, pavilion, waterwheel).
    pub fn trigger_prop_fx(&mut self, id: &str) {
        let seed = (self.elapsed * 60.0) as u32;
        match id {
            "calico_cat" => {
                self.cat_pet_timer = 2.8;
                self.fx
                    .spawn_burst(2.4, 3.85, 13.0, 10.2, 10, &[0xf29aa6, 0xffd8e0, 0xffe484], 1.5, 24.0, true, seed);
                self.fx.spawn_emote(2.4, 3.85, 13.0, EmoteKind::Heart);
            }
            "canal_boat" => {
                self.fx.spawn_ripple(11.9, 14.8, 2.7, 16.0, 0xa6dce4);
                self.fx.spawn_ripple(12.15, 8.9, 2.7, 14.0, 0xa6dce4);
                self.fx
                    .spawn_burst(11.9, 14.8, 4.0, 2.6, 12, &[0xa6dce4, 0xdcf8ff, 0x60afc0], 2.0, 28.0, false, seed);
                self.fx.spawn_emote(11.9, 14.8, 6.0, EmoteKind::WaterDrop);
            }
            "farm_well" => {
                self.fx
                    .spawn_burst(9.55, 8.0, 10.0, 4.2, 12, &[0x86dcf8, 0xdcf8ff, 0x60afc0], 1.6, 30.0, false, seed);
                self.fx.spawn_emote(9.55, 8.0, 12.0, EmoteKind::WaterDrop);
            }
            "waterwheel" => {
                self.fx.spawn_ripple(13.35, 2.25, 2.7, 14.0, 0xdcf4f8);
                self.fx
                    .spawn_burst(13.35, 2.25, 6.0, 2.6, 14, &[0xdcf4f8, 0xa6dce4, 0x60afc0], 2.0, 32.0, false, seed);
                self.fx.spawn_emote(13.35, 2.25, 9.0, EmoteKind::WaterDrop);
            }
            "waterside_pavilion" => {
                self.fx
                    .spawn_burst(16.3, 14.4, 18.0, 4.2, 16, &[0xffdce4, 0xf2b0be, 0xffe696], 2.8, 26.0, true, seed);
                self.fx.spawn_emote(16.3, 14.4, 20.0, EmoteKind::Note);
            }
            _ => {
                self.fx.spawn_burst(10.0, 9.0, 10.0, 4.2, 8, &[0xffe484, 0xfff8d4], 1.8, 22.0, true, seed);
            }
        }
    }

    pub fn set_editor_cursor(&mut self, cursor: Option<EditorCursor>) {
        self.editor_cursor = cursor;
    }

    pub fn clear_editor_cursor(&mut self) {
        self.editor_cursor = None;
    }

    pub fn set_plot_stage(&mut self, index: usize, stage: PlotStage) {
        let Some(p) = self.plots.get_mut(index) else {
            return;
        };
        let prev_stage = p.stage;
        let prev_title = p.title.clone();
        let was_ripe = p.stage == PlotStage::Reviewing;
        p.stage = stage;
        p.crop_spring.fold_down_and_rise(0.0);
        p.sign_spring.fold_down_and_rise(0.06);
        let new_title = p.title.clone();
        self.push_undo(EditAction::SetPlotStage {
            index,
            prev_stage,
            prev_title,
            new_stage: stage,
            new_title,
        });
        let snd = if stage == PlotStage::Empty && was_ripe {
            SoundKind::HarvestStamp
        } else {
            SoundKind::FoldUp
        };
        self.pending_sounds.push(snd);
        let plot_len = self.plots.len().max(1);
        for h in &mut self.helpers {
            if h.home_plot % plot_len == index {
                h.celebrate_timer = 0.0;
            }
        }
        if matches!(stage, PlotStage::Asking | PlotStage::Reviewing | PlotStage::Conflict | PlotStage::Failed) {
            self.recall_helper_to_plot(index);
        }
    }

    pub fn trigger_fold_wave(&mut self) {
        for (i, b) in self.buildings.iter_mut().enumerate() {
            b.spring.fold_down_and_rise(i as f32 * 0.045);
        }
        for (i, p) in self.props.iter_mut().enumerate() {
            p.spring.fold_down_and_rise(0.08 + i as f32 * 0.025);
        }
        for (i, p) in self.plots.iter_mut().enumerate() {
            p.crop_spring.fold_down_and_rise(0.18 + i as f32 * 0.04);
            p.sign_spring.fold_down_and_rise(0.24 + i as f32 * 0.04);
        }
        for (i, h) in self.helpers.iter_mut().enumerate() {
            h.spring.fold_down_and_rise(0.28 + i as f32 * 0.05);
        }
        self.pending_sounds.push(SoundKind::FoldUp);
    }

    pub fn set_busy_courtyard_preset(&mut self) {
        let stages = [
            PlotStage::Reviewing,
            PlotStage::Flowering,
            PlotStage::Asking,
            PlotStage::Leafy,
            PlotStage::Reviewing,
            PlotStage::Sprout,
            PlotStage::Weeds,
            PlotStage::Seeded,
            PlotStage::Conflict,
        ];
        for (i, p) in self.plots.iter_mut().enumerate() {
            p.stage = stages[i % stages.len()];
            p.crop_spring.fold_down_and_rise(i as f32 * 0.04);
            p.sign_spring.fold_down_and_rise(0.06 + i as f32 * 0.04);
        }
        self.pending_sounds.push(SoundKind::FoldUp);
    }

    /// Pans the 3D camera target directly to `(world_x, world_z)` (used by tests & direct snaps).
    pub fn pan_camera_to(&mut self, world_x: f32, world_z: f32) {
        let base_target = self.camera.view_params(1.0).target.sub(self.camera.pan_offset);
        let limit = (self.ground_size * 0.52).max(6.5);
        let nx = (world_x - base_target.x).clamp(-limit, limit);
        let nz = (world_z - base_target.z).clamp(-limit, limit);
        self.camera.set_pan_offset(Vec3::new(nx, 0.0, nz));
    }

    /// Smoothly glides the camera target toward `(world_x, world_z)` (used by interactive minimap clicks).
    pub fn smooth_pan_camera_to(&mut self, world_x: f32, world_z: f32) {
        let base_target = self.camera.view_params(1.0).target.sub(self.camera.pan_offset);
        let limit = (self.ground_size * 0.52).max(6.5);
        let nx = (world_x - base_target.x).clamp(-limit, limit);
        let nz = (world_z - base_target.z).clamp(-limit, limit);
        self.camera.smooth_pan_to(Vec3::new(nx, 0.0, nz));
    }

    pub fn settle_view(&mut self) {
        self.tod_blend = 1.0;
        self.camera.settle();
        self.roof_cutaway_spring.settle();
        for building in &mut self.buildings {
            building.spring.settle();
        }
        for prop in &mut self.props {
            prop.spring.settle();
        }
        for plot in &mut self.plots {
            plot.crop_spring.settle();
            plot.sign_spring.settle();
        }
        for helper in &mut self.helpers {
            helper.spring.settle();
        }
    }

    /// Settles all springs, camera motion, lighting transitions, and helper locomotion so
    /// [`Self::is_static_settled`] becomes `true` immediately.
    pub fn settle_all(&mut self) {
        self.settle_view();
        self.fx.clear();
        self.cat_pet_timer = 0.0;
        self.prev_weather = WeatherKind::Clear;
        self.weather = WeatherKind::Clear;
        self.weather_blend = 1.0;
        self.timelapse = false;
        for helper in &mut self.helpers {
            helper.path.clear();
            helper.celebrate_timer = 0.0;
            helper.yaw_vel = 0.0;
            helper.walk_phase = 0.0;
            helper.slope_pitch = 0.0;
        }
    }
}
