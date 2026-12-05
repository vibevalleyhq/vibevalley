//! Curated 4-zone meeting templates (`apply`) and freeform board semantic
//! reorganization (`organize`) directly on typed [`BoardDoc`].

use std::collections::{HashMap, HashSet, VecDeque};

use serde_json::Value;
use vibevalley_protocol::{CanvasStickyCategory, NoteCanvasApplyTemplateRequest, WhiteboardMeetingTemplateId, WhiteboardTemplateMode};

use super::layout::{
    DEFAULT_FRAME_H, DEFAULT_FRAME_W, DEFAULT_STICKY_H, DEFAULT_STICKY_W, ElementPatch, FLOW_ROW_GAP, FRAME_GAP, FRAME_HEADER_H, FRAME_PAD, ITEM_GAP, ORIGIN_X,
    ORIGIN_Y, build_frame_record, build_sticky_record, element_patch, round1, upsert_and_patch,
};
use super::model::{ArrowEndpoint, BoardDoc, ElementId, ElementKind, Rect2, TextVariant};
use super::summary::{infer_sticky_category, is_sticky_element};

/// Result of applying or organizing a board with a curated 4-zone meeting template.
#[derive(Debug, Clone)]
pub struct AppliedTemplate {
    pub template: WhiteboardMeetingTemplateId,
    pub mode: WhiteboardTemplateMode,
    pub frame_ids: Vec<String>,
    pub created_ids: Vec<String>,
    pub moved_ids: Vec<String>,
    pub bounds: Rect2,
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

fn template_frame_id(template: WhiteboardMeetingTemplateId, slot: &str) -> String {
    format!("tpl_{}_{}", template.as_str(), slot)
}

fn template_starter_id(template: WhiteboardMeetingTemplateId, slot: &str) -> String {
    format!("tpl_{}_{}_guide", template.as_str(), slot)
}

fn union_rects(rects: &[Rect2]) -> Rect2 {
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
        return Rect2::new(ORIGIN_X, ORIGIN_Y, DEFAULT_FRAME_W, DEFAULT_FRAME_H);
    }
    Rect2::new(round1(min_x), round1(min_y), round1(max_x - min_x), round1(max_y - min_y))
}

fn compute_grid_rects(origin_x: f64, origin_y: f64, sizes: [(f64, f64); 4]) -> [Rect2; 4] {
    let row1_h = sizes[0].1.max(sizes[1].1);
    let row2_h = sizes[2].1.max(sizes[3].1);
    let row1_w = sizes[0].0 + FRAME_GAP + sizes[1].0;
    let row2_w = sizes[2].0 + FRAME_GAP + sizes[3].0;
    let grid_w = row1_w.max(row2_w);

    let r0 = Rect2::new(round1(origin_x), round1(origin_y), round1(sizes[0].0), round1(row1_h));
    let r1 = Rect2::new(
        round1(origin_x + sizes[0].0 + FRAME_GAP),
        round1(origin_y),
        round1((grid_w - sizes[0].0 - FRAME_GAP).max(sizes[1].0)),
        round1(row1_h),
    );
    let row2_y = round1(origin_y + row1_h + FRAME_GAP);
    let r2 = Rect2::new(round1(origin_x), row2_y, round1(sizes[2].0), round1(row2_h));
    let r3 = Rect2::new(
        round1(origin_x + sizes[2].0 + FRAME_GAP),
        row2_y,
        round1((grid_w - sizes[2].0 - FRAME_GAP).max(sizes[3].0)),
        round1(row2_h),
    );
    [r0, r1, r2, r3]
}

pub(super) fn route_sticky_zone(template: WhiteboardMeetingTemplateId, category: CanvasStickyCategory) -> usize {
    let idx = match category {
        CanvasStickyCategory::Topic => 0,
        CanvasStickyCategory::Decision => 1,
        CanvasStickyCategory::Risk => 2,
        CanvasStickyCategory::Todo => 3,
    };
    meeting_template_spec(template).sticky_zones[idx]
}

pub(super) fn route_flowchart_zone(_template: WhiteboardMeetingTemplateId) -> usize {
    1
}

pub(super) fn route_image_zone(template: WhiteboardMeetingTemplateId) -> usize {
    meeting_template_spec(template).image_zone
}

enum OrganizeBlock {
    Cluster { members: Vec<(String, Rect2)>, bbox_w: f64, bbox_h: f64 },
    Single { id: String, w: f64, h: f64 },
}

/// Applies a curated 4-zone meeting template (`apply`) or reorganizes an existing
/// freeform whiteboard into the template's 4 semantic zones (`organize`).
pub fn apply_meeting_template(doc: &mut BoardDoc, req: &NoteCanvasApplyTemplateRequest) -> Result<AppliedTemplate, String> {
    let template = req.template;
    let mode = req.mode.unwrap_or_default();
    let zones = &meeting_template_spec(template).zones;
    let frame_ids: Vec<String> = zones.iter().map(|z| template_frame_id(template, z.slot)).collect();

    match mode {
        WhiteboardTemplateMode::Apply => apply_template_fresh(doc, template, zones, &frame_ids),
        WhiteboardTemplateMode::Organize => organize_board_into_template(doc, template, zones, &frame_ids),
    }
}

fn apply_template_fresh(
    doc: &mut BoardDoc,
    template: WhiteboardMeetingTemplateId,
    zones: &[TemplateZoneSpec; 4],
    frame_ids: &[String],
) -> Result<AppliedTemplate, String> {
    let frame_id_set: HashSet<&str> = frame_ids.iter().map(String::as_str).collect();
    let existing_template_rects: Vec<Rect2> = frame_ids.iter().filter_map(|id| doc.element_rect(id)).collect();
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

    let other_rects: Vec<Rect2> = doc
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
            let el = build_frame_record(fid, spec.title, spec.fill, rects[idx]);
            upsert_and_patch(doc, el, &mut changed);
            created_ids.push(fid.clone());
            rects[idx]
        };

        let starter_id = template_starter_id(template, spec.slot);
        if !doc.contains_id(&starter_id) && doc.child_rects(fid).is_empty() {
            let sticky_rect = Rect2::new(
                round1(frect.x + FRAME_PAD),
                round1(frect.y + FRAME_HEADER_H + FRAME_PAD),
                DEFAULT_STICKY_W,
                DEFAULT_STICKY_H,
            );
            let el = build_sticky_record(
                &starter_id,
                Some(fid),
                spec.starter_category,
                spec.starter_title,
                Some(spec.starter_body),
                sticky_rect,
            );
            upsert_and_patch(doc, el, &mut changed);
            created_ids.push(starter_id);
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
    doc: &mut BoardDoc,
    template: WhiteboardMeetingTemplateId,
    zones: &[TemplateZoneSpec; 4],
    frame_ids: &[String],
) -> Result<AppliedTemplate, String> {
    let frame_id_set: HashSet<&str> = frame_ids.iter().map(String::as_str).collect();

    let mut arrows: Vec<(String, String, String)> = Vec::new();
    let mut adj: HashMap<String, Vec<String>> = HashMap::new();
    let mut arrow_endpoints: HashSet<String> = HashSet::new();

    for el in &doc.elements {
        if let ElementKind::Arrow { from, to, .. } = &el.kind {
            let from_id = match from {
                ArrowEndpoint::Bound { id, .. } => id.0.trim().to_owned(),
                ArrowEndpoint::Free(_) => String::new(),
            };
            let to_id = match to {
                ArrowEndpoint::Bound { id, .. } => id.0.trim().to_owned(),
                ArrowEndpoint::Free(_) => String::new(),
            };
            if !from_id.is_empty() && !to_id.is_empty() && doc.contains_id(&from_id) && doc.contains_id(&to_id) {
                adj.entry(from_id.clone()).or_default().push(to_id.clone());
                adj.entry(to_id.clone()).or_default().push(from_id.clone());
                arrow_endpoints.insert(from_id.clone());
                arrow_endpoints.insert(to_id.clone());
            }
            arrows.push((el.id.0.clone(), from_id, to_id));
        }
    }

    let mut zone_blocks: [Vec<OrganizeBlock>; 4] = [Vec::new(), Vec::new(), Vec::new(), Vec::new()];
    let mut visited_cluster: HashSet<String> = HashSet::new();
    let mut old_containers: Vec<String> = Vec::new();
    let all_ids: Vec<String> = doc.elements.iter().map(|e| e.id.0.clone()).collect();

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
            let normalized: Vec<(String, Rect2)> = members
                .into_iter()
                .map(|(cid, r)| (cid, Rect2::new(round1(r.x - min_x), round1(r.y - min_y), r.w, r.h)))
                .collect();
            zone_blocks[route_flowchart_zone(template)].push(OrganizeBlock::Cluster {
                members: normalized,
                bbox_w: round1(max_x - min_x),
                bbox_h: round1(max_y - min_y),
            });
        }
    }

    let mut title_banners: Vec<(String, Rect2)> = Vec::new();
    for id in &all_ids {
        if visited_cluster.contains(id) {
            continue;
        }
        let Some(el) = doc.element_str(id) else { continue };
        if el.is_arrow() {
            continue;
        }
        if el.is_container() {
            if !frame_id_set.contains(id.as_str()) {
                old_containers.push(id.clone());
            }
            continue;
        }
        let Some(r) = el.rect() else { continue };
        if matches!(
            el.kind,
            ElementKind::Text {
                variant: TextVariant::Title,
                ..
            }
        ) {
            title_banners.push((id.clone(), r));
            continue;
        }
        let target_zone = match &el.kind {
            ElementKind::Image { .. } => route_image_zone(template),
            ElementKind::Shape { .. } if is_sticky_element(el) => route_sticky_zone(template, infer_sticky_category(el)),
            _ => route_flowchart_zone(template),
        };
        zone_blocks[target_zone].push(OrganizeBlock::Single {
            id: id.clone(),
            w: r.w,
            h: r.h,
        });
    }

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
                        zone_placements[z].push((mid.clone(), round1(cursor_x + rel_r.x), round1(cursor_y + rel_r.y)));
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

    let mut grid_origin_y = ORIGIN_Y;
    let mut created_ids = Vec::new();
    let mut moved_ids = Vec::new();
    let mut changed = Vec::new();
    let mut node_new_frame: HashMap<String, String> = HashMap::new();

    if !title_banners.is_empty() {
        let mut banner_y = 24.0;
        for (bid, brect) in &title_banners {
            if let Some(el) = doc.element_str_mut(bid) {
                el.set_bounds(Rect2::new(ORIGIN_X, round1(banner_y), brect.w, brect.h));
                el.parent_id = None;
                changed.push(element_patch(el));
                moved_ids.push(bid.clone());
            }
            banner_y = round1(banner_y + brect.h + 20.0);
        }
        grid_origin_y = grid_origin_y.max(round1(banner_y + 12.0));
    }

    let frame_rects = compute_grid_rects(ORIGIN_X, grid_origin_y, zone_sizes);

    for (z, spec) in zones.iter().enumerate() {
        let fid = &frame_ids[z];
        let existed = doc.contains_id(fid);
        let el = build_frame_record(fid, spec.title, spec.fill, frame_rects[z]);
        upsert_and_patch(doc, el, &mut changed);
        if !existed {
            created_ids.push(fid.clone());
        }
    }

    for (z, placements) in zone_placements.iter().enumerate() {
        let fid = &frame_ids[z];
        let frect = frame_rects[z];
        for (el_id, rel_x, rel_y) in placements {
            if let Some(el) = doc.element_str_mut(el_id)
                && let Some(r) = el.rect()
            {
                el.set_bounds(Rect2::new(round1(frect.x + *rel_x), round1(frect.y + *rel_y), r.w, r.h));
                el.parent_id = Some(ElementId::new(fid.clone()));
                changed.push(element_patch(el));
                moved_ids.push(el_id.clone());
                node_new_frame.insert(el_id.clone(), fid.clone());
            }
        }
    }

    for (arrow_id, from_id, _to_id) in arrows {
        if let Some(target_fid) = node_new_frame.get(&from_id)
            && let Some(el) = doc.element_str_mut(&arrow_id)
        {
            el.parent_id = Some(ElementId::new(target_fid.clone()));
            changed.push(element_patch(el));
            moved_ids.push(arrow_id);
        }
    }

    for old_id in old_containers {
        if doc.remove_element(&old_id).is_some() {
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
