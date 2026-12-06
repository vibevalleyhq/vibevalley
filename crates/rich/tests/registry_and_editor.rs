use nsh_base::diff_view;
use nsh_base::editor::{EditorHighlighter, EditorTextEdit, EditorToken, editor};
use nsh_core::element::{Registry, Root};
use nsh_core::prelude::*;
use vibevalley_rich::{
    BUNDLED_GRAMMARS, ICON_NAMES, SHIKI_DARK_THEME, SHIKI_LIGHT_THEME, SPECIFIER, ShikiEditorHighlighter, VvDocTableColumn, VvDocTableRow, VvTimelineItem,
    VvTimelineTick, VvTrajectoryStep, highlight_code, icon_shapes, loaded_languages, register_grammar_json, registry, tokenize_scopes, vv_doc_table, vv_icon,
    vv_timeline, vv_trajectory,
};

use crate::support::TestHarness;

#[test]
fn registry_exports_all_components_and_documents_every_export() {
    let set = registry();
    assert_eq!(set.specifier(), Some(SPECIFIER));
    assert_eq!(SPECIFIER, "vibevalley/rich");

    let names: Vec<String> = set.specs().into_iter().map(|s| s.export.clone()).collect();
    assert_eq!(
        names,
        vec![
            "VvBaseGrid",
            "VvCanvas",
            "VvChart",
            "VvCodeBlock",
            "VvDiagram",
            "VvDocTable",
            "VvGenUi",
            "VvIcon",
            "VvMarkdown",
            "VvMotionStage",
            "VvSvgStage",
            "VvTimeline",
            "VvTrajectory",
            "VvWidget"
        ]
    );

    let undocumented = set.undocumented();
    assert!(
        undocumented.is_empty(),
        "every exported component/prop/event must be documented, missing: {undocumented:?}"
    );

    let dts = nsh_core::element::declarations(&set, &[]);
    for expected in [
        "export declare const VvMarkdown:",
        "export declare const VvCodeBlock:",
        "export declare const VvDiagram:",
        "export declare const VvDocTable:",
        "export declare const VvCanvas:",
        "onSelectCell?: (event: VvDocTableCellEvent) => void;",
        "onResizeColumn?: (event: VvDocTableResizeEvent) => void;",
        "export declare const VvChart:",
        "export declare const VvGenUi:",
        "export declare const VvIcon:",
        "export declare const VvSvgStage:",
        "export declare const VvTimeline:",
        "export declare const VvTrajectory:",
        "export declare const VvWidget:",
        "onSelectItem?: (event: VvTimelineItemEvent) => void;",
        "onToggleCollapse?: (event: VvTimelineToggleEvent) => void;",
        "onSelectStep?: (event: VvTrajectoryStepEvent) => void;",
        "onToggleExpand?: (event: VvTrajectoryStepEvent) => void;",
        "onToggleGroup?: (event: VvTrajectoryGroupEvent) => void;",
        "onCopyDetail?: (event: VvTrajectoryStepEvent) => void;",
        "onMarkWrong?: (event: VvTrajectoryStepEvent) => void;",
        "onIssuePress?: (event: VvIssuePressEvent) => void;",
        "onGenUiAction?: (event: VvGenUiActionEvent) => void;",
        "onWidgetStateChange?: (event: VvWidgetStateEvent) => void;",
        "onWidgetAction?: (event: VvWidgetActionEvent) => void;",
        "onStateChange?: (event: VvWidgetStateEvent) => void;",
        "onAction?: (event: VvWidgetActionEvent) => void;",
        "onDiagramPress?: (event: VvDiagramPressEvent) => void;",
        "onPress?: (event: VvDiagramPressEvent) => void;",
        "interactive?: boolean;",
    ] {
        assert!(dts.contains(expected), "generated declarations missing `{expected}`");
    }

    // Merging alongside `nsh_base::registry()` must never panic on name collisions.
    let merged = Registry::merged(&[nsh_base::registry(), set]);
    assert!(merged.specs().len() > 6);
}

#[cfg(feature = "ts-gen")]
#[test]
fn rich_metadata_covers_every_registered_component_and_module_without_unknown_wire_types() {
    let meta = vibevalley_rich::metadata::rich_metadata();
    assert_eq!(meta.specifier, SPECIFIER);
    let comp_names: Vec<&str> = meta.components.iter().map(|c| c.name.as_str()).collect();
    assert_eq!(
        comp_names,
        vec![
            "VvBaseGrid",
            "VvCanvas",
            "VvChart",
            "VvCodeBlock",
            "VvDiagram",
            "VvDocTable",
            "VvGenUi",
            "VvIcon",
            "VvMarkdown",
            "VvMotionStage",
            "VvSvgStage",
            "VvTimeline",
            "VvTrajectory",
            "VvWidget",
        ]
    );
    let mod_names: Vec<&str> = meta.modules.iter().map(|m| m.name.as_str()).collect();
    assert_eq!(mod_names, vec!["VvCore", "VvI18n", "VvPinyin", "VvRichExport"]);
    let core = meta.modules.iter().find(|m| m.name == "VvCore").expect("VvCore module");
    let parse_compare = core.functions.iter().find(|f| f.name == "parseCompareSpec").expect("parseCompareSpec");
    assert_eq!(parse_compare.returns.as_deref(), Some("CompareSpec | null"));
    for m in &meta.modules {
        for f in &m.functions {
            assert_ne!(f.returns.as_deref(), Some("unknown"), "{}::{} leaked unknown wire return", m.name, f.name);
            for p in &f.params {
                assert_ne!(p.ts_type, "unknown", "{}::{}({}) leaked unknown wire param", m.name, f.name, p.name);
            }
        }
    }
}

#[test]
fn bundled_grammars_compile_and_tokenize_across_languages() {
    let loaded = loaded_languages();
    for grammar in BUNDLED_GRAMMARS {
        assert!(
            loaded.iter().any(|l| l == grammar.canonical),
            "bundled grammar {} should load into shared Shiki engine",
            grammar.canonical
        );
    }

    // Rust tokenization in both light and dark modes produces distinct themed colors.
    let rust_src = "// doc comment\npub fn answer() -> u32 {\n    let msg = \"hello\";\n    42\n}";
    let light = highlight_code(rust_src, Some("rs"), false);
    let dark = highlight_code(rust_src, Some("rust"), true);
    assert!(light.highlighted);
    assert!(dark.highlighted);
    assert_eq!(light.theme_name, SHIKI_LIGHT_THEME);
    assert_eq!(dark.theme_name, SHIKI_DARK_THEME);
    assert_ne!(light.fg, dark.fg);
    assert_ne!(light.bg, dark.bg);
    assert_eq!(light.lines.len(), 5);
    assert!(light.lines[0].spans.iter().any(|s| s.font_style.is_italic()));
    assert!(light.lines[1].spans.len() >= 2);

    // Unicode / CJK / emoji content must keep every span on valid UTF-8 char boundaries.
    let unicode_ts = "const 农场: string = \"🌾 VibeValley\"; // 注释";
    let res = highlight_code(unicode_ts, Some("tsx"), false);
    assert!(res.highlighted);
    for line in &res.lines {
        for span in &line.spans {
            assert!(line.text.is_char_boundary(span.range.start));
            assert!(line.text.is_char_boundary(span.range.end));
            assert!(span.range.start < span.range.end);
        }
    }

    // Zig grammar and theme-independent `tokenize_scopes` work on multi-line code.
    let zig_src = "const std = @import(\"std\");\npub fn main() void {}\n";
    let zig_spans = tokenize_scopes(zig_src, "zig");
    assert!(!zig_spans.is_empty());
    assert!(
        zig_spans[0]
            .iter()
            .any(|s| s.scopes.iter().any(|sc| sc.starts_with("support.function.builtin")))
    );
    assert!(zig_spans[1].iter().any(|s| s.scopes.iter().any(|sc| sc.starts_with("storage.type"))));
}

#[test]
fn shiki_editor_highlighter_maps_textmate_scopes_and_tracks_multiline_state() {
    let rust = ShikiEditorHighlighter::for_language("rs");
    assert!(rust.has_grammar());

    let doc = "/* start block comment\nstill inside comment */\npub fn run() {\n    let s = \"ok\";\n    let n = 123;\n}";
    let lines = rust.tokenize_document(doc);
    assert_eq!(lines.len(), 6);

    // Line 0 and line 1 carry multi-line block comment state.
    assert!(lines[0].iter().any(|(_, kind)| *kind == EditorToken::Comment));
    assert!(lines[1].iter().any(|(_, kind)| *kind == EditorToken::Comment));
    // Line 2 has keywords (`pub`, `fn`) and function title (`run`).
    assert!(lines[2].iter().any(|(_, kind)| *kind == EditorToken::Keyword));
    assert!(lines[2].iter().any(|(_, kind)| *kind == EditorToken::Title));
    // Line 3 has string literal.
    assert!(lines[3].iter().any(|(_, kind)| *kind == EditorToken::String));
    // Line 4 has numeric literal.
    assert!(lines[4].iter().any(|(_, kind)| *kind == EditorToken::Number));

    // Diff grammar emits `EditorToken::String` (inserted) and `EditorToken::Deletion` (removed).
    let diff = ShikiEditorHighlighter::for_language("diff");
    assert!(diff.has_grammar());
    let diff_lines = diff.tokenize_document("@@ -1,2 +1,2 @@\n-old line\n+new line");
    assert!(diff_lines[1].iter().any(|(_, kind)| *kind == EditorToken::Deletion));
    assert!(diff_lines[2].iter().any(|(_, kind)| *kind == EditorToken::String));

    // Mermaid custom language highlights comments and keywords.
    let mermaid = ShikiEditorHighlighter::for_language("mmd");
    assert!(mermaid.has_grammar());
    let mmd_lines = mermaid.tokenize_document("%% note\nflowchart LR\n  A --> B");
    assert!(mmd_lines[0].iter().any(|(_, kind)| *kind == EditorToken::Comment));
    assert!(mmd_lines[1].iter().any(|(_, kind)| *kind == EditorToken::Keyword));
}

#[test]
fn shiki_editor_highlighter_edited_rewinds_frontier_cleanly() {
    let mut hl = ShikiEditorHighlighter::for_language("rust");
    assert_eq!(hl.frontier(), 0);
    hl.edited(&EditorTextEdit::lines(0, 0, 5));
    assert_eq!(hl.frontier(), 0);
    // Out-of-bounds edit line must never panic.
    hl.edited(&EditorTextEdit::lines(99, 2, 1));
    assert_eq!(hl.frontier(), 0);
}

#[test]
fn runtime_grammar_loader_registers_custom_textmate_language() {
    let custom_json = r#"{
        "name": "vvtestlang",
        "scopeName": "source.vvtestlang",
        "patterns": [
            { "name": "keyword.control.vvtestlang", "match": "\\b(?:harvest|sow)\\b" },
            { "name": "string.quoted.double.vvtestlang", "begin": "\"", "end": "\"" }
        ]
    }"#;
    let canonical = register_grammar_json(custom_json, &["vvt"]).expect("valid custom grammar");
    assert_eq!(canonical, "vvtestlang");

    let res = highlight_code("sow \"wheat\"", Some("vvt"), false);
    assert!(res.highlighted);
    assert!(res.lines[0].spans.len() >= 2);
}

#[component]
fn EditorAndDiffHarness() -> impl IntoElement {
    view()
        .flex_col()
        .child(
            view()
                .w(px(600.0))
                .h(px(200.0))
                .child(editor().language("main.rs").default_value("pub fn main() { let x = 1; }\n").size_full()),
        )
        .child(
            view().w(px(600.0)).h(px(200.0)).child(
                diff_view()
                    .language("mermaid")
                    .old_value(SharedString::from("flowchart LR\n  A --> B\n"))
                    .new_value(SharedString::from("flowchart LR\n  A --> C\n"))
                    .size_full(),
            ),
        )
}

#[test]
fn registry_setup_mounts_editor_and_diff_view_without_nsh_base_highlight_feature() {
    use std::collections::HashSet;
    use std::time::Duration;

    let mut harness = TestHarness::mount(Root::of::<EditorAndDiffHarness>());
    // Wait for `Editor`'s background highlight pass (driven by our registered ShikiEditorHighlighter)
    // to paint multiple distinct syntax token colors on `pub fn main() { let x = 1; }`.
    let highlighted = harness.wait_until(Duration::from_secs(5), |h| {
        let colors: HashSet<u32> = h
            .texts
            .values()
            .filter(|t| t.text.contains("pub fn main"))
            .flat_map(|t| t.spans.iter().map(|s| s.style.color.0))
            .collect();
        colors.len() >= 2
    });
    assert!(
        highlighted,
        "Editor with `main.rs` should highlight natively via registered ShikiEditorHighlighter even without `nsh-base/highlight`"
    );

    // Wait for `DiffView` (`mermaid` custom language) to highlight too.
    let diff_highlighted = harness.wait_until(Duration::from_secs(5), |h| {
        let colors: HashSet<u32> = h
            .texts
            .values()
            .filter(|t| t.text.contains("flowchart LR"))
            .flat_map(|t| t.spans.iter().map(|s| s.style.color.0))
            .collect();
        colors.len() >= 2
    });
    assert!(
        diff_highlighted,
        "DiffView with custom `mermaid` language should highlight via registered ShikiEditorHighlighter"
    );
}

#[component]
fn IconGalleryHarness() -> impl IntoElement {
    let mut row = view().flex_row().flex_wrap().gap(px(4.0));
    // Mount every registered icon alongside labeled, theme-default, and unknown edge cases.
    for &name in ICON_NAMES {
        row = row.child(vv_icon().name(SharedString::from(name)).size(16.0).color(SharedString::from("#1c1917")));
    }
    row.child(
        vv_icon()
            .name(SharedString::from("close"))
            .size(20.0)
            .color(SharedString::from("#a83a2c"))
            .label(Some(SharedString::from("Close dialog"))),
    )
    .child(
        vv_icon()
            .name(SharedString::from("sidebar"))
            .size(24.0)
            .label(Some(SharedString::from("Theme sidebar"))),
    )
    .child(vv_icon().name(SharedString::from("unknown-icon")).size(16.0))
}

#[test]
fn vv_icon_mounts_all_98_icons_and_exposes_accessible_label() {
    assert_eq!(ICON_NAMES.len(), 98);
    assert!(icon_shapes("chat").is_some());
    assert!(icon_shapes("sidebar").is_some());
    assert!(icon_shapes("sidebarRight").is_some());

    let mut harness = TestHarness::mount(Root::of::<IconGalleryHarness>());
    // 98 catalog icons + 3 edge-case icons = 101 mounted canvas views; only the 100 valid icons emit non-empty drawings.
    let canvas_views = harness.kinds.values().filter(|&&k| k == nsh_core::ViewKind::Canvas).count();
    assert_eq!(canvas_views, 101);
    assert_eq!(harness.canvases.len(), 100);
    assert!(harness.canvases.values().all(|d| !d.ops.is_empty()));

    let labeled = harness.find_label("Close dialog").expect("labeled VvIcon should be discoverable");
    let frame = harness.frames.get(&labeled).expect("labeled VvIcon should have layout bounds");
    assert!((frame.size.width.0 - 20.0).abs() < 0.5);
    assert!((frame.size.height.0 - 20.0).abs() < 0.5);

    // Theme switch repaints the default-color icon with the dark ink color.
    let sidebar_id = harness.find_label("Theme sidebar").expect("theme sidebar VvIcon");
    let light_ops = harness.canvases.get(&sidebar_id).expect("light drawing").ops.clone();
    harness.set_dark(true);
    let dark_ops = harness.canvases.get(&sidebar_id).expect("dark drawing").ops.clone();
    assert_ne!(light_ops, dark_ops, "default-color VvIcon should repaint when light/dark mode flips");
}

#[component]
fn TonedIconHarness() -> impl IntoElement {
    let icon = |label: &'static str| vv_icon().name(SharedString::from("chat")).size(24.0).label(Some(SharedString::from(label)));
    view()
        .flex_row()
        .child(icon("Toned").tone(SharedString::from("on-rail")).alpha(0.65))
        .child(icon("Light reference").color(SharedString::from("rgba(28, 25, 23, 0.65)")))
        .child(icon("Dark reference").color(SharedString::from("rgba(236, 235, 232, 0.65)")))
}

#[test]
fn regression_toned_vv_icon_repaints_from_theme_tokens_on_appearance_switch() {
    let mut tokens = Tokens::default();
    tokens.set_color(
        "on-rail",
        AdaptiveColor {
            light: rgb(0x1c1917).to_hsla(),
            dark: rgb(0xecebe8).to_hsla(),
        },
    );
    let mut harness = TestHarness::mount(Root::of::<TonedIconHarness>().tokens(tokens));
    let ops = |harness: &TestHarness, label: &str| {
        let id = harness.find_label(label).unwrap_or_else(|| panic!("{label} icon"));
        harness.canvases.get(&id).unwrap_or_else(|| panic!("{label} drawing")).ops.clone()
    };

    assert_eq!(ops(&harness, "Toned"), ops(&harness, "Light reference"));
    harness.set_dark(true);
    assert_eq!(
        ops(&harness, "Toned"),
        ops(&harness, "Dark reference"),
        "a toned icon follows the dark token without a new color prop"
    );
    harness.set_dark(false);
    assert_eq!(ops(&harness, "Toned"), ops(&harness, "Light reference"));
}

#[component]
fn TimelineAndTrajectoryHarness() -> impl IntoElement {
    let ticks = vec![
        VvTimelineTick {
            day_index: 0,
            label: "01".into(),
            month_label: Some("Dec".into()),
            weekend: Some(false),
            today: Some(true),
        },
        VvTimelineTick {
            day_index: 1,
            label: "02".into(),
            month_label: None,
            weekend: Some(false),
            today: Some(false),
        },
    ];
    let items = vec![VvTimelineItem {
        id: "i251".into(),
        title: "Native Timeline".into(),
        subtitle: Some("#251".into()),
        start_day: 0.0,
        duration_days: 2.0,
        tone: Some("leaf".into()),
        depth: Some(0),
        is_parent: Some(true),
        collapsed: Some(false),
        selected: Some(true),
        overdue: Some(false),
        progress: Some(0.5),
    }];
    let steps = vec![VvTrajectoryStep {
        seq: 1,
        group_id: Some("turn-1".into()),
        group_title: Some("Turn 1".into()),
        group_summary: Some("Run rich tests".into()),
        kind: "tool".into(),
        kind_label: Some("Tool".into()),
        kind_icon: Some("terminal".into()),
        title: "cargo test".into(),
        subtitle: Some("vibevalley-rich".into()),
        detail: Some("all tests ok".into()),
        tone: Some("ok".into()),
        depth: Some(0),
        start_ms: Some(0.0),
        duration_ms: Some(420.0),
        tokens_label: Some("400 tok".into()),
        expandable: Some(true),
        expanded: Some(true),
        selected: Some(true),
        error: Some(false),
        running: Some(false),
        ..Default::default()
    }];
    view()
        .flex_col()
        .w(px(900.0))
        .h(px(600.0))
        .child(vv_timeline().items(items).ticks(ticks).today_day(Some(0.5)))
        .child(vv_trajectory().steps(steps).total_duration_ms(Some(1000.0)))
}

#[test]
fn vv_timeline_and_vv_trajectory_mount_and_render_in_core() {
    let harness = TestHarness::mount(Root::of::<TimelineAndTrajectoryHarness>());
    let texts = harness.all_text_strings();
    assert!(harness.contains_text("Native Timeline"), "expected timeline item text in {texts:?}");
    assert!(harness.contains_text("cargo test"), "expected trajectory step text in {texts:?}");
    assert!(harness.contains_text("all tests ok"), "expected expanded trajectory detail in {texts:?}");
}

#[component]
fn DocTableHarness() -> impl IntoElement {
    let columns = vec![
        VvDocTableColumn {
            header: "Metric".into(),
            width: Some(180.0),
            align: Some("left".into()),
            sort_dir: None,
        },
        VvDocTableColumn {
            header: "Latency".into(),
            width: Some(120.0),
            align: None,
            sort_dir: Some("asc".into()),
        },
    ];
    let rows = vec![VvDocTableRow {
        cells: vec!["Route switch".into(), "14.2".into()],
        height: None,
        selected: Some(true),
    }];
    view()
        .w(px(640.0))
        .h(px(320.0))
        .child(vv_doc_table().columns(columns).rows(rows).selected_row(Some(0)).selected_col(Some(1)))
}

#[test]
fn vv_doc_table_mounts_and_renders_headers_and_cells_in_core() {
    let harness = TestHarness::mount(Root::of::<DocTableHarness>());
    let texts = harness.all_text_strings();
    assert!(harness.contains_text("Metric"), "expected header text in {texts:?}");
    assert!(harness.contains_text("Latency ^"), "expected sorted header text in {texts:?}");
    assert!(harness.contains_text("Route switch"), "expected cell text in {texts:?}");
    assert!(harness.contains_text("14.2"), "expected numeric cell text in {texts:?}");
}
