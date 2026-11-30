// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Endpoint } from "./endpoint";
import * as S from "./schema.gen";
import type * as agentShapes from "./agent/shapes.gen";
import type * as attachmentShapes from "./attachment/shapes.gen";
import type * as channelShapes from "./channel/shapes.gen";
import type * as commonShapes from "./common/shapes.gen";
import type * as connectorShapes from "./connector/shapes.gen";
import type * as coreShapes from "./core/shapes.gen";
import type * as cronShapes from "./cron/shapes.gen";
import type * as debugShapes from "./debug/shapes.gen";
import type * as gameShapes from "./game/shapes.gen";
import type * as issueShapes from "./issue/shapes.gen";
import type * as machineShapes from "./machine/shapes.gen";
import type * as mediaShapes from "./media/shapes.gen";
import type * as memoryShapes from "./memory/shapes.gen";
import type * as noteShapes from "./note/shapes.gen";
import type * as providerShapes from "./provider/shapes.gen";
import type * as remoteShapes from "./remote/shapes.gen";
import type * as repoShapes from "./repo/shapes.gen";
import type * as runtimeShapes from "./runtime/shapes.gen";
import type * as sessionShapes from "./session/shapes.gen";
import type * as settingShapes from "./setting/shapes.gen";

/** One answer per op: what the server does with each. */
export interface Handlers {
  readonly "agent.list": () => Promise<agentShapes.Agent[]>;
  /** The issues of each profile as it would be dispatched now; a draft not saved yet too. */
  readonly "agent.validate": (a: agentShapes.AgentValidateRequest) => Promise<agentShapes.AgentValidation[]>;
  /** Create allocates an identity; callers with an existing identity use save. */
  readonly "agent.create": (a: agentShapes.Agent) => Promise<agentShapes.Agent>;
  readonly "agent.update": (a: agentShapes.Agent) => Promise<agentShapes.Agent>;
  /** Idempotently register or update an external coding agent teammate with a W-XX code. */
  readonly "agent.register": (a: agentShapes.AgentRegisterInput) => Promise<agentShapes.Agent>;
  readonly "agent.delete": (a: agentShapes.AgentDeleteInput) => Promise<void>;
  /** What delete would do, refused as it would be; nothing changes. */
  readonly "agent.previewDelete": (a: agentShapes.AgentDeleteInput) => Promise<commonShapes.Preview>;
  /** The templates a profile can be installed from: the built-in ones, then those added on this machine. */
  readonly "agent.template.list": () => Promise<agentShapes.AgentTemplate[]>;
  /** A new profile from a template; installing one again makes another. */
  readonly "agent.template.install": (a: agentShapes.AgentTemplateInstallInput) => Promise<agentShapes.Agent>;
  /** A profile made again from its template's version now. */
  readonly "agent.template.update": (a: agentShapes.AgentTemplateUpdateInput) => Promise<agentShapes.Agent>;
  /** A template folder on this machine copied in beside the built-in ones; nothing is installed. */
  readonly "agent.template.add": (a: agentShapes.AgentTemplateAddInput) => Promise<agentShapes.AgentTemplate>;
  /** An added template gone; the profiles installed from it stay. */
  readonly "agent.template.delete": (a: agentShapes.AgentDeleteInput) => Promise<void>;
  readonly "skill.list": () => Promise<agentShapes.Skill[]>;
  /** Create allocates an identity; callers with an existing identity use save. */
  readonly "skill.create": (a: agentShapes.Skill) => Promise<agentShapes.Skill>;
  readonly "skill.update": (a: agentShapes.Skill) => Promise<agentShapes.Skill>;
  readonly "skill.delete": (a: agentShapes.SkillDeleteInput) => Promise<void>;
  readonly "runtime.list": () => Promise<runtimeShapes.RuntimeInfo[]>;
  readonly "runtime.refresh": (a: runtimeShapes.RuntimeRefreshInput) => Promise<runtimeShapes.RuntimeInfo>;
  readonly "runtime.setting.update": (a: runtimeShapes.RuntimeSettingUpdateInput) => Promise<runtimeShapes.RuntimeInfo>;
  readonly "runtime.mcp.list": (a: runtimeShapes.McpListInput) => Promise<runtimeShapes.McpListResult>;
  readonly "runtime.mcp.install": (a: runtimeShapes.McpInstallInput) => Promise<runtimeShapes.McpHostInfo>;
  readonly "runtime.mcp.uninstall": (a: runtimeShapes.McpUninstallInput) => Promise<runtimeShapes.McpHostInfo>;
  readonly "runtime.mcpServer.list": (a: runtimeShapes.McpServerListInput) => Promise<runtimeShapes.McpServerListResult>;
  readonly "runtime.mcpServer.save": (a: runtimeShapes.McpServerSaveInput) => Promise<runtimeShapes.McpServerListResult>;
  readonly "runtime.mcpServer.toggle": (a: runtimeShapes.McpServerToggleInput) => Promise<runtimeShapes.McpServerListResult>;
  readonly "runtime.mcpServer.remove": (a: runtimeShapes.McpServerRemoveInput) => Promise<runtimeShapes.McpServerListResult>;
  /** An agent's memories from the database and its configured sources. */
  readonly "memory.list": (a: memoryShapes.MemoryListInput) => Promise<memoryShapes.MemoryList>;
  /** What the agent would recall for this repo and input. */
  readonly "memory.recall": (a: memoryShapes.MemoryRecallInput) => Promise<memoryShapes.RecallPreview>;
  readonly "memory.create": (a: memoryShapes.MemoryCreateInput) => Promise<memoryShapes.Memory>;
  /** Memories whose words match, from every source the agent has; none named is every profile's. */
  readonly "memory.search": (a: memoryShapes.MemorySearchInput) => Promise<memoryShapes.MemorySearch>;
  readonly "memory.delete": (a: memoryShapes.MemoryDeleteInput) => Promise<void>;
  /** What delete would do, refused as it would be; nothing changes. */
  readonly "memory.previewDelete": (a: memoryShapes.MemoryDeleteInput) => Promise<commonShapes.Preview>;
  readonly "repo.pr.submit": (a: repoShapes.SubmitBranch) => Promise<repoShapes.BranchPublication>;
  readonly "github.get": () => Promise<repoShapes.GitHubStatus>;
  readonly "github.refresh": () => Promise<repoShapes.GitHubStatus>;
  readonly "repo.list": () => Promise<repoShapes.RepoSummary[]>;
  /** The first thing Create would refuse in this repo, without making it. */
  readonly "repo.validate": (a: repoShapes.NewRepo) => Promise<commonShapes.Validation>;
  readonly "repo.create": (a: repoShapes.NewRepo) => Promise<repoShapes.RepoSummary>;
  readonly "repo.mount": (a: repoShapes.MountRepo) => Promise<repoShapes.RepoSummary>;
  readonly "repo.unmount": (a: repoShapes.RepoUnmountInput) => Promise<void>;
  readonly "repo.language.list": (a: repoShapes.RepoLanguageListInput) => Promise<repoShapes.RepoLanguages>;
  readonly "repo.template.list": (a: repoShapes.RepoTemplateListInput) => Promise<repoShapes.RepoTemplates>;
  readonly "repo.activity.get": (a: repoShapes.RepoActivityGetInput) => Promise<repoShapes.RepoActivity>;
  /** Stops a session's turn; it stays, and a comment starts the next. */
  readonly "session.stop": (a: sessionShapes.SessionStopInput) => Promise<void>;
  readonly "session.list": (a: sessionShapes.SessionListInput) => Promise<sessionShapes.Session[]>;
  readonly "session.get": (a: sessionShapes.SessionGetInput) => Promise<sessionShapes.Session>;
  /** Its log, oldest first. `run` narrows to one run; cursor fields page history. */
  readonly "session.event.list": (a: sessionShapes.SessionEventListInput) => Promise<sessionShapes.SessionEventPage>;
  readonly "session.openWorkspace": (a: sessionShapes.SessionOpenWorkspaceInput) => Promise<sessionShapes.SessionWorkspace>;
  /** Closes a direct workspace chat session, aborting any running turn without touching the project directory. */
  readonly "session.closeWorkspace": (a: sessionShapes.SessionCloseWorkspaceInput) => Promise<void>;
  /** Starts a turn when idle; steers the current turn when working. */
  readonly "session.send": (a: sessionShapes.SessionSendInput) => Promise<sessionShapes.Session>;
  readonly "session.respondPermission": (a: sessionShapes.SessionRespondPermissionInput) => Promise<void>;
  readonly "session.respondInteraction": (a: sessionShapes.SessionRespondInteractionInput) => Promise<void>;
  readonly "session.setConfig": (a: sessionShapes.SessionSetConfigInput) => Promise<sessionShapes.SessionWorkspace>;
  readonly "session.childTranscript": (a: sessionShapes.SessionChildTranscriptInput) => Promise<sessionShapes.SessionChildTranscript>;
  /** Manually triggers context compaction for a durable or runtime session. */
  readonly "session.compact": (a: sessionShapes.SessionCompactInput) => Promise<sessionShapes.SessionCompactResult>;
  /** Executes a durable CodeMode JavaScript script in the session's tool context. */
  readonly "session.runCode": (a: sessionShapes.SessionRunCodeInput) => Promise<sessionShapes.SessionRunCodeResult>;
  /** Saves the turn begun at a step of a session's log as an eval case with expected behavior. */
  readonly "session.eval.create": (a: sessionShapes.SessionEvalRequest) => Promise<sessionShapes.SessionEval>;
  /** Lists pending durable tool approvals for a session. */
  readonly "session.approval.list": (a: sessionShapes.SessionApprovalListInput) => Promise<sessionShapes.SessionApproval[]>;
  /** Approves or rejects a pending durable tool approval for a session. */
  readonly "session.approval.resolve": (a: sessionShapes.SessionApprovalResolveInput) => Promise<void>;
  readonly "issue.conversation.get": (a: issueShapes.IssueConversationGetInput) => Promise<string | null>;
  /** To the issue's newest session, as the user: a comment is on the issue, not on one step. A closed issue is refused: reopen it. */
  readonly "issue.comment.create": (a: issueShapes.IssueCommentCreateInput) => Promise<commonShapes.Applied>;
  readonly "issue.diff.get": (a: issueShapes.IssueDiffGetInput) => Promise<repoShapes.Changes>;
  /** One joined read of issues and their real sessions, including explicit missing records. */
  readonly "issue.history.list": () => Promise<issueShapes.IssueHistory[]>;
  /** The open issues by default, the newest first; the filter narrows them. */
  readonly "issue.list": (a: issueShapes.IssueFilter) => Promise<issueShapes.Issue[]>;
  /** A verdict on what was handed back; a pass only makes it ready, completing it is issue.status.update to done. */
  readonly "issue.review": (a: issueShapes.IssueReviewInput) => Promise<issueShapes.Issue>;
  /** The issue becomes a parent issue and the split's issues its children, started at once. */
  readonly "issue.split": (a: issueShapes.IssueSplitInput) => Promise<string>;
  readonly "issue.get": (a: issueShapes.IssueGetInput) => Promise<issueShapes.Issue>;
  readonly "issue.run.list": (a: issueShapes.IssueRunListInput) => Promise<sessionShapes.Run[]>;
  /** The issue's milestones, newest first, and what all its runs cost. */
  readonly "issue.timeline.get": (a: issueShapes.IssueTimelineGetInput) => Promise<issueShapes.IssueTimeline>;
  readonly "issue.create": (a: issueShapes.IssueRequest) => Promise<issueShapes.AppliedIssue>;
  readonly "issue.update": (a: issueShapes.IssueUpdateInput) => Promise<issueShapes.AppliedIssue>;
  readonly "issue.delete": (a: issueShapes.IssueDeleteInput) => Promise<void>;
  /** What issue.delete would do, refused as it would be; nothing changes. */
  readonly "issue.previewDelete": (a: issueShapes.IssueDeleteInput) => Promise<commonShapes.Preview>;
  /** Moving an issue is what it does, by where it stands: todo sends it out (or waits for room), or back from review is another round (the words are the findings. */
  readonly "issue.status.update": (a: issueShapes.IssueStatusUpdateInput) => Promise<issueShapes.AppliedIssue>;
  /** What issue.status.update would do with the same body, refused as it would be; nothing changes. */
  readonly "issue.status.previewUpdate": (a: issueShapes.IssueStatusUpdateInput) => Promise<commonShapes.Preview>;
  /** A session reads the code and writes the backlog issue to the issue's format (title, description, criteria), then leaves. */
  readonly "issue.refine": (a: issueShapes.IssueRefineInput) => Promise<issueShapes.Issue>;
  /** Deterministic issue cycle-time and retro analytics for a time window. */
  readonly "issue.retro.get": (a: coreShapes.IssueRetroGetInput) => Promise<coreShapes.IssueRetroReport>;
  /** Three-part morning digest combining overnight progress, repo health, and confirmable backlog triage. */
  readonly "issue.digest.get": (a: issueShapes.IssueDigestGetInput) => Promise<issueShapes.MorningDigest>;
  /** Pending backlog triage suggestions awaiting explicit user confirmation. */
  readonly "issue.triage.list": () => Promise<issueShapes.BacklogTriageSuggestion[]>;
  /** Proposes a non-destructive triage suggestion for a backlog issue without overwriting its fields. */
  readonly "issue.triage.suggest": (a: issueShapes.BacklogTriageSuggestInput) => Promise<issueShapes.BacklogTriageSuggestion>;
  /** Applies a pending backlog triage suggestion after explicit user click/confirmation. */
  readonly "issue.triage.confirm": (a: issueShapes.BacklogTriageConfirmInput) => Promise<issueShapes.AppliedIssue>;
  /** Dismisses a pending backlog triage suggestion without modifying the issue. */
  readonly "issue.triage.dismiss": (a: issueShapes.BacklogTriageDismissInput) => Promise<void>;
  readonly "cron.create": (a: cronShapes.CronRequest) => Promise<cronShapes.Cron>;
  readonly "cron.list": () => Promise<cronShapes.Cron[]>;
  /** Only what the body gives changes. */
  readonly "cron.update": (a: cronShapes.CronUpdateInput) => Promise<void>;
  readonly "cron.delete": (a: cronShapes.CronDeleteInput) => Promise<void>;
  /** What delete would do, refused as it would be; nothing changes. */
  readonly "cron.previewDelete": (a: cronShapes.CronDeleteInput) => Promise<commonShapes.Preview>;
  readonly "channel.message.send": (a: channelShapes.SayRequest) => Promise<void>;
  readonly "channel.create": (a: channelShapes.ChannelRequest) => Promise<string>;
  readonly "channel.update": (a: channelShapes.ChannelUpdateInput) => Promise<void>;
  /** What deleteTask would do, refused as it would be; nothing changes. */
  readonly "channel.message.list": (a: channelShapes.ChannelMessageListInput) => Promise<channelShapes.ChatMessage[]>;
  readonly "channel.markRead": (a: channelShapes.ChannelMarkReadInput) => Promise<void>;
  /** The user's own words, changed; nobody is told again. */
  readonly "channel.message.update": (a: channelShapes.MessageEdit) => Promise<channelShapes.ChatMessage>;
  /** Any message: its words go, its number stays, and what it still had to hand is dropped. */
  readonly "channel.message.delete": (a: channelShapes.ChannelMessageDeleteInput) => Promise<void>;
  /** What channel.message.delete would do, refused as it would be; nothing changes. */
  readonly "channel.message.previewDelete": (a: channelShapes.ChannelMessageDeleteInput) => Promise<commonShapes.Preview>;
  readonly "channel.message.search": (a: channelShapes.MessageSearch) => Promise<channelShapes.MessageHit[]>;
  /** The user's reaction on or off; as it already is, nothing changes. */
  readonly "channel.reaction.set": (a: channelShapes.ReactionSet) => Promise<channelShapes.ChatMessage>;
  /** The message pinned or not; as it already is, nothing changes. */
  readonly "channel.pin.set": (a: channelShapes.ChannelPinSetInput) => Promise<channelShapes.ChatMessage>;
  /** A channel's pinned messages, newest pinned first. */
  readonly "channel.pin.list": (a: channelShapes.ChannelPinListInput) => Promise<channelShapes.ChatMessage[]>;
  /** The thread under a message, made if it has none: its id. requestKey: as IssueRequest's. */
  readonly "channel.thread.create": (a: channelShapes.ChannelThreadCreateInput) => Promise<string>;
  /** Out of the sidebar and the thread lists (on), or back. its messages and address stay. */
  readonly "channel.archive.set": (a: channelShapes.OnSet) => Promise<void>;
  /** A channel nothing points at any more, with its threads and messages. */
  readonly "channel.delete": (a: channelShapes.ChannelPinListInput) => Promise<void>;
  /** What channel.delete would do, refused as it would be; nothing changes. */
  readonly "channel.previewDelete": (a: channelShapes.ChannelPinListInput) => Promise<commonShapes.Preview>;
  /** The user's direct channel with a helper profile (or another participant), made if there is none: its id. */
  readonly "channel.direct.create": (a: channelShapes.ChannelDirectCreateInput) => Promise<string>;
  readonly "channel.notify.set": (a: channelShapes.NotifyRequest) => Promise<void>;
  /** The user's read moved back to just before this message. */
  readonly "channel.markUnread": (a: channelShapes.ChannelMarkUnreadInput) => Promise<void>;
  /** Every channel and direct channel, the default first. */
  readonly "channel.list": () => Promise<channelShapes.Channel[]>;
  /** The places the caller has not read all of, the newest first. */
  readonly "channel.unread.list": () => Promise<channelShapes.ChannelUnread[]>;
  readonly "connector.login": (a: connectorShapes.ConnectorLoginInput) => Promise<connectorShapes.ConnectorStatus>;
  readonly "connector.verify": (a: connectorShapes.ConnectorVerifyInput) => Promise<connectorShapes.ConnectorStatus>;
  readonly "connector.logout": (a: connectorShapes.ConnectorLogoutInput) => Promise<connectorShapes.ConnectorStatus>;
  readonly "connector.channel.set": (a: connectorShapes.ConnectorChannelSetInput) => Promise<connectorShapes.ConnectorStatus>;
  readonly "media.dialogue.create": (a: mediaShapes.MediaSpeakersRequest) => Promise<mediaShapes.MediaAudioJob>;
  readonly "media.voiceDesign.create": (a: mediaShapes.MediaVoiceDesignRequest) => Promise<mediaShapes.MediaAudioJob>;
  readonly "media.clone.create": (a: mediaShapes.MediaCloneRequest) => Promise<mediaShapes.MediaAudioJob>;
  readonly "media.transcription.create": (a: mediaShapes.MediaTranscriptionRequest) => Promise<mediaShapes.MediaAudioJob>;
  readonly "media.audio.resume": (a: mediaShapes.MediaJobRequest) => Promise<mediaShapes.MediaAudioJob>;
  readonly "media.audio.previewCleanup": (a: mediaShapes.MediaJobRequest) => Promise<commonShapes.Preview>;
  readonly "media.audio.cleanup": (a: mediaShapes.MediaJobRequest) => Promise<mediaShapes.MediaAudioJob>;
  readonly "media.input.create": (a: mediaShapes.MediaInputRequest) => Promise<mediaShapes.MediaInput>;
  /** A kept attachment (a library item) taken as an input, checked as an upload is. */
  readonly "media.input.adopt": (a: mediaShapes.MediaInputAdoptInput) => Promise<mediaShapes.MediaInput>;
  readonly "media.input.list": () => Promise<mediaShapes.MediaInput[]>;
  readonly "media.input.delete": (a: mediaShapes.MediaJobRequest) => Promise<void>;
  readonly "media.input.previewDelete": (a: mediaShapes.MediaJobRequest) => Promise<commonShapes.Preview>;
  readonly "media.image.create": (a: mediaShapes.MediaImageRequest) => Promise<mediaShapes.MediaImageJob>;
  readonly "media.understanding.create": (a: mediaShapes.MediaUnderstandingRequest) => Promise<mediaShapes.MediaUnderstandingJob>;
  readonly "media.understanding.authorize": (a: mediaShapes.MediaUnderstandingAuthorizationRequest) => Promise<mediaShapes.MediaUnderstandingJob>;
  readonly "media.understanding.start": (a: mediaShapes.MediaJobRequest) => Promise<mediaShapes.MediaUnderstandingJob>;
  readonly "media.speech.create": (a: mediaShapes.MediaSpeechRequest) => Promise<mediaShapes.MediaSpeechJob>;
  readonly "media.speech.resume": (a: mediaShapes.MediaJobRequest) => Promise<mediaShapes.MediaSpeechJob>;
  readonly "media.understanding.cleanup": (a: mediaShapes.MediaJobRequest) => Promise<mediaShapes.MediaUnderstandingJob>;
  readonly "media.job.get": (a: mediaShapes.MediaJobRequest) => Promise<mediaShapes.MediaJob>;
  readonly "media.job.cancel": (a: mediaShapes.MediaJobRequest) => Promise<mediaShapes.MediaJob>;
  readonly "media.job.previewRelease": (a: mediaShapes.MediaJobRequest) => Promise<commonShapes.Preview>;
  readonly "media.job.release": (a: mediaShapes.MediaJobRequest) => Promise<mediaShapes.MediaJob>;
  readonly "media.job.download": (a: mediaShapes.MediaJobRequest) => Promise<mediaShapes.MediaJob>;
  readonly "media.job.list": () => Promise<mediaShapes.MediaJob[]>;
  /** Newest first. */
  readonly "library.item.list": (a: mediaShapes.LibraryListRequest) => Promise<mediaShapes.LibraryItems>;
  readonly "library.item.add": (a: mediaShapes.LibraryAddRequest) => Promise<mediaShapes.LibraryItem>;
  /** Only the item goes: a message that has the file still opens it. */
  readonly "library.item.delete": (a: mediaShapes.LibraryItemDeleteInput) => Promise<void>;
  readonly "library.item.previewDelete": (a: mediaShapes.LibraryItemDeleteInput) => Promise<commonShapes.Preview>;
  /** Whether MOSS Live takes the key: a session is attached and closed again, nothing is said. */
  readonly "voice.moss.verify": () => Promise<commonShapes.Validation>;
  /** Notes filtered by channel, issue, noteType, or parentId, newest first. */
  readonly "note.list": (a: noteShapes.NoteListRequest) => Promise<noteShapes.Note[]>;
  readonly "note.get": (a: noteShapes.NoteGetInput) => Promise<noteShapes.Note>;
  /** Reads the note's primary entry file content (optionally at a historical immutable snapshot version). */
  readonly "note.content.get": (a: noteShapes.NoteReadRequest) => Promise<noteShapes.NoteContent>;
  /** Creates a new directory-backed note seeded with starter files for its `noteType`. */
  readonly "note.create": (a: noteShapes.NoteRequest) => Promise<noteShapes.Note>;
  /** Cuts a new immutable directory snapshot version over the latest state. */
  readonly "note.version.create": (a: noteShapes.NoteVersionRequest) => Promise<noteShapes.Note>;
  /** Updates a note's title, parent, sort order, or linked issue. */
  readonly "note.update": (a: noteShapes.NoteUpdateRequest) => Promise<noteShapes.Note>;
  readonly "note.delete": (a: noteShapes.NoteDeleteInput) => Promise<void>;
  readonly "note.previewDelete": (a: noteShapes.NoteDeleteInput) => Promise<commonShapes.Preview>;
  /** Moves a note within the page tree hierarchy (enforcing cycle protection). */
  readonly "note.tree.move": (a: noteShapes.NoteTreeMoveRequest) => Promise<noteShapes.Note>;
  /** Lists outgoing `[[note:...]]`/`[[issue:...]]` links and backlinks for an entity. */
  readonly "note.link.list": (a: noteShapes.EntityLinkListRequest) => Promise<noteShapes.EntityLinkListResult>;
  /** Lists outgoing and incoming canonical `entity_link` edges for any entity. */
  readonly "entity.link.list": (a: noteShapes.EntityLinkListRequest) => Promise<noteShapes.EntityLinkListResult>;
  /** Explicitly creates or updates a canonical cross-system link edge. */
  readonly "entity.link.upsert": (a: noteShapes.EntityLinkUpsertRequest) => Promise<noteShapes.EntityLink>;
  /** Deletes a cross-system link edge (normalizing symmetric kinds automatically). */
  readonly "entity.link.delete": (a: noteShapes.EntityLinkDeleteRequest) => Promise<void>;
  /** Projects a `doc` note's blocks, slide count, word count, and extracted links. */
  readonly "note.doc.view": (a: noteShapes.NoteDocViewRequest) => Promise<noteShapes.DocView>;
  /** Appends a DocBlock to a `doc` note cleanly via Loro CRDT. */
  readonly "note.doc.appendBlock": (a: noteShapes.NoteDocAppendBlockRequest) => Promise<noteShapes.DocView>;
  /** Applies incremental `DocMutationOp`s to a `doc` note cleanly via Loro CRDT. */
  readonly "note.doc.applyOps": (a: noteShapes.NoteDocApplyOpsRequest) => Promise<noteShapes.DocView>;
  /** Projects a filtered, sorted, grouped, and summarized Multi-Dimensional Base sheet. */
  readonly "note.base.view": (a: noteShapes.BaseViewRequest) => Promise<noteShapes.BaseViewSnapshot>;
  /** Inserts or updates a row in a `base` note sheet. */
  readonly "note.base.upsertRow": (a: noteShapes.BaseUpsertRowRequest) => Promise<noteShapes.BaseViewSnapshot>;
  /** Creates a Base note with template, decoration, sheets, and backing row pages. */
  readonly "note.base.create": (a: noteShapes.BaseCreateRequest) => Promise<noteShapes.BaseCreateResult>;
  /** Mutates Base sheet columns and schema constraints atomically. */
  readonly "note.base.mutateColumn": (a: noteShapes.BaseColumnMutateRequest) => Promise<noteShapes.BaseViewSnapshot>;
  /** Mutates Base sheet views, filters, sorts, gallery config, or decoration. */
  readonly "note.base.mutateView": (a: noteShapes.BaseViewMutateRequest) => Promise<noteShapes.BaseViewSnapshot>;
  /** Mutates Base rows (upsert, delete, reorder) with schema validation and Row=Page lifecycle. */
  readonly "note.base.mutateRow": (a: noteShapes.BaseRowMutateRequest) => Promise<noteShapes.BaseViewSnapshot>;
  /** Runs an Agent Action column across selected or pending rows of a `base` note sheet. */
  readonly "note.base.runAgentColumn": (a: noteShapes.BaseRunAgentColumnRequest) => Promise<noteShapes.BaseRunAgentColumnResult>;
  /** Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row. */
  readonly "note.annotation.upsert": (a: noteShapes.NoteAnnotationUpsertRequest) => Promise<noteShapes.NoteAnnotationMutationResult>;
  /** Deletes a non-destructive `MediaAnnotation` from a `doc` media/compare block or `media` note. */
  readonly "note.annotation.delete": (a: noteShapes.NoteAnnotationDeleteRequest) => Promise<noteShapes.NoteAnnotationMutationResult>;
  /** Bidirectionally syncs `MediaAnnotation` pins in a `doc` note with an embedded `base` review checklist (creating one when absent). */
  readonly "note.base.syncReview": (a: noteShapes.NoteReviewSyncRequest) => Promise<noteShapes.NoteReviewSyncResult>;
  /** All 4 consolidated note primitives (`doc`, `base`, `canvas`, `media`). */
  readonly "note.type.list": () => Promise<noteShapes.NoteTypeInfo[]>;
  /** A note primitive's SKILL.md guide or one of its named reference chapters. */
  readonly "note.type.read": (a: noteShapes.NoteTypeReadRequest) => Promise<noteShapes.NoteTypeGuide>;
  /** Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory. */
  readonly "note.file.list": (a: noteShapes.NoteFileListRequest) => Promise<noteShapes.NoteFileListResult>;
  /** Reads one file by relative path inside a note directory (or historical version snapshot). */
  readonly "note.file.get": (a: noteShapes.NoteFileGetRequest) => Promise<noteShapes.NoteFileContent>;
  /** Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync. */
  readonly "note.file.write": (a: noteShapes.NoteFileWriteRequest) => Promise<noteShapes.NoteFileWriteResult>;
  /** Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync. */
  readonly "note.file.delete": (a: noteShapes.NoteFileDeleteRequest) => Promise<noteShapes.NoteFileDeleteResult>;
  /** The open and resolved suggestions on a note, oldest first. */
  readonly "note.suggestion.list": (a: noteShapes.NoteSuggestionListInput) => Promise<noteShapes.Suggestion[]>;
  /** A proposed edit to a file or structured target inside a note directory. */
  readonly "note.suggestion.create": (a: noteShapes.NoteSuggestionCreateInput) => Promise<noteShapes.Suggestion>;
  /** Accepts a pending suggestion and applies it to the note directory and collab state. */
  readonly "note.suggestion.accept": (a: noteShapes.NoteSuggestionAcceptInput) => Promise<noteShapes.Suggestion>;
  readonly "note.suggestion.reject": (a: noteShapes.NoteSuggestionAcceptInput) => Promise<noteShapes.Suggestion>;
  /** Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite. */
  readonly "note.presence.update": (a: noteShapes.NotePresenceUpdateRequest) => Promise<void>;
  /** Collaborative commit history timeline, newest first. */
  readonly "note.history.list": (a: noteShapes.NoteHistoryListRequest) => Promise<noteShapes.NoteHistoryEntry[]>;
  /** Read-only snapshot projection at the requested Loro frontiers. */
  readonly "note.history.preview": (a: noteShapes.NoteHistoryPreviewRequest) => Promise<noteShapes.NoteHistoryPreviewResult>;
  /** Restore a note to the snapshot at the requested Loro frontiers as a new commit. */
  readonly "note.history.restore": (a: noteShapes.NoteHistoryRestoreRequest) => Promise<noteShapes.Note>;
  /** Fork a new note starting from the snapshot at the requested Loro frontiers. */
  readonly "note.history.fork": (a: noteShapes.NoteHistoryForkRequest) => Promise<noteShapes.Note>;
  /** Selectively undo commits matching one origin while preserving concurrent edits from other actors. */
  readonly "note.history.undoOrigin": (a: noteShapes.NoteHistoryUndoOriginRequest) => Promise<noteShapes.Note>;
  /** Compact old operation history into a shallow snapshot while keeping current state intact. */
  readonly "note.history.compact": (a: noteShapes.NoteHistoryCompactRequest) => Promise<noteShapes.Note>;
  /** Export incremental Loro CRDT updates (or full snapshot) relative to a client VersionVector. */
  readonly "note.collab.export": (a: noteShapes.NoteCollabExportRequest) => Promise<noteShapes.NoteCollabExportResult>;
  /** Import incremental Loro CRDT updates (or snapshot) into a note and optionally return missing server updates. */
  readonly "note.collab.import": (a: noteShapes.NoteCollabImportRequest) => Promise<noteShapes.NoteCollabImportResult>;
  /** Saves or clears a note cover image (`asset/cover.<ext>` or derived capture). */
  readonly "note.cover.set": (a: noteShapes.NoteCoverSetRequest) => Promise<noteShapes.NoteCover | null>;
  /** Imports an image into `asset/` from local path, attachment, media job, or safe URL. */
  readonly "note.asset.import": (a: noteShapes.NoteAssetImportRequest) => Promise<noteShapes.NoteAssetImportResult>;
  /** Exports a `doc` note to a publication-grade vector PDF via Typst. */
  readonly "note.export.pdf": (a: noteShapes.NoteExportPdfRequest) => Promise<noteShapes.NoteExportPdfResult>;
  /** Unfurls external URL metadata (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web). */
  readonly "note.embed.unfurl": (a: noteShapes.NoteEmbedUnfurlRequest) => Promise<noteShapes.EmbedMeta>;
  readonly "provider.get": () => Promise<providerShapes.ProviderStatus>;
  readonly "provider.update": (a: providerShapes.ProviderUpdate) => Promise<providerShapes.ProviderStatus>;
  readonly "provider.verify": (a: providerShapes.ProviderVerifyRequest) => Promise<providerShapes.ProviderStatus>;
  readonly "provider.voice.list": (a: providerShapes.ProviderVoiceRequest) => Promise<providerShapes.ProviderVoiceListing>;
  readonly "setting.get": () => Promise<settingShapes.SettingsStatus>;
  /** The first thing Save would refuse in these settings, without saving them. */
  readonly "setting.validate": (a: settingShapes.SettingsUpdate) => Promise<commonShapes.Validation>;
  readonly "setting.update": (a: settingShapes.SettingsUpdate) => Promise<settingShapes.SettingsStatus>;
  /** Kept once by its bytes: the same file again is the same attachment. */
  readonly "attachment.create": (a: attachmentShapes.AttachmentUpload) => Promise<attachmentShapes.Attachment>;
  /** Local regular file imported directly into CAS without base64 framing (`Caller::User` only). */
  readonly "attachment.importPath": (a: attachmentShapes.AttachmentImportPathInput) => Promise<attachmentShapes.Attachment>;
  readonly "server.health.get": () => Promise<coreShapes.Health>;
  readonly "debug.snapshot": () => Promise<debugShapes.DebugSnapshot>;
  readonly "debug.timeline.list": (a: debugShapes.DebugTimelineQuery) => Promise<debugShapes.DebugTimelinePage>;
  readonly "debug.timeline.clear": () => Promise<void>;
  readonly "debug.trajectory.list": () => Promise<debugShapes.DebugTrajectorySummary[]>;
  readonly "debug.trajectory.get": (a: debugShapes.DebugTrajectoryGetRequest) => Promise<debugShapes.DebugTrajectoryDetail>;
  readonly "debug.trajectory.export": (a: debugShapes.DebugTrajectoryExportRequest) => Promise<debugShapes.DebugTrajectoryExportResult>;
  readonly "debug.override.set": (a: debugShapes.DebugOverrideConfig) => Promise<debugShapes.DebugOverrideConfig>;
  readonly "debug.bundle.export": () => Promise<debugShapes.DebugBundleResult>;
  readonly "remote.status": () => Promise<remoteShapes.RemoteStatus>;
  readonly "remote.enable": (a: remoteShapes.RemoteEnableRequest) => Promise<remoteShapes.RemoteStatus>;
  readonly "remote.disable": () => Promise<remoteShapes.RemoteStatus>;
  readonly "remote.pair.create": () => Promise<remoteShapes.RemotePairCode>;
  readonly "remote.pair.exchange": (a: remoteShapes.RemotePairExchangeRequest) => Promise<remoteShapes.RemotePairExchangeResult>;
  readonly "remote.device.revoke": (a: remoteShapes.RemoteDeviceRevokeRequest) => Promise<void>;
  readonly "remote.whoami": () => Promise<remoteShapes.RemoteWhoami>;
  readonly "machine.list": () => Promise<machineShapes.MachineInfo[]>;
  readonly "game.shop.list": () => Promise<gameShapes.FarmShopView>;
  readonly "game.shop.buy": (a: gameShapes.ShopPurchaseRequest) => Promise<gameShapes.FarmShopView>;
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
  { op: "issue.comment.create", about: ["id"], input: S.IssueCommentCreateInput, result: S.Applied, can: ["user", "remote", "orchestrator"] },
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
  { op: "note.export.pdf", about: ["id"], input: S.NoteExportPdfRequest, result: S.NoteExportPdfResult, can: ["user", "remote", "orchestrator", "session"] },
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
