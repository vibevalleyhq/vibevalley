//! Behavioral animation state machine for courtyard chibi teammates.

use crate::world::PlotStage;
use serde::{Deserialize, Serialize};
use std::f32::consts::PI;

/// Helper behavioral animation states mapped from live plot / session stages.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum PuppetAnimState {
    Idle,
    Walk,
    TendCrop,
    WaveAsk,
    Celebrate,
}

impl PuppetAnimState {
    pub fn label(self) -> &'static str {
        match self {
            PuppetAnimState::Idle => "歇息",
            PuppetAnimState::Walk => "巡游",
            PuppetAnimState::TendCrop => "照料农田",
            PuppetAnimState::WaveAsk => "挥手询问",
            PuppetAnimState::Celebrate => "丰收欢呼",
        }
    }

    /// Maps an assigned farm plot's workflow stage to the helper's expressive action state.
    pub fn for_plot_stage(stage: PlotStage) -> Self {
        match stage {
            PlotStage::Asking | PlotStage::Conflict | PlotStage::Failed => PuppetAnimState::WaveAsk,
            PlotStage::Reviewing | PlotStage::Flowering => PuppetAnimState::Celebrate,
            PlotStage::Seeded | PlotStage::Sprout | PlotStage::Leafy | PlotStage::Weeds => PuppetAnimState::TendCrop,
            PlotStage::Empty => PuppetAnimState::Idle,
        }
    }
}

/// Per-helper animation controller with smooth state blending, stride phase,
/// and a spring-driven celebratory bounce/spin.
#[derive(Clone, Debug)]
pub struct PuppetRig {
    pub state: PuppetAnimState,
    pub prev_state: PuppetAnimState,
    pub state_blend: f32,
    pub phase: f32,
    pub stride_phase: f32,
    pub facing_sign: f32,
    pub flip_angle_rad: f32,
    pub flip_target_rad: f32,
    pub flip_vel: f32,
    pub tail_angle: f32,
    pub tail_vel: f32,
    pub seed: f32,
}

impl PuppetRig {
    pub fn new(initial: PuppetAnimState, seed: f32) -> Self {
        Self {
            state: initial,
            prev_state: initial,
            state_blend: 1.0,
            phase: seed * 1.7,
            stride_phase: 0.0,
            facing_sign: 1.0,
            flip_angle_rad: 0.0,
            flip_target_rad: 0.0,
            flip_vel: 0.0,
            tail_angle: 0.0,
            tail_vel: 0.0,
            seed,
        }
    }

    pub fn set_state(&mut self, next: PuppetAnimState) {
        if self.state == next {
            return;
        }
        self.prev_state = self.state;
        self.state = next;
        self.state_blend = 0.0;
    }

    pub fn set_facing_dir(&mut self, dx: f32) {
        if dx > 0.08 && self.facing_sign < 0.0 {
            self.facing_sign = 1.0;
            self.tail_vel += 3.5;
        } else if dx < -0.08 && self.facing_sign > 0.0 {
            self.facing_sign = -1.0;
            self.tail_vel -= 3.5;
        }
    }

    pub fn trigger_cardboard_flip(&mut self) {
        self.flip_angle_rad = -PI;
        self.flip_target_rad = 0.0;
        self.flip_vel = 5.2;
        self.tail_vel += 6.0;
    }

    pub fn step(&mut self, dt: f32, walk_speed: f32) {
        let dt = dt.min(0.05);
        self.phase += dt;

        if self.state_blend < 1.0 {
            self.state_blend = (self.state_blend + dt / 0.24).min(1.0);
        }

        if walk_speed > 0.02 {
            self.stride_phase += dt * (7.5 + walk_speed * 2.8);
        } else {
            let target_stride = (self.stride_phase / PI).round() * PI;
            self.stride_phase += (target_stride - self.stride_phase) * (dt * 7.0).min(1.0);
        }

        let flip_stiffness = 210.0;
        let flip_damping = 19.5;
        for _ in 0..2 {
            let h = dt * 0.5;
            let acc = (self.flip_target_rad - self.flip_angle_rad) * flip_stiffness - self.flip_vel * flip_damping;
            self.flip_vel += acc * h;
            self.flip_angle_rad += self.flip_vel * h;
        }
        if (self.flip_target_rad - self.flip_angle_rad).abs() < 0.002 && self.flip_vel.abs() < 0.01 {
            self.flip_angle_rad = self.flip_target_rad;
            self.flip_vel = 0.0;
        }

        let tail_target = match self.state {
            PuppetAnimState::Walk => (self.stride_phase - 0.65).sin() * 0.42,
            PuppetAnimState::Celebrate => (self.phase * 12.5 + self.seed).sin() * 0.52,
            PuppetAnimState::WaveAsk => (self.phase * 7.5 + self.seed).sin() * 0.34,
            PuppetAnimState::TendCrop => (self.phase * 5.2 + self.seed).sin() * 0.28,
            PuppetAnimState::Idle => (self.phase * 2.4 + self.seed).sin() * 0.20,
        };
        let tail_k = 95.0;
        let tail_c = 11.5;
        let t_acc = (tail_target - self.tail_angle) * tail_k - self.tail_vel * tail_c;
        self.tail_vel += t_acc * dt;
        self.tail_angle += self.tail_vel * dt;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn puppet_rig_blends_states_and_executes_flip_spring() {
        let mut rig = PuppetRig::new(PuppetAnimState::Idle, 1.0);
        rig.set_state(PuppetAnimState::Walk);
        rig.trigger_cardboard_flip();
        assert!(rig.flip_angle_rad.abs() > 2.5);

        for _ in 0..90 {
            rig.step(1.0 / 60.0, 1.15);
        }
        assert!(rig.state_blend >= 0.99);
        assert!(rig.flip_angle_rad.abs() < 0.05);
        assert!(rig.stride_phase > 1.0);
    }
}
