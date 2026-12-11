package motion

// dollyCoreModuleTS implements the built-in virtual module "@dolly/core" directly on moejs.
// Note: @dolly/core's clamp(value, min, max) uses (val, min, max) order (unlike vv:motion/2d's (min, max, val)).
const dollyCoreModuleTS = `
import {
  baking,
  now,
  projectTime,
  useTime,
  fps as vvFps,
  pictureSize as vvPictureSize,
  __setClock,
  __setStageSize,
  DEFAULT,
  Random,
  Origin,
  Center,
  Vector2,
  BBox,
  Color,
  Track,
  createSignal as vvCreateSignal,
  createComputed,
  modify,
  createRef,
  createRefArray,
  createRefMap,
  makeRef,
  makeRefs,
  map,
  range,
  remap,
  clampRemap,
  makeReactiveProject,
} from "vv:motion/_scene2d";

export {
  baking,
  now,
  projectTime,
  useTime,
  DEFAULT,
  Random,
  Origin,
  Center,
  Vector2,
  BBox,
  Color,
  Track,
  createComputed,
  modify,
  createRef,
  createRefArray,
  createRefMap,
  makeRef,
  makeRefs,
  map,
  range,
  remap,
  clampRemap,
};

export function fps(): number {
  const g = globalThis as any;
  return typeof g.__vvStageFPS === "number" && g.__vvStageFPS > 0 ? g.__vvStageFPS : vvFps();
}

export function pictureSize(): [number, number] {
  const g = globalThis as any;
  if (typeof g.__vvStageW === "number" && g.__vvStageW > 0 && typeof g.__vvStageH === "number" && g.__vvStageH > 0) {
    return [g.__vvStageW, g.__vvStageH];
  }
  return vvPictureSize();
}

export function renderWidth(): number {
  return pictureSize()[0];
}

export function param(_name: string, fallback?: any): any {
  return fallback;
}

export function paramChoice<T>(_name: string, _choices: readonly T[], fallback?: T): T | undefined {
  return fallback;
}

export function readJSON<T = any>(relPath: string): T {
  const txt = (globalThis as any).__vvReadAssetText ? (globalThis as any).__vvReadAssetText(relPath) : "";
  if (!txt) return {} as T;
  try {
    return JSON.parse(txt) as T;
  } catch {
    return {} as T;
  }
}

export function createSignal<T = any>(initial?: T | (() => T), lerpFn?: (a: T, b: T, t: number) => T): any {
  return vvCreateSignal(initial, lerpFn);
}

export function createEffect(fn: () => void): () => void {
  if (typeof fn === "function") fn();
  return () => {};
}

// ---- Direction enum ----
export const Direction = {
  Top: 1,
  Bottom: 2,
  Left: 4,
  Right: 8,
  TopLeft: 5,
  TopRight: 9,
  BottomLeft: 6,
  BottomRight: 10,
} as const;

// ---- Math (Dolly argument order: clamp(value, min, max)) ----
export function clamp(value: number, minV = 0, maxV = 1): number {
  return value < minV ? minV : value > maxV ? maxV : value;
}

export function clamp01(v: number): number {
  return v < 0 ? 0 : v > 1 ? 1 : v;
}

export function lerp(a: number, b: number, t: number): number {
  return a + (b - a) * t;
}

export function smoothstep(edge0: number, edge1: number, x: number): number {
  const t = clamp01(edge1 === edge0 ? (x >= edge1 ? 1 : 0) : (x - edge0) / (edge1 - edge0));
  return t * t * (3 - 2 * t);
}

// ---- Easings ----
export function linear(t: number): number { return t; }
export function easeInQuad(t: number): number { return t * t; }
export function easeOutQuad(t: number): number { return 1 - (1 - t) * (1 - t); }
export function easeInOutQuad(t: number): number { return t < 0.5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2; }
export function easeInCubic(t: number): number { return t * t * t; }
export function easeOutCubic(t: number): number { return 1 - Math.pow(1 - t, 3); }
export function easeInOutCubic(t: number, from?: number, to?: number): number {
  const e = t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2;
  return from !== undefined && to !== undefined ? from + (to - from) * e : e;
}
export function easeInQuart(t: number): number { return t * t * t * t; }
export function easeOutQuart(t: number): number { return 1 - Math.pow(1 - t, 4); }
export function easeInOutQuart(t: number): number { return t < 0.5 ? 8 * t * t * t * t : 1 - Math.pow(-2 * t + 2, 4) / 2; }
export function easeInQuint(t: number): number { return t * t * t * t * t; }
export function easeOutQuint(t: number): number { return 1 - Math.pow(1 - t, 5); }
export function easeInOutQuint(t: number): number { return t < 0.5 ? 16 * t * t * t * t * t : 1 - Math.pow(-2 * t + 2, 5) / 2; }
export function easeInSine(t: number): number { return 1 - Math.cos((t * Math.PI) / 2); }
export function easeOutSine(t: number): number { return Math.sin((t * Math.PI) / 2); }
export function easeInOutSine(t: number): number { return -(Math.cos(Math.PI * t) - 1) / 2; }
export function easeInExpo(t: number): number { return t <= 0 ? 0 : Math.pow(2, 10 * t - 10); }
export function easeOutExpo(t: number): number { return t >= 1 ? 1 : 1 - Math.pow(2, -10 * t); }
export function easeInOutExpo(t: number): number {
  if (t <= 0) return 0;
  if (t >= 1) return 1;
  return t < 0.5 ? Math.pow(2, 20 * t - 10) / 2 : (2 - Math.pow(2, -20 * t + 10)) / 2;
}
export function easeInCirc(t: number): number { return 1 - Math.sqrt(Math.max(0, 1 - t * t)); }
export function easeOutCirc(t: number): number { return Math.sqrt(Math.max(0, 1 - Math.pow(t - 1, 2))); }
export function easeInOutCirc(t: number): number {
  return t < 0.5
    ? (1 - Math.sqrt(Math.max(0, 1 - Math.pow(2 * t, 2)))) / 2
    : (Math.sqrt(Math.max(0, 1 - Math.pow(-2 * t + 2, 2))) + 1) / 2;
}
export function easeInBack(t: number): number { const c1 = 1.70158; const c3 = c1 + 1; return c3 * t * t * t - c1 * t * t; }
export function easeOutBack(t: number): number { const c1 = 1.70158; const c3 = c1 + 1; return 1 + c3 * Math.pow(t - 1, 3) + c1 * Math.pow(t - 1, 2); }
export function easeInOutBack(t: number): number {
  const c1 = 1.70158; const c2 = c1 * 1.525;
  return t < 0.5
    ? (Math.pow(2 * t, 2) * ((c2 + 1) * 2 * t - c2)) / 2
    : (Math.pow(2 * t - 2, 2) * ((c2 + 1) * (t * 2 - 2) + c2) + 2) / 2;
}
export function createEaseOutElastic(amplitude = 1, period = 0.3) {
  const a = Math.max(1, amplitude);
  const p = period > 0 ? period : 0.3;
  const s = (p / (2 * Math.PI)) * Math.asin(1 / a);
  return (t: number): number => {
    if (t <= 0) return 0;
    if (t >= 1) return 1;
    return a * Math.pow(2, -10 * t) * Math.sin(((t - s) * (2 * Math.PI)) / p) + 1;
  };
}
export const easeOutElastic = createEaseOutElastic(1, 0.3);
export function easeOutBounce(t: number): number {
  const n1 = 7.5625, d1 = 2.75;
  if (t < 1 / d1) return n1 * t * t;
  if (t < 2 / d1) return n1 * (t -= 1.5 / d1) * t + 0.75;
  if (t < 2.5 / d1) return n1 * (t -= 2.25 / d1) * t + 0.9375;
  return n1 * (t -= 2.625 / d1) * t + 0.984375;
}

export function cubicBezierTiming(x1: number, y1: number, x2: number, y2: number): (t: number) => number {
  const sampleX = (u: number) => ((1 - 3 * x2 + 3 * x1) * u + (3 * x2 - 6 * x1)) * u * u + 3 * x1 * u;
  const sampleY = (u: number) => ((1 - 3 * y2 + 3 * y1) * u + (3 * y2 - 6 * y1)) * u * u + 3 * y1 * u;
  const sampleDX = (u: number) => (3 * (1 - 3 * x2 + 3 * x1) * u + 2 * (3 * x2 - 6 * x1)) * u + 3 * x1;
  return (t: number): number => {
    if (t <= 0) return 0;
    if (t >= 1) return 1;
    let u = t;
    for (let i = 0; i < 6; i++) {
      const dx = sampleDX(u);
      if (Math.abs(dx) < 1e-6) break;
      u -= (sampleX(u) - t) / dx;
      u = clamp01(u);
    }
    return sampleY(u);
  };
}

export function unitStepSpring(seconds: number, omega2: number, decay: number): number {
  if (seconds <= 0) return 0;
  const discriminant = omega2 - decay * decay;
  if (discriminant > 0) {
    const wd = Math.sqrt(discriminant);
    return 1 - Math.exp(-decay * seconds) * (Math.cos(wd * seconds) + (decay / wd) * Math.sin(wd * seconds));
  }
  if (discriminant === 0) return 1 - (1 + decay * seconds) * Math.exp(-decay * seconds);
  const root = Math.sqrt(-discriminant);
  const slow = -omega2 / (decay + root);
  const fast = -decay - root;
  return 1 - (fast * Math.exp(slow * seconds) - slow * Math.exp(fast * seconds)) / (fast - slow);
}

export function springResponse(mass: number, stiffness: number, damping: number): (seconds: number) => number {
  const m = Math.max(1e-6, Number(mass) || 1);
  const k = Math.max(1e-6, Number(stiffness) || 220);
  const c = Math.max(0, Number(damping) || 0);
  const decay = c / (2 * m);
  const omega2 = k / m;
  return (seconds: number): number => unitStepSpring(seconds, omega2, decay);
}

export function spring(sec: number, freqHz = 3, zeta = 0.6): number {
  if (sec <= 0) return 0;
  const omega = 2 * Math.PI * Math.max(1e-6, freqHz);
  return unitStepSpring(sec, omega * omega, Math.max(0, zeta) * omega);
}

export function ramp(t: number, t0: number, t1: number, ease?: (u: number) => number): number {
  const u = t1 <= t0 ? (t >= t1 ? 1 : 0) : clamp01((t - t0) / (t1 - t0));
  return typeof ease === "function" ? ease(u) : u;
}
export function outCubic(t: number, t0?: number, t1?: number): number {
  return t0 === undefined ? easeOutCubic(t) : ramp(t, t0, t1 ?? t0 + 1, easeOutCubic);
}
export function inOutCubic(t: number, t0?: number, t1?: number): number {
  return t0 === undefined ? easeInOutCubic(t) : ramp(t, t0, t1 ?? t0 + 1, easeInOutCubic);
}
export function outBack(t: number, t0?: number, t1?: number): number {
  return t0 === undefined ? easeOutBack(t) : ramp(t, t0, t1 ?? t0 + 1, easeOutBack);
}
export function smooth(t: number, t0: number, t1: number): number {
  return ramp(t, t0, t1, easeInOutCubic);
}
export function settle(t: number, t0: number, t1: number): number {
  return ramp(t, t0, t1, easeOutExpo);
}
export function punch(t: number, at: number, amount = 0.08, decay = 0.14): number {
  if (t < at) return 1;
  return 1 + amount * Math.exp(-((t - at) / Math.max(1e-6, decay)));
}

export const easingCurves: Record<string, (t: number) => number> = {
  linear,
  inQuad: easeInQuad, outQuad: easeOutQuad, inOutQuad: easeInOutQuad,
  inCubic: easeInCubic, outCubic: easeOutCubic, inOutCubic: easeInOutCubic,
  inQuart: easeInQuart, outQuart: easeOutQuart, inOutQuart: easeInOutQuart,
  inQuint: easeInQuint, outQuint: easeOutQuint, inOutQuint: easeInOutQuint,
  inSine: easeInSine, outSine: easeOutSine, inOutSine: easeInOutSine,
  inExpo: easeInExpo, outExpo: easeOutExpo, inOutExpo: easeInOutExpo,
  inCirc: easeInCirc, outCirc: easeOutCirc, inOutCirc: easeInOutCirc,
  inBack: easeInBack, outBack: easeOutBack, inOutBack: easeInOutBack,
  outElastic: easeOutElastic, outBounce: easeOutBounce,
};
export const Easing = easingCurves;
export function easingOf(e: any): (t: number) => number {
  if (typeof e === "function") return e;
  if (typeof e === "string" && easingCurves[e]) return easingCurves[e];
  return easeInOutCubic;
}
export const timingFunction = easingOf;

// ---- Color helpers ----
export function parseHexRgb(hex: string): [number, number, number] {
  const c = Color.parse(hex);
  return [c.r, c.g, c.b];
}
export function rgba(hexOrR: string | number, gOrA?: number, b?: number, a?: number): string {
  if (typeof hexOrR === "string") {
    const c = Color.parse(hexOrR);
    const al = gOrA !== undefined ? clamp01(gOrA) : c.a;
    return "rgba(" + Math.round(c.r) + "," + Math.round(c.g) + "," + Math.round(c.b) + "," + Number(al.toFixed(4)) + ")";
  }
  const al = a !== undefined ? clamp01(a) : 1;
  return "rgba(" + Math.round(hexOrR) + "," + Math.round(gOrA || 0) + "," + Math.round(b || 0) + "," + Number(al.toFixed(4)) + ")";
}
export function mixHex(a: string, b: string, t: number): string {
  const ca = Color.parse(a), cb = Color.parse(b);
  const u = clamp01(t);
  const r = Math.round(ca.r + (cb.r - ca.r) * u);
  const g = Math.round(ca.g + (cb.g - ca.g) * u);
  const bl = Math.round(ca.b + (cb.b - ca.b) * u);
  const h = (n: number) => clamp(n, 0, 255).toString(16).padStart(2, "0");
  return "#" + h(r) + h(g) + h(bl);
}

// ---- PRNG & Noise (exact @dolly/core/dolly/math.ts) ----
export function prng(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}
function _mix32(h: number): number {
  h = Math.imul(h ^ (h >>> 16), 0x85ebca6b);
  h = Math.imul(h ^ (h >>> 13), 0xc2b2ae35);
  return (h ^ (h >>> 16)) >>> 0;
}
export function hash1(n: number, seed = 0): number {
  let h = (seed | 0) ^ 0x9e3779b9;
  h = Math.imul(h ^ (n | 0), 0x27d4eb2d);
  return _mix32(h) / 4294967296;
}
export function hash2(x: number, y: number, seed = 0): number {
  let h = (seed | 0) ^ 0x9e3779b9;
  h = Math.imul(h ^ (x | 0), 0x27d4eb2d);
  h = Math.imul(h ^ (y | 0), 0x165667b1);
  return _mix32(h) / 4294967296;
}
export function hash3(x: number, y: number, z: number, seed = 0): number {
  let h = (seed | 0) ^ 0x9e3779b9;
  h = Math.imul(h ^ (x | 0), 0x27d4eb2d);
  h = Math.imul(h ^ (y | 0), 0x165667b1);
  h = Math.imul(h ^ (z | 0), 0xd3a2646c);
  return _mix32(h) / 4294967296;
}
function _fade(t: number): number { return t * t * t * (t * (t * 6 - 15) + 10); }
export function noise1D(x: number, seed = 0): number {
  const xi = Math.floor(x);
  return lerp(hash1(xi, seed), hash1(xi + 1, seed), _fade(x - xi));
}
export function noise2D(x: number, y: number, seed = 0): number {
  const xi = Math.floor(x), yi = Math.floor(y);
  const u = _fade(x - xi), v = _fade(y - yi);
  const a = lerp(hash2(xi, yi, seed), hash2(xi + 1, yi, seed), u);
  const b = lerp(hash2(xi, yi + 1, seed), hash2(xi + 1, yi + 1, seed), u);
  return lerp(a, b, v);
}
export function fbm2D(x: number, y: number, octaves = 4, seed = 0): number {
  let sum = 0, norm = 0, amp = 0.5, freq = 1;
  const oct = Math.max(1, Math.round(octaves));
  for (let i = 0; i < oct; i++) {
    sum += amp * noise2D(x * freq, y * freq, seed + i * 1013);
    norm += amp;
    amp *= 0.5;
    freq *= 2;
  }
  return sum / norm;
}

// ---- Timeline & BeatClock ----
export function createTimeline(chapters: any[]) {
  let cursor = 0;
  const list = chapters.map((ch: any) => {
    const start = ch.start !== undefined ? Number(ch.start) : cursor;
    const dur = Number(ch.duration ?? ch.seconds ?? (ch.end !== undefined ? Number(ch.end) - start : 1));
    const end = ch.end !== undefined ? Number(ch.end) : start + dur;
    cursor = Math.max(cursor, end);
    const id = String(ch.id || ch.name || "");
    return {
      id,
      name: String(ch.name || ch.id || ""),
      start,
      end,
      duration: Math.max(0, end - start),
      meta: ch.meta,
    };
  });
  const total = cursor;
  const byId: Record<string, any> = {};
  for (const c of list) {
    if (c.id) byId[c.id] = c;
    if (c.name) byId[c.name] = c;
  }
  return {
    chapters: list,
    duration: total,
    seconds: total,
    at(t: number) {
      for (let i = 0; i < list.length; i++) {
        const c = list[i];
        if (t < c.end || i === list.length - 1) {
          const local = clamp(t - c.start, 0, c.duration);
          const progress = c.duration > 0 ? clamp01(local / c.duration) : 1;
          return {
            id: c.id,
            name: c.name,
            index: i,
            chapter: c,
            localT: local,
            local,
            t: local,
            progress,
          };
        }
      }
      return { id: "", name: "", index: 0, chapter: null, localT: t, local: t, t, progress: 0 };
    },
    chapter(id: string) { return byId[id]; },
    span(id: string): [number, number] {
      const c = byId[id];
      return c ? [c.start, c.end] : [0, 0];
    },
    progress(t: number, id: string, ease?: (u: number) => number): number {
      const c = byId[id];
      return c ? ramp(t, c.start, c.end, ease) : 0;
    },
  };
}

export function beatClock(bpmOrOpts: number | { bpm: number; offset?: number; beatsPerBar?: number }) {
  const bpm = typeof bpmOrOpts === "number" ? bpmOrOpts : (bpmOrOpts?.bpm || 120);
  const offset = typeof bpmOrOpts === "object" ? (bpmOrOpts?.offset || 0) : 0;
  const bpb = typeof bpmOrOpts === "object" ? (bpmOrOpts?.beatsPerBar || 4) : 4;
  const spb = 60 / Math.max(1, bpm);
  return {
    bpm,
    spb,
    beatsPerBar: bpb,
    beat(t: number) { return (t - offset) / spb; },
    bar(t: number) { return (t - offset) / (spb * bpb); },
    phase(t: number) { const b = (t - offset) / spb; return b - Math.floor(b); },
    pulse(t: number, decay = 6) {
      const b = (t - offset) / spb;
      const p = b - Math.floor(b);
      return Math.exp(-p * decay);
    },
    timeOf(beatIdx: number) { return offset + beatIdx * spb; },
  };
}

// ---- Flow helpers (for generator/timeline compatibility) ----
export function* waitFor(sec: number) { yield { kind: "wait", dur: sec }; }
export function* waitUntil(name: string) { yield { kind: "until", name }; }
export function* all(...tasks: any[]) { yield { kind: "all", tasks }; }
export function* chain(...tasks: any[]) { yield { kind: "chain", tasks }; }
export function* sequence(delaySecs: number, ...tasks: any[]) { yield { kind: "sequence", delay: delaySecs, tasks }; }
export function* delay(sec: number, task: any) { yield { kind: "delay", sec, task }; }
export function* loop(countOrFn: any, fn?: any) {
  const n = typeof countOrFn === "number" ? countOrFn : 1;
  const f = typeof countOrFn === "function" ? countOrFn : fn;
  if (typeof f === "function") {
    for (let i = 0; i < n; i++) yield f(i);
  }
}
export function* tween(dur: number, fn: (u: number) => void, ease?: any) {
  const e = easingOf(ease);
  if (typeof fn === "function") fn(e(1));
  yield { kind: "wait", dur };
}

// ---- makeProject (supports both drawnScene and scene2d/scene) ----
export function makeProject(cfg: any) {
  const [metaW, metaH] = pictureSize();
  const scenes = Array.isArray(cfg?.scenes) ? cfg.scenes : [];
  let w = Number(cfg?.width) || 0;
  let h = Number(cfg?.height) || 0;
  if ((w <= 0 || h <= 0) && scenes.length > 0) {
    const first = scenes[0];
    if (first && first.width > 0 && first.height > 0) {
      w = Number(first.width);
      h = Number(first.height);
    }
  }
  if (w <= 0 || h <= 0) {
    w = metaW || 1920;
    h = metaH || 1080;
  }
  const fpsVal = Number(cfg?.fps) || fps() || 60;
  __setStageSize(w, h);

  let audioList = Array.isArray(cfg?.audio) ? cfg.audio : [];
  if (audioList.length === 0 && (globalThis as any).__vvFileExists && (globalThis as any).__vvFileExists("assets/master.wav")) {
    audioList = [{ id: "master", label: "Master", src: "assets/master.wav", start: 0 }];
  }

  return makeReactiveProject({
    title: cfg?.title || cfg?.name || "Dolly Project",
    blurb: cfg?.blurb || "",
    width: w,
    height: h,
    fps: fpsVal,
    posterTime: cfg?.posterTime !== undefined ? cfg.posterTime : 1.0,
    background: cfg?.background || "#050404",
    fonts: Array.isArray(cfg?.fonts) ? cfg.fonts : [],
    audio: audioList,
    scenes,
  });
}
`
