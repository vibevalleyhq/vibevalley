import { Draw } from "vv:motion/_painter2d";

let __s3dNextNodeId = 1;
let __s3dNextGeoId = 1;
let __s3dNextMatId = 1;
let __s3dNextTexId = 1;
const __s3dVmNonce = Math.floor(Math.random() * 1e12).toString(36) + "_";
const __s3dSentTex = new Set<string>();
const __s3dSentGeo = new Set<string>();
const __s3dSentDust = new Set<string>();
const __s3dSentInst = new Set<string>();

const __srgbToLin = (c: number) =>
  c < 0.04045 ? c * 0.0773993808 : Math.pow(c * 0.9478672986 + 0.0521327014, 2.4);

function __parseCssRGB(v: any): [number, number, number] {
  if (typeof v === "number") {
    const h = Math.floor(v);
    return [((h >> 16) & 255) / 255, ((h >> 8) & 255) / 255, (h & 255) / 255];
  }
  if (typeof v !== "string") return [1, 1, 1];
  const s = v.trim().toLowerCase();
  if (s.startsWith("#")) {
    let hex = s.slice(1);
    if (hex.length === 3 || hex.length === 4) {
      hex = hex[0] + hex[0] + hex[1] + hex[1] + hex[2] + hex[2];
    }
    const n = parseInt(hex.slice(0, 6), 16) || 0;
    return [((n >> 16) & 255) / 255, ((n >> 8) & 255) / 255, (n & 255) / 255];
  }
  const m = s.match(/^rgba?\(\s*([\d.]+)\s*[,\s]\s*([\d.]+)\s*[,\s]\s*([\d.]+)/);
  if (m) {
    return [Math.min(255, Number(m[1])) / 255, Math.min(255, Number(m[2])) / 255, Math.min(255, Number(m[3])) / 255];
  }
  if (s === "black") return [0, 0, 0];
  if (s === "white") return [1, 1, 1];
  return [1, 1, 1];
}

export class Quat {
  x: number; y: number; z: number; w: number;
  constructor(x = 0, y = 0, z = 0, w = 1) { this.x = x; this.y = y; this.z = z; this.w = w; }
  static fromEuler(r: Vec3): Quat {
    const c1 = Math.cos(r.x * 0.5), c2 = Math.cos(r.y * 0.5), c3 = Math.cos(r.z * 0.5);
    const s1 = Math.sin(r.x * 0.5), s2 = Math.sin(r.y * 0.5), s3 = Math.sin(r.z * 0.5);
    return new Quat(
      s1 * c2 * c3 + c1 * s2 * s3,
      c1 * s2 * c3 - s1 * c2 * s3,
      c1 * c2 * s3 + s1 * s2 * c3,
      c1 * c2 * c3 - s1 * s2 * s3,
    );
  }
}

function __m4Compose(p: Vec3, r: Vec3, s: Vec3): number[] {
  const q = Quat.fromEuler(r);
  const x = q.x, y = q.y, z = q.z, w = q.w;
  const x2 = x + x, y2 = y + y, z2 = z + z;
  const xx = x * x2, xy = x * y2, xz = x * z2;
  const yy = y * y2, yz = y * z2, zz = z * z2;
  const wx = w * x2, wy = w * y2, wz = w * z2;
  return [
    (1 - (yy + zz)) * s.x, (xy + wz) * s.x, (xz - wy) * s.x, 0,
    (xy - wz) * s.y, (1 - (xx + zz)) * s.y, (yz + wx) * s.y, 0,
    (xz + wy) * s.z, (yz - wx) * s.z, (1 - (xx + yy)) * s.z, 0,
    p.x, p.y, p.z, 1,
  ];
}

function __m4Mul(a: number[], b: number[]): number[] {
  const o = new Array(16);
  for (let c = 0; c < 4; c++) {
    const b0 = b[c * 4], b1 = b[c * 4 + 1], b2 = b[c * 4 + 2], b3 = b[c * 4 + 3];
    o[c * 4]     = a[0] * b0 + a[4] * b1 + a[8]  * b2 + a[12] * b3;
    o[c * 4 + 1] = a[1] * b0 + a[5] * b1 + a[9]  * b2 + a[13] * b3;
    o[c * 4 + 2] = a[2] * b0 + a[6] * b1 + a[10] * b2 + a[14] * b3;
    o[c * 4 + 3] = a[3] * b0 + a[7] * b1 + a[11] * b2 + a[15] * b3;
  }
  return o;
}

function __m4Invert(m: number[]): number[] {
  const n11 = m[0], n21 = m[1], n31 = m[2], n41 = m[3];
  const n12 = m[4], n22 = m[5], n32 = m[6], n42 = m[7];
  const n13 = m[8], n23 = m[9], n33 = m[10], n43 = m[11];
  const n14 = m[12], n24 = m[13], n34 = m[14], n44 = m[15];
  const t11 = n23 * n34 * n42 - n24 * n33 * n42 + n24 * n32 * n43 - n22 * n34 * n43 - n23 * n32 * n44 + n22 * n33 * n44;
  const t12 = n14 * n33 * n42 - n13 * n34 * n42 - n14 * n32 * n43 + n12 * n34 * n43 + n13 * n32 * n44 - n12 * n33 * n44;
  const t13 = n13 * n24 * n42 - n14 * n23 * n42 + n14 * n22 * n43 - n12 * n24 * n43 - n13 * n22 * n44 + n12 * n23 * n44;
  const t14 = n14 * n23 * n32 - n13 * n24 * n32 - n14 * n22 * n33 + n12 * n24 * n33 + n13 * n22 * n34 - n12 * n23 * n34;
  const det = n11 * t11 + n21 * t12 + n31 * t13 + n41 * t14;
  if (Math.abs(det) < 1e-18) return [1,0,0,0, 0,1,0,0, 0,0,1,0, 0,0,0,1];
  const id = 1 / det;
  return [
    t11 * id,
    (n24 * n33 * n41 - n23 * n34 * n41 - n24 * n31 * n43 + n21 * n34 * n43 + n23 * n31 * n44 - n21 * n33 * n44) * id,
    (n22 * n34 * n41 - n24 * n32 * n41 + n24 * n31 * n42 - n21 * n34 * n42 - n22 * n31 * n44 + n21 * n32 * n44) * id,
    (n23 * n32 * n41 - n22 * n33 * n41 - n23 * n31 * n42 + n21 * n33 * n42 + n22 * n31 * n43 - n21 * n32 * n43) * id,
    t12 * id,
    (n13 * n34 * n41 - n14 * n33 * n41 + n14 * n31 * n43 - n11 * n34 * n43 - n13 * n31 * n44 + n11 * n33 * n44) * id,
    (n14 * n32 * n41 - n12 * n34 * n41 - n14 * n31 * n42 + n11 * n34 * n42 + n12 * n31 * n44 - n11 * n32 * n44) * id,
    (n12 * n33 * n41 - n13 * n32 * n41 + n13 * n31 * n42 - n11 * n33 * n42 - n12 * n31 * n43 + n11 * n32 * n43) * id,
    t13 * id,
    (n14 * n23 * n41 - n13 * n24 * n41 - n14 * n21 * n43 + n11 * n24 * n43 + n13 * n21 * n44 - n11 * n23 * n44) * id,
    (n12 * n24 * n41 - n14 * n22 * n41 + n14 * n21 * n42 - n11 * n24 * n42 - n12 * n21 * n44 + n11 * n22 * n44) * id,
    (n13 * n22 * n41 - n12 * n23 * n41 - n13 * n21 * n42 + n11 * n23 * n42 + n12 * n21 * n43 - n11 * n22 * n43) * id,
    t14 * id,
    (n13 * n24 * n31 - n14 * n23 * n31 + n14 * n21 * n33 - n11 * n24 * n33 - n13 * n21 * n34 + n11 * n23 * n34) * id,
    (n14 * n22 * n31 - n12 * n24 * n31 - n14 * n21 * n32 + n11 * n24 * n32 + n12 * n21 * n34 - n11 * n22 * n34) * id,
    (n12 * n23 * n31 - n13 * n22 * n31 + n13 * n21 * n32 - n11 * n23 * n32 - n12 * n21 * n33 + n11 * n22 * n33) * id,
  ];
}

function __m4Perspective(fov: number, aspect: number, near: number, far: number): number[] {
  const top = near * Math.tan((Math.PI / 180) * 0.5 * fov);
  const height = 2 * top, width = aspect * height;
  const left = -0.5 * width, right = left + width, bottom = top - height;
  const x = (2 * near) / (right - left), y = (2 * near) / (top - bottom);
  const a = (right + left) / (right - left), b = (top + bottom) / (top - bottom);
  const c = -(far + near) / (far - near), d = (-2 * far * near) / (far - near);
  return [x, 0, 0, 0, 0, y, 0, 0, a, b, c, -1, 0, 0, d, 0];
}

export class Vec3 {
  x: number; y: number; z: number;
  constructor(x = 0, y = 0, z = 0) { this.x = x; this.y = y; this.z = z; }
  set(x: number, y: number, z: number) { this.x = x; this.y = y; this.z = z; return this; }
  setScalar(s: number) { return this.set(s, s, s); }
  copy(v: Vec3) { return this.set(v.x, v.y, v.z); }
  clone() { return new Vec3(this.x, this.y, this.z); }
  add(v: Vec3) { return this.set(this.x + v.x, this.y + v.y, this.z + v.z); }
  sub(v: Vec3) { return this.set(this.x - v.x, this.y - v.y, this.z - v.z); }
  multiplyScalar(s: number) { return this.set(this.x * s, this.y * s, this.z * s); }
  length() { return Math.sqrt(this.x * this.x + this.y * this.y + this.z * this.z); }
  distanceTo(v: Vec3) { return Math.hypot(this.x - v.x, this.y - v.y, this.z - v.z); }
  lerp(v: Vec3, t: number) {
    return this.set(this.x + (v.x - this.x) * t, this.y + (v.y - this.y) * t, this.z + (v.z - this.z) * t);
  }
  normalize() { const l = this.length() || 1; return this.multiplyScalar(1 / l); }
  applyQuaternion(q: Quat) {
    const vx = this.x, vy = this.y, vz = this.z;
    const qx = q.x, qy = q.y, qz = q.z, qw = q.w;
    const tx = 2 * (qy * vz - qz * vy), ty = 2 * (qz * vx - qx * vz), tz = 2 * (qx * vy - qy * vx);
    return this.set(
      vx + qw * tx + qy * tz - qz * ty,
      vy + qw * ty + qz * tx - qx * tz,
      vz + qw * tz + qx * ty - qy * tx,
    );
  }
  project(cam: Camera) {
    if (!cam) return this;
    const view = __m4Invert(cam._worldMatrix());
    const proj = __m4Perspective(cam.fov || 50, cam.aspect || 16 / 9, cam.near || 0.1, cam.far || 2000);
    const m = __m4Mul(proj, view);
    const x = this.x, y = this.y, z = this.z;
    const w = 1 / (m[3] * x + m[7] * y + m[11] * z + m[15] || 1);
    return this.set(
      (m[0] * x + m[4] * y + m[8] * z + m[12]) * w,
      (m[1] * x + m[5] * y + m[9] * z + m[13]) * w,
      (m[2] * x + m[6] * y + m[10] * z + m[14]) * w,
    );
  }
}

export class Color {
  r = 1; g = 1; b = 1;
  constructor(v: any = 0xffffff) { this.set(v); }
  set(v: any): this {
    if (v instanceof Color) return this.copy(v);
    const [sr, sg, sb] = __parseCssRGB(v);
    this.r = __srgbToLin(sr);
    this.g = __srgbToLin(sg);
    this.b = __srgbToLin(sb);
    return this;
  }
  copy(c: Color): this { return this.setLinear(c.r, c.g, c.b); }
  setLinear(r: number, g = r, b = r): this { this.r = r; this.g = g; this.b = b; return this; }
  clone() { return new Color().copy(this); }
  toArr(): [number, number, number] { return [this.r, this.g, this.b]; }
}
export { Color as Color3 };

export class Geometry {
  id: number;
  kind: string;
  params: [number, number, number, number];
  points?: number[];
  offset?: [number, number, number];
  constructor(kind: string, params: [number, number, number, number], points?: number[], offset?: [number, number, number]) {
    this.id = __s3dNextGeoId++;
    this.kind = kind;
    this.params = params;
    if (points) this.points = points;
    if (offset) this.offset = offset;
  }
}

export const plane = (w = 1, h = 1) => new Geometry("plane", [w, h, 0, 0]);
export const circle = (r = 1, segs = 32) => new Geometry("circle", [r, segs, 0, 0]);
export const box = (w = 1, h = 1, d = 1) => new Geometry("box", [w, h, d, 0]);
export const cylinder = (rt = 1, rb = 1, h = 1, segs = 32) => new Geometry("cylinder", [rt, rb, h, segs]);
export const sphere = (r = 1, ws = 32, hs = 16) => new Geometry("sphere", [r, ws, hs, 0]);
export const torus = (r = 1, t = 0.4, rSegs = 12, tSegs = 48) => new Geometry("torus", [r, t, rSegs, tSegs]);
export function tube(pts: readonly Vec3[], opts: any = {}) {
  const closed = typeof opts === "object" && opts ? Boolean(opts.closed) : false;
  const segs = typeof opts === "object" && opts ? Number(opts.segments ?? 64) : 64;
  const rad = typeof opts === "object" && opts ? Number(opts.radius ?? 1) : (Number(opts) || 0.05);
  const rSegs = typeof opts === "object" && opts ? Number(opts.radialSegments ?? 8) : 8;
  const flat: number[] = [];
  for (const v of pts || []) flat.push(Number(v.x) || 0, Number(v.y) || 0, Number(v.z) || 0);
  return new Geometry("tube", [closed ? 1 : 0, segs, rad, rSegs], flat);
}
export function extrude(points: readonly (readonly [number, number])[], opts: any = {}) {
  const depth = typeof opts === "object" && opts ? Number(opts.depth ?? 0.2) : (Number(opts) || 0.2);
  const bt = typeof opts === "object" && opts ? Number(opts.bevelThickness ?? 0) : 0;
  const bs = typeof opts === "object" && opts ? Number(opts.bevelSize ?? 0) : 0;
  const bSeg = bt > 0 ? Number(opts?.bevelSegments || 3) : 0;
  const off: [number, number, number] = Array.isArray(opts?.offset)
    ? [Number(opts.offset[0]) || 0, Number(opts.offset[1]) || 0, Number(opts.offset[2]) || 0]
    : [0, 0, 0];
  const flat: number[] = [];
  for (const p of points || []) flat.push(Number(p[0]) || 0, Number(p[1]) || 0);
  return new Geometry("extrude", [depth, bt, bs, bSeg], flat, off);
}


// SVG path outline sampler matching Three.js SVGLoader + Path.getPoints (outline.rs).
export function outline(d: string, divisions = 12): [number, number][] {
  if (typeof d !== "string") return [];
  const cmds = d.match(/[a-df-z][^a-df-z]*/gi) || [];
  type Curve = { res: number; pt: (t: number) => [number, number] };
  const curves: Curve[] = [];
  let cx = 0, cy = 0, px = 0, py = 0, kx = 0, ky = 0, fx = 0, fy = 0, started = false;
  const parseNums = (s: string, isArc: boolean): number[] => {
    if (!isArc) return (s.match(/[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?/gi) || []).map(Number);
    const out: number[] = [];
    let i = 0;
    const skip = () => { while (i < s.length && (s[i] === " " || s[i] === "," || s[i] === "\t" || s[i] === "\n" || s[i] === "\r")) i++; };
    const readF = () => {
      skip();
      const m = s.slice(i).match(/^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?/i);
      if (!m) return NaN;
      i += m[0].length;
      return Number(m[0]);
    };
    const readFlag = () => {
      skip();
      if (i < s.length && (s[i] === "0" || s[i] === "1")) return Number(s[i++]);
      return NaN;
    };
    while (true) {
      skip();
      if (i >= s.length) break;
      const rx = readF(), ry = readF(), rot = readF(), laf = readFlag(), sf = readFlag(), x = readF(), y = readF();
      if (Number.isNaN(y)) break;
      out.push(rx, ry, rot, laf, sf, x, y);
    }
    return out;
  };
  const line = (x0: number, y0: number, x1: number, y1: number) =>
    curves.push({ res: 1, pt: (t) => (t === 1 ? [x1, y1] : [x0 + (x1 - x0) * t, y0 + (y1 - y0) * t]) });
  const quad = (x0: number, y0: number, x1: number, y1: number, x2: number, y2: number) =>
    curves.push({ res: divisions, pt: (t) => { const k = 1 - t; return [k*k*x0 + 2*k*t*x1 + t*t*x2, k*k*y0 + 2*k*t*y1 + t*t*y2]; } });
  const cubic = (x0: number, y0: number, x1: number, y1: number, x2: number, y2: number, x3: number, y3: number) =>
    curves.push({ res: divisions, pt: (t) => { const k = 1 - t; return [k*k*k*x0 + 3*k*k*t*x1 + 3*k*t*t*x2 + t*t*t*x3, k*k*k*y0 + 3*k*k*t*y1 + 3*k*t*t*y2 + t*t*t*y3]; } });
  const arc = (x1: number, y1: number, rxIn: number, ryIn: number, phiDeg: number, laf: number, sf: number, x2: number, y2: number) => {
    let rx = Math.abs(rxIn), ry = Math.abs(ryIn);
    if (rx === 0 || ry === 0) { line(x1, y1, x2, y2); return; }
    const phi = (phiDeg * Math.PI) / 180;
    const cphi = Math.cos(phi), sphi = Math.sin(phi);
    const dx2 = (x1 - x2) * 0.5, dy2 = (y1 - y2) * 0.5;
    const x1p = cphi * dx2 + sphi * dy2, y1p = -sphi * dx2 + cphi * dy2;
    let rx2 = rx * rx, ry2 = ry * ry, x1p2 = x1p * x1p, y1p2 = y1p * y1p;
    const lam = x1p2 / rx2 + y1p2 / ry2;
    if (lam > 1) { const sc = Math.sqrt(lam); rx *= sc; ry *= sc; rx2 = rx * rx; ry2 = ry * ry; }
    const num = Math.max(0, rx2 * ry2 - rx2 * y1p2 - ry2 * x1p2);
    const den = rx2 * y1p2 + ry2 * x1p2;
    const coef = (laf === sf ? -1 : 1) * Math.sqrt(den > 0 ? num / den : 0);
    const cxp = (coef * rx * y1p) / ry, cyp = (-coef * ry * x1p) / rx;
    const acx = cphi * cxp - sphi * cyp + (x1 + x2) * 0.5;
    const acy = sphi * cxp + cphi * cyp + (y1 + y2) * 0.5;
    const ang = (ux: number, uy: number, vx: number, vy: number) => {
      const dot = ux * vx + uy * vy;
      const len = Math.hypot(ux, uy) * Math.hypot(vx, vy) || 1;
      const a = Math.acos(Math.max(-1, Math.min(1, dot / len)));
      return ux * vy - uy * vx < 0 ? -a : a;
    };
    const a1 = ang(1, 0, (x1p - cxp) / rx, (y1p - cyp) / ry);
    let da = ang((x1p - cxp) / rx, (y1p - cyp) / ry, (-x1p - cxp) / rx, (-y1p - cyp) / ry);
    if (!sf && da > 0) da -= Math.PI * 2;
    if (sf && da < 0) da += Math.PI * 2;
    curves.push({
      res: divisions * 2,
      pt: (t) => {
        const a = a1 + t * da;
        const ex = rx * Math.cos(a), ey = ry * Math.sin(a);
        return [acx + ex * cphi - ey * sphi, acy + ex * sphi + ey * cphi];
      },
    });
  };
  for (const raw of cmds) {
    const ch = raw[0], up = ch.toUpperCase(), rel = ch !== up;
    if (up === "M" && started) break;
    const nums = parseNums(raw.slice(1), up === "A");
    if (up === "M") {
      for (let j = 0; j + 1 < nums.length; j += 2) {
        px = rel ? px + nums[j] : nums[j];
        py = rel ? py + nums[j + 1] : nums[j + 1];
        kx = px; ky = py;
        if (j === 0) { cx = px; cy = py; fx = px; fy = py; }
        else { line(cx, cy, px, py); cx = px; cy = py; }
      }
      started = true;
    } else if (up === "H") {
      for (const n of nums) { px = rel ? px + n : n; kx = px; ky = py; line(cx, cy, px, py); cx = px; cy = py; }
    } else if (up === "V") {
      for (const n of nums) { py = rel ? py + n : n; kx = px; ky = py; line(cx, cy, px, py); cx = px; cy = py; }
    } else if (up === "L") {
      for (let j = 0; j + 1 < nums.length; j += 2) {
        px = rel ? px + nums[j] : nums[j]; py = rel ? py + nums[j + 1] : nums[j + 1];
        kx = px; ky = py; line(cx, cy, px, py); cx = px; cy = py;
      }
    } else if (up === "C") {
      for (let j = 0; j + 5 < nums.length; j += 6) {
        const x1 = rel ? px + nums[j] : nums[j], y1 = rel ? py + nums[j + 1] : nums[j + 1];
        const x2 = rel ? px + nums[j + 2] : nums[j + 2], y2 = rel ? py + nums[j + 3] : nums[j + 3];
        const x3 = rel ? px + nums[j + 4] : nums[j + 4], y3 = rel ? py + nums[j + 5] : nums[j + 5];
        cubic(cx, cy, x1, y1, x2, y2, x3, y3);
        kx = x2; ky = y2; px = x3; py = y3; cx = px; cy = py;
      }
    } else if (up === "S") {
      for (let j = 0; j + 3 < nums.length; j += 4) {
        const x1 = 2 * px - kx, y1 = 2 * py - ky;
        const x2 = rel ? px + nums[j] : nums[j], y2 = rel ? py + nums[j + 1] : nums[j + 1];
        const x3 = rel ? px + nums[j + 2] : nums[j + 2], y3 = rel ? py + nums[j + 3] : nums[j + 3];
        cubic(cx, cy, x1, y1, x2, y2, x3, y3);
        kx = x2; ky = y2; px = x3; py = y3; cx = px; cy = py;
      }
    } else if (up === "Q") {
      for (let j = 0; j + 3 < nums.length; j += 4) {
        const x1 = rel ? px + nums[j] : nums[j], y1 = rel ? py + nums[j + 1] : nums[j + 1];
        const x2 = rel ? px + nums[j + 2] : nums[j + 2], y2 = rel ? py + nums[j + 3] : nums[j + 3];
        quad(cx, cy, x1, y1, x2, y2);
        kx = x1; ky = y1; px = x2; py = y2; cx = px; cy = py;
      }
    } else if (up === "T") {
      for (let j = 0; j + 1 < nums.length; j += 2) {
        const x1 = 2 * px - kx, y1 = 2 * py - ky;
        const x2 = rel ? px + nums[j] : nums[j], y2 = rel ? py + nums[j + 1] : nums[j + 1];
        quad(cx, cy, x1, y1, x2, y2);
        kx = x1; ky = y1; px = x2; py = y2; cx = px; cy = py;
      }
    } else if (up === "A") {
      for (let j = 0; j + 6 < nums.length; j += 7) {
        const x2 = rel ? px + nums[j + 5] : nums[j + 5], y2 = rel ? py + nums[j + 6] : nums[j + 6];
        arc(cx, cy, nums[j], nums[j + 1], nums[j + 2], nums[j + 3], nums[j + 4], x2, y2);
        px = x2; py = y2; kx = px; ky = py; cx = px; cy = py;
      }
    } else if (up === "Z") {
      if (cx !== fx || cy !== fy) line(cx, cy, fx, fy);
      cx = fx; cy = fy; px = fx; py = fy; kx = fx; ky = fy;
    }
  }
  const out: [number, number][] = [];
  for (const c of curves) {
    for (let k = 0; k <= c.res; k++) {
      const p = c.pt(k / c.res);
      const last = out[out.length - 1];
      if (last && last[0] === p[0] && last[1] === p[1]) continue;
      out.push(p);
    }
  }
  return out;
}


export class Texture {
  id: number;
  key: string;
  kind: "layer" | "image" | "rgba64";
  w = 0;
  h = 0;
  cmds?: any[];
  imgSrc?: string;
  rgba64?: string;
  constructor(src: any) {
    this.id = __s3dNextTexId++;
    this.key = __s3dVmNonce + this.id;
    if (src && Array.isArray(src.cmds)) {
      const origW = Math.max(1, Math.round(Number(src.width) || 64));
      const origH = Math.max(1, Math.round(Number(src.height) || 64));
      const rasterB64 = (globalThis as any).__vvRasterLayerBase64;
      if (typeof rasterB64 === "function" && src.cmds.length > 0) {
        const maxE = Math.max(origW, origH);
        const cap = this.id <= 8 ? 384 : 192;
        let tw = origW, th = origH;
        let cmdsToRaster = src.cmds;
        if (maxE > cap) {
          const s = cap / maxE;
          tw = Math.max(1, Math.round(origW * s));
          th = Math.max(1, Math.round(origH * s));
          cmdsToRaster = [{ op: "group", group: { sx: s, sy: s, hasScale: true }, children: src.cmds }];
        }
        const b64 = rasterB64(tw, th, JSON.stringify(cmdsToRaster));
        if (typeof b64 === "string" && b64.length > 0) {
          this.kind = "rgba64";
          this.w = tw;
          this.h = th;
          this.rgba64 = b64;
          return;
        }
      }
      this.kind = "layer";
      this.w = origW;
      this.h = origH;
      this.cmds = src.cmds.slice();
    } else if (src && typeof src.src === "string") {
      this.kind = "image";
      this.imgSrc = src.src;
    } else {
      this.kind = "layer";
      this.w = 1;
      this.h = 1;
      this.cmds = [];
    }
  }
}
export const texture = (src: any) => new Texture(src);

export class Material {
  id = __s3dNextMatId++;
  kind = "basic";
  color = new Color(0xffffff);
  opacity = 1;
  transparent = false;
  side = "front";
  blending = "normal";
  depthWrite = true;
  depthTest = true;
  alphaTest = 0;
  map: Texture | null = null;
  normalMap: Texture | null = null;
  roughnessMap: Texture | null = null;
  metalnessMap: Texture | null = null;
  emissiveMap: Texture | null = null;
  emissive = new Color(0x000000);
  emissiveIntensity = 1;
  shadowCatcher = false;
  roughness = 1;
  metalness = 0;
  clearcoat = 0;
  clearcoatRoughness = 0;
  sheen = 0;
  sheenColor = new Color(0x000000);
  sheenRoughness = 1;
  anisotropy = 0;
  constructor(o: any = {}) { this._assign(o); }
  _assign(o: any) {
    if (!o) return;
    if (o.color !== undefined) this.color.set(o.color);
    if (o.opacity !== undefined) this.opacity = o.opacity;
    if (o.transparent !== undefined) this.transparent = o.transparent;
    if (o.side !== undefined) this.side = o.side;
    if (o.blending !== undefined) this.blending = o.blending;
    if (o.depthWrite !== undefined) this.depthWrite = o.depthWrite;
    if (o.depthTest !== undefined) this.depthTest = o.depthTest;
    if (o.alphaTest !== undefined) this.alphaTest = o.alphaTest;
    if (o.map !== undefined) this.map = o.map;
    if (o.normalMap !== undefined) this.normalMap = o.normalMap;
    if (o.roughnessMap !== undefined) this.roughnessMap = o.roughnessMap;
    if (o.metalnessMap !== undefined) this.metalnessMap = o.metalnessMap;
    if (o.emissiveMap !== undefined) this.emissiveMap = o.emissiveMap;
    if (o.emissive !== undefined) this.emissive.set(o.emissive);
    if (o.emissiveIntensity !== undefined) this.emissiveIntensity = o.emissiveIntensity;
    if (o.shadowCatcher !== undefined) this.shadowCatcher = o.shadowCatcher;
    if (o.roughness !== undefined) this.roughness = o.roughness;
    if (o.metalness !== undefined) this.metalness = o.metalness;
    if (o.clearcoat !== undefined) this.clearcoat = o.clearcoat;
    if (o.clearcoatRoughness !== undefined) this.clearcoatRoughness = o.clearcoatRoughness;
    if (o.sheen !== undefined) this.sheen = o.sheen;
    if (o.sheenColor !== undefined) this.sheenColor.set(o.sheenColor);
    if (o.sheenRoughness !== undefined) this.sheenRoughness = o.sheenRoughness;
    if (o.anisotropy !== undefined) this.anisotropy = o.anisotropy;
  }
  clone(): any {
    const Cls = this.constructor as any;
    const m = new Cls();
    for (const k of Object.keys(this)) {
      if (k === "id" || k === "kind") continue;
      const v = (this as any)[k];
      if (v instanceof Color) (m as any)[k].copy(v);
      else (m as any)[k] = v;
    }
    return m;
  }
}
export class PhysicalMaterial extends Material {
  constructor(o: any = {}) { super(o); this.kind = "physical"; }
}
export class BasicMaterial extends Material {
  constructor(o: any = {}) { super(o); this.kind = "basic"; }
}
export class SpriteMaterial extends BasicMaterial {
  constructor(o: any = {}) { super({ transparent: true, ...o }); this.kind = "sprite"; }
}
export class ShadowMaterial extends Material {
  constructor(o: any = {}) { super({ color: 0x000000, transparent: true, depthWrite: false, ...o }); this.kind = "shadow"; this.shadowCatcher = true; }
}
export const physical = (o?: any) => new PhysicalMaterial(o);
export const basic = (o?: any) => new BasicMaterial(o);
export const spriteMaterial = (o?: any) => new SpriteMaterial(o);
export const shadowMaterial = (o?: any) => new ShadowMaterial(o);

export class Node3D {
  id = __s3dNextNodeId++;
  position = new Vec3();
  rotation = new Vec3();
  scale = new Vec3(1, 1, 1);
  visible = true;
  renderOrder = 0;
  castShadow = false;
  receiveShadow = false;
  parent: Node3D | null = null;
  children: Node3D[] = [];
  userData: Record<string, any> = {};
  add(...nodes: Node3D[]) {
    for (const n of nodes) {
      if (!n) continue;
      if (n.parent) n.parent.remove(n);
      n.parent = this;
      this.children.push(n);
    }
    return this;
  }
  remove(...nodes: Node3D[]) {
    for (const n of nodes) {
      const i = this.children.indexOf(n);
      if (i >= 0) { this.children.splice(i, 1); n.parent = null; }
    }
    return this;
  }
  traverse(fn: (n: Node3D) => void) { fn(this); for (const c of this.children) c.traverse(fn); }
  get quaternion() { return Quat.fromEuler(this.rotation); }
  _worldMatrix(): number[] {
    const local = __m4Compose(this.position, this.rotation, this.scale);
    return this.parent ? __m4Mul(this.parent._worldMatrix(), local) : local;
  }
  worldPosition(out = new Vec3()): Vec3 {
    const m = this._worldMatrix();
    return out.set(m[12], m[13], m[14]);
  }
  protected _copyNode(): Node3D { return new Node3D(); }
  clone(deep = true): any {
    const n = this._copyNode();
    n.position.copy(this.position);
    n.rotation.copy(this.rotation);
    n.scale.copy(this.scale);
    n.visible = this.visible;
    n.renderOrder = this.renderOrder;
    n.castShadow = this.castShadow;
    n.receiveShadow = this.receiveShadow;
    Object.assign(n.userData, this.userData);
    if (deep) for (const c of this.children) n.add(c.clone(true));
    return n;
  }
}

export class Group extends Node3D { protected override _copyNode() { return new Group(); } }

export class Mesh extends Node3D {
  geometry: any; material: any;
  constructor(geo?: any, mat?: any) { super(); this.geometry = geo; this.material = mat; }
  protected override _copyNode() { return new Mesh(this.geometry, this.material); }
}

export class InstancedMesh extends Node3D {
  geometry: any; material: any; count: number;
  matrices: Float32Array;
  colors: Float32Array | null;
  needsUpdate = true;
  _ver = 1;
  constructor(geo: any, mat: any, opts: any = {}) {
    super();
    this.geometry = geo; this.material = mat;
    const count = Number(opts.count) || 0;
    this.count = count;
    if (opts.matrices) {
      this.matrices = opts.matrices;
    } else {
      this.matrices = new Float32Array(count * 16);
      for (let i = 0; i < count; i++) {
        const b = i * 16;
        this.matrices[b] = 1; this.matrices[b + 5] = 1; this.matrices[b + 10] = 1; this.matrices[b + 15] = 1;
      }
    }
    this.colors = opts.colors ?? null;
    if (opts.castShadow !== undefined) this.castShadow = opts.castShadow;
    if (opts.receiveShadow !== undefined) this.receiveShadow = opts.receiveShadow;
  }
  setMatrixAt(index: number, mat: ArrayLike<number>) {
    const b = index * 16;
    for (let k = 0; k < 16; k++) this.matrices[b + k] = mat[k];
    this.needsUpdate = true;
    return this;
  }
  setColorAt(index: number, r: number, g: number, b: number, a = 1) {
    if (!this.colors) { this.colors = new Float32Array(this.count * 4); this.colors.fill(1); }
    const base = index * 4;
    this.colors[base] = r; this.colors[base + 1] = g; this.colors[base + 2] = b; this.colors[base + 3] = a;
    this.needsUpdate = true;
    return this;
  }
  protected override _copyNode() {
    return new InstancedMesh(this.geometry, this.material, {
      count: this.count, matrices: new Float32Array(this.matrices),
      colors: this.colors ? new Float32Array(this.colors) : undefined,
      castShadow: this.castShadow, receiveShadow: this.receiveShadow,
    });
  }
}
export const instancedMesh = (geo: any, mat: any, opts: any) => new InstancedMesh(geo, mat, opts);

export class Sprite extends Node3D {
  material: any;
  constructor(mat?: any) { super(); this.material = mat; }
  protected override _copyNode() { return new Sprite(this.material); }
}

export class Camera extends Node3D {
  fov: number; near: number; far: number; aspect = 16 / 9;
  constructor(fov = 50, near = 0.1, far = 2000) { super(); this.fov = fov; this.near = near; this.far = far; }
  lookAt(x: any, y?: number, z?: number) {
    const tx = typeof x === "object" ? Number(x.x) || 0 : Number(x) || 0;
    const ty = typeof x === "object" ? Number(x.y) || 0 : Number(y) || 0;
    const tz = typeof x === "object" ? Number(x.z) || 0 : Number(z) || 0;
    const w = this._worldMatrix();
    let zx = w[12] - tx, zy = w[13] - ty, zz = w[14] - tz;
    let zl = Math.hypot(zx, zy, zz);
    if (zl === 0) { zz = 1; zl = 1; }
    zx /= zl; zy /= zl; zz /= zl;
    let xx = zz, xy = 0, xz = -zx;
    let xl = Math.hypot(xx, xy, xz);
    if (xl === 0) {
      zz += 0.0001;
      zl = Math.hypot(zx, zy, zz);
      zx /= zl; zy /= zl; zz /= zl;
      xx = zz; xy = 0; xz = -zx;
      xl = Math.hypot(xx, xy, xz) || 1;
    }
    xx /= xl; xy /= xl; xz /= xl;
    const yx = zy * xz - zz * xy, yy = zz * xx - zx * xz, yz = zx * xy - zy * xx;
    const m13 = zx;
    const ry = Math.asin(Math.max(-1, Math.min(1, m13)));
    if (Math.abs(m13) < 0.9999999) {
      this.rotation.set(Math.atan2(-zy, zz), ry, Math.atan2(-yx, xx));
    } else {
      this.rotation.set(Math.atan2(yz, yy), ry, 0);
    }
  }
  protected override _copyNode() { return new Camera(this.fov, this.near, this.far); }
}

export class HemisphereLight extends Node3D {
  color: Color; groundColor: Color; ground: Color; intensity: number;
  constructor(sky: any = 0xffffff, ground: any = 0xffffff, intensity = 1) {
    super();
    this.color = new Color(typeof sky === "object" && !(sky instanceof Color) ? (sky.sky ?? sky.color) : sky);
    this.groundColor = new Color(typeof sky === "object" && !(sky instanceof Color) ? (sky.ground ?? 0xffffff) : ground);
    this.ground = this.groundColor;
    this.intensity = typeof sky === "object" && !(sky instanceof Color) ? (sky.intensity ?? 1) : intensity;
    this.position.set(0, 1, 0);
  }
}
export class DirectionalLight extends Node3D {
  color: Color; intensity: number;
  shadowExtent = 10; shadowNear = 0.5; shadowFar = 50; shadowBias = 0.0015; shadowRadius = 2;
  constructor(c: any = 0xffffff, intensity = 1) {
    super();
    this.color = new Color(typeof c === "object" && !(c instanceof Color) ? c.color : c);
    this.intensity = typeof c === "object" && !(c instanceof Color) ? (c.intensity ?? 1) : intensity;
    this.position.set(0, 1, 0);
  }
}
export class PointLight extends Node3D {
  color: Color; intensity: number; distance: number; decay: number;
  constructor(c: any = 0xffffff, intensity = 1, distance = 0, decay = 2) {
    super();
    this.color = new Color(typeof c === "object" && !(c instanceof Color) ? c.color : c);
    this.intensity = typeof c === "object" && !(c instanceof Color) ? (c.intensity ?? 1) : intensity;
    this.distance = typeof c === "object" && !(c instanceof Color) ? (c.distance ?? 0) : distance;
    this.decay = typeof c === "object" && !(c instanceof Color) ? (c.decay ?? 2) : decay;
  }
}

export class Sky extends Node3D {
  top = new Color("#0d0c08");
  middle = new Color("#1a1710");
  bottom = new Color("#16150f");
  glowDirection = new Vec3(0, 0.15, -1).normalize();
  glowColor = new Color("#3a2c10");
  glow = 0.8;
  stars = 0;
}

export class Dust extends Node3D {
  color = new Color("#ffd98a");
  alpha = 0;
  pixelRatio = 1;
  positions: number[];
  seeds: number[];
  constructor(positions: ArrayLike<number> = [], seeds: ArrayLike<number> = []) {
    super();
    this.positions = Array.from(positions || []);
    this.seeds = Array.from(seeds || []);
    this.renderOrder = 9;
  }
}

const __ENV_PRESETS: Record<string, number> = { room: 0, studio: 1, obsidian: 2, sunset: 3 };

export class Scene3D extends Node3D {
  __vvScene3D = true;
  width: number;
  height: number;
  camera = new Camera();
  environment: any = null;
  environmentIntensity = 1;
  toneMapping: "neutral" | "none" = "neutral";
  exposure = 1;
  transparent = false;
  bloom = { strength: 0, radius: 0, threshold: 0 };
  grade = {
    aberration: 0, vignette: 0, grain: 0, fade: 0,
    fadeColor: [0.086, 0.082, 0.059] as [number, number, number],
    tint: [1, 1, 1] as [number, number, number],
  };
  time = 0;
  constructor(wOrOpts: any = 1920, h = 1080) {
    super();
    if (typeof wOrOpts === "object" && wOrOpts) {
      this.width = Number(wOrOpts.width) || 1920;
      this.height = Number(wOrOpts.height) || 1080;
      if (wOrOpts.transparent !== undefined) this.transparent = Boolean(wOrOpts.transparent);
      if (wOrOpts.environment !== undefined) this.environment = wOrOpts.environment;
    } else {
      this.width = Number(wOrOpts) || 1920;
      this.height = Number(h) || 1080;
    }
    this.camera.aspect = this.width / this.height;
  }
  get pixelWidth() { return this.width; }
  get pixelHeight() { return this.height; }
  _toSpec(w = this.width, h = this.height) {
    const lights: any[] = [];
    const draws: any[] = [];
    const texById = new Map<number, any>();
    const addTex = (t: Texture | null | undefined): number => {
      if (!t || !t.id) return 0;
      if (!texById.has(t.id)) {
        if (t.kind === "rgba64" && __s3dSentTex.has(t.key)) {
          texById.set(t.id, { id: t.id, key: t.key, kind: "cached" });
        } else {
          if (t.kind === "rgba64") __s3dSentTex.add(t.key);
          texById.set(t.id, { id: t.id, key: t.key, kind: t.kind, w: t.w, h: t.h, cmds: t.cmds, imgSrc: t.imgSrc, rgba64: t.rgba64 });
          if (t.kind === "rgba64") t.rgba64 = undefined;
        }
      }
      return t.id;
    };
    const packMat = (m: Material | null | undefined) => {
      const mm = m || new BasicMaterial();
      return {
        id: mm.id, kind: mm.kind,
        colorRGB: mm.color.toArr(),
        opacity: mm.opacity, transparent: mm.transparent,
        side: mm.side, blending: mm.blending,
        depthWrite: mm.depthWrite, depthTest: mm.depthTest, alphaTest: mm.alphaTest,
        mapId: addTex(mm.map), normalMapId: addTex(mm.normalMap),
        roughnessMapId: addTex(mm.roughnessMap), metalnessMapId: addTex(mm.metalnessMap),
        emissiveMapId: addTex(mm.emissiveMap),
        emissiveRGB: mm.emissive.toArr(), emissiveIntensity: mm.emissiveIntensity,
        shadowCatcher: mm.shadowCatcher,
        roughness: mm.roughness, metalness: mm.metalness,
        clearcoat: mm.clearcoat, clearcoatRoughness: mm.clearcoatRoughness,
        sheen: mm.sheen, sheenRGB: mm.sheenColor.toArr(), sheenRoughness: mm.sheenRoughness,
        anisotropy: mm.anisotropy,
      };
    };
    const walk = (n: Node3D, parentM: number[]) => {
      if (!n || !n.visible) return;
      const world = __m4Mul(parentM, __m4Compose(n.position, n.rotation, n.scale));
      if (n instanceof HemisphereLight) {
        lights.push({ kind: "hemisphere", pos: [world[12], world[13], world[14]], colorRGB: n.color.toArr(), groundRGB: n.groundColor.toArr(), intensity: n.intensity });
      } else if (n instanceof DirectionalLight) {
        lights.push({
          kind: "directional", pos: [world[12], world[13], world[14]], colorRGB: n.color.toArr(), intensity: n.intensity,
          castShadow: n.castShadow, shadowExtent: n.shadowExtent, shadowNear: n.shadowNear, shadowFar: n.shadowFar,
          shadowBias: n.shadowBias, shadowRadius: n.shadowRadius,
        });
      } else if (n instanceof PointLight) {
        lights.push({ kind: "point", pos: [world[12], world[13], world[14]], colorRGB: n.color.toArr(), intensity: n.intensity, distance: n.distance, decay: n.decay });
      } else if (n instanceof Sky) {
        draws.push({
          id: n.id, kind: "sky", renderOrder: n.renderOrder, world,
          sky: {
            topRGB: n.top.toArr(), midRGB: n.middle.toArr(), botRGB: n.bottom.toArr(),
            glowDir: [n.glowDirection.x, n.glowDirection.y, n.glowDirection.z],
            glowRGB: n.glowColor.toArr(), glow: n.glow, stars: n.stars,
          },
        });
      } else if (n instanceof Dust) {
        const dKey = __s3dVmNonce + "d" + n.id;
        const sentD = __s3dSentDust.has(dKey);
        if (!sentD) __s3dSentDust.add(dKey);
        draws.push({
          id: n.id, kind: "dust", renderOrder: n.renderOrder, world,
          dust: sentD
            ? { key: dKey, colorRGB: n.color.toArr(), alpha: n.alpha, pixelRatio: n.pixelRatio }
            : { key: dKey, colorRGB: n.color.toArr(), alpha: n.alpha, pixelRatio: n.pixelRatio, positions: n.positions, seeds: n.seeds },
        });
      } else if (n instanceof Sprite) {
        draws.push({ id: n.id, kind: "sprite", renderOrder: n.renderOrder, world, mat: packMat(n.material) });
      } else if (n instanceof InstancedMesh && n.geometry) {
        const g = n.geometry;
        const gKey = __s3dVmNonce + "g" + g.id;
        const sentG = __s3dSentGeo.has(gKey);
        if (!sentG) __s3dSentGeo.add(gKey);
        if (n.needsUpdate) {
          n._ver++;
          n.needsUpdate = false;
        }
        const iKey = __s3dVmNonce + "i" + n.id + ":" + n._ver;
        const sentI = __s3dSentInst.has(iKey);
        if (!sentI) __s3dSentInst.add(iKey);
        draws.push({
          id: n.id, kind: "mesh", renderOrder: n.renderOrder, world,
          castShadow: n.castShadow, receiveShadow: n.receiveShadow,
          geo: sentG
            ? { id: g.id, key: gKey, kind: g.kind, params: g.params, offset: g.offset }
            : { id: g.id, key: gKey, kind: g.kind, params: g.params, points: g.points, offset: g.offset },
          mat: packMat(n.material),
          instances: sentI
            ? { key: iKey, count: n.count }
            : { key: iKey, count: n.count, matrices: Array.from(n.matrices), colors: n.colors ? Array.from(n.colors) : undefined },
        });
      } else if (n instanceof Mesh && n.geometry) {
        const g = n.geometry;
        const gKey = __s3dVmNonce + "g" + g.id;
        const sentG = __s3dSentGeo.has(gKey);
        if (!sentG) __s3dSentGeo.add(gKey);
        draws.push({
          id: n.id, kind: "mesh", renderOrder: n.renderOrder, world,
          castShadow: n.castShadow, receiveShadow: n.receiveShadow,
          geo: sentG
            ? { id: g.id, key: gKey, kind: g.kind, params: g.params, offset: g.offset }
            : { id: g.id, key: gKey, kind: g.kind, params: g.params, points: g.points, offset: g.offset },
          mat: packMat(n.material),
        });
      }
      for (const ch of n.children) walk(ch, world);
    };
    const ident = [1,0,0,0, 0,1,0,0, 0,0,1,0, 0,0,0,1];
    for (const ch of this.children) walk(ch, ident);

    let hasEnv = false, envPreset = 0, envBlur = 0.04;
    if (this.environment !== null && this.environment !== undefined) {
      hasEnv = true;
      if (typeof this.environment === "string") {
        envPreset = __ENV_PRESETS[this.environment] ?? 0;
      } else if (typeof this.environment === "object") {
        envPreset = __ENV_PRESETS[this.environment.preset ?? "room"] ?? 0;
        envBlur = Number(this.environment.blur ?? 0.04);
      }
    }
    const camWorld = this.camera._worldMatrix();
    return {
      w, h,
      camWorld, hasCamWorld: true,
      camPos: [camWorld[12], camWorld[13], camWorld[14]],
      camFov: this.camera.fov || 50, camNear: this.camera.near || 0.1, camFar: this.camera.far || 2000,
      hasEnv, envPreset, envBlur, envIntensity: this.environmentIntensity,
      neutralTone: this.toneMapping !== "none", exposure: this.exposure,
      transparent: this.transparent, time: this.time,
      bloom: { strength: this.bloom.strength, radius: this.bloom.radius, threshold: this.bloom.threshold },
      grade: {
        aberration: this.grade.aberration, vignette: this.grade.vignette,
        grain: this.grade.grain, fade: this.grade.fade,
        fadeColor: this.grade.fadeColor, tint: this.grade.tint,
      },
      lights, textures: Array.from(texById.values()), draws,
    };
  }
  render(d?: Draw) {
    if (d && typeof d.image === "function") d.image(this, { x: 0, y: 0, w: d.width, h: d.height });
    return this;
  }
}
