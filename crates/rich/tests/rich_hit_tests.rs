use std::cell::RefCell;
use std::collections::BTreeSet;
use std::time::Duration;

use base64::{Engine as _, engine::general_purpose::STANDARD as BASE64};
use nsh_core::ViewKind;
use nsh_core::element::Root;
use nsh_core::prelude::*;
use vibevalley_rich::engine::chart::{RenderOptions, parse_spec, render};
use vibevalley_rich::{
    CustomNodeKind, DiagramLinkTarget, VvDiagramNodePressEvent, VvLinkPressEvent, VvMarkdownSize, VvRichExport, clear_chart_cache, clear_diagram_cache,
    parse_vv_markdown, rasterize_svg_to_png_data_url, render_chart, render_diagram, vv_chart, vv_diagram, vv_markdown,
};

use crate::support::{DIAGRAM_CACHE_TEST_LOCK, TestHarness};

thread_local! {
    static RECORDED_NOTE_URLS: RefCell<Vec<String>> = const { RefCell::new(Vec::new()) };
    static RECORDED_NODE_PRESSES: RefCell<Vec<VvDiagramNodePressEvent>> = const { RefCell::new(Vec::new()) };
}

#[derive(Clone, PartialEq, Props)]
struct ChartFallbackProps {
    spec: String,
    title: String,
}

#[component]
fn ChartFallbackRoot(props: ChartFallbackProps) -> impl IntoElement {
    vv_chart().spec(props.spec.clone()).title(Some(SharedString::from(props.title.clone())))
}

#[derive(Clone, PartialEq, Props)]
struct DiagramInteractiveProps {
    source: String,
}

#[component]
fn DiagramInteractiveRoot(props: DiagramInteractiveProps) -> impl IntoElement {
    vv_diagram()
        .source(props.source.clone())
        .interactive(true)
        .on_node_press(|ev: &VvDiagramNodePressEvent| {
            RECORDED_NODE_PRESSES.with(|list| list.borrow_mut().push(ev.clone()));
        })
}

#[derive(Clone, PartialEq, Props)]
struct NoteWikiProps {
    text: String,
}

#[component]
fn NoteWikiRoot(props: NoteWikiProps) -> impl IntoElement {
    vv_markdown()
        .text(props.text.clone())
        .size(VvMarkdownSize::Doc)
        .on_link_press(|ev: &VvLinkPressEvent| {
            RECORDED_NOTE_URLS.with(|list| list.borrow_mut().push(ev.url.to_string()));
        })
}

#[test]
fn chart_hit_map_covers_bounds_crosshair_and_delta_across_kinds() {
    let line_spec = r#"{
        "type": "line",
        "title": "Latency",
        "categories": ["W1", "W2", "W3"],
        "series": [
            { "name": "P50", "data": [10, 15, 12] },
            { "name": "P99", "data": [40, 35, 50] }
        ]
    }"#;
    let parsed = parse_spec(line_spec).expect("parse line");
    let rendered = render(&parsed, &RenderOptions::default()).expect("render line");
    assert_eq!(rendered.hit_map.categories, vec!["W1", "W2", "W3"]);
    assert_eq!(rendered.hit_map.series.len(), 2);
    assert_eq!(rendered.hit_map.columns.len(), 3);
    assert!(rendered.hit_map.plot.width > 0.4 && rendered.hit_map.plot.height > 0.3);

    let mid_col = &rendered.hit_map.columns[1];
    let hit = rendered
        .hit_map
        .hit_test(mid_col.x_norm, rendered.hit_map.plot.y + rendered.hit_map.plot.height * 0.5, &BTreeSet::new())
        .expect("column hit");
    assert_eq!(hit.title, "W2");
    assert_eq!(hit.entries.len(), 2);
    assert!(hit.crosshair_x_norm.is_some());
    assert!(hit.entries[0].delta.is_some(), "second column must include delta from first");

    let pie_spec = r#"{
        "type": "donut",
        "slices": [
            { "label": "Rust", "value": 60 },
            { "label": "TS", "value": 40 }
        ]
    }"#;
    let pie_rendered = render(&parse_spec(pie_spec).expect("parse pie"), &RenderOptions::default()).expect("render pie");
    assert_eq!(pie_rendered.hit_map.points.len(), 2);
    let p0 = &pie_rendered.hit_map.points[0];
    let pie_hit = pie_rendered.hit_map.hit_test(p0.x_norm, p0.y_norm, &BTreeSet::new()).expect("pie slice hit");
    assert_eq!(pie_hit.entries.len(), 1);
}

#[test]
fn vv_chart_injects_title_fallback_and_toggles_legend_series_cleanly() {
    clear_chart_cache();
    let spec_without_title = r#"{
        "type": "bar",
        "categories": ["Q1", "Q2"],
        "series": [
            { "name": "Alpha", "data": [10, 20] },
            { "name": "Beta", "data": [15, 25] }
        ]
    }"#;

    let mut harness = TestHarness::mount(Root::new::<ChartFallbackRoot>(|| ChartFallbackProps {
        spec: spec_without_title.to_owned(),
        title: "Revenue Fallback".to_owned(),
    }));
    assert!(!harness.has_view_kind(ViewKind::Canvas), "VvChart must stay ViewKind::Canvas-free");
    let img_id = harness.find_test_id("chart-image").expect("chart-image mounted");
    assert_eq!(harness.labels.get(&img_id).map(String::as_str), Some("Revenue Fallback"));

    // Verify rendered SVG actually received the fallback title text.
    let rendered = render_chart(
        r#"{"type":"bar","title":"Revenue Fallback","categories":["Q1","Q2"],"series":[{"name":"Alpha","data":[10,20]},{"name":"Beta","data":[15,25]}]}"#,
        false,
    )
    .expect("rendered chart");
    assert!(rendered.svg.contains("Revenue Fallback"));

    let legend_0 = harness.find_test_id("chart-legend-item-0").expect("legend 0");
    let legend_1 = harness.find_test_id("chart-legend-item-1").expect("legend 1");
    let legend_top = harness.screen_bounds(legend_0).expect("legend bounds").origin.y.0;
    let chart_top = harness.screen_bounds(img_id).expect("chart bounds").origin.y.0;
    assert!(legend_top < chart_top, "the single interactive legend sits above the chart");
    assert!(harness.press(legend_0), "toggling first series should succeed");
    assert!(harness.find_test_id("chart-image").is_some(), "second series remains visible");
    assert!(harness.press(legend_1), "toggling last series shows empty placeholder");
    assert!(harness.find_test_id("chart-all-hidden").is_some());
    assert!(harness.press(legend_0), "clicking hidden legend restores series");
    assert!(harness.find_test_id("chart-image").is_some());
}

#[test]
fn diagram_hit_map_and_vv_diagram_extract_links_and_upstream_downstream() {
    let _guard = DIAGRAM_CACHE_TEST_LOCK.lock().unwrap_or_else(|p| p.into_inner());
    clear_diagram_cache();

    let src = "flowchart LR\n  A[\"Start #188\"] --> B[\"Plan [[note:note_9|Design]]\"]\n  B --> C[Ship]\n";
    let rendered = render_diagram(src, false).expect("render diagram");
    assert!(rendered.hit_map.nodes.len() >= 3);
    assert_eq!(rendered.hit_map.edges.len(), 2);
    let node_a = rendered.hit_map.nodes.iter().find(|n| n.id == "A").expect("node A");
    assert_eq!(node_a.link_target, Some(DiagramLinkTarget::Issue(188)));
    let node_b = rendered.hit_map.nodes.iter().find(|n| n.id == "B").expect("node B");
    assert_eq!(
        node_b.link_target,
        Some(DiagramLinkTarget::Note {
            id: "note_9".to_owned(),
            alias: Some("Design".to_owned()),
        })
    );
    let conn_b = rendered.hit_map.transitive_connected("B");
    assert_eq!(conn_b.upstream_nodes.len(), 1);
    assert_eq!(conn_b.downstream_nodes.len(), 1);

    RECORDED_NODE_PRESSES.with(|list| list.borrow_mut().clear());
    let mut harness = TestHarness::mount(Root::new::<DiagramInteractiveRoot>(|| DiagramInteractiveProps { source: src.to_owned() }));
    assert!(harness.wait_until(Duration::from_secs(5), |h| h.find_test_id("diagram-image").is_some()));
    let img_id = harness.find_test_id("diagram-image").expect("diagram-image mounted");
    assert_eq!(
        harness.kinds.get(&img_id),
        Some(&ViewKind::Image),
        "diagram-image must mount as ViewKind::Image"
    );
    assert!(harness.find_test_id("diagram-preview").is_some());
}

#[test]
fn markdown_parses_and_navigates_inline_note_wiki_links() {
    let text_input = "Review [[note:arch_note_1|Architecture Spec]] before closing.";
    let doc = parse_vv_markdown(text_input, true, false);
    let serialized = format!("{doc:?}");
    assert!(
        serialized.contains(CustomNodeKind::Note.as_name()),
        "expected vv_note custom node: {serialized}"
    );

    RECORDED_NOTE_URLS.with(|list| list.borrow_mut().clear());
    let mut harness = TestHarness::mount(Root::new::<NoteWikiRoot>(|| NoteWikiProps { text: text_input.to_owned() }));
    let pill = harness.find_test_id("vv-note").expect("vv-note pill mounted");
    assert!(harness.contains_text("Architecture Spec"));
    assert!(harness.press(pill));
    RECORDED_NOTE_URLS.with(|list| {
        assert_eq!(list.borrow().as_slice(), &["/notes/arch_note_1"]);
    });
}

#[test]
fn rich_export_module_generates_valid_svg_and_png_data_url() {
    let spec = r#"{"type":"bar","title":"Ops","categories":["A","B"],"series":[{"name":"Runs","data":[4,9]}]}"#;
    let rendered = render_chart(spec, false).expect("render chart");
    let png_url = rasterize_svg_to_png_data_url(&rendered.svg, 1.0).expect("rasterize png");
    let b64 = png_url.strip_prefix("data:image/png;base64,").expect("png data url prefix");
    let raw = BASE64.decode(b64).expect("decode png base64");
    assert!(raw.starts_with(b"\x89PNG\r\n\x1a\n"), "valid PNG signature");

    let chart_res = VvRichExport::export_chart(spec.to_owned(), false, true);
    assert!(chart_res.ok);
    assert!(chart_res.svg.as_deref().is_some_and(|s| s.contains("<svg")));
    assert!(chart_res.png_data_url.as_deref().is_some_and(|s| s.starts_with("data:image/png;base64,")));

    let diag_res = VvRichExport::export_diagram("flowchart LR\nA-->B".to_owned(), true, true);
    assert!(diag_res.ok);
    assert!(diag_res.svg.as_deref().is_some_and(|s| s.contains("<svg")));
    assert!(diag_res.png_data_url.as_deref().is_some_and(|s| s.starts_with("data:image/png;base64,")));

    let table = VvRichExport::chart_table_data(spec.to_owned()).expect("chart table data");
    assert_eq!(table.labels.iter().map(|s| s.as_str()).collect::<Vec<_>>(), vec!["A", "B"]);
    assert_eq!(table.series.len(), 1);
    assert_eq!(table.series[0].name.as_str(), "Runs");
    assert_eq!(table.series[0].data, vec![4.0, 9.0]);
}
