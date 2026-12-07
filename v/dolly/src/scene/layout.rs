//! Taffy 0.16 flexbox layout, inherited text style resolution, CJK-aware whitespace normalization,
//! and fast paths for free nodes, `Txt`, and empty padded boxes.

use std::collections::HashSet;

use taffy::compute_leaf_layout;
use taffy::prelude::*;

use crate::scene::document::{DollySceneTextPiece, DollySceneTextRequest, SceneDocument, SceneNode};
use crate::scene::nodes_generated::{ChildMode, NodeKind, Prop, choice};
use crate::scene::values::{SceneLength, SceneValue};

#[derive(Debug, Clone)]
pub struct TextPieceSpec {
    pub text: String,
    pub families: String,
    pub size: f64,
    pub weight: f32,
    pub italic: bool,
    pub letter_spacing: f64,
    pub width: Option<f32>,
    pub optical_size: Option<f32>,
}

#[derive(Debug, Clone)]
pub struct TextSpec {
    pub parts: Vec<usize>,
    pub pieces: Vec<TextPieceSpec>,
    pub line_height_is_px: bool,
    pub line_height_val: f64,
    pub wraps: bool,
    pub preserves: bool,
    pub paragraph_count: usize,
}

impl TextSpec {
    #[inline]
    pub fn is_empty(&self) -> bool {
        self.pieces.is_empty()
    }
}

#[derive(Debug, Clone)]
pub struct InheritedTextStyle {
    pub font_family: String,
    pub font_size: f64,
    pub font_weight: f32,
    pub italic: bool,
    pub letter_spacing: f64,
    pub text_wrap: i32,
    pub line_height_is_px: bool,
    pub line_height_val: f64,
    pub font_width: Option<f32>,
    pub font_optical_size: Option<f32>,
}

impl InheritedTextStyle {
    pub fn defaults() -> Self {
        let (lh_px, lh_val) = match Prop::LineHeight.default_value().as_length() {
            SceneLength::Px(x) => (true, x),
            SceneLength::Percent(p) => (false, p / 100.0),
            SceneLength::Auto => (false, 1.2),
        };
        Self {
            font_family: Prop::FontFamily.default_value().as_str().to_string(),
            font_size: Prop::FontSize.default_value().as_number(),
            font_weight: Prop::FontWeight.default_value().as_number() as f32,
            italic: Prop::FontStyle.default_value().as_choice() == choice::FontStyle::Italic as i32,
            letter_spacing: Prop::LetterSpacing.default_value().as_number(),
            text_wrap: Prop::TextWrap.default_value().as_choice(),
            line_height_is_px: lh_px,
            line_height_val: lh_val,
            font_width: None,
            font_optical_size: None,
        }
    }

    pub fn applying(&self, n: &SceneNode) -> Self {
        if !n.kind.has_prop(Prop::FontSize) {
            return self.clone();
        }
        let mut out = self.clone();
        let v = &n.values;
        if let Some(x) = &v[Prop::FontFamily as usize] {
            out.font_family = x.as_str().to_string();
        }
        if let Some(x) = &v[Prop::FontSize as usize] {
            out.font_size = x.as_number();
        }
        if let Some(x) = &v[Prop::FontWeight as usize] {
            out.font_weight = x.as_number() as f32;
        }
        if let Some(x) = &v[Prop::FontStyle as usize] {
            out.italic = x.as_choice() == choice::FontStyle::Italic as i32;
        }
        if let Some(x) = &v[Prop::LetterSpacing as usize] {
            out.letter_spacing = x.as_number();
        }
        if let Some(x) = &v[Prop::TextWrap as usize] {
            out.text_wrap = x.as_choice();
        }
        if let Some(x) = &v[Prop::LineHeight as usize] {
            let (lh_px, lh_val) = match x.as_length() {
                SceneLength::Px(px) => (true, px),
                SceneLength::Percent(p) => (false, p / 100.0),
                SceneLength::Auto => (false, 1.2),
            };
            out.line_height_is_px = lh_px;
            out.line_height_val = lh_val;
        }
        if n.kind == NodeKind::Txt {
            if let Some(x) = &v[Prop::FontWidth as usize] {
                let fw = x.as_number() as f32;
                out.font_width = if fw > 0.0 { Some(fw) } else { None };
            }
            if let Some(x) = &v[Prop::FontOpticalSize as usize] {
                let fo = x.as_number() as f32;
                out.font_optical_size = if fo > 0.0 { Some(fo) } else { None };
            }
        }
        out
    }
}

pub enum SceneLeaf {
    Text(usize, TextSpec),
    Natural { width: f64, height: f64 },
}

pub struct ScenePass {
    pub tree: TaffyTree<SceneLeaf>,
    pub placed: Vec<(usize, NodeId, Option<TextSpec>)>,
    pub placed_set: HashSet<usize>,
}

impl Default for ScenePass {
    fn default() -> Self {
        Self::new()
    }
}

impl ScenePass {
    pub fn new() -> Self {
        let mut tree = TaffyTree::new();
        tree.disable_rounding();
        Self {
            tree,
            placed: Vec::new(),
            placed_set: HashSet::new(),
        }
    }

    pub fn reset(&mut self) {
        self.tree.clear();
        self.placed.clear();
        self.placed_set.clear();
    }
}

#[inline]
pub fn needs_inline_normalization(s: &str) -> bool {
    let mut previous_space = true;
    for &byte in s.as_bytes() {
        if byte == b' ' {
            if previous_space {
                return true;
            }
            previous_space = true;
        } else if matches!(byte, b'\t' | b'\n' | b'\r' | 0x0C) {
            return true;
        } else {
            previous_space = false;
        }
    }
    false
}

#[inline]
fn is_cjk_break_drop(ch: char) -> bool {
    let v = ch as u32;
    (0x3000..=0x303F).contains(&v)
        || (0x3040..=0x30FF).contains(&v)
        || (0x3100..=0x312F).contains(&v)
        || (0x31F0..=0x31FF).contains(&v)
        || (0x3400..=0x4DBF).contains(&v)
        || (0x4E00..=0x9FFF).contains(&v)
        || (0xF900..=0xFAFF).contains(&v)
        || (0xFF00..=0xFFEF).contains(&v)
        || (0x20000..=0x323AF).contains(&v)
}

pub fn normalize_inline_texts(raw_texts: &[String]) -> Vec<String> {
    let mut out = vec![String::new(); raw_texts.len()];
    let mut previous_space = true;
    let mut last_non_space: Option<char> = None;
    let mut pending_space_at: Option<usize> = None;
    let mut pending_had_break = false;
    for (piece_index, text) in raw_texts.iter().enumerate() {
        for character in text.chars() {
            if matches!(character, ' ' | '\t' | '\n' | '\r' | '\u{000C}') {
                if !previous_space {
                    pending_space_at = Some(piece_index);
                    pending_had_break = false;
                }
                if matches!(character, '\n' | '\r') {
                    pending_had_break = true;
                }
                previous_space = true;
            } else {
                if let Some(at) = pending_space_at {
                    let drop_break = pending_had_break && last_non_space.is_some_and(is_cjk_break_drop) && is_cjk_break_drop(character);
                    if !drop_break {
                        out[at].push(' ');
                    }
                    pending_space_at = None;
                    pending_had_break = false;
                }
                out[piece_index].push(character);
                last_non_space = Some(character);
                previous_space = false;
            }
        }
    }
    if let Some(at) = pending_space_at {
        out[at].push(' ');
    }
    out
}

impl SceneDocument {
    pub fn run_layout(&mut self, root: usize, width: f64, height: f64) {
        let size = (width, height);
        self.layout_alone_inner(root, size, Some(size), size, false, InheritedTextStyle::defaults());
    }

    pub fn layout_alone(&mut self, id: usize, parent: (f64, f64), forced: Option<(f64, f64)>, viewport: Option<(f64, f64)>) {
        let vp = viewport.unwrap_or(parent);
        let parent_id = self.node(id).map_or(0, |n| n.parent);
        let parent_enabled = if parent_id != 0 { self.layout_enabled(parent_id) } else { false };
        let parent_style = if parent_id != 0 {
            self.inherited_text_style(parent_id)
        } else {
            InheritedTextStyle::defaults()
        };
        self.layout_alone_inner(id, parent, forced, vp, parent_enabled, parent_style);
    }

    pub fn inherited_text_style(&self, id: usize) -> InheritedTextStyle {
        let mut chain = Vec::new();
        let mut at = id;
        while let Some(n) = self.node(at) {
            if n.kind.has_prop(Prop::FontSize) {
                chain.push(at);
            }
            at = n.parent;
        }
        let mut style = InheritedTextStyle::defaults();
        for node_id in chain.into_iter().rev() {
            if let Some(n) = self.node(node_id) {
                style = style.applying(n);
            }
        }
        style
    }

    fn call_text_cb(&self, node_id: usize, spec: &TextSpec, mode: u8, max_width: Option<f64>) -> (f64, f64) {
        let Some(cb) = self.callbacks.measure_text else {
            return (0.0, 0.0);
        };
        let c_pieces: Vec<DollySceneTextPiece> = spec
            .pieces
            .iter()
            .map(|p| DollySceneTextPiece {
                text_ptr: p.text.as_ptr(),
                text_len: p.text.len(),
                families_ptr: p.families.as_ptr(),
                families_len: p.families.len(),
                size: p.size,
                weight: p.weight,
                italic: p.italic,
                letter_spacing: p.letter_spacing,
                has_width: p.width.is_some(),
                width: p.width.unwrap_or(0.0),
                has_optical_size: p.optical_size.is_some(),
                optical_size: p.optical_size.unwrap_or(0.0),
            })
            .collect();
        let req = DollySceneTextRequest {
            node_id,
            parts_ptr: spec.parts.as_ptr(),
            parts_len: spec.parts.len(),
            pieces_ptr: c_pieces.as_ptr(),
            pieces_len: c_pieces.len(),
            line_height_is_px: spec.line_height_is_px,
            line_height_val: spec.line_height_val,
            wraps: spec.wraps,
            preserves: spec.preserves,
            paragraph_count: spec.paragraph_count,
            mode,
            has_max_width: max_width.is_some(),
            max_width: max_width.unwrap_or(0.0),
        };
        let mut w = 0.0;
        let mut h = 0.0;
        unsafe { cb(self.callbacks.user_data, &req, &mut w, &mut h) };
        (w, h)
    }

    fn call_image_cb(&self, src: &str) -> Option<(f64, f64)> {
        self.call_image_info_cb(src).map(|info| (info.width, info.height))
    }

    fn layout_alone_inner(
        &mut self,
        id: usize,
        parent: (f64, f64),
        forced: Option<(f64, f64)>,
        viewport: (f64, f64),
        parent_layout_enabled: bool,
        parent_text_style: InheritedTextStyle,
    ) {
        let Some(kind) = self.kind_of(id) else {
            return;
        };
        if kind == NodeKind::Node {
            if let Some(n) = self.node_mut(id) {
                n.size = match forced {
                    Some((fw, fh)) => ((fw as f32) as f64, (fh as f32) as f64),
                    None => parent,
                };
                n.flow = None;
            }
            self.visit_free_children(id, viewport, parent_layout_enabled, &parent_text_style);
            return;
        }
        if forced.is_none() && matches!(kind, NodeKind::Line | NodeKind::Path) {
            self.refresh_shape(id);
            if let Some(n) = self.node_mut(id) {
                n.size = match n.shape_bounds {
                    Some(b) => ((b.w as f32) as f64, (b.h as f32) as f64),
                    None => (0.0, 0.0),
                };
                n.flow = None;
            }
            self.visit_free_children(id, viewport, parent_layout_enabled, &parent_text_style);
            return;
        }
        let enabled = {
            let n = self.node(id).expect("invariant: layout node id exists");
            if n.kind.has_prop(Prop::Layout) {
                n.values[Prop::Layout as usize]
                    .as_ref()
                    .and_then(SceneValue::as_optional_bool)
                    .unwrap_or(parent_layout_enabled)
            } else {
                parent_layout_enabled
            }
        };
        let text_style = parent_text_style.applying(self.node(id).expect("invariant: layout node id exists"));

        if forced.is_none() && kind == NodeKind::Txt {
            let n = self.node(id).expect("invariant: layout node id exists");
            if n.values[Prop::MinWidth as usize].is_none()
                && n.values[Prop::MinHeight as usize].is_none()
                && n.values[Prop::MaxWidth as usize].is_none()
                && n.values[Prop::MaxHeight as usize].is_none()
                && n.values[Prop::Padding as usize].is_none()
            {
                let explicit_w = n.values[Prop::Width as usize].as_ref().and_then(|v| match v.as_length() {
                    SceneLength::Px(x) => Some(x as f32),
                    SceneLength::Percent(x) => Some((parent.0 * x / 100.0) as f32),
                    SceneLength::Auto => None,
                });
                let explicit_h = n.values[Prop::Height as usize].as_ref().and_then(|v| match v.as_length() {
                    SceneLength::Px(x) => Some(x as f32),
                    SceneLength::Percent(x) => Some((parent.1 * x / 100.0) as f32),
                    SceneLength::Auto => None,
                });
                let w_ok = explicit_w.is_none_or(|x| x.is_finite() && x >= 0.0);
                let h_ok = explicit_h.is_none_or(|x| x.is_finite() && x >= 0.0);
                if w_ok && h_ok {
                    let spec = self.resolve_text_spec(id, &text_style);
                    if let (Some(ew), Some(eh)) = (explicit_w, explicit_h) {
                        if let Some(nm) = self.node_mut(id) {
                            nm.size = (ew as f64, eh as f64);
                            nm.flow = None;
                        }
                        self.call_text_cb(id, &spec, 1, Some(ew as f64 + 0.5));
                        return;
                    }
                    let measured = self.call_text_cb(id, &spec, 0, explicit_w.map(|w| w as f64));
                    let fw = explicit_w.unwrap_or_else(|| (0.0_f32).max(measured.0 as f32));
                    let fh = explicit_h.unwrap_or_else(|| (0.0_f32).max(measured.1 as f32));
                    if let Some(nm) = self.node_mut(id) {
                        nm.size = (fw as f64, fh as f64);
                        nm.flow = None;
                    }
                    if explicit_w.is_none() && (fw as f64) + 0.5 >= measured.0 + 0.25 {
                        self.call_text_cb(id, &spec, 1, None);
                    } else {
                        self.call_text_cb(id, &spec, 1, Some(fw as f64 + 0.5));
                    }
                    return;
                }
            }
        }

        if forced.is_none() && kind != NodeKind::Txt && kind != NodeKind::Img && kind.has_prop(Prop::Width) {
            let can_fast = {
                let n = self.node(id).expect("invariant: layout node id exists");
                n.values[Prop::MinWidth as usize].is_none()
                    && n.values[Prop::MinHeight as usize].is_none()
                    && n.values[Prop::MaxWidth as usize].is_none()
                    && n.values[Prop::MaxHeight as usize].is_none()
                    && (n.children.is_empty() || !enabled || !self.has_layout_children(&n.children))
            };
            if can_fast {
                let n = self.node(id).expect("invariant: layout node id exists");
                let (pad_h, pad_v) = if let Some(pv) = &n.values[Prop::Padding as usize] {
                    let p = pv.as_edges();
                    ((p[3] as f32) + (p[1] as f32), (p[0] as f32) + (p[2] as f32))
                } else {
                    (0.0, 0.0)
                };
                let raw_w = n.values[Prop::Width as usize].as_ref().map_or(pad_h, |v| match v.as_length() {
                    SceneLength::Px(x) => x as f32,
                    SceneLength::Percent(x) => (parent.0 * x / 100.0) as f32,
                    SceneLength::Auto => pad_h,
                });
                let raw_h = n.values[Prop::Height as usize].as_ref().map_or(pad_v, |v| match v.as_length() {
                    SceneLength::Px(x) => x as f32,
                    SceneLength::Percent(x) => (parent.1 * x / 100.0) as f32,
                    SceneLength::Auto => pad_v,
                });
                if pad_h.is_finite()
                    && pad_v.is_finite()
                    && pad_h >= 0.0
                    && pad_v >= 0.0
                    && raw_w.is_finite()
                    && raw_h.is_finite()
                    && raw_w >= 0.0
                    && raw_h >= 0.0
                {
                    let w = raw_w.max(pad_h);
                    let h = raw_h.max(pad_v);
                    if let Some(nm) = self.node_mut(id) {
                        nm.size = (w as f64, h as f64);
                        nm.flow = None;
                    }
                    self.visit_free_children(id, viewport, enabled, &text_style);
                    return;
                }
            }
        }

        let mut pass = std::mem::take(&mut self.pass);
        pass.reset();
        let t = self.build_taffy(&mut pass, id, forced, Some(parent), enabled, &text_style);
        let space = if forced.is_some() {
            Size {
                width: AvailableSpace::Definite(parent.0 as f32),
                height: AvailableSpace::Definite(parent.1 as f32),
            }
        } else {
            Size {
                width: AvailableSpace::MaxContent,
                height: AvailableSpace::MaxContent,
            }
        };

        let doc_ptr = self as *const SceneDocument;
        let _ = pass.tree.compute_layout_with_measure(t, space, |inputs, _node_id, context, style| {
            let doc = unsafe { &*doc_ptr };
            compute_leaf_layout(inputs, style, |_, _| 0.0, |known, space| measure_leaf(doc, context.as_deref(), known, space))
        });

        let placed = std::mem::take(&mut pass.placed);
        for &(i, tn, ref text_spec) in &placed {
            let l = pass.tree.layout(tn).copied().unwrap_or_default();
            if let Some(pn) = self.node_mut(i) {
                pn.size = (l.size.width as f64, l.size.height as f64);
                if i == id && forced.is_none() && pn.kind == NodeKind::Node {
                    pn.size = parent;
                }
                pn.flow = if i == id { None } else { Some((l.location.x as f64, l.location.y as f64)) };
            }
            if let Some(spec) = text_spec {
                self.call_text_cb(i, spec, 1, Some(l.size.width as f64 + 0.5));
            }
        }
        let placed_count = placed.len();
        let placed_set = std::mem::take(&mut pass.placed_set);
        pass.placed = placed;
        pass.placed_set = placed_set;
        self.pass = pass;

        if placed_count <= 1 {
            self.visit_free_children(id, viewport, enabled, &text_style);
            return;
        }

        let mut free_roots: Vec<(usize, bool, InheritedTextStyle)> = Vec::new();
        self.collect_free_roots(id, parent_layout_enabled, &parent_text_style, &mut free_roots);
        for (free_id, free_enabled, free_style) in free_roots {
            self.layout_alone_inner(free_id, viewport, None, viewport, free_enabled, free_style);
        }
    }

    fn collect_free_roots(
        &mut self,
        parent_id: usize,
        inherited_enabled: bool,
        inherited_style: &InheritedTextStyle,
        out: &mut Vec<(usize, bool, InheritedTextStyle)>,
    ) {
        let Some(pn) = self.node(parent_id) else {
            return;
        };
        if pn.kind.children() == ChildMode::Inline {
            return;
        }
        let current_enabled = if pn.kind.has_prop(Prop::Layout) {
            pn.values[Prop::Layout as usize]
                .as_ref()
                .and_then(SceneValue::as_optional_bool)
                .unwrap_or(inherited_enabled)
        } else {
            inherited_enabled
        };
        let current_style = inherited_style.applying(pn);
        let parent_size = pn.size;
        let children = pn.children.clone();
        for child in children {
            let Some(c) = self.node(child) else {
                continue;
            };
            let c_kind = c.kind;
            if self.pass.placed_set.contains(&child) {
                self.collect_free_roots(child, current_enabled, &current_style, out);
            } else if c_kind.has_prop(Prop::Layout) || c_kind == NodeKind::Line || c_kind == NodeKind::Path {
                out.push((child, current_enabled, current_style.clone()));
            } else {
                if let Some(cm) = self.node_mut(child) {
                    cm.flow = None;
                    cm.size = parent_size;
                }
                self.collect_free_roots(child, current_enabled, &current_style, out);
            }
        }
    }

    fn visit_free_children(&mut self, parent: usize, viewport: (f64, f64), parent_layout_enabled: bool, parent_text_style: &InheritedTextStyle) {
        let Some(pn) = self.node(parent) else {
            return;
        };
        if pn.kind.children() == ChildMode::Inline || pn.children.is_empty() {
            return;
        }
        let parent_size = pn.size;
        let children = pn.children.clone();
        for child in children {
            let Some(c) = self.node(child) else {
                continue;
            };
            let c_kind = c.kind;
            if c_kind.has_prop(Prop::Layout) || c_kind == NodeKind::Line || c_kind == NodeKind::Path {
                self.layout_alone_inner(child, viewport, None, viewport, parent_layout_enabled, parent_text_style.clone());
            } else {
                if let Some(cm) = self.node_mut(child) {
                    cm.flow = None;
                    cm.size = parent_size;
                }
                self.visit_free_children(child, viewport, parent_layout_enabled, parent_text_style);
            }
        }
    }

    fn build_taffy(
        &mut self,
        pass: &mut ScenePass,
        i: usize,
        forced: Option<(f64, f64)>,
        parent: Option<(f64, f64)>,
        enabled: bool,
        parent_text_style: &InheritedTextStyle,
    ) -> NodeId {
        if self.node(i).is_some_and(|n| n.shape_dirty) {
            self.refresh_shape(i);
        }
        let n = self.node(i).expect("invariant: layout node id exists");
        let kind = n.kind;
        let text_style = parent_text_style.applying(n);
        let mut style = self.taffy_style(n, enabled);
        if let Some((fw, fh)) = forced {
            style.size = Size {
                width: Dimension::length(fw as f32),
                height: Dimension::length(fh as f32),
            };
        } else if let Some((pw, ph)) = parent
            && kind.has_prop(Prop::Width)
        {
            let resolved = |p: Prop, base: f64| -> Option<f32> {
                n.values[p as usize].as_ref().and_then(|v| match v.as_length() {
                    SceneLength::Px(val) => Some(val as f32),
                    SceneLength::Percent(val) => Some((base * val / 100.0) as f32),
                    SceneLength::Auto => None,
                })
            };
            style.size = Size {
                width: resolved(Prop::Width, pw).map_or(Dimension::auto(), Dimension::length),
                height: resolved(Prop::Height, ph).map_or(Dimension::auto(), Dimension::length),
            };
            style.min_size = Size {
                width: resolved(Prop::MinWidth, pw).map_or(LengthPercentageAuto::auto(), LengthPercentageAuto::length),
                height: resolved(Prop::MinHeight, ph).map_or(LengthPercentageAuto::auto(), LengthPercentageAuto::length),
            };
            style.max_size = Size {
                width: resolved(Prop::MaxWidth, pw).map_or(LengthPercentageAuto::auto(), LengthPercentageAuto::length),
                height: resolved(Prop::MaxHeight, ph).map_or(LengthPercentageAuto::auto(), LengthPercentageAuto::length),
            };
        }

        let mut flow_children = Vec::new();
        if enabled && kind.has_prop(Prop::Layout) && kind != NodeKind::Txt && !n.children.is_empty() {
            let kids = n.children.clone();
            self.collect_layout_children(&kids, &mut flow_children);
        }

        let mut text_spec: Option<TextSpec> = None;
        let t = if enabled && kind.has_prop(Prop::Layout) && kind != NodeKind::Txt && (kind != NodeKind::Img || !flow_children.is_empty()) {
            if kind == NodeKind::Img {
                let src = self.node_value(self.node(i).expect("invariant: layout node id exists"), Prop::Src);
                if let Some((iw, ih)) = self.call_image_cb(src.as_str()) {
                    let n = self.node(i).expect("invariant: layout node id exists");
                    if matches!(self.node_value(n, Prop::Width).as_length(), SceneLength::Auto)
                        && matches!(self.node_value(n, Prop::Height).as_length(), SceneLength::Auto)
                    {
                        style.size = Size {
                            width: Dimension::length(iw as f32),
                            height: Dimension::length(ih as f32),
                        };
                    }
                    if ih > 0.0 {
                        style.aspect_ratio = Some((iw / ih) as f32);
                    }
                }
            }
            let child_ids: Vec<NodeId> = flow_children
                .into_iter()
                .map(|c| self.build_taffy(pass, c, None, None, true, &text_style))
                .collect();
            pass.tree.new_with_children(style, &child_ids).expect("invariant: taffy new_with_children")
        } else {
            match kind {
                NodeKind::Txt => {
                    let spec = self.resolve_text_spec(i, &text_style);
                    let leaf = SceneLeaf::Text(i, spec.clone());
                    text_spec = Some(spec);
                    pass.tree.new_leaf_with_context(style, leaf).expect("invariant: taffy new_leaf_with_context")
                }
                NodeKind::Img => {
                    let src = self.node_value(self.node(i).expect("invariant: layout node id exists"), Prop::Src);
                    let (w, h) = self.call_image_cb(src.as_str()).unwrap_or((0.0, 0.0));
                    if w > 0.0 && h > 0.0 {
                        style.aspect_ratio = Some((w / h) as f32);
                    }
                    pass.tree
                        .new_leaf_with_context(style, SceneLeaf::Natural { width: w, height: h })
                        .expect("invariant: taffy new_leaf_with_context")
                }
                _ => pass.tree.new_leaf(style).expect("invariant: taffy new_leaf"),
            }
        };
        pass.placed.push((i, t, text_spec));
        pass.placed_set.insert(i);
        t
    }

    fn taffy_style(&self, n: &SceneNode, enabled: bool) -> Style {
        let mut s = Style::DEFAULT;
        let has = |p: Prop| n.kind.has_prop(p);
        s.display = if has(Prop::Layout) && n.kind != NodeKind::Txt && enabled {
            Display::Flex
        } else {
            Display::Block
        };
        let dim = |l: SceneLength| -> Dimension {
            match l {
                SceneLength::Px(x) => Dimension::length(x as f32),
                SceneLength::Percent(x) => Dimension::percent((x / 100.0) as f32),
                SceneLength::Auto => Dimension::auto(),
            }
        };
        let lpa = |l: SceneLength| -> LengthPercentageAuto {
            match l {
                SceneLength::Px(x) => LengthPercentageAuto::length(x as f32),
                SceneLength::Percent(x) => LengthPercentageAuto::percent((x / 100.0) as f32),
                SceneLength::Auto => LengthPercentageAuto::auto(),
            }
        };
        let lp = |x: f64| -> LengthPercentage { LengthPercentage::length(x as f32) };

        if has(Prop::Width) {
            if let Some(v) = &n.values[Prop::Width as usize] {
                s.size.width = dim(v.as_length());
            }
            if let Some(v) = &n.values[Prop::Height as usize] {
                s.size.height = dim(v.as_length());
            }
            if let Some(v) = &n.values[Prop::MinWidth as usize] {
                s.min_size.width = lpa(v.as_length());
            }
            if let Some(v) = &n.values[Prop::MinHeight as usize] {
                s.min_size.height = lpa(v.as_length());
            }
            if let Some(v) = &n.values[Prop::MaxWidth as usize] {
                s.max_size.width = lpa(v.as_length());
            }
            if let Some(v) = &n.values[Prop::MaxHeight as usize] {
                s.max_size.height = lpa(v.as_length());
            }
            if let Some(v) = &n.values[Prop::Padding as usize] {
                let p = v.as_edges();
                s.padding = Rect {
                    left: lp(p[3]),
                    right: lp(p[1]),
                    top: lp(p[0]),
                    bottom: lp(p[2]),
                };
            }
            if let Some(v) = &n.values[Prop::Margin as usize] {
                let m = v.as_edges();
                s.margin = Rect {
                    left: lpa(SceneLength::Px(m[3])),
                    right: lpa(SceneLength::Px(m[1])),
                    top: lpa(SceneLength::Px(m[0])),
                    bottom: lpa(SceneLength::Px(m[2])),
                };
            }
        } else if let Some(b) = n.shape_bounds {
            s.size = Size {
                width: Dimension::length(b.w as f32),
                height: Dimension::length(b.h as f32),
            };
        }

        if has(Prop::Grow) {
            let locked = has(Prop::SizeLockCounter) && n.values[Prop::SizeLockCounter as usize].as_ref().is_some_and(|v| v.as_number() > 0.0);
            if locked {
                s.flex_grow = 0.0;
                s.flex_shrink = 0.0;
            } else {
                if let Some(v) = &n.values[Prop::Grow as usize] {
                    s.flex_grow = v.as_number() as f32;
                }
                if let Some(v) = &n.values[Prop::Shrink as usize] {
                    s.flex_shrink = v.as_number() as f32;
                }
            }
            if let Some(v) = &n.values[Prop::Basis as usize] {
                s.flex_basis = dim(v.as_length());
            }
            if let Some(v) = &n.values[Prop::AlignSelf as usize] {
                s.align_self = match choice::AlignSelf::from_i32(v.as_choice()) {
                    Some(choice::AlignSelf::Auto) | None => None,
                    Some(choice::AlignSelf::Start) => Some(AlignSelf::FLEX_START),
                    Some(choice::AlignSelf::Center) => Some(AlignSelf::CENTER),
                    Some(choice::AlignSelf::End) => Some(AlignSelf::FLEX_END),
                    Some(choice::AlignSelf::Stretch) => Some(AlignSelf::STRETCH),
                };
            }
        }

        if has(Prop::Direction) {
            if let Some(v) = &n.values[Prop::Direction as usize] {
                s.flex_direction = match choice::Direction::from_i32(v.as_choice()) {
                    Some(choice::Direction::Row) | None => FlexDirection::Row,
                    Some(choice::Direction::Column) => FlexDirection::Column,
                    Some(choice::Direction::RowReverse) => FlexDirection::RowReverse,
                    Some(choice::Direction::ColumnReverse) => FlexDirection::ColumnReverse,
                };
            }
            if let Some(v) = &n.values[Prop::Wrap as usize] {
                s.flex_wrap = match choice::Wrap::from_i32(v.as_choice()) {
                    Some(choice::Wrap::Nowrap) | None => FlexWrap::NoWrap,
                    Some(choice::Wrap::Wrap) => FlexWrap::Wrap,
                    Some(choice::Wrap::WrapReverse) => FlexWrap::WrapReverse,
                };
            }
            if let Some(v) = &n.values[Prop::ColumnGap as usize] {
                s.gap.width = lp(v.as_number());
            }
            if let Some(v) = &n.values[Prop::RowGap as usize] {
                s.gap.height = lp(v.as_number());
            }
            s.align_items = if let Some(v) = &n.values[Prop::AlignItems as usize] {
                match choice::AlignItems::from_i32(v.as_choice()) {
                    Some(choice::AlignItems::Stretch) | None => AlignItems::STRETCH,
                    Some(choice::AlignItems::Start) => AlignItems::FLEX_START,
                    Some(choice::AlignItems::Center) => AlignItems::CENTER,
                    Some(choice::AlignItems::End) => AlignItems::FLEX_END,
                    Some(choice::AlignItems::Baseline) => AlignItems::BASELINE,
                }
            } else {
                AlignItems::STRETCH
            };
            s.justify_content = if let Some(v) = &n.values[Prop::JustifyContent as usize] {
                match choice::JustifyContent::from_i32(v.as_choice()) {
                    Some(choice::JustifyContent::Start) | None => JustifyContent::FLEX_START,
                    Some(choice::JustifyContent::Center) => JustifyContent::CENTER,
                    Some(choice::JustifyContent::End) => JustifyContent::FLEX_END,
                    Some(choice::JustifyContent::SpaceBetween) => JustifyContent::SPACE_BETWEEN,
                    Some(choice::JustifyContent::SpaceAround) => JustifyContent::SPACE_AROUND,
                    Some(choice::JustifyContent::SpaceEvenly) => JustifyContent::SPACE_EVENLY,
                }
            } else {
                JustifyContent::FLEX_START
            };
        }
        s
    }

    pub fn has_layout_children(&self, children: &[usize]) -> bool {
        for &child in children {
            let Some(n) = self.node(child) else {
                continue;
            };
            if n.kind.has_prop(Prop::Layout) {
                let enabled = n.values[Prop::Layout as usize].as_ref().and_then(SceneValue::as_optional_bool).unwrap_or(true);
                if enabled {
                    return true;
                }
            } else if self.has_layout_children(&n.children) {
                return true;
            }
        }
        false
    }

    pub fn collect_layout_children(&self, children: &[usize], out: &mut Vec<usize>) {
        for &child in children {
            let Some(n) = self.node(child) else {
                continue;
            };
            if n.kind.has_prop(Prop::Layout) {
                let enabled = n.values[Prop::Layout as usize].as_ref().and_then(SceneValue::as_optional_bool).unwrap_or(true);
                if enabled {
                    out.push(child);
                }
            } else {
                self.collect_layout_children(&n.children, out);
            }
        }
    }

    pub fn layout_parent(&self, id: usize) -> Option<usize> {
        let mut at = self.node(id)?.parent;
        while let Some(n) = self.node(at) {
            if n.kind.has_prop(Prop::Layout) {
                return Some(at);
            }
            at = n.parent;
        }
        None
    }

    pub fn layout_children(&self, id: usize) -> Vec<usize> {
        if !self.layout_enabled(id) {
            return Vec::new();
        }
        let Some(n) = self.node(id) else {
            return Vec::new();
        };
        if n.children.is_empty() {
            return Vec::new();
        }
        let mut out = Vec::new();
        self.collect_layout_children(&n.children, &mut out);
        out
    }

    pub fn computed_position(&self, id: usize) -> (f64, f64) {
        let Some(n) = self.node(id) else {
            return (0.0, 0.0);
        };
        let Some(flow) = n.flow else {
            return (self.node_value(n, Prop::X).as_number(), self.node_value(n, Prop::Y).as_number());
        };
        let Some(parent) = self.layout_parent(id) else {
            return (self.node_value(n, Prop::X).as_number(), self.node_value(n, Prop::Y).as_number());
        };
        let Some(p) = self.node(parent) else {
            return (self.node_value(n, Prop::X).as_number(), self.node_value(n, Prop::Y).as_number());
        };
        let ox = self.node_value(n, Prop::OffsetX).as_number();
        let oy = self.node_value(n, Prop::OffsetY).as_number();
        (
            flow.0 + n.size.0 * (ox + 1.0) / 2.0 - p.size.0 / 2.0,
            flow.1 + n.size.1 * (oy + 1.0) / 2.0 - p.size.1 / 2.0,
        )
    }

    pub fn layout_enabled(&self, id: usize) -> bool {
        let mut at = id;
        while let Some(n) = self.node(at) {
            if n.kind.has_prop(Prop::Layout)
                && let Some(val) = &n.values[Prop::Layout as usize]
                && let Some(enabled) = val.as_optional_bool()
            {
                return enabled;
            }
            at = n.parent;
        }
        false
    }

    pub fn is_free(&self, c: usize) -> bool {
        let Some(n) = self.node(c) else {
            return true;
        };
        if self.node(n.parent).is_some_and(|p| p.kind.children() == ChildMode::Inline) {
            return false;
        }
        if !n.kind.has_prop(Prop::Layout) || !self.layout_enabled(c) {
            return true;
        }
        let Some(parent) = self.layout_parent(c) else {
            return true;
        };
        !self.layout_enabled(parent)
    }

    pub fn resolve_text_spec(&self, i: usize, own_style: &InheritedTextStyle) -> TextSpec {
        let n = self.node(i).expect("invariant: layout node id exists");
        let wraps = own_style.text_wrap == 1;
        let preserves = own_style.text_wrap == 2;
        if n.children.is_empty() {
            let raw = n.values[Prop::Text as usize].as_ref().map_or("", SceneValue::as_str);
            if raw.is_empty() {
                return TextSpec {
                    parts: vec![i],
                    pieces: Vec::new(),
                    line_height_is_px: own_style.line_height_is_px,
                    line_height_val: own_style.line_height_val,
                    wraps,
                    preserves,
                    paragraph_count: 1,
                };
            }
            let normalized = if preserves || !needs_inline_normalization(raw) {
                raw.to_string()
            } else {
                normalize_inline_texts(&[raw.to_string()]).into_iter().next().unwrap_or_default()
            };
            if normalized.is_empty() {
                return TextSpec {
                    parts: vec![i],
                    pieces: Vec::new(),
                    line_height_is_px: own_style.line_height_is_px,
                    line_height_val: own_style.line_height_val,
                    wraps,
                    preserves,
                    paragraph_count: 1,
                };
            }
            let paragraphs = 1 + normalized.bytes().filter(|&b| b == b'\n').count();
            let piece = TextPieceSpec {
                text: normalized,
                families: own_style.font_family.clone(),
                size: own_style.font_size,
                weight: own_style.font_weight,
                italic: own_style.italic,
                letter_spacing: own_style.letter_spacing,
                width: own_style.font_width,
                optical_size: own_style.font_optical_size,
            };
            return TextSpec {
                parts: vec![i],
                pieces: vec![piece],
                line_height_is_px: own_style.line_height_is_px,
                line_height_val: own_style.line_height_val,
                wraps,
                preserves,
                paragraph_count: paragraphs,
            };
        }

        let mut parts = Vec::new();
        let mut styles = Vec::new();
        self.collect_text_parts(i, i, own_style, &mut parts, &mut styles);
        let raw_texts: Vec<String> = parts
            .iter()
            .map(|&pid| {
                self.node(pid)
                    .and_then(|pn| pn.values[Prop::Text as usize].as_ref())
                    .map_or(String::new(), |v| v.as_str().to_string())
            })
            .collect();
        let texts = if preserves { raw_texts } else { normalize_inline_texts(&raw_texts) };
        if texts.iter().all(String::is_empty) {
            return TextSpec {
                parts,
                pieces: Vec::new(),
                line_height_is_px: own_style.line_height_is_px,
                line_height_val: own_style.line_height_val,
                wraps,
                preserves,
                paragraph_count: 1,
            };
        }
        let mut paragraphs = 1usize;
        let mut pieces = Vec::with_capacity(parts.len());
        for (k, text) in texts.into_iter().enumerate() {
            paragraphs += text.bytes().filter(|&b| b == b'\n').count();
            let s = &styles[k];
            pieces.push(TextPieceSpec {
                text,
                families: s.font_family.clone(),
                size: s.font_size,
                weight: s.font_weight,
                italic: s.italic,
                letter_spacing: s.letter_spacing,
                width: s.font_width,
                optical_size: s.font_optical_size,
            });
        }
        TextSpec {
            parts,
            pieces,
            line_height_is_px: own_style.line_height_is_px,
            line_height_val: own_style.line_height_val,
            wraps,
            preserves,
            paragraph_count: paragraphs,
        }
    }

    fn collect_text_parts(&self, root_txt: usize, id: usize, inherited: &InheritedTextStyle, parts: &mut Vec<usize>, styles: &mut Vec<InheritedTextStyle>) {
        let Some(cur) = self.node(id) else {
            return;
        };
        let s = if id == root_txt { inherited.clone() } else { inherited.applying(cur) };
        parts.push(id);
        styles.push(s.clone());
        for &child in &cur.children {
            if self.kind_of(child) == Some(NodeKind::Txt) {
                self.collect_text_parts(root_txt, child, &s, parts, styles);
            }
        }
    }
}

fn measure_leaf(doc: &SceneDocument, context: Option<&SceneLeaf>, known: Size<Option<f32>>, space: Size<AvailableSpace>) -> Size<f32> {
    match context {
        Some(SceneLeaf::Text(i, spec)) => {
            if let (Some(kw), Some(kh)) = (known.width, known.height) {
                return Size { width: kw, height: kh };
            }
            if spec.is_empty() {
                return Size {
                    width: known.width.unwrap_or(0.0),
                    height: known.height.unwrap_or(0.0),
                };
            }
            if known.width.is_none() && matches!(space.width, AvailableSpace::MinContent) && spec.wraps {
                let (w, h) = doc.call_text_cb(*i, spec, 2, None);
                return Size {
                    width: w as f32,
                    height: known.height.unwrap_or(h as f32),
                };
            }
            let max_width = if let Some(w) = known.width {
                Some(w as f64)
            } else {
                match space.width {
                    AvailableSpace::Definite(w) => Some(w as f64),
                    AvailableSpace::MaxContent => None,
                    AvailableSpace::MinContent => Some(0.0),
                }
            };
            let (w, h) = doc.call_text_cb(*i, spec, 0, max_width);
            Size {
                width: known.width.unwrap_or(w as f32),
                height: known.height.unwrap_or(h as f32),
            }
        }
        Some(SceneLeaf::Natural { width, height }) => {
            let ratio = if *width > 0.0 && *height > 0.0 { height / width } else { 1.0 };
            match (known.width, known.height) {
                (Some(kw), None) => Size {
                    width: kw,
                    height: (kw as f64 * ratio) as f32,
                },
                (None, Some(kh)) => Size {
                    width: (kh as f64 / ratio) as f32,
                    height: kh,
                },
                _ => Size {
                    width: known.width.unwrap_or(*width as f32),
                    height: known.height.unwrap_or(*height as f32),
                },
            }
        }
        None => Size {
            width: known.width.unwrap_or(0.0),
            height: known.height.unwrap_or(0.0),
        },
    }
}
