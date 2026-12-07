use std::fmt;

use serde::Deserialize;
use serde::de::{Deserializer, MapAccess, Visitor};
use serde_json::{Map, Value, json};

use super::super::model::{BoardDoc, BoardViewport, ExtraFields, GridStyle};
use super::decode::decode_element_value;
use super::encode::encode_element_value;
use super::wire::{WhiteboardEntry, WhiteboardEntryKind, compact_json};

/// The note's `structure/board.json` as written by desktop and server: fields of the wrong type read as absent.
#[derive(Default, Deserialize)]
struct BoardFile {
    #[serde(default)]
    version: Option<i64>,
    #[serde(default)]
    grid: Option<Value>,
    #[serde(default)]
    theme: Option<String>,
    #[serde(default)]
    background: Option<String>,
    #[serde(default)]
    viewport: Option<Value>,
    #[serde(default)]
    elements: Option<OrderedElements>,
    #[serde(flatten)]
    extra: std::collections::BTreeMap<String, Value>,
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

pub fn grid_style_from_value(value: Option<&Value>) -> GridStyle {
    match value {
        Some(Value::Bool(false)) => GridStyle::None,
        Some(Value::Bool(true)) | None => GridStyle::Architectural,
        Some(Value::String(s)) => match s.trim().to_ascii_lowercase().as_str() {
            "dots" | "dot" => GridStyle::Dots,
            "none" | "off" | "false" => GridStyle::None,
            _ => GridStyle::Architectural,
        },
        _ => GridStyle::Architectural,
    }
}

pub fn grid_style_str(grid: GridStyle) -> &'static str {
    match grid {
        GridStyle::Architectural => "architectural",
        GridStyle::Dots => "dots",
        GridStyle::None => "none",
    }
}

fn number_or(viewport: Option<&Value>, key: &str, fallback: f64) -> f64 {
    viewport.and_then(|v| v.get(key)).and_then(Value::as_f64).unwrap_or(fallback)
}

pub fn viewport_from_value(viewport: Option<&Value>) -> BoardViewport {
    let vp = viewport.filter(|v| v.is_object());
    BoardViewport {
        x: number_or(vp, "x", 0.0),
        y: number_or(vp, "y", 0.0),
        zoom: number_or(vp, "zoom", 1.0),
    }
}

fn board_file_to_doc(file: BoardFile, title: &str, seq: i64, normalize_z: bool) -> BoardDoc {
    let mut doc = BoardDoc {
        version: file.version.unwrap_or(super::super::CANVAS_SCHEMA_VERSION),
        theme: file.theme.or_else(|| Some("warm".to_owned())),
        viewport: viewport_from_value(file.viewport.as_ref()),
        seq,
        extra: ExtraFields(file.extra),
        ..BoardDoc::default()
    };
    doc.meta.title = title.to_owned();
    doc.meta.grid = grid_style_from_value(file.grid.as_ref());
    doc.meta.background = file.background;

    for (id, fields) in file.elements.unwrap_or_default().0 {
        if let Ok(mut el) = decode_element_value(&id, seq, &Value::Object(fields)) {
            if normalize_z && el.z == 0 {
                el.z = (doc.elements.len() + 1) as i32;
            }
            doc.elements.push(el);
        }
    }
    if normalize_z {
        doc.sort_by_z();
    }
    doc
}

/// Errors raised while strictly parsing or encoding `structure/board.json`.
#[derive(Debug, thiserror::Error)]
pub enum BoardCodecError {
    #[error("invalid board JSON: {0}")]
    InvalidJson(#[source] serde_json::Error),
    #[error("board JSON root must be an object")]
    RootNotObject,
    #[error("serialize board JSON: {0}")]
    Serialize(#[source] serde_json::Error),
}

/// Strictly parses `structure/board.json` into a typed [`BoardDoc`].
pub fn parse_board_json(raw: &str) -> Result<BoardDoc, BoardCodecError> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return Ok(BoardDoc::default());
    }
    let val: Value = serde_json::from_str(trimmed).map_err(BoardCodecError::InvalidJson)?;
    if !val.is_object() {
        return Err(BoardCodecError::RootNotObject);
    }
    let file: BoardFile = serde_json::from_value(val).map_err(BoardCodecError::InvalidJson)?;
    Ok(board_file_to_doc(file, "", 0, false))
}

/// Tolerantly decodes `structure/board.json` directly into a typed [`BoardDoc`] for the interactive whiteboard
/// without going through intermediate JSON-stringified `WhiteboardEntry` records.
pub fn decode_board_json(raw: &str, title: &str, seq: i64) -> BoardDoc {
    let file: BoardFile = if raw.trim().is_empty() {
        BoardFile::default()
    } else {
        serde_json::from_str(raw).unwrap_or_default()
    };
    board_file_to_doc(file, title, seq, true)
}

/// Serializes a typed [`BoardDoc`] to canonical `structure/board.json` (with trailing newline).
pub fn encode_board_json(doc: &BoardDoc) -> Result<String, BoardCodecError> {
    let mut root: Map<String, Value> = doc.extra.0.iter().map(|(k, v)| (k.clone(), v.clone())).collect();
    root.insert("version".to_owned(), json!(doc.version));
    root.insert("grid".to_owned(), json!(grid_style_str(doc.meta.grid)));
    if let Some(ref theme) = doc.theme {
        root.insert("theme".to_owned(), json!(theme));
    }
    if let Some(ref bg) = doc.meta.background {
        root.insert("background".to_owned(), json!(bg));
    }
    root.insert(
        "viewport".to_owned(),
        json!({
            "x": doc.viewport.x,
            "y": doc.viewport.y,
            "zoom": doc.viewport.zoom,
        }),
    );
    let mut elements_map = Map::new();
    for el in &doc.elements {
        elements_map.insert(el.id.0.clone(), compact_json(encode_element_value(el)));
    }
    root.insert("elements".to_owned(), Value::Object(elements_map));
    let mut out = serde_json::to_string_pretty(&Value::Object(root)).map_err(BoardCodecError::Serialize)?;
    out.push('\n');
    Ok(out)
}

/// Builds the canonical `board/meta` JSON value stored in Loro CRDT entries.
pub fn encode_board_meta_value(doc: &BoardDoc) -> Value {
    let mut meta = Map::new();
    meta.insert("grid".to_owned(), json!(grid_style_str(doc.meta.grid)));
    if let Some(ref theme) = doc.theme {
        meta.insert("theme".to_owned(), json!(theme));
    }
    if let Some(ref bg) = doc.meta.background {
        meta.insert("background".to_owned(), json!(bg));
    }
    meta.insert(
        "viewport".to_owned(),
        json!({
            "x": doc.viewport.x,
            "y": doc.viewport.y,
            "zoom": doc.viewport.zoom,
        }),
    );
    Value::Object(meta)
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
    let vp = viewport_from_value(file.viewport.as_ref());
    let meta = json!({
        "title": title,
        "grid": grid,
        "viewport": {
            "x": vp.x,
            "y": vp.y,
            "zoom": vp.zoom,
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
    use super::super::decode_board_entries;
    use super::*;

    #[test]
    fn reads_meta_and_elements_in_file_order() {
        let raw = r#"{"version":1,"grid":"dots","viewport":{"x":10,"y":20,"zoom":1.5},
            "elements":{"b":{"id":"b","type":"text","label":"B"},"a":{"id":"a","type":"text","label":"A"},"bad":3}}"#;
        let entries = board_file_entries(raw, "Board", 4);
        let paths: Vec<&str> = entries.iter().map(|e| e.path.as_str()).collect();
        assert_eq!(paths, ["board/meta", "elements/b", "elements/a"]);
        assert!(entries.iter().all(|e| e.rev == 4));

        let via_entries = decode_board_entries(&entries, 4);
        let direct = decode_board_json(raw, "Board", 4);
        assert_eq!(direct.meta, via_entries.meta);
        assert_eq!(direct.elements, via_entries.elements);
        assert_eq!(direct.viewport, BoardViewport { x: 10.0, y: 20.0, zoom: 1.5 });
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

            let direct = decode_board_json(raw, "T", 1);
            assert!(direct.elements.is_empty());
            assert_eq!(direct.meta.grid, GridStyle::Architectural);
            assert_eq!(direct.viewport.zoom, 1.0);
        }
    }
}
