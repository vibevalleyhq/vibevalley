//! Pure-Rust Block Doc tree operations, Markdown input rules, table projections,
//! column layout transforms, CRDT mutation diffing, and slash-command matching.

pub mod columns;
pub mod edit;
pub mod input_rules;
pub mod mutations;
pub mod table;
pub mod tree;

pub use edit::{
    compute_doc_stats, compute_slide_indices, extract_block_text, extract_toc_entries, merge_block_backward, neighbor_block_id, replace_block_with_many,
    split_block_at_selection, turn_block_into,
};
pub use input_rules::{detect_slash_trigger, match_markdown_input_rule, strip_slash_trigger};
pub use tree::{
    BlockFocus, BlocksWithFocus, DocStats, FindRemoved, FocusCaret, ReplaceManyResult, SlashTrigger, TocEntry, byte_to_utf16, clone_block_with_fresh_ids,
    delete_block_by_id, duplicate_block_by_id, find_and_remove_block, find_block, find_parent, indent_block, insert_block_after, insert_block_before,
    is_list_item, make_column, move_block_by_id, next_block_id, outdent_block, prune_empty_columns_containers, replace_block_by_id, split_list_item,
    utf16_to_byte,
};
