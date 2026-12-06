//! Scene timeline: tracks (built on `crate::core::tracks::TrackTimeline`), tree changes, and interpolation.
//!
//! Uses non-FMA arithmetic (`a * b + c`, never `.mul_add`) so curves match Swift/JS bit-for-bit.

use std::collections::{HashMap, HashSet};

use crate::core::easing::Easing;
use crate::core::tracks::{EvalMode, TrackKeyKind, TrackKeyMeta, TrackTimeline};

use crate::scene::document::SceneDocument;
use crate::scene::nodes_generated::{NodeKind, Prop};
use crate::scene::values::{HandPaint, LookPaint, PropKind, ScenePaint, SceneValue, UIColor, UIGradientSpec, UILength, UIRadialSize, UIShadow, UIStopSpec};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub struct PropKey {
    pub node: usize,
    pub prop: usize,
}

#[derive(Debug, Clone)]
pub enum TrackKey {
    Set(SceneValue),
    Unset,
    Tween {
        to: SceneValue,
        duration: f64,
        easing: Easing,
    },
    Spring {
        to: SceneValue,
        duration: f64,
        mass: f64,
        stiffness: f64,
        damping: f64,
    },
}

#[derive(Debug, Clone)]
enum TrackKeyValue {
    Set(SceneValue),
    Unset,
    To(SceneValue),
}

#[derive(Debug, Clone)]
struct TrackState {
    current: SceneValue,
    from: SceneValue,
    to: SceneValue,
}

struct TrackEntry {
    key: PropKey,
    base: SceneValue,
    key_values: Vec<TrackKeyValue>,
    states: Vec<TrackState>,
    timeline: TrackTimeline,
    compiled_count: usize,
    first_time: f64,
    settle_time: f64,
    revision: u64,
}

#[derive(Debug, Clone)]
pub enum Change {
    Append { child: usize, parent: usize, before: Option<usize> },
    Detach(usize),
}

#[derive(Debug, Clone)]
pub struct TimedChange {
    pub time: f64,
    pub change: Change,
}

#[derive(Debug, Clone)]
pub struct TreeLinks {
    pub parent: usize,
    pub children: Vec<usize>,
}

#[derive(Debug, Clone, Copy)]
struct TimedParent {
    time: f64,
    parent: usize,
}

pub struct Motion {
    entries: Vec<TrackEntry>,
    index_by_key: HashMap<PropKey, usize>,
    pub revision: u64,
    uncompiled_count: usize,
    pub changes: Vec<TimedChange>,
    pub base_tree: Option<HashMap<usize, TreeLinks>>,
    parent_history: HashMap<usize, Vec<TimedParent>>,
    applied: usize,
    values_at: Option<f64>,
    applied_revision: u64,
    dirty_indices: Vec<usize>,
    applied_doc_id: Option<usize>,
    held: HashSet<usize>,
}

impl Default for Motion {
    fn default() -> Self {
        Self::new()
    }
}

impl Motion {
    pub fn new() -> Self {
        Self {
            entries: Vec::new(),
            index_by_key: HashMap::new(),
            revision: 0,
            uncompiled_count: 0,
            changes: Vec::new(),
            base_tree: None,
            parent_history: HashMap::new(),
            applied: 0,
            values_at: None,
            applied_revision: 0,
            dirty_indices: Vec::new(),
            applied_doc_id: None,
            held: HashSet::new(),
        }
    }

    #[inline]
    pub fn is_empty(&self) -> bool {
        self.entries.is_empty() && self.changes.is_empty()
    }

    #[inline]
    pub fn has_track(&self, key: PropKey) -> bool {
        self.index_by_key.contains_key(&key)
    }

    #[inline]
    pub fn track_count(&self, key: PropKey) -> usize {
        self.index_by_key.get(&key).map_or(0, |&idx| self.entries[idx].key_values.len())
    }

    pub fn track_key_at(&self, key: PropKey, t: f64) -> Option<(f64, TrackKey)> {
        let &idx = self.index_by_key.get(&key)?;
        let entry = &self.entries[idx];
        let i = entry.timeline.last_key(t);
        if i < 0 {
            return None;
        }
        let ui = i as usize;
        let meta = entry.timeline.key(ui)?;
        let kv = entry.key_values.get(ui)?;
        let tk = match (meta.kind, kv) {
            (TrackKeyKind::Set, TrackKeyValue::Set(v)) => TrackKey::Set(v.clone()),
            (TrackKeyKind::Unset, TrackKeyValue::Unset) => TrackKey::Unset,
            (TrackKeyKind::Tween { duration, easing_raw }, TrackKeyValue::To(to)) => TrackKey::Tween {
                to: to.clone(),
                duration,
                easing: Easing::from_i32(easing_raw).unwrap_or(Easing::Linear),
            },
            (
                TrackKeyKind::Spring {
                    duration,
                    mass,
                    stiffness,
                    damping,
                },
                TrackKeyValue::To(to),
            ) => TrackKey::Spring {
                to: to.clone(),
                duration,
                mass,
                stiffness,
                damping,
            },
            _ => return None,
        };
        Some((meta.time, tk))
    }

    fn decompose(key: TrackKey) -> (TrackKeyValue, TrackKeyKind) {
        match key {
            TrackKey::Set(v) => (TrackKeyValue::Set(v), TrackKeyKind::Set),
            TrackKey::Unset => (TrackKeyValue::Unset, TrackKeyKind::Unset),
            TrackKey::Tween { to, duration, easing } => (
                TrackKeyValue::To(to),
                TrackKeyKind::Tween {
                    duration,
                    easing_raw: easing as i32,
                },
            ),
            TrackKey::Spring {
                to,
                duration,
                mass,
                stiffness,
                damping,
            } => (
                TrackKeyValue::To(to),
                TrackKeyKind::Spring {
                    duration,
                    mass,
                    stiffness,
                    damping,
                },
            ),
        }
    }

    pub fn record(&mut self, node: usize, prop: usize, key: TrackKey, time: f64, doc: &mut SceneDocument) {
        let prop_key = PropKey { node, prop };
        let (index, prev_rev) = if let Some(&existing) = self.index_by_key.get(&prop_key) {
            self.revision = self.revision.wrapping_add(1);
            let rev = self.revision;
            let entry = &mut self.entries[existing];
            let prev = entry.revision;
            entry.revision = rev;
            let (kv, kind) = Self::decompose(key);
            let res = entry.timeline.record(TrackKeyMeta { time, kind });
            if res.is_append {
                entry.key_values.push(kv);
            } else {
                entry.key_values.insert(res.insert_index, kv);
                if res.truncated_states {
                    entry.compiled_count = res.new_compiled_count;
                    entry.states.truncate(res.new_compiled_count);
                }
            }
            entry.first_time = res.first_time;
            entry.settle_time = res.settle_time;
            if res.became_uncompiled {
                self.uncompiled_count += 1;
            }
            (existing, prev)
        } else {
            self.hold(node, doc);
            let base = if let Some(p) = Prop::from_raw(prop)
                && (p.is_inherited() || (p == Prop::Fill && doc.kind_of(node) == Some(NodeKind::Txt)))
            {
                self.inherited_value(node, p, time, doc)
            } else {
                doc.get_code(prop, node).unwrap_or(SceneValue::Number(0.0))
            };
            self.revision = self.revision.wrapping_add(1);
            let rev = self.revision;
            let index = self.entries.len();
            let (kv, kind) = Self::decompose(key);
            let mut timeline = TrackTimeline::new();
            let res = timeline.record(TrackKeyMeta { time, kind });
            self.index_by_key.insert(prop_key, index);
            self.entries.push(TrackEntry {
                key: prop_key,
                base,
                key_values: vec![kv],
                states: Vec::new(),
                timeline,
                compiled_count: 0,
                first_time: res.first_time,
                settle_time: res.settle_time,
                revision: rev,
            });
            self.uncompiled_count += 1;
            (index, 0)
        };
        if self.values_at.is_some() && prev_rev <= self.applied_revision {
            self.dirty_indices.push(index);
        }
    }

    pub fn mark_dirty(&mut self, node: usize, prop: usize) {
        if self.values_at.is_none() || self.entries.is_empty() {
            return;
        }
        if let Some(&idx) = self.index_by_key.get(&PropKey { node, prop }) {
            self.revision = self.revision.wrapping_add(1);
            let prev = self.entries[idx].revision;
            self.entries[idx].revision = self.revision;
            if prev <= self.applied_revision {
                self.dirty_indices.push(idx);
            }
        }
    }

    pub fn invalidate_tree(&mut self) {
        if !self.changes.is_empty() {
            self.applied = usize::MAX;
        }
    }

    pub fn record_change(&mut self, change: Change, time: f64, doc: &mut SceneDocument) {
        if self.base_tree.is_none() {
            let mut snapshot = HashMap::with_capacity(doc.nodes.len());
            for id in 1..doc.nodes.len() {
                if let Some(n) = doc.node(id) {
                    snapshot.insert(
                        id,
                        TreeLinks {
                            parent: n.parent,
                            children: n.children.clone(),
                        },
                    );
                }
            }
            self.base_tree = Some(snapshot);
        }
        match change {
            Change::Append { child, parent, .. } => {
                self.hold(child, doc);
                self.hold(parent, doc);
                self.record_parent(child, parent, time);
            }
            Change::Detach(child) => {
                self.hold(child, doc);
                self.record_parent(child, 0, time);
            }
        }
        let item = TimedChange { time, change };
        if self.changes.last().is_some_and(|last| last.time > time) {
            let mut lo = 0usize;
            let mut hi = self.changes.len();
            while lo < hi {
                let mid = (lo + hi) >> 1;
                if self.changes[mid].time <= time {
                    lo = mid + 1;
                } else {
                    hi = mid;
                }
            }
            self.changes.insert(lo, item);
            if lo < self.applied {
                self.applied = usize::MAX;
            }
        } else {
            self.changes.push(item);
        }
    }

    fn record_parent(&mut self, child: usize, parent: usize, time: f64) {
        let item = TimedParent { time, parent };
        let hist = self.parent_history.entry(child).or_default();
        if hist.last().is_none_or(|last| last.time <= time) {
            hist.push(item);
        } else {
            let mut lo = 0usize;
            let mut hi = hist.len();
            while lo < hi {
                let mid = (lo + hi) >> 1;
                if hist[mid].time <= time {
                    lo = mid + 1;
                } else {
                    hi = mid;
                }
            }
            hist.insert(lo, item);
        }
    }

    fn hold(&mut self, node: usize, doc: &mut SceneDocument) {
        if self.held.insert(node) {
            doc.hold(node);
        }
    }

    fn ensure_compiled(entry: &mut TrackEntry, kind: &PropKind) -> bool {
        let total = entry.key_values.len();
        let mut i = entry.compiled_count;
        if i == total {
            return false;
        }
        entry.states.reserve(total - entry.states.len());
        let mut current = if i == 0 { entry.base.clone() } else { entry.states[i - 1].current.clone() };
        while i < total {
            let (_, prev_mode, prev_weight, _) = entry.timeline.compile_step(i).unwrap();
            if i > 0 {
                match prev_mode {
                    EvalMode::ExactTo => current = entry.states[i - 1].to.clone(),
                    EvalMode::Blend => {
                        current = interpolate(kind, &entry.states[i - 1].from, &entry.states[i - 1].to, prev_weight);
                    }
                    EvalMode::Current => {}
                }
            }
            let state = match &entry.key_values[i] {
                TrackKeyValue::Set(v) => {
                    current = v.clone();
                    TrackState {
                        current: current.clone(),
                        from: current.clone(),
                        to: current.clone(),
                    }
                }
                TrackKeyValue::Unset => {
                    current = entry.base.clone();
                    TrackState {
                        current: current.clone(),
                        from: current.clone(),
                        to: current.clone(),
                    }
                }
                TrackKeyValue::To(target) => TrackState {
                    current: current.clone(),
                    from: current.clone(),
                    to: target.clone(),
                },
            };
            entry.states.push(state);
            i += 1;
        }
        entry.compiled_count = total;
        entry.timeline.mark_compiled(total);
        true
    }

    fn resolve_state(s: &TrackState, mode: EvalMode, weight: f64, kind: &PropKind) -> SceneValue {
        match mode {
            EvalMode::ExactTo => s.to.clone(),
            EvalMode::Blend => interpolate(kind, &s.from, &s.to, weight),
            EvalMode::Current => s.current.clone(),
        }
    }

    pub fn value(&mut self, node: usize, prop: usize, t: f64, doc: &SceneDocument) -> Option<SceneValue> {
        let (_, kind) = doc.prop_info(prop)?;
        let idx = *self.index_by_key.get(&PropKey { node, prop })?;
        if t < self.entries[idx].first_time {
            return Some(self.entries[idx].base.clone());
        }
        if self.uncompiled_count > 0 && Self::ensure_compiled(&mut self.entries[idx], &kind) {
            self.uncompiled_count -= 1;
        }
        let entry = &self.entries[idx];
        let q = entry.timeline.eval_at(t);
        if q.key_index < 0 {
            Some(entry.base.clone())
        } else {
            Some(Self::resolve_state(&entry.states[q.key_index as usize], q.mode, q.weight, &kind))
        }
    }

    pub fn inherited_value(&mut self, node: usize, p: Prop, t: f64, doc: &SceneDocument) -> SceneValue {
        let Some(kind) = doc.kind_of(node) else {
            return p.default_value();
        };
        if let Some(own) = self.own_value(node, p, t, doc) {
            return own;
        }
        if p == Prop::Fill && kind == NodeKind::Txt {
            let mut cur = self.parent(node, t, doc);
            while cur != 0 && doc.kind_of(cur) == Some(NodeKind::Txt) {
                if let Some(v) = self.own_value(cur, p, t, doc) {
                    return v;
                }
                cur = self.parent(cur, t, doc);
            }
        } else if p.is_inherited() {
            let mut cur = self.parent(node, t, doc);
            while cur != 0 {
                if let Some(v) = self.own_value(cur, p, t, doc) {
                    return v;
                }
                cur = self.parent(cur, t, doc);
            }
        }
        kind.default_value(p)
    }

    pub fn layout_enabled(&mut self, node: usize, t: f64, doc: &SceneDocument) -> bool {
        let mut at = node;
        while at != 0
            && let Some(kind) = doc.kind_of(at)
        {
            if kind.has_prop(Prop::Layout) {
                let val = self.own_value(at, Prop::Layout, t, doc).unwrap_or_else(|| kind.default_value(Prop::Layout));
                if let Some(enabled) = val.as_optional_bool() {
                    return enabled;
                }
            }
            at = self.parent(at, t, doc);
        }
        false
    }

    pub fn is_free(&mut self, node: usize, t: f64, doc: &SceneDocument) -> bool {
        let Some(kind) = doc.kind_of(node) else {
            return true;
        };
        let p = self.parent(node, t, doc);
        if p != 0
            && doc
                .kind_of(p)
                .is_some_and(|pk| pk.children() == crate::scene::nodes_generated::ChildMode::Inline)
        {
            return false;
        }
        if !kind.has_prop(Prop::Layout) || !self.layout_enabled(node, t, doc) {
            return true;
        }
        let mut lp = p;
        while lp != 0
            && let Some(pk) = doc.kind_of(lp)
        {
            if pk.has_prop(Prop::Layout) {
                return !self.layout_enabled(lp, t, doc);
            }
            lp = self.parent(lp, t, doc);
        }
        true
    }

    fn own_value(&mut self, node: usize, p: Prop, t: f64, doc: &SceneDocument) -> Option<SceneValue> {
        if let Some(v) = self.value(node, p as usize, t, doc) {
            return Some(v);
        }
        doc.own_value(p, node).cloned()
    }

    pub fn parent(&self, node: usize, t: f64, doc: &SceneDocument) -> usize {
        if let Some(hist) = self.parent_history.get(&node) {
            let mut lo = 0usize;
            let mut hi = hist.len();
            while lo < hi {
                let mid = (lo + hi) >> 1;
                if hist[mid].time <= t {
                    lo = mid + 1;
                } else {
                    hi = mid;
                }
            }
            if lo > 0 {
                return hist[lo - 1].parent;
            }
        }
        if let Some(base) = &self.base_tree {
            base.get(&node).map_or(0, |l| l.parent)
        } else {
            doc.parent_of(node).unwrap_or(0)
        }
    }

    pub fn apply(&mut self, doc: &mut SceneDocument, t: f64) {
        let doc_id = doc as *const SceneDocument as usize;
        if self.applied_doc_id != Some(doc_id) {
            self.applied_doc_id = Some(doc_id);
            self.values_at = None;
            self.applied_revision = 0;
            self.dirty_indices.clear();
            if !self.changes.is_empty() {
                self.applied = usize::MAX;
            }
        }
        let mut lo = 0usize;
        let mut hi = self.changes.len();
        while lo < hi {
            let mid = (lo + hi) >> 1;
            if self.changes[mid].time <= t {
                lo = mid + 1;
            } else {
                hi = mid;
            }
        }
        let due = lo;
        if due != self.applied {
            if (due < self.applied || self.applied == usize::MAX)
                && let Some(base) = &self.base_tree
            {
                for id in 1..doc.nodes.len() {
                    if doc.nodes[id].is_none() {
                        continue;
                    }
                    if let Some(n) = base.get(&id) {
                        let filtered: Vec<usize> = n.children.iter().copied().filter(|&c| doc.exists(c)).collect();
                        let node = doc.node_mut(id).unwrap();
                        node.parent = n.parent;
                        node.children = filtered;
                    } else {
                        let node = doc.node_mut(id).unwrap();
                        node.parent = 0;
                        node.children.clear();
                    }
                }
                self.applied = 0;
            }
            for idx in self.applied..due {
                match &self.changes[idx].change {
                    Change::Append { child, parent, before } => doc.link(*child, *parent, *before),
                    Change::Detach(child) => doc.unlink(*child),
                }
            }
            self.applied = due;
            doc.needs_layout = true;
        }

        let same_moment = self.values_at == Some(t);
        let custom_props = &doc.custom_props;
        let prop_kind = |prop_code: usize| -> PropKind {
            if let Some(p) = Prop::from_raw(prop_code) {
                p.kind()
            } else if let Some(i) = prop_code.checked_sub(SceneDocument::CUSTOM_BASE)
                && let Some(c) = custom_props.get(i)
            {
                c.kind.clone()
            } else {
                PropKind::Number { min: None, max: None }
            }
        };

        let mut updates: Vec<(usize, usize, SceneValue)> = Vec::new();
        if let Some(since) = self.values_at {
            if same_moment {
                let mut newly_compiled = 0usize;
                for &idx in &self.dirty_indices {
                    if idx >= self.entries.len() {
                        continue;
                    }
                    let kind = prop_kind(self.entries[idx].key.prop);
                    if self.uncompiled_count > 0 && Self::ensure_compiled(&mut self.entries[idx], &kind) {
                        newly_compiled += 1;
                    }
                    let entry = &self.entries[idx];
                    let q = entry.timeline.eval_at(t);
                    let val = if q.key_index < 0 {
                        entry.base.clone()
                    } else {
                        Self::resolve_state(&entry.states[q.key_index as usize], q.mode, q.weight, &kind)
                    };
                    updates.push((entry.key.prop, entry.key.node, val));
                }
                self.uncompiled_count = self.uncompiled_count.saturating_sub(newly_compiled);
            } else {
                let mut newly_compiled = 0usize;
                for entry in &mut self.entries {
                    let dirty = entry.revision > self.applied_revision;
                    if !dirty {
                        if t < entry.first_time && since < entry.first_time {
                            continue;
                        }
                        if t >= entry.settle_time && since >= entry.settle_time {
                            continue;
                        }
                    }
                    let kind = prop_kind(entry.key.prop);
                    if self.uncompiled_count > 0 && Self::ensure_compiled(entry, &kind) {
                        newly_compiled += 1;
                    }
                    let q = entry.timeline.eval_since(t, since, dirty);
                    if q.skip {
                        continue;
                    }
                    let val = if q.key_index < 0 {
                        entry.base.clone()
                    } else {
                        Self::resolve_state(&entry.states[q.key_index as usize], q.mode, q.weight, &kind)
                    };
                    updates.push((entry.key.prop, entry.key.node, val));
                }
                self.uncompiled_count = self.uncompiled_count.saturating_sub(newly_compiled);
            }
        } else {
            let mut newly_compiled = 0usize;
            for entry in &mut self.entries {
                let kind = prop_kind(entry.key.prop);
                if self.uncompiled_count > 0 && Self::ensure_compiled(entry, &kind) {
                    newly_compiled += 1;
                }
                let q = entry.timeline.eval_at(t);
                let val = if q.key_index < 0 {
                    entry.base.clone()
                } else {
                    Self::resolve_state(&entry.states[q.key_index as usize], q.mode, q.weight, &kind)
                };
                updates.push((entry.key.prop, entry.key.node, val));
            }
            self.uncompiled_count = self.uncompiled_count.saturating_sub(newly_compiled);
        }

        for (prop, node, val) in updates {
            doc.set_timed(prop, val, node);
        }

        self.values_at = Some(t);
        self.applied_revision = self.revision;
        self.dirty_indices.clear();
    }
}

pub fn interpolate(kind: &PropKind, a: &SceneValue, b: &SceneValue, k: f64) -> SceneValue {
    let mix = |x: f64, y: f64| x + (y - x) * k;
    match (a, b) {
        (SceneValue::Number(x), SceneValue::Number(y)) => {
            let mut v = mix(*x, *y);
            if let PropKind::Number { min, max } = kind {
                if let Some(lo) = min {
                    v = v.max(*lo);
                }
                if let Some(hi) = max {
                    v = v.min(*hi);
                }
            }
            SceneValue::Number(v)
        }
        (SceneValue::Length(crate::scene::values::SceneLength::Px(x)), SceneValue::Length(crate::scene::values::SceneLength::Px(y))) => {
            SceneValue::Length(crate::scene::values::SceneLength::Px(mix(*x, *y)))
        }
        (SceneValue::Length(crate::scene::values::SceneLength::Percent(x)), SceneValue::Length(crate::scene::values::SceneLength::Percent(y))) => {
            SceneValue::Length(crate::scene::values::SceneLength::Percent(mix(*x, *y)))
        }
        (SceneValue::Edges(x), SceneValue::Edges(y)) => SceneValue::Edges([mix(x[0], y[0]), mix(x[1], y[1]), mix(x[2], y[2]), mix(x[3], y[3])]),
        (SceneValue::Vec2(x0, y0), SceneValue::Vec2(x1, y1)) => SceneValue::Vec2(mix(*x0, *x1), mix(*y0, *y1)),
        (SceneValue::Numbers(x), SceneValue::Numbers(y)) if x.len() == y.len() => {
            SceneValue::Numbers(x.iter().zip(y.iter()).map(|(p, q)| mix(*p, *q)).collect())
        }
        (SceneValue::Points(x), SceneValue::Points(y)) if x.len() == y.len() => {
            SceneValue::Points(x.iter().zip(y.iter()).map(|((x0, y0), (x1, y1))| (mix(*x0, *x1), mix(*y0, *y1))).collect())
        }
        (SceneValue::Color(x), SceneValue::Color(y)) => SceneValue::Color(mix_color(*x, *y, k)),
        (SceneValue::Paint(x), SceneValue::Paint(y)) => SceneValue::Paint(mix_paint(x, y, k).unwrap_or_else(|| if k < 1.0 { x.clone() } else { y.clone() })),
        (SceneValue::Shadows(x), SceneValue::Shadows(y)) if x.len() == y.len() => SceneValue::Shadows(
            x.iter()
                .zip(y.iter())
                .map(|(p, q)| UIShadow {
                    x: mix(p.x, q.x),
                    y: mix(p.y, q.y),
                    blur: mix(p.blur, q.blur).max(0.0),
                    spread: mix(p.spread, q.spread),
                    color: mix_color(p.color, q.color, k),
                    inset: if k < 1.0 { p.inset } else { q.inset },
                })
                .collect(),
        ),
        _ => a.clone(),
    }
}

pub fn mix_color(x: UIColor, y: UIColor, k: f64) -> UIColor {
    let lin = |c: f64| {
        if c <= 0.04045 { c / 12.92 } else { ((c + 0.055) / 1.055).powf(2.4) }
    };
    let enc = |c: f64| {
        if c <= 0.0031308 {
            c * 12.92
        } else {
            1.055 * c.max(0.0).powf(1.0 / 2.4) - 0.055
        }
    };
    let ch = |p: f64, q: f64| enc(lin(p) + (lin(q) - lin(p)) * k).max(0.0).min(1.0);
    UIColor::new(ch(x.r, y.r), ch(x.g, y.g), ch(x.b, y.b), (x.a + (y.a - x.a) * k).max(0.0).min(1.0))
}

pub fn mix_paint(a: &ScenePaint, b: &ScenePaint, k: f64) -> Option<ScenePaint> {
    let mix = |x: f64, y: f64| x + (y - x) * k;
    let mix_length = |x: Option<UILength>, y: Option<UILength>| -> Option<Option<UILength>> {
        match (x, y) {
            (None, None) => Some(None),
            (Some(UILength::Px(p)), Some(UILength::Px(q))) => Some(Some(UILength::Px(mix(p, q)))),
            (Some(UILength::Percent(p)), Some(UILength::Percent(q))) => Some(Some(UILength::Percent(mix(p, q)))),
            _ => None,
        }
    };
    let mix_stops = |s: &[UIStopSpec], t: &[UIStopSpec]| -> Option<Vec<UIStopSpec>> {
        if s.len() != t.len() {
            return None;
        }
        let mut out = Vec::with_capacity(s.len());
        for (p, q) in s.iter().zip(t.iter()) {
            let position = mix_length(p.position, q.position)?;
            out.push(UIStopSpec {
                color: mix_color(p.color, q.color, k),
                position,
            });
        }
        Some(out)
    };
    let solid = |c: UIColor, g: &UIGradientSpec| -> UIGradientSpec {
        match g {
            UIGradientSpec::Linear { angle, stops } => UIGradientSpec::Linear {
                angle: *angle,
                stops: stops
                    .iter()
                    .map(|s| UIStopSpec {
                        color: c,
                        position: s.position,
                    })
                    .collect(),
            },
            UIGradientSpec::Radial { circle, size, center, stops } => UIGradientSpec::Radial {
                circle: *circle,
                size: *size,
                center: *center,
                stops: stops
                    .iter()
                    .map(|s| UIStopSpec {
                        color: c,
                        position: s.position,
                    })
                    .collect(),
            },
        }
    };

    match (a, b) {
        (ScenePaint::Color(x), ScenePaint::Color(y)) => Some(ScenePaint::Color(mix_color(*x, *y, k))),
        (ScenePaint::Color(x), ScenePaint::Gradient(g)) => mix_paint(&ScenePaint::Gradient(solid(*x, g)), b, k),
        (ScenePaint::Gradient(g), ScenePaint::Color(y)) => mix_paint(a, &ScenePaint::Gradient(solid(*y, g)), k),
        (ScenePaint::Gradient(UIGradientSpec::Linear { angle: p, stops: s }), ScenePaint::Gradient(UIGradientSpec::Linear { angle: q, stops: t })) => {
            mix_stops(s, t).map(|stops| ScenePaint::Gradient(UIGradientSpec::Linear { angle: mix(*p, *q), stops }))
        }
        (
            ScenePaint::Gradient(UIGradientSpec::Radial {
                circle: c1,
                size: z1,
                center: o1,
                stops: s,
            }),
            ScenePaint::Gradient(UIGradientSpec::Radial {
                circle: c2,
                size: z2,
                center: o2,
                stops: t,
            }),
        ) => {
            if c1 != c2 {
                return None;
            }
            let stops = mix_stops(s, t)?;
            let cx = mix_length(Some(o1[0]), Some(o2[0]))?;
            let cy = mix_length(Some(o1[1]), Some(o2[1]))?;
            let size = match (z1, z2) {
                (UIRadialSize::Explicit(a1, b1), UIRadialSize::Explicit(a2, b2)) => {
                    let ra = mix_length(Some(*a1), Some(*a2))?;
                    let rb = mix_length(*b1, *b2)?;
                    UIRadialSize::Explicit(ra.unwrap_or(UILength::Px(0.0)), rb)
                }
                _ if z1 == z2 => *z1,
                _ => return None,
            };
            Some(ScenePaint::Gradient(UIGradientSpec::Radial {
                circle: *c1,
                size,
                center: [cx.unwrap_or(UILength::Percent(50.0)), cy.unwrap_or(UILength::Percent(50.0))],
                stops,
            }))
        }
        (ScenePaint::Layers(x), ScenePaint::Layers(y)) => {
            if x.len() != y.len() {
                return None;
            }
            let mut out = Vec::with_capacity(x.len());
            for (p, q) in x.iter().zip(y.iter()) {
                out.push(mix_paint(p, q, k)?);
            }
            Some(ScenePaint::Layers(out))
        }
        (ScenePaint::ByLook(x), ScenePaint::ByLook(y)) => {
            if x.len() != y.len() || x.iter().zip(y.iter()).any(|(p, q)| p.look != q.look) {
                return None;
            }
            let mut out = Vec::with_capacity(x.len());
            for (p, q) in x.iter().zip(y.iter()) {
                out.push(LookPaint {
                    look: p.look.clone(),
                    paint: mix_paint(&p.paint, &q.paint, k)?,
                });
            }
            Some(ScenePaint::ByLook(out))
        }
        (ScenePaint::Hand(x), ScenePaint::Hand(y)) if x.kind() == y.kind() => {
            let mixed: Vec<f64> = x.numbers().into_iter().zip(y.numbers()).map(|(p, q)| mix(p, q)).collect();
            HandPaint::make(x.kind(), &mixed).map(ScenePaint::Hand)
        }
        (ScenePaint::Tile((w1, h1), x), ScenePaint::Tile((w2, h2), y)) => {
            mix_paint(x, y, k).map(|inner| ScenePaint::Tile((mix(*w1, *w2), mix(*h1, *h2)), Box::new(inner)))
        }
        _ => None,
    }
}
