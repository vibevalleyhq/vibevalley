//! Dense 2D scene node table, custom classes/properties, tree mutations, and frame bounds.

use std::collections::HashSet;
use std::ffi::c_void;

use crate::scene::layout::ScenePass;
use crate::scene::nodes_generated::{ChildMode, NodeKind, Prop};
use crate::scene::paint::RectF64;
use crate::scene::values::{PropKind, SceneError, SceneValue};

use v_gfx::style::svg::{PATH_VERB_CLOSE, PATH_VERB_LINE, PATH_VERB_MOVE, parse_path_data};

/// Image dimensions and native asset handle returned by `SceneCallbacks::measure_image`.
#[derive(Debug, Clone, Copy, Default)]
pub struct ImageInfo {
    pub id: isize,
    pub width: f64,
    pub height: f64,
    pub pixel_width: f64,
    pub pixel_height: f64,
}

/// Text run glyph & metrics pushed by Swift's `query_text` callback during `display_list`.
#[derive(Debug, Clone)]
pub struct TextRunData {
    pub font_ptr: usize,
    pub font_ascent: f64,
    pub font_descent: f64,
    pub font_x_height: f64,
    pub font_underline_pos: f64,
    pub font_underline_thickness: f64,
    pub glyphs: Vec<u16>,
    pub pos_x: Vec<f64>,
    pub pos_y: Vec<f64>,
    pub advances: Vec<f64>,
    pub indices: Vec<usize>,
    pub piece: usize,
}

#[derive(Debug, Clone)]
pub struct TextLineData {
    pub runs: Vec<TextRunData>,
    pub width: f64,
    pub top: f64,
    pub height: f64,
    pub baseline: f64,
}

#[derive(Debug, Clone, Default)]
pub struct TextLayoutData {
    pub lines: Vec<TextLineData>,
    pub character_starts: Vec<usize>,
    pub piece_nodes: Vec<usize>,
}

/// Callbacks supplied by Swift (`SceneText.swift` CoreText layout, image dimensions, node drop).
#[repr(C)]
#[derive(Clone, Copy)]
pub struct SceneCallbacks {
    pub user_data: *mut c_void,
    pub measure_text: Option<unsafe extern "C" fn(user_data: *mut c_void, req: *const DollySceneTextRequest, out_w: *mut f64, out_h: *mut f64)>,
    pub query_text: Option<unsafe extern "C" fn(user_data: *mut c_void, node_id: usize, sink: *mut c_void) -> bool>,
    pub measure_image: Option<
        unsafe extern "C" fn(
            user_data: *mut c_void,
            src_ptr: *const u8,
            src_len: usize,
            out_has: *mut bool,
            out_id: *mut isize,
            out_w: *mut f64,
            out_h: *mut f64,
            out_pw: *mut f64,
            out_ph: *mut f64,
        ),
    >,
    pub drop_node: Option<unsafe extern "C" fn(user_data: *mut c_void, node_id: usize)>,
}

impl Default for SceneCallbacks {
    fn default() -> Self {
        Self {
            user_data: std::ptr::null_mut(),
            measure_text: None,
            query_text: None,
            measure_image: None,
            drop_node: None,
        }
    }
}

#[repr(C)]
pub struct DollySceneTextPiece {
    pub text_ptr: *const u8,
    pub text_len: usize,
    pub families_ptr: *const u8,
    pub families_len: usize,
    pub size: f64,
    pub weight: f32,
    pub italic: bool,
    pub letter_spacing: f64,
    pub has_width: bool,
    pub width: f32,
    pub has_optical_size: bool,
    pub optical_size: f32,
}

/// `mode`: 0 = measure with optional `max_width`, 1 = layout + commit onto node, 2 = minContent only.
#[repr(C)]
pub struct DollySceneTextRequest {
    pub node_id: usize,
    pub parts_ptr: *const usize,
    pub parts_len: usize,
    pub pieces_ptr: *const DollySceneTextPiece,
    pub pieces_len: usize,
    pub line_height_is_px: bool,
    pub line_height_val: f64,
    pub wraps: bool,
    pub preserves: bool,
    pub paragraph_count: usize,
    pub mode: u8,
    pub has_max_width: bool,
    pub max_width: f64,
}

#[derive(Debug, Clone)]
pub struct CustomProp {
    pub name: String,
    pub kind: PropKind,
    pub default_value: SceneValue,
}

#[derive(Debug, Clone)]
pub struct CustomClass {
    pub name: String,
    pub props: Vec<usize>,
}

#[derive(Debug, Clone)]
pub struct SceneNode {
    pub kind: NodeKind,
    pub parent: usize,
    pub children: Vec<usize>,
    pub values: Vec<Option<SceneValue>>,
    pub holders: i32,
    pub size: (f64, f64),
    pub flow: Option<(f64, f64)>,
    pub shape_bounds: Option<RectF64>,
    pub shape_cmds: Vec<f64>,
    pub has_shape: bool,
    pub shape_dirty: bool,
    pub draws: bool,
    pub klass: Option<usize>,
    pub custom: Vec<Option<SceneValue>>,
}

impl SceneNode {
    pub fn new(kind: NodeKind) -> Self {
        Self {
            kind,
            parent: 0,
            children: Vec::new(),
            values: vec![None; Prop::COUNT],
            holders: 0,
            size: (0.0, 0.0),
            flow: None,
            shape_bounds: None,
            shape_cmds: Vec::new(),
            has_shape: false,
            shape_dirty: true,
            draws: false,
            klass: None,
            custom: Vec::new(),
        }
    }

    pub fn set_timed(&mut self, code: usize, v: SceneValue, classes: &[CustomClass], needs_layout: &mut bool) {
        if let Some(p) = Prop::from_raw(code) {
            if self.values[p as usize].as_ref() == Some(&v) {
                return;
            }
            self.values[p as usize] = Some(v);
            if p.affects_layout() {
                *needs_layout = true;
            }
            if matches!(p, Prop::Data | Prop::Points | Prop::Closed) {
                self.shape_dirty = true;
            }
        } else if let Some(k) = self.klass {
            let first = classes[k].props.first().copied().unwrap_or(0);
            if code >= first {
                let i = code - first;
                if i < self.custom.len() && self.custom[i].as_ref() != Some(&v) {
                    self.custom[i] = Some(v);
                }
            }
        }
    }

    pub fn value_or_default(&self, p: Prop) -> SceneValue {
        if let Some(v) = &self.values[p as usize] {
            v.clone()
        } else {
            self.kind.default_value(p)
        }
    }
}

pub struct SceneDocument {
    pub custom_props: Vec<CustomProp>,
    pub classes: Vec<CustomClass>,
    pub nodes: Vec<Option<SceneNode>>,
    pub needs_layout: bool,
    pub laid_out: Option<(usize, f64, f64)>,
    pub roots: HashSet<usize>,
    pub pass: ScenePass,
    pub callbacks: SceneCallbacks,
}

impl SceneDocument {
    pub const CUSTOM_BASE: usize = 4096;

    pub fn new(callbacks: SceneCallbacks) -> Self {
        Self {
            custom_props: Vec::new(),
            classes: Vec::new(),
            nodes: vec![None],
            needs_layout: true,
            laid_out: None,
            roots: HashSet::new(),
            pass: ScenePass::new(),
            callbacks,
        }
    }

    #[inline]
    pub fn node(&self, id: usize) -> Option<&SceneNode> {
        if id > 0 && id < self.nodes.len() { self.nodes[id].as_ref() } else { None }
    }

    #[inline]
    pub fn node_mut(&mut self, id: usize) -> Option<&mut SceneNode> {
        if id > 0 && id < self.nodes.len() { self.nodes[id].as_mut() } else { None }
    }

    pub fn create(&mut self, kind: NodeKind, klass: Option<usize>, draws: bool) -> usize {
        let id = self.nodes.len();
        let mut n = SceneNode::new(kind);
        n.draws = draws;
        n.holders = 1;
        if let Some(k) = klass
            && k < self.classes.len()
        {
            n.klass = Some(k);
            n.custom = vec![None; self.classes[k].props.len()];
        }
        self.nodes.push(Some(n));
        id
    }

    pub fn define_class(&mut self, name: String, props: Vec<CustomProp>) -> usize {
        let first = self.custom_props.len();
        let count = props.len();
        self.custom_props.extend(props);
        let codes = (0..count).map(|i| Self::CUSTOM_BASE + first + i).collect();
        self.classes.push(CustomClass { name, props: codes });
        self.classes.len() - 1
    }

    pub fn add_prop(&mut self, prop: CustomProp, klass: usize) -> Result<usize, SceneError> {
        if self.classes.is_empty() || klass != self.classes.len() - 1 {
            let label = self.class_name(klass).map(str::to_string).unwrap_or_else(|| format!("class {klass}"));
            return Err(SceneError(format!("{label}: properties are added to the class defined last")));
        }
        if self.nodes.iter().any(|slot| slot.as_ref().is_some_and(|n| n.klass == Some(klass))) {
            return Err(SceneError(format!(
                "{}: a property is added before any node of the class is made",
                self.classes[klass].name
            )));
        }
        let code = Self::CUSTOM_BASE + self.custom_props.len();
        self.custom_props.push(prop);
        self.classes[klass].props.push(code);
        Ok(code)
    }

    pub fn class_name(&self, klass: usize) -> Option<&str> {
        self.classes.get(klass).map(|c| c.name.as_str())
    }

    pub fn first_code(&self, klass: usize) -> usize {
        self.classes
            .get(klass)
            .and_then(|c| c.props.first().copied())
            .unwrap_or(Self::CUSTOM_BASE + self.custom_props.len())
    }

    pub fn prop_info(&self, code: usize) -> Option<(String, PropKind)> {
        if let Some(p) = Prop::from_raw(code) {
            return Some((p.name().to_string(), p.kind()));
        }
        let i = code.checked_sub(Self::CUSTOM_BASE)?;
        self.custom_props.get(i).map(|c| (c.name.clone(), c.kind.clone()))
    }

    pub fn custom_codes(&self, id: usize) -> &[usize] {
        self.node(id).and_then(|n| n.klass).map_or(&[], |k| self.classes[k].props.as_slice())
    }

    pub fn kind_name(&self, id: usize) -> &str {
        let Some(n) = self.node(id) else {
            return "";
        };
        n.klass.map_or_else(|| n.kind.name(), |k| self.classes[k].name.as_str())
    }

    fn slot(&self, n: &SceneNode, code: usize) -> Option<usize> {
        let k = n.klass?;
        let first = self.classes[k].props.first().copied().unwrap_or(0);
        let i = code.checked_sub(first)?;
        if i < n.custom.len() { Some(i) } else { None }
    }

    #[inline]
    pub fn exists(&self, id: usize) -> bool {
        self.node(id).is_some()
    }

    #[inline]
    pub fn kind_of(&self, id: usize) -> Option<NodeKind> {
        self.node(id).map(|n| n.kind)
    }

    #[inline]
    pub fn parent_of(&self, id: usize) -> Option<usize> {
        let n = self.node(id)?;
        if n.parent == 0 { None } else { Some(n.parent) }
    }

    #[inline]
    pub fn children_of(&self, id: usize) -> &[usize] {
        self.node(id).map_or(&[], |n| n.children.as_slice())
    }

    #[inline]
    pub fn size_of(&self, id: usize) -> (f64, f64) {
        self.node(id).map_or((0.0, 0.0), |n| n.size)
    }

    pub fn append(&mut self, child: usize, parent: usize, before: Option<usize>) -> Result<(), SceneError> {
        let p_kind = self.node(parent).ok_or_else(|| SceneError(format!("no node {parent}")))?.kind;
        let c_kind = self.node(child).ok_or_else(|| SceneError(format!("no node {child}")))?.kind;
        if p_kind.children() == ChildMode::None {
            return Err(SceneError(format!("a {} has no children", p_kind.name())));
        }
        if p_kind.children() == ChildMode::Inline && c_kind != NodeKind::Txt {
            return Err(SceneError("a Txt's children must be Txt nodes or strings".to_string()));
        }
        let mut a = Some(parent);
        while let Some(x) = a {
            if x == child {
                return Err(SceneError("a node cannot be put inside itself".to_string()));
            }
            a = self.parent_of(x);
        }
        self.unlink(child);
        if let Some(p_node) = self.node_mut(parent) {
            let at = before
                .and_then(|b| p_node.children.iter().position(|&c| c == b))
                .unwrap_or(p_node.children.len());
            p_node.children.insert(at, child);
        }
        if let Some(c_node) = self.node_mut(child) {
            c_node.parent = parent;
        }
        self.needs_layout = true;
        Ok(())
    }

    pub fn detach(&mut self, child: usize) {
        if !self.exists(child) {
            return;
        }
        self.unlink(child);
        self.needs_layout = true;
        self.free_if_loose(child);
    }

    pub fn unlink(&mut self, child: usize) {
        let parent = match self.node_mut(child) {
            Some(c) if c.parent != 0 => {
                let p = c.parent;
                c.parent = 0;
                p
            }
            _ => return,
        };
        if let Some(p_node) = self.node_mut(parent) {
            p_node.children.retain(|&c| c != child);
        }
    }

    pub fn link(&mut self, child: usize, parent: usize, before: Option<usize>) {
        if !self.exists(child) || !self.exists(parent) {
            return;
        }
        self.unlink(child);
        if let Some(p_node) = self.node_mut(parent) {
            let at = before
                .and_then(|b| p_node.children.iter().position(|&c| c == b))
                .unwrap_or(p_node.children.len());
            p_node.children.insert(at, child);
        }
        if let Some(c_node) = self.node_mut(child) {
            c_node.parent = parent;
        }
    }

    pub fn set_timed(&mut self, code: usize, v: SceneValue, id: usize) {
        let mut layout_changed = false;
        let classes = std::mem::take(&mut self.classes);
        if let Some(n) = self.node_mut(id) {
            n.set_timed(code, v, &classes, &mut layout_changed);
        }
        self.classes = classes;
        if layout_changed {
            self.needs_layout = true;
        }
    }

    pub fn hold(&mut self, id: usize) {
        if let Some(n) = self.node_mut(id) {
            n.holders += 1;
        }
    }

    pub fn release(&mut self, id: usize) {
        if let Some(n) = self.node_mut(id) {
            n.holders -= 1;
        }
        self.free_if_loose(id);
    }

    fn free_if_loose(&mut self, id: usize) {
        let should_free = self.node(id).is_some_and(|n| n.holders <= 0 && n.parent == 0 && !self.roots.contains(&id));
        if !should_free {
            return;
        }
        let kids = self.nodes[id].take().map(|n| n.children).unwrap_or_default();
        if let Some(drop_cb) = self.callbacks.drop_node {
            unsafe { drop_cb(self.callbacks.user_data, id) };
        }
        for c in kids {
            if let Some(cn) = self.node_mut(c) {
                cn.parent = 0;
            }
            self.free_if_loose(c);
        }
    }

    pub fn set_root(&mut self, id: Option<usize>) {
        let old: Vec<usize> = self.roots.drain().collect();
        for r in old {
            self.free_if_loose(r);
        }
        if let Some(id) = id {
            self.roots.insert(id);
        }
        self.needs_layout = true;
    }

    pub fn check(&self, p: Prop, v: &SceneValue, id: usize) -> Result<(), SceneError> {
        let n = self.node(id).ok_or_else(|| SceneError(format!("no node {id}")))?;
        let kind = n.kind;
        if !kind.has_prop(p) {
            return Err(SceneError(format!("a {} has no property {}", kind.name(), p.name())));
        }
        if !p.kind().accepts(v) {
            return Err(SceneError(format!("{}.{} cannot be {v:?}", kind.name(), p.name())));
        }
        Ok(())
    }

    pub fn set(&mut self, p: Prop, v: SceneValue, id: usize) -> Result<(), SceneError> {
        self.check(p, &v, id)?;
        let Some(n) = self.node_mut(id) else {
            return Err(SceneError(format!("unknown node {id}")));
        };
        if n.values[p as usize].as_ref() == Some(&v) {
            return Ok(());
        }
        n.values[p as usize] = Some(v);
        if matches!(p, Prop::Data | Prop::Points | Prop::Closed) {
            n.shape_dirty = true;
        }
        if p.affects_layout() {
            self.needs_layout = true;
        }
        Ok(())
    }

    pub fn unset(&mut self, p: Prop, id: usize) {
        let Some(n) = self.node_mut(id) else {
            return;
        };
        if n.values[p as usize].is_none() {
            return;
        }
        n.values[p as usize] = None;
        if matches!(p, Prop::Data | Prop::Points | Prop::Closed) {
            n.shape_dirty = true;
        }
        if p.affects_layout() {
            self.needs_layout = true;
        }
    }

    pub fn get(&self, p: Prop, id: usize) -> SceneValue {
        let Some(n) = self.node(id) else {
            return p.default_value();
        };
        self.node_value(n, p)
    }

    pub fn check_code(&self, code: usize, v: &SceneValue, id: usize) -> Result<(), SceneError> {
        if let Some(p) = Prop::from_raw(code) {
            return self.check(p, v, id);
        }
        let n = self.node(id).ok_or_else(|| SceneError(format!("no node {id}")))?;
        let i = self
            .slot(n, code)
            .ok_or_else(|| SceneError(format!("a {} has no property {code}", self.kind_name(id))))?;
        let Some(klass_idx) = n.klass else {
            return Err(SceneError(format!("a {} has no property {code}", self.kind_name(id))));
        };
        let prop_idx = self.classes[klass_idx].props[i] - Self::CUSTOM_BASE;
        let c = &self.custom_props[prop_idx];
        if !c.kind.accepts(v) {
            return Err(SceneError(format!("{}.{} cannot be {v:?}", self.kind_name(id), c.name)));
        }
        Ok(())
    }

    pub fn set_code(&mut self, code: usize, v: SceneValue, id: usize) -> Result<(), SceneError> {
        if let Some(p) = Prop::from_raw(code) {
            return self.set(p, v, id);
        }
        self.check_code(code, &v, id)?;
        let Some(n) = self.node(id) else {
            return Err(SceneError(format!("unknown node {id}")));
        };
        let Some(i) = self.slot(n, code) else {
            return Err(SceneError(format!("a {} has no property {code}", self.kind_name(id))));
        };
        if let Some(node) = self.node_mut(id) {
            node.custom[i] = Some(v);
        }
        Ok(())
    }

    pub fn unset_code(&mut self, code: usize, id: usize) {
        if let Some(p) = Prop::from_raw(code) {
            self.unset(p, id);
            return;
        }
        let Some(n) = self.node(id) else {
            return;
        };
        let Some(i) = self.slot(n, code) else {
            return;
        };
        if let Some(node) = self.node_mut(id) {
            node.custom[i] = None;
        }
    }

    pub fn is_set(&self, code: usize, id: usize) -> bool {
        let Some(n) = self.node(id) else {
            return false;
        };
        if let Some(p) = Prop::from_raw(code) {
            return n.values[p as usize].is_some();
        }
        self.slot(n, code).is_some_and(|i| n.custom[i].is_some())
    }

    pub fn own_value(&self, p: Prop, id: usize) -> Option<&SceneValue> {
        self.node(id)?.values[p as usize].as_ref()
    }

    pub fn get_code(&self, code: usize, id: usize) -> Option<SceneValue> {
        if let Some(p) = Prop::from_raw(code) {
            return Some(self.get(p, id));
        }
        let n = self.node(id)?;
        let i = self.slot(n, code)?;
        Some(
            n.custom[i]
                .clone()
                .unwrap_or_else(|| self.custom_props[code - Self::CUSTOM_BASE].default_value.clone()),
        )
    }

    pub fn node_value(&self, n: &SceneNode, p: Prop) -> SceneValue {
        if let Some(own) = &n.values[p as usize] {
            return own.clone();
        }
        if p == Prop::Fill
            && n.kind == NodeKind::Txt
            && let Some(parent) = self.node(n.parent)
            && parent.kind == NodeKind::Txt
        {
            return self.node_value(parent, p);
        }
        if p.is_inherited() {
            let mut ancestor = n.parent;
            while let Some(a) = self.node(ancestor) {
                if let Some(explicit) = &a.values[p as usize] {
                    return explicit.clone();
                }
                ancestor = a.parent;
            }
        }
        n.kind.default_value(p)
    }

    pub fn inner_text(&self, id: usize) -> String {
        let Some(n) = self.node(id) else {
            return String::new();
        };
        if n.kind != NodeKind::Txt {
            return String::new();
        }
        let mut out = self.node_value(n, Prop::Text).as_str().to_string();
        for &c in &n.children {
            out.push_str(&self.inner_text(c));
        }
        out
    }

    pub fn layout(&mut self, root: usize, width: f64, height: f64) {
        if !self.needs_layout
            && let Some((lr, lw, lh)) = self.laid_out
            && lr == root
            && lw == width
            && lh == height
        {
            return;
        }
        self.run_layout(root, width, height);
        self.needs_layout = false;
        self.laid_out = Some((root, width, height));
    }

    pub fn frame_of(&self, id: usize) -> RectF64 {
        let Some(n) = self.node(id) else {
            return RectF64::ZERO;
        };
        let b = self.box_rect(n);
        let mut corners = [(b.min_x(), b.min_y()), (b.max_x(), b.min_y()), (b.min_x(), b.max_y()), (b.max_x(), b.max_y())];
        let mut x = Some(id);
        while let Some(i) = x {
            let Some(current) = self.node(i) else {
                break;
            };
            if let Some(h) = self.warp(i, current) {
                for corner in &mut corners {
                    let (px, py) = *corner;
                    let w = h[6] * px + h[7] * py + h[8];
                    *corner = ((h[0] * px + h[1] * py + h[2]) / w, (h[3] * px + h[4] * py + h[5]) / w);
                }
            } else {
                let m = self.placement(i, current);
                for corner in &mut corners {
                    *corner = m.apply_point(corner.0, corner.1);
                }
            }
            x = if current.parent == 0 { None } else { Some(current.parent) };
        }
        let (ox, oy) = self.laid_out.map_or((0.0, 0.0), |(_, w, h)| (w / 2.0, h / 2.0));
        let mut min_x = f64::INFINITY;
        let mut max_x = f64::NEG_INFINITY;
        let mut min_y = f64::INFINITY;
        let mut max_y = f64::NEG_INFINITY;
        for (cx, cy) in corners {
            let x = cx + ox;
            let y = cy + oy;
            if x < min_x {
                min_x = x;
            }
            if x > max_x {
                max_x = x;
            }
            if y < min_y {
                min_y = y;
            }
            if y > max_y {
                max_y = y;
            }
        }
        RectF64::new(min_x, min_y, max_x - min_x, max_y - min_y)
    }

    pub fn call_image_info_cb(&self, src: &str) -> Option<ImageInfo> {
        let cb = self.callbacks.measure_image?;
        let mut has = false;
        let mut id = 0isize;
        let mut w = 0.0;
        let mut h = 0.0;
        let mut pw = 0.0;
        let mut ph = 0.0;
        unsafe {
            cb(
                self.callbacks.user_data,
                src.as_ptr(),
                src.len(),
                &mut has,
                &mut id,
                &mut w,
                &mut h,
                &mut pw,
                &mut ph,
            )
        };
        if has {
            Some(ImageInfo {
                id,
                width: w,
                height: h,
                pixel_width: pw,
                pixel_height: ph,
            })
        } else {
            None
        }
    }

    pub fn call_query_text_cb(&self, node_id: usize) -> Option<TextLayoutData> {
        let cb = self.callbacks.query_text?;
        let mut data = TextLayoutData::default();
        let ok = unsafe { cb(self.callbacks.user_data, node_id, &mut data as *mut TextLayoutData as *mut c_void) };
        if ok { Some(data) } else { None }
    }

    pub fn tree_info_for_ids(&self, ids: &[f64], out_parents: &mut [f64], out_index: &mut [f64]) {
        use std::collections::{HashMap, HashSet};
        let mut child_order: HashMap<usize, usize> = HashMap::with_capacity(ids.len());
        let mut indexed_parents: HashSet<usize> = HashSet::new();
        for i in 0..ids.len() {
            let id_f = ids[i];
            let id = if id_f >= 0.0 && id_f.is_finite() { id_f as usize } else { 0 };
            let Some(node) = self.node(id) else {
                out_parents[i] = 0.0;
                out_index[i] = -1.0;
                continue;
            };
            let parent = node.parent;
            out_parents[i] = parent as f64;
            if parent == 0 {
                out_index[i] = -1.0;
            } else {
                if indexed_parents.insert(parent)
                    && let Some(p) = self.node(parent)
                {
                    for (pos, &child_id) in p.children.iter().enumerate() {
                        child_order.insert(child_id, pos);
                    }
                }
                out_index[i] = child_order.get(&id).map_or(-1.0, |&pos| pos as f64);
            }
        }
    }

    pub fn refresh_shape(&mut self, id: usize) {
        let Some(n) = self.node(id) else {
            return;
        };
        if !n.shape_dirty {
            return;
        }
        let (has_shape, cmds, bounds) = match n.kind {
            NodeKind::Path => {
                let d = self.node_value(n, Prop::Data);
                let cmds = parse_path_data(d.as_str());
                let bounds = crate::scene::paint::path_tight_bounds(&cmds);
                (true, cmds, Some(bounds))
            }
            NodeKind::Line => {
                let pts_val = self.node_value(n, Prop::Points);
                let pts = pts_val.as_points();
                if let Some(&first) = pts.first() {
                    let closed = n.kind.has_prop(Prop::Closed) && self.node_value(n, Prop::Closed).as_bool() && pts.len() > 2;
                    let mut cmds = Vec::with_capacity(pts.len() * 3 + if closed { 1 } else { 0 });
                    cmds.push(PATH_VERB_MOVE);
                    cmds.push(first.0);
                    cmds.push(first.1);
                    let mut min_x = first.0;
                    let mut max_x = first.0;
                    let mut min_y = first.1;
                    let mut max_y = first.1;
                    for &(x, y) in &pts[1..] {
                        cmds.push(PATH_VERB_LINE);
                        cmds.push(x);
                        cmds.push(y);
                        if x < min_x {
                            min_x = x;
                        }
                        if x > max_x {
                            max_x = x;
                        }
                        if y < min_y {
                            min_y = y;
                        }
                        if y > max_y {
                            max_y = y;
                        }
                    }
                    if closed {
                        cmds.push(PATH_VERB_CLOSE);
                    }
                    (true, cmds, Some(RectF64::new(min_x, min_y, max_x - min_x, max_y - min_y)))
                } else {
                    (false, Vec::new(), None)
                }
            }
            _ => (false, Vec::new(), None),
        };
        if let Some(n) = self.node_mut(id) {
            n.has_shape = has_shape;
            n.shape_cmds = cmds;
            n.shape_bounds = bounds;
            n.shape_dirty = false;
        }
    }
}
