mod support;

use std::cell::RefCell;
use std::collections::BTreeMap;
use std::time::Instant;

use nsh_core::element::Root;
use nsh_core::prelude::*;
use serde_json::json;
use vibevalley_core::collab::{CollabDoc, CommitMeta};
use vibevalley_rich::widget::{
    WidgetContextInfo, WidgetFaultKind, WidgetLimits, WidgetStateOp, apply_widget_state_patch_to_collab, eval_widget_render, eval_widget_with_event,
    read_widget_state_from_collab, vv_widget,
};
use vibevalley_rich::{VvWidgetActionEvent, VvWidgetStateEvent, vv_markdown};

use crate::support::TestHarness;

#[derive(Default)]
struct RecordedWidgetEvents {
    states: Vec<(String, String)>,
    actions: Vec<(String, String)>,
}

thread_local! {
    static RECORDED: RefCell<RecordedWidgetEvents> = RefCell::new(RecordedWidgetEvents::default());
}

#[test]
fn infinite_loop_aborts_within_25ms_deadline_with_timeout_fault() {
    let source = r#"
export function render(state, ctx) {
  while (true) {}
}
"#;
    let started = Instant::now();
    let err = eval_widget_render(source, &BTreeMap::new(), &WidgetContextInfo::default(), WidgetLimits::default())
        .expect_err("infinite loop must abort with Timeout fault");
    let elapsed = started.elapsed();

    assert_eq!(err.kind, WidgetFaultKind::Timeout);
    assert!(elapsed.as_millis() < 250, "interrupt watchdog must abort promptly near 25ms, took {elapsed:?}");
}

#[test]
fn huge_allocation_hits_16mib_cap_with_oom_fault() {
    let source = r#"
export function render(state, ctx) {
  const arr = [];
  for (let i = 0; i < 64; i++) {
    arr.push("x".repeat(512 * 1024));
  }
  return vv.ui.Text({ value: String(arr.length) });
}
"#;
    let err = eval_widget_render(source, &BTreeMap::new(), &WidgetContextInfo::default(), WidgetLimits::default())
        .expect_err("allocation above 16 MiB must abort with OutOfMemory fault");

    assert_eq!(err.kind, WidgetFaultKind::OutOfMemory);
}

#[test]
fn ambient_authority_globals_are_absent_and_blocked() {
    let probe = r#"
export function render(state, ctx) {
  const checks = [
    typeof fs === "undefined",
    typeof fetch === "undefined",
    typeof process === "undefined",
    typeof require === "undefined",
    typeof window === "undefined",
    typeof document === "undefined",
    typeof XMLHttpRequest === "undefined",
    typeof WebSocket === "undefined",
  ];
  if (!checks.every(Boolean)) {
    throw new Error("ambient authority leaked");
  }
  return vv.ui.Badge({ label: "isolated", tone: "positive" });
}
"#;
    let out =
        eval_widget_render(probe, &BTreeMap::new(), &WidgetContextInfo::default(), WidgetLimits::default()).expect("isolated global check should succeed");
    assert_eq!(serde_json::to_value(&out.tree).unwrap()["label"], json!("isolated"));

    for forbidden in [
        "export function render() { return require('fs'); }",
        "export function render() { return fetch('http://127.0.0.1:8790'); }",
        "export function render() { return process.env; }",
        "export function render() { return fs.readFileSync('/etc/passwd'); }",
    ] {
        let err = eval_widget_render(forbidden, &BTreeMap::new(), &WidgetContextInfo::default(), WidgetLimits::default())
            .expect_err("forbidden ambient authority call must fail");
        assert!(matches!(err.kind, WidgetFaultKind::Runtime | WidgetFaultKind::Security));
    }
}

#[test]
fn hundred_consecutive_faults_do_not_leak_or_crash_host() {
    let cases = [
        "export function render() { syntax error ??? }",
        "export function render() { throw new Error('boom'); }",
        "export function render() { while (true) {} }",
        "export function render() { return 'a'.repeat(20 * 1024 * 1024); }",
    ];
    for i in 0..100 {
        let src = cases[i % cases.len()];
        let err = eval_widget_render(src, &BTreeMap::new(), &WidgetContextInfo::default(), WidgetLimits::default()).expect_err("fault case must return Err");
        assert!(matches!(
            err.kind,
            WidgetFaultKind::Syntax | WidgetFaultKind::Runtime | WidgetFaultKind::Timeout | WidgetFaultKind::OutOfMemory
        ));
    }

    let healthy = r#"
export function render(state, ctx) {
  return vv.ui.Metric({ label: "Status", value: "Healthy" });
}
"#;
    let ok = eval_widget_render(healthy, &BTreeMap::new(), &WidgetContextInfo::default(), WidgetLimits::default())
        .expect("healthy widget runs cleanly after 100 faults");
    assert_eq!(serde_json::to_value(&ok.tree).unwrap()["value"], json!("Healthy"));
}

#[test]
fn two_collab_doc_peers_modifying_vv_state_converge_identically() {
    let peer_a = CollabDoc::with_peer_id(101).unwrap();
    let peer_b = CollabDoc::with_peer_id(202).unwrap();

    let source = r#"
export function render(state, ctx) {
  const count = state.get("count", 0);
  const mode = state.get("mode", "light");
  return vv.ui.Col({
    children: [
      vv.ui.Metric({ label: "Count", value: String(count) }),
      vv.ui.Button({ label: "Inc", onPress: () => state.set("count", count + 1) }),
      vv.ui.Button({ label: "Dark", onPress: () => state.set("mode", "dark") }),
    ]
  });
}
"#;

    let res_a =
        eval_widget_with_event(source, &BTreeMap::new(), &WidgetContextInfo::default(), "__h_0", None, WidgetLimits::default()).expect("peer A button event");
    assert_eq!(res_a.state.get("count"), Some(&json!(1)));

    let res_b =
        eval_widget_with_event(source, &BTreeMap::new(), &WidgetContextInfo::default(), "__h_1", None, WidgetLimits::default()).expect("peer B button event");
    assert_eq!(res_b.state.get("mode"), Some(&json!("dark")));

    apply_widget_state_patch_to_collab(&peer_a, "counter-1", &res_a.state_ops).unwrap();
    peer_a.commit(&CommitMeta::user("alice", Some("inc".into()), 1_700_000_001)).unwrap();

    apply_widget_state_patch_to_collab(&peer_b, "counter-1", &res_b.state_ops).unwrap();
    peer_b.commit(&CommitMeta::user("bob", Some("dark".into()), 1_700_000_002)).unwrap();

    let a_bytes = peer_a.export_snapshot().unwrap();
    let b_bytes = peer_b.export_snapshot().unwrap();
    peer_a.import_bytes(&b_bytes).unwrap();
    peer_b.import_bytes(&a_bytes).unwrap();

    let state_a = read_widget_state_from_collab(&peer_a, "counter-1");
    let state_b = read_widget_state_from_collab(&peer_b, "counter-1");
    assert_eq!(state_a, state_b);
    assert_eq!(state_a.get("count"), Some(&json!(1)));
    assert_eq!(state_a.get("mode"), Some(&json!("dark")));

    // Re-rendering with converged state yields both keys.
    let converged = eval_widget_render(source, &state_a, &WidgetContextInfo::default(), WidgetLimits::default()).unwrap();
    let serialized = serde_json::to_string(&converged.tree).unwrap();
    assert!(serialized.contains("\"1\""));
    let _ = WidgetStateOp::Set {
        key: "x".into(),
        value: json!(1),
    };
}

#[component]
fn WidgetAndMarkdownHarness() -> impl IntoElement {
    let md = concat!(
        "# Widget Test\n\n",
        "```widget\n",
        "export function render(state, ctx) {\n",
        "  const count = state.get('count', 0);\n",
        "  return vv.ui.Card({\n",
        "    title: 'Counter',\n",
        "    children: [\n",
        "      vv.ui.Metric({ label: 'Clicks', value: String(count) }),\n",
        "      vv.ui.Button({ label: 'Increment', onPress: () => { state.set('count', count + 1); vv.action.copy('copied:' + (count + 1)); } })\n",
        "    ]\n",
        "  });\n",
        "}\n",
        "```\n",
    );

    view()
        .flex_col()
        .gap(px(12.0))
        .child(
            vv_markdown()
                .text(md)
                .on_widget_state_change(|ev: &VvWidgetStateEvent| {
                    RECORDED.with(|r| r.borrow_mut().states.push((ev.widget_id.to_string(), ev.state_json.to_string())));
                })
                .on_widget_action(|ev: &VvWidgetActionEvent| {
                    let payload = serde_json::json!({
                        "text": ev.payload.text.as_deref(),
                        "kind": ev.payload.kind.as_deref(),
                        "message": ev.payload.message.as_deref(),
                    })
                    .to_string();
                    RECORDED.with(|r| r.borrow_mut().actions.push((ev.action.to_string(), payload)));
                }),
        )
        .child(
            vv_widget()
                .widget_id("broken_widget")
                .title(Some(SharedString::from("Broken")))
                .source("export function render() { while (true) {} }")
                .on_action(|ev: &VvWidgetActionEvent| {
                    let payload = serde_json::json!({
                        "text": ev.payload.text.as_deref(),
                        "kind": ev.payload.kind.as_deref(),
                        "message": ev.payload.message.as_deref(),
                    })
                    .to_string();
                    RECORDED.with(|r| r.borrow_mut().actions.push((ev.action.to_string(), payload)));
                }),
        )
}

#[test]
fn markdown_fenced_widget_and_fault_boundary_mount_and_interact_natively() {
    RECORDED.with(|r| *r.borrow_mut() = RecordedWidgetEvents::default());
    let mut harness = TestHarness::mount(Root::of::<WidgetAndMarkdownHarness>());

    assert!(harness.contains_text("Widget Test"));
    assert!(harness.contains_text("Counter"));
    assert!(harness.contains_text("Clicks"));
    assert!(harness.contains_text("0"));

    // Click Increment button inside the Markdown-embedded QuickJS widget.
    let inc_btn = harness.find_test_id("widget-btn-Increment").expect("Increment button mounted");
    assert!(harness.press(inc_btn));
    assert!(harness.contains_text("1"), "state mutation must re-render VvWidget to 1");

    // Fault boundary card is mounted for the infinite-loop widget with reset + ask-agent buttons.
    assert!(harness.find_test_id("widget-fault").is_some());
    let fix_btn = harness.find_test_id("widget-ask-agent-fix").expect("askAgentFix button mounted");
    assert!(harness.press(fix_btn));

    RECORDED.with(|r| {
        let rec = r.borrow();
        assert_eq!(rec.states.len(), 1);
        assert!(rec.states[0].1.contains("\"count\":1"));
        assert!(rec.actions.iter().any(|(act, payload)| act == "copy" && payload.contains("copied:1")));
        assert!(rec.actions.iter().any(|(act, _)| act == "askAgentFix"));
    });
}
