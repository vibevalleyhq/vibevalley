//! Shared zero-dependency host callback, layout bounds, terminal naming, and
//! standalone HTML sandbox policy primitives.

use std::cell::RefCell;
use std::rc::Rc;

use gpui::{Bounds, Pixels, Point};

/// Answers one `host.*` call of a hosted view (event `reply:<id>`).
#[derive(Clone)]
pub struct Replier {
    channel: nsh_engine::HostChannel,
    id: String,
}

impl std::fmt::Debug for Replier {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "Replier({})", self.id)
    }
}

impl Replier {
    pub fn new(channel: nsh_engine::HostChannel, id: String) -> Self {
        Self { channel, id }
    }

    pub fn send(self, envelope: vibevalley_server::gateway::bridge::Envelope) {
        let _ = self.channel.send(format!("reply:{}", self.id), envelope.into_value());
    }
}

/// Where each split was laid out last frame, for divider drags.
/// Bounds of the single horizontal Chat / Companion split container.
#[derive(Default, Clone)]
pub struct SplitBounds(Rc<RefCell<Option<Bounds<Pixels>>>>);

impl SplitBounds {
    pub(crate) fn set(&self, bounds: Bounds<Pixels>) {
        *self.0.borrow_mut() = Some(bounds);
    }

    /// The left Chat fraction for a divider dragged to `at`.
    pub fn fraction(&self, at: Point<Pixels>) -> Option<f32> {
        let bounds = (*self.0.borrow())?;
        let width = f32::from(bounds.size.width);
        if width <= 0.0 {
            return None;
        }
        Some(((f32::from(at.x) - f32::from(bounds.origin.x)) / width).clamp(0.0, 1.0))
    }
}

// Re-exported from `v_term::title` where needed.

pub(crate) fn shell_name() -> String {
    std::env::var("SHELL")
        .ok()
        .and_then(|s| s.rsplit('/').next().map(String::from))
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| "shell".into())
}

pub(crate) fn chat_runtime_label(runtime: &str) -> &str {
    match runtime {
        "antigravity" => "Antigravity",
        "claude" => "Claude",
        "codex" => "Codex",
        other if !other.is_empty() => other,
        _ => "Chat",
    }
}
