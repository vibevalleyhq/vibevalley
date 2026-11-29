//! Synchronous pure-Rust domain computation and projection bridge exported on `"vibevalley/rich"`.
//!
//! Only exposes primitive/text-argument helpers (no full-slice or full-event JSON boomerangs).

use nsh_core::prelude::module;
use vibevalley_core::{compare, note, trajectory};
use vibevalley_protocol::{CompareSpec, SessionEventType};

/// Synchronous core computation and projection helpers exported on `"vibevalley/rich"`.
#[module]
pub struct VvCore;

#[module(flat)]
impl VvCore {
    /// Parses and validates raw JSON from a fenced `compare` block into canonical JSON.
    pub fn parse_compare_spec(raw: String) -> Option<String> {
        let spec = compare::parse_compare_spec(&raw)?;
        serde_json::to_string(&spec).ok()
    }

    /// Splits Markdown text around valid fenced ` ```compare ` blocks, returning `CompareMarkdownSegment[]` JSON.
    pub fn split_compare_blocks(text: String) -> String {
        let segments = compare::split_markdown_compare_blocks(&text);
        serde_json::to_string(&segments).unwrap_or_else(|_| "[]".to_string())
    }

    /// Serializes a validated `CompareSpec` JSON string into a fenced ` ```compare ` Markdown block.
    pub fn format_compare_block(spec_json: String) -> Option<String> {
        let spec: CompareSpec = serde_json::from_str(&spec_json).ok()?;
        Some(compare::format_compare_block(&spec))
    }

    /// Parses swarm board message tokens (`BoardTextToken[]` JSON).
    pub fn parse_board_tokens(text: String) -> String {
        let tokens = trajectory::parse_board_tokens(&text);
        serde_json::to_string(&tokens).unwrap_or_else(|_| "[]".to_string())
    }

    /// Strips internal orchestrator prompt-injection scaffolding for collapsed trajectory rows.
    pub fn collapsed_step_summary(step_type: String, body: String) -> String {
        let parsed: SessionEventType = serde_json::from_value(serde_json::Value::String(step_type)).unwrap_or(SessionEventType::UserMessage);
        trajectory::collapsed_step_summary_raw(parsed, &body)
    }

    /// Converts Markdown text into a canonical `DocBlock[]` JSON array via `vibevalley_core::note::doc::markdown_to_blocks`.
    pub fn markdown_to_blocks(markdown: String) -> String {
        let blocks = note::doc::markdown_to_blocks(&markdown);
        serde_json::to_string(&blocks).unwrap_or_else(|_| "[]".to_string())
    }
}
