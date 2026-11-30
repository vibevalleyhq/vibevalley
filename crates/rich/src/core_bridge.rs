//! Synchronous pure-Rust domain computation and projection bridge exported on `"vibevalley/rich"`.
//!
//! Contract values cross as [`Wire`] (plain JS objects typed by the generated contract), never as JSON strings.

use nsh_core::prelude::module;
use vibevalley_core::{compare, note, trajectory};
use vibevalley_protocol::{BoardTextToken, CompareMarkdownSegment, CompareSpec, DocBlock, IssueRef, SessionEventType};

use crate::wire::Wire;

/// Synchronous core computation and projection helpers exported on `"vibevalley/rich"`.
#[module]
pub struct VvCore;

#[module(flat)]
impl VvCore {
    /// Parses and validates the raw JSON of a fenced `compare` block (the user's text) into its spec.
    pub fn parse_compare_spec(raw: String) -> Option<Wire<CompareSpec>> {
        compare::parse_compare_spec(&raw).map(Wire)
    }

    /// Splits Markdown text around valid fenced ` ```compare ` blocks.
    pub fn split_compare_blocks(text: String) -> Wire<Vec<CompareMarkdownSegment>> {
        Wire(compare::split_markdown_compare_blocks(&text))
    }

    /// A spec as a fenced ` ```compare ` Markdown block.
    pub fn format_compare_block(spec: Wire<CompareSpec>) -> String {
        compare::format_compare_block(&spec.0)
    }

    /// Splits swarm board message text into its tokens.
    pub fn parse_board_tokens(text: String) -> Wire<Vec<BoardTextToken>> {
        Wire(trajectory::parse_board_tokens(&text))
    }

    /// Strips internal orchestrator prompt-injection scaffolding for collapsed trajectory rows.
    pub fn collapsed_step_summary(step_type: String, body: String) -> String {
        let parsed: SessionEventType = serde_json::from_value(serde_json::Value::String(step_type)).unwrap_or(SessionEventType::UserMessage);
        trajectory::collapsed_step_summary_raw(parsed, &body)
    }

    /// Reads an issue reference (`i12`, `12`, `#12`) the way the server does; `None` when it is blank.
    pub fn parse_issue_ref(raw: String) -> Option<Wire<IssueRef>> {
        IssueRef::parse(&raw).map(Wire)
    }

    /// Converts Markdown text into canonical doc blocks via `vibevalley_core::note::doc::markdown_to_blocks`.
    pub fn markdown_to_blocks(markdown: String) -> Wire<Vec<DocBlock>> {
        Wire(note::doc::markdown_to_blocks(&markdown))
    }
}
