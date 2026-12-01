// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

/**
 * Loopback discovery record written atomically with `0600` permissions to `$VIBEVALLEY_HOME/debug.json`.
 */
export type VdpEndpointInfo = { protocolVersion: string, pid: number, channel: string, appVersion: string, home: string, port: number, httpUrl: string, wsUrl: string, token: string, startedAt: number, };

/**
 * Kind of inspectable target exposed by `GET /json/list` and `Target.list`.
 */
export const VdpTargetKindValues = ["shell", "view", "diorama", "webview", "server"] as const;
/**
 * Kind of inspectable target exposed by `GET /json/list` and `Target.list`.
 */
export type VdpTargetKind = (typeof VdpTargetKindValues)[number];

/**
 * One inspectable target inside a running VibeValley instance.
 */
export type VdpTarget = { id: string, kind: VdpTargetKind, title: string, url?: string, attached: boolean, };

export type VdpTargetListResult = { targets: Array<VdpTarget>, };

export type VdpScreenshotResult = { mime: string, data: string, width: number, height: number, };

export type VdpPageMetrics = { width: number, height: number, scaleFactor: number, themeDark: boolean, lastFrameMs?: number, };

/**
 * Host-to-client unsolicited notification frame.
 */
export type VdpEvent = { method: string, params?: unknown, sessionId?: string, };

export type VdpBufferedEvent = { id: number, event: VdpEvent, };

export type VdpLogEntriesResult = { entries: Array<VdpBufferedEvent>, latestId: number, };

/**
 * Summary fields extracted from a `Shell.getState` VDP response by DevTools.
 */
export type VdpShellStateSummary = { route?: string, theme_dark?: boolean, };

/**
 * Event parameter fields shared across `Log.entry`, `UI.console`, and `Page.frame` buffered VDP events.
 */
export type VdpLogEventParams = { level?: string, source?: string, view?: string, message?: string, frameMs?: number, timestamp?: number, };

export type VdpUiBounds = { x: number, y: number, width: number, height: number, };

export type VdpUiNode = { testId?: string, role?: string, text?: string, route?: string, source?: string, bounds?: VdpUiBounds, pressable?: boolean, children?: Array<VdpUiNode>, };

export type VdpUiQueryResult = { view: string, nodes: Array<VdpUiNode>, };

export type VdpUiInspectAtResult = { hit: boolean, surface?: string, testId?: string, role?: string, text?: string, route?: string, source?: string, bounds?: VdpUiBounds, };

export type VdpUiGetTreeParams = { view?: string, maxDepth?: number, };

export type VdpUiDumpLayoutParams = { view?: string, maxDepth?: number, };

export type VdpUiQueryParams = { testId?: string, text?: string, role?: string, view?: string, };

export type VdpUiPressParams = { testId: string, view?: string, };

export type VdpUiWaitForParams = { testId?: string, text?: string, view?: string, timeoutMs?: number, };

/**
 * A VDP command's result as another process answered it (`host.vdpCall`): JSON from outside this process, whose shape
 * depends on the command and is that process's to keep.
 */
export type VdpCallResult = unknown;

/**
 * A UI query the desktop VDP bus asks a page's probe to answer, told apart by `method`.
 */
export type VdpUiCall = { "method": "UI.getTree", "params": VdpUiGetTreeParams } | { "method": "UI.dumpLayout", "params": VdpUiDumpLayoutParams } | { "method": "UI.query", "params": VdpUiQueryParams } | { "method": "UI.press", "params": VdpUiPressParams } | { "method": "UI.waitFor", "params": VdpUiWaitForParams };

/**
 * The `vdp_ui_req` event: a [`VdpUiCall`] and the id its answer comes back under.
 */
export type VdpUiRequest = { reqId: string, } & ({ "method": "UI.getTree", "params": VdpUiGetTreeParams } | { "method": "UI.dumpLayout", "params": VdpUiDumpLayoutParams } | { "method": "UI.query", "params": VdpUiQueryParams } | { "method": "UI.press", "params": VdpUiPressParams } | { "method": "UI.waitFor", "params": VdpUiWaitForParams });

/**
 * The `vdp_ui_config` event: whether the page forwards its console to the VDP log.
 */
export type VdpUiConfig = { logEnabled: boolean, };
