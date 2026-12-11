package motion

// dollyDrawFXTS provides paper, cel/marks, shader, and grainGradient helpers appended to "@dolly/graphics/draw".
const dollyDrawFXTS = `
// ---- Paper, Cel & Marks ----
const _PAPER_FIT: Record<string, number> = { none: 0, contain: 1, cover: 2 };
const _PAPER_SIZING = { fit: "contain", zoom: 0.9, rotation: 0, offsetX: 0, offsetY: 0, originX: 0.5, originY: 0.5 };
export const paperPresets: Record<string, any> = {
  default: { ..._PAPER_SIZING, colorBack: "#d3d2ab", colorPaper: "#ffffff", colorShadow: "#cccccc", blending: 1, distortion: 0.75, clip: false, angle: 300, seed: 4, roughness: 0.4, roughnessSize: 0.5, roughnessRows: 0, fiber: 0.4, fiberSize: 0.5, folds: 0.5, foldSizeX: 1, foldSizeY: 1, foldOffsetX: 0, foldOffsetY: 0, wrinkles: 1, wrinkleSize: 0.65, crumples: 0, crumpleCount: 6, drops: 0.4 },
  spread: { ..._PAPER_SIZING, colorBack: "#ffffff00", colorPaper: "#ffffffb5", colorShadow: "#b3b3b3", blending: 1, distortion: -0.3, clip: true, angle: 236, seed: 613, roughness: 0.15, roughnessSize: 0.25, roughnessRows: 0, fiber: 0.5, fiberSize: 0.5, folds: 1, foldSizeX: 0.4, foldSizeY: 0.89, foldOffsetX: 0, foldOffsetY: 0, wrinkles: 0, wrinkleSize: 0.65, crumples: 0, crumpleCount: 9, drops: 0 },
  creased: { ..._PAPER_SIZING, colorBack: "#d3d2ab", colorPaper: "#ffffff", colorShadow: "#b3b3b3", blending: 1, distortion: -0.5, clip: false, angle: 60, seed: 49, roughness: 0.4, roughnessSize: 0.25, roughnessRows: 0, fiber: 0.4, fiberSize: 0.5, folds: 0, foldSizeX: 0.6, foldSizeY: 0.89, foldOffsetX: 0.59, foldOffsetY: 1, wrinkles: 0, wrinkleSize: 0.65, crumples: 1, crumpleCount: 4, drops: 0 },
  flat: { ..._PAPER_SIZING, colorBack: "#d4cdab", colorPaper: "#ffffffa8", colorShadow: "#b3b3b3", blending: 1, distortion: 0, clip: false, angle: 0, seed: 455, roughness: 1, roughnessSize: 0.5, roughnessRows: 0.6, fiber: 0.7, fiberSize: 1, folds: 0, foldSizeX: 0, foldSizeY: 0.44, foldOffsetX: 0, foldOffsetY: 0, wrinkles: 0, wrinkleSize: 0, crumples: 0, crumpleCount: 6, drops: 0.2 },
};
const _PAPER_FIELDS = [
  { name: "colorBack", type: "vec4" }, { name: "colorPaper", type: "vec4" }, { name: "colorShadow", type: "vec4" },
  { name: "blending", type: "float" }, { name: "distortion", type: "float" }, { name: "clip", type: "float" },
  { name: "angle", type: "float" }, { name: "seed", type: "float" },
  { name: "roughness", type: "float" }, { name: "roughnessSize", type: "float" }, { name: "roughnessRows", type: "float" },
  { name: "fiber", type: "float" }, { name: "fiberSize", type: "float" },
  { name: "folds", type: "float" }, { name: "foldSizeX", type: "float" }, { name: "foldSizeY", type: "float" },
  { name: "foldOffsetX", type: "float" }, { name: "foldOffsetY", type: "float" },
  { name: "wrinkles", type: "float" }, { name: "wrinkleSize", type: "float" },
  { name: "crumples", type: "float" }, { name: "crumpleCount", type: "float" }, { name: "drops", type: "float" },
  { name: "zoom", type: "float" }, { name: "rotation", type: "float" },
  { name: "offsetX", type: "float" }, { name: "offsetY", type: "float" },
  { name: "originX", type: "float" }, { name: "originY", type: "float" },
  { name: "fit", type: "float" }, { name: "isImage", type: "float" },
];
function _cssToVec4(s: any): number[] {
  const c = Color.parse(String(s || "#000000"));
  return [c.r / 255, c.g / 255, c.b / 255, c.a];
}
let _paperPassCache: [number, number] | null = null;
export function paper(dOrOpts?: any, presetOrOpts?: any): any {
  const legacyBG: Record<string, string> = { cream: "#f4efe6", kraft: "#d9c2a3", charcoal: "#1a1918", white: "#faf9f6" };
  if (dOrOpts && typeof dOrOpts.fill === "function") {
    const o = presetOrOpts;
    const bg = typeof o === "string" ? (legacyBG[o] || paperPresets[o]?.colorPaper || o) : (o?.colorPaper || o?.colorBack || o?.color || o?.bg || "#f4efe6");
    dOrOpts.fill(rect(0, 0, dOrOpts.width, dOrOpts.height), bg);
    return;
  }
  const w = Number(dOrOpts?.width) || 1920;
  const h = Number(dOrOpts?.height) || 1080;
  const rawSc = Number(dOrOpts?.scale) || 1;
  const sc = w <= 960 && rawSc <= 1 ? 2 : rawSc;
  const pw = Math.max(1, Math.round(w * sc)), ph = Math.max(1, Math.round(h * sc));
  const presetName = typeof dOrOpts?.preset === "string" && paperPresets[dOrOpts.preset] ? dOrOpts.preset : "default";
  const state: any = { ...paperPresets[presetName], ...(dOrOpts || {}) };
  const g = globalThis as any;
  if (!_paperPassCache && g.__vvGPUCompileBuiltin) {
    const res = g.__vvGPUCompileBuiltin("paper", JSON.stringify(_PAPER_FIELDS));
    if (Array.isArray(res) && res[0] > 0) _paperPassCache = [Number(res[0]), Number(res[1])];
  }
  if (_paperPassCache && _paperPassCache[0] > 0 && g.__vvGPUCreateTarget) {
    const [passId, noiseId] = _paperPassCache;
    const tgtId = Number(g.__vvGPUCreateTarget(pw, ph, "display", w, h));
    let imgTgt = 0, imgW = 0, imgH = 0;
    const obj: any = {
      __dollyGPUTarget: tgtId > 0,
      _id: tgtId,
      width: w, height: h, pixelWidth: pw, pixelHeight: ph,
      render(params?: any, printLayer?: any) {
        const cur = params ? { ...state, ...params } : state;
        let hasImg = false;
        if (printLayer && Array.isArray(printLayer.cmds) && g.__vvGPULoadLayer) {
          const lw = Math.max(1, Math.round(Number(printLayer.width) || w));
          const lh = Math.max(1, Math.round(Number(printLayer.height) || h));
          if (!imgTgt || imgW !== lw || imgH !== lh) {
            imgTgt = Number(g.__vvGPUCreateTarget(lw, lh, "display"));
            imgW = lw; imgH = lh;
          }
          g.__vvGPULoadLayer(imgTgt, lw, lh, JSON.stringify(printLayer.cmds), false, true);
          hasImg = true;
        }
        const fitNum = typeof cur.fit === "string" ? (_PAPER_FIT[cur.fit] ?? 1) : (Number(cur.fit) || 1);
        const uVals = _PAPER_FIELDS.map((f) => {
          if (f.type === "vec4") return { name: f.name, nums: _cssToVec4(cur[f.name]) };
          if (f.name === "fit") return { name: f.name, nums: [fitNum] };
          if (f.name === "clip") return { name: f.name, nums: [cur.clip ? 1 : 0] };
          if (f.name === "isImage") return { name: f.name, nums: [hasImg ? 1 : 0] };
          return { name: f.name, nums: [Number(cur[f.name]) || 0] };
        });
        g.__vvGPURenderPass(passId, tgtId, JSON.stringify(uVals), JSON.stringify([hasImg ? imgTgt : noiseId, noiseId]), "replace");
        return obj;
      },
    };
    return obj;
  }
  const lay = new Layer(w, h);
  (lay as any).render = (renderOpts?: any, printLayer?: Layer) => {
    const cur = renderOpts ? { ...state, ...renderOpts } : state;
    lay.draw((ld) => {
      ld.fill(rect(0, 0, w, h), cur.colorPaper || cur.colorBack || "#f4efe6");
      if (printLayer) ld.image(printLayer, { x: 0, y: 0, w, h });
    });
    return lay;
  };
  return lay;
}
export function strokeSeed(s: string | number): number {
  if (typeof s === "number") return s | 0;
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619); }
  return h >>> 0;
}
export function wob(x: number, y: number, amp = 1.5, seed = 1): [number, number] {
  return [x + (hash2(x * 0.1 + seed, y * 0.1) - 0.5) * 2 * amp, y + (hash2(y * 0.1, x * 0.1 + seed + 7) - 0.5) * 2 * amp];
}
export function hatchStrokes(x: number, y: number, w: number, h: number, spacing = 10, angle = -Math.PI / 4): Path {
  const p = new Path();
  const diag = Math.hypot(w, h);
  const cx = x + w / 2, cy = y + h / 2;
  const cos = Math.cos(angle), sin = Math.sin(angle);
  const nx = -sin, ny = cos;
  for (let off = -diag / 2; off <= diag / 2; off += Math.max(2, spacing)) {
    p.moveTo(cx + nx * off - cos * diag / 2, cy + ny * off - sin * diag / 2);
    p.lineTo(cx + nx * off + cos * diag / 2, cy + ny * off + sin * diag / 2);
  }
  return p;
}
export const hatchCells = hatchStrokes;
export function specks(d: Draw, xOrKind: any, yOrBox: any, wOrCount?: any, hOrOpts?: any, count = 40, color = "rgba(0,0,0,0.08)", seed = 1) {
  if (typeof xOrKind === "string" && Array.isArray(yOrBox)) {
    const bx = Number(yOrBox[0]) || 0, by = Number(yOrBox[1]) || 0;
    const bw = Number(yOrBox[2]) || 0, bh = Number(yOrBox[3]) || 0;
    const n = Math.min(Math.max(0, Math.round(Number(wOrCount) || 40)), 600);
    const opts = (hOrOpts && typeof hOrOpts === "object") ? hOrOpts : {};
    const col = String(opts.color || "rgba(0,0,0,0.12)");
    const al = opts.alpha !== undefined ? Number(opts.alpha) : 1;
    const sz = Number(opts.size) || 1.2;
    const r = prng(Number(opts.seed) || 1);
    for (let i = 0; i < n; i++) {
      d.fill(circle(bx + r() * bw, by + r() * bh, sz * (0.5 + r() * 0.9)), { color: col, alpha: al });
    }
    return;
  }
  const bx = Number(xOrKind) || 0, by = Number(yOrBox) || 0;
  const bw = Number(wOrCount) || 0, bh = Number(hOrOpts) || 0;
  const n = Math.min(Math.max(0, Math.round(Number(count) || 40)), 600);
  const r = prng(Number(seed) || 1);
  for (let i = 0; i < n; i++) {
    d.fill(circle(bx + r() * bw, by + r() * bh, 0.8 + r() * 1.4), color);
  }
}
export function compileCel(cel: any) { return cel; }
export function packCel(cel: any) { return cel; }
export function drawCel(d: Draw, cel: any, opts?: any) {
  if (!cel || !Array.isArray(cel.strokes)) return;
  const defCol = opts?.color || "#111";
  const defAl = opts?.alpha !== undefined ? Number(opts.alpha) : 1;
  for (const st of cel.strokes) {
    if (!st) continue;
    let p = st.path;
    if (!p && Array.isArray(st.points) && st.points.length >= 2) {
      const np = new Path();
      np.moveTo(Number(st.points[0][0]) || 0, Number(st.points[0][1]) || 0);
      for (let i = 1; i < st.points.length; i++) {
        np.lineTo(Number(st.points[i][0]) || 0, Number(st.points[i][1]) || 0);
      }
      if (st.close) np.closePath();
      p = np;
    }
    if (p) {
      const al = (st.opacity !== undefined ? Number(st.opacity) : 1) * defAl;
      d.stroke(p, { color: st.color || defCol, width: st.width || 2, cap: "round", join: "round", alpha: al });
    }
  }
}

// ---- Shader & Grain ----
export function shader(optsOrSrc: any, w = 1920, h = 1080): any {
  const isObj = typeof optsOrSrc === "object" && optsOrSrc !== null;
  const sc = isObj ? (Number(optsOrSrc.scale) || 1) : 1;
  const sw = isObj ? (Number(optsOrSrc.width) || w) : w;
  const sh = isObj ? (Number(optsOrSrc.height) || h) : h;
  const pw = Math.max(1, Math.round(sw * sc));
  const ph = Math.max(1, Math.round(sh * sc));
  const src = isObj ? String(optsOrSrc.source || "") : String(optsOrSrc || "");
  const uObj = isObj && optsOrSrc.uniforms ? optsOrSrc.uniforms : {};
  const fields = Object.keys(uObj).map((k) => ({ name: k, type: String(uObj[k]) }));
  const inputNames: string[] = isObj && Array.isArray(optsOrSrc.inputs) ? optsOrSrc.inputs.map(String) : [];
  const hasSourceParam = src.indexOf("texture2d<float>") >= 0 && inputNames.length === 0;
  const effInputs = hasSourceParam ? ["source"] : inputNames;
  const g = globalThis as any;
  const fmt = isObj && optsOrSrc.format ? String(optsOrSrc.format) : "display";
  const tgtId = g.__vvGPUCreateTarget ? Number(g.__vvGPUCreateTarget(pw, ph, fmt, sw, sh)) : 0;
  const inTargets: Record<string, number> = {};
  let passId = 0;
  if (src && g.__vvGPUCompilePass) {
    const msl = src.replace(/(shade\s*\([^)]*?),\s*sampler\s+(\w+)\s*\)\s*\{/, "$1) { constexpr sampler $2(filter::linear, address::clamp_to_edge); ");
    const res = g.__vvGPUCompilePass(msl, JSON.stringify(fields), JSON.stringify(effInputs));
    if (typeof res === "number") passId = res;
  }
  const uploadInput = (key: string, val: any, straight = false): number => {
    if (!val) return 0;
    if (val.__dollyGPUTarget && val._id > 0) return Number(val._id);
    if (Array.isArray(val.cmds) && g.__vvGPUCreateTarget && g.__vvGPULoadLayer) {
      if (!inTargets[key]) {
        inTargets[key] = Number(g.__vvGPUCreateTarget(Math.max(1, val.width || pw), Math.max(1, val.height || ph), "display"));
      }
      g.__vvGPULoadLayer(inTargets[key], val.width || pw, val.height || ph, JSON.stringify(val.cmds), false, straight);
      return inTargets[key];
    }
    return 0;
  };
  const obj: any = {
    __dollyGPUTarget: tgtId > 0 && passId > 0,
    _id: tgtId,
    width: sw,
    height: sh,
    pixelWidth: pw,
    pixelHeight: ph,
    render(u?: any, source?: any, inputs?: Record<string, any>) {
      if (passId > 0 && tgtId > 0 && g.__vvGPURenderPass) {
        const uVals: { name: string; nums: number[] }[] = [];
        if (u) {
          const flat = (x: any, out: number[]): number[] => {
            if (Array.isArray(x)) { for (let i = 0; i < x.length; i++) flat(x[i], out); }
            else if (x && typeof x.length === "number" && typeof x !== "string") { for (let i = 0; i < x.length; i++) out.push(Number(x[i]) || 0); }
            else { out.push(Number(x) || 0); }
            return out;
          };
          for (const k of Object.keys(u)) {
            uVals.push({ name: k, nums: flat(u[k], []) });
          }
        }
        const inIDs: number[] = [];
        for (const name of effInputs) {
          const fromNamed = inputs && name in inputs;
          const v = fromNamed ? inputs[name] : (name === "source" ? source : null);
          inIDs.push(uploadInput(name, v, !fromNamed && name === "source"));
        }
        g.__vvGPURenderPass(passId, tgtId, JSON.stringify(uVals), JSON.stringify(inIDs), "replace");
      }
      return obj;
    },
  };
  return obj;
}
const _GRAIN_SHAPES: Record<string, number> = { wave: 1, dots: 2, truchet: 3, corners: 4, ripple: 5, blob: 6, sphere: 7 };
const _GRAIN_OBJ = { fit: "contain", zoom: 1, rotation: 0, offsetX: 0, offsetY: 0, originX: 0.5, originY: 0.5, worldWidth: 0, worldHeight: 0, time: 0 };
const _GRAIN_PAT = { ..._GRAIN_OBJ, fit: "none" };
export const grainGradientPresets: Record<string, any> = {
  default: { ..._GRAIN_OBJ, colorBack: "#000000", colors: ["#7300ff", "#eba8ff", "#00bfff", "#2a00ff"], softness: 0.5, intensity: 0.5, noise: 0.25, shape: "corners" },
  wave: { ..._GRAIN_PAT, colorBack: "#000a0f", colors: ["#c4730b", "#bdad5f", "#d8ccc7"], softness: 0.7, intensity: 0.15, noise: 0.5, shape: "wave" },
  dots: { ..._GRAIN_PAT, zoom: 0.6, colorBack: "#0a0000", colors: ["#6f0000", "#0080ff", "#f2ebc9", "#33cc33"], softness: 1, intensity: 1, noise: 0.7, shape: "dots" },
  truchet: { ..._GRAIN_PAT, colorBack: "#0a0000", colors: ["#6f2200", "#eabb7c", "#39b523"], softness: 0, intensity: 0.2, noise: 1, shape: "truchet" },
  ripple: { ..._GRAIN_OBJ, zoom: 0.5, colorBack: "#140a00", colors: ["#6f2d00", "#88ddae", "#2c0b1d"], softness: 0.5, intensity: 0.5, noise: 0.5, shape: "ripple" },
  blob: { ..._GRAIN_OBJ, zoom: 1.3, colorBack: "#0f0e18", colors: ["#3e6172", "#a49b74", "#568c50"], softness: 0, intensity: 0.15, noise: 0.5, shape: "blob" },
};
const _GRAIN_FIELDS = [
  { name: "colorBack", type: "vec4" },
  { name: "color0", type: "vec4" }, { name: "color1", type: "vec4" }, { name: "color2", type: "vec4" },
  { name: "color3", type: "vec4" }, { name: "color4", type: "vec4" }, { name: "color5", type: "vec4" }, { name: "color6", type: "vec4" },
  { name: "colorsCount", type: "float" }, { name: "softness", type: "float" }, { name: "intensity", type: "float" },
  { name: "noise", type: "float" }, { name: "shape", type: "float" }, { name: "time", type: "float" },
  { name: "fit", type: "float" }, { name: "zoom", type: "float" }, { name: "rotation", type: "float" },
  { name: "offsetX", type: "float" }, { name: "offsetY", type: "float" },
  { name: "originX", type: "float" }, { name: "originY", type: "float" },
  { name: "worldWidth", type: "float" }, { name: "worldHeight", type: "float" },
];
let _grainPassCache: [number, number] | null = null;
export function grainGradient(dOrOpts: any, x = 0, y = 0, w = 0, h = 0, colors?: string[]): any {
  if (dOrOpts && typeof dOrOpts.fill === "function") {
    if (colors && colors.length >= 2) dOrOpts.fill(rect(x, y, w, h), linear(x, y, x + w, y + h, colors));
    else if (colors && colors.length === 1) dOrOpts.fill(rect(x, y, w, h), colors[0]);
    return;
  }
  const gw = Number(dOrOpts?.width) || 1920;
  const gh = Number(dOrOpts?.height) || 1080;
  const rawSc = Number(dOrOpts?.scale) || 1;
  const sc = gw <= 960 && rawSc <= 1 ? 2 : rawSc;
  const pw = Math.max(1, Math.round(gw * sc)), ph = Math.max(1, Math.round(gh * sc));
  const presetName = typeof dOrOpts?.preset === "string" && grainGradientPresets[dOrOpts.preset] ? dOrOpts.preset : "default";
  const state: any = { ...grainGradientPresets[presetName], ...(dOrOpts || {}) };
  const g = globalThis as any;
  if (!_grainPassCache && g.__vvGPUCompileBuiltin) {
    const res = g.__vvGPUCompileBuiltin("grain", JSON.stringify(_GRAIN_FIELDS));
    if (Array.isArray(res) && res[0] > 0) _grainPassCache = [Number(res[0]), Number(res[1])];
  }
  if (_grainPassCache && _grainPassCache[0] > 0 && g.__vvGPUCreateTarget) {
    const [passId, noiseId] = _grainPassCache;
    const tgtId = Number(g.__vvGPUCreateTarget(pw, ph, "display", gw, gh));
    const obj: any = {
      __dollyGPUTarget: tgtId > 0,
      _id: tgtId,
      width: gw, height: gh, pixelWidth: pw, pixelHeight: ph,
      render(opts?: any) {
        const cur = opts ? { ...state, ...opts } : state;
        const cols: string[] = Array.isArray(cur.colors) && cur.colors.length > 0 ? cur.colors : ["#0f172a", "#0ea5e9"];
        const fitNum = typeof cur.fit === "string" ? (_PAPER_FIT[cur.fit] ?? 1) : (Number(cur.fit) || 0);
        const shapeNum = typeof cur.shape === "string" ? (_GRAIN_SHAPES[cur.shape] ?? 4) : (Number(cur.shape) || 4);
        const uVals = _GRAIN_FIELDS.map((f) => {
          if (f.name === "colorBack") return { name: f.name, nums: _cssToVec4(cur.colorBack) };
          if (f.name.startsWith("color") && f.type === "vec4") {
            const idx = Number(f.name.slice(5));
            return { name: f.name, nums: idx < cols.length ? _cssToVec4(cols[idx]) : [0, 0, 0, 0] };
          }
          if (f.name === "colorsCount") return { name: f.name, nums: [Math.min(7, Math.max(1, cols.length))] };
          if (f.name === "fit") return { name: f.name, nums: [fitNum] };
          if (f.name === "shape") return { name: f.name, nums: [shapeNum] };
          return { name: f.name, nums: [Number(cur[f.name]) || 0] };
        });
        g.__vvGPURenderPass(passId, tgtId, JSON.stringify(uVals), JSON.stringify([0, noiseId]), "replace");
        return obj;
      },
    };
    return obj;
  }
  const cols = Array.isArray(state.colors) && state.colors.length >= 2 ? state.colors : ["#0f172a", "#1e3a5f", "#0ea5e9"];
  const lay = new Layer(gw, gh);
  (lay as any).render = (opts?: any) => {
    const t = Number(opts?.time ?? 0);
    const shift = Math.sin(t * 0.7) * gw * 0.15;
    lay.draw((ld) => { ld.fill(rect(0, 0, gw, gh), linear(shift, 0, gw - shift, gh, cols)); });
    return lay;
  };
  return lay;
}
export function pixelScale(): number { return Number((globalThis as any).__vvPixelScale) || 1; }
`
