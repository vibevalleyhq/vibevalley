//! Pure-Rust 2:1 Isometric Deferred-Lighting Pixel Engine for VibeValley's Farm.
//!
//! Replaces the legacy 3D wgpu papercraft renderer with a zero-asset, sub-2ms pure-Rust
//! procedural 2:1 isometric pixel-art engine featuring static G-buffer caching,
//! deferred 2D lighting, tight emissive bloom, unified picking, and screen anchor projection.

pub mod actors;
pub mod atmosphere;
pub mod gbuf;
pub mod iso_art;
pub mod iso_buildings;
pub mod iso_landmarks;
pub mod iso_town;
pub mod lighting;
pub mod sprites;

use std::collections::hash_map::DefaultHasher;
use std::hash::{Hash, Hasher};
use std::time::Instant;

use crate::domain::ScreenAnchor;
use crate::world::{DioramaHit, DioramaWorld, PlotStage, TimeOfDay, is_cutaway_building};
use v_pixel::{FxSystem, WeatherKind};

use actors::{PixelDecoration, PixelHelper, PixelPlot, draw_dynamic_world, helper_world_to_iso};
use gbuf::{
    IsoProj, LightingScratch, PixelBuf, art_dims_for_aspect, iso_proj_from_world, paint_dynamic_sky, shade_and_upscale_bgra, sky_for_tod, world_to_iso_uv,
};
use iso_art::plot_iso_rect;
use iso_town::bake_static_courtyard;
use lighting::{atmosphere_for_tod, collect_scene_lights};

#[derive(Clone, Copy, Debug, Default)]
pub struct FrameStats {
    pub gpu_ms: f32,
    pub readback_ms: f32,
    pub draw_calls: u32,
    pub static_shadow_cached: bool,
}

#[derive(Clone, Debug)]
pub struct PixelSceneInput {
    pub proj: IsoProj,
    pub time_of_day: TimeOfDay,
    pub prev_tod: TimeOfDay,
    pub tod_blend: f32,
    pub weather: WeatherKind,
    pub prev_weather: WeatherKind,
    pub weather_blend: f32,
    pub elapsed: f32,
    pub cutaway: bool,
    pub cat_awake: bool,
    pub hovered_outline: Option<(f32, f32, f32, f32, f32)>,
    pub fx: FxSystem,
    pub plots: Vec<PixelPlot>,
    pub helpers: Vec<PixelHelper>,
    pub decorations: Vec<PixelDecoration>,
}

impl PixelSceneInput {
    /// Deterministic fingerprint so settled static frames skip CPU shading & upload completely.
    pub fn frame_fingerprint(&self, width: u32, height: u32) -> u64 {
        let mut h = DefaultHasher::new();
        width.hash(&mut h);
        height.hash(&mut h);
        self.proj.art_w.hash(&mut h);
        self.proj.art_h.hash(&mut h);
        (self.proj.origin_x.round() as i32).hash(&mut h);
        (self.proj.origin_y.round() as i32).hash(&mut h);
        ((self.proj.tile_w * 10.0).round() as i32).hash(&mut h);
        self.time_of_day.key().hash(&mut h);
        self.prev_tod.key().hash(&mut h);
        self.weather.key().hash(&mut h);
        self.prev_weather.key().hash(&mut h);
        ((self.weather_blend * 100.0).round() as i32).hash(&mut h);
        ((self.tod_blend * 100.0).round() as i32).hash(&mut h);
        ((self.elapsed * 30.0).round() as i32).hash(&mut h);
        self.cutaway.hash(&mut h);
        self.cat_awake.hash(&mut h);
        self.hovered_outline.is_some().hash(&mut h);
        if let Some((u, v, du, dv, hh)) = self.hovered_outline {
            ((u * 10.0).round() as i32).hash(&mut h);
            ((v * 10.0).round() as i32).hash(&mut h);
            ((du * 10.0).round() as i32).hash(&mut h);
            ((dv * 10.0).round() as i32).hash(&mut h);
            ((hh * 10.0).round() as i32).hash(&mut h);
        }
        self.fx.is_active().hash(&mut h);
        for p in &self.plots {
            p.index.hash(&mut h);
            (p.stage as u8).hash(&mut h);
            p.highlighted.hash(&mut h);
            p.selected.hash(&mut h);
        }
        for a in &self.helpers {
            a.id.hash(&mut h);
            ((a.u * 40.0).round() as i32).hash(&mut h);
            ((a.v * 40.0).round() as i32).hash(&mut h);
            ((a.walk_phase * 24.0).round() as i32).hash(&mut h);
            ((a.dir_x * 10.0).round() as i32).hash(&mut h);
            ((a.dir_z * 10.0).round() as i32).hash(&mut h);
            (a.anim_state as u8).hash(&mut h);
            a.highlighted.hash(&mut h);
        }
        for d in &self.decorations {
            d.asset.hash(&mut h);
            ((d.u * 20.0).round() as i32).hash(&mut h);
            ((d.v * 20.0).round() as i32).hash(&mut h);
        }
        h.finish()
    }

    fn static_bake_key(&self) -> u64 {
        let mut h = DefaultHasher::new();
        self.proj.art_w.hash(&mut h);
        self.proj.art_h.hash(&mut h);
        (self.proj.origin_x.round() as i32).hash(&mut h);
        (self.proj.origin_y.round() as i32).hash(&mut h);
        ((self.proj.tile_w * 10.0).round() as i32).hash(&mut h);
        self.time_of_day.key().hash(&mut h);
        self.cutaway.hash(&mut h);
        self.plots.len().hash(&mut h);
        for p in &self.plots {
            let dry = matches!(p.stage, PlotStage::Asking | PlotStage::Conflict | PlotStage::Failed);
            let empty = matches!(p.stage, PlotStage::Empty);
            (dry, empty).hash(&mut h);
        }
        h.finish()
    }
}

/// Captures an immutable snapshot of `DioramaWorld` for off-thread pixel rendering.
pub fn prepare_pixel_input(world: &DioramaWorld, aspect: f32) -> PixelSceneInput {
    let (art_w, art_h) = art_dims_for_aspect(aspect);
    let mut proj = iso_proj_from_world(world, art_w, art_h);
    let (shake_x, shake_y) = world.fx.trauma.offset(world.elapsed);
    proj.origin_x += shake_x;
    proj.origin_y += shake_y;

    let plots = world
        .plots
        .iter()
        .map(|p| {
            let highlighted = matches!(&world.hovered, Some(DioramaHit::Plot { index, .. }) if *index == p.index);
            let selected = matches!(&world.selected, Some(DioramaHit::Plot { index, .. }) if *index == p.index);
            PixelPlot {
                index: p.index,
                stage: p.stage,
                title: p.title.clone(),
                highlighted,
                selected,
            }
        })
        .collect();

    let helpers = world
        .helpers
        .iter()
        .map(|h| {
            let (u, v, elev) = helper_world_to_iso(h.pos.x, h.pos.z);
            let highlighted = matches!(&world.hovered, Some(DioramaHit::Helper { id, .. }) if id == &h.id)
                || matches!(&world.selected, Some(DioramaHit::Helper { id, .. }) if id == &h.id);
            PixelHelper {
                id: h.id.clone(),
                asset: h.asset.clone(),
                u,
                v,
                h: elev,
                anim_state: h.rig.state,
                walk_phase: h.walk_phase,
                dir_x: h.yaw_rad.sin(),
                dir_z: h.yaw_rad.cos(),
                highlighted,
            }
        })
        .collect();

    let decorations = world
        .props
        .iter()
        .filter(|pr| pr.is_dynamic)
        .map(|pr| {
            let (u, v) = world_to_iso_uv(pr.pos.x, pr.pos.z);
            PixelDecoration {
                asset: pr.asset.clone(),
                u,
                v,
                is_lamp: pr.is_lamp,
            }
        })
        .collect();

    let hovered_outline = match &world.hovered {
        Some(DioramaHit::Building { id, .. }) => world.buildings.iter().find(|b| &b.id == id).map(|b| {
            let (bu, bv, bdu, bdv, _) = building_iso_box(&b.id, &b.asset);
            let base_h = if bu < 10.6 && bv < 6.6 || (bu > 13.4 && bv < 7.2) { 10.4 } else { 4.4 };
            (bu - 0.12, bv - 0.12, bdu + 0.24, bdv + 0.24, base_h)
        }),
        Some(DioramaHit::Prop { id, .. }) => match id.as_str() {
            "calico_cat" => Some((2.05, 3.55, 0.72, 0.65, 10.6)),
            "farm_well" => Some((9.05, 7.50, 1.05, 1.05, 4.4)),
            "waterwheel" => Some((13.0, 1.75, 0.9, 1.0, 3.2)),
            "waterside_pavilion" => Some((15.2, 13.3, 2.2, 2.2, 4.4)),
            "canal_boat" => Some((11.2, 14.1, 1.3, 1.5, 3.2)),
            _ => None,
        },
        _ => None,
    };

    PixelSceneInput {
        proj,
        time_of_day: world.time_of_day,
        prev_tod: world.prev_tod,
        tod_blend: world.tod_blend,
        weather: world.weather,
        prev_weather: world.prev_weather,
        weather_blend: world.weather_blend,
        elapsed: world.elapsed,
        cutaway: world.roof_cutaway_open,
        cat_awake: world.cat_pet_timer > 0.0,
        hovered_outline,
        fx: world.fx.clone(),
        plots,
        helpers,
        decorations,
    }
}

/// Pure-Rust deferred-lighting pixel diorama renderer with static terrain caching and hibernation.
pub struct PixelRenderer {
    static_key: Option<u64>,
    static_buf: Option<PixelBuf>,
    work_buf: Option<PixelBuf>,
    lighting_scratch: LightingScratch,
    last_fingerprint: Option<u64>,
    skipped_redundant_frames: u64,
}

impl Default for PixelRenderer {
    fn default() -> Self {
        Self::new()
    }
}

impl PixelRenderer {
    pub fn new() -> Self {
        Self {
            static_key: None,
            static_buf: None,
            work_buf: None,
            lighting_scratch: LightingScratch::default(),
            last_fingerprint: None,
            skipped_redundant_frames: 0,
        }
    }

    pub fn skipped_redundant_frames(&self) -> u64 {
        self.skipped_redundant_frames
    }

    pub fn estimated_target_bytes(&self) -> usize {
        self.static_buf.as_ref().map_or(0, PixelBuf::estimated_bytes)
            + self.work_buf.as_ref().map_or(0, PixelBuf::estimated_bytes)
            + self.lighting_scratch.estimated_bytes()
    }

    /// Releases cached G-buffers and scratch memory during view hibernation.
    pub fn release_transient_targets(&mut self) -> usize {
        let reclaimed = self.estimated_target_bytes();
        self.static_key = None;
        self.static_buf = None;
        self.work_buf = None;
        self.lighting_scratch.release();
        self.last_fingerprint = None;
        reclaimed
    }

    pub fn should_skip_frame(&self, input: &PixelSceneInput, width: u32, height: u32) -> bool {
        self.static_buf.is_some() && self.last_fingerprint == Some(input.frame_fingerprint(width.max(16), height.max(16)))
    }

    /// Renders `input` into a crisp nearest-neighbor upscaled `BGRA8` buffer, skipping redundant static frames.
    pub fn render_bgra_if_changed(
        &mut self,
        input: &PixelSceneInput,
        width: u32,
        height: u32,
        mut out_bgra: Vec<u8>,
    ) -> Result<Option<(FrameStats, Vec<u8>)>, String> {
        let w = width.max(16);
        let h = height.max(16);
        let fp = input.frame_fingerprint(w, h);
        if self.static_buf.is_some() && self.last_fingerprint == Some(fp) {
            self.skipped_redundant_frames = self.skipped_redundant_frames.saturating_add(1);
            return Ok(None);
        }

        let t0 = Instant::now();
        let art_w = input.proj.art_w as usize;
        let art_h = input.proj.art_h as usize;

        let s_key = input.static_bake_key();
        let static_cached = self.static_key == Some(s_key) && self.static_buf.as_ref().is_some_and(|b| b.w == art_w && b.h == art_h);

        if !static_cached {
            let mut sb = PixelBuf::new(art_w, art_h);
            let stages: Vec<PlotStage> = input.plots.iter().map(|p| p.stage).collect();
            bake_static_courtyard(&mut sb, &input.proj, input.time_of_day, &stages, input.cutaway);
            self.static_buf = Some(sb);
            self.static_key = Some(s_key);
        }

        let static_ref = self.static_buf.as_ref().expect("static buffer just baked");
        let work = self.work_buf.get_or_insert_with(|| PixelBuf::new(art_w, art_h));
        work.copy_from(static_ref);

        let w_blend = WeatherKind::blend_weights(input.prev_weather, input.weather, input.weather_blend);
        paint_dynamic_sky(
            work,
            &sky_for_tod(input.prev_tod),
            &sky_for_tod(input.time_of_day),
            input.tod_blend,
            w_blend.rain,
            input.elapsed,
        );

        draw_dynamic_world(
            work,
            &input.proj,
            input.time_of_day,
            w_blend,
            input.elapsed,
            input.cat_awake,
            input.hovered_outline,
            &input.plots,
            &input.helpers,
            &input.decorations,
            &input.fx,
        );

        let lights = collect_scene_lights(
            &input.proj,
            input.prev_tod,
            input.time_of_day,
            input.tod_blend,
            w_blend.rain,
            input.elapsed,
            &input.plots,
            &input.helpers,
        );
        let atmo = atmosphere_for_tod(input.prev_tod, input.time_of_day, input.tod_blend, w_blend, input.elapsed);
        let t_shade = Instant::now();
        shade_and_upscale_bgra(work, &atmo, &lights, &mut self.lighting_scratch, w, h, &mut out_bgra);
        let total_ms = t0.elapsed().as_secs_f32() * 1000.0;
        let shade_ms = t_shade.elapsed().as_secs_f32() * 1000.0;

        self.last_fingerprint = Some(fp);
        Ok(Some((
            FrameStats {
                gpu_ms: total_ms - shade_ms,
                readback_ms: shade_ms,
                draw_calls: (input.plots.len() + input.helpers.len() + lights.len()) as u32,
                static_shadow_cached: static_cached,
            },
            out_bgra,
        )))
    }
}

/// Isometric building hit boxes in `(u, v, du, dv, h)` matching the `20.0 × 17.5` Jiangnan water-town architecture.
fn building_iso_box(id: &str, asset: &str) -> (f32, f32, f32, f32, f32) {
    match id {
        "manager" => (0.9, 0.8, 3.0, 2.5, 22.0),
        "skills" => (5.1, 0.9, 2.7, 2.3, 24.0),
        "taskBoard" => (8.4, 3.4, 1.6, 0.9, 16.0),
        "runtimes" => (14.1, 0.9, 2.8, 2.4, 22.0),
        "log" => (15.8, 0.7, 1.3, 1.3, 44.0),
        "agents" => (14.1, 4.5, 2.7, 2.2, 22.0),
        "warehouse" => (17.1, 7.9, 2.3, 2.1, 16.0),
        "shop" => (14.1, 8.1, 1.8, 3.6, 12.0),
        _ if asset.contains("study") => (0.9, 0.8, 3.0, 2.5, 22.0),
        _ if asset.contains("library") => (5.1, 0.9, 2.7, 2.3, 24.0),
        _ if asset.contains("workshop") => (14.1, 0.9, 2.8, 2.4, 22.0),
        _ if asset.contains("guild") => (14.1, 4.5, 2.7, 2.2, 22.0),
        _ if asset.contains("warehouse") => (17.1, 7.9, 2.3, 2.1, 16.0),
        _ if asset.contains("stall") => (14.1, 8.1, 1.8, 3.6, 12.0),
        _ => (8.4, 3.4, 1.6, 0.9, 16.0),
    }
}

/// Exact 2:1 isometric picking across chibi teammates, dynamic farm plots, buildings, and canal bridge.
pub fn pick_pixel(world: &DioramaWorld, nx: f32, ny: f32, aspect: f32) -> DioramaHit {
    let (art_w, art_h) = art_dims_for_aspect(aspect);
    let proj = iso_proj_from_world(world, art_w, art_h);
    let ax = nx.clamp(0.0, 1.0) * art_w as f32;
    let ay = ny.clamp(0.0, 1.0) * art_h as f32;

    // 1. Chibi teammates (front-most first by u + v)
    let mut best_helper: Option<(f32, DioramaHit)> = None;
    for h in &world.helpers {
        let (u, v, elev) = helper_world_to_iso(h.pos.x, h.pos.z);
        let (sx, sy) = proj.iso(u, v, elev + 0.5);
        if (ax - sx as f32).abs() <= 11.0 && ay >= sy as f32 - 26.0 && ay <= sy as f32 + 4.0 {
            let depth = u + v;
            if best_helper.as_ref().is_none_or(|(d, _)| depth > *d) {
                best_helper = Some((
                    depth,
                    DioramaHit::Helper {
                        id: h.id.clone(),
                        name: h.name.clone(),
                        role: h.role.clone(),
                        anim_state: h.rig.state,
                    },
                ));
            }
        }
    }
    if let Some((_, hit)) = best_helper {
        return hit;
    }

    // 1b. Napping calico cat on Study veranda (interactive pettable secret!)
    let (cat_sx, cat_sy) = proj.iso(2.4, 3.85, 11.0);
    if (ax - cat_sx as f32).abs() <= 9.0 && (ay - cat_sy as f32).abs() <= 9.0 {
        return DioramaHit::Prop {
            id: "calico_cat".into(),
            asset: "p_cat".into(),
            label: "庭院三花猫（揉揉肚子）".into(),
            is_lamp: false,
        };
    }

    // 2. Dynamic isometric diamond farm plots
    let (gu_f, gv_f) = proj.screen_to_iso(ax, ay, 6.0);
    let total = world.plots.len().clamp(1, 24);
    for p in world.plots.iter().take(24) {
        let (pu, pv, pdu, pdv) = plot_iso_rect(p.index, total);
        if gu_f >= pu - 0.08 && gu_f <= pu + pdu + 0.08 && gv_f >= pv - 0.08 && gv_f <= pv + pdv + 0.08 {
            return DioramaHit::Plot {
                index: p.index,
                stage: p.stage,
                title: p.title.clone(),
            };
        }
    }

    // 3. Courtyard buildings
    for b in &world.buildings {
        let (bu, bv, bdu, bdv, bh) = building_iso_box(&b.id, &b.asset);
        let (gu, gv) = proj.screen_to_iso(ax, ay, bh);
        if gu >= bu - 0.25 && gu <= bu + bdu + 0.25 && gv >= bv - 0.25 && gv <= bv + bdv + 0.25 {
            return DioramaHit::Building {
                id: b.id.clone(),
                label: b.label.clone(),
                opens: b.opens.clone(),
            };
        }
    }

    // 4. Interactive world toybox landmarks: Farm Well, Waterwheel, Waterside Pavilion, Canal & Boats
    let (gu_c, gv_c) = proj.screen_to_iso(ax, ay, 4.0);
    if (9.0..=10.1).contains(&gu_c) && (7.4..=8.6).contains(&gv_c) {
        return DioramaHit::Prop {
            id: "farm_well".into(),
            asset: "p_well".into(),
            label: "青石水井（打一桶清泉）".into(),
            is_lamp: false,
        };
    }
    if (12.9..=14.0).contains(&gu_c) && (1.6..=2.8).contains(&gv_c) {
        return DioramaHit::Prop {
            id: "waterwheel".into(),
            asset: "p_waterwheel".into(),
            label: "运河水车".into(),
            is_lamp: false,
        };
    }
    if (15.1..=17.6).contains(&gu_c) && (13.2..=15.7).contains(&gv_c) {
        return DioramaHit::Prop {
            id: "waterside_pavilion".into(),
            asset: "p_pavilion".into(),
            label: "临水江南凉亭".into(),
            is_lamp: true,
        };
    }
    if (10.5..=13.5).contains(&gu_c) && (0.2..=17.4).contains(&gv_c) {
        return DioramaHit::Prop {
            id: "canal_boat".into(),
            asset: "p_boat".into(),
            label: "江南运河与乌篷船".into(),
            is_lamp: true,
        };
    }

    DioramaHit::Ground
}

/// Projects urgent plot badges and hovered building plaques into normalized `[0.0, 1.0]` screen space
/// using the EXACT same 2:1 isometric projection as [`PixelRenderer`].
pub fn project_pixel_anchors(world: &DioramaWorld, aspect: f32) -> Vec<ScreenAnchor> {
    let (art_w, art_h) = art_dims_for_aspect(aspect);
    let proj = iso_proj_from_world(world, art_w, art_h);
    let mut out = Vec::new();
    let total = world.plots.len().clamp(1, 24);

    for p in world.plots.iter().take(24) {
        let (badge, tone) = match p.stage {
            PlotStage::Reviewing => ("可收获", "ochre"),
            PlotStage::Asking => ("等你回答", "vermilion"),
            PlotStage::Conflict => ("合并冲突", "vermilion"),
            PlotStage::Failed => ("测试告警", "vermilion"),
            _ => continue,
        };
        let (pu, pv, pdu, pdv) = plot_iso_rect(p.index, total);
        let (sx, sy) = proj.to_norm(pu + pdu * 0.5, pv + pdv * 0.5, 22.0);
        if (0.04..=0.96).contains(&sx) && (0.08..=0.90).contains(&sy) {
            out.push(ScreenAnchor {
                kind: "plot".into(),
                id: format!("plot_{}", p.index),
                label: p.title.clone(),
                badge: badge.into(),
                tone: tone.into(),
                x: (sx * 1000.0).round() / 1000.0,
                y: (sy * 1000.0).round() / 1000.0,
                plot_index: Some(p.index),
                urgent: true,
            });
        }
    }

    if let Some(DioramaHit::Building { id, label, .. }) = &world.hovered
        && let Some(b) = world.buildings.iter().find(|b| &b.id == id)
        && world.focused_building.as_deref() != Some(b.id.as_str())
    {
        let (bu, bv, bdu, bdv, bh) = building_iso_box(&b.id, &b.asset);
        let (sx, sy) = proj.to_norm(bu + bdu * 0.5, bv + bdv * 0.5, bh + 18.0);
        if (0.04..=0.96).contains(&sx) && (0.08..=0.90).contains(&sy) {
            let badge = if is_cutaway_building(&b.asset) {
                "点击掀顶参观"
            } else {
                "点击查看"
            };
            out.push(ScreenAnchor {
                kind: "building".into(),
                id: b.id.clone(),
                label: label.clone(),
                badge: badge.into(),
                tone: "indigo".into(),
                x: (sx * 1000.0).round() / 1000.0,
                y: (sy * 1000.0).round() / 1000.0,
                plot_index: None,
                urgent: false,
            });
        }
    }

    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::asset::default_jiangnan_scene;

    #[test]
    fn pixel_renderer_renders_all_four_moods_and_skips_redundant_frames() {
        let mut world = DioramaWorld::from_scene(default_jiangnan_scene(), 16.0);
        let mut renderer = PixelRenderer::new();

        for tod in [TimeOfDay::Dawn, TimeOfDay::Noon, TimeOfDay::Dusk, TimeOfDay::Night] {
            world.set_time_of_day(tod, true);
            world.elapsed = 3.2;
            let input = prepare_pixel_input(&world, 16.0 / 9.0);
            let (stats, bgra) = renderer
                .render_bgra_if_changed(&input, 480, 270, Vec::new())
                .expect("render ok")
                .expect("fresh frame");
            assert_eq!(bgra.len(), 480 * 270 * 4);
            assert!(bgra.chunks_exact(4).any(|px| px[0] != 0 || px[1] != 0 || px[2] != 0));
            assert!(stats.draw_calls > 0);
        }

        // Identical static frame skips completely
        let input = prepare_pixel_input(&world, 16.0 / 9.0);
        assert!(renderer.should_skip_frame(&input, 480, 270));
        assert!(renderer.render_bgra_if_changed(&input, 480, 270, Vec::new()).unwrap().is_none());
        assert_eq!(renderer.skipped_redundant_frames(), 1);

        // Hibernation reclaims all cached pixel buffers cleanly
        let bytes = renderer.estimated_target_bytes();
        assert!(bytes > 0);
        assert_eq!(renderer.release_transient_targets(), bytes);
        assert_eq!(renderer.estimated_target_bytes(), 0);
    }

    #[test]
    fn pixel_picking_and_anchor_projection_align_on_plots() {
        let mut world = DioramaWorld::from_scene(default_jiangnan_scene(), 16.0);
        world.camera.set_preset(crate::camera::CameraPreset::Village, true);
        let aspect = 16.0 / 9.0;
        let (art_w, art_h) = art_dims_for_aspect(aspect);
        let proj = iso_proj_from_world(&world, art_w, art_h);
        let anchors = project_pixel_anchors(&world, aspect);
        assert!(!anchors.is_empty(), "demo world has urgent Reviewing/Asking plots");

        world.helpers.clear();
        let (pu, pv, pdu, pdv) = plot_iso_rect(0, world.plots.len());
        let (nx, ny) = proj.to_norm(pu + pdu * 0.5, pv + pdv * 0.5, 6.0);
        let hit = pick_pixel(&world, nx, ny, aspect);
        assert!(matches!(hit, DioramaHit::Plot { index: 0, .. }), "expected plot 0, got {hit:?}");
    }

    #[test]
    fn four_directional_animal_sprites_render_distinct_front_back_left_right_poses() {
        use crate::rig::PuppetAnimState;
        use sprites::{Facing, Species, draw_animal_helper};

        assert_eq!(Facing::from_world_dir(0.0, 1.0, PuppetAnimState::Walk), Facing::Front);
        assert_eq!(Facing::from_world_dir(-0.8, -0.8, PuppetAnimState::Walk), Facing::Back);
        assert_eq!(Facing::from_world_dir(1.0, 0.0, PuppetAnimState::Walk), Facing::Right);
        assert_eq!(Facing::from_world_dir(-1.0, 0.0, PuppetAnimState::Walk), Facing::Left);

        let mut bufs = Vec::new();
        for (dx, dz) in [(0.0_f32, 1.0_f32), (-0.8, -0.8), (1.0, 0.0), (-1.0, 0.0)] {
            let mut pb = PixelBuf::new(40, 40);
            draw_animal_helper(&mut pb, 20, 32, 1000, Species::Fox, PuppetAnimState::Walk, 0.25, 1.0, dx, dz, false, false);
            bufs.push(pb.albedo);
        }
        assert_ne!(bufs[0], bufs[1], "Front and Back views must differ");
        assert_ne!(bufs[0], bufs[2], "Front and Right side-profile views must differ");
        assert_ne!(bufs[2], bufs[3], "Left and Right side-profile views must differ");
    }
}
