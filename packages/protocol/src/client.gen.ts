// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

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

/** Every op as a method, grouped by module and noun: `api.issue.status.update({ id, status })`. How a call is made is
 * the subclass's (`VibeValleyApi` in client.ts). */
export abstract class VibeValleyApiMethods {
  protected abstract call<R>(op: string, path: string, input: unknown, options?: { signal?: AbortSignal }): Promise<R>;

  readonly agent = {
    list: (options?: { signal?: AbortSignal }): Promise<agentShapes.Agent[]> => this.call<agentShapes.Agent[]>("agent.list", "/api/v1/agent/list", undefined, options),
    /** The issues of each profile as it would be dispatched now; a draft not saved yet too. */
    validate: (a: agentShapes.AgentValidateRequest, options?: { signal?: AbortSignal }): Promise<agentShapes.AgentValidation[]> => this.call<agentShapes.AgentValidation[]>("agent.validate", "/api/v1/agent/validate", a, options),
    /** Create allocates an identity; callers with an existing identity use save. */
    create: (a: agentShapes.Agent, options?: { signal?: AbortSignal }): Promise<agentShapes.Agent> => this.call<agentShapes.Agent>("agent.create", "/api/v1/agent/create", a, options),
    update: (a: agentShapes.Agent, options?: { signal?: AbortSignal }): Promise<agentShapes.Agent> => this.call<agentShapes.Agent>("agent.update", "/api/v1/agent/update", a, options),
    /** Idempotently register or update an external coding agent teammate with a W-XX code. */
    register: (a: agentShapes.AgentRegisterInput, options?: { signal?: AbortSignal }): Promise<agentShapes.Agent> => this.call<agentShapes.Agent>("agent.register", "/api/v1/agent/register", a, options),
    delete: (a: agentShapes.AgentDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("agent.delete", "/api/v1/agent/delete", a, options),
    /** What delete would do, refused as it would be; nothing changes. */
    previewDelete: (a: agentShapes.AgentDeleteInput, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("agent.previewDelete", "/api/v1/agent/previewDelete", a, options),
    template: {
      /** The templates a profile can be installed from: the built-in ones, then those added on this machine. */
      list: (options?: { signal?: AbortSignal }): Promise<agentShapes.AgentTemplate[]> => this.call<agentShapes.AgentTemplate[]>("agent.template.list", "/api/v1/agent/template/list", undefined, options),
      /** A new profile from a template; installing one again makes another. */
      install: (a: agentShapes.AgentTemplateInstallInput, options?: { signal?: AbortSignal }): Promise<agentShapes.Agent> => this.call<agentShapes.Agent>("agent.template.install", "/api/v1/agent/template/install", a, options),
      /** A profile made again from its template's version now. */
      update: (a: agentShapes.AgentTemplateUpdateInput, options?: { signal?: AbortSignal }): Promise<agentShapes.Agent> => this.call<agentShapes.Agent>("agent.template.update", "/api/v1/agent/template/update", a, options),
      /** A template folder on this machine copied in beside the built-in ones; nothing is installed. */
      add: (a: agentShapes.AgentTemplateAddInput, options?: { signal?: AbortSignal }): Promise<agentShapes.AgentTemplate> => this.call<agentShapes.AgentTemplate>("agent.template.add", "/api/v1/agent/template/add", a, options),
      /** An added template gone; the profiles installed from it stay. */
      delete: (a: agentShapes.AgentDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("agent.template.delete", "/api/v1/agent/template/delete", a, options),
    },
  };

  readonly attachment = {
    /** Kept once by its bytes: the same file again is the same attachment. */
    create: (a: attachmentShapes.AttachmentUpload, options?: { signal?: AbortSignal }): Promise<attachmentShapes.Attachment> => this.call<attachmentShapes.Attachment>("attachment.create", "/api/v1/attachment/create", a, options),
    /** Local regular file imported directly into CAS without base64 framing (`Caller::User` only). */
    importPath: (a: attachmentShapes.AttachmentImportPathInput, options?: { signal?: AbortSignal }): Promise<attachmentShapes.Attachment> => this.call<attachmentShapes.Attachment>("attachment.importPath", "/api/v1/attachment/importPath", a, options),
  };

  readonly channel = {
    create: (a: channelShapes.ChannelRequest, options?: { signal?: AbortSignal }): Promise<string> => this.call<string>("channel.create", "/api/v1/channel/create", a, options),
    update: (a: channelShapes.ChannelUpdateInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("channel.update", "/api/v1/channel/update", a, options),
    markRead: (a: channelShapes.ChannelMarkReadInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("channel.markRead", "/api/v1/channel/markRead", a, options),
    /** A channel nothing points at any more, with its threads and messages. */
    delete: (a: channelShapes.ChannelPinListInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("channel.delete", "/api/v1/channel/delete", a, options),
    /** What channel.delete would do, refused as it would be; nothing changes. */
    previewDelete: (a: channelShapes.ChannelPinListInput, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("channel.previewDelete", "/api/v1/channel/previewDelete", a, options),
    /** The user's read moved back to just before this message. */
    markUnread: (a: channelShapes.ChannelMarkUnreadInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("channel.markUnread", "/api/v1/channel/markUnread", a, options),
    /** Every channel and direct channel, the default first. */
    list: (options?: { signal?: AbortSignal }): Promise<channelShapes.Channel[]> => this.call<channelShapes.Channel[]>("channel.list", "/api/v1/channel/list", undefined, options),
    archive: {
      /** Out of the sidebar and the thread lists (on), or back. its messages and address stay. */
      set: (a: channelShapes.OnSet, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("channel.archive.set", "/api/v1/channel/archive/set", a, options),
    },
    direct: {
      /** The user's direct channel with a helper profile (or another participant), made if there is none: its id. */
      create: (a: channelShapes.ChannelDirectCreateInput, options?: { signal?: AbortSignal }): Promise<string> => this.call<string>("channel.direct.create", "/api/v1/channel/direct/create", a, options),
    },
    message: {
      send: (a: channelShapes.SayRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("channel.message.send", "/api/v1/channel/message/send", a, options),
      /** What deleteTask would do, refused as it would be; nothing changes. */
      list: (a: channelShapes.ChannelMessageListInput, options?: { signal?: AbortSignal }): Promise<channelShapes.ChatMessage[]> => this.call<channelShapes.ChatMessage[]>("channel.message.list", "/api/v1/channel/message/list", a, options),
      /** The user's own words, changed; nobody is told again. */
      update: (a: channelShapes.MessageEdit, options?: { signal?: AbortSignal }): Promise<channelShapes.ChatMessage> => this.call<channelShapes.ChatMessage>("channel.message.update", "/api/v1/channel/message/update", a, options),
      /** Any message: its words go, its number stays, and what it still had to hand is dropped. */
      delete: (a: channelShapes.ChannelMessageDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("channel.message.delete", "/api/v1/channel/message/delete", a, options),
      /** What channel.message.delete would do, refused as it would be; nothing changes. */
      previewDelete: (a: channelShapes.ChannelMessageDeleteInput, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("channel.message.previewDelete", "/api/v1/channel/message/previewDelete", a, options),
      search: (a: channelShapes.MessageSearch, options?: { signal?: AbortSignal }): Promise<channelShapes.MessageHit[]> => this.call<channelShapes.MessageHit[]>("channel.message.search", "/api/v1/channel/message/search", a, options),
    },
    notify: {
      set: (a: channelShapes.NotifyRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("channel.notify.set", "/api/v1/channel/notify/set", a, options),
    },
    pin: {
      /** The message pinned or not; as it already is, nothing changes. */
      set: (a: channelShapes.ChannelPinSetInput, options?: { signal?: AbortSignal }): Promise<channelShapes.ChatMessage> => this.call<channelShapes.ChatMessage>("channel.pin.set", "/api/v1/channel/pin/set", a, options),
      /** A channel's pinned messages, newest pinned first. */
      list: (a: channelShapes.ChannelPinListInput, options?: { signal?: AbortSignal }): Promise<channelShapes.ChatMessage[]> => this.call<channelShapes.ChatMessage[]>("channel.pin.list", "/api/v1/channel/pin/list", a, options),
    },
    reaction: {
      /** The user's reaction on or off; as it already is, nothing changes. */
      set: (a: channelShapes.ReactionSet, options?: { signal?: AbortSignal }): Promise<channelShapes.ChatMessage> => this.call<channelShapes.ChatMessage>("channel.reaction.set", "/api/v1/channel/reaction/set", a, options),
    },
    thread: {
      /** The thread under a message, made if it has none: its id. requestKey: as IssueRequest's. */
      create: (a: channelShapes.ChannelThreadCreateInput, options?: { signal?: AbortSignal }): Promise<string> => this.call<string>("channel.thread.create", "/api/v1/channel/thread/create", a, options),
    },
    unread: {
      /** The places the caller has not read all of, the newest first. */
      list: (options?: { signal?: AbortSignal }): Promise<channelShapes.ChannelUnread[]> => this.call<channelShapes.ChannelUnread[]>("channel.unread.list", "/api/v1/channel/unread/list", undefined, options),
    },
  };

  readonly connector = {
    login: (a: connectorShapes.ConnectorLoginInput, options?: { signal?: AbortSignal }): Promise<connectorShapes.ConnectorStatus> => this.call<connectorShapes.ConnectorStatus>("connector.login", "/api/v1/connector/login", a, options),
    verify: (a: connectorShapes.ConnectorVerifyInput, options?: { signal?: AbortSignal }): Promise<connectorShapes.ConnectorStatus> => this.call<connectorShapes.ConnectorStatus>("connector.verify", "/api/v1/connector/verify", a, options),
    logout: (a: connectorShapes.ConnectorLogoutInput, options?: { signal?: AbortSignal }): Promise<connectorShapes.ConnectorStatus> => this.call<connectorShapes.ConnectorStatus>("connector.logout", "/api/v1/connector/logout", a, options),
    channel: {
      set: (a: connectorShapes.ConnectorChannelSetInput, options?: { signal?: AbortSignal }): Promise<connectorShapes.ConnectorStatus> => this.call<connectorShapes.ConnectorStatus>("connector.channel.set", "/api/v1/connector/channel/set", a, options),
    },
  };

  readonly cron = {
    create: (a: cronShapes.CronRequest, options?: { signal?: AbortSignal }): Promise<cronShapes.Cron> => this.call<cronShapes.Cron>("cron.create", "/api/v1/cron/create", a, options),
    list: (options?: { signal?: AbortSignal }): Promise<cronShapes.Cron[]> => this.call<cronShapes.Cron[]>("cron.list", "/api/v1/cron/list", undefined, options),
    /** Only what the body gives changes. */
    update: (a: cronShapes.CronUpdateInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("cron.update", "/api/v1/cron/update", a, options),
    delete: (a: cronShapes.CronDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("cron.delete", "/api/v1/cron/delete", a, options),
    /** What delete would do, refused as it would be; nothing changes. */
    previewDelete: (a: cronShapes.CronDeleteInput, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("cron.previewDelete", "/api/v1/cron/previewDelete", a, options),
  };

  readonly debug = {
    snapshot: (options?: { signal?: AbortSignal }): Promise<debugShapes.DebugSnapshot> => this.call<debugShapes.DebugSnapshot>("debug.snapshot", "/api/v1/debug/snapshot", undefined, options),
    bundle: {
      export: (options?: { signal?: AbortSignal }): Promise<debugShapes.DebugBundleResult> => this.call<debugShapes.DebugBundleResult>("debug.bundle.export", "/api/v1/debug/bundle/export", undefined, options),
    },
    override: {
      set: (a: debugShapes.DebugOverrideConfig, options?: { signal?: AbortSignal }): Promise<debugShapes.DebugOverrideConfig> => this.call<debugShapes.DebugOverrideConfig>("debug.override.set", "/api/v1/debug/override/set", a, options),
    },
    timeline: {
      list: (a: debugShapes.DebugTimelineQuery, options?: { signal?: AbortSignal }): Promise<debugShapes.DebugTimelinePage> => this.call<debugShapes.DebugTimelinePage>("debug.timeline.list", "/api/v1/debug/timeline/list", a, options),
      clear: (options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("debug.timeline.clear", "/api/v1/debug/timeline/clear", undefined, options),
    },
    trajectory: {
      list: (options?: { signal?: AbortSignal }): Promise<debugShapes.DebugTrajectorySummary[]> => this.call<debugShapes.DebugTrajectorySummary[]>("debug.trajectory.list", "/api/v1/debug/trajectory/list", undefined, options),
      get: (a: debugShapes.DebugTrajectoryGetRequest, options?: { signal?: AbortSignal }): Promise<debugShapes.DebugTrajectoryDetail> => this.call<debugShapes.DebugTrajectoryDetail>("debug.trajectory.get", "/api/v1/debug/trajectory/get", a, options),
      export: (a: debugShapes.DebugTrajectoryExportRequest, options?: { signal?: AbortSignal }): Promise<debugShapes.DebugTrajectoryExportResult> => this.call<debugShapes.DebugTrajectoryExportResult>("debug.trajectory.export", "/api/v1/debug/trajectory/export", a, options),
    },
  };

  readonly entity = {
    link: {
      /** Lists outgoing and incoming canonical `entity_link` edges for any entity. */
      list: (a: noteShapes.EntityLinkListRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.EntityLinkListResult> => this.call<noteShapes.EntityLinkListResult>("entity.link.list", "/api/v1/entity/link/list", a, options),
      /** Explicitly creates or updates a canonical cross-system link edge. */
      upsert: (a: noteShapes.EntityLinkUpsertRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.EntityLink> => this.call<noteShapes.EntityLink>("entity.link.upsert", "/api/v1/entity/link/upsert", a, options),
      /** Deletes a cross-system link edge (normalizing symmetric kinds automatically). */
      delete: (a: noteShapes.EntityLinkDeleteRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("entity.link.delete", "/api/v1/entity/link/delete", a, options),
    },
  };

  readonly game = {
    shop: {
      list: (options?: { signal?: AbortSignal }): Promise<gameShapes.FarmShopView> => this.call<gameShapes.FarmShopView>("game.shop.list", "/api/v1/game/shop/list", undefined, options),
      buy: (a: gameShapes.ShopPurchaseRequest, options?: { signal?: AbortSignal }): Promise<gameShapes.FarmShopView> => this.call<gameShapes.FarmShopView>("game.shop.buy", "/api/v1/game/shop/buy", a, options),
    },
  };

  readonly github = {
    get: (options?: { signal?: AbortSignal }): Promise<repoShapes.GitHubStatus> => this.call<repoShapes.GitHubStatus>("github.get", "/api/v1/github/get", undefined, options),
    refresh: (options?: { signal?: AbortSignal }): Promise<repoShapes.GitHubStatus> => this.call<repoShapes.GitHubStatus>("github.refresh", "/api/v1/github/refresh", undefined, options),
  };

  readonly issue = {
    /** The open issues by default, the newest first; the filter narrows them. */
    list: (a: issueShapes.IssueFilter, options?: { signal?: AbortSignal }): Promise<issueShapes.Issue[]> => this.call<issueShapes.Issue[]>("issue.list", "/api/v1/issue/list", a, options),
    /** A verdict on what was handed back; a pass only makes it ready, completing it is issue.status.update to done. */
    review: (a: issueShapes.IssueReviewInput, options?: { signal?: AbortSignal }): Promise<issueShapes.Issue> => this.call<issueShapes.Issue>("issue.review", "/api/v1/issue/review", a, options),
    /** The issue becomes a parent issue and the split's issues its children, started at once. */
    split: (a: issueShapes.IssueSplitInput, options?: { signal?: AbortSignal }): Promise<string> => this.call<string>("issue.split", "/api/v1/issue/split", a, options),
    get: (a: issueShapes.IssueGetInput, options?: { signal?: AbortSignal }): Promise<issueShapes.Issue> => this.call<issueShapes.Issue>("issue.get", "/api/v1/issue/get", a, options),
    create: (a: issueShapes.IssueRequest, options?: { signal?: AbortSignal }): Promise<issueShapes.AppliedIssue> => this.call<issueShapes.AppliedIssue>("issue.create", "/api/v1/issue/create", a, options),
    update: (a: issueShapes.IssueUpdateInput, options?: { signal?: AbortSignal }): Promise<issueShapes.AppliedIssue> => this.call<issueShapes.AppliedIssue>("issue.update", "/api/v1/issue/update", a, options),
    delete: (a: issueShapes.IssueDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("issue.delete", "/api/v1/issue/delete", a, options),
    /** What issue.delete would do, refused as it would be; nothing changes. */
    previewDelete: (a: issueShapes.IssueDeleteInput, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("issue.previewDelete", "/api/v1/issue/previewDelete", a, options),
    /** A session reads the code and writes the backlog issue to the issue's format (title, description, criteria), then leaves. */
    refine: (a: issueShapes.IssueRefineInput, options?: { signal?: AbortSignal }): Promise<issueShapes.Issue> => this.call<issueShapes.Issue>("issue.refine", "/api/v1/issue/refine", a, options),
    comment: {
      /** To the issue's newest session, as the user: a comment is on the issue, not on one step. A closed issue is refused: reopen it. */
      create: (a: issueShapes.IssueCommentCreateInput, options?: { signal?: AbortSignal }): Promise<commonShapes.Applied> => this.call<commonShapes.Applied>("issue.comment.create", "/api/v1/issue/comment/create", a, options),
    },
    conversation: {
      get: (a: issueShapes.IssueConversationGetInput, options?: { signal?: AbortSignal }): Promise<string | null> => this.call<string | null>("issue.conversation.get", "/api/v1/issue/conversation/get", a, options),
    },
    diff: {
      get: (a: issueShapes.IssueDiffGetInput, options?: { signal?: AbortSignal }): Promise<repoShapes.Changes> => this.call<repoShapes.Changes>("issue.diff.get", "/api/v1/issue/diff/get", a, options),
    },
    digest: {
      /** Three-part morning digest combining overnight progress, repo health, and confirmable backlog triage. */
      get: (a: issueShapes.IssueDigestGetInput, options?: { signal?: AbortSignal }): Promise<issueShapes.MorningDigest> => this.call<issueShapes.MorningDigest>("issue.digest.get", "/api/v1/issue/digest/get", a, options),
    },
    history: {
      /** One joined read of issues and their real sessions, including explicit missing records. */
      list: (options?: { signal?: AbortSignal }): Promise<issueShapes.IssueHistory[]> => this.call<issueShapes.IssueHistory[]>("issue.history.list", "/api/v1/issue/history/list", undefined, options),
    },
    retro: {
      /** Deterministic issue cycle-time and retro analytics for a time window. */
      get: (a: coreShapes.IssueRetroGetInput, options?: { signal?: AbortSignal }): Promise<coreShapes.IssueRetroReport> => this.call<coreShapes.IssueRetroReport>("issue.retro.get", "/api/v1/issue/retro/get", a, options),
    },
    run: {
      list: (a: issueShapes.IssueRunListInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.Run[]> => this.call<sessionShapes.Run[]>("issue.run.list", "/api/v1/issue/run/list", a, options),
    },
    status: {
      /** Moving an issue is what it does, by where it stands: todo sends it out (or waits for room), or back from review is another round (the words are the findings. */
      update: (a: issueShapes.IssueStatusUpdateInput, options?: { signal?: AbortSignal }): Promise<issueShapes.AppliedIssue> => this.call<issueShapes.AppliedIssue>("issue.status.update", "/api/v1/issue/status/update", a, options),
      /** What issue.status.update would do with the same body, refused as it would be; nothing changes. */
      previewUpdate: (a: issueShapes.IssueStatusUpdateInput, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("issue.status.previewUpdate", "/api/v1/issue/status/previewUpdate", a, options),
    },
    timeline: {
      /** The issue's milestones, newest first, and what all its runs cost. */
      get: (a: issueShapes.IssueTimelineGetInput, options?: { signal?: AbortSignal }): Promise<issueShapes.IssueTimeline> => this.call<issueShapes.IssueTimeline>("issue.timeline.get", "/api/v1/issue/timeline/get", a, options),
    },
    triage: {
      /** Pending backlog triage suggestions awaiting explicit user confirmation. */
      list: (options?: { signal?: AbortSignal }): Promise<issueShapes.BacklogTriageSuggestion[]> => this.call<issueShapes.BacklogTriageSuggestion[]>("issue.triage.list", "/api/v1/issue/triage/list", undefined, options),
      /** Proposes a non-destructive triage suggestion for a backlog issue without overwriting its fields. */
      suggest: (a: issueShapes.BacklogTriageSuggestInput, options?: { signal?: AbortSignal }): Promise<issueShapes.BacklogTriageSuggestion> => this.call<issueShapes.BacklogTriageSuggestion>("issue.triage.suggest", "/api/v1/issue/triage/suggest", a, options),
      /** Applies a pending backlog triage suggestion after explicit user click/confirmation. */
      confirm: (a: issueShapes.BacklogTriageConfirmInput, options?: { signal?: AbortSignal }): Promise<issueShapes.AppliedIssue> => this.call<issueShapes.AppliedIssue>("issue.triage.confirm", "/api/v1/issue/triage/confirm", a, options),
      /** Dismisses a pending backlog triage suggestion without modifying the issue. */
      dismiss: (a: issueShapes.BacklogTriageDismissInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("issue.triage.dismiss", "/api/v1/issue/triage/dismiss", a, options),
    },
  };

  readonly library = {
    item: {
      /** Newest first. */
      list: (a: mediaShapes.LibraryListRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.LibraryItems> => this.call<mediaShapes.LibraryItems>("library.item.list", "/api/v1/library/item/list", a, options),
      add: (a: mediaShapes.LibraryAddRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.LibraryItem> => this.call<mediaShapes.LibraryItem>("library.item.add", "/api/v1/library/item/add", a, options),
      /** Only the item goes: a message that has the file still opens it. */
      delete: (a: mediaShapes.LibraryItemDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("library.item.delete", "/api/v1/library/item/delete", a, options),
      previewDelete: (a: mediaShapes.LibraryItemDeleteInput, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("library.item.previewDelete", "/api/v1/library/item/previewDelete", a, options),
    },
  };

  readonly machine = {
    list: (options?: { signal?: AbortSignal }): Promise<machineShapes.MachineInfo[]> => this.call<machineShapes.MachineInfo[]>("machine.list", "/api/v1/machine/list", undefined, options),
  };

  readonly media = {
    audio: {
      resume: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaAudioJob> => this.call<mediaShapes.MediaAudioJob>("media.audio.resume", "/api/v1/media/audio/resume", a, options),
      previewCleanup: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("media.audio.previewCleanup", "/api/v1/media/audio/previewCleanup", a, options),
      cleanup: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaAudioJob> => this.call<mediaShapes.MediaAudioJob>("media.audio.cleanup", "/api/v1/media/audio/cleanup", a, options),
    },
    clone: {
      create: (a: mediaShapes.MediaCloneRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaAudioJob> => this.call<mediaShapes.MediaAudioJob>("media.clone.create", "/api/v1/media/clone/create", a, options),
    },
    dialogue: {
      create: (a: mediaShapes.MediaSpeakersRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaAudioJob> => this.call<mediaShapes.MediaAudioJob>("media.dialogue.create", "/api/v1/media/dialogue/create", a, options),
    },
    image: {
      create: (a: mediaShapes.MediaImageRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaImageJob> => this.call<mediaShapes.MediaImageJob>("media.image.create", "/api/v1/media/image/create", a, options),
    },
    input: {
      create: (a: mediaShapes.MediaInputRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaInput> => this.call<mediaShapes.MediaInput>("media.input.create", "/api/v1/media/input/create", a, options),
      /** A kept attachment (a library item) taken as an input, checked as an upload is. */
      adopt: (a: mediaShapes.MediaInputAdoptInput, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaInput> => this.call<mediaShapes.MediaInput>("media.input.adopt", "/api/v1/media/input/adopt", a, options),
      list: (options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaInput[]> => this.call<mediaShapes.MediaInput[]>("media.input.list", "/api/v1/media/input/list", undefined, options),
      delete: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("media.input.delete", "/api/v1/media/input/delete", a, options),
      previewDelete: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("media.input.previewDelete", "/api/v1/media/input/previewDelete", a, options),
    },
    job: {
      get: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaJob> => this.call<mediaShapes.MediaJob>("media.job.get", "/api/v1/media/job/get", a, options),
      cancel: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaJob> => this.call<mediaShapes.MediaJob>("media.job.cancel", "/api/v1/media/job/cancel", a, options),
      previewRelease: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("media.job.previewRelease", "/api/v1/media/job/previewRelease", a, options),
      release: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaJob> => this.call<mediaShapes.MediaJob>("media.job.release", "/api/v1/media/job/release", a, options),
      download: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaJob> => this.call<mediaShapes.MediaJob>("media.job.download", "/api/v1/media/job/download", a, options),
      list: (options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaJob[]> => this.call<mediaShapes.MediaJob[]>("media.job.list", "/api/v1/media/job/list", undefined, options),
    },
    speech: {
      create: (a: mediaShapes.MediaSpeechRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaSpeechJob> => this.call<mediaShapes.MediaSpeechJob>("media.speech.create", "/api/v1/media/speech/create", a, options),
      resume: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaSpeechJob> => this.call<mediaShapes.MediaSpeechJob>("media.speech.resume", "/api/v1/media/speech/resume", a, options),
    },
    transcription: {
      create: (a: mediaShapes.MediaTranscriptionRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaAudioJob> => this.call<mediaShapes.MediaAudioJob>("media.transcription.create", "/api/v1/media/transcription/create", a, options),
    },
    understanding: {
      create: (a: mediaShapes.MediaUnderstandingRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaUnderstandingJob> => this.call<mediaShapes.MediaUnderstandingJob>("media.understanding.create", "/api/v1/media/understanding/create", a, options),
      authorize: (a: mediaShapes.MediaUnderstandingAuthorizationRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaUnderstandingJob> => this.call<mediaShapes.MediaUnderstandingJob>("media.understanding.authorize", "/api/v1/media/understanding/authorize", a, options),
      start: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaUnderstandingJob> => this.call<mediaShapes.MediaUnderstandingJob>("media.understanding.start", "/api/v1/media/understanding/start", a, options),
      cleanup: (a: mediaShapes.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaUnderstandingJob> => this.call<mediaShapes.MediaUnderstandingJob>("media.understanding.cleanup", "/api/v1/media/understanding/cleanup", a, options),
    },
    voiceDesign: {
      create: (a: mediaShapes.MediaVoiceDesignRequest, options?: { signal?: AbortSignal }): Promise<mediaShapes.MediaAudioJob> => this.call<mediaShapes.MediaAudioJob>("media.voiceDesign.create", "/api/v1/media/voiceDesign/create", a, options),
    },
  };

  readonly memory = {
    /** An agent's memories from the database and its configured sources. */
    list: (a: memoryShapes.MemoryListInput, options?: { signal?: AbortSignal }): Promise<memoryShapes.MemoryList> => this.call<memoryShapes.MemoryList>("memory.list", "/api/v1/memory/list", a, options),
    /** What the agent would recall for this repo and input. */
    recall: (a: memoryShapes.MemoryRecallInput, options?: { signal?: AbortSignal }): Promise<memoryShapes.RecallPreview> => this.call<memoryShapes.RecallPreview>("memory.recall", "/api/v1/memory/recall", a, options),
    create: (a: memoryShapes.MemoryCreateInput, options?: { signal?: AbortSignal }): Promise<memoryShapes.Memory> => this.call<memoryShapes.Memory>("memory.create", "/api/v1/memory/create", a, options),
    /** Memories whose words match, from every source the agent has; none named is every profile's. */
    search: (a: memoryShapes.MemorySearchInput, options?: { signal?: AbortSignal }): Promise<memoryShapes.MemorySearch> => this.call<memoryShapes.MemorySearch>("memory.search", "/api/v1/memory/search", a, options),
    delete: (a: memoryShapes.MemoryDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("memory.delete", "/api/v1/memory/delete", a, options),
    /** What delete would do, refused as it would be; nothing changes. */
    previewDelete: (a: memoryShapes.MemoryDeleteInput, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("memory.previewDelete", "/api/v1/memory/previewDelete", a, options),
  };

  readonly note = {
    /** Notes filtered by channel, issue, noteType, or parentId, newest first. */
    list: (a: noteShapes.NoteListRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.Note[]> => this.call<noteShapes.Note[]>("note.list", "/api/v1/note/list", a, options),
    get: (a: noteShapes.NoteGetInput, options?: { signal?: AbortSignal }): Promise<noteShapes.Note> => this.call<noteShapes.Note>("note.get", "/api/v1/note/get", a, options),
    /** Creates a new directory-backed note seeded with starter files for its `noteType`. */
    create: (a: noteShapes.NoteRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.Note> => this.call<noteShapes.Note>("note.create", "/api/v1/note/create", a, options),
    /** Updates a note's title, parent, sort order, or linked issue. */
    update: (a: noteShapes.NoteUpdateRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.Note> => this.call<noteShapes.Note>("note.update", "/api/v1/note/update", a, options),
    delete: (a: noteShapes.NoteDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("note.delete", "/api/v1/note/delete", a, options),
    previewDelete: (a: noteShapes.NoteDeleteInput, options?: { signal?: AbortSignal }): Promise<commonShapes.Preview> => this.call<commonShapes.Preview>("note.previewDelete", "/api/v1/note/previewDelete", a, options),
    annotation: {
      /** Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row. */
      upsert: (a: noteShapes.NoteAnnotationUpsertRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteAnnotationMutationResult> => this.call<noteShapes.NoteAnnotationMutationResult>("note.annotation.upsert", "/api/v1/note/annotation/upsert", a, options),
      /** Deletes a non-destructive `MediaAnnotation` from a `doc` media/compare block or `media` note. */
      delete: (a: noteShapes.NoteAnnotationDeleteRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteAnnotationMutationResult> => this.call<noteShapes.NoteAnnotationMutationResult>("note.annotation.delete", "/api/v1/note/annotation/delete", a, options),
    },
    asset: {
      /** Imports an image into `asset/` from local path, attachment, media job, or safe URL. */
      import: (a: noteShapes.NoteAssetImportRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteAssetImportResult> => this.call<noteShapes.NoteAssetImportResult>("note.asset.import", "/api/v1/note/asset/import", a, options),
    },
    base: {
      /** Projects a filtered, sorted, grouped, and summarized Multi-Dimensional Base sheet. */
      view: (a: noteShapes.BaseViewRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.BaseViewSnapshot> => this.call<noteShapes.BaseViewSnapshot>("note.base.view", "/api/v1/note/base/view", a, options),
      /** Inserts or updates a row in a `base` note sheet. */
      upsertRow: (a: noteShapes.BaseUpsertRowRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.BaseViewSnapshot> => this.call<noteShapes.BaseViewSnapshot>("note.base.upsertRow", "/api/v1/note/base/upsertRow", a, options),
      /** Creates a Base note with template, decoration, sheets, and backing row pages. */
      create: (a: noteShapes.BaseCreateRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.BaseCreateResult> => this.call<noteShapes.BaseCreateResult>("note.base.create", "/api/v1/note/base/create", a, options),
      /** Mutates Base sheet columns and schema constraints atomically. */
      mutateColumn: (a: noteShapes.BaseColumnMutateRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.BaseViewSnapshot> => this.call<noteShapes.BaseViewSnapshot>("note.base.mutateColumn", "/api/v1/note/base/mutateColumn", a, options),
      /** Mutates Base sheet views, filters, sorts, gallery config, or decoration. */
      mutateView: (a: noteShapes.BaseViewMutateRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.BaseViewSnapshot> => this.call<noteShapes.BaseViewSnapshot>("note.base.mutateView", "/api/v1/note/base/mutateView", a, options),
      /** Mutates Base rows (upsert, delete, reorder) with schema validation and Row=Page lifecycle. */
      mutateRow: (a: noteShapes.BaseRowMutateRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.BaseViewSnapshot> => this.call<noteShapes.BaseViewSnapshot>("note.base.mutateRow", "/api/v1/note/base/mutateRow", a, options),
      /** Runs an Agent Action column across selected or pending rows of a `base` note sheet. */
      runAgentColumn: (a: noteShapes.BaseRunAgentColumnRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.BaseRunAgentColumnResult> => this.call<noteShapes.BaseRunAgentColumnResult>("note.base.runAgentColumn", "/api/v1/note/base/runAgentColumn", a, options),
      /** Bidirectionally syncs `MediaAnnotation` pins in a `doc` note with an embedded `base` review checklist (creating one when absent). */
      syncReview: (a: noteShapes.NoteReviewSyncRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteReviewSyncResult> => this.call<noteShapes.NoteReviewSyncResult>("note.base.syncReview", "/api/v1/note/base/syncReview", a, options),
    },
    collab: {
      /** Export incremental Loro CRDT updates (or full snapshot) relative to a client VersionVector. */
      export: (a: noteShapes.NoteCollabExportRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteCollabExportResult> => this.call<noteShapes.NoteCollabExportResult>("note.collab.export", "/api/v1/note/collab/export", a, options),
      /** Import incremental Loro CRDT updates (or snapshot) into a note and optionally return missing server updates. */
      import: (a: noteShapes.NoteCollabImportRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteCollabImportResult> => this.call<noteShapes.NoteCollabImportResult>("note.collab.import", "/api/v1/note/collab/import", a, options),
    },
    content: {
      /** Reads the note's primary entry file content (optionally at a historical immutable snapshot version). */
      get: (a: noteShapes.NoteReadRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteContent> => this.call<noteShapes.NoteContent>("note.content.get", "/api/v1/note/content/get", a, options),
    },
    cover: {
      /** Saves or clears a note cover image (`asset/cover.<ext>` or derived capture). */
      set: (a: noteShapes.NoteCoverSetRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteCover | null> => this.call<noteShapes.NoteCover | null>("note.cover.set", "/api/v1/note/cover/set", a, options),
    },
    doc: {
      /** Projects a `doc` note's blocks, slide count, word count, and extracted links. */
      view: (a: noteShapes.NoteDocViewRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.DocView> => this.call<noteShapes.DocView>("note.doc.view", "/api/v1/note/doc/view", a, options),
      /** Appends a DocBlock to a `doc` note cleanly via Loro CRDT. */
      appendBlock: (a: noteShapes.NoteDocAppendBlockRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.DocView> => this.call<noteShapes.DocView>("note.doc.appendBlock", "/api/v1/note/doc/appendBlock", a, options),
      /** Applies incremental `DocMutationOp`s to a `doc` note cleanly via Loro CRDT. */
      applyOps: (a: noteShapes.NoteDocApplyOpsRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.DocView> => this.call<noteShapes.DocView>("note.doc.applyOps", "/api/v1/note/doc/applyOps", a, options),
    },
    embed: {
      /** Unfurls external URL metadata (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web). */
      unfurl: (a: noteShapes.NoteEmbedUnfurlRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.EmbedMeta> => this.call<noteShapes.EmbedMeta>("note.embed.unfurl", "/api/v1/note/embed/unfurl", a, options),
    },
    export: {
      /** Exports a `doc` note to a publication-grade vector PDF via Typst. */
      pdf: (a: noteShapes.NoteExportPdfRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteExportPdfResult> => this.call<noteShapes.NoteExportPdfResult>("note.export.pdf", "/api/v1/note/export/pdf", a, options),
    },
    file: {
      /** Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory. */
      list: (a: noteShapes.NoteFileListRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteFileListResult> => this.call<noteShapes.NoteFileListResult>("note.file.list", "/api/v1/note/file/list", a, options),
      /** Reads one file by relative path inside a note directory (or historical version snapshot). */
      get: (a: noteShapes.NoteFileGetRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteFileContent> => this.call<noteShapes.NoteFileContent>("note.file.get", "/api/v1/note/file/get", a, options),
      /** Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync. */
      write: (a: noteShapes.NoteFileWriteRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteFileWriteResult> => this.call<noteShapes.NoteFileWriteResult>("note.file.write", "/api/v1/note/file/write", a, options),
      /** Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync. */
      delete: (a: noteShapes.NoteFileDeleteRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteFileDeleteResult> => this.call<noteShapes.NoteFileDeleteResult>("note.file.delete", "/api/v1/note/file/delete", a, options),
    },
    history: {
      /** Collaborative commit history timeline, newest first. */
      list: (a: noteShapes.NoteHistoryListRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteHistoryEntry[]> => this.call<noteShapes.NoteHistoryEntry[]>("note.history.list", "/api/v1/note/history/list", a, options),
      /** Read-only snapshot projection at the requested Loro frontiers. */
      preview: (a: noteShapes.NoteHistoryPreviewRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteHistoryPreviewResult> => this.call<noteShapes.NoteHistoryPreviewResult>("note.history.preview", "/api/v1/note/history/preview", a, options),
      /** Restore a note to the snapshot at the requested Loro frontiers as a new commit. */
      restore: (a: noteShapes.NoteHistoryRestoreRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.Note> => this.call<noteShapes.Note>("note.history.restore", "/api/v1/note/history/restore", a, options),
      /** Fork a new note starting from the snapshot at the requested Loro frontiers. */
      fork: (a: noteShapes.NoteHistoryForkRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.Note> => this.call<noteShapes.Note>("note.history.fork", "/api/v1/note/history/fork", a, options),
      /** Selectively undo commits matching one origin while preserving concurrent edits from other actors. */
      undoOrigin: (a: noteShapes.NoteHistoryUndoOriginRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.Note> => this.call<noteShapes.Note>("note.history.undoOrigin", "/api/v1/note/history/undoOrigin", a, options),
      /** Compact old operation history into a shallow snapshot while keeping current state intact. */
      compact: (a: noteShapes.NoteHistoryCompactRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.Note> => this.call<noteShapes.Note>("note.history.compact", "/api/v1/note/history/compact", a, options),
    },
    link: {
      /** Lists outgoing `[[note:...]]`/`[[issue:...]]` links and backlinks for an entity. */
      list: (a: noteShapes.EntityLinkListRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.EntityLinkListResult> => this.call<noteShapes.EntityLinkListResult>("note.link.list", "/api/v1/note/link/list", a, options),
    },
    presence: {
      /** Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite. */
      update: (a: noteShapes.NotePresenceUpdateRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("note.presence.update", "/api/v1/note/presence/update", a, options),
    },
    suggestion: {
      /** The open and resolved suggestions on a note, oldest first. */
      list: (a: noteShapes.NoteSuggestionListInput, options?: { signal?: AbortSignal }): Promise<noteShapes.Suggestion[]> => this.call<noteShapes.Suggestion[]>("note.suggestion.list", "/api/v1/note/suggestion/list", a, options),
      /** A proposed edit to a file or structured target inside a note directory. */
      create: (a: noteShapes.NoteSuggestionCreateInput, options?: { signal?: AbortSignal }): Promise<noteShapes.Suggestion> => this.call<noteShapes.Suggestion>("note.suggestion.create", "/api/v1/note/suggestion/create", a, options),
      /** Accepts a pending suggestion and applies it to the note directory and collab state. */
      accept: (a: noteShapes.NoteSuggestionAcceptInput, options?: { signal?: AbortSignal }): Promise<noteShapes.Suggestion> => this.call<noteShapes.Suggestion>("note.suggestion.accept", "/api/v1/note/suggestion/accept", a, options),
      reject: (a: noteShapes.NoteSuggestionAcceptInput, options?: { signal?: AbortSignal }): Promise<noteShapes.Suggestion> => this.call<noteShapes.Suggestion>("note.suggestion.reject", "/api/v1/note/suggestion/reject", a, options),
    },
    tree: {
      /** Moves a note within the page tree hierarchy (enforcing cycle protection). */
      move: (a: noteShapes.NoteTreeMoveRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.Note> => this.call<noteShapes.Note>("note.tree.move", "/api/v1/note/tree/move", a, options),
    },
    type: {
      /** All 4 consolidated note primitives (`doc`, `base`, `canvas`, `media`). */
      list: (options?: { signal?: AbortSignal }): Promise<noteShapes.NoteTypeInfo[]> => this.call<noteShapes.NoteTypeInfo[]>("note.type.list", "/api/v1/note/type/list", undefined, options),
      /** A note primitive's SKILL.md guide or one of its named reference chapters. */
      read: (a: noteShapes.NoteTypeReadRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.NoteTypeGuide> => this.call<noteShapes.NoteTypeGuide>("note.type.read", "/api/v1/note/type/read", a, options),
    },
    version: {
      /** Cuts a new immutable directory snapshot version over the latest state. */
      create: (a: noteShapes.NoteVersionRequest, options?: { signal?: AbortSignal }): Promise<noteShapes.Note> => this.call<noteShapes.Note>("note.version.create", "/api/v1/note/version/create", a, options),
    },
  };

  readonly provider = {
    get: (options?: { signal?: AbortSignal }): Promise<providerShapes.ProviderStatus> => this.call<providerShapes.ProviderStatus>("provider.get", "/api/v1/provider/get", undefined, options),
    update: (a: providerShapes.ProviderUpdate, options?: { signal?: AbortSignal }): Promise<providerShapes.ProviderStatus> => this.call<providerShapes.ProviderStatus>("provider.update", "/api/v1/provider/update", a, options),
    verify: (a: providerShapes.ProviderVerifyRequest, options?: { signal?: AbortSignal }): Promise<providerShapes.ProviderStatus> => this.call<providerShapes.ProviderStatus>("provider.verify", "/api/v1/provider/verify", a, options),
    voice: {
      list: (a: providerShapes.ProviderVoiceRequest, options?: { signal?: AbortSignal }): Promise<providerShapes.ProviderVoiceListing> => this.call<providerShapes.ProviderVoiceListing>("provider.voice.list", "/api/v1/provider/voice/list", a, options),
    },
  };

  readonly remote = {
    status: (options?: { signal?: AbortSignal }): Promise<remoteShapes.RemoteStatus> => this.call<remoteShapes.RemoteStatus>("remote.status", "/api/v1/remote/status", undefined, options),
    enable: (a: remoteShapes.RemoteEnableRequest, options?: { signal?: AbortSignal }): Promise<remoteShapes.RemoteStatus> => this.call<remoteShapes.RemoteStatus>("remote.enable", "/api/v1/remote/enable", a, options),
    disable: (options?: { signal?: AbortSignal }): Promise<remoteShapes.RemoteStatus> => this.call<remoteShapes.RemoteStatus>("remote.disable", "/api/v1/remote/disable", undefined, options),
    whoami: (options?: { signal?: AbortSignal }): Promise<remoteShapes.RemoteWhoami> => this.call<remoteShapes.RemoteWhoami>("remote.whoami", "/api/v1/remote/whoami", undefined, options),
    device: {
      revoke: (a: remoteShapes.RemoteDeviceRevokeRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("remote.device.revoke", "/api/v1/remote/device/revoke", a, options),
    },
    pair: {
      create: (options?: { signal?: AbortSignal }): Promise<remoteShapes.RemotePairCode> => this.call<remoteShapes.RemotePairCode>("remote.pair.create", "/api/v1/remote/pair/create", undefined, options),
      exchange: (a: remoteShapes.RemotePairExchangeRequest, options?: { signal?: AbortSignal }): Promise<remoteShapes.RemotePairExchangeResult> => this.call<remoteShapes.RemotePairExchangeResult>("remote.pair.exchange", "/api/v1/remote/pair/exchange", a, options),
    },
  };

  readonly repo = {
    list: (options?: { signal?: AbortSignal }): Promise<repoShapes.RepoSummary[]> => this.call<repoShapes.RepoSummary[]>("repo.list", "/api/v1/repo/list", undefined, options),
    /** The first thing Create would refuse in this repo, without making it. */
    validate: (a: repoShapes.NewRepo, options?: { signal?: AbortSignal }): Promise<commonShapes.Validation> => this.call<commonShapes.Validation>("repo.validate", "/api/v1/repo/validate", a, options),
    create: (a: repoShapes.NewRepo, options?: { signal?: AbortSignal }): Promise<repoShapes.RepoSummary> => this.call<repoShapes.RepoSummary>("repo.create", "/api/v1/repo/create", a, options),
    mount: (a: repoShapes.MountRepo, options?: { signal?: AbortSignal }): Promise<repoShapes.RepoSummary> => this.call<repoShapes.RepoSummary>("repo.mount", "/api/v1/repo/mount", a, options),
    unmount: (a: repoShapes.RepoUnmountInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("repo.unmount", "/api/v1/repo/unmount", a, options),
    activity: {
      get: (a: repoShapes.RepoActivityGetInput, options?: { signal?: AbortSignal }): Promise<repoShapes.RepoActivity> => this.call<repoShapes.RepoActivity>("repo.activity.get", "/api/v1/repo/activity/get", a, options),
    },
    language: {
      list: (a: repoShapes.RepoLanguageListInput, options?: { signal?: AbortSignal }): Promise<repoShapes.RepoLanguages> => this.call<repoShapes.RepoLanguages>("repo.language.list", "/api/v1/repo/language/list", a, options),
    },
    pr: {
      submit: (a: repoShapes.SubmitBranch, options?: { signal?: AbortSignal }): Promise<repoShapes.BranchPublication> => this.call<repoShapes.BranchPublication>("repo.pr.submit", "/api/v1/repo/pr/submit", a, options),
    },
    template: {
      list: (a: repoShapes.RepoTemplateListInput, options?: { signal?: AbortSignal }): Promise<repoShapes.RepoTemplates> => this.call<repoShapes.RepoTemplates>("repo.template.list", "/api/v1/repo/template/list", a, options),
    },
  };

  readonly runtime = {
    list: (options?: { signal?: AbortSignal }): Promise<runtimeShapes.RuntimeInfo[]> => this.call<runtimeShapes.RuntimeInfo[]>("runtime.list", "/api/v1/runtime/list", undefined, options),
    refresh: (a: runtimeShapes.RuntimeRefreshInput, options?: { signal?: AbortSignal }): Promise<runtimeShapes.RuntimeInfo> => this.call<runtimeShapes.RuntimeInfo>("runtime.refresh", "/api/v1/runtime/refresh", a, options),
    mcp: {
      list: (a: runtimeShapes.McpListInput, options?: { signal?: AbortSignal }): Promise<runtimeShapes.McpListResult> => this.call<runtimeShapes.McpListResult>("runtime.mcp.list", "/api/v1/runtime/mcp/list", a, options),
      install: (a: runtimeShapes.McpInstallInput, options?: { signal?: AbortSignal }): Promise<runtimeShapes.McpHostInfo> => this.call<runtimeShapes.McpHostInfo>("runtime.mcp.install", "/api/v1/runtime/mcp/install", a, options),
      uninstall: (a: runtimeShapes.McpUninstallInput, options?: { signal?: AbortSignal }): Promise<runtimeShapes.McpHostInfo> => this.call<runtimeShapes.McpHostInfo>("runtime.mcp.uninstall", "/api/v1/runtime/mcp/uninstall", a, options),
    },
    mcpServer: {
      list: (a: runtimeShapes.McpServerListInput, options?: { signal?: AbortSignal }): Promise<runtimeShapes.McpServerListResult> => this.call<runtimeShapes.McpServerListResult>("runtime.mcpServer.list", "/api/v1/runtime/mcpServer/list", a, options),
      save: (a: runtimeShapes.McpServerSaveInput, options?: { signal?: AbortSignal }): Promise<runtimeShapes.McpServerListResult> => this.call<runtimeShapes.McpServerListResult>("runtime.mcpServer.save", "/api/v1/runtime/mcpServer/save", a, options),
      toggle: (a: runtimeShapes.McpServerToggleInput, options?: { signal?: AbortSignal }): Promise<runtimeShapes.McpServerListResult> => this.call<runtimeShapes.McpServerListResult>("runtime.mcpServer.toggle", "/api/v1/runtime/mcpServer/toggle", a, options),
      remove: (a: runtimeShapes.McpServerRemoveInput, options?: { signal?: AbortSignal }): Promise<runtimeShapes.McpServerListResult> => this.call<runtimeShapes.McpServerListResult>("runtime.mcpServer.remove", "/api/v1/runtime/mcpServer/remove", a, options),
    },
    setting: {
      update: (a: runtimeShapes.RuntimeSettingUpdateInput, options?: { signal?: AbortSignal }): Promise<runtimeShapes.RuntimeInfo> => this.call<runtimeShapes.RuntimeInfo>("runtime.setting.update", "/api/v1/runtime/setting/update", a, options),
    },
  };

  readonly server = {
    health: {
      get: (options?: { signal?: AbortSignal }): Promise<coreShapes.Health> => this.call<coreShapes.Health>("server.health.get", "/api/v1/server/health/get", undefined, options),
    },
  };

  readonly session = {
    /** Stops a session's turn; it stays, and a comment starts the next. */
    stop: (a: sessionShapes.SessionStopInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("session.stop", "/api/v1/session/stop", a, options),
    list: (a: sessionShapes.SessionListInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.Session[]> => this.call<sessionShapes.Session[]>("session.list", "/api/v1/session/list", a, options),
    get: (a: sessionShapes.SessionGetInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.Session> => this.call<sessionShapes.Session>("session.get", "/api/v1/session/get", a, options),
    openWorkspace: (a: sessionShapes.SessionOpenWorkspaceInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.SessionWorkspace> => this.call<sessionShapes.SessionWorkspace>("session.openWorkspace", "/api/v1/session/openWorkspace", a, options),
    /** Closes a direct workspace chat session, aborting any running turn without touching the project directory. */
    closeWorkspace: (a: sessionShapes.SessionCloseWorkspaceInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("session.closeWorkspace", "/api/v1/session/closeWorkspace", a, options),
    /** Starts a turn when idle; steers the current turn when working. */
    send: (a: sessionShapes.SessionSendInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.Session> => this.call<sessionShapes.Session>("session.send", "/api/v1/session/send", a, options),
    respondPermission: (a: sessionShapes.SessionRespondPermissionInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("session.respondPermission", "/api/v1/session/respondPermission", a, options),
    respondInteraction: (a: sessionShapes.SessionRespondInteractionInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("session.respondInteraction", "/api/v1/session/respondInteraction", a, options),
    setConfig: (a: sessionShapes.SessionSetConfigInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.SessionWorkspace> => this.call<sessionShapes.SessionWorkspace>("session.setConfig", "/api/v1/session/setConfig", a, options),
    childTranscript: (a: sessionShapes.SessionChildTranscriptInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.SessionChildTranscript> => this.call<sessionShapes.SessionChildTranscript>("session.childTranscript", "/api/v1/session/childTranscript", a, options),
    /** Manually triggers context compaction for a durable or runtime session. */
    compact: (a: sessionShapes.SessionCompactInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.SessionCompactResult> => this.call<sessionShapes.SessionCompactResult>("session.compact", "/api/v1/session/compact", a, options),
    /** Executes a durable CodeMode JavaScript script in the session's tool context. */
    runCode: (a: sessionShapes.SessionRunCodeInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.SessionRunCodeResult> => this.call<sessionShapes.SessionRunCodeResult>("session.runCode", "/api/v1/session/runCode", a, options),
    approval: {
      /** Lists pending durable tool approvals for a session. */
      list: (a: sessionShapes.SessionApprovalListInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.SessionApproval[]> => this.call<sessionShapes.SessionApproval[]>("session.approval.list", "/api/v1/session/approval/list", a, options),
      /** Approves or rejects a pending durable tool approval for a session. */
      resolve: (a: sessionShapes.SessionApprovalResolveInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("session.approval.resolve", "/api/v1/session/approval/resolve", a, options),
    },
    eval: {
      /** Saves the turn begun at a step of a session's log as an eval case with expected behavior. */
      create: (a: sessionShapes.SessionEvalRequest, options?: { signal?: AbortSignal }): Promise<sessionShapes.SessionEval> => this.call<sessionShapes.SessionEval>("session.eval.create", "/api/v1/session/eval/create", a, options),
    },
    event: {
      /** Its log, oldest first. `run` narrows to one run; cursor fields page history. */
      list: (a: sessionShapes.SessionEventListInput, options?: { signal?: AbortSignal }): Promise<sessionShapes.SessionEventPage> => this.call<sessionShapes.SessionEventPage>("session.event.list", "/api/v1/session/event/list", a, options),
    },
  };

  readonly setting = {
    get: (options?: { signal?: AbortSignal }): Promise<settingShapes.SettingsStatus> => this.call<settingShapes.SettingsStatus>("setting.get", "/api/v1/setting/get", undefined, options),
    /** The first thing Save would refuse in these settings, without saving them. */
    validate: (a: settingShapes.SettingsUpdate, options?: { signal?: AbortSignal }): Promise<commonShapes.Validation> => this.call<commonShapes.Validation>("setting.validate", "/api/v1/setting/validate", a, options),
    update: (a: settingShapes.SettingsUpdate, options?: { signal?: AbortSignal }): Promise<settingShapes.SettingsStatus> => this.call<settingShapes.SettingsStatus>("setting.update", "/api/v1/setting/update", a, options),
  };

  readonly skill = {
    list: (options?: { signal?: AbortSignal }): Promise<agentShapes.Skill[]> => this.call<agentShapes.Skill[]>("skill.list", "/api/v1/skill/list", undefined, options),
    /** Create allocates an identity; callers with an existing identity use save. */
    create: (a: agentShapes.Skill, options?: { signal?: AbortSignal }): Promise<agentShapes.Skill> => this.call<agentShapes.Skill>("skill.create", "/api/v1/skill/create", a, options),
    update: (a: agentShapes.Skill, options?: { signal?: AbortSignal }): Promise<agentShapes.Skill> => this.call<agentShapes.Skill>("skill.update", "/api/v1/skill/update", a, options),
    delete: (a: agentShapes.SkillDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call<void>("skill.delete", "/api/v1/skill/delete", a, options),
  };

  readonly voice = {
    moss: {
      /** Whether MOSS Live takes the key: a session is attached and closed again, nothing is said. */
      verify: (options?: { signal?: AbortSignal }): Promise<commonShapes.Validation> => this.call<commonShapes.Validation>("voice.moss.verify", "/api/v1/voice/moss/verify", undefined, options),
    },
  };
}
