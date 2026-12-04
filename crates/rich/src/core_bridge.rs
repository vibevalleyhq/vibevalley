//! Synchronous pure-Rust domain computation and projection bridge exported on `"vibevalley/rich"`.
//!
//! Contract values cross as [`Wire`] (plain JS objects typed by the generated contract), never as JSON strings.

use nsh_core::prelude::{JsObject, SharedString, module};
use vibevalley_core::{brief, compare, palette, repo, rules, status, tool_preview, trajectory};
use vibevalley_note as note;

use crate::inline_spans::{self, VvInlineSpan};
use crate::issue_chip;
use crate::markdown_attachments::{self, VvMarkdownSegment};
use vibevalley_protocol::{
    ActivityFoldEntry, ActivityFoldRow, BaseCellValue, BaseColumnConstraints, BaseColumnKind, BaseDateBounds, BaseRatingRange, BaseRow, BoardTextToken,
    CompareMarkdownSegment, CompareSpec, DocBlock, FeedFoldEntry, FeedFoldRow, Issue, IssueCanceled, IssueRef, IssueStatus, Landing, MediaAnnotation,
    MediaAnnotationRect, Note, Session, SessionEventType, SessionView, SwitchTarget, ToolPreview, WikiSegment,
};

use crate::wire::Wire;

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

    /// Hands the board's issues to Markdown `#12` chips (status dot, number, short title); returns the revision a
    /// `VvMarkdown` takes as `issueRevision` so its chips redraw.
    pub fn set_issue_directory(issues: Wire<Vec<Issue>>) -> u32 {
        issue_chip::set_directory(&issues.0)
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
        crate::engine::chart::measure::boundary_at_x(&line, x, x_height)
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
}
