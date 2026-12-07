// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import type { OpTypes } from "./endpoints.gen";
import type * as T from "./shapes.gen";

/** Every op as a method, grouped by module and noun: `api.issue.status.update({ id, status })`. How a call is made is
 * the subclass's (`VibeValleyApi` in client.ts). */
export abstract class VibeValleyApiMethods {
  protected abstract call<O extends keyof OpTypes>(op: O, input: OpTypes[O]["input"], options?: { signal?: AbortSignal }): Promise<OpTypes[O]["result"]>;

  readonly agent = {
    list: (options?: { signal?: AbortSignal }): Promise<T.Agent[]> => this.call("agent.list", undefined, options),
    /** The issues of each profile as it would be dispatched now; a draft not saved yet too. */
    validate: (a: T.AgentValidateRequest, options?: { signal?: AbortSignal }): Promise<T.AgentValidation[]> => this.call("agent.validate", a, options),
    /** Create allocates an identity; callers with an existing identity use save. */
    create: (a: T.Agent, options?: { signal?: AbortSignal }): Promise<T.Agent> => this.call("agent.create", a, options),
    update: (a: T.Agent, options?: { signal?: AbortSignal }): Promise<T.Agent> => this.call("agent.update", a, options),
    /** Idempotently register or update an external coding agent teammate with a W-XX code. */
    register: (a: T.AgentRegisterInput, options?: { signal?: AbortSignal }): Promise<T.Agent> => this.call("agent.register", a, options),
    delete: (a: T.AgentDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("agent.delete", a, options),
    /** What delete would do, refused as it would be; nothing changes. */
    previewDelete: (a: T.AgentDeleteInput, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("agent.previewDelete", a, options),
    template: {
      /** The templates a profile can be installed from: the built-in ones, then those added on this machine. */
      list: (options?: { signal?: AbortSignal }): Promise<T.AgentTemplate[]> => this.call("agent.template.list", undefined, options),
      /** A new profile from a template; installing one again makes another. */
      install: (a: T.AgentTemplateInstallInput, options?: { signal?: AbortSignal }): Promise<T.Agent> => this.call("agent.template.install", a, options),
      /** A profile made again from its template's version now. */
      update: (a: T.AgentTemplateUpdateInput, options?: { signal?: AbortSignal }): Promise<T.Agent> => this.call("agent.template.update", a, options),
      /** A template folder on this machine copied in beside the built-in ones; nothing is installed. */
      add: (a: T.AgentTemplateAddInput, options?: { signal?: AbortSignal }): Promise<T.AgentTemplate> => this.call("agent.template.add", a, options),
      /** An added template gone; the profiles installed from it stay. */
      delete: (a: T.AgentDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("agent.template.delete", a, options),
    },
  };

  readonly attachment = {
    /** Kept once by its bytes: the same file again is the same attachment. */
    create: (a: T.AttachmentUpload, options?: { signal?: AbortSignal }): Promise<T.Attachment> => this.call("attachment.create", a, options),
    /** Local regular file imported directly into CAS without base64 framing (`Caller::User` only). */
    importPath: (a: T.AttachmentImportPathInput, options?: { signal?: AbortSignal }): Promise<T.Attachment> => this.call("attachment.importPath", a, options),
    /** A kept attachment's file: its absolute path and media type. */
    file: (a: T.AttachmentFileInput, options?: { signal?: AbortSignal }): Promise<T.AttachmentFile> => this.call("attachment.file", a, options),
  };

  readonly channel = {
    create: (a: T.ChannelRequest, options?: { signal?: AbortSignal }): Promise<string> => this.call("channel.create", a, options),
    update: (a: T.ChannelUpdateInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("channel.update", a, options),
    markRead: (a: T.ChannelMarkReadInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("channel.markRead", a, options),
    /** A channel nothing points at any more, with its threads and messages. */
    delete: (a: T.ChannelPinListInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("channel.delete", a, options),
    /** What channel.delete would do, refused as it would be; nothing changes. */
    previewDelete: (a: T.ChannelPinListInput, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("channel.previewDelete", a, options),
    /** The user's read moved back to just before this message. */
    markUnread: (a: T.ChannelMarkUnreadInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("channel.markUnread", a, options),
    /** Every channel and direct channel, the default first. */
    list: (options?: { signal?: AbortSignal }): Promise<T.Channel[]> => this.call("channel.list", undefined, options),
    archive: {
      /** Out of the sidebar and the thread lists (on), or back. its messages and address stay. */
      set: (a: T.OnSet, options?: { signal?: AbortSignal }): Promise<void> => this.call("channel.archive.set", a, options),
    },
    direct: {
      /** The user's direct channel with a helper profile (or another participant), made if there is none: its id. */
      create: (a: T.ChannelDirectCreateInput, options?: { signal?: AbortSignal }): Promise<string> => this.call("channel.direct.create", a, options),
    },
    message: {
      send: (a: T.SayRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call("channel.message.send", a, options),
      /** What deleteTask would do, refused as it would be; nothing changes. */
      list: (a: T.ChannelMessageListInput, options?: { signal?: AbortSignal }): Promise<T.ChatMessage[]> => this.call("channel.message.list", a, options),
      /** The user's own words, changed; nobody is told again. */
      update: (a: T.MessageEdit, options?: { signal?: AbortSignal }): Promise<T.ChatMessage> => this.call("channel.message.update", a, options),
      /** Any message: its words go, its number stays, and what it still had to hand is dropped. */
      delete: (a: T.ChannelMessageDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("channel.message.delete", a, options),
      /** What channel.message.delete would do, refused as it would be; nothing changes. */
      previewDelete: (a: T.ChannelMessageDeleteInput, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("channel.message.previewDelete", a, options),
      search: (a: T.MessageSearch, options?: { signal?: AbortSignal }): Promise<T.MessageHit[]> => this.call("channel.message.search", a, options),
    },
    notify: {
      set: (a: T.NotifyRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call("channel.notify.set", a, options),
    },
    pin: {
      /** The message pinned or not; as it already is, nothing changes. */
      set: (a: T.ChannelPinSetInput, options?: { signal?: AbortSignal }): Promise<T.ChatMessage> => this.call("channel.pin.set", a, options),
      /** A channel's pinned messages, newest pinned first. */
      list: (a: T.ChannelPinListInput, options?: { signal?: AbortSignal }): Promise<T.ChatMessage[]> => this.call("channel.pin.list", a, options),
    },
    reaction: {
      /** The user's reaction on or off; as it already is, nothing changes. */
      set: (a: T.ReactionSet, options?: { signal?: AbortSignal }): Promise<T.ChatMessage> => this.call("channel.reaction.set", a, options),
    },
    thread: {
      /** The thread under a message, made if it has none: its id. requestKey: as IssueRequest's. */
      create: (a: T.ChannelThreadCreateInput, options?: { signal?: AbortSignal }): Promise<string> => this.call("channel.thread.create", a, options),
    },
    unread: {
      /** The places the caller has not read all of, the newest first. */
      list: (options?: { signal?: AbortSignal }): Promise<T.ChannelUnread[]> => this.call("channel.unread.list", undefined, options),
    },
  };

  readonly connector = {
    login: (a: T.ConnectorLoginInput, options?: { signal?: AbortSignal }): Promise<T.ConnectorStatus> => this.call("connector.login", a, options),
    verify: (a: T.ConnectorVerifyInput, options?: { signal?: AbortSignal }): Promise<T.ConnectorStatus> => this.call("connector.verify", a, options),
    logout: (a: T.ConnectorLogoutInput, options?: { signal?: AbortSignal }): Promise<T.ConnectorStatus> => this.call("connector.logout", a, options),
    channel: {
      set: (a: T.ConnectorChannelSetInput, options?: { signal?: AbortSignal }): Promise<T.ConnectorStatus> => this.call("connector.channel.set", a, options),
    },
  };

  readonly cron = {
    create: (a: T.CronRequest, options?: { signal?: AbortSignal }): Promise<T.Cron> => this.call("cron.create", a, options),
    list: (options?: { signal?: AbortSignal }): Promise<T.Cron[]> => this.call("cron.list", undefined, options),
    /** Only what the body gives changes. */
    update: (a: T.CronUpdateInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("cron.update", a, options),
    delete: (a: T.CronDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("cron.delete", a, options),
    /** What delete would do, refused as it would be; nothing changes. */
    previewDelete: (a: T.CronDeleteInput, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("cron.previewDelete", a, options),
  };

  readonly debug = {
    snapshot: (options?: { signal?: AbortSignal }): Promise<T.DebugSnapshot> => this.call("debug.snapshot", undefined, options),
    bundle: {
      export: (options?: { signal?: AbortSignal }): Promise<T.DebugBundleResult> => this.call("debug.bundle.export", undefined, options),
    },
    override: {
      set: (a: T.DebugOverrideConfig, options?: { signal?: AbortSignal }): Promise<T.DebugOverrideConfig> => this.call("debug.override.set", a, options),
    },
    timeline: {
      list: (a: T.DebugTimelineQuery, options?: { signal?: AbortSignal }): Promise<T.DebugTimelinePage> => this.call("debug.timeline.list", a, options),
      clear: (options?: { signal?: AbortSignal }): Promise<void> => this.call("debug.timeline.clear", undefined, options),
    },
    trajectory: {
      list: (options?: { signal?: AbortSignal }): Promise<T.DebugTrajectorySummary[]> => this.call("debug.trajectory.list", undefined, options),
      get: (a: T.DebugTrajectoryGetRequest, options?: { signal?: AbortSignal }): Promise<T.DebugTrajectoryDetail> => this.call("debug.trajectory.get", a, options),
      export: (a: T.DebugTrajectoryExportRequest, options?: { signal?: AbortSignal }): Promise<T.DebugTrajectoryExportResult> => this.call("debug.trajectory.export", a, options),
    },
  };

  readonly entity = {
    link: {
      /** Lists outgoing and incoming canonical `entity_link` edges for any entity. */
      list: (a: T.EntityLinkListRequest, options?: { signal?: AbortSignal }): Promise<T.EntityLinkListResult> => this.call("entity.link.list", a, options),
      /** Explicitly creates or updates a canonical cross-system link edge. */
      upsert: (a: T.EntityLinkUpsertRequest, options?: { signal?: AbortSignal }): Promise<T.EntityLink> => this.call("entity.link.upsert", a, options),
      /** Deletes a cross-system link edge (normalizing symmetric kinds automatically). */
      delete: (a: T.EntityLinkDeleteRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call("entity.link.delete", a, options),
    },
  };

  readonly game = {
    shop: {
      list: (options?: { signal?: AbortSignal }): Promise<T.FarmShopView> => this.call("game.shop.list", undefined, options),
      buy: (a: T.ShopPurchaseRequest, options?: { signal?: AbortSignal }): Promise<T.FarmShopView> => this.call("game.shop.buy", a, options),
    },
  };

  readonly github = {
    get: (options?: { signal?: AbortSignal }): Promise<T.GitHubStatus> => this.call("github.get", undefined, options),
    refresh: (options?: { signal?: AbortSignal }): Promise<T.GitHubStatus> => this.call("github.refresh", undefined, options),
  };

  readonly host = {
    /** What the host is and the settings it keeps. */
    info: (options?: { signal?: AbortSignal }): Promise<T.HostInfo> => this.call("host.info", undefined, options),
    updateState: (options?: { signal?: AbortSignal }): Promise<T.UpdateState> => this.call("host.updateState", undefined, options),
    /** Starts a check in the background and answers with the state it moved to. */
    updateCheck: (options?: { signal?: AbortSignal }): Promise<T.UpdateState> => this.call("host.updateCheck", undefined, options),
    /** Restarts into the downloaded version. */
    updateInstall: (options?: { signal?: AbortSignal }): Promise<void> => this.call("host.updateInstall", undefined, options),
    cliState: (options?: { signal?: AbortSignal }): Promise<T.HostCommandLineState> => this.call("host.cliState", undefined, options),
    cliInstall: (options?: { signal?: AbortSignal }): Promise<T.HostCommandLineState> => this.call("host.cliInstall", undefined, options),
    cliRemove: (options?: { signal?: AbortSignal }): Promise<T.HostCommandLineState> => this.call("host.cliRemove", undefined, options),
    cliReplace: (options?: { signal?: AbortSignal }): Promise<T.HostCommandLineState> => this.call("host.cliReplace", undefined, options),
    font: (a: T.HostFontPayload, options?: { signal?: AbortSignal }): Promise<T.HostFontSettings> => this.call("host.font", a, options),
    notify: (a: T.HostNotifyPayload, options?: { signal?: AbortSignal }): Promise<void> => this.call("host.notify", a, options),
    tray: (a: T.HostTrayPayload, options?: { signal?: AbortSignal }): Promise<void> => this.call("host.tray", a, options),
    locale: (a: T.Locale, options?: { signal?: AbortSignal }): Promise<void> => this.call("host.locale", a, options),
    /** Shows an absolute path in Finder. */
    reveal: (a: string, options?: { signal?: AbortSignal }): Promise<void> => this.call("host.reveal", a, options),
    theme: (a: T.HostThemeChoice, options?: { signal?: AbortSignal }): Promise<void> => this.call("host.theme", a, options),
    motion: (a: T.HostMotionChoice, options?: { signal?: AbortSignal }): Promise<void> => this.call("host.motion", a, options),
    island: (a: T.HostIslandPayload, options?: { signal?: AbortSignal }): Promise<T.HostIslandSettings> => this.call("host.island", a, options),
    /** A terminal pane at `cwd` (a worktree, repo, session's or issue's directory), optionally running `command`. */
    openTerminal: (a: T.HostOpenTerminalPayload, options?: { signal?: AbortSignal }): Promise<T.HostOpenedTerminal> => this.call("host.openTerminal", a, options),
    openUrl: (a: T.HostOpenUrlPayload, options?: { signal?: AbortSignal }): Promise<void> => this.call("host.openUrl", a, options),
    /** An absolute path in the system's default app, or a file of a worktree in the editor. */
    openFile: (a: T.HostOpenFilePayload, options?: { signal?: AbortSignal }): Promise<void> => this.call("host.openFile", a, options),
    /** The native file picker: the chosen file, or null when canceled. */
    pickFile: (options?: { signal?: AbortSignal }): Promise<T.HostLocalFile | null> => this.call("host.pickFile", undefined, options),
    /** The native folder picker: the chosen directory, or null when canceled. */
    pickFolder: (options?: { signal?: AbortSignal }): Promise<T.HostLocalFolder | null> => this.call("host.pickFolder", undefined, options),
    saveFile: (a: T.HostSaveFilePayload, options?: { signal?: AbortSignal }): Promise<T.HostSavedFile> => this.call("host.saveFile", a, options),
    speechState: (a: T.HostIdPayload, options?: { signal?: AbortSignal }): Promise<T.HostSpeechAudioState> => this.call("host.speechState", a, options),
    speechStart: (a: T.HostIdPayload, options?: { signal?: AbortSignal }): Promise<T.HostSpeechAudioState> => this.call("host.speechStart", a, options),
    speechStop: (a: T.HostIdPayload, options?: { signal?: AbortSignal }): Promise<T.HostSpeechAudioState> => this.call("host.speechStop", a, options),
    asrState: (a: T.HostIdPayload, options?: { signal?: AbortSignal }): Promise<T.HostAsrState> => this.call("host.asrState", a, options),
    asrStart: (a: T.HostIdPayload, options?: { signal?: AbortSignal }): Promise<T.HostAsrState> => this.call("host.asrStart", a, options),
    asrStop: (a: T.HostIdPayload, options?: { signal?: AbortSignal }): Promise<T.HostAsrState> => this.call("host.asrStop", a, options),
    voiceState: (a: T.HostIdPayload, options?: { signal?: AbortSignal }): Promise<T.HostLiveVoiceState> => this.call("host.voiceState", a, options),
    voiceStart: (a: T.HostIdPayload, options?: { signal?: AbortSignal }): Promise<T.HostLiveVoiceState> => this.call("host.voiceStart", a, options),
    voiceStop: (a: T.HostIdPayload, options?: { signal?: AbortSignal }): Promise<T.HostLiveVoiceState> => this.call("host.voiceStop", a, options),
    voiceMute: (a: T.HostVoiceMutePayload, options?: { signal?: AbortSignal }): Promise<T.HostLiveVoiceState> => this.call("host.voiceMute", a, options),
    voiceSay: (a: T.HostVoiceSayPayload, options?: { signal?: AbortSignal }): Promise<T.HostLiveVoiceState> => this.call("host.voiceSay", a, options),
    playAudio: (a: T.HostPlayAudioPayload, options?: { signal?: AbortSignal }): Promise<void> => this.call("host.playAudio", a, options),
    /** A named UI sound synthesized and cached in Rust. */
    playSound: (a: T.HostPlaySoundPayload, options?: { signal?: AbortSignal }): Promise<void> => this.call("host.playSound", a, options),
    stopAudio: (options?: { signal?: AbortSignal }): Promise<void> => this.call("host.stopAudio", undefined, options),
    /** A dropped or picked file's bytes (an absolute path or a file: URL; at most 50 MB). */
    readFile: (a: T.HostReadFilePayload, options?: { signal?: AbortSignal }): Promise<T.HostFileBytes> => this.call("host.readFile", a, options),
    /** VibeValley's bundled Papertrails assets root (`assets/`). */
    assetsDir: (options?: { signal?: AbortSignal }): Promise<T.HostAssetsDir> => this.call("host.assetsDir", undefined, options),
    sha256: (a: T.HostSha256Payload, options?: { signal?: AbortSignal }): Promise<T.HostHex> => this.call("host.sha256", a, options),
    randomBytes: (a: T.HostRandomBytesPayload, options?: { signal?: AbortSignal }): Promise<T.HostHex> => this.call("host.randomBytes", a, options),
    qr: (a: T.HostQrPayload, options?: { signal?: AbortSignal }): Promise<T.QrMatrix> => this.call("host.qr", a, options),
    appletList: (options?: { signal?: AbortSignal }): Promise<T.NoteAppletInfo[]> => this.call("host.appletList", undefined, options),
    appletInstall: (a: T.HostAppletInstallPayload, options?: { signal?: AbortSignal }): Promise<T.NoteAppletInfo> => this.call("host.appletInstall", a, options),
    appletUninstall: (a: T.HostAppletIdPayload, options?: { signal?: AbortSignal }): Promise<T.AppletRemoveResult> => this.call("host.appletUninstall", a, options),
    appletOpen: (a: T.HostAppletIdPayload, options?: { signal?: AbortSignal }): Promise<T.AppletOpenResult> => this.call("host.appletOpen", a, options),
    /** The visible web view as an image, or null when there is none to capture. */
    captureWebView: (a: T.HostCaptureWebViewPayload, options?: { signal?: AbortSignal }): Promise<T.HostCapturedImage | null> => this.call("host.captureWebView", a, options),
    /** The VDP endpoints of the VibeValley processes on this machine. */
    vdpDiscover: (a: T.HostVdpDiscoverPayload, options?: { signal?: AbortSignal }): Promise<T.VdpEndpointInfo[]> => this.call("host.vdpDiscover", a, options),
    /** One VDP command sent to another process: its result as that process answered it. */
    vdpCall: (a: T.HostVdpCallPayload, options?: { signal?: AbortSignal }): Promise<T.VdpCallResult> => this.call("host.vdpCall", a, options),
    connectionState: (options?: { signal?: AbortSignal }): Promise<T.DesktopConnectionSnapshot> => this.call("host.connectionState", undefined, options),
    connectionSave: (a: T.ConnectionSaveRequest, options?: { signal?: AbortSignal }): Promise<T.DesktopConnectionSnapshot> => this.call("host.connectionSave", a, options),
    connectionReset: (options?: { signal?: AbortSignal }): Promise<T.DesktopConnectionSnapshot> => this.call("host.connectionReset", undefined, options),
    /** Files changed in a specific commit of the active repository. */
    codeCommitFiles: (a: T.HostCodeCommitFilesPayload, options?: { signal?: AbortSignal }): Promise<T.HostGitFileRow[]> => this.call("host.codeCommitFiles", a, options),
    /** Fuzzy file search over the active repository index for `/code`. */
    codeSearchFiles: (a: T.HostCodeSearchFilesPayload, options?: { signal?: AbortSignal }): Promise<T.HostPaletteFileMatch[]> => this.call("host.codeSearchFiles", a, options),
    /** Returns the default workspace videos root (`<work_root>/videos`) and any existing projects in it. */
    videoDefaultRoot: (options?: { signal?: AbortSignal }): Promise<T.HostVideoDefaultRoot> => this.call("host.videoDefaultRoot", undefined, options),
    /** Scans a local directory-based Dolly video project for `/video`. */
    videoScan: (a: T.HostVideoScanPayload, options?: { signal?: AbortSignal }): Promise<T.HostVideoProject> => this.call("host.videoScan", a, options),
    /** Scaffolds a fresh local Dolly video project folder (`dolly.json` + starter scenes) for `/video`. */
    videoInit: (a: T.HostVideoInitPayload, options?: { signal?: AbortSignal }): Promise<T.HostVideoProject> => this.call("host.videoInit", a, options),
    /** Reads a UTF-8 file confined inside a local Dolly video project directory. */
    videoReadFile: (a: T.HostVideoReadFilePayload, options?: { signal?: AbortSignal }): Promise<T.HostVideoFileContent> => this.call("host.videoReadFile", a, options),
    /** Writes a UTF-8 file confined inside a local Dolly video project directory. */
    videoWriteFile: (a: T.HostVideoWriteFilePayload, options?: { signal?: AbortSignal }): Promise<T.HostVideoWriteResult> => this.call("host.videoWriteFile", a, options),
    /** Exports a deterministic SVG frame of a Dolly project scene via `v-dolly`. */
    videoExportFrame: (a: T.HostVideoExportFramePayload, options?: { signal?: AbortSignal }): Promise<T.HostVideoExportResult> => this.call("host.videoExportFrame", a, options),
    /** Renders and encodes a Dolly video project or scene to a native H.264 `.mp4` via Apple `AVAssetWriter`. */
    videoExportMp4: (a: T.HostVideoExportMp4Payload, options?: { signal?: AbortSignal }): Promise<T.HostVideoExportResult> => this.call("host.videoExportMp4", a, options),
  };

  readonly issue = {
    /** The open issues by default, the newest first; the filter narrows them. */
    list: (a: T.IssueFilter, options?: { signal?: AbortSignal }): Promise<T.Issue[]> => this.call("issue.list", a, options),
    /** A verdict on what was handed back; a pass only makes it ready, completing it is issue.status.update to done. */
    review: (a: T.IssueReviewInput, options?: { signal?: AbortSignal }): Promise<T.Issue> => this.call("issue.review", a, options),
    /** The issue becomes a parent issue and the split's issues its children, started at once. */
    split: (a: T.IssueSplitInput, options?: { signal?: AbortSignal }): Promise<string> => this.call("issue.split", a, options),
    get: (a: T.IssueGetInput, options?: { signal?: AbortSignal }): Promise<T.Issue> => this.call("issue.get", a, options),
    create: (a: T.IssueRequest, options?: { signal?: AbortSignal }): Promise<T.AppliedIssue> => this.call("issue.create", a, options),
    update: (a: T.IssueUpdateInput, options?: { signal?: AbortSignal }): Promise<T.AppliedIssue> => this.call("issue.update", a, options),
    delete: (a: T.IssueDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("issue.delete", a, options),
    /** What issue.delete would do, refused as it would be; nothing changes. */
    previewDelete: (a: T.IssueDeleteInput, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("issue.previewDelete", a, options),
    /** A session reads the code and writes the backlog issue to the issue's format (title, description, acceptance standards), then leaves. */
    refine: (a: T.IssueRefineInput, options?: { signal?: AbortSignal }): Promise<T.Issue> => this.call("issue.refine", a, options),
    comment: {
      /** Lists standalone comments attached directly to an issue, oldest first. */
      list: (a: T.IssueCommentListInput, options?: { signal?: AbortSignal }): Promise<T.IssueComment[]> => this.call("issue.comment.list", a, options),
      /** To the issue's newest session, as the user: a comment is on the issue, not on one step. A closed issue is refused: reopen it. */
      create: (a: T.IssueCommentCreateInput, options?: { signal?: AbortSignal }): Promise<T.Applied> => this.call("issue.comment.create", a, options),
      /** Deletes a standalone comment belonging to an issue. */
      delete: (a: T.IssueCommentDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("issue.comment.delete", a, options),
    },
    conversation: {
      get: (a: T.IssueConversationGetInput, options?: { signal?: AbortSignal }): Promise<string | null> => this.call("issue.conversation.get", a, options),
    },
    diff: {
      get: (a: T.IssueDiffGetInput, options?: { signal?: AbortSignal }): Promise<T.Changes> => this.call("issue.diff.get", a, options),
    },
    digest: {
      /** Three-part morning digest combining overnight progress, repo health, and confirmable backlog triage. */
      get: (a: T.IssueDigestGetInput, options?: { signal?: AbortSignal }): Promise<T.MorningDigest> => this.call("issue.digest.get", a, options),
    },
    evidence: {
      /** An image on the before or after side of a compare pair in one acceptance table row; returns the row's pairs. */
      attach: (a: T.IssueEvidenceInput, options?: { signal?: AbortSignal }): Promise<T.ComparePair[]> => this.call("issue.evidence.attach", a, options),
    },
    github: {
      /** The GitHub pull requests and issues an issue delivered or mentions, as cards; fields GitHub could not answer stay empty. */
      list: (a: T.IssueGithubListInput, options?: { signal?: AbortSignal }): Promise<T.GitHubRef[]> => this.call("issue.github.list", a, options),
    },
    history: {
      /** One joined read of issues and their real sessions, including explicit missing records. */
      list: (options?: { signal?: AbortSignal }): Promise<T.IssueHistory[]> => this.call("issue.history.list", undefined, options),
    },
    retro: {
      /** Deterministic issue cycle-time and retro analytics for a time window. */
      get: (a: T.IssueRetroGetInput, options?: { signal?: AbortSignal }): Promise<T.IssueRetroReport> => this.call("issue.retro.get", a, options),
    },
    run: {
      list: (a: T.IssueRunListInput, options?: { signal?: AbortSignal }): Promise<T.Run[]> => this.call("issue.run.list", a, options),
    },
    status: {
      /** Moving an issue is what it does, by where it stands: todo sends it out (or waits for room), or back from review is another round (the words are the findings. */
      update: (a: T.IssueStatusUpdateInput, options?: { signal?: AbortSignal }): Promise<T.AppliedIssue> => this.call("issue.status.update", a, options),
      /** What issue.status.update would do with the same body, refused as it would be; nothing changes. */
      previewUpdate: (a: T.IssueStatusUpdateInput, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("issue.status.previewUpdate", a, options),
    },
    timeline: {
      /** The issue's milestones, newest first, and what all its runs cost. */
      get: (a: T.IssueTimelineGetInput, options?: { signal?: AbortSignal }): Promise<T.IssueTimeline> => this.call("issue.timeline.get", a, options),
    },
    triage: {
      /** Pending backlog triage suggestions awaiting explicit user confirmation. */
      list: (options?: { signal?: AbortSignal }): Promise<T.BacklogTriageSuggestion[]> => this.call("issue.triage.list", undefined, options),
      /** Proposes a non-destructive triage suggestion for a backlog issue without overwriting its fields. */
      suggest: (a: T.BacklogTriageSuggestInput, options?: { signal?: AbortSignal }): Promise<T.BacklogTriageSuggestion> => this.call("issue.triage.suggest", a, options),
      /** Applies a pending backlog triage suggestion after explicit user click/confirmation. */
      confirm: (a: T.BacklogTriageConfirmInput, options?: { signal?: AbortSignal }): Promise<T.AppliedIssue> => this.call("issue.triage.confirm", a, options),
      /** Dismisses a pending backlog triage suggestion without modifying the issue. */
      dismiss: (a: T.BacklogTriageDismissInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("issue.triage.dismiss", a, options),
    },
  };

  readonly library = {
    item: {
      /** Newest first. */
      list: (a: T.LibraryListRequest, options?: { signal?: AbortSignal }): Promise<T.LibraryItems> => this.call("library.item.list", a, options),
      add: (a: T.LibraryAddRequest, options?: { signal?: AbortSignal }): Promise<T.LibraryItem> => this.call("library.item.add", a, options),
      /** Only the item goes: a message that has the file still opens it. */
      delete: (a: T.LibraryItemDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("library.item.delete", a, options),
      previewDelete: (a: T.LibraryItemDeleteInput, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("library.item.previewDelete", a, options),
    },
  };

  readonly machine = {
    list: (options?: { signal?: AbortSignal }): Promise<T.MachineInfo[]> => this.call("machine.list", undefined, options),
  };

  readonly media = {
    audio: {
      resume: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.MediaAudioJob> => this.call("media.audio.resume", a, options),
      previewCleanup: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("media.audio.previewCleanup", a, options),
      cleanup: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.MediaAudioJob> => this.call("media.audio.cleanup", a, options),
    },
    clone: {
      create: (a: T.MediaCloneRequest, options?: { signal?: AbortSignal }): Promise<T.MediaAudioJob> => this.call("media.clone.create", a, options),
    },
    dialogue: {
      create: (a: T.MediaSpeakersRequest, options?: { signal?: AbortSignal }): Promise<T.MediaAudioJob> => this.call("media.dialogue.create", a, options),
    },
    image: {
      create: (a: T.MediaImageRequest, options?: { signal?: AbortSignal }): Promise<T.MediaImageJob> => this.call("media.image.create", a, options),
    },
    input: {
      create: (a: T.MediaInputRequest, options?: { signal?: AbortSignal }): Promise<T.MediaInput> => this.call("media.input.create", a, options),
      /** A kept attachment (a library item) taken as an input, checked as an upload is. */
      adopt: (a: T.MediaInputAdoptInput, options?: { signal?: AbortSignal }): Promise<T.MediaInput> => this.call("media.input.adopt", a, options),
      list: (options?: { signal?: AbortSignal }): Promise<T.MediaInput[]> => this.call("media.input.list", undefined, options),
      delete: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call("media.input.delete", a, options),
      previewDelete: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("media.input.previewDelete", a, options),
      file: (a: T.MediaInputFileInput, options?: { signal?: AbortSignal }): Promise<T.AttachmentFile> => this.call("media.input.file", a, options),
      uploadFile: (a: T.MediaInputUploadFileInput, options?: { signal?: AbortSignal }): Promise<T.MediaInput> => this.call("media.input.uploadFile", a, options),
    },
    job: {
      get: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.MediaJob> => this.call("media.job.get", a, options),
      cancel: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.MediaJob> => this.call("media.job.cancel", a, options),
      previewRelease: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("media.job.previewRelease", a, options),
      release: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.MediaJob> => this.call("media.job.release", a, options),
      download: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.MediaJob> => this.call("media.job.download", a, options),
      list: (options?: { signal?: AbortSignal }): Promise<T.MediaJob[]> => this.call("media.job.list", undefined, options),
    },
    speech: {
      create: (a: T.MediaSpeechRequest, options?: { signal?: AbortSignal }): Promise<T.MediaSpeechJob> => this.call("media.speech.create", a, options),
      resume: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.MediaSpeechJob> => this.call("media.speech.resume", a, options),
    },
    transcription: {
      create: (a: T.MediaTranscriptionRequest, options?: { signal?: AbortSignal }): Promise<T.MediaAudioJob> => this.call("media.transcription.create", a, options),
    },
    understanding: {
      create: (a: T.MediaUnderstandingRequest, options?: { signal?: AbortSignal }): Promise<T.MediaUnderstandingJob> => this.call("media.understanding.create", a, options),
      authorize: (a: T.MediaUnderstandingAuthorizationRequest, options?: { signal?: AbortSignal }): Promise<T.MediaUnderstandingJob> => this.call("media.understanding.authorize", a, options),
      start: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.MediaUnderstandingJob> => this.call("media.understanding.start", a, options),
      cleanup: (a: T.MediaJobRequest, options?: { signal?: AbortSignal }): Promise<T.MediaUnderstandingJob> => this.call("media.understanding.cleanup", a, options),
    },
    voiceDesign: {
      create: (a: T.MediaVoiceDesignRequest, options?: { signal?: AbortSignal }): Promise<T.MediaAudioJob> => this.call("media.voiceDesign.create", a, options),
    },
  };

  readonly memory = {
    /** An agent's memories from the database and its configured sources. */
    list: (a: T.MemoryListInput, options?: { signal?: AbortSignal }): Promise<T.MemoryList> => this.call("memory.list", a, options),
    /** What the agent would recall for this repo and input. */
    recall: (a: T.MemoryRecallInput, options?: { signal?: AbortSignal }): Promise<T.RecallPreview> => this.call("memory.recall", a, options),
    create: (a: T.MemoryCreateInput, options?: { signal?: AbortSignal }): Promise<T.Memory> => this.call("memory.create", a, options),
    /** Memories whose words match, from every source the agent has; none named is every profile's. */
    search: (a: T.MemorySearchInput, options?: { signal?: AbortSignal }): Promise<T.MemorySearch> => this.call("memory.search", a, options),
    delete: (a: T.MemoryDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("memory.delete", a, options),
    /** What delete would do, refused as it would be; nothing changes. */
    previewDelete: (a: T.MemoryDeleteInput, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("memory.previewDelete", a, options),
  };

  readonly note = {
    /** Notes filtered by channel, issue, noteType, or parentId, newest first. */
    list: (a: T.NoteListRequest, options?: { signal?: AbortSignal }): Promise<T.Note[]> => this.call("note.list", a, options),
    get: (a: T.NoteGetInput, options?: { signal?: AbortSignal }): Promise<T.Note> => this.call("note.get", a, options),
    /** Creates a new directory-backed note seeded with starter files for its `noteType`. */
    create: (a: T.NoteRequest, options?: { signal?: AbortSignal }): Promise<T.Note> => this.call("note.create", a, options),
    /** Updates a note's title, parent, sort order, or linked issue. */
    update: (a: T.NoteUpdateRequest, options?: { signal?: AbortSignal }): Promise<T.Note> => this.call("note.update", a, options),
    delete: (a: T.NoteDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("note.delete", a, options),
    previewDelete: (a: T.NoteDeleteInput, options?: { signal?: AbortSignal }): Promise<T.Preview> => this.call("note.previewDelete", a, options),
    annotation: {
      /** Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row. */
      upsert: (a: T.NoteAnnotationUpsertRequest, options?: { signal?: AbortSignal }): Promise<T.NoteAnnotationMutationResult> => this.call("note.annotation.upsert", a, options),
      /** Deletes a non-destructive `MediaAnnotation` from a `doc` media/compare block or `media` note. */
      delete: (a: T.NoteAnnotationDeleteRequest, options?: { signal?: AbortSignal }): Promise<T.NoteAnnotationMutationResult> => this.call("note.annotation.delete", a, options),
    },
    asset: {
      /** Imports an image into `asset/` from local path, attachment, media job, or safe URL. */
      import: (a: T.NoteAssetImportRequest, options?: { signal?: AbortSignal }): Promise<T.NoteAssetImportResult> => this.call("note.asset.import", a, options),
    },
    base: {
      /** Projects a filtered, sorted, grouped, and summarized Multi-Dimensional Base sheet. */
      view: (a: T.BaseViewRequest, options?: { signal?: AbortSignal }): Promise<T.BaseViewSnapshot> => this.call("note.base.view", a, options),
      /** Inserts or updates a row in a `base` note sheet. */
      upsertRow: (a: T.BaseUpsertRowRequest, options?: { signal?: AbortSignal }): Promise<T.BaseViewSnapshot> => this.call("note.base.upsertRow", a, options),
      /** Creates a Base note with template, decoration, sheets, and backing row pages. */
      create: (a: T.BaseCreateRequest, options?: { signal?: AbortSignal }): Promise<T.BaseCreateResult> => this.call("note.base.create", a, options),
      /** Mutates Base sheet columns and schema constraints atomically. */
      mutateColumn: (a: T.BaseColumnMutateRequest, options?: { signal?: AbortSignal }): Promise<T.BaseViewSnapshot> => this.call("note.base.mutateColumn", a, options),
      /** Mutates Base sheet views, filters, sorts, gallery config, or decoration. */
      mutateView: (a: T.BaseViewMutateRequest, options?: { signal?: AbortSignal }): Promise<T.BaseViewSnapshot> => this.call("note.base.mutateView", a, options),
      /** Mutates Base rows (upsert, delete, reorder) with schema validation and Row=Page lifecycle. */
      mutateRow: (a: T.BaseRowMutateRequest, options?: { signal?: AbortSignal }): Promise<T.BaseViewSnapshot> => this.call("note.base.mutateRow", a, options),
      /** Runs an Agent Action column across selected or pending rows of a `base` note sheet. */
      runAgentColumn: (a: T.BaseRunAgentColumnRequest, options?: { signal?: AbortSignal }): Promise<T.BaseRunAgentColumnResult> => this.call("note.base.runAgentColumn", a, options),
      /** Bidirectionally syncs `MediaAnnotation` pins in a `doc` note with an embedded `base` review checklist (creating one when absent). */
      syncReview: (a: T.NoteReviewSyncRequest, options?: { signal?: AbortSignal }): Promise<T.NoteReviewSyncResult> => this.call("note.base.syncReview", a, options),
    },
    canvas: {
      /** Allocates a non-overlapping Frame (`container`) region on a `canvas` whiteboard and broadcasts live agent presence. */
      allocateFrame: (a: T.NoteCanvasAllocateFrameRequest, options?: { signal?: AbortSignal }): Promise<T.NoteCanvasFrameResult> => this.call("note.canvas.allocateFrame", a, options),
      /** Draws an auto-laid-out flowchart (nodes + labeled arrows) inside a target Frame in one atomic CRDT commit. */
      drawFlowchart: (a: T.NoteCanvasDrawFlowchartRequest, options?: { signal?: AbortSignal }): Promise<T.NoteCanvasMutationResult> => this.call("note.canvas.drawFlowchart", a, options),
      /** Posts a categorized sticky note (`topic`, `decision`, `risk`, `todo`) into a Frame or next to a target element. */
      addSticky: (a: T.NoteCanvasAddStickyRequest, options?: { signal?: AbortSignal }): Promise<T.NoteCanvasMutationResult> => this.call("note.canvas.addSticky", a, options),
      /** Pins a generated or local image card into a Frame or next to a target element on a `canvas` whiteboard. */
      pinImage: (a: T.NoteCanvasPinImageRequest, options?: { signal?: AbortSignal }): Promise<T.NoteCanvasMutationResult> => this.call("note.canvas.pinImage", a, options),
      /** Applies a curated 4-zone meeting template (`apply`) or reorganizes existing board elements into it (`organize`). */
      applyTemplate: (a: T.NoteCanvasApplyTemplateRequest, options?: { signal?: AbortSignal }): Promise<T.NoteCanvasApplyTemplateResult> => this.call("note.canvas.applyTemplate", a, options),
      /** Archives a collaborative whiteboard into a structured meeting minutes Doc and optionally batch-creates Issues from `todo` stickies. */
      meetingWrapUp: (a: T.NoteCanvasMeetingWrapUpRequest, options?: { signal?: AbortSignal }): Promise<T.NoteCanvasMeetingWrapUpResult> => this.call("note.canvas.meetingWrapUp", a, options),
      /** Applies element-level Loro CRDT patches (upsert/delete elements or update meta) to a `canvas` whiteboard without clobbering concurrent peers. */
      patch: (a: T.NoteCanvasPatchRequest, options?: { signal?: AbortSignal }): Promise<T.NoteCanvasMutationResult> => this.call("note.canvas.patch", a, options),
    },
    collab: {
      /** Export incremental Loro CRDT updates (or full snapshot) relative to a client VersionVector. */
      export: (a: T.NoteCollabExportRequest, options?: { signal?: AbortSignal }): Promise<T.NoteCollabExportResult> => this.call("note.collab.export", a, options),
      /** Import incremental Loro CRDT updates (or snapshot) into a note and optionally return missing server updates. */
      import: (a: T.NoteCollabImportRequest, options?: { signal?: AbortSignal }): Promise<T.NoteCollabImportResult> => this.call("note.collab.import", a, options),
    },
    content: {
      /** Reads the note's primary entry file content (optionally at a historical immutable snapshot version). */
      get: (a: T.NoteReadRequest, options?: { signal?: AbortSignal }): Promise<T.NoteContent> => this.call("note.content.get", a, options),
    },
    cover: {
      /** Saves or clears a note cover image (`asset/cover.<hash>.<ext>` or derived capture). */
      set: (a: T.NoteCoverSetRequest, options?: { signal?: AbortSignal }): Promise<T.NoteCover | null> => this.call("note.cover.set", a, options),
    },
    doc: {
      /** Projects a `doc` note's blocks, slide count, word count, and extracted links. */
      view: (a: T.NoteDocViewRequest, options?: { signal?: AbortSignal }): Promise<T.DocView> => this.call("note.doc.view", a, options),
      /** Appends a DocBlock to a `doc` note cleanly via Loro CRDT. */
      appendBlock: (a: T.NoteDocAppendBlockRequest, options?: { signal?: AbortSignal }): Promise<T.DocView> => this.call("note.doc.appendBlock", a, options),
      /** Applies incremental `DocMutationOp`s to a `doc` note cleanly via Loro CRDT. */
      applyOps: (a: T.NoteDocApplyOpsRequest, options?: { signal?: AbortSignal }): Promise<T.DocView> => this.call("note.doc.applyOps", a, options),
    },
    embed: {
      /** Unfurls external URL metadata (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web). */
      unfurl: (a: T.NoteEmbedUnfurlRequest, options?: { signal?: AbortSignal }): Promise<T.EmbedMeta> => this.call("note.embed.unfurl", a, options),
    },
    export: {
      /** Exports a `doc` note to one self-contained, print-ready HTML file; printing it from a browser makes the PDF. */
      html: (a: T.NoteExportHtmlRequest, options?: { signal?: AbortSignal }): Promise<T.NoteExportHtmlResult> => this.call("note.export.html", a, options),
    },
    file: {
      /** Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory. */
      list: (a: T.NoteFileListRequest, options?: { signal?: AbortSignal }): Promise<T.NoteFileListResult> => this.call("note.file.list", a, options),
      /** Reads one file by relative path inside a note directory (or historical version snapshot). */
      get: (a: T.NoteFileGetRequest, options?: { signal?: AbortSignal }): Promise<T.NoteFileContent> => this.call("note.file.get", a, options),
      /** Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync. */
      write: (a: T.NoteFileWriteRequest, options?: { signal?: AbortSignal }): Promise<T.NoteFileWriteResult> => this.call("note.file.write", a, options),
      /** Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync. */
      delete: (a: T.NoteFileDeleteRequest, options?: { signal?: AbortSignal }): Promise<T.NoteFileDeleteResult> => this.call("note.file.delete", a, options),
    },
    history: {
      /** Collaborative commit history timeline, newest first. */
      list: (a: T.NoteHistoryListRequest, options?: { signal?: AbortSignal }): Promise<T.NoteHistoryEntry[]> => this.call("note.history.list", a, options),
      /** Read-only snapshot projection at the requested Loro frontiers. */
      preview: (a: T.NoteHistoryPreviewRequest, options?: { signal?: AbortSignal }): Promise<T.NoteHistoryPreviewResult> => this.call("note.history.preview", a, options),
      /** Restore a note to the snapshot at the requested Loro frontiers as a new commit. */
      restore: (a: T.NoteHistoryRestoreRequest, options?: { signal?: AbortSignal }): Promise<T.Note> => this.call("note.history.restore", a, options),
      /** Fork a new note starting from the snapshot at the requested Loro frontiers. */
      fork: (a: T.NoteHistoryForkRequest, options?: { signal?: AbortSignal }): Promise<T.Note> => this.call("note.history.fork", a, options),
      /** Selectively undo commits matching one origin while preserving concurrent edits from other actors. */
      undoOrigin: (a: T.NoteHistoryUndoOriginRequest, options?: { signal?: AbortSignal }): Promise<T.Note> => this.call("note.history.undoOrigin", a, options),
      /** Compact old operation history into a shallow snapshot while keeping current state intact. */
      compact: (a: T.NoteHistoryCompactRequest, options?: { signal?: AbortSignal }): Promise<T.Note> => this.call("note.history.compact", a, options),
    },
    link: {
      /** Lists outgoing `[[note:...]]`/`[[issue:...]]` links and backlinks for an entity. */
      list: (a: T.EntityLinkListRequest, options?: { signal?: AbortSignal }): Promise<T.EntityLinkListResult> => this.call("note.link.list", a, options),
    },
    presence: {
      /** Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite. */
      update: (a: T.NotePresenceUpdateRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call("note.presence.update", a, options),
    },
    suggestion: {
      /** The open and resolved suggestions on a note, oldest first. */
      list: (a: T.NoteSuggestionListInput, options?: { signal?: AbortSignal }): Promise<T.Suggestion[]> => this.call("note.suggestion.list", a, options),
      /** A proposed edit to a file or structured target inside a note directory. */
      create: (a: T.NoteSuggestionCreateInput, options?: { signal?: AbortSignal }): Promise<T.Suggestion> => this.call("note.suggestion.create", a, options),
      /** Accepts a pending suggestion and applies it to the note directory and collab state. */
      accept: (a: T.NoteSuggestionAcceptInput, options?: { signal?: AbortSignal }): Promise<T.Suggestion> => this.call("note.suggestion.accept", a, options),
      reject: (a: T.NoteSuggestionAcceptInput, options?: { signal?: AbortSignal }): Promise<T.Suggestion> => this.call("note.suggestion.reject", a, options),
    },
    tree: {
      /** Moves a note within the page tree hierarchy (enforcing cycle protection). */
      move: (a: T.NoteTreeMoveRequest, options?: { signal?: AbortSignal }): Promise<T.Note> => this.call("note.tree.move", a, options),
    },
    type: {
      /** All 4 consolidated note primitives (`doc`, `base`, `canvas`, `media`). */
      list: (options?: { signal?: AbortSignal }): Promise<T.NoteTypeInfo[]> => this.call("note.type.list", undefined, options),
      /** A note primitive's SKILL.md guide or one of its named reference chapters. */
      read: (a: T.NoteTypeReadRequest, options?: { signal?: AbortSignal }): Promise<T.NoteTypeGuide> => this.call("note.type.read", a, options),
    },
    version: {
      /** Cuts a new immutable directory snapshot version over the latest state. */
      create: (a: T.NoteVersionRequest, options?: { signal?: AbortSignal }): Promise<T.Note> => this.call("note.version.create", a, options),
    },
  };

  readonly provider = {
    get: (options?: { signal?: AbortSignal }): Promise<T.ProviderStatus> => this.call("provider.get", undefined, options),
    update: (a: T.ProviderUpdate, options?: { signal?: AbortSignal }): Promise<T.ProviderStatus> => this.call("provider.update", a, options),
    verify: (a: T.ProviderVerifyRequest, options?: { signal?: AbortSignal }): Promise<T.ProviderStatus> => this.call("provider.verify", a, options),
    voice: {
      list: (a: T.ProviderVoiceRequest, options?: { signal?: AbortSignal }): Promise<T.ProviderVoiceListing> => this.call("provider.voice.list", a, options),
    },
  };

  readonly remote = {
    status: (options?: { signal?: AbortSignal }): Promise<T.RemoteStatus> => this.call("remote.status", undefined, options),
    enable: (a: T.RemoteEnableRequest, options?: { signal?: AbortSignal }): Promise<T.RemoteStatus> => this.call("remote.enable", a, options),
    disable: (options?: { signal?: AbortSignal }): Promise<T.RemoteStatus> => this.call("remote.disable", undefined, options),
    whoami: (options?: { signal?: AbortSignal }): Promise<T.RemoteWhoami> => this.call("remote.whoami", undefined, options),
    device: {
      revoke: (a: T.RemoteDeviceRevokeRequest, options?: { signal?: AbortSignal }): Promise<void> => this.call("remote.device.revoke", a, options),
      rotate: (options?: { signal?: AbortSignal }): Promise<T.RemoteDeviceRotateResult> => this.call("remote.device.rotate", undefined, options),
    },
    media: {
      sign: (a: T.RemoteMediaSignRequest, options?: { signal?: AbortSignal }): Promise<T.RemoteMediaSignResult> => this.call("remote.media.sign", a, options),
    },
    pair: {
      create: (options?: { signal?: AbortSignal }): Promise<T.RemotePairCode> => this.call("remote.pair.create", undefined, options),
      exchange: (a: T.RemotePairExchangeRequest, options?: { signal?: AbortSignal }): Promise<T.RemotePairExchangeResult> => this.call("remote.pair.exchange", a, options),
    },
  };

  readonly repo = {
    list: (options?: { signal?: AbortSignal }): Promise<T.RepoSummary[]> => this.call("repo.list", undefined, options),
    /** The first thing Create would refuse in this repo, without making it. */
    validate: (a: T.NewRepo, options?: { signal?: AbortSignal }): Promise<T.Validation> => this.call("repo.validate", a, options),
    create: (a: T.NewRepo, options?: { signal?: AbortSignal }): Promise<T.RepoSummary> => this.call("repo.create", a, options),
    mount: (a: T.MountRepo, options?: { signal?: AbortSignal }): Promise<T.RepoSummary> => this.call("repo.mount", a, options),
    unmount: (a: T.RepoUnmountInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("repo.unmount", a, options),
    activity: {
      get: (a: T.RepoActivityGetInput, options?: { signal?: AbortSignal }): Promise<T.RepoActivity> => this.call("repo.activity.get", a, options),
    },
    language: {
      list: (a: T.RepoLanguageListInput, options?: { signal?: AbortSignal }): Promise<T.RepoLanguages> => this.call("repo.language.list", a, options),
    },
    pr: {
      submit: (a: T.SubmitBranch, options?: { signal?: AbortSignal }): Promise<T.BranchPublication> => this.call("repo.pr.submit", a, options),
    },
    template: {
      list: (a: T.RepoTemplateListInput, options?: { signal?: AbortSignal }): Promise<T.RepoTemplates> => this.call("repo.template.list", a, options),
    },
  };

  readonly runtime = {
    list: (options?: { signal?: AbortSignal }): Promise<T.RuntimeInfo[]> => this.call("runtime.list", undefined, options),
    refresh: (a: T.RuntimeRefreshInput, options?: { signal?: AbortSignal }): Promise<T.RuntimeInfo> => this.call("runtime.refresh", a, options),
    mcp: {
      list: (a: T.McpListInput, options?: { signal?: AbortSignal }): Promise<T.McpListResult> => this.call("runtime.mcp.list", a, options),
      install: (a: T.McpInstallInput, options?: { signal?: AbortSignal }): Promise<T.McpHostInfo> => this.call("runtime.mcp.install", a, options),
      uninstall: (a: T.McpUninstallInput, options?: { signal?: AbortSignal }): Promise<T.McpHostInfo> => this.call("runtime.mcp.uninstall", a, options),
    },
    mcpServer: {
      list: (a: T.McpServerListInput, options?: { signal?: AbortSignal }): Promise<T.McpServerListResult> => this.call("runtime.mcpServer.list", a, options),
      save: (a: T.McpServerSaveInput, options?: { signal?: AbortSignal }): Promise<T.McpServerListResult> => this.call("runtime.mcpServer.save", a, options),
      toggle: (a: T.McpServerToggleInput, options?: { signal?: AbortSignal }): Promise<T.McpServerListResult> => this.call("runtime.mcpServer.toggle", a, options),
      remove: (a: T.McpServerRemoveInput, options?: { signal?: AbortSignal }): Promise<T.McpServerListResult> => this.call("runtime.mcpServer.remove", a, options),
    },
    setting: {
      update: (a: T.RuntimeSettingUpdateInput, options?: { signal?: AbortSignal }): Promise<T.RuntimeInfo> => this.call("runtime.setting.update", a, options),
    },
  };

  readonly server = {
    health: {
      get: (options?: { signal?: AbortSignal }): Promise<T.Health> => this.call("server.health.get", undefined, options),
    },
  };

  readonly session = {
    /** Stops a session's turn; it stays, and a comment starts the next. */
    stop: (a: T.SessionStopInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("session.stop", a, options),
    list: (a: T.SessionListInput, options?: { signal?: AbortSignal }): Promise<T.Session[]> => this.call("session.list", a, options),
    get: (a: T.SessionGetInput, options?: { signal?: AbortSignal }): Promise<T.Session> => this.call("session.get", a, options),
    openWorkspace: (a: T.SessionOpenWorkspaceInput, options?: { signal?: AbortSignal }): Promise<T.SessionWorkspace> => this.call("session.openWorkspace", a, options),
    /** Closes a direct workspace chat session, aborting any running turn without touching the project directory. */
    closeWorkspace: (a: T.SessionCloseWorkspaceInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("session.closeWorkspace", a, options),
    /** Starts a turn when idle; steers the current turn when working. */
    send: (a: T.SessionSendInput, options?: { signal?: AbortSignal }): Promise<T.Session> => this.call("session.send", a, options),
    respondPermission: (a: T.SessionRespondPermissionInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("session.respondPermission", a, options),
    respondInteraction: (a: T.SessionRespondInteractionInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("session.respondInteraction", a, options),
    setConfig: (a: T.SessionSetConfigInput, options?: { signal?: AbortSignal }): Promise<T.SessionWorkspace> => this.call("session.setConfig", a, options),
    childTranscript: (a: T.SessionChildTranscriptInput, options?: { signal?: AbortSignal }): Promise<T.SessionChildTranscript> => this.call("session.childTranscript", a, options),
    /** Manually triggers context compaction for a durable or runtime session. */
    compact: (a: T.SessionCompactInput, options?: { signal?: AbortSignal }): Promise<T.SessionCompactResult> => this.call("session.compact", a, options),
    /** Executes a durable CodeMode JavaScript script in the session's tool context. */
    runCode: (a: T.SessionRunCodeInput, options?: { signal?: AbortSignal }): Promise<T.SessionRunCodeResult> => this.call("session.runCode", a, options),
    approval: {
      /** Lists pending durable tool approvals for a session. */
      list: (a: T.SessionApprovalListInput, options?: { signal?: AbortSignal }): Promise<T.SessionApproval[]> => this.call("session.approval.list", a, options),
      /** Approves or rejects a pending durable tool approval for a session. */
      resolve: (a: T.SessionApprovalResolveInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("session.approval.resolve", a, options),
    },
    eval: {
      /** Saves the turn begun at a step of a session's log as an eval case with expected behavior. */
      create: (a: T.SessionEvalRequest, options?: { signal?: AbortSignal }): Promise<T.SessionEval> => this.call("session.eval.create", a, options),
    },
    event: {
      /** Its log, oldest first. `run` narrows to one run; cursor fields page history. */
      list: (a: T.SessionEventListInput, options?: { signal?: AbortSignal }): Promise<T.SessionEventPage> => this.call("session.event.list", a, options),
    },
  };

  readonly setting = {
    get: (options?: { signal?: AbortSignal }): Promise<T.SettingsStatus> => this.call("setting.get", undefined, options),
    /** The first thing Save would refuse in these settings, without saving them. */
    validate: (a: T.SettingsUpdate, options?: { signal?: AbortSignal }): Promise<T.Validation> => this.call("setting.validate", a, options),
    update: (a: T.SettingsUpdate, options?: { signal?: AbortSignal }): Promise<T.SettingsStatus> => this.call("setting.update", a, options),
  };

  readonly skill = {
    list: (options?: { signal?: AbortSignal }): Promise<T.Skill[]> => this.call("skill.list", undefined, options),
    /** Create allocates an identity; callers with an existing identity use save. */
    create: (a: T.Skill, options?: { signal?: AbortSignal }): Promise<T.Skill> => this.call("skill.create", a, options),
    update: (a: T.Skill, options?: { signal?: AbortSignal }): Promise<T.Skill> => this.call("skill.update", a, options),
    delete: (a: T.SkillDeleteInput, options?: { signal?: AbortSignal }): Promise<void> => this.call("skill.delete", a, options),
  };

  readonly voice = {
    moss: {
      /** Whether MOSS Live takes the key: a session is attached and closed again, nothing is said. */
      verify: (options?: { signal?: AbortSignal }): Promise<T.Validation> => this.call("voice.moss.verify", undefined, options),
    },
  };
}
