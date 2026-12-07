// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import type { Locale } from "../common/shapes.gen";
import type { InboxItem } from "../inbox/shapes.gen";
import type { SessionTrajectoryProjection } from "../session/shapes.gen";
import type { VdpUiInspectAtResult } from "../vdp/shapes.gen";

export const HostPanelValues = ["files", "git"] as const;
export type HostPanel = (typeof HostPanelValues)[number];

export const HostRailRunningStateValues = ["working", "ready", "idle"] as const;
export type HostRailRunningState = (typeof HostRailRunningStateValues)[number];

export type HostRailWorktree = { path: string, branch?: string, main: boolean, };

export type HostRailTab = { id: number, title: string, active: boolean, kind: string, running?: boolean, runningState?: HostRailRunningState, runningAgent?: string, runningLabel?: string, attention?: boolean, sessionId?: string, };

export type HostRailProject = { id: number, name: string, path: string, initials: string, active: boolean, attention: boolean, terminals: number, shortcut?: string, branch?: string, mainRoot?: string, worktrees?: Array<HostRailWorktree>, tabs?: Array<HostRailTab>, };

export type HostRailFrame = { projects: Array<HostRailProject>, panel: HostPanel, inspectorOpen?: boolean, };

export type HostTreeItem = { id: string, label: string, tone: string, hidden?: boolean, loading?: boolean, disabled?: boolean, children?: Array<HostTreeItem>, };

export type HostFileTreeFrame = { root?: string, name?: string, items: Array<HostTreeItem>, expanded?: Array<string>, selected?: string, loading?: boolean, };

export type HostGitFileRow = { path: string, code: string, tone: string, };

export type HostGitBranch = { name: string, head: boolean, upstream?: string, };

export type HostGitWorktree = { path: string, branch?: string, main: boolean, locked: boolean, current: boolean, changed: number, conflicts: number, ahead: number, behind: number, summary?: string,
/**
 * Concise agent + issue badge for a session bound to this worktree (projected in Rust).
 */
sessionBadge?: string,
/**
 * Whether an active agent session is currently working in this worktree.
 */
sessionRunning?: boolean, };

export type HostGitCommit = { id: string, short: string, summary: string, author: string, time: number, };

export type HostGitPanelFrame = { repo: boolean, branch?: string, head?: string, upstream?: string, ahead?: number, behind?: number, staged?: Array<HostGitFileRow>, changes?: Array<HostGitFileRow>, conflicts?: Array<HostGitFileRow>, branches?: Array<HostGitBranch>, worktrees?: Array<HostGitWorktree>, log?: Array<HostGitCommit>,
/**
 * Lines the uncommitted changes add and remove against `HEAD`.
 */
added?: number, removed?: number,
/**
 * Epoch milliseconds of the last successful `git fetch` / `git pull`.
 */
lastFetchedAt?: number, error?: string, busy: boolean, };

export type HostCodeCommitFilesPayload = { commitId: string, };

export type HostCodeSearchFilesPayload = { query: string, };

export const HostPaletteModeValues = ["commands", "files", "search"] as const;
export type HostPaletteMode = (typeof HostPaletteModeValues)[number];

export type HostPaletteCommand = { id: string, label: string, detail?: string, group: string, shortcut?: string, };

export type HostPaletteFileMatch = { id: string, label: string, detail: string, indices: Array<number>, };

export type HostPaletteSearchHit = { id: string, label: string, detail: string, ranges: Array<[number, number]>, };

export type HostPaletteItem = HostPaletteCommand | HostPaletteFileMatch | HostPaletteSearchHit;

export type HostPaletteFrame = { mode: HostPaletteMode, query: string, items: Array<HostPaletteItem>, loading: boolean, note?: string, };

/**
 * Told apart by `type`.
 */
export type HostAction = { "type": "dismiss_farm_form" } | { "type": "farm_handset", unfolded: boolean, large: boolean, game: boolean, active_call: boolean, } | { "type": "farm_call", id: string, answered: boolean, } | { "type": "silence_farm_phone" } | { "type": "global_route", path: string, } | { "type": "open_route", path: string, } | { "type": "global_modal", active: boolean, } | { "type": "applied", topic: string, rev: number, } | { "type": "ready" } | { "type": "call", id: string, op: string, payload?: unknown, } | { "type": "probe", results: unknown, } | { "type": "openFarm", repo?: string, } | { "type": "openRepoMap" } | { "type": "openTree" } | { "type": "open_terminal", cwd: string, title?: string, command?: string, } | { "type": "activate_project", id: number, } | { "type": "activate_path", path: string, } | { "type": "activate_tab", path: string, tab_id: number, } | { "type": "close_tab_at", path: string, tab_id: number, } | { "type": "new_terminal_at", path: string, } | { "type": "new_chat_at", path: string, runtime?: string, session_id?: string, } | { "type": "open_file_adjacent", path: string, line?: number, } | { "type": "open_diff_adjacent", path?: string, staged?: boolean, } | { "type": "bind_chat_session", tab_id: number, session_id: string, runtime?: string, } | { "type": "add_project" } | { "type": "close_project", id: number, } | { "type": "show_panel", panel: HostPanel, } | { "type": "expand_dir", path: string, } | { "type": "collapse_dir", path: string, } | { "type": "open_file", path: string, } | { "type": "reveal_in_terminal", path: string, } | { "type": "open_diff", path?: string, staged: boolean, } | { "type": "stage", paths: Array<string>, } | { "type": "unstage", paths: Array<string>, } | { "type": "discard", paths: Array<string>, } | { "type": "commit", message: string, } | { "type": "checkout", branch: string, } | { "type": "add_worktree", branch: string, } | { "type": "remove_worktree", path: string, force?: boolean, } | { "type": "open_commit", id: string, } | { "type": "refresh_git" } | { "type": "fetch_git" } | { "type": "pull_git" } | { "type": "code_select_path", path: string, } | { "type": "palette_query", query: string, } | { "type": "palette_select", id: string, } | { "type": "palette_close" } | { "type": "search", query: string, regex?: boolean, case_sensitive?: boolean, } | { "type": "open_hit", path: string, line: number, } | { "type": "toggle_devtools" } | { "type": "detach_devtools" } | { "type": "close_devtools" } | { "type": "devtools_inspector_mode", enabled: boolean, } | { "type": "devtools_highlight", test_id?: string, x?: number, y?: number, width?: number, height?: number, label?: string, source?: string, surface?: string, } | { "type": "devtools_jump_source", path: string, line?: number, };

export const HostThemeChoiceValues = ["light", "dark", "system"] as const;
export type HostThemeChoice = (typeof HostThemeChoiceValues)[number];

export const HostMotionChoiceValues = ["off", "on", "system"] as const;
export type HostMotionChoice = (typeof HostMotionChoiceValues)[number];

/**
 * Active or configured Control Plane connection mode for the macOS desktop app.
 */
export const DesktopConnectionModeValues = ["embedded", "remote"] as const;
/**
 * Active or configured Control Plane connection mode for the macOS desktop app.
 */
export type DesktopConnectionMode = (typeof DesktopConnectionModeValues)[number];

/**
 * Where the desktop app's configured Control Plane connection came from.
 */
export const DesktopConnectionSourceValues = ["env", "file", "default"] as const;
/**
 * Where the desktop app's configured Control Plane connection came from.
 */
export type DesktopConnectionSource = (typeof DesktopConnectionSourceValues)[number];

/**
 * Safe UI-facing snapshot of active vs configured desktop Control Plane connection mode.
 */
export type DesktopConnectionSnapshot = { activeMode: DesktopConnectionMode, activeUrl?: string, activeLabel?: string, configuredMode: DesktopConnectionMode, configuredUrl?: string, configuredLabel?: string, tokenHint?: string, source: DesktopConnectionSource, restartRequired: boolean, };

/**
 * Request payload for `host.connectionSave`.
 */
export type ConnectionSaveRequest = { url: string, token?: string, pairCode?: string, deviceName?: string, label?: string, };

export const HostSoundNameValues = ["tap", "nope", "pick", "open", "close", "water", "spray", "weed", "harvest", "shovel", "plant", "ripe", "bug", "coin", "levelUp", "achievement", "arrive", "rustle", "splash", "thud", "woof", "yip", "pant", "meow", "mew", "purr", "voiceOn", "ring", "voiceOff"] as const;
export type HostSoundName = (typeof HostSoundNameValues)[number];

export type HostFontPayload = { monoFont?: string, terminalFontSize?: number, uiFontSize?: number, };

export const HostIslandTriggerModeValues = ["always", "activeOrWaiting", "alertsOnly"] as const;
export type HostIslandTriggerMode = (typeof HostIslandTriggerModeValues)[number];

export const HostIslandCompactStyleValues = ["avatarsAndAction", "countDots", "minimalBar"] as const;
export type HostIslandCompactStyle = (typeof HostIslandCompactStyleValues)[number];

export const HostIslandAgentVisibilityValues = ["pinned", "normal", "alertsOnly", "muted"] as const;
export type HostIslandAgentVisibility = (typeof HostIslandAgentVisibilityValues)[number];

export type HostIslandAgentPolicy = { visibility?: HostIslandAgentVisibility, ringTone?: string, showRuntimeBadge?: boolean, };

export type HostIslandPayload = { enabled?: boolean, triggerMode?: HostIslandTriggerMode, compactStyle?: HostIslandCompactStyle, redactDetails?: boolean, agentPolicies?: { [key in string]: HostIslandAgentPolicy }, };

export type HostNotifyPayload = { title: string, body: string, };

export type HostTrayPayload = { title: string, lines: Array<string>, };

export type HostOpenTerminalPayload = { cwd: string, title?: string, command?: string, };

export type HostOpenUrlPayload = { url: string, };

export type HostOpenFilePayload = { path: string, worktree?: string, };

export type HostSaveFilePayload = { path: string, name?: string, };

export type HostIdPayload = { id?: string, };

export type HostVoiceMutePayload = { id?: string, muted: boolean, };

export type HostVoiceSayPayload = { id?: string, text: string, };

export type HostPlayAudioPayload = { path: string, position?: number, };

export type HostPlaySoundPayload = { name: HostSoundName, };

export type HostReadFilePayload = { path: string, };

export type HostSha256Payload = { text: string, };

export type HostRandomBytesPayload = { length: number, };

export type HostQrPayload = { text: string, border?: number, };

/**
 * Installed or queried metadata for a local macOS note applet `.app` bundle.
 */
export type NoteAppletInfo = { noteId: string, noteType: string, appName: string, bundleId: string, bundlePath: string, alwaysOnTop: boolean, installed: boolean, };

/**
 * Request payload for `host.appletInstall`.
 */
export type HostAppletInstallPayload = { noteId: string, noteType: string, appName: string, alwaysOnTop: boolean, };

/**
 * Request payload for `host.appletUninstall` and `host.appletOpen`.
 */
export type HostAppletIdPayload = { noteId: string, };

/**
 * Result payload returned by `host.appletUninstall`.
 */
export type AppletRemoveResult = { removed: boolean, bundlePath?: string, };

/**
 * Result payload returned by `host.appletOpen`.
 */
export type AppletOpenResult = { opened: boolean, bundlePath: string, };

/**
 * Request payload for `host.captureWebView`.
 */
export type HostCaptureWebViewPayload = { width?: number, height?: number, };

/**
 * Request payload for `host.vdpDiscover`.
 */
export type HostVdpDiscoverPayload = { extraHomes?: Array<string>, };

/**
 * Request payload for `host.vdpCall`.
 */
export type HostVdpCallPayload = { wsUrl?: string, port?: number, token?: string, method: string, params?: unknown, sessionId?: string, timeoutMs?: number, };

/**
 * Captured raster image returned by `host.captureWebView`.
 */
export type HostCapturedImage = { mime: string, data: string, width: number, height: number, };

/**
 * Status snapshot for the bundled CLI symlink (`host.cliState` / `cliInstall` / `cliRemove`).
 */
export type HostCommandLineState = { command: string, link: string, installed: boolean, onPath: boolean, taken: boolean, };

/**
 * Encoded QR code grid including its quiet zone (`'1'` = dark, `'0'` = light).
 */
export type QrMatrix = { size: number, rows: Array<string>, };

/**
 * Local regular file metadata returned by `host.pickFile`.
 */
export type HostLocalFile = { path: string, name: string, type: string, size: number, };

/**
 * Local directory metadata returned by `host.pickFolder`.
 */
export type HostLocalFolder = { path: string, name: string, git: boolean, };

/**
 * Runtime backend used to evaluate and render a local Dolly video project.
 */
export const HostVideoEngineKindValues = ["standalone", "dollyTsx"] as const;
/**
 * Runtime backend used to evaluate and render a local Dolly video project.
 */
export type HostVideoEngineKind = (typeof HostVideoEngineKindValues)[number];

/**
 * Classification of a file inside a local Dolly video project folder.
 */
export const HostVideoFileKindValues = ["Manifest", "Script", "Spec", "Audio", "Asset", "Other"] as const;
/**
 * Classification of a file inside a local Dolly video project folder.
 */
export type HostVideoFileKind = (typeof HostVideoFileKindValues)[number];

/**
 * One scene segment in a local Dolly video project manifest (`dolly.json`).
 */
export type HostVideoSceneEntry = { id: string, label: string, file: string, startSecs: number, durationSecs: number, };

/**
 * One audio track entry in a local Dolly video project manifest (`dolly.json`).
 */
export type HostVideoAudioTrack = { id: string, label: string, file: string, startSecs: number, gain: number, };

/**
 * One discovered file inside a local Dolly video project folder.
 */
export type HostVideoProjectFile = { path: string, name: string, kind: HostVideoFileKind, bytes: number, modifiedMs: number, };

/**
 * Scanned snapshot of a local directory-based Dolly video project (`host.videoScan` / `host.videoInit`).
 */
export type HostVideoProject = { root: string, name: string, hasManifest: boolean, engineKind: HostVideoEngineKind, width: number, height: number, fps: number, durationSecs: number, entry: string, activeEntry?: string, audioWav?: string, scenes: Array<HostVideoSceneEntry>, audioTracks: Array<HostVideoAudioTrack>, files: Array<HostVideoProjectFile>, };

/**
 * Summary of one local Dolly video project folder inside the default videos directory.
 */
export type HostVideoProjectSummary = { root: string, name: string, hasManifest: boolean, modifiedMs: number, };

/**
 * Default workspace videos root (`<work_root>/videos`) and any discovered local projects (`host.videoDefaultRoot`).
 */
export type HostVideoDefaultRoot = { root: string, projects: Array<HostVideoProjectSummary>, };

/**
 * Request payload for `host.videoScan`.
 */
export type HostVideoScanPayload = { root: string, };

/**
 * Request payload for `host.videoInit`. When `root` is omitted, creates `<work_root>/videos/<slug(name)>`.
 */
export type HostVideoInitPayload = { root?: string, name?: string, };

/**
 * Request payload for `host.videoReadFile`.
 */
export type HostVideoReadFilePayload = { root: string, path: string, };

/**
 * UTF-8 file contents returned by `host.videoReadFile`.
 */
export type HostVideoFileContent = { path: string, content: string, bytes: number, };

/**
 * Request payload for `host.videoWriteFile`.
 */
export type HostVideoWriteFilePayload = { root: string, path: string, content: string, };

/**
 * Write receipt returned by `host.videoWriteFile`.
 */
export type HostVideoWriteResult = { path: string, bytes: number, sha256: string, };

/**
 * Request payload for `host.videoExportFrame`.
 */
export type HostVideoExportFramePayload = { root: string, entry: string, timeSecs: number, dark: boolean, outPath?: string, };

/**
 * Request payload for `host.videoExportMp4` (native H.264 MP4 via Apple `AVAssetWriter`).
 */
export type HostVideoExportMp4Payload = { root: string,
/**
 * Optional single scene entry path; when omitted, exports all manifest scenes in order.
 */
entry?: string, fps?: number, width?: number, height?: number, dark: boolean, outPath?: string, };

/**
 * Export receipt returned by `host.videoExportFrame` and `host.videoExportMp4`.
 */
export type HostVideoExportResult = { saved: boolean, outPath?: string, bytes: number, sha256?: string, frames?: number, durationSecs?: number, };

/**
 * Native live-voice playback/call phase (`host.voice*`).
 */
export const HostLiveVoicePhaseValues = ["idle", "connecting", "live", "reconnecting", "stopping"] as const;
/**
 * Native live-voice playback/call phase (`host.voice*`).
 */
export type HostLiveVoicePhase = (typeof HostLiveVoicePhaseValues)[number];

/**
 * Real-time conversational turn sub-state during an active live voice call.
 */
export const HostLiveVoiceTurnPhaseValues = ["idle", "listening", "userSpeaking", "thinking", "assistantSpeaking", "delegating"] as const;
/**
 * Real-time conversational turn sub-state during an active live voice call.
 */
export type HostLiveVoiceTurnPhase = (typeof HostLiveVoiceTurnPhaseValues)[number];

/**
 * Snapshot returned by `host.voice*` bridge operations.
 */
export type HostLiveVoiceState = { phase: HostLiveVoicePhase, muted: boolean, micLevel: number, problem: string | null, heard: string, said: string, turnPhase: HostLiveVoiceTurnPhase, reconnectAttempt: number, micSilentWarning: boolean, trajectory?: SessionTrajectoryProjection, };

/**
 * Native ASR dictation phase (`host.asr*`).
 */
export const HostAsrPhaseValues = ["idle", "connecting", "listening", "finishing", "polishing"] as const;
/**
 * Native ASR dictation phase (`host.asr*`).
 */
export type HostAsrPhase = (typeof HostAsrPhaseValues)[number];

/**
 * Snapshot returned by `host.asr*` bridge operations.
 */
export type HostAsrState = { phase: HostAsrPhase, micLevel: number, text: string, partial: string, rawText?: string, problem: string | null, };

/**
 * Native speech-stream playback phase (`host.speech*`).
 */
export const HostSpeechAudioPhaseValues = ["idle", "playing", "draining", "stopping"] as const;
/**
 * Native speech-stream playback phase (`host.speech*`).
 */
export type HostSpeechAudioPhase = (typeof HostSpeechAudioPhaseValues)[number];

/**
 * Snapshot returned by `host.speech*` bridge operations.
 */
export type HostSpeechAudioState = { phase: HostSpeechAudioPhase, problem: string | null, };

/**
 * Farm phone call history entry tracked by the diorama shell.
 */
export type HostPhoneCallLog = { call: InboxItem, answered: boolean, };

/**
 * The `host.params` every hosted view opens with: which view, in what locale, motion and connection.
 * The shell fills `locale`, `motion` and `connectionMode` when the caller leaves them out.
 */
export type HostViewParams = { view?: string, locale?: Locale, motion?: HostMotionChoice, route?: string, role?: string, assetsDir?: string, globalShell?: boolean, connectionMode?: DesktopConnectionMode, };

/**
 * The `host.params` of a workspace chat pane (`workspace-chat`).
 */
export type HostChatPaneParams = { tabId: number, cwd: string, repo?: string, sessionId: string, runtime: string, title?: string, };

/**
 * The `host.params` of a farm form the diorama opens: a plot (`station`) or a helper.
 */
export type HostFarmFormParams = { repo: string, station?: number, session?: string, issue?: string, kind: string, helperId?: string, helperName?: string, helperRole?: string, agentId?: string, };

/**
 * The farm phone's calls: the one ringing, the missed ones, and the history.
 */
export type HostFarmCalls = { open: boolean, narrow: boolean, ringing: InboxItem | null, missed: Array<InboxItem>, log: Array<HostPhoneCallLog>, };

/**
 * The `host.params` of the farm phone overlay (`farm-phone`).
 */
export type HostFarmPhoneParams = { unfolded: boolean, calls: HostFarmCalls, };

/**
 * The `host.params` of the devtools view: docked in the window or in its own.
 */
export type HostDevToolsParams = { detached: boolean, };

/**
 * Where the window's traffic lights leave room for the page's title bar.
 */
export type HostTitleBar = { top: number, left: number, };

/**
 * One thing the native host can do for a page (`HostInfo::capabilities`).
 */
export const HostCapabilityValues = ["notify", "tray", "locale", "reveal", "theme", "motion", "island", "font", "openTerminal", "openUrl", "openFile", "assetsDir", "playAudio", "readFile", "commandLine", "pickFile", "pickFolder", "saveFile", "update", "mossVoice", "applet", "captureWebView", "vdp"] as const;
/**
 * One thing the native host can do for a page (`HostInfo::capabilities`).
 */
export type HostCapability = (typeof HostCapabilityValues)[number];

/**
 * The Dynamic Island settings (`host.island`'s answer, and part of `host.info`).
 */
export type HostIslandSettings = { islandEnabled: boolean, islandTriggerMode: HostIslandTriggerMode, islandCompactStyle: HostIslandCompactStyle, islandRedactDetails: boolean, islandAgentPolicies: { [key in string]: HostIslandAgentPolicy }, };

/**
 * What the native host is and the settings it keeps (`host.info`).
 */
export type HostInfo = { version: string, titleBar: HostTitleBar, monoFont: string, monoFonts: Array<string>, terminalFontSize: number, uiFontSize: number, theme: HostThemeChoice,
/**
 * The motion in effect: `off` when the environment turns animation off.
 */
motion: HostMotionChoice, capabilities: Array<HostCapability>, islandEnabled: boolean, islandTriggerMode: HostIslandTriggerMode, islandCompactStyle: HostIslandCompactStyle, islandRedactDetails: boolean, islandAgentPolicies: { [key in string]: HostIslandAgentPolicy }, };

/**
 * The fonts in effect after `host.font`.
 */
export type HostFontSettings = { monoFont: string, terminalFontSize: number, uiFontSize: number, };

/**
 * The terminal pane `host.openTerminal` opened.
 */
export type HostOpenedTerminal = { terminalId: string, };

/**
 * Whether `host.saveFile` wrote the copy (`false`: the user canceled the panel).
 */
export type HostSavedFile = { saved: boolean, };

/**
 * A local file's bytes (base64), media type and name (`host.readFile`).
 */
export type HostFileBytes = { data: string, type: string, name: string, };

/**
 * VibeValley's bundled Papertrails assets root (`host.assetsDir`).
 */
export type HostAssetsDir = { path: string, };

/**
 * Lowercase hex (`host.sha256`, `host.randomBytes`).
 */
export type HostHex = { hex: string, };

/**
 * Why an update has to be installed by hand.
 */
export const UpdateManualValues = ["diskImage", "translocated", "readOnly", "noBuild"] as const;
/**
 * Why an update has to be installed by hand.
 */
export type UpdateManual = (typeof UpdateManualValues)[number];

/**
 * What kind of failure stopped an update.
 */
export const UpdateFailureKindValues = ["network", "rateLimit", "integrity", "signature", "permission", "install", "unknown"] as const;
/**
 * What kind of failure stopped an update.
 */
export type UpdateFailureKind = (typeof UpdateFailureKindValues)[number];

/**
 * The app's own update, as `host.update*` answer and the `update_state` event sends it; `version` is the running one.
 */
export type UpdateState = { "_tag": "disabled", version: string, } | { "_tag": "idle", version: string, checkedAt?: number, } | { "_tag": "checking", version: string, } | { "_tag": "downloading", version: string, next: string, percent: number, downloadedBytes: number, totalBytes: number, speedBps?: number, } | { "_tag": "verifying", version: string, next: string, } | { "_tag": "ready", version: string, next: string, notes: Array<string>, newFarm: boolean, page: string, } | { "_tag": "installing", version: string, next: string, } | { "_tag": "manual", version: string, next: string, why: UpdateManual, page: string, } | { "_tag": "failed", version: string, why: string, kind?: UpdateFailureKind, page?: string, };

/**
 * The devtools frame `devtools_visible`: whether the docked overlay is open.
 */
export type HostDevToolsVisibility = { visible: boolean, };

/**
 * The devtools frame `inspector`: whether the element picker is on, and what it last hit.
 */
export type HostInspectorFrame = { inspecting: boolean, selection: VdpUiInspectAtResult | null, };

/**
 * A key the farm phone's game hears released (`farm-key-up`).
 */
export const HostFarmKeyValues = ["down", "x"] as const;
/**
 * A key the farm phone's game hears released (`farm-key-up`).
 */
export type HostFarmKey = (typeof HostFarmKeyValues)[number];

/**
 * Every `host.*` bridge call answered by the native shell, decoded once at the boundary.
 */
export type HostOp = { "op": "host.info" } | { "op": "host.updateState" } | { "op": "host.updateCheck" } | { "op": "host.updateInstall" } | { "op": "host.cliState" } | { "op": "host.cliInstall" } | { "op": "host.cliRemove" } | { "op": "host.cliReplace" } | { "op": "host.font", "payload": HostFontPayload } | { "op": "host.notify", "payload": HostNotifyPayload } | { "op": "host.tray", "payload": HostTrayPayload } | { "op": "host.locale", "payload": Locale } | { "op": "host.reveal", "payload": string } | { "op": "host.theme", "payload": HostThemeChoice } | { "op": "host.motion", "payload": HostMotionChoice } | { "op": "host.island", "payload": HostIslandPayload } | { "op": "host.openTerminal", "payload": HostOpenTerminalPayload } | { "op": "host.openUrl", "payload": HostOpenUrlPayload } | { "op": "host.openFile", "payload": HostOpenFilePayload } | { "op": "host.pickFile" } | { "op": "host.pickFolder" } | { "op": "host.saveFile", "payload": HostSaveFilePayload } | { "op": "host.speechState", "payload": HostIdPayload } | { "op": "host.speechStart", "payload": HostIdPayload } | { "op": "host.speechStop", "payload": HostIdPayload } | { "op": "host.asrState", "payload": HostIdPayload } | { "op": "host.asrStart", "payload": HostIdPayload } | { "op": "host.asrStop", "payload": HostIdPayload } | { "op": "host.voiceState", "payload": HostIdPayload } | { "op": "host.voiceStart", "payload": HostIdPayload } | { "op": "host.voiceStop", "payload": HostIdPayload } | { "op": "host.voiceMute", "payload": HostVoiceMutePayload } | { "op": "host.voiceSay", "payload": HostVoiceSayPayload } | { "op": "host.playAudio", "payload": HostPlayAudioPayload } | { "op": "host.playSound", "payload": HostPlaySoundPayload } | { "op": "host.stopAudio" } | { "op": "host.readFile", "payload": HostReadFilePayload } | { "op": "host.assetsDir" } | { "op": "host.sha256", "payload": HostSha256Payload } | { "op": "host.randomBytes", "payload": HostRandomBytesPayload } | { "op": "host.qr", "payload": HostQrPayload } | { "op": "host.appletList" } | { "op": "host.appletInstall", "payload": HostAppletInstallPayload } | { "op": "host.appletUninstall", "payload": HostAppletIdPayload } | { "op": "host.appletOpen", "payload": HostAppletIdPayload } | { "op": "host.captureWebView", "payload": HostCaptureWebViewPayload } | { "op": "host.vdpDiscover", "payload": HostVdpDiscoverPayload } | { "op": "host.vdpCall", "payload": HostVdpCallPayload } | { "op": "host.codeCommitFiles", "payload": HostCodeCommitFilesPayload } | { "op": "host.codeSearchFiles", "payload": HostCodeSearchFilesPayload } | { "op": "host.videoDefaultRoot" } | { "op": "host.videoScan", "payload": HostVideoScanPayload } | { "op": "host.videoInit", "payload": HostVideoInitPayload } | { "op": "host.videoReadFile", "payload": HostVideoReadFilePayload } | { "op": "host.videoWriteFile", "payload": HostVideoWriteFilePayload } | { "op": "host.videoExportFrame", "payload": HostVideoExportFramePayload } | { "op": "host.videoExportMp4", "payload": HostVideoExportMp4Payload };
