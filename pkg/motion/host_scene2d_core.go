package motion

// vvScene2DCoreTS provides the core math, color, signal/track, timeline, and SVG parsing
// primitives for the built-in virtual module "vv:motion/2d".
const vvScene2DCoreTS = `
// ---- Clock & Scene Context ----
let __baking = false;
let __now = 0;
let __projectTime = 0;
let __sceneTime = 0;
let __fps = 60;
let __stageW = 1920;
let __stageH = 1080;

export function baking(): boolean { return __baking; }
export function now(): number { return __now; }
export function projectTime(): number { return __baking ? __now : __projectTime; }
export function useTime(): number { return __baking ? __now : __sceneTime; }
export function fps(): number { return __fps; }
export function pictureSize(): [number, number] { return [__stageW, __stageH]; }

export function __setClock(isBaking: boolean, bakeNow: number, projT: number, scT: number, f?: number) {
  __baking = isBaking;
  __now = bakeNow;
  __projectTime = projT;
  __sceneTime = scT;
  if (f !== undefined && f > 0) __fps = f;
}

export function __setStageSize(w: number, h: number) {
  __stageW = w > 0 ? w : 1920;
  __stageH = h > 0 ? h : 1080;
}

export const DEFAULT = Symbol("vv.DEFAULT");

// ---- Easing & Math ----
export function linear(t: number): number { return t; }
export function easeInCubic(t: number): number { return t * t * t; }
export function easeOutCubic(t: number): number { return 1 - Math.pow(1 - t, 3); }
export function easeInOutCubic(t: number): number {
  return t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2;
}
export function easeOutExpo(t: number, from?: number, to?: number): number {
  const v = t >= 1 ? 1 : (t <= 0 ? 0 : 1 - Math.pow(2, -10 * t));
  if (from !== undefined && to !== undefined) return from + (to - from) * v;
  return v;
}
export function easeInOutExpo(t: number): number {
  if (t <= 0) return 0;
  if (t >= 1) return 1;
  return t < 0.5 ? Math.pow(2, 20 * t - 10) / 2 : (2 - Math.pow(2, -20 * t + 10)) / 2;
}
export function easeOutElastic(t: number): number {
  if (t <= 0) return 0;
  if (t >= 1) return 1;
  const c4 = (2 * Math.PI) / 3;
  return Math.pow(2, -10 * t) * Math.sin((t * 10 - 0.75) * c4) + 1;
}

export const easingCurves: Record<string, (t: number) => number> = {
  linear,
  inCubic: easeInCubic,
  outCubic: easeOutCubic,
  inOutCubic: easeInOutCubic,
  outExpo: easeOutExpo,
  inOutExpo: easeInOutExpo,
  outElastic: easeOutElastic,
};

export function resolveEase(e?: string | ((t: number) => number)): (t: number) => number {
  if (typeof e === "function") return e;
  if (typeof e === "string" && easingCurves[e]) return easingCurves[e];
  return easeInOutCubic;
}

export function map(from: number, to: number, value: number): number { return from + (to - from) * value; }
export function clamp(minV: number, maxV: number, value: number): number {
  return value < minV ? minV : value > maxV ? maxV : value;
}
export function remap(a0: number, a1: number, b0: number, b1: number, v: number): number {
  return a1 === a0 ? b0 : b0 + ((v - a0) * (b1 - b0)) / (a1 - a0);
}
export function clampRemap(a0: number, a1: number, b0: number, b1: number, v: number): number {
  const r = remap(a0, a1, b0, b1, v);
  return b1 > b0 ? clamp(b0, b1, r) : clamp(b1, b0, r);
}
export function range(a: number, b?: number): number[] {
  const start = b === undefined ? 0 : a;
  const end = b === undefined ? a : b;
  const out: number[] = [];
  for (let i = start; i < end; i++) out.push(i);
  return out;
}

// ---- Seeded Random (Motion Canvas Mulberry32) ----
export class Random {
  state: number;
  constructor(seed = 1) { this.state = seed | 0; }
  nextFloat(from = 0, to = 1): number { return from + (to - from) * this._next(); }
  nextInt(from = 0, to = 4294967296): number {
    let v = Math.floor(from + (to - from) * this._next());
    if (v === to) v = from;
    return v;
  }
  floatArray(size: number, from = 0, to = 1): number[] {
    const out: number[] = [];
    for (let i = 0; i < size; i++) out.push(this.nextFloat(from, to));
    return out;
  }
  _next(): number {
    this.state |= 0;
    this.state = (this.state + 0x6d2b79f5) | 0;
    let t = Math.imul(this.state ^ (this.state >>> 15), 1 | this.state);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  }
}

// ---- Vector2 & BBox & Origin ----
export const Origin = {
  Middle: 0,
  Top: 1,
  Bottom: 2,
  Left: 4,
  Right: 8,
  TopLeft: 5,
  TopRight: 9,
  BottomLeft: 6,
  BottomRight: 10,
} as const;

export const Center = {
  Vertical: 3,
  Horizontal: 12,
} as const;

export class Vector2 {
  x: number;
  y: number;
  constructor(a?: any, b?: number) {
    if (a === undefined || a === null) {
      this.x = 0; this.y = 0;
    } else if (typeof a === "number") {
      this.x = a; this.y = b === undefined ? a : b;
    } else if (Array.isArray(a)) {
      this.x = Number(a[0]) || 0; this.y = Number(a[1]) || 0;
    } else if (typeof a === "object") {
      this.x = Number(a.x ?? a.width ?? 0) || 0;
      this.y = Number(a.y ?? a.height ?? 0) || 0;
    } else {
      this.x = 0; this.y = 0;
    }
  }
  static zero = new Vector2(0, 0);
  static left = new Vector2(-1, 0);
  static right = new Vector2(1, 0);
  static top = new Vector2(0, -1);
  static bottom = new Vector2(0, 1);
  static topLeft = new Vector2(-1, -1);
  static topRight = new Vector2(1, -1);
  static bottomLeft = new Vector2(-1, 1);
  static bottomRight = new Vector2(1, 1);

  static fromDegrees(deg: number): Vector2 {
    const r = (deg * Math.PI) / 180;
    return new Vector2(Math.cos(r), Math.sin(r));
  }
  static magnitude(x: number, y: number): number { return Math.hypot(x, y); }
  static lerp(a: any, b: any, t: number): Vector2 {
    const va = new Vector2(a), vb = new Vector2(b);
    return new Vector2(va.x + (vb.x - va.x) * t, va.y + (vb.y - va.y) * t);
  }
  static arcLerp(a: any, b: any, t: number, reverse = false, ratio = 1): Vector2 {
    const va = new Vector2(a), vb = new Vector2(b);
    const dx = vb.x - va.x, dy = vb.y - va.y;
    const u = Math.sin(t * Math.PI) * 0.25 * ratio * (reverse ? -1 : 1);
    return new Vector2(va.x + dx * t - dy * u, va.y + dy * t + dx * u);
  }
  static createArcLerp(reverse = false, ratio = 1) {
    return (a: any, b: any, t: number) => Vector2.arcLerp(a, b, t, reverse, ratio);
  }
  get width(): number { return this.x; }
  get height(): number { return this.y; }
  get magnitude(): number { return Math.hypot(this.x, this.y); }
  get rounded(): Vector2 { return new Vector2(Math.round(this.x), Math.round(this.y)); }
  get flipped(): Vector2 { return new Vector2(-this.x, -this.y); }
  add(v: any): Vector2 { const o = new Vector2(v); return new Vector2(this.x + o.x, this.y + o.y); }
  sub(v: any): Vector2 { const o = new Vector2(v); return new Vector2(this.x - o.x, this.y - o.y); }
  mul(v: any): Vector2 { const o = new Vector2(v); return new Vector2(this.x * o.x, this.y * o.y); }
  div(v: any): Vector2 { const o = new Vector2(v); return new Vector2(o.x ? this.x / o.x : 0, o.y ? this.y / o.y : 0); }
  scale(s: number): Vector2 { return new Vector2(this.x * s, this.y * s); }
  addX(dx: number): Vector2 { return new Vector2(this.x + dx, this.y); }
  addY(dy: number): Vector2 { return new Vector2(this.x, this.y + dy); }
  toArray(): [number, number] { return [this.x, this.y]; }
}

export class BBox {
  x: number;
  y: number;
  width: number;
  height: number;
  constructor(x = 0, y = 0, width = 0, height = 0) {
    this.x = x; this.y = y; this.width = width; this.height = height;
  }
  get position(): Vector2 { return new Vector2(this.x, this.y); }
  get size(): Vector2 { return new Vector2(this.width, this.height); }
  get center(): Vector2 { return new Vector2(this.x + this.width / 2, this.y + this.height / 2); }
  expand(pad: number | [number, number]): BBox {
    const px = Array.isArray(pad) ? pad[0] : pad;
    const py = Array.isArray(pad) ? pad[1] : pad;
    return new BBox(this.x - px, this.y - py, this.width + px * 2, this.height + py * 2);
  }
}

// ---- Color (sRGB + CSS + RGB/LCH lerp) ----
const NAMED_COLORS: Record<string, string> = {
  white: "#ffffff", black: "#000000", red: "#ff0000", transparent: "#0000", none: "#0000",
};

export class Color {
  r: number; g: number; b: number; a: number;
  constructor(r: any = 0, g = 0, b = 0, a = 1) {
    if (r instanceof Color) {
      this.r = r.r; this.g = r.g; this.b = r.b; this.a = r.a;
    } else if (typeof r === "string") {
      const p = Color.parse(r);
      this.r = p.r; this.g = p.g; this.b = p.b; this.a = p.a;
    } else {
      this.r = clamp(0, 255, Number(r) || 0);
      this.g = clamp(0, 255, Number(g) || 0);
      this.b = clamp(0, 255, Number(b) || 0);
      this.a = clamp(0, 1, Number(a));
    }
  }
  static parse(v: any): Color {
    if (v instanceof Color) return v;
    if (v && typeof v.css === "function") return Color.parse(v.css());
    if (!v) return new Color(0, 0, 0, 0);
    const raw = String(v).trim().toLowerCase();
    const s = NAMED_COLORS[raw] ?? raw;
    if (s.startsWith("#")) {
      let h = s.slice(1);
      if (h.length === 3 || h.length === 4) h = h.split("").map((c) => c + c).join("");
      if (h.length === 6 || h.length === 8) {
        const n = (i: number) => parseInt(h.slice(i, i + 2), 16) || 0;
        return new Color(n(0), n(2), n(4), h.length === 8 ? n(6) / 255 : 1);
      }
    }
    const m = /^rgba?\(([^)]+)\)$/i.exec(s);
    if (m) {
      const pts = m[1].split(/[\s,/]+/).filter(Boolean).map(Number);
      return new Color(pts[0] || 0, pts[1] || 0, pts[2] || 0, pts[3] !== undefined ? pts[3] : 1);
    }
    return new Color(0, 0, 0, 0);
  }
  static lerp(from: any, to: any, t: number, _space = "rgb"): Color {
    let a = from == null ? null : Color.parse(from);
    let b = to == null ? null : Color.parse(to);
    if (!a) a = b ? b.alpha(0) : new Color(0, 0, 0, 0);
    if (!b) b = a.alpha(0);
    return new Color(
      a.r + (b.r - a.r) * t,
      a.g + (b.g - a.g) * t,
      a.b + (b.b - a.b) * t,
      a.a + (b.a - a.a) * t,
    );
  }
  static createLerp(space = "rgb") {
    return (a: any, b: any, t: number) => Color.lerp(a, b, t, space);
  }
  alpha(v?: number): any {
    if (v === undefined) return this.a;
    return new Color(this.r, this.g, this.b, v);
  }
  rgba(): [number, number, number, number] { return [this.r, this.g, this.b, this.a]; }
  brighten(amount = 1): Color {
    const f = clamp(0, 1, amount * 0.18);
    return new Color(this.r + (255 - this.r) * f, this.g + (255 - this.g) * f, this.b + (255 - this.b) * f, this.a);
  }
  saturate(amount = 1): Color {
    const avg = (this.r + this.g + this.b) / 3;
    const s = 1 + amount * 0.25;
    return new Color(avg + (this.r - avg) * s, avg + (this.g - avg) * s, avg + (this.b - avg) * s, this.a);
  }
  css(): string {
    return "rgba(" + Math.round(this.r) + "," + Math.round(this.g) + "," + Math.round(this.b) + "," + Number(this.a.toFixed(4)) + ")";
  }
  gl(): [number, number, number, number] {
    return [this.r / 255, this.g / 255, this.b / 255, this.a];
  }
}

export function radial(opts: any = {}, ...rawStops: any[]) {
  const parsePct = (v: any, def: number): number => {
    if (typeof v === "number") return v;
    if (typeof v === "string" && v.endsWith("%")) return parseFloat(v) / 100;
    return def;
  };
  const cArr = Array.isArray(opts?.center) ? opts.center : [0.5, 0.5];
  const rArr = Array.isArray(opts?.radius) ? opts.radius : [0.5, 0.5];
  const stops: { o: number; c: string }[] = [];
  for (let i = 0; i < rawStops.length; i++) {
    const st = rawStops[i];
    if (Array.isArray(st)) {
      const col = st[0] && typeof st[0].css === "function" ? st[0].css() : String(st[0] ?? "transparent");
      const off = typeof st[1] === "number" ? st[1] : (rawStops.length > 1 ? i / (rawStops.length - 1) : 0);
      stops.push({ o: off, c: col });
    } else if (st != null) {
      const col = typeof st.css === "function" ? st.css() : String(st);
      const off = rawStops.length > 1 ? i / (rawStops.length - 1) : 0;
      stops.push({ o: off, c: col });
    }
  }
  return {
    __vvRadial: true,
    cx: parsePct(cArr[0], 0.5),
    cy: parsePct(cArr[1], 0.5),
    rx: parsePct(rArr[0], 0.5),
    stops,
  };
}

export function tile(spacing: number, pattern: any) {
  return { __vvTile: true, spacing, pattern };
}

// ---- Track & Reactive Signals ----
export function defaultLerp(a: any, b: any, t: number): any {
  if (typeof a === "function") a = a();
  if (typeof b === "function") b = b();
  if (typeof a === "number" && typeof b === "number") return a + (b - a) * t;
  if ((a && typeof a.css === "function") || (b && typeof b.css === "function")) return Color.lerp(a, b, t);
  if (a instanceof Vector2 || b instanceof Vector2) return Vector2.lerp(a, b, t);
  if (Array.isArray(a) && Array.isArray(b) && a.length === b.length) {
    return a.map((v, i) => defaultLerp(v, b[i], t));
  }
  if (typeof a === "string" && typeof b === "string") {
    if (a.startsWith("#") || a.startsWith("rgb") || b.startsWith("#") || b.startsWith("rgb")) {
      return Color.lerp(a, b, t).css();
    }
    const maxLen = Math.max(a.length, b.length);
    const n = Math.round(t * maxLen);
    return b.slice(0, Math.min(b.length, n)) + (n < b.length ? "" : "");
  }
  return t < 1 ? a : b;
}

export class Track<T = any> {
  segments: any[];
  lerp: (a: T, b: T, t: number) => T;
  constructor(initial: T | (() => T), lerpFn?: (a: T, b: T, t: number) => T) {
    this.lerp = lerpFn || (defaultLerp as any);
    this.segments = [
      typeof initial === "function"
        ? { at: -Infinity, kind: "derive", fn: initial }
        : { at: -Infinity, kind: "set", value: initial },
    ];
  }
  get(): T { return this.at(projectTime()); }
  at(t: number): T {
    const s = this.segments;
    let lo = 0, hi = s.length - 1, idx = 0;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (s[mid].at <= t) { idx = mid; lo = mid + 1; } else { hi = mid - 1; }
    }
    const g = s[idx];
    if (g.kind === "set") return g.value;
    if (g.kind === "derive") return g.fn();
    const u = g.seconds > 0 ? clamp(0, 1, (t - g.at) / g.seconds) : 1;
    const fromVal = typeof g.from === "function" ? g.from() : g.from;
    const toVal = typeof g.to === "function" ? g.to() : g.to;
    return g.lerp(fromVal, toVal, g.ease(u));
  }
  _push(seg: any) {
    const s = this.segments;
    let i = s.length - 1;
    while (i > 0 && s[i].at > seg.at) i--;
    if (s[i].at === seg.at && seg.at !== -Infinity) {
      s[i] = seg;
    } else {
      s.splice(i + 1, 0, seg);
    }
  }
  set(value: T | (() => T)): this {
    const at = __baking ? __now : -Infinity;
    if (at === -Infinity) this.segments.length = 0;
    this._push(
      typeof value === "function"
        ? { at, kind: "derive", fn: value }
        : { at, kind: "set", value },
    );
    return this;
  }
  save(): this {
    return this.set(this.get());
  }
  to(tl: any, toVal: T | (() => T), seconds: number, ease?: any, lerpFn?: any, opts?: { at?: number }): this {
    tl.sub((s: any) => {
      s.call(() => {
        const at = __now;
        const fromV = this.at(at);
        const targetV = typeof toVal === "function" ? (toVal as any)() : toVal;
        this._push({
          at,
          kind: "tween",
          from: fromV,
          to: targetV,
          seconds: Math.max(0, Number(seconds) || 0),
          ease: resolveEase(ease),
          lerp: lerpFn || this.lerp,
        });
      }).wait(Math.max(0, Number(seconds) || 0));
    }, opts);
    return this;
  }
  back(tl: any, toVal: T, seconds: number, ease?: any, opts?: { at?: number }): this {
    let saved: any;
    tl.sub((s: any) => {
      s.call(() => { saved = this.get(); })
        .sub((t: any) => this.to(t, toVal, seconds, ease))
        .sub((t: any) => this.to(t, () => saved, seconds, ease));
    }, opts);
    return this;
  }
}

export function track(initial: number | (() => number)): Track<number> {
  return new Track<number>(initial, (a, b, t) => a + (b - a) * t);
}

export function createSignal<T = any>(initial?: T | (() => T), lerpFn?: (a: T, b: T, t: number) => T): any {
  const tr = new Track<T>(initial as any, lerpFn);
  const sig: any = function(v?: any, dur?: number, ease?: any) {
    if (arguments.length === 0) return tr.get();
    if (dur !== undefined) {
      return (tl: any) => tr.to(tl, v, dur, ease);
    }
    tr.set(v);
    return sig;
  };
  sig.__track = tr;
  sig.save = () => { tr.save(); return sig; };
  sig.get = () => tr.get();
  sig.set = (v: any) => { tr.set(v); return sig; };
  sig.to = (tl: any, v: any, d: number, e?: any, l?: any, o?: any) => tr.to(tl, v, d, e, l, o);
  return sig;
}

export function createComputed<T>(fn: () => T): () => T { return fn; }

export function modify<T, R>(sig: any, fn: (v: T) => R): () => R {
  return () => fn(typeof sig === "function" ? sig() : sig);
}

export function createRef<T = any>(): any {
  const fn: any = function(v?: T) {
    if (arguments.length > 0) fn.current = v;
    return fn.current;
  };
  fn.current = null;
  return fn;
}

export function createRefArray<T = any>(): any {
  const arr: any[] = [];
  const fn: any = function(v?: T) {
    if (v !== undefined) arr.push(v);
    return arr;
  };
  return new Proxy(fn, {
    apply(_t, _this, args) {
      if (args.length > 0 && args[0] !== undefined) arr.push(args[0]);
      return arr;
    },
    get(_target, prop) {
      if (prop === "__isRefArray") return true;
      if (prop === Symbol.iterator) return () => arr[Symbol.iterator]();
      const val = (arr as any)[prop];
      return typeof val === "function" ? val.bind(arr) : val;
    },
    set(_target, prop, value) {
      (arr as any)[prop] = value;
      return true;
    },
  });
}

export function createRefMap<T = any>(): any {
  const refs: Record<string, any> = {};
  const mapObj: any = {
    mapRefs(fn: (v: T, k: string) => any) {
      return Object.keys(refs).map((k) => fn(refs[k].current, k));
    },
  };
  return new Proxy(mapObj, {
    get(target, prop: string) {
      if (prop in target) return target[prop];
      if (!refs[prop]) refs[prop] = createRef<T>();
      return refs[prop];
    },
  });
}

export function makeRef<T extends Record<string, any>, K extends keyof T>(obj: T, key: K) {
  return (val: any) => { obj[key] = val; };
}

export function makeRefs<T = any>(): any {
  return {};
}

// ---- Lightweight SVG XML Parser for asset-tiles / executable / data-assets / spectrum / logo ----
function parseAttrs(tagText: string): Record<string, string> {
  const out: Record<string, string> = {};
  const re = /([a-zA-Z_:][\w:.-]*)\s*=\s*(?:"([^"]*)"|'([^']*)')/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(tagText)) !== null) {
    out[m[1]] = m[2] !== undefined ? m[2] : (m[3] || "");
  }
  return out;
}

function parseTransform(tf: string | undefined): [number, number, number, number, number, number] {
  if (!tf) return [1, 0, 0, 1, 0, 0];
  const m = /matrix\(\s*([^)]+)\)/.exec(tf);
  if (m) {
    const n = m[1].split(/[\s,]+/).filter(Boolean).map(Number);
    if (n.length >= 6) return [n[0], n[1], n[2], n[3], n[4], n[5]];
  }
  const tr = /translate\(\s*([^)]+)\)/.exec(tf);
  if (tr) {
    const n = tr[1].split(/[\s,]+/).filter(Boolean).map(Number);
    return [1, 0, 0, 1, n[0] || 0, n[1] || 0];
  }
  return [1, 0, 0, 1, 0, 0];
}

function mulAff(a: number[], b: number[]): [number, number, number, number, number, number] {
  return [
    a[0] * b[0] + a[2] * b[1],
    a[1] * b[0] + a[3] * b[1],
    a[0] * b[2] + a[2] * b[3],
    a[1] * b[2] + a[3] * b[3],
    a[0] * b[4] + a[2] * b[5] + a[4],
    a[1] * b[4] + a[3] * b[5] + a[5],
  ];
}

function pathBBox(d: string): { x: number; y: number; width: number; height: number } {
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  let cx = 0, cy = 0, sx = 0, sy = 0;
  const tok = d.match(/[a-zA-Z]|[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?/g) || [];
  let i = 0, cmd = "";
  const pt = (x: number, y: number) => {
    if (x < minX) minX = x;
    if (y < minY) minY = y;
    if (x > maxX) maxX = x;
    if (y > maxY) maxY = y;
  };
  const num = () => Number(tok[i++]) || 0;
  while (i < tok.length) {
    if (/^[a-zA-Z]$/.test(tok[i])) cmd = tok[i++];
    switch (cmd) {
      case "M": cx = num(); cy = num(); sx = cx; sy = cy; pt(cx, cy); cmd = "L"; break;
      case "m": cx += num(); cy += num(); sx = cx; sy = cy; pt(cx, cy); cmd = "l"; break;
      case "L": cx = num(); cy = num(); pt(cx, cy); break;
      case "l": cx += num(); cy += num(); pt(cx, cy); break;
      case "H": cx = num(); pt(cx, cy); break;
      case "h": cx += num(); pt(cx, cy); break;
      case "V": cy = num(); pt(cx, cy); break;
      case "v": cy += num(); pt(cx, cy); break;
      case "C": { const x1 = num(), y1 = num(), x2 = num(), y2 = num(), x = num(), y = num(); pt(x1, y1); pt(x2, y2); pt(x, y); cx = x; cy = y; break; }
      case "c": { const x1 = cx + num(), y1 = cy + num(), x2 = cx + num(), y2 = cy + num(), x = cx + num(), y = cy + num(); pt(x1, y1); pt(x2, y2); pt(x, y); cx = x; cy = y; break; }
      case "Q": { const x1 = num(), y1 = num(), x = num(), y = num(); pt(x1, y1); pt(x, y); cx = x; cy = y; break; }
      case "q": { const x1 = cx + num(), y1 = cy + num(), x = cx + num(), y = cy + num(); pt(x1, y1); pt(x, y); cx = x; cy = y; break; }
      case "S": case "s": { const rel = cmd === "s"; const x2 = (rel ? cx : 0) + num(), y2 = (rel ? cy : 0) + num(), x = (rel ? cx : 0) + num(), y = (rel ? cy : 0) + num(); pt(x2, y2); pt(x, y); cx = x; cy = y; break; }
      case "T": case "t": { const rel = cmd === "t"; const x = (rel ? cx : 0) + num(), y = (rel ? cy : 0) + num(); pt(x, y); cx = x; cy = y; break; }
      case "A": case "a": { const rel = cmd === "a"; num(); num(); num(); num(); num(); const x = (rel ? cx : 0) + num(), y = (rel ? cy : 0) + num(); pt(x, y); cx = x; cy = y; break; }
      case "Z": case "z": cx = sx; cy = sy; break;
      default: i++; break;
    }
  }
  if (!isFinite(minX)) return { x: 0, y: 0, width: 0, height: 0 };
  return { x: minX, y: minY, width: maxX - minX, height: maxY - minY };
}

function unionBounds(list: any[]): { x: number; y: number; width: number; height: number } {
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  for (const item of list) {
    const b = item.bounds || (item.kind === "rect" ? { x: item.x, y: item.y, width: item.width, height: item.height } : null);
    if (!b || (b.width === 0 && b.height === 0 && b.x === 0 && b.y === 0)) continue;
    if (b.x < minX) minX = b.x;
    if (b.y < minY) minY = b.y;
    if (b.x + b.width > maxX) maxX = b.x + b.width;
    if (b.y + b.height > maxY) maxY = b.y + b.height;
  }
  if (!isFinite(minX)) return { x: 0, y: 0, width: 0, height: 0 };
  return { x: minX, y: minY, width: maxX - minX, height: maxY - minY };
}

function svgStyleProp(attrs: Record<string, string>, name: string): string {
  if (attrs[name]) return attrs[name].trim();
  if (attrs.style) {
    const re = new RegExp("(?:^|;)\\s*" + name + "\\s*:\\s*([^;]+)", "i");
    const m = re.exec(attrs.style);
    if (m) return m[1].trim();
  }
  return "";
}

export function svg(relPath: string): any {
  const raw: string = (globalThis as any).__vvReadAssetText ? (globalThis as any).__vvReadAssetText(relPath) : "";
  const root: any = { kind: "svg", tag: "svg", viewBox: [0, 0, 1920, 1080], children: [], matrix: [1, 0, 0, 1, 0, 0], fill: "", stroke: "", lineWidth: 0 };
  const stack: any[] = [root];
  const tagRe = /<\s*(\/?)\s*([a-zA-Z_][\w:-]*)([^>]*?)(\/?)\s*>/g;
  let m: RegExpExecArray | null;
  while ((m = tagRe.exec(raw)) !== null) {
    const isClose = m[1] === "/";
    const tag = m[2].toLowerCase();
    const attrStr = m[3] || "";
    const selfClose = m[4] === "/";
    if (tag === "svg") {
      if (!isClose) {
        const a = parseAttrs(attrStr);
        if (a.viewBox) {
          const vb = a.viewBox.split(/[\s,]+/).filter(Boolean).map(Number);
          if (vb.length >= 4) root.viewBox = vb;
        } else if (a.width && a.height) {
          root.viewBox = [0, 0, parseFloat(a.width) || 1920, parseFloat(a.height) || 1080];
        }
      }
      continue;
    }
    if (isClose) {
      if (tag === "g" && stack.length > 1) {
        const grp = stack.pop();
        grp.bounds = unionBounds(grp.children);
      }
      continue;
    }
    const parent = stack[stack.length - 1];
    const attrs = parseAttrs(attrStr);
    const localM = parseTransform(attrs.transform);
    const mat = mulAff(parent.matrix || [1, 0, 0, 1, 0, 0], localM);
    const fill = svgStyleProp(attrs, "fill") || parent.fill || "";
    const stroke = svgStyleProp(attrs, "stroke") || parent.stroke || "";
    const lwStr = svgStyleProp(attrs, "stroke-width");
    const lw = lwStr ? (parseFloat(lwStr) || 0) : (parent.lineWidth || 0);
    if (tag === "g") {
      const grp: any = { kind: "group", tag: "g", id: attrs.id || "", matrix: mat, fill, stroke, lineWidth: lw, children: [], bounds: { x: 0, y: 0, width: 0, height: 0 } };
      parent.children.push(grp);
      if (!selfClose) stack.push(grp);
    } else if (tag === "rect") {
      const x = parseFloat(attrs.x || "0") || 0;
      const y = parseFloat(attrs.y || "0") || 0;
      const width = parseFloat(attrs.width || "0") || 0;
      const height = parseFloat(attrs.height || "0") || 0;
      const d = "M" + x + " " + y + "H" + (x + width) + "V" + (y + height) + "H" + x + "Z";
      parent.children.push({ kind: "rect", tag: "rect", id: attrs.id || "", x, y, width, height, d, data: d, fill, stroke, lineWidth: lw, matrix: mat, bounds: { x, y, width, height } });
    } else if (tag === "circle" || tag === "ellipse") {
      const cx = parseFloat(attrs.cx || "0") || 0, cy = parseFloat(attrs.cy || "0") || 0;
      const rx = parseFloat(tag === "circle" ? (attrs.r || "0") : (attrs.rx || "0")) || 0;
      const ry = parseFloat(tag === "circle" ? (attrs.r || "0") : (attrs.ry || "0")) || 0;
      const k = 0.55228475;
      const d = "M" + (cx + rx) + " " + cy + "C" + (cx + rx) + " " + (cy + ry * k) + " " + (cx + rx * k) + " " + (cy + ry) + " " + cx + " " + (cy + ry) + "C" + (cx - rx * k) + " " + (cy + ry) + " " + (cx - rx) + " " + (cy + ry * k) + " " + (cx - rx) + " " + cy + "C" + (cx - rx) + " " + (cy - ry * k) + " " + (cx - rx * k) + " " + (cy - ry) + " " + cx + " " + (cy - ry) + "C" + (cx + rx * k) + " " + (cy - ry) + " " + (cx + rx) + " " + (cy - ry * k) + " " + (cx + rx) + " " + cy + "Z";
      parent.children.push({ kind: "path", tag, id: attrs.id || "", d, data: d, fill, stroke, lineWidth: lw, matrix: mat, bounds: { x: cx - rx, y: cy - ry, width: rx * 2, height: ry * 2 } });
    } else if (tag === "line") {
      const x1 = parseFloat(attrs.x1 || "0") || 0, y1 = parseFloat(attrs.y1 || "0") || 0;
      const x2 = parseFloat(attrs.x2 || "0") || 0, y2 = parseFloat(attrs.y2 || "0") || 0;
      const d = "M" + x1 + " " + y1 + "L" + x2 + " " + y2;
      parent.children.push({ kind: "path", tag: "line", id: attrs.id || "", d, data: d, fill: "none", stroke: stroke || "#000000", lineWidth: lw || 1, matrix: mat, bounds: pathBBox(d) });
    } else if (tag === "polygon" || tag === "polyline") {
      const nums = (attrs.points || "").trim().split(/[\s,]+/).filter(Boolean).map(Number);
      let d = "";
      for (let i = 0; i + 1 < nums.length; i += 2) d += (i === 0 ? "M" : "L") + nums[i] + " " + nums[i + 1];
      if (tag === "polygon" && d) d += "Z";
      if (d) parent.children.push({ kind: "path", tag, id: attrs.id || "", d, data: d, fill: tag === "polyline" ? (fill || "none") : fill, stroke, lineWidth: lw, matrix: mat, bounds: pathBBox(d) });
    } else if (tag === "path") {
      const d = attrs.d || "";
      parent.children.push({ kind: "path", tag: "path", id: attrs.id || "", d, data: d, fill, stroke, lineWidth: lw, matrix: mat, bounds: pathBBox(d) });
    } else if (tag === "text") {
      const x = parseFloat(attrs.x || "0") || 0;
      const y = parseFloat(attrs.y || "0") || 0;
      parent.children.push({ kind: "text", tag: "text", x, y, matrix: mat });
    }
  }
  root.bounds = unionBounds(root.children);
  root.warnings = [];
  root.collectPaths = () => {
    const out: any[] = [];
    const walk = (n: any) => {
      if (n.d && (n.kind === "path" || n.kind === "rect")) out.push(n);
      if (n.children) for (const c of n.children) walk(c);
    };
    walk(root);
    return out;
  };
  root.shapes = () => root.collectPaths();
  root.nodes = () => {
    const vb = root.viewBox || [0, 0, 100, 100];
    const cx = vb[0] + vb[2] / 2, cy = vb[1] + vb[3] / 2;
    const grp = new (Node as any)({});
    for (const sh of root.collectPaths()) {
      const m = sh.matrix || [1, 0, 0, 1, 0, 0];
      const sx = Math.hypot(m[0], m[1]) || 1;
      const sy = Math.hypot(m[2], m[3]) || 1;
      const f = sh.fill === "none" ? null : (sh.fill && !sh.fill.startsWith("url(") ? sh.fill : (sh.stroke && sh.stroke !== "none" ? null : "#000000"));
      const s = sh.stroke && sh.stroke !== "none" && !sh.stroke.startsWith("url(") ? sh.stroke : null;
      const p = new (Path as any)({
        x: m[4] - cx, y: m[5] - cy, scale: [sx, sy],
        data: sh.d,
        fill: f,
        stroke: s,
        lineWidth: s ? (sh.lineWidth || 1) : 0,
      });
      grp.add(p);
    }
    return grp;
  };
  return root;
}

export function loadCues(relPath: string): { cues: Record<string, number>; seed: number } {
  const raw: string = (globalThis as any).__vvReadAssetText ? (globalThis as any).__vvReadAssetText(relPath) : "";
  if (!raw) return { cues: {}, seed: 1 };
  try {
    const parsed = JSON.parse(raw);
    const cues: Record<string, number> = {};
    if (Array.isArray(parsed.timeEvents)) {
      for (const ev of parsed.timeEvents) {
        if (ev && ev.name) cues[String(ev.name)] = Number(ev.targetTime) || 0;
      }
    }
    return { cues, seed: Number(parsed.seed) || 1 };
  } catch {
    return { cues: {}, seed: 1 };
  }
}
`
