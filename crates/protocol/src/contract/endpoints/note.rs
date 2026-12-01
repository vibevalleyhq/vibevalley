use crate::wire::{Caller, Endpoint};

pub(super) const ENDPOINTS: &[Endpoint] = &[
    Endpoint {
        op: "note.list",
        doc: "Notes filtered by channel, issue, noteType, or parentId, newest first.",
        module: "note",
        about: &[],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteListRequest"),
        result: Some("Vec<Note>"),
    },
    Endpoint {
        op: "note.get",
        doc: "",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteGetInput"),
        result: Some("Note"),
    },
    Endpoint {
        op: "note.content.get",
        doc: "Reads the note's primary entry file content (optionally at a historical immutable snapshot version).",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteReadRequest"),
        result: Some("NoteContent"),
    },
    Endpoint {
        op: "note.create",
        doc: "Creates a new directory-backed note seeded with starter files for its `noteType`.",
        module: "note",
        about: &[],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteRequest"),
        result: Some("Note"),
    },
    Endpoint {
        op: "note.version.create",
        doc: "Cuts a new immutable directory snapshot version over the latest state.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteVersionRequest"),
        result: Some("Note"),
    },
    Endpoint {
        op: "note.update",
        doc: "Updates a note's title, parent, sort order, or linked issue.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteUpdateRequest"),
        result: Some("Note"),
    },
    Endpoint {
        op: "note.delete",
        doc: "",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: Some("note.previewDelete"),
        input: Some("NoteDeleteInput"),
        result: None,
    },
    Endpoint {
        op: "note.previewDelete",
        doc: "",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteDeleteInput"),
        result: Some("Preview"),
    },
    Endpoint {
        op: "note.tree.move",
        doc: "Moves a note within the page tree hierarchy (enforcing cycle protection).",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteTreeMoveRequest"),
        result: Some("Note"),
    },
    Endpoint {
        op: "note.link.list",
        doc: "Lists outgoing `[[note:...]]`/`[[issue:...]]` links and backlinks for an entity.",
        module: "note",
        about: &["entityId"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("EntityLinkListRequest"),
        result: Some("EntityLinkListResult"),
    },
    Endpoint {
        op: "entity.link.list",
        doc: "Lists outgoing and incoming canonical `entity_link` edges for any entity.",
        module: "note",
        about: &["entityId"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("EntityLinkListRequest"),
        result: Some("EntityLinkListResult"),
    },
    Endpoint {
        op: "entity.link.upsert",
        doc: "Explicitly creates or updates a canonical cross-system link edge.",
        module: "note",
        about: &["source", "target"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("EntityLinkUpsertRequest"),
        result: Some("EntityLink"),
    },
    Endpoint {
        op: "entity.link.delete",
        doc: "Deletes a cross-system link edge (normalizing symmetric kinds automatically).",
        module: "note",
        about: &["source", "target"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("EntityLinkDeleteRequest"),
        result: None,
    },
    Endpoint {
        op: "note.doc.view",
        doc: "Projects a `doc` note's blocks, slide count, word count, and extracted links.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteDocViewRequest"),
        result: Some("DocView"),
    },
    Endpoint {
        op: "note.doc.appendBlock",
        doc: "Appends a DocBlock to a `doc` note cleanly via Loro CRDT.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteDocAppendBlockRequest"),
        result: Some("DocView"),
    },
    Endpoint {
        op: "note.doc.applyOps",
        doc: "Applies incremental `DocMutationOp`s to a `doc` note cleanly via Loro CRDT.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteDocApplyOpsRequest"),
        result: Some("DocView"),
    },
    Endpoint {
        op: "note.base.view",
        doc: "Projects a filtered, sorted, grouped, and summarized Multi-Dimensional Base sheet.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("BaseViewRequest"),
        result: Some("BaseViewSnapshot"),
    },
    Endpoint {
        op: "note.base.upsertRow",
        doc: "Inserts or updates a row in a `base` note sheet.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("BaseUpsertRowRequest"),
        result: Some("BaseViewSnapshot"),
    },
    Endpoint {
        op: "note.base.create",
        doc: "Creates a Base note with template, decoration, sheets, and backing row pages.",
        module: "note",
        about: &[],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("BaseCreateRequest"),
        result: Some("BaseCreateResult"),
    },
    Endpoint {
        op: "note.base.mutateColumn",
        doc: "Mutates Base sheet columns and schema constraints atomically.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("BaseColumnMutateRequest"),
        result: Some("BaseViewSnapshot"),
    },
    Endpoint {
        op: "note.base.mutateView",
        doc: "Mutates Base sheet views, filters, sorts, gallery config, or decoration.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("BaseViewMutateRequest"),
        result: Some("BaseViewSnapshot"),
    },
    Endpoint {
        op: "note.base.mutateRow",
        doc: "Mutates Base rows (upsert, delete, reorder) with schema validation and Row=Page lifecycle.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("BaseRowMutateRequest"),
        result: Some("BaseViewSnapshot"),
    },
    Endpoint {
        op: "note.base.runAgentColumn",
        doc: "Runs an Agent Action column across selected or pending rows of a `base` note sheet.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator],
        dry_run: None,
        input: Some("BaseRunAgentColumnRequest"),
        result: Some("BaseRunAgentColumnResult"),
    },
    Endpoint {
        op: "note.annotation.upsert",
        doc: "Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteAnnotationUpsertRequest"),
        result: Some("NoteAnnotationMutationResult"),
    },
    Endpoint {
        op: "note.annotation.delete",
        doc: "Deletes a non-destructive `MediaAnnotation` from a `doc` media/compare block or `media` note.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteAnnotationDeleteRequest"),
        result: Some("NoteAnnotationMutationResult"),
    },
    Endpoint {
        op: "note.base.syncReview",
        doc: "Bidirectionally syncs `MediaAnnotation` pins in a `doc` note with an embedded `base` review checklist (creating one when absent).",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteReviewSyncRequest"),
        result: Some("NoteReviewSyncResult"),
    },
    Endpoint {
        op: "note.type.list",
        doc: "All 4 consolidated note primitives (`doc`, `base`, `canvas`, `media`).",
        module: "note",
        about: &[],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: None,
        result: Some("Vec<NoteTypeInfo>"),
    },
    Endpoint {
        op: "note.type.read",
        doc: "A note primitive's SKILL.md guide or one of its named reference chapters.",
        module: "note",
        about: &[],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteTypeReadRequest"),
        result: Some("NoteTypeGuide"),
    },
    Endpoint {
        op: "note.file.list",
        doc: "Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteFileListRequest"),
        result: Some("NoteFileListResult"),
    },
    Endpoint {
        op: "note.file.get",
        doc: "Reads one file by relative path inside a note directory (or historical version snapshot).",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteFileGetRequest"),
        result: Some("NoteFileContent"),
    },
    Endpoint {
        op: "note.file.write",
        doc: "Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteFileWriteRequest"),
        result: Some("NoteFileWriteResult"),
    },
    Endpoint {
        op: "note.file.delete",
        doc: "Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteFileDeleteRequest"),
        result: Some("NoteFileDeleteResult"),
    },
    Endpoint {
        op: "note.suggestion.list",
        doc: "The open and resolved suggestions on a note, oldest first.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteSuggestionListInput"),
        result: Some("Vec<Suggestion>"),
    },
    Endpoint {
        op: "note.suggestion.create",
        doc: "A proposed edit to a file or structured target inside a note directory.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteSuggestionCreateInput"),
        result: Some("Suggestion"),
    },
    Endpoint {
        op: "note.suggestion.accept",
        doc: "Accepts a pending suggestion and applies it to the note directory and collab state.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteSuggestionAcceptInput"),
        result: Some("Suggestion"),
    },
    Endpoint {
        op: "note.suggestion.reject",
        doc: "",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteSuggestionAcceptInput"),
        result: Some("Suggestion"),
    },
    Endpoint {
        op: "note.presence.update",
        doc: "Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NotePresenceUpdateRequest"),
        result: None,
    },
    Endpoint {
        op: "note.history.list",
        doc: "Collaborative commit history timeline, newest first.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteHistoryListRequest"),
        result: Some("Vec<NoteHistoryEntry>"),
    },
    Endpoint {
        op: "note.history.preview",
        doc: "Read-only snapshot projection at the requested Loro frontiers.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteHistoryPreviewRequest"),
        result: Some("NoteHistoryPreviewResult"),
    },
    Endpoint {
        op: "note.history.restore",
        doc: "Restore a note to the snapshot at the requested Loro frontiers as a new commit.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteHistoryRestoreRequest"),
        result: Some("Note"),
    },
    Endpoint {
        op: "note.history.fork",
        doc: "Fork a new note starting from the snapshot at the requested Loro frontiers.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteHistoryForkRequest"),
        result: Some("Note"),
    },
    Endpoint {
        op: "note.history.undoOrigin",
        doc: "Selectively undo commits matching one origin while preserving concurrent edits from other actors.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteHistoryUndoOriginRequest"),
        result: Some("Note"),
    },
    Endpoint {
        op: "note.history.compact",
        doc: "Compact old operation history into a shallow snapshot while keeping current state intact.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteHistoryCompactRequest"),
        result: Some("Note"),
    },
    Endpoint {
        op: "note.collab.export",
        doc: "Export incremental Loro CRDT updates (or full snapshot) relative to a client VersionVector.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteCollabExportRequest"),
        result: Some("NoteCollabExportResult"),
    },
    Endpoint {
        op: "note.collab.import",
        doc: "Import incremental Loro CRDT updates (or snapshot) into a note and optionally return missing server updates.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote],
        dry_run: None,
        input: Some("NoteCollabImportRequest"),
        result: Some("NoteCollabImportResult"),
    },
    Endpoint {
        op: "note.cover.set",
        doc: "Saves or clears a note cover image (`asset/cover.<ext>` or derived capture).",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteCoverSetRequest"),
        result: Some("Option<NoteCover>"),
    },
    Endpoint {
        op: "note.asset.import",
        doc: "Imports an image into `asset/` from local path, attachment, media job, or safe URL.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteAssetImportRequest"),
        result: Some("NoteAssetImportResult"),
    },
    Endpoint {
        op: "note.export.html",
        doc: "Exports a `doc` note to one self-contained, print-ready HTML file; printing it from a browser makes the PDF.",
        module: "note",
        about: &["id"],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteExportHtmlRequest"),
        result: Some("NoteExportHtmlResult"),
    },
    Endpoint {
        op: "note.embed.unfurl",
        doc: "Unfurls external URL metadata (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web).",
        module: "note",
        about: &[],
        can: &[Caller::User, Caller::Remote, Caller::Orchestrator, Caller::Session],
        dry_run: None,
        input: Some("NoteEmbedUnfurlRequest"),
        result: Some("EmbedMeta"),
    },
];

pub mod ops {
    use crate::contract as t;
    use crate::wire::Op;

    /// The notes announced in a channel or made for an issue, newest change first; every one the workspace has when neither is given.
    pub struct NoteList;
    impl Op for NoteList {
        const NAME: &'static str = "note.list";
        type Input = t::NoteListRequest;
        type Result = Vec<t::Note>;
    }
    pub struct NoteGet;
    impl Op for NoteGet {
        const NAME: &'static str = "note.get";
        type Input = t::NoteGetInput;
        type Result = t::Note;
    }
    /// Reads the note's primary entry file content (optionally at a historical version snapshot).
    pub struct NoteContentGet;
    impl Op for NoteContentGet {
        const NAME: &'static str = "note.content.get";
        type Input = t::NoteReadRequest;
        type Result = t::NoteContent;
    }
    /// Creates a new directory-backed note seeded with starter files for its `note_type`.
    pub struct NoteCreate;
    impl Op for NoteCreate {
        const NAME: &'static str = "note.create";
        type Input = t::NoteRequest;
        type Result = t::Note;
    }
    /// Cuts a new immutable directory snapshot version over the latest state.
    pub struct NoteVersionCreate;
    impl Op for NoteVersionCreate {
        const NAME: &'static str = "note.version.create";
        type Input = t::NoteVersionRequest;
        type Result = t::Note;
    }
    /// Updates a note's title, tree placement, or linked issue.
    pub struct NoteUpdate;
    impl Op for NoteUpdate {
        const NAME: &'static str = "note.update";
        type Input = t::NoteUpdateRequest;
        type Result = t::Note;
    }
    pub struct NoteDelete;
    impl Op for NoteDelete {
        const NAME: &'static str = "note.delete";
        type Input = t::NoteDeleteInput;
        type Result = ();
    }
    pub struct NotePreviewDelete;
    impl Op for NotePreviewDelete {
        const NAME: &'static str = "note.previewDelete";
        type Input = t::NoteDeleteInput;
        type Result = t::Preview;
    }
    /// Moves a note in the workspace page tree (`parent_id`, `sort_order`).
    pub struct NoteTreeMove;
    impl Op for NoteTreeMove {
        const NAME: &'static str = "note.tree.move";
        type Input = t::NoteTreeMoveRequest;
        type Result = t::Note;
    }
    /// Lists outgoing links and incoming backlinks for any entity.
    pub struct NoteLinkList;
    impl Op for NoteLinkList {
        const NAME: &'static str = "note.link.list";
        type Input = t::EntityLinkListRequest;
        type Result = t::EntityLinkListResult;
    }
    /// Lists outgoing and incoming canonical `entity_link` edges for any entity.
    pub struct EntityLinkList;
    impl Op for EntityLinkList {
        const NAME: &'static str = "entity.link.list";
        type Input = t::EntityLinkListRequest;
        type Result = t::EntityLinkListResult;
    }
    /// Explicitly creates or updates a canonical cross-system link edge.
    pub struct EntityLinkUpsert;
    impl Op for EntityLinkUpsert {
        const NAME: &'static str = "entity.link.upsert";
        type Input = t::EntityLinkUpsertRequest;
        type Result = t::EntityLink;
    }
    /// Removes a cross-system link edge (normalizing symmetric kinds automatically).
    pub struct EntityLinkDelete;
    impl Op for EntityLinkDelete {
        const NAME: &'static str = "entity.link.delete";
        type Input = t::EntityLinkDeleteRequest;
        type Result = ();
    }
    /// Projects a `doc` note into strongly-typed `DocView` blocks, counts, and extracted links.
    pub struct NoteDocView;
    impl Op for NoteDocView {
        const NAME: &'static str = "note.doc.view";
        type Input = t::NoteDocViewRequest;
        type Result = t::DocView;
    }
    /// Appends a strongly-typed `DocBlock` into a `doc` note.
    pub struct NoteDocAppendBlock;
    impl Op for NoteDocAppendBlock {
        const NAME: &'static str = "note.doc.appendBlock";
        type Input = t::NoteDocAppendBlockRequest;
        type Result = t::DocView;
    }
    /// Applies structural and text CRDT operations to a `doc` note.
    pub struct NoteDocApplyOps;
    impl Op for NoteDocApplyOps {
        const NAME: &'static str = "note.doc.applyOps";
        type Input = t::NoteDocApplyOpsRequest;
        type Result = t::DocView;
    }
    /// Creates a `base` note from structured sheets, rows, template, and decoration.
    pub struct NoteBaseCreate;
    impl Op for NoteBaseCreate {
        const NAME: &'static str = "note.base.create";
        type Input = t::BaseCreateRequest;
        type Result = t::BaseCreateResult;
    }
    /// Projects a `base` note into filtered/sorted/grouped `BaseViewSnapshot`.
    pub struct NoteBaseView;
    impl Op for NoteBaseView {
        const NAME: &'static str = "note.base.view";
        type Input = t::BaseViewRequest;
        type Result = t::BaseViewSnapshot;
    }
    /// Creates or updates a row in a `base` note and returns the refreshed view snapshot.
    pub struct NoteBaseUpsertRow;
    impl Op for NoteBaseUpsertRow {
        const NAME: &'static str = "note.base.upsertRow";
        type Input = t::BaseUpsertRowRequest;
        type Result = t::BaseViewSnapshot;
    }
    /// Mutates a column schema definition in a `base` note.
    pub struct NoteBaseColumnMutate;
    impl Op for NoteBaseColumnMutate {
        const NAME: &'static str = "note.base.mutateColumn";
        type Input = t::BaseColumnMutateRequest;
        type Result = t::BaseViewSnapshot;
    }
    /// Mutates a view configuration in a `base` note.
    pub struct NoteBaseViewMutate;
    impl Op for NoteBaseViewMutate {
        const NAME: &'static str = "note.base.mutateView";
        type Input = t::BaseViewMutateRequest;
        type Result = t::BaseViewSnapshot;
    }
    /// Batch mutates rows (upsert, delete, reorder) in a `base` note.
    pub struct NoteBaseRowMutate;
    impl Op for NoteBaseRowMutate {
        const NAME: &'static str = "note.base.mutateRow";
        type Input = t::BaseRowMutateRequest;
        type Result = t::BaseViewSnapshot;
    }
    /// Runs an `agentAction` column across selected rows of a `base` note.
    pub struct NoteBaseRunAgentColumn;
    impl Op for NoteBaseRunAgentColumn {
        const NAME: &'static str = "note.base.runAgentColumn";
        type Input = t::BaseRunAgentColumnRequest;
        type Result = t::BaseRunAgentColumnResult;
    }
    /// Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row.
    pub struct NoteAnnotationUpsert;
    impl Op for NoteAnnotationUpsert {
        const NAME: &'static str = "note.annotation.upsert";
        type Input = t::NoteAnnotationUpsertRequest;
        type Result = t::NoteAnnotationMutationResult;
    }
    /// Deletes a non-destructive `MediaAnnotation` from a `doc` media/compare block or `media` note.
    pub struct NoteAnnotationDelete;
    impl Op for NoteAnnotationDelete {
        const NAME: &'static str = "note.annotation.delete";
        type Input = t::NoteAnnotationDeleteRequest;
        type Result = t::NoteAnnotationMutationResult;
    }
    /// Bidirectionally syncs `MediaAnnotation` pins in a `doc` note with an embedded `base` review checklist (creating one from the built-in template when absent).
    pub struct NoteBaseSyncReview;
    impl Op for NoteBaseSyncReview {
        const NAME: &'static str = "note.base.syncReview";
        type Input = t::NoteReviewSyncRequest;
        type Result = t::NoteReviewSyncResult;
    }
    /// All 4 note primitives (`doc`, `base`, `canvas`, `media`).
    pub struct NoteTypeList;
    impl Op for NoteTypeList {
        const NAME: &'static str = "note.type.list";
        type Input = ();
        type Result = Vec<t::NoteTypeInfo>;
    }
    /// A note type's SKILL.md guide or one of its named reference chapters.
    pub struct NoteTypeRead;
    impl Op for NoteTypeRead {
        const NAME: &'static str = "note.type.read";
        type Input = t::NoteTypeReadRequest;
        type Result = t::NoteTypeGuide;
    }
    /// Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory.
    pub struct NoteFileList;
    impl Op for NoteFileList {
        const NAME: &'static str = "note.file.list";
        type Input = t::NoteFileListRequest;
        type Result = t::NoteFileListResult;
    }
    /// Reads one file by relative path inside a note directory (or historical version snapshot).
    pub struct NoteFileGet;
    impl Op for NoteFileGet {
        const NAME: &'static str = "note.file.get";
        type Input = t::NoteFileGetRequest;
        type Result = t::NoteFileContent;
    }
    /// Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync.
    pub struct NoteFileWrite;
    impl Op for NoteFileWrite {
        const NAME: &'static str = "note.file.write";
        type Input = t::NoteFileWriteRequest;
        type Result = t::NoteFileWriteResult;
    }
    /// Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync.
    pub struct NoteFileDelete;
    impl Op for NoteFileDelete {
        const NAME: &'static str = "note.file.delete";
        type Input = t::NoteFileDeleteRequest;
        type Result = t::NoteFileDeleteResult;
    }
    /// The open and resolved suggestions on a note, oldest first.
    pub struct NoteSuggestionList;
    impl Op for NoteSuggestionList {
        const NAME: &'static str = "note.suggestion.list";
        type Input = t::NoteSuggestionListInput;
        type Result = Vec<t::Suggestion>;
    }
    /// A proposed edit to a file or structured target inside a note directory.
    pub struct NoteSuggestionCreate;
    impl Op for NoteSuggestionCreate {
        const NAME: &'static str = "note.suggestion.create";
        type Input = t::NoteSuggestionCreateInput;
        type Result = t::Suggestion;
    }
    /// Accepts a pending suggestion and applies it to the note directory and collab state.
    pub struct NoteSuggestionAccept;
    impl Op for NoteSuggestionAccept {
        const NAME: &'static str = "note.suggestion.accept";
        type Input = t::NoteSuggestionAcceptInput;
        type Result = t::Suggestion;
    }
    pub struct NoteSuggestionReject;
    impl Op for NoteSuggestionReject {
        const NAME: &'static str = "note.suggestion.reject";
        type Input = t::NoteSuggestionAcceptInput;
        type Result = t::Suggestion;
    }
    /// Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite.
    pub struct NotePresenceUpdate;
    impl Op for NotePresenceUpdate {
        const NAME: &'static str = "note.presence.update";
        type Input = t::NotePresenceUpdateRequest;
        type Result = ();
    }
    /// Commit history timeline for a collaborative note, newest first.
    pub struct NoteHistoryList;
    impl Op for NoteHistoryList {
        const NAME: &'static str = "note.history.list";
        type Input = t::NoteHistoryListRequest;
        type Result = Vec<t::NoteHistoryEntry>;
    }
    /// Read-only snapshot projection at the requested Loro frontiers.
    pub struct NoteHistoryPreview;
    impl Op for NoteHistoryPreview {
        const NAME: &'static str = "note.history.preview";
        type Input = t::NoteHistoryPreviewRequest;
        type Result = t::NoteHistoryPreviewResult;
    }
    /// Restore a note to the snapshot at the requested Loro frontiers as a new commit.
    pub struct NoteHistoryRestore;
    impl Op for NoteHistoryRestore {
        const NAME: &'static str = "note.history.restore";
        type Input = t::NoteHistoryRestoreRequest;
        type Result = t::Note;
    }
    /// Fork a new note starting from the snapshot at the requested Loro frontiers.
    pub struct NoteHistoryFork;
    impl Op for NoteHistoryFork {
        const NAME: &'static str = "note.history.fork";
        type Input = t::NoteHistoryForkRequest;
        type Result = t::Note;
    }
    /// Selectively undo commits matching one origin while preserving concurrent edits from other actors.
    pub struct NoteHistoryUndoOrigin;
    impl Op for NoteHistoryUndoOrigin {
        const NAME: &'static str = "note.history.undoOrigin";
        type Input = t::NoteHistoryUndoOriginRequest;
        type Result = t::Note;
    }
    /// Compact old operation history into a shallow snapshot while keeping current state intact.
    pub struct NoteHistoryCompact;
    impl Op for NoteHistoryCompact {
        const NAME: &'static str = "note.history.compact";
        type Input = t::NoteHistoryCompactRequest;
        type Result = t::Note;
    }
    /// Export incremental Loro CRDT updates (or snapshot) relative to a client VersionVector.
    pub struct NoteCollabExport;
    impl Op for NoteCollabExport {
        const NAME: &'static str = "note.collab.export";
        type Input = t::NoteCollabExportRequest;
        type Result = t::NoteCollabExportResult;
    }
    /// Import incremental Loro CRDT updates (or snapshot) into a note and optionally return missing server updates.
    pub struct NoteCollabImport;
    impl Op for NoteCollabImport {
        const NAME: &'static str = "note.collab.import";
        type Input = t::NoteCollabImportRequest;
        type Result = t::NoteCollabImportResult;
    }
    /// Saves or clears a note cover image (`asset/cover.<ext>` or derived capture).
    pub struct NoteCoverSet;
    impl Op for NoteCoverSet {
        const NAME: &'static str = "note.cover.set";
        type Input = t::NoteCoverSetRequest;
        type Result = Option<t::NoteCover>;
    }
    /// Imports an image from local path, attachment, completed media job, or safe URL into `asset/`.
    pub struct NoteAssetImport;
    impl Op for NoteAssetImport {
        const NAME: &'static str = "note.asset.import";
        type Input = t::NoteAssetImportRequest;
        type Result = t::NoteAssetImportResult;
    }
    /// Exports a `doc` note into one self-contained, print-ready HTML file.
    pub struct NoteExportHtml;
    impl Op for NoteExportHtml {
        const NAME: &'static str = "note.export.html";
        type Input = t::NoteExportHtmlRequest;
        type Result = t::NoteExportHtmlResult;
    }
    /// Resolves structured metadata for external embed URLs (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web).
    pub struct NoteEmbedUnfurl;
    impl Op for NoteEmbedUnfurl {
        const NAME: &'static str = "note.embed.unfurl";
        type Input = t::NoteEmbedUnfurlRequest;
        type Result = t::EmbedMeta;
    }
}
