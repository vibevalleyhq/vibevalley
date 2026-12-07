//! What Enter and Backspace do at the edges of a doc's text blocks, consumed directly by `crate::doc_ops`.

use serde::Serialize;

/// The text blocks the keys act on; every other block is [`TextBlock::Other`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub enum TextBlock {
    Prose,
    Heading,
    Todo,
    Quote,
    Bulleted,
    Numbered,
    Other,
}

impl TextBlock {
    pub const ALL: [TextBlock; 7] = [
        TextBlock::Prose,
        TextBlock::Heading,
        TextBlock::Todo,
        TextBlock::Quote,
        TextBlock::Bulleted,
        TextBlock::Numbered,
        TextBlock::Other,
    ];

    pub const fn as_str(self) -> &'static str {
        match self {
            TextBlock::Prose => "prose",
            TextBlock::Heading => "heading",
            TextBlock::Todo => "todo",
            TextBlock::Quote => "quote",
            TextBlock::Bulleted => "bulleted",
            TextBlock::Numbered => "numbered",
            TextBlock::Other => "other",
        }
    }

    const fn holds_text(self) -> bool {
        !matches!(self, TextBlock::Other)
    }
}

/// Enter in a list item (bulleted, numbered or todo).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub enum ListEnter {
    /// The text splits: the part after the caret becomes a new item of the same kind below.
    Split,
    /// An empty nested item moves out one level.
    Outdent,
    /// An empty top-level item leaves the list as a plain paragraph.
    LeaveList,
}

/// Enter in a list item whose text before and after the caret is `empty` (both sides blank) or not.
pub const fn list_item_enter(empty: bool, nested_in_list_item: bool) -> ListEnter {
    match (empty, nested_in_list_item) {
        (false, _) => ListEnter::Split,
        (true, true) => ListEnter::Outdent,
        (true, false) => ListEnter::LeaveList,
    }
}

/// Backspace with the caret at the start of a block.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub enum BackspaceAtStart {
    /// A heading, list item, todo or quote first drops its style and becomes a paragraph.
    BecomeParagraph,
    /// A paragraph joins the text block above it.
    JoinPrevious,
    /// An empty paragraph under a non-text block (a table, an image) goes away.
    RemoveEmpty,
    Nothing,
}

/// Backspace at the start of `block`, whose previous sibling is `previous` (none for the first block).
pub const fn backspace_at_start(block: TextBlock, previous: Option<TextBlock>, empty: bool) -> BackspaceAtStart {
    match (block, previous) {
        (TextBlock::Other, _) => BackspaceAtStart::Nothing,
        (TextBlock::Prose, Some(prev)) if prev.holds_text() => BackspaceAtStart::JoinPrevious,
        (TextBlock::Prose, Some(_)) if empty => BackspaceAtStart::RemoveEmpty,
        (TextBlock::Prose, _) => BackspaceAtStart::Nothing,
        _ => BackspaceAtStart::BecomeParagraph,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn regression_enter_on_an_empty_list_item_leaves_the_list_or_moves_out() {
        assert_eq!(list_item_enter(true, false), ListEnter::LeaveList);
        assert_eq!(list_item_enter(true, true), ListEnter::Outdent);
        assert_eq!(list_item_enter(false, false), ListEnter::Split);
        assert_eq!(list_item_enter(false, true), ListEnter::Split);
    }

    #[test]
    fn backspace_drops_a_list_style_before_it_joins() {
        for styled in [TextBlock::Bulleted, TextBlock::Numbered, TextBlock::Todo, TextBlock::Heading, TextBlock::Quote] {
            assert_eq!(backspace_at_start(styled, Some(TextBlock::Prose), true), BackspaceAtStart::BecomeParagraph);
            assert_eq!(backspace_at_start(styled, None, false), BackspaceAtStart::BecomeParagraph);
        }
        assert_eq!(
            backspace_at_start(TextBlock::Prose, Some(TextBlock::Bulleted), false),
            BackspaceAtStart::JoinPrevious
        );
        assert_eq!(
            backspace_at_start(TextBlock::Prose, Some(TextBlock::Other), true),
            BackspaceAtStart::RemoveEmpty
        );
        assert_eq!(backspace_at_start(TextBlock::Prose, Some(TextBlock::Other), false), BackspaceAtStart::Nothing);
        assert_eq!(backspace_at_start(TextBlock::Prose, None, true), BackspaceAtStart::Nothing);
        assert_eq!(backspace_at_start(TextBlock::Other, Some(TextBlock::Prose), true), BackspaceAtStart::Nothing);
    }
}
