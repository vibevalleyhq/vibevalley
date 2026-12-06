//! Session trajectory folding, step duration pairing, waterfall layout,
//! chat stream grouping, tool input parsing, and telemetry aggregation.

mod chat;
mod fold;

pub(crate) use chat::{chat_tool_entry, group_chat_steps_from, group_chat_steps_from_with_roots, subagent_roots};
pub use chat::{
    compute_telemetry, extract_tool_target, format_tool_details, group_chat_steps, is_subagent_call, latest_session_todos, parse_board_tokens,
    parse_todo_checklist, project_chat_session,
};
pub(crate) use fold::is_chat_hidden;
pub use fold::{
    DEFAULT_STEP_LIMIT, collapsed_step_summary_raw, merge_steps, project_trajectory, readable_input, runs_of, shown_events, step_durations_of, summary_of,
    visible_chat_steps, waterfall_of, waterfall_shares,
};
