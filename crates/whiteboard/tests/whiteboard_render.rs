use std::collections::{BTreeSet, HashSet};
use std::sync::{Arc, LazyLock};

use nsh_core::canvas::{CanvasOp, PathOp};
use nsh_core::prelude::Painter;
use resvg::tiny_skia;
use vibevalley_rich::engine::canvas::Canvas;
use vibevalley_whiteboard::engine::{
    BoardAction, BoardDoc, Camera, ElementId, ElementKind, ElementRecord, FramePaintInput, GridStyle, InkMode, LayerPaintInput, MilestoneKind, Modifiers,
    Point2, PointerButton, PointerInput, Presence, PresenceColor, PresenceKind, PresenceViewport, Rect2, ShapeKind, SnapAxis, SnapGuide, StrokePoint,
    StrokeStyle, TemplateCopy, TemplateKind, TextAlign, TextVariant, TimelineMilestone, Tool, WbFill, WhiteboardController, WhiteboardPalette,
    build_export_painter, build_template_doc, export_json, export_json_canvas, export_svg, import_json_canvas, paint_board_frame, paint_grid, paint_minimap,
    paint_overlay_layer, paint_static_layer,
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
fn whiteboard_arrow_label_collision_avoidance() {
    use vibevalley_whiteboard::engine::{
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
    use vibevalley_rich::prepare_svg_stage;
    use vibevalley_whiteboard::engine::{BoardDoc, ElementKind, ElementRecord, TextAlign, TextVariant, export_svg};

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
    use vibevalley_whiteboard::engine::{WbFill, WhiteboardPalette, wrap_text};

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
    use vibevalley_whiteboard::engine::{ArrowCurve, ArrowEndpoint, ArrowHead, ControllerEffect, ElementAppearState, Point2, StrokeStyle};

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
