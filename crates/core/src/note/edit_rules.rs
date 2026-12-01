//! What Enter and Backspace do at the edges of a doc's text blocks. The pages read these rules from a table this
//! module writes (`apps/mac/ui/features/note/doc/docOps/editRules.gen.json`); they only move the blocks.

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

/// Every input of both rules with its answer, keyed as the pages look them up.
pub fn edit_rules_table() -> serde_json::Value {
    let mut list_enter = serde_json::Map::new();
    for empty in [false, true] {
        for nested in [false, true] {
            list_enter.insert(format!("{empty}:{nested}"), serde_json::json!(list_item_enter(empty, nested)));
        }
    }
    let mut backspace = serde_json::Map::new();
    for block in TextBlock::ALL {
        for previous in std::iter::once(None).chain(TextBlock::ALL.map(Some)) {
            for empty in [false, true] {
                let prev = previous.map_or("none", TextBlock::as_str);
                backspace.insert(
                    format!("{}:{prev}:{empty}", block.as_str()),
                    serde_json::json!(backspace_at_start(block, previous, empty)),
                );
            }
        }
    }
    serde_json::json!({ "listItemEnter": list_enter, "backspaceAtStart": backspace })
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

    /// The pages run these rules from the table, without Rust: `VIBEVALLEY_WRITE_GOLDENS=1` rewrites it.
    #[test]
    fn the_pages_edit_rules_table_is_current() {
        let path = format!("{}/../../apps/mac/ui/features/note/doc/docOps/editRules.gen.json", env!("CARGO_MANIFEST_DIR"));
        let table = edit_rules_table();
        if std::env::var_os("VIBEVALLEY_WRITE_GOLDENS").is_some() {
            std::fs::write(&path, format!("{}\n", serde_json::to_string_pretty(&table).expect("table json"))).expect("write table");
        }
        let kept: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(&path).unwrap_or_default()).unwrap_or_default();
        assert_eq!(kept, table, "{path} is stale: rerun with VIBEVALLEY_WRITE_GOLDENS=1 (just gen-goldens)");
    }
}
