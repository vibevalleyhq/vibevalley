// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

/**
 * Loopback discovery record written atomically with `0600` permissions to `$VIBEVALLEY_HOME/debug.json`.
 */
export type VdpEndpointInfo = { protocolVersion: string, pid: number, channel: string, appVersion: string, home: string, port: number, httpUrl: string, wsUrl: string, token: string, startedAt: number, };

export type VdpUiBounds = { x: number, y: number, width: number, height: number, };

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
