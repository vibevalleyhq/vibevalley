//! Isolated QuickJS widget sandbox, declarative `vv.*` SDK, Loro CRDT state bridge, and native `VvWidget`.

pub mod render;
pub mod sandbox;
pub mod sdk;

use nsh_core::prelude::*;

use crate::wire::JsonObject;

/// Props of [`VvWidget`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvWidgetProps {
    /// Stable widget identifier used for test IDs and host-side state correlation.
    #[prop(default)]
    pub widget_id: Prop<SharedString>,
    /// Optional display title shown in the widget header or diagnostic fault card.
    #[prop(default)]
    pub title: Prop<Option<SharedString>>,
    /// JavaScript widget source exporting `render(state, ctx)` or returning a `vv.ui` node.
    pub source: Prop<SharedString>,
    /// Optional JSON object string of read-only props exposed at `vv.context.props`.
    #[prop(default)]
    pub props_json: Prop<Option<SharedString>>,
    /// Optional collaborative widget state object (`vv.state`).
    #[prop(default)]
    pub state: Prop<Option<JsonObject>>,
    /// Optional JSON object string of host context (`note`, `base`, `issue`) for `vv.context`.
    #[prop(default)]
    pub context_json: Prop<Option<SharedString>>,
    /// Optional Loro state key (`widget:<state_key>`) associated with this widget instance.
    #[prop(default)]
    pub state_key: Prop<Option<SharedString>>,
    /// Optional suggested viewport height in points.
    #[prop(default)]
    pub height: Prop<Option<u32>>,
    /// Opt-in task-mode execution budget (`<= 500ms` instead of the default `25ms` limit).
    #[prop(default)]
    pub task_mode: Prop<bool>,
}

/// Payload emitted when an interactive control inside [`VvWidget`] mutates `vv.state`.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvWidgetStateEvent {
    /// Identifier of the widget instance emitting this state update.
    pub widget_id: SharedString,
    /// Serialized full JSON object snapshot of `vv.state` after the interaction.
    pub state_json: SharedString,
    /// Serialized JSON array of incremental `set`/`delete` operations for Loro CRDT sync.
    pub patch_json: SharedString,
}

/// Payload emitted when a [`VvWidget`] control or fault card invokes `vv.action.*`.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvWidgetActionEvent {
    /// Action identifier (`"copy"`, `"navigate"`, `"suggest"`, `"askAgentFix"`, `"resetState"`, or custom).
    pub action: SharedString,
    /// Serialized JSON payload associated with the action.
    pub payload_json: SharedString,
    /// Serialized full JSON object snapshot of `vv.state` when the action fired.
    pub state_json: SharedString,
}

/// Events emitted by [`VvWidget`].
#[derive(Debug, Clone, PartialEq, Event)]
pub enum VvWidgetEvent {
    /// Fired when a widget interaction updates collaborative `vv.state`.
    #[args(event)]
    StateChange(VvWidgetStateEvent),
    /// Fired when the widget or fault boundary triggers a host action.
    #[args(event)]
    Action(VvWidgetActionEvent),
}

pub use render::{VvWidget, VvWidgetElement, vv_widget};
pub use sandbox::{
    DEFAULT_MAX_MEMORY_BYTES, DEFAULT_MAX_STACK_BYTES, DEFAULT_TASK_TIMEOUT_MS, DEFAULT_TIMEOUT_MS, WidgetEvalOutcome, WidgetLimits, eval_widget_render,
    eval_widget_with_event,
};
pub use sdk::{
    WidgetAction, WidgetContextInfo, WidgetFault, WidgetFaultKind, WidgetNode, WidgetStateOp, WidgetStatePatch, WidgetThemeContext,
    apply_widget_state_patch_to_collab, apply_widget_state_to_collab, read_widget_state_from_collab, widget_collab_entry_key,
};
