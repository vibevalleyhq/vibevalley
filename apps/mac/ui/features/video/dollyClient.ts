import { host, nativeComponent } from "nsh";

import { api } from "../../infra/api";
import { callNative, onNativeEvent } from "../../infra/bridge";

export type DollyEngineKind = "dollyTsx" | "standalone";
export type DollyZoomMode = "fit" | "fill" | "50%" | "100%" | "200%";

export interface DollyCatalogProject {
  readonly name: string;
  readonly project: string;
  readonly root: string;
  readonly entryPath: string;
  readonly engineKind: DollyEngineKind;
  readonly width: number;
  readonly height: number;
  readonly fps: number;
  readonly built: boolean;
  readonly stale: boolean;
  readonly isMain: boolean;
  readonly blurb?: string | null;
  readonly aspect?: string | null;
  readonly posterPath?: string | null;
  readonly atlasPath?: string | null;
  readonly duration?: number | null;
  readonly thumbsColumns?: number | null;
  readonly thumbsRows?: number | null;
  readonly thumbsTimes?: readonly number[];
  readonly renderedBytes?: number | null;
  readonly renderedDay?: string | null;
  readonly modifiedEpoch?: number | null;
}

export interface DollyCatalogResponse {
  readonly ok: boolean;
  readonly repoRoot: string;
  readonly videosRoot: string;
  readonly engineAvailable: boolean;
  readonly projects: readonly DollyCatalogProject[];
}

export interface DollyOutlineBounds {
  readonly x: number;
  readonly y: number;
  readonly w: number;
  readonly h: number;
}

export interface DollyOutlineProp {
  readonly name: string;
  readonly value?: unknown;
  readonly source?: string | null;
  readonly timeline?: boolean;
}

export interface DollyOutlineNode {
  readonly id: number;
  readonly kind: string;
  readonly key?: string | null;
  readonly label?: string | null;
  readonly bounds?: DollyOutlineBounds | null;
  readonly opacity?: number | null;
  readonly props?: readonly DollyOutlineProp[];
  readonly children?: readonly DollyOutlineNode[];
}

export interface DollyOutlinePayload {
  readonly kind?: string;
  readonly nodes?: readonly DollyOutlineNode[];
}

export interface DollyOpenScene {
  readonly name: string;
  readonly start: number;
  readonly duration: number;
}

export interface DollyOpenResult {
  readonly project: string;
  readonly seconds: number;
  readonly frames: number;
  readonly fps: number;
  readonly width: number;
  readonly height: number;
  readonly kind: string;
  readonly frame: number;
  readonly t: number;
  readonly drawMs: number;
  readonly scenes?: readonly DollyOpenScene[];
  readonly outline?: DollyOutlinePayload;
}

export interface DollySeekResult {
  readonly frame: number;
  readonly t: number;
  readonly drawMs?: number;
  readonly outline?: DollyOutlinePayload;
}

export interface DollyFrameTick {
  readonly frame: number;
  readonly t: number;
  readonly drawMs?: number;
  readonly playing?: boolean;
  readonly prefetchHits?: number;
  readonly prefetchMisses?: number;
  readonly cachedCount?: number;
}

export interface DollyAudioReady {
  readonly project: string;
  readonly hasSound: boolean;
  readonly duration?: number;
  readonly waveCount?: number;
  readonly waveLayers?: readonly string[];
  readonly error?: string | null;
}

export interface DollyActivityLook {
  readonly id: number;
  readonly project?: string;
  readonly tool?: string;
  readonly at?: number;
  readonly to?: number | null;
  readonly failure?: string | null;
}

export interface DollyActivityLog {
  readonly seq?: number;
  readonly level?: string;
  readonly message?: string;
  readonly t?: number;
}

export interface DollyActivityResponse {
  readonly looks?: readonly DollyActivityLook[];
  readonly logs?: readonly DollyActivityLog[];
}

export interface PerfStatSummary {
  readonly count: number;
  readonly meanMs: number;
  readonly p50Ms: number;
  readonly p95Ms: number;
  readonly p99Ms: number;
  readonly maxMs: number;
  readonly onePctLowFps?: number | null;
  readonly hitchPct?: number | null;
}

export interface PerfHitchOffender {
  readonly seq: number;
  readonly kind: string;
  readonly label: string;
  readonly ms: number;
  readonly route: string;
  readonly atMs: number;
  readonly severe: boolean;
}

export interface PerfResponsivenessSnapshot {
  readonly status: "healthy" | "degraded" | "stalled";
  readonly activeRoute: string;
  readonly hitchCount50ms: number;
  readonly severeFreezeCount200ms: number;
  readonly inputToPaint: PerfStatSummary;
  readonly heartbeatStalls: PerfStatSummary;
  readonly slowHostOps: PerfStatSummary;
  readonly recentOffenders: readonly PerfHitchOffender[];
}

export interface DollyPerfSnapshot {
  readonly activeFps?: number | null;
  readonly responsiveness?: PerfResponsivenessSnapshot;
}

export interface DollyViewportProps {
  readonly showBoxes: boolean;
  readonly showIds: boolean;
  readonly showSafe: boolean;
  readonly opening: boolean;
  readonly dark: boolean;
  readonly selectedId: number | null;
  readonly zoomMode: string;
}

export interface DollyViewportEvents {
  readonly select: { readonly id: number | null };
  readonly targetWidth: { readonly width: number };
  readonly resetZoom: Record<string, never>;
}

export const NativeDollyViewport = nativeComponent<DollyViewportProps, DollyViewportEvents>("vv.dolly-viewport", {
  props: ["showBoxes", "showIds", "showSafe", "opening", "dark", "selectedId", "zoomMode"],
  events: ["select", "targetWidth", "resetZoom"],
});

export interface DollyTimelineProps {
  readonly frame: number;
  readonly totalFrames: number;
  readonly fps: number;
  readonly playing: boolean;
  readonly muted: boolean;
  readonly loopEnabled: boolean;
  readonly loopStart: number | null;
  readonly loopEnd: number | null;
  readonly soundMixing: boolean;
  readonly dark: boolean;
  readonly zoom: number;
}

export interface DollyTimelineEvents {
  readonly seek: { readonly frame: number };
  readonly scrubStart: Record<string, never>;
  readonly scrubEnd: { readonly frame?: number };
  readonly setLoopRange: { readonly start: number; readonly end: number; readonly enabled: boolean };
  readonly zoomChange: { readonly zoom: number };
  readonly selectProblem: { readonly seq: number; readonly at: number };
}

export const NativeDollyTimeline = nativeComponent<DollyTimelineProps, DollyTimelineEvents>("vv.dolly-timeline", {
  props: ["frame", "totalFrames", "fps", "playing", "muted", "loopEnabled", "loopStart", "loopEnd", "soundMixing", "dark", "zoom"],
  events: ["seek", "scrubStart", "scrubEnd", "setLoopRange", "zoomChange", "selectProblem"],
});

export interface DollyScrubCardProps {
  readonly posterPath: string;
  readonly atlasPath: string;
  readonly columns: number;
  readonly rows: number;
  readonly count: number;
  readonly times: readonly number[];
  readonly duration: number;
  readonly current: boolean;
  readonly dark: boolean;
}

export interface DollyScrubCardEvents {
  readonly pick: { readonly moved: boolean; readonly time: number };
}

export const NativeDollyScrubCard = nativeComponent<DollyScrubCardProps, DollyScrubCardEvents>("vv.dolly-scrub-card", {
  props: ["posterPath", "atlasPath", "columns", "rows", "count", "times", "duration", "current", "dark"],
  events: ["pick"],
});

export interface DollyMiniWaveProps {
  readonly layer: string;
  readonly color: string;
}

export const NativeDollyMiniWave = nativeComponent<DollyMiniWaveProps>("vv.dolly-mini-wave", {
  props: ["layer", "color"],
});

async function callDolly<T>(name: string, data: unknown = {}, timeout = 60_000): Promise<T | null> {
  if (!host.available()) return null;
  try {
    return await callNative<T>(name, data, { timeout });
  } catch {
    return null;
  }
}

async function callDollyStrict<T>(name: string, data: unknown = {}, timeout = 60_000): Promise<T> {
  if (!host.available()) {
    throw new Error("Host bridge unavailable");
  }
  return callNative<T>(name, data, { timeout });
}

export const dollyClient = {
  catalog: (refresh = false) => callDolly<DollyCatalogResponse>("dolly.catalog", refresh ? { refresh: true } : {}, 15_000),
  openProject: (payload: { readonly project: string; readonly width?: number; readonly at?: number | null }) =>
    callDollyStrict<DollyOpenResult>("dolly.openProject", payload, 120_000),
  seek: (payload: { readonly frame?: number; readonly at?: number; readonly width?: number; readonly fetchOutline?: boolean }) =>
    callDolly<DollySeekResult>("dolly.seek", payload, 30_000),
  scrubStart: () => callDolly<{ readonly scrubbing: boolean }>("dolly.scrubStart", {}, 10_000),
  scrubEnd: (frame?: number) => callDolly<{ readonly frame?: number }>("dolly.scrubEnd", frame === undefined ? {} : { frame }, 15_000),
  play: () => callDolly<{ readonly playing: boolean; readonly frame: number; readonly t: number }>("dolly.play", {}, 15_000),
  pause: () =>
    callDolly<{ readonly playing: boolean; readonly frame: number; readonly t: number; readonly outline?: DollyOutlinePayload }>("dolly.pause", {}, 15_000),
  setLoop: (payload: { readonly enabled: boolean; readonly start?: number | null; readonly end?: number | null; readonly clearRange?: boolean }) =>
    callDolly<{ readonly loopEnabled: boolean }>("dolly.setLoop", payload, 10_000),
  setMuted: (muted: boolean) => callDolly<{ readonly muted: boolean }>("dolly.setMuted", { muted }, 10_000),
  outline: (frame?: number) => callDolly<DollyOutlinePayload>("dolly.outline", frame === undefined ? {} : { frame }, 15_000),
  activity: () => callDolly<DollyActivityResponse>("dolly.activity", {}, 10_000),
  reload: () => callDolly<DollyOpenResult>("dolly.reload", {}, 60_000),
  saveFramePng: () => callDollyStrict<{ readonly path: string }>("dolly.saveFramePng", {}, 15_000),
  copyFramePng: () => callDollyStrict<{ readonly ok: boolean }>("dolly.copyFramePng", {}, 15_000),
  revealInFinder: async (path: string) => {
    if (!host.available()) return null;
    try {
      await api.host.reveal(path);
      return { ok: true } as const;
    } catch {
      return null;
    }
  },
  perfSnapshot: () => callDolly<DollyPerfSnapshot>("dolly.perfSnapshot", {}, 5_000),
  onFrameTick: (listener: (tick: DollyFrameTick | null) => void) => onNativeEvent("frame.tick", (raw) => listener(isDollyFrameTick(raw) ? raw : null)),
  onAudioReady: (listener: (info: DollyAudioReady | null) => void) => onNativeEvent("audio.ready", (raw) => listener(isDollyAudioReady(raw) ? raw : null)),
  onProjectReloaded: (listener: (res: DollyOpenResult | null) => void) =>
    onNativeEvent("project.reloaded", (raw) => listener(isDollyOpenResult(raw) ? raw : null)),
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isDollyFrameTick(value: unknown): value is DollyFrameTick {
  return isRecord(value) && typeof value.frame === "number" && typeof value.t === "number";
}

function isDollyAudioReady(value: unknown): value is DollyAudioReady {
  return isRecord(value) && typeof value.project === "string" && typeof value.hasSound === "boolean";
}

function isDollyOpenResult(value: unknown): value is DollyOpenResult {
  return isRecord(value) && typeof value.project === "string" && typeof value.frames === "number" && typeof value.fps === "number";
}

export function findOutlineNode(nodes: readonly DollyOutlineNode[], id: number | null): DollyOutlineNode | null {
  if (id === null) return null;
  for (const node of nodes) {
    if (node.id === id) return node;
    if (node.children && node.children.length > 0) {
      const hit = findOutlineNode(node.children, id);
      if (hit) return hit;
    }
  }
  return null;
}

export interface FlattenedOutlineRow {
  readonly node: DollyOutlineNode;
  readonly depth: number;
}

export function flattenOutline(nodes: readonly DollyOutlineNode[], query: string, depth = 0): readonly FlattenedOutlineRow[] {
  const needle = query.trim().toLowerCase();
  const out: FlattenedOutlineRow[] = [];
  const walk = (list: readonly DollyOutlineNode[], level: number) => {
    for (const node of list) {
      const text = `${node.kind} ${node.key ?? ""} ${node.label ?? ""} #${node.id}`.toLowerCase();
      const matches = !needle || text.includes(needle);
      if (matches) {
        out.push({ node, depth: level });
      }
      if (node.children && node.children.length > 0) {
        walk(node.children, level + 1);
      }
    }
  };
  walk(nodes, depth);
  return out;
}
