#![allow(clippy::disallowed_types)]

mod support;

use std::cell::RefCell;
use std::collections::BTreeMap;

use nsh_core::element::Root;
use nsh_core::prelude::*;
use nsh_core::{EventKind, EventPayload, ViewKind};
use serde_json::json;
use vibevalley_rich::{
    JsonObject, VvGenUiActionEvent, VvRichExport, VvSvgNodeSelectEvent, clear_svg_stage_cache, prepare_svg_stage, svg_stage_cache_stats, vv_gen_ui,
    vv_svg_stage,
};

use crate::support::{DIAGRAM_CACHE_TEST_LOCK, TestHarness, assert_inline_svg_image};

thread_local! {
    static SELECTED_NODES: RefCell<Vec<VvSvgNodeSelectEvent>> = const { RefCell::new(Vec::new()) };
    static GENUI_ACTIONS: RefCell<Vec<VvGenUiActionEvent>> = const { RefCell::new(Vec::new()) };
}

const SAMPLE_STAGE_SVG: &str = r#"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 220" width="640" height="220">
  <rect data-node="gateway" data-group="ingress" data-step="1" x="24" y="70" width="140" height="64" rx="10" fill="var(--vv-surface)" stroke="var(--vv-line)" stroke-width="1.5"/>
  <text x="94" y="106" text-anchor="middle" fill="var(--vv-ink)" font-size="14" data-bind-text="{{qps}} req/s">0 req/s</text>
  <path data-edge-from="gateway" data-edge-to="outbox" data-step="2" d="M 164 102 L 244 102" stroke="var(--vv-line)" stroke-width="1.5" fill="none"/>
  <rect data-node="outbox" data-group="storage" data-step="2" data-bind-stroke="outboxTone" x="244" y="70" width="150" height="64" rx="10" fill="var(--vv-surface)" stroke="var(--vv-accent)" stroke-width="2"/>
  <text x="319" y="106" text-anchor="middle" fill="var(--vv-ink)" font-size="14">Outbox {{mode}}</text>
  <rect data-node="canary" data-step="*" data-bind-visible="showCanary" x="440" y="70" width="150" height="64" rx="10" fill="var(--vv-accent-soft)" stroke="var(--vv-ok)" stroke-width="1.5"/>
  <rect data-node="legacy" data-step="1,3" data-bind-visible="!hideLegacy" x="440" y="150" width="150" height="44" rx="8" fill="var(--vv-surface)" stroke="var(--vv-warn)" stroke-width="1.5"/>
</svg>"#;

#[derive(Clone, PartialEq, Props)]
struct SvgStageRootProps {
    svg_markup: String,
    state: Option<JsonObject>,
    active_step: Option<u32>,
}

#[component]
fn SvgStageRoot(props: SvgStageRootProps) -> impl IntoElement {
    vv_svg_stage()
        .svg_markup(props.svg_markup.clone())
        .state(props.state.clone())
        .active_step(props.active_step)
        .on_node_select(|ev: &VvSvgNodeSelectEvent| {
            SELECTED_NODES.with(|v| v.borrow_mut().push(ev.clone()));
        })
}

#[derive(Clone, PartialEq, Props)]
struct LinkedGenUiProps {
    spec: String,
    state: Option<JsonObject>,
}

#[component]
fn LinkedGenUiRoot(props: LinkedGenUiProps) -> impl IntoElement {
    vv_gen_ui()
        .spec(props.spec.clone())
        .state(props.state.clone())
        .on_action(|ev: &VvGenUiActionEvent| {
            GENUI_ACTIONS.with(|v| v.borrow_mut().push(ev.clone()));
        })
}

fn json_object(value: serde_json::Value) -> JsonObject {
    let map: BTreeMap<String, serde_json::Value> = value.as_object().expect("object").iter().map(|(k, v)| (k.clone(), v.clone())).collect();
    JsonObject(map)
}

#[test]
fn prepare_svg_stage_injects_theme_bindings_step_dimming_and_usvg_hit_boxes() {
    let state = r#"{"qps":1450,"mode":"WAL","outboxTone":"water","showCanary":false,"hideLegacy":false}"#;
    let light = prepare_svg_stage(SAMPLE_STAGE_SVG, Some(state), Some(1), false).expect("prepare light stage");

    assert!(light.svg.contains("--vv-bg: #fcfcfb"));
    assert!(light.svg.contains("1450 req/s"));
    assert!(light.svg.contains("Outbox WAL"));
    // Step 2 node and edge must be dimmed when active_step = 1.
    assert!(light.svg.contains("opacity=\"0.24\""));
    // Tone binding resolved to Papertrails water color.
    assert!(light.svg.contains("stroke=\"#2c6aa3\""));
    // Hidden node (`showCanary: false`) excluded from visible hit map.
    assert!(!light.hit_map.nodes.iter().any(|n| n.id == "canary"));
    // Negated boolean (`!hideLegacy`) stays visible.
    assert!(light.hit_map.nodes.iter().any(|n| n.id == "legacy"));

    let gw = light.hit_map.nodes.iter().find(|n| n.id == "gateway").expect("gateway node");
    assert_eq!(gw.group.as_deref(), Some("ingress"));
    assert_eq!(gw.steps, vec![1]);
    assert!(gw.bounds.width > 0.15 && gw.bounds.height > 0.2);

    let cx = gw.bounds.x + gw.bounds.width * 0.5;
    let cy = gw.bounds.y + gw.bounds.height * 0.5;
    let hit_idx = light.hit_map.hit_test_node(cx, cy).expect("hit gateway center");
    assert_eq!(light.hit_map.nodes[hit_idx].id, "gateway");

    assert_eq!(light.hit_map.edges.len(), 1);
    assert_eq!(light.hit_map.edges[0].from, "gateway");
    assert_eq!(light.hit_map.edges[0].to, "outbox");
    assert_eq!(light.hit_map.steps, vec![1, 2, 3]);
    assert_eq!(light.hit_map.groups, vec!["ingress", "storage"]);

    // Dark mode resolves distinct background & surface tokens.
    let dark = prepare_svg_stage(SAMPLE_STAGE_SVG, Some(state), Some(0), true).expect("prepare dark stage");
    assert!(dark.svg.contains("--vv-bg: #151413"));
    assert_ne!(light.svg, dark.svg);

    // Export module helper returns valid structured JSON.
    let inspected: serde_json::Value = serde_json::from_str(&VvRichExport::inspect_svg_stage(
        SAMPLE_STAGE_SVG.to_owned(),
        Some(state.to_owned()),
        Some(2),
        false,
    ))
    .expect("inspect json");
    assert_eq!(inspected["ok"], true);
    assert!(inspected["hitMap"]["nodes"].as_array().is_some_and(|a| !a.is_empty()));
    assert!(
        !light.svg.contains(":root"),
        "SVG stage must not emit :root CSS selectors unsupported by simplecss"
    );
}

#[test]
fn prepare_svg_stage_rewrites_author_root_style_selectors() {
    let svg = r#"<svg xmlns="http://www.w3.org/2000/svg" width="200" height="80">
      <style>:root { --custom: #112233; } text { fill: var(--vv-ink); }</style>
      <text x="10" y="40">中文标题</text>
    </svg>"#;
    let prepared = prepare_svg_stage(svg, None, None, false).expect("prepare stage with :root style");
    assert!(!prepared.svg.contains(":root"));
    assert!(prepared.svg.contains("中文标题"));
}

#[test]
fn vv_svg_stage_renders_image_caches_in_lru_and_emits_node_select_events() {
    let _guard = DIAGRAM_CACHE_TEST_LOCK.lock().unwrap_or_else(|p| p.into_inner());
    clear_svg_stage_cache();
    SELECTED_NODES.with(|v| v.borrow_mut().clear());

    let state = r#"{"qps":900,"mode":"Sync","outboxTone":"accent","showCanary":true,"hideLegacy":false}"#;
    let state_obj = json_object(json!({"qps": 900, "mode": "Sync", "outboxTone": "accent", "showCanary": true, "hideLegacy": false}));
    let mut harness = TestHarness::mount(Root::new::<SvgStageRoot>(move || SvgStageRootProps {
        svg_markup: SAMPLE_STAGE_SVG.to_owned(),
        state: Some(state_obj.clone()),
        active_step: Some(1),
    }));

    assert!(harness.has_view_kind(ViewKind::Image));
    assert!(!harness.has_view_kind(ViewKind::Canvas));
    let img_id = harness.find_test_id("svg-stage-image").expect("svg-stage-image");
    let img_src = harness.images.get(&img_id).expect("image src").clone();
    let mounted_svg = assert_inline_svg_image(&img_src);
    assert!(mounted_svg.contains("900 req/s"));

    let stats_first = svg_stage_cache_stats();
    assert_eq!(stats_first.misses, 1);

    // Remounting identical inputs hits LRU cache.
    let state_obj_hit = json_object(json!({"qps": 900, "mode": "Sync", "outboxTone": "accent", "showCanary": true, "hideLegacy": false}));
    let _harness_hit = TestHarness::mount(Root::new::<SvgStageRoot>(move || SvgStageRootProps {
        svg_markup: SAMPLE_STAGE_SVG.to_owned(),
        state: Some(state_obj_hit.clone()),
        active_step: Some(1),
    }));
    assert_eq!(svg_stage_cache_stats().hits, 1);

    // Click inside gateway node bounds on svg-stage-canvas -> emits VvSvgNodeSelectEvent.
    let canvas_id = harness.find_test_id("svg-stage-canvas").expect("svg-stage-canvas");
    let prepared = prepare_svg_stage(SAMPLE_STAGE_SVG, Some(state), Some(1), false).expect("prepare");
    let gw = prepared.hit_map.nodes.iter().find(|n| n.id == "gateway").expect("gateway");
    let click_x = ((gw.bounds.x + gw.bounds.width * 0.5) as f32) * prepared.width;
    let click_y = ((gw.bounds.y + gw.bounds.height * 0.5) as f32) * prepared.height;
    let _ = harness.core.component_event(
        canvas_id,
        EventKind::Press,
        &EventPayload::Press(PressEvent {
            position: Point::new(px(click_x), px(click_y)),
            page_position: Point::new(px(click_x), px(click_y)),
            modifiers: nsh_core::keymap::Modifiers::default(),
            clicks: 1,
        }),
    );
    harness.commit();

    SELECTED_NODES.with(|list| {
        let events = list.borrow();
        assert_eq!(events.len(), 1);
        assert_eq!(events[0].node_id.as_str(), "gateway");
        assert_eq!(events[0].group.as_str(), "ingress");
        assert_eq!(events[0].step, 1);
    });
}

#[test]
fn vv_svg_stage_canvas_and_image_keep_scaled_aspect_in_narrow_container() {
    let _guard = DIAGRAM_CACHE_TEST_LOCK.lock().unwrap_or_else(|p| p.into_inner());
    clear_svg_stage_cache();

    #[component]
    fn NarrowStageRoot() -> impl IntoElement {
        view().w(px(360.0)).child(vv_svg_stage().svg_markup(SAMPLE_STAGE_SVG.to_owned()))
    }

    let harness = TestHarness::mount_with_size(Root::of::<NarrowStageRoot>(), Size::new(px(400.0), px(400.0)));
    let canvas_id = harness.find_test_id("svg-stage-canvas").expect("svg-stage-canvas");
    let img_id = harness.find_test_id("svg-stage-image").expect("svg-stage-image");
    let canvas_frame = harness.frames.get(&canvas_id).expect("canvas frame");
    let img_frame = harness.frames.get(&img_id).expect("image frame");

    assert!(canvas_frame.size.width.0 < 360.0);
    assert!(
        (canvas_frame.size.width.0 - img_frame.size.width.0).abs() <= 1.0 && (canvas_frame.size.height.0 - img_frame.size.height.0).abs() <= 1.0,
        "svg-stage canvas {:?} must match image {:?}",
        canvas_frame.size,
        img_frame.size
    );
    let expected_aspect = 640.0 / 220.0;
    let actual_aspect = canvas_frame.size.width.0 / canvas_frame.size.height.0;
    assert!(
        (actual_aspect - expected_aspect).abs() < 0.04,
        "aspect {actual_aspect:.3} vs {expected_aspect:.3}"
    );
}

#[test]
fn vv_genui_syncs_external_state_json_and_emits_state_json_snapshot_on_action() {
    GENUI_ACTIONS.with(|v| v.borrow_mut().clear());
    let spec = r#"{"op":"state_init","state":{"qps":500,"enabled":false}}
{"op":"set_node","root":true,"node":{"id":"root","kind":"stack","direction":"vertical","gap":8,"children":["m_qps","sw_on"]}}
{"op":"set_node","node":{"id":"m_qps","kind":"metric","label":"Throughput","value":"qps"}}
{"op":"set_node","node":{"id":"sw_on","kind":"switch","bind":"enabled","label":"Turbo"}}
{"op":"done"}"#;

    let mut harness = TestHarness::mount(Root::new::<LinkedGenUiRoot>(|| LinkedGenUiProps {
        spec: spec.to_owned(),
        state: Some(json_object(json!({"qps": 1200}))),
    }));

    assert!(harness.contains_text("1200"));
    let sw_id = harness.find_test_id("genui-switch-sw_on").expect("switch mounted");
    assert!(harness.press(sw_id));

    GENUI_ACTIONS.with(|list| {
        let actions = list.borrow();
        assert_eq!(actions.len(), 1);
        assert_eq!(actions[0].action.as_str(), "state_change");
        let snap: serde_json::Value = serde_json::from_str(actions[0].state_json.as_str()).expect("state_json snapshot");
        assert_eq!(snap["qps"], 1200);
        assert_eq!(snap["enabled"], true);
    });
}
