export { __jsx, __Fragment } from "vv:motion/_jsx";

import {
  baking,
  now,
  projectTime,
  useTime,
  fps as sceneFps,
  pictureSize as scenePictureSize,
  Node,
  Layout,
  Rect,
  Circle,
  Line,
  Path,
  CubicBezier,
  Polygon,
  Grid,
  Txt,
  Img,
  Canvas as SceneCanvas,
  makeReactiveProject,
  resolveEase,
  clamp,
  linear,
  easeInCubic,
  easeOutCubic,
  easeInOutCubic,
  easeOutExpo,
  easeInOutExpo,
  easeOutElastic,
} from "vv:motion/_scene2d";
import {
  Draw,
  layer as drawLayer,
  svgPath,
  discBatch as createDiscBatch,
  lineBatch as createLineBatch,
  measure as drawMeasureWidth,
} from "vv:motion/_painter2d";
import {
  Scene3D,
  Vec3 as S3DVec3,
  Group as S3DGroup,
  Mesh as S3DMesh,
  Sprite as S3DSprite,
  box as s3dBox,
  sphere as s3dSphere,
  cylinder as s3dCylinder,
  torus as s3dTorus,
  plane as s3dPlane,
  circle as s3dCircle,
  tube as s3dTube,
  extrude as s3dExtrude,
  outline as s3dOutline,
  physical as s3dPhysical,
  basic as s3dBasic,
  spriteMaterial as s3dSpriteMat,
  shadowMaterial as s3dShadowMat,
  texture as s3dTexture,
  DirectionalLight,
  HemisphereLight,
  PointLight,
  Sky as S3DSky,
  Dust as S3DDust,
} from "vv:motion/_world3d";
import * as _gpu from "vv:motion/_gpu";

export { useTime, svgPath, createDiscBatch, createLineBatch };

export function createLayer(w: number, h: number, fn?: (p: any) => void) {
  return drawLayer(w, h, typeof fn === "function" ? (d: any) => fn(wrapPainter2D(d, w, h)) : undefined);
}

export const gpu = {
  target: _gpu.target,
  pass: _gpu.pass,
  mesh: _gpu.mesh,
  texture: _gpu.texture,
  postChain: _gpu.postChain,
  buffer: _gpu.buffer,
  adaptive: _gpu.adaptive,
  adaptivePhase: _gpu.adaptivePhase,
  adaptiveFrames: _gpu.adaptiveFrames,
  lookAt: _gpu.lookAt,
  perspective: _gpu.perspective,
  cross: _gpu.cross,
  unit: _gpu.unit,
  linearColor: _gpu.linearColor,
};

export function useStage(): { width: number; height: number; fps: number; projectTime: number; baking: boolean; now: number } {
  const [width, height] = scenePictureSize();
  return { width, height, fps: sceneFps(), projectTime: projectTime(), baking: baking(), now: now() };
}

export function readJSON<T = any>(relPath: string): T | null {
  const g = globalThis as any;
  if (typeof g.__vvReadAssetText !== "function") return null;
  const txt = g.__vvReadAssetText(String(relPath || ""));
  if (!txt) return null;
  try {
    return JSON.parse(txt) as T;
  } catch {
    return null;
  }
}

export function measureText(str: string, font?: any): { width: number; height: number } {
  const spec = typeof font === "string" ? font : font && typeof font === "object"
    ? `${font.weight || 400} ${font.size || 24}px ${font.family || "Inter"}`
    : "400 24px Inter";
  const w = drawMeasureWidth(String(str ?? ""), spec);
  return { width: Number(w) || 0, height: (font?.size || 24) * 1.25 };
}

export interface TextRunMetric {
  text: string;
  x: number;
  y: number;
  w: number;
  h: number;
  lineW: number;
  line: number;
  index: number;
}

export interface TextRunLayout {
  width: number;
  height: number;
  lineCount: number;
  runs: TextRunMetric[];
}

export function layoutTextRuns(
  str: string,
  opts: {
    size?: number;
    weight?: number;
    font?: string;
    mode?: "word" | "char";
    maxWidth?: number;
    lineHeight?: number;
    tracking?: number;
  } = {},
): TextRunLayout {
  const size = Number(opts.size) || 48;
  const weight = Number(opts.weight) || 700;
  const family = opts.font || "Inter";
  const mode = opts.mode || "word";
  const maxW = Number(opts.maxWidth) || 0;
  const lh = Number(opts.lineHeight) || Math.round(size * 1.26);
  const tracking = Number(opts.tracking) || 0;
  const spec = `${weight} ${size}px ${family}`;
  const g = globalThis as any;
  if (typeof g.__vvLayoutTextRuns === "function") {
    const res = g.__vvLayoutTextRuns(String(str ?? ""), spec, mode, maxW, lh, tracking);
    if (res && Array.isArray(res.runs)) return res as TextRunLayout;
  }
  const text = String(str ?? "");
  const parts = mode === "char" ? Array.from(text) : text.split(/(\s+)/);
  const runs: TextRunMetric[] = [];
  let cursor = 0;
  let idx = 0;
  for (const part of parts) {
    if (!part) continue;
    const w = measureText(part, { size, weight, family }).width;
    if (!/^\s+$/.test(part)) {
      runs.push({ text: part, x: cursor, y: 0, w, h: lh, lineW: 0, line: 0, index: idx++ });
    }
    cursor += w;
  }
  for (const r of runs) r.lineW = cursor;
  return { width: cursor, height: lh, lineCount: 1, runs };
}

export function tokenizeCode(code: string, lang = "ts", theme = "vitesse-dark"): { line: number; tokens: { text: string; color: string }[] }[] {
  const g = globalThis as any;
  const defCol = theme.includes("light") ? "#24292F" : "#E6EDF3";
  if (typeof g.__vvShikiTokens === "function") {
    const rows = g.__vvShikiTokens(String(code ?? ""), String(lang || "ts"), String(theme || "vitesse-dark"));
    if (Array.isArray(rows)) {
      return rows.map((row: any[], idx: number) => ({
        line: idx + 1,
        tokens: Array.isArray(row)
          ? row.map((tk: any) => ({ text: String(tk.content ?? ""), color: String(tk.color || defCol) }))
          : [],
      }));
    }
  }
  const kw = new Set([
    "import", "export", "from", "const", "let", "var", "function", "return", "if", "else",
    "for", "while", "type", "interface", "class", "new", "async", "await", "true", "false",
    "func", "package", "struct", "defer", "go", "range", "switch", "case", "default",
  ]);
  return String(code ?? "").split("\n").map((lineText, idx) => {
    const tokens: { text: string; color: string }[] = [];
    const re = /(\/\/.*$|"(?:\\.|[^"])*"|'(?:\\.|[^'])*'|`(?:\\.|[^`])*`|\b\d+(?:\.\d+)?\b|\b[A-Za-z_]\w*\b|[^\sA-Za-z0-9_]+|\s+)/g;
    let m: RegExpExecArray | null;
    while ((m = re.exec(lineText)) !== null) {
      const tok = m[0];
      let color = "#E6EDF3";
      if (tok.startsWith("//")) color = "#7D8590";
      else if (tok[0] === "\"" || tok[0] === "'" || tok[0] === "`") color = "#A5D6FF";
      else if (/^\d/.test(tok)) color = "#79C0FF";
      else if (kw.has(tok)) color = "#FF7B72";
      else if (/^[A-Z]/.test(tok)) color = "#FFA657";
      tokens.push({ text: tok, color });
    }
    return { line: idx + 1, tokens };
  });
}

// ---- Refs ----
export function ref<T = any>(): { (v?: T): T; current: T | null } {
  let cur: T | null = null;
  const fn: any = function (v?: T) {
    if (arguments.length > 0) {
      cur = v as T;
      fn.current = cur;
    }
    return cur;
  };
  fn.current = null;
  return fn;
}

export function refs<T = any>(): T[] & { (v?: T): T[] } {
  const items: T[] = [];
  const fn: any = function (v?: T) {
    if (v !== undefined) items.push(v);
    return items;
  };
  return new Proxy(fn, {
    get(_target, prop) {
      if (prop === "__isRefArray") return true;
      const v = (items as any)[prop];
      return typeof v === "function" ? v.bind(items) : v;
    },
    set(_target, prop, value) {
      (items as any)[prop] = value;
      return true;
    },
  });
}

// ---- Easing & Time Primitives ----
function cubicBezier(x1: number, y1: number, x2: number, y2: number): (t: number) => number {
  return (x: number) => {
    if (x <= 0) return 0;
    if (x >= 1) return 1;
    let lo = 0, hi = 1, t = x;
    for (let i = 0; i < 8; i++) {
      const mt = 1 - t;
      const cx = 3 * mt * mt * t * x1 + 3 * mt * t * t * x2 + t * t * t;
      if (cx < x) lo = t; else hi = t;
      t = (lo + hi) * 0.5;
    }
    const mt = 1 - t;
    return 3 * mt * mt * t * y1 + 3 * mt * t * t * y2 + t * t * t;
  };
}

export const ease = {
  linear,
  inCubic: easeInCubic,
  outCubic: easeOutCubic,
  inOutCubic: easeInOutCubic,
  outExpo: easeOutExpo,
  inOutExpo: easeInOutExpo,
  outElastic: easeOutElastic,
  cubicBezier,
};

export function at(start: number, end: number, easeFn?: string | ((t: number) => number)): number {
  const t = useTime();
  const dur = end - start;
  const raw = dur <= 1e-6 ? (t >= start ? 1 : 0) : clamp(0, 1, (t - start) / dur);
  return easeFn ? resolveEase(easeFn)(raw) : raw;
}

export function springAt(
  start: number,
  opts: { mass?: number; stiffness?: number; damping?: number } = {},
): number {
  const dt = useTime() - start;
  if (dt <= 0) return 0;
  const m = Math.max(0.01, opts.mass ?? 1);
  const k = Math.max(1, opts.stiffness ?? 180);
  const c = Math.max(0.1, opts.damping ?? 20);
  const w0 = Math.sqrt(k / m);
  const zeta = c / (2 * Math.sqrt(k * m));
  if (zeta < 1) {
    const wd = w0 * Math.sqrt(1 - zeta * zeta);
    const env = Math.exp(-zeta * w0 * dt);
    return 1 - env * (Math.cos(wd * dt) + (zeta * w0 / wd) * Math.sin(wd * dt));
  }
  const env = Math.exp(-w0 * dt);
  return 1 - env * (1 + w0 * dt);
}

// ---- Reactive Signal val<T> + Deterministic CueTimeline ----
type TweenSeg = { start: number; end: number; to: any; ease: (t: number) => number };

function lerpVal(a: any, b: any, u: number): any {
  if (typeof a === "number" && typeof b === "number") return a + (b - a) * u;
  if (Array.isArray(a) && Array.isArray(b) && a.length === b.length) {
    return a.map((v, i) => lerpVal(v, b[i], u));
  }
  return u >= 0.5 ? b : a;
}

export function val<T>(initial: T): any {
  let base: any = initial;
  const segs: TweenSeg[] = [];
  const fn: any = function () {
    const t = useTime();
    let cur = base;
    for (let i = 0; i < segs.length; i++) {
      const s = segs[i];
      if (t <= s.start) break;
      if (t >= s.end) {
        cur = s.to;
      } else {
        const u = s.ease(clamp(0, 1, (t - s.start) / Math.max(1e-6, s.end - s.start)));
        cur = lerpVal(cur, s.to, u);
      }
    }
    return cur;
  };
  fn.__vvVal = true;
  fn.set = (v: T) => { base = v; return fn; };
  fn._addSeg = (start: number, end: number, to: any, easeFn: (t: number) => number) => {
    segs.push({ start, end, to, ease: easeFn });
    segs.sort((a, b) => a.start - b.start);
  };
  fn.map = <U>(mapper: (v: T) => U) => () => mapper(fn());
  return fn;
}

export class CueTimeline {
  private cursor = 0;
  private lastStart = 0;
  private cues = new Map<string, number>();
  private maxEnd = 0;
  private _handoff = -1;
  private _inner: any;
  private pendingNodeTweens: { target: any; toValue: any; start: number; end: number; easeFn: (t: number) => number }[] = [];

  constructor(initialCues?: Record<string, number>, inner?: any) {
    this._inner = inner || null;
    if (initialCues) {
      for (const k of Object.keys(initialCues)) {
        const v = Number(initialCues[k]);
        if (Number.isFinite(v)) this.cues.set(k, v);
      }
    }
  }

  private resolvePos(pos?: string | number): number {
    if (pos === undefined || pos === null) return this.cursor;
    if (typeof pos === "number") return Math.max(0, pos);
    const s = String(pos).trim();
    if (s === "<") return this.lastStart;
    if (s.startsWith("+=")) return Math.max(0, this.cursor + Number(s.slice(2)));
    if (s.startsWith("-=")) return Math.max(0, this.cursor - Number(s.slice(2)));
    const m = s.match(/^([A-Za-z0-9_-]+)\s*([+-]\s*\d+(?:\.\d+)?)?$/);
    if (m && this.cues.has(m[1])) {
      const base = this.cues.get(m[1])!;
      const off = m[2] ? Number(m[2].replace(/\s+/g, "")) : 0;
      return Math.max(0, base + off);
    }
    const n = Number(s);
    return Number.isFinite(n) ? Math.max(0, n) : this.cursor;
  }

  cue(name: string, atSec?: number): this {
    const t = atSec !== undefined ? Math.max(0, atSec) : this.cursor;
    this.cues.set(name, t);
    this.cursor = Math.max(this.cursor, t);
    return this;
  }

  until(cueName: string): this {
    const t = this.cues.get(cueName);
    if (t !== undefined && t > this.cursor) {
      this.lastStart = this.cursor;
      this.cursor = t;
      this.maxEnd = Math.max(this.maxEnd, t);
    }
    return this;
  }

  handoffAt(cueOrSec?: string | number): this {
    this._handoff = cueOrSec === undefined ? this.cursor : this.resolvePos(cueOrSec);
    return this;
  }

  wait(dur: number): this {
    this.lastStart = this.cursor;
    this.cursor += Math.max(0, dur);
    this.maxEnd = Math.max(this.maxEnd, this.cursor);
    return this;
  }

  to(target: any, toValue: any, durOrOpts: number | { dur?: number; ease?: any } = 0.6, pos?: string | number): this {
    const dur = typeof durOrOpts === "number" ? durOrOpts : (durOrOpts?.dur ?? 0.6);
    const easeFn = typeof durOrOpts === "object" && durOrOpts?.ease ? resolveEase(durOrOpts.ease) : easeOutCubic;
    const start = this.resolvePos(pos);
    const end = start + Math.max(1e-4, dur);
    if (target && typeof target._addSeg === "function") {
      target._addSeg(start, end, toValue, easeFn);
    } else if (target && toValue && typeof toValue === "object") {
      this.pendingNodeTweens.push({ target, toValue, start, end, easeFn });
    }
    this.lastStart = start;
    this.cursor = Math.max(this.cursor, end);
    this.maxEnd = Math.max(this.maxEnd, end);
    return this;
  }

  stagger<T>(items: T[], fn: (item: T, index: number, atPos: number) => void, step = 0.08, pos?: string | number): this {
    const base = this.resolvePos(pos);
    this.lastStart = base;
    for (let i = 0; i < items.length; i++) {
      const itemStart = base + i * step;
      this.cursor = itemStart;
      fn(items[i], i, itemStart);
    }
    return this;
  }

  sfx(
    kind: "click" | "doubleClick" | "key" | "whoosh" | "pop" | "tick" | "chime" | "shutter" | "thud" | string,
    opts?: { gain?: number; pitch?: number; pan?: number } | number,
    pos?: string | number,
  ): this {
    let resolvedPos = pos;
    let o: { gain?: number; pitch?: number; pan?: number } = {};
    if (typeof opts === "number") {
      resolvedPos = opts;
    } else if (opts && typeof opts === "object") {
      o = opts;
    }
    const t = this.resolvePos(resolvedPos);
    if (this._inner && typeof this._inner.sfx === "function") {
      this._inner.sfx(kind, { gain: o.gain, pitch: o.pitch, pan: o.pan, at: t });
    }
    return this;
  }

  flush(): void {
    for (let i = 0; i < this.pendingNodeTweens.length; i++) {
      const item = this.pendingNodeTweens[i];
      const node = typeof item.target === "function" ? item.target() : item.target;
      if (!node || !node._tracks) continue;
      for (const k of Object.keys(item.toValue)) {
        const propKey = k === "rotate" ? "rotation" : k === "w" ? "width" : k === "h" ? "height" : k;
        const tr = node._tracks[propKey];
        if (!tr || typeof tr._push !== "function") continue;
        const fromVal = tr.at(item.start);
        tr._push({
          at: item.start,
          kind: "tween",
          from: fromVal,
          to: item.toValue[k],
          seconds: Math.max(1e-4, item.end - item.start),
          ease: item.easeFn,
          lerp: tr.lerp,
        });
      }
    }
    this.pendingNodeTweens.length = 0;
  }

  duration(): number {
    const innerDur = this._inner ? Math.max(Number(this._inner.cursor) || 0, Number(this._inner.maxCursor) || 0) : 0;
    return Math.max(this.maxEnd, this.cursor, innerDur);
  }

  run(...steps: any[]): this { if (this._inner) this._inner.run(...steps); return this; }
  all(...steps: any[]): this { if (this._inner) this._inner.all(...steps); return this; }
  chain(...steps: any[]): this { if (this._inner) this._inner.chain(...steps); return this; }
  sequence(delay: number, ...steps: any[]): this { if (this._inner) this._inner.sequence(delay, ...steps); return this; }
  delay(sec: number, ...steps: any[]): this { if (this._inner) this._inner.delay(sec, ...steps); return this; }
  repeat(fn: any): this { if (this._inner) this._inner.repeat(fn); return this; }
  sub(fn: any): this { if (this._inner) this._inner.sub(fn); return this; }
  transition(opts: any): this { if (this._inner) this._inner.transition(opts); return this; }

  handoff(): number {
    return this._handoff;
  }

  cueMap(): Record<string, number> {
    const out: Record<string, number> = {};
    this.cues.forEach((v, k) => { out[k] = v; });
    return out;
  }
}

// ---- Composable Modifiers: fx & grad ----
export const fx = {
  paper(preset: any = "warm") {
    if (typeof preset === "string") return { kind: "paper", preset, amount: 0.08 };
    return { kind: "paper", preset: preset?.preset || "warm", amount: preset?.amount ?? 0.08 };
  },
  grain(amount = 0.05) { return { kind: "grain", amount }; },
  blur(radius = 8) { return { kind: "blur", radius }; },
  shadow(opts: { blur?: number; color?: string; offset?: [number, number] } = {}) {
    return { kind: "shadow", blur: opts.blur ?? 18, color: opts.color ?? "rgba(0,0,0,0.32)", offset: opts.offset ?? [0, 8] };
  },
  bloom(strength = 0.45, threshold = 0.65, radius = 16) { return { kind: "bloom", amount: strength, threshold, radius }; },
  vignette(amount = 0.35) { return { kind: "vignette", amount }; },
  glass(opts: { blur?: number; tint?: string; sheen?: number } = {}) {
    return { kind: "glass", radius: opts.blur ?? 22, color: opts.tint ?? "rgba(15,23,42,0.50)", amount: opts.sheen ?? 0.22 };
  },
  sheen(amount = 0.18, angle = 35) { return { kind: "sheen", amount, angle }; },
  shader(msl: string, uniforms: Record<string, any> = {}) { return { kind: "shader", msl, uniforms }; },
};

export const grad = {
  linear(angleDeg: number, stops: [number, string][]) {
    const mapped = (stops || []).map(([offset, color]) => ({ offset, color }));
    return {
      __vvLinear: true,
      angle: angleDeg,
      stops: mapped,
      css: () => (mapped[0] ? mapped[0].color : "#000000"),
    };
  },
  radial(stops: [number, string][], cx = 0, cy = 0, r = 500) {
    return {
      __vvRadial: true,
      cx,
      cy,
      rx: r,
      stops: (stops || []).map(([offset, color]) => ({ offset, color })),
    };
  },
};

// ---- 7 Composable JSX Nodes ----
function mapBoxProps(props: any = {}, children: any[] = []): any {
  const out: any = Object.assign({}, props);
  if (props.w !== undefined && out.width === undefined) out.width = props.w;
  if (props.h !== undefined && out.height === undefined) out.height = props.h;
  if (props.dir !== undefined && out.direction === undefined) {
    out.direction = props.dir === "col" ? "column" : props.dir;
  }
  if (props.pad !== undefined && out.padding === undefined) out.padding = props.pad;
  if (props.align !== undefined && out.alignItems === undefined) out.alignItems = props.align;
  if (props.justify !== undefined && out.justifyContent === undefined) out.justifyContent = props.justify;
  if (props.rotate !== undefined && out.rotation === undefined) out.rotation = props.rotate;
  if (props.tiltX !== undefined && out.rotateX === undefined) out.rotateX = props.tiltX;
  if (props.tiltY !== undefined && out.rotateY === undefined) out.rotateY = props.tiltY;
  if (props.blend !== undefined && out.compositeOperation === undefined) out.compositeOperation = props.blend;
  if (props.pos === "absolute") {
    out.layout = false;
    if (props.inset !== undefined && out.width === undefined && out.height === undefined) {
      const [sw, sh] = scenePictureSize();
      const ins = Number(props.inset) || 0;
      out.width = Math.max(1, sw - ins * 2);
      out.height = Math.max(1, sh - ins * 2);
    }
  } else if (out.layout === undefined) {
    out.layout = true;
  }
  if (children.length > 0 && out.children === undefined) {
    out.children = children.length === 1 ? children[0] : children;
  }
  return out;
}

export function Box(props: any = {}, ...children: any[]) {
  const mapped = mapBoxProps(props, children);
  const asKind = mapped.as;
  delete mapped.as;
  if (asKind === "node") return new Node(mapped);
  if (asKind === "layout") return new Layout(mapped);
  return new Rect(mapped);
}
(Box as any).__vvBuilder = true;

export function Text(props: any = {}, ...children: any[]) {
  const out: any = mapBoxProps(props, []);
  if (props.size !== undefined && out.fontSize === undefined) out.fontSize = props.size;
  delete out.size;
  if (props.weight !== undefined && out.fontWeight === undefined) out.fontWeight = props.weight;
  if (props.font !== undefined && out.fontFamily === undefined) out.fontFamily = props.font;
  if (props.color !== undefined && out.fill === undefined) out.fill = props.color;
  if (props.align !== undefined && out.textAlign === undefined) out.textAlign = props.align;
  if (props.wrap !== undefined && out.textWrap === undefined) out.textWrap = props.wrap;
  if (out.text === undefined) {
    const raw = children.length > 0 ? children : (props.children !== undefined ? [props.children] : []);
    if (raw.length === 1 && typeof raw[0] === "function") {
      out.text = raw[0];
    } else if (raw.length > 0) {
      out.text = raw.map((c: any) => (c && c.__vvText ? c.text : String(c ?? ""))).join("");
    }
  }
  return new Txt(out);
}
(Text as any).__vvBuilder = true;

export function Vector(props: any = {}) {
  const out: any = mapBoxProps(props, []);
  if (props.width !== undefined && out.lineWidth === undefined && !props.w) out.lineWidth = props.width;
  if (props.cap !== undefined && out.lineCap === undefined) out.lineCap = props.cap;
  if (props.join !== undefined && out.lineJoin === undefined) out.lineJoin = props.join;
  if (props.dash !== undefined && out.lineDash === undefined) out.lineDash = props.dash;
  if (props.trim !== undefined) {
    if (typeof props.trim === "function") {
      out.start = () => { const tr = props.trim(); return Array.isArray(tr) ? tr[0] : 0; };
      out.end = () => { const tr = props.trim(); return Array.isArray(tr) ? tr[1] : Number(tr); };
    } else if (Array.isArray(props.trim)) {
      out.start = props.trim[0];
      out.end = props.trim[1];
    } else {
      out.start = 0;
      out.end = props.trim;
    }
  }
  if (props.circle !== undefined) {
    if (typeof props.circle === "number") {
      out.width = props.circle * 2;
      out.height = props.circle * 2;
    } else if (Array.isArray(props.circle)) {
      out.width = (props.circle[0] ?? 50) * 2;
      out.height = (props.circle[1] ?? props.circle[0] ?? 50) * 2;
    } else {
      const rx = props.circle?.rx ?? props.circle?.r ?? 50;
      const ry = props.circle?.ry ?? props.circle?.r ?? rx;
      out.width = rx * 2;
      out.height = ry * 2;
    }
    return new Circle(out);
  }
  if (props.bezier !== undefined && Array.isArray(props.bezier) && props.bezier.length >= 4) {
    out.p0 = props.bezier[0];
    out.p1 = props.bezier[1];
    out.p2 = props.bezier[2];
    out.p3 = props.bezier[3];
    return new CubicBezier(out);
  }
  if (props.polygon !== undefined || props.sides !== undefined) {
    const poly = props.polygon || {};
    out.sides = poly.sides ?? props.sides ?? 6;
    if (poly.r !== undefined && out.width === undefined) {
      out.width = poly.r * 2;
      out.height = poly.r * 2;
    }
    return new Polygon(out);
  }
  if (props.grid !== undefined) {
    out.spacing = typeof props.grid === "number" ? props.grid : (props.grid?.spacing ?? 80);
    return new Grid(out);
  }
  if (props.d !== undefined || props.data !== undefined) {
    out.data = props.d ?? props.data;
    return new Path(out);
  }
  return new Line(out);
}
(Vector as any).__vvBuilder = true;

export function Media(props: any = {}) {
  const src = String(props.src || "");
  const isVideo = /\.(mp4|mov|webm|m4v)$/i.test(src);
  const out = mapBoxProps(props, []);
  if (isVideo) {
    const trim = Array.isArray(props.trim) ? props.trim : [0, 1e9];
    return new SceneCanvas(Object.assign(out, {
      canvasDraw: (cw: number, ch: number) => [{
        op: "video",
        imgSrc: src,
        videoTime: Math.max(0, (Number(trim[0]) || 0) + useTime()),
        dx: 0, dy: 0, dw: cw, dh: ch,
      }],
    }));
  }
  return new Img(out);
}
(Media as any).__vvBuilder = true;

export function Audio(props: any = {}) {
  return {
    __vvAudio: true,
    src: String(props.src || ""),
    start: Number(props.start) || 0,
    trim: Array.isArray(props.trim) ? props.trim : undefined,
    gainDb: Number(props.gainDb) || 0,
  };
}
(Audio as any).__vvBuilder = true;

// Painter2D wrapper over Draw: preserves ergonomic 6-method API (fill/stroke/text/image/batch/scope)
// while keeping all underlying Draw methods (layer/target/shader/scene3d/paper/cel/glyphs/video) accessible.
function wrapPainter2D(d: any, w: number, h: number) {
  if (d && d.__vvPainter2D) return d;
  const origFill = d.fill.bind(d);
  const origStroke = d.stroke.bind(d);
  const origText = d.text.bind(d);
  d.__vvPainter2D = true;
  d.width = w;
  d.height = h;
  d.fill = (pathOrSpec: any, paint: any, opts?: any) => {
    if (opts && typeof opts === "object") return origFill(pathOrSpec, Object.assign({ color: paint }, opts));
    return origFill(pathOrSpec, paint);
  };
  d.stroke = (pathOrSpec: any, paint: any, opts?: any) => {
    if (typeof paint === "object" && paint !== null && (paint.color !== undefined || paint.paint !== undefined || paint.width !== undefined)) {
      return origStroke(pathOrSpec, paint);
    }
    const line = Object.assign({ color: paint, width: opts?.width ?? opts?.lineWidth ?? 2 }, opts || {});
    return origStroke(pathOrSpec, line);
  };
  d.text = (str: string, x: number, y: number, opts?: any) => {
    const st = opts && typeof opts === "object" && opts.color === undefined && opts.fill !== undefined
      ? Object.assign({ color: opts.fill }, opts)
      : (opts || { color: "#FFFFFF" });
    return origText(str, x, y, st);
  };
  d.batch = (items: any, opts?: any) => {
    if (items && items.__vvDiscBatch) d.discs(items, opts);
    else if (items && items.__vvLineBatch) d.lines(items, opts);
  };
  d.scope = (opts: any, fn: () => void) => d.layer(opts, fn);
  return d;
}

export function Canvas(props: any = {}) {
  const out = mapBoxProps(props, []);
  if (props.source) {
    out.source = props.source;
    if (typeof props.draw === "function") out.draw = props.draw;
    return new SceneCanvas(out);
  }
  const drawCb = props.draw;
  delete out.draw;
  if (typeof props.drawOps === "function") {
    out.draw = props.drawOps;
    return new SceneCanvas(out);
  }
  if (typeof drawCb !== "function") {
    return new SceneCanvas(out);
  }
  return new SceneCanvas(Object.assign(out, {
    canvasDraw: (cw: number, ch: number) => {
      const d = new Draw(cw, ch);
      drawCb(wrapPainter2D(d, cw, ch), useTime());
      return d._cmds;
    },
  }));
}
(Canvas as any).__vvBuilder = true;

export function Shader(props: any = {}) {
  const out = mapBoxProps(props, []);
  const msl = String(props.source || props.msl || "");
  delete out.source;
  delete out.msl;
  delete out.uniforms;
  delete out.uniformTypes;
  const pixelScale = Math.max(0.25, Math.min(2, Number(props.pixelScale) || 1));
  let passObj: any = null;
  let tgtObj: any = null;
  let lastW = 0, lastH = 0;

  return new SceneCanvas(Object.assign(out, {
    canvasDraw: (cw: number, ch: number) => {
      const tw = Math.max(4, Math.round(cw * pixelScale));
      const th = Math.max(4, Math.round(ch * pixelScale));
      const rawU = typeof props.uniforms === "function" ? props.uniforms(useTime()) : (props.uniforms || {});
      const resolved: Record<string, any> = {};
      for (const k of Object.keys(rawU)) {
        const v = rawU[k];
        resolved[k] = typeof v === "function" ? v() : v;
      }
      if (!passObj && msl) {
        const schema: Record<string, string> = Object.assign({}, props.uniformTypes || {});
        for (const k of Object.keys(resolved)) {
          if (schema[k]) continue;
          const v = resolved[k];
          if (Array.isArray(v)) {
            schema[k] = v.length === 2 ? "vec2" : v.length === 3 ? "vec3" : v.length === 4 ? "vec4" : v.length === 16 ? "mat4" : "float";
          } else {
            schema[k] = "float";
          }
        }
        passObj = _gpu.pass({ source: msl, uniforms: schema });
      }
      if (!tgtObj || lastW !== tw || lastH !== th) {
        tgtObj = _gpu.target(tw, th, { format: "display" });
        lastW = tw;
        lastH = th;
      }
      if (passObj && tgtObj) {
        passObj.render(tgtObj, { uniforms: resolved });
        return [{ op: "gpuTarget", gpuTargetId: tgtObj._id, dx: 0, dy: 0, dw: cw, dh: ch }];
      }
      return [];
    },
  }));
}
(Shader as any).__vvBuilder = true;

// ---- Declarative <World3D> JSX Subtree ----
export const geo = {
  box: (w = 1, h = 1, d = 1) => s3dBox(w, h, d),
  sphere: (r = 0.5, seg = 24, hs?: number) => s3dSphere(r, seg, hs ?? Math.max(8, Math.round(seg * 0.75))),
  cylinder: (rt = 0.5, rb = 0.5, h = 1, seg = 24) => s3dCylinder(rt, rb, h, seg),
  torus: (r = 0.5, tube = 0.16, radSeg = 16, tubSeg = 32) => s3dTorus(r, tube, radSeg, tubSeg),
  plane: (w = 2, h = 2) => s3dPlane(w, h),
  circle: (r = 0.5, seg = 24) => s3dCircle(r, seg),
  tube: (pts: any, opts?: any) => s3dTube(pts, opts),
  extrude: (pts: any, opts?: any) => s3dExtrude(pts, opts),
  outline: (d: string, divisions?: number) => s3dOutline(d, divisions),
  vec3: (x = 0, y = 0, z = 0) => new S3DVec3(x, y, z),
  scene3d: (opts?: any) => new Scene3D(opts),
  group: () => new S3DGroup(),
  mesh: (g: any, m: any) => new S3DMesh(g, m),
  sprite: (m: any) => new S3DSprite(m),
  directionalLight: (c?: any, i?: number) => new DirectionalLight(c, i),
  hemisphereLight: (sky?: any, gnd?: any, i?: number) => new HemisphereLight(sky, gnd, i),
  pointLight: (c?: any, i?: number, d?: number, decay?: number) => new PointLight(c, i, d, decay),
  sky: (opts?: any) => new S3DSky(opts),
  dust: (positions?: any, seeds?: any) => new S3DDust(positions, seeds),
};

export const mat = {
  physical: (opts: any = {}) => s3dPhysical(opts),
  basic: (opts: any = {}) => s3dBasic(opts),
  sprite: (opts: any = {}) => s3dSpriteMat(opts),
  shadow: (opts: any = {}) => s3dShadowMat(opts),
  texture: (src: any) => s3dTexture(src),
};

function rv(v: any): any { return typeof v === "function" ? v() : v; }

export function Group3D(props: any = {}, ...children: any[]) {
  return { __vv3D: "group", props, children };
}
(Group3D as any).__vvBuilder = true;

export function Mesh3D(props: any = {}) {
  return { __vv3D: "mesh", props, children: [] };
}
(Mesh3D as any).__vvBuilder = true;

export function Light3D(props: any = {}) {
  return { __vv3D: "light", props, children: [] };
}
(Light3D as any).__vvBuilder = true;

export function Sky3D(props: any = {}) {
  return { __vv3D: "sky", props, children: [] };
}
(Sky3D as any).__vvBuilder = true;

export function Dust3D(props: any = {}) {
  return { __vv3D: "dust", props, children: [] };
}
(Dust3D as any).__vvBuilder = true;

function mount3DNode(parent: any, item: any) {
  if (!item) return;
  if (Array.isArray(item)) {
    for (const c of item) mount3DNode(parent, c);
    return;
  }
  const kind = item.__vv3D;
  const p = item.props || {};
  if (kind === "group") {
    const g = new S3DGroup();
    const pos = rv(p.pos); if (Array.isArray(pos)) g.position.set(pos[0] || 0, pos[1] || 0, pos[2] || 0);
    const rot = rv(p.rot); if (Array.isArray(rot)) g.rotation.set(rot[0] || 0, rot[1] || 0, rot[2] || 0);
    const sc = rv(p.scale);
    if (typeof sc === "number") g.scale.set(sc, sc, sc);
    else if (Array.isArray(sc)) g.scale.set(sc[0] ?? 1, sc[1] ?? 1, sc[2] ?? 1);
    for (const ch of item.children || []) mount3DNode(g, ch);
    parent.add(g);
  } else if (kind === "mesh") {
    const m = new S3DMesh(rv(p.geo) || geo.box(), rv(p.mat) || mat.physical({ color: "#60A5FA" }));
    const pos = rv(p.pos); if (Array.isArray(pos)) m.position.set(pos[0] || 0, pos[1] || 0, pos[2] || 0);
    const rot = rv(p.rot); if (Array.isArray(rot)) m.rotation.set(rot[0] || 0, rot[1] || 0, rot[2] || 0);
    const sc = rv(p.scale);
    if (typeof sc === "number") m.scale.set(sc, sc, sc);
    else if (Array.isArray(sc)) m.scale.set(sc[0] ?? 1, sc[1] ?? 1, sc[2] ?? 1);
    if (p.castShadow) m.castShadow = true;
    if (p.receiveShadow) m.receiveShadow = true;
    parent.add(m);
  } else if (kind === "light") {
    const lk = String(p.kind || "directional");
    let lt: any;
    if (lk === "hemisphere") lt = new HemisphereLight(rv(p.color) || "#FFFFFF", rv(p.ground) || "#1E293B", rv(p.intensity) ?? 0.8);
    else if (lk === "point") lt = new PointLight(rv(p.color) || "#FFFFFF", rv(p.intensity) ?? 2, p.distance ?? 20, p.decay ?? 2);
    else lt = new DirectionalLight(rv(p.color) || "#FFFFFF", rv(p.intensity) ?? 1.8);
    const pos = rv(p.pos); if (Array.isArray(pos)) lt.position.set(pos[0] || 0, pos[1] || 0, pos[2] || 0);
    if (p.castShadow) lt.castShadow = true;
    parent.add(lt);
  } else if (kind === "sky") {
    parent.add(new S3DSky(p));
  } else if (kind === "dust") {
    if (!item._cachedDust) {
      const cnt = Math.max(8, Math.min(2000, Number(p.count) || 120));
      const spread = Number(p.spread) || 8;
      const posArr = new Array(cnt * 3);
      const seedArr = new Array(cnt);
      let s = (Number(p.seed) || 42) >>> 0;
      const rnd = () => { s = (s * 1664525 + 1013904223) >>> 0; return s / 4294967296; };
      for (let i = 0; i < cnt; i++) {
        posArr[i * 3] = (rnd() - 0.5) * spread * 2;
        posArr[i * 3 + 1] = (rnd() - 0.3) * spread;
        posArr[i * 3 + 2] = (rnd() - 0.5) * spread * 2;
        seedArr[i] = rnd();
      }
      item._cachedDust = new S3DDust(posArr, seedArr);
    }
    const dNode = item._cachedDust;
    if (p.color !== undefined) dNode.color.set(rv(p.color));
    dNode.alpha = Number(rv(p.alpha) ?? 0.55);
    parent.add(dNode);
  }
}

export function World3D(props: any = {}, ...children: any[]) {
  const out = mapBoxProps(props, []);
  const kids = children.length > 0 ? children : (props.children ? [props.children] : []);
  return new SceneCanvas(Object.assign(out, {
    canvasDraw: (cw: number, ch: number) => {
      const sc = new Scene3D({
        width: cw,
        height: ch,
        background: rv(props.bg ?? props.background),
        transparent: props.transparent ?? !(props.bg ?? props.background),
        env: rv(props.env) ?? "studio",
        bloom: rv(props.bloom),
        grade: rv(props.grade),
      });
      const cam = rv(props.camera);
      if (cam) {
        if (Array.isArray(cam.pos)) sc.camera.position.set(cam.pos[0], cam.pos[1], cam.pos[2]);
        if (Array.isArray(cam.target)) sc.camera.lookAt(cam.target[0], cam.target[1], cam.target[2]);
        if (typeof cam.fov === "number") sc.camera.fov = cam.fov;
      }
      for (const ch3 of kids) mount3DNode(sc, ch3);
      if (typeof props.setup === "function") props.setup(sc, useTime());
      return [{ op: "scene3d", scene3d: sc._toSpec(cw, ch), dx: 0, dy: 0, dw: cw, dh: ch }];
    },
  }));
}
(World3D as any).__vvBuilder = true;

// ---- defineMotion & scene ----
export function scene(id: string, optsOrFn: any, maybeFn?: any) {
  const hasOpts = typeof optsOrFn === "object" && optsOrFn !== null && typeof maybeFn === "function";
  const opts = hasOpts ? optsOrFn : {};
  const fn = hasOpts ? maybeFn : optsOrFn;
  return {
    __vvScene: true,
    id: String(id || "scene"),
    duration: Number(opts.duration) || 0,
    cues: opts.cues || null,
    meta: opts.meta || "",
    setup: fn,
  };
}

export function defineMotion(cfg: any = {}) {
  const [metaW, metaH] = scenePictureSize();
  const width = Number(cfg.width) || metaW || 1920;
  const height = Number(cfg.height) || metaH || 1080;
  const fps = Number(cfg.fps) || sceneFps() || 60;
  const background = cfg.background || "#0B0F17";

  const rawScenes = Array.isArray(cfg.scenes) && cfg.scenes.length > 0
    ? cfg.scenes
    : (typeof cfg.setup === "function" ? [scene("main", { duration: cfg.duration || 5 }, cfg.setup)] : []);

  const reactiveScenes = rawScenes.map((scDef: any, idx: number) => {
    if (!scDef || !scDef.__vvScene) return scDef;
    const scId = scDef.id || `scene-${idx + 1}`;
    return {
      __vvReactiveScene: true,
      name: scId,
      opts: { name: scId, cues: scDef.cues || undefined, meta: scDef.meta || undefined },
      setup({ view, timeline, random, cues }: any) {
        view.fill(background);
        const tl = new CueTimeline(cues || scDef.cues || undefined, timeline);
        const stage = {
          width,
          height,
          fps,
          view,
          timeline,
          add(node: any) { view.add(node); },
        };
        const ret = typeof scDef.setup === "function" ? scDef.setup({ tl, stage, random }) : null;
        const mountRet = (x: any) => {
          if (!x) return;
          if (Array.isArray(x)) { for (const item of x) mountRet(item); }
          else if (x.__vvFragment) { for (const item of x.children || []) mountRet(item); }
          else if (x.__vvSceneNode || x instanceof Node) view.add(x);
        };
        mountRet(ret);
        tl.flush();
        const dur = scDef.duration > 0 ? scDef.duration : Math.max(0.5, tl.duration());
        if (tl.handoff() >= 0) {
          timeline.handoff = tl.handoff();
        }
        if (timeline.cursor < dur) {
          timeline.wait(dur - timeline.cursor);
        }
      },
    };
  });

  return makeReactiveProject({
    title: cfg.title || cfg.name || "",
    blurb: cfg.blurb,
    width,
    height,
    fps,
    posterTime: cfg.posterTime,
    background,
    fonts: cfg.fonts,
    audio: Array.isArray(cfg.audio) ? cfg.audio : (typeof cfg.audio === "string" && cfg.audio ? [{ src: cfg.audio }] : []),
    sfx: cfg.sfx,
    scenes: reactiveScenes,
  });
}
