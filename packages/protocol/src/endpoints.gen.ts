// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Endpoint } from "./endpoint";
import * as S from "./schema.gen";
import type * as T from "./shapes.gen";

/** One answer per op: what the server does with each. */
export interface Handlers {
  readonly "agent.list": () => Promise<T.Agent[]>;
  /** The issues of each profile as it would be dispatched now; a draft not saved yet too. */
  readonly "agent.validate": (a: T.AgentValidateRequest) => Promise<T.AgentValidation[]>;
  /** Create allocates an identity; callers with an existing identity use save. */
  readonly "agent.create": (a: T.Agent) => Promise<T.Agent>;
  readonly "agent.update": (a: T.Agent) => Promise<T.Agent>;
  /** Idempotently register or update an external coding agent teammate with a W-XX code. */
  readonly "agent.register": (a: T.AgentRegisterInput) => Promise<T.Agent>;
  readonly "agent.delete": (a: T.AgentDeleteInput) => Promise<void>;
  /** What delete would do, refused as it would be; nothing changes. */
  readonly "agent.previewDelete": (a: T.AgentDeleteInput) => Promise<T.Preview>;
  /** The templates a profile can be installed from: the built-in ones, then those added on this machine. */
  readonly "agent.template.list": () => Promise<T.AgentTemplate[]>;
  /** A new profile from a template; installing one again makes another. */
  readonly "agent.template.install": (a: T.AgentTemplateInstallInput) => Promise<T.Agent>;
  /** A profile made again from its template's version now. */
  readonly "agent.template.update": (a: T.AgentTemplateUpdateInput) => Promise<T.Agent>;
  /** A template folder on this machine copied in beside the built-in ones; nothing is installed. */
  readonly "agent.template.add": (a: T.AgentTemplateAddInput) => Promise<T.AgentTemplate>;
  /** An added template gone; the profiles installed from it stay. */
  readonly "agent.template.delete": (a: T.AgentDeleteInput) => Promise<void>;
  readonly "skill.list": () => Promise<T.Skill[]>;
  /** Create allocates an identity; callers with an existing identity use save. */
  readonly "skill.create": (a: T.Skill) => Promise<T.Skill>;
  readonly "skill.update": (a: T.Skill) => Promise<T.Skill>;
  readonly "skill.delete": (a: T.SkillDeleteInput) => Promise<void>;
  readonly "runtime.list": () => Promise<T.RuntimeInfo[]>;
  readonly "runtime.refresh": (a: T.RuntimeRefreshInput) => Promise<T.RuntimeInfo>;
  readonly "runtime.setting.update": (a: T.RuntimeSettingUpdateInput) => Promise<T.RuntimeInfo>;
  readonly "runtime.mcp.list": (a: T.McpListInput) => Promise<T.McpListResult>;
  readonly "runtime.mcp.install": (a: T.McpInstallInput) => Promise<T.McpHostInfo>;
  readonly "runtime.mcp.uninstall": (a: T.McpUninstallInput) => Promise<T.McpHostInfo>;
  readonly "runtime.mcpServer.list": (a: T.McpServerListInput) => Promise<T.McpServerListResult>;
  readonly "runtime.mcpServer.save": (a: T.McpServerSaveInput) => Promise<T.McpServerListResult>;
  readonly "runtime.mcpServer.toggle": (a: T.McpServerToggleInput) => Promise<T.McpServerListResult>;
  readonly "runtime.mcpServer.remove": (a: T.McpServerRemoveInput) => Promise<T.McpServerListResult>;
  /** An agent's memories from the database and its configured sources. */
  readonly "memory.list": (a: T.MemoryListInput) => Promise<T.MemoryList>;
  /** What the agent would recall for this repo and input. */
  readonly "memory.recall": (a: T.MemoryRecallInput) => Promise<T.RecallPreview>;
  readonly "memory.create": (a: T.MemoryCreateInput) => Promise<T.Memory>;
  /** Memories whose words match, from every source the agent has; none named is every profile's. */
  readonly "memory.search": (a: T.MemorySearchInput) => Promise<T.MemorySearch>;
  readonly "memory.delete": (a: T.MemoryDeleteInput) => Promise<void>;
  /** What delete would do, refused as it would be; nothing changes. */
  readonly "memory.previewDelete": (a: T.MemoryDeleteInput) => Promise<T.Preview>;
  readonly "repo.pr.submit": (a: T.SubmitBranch) => Promise<T.BranchPublication>;
  readonly "github.get": () => Promise<T.GitHubStatus>;
  readonly "github.refresh": () => Promise<T.GitHubStatus>;
  readonly "repo.list": () => Promise<T.RepoSummary[]>;
  /** The first thing Create would refuse in this repo, without making it. */
  readonly "repo.validate": (a: T.NewRepo) => Promise<T.Validation>;
  readonly "repo.create": (a: T.NewRepo) => Promise<T.RepoSummary>;
  readonly "repo.mount": (a: T.MountRepo) => Promise<T.RepoSummary>;
  readonly "repo.unmount": (a: T.RepoUnmountInput) => Promise<void>;
  readonly "repo.language.list": (a: T.RepoLanguageListInput) => Promise<T.RepoLanguages>;
  readonly "repo.template.list": (a: T.RepoTemplateListInput) => Promise<T.RepoTemplates>;
  readonly "repo.activity.get": (a: T.RepoActivityGetInput) => Promise<T.RepoActivity>;
  /** Stops a session's turn; it stays, and a comment starts the next. */
  readonly "session.stop": (a: T.SessionStopInput) => Promise<void>;
  readonly "session.list": (a: T.SessionListInput) => Promise<T.Session[]>;
  readonly "session.get": (a: T.SessionGetInput) => Promise<T.Session>;
  /** Its log, oldest first. `run` narrows to one run; cursor fields page history. */
  readonly "session.event.list": (a: T.SessionEventListInput) => Promise<T.SessionEventPage>;
  readonly "session.openWorkspace": (a: T.SessionOpenWorkspaceInput) => Promise<T.SessionWorkspace>;
  /** Closes a direct workspace chat session, aborting any running turn without touching the project directory. */
  readonly "session.closeWorkspace": (a: T.SessionCloseWorkspaceInput) => Promise<void>;
  /** Starts a turn when idle; steers the current turn when working. */
  readonly "session.send": (a: T.SessionSendInput) => Promise<T.Session>;
  readonly "session.respondPermission": (a: T.SessionRespondPermissionInput) => Promise<void>;
  readonly "session.respondInteraction": (a: T.SessionRespondInteractionInput) => Promise<void>;
  readonly "session.setConfig": (a: T.SessionSetConfigInput) => Promise<T.SessionWorkspace>;
  readonly "session.childTranscript": (a: T.SessionChildTranscriptInput) => Promise<T.SessionChildTranscript>;
  /** Manually triggers context compaction for a durable or runtime session. */
  readonly "session.compact": (a: T.SessionCompactInput) => Promise<T.SessionCompactResult>;
  /** Executes a durable CodeMode JavaScript script in the session's tool context. */
  readonly "session.runCode": (a: T.SessionRunCodeInput) => Promise<T.SessionRunCodeResult>;
  /** Saves the turn begun at a step of a session's log as an eval case with expected behavior. */
  readonly "session.eval.create": (a: T.SessionEvalRequest) => Promise<T.SessionEval>;
  /** Lists pending durable tool approvals for a session. */
  readonly "session.approval.list": (a: T.SessionApprovalListInput) => Promise<T.SessionApproval[]>;
  /** Approves or rejects a pending durable tool approval for a session. */
  readonly "session.approval.resolve": (a: T.SessionApprovalResolveInput) => Promise<void>;
  readonly "issue.conversation.get": (a: T.IssueConversationGetInput) => Promise<string | null>;
  /** The GitHub pull requests and issues an issue delivered or mentions, as cards; fields GitHub could not answer stay empty. */
  readonly "issue.github.list": (a: T.IssueGithubListInput) => Promise<T.GitHubRef[]>;
  /** Lists standalone comments attached directly to an issue, oldest first. */
  readonly "issue.comment.list": (a: T.IssueCommentListInput) => Promise<T.IssueComment[]>;
  /** To the issue's newest session, as the user: a comment is on the issue, not on one step. A closed issue is refused: reopen it. */
  readonly "issue.comment.create": (a: T.IssueCommentCreateInput) => Promise<T.Applied>;
  /** Deletes a standalone comment belonging to an issue. */
  readonly "issue.comment.delete": (a: T.IssueCommentDeleteInput) => Promise<void>;
  readonly "issue.diff.get": (a: T.IssueDiffGetInput) => Promise<T.Changes>;
  /** One joined read of issues and their real sessions, including explicit missing records. */
  readonly "issue.history.list": () => Promise<T.IssueHistory[]>;
  /** The open issues by default, the newest first; the filter narrows them. */
  readonly "issue.list": (a: T.IssueFilter) => Promise<T.Issue[]>;
  /** A verdict on what was handed back; a pass only makes it ready, completing it is issue.status.update to done. */
  readonly "issue.review": (a: T.IssueReviewInput) => Promise<T.Issue>;
  /** The issue becomes a parent issue and the split's issues its children, started at once. */
  readonly "issue.split": (a: T.IssueSplitInput) => Promise<string>;
  readonly "issue.get": (a: T.IssueGetInput) => Promise<T.Issue>;
  readonly "issue.run.list": (a: T.IssueRunListInput) => Promise<T.Run[]>;
  /** The issue's milestones, newest first, and what all its runs cost. */
  readonly "issue.timeline.get": (a: T.IssueTimelineGetInput) => Promise<T.IssueTimeline>;
  readonly "issue.create": (a: T.IssueRequest) => Promise<T.AppliedIssue>;
  readonly "issue.update": (a: T.IssueUpdateInput) => Promise<T.AppliedIssue>;
  /** An image on the before or after side of a compare pair in one acceptance table row; returns the row's pairs. */
  readonly "issue.evidence.attach": (a: T.IssueEvidenceInput) => Promise<T.ComparePair[]>;
  readonly "issue.delete": (a: T.IssueDeleteInput) => Promise<void>;
  /** What issue.delete would do, refused as it would be; nothing changes. */
  readonly "issue.previewDelete": (a: T.IssueDeleteInput) => Promise<T.Preview>;
  /** Moving an issue is what it does, by where it stands: todo sends it out (or waits for room), or back from review is another round (the words are the findings. */
  readonly "issue.status.update": (a: T.IssueStatusUpdateInput) => Promise<T.AppliedIssue>;
  /** What issue.status.update would do with the same body, refused as it would be; nothing changes. */
  readonly "issue.status.previewUpdate": (a: T.IssueStatusUpdateInput) => Promise<T.Preview>;
  /** A session reads the code and writes the backlog issue to the issue's format (title, description, acceptance standards), then leaves. */
  readonly "issue.refine": (a: T.IssueRefineInput) => Promise<T.Issue>;
  /** Deterministic issue cycle-time and retro analytics for a time window. */
  readonly "issue.retro.get": (a: T.IssueRetroGetInput) => Promise<T.IssueRetroReport>;
  /** Three-part morning digest combining overnight progress, repo health, and confirmable backlog triage. */
  readonly "issue.digest.get": (a: T.IssueDigestGetInput) => Promise<T.MorningDigest>;
  /** Pending backlog triage suggestions awaiting explicit user confirmation. */
  readonly "issue.triage.list": () => Promise<T.BacklogTriageSuggestion[]>;
  /** Proposes a non-destructive triage suggestion for a backlog issue without overwriting its fields. */
  readonly "issue.triage.suggest": (a: T.BacklogTriageSuggestInput) => Promise<T.BacklogTriageSuggestion>;
  /** Applies a pending backlog triage suggestion after explicit user click/confirmation. */
  readonly "issue.triage.confirm": (a: T.BacklogTriageConfirmInput) => Promise<T.AppliedIssue>;
  /** Dismisses a pending backlog triage suggestion without modifying the issue. */
  readonly "issue.triage.dismiss": (a: T.BacklogTriageDismissInput) => Promise<void>;
  readonly "cron.create": (a: T.CronRequest) => Promise<T.Cron>;
  readonly "cron.list": () => Promise<T.Cron[]>;
  /** Only what the body gives changes. */
  readonly "cron.update": (a: T.CronUpdateInput) => Promise<void>;
  readonly "cron.delete": (a: T.CronDeleteInput) => Promise<void>;
  /** What delete would do, refused as it would be; nothing changes. */
  readonly "cron.previewDelete": (a: T.CronDeleteInput) => Promise<T.Preview>;
  readonly "channel.message.send": (a: T.SayRequest) => Promise<void>;
  readonly "channel.create": (a: T.ChannelRequest) => Promise<string>;
  readonly "channel.update": (a: T.ChannelUpdateInput) => Promise<void>;
  /** What deleteTask would do, refused as it would be; nothing changes. */
  readonly "channel.message.list": (a: T.ChannelMessageListInput) => Promise<T.ChatMessage[]>;
  readonly "channel.markRead": (a: T.ChannelMarkReadInput) => Promise<void>;
  /** The user's own words, changed; nobody is told again. */
  readonly "channel.message.update": (a: T.MessageEdit) => Promise<T.ChatMessage>;
  /** Any message: its words go, its number stays, and what it still had to hand is dropped. */
  readonly "channel.message.delete": (a: T.ChannelMessageDeleteInput) => Promise<void>;
  /** What channel.message.delete would do, refused as it would be; nothing changes. */
  readonly "channel.message.previewDelete": (a: T.ChannelMessageDeleteInput) => Promise<T.Preview>;
  readonly "channel.message.search": (a: T.MessageSearch) => Promise<T.MessageHit[]>;
  /** The user's reaction on or off; as it already is, nothing changes. */
  readonly "channel.reaction.set": (a: T.ReactionSet) => Promise<T.ChatMessage>;
  /** The message pinned or not; as it already is, nothing changes. */
  readonly "channel.pin.set": (a: T.ChannelPinSetInput) => Promise<T.ChatMessage>;
  /** A channel's pinned messages, newest pinned first. */
  readonly "channel.pin.list": (a: T.ChannelPinListInput) => Promise<T.ChatMessage[]>;
  /** The thread under a message, made if it has none: its id. requestKey: as IssueRequest's. */
  readonly "channel.thread.create": (a: T.ChannelThreadCreateInput) => Promise<string>;
  /** Out of the sidebar and the thread lists (on), or back. its messages and address stay. */
  readonly "channel.archive.set": (a: T.OnSet) => Promise<void>;
  /** A channel nothing points at any more, with its threads and messages. */
  readonly "channel.delete": (a: T.ChannelPinListInput) => Promise<void>;
  /** What channel.delete would do, refused as it would be; nothing changes. */
  readonly "channel.previewDelete": (a: T.ChannelPinListInput) => Promise<T.Preview>;
  /** The user's direct channel with a helper profile (or another participant), made if there is none: its id. */
  readonly "channel.direct.create": (a: T.ChannelDirectCreateInput) => Promise<string>;
  readonly "channel.notify.set": (a: T.NotifyRequest) => Promise<void>;
  /** The user's read moved back to just before this message. */
  readonly "channel.markUnread": (a: T.ChannelMarkUnreadInput) => Promise<void>;
  /** Every channel and direct channel, the default first. */
  readonly "channel.list": () => Promise<T.Channel[]>;
  /** The places the caller has not read all of, the newest first. */
  readonly "channel.unread.list": () => Promise<T.ChannelUnread[]>;
  readonly "connector.login": (a: T.ConnectorLoginInput) => Promise<T.ConnectorStatus>;
  readonly "connector.verify": (a: T.ConnectorVerifyInput) => Promise<T.ConnectorStatus>;
  readonly "connector.logout": (a: T.ConnectorLogoutInput) => Promise<T.ConnectorStatus>;
  readonly "connector.channel.set": (a: T.ConnectorChannelSetInput) => Promise<T.ConnectorStatus>;
  readonly "media.dialogue.create": (a: T.MediaSpeakersRequest) => Promise<T.MediaAudioJob>;
  readonly "media.voiceDesign.create": (a: T.MediaVoiceDesignRequest) => Promise<T.MediaAudioJob>;
  readonly "media.clone.create": (a: T.MediaCloneRequest) => Promise<T.MediaAudioJob>;
  readonly "media.transcription.create": (a: T.MediaTranscriptionRequest) => Promise<T.MediaAudioJob>;
  readonly "media.audio.resume": (a: T.MediaJobRequest) => Promise<T.MediaAudioJob>;
  readonly "media.audio.previewCleanup": (a: T.MediaJobRequest) => Promise<T.Preview>;
  readonly "media.audio.cleanup": (a: T.MediaJobRequest) => Promise<T.MediaAudioJob>;
  readonly "media.input.create": (a: T.MediaInputRequest) => Promise<T.MediaInput>;
  /** A kept attachment (a library item) taken as an input, checked as an upload is. */
  readonly "media.input.adopt": (a: T.MediaInputAdoptInput) => Promise<T.MediaInput>;
  readonly "media.input.list": () => Promise<T.MediaInput[]>;
  readonly "media.input.delete": (a: T.MediaJobRequest) => Promise<void>;
  readonly "media.input.previewDelete": (a: T.MediaJobRequest) => Promise<T.Preview>;
  readonly "media.image.create": (a: T.MediaImageRequest) => Promise<T.MediaImageJob>;
  readonly "media.understanding.create": (a: T.MediaUnderstandingRequest) => Promise<T.MediaUnderstandingJob>;
  readonly "media.understanding.authorize": (a: T.MediaUnderstandingAuthorizationRequest) => Promise<T.MediaUnderstandingJob>;
  readonly "media.understanding.start": (a: T.MediaJobRequest) => Promise<T.MediaUnderstandingJob>;
  readonly "media.speech.create": (a: T.MediaSpeechRequest) => Promise<T.MediaSpeechJob>;
  readonly "media.speech.resume": (a: T.MediaJobRequest) => Promise<T.MediaSpeechJob>;
  readonly "media.understanding.cleanup": (a: T.MediaJobRequest) => Promise<T.MediaUnderstandingJob>;
  readonly "media.job.get": (a: T.MediaJobRequest) => Promise<T.MediaJob>;
  readonly "media.job.cancel": (a: T.MediaJobRequest) => Promise<T.MediaJob>;
  readonly "media.job.previewRelease": (a: T.MediaJobRequest) => Promise<T.Preview>;
  readonly "media.job.release": (a: T.MediaJobRequest) => Promise<T.MediaJob>;
  readonly "media.job.download": (a: T.MediaJobRequest) => Promise<T.MediaJob>;
  readonly "media.job.list": () => Promise<T.MediaJob[]>;
  /** Newest first. */
  readonly "library.item.list": (a: T.LibraryListRequest) => Promise<T.LibraryItems>;
  readonly "library.item.add": (a: T.LibraryAddRequest) => Promise<T.LibraryItem>;
  /** Only the item goes: a message that has the file still opens it. */
  readonly "library.item.delete": (a: T.LibraryItemDeleteInput) => Promise<void>;
  readonly "library.item.previewDelete": (a: T.LibraryItemDeleteInput) => Promise<T.Preview>;
  /** Whether MOSS Live takes the key: a session is attached and closed again, nothing is said. */
  readonly "voice.moss.verify": () => Promise<T.Validation>;
  /** Notes filtered by channel, issue, noteType, or parentId, newest first. */
  readonly "note.list": (a: T.NoteListRequest) => Promise<T.Note[]>;
  readonly "note.get": (a: T.NoteGetInput) => Promise<T.Note>;
  /** Reads the note's primary entry file content (optionally at a historical immutable snapshot version). */
  readonly "note.content.get": (a: T.NoteReadRequest) => Promise<T.NoteContent>;
  /** Creates a new directory-backed note seeded with starter files for its `noteType`. */
  readonly "note.create": (a: T.NoteRequest) => Promise<T.Note>;
  /** Cuts a new immutable directory snapshot version over the latest state. */
  readonly "note.version.create": (a: T.NoteVersionRequest) => Promise<T.Note>;
  /** Updates a note's title, parent, sort order, or linked issue. */
  readonly "note.update": (a: T.NoteUpdateRequest) => Promise<T.Note>;
  readonly "note.delete": (a: T.NoteDeleteInput) => Promise<void>;
  readonly "note.previewDelete": (a: T.NoteDeleteInput) => Promise<T.Preview>;
  /** Moves a note within the page tree hierarchy (enforcing cycle protection). */
  readonly "note.tree.move": (a: T.NoteTreeMoveRequest) => Promise<T.Note>;
  /** Lists outgoing `[[note:...]]`/`[[issue:...]]` links and backlinks for an entity. */
  readonly "note.link.list": (a: T.EntityLinkListRequest) => Promise<T.EntityLinkListResult>;
  /** Lists outgoing and incoming canonical `entity_link` edges for any entity. */
  readonly "entity.link.list": (a: T.EntityLinkListRequest) => Promise<T.EntityLinkListResult>;
  /** Explicitly creates or updates a canonical cross-system link edge. */
  readonly "entity.link.upsert": (a: T.EntityLinkUpsertRequest) => Promise<T.EntityLink>;
  /** Deletes a cross-system link edge (normalizing symmetric kinds automatically). */
  readonly "entity.link.delete": (a: T.EntityLinkDeleteRequest) => Promise<void>;
  /** Projects a `doc` note's blocks, slide count, word count, and extracted links. */
  readonly "note.doc.view": (a: T.NoteDocViewRequest) => Promise<T.DocView>;
  /** Appends a DocBlock to a `doc` note cleanly via Loro CRDT. */
  readonly "note.doc.appendBlock": (a: T.NoteDocAppendBlockRequest) => Promise<T.DocView>;
  /** Applies incremental `DocMutationOp`s to a `doc` note cleanly via Loro CRDT. */
  readonly "note.doc.applyOps": (a: T.NoteDocApplyOpsRequest) => Promise<T.DocView>;
  /** Allocates a non-overlapping Frame (`container`) region on a `canvas` whiteboard and broadcasts live agent presence. */
  readonly "note.canvas.allocateFrame": (a: T.NoteCanvasAllocateFrameRequest) => Promise<T.NoteCanvasFrameResult>;
  /** Draws an auto-laid-out flowchart (nodes + labeled arrows) inside a target Frame in one atomic CRDT commit. */
  readonly "note.canvas.drawFlowchart": (a: T.NoteCanvasDrawFlowchartRequest) => Promise<T.NoteCanvasMutationResult>;
  /** Posts a categorized sticky note (`topic`, `decision`, `risk`, `todo`) into a Frame or next to a target element. */
  readonly "note.canvas.addSticky": (a: T.NoteCanvasAddStickyRequest) => Promise<T.NoteCanvasMutationResult>;
  /** Pins a generated or local image card into a Frame or next to a target element on a `canvas` whiteboard. */
  readonly "note.canvas.pinImage": (a: T.NoteCanvasPinImageRequest) => Promise<T.NoteCanvasMutationResult>;
  /** Applies a curated 4-zone meeting template (`apply`) or reorganizes existing board elements into it (`organize`). */
  readonly "note.canvas.applyTemplate": (a: T.NoteCanvasApplyTemplateRequest) => Promise<T.NoteCanvasApplyTemplateResult>;
  /** Archives a collaborative whiteboard into a structured meeting minutes Doc and optionally batch-creates Issues from `todo` stickies. */
  readonly "note.canvas.meetingWrapUp": (a: T.NoteCanvasMeetingWrapUpRequest) => Promise<T.NoteCanvasMeetingWrapUpResult>;
  /** Applies element-level Loro CRDT patches (upsert/delete elements or update meta) to a `canvas` whiteboard without clobbering concurrent peers. */
  readonly "note.canvas.patch": (a: T.NoteCanvasPatchRequest) => Promise<T.NoteCanvasMutationResult>;
  /** Projects a filtered, sorted, grouped, and summarized Multi-Dimensional Base sheet. */
  readonly "note.base.view": (a: T.BaseViewRequest) => Promise<T.BaseViewSnapshot>;
  /** Inserts or updates a row in a `base` note sheet. */
  readonly "note.base.upsertRow": (a: T.BaseUpsertRowRequest) => Promise<T.BaseViewSnapshot>;
  /** Creates a Base note with template, decoration, sheets, and backing row pages. */
  readonly "note.base.create": (a: T.BaseCreateRequest) => Promise<T.BaseCreateResult>;
  /** Mutates Base sheet columns and schema constraints atomically. */
  readonly "note.base.mutateColumn": (a: T.BaseColumnMutateRequest) => Promise<T.BaseViewSnapshot>;
  /** Mutates Base sheet views, filters, sorts, gallery config, or decoration. */
  readonly "note.base.mutateView": (a: T.BaseViewMutateRequest) => Promise<T.BaseViewSnapshot>;
  /** Mutates Base rows (upsert, delete, reorder) with schema validation and Row=Page lifecycle. */
  readonly "note.base.mutateRow": (a: T.BaseRowMutateRequest) => Promise<T.BaseViewSnapshot>;
  /** Runs an Agent Action column across selected or pending rows of a `base` note sheet. */
  readonly "note.base.runAgentColumn": (a: T.BaseRunAgentColumnRequest) => Promise<T.BaseRunAgentColumnResult>;
  /** Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row. */
  readonly "note.annotation.upsert": (a: T.NoteAnnotationUpsertRequest) => Promise<T.NoteAnnotationMutationResult>;
  /** Deletes a non-destructive `MediaAnnotation` from a `doc` media/compare block or `media` note. */
  readonly "note.annotation.delete": (a: T.NoteAnnotationDeleteRequest) => Promise<T.NoteAnnotationMutationResult>;
  /** Bidirectionally syncs `MediaAnnotation` pins in a `doc` note with an embedded `base` review checklist (creating one when absent). */
  readonly "note.base.syncReview": (a: T.NoteReviewSyncRequest) => Promise<T.NoteReviewSyncResult>;
  /** All 4 consolidated note primitives (`doc`, `base`, `canvas`, `media`). */
  readonly "note.type.list": () => Promise<T.NoteTypeInfo[]>;
  /** A note primitive's SKILL.md guide or one of its named reference chapters. */
  readonly "note.type.read": (a: T.NoteTypeReadRequest) => Promise<T.NoteTypeGuide>;
  /** Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory. */
  readonly "note.file.list": (a: T.NoteFileListRequest) => Promise<T.NoteFileListResult>;
  /** Reads one file by relative path inside a note directory (or historical version snapshot). */
  readonly "note.file.get": (a: T.NoteFileGetRequest) => Promise<T.NoteFileContent>;
  /** Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync. */
  readonly "note.file.write": (a: T.NoteFileWriteRequest) => Promise<T.NoteFileWriteResult>;
  /** Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync. */
  readonly "note.file.delete": (a: T.NoteFileDeleteRequest) => Promise<T.NoteFileDeleteResult>;
  /** The open and resolved suggestions on a note, oldest first. */
  readonly "note.suggestion.list": (a: T.NoteSuggestionListInput) => Promise<T.Suggestion[]>;
  /** A proposed edit to a file or structured target inside a note directory. */
  readonly "note.suggestion.create": (a: T.NoteSuggestionCreateInput) => Promise<T.Suggestion>;
  /** Accepts a pending suggestion and applies it to the note directory and collab state. */
  readonly "note.suggestion.accept": (a: T.NoteSuggestionAcceptInput) => Promise<T.Suggestion>;
  readonly "note.suggestion.reject": (a: T.NoteSuggestionAcceptInput) => Promise<T.Suggestion>;
  /** Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite. */
  readonly "note.presence.update": (a: T.NotePresenceUpdateRequest) => Promise<void>;
  /** Collaborative commit history timeline, newest first. */
  readonly "note.history.list": (a: T.NoteHistoryListRequest) => Promise<T.NoteHistoryEntry[]>;
  /** Read-only snapshot projection at the requested Loro frontiers. */
  readonly "note.history.preview": (a: T.NoteHistoryPreviewRequest) => Promise<T.NoteHistoryPreviewResult>;
  /** Restore a note to the snapshot at the requested Loro frontiers as a new commit. */
  readonly "note.history.restore": (a: T.NoteHistoryRestoreRequest) => Promise<T.Note>;
  /** Fork a new note starting from the snapshot at the requested Loro frontiers. */
  readonly "note.history.fork": (a: T.NoteHistoryForkRequest) => Promise<T.Note>;
  /** Selectively undo commits matching one origin while preserving concurrent edits from other actors. */
  readonly "note.history.undoOrigin": (a: T.NoteHistoryUndoOriginRequest) => Promise<T.Note>;
  /** Compact old operation history into a shallow snapshot while keeping current state intact. */
  readonly "note.history.compact": (a: T.NoteHistoryCompactRequest) => Promise<T.Note>;
  /** Export incremental Loro CRDT updates (or full snapshot) relative to a client VersionVector. */
  readonly "note.collab.export": (a: T.NoteCollabExportRequest) => Promise<T.NoteCollabExportResult>;
  /** Import incremental Loro CRDT updates (or snapshot) into a note and optionally return missing server updates. */
  readonly "note.collab.import": (a: T.NoteCollabImportRequest) => Promise<T.NoteCollabImportResult>;
  /** Saves or clears a note cover image (`asset/cover.<hash>.<ext>` or derived capture). */
  readonly "note.cover.set": (a: T.NoteCoverSetRequest) => Promise<T.NoteCover | null>;
  /** Imports an image into `asset/` from local path, attachment, media job, or safe URL. */
  readonly "note.asset.import": (a: T.NoteAssetImportRequest) => Promise<T.NoteAssetImportResult>;
  /** Exports a `doc` note to one self-contained, print-ready HTML file; printing it from a browser makes the PDF. */
  readonly "note.export.html": (a: T.NoteExportHtmlRequest) => Promise<T.NoteExportHtmlResult>;
  /** Unfurls external URL metadata (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web). */
  readonly "note.embed.unfurl": (a: T.NoteEmbedUnfurlRequest) => Promise<T.EmbedMeta>;
  readonly "provider.get": () => Promise<T.ProviderStatus>;
  readonly "provider.update": (a: T.ProviderUpdate) => Promise<T.ProviderStatus>;
  readonly "provider.verify": (a: T.ProviderVerifyRequest) => Promise<T.ProviderStatus>;
  readonly "provider.voice.list": (a: T.ProviderVoiceRequest) => Promise<T.ProviderVoiceListing>;
  readonly "setting.get": () => Promise<T.SettingsStatus>;
  /** The first thing Save would refuse in these settings, without saving them. */
  readonly "setting.validate": (a: T.SettingsUpdate) => Promise<T.Validation>;
  readonly "setting.update": (a: T.SettingsUpdate) => Promise<T.SettingsStatus>;
  /** Kept once by its bytes: the same file again is the same attachment. */
  readonly "attachment.create": (a: T.AttachmentUpload) => Promise<T.Attachment>;
  /** Local regular file imported directly into CAS without base64 framing (`Caller::User` only). */
  readonly "attachment.importPath": (a: T.AttachmentImportPathInput) => Promise<T.Attachment>;
  readonly "server.health.get": () => Promise<T.Health>;
  readonly "debug.snapshot": () => Promise<T.DebugSnapshot>;
  readonly "debug.timeline.list": (a: T.DebugTimelineQuery) => Promise<T.DebugTimelinePage>;
  readonly "debug.timeline.clear": () => Promise<void>;
  readonly "debug.trajectory.list": () => Promise<T.DebugTrajectorySummary[]>;
  readonly "debug.trajectory.get": (a: T.DebugTrajectoryGetRequest) => Promise<T.DebugTrajectoryDetail>;
  readonly "debug.trajectory.export": (a: T.DebugTrajectoryExportRequest) => Promise<T.DebugTrajectoryExportResult>;
  readonly "debug.override.set": (a: T.DebugOverrideConfig) => Promise<T.DebugOverrideConfig>;
  readonly "debug.bundle.export": () => Promise<T.DebugBundleResult>;
  readonly "remote.status": () => Promise<T.RemoteStatus>;
  readonly "remote.enable": (a: T.RemoteEnableRequest) => Promise<T.RemoteStatus>;
  readonly "remote.disable": () => Promise<T.RemoteStatus>;
  readonly "remote.pair.create": () => Promise<T.RemotePairCode>;
  readonly "remote.pair.exchange": (a: T.RemotePairExchangeRequest) => Promise<T.RemotePairExchangeResult>;
  readonly "remote.device.revoke": (a: T.RemoteDeviceRevokeRequest) => Promise<void>;
  readonly "remote.device.rotate": () => Promise<T.RemoteDeviceRotateResult>;
  readonly "remote.media.sign": (a: T.RemoteMediaSignRequest) => Promise<T.RemoteMediaSignResult>;
  readonly "remote.whoami": () => Promise<T.RemoteWhoami>;
  readonly "machine.list": () => Promise<T.MachineInfo[]>;
  readonly "game.shop.list": () => Promise<T.FarmShopView>;
  readonly "game.shop.buy": (a: T.ShopPurchaseRequest) => Promise<T.FarmShopView>;
}

/** Each op's input and the data its success answers with (`undefined` where there is none). */
export interface OpTypes {
  readonly "agent.list": { readonly input: undefined; readonly result: T.Agent[] };
  readonly "agent.validate": { readonly input: T.AgentValidateRequest; readonly result: T.AgentValidation[] };
  readonly "agent.create": { readonly input: T.Agent; readonly result: T.Agent };
  readonly "agent.update": { readonly input: T.Agent; readonly result: T.Agent };
  readonly "agent.register": { readonly input: T.AgentRegisterInput; readonly result: T.Agent };
  readonly "agent.delete": { readonly input: T.AgentDeleteInput; readonly result: undefined };
  readonly "agent.previewDelete": { readonly input: T.AgentDeleteInput; readonly result: T.Preview };
  readonly "agent.template.list": { readonly input: undefined; readonly result: T.AgentTemplate[] };
  readonly "agent.template.install": { readonly input: T.AgentTemplateInstallInput; readonly result: T.Agent };
  readonly "agent.template.update": { readonly input: T.AgentTemplateUpdateInput; readonly result: T.Agent };
  readonly "agent.template.add": { readonly input: T.AgentTemplateAddInput; readonly result: T.AgentTemplate };
  readonly "agent.template.delete": { readonly input: T.AgentDeleteInput; readonly result: undefined };
  readonly "skill.list": { readonly input: undefined; readonly result: T.Skill[] };
  readonly "skill.create": { readonly input: T.Skill; readonly result: T.Skill };
  readonly "skill.update": { readonly input: T.Skill; readonly result: T.Skill };
  readonly "skill.delete": { readonly input: T.SkillDeleteInput; readonly result: undefined };
  readonly "runtime.list": { readonly input: undefined; readonly result: T.RuntimeInfo[] };
  readonly "runtime.refresh": { readonly input: T.RuntimeRefreshInput; readonly result: T.RuntimeInfo };
  readonly "runtime.setting.update": { readonly input: T.RuntimeSettingUpdateInput; readonly result: T.RuntimeInfo };
  readonly "runtime.mcp.list": { readonly input: T.McpListInput; readonly result: T.McpListResult };
  readonly "runtime.mcp.install": { readonly input: T.McpInstallInput; readonly result: T.McpHostInfo };
  readonly "runtime.mcp.uninstall": { readonly input: T.McpUninstallInput; readonly result: T.McpHostInfo };
  readonly "runtime.mcpServer.list": { readonly input: T.McpServerListInput; readonly result: T.McpServerListResult };
  readonly "runtime.mcpServer.save": { readonly input: T.McpServerSaveInput; readonly result: T.McpServerListResult };
  readonly "runtime.mcpServer.toggle": { readonly input: T.McpServerToggleInput; readonly result: T.McpServerListResult };
  readonly "runtime.mcpServer.remove": { readonly input: T.McpServerRemoveInput; readonly result: T.McpServerListResult };
  readonly "memory.list": { readonly input: T.MemoryListInput; readonly result: T.MemoryList };
  readonly "memory.recall": { readonly input: T.MemoryRecallInput; readonly result: T.RecallPreview };
  readonly "memory.create": { readonly input: T.MemoryCreateInput; readonly result: T.Memory };
  readonly "memory.search": { readonly input: T.MemorySearchInput; readonly result: T.MemorySearch };
  readonly "memory.delete": { readonly input: T.MemoryDeleteInput; readonly result: undefined };
  readonly "memory.previewDelete": { readonly input: T.MemoryDeleteInput; readonly result: T.Preview };
  readonly "repo.pr.submit": { readonly input: T.SubmitBranch; readonly result: T.BranchPublication };
  readonly "github.get": { readonly input: undefined; readonly result: T.GitHubStatus };
  readonly "github.refresh": { readonly input: undefined; readonly result: T.GitHubStatus };
  readonly "repo.list": { readonly input: undefined; readonly result: T.RepoSummary[] };
  readonly "repo.validate": { readonly input: T.NewRepo; readonly result: T.Validation };
  readonly "repo.create": { readonly input: T.NewRepo; readonly result: T.RepoSummary };
  readonly "repo.mount": { readonly input: T.MountRepo; readonly result: T.RepoSummary };
  readonly "repo.unmount": { readonly input: T.RepoUnmountInput; readonly result: undefined };
  readonly "repo.language.list": { readonly input: T.RepoLanguageListInput; readonly result: T.RepoLanguages };
  readonly "repo.template.list": { readonly input: T.RepoTemplateListInput; readonly result: T.RepoTemplates };
  readonly "repo.activity.get": { readonly input: T.RepoActivityGetInput; readonly result: T.RepoActivity };
  readonly "session.stop": { readonly input: T.SessionStopInput; readonly result: undefined };
  readonly "session.list": { readonly input: T.SessionListInput; readonly result: T.Session[] };
  readonly "session.get": { readonly input: T.SessionGetInput; readonly result: T.Session };
  readonly "session.event.list": { readonly input: T.SessionEventListInput; readonly result: T.SessionEventPage };
  readonly "session.openWorkspace": { readonly input: T.SessionOpenWorkspaceInput; readonly result: T.SessionWorkspace };
  readonly "session.closeWorkspace": { readonly input: T.SessionCloseWorkspaceInput; readonly result: undefined };
  readonly "session.send": { readonly input: T.SessionSendInput; readonly result: T.Session };
  readonly "session.respondPermission": { readonly input: T.SessionRespondPermissionInput; readonly result: undefined };
  readonly "session.respondInteraction": { readonly input: T.SessionRespondInteractionInput; readonly result: undefined };
  readonly "session.setConfig": { readonly input: T.SessionSetConfigInput; readonly result: T.SessionWorkspace };
  readonly "session.childTranscript": { readonly input: T.SessionChildTranscriptInput; readonly result: T.SessionChildTranscript };
  readonly "session.compact": { readonly input: T.SessionCompactInput; readonly result: T.SessionCompactResult };
  readonly "session.runCode": { readonly input: T.SessionRunCodeInput; readonly result: T.SessionRunCodeResult };
  readonly "session.eval.create": { readonly input: T.SessionEvalRequest; readonly result: T.SessionEval };
  readonly "session.approval.list": { readonly input: T.SessionApprovalListInput; readonly result: T.SessionApproval[] };
  readonly "session.approval.resolve": { readonly input: T.SessionApprovalResolveInput; readonly result: undefined };
  readonly "issue.conversation.get": { readonly input: T.IssueConversationGetInput; readonly result: string | null };
  readonly "issue.github.list": { readonly input: T.IssueGithubListInput; readonly result: T.GitHubRef[] };
  readonly "issue.comment.list": { readonly input: T.IssueCommentListInput; readonly result: T.IssueComment[] };
  readonly "issue.comment.create": { readonly input: T.IssueCommentCreateInput; readonly result: T.Applied };
  readonly "issue.comment.delete": { readonly input: T.IssueCommentDeleteInput; readonly result: undefined };
  readonly "issue.diff.get": { readonly input: T.IssueDiffGetInput; readonly result: T.Changes };
  readonly "issue.history.list": { readonly input: undefined; readonly result: T.IssueHistory[] };
  readonly "issue.list": { readonly input: T.IssueFilter; readonly result: T.Issue[] };
  readonly "issue.review": { readonly input: T.IssueReviewInput; readonly result: T.Issue };
  readonly "issue.split": { readonly input: T.IssueSplitInput; readonly result: string };
  readonly "issue.get": { readonly input: T.IssueGetInput; readonly result: T.Issue };
  readonly "issue.run.list": { readonly input: T.IssueRunListInput; readonly result: T.Run[] };
  readonly "issue.timeline.get": { readonly input: T.IssueTimelineGetInput; readonly result: T.IssueTimeline };
  readonly "issue.create": { readonly input: T.IssueRequest; readonly result: T.AppliedIssue };
  readonly "issue.update": { readonly input: T.IssueUpdateInput; readonly result: T.AppliedIssue };
  readonly "issue.evidence.attach": { readonly input: T.IssueEvidenceInput; readonly result: T.ComparePair[] };
  readonly "issue.delete": { readonly input: T.IssueDeleteInput; readonly result: undefined };
  readonly "issue.previewDelete": { readonly input: T.IssueDeleteInput; readonly result: T.Preview };
  readonly "issue.status.update": { readonly input: T.IssueStatusUpdateInput; readonly result: T.AppliedIssue };
  readonly "issue.status.previewUpdate": { readonly input: T.IssueStatusUpdateInput; readonly result: T.Preview };
  readonly "issue.refine": { readonly input: T.IssueRefineInput; readonly result: T.Issue };
  readonly "issue.retro.get": { readonly input: T.IssueRetroGetInput; readonly result: T.IssueRetroReport };
  readonly "issue.digest.get": { readonly input: T.IssueDigestGetInput; readonly result: T.MorningDigest };
  readonly "issue.triage.list": { readonly input: undefined; readonly result: T.BacklogTriageSuggestion[] };
  readonly "issue.triage.suggest": { readonly input: T.BacklogTriageSuggestInput; readonly result: T.BacklogTriageSuggestion };
  readonly "issue.triage.confirm": { readonly input: T.BacklogTriageConfirmInput; readonly result: T.AppliedIssue };
  readonly "issue.triage.dismiss": { readonly input: T.BacklogTriageDismissInput; readonly result: undefined };
  readonly "cron.create": { readonly input: T.CronRequest; readonly result: T.Cron };
  readonly "cron.list": { readonly input: undefined; readonly result: T.Cron[] };
  readonly "cron.update": { readonly input: T.CronUpdateInput; readonly result: undefined };
  readonly "cron.delete": { readonly input: T.CronDeleteInput; readonly result: undefined };
  readonly "cron.previewDelete": { readonly input: T.CronDeleteInput; readonly result: T.Preview };
  readonly "channel.message.send": { readonly input: T.SayRequest; readonly result: undefined };
  readonly "channel.create": { readonly input: T.ChannelRequest; readonly result: string };
  readonly "channel.update": { readonly input: T.ChannelUpdateInput; readonly result: undefined };
  readonly "channel.message.list": { readonly input: T.ChannelMessageListInput; readonly result: T.ChatMessage[] };
  readonly "channel.markRead": { readonly input: T.ChannelMarkReadInput; readonly result: undefined };
  readonly "channel.message.update": { readonly input: T.MessageEdit; readonly result: T.ChatMessage };
  readonly "channel.message.delete": { readonly input: T.ChannelMessageDeleteInput; readonly result: undefined };
  readonly "channel.message.previewDelete": { readonly input: T.ChannelMessageDeleteInput; readonly result: T.Preview };
  readonly "channel.message.search": { readonly input: T.MessageSearch; readonly result: T.MessageHit[] };
  readonly "channel.reaction.set": { readonly input: T.ReactionSet; readonly result: T.ChatMessage };
  readonly "channel.pin.set": { readonly input: T.ChannelPinSetInput; readonly result: T.ChatMessage };
  readonly "channel.pin.list": { readonly input: T.ChannelPinListInput; readonly result: T.ChatMessage[] };
  readonly "channel.thread.create": { readonly input: T.ChannelThreadCreateInput; readonly result: string };
  readonly "channel.archive.set": { readonly input: T.OnSet; readonly result: undefined };
  readonly "channel.delete": { readonly input: T.ChannelPinListInput; readonly result: undefined };
  readonly "channel.previewDelete": { readonly input: T.ChannelPinListInput; readonly result: T.Preview };
  readonly "channel.direct.create": { readonly input: T.ChannelDirectCreateInput; readonly result: string };
  readonly "channel.notify.set": { readonly input: T.NotifyRequest; readonly result: undefined };
  readonly "channel.markUnread": { readonly input: T.ChannelMarkUnreadInput; readonly result: undefined };
  readonly "channel.list": { readonly input: undefined; readonly result: T.Channel[] };
  readonly "channel.unread.list": { readonly input: undefined; readonly result: T.ChannelUnread[] };
  readonly "connector.login": { readonly input: T.ConnectorLoginInput; readonly result: T.ConnectorStatus };
  readonly "connector.verify": { readonly input: T.ConnectorVerifyInput; readonly result: T.ConnectorStatus };
  readonly "connector.logout": { readonly input: T.ConnectorLogoutInput; readonly result: T.ConnectorStatus };
  readonly "connector.channel.set": { readonly input: T.ConnectorChannelSetInput; readonly result: T.ConnectorStatus };
  readonly "media.dialogue.create": { readonly input: T.MediaSpeakersRequest; readonly result: T.MediaAudioJob };
  readonly "media.voiceDesign.create": { readonly input: T.MediaVoiceDesignRequest; readonly result: T.MediaAudioJob };
  readonly "media.clone.create": { readonly input: T.MediaCloneRequest; readonly result: T.MediaAudioJob };
  readonly "media.transcription.create": { readonly input: T.MediaTranscriptionRequest; readonly result: T.MediaAudioJob };
  readonly "media.audio.resume": { readonly input: T.MediaJobRequest; readonly result: T.MediaAudioJob };
  readonly "media.audio.previewCleanup": { readonly input: T.MediaJobRequest; readonly result: T.Preview };
  readonly "media.audio.cleanup": { readonly input: T.MediaJobRequest; readonly result: T.MediaAudioJob };
  readonly "media.input.create": { readonly input: T.MediaInputRequest; readonly result: T.MediaInput };
  readonly "media.input.adopt": { readonly input: T.MediaInputAdoptInput; readonly result: T.MediaInput };
  readonly "media.input.list": { readonly input: undefined; readonly result: T.MediaInput[] };
  readonly "media.input.delete": { readonly input: T.MediaJobRequest; readonly result: undefined };
  readonly "media.input.previewDelete": { readonly input: T.MediaJobRequest; readonly result: T.Preview };
  readonly "media.image.create": { readonly input: T.MediaImageRequest; readonly result: T.MediaImageJob };
  readonly "media.understanding.create": { readonly input: T.MediaUnderstandingRequest; readonly result: T.MediaUnderstandingJob };
  readonly "media.understanding.authorize": { readonly input: T.MediaUnderstandingAuthorizationRequest; readonly result: T.MediaUnderstandingJob };
  readonly "media.understanding.start": { readonly input: T.MediaJobRequest; readonly result: T.MediaUnderstandingJob };
  readonly "media.speech.create": { readonly input: T.MediaSpeechRequest; readonly result: T.MediaSpeechJob };
  readonly "media.speech.resume": { readonly input: T.MediaJobRequest; readonly result: T.MediaSpeechJob };
  readonly "media.understanding.cleanup": { readonly input: T.MediaJobRequest; readonly result: T.MediaUnderstandingJob };
  readonly "media.job.get": { readonly input: T.MediaJobRequest; readonly result: T.MediaJob };
  readonly "media.job.cancel": { readonly input: T.MediaJobRequest; readonly result: T.MediaJob };
  readonly "media.job.previewRelease": { readonly input: T.MediaJobRequest; readonly result: T.Preview };
  readonly "media.job.release": { readonly input: T.MediaJobRequest; readonly result: T.MediaJob };
  readonly "media.job.download": { readonly input: T.MediaJobRequest; readonly result: T.MediaJob };
  readonly "media.job.list": { readonly input: undefined; readonly result: T.MediaJob[] };
  readonly "library.item.list": { readonly input: T.LibraryListRequest; readonly result: T.LibraryItems };
  readonly "library.item.add": { readonly input: T.LibraryAddRequest; readonly result: T.LibraryItem };
  readonly "library.item.delete": { readonly input: T.LibraryItemDeleteInput; readonly result: undefined };
  readonly "library.item.previewDelete": { readonly input: T.LibraryItemDeleteInput; readonly result: T.Preview };
  readonly "voice.moss.verify": { readonly input: undefined; readonly result: T.Validation };
  readonly "note.list": { readonly input: T.NoteListRequest; readonly result: T.Note[] };
  readonly "note.get": { readonly input: T.NoteGetInput; readonly result: T.Note };
  readonly "note.content.get": { readonly input: T.NoteReadRequest; readonly result: T.NoteContent };
  readonly "note.create": { readonly input: T.NoteRequest; readonly result: T.Note };
  readonly "note.version.create": { readonly input: T.NoteVersionRequest; readonly result: T.Note };
  readonly "note.update": { readonly input: T.NoteUpdateRequest; readonly result: T.Note };
  readonly "note.delete": { readonly input: T.NoteDeleteInput; readonly result: undefined };
  readonly "note.previewDelete": { readonly input: T.NoteDeleteInput; readonly result: T.Preview };
  readonly "note.tree.move": { readonly input: T.NoteTreeMoveRequest; readonly result: T.Note };
  readonly "note.link.list": { readonly input: T.EntityLinkListRequest; readonly result: T.EntityLinkListResult };
  readonly "entity.link.list": { readonly input: T.EntityLinkListRequest; readonly result: T.EntityLinkListResult };
  readonly "entity.link.upsert": { readonly input: T.EntityLinkUpsertRequest; readonly result: T.EntityLink };
  readonly "entity.link.delete": { readonly input: T.EntityLinkDeleteRequest; readonly result: undefined };
  readonly "note.doc.view": { readonly input: T.NoteDocViewRequest; readonly result: T.DocView };
  readonly "note.doc.appendBlock": { readonly input: T.NoteDocAppendBlockRequest; readonly result: T.DocView };
  readonly "note.doc.applyOps": { readonly input: T.NoteDocApplyOpsRequest; readonly result: T.DocView };
  readonly "note.canvas.allocateFrame": { readonly input: T.NoteCanvasAllocateFrameRequest; readonly result: T.NoteCanvasFrameResult };
  readonly "note.canvas.drawFlowchart": { readonly input: T.NoteCanvasDrawFlowchartRequest; readonly result: T.NoteCanvasMutationResult };
  readonly "note.canvas.addSticky": { readonly input: T.NoteCanvasAddStickyRequest; readonly result: T.NoteCanvasMutationResult };
  readonly "note.canvas.pinImage": { readonly input: T.NoteCanvasPinImageRequest; readonly result: T.NoteCanvasMutationResult };
  readonly "note.canvas.applyTemplate": { readonly input: T.NoteCanvasApplyTemplateRequest; readonly result: T.NoteCanvasApplyTemplateResult };
  readonly "note.canvas.meetingWrapUp": { readonly input: T.NoteCanvasMeetingWrapUpRequest; readonly result: T.NoteCanvasMeetingWrapUpResult };
  readonly "note.canvas.patch": { readonly input: T.NoteCanvasPatchRequest; readonly result: T.NoteCanvasMutationResult };
  readonly "note.base.view": { readonly input: T.BaseViewRequest; readonly result: T.BaseViewSnapshot };
  readonly "note.base.upsertRow": { readonly input: T.BaseUpsertRowRequest; readonly result: T.BaseViewSnapshot };
  readonly "note.base.create": { readonly input: T.BaseCreateRequest; readonly result: T.BaseCreateResult };
  readonly "note.base.mutateColumn": { readonly input: T.BaseColumnMutateRequest; readonly result: T.BaseViewSnapshot };
  readonly "note.base.mutateView": { readonly input: T.BaseViewMutateRequest; readonly result: T.BaseViewSnapshot };
  readonly "note.base.mutateRow": { readonly input: T.BaseRowMutateRequest; readonly result: T.BaseViewSnapshot };
  readonly "note.base.runAgentColumn": { readonly input: T.BaseRunAgentColumnRequest; readonly result: T.BaseRunAgentColumnResult };
  readonly "note.annotation.upsert": { readonly input: T.NoteAnnotationUpsertRequest; readonly result: T.NoteAnnotationMutationResult };
  readonly "note.annotation.delete": { readonly input: T.NoteAnnotationDeleteRequest; readonly result: T.NoteAnnotationMutationResult };
  readonly "note.base.syncReview": { readonly input: T.NoteReviewSyncRequest; readonly result: T.NoteReviewSyncResult };
  readonly "note.type.list": { readonly input: undefined; readonly result: T.NoteTypeInfo[] };
  readonly "note.type.read": { readonly input: T.NoteTypeReadRequest; readonly result: T.NoteTypeGuide };
  readonly "note.file.list": { readonly input: T.NoteFileListRequest; readonly result: T.NoteFileListResult };
  readonly "note.file.get": { readonly input: T.NoteFileGetRequest; readonly result: T.NoteFileContent };
  readonly "note.file.write": { readonly input: T.NoteFileWriteRequest; readonly result: T.NoteFileWriteResult };
  readonly "note.file.delete": { readonly input: T.NoteFileDeleteRequest; readonly result: T.NoteFileDeleteResult };
  readonly "note.suggestion.list": { readonly input: T.NoteSuggestionListInput; readonly result: T.Suggestion[] };
  readonly "note.suggestion.create": { readonly input: T.NoteSuggestionCreateInput; readonly result: T.Suggestion };
  readonly "note.suggestion.accept": { readonly input: T.NoteSuggestionAcceptInput; readonly result: T.Suggestion };
  readonly "note.suggestion.reject": { readonly input: T.NoteSuggestionAcceptInput; readonly result: T.Suggestion };
  readonly "note.presence.update": { readonly input: T.NotePresenceUpdateRequest; readonly result: undefined };
  readonly "note.history.list": { readonly input: T.NoteHistoryListRequest; readonly result: T.NoteHistoryEntry[] };
  readonly "note.history.preview": { readonly input: T.NoteHistoryPreviewRequest; readonly result: T.NoteHistoryPreviewResult };
  readonly "note.history.restore": { readonly input: T.NoteHistoryRestoreRequest; readonly result: T.Note };
  readonly "note.history.fork": { readonly input: T.NoteHistoryForkRequest; readonly result: T.Note };
  readonly "note.history.undoOrigin": { readonly input: T.NoteHistoryUndoOriginRequest; readonly result: T.Note };
  readonly "note.history.compact": { readonly input: T.NoteHistoryCompactRequest; readonly result: T.Note };
  readonly "note.collab.export": { readonly input: T.NoteCollabExportRequest; readonly result: T.NoteCollabExportResult };
  readonly "note.collab.import": { readonly input: T.NoteCollabImportRequest; readonly result: T.NoteCollabImportResult };
  readonly "note.cover.set": { readonly input: T.NoteCoverSetRequest; readonly result: T.NoteCover | null };
  readonly "note.asset.import": { readonly input: T.NoteAssetImportRequest; readonly result: T.NoteAssetImportResult };
  readonly "note.export.html": { readonly input: T.NoteExportHtmlRequest; readonly result: T.NoteExportHtmlResult };
  readonly "note.embed.unfurl": { readonly input: T.NoteEmbedUnfurlRequest; readonly result: T.EmbedMeta };
  readonly "provider.get": { readonly input: undefined; readonly result: T.ProviderStatus };
  readonly "provider.update": { readonly input: T.ProviderUpdate; readonly result: T.ProviderStatus };
  readonly "provider.verify": { readonly input: T.ProviderVerifyRequest; readonly result: T.ProviderStatus };
  readonly "provider.voice.list": { readonly input: T.ProviderVoiceRequest; readonly result: T.ProviderVoiceListing };
  readonly "setting.get": { readonly input: undefined; readonly result: T.SettingsStatus };
  readonly "setting.validate": { readonly input: T.SettingsUpdate; readonly result: T.Validation };
  readonly "setting.update": { readonly input: T.SettingsUpdate; readonly result: T.SettingsStatus };
  readonly "attachment.create": { readonly input: T.AttachmentUpload; readonly result: T.Attachment };
  readonly "attachment.importPath": { readonly input: T.AttachmentImportPathInput; readonly result: T.Attachment };
  readonly "server.health.get": { readonly input: undefined; readonly result: T.Health };
  readonly "debug.snapshot": { readonly input: undefined; readonly result: T.DebugSnapshot };
  readonly "debug.timeline.list": { readonly input: T.DebugTimelineQuery; readonly result: T.DebugTimelinePage };
  readonly "debug.timeline.clear": { readonly input: undefined; readonly result: undefined };
  readonly "debug.trajectory.list": { readonly input: undefined; readonly result: T.DebugTrajectorySummary[] };
  readonly "debug.trajectory.get": { readonly input: T.DebugTrajectoryGetRequest; readonly result: T.DebugTrajectoryDetail };
  readonly "debug.trajectory.export": { readonly input: T.DebugTrajectoryExportRequest; readonly result: T.DebugTrajectoryExportResult };
  readonly "debug.override.set": { readonly input: T.DebugOverrideConfig; readonly result: T.DebugOverrideConfig };
  readonly "debug.bundle.export": { readonly input: undefined; readonly result: T.DebugBundleResult };
  readonly "remote.status": { readonly input: undefined; readonly result: T.RemoteStatus };
  readonly "remote.enable": { readonly input: T.RemoteEnableRequest; readonly result: T.RemoteStatus };
  readonly "remote.disable": { readonly input: undefined; readonly result: T.RemoteStatus };
  readonly "remote.pair.create": { readonly input: undefined; readonly result: T.RemotePairCode };
  readonly "remote.pair.exchange": { readonly input: T.RemotePairExchangeRequest; readonly result: T.RemotePairExchangeResult };
  readonly "remote.device.revoke": { readonly input: T.RemoteDeviceRevokeRequest; readonly result: undefined };
  readonly "remote.device.rotate": { readonly input: undefined; readonly result: T.RemoteDeviceRotateResult };
  readonly "remote.media.sign": { readonly input: T.RemoteMediaSignRequest; readonly result: T.RemoteMediaSignResult };
  readonly "remote.whoami": { readonly input: undefined; readonly result: T.RemoteWhoami };
  readonly "machine.list": { readonly input: undefined; readonly result: T.MachineInfo[] };
  readonly "game.shop.list": { readonly input: undefined; readonly result: T.FarmShopView };
  readonly "game.shop.buy": { readonly input: T.ShopPurchaseRequest; readonly result: T.FarmShopView };
  readonly "media.input.file": { readonly input: T.MediaInputFileInput; readonly result: T.AttachmentFile };
  readonly "media.input.uploadFile": { readonly input: T.MediaInputUploadFileInput; readonly result: T.MediaInput };
  readonly "attachment.file": { readonly input: T.AttachmentFileInput; readonly result: T.AttachmentFile };
  readonly "host.info": { readonly input: undefined; readonly result: T.HostInfo };
  readonly "host.updateState": { readonly input: undefined; readonly result: T.UpdateState };
  readonly "host.updateCheck": { readonly input: undefined; readonly result: T.UpdateState };
  readonly "host.updateInstall": { readonly input: undefined; readonly result: undefined };
  readonly "host.cliState": { readonly input: undefined; readonly result: T.HostCommandLineState };
  readonly "host.cliInstall": { readonly input: undefined; readonly result: T.HostCommandLineState };
  readonly "host.cliRemove": { readonly input: undefined; readonly result: T.HostCommandLineState };
  readonly "host.cliReplace": { readonly input: undefined; readonly result: T.HostCommandLineState };
  readonly "host.font": { readonly input: T.HostFontPayload; readonly result: T.HostFontSettings };
  readonly "host.notify": { readonly input: T.HostNotifyPayload; readonly result: undefined };
  readonly "host.tray": { readonly input: T.HostTrayPayload; readonly result: undefined };
  readonly "host.locale": { readonly input: T.Locale; readonly result: undefined };
  readonly "host.reveal": { readonly input: string; readonly result: undefined };
  readonly "host.theme": { readonly input: T.HostThemeChoice; readonly result: undefined };
  readonly "host.motion": { readonly input: T.HostMotionChoice; readonly result: undefined };
  readonly "host.island": { readonly input: T.HostIslandPayload; readonly result: T.HostIslandSettings };
  readonly "host.openTerminal": { readonly input: T.HostOpenTerminalPayload; readonly result: T.HostOpenedTerminal };
  readonly "host.openUrl": { readonly input: T.HostOpenUrlPayload; readonly result: undefined };
  readonly "host.openFile": { readonly input: T.HostOpenFilePayload; readonly result: undefined };
  readonly "host.pickFile": { readonly input: undefined; readonly result: T.HostLocalFile | null };
  readonly "host.pickFolder": { readonly input: undefined; readonly result: T.HostLocalFolder | null };
  readonly "host.saveFile": { readonly input: T.HostSaveFilePayload; readonly result: T.HostSavedFile };
  readonly "host.speechState": { readonly input: T.HostIdPayload; readonly result: T.HostSpeechAudioState };
  readonly "host.speechStart": { readonly input: T.HostIdPayload; readonly result: T.HostSpeechAudioState };
  readonly "host.speechStop": { readonly input: T.HostIdPayload; readonly result: T.HostSpeechAudioState };
  readonly "host.asrState": { readonly input: T.HostIdPayload; readonly result: T.HostAsrState };
  readonly "host.asrStart": { readonly input: T.HostIdPayload; readonly result: T.HostAsrState };
  readonly "host.asrStop": { readonly input: T.HostIdPayload; readonly result: T.HostAsrState };
  readonly "host.voiceState": { readonly input: T.HostIdPayload; readonly result: T.HostLiveVoiceState };
  readonly "host.voiceStart": { readonly input: T.HostIdPayload; readonly result: T.HostLiveVoiceState };
  readonly "host.voiceStop": { readonly input: T.HostIdPayload; readonly result: T.HostLiveVoiceState };
  readonly "host.voiceMute": { readonly input: T.HostVoiceMutePayload; readonly result: T.HostLiveVoiceState };
  readonly "host.voiceSay": { readonly input: T.HostVoiceSayPayload; readonly result: T.HostLiveVoiceState };
  readonly "host.playAudio": { readonly input: T.HostPlayAudioPayload; readonly result: undefined };
  readonly "host.playSound": { readonly input: T.HostPlaySoundPayload; readonly result: undefined };
  readonly "host.stopAudio": { readonly input: undefined; readonly result: undefined };
  readonly "host.readFile": { readonly input: T.HostReadFilePayload; readonly result: T.HostFileBytes };
  readonly "host.assetsDir": { readonly input: undefined; readonly result: T.HostAssetsDir };
  readonly "host.sha256": { readonly input: T.HostSha256Payload; readonly result: T.HostHex };
  readonly "host.randomBytes": { readonly input: T.HostRandomBytesPayload; readonly result: T.HostHex };
  readonly "host.qr": { readonly input: T.HostQrPayload; readonly result: T.QrMatrix };
  readonly "host.appletList": { readonly input: undefined; readonly result: T.NoteAppletInfo[] };
  readonly "host.appletInstall": { readonly input: T.HostAppletInstallPayload; readonly result: T.NoteAppletInfo };
  readonly "host.appletUninstall": { readonly input: T.HostAppletIdPayload; readonly result: T.AppletRemoveResult };
  readonly "host.appletOpen": { readonly input: T.HostAppletIdPayload; readonly result: T.AppletOpenResult };
  readonly "host.captureWebView": { readonly input: T.HostCaptureWebViewPayload; readonly result: T.HostCapturedImage | null };
  readonly "host.vdpDiscover": { readonly input: T.HostVdpDiscoverPayload; readonly result: T.VdpEndpointInfo[] };
  readonly "host.vdpCall": { readonly input: T.HostVdpCallPayload; readonly result: T.VdpCallResult };
  readonly "host.connectionState": { readonly input: undefined; readonly result: T.DesktopConnectionSnapshot };
  readonly "host.connectionSave": { readonly input: T.ConnectionSaveRequest; readonly result: T.DesktopConnectionSnapshot };
  readonly "host.connectionReset": { readonly input: undefined; readonly result: T.DesktopConnectionSnapshot };
  readonly "host.codeCommitFiles": { readonly input: T.HostCodeCommitFilesPayload; readonly result: T.HostGitFileRow[] };
  readonly "host.codeSearchFiles": { readonly input: T.HostCodeSearchFilesPayload; readonly result: T.HostPaletteFileMatch[] };
  readonly "host.videoDefaultRoot": { readonly input: undefined; readonly result: T.HostVideoDefaultRoot };
  readonly "host.videoScan": { readonly input: T.HostVideoScanPayload; readonly result: T.HostVideoProject };
  readonly "host.videoInit": { readonly input: T.HostVideoInitPayload; readonly result: T.HostVideoProject };
  readonly "host.videoReadFile": { readonly input: T.HostVideoReadFilePayload; readonly result: T.HostVideoFileContent };
  readonly "host.videoWriteFile": { readonly input: T.HostVideoWriteFilePayload; readonly result: T.HostVideoWriteResult };
  readonly "host.videoExportFrame": { readonly input: T.HostVideoExportFramePayload; readonly result: T.HostVideoExportResult };
  readonly "host.videoExportMp4": { readonly input: T.HostVideoExportMp4Payload; readonly result: T.HostVideoExportResult };
}

export const endpoints: readonly Endpoint[] = [
  { op: "agent.list", about: [], input: undefined, result: z.array(S.Agent), can: ["user", "remote"] },
  { op: "agent.validate", about: [], input: S.AgentValidateRequest, result: z.array(S.AgentValidation), can: ["user", "remote"] },
  { op: "agent.create", about: [], input: S.Agent, result: S.Agent, can: ["user"] },
  { op: "agent.update", about: ["id"], input: S.Agent, result: S.Agent, can: ["user"] },
  { op: "agent.register", about: ["id"], input: S.AgentRegisterInput, result: S.Agent, can: ["user", "remote"] },
  { op: "agent.delete", about: ["id"], input: S.AgentDeleteInput, result: undefined, can: ["user"], dryRun: "agent.previewDelete" },
  { op: "agent.previewDelete", about: ["id"], input: S.AgentDeleteInput, result: S.Preview, can: ["user"] },
  { op: "agent.template.list", about: [], input: undefined, result: z.array(S.AgentTemplate), can: ["user", "remote"] },
  { op: "agent.template.install", about: ["id"], input: S.AgentTemplateInstallInput, result: S.Agent, can: ["user"] },
  { op: "agent.template.update", about: ["agent"], input: S.AgentTemplateUpdateInput, result: S.Agent, can: ["user"] },
  { op: "agent.template.add", about: ["path"], input: S.AgentTemplateAddInput, result: S.AgentTemplate, can: ["user"] },
  { op: "agent.template.delete", about: ["id"], input: S.AgentDeleteInput, result: undefined, can: ["user"] },
  { op: "skill.list", about: [], input: undefined, result: z.array(S.Skill), can: ["user", "remote"] },
  { op: "skill.create", about: [], input: S.Skill, result: S.Skill, can: ["user"] },
  { op: "skill.update", about: ["id"], input: S.Skill, result: S.Skill, can: ["user"] },
  { op: "skill.delete", about: ["id"], input: S.SkillDeleteInput, result: undefined, can: ["user"] },
  { op: "runtime.list", about: [], input: undefined, result: z.array(S.RuntimeInfo), can: ["user", "remote"] },
  { op: "runtime.refresh", about: ["id"], input: S.RuntimeRefreshInput, result: S.RuntimeInfo, can: ["user", "remote"] },
  { op: "runtime.setting.update", about: ["id"], input: S.RuntimeSettingUpdateInput, result: S.RuntimeInfo, can: ["user"] },
  { op: "runtime.mcp.list", about: [], input: S.McpListInput, result: S.McpListResult, can: ["user", "remote"] },
  { op: "runtime.mcp.install", about: ["host"], input: S.McpInstallInput, result: S.McpHostInfo, can: ["user"] },
  { op: "runtime.mcp.uninstall", about: ["host"], input: S.McpUninstallInput, result: S.McpHostInfo, can: ["user"] },
  { op: "runtime.mcpServer.list", about: ["host"], input: S.McpServerListInput, result: S.McpServerListResult, can: ["user", "remote"] },
  { op: "runtime.mcpServer.save", about: ["host"], input: S.McpServerSaveInput, result: S.McpServerListResult, can: ["user"] },
  { op: "runtime.mcpServer.toggle", about: ["host"], input: S.McpServerToggleInput, result: S.McpServerListResult, can: ["user"] },
  { op: "runtime.mcpServer.remove", about: ["host"], input: S.McpServerRemoveInput, result: S.McpServerListResult, can: ["user"] },
  { op: "memory.list", about: ["agent"], input: S.MemoryListInput, result: S.MemoryList, can: ["user", "remote"] },
  { op: "memory.recall", about: ["agent"], input: S.MemoryRecallInput, result: S.RecallPreview, can: ["user", "remote"] },
  { op: "memory.create", about: ["agent"], input: S.MemoryCreateInput, result: S.Memory, can: ["user", "remote", "orchestrator", "session"] },
  { op: "memory.search", about: [], input: S.MemorySearchInput, result: S.MemorySearch, can: ["user", "remote", "orchestrator", "session"] },
  { op: "memory.delete", about: ["agent", "memory"], input: S.MemoryDeleteInput, result: undefined, can: ["user", "remote"], dryRun: "memory.previewDelete" },
  { op: "memory.previewDelete", about: ["agent", "memory"], input: S.MemoryDeleteInput, result: S.Preview, can: ["user", "remote"] },
  { op: "repo.pr.submit", about: [], input: S.SubmitBranch, result: S.BranchPublication, can: ["user"] },
  { op: "github.get", about: [], input: undefined, result: S.GitHubStatus, can: ["user", "remote"] },
  { op: "github.refresh", about: [], input: undefined, result: S.GitHubStatus, can: ["user", "remote"] },
  { op: "repo.list", about: [], input: undefined, result: z.array(S.RepoSummary), can: ["user", "remote", "orchestrator"] },
  { op: "repo.validate", about: [], input: S.NewRepo, result: S.Validation, can: ["user", "remote"] },
  { op: "repo.create", about: [], input: S.NewRepo, result: S.RepoSummary, can: ["user", "remote"] },
  { op: "repo.mount", about: [], input: S.MountRepo, result: S.RepoSummary, can: ["user", "remote"] },
  { op: "repo.unmount", about: ["id"], input: S.RepoUnmountInput, result: undefined, can: ["user", "remote"] },
  { op: "repo.language.list", about: ["id"], input: S.RepoLanguageListInput, result: S.RepoLanguages, can: ["user", "remote"] },
  { op: "repo.template.list", about: ["id"], input: S.RepoTemplateListInput, result: S.RepoTemplates, can: ["user", "remote"] },
  { op: "repo.activity.get", about: ["id"], input: S.RepoActivityGetInput, result: S.RepoActivity, can: ["user", "remote"] },
  { op: "session.stop", about: ["id"], input: S.SessionStopInput, result: undefined, can: ["user", "remote", "orchestrator"] },
  { op: "session.list", about: [], input: S.SessionListInput, result: z.array(S.Session), can: ["user", "remote", "orchestrator", "session"] },
  { op: "session.get", about: ["id"], input: S.SessionGetInput, result: S.Session, can: ["user", "remote"] },
  { op: "session.event.list", about: ["id"], input: S.SessionEventListInput, result: S.SessionEventPage, can: ["user", "remote"] },
  { op: "session.openWorkspace", about: [], input: S.SessionOpenWorkspaceInput, result: S.SessionWorkspace, can: ["user", "remote"] },
  { op: "session.closeWorkspace", about: ["id"], input: S.SessionCloseWorkspaceInput, result: undefined, can: ["user", "remote"] },
  { op: "session.send", about: ["id"], input: S.SessionSendInput, result: S.Session, can: ["user", "remote"] },
  { op: "session.respondPermission", about: ["id"], input: S.SessionRespondPermissionInput, result: undefined, can: ["user", "remote"] },
  { op: "session.respondInteraction", about: ["id"], input: S.SessionRespondInteractionInput, result: undefined, can: ["user", "remote"] },
  { op: "session.setConfig", about: ["id"], input: S.SessionSetConfigInput, result: S.SessionWorkspace, can: ["user", "remote"] },
  { op: "session.childTranscript", about: ["id"], input: S.SessionChildTranscriptInput, result: S.SessionChildTranscript, can: ["user", "remote"] },
  { op: "session.compact", about: ["id"], input: S.SessionCompactInput, result: S.SessionCompactResult, can: ["user", "remote"] },
  { op: "session.runCode", about: ["id"], input: S.SessionRunCodeInput, result: S.SessionRunCodeResult, can: ["user", "remote"] },
  { op: "session.eval.create", about: [], input: S.SessionEvalRequest, result: S.SessionEval, can: ["user", "remote"] },
  { op: "session.approval.list", about: ["id"], input: S.SessionApprovalListInput, result: z.array(S.SessionApproval), can: ["user"] },
  { op: "session.approval.resolve", about: ["id", "taskId", "toolCallId"], input: S.SessionApprovalResolveInput, result: undefined, can: ["user"] },
  { op: "issue.conversation.get", about: ["id"], input: S.IssueConversationGetInput, result: z.string().nullable(), can: ["user", "remote"] },
  { op: "issue.github.list", about: ["id"], input: S.IssueGithubListInput, result: z.array(S.GitHubRef), can: ["user", "remote"] },
  { op: "issue.comment.list", about: ["id"], input: S.IssueCommentListInput, result: z.array(S.IssueComment), can: ["user", "remote", "orchestrator", "session"] },
  { op: "issue.comment.create", about: ["id"], input: S.IssueCommentCreateInput, result: S.Applied, can: ["user", "remote", "orchestrator"] },
  { op: "issue.comment.delete", about: ["id"], input: S.IssueCommentDeleteInput, result: undefined, can: ["user", "remote", "orchestrator"] },
  { op: "issue.diff.get", about: ["id"], input: S.IssueDiffGetInput, result: S.Changes, can: ["user", "remote", "orchestrator"] },
  { op: "issue.history.list", about: [], input: undefined, result: z.array(S.IssueHistory), can: ["user", "remote"] },
  { op: "issue.list", about: [], input: S.IssueFilter, result: z.array(S.Issue), can: ["user", "remote", "orchestrator"] },
  { op: "issue.review", about: ["id"], input: S.IssueReviewInput, result: S.Issue, can: ["user", "remote", "orchestrator"] },
  { op: "issue.split", about: ["id"], input: S.IssueSplitInput, result: z.string(), can: ["user", "remote", "session"] },
  { op: "issue.get", about: ["id"], input: S.IssueGetInput, result: S.Issue, can: ["user", "remote", "orchestrator"] },
  { op: "issue.run.list", about: ["id"], input: S.IssueRunListInput, result: z.array(S.Run), can: ["user", "remote"] },
  { op: "issue.timeline.get", about: ["id"], input: S.IssueTimelineGetInput, result: S.IssueTimeline, can: ["user", "remote"] },
  { op: "issue.create", about: [], input: S.IssueRequest, result: S.AppliedIssue, can: ["user", "remote", "orchestrator"] },
  { op: "issue.update", about: ["id"], input: S.IssueUpdateInput, result: S.AppliedIssue, can: ["user", "remote", "orchestrator"] },
  { op: "issue.evidence.attach", about: ["id"], input: S.IssueEvidenceInput, result: z.array(S.ComparePair), can: ["user", "remote", "orchestrator", "session"] },
  { op: "issue.delete", about: ["id"], input: S.IssueDeleteInput, result: undefined, can: ["user", "remote"], dryRun: "issue.previewDelete" },
  { op: "issue.previewDelete", about: ["id"], input: S.IssueDeleteInput, result: S.Preview, can: ["user", "remote"] },
  { op: "issue.status.update", about: ["id"], input: S.IssueStatusUpdateInput, result: S.AppliedIssue, can: ["user", "remote", "orchestrator"], dryRun: "issue.status.previewUpdate" },
  { op: "issue.status.previewUpdate", about: ["id"], input: S.IssueStatusUpdateInput, result: S.Preview, can: ["user", "remote", "orchestrator"] },
  { op: "issue.refine", about: ["id"], input: S.IssueRefineInput, result: S.Issue, can: ["user", "remote", "orchestrator"] },
  { op: "issue.retro.get", about: [], input: S.IssueRetroGetInput, result: S.IssueRetroReport, can: ["user", "remote", "orchestrator"] },
  { op: "issue.digest.get", about: [], input: S.IssueDigestGetInput, result: S.MorningDigest, can: ["user", "remote", "orchestrator"] },
  { op: "issue.triage.list", about: [], input: undefined, result: z.array(S.BacklogTriageSuggestion), can: ["user", "remote", "orchestrator"] },
  { op: "issue.triage.suggest", about: ["issueId"], input: S.BacklogTriageSuggestInput, result: S.BacklogTriageSuggestion, can: ["user", "remote", "orchestrator"] },
  { op: "issue.triage.confirm", about: ["id"], input: S.BacklogTriageConfirmInput, result: S.AppliedIssue, can: ["user", "remote"] },
  { op: "issue.triage.dismiss", about: ["id"], input: S.BacklogTriageDismissInput, result: undefined, can: ["user", "remote"] },
  { op: "cron.create", about: [], input: S.CronRequest, result: S.Cron, can: ["user", "remote", "orchestrator"] },
  { op: "cron.list", about: [], input: undefined, result: z.array(S.Cron), can: ["user", "remote", "orchestrator"] },
  { op: "cron.update", about: ["id"], input: S.CronUpdateInput, result: undefined, can: ["user", "remote"] },
  { op: "cron.delete", about: ["id"], input: S.CronDeleteInput, result: undefined, can: ["user", "remote", "orchestrator"], dryRun: "cron.previewDelete" },
  { op: "cron.previewDelete", about: ["id"], input: S.CronDeleteInput, result: S.Preview, can: ["user", "remote", "orchestrator"] },
  { op: "channel.message.send", about: ["id"], input: S.SayRequest, result: undefined, can: ["user", "remote", "session"] },
  { op: "channel.create", about: [], input: S.ChannelRequest, result: z.string(), can: ["user", "remote", "orchestrator"] },
  { op: "channel.update", about: ["id"], input: S.ChannelUpdateInput, result: undefined, can: ["user", "remote", "orchestrator"] },
  { op: "channel.message.list", about: ["id"], input: S.ChannelMessageListInput, result: z.array(S.ChatMessage), can: ["user", "remote", "orchestrator", "session"] },
  { op: "channel.markRead", about: ["id"], input: S.ChannelMarkReadInput, result: undefined, can: ["user", "remote"] },
  { op: "channel.message.update", about: ["id"], input: S.MessageEdit, result: S.ChatMessage, can: ["user", "remote"] },
  { op: "channel.message.delete", about: ["id"], input: S.ChannelMessageDeleteInput, result: undefined, can: ["user", "remote"], dryRun: "channel.message.previewDelete" },
  { op: "channel.message.previewDelete", about: ["id"], input: S.ChannelMessageDeleteInput, result: S.Preview, can: ["user", "remote"] },
  { op: "channel.message.search", about: [], input: S.MessageSearch, result: z.array(S.MessageHit), can: ["user", "remote"] },
  { op: "channel.reaction.set", about: ["id"], input: S.ReactionSet, result: S.ChatMessage, can: ["user", "remote"] },
  { op: "channel.pin.set", about: ["id"], input: S.ChannelPinSetInput, result: S.ChatMessage, can: ["user", "remote"] },
  { op: "channel.pin.list", about: ["id"], input: S.ChannelPinListInput, result: z.array(S.ChatMessage), can: ["user", "remote"] },
  { op: "channel.thread.create", about: ["id"], input: S.ChannelThreadCreateInput, result: z.string(), can: ["user", "remote"] },
  { op: "channel.archive.set", about: ["id"], input: S.OnSet, result: undefined, can: ["user", "remote"] },
  { op: "channel.delete", about: ["id"], input: S.ChannelPinListInput, result: undefined, can: ["user", "remote"], dryRun: "channel.previewDelete" },
  { op: "channel.previewDelete", about: ["id"], input: S.ChannelPinListInput, result: S.Preview, can: ["user", "remote"] },
  { op: "channel.direct.create", about: ["agent"], input: S.ChannelDirectCreateInput, result: z.string(), can: ["user", "remote"] },
  { op: "channel.notify.set", about: ["id"], input: S.NotifyRequest, result: undefined, can: ["user", "remote"] },
  { op: "channel.markUnread", about: ["id"], input: S.ChannelMarkUnreadInput, result: undefined, can: ["user", "remote"] },
  { op: "channel.list", about: [], input: undefined, result: z.array(S.Channel), can: ["user", "remote", "orchestrator"] },
  { op: "channel.unread.list", about: [], input: undefined, result: z.array(S.ChannelUnread), can: ["user", "remote", "session"] },
  { op: "connector.login", about: ["id"], input: S.ConnectorLoginInput, result: S.ConnectorStatus, can: ["user"] },
  { op: "connector.verify", about: ["id"], input: S.ConnectorVerifyInput, result: S.ConnectorStatus, can: ["user"] },
  { op: "connector.logout", about: ["id"], input: S.ConnectorLogoutInput, result: S.ConnectorStatus, can: ["user"] },
  { op: "connector.channel.set", about: ["id"], input: S.ConnectorChannelSetInput, result: S.ConnectorStatus, can: ["user"] },
  { op: "media.dialogue.create", about: [], input: S.MediaSpeakersRequest, result: S.MediaAudioJob, can: ["user", "orchestrator"] },
  { op: "media.voiceDesign.create", about: [], input: S.MediaVoiceDesignRequest, result: S.MediaAudioJob, can: ["user", "orchestrator"] },
  { op: "media.clone.create", about: [], input: S.MediaCloneRequest, result: S.MediaAudioJob, can: ["user"] },
  { op: "media.transcription.create", about: [], input: S.MediaTranscriptionRequest, result: S.MediaAudioJob, can: ["user"] },
  { op: "media.audio.resume", about: ["id"], input: S.MediaJobRequest, result: S.MediaAudioJob, can: ["user"] },
  { op: "media.audio.previewCleanup", about: ["id"], input: S.MediaJobRequest, result: S.Preview, can: ["user"] },
  { op: "media.audio.cleanup", about: ["id"], input: S.MediaJobRequest, result: S.MediaAudioJob, can: ["user"], dryRun: "media.audio.previewCleanup" },
  { op: "media.input.create", about: [], input: S.MediaInputRequest, result: S.MediaInput, can: ["user"] },
  { op: "media.input.adopt", about: [], input: S.MediaInputAdoptInput, result: S.MediaInput, can: ["user"] },
  { op: "media.input.list", about: [], input: undefined, result: z.array(S.MediaInput), can: ["user"] },
  { op: "media.input.delete", about: ["id"], input: S.MediaJobRequest, result: undefined, can: ["user"], dryRun: "media.input.previewDelete" },
  { op: "media.input.previewDelete", about: ["id"], input: S.MediaJobRequest, result: S.Preview, can: ["user"] },
  { op: "media.image.create", about: [], input: S.MediaImageRequest, result: S.MediaImageJob, can: ["user", "orchestrator", "session"] },
  { op: "media.understanding.create", about: [], input: S.MediaUnderstandingRequest, result: S.MediaUnderstandingJob, can: ["user"] },
  { op: "media.understanding.authorize", about: ["id"], input: S.MediaUnderstandingAuthorizationRequest, result: S.MediaUnderstandingJob, can: ["user"] },
  { op: "media.understanding.start", about: ["id"], input: S.MediaJobRequest, result: S.MediaUnderstandingJob, can: ["orchestrator"] },
  { op: "media.speech.create", about: [], input: S.MediaSpeechRequest, result: S.MediaSpeechJob, can: ["user", "orchestrator"] },
  { op: "media.speech.resume", about: ["id"], input: S.MediaJobRequest, result: S.MediaSpeechJob, can: ["user"] },
  { op: "media.understanding.cleanup", about: ["id"], input: S.MediaJobRequest, result: S.MediaUnderstandingJob, can: ["user"] },
  { op: "media.job.get", about: ["id"], input: S.MediaJobRequest, result: S.MediaJob, can: ["user", "orchestrator", "session"] },
  { op: "media.job.cancel", about: ["id"], input: S.MediaJobRequest, result: S.MediaJob, can: ["user", "orchestrator", "session"] },
  { op: "media.job.previewRelease", about: ["id"], input: S.MediaJobRequest, result: S.Preview, can: ["user"] },
  { op: "media.job.release", about: ["id"], input: S.MediaJobRequest, result: S.MediaJob, can: ["user"], dryRun: "media.job.previewRelease" },
  { op: "media.job.download", about: ["id"], input: S.MediaJobRequest, result: S.MediaJob, can: ["user", "orchestrator", "session"] },
  { op: "media.job.list", about: [], input: undefined, result: z.array(S.MediaJob), can: ["user", "orchestrator", "session"] },
  { op: "library.item.list", about: [], input: S.LibraryListRequest, result: S.LibraryItems, can: ["user", "remote", "orchestrator", "session"] },
  { op: "library.item.add", about: [], input: S.LibraryAddRequest, result: S.LibraryItem, can: ["user", "remote", "orchestrator", "session"] },
  { op: "library.item.delete", about: ["id"], input: S.LibraryItemDeleteInput, result: undefined, can: ["user", "remote"], dryRun: "library.item.previewDelete" },
  { op: "library.item.previewDelete", about: ["id"], input: S.LibraryItemDeleteInput, result: S.Preview, can: ["user", "remote"] },
  { op: "voice.moss.verify", about: [], input: undefined, result: S.Validation, can: ["user"] },
  { op: "note.list", about: [], input: S.NoteListRequest, result: z.array(S.Note), can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.get", about: ["id"], input: S.NoteGetInput, result: S.Note, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.content.get", about: ["id"], input: S.NoteReadRequest, result: S.NoteContent, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.create", about: [], input: S.NoteRequest, result: S.Note, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.version.create", about: ["id"], input: S.NoteVersionRequest, result: S.Note, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.update", about: ["id"], input: S.NoteUpdateRequest, result: S.Note, can: ["user", "remote"] },
  { op: "note.delete", about: ["id"], input: S.NoteDeleteInput, result: undefined, can: ["user", "remote"], dryRun: "note.previewDelete" },
  { op: "note.previewDelete", about: ["id"], input: S.NoteDeleteInput, result: S.Preview, can: ["user", "remote"] },
  { op: "note.tree.move", about: ["id"], input: S.NoteTreeMoveRequest, result: S.Note, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.link.list", about: ["entityId"], input: S.EntityLinkListRequest, result: S.EntityLinkListResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "entity.link.list", about: ["entityId"], input: S.EntityLinkListRequest, result: S.EntityLinkListResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "entity.link.upsert", about: ["source", "target"], input: S.EntityLinkUpsertRequest, result: S.EntityLink, can: ["user", "remote", "orchestrator", "session"] },
  { op: "entity.link.delete", about: ["source", "target"], input: S.EntityLinkDeleteRequest, result: undefined, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.doc.view", about: ["id"], input: S.NoteDocViewRequest, result: S.DocView, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.doc.appendBlock", about: ["id"], input: S.NoteDocAppendBlockRequest, result: S.DocView, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.doc.applyOps", about: ["id"], input: S.NoteDocApplyOpsRequest, result: S.DocView, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.canvas.allocateFrame", about: ["id"], input: S.NoteCanvasAllocateFrameRequest, result: S.NoteCanvasFrameResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.canvas.drawFlowchart", about: ["id"], input: S.NoteCanvasDrawFlowchartRequest, result: S.NoteCanvasMutationResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.canvas.addSticky", about: ["id"], input: S.NoteCanvasAddStickyRequest, result: S.NoteCanvasMutationResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.canvas.pinImage", about: ["id"], input: S.NoteCanvasPinImageRequest, result: S.NoteCanvasMutationResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.canvas.applyTemplate", about: ["id"], input: S.NoteCanvasApplyTemplateRequest, result: S.NoteCanvasApplyTemplateResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.canvas.meetingWrapUp", about: ["id"], input: S.NoteCanvasMeetingWrapUpRequest, result: S.NoteCanvasMeetingWrapUpResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.canvas.patch", about: ["id"], input: S.NoteCanvasPatchRequest, result: S.NoteCanvasMutationResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.base.view", about: ["id"], input: S.BaseViewRequest, result: S.BaseViewSnapshot, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.base.upsertRow", about: ["id"], input: S.BaseUpsertRowRequest, result: S.BaseViewSnapshot, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.base.create", about: [], input: S.BaseCreateRequest, result: S.BaseCreateResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.base.mutateColumn", about: ["id"], input: S.BaseColumnMutateRequest, result: S.BaseViewSnapshot, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.base.mutateView", about: ["id"], input: S.BaseViewMutateRequest, result: S.BaseViewSnapshot, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.base.mutateRow", about: ["id"], input: S.BaseRowMutateRequest, result: S.BaseViewSnapshot, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.base.runAgentColumn", about: ["id"], input: S.BaseRunAgentColumnRequest, result: S.BaseRunAgentColumnResult, can: ["user", "remote", "orchestrator"] },
  { op: "note.annotation.upsert", about: ["id"], input: S.NoteAnnotationUpsertRequest, result: S.NoteAnnotationMutationResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.annotation.delete", about: ["id"], input: S.NoteAnnotationDeleteRequest, result: S.NoteAnnotationMutationResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.base.syncReview", about: ["id"], input: S.NoteReviewSyncRequest, result: S.NoteReviewSyncResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.type.list", about: [], input: undefined, result: z.array(S.NoteTypeInfo), can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.type.read", about: [], input: S.NoteTypeReadRequest, result: S.NoteTypeGuide, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.file.list", about: ["id"], input: S.NoteFileListRequest, result: S.NoteFileListResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.file.get", about: ["id"], input: S.NoteFileGetRequest, result: S.NoteFileContent, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.file.write", about: ["id"], input: S.NoteFileWriteRequest, result: S.NoteFileWriteResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.file.delete", about: ["id"], input: S.NoteFileDeleteRequest, result: S.NoteFileDeleteResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.suggestion.list", about: ["id"], input: S.NoteSuggestionListInput, result: z.array(S.Suggestion), can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.suggestion.create", about: ["id"], input: S.NoteSuggestionCreateInput, result: S.Suggestion, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.suggestion.accept", about: ["id"], input: S.NoteSuggestionAcceptInput, result: S.Suggestion, can: ["user", "remote"] },
  { op: "note.suggestion.reject", about: ["id"], input: S.NoteSuggestionAcceptInput, result: S.Suggestion, can: ["user", "remote"] },
  { op: "note.presence.update", about: ["id"], input: S.NotePresenceUpdateRequest, result: undefined, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.history.list", about: ["id"], input: S.NoteHistoryListRequest, result: z.array(S.NoteHistoryEntry), can: ["user", "remote"] },
  { op: "note.history.preview", about: ["id"], input: S.NoteHistoryPreviewRequest, result: S.NoteHistoryPreviewResult, can: ["user", "remote"] },
  { op: "note.history.restore", about: ["id"], input: S.NoteHistoryRestoreRequest, result: S.Note, can: ["user", "remote"] },
  { op: "note.history.fork", about: ["id"], input: S.NoteHistoryForkRequest, result: S.Note, can: ["user", "remote"] },
  { op: "note.history.undoOrigin", about: ["id"], input: S.NoteHistoryUndoOriginRequest, result: S.Note, can: ["user", "remote"] },
  { op: "note.history.compact", about: ["id"], input: S.NoteHistoryCompactRequest, result: S.Note, can: ["user", "remote"] },
  { op: "note.collab.export", about: ["id"], input: S.NoteCollabExportRequest, result: S.NoteCollabExportResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.collab.import", about: ["id"], input: S.NoteCollabImportRequest, result: S.NoteCollabImportResult, can: ["user", "remote"] },
  { op: "note.cover.set", about: ["id"], input: S.NoteCoverSetRequest, result: S.NoteCover.nullable(), can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.asset.import", about: ["id"], input: S.NoteAssetImportRequest, result: S.NoteAssetImportResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.export.html", about: ["id"], input: S.NoteExportHtmlRequest, result: S.NoteExportHtmlResult, can: ["user", "remote", "orchestrator", "session"] },
  { op: "note.embed.unfurl", about: [], input: S.NoteEmbedUnfurlRequest, result: S.EmbedMeta, can: ["user", "remote", "orchestrator", "session"] },
  { op: "provider.get", about: [], input: undefined, result: S.ProviderStatus, can: ["user"] },
  { op: "provider.update", about: [], input: S.ProviderUpdate, result: S.ProviderStatus, can: ["user"] },
  { op: "provider.verify", about: [], input: S.ProviderVerifyRequest, result: S.ProviderStatus, can: ["user"] },
  { op: "provider.voice.list", about: ["connection"], input: S.ProviderVoiceRequest, result: S.ProviderVoiceListing, can: ["user"] },
  { op: "setting.get", about: [], input: undefined, result: S.SettingsStatus, can: ["user", "remote"] },
  { op: "setting.validate", about: [], input: S.SettingsUpdate, result: S.Validation, can: ["user", "remote"] },
  { op: "setting.update", about: [], input: S.SettingsUpdate, result: S.SettingsStatus, can: ["user"] },
  { op: "attachment.create", about: [], input: S.AttachmentUpload, result: S.Attachment, can: ["user", "remote"] },
  { op: "attachment.importPath", about: [], input: S.AttachmentImportPathInput, result: S.Attachment, can: ["user"] },
  { op: "server.health.get", about: [], input: undefined, result: S.Health, can: ["user", "remote"] },
  { op: "debug.snapshot", about: [], input: undefined, result: S.DebugSnapshot, can: ["user"] },
  { op: "debug.timeline.list", about: [], input: S.DebugTimelineQuery, result: S.DebugTimelinePage, can: ["user"] },
  { op: "debug.timeline.clear", about: [], input: undefined, result: undefined, can: ["user"] },
  { op: "debug.trajectory.list", about: [], input: undefined, result: z.array(S.DebugTrajectorySummary), can: ["user"] },
  { op: "debug.trajectory.get", about: ["id"], input: S.DebugTrajectoryGetRequest, result: S.DebugTrajectoryDetail, can: ["user"] },
  { op: "debug.trajectory.export", about: ["id"], input: S.DebugTrajectoryExportRequest, result: S.DebugTrajectoryExportResult, can: ["user"] },
  { op: "debug.override.set", about: [], input: S.DebugOverrideConfig, result: S.DebugOverrideConfig, can: ["user"] },
  { op: "debug.bundle.export", about: [], input: undefined, result: S.DebugBundleResult, can: ["user"] },
  { op: "remote.status", about: [], input: undefined, result: S.RemoteStatus, can: ["user"] },
  { op: "remote.enable", about: [], input: S.RemoteEnableRequest, result: S.RemoteStatus, can: ["user"] },
  { op: "remote.disable", about: [], input: undefined, result: S.RemoteStatus, can: ["user"] },
  { op: "remote.pair.create", about: [], input: undefined, result: S.RemotePairCode, can: ["user"] },
  { op: "remote.pair.exchange", about: [], input: S.RemotePairExchangeRequest, result: S.RemotePairExchangeResult, can: ["user", "remote"] },
  { op: "remote.device.revoke", about: ["id"], input: S.RemoteDeviceRevokeRequest, result: undefined, can: ["user"] },
  { op: "remote.device.rotate", about: [], input: undefined, result: S.RemoteDeviceRotateResult, can: ["remote"] },
  { op: "remote.media.sign", about: [], input: S.RemoteMediaSignRequest, result: S.RemoteMediaSignResult, can: ["user", "remote"] },
  { op: "remote.whoami", about: [], input: undefined, result: S.RemoteWhoami, can: ["user", "remote"] },
  { op: "machine.list", about: [], input: undefined, result: z.array(S.MachineInfo), can: ["user", "remote"] },
  { op: "game.shop.list", about: [], input: undefined, result: S.FarmShopView, can: ["user", "remote"] },
  { op: "game.shop.buy", about: ["id"], input: S.ShopPurchaseRequest, result: S.FarmShopView, can: ["user", "remote"] },
];

export const subscriptions = {
  /** What changed in a channel after the revision after, then each change from now on, each the message as it now is. */
  "channel.follow": { can: ["user", "remote"], payload: S.ChannelFollowPayload, event: S.ChannelEvent },
  /** The turn reports in any channel after the one with this id (by message id, which sorts by time), or the newest when absent, then each report from now on. */
  "channel.reports": { can: ["user", "remote"], payload: S.ChannelReportsPayload, event: S.ChannelEvent },
  /** A note directory's collaborative file changes after this seq, then each commit from now on. */
  "note.follow": { can: ["user", "remote"], payload: S.NoteFollowPayload, event: S.NoteEvent },
  /** A note's suggestions as they now are, then the whole list after each change. */
  "note.suggestion.follow": { can: ["user", "remote"], payload: S.NoteSuggestionFollowPayload, event: S.SuggestionEvent },
  /** A note's ephemeral live presence peers as a snapshot, then incremental upserts and removals. */
  "note.presence.follow": { can: ["user", "remote"], payload: S.NotePresenceFollowRequest, event: S.NotePresenceEvent },
  /** One session's state, pending permissions/interactions, and live trajectory events after afterSeq. */
  "session.watch": { can: ["user", "remote"], payload: S.SessionWatchPayload, event: S.SessionWatchEvent },
  "issue.watch": { can: ["user", "remote"], payload: S.IssueGetInput, event: S.IssueWatch },
} as const;

export type SubscriptionName = keyof typeof subscriptions;

/** Each subscription's payload and the event it then sends. */
export interface SubscriptionTypes {
  readonly "channel.follow": { readonly payload: T.ChannelFollowPayload; readonly event: T.ChannelEvent };
  readonly "channel.reports": { readonly payload: T.ChannelReportsPayload; readonly event: T.ChannelEvent };
  readonly "note.follow": { readonly payload: T.NoteFollowPayload; readonly event: T.NoteEvent };
  readonly "note.suggestion.follow": { readonly payload: T.NoteSuggestionFollowPayload; readonly event: T.SuggestionEvent };
  readonly "note.presence.follow": { readonly payload: T.NotePresenceFollowRequest; readonly event: T.NotePresenceEvent };
  readonly "session.watch": { readonly payload: T.SessionWatchPayload; readonly event: T.SessionWatchEvent };
  readonly "issue.watch": { readonly payload: T.IssueGetInput; readonly event: T.IssueWatch };
}

/** Each frame the native shell pushes to a hosted view (read as `frame:<name>`) and its data. */
export interface HostFrameTypes {
  /** The workspace rail: projects, their worktrees and tabs. */
  readonly "rail": T.HostRailFrame;
  /** The active project's file tree. */
  readonly "files": T.HostFileTreeFrame;
  /** The active project's Git panel. */
  readonly "git": T.HostGitPanelFrame;
  /** The command palette's mode, query and items. */
  readonly "palette": T.HostPaletteFrame;
  /** The farm phone's calls. */
  readonly "calls": T.HostFarmCalls;
  /** The farm phone was tapped open: how many taps so far. */
  readonly "unfold": number;
  /** Whether the docked devtools overlay is open. */
  readonly "devtools_visible": T.HostDevToolsVisibility;
  /** The devtools element picker. */
  readonly "inspector": T.HostInspectorFrame;
}

/** Each event the native shell sends a hosted view, by name, and its data. */
export interface HostEventTypes {
  readonly "locale": T.Locale;
  readonly "motion": T.HostMotionChoice;
  /** The workbench should show this route. */
  readonly "route": string;
  /** A sound the farm asks the workbench to play. */
  readonly "farm-sound": T.HostSoundName;
  /** The repositories changed: read them again. */
  readonly "repos-changed": null;
  readonly "update_state": T.UpdateState;
  readonly "farm-key-up": T.HostFarmKey;
  /** A VDP UI request for the page's probe to answer. */
  readonly "vdp_ui_req": T.VdpUiRequest;
  readonly "vdp_ui_config": T.VdpUiConfig;
}
