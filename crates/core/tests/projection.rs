//! VibeValley's TypeScript `reduce`, `effectsOf` and `frameOf` folded these
//! facts (`crates/protocol/golden/projection/*.json`, kept as they
//! were written before the server moved to Rust); ours must say, after
//! every fact, whether it changed anything, the effects it set off and the
//! state, and project the end state into domain slices identically.

use serde_json::Value;
use vibevalley_core::{empty_space_state, game, reduce, slice_bundle};
use vibevalley_protocol::{Fact, GameEffect};

fn diff(path: &str, want: &Value, got: &Value, out: &mut Vec<String>) {
    match (want, got) {
        (Value::Object(a), Value::Object(b)) => {
            for k in a.keys().chain(b.keys().filter(|k| !a.contains_key(*k))) {
                diff(&format!("{path}.{k}"), a.get(k).unwrap_or(&Value::Null), b.get(k).unwrap_or(&Value::Null), out);
            }
        }
        (Value::Array(a), Value::Array(b)) if a.len() == b.len() => {
            for (i, (x, y)) in a.iter().zip(b).enumerate() {
                diff(&format!("{path}[{i}]"), x, y, out);
            }
        }
        _ if want != got => out.push(format!("{path}: want {want}, got {got}")),
        _ => {}
    }
}

/// Where each part of a golden's final `frame` comes from in the projected bundle. Optional parts are absent from
/// the golden when the projection has none. Comparing and rewriting both read this one table.
const FRAME_PARTS: &[(&str, &str, bool)] = &[
    ("/seq", "/seq", false),
    ("/state/issues", "/board/issues", false),
    ("/state/commits", "/board/commits", true),
    ("/state/sessions", "/sessions/sessions", false),
    ("/state/machines", "/sessions/machines", false),
    ("/state/chat", "/collab/chat", true),
    ("/state/connectors", "/collab/connectors", false),
    ("/inbox", "/inbox/items", false),
    ("/state/call", "/inbox/call", false),
    ("/state/callReason", "/inbox/callReason", false),
    ("/state/crons", "/ops/crons", false),
    ("/state/media", "/ops/media", true),
    ("/state/progress", "/farm/progress", true),
    ("/effects", "/farm/effects", false),
];

/// Sets `value` at a JSON pointer whose parent exists, or removes the key when `value` is absent.
fn put(target: &mut Value, pointer: &str, value: Option<Value>) {
    let (parent, key) = pointer.rsplit_once('/').expect("pointer has a key");
    let Some(Value::Object(map)) = target.pointer_mut(parent) else {
        panic!("golden has no object at {parent}")
    };
    match value {
        Some(v) => {
            map.insert(key.to_owned(), v);
        }
        None => {
            map.remove(key);
        }
    }
}

/// The golden as the Rust projection writes it: every fold's facts kept, their outcomes and the final frame
/// recomputed.
fn projected(golden: &Value) -> Value {
    let mut out = golden.clone();
    let mut state = empty_space_state();
    let mut seq = 0;
    let mut all_effects: Vec<GameEffect> = vec![];
    for fold in out["folds"].as_array_mut().unwrap() {
        let fact: Fact = serde_json::from_value(fold["fact"].clone()).unwrap();
        let before = state.clone();
        let changed = !reduce(&mut state, &fact).is_empty();
        let effects = if changed { game::effects_of(&before, &fact) } else { vec![] };
        fold["changed"] = Value::Bool(changed);
        fold["effects"] = serde_json::to_value(&effects).unwrap();
        fold["state"] = serde_json::to_value(&state).unwrap();
        if changed {
            seq += 1;
            all_effects.extend(effects);
        }
    }
    let bundle = serde_json::to_value(slice_bundle(&state, all_effects, seq)).unwrap();
    let frame = &mut out["frame"];
    for (want, got, optional) in FRAME_PARTS {
        let value = bundle.pointer(got).cloned().filter(|v| !(*optional && v.is_null()));
        put(frame, want, value);
    }
    let mut view = bundle["farm"]["view"].clone();
    view["achievements"] = serde_json::to_value(game::standings_of(state.progress.as_ref())).unwrap();
    frame["view"] = view;
    out
}

/// `just gen-goldens` (VIBEVALLEY_WRITE_GOLDENS=1) rewrites the outcomes after a deliberate change; the facts
/// stay as written.
fn scenario(name: &str) {
    let path = format!("{}/../protocol/golden/projection/{name}.json", env!("CARGO_MANIFEST_DIR"));
    let golden: Value = serde_json::from_str(&std::fs::read_to_string(&path).unwrap()).unwrap();
    let got = projected(&golden);
    if std::env::var_os("VIBEVALLEY_WRITE_GOLDENS").is_some() {
        std::fs::write(&path, format!("{}\n", serde_json::to_string_pretty(&got).unwrap())).unwrap();
        return;
    }
    let mut problems = vec![];
    for (i, (want, got)) in golden["folds"].as_array().unwrap().iter().zip(got["folds"].as_array().unwrap()).enumerate() {
        let kind = want["fact"]["type"].as_str().unwrap();
        for part in ["changed", "effects", "state"] {
            diff(&format!("fact {i} ({kind}) {part}"), &want[part], &got[part], &mut problems);
        }
    }
    let absent = Value::Null;
    for (want, _, _) in FRAME_PARTS {
        let pointer = format!("/frame{want}");
        diff(
            want,
            golden.pointer(&pointer).unwrap_or(&absent),
            got.pointer(&pointer).unwrap_or(&absent),
            &mut problems,
        );
    }
    diff("view", &golden["frame"]["view"], &got["frame"]["view"], &mut problems);
    assert!(
        problems.is_empty(),
        "{name}: {} differences (run `just gen-goldens` after a deliberate change)\n{}",
        problems.len(),
        problems.join("\n")
    );
}

#[test]
fn board() {
    scenario("board");
}

#[test]
fn sessions_and_farm() {
    scenario("sessions_and_farm");
}

#[test]
fn chat_crons_and_rest() {
    scenario("chat_crons_and_rest");
}

#[test]
fn families() {
    scenario("families");
}

#[test]
fn reviewed_and_answers() {
    scenario("reviewed_and_answers");
}
