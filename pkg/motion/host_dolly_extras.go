package motion

// dollyFilmModuleTS implements "@dolly/graphics/film" (film, narration, subtitles) matching Dolly's narration.ts.
const dollyFilmModuleTS = `
import { makeProject, pictureSize, readJSON } from "@dolly/core";
import { drawnScene } from "@dolly/graphics/2d";

const EXIT = 0.45;
const shownLength = (s: string) => s.replace(/\s/g, "").length;
function pieces(line: string, max: number): string[] {
  if (!max || shownLength(line) <= max) return [line];
  const parts = line.split(/(?<=[，；：、])/);
  const out: string[] = [];
  for (const p of parts) {
    const last = out.length > 0 ? out[out.length - 1] : undefined;
    if (last !== undefined && shownLength(last + p) <= max) out[out.length - 1] = last + p;
    else out.push(p);
  }
  return out;
}
const shown = (s: string) =>
  s.replace(/[，；：。、？！]+$/u, (m) => (/[？！]/u.test(m) ? m : "")).replace(/[，；：、]/gu, "  ").trim();

export function subtitles(script: any, shot: string): string[] {
  const part = script?.shots?.[shot];
  if (!part || !Array.isArray(part.lines)) return [];
  const maxC = Number(script?.maxChars) || 999;
  const out: string[] = [];
  for (const l of part.lines) {
    for (const p of pieces(String(l), maxC)) out.push(p);
  }
  return out;
}

const held = (to: number, next: number | undefined) => (next !== undefined && next - to < 0.6 ? next : to + 0.25);
const prog = (t: number, a: number, b: number) => Math.min(1, Math.max(0, (t - a) / Math.max(1e-6, b - a)));

export function narration(script: any, voiceOrPath?: any) {
  const voice = typeof voiceOrPath === "string" ? readJSON(voiceOrPath) : (voiceOrPath || {});
  const shotsMap = script?.shots || {};
  const order = Object.keys(shotsMap);
  const voiceAt = Number(script?.voiceAt ?? 0);
  const tail = Number(script?.tail ?? 0);
  const step = Number(script?.step ?? 0.05) || 0.05;
  const cuesOf: Record<string, { text: string; from: number; to: number }[]> = {};
  const lengths: Record<string, number> = {};
  const starts: Record<string, number> = {};
  let start = 0;
  for (const name of order) {
    const vShot = voice?.[name];
    const saidLines = subtitles(script, name);
    const times = Array.isArray(vShot?.said) ? vShot.said : [];
    const list: { text: string; from: number; to: number }[] = [];
    for (let i = 0; i < saidLines.length; i++) {
      const pair = times[i];
      if (Array.isArray(pair) && pair.length >= 2) {
        list.push({ text: shown(saidLines[i]), from: voiceAt + Number(pair[0]), to: voiceAt + Number(pair[1]) });
      }
    }
    cuesOf[name] = list;
    const part = shotsMap[name] || {};
    const vSec = Number(vShot?.seconds ?? 0);
    const words = voiceAt + vSec + tail;
    const len = Math.round(Math.ceil(Math.max(words, Number(part.min ?? 0)) / step) * step * 100) / 100;
    lengths[name] = Math.max(0.1, len);
    starts[name] = start;
    start += lengths[name];
  }
  const cues = (shot: string) => cuesOf[shot] || [];
  const lengthOf = (shot: string) => lengths[shot] ?? 3;
  return {
    order,
    voiceAt,
    cues,
    lengthOf,
    durationOf: lengthOf,
    startOf: (shot: string) => starts[shot] ?? 0,
    said: (shot: string, k: number) => {
      const list = cues(shot);
      const c = list[k];
      return c ? c.from : voiceAt;
    },
    exitOf: (shot: string) => lengthOf(shot) - EXIT,
    subtitleAt: (shot: string, t: number) => {
      const all = cues(shot);
      const i = all.findIndex((q, k) => t >= q.from && t < held(q.to, all[k + 1]?.from));
      if (i < 0) return undefined;
      const c = all[i];
      const until = held(c.to, all[i + 1]?.from);
      return {
        text: c.text,
        alpha: Math.min(prog(t, c.from, c.from + 0.08), 1 - prog(t, until - 0.08, until)),
      };
    },
    srt: () => "",
    markdown: () => "",
  };
}

export function film(cfg: any) {
  const [pw, ph] = pictureSize();
  const w = Number(cfg?.width) || pw || 1920;
  const h = Number(cfg?.height) || ph || 1080;
  const shotsObj = cfg?.shots || {};
  const names = Object.keys(shotsObj);
  const nar = cfg?.narration;
  const scenes: any[] = [];
  for (const name of names) {
    const s = shotsObj[name];
    if (!s) continue;
    const dur = nar && typeof nar.lengthOf === "function"
      ? Number(nar.lengthOf(name))
      : Number(s.seconds ?? s.duration ?? 3);
    const sc = drawnScene({ name, width: w, height: h, seconds: Math.max(0.1, dur) }, (d, t) => {
      if (typeof cfg.frame === "function") {
        cfg.frame(d, t, name, s);
      } else if (typeof s.draw === "function") {
        s.draw(d, t);
      }
    });
    scenes.push(sc);
  }
  return makeProject({
    title: cfg?.title || cfg?.name || "Dolly Film",
    width: w,
    height: h,
    fps: cfg?.fps,
    scenes,
    audio: cfg?.audio,
    fonts: cfg?.fonts,
  });
}
`

// dollyHandModuleTS implements "@dolly/graphics/hand" (hand-drawn sketch/chalk/paper helpers over @dolly/graphics/draw).
const dollyHandModuleTS = `
import { Color, clamp as coreClamp, lerp as coreLerp, easeInCubic, easeOutCubic, easeInOutCubic, easeInOutSine, easeOutBack, prng, hash1, hash2, noise1D } from "@dolly/core";
import { Draw, Path, path, rect, circle, poly, measure, layer } from "@dolly/graphics/draw";

export const TAU = Math.PI * 2;
export const clamp = coreClamp;
export const lerp = coreLerp;
export const easeIn = easeInCubic;
export const easeOut = easeOutCubic;
export const easeIO = easeInOutCubic;
export { easeInOutSine, easeOutBack };

export function sm(a: number, b: number, t: number, e: (u: number) => number = easeIO): number {
  return e(clamp((t - a) / (b - a || 1e-6), 0, 1));
}
export function bump(t: number, a: number, b: number): number {
  const u = clamp((t - a) / Math.max(1e-6, b - a), 0, 1);
  return Math.sin(u * Math.PI);
}
export function seg(t: number, a: number, b: number): number {
  return clamp((t - a) / Math.max(1e-6, b - a), 0, 1);
}
export function mulberry32(seed: number) { return prng(seed); }
export function rng(seed: number) { return prng((seed * 1000003) >>> 0); }
export function hash(k: number, seed = 0): number {
  let a = (Math.imul(k | 0, 0x9e3779b1) + Math.imul((seed * 4096) | 0, 0x85ebca77)) | 0;
  a ^= a >>> 15;
  a = Math.imul(a, 0x2c1b3c6d);
  a ^= a >>> 12;
  a = Math.imul(a, 0x297a2d39);
  a ^= a >>> 15;
  return (a >>> 0) / 4294967296;
}
export function noise1(x: number, seed = 1): number {
  const i = Math.floor(x), f = x - i, u = f * f * (3 - 2 * f);
  return lerp(hash(i, seed) * 2 - 1, hash(i + 1, seed) * 2 - 1, u);
}
export function strokeSeed(s: string | number): number {
  if (typeof s === "number") return s | 0;
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619); }
  return h >>> 0;
}
export function alpha(hex: string, a: number): string { return Color.parse(hex).alpha(a).css(); }
export function mix(a: string, b: string, t: number): string { return Color.lerp(a, b, clamp(t, 0, 1), "rgb").css(); }
export function along(stops: string[], u: number): string {
  if (!stops || stops.length === 0) return "#000000";
  if (stops.length === 1) return stops[0];
  const x = clamp(u, 0, 1) * (stops.length - 1);
  const i = Math.min(stops.length - 2, Math.floor(x));
  return mix(stops[i], stops[i + 1], x - i);
}
export function shade(hex: string, amt = 0.2): string { return mix(hex, "#000000", amt); }
export function tint(hex: string, amt = 0.2): string { return mix(hex, "#ffffff", amt); }
export function wob(dOrX: any, lineOrY: any, pts?: [number, number][], amp = 1.5, seed = 1, close = false, _opts?: any): any {
  if (typeof dOrX === "number") {
    const x = dOrX, y = Number(lineOrY) || 0;
    const a = typeof pts === "number" ? (pts as any) : amp;
    const sd = typeof amp === "number" && typeof pts === "number" ? amp : seed;
    return [x + (hash2(x * 0.1 + sd, y * 0.1) - 0.5) * 2 * a, y + (hash2(y * 0.1, x * 0.1 + sd + 7) - 0.5) * 2 * a];
  }
  const d = dOrX as Draw;
  if (!d || typeof d.stroke !== "function" || !Array.isArray(pts) || pts.length < 2) return;
  const p = path();
  const s = typeof seed === "string" ? strokeSeed(seed) : (Number(seed) || 1);
  for (let i = 0; i < pts.length; i++) {
    const [x, y] = pts[i];
    const jx = (hash2(i * 1.37 + s * 0.01, x * 0.05) - 0.5) * 2 * amp;
    const jy = (hash2(y * 0.05, i * 1.91 + s * 0.01 + 7) - 0.5) * 2 * amp;
    if (i === 0) p.moveTo(x + jx, y + jy);
    else p.lineTo(x + jx, y + jy);
  }
  if (close) p.closePath();
  d.stroke(p, typeof lineOrY === "string" ? { color: lineOrY, width: 2, cap: "round", join: "round" } : lineOrY);
}

export function rectPts(x: number, y: number, w: number, h: number): [number, number][] {
  return [[x, y], [x + w, y], [x + w, y + h], [x, y + h]];
}
export function ellPts(cx: number, cy: number, rx: number, ry: number, rot = 0, n = 44): [number, number][] {
  const count = Math.max(3, Math.round(Number(n) || 44));
  const cos = Math.cos(rot || 0), sin = Math.sin(rot || 0);
  const out: [number, number][] = [];
  for (let i = 0; i < count; i++) {
    const a = (i / count) * TAU;
    const lx = Math.cos(a) * rx, ly = Math.sin(a) * ry;
    out.push([cx + lx * cos - ly * sin, cy + lx * sin + ly * cos]);
  }
  return out;
}
export function smoothPts(pts: [number, number][]): [number, number][] { return pts; }
export function polyPath(pts: [number, number][], close = true): Path { return poly(pts, close); }
export function rectPath(x: number, y: number, w: number, h: number): Path { return rect(x, y, w, h); }
export function curvePath(pts: any, close = false): Path {
  const p = path();
  if (!Array.isArray(pts) || pts.length === 0) return p;
  let started = false;
  for (let i = 0; i < pts.length; i++) {
    const pt = pts[i];
    if (!pt || pt.length < 2) continue;
    const x = Number(pt[0]) || 0, y = Number(pt[1]) || 0;
    if (!started) { p.moveTo(x, y); started = true; } else { p.lineTo(x, y); }
  }
  if (close && started) p.closePath();
  return p;
}

export function paper(d: Draw, color = "#f4efe6") { d.fill(rect(0, 0, d.width, d.height), color); }
export function grain(_d: Draw, _opts?: any) {}
export function glow(d: Draw, x: number, y: number, r: number, color: string, a = 0.25) {
  d.fill(circle(x, y, r), { color, alpha: a });
}
export function blob(cx: number, cy: number, r: number, seed = 1): Path {
  const pts: [number, number][] = [];
  for (let i = 0; i < 20; i++) {
    const ang = (i / 20) * TAU;
    const rr = r * (0.88 + 0.24 * hash2(Math.cos(ang) * 3 + seed, Math.sin(ang) * 3));
    pts.push([cx + Math.cos(ang) * rr, cy + Math.sin(ang) * rr]);
  }
  return poly(pts, true);
}
export function hatch(d: Draw, xOrShape: any, yOrBox: any, wOrOpts?: any, h?: number, opts?: any) {
  if (Array.isArray(yOrBox)) {
    const [bx, by, bw, bh] = yOrBox;
    const o = (wOrOpts && typeof wOrOpts === "object") ? wOrOpts : {};
    const sp = Math.max(3, Number(o.spacing) || 10);
    const col = String(o.color || "rgba(0,0,0,0.18)");
    const wd = Number(o.width) || 1.4;
    const al = o.opacity !== undefined ? Number(o.opacity) : (o.alpha !== undefined ? Number(o.alpha) : 0.7);
    const p = path();
    for (let off = -bh; off < bw + bh; off += sp) {
      p.moveTo(bx + off, by);
      p.lineTo(bx + off - bh * 0.6, by + bh);
    }
    if (xOrShape) {
      d.group({ clip: xOrShape }, () => { d.stroke(p, { color: col, width: wd, alpha: al }); });
    } else {
      d.stroke(p, { color: col, width: wd, alpha: al });
    }
    return;
  }
  const bx = Number(xOrShape) || 0, by = Number(yOrBox) || 0, bw = Number(wOrOpts) || 0, bh = Number(h) || 0;
  const sp = Math.max(3, Number(opts?.spacing) || 10);
  const p = path();
  for (let off = -bh; off < bw + bh; off += sp) {
    p.moveTo(bx + off, by);
    p.lineTo(bx + off - bh * 0.6, by + bh);
  }
  d.stroke(p, { color: opts?.color || "rgba(0,0,0,0.18)", width: opts?.width || 1.5 });
}
export const formHatch = hatch;
export function pigmentWash(d: Draw, shape: Path, colorOrBox: any, aOrOpts: any = 0.25) {
  if (Array.isArray(colorOrBox)) {
    const o = (aOrOpts && typeof aOrOpts === "object") ? aOrOpts : {};
    const col = String(o.color || o.fill || "#888888");
    const al = o.opacity !== undefined ? Number(o.opacity) : (o.alpha !== undefined ? Number(o.alpha) : 0.85);
    d.fill(shape, { color: col, alpha: al });
    return;
  }
  d.fill(shape, { color: String(colorOrBox || "#888888"), alpha: Number(aOrOpts ?? 0.25) });
}
export function textWidth(text: string, fontCss = "24px Inter"): number { return measure(text, fontCss); }
export function charAdvance(fontCss: string, ch: string, size?: number): number {
  const f = size ? size + "px " + (fontCss || "Inter") : (fontCss || "24px Inter");
  return measure(ch, f);
}
export function writeOn(d: Draw, text: string, x: number, y: number, progOrOpts: any, styleOrHand?: any) {
  if (typeof progOrOpts === "object" && progOrOpts !== null) {
    const p = clamp(progOrOpts.p ?? 1, 0, 1);
    const n = Math.floor(String(text).length * p);
    if (n <= 0) return;
    const baseAl = typeof progOrOpts.base === "number" ? clamp(progOrOpts.base, 0, 1) : 1;
    const al = clamp(progOrOpts.al ?? 1, 0, 1) * baseAl;
    if (al <= 0.002) return;
    const sz = Number(progOrOpts.size) || 28;
    const wt = Number(progOrOpts.weight) || 600;
    const fam = progOrOpts.family || styleOrHand?.family || "Inter";
    const col = progOrOpts.col || styleOrHand?.col || styleOrHand?.ink || "#111111";
    const drawIt = () => {
      const st: any = {
        font: wt + ' ' + sz + 'px "' + fam + '"',
        color: col,
        align: typeof progOrOpts.align === "string" ? progOrOpts.align : "left",
        baseline: typeof progOrOpts.baseline === "string" ? progOrOpts.baseline : "alphabetic",
        alpha: al,
      };
      if (progOrOpts.halo) {
        st.stroke = { color: String(progOrOpts.halo), width: sz * (Number(styleOrHand?.halo) || 0.22) };
      }
      d.text(String(text).slice(0, n), x, y, st);
    };
    if (progOrOpts.rot) d.group({ origin: [x, y], rotate: progOrOpts.rot }, drawIt);
    else drawIt();
    return;
  }
  const n = Math.floor(String(text).length * clamp(Number(progOrOpts ?? 1), 0, 1));
  if (n > 0) d.text(String(text).slice(0, n), x, y, styleOrHand || { font: '600 28px "Inter"', color: "#111" });
}
export function writeLines(d: Draw, lines: string[], x: number, y: number, lineH: number, style: any) {
  for (let i = 0; i < lines.length; i++) d.text(lines[i], x, y + i * lineH, style);
}
export function squiggleText(d: Draw, text: string, x: number, y: number, style: any) { d.text(text, x, y, style); }
export function cam(d: Draw, xOrOpts: any, yOrBody?: any, zoom = 1, rot = 0, body?: () => void) {
  if (typeof xOrOpts === "object" && xOrOpts !== null) {
    const z = xOrOpts.zoom ?? 1;
    const fn = typeof yOrBody === "function" ? yOrBody : body;
    d.group({ reset: true, x: d.width / 2, y: d.height / 2, scale: z, rotate: xOrOpts.rotate || 0 }, () => {
      d.group({ x: -(xOrOpts.x || 0), y: -(xOrOpts.y || 0) }, () => { if (typeof fn === "function") fn(); });
    });
    return;
  }
  const x = Number(xOrOpts) || 0, y = Number(yOrBody) || 0;
  const z = Number(zoom) || 1, r = Number(rot) || 0;
  d.group({ reset: true, x: d.width / 2, y: d.height / 2, scale: z }, () => {
    d.group({ rotate: r }, () => {
      d.group({ x: -x, y: -y }, () => { if (typeof body === "function") body(); });
    });
  });
}
function evalKeyed(keys: any[], t: number): number {
  if (!keys || keys.length === 0) return 0;
  const kT = (k: any) => Array.isArray(k) ? Number(k[0]) : Number(k.t);
  const kV = (k: any) => Array.isArray(k) ? Number(k[1]) : Number(k.v);
  if (t <= kT(keys[0])) return kV(keys[0]);
  for (let i = 1; i < keys.length; i++) {
    const t1 = kT(keys[i]);
    if (t <= t1) {
      const t0 = kT(keys[i - 1]);
      const u = (t - t0) / Math.max(1e-6, t1 - t0);
      return lerp(kV(keys[i - 1]), kV(keys[i]), u);
    }
  }
  return kV(keys[keys.length - 1]);
}
export function keyed(keys: any[], t?: number): any {
  if (t === undefined) return (time: number) => evalKeyed(keys, time);
  return evalKeyed(keys, t);
}
export function poseKey(t: number, fields: any) { return { t, ...fields }; }
export function poseFields(poses: any[], t: number) {
  if (!poses || poses.length === 0) return {};
  return poses[0];
}
export function sprites(_max?: any) {
  return (_look: any, _key: any, box: [number, number, number, number], render: (g: Draw) => any) => {
    const bx = Number(box[0]) || 0, by = Number(box[1]) || 0;
    const bw = Math.max(1, Math.ceil(Number(box[2]) || 1));
    const bh = Math.max(1, Math.ceil(Number(box[3]) || 1));
    const cv = layer(bw, bh);
    let G: any;
    cv.draw((g) => {
      g.group({ x: -bx, y: -by }, () => { G = render(g); });
    });
    return { cv, box, G };
  };
}
export function resetT(d?: Draw, body?: () => void) {
  if (d && typeof d.group === "function" && typeof body === "function") {
    d.group({ reset: true }, body);
  }
}

export class Hand {
  d: Draw;
  constructor(d: Draw) { this.d = d; }
  fill(p: Path, f: any) { this.d.fill(p, f); return this; }
  stroke(p: Path, l: any) { this.d.stroke(p, l); return this; }
  text(s: string, x: number, y: number, st: any) { this.d.text(s, x, y, st); return this; }
  line(x0: number, y0: number, x1: number, y1: number, l: any) {
    this.d.stroke(path().moveTo(x0, y0).lineTo(x1, y1), l);
    return this;
  }
  rect(x: number, y: number, w: number, h: number, l: any) {
    this.d.stroke(rect(x, y, w, h), l);
    return this;
  }
  circle(cx: number, cy: number, r: number, l: any) {
    this.d.stroke(circle(cx, cy, r), l);
    return this;
  }
}
`

// dollyExplainerModuleTS implements "@dolly/graphics/explainer" (whiteboard camera & diagrams over Draw).
const dollyExplainerModuleTS = `
import { Draw, path, rect, circle, roundRect } from "@dolly/graphics/draw";
import { clamp, clamp01, lerp, easeInOutCubic } from "@dolly/core";

export function createWhiteboardCamera(shotsOrW: any = 1920, viewportOrH: any = 1080) {
  if (Array.isArray(shotsOrW)) {
    const vp = typeof viewportOrH === "object" && viewportOrH ? viewportOrH : { width: 1920, height: 1080 };
    const resolved = shotsOrW.map((s: any) => {
      const reg = s.target || { x: 0, y: 0, w: vp.width, h: vp.height };
      const pad = s.padding ?? 80;
      const rawZ = Math.min((vp.width - pad * 2) / Math.max(1, reg.w), (vp.height - pad * 2) / Math.max(1, reg.h));
      const z0 = s.zoom !== undefined ? Number(s.zoom) : clamp(rawZ, 0.1, 4);
      const hold = Number(s.hold ?? 0);
      const breath = Number(s.breath ?? 0.02);
      const cx = reg.x + reg.w * 0.5, cy = reg.y + reg.h * 0.5;
      return {
        at: Number(s.at ?? 0), end: Number(s.at ?? 0) + hold, hold, breath,
        arcZoomOut: Number(s.arcZoomOut ?? 0),
        ease: typeof s.ease === "function" ? s.ease : easeInOutCubic,
        startState: { cx, cy, zoom: z0 },
        endState: { cx, cy, zoom: hold > 0 ? z0 * (1 + breath) : z0 },
      };
    });
    return {
      at(t: number) {
        if (resolved.length === 0) return { cx: vp.width / 2, cy: vp.height / 2, zoom: 1 };
        if (t <= resolved[0].at) return { ...resolved[0].startState };
        const last = resolved[resolved.length - 1];
        if (t >= last.end) return { ...last.endState };
        for (let i = 0; i < resolved.length; i++) {
          const sh = resolved[i];
          if (t >= sh.at && t <= sh.end) {
            const u = sh.hold > 0 ? clamp01((t - sh.at) / sh.hold) : 0;
            return { cx: sh.startState.cx, cy: sh.startState.cy, zoom: sh.startState.zoom * (1 + sh.breath * u) };
          }
          if (i + 1 < resolved.length) {
            const nxt = resolved[i + 1];
            if (t > sh.end && t < nxt.at) {
              const u = clamp01((t - sh.end) / Math.max(1e-6, nxt.at - sh.end));
              const e = nxt.ease(u);
              const arc = 1 - nxt.arcZoomOut * 4 * u * (1 - u);
              return {
                cx: lerp(sh.endState.cx, nxt.startState.cx, e),
                cy: lerp(sh.endState.cy, nxt.startState.cy, e),
                zoom: lerp(sh.endState.zoom, nxt.startState.zoom, e) * arc,
              };
            }
          }
        }
        return { ...last.endState };
      },
    };
  }
  return { cx: Number(shotsOrW) / 2, cy: Number(viewportOrH) / 2, zoom: 1, at: () => ({ cx: Number(shotsOrW) / 2, cy: Number(viewportOrH) / 2, zoom: 1 }) };
}
export function withWhiteboardCamera(d: Draw, state: any, viewportOrBody: any, maybeBody?: () => void) {
  const body = typeof viewportOrBody === "function" ? viewportOrBody : maybeBody;
  const vpW = typeof viewportOrBody === "object" && viewportOrBody?.width ? viewportOrBody.width : d.width;
  const vpH = typeof viewportOrBody === "object" && viewportOrBody?.height ? viewportOrBody.height : d.height;
  const z = state?.zoom ?? 1;
  const cx = state?.cx ?? state?.x ?? vpW / 2;
  const cy = state?.cy ?? state?.y ?? vpH / 2;
  d.group({ x: vpW / 2, y: vpH / 2, scale: z }, () => {
    d.group({ x: -cx, y: -cy }, () => { if (typeof body === "function") body(); });
  });
}
export function drawWhiteboardGrid(d: Draw, stateOrSpacing?: any, vpOrColor?: any, opts?: any) {
  const spacing = typeof stateOrSpacing === "number" ? stateOrSpacing : (opts?.spacing ?? 48);
  const color = typeof vpOrColor === "string" ? vpOrColor : (opts?.color ?? "rgba(0,0,0,0.06)");
  const p = path();
  for (let x = 0; x <= d.width; x += spacing) { p.moveTo(x, 0); p.lineTo(x, d.height); }
  for (let y = 0; y <= d.height; y += spacing) { p.moveTo(0, y); p.lineTo(d.width, y); }
  d.stroke(p, { color, width: 1 });
}
export function drawCalloutArrow(d: Draw, x0: number, y0: number, x1: number, y1: number, opts?: any) {
  const p = path().moveTo(x0, y0).lineTo(x1, y1);
  d.stroke(p, { color: opts?.color || "#111", width: opts?.width || 3, cap: "round" });
}
export function drawHandCircle(d: Draw, cx: number, cy: number, r: number, opts?: any) {
  d.stroke(circle(cx, cy, r), { color: opts?.color || "#e63946", width: opts?.width || 4 });
}
export function drawMarkerUnderline(d: Draw, x: number, y: number, w: number, opts?: any) {
  const prog = clamp01(opts?.progress ?? 1);
  d.stroke(path().moveTo(x, y).lineTo(x + w * prog, y), { color: opts?.color || "#f4a261", width: opts?.width || 8, cap: "round" });
}
export function drawStrikeOut(d: Draw, x: number, y: number, w: number, opts?: any) {
  const prog = clamp01(opts?.progress ?? 1);
  d.stroke(path().moveTo(x, y).lineTo(x + w * prog, y), { color: opts?.color || "#e63946", width: opts?.width || 4, cap: "round" });
}
export function drawQuadrantMatrix(d: Draw, x: number, y: number, w: number, h: number, opts?: any) {
  const col = opts?.color || "#333";
  d.stroke(path().moveTo(x, y + h / 2).lineTo(x + w, y + h / 2).moveTo(x + w / 2, y).lineTo(x + w / 2, y + h), { color: col, width: 2 });
}
export function drawWaterfallChart(d: Draw, x: number, y: number, w: number, h: number, bars: any[] = []) {
  if (!bars.length) return;
  const bw = w / bars.length;
  for (let i = 0; i < bars.length; i++) {
    const b = bars[i];
    const bh = Math.abs(Number(b?.value || 0)) * h * 0.5;
    d.fill(roundRect(x + i * bw + 6, y + h - bh, bw - 12, bh, 4), b?.color || "#2a9d8f");
  }
}
export function drawBalanceScale(d: Draw, cx: number, cy: number, w = 240, tilt = 0, opts?: any) {
  const col = opts?.color || "#222";
  d.stroke(path().moveTo(cx, cy).lineTo(cx, cy + 80), { color: col, width: 4 });
  d.group({ x: cx, y: cy, rotate: tilt }, () => {
    d.stroke(path().moveTo(-w / 2, 0).lineTo(w / 2, 0), { color: col, width: 4 });
  });
}
export function drawEquationBreakdown(d: Draw, x: number, y: number, parts: string[] = [], opts?: any) {
  d.text(parts.join(" "), x, y, { font: opts?.font || "700 36px Inter", color: opts?.color || "#111" });
}
export function drawFlywheel(d: Draw, cx: number, cy: number, r = 120, opts?: any) {
  d.stroke(circle(cx, cy, r), { color: opts?.color || "#264653", width: opts?.width || 6 });
}
`
