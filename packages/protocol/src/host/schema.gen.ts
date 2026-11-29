// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import { Locale } from "../common/schema.gen";
import * as T from "./shapes.gen";

export const HostPanel = z.enum(T.HostPanelValues) satisfies Codec<T.HostPanel>;
export const HostRailRunningState = z.enum(T.HostRailRunningStateValues) satisfies Codec<T.HostRailRunningState>;
export const HostPaletteMode = z.enum(T.HostPaletteModeValues) satisfies Codec<T.HostPaletteMode>;
export const HostThemeChoice = z.enum(T.HostThemeChoiceValues) satisfies Codec<T.HostThemeChoice>;
export const HostMotionChoice = z.enum(T.HostMotionChoiceValues) satisfies Codec<T.HostMotionChoice>;
export const HostOpeningPhase = z.enum(T.HostOpeningPhaseValues) satisfies Codec<T.HostOpeningPhase>;
export const DesktopConnectionMode = z.enum(T.DesktopConnectionModeValues) satisfies Codec<T.DesktopConnectionMode>;
export const DesktopConnectionSource = z.enum(T.DesktopConnectionSourceValues) satisfies Codec<T.DesktopConnectionSource>;
export const HostSoundName = z.enum(T.HostSoundNameValues) satisfies Codec<T.HostSoundName>;
export const HostIslandTriggerMode = z.enum(T.HostIslandTriggerModeValues) satisfies Codec<T.HostIslandTriggerMode>;
export const HostIslandCompactStyle = z.enum(T.HostIslandCompactStyleValues) satisfies Codec<T.HostIslandCompactStyle>;
export const HostIslandAgentVisibility = z.enum(T.HostIslandAgentVisibilityValues) satisfies Codec<T.HostIslandAgentVisibility>;
export const HostLiveVoicePhase = z.enum(T.HostLiveVoicePhaseValues) satisfies Codec<T.HostLiveVoicePhase>;
export const HostAsrPhase = z.enum(T.HostAsrPhaseValues) satisfies Codec<T.HostAsrPhase>;
export const HostSpeechAudioPhase = z.enum(T.HostSpeechAudioPhaseValues) satisfies Codec<T.HostSpeechAudioPhase>;

export const HostRailWorktree = z.object({
  path: z.string(),
  branch: z.exactOptional(z.string()),
  main: z.boolean(),
}) satisfies Codec<T.HostRailWorktree>;

export const HostRailTab = z.object({
  id: z.number(),
  title: z.string(),
  active: z.boolean(),
  kind: z.string(),
  running: z.exactOptional(z.boolean()),
  runningState: z.exactOptional(HostRailRunningState),
  runningAgent: z.exactOptional(z.string()),
  runningLabel: z.exactOptional(z.string()),
  attention: z.exactOptional(z.boolean()),
}) satisfies Codec<T.HostRailTab>;

export const HostRailProject = z.object({
  id: z.number(),
  name: z.string(),
  path: z.string(),
  initials: z.string(),
  active: z.boolean(),
  attention: z.boolean(),
  terminals: z.number(),
  shortcut: z.exactOptional(z.string()),
  branch: z.exactOptional(z.string()),
  mainRoot: z.exactOptional(z.string()),
  worktrees: z.exactOptional(z.array(HostRailWorktree)),
  tabs: z.exactOptional(z.array(HostRailTab)),
}) satisfies Codec<T.HostRailProject>;

export const HostRailFrame = z.object({
  projects: z.array(HostRailProject),
  panel: HostPanel,
  inspectorOpen: z.exactOptional(z.boolean()),
}) satisfies Codec<T.HostRailFrame>;

export const HostGitFileRow = z.object({
  path: z.string(),
  code: z.string(),
  tone: z.string(),
}) satisfies Codec<T.HostGitFileRow>;

export const HostGitBranch = z.object({
  name: z.string(),
  head: z.boolean(),
  upstream: z.exactOptional(z.string()),
}) satisfies Codec<T.HostGitBranch>;

export const HostGitWorktree = z.object({
  path: z.string(),
  branch: z.exactOptional(z.string()),
  main: z.boolean(),
  locked: z.boolean(),
  current: z.boolean(),
  changed: z.number(),
  conflicts: z.number(),
  ahead: z.number(),
  behind: z.number(),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.HostGitWorktree>;

export const HostGitCommit = z.object({
  id: z.string(),
  short: z.string(),
  summary: z.string(),
  author: z.string(),
  time: z.number(),
}) satisfies Codec<T.HostGitCommit>;

export const HostGitPanelFrame = z.object({
  repo: z.boolean(),
  branch: z.exactOptional(z.string()),
  head: z.exactOptional(z.string()),
  upstream: z.exactOptional(z.string()),
  ahead: z.exactOptional(z.number()),
  behind: z.exactOptional(z.number()),
  staged: z.exactOptional(z.array(HostGitFileRow)),
  changes: z.exactOptional(z.array(HostGitFileRow)),
  conflicts: z.exactOptional(z.array(HostGitFileRow)),
  branches: z.exactOptional(z.array(HostGitBranch)),
  worktrees: z.exactOptional(z.array(HostGitWorktree)),
  log: z.exactOptional(z.array(HostGitCommit)),
  error: z.exactOptional(z.string()),
  busy: z.boolean(),
}) satisfies Codec<T.HostGitPanelFrame>;

export const HostPaletteCommand = z.object({
  id: z.string(),
  label: z.string(),
  detail: z.exactOptional(z.string()),
  group: z.string(),
  shortcut: z.exactOptional(z.string()),
}) satisfies Codec<T.HostPaletteCommand>;

export const HostPaletteFileMatch = z.object({
  id: z.string(),
  label: z.string(),
  detail: z.string(),
  indices: z.array(z.number()),
}) satisfies Codec<T.HostPaletteFileMatch>;

export const HostPaletteSearchHit = z.object({
  id: z.string(),
  label: z.string(),
  detail: z.string(),
  ranges: z.array(z.tuple([z.number(), z.number()])),
}) satisfies Codec<T.HostPaletteSearchHit>;

export const DesktopConnectionSnapshot = z.object({
  activeMode: DesktopConnectionMode,
  activeUrl: z.exactOptional(z.string()),
  activeLabel: z.exactOptional(z.string()),
  configuredMode: DesktopConnectionMode,
  configuredUrl: z.exactOptional(z.string()),
  configuredLabel: z.exactOptional(z.string()),
  tokenHint: z.exactOptional(z.string()),
  source: DesktopConnectionSource,
  restartRequired: z.boolean(),
}) satisfies Codec<T.DesktopConnectionSnapshot>;

export const ConnectionSaveRequest = z.object({
  url: z.string(),
  token: z.exactOptional(z.string()),
  pairCode: z.exactOptional(z.string()),
  deviceName: z.exactOptional(z.string()),
  label: z.exactOptional(z.string()),
}) satisfies Codec<T.ConnectionSaveRequest>;

export const HostFontPayload = z.object({
  monoFont: z.exactOptional(z.string()),
  terminalFontSize: z.exactOptional(z.number()),
  uiFontSize: z.exactOptional(z.number()),
}) satisfies Codec<T.HostFontPayload>;

export const HostIslandAgentPolicy = z.object({
  visibility: z.exactOptional(HostIslandAgentVisibility),
  ringTone: z.exactOptional(z.string()),
  showRuntimeBadge: z.exactOptional(z.boolean()),
}) satisfies Codec<T.HostIslandAgentPolicy>;

export const HostNotifyPayload = z.object({
  title: z.string(),
  body: z.string(),
}) satisfies Codec<T.HostNotifyPayload>;

export const HostTrayPayload = z.object({
  title: z.string(),
  lines: z.array(z.string()),
}) satisfies Codec<T.HostTrayPayload>;

export const HostOpeningPayload = z.object({
  phase: HostOpeningPhase,
  progress: z.number(),
}) satisfies Codec<T.HostOpeningPayload>;

export const HostOpenTerminalPayload = z.object({
  cwd: z.string(),
  title: z.exactOptional(z.string()),
  command: z.exactOptional(z.string()),
}) satisfies Codec<T.HostOpenTerminalPayload>;

export const HostOpenUrlPayload = z.object({
  url: z.string(),
}) satisfies Codec<T.HostOpenUrlPayload>;

export const HostOpenFilePayload = z.object({
  path: z.string(),
  worktree: z.exactOptional(z.string()),
}) satisfies Codec<T.HostOpenFilePayload>;

export const HostSaveFilePayload = z.object({
  path: z.string(),
  name: z.exactOptional(z.string()),
}) satisfies Codec<T.HostSaveFilePayload>;

export const HostIdPayload = z.object({
  id: z.exactOptional(z.string()),
}) satisfies Codec<T.HostIdPayload>;

export const HostVoiceMutePayload = z.object({
  id: z.exactOptional(z.string()),
  muted: z.boolean(),
}) satisfies Codec<T.HostVoiceMutePayload>;

export const HostPlayAudioPayload = z.object({
  path: z.string(),
  position: z.exactOptional(z.number()),
}) satisfies Codec<T.HostPlayAudioPayload>;

export const HostPlaySoundPayload = z.object({
  name: HostSoundName,
}) satisfies Codec<T.HostPlaySoundPayload>;

export const HostReadFilePayload = z.object({
  path: z.string(),
}) satisfies Codec<T.HostReadFilePayload>;

export const HostSha256Payload = z.object({
  text: z.string(),
}) satisfies Codec<T.HostSha256Payload>;

export const HostRandomBytesPayload = z.object({
  length: z.number(),
}) satisfies Codec<T.HostRandomBytesPayload>;

export const HostQrPayload = z.object({
  text: z.string(),
  border: z.exactOptional(z.number()),
}) satisfies Codec<T.HostQrPayload>;

export const NoteAppletInfo = z.object({
  noteId: z.string(),
  noteType: z.string(),
  appName: z.string(),
  bundleId: z.string(),
  bundlePath: z.string(),
  alwaysOnTop: z.boolean(),
  installed: z.boolean(),
}) satisfies Codec<T.NoteAppletInfo>;

export const HostAppletInstallPayload = z.object({
  noteId: z.string(),
  noteType: z.string(),
  appName: z.string(),
  alwaysOnTop: z.boolean(),
}) satisfies Codec<T.HostAppletInstallPayload>;

export const HostAppletIdPayload = z.object({
  noteId: z.string(),
}) satisfies Codec<T.HostAppletIdPayload>;

export const AppletRemoveResult = z.object({
  removed: z.boolean(),
  bundlePath: z.exactOptional(z.string()),
}) satisfies Codec<T.AppletRemoveResult>;

export const AppletOpenResult = z.object({
  opened: z.boolean(),
  bundlePath: z.string(),
}) satisfies Codec<T.AppletOpenResult>;

export const HostCaptureWebViewPayload = z.object({
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
}) satisfies Codec<T.HostCaptureWebViewPayload>;

export const HostVdpDiscoverPayload = z.object({
  extraHomes: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.HostVdpDiscoverPayload>;

export const HostVdpCallPayload = z.object({
  wsUrl: z.exactOptional(z.string()),
  port: z.exactOptional(z.number()),
  token: z.exactOptional(z.string()),
  method: z.string(),
  params: z.exactOptional(z.unknown()),
  sessionId: z.exactOptional(z.string()),
  timeoutMs: z.exactOptional(z.number()),
}) satisfies Codec<T.HostVdpCallPayload>;

export const HostCapturedImage = z.object({
  mime: z.string(),
  data: z.string(),
  width: z.number(),
  height: z.number(),
}) satisfies Codec<T.HostCapturedImage>;

export const HostCommandLineState = z.object({
  command: z.string(),
  link: z.string(),
  installed: z.boolean(),
  onPath: z.boolean(),
  taken: z.boolean(),
}) satisfies Codec<T.HostCommandLineState>;

export const QrMatrix = z.object({
  size: z.number(),
  rows: z.array(z.string()),
}) satisfies Codec<T.QrMatrix>;

export const HostLocalFile = z.object({
  path: z.string(),
  name: z.string(),
  type: z.string(),
  size: z.number(),
}) satisfies Codec<T.HostLocalFile>;

export const HostLocalFolder = z.object({
  path: z.string(),
  name: z.string(),
  git: z.boolean(),
}) satisfies Codec<T.HostLocalFolder>;

export const HostLiveVoiceState = z.object({
  phase: HostLiveVoicePhase,
  muted: z.boolean(),
  micLevel: z.number(),
  problem: z.string().nullable(),
  heard: z.string(),
  said: z.string(),
}) satisfies Codec<T.HostLiveVoiceState>;

export const HostAsrState = z.object({
  phase: HostAsrPhase,
  micLevel: z.number(),
  text: z.string(),
  partial: z.string(),
  rawText: z.exactOptional(z.string()),
  problem: z.string().nullable(),
}) satisfies Codec<T.HostAsrState>;

export const HostSpeechAudioState = z.object({
  phase: HostSpeechAudioPhase,
  problem: z.string().nullable(),
}) satisfies Codec<T.HostSpeechAudioState>;

export const HostViewParams = z.object({
  view: z.exactOptional(z.string()),
  locale: z.exactOptional(Locale),
  motion: z.exactOptional(HostMotionChoice),
  route: z.exactOptional(z.string()),
  role: z.exactOptional(z.string()),
  assetsDir: z.exactOptional(z.string()),
  globalShell: z.exactOptional(z.boolean()),
  connectionMode: z.exactOptional(DesktopConnectionMode),
}) satisfies Codec<T.HostViewParams>;

export const HostChatPaneParams = z.object({
  tabId: z.number(),
  cwd: z.string(),
  repo: z.exactOptional(z.string()),
  sessionId: z.string(),
  runtime: z.string(),
  title: z.exactOptional(z.string()),
}) satisfies Codec<T.HostChatPaneParams>;

export const HostFarmFormParams = z.object({
  repo: z.string(),
  station: z.exactOptional(z.number()),
  session: z.exactOptional(z.string()),
  issue: z.exactOptional(z.string()),
  kind: z.string(),
  helperId: z.exactOptional(z.string()),
  helperName: z.exactOptional(z.string()),
  helperRole: z.exactOptional(z.string()),
  agentId: z.exactOptional(z.string()),
}) satisfies Codec<T.HostFarmFormParams>;

export const HostDevToolsParams = z.object({
  detached: z.boolean(),
}) satisfies Codec<T.HostDevToolsParams>;
