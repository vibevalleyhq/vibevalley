package motion

// dolly2DModuleTS implements the built-in virtual module "@dolly/graphics/2d",
// exposing both Dolly's retained scene2d JSX nodes and immediate-mode drawnScene().
const dolly2DModuleTS = `
export * from "vv:motion/_scene2d";
import {
  Node,
  Layout,
  Rect,
  Circle,
  Polygon,
  Grid,
  Curve,
  Line,
  Ray,
  CubicBezier,
  Path,
  Txt,
  Img,
  Canvas,
  TimelineBuilder,
  scene2d,
  svg,
  radial,
  tile,
  createRef,
  createRefArray,
  createRefMap,
  useTime,
} from "vv:motion/_scene2d";
import { pictureSize, clamp01, Vector2 } from "vv:motion";
import { Draw, measure } from "vv:motion/draw";

function _parseStopColor(st: any): string {
  if (typeof st === "string") return st;
  if (Array.isArray(st) && st.length > 0) return String(st[0]);
  if (st && typeof st.css === "function") return st.css();
  return "#cccccc";
}
export function linear(angleOrOpts: any, ...stops: any[]): any {
  if (stops.length === 0 && typeof angleOrOpts === "number") return angleOrOpts;
  const n = Math.max(1, stops.length);
  const parsed: { o: number; c: string }[] = [];
  for (let i = 0; i < stops.length; i++) {
    const st = stops[i];
    const c = _parseStopColor(st);
    let o = n > 1 ? i / (n - 1) : 0;
    if (Array.isArray(st) && st.length >= 2) {
      const raw = st[1];
      if (typeof raw === "string" && raw.endsWith("%")) o = parseFloat(raw) / 100;
      else if (typeof raw === "number") o = raw;
    }
    parsed.push({ o: Math.max(0, Math.min(1, o)), c });
  }
  const cols = parsed.map((s) => s.c).filter((c) => c && c !== "transparent");
  const mid = cols[Math.floor(cols.length / 2)] || cols[0] || "transparent";
  return {
    __vvLinear: true,
    angle: typeof angleOrOpts === "number" ? angleOrOpts : 180,
    stops: parsed,
    css() { return mid; },
    toString() { return mid; },
  };
}

export {
  Node,
  Layout,
  Rect,
  Circle,
  Polygon,
  Grid,
  Curve,
  Line,
  Ray,
  CubicBezier,
  Path,
  Txt,
  Img,
  Canvas,
  TimelineBuilder,
  svg,
  radial,
  tile,
  createRef,
  createRefArray,
  createRefMap,
};

export const Shape = Rect;
export const View2D = Rect;
export const Use = Node;

export function flush() {}
export function everyFrame(_fn: (t: number) => void) {}
export function page(root: any, _w?: number, _h?: number) { return root; }

export function backdrop(fn: (d: Draw, t: number) => void) {
  return { __dollyBackdrop: true, fn };
}

export function drawnScene(
  optsOrWidth: any,
  fnOrHeight?: any,
  maybeSeconds?: number,
  maybeFn?: (d: Draw, t: number) => void,
) {
  const [pw, ph] = pictureSize();
  let w = pw || 1920;
  let h = ph || 1080;
  let seconds = 5;
  let name = "drawn";
  let drawFn: (d: Draw, t: number) => void;
  if (typeof optsOrWidth === "object" && optsOrWidth !== null) {
    w = Number(optsOrWidth.width) || w;
    h = Number(optsOrWidth.height) || h;
    seconds = Number(optsOrWidth.seconds ?? optsOrWidth.duration ?? 5);
    name = String(optsOrWidth.name || "drawn");
    drawFn = fnOrHeight;
  } else {
    w = Number(optsOrWidth) || w;
    h = Number(fnOrHeight) || h;
    seconds = Number(maybeSeconds ?? 5);
    drawFn = maybeFn!;
  }
  const sc: any = scene2d({ name }, ({ view, timeline }) => {
    const cv: any = new Canvas({ width: w, height: h });
    cv.dollyDrawFn = () => {
      const rec = new Draw(w, h, 1);
      if (typeof drawFn === "function") drawFn(rec, useTime());
      return rec._cmds;
    };
    view.add(cv);
    timeline.wait(Math.max(0.05, seconds));
  });
  sc.width = w;
  sc.height = h;
  sc.seconds = seconds;
  return sc;
}

export function scene(optsOrSetup: any, maybeSetup?: any) {
  const opts = typeof optsOrSetup === "function" ? { name: "scene" } : (optsOrSetup || { name: "scene" });
  const setup = typeof optsOrSetup === "function" ? optsOrSetup : maybeSetup;
  const [pw, ph] = pictureSize();
  const w = Number(opts.width) || pw || 1920;
  const h = Number(opts.height) || ph || 1080;
  const sc: any = scene2d(
    { name: opts.name || "scene", meta: opts.meta, cues: opts.cues, seed: opts.seed },
    ({ view, timeline, random }) => {
      const ctx = {
        view,
        size: new Vector2(w, h),
        width: w,
        height: h,
        timeline,
        tl: timeline,
        random,
        event(name: string): number {
          return timeline.cues && name in timeline.cues ? Number(timeline.cues[name]) : 0;
        },
        backdrop(fn: (d: Draw, t: number) => void) {
          const cv: any = new Canvas({ width: w, height: h, zIndex: -100 });
          cv.dollyDrawFn = () => {
            const rec = new Draw(w, h, 1);
            if (typeof fn === "function") fn(rec, useTime());
            return rec._cmds;
          };
          view.add(cv);
          return cv;
        },
      };
      if (typeof setup === "function") setup(ctx);
      if (opts.seconds && timeline.cursor < opts.seconds) {
        timeline.at(opts.seconds);
      }
    },
  );
  sc.width = w;
  sc.height = h;
  return sc;
}

export const makeScene2D = scene;

export function readSignals<T = any>(sigs: T): any {
  if (typeof sigs === "function") return (sigs as any)();
  if (Array.isArray(sigs)) return sigs.map((item) => readSignals(item));
  if (sigs && typeof sigs === "object") {
    const proto = Object.getPrototypeOf(sigs);
    if (proto === Object.prototype || proto === null) {
      const out: Record<string, any> = {};
      for (const k of Object.keys(sigs as any)) {
        out[k] = readSignals((sigs as any)[k]);
      }
      return out;
    }
  }
  return sigs;
}

// ---- Filters ----
export function Filter(name: string, val: number) { return { name, value: val }; }
export function blur(v: number) { return { blur: v }; }
export function brightness(v: number) { return { brightness: v }; }
export function contrast(v: number) { return { contrast: v }; }
export function saturate(v: number) { return { saturate: v }; }
export function hue(v: number) { return { hueRotate: v }; }

// ---- Decorators (attach lazy signal properties when invoked manually or via desugaring) ----
export function initial(v: any) {
  return (target: any, key?: string) => {
    if (!target || !key) return;
    if (!Object.prototype.hasOwnProperty.call(target, "__vvInitVals")) {
      target.__vvInitVals = Object.assign({}, target.__vvInitVals || {});
    }
    target.__vvInitVals[key] = v;
  };
}
export function signal() {
  return (target: any, key?: string) => {
    if (!target || !key) return;
    Object.defineProperty(target, key, {
      configurable: true,
      get() {
        if (!this._tracks) this._tracks = {};
        if (!this._tracks[key] && typeof this._mkProp === "function") {
          const init = this.__vvInitVals && key in this.__vvInitVals ? this.__vvInitVals[key] : undefined;
          this._mkProp(key, init);
        }
        return this._tracks[key] ? this[key] : (() => undefined);
      },
    });
  };
}
export function vector2Signal() { return signal(); }
export function colorSignal() { return signal(); }
export function parser(_fn: any) { return (_t: any, _k?: any) => {}; }
export function oneOf(..._vals: any[]) { return (v: any) => v; }
export function numberInRange(lo: number, hi: number) { return (v: number) => Math.max(lo, Math.min(hi, v)); }

// ---- NumberTicker / Odometer helper ----
export function computeOdometerColumns(value: number, opts?: any) {
  const decimals = opts?.decimals ?? 0;
  const formatted = Number(value || 0).toFixed(decimals);
  return formatted.split("").map((ch, idx) => ({ char: ch, index: idx, digit: ch >= "0" && ch <= "9" ? Number(ch) : -1 }));
}

export function drawNumberTicker(d: Draw, optsOrVal: any, x?: number, y?: number, legacyOpts?: any): number {
  const opts = typeof optsOrVal === "object" && optsOrVal !== null
    ? optsOrVal
    : Object.assign({ value: optsOrVal, x: x ?? 0, y: y ?? 0 }, legacyOpts || {});
  const val = Number(opts.value ?? 0);
  const px = Number(opts.x ?? 0);
  const py = Number(opts.y ?? 0);
  const prefix = opts.prefix || "";
  const suffix = opts.suffix || "";
  const decimals = opts.decimals ?? 0;
  const sep = opts.thousandsSeparator ?? opts.separator ?? ",";
  const numStr = (Number.isFinite(val) ? val : 0).toFixed(decimals);
  const [intPart, decPart] = numStr.split(".");
  const withCommas = sep ? intPart.replace(/\B(?=(\d{3})+(?!\d))/g, sep) : intPart;
  const full = prefix + withCommas + (decPart !== undefined ? "." + decPart : "") + suffix;
  const fontCss = opts.font || '700 48px "Inter"';
  d.text(full, px, py, {
    font: fontCss,
    color: opts.color || "#ffffff",
    align: opts.align || "left",
    baseline: opts.baseline || "middle",
    alpha: clamp01(opts.alpha ?? 1),
  });
  return measure(full, fontCss);
}

export class NumberTicker extends Txt {
  constructor(props: any = {}) { super(props); }
}
`
