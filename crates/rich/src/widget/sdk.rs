//! Typed `vv.*` SDK contracts, structured fault boundaries, and Loro CRDT state convergence helpers.

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_json::{Map, Value, json};
use vibevalley_core::collab::{CollabDoc, CollabError};

/// Closed classification of sandbox faults caught by the QuickJS widget boundary.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum WidgetFaultKind {
    EmptySource,
    Syntax,
    Runtime,
    Timeout,
    OutOfMemory,
    Security,
    InvalidOutput,
}

impl WidgetFaultKind {
    /// Human-readable badge label for the fault boundary card.
    pub const fn badge_label(self) -> &'static str {
        match self {
            Self::EmptySource => "EmptySource",
            Self::Syntax => "SyntaxError",
            Self::Runtime => "RuntimeError",
            Self::Timeout => "Timeout",
            Self::OutOfMemory => "OutOfMemory",
            Self::Security => "SecurityError",
            Self::InvalidOutput => "InvalidOutput",
        }
    }
}

/// Structured fault payload returned when widget compilation, evaluation, or rendering fails.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WidgetFault {
    pub kind: WidgetFaultKind,
    pub message: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub line: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub column: Option<u32>,
}

impl WidgetFault {
    pub fn new(kind: WidgetFaultKind, message: impl Into<String>) -> Self {
        Self {
            kind,
            message: message.into(),
            line: None,
            column: None,
        }
    }

    pub fn with_location(mut self, line: Option<u32>, column: Option<u32>) -> Self {
        self.line = line;
        self.column = column;
        self
    }
}

/// Papertrails semantic theme context exposed to widgets as `ctx.theme` / `vv.context.theme`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WidgetThemeContext {
    pub dark: bool,
    pub reduce_motion: bool,
    pub tokens: BTreeMap<String, String>,
}

impl WidgetThemeContext {
    pub fn for_mode(dark: bool, reduce_motion: bool) -> Self {
        let mut tokens = BTreeMap::new();
        if dark {
            tokens.insert("page".to_owned(), "#151413".to_owned());
            tokens.insert("side".to_owned(), "#1b1a18".to_owned());
            tokens.insert("ink".to_owned(), "#ecebe8".to_owned());
            tokens.insert("muted".to_owned(), "#a9a49e".to_owned());
            tokens.insert("accent".to_owned(), "#7fae4f".to_owned());
            tokens.insert("berry".to_owned(), "#e47d6d".to_owned());
            tokens.insert("water".to_owned(), "#6aa6dc".to_owned());
            tokens.insert("wheat".to_owned(), "#e5a93c".to_owned());
        } else {
            tokens.insert("page".to_owned(), "#fcfcfb".to_owned());
            tokens.insert("side".to_owned(), "#f6f5f3".to_owned());
            tokens.insert("ink".to_owned(), "#1c1917".to_owned());
            tokens.insert("muted".to_owned(), "#5e5852".to_owned());
            tokens.insert("accent".to_owned(), "#4d7a2a".to_owned());
            tokens.insert("berry".to_owned(), "#a83a2c".to_owned());
            tokens.insert("water".to_owned(), "#2c6aa3".to_owned());
            tokens.insert("wheat".to_owned(), "#e5a93c".to_owned());
        }
        Self { dark, reduce_motion, tokens }
    }
}

/// Read-only host context injected into `vv.context` and passed as `ctx` to `render(state, ctx)`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WidgetContextInfo {
    pub theme: WidgetThemeContext,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub note: Option<Value>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub base: Option<Value>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub issue: Option<Value>,
    #[serde(default)]
    pub props: Value,
}

impl Default for WidgetContextInfo {
    fn default() -> Self {
        Self {
            theme: WidgetThemeContext::for_mode(false, false),
            note: None,
            base: None,
            issue: None,
            props: Value::Object(Map::new()),
        }
    }
}

/// Emitted user-gesture host action from `vv.action.*`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WidgetAction {
    pub action: String,
    #[serde(default)]
    pub payload: Value,
}

/// Incremental state mutation emitted by `state.set`, `state.update`, or `state.delete`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "op", rename_all = "camelCase")]
pub enum WidgetStateOp {
    Set { key: String, value: Value },
    Delete { key: String },
}

/// Batch of state changes produced by a widget event handler.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WidgetStatePatch {
    pub ops: Vec<WidgetStateOp>,
    pub next_state: BTreeMap<String, Value>,
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum WidgetAlign {
    #[default]
    Start,
    Center,
    End,
    Stretch,
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum WidgetTone {
    #[default]
    Default,
    Muted,
    Accent,
    Positive,
    Warning,
    Danger,
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum WidgetTextSize {
    Xs,
    Sm,
    #[default]
    Md,
    Lg,
    Xl,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WidgetTabItem {
    pub id: String,
    pub label: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub on_select: Option<String>,
    #[serde(default)]
    pub children: Vec<WidgetNode>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WidgetSelectOption {
    pub value: String,
    pub label: String,
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum WidgetTextAlign {
    #[default]
    Left,
    Center,
    Right,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WidgetTableColumn {
    pub label: String,
    #[serde(default)]
    pub align: WidgetTextAlign,
}

/// Closed declarative draw command for `vv.ui.Canvas2D` compiled into safe SVG markup.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "op", rename_all = "camelCase")]
pub enum WidgetCanvasCmd {
    Rect {
        x: f32,
        y: f32,
        w: f32,
        h: f32,
        #[serde(default)]
        rx: Option<f32>,
        #[serde(default)]
        fill: Option<String>,
        #[serde(default)]
        stroke: Option<String>,
    },
    Circle {
        cx: f32,
        cy: f32,
        r: f32,
        #[serde(default)]
        fill: Option<String>,
        #[serde(default)]
        stroke: Option<String>,
    },
    Line {
        x1: f32,
        y1: f32,
        x2: f32,
        y2: f32,
        #[serde(default)]
        stroke: Option<String>,
        #[serde(default, rename = "strokeWidth")]
        stroke_width: Option<f32>,
    },
    Text {
        x: f32,
        y: f32,
        text: String,
        #[serde(default)]
        fill: Option<String>,
        #[serde(default)]
        size: Option<f32>,
    },
    Path {
        d: String,
        #[serde(default)]
        fill: Option<String>,
        #[serde(default)]
        stroke: Option<String>,
        #[serde(default, rename = "strokeWidth")]
        stroke_width: Option<f32>,
    },
}

/// Declarative UI tree node emitted by `vv.ui.*` inside the QuickJS widget sandbox.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum WidgetNode {
    Row {
        #[serde(default = "default_gap")]
        gap: f32,
        #[serde(default)]
        align: WidgetAlign,
        #[serde(default = "default_true")]
        wrap: bool,
        #[serde(default)]
        children: Vec<WidgetNode>,
    },
    Col {
        #[serde(default = "default_gap")]
        gap: f32,
        #[serde(default)]
        align: WidgetAlign,
        #[serde(default)]
        children: Vec<WidgetNode>,
    },
    Grid {
        #[serde(default = "default_cols")]
        columns: u8,
        #[serde(default = "default_gap")]
        gap: f32,
        #[serde(default)]
        children: Vec<WidgetNode>,
    },
    Card {
        #[serde(default)]
        title: Option<String>,
        #[serde(default)]
        subtitle: Option<String>,
        #[serde(default)]
        children: Vec<WidgetNode>,
    },
    Tabs {
        #[serde(default)]
        active: Option<String>,
        #[serde(default)]
        tabs: Vec<WidgetTabItem>,
    },
    Button {
        label: String,
        #[serde(default)]
        tone: WidgetTone,
        #[serde(default)]
        disabled: bool,
        #[serde(default, rename = "onPress")]
        on_press: Option<String>,
    },
    Slider {
        label: String,
        value: f64,
        #[serde(default)]
        min: f64,
        #[serde(default = "default_slider_max")]
        max: f64,
        #[serde(default = "default_slider_step")]
        step: f64,
        #[serde(default)]
        unit: Option<String>,
        #[serde(default, rename = "onChange")]
        on_change: Option<String>,
    },
    Switch {
        label: String,
        checked: bool,
        #[serde(default, rename = "onChange")]
        on_change: Option<String>,
    },
    Select {
        label: String,
        selected: String,
        #[serde(default)]
        options: Vec<WidgetSelectOption>,
        #[serde(default, rename = "onChange")]
        on_change: Option<String>,
    },
    Input {
        #[serde(default)]
        label: Option<String>,
        #[serde(default)]
        value: String,
        #[serde(default)]
        placeholder: Option<String>,
        #[serde(default, rename = "onChange")]
        on_change: Option<String>,
        #[serde(default, rename = "onSubmit")]
        on_submit: Option<String>,
    },
    Table {
        #[serde(default)]
        columns: Vec<WidgetTableColumn>,
        #[serde(default)]
        rows: Vec<Vec<String>>,
    },
    Canvas2D {
        #[serde(default = "default_canvas_w")]
        width: f32,
        #[serde(default = "default_canvas_h")]
        height: f32,
        #[serde(default)]
        commands: Vec<WidgetCanvasCmd>,
        #[serde(default)]
        markup: Option<String>,
    },
    Svg {
        markup: String,
        #[serde(default)]
        width: Option<f32>,
        #[serde(default)]
        height: Option<f32>,
    },
    Markdown {
        text: String,
    },
    Chart {
        spec: Value,
        #[serde(default)]
        title: Option<String>,
    },
    Diagram {
        source: String,
        #[serde(default, rename = "maxWidth")]
        max_width: Option<f32>,
    },
    Code {
        code: String,
        #[serde(default)]
        language: Option<String>,
    },
    Metric {
        label: String,
        value: String,
        #[serde(default)]
        delta: Option<String>,
        #[serde(default)]
        tone: WidgetTone,
    },
    Badge {
        label: String,
        #[serde(default)]
        tone: WidgetTone,
    },
    Text {
        value: String,
        #[serde(default)]
        tone: WidgetTone,
        #[serde(default)]
        size: WidgetTextSize,
        #[serde(default)]
        mono: bool,
    },
    Divider {
        #[serde(default)]
        label: Option<String>,
    },
    Progress {
        value: f64,
        #[serde(default)]
        label: Option<String>,
    },
}

const fn default_gap() -> f32 {
    8.0
}

const fn default_cols() -> u8 {
    2
}

const fn default_true() -> bool {
    true
}

const fn default_slider_max() -> f64 {
    100.0
}

const fn default_slider_step() -> f64 {
    1.0
}

const fn default_canvas_w() -> f32 {
    320.0
}

const fn default_canvas_h() -> f32 {
    140.0
}

/// Canonical Loro `"entries"` key for a widget's collaborative state map.
pub fn widget_collab_entry_key(state_key: &str) -> String {
    let trimmed = state_key.trim();
    if trimmed.starts_with("widget:") {
        trimmed.to_owned()
    } else {
        format!("widget:{trimmed}")
    }
}

/// Applies incremental [`WidgetStateOp`]s to a `CollabDoc` `"entries"` map (`widget:<state_key>`).
pub fn apply_widget_state_patch_to_collab(doc: &CollabDoc, state_key: &str, ops: &[WidgetStateOp]) -> Result<(), CollabError> {
    if ops.is_empty() {
        return Ok(());
    }
    let mut patch = Map::new();
    for op in ops {
        match op {
            WidgetStateOp::Set { key, value } => {
                patch.insert(key.clone(), value.clone());
            }
            WidgetStateOp::Delete { key } => {
                patch.insert(key.clone(), Value::Null);
            }
        }
    }
    doc.entry_patch_json(&widget_collab_entry_key(state_key), &Value::Object(patch))
}

/// Writes a full widget state snapshot into a `CollabDoc` `"entries"` map (`widget:<state_key>`),
/// deleting any keys absent from `state`.
pub fn apply_widget_state_to_collab(doc: &CollabDoc, state_key: &str, state: &BTreeMap<String, Value>) -> Result<(), CollabError> {
    let existing = read_widget_state_from_collab(doc, state_key);
    let mut patch = Map::new();
    for key in existing.keys() {
        if !state.contains_key(key) {
            patch.insert(key.clone(), Value::Null);
        }
    }
    for (k, v) in state {
        patch.insert(k.clone(), v.clone());
    }
    if patch.is_empty() {
        return Ok(());
    }
    doc.entry_patch_json(&widget_collab_entry_key(state_key), &Value::Object(patch))
}

/// Reads the current widget state map from a `CollabDoc` `"entries"` entry (`widget:<state_key>`).
pub fn read_widget_state_from_collab(doc: &CollabDoc, state_key: &str) -> BTreeMap<String, Value> {
    match doc.entry_get_json(&widget_collab_entry_key(state_key)) {
        Some(Value::Object(map)) => map.into_iter().collect(),
        _ => BTreeMap::new(),
    }
}

/// Builds a `Value::Object` from a `BTreeMap<String, Value>` for QuickJS JSON serialization.
pub(crate) fn state_map_to_json(state: &BTreeMap<String, Value>) -> Value {
    let mut map = Map::new();
    for (k, v) in state {
        map.insert(k.clone(), v.clone());
    }
    Value::Object(map)
}

/// Parses a raw `contextJson` string into [`WidgetContextInfo`] with Papertrails theme defaults.
pub(crate) fn build_widget_context(props_json: Option<&str>, context_json: Option<&str>, dark: bool, reduce_motion: bool) -> WidgetContextInfo {
    let mut info = WidgetContextInfo {
        theme: WidgetThemeContext::for_mode(dark, reduce_motion),
        ..WidgetContextInfo::default()
    };
    if let Some(raw_ctx) = context_json.map(str::trim).filter(|s| !s.is_empty())
        && let Ok(Value::Object(map)) = serde_json::from_str::<Value>(raw_ctx)
    {
        info.note = map.get("note").cloned();
        info.base = map.get("base").cloned();
        info.issue = map.get("issue").cloned();
    }
    if let Some(raw_props) = props_json.map(str::trim).filter(|s| !s.is_empty())
        && let Ok(parsed) = serde_json::from_str::<Value>(raw_props)
    {
        info.props = parsed;
    }
    info
}

/// Serializes `WidgetStatePatch` ops into JSON array string for UI events.
pub(crate) fn serialize_ops_json(ops: &[WidgetStateOp]) -> String {
    json!(ops).to_string()
}

impl WidgetFault {
    /// Formats a `line N[, col M]` location hint when line information is available.
    pub fn location_hint(&self) -> Option<String> {
        self.line
            .map(|ln| self.column.map_or_else(|| format!("line {ln}"), |col| format!("line {ln}, col {col}")))
    }
}

impl WidgetTextSize {
    /// Returns the point size corresponding to this text scale token.
    pub const fn pt(self) -> f32 {
        match self {
            Self::Xs => 11.0,
            Self::Sm => 12.5,
            Self::Md => 14.0,
            Self::Lg => 16.0,
            Self::Xl => 20.0,
        }
    }
}
