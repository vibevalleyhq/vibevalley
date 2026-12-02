//! `note list|show|read|create|version|update|delete|move|links|doc-view|doc-append|base-view|base-upsert|base-run|cover`,
//! `note type ...`, `note file ...`, `note suggestion ...`, and `note history ...`.

use std::collections::BTreeMap;
use std::path::PathBuf;

use clap::{Args, Subcommand, ValueEnum};
use vibevalley_protocol::{
    BaseCellValue, BaseRunAgentColumnRequest, BaseUpsertRowRequest, BaseViewRequest, DocBlock, EntityKind, EntityLinkListRequest, Note, NoteCoverSetRequest,
    NoteDeleteInput, NoteDocAppendBlockRequest, NoteDocView, NoteDocViewRequest, NoteExportHtmlRequest, NoteExportPreset, NoteFileDeleteRequest,
    NoteFileDeleteResult, NoteFileEncoding, NoteFileGetRequest, NoteFileListRequest, NoteFileWriteItem, NoteFileWriteRequest, NoteFileWriteResult,
    NoteGetInput, NoteHistoryCompactRequest, NoteHistoryForkRequest, NoteHistoryListRequest, NoteHistoryPreviewRequest, NoteHistoryRestoreRequest,
    NoteHistoryUndoOriginRequest, NoteListRequest, NoteReadRequest, NoteRequest, NoteSuggestionAcceptInput, NoteSuggestionCreateInput, NoteSuggestionListInput,
    NoteTreeMoveRequest, NoteType, NoteTypeReadRequest, NoteUpdateRequest, NoteVersionRequest, Suggestion, SuggestionChange, ops,
};

use crate::client::{Client, Done, Failure};
use crate::output::{
    call_op, issue_ref, line, lines_of, list_op, list_op_empty, mutate_msg, mutate_op, read_json_input, read_text_input, subcommand_group, write_file_bytes,
};

#[derive(Debug, Clone, Copy, ValueEnum)]
pub enum NoteTypeArg {
    Doc,
    Base,
    Canvas,
    Media,
}

vibevalley_kit::mirror_enum!(impl From<NoteTypeArg> for NoteType { Doc, Base, Canvas, Media });

#[derive(Debug, Clone, Copy, ValueEnum)]
pub enum FileEncodingArg {
    Utf8,
    Base64,
}

vibevalley_kit::mirror_enum!(impl From<FileEncodingArg> for NoteFileEncoding { Utf8, Base64 });

#[derive(Debug, Clone, Copy, ValueEnum)]
pub enum LinkEntityKindArg {
    Channel,
    Message,
    Issue,
    Project,
    Note,
    Session,
    Pull,
}

vibevalley_kit::mirror_enum!(impl From<LinkEntityKindArg> for EntityKind {
    Channel, Message, Issue, Project, Note, Session, Pull
});

#[derive(Debug, Clone, Copy, ValueEnum)]
pub enum NoteExportFormatArg {
    Html,
    Md,
}

#[derive(Debug, Clone, Copy, ValueEnum)]
pub enum NoteExportPresetArg {
    Doc,
    Slides,
}
vibevalley_kit::mirror_enum!(impl From<NoteExportPresetArg> for NoteExportPreset { Doc, Slides });

subcommand_group!(
    NoteCmd => NoteAction,
    NoteTypeCmd => NoteTypeAction,
    NoteFileCmd => NoteFileAction,
    NoteSuggestionCmd => NoteSuggestionAction,
    NoteHistoryCmd => NoteHistoryAction,
);

#[derive(Debug, Subcommand)]
pub enum NoteAction {
    /// List notes with optional filters
    #[command(after_help = "Examples:\n  vibevalley note list\n  vibevalley note list --type canvas --json")]
    List {
        /// Filter by issue number or id
        #[arg(long)]
        issue: Option<String>,
        /// Filter by channel id
        #[arg(long)]
        channel: Option<String>,
        /// Filter by note type
        #[arg(long = "type", value_enum)]
        note_type: Option<NoteTypeArg>,
        /// Filter by parent note id
        #[arg(long)]
        parent: Option<String>,
    },
    /// Show metadata for one note
    #[command(after_help = "Examples:\n  vibevalley note show n1")]
    Show {
        /// Note id
        note: String,
    },
    /// Read a note's primary entry file content
    #[command(after_help = "Examples:\n  vibevalley note read n1\n  vibevalley note read n1 --version 2")]
    Read {
        /// Note id
        note: String,
        /// Optional immutable snapshot version number
        #[arg(long)]
        version: Option<i64>,
    },
    /// Export a `doc` note to print-ready HTML (print it from a browser to get a PDF) or Markdown
    #[command(
        after_help = "Examples:\n  vibevalley note export n1 --format html --preset doc -o report.html\n  vibevalley note export n1 --format html --preset slides --speaker-notes -o deck.html"
    )]
    Export {
        /// Note id
        note: String,
        /// Export format (`html` or `md`)
        #[arg(long, value_enum, default_value_t = NoteExportFormatArg::Html)]
        format: NoteExportFormatArg,
        /// Page layout (`doc` or `slides`)
        #[arg(long, value_enum, default_value_t = NoteExportPresetArg::Doc)]
        preset: NoteExportPresetArg,
        /// Include presenter speaker notes (when `--preset slides`)
        #[arg(long)]
        speaker_notes: bool,
        /// Optional immutable snapshot version number
        #[arg(long)]
        version: Option<i64>,
        /// Output file path
        #[arg(short = 'o', long = "output")]
        output: Option<PathBuf>,
    },
    /// Create a new directory-backed note
    #[command(
        after_help = "Examples:\n  vibevalley note create 'Architecture' --type canvas\n  vibevalley note create 'Launch Spec' --type doc --content @doc.json"
    )]
    Create {
        /// Note title
        title: String,
        /// Note type (`doc`, `base`, `canvas`, or `media`)
        #[arg(long = "type", value_enum, default_value_t = NoteTypeArg::Doc)]
        note_type: NoteTypeArg,
        /// Optional parent note id in the page tree
        #[arg(long)]
        parent: Option<String>,
        /// Optional sort order among siblings
        #[arg(long)]
        sort_order: Option<i64>,
        /// Optional initial primary entry content (inline text, '-' for stdin, or '@file')
        #[arg(long)]
        content: Option<String>,
        /// Channel id to announce in
        #[arg(long)]
        channel: Option<String>,
        /// Linked issue number or id
        #[arg(long)]
        issue: Option<String>,
        /// Version/announcement note
        #[arg(long)]
        note: Option<String>,
        /// Announce card in the target channel
        #[arg(long)]
        announce: bool,
    },
    /// Cut an immutable directory snapshot version of a note
    #[command(after_help = "Examples:\n  vibevalley note version n1 --note 'Milestone v1'")]
    Version {
        /// Note id
        note_id: String,
        /// Optional updated primary entry content before snapshotting (inline, '-', or '@file')
        #[arg(long)]
        content: Option<String>,
        /// Snapshot note
        #[arg(long)]
        note: Option<String>,
    },
    /// Update a note's title, parent, sort order, or linked issue
    #[command(after_help = "Examples:\n  vibevalley note update n1 --title 'Renamed'\n  vibevalley note update n1 --issue 42")]
    Update {
        /// Note id
        note: String,
        /// New title
        #[arg(long)]
        title: Option<String>,
        /// Parent note id, or empty string '' to move to root
        #[arg(long)]
        parent: Option<String>,
        /// Sort order among siblings
        #[arg(long)]
        sort_order: Option<i64>,
        /// Link to an issue number/id, or empty string '' to unlink
        #[arg(long)]
        issue: Option<String>,
    },
    /// Delete a note
    #[command(after_help = "Examples:\n  vibevalley note delete n1 --dry-run")]
    Delete {
        /// Note id
        note: String,
    },
    /// Move a note in the page tree hierarchy
    #[command(after_help = "Examples:\n  vibevalley note move n2 --parent n1 --sort-order 10")]
    Move {
        /// Note id
        note: String,
        /// New parent note id (omit to move to root)
        #[arg(long)]
        parent: Option<String>,
        /// Target sort order
        #[arg(long, default_value_t = 0)]
        sort_order: i64,
    },
    /// List outgoing links and backlinks for a note or issue
    #[command(after_help = "Examples:\n  vibevalley note links note n1\n  vibevalley note links issue 42")]
    Links {
        /// Entity kind (`note` or `issue`)
        #[arg(value_enum)]
        kind: LinkEntityKindArg,
        /// Entity id or issue number
        id: String,
    },
    /// View structured Block Doc projection (`doc` notes)
    #[command(after_help = "Examples:\n  vibevalley note doc-view n1")]
    DocView {
        /// Note id
        note: String,
    },
    /// Append a DocBlock JSON object to a `doc` note
    #[command(after_help = "Examples:\n  vibevalley note doc-append n1 @block.json")]
    DocAppend {
        /// Note id
        note: String,
        /// DocBlock JSON (inline, '-', or '@file')
        block: String,
        /// Insert after an existing block id
        #[arg(long)]
        after: Option<String>,
        /// Optional origin attribution override
        #[arg(long)]
        origin: Option<String>,
    },
    /// View a filtered/sorted/grouped Base sheet (`base` notes)
    #[command(after_help = "Examples:\n  vibevalley note base-view n1")]
    BaseView {
        /// Note id
        note: String,
        /// Optional sheet id
        #[arg(long)]
        sheet: Option<String>,
        /// Optional view id
        #[arg(long)]
        view: Option<String>,
    },
    /// Insert or update a row in a `base` note
    #[command(after_help = "Examples:\n  vibevalley note base-upsert n1 '{\"c_title\":{\"_tag\":\"text\",\"value\":\"Hi\"}}'")]
    BaseUpsert {
        /// Note id
        note: String,
        /// JSON object mapping column id -> BaseCellValue (inline, '-', or '@file')
        cells: String,
        /// Optional sheet id
        #[arg(long)]
        sheet: Option<String>,
        /// Optional existing row id to update
        #[arg(long)]
        row: Option<String>,
        /// Optional origin attribution override
        #[arg(long)]
        origin: Option<String>,
    },
    /// Execute an Agent Action column across rows of a `base` note
    #[command(after_help = "Examples:\n  vibevalley note base-run n1 c_agent --row r1")]
    BaseRun {
        /// Note id
        note: String,
        /// Agent Action column id
        column: String,
        /// Optional sheet id
        #[arg(long)]
        sheet: Option<String>,
        /// Specific row id(s) to run (repeatable)
        #[arg(long = "row")]
        rows: Vec<String>,
        /// Optional origin attribution override
        #[arg(long)]
        origin: Option<String>,
    },
    /// Set cover preview thumbnail for a note
    #[command(after_help = "Examples:\n  vibevalley note cover n1 @cover.b64 --seq 1 --mime image/png")]
    Cover {
        /// Note id
        note: String,
        /// Rendered note seq
        #[arg(long)]
        seq: i64,
        /// Image MIME type (`image/png`, `image/jpeg`, `image/webp`)
        #[arg(long)]
        mime: String,
        /// Base64 image data (inline, '-', or '@file')
        data: String,
        /// Optional image width
        #[arg(long)]
        width: Option<u32>,
        /// Optional image height
        #[arg(long)]
        height: Option<u32>,
    },
    /// Inspect the 4 note primitives and their progressive-disclosure guides
    Type(NoteTypeCmd),
    /// Read, write, and delete files inside a note directory (`manifest.json`, `structure/*`, `asset/*`)
    File(NoteFileCmd),
    /// List, create, accept, and reject collaborative suggestions on a note
    Suggestion(NoteSuggestionCmd),
    /// Inspect and manage collaborative change history on a note
    History(NoteHistoryCmd),
}

#[derive(Debug, Subcommand)]
pub enum NoteTypeAction {
    /// List all 4 note primitives
    #[command(after_help = "Examples:\n  vibevalley note type list --json")]
    List,
    /// Read a primitive's SKILL guide or a named reference chapter
    #[command(after_help = "Examples:\n  vibevalley note type read doc")]
    Read {
        /// Note type
        #[arg(value_enum)]
        note_type: NoteTypeArg,
        /// Optional reference chapter name
        #[arg(long)]
        reference: Option<String>,
    },
}

#[derive(Debug, Args)]
pub struct WriteMetaArgs {
    /// Optional origin attribution override
    #[arg(long)]
    pub origin: Option<String>,
    /// Optional change summary
    #[arg(long)]
    pub summary: Option<String>,
}

#[derive(Debug, Subcommand)]
pub enum NoteFileAction {
    /// List files inside a note directory
    #[command(after_help = "Examples:\n  vibevalley note file list n1 --prefix structure/")]
    List {
        /// Note id
        note: String,
        /// Optional relative path prefix filter (e.g. structure/ or asset/)
        #[arg(long)]
        prefix: Option<String>,
    },
    /// Read one file from a note directory
    #[command(after_help = "Examples:\n  vibevalley note file get n1 structure/doc.json")]
    Get {
        /// Note id
        note: String,
        /// Relative file path inside the note directory
        path: String,
        /// Optional immutable version snapshot number
        #[arg(long)]
        version: Option<i64>,
    },
    /// Write one file into `structure/` or `asset/` with origin attribution
    #[command(after_help = "Examples:\n  vibevalley note file write n1 structure/doc.json @doc.json --summary 'Update blocks'")]
    Write {
        /// Note id
        note: String,
        /// Relative file path (`structure/*` or `asset/*`)
        path: String,
        /// File content (inline text/base64, '-' for stdin, or '@file')
        content: String,
        /// Content encoding (utf8 or base64)
        #[arg(long, value_enum)]
        encoding: Option<FileEncodingArg>,
        /// Optional MIME type override
        #[arg(long)]
        mime: Option<String>,
        /// Optimistic concurrency guard matching current SHA-256 hash ("" requires absent)
        #[arg(long)]
        expected_hash: Option<String>,
        #[command(flatten)]
        meta: WriteMetaArgs,
        /// Announce update in channel
        #[arg(long)]
        announce: bool,
    },
    /// Atomically write a JSON array of NoteFileWriteItem objects
    #[command(after_help = "Examples:\n  vibevalley note file batch n1 @files.json --summary 'Seed layout'")]
    Batch {
        /// Note id
        note: String,
        /// JSON array of NoteFileWriteItem (inline, '-', or '@file')
        files: String,
        #[command(flatten)]
        meta: WriteMetaArgs,
        /// Announce update in channel
        #[arg(long)]
        announce: bool,
    },
    /// Delete a relative file under `structure/` or `asset/`
    #[command(after_help = "Examples:\n  vibevalley note file delete n1 asset/old.png")]
    Delete {
        /// Note id
        note: String,
        /// Relative file path under `structure/` or `asset/`
        path: String,
        #[command(flatten)]
        meta: WriteMetaArgs,
    },
}

#[derive(Debug, Args)]
pub struct SuggestionIdArgs {
    /// Note id
    pub note: String,
    /// Suggestion id
    pub suggestion: String,
}

#[derive(Debug, Subcommand)]
pub enum NoteSuggestionAction {
    /// List suggestions on a note
    #[command(after_help = "Examples:\n  vibevalley note suggestion list n1")]
    List {
        /// Note id
        note: String,
    },
    /// Create a review suggestion on a file in a note
    #[command(after_help = "Examples:\n  vibevalley note suggestion create n1 structure/doc.json --content 'Updated'")]
    Create {
        /// Note id
        note: String,
        /// Relative file path
        path: String,
        /// Base note seq
        #[arg(long, default_value_t = 0)]
        base_rev: i64,
        /// Optional base file SHA-256 hash
        #[arg(long)]
        base_hash: Option<String>,
        /// Replacement file content (inline, '-', or '@file')
        #[arg(long)]
        content: Option<String>,
        /// RFC 7396 JSON merge patch (inline, '-', or '@file')
        #[arg(long)]
        patch: Option<String>,
        /// Optional target node/element/selector inside the file
        #[arg(long)]
        target: Option<String>,
        /// Propose deleting the file or target
        #[arg(long)]
        delete: bool,
        /// Short summary of the proposed change
        #[arg(long)]
        summary: Option<String>,
    },
    /// Accept a pending suggestion
    #[command(after_help = "Examples:\n  vibevalley note suggestion accept n1 s1")]
    Accept(SuggestionIdArgs),
    /// Reject a pending suggestion
    #[command(after_help = "Examples:\n  vibevalley note suggestion reject n1 s1")]
    Reject(SuggestionIdArgs),
}

#[derive(Debug, Subcommand)]
pub enum NoteHistoryAction {
    /// List collaborative commits, newest first
    #[command(after_help = "Examples:\n  vibevalley note history list n1 --limit 20")]
    List {
        /// Note id
        note: String,
        /// Max commits to return
        #[arg(long)]
        limit: Option<i64>,
    },
    /// Preview files at a historical frontiers checkpoint
    #[command(after_help = "Examples:\n  vibevalley note history preview n1 <frontiers>")]
    Preview {
        /// Note id
        note: String,
        /// Encoded Loro frontiers
        frontiers: String,
    },
    /// Restore a note to a historical frontiers checkpoint
    #[command(after_help = "Examples:\n  vibevalley note history restore n1 <frontiers> --note 'Revert layout'")]
    Restore {
        /// Note id
        note: String,
        /// Encoded Loro frontiers
        frontiers: String,
        /// Optional restore note
        #[arg(long)]
        note_text: Option<String>,
    },
    /// Fork a new note from a historical frontiers checkpoint
    #[command(after_help = "Examples:\n  vibevalley note history fork n1 <frontiers> --title 'Branch A'")]
    Fork {
        /// Note id
        note: String,
        /// Encoded Loro frontiers
        frontiers: String,
        /// Optional title for the forked note
        #[arg(long)]
        title: Option<String>,
        /// Optional channel id
        #[arg(long)]
        channel: Option<String>,
    },
    /// Selectively undo commits from one origin while keeping other concurrent edits
    #[command(after_help = "Examples:\n  vibevalley note history undo-origin n1 session:w1:turn:1")]
    UndoOrigin {
        /// Note id
        note: String,
        /// Origin identifier (e.g. session:w1:turn:1)
        origin: String,
    },
    /// Compact old operation history into a shallow snapshot
    #[command(after_help = "Examples:\n  vibevalley note history compact n1")]
    Compact {
        /// Note id
        note: String,
    },
}

fn note_line(note: &Note) -> String {
    let parent = note.parent_id.as_ref().map(|p| format!("parent {p}")).unwrap_or_default();
    line(&[
        &note.id,
        &note.title,
        note.note_type.as_str(),
        &format!("seq {}", note.seq),
        &format!("@{}", note.by_name),
        &parent,
    ])
}

fn write_text(res: &NoteFileWriteResult) -> String {
    let sug = res.suggestions.as_ref().map_or(0, Vec::len);
    format!("seq {}  {} files  {} suggestions", res.seq, res.files.len(), sug)
}

fn delete_text(res: &NoteFileDeleteResult) -> String {
    format!("seq {}  deleted {}", res.seq, res.path)
}

fn suggestion_line(s: &Suggestion) -> String {
    line(&[&s.id, s.status.as_str(), &s.path, &s.author, s.change.summary.as_deref().unwrap_or("")])
}

fn doc_view_text(v: &NoteDocView) -> String {
    format!("{}  {} blocks  {} words", v.note_id, v.blocks.len(), v.word_count)
}

pub async fn run(client: &Client, cmd: NoteCmd) -> Done {
    match cmd.action {
        NoteAction::List {
            issue,
            channel,
            note_type,
            parent,
        } => {
            let req = NoteListRequest {
                issue: issue.map(|i| issue_ref(&i)),
                channel,
                note_type: note_type.map(Into::into),
                parent_id: parent,
            };
            list_op::<ops::NoteList, _>(client, &req, "", note_line).await
        }
        NoteAction::Show { note } => call_op::<ops::NoteGet>(client, &NoteGetInput { id: note }, note_line).await,
        NoteAction::Read { note, version } => call_op::<ops::NoteContentGet>(client, &NoteReadRequest { id: note, version }, |c| c.content.clone()).await,
        NoteAction::Export {
            note,
            format,
            preset,
            speaker_notes,
            version,
            output,
        } => run_export(client, note, format, preset, speaker_notes, version, output).await,
        NoteAction::Create {
            title,
            note_type,
            parent,
            sort_order,
            content,
            channel,
            issue,
            note,
            announce,
        } => {
            let request = NoteRequest {
                markdown: None,
                title,
                note_type: note_type.into(),
                parent_id: parent,
                sort_order,
                in_tree: None,
                content: content.as_deref().map(read_text_input).transpose()?,
                files: None,
                announce: announce.then_some(true),
                note,
                channel,
                issue: issue.map(|i| issue_ref(&i)),
            };
            mutate_op::<ops::NoteCreate>(client, "note create", &request, note_line).await
        }
        NoteAction::Version { note_id, content, note } => {
            let request = NoteVersionRequest {
                id: note_id,
                content: content.as_deref().map(read_text_input).transpose()?,
                note,
            };
            mutate_op::<ops::NoteVersionCreate>(client, "note version", &request, note_line).await
        }
        NoteAction::Update {
            note,
            title,
            parent,
            sort_order,
            issue,
        } => {
            if title.is_none() && parent.is_none() && sort_order.is_none() && issue.is_none() {
                return Err(Failure::usage("MissingArgument", "provide at least one field to update"));
            }
            let request = NoteUpdateRequest {
                id: note,
                title,
                parent_id: parent,
                sort_order,
                in_tree: None,
                issue: issue.map(|i| if i.is_empty() { i } else { issue_ref(&i) }),
            };
            mutate_op::<ops::NoteUpdate>(client, "note update", &request, note_line).await
        }
        NoteAction::Delete { note } => {
            let msg = format!("deleted {note}");
            mutate_msg::<ops::NoteDelete>(client, "note delete", &NoteDeleteInput { id: note }, msg).await
        }
        NoteAction::Move { note, parent, sort_order } => {
            let req = NoteTreeMoveRequest {
                id: note,
                parent_id: parent,
                sort_order,
            };
            mutate_op::<ops::NoteTreeMove>(client, "note move", &req, note_line).await
        }
        NoteAction::Links { kind, id } => {
            let entity_kind: EntityKind = kind.into();
            let req = EntityLinkListRequest {
                entity_kind,
                entity_id: if matches!(entity_kind, EntityKind::Issue) { issue_ref(&id) } else { id },
                kind: None,
                origin: None,
            };
            call_op::<ops::NoteLinkList>(client, &req, |res| {
                let mut lines: Vec<String> = res
                    .outgoing
                    .iter()
                    .map(|l| format!("-> {}:{} ({} [{}])", l.target_kind.as_str(), l.target_id, l.kind.as_str(), l.origin.as_str()))
                    .collect();
                lines.extend(
                    res.backlinks
                        .iter()
                        .map(|l| format!("<- {}:{} ({} [{}])", l.source_kind.as_str(), l.source_id, l.kind.as_str(), l.origin.as_str())),
                );
                lines.join("\n")
            })
            .await
        }
        NoteAction::DocView { note } => call_op::<ops::NoteDocView>(client, &NoteDocViewRequest { id: note }, doc_view_text).await,
        NoteAction::DocAppend { note, block, after, origin } => {
            let req = NoteDocAppendBlockRequest {
                id: note,
                block: read_json_input::<DocBlock>(&block)?,
                after_block_id: after,
                origin,
            };
            mutate_op::<ops::NoteDocAppendBlock>(client, "note doc-append", &req, doc_view_text).await
        }
        NoteAction::BaseView { note, sheet, view } => {
            let req = BaseViewRequest {
                query: None,
                id: note,
                sheet_id: sheet,
                view_id: view,
            };
            call_op::<ops::NoteBaseView>(client, &req, |s| {
                format!("{}  sheet {}  view {}  {} rows", s.note_id, s.active_sheet_id, s.active_view_id, s.total_rows)
            })
            .await
        }
        NoteAction::BaseUpsert {
            note,
            cells,
            sheet,
            row,
            origin,
        } => {
            let req = BaseUpsertRowRequest {
                id: note,
                sheet_id: sheet,
                row_id: row,
                cells: read_json_input::<BTreeMap<String, BaseCellValue>>(&cells)?,
                clear_cells: Vec::new(),
                origin,
            };
            mutate_op::<ops::NoteBaseUpsertRow>(client, "note base-upsert", &req, |s| {
                format!("{}  sheet {}  {} rows", s.note_id, s.active_sheet_id, s.total_rows)
            })
            .await
        }
        NoteAction::BaseRun {
            note,
            column,
            sheet,
            rows,
            origin,
        } => {
            let req = BaseRunAgentColumnRequest {
                id: note,
                sheet_id: sheet,
                column_id: column,
                row_ids: (!rows.is_empty()).then_some(rows),
                origin,
            };
            mutate_op::<ops::NoteBaseRunAgentColumn>(client, "note base-run", &req, |r| {
                format!(
                    "{}  executed {}  rows {}  spawned {}",
                    r.note_id,
                    r.executed,
                    r.updated_row_ids.len(),
                    r.spawned_issue_ids.len()
                )
            })
            .await
        }
        NoteAction::Cover {
            note,
            seq,
            mime,
            data,
            width,
            height,
        } => {
            let msg = format!("updated cover {note}");
            let req = NoteCoverSetRequest {
                id: note,
                seq: Some(seq),
                mime: Some(mime),
                data: Some(read_text_input(&data)?),
                width,
                height,
                asset_path: None,
                focal_y: None,
                source: Some("cli".to_owned()),
                prompt: None,
                clear: None,
            };
            mutate_msg::<ops::NoteCoverSet>(client, "note cover", &req, msg).await
        }
        NoteAction::Type(cmd) => run_type(client, cmd).await,
        NoteAction::File(cmd) => run_file(client, cmd).await,
        NoteAction::Suggestion(cmd) => run_suggestion(client, cmd).await,
        NoteAction::History(cmd) => run_history(client, cmd).await,
    }
}

async fn run_export(
    client: &Client,
    note: String,
    format: NoteExportFormatArg,
    preset: NoteExportPresetArg,
    speaker_notes: bool,
    version: Option<i64>,
    output: Option<PathBuf>,
) -> Done {
    match format {
        NoteExportFormatArg::Html => {
            let res = client
                .ask::<ops::NoteExportHtml>(&NoteExportHtmlRequest {
                    id: note,
                    version,
                    preset: Some(preset.into()),
                    include_speaker_notes: speaker_notes.then_some(true),
                    print: None,
                })
                .await?;
            if let Some(out_path) = output {
                let (bytes, _) = client.get_bytes(&res.url).await?;
                write_file_bytes(&out_path, &bytes)?;
            }
            client.output.show(&res, |r| format!("{}  {}B", r.path, r.bytes));
            Ok(())
        }
        NoteExportFormatArg::Md => {
            let content = client.ask::<ops::NoteContentGet>(&NoteReadRequest { id: note, version }).await?;
            if let Some(out_path) = output {
                write_file_bytes(&out_path, content.content.as_bytes())?;
            }
            client.output.show(&content, |c| c.content.clone());
            Ok(())
        }
    }
}

async fn run_type(client: &Client, cmd: NoteTypeCmd) -> Done {
    match cmd.action {
        NoteTypeAction::List => list_op_empty::<ops::NoteTypeList, _>(client, "", |t| line(&[t.r#type.as_str(), &t.entry, &t.title])).await,
        NoteTypeAction::Read { note_type, reference } => {
            let req = NoteTypeReadRequest {
                r#type: note_type.into(),
                reference,
            };
            call_op::<ops::NoteTypeRead>(client, &req, |g| g.content.clone()).await
        }
    }
}

async fn run_file(client: &Client, cmd: NoteFileCmd) -> Done {
    match cmd.action {
        NoteFileAction::List { note, prefix } => {
            call_op::<ops::NoteFileList>(client, &NoteFileListRequest { id: note, prefix }, |res| {
                lines_of(&res.files, |f| line(&[&f.path, &f.mime, &format!("{}B", f.size), &f.hash]))
            })
            .await
        }
        NoteFileAction::Get { note, path, version } => {
            call_op::<ops::NoteFileGet>(client, &NoteFileGetRequest { id: note, path, version }, |f| f.content.clone()).await
        }
        NoteFileAction::Write {
            note,
            path,
            content,
            encoding,
            mime,
            expected_hash,
            meta,
            announce,
        } => {
            let item = NoteFileWriteItem {
                path,
                content: read_text_input(&content)?,
                encoding: encoding.map(Into::into),
                mime,
                expected_hash,
            };
            let req = NoteFileWriteRequest {
                id: note,
                files: vec![item],
                origin: meta.origin,
                summary: meta.summary,
                announce: announce.then_some(true),
            };
            mutate_op::<ops::NoteFileWrite>(client, "note file write", &req, write_text).await
        }
        NoteFileAction::Batch { note, files, meta, announce } => {
            let req = NoteFileWriteRequest {
                id: note,
                files: read_json_input::<Vec<NoteFileWriteItem>>(&files)?,
                origin: meta.origin,
                summary: meta.summary,
                announce: announce.then_some(true),
            };
            mutate_op::<ops::NoteFileWrite>(client, "note file batch", &req, write_text).await
        }
        NoteFileAction::Delete { note, path, meta } => {
            let req = NoteFileDeleteRequest {
                id: note,
                path,
                origin: meta.origin,
                summary: meta.summary,
            };
            mutate_op::<ops::NoteFileDelete>(client, "note file delete", &req, delete_text).await
        }
    }
}

async fn run_suggestion(client: &Client, cmd: NoteSuggestionCmd) -> Done {
    match cmd.action {
        NoteSuggestionAction::List { note } => list_op::<ops::NoteSuggestionList, _>(client, &NoteSuggestionListInput { id: note }, "", suggestion_line).await,
        NoteSuggestionAction::Create {
            note,
            path,
            base_rev,
            base_hash,
            content,
            patch,
            target,
            delete,
            summary,
        } => {
            let content = content.as_deref().map(read_text_input).transpose()?;
            let patch = patch.as_deref().map(read_text_input).transpose()?;
            if content.is_none() && patch.is_none() && !delete {
                return Err(Failure::usage("MissingArgument", "provide --content, --patch, or --delete"));
            }
            let req = NoteSuggestionCreateInput {
                id: note,
                path,
                base_rev,
                base_hash,
                change: SuggestionChange {
                    content,
                    patch,
                    target,
                    delete: delete.then_some(true),
                    summary,
                },
                cursor_start: None,
                cursor_end: None,
                start_offset: None,
                end_offset: None,
            };
            mutate_op::<ops::NoteSuggestionCreate>(client, "note suggestion create", &req, suggestion_line).await
        }
        NoteSuggestionAction::Accept(SuggestionIdArgs { note, suggestion }) => {
            let req = NoteSuggestionAcceptInput { id: note, suggestion };
            mutate_op::<ops::NoteSuggestionAccept>(client, "note suggestion accept", &req, suggestion_line).await
        }
        NoteSuggestionAction::Reject(SuggestionIdArgs { note, suggestion }) => {
            let req = NoteSuggestionAcceptInput { id: note, suggestion };
            mutate_op::<ops::NoteSuggestionReject>(client, "note suggestion reject", &req, suggestion_line).await
        }
    }
}

async fn run_history(client: &Client, cmd: NoteHistoryCmd) -> Done {
    match cmd.action {
        NoteHistoryAction::List { note, limit } => {
            list_op::<ops::NoteHistoryList, _>(client, &NoteHistoryListRequest { id: note, limit }, "", |e| {
                line(&[&e.frontiers, &e.origin, &e.author, e.summary.as_deref().unwrap_or("")])
            })
            .await
        }
        NoteHistoryAction::Preview { note, frontiers } => {
            call_op::<ops::NoteHistoryPreview>(client, &NoteHistoryPreviewRequest { id: note, frontiers }, |p| {
                lines_of(&p.files, |f| line(&[&f.path, &f.mime, &format!("{}B", f.size)]))
            })
            .await
        }
        NoteHistoryAction::Restore { note, frontiers, note_text } => {
            let req = NoteHistoryRestoreRequest {
                id: note,
                frontiers,
                note: note_text,
            };
            mutate_op::<ops::NoteHistoryRestore>(client, "note history restore", &req, note_line).await
        }
        NoteHistoryAction::Fork {
            note,
            frontiers,
            title,
            channel,
        } => {
            let req = NoteHistoryForkRequest {
                id: note,
                frontiers,
                title,
                channel,
            };
            mutate_op::<ops::NoteHistoryFork>(client, "note history fork", &req, note_line).await
        }
        NoteHistoryAction::UndoOrigin { note, origin } => {
            let req = NoteHistoryUndoOriginRequest { id: note, origin };
            mutate_op::<ops::NoteHistoryUndoOrigin>(client, "note history undo-origin", &req, note_line).await
        }
        NoteHistoryAction::Compact { note } => {
            mutate_op::<ops::NoteHistoryCompact>(client, "note history compact", &NoteHistoryCompactRequest { id: note }, note_line).await
        }
    }
}
