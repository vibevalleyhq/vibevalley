use vibevalley_protocol::{
    CanvasFlowDirection, CanvasFlowEdgeInput, CanvasFlowNodeInput, CanvasFramePlacement, CanvasStickyCategory, JsNumber, NoteCanvasAddStickyRequest,
    NoteCanvasAllocateFrameRequest, NoteCanvasApplyTemplateRequest, NoteCanvasDrawFlowchartRequest, NoteCanvasPinImageRequest, WhiteboardMeetingTemplateId,
    WhiteboardTemplateMode,
};

use super::layout::{FRAME_GAP, FRAME_HEADER_H};
use super::template::{route_flowchart_zone, route_image_zone, route_sticky_zone};
use super::*;
use crate::collab::{CollabDoc, CommitMeta};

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
    let mut doc = BoardDoc::default();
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
    let again = allocate_frame(&mut doc, &frame_req("note_1", "Agent Frame 0", Some("frm_0"), None), "unused").expect("idempotent");
    assert_eq!(again.bounds, rects[0]);
    assert!(again.changed.is_empty());
}

#[test]
fn flowchart_auto_layout_places_nodes_inside_frame_with_bound_edges() {
    let mut doc = BoardDoc::default();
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
    assert_eq!(flow.created_ids.len(), 6);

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
    let mut board = BoardDoc::default();
    let alloc_a = allocate_frame(&mut board, &frame_req("n1", "Agent A", Some("frm_a"), Some((560.0, 320.0))), "frm_a").unwrap();
    let frm_a = alloc_a.frame_id;
    sync_canvas_patches_into_doc(&base_doc, &board, &alloc_a.changed).unwrap();
    base_doc.commit(&CommitMeta::user("user", None, 1)).unwrap();

    let snap = base_doc.export_snapshot().unwrap();
    let peer_a = CollabDoc::from_snapshot_with_peer(&snap, 10).unwrap();
    let peer_b = CollabDoc::from_snapshot_with_peer(&snap, 20).unwrap();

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

    let mut board_b = project_canvas_from_snapshot(&peer_b.project_snapshot()).unwrap();
    let m_img = pin_image(
        &mut board_b,
        &pin_req("n1", "asset/arch-mockup.png", Some("Architecture Mockup"), Some("img_1"), Some("frm_a")),
        "img_1",
    )
    .unwrap();
    sync_canvas_patches_into_doc(&peer_b, &board_b, &m_img.changed).unwrap();
    peer_b.commit(&CommitMeta::user("agent:b", None, 3)).unwrap();

    let upd_a = peer_a.export_snapshot().unwrap();
    let upd_b = peer_b.export_snapshot().unwrap();
    peer_a.import_bytes(&upd_b).unwrap();
    peer_b.import_bytes(&upd_a).unwrap();

    let (s1, s2, img_id) = (&m1.created_ids[0], &m2.created_ids[0], &m_img.created_ids[0]);
    let merged_a = project_canvas_from_snapshot(&peer_a.project_snapshot()).unwrap();
    let merged_b = project_canvas_from_snapshot(&peer_b.project_snapshot()).unwrap();
    assert_eq!(merged_a.elements, merged_b.elements);
    assert!(merged_a.contains_id(s1));
    assert!(merged_a.contains_id(s2));
    assert!(merged_a.contains_id(img_id));
    match &merged_a.element_str(s1).unwrap().kind {
        ElementKind::Shape { fill, badge, .. } => {
            assert_eq!(*fill, WbFill::Berry);
            assert_eq!(badge.as_deref(), Some("风险"));
        }
        other => panic!("expected shape for s1, got {other:?}"),
    }
    match &merged_a.element_str(s2).unwrap().kind {
        ElementKind::Shape { fill, badge, .. } => {
            assert_eq!(*fill, WbFill::Leaf);
            assert_eq!(badge.as_deref(), Some("结论"));
        }
        other => panic!("expected shape for s2, got {other:?}"),
    }
    assert!(matches!(merged_a.element_str(img_id).unwrap().kind, ElementKind::Image { .. }));
}

#[test]
fn expanding_frame_pushes_adjacent_sibling_frame_right_without_overlap() {
    let mut doc = BoardDoc::default();
    let f1 = allocate_frame(&mut doc, &frame_req("n1", "Frame 1", Some("frm_1"), Some((480.0, 320.0))), "frm_1").unwrap();
    let f2 = allocate_frame(&mut doc, &frame_req("n1", "Frame 2", Some("frm_2"), Some((480.0, 320.0))), "frm_2").unwrap();
    assert!(f2.bounds.x >= f1.bounds.right() + FRAME_GAP - 0.5);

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
    let mut doc = BoardDoc::default();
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

fn assert_zero_overlap(rects: &[Rect2], label: &str) {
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
        let mut doc = BoardDoc::default();
        let req = tpl_req("wb_tpl", template, WhiteboardTemplateMode::Apply);
        let res = apply_meeting_template(&mut doc, &req).expect("apply template");
        assert_eq!(res.frame_ids.len(), 4);
        assert_eq!(res.created_ids.len(), 8);
        assert!(res.moved_ids.is_empty());

        let frame_rects: Vec<Rect2> = res.frame_ids.iter().map(|id| doc.element_rect(id).expect("frame rect")).collect();
        assert_zero_overlap(&frame_rects, template.as_str());

        for (idx, fid) in res.frame_ids.iter().enumerate() {
            let children = doc.child_rects(fid);
            assert_eq!(children.len(), 1, "zone {idx} of {} should have 1 starter sticky", template.as_str());
            let frect = frame_rects[idx];
            assert!(children[0].x >= frect.x && children[0].right() <= frect.right());
            assert!(children[0].y >= frect.y + FRAME_HEADER_H && children[0].bottom() <= frect.bottom());
        }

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
        let mut doc = BoardDoc::default();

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
        assert!(!doc.contains_id("legacy_frm"), "legacy emptied frame should be cleaned up");

        let frame_rects: Vec<Rect2> = res.frame_ids.iter().map(|id| doc.element_rect(id).unwrap()).collect();
        assert_zero_overlap(&frame_rects, &format!("organize-frames-{}", template.as_str()));

        for (z, fid) in res.frame_ids.iter().enumerate() {
            let children = doc.child_rects(fid);
            assert_zero_overlap(&children, &format!("organize-children-{}-z{z}", template.as_str()));
            let fr = frame_rects[z];
            for c in children {
                assert!(c.x >= fr.x && c.right() <= fr.right() + 0.5);
                assert!(c.y >= fr.y + FRAME_HEADER_H && c.bottom() <= fr.bottom() + 0.5);
            }
        }

        let flow_frame = &res.frame_ids[route_flowchart_zone(template)];
        for id in ["fn_a", "fn_b", "fn_c", "e_ab", "e_bc"] {
            assert_eq!(
                doc.element_str(id).unwrap().parent_id.as_ref().map(ElementId::as_str),
                Some(flow_frame.as_str())
            );
        }
        match &doc.element_str("e_ab").unwrap().kind {
            ElementKind::Arrow {
                from: ArrowEndpoint::Bound { id: fid, .. },
                to: ArrowEndpoint::Bound { id: tid, .. },
                ..
            } => {
                assert_eq!(fid.0, "fn_a");
                assert_eq!(tid.0, "fn_b");
            }
            other => panic!("expected bound arrow, got {other:?}"),
        }
        let new_ab_dx = doc.element_rect("fn_b").unwrap().x - doc.element_rect("fn_a").unwrap().x;
        let new_bc_dx = doc.element_rect("fn_c").unwrap().x - doc.element_rect("fn_b").unwrap().x;
        assert!((new_ab_dx - orig_ab_dx).abs() < 0.2);
        assert!((new_bc_dx - orig_bc_dx).abs() < 0.2);

        for (el_id, cat) in [
            ("stk_topic", CanvasStickyCategory::Topic),
            ("stk_dec", CanvasStickyCategory::Decision),
            ("stk_risk", CanvasStickyCategory::Risk),
            ("stk_todo", CanvasStickyCategory::Todo),
        ] {
            assert_eq!(
                doc.element_str(el_id).unwrap().parent_id.as_ref().map(ElementId::as_str),
                Some(res.frame_ids[route_sticky_zone(template, cat)].as_str())
            );
        }
        assert_eq!(
            doc.element_str("img_wire").unwrap().parent_id.as_ref().map(ElementId::as_str),
            Some(res.frame_ids[route_image_zone(template)].as_str())
        );

        // Verify full structure/board.json round-trip through the single canonical codec.
        let encoded = encode_board_json(&doc).expect("encode board.json");
        let reparsed = parse_board_json(&encoded).expect("reparse board.json");
        assert_eq!(reparsed.elements.len(), doc.elements.len());
    }
}

#[test]
fn regression_concurrent_user_and_agent_canvas_patches_lose_zero_elements() {
    let base_doc = CollabDoc::with_peer_id(1).unwrap();
    let mut base_board = BoardDoc::default();
    let alloc = allocate_frame(
        &mut base_board,
        &frame_req("n1", "Shared Canvas", Some("frm_shared"), Some((960.0, 640.0))),
        "frm_shared",
    )
    .unwrap();
    sync_canvas_patches_into_doc(&base_doc, &base_board, &alloc.changed).unwrap();
    base_doc.commit(&CommitMeta::user("user", None, 1)).unwrap();

    let snap = base_doc.export_snapshot().unwrap();
    let user_peer = CollabDoc::from_snapshot_with_peer(&snap, 101).unwrap();
    let agent_peer = CollabDoc::from_snapshot_with_peer(&snap, 202).unwrap();

    let mut user_board = project_canvas_from_snapshot(&user_peer.project_snapshot()).unwrap();
    let mut agent_board = project_canvas_from_snapshot(&agent_peer.project_snapshot()).unwrap();

    for i in 0..50 {
        let uid = format!("u_{i}");
        let m_user = add_sticky(
            &mut user_board,
            &sticky_req(
                "n1",
                CanvasStickyCategory::Topic,
                &format!("User note {i}"),
                None,
                Some(&uid),
                Some("frm_shared"),
            ),
            &uid,
        )
        .unwrap();
        sync_canvas_patches_into_doc(&user_peer, &user_board, &m_user.changed).unwrap();
        user_peer.commit(&CommitMeta::user("user", None, 10 + i as i64)).unwrap();

        let aid = format!("a_{i}");
        let m_agent = add_sticky(
            &mut agent_board,
            &sticky_req(
                "n1",
                CanvasStickyCategory::Decision,
                &format!("Agent note {i}"),
                None,
                Some(&aid),
                Some("frm_shared"),
            ),
            &aid,
        )
        .unwrap();
        sync_canvas_patches_into_doc(&agent_peer, &agent_board, &m_agent.changed).unwrap();
        agent_peer.commit(&CommitMeta::user("agent:worker", None, 100 + i as i64)).unwrap();
    }

    let user_bytes = user_peer.export_snapshot().unwrap();
    let agent_bytes = agent_peer.export_snapshot().unwrap();
    user_peer.import_bytes(&agent_bytes).unwrap();
    agent_peer.import_bytes(&user_bytes).unwrap();

    let merged_user = project_canvas_from_snapshot(&user_peer.project_snapshot()).unwrap();
    let merged_agent = project_canvas_from_snapshot(&agent_peer.project_snapshot()).unwrap();
    assert_eq!(merged_user.elements.len(), merged_agent.elements.len());
    for i in 0..50 {
        assert!(merged_user.contains_id(&format!("u_{i}")), "user element u_{i} must survive CRDT merge");
        assert!(merged_user.contains_id(&format!("a_{i}")), "agent element a_{i} must survive CRDT merge");
    }
}
