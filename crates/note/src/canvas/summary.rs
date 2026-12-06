//! Typed Loro CRDT sync/projection, meeting summary extraction, Markdown
//! meeting minutes rendering, and voice snapshot formatting for [`BoardDoc`].

use std::collections::{HashMap, HashSet};

use serde_json::{Value, json};
use vibevalley_protocol::CanvasStickyCategory;

use crate::collab::{CollabDoc, CollabError, DocSnapshot};

use super::codec::wire::compact_json;
use super::codec::{decode_element_value, encode_board_meta_value, encode_element_value, grid_style_from_value, viewport_from_value};
use super::model::{ArrowEndpoint, BoardDoc, ElementKind, ElementRecord, ShapeKind, WbFill};

/// Seeds all elements of `doc` into `CollabDoc`'s `entries` (`board/meta` + `elements/<id>`)
/// if not yet present, then applies `changed_elements` as property-level LoroMap patches.
pub fn sync_canvas_patches_into_doc(collab: &CollabDoc, doc: &BoardDoc, changed_elements: &[(String, Value)]) -> Result<(), CollabError> {
    collab.entry_patch_json("board/meta", &encode_board_meta_value(doc))?;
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
    for el in &doc.elements {
        if patched_ids.contains(el.id.0.as_str()) {
            continue;
        }
        let path = format!("elements/{}", el.id.0);
        if !existing.contains_key(&path) {
            collab.entry_patch_json(&path, &compact_json(encode_element_value(el)))?;
        }
    }
    Ok(())
}

/// Reconciles all entries (`board/meta` + `elements/*`) in `CollabDoc` to match a full `BoardDoc`
/// snapshot, deleting any element entries removed by a full `structure/board.json` write.
pub fn sync_canvas_full_into_doc(collab: &CollabDoc, doc: &BoardDoc) -> Result<(), CollabError> {
    collab.entry_patch_json("board/meta", &encode_board_meta_value(doc))?;
    let existing = collab.project_snapshot().entries;
    let mut live_paths: HashSet<String> = HashSet::with_capacity(doc.elements.len());
    for el in &doc.elements {
        let path = format!("elements/{}", el.id.0);
        collab.entry_patch_json(&path, &compact_json(encode_element_value(el)))?;
        live_paths.insert(path);
    }
    for path in existing.keys() {
        if path.starts_with("elements/") && !live_paths.contains(path) {
            collab.entry_delete(path)?;
        }
    }
    Ok(())
}

/// Projects a typed [`BoardDoc`] from a `CollabDoc`'s `DocSnapshot` entries (`elements/*` + `board/meta`).
/// Used when merging concurrent CRDT updates from multiple peers/agents.
pub fn project_canvas_from_snapshot(snap: &DocSnapshot) -> Option<BoardDoc> {
    let has_elements = snap.entries.keys().any(|k| k.starts_with("elements/"));
    if !has_elements && !snap.entries.contains_key("board/meta") {
        return None;
    }
    let mut doc = BoardDoc::default();
    if let Some(meta) = snap.entries.get("board/meta").and_then(Value::as_object) {
        doc.meta.grid = grid_style_from_value(meta.get("grid"));
        doc.theme = meta
            .get("theme")
            .and_then(Value::as_str)
            .map(ToOwned::to_owned)
            .or_else(|| Some("warm".to_owned()));
        doc.meta.background = meta.get("background").and_then(Value::as_str).map(ToOwned::to_owned);
        doc.viewport = viewport_from_value(meta.get("viewport"));
    }
    for (path, val) in &snap.entries {
        if let Some(id) = path.strip_prefix("elements/")
            && val.is_object()
            && let Ok(el) = decode_element_value(id, 0, val)
        {
            doc.elements.push(el);
        }
    }
    doc.sort_by_z();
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

pub(super) fn is_sticky_element(el: &ElementRecord) -> bool {
    matches!(el.kind, ElementKind::Shape { shape: ShapeKind::Sticky, .. })
        || (matches!(el.kind, ElementKind::Shape { .. }) && el.extra.0.contains_key("category"))
}

pub(super) fn infer_sticky_category(el: &ElementRecord) -> CanvasStickyCategory {
    if let Some(cat) = el.extra.0.get("category").and_then(Value::as_str) {
        match cat.trim().to_ascii_lowercase().as_str() {
            "topic" => return CanvasStickyCategory::Topic,
            "decision" => return CanvasStickyCategory::Decision,
            "risk" => return CanvasStickyCategory::Risk,
            "todo" => return CanvasStickyCategory::Todo,
            _ => {}
        }
    }
    if let ElementKind::Shape { badge, fill, .. } = &el.kind {
        if let Some(b) = badge.as_deref().map(str::trim) {
            match b {
                "结论" | "Decision" | "decision" => return CanvasStickyCategory::Decision,
                "风险" | "Risk" | "risk" => return CanvasStickyCategory::Risk,
                "待办" | "Todo" | "todo" | "TODO" => return CanvasStickyCategory::Todo,
                "议题" | "Topic" | "topic" => return CanvasStickyCategory::Topic,
                _ => {}
            }
        }
        return match fill {
            WbFill::Leaf => CanvasStickyCategory::Decision,
            WbFill::Berry => CanvasStickyCategory::Risk,
            WbFill::Sun => CanvasStickyCategory::Todo,
            _ => CanvasStickyCategory::Topic,
        };
    }
    CanvasStickyCategory::Topic
}

fn element_kind_wire_name(kind: &ElementKind) -> &'static str {
    match kind {
        ElementKind::Text { .. } => "text",
        ElementKind::Shape { .. } => "shape",
        ElementKind::Container { .. } => "container",
        ElementKind::Timeline { .. } => "timeline",
        ElementKind::Arrow { .. } => "arrow",
        ElementKind::Path { .. } => "path",
        ElementKind::Sticker { .. } => "sticker",
        ElementKind::Svg { .. } => "svg",
        ElementKind::Image { .. } => "image",
        ElementKind::Table { .. } => "table",
        ElementKind::Claim { .. } => "claim",
        ElementKind::HtmlEmbed { .. } => "html",
    }
}

/// Extracts frames, categorized stickies, flowchart nodes/edges, and pinned images
/// from a typed whiteboard [`BoardDoc`].
pub fn summarize_canvas(doc: &BoardDoc) -> CanvasMeetingSummary {
    let mut summary = CanvasMeetingSummary {
        total_elements: doc.elements.len(),
        ..Default::default()
    };

    let mut child_counts: HashMap<&str, usize> = HashMap::new();
    let mut node_titles: HashMap<&str, String> = HashMap::new();

    for el in &doc.elements {
        if let Some(pid) = el.parent_id.as_ref().map(|p| p.0.trim()).filter(|s| !s.is_empty()) {
            *child_counts.entry(pid).or_insert(0) += 1;
        }
        node_titles.insert(el.id.0.as_str(), el.display_title());
    }

    for el in &doc.elements {
        let parent_id = el.parent_id.as_ref().map(|p| p.0.trim()).filter(|s| !s.is_empty()).map(ToOwned::to_owned);
        let title = el.display_title();

        match &el.kind {
            ElementKind::Container { .. } => {
                summary.frames.push(CanvasFrameSummary {
                    id: el.id.0.clone(),
                    title,
                    child_count: child_counts.get(el.id.0.as_str()).copied().unwrap_or(0),
                });
            }
            ElementKind::Image { uri, alt, .. } => {
                summary.images.push(CanvasImageSummary {
                    id: el.id.0.clone(),
                    alt: alt.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(ToOwned::to_owned),
                    uri: uri.trim().to_owned(),
                    frame_id: parent_id,
                });
            }
            ElementKind::Arrow { from, to, label, .. } => {
                if let (ArrowEndpoint::Bound { id: fid, .. }, ArrowEndpoint::Bound { id: tid, .. }) = (from, to) {
                    let from_id = fid.0.trim();
                    let to_id = tid.0.trim();
                    if !from_id.is_empty() && !to_id.is_empty() {
                        summary.flow_edges.push(CanvasFlowEdgeSummary {
                            from_title: node_titles.get(from_id).cloned().unwrap_or_else(|| from_id.to_owned()),
                            to_title: node_titles.get(to_id).cloned().unwrap_or_else(|| to_id.to_owned()),
                            label: label.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(ToOwned::to_owned),
                        });
                    }
                }
            }
            ElementKind::Shape { body, .. } if is_sticky_element(el) => {
                let category = infer_sticky_category(el);
                let sticky = CanvasStickySummary {
                    id: el.id.0.clone(),
                    category,
                    title,
                    body: (!body.trim().is_empty()).then(|| body.trim().to_owned()),
                    frame_id: parent_id,
                };
                match category {
                    CanvasStickyCategory::Topic => summary.topics.push(sticky),
                    CanvasStickyCategory::Decision => summary.decisions.push(sticky),
                    CanvasStickyCategory::Risk => summary.risks.push(sticky),
                    CanvasStickyCategory::Todo => summary.todos.push(sticky),
                }
            }
            ElementKind::Shape { .. } | ElementKind::Text { .. } if !title.is_empty() => summary.flow_nodes.push(title),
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
pub fn format_canvas_snapshot_for_voice(board_title: &str, note_id: &str, doc: &BoardDoc, selected_ids: &[String]) -> Value {
    let summary = summarize_canvas(doc);
    let selected: Vec<Value> = selected_ids
        .iter()
        .filter_map(|id| {
            let el = doc.element_str(id)?;
            Some(json!({
                "id": id,
                "type": element_kind_wire_name(&el.kind),
                "title": el.display_title(),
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
