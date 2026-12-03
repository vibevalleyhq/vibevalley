use std::cell::RefCell;
use std::collections::{BTreeSet, HashSet};
use std::sync::{Arc, LazyLock};

use crate::support::TestHarness;
use nsh_core::canvas::{CanvasOp, PathOp};
use nsh_core::element::Root;
use nsh_core::prelude::*;
use nsh_core::{EventKind, EventPayload};
use resvg::tiny_skia;
use vibevalley_rich::engine::canvas::Canvas;
use vibevalley_rich::engine::whiteboard::{
    BoardAction, BoardDoc, Camera, ElementId, ElementKind, ElementRecord, FramePaintInput, GridStyle, InkMode, LayerPaintInput, MilestoneKind, Modifiers,
    Point2, PointerButton, PointerInput, Presence, PresenceColor, PresenceKind, PresenceViewport, Rect2, ShapeKind, SnapAxis, SnapGuide, StrokePoint,
    StrokeStyle, TemplateCopy, TemplateKind, TextAlign, TextVariant, TimelineMilestone, Tool, WbFill, WhiteboardController, WhiteboardEntry,
    WhiteboardEntryKind, WhiteboardPalette, build_export_painter, build_template_doc, encode_element_json, export_json, export_json_canvas, export_svg,
    import_json_canvas, paint_board_frame, paint_grid, paint_minimap, paint_overlay_layer, paint_static_layer,
};
use vibevalley_rich::{
    VvWhiteboardBatchEvent, VvWhiteboardChatEvent, VvWhiteboardCursorEvent, VvWhiteboardExportEvent, VvWhiteboardPresence, VvWhiteboardPresenceViewport,
    VvWhiteboardViewportEvent, vv_whiteboard,
};

static SYSTEM_FONTS: LazyLock<Arc<usvg::fontdb::Database>> = LazyLock::new(|| {
    let mut db = usvg::fontdb::Database::new();
    for path in [
        "/System/Library/Fonts/HelveticaNeue.ttc",
        "/System/Library/Fonts/Hiragino Sans GB.ttc",
        "/System/Library/Fonts/STHeiti Medium.ttc",
        "/System/Library/Fonts/Supplemental/Georgia.ttf",
        "/System/Library/Fonts/Supplemental/Songti.ttc",
    ] {
        let _ = db.load_font_file(path);
    }
    if db.is_empty() {
        db.load_system_fonts();
    }
    Arc::new(db)
});

fn render_svg_to_pixmap(svg: &str, scale: f32) -> (u32, u32, usize, tiny_skia::Pixmap) {
    let xml = roxmltree::Document::parse(svg).expect("SVG must be well-formed XML");
    assert_eq!(xml.root_element().tag_name().name(), "svg");
    assert!(
        !xml.descendants().any(|n| n.tag_name().name().eq_ignore_ascii_case("foreignObject")),
        "SVG export must never emit <foreignObject>"
    );
    assert!(!svg.contains("var("), "SVG export must resolve all theme tokens cleanly without CSS var()");

    let mut opts = usvg::Options {
        fontdb: SYSTEM_FONTS.clone(),
        ..usvg::Options::default()
    };
    opts.font_family = "PingFang SC".to_owned();

    let tree = usvg::Tree::from_str(svg, &opts).expect("usvg must parse exported whiteboard SVG");
    let sz = tree.size();
    let pw = ((sz.width() * scale).ceil() as u32).max(1);
    let ph = ((sz.height() * scale).ceil() as u32).max(1);
    let mut pixmap = tiny_skia::Pixmap::new(pw, ph).expect("allocate pixmap");
    resvg::render(&tree, tiny_skia::Transform::from_scale(scale, scale), &mut pixmap.as_mut());

    let mut distinct = HashSet::new();
    for px in pixmap.pixels() {
        distinct.insert((px.red(), px.green(), px.blue(), px.alpha()));
    }
    (pw, ph, distinct.len(), pixmap)
}

#[test]
fn painter_static_overlay_and_minimap_cover_all_templates_and_nodes() {
    for kind in TemplateKind::ALL {
        for (lang_name, copy) in [("zh", TemplateCopy::zh()), ("en", TemplateCopy::en())] {
            let doc = build_template_doc(kind, &copy);
            let mut ctrl = WhiteboardController::new(doc);
            ctrl.set_viewport_size(1280.0, 800.0);

            if let Some(first_id) = ctrl.doc.elements.first().map(|e| e.id.clone()) {
                ctrl.selection = vec![first_id];
            }
            ctrl.active_guides = vec![
                SnapGuide::Align {
                    axis: SnapAxis::X,
                    coord: 240.0,
                    span_min: 100.0,
                    span_max: 420.0,
                },
                SnapGuide::Spacing {
                    axis: SnapAxis::X,
                    cross_coord: 220.0,
                    start: 220.0,
                    end: 260.0,
                    gap: 40.0,
                },
            ];

            let hidden = BTreeSet::new();
            let static_light = paint_static_layer(&LayerPaintInput {
                doc: &ctrl.doc,
                index: &ctrl.spatial,
                lookup: &ctrl.lookup,
                camera: ctrl.camera,
                viewport_size: (1280.0, 800.0),
                selection: &ctrl.selection,
                editing_id: None,
                dark: false,
                anim_hidden_ids: &hidden,
            });
            assert!(!static_light.ops.is_empty(), "{kind:?} {lang_name} static ops non-empty");
            assert!(
                static_light
                    .nodes
                    .iter()
                    .any(|n| n.test_id.as_deref().is_some_and(|id| id.starts_with("wb-el-"))),
                "{kind:?} {lang_name} emits wb-el-* CanvasNodes"
            );

            // Overlay while ink drawing is active + guides + selection handles + presences.
            ctrl.set_tool(Tool::Pen);
            ctrl.handle_pointer_down(PointerInput {
                screen_pos: Point2::new(260.0, 260.0),
                clicks: 1,
                button: PointerButton::Primary,
                modifiers: Modifiers::default(),
                pressure: 0.75,
            });
            ctrl.handle_pointer_move(PointerInput {
                screen_pos: Point2::new(340.0, 290.0),
                clicks: 1,
                button: PointerButton::Primary,
                modifiers: Modifiers::default(),
                pressure: 0.9,
            });
            let overlay = paint_overlay_layer(&ctrl, (1280.0, 800.0), true);
            assert!(!overlay.ops.is_empty(), "{kind:?} {lang_name} overlay ops non-empty");

            let minimap = paint_minimap(&ctrl.doc, &ctrl.lookup, ctrl.camera, (1280.0, 800.0), (168.0, 108.0), false);
            assert!(!minimap.ops.is_empty(), "{kind:?} {lang_name} minimap ops non-empty");
        }
    }
}

#[test]
fn svg_export_and_raster_all_templates_and_all_primitives_light_and_dark() {
    for kind in TemplateKind::ALL {
        let doc = build_template_doc(kind, &TemplateCopy::en());
        let light_svg = export_svg(&doc, false);
        let dark_svg = export_svg(&doc, true);
        let (lw, lh, l_colors, l_pix) = render_svg_to_pixmap(&light_svg, 1.0);
        let (dw, dh, d_colors, d_pix) = render_svg_to_pixmap(&dark_svg, 1.0);
        assert_eq!((lw, lh), (dw, dh));
        assert!(lw > 300 && lh > 200);
        assert!(l_colors >= 12, "{kind:?} light must contain rich distinct colors (got {l_colors})");
        assert!(d_colors >= 12, "{kind:?} dark must contain rich distinct colors (got {d_colors})");
        assert_ne!(l_pix.pixel(2, 2), d_pix.pixel(2, 2), "Light & Dark page backgrounds must differ");

        let (painter, ew, eh) = build_export_painter(&doc, false);
        assert!(ew > 300.0 && eh > 200.0);
        assert!(!painter.finish().ops.is_empty());
    }

    // Showcase doc exercising Timeline + CJK copy + Pen + Highlighter + Table + Claim + Diamond + Cylinder + Sticky + Presences.
    let mut doc = build_template_doc(TemplateKind::Timeline, &TemplateCopy::zh());
    doc.elements.push(ElementRecord::new(
        "extra-ink-pen",
        ElementKind::Path {
            points: vec![
                StrokePoint::new(476.0, 324.0, 0.4),
                StrokePoint::new(506.0, 314.0, 0.8),
                StrokePoint::new(538.0, 326.0, 0.9),
                StrokePoint::new(568.0, 316.0, 0.5),
            ],
            stroke: "#a83a2c".to_owned(),
            stroke_width: 3.5,
            mode: InkMode::Pen,
        },
    ));
    doc.elements.push(ElementRecord::new(
        "extra-ink-hl",
        ElementKind::Path {
            points: vec![StrokePoint::new(492.0, 404.0, 0.7), StrokePoint::new(660.0, 404.0, 0.7)],
            stroke: "#e5a93c".to_owned(),
            stroke_width: 14.0,
            mode: InkMode::Highlighter,
        },
    ));

    let light_svg = export_svg(&doc, false);
    let dark_svg = export_svg(&doc, true);
    let (_, _, l_colors, light_pix) = render_svg_to_pixmap(&light_svg, 2.0);
    let (_, _, d_colors, dark_pix) = render_svg_to_pixmap(&dark_svg, 2.0);
    assert!(l_colors >= 20);
    assert!(d_colors >= 20);

    // Also test a kitchen-sink geometric doc (Claim, Sticky, Diamond, Cylinder, Ellipse, Triangle, Table).
    let mut shapes_doc = BoardDoc::new("Shapes Showcase");
    shapes_doc.elements.extend([
        ElementRecord::new(
            "claim-1",
            ElementKind::Claim {
                x: 40.0,
                y: 40.0,
                w: 360.0,
                h: 200.0,
                label: "Agent editing zone".to_owned(),
                agent_id: Some("orchestrator".to_owned()),
                status: Some("active".to_owned()),
            },
        ),
        ElementRecord::new(
            "sticky-1",
            ElementKind::Shape {
                x: 60.0,
                y: 80.0,
                w: 150.0,
                h: 110.0,
                shape: ShapeKind::Sticky,
                title: "Sticky".to_owned(),
                body: "Folded corner".to_owned(),
                fill: WbFill::Sun,
                stroke: None,
                stroke_style: StrokeStyle::Solid,
                corner_radius: None,
                sticker: None,
                sticker_svg: None,
                badge: Some("NEW".to_owned()),
                align: TextAlign::Left,
            },
        ),
        ElementRecord::new(
            "dia-1",
            ElementKind::Shape {
                x: 240.0,
                y: 80.0,
                w: 130.0,
                h: 90.0,
                shape: ShapeKind::Diamond,
                title: "Ready?".to_owned(),
                body: String::new(),
                fill: WbFill::Water,
                stroke: None,
                stroke_style: StrokeStyle::Dashed,
                corner_radius: None,
                sticker: None,
                sticker_svg: None,
                badge: None,
                align: TextAlign::Center,
            },
        ),
        ElementRecord::new(
            "cyl-1",
            ElementKind::Shape {
                x: 430.0,
                y: 80.0,
                w: 130.0,
                h: 100.0,
                shape: ShapeKind::Cylinder,
                title: "SQLite".to_owned(),
                body: "entries".to_owned(),
                fill: WbFill::Lavender,
                stroke: None,
                stroke_style: StrokeStyle::Solid,
                corner_radius: None,
                sticker: None,
                sticker_svg: None,
                badge: None,
                align: TextAlign::Center,
            },
        ),
        ElementRecord::new(
            "tri-1",
            ElementKind::Shape {
                x: 590.0,
                y: 80.0,
                w: 120.0,
                h: 100.0,
                shape: ShapeKind::Triangle,
                title: "Delta".to_owned(),
                body: String::new(),
                fill: WbFill::Leaf,
                stroke: None,
                stroke_style: StrokeStyle::Solid,
                corner_radius: None,
                sticker: None,
                sticker_svg: None,
                badge: None,
                align: TextAlign::Center,
            },
        ),
        ElementRecord::new(
            "tbl-1",
            ElementKind::Table {
                x: 40.0,
                y: 270.0,
                w: 440.0,
                h: 150.0,
                headers: vec!["Layer".to_owned(), "Tech".to_owned()],
                rows: vec![
                    vec!["Engine".to_owned(), "Pure Rust".to_owned()],
                    vec!["Canvas".to_owned(), "nsh_core Painter".to_owned()],
                ],
                fill: WbFill::Default,
            },
        ),
    ]);
    shapes_doc.presences.push(Presence {
        id: "w1".to_owned(),
        name: "Teammate".to_owned(),
        color: PresenceColor::Teal,
        x: 500.0,
        y: 260.0,
        status: None,
        selected_ids: vec![ElementId::new("tbl-1")],
        rev: 1,
        ..Presence::default()
    });
    shapes_doc.presences.push(Presence {
        id: "agent-hl".to_owned(),
        name: "Planner".to_owned(),
        color: PresenceColor::Blue,
        custom_color: Some("#3b82f6".to_owned()),
        kind: PresenceKind::Highlight,
        x: 520.0,
        y: 270.0,
        w: Some(220.0),
        h: Some(130.0),
        status: Some("排版中".to_owned()),
        viewport: Some(PresenceViewport {
            x: 40.0,
            y: 40.0,
            w: 720.0,
            h: 420.0,
            zoom: Some(1.0),
        }),
        updated_at: Some(1_732_000_000_000),
        has_cursor: true,
        ..Presence::default()
    });
    let shapes_svg = export_svg(&shapes_doc, false);
    let (_, _, s_colors, _) = render_svg_to_pixmap(&shapes_svg, 1.0);
    assert!(s_colors >= 15);

    if std::env::var_os("VV_DUMP_WB_PNG").is_some() {
        // Also dump Workshop (EN/ZH Light + Dark) and Timeline PNGs so we can visually inspect both modes.
        let _ = light_pix.save_png("/tmp/vv-rust-wb-timeline-zh-light.png");
        let _ = dark_pix.save_png("/tmp/vv-rust-wb-timeline-zh-dark.png");

        let en_doc = build_template_doc(TemplateKind::Timeline, &TemplateCopy::en());
        let (_, _, _, en_pix) = render_svg_to_pixmap(&export_svg(&en_doc, false), 2.0);
        let _ = en_pix.save_png("/tmp/vv-rust-wb-timeline-en-light.png");

        let ws_en = build_template_doc(TemplateKind::Workshop, &TemplateCopy::en());
        let (_, _, _, ws_en_light_pix) = render_svg_to_pixmap(&export_svg(&ws_en, false), 2.0);
        let _ = ws_en_light_pix.save_png("/tmp/vv-rust-wb-workshop-en-light.png");

        let ws_zh = build_template_doc(TemplateKind::Workshop, &TemplateCopy::zh());
        let (_, _, _, ws_zh_light_pix) = render_svg_to_pixmap(&export_svg(&ws_zh, false), 2.0);
        let (_, _, _, ws_zh_dark_pix) = render_svg_to_pixmap(&export_svg(&ws_zh, true), 2.0);
        let _ = ws_zh_light_pix.save_png("/tmp/vv-rust-wb-workshop-zh-light.png");
        let _ = ws_zh_dark_pix.save_png("/tmp/vv-rust-wb-workshop-zh-dark.png");
    }

    let _ = BoardAction::ResetZoom;
    let _ = Rect2::ZERO;
}

#[test]
fn json_and_json_canvas_export_validate_and_roundtrip() {
    let doc = build_template_doc(TemplateKind::Architecture, &TemplateCopy::en());
    let json = export_json(&doc).expect("export_json succeeds");
    assert!(json.contains("\"elements\""));
    assert!(json.contains("VvWhiteboard"));

    let jc_str = export_json_canvas(&doc).expect("export_json_canvas succeeds");
    let canvas = Canvas::from_json_str(&jc_str).expect("exported JSON Canvas 1.0 passes strict spec validation");
    assert!(!canvas.nodes.is_empty());
    assert!(!canvas.edges.is_empty());

    let reimported = import_json_canvas(&canvas, "Reimported");
    assert!(reimported.elements.len() >= canvas.nodes.len() + canvas.edges.len());
}

#[derive(Default)]
struct RecordedWbEvents {
    batches: Vec<String>,
    exports: Vec<VvWhiteboardExportEvent>,
    chats: Vec<String>,
    cursors: Vec<VvWhiteboardCursorEvent>,
    viewports: Vec<VvWhiteboardViewportEvent>,
}

/// The `structure/board.json` text the desktop would hand `VvWhiteboard` for these store entries, elements in entry order.
fn board_json_of(entries: &[WhiteboardEntry]) -> String {
    let mut head = String::new();
    let mut elements = Vec::new();
    for entry in entries {
        let Some(value) = entry.value.as_deref() else { continue };
        if entry.path == "board/meta" {
            let meta: serde_json::Value = serde_json::from_str(value).expect("meta json");
            for key in ["grid", "viewport"] {
                if let Some(v) = meta.get(key) {
                    head.push_str(&format!("{}:{},", serde_json::to_string(key).expect("key"), v));
                }
            }
        } else if let Some(id) = entry.path.strip_prefix("elements/") {
            elements.push(format!("{}:{value}", serde_json::to_string(id).expect("id")));
        }
    }
    format!("{{{head}\"elements\":{{{}}}}}", elements.join(","))
}

thread_local! {
    static WB_EVENTS: RefCell<RecordedWbEvents> = RefCell::new(RecordedWbEvents::default());
    static WB_SEED_JSON: RefCell<String> = const { RefCell::new(String::new()) };
    static WB_PRESENCES: RefCell<Vec<VvWhiteboardPresence>> = const { RefCell::new(Vec::new()) };
    static WB_COLLAB_UPDATES: RefCell<Vec<(String, String)>> = const { RefCell::new(Vec::new()) };
    static WB_REMOTE_COLLAB_B64: RefCell<String> = const { RefCell::new(String::new()) };
}

#[component]
fn WhiteboardTestRoot() -> impl IntoElement {
    let board_json = WB_SEED_JSON.with(|s| s.borrow().clone());
    let presences = WB_PRESENCES.with(|s| s.borrow().clone());
    let collab_update_b64 = WB_REMOTE_COLLAB_B64.with(|s| s.borrow().clone());
    vv_whiteboard()
        .board_json(board_json)
        .presences(presences)
        .collab_update_b64(collab_update_b64)
        .title("产品发布时间线")
        .locale("zh")
        .on_batch(|ev: &VvWhiteboardBatchEvent| {
            let writes_json = serde_json::to_string(
                &ev.writes
                    .iter()
                    .map(|w| {
                        serde_json::json!({
                            "op": w.op.as_str(),
                            "path": w.path.as_str(),
                            "kind": w.kind.as_deref(),
                            "value": w.value.as_deref(),
                            "from": w.from.as_deref(),
                            "mime": w.mime.as_deref(),
                            "ifRev": w.if_rev,
                        })
                    })
                    .collect::<Vec<_>>(),
            )
            .unwrap_or_else(|_| "[]".to_owned());
            WB_EVENTS.with(|r| r.borrow_mut().batches.push(writes_json));
            WB_COLLAB_UPDATES.with(|c| c.borrow_mut().push((ev.collab_update_b64.to_string(), ev.version_vector_b64.to_string())));
        })
        .on_export(|ev: &VvWhiteboardExportEvent| {
            WB_EVENTS.with(|r| r.borrow_mut().exports.push(ev.clone()));
        })
        .on_open_chat(|ev: &VvWhiteboardChatEvent| {
            let ids: Vec<&str> = ev.selected_ids.iter().map(|s| s.as_str()).collect();
            let ids_json = serde_json::to_string(&ids).unwrap_or_else(|_| "[]".to_owned());
            WB_EVENTS.with(|r| r.borrow_mut().chats.push(ids_json));
        })
        .on_cursor_move(|ev: &VvWhiteboardCursorEvent| {
            WB_EVENTS.with(|r| r.borrow_mut().cursors.push(ev.clone()));
        })
        .on_viewport_change(|ev: &VvWhiteboardViewportEvent| {
            WB_EVENTS.with(|r| r.borrow_mut().viewports.push(ev.clone()));
        })
}

#[test]
fn vv_whiteboard_component_mounts_and_emits_export_and_chat_events() {
    let doc = build_template_doc(TemplateKind::Timeline, &TemplateCopy::zh());
    let mut entries: Vec<WhiteboardEntry> = Vec::new();
    let meta_val = serde_json::json!({
        "title": doc.meta.title,
        "mode": "board",
        "grid": "architectural",
    })
    .to_string();
    entries.push(WhiteboardEntry {
        note_id: "art-wb-test".to_owned(),
        path: "board/meta".to_owned(),
        kind: WhiteboardEntryKind::Json,
        mime: "application/json".to_owned(),
        size: meta_val.len() as i64,
        rev: 1,
        updated_by: "user".to_owned(),
        updated: 1,
        value: Some(meta_val),
        attachment_id: None,
    });
    for el in &doc.elements {
        let encoded = encode_element_json(el);
        entries.push(WhiteboardEntry {
            note_id: "art-wb-test".to_owned(),
            path: format!("elements/{}", el.id.0),
            kind: WhiteboardEntryKind::Json,
            mime: "application/json".to_owned(),
            size: encoded.len() as i64,
            rev: el.rev.max(1),
            updated_by: "user".to_owned(),
            updated: 1,
            value: Some(encoded),
            attachment_id: None,
        });
    }

    WB_EVENTS.with(|r| *r.borrow_mut() = RecordedWbEvents::default());
    WB_SEED_JSON.with(|s| *s.borrow_mut() = board_json_of(&entries));
    WB_PRESENCES.with(|s| s.borrow_mut().clear());

    let mut harness = TestHarness::mount(Root::of::<WhiteboardTestRoot>());
    assert!(harness.find_test_id("wb-canvas").is_some(), "wb-canvas should mount");
    assert!(harness.find_test_id("wb-count").is_some(), "wb-count should mount");
    assert!(harness.find_test_id("wb-undo").is_some(), "wb-undo should mount");
    assert!(harness.find_test_id("wb-tool-sticky").is_some(), "wb-tool-sticky should mount");
    let more_id = harness.find_test_id("wb-export-more").expect("wb-export-more should mount");
    let chat_id = harness.find_test_id("wb-chat").expect("wb-chat should mount");

    // Open More & Export popover -> contains SVG export and Workshop Timer.
    assert!(harness.press(more_id));
    assert!(harness.find_test_id("wb-export-popover").is_some(), "export popover should open on press");
    let timer_id = harness.find_test_id("wb-timer-toggle").expect("wb-timer-toggle should mount in popover");
    assert!(harness.press(timer_id));
    assert!(harness.find_test_id("wb-timer-popover").is_some(), "timer popover should open on press");

    let more_id = harness.find_test_id("wb-export-more").expect("wb-export-more should mount");
    assert!(harness.press(more_id));
    let export_svg_id = harness.find_test_id("wb-export-svg").expect("wb-export-svg should mount in popover");
    assert!(harness.press(export_svg_id));
    assert!(harness.press(chat_id));

    WB_EVENTS.with(|r| {
        let recorded = r.borrow();
        assert_eq!(recorded.exports.len(), 1);
        assert_eq!(recorded.exports[0].format.as_str(), "svg");
        assert!(recorded.exports[0].content.contains("<svg"));
        assert!(recorded.exports[0].content.contains("产品发布时间线"));
        assert_eq!(recorded.chats.len(), 1);
    });
}

#[test]
fn vv_whiteboard_presence_follow_banner_and_viewport_callbacks() {
    let board_json = String::new();
    let presences = vec![
        VvWhiteboardPresence {
            id: SharedString::from("session-planner"),
            name: SharedString::from("Planner"),
            color: Some(SharedString::from("#3b82f6")),
            kind: Some(SharedString::from("highlight")),
            x: Some(320.0),
            y: Some(180.0),
            w: Some(280.0),
            h: Some(160.0),
            status: Some(SharedString::from("排版中")),
            viewport: Some(VvWhiteboardPresenceViewport {
                x: 120.0,
                y: 80.0,
                w: 800.0,
                h: 500.0,
                zoom: Some(1.35),
            }),
            updated_at: Some(1_732_000_001_000),
            ..VvWhiteboardPresence::default()
        },
        VvWhiteboardPresence {
            id: SharedString::from("session-coder"),
            name: SharedString::from("Coder"),
            color: Some(SharedString::from("teal")),
            kind: Some(SharedString::from("cursor")),
            x: Some(640.0),
            y: Some(420.0),
            status: Some(SharedString::from("连线中")),
            updated_at: Some(1_732_000_002_000),
            ..VvWhiteboardPresence::default()
        },
    ];

    WB_EVENTS.with(|r| *r.borrow_mut() = RecordedWbEvents::default());
    WB_SEED_JSON.with(|s| *s.borrow_mut() = board_json);
    WB_PRESENCES.with(|s| *s.borrow_mut() = presences);

    let mut harness = TestHarness::mount(Root::of::<WhiteboardTestRoot>());
    // Collaborator avatars live in the page header only, not duplicated as HUD pills on the canvas.
    assert!(harness.find_test_id("wb-presence-session-planner").is_none());
    assert!(harness.find_test_id("wb-presence-session-coder").is_none());
    assert!(harness.find_test_id("wb-follow-banner").is_none(), "follow banner hidden initially");

    let zoom_in = harness.find_test_id("wb-zoom-in").expect("wb-zoom-in present");
    assert!(harness.press(zoom_in));

    let reset_zoom = harness.find_test_id("wb-zoom-reset").expect("wb-zoom-reset present");
    assert!(harness.press(reset_zoom));

    WB_EVENTS.with(|r| {
        let recorded = r.borrow();
        assert!(!recorded.viewports.is_empty(), "onViewportChange should fire on zoom/reset");
        let last = recorded.viewports.last().unwrap();
        assert!((last.zoom - 1.0).abs() < 1e-4, "final viewport zoom after reset should be 1.0");
        assert!(last.w > 0.0 && last.h > 0.0);
    });
}

#[test]
fn atomic_board_frame_supports_batched_grid_fast_shadows_and_selective_inline_hiding() {
    let pal = WhiteboardPalette::light();
    let cam = Camera::default();

    // 1. Batched grid paths: Architectural emits exactly 2 Stroke ops (minor + major),
    // and Dots emits 1 Fill op with a disconnected MoveTo immediately before every dot Ellipse.
    let arch_grid = paint_grid(Painter::new(), GridStyle::Architectural, cam, 600.0, 400.0, &pal).finish();
    let arch_strokes = arch_grid.ops.iter().filter(|op| matches!(op, CanvasOp::Stroke(_))).count();
    assert_eq!(arch_strokes, 2, "Architectural grid should batch into 1 minor + 1 major stroke");

    let dot_grid = paint_grid(Painter::new(), GridStyle::Dots, cam, 300.0, 200.0, &pal).finish();
    let dot_fills = dot_grid.ops.iter().filter(|op| matches!(op, CanvasOp::Fill(_, _))).count();
    assert_eq!(dot_fills, 1, "Dots grid should batch into a single Fill");
    let mut prev_was_move = false;
    let mut ellipse_count = 0usize;
    for op in &dot_grid.ops {
        if matches!(op, CanvasOp::Path(PathOp::Ellipse { .. })) {
            assert!(prev_was_move, "each grid dot Ellipse must follow a MoveTo to avoid connecting chords");
            ellipse_count += 1;
        }
        prev_was_move = matches!(op, CanvasOp::Path(PathOp::MoveTo(_, _)));
    }
    assert!(ellipse_count > 10, "expected batched dots to emit ellipses (got {ellipse_count})");

    // 2. Atomic single-pass frame with fast_shadows = false vs true + selective text/milestone hiding.
    let mut doc = BoardDoc::new("Atomic Frame");
    doc.elements.extend([
        ElementRecord::new(
            "card-1",
            ElementKind::Shape {
                x: 80.0,
                y: 80.0,
                w: 180.0,
                h: 100.0,
                shape: ShapeKind::Card,
                title: "Card Title".to_owned(),
                body: "Card Body".to_owned(),
                fill: WbFill::Sun,
                stroke: None,
                stroke_style: StrokeStyle::Solid,
                corner_radius: None,
                sticker: None,
                sticker_svg: None,
                badge: None,
                align: TextAlign::Center,
            },
        ),
        ElementRecord::new(
            "callout-1",
            ElementKind::Text {
                x: 80.0,
                y: 220.0,
                w: 240.0,
                h: 54.0,
                variant: TextVariant::Callout,
                label: "Callout Warning Text".to_owned(),
                highlight: None,
                icon: Some("!".to_owned()),
                align: TextAlign::Left,
                font_size: None,
                fill: Some(WbFill::Peach),
                color: None,
            },
        ),
        ElementRecord::new(
            "tl-1",
            ElementKind::Timeline {
                x: 80.0,
                y: 340.0,
                w: 520.0,
                h: 80.0,
                fill: WbFill::Peach,
                points: vec![Point2::new(80.0, 380.0), Point2::new(340.0, 370.0), Point2::new(600.0, 360.0)],
                milestones: vec![
                    TimelineMilestone {
                        t: Some(0.15),
                        pos: None,
                        label: "Milestone Alpha".to_owned(),
                        kind: MilestoneKind::Major,
                        tone: None,
                        caption: None,
                    },
                    TimelineMilestone {
                        t: Some(0.85),
                        pos: None,
                        label: "Milestone Beta".to_owned(),
                        kind: MilestoneKind::Major,
                        tone: None,
                        caption: None,
                    },
                ],
            },
        ),
        ElementRecord::new(
            "tbl-1",
            ElementKind::Table {
                x: 340.0,
                y: 80.0,
                w: 260.0,
                h: 110.0,
                headers: vec!["Col".to_owned()],
                rows: vec![vec!["Val".to_owned()]],
                fill: WbFill::Default,
            },
        ),
    ]);
    doc.presences.push(Presence {
        id: "peer-1".to_owned(),
        name: "Peer".to_owned(),
        color: PresenceColor::Teal,
        kind: PresenceKind::Cursor,
        x: 200.0,
        y: 160.0,
        status: Some("zooming".to_owned()),
        has_cursor: true,
        ..Presence::default()
    });

    let mut ctrl = WhiteboardController::new(doc);
    ctrl.set_viewport_size(900.0, 600.0);
    ctrl.selection = vec![ElementId::new("card-1")];
    let hidden = BTreeSet::new();
    let dismissed = BTreeSet::new();

    let crisp = paint_board_frame(&FramePaintInput {
        controller: &ctrl,
        viewport_size: (900.0, 600.0),
        editing_id: None,
        editing_milestone: None,
        dark: false,
        anim_hidden_ids: &hidden,
        dismissed_notes: &dismissed,
        fast_shadows: false,
    });
    let fast = paint_board_frame(&FramePaintInput {
        controller: &ctrl,
        viewport_size: (900.0, 600.0),
        editing_id: None,
        editing_milestone: None,
        dark: false,
        anim_hidden_ids: &hidden,
        dismissed_notes: &dismissed,
        fast_shadows: true,
    });

    let crisp_blurs = crisp.ops.iter().filter(|op| matches!(op, CanvasOp::ShadowBlur(b) if b.0 > 0.0)).count();
    let fast_blurs = fast.ops.iter().filter(|op| matches!(op, CanvasOp::ShadowBlur(b) if b.0 > 0.0)).count();
    assert!(
        crisp_blurs >= 4,
        "crisp mode should emit blur shadows on cards/pills/tables/presences (got {crisp_blurs})"
    );
    assert_eq!(fast_blurs, 0, "fast_shadows mode must emit zero blur shadows");
    assert!(
        fast.nodes.iter().any(|n| n.test_id.as_deref() == Some("wb-el-card-1")),
        "atomic frame must emit wb-el-* CanvasNodes"
    );

    // Editing timeline milestone 0 hides only Milestone Alpha while keeping Milestone Beta rendered.
    let tl_id = ElementId::new("tl-1");
    let tl_edit = paint_board_frame(&FramePaintInput {
        controller: &ctrl,
        viewport_size: (900.0, 600.0),
        editing_id: Some(&tl_id),
        editing_milestone: Some(0),
        dark: false,
        anim_hidden_ids: &hidden,
        dismissed_notes: &dismissed,
        fast_shadows: false,
    });
    let tl_texts: Vec<&str> = tl_edit
        .ops
        .iter()
        .filter_map(|op| match op {
            CanvasOp::FillText { text, .. } => Some(text.as_ref()),
            _ => None,
        })
        .collect();
    assert!(!tl_texts.iter().any(|t| t.contains("Milestone Alpha")), "edited milestone 0 text should hide");
    assert!(
        tl_texts.iter().any(|t| t.contains("Milestone Beta")),
        "unedited milestone 1 text should stay visible"
    );

    // Editing a Callout keeps the warning triangle badge (`!`) while hiding only the callout body text.
    let callout_id = ElementId::new("callout-1");
    let callout_edit = paint_board_frame(&FramePaintInput {
        controller: &ctrl,
        viewport_size: (900.0, 600.0),
        editing_id: Some(&callout_id),
        editing_milestone: None,
        dark: false,
        anim_hidden_ids: &hidden,
        dismissed_notes: &dismissed,
        fast_shadows: false,
    });
    let callout_texts: Vec<&str> = callout_edit
        .ops
        .iter()
        .filter_map(|op| match op {
            CanvasOp::FillText { text, .. } => Some(text.as_ref()),
            _ => None,
        })
        .collect();
    assert!(
        callout_texts.contains(&"!"),
        "Callout warning badge `!` must remain visible during inline editing"
    );
    assert!(
        !callout_texts.iter().any(|t| t.contains("Callout Warning")),
        "Callout label text must hide during inline editing"
    );
}

#[test]
fn vv_whiteboard_borderless_inline_editor_commits_on_outside_click_and_cancels_on_escape() {
    let card = ElementRecord::new(
        "card-inline",
        ElementKind::Shape {
            x: 120.0,
            y: 120.0,
            w: 220.0,
            h: 110.0,
            shape: ShapeKind::Card,
            title: "Original Title".to_owned(),
            body: "Original Body".to_owned(),
            fill: WbFill::Sun,
            stroke: None,
            stroke_style: StrokeStyle::Solid,
            corner_radius: None,
            sticker: None,
            sticker_svg: None,
            badge: None,
            align: TextAlign::Center,
        },
    );
    let encoded = encode_element_json(&card);
    let entries = vec![WhiteboardEntry {
        note_id: "art-inline-test".to_owned(),
        path: "elements/card-inline".to_owned(),
        kind: WhiteboardEntryKind::Json,
        mime: "application/json".to_owned(),
        size: encoded.len() as i64,
        rev: 1,
        updated_by: "user".to_owned(),
        updated: 1,
        value: Some(encoded),
        attachment_id: None,
    }];
    WB_EVENTS.with(|r| *r.borrow_mut() = RecordedWbEvents::default());
    WB_SEED_JSON.with(|s| *s.borrow_mut() = board_json_of(&entries));
    WB_PRESENCES.with(|s| s.borrow_mut().clear());

    let mut harness = TestHarness::mount(Root::of::<WhiteboardTestRoot>());
    let stage_id = harness.find_test_id("wb-stage").expect("wb-stage should mount");
    let root_id = harness.find_test_id("whiteboard-native-root").expect("root should mount");
    let canvas_id = harness.find_test_id("wb-canvas").expect("wb-canvas should mount");

    // Verify single atomic full-stage board canvas (toolbar `svg()` icons are 14px and minimap is 164px).
    let stage_canvases = harness
        .frames
        .iter()
        .filter(|(id, frame)| harness.kinds.get(id) == Some(&nsh_core::ViewKind::Canvas) && frame.size.width.0 > 300.0)
        .count();
    assert_eq!(stage_canvases, 1, "VvWhiteboard should mount exactly one full-stage atomic board canvas");
    assert_eq!(harness.find_all_test_ids("wb-canvas").len(), 1);

    // Locate the card center directly from the canvas's emitted accessibility node bounds.
    let card_bounds = harness
        .canvases
        .get(&canvas_id)
        .expect("canvas drawing present")
        .nodes
        .iter()
        .find(|n| n.test_id.as_deref() == Some("wb-el-card-inline"))
        .expect("wb-el-card-inline node present")
        .bounds;
    let card_center = point(
        px(card_bounds.origin.x.0 + card_bounds.size.width.0 * 0.5),
        px(card_bounds.origin.y.0 + card_bounds.size.height.0 * 0.5),
    );

    // Double-click card -> opens borderless inline editor (no save/cancel buttons).
    let dbl_click = PressEvent {
        position: card_center,
        page_position: card_center,
        clicks: 2,
        ..Default::default()
    };
    assert!(harness.core.component_event(stage_id, EventKind::PressDown, &EventPayload::Press(dbl_click)));
    harness.commit();

    assert!(harness.find_test_id("wb-inline-editor").is_some(), "inline editor should open on double click");
    assert!(harness.find_test_id("wb-inline-title").is_some(), "inline title input should mount");
    assert!(
        harness.find_test_id("wb-inline-save").is_none(),
        "borderless inline editor must not render wb-inline-save"
    );
    assert!(
        harness.find_test_id("wb-inline-cancel").is_none(),
        "borderless inline editor must not render wb-inline-cancel"
    );

    // Pressing Escape cancels inline edit cleanly without emitting a batch write.
    let mut esc = KeyEvent::default();
    esc.key = SharedString::from("Escape");
    assert!(harness.core.component_event(root_id, EventKind::KeyDown, &EventPayload::Key(esc)));
    harness.commit();
    assert!(harness.find_test_id("wb-inline-editor").is_none(), "Escape should cancel inline editing");
    WB_EVENTS.with(|r| assert!(r.borrow().batches.is_empty(), "Escape cancel must not emit a batch"));

    // Double-click again, type updated title, then click outside on the stage -> commits and emits batch.
    assert!(harness.core.component_event(stage_id, EventKind::PressDown, &EventPayload::Press(dbl_click)));
    harness.commit();
    let title_input_id = harness.find_test_id("wb-inline-title").expect("inline title input mounted");
    assert!(harness.core.component_event(
        title_input_id,
        EventKind::ChangeText,
        &EventPayload::Text {
            text: "Renamed In Place".to_owned(),
            count: 1,
        }
    ));
    harness.commit();

    let outside_pos = point(px(10.0), px(10.0));
    let outside_click = PressEvent {
        position: outside_pos,
        page_position: outside_pos,
        clicks: 1,
        ..Default::default()
    };
    assert!(
        harness
            .core
            .component_event(stage_id, EventKind::PressDown, &EventPayload::Press(outside_click))
    );
    harness.commit();

    assert!(
        harness.find_test_id("wb-inline-editor").is_none(),
        "outside click should commit and close inline editor"
    );
    WB_EVENTS.with(|r| {
        let batches = &r.borrow().batches;
        assert_eq!(batches.len(), 1, "outside click should commit inline edit and emit 1 batch");
        assert!(
            batches[0].contains("Renamed In Place"),
            "committed batch should contain updated title, got: {}",
            batches[0]
        );
    });
}

fn frame_rect(harness: &TestHarness, tid: &str) -> (f32, f32, f32, f32) {
    let id = harness.find_test_id(tid).unwrap_or_else(|| panic!("missing test_id {tid}"));
    let b = harness.screen_bounds(id).unwrap_or_else(|| panic!("missing layout frame for {tid}"));
    let x = b.origin.x.0;
    let y = b.origin.y.0;
    (x, y, x + b.size.width.0, y + b.size.height.0)
}

fn rects_overlap(a: (f32, f32, f32, f32), b: (f32, f32, f32, f32)) -> bool {
    a.0 < b.2 - 0.5 && a.2 > b.0 + 0.5 && a.1 < b.3 - 0.5 && a.3 > b.1 + 0.5
}

#[test]
fn vv_whiteboard_hud_anchors_zoom_and_minimap_bottom_right_without_overlap() {
    let doc = build_template_doc(TemplateKind::Timeline, &TemplateCopy::zh());
    let mut entries: Vec<WhiteboardEntry> = Vec::new();
    for el in &doc.elements {
        let encoded = encode_element_json(el);
        entries.push(WhiteboardEntry {
            note_id: "art-hud-test".to_owned(),
            path: format!("elements/{}", el.id.0),
            kind: WhiteboardEntryKind::Json,
            mime: "application/json".to_owned(),
            size: encoded.len() as i64,
            rev: el.rev.max(1),
            updated_by: "user".to_owned(),
            updated: 1,
            value: Some(encoded),
            attachment_id: None,
        });
    }
    WB_EVENTS.with(|r| *r.borrow_mut() = RecordedWbEvents::default());
    WB_SEED_JSON.with(|s| *s.borrow_mut() = board_json_of(&entries));
    WB_PRESENCES.with(|s| s.borrow_mut().clear());

    // 1. Wide desktop viewport: top-right HUD + centered bottom dock + bottom-right Zoom/Minimap cluster
    //    (minimap shown by default on wide canvases, toggleable, never overlapping dock or top HUD).
    let mut wide = TestHarness::mount_with_size(Root::of::<WhiteboardTestRoot>(), Size::new(px(1280.0), px(760.0)));
    let stage = frame_rect(&wide, "wb-stage");
    assert!(wide.find_test_id("wb-top-left-hud").is_none(), "top-left HUD consolidated");
    let top_right = frame_rect(&wide, "wb-top-right-hud");
    let dock = frame_rect(&wide, "wb-bottom-dock");
    let zoom_bar = frame_rect(&wide, "wb-zoom-bar");
    let minimap_default = frame_rect(&wide, "wb-minimap-card");

    assert!((top_right.1 - 12.0).abs() <= 1.5, "top-right HUD should sit at top 12px: {top_right:?}");
    assert!(
        (stage.2 - top_right.2 - 12.0).abs() <= 1.5,
        "top-right HUD should sit at right 12px: stage={stage:?} top_right={top_right:?}"
    );
    assert!(
        (stage.3 - dock.3 - 12.0).abs() <= 1.5,
        "bottom dock should sit at bottom 12px: stage={stage:?} dock={dock:?}"
    );
    assert!(
        (stage.3 - zoom_bar.3 - 12.0).abs() <= 1.5 && (stage.2 - zoom_bar.2 - 12.0).abs() <= 1.5,
        "zoom bar should sit at bottom-right 12px: stage={stage:?} zoom_bar={zoom_bar:?}"
    );
    assert!(
        !rects_overlap(dock, zoom_bar),
        "bottom dock and zoom bar must not overlap: dock={dock:?} zoom_bar={zoom_bar:?}"
    );
    assert!(
        minimap_default.3 <= zoom_bar.1 + 0.5 && minimap_default.1 >= top_right.3 + 8.0,
        "default wide minimap must sit above zoom bar and below top HUD: minimap={minimap_default:?} zoom_bar={zoom_bar:?} top_right={top_right:?}"
    );
    let dock_center_x = (dock.0 + dock.2) * 0.5;
    let stage_center_x = (stage.0 + stage.2) * 0.5;
    assert!(
        (dock_center_x - stage_center_x).abs() <= 2.0,
        "bottom dock should stay centered on wide viewports: dock_cx={dock_center_x} stage_cx={stage_center_x}"
    );

    // Default empty camera pan_y clears the top HUD band, and fitted board content leaves breathing room under top HUD.
    assert!(
        Camera::default().pan_y >= f64::from(top_right.3 + 10.0),
        "default camera pan_y should clear top HUD ({top_right:?})"
    );
    let canvas_id = wide.find_test_id("wb-canvas").expect("wb-canvas present");
    let min_el_top = wide
        .canvases
        .get(&canvas_id)
        .expect("canvas drawing present")
        .nodes
        .iter()
        .filter(|n| n.test_id.as_deref().is_some_and(|id| id.starts_with("wb-el-")))
        .map(|n| n.bounds.origin.y.0)
        .fold(f32::INFINITY, f32::min);
    assert!(
        min_el_top >= top_right.3 + 12.0,
        "initial fitted elements should leave breathing room below top HUD (min_el_top={min_el_top}, hud_bottom={})",
        top_right.3
    );

    // Toggle minimap off and back on -> opens upward above zoom bar (never overflowing or overlapping).
    let minimap_btn = wide.find_test_id("wb-minimap-toggle").expect("wb-minimap-toggle present");
    assert!(wide.press(minimap_btn));
    assert!(wide.find_test_id("wb-minimap-card").is_none(), "pressing minimap toggle should hide minimap");
    let minimap_btn = wide.find_test_id("wb-minimap-toggle").expect("wb-minimap-toggle present");
    assert!(wide.press(minimap_btn));
    let minimap_card = frame_rect(&wide, "wb-minimap-card");
    let zoom_after = frame_rect(&wide, "wb-zoom-bar");
    assert!(
        minimap_card.3 <= zoom_after.1 + 0.5,
        "expanded minimap must open above zoom bar: minimap={minimap_card:?} zoom_bar={zoom_after:?}"
    );
    assert!(
        minimap_card.1 >= top_right.3 + 8.0,
        "expanded minimap must stay below top-right HUD: minimap={minimap_card:?} top_right={top_right:?}"
    );

    // Light & dark theme switch keeps the exact HUD geometry intact.
    wide.set_dark(true);
    let minimap_dark = frame_rect(&wide, "wb-minimap-card");
    let zoom_dark = frame_rect(&wide, "wb-zoom-bar");
    assert!(minimap_dark.3 <= zoom_dark.1 + 0.5);

    // 2. Narrower viewport (900x700) + right inspector drawer open + minimap expanded:
    //    bottom dock, zoom bar, minimap card, and inspector sidebar must never overlap each other.
    let mut narrow = TestHarness::mount(Root::of::<WhiteboardTestRoot>());
    let inspector_btn = narrow.find_test_id("wb-inspector-toggle").expect("wb-inspector-toggle present");
    assert!(narrow.press(inspector_btn));
    if narrow.find_test_id("wb-minimap-card").is_none() {
        let minimap_btn = narrow.find_test_id("wb-minimap-toggle").expect("wb-minimap-toggle present");
        assert!(narrow.press(minimap_btn));
    }

    let narrow_stage = frame_rect(&narrow, "wb-stage");
    let inspector = frame_rect(&narrow, "wb-inspector");
    let narrow_dock = frame_rect(&narrow, "wb-bottom-dock");
    let narrow_zoom = frame_rect(&narrow, "wb-zoom-bar");
    let narrow_minimap = frame_rect(&narrow, "wb-minimap-card");

    assert!(
        narrow_dock.2 <= inspector.0 + 0.5 && narrow_dock.2 <= narrow_stage.2 + 0.5,
        "bottom dock must stay left of open inspector: dock={narrow_dock:?} inspector={inspector:?}"
    );
    assert!(
        narrow_zoom.2 <= inspector.0 + 0.5 && narrow_minimap.2 <= inspector.0 + 0.5,
        "zoom bar and minimap card must stay left of open inspector: zoom={narrow_zoom:?} minimap={narrow_minimap:?} inspector={inspector:?}"
    );
    assert!(
        narrow_minimap.3 <= narrow_zoom.1 + 0.5,
        "minimap card must stay above zoom bar when inspector is open: minimap={narrow_minimap:?} zoom={narrow_zoom:?}"
    );
    assert!(
        !rects_overlap(narrow_dock, narrow_zoom) && !rects_overlap(narrow_dock, narrow_minimap),
        "bottom dock must not overlap zoom bar or minimap when inspector is open: dock={narrow_dock:?} zoom={narrow_zoom:?} minimap={narrow_minimap:?}"
    );
    assert!(
        !rects_overlap(narrow_dock, inspector) && !rects_overlap(narrow_zoom, inspector) && !rects_overlap(narrow_minimap, inspector),
        "bottom dock, zoom bar, and minimap must not overlap inspector drawer"
    );
}

#[test]
fn vv_whiteboard_local_loro_replica_emits_incremental_delta_and_converges_with_remote_updates() {
    use base64::{Engine as _, engine::general_purpose::STANDARD as BASE64};
    use vibevalley_note::collab::{CollabDoc, CommitMeta, decode_version_vector};

    // Remote peer creates an initial element in Loro and exports a snapshot.
    let remote = CollabDoc::with_peer_id(77).unwrap();
    remote
        .entry_patch_json(
            "elements/remote-card",
            &serde_json::json!({
                "id": "remote-card",
                "type": "card",
                "x": 120.0,
                "y": 140.0,
                "w": 200.0,
                "h": 110.0,
                "title": "Remote Card",
                "fill": "sun"
            }),
        )
        .unwrap();
    remote.commit(&CommitMeta::user("remote", Some("seed".into()), 1_000)).unwrap();
    let seed_b64 = BASE64.encode(remote.export_snapshot().unwrap());

    WB_EVENTS.with(|r| *r.borrow_mut() = RecordedWbEvents::default());
    WB_COLLAB_UPDATES.with(|c| c.borrow_mut().clear());
    WB_SEED_JSON.with(|s| *s.borrow_mut() = "[]".to_owned());
    WB_PRESENCES.with(|s| s.borrow_mut().clear());
    WB_REMOTE_COLLAB_B64.with(|c| *c.borrow_mut() = seed_b64);

    let mut harness = TestHarness::mount(Root::of::<WhiteboardTestRoot>());
    assert!(harness.contains_text("1 个元素") || harness.find_test_id("wb-count").is_some());

    // Local edit via grid toggle updates immediately and emits incremental Loro bytes + VV.
    let grid_btn = harness.find_test_id("wb-grid-toggle").expect("wb-grid-toggle present");
    assert!(harness.press(grid_btn));

    let (delta_b64, vv_b64) = WB_COLLAB_UPDATES.with(|c| {
        let updates = c.borrow();
        assert!(!updates.is_empty(), "local whiteboard edit should emit Loro delta");
        updates.last().unwrap().clone()
    });
    assert!(!delta_b64.is_empty(), "collab_update_b64 must be non-empty");
    let local_vv = decode_version_vector(&vv_b64).expect("valid encoded VersionVector");
    let delta_bytes = BASE64.decode(&delta_b64).expect("valid base64 Loro update");

    // Importing the local delta into the remote CollabDoc converges board/meta state cleanly.
    assert!(remote.import_bytes_with_status(&delta_bytes).unwrap());
    assert_eq!(remote.version_vector(), local_vv);
    assert!(remote.entry_get_json("board/meta").is_some());

    WB_REMOTE_COLLAB_B64.with(|c| c.borrow_mut().clear());
}

#[test]
fn whiteboard_arrow_label_collision_avoidance() {
    use vibevalley_rich::engine::whiteboard::{
        AnchorSide, ArrowCurve, ArrowEndpoint, ArrowHead, BoardDoc, ElementId, ElementKind, ElementRecord, Rect2, ShapeKind, StrokeStyle, TextAlign, WbFill,
        measure_text_span, resolve_arrow_label_positions,
    };

    let mut doc = BoardDoc::default();
    let shape = |id: &str, x: f64, y: f64| {
        ElementRecord::new(
            id,
            ElementKind::Shape {
                x,
                y,
                w: 160.0,
                h: 80.0,
                shape: ShapeKind::Card,
                title: id.to_owned(),
                body: String::new(),
                fill: WbFill::Default,
                stroke: None,
                stroke_style: StrokeStyle::Solid,
                corner_radius: None,
                sticker: None,
                sticker_svg: None,
                badge: None,
                align: TextAlign::Left,
            },
        )
    };
    doc.elements.push(shape("n_lock", 316.0, 132.0));
    doc.elements.push(shape("n_check", 350.0, 248.0));
    doc.elements.push(shape("n_redis", 648.0, 132.0));
    doc.elements.push(shape("n_pg", 648.0, 248.0));

    let arrow = |id: &str, from_id: &str, to_id: &str, label: &str| {
        ElementRecord::new(
            id,
            ElementKind::Arrow {
                from: ArrowEndpoint::Bound {
                    id: ElementId::from(from_id),
                    side: Some(AnchorSide::E),
                },
                to: ArrowEndpoint::Bound {
                    id: ElementId::from(to_id),
                    side: Some(AnchorSide::W),
                },
                bends: Vec::new(),
                curve: ArrowCurve::Smooth,
                style: StrokeStyle::Solid,
                start_head: ArrowHead::None,
                end_head: ArrowHead::Arrow,
                stroke: None,
                stroke_width: 1.5,
                label: Some(label.to_owned()),
            },
        )
    };
    doc.elements.push(arrow("e_3", "n_check", "n_redis", "正常计量"));
    doc.elements.push(arrow("e_5", "n_lock", "n_pg", "鉴权落库"));

    let lookup = doc.rect_lookup();
    let positions = resolve_arrow_label_positions(&doc, &lookup);
    let p3 = positions.get(&ElementId::from("e_3")).expect("e_3 label pos");
    let p5 = positions.get(&ElementId::from("e_5")).expect("e_5 label pos");

    let w3 = measure_text_span("正常计量", 11.5, true) + 16.0;
    let w5 = measure_text_span("鉴权落库", 11.5, true) + 16.0;
    let r3 = Rect2::new(p3.x - w3 * 0.5, p3.y - 11.0, w3, 22.0);
    let r5 = Rect2::new(p5.x - w5 * 0.5, p5.y - 11.0, w5, 22.0);
    assert!(!r3.intersects(r5), "arrow labels must not overlap: r3={r3:?} r5={r5:?}");
}

#[test]
fn whiteboard_and_svg_stage_use_sans_serif_font_stack() {
    use vibevalley_rich::engine::whiteboard::{BoardDoc, ElementKind, ElementRecord, TextAlign, TextVariant, export_svg};
    use vibevalley_rich::prepare_svg_stage;

    let mut doc = BoardDoc::default();
    doc.elements.push(ElementRecord::new(
        "t_title",
        ElementKind::Text {
            x: 40.0,
            y: 20.0,
            w: 400.0,
            h: 44.0,
            variant: TextVariant::Title,
            label: "高并发鉴权架构".to_owned(),
            highlight: None,
            icon: None,
            align: TextAlign::Left,
            font_size: None,
            fill: None,
            color: None,
        },
    ));
    let svg = export_svg(&doc, false);
    for forbidden in ["Georgia", "Times New Roman", "Songti", "STSong"] {
        assert!(!svg.contains(forbidden), "exported whiteboard SVG must not contain {forbidden}");
    }

    let stage_markup = r#"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 190"><rect data-node="outbox" x="204" y="58" width="160" height="62" rx="10" fill="var(--vv-surface)"/><text x="284" y="86" text-anchor="middle" fill="var(--vv-ink)" font-size="13">Service Tx + Outbox</text></svg>"#;
    let prepared = prepare_svg_stage(stage_markup, None, None, false).expect("prepare_svg_stage");
    assert!(
        prepared.svg.contains("font-family=\"PingFang SC"),
        "SVG stage root must set sans-serif font-family: {}",
        prepared.svg
    );
}

#[test]
fn whiteboard_badge_semantic_colors_and_orphan_wrap() {
    use vibevalley_rich::engine::whiteboard::{WbFill, WhiteboardPalette, wrap_text};

    let pal = WhiteboardPalette::light();
    assert_ne!(pal.badge_colors(&WbFill::Leaf).0, pal.pill_bg, "completed leaf badge must not be red");
    assert_ne!(pal.badge_colors(&WbFill::Water).0, pal.pill_bg, "water badge must not be red");
    assert_ne!(pal.badge_colors(&WbFill::Default).0, pal.pill_bg, "neutral badge must not be red");
    assert_eq!(pal.badge_colors(&WbFill::Berry).0, pal.pill_bg, "berry alert badge keeps coral/berry fill");

    let lines = wrap_text("首批 6 名同学入职资料与保密协议审核完成", 204.0, 12.0, false, 4);
    if let Some(last) = lines.last() {
        assert!(last.chars().count() > 1, "wrap_text must not leave a 1-char orphan line: {lines:?}");
    }
}

#[test]
fn whiteboard_sketch_mode_toggles_cleanly_is_deterministic_and_supports_reveal_t() {
    use vibevalley_rich::engine::whiteboard::{
        ArrowCurve, ArrowEndpoint, ArrowHead, ControllerEffect, ElementAppearState, Point2, StrokeStyle,
    };

    let mut doc = BoardDoc::default();
    doc.elements.push(ElementRecord::new(
        "frame-1",
        ElementKind::Container {
            x: 20.0,
            y: 20.0,
            w: 440.0,
            h: 260.0,
            title: "Architecture".to_owned(),
            fill: WbFill::Water,
            stroke: None,
            collapsed: false,
        },
    ));
    for (id, x, shape, fill, title) in [
        ("rect-1", 40.0, ShapeKind::Rect, WbFill::Sun, "API"),
        ("diamond-1", 160.0, ShapeKind::Diamond, WbFill::Peach, "Gate"),
        ("ellipse-1", 280.0, ShapeKind::Ellipse, WbFill::Leaf, "DB"),
        ("sticky-1", 40.0, ShapeKind::Sticky, WbFill::Sun, "Note"),
    ] {
        let y = if id == "sticky-1" { 150.0 } else { 55.0 };
        doc.elements.push(ElementRecord::new(
            id,
            ElementKind::Shape {
                x,
                y,
                w: 96.0,
                h: 64.0,
                shape,
                title: title.to_owned(),
                body: String::new(),
                fill,
                stroke: None,
                stroke_style: StrokeStyle::Solid,
                corner_radius: None,
                sticker: None,
                sticker_svg: None,
                badge: None,
                align: TextAlign::Center,
            },
        ));
    }
    doc.elements.push(ElementRecord::new(
        "arrow-1",
        ElementKind::Arrow {
            from: ArrowEndpoint::Free(Point2::new(136.0, 87.0)),
            to: ArrowEndpoint::Free(Point2::new(280.0, 87.0)),
            bends: Vec::new(),
            curve: ArrowCurve::Straight,
            style: StrokeStyle::Solid,
            start_head: ArrowHead::None,
            end_head: ArrowHead::Arrow,
            stroke: None,
            stroke_width: 2.0,
            label: Some("sync".to_owned()),
        },
    ));

    let mut ctrl = WhiteboardController::new(doc);
    ctrl.set_viewport_size(900.0, 600.0);
    assert!(!ctrl.sketch_mode, "Crisp mode must be default");

    let hidden = BTreeSet::new();
    let dismissed = BTreeSet::new();
    let render = |c: &WhiteboardController| {
        paint_board_frame(&FramePaintInput {
            controller: c,
            viewport_size: (900.0, 600.0),
            editing_id: None,
            editing_milestone: None,
            dark: false,
            anim_hidden_ids: &hidden,
            dismissed_notes: &dismissed,
            fast_shadows: false,
        })
    };

    let crisp_frame = render(&ctrl);
    let crisp_beziers = crisp_frame.ops.iter().filter(|op| matches!(op, CanvasOp::Path(PathOp::CubicTo(_)))).count();

    let effs = ctrl.run_action(BoardAction::SetSketchMode(true));
    assert!(ctrl.sketch_mode);
    assert_eq!(effs, vec![ControllerEffect::SketchModeChanged(true)]);

    let sketch_a = render(&ctrl);
    let sketch_b = render(&ctrl);
    assert_eq!(sketch_a.ops, sketch_b.ops, "Sketch mode strokes must be deterministic across frames");

    let sketch_beziers = sketch_a.ops.iter().filter(|op| matches!(op, CanvasOp::Path(PathOp::CubicTo(_)))).count();
    assert!(
        sketch_beziers > crisp_beziers + 20,
        "Sketch mode should emit rough Bezier strokes and hachure fills (sketch={sketch_beziers}, crisp={crisp_beziers})"
    );

    // Progressive drawing animation (`reveal_t < 1.0`) in Sketch mode renders partial arrow stroke cleanly.
    let arrow_id = ElementId::new("arrow-1");
    ctrl.element_appear.insert(
        arrow_id.clone(),
        ElementAppearState {
            delay_secs: 0.0,
            progress: 0.4,
            duration_secs: 0.35,
        },
    );
    let mid_sketch = render(&ctrl);
    let mid_beziers = mid_sketch.ops.iter().filter(|op| matches!(op, CanvasOp::Path(PathOp::CubicTo(_)))).count();
    assert!(
        mid_beziers < sketch_beziers,
        "partial reveal_t in Sketch mode should omit end arrowhead / label pill until settled (mid={mid_beziers}, full={sketch_beziers})"
    );

    // Flipping back to Crisp restores exact Crisp output.
    ctrl.element_appear.clear();
    let effs_off = ctrl.run_action(BoardAction::SetSketchMode(false));
    assert!(!ctrl.sketch_mode);
    assert_eq!(effs_off, vec![ControllerEffect::SketchModeChanged(false)]);
    let crisp_again = render(&ctrl);
    assert_eq!(crisp_frame.ops, crisp_again.ops, "Crisp mode must remain 100% unchanged");
}
