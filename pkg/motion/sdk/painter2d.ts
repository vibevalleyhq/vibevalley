import { Color } from "vv:motion/_scene2d";

const clamp = (v: number, lo = 0, hi = 1) => (v < lo ? lo : v > hi ? hi : v);
const clamp01 = (v: number) => (v < 0 ? 0 : v > 1 ? 1 : v);
const lerp = (a: number, b: number, t: number) => a + (b - a) * t;
const prng = (seed: number) => {
  let s = (seed | 0) || 1;
  return () => { s = (s * 1664525 + 1013904223) >>> 0; return s / 4294967296; };
};
const hash2 = (x: number, y: number, seed = 0) => {
  let h = (Math.imul(x | 0, 374761393) + Math.imul(y | 0, 668265263) + Math.imul(seed | 0, 1442695041)) >>> 0;
  h = Math.imul(h ^ (h >>> 13), 1274126177) >>> 0;
  return ((h ^ (h >>> 16)) >>> 0) / 4294967296;
};

export class Gradient {
  kind: "linear" | "radial";
  x0: number; y0: number; x1: number; y1: number;
  r0: number; r1: number;
  stops: { o: number; c: string }[];
  constructor(kind: "linear" | "radial", x0: number, y0: number, x1: number, y1: number, r0 = 0, r1 = 0, stops: any[] = []) {
    this.kind = kind;
    this.x0 = x0; this.y0 = y0; this.x1 = x1; this.y1 = y1;
    this.r0 = r0; this.r1 = r1;
    this.stops = [];
    for (let i = 0; i < stops.length; i++) {
      const st = stops[i];
      if (Array.isArray(st)) {
        const a = st[0], b = st[1];
        if (typeof a === "number") this.stops.push({ o: a, c: String(b) });
        else this.stops.push({ o: typeof b === "number" ? b : (stops.length > 1 ? i / (stops.length - 1) : 0), c: String(a) });
      } else if (st && typeof st === "object") {
        this.stops.push({ o: Number(st.at ?? st.offset ?? st.o ?? 0), c: String(st.color ?? st.c ?? "#000") });
      } else if (typeof st === "string") {
        this.stops.push({ o: stops.length > 1 ? i / (stops.length - 1) : 0, c: st });
      }
    }
  }
  stop(at: number, color: string): this {
    this.stops.push({ o: at, c: String(color) });
    return this;
  }
  toDTO() {
    return {
      kind: this.kind,
      x0: this.x0, y0: this.y0, x1: this.x1, y1: this.y1,
      r0: this.r0, r1: this.r1,
      stops: this.stops,
    };
  }
}

export function linear(x0: number, y0: number, x1: number, y1: number, stops: any[] = []): Gradient {
  return new Gradient("linear", x0, y0, x1, y1, 0, 0, stops);
}

export function radial(x0: number, y0: number, r0OrR: number, x1OrStops?: any, y1?: number, r1?: number, stops?: any[]): Gradient {
  if (typeof x1OrStops === "number" && typeof y1 === "number" && typeof r1 === "number") {
    return new Gradient("radial", x0, y0, x1OrStops, y1, r0OrR, r1, stops || []);
  }
  const st = Array.isArray(x1OrStops) ? x1OrStops : [];
  return new Gradient("radial", x0, y0, x0, y0, 0, r0OrR, st);
}

function isGradientLike(p: any): boolean {
  return !!(p && typeof p === "object" && (p instanceof Gradient || typeof p.toDTO === "function"));
}

function isLayerLike(s: any): boolean {
  return !!(s && typeof s === "object" && (s instanceof Layer || (typeof s.width === "number" && Array.isArray(s.cmds))));
}

function isGPUTargetLike(s: any): boolean {
  return !!(s && typeof s === "object" && typeof s._id === "number" && s._id > 0 && !Array.isArray(s.cmds) && typeof s._toSpec !== "function");
}

function isScene3DLike(s: any): boolean {
  return !!(s && typeof s === "object" && typeof s._toSpec === "function");
}

function isVideoLike(s: any): boolean {
  return !!(s && typeof s === "object" && typeof s.src === "string" && typeof s._t === "number" && typeof s.seek === "function");
}

interface LayerCacheMeta {
  key: string;
  canCache: boolean;
  small: boolean;
  draws: number;
}

let __layerSeq = 0;
const __layerCmdCache = new WeakMap<any[], LayerCacheMeta>();

function inspectStaticLayerCmds(cmds: any[]): { static2D: boolean; count: number } {
  let count = 0;
  const stack: any[][] = [cmds];
  while (stack.length > 0) {
    const list = stack.pop()!;
    for (let i = 0; i < list.length; i++) {
      const c = list[i];
      if (!c) continue;
      count++;
      if (c.op === "gpuTarget" || c.op === "scene3d" || c.op === "video") {
        return { static2D: false, count };
      }
      if (Array.isArray(c.children) && c.children.length > 0) {
        stack.push(c.children);
      }
    }
  }
  return { static2D: true, count };
}

export function encodeLayerDrawCmd(src: any, x: number, y: number, w: number, h: number, alpha: number, blend: any, isOffscreen: boolean, pathClip = false): any {
  const lw = Number(src.width) || 0;
  const lh = Number(src.height) || 0;
  if (!isOffscreen && lw > 0 && lh > 0 && Array.isArray(src.cmds)) {
    let meta = __layerCmdCache.get(src.cmds);
    if (!meta) {
      const info = inspectStaticLayerCmds(src.cmds);
      const vmID = Number((globalThis as any).__vvVMID) || 1;
      meta = {
        key: "V" + vmID + "_" + (++__layerSeq),
        canCache: info.static2D && info.count >= 8,
        small: info.static2D && info.count >= 2 && lw <= 512 && lh <= 512,
        draws: 0,
      };
      __layerCmdCache.set(src.cmds, meta);
    }
    // A path mask over a small repeated tile can sample it in a single pass.
    // Outside the clip keep simple drawings inline, without allocating an FBO.
    const retain = meta.canCache || (meta.small && pathClip && alpha === 1 && !blend);
    if (retain) meta.draws++;
    // Activate GPU FBO retention on the 2nd draw of the same cmds Array so one-shot per-frame
    // scratch layers (redrawn every frame) never allocate ephemeral offscreen FBOs.
    if (retain && meta.draws >= 2) {
      return {
        op: "cachedLayer",
        layerKey: meta.key,
        sw: lw,
        sh: lh,
        dx: x,
        dy: y,
        dw: w,
        dh: h,
        alpha: alpha < 1 ? alpha : undefined,
        blend,
        children: meta.draws === 2 ? src.cmds : undefined,
      };
    }
  }
  const sx = lw > 0 ? w / lw : 1, sy = lh > 0 ? h / lh : 1;
  return { op: "group", group: { x, y, sx, sy, hasScale: sx !== 1 || sy !== 1, alpha, hasAlpha: alpha < 1, blend }, children: src.cmds };
}
(globalThis as any).__vvEncodeLayerDrawCmd = encodeLayerDrawCmd;

function decodeBase64RGBA(b64: string, outLen: number): Uint8ClampedArray {
  const full = new Uint8ClampedArray(Math.max(0, outLen));
  if (b64.length > 0) {
    const lut = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    const inv = new Int8Array(128).fill(-1);
    for (let i = 0; i < 64; i++) inv[lut.charCodeAt(i)] = i;
    let di = 0;
    for (let i = 0; i + 3 < b64.length && di < full.length; i += 4) {
      const c0 = inv[b64.charCodeAt(i) & 127];
      const c1 = inv[b64.charCodeAt(i + 1) & 127];
      const ch2 = b64.charCodeAt(i + 2);
      const ch3 = b64.charCodeAt(i + 3);
      const c2 = ch2 === 61 ? -1 : inv[ch2 & 127];
      const c3 = ch3 === 61 ? -1 : inv[ch3 & 127];
      if (c0 < 0 || c1 < 0) break;
      full[di++] = (c0 << 2) | (c1 >> 4);
      if (c2 >= 0 && di < full.length) full[di++] = ((c1 & 15) << 4) | (c2 >> 2);
      if (c3 >= 0 && di < full.length) full[di++] = ((c2 & 3) << 6) | c3;
    }
  }
  return full;
}

if (!(globalThis as any).__vvRasterLayerPixels) {
  (globalThis as any).__vvRasterLayerPixels = (w: number, h: number, cmdsJSON: string): number[] => {
    const fn = (globalThis as any).__vvRasterLayerBase64;
    const b64 = typeof fn === "function" ? String(fn(w, h, cmdsJSON) || "") : "";
    const bytes = decodeBase64RGBA(b64, Math.max(0, (Number(w) || 0) * (Number(h) || 0) * 4));
    const arr = new Array<number>(bytes.length);
    for (let i = 0; i < bytes.length; i++) arr[i] = bytes[i];
    return arr;
  };
}

function encodePaint(p: any): any {
  if (!p) return null;
  if (isGradientLike(p)) return p.toDTO();
  if (typeof p === "string") return { kind: "color", color: p };
  if (typeof p.css === "function") return { kind: "color", color: p.css() };
  if (typeof p === "object" && p.kind) return p;
  return { kind: "color", color: String(p) };
}

function encodeShadow(sh: any): any {
  if (!sh || !sh.color) return undefined;
  return {
    color: typeof sh.color.css === "function" ? sh.color.css() : String(sh.color),
    blur: Number(sh.blur) || 0,
    ox: Number(sh.x ?? sh.ox ?? 0) || 0,
    oy: Number(sh.y ?? sh.oy ?? 0) || 0,
  };
}

// ---- Path Builder ----
export class Path {
  _parts: string[] = [];
  _pts: [number, number][] = [];
  box: [number, number, number, number] | null = null;
  _roundRect: [number, number, number, number, number] | null = null;
  _circle: [number, number, number] | null = null;
  _ellipse: [number, number, number, number] | null = null;
  _cx = 0; _cy = 0; _sx = 0; _sy = 0;
  get n(): number { return this._parts.length + (this.box || this._roundRect || this._circle || this._ellipse ? 1 : 0); }

  _clearFast() {
    if (this.box) {
      const [x, y, w, h] = this.box;
      this.box = null;
      this._parts.push("M" + x + " " + y + "L" + (x + w) + " " + y + "L" + (x + w) + " " + (y + h) + "L" + x + " " + (y + h) + "Z");
    }
    this._roundRect = null;
    this._circle = null;
    this._ellipse = null;
  }

  moveTo(x: number, y: number): this {
    this._clearFast();
    this._parts.push("M" + x + " " + y);
    this._cx = this._sx = x; this._cy = this._sy = y;
    this._pts.push([x, y]);
    return this;
  }
  lineTo(x: number, y: number): this {
    this._clearFast();
    this._parts.push("L" + x + " " + y);
    this._cx = x; this._cy = y;
    this._pts.push([x, y]);
    return this;
  }
  quadraticCurveTo(cpx: number, cpy: number, x: number, y: number): this {
    this._clearFast();
    this._parts.push("Q" + cpx + " " + cpy + " " + x + " " + y);
    const x0 = this._cx, y0 = this._cy;
    for (let i = 1; i <= 8; i++) {
      const t = i / 8, m = 1 - t;
      this._pts.push([m * m * x0 + 2 * m * t * cpx + t * t * x, m * m * y0 + 2 * m * t * cpy + t * t * y]);
    }
    this._cx = x; this._cy = y;
    return this;
  }
  bezierCurveTo(cp1x: number, cp1y: number, cp2x: number, cp2y: number, x: number, y: number): this {
    this._clearFast();
    this._parts.push("C" + cp1x + " " + cp1y + " " + cp2x + " " + cp2y + " " + x + " " + y);
    const x0 = this._cx, y0 = this._cy;
    for (let i = 1; i <= 10; i++) {
      const t = i / 10, m = 1 - t;
      this._pts.push([
        m * m * m * x0 + 3 * m * m * t * cp1x + 3 * m * t * t * cp2x + t * t * t * x,
        m * m * m * y0 + 3 * m * m * t * cp1y + 3 * m * t * t * cp2y + t * t * t * y,
      ]);
    }
    this._cx = x; this._cy = y;
    return this;
  }
  closePath(): this {
    this._clearFast();
    this._parts.push("Z");
    this._pts.push([this._sx, this._sy]);
    this._cx = this._sx; this._cy = this._sy;
    return this;
  }
  rect(x: number, y: number, w: number, h: number): this {
    if (this._parts.length === 0 && !this.box && !this._roundRect && !this._circle && !this._ellipse) {
      this.box = [x, y, w, h];
      this._pts = [[x, y], [x + w, y], [x + w, y + h], [x, y + h], [x, y]];
      return this;
    }
    this.moveTo(x, y).lineTo(x + w, y).lineTo(x + w, y + h).lineTo(x, y + h).closePath();
    return this;
  }
  roundRect(x: number, y: number, w: number, h: number, r: number | number[]): this {
    const isArr = Array.isArray(r);
    const r0 = isArr ? Number(r[0]) || 0 : Number(r) || 0;
    const r1 = isArr ? Number(r[1] ?? r0) || 0 : r0;
    const r2 = isArr ? Number(r[2] ?? r0) || 0 : r0;
    const r3 = isArr ? Number(r[3] ?? r1) || 0 : r0;
    const uniform = r0 === r1 && r1 === r2 && r2 === r3;
    if (uniform && this._parts.length === 0 && !this.box && !this._roundRect && !this._circle && !this._ellipse) {
      this._roundRect = [x, y, w, h, r0];
      this._pts = [[x, y], [x + w, y], [x + w, y + h], [x, y + h], [x, y]];
      return this;
    }
    const maxR = Math.min(Math.abs(w), Math.abs(h)) * 0.5;
    const tl = Math.min(r0, maxR), tr = Math.min(r1, maxR), br = Math.min(r2, maxR), bl = Math.min(r3, maxR);
    this.moveTo(x + tl, y);
    this.lineTo(x + w - tr, y);
    if (tr > 0) this.quadraticCurveTo(x + w, y, x + w, y + tr);
    this.lineTo(x + w, y + h - br);
    if (br > 0) this.quadraticCurveTo(x + w, y + h, x + w - br, y + h);
    this.lineTo(x + bl, y + h);
    if (bl > 0) this.quadraticCurveTo(x, y + h, x, y + h - bl);
    this.lineTo(x, y + tl);
    if (tl > 0) this.quadraticCurveTo(x, y, x + tl, y);
    return this.closePath();
  }
  ellipse(cx: number, cy: number, rx: number, ry: number, rot = 0, a0 = 0, a1 = Math.PI * 2, ccw = false): this {
    const full = Math.abs(a1 - a0) >= Math.PI * 2 - 1e-4 && rot === 0;
    if (full && this._parts.length === 0 && !this.box && !this._roundRect && !this._circle && !this._ellipse) {
      if (Math.abs(rx - ry) < 1e-4) this._circle = [cx, cy, rx];
      else this._ellipse = [cx, cy, rx, ry];
      return this;
    }
    this._clearFast();
    let sweep = a1 - a0;
    if (ccw && sweep > 0) sweep -= Math.PI * 2;
    if (!ccw && sweep < 0) sweep += Math.PI * 2;
    const steps = Math.max(8, Math.ceil((Math.abs(sweep) / (Math.PI * 2)) * 48));
    const cosR = Math.cos(rot), sinR = Math.sin(rot);
    for (let i = 0; i <= steps; i++) {
      const a = a0 + (sweep * i) / steps;
      const lx = Math.cos(a) * rx, ly = Math.sin(a) * ry;
      const px = cx + lx * cosR - ly * sinR;
      const py = cy + lx * sinR + ly * cosR;
      if (i === 0 && this._parts.length === 0) this.moveTo(px, py);
      else if (i === 0) this.lineTo(px, py);
      else this.lineTo(px, py);
    }
    if (full) this.closePath();
    return this;
  }
  arc(cx: number, cy: number, r: number, a0: number, a1: number, ccw = false): this {
    return this.ellipse(cx, cy, r, r, 0, a0, a1, ccw);
  }
  arcTo(x1: number, y1: number, x2: number, y2: number, r: number): this {
    this._clearFast();
    if (r <= 0) return this.lineTo(x1, y1);
    return this.quadraticCurveTo(x1, y1, x2, y2);
  }
  addPath(other: Path): this {
    if (!other) return this;
    this._clearFast();
    const spec = other.toSpec();
    if (spec.d) this._parts.push(spec.d);
    else if (spec.box) this.rect(spec.box[0], spec.box[1], spec.box[2], spec.box[3]);
    else if (spec.roundRect) this.roundRect(spec.roundRect[0], spec.roundRect[1], spec.roundRect[2], spec.roundRect[3], spec.roundRect[4]);
    else if (spec.circle) this.ellipse(spec.circle[0], spec.circle[1], spec.circle[2], spec.circle[2]);
    else if (spec.ellipse) this.ellipse(spec.ellipse[0], spec.ellipse[1], spec.ellipse[2], spec.ellipse[3]);
    return this;
  }
  bounds(): [number, number, number, number] {
    if (this.box) return this.box.slice() as any;
    if (this._roundRect) return [this._roundRect[0], this._roundRect[1], this._roundRect[2], this._roundRect[3]];
    if (this._circle) { const [cx, cy, r] = this._circle; return [cx - r, cy - r, r * 2, r * 2]; }
    if (this._ellipse) { const [cx, cy, rx, ry] = this._ellipse; return [cx - rx, cy - ry, rx * 2, ry * 2]; }
    if (this._pts.length === 0) return [0, 0, 0, 0];
    let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    for (const [x, y] of this._pts) {
      if (x < x0) x0 = x; if (y < y0) y0 = y;
      if (x > x1) x1 = x; if (y > y1) y1 = y;
    }
    return [x0, y0, x1 - x0, y1 - y0];
  }
  _samplePts(): [number, number][] {
    if (this._pts.length >= 2) return this._pts;
    if (this._circle) {
      const [cx, cy, r] = this._circle;
      const out: [number, number][] = [];
      for (let i = 0; i <= 48; i++) {
        const a = (i / 48) * Math.PI * 2;
        out.push([cx + Math.cos(a) * r, cy + Math.sin(a) * r]);
      }
      return out;
    }
    return this._pts;
  }
  arcLength(): number {
    const pts = this._samplePts();
    let len = 0;
    for (let i = 1; i < pts.length; i++) {
      len += Math.hypot(pts[i][0] - pts[i - 1][0], pts[i][1] - pts[i - 1][1]);
    }
    return len;
  }
  pointAt(t: number): [number, number] {
    const pts = this._samplePts();
    if (pts.length === 0) return [0, 0];
    if (pts.length === 1) return pts[0];
    const total = this.arcLength();
    const target = clamp01(t) * total;
    let acc = 0;
    for (let i = 1; i < pts.length; i++) {
      const seg = Math.hypot(pts[i][0] - pts[i - 1][0], pts[i][1] - pts[i - 1][1]);
      if (acc + seg >= target && seg > 1e-6) {
        const u = (target - acc) / seg;
        return [lerp(pts[i - 1][0], pts[i][0], u), lerp(pts[i - 1][1], pts[i][1], u)];
      }
      acc += seg;
    }
    return pts[pts.length - 1];
  }
  tangentAt(t: number): [number, number] {
    const p0 = this.pointAt(Math.max(0, t - 0.005));
    const p1 = this.pointAt(Math.min(1, t + 0.005));
    const dx = p1[0] - p0[0], dy = p1[1] - p0[1];
    const len = Math.hypot(dx, dy) || 1;
    return [dx / len, dy / len];
  }
  trim(start: number, end: number): Path {
    return trimPath(this, start, end);
  }
  toSpec(): any {
    if (this.box) return { box: this.box };
    if (this._roundRect) return { roundRect: this._roundRect };
    if (this._circle) return { circle: this._circle };
    if (this._ellipse) return { ellipse: this._ellipse };
    return { d: this._parts.join("") };
  }
}

export function path(): Path { return new Path(); }
export function rect(x: number, y: number, w: number, h: number): Path { return new Path().rect(x, y, w, h); }
export function roundRect(x: number, y: number, w: number, h: number, r: number | number[]): Path { return new Path().roundRect(x, y, w, h, r); }
export function circle(cx: number, cy: number, r: number): Path { return new Path().ellipse(cx, cy, r, r); }
export function ellipse(cx: number, cy: number, rx: number, ry: number, rot = 0): Path { return new Path().ellipse(cx, cy, rx, ry, rot); }
export function poly(pts: readonly [number, number][], close = true): Path {
  const p = new Path();
  if (pts && pts.length > 0) {
    p.moveTo(pts[0][0], pts[0][1]);
    for (let i = 1; i < pts.length; i++) p.lineTo(pts[i][0], pts[i][1]);
    if (close) p.closePath();
  }
  return p;
}
export function svgPath(d: string): Path {
  const p = new Path();
  p._parts.push(String(d || ""));
  return p;
}

export function trimPath(p: Path, start: number, end: number): Path {
  const s = clamp01(start), e = clamp01(end);
  if (e <= s + 1e-4) return new Path();
  if (s <= 1e-4 && e >= 1 - 1e-4) return p;
  const pts = p._samplePts();
  if (pts.length < 2) return p;
  const total = p.arcLength();
  if (total <= 1e-6) return new Path();
  const d0 = s * total, d1 = e * total;
  const out = new Path();
  let acc = 0, started = false;
  for (let i = 1; i < pts.length; i++) {
    const a = pts[i - 1], b = pts[i];
    const seg = Math.hypot(b[0] - a[0], b[1] - a[1]);
    if (seg <= 1e-6) continue;
    const segEnd = acc + seg;
    if (segEnd >= d0 && acc <= d1) {
      const u0 = clamp01((d0 - acc) / seg);
      const u1 = clamp01((d1 - acc) / seg);
      const x0 = lerp(a[0], b[0], u0), y0 = lerp(a[1], b[1], u0);
      const x1 = lerp(a[0], b[0], u1), y1 = lerp(a[1], b[1], u1);
      if (!started) { out.moveTo(x0, y0); started = true; }
      out.lineTo(x1, y1);
    }
    acc = segEnd;
  }
  return out;
}
export function pathLength(p: Path): number { return p.arcLength(); }
export function pathPointAt(p: Path, t: number): [number, number] { return p.pointAt(t); }
export function pathTangentAt(p: Path, t: number): [number, number] { return p.tangentAt(t); }
export function lerpPath(a: Path, b: Path, t: number): Path { return t < 0.5 ? a : b; }
export function pathUnion(a: Path, b: Path): Path { return new Path().addPath(a).addPath(b); }
export function pathSubtract(a: Path, _b: Path): Path { return a; }
export function pathIntersect(a: Path, _b: Path): Path { return a; }
export function pathXor(a: Path, b: Path): Path { return new Path().addPath(a).addPath(b); }
export function pathBool(op: string, a: Path, b: Path): Path {
  if (op === "union") return pathUnion(a, b);
  return a;
}

// ---- Batches ----
export class LineBatch {
  capacity: number;
  count = 0;
  segs: any[] = [];
  constructor(capacity = 1024) { this.capacity = capacity; }
  clear() { this.count = 0; this.segs.length = 0; return this; }
  add(x0: number, y0: number, x1: number, y1: number, width = 1, color = "#ffffff") {
    this.segs.push({ x0, y0, x1, y1, w: width, c: String(color) });
    this.count = this.segs.length;
    return this;
  }
  push(x0: number, y0: number, x1: number, y1: number, width = 1, color = "#ffffff") {
    return this.add(x0, y0, x1, y1, width, color);
  }
  seg(x0: number, y0: number, x1: number, y1: number, width: number, r: number, g: number, b: number, a = 1) {
    const col = "rgba(" + Math.round(clamp01(r) * 255) + "," + Math.round(clamp01(g) * 255) + "," + Math.round(clamp01(b) * 255) + "," + Number(clamp01(a).toFixed(4)) + ")";
    return this.add(x0, y0, x1, y1, width, col);
  }
  draw(d: Draw, o?: any) { d.lines(this, o); return this; }
}
export function lineBatch(capacity = 1024): LineBatch { return new LineBatch(capacity); }

export class DiscBatch {
  capacity: number;
  count = 0;
  items: any[] = [];
  constructor(capacity = 1024) { this.capacity = capacity; }
  clear() { this.count = 0; this.items.length = 0; return this; }
  add(x: number, y: number, r: number, color = "#ffffff", soft = 0) {
    this.items.push({ x, y, r, c: String(color), s: soft });
    this.count = this.items.length;
    return this;
  }
  push(x: number, y: number, r: number, color = "#ffffff", soft = 0) {
    return this.add(x, y, r, color, soft);
  }
  draw(d: Draw, o?: any) { d.discs(this, o); return this; }
}
export function discBatch(capacity = 1024): DiscBatch { return new DiscBatch(capacity); }

// ---- Picture & Layer ----
export class Picture {
  src: string;
  width: number;
  height: number;
  constructor(src: string) {
    this.src = src;
    const sz = (globalThis as any).__vvImageSize ? (globalThis as any).__vvImageSize(src) : [0, 0];
    this.width = Number(sz[0]) || 0;
    this.height = Number(sz[1]) || 0;
  }
}
export function image(src: string): Picture { return new Picture(src); }

export class Layer {
  width: number;
  height: number;
  cmds: any[] = [];
  constructor(w: number, h: number) { this.width = w; this.height = h; }
  draw(fn: (d: Draw) => any): any {
    const rec = new Draw(this.width, this.height);
    rec._isOffscreen = true;
    const res = fn(rec);
    this.cmds = rec._cmds;
    return res !== undefined ? res : this;
  }
  clear(): this { this.cmds = []; return this; }
  pixels(x = 0, y = 0, w = this.width, h = this.height): Uint8ClampedArray {
    const fn = (globalThis as any).__vvRasterLayerBase64;
    const b64 = typeof fn === "function" ? String(fn(this.width, this.height, JSON.stringify(this.cmds)) || "") : "";
    const full = decodeBase64RGBA(b64, Math.max(0, this.width * this.height * 4));
    if (x === 0 && y === 0 && w === this.width && h === this.height) return full;
    const out = new Uint8ClampedArray(Math.max(0, w * h * 4));
    for (let row = 0; row < h; row++) {
      const sy = y + row;
      if (sy < 0 || sy >= this.height) continue;
      for (let col = 0; col < w; col++) {
        const sx = x + col;
        if (sx < 0 || sx >= this.width) continue;
        const si = (sy * this.width + sx) * 4;
        const di = (row * w + col) * 4;
        out[di] = full[si]; out[di + 1] = full[si + 1]; out[di + 2] = full[si + 2]; out[di + 3] = full[si + 3];
      }
    }
    return out;
  }
}
export function layer(w: number, h: number, fn?: (d: Draw) => void): Layer {
  const l = new Layer(w, h);
  if (typeof fn === "function") l.draw(fn);
  return l;
}
export class Video {
  __vvVideo = true;
  src: string;
  width: number;
  height: number;
  duration: number;
  fps: number;
  _from = 0;
  _t = 0;
  constructor(src: string, opts?: any) {
    this.src = src;
    const info = (globalThis as any).__vvVideoProbe ? (globalThis as any).__vvVideoProbe(src) : [1920, 1080, 10, 30];
    this.width = Number(opts?.width ?? info[0]) || 1920;
    this.height = Number(opts?.height ?? info[1]) || 1080;
    this.duration = Number(info[2]) || 10;
    this.fps = Number(info[3]) || 30;
    this._from = Number(opts?.from ?? 0) || 0;
    this._t = this._from;
  }
  seek(t: number): this { this._t = this._from + Math.max(0, Number(t) || 0); return this; }
  at(t: number): this { return this.seek(t); }
  frame(t: number): this { return this.seek(t); }
}
export function video(src: string, opts?: any): Video { return new Video(src, opts); }

// ---- Immediate-mode Draw Recorder ----
export class Draw {
  width: number;
  height: number;
  px = 1;
  pixelWidth: number;
  pixelHeight: number;
  _cmds: any[] = [];
  _stack: any[][] = [];
  private _pathClip = false;
  _isOffscreen = false;

  constructor(width: number, height: number, px = 1) {
    this.width = width;
    this.height = height;
    this.px = px;
    this.pixelWidth = Math.round(width * px);
    this.pixelHeight = Math.round(height * px);
    this._stack = [this._cmds];
  }

  _cur(): any[] { return this._stack[this._stack.length - 1]; }

  clear(): void {
    this._cur().push({ op: "clear" });
  }

  fill(shape: Path, fill: any): void {
    if (!shape || !fill) return;
    const isObj = typeof fill === "object" && !isGradientLike(fill) && typeof fill.css !== "function";
    if (isObj && fill.alpha !== undefined && Number(fill.alpha) <= 0.002) return;
    const paint = encodePaint(isObj ? fill.color : fill);
    if (!paint) return;
    const cmd: any = { op: "fill", path: shape.toSpec(), paint };
    if (isObj) {
      if (fill.alpha !== undefined && fill.alpha < 1) cmd.alpha = fill.alpha;
      if (fill.blend) cmd.blend = fill.blend;
      if (fill.rule) cmd.rule = fill.rule;
      if (Array.isArray(fill.filter)) {
        for (const f of fill.filter) {
          if (f && typeof f.blur === "number" && f.blur > 0) cmd.blur = f.blur;
        }
      }
      const sh = encodeShadow(fill.shadow);
      if (sh) cmd.shadow = sh;
    }
    this._cur().push(cmd);
  }

  stroke(shape: Path, line: any): void {
    if (!shape || !line) return;
    if (line.alpha !== undefined && Number(line.alpha) <= 0.002) return;
    const paint = encodePaint(line.color);
    if (!paint) return;
    const cmd: any = {
      op: "stroke",
      path: shape.toSpec(),
      paint,
      lineWidth: line.width !== undefined ? Number(line.width) : 1,
    };
    if (line.alpha !== undefined && line.alpha < 1) cmd.alpha = line.alpha;
    if (line.blend) cmd.blend = line.blend;
    if (line.cap) cmd.lineCap = line.cap;
    if (line.join) cmd.lineJoin = line.join;
    if (line.miter) cmd.miter = line.miter;
    if (Array.isArray(line.dash) && line.dash.length > 0) cmd.dash = line.dash;
    if (line.dashOffset) cmd.dashOffset = line.dashOffset;
    const sh = encodeShadow(line.shadow);
    if (sh) cmd.shadow = sh;
    this._cur().push(cmd);
  }

  text(text: string, x: number, y: number, style: any): void {
    if (text === undefined || text === null || !style) return;
    if (style.alpha !== undefined && Number(style.alpha) <= 0.002) return;
    const cmd: any = {
      op: "text",
      text: String(text),
      x: Number(x) || 0,
      y: Number(y) || 0,
      font: String(style.font || "24px Inter"),
    };
    if (style.color !== undefined) cmd.paint = encodePaint(style.color);
    if (style.stroke) {
      cmd.strokePaint = encodePaint(style.stroke.color);
      cmd.strokeWidth = Number(style.stroke.width) || 1;
    }
    if (typeof style.align === "string") cmd.align = style.align;
    if (typeof style.baseline === "string") cmd.baseline = style.baseline;
    if (style.maxWidth !== undefined && Number.isFinite(Number(style.maxWidth))) cmd.maxWidth = Number(style.maxWidth);
    if (style.letterSpacing && Number.isFinite(Number(style.letterSpacing))) cmd.letterSpacing = Number(style.letterSpacing);
    if (style.alpha !== undefined && Number(style.alpha) < 1) cmd.alpha = Number(style.alpha);
    if (typeof style.blend === "string") cmd.blend = style.blend;
    const sh = encodeShadow(style.shadow);
    if (sh) cmd.shadow = sh;
    this._cur().push(cmd);
  }

  image(src: any, place?: any): void {
    if (!src) return;
    const x = Number(place?.x ?? 0);
    const y = Number(place?.y ?? 0);
    const alpha = place?.alpha !== undefined ? Number(place.alpha) : 1;
    if (alpha <= 0.002) return;
    const blend = place?.blend;
    if (isGPUTargetLike(src)) {
      this._cur().push({ op: "gpuTarget", gpuTargetId: src._id, dx: x, dy: y, dw: Number(place?.w ?? src.width ?? 0), dh: Number(place?.h ?? src.height ?? 0), alpha: alpha < 1 ? alpha : undefined, blend });
      return;
    }
    if (isScene3DLike(src)) {
      const w = Number(place?.w ?? src.width ?? this.width), h = Number(place?.h ?? src.height ?? this.height);
      this._cur().push({ op: "scene3d", scene3d: src._toSpec(w, h), dx: x, dy: y, dw: w, dh: h, alpha: alpha < 1 ? alpha : undefined, blend });
      return;
    }
    if (isVideoLike(src)) {
      this._cur().push({ op: "video", imgSrc: src.src, videoTime: Number(src._t ?? 0), dx: x, dy: y, dw: Number(place?.w ?? src.width ?? 0), dh: Number(place?.h ?? src.height ?? 0), alpha: alpha < 1 ? alpha : undefined, blend });
      return;
    }
    if (isLayerLike(src)) {
      const w = Number(place?.w ?? src.width), h = Number(place?.h ?? src.height);
      this._cur().push(encodeLayerDrawCmd(src, x, y, w, h, alpha, blend, this._isOffscreen, this._pathClip));
      return;
    }
    const imgSrc = typeof src === "string" ? src : (src.src || "");
    if (!imgSrc) return;
    const from = place?.from;
    const cmd: any = { op: "image", imgSrc, dx: x, dy: y, dw: Number(place?.w ?? src.width ?? 0), dh: Number(place?.h ?? src.height ?? 0), blend };
    if (Array.isArray(from) && from.length >= 4) {
      cmd.sx = from[0]; cmd.sy = from[1]; cmd.sw = from[2]; cmd.sh = from[3];
    }
    if (place?.smooth !== undefined) cmd.smooth = place.smooth !== false;
    if (alpha < 1) cmd.alpha = alpha;
    this._cur().push(cmd);
  }

  group<T>(o: any, body: () => T): T {
    if (o && o.alpha !== undefined && Number(o.alpha) <= 0.002) {
      return undefined as any;
    }
    const g: any = {};
    if (o) {
      if (o.x !== undefined) g.x = Number(o.x) || 0;
      if (o.y !== undefined) g.y = Number(o.y) || 0;
      if (Array.isArray(o.origin) && o.origin.length >= 2) {
        g.ox = Number(o.origin[0]) || 0;
        g.oy = Number(o.origin[1]) || 0;
        g.hasOrigin = true;
      }
      if (o.rotate !== undefined) g.rotate = Number(o.rotate) || 0;
      if (o.scale !== undefined) {
        if (typeof o.scale === "number") { g.sx = o.scale; g.sy = o.scale; }
        else if (Array.isArray(o.scale)) { g.sx = Number(o.scale[0]); g.sy = Number(o.scale[1]); }
        g.hasScale = true;
      }
      if (Array.isArray(o.matrix) && o.matrix.length >= 6) g.matrix = o.matrix.slice(0, 6);
      if (o.reset) g.reset = true;
      if (o.alpha !== undefined) { g.alpha = Number(o.alpha); g.hasAlpha = true; }
      if (o.blend) g.blend = o.blend;
      if (Array.isArray(o.filter)) { for (const f of o.filter) if (f && typeof f.blur === "number" && f.blur > 0) g.blur = f.blur; }
      if (o.clip && typeof o.clip.toSpec === "function") g.clip = o.clip.toSpec();
    }
    const children: any[] = [];
    this._cur().push({ op: "group", group: g, children });
    const previous = this._pathClip;
    this._pathClip = !!g.clip?.d;
    this._stack.push(children);
    try {
      return body();
    } finally {
      this._stack.pop();
      this._pathClip = previous;
    }
  }

  lines(batch: LineBatch, o?: any): void {
    if (!batch || batch.segs.length === 0) return;
    const first = o?.first ?? 0;
    const count = o?.count ?? (batch.segs.length - first);
    const slice = batch.segs.slice(first, first + count);
    if (slice.length === 0) return;
    const cmd: any = { op: "lines", lines: slice };
    if (o?.alpha !== undefined && o.alpha < 1) cmd.alpha = o.alpha;
    this._cur().push(cmd);
  }

  discs(batch: DiscBatch, o?: any): void {
    if (!batch || batch.items.length === 0) return;
    const first = o?.first ?? 0;
    const count = o?.count ?? (batch.items.length - first);
    const slice = batch.items.slice(first, first + count);
    if (slice.length === 0) return;
    const cmd: any = { op: "discs", discs: slice };
    if (o?.alpha !== undefined && o.alpha < 1) cmd.alpha = o.alpha;
    this._cur().push(cmd);
  }

  ribbon(points: any, widths: any, style: any): void {
    const pts: [number, number][] = [];
    if (points instanceof Float32Array) {
      for (let i = 0; i + 1 < points.length; i += 2) pts.push([points[i], points[i + 1]]);
    } else if (Array.isArray(points)) {
      for (const p of points) pts.push([p[0], p[1]]);
    }
    if (pts.length < 2) return;
    const ws: number[] = typeof widths === "number"
      ? pts.map(() => widths)
      : Array.from(widths as any, Number);
    const isObj = typeof style === "object" && !(style instanceof Gradient);
    const cmd: any = {
      op: "ribbon",
      ribbonPts: pts,
      ribbonWidths: ws,
      paint: encodePaint(isObj ? style.color : style),
      ribbonCap: isObj ? (style.cap || "round") : "round",
    };
    if (isObj && style.alpha !== undefined && style.alpha < 1) cmd.alpha = style.alpha;
    this._cur().push(cmd);
  }
}

export function canvas(w: number, h: number, px = 1): Draw { return new Draw(w, h, px); }

// ---- Text & Font Helpers ----
export function font(family: string, src?: string): string {
  if (src && (globalThis as any).__vvRegisterFont) {
    (globalThis as any).__vvRegisterFont(family, src);
  }
  return family;
}
export function registerFont(family: string, src: string): string {
  return font(family, src);
}
export function faceFor(family: string): string { return family; }
export function fontFor(a: any, b: number, c?: any): string {
  if (typeof a === "string") {
    const hasHan = /[\u2e80-\u9fff]/.test(a);
    const opts = typeof c === "object" && c ? c : {};
    const wt = Number(opts.weight) || 600;
    const fam = hasHan ? (opts.han || "LXGW WenKai") : (opts.latin || opts.family || "Inter");
    return wt + ' ' + b + 'px "' + fam + '"';
  }
  const fam = typeof c === "string" && c ? c : "Inter";
  return a + ' ' + b + 'px "' + fam + '"';
}
export function requireFace(family: string): string { return family; }
export function hanRuns(text: string): { text: string; han: boolean }[] {
  const out: { text: string; han: boolean }[] = [];
  let cur = "", curHan = false;
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i);
    const isHan = code >= 0x2e80;
    if (cur && isHan !== curHan) { out.push({ text: cur, han: curHan }); cur = ""; }
    cur += text[i]; curHan = isHan;
  }
  if (cur) out.push({ text: cur, han: curHan });
  return out;
}
export function measure(text: string, fontCss: string, letterSpacing = 0): number {
  const s = String(text || "");
  if (!s) return 0;
  const g = globalThis as any;
  if (g.__vvMeasureText) {
    const w = Number(g.__vvMeasureText(s, String(fontCss || "24px Inter"), Number(letterSpacing) || 0));
    if (w >= 0) return w;
  }
  const m = /(\d+(?:\.\d+)?)px/i.exec(String(fontCss || "24px"));
  const fs = m ? parseFloat(m[1]) : 24;
  let units = 0;
  for (let i = 0; i < s.length; i++) units += s.charCodeAt(i) >= 0x2e80 ? 1.0 : 0.56;
  return units * fs + Math.max(0, s.length - 1) * letterSpacing;
}
export function textPath(_text: string, _fontCss: string): Path { return new Path(); }
export function glyphs(text: string, fontCss: string, letterSpacing = 0) {
  const s = String(text || "");
  const out: { ch: string; i: number; x: number; w: number }[] = [];
  let x = 0;
  for (let i = 0; i < s.length; i++) {
    const ch = s[i];
    const w = measure(ch, fontCss, 0);
    out.push({ ch, i, x, w });
    x += w + letterSpacing;
  }
  return out;
}
export function scrambleText(target: string, progress: number, opts?: any): string {
  const p = clamp01(progress);
  if (p >= 1) return target;
  const chars = (opts && opts.charset) || "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!@#$%&*";
  const seed = (opts && opts.seed) || 1;
  const keep = Math.floor(target.length * p);
  let out = target.slice(0, keep);
  for (let i = keep; i < target.length; i++) {
    if (target[i] === " ") { out += " "; continue; }
    const idx = Math.floor(hash2(i + seed, Math.floor(p * 30)) * chars.length);
    out += chars[idx % chars.length];
  }
  return out;
}
