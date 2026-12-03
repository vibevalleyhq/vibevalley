//! VibeValley's shared rules: `packages/protocol/src/rules/*.ts`, canonical
//! `entity_link` graph invariants (`link`), and the server's `base/order.ts`
//! and `base/clip.ts`. Strings are measured as JavaScript measures them (UTF-16
//! units) where VibeValley cuts them.

pub mod link;
mod shared;

pub use link::{CanonicalLink, LinkInvariantError, normalize_entity_pair, reject_hard_blocker_relation_name};
pub(crate) use shared::{Need, clip, inferred_user_session_issue, is_busy, js_len, need_of, phase_words, plot_key_of, session_issues_map};
pub use shared::{
    Room, act_command, actor_role_of, closed_text, closed_text_parts, compare_text, cut, extract_issue_number_from_branch, extract_issue_number_from_text,
    farm_of, key_between, one_line, phase_text, plain_text, room_left, session_ids_of, short_title, slice,
};
