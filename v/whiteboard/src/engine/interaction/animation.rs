use std::collections::BTreeSet;

use crate::engine::codec::{WhiteboardEntry, merge_live_presences};
use crate::engine::geometry::{Camera, MAX_ZOOM, MIN_ZOOM};
use crate::engine::model::{BoardDoc, ElementId, ElementKind, Presence, PresenceViewport};
use crate::engine::ops::apply_remote_entries;

use super::WhiteboardController;
use super::types::{AnimatedPresencePose, AnimationStepResult, ControllerEffect, ElementAppearState, PresenceGlide};

const POSE_EPS: f64 = 0.4;
const ZOOM_EPS: f64 = 0.002;
const STAGGER_STEP_SECS: f32 = 0.095;
const MAX_STAGGER_SPAN_SECS: f32 = 1.10;
const POP_IN_DURATION_SECS: f32 = 0.38;
const STROKE_REVEAL_DURATION_SECS: f32 = 0.44;
const PRESENCE_GLIDE_DURATION_SECS: f64 = 0.28;

/// Smooth cubic ease-out curve mapping `t` in `[0, 1]` to `[0, 1]`.
pub fn ease_out_cubic(t: f32) -> f32 {
    let t = t.clamp(0.0, 1.0);
    1.0 - (1.0 - t).powi(3)
}

/// Gentle spring pop-in curve mapping `t` in `[0, 1]` from `0.0` to `1.0` with a subtle settle overshoot.
pub fn ease_out_spring(t: f32) -> f32 {
    let t = t.clamp(0.0, 1.0);
    if t <= 0.0 {
        return 0.0;
    }
    if t >= 1.0 {
        return 1.0;
    }
    let c1 = 1.15_f32;
    let c3 = c1 + 1.0;
    let u = t - 1.0;
    1.0 + c3 * u * u * u + c1 * u * u
}

fn ease_out_cubic_f64(t: f64) -> f64 {
    let t = t.clamp(0.0, 1.0);
    1.0 - (1.0 - t).powi(3)
}

impl WhiteboardController {
    pub fn cancel_follow(&mut self, effects: &mut Vec<ControllerEffect>) -> bool {
        self.camera_target = None;
        if self.follow_actor.take().is_some() {
            effects.push(ControllerEffect::FollowChanged(None));
            true
        } else {
            false
        }
    }

    /// Pans the camera to `target` (e.g. from minimap click/drag). When `animate` is true and
    /// `smooth_animations` is enabled, glides smoothly via `camera_target`; otherwise snaps immediately.
    pub fn pan_camera_to(&mut self, target: Camera, animate: bool) -> Vec<ControllerEffect> {
        let mut effects = Vec::new();
        self.mark_user_moved_camera();
        self.cancel_follow(&mut effects);
        if animate && self.smooth_animations && !camera_close(self.camera, target) {
            self.camera_target = Some(target);
        } else {
            self.camera = target;
            self.camera_target = None;
            effects.push(ControllerEffect::ViewportChanged { zoom: self.camera.zoom });
        }
        effects
    }

    pub fn displayed_pose(&self, p: &Presence) -> AnimatedPresencePose {
        self.presence_poses
            .get(&p.id)
            .copied()
            .unwrap_or_else(|| AnimatedPresencePose::from_presence(p))
    }

    pub fn compute_follow_camera(&self, p: &Presence) -> Camera {
        let vw = self.viewport_size.0.max(120.0);
        let vh = self.viewport_size.1.max(120.0);
        if let Some(vp) = p.viewport
            && let Some(rect) = vp.rect()
        {
            let mut cam = self.camera;
            let max_zoom = vp.zoom.filter(|z| z.is_finite() && *z > 0.0).map_or(2.0, |z| z.clamp(MIN_ZOOM, MAX_ZOOM));
            cam.fit_bounds(rect, vw, vh, 24.0, max_zoom);
            return cam;
        }
        if let Some(rect) = p.region_rect() {
            let mut cam = self.camera;
            let max_zoom = cam.zoom.clamp(MIN_ZOOM, MAX_ZOOM);
            if rect.w * max_zoom > (vw - 96.0).max(40.0) || rect.h * max_zoom > (vh - 96.0).max(40.0) {
                cam.fit_bounds(rect, vw, vh, 48.0, max_zoom);
            } else {
                let c = rect.center();
                cam.pan_x = vw * 0.5 - c.x * cam.zoom;
                cam.pan_y = vh * 0.5 - c.y * cam.zoom;
            }
            return cam;
        }
        let mut cam = self.camera;
        if let Some(vp) = p.viewport
            && let Some(z) = vp.zoom.filter(|z| z.is_finite() && *z > 0.0)
        {
            cam.zoom = z.clamp(MIN_ZOOM, MAX_ZOOM);
        }
        let focus = p.focus_point();
        cam.pan_x = vw * 0.5 - focus.x * cam.zoom;
        cam.pan_y = vh * 0.5 - focus.y * cam.zoom;
        cam
    }

    pub fn sync_presence_targets(&mut self, instant: bool) {
        let active_ids: BTreeSet<&str> = self.doc.presences.iter().map(|p| p.id.as_str()).collect();
        self.presence_poses.retain(|id, _| active_ids.contains(id.as_str()));
        self.presence_glides.retain(|id, _| active_ids.contains(id.as_str()));
        for p in &self.doc.presences {
            let target = AnimatedPresencePose::from_presence(p);
            if instant {
                self.presence_poses.insert(p.id.clone(), target);
                self.presence_glides.remove(&p.id);
                continue;
            }
            match self.presence_poses.get(&p.id).copied() {
                None => {
                    // Initial spawn of a collaborator cursor snaps cleanly without gliding from (0, 0).
                    self.presence_poses.insert(p.id.clone(), target);
                }
                Some(current) => {
                    if let Some(existing) = self.presence_glides.get(&p.id)
                        && pose_close(existing.to, target)
                    {
                        continue;
                    }
                    if pose_close(current, target) {
                        self.presence_poses.insert(p.id.clone(), target);
                        self.presence_glides.remove(&p.id);
                    } else {
                        self.presence_glides.insert(
                            p.id.clone(),
                            PresenceGlide {
                                from: current,
                                to: target,
                                elapsed: 0.0,
                                duration: PRESENCE_GLIDE_DURATION_SECS,
                            },
                        );
                    }
                }
            }
        }
    }

    pub fn needs_animation(&self) -> bool {
        self.camera_target.is_some() || !self.element_appear.is_empty() || !self.presence_glides.is_empty()
    }

    pub fn step_animations(&mut self, dt_secs: f64, instant: bool) -> AnimationStepResult {
        let dt = dt_secs.clamp(0.001, 0.1);
        let alpha_cam = if instant { 1.0 } else { (1.0 - (-dt / 0.10).exp()).clamp(0.08, 1.0) };

        let mut presence_moved = false;
        if instant {
            if !self.element_appear.is_empty() {
                self.element_appear.clear();
                presence_moved = true;
            }
            if !self.presence_glides.is_empty() {
                for (id, glide) in self.presence_glides.drain() {
                    self.presence_poses.insert(id, glide.to);
                }
                presence_moved = true;
            }
            for p in &self.doc.presences {
                let target = AnimatedPresencePose::from_presence(p);
                let entry = self.presence_poses.entry(p.id.clone()).or_insert(target);
                if !pose_close(*entry, target) {
                    *entry = target;
                    presence_moved = true;
                }
            }
        } else {
            if !self.element_appear.is_empty() {
                let dt_f32 = dt as f32;
                for state in self.element_appear.values_mut() {
                    if state.advance(dt_f32) {
                        presence_moved = true;
                    }
                }
                self.element_appear.retain(|_, state| !state.is_finished());
            }

            if !self.presence_glides.is_empty() {
                let mut settled_ids = Vec::new();
                for (id, glide) in &mut self.presence_glides {
                    glide.elapsed += dt;
                    let raw_t = (glide.elapsed / glide.duration).clamp(0.0, 1.0);
                    let eased = ease_out_cubic_f64(raw_t);
                    let next = if raw_t >= 1.0 { glide.to } else { lerp_pose(glide.from, glide.to, eased) };
                    let settled = raw_t >= 1.0 || pose_close(next, glide.to);
                    self.presence_poses.insert(id.clone(), if settled { glide.to } else { next });
                    if settled {
                        settled_ids.push(id.clone());
                    }
                    presence_moved = true;
                }
                for id in settled_ids {
                    self.presence_glides.remove(&id);
                }
            }
        }

        let mut camera_moved = false;
        if let Some(target_cam) = self.camera_target {
            if instant || camera_close(self.camera, target_cam) {
                if !camera_close(self.camera, target_cam) {
                    camera_moved = true;
                }
                self.camera = target_cam;
                self.camera_target = None;
            } else {
                let next = lerp_camera(self.camera, target_cam, alpha_cam);
                if camera_close(next, target_cam) {
                    self.camera = target_cam;
                    self.camera_target = None;
                } else {
                    self.camera = next;
                }
                camera_moved = true;
            }
        }

        AnimationStepResult {
            presence_moved,
            camera_moved,
            still_animating: self.needs_animation(),
        }
    }

    pub(super) fn sync_follow_camera(&mut self, effects: &mut Vec<ControllerEffect>) {
        let Some(actor) = self.follow_actor.clone() else {
            return;
        };
        let found = self.doc.presences.iter().find(|p| p.id == actor || p.name == actor).cloned();
        match found {
            Some(p) => {
                let target = self.compute_follow_camera(&p);
                if camera_close(self.camera, target) {
                    self.camera_target = None;
                } else if self.smooth_animations {
                    self.camera_target = Some(target);
                } else {
                    self.camera = target;
                    self.camera_target = None;
                    effects.push(ControllerEffect::ViewportChanged { zoom: self.camera.zoom });
                }
            }
            None => {
                self.follow_actor = None;
                self.camera_target = None;
                effects.push(ControllerEffect::FollowChanged(None));
            }
        }
    }

    pub fn apply_live_presences(&mut self, store_presences: &[Presence], live: Vec<Presence>) -> Vec<ControllerEffect> {
        self.doc.presences = store_presences.to_vec();
        merge_live_presences(&mut self.doc, live);
        self.sync_presence_targets(!self.smooth_animations);
        let mut effects = Vec::new();
        self.sync_follow_camera(&mut effects);
        effects
    }

    pub fn set_viewport_size(&mut self, w: f64, h: f64) {
        self.viewport_size = (w.max(120.0), h.max(120.0));
        if !self.user_moved_camera
            && !self.doc.elements.is_empty()
            && let Some(bounds) = self.doc.content_bounds()
        {
            self.camera.fit_bounds(bounds, self.viewport_size.0, self.viewport_size.1, 68.0, 1.0);
        } else if let Some(actor) = self.follow_actor.as_deref()
            && let Some(p) = self.doc.presences.iter().find(|p| p.id == actor || p.name == actor).cloned()
        {
            let target = self.compute_follow_camera(&p);
            if self.smooth_animations {
                self.camera_target = Some(target);
            } else {
                self.camera = target;
                self.camera_target = None;
            }
        }
    }

    pub fn apply_remote_snapshot(&mut self, next_doc: BoardDoc) -> Vec<ControllerEffect> {
        // Keep active local tool, camera, and selection intact while updating remote elements.
        // Initial mount loads and full snapshot replacements never flash entrance animations.
        self.doc = next_doc;
        self.element_appear.clear();
        self.camera_target = None;
        let existing: BTreeSet<ElementId> = self.doc.elements.iter().map(|e| e.id.clone()).collect();
        self.selection.retain(|id| existing.contains(id));
        if self.hovered.as_ref().is_some_and(|id| !existing.contains(id)) {
            self.hovered = None;
        }
        self.rebuild_index();
        self.sync_presence_targets(!self.smooth_animations);

        let mut effects = Vec::new();
        if !self.user_moved_camera
            && !self.doc.elements.is_empty()
            && let Some(bounds) = self.doc.content_bounds()
        {
            self.camera.fit_bounds(bounds, self.viewport_size.0, self.viewport_size.1, 68.0, 1.0);
            effects.push(ControllerEffect::ViewportChanged { zoom: self.camera.zoom });
        }
        self.sync_follow_camera(&mut effects);
        effects
    }

    pub fn apply_remote_delta(&mut self, updated: &[WhiteboardEntry], deleted: &[String], seq: i64) -> Vec<ControllerEffect> {
        let prev_ids: BTreeSet<ElementId> = self.doc.elements.iter().map(|e| e.id.clone()).collect();
        let removed = apply_remote_entries(&mut self.doc, updated, deleted, seq);
        let had_removals = !removed.is_empty();
        if had_removals {
            let rem_set: BTreeSet<ElementId> = removed.into_iter().collect();
            self.selection.retain(|id| !rem_set.contains(id));
            if self.hovered.as_ref().is_some_and(|id| rem_set.contains(id)) {
                self.hovered = None;
            }
            self.element_appear.retain(|id, _| !rem_set.contains(id));
        }
        if self.smooth_animations {
            let new_elements: Vec<(ElementId, bool)> = self
                .doc
                .elements
                .iter()
                .filter(|el| !prev_ids.contains(&el.id))
                .map(|el| {
                    let is_stroke = matches!(el.kind, ElementKind::Arrow { .. } | ElementKind::Path { .. });
                    (el.id.clone(), is_stroke)
                })
                .collect();
            let count = new_elements.len();
            let stagger_step = if count > 1 {
                STAGGER_STEP_SECS.min(MAX_STAGGER_SPAN_SECS / (count - 1) as f32)
            } else {
                0.0
            };
            for (idx, (id, is_stroke)) in new_elements.into_iter().enumerate() {
                let delay = idx as f32 * stagger_step;
                let duration = if is_stroke { STROKE_REVEAL_DURATION_SECS } else { POP_IN_DURATION_SECS };
                self.element_appear.insert(id, ElementAppearState::new(delay, duration));
            }
        }
        self.rebuild_index();
        let new_bounds = self
            .doc
            .elements
            .iter()
            .filter(|el| !prev_ids.contains(&el.id) && !matches!(el.kind, ElementKind::Arrow { .. }))
            .map(|el| el.visual_bbox(&self.lookup))
            .reduce(|a, b| a.union(b));
        let new_count = self.doc.elements.iter().filter(|el| !prev_ids.contains(&el.id)).count();
        self.sync_presence_targets(!self.smooth_animations);
        let mut effects = Vec::new();
        if !self.user_moved_camera
            && self.follow_actor.is_none()
            && !self.doc.elements.is_empty()
            && let Some(all_bounds) = self.doc.content_bounds()
        {
            let mut target = self.camera;
            if self.smooth_animations
                && !had_removals
                && (1..=6).contains(&new_count)
                && let Some(focus) = new_bounds
            {
                target.fit_bounds(focus, self.viewport_size.0, self.viewport_size.1, 160.0, 0.92);
            } else {
                target.fit_bounds(all_bounds, self.viewport_size.0, self.viewport_size.1, 68.0, 1.0);
            }
            if !camera_close(self.camera, target) {
                if self.smooth_animations {
                    self.camera_target = Some(target);
                } else {
                    self.camera = target;
                    effects.push(ControllerEffect::ViewportChanged { zoom: self.camera.zoom });
                }
            }
        }
        self.sync_follow_camera(&mut effects);
        effects
    }
}

fn lerp_f64(a: f64, b: f64, alpha: f64) -> f64 {
    a + (b - a) * alpha
}

fn opt_f64_close(a: Option<f64>, b: Option<f64>, eps: f64) -> bool {
    match (a, b) {
        (None, None) => true,
        (Some(x), Some(y)) => (x - y).abs() <= eps,
        _ => false,
    }
}

fn lerp_opt_f64(a: Option<f64>, b: Option<f64>, alpha: f64) -> Option<f64> {
    match (a, b) {
        (Some(x), Some(y)) => Some(lerp_f64(x, y, alpha)),
        (_, target) => target,
    }
}

fn viewport_close(a: Option<PresenceViewport>, b: Option<PresenceViewport>) -> bool {
    match (a, b) {
        (None, None) => true,
        (Some(va), Some(vb)) => {
            (va.x - vb.x).abs() <= POSE_EPS
                && (va.y - vb.y).abs() <= POSE_EPS
                && (va.w - vb.w).abs() <= POSE_EPS
                && (va.h - vb.h).abs() <= POSE_EPS
                && opt_f64_close(va.zoom, vb.zoom, ZOOM_EPS)
        }
        _ => false,
    }
}

fn lerp_viewport(a: Option<PresenceViewport>, b: Option<PresenceViewport>, alpha: f64) -> Option<PresenceViewport> {
    match (a, b) {
        (Some(va), Some(vb)) => Some(PresenceViewport {
            x: lerp_f64(va.x, vb.x, alpha),
            y: lerp_f64(va.y, vb.y, alpha),
            w: lerp_f64(va.w, vb.w, alpha),
            h: lerp_f64(va.h, vb.h, alpha),
            zoom: lerp_opt_f64(va.zoom, vb.zoom, alpha),
        }),
        (_, target) => target,
    }
}

fn pose_close(a: AnimatedPresencePose, b: AnimatedPresencePose) -> bool {
    (a.x - b.x).abs() <= POSE_EPS
        && (a.y - b.y).abs() <= POSE_EPS
        && opt_f64_close(a.w, b.w, POSE_EPS)
        && opt_f64_close(a.h, b.h, POSE_EPS)
        && viewport_close(a.viewport, b.viewport)
}

fn lerp_pose(a: AnimatedPresencePose, b: AnimatedPresencePose, alpha: f64) -> AnimatedPresencePose {
    AnimatedPresencePose {
        x: lerp_f64(a.x, b.x, alpha),
        y: lerp_f64(a.y, b.y, alpha),
        w: lerp_opt_f64(a.w, b.w, alpha),
        h: lerp_opt_f64(a.h, b.h, alpha),
        viewport: lerp_viewport(a.viewport, b.viewport, alpha),
    }
}

pub(super) fn camera_close(a: Camera, b: Camera) -> bool {
    (a.pan_x - b.pan_x).abs() <= 0.5 && (a.pan_y - b.pan_y).abs() <= 0.5 && (a.zoom - b.zoom).abs() <= ZOOM_EPS
}

fn lerp_camera(a: Camera, b: Camera, alpha: f64) -> Camera {
    Camera {
        pan_x: lerp_f64(a.pan_x, b.pan_x, alpha),
        pan_y: lerp_f64(a.pan_y, b.pan_y, alpha),
        zoom: lerp_f64(a.zoom, b.zoom, alpha).clamp(MIN_ZOOM, MAX_ZOOM),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::engine::codec::{WhiteboardEntryKind, encode_element_write};
    use crate::engine::model::{
        ArrowCurve, ArrowEndpoint, ArrowHead, ElementRecord, InkMode, Point2, PresenceColor, PresenceKind, ShapeKind, StrokePoint, StrokeStyle, TextAlign,
        WbFill,
    };
    use crate::engine::paint::{FramePaintInput, paint_board_frame};
    use nsh_core::canvas::CanvasOp;

    fn make_shape(id: &str, x: f64, y: f64) -> ElementRecord {
        ElementRecord {
            id: ElementId::new(id),
            rev: 1,
            parent_id: None,
            group_id: None,
            z: 0,
            locked: false,
            rotation_deg: 0.0,
            opacity: 1.0,
            kind: ElementKind::Shape {
                x,
                y,
                w: 180.0,
                h: 96.0,
                shape: ShapeKind::Rect,
                title: id.to_owned(),
                body: String::new(),
                fill: WbFill::Sun,
                stroke: None,
                stroke_style: StrokeStyle::Solid,
                corner_radius: None,
                sticker: None,
                sticker_svg: None,
                badge: None,
                align: TextAlign::Center,
            },
            extra: Default::default(),
        }
    }

    fn make_arrow(id: &str, from: Point2, to: Point2) -> ElementRecord {
        ElementRecord {
            id: ElementId::new(id),
            rev: 1,
            parent_id: None,
            group_id: None,
            z: 1,
            locked: false,
            rotation_deg: 0.0,
            opacity: 1.0,
            kind: ElementKind::Arrow {
                from: ArrowEndpoint::Free(from),
                to: ArrowEndpoint::Free(to),
                bends: Vec::new(),
                curve: ArrowCurve::Straight,
                style: StrokeStyle::Solid,
                start_head: ArrowHead::None,
                end_head: ArrowHead::Arrow,
                stroke: None,
                stroke_width: 2.0,
                label: None,
            },
            extra: Default::default(),
        }
    }

    fn make_path(id: &str) -> ElementRecord {
        ElementRecord {
            id: ElementId::new(id),
            rev: 1,
            parent_id: None,
            group_id: None,
            z: 2,
            locked: false,
            rotation_deg: 0.0,
            opacity: 1.0,
            kind: ElementKind::Path {
                points: vec![
                    StrokePoint { x: 0.0, y: 0.0, pressure: 0.5 },
                    StrokePoint {
                        x: 80.0,
                        y: 40.0,
                        pressure: 0.6,
                    },
                    StrokePoint {
                        x: 160.0,
                        y: 20.0,
                        pressure: 0.5,
                    },
                ],
                stroke: "#1d1d1f".to_owned(),
                stroke_width: 3.0,
                mode: InkMode::Pen,
            },
            extra: Default::default(),
        }
    }

    fn make_entry(el: &ElementRecord, seq: i64) -> WhiteboardEntry {
        let write = encode_element_write(el, false);
        WhiteboardEntry {
            note_id: String::new(),
            path: write.path,
            kind: WhiteboardEntryKind::Json,
            mime: "application/json".to_owned(),
            size: write.value.as_ref().map_or(0, String::len) as i64,
            rev: seq,
            updated_by: "agent".to_owned(),
            updated: 0,
            value: write.value,
            attachment_id: None,
        }
    }

    fn make_presence(id: &str, x: f64, y: f64, region: Option<(f64, f64)>) -> Presence {
        Presence {
            id: id.to_owned(),
            name: "Agent".to_owned(),
            color: PresenceColor::Coral,
            custom_color: None,
            kind: if region.is_some() { PresenceKind::Selection } else { PresenceKind::Cursor },
            x,
            y,
            w: region.map(|(w, _)| w),
            h: region.map(|(_, h)| h),
            status: None,
            has_cursor: true,
            selected_ids: Vec::new(),
            viewport: None,
            updated_at: None,
            rev: 1,
            hide_label: false,
        }
    }

    #[test]
    fn initial_load_triggers_zero_animations() {
        let mut doc = BoardDoc::new("Existing");
        doc.elements.push(make_shape("s1", 40.0, 40.0));
        doc.elements.push(make_shape("s2", 280.0, 40.0));

        let mut ctrl = WhiteboardController::new(doc.clone());
        ctrl.smooth_animations = true;
        assert!(ctrl.element_appear.is_empty());
        assert!(!ctrl.needs_animation());

        // Full snapshot reload must also clear any pending animations and never flash.
        let delta = [make_entry(&make_shape("s3", 520.0, 40.0), 2)];
        ctrl.apply_remote_delta(&delta, &[], 2);
        assert!(ctrl.needs_animation());

        ctrl.apply_remote_snapshot(doc);
        assert!(ctrl.element_appear.is_empty());
        assert!(!ctrl.needs_animation());
    }

    #[test]
    fn staggered_pop_in_progresses_caps_large_batches_and_settles_idle() {
        assert_eq!(ease_out_cubic(0.0), 0.0);
        assert_eq!(ease_out_cubic(1.0), 1.0);
        assert_eq!(ease_out_spring(0.0), 0.0);
        assert_eq!(ease_out_spring(1.0), 1.0);
        assert!(ease_out_spring(0.65) > 1.0, "spring pop-in should have a gentle settle overshoot");

        let mut ctrl = WhiteboardController::new(BoardDoc::new("Stagger"));
        ctrl.smooth_animations = true;

        // Small batch: 3 elements receive 95ms stagger delays (0ms, 95ms, 190ms).
        let entries = [
            make_entry(&make_shape("a", 0.0, 0.0), 1),
            make_entry(&make_shape("b", 220.0, 0.0), 1),
            make_entry(&make_shape("c", 440.0, 0.0), 1),
        ];
        ctrl.apply_remote_delta(&entries, &[], 1);
        assert_eq!(ctrl.element_appear.len(), 3);
        assert!((ctrl.element_appear[&ElementId::new("a")].delay_secs - 0.0).abs() < 1e-5);
        assert!((ctrl.element_appear[&ElementId::new("b")].delay_secs - 0.095).abs() < 1e-5);
        assert!((ctrl.element_appear[&ElementId::new("c")].delay_secs - 0.19).abs() < 1e-5);
        assert!((ctrl.element_appear[&ElementId::new("a")].duration_secs - POP_IN_DURATION_SECS).abs() < 1e-5);

        // After 50ms: "a" is advancing, "b" and "c" are still waiting on stagger delay.
        let s1 = ctrl.step_animations(0.05, false);
        assert!(s1.presence_moved);
        assert!(s1.still_animating);
        assert!(ctrl.element_appear[&ElementId::new("a")].progress > 0.0);
        assert_eq!(ctrl.element_appear[&ElementId::new("b")].progress, 0.0);
        assert_eq!(ctrl.element_appear[&ElementId::new("c")].progress, 0.0);

        // Large batch of 20 elements must cap stagger span at ~1100ms and finish within 1500ms.
        let mut big = WhiteboardController::new(BoardDoc::new("LargeBatch"));
        big.smooth_animations = true;
        let many: Vec<WhiteboardEntry> = (0..20).map(|i| make_entry(&make_shape(&format!("n{i}"), (i as f64) * 20.0, 0.0), 1)).collect();
        big.apply_remote_delta(&many, &[], 1);
        let max_delay = big.element_appear.values().map(|s| s.delay_secs).fold(0.0_f32, f32::max);
        let max_finish = big.element_appear.values().map(|s| s.delay_secs + s.duration_secs).fold(0.0_f32, f32::max);
        assert!(
            max_delay <= MAX_STAGGER_SPAN_SECS + 1e-4,
            "large batch stagger must cap at {MAX_STAGGER_SPAN_SECS}s, got {max_delay}s"
        );
        assert!(max_finish <= 1.50, "large batch must finish within 1500ms, got {max_finish}s");

        // Step 1500ms total and verify complete idle settle.
        for _ in 0..30 {
            big.step_animations(0.05, false);
        }
        assert!(big.element_appear.is_empty());
        assert!(!big.needs_animation());
    }

    #[test]
    fn stroke_reveal_uses_440ms_and_hides_end_arrowhead_until_late_progress() {
        let mut ctrl = WhiteboardController::new(BoardDoc::new("Flow"));
        ctrl.smooth_animations = true;

        let arrow = make_arrow("arr1", Point2::new(40.0, 80.0), Point2::new(260.0, 80.0));
        let path = make_path("ink1");
        let entries = [make_entry(&arrow, 1), make_entry(&path, 1)];
        ctrl.apply_remote_delta(&entries, &[], 1);

        assert!((ctrl.element_appear[&ElementId::new("arr1")].duration_secs - STROKE_REVEAL_DURATION_SECS).abs() < 1e-5);
        assert!((ctrl.element_appear[&ElementId::new("ink1")].duration_secs - STROKE_REVEAL_DURATION_SECS).abs() < 1e-5);

        let hidden = BTreeSet::new();
        let dismissed = BTreeSet::new();

        // Advance to early stroke progress (t ~ 0.18 -> ease_out ~ 0.45 <= 0.82): end arrowhead not yet drawn.
        ctrl.step_animations(0.08, false);
        let early = paint_board_frame(&FramePaintInput {
            controller: &ctrl,
            viewport_size: (600.0, 400.0),
            editing_id: None,
            editing_milestone: None,
            dark: false,
            anim_hidden_ids: &hidden,
            dismissed_notes: &dismissed,
            fast_shadows: false,
        });
        let early_fills = early.ops.iter().filter(|op| matches!(op, CanvasOp::Fill(_, _))).count();

        // Finish animation (440ms + 95ms stagger) so full arrow + arrowhead are painted.
        for _ in 0..12 {
            ctrl.step_animations(0.05, false);
        }
        assert!(!ctrl.needs_animation());
        let settled = paint_board_frame(&FramePaintInput {
            controller: &ctrl,
            viewport_size: (600.0, 400.0),
            editing_id: None,
            editing_milestone: None,
            dark: false,
            anim_hidden_ids: &hidden,
            dismissed_notes: &dismissed,
            fast_shadows: false,
        });
        let settled_fills = settled.ops.iter().filter(|op| matches!(op, CanvasOp::Fill(_, _))).count();
        assert!(settled_fills > early_fills, "end arrowhead fill should appear only after stroke nears target");
    }

    #[test]
    fn presence_cursor_and_region_bounds_glide_over_280ms() {
        let mut ctrl = WhiteboardController::new(BoardDoc::new("Presence"));
        ctrl.smooth_animations = true;

        // First spawn snaps without animation.
        ctrl.apply_live_presences(&[], vec![make_presence("a1", 100.0, 100.0, Some((120.0, 80.0)))]);
        assert!(!ctrl.needs_animation());

        // Move both cursor position and highlighted bounds rect.
        ctrl.apply_live_presences(&[], vec![make_presence("a1", 300.0, 260.0, Some((240.0, 140.0)))]);
        assert!(ctrl.needs_animation());

        // Halfway through 280ms (140ms via two 70ms ticks): smoothly interpolated between start and target.
        let _ = ctrl.step_animations(0.07, false);
        let mid = ctrl.step_animations(0.07, false);
        assert!(mid.presence_moved);
        assert!(mid.still_animating);
        let pose = ctrl.displayed_pose(&ctrl.doc.presences[0]);
        assert!(pose.x > 100.0 && pose.x < 300.0);
        assert!(pose.y > 100.0 && pose.y < 260.0);
        assert!(pose.w.unwrap() > 120.0 && pose.w.unwrap() < 240.0);
        assert!(pose.h.unwrap() > 80.0 && pose.h.unwrap() < 140.0);

        // Remaining 140ms settles exactly at target with zero idle wakeups.
        let _ = ctrl.step_animations(0.07, false);
        let done = ctrl.step_animations(0.07, false);
        assert!(done.presence_moved);
        assert!(!done.still_animating);
        assert!(!ctrl.needs_animation());
        let final_pose = ctrl.displayed_pose(&ctrl.doc.presences[0]);
        assert!((final_pose.x - 300.0).abs() < 1e-6);
        assert!((final_pose.y - 260.0).abs() < 1e-6);
        assert!((final_pose.w.unwrap() - 240.0).abs() < 1e-6);
        assert!((final_pose.h.unwrap() - 140.0).abs() < 1e-6);
    }

    #[test]
    fn reduce_motion_bypasses_all_animations_immediately() {
        // When smooth_animations is false (reduce_motion enabled), deltas and presence moves snap instantly.
        let mut ctrl = WhiteboardController::new(BoardDoc::new("Reduced"));
        ctrl.smooth_animations = false;

        ctrl.apply_remote_delta(&[make_entry(&make_shape("s1", 20.0, 20.0), 1)], &[], 1);
        assert!(ctrl.element_appear.is_empty());
        assert!(!ctrl.needs_animation());

        ctrl.apply_live_presences(&[], vec![make_presence("p1", 10.0, 10.0, None)]);
        ctrl.apply_live_presences(&[], vec![make_presence("p1", 500.0, 400.0, None)]);
        assert!(!ctrl.needs_animation());
        let p = ctrl.displayed_pose(&ctrl.doc.presences[0]);
        assert!((p.x - 500.0).abs() < 1e-6);
        assert!((p.y - 400.0).abs() < 1e-6);

        // Turning instant=true mid-animation immediately clears element_appear and snaps glides.
        ctrl.smooth_animations = true;
        ctrl.apply_remote_delta(&[make_entry(&make_shape("s2", 240.0, 20.0), 2)], &[], 2);
        ctrl.apply_live_presences(&[], vec![make_presence("p1", 900.0, 700.0, None)]);
        assert!(ctrl.needs_animation());

        let snap = ctrl.step_animations(0.016, true);
        assert!(snap.presence_moved);
        assert!(!snap.still_animating);
        assert!(ctrl.element_appear.is_empty());
        assert!(!ctrl.needs_animation());
        assert!((ctrl.displayed_pose(&ctrl.doc.presences[0]).x - 900.0).abs() < 1e-6);
    }
}
