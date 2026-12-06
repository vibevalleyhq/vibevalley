//! SceneState: owns the document, timeline motion, zero-copy QuickJS typed-array buffers
//! (`ops`, `layout_props`, `transform_out`), memoized `shown`, overrides, and queue execution.

use std::collections::{HashMap, HashSet};

use crate::core::easing::Easing;

use crate::scene::document::{CustomProp, SceneCallbacks, SceneDocument};
use crate::scene::motion::{Change, Motion, PropKey, TrackKey, interpolate};
use crate::scene::nodes_generated::{ChildMode, NodeKind, Prop, SceneFilterKind, SceneOp, ValueType, scene_at};
use crate::scene::values::{PropKind, SceneError, SceneFilter, SceneLength, ScenePaint, SceneValue, UIColor, UIShadow};

pub const SCENE_OPS_CAPACITY: usize = 1 << 16;
pub const SCENE_TRANSFORM_COUNT: usize = 12;
pub const SCENE_OVERRIDDEN_SLOT: usize = 11;

struct SampledMix {
    node: usize,
    code: usize,
    kind: PropKind,
    from: SceneValue,
    to: SceneValue,
}

pub struct SceneState {
    pub document: SceneDocument,
    pub ops: Box<[f64; SCENE_OPS_CAPACITY]>,
    pub layout_props: Box<[u8; Prop::COUNT]>,
    pub transform_out: Box<[f64; SCENE_TRANSFORM_COUNT]>,
    shown_memo: HashMap<usize, bool>,
    shown_path: Vec<usize>,
    pub strings: Vec<String>,
    pub root: Option<(usize, f64, f64)>,
    pub motion: Motion,
    pub bake_time: Option<f64>,
    sampled_mixes: HashMap<i64, SampledMix>,
    pub measuring_size: bool,
    pub driven: HashSet<PropKey>,
    pub has_layout_derived: bool,
    pub has_shape_derived: bool,
    pub driven_layout_nodes: HashSet<usize>,
    pub keep_page: bool,
    pub overridden: HashMap<PropKey, Option<SceneValue>>,
    pub shown_at: f64,
}

impl SceneState {
    pub fn new(callbacks: SceneCallbacks) -> Self {
        let mut layout_props = Box::new([0u8; Prop::COUNT]);
        for p in Prop::ALL {
            layout_props[p as usize] = u8::from(p.affects_box_layout());
        }
        Self {
            document: SceneDocument::new(callbacks),
            ops: Box::new([0.0; SCENE_OPS_CAPACITY]),
            layout_props,
            transform_out: Box::new([0.0; SCENE_TRANSFORM_COUNT]),
            shown_memo: HashMap::new(),
            shown_path: Vec::new(),
            strings: Vec::new(),
            root: None,
            motion: Motion::new(),
            bake_time: None,
            sampled_mixes: HashMap::new(),
            measuring_size: false,
            driven: HashSet::new(),
            has_layout_derived: false,
            has_shape_derived: false,
            driven_layout_nodes: HashSet::new(),
            keep_page: false,
            overridden: HashMap::new(),
            shown_at: 0.0,
        }
    }

    pub fn set_override(&mut self, key: PropKey, original: Option<SceneValue>) {
        self.overridden.insert(key, original);
        self.sync_overridden_slot();
    }

    pub fn clear_overrides(&mut self) -> Vec<(PropKey, Option<SceneValue>)> {
        let out: Vec<(PropKey, Option<SceneValue>)> = self.overridden.drain().collect();
        self.sync_overridden_slot();
        out
    }

    #[inline]
    pub fn sync_overridden_slot(&mut self) {
        self.transform_out[SCENE_OVERRIDDEN_SLOT] = if self.overridden.is_empty() { 0.0 } else { 1.0 };
    }

    pub fn begin_shown_pass(&mut self) {
        self.shown_memo.clear();
    }

    pub fn shown(&mut self, id: usize) -> bool {
        let Some((root, _, _)) = self.root else {
            return false;
        };
        if let Some(&known) = self.shown_memo.get(&id) {
            return known;
        }
        self.shown_path.clear();
        let mut at = Some(id);
        let mut answer = false;
        while let Some(i) = at {
            if let Some(&known) = self.shown_memo.get(&i) {
                answer = known;
                break;
            }
            self.shown_path.push(i);
            if i == root {
                answer = true;
                break;
            }
            at = self.document.parent_of(i);
        }
        for &i in &self.shown_path {
            self.shown_memo.insert(i, answer);
        }
        answer
    }

    pub fn intern_string(&mut self, text: String) -> usize {
        self.strings.push(text);
        self.strings.len() - 1
    }

    pub fn apply(&mut self, count: usize) -> Result<(), SceneError> {
        let mut at = 0usize;
        let n = count.min(SCENE_OPS_CAPACITY);
        while at < n {
            let op_raw = self.ops[at];
            let op = SceneOp::from_i32(op_raw as i32).ok_or_else(|| SceneError(format!("scene queue: no op {op_raw} at {at}")))?;
            match op {
                SceneOp::At => {
                    self.bake_time = Some(self.ops[at + scene_at::at::SECONDS]);
                    at += op.size();
                }
                SceneOp::Now => {
                    self.bake_time = None;
                    at += op.size();
                }
                SceneOp::Drive => {
                    let node = self.ops[at + scene_at::drive::NODE] as usize;
                    let prop = self.ops[at + scene_at::drive::PROP] as usize;
                    self.driven.insert(PropKey { node, prop });
                    if let Some(p) = Prop::from_raw(prop) {
                        if matches!(p, Prop::Points | Prop::Data | Prop::Closed) {
                            self.has_shape_derived = true;
                        } else if p.affects_layout() {
                            self.has_layout_derived = true;
                            if p == Prop::Layout {
                                self.driven_layout_nodes.insert(node);
                            }
                        }
                    }
                    at += op.size();
                }
                SceneOp::Append => {
                    let parent = self.ops[at + scene_at::append::PARENT] as usize;
                    let child = self.ops[at + scene_at::append::CHILD] as usize;
                    let b = self.ops[at + scene_at::append::BEFORE] as usize;
                    let before = if b == 0 { None } else { Some(b) };
                    if let Some(t) = self.bake_time {
                        if !self.document.exists(parent)
                            || !self.document.exists(child)
                            || self.document.kind_of(parent).is_some_and(|k| k.children() == ChildMode::None)
                        {
                            return Err(SceneError(format!("cannot put node {child} in node {parent}")));
                        }
                        self.motion.record_change(Change::Append { child, parent, before }, t, &mut self.document);
                    } else {
                        self.document.append(child, parent, before)?;
                        self.motion.invalidate_tree();
                    }
                    at += op.size();
                }
                SceneOp::Detach => {
                    let child = self.ops[at + scene_at::detach::CHILD] as usize;
                    if let Some(t) = self.bake_time {
                        self.motion.record_change(Change::Detach(child), t, &mut self.document);
                    } else {
                        self.document.detach(child);
                        self.motion.invalidate_tree();
                    }
                    at += op.size();
                }
                SceneOp::Unset => {
                    let node = self.ops[at + scene_at::unset::NODE] as usize;
                    let code = self.ops[at + scene_at::unset::PROP] as usize;
                    if self.document.prop_info(code).is_some() {
                        if let Some(t) = self.bake_time {
                            self.motion.record(node, code, TrackKey::Unset, t, &mut self.document);
                        } else if self.overridden.is_empty() || !self.overridden.contains_key(&PropKey { node, prop: code }) {
                            self.document.unset_code(code, node);
                            self.motion.mark_dirty(node, code);
                        }
                    }
                    at += op.size();
                }
                SceneOp::Set => {
                    let node = self.ops[at + scene_at::set::NODE] as usize;
                    let k = self.ops[at + scene_at::set::COUNT] as usize;
                    let code = self.ops[at + scene_at::set::PROP] as usize;
                    let (_, kind) = self
                        .document
                        .prop_info(code)
                        .ok_or_else(|| SceneError(format!("scene queue: no property {}", self.ops[at + scene_at::set::PROP])))?;
                    let slice = &self.ops[at + scene_at::set::VALUES..at + scene_at::set::VALUES + k];
                    let v = self.decode(&kind, slice);
                    if let Some(t) = self.bake_time {
                        if !self.driven.is_empty() {
                            self.driven.remove(&PropKey { node, prop: code });
                        }
                        self.document.check_code(code, &v, node)?;
                        self.motion.record(node, code, TrackKey::Set(v), t, &mut self.document);
                    } else if self.overridden.is_empty() || !self.overridden.contains_key(&PropKey { node, prop: code }) {
                        self.document.set_code(code, v, node)?;
                        self.motion.mark_dirty(node, code);
                    }
                    at += op.size() + k;
                }
                SceneOp::MixBegin => {
                    let token = self.ops[at + scene_at::mix_begin::TOKEN] as i64;
                    let node = self.ops[at + scene_at::mix_begin::NODE] as usize;
                    let code = self.ops[at + scene_at::mix_begin::PROP] as usize;
                    let count = self.ops[at + scene_at::mix_begin::COUNT] as usize;
                    if self.bake_time.is_none() || self.sampled_mixes.contains_key(&token) {
                        return Err(SceneError("a sampled mix needs a unique token and a property during baking".to_string()));
                    }
                    let Some((_, kind)) = self.document.prop_info(code) else {
                        return Err(SceneError("a sampled mix needs a unique token and a property during baking".to_string()));
                    };
                    let Some(from) = self.get_code(code, node, None) else {
                        return Err(SceneError("a sampled mix needs a unique token and a property during baking".to_string()));
                    };
                    let slice = &self.ops[at + scene_at::mix_begin::VALUES..at + scene_at::mix_begin::VALUES + count];
                    let to = self.decode(&kind, slice);
                    self.document.check_code(code, &to, node)?;
                    self.sampled_mixes.insert(token, SampledMix { node, code, kind, from, to });
                    at += op.size() + count;
                }
                SceneOp::MixValue => {
                    let token = self.ops[at + scene_at::mix_value::TOKEN] as i64;
                    let fraction = self.ops[at + scene_at::mix_value::FRACTION];
                    let (Some(t), Some(sample)) = (self.bake_time, self.sampled_mixes.get(&token)) else {
                        return Err(SceneError("a sampled mix needs a live token and a finite fraction during baking".to_string()));
                    };
                    if !fraction.is_finite() {
                        return Err(SceneError("a sampled mix needs a live token and a finite fraction during baking".to_string()));
                    }
                    let value = if fraction == 1.0 {
                        sample.to.clone()
                    } else {
                        interpolate(&sample.kind, &sample.from, &sample.to, fraction)
                    };
                    let s_node = sample.node;
                    let s_code = sample.code;
                    self.document.check_code(s_code, &value, s_node)?;
                    if !self.driven.is_empty() {
                        self.driven.remove(&PropKey { node: s_node, prop: s_code });
                    }
                    self.motion.record(s_node, s_code, TrackKey::Set(value), t, &mut self.document);
                    at += op.size();
                }
                SceneOp::MixEnd => {
                    let token = self.ops[at + scene_at::mix_end::TOKEN] as i64;
                    if self.sampled_mixes.remove(&token).is_none() {
                        return Err(SceneError(format!("no sampled mix token {token} to release")));
                    }
                    at += op.size();
                }
                SceneOp::Tween => {
                    let node = self.ops[at + scene_at::tween::NODE] as usize;
                    let k = self.ops[at + scene_at::tween::COUNT] as usize;
                    let code = self.ops[at + scene_at::tween::PROP] as usize;
                    let (_, kind) = self
                        .document
                        .prop_info(code)
                        .ok_or_else(|| SceneError(format!("scene queue: no property {}", self.ops[at + scene_at::tween::PROP])))?;
                    let t = self
                        .bake_time
                        .ok_or_else(|| SceneError("a tween happens in a scene, as its timeline runs".to_string()))?;
                    let slice = &self.ops[at + scene_at::tween::VALUES..at + scene_at::tween::VALUES + k];
                    let v = self.decode(&kind, slice);
                    self.document.check_code(code, &v, node)?;
                    let easing = Easing::from_i32(self.ops[at + scene_at::tween::EASING] as i32).unwrap_or(Easing::InOutCubic);
                    let duration = self.ops[at + scene_at::tween::DURATION].max(0.0);
                    self.motion
                        .record(node, code, TrackKey::Tween { to: v, duration, easing }, t, &mut self.document);
                    at += op.size() + k;
                }
                SceneOp::Spring => {
                    let node = self.ops[at + scene_at::spring::NODE] as usize;
                    let k = self.ops[at + scene_at::spring::COUNT] as usize;
                    let code = self.ops[at + scene_at::spring::PROP] as usize;
                    let duration = self.ops[at + scene_at::spring::DURATION];
                    let mass = self.ops[at + scene_at::spring::MASS];
                    let stiffness = self.ops[at + scene_at::spring::STIFFNESS];
                    let damping = self.ops[at + scene_at::spring::DAMPING];
                    let (_, kind) = self
                        .document
                        .prop_info(code)
                        .ok_or_else(|| SceneError(format!("scene queue: no property {}", self.ops[at + scene_at::spring::PROP])))?;
                    let t = self
                        .bake_time
                        .ok_or_else(|| SceneError("a spring happens in a scene, as its timeline runs".to_string()))?;
                    if !(duration.is_finite() && duration >= 0.0) {
                        return Err(SceneError(format!("spring duration must be finite and nonnegative, not {duration}")));
                    }
                    if !(mass.is_finite() && mass > 0.0 && stiffness.is_finite() && stiffness > 0.0 && damping.is_finite() && damping >= 0.0) {
                        return Err(SceneError(format!(
                            "spring requires finite positive mass/stiffness and nonnegative damping, not ({mass}, {stiffness}, {damping})"
                        )));
                    }
                    let slice = &self.ops[at + scene_at::spring::VALUES..at + scene_at::spring::VALUES + k];
                    let v = self.decode(&kind, slice);
                    self.document.check_code(code, &v, node)?;
                    self.motion.record(
                        node,
                        code,
                        TrackKey::Spring {
                            to: v,
                            duration,
                            mass,
                            stiffness,
                            damping,
                        },
                        t,
                        &mut self.document,
                    );
                    at += op.size() + k;
                }
            }
        }
        Ok(())
    }

    pub fn get(&mut self, p: Prop, node: usize) -> SceneValue {
        self.get_code(p as usize, node, None).unwrap_or_else(|| p.default_value())
    }

    pub fn get_code(&mut self, code: usize, node: usize, time: Option<f64>) -> Option<SceneValue> {
        if let Some(p) = Prop::from_raw(code)
            && (p.is_inherited() || (p == Prop::Fill && self.document.kind_of(node) == Some(NodeKind::Txt)))
            && let Some(t) = time.or(self.bake_time)
        {
            if self.overridden.is_empty() {
                return Some(self.motion.inherited_value(node, p, t, &self.document));
            }
            self.show(t);
            return Some(self.document.get(p, node));
        }
        if (self.overridden.is_empty() || !self.overridden.contains_key(&PropKey { node, prop: code }))
            && let Some(t) = time.or(self.bake_time)
            && let Some(v) = self.motion.value(node, code, t, &self.document)
        {
            return Some(v);
        }
        self.document.get_code(code, node)
    }

    pub fn define_prop(
        &mut self,
        name: String,
        type_code: i32,
        min: Option<f64>,
        max: Option<f64>,
        choices: Vec<String>,
        values: &[f64],
        klass: usize,
    ) -> Result<usize, SceneError> {
        let owner = self.document.class_name(klass).map(str::to_string).unwrap_or_else(|| format!("class {klass}"));
        let vt = ValueType::from_i32(type_code).ok_or_else(|| SceneError(format!("{owner}.{name}: no property type {type_code}")))?;
        let kind = vt.kind(min, max, choices);
        let v = self.decode(&kind, values);
        if !kind.accepts(&v) {
            return Err(SceneError(format!("{owner}.{name}: its default {v:?} is not one")));
        }
        self.document.add_prop(CustomProp { name, kind, default_value: v }, klass)
    }

    pub fn show(&mut self, t: f64) {
        self.shown_at = t;
        if !self.motion.is_empty() {
            self.motion.apply(&mut self.document, t);
        }
    }

    pub fn explicit_free_size(&mut self, id: usize, bt: f64) -> Option<(f64, f64)> {
        let n = self.document.node(id)?;
        let k = n.kind;
        if matches!(k, NodeKind::Node | NodeKind::Line | NodeKind::Path | NodeKind::Txt | NodeKind::Img) || !k.has_prop(Prop::Width) {
            return None;
        }
        if !self.driven_layout_nodes.is_empty() {
            let mut cur = id;
            while cur != 0 {
                if self.driven_layout_nodes.contains(&cur) {
                    return None;
                }
                cur = self.motion.parent(cur, bt, &self.document);
            }
        }
        if !self.motion.is_free(id, bt, &self.document) {
            return None;
        }
        if self.motion.layout_enabled(id, bt, &self.document) {
            return None;
        }
        if !self.driven.is_empty() {
            for p in [
                Prop::Width,
                Prop::Height,
                Prop::MinWidth,
                Prop::MinHeight,
                Prop::MaxWidth,
                Prop::MaxHeight,
                Prop::Padding,
            ] {
                if self.driven.contains(&PropKey { node: id, prop: p as usize }) {
                    return None;
                }
            }
        }
        for p in [Prop::MinWidth, Prop::MinHeight, Prop::MaxWidth, Prop::MaxHeight, Prop::Padding] {
            let n = self.document.node(id)?;
            if n.values[p as usize].is_some() || self.motion.has_track(PropKey { node: id, prop: p as usize }) {
                return None;
            }
        }
        let SceneValue::Length(SceneLength::Px(w)) = self.get(Prop::Width, id) else {
            return None;
        };
        let SceneValue::Length(SceneLength::Px(h)) = self.get(Prop::Height, id) else {
            return None;
        };
        let wf = w as f32;
        let hf = h as f32;
        if wf.is_finite() && hf.is_finite() && wf >= 0.0 && hf >= 0.0 {
            Some((wf as f64, hf as f64))
        } else {
            None
        }
    }

    pub fn pose(&mut self, id: usize, layout: bool) {
        if let Some(bt) = self.bake_time {
            self.show(bt);
        }
        if layout {
            self.layout_tree(id);
        }
    }

    pub fn layout_tree(&mut self, id: usize) {
        let Some((r_node, r_width, r_height)) = self.root else {
            return;
        };
        self.document.layout(r_node, r_width, r_height);
        let mut ancestor = id;
        while let Some(parent) = self.document.parent_of(ancestor) {
            ancestor = parent;
        }
        if ancestor != r_node {
            self.document.layout_alone(ancestor, (r_width, r_height), None, None);
        }
    }

    pub fn motion_in_flow(&mut self, id: usize, bt: f64) -> bool {
        if !self.motion.layout_enabled(id, bt, &self.document) {
            return false;
        }
        let mut lp = self.motion.parent(id, bt, &self.document);
        while lp != 0
            && let Some(pk) = self.document.kind_of(lp)
        {
            if pk.has_prop(Prop::Layout) {
                return self.motion.layout_enabled(lp, bt, &self.document);
            }
            lp = self.motion.parent(lp, bt, &self.document);
        }
        false
    }

    pub fn document_in_flow(&self, id: usize) -> bool {
        if !self.document.layout_enabled(id) {
            return false;
        }
        let Some(lp) = self.document.layout_parent(id) else {
            return false;
        };
        self.document.layout_enabled(lp)
    }

    fn decode_filters(&self, values: &[f64]) -> SceneValue {
        if !values.len().is_multiple_of(2) {
            return SceneValue::Numbers(Vec::new());
        }
        let mut filters = Vec::with_capacity(values.len() / 2);
        for pair in values.chunks_exact(2) {
            let code = pair[0];
            if !code.is_finite() || code < 0.0 || code >= SceneFilterKind::COUNT as f64 || code.round() != code {
                return SceneValue::Numbers(Vec::new());
            }
            let Some(kind) = SceneFilterKind::from_i32(code as i32) else {
                return SceneValue::Numbers(Vec::new());
            };
            filters.push(SceneFilter { kind, value: pair[1] });
        }
        SceneValue::Filters(filters)
    }

    pub fn fill_transform(&mut self, id: usize, width: f64, height: f64) {
        let Some(k) = self.document.kind_of(id) else {
            self.transform_out[0] = 0.0;
            self.transform_out[1] = 0.0;
            self.transform_out[2] = 1.0;
            self.transform_out[3] = 1.0;
            self.transform_out[4] = 0.0;
            self.transform_out[5] = 0.0;
            self.transform_out[6] = 0.0;
            self.transform_out[7] = 0.0;
            self.transform_out[8] = 0.0;
            self.transform_out[9] = 1.0;
            self.transform_out[10] = 0.0;
            return;
        };
        let has_layout = k.has_prop(Prop::Layout);
        let (in_flow, pos) = if let Some(bt) = self.bake_time
            && self.overridden.is_empty()
        {
            if has_layout {
                let free = self.motion.is_free(id, bt, &self.document);
                let flow = self.motion_in_flow(id, bt);
                let p = if free {
                    (self.get(Prop::X, id).as_number(), self.get(Prop::Y, id).as_number())
                } else {
                    self.pose(id, true);
                    self.document.computed_position(id)
                };
                (flow, p)
            } else {
                (false, (self.get(Prop::X, id).as_number(), self.get(Prop::Y, id).as_number()))
            }
        } else {
            if self.bake_time.is_some() {
                self.pose(id, false);
            }
            if has_layout {
                let free = self.document.is_free(id);
                let flow = self.document_in_flow(id);
                let p = if free {
                    (self.document.get(Prop::X, id).as_number(), self.document.get(Prop::Y, id).as_number())
                } else {
                    self.pose(id, true);
                    self.document.computed_position(id)
                };
                (flow, p)
            } else {
                (false, (self.document.get(Prop::X, id).as_number(), self.document.get(Prop::Y, id).as_number()))
            }
        };

        let (sx, sy, rot, ox, oy, opacity) = if self.bake_time.is_some() {
            (
                self.get(Prop::ScaleX, id).as_number(),
                self.get(Prop::ScaleY, id).as_number(),
                self.get(Prop::Rotation, id).as_number(),
                if k.has_prop(Prop::OffsetX) {
                    self.get(Prop::OffsetX, id).as_number()
                } else {
                    0.0
                },
                if k.has_prop(Prop::OffsetY) {
                    self.get(Prop::OffsetY, id).as_number()
                } else {
                    0.0
                },
                self.get(Prop::Opacity, id).as_number(),
            )
        } else {
            let n = self.document.node(id).unwrap();
            (
                self.document.node_value(n, Prop::ScaleX).as_number(),
                self.document.node_value(n, Prop::ScaleY).as_number(),
                self.document.node_value(n, Prop::Rotation).as_number(),
                if k.has_prop(Prop::OffsetX) {
                    self.document.node_value(n, Prop::OffsetX).as_number()
                } else {
                    0.0
                },
                if k.has_prop(Prop::OffsetY) {
                    self.document.node_value(n, Prop::OffsetY).as_number()
                } else {
                    0.0
                },
                self.document.node_value(n, Prop::Opacity).as_number(),
            )
        };
        self.transform_out[0] = pos.0;
        self.transform_out[1] = pos.1;
        self.transform_out[2] = sx;
        self.transform_out[3] = sy;
        self.transform_out[4] = rot;
        self.transform_out[5] = ox;
        self.transform_out[6] = oy;
        self.transform_out[7] = width;
        self.transform_out[8] = height;
        self.transform_out[9] = opacity;
        self.transform_out[10] = if in_flow { 1.0 } else { 0.0 };
    }

    pub fn decode_override(&self, kind: &PropKind, v: &[f64]) -> SceneValue {
        if matches!(kind, PropKind::String) {
            let units: Vec<u16> = v.iter().skip(1).map(|&x| (x as i16) as u16).collect();
            return SceneValue::String(String::from_utf16_lossy(&units));
        }
        self.decode(kind, v)
    }

    pub fn decode(&self, kind: &PropKind, v: &[f64]) -> SceneValue {
        match kind {
            PropKind::Number { .. } => SceneValue::Number(v[0]),
            PropKind::Bool => SceneValue::Bool(v[0] != 0.0),
            PropKind::OptionalBool => SceneValue::OptionalBool(if v[0] < 0.0 { None } else { Some(v[0] != 0.0) }),
            PropKind::Choice(_) | PropKind::CustomChoice(_) | PropKind::TextWrap => SceneValue::Choice(v[0] as i32),
            PropKind::Length => {
                if v[0] == 0.0 {
                    SceneValue::Length(SceneLength::Px(v[1]))
                } else if v[0] == 1.0 {
                    SceneValue::Length(SceneLength::Percent(v[1]))
                } else {
                    SceneValue::Length(SceneLength::Auto)
                }
            }
            PropKind::Edges => SceneValue::Edges([v[0], v[1], v[2], v[3]]),
            PropKind::Vec2 => SceneValue::Vec2(v[0], v[1]),
            PropKind::Color => SceneValue::Color(UIColor::new(v[0], v[1], v[2], v[3])),
            PropKind::String => {
                let idx = v[0] as usize;
                SceneValue::String(self.strings.get(idx).cloned().unwrap_or_default())
            }
            PropKind::Filters => self.decode_filters(v),
            PropKind::Numbers => SceneValue::Numbers(v.to_vec()),
            PropKind::Points => {
                let mut pts = Vec::with_capacity(v.len() / 2);
                for pair in v.chunks_exact(2) {
                    pts.push((pair[0], pair[1]));
                }
                SceneValue::Points(pts)
            }
            PropKind::Paint => SceneValue::Paint(ScenePaint::decoded(v)),
            PropKind::Shadows => {
                let n = v.len();
                let count = if n > 0 { (v[0] as usize).min((n - 1) / 9) } else { 0 };
                let mut out = Vec::with_capacity(count);
                for k in 0..count {
                    let s = &v[1 + 9 * k..];
                    out.push(UIShadow {
                        x: s[5],
                        y: s[6],
                        blur: s[4],
                        spread: s[7],
                        color: UIColor::new(s[0], s[1], s[2], s[3]),
                        inset: s[8] != 0.0,
                    });
                }
                SceneValue::Shadows(out)
            }
        }
    }
}
