//! Synchronous pure-Rust domain computation and projection bridge exported on `"vibevalley/rich"`.
//!
//! Contract values cross as [`Wire`] (plain JS objects typed by the generated contract), never as JSON strings.

use nsh_core::prelude::{JsObject, SharedString, module};
use vibevalley_core::{brief, channel_model, compare, issue_model, palette, repo, rules, sidebar, status, tool_preview, trajectory};
use vibevalley_note as note;

use crate::doc_ops_bridge::{
    self, VvDocBlocksWithFocus, VvDocFindRemoved, VvDocMarkdownRule, VvDocReplaceMany, VvDocSlashTrigger, VvDocSlideIndex, VvDocStats, VvDocTableNavTarget,
    VvDocTocEntry,
};
use crate::feature_model_bridge::{
    self, VvComposerTrigger, VvHandedReceiptGroup, VvIssueGroupBucket, VvIssueRowSortKey, VvLinkedChatMessage, VvMessageReceipts, VvMonthCell, VvMonthGrid,
    VvParentNumber, VvPickedMention, VvScheduleAxis, VvScheduleDragResult, VvScheduleMonthBand, VvScheduleTick, VvStopChannel, VvStopSession,
};
use crate::inline_spans::{self, VvInlineSpan};
use crate::issue_chip;
use crate::markdown_attachments::{self, VvMarkdownSegment};
use vibevalley_protocol::{
    ActivityFoldEntry, ActivityFoldRow, BaseCellValue, BaseColumnConstraints, BaseColumnKind, BaseDateBounds, BaseRatingRange, BaseRow, BoardTextToken,
    ColumnAlign, CompareMarkdownSegment, CompareSpec, DocBlock, DocMutationOp, FeedFoldEntry, FeedFoldRow, Issue, IssueCanceled, IssueRef, IssueScheduleSpan,
    IssueStatus, Landing, MediaAnnotation, MediaAnnotationRect, Note, RepoSummary, Session, SessionEventType, SessionView, SwitchTarget, ToolPreview,
    WikiSegment,
};

use v_component::wire::Wire;

/// Ranked palette matches returned by [`VvCore::rank_palette_entities`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvPaletteRanking {
    /// Indices into the input `issues` slice, best first.
    pub issue_indices: Vec<u32>,
    /// Indices into the input `notes` slice, best first.
    pub note_indices: Vec<u32>,
    /// Session IDs across merged `sessions` + `live_sessions`, best first.
    pub run_ids: Vec<SharedString>,
}

/// Minimal worktree entry passed into [`VvCore::project_sidebar_tree`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvSidebarWorktreeInput {
    pub path: SharedString,
    pub branch: Option<SharedString>,
    pub main: bool,
}

/// Minimal host rail project passed into [`VvCore::project_sidebar_tree`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvSidebarProjectInput {
    pub id: u32,
    pub name: SharedString,
    pub path: SharedString,
    pub main_root: Option<SharedString>,
    pub branch: Option<SharedString>,
    pub worktrees: Option<Vec<VvSidebarWorktreeInput>>,
}

/// One projected worktree/session group returned by [`VvCore::project_sidebar_tree`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvSidebarWorktreeGroup {
    pub id: SharedString,
    pub label: SharedString,
    pub branch: Option<SharedString>,
    pub path: SharedString,
    pub is_main: bool,
    pub active: bool,
    pub session_agent: Option<SharedString>,
    pub session_running: bool,
    pub agent_name: Option<SharedString>,
    pub issue_label: Option<SharedString>,
    pub short_hash: Option<SharedString>,
}

/// One projected repository node returned by [`VvCore::project_sidebar_tree`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvSidebarRepoNode {
    pub project_id: Option<u32>,
    pub name: SharedString,
    pub path: SharedString,
    pub branch: Option<SharedString>,
    pub active: bool,
    pub groups: Vec<VvSidebarWorktreeGroup>,
    pub vibevalley: bool,
}

/// One `(path, hint)` entry returned by [`VvCore::disambiguate_repo_paths`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvRepoDisambiguator {
    pub path: SharedString,
    pub hint: SharedString,
}

/// One `(name, path)` pair passed into [`VvCore::disambiguate_repo_paths`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvRepoNamePath {
    pub name: SharedString,
    pub path: SharedString,
}

/// Prepared syntax-highlighted tool output returned by [`VvCore::prepare_tool_output_code`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvPreparedToolOutputCode {
    pub code: SharedString,
    pub language: Option<SharedString>,
    pub meta: Option<SharedString>,
}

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

    /// True when a compare spec has both before and after images for dual comparison.
    pub fn is_dual_compare(spec: Wire<CompareSpec>) -> bool {
        compare::is_dual_compare(&spec.0)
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

    /// Markdown read as plain words on one line (`vibevalley_core::rules::plain_text`).
    pub fn plain_text(markdown: String) -> String {
        rules::plain_text(&markdown)
    }

    /// The repository name of a GitHub home URL the user typed; none for anything else (`vibevalley_core::repo::github_repository`).
    pub fn github_repository_name(input: String) -> Option<String> {
        repo::github_repository(&input).map(|(name, _)| name)
    }

    /// What a permission request for `tool` with JSON `input` asks to do: a command line, the patch, the path, or
    /// key/value lines (`vibevalley_core::tool_preview::permission_preview`); none when the input says nothing more.
    pub fn permission_preview(tool: String, input: Option<String>) -> Option<Wire<ToolPreview>> {
        tool_preview::permission_preview(&tool, input.as_deref()).map(Wire)
    }

    /// Parses a compact JSON object (1..=6 flat scalar keys) into key/value rows for tool call cards.
    pub fn parse_compact_input_fields(raw: String) -> Option<Wire<Vec<vibevalley_protocol::ToolField>>> {
        tool_preview::parse_compact_input_fields(&raw).map(Wire)
    }

    /// Prepares tool output text for syntax-highlighted rendering (header/line-number stripping and language inference).
    pub fn prepare_tool_output_code(raw: String, headline: String, target_path: Option<String>) -> Option<VvPreparedToolOutputCode> {
        tool_preview::prepare_tool_output_code(&raw, &headline, target_path.as_deref()).map(|p| VvPreparedToolOutputCode {
            code: p.code.into(),
            language: p.language.map(SharedString::from),
            meta: p.meta.map(SharedString::from),
        })
    }

    /// Hands the board's issues to Markdown `#12` chips (status dot, number, short title); returns the revision a
    /// `VvMarkdown` takes as `issueRevision` so its chips redraw.
    pub fn set_issue_directory(issues: Wire<Vec<Issue>>) -> u32 {
        issue_chip::set_directory(&issues.0)
    }

    /// Current revision of the Rust-fed issue chip directory (updated directly from `StateFeed` in the desktop host).
    pub fn issue_directory_revision() -> u32 {
        issue_chip::revision()
    }

    /// `text` cut at its wikilinks by the one Rust parser (`vibevalley_note::links::wikilink_segments`).
    pub fn wikilink_segments(text: String) -> Wire<Vec<WikiSegment>> {
        Wire(note::links::wikilink_segments(&text))
    }

    /// Parses inline Markdown into structured spans (nested bold/italic/strike, inline code, links, wikilinks, `#123` refs, and hard breaks).
    pub fn parse_inline_spans(text: String) -> Vec<VvInlineSpan> {
        inline_spans::parse_inline_spans_js(&text)
    }

    /// Converts Markdown text into canonical doc blocks via `vibevalley_note::doc::markdown_to_blocks`.
    pub fn markdown_to_blocks(markdown: String) -> Wire<Vec<DocBlock>> {
        Wire(note::doc::markdown_to_blocks(&markdown))
    }

    /// Renders doc blocks as Markdown via `vibevalley_note::doc::blocks_to_markdown`.
    pub fn blocks_to_markdown(blocks: Wire<Vec<DocBlock>>) -> String {
        note::doc::blocks_to_markdown(&blocks.0)
    }

    /// The number each sibling block shows in a numbered list, given whether each sibling is `numbered`, in order; 0
    /// for a block that is not (`vibevalley_note::doc::list_ordinals`).
    pub fn doc_list_ordinals(numbered: Vec<bool>) -> Vec<u32> {
        note::doc::list_ordinals(numbered)
    }

    /// The issues a doc `issueList` block with these fields shows.
    pub fn issue_list_issues(
        issues: Wire<Vec<Issue>>,
        repo: Option<String>,
        status: Option<Wire<IssueStatus>>,
        tag: Option<String>,
        limit: Option<u32>,
    ) -> Wire<Vec<Issue>> {
        Wire(status::issue_list_issues(
            &issues.0,
            repo.as_deref(),
            status.map(|s| s.0),
            tag.as_deref(),
            limit,
        ))
    }

    /// A base cell as display text; no cell is `""`.
    pub fn base_cell_text(cell: Option<Wire<BaseCellValue>>) -> String {
        cell.map(|c| note::base::cell_as_text(&c.0)).unwrap_or_default()
    }

    /// Whether a board or gallery card draws the cell (`vibevalley_note::base::card_shows_cell`).
    pub fn base_card_shows_cell(kind: Wire<BaseColumnKind>, cell: Option<Wire<BaseCellValue>>) -> bool {
        note::base::card_shows_cell(kind.0, cell.as_ref().map(|c| &c.0))
    }

    /// A base cell as a number; a cell that holds none is 0.
    pub fn base_cell_number(cell: Option<Wire<BaseCellValue>>) -> f64 {
        cell.and_then(|c| note::base::cell_as_number(&c.0)).filter(|n| n.is_finite()).unwrap_or(0.0)
    }

    /// The values a multi-select or media cell holds.
    pub fn base_cell_items(cell: Option<Wire<BaseCellValue>>) -> Vec<String> {
        cell.map(|c| note::base::cell_items(&c.0)).unwrap_or_default()
    }

    /// The days a date cell's text names.
    pub fn base_date_bounds(text: String) -> Wire<BaseDateBounds> {
        Wire(note::base::date_bounds(&text))
    }

    /// The stars a rating column with these constraints accepts.
    pub fn base_rating_range(constraints: Option<Wire<BaseColumnConstraints>>) -> Wire<BaseRatingRange> {
        Wire(note::base::rating_range(constraints.as_ref().map(|c| &c.0)))
    }

    /// A row's name: its cell in the title column, else its id.
    pub fn base_row_title(row: Wire<BaseRow>, title_column_id: Option<String>) -> String {
        note::base::row_title(&row.0, title_column_id.as_deref())
    }

    /// An annotation rect clamped into the image as the server stores it.
    pub fn normalize_annotation_rect(rect: Wire<MediaAnnotationRect>) -> Wire<MediaAnnotationRect> {
        Wire(note::annotation::normalize_rect(rect.0))
    }

    /// The number a new annotation among `annotations` takes.
    pub fn next_annotation_number(annotations: Wire<Vec<MediaAnnotation>>) -> u32 {
        note::annotation::next_annotation_number(&annotations.0)
    }

    /// Groups merged issue activity entries by calendar day and folds runs of 3+ quiet milestones
    /// (`vibevalley_core::brief::fold_activity`).
    pub fn fold_activity(entries: Wire<Vec<ActivityFoldEntry>>, comments_only: bool, expanded: Vec<String>) -> Wire<Vec<ActivityFoldRow>> {
        Wire(brief::fold_activity(&entries.0, comments_only, &expanded))
    }

    /// Which channel messages join the run above them and which start a day (`vibevalley_core::channel::fold_feed`).
    pub fn fold_channel_feed(entries: Wire<Vec<FeedFoldEntry>>) -> Wire<Vec<FeedFoldRow>> {
        Wire(vibevalley_core::channel::fold_feed(&entries.0))
    }

    /// The quick switcher's rows for `query`, best first, as indices into `targets`, matched by case and pinyin
    /// (`vibevalley_core::channel::rank_switch_targets`).
    pub fn rank_switch_targets(targets: Wire<Vec<SwitchTarget>>, query: String, max: u32) -> Vec<u32> {
        vibevalley_core::channel::rank_switch_targets(&targets.0, &query, max as usize, crate::engine::pinyin::match_continuous)
    }

    /// True when either `mime` or `path` indicates UTF-8 text content (`vibevalley_note::path::is_text_file`).
    pub fn is_text_mime(mime: String, path: String) -> bool {
        note::path::is_text_file(&mime, &path)
    }

    /// Formats closed issue status text from status and optional delivery/cancel reason (`vibevalley_core::rules::closed_text_parts`).
    pub fn closed_text(status: Wire<IssueStatus>, delivered: Option<Wire<Landing>>, canceled: Option<Wire<IssueCanceled>>) -> String {
        rules::closed_text_parts(status.0, delivered.map(|d| d.0), canceled.map(|c| c.0))
    }

    /// UTF-16 character boundary in `line` nearest to `x` points from its start using `x_height`.
    pub fn boundary_at_x(line: String, x: f64, x_height: f64) -> u32 {
        v_chart::measure::boundary_at_x(&line, x, x_height)
    }

    /// Extracts a VibeValley attachment ID from `/api/v1/attachment/<id>` or `http(s)://.../api/v1/attachment/<id>`.
    pub fn extract_attachment_id(raw_url: String) -> Option<String> {
        markdown_attachments::extract_attachment_id(&raw_url)
    }

    /// Splits Markdown text around inline `/api/v1/attachment/<id>` images outside fenced/inline code blocks.
    pub fn split_attachment_images(text: String) -> Vec<VvMarkdownSegment> {
        markdown_attachments::split_attachment_images(&text)
    }

    /// Filters and ranks issues, notes, and agent runs for the workspace command palette using Rust pinyin matching.
    pub fn rank_palette_entities(
        issues: Wire<Vec<Issue>>,
        notes: Wire<Vec<Note>>,
        sessions: Wire<Vec<Session>>,
        live_sessions: Wire<Vec<SessionView>>,
        query: String,
        max: u32,
    ) -> VvPaletteRanking {
        let ranked = palette::rank_palette_entities(&issues.0, &notes.0, &sessions.0, &live_sessions.0, &query, max as usize, |text, q| {
            text.to_lowercase().contains(q) || crate::engine::pinyin::match_continuous(text, q)
        });
        VvPaletteRanking {
            issue_indices: ranked.issue_indices,
            note_indices: ranked.note_indices,
            run_ids: ranked.run_ids.into_iter().map(SharedString::from).collect(),
        }
    }

    /// Computes parent/grandparent disambiguation hints for repositories sharing the same basename.
    pub fn disambiguate_repo_paths(repos: Vec<VvRepoNamePath>) -> Vec<VvRepoDisambiguator> {
        let pairs: Vec<(String, String)> = repos.into_iter().map(|r| (r.name.to_string(), r.path.to_string())).collect();
        sidebar::disambiguate_repo_paths(&pairs)
            .into_iter()
            .map(|(path, hint)| VvRepoDisambiguator {
                path: path.into(),
                hint: hint.into(),
            })
            .collect()
    }

    /// Projects the workspace sidebar repository & worktree tree in pure Rust.
    pub fn project_sidebar_tree(
        projects: Vec<VvSidebarProjectInput>,
        vv_repos: Wire<Vec<RepoSummary>>,
        sessions: Wire<Vec<SessionView>>,
        issues: Wire<Vec<Issue>>,
        git_worktrees: Option<Vec<VvSidebarWorktreeInput>>,
        active_path: String,
    ) -> Vec<VvSidebarRepoNode> {
        let to_wt = |w: VvSidebarWorktreeInput| sidebar::SidebarWorktreeInput {
            path: w.path.to_string(),
            branch: w.branch.map(|b| b.to_string()),
            main: w.main,
        };
        let core_projects: Vec<sidebar::SidebarProjectInput> = projects
            .into_iter()
            .map(|p| sidebar::SidebarProjectInput {
                id: p.id,
                name: p.name.to_string(),
                path: p.path.to_string(),
                main_root: p.main_root.map(|m| m.to_string()),
                branch: p.branch.map(|b| b.to_string()),
                worktrees: p.worktrees.map(|ws| ws.into_iter().map(&to_wt).collect()),
            })
            .collect();
        let core_wts: Option<Vec<sidebar::SidebarWorktreeInput>> = git_worktrees.map(|ws| ws.into_iter().map(to_wt).collect());
        sidebar::project_sidebar_tree(&core_projects, &vv_repos.0, &sessions.0, &issues.0, core_wts.as_deref(), &active_path)
            .into_iter()
            .map(|node| VvSidebarRepoNode {
                project_id: node.project_id,
                name: node.name.into(),
                path: node.path.into(),
                branch: node.branch.map(SharedString::from),
                active: node.active,
                groups: node
                    .groups
                    .into_iter()
                    .map(|g| VvSidebarWorktreeGroup {
                        id: g.id.into(),
                        label: g.label.into(),
                        branch: g.branch.map(SharedString::from),
                        path: g.path.into(),
                        is_main: g.is_main,
                        active: g.active,
                        session_agent: g.session_agent.map(SharedString::from),
                        session_running: g.session_running,
                        agent_name: g.agent_name.map(SharedString::from),
                        issue_label: g.issue_label.map(SharedString::from),
                        short_hash: g.short_hash.map(SharedString::from),
                    })
                    .collect(),
                vibevalley: node.vibevalley,
            })
            .collect()
    }

    /// Deep-clones a doc block assigning fresh unique IDs to every node (`vibevalley_note::doc_ops::clone_block_with_fresh_ids`).
    pub fn doc_clone_block(block: Wire<DocBlock>) -> Wire<DocBlock> {
        Wire(note::doc_ops::clone_block_with_fresh_ids(&block.0))
    }

    /// Inserts a doc block before or after `anchor_id` (or at root head/tail when absent).
    pub fn doc_insert_block(blocks: Wire<Vec<DocBlock>>, anchor_id: Option<String>, new_block: Wire<DocBlock>, before: bool) -> Wire<Vec<DocBlock>> {
        if before {
            Wire(note::doc_ops::insert_block_before(&blocks.0, anchor_id.as_deref(), new_block.0))
        } else {
            Wire(note::doc_ops::insert_block_after(&blocks.0, anchor_id.as_deref(), new_block.0))
        }
    }

    /// Deletes the block with `id` anywhere in the doc tree.
    pub fn doc_delete_block(blocks: Wire<Vec<DocBlock>>, id: String) -> Wire<Vec<DocBlock>> {
        Wire(note::doc_ops::delete_block_by_id(&blocks.0, &id))
    }

    /// Moves the block with `id` one slot up or down among its siblings.
    pub fn doc_move_block(blocks: Wire<Vec<DocBlock>>, id: String, up: bool) -> Wire<Vec<DocBlock>> {
        Wire(note::doc_ops::move_block_by_id(&blocks.0, &id, up))
    }

    /// Duplicates the block with `id` immediately after itself with fresh IDs.
    pub fn doc_duplicate_block(blocks: Wire<Vec<DocBlock>>, id: String) -> Wire<Vec<DocBlock>> {
        Wire(note::doc_ops::duplicate_block_by_id(&blocks.0, &id))
    }

    /// Removes `target_id` from the doc tree and returns both the remaining tree and removed block.
    pub fn doc_find_and_remove_block(blocks: Wire<Vec<DocBlock>>, target_id: String) -> VvDocFindRemoved {
        let res = note::doc_ops::find_and_remove_block(&blocks.0, &target_id);
        VvDocFindRemoved {
            blocks: Wire(res.blocks),
            removed: res.removed.map(Wire),
        }
    }

    /// Prunes any `columns` containers whose child columns are all empty.
    pub fn doc_prune_empty_columns(blocks: Wire<Vec<DocBlock>>) -> Wire<Vec<DocBlock>> {
        Wire(note::doc_ops::prune_empty_columns_containers(&blocks.0))
    }

    /// Indents `id` as the last child of its preceding sibling; returns `null` when disallowed.
    pub fn doc_indent_block(blocks: Wire<Vec<DocBlock>>, id: String) -> Option<Wire<Vec<DocBlock>>> {
        note::doc_ops::indent_block(&blocks.0, &id).map(Wire)
    }

    /// Outdents `id` out of its parent to land immediately after it; returns `null` when disallowed.
    pub fn doc_outdent_block(blocks: Wire<Vec<DocBlock>>, id: String) -> Option<Wire<Vec<DocBlock>>> {
        note::doc_ops::outdent_block(&blocks.0, &id).map(Wire)
    }

    /// Handles Enter inside a list item (`bulleted`, `numbered`, `todo`) via Rust edit rules.
    pub fn doc_split_list_item(
        blocks: Wire<Vec<DocBlock>>,
        id: String,
        before_text: String,
        after_text: String,
        new_id: Option<String>,
    ) -> Option<VvDocBlocksWithFocus> {
        note::doc_ops::split_list_item(&blocks.0, &id, &before_text, &after_text, new_id.as_deref()).map(doc_ops_bridge::blocks_with_focus_to_js)
    }

    /// Splits a text block at UTF-16 selection `[sel_start, sel_end]`.
    pub fn doc_split_block(
        blocks: Wire<Vec<DocBlock>>,
        block_id: String,
        sel_start: u32,
        sel_end: u32,
        new_id: Option<String>,
    ) -> Option<VvDocBlocksWithFocus> {
        note::doc_ops::split_block_at_selection(&blocks.0, &block_id, sel_start as usize, sel_end as usize, new_id.as_deref())
            .map(doc_ops_bridge::blocks_with_focus_to_js)
    }

    /// Handles Backspace at start of `block_id` via Rust edit rules.
    pub fn doc_merge_backward(blocks: Wire<Vec<DocBlock>>, block_id: String) -> Option<VvDocBlocksWithFocus> {
        note::doc_ops::merge_block_backward(&blocks.0, &block_id).map(doc_ops_bridge::blocks_with_focus_to_js)
    }

    /// Replaces `target_id` with `inserted` blocks, preserving optional `before_text` / `after_text`.
    pub fn doc_replace_with_many(
        blocks: Wire<Vec<DocBlock>>,
        target_id: String,
        inserted: Wire<Vec<DocBlock>>,
        before_text: String,
        after_text: String,
    ) -> VvDocReplaceMany {
        let res = note::doc_ops::replace_block_with_many(&blocks.0, &target_id, &inserted.0, &before_text, &after_text);
        VvDocReplaceMany {
            blocks: Wire(res.blocks),
            focus_block_id: res.focus_block_id.map(SharedString::from),
        }
    }

    /// Extracts Table-of-Contents heading entries up to `max_level`.
    pub fn doc_toc_entries(blocks: Wire<Vec<DocBlock>>, max_level: u32) -> Vec<VvDocTocEntry> {
        note::doc_ops::extract_toc_entries(&blocks.0, max_level.clamp(1, 6) as u8)
            .into_iter()
            .map(|e| VvDocTocEntry {
                block_id: e.block_id.into(),
                level: u32::from(e.level),
                text: e.text.into(),
            })
            .collect()
    }

    /// Computes aggregate block, word, and slide counts for a Block Doc.
    pub fn doc_stats(blocks: Wire<Vec<DocBlock>>) -> VvDocStats {
        let s = note::doc_ops::compute_doc_stats(&blocks.0);
        VvDocStats {
            block_count: s.block_count,
            word_count: s.word_count,
            slide_count: s.slide_count,
        }
    }

    /// Computes 1-based slide numbers after each `pageBreak` block.
    pub fn doc_slide_indices(blocks: Wire<Vec<DocBlock>>) -> Vec<VvDocSlideIndex> {
        note::doc_ops::compute_slide_indices(&blocks.0)
            .into_iter()
            .map(|(block_id, slide)| VvDocSlideIndex {
                block_id: block_id.into(),
                slide,
            })
            .collect()
    }

    /// Finds the previous or next block ID in document traversal order.
    pub fn doc_neighbor_id(blocks: Wire<Vec<DocBlock>>, current_id: String, prev: bool) -> Option<String> {
        note::doc_ops::neighbor_block_id(&blocks.0, &current_id, prev)
    }

    /// Extracts displayable plain text from any `DocBlock`.
    pub fn doc_extract_block_text(block: Wire<DocBlock>) -> String {
        note::doc_ops::extract_block_text(&block.0)
    }

    /// Transforms a `DocBlock` into another text/layout block type; returns `null` when a fresh default block should be created.
    pub fn doc_turn_block_into(block: Wire<DocBlock>, target_type: String, heading_level: Option<u32>) -> Option<Wire<DocBlock>> {
        note::doc_ops::turn_block_into(&block.0, &target_type, heading_level.map(|l| l as u8)).map(Wire)
    }

    /// Matches Notion-style Markdown prefix shortcuts in a `prose` block.
    pub fn doc_match_markdown_rule(text: String, block_id: String, on_enter: bool) -> Option<VvDocMarkdownRule> {
        doc_ops_bridge::match_markdown_rule_js(&text, &block_id, on_enter)
    }

    /// Detects an active `/query` slash trigger before optional UTF-16 `caret_offset`.
    pub fn doc_detect_slash_trigger(text: String, caret_offset: Option<u32>) -> Option<VvDocSlashTrigger> {
        note::doc_ops::detect_slash_trigger(&text, caret_offset.map(|c| c as usize)).map(|t| VvDocSlashTrigger {
            query: t.query.into(),
            trigger_index: t.trigger_index,
        })
    }

    /// Strips the `/query` trigger spanning UTF-16 `[trigger_index, end_index)` from `text`.
    pub fn doc_strip_slash_trigger(text: String, trigger_index: u32, end_index: Option<u32>) -> String {
        note::doc_ops::strip_slash_trigger(&text, trigger_index as usize, end_index.map(|e| e as usize))
    }

    /// Computes minimal CRDT `DocMutationOp`s turning `prev_blocks` into `next_blocks`.
    pub fn doc_compute_mutation_ops(prev_blocks: Wire<Vec<DocBlock>>, next_blocks: Wire<Vec<DocBlock>>) -> Wire<Vec<DocMutationOp>> {
        Wire(note::doc_ops::mutations::compute_doc_mutation_ops(&prev_blocks.0, &next_blocks.0))
    }

    /// Applies `DocMutationOp`s to `blocks` (used by local undo/redo).
    pub fn doc_apply_mutation_ops(blocks: Wire<Vec<DocBlock>>, ops: Wire<Vec<DocMutationOp>>) -> Wire<Vec<DocBlock>> {
        Wire(note::doc_ops::mutations::apply_doc_mutation_ops(&blocks.0, &ops.0))
    }

    /// Filters slash command candidate field lists using Rust case-insensitive substring and pinyin matching.
    pub fn doc_filter_slash_commands(candidates: Vec<Vec<String>>, query: String) -> Vec<u32> {
        note::doc_ops::mutations::filter_slash_command_indices(&candidates, &query, |text, q| {
            text.to_lowercase().contains(q) || crate::engine::pinyin::match_continuous(text, q)
        })
    }

    /// Adjusts a `columns` block's column count (`2..=4`), preserving overflow blocks.
    pub fn doc_set_columns_count(block: Wire<DocBlock>, count: u32) -> Wire<DocBlock> {
        Wire(note::doc_ops::columns::set_columns_count(&block.0, count as usize))
    }

    /// Inserts a new empty column at `index` inside a `columns` block (capped at 4).
    pub fn doc_insert_column_at(block: Wire<DocBlock>, index: u32) -> Wire<DocBlock> {
        Wire(note::doc_ops::columns::insert_column_at(&block.0, index as usize))
    }

    /// Removes a column from `columns_block_id`, merging its children or dissolving a 2-column row.
    pub fn doc_remove_column_at(blocks: Wire<Vec<DocBlock>>, columns_block_id: String, col_index: u32) -> Wire<Vec<DocBlock>> {
        Wire(note::doc_ops::columns::remove_column_at(&blocks.0, &columns_block_id, col_index as usize))
    }

    /// Updates or resets width ratios on a `columns` block (`mode`: `"preset"`, `"reset"`, `"update"`).
    pub fn doc_columns_ratios(block: Wire<DocBlock>, mode: String, ratios: Vec<f64>) -> Wire<DocBlock> {
        let next = match mode.as_str() {
            "reset" => note::doc_ops::columns::reset_columns_ratio(&block.0),
            "update" => note::doc_ops::columns::update_column_width_ratios(&block.0, &ratios),
            _ => note::doc_ops::columns::set_columns_ratio_preset(&block.0, &ratios),
        };
        Wire(next)
    }

    /// Unstacks a `columns` block by flattening all column children into its parent list.
    pub fn doc_unstack_columns(blocks: Wire<Vec<DocBlock>>, columns_block_id: String) -> Wire<Vec<DocBlock>> {
        Wire(note::doc_ops::columns::unstack_columns_by_id(&blocks.0, &columns_block_id))
    }

    /// Moves `dragged_id` onto a drag-drop target (`before`, `after`, `column-left`, `column-right`, `into-column`).
    pub fn doc_move_to_drop_target(blocks: Wire<Vec<DocBlock>>, dragged_id: String, kind: String, target_id: String) -> Wire<Vec<DocBlock>> {
        let Some(target) = doc_ops_bridge::parse_drop_target(&kind, target_id) else {
            return blocks;
        };
        Wire(note::doc_ops::columns::move_block_to_drop_target(&blocks.0, &dragged_id, &target))
    }

    /// Computes proportional table column content weights using Rust plain text and CJK width rules.
    pub fn doc_table_content_weights(headers: Vec<String>, rows: Vec<Vec<String>>) -> Vec<u32> {
        note::doc_ops::table::table_content_weights(&headers, &rows)
    }

    /// True when every non-empty cell in `col` parses as a formatted number.
    pub fn doc_table_is_numeric_col(rows: Vec<Vec<String>>, col: u32) -> bool {
        note::doc_ops::table::is_numeric_table_column(&rows, col as usize)
    }

    /// Computes effective column alignment, right-aligning numeric columns unless explicitly centered/right-aligned.
    pub fn doc_table_effective_align(align: Option<Wire<ColumnAlign>>, numeric: bool) -> Wire<ColumnAlign> {
        Wire(note::doc_ops::table::effective_table_alignment(align.map(|a| a.0), numeric))
    }

    /// Distributes table column widths across `container_width` respecting explicit widths, min widths, and content weights.
    pub fn doc_table_column_widths(
        col_count: u32,
        explicit_widths: Option<Vec<f64>>,
        container_width: f64,
        min_col_width: i32,
        default_col_width: i32,
        content_weights: Option<Vec<f64>>,
    ) -> Vec<i32> {
        note::doc_ops::table::compute_table_column_widths(
            col_count as usize,
            explicit_widths.as_deref(),
            container_width,
            min_col_width,
            default_col_width,
            content_weights.as_deref(),
        )
    }

    /// Computes adjusted table column widths while dragging divider `col_idx` by `delta_x`.
    pub fn doc_table_dragged_widths(displayed_widths: Vec<f64>, col_idx: u32, delta_x: f64, container_width: f64, min_col_width: i32) -> Vec<i32> {
        note::doc_ops::table::compute_table_dragged_column_widths(&displayed_widths, col_idx as usize, delta_x, container_width, min_col_width)
    }

    /// Computes displayed-to-source row index mapping for a sorted table column.
    pub fn doc_table_sort_order(rows: Vec<Vec<String>>, col_count: u32, sort_col: Option<u32>, descending: bool) -> Vec<u32> {
        note::doc_ops::table::resolve_table_row_order(&rows, col_count as usize, sort_col.map(|c| c as usize), descending)
    }

    /// Computes next cell target for table keyboard navigation (`next`, `prev`, `down`, `up`).
    pub fn doc_table_next_cell(row_count: i32, col_count: i32, row: i32, col: i32, dir: String) -> Option<VvDocTableNavTarget> {
        note::doc_ops::table::next_table_cell_target(row_count, col_count, row, col, &dir).map(|t| VvDocTableNavTarget {
            row: t.row,
            col: t.col,
            add_row: t.add_row,
        })
    }

    /// Applies a structural table mutation (`addRow`, `insertRowAt`, `moveRow`, `removeRow`, `addColumn`, `insertColumnAt`, `moveColumn`, `removeColumn`, `updateHeader`, `updateCell`, `cycleAlignment`).
    pub fn doc_table_mutate(block: Wire<DocBlock>, op: String, a: i32, b: i32, text: Option<String>) -> Wire<DocBlock> {
        Wire(note::doc_ops::table::mutate_table_block(&block.0, &op, a, b, text.as_deref()))
    }

    /// Eligible parent issue IDs for `issue_id`, excluding self and transitive descendants, ordered by number.
    pub fn issue_eligible_parent_ids(issue_id: String, all_issues: Wire<Vec<Issue>>) -> Vec<SharedString> {
        issue_model::eligible_parent_ids(&issue_id, &all_issues.0)
            .into_iter()
            .map(SharedString::from)
            .collect()
    }

    /// Eligible blocker issue IDs for `issue_id`, excluding self and any issue that would form a dependency cycle.
    pub fn issue_eligible_blocker_ids(issue_id: String, all_issues: Wire<Vec<Issue>>) -> Vec<SharedString> {
        issue_model::eligible_blocker_ids(&issue_id, &all_issues.0)
            .into_iter()
            .map(SharedString::from)
            .collect()
    }

    /// Eligible non-blocking relation issue IDs for `issue_id`, excluding self, ordered by number.
    pub fn issue_eligible_relation_ids(issue_id: String, all_issues: Wire<Vec<Issue>>) -> Vec<SharedString> {
        issue_model::eligible_relation_ids(&issue_id, &all_issues.0)
            .into_iter()
            .map(SharedString::from)
            .collect()
    }

    /// Groups issue board card indices by `group_by` (`none`, `repo`, `owner`, `agent`, `priority`, `parent`) in canonical display order.
    pub fn issue_group_cards(entries: Vec<VvIssueRowSortKey>, group_by: String, parent_numbers: Vec<VvParentNumber>) -> Vec<VvIssueGroupBucket> {
        let keys = feature_model_bridge::to_sort_keys(entries);
        let parents = parent_numbers.into_iter().map(|p| (p.id.to_string(), p.number)).collect();
        issue_model::group_card_indices(&keys, &group_by, &parents)
            .into_iter()
            .map(|b| VvIssueGroupBucket {
                key: b.key.into(),
                indices: b.indices,
            })
            .collect()
    }

    /// Returns stable ordered indices for issue rows according to `ordering` (`manual`, `priority`, `updated`, `created`).
    pub fn issue_order_rows(entries: Vec<VvIssueRowSortKey>, ordering: String) -> Vec<u32> {
        let keys = feature_model_bridge::to_sort_keys(entries);
        issue_model::order_row_indices(&keys, &ordering)
    }

    /// Formats UTC milliseconds as `YYYY-MM-DD`, or `""` when `ms <= 0`.
    pub fn issue_format_iso_date(ms: i64) -> SharedString {
        issue_model::format_iso_date(ms).into()
    }

    /// Builds the timeline horizontal axis (range bounds, daily ticks, and month bands) for `scale` (`week`, `month`, `quarter`).
    pub fn issue_build_timeline_axis(scale: String, min_day_ms: i64, max_day_ms: i64, today_day_ms: i64) -> VvScheduleAxis {
        let axis = issue_model::build_timeline_axis(&scale, min_day_ms, max_day_ms, today_day_ms);
        VvScheduleAxis {
            range_start_ms: axis.range_start_ms,
            range_end_ms: axis.range_end_ms,
            total_days: axis.total_days,
            ticks: axis
                .ticks
                .into_iter()
                .map(|t| VvScheduleTick {
                    day_ms: t.day_ms,
                    date_key: t.date_key.into(),
                    day_of_month: t.day_of_month,
                    weekday_index: t.weekday_index,
                    is_monday: t.is_monday,
                    is_weekend: t.is_weekend,
                    is_today: t.is_today,
                    is_first_of_month: t.is_first_of_month,
                })
                .collect(),
            months: axis
                .months
                .into_iter()
                .map(|m| VvScheduleMonthBand {
                    key: m.key.into(),
                    year: m.year,
                    month: m.month,
                    start_index: m.start_index,
                    span_days: m.span_days,
                })
                .collect(),
        }
    }

    /// Builds a Mon–Sun UTC calendar grid for `(year, month)` (`month` is 1-based and normalized across year overflow/underflow).
    pub fn issue_build_month_grid(year: i32, month: i32, today_day_ms: i64) -> VvMonthGrid {
        let grid = issue_model::build_month_grid(year, month, today_day_ms);
        VvMonthGrid {
            year: grid.year,
            month: grid.month,
            start_ms: grid.start_ms,
            end_ms: grid.end_ms,
            today_day_ms: grid.today_day_ms,
            cells: grid
                .cells
                .into_iter()
                .map(|c| VvMonthCell {
                    day_ms: c.day_ms,
                    date_key: c.date_key.into(),
                    year: c.year,
                    month: c.month,
                    day: c.day,
                    weekday_index: c.weekday_index,
                    in_month: c.in_month,
                    is_today: c.is_today,
                    is_weekend: c.is_weekend,
                })
                .collect(),
        }
    }

    /// Computes snapped `[start_ms, end_ms]` and API date patch for timeline bar drag/resize (`move`, `resize-start`, `resize-end`).
    pub fn issue_compute_timeline_drag(span: Wire<IssueScheduleSpan>, mode: String, delta_days: i64) -> VvScheduleDragResult {
        let out = issue_model::compute_timeline_drag(&span.0, &mode, delta_days);
        VvScheduleDragResult {
            start_ms: out.start_ms,
            end_ms: out.end_ms,
            duration_days: out.duration_days,
            start_at: out.start_at,
            due_at: out.due_at,
            span: Wire(out.span),
        }
    }

    /// Replaces each picked `@display` mention in `text` (at word/punctuation boundaries) with its canonical wire token.
    pub fn channel_spelled_out(text: String, picked: Vec<VvPickedMention>) -> SharedString {
        let entries = feature_model_bridge::to_picked_mentions(picked);
        channel_model::spelled_out(&text, &entries).into()
    }

    /// Detects an active `@query` mention trigger before a UTF-16 `caret` offset.
    pub fn channel_typed_mention(text: String, caret_utf16: i32) -> Option<VvComposerTrigger> {
        channel_model::typed_mention_trigger(&text, caret_utf16).map(|t| VvComposerTrigger {
            start: t.start,
            query: t.query.into(),
        })
    }

    /// Detects an active `#query` reference trigger before a UTF-16 `caret` offset.
    pub fn channel_typed_hash_ref(text: String, caret_utf16: i32) -> Option<VvComposerTrigger> {
        channel_model::typed_hash_ref_trigger(&text, caret_utf16).map(|t| VvComposerTrigger {
            start: t.start,
            query: t.query.into(),
        })
    }

    /// Extracts up to 3 distinct internal `/chat[/<uuid>]?m=<N>` message links from `text`.
    pub fn channel_extract_linked_messages(
        text: String,
        valid_channel_ids: Vec<String>,
        default_channel_id: Option<String>,
        host: String,
    ) -> Vec<VvLinkedChatMessage> {
        channel_model::extract_linked_messages(&text, &valid_channel_ids, default_channel_id.as_deref(), &host)
            .into_iter()
            .map(|l| VvLinkedChatMessage {
                channel: l.channel.into(),
                number: l.number,
            })
            .collect()
    }

    /// Groups automated non-human participants by the message ID where their latest `👀` receipt landed.
    pub fn channel_latest_handed_by_message(messages: Vec<VvMessageReceipts>) -> Vec<VvHandedReceiptGroup> {
        let receipts = feature_model_bridge::to_message_receipts(messages);
        channel_model::latest_handed_by_message(&receipts)
            .into_iter()
            .map(|g| VvHandedReceiptGroup {
                message_id: g.message_id.into(),
                participants: g.participants.into_iter().map(SharedString::from).collect(),
            })
            .collect()
    }

    /// Resolves the active running session ID inside `channel` (worker or channel-scoped orchestrator), never crossing channels.
    pub fn channel_active_stop_target(sessions: Vec<VvStopSession>, channel: Option<VvStopChannel>, orchestrator: String) -> Option<SharedString> {
        let stop_sessions = feature_model_bridge::to_stop_sessions(sessions);
        let stop_channel = channel.map(feature_model_bridge::to_stop_channel);
        channel_model::active_channel_stop_target(&stop_sessions, stop_channel.as_ref(), &orchestrator).map(SharedString::from)
    }
}
