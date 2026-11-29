//! Interactive hit-test geometry, upstream/downstream adjacency, and link extraction for rendered Mermaid diagrams.

use std::collections::{HashMap, HashSet, VecDeque};

use crate::LinkInfo;
use crate::diagram::ParsedModel;
use crate::diagram::agentflow::graph::build_agent_graph;
use crate::diagram::flowchart::graph::build_flow_graph;
use crate::text::entities::decode_entities;

/// Structured link target extracted from a diagram node's `click` href or inline `#N` / `[[note:...]]` label.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum DiagramLinkTarget {
    Issue(u32),
    Note { id: String, alias: Option<String> },
    Url(String),
}

/// Interactive bounding box and metadata for one rendered diagram node.
#[derive(Debug, Clone, PartialEq)]
pub struct DiagramNodeHit {
    pub id: String,
    pub label: String,
    /// Normalized `[0.0, 1.0]` bounding box relative to `(width, height)`.
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
    pub link_target: Option<DiagramLinkTarget>,
}

/// Interactive bounding box and polyline geometry for one rendered diagram edge.
#[derive(Debug, Clone, PartialEq)]
pub struct DiagramEdgeHit {
    pub id: String,
    pub from_id: String,
    pub to_id: String,
    pub label: Option<String>,
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
    /// Sampled normalized `[0.0, 1.0]` polyline vertices for highlight overlays.
    pub points: Vec<(f64, f64)>,
}

/// Connected upstream and downstream node/edge indices relative to a hovered or selected node.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct DiagramConnectivity {
    pub upstream_nodes: Vec<usize>,
    pub downstream_nodes: Vec<usize>,
    pub upstream_edges: Vec<usize>,
    pub downstream_edges: Vec<usize>,
}

/// Normalized geometry hit-map and directed adjacency index for a rendered Mermaid diagram.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct DiagramHitMap {
    pub width: f64,
    pub height: f64,
    pub nodes: Vec<DiagramNodeHit>,
    pub edges: Vec<DiagramEdgeHit>,
    pub upstream: HashMap<String, Vec<usize>>,
    pub downstream: HashMap<String, Vec<usize>>,
}

impl DiagramHitMap {
    /// Returns the index of the smallest-area node whose normalized `[0.0, 1.0]` box contains `(nx, ny)`.
    pub fn hit_test_node(&self, nx: f64, ny: f64) -> Option<usize> {
        if !nx.is_finite() || !ny.is_finite() {
            return None;
        }
        let mut best: Option<(usize, f64)> = None;
        for (idx, node) in self.nodes.iter().enumerate() {
            if nx >= node.x && nx <= node.x + node.w && ny >= node.y && ny <= node.y + node.h {
                let area = node.w * node.h;
                if best.is_none_or(|(_, best_area)| area < best_area) {
                    best = Some((idx, area));
                }
            }
        }
        best.map(|(idx, _)| idx)
    }

    /// Returns direct 1-hop upstream and downstream edges and neighbor nodes for `node_id`.
    pub fn direct_connected(&self, node_id: &str) -> DiagramConnectivity {
        let node_idx_by_id: HashMap<&str, usize> = self.nodes.iter().enumerate().map(|(i, n)| (n.id.as_str(), i)).collect();
        let mut up_edges = Vec::new();
        let mut down_edges = Vec::new();
        let mut up_nodes = Vec::new();
        let mut down_nodes = Vec::new();
        let mut seen_up = HashSet::new();
        let mut seen_down = HashSet::new();

        if let Some(indices) = self.upstream.get(node_id) {
            for &ei in indices {
                up_edges.push(ei);
                if let Some(&ni) = node_idx_by_id.get(self.edges[ei].from_id.as_str())
                    && seen_up.insert(ni)
                {
                    up_nodes.push(ni);
                }
            }
        }
        if let Some(indices) = self.downstream.get(node_id) {
            for &ei in indices {
                down_edges.push(ei);
                if let Some(&ni) = node_idx_by_id.get(self.edges[ei].to_id.as_str())
                    && seen_down.insert(ni)
                {
                    down_nodes.push(ni);
                }
            }
        }

        DiagramConnectivity {
            upstream_nodes: up_nodes,
            downstream_nodes: down_nodes,
            upstream_edges: up_edges,
            downstream_edges: down_edges,
        }
    }

    /// Returns transitive upstream and downstream edges and reachable nodes for `node_id`.
    pub fn transitive_connected(&self, node_id: &str) -> DiagramConnectivity {
        let node_idx_by_id: HashMap<&str, usize> = self.nodes.iter().enumerate().map(|(i, n)| (n.id.as_str(), i)).collect();

        let (upstream_edges, upstream_nodes) = bfs_walk(node_id, &self.upstream, &self.edges, &node_idx_by_id, true);
        let (downstream_edges, downstream_nodes) = bfs_walk(node_id, &self.downstream, &self.edges, &node_idx_by_id, false);

        DiagramConnectivity {
            upstream_nodes,
            downstream_nodes,
            upstream_edges,
            downstream_edges,
        }
    }
}

fn bfs_walk(
    start_id: &str,
    adj: &HashMap<String, Vec<usize>>,
    edges: &[DiagramEdgeHit],
    node_idx_by_id: &HashMap<&str, usize>,
    walk_upstream: bool,
) -> (Vec<usize>, Vec<usize>) {
    let mut visited_nodes: HashSet<&str> = HashSet::new();
    let mut visited_edges: HashSet<usize> = HashSet::new();
    let mut out_edges = Vec::new();
    let mut out_nodes = Vec::new();
    let mut queue = VecDeque::new();
    visited_nodes.insert(start_id);
    queue.push_back(start_id);

    while let Some(cur) = queue.pop_front() {
        let Some(edge_indices) = adj.get(cur) else {
            continue;
        };
        for &ei in edge_indices {
            if visited_edges.insert(ei) {
                out_edges.push(ei);
            }
            let neighbor = if walk_upstream {
                edges[ei].from_id.as_str()
            } else {
                edges[ei].to_id.as_str()
            };
            if visited_nodes.insert(neighbor) {
                if let Some(&ni) = node_idx_by_id.get(neighbor) {
                    out_nodes.push(ni);
                }
                queue.push_back(neighbor);
            }
        }
    }
    (out_edges, out_nodes)
}

/// Parses `#12`, `[[note:<id>]]`, `[[note:<id>|alias]]`, `/notes/<id>`, `/issues/<n>`, or external URLs.
pub fn parse_link_target(raw: &str) -> Option<DiagramLinkTarget> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return None;
    }

    if let Some(start) = trimmed.find("[[note:") {
        let after = &trimmed[start + "[[note:".len()..];
        if let Some(end) = after.find("]]") {
            let inner = &after[..end];
            let (raw_id, raw_alias) = match inner.split_once('|') {
                Some((id, alias)) => (id.trim(), Some(alias.trim().to_string()).filter(|a| !a.is_empty())),
                None => (inner.trim(), None),
            };
            if !raw_id.is_empty() {
                return Some(DiagramLinkTarget::Note {
                    id: raw_id.to_string(),
                    alias: raw_alias,
                });
            }
        }
    }

    if let Some(rest) = trimmed.strip_prefix("/notes/") {
        let id = rest.split(['?', '#']).next().unwrap_or("").trim();
        if !id.is_empty() {
            return Some(DiagramLinkTarget::Note {
                id: id.to_string(),
                alias: None,
            });
        }
    }

    if let Some(rest) = trimmed.strip_prefix("/issues/") {
        let digits: String = rest.chars().take_while(|c| c.is_ascii_digit()).collect();
        if let Ok(num) = digits.parse::<u32>() {
            return Some(DiagramLinkTarget::Issue(num));
        }
    }

    if trimmed.starts_with("http://") || trimmed.starts_with("https://") {
        return Some(DiagramLinkTarget::Url(trimmed.to_string()));
    }

    let bytes = trimmed.as_bytes();
    for (i, &b) in bytes.iter().enumerate() {
        if b == b'#' {
            let prev_ok = i == 0 || !bytes[i - 1].is_ascii_alphanumeric();
            if !prev_ok {
                continue;
            }
            let digits: String = trimmed[i + 1..].chars().take_while(|c| c.is_ascii_digit()).collect();
            if !digits.is_empty() {
                let after_idx = i + 1 + digits.len();
                let next_ok = after_idx >= bytes.len() || !bytes[after_idx].is_ascii_alphanumeric();
                if next_ok && let Ok(num) = digits.parse::<u32>() {
                    return Some(DiagramLinkTarget::Issue(num));
                }
            }
        }
    }

    None
}

#[derive(Debug, Clone)]
struct ModelNodeMeta {
    #[expect(dead_code)]
    id: String,
    label: String,
    link: Option<String>,
}

#[derive(Debug, Clone)]
struct ModelEdgeMeta {
    id: String,
    from_id: String,
    to_id: String,
    label: Option<String>,
}

struct ExtractedModelGraph {
    nodes: HashMap<String, ModelNodeMeta>,
    edges: Vec<ModelEdgeMeta>,
}

fn extract_model_graph(model: &ParsedModel) -> ExtractedModelGraph {
    let mut nodes: HashMap<String, ModelNodeMeta> = HashMap::new();
    let mut edges: Vec<ModelEdgeMeta> = Vec::new();

    match model {
        ParsedModel::Flowchart(db) | ParsedModel::Swimlane(db) => {
            let g = build_flow_graph(db, None);
            for n in g.nodes {
                if !n.is_group {
                    let label = n.label.unwrap_or_else(|| n.id.clone());
                    nodes.insert(n.id.clone(), ModelNodeMeta { id: n.id, label, link: n.link });
                }
            }
            for e in g.edges {
                edges.push(ModelEdgeMeta {
                    id: e.id,
                    from_id: e.start,
                    to_id: e.end,
                    label: (!e.label.is_empty()).then_some(e.label),
                });
            }
        }
        ParsedModel::State(db) => {
            for n in &db.graph.nodes {
                if !n.is_group {
                    let label = n.label.clone().unwrap_or_else(|| n.id.clone());
                    nodes.insert(
                        n.id.clone(),
                        ModelNodeMeta {
                            id: n.id.clone(),
                            label,
                            link: db.links.get(&n.id).map(|l| l.url.clone()),
                        },
                    );
                }
            }
            for e in &db.graph.edges {
                edges.push(ModelEdgeMeta {
                    id: e.id.clone(),
                    from_id: e.start.clone(),
                    to_id: e.end.clone(),
                    label: (!e.label.is_empty()).then_some(e.label.clone()),
                });
            }
        }
        ParsedModel::Class(db) => {
            for (id, c) in &db.classes {
                nodes.insert(
                    id.clone(),
                    ModelNodeMeta {
                        id: id.clone(),
                        label: c.label.clone(),
                        link: c.link.clone(),
                    },
                );
            }
            for (idx, rel) in db.relations.iter().enumerate() {
                edges.push(ModelEdgeMeta {
                    id: format!("class-rel-{idx}"),
                    from_id: rel.id1.clone(),
                    to_id: rel.id2.clone(),
                    label: rel.title.clone(),
                });
            }
        }
        ParsedModel::Er(db) => {
            for ent in db.entities.values() {
                nodes.insert(
                    ent.id.clone(),
                    ModelNodeMeta {
                        id: ent.id.clone(),
                        label: if ent.alias.is_empty() { ent.label.clone() } else { ent.alias.clone() },
                        link: None,
                    },
                );
            }
            for (idx, rel) in db.relationships.iter().enumerate() {
                edges.push(ModelEdgeMeta {
                    id: format!("er-rel-{idx}"),
                    from_id: rel.entity_a.clone(),
                    to_id: rel.entity_b.clone(),
                    label: (!rel.role_a.is_empty()).then_some(rel.role_a.clone()),
                });
            }
        }
        ParsedModel::Sequence(db) => {
            for (id, actor) in &db.actors {
                nodes.insert(
                    id.clone(),
                    ModelNodeMeta {
                        id: id.clone(),
                        label: actor.description.clone(),
                        link: None,
                    },
                );
            }
            for msg in &db.messages {
                if let (Some(from), Some(to)) = (&msg.from, &msg.to) {
                    edges.push(ModelEdgeMeta {
                        id: msg.id.clone(),
                        from_id: from.clone(),
                        to_id: to.clone(),
                        label: msg.message.as_text().map(str::to_owned),
                    });
                }
            }
        }
        ParsedModel::Requirement(db) => {
            for (id, req) in &db.requirements {
                nodes.insert(
                    id.clone(),
                    ModelNodeMeta {
                        id: id.clone(),
                        label: req.name.clone(),
                        link: None,
                    },
                );
            }
            for (id, elem) in &db.elements {
                nodes.insert(
                    id.clone(),
                    ModelNodeMeta {
                        id: id.clone(),
                        label: elem.name.clone(),
                        link: None,
                    },
                );
            }
            for (idx, rel) in db.relations.iter().enumerate() {
                edges.push(ModelEdgeMeta {
                    id: format!("req-rel-{idx}"),
                    from_id: rel.src.clone(),
                    to_id: rel.dst.clone(),
                    label: Some(rel.rel_type.clone()),
                });
            }
        }
        ParsedModel::Architecture(db) => {
            for (id, n) in &db.nodes {
                let label = match n {
                    crate::diagram::architecture::db::ArchNode::Service(s) => s.title.clone().unwrap_or_else(|| id.clone()),
                    crate::diagram::architecture::db::ArchNode::Junction(j) => j.id.clone(),
                };
                nodes.insert(
                    id.clone(),
                    ModelNodeMeta {
                        id: id.clone(),
                        label,
                        link: None,
                    },
                );
            }
            for (idx, edge) in db.edges.iter().enumerate() {
                edges.push(ModelEdgeMeta {
                    id: format!("arch-edge-{idx}"),
                    from_id: edge.lhs_id.clone(),
                    to_id: edge.rhs_id.clone(),
                    label: edge.title.clone(),
                });
            }
        }
        ParsedModel::Agentflow(db) => {
            let mut cloned = (**db).clone();
            let g = build_agent_graph(&mut cloned, 8, None);
            for n in g.nodes {
                if !n.is_group {
                    let label = n.label.unwrap_or_else(|| n.id.clone());
                    nodes.insert(n.id.clone(), ModelNodeMeta { id: n.id, label, link: n.link });
                }
            }
            for e in g.edges {
                edges.push(ModelEdgeMeta {
                    id: e.id,
                    from_id: e.start,
                    to_id: e.end,
                    label: (!e.label.is_empty()).then_some(e.label),
                });
            }
        }
        ParsedModel::Usecase(m) => {
            for (id, actor) in &m.actors {
                nodes.insert(
                    id.clone(),
                    ModelNodeMeta {
                        id: id.clone(),
                        label: actor.label.clone(),
                        link: None,
                    },
                );
            }
            for (id, uc) in &m.use_cases {
                nodes.insert(
                    id.clone(),
                    ModelNodeMeta {
                        id: id.clone(),
                        label: uc.label.clone(),
                        link: None,
                    },
                );
            }
            for (idx, rel) in m.relationships.iter().enumerate() {
                edges.push(ModelEdgeMeta {
                    id: format!("uc-rel-{idx}"),
                    from_id: rel.source.clone(),
                    to_id: rel.target.clone(),
                    label: rel.label.clone(),
                });
            }
        }
        _ => {}
    }

    ExtractedModelGraph { nodes, edges }
}

/// Builds a [`DiagramHitMap`] combining the parsed graph topology with SVG node/edge geometries.
pub fn build_diagram_hit_map(model: &ParsedModel, svg: &str, width: f64, height: f64, links: &[LinkInfo]) -> DiagramHitMap {
    let w = width.max(1.0);
    let h = height.max(1.0);
    let graph = extract_model_graph(model);
    let link_by_id: HashMap<&str, &str> = links.iter().map(|l| (l.id.as_str(), l.href.as_str())).collect();

    let (svg_nodes, svg_edges) = scan_svg_elements(svg);

    let mut nodes = Vec::with_capacity(svg_nodes.len());
    for sn in svg_nodes {
        let meta = graph.nodes.get(&sn.id);
        let label = meta
            .map(|m| decode_entities(&m.label))
            .filter(|s| !s.is_empty())
            .unwrap_or_else(|| sn.label.clone());
        let link_target = link_by_id
            .get(sn.id.as_str())
            .copied()
            .and_then(parse_link_target)
            .or_else(|| meta.and_then(|m| m.link.as_deref()).and_then(parse_link_target))
            .or_else(|| parse_link_target(&label));

        let x0 = (sn.min_x / w).clamp(0.0, 1.0);
        let y0 = (sn.min_y / h).clamp(0.0, 1.0);
        let x1 = (sn.max_x / w).clamp(0.0, 1.0);
        let y1 = (sn.max_y / h).clamp(0.0, 1.0);
        nodes.push(DiagramNodeHit {
            id: sn.id,
            label,
            x: x0,
            y: y0,
            w: (x1 - x0).max(0.0),
            h: (y1 - y0).max(0.0),
            link_target,
        });
    }

    let svg_edge_by_id: HashMap<&str, &SvgEdgeGeom> = svg_edges.iter().map(|e| (e.id.as_str(), e)).collect();
    let mut edges = Vec::new();
    let mut upstream: HashMap<String, Vec<usize>> = HashMap::new();
    let mut downstream: HashMap<String, Vec<usize>> = HashMap::new();

    for (idx, me) in graph.edges.into_iter().enumerate() {
        let geom = svg_edge_by_id.get(me.id.as_str()).copied().or_else(|| svg_edges.get(idx));
        let (x, y, ew, eh, points) = if let Some(g) = geom {
            let x0 = (g.min_x / w).clamp(0.0, 1.0);
            let y0 = (g.min_y / h).clamp(0.0, 1.0);
            let x1 = (g.max_x / w).clamp(0.0, 1.0);
            let y1 = (g.max_y / h).clamp(0.0, 1.0);
            let pts = g.points.iter().map(|&(px, py)| ((px / w).clamp(0.0, 1.0), (py / h).clamp(0.0, 1.0))).collect();
            (x0, y0, (x1 - x0).max(0.0), (y1 - y0).max(0.0), pts)
        } else {
            (0.0, 0.0, 0.0, 0.0, Vec::new())
        };
        let edge_idx = edges.len();
        downstream.entry(me.from_id.clone()).or_default().push(edge_idx);
        upstream.entry(me.to_id.clone()).or_default().push(edge_idx);
        edges.push(DiagramEdgeHit {
            id: me.id,
            from_id: me.from_id,
            to_id: me.to_id,
            label: me.label.map(|l| decode_entities(&l)),
            x,
            y,
            w: ew,
            h: eh,
            points,
        });
    }

    DiagramHitMap {
        width: w,
        height: h,
        nodes,
        edges,
        upstream,
        downstream,
    }
}

struct SvgNodeGeom {
    id: String,
    label: String,
    min_x: f64,
    min_y: f64,
    max_x: f64,
    max_y: f64,
}

struct SvgEdgeGeom {
    id: String,
    min_x: f64,
    min_y: f64,
    max_x: f64,
    max_y: f64,
    points: Vec<(f64, f64)>,
}

fn scan_svg_elements(svg: &str) -> (Vec<SvgNodeGeom>, Vec<SvgEdgeGeom>) {
    let mut nodes = Vec::new();
    let mut edges = Vec::new();
    let mut pos = 0usize;

    while let Some(rel) = svg[pos..].find("<g ") {
        let start = pos + rel;
        let Some(tag_end_rel) = svg[start..].find('>') else {
            break;
        };
        let open_tag = &svg[start..start + tag_end_rel + 1];
        let class_attr = attr_value(open_tag, "class").unwrap_or_default();
        let is_node = has_token(&class_attr, "pele-node");
        let is_edge = has_token(&class_attr, "pele-edge");

        if !is_node && !is_edge {
            pos = start + 3;
            continue;
        }

        let Some(group_end) = find_matching_g_end(svg, start) else {
            pos = start + 3;
            continue;
        };
        let inner = &svg[start + tag_end_rel + 1..group_end];
        let id = attr_value(open_tag, "data-id").unwrap_or_default();

        if is_node && !id.is_empty() {
            let (tx, ty) = parse_translate(attr_value(open_tag, "transform").as_deref().unwrap_or(""));
            if let Some((lx0, ly0, lx1, ly1)) = shape_bounds_in_fragment(inner) {
                let label = extract_text_content(inner);
                nodes.push(SvgNodeGeom {
                    id,
                    label,
                    min_x: lx0 + tx,
                    min_y: ly0 + ty,
                    max_x: lx1 + tx,
                    max_y: ly1 + ty,
                });
            }
        } else if is_edge
            && !id.is_empty()
            && let Some(d) = first_path_d(inner)
        {
            let pts = parse_svg_path_points(&d);
            if let Some((min_x, min_y, max_x, max_y)) = points_bounds(&pts) {
                edges.push(SvgEdgeGeom {
                    id,
                    min_x,
                    min_y,
                    max_x,
                    max_y,
                    points: pts,
                });
            }
        }

        pos = group_end + 4;
    }

    (nodes, edges)
}

fn find_matching_g_end(svg: &str, start: usize) -> Option<usize> {
    let mut depth = 0usize;
    let mut i = start;
    while i < svg.len() {
        let rest = &svg[i..];
        let next_open = rest
            .find("<g")
            .filter(|&o| rest.as_bytes().get(o + 2).is_some_and(|b| b.is_ascii_whitespace() || *b == b'>'));
        let next_close = rest.find("</g>");
        match (next_open, next_close) {
            (Some(o), Some(c)) if o < c => {
                depth += 1;
                i += o + 2;
            }
            (_, Some(c)) => {
                depth = depth.saturating_sub(1);
                if depth == 0 {
                    return Some(i + c);
                }
                i += c + 4;
            }
            _ => return None,
        }
    }
    None
}

fn has_token(classes: &str, target: &str) -> bool {
    classes.split_ascii_whitespace().any(|c| c == target)
}

fn attr_value(tag: &str, name: &str) -> Option<String> {
    let needle = format!(r#" {name}=""#);
    let idx = tag.find(&needle)? + needle.len();
    let end = tag[idx..].find('"')? + idx;
    Some(xml_unescape(&tag[idx..end]))
}

fn xml_unescape(s: &str) -> String {
    if !s.contains('&') {
        return s.to_owned();
    }
    s.replace("&quot;", "\"")
        .replace("&apos;", "'")
        .replace("&lt;", "<")
        .replace("&gt;", ">")
        .replace("&amp;", "&")
}

fn parse_translate(transform: &str) -> (f64, f64) {
    let Some(idx) = transform.find("translate(") else {
        return (0.0, 0.0);
    };
    let rest = &transform[idx + "translate(".len()..];
    let Some(end) = rest.find(')') else {
        return (0.0, 0.0);
    };
    let nums = parse_numbers(&rest[..end]);
    match nums.as_slice() {
        [x, y, ..] => (*x, *y),
        [x] => (*x, 0.0),
        _ => (0.0, 0.0),
    }
}

fn shape_bounds_in_fragment(frag: &str) -> Option<(f64, f64, f64, f64)> {
    let mut min_x = f64::INFINITY;
    let mut min_y = f64::INFINITY;
    let mut max_x = f64::NEG_INFINITY;
    let mut max_y = f64::NEG_INFINITY;
    let mut found = false;

    let mut extend = |x0: f64, y0: f64, x1: f64, y1: f64| {
        if x0.is_finite() && y0.is_finite() && x1.is_finite() && y1.is_finite() {
            min_x = min_x.min(x0.min(x1));
            min_y = min_y.min(y0.min(y1));
            max_x = max_x.max(x0.max(x1));
            max_y = max_y.max(y0.max(y1));
            found = true;
        }
    };

    for tag in iter_tags(frag) {
        if tag.starts_with("<rect ") {
            let x = attr_num(tag, "x").unwrap_or(0.0);
            let y = attr_num(tag, "y").unwrap_or(0.0);
            if let (Some(w), Some(h)) = (attr_num(tag, "width"), attr_num(tag, "height")) {
                extend(x, y, x + w, y + h);
            }
        } else if tag.starts_with("<circle ") {
            let cx = attr_num(tag, "cx").unwrap_or(0.0);
            let cy = attr_num(tag, "cy").unwrap_or(0.0);
            if let Some(r) = attr_num(tag, "r") {
                extend(cx - r, cy - r, cx + r, cy + r);
            }
        } else if tag.starts_with("<ellipse ") {
            let cx = attr_num(tag, "cx").unwrap_or(0.0);
            let cy = attr_num(tag, "cy").unwrap_or(0.0);
            if let (Some(rx), Some(ry)) = (attr_num(tag, "rx"), attr_num(tag, "ry")) {
                extend(cx - rx, cy - ry, cx + rx, cy + ry);
            }
        } else if tag.starts_with("<polygon ") {
            if let Some(pts_str) = attr_value(tag, "points") {
                let nums = parse_numbers(&pts_str);
                for pair in nums.as_chunks::<2>().0 {
                    extend(pair[0], pair[1], pair[0], pair[1]);
                }
            }
        } else if tag.starts_with("<path ")
            && let Some(d) = attr_value(tag, "d")
        {
            let pts = parse_svg_path_points(&d);
            if let Some((px0, py0, px1, py1)) = points_bounds(&pts) {
                extend(px0, py0, px1, py1);
            }
        }
    }

    found.then_some((min_x, min_y, max_x, max_y))
}

fn iter_tags(frag: &str) -> Vec<&str> {
    let mut tags = Vec::new();
    let mut pos = 0usize;
    while let Some(rel) = frag[pos..].find('<') {
        let start = pos + rel;
        let Some(end_rel) = frag[start..].find('>') else {
            break;
        };
        tags.push(&frag[start..=start + end_rel]);
        pos = start + end_rel + 1;
    }
    tags
}

fn attr_num(tag: &str, name: &str) -> Option<f64> {
    attr_value(tag, name)?.trim().parse::<f64>().ok()
}

fn first_path_d(frag: &str) -> Option<String> {
    for tag in iter_tags(frag) {
        if tag.starts_with("<path ")
            && let Some(d) = attr_value(tag, "d")
            && !d.is_empty()
        {
            return Some(d);
        }
    }
    None
}

fn parse_svg_path_points(d: &str) -> Vec<(f64, f64)> {
    let mut pts = Vec::new();
    let bytes = d.as_bytes();
    let mut i = 0usize;
    let mut cmd = b'M';
    let mut cx = 0.0_f64;
    let mut cy = 0.0_f64;

    while i < bytes.len() {
        while i < bytes.len() && (bytes[i].is_ascii_whitespace() || bytes[i] == b',') {
            i += 1;
        }
        if i >= bytes.len() {
            break;
        }
        if bytes[i].is_ascii_alphabetic() {
            cmd = bytes[i];
            i += 1;
            continue;
        }
        let Some((v1, next1)) = read_number(d, i) else {
            i += 1;
            continue;
        };
        i = next1;
        match cmd {
            b'H' => {
                cx = v1;
                pts.push((cx, cy));
            }
            b'h' => {
                cx += v1;
                pts.push((cx, cy));
            }
            b'V' => {
                cy = v1;
                pts.push((cx, cy));
            }
            b'v' => {
                cy += v1;
                pts.push((cx, cy));
            }
            b'M' | b'L' | b'T' => {
                if let Some((v2, next2)) = read_number(d, i) {
                    i = next2;
                    cx = v1;
                    cy = v2;
                    pts.push((cx, cy));
                    if cmd == b'M' {
                        cmd = b'L';
                    }
                }
            }
            b'm' | b'l' | b't' => {
                if let Some((v2, next2)) = read_number(d, i) {
                    i = next2;
                    cx += v1;
                    cy += v2;
                    pts.push((cx, cy));
                    if cmd == b'm' {
                        cmd = b'l';
                    }
                }
            }
            b'C' => {
                if let (Some((y1, i2)), Some((x2, i3)), Some((y2, i4)), Some((x, i5)), Some((y, i6))) = (
                    read_number(d, i),
                    read_number(d, i).and_then(|(_, n)| read_number(d, n)),
                    read_number(d, i).and_then(|(_, n)| read_number(d, n)).and_then(|(_, n)| read_number(d, n)),
                    read_number(d, i)
                        .and_then(|(_, n)| read_number(d, n))
                        .and_then(|(_, n)| read_number(d, n))
                        .and_then(|(_, n)| read_number(d, n)),
                    read_number(d, i)
                        .and_then(|(_, n)| read_number(d, n))
                        .and_then(|(_, n)| read_number(d, n))
                        .and_then(|(_, n)| read_number(d, n))
                        .and_then(|(_, n)| read_number(d, n)),
                ) {
                    let _ = (i2, i3, i4, i5);
                    i = i6;
                    let mid_x = 0.125 * cx + 0.375 * v1 + 0.375 * x2 + 0.125 * x;
                    let mid_y = 0.125 * cy + 0.375 * y1 + 0.375 * y2 + 0.125 * y;
                    pts.push((mid_x, mid_y));
                    cx = x;
                    cy = y;
                    pts.push((cx, cy));
                }
            }
            b'Q' | b'S' => {
                if let Some((_, n1)) = read_number(d, i)
                    && let Some((x, n2)) = read_number(d, n1)
                    && let Some((y, n3)) = read_number(d, n2)
                {
                    i = n3;
                    cx = x;
                    cy = y;
                    pts.push((cx, cy));
                }
            }
            b'A' => {
                if let Some((_, n1)) = read_number(d, i)
                    && let Some((_, n2)) = read_number(d, n1)
                    && let Some((_, n3)) = read_number(d, n2)
                    && let Some((_, n4)) = read_number(d, n3)
                    && let Some((x, n5)) = read_number(d, n4)
                    && let Some((y, n6)) = read_number(d, n5)
                {
                    i = n6;
                    cx = x;
                    cy = y;
                    pts.push((cx, cy));
                }
            }
            _ => {}
        }
    }

    pts
}

fn read_number(s: &str, mut start: usize) -> Option<(f64, usize)> {
    let bytes = s.as_bytes();
    while start < bytes.len() && (bytes[start].is_ascii_whitespace() || bytes[start] == b',') {
        start += 1;
    }
    if start >= bytes.len() {
        return None;
    }
    let mut end = start;
    if matches!(bytes[end], b'+' | b'-') {
        end += 1;
    }
    let mut has_digit = false;
    let mut has_dot = false;
    while end < bytes.len() {
        let b = bytes[end];
        if b.is_ascii_digit() {
            has_digit = true;
            end += 1;
        } else if b == b'.' && !has_dot {
            has_dot = true;
            end += 1;
        } else {
            break;
        }
    }
    if !has_digit {
        return None;
    }
    let val = s[start..end].parse::<f64>().ok()?;
    Some((val, end))
}

fn parse_numbers(s: &str) -> Vec<f64> {
    let mut out = Vec::new();
    let mut i = 0;
    while let Some((v, next)) = read_number(s, i) {
        out.push(v);
        i = next;
    }
    out
}

fn points_bounds(pts: &[(f64, f64)]) -> Option<(f64, f64, f64, f64)> {
    if pts.is_empty() {
        return None;
    }
    let mut min_x = f64::INFINITY;
    let mut min_y = f64::INFINITY;
    let mut max_x = f64::NEG_INFINITY;
    let mut max_y = f64::NEG_INFINITY;
    for &(x, y) in pts {
        min_x = min_x.min(x);
        min_y = min_y.min(y);
        max_x = max_x.max(x);
        max_y = max_y.max(y);
    }
    Some((min_x, min_y, max_x, max_y))
}

fn extract_text_content(frag: &str) -> String {
    let mut out = String::new();
    let mut in_tag = false;
    for ch in frag.chars() {
        match ch {
            '<' => in_tag = true,
            '>' => {
                in_tag = false;
                if !out.ends_with(' ') && !out.is_empty() {
                    out.push(' ');
                }
            }
            c if !in_tag => out.push(c),
            _ => {}
        }
    }
    xml_unescape(out.trim())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{RenderOptions, render};

    #[test]
    fn parses_issue_note_and_url_link_targets() {
        assert_eq!(parse_link_target("Fix #188"), Some(DiagramLinkTarget::Issue(188)));
        assert_eq!(
            parse_link_target("See [[note:doc_123|Spec Doc]]"),
            Some(DiagramLinkTarget::Note {
                id: "doc_123".to_owned(),
                alias: Some("Spec Doc".to_owned()),
            })
        );
        assert_eq!(
            parse_link_target("https://vibevalley.dev/docs"),
            Some(DiagramLinkTarget::Url("https://vibevalley.dev/docs".to_owned()))
        );
    }

    #[test]
    fn flowchart_hit_map_indexes_nodes_edges_and_connectivity() {
        let src = r#"flowchart LR
  A["Ingest #188"] --> B[Analyze]
  B --> C["Deliver [[note:n_42|Release Note]]"]
  click B "https://vibevalley.dev"
"#;
        let result = render(src, &RenderOptions::default()).expect("render flowchart");
        assert!(result.hit_map.nodes.len() >= 3);
        assert_eq!(result.hit_map.edges.len(), 2);

        let b_idx = result.hit_map.nodes.iter().position(|n| n.id == "B").expect("node B");
        let b_node = &result.hit_map.nodes[b_idx];
        assert_eq!(b_node.link_target, Some(DiagramLinkTarget::Url("https://vibevalley.dev/".to_owned())));
        assert_eq!(result.hit_map.hit_test_node(b_node.x + b_node.w * 0.5, b_node.y + b_node.h * 0.5), Some(b_idx));

        let a_node = result.hit_map.nodes.iter().find(|n| n.id == "A").expect("node A");
        assert_eq!(a_node.link_target, Some(DiagramLinkTarget::Issue(188)));

        let c_node = result.hit_map.nodes.iter().find(|n| n.id == "C").expect("node C");
        assert_eq!(
            c_node.link_target,
            Some(DiagramLinkTarget::Note {
                id: "n_42".to_owned(),
                alias: Some("Release Note".to_owned()),
            })
        );

        let conn = result.hit_map.transitive_connected("B");
        assert_eq!(conn.upstream_nodes.len(), 1);
        assert_eq!(conn.downstream_nodes.len(), 1);
        assert_eq!(conn.upstream_edges.len(), 1);
        assert_eq!(conn.downstream_edges.len(), 1);
    }
}
