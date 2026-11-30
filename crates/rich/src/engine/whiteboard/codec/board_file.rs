use std::fmt;

use serde::Deserialize;
use serde::de::{Deserializer, MapAccess, Visitor};
use serde_json::{Map, Value};

use super::wire::{WhiteboardEntry, WhiteboardEntryKind};

/// The note's `structure/board.json` as written by the desktop: fields of the wrong type read as absent.
#[derive(Default, Deserialize)]
struct BoardFile {
    #[serde(default)]
    grid: Option<Value>,
    #[serde(default)]
    viewport: Option<Value>,
    #[serde(default)]
    elements: Option<OrderedElements>,
}

/// `elements` in file order: an element without `z` is stacked by its position, so a sorted map would restack the board.
#[derive(Default)]
struct OrderedElements(Vec<(String, Map<String, Value>)>);

impl<'de> Deserialize<'de> for OrderedElements {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct ElementsVisitor;
        impl<'de> Visitor<'de> for ElementsVisitor {
            type Value = OrderedElements;
            fn expecting(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
                f.write_str("a map of element id to element object")
            }
            fn visit_map<A: MapAccess<'de>>(self, mut access: A) -> Result<Self::Value, A::Error> {
                let mut out = Vec::new();
                while let Some((id, value)) = access.next_entry::<String, Value>()? {
                    if let Value::Object(fields) = value {
                        out.push((id, fields));
                    }
                }
                Ok(OrderedElements(out))
            }
        }
        deserializer.deserialize_map(ElementsVisitor)
    }
}

fn number_or(viewport: Option<&Value>, key: &str, fallback: f64) -> f64 {
    viewport.and_then(|v| v.get(key)).and_then(Value::as_f64).unwrap_or(fallback)
}

fn json_entry(path: String, value: String, seq: i64) -> WhiteboardEntry {
    WhiteboardEntry {
        note_id: String::new(),
        path,
        kind: WhiteboardEntryKind::Json,
        mime: "application/json".to_owned(),
        size: value.len() as i64,
        rev: seq,
        updated_by: "user".to_owned(),
        updated: 0,
        value: Some(value),
        attachment_id: None,
    }
}

/// The store entries of a note's raw `structure/board.json`: one `board/meta` entry, then one `elements/<id>` entry per
/// object element in file order. A missing or malformed file reads as an empty board.
pub fn board_file_entries(raw: &str, title: &str, seq: i64) -> Vec<WhiteboardEntry> {
    let file: BoardFile = if raw.trim().is_empty() {
        BoardFile::default()
    } else {
        serde_json::from_str(raw).unwrap_or_default()
    };
    let grid = match file.grid {
        Some(grid @ (Value::String(_) | Value::Bool(_))) => grid,
        _ => Value::String("architectural".to_owned()),
    };
    let viewport = file.viewport.as_ref().filter(|v| v.is_object());
    let meta = serde_json::json!({
        "title": title,
        "grid": grid,
        "viewport": {
            "x": number_or(viewport, "x", 0.0),
            "y": number_or(viewport, "y", 0.0),
            "zoom": number_or(viewport, "zoom", 1.0),
        },
    });
    let elements = file.elements.unwrap_or_default().0;
    let mut entries = Vec::with_capacity(elements.len() + 1);
    entries.push(json_entry("board/meta".to_owned(), meta.to_string(), seq));
    for (id, fields) in elements {
        entries.push(json_entry(format!("elements/{id}"), Value::Object(fields).to_string(), seq));
    }
    entries
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::engine::whiteboard::codec::decode_board_entries;

    #[test]
    fn reads_meta_and_elements_in_file_order() {
        let raw = r#"{"version":1,"grid":"dots","viewport":{"x":10,"y":20,"zoom":1.5},
            "elements":{"b":{"id":"b","type":"text","label":"B"},"a":{"id":"a","type":"text","label":"A"},"bad":3}}"#;
        let entries = board_file_entries(raw, "Board", 4);
        let paths: Vec<&str> = entries.iter().map(|e| e.path.as_str()).collect();
        assert_eq!(paths, ["board/meta", "elements/b", "elements/a"]);
        assert!(entries.iter().all(|e| e.rev == 4));

        let doc = decode_board_entries(&entries, 4);
        assert_eq!(doc.meta.title, "Board");
        assert_eq!(doc.elements.len(), 2);
    }

    #[test]
    fn a_missing_or_malformed_file_is_an_empty_board() {
        for raw in ["", "  ", "not json", "[1,2]", r#"{"elements":"nope","grid":7,"viewport":"x"}"#] {
            let entries = board_file_entries(raw, "T", 1);
            assert_eq!(entries.len(), 1, "{raw:?}");
            assert_eq!(entries[0].path, "board/meta");
            let meta: Value = serde_json::from_str(entries[0].value.as_deref().unwrap_or_default()).expect("meta json");
            assert_eq!(meta["grid"], "architectural");
            assert_eq!(meta["viewport"]["zoom"], 1.0);
        }
    }
}
