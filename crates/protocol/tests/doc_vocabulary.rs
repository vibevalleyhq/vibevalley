//! Doc block fields with a fixed set of values decode into enums: a value outside the set is an error naming it,
//! never a silent fallback.

use serde_json::json;
use vibevalley_protocol::*;

fn decode(block: serde_json::Value) -> Result<DocBlock, String> {
    serde_json::from_value::<DocBlock>(block).map_err(|e| e.to_string())
}

#[test]
fn regression_callout_tone_warning_is_rejected_not_drawn_as_info() {
    let err = decode(json!({ "id": "b1", "type": "callout", "tone": "warning", "text": "x" })).unwrap_err();
    assert!(err.contains("warning") && err.contains("warn"), "{err}");
    let ok = decode(json!({ "id": "b1", "type": "callout", "tone": "warn", "text": "x" })).unwrap();
    assert!(matches!(ok.kind, BlockKind::Callout { tone: CalloutTone::Warn, .. }));
}

#[test]
fn regression_misspelled_vocabularies_are_rejected() {
    let bad = [
        json!({ "id": "c", "type": "chart", "kind": "barr", "labels": [], "series": [] }),
        json!({ "id": "t", "type": "table", "headers": ["a"], "rows": [], "alignments": ["middle"] }),
        json!({ "id": "m", "type": "media", "mediaKind": "", "src": "asset/a.png" }),
        json!({ "id": "l", "type": "issueList", "status": "doing" }),
        json!({ "id": "k", "type": "kpi", "items": [{ "label": "a", "value": "1", "tone": "good" }] }),
        json!({ "id": "w", "type": "widget", "widgetId": "w", "props": "{\"a\":1}" }),
    ];
    for block in bad {
        assert!(decode(block.clone()).is_err(), "decoded {block}");
    }
}

#[test]
fn every_vocabulary_member_round_trips_and_is_listed_for_the_model() {
    let table = vibevalley_protocol::contract::note::doc_vocabulary_markdown();
    let wires = CalloutTone::ALL
        .iter()
        .map(|v| (v.as_str(), serde_json::to_value(v).unwrap()))
        .chain(KpiTone::ALL.iter().map(|v| (v.as_str(), serde_json::to_value(v).unwrap())))
        .chain(ChartKind::ALL.iter().map(|v| (v.as_str(), serde_json::to_value(v).unwrap())))
        .chain(ColumnAlign::ALL.iter().map(|v| (v.as_str(), serde_json::to_value(v).unwrap())))
        .chain(MediaKind::ALL.iter().map(|v| (v.as_str(), serde_json::to_value(v).unwrap())));
    for (wire, value) in wires {
        assert_eq!(value, json!(wire));
        assert!(table.contains(&format!("`{wire}`")), "{wire} missing from the format guide table");
    }
}
