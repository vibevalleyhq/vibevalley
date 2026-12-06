//! Stateful property-based fuzzing (`proptest`) and state-machine transition coverage tests
//! for [`WhiteboardController`].

use std::collections::{BTreeMap, BTreeSet};

use proptest::prelude::*;

use crate::engine::hit::ResizeHandle8;
use crate::engine::model::{ArrowCurve, BoardDoc, ElementId, ElementKind, Point2, ShapeKind, StrokeStyle, WbFill};
use crate::engine::ops::ZOrderDir;
use crate::engine::snap::{AlignOp, DistributeAxis};

use super::WhiteboardController;
use super::types::{BoardAction, InteractionMode, Modifiers, PointerButton, PointerInput, Tool};

/// Lightweight state-transition coverage recorder for `(from_mode, trigger, to_mode)`.
#[derive(Debug, Default)]
struct TransitionCoverage {
    modes_seen: BTreeSet<&'static str>,
    tools_seen: BTreeSet<&'static str>,
    transitions: BTreeMap<(&'static str, &'static str, &'static str), usize>,
}

impl TransitionCoverage {
    fn record(&mut self, from_mode: &'static str, trigger: &'static str, to_mode: &'static str, tool: &'static str) {
        self.modes_seen.insert(from_mode);
        self.modes_seen.insert(to_mode);
        self.tools_seen.insert(tool);
        *self.transitions.entry((from_mode, trigger, to_mode)).or_insert(0) += 1;
    }

    fn missing_modes(&self) -> Vec<&'static str> {
        InteractionMode::ALL_NAMES.iter().copied().filter(|m| !self.modes_seen.contains(m)).collect()
    }
}

fn assert_controller_invariants(ctrl: &WhiteboardController, step_label: &str) {
    // 0. Unique IDs: no duplicate ElementId in `doc.elements`.
    let mut existing = BTreeSet::new();
    for el in &ctrl.doc.elements {
        assert!(existing.insert(&el.id), "[{step_label}] duplicate element id {:?} in doc", el.id);
    }

    // 1. Selection validity: every selected ID exists in `doc`.
    for id in &ctrl.selection {
        assert!(existing.contains(id), "[{step_label}] selection contains dangling id {id:?}");
    }

    // 2. Hover validity: hovered ID (if any) exists in `doc`.
    if let Some(hid) = &ctrl.hovered {
        assert!(existing.contains(hid), "[{step_label}] hovered contains dangling id {hid:?}");
    }

    // 3. Finite camera & zoom bounds.
    assert!(
        ctrl.camera.pan_x.is_finite() && ctrl.camera.pan_y.is_finite() && ctrl.camera.zoom.is_finite(),
        "[{step_label}] non-finite camera: {:?}",
        ctrl.camera
    );
    assert!(
        (0.05..=5.0).contains(&ctrl.camera.zoom),
        "[{step_label}] zoom out of sane bounds: {}",
        ctrl.camera.zoom
    );

    // 4. Every element in doc has finite geometry and non-arrow elements have a lookup entry.
    for el in &ctrl.doc.elements {
        assert!(el.rotation_deg.is_finite(), "[{step_label}] non-finite rotation on {:?}", el.id);
        let rect = if matches!(el.kind, ElementKind::Arrow { .. }) {
            el.bbox(&ctrl.lookup)
        } else {
            *ctrl
                .lookup
                .get(&el.id)
                .unwrap_or_else(|| panic!("[{step_label}] missing lookup rect for {:?}", el.id))
        };
        assert!(
            rect.x.is_finite() && rect.y.is_finite() && rect.w.is_finite() && rect.h.is_finite(),
            "[{step_label}] non-finite rect {:?} for {:?}",
            rect,
            el.id
        );
    }
}

#[derive(Debug, Clone)]
enum FuzzOp {
    SetTool(u8),
    PointerDown {
        x: i16,
        y: i16,
        btn: u8,
        clicks: u8,
        shift: bool,
        space: bool,
    },
    PointerMove {
        x: i16,
        y: i16,
        shift: bool,
        alt: bool,
    },
    PointerUp {
        x: i16,
        y: i16,
    },
    Wheel {
        x: i16,
        y: i16,
        dx: i8,
        dy: i8,
        accel: bool,
    },
    KeyDown {
        key_idx: u8,
        shift: bool,
        accel: bool,
    },
    Action(u8),
    CommitInline {
        title: String,
        body: String,
    },
}

fn tool_from_u8(v: u8) -> Tool {
    match v % 15 {
        0 => Tool::Select,
        1 => Tool::Hand,
        2 => Tool::Text,
        3 => Tool::Callout,
        4 => Tool::Container,
        5 => Tool::Card,
        6 => Tool::Sticky,
        7 => Tool::Shape(ShapeKind::Rect),
        8 => Tool::Shape(ShapeKind::Ellipse),
        9 => Tool::Pen,
        10 => Tool::Highlighter,
        11 => Tool::Eraser,
        12 => Tool::Sticker("rocket".to_owned()),
        13 => Tool::Arrow,
        _ => Tool::Timeline,
    }
}

fn key_from_u8(v: u8) -> &'static str {
    const KEYS: &[&str] = &[
        "escape",
        "backspace",
        "delete",
        "left",
        "right",
        "up",
        "down",
        "z",
        "y",
        "d",
        "c",
        "x",
        "v",
        "a",
        "g",
        "l",
        "r",
        "s",
        "t",
        "f",
        "p",
        "e",
        "h",
        "[",
        "]",
        "0",
        "1",
        "2",
    ];
    KEYS[(v as usize) % KEYS.len()]
}

fn action_from_u8(v: u8) -> BoardAction {
    match v % 24 {
        0 => BoardAction::Undo,
        1 => BoardAction::Redo,
        2 => BoardAction::DeleteSelection,
        3 => BoardAction::DuplicateSelection,
        4 => BoardAction::CopySelection,
        5 => BoardAction::CutSelection,
        6 => BoardAction::Paste,
        7 => BoardAction::SelectAll,
        8 => BoardAction::Align(AlignOp::Left),
        9 => BoardAction::Align(AlignOp::CenterH),
        10 => BoardAction::Distribute(DistributeAxis::Horizontal),
        11 => BoardAction::TidyGrid,
        12 => BoardAction::Reorder(ZOrderDir::Front),
        13 => BoardAction::Reorder(ZOrderDir::Back),
        14 => BoardAction::GroupSelection,
        15 => BoardAction::UngroupSelection,
        16 => BoardAction::ToggleLockSelection,
        17 => BoardAction::WrapInContainer("Section".to_owned()),
        18 => BoardAction::FitToContent,
        19 => BoardAction::ZoomToSelection,
        20 => BoardAction::ResetZoom,
        21 => BoardAction::ZoomBy(0.15),
        22 => BoardAction::SetFillSelection(WbFill::Leaf),
        _ => BoardAction::SetArrowCurveSelection(ArrowCurve::Orthogonal),
    }
}

fn arb_fuzz_op() -> impl Strategy<Value = FuzzOp> {
    prop_oneof![
        3 => any::<u8>().prop_map(FuzzOp::SetTool),
        4 => (80i16..960, 80i16..640, 0u8..3, 1u8..3, any::<bool>(), any::<bool>()).prop_map(
            |(x, y, btn, clicks, shift, space)| FuzzOp::PointerDown { x, y, btn, clicks, shift, space }
        ),
        4 => (80i16..960, 80i16..640, any::<bool>(), any::<bool>()).prop_map(
            |(x, y, shift, alt)| FuzzOp::PointerMove { x, y, shift, alt }
        ),
        4 => (80i16..960, 80i16..640).prop_map(|(x, y)| FuzzOp::PointerUp { x, y }),
        2 => (80i16..960, 80i16..640, -40i8..40, -40i8..40, any::<bool>()).prop_map(
            |(x, y, dx, dy, accel)| FuzzOp::Wheel { x, y, dx, dy, accel }
        ),
        4 => (any::<u8>(), any::<bool>(), any::<bool>()).prop_map(|(key_idx, shift, accel)| FuzzOp::KeyDown { key_idx, shift, accel }),
        5 => any::<u8>().prop_map(FuzzOp::Action),
        1 => ("[a-zA-Z0-9 ]{0,12}", "[a-zA-Z0-9 ]{0,12}").prop_map(|(title, body)| FuzzOp::CommitInline { title, body }),
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(96))]
    #[test]
    fn proptest_whiteboard_controller_invariants(ops in prop::collection::vec(arb_fuzz_op(), 1..72)) {
        let mut ctrl = WhiteboardController::new(BoardDoc::default());
        ctrl.set_viewport_size(1100.0, 720.0);

        for (step, op) in ops.into_iter().enumerate() {
            let label = format!("step-{step}");
            match op {
                FuzzOp::SetTool(t) => {
                    let _ = ctrl.set_tool(tool_from_u8(t));
                    prop_assert_eq!(ctrl.mode.name(), "idle");
                    prop_assert!(ctrl.active_guides.is_empty());
                }
                FuzzOp::PointerDown { x, y, btn, clicks, shift, space } => {
                    let button = match btn {
                        1 => PointerButton::Secondary,
                        2 => PointerButton::Middle,
                        _ => PointerButton::Primary,
                    };
                    let _ = ctrl.handle_pointer_down(PointerInput {
                        screen_pos: Point2::new(f64::from(x), f64::from(y)),
                        clicks: u32::from(clicks),
                        button,
                        modifiers: Modifiers { shift, space, ..Modifiers::default() },
                        pressure: 0.6,
                    });
                }
                FuzzOp::PointerMove { x, y, shift, alt } => {
                    let _ = ctrl.handle_pointer_move(PointerInput {
                        screen_pos: Point2::new(f64::from(x), f64::from(y)),
                        clicks: 1,
                        button: PointerButton::Primary,
                        modifiers: Modifiers { shift, alt, ..Modifiers::default() },
                        pressure: 0.6,
                    });
                }
                FuzzOp::PointerUp { x, y } => {
                    let _ = ctrl.handle_pointer_up(PointerInput {
                        screen_pos: Point2::new(f64::from(x), f64::from(y)),
                        clicks: 1,
                        button: PointerButton::Primary,
                        modifiers: Modifiers::default(),
                        pressure: 0.5,
                    });
                    prop_assert_eq!(ctrl.mode.name(), "idle");
                    prop_assert!(ctrl.active_guides.is_empty());
                }
                FuzzOp::Wheel { x, y, dx, dy, accel } => {
                    let _ = ctrl.handle_wheel(
                        Point2::new(f64::from(x), f64::from(y)),
                        f64::from(dx),
                        f64::from(dy),
                        true,
                        Modifiers { accel, ..Modifiers::default() },
                    );
                }
                FuzzOp::KeyDown { key_idx, shift, accel } => {
                    let k = key_from_u8(key_idx);
                    let _ = ctrl.handle_key_down(k, Modifiers { shift, accel, ..Modifiers::default() });
                    if k == "escape" && !accel {
                        prop_assert_eq!(ctrl.mode.name(), "idle");
                    }
                }
                FuzzOp::Action(a) => {
                    let _ = ctrl.run_action(action_from_u8(a));
                }
                FuzzOp::CommitInline { title, body } => {
                    if let Some(id) = ctrl.selection.first().cloned() {
                        let _ = ctrl.commit_inline_edit(&id, title, body, None);
                    }
                }
            }
            assert_controller_invariants(&ctrl, &label);
        }

        // Verify Undo -> Redo roundtrip preserves exact element IDs and count.
        let before_ids: Vec<ElementId> = ctrl.doc.elements.iter().map(|e| e.id.clone()).collect();
        if ctrl.history.can_undo() {
            let _ = ctrl.run_action(BoardAction::Undo);
            assert_controller_invariants(&ctrl, "after-undo");
            let _ = ctrl.run_action(BoardAction::Redo);
            assert_controller_invariants(&ctrl, "after-redo");
            let after_ids: Vec<ElementId> = ctrl.doc.elements.iter().map(|e| e.id.clone()).collect();
            prop_assert_eq!(before_ids, after_ids);
        }
    }
}

fn ptr(x: f64, y: f64, button: PointerButton, clicks: u32, modifiers: Modifiers) -> PointerInput {
    PointerInput {
        screen_pos: Point2::new(x, y),
        clicks,
        button,
        modifiers,
        pressure: 0.6,
    }
}

fn run_down(ctrl: &mut WhiteboardController, cov: &mut TransitionCoverage, label: &'static str, input: PointerInput) {
    let from = ctrl.mode.name();
    let _ = ctrl.handle_pointer_down(input);
    cov.record(from, label, ctrl.mode.name(), ctrl.tool.name());
    assert_controller_invariants(ctrl, label);
}

fn run_move(ctrl: &mut WhiteboardController, cov: &mut TransitionCoverage, label: &'static str, input: PointerInput) {
    let from = ctrl.mode.name();
    let _ = ctrl.handle_pointer_move(input);
    cov.record(from, label, ctrl.mode.name(), ctrl.tool.name());
    assert_controller_invariants(ctrl, label);
}

fn run_up(ctrl: &mut WhiteboardController, cov: &mut TransitionCoverage, label: &'static str, input: PointerInput) {
    let from = ctrl.mode.name();
    let _ = ctrl.handle_pointer_up(input);
    cov.record(from, label, ctrl.mode.name(), ctrl.tool.name());
    assert_controller_invariants(ctrl, label);
}

#[test]
fn state_machine_full_transition_coverage_and_ux_regressions() {
    let mut ctrl = WhiteboardController::new(BoardDoc::default());
    ctrl.set_viewport_size(1200.0, 800.0);
    let mut cov = TransitionCoverage::default();

    // 1. DrawingBox across Shape/Sticky/Card/Text/Container/Timeline/Table
    for (tool, x0, y0, x1, y1) in [
        (Tool::Shape(ShapeKind::Rect), 120.0, 120.0, 280.0, 220.0),
        (Tool::Sticky, 340.0, 120.0, 560.0, 260.0),
        (Tool::Card, 620.0, 120.0, 840.0, 260.0),
        (Tool::Text, 120.0, 300.0, 360.0, 344.0),
        (Tool::Container, 100.0, 380.0, 500.0, 620.0),
        (Tool::Timeline, 560.0, 420.0, 1120.0, 500.0),
        (Tool::Table, 560.0, 560.0, 920.0, 720.0),
    ] {
        let _ = ctrl.set_tool(tool);
        run_down(&mut ctrl, &mut cov, "draw-down", ptr(x0, y0, PointerButton::Primary, 1, Modifiers::default()));
        assert_eq!(ctrl.mode.name(), "drawing_box");
        run_move(&mut ctrl, &mut cov, "draw-move", ptr(x1, y1, PointerButton::Primary, 1, Modifiers::default()));
        run_up(&mut ctrl, &mut cov, "draw-up", ptr(x1, y1, PointerButton::Primary, 1, Modifiers::default()));
    }

    // Verify dragged sticky respected custom dragged width (>= 220)
    let sticky = ctrl
        .doc
        .elements
        .iter()
        .find(|e| matches!(e.kind, ElementKind::Shape { shape: ShapeKind::Sticky, .. }))
        .expect("sticky created");
    let sticky_rect = ctrl.lookup[&sticky.id];
    assert!(sticky_rect.w >= 219.0, "dragged sticky width should match drag box, got {}", sticky_rect.w);

    // 2. Sticker click
    let _ = ctrl.set_tool(Tool::Sticker("rocket".to_owned()));
    run_down(
        &mut ctrl,
        &mut cov,
        "sticker-down",
        ptr(960.0, 160.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(
        &mut ctrl,
        &mut cov,
        "sticker-up",
        ptr(960.0, 160.0, PointerButton::Primary, 1, Modifiers::default()),
    );

    // 3. Pen & Highlighter (DrawingInk) + Eraser (Erasing)
    let _ = ctrl.set_tool(Tool::Pen);
    run_down(
        &mut ctrl,
        &mut cov,
        "pen-down",
        ptr(200.0, 700.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    assert_eq!(ctrl.mode.name(), "drawing_ink");
    run_move(
        &mut ctrl,
        &mut cov,
        "pen-move",
        ptr(260.0, 710.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(
        &mut ctrl,
        &mut cov,
        "pen-up",
        ptr(320.0, 700.0, PointerButton::Primary, 1, Modifiers::default()),
    );

    let _ = ctrl.set_tool(Tool::Highlighter);
    run_down(
        &mut ctrl,
        &mut cov,
        "hi-down",
        ptr(200.0, 730.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_move(
        &mut ctrl,
        &mut cov,
        "hi-move",
        ptr(280.0, 730.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(&mut ctrl, &mut cov, "hi-up", ptr(320.0, 730.0, PointerButton::Primary, 1, Modifiers::default()));

    let _ = ctrl.set_tool(Tool::Eraser);
    run_down(
        &mut ctrl,
        &mut cov,
        "era-down",
        ptr(240.0, 705.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    assert_eq!(ctrl.mode.name(), "erasing");
    run_move(
        &mut ctrl,
        &mut cov,
        "era-move",
        ptr(280.0, 705.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(
        &mut ctrl,
        &mut cov,
        "era-up",
        ptr(280.0, 705.0, PointerButton::Primary, 1, Modifiers::default()),
    );

    // 4. ConnectingArrow + DraggingArrowEndpoint
    let rect_id = ctrl.doc.elements[0].id.clone();
    let rect_box = ctrl.lookup[&rect_id];
    let _ = ctrl.set_tool(Tool::Arrow);
    run_down(
        &mut ctrl,
        &mut cov,
        "arrow-down",
        ptr(rect_box.right(), rect_box.center().y, PointerButton::Primary, 1, Modifiers::default()),
    );
    assert_eq!(ctrl.mode.name(), "connecting_arrow");
    run_move(
        &mut ctrl,
        &mut cov,
        "arrow-move",
        ptr(sticky_rect.x, sticky_rect.center().y, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(
        &mut ctrl,
        &mut cov,
        "arrow-up",
        ptr(sticky_rect.x, sticky_rect.center().y, PointerButton::Primary, 1, Modifiers::default()),
    );
    let arrow_id = ctrl.selection.first().cloned().expect("arrow selected");

    // Drag arrow endpoint
    let _ = ctrl.set_tool(Tool::Select);
    ctrl.selection = vec![arrow_id.clone()];
    run_down(
        &mut ctrl,
        &mut cov,
        "arrow-ep-down",
        ptr(sticky_rect.x, sticky_rect.center().y, PointerButton::Primary, 1, Modifiers::default()),
    );
    assert_eq!(ctrl.mode.name(), "dragging_arrow_endpoint");
    run_move(
        &mut ctrl,
        &mut cov,
        "arrow-ep-move",
        ptr(
            sticky_rect.x + 15.0,
            sticky_rect.center().y + 10.0,
            PointerButton::Primary,
            1,
            Modifiers::default(),
        ),
    );
    run_up(
        &mut ctrl,
        &mut cov,
        "arrow-ep-up",
        ptr(
            sticky_rect.x + 15.0,
            sticky_rect.center().y + 10.0,
            PointerButton::Primary,
            1,
            Modifiers::default(),
        ),
    );

    // 5. Select -> Dragging, Resizing, Rotating
    ctrl.selection = vec![rect_id.clone()];
    let rb = ctrl.lookup[&rect_id];
    let rc = ctrl.camera.world_to_screen(rb.center());
    run_down(
        &mut ctrl,
        &mut cov,
        "drag-down",
        ptr(rc.x, rc.y, PointerButton::Primary, 1, Modifiers::default()),
    );
    assert_eq!(ctrl.mode.name(), "dragging");
    run_move(
        &mut ctrl,
        &mut cov,
        "drag-move",
        ptr(rc.x + 24.0, rc.y + 12.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(
        &mut ctrl,
        &mut cov,
        "drag-up",
        ptr(rc.x + 24.0, rc.y + 12.0, PointerButton::Primary, 1, Modifiers::default()),
    );

    // Resize SE corner
    let rb = ctrl.lookup[&rect_id];
    let se = ResizeHandle8::Se.position_on(rb);
    let se_screen = ctrl.camera.world_to_screen(se);
    run_down(
        &mut ctrl,
        &mut cov,
        "resize-down",
        ptr(se_screen.x, se_screen.y, PointerButton::Primary, 1, Modifiers::default()),
    );
    assert_eq!(ctrl.mode.name(), "resizing");
    run_move(
        &mut ctrl,
        &mut cov,
        "resize-move",
        ptr(se_screen.x + 20.0, se_screen.y + 10.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(
        &mut ctrl,
        &mut cov,
        "resize-up",
        ptr(se_screen.x + 20.0, se_screen.y + 10.0, PointerButton::Primary, 1, Modifiers::default()),
    );

    // Rotate handle (24px above top-center)
    let rb = ctrl.lookup[&rect_id];
    let rot_world = Point2::new(rb.center().x, rb.y - 24.0 / ctrl.camera.zoom);
    let rot_screen = ctrl.camera.world_to_screen(rot_world);
    run_down(
        &mut ctrl,
        &mut cov,
        "rot-down",
        ptr(rot_screen.x, rot_screen.y, PointerButton::Primary, 1, Modifiers::default()),
    );
    assert_eq!(ctrl.mode.name(), "rotating");
    run_move(
        &mut ctrl,
        &mut cov,
        "rot-move",
        ptr(rot_screen.x + 30.0, rot_screen.y + 10.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(
        &mut ctrl,
        &mut cov,
        "rot-up",
        ptr(rot_screen.x + 30.0, rot_screen.y + 10.0, PointerButton::Primary, 1, Modifiers::default()),
    );

    // 6. Timeline control & milestone dragging
    let tl = ctrl
        .doc
        .elements
        .iter()
        .find(|e| matches!(e.kind, ElementKind::Timeline { .. }))
        .cloned()
        .expect("timeline created");
    ctrl.selection = vec![tl.id.clone()];
    if let ElementKind::Timeline { points, milestones, .. } = &tl.kind {
        let ctrl_pt = ctrl.camera.world_to_screen(points[0]);
        run_down(
            &mut ctrl,
            &mut cov,
            "tl-ctrl-down",
            ptr(ctrl_pt.x, ctrl_pt.y, PointerButton::Primary, 1, Modifiers::default()),
        );
        assert_eq!(ctrl.mode.name(), "dragging_timeline_control");
        run_move(
            &mut ctrl,
            &mut cov,
            "tl-ctrl-move",
            ptr(ctrl_pt.x, ctrl_pt.y + 12.0, PointerButton::Primary, 1, Modifiers::default()),
        );
        run_up(
            &mut ctrl,
            &mut cov,
            "tl-ctrl-up",
            ptr(ctrl_pt.x, ctrl_pt.y + 12.0, PointerButton::Primary, 1, Modifiers::default()),
        );

        let ms_world = crate::engine::geometry::sample_polyline(points, milestones[1].t.unwrap_or(0.5));
        let ms_pt = ctrl.camera.world_to_screen(ms_world);
        run_down(
            &mut ctrl,
            &mut cov,
            "tl-ms-down",
            ptr(ms_pt.x, ms_pt.y, PointerButton::Primary, 1, Modifiers::default()),
        );
        assert_eq!(ctrl.mode.name(), "dragging_timeline_milestone");
        run_move(
            &mut ctrl,
            &mut cov,
            "tl-ms-move",
            ptr(ms_pt.x + 18.0, ms_pt.y, PointerButton::Primary, 1, Modifiers::default()),
        );
        run_up(
            &mut ctrl,
            &mut cov,
            "tl-ms-up",
            ptr(ms_pt.x + 18.0, ms_pt.y, PointerButton::Primary, 1, Modifiers::default()),
        );
    }

    // 7. Marquee & Panning
    run_down(
        &mut ctrl,
        &mut cov,
        "marquee-down",
        ptr(20.0, 20.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    assert_eq!(ctrl.mode.name(), "marquee");
    run_move(
        &mut ctrl,
        &mut cov,
        "marquee-move",
        ptr(600.0, 300.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(
        &mut ctrl,
        &mut cov,
        "marquee-up",
        ptr(600.0, 300.0, PointerButton::Primary, 1, Modifiers::default()),
    );

    let _ = ctrl.set_tool(Tool::Hand);
    run_down(
        &mut ctrl,
        &mut cov,
        "pan-down",
        ptr(400.0, 400.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    assert_eq!(ctrl.mode.name(), "panning");
    run_move(
        &mut ctrl,
        &mut cov,
        "pan-move",
        ptr(430.0, 420.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(
        &mut ctrl,
        &mut cov,
        "pan-up",
        ptr(430.0, 420.0, PointerButton::Primary, 1, Modifiers::default()),
    );

    // 8. Verify 100% of InteractionMode variants were covered!
    let missing = cov.missing_modes();
    assert!(missing.is_empty(), "uncovered InteractionMode(s): {missing:?}");

    // 9. Regression checks for UX bugs fixed in #445:
    // 9a. macOS GPUI arrow key names ("left"/"right"/"up"/"down") nudge selection.
    let _ = ctrl.set_tool(Tool::Select);
    ctrl.selection = vec![rect_id.clone()];
    let before = ctrl.lookup[&rect_id];
    let _ = ctrl.handle_key_down("right", Modifiers::default());
    let after = ctrl.lookup[&rect_id];
    assert!(after.x > before.x, "GPUI 'right' arrow key must nudge selection");

    // 9b. Locked element resists style mutation, drag, and inline edit.
    let _ = ctrl.run_action(BoardAction::ToggleLockSelection);
    assert!(ctrl.doc.element(&rect_id).unwrap().locked);
    let locked_before = ctrl.doc.element(&rect_id).unwrap().clone();
    let _ = ctrl.run_action(BoardAction::SetFillSelection(WbFill::Berry));
    let _ = ctrl.run_action(BoardAction::SetStrokeStyleSelection(StrokeStyle::Dashed));
    assert_eq!(
        ctrl.doc.element(&rect_id).unwrap(),
        &locked_before,
        "locked element must ignore style mutations"
    );
    assert!(ctrl.commit_inline_edit(&rect_id, "Hacked".into(), String::new(), None).is_empty());

    // 9c. Undo after create prunes selection (no dangling selection IDs).
    let _ = ctrl.set_tool(Tool::Shape(ShapeKind::Rect));
    run_down(
        &mut ctrl,
        &mut cov,
        "tmp-down",
        ptr(80.0, 80.0, PointerButton::Primary, 1, Modifiers::default()),
    );
    run_up(&mut ctrl, &mut cov, "tmp-up", ptr(80.0, 80.0, PointerButton::Primary, 1, Modifiers::default()));
    assert_eq!(ctrl.selection.len(), 1);
    let _ = ctrl.run_action(BoardAction::Undo);
    assert!(ctrl.selection.is_empty(), "undoing creation must prune deleted id from selection");
}
