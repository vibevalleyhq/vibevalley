//! Collaborative whiteboard (`structure/board.json`) layout, anti-overlap frame
//! allocation, flowchart auto-layout, categorized sticky notes, image card
//! pinning, and per-element Loro CRDT synchronization (#367).

use std::collections::{BTreeMap, HashMap, HashSet, VecDeque};

use serde_json::{Map, Value, json};
use vibevalley_protocol::{
    CanvasFlowDirection, CanvasFlowNodeInput, CanvasFramePlacement, CanvasRect, CanvasStickyCategory, JsNumber, NoteCanvasAddStickyRequest,
    NoteCanvasAllocateFrameRequest, NoteCanvasApplyTemplateRequest, NoteCanvasDrawFlowchartRequest, NoteCanvasPinImageRequest, WhiteboardMeetingTemplateId,
    WhiteboardTemplateMode,
};

use crate::collab::{CollabDoc, CollabError, DocSnapshot};

pub const BOARD_FILE_PATH: &str = "structure/board.json";
pub const CANVAS_SCHEMA_VERSION: i64 = 1;

const ORIGIN_X: f64 = 48.0;
const ORIGIN_Y: f64 = 48.0;
const FRAME_GAP: f64 = 64.0;
const FRAME_HEADER_H: f64 = 52.0;
const FRAME_PAD: f64 = 28.0;
const MAX_ROW_WIDTH: f64 = 2600.0;
const DEFAULT_FRAME_W: f64 = 760.0;
const DEFAULT_FRAME_H: f64 = 420.0;
const DEFAULT_NODE_W: f64 = 228.0;
const DEFAULT_NODE_H: f64 = 104.0;
const DEFAULT_STICKY_W: f64 = 220.0;
const DEFAULT_STICKY_H: f64 = 112.0;
const DEFAULT_IMAGE_W: f64 = 280.0;
const DEFAULT_IMAGE_H: f64 = 196.0;
const FLOW_COL_GAP: f64 = 76.0;
const FLOW_ROW_GAP: f64 = 40.0;
const ITEM_GAP: f64 = 24.0;

const FRAME_FILL_CYCLE: [&str; 5] = ["water", "leaf", "sun", "lavender", "peach"];

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Rect {
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
}

impl Rect {
    pub const fn new(x: f64, y: f64, w: f64, h: f64) -> Self {
        Self { x, y, w, h }
    }

    pub fn right(self) -> f64 {
        self.x + self.w
    }

    pub fn bottom(self) -> f64 {
        self.y + self.h
    }

    pub fn intersects_with_margin(self, other: Self, margin: f64) -> bool {
        self.x < other.right() + margin && self.right() + margin > other.x && self.y < other.bottom() + margin && self.bottom() + margin > other.y
    }

    pub fn to_wire(self) -> CanvasRect {
        CanvasRect {
            x: JsNumber(round1(self.x)),
            y: JsNumber(round1(self.y)),
            w: JsNumber(round1(self.w)),
            h: JsNumber(round1(self.h)),
        }
    }
}

fn round1(v: f64) -> f64 {
    (v * 10.0).round() / 10.0
}

/// Parsed in-memory representation of `structure/board.json`.
#[derive(Debug, Clone, PartialEq)]
pub struct CanvasDocument {
    pub version: i64,
    pub grid: Value,
    pub theme: Option<String>,
    pub viewport: Map<String, Value>,
    pub elements: BTreeMap<String, Value>,
    pub extra: Map<String, Value>,
}

impl Default for CanvasDocument {
    fn default() -> Self {
        let mut viewport = Map::new();
        viewport.insert("x".to_owned(), json!(0));
        viewport.insert("y".to_owned(), json!(0));
        viewport.insert("zoom".to_owned(), json!(1));
        Self {
            version: CANVAS_SCHEMA_VERSION,
            grid: Value::String("architectural".to_owned()),
            theme: Some("warm".to_owned()),
            viewport,
            elements: BTreeMap::new(),
            extra: Map::new(),
        }
    }
}

impl CanvasDocument {
    pub fn parse(raw: &str) -> Result<Self, String> {
        let trimmed = raw.trim();
        if trimmed.is_empty() {
            return Ok(Self::default());
        }
        let val: Value = serde_json::from_str(trimmed).map_err(|e| format!("invalid board JSON: {e}"))?;
        let Some(mut obj) = val.as_object().cloned() else {
            return Err("board JSON root must be an object".to_owned());
        };
        let mut doc = Self::default();
        if let Some(v) = obj.remove("version").and_then(|v| v.as_i64()) {
            doc.version = v;
        }
        if let Some(g) = obj.remove("grid") {
            doc.grid = g;
        }
        if let Some(t) = obj.remove("theme").and_then(|v| v.as_str().map(ToOwned::to_owned)) {
            doc.theme = Some(t);
        }
        if let Some(vp) = obj.remove("viewport").and_then(|v| v.as_object().cloned()) {
            doc.viewport = vp;
        }
        if let Some(els) = obj.remove("elements").and_then(|v| v.as_object().cloned()) {
            for (k, v) in els {
                if v.is_object() {
                    doc.elements.insert(k, v);
                }
            }
        }
        doc.extra = obj;
        Ok(doc)
    }

    pub fn serialize(&self) -> Result<String, String> {
        let mut root = self.extra.clone();
        root.insert("version".to_owned(), json!(self.version));
        root.insert("grid".to_owned(), self.grid.clone());
        if let Some(ref theme) = self.theme {
            root.insert("theme".to_owned(), json!(theme));
        }
        root.insert("viewport".to_owned(), Value::Object(self.viewport.clone()));
        let mut elements_map = Map::new();
        for (k, v) in &self.elements {
            elements_map.insert(k.clone(), v.clone());
        }
        root.insert("elements".to_owned(), Value::Object(elements_map));
        let mut out = serde_json::to_string_pretty(&Value::Object(root)).map_err(|e| format!("serialize board JSON: {e}"))?;
        out.push('\n');
        Ok(out)
    }

    pub fn board_meta_value(&self) -> Value {
        json!({
            "grid": self.grid,
            "viewport": Value::Object(self.viewport.clone()),
        })
    }

    pub fn element_rect(&self, id: &str) -> Option<Rect> {
        self.elements.get(id).and_then(value_rect)
    }

    fn top_level_rects(&self) -> Vec<(String, bool, Rect)> {
        self.elements
            .iter()
            .filter_map(|(id, val)| {
                let obj = val.as_object()?;
                let is_container = is_container_type(str_field(obj, "type"));
                if opt_str_field(obj, "parentId").is_some() && !is_container {
                    return None;
                }
                Some((id.clone(), is_container, value_rect(val)?))
            })
            .collect()
    }

    fn child_rects(&self, frame_id: &str) -> Vec<Rect> {
        self.elements
            .values()
            .filter_map(|val| (val.get("parentId").and_then(Value::as_str) == Some(frame_id)).then(|| value_rect(val))?)
            .collect()
    }

    fn container_count(&self) -> usize {
        self.elements
            .values()
            .filter(|v| v.get("type").and_then(Value::as_str).is_some_and(is_container_type))
            .count()
    }
}

fn is_container_type(t: &str) -> bool {
    matches!(t, "container" | "frame" | "group")
}

fn str_field<'a>(obj: &'a Map<String, Value>, key: &str) -> &'a str {
    obj.get(key).and_then(Value::as_str).unwrap_or("")
}

fn opt_str_field<'a>(obj: &'a Map<String, Value>, key: &str) -> Option<&'a str> {
    obj.get(key).and_then(Value::as_str).map(str::trim).filter(|s| !s.is_empty())
}

fn trim_non_empty(opt: Option<&str>) -> Option<&str> {
    opt.map(str::trim).filter(|s| !s.is_empty())
}

fn arrow_endpoint<'a>(obj: &'a Map<String, Value>, key: &str) -> &'a str {
    obj.get(key)
        .and_then(|v| v.get("id").and_then(Value::as_str).or_else(|| v.as_str()))
        .unwrap_or("")
        .trim()
}

fn insert_opt_str(obj: &mut Map<String, Value>, key: &str, val: Option<&str>) {
    if let Some(v) = trim_non_empty(val) {
        obj.insert(key.to_owned(), json!(v));
    }
}

fn value_rect(val: &Value) -> Option<Rect> {
    let obj = val.as_object()?;
    let x = obj.get("x").and_then(Value::as_f64)?;
    let y = obj.get("y").and_then(Value::as_f64)?;
    let w = obj.get("w").and_then(Value::as_f64).unwrap_or(188.0).max(12.0);
    let h = obj.get("h").and_then(Value::as_f64).unwrap_or(92.0).max(12.0);
    (x.is_finite() && y.is_finite() && w.is_finite() && h.is_finite()).then(|| Rect::new(x, y, w, h))
}

fn scan_non_overlapping(mut cur: Rect, obstacles: &[Rect], margin: f64, start_x: f64, max_row_right: f64) -> (Rect, bool) {
    for _ in 0..256 {
        let mut blocker_right: Option<f64> = None;
        let mut blocker_bottom: Option<f64> = None;
        for o in obstacles {
            if cur.intersects_with_margin(*o, margin) {
                blocker_right = Some(blocker_right.map_or(o.right(), |r| r.max(o.right())));
                blocker_bottom = Some(blocker_bottom.map_or(o.bottom(), |b| b.max(o.bottom())));
            }
        }
        let Some(br) = blocker_right else {
            return (cur, true);
        };
        let next_x = round1(br + margin);
        if next_x + cur.w <= max_row_right {
            cur.x = next_x;
        } else {
            cur.x = start_x;
            cur.y = round1(blocker_bottom.unwrap_or(cur.bottom()) + margin);
        }
    }
    (cur, false)
}

fn resolve_non_overlapping(candidate: Rect, obstacles: &[Rect], margin: f64, max_row_right: f64) -> Rect {
    if !obstacles.iter().any(|o| candidate.intersects_with_margin(*o, margin)) {
        return candidate;
    }
    let (placed, ok) = scan_non_overlapping(candidate, obstacles, margin, ORIGIN_X, max_row_right);
    if ok {
        return placed;
    }
    // Ultimate deterministic fallback: below everything.
    let max_bottom = obstacles.iter().map(|o| o.bottom()).fold(ORIGIN_Y, f64::max);
    Rect::new(ORIGIN_X, round1(max_bottom + margin), candidate.w, candidate.h)
}

/// One element JSON patch (`(element_id, element_json)`) produced by a canvas mutation.
pub type ElementPatch = (String, Value);

/// Result of allocating a non-overlapping Frame on a canvas.
#[derive(Debug, Clone)]
pub struct AllocatedFrame {
    pub frame_id: String,
    pub bounds: Rect,
    pub changed: Vec<ElementPatch>,
}

/// Result of a canvas mutation (flowchart, sticky note, or pinned image).
#[derive(Debug, Clone)]
pub struct CanvasMutation {
    pub frame_id: Option<String>,
    pub created_ids: Vec<String>,
    pub bounds: Rect,
    pub changed: Vec<ElementPatch>,
}

/// Allocates a guaranteed non-overlapping Frame (`container`) on `doc`.
pub fn allocate_frame(doc: &mut CanvasDocument, req: &NoteCanvasAllocateFrameRequest, generated_id: &str) -> Result<AllocatedFrame, String> {
    let title = req.title.trim();
    if title.is_empty() {
        return Err("frame title must not be empty".to_owned());
    }
    let frame_id = trim_non_empty(req.frame_id.as_deref()).unwrap_or(generated_id).to_owned();

    if let Some(existing) = doc.elements.get(&frame_id)
        && let Some(rect) = value_rect(existing)
    {
        return Ok(AllocatedFrame {
            frame_id,
            bounds: rect,
            changed: Vec::new(),
        });
    }

    let w = req.width.map(JsNumber::get).unwrap_or(DEFAULT_FRAME_W).clamp(240.0, 2400.0);
    let h = req.height.map(JsNumber::get).unwrap_or(DEFAULT_FRAME_H).clamp(180.0, 1800.0);
    let rect = find_frame_rect(doc, w, h, req.placement.unwrap_or_default(), req.near_element_id.as_deref());
    let fill = trim_non_empty(req.fill.as_deref()).unwrap_or(FRAME_FILL_CYCLE[doc.container_count() % FRAME_FILL_CYCLE.len()]);
    let val = build_frame_value(&frame_id, title, fill, rect);
    doc.elements.insert(frame_id.clone(), val.clone());
    Ok(AllocatedFrame {
        frame_id: frame_id.clone(),
        bounds: rect,
        changed: vec![(frame_id, val)],
    })
}

fn find_frame_rect(doc: &CanvasDocument, w: f64, h: f64, placement: CanvasFramePlacement, near_element_id: Option<&str>) -> Rect {
    let top = doc.top_level_rects();
    let obstacles: Vec<Rect> = top.iter().map(|(_, _, r)| *r).collect();
    if obstacles.is_empty() {
        return Rect::new(ORIGIN_X, ORIGIN_Y, w, h);
    }

    let anchor = near_element_id.map(str::trim).filter(|s| !s.is_empty()).and_then(|id| doc.element_rect(id));

    let candidate = match placement {
        CanvasFramePlacement::Below => {
            if let Some(a) = anchor {
                Rect::new(a.x, round1(a.bottom() + FRAME_GAP), w, h)
            } else {
                let min_x = obstacles.iter().map(|r| r.x).fold(f64::INFINITY, f64::min).max(ORIGIN_X);
                let max_bottom = obstacles.iter().map(|r| r.bottom()).fold(ORIGIN_Y, f64::max);
                Rect::new(min_x, round1(max_bottom + FRAME_GAP), w, h)
            }
        }
        CanvasFramePlacement::RightOf => {
            if let Some(a) = anchor {
                Rect::new(round1(a.right() + FRAME_GAP), a.y, w, h)
            } else {
                let rightmost = obstacles
                    .iter()
                    .copied()
                    .max_by(|a, b| a.right().total_cmp(&b.right()))
                    .unwrap_or(Rect::new(ORIGIN_X, ORIGIN_Y, 0.0, 0.0));
                Rect::new(round1(rightmost.right() + FRAME_GAP), rightmost.y, w, h)
            }
        }
        CanvasFramePlacement::Auto => {
            if let Some(a) = anchor {
                Rect::new(round1(a.right() + FRAME_GAP), a.y, w, h)
            } else {
                // Place beside the rightmost frame on the bottommost row, wrapping when exceeding MAX_ROW_WIDTH.
                // When no frames exist yet and only a compact title banner is present, start cleanly below it.
                let frames: Vec<Rect> = top.iter().filter(|(_, is_c, _)| *is_c).map(|(_, _, r)| *r).collect();
                if frames.is_empty() {
                    let max_bottom = obstacles.iter().map(|r| r.bottom()).fold(ORIGIN_Y, f64::max);
                    Rect::new(ORIGIN_X, round1(max_bottom + 36.0), w, h)
                } else {
                    let last_row_y = frames.iter().map(|r| r.y).fold(f64::NEG_INFINITY, f64::max);
                    let row_items: Vec<Rect> = frames.iter().copied().filter(|r| (r.y - last_row_y).abs() <= 120.0).collect();
                    let row_right = row_items.iter().map(|r| r.right()).fold(ORIGIN_X, f64::max);
                    let row_bottom = row_items.iter().map(|r| r.bottom()).fold(ORIGIN_Y, f64::max);
                    let next_x = round1(row_right + FRAME_GAP);
                    if next_x + w <= MAX_ROW_WIDTH {
                        Rect::new(next_x, last_row_y.max(ORIGIN_Y), w, h)
                    } else {
                        Rect::new(ORIGIN_X, round1(row_bottom + FRAME_GAP), w, h)
                    }
                }
            }
        }
    };

    let row_limit = MAX_ROW_WIDTH.max(candidate.x + w + FRAME_GAP);
    resolve_non_overlapping(candidate, &obstacles, FRAME_GAP, row_limit)
}

/// Layered topological auto-layout + atomic node & arrow creation inside a Frame.
pub fn draw_flowchart(doc: &mut CanvasDocument, req: &NoteCanvasDrawFlowchartRequest, fallback_frame_id: &str) -> Result<CanvasMutation, String> {
    if req.nodes.is_empty() {
        return Err("drawFlowchart requires at least one node".to_owned());
    }
    let direction = req.direction.unwrap_or_default();

    // Validate unique non-empty node IDs.
    let mut node_index: HashMap<String, usize> = HashMap::with_capacity(req.nodes.len());
    for (idx, n) in req.nodes.iter().enumerate() {
        let nid = n.id.trim();
        if nid.is_empty() {
            return Err(format!("flowchart node at index {idx} has an empty id"));
        }
        if node_index.insert(nid.to_owned(), idx).is_some() {
            return Err(format!("duplicate flowchart node id '{nid}'"));
        }
    }

    let layers = assign_layers(&req.nodes, &req.edges, &node_index);
    let max_layer = layers.iter().copied().max().unwrap_or(0);
    let mut by_layer: Vec<Vec<usize>> = vec![Vec::new(); max_layer + 1];
    for (idx, &layer) in layers.iter().enumerate() {
        by_layer[layer].push(idx);
    }

    let node_sizes: Vec<(f64, f64)> = req
        .nodes
        .iter()
        .map(|n| {
            let w = n.w.map(JsNumber::get).unwrap_or(DEFAULT_NODE_W).clamp(120.0, 520.0);
            let h = n.h.map(JsNumber::get).unwrap_or(DEFAULT_NODE_H).clamp(56.0, 320.0);
            (w, h)
        })
        .collect();

    // Compute relative positions inside the frame's content area (origin at 0, 0).
    let is_lr = matches!(direction, CanvasFlowDirection::Lr);
    let (primary_gap, cross_gap) = if is_lr { (FLOW_COL_GAP, FLOW_ROW_GAP) } else { (FLOW_ROW_GAP, FLOW_COL_GAP) };
    let primary_dim = |(w, h): (f64, f64)| if is_lr { w } else { h };
    let cross_dim = |(w, h): (f64, f64)| if is_lr { h } else { w };
    let layer_depths: Vec<f64> = by_layer
        .iter()
        .map(|grp| grp.iter().map(|&i| primary_dim(node_sizes[i])).fold(0.0, f64::max))
        .collect();
    let layer_spans: Vec<f64> = by_layer
        .iter()
        .map(|grp| grp.iter().map(|&i| cross_dim(node_sizes[i])).sum::<f64>() + cross_gap * grp.len().saturating_sub(1) as f64)
        .collect();
    let total_cross = layer_spans.iter().copied().fold(0.0, f64::max);
    let mut rel_positions = vec![(0.0, 0.0); req.nodes.len()];
    let mut cursor_p = 0.0;
    for (layer_idx, grp) in by_layer.iter().enumerate() {
        let mut cursor_c = (total_cross - layer_spans[layer_idx]) * 0.5;
        for &i in grp {
            let p = cursor_p + (layer_depths[layer_idx] - primary_dim(node_sizes[i])) * 0.5;
            rel_positions[i] = if is_lr { (p, cursor_c) } else { (cursor_c, p) };
            cursor_c += cross_dim(node_sizes[i]) + cross_gap;
        }
        cursor_p += layer_depths[layer_idx] + primary_gap;
    }
    let total_primary = (cursor_p - primary_gap).max(0.0);
    let (content_w, content_h) = if is_lr { (total_primary, total_cross) } else { (total_cross, total_primary) };

    let needed_w = (content_w + FRAME_PAD * 2.0).max(320.0);
    let needed_h = (content_h + FRAME_HEADER_H + FRAME_PAD * 2.0).max(200.0);

    let mut changed: Vec<(String, Value)> = Vec::new();
    let mut created_ids: Vec<String> = Vec::new();

    // Resolve or allocate target frame.
    let requested_fid = trim_non_empty(req.frame_id.as_deref());
    let (frame_id, frame_rect, origin_x, origin_y) = if let Some((fid, existing_rect)) = requested_fid.and_then(|fid| Some((fid, doc.element_rect(fid)?))) {
        let children = doc.child_rects(fid);
        let start_y = if children.is_empty() {
            existing_rect.y + FRAME_HEADER_H + FRAME_PAD
        } else {
            let max_b = children.iter().map(|r| r.bottom()).fold(existing_rect.y + FRAME_HEADER_H, f64::max);
            round1(max_b + FLOW_ROW_GAP)
        };
        let start_x = existing_rect.x + FRAME_PAD;
        let req_w = (start_x - existing_rect.x) + content_w + FRAME_PAD;
        let req_h = (start_y - existing_rect.y) + content_h + FRAME_PAD;
        let mut updated_rect = existing_rect;
        if req_w > existing_rect.w || req_h > existing_rect.h {
            updated_rect.w = existing_rect.w.max(round1(req_w));
            updated_rect.h = existing_rect.h.max(round1(req_h));
            if let Some(val) = doc.elements.get_mut(fid)
                && let Some(obj) = val.as_object_mut()
            {
                obj.insert("w".to_owned(), json!(round1(updated_rect.w)));
                obj.insert("h".to_owned(), json!(round1(updated_rect.h)));
                changed.push((fid.to_owned(), val.clone()));
            }
            push_overlapping_siblings_right(doc, fid, updated_rect, &mut changed);
        }
        (fid.to_owned(), updated_rect, start_x, start_y)
    } else {
        let alloc_req = NoteCanvasAllocateFrameRequest {
            id: req.id.clone(),
            title: trim_non_empty(req.frame_title.as_deref()).unwrap_or("Flowchart").to_owned(),
            frame_id: requested_fid.map(ToOwned::to_owned),
            width: Some(JsNumber(needed_w)),
            height: Some(JsNumber(needed_h)),
            fill: req.frame_fill.clone(),
            placement: Some(CanvasFramePlacement::Auto),
            near_element_id: None,
            agent: req.agent.clone(),
            origin: req.origin.clone(),
            summary: req.summary.clone(),
        };
        let mut alloc = allocate_frame(doc, &alloc_req, fallback_frame_id)?;
        created_ids.push(alloc.frame_id.clone());
        changed.append(&mut alloc.changed);
        (
            alloc.frame_id,
            alloc.bounds,
            alloc.bounds.x + FRAME_PAD,
            alloc.bounds.y + FRAME_HEADER_H + FRAME_PAD,
        )
    };

    // Emit nodes.
    let mut resolved_node_ids: HashMap<String, String> = HashMap::with_capacity(req.nodes.len());
    for (idx, n) in req.nodes.iter().enumerate() {
        let raw_id = n.id.trim();
        let el_id = raw_id.to_owned();
        resolved_node_ids.insert(raw_id.to_owned(), el_id.clone());
        let (rx, ry) = rel_positions[idx];
        let (nw, nh) = node_sizes[idx];
        let shape = trim_non_empty(n.shape.as_deref()).unwrap_or("card");
        let fill = trim_non_empty(n.fill.as_deref()).unwrap_or("default");

        let mut val = json!({
            "id": el_id,
            "type": "shape",
            "shape": shape,
            "parentId": frame_id,
            "x": round1(origin_x + rx),
            "y": round1(origin_y + ry),
            "w": round1(nw),
            "h": round1(nh),
            "z": 10,
            "title": n.title.trim(),
            "fill": fill,
        });
        if let Some(obj) = val.as_object_mut() {
            insert_opt_str(obj, "body", n.body.as_deref());
            insert_opt_str(obj, "badge", n.badge.as_deref());
        }
        doc.elements.insert(el_id.clone(), val.clone());
        created_ids.push(el_id.clone());
        changed.push((el_id, val));
    }

    // Emit bound arrows.
    for (eidx, e) in req.edges.iter().enumerate() {
        let from_key = e.from.trim();
        let to_key = e.to.trim();
        let Some(&from_idx) = node_index.get(from_key) else {
            return Err(format!("flowchart edge {eidx} references unknown 'from' node '{from_key}'"));
        };
        let Some(&to_idx) = node_index.get(to_key) else {
            return Err(format!("flowchart edge {eidx} references unknown 'to' node '{to_key}'"));
        };
        let from_id = &resolved_node_ids[from_key];
        let to_id = &resolved_node_ids[to_key];
        let (from_side, to_side) = match (direction, layers[to_idx].cmp(&layers[from_idx])) {
            (CanvasFlowDirection::Lr, std::cmp::Ordering::Greater) => ("e", "w"),
            (CanvasFlowDirection::Lr, std::cmp::Ordering::Equal) => {
                if rel_positions[to_idx].1 >= rel_positions[from_idx].1 {
                    ("s", "n")
                } else {
                    ("n", "s")
                }
            }
            (CanvasFlowDirection::Lr, std::cmp::Ordering::Less) => ("s", "s"),
            (CanvasFlowDirection::Tb, std::cmp::Ordering::Greater) => ("s", "n"),
            (CanvasFlowDirection::Tb, std::cmp::Ordering::Equal) => {
                if rel_positions[to_idx].0 >= rel_positions[from_idx].0 {
                    ("e", "w")
                } else {
                    ("w", "e")
                }
            }
            (CanvasFlowDirection::Tb, std::cmp::Ordering::Less) => ("e", "e"),
        };

        let edge_id = trim_non_empty(e.id.as_deref())
            .map(ToOwned::to_owned)
            .unwrap_or_else(|| format!("edge_{from_id}_{to_id}_{eidx}"));
        let curve = trim_non_empty(e.curve.as_deref()).unwrap_or("smooth");
        let style = trim_non_empty(e.style.as_deref()).unwrap_or("solid");

        let mut val = json!({
            "id": edge_id,
            "type": "arrow",
            "parentId": frame_id,
            "from": { "id": from_id, "side": from_side },
            "to": { "id": to_id, "side": to_side },
            "curve": curve,
            "style": style,
            "endHead": "arrow",
            "z": 20,
        });
        if let Some(obj) = val.as_object_mut() {
            insert_opt_str(obj, "label", e.label.as_deref());
        }
        doc.elements.insert(edge_id.clone(), val.clone());
        created_ids.push(edge_id.clone());
        changed.push((edge_id, val));
    }

    Ok(CanvasMutation {
        frame_id: Some(frame_id),
        created_ids,
        bounds: frame_rect,
        changed,
    })
}

fn assign_layers(nodes: &[CanvasFlowNodeInput], edges: &[vibevalley_protocol::CanvasFlowEdgeInput], node_index: &HashMap<String, usize>) -> Vec<usize> {
    let n = nodes.len();
    let mut adj: Vec<Vec<usize>> = vec![Vec::new(); n];
    let mut indeg: Vec<usize> = vec![0; n];
    for e in edges {
        if let (Some(&u), Some(&v)) = (node_index.get(e.from.trim()), node_index.get(e.to.trim()))
            && u != v
        {
            adj[u].push(v);
            indeg[v] += 1;
        }
    }

    let mut layers = vec![0usize; n];
    let mut visited = vec![false; n];
    let mut queue: VecDeque<usize> = (0..n).filter(|&i| indeg[i] == 0).collect();

    let mut processed = 0usize;
    while processed < n {
        if queue.is_empty() {
            // Break cycle deterministically by picking unvisited node with lowest remaining in-degree.
            if let Some(next) = (0..n).filter(|&i| !visited[i]).min_by_key(|&i| (indeg[i], i)) {
                queue.push_back(next);
            } else {
                break;
            }
        }
        while let Some(u) = queue.pop_front() {
            if visited[u] {
                continue;
            }
            visited[u] = true;
            processed += 1;
            for &v in &adj[u] {
                if !visited[v] {
                    layers[v] = layers[v].max(layers[u] + 1);
                    indeg[v] = indeg[v].saturating_sub(1);
                    if indeg[v] == 0 {
                        queue.push_back(v);
                    }
                }
            }
        }
    }

    layers
}

fn sticky_style(category: CanvasStickyCategory) -> (&'static str, &'static str) {
    match category {
        CanvasStickyCategory::Topic => ("water", "议题"),
        CanvasStickyCategory::Decision => ("leaf", "结论"),
        CanvasStickyCategory::Risk => ("berry", "风险"),
        CanvasStickyCategory::Todo => ("sun", "待办"),
    }
}

/// Adds a categorized sticky note (`topic`, `decision`, `risk`, `todo`) into a
/// target Frame, next to a target element, or in a free non-overlapping spot.
pub fn add_sticky(doc: &mut CanvasDocument, req: &NoteCanvasAddStickyRequest, generated_id: &str) -> Result<CanvasMutation, String> {
    let title = req.title.trim();
    if title.is_empty() {
        return Err("sticky title must not be empty".to_owned());
    }
    let sticky_id = trim_non_empty(req.sticky_id.as_deref()).unwrap_or(generated_id).to_owned();
    let w = req.w.map(JsNumber::get).unwrap_or(DEFAULT_STICKY_W).clamp(140.0, 520.0);
    let h = req.h.map(JsNumber::get).unwrap_or(DEFAULT_STICKY_H).clamp(72.0, 360.0);

    let (parent_id, rect, mut changed) = place_item(
        doc,
        w,
        h,
        req.frame_id.as_deref(),
        req.near_element_id.as_deref(),
        req.x.map(JsNumber::get),
        req.y.map(JsNumber::get),
    )?;

    let val = build_sticky_value(&sticky_id, parent_id.as_deref(), req.category, title, req.body.as_deref(), rect);
    doc.elements.insert(sticky_id.clone(), val.clone());
    changed.push((sticky_id.clone(), val));

    Ok(CanvasMutation {
        frame_id: parent_id,
        created_ids: vec![sticky_id],
        bounds: rect,
        changed,
    })
}

/// Pins an image card (`type: "image"`) into a target Frame, next to a target
/// element, or in a free non-overlapping spot.
pub fn pin_image(doc: &mut CanvasDocument, req: &NoteCanvasPinImageRequest, generated_id: &str) -> Result<CanvasMutation, String> {
    let uri = req.uri.trim();
    let attachment_id = trim_non_empty(req.attachment_id.as_deref());
    if uri.is_empty() && attachment_id.is_none() {
        return Err("pinImage requires a non-empty 'uri' or 'attachmentId'".to_owned());
    }
    let element_id = trim_non_empty(req.element_id.as_deref()).unwrap_or(generated_id).to_owned();
    let w = req.w.map(JsNumber::get).unwrap_or(DEFAULT_IMAGE_W).clamp(140.0, 960.0);
    let h = req.h.map(JsNumber::get).unwrap_or(DEFAULT_IMAGE_H).clamp(100.0, 720.0);

    let (parent_id, rect, mut changed) = place_item(
        doc,
        w,
        h,
        req.frame_id.as_deref(),
        req.near_element_id.as_deref(),
        req.x.map(JsNumber::get),
        req.y.map(JsNumber::get),
    )?;

    let mut val = json!({
        "id": element_id,
        "type": "image",
        "x": round1(rect.x),
        "y": round1(rect.y),
        "w": round1(rect.w),
        "h": round1(rect.h),
        "z": 10,
        "uri": uri,
    });
    if let Some(obj) = val.as_object_mut() {
        insert_opt_str(obj, "parentId", parent_id.as_deref());
        insert_opt_str(obj, "attachmentId", attachment_id);
        insert_opt_str(obj, "alt", req.alt.as_deref());
    }
    doc.elements.insert(element_id.clone(), val.clone());
    changed.push((element_id.clone(), val));

    Ok(CanvasMutation {
        frame_id: parent_id,
        created_ids: vec![element_id],
        bounds: rect,
        changed,
    })
}

fn place_item(
    doc: &mut CanvasDocument,
    w: f64,
    h: f64,
    frame_id: Option<&str>,
    near_element_id: Option<&str>,
    explicit_x: Option<f64>,
    explicit_y: Option<f64>,
) -> Result<(Option<String>, Rect, Vec<ElementPatch>), String> {
    let mut changed = Vec::new();
    let frame_id_clean = trim_non_empty(frame_id);

    if let (Some(x), Some(y)) = (explicit_x, explicit_y) {
        return Ok((frame_id_clean.map(ToOwned::to_owned), Rect::new(x, y, w, h), changed));
    }

    if let Some(fid) = frame_id_clean {
        let Some(frame_rect) = doc.element_rect(fid) else {
            return Err(format!("target frame '{fid}' not found on board"));
        };
        let children = doc.child_rects(fid);
        let inner_left = frame_rect.x + FRAME_PAD;
        let inner_top = frame_rect.y + FRAME_HEADER_H + FRAME_PAD;
        let inner_right = (frame_rect.right() - FRAME_PAD).max(inner_left + w);
        let (cur, _) = scan_non_overlapping(Rect::new(inner_left, inner_top, w, h), &children, ITEM_GAP, inner_left, inner_right + 1.0);

        // Expand frame width/height if item overflows bottom or right.
        let need_w = (cur.right() + FRAME_PAD - frame_rect.x).max(frame_rect.w);
        let need_h = (cur.bottom() + FRAME_PAD - frame_rect.y).max(frame_rect.h);
        if (need_w > frame_rect.w + 0.5 || need_h > frame_rect.h + 0.5)
            && let Some(val) = doc.elements.get_mut(fid)
            && let Some(obj) = val.as_object_mut()
        {
            obj.insert("w".to_owned(), json!(round1(need_w)));
            obj.insert("h".to_owned(), json!(round1(need_h)));
            changed.push((fid.to_owned(), val.clone()));
            let expanded = Rect::new(frame_rect.x, frame_rect.y, round1(need_w), round1(need_h));
            push_overlapping_siblings_right(doc, fid, expanded, &mut changed);
        }

        return Ok((Some(fid.to_owned()), cur, changed));
    }

    if let Some(near_id) = near_element_id.map(str::trim).filter(|s| !s.is_empty()) {
        let Some(anchor) = doc.element_rect(near_id) else {
            return Err(format!("nearElementId '{near_id}' not found on board"));
        };
        let parent_id = doc
            .elements
            .get(near_id)
            .and_then(|v| v.get("parentId"))
            .and_then(Value::as_str)
            .filter(|s| !s.trim().is_empty())
            .map(ToOwned::to_owned);
        let obstacles: Vec<Rect> = if let Some(ref pid) = parent_id {
            doc.child_rects(pid)
        } else {
            doc.top_level_rects().into_iter().map(|(_, _, r)| r).collect()
        };
        let candidate = Rect::new(round1(anchor.right() + ITEM_GAP), anchor.y, w, h);
        let rect = resolve_non_overlapping(candidate, &obstacles, ITEM_GAP, MAX_ROW_WIDTH.max(candidate.right() + ITEM_GAP));
        return Ok((parent_id, rect, changed));
    }

    let obstacles: Vec<Rect> = doc.top_level_rects().into_iter().map(|(_, _, r)| r).collect();
    let candidate = if obstacles.is_empty() {
        Rect::new(ORIGIN_X, ORIGIN_Y, w, h)
    } else {
        let rightmost = obstacles
            .iter()
            .copied()
            .max_by(|a, b| a.right().total_cmp(&b.right()))
            .unwrap_or(Rect::new(ORIGIN_X, ORIGIN_Y, 0.0, 0.0));
        Rect::new(round1(rightmost.right() + ITEM_GAP), rightmost.y, w, h)
    };
    let rect = resolve_non_overlapping(candidate, &obstacles, ITEM_GAP, MAX_ROW_WIDTH);
    Ok((None, rect, changed))
}

/// When an existing Frame expands and would encroach on sibling top-level frames/elements
/// to its right or below, cascades them (and their child elements) to preserve `FRAME_GAP`.
fn push_overlapping_siblings_right(doc: &mut CanvasDocument, source_id: &str, source_rect: Rect, changed: &mut Vec<ElementPatch>) {
    let mut queue: VecDeque<(String, Rect)> = VecDeque::new();
    queue.push_back((source_id.to_owned(), source_rect));

    let mut iterations = 0usize;
    while let Some((src_id, src_rect)) = queue.pop_front() {
        iterations += 1;
        if iterations > 64 {
            break;
        }
        let mut to_shift: Vec<(String, f64, f64, Rect)> = Vec::new();
        for (other_id, _is_container, other_rect) in doc.top_level_rects() {
            if other_id == src_id {
                continue;
            }
            if !src_rect.intersects_with_margin(other_rect, FRAME_GAP - 0.5) {
                continue;
            }
            // Same horizontal band -> push rightward; strictly below -> push downward.
            if other_rect.y > src_rect.y + 40.0 && other_rect.x < src_rect.right() && other_rect.right() > src_rect.x {
                let target_y = round1(src_rect.bottom() + FRAME_GAP);
                let dy = round1(target_y - other_rect.y);
                if dy > 0.5 {
                    let shifted = Rect::new(other_rect.x, other_rect.y + dy, other_rect.w, other_rect.h);
                    to_shift.push((other_id, 0.0, dy, shifted));
                }
            } else if other_rect.x >= src_rect.x {
                let target_x = round1(src_rect.right() + FRAME_GAP);
                let dx = round1(target_x - other_rect.x);
                if dx > 0.5 {
                    let shifted = Rect::new(other_rect.x + dx, other_rect.y, other_rect.w, other_rect.h);
                    to_shift.push((other_id, dx, 0.0, shifted));
                }
            }
        }
        for (sib_id, dx, dy, shifted_rect) in to_shift {
            translate_subtree(doc, &sib_id, dx, dy, changed);
            queue.push_back((sib_id, shifted_rect));
        }
    }
}

fn translate_subtree(doc: &mut CanvasDocument, root_id: &str, dx: f64, dy: f64, changed: &mut Vec<ElementPatch>) {
    let ids: Vec<String> = doc
        .elements
        .iter()
        .filter(|(id, val)| id.as_str() == root_id || val.get("parentId").and_then(Value::as_str) == Some(root_id))
        .map(|(id, _)| id.clone())
        .collect();
    for id in ids {
        if let Some(val) = doc.elements.get_mut(&id)
            && let Some(obj) = val.as_object_mut()
            && let (Some(x), Some(y)) = (obj.get("x").and_then(Value::as_f64), obj.get("y").and_then(Value::as_f64))
        {
            obj.insert("x".to_owned(), json!(round1(x + dx)));
            obj.insert("y".to_owned(), json!(round1(y + dy)));
            changed.push((id, val.clone()));
        }
    }
}

/// Seeds all elements of `doc` into `CollabDoc`'s `entries` (`board/meta` + `elements/<id>`)
/// if not yet present, then applies `changed_elements` as property-level LoroMap patches.
pub fn sync_canvas_patches_into_doc(collab: &CollabDoc, doc: &CanvasDocument, changed_elements: &[(String, Value)]) -> Result<(), CollabError> {
    collab.entry_patch_json("board/meta", &doc.board_meta_value())?;
    let existing = collab.project_snapshot().entries;
    let mut patched_ids: HashSet<&str> = HashSet::with_capacity(changed_elements.len());
    for (id, val) in changed_elements {
        patched_ids.insert(id.as_str());
        let path = format!("elements/{id}");
        if val.is_null() {
            collab.entry_delete(&path)?;
        } else {
            collab.entry_patch_json(&path, val)?;
        }
    }
    for (id, val) in &doc.elements {
        if patched_ids.contains(id.as_str()) {
            continue;
        }
        let path = format!("elements/{id}");
        if !existing.contains_key(&path) {
            collab.entry_patch_json(&path, val)?;
        }
    }
    Ok(())
}

/// Projects `structure/board.json` from a `CollabDoc`'s `DocSnapshot` entries (`elements/*` + `board/meta`).
/// Used when merging concurrent CRDT updates from multiple peers/agents.
pub fn project_canvas_from_snapshot(snap: &DocSnapshot) -> Option<CanvasDocument> {
    let has_elements = snap.entries.keys().any(|k| k.starts_with("elements/"));
    if !has_elements && !snap.entries.contains_key("board/meta") {
        return None;
    }
    let mut doc = CanvasDocument::default();
    if let Some(meta) = snap.entries.get("board/meta").and_then(Value::as_object) {
        if let Some(g) = meta.get("grid") {
            doc.grid = g.clone();
        }
        if let Some(vp) = meta.get("viewport").and_then(Value::as_object) {
            doc.viewport = vp.clone();
        }
    }
    for (path, val) in &snap.entries {
        if let Some(id) = path.strip_prefix("elements/")
            && val.is_object()
        {
            doc.elements.insert(id.to_owned(), val.clone());
        }
    }
    Some(doc)
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CanvasFrameSummary {
    pub id: String,
    pub title: String,
    pub child_count: usize,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CanvasStickySummary {
    pub id: String,
    pub category: CanvasStickyCategory,
    pub title: String,
    pub body: Option<String>,
    pub frame_id: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CanvasImageSummary {
    pub id: String,
    pub alt: Option<String>,
    pub uri: String,
    pub frame_id: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CanvasFlowEdgeSummary {
    pub from_title: String,
    pub to_title: String,
    pub label: Option<String>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct CanvasMeetingSummary {
    pub frames: Vec<CanvasFrameSummary>,
    pub topics: Vec<CanvasStickySummary>,
    pub decisions: Vec<CanvasStickySummary>,
    pub risks: Vec<CanvasStickySummary>,
    pub todos: Vec<CanvasStickySummary>,
    pub flow_nodes: Vec<String>,
    pub flow_edges: Vec<CanvasFlowEdgeSummary>,
    pub images: Vec<CanvasImageSummary>,
    pub total_elements: usize,
}

fn element_label(obj: &Map<String, Value>) -> String {
    for key in ["title", "label", "text"] {
        if let Some(s) = obj.get(key).and_then(Value::as_str).map(str::trim).filter(|s| !s.is_empty()) {
            return s.to_owned();
        }
    }
    obj.get("id").and_then(Value::as_str).unwrap_or("").trim().to_owned()
}

fn infer_sticky_category(obj: &Map<String, Value>) -> CanvasStickyCategory {
    if let Some(cat) = obj.get("category").and_then(Value::as_str) {
        match cat.trim().to_ascii_lowercase().as_str() {
            "topic" => return CanvasStickyCategory::Topic,
            "decision" => return CanvasStickyCategory::Decision,
            "risk" => return CanvasStickyCategory::Risk,
            "todo" => return CanvasStickyCategory::Todo,
            _ => {}
        }
    }
    if let Some(badge) = obj.get("badge").and_then(Value::as_str).map(str::trim) {
        match badge {
            "结论" | "Decision" | "decision" => return CanvasStickyCategory::Decision,
            "风险" | "Risk" | "risk" => return CanvasStickyCategory::Risk,
            "待办" | "Todo" | "todo" | "TODO" => return CanvasStickyCategory::Todo,
            "议题" | "Topic" | "topic" => return CanvasStickyCategory::Topic,
            _ => {}
        }
    }
    match obj.get("fill").and_then(Value::as_str).map(str::trim) {
        Some("leaf") => CanvasStickyCategory::Decision,
        Some("berry") => CanvasStickyCategory::Risk,
        Some("sun") => CanvasStickyCategory::Todo,
        _ => CanvasStickyCategory::Topic,
    }
}

/// Extracts frames, categorized stickies, flowchart nodes/edges, and pinned images
/// from a whiteboard `CanvasDocument`.
pub fn summarize_canvas(doc: &CanvasDocument) -> CanvasMeetingSummary {
    let mut summary = CanvasMeetingSummary {
        total_elements: doc.elements.len(),
        ..Default::default()
    };

    let mut child_counts: HashMap<String, usize> = HashMap::new();
    let mut node_titles: HashMap<String, String> = HashMap::new();

    for (id, val) in &doc.elements {
        let Some(obj) = val.as_object() else { continue };
        if let Some(pid) = obj.get("parentId").and_then(Value::as_str).map(str::trim).filter(|s| !s.is_empty()) {
            *child_counts.entry(pid.to_owned()).or_insert(0) += 1;
        }
        node_titles.insert(id.clone(), element_label(obj));
    }

    for (id, val) in &doc.elements {
        let Some(obj) = val.as_object() else { continue };
        let el_type = str_field(obj, "type");
        let shape = str_field(obj, "shape");
        let parent_id = opt_str_field(obj, "parentId").map(ToOwned::to_owned);
        let title = element_label(obj);
        let body = opt_str_field(obj, "body").map(ToOwned::to_owned);

        match el_type {
            t if is_container_type(t) => {
                summary.frames.push(CanvasFrameSummary {
                    id: id.clone(),
                    title,
                    child_count: child_counts.get(id).copied().unwrap_or(0),
                });
            }
            "image" => {
                summary.images.push(CanvasImageSummary {
                    id: id.clone(),
                    alt: opt_str_field(obj, "alt").map(ToOwned::to_owned),
                    uri: str_field(obj, "uri").trim().to_owned(),
                    frame_id: parent_id,
                });
            }
            "arrow" | "edge" => {
                let from_id = arrow_endpoint(obj, "from");
                let to_id = arrow_endpoint(obj, "to");
                if !from_id.is_empty() && !to_id.is_empty() {
                    summary.flow_edges.push(CanvasFlowEdgeSummary {
                        from_title: node_titles.get(from_id).cloned().unwrap_or_else(|| from_id.to_owned()),
                        to_title: node_titles.get(to_id).cloned().unwrap_or_else(|| to_id.to_owned()),
                        label: opt_str_field(obj, "label").map(ToOwned::to_owned),
                    });
                }
            }
            "shape" if shape == "sticky" || obj.get("category").is_some() => {
                let category = infer_sticky_category(obj);
                let sticky = CanvasStickySummary {
                    id: id.clone(),
                    category,
                    title,
                    body,
                    frame_id: parent_id,
                };
                match category {
                    CanvasStickyCategory::Topic => summary.topics.push(sticky),
                    CanvasStickyCategory::Decision => summary.decisions.push(sticky),
                    CanvasStickyCategory::Risk => summary.risks.push(sticky),
                    CanvasStickyCategory::Todo => summary.todos.push(sticky),
                }
            }
            "shape" | "card" | "text" if !title.is_empty() => summary.flow_nodes.push(title),
            _ => {}
        }
    }

    summary
}

fn clean_todo_title(raw: &str) -> String {
    let mut s = raw.trim();
    for prefix in ["- [ ]", "- [x]", "- [X]", "[ ]", "[x]", "[X]", "TODO:", "todo:", "待办：", "待办:", "- "] {
        if let Some(rest) = s.strip_prefix(prefix) {
            s = rest.trim();
        }
    }
    s.to_owned()
}

/// Extracts deduplicated `(title, description)` pairs from all `todo` stickies on the board.
pub fn extract_deduped_todo_items(summary: &CanvasMeetingSummary, board_title: &str, board_note_id: &str) -> Vec<(String, String)> {
    let mut seen: HashSet<String> = HashSet::new();
    let mut out = Vec::new();
    for sticky in &summary.todos {
        let title = clean_todo_title(&sticky.title);
        if title.is_empty() {
            continue;
        }
        let norm = title.to_lowercase();
        if !seen.insert(norm) {
            continue;
        }
        let mut desc = String::new();
        if let Some(body) = sticky.body.as_deref().filter(|b| !b.is_empty()) {
            desc.push_str(body);
            desc.push_str("\n\n");
        }
        desc.push_str(&format!("From whiteboard [[note:{board_note_id}]] ({board_title})."));
        out.push((title, desc));
    }
    out
}

/// Renders a structured Markdown meeting minutes document from a whiteboard summary.
pub fn render_meeting_minutes_markdown(board_title: &str, board_note_id: &str, summary: &CanvasMeetingSummary) -> String {
    let mut md = String::new();
    md.push_str(&format!("# {board_title} · Meeting Minutes\n\n"));
    md.push_str(&format!("Source whiteboard: [[note:{board_note_id}]]\n\n"));

    if !summary.frames.is_empty() {
        md.push_str("## Frames\n\n");
        for f in &summary.frames {
            md.push_str(&format!("- **{}** ({} elements)\n", f.title, f.child_count));
        }
        md.push('\n');
    }

    for (heading, items) in [("Topics", &summary.topics), ("Decisions", &summary.decisions), ("Risks", &summary.risks)] {
        if !items.is_empty() {
            md.push_str(&format!("## {heading}\n\n"));
            for item in items {
                match item.body.as_deref() {
                    Some(b) => md.push_str(&format!("- **{}**: {b}\n", item.title)),
                    None => md.push_str(&format!("- {}\n", item.title)),
                }
            }
            md.push('\n');
        }
    }

    if !summary.todos.is_empty() {
        md.push_str("## Action Items\n\n");
        for item in &summary.todos {
            let clean = clean_todo_title(&item.title);
            let title = if clean.is_empty() { &item.title } else { &clean };
            match item.body.as_deref() {
                Some(b) => md.push_str(&format!("- [ ] **{title}** — {b}\n")),
                None => md.push_str(&format!("- [ ] {title}\n")),
            }
        }
        md.push('\n');
    }

    if !summary.flow_edges.is_empty() || !summary.flow_nodes.is_empty() {
        md.push_str("## Flowcharts & Diagrams\n\n");
        for edge in &summary.flow_edges {
            match edge.label.as_deref() {
                Some(lbl) => md.push_str(&format!("- {} --({})--> {}\n", edge.from_title, lbl, edge.to_title)),
                None => md.push_str(&format!("- {} --> {}\n", edge.from_title, edge.to_title)),
            }
        }
        if summary.flow_edges.is_empty() {
            for node in &summary.flow_nodes {
                md.push_str(&format!("- {node}\n"));
            }
        }
        md.push('\n');
    }

    if !summary.images.is_empty() {
        md.push_str("## Pinned Visuals\n\n");
        for img in &summary.images {
            let label = img.alt.as_deref().unwrap_or(&img.id);
            md.push_str(&format!("- {label} (`{}`)\n", img.uri));
        }
        md.push('\n');
    }

    md
}

/// Builds a concise structured JSON snapshot of a whiteboard for `VoiceAgentHost`'s fast `whiteboard_snapshot` tool.
pub fn format_canvas_snapshot_for_voice(board_title: &str, note_id: &str, doc: &CanvasDocument, selected_ids: &[String]) -> Value {
    let summary = summarize_canvas(doc);
    let selected: Vec<Value> = selected_ids
        .iter()
        .filter_map(|id| {
            let obj = doc.elements.get(id)?.as_object()?;
            Some(json!({
                "id": id,
                "type": obj.get("type").and_then(Value::as_str).unwrap_or("unknown"),
                "title": element_label(obj),
            }))
        })
        .collect();
    let frames: Vec<Value> = summary
        .frames
        .iter()
        .map(|f| json!({ "id": f.id, "title": f.title, "children": f.child_count }))
        .collect();
    let stickies =
        |items: &[CanvasStickySummary]| -> Vec<Value> { items.iter().map(|s| json!({ "id": s.id, "title": s.title, "frameId": s.frame_id })).collect() };

    json!({
        "noteId": note_id,
        "title": board_title,
        "totalElements": summary.total_elements,
        "frames": frames,
        "stickies": {
            "topic": stickies(&summary.topics),
            "decision": stickies(&summary.decisions),
            "risk": stickies(&summary.risks),
            "todo": stickies(&summary.todos),
        },
        "flowNodeCount": summary.flow_nodes.len(),
        "flowEdgeCount": summary.flow_edges.len(),
        "imageCount": summary.images.len(),
        "selected": selected,
    })
}

/// Result of applying or organizing a board with a curated 4-zone meeting template.
#[derive(Debug, Clone)]
pub struct AppliedTemplate {
    pub template: WhiteboardMeetingTemplateId,
    pub mode: WhiteboardTemplateMode,
    pub frame_ids: Vec<String>,
    pub created_ids: Vec<String>,
    pub moved_ids: Vec<String>,
    pub bounds: Rect,
    pub changed: Vec<ElementPatch>,
}

struct TemplateZoneSpec {
    slot: &'static str,
    title: &'static str,
    fill: &'static str,
    base_w: f64,
    base_h: f64,
    starter_category: CanvasStickyCategory,
    starter_title: &'static str,
    starter_body: &'static str,
}

#[allow(clippy::too_many_arguments)]
const fn zone_spec(
    slot: &'static str,
    title: &'static str,
    fill: &'static str,
    base_w: f64,
    base_h: f64,
    starter_category: CanvasStickyCategory,
    starter_title: &'static str,
    starter_body: &'static str,
) -> TemplateZoneSpec {
    TemplateZoneSpec {
        slot,
        title,
        fill,
        base_w,
        base_h,
        starter_category,
        starter_title,
        starter_body,
    }
}

struct MeetingTemplateSpec {
    zones: [TemplateZoneSpec; 4],
    /// Sticky zone index by `[Topic, Decision, Risk, Todo]`.
    sticky_zones: [usize; 4],
    image_zone: usize,
}

const MEETING_TEMPLATES: [MeetingTemplateSpec; 4] = {
    use CanvasStickyCategory::{Decision, Risk, Todo, Topic};
    [
        // Architecture
        MeetingTemplateSpec {
            zones: [
                zone_spec(
                    "z1",
                    "1. 目标与边界",
                    "water",
                    540.0,
                    460.0,
                    Topic,
                    "核心目标与非目标",
                    "明确 SLA、吞吐上限与不纳入本期的范围",
                ),
                zone_spec(
                    "z2",
                    "2. 系统架构与核心流程",
                    "lavender",
                    1120.0,
                    460.0,
                    Topic,
                    "端到端数据流与关键模块",
                    "在此绘制核心链路流程图或贴入架构草图",
                ),
                zone_spec(
                    "z3",
                    "3. 风险与权衡",
                    "peach",
                    820.0,
                    420.0,
                    Risk,
                    "关键瓶颈与降级策略",
                    "记录单点故障、并发冲突与方案取舍",
                ),
                zone_spec(
                    "z4",
                    "4. 行动项",
                    "leaf",
                    840.0,
                    420.0,
                    Todo,
                    "拆分一期落地工单与负责人",
                    "散会归档将自动把待办便签转为工单",
                ),
            ],
            sticky_zones: [0, 0, 2, 3],
            image_zone: 1,
        },
        // Kickoff
        MeetingTemplateSpec {
            zones: [
                zone_spec(
                    "z1",
                    "1. 痛点与目标",
                    "water",
                    540.0,
                    460.0,
                    Topic,
                    "用户痛点与成功指标",
                    "写清当前卡点与上线后的可衡量目标",
                ),
                zone_spec(
                    "z2",
                    "2. 核心用户旅程",
                    "lavender",
                    1120.0,
                    460.0,
                    Topic,
                    "关键入口与主链路步骤",
                    "用流程图梳理从触发到完成的关键节点",
                ),
                zone_spec(
                    "z3",
                    "3. 界面草图与视觉参考",
                    "peach",
                    820.0,
                    420.0,
                    Topic,
                    "低保真草图与竞品参考",
                    "贴入界面截图、设计稿或概念图",
                ),
                zone_spec(
                    "z4",
                    "4. 拍板与排期",
                    "leaf",
                    840.0,
                    420.0,
                    Todo,
                    "确认里程碑与首周交付项",
                    "写明关键拍板结论与待跟进工单",
                ),
            ],
            sticky_zones: [0, 3, 0, 3],
            image_zone: 2,
        },
        // Brainstorm
        MeetingTemplateSpec {
            zones: [
                zone_spec(
                    "z1",
                    "1. 灵感发散",
                    "sun",
                    760.0,
                    420.0,
                    Topic,
                    "先求数量，不急着否决",
                    "每人 3 分钟快速贴出点子、案例或参考图",
                ),
                zone_spec(
                    "z2",
                    "2. 方案聚类",
                    "water",
                    760.0,
                    420.0,
                    Topic,
                    "合并相近方向，提炼主题",
                    "把相似便签归组并连线梳理因果关系",
                ),
                zone_spec(
                    "z3",
                    "3. 争议与约束",
                    "peach",
                    760.0,
                    420.0,
                    Risk,
                    "技术、成本与体验约束",
                    "标出高争议点与需要验证的前提假设",
                ),
                zone_spec(
                    "z4",
                    "4. 精选落地",
                    "leaf",
                    760.0,
                    420.0,
                    Todo,
                    "挑出 Top 2 方案进入原型验证",
                    "把拍板结论与下一步行动转成可执行待办",
                ),
            ],
            sticky_zones: [0, 3, 2, 3],
            image_zone: 0,
        },
        // Retro
        MeetingTemplateSpec {
            zones: [
                zone_spec(
                    "z1",
                    "1. 做得好（顺风）",
                    "leaf",
                    760.0,
                    420.0,
                    Decision,
                    "值得继续保持的实践",
                    "记录本轮提速最明显的方法与协作亮点",
                ),
                zone_spec(
                    "z2",
                    "2. 卡点（锚点）",
                    "peach",
                    760.0,
                    420.0,
                    Topic,
                    "拖慢进度的主要阻力",
                    "定位反复返工、等待阻塞或信息断层",
                ),
                zone_spec(
                    "z3",
                    "3. 潜在风险（暗礁）",
                    "lavender",
                    760.0,
                    420.0,
                    Risk,
                    "下轮可能爆发的隐患",
                    "提前标出技术债、性能拐点或外部依赖",
                ),
                zone_spec(
                    "z4",
                    "4. 下轮改进",
                    "sun",
                    760.0,
                    420.0,
                    Todo,
                    "定 1–3 条可验证的改进行动",
                    "每条行动明确验收方式，散会直接转工单",
                ),
            ],
            sticky_zones: [1, 0, 2, 3],
            image_zone: 1,
        },
    ]
};

fn meeting_template_spec(template: WhiteboardMeetingTemplateId) -> &'static MeetingTemplateSpec {
    match template {
        WhiteboardMeetingTemplateId::Architecture => &MEETING_TEMPLATES[0],
        WhiteboardMeetingTemplateId::Kickoff => &MEETING_TEMPLATES[1],
        WhiteboardMeetingTemplateId::Brainstorm => &MEETING_TEMPLATES[2],
        WhiteboardMeetingTemplateId::Retro => &MEETING_TEMPLATES[3],
    }
}

fn template_zones(template: WhiteboardMeetingTemplateId) -> &'static [TemplateZoneSpec; 4] {
    &meeting_template_spec(template).zones
}

fn template_frame_id(template: WhiteboardMeetingTemplateId, slot: &str) -> String {
    format!("tpl_{}_{}", template.as_str(), slot)
}

fn template_starter_id(template: WhiteboardMeetingTemplateId, slot: &str) -> String {
    format!("tpl_{}_{}_guide", template.as_str(), slot)
}

fn build_frame_value(id: &str, title: &str, fill: &str, rect: Rect) -> Value {
    json!({
        "id": id,
        "type": "container",
        "x": round1(rect.x),
        "y": round1(rect.y),
        "w": round1(rect.w),
        "h": round1(rect.h),
        "z": 1,
        "title": title,
        "fill": fill,
    })
}

fn build_sticky_value(id: &str, parent_id: Option<&str>, category: CanvasStickyCategory, title: &str, body: Option<&str>, rect: Rect) -> Value {
    let (fill, badge) = sticky_style(category);
    let mut val = json!({
        "id": id,
        "type": "shape",
        "shape": "sticky",
        "x": round1(rect.x),
        "y": round1(rect.y),
        "w": round1(rect.w),
        "h": round1(rect.h),
        "z": 10,
        "title": title,
        "badge": badge,
        "fill": fill,
        "category": category.as_str(),
    });
    if let Some(obj) = val.as_object_mut() {
        insert_opt_str(obj, "parentId", parent_id);
        insert_opt_str(obj, "body", body);
    }
    val
}

fn union_rects(rects: &[Rect]) -> Rect {
    let mut min_x = f64::INFINITY;
    let mut min_y = f64::INFINITY;
    let mut max_x = f64::NEG_INFINITY;
    let mut max_y = f64::NEG_INFINITY;
    for r in rects {
        min_x = min_x.min(r.x);
        min_y = min_y.min(r.y);
        max_x = max_x.max(r.right());
        max_y = max_y.max(r.bottom());
    }
    if !min_x.is_finite() {
        return Rect::new(ORIGIN_X, ORIGIN_Y, DEFAULT_FRAME_W, DEFAULT_FRAME_H);
    }
    Rect::new(round1(min_x), round1(min_y), round1(max_x - min_x), round1(max_y - min_y))
}

fn compute_grid_rects(origin_x: f64, origin_y: f64, sizes: [(f64, f64); 4]) -> [Rect; 4] {
    let row1_h = sizes[0].1.max(sizes[1].1);
    let row2_h = sizes[2].1.max(sizes[3].1);
    let row1_w = sizes[0].0 + FRAME_GAP + sizes[1].0;
    let row2_w = sizes[2].0 + FRAME_GAP + sizes[3].0;
    let grid_w = row1_w.max(row2_w);

    let r0 = Rect::new(round1(origin_x), round1(origin_y), round1(sizes[0].0), round1(row1_h));
    let r1 = Rect::new(
        round1(origin_x + sizes[0].0 + FRAME_GAP),
        round1(origin_y),
        round1((grid_w - sizes[0].0 - FRAME_GAP).max(sizes[1].0)),
        round1(row1_h),
    );
    let row2_y = round1(origin_y + row1_h + FRAME_GAP);
    let r2 = Rect::new(round1(origin_x), row2_y, round1(sizes[2].0), round1(row2_h));
    let r3 = Rect::new(
        round1(origin_x + sizes[2].0 + FRAME_GAP),
        row2_y,
        round1((grid_w - sizes[2].0 - FRAME_GAP).max(sizes[3].0)),
        round1(row2_h),
    );
    [r0, r1, r2, r3]
}

fn route_sticky_zone(template: WhiteboardMeetingTemplateId, category: CanvasStickyCategory) -> usize {
    let idx = match category {
        CanvasStickyCategory::Topic => 0,
        CanvasStickyCategory::Decision => 1,
        CanvasStickyCategory::Risk => 2,
        CanvasStickyCategory::Todo => 3,
    };
    meeting_template_spec(template).sticky_zones[idx]
}

fn route_flowchart_zone(_template: WhiteboardMeetingTemplateId) -> usize {
    1
}

fn route_image_zone(template: WhiteboardMeetingTemplateId) -> usize {
    meeting_template_spec(template).image_zone
}

enum OrganizeBlock {
    /// Connected flowchart component preserving relative node positions.
    Cluster { members: Vec<(String, Rect)>, bbox_w: f64, bbox_h: f64 },
    /// Individual sticky, image, or standalone card.
    Single { id: String, w: f64, h: f64 },
}

/// Applies a curated 4-zone meeting template (`apply`) or reorganizes an existing
/// freeform whiteboard into the template's 4 semantic zones (`organize`).
pub fn apply_meeting_template(doc: &mut CanvasDocument, req: &NoteCanvasApplyTemplateRequest) -> Result<AppliedTemplate, String> {
    let template = req.template;
    let mode = req.mode.unwrap_or_default();
    let zones = template_zones(template);
    let frame_ids: Vec<String> = zones.iter().map(|z| template_frame_id(template, z.slot)).collect();

    match mode {
        WhiteboardTemplateMode::Apply => apply_template_fresh(doc, template, zones, &frame_ids),
        WhiteboardTemplateMode::Organize => organize_board_into_template(doc, template, zones, &frame_ids),
    }
}

fn apply_template_fresh(
    doc: &mut CanvasDocument,
    template: WhiteboardMeetingTemplateId,
    zones: &[TemplateZoneSpec; 4],
    frame_ids: &[String],
) -> Result<AppliedTemplate, String> {
    let frame_id_set: HashSet<&str> = frame_ids.iter().map(String::as_str).collect();
    let existing_template_rects: Vec<Rect> = frame_ids.iter().filter_map(|id| doc.element_rect(id)).collect();
    if existing_template_rects.len() == 4 {
        return Ok(AppliedTemplate {
            template,
            mode: WhiteboardTemplateMode::Apply,
            frame_ids: frame_ids.to_vec(),
            created_ids: Vec::new(),
            moved_ids: Vec::new(),
            bounds: union_rects(&existing_template_rects),
            changed: Vec::new(),
        });
    }

    // Place below any existing non-template top-level elements so we never overlap them.
    let other_rects: Vec<Rect> = doc
        .top_level_rects()
        .into_iter()
        .filter(|(id, _, _)| !frame_id_set.contains(id.as_str()))
        .map(|(_, _, r)| r)
        .collect();
    let start_y = if other_rects.is_empty() {
        ORIGIN_Y
    } else {
        let max_bottom = other_rects.iter().map(|r| r.bottom()).fold(ORIGIN_Y, f64::max);
        round1(max_bottom + FRAME_GAP)
    };

    let sizes = [
        (zones[0].base_w, zones[0].base_h),
        (zones[1].base_w, zones[1].base_h),
        (zones[2].base_w, zones[2].base_h),
        (zones[3].base_w, zones[3].base_h),
    ];
    let rects = compute_grid_rects(ORIGIN_X, start_y, sizes);

    let mut created_ids = Vec::new();
    let mut changed = Vec::new();

    for (idx, spec) in zones.iter().enumerate() {
        let fid = &frame_ids[idx];
        let frect = if let Some(existing) = doc.element_rect(fid) {
            existing
        } else {
            let val = build_frame_value(fid, spec.title, spec.fill, rects[idx]);
            doc.elements.insert(fid.clone(), val.clone());
            created_ids.push(fid.clone());
            changed.push((fid.clone(), val));
            rects[idx]
        };

        let starter_id = template_starter_id(template, spec.slot);
        if !doc.elements.contains_key(&starter_id) && doc.child_rects(fid).is_empty() {
            let sticky_rect = Rect::new(
                round1(frect.x + FRAME_PAD),
                round1(frect.y + FRAME_HEADER_H + FRAME_PAD),
                DEFAULT_STICKY_W,
                DEFAULT_STICKY_H,
            );
            let sticky_val = build_sticky_value(
                &starter_id,
                Some(fid),
                spec.starter_category,
                spec.starter_title,
                Some(spec.starter_body),
                sticky_rect,
            );
            doc.elements.insert(starter_id.clone(), sticky_val.clone());
            created_ids.push(starter_id.clone());
            changed.push((starter_id, sticky_val));
        }
    }

    Ok(AppliedTemplate {
        template,
        mode: WhiteboardTemplateMode::Apply,
        frame_ids: frame_ids.to_vec(),
        created_ids,
        moved_ids: Vec::new(),
        bounds: union_rects(&rects),
        changed,
    })
}

fn organize_board_into_template(
    doc: &mut CanvasDocument,
    template: WhiteboardMeetingTemplateId,
    zones: &[TemplateZoneSpec; 4],
    frame_ids: &[String],
) -> Result<AppliedTemplate, String> {
    let frame_id_set: HashSet<&str> = frame_ids.iter().map(String::as_str).collect();

    // 1. Collect arrows & build undirected adjacency for flowchart connected components.
    let mut arrows: Vec<(String, String, String)> = Vec::new();
    let mut adj: HashMap<String, Vec<String>> = HashMap::new();
    let mut arrow_endpoints: HashSet<String> = HashSet::new();

    for (id, val) in &doc.elements {
        let Some(obj) = val.as_object() else { continue };
        if matches!(str_field(obj, "type"), "arrow" | "edge") {
            let from_id = arrow_endpoint(obj, "from").to_owned();
            let to_id = arrow_endpoint(obj, "to").to_owned();
            if !from_id.is_empty() && !to_id.is_empty() && doc.elements.contains_key(&from_id) && doc.elements.contains_key(&to_id) {
                adj.entry(from_id.clone()).or_default().push(to_id.clone());
                adj.entry(to_id.clone()).or_default().push(from_id.clone());
                arrow_endpoints.insert(from_id.clone());
                arrow_endpoints.insert(to_id.clone());
            }
            arrows.push((id.clone(), from_id, to_id));
        }
    }

    // 2. Partition all non-container, non-arrow elements into semantic zones.
    let mut zone_blocks: [Vec<OrganizeBlock>; 4] = [Vec::new(), Vec::new(), Vec::new(), Vec::new()];
    let mut visited_cluster: HashSet<String> = HashSet::new();
    let mut old_containers: Vec<String> = Vec::new();

    let all_ids: Vec<String> = doc.elements.keys().cloned().collect();

    // First pass: extract connected flowchart components so relative geometry stays intact.
    for id in &all_ids {
        if !arrow_endpoints.contains(id) || visited_cluster.contains(id) {
            continue;
        }
        let mut comp_ids = Vec::new();
        let mut q = VecDeque::new();
        visited_cluster.insert(id.clone());
        q.push_back(id.clone());
        while let Some(u) = q.pop_front() {
            comp_ids.push(u.clone());
            if let Some(nbrs) = adj.get(&u) {
                for v in nbrs {
                    if visited_cluster.insert(v.clone()) {
                        q.push_back(v.clone());
                    }
                }
            }
        }
        comp_ids.sort();
        let mut members = Vec::new();
        let mut min_x = f64::INFINITY;
        let mut min_y = f64::INFINITY;
        let mut max_x = f64::NEG_INFINITY;
        let mut max_y = f64::NEG_INFINITY;
        for cid in comp_ids {
            if let Some(r) = doc.element_rect(&cid) {
                min_x = min_x.min(r.x);
                min_y = min_y.min(r.y);
                max_x = max_x.max(r.right());
                max_y = max_y.max(r.bottom());
                members.push((cid, r));
            }
        }
        if !members.is_empty() && min_x.is_finite() {
            let normalized: Vec<(String, Rect)> = members
                .into_iter()
                .map(|(cid, r)| (cid, Rect::new(round1(r.x - min_x), round1(r.y - min_y), r.w, r.h)))
                .collect();
            zone_blocks[route_flowchart_zone(template)].push(OrganizeBlock::Cluster {
                members: normalized,
                bbox_w: round1(max_x - min_x),
                bbox_h: round1(max_y - min_y),
            });
        }
    }

    // Second pass: classify remaining elements (stickies, images, standalone shapes).
    let mut title_banners: Vec<(String, Rect)> = Vec::new();
    for id in &all_ids {
        if visited_cluster.contains(id) {
            continue;
        }
        let Some(val) = doc.elements.get(id) else { continue };
        let Some(obj) = val.as_object() else { continue };
        let el_type = obj.get("type").and_then(Value::as_str).unwrap_or("");
        if matches!(el_type, "arrow" | "edge") {
            continue;
        }
        if matches!(el_type, "container" | "frame" | "group") {
            if !frame_id_set.contains(id.as_str()) {
                old_containers.push(id.clone());
            }
            continue;
        }
        let Some(r) = value_rect(val) else { continue };
        if el_type == "text" && obj.get("variant").and_then(Value::as_str) == Some("title") {
            title_banners.push((id.clone(), r));
            continue;
        }
        let shape = obj.get("shape").and_then(Value::as_str).unwrap_or("");
        let target_zone = if el_type == "image" {
            route_image_zone(template)
        } else if el_type == "shape" && (shape == "sticky" || obj.get("category").is_some()) {
            route_sticky_zone(template, infer_sticky_category(obj))
        } else {
            route_flowchart_zone(template)
        };
        zone_blocks[target_zone].push(OrganizeBlock::Single {
            id: id.clone(),
            w: r.w,
            h: r.h,
        });
    }

    // 3. Pack each zone's blocks into relative frame coordinates with zero overlap.
    let mut zone_placements: [Vec<(String, f64, f64)>; 4] = [Vec::new(), Vec::new(), Vec::new(), Vec::new()];
    let mut zone_sizes: [(f64, f64); 4] = [(0.0, 0.0); 4];

    for z in 0..4 {
        let base_w = zones[z].base_w;
        let base_h = zones[z].base_h;
        let max_inner_w = (base_w - FRAME_PAD * 2.0).max(DEFAULT_STICKY_W);

        let mut cursor_x = FRAME_PAD;
        let mut cursor_y = FRAME_HEADER_H + FRAME_PAD;
        let mut row_h = 0.0_f64;
        let mut max_right = base_w - FRAME_PAD;
        let mut max_bottom = base_h - FRAME_PAD;

        for block in &zone_blocks[z] {
            match block {
                OrganizeBlock::Cluster { members, bbox_w, bbox_h } => {
                    if cursor_x > FRAME_PAD + 0.5 {
                        cursor_x = FRAME_PAD;
                        cursor_y = round1(cursor_y + row_h + ITEM_GAP);
                    }
                    for (mid, rel_r) in members {
                        let px = round1(cursor_x + rel_r.x);
                        let py = round1(cursor_y + rel_r.y);
                        zone_placements[z].push((mid.clone(), px, py));
                    }
                    max_right = max_right.max(cursor_x + *bbox_w);
                    max_bottom = max_bottom.max(cursor_y + *bbox_h);
                    cursor_y = round1(cursor_y + *bbox_h + FLOW_ROW_GAP);
                    cursor_x = FRAME_PAD;
                    row_h = 0.0;
                }
                OrganizeBlock::Single { id, w, h } => {
                    if cursor_x > FRAME_PAD + 0.5 && (cursor_x - FRAME_PAD) + *w > max_inner_w + 1.0 {
                        cursor_x = FRAME_PAD;
                        cursor_y = round1(cursor_y + row_h + ITEM_GAP);
                        row_h = 0.0;
                    }
                    zone_placements[z].push((id.clone(), round1(cursor_x), round1(cursor_y)));
                    max_right = max_right.max(cursor_x + *w);
                    max_bottom = max_bottom.max(cursor_y + *h);
                    cursor_x = round1(cursor_x + *w + ITEM_GAP);
                    row_h = row_h.max(*h);
                }
            }
        }

        let need_w = round1((max_right + FRAME_PAD).max(base_w));
        let need_h = round1((max_bottom + FRAME_PAD).max(base_h));
        zone_sizes[z] = (need_w, need_h);
    }

    // 4. Compute aligned non-overlapping 2×2 grid for the 4 template frames (below any top title banner).
    let mut grid_origin_y = ORIGIN_Y;
    let mut created_ids = Vec::new();
    let mut moved_ids = Vec::new();
    let mut changed = Vec::new();
    let mut node_new_frame: HashMap<String, String> = HashMap::new();

    if !title_banners.is_empty() {
        let mut banner_y = 24.0;
        for (bid, brect) in &title_banners {
            if let Some(val) = doc.elements.get_mut(bid)
                && let Some(obj) = val.as_object_mut()
            {
                obj.insert("x".to_owned(), json!(ORIGIN_X));
                obj.insert("y".to_owned(), json!(round1(banner_y)));
                obj.remove("parentId");
                changed.push((bid.clone(), val.clone()));
                moved_ids.push(bid.clone());
            }
            banner_y = round1(banner_y + brect.h + 20.0);
        }
        grid_origin_y = grid_origin_y.max(round1(banner_y + 12.0));
    }

    let frame_rects = compute_grid_rects(ORIGIN_X, grid_origin_y, zone_sizes);

    for (z, spec) in zones.iter().enumerate() {
        let fid = &frame_ids[z];
        let existed = doc.elements.contains_key(fid);
        let val = build_frame_value(fid, spec.title, spec.fill, frame_rects[z]);
        doc.elements.insert(fid.clone(), val.clone());
        if !existed {
            created_ids.push(fid.clone());
        }
        changed.push((fid.clone(), val));
    }

    for (z, placements) in zone_placements.iter().enumerate() {
        let fid = &frame_ids[z];
        let frect = frame_rects[z];
        for (el_id, rel_x, rel_y) in placements {
            if let Some(val) = doc.elements.get_mut(el_id)
                && let Some(obj) = val.as_object_mut()
            {
                let nx = round1(frect.x + *rel_x);
                let ny = round1(frect.y + *rel_y);
                obj.insert("x".to_owned(), json!(nx));
                obj.insert("y".to_owned(), json!(ny));
                obj.insert("parentId".to_owned(), json!(fid));
                changed.push((el_id.clone(), val.clone()));
                moved_ids.push(el_id.clone());
                node_new_frame.insert(el_id.clone(), fid.clone());
            }
        }
    }

    // 5. Update bound arrows' parentId to match their source node's new frame (preserving bindings).
    for (arrow_id, from_id, _to_id) in arrows {
        if let Some(target_fid) = node_new_frame.get(&from_id)
            && let Some(val) = doc.elements.get_mut(&arrow_id)
            && let Some(obj) = val.as_object_mut()
        {
            obj.insert("parentId".to_owned(), json!(target_fid));
            changed.push((arrow_id.clone(), val.clone()));
            moved_ids.push(arrow_id);
        }
    }

    // 6. Remove emptied legacy non-template containers so they never ghost-overlap the organized grid.
    for old_id in old_containers {
        if doc.elements.remove(&old_id).is_some() {
            changed.push((old_id, Value::Null));
        }
    }

    Ok(AppliedTemplate {
        template,
        mode: WhiteboardTemplateMode::Organize,
        frame_ids: frame_ids.to_vec(),
        created_ids,
        moved_ids,
        bounds: union_rects(&frame_rects),
        changed,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::collab::CommitMeta;
    use vibevalley_protocol::CanvasFlowEdgeInput;

    fn frame_req(id: &str, title: &str, frame_id: Option<&str>, size: Option<(f64, f64)>) -> NoteCanvasAllocateFrameRequest {
        NoteCanvasAllocateFrameRequest {
            id: id.into(),
            title: title.into(),
            frame_id: frame_id.map(Into::into),
            width: size.map(|(w, _)| JsNumber(w)),
            height: size.map(|(_, h)| JsNumber(h)),
            fill: None,
            placement: None,
            near_element_id: None,
            agent: None,
            origin: None,
            summary: None,
        }
    }

    fn flow_node(id: &str, title: &str) -> CanvasFlowNodeInput {
        CanvasFlowNodeInput {
            id: id.into(),
            title: title.into(),
            body: None,
            badge: None,
            shape: None,
            fill: None,
            w: None,
            h: None,
        }
    }

    fn flow_edge(id: Option<&str>, from: &str, to: &str, label: Option<&str>) -> CanvasFlowEdgeInput {
        CanvasFlowEdgeInput {
            id: id.map(Into::into),
            from: from.into(),
            to: to.into(),
            label: label.map(Into::into),
            style: None,
            curve: None,
        }
    }

    fn sticky_req(
        id: &str,
        category: CanvasStickyCategory,
        title: &str,
        body: Option<&str>,
        sticky_id: Option<&str>,
        frame_id: Option<&str>,
    ) -> NoteCanvasAddStickyRequest {
        NoteCanvasAddStickyRequest {
            id: id.into(),
            category,
            title: title.into(),
            body: body.map(Into::into),
            sticky_id: sticky_id.map(Into::into),
            frame_id: frame_id.map(Into::into),
            near_element_id: None,
            x: None,
            y: None,
            w: None,
            h: None,
            agent: None,
            origin: None,
            summary: None,
        }
    }

    fn pin_req(id: &str, uri: &str, alt: Option<&str>, element_id: Option<&str>, near: Option<&str>) -> NoteCanvasPinImageRequest {
        NoteCanvasPinImageRequest {
            id: id.into(),
            uri: uri.into(),
            attachment_id: None,
            alt: alt.map(Into::into),
            element_id: element_id.map(Into::into),
            frame_id: None,
            near_element_id: near.map(Into::into),
            x: None,
            y: None,
            w: None,
            h: None,
            agent: None,
            origin: None,
            summary: None,
        }
    }

    fn flow_req(id: &str, frame_id: Option<&str>, nodes: Vec<CanvasFlowNodeInput>, edges: Vec<CanvasFlowEdgeInput>) -> NoteCanvasDrawFlowchartRequest {
        NoteCanvasDrawFlowchartRequest {
            id: id.into(),
            frame_id: frame_id.map(Into::into),
            frame_title: None,
            frame_fill: None,
            direction: Some(CanvasFlowDirection::Lr),
            nodes,
            edges,
            agent: None,
            origin: None,
            summary: None,
        }
    }

    fn tpl_req(id: &str, template: WhiteboardMeetingTemplateId, mode: WhiteboardTemplateMode) -> NoteCanvasApplyTemplateRequest {
        NoteCanvasApplyTemplateRequest {
            id: id.into(),
            template,
            mode: Some(mode),
            agent: None,
            origin: None,
            summary: None,
        }
    }

    #[test]
    fn concurrent_frame_allocations_never_overlap() {
        let mut doc = CanvasDocument::default();
        let mut rects = Vec::new();
        for i in 0..8 {
            let mut req = frame_req("note_1", &format!("Agent Frame {i}"), Some(&format!("frm_{i}")), Some((720.0, 400.0)));
            req.placement = Some(CanvasFramePlacement::Auto);
            let alloc = allocate_frame(&mut doc, &req, "fallback").expect("alloc");
            assert_eq!(alloc.frame_id, format!("frm_{i}"));
            assert_eq!(alloc.changed.len(), 1);
            for prev in &rects {
                assert!(
                    !alloc.bounds.intersects_with_margin(*prev, 0.0),
                    "frame {i} ({:?}) overlapped with existing ({prev:?})",
                    alloc.bounds
                );
            }
            rects.push(alloc.bounds);
        }
        // Idempotent re-allocation returns exact same bounds without mutating.
        let again = allocate_frame(&mut doc, &frame_req("note_1", "Agent Frame 0", Some("frm_0"), None), "unused").expect("idempotent");
        assert_eq!(again.bounds, rects[0]);
        assert!(again.changed.is_empty());
    }

    #[test]
    fn flowchart_auto_layout_places_nodes_inside_frame_with_bound_edges() {
        let mut doc = CanvasDocument::default();
        let mut req = flow_req(
            "note_1",
            None,
            vec![
                CanvasFlowNodeInput {
                    body: Some("macOS / Mobile".into()),
                    badge: Some("Edge".into()),
                    shape: Some("pill".into()),
                    fill: Some("leaf".into()),
                    ..flow_node("client", "Client")
                },
                CanvasFlowNodeInput {
                    body: Some("Rate Limit + Auth".into()),
                    shape: Some("card".into()),
                    fill: Some("water".into()),
                    ..flow_node("gw", "API Gateway")
                },
                CanvasFlowNodeInput {
                    shape: Some("cylinder".into()),
                    fill: Some("lavender".into()),
                    ..flow_node("db", "SQLite / PG")
                },
            ],
            vec![
                flow_edge(None, "client", "gw", Some("HTTPS")),
                CanvasFlowEdgeInput {
                    style: Some("dashed".into()),
                    ..flow_edge(None, "gw", "db", Some("SQL"))
                },
            ],
        );
        req.frame_title = Some("Gateway Architecture".into());
        req.frame_fill = Some("water".into());
        let flow = draw_flowchart(&mut doc, &req, "frm_flow").expect("flowchart");
        assert_eq!(flow.frame_id.as_deref(), Some("frm_flow"));
        assert_eq!(flow.created_ids.len(), 6); // 1 frame + 3 nodes + 2 edges

        let r_client = doc.element_rect("client").expect("client rect");
        let r_gw = doc.element_rect("gw").expect("gw rect");
        let r_db = doc.element_rect("db").expect("db rect");
        assert!(r_client.right() < r_gw.x, "LR ordering: client before gw");
        assert!(r_gw.right() < r_db.x, "LR ordering: gw before db");
        assert!(r_client.x >= flow.bounds.x && r_db.right() <= flow.bounds.right());
        assert!(r_client.y >= flow.bounds.y + FRAME_HEADER_H);
    }

    #[test]
    fn stickies_and_images_pack_without_overlap_and_merge_across_loro_crdt() {
        let base_doc = CollabDoc::with_peer_id(1).unwrap();
        let mut board = CanvasDocument::default();
        let alloc_a = allocate_frame(&mut board, &frame_req("n1", "Agent A", Some("frm_a"), Some((560.0, 320.0))), "frm_a").unwrap();
        let frm_a = alloc_a.frame_id;
        sync_canvas_patches_into_doc(&base_doc, &board, &alloc_a.changed).unwrap();
        base_doc.commit(&CommitMeta::user("user", None, 1)).unwrap();

        let snap = base_doc.export_snapshot().unwrap();
        let peer_a = CollabDoc::from_snapshot_with_peer(&snap, 10).unwrap();
        let peer_b = CollabDoc::from_snapshot_with_peer(&snap, 20).unwrap();

        // Peer A adds 2 categorized stickies inside frm_a.
        let mut board_a = project_canvas_from_snapshot(&peer_a.project_snapshot()).unwrap();
        let m1 = add_sticky(
            &mut board_a,
            &sticky_req(
                "n1",
                CanvasStickyCategory::Risk,
                "Token replay risk",
                Some("Add KeyLock"),
                Some("stk_1"),
                Some(&frm_a),
            ),
            "stk_1",
        )
        .unwrap();
        let m2 = add_sticky(
            &mut board_a,
            &sticky_req("n1", CanvasStickyCategory::Decision, "Use Loro CRDT", None, Some("stk_2"), Some(&frm_a)),
            "stk_2",
        )
        .unwrap();
        assert!(!m1.bounds.intersects_with_margin(m2.bounds, 0.0));
        sync_canvas_patches_into_doc(&peer_a, &board_a, &m1.changed).unwrap();
        sync_canvas_patches_into_doc(&peer_a, &board_a, &m2.changed).unwrap();
        peer_a.commit(&CommitMeta::user("agent:a", None, 2)).unwrap();

        // Peer B concurrently pins an image card in a separate area.
        let mut board_b = project_canvas_from_snapshot(&peer_b.project_snapshot()).unwrap();
        let m_img = pin_image(
            &mut board_b,
            &pin_req("n1", "asset/arch-mockup.png", Some("Architecture Mockup"), Some("img_1"), Some("frm_a")),
            "img_1",
        )
        .unwrap();
        sync_canvas_patches_into_doc(&peer_b, &board_b, &m_img.changed).unwrap();
        peer_b.commit(&CommitMeta::user("agent:b", None, 3)).unwrap();

        // Cross-import CRDT updates between Peer A and Peer B.
        let upd_a = peer_a.export_snapshot().unwrap();
        let upd_b = peer_b.export_snapshot().unwrap();
        peer_a.import_bytes(&upd_b).unwrap();
        peer_b.import_bytes(&upd_a).unwrap();

        let (s1, s2, img_id) = (&m1.created_ids[0], &m2.created_ids[0], &m_img.created_ids[0]);
        let merged_a = project_canvas_from_snapshot(&peer_a.project_snapshot()).unwrap();
        let merged_b = project_canvas_from_snapshot(&peer_b.project_snapshot()).unwrap();
        assert_eq!(merged_a.elements, merged_b.elements);
        assert!(merged_a.elements.contains_key(s1));
        assert!(merged_a.elements.contains_key(s2));
        assert!(merged_a.elements.contains_key(img_id));
        assert_eq!(merged_a.elements[s1]["fill"], "berry");
        assert_eq!(merged_a.elements[s1]["badge"], "风险");
        assert_eq!(merged_a.elements[s2]["fill"], "leaf");
        assert_eq!(merged_a.elements[s2]["badge"], "结论");
        assert_eq!(merged_a.elements[img_id]["type"], "image");
    }

    #[test]
    fn expanding_frame_pushes_adjacent_sibling_frame_right_without_overlap() {
        let mut doc = CanvasDocument::default();
        let f1 = allocate_frame(&mut doc, &frame_req("n1", "Frame 1", Some("frm_1"), Some((480.0, 320.0))), "frm_1").unwrap();
        let f2 = allocate_frame(&mut doc, &frame_req("n1", "Frame 2", Some("frm_2"), Some((480.0, 320.0))), "frm_2").unwrap();
        assert!(f2.bounds.x >= f1.bounds.right() + FRAME_GAP - 0.5);

        // Draw a 3-node LR flowchart into frm_1 (~892px wide), forcing frm_1 to expand past frm_2's original x.
        draw_flowchart(
            &mut doc,
            &flow_req(
                "n1",
                Some("frm_1"),
                vec![flow_node("a", "A"), flow_node("b", "B"), flow_node("c", "C")],
                vec![flow_edge(None, "a", "b", None), flow_edge(None, "b", "c", None)],
            ),
            "unused",
        )
        .unwrap();

        let r1 = doc.element_rect("frm_1").unwrap();
        let r2 = doc.element_rect("frm_2").unwrap();
        assert!(!r1.intersects_with_margin(r2, FRAME_GAP - 1.0), "r1={r1:?} must not overlap r2={r2:?}");
        assert!(r2.x >= r1.right() + FRAME_GAP - 0.5);
    }

    #[test]
    fn summarize_canvas_renders_meeting_minutes_dedupes_todos_and_formats_voice_snapshot() {
        let mut doc = CanvasDocument::default();
        let f1 = allocate_frame(&mut doc, &frame_req("wb1", "Architecture", Some("frm_arch"), Some((720.0, 400.0))), "frm_arch").unwrap();

        draw_flowchart(
            &mut doc,
            &flow_req(
                "wb1",
                Some(&f1.frame_id),
                vec![flow_node("n1", "Voice Hub"), flow_node("n2", "CRDT Board")],
                vec![flow_edge(None, "n1", "n2", Some("sync"))],
            ),
            "unused",
        )
        .unwrap();

        for (cat, title, body) in [
            (CanvasStickyCategory::Topic, "Full-duplex latency", Some("Keep fast tools < 50ms")),
            (CanvasStickyCategory::Decision, "Use LoroMap per element", None),
            (CanvasStickyCategory::Risk, "Audio barge-in jitter", Some("Flush playback immediately")),
            (CanvasStickyCategory::Todo, "- [ ] Ship Phase 3 wrap-up", Some("Create minutes Doc + issues")),
            (CanvasStickyCategory::Todo, "TODO: ship phase 3 wrap-up", None),
            (CanvasStickyCategory::Todo, "待办：Add VDP screenshot test", None),
        ] {
            let stk_id = format!("stk_{}", doc.elements.len());
            add_sticky(&mut doc, &sticky_req("wb1", cat, title, body, None, Some(&f1.frame_id)), &stk_id).unwrap();
        }

        pin_image(
            &mut doc,
            &pin_req("wb1", "asset/diagram.png", Some("System Diagram"), Some("img_1"), None),
            "img_1",
        )
        .unwrap();

        let summary = summarize_canvas(&doc);
        assert_eq!(summary.frames.len(), 1);
        assert_eq!(summary.topics.len(), 1);
        assert_eq!(summary.decisions.len(), 1);
        assert_eq!(summary.risks.len(), 1);
        assert_eq!(summary.todos.len(), 3);
        assert_eq!(summary.flow_edges.len(), 1);
        assert_eq!(summary.images.len(), 1);

        let todos = extract_deduped_todo_items(&summary, "Sprint Review", "wb1");
        assert_eq!(todos.len(), 2);
        assert_eq!(todos[0].0, "Ship Phase 3 wrap-up");
        assert!(todos[0].1.contains("[[note:wb1]]"));
        assert_eq!(todos[1].0, "Add VDP screenshot test");

        let md = render_meeting_minutes_markdown("Sprint Review", "wb1", &summary);
        assert!(md.contains("# Sprint Review · Meeting Minutes"));
        assert!(md.contains("## Decisions"));
        assert!(md.contains("## Risks"));
        assert!(md.contains("- [ ] **Ship Phase 3 wrap-up**"));
        assert!(md.contains("Voice Hub --(sync)--> CRDT Board"));
        assert!(md.contains("System Diagram"));

        let snap = format_canvas_snapshot_for_voice("Sprint Review", "wb1", &doc, &["n1".into()]);
        assert_eq!(snap["noteId"], "wb1");
        assert_eq!(snap["frames"].as_array().unwrap().len(), 1);
        assert_eq!(snap["stickies"]["todo"].as_array().unwrap().len(), 3);
        assert_eq!(snap["selected"][0]["id"], "n1");
        assert_eq!(snap["selected"][0]["title"], "Voice Hub");
    }

    fn assert_zero_overlap(rects: &[Rect], label: &str) {
        for i in 0..rects.len() {
            for j in (i + 1)..rects.len() {
                assert!(
                    !rects[i].intersects_with_margin(rects[j], 0.0),
                    "{label}: rect[{i}] ({:?}) overlapped rect[{j}] ({:?})",
                    rects[i],
                    rects[j]
                );
            }
        }
    }

    #[test]
    fn all_four_meeting_templates_apply_cleanly_without_overlap_and_are_idempotent() {
        for template in [
            WhiteboardMeetingTemplateId::Architecture,
            WhiteboardMeetingTemplateId::Kickoff,
            WhiteboardMeetingTemplateId::Brainstorm,
            WhiteboardMeetingTemplateId::Retro,
        ] {
            let mut doc = CanvasDocument::default();
            let req = tpl_req("wb_tpl", template, WhiteboardTemplateMode::Apply);
            let res = apply_meeting_template(&mut doc, &req).expect("apply template");
            assert_eq!(res.frame_ids.len(), 4);
            assert_eq!(res.created_ids.len(), 8); // 4 frames + 4 starter guide stickies
            assert!(res.moved_ids.is_empty());

            let frame_rects: Vec<Rect> = res.frame_ids.iter().map(|id| doc.element_rect(id).expect("frame rect")).collect();
            assert_zero_overlap(&frame_rects, template.as_str());

            for (idx, fid) in res.frame_ids.iter().enumerate() {
                let children = doc.child_rects(fid);
                assert_eq!(children.len(), 1, "zone {idx} of {} should have 1 starter sticky", template.as_str());
                let frect = frame_rects[idx];
                assert!(children[0].x >= frect.x && children[0].right() <= frect.right());
                assert!(children[0].y >= frect.y + FRAME_HEADER_H && children[0].bottom() <= frect.bottom());
            }

            // Re-applying the same template is idempotent.
            let again = apply_meeting_template(&mut doc, &req).expect("idempotent re-apply");
            assert!(again.created_ids.is_empty());
            assert!(again.changed.is_empty());
        }
    }

    #[test]
    fn organize_mode_routes_stickies_images_and_flowcharts_into_semantic_zones_preserving_bound_arrows() {
        for template in [
            WhiteboardMeetingTemplateId::Architecture,
            WhiteboardMeetingTemplateId::Kickoff,
            WhiteboardMeetingTemplateId::Brainstorm,
            WhiteboardMeetingTemplateId::Retro,
        ] {
            let mut doc = CanvasDocument::default();

            // Seed a messy freeform board: ad-hoc frame, 3-node flowchart with 2 bound arrows,
            // 4 scattered stickies (one per category), and 1 pinned image.
            let mut freq = flow_req(
                "wb_org",
                Some("legacy_frm"),
                vec![flow_node("fn_a", "Client"), flow_node("fn_b", "Auth"), flow_node("fn_c", "Queue")],
                vec![
                    flow_edge(Some("e_ab"), "fn_a", "fn_b", Some("JWT")),
                    flow_edge(Some("e_bc"), "fn_b", "fn_c", Some("Enqueue")),
                ],
            );
            freq.frame_title = Some("Ad-hoc Scratch".into());
            let flow = draw_flowchart(&mut doc, &freq, "legacy_frm").unwrap();
            assert_eq!(flow.frame_id.as_deref(), Some("legacy_frm"));
            let orig_ab_dx = doc.element_rect("fn_b").unwrap().x - doc.element_rect("fn_a").unwrap().x;
            let orig_bc_dx = doc.element_rect("fn_c").unwrap().x - doc.element_rect("fn_b").unwrap().x;

            for (sid, cat, title) in [
                ("stk_topic", CanvasStickyCategory::Topic, "Define p99 SLA"),
                ("stk_dec", CanvasStickyCategory::Decision, "Adopt Loro CRDT"),
                ("stk_risk", CanvasStickyCategory::Risk, "Token replay window"),
                ("stk_todo", CanvasStickyCategory::Todo, "Ship refresh mutex"),
            ] {
                let mut sreq = sticky_req("wb_org", cat, title, None, Some(sid), None);
                sreq.x = Some(JsNumber(90.0));
                sreq.y = Some(JsNumber(90.0));
                add_sticky(&mut doc, &sreq, sid).unwrap();
            }

            let mut preq = pin_req("wb_org", "asset/wireframe.png", Some("Wireframe"), Some("img_wire"), None);
            preq.x = Some(JsNumber(100.0));
            preq.y = Some(JsNumber(100.0));
            pin_image(&mut doc, &preq, "img_wire").unwrap();

            let res = apply_meeting_template(&mut doc, &tpl_req("wb_org", template, WhiteboardTemplateMode::Organize)).expect("organize board");

            assert_eq!(res.frame_ids.len(), 4);
            assert!(!doc.elements.contains_key("legacy_frm"), "legacy emptied frame should be cleaned up");

            // 1. All 4 template frames must have zero overlap.
            let frame_rects: Vec<Rect> = res.frame_ids.iter().map(|id| doc.element_rect(id).unwrap()).collect();
            assert_zero_overlap(&frame_rects, &format!("organize-frames-{}", template.as_str()));

            // 2. Every child inside each frame must have zero overlap and stay within its frame bounds.
            for (z, fid) in res.frame_ids.iter().enumerate() {
                let children = doc.child_rects(fid);
                assert_zero_overlap(&children, &format!("organize-children-{}-z{z}", template.as_str()));
                let fr = frame_rects[z];
                for c in children {
                    assert!(c.x >= fr.x && c.right() <= fr.right() + 0.5);
                    assert!(c.y >= fr.y + FRAME_HEADER_H && c.bottom() <= fr.bottom() + 0.5);
                }
            }

            // 3. Flowchart cluster keeps relative spacing & bound arrows keep their endpoints + updated parentId.
            let flow_frame = &res.frame_ids[route_flowchart_zone(template)];
            assert_eq!(doc.elements["fn_a"]["parentId"], *flow_frame);
            assert_eq!(doc.elements["fn_b"]["parentId"], *flow_frame);
            assert_eq!(doc.elements["fn_c"]["parentId"], *flow_frame);
            assert_eq!(doc.elements["e_ab"]["parentId"], *flow_frame);
            assert_eq!(doc.elements["e_ab"]["from"]["id"], "fn_a");
            assert_eq!(doc.elements["e_ab"]["to"]["id"], "fn_b");
            assert_eq!(doc.elements["e_bc"]["parentId"], *flow_frame);
            let new_ab_dx = doc.element_rect("fn_b").unwrap().x - doc.element_rect("fn_a").unwrap().x;
            let new_bc_dx = doc.element_rect("fn_c").unwrap().x - doc.element_rect("fn_b").unwrap().x;
            assert!((new_ab_dx - orig_ab_dx).abs() < 0.2);
            assert!((new_bc_dx - orig_bc_dx).abs() < 0.2);

            // 4. Stickies and image landed in their exact semantic zones.
            for (el_id, cat) in [
                ("stk_topic", CanvasStickyCategory::Topic),
                ("stk_dec", CanvasStickyCategory::Decision),
                ("stk_risk", CanvasStickyCategory::Risk),
                ("stk_todo", CanvasStickyCategory::Todo),
            ] {
                assert_eq!(doc.elements[el_id]["parentId"], res.frame_ids[route_sticky_zone(template, cat)]);
            }
            assert_eq!(doc.elements["img_wire"]["parentId"], res.frame_ids[route_image_zone(template)]);
        }
    }
}
