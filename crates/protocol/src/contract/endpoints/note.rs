macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "note",
            /// Notes filtered by channel, issue, noteType, or parentId, newest first.
            NoteList "note.list" (NoteListRequest) -> (Vec<Note>) { can: [User, Remote, Orchestrator, Session] },
            NoteGet "note.get" (NoteGetInput) -> (Note) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Reads the note's primary entry file content (optionally at a historical immutable snapshot version).
            NoteContentGet "note.content.get" (NoteReadRequest) -> (NoteContent) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Creates a new directory-backed note seeded with starter files for its `noteType`.
            NoteCreate "note.create" (NoteRequest) -> (Note) { can: [User, Remote, Orchestrator, Session] },
            /// Cuts a new immutable directory snapshot version over the latest state.
            NoteVersionCreate "note.version.create" (NoteVersionRequest) -> (Note) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Updates a note's title, parent, sort order, or linked issue.
            NoteUpdate "note.update" (NoteUpdateRequest) -> (Note) { about: ["id"], can: [User, Remote] },
            NoteDelete "note.delete" (NoteDeleteInput) -> () { about: ["id"], can: [User, Remote], dry_run: "note.previewDelete" },
            NotePreviewDelete "note.previewDelete" (NoteDeleteInput) -> (Preview) { about: ["id"], can: [User, Remote] },
            /// Moves a note within the page tree hierarchy (enforcing cycle protection).
            NoteTreeMove "note.tree.move" (NoteTreeMoveRequest) -> (Note) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Lists outgoing `[[note:...]]`/`[[issue:...]]` links and backlinks for an entity.
            NoteLinkList "note.link.list" (EntityLinkListRequest) -> (EntityLinkListResult) { about: ["entityId"], can: [User, Remote, Orchestrator, Session] },
            /// Lists outgoing and incoming canonical `entity_link` edges for any entity.
            EntityLinkList "entity.link.list" (EntityLinkListRequest) -> (EntityLinkListResult) { about: ["entityId"], can: [User, Remote, Orchestrator, Session] },
            /// Explicitly creates or updates a canonical cross-system link edge.
            EntityLinkUpsert "entity.link.upsert" (EntityLinkUpsertRequest) -> (EntityLink) { about: ["source", "target"], can: [User, Remote, Orchestrator, Session] },
            /// Deletes a cross-system link edge (normalizing symmetric kinds automatically).
            EntityLinkDelete "entity.link.delete" (EntityLinkDeleteRequest) -> () { about: ["source", "target"], can: [User, Remote, Orchestrator, Session] },
            /// Projects a `doc` note's blocks, slide count, word count, and extracted links.
            NoteDocView "note.doc.view" (NoteDocViewRequest) -> (DocView) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Appends a DocBlock to a `doc` note cleanly via Loro CRDT.
            NoteDocAppendBlock "note.doc.appendBlock" (NoteDocAppendBlockRequest) -> (DocView) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Applies incremental `DocMutationOp`s to a `doc` note cleanly via Loro CRDT.
            NoteDocApplyOps "note.doc.applyOps" (NoteDocApplyOpsRequest) -> (DocView) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Allocates a non-overlapping Frame (`container`) region on a `canvas` whiteboard and broadcasts live agent presence.
            NoteCanvasAllocateFrame "note.canvas.allocateFrame" (NoteCanvasAllocateFrameRequest) -> (NoteCanvasFrameResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Draws an auto-laid-out flowchart (nodes + labeled arrows) inside a target Frame in one atomic CRDT commit.
            NoteCanvasDrawFlowchart "note.canvas.drawFlowchart" (NoteCanvasDrawFlowchartRequest) -> (NoteCanvasMutationResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Posts a categorized sticky note (`topic`, `decision`, `risk`, `todo`) into a Frame or next to a target element.
            NoteCanvasAddSticky "note.canvas.addSticky" (NoteCanvasAddStickyRequest) -> (NoteCanvasMutationResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Pins a generated or local image card into a Frame or next to a target element on a `canvas` whiteboard.
            NoteCanvasPinImage "note.canvas.pinImage" (NoteCanvasPinImageRequest) -> (NoteCanvasMutationResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Applies a curated 4-zone meeting template (`apply`) or reorganizes existing board elements into it (`organize`).
            NoteCanvasApplyTemplate "note.canvas.applyTemplate" (NoteCanvasApplyTemplateRequest) -> (NoteCanvasApplyTemplateResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Archives a collaborative whiteboard into a structured meeting minutes Doc and optionally batch-creates Issues from `todo` stickies.
            NoteCanvasMeetingWrapUp "note.canvas.meetingWrapUp" (NoteCanvasMeetingWrapUpRequest) -> (NoteCanvasMeetingWrapUpResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Applies element-level Loro CRDT patches (upsert/delete elements or update meta) to a `canvas` whiteboard without clobbering concurrent peers.
            NoteCanvasPatch "note.canvas.patch" (NoteCanvasPatchRequest) -> (NoteCanvasMutationResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Projects a filtered, sorted, grouped, and summarized Multi-Dimensional Base sheet.
            NoteBaseView "note.base.view" (BaseViewRequest) -> (BaseViewSnapshot) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Inserts or updates a row in a `base` note sheet.
            NoteBaseUpsertRow "note.base.upsertRow" (BaseUpsertRowRequest) -> (BaseViewSnapshot) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Creates a Base note with template, decoration, sheets, and backing row pages.
            NoteBaseCreate "note.base.create" (BaseCreateRequest) -> (BaseCreateResult) { can: [User, Remote, Orchestrator, Session] },
            /// Mutates Base sheet columns and schema constraints atomically.
            NoteBaseColumnMutate "note.base.mutateColumn" (BaseColumnMutateRequest) -> (BaseViewSnapshot) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Mutates Base sheet views, filters, sorts, gallery config, or decoration.
            NoteBaseViewMutate "note.base.mutateView" (BaseViewMutateRequest) -> (BaseViewSnapshot) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Mutates Base rows (upsert, delete, reorder) with schema validation and Row=Page lifecycle.
            NoteBaseRowMutate "note.base.mutateRow" (BaseRowMutateRequest) -> (BaseViewSnapshot) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Runs an Agent Action column across selected or pending rows of a `base` note sheet.
            NoteBaseRunAgentColumn "note.base.runAgentColumn" (BaseRunAgentColumnRequest) -> (BaseRunAgentColumnResult) { about: ["id"], can: [User, Remote, Orchestrator] },
            /// Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row.
            NoteAnnotationUpsert "note.annotation.upsert" (NoteAnnotationUpsertRequest) -> (NoteAnnotationMutationResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Deletes a non-destructive `MediaAnnotation` from a `doc` media/compare block or `media` note.
            NoteAnnotationDelete "note.annotation.delete" (NoteAnnotationDeleteRequest) -> (NoteAnnotationMutationResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Bidirectionally syncs `MediaAnnotation` pins in a `doc` note with an embedded `base` review checklist (creating one when absent).
            NoteBaseSyncReview "note.base.syncReview" (NoteReviewSyncRequest) -> (NoteReviewSyncResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// All 4 consolidated note primitives (`doc`, `base`, `canvas`, `media`).
            NoteTypeList "note.type.list" () -> (Vec<NoteTypeInfo>) { can: [User, Remote, Orchestrator, Session] },
            /// A note primitive's SKILL.md guide or one of its named reference chapters.
            NoteTypeRead "note.type.read" (NoteTypeReadRequest) -> (NoteTypeGuide) { can: [User, Remote, Orchestrator, Session] },
            /// Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory.
            NoteFileList "note.file.list" (NoteFileListRequest) -> (NoteFileListResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Reads one file by relative path inside a note directory (or historical version snapshot).
            NoteFileGet "note.file.get" (NoteFileGetRequest) -> (NoteFileContent) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync.
            NoteFileWrite "note.file.write" (NoteFileWriteRequest) -> (NoteFileWriteResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync.
            NoteFileDelete "note.file.delete" (NoteFileDeleteRequest) -> (NoteFileDeleteResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// The open and resolved suggestions on a note, oldest first.
            NoteSuggestionList "note.suggestion.list" (NoteSuggestionListInput) -> (Vec<Suggestion>) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// A proposed edit to a file or structured target inside a note directory.
            NoteSuggestionCreate "note.suggestion.create" (NoteSuggestionCreateInput) -> (Suggestion) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Accepts a pending suggestion and applies it to the note directory and collab state.
            NoteSuggestionAccept "note.suggestion.accept" (NoteSuggestionAcceptInput) -> (Suggestion) { about: ["id"], can: [User, Remote] },
            NoteSuggestionReject "note.suggestion.reject" (NoteSuggestionAcceptInput) -> (Suggestion) { about: ["id"], can: [User, Remote] },
            /// Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite.
            NotePresenceUpdate "note.presence.update" (NotePresenceUpdateRequest) -> () { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Collaborative commit history timeline, newest first.
            NoteHistoryList "note.history.list" (NoteHistoryListRequest) -> (Vec<NoteHistoryEntry>) { about: ["id"], can: [User, Remote] },
            /// Read-only snapshot projection at the requested Loro frontiers.
            NoteHistoryPreview "note.history.preview" (NoteHistoryPreviewRequest) -> (NoteHistoryPreviewResult) { about: ["id"], can: [User, Remote] },
            /// Restore a note to the snapshot at the requested Loro frontiers as a new commit.
            NoteHistoryRestore "note.history.restore" (NoteHistoryRestoreRequest) -> (Note) { about: ["id"], can: [User, Remote] },
            /// Fork a new note starting from the snapshot at the requested Loro frontiers.
            NoteHistoryFork "note.history.fork" (NoteHistoryForkRequest) -> (Note) { about: ["id"], can: [User, Remote] },
            /// Selectively undo commits matching one origin while preserving concurrent edits from other actors.
            NoteHistoryUndoOrigin "note.history.undoOrigin" (NoteHistoryUndoOriginRequest) -> (Note) { about: ["id"], can: [User, Remote] },
            /// Compact old operation history into a shallow snapshot while keeping current state intact.
            NoteHistoryCompact "note.history.compact" (NoteHistoryCompactRequest) -> (Note) { about: ["id"], can: [User, Remote] },
            /// Export incremental Loro CRDT updates (or full snapshot) relative to a client VersionVector.
            NoteCollabExport "note.collab.export" (NoteCollabExportRequest) -> (NoteCollabExportResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Import incremental Loro CRDT updates (or snapshot) into a note and optionally return missing server updates.
            NoteCollabImport "note.collab.import" (NoteCollabImportRequest) -> (NoteCollabImportResult) { about: ["id"], can: [User, Remote] },
            /// Saves or clears a note cover image (`asset/cover.<hash>.<ext>` or derived capture).
            NoteCoverSet "note.cover.set" (NoteCoverSetRequest) -> (Option<NoteCover>) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Imports an image into `asset/` from local path, attachment, media job, or safe URL.
            NoteAssetImport "note.asset.import" (NoteAssetImportRequest) -> (NoteAssetImportResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Exports a `doc` note to one self-contained, print-ready HTML file; printing it from a browser makes the PDF.
            NoteExportHtml "note.export.html" (NoteExportHtmlRequest) -> (NoteExportHtmlResult) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// Unfurls external URL metadata (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web).
            NoteEmbedUnfurl "note.embed.unfurl" (NoteEmbedUnfurlRequest) -> (EmbedMeta) { can: [User, Remote, Orchestrator, Session] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
