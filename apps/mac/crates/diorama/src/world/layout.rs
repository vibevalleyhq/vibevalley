use crate::asset::SceneSpec;
use crate::math::Vec3;
use crate::nav::{LandZone, is_in_canal, land_zone_at};
use crate::rig::{PuppetAnimState, PuppetRig};
use crate::spring::FlapSpring;

use super::types::{BuildingState, HelperState, PlotStage, PlotState, PropState};

/// Computes responsive dry-land plot centers and sizes inside `LandZone::WestFarm` for `9..=24` beds.
pub(super) fn village_plot_grid(total_plots: usize) -> Vec<([f32; 3], [f32; 2])> {
    let count = total_plots.clamp(9, 24);
    let mut out = Vec::with_capacity(count);
    let push_row_major = |out: &mut Vec<([f32; 3], [f32; 2])>, xs: &[f32], zs: &[f32], size: [f32; 2]| {
        for &z in zs {
            for &x in xs {
                if out.len() >= count {
                    return;
                }
                debug_assert!(
                    land_zone_at(x, z) == LandZone::WestFarm && !is_in_canal(x, z),
                    "village plot ({x}, {z}) must sit on dry WestFarm land"
                );
                out.push(([x, 0.0, z], size));
            }
        }
    };

    if count <= 9 {
        let xs = [-6.1, -4.45, -2.8];
        let zs = [-2.5, -0.75, 1.0];
        push_row_major(&mut out, &xs, &zs, [1.26, 1.06]);
    } else if count <= 15 {
        let xs = [-6.1, -4.45, -2.8];
        let rows = count.div_ceil(3).clamp(1, 5);
        let zs: Vec<f32> = (0..rows)
            .map(|r| {
                let t = if rows > 1 { r as f32 / (rows - 1) as f32 } else { 0.5 };
                -2.85 + (3.55 - (-2.85)) * t
            })
            .collect();
        push_row_major(&mut out, &xs, &zs, [1.20, 0.96]);
    } else {
        let xs = [-6.45, -5.15, -3.85, -2.55];
        let rows = count.div_ceil(4).clamp(1, 6);
        let zs: Vec<f32> = (0..rows)
            .map(|r| {
                let t = if rows > 1 { r as f32 / (rows - 1) as f32 } else { 0.5 };
                -2.95 + (4.10 - (-2.95)) * t
            })
            .collect();
        push_row_major(&mut out, &xs, &zs, [1.04, 0.88]);
    }
    out
}

const DEMO_STAGES: [(PlotStage, &str); 9] = [
    (PlotStage::Reviewing, "#104 OAuth Token Refresh"),
    (PlotStage::Leafy, "#108 Metal 5-Pass Pipeline"),
    (PlotStage::Asking, "#112 Clarify Retry Backoff"),
    (PlotStage::Flowering, "#115 Live Board Shortcuts"),
    (PlotStage::Sprout, "#118 Cut-Edge Ribbon Mesh"),
    (PlotStage::Failed, "#121 Fix Flaky Shadow Bias"),
    (PlotStage::Empty, "闲置扩展地 #7"),
    (PlotStage::Seeded, "#124 Paper Foley Tuning"),
    (PlotStage::Empty, "闲置扩展地 #9"),
];

pub(super) fn build_scene_entities(scene: &SceneSpec) -> (Vec<PlotState>, Vec<BuildingState>, Vec<PropState>, Vec<HelperState>) {
    let plots: Vec<PlotState> = scene
        .plots
        .iter()
        .enumerate()
        .map(|(i, p)| {
            let (stage, title) = DEMO_STAGES[i % DEMO_STAGES.len()];
            let mut crop_spring = FlapSpring::new(0.0, i as f32 * 0.9, 0.025);
            crop_spring.fold_down_and_rise(0.15 + i as f32 * 0.055);
            let mut sign_spring = FlapSpring::new(0.0, i as f32 * 1.3 + 0.5, 0.045);
            sign_spring.fold_down_and_rise(0.25 + i as f32 * 0.055);
            PlotState {
                index: p.index,
                pos: Vec3::new(p.pos[0], p.pos[1], p.pos[2]),
                size: p.size,
                stage,
                title: title.into(),
                crop_spring,
                sign_spring,
                locked: false,
            }
        })
        .collect();

    let buildings: Vec<BuildingState> = scene
        .buildings
        .iter()
        .enumerate()
        .map(|(i, b)| {
            let mut spring = FlapSpring::new(0.0, i as f32 * 0.6, 0.0);
            spring.fold_down_and_rise(0.04 + i as f32 * 0.04);
            BuildingState {
                id: b.id.clone(),
                label: b.label.clone(),
                opens: b.opens.clone(),
                asset: b.asset.clone(),
                pos: Vec3::new(b.pos[0], b.pos[1], b.pos[2]),
                scale: b.scale,
                yaw_rad: b.yaw_deg.to_radians(),
                spring,
                is_dynamic: false,
            }
        })
        .collect();

    let props: Vec<PropState> = scene
        .props
        .iter()
        .enumerate()
        .map(|(i, p)| {
            let mut spring = FlapSpring::new(0.0, i as f32 * 1.1, if p.is_lamp { 0.0 } else { 0.035 });
            spring.fold_down_and_rise(0.08 + i as f32 * 0.025);
            PropState {
                id: format!("base_prop_{i}"),
                asset: p.asset.clone(),
                pos: Vec3::new(p.pos[0], p.pos[1], p.pos[2]),
                scale: p.scale,
                yaw_rad: p.yaw_deg.to_radians(),
                is_lamp: p.is_lamp || p.asset.contains("lantern"),
                spring,
                is_dynamic: false,
            }
        })
        .collect();

    let helpers: Vec<HelperState> = scene
        .helpers
        .iter()
        .enumerate()
        .map(|(i, h)| {
            let p = if !scene.plots.is_empty() {
                let base_plot = &scene.plots[h.home_plot % scene.plots.len()];
                Vec3::new(base_plot.pos[0] + 0.72, 0.0, base_plot.pos[2] + 0.95)
            } else {
                Vec3::new(-1.5 + i as f32 * 0.7, 0.0, 1.5)
            };
            let mut spring = FlapSpring::new(0.0, i as f32 * 0.7, 0.018);
            spring.fold_down_and_rise(0.32 + i as f32 * 0.06);
            let init_state = plots
                .get(h.home_plot % plots.len().max(1))
                .map(|pl| PuppetAnimState::for_plot_stage(pl.stage))
                .unwrap_or(PuppetAnimState::Idle);
            HelperState {
                id: h.id.clone(),
                name: h.name.clone(),
                role: h.role.clone(),
                asset: h.asset.clone(),
                home_plot: h.home_plot,
                default_spot: h.default_spot.clone(),
                pos: p,
                target_pos: p,
                path: Vec::new(),
                going_to_building: i % 2 == 0,
                yaw_rad: 0.0,
                yaw_vel: 0.0,
                slope_pitch: 0.0,
                scale: 1.02,
                wait_timer: 1.5 + i as f32 * 1.2,
                celebrate_timer: 0.0,
                walk_phase: 0.0,
                spring,
                rig: PuppetRig::new(init_state, 0.7 + i as f32 * 1.37),
                is_dynamic: false,
            }
        })
        .collect();

    (plots, buildings, props, helpers)
}
