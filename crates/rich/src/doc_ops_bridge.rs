//! Strongly-typed `JsObject` bridge types and adapters connecting `vibevalley_note::doc_ops` to [`crate::VvCore`].

use nsh_core::prelude::{JsObject, SharedString};
use v_component::wire::Wire;
use vibevalley_note::doc_ops::{self, BlockFocus, BlocksWithFocus, FocusCaret, columns::BlockDropTarget};
use vibevalley_protocol::DocBlock;

/// Focus target returned by block split/merge operations.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvDocFocusTarget {
    /// Block ID to focus.
    pub block_id: SharedString,
    /// Optional caret kind: `"start"`, `"end"`, or `"offset"`.
    pub caret_kind: Option<SharedString>,
    /// Numeric UTF-16 caret offset when `caret_kind == "offset"`.
    pub caret_offset: Option<u32>,
}

/// Updated doc block list paired with a post-edit focus target.
#[derive(Debug, Clone, PartialEq, JsObject)]
pub struct VvDocBlocksWithFocus {
    /// Updated block tree.
    pub blocks: Wire<Vec<DocBlock>>,
    /// Target block and caret position to focus.
    pub focus: VvDocFocusTarget,
}

/// Result of removing a block by ID from a doc tree.
#[derive(Debug, Clone, PartialEq, JsObject)]
pub struct VvDocFindRemoved {
    /// Remaining block tree after removal.
    pub blocks: Wire<Vec<DocBlock>>,
    /// Removed block, or `null` when not found.
    pub removed: Option<Wire<DocBlock>>,
}

/// Result of replacing a block with one or more blocks.
#[derive(Debug, Clone, PartialEq, JsObject)]
pub struct VvDocReplaceMany {
    /// Updated block tree.
    pub blocks: Wire<Vec<DocBlock>>,
    /// Block ID to focus after replacement.
    pub focus_block_id: Option<SharedString>,
}

/// One extracted heading entry for a Table of Contents.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvDocTocEntry {
    /// Heading block ID.
    pub block_id: SharedString,
    /// Heading level (`1..=6`).
    pub level: u32,
    /// Trimmed heading text.
    pub text: SharedString,
}

/// Aggregate block, word, and slide counts for a Block Doc.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvDocStats {
    /// Total number of blocks in the tree.
    pub block_count: u32,
    /// Total whitespace-delimited words across text-bearing blocks.
    pub word_count: u32,
    /// Total slide count (`pageBreak` count + 1).
    pub slide_count: u32,
}

/// Slide index mapping for one `pageBreak` block.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvDocSlideIndex {
    /// `pageBreak` block ID.
    pub block_id: SharedString,
    /// 1-based slide number starting after this page break.
    pub slide: u32,
}

/// Active `/query` slash trigger located before the caret.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvDocSlashTrigger {
    /// Query text after `/`.
    pub query: SharedString,
    /// UTF-16 offset of the `/` character.
    pub trigger_index: u32,
}

/// Result of matching a Notion-style Markdown prefix input rule.
#[derive(Debug, Clone, PartialEq, JsObject)]
pub struct VvDocMarkdownRule {
    /// Directly constructed replacement block, when standard.
    pub block: Option<Wire<DocBlock>>,
    /// Rich block default type name (`svgArtifact`, `motionScene`, `embed`) when caller builds its starter template.
    pub default_type: Option<SharedString>,
}

/// Next cell coordinates produced by table keyboard navigation.
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvDocTableNavTarget {
    /// Target body row index (`-1` for header).
    pub row: i32,
    /// Target column index.
    pub col: i32,
    /// Whether navigating past the end should append a new row.
    pub add_row: bool,
}

pub(crate) fn focus_to_js(focus: BlockFocus) -> VvDocFocusTarget {
    let (caret_kind, caret_offset) = match focus.caret {
        Some(FocusCaret::Start) => (Some(SharedString::from("start")), None),
        Some(FocusCaret::End) => (Some(SharedString::from("end")), None),
        Some(FocusCaret::Offset(off)) => (Some(SharedString::from("offset")), Some(off)),
        None => (None, None),
    };
    VvDocFocusTarget {
        block_id: focus.block_id.into(),
        caret_kind,
        caret_offset,
    }
}

pub(crate) fn blocks_with_focus_to_js(res: BlocksWithFocus) -> VvDocBlocksWithFocus {
    VvDocBlocksWithFocus {
        blocks: Wire(res.blocks),
        focus: focus_to_js(res.focus),
    }
}

pub(crate) fn parse_drop_target(kind: &str, target_id: String) -> Option<BlockDropTarget> {
    match kind {
        "before" => Some(BlockDropTarget::Before(target_id)),
        "after" => Some(BlockDropTarget::After(target_id)),
        "column-left" => Some(BlockDropTarget::ColumnLeft(target_id)),
        "column-right" => Some(BlockDropTarget::ColumnRight(target_id)),
        "into-column" => Some(BlockDropTarget::IntoColumn(target_id)),
        _ => None,
    }
}

pub(crate) fn match_markdown_rule_js(text: &str, block_id: &str, on_enter: bool) -> Option<VvDocMarkdownRule> {
    match doc_ops::match_markdown_input_rule(text, block_id, on_enter)? {
        Ok(block) => Some(VvDocMarkdownRule {
            block: Some(Wire(block)),
            default_type: None,
        }),
        Err(default_type) => Some(VvDocMarkdownRule {
            block: None,
            default_type: Some(default_type.into()),
        }),
    }
}
