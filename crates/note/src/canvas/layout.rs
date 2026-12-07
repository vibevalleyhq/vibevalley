//! Anti-overlap frame allocation, layered flowchart auto-layout, categorized
//! sticky notes, and pinned image card placement directly on typed [`BoardDoc`].

use std::collections::{HashMap, VecDeque};

use serde_json::{Value, json};
use v_core::core::fault::{ErrorClass, Reportable};
use vibevalley_protocol::{
    CanvasFlowDirection, CanvasFlowEdgeInput, CanvasFlowNodeInput, CanvasFramePlacement, CanvasRect, CanvasStickyCategory, JsNumber,
    NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest, NoteCanvasDrawFlowchartRequest, NoteCanvasPinImageRequest,
};

/// Domain error for spatial whiteboard layout mutations (`allocate_frame`, `draw_flowchart`, `add_sticky`, `pin_image`).
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum CanvasLayoutError {
    #[error("frame title must not be empty")]
    EmptyFrameTitle,
    #[error("drawFlowchart requires at least one node")]
    EmptyFlowchartNodes,
    #[error("flowchart node at index {index} has an empty id")]
    EmptyFlowchartNodeId { index: usize },
    #[error("duplicate flowchart node id '{id}'")]
    DuplicateFlowchartNodeId { id: String },
    #[error("flowchart edge {index} references unknown 'from' node '{from}'")]
    UnknownFlowchartEdgeFrom { index: usize, from: String },
    #[error("flowchart edge {index} references unknown 'to' node '{to}'")]
    UnknownFlowchartEdgeTo { index: usize, to: String },
    #[error("sticky title must not be empty")]
    EmptyStickyTitle,
    #[error("pinImage requires a non-empty 'uri' or 'attachmentId'")]
    MissingImageSource,
    #[error("target frame '{id}' not found on board")]
    FrameNotFound { id: String },
    #[error("nearElementId '{id}' not found on board")]
    NearElementNotFound { id: String },
}

impl Reportable for CanvasLayoutError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::FrameNotFound { .. } | Self::NearElementNotFound { .. } => ErrorClass::NotFound,
            _ => ErrorClass::InvalidInput,
        }
    }
}

use super::codec::encode_element_value;
use super::codec::wire::{compact_json, parse_arrow_curve, parse_shape_kind, parse_stroke_style};
use super::model::{
    AnchorSide, ArrowEndpoint, ArrowHead, BoardDoc, ElementId, ElementKind, ElementRecord, ExtraFields, Rect2, ShapeKind, StrokeStyle, TextAlign, WbFill,
};

pub(super) const ORIGIN_X: f64 = 48.0;
pub(super) const ORIGIN_Y: f64 = 48.0;
pub(super) const FRAME_GAP: f64 = 64.0;
pub(super) const FRAME_HEADER_H: f64 = 52.0;
pub(super) const FRAME_PAD: f64 = 28.0;
pub(super) const MAX_ROW_WIDTH: f64 = 1800.0;
pub(super) const DEFAULT_FRAME_W: f64 = 760.0;
pub(super) const DEFAULT_FRAME_H: f64 = 420.0;
const DEFAULT_NODE_W: f64 = 228.0;
const DEFAULT_NODE_H: f64 = 104.0;
pub(super) const DEFAULT_STICKY_W: f64 = 220.0;
pub(super) const DEFAULT_STICKY_H: f64 = 112.0;
const DEFAULT_IMAGE_W: f64 = 280.0;
const DEFAULT_IMAGE_H: f64 = 196.0;
const FLOW_COL_GAP: f64 = 76.0;
pub(super) const FLOW_ROW_GAP: f64 = 40.0;
pub(super) const ITEM_GAP: f64 = 24.0;

const FRAME_FILL_CYCLE: [&str; 5] = ["water", "leaf", "sun", "lavender", "peach"];

/// One element JSON patch (`(element_id, element_json)`) produced by a canvas mutation for Loro CRDT sync.
pub type ElementPatch = (String, Value);

/// Result of allocating a non-overlapping Frame on a canvas.
#[derive(Debug, Clone)]
pub struct AllocatedFrame {
    pub frame_id: String,
    pub bounds: Rect2,
    pub changed: Vec<ElementPatch>,
}

/// Result of a canvas mutation (flowchart, sticky note, or pinned image).
#[derive(Debug, Clone)]
pub struct CanvasMutation {
    pub frame_id: Option<String>,
    pub created_ids: Vec<String>,
    pub bounds: Rect2,
    pub changed: Vec<ElementPatch>,
}

pub(super) fn round1(v: f64) -> f64 {
    (v * 10.0).round() / 10.0
}

pub fn rect_to_wire(rect: Rect2) -> CanvasRect {
    CanvasRect {
        x: JsNumber(round1(rect.x)),
        y: JsNumber(round1(rect.y)),
        w: JsNumber(round1(rect.w)),
        h: JsNumber(round1(rect.h)),
    }
}

pub(super) fn trim_non_empty(opt: Option<&str>) -> Option<&str> {
    opt.map(str::trim).filter(|s| !s.is_empty())
}

pub(super) fn element_patch(el: &ElementRecord) -> ElementPatch {
    (el.id.0.clone(), compact_json(encode_element_value(el)))
}

pub(super) fn upsert_and_patch(doc: &mut BoardDoc, el: ElementRecord, changed: &mut Vec<ElementPatch>) {
    changed.push(element_patch(&el));
    doc.upsert_element(el);
}

pub(super) fn sticky_style(category: CanvasStickyCategory) -> (WbFill, &'static str) {
    match category {
        CanvasStickyCategory::Topic => (WbFill::Water, "议题"),
        CanvasStickyCategory::Decision => (WbFill::Leaf, "结论"),
        CanvasStickyCategory::Risk => (WbFill::Berry, "风险"),
        CanvasStickyCategory::Todo => (WbFill::Sun, "待办"),
    }
}

pub(super) fn build_frame_record(id: &str, title: &str, fill: &str, rect: Rect2) -> ElementRecord {
    let mut el = ElementRecord::new(
        id,
        ElementKind::Container {
            x: round1(rect.x),
            y: round1(rect.y),
            w: round1(rect.w),
            h: round1(rect.h),
            title: title.to_owned(),
            fill: WbFill::from_wire(fill),
            stroke: None,
            collapsed: false,
        },
    );
    el.z = 1;
    el
}

pub(super) fn build_sticky_record(
    id: &str,
    parent_id: Option<&str>,
    category: CanvasStickyCategory,
    title: &str,
    body: Option<&str>,
    rect: Rect2,
) -> ElementRecord {
    let (fill, badge) = sticky_style(category);
    let mut extra = ExtraFields::default();
    extra.0.insert("category".to_owned(), json!(category.as_str()));
    let mut el = ElementRecord::new(
        id,
        ElementKind::Shape {
            x: round1(rect.x),
            y: round1(rect.y),
            w: round1(rect.w),
            h: round1(rect.h),
            shape: ShapeKind::Sticky,
            title: title.to_owned(),
            body: trim_non_empty(body).unwrap_or("").to_owned(),
            fill,
            stroke: None,
            stroke_style: StrokeStyle::Solid,
            corner_radius: None,
            sticker: None,
            sticker_svg: None,
            badge: Some(badge.to_owned()),
            align: TextAlign::Center,
        },
    );
    el.z = 10;
    el.parent_id = trim_non_empty(parent_id).map(ElementId::new);
    el.extra = extra;
    el
}

fn scan_non_overlapping(mut cur: Rect2, obstacles: &[Rect2], margin: f64, start_x: f64, max_row_right: f64) -> (Rect2, bool) {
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

fn resolve_non_overlapping(candidate: Rect2, obstacles: &[Rect2], margin: f64, max_row_right: f64) -> Rect2 {
    if !obstacles.iter().any(|o| candidate.intersects_with_margin(*o, margin)) {
        return candidate;
    }
    let (placed, ok) = scan_non_overlapping(candidate, obstacles, margin, ORIGIN_X, max_row_right);
    if ok {
        return placed;
    }
    let max_bottom = obstacles.iter().map(|o| o.bottom()).fold(ORIGIN_Y, f64::max);
    Rect2::new(ORIGIN_X, round1(max_bottom + margin), candidate.w, candidate.h)
}

/// Allocates a guaranteed non-overlapping Frame (`container`) on `doc`.
pub fn allocate_frame(doc: &mut BoardDoc, req: &NoteCanvasAllocateFrameRequest, generated_id: &str) -> Result<AllocatedFrame, CanvasLayoutError> {
    let title = req.title.trim();
    if title.is_empty() {
        return Err(CanvasLayoutError::EmptyFrameTitle);
    }
    let frame_id = trim_non_empty(req.frame_id.as_deref()).unwrap_or(generated_id).to_owned();
    if let Some(rect) = doc.element_rect(&frame_id) {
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
    let el = build_frame_record(&frame_id, title, fill, rect);
    let mut changed = Vec::with_capacity(1);
    upsert_and_patch(doc, el, &mut changed);
    Ok(AllocatedFrame {
        frame_id,
        bounds: rect,
        changed,
    })
}

fn find_frame_rect(doc: &BoardDoc, w: f64, h: f64, placement: CanvasFramePlacement, near_element_id: Option<&str>) -> Rect2 {
    let top = doc.top_level_rects();
    let obstacles: Vec<Rect2> = top.iter().map(|(_, _, r)| *r).collect();
    if obstacles.is_empty() {
        return Rect2::new(ORIGIN_X, ORIGIN_Y, w, h);
    }

    let anchor = trim_non_empty(near_element_id).and_then(|id| doc.element_rect(id));

    let candidate = match placement {
        CanvasFramePlacement::Below => {
            if let Some(a) = anchor {
                Rect2::new(a.x, round1(a.bottom() + FRAME_GAP), w, h)
            } else {
                let min_x = obstacles.iter().map(|r| r.x).fold(f64::INFINITY, f64::min).max(ORIGIN_X);
                let max_bottom = obstacles.iter().map(|r| r.bottom()).fold(ORIGIN_Y, f64::max);
                Rect2::new(min_x, round1(max_bottom + FRAME_GAP), w, h)
            }
        }
        CanvasFramePlacement::RightOf => {
            if let Some(a) = anchor {
                Rect2::new(round1(a.right() + FRAME_GAP), a.y, w, h)
            } else {
                let rightmost = obstacles
                    .iter()
                    .copied()
                    .max_by(|a, b| a.right().total_cmp(&b.right()))
                    .unwrap_or(Rect2::new(ORIGIN_X, ORIGIN_Y, 0.0, 0.0));
                Rect2::new(round1(rightmost.right() + FRAME_GAP), rightmost.y, w, h)
            }
        }
        CanvasFramePlacement::Auto => {
            if let Some(a) = anchor {
                Rect2::new(round1(a.right() + FRAME_GAP), a.y, w, h)
            } else {
                let frames: Vec<Rect2> = top.iter().filter(|(_, is_c, _)| *is_c).map(|(_, _, r)| *r).collect();
                if frames.is_empty() {
                    let max_bottom = obstacles.iter().map(|r| r.bottom()).fold(ORIGIN_Y, f64::max);
                    Rect2::new(ORIGIN_X, round1(max_bottom + 36.0), w, h)
                } else {
                    let last_row_y = frames.iter().map(|r| r.y).fold(f64::NEG_INFINITY, f64::max);
                    let row_items: Vec<Rect2> = frames.iter().copied().filter(|r| (r.y - last_row_y).abs() <= 120.0).collect();
                    let row_right = row_items.iter().map(|r| r.right()).fold(ORIGIN_X, f64::max);
                    let row_bottom = row_items.iter().map(|r| r.bottom()).fold(ORIGIN_Y, f64::max);
                    let next_x = round1(row_right + FRAME_GAP);
                    if next_x + w <= MAX_ROW_WIDTH {
                        Rect2::new(next_x, last_row_y.max(ORIGIN_Y), w, h)
                    } else {
                        Rect2::new(ORIGIN_X, round1(row_bottom + FRAME_GAP), w, h)
                    }
                }
            }
        }
    };

    let row_limit = MAX_ROW_WIDTH.max(candidate.x + w + FRAME_GAP);
    resolve_non_overlapping(candidate, &obstacles, FRAME_GAP, row_limit)
}

/// Layered topological auto-layout + atomic node & arrow creation inside a Frame.
pub fn draw_flowchart(doc: &mut BoardDoc, req: &NoteCanvasDrawFlowchartRequest, fallback_frame_id: &str) -> Result<CanvasMutation, CanvasLayoutError> {
    if req.nodes.is_empty() {
        return Err(CanvasLayoutError::EmptyFlowchartNodes);
    }
    let direction = req.direction.unwrap_or_default();

    let mut node_index: HashMap<String, usize> = HashMap::with_capacity(req.nodes.len());
    for (idx, n) in req.nodes.iter().enumerate() {
        let nid = n.id.trim();
        if nid.is_empty() {
            return Err(CanvasLayoutError::EmptyFlowchartNodeId { index: idx });
        }
        if node_index.insert(nid.to_owned(), idx).is_some() {
            return Err(CanvasLayoutError::DuplicateFlowchartNodeId { id: nid.to_owned() });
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

    let mut changed: Vec<ElementPatch> = Vec::new();
    let mut created_ids: Vec<String> = Vec::new();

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
            if let Some(el) = doc.element_str_mut(fid) {
                el.set_bounds(Rect2::new(existing_rect.x, existing_rect.y, round1(updated_rect.w), round1(updated_rect.h)));
                changed.push(element_patch(el));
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

    let mut resolved_node_ids: HashMap<String, String> = HashMap::with_capacity(req.nodes.len());
    for (idx, n) in req.nodes.iter().enumerate() {
        let raw_id = n.id.trim();
        let el_id = raw_id.to_owned();
        resolved_node_ids.insert(raw_id.to_owned(), el_id.clone());
        let (rx, ry) = rel_positions[idx];
        let (nw, nh) = node_sizes[idx];
        let shape = parse_shape_kind(trim_non_empty(n.shape.as_deref()).unwrap_or("card"));
        let fill = WbFill::from_wire(trim_non_empty(n.fill.as_deref()).unwrap_or("default"));

        let mut el = ElementRecord::new(
            el_id.clone(),
            ElementKind::Shape {
                x: round1(origin_x + rx),
                y: round1(origin_y + ry),
                w: round1(nw),
                h: round1(nh),
                shape,
                title: n.title.trim().to_owned(),
                body: trim_non_empty(n.body.as_deref()).unwrap_or("").to_owned(),
                fill,
                stroke: None,
                stroke_style: StrokeStyle::Solid,
                corner_radius: None,
                sticker: None,
                sticker_svg: None,
                badge: trim_non_empty(n.badge.as_deref()).map(ToOwned::to_owned),
                align: TextAlign::Center,
            },
        );
        el.z = 10;
        el.parent_id = Some(ElementId::new(frame_id.clone()));
        upsert_and_patch(doc, el, &mut changed);
        created_ids.push(el_id);
    }

    for (eidx, e) in req.edges.iter().enumerate() {
        let from_key = e.from.trim();
        let to_key = e.to.trim();
        let Some(&from_idx) = node_index.get(from_key) else {
            return Err(CanvasLayoutError::UnknownFlowchartEdgeFrom {
                index: eidx,
                from: from_key.to_owned(),
            });
        };
        let Some(&to_idx) = node_index.get(to_key) else {
            return Err(CanvasLayoutError::UnknownFlowchartEdgeTo {
                index: eidx,
                to: to_key.to_owned(),
            });
        };
        let from_id = &resolved_node_ids[from_key];
        let to_id = &resolved_node_ids[to_key];
        let (from_side, to_side) = match (direction, layers[to_idx].cmp(&layers[from_idx])) {
            (CanvasFlowDirection::Lr, std::cmp::Ordering::Greater) => (AnchorSide::E, AnchorSide::W),
            (CanvasFlowDirection::Lr, std::cmp::Ordering::Equal) => {
                if rel_positions[to_idx].1 >= rel_positions[from_idx].1 {
                    (AnchorSide::S, AnchorSide::N)
                } else {
                    (AnchorSide::N, AnchorSide::S)
                }
            }
            (CanvasFlowDirection::Lr, std::cmp::Ordering::Less) => (AnchorSide::S, AnchorSide::S),
            (CanvasFlowDirection::Tb, std::cmp::Ordering::Greater) => (AnchorSide::S, AnchorSide::N),
            (CanvasFlowDirection::Tb, std::cmp::Ordering::Equal) => {
                if rel_positions[to_idx].0 >= rel_positions[from_idx].0 {
                    (AnchorSide::E, AnchorSide::W)
                } else {
                    (AnchorSide::W, AnchorSide::E)
                }
            }
            (CanvasFlowDirection::Tb, std::cmp::Ordering::Less) => (AnchorSide::E, AnchorSide::E),
        };

        let edge_id = trim_non_empty(e.id.as_deref())
            .map(ToOwned::to_owned)
            .unwrap_or_else(|| format!("edge_{from_id}_{to_id}_{eidx}"));

        let mut el = ElementRecord::new(
            edge_id.clone(),
            ElementKind::Arrow {
                from: ArrowEndpoint::Bound {
                    id: ElementId::new(from_id.clone()),
                    side: Some(from_side),
                },
                to: ArrowEndpoint::Bound {
                    id: ElementId::new(to_id.clone()),
                    side: Some(to_side),
                },
                bends: Vec::new(),
                curve: parse_arrow_curve(e.curve.as_deref()),
                style: parse_stroke_style(e.style.as_deref()),
                start_head: ArrowHead::None,
                end_head: ArrowHead::Arrow,
                stroke: None,
                stroke_width: 1.75,
                label: trim_non_empty(e.label.as_deref()).map(ToOwned::to_owned),
            },
        );
        el.z = 20;
        el.parent_id = Some(ElementId::new(frame_id.clone()));
        upsert_and_patch(doc, el, &mut changed);
        created_ids.push(edge_id);
    }

    Ok(CanvasMutation {
        frame_id: Some(frame_id),
        created_ids,
        bounds: frame_rect,
        changed,
    })
}

fn assign_layers(nodes: &[CanvasFlowNodeInput], edges: &[CanvasFlowEdgeInput], node_index: &HashMap<String, usize>) -> Vec<usize> {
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

/// Adds a categorized sticky note (`topic`, `decision`, `risk`, `todo`) into a
/// target Frame, next to a target element, or in a free non-overlapping spot.
pub fn add_sticky(doc: &mut BoardDoc, req: &NoteCanvasAddStickyRequest, generated_id: &str) -> Result<CanvasMutation, CanvasLayoutError> {
    let title = req.title.trim();
    if title.is_empty() {
        return Err(CanvasLayoutError::EmptyStickyTitle);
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

    let el = build_sticky_record(&sticky_id, parent_id.as_deref(), req.category, title, req.body.as_deref(), rect);
    upsert_and_patch(doc, el, &mut changed);

    Ok(CanvasMutation {
        frame_id: parent_id,
        created_ids: vec![sticky_id],
        bounds: rect,
        changed,
    })
}

/// Pins an image card (`type: "image"`) into a target Frame, next to a target
/// element, or in a free non-overlapping spot.
pub fn pin_image(doc: &mut BoardDoc, req: &NoteCanvasPinImageRequest, generated_id: &str) -> Result<CanvasMutation, CanvasLayoutError> {
    let uri = req.uri.trim();
    let attachment_id = trim_non_empty(req.attachment_id.as_deref());
    if uri.is_empty() && attachment_id.is_none() {
        return Err(CanvasLayoutError::MissingImageSource);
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

    let mut el = ElementRecord::new(
        element_id.clone(),
        ElementKind::Image {
            x: round1(rect.x),
            y: round1(rect.y),
            w: round1(rect.w),
            h: round1(rect.h),
            attachment_id: attachment_id.map(ToOwned::to_owned),
            uri: uri.to_owned(),
            alt: trim_non_empty(req.alt.as_deref()).map(ToOwned::to_owned),
            crop: None,
        },
    );
    el.z = 10;
    el.parent_id = parent_id.as_deref().map(ElementId::new);
    upsert_and_patch(doc, el, &mut changed);

    Ok(CanvasMutation {
        frame_id: parent_id,
        created_ids: vec![element_id],
        bounds: rect,
        changed,
    })
}

fn place_item(
    doc: &mut BoardDoc,
    w: f64,
    h: f64,
    frame_id: Option<&str>,
    near_element_id: Option<&str>,
    explicit_x: Option<f64>,
    explicit_y: Option<f64>,
) -> Result<(Option<String>, Rect2, Vec<ElementPatch>), CanvasLayoutError> {
    let mut changed = Vec::new();
    let frame_id_clean = trim_non_empty(frame_id);

    if let (Some(x), Some(y)) = (explicit_x, explicit_y) {
        return Ok((frame_id_clean.map(ToOwned::to_owned), Rect2::new(x, y, w, h), changed));
    }

    if let Some(fid) = frame_id_clean {
        let Some(frame_rect) = doc.element_rect(fid) else {
            return Err(CanvasLayoutError::FrameNotFound { id: fid.to_owned() });
        };
        let children = doc.child_rects(fid);
        let inner_left = frame_rect.x + FRAME_PAD;
        let inner_top = frame_rect.y + FRAME_HEADER_H + FRAME_PAD;
        let inner_right = (frame_rect.right() - FRAME_PAD).max(inner_left + w);
        let (cur, _) = scan_non_overlapping(Rect2::new(inner_left, inner_top, w, h), &children, ITEM_GAP, inner_left, inner_right + 1.0);

        let need_w = (cur.right() + FRAME_PAD - frame_rect.x).max(frame_rect.w);
        let need_h = (cur.bottom() + FRAME_PAD - frame_rect.y).max(frame_rect.h);
        if (need_w > frame_rect.w + 0.5 || need_h > frame_rect.h + 0.5)
            && let Some(el) = doc.element_str_mut(fid)
        {
            let expanded = Rect2::new(frame_rect.x, frame_rect.y, round1(need_w), round1(need_h));
            el.set_bounds(expanded);
            changed.push(element_patch(el));
            push_overlapping_siblings_right(doc, fid, expanded, &mut changed);
        }

        return Ok((Some(fid.to_owned()), cur, changed));
    }

    if let Some(near_id) = trim_non_empty(near_element_id) {
        let Some(anchor) = doc.element_rect(near_id) else {
            return Err(CanvasLayoutError::NearElementNotFound { id: near_id.to_owned() });
        };
        let parent_id = doc
            .element_str(near_id)
            .and_then(|el| el.parent_id.as_ref())
            .map(|id| id.0.trim())
            .filter(|s| !s.is_empty())
            .map(ToOwned::to_owned);
        let obstacles: Vec<Rect2> = if let Some(ref pid) = parent_id {
            doc.child_rects(pid)
        } else {
            doc.top_level_rects().into_iter().map(|(_, _, r)| r).collect()
        };
        let candidate = Rect2::new(round1(anchor.right() + ITEM_GAP), anchor.y, w, h);
        let rect = resolve_non_overlapping(candidate, &obstacles, ITEM_GAP, MAX_ROW_WIDTH.max(candidate.right() + ITEM_GAP));
        return Ok((parent_id, rect, changed));
    }

    let obstacles: Vec<Rect2> = doc.top_level_rects().into_iter().map(|(_, _, r)| r).collect();
    let candidate = if obstacles.is_empty() {
        Rect2::new(ORIGIN_X, ORIGIN_Y, w, h)
    } else {
        let rightmost = obstacles
            .iter()
            .copied()
            .max_by(|a, b| a.right().total_cmp(&b.right()))
            .unwrap_or(Rect2::new(ORIGIN_X, ORIGIN_Y, 0.0, 0.0));
        Rect2::new(round1(rightmost.right() + ITEM_GAP), rightmost.y, w, h)
    };
    let rect = resolve_non_overlapping(candidate, &obstacles, ITEM_GAP, MAX_ROW_WIDTH);
    Ok((None, rect, changed))
}

/// When an existing Frame expands and would encroach on sibling top-level frames/elements
/// to its right or below, cascades them (and their child elements) to preserve `FRAME_GAP`.
fn push_overlapping_siblings_right(doc: &mut BoardDoc, source_id: &str, source_rect: Rect2, changed: &mut Vec<ElementPatch>) {
    let mut queue: VecDeque<(String, Rect2)> = VecDeque::new();
    queue.push_back((source_id.to_owned(), source_rect));

    let mut iterations = 0usize;
    while let Some((src_id, src_rect)) = queue.pop_front() {
        iterations += 1;
        if iterations > 64 {
            break;
        }
        let mut to_shift: Vec<(String, f64, f64, Rect2)> = Vec::new();
        for (other_id, _is_container, other_rect) in doc.top_level_rects() {
            if other_id == src_id {
                continue;
            }
            if !src_rect.intersects_with_margin(other_rect, FRAME_GAP - 0.5) {
                continue;
            }
            if other_rect.y > src_rect.y + 40.0 && other_rect.x < src_rect.right() && other_rect.right() > src_rect.x {
                let target_y = round1(src_rect.bottom() + FRAME_GAP);
                let dy = round1(target_y - other_rect.y);
                if dy > 0.5 {
                    let shifted = Rect2::new(other_rect.x, other_rect.y + dy, other_rect.w, other_rect.h);
                    to_shift.push((other_id, 0.0, dy, shifted));
                }
            } else if other_rect.x >= src_rect.x {
                let target_x = round1(src_rect.right() + FRAME_GAP);
                let dx = round1(target_x - other_rect.x);
                if dx > 0.5 {
                    let shifted = Rect2::new(other_rect.x + dx, other_rect.y, other_rect.w, other_rect.h);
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

fn translate_subtree(doc: &mut BoardDoc, root_id: &str, dx: f64, dy: f64, changed: &mut Vec<ElementPatch>) {
    for el in &mut doc.elements {
        if (el.id.0 == root_id || el.parent_id.as_ref().map(ElementId::as_str) == Some(root_id))
            && let Some(r) = el.rect()
        {
            el.set_bounds(Rect2::new(round1(r.x + dx), round1(r.y + dy), r.w, r.h));
            changed.push(element_patch(el));
        }
    }
}
