package motion

// dollyGPUModuleTS implements "@dolly/graphics/gpu" backed by live purego/objc Metal MSL on darwin.
const dollyGPUModuleTS = `
export class Target {
  __dollyGPUTarget = true;
  width: number;
  height: number;
  format: string;
  _id: number;
  constructor(w = 1920, h = 1080, opts?: any) {
    const scale = Number(opts?.scale) || 1;
    this.width = Math.max(1, Math.round(w));
    this.height = Math.max(1, Math.round(h));
    this.format = String(opts?.format || "half");
    const pw = Math.max(1, Math.round(this.width * scale));
    const ph = Math.max(1, Math.round(this.height * scale));
    this._id = (globalThis as any).__vvGPUCreateTarget
      ? Number((globalThis as any).__vvGPUCreateTarget(pw, ph, this.format, this.width, this.height))
      : 0;
  }
  get pixelWidth() { return this.width; }
  get pixelHeight() { return this.height; }
  clear(rgba: number[] = [0, 0, 0, 0]) {
    if ((globalThis as any).__vvGPUClearTarget && this._id > 0) {
      (globalThis as any).__vvGPUClearTarget(this._id, rgba[0] ?? 0, rgba[1] ?? 0, rgba[2] ?? 0, rgba[3] ?? 0);
    }
    return this;
  }
  load(layerOrImg: any, opts?: any) {
    const g = globalThis as any;
    if (this._id > 0 && layerOrImg && Array.isArray(layerOrImg.cmds) && g.__vvGPULoadLayer) {
      const decode = opts && opts.decode === false ? false : true;
      g.__vvGPULoadLayer(this._id, this.width, this.height, JSON.stringify(layerOrImg.cmds), decode);
    }
    return this;
  }
}
export function target(w = 1920, h = 1080, opts?: any): Target { return new Target(w, h, opts); }

function _flatNums(v: any, out: number[] = []): number[] {
  if (Array.isArray(v)) {
    for (let i = 0; i < v.length; i++) _flatNums(v[i], out);
  } else if (v && typeof v.length === "number" && typeof v !== "string") {
    for (let i = 0; i < v.length; i++) out.push(Number(v[i]) || 0);
  } else {
    out.push(Number(v) || 0);
  }
  return out;
}
const _B64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
function _bytesToB64(u8: Uint8Array): string {
  const n = u8.length;
  const chunks: string[] = [];
  let s = "";
  for (let i = 0; i < n; i += 3) {
    const a = u8[i], b = i + 1 < n ? u8[i + 1] : 0, c = i + 2 < n ? u8[i + 2] : 0;
    const t = (a << 16) | (b << 8) | c;
    s += _B64[(t >> 18) & 63] + _B64[(t >> 12) & 63] + (i + 1 < n ? _B64[(t >> 6) & 63] : "=") + (i + 2 < n ? _B64[t & 63] : "=");
    if (s.length >= 16384) { chunks.push(s); s = ""; }
  }
  if (s) chunks.push(s);
  return "B64:" + chunks.join("");
}

export class Pass {
  _id: number;
  _inputs: string[];
  constructor(opts: any) {
    const isBareStr = typeof opts === "string";
    const src = isBareStr ? opts : String(opts?.source || "");
    const uObj = !isBareStr && opts?.uniforms ? opts.uniforms : {};
    const fields = Object.keys(uObj).map((k) => ({ name: k, type: String(uObj[k]) }));
    this._inputs = !isBareStr && Array.isArray(opts?.inputs) ? opts.inputs.map(String) : [];
    const res = (globalThis as any).__vvGPUCompilePass
      ? (globalThis as any).__vvGPUCompilePass(src, JSON.stringify(fields), JSON.stringify(this._inputs))
      : 0;
    if (typeof res === "string" && res.startsWith("ERR:")) {
      if (!isBareStr && src.indexOf("shade(") >= 0) {
        throw new SyntaxError(res.slice(4));
      }
      this._id = 0;
      return;
    }
    this._id = Number(res) || 0;
  }
  render(out: Target, opts?: any) {
    if (!out || out._id <= 0 || this._id <= 0 || !(globalThis as any).__vvGPURenderPass) return;
    const uVals: { name: string; nums: number[] }[] = [];
    if (opts && opts.uniforms) {
      for (const k of Object.keys(opts.uniforms)) {
        uVals.push({ name: k, nums: _flatNums(opts.uniforms[k]) });
      }
    }
    const inIDs: number[] = [];
    if (opts && opts.inputs) {
      for (const name of this._inputs) {
        const t = opts.inputs[name];
        inIDs.push(t && t._id ? Number(t._id) : 0);
      }
    }
    const blend = String(opts?.blend || "replace");
    (globalThis as any).__vvGPURenderPass(this._id, out._id, JSON.stringify(uVals), JSON.stringify(inIDs), blend);
  }
  run(out?: Target, opts?: any) { if (out) this.render(out, opts); }
  draw(_d?: any, _opts?: any) {}
}
export function pass(opts: any): Pass { return new Pass(opts); }
const POST_CHAIN_MSL = [
  "float4 shade(PassIn in, constant Uniforms& u, texture2d<float> src) {",
  "  float2 uv = in.uv;",
  "  float ca = u.ca * 0.002f;",
  "  float4 c;",
  "  if (ca > 1e-5f) {",
  "    float2 dir = uv - float2(0.5f);",
  "    c.r = src.sample(linearClamp, uv + dir * ca).r;",
  "    c.g = src.sample(linearClamp, uv).g;",
  "    c.b = src.sample(linearClamp, uv - dir * ca).b;",
  "    c.a = src.sample(linearClamp, uv).a;",
  "  } else { c = src.sample(linearClamp, uv); }",
  "  float3 rgb = c.rgb * max(0.0f, u.exposure);",
  "  if (u.tonemap > 0.5f) { rgb = (rgb * (2.51f * rgb + 0.03f)) / (rgb * (2.43f * rgb + 0.59f) + 0.14f); }",
  "  rgb = clamp(rgb, 0.0f, 1.0f);",
  "  float luma = dot(rgb, float3(0.2126f, 0.7152f, 0.0722f));",
  "  rgb = mix(float3(luma), rgb, u.saturation);",
  "  if (u.vignette > 0.0f) { float d = length((uv - float2(0.5f)) * float2(1.4f, 1.0f)); rgb *= clamp(1.0f - u.vignette * d * d, 0.0f, 1.0f); }",
  "  if (u.grain > 0.0f) { rgb += (hash12(in.pixel + float2(u.seed * 17.3f, u.seed * 31.7f)) - 0.5f) * u.grain; }",
  "  return float4(linearToSrgb(clamp(rgb, 0.0f, 1.0f)), clamp(c.a, 0.0f, 1.0f));",
  "}",
].join("\n");
export function postChain(_w?: any, _h?: any, _opts?: any) {
  let pcPass: Pass | null = null;
  const ensure = () => {
    if (!pcPass) {
      pcPass = new Pass({
        inputs: ["src"],
        uniforms: { exposure: "float", vignette: "float", saturation: "float", grain: "float", ca: "float", seed: "float", tonemap: "float" },
        source: POST_CHAIN_MSL,
      });
    }
    return pcPass;
  };
  return {
    render(src: Target, out: Target, opts?: any) {
      if (!src || !out) return;
      ensure().render(out, {
        inputs: { src },
        uniforms: {
          exposure: opts?.exposure ?? 1.0,
          vignette: opts?.vignette ?? 0.0,
          saturation: opts?.saturation ?? 1.0,
          grain: opts?.grain ?? 0.0,
          ca: opts?.ca ?? 0.0,
          seed: opts?.seed ?? 1.0,
          tonemap: opts?.tonemap === "none" ? 0.0 : 1.0,
        },
      });
    },
    run(src?: Target, out?: Target, opts?: any) { if (src && out) this.render(src, out, opts); },
    draw(_d?: any) {},
  };
}
export function texture(wOrSrc: any, h?: number, data?: any, opts?: any) {
  if (typeof wOrSrc === "number" && typeof h === "number") {
    const tgt = new Target(wOrSrc, h, { format: opts?.format || "float" });
    if (data && tgt._id > 0 && (globalThis as any).__vvGPUUploadFloats) {
      (globalThis as any).__vvGPUUploadFloats(tgt._id, JSON.stringify(Array.from(data as any, Number)));
    }
    return tgt;
  }
  return wOrSrc;
}
const _bufCache = new WeakMap<object, number>();
function _ensureFloatBuf(arr: any): number {
  if (!arr) return 0;
  if (arr instanceof GPUBuffer) return arr._id;
  const cached = _bufCache.get(arr);
  if (cached) return cached;
  const g = globalThis as any;
  if (!g.__vvGPUUploadBuffer) return 0;
  let payload: string;
  if (arr instanceof Float32Array) {
    payload = _bytesToB64(new Uint8Array(arr.buffer, arr.byteOffset, arr.byteLength));
  } else {
    const f32 = new Float32Array(arr);
    payload = _bytesToB64(new Uint8Array(f32.buffer));
  }
  const id = Number(g.__vvGPUUploadBuffer(payload)) || 0;
  if (id > 0) _bufCache.set(arr, id);
  return id;
}
function _ensureUint32Buf(arr: any): number {
  if (!arr) return 0;
  if (arr instanceof GPUBuffer) return arr._id;
  const cached = _bufCache.get(arr);
  if (cached) return cached;
  const g = globalThis as any;
  if (!g.__vvGPUUploadUint32Buffer) return 0;
  let payload: string;
  if (arr instanceof Uint32Array) {
    payload = _bytesToB64(new Uint8Array(arr.buffer, arr.byteOffset, arr.byteLength));
  } else {
    const u32 = new Uint32Array(arr);
    payload = _bytesToB64(new Uint8Array(u32.buffer));
  }
  const id = Number(g.__vvGPUUploadUint32Buffer(payload)) || 0;
  if (id > 0) _bufCache.set(arr, id);
  return id;
}
export class GPUBuffer {
  _id: number;
  byteLength: number;
  constructor(dataOrBytes: any, _opts?: any) {
    if (typeof dataOrBytes === "number") {
      this.byteLength = dataOrBytes;
      this._id = 0;
    } else if (dataOrBytes instanceof Uint32Array) {
      this.byteLength = dataOrBytes.byteLength;
      this._id = _ensureUint32Buf(dataOrBytes);
    } else if (dataOrBytes && typeof dataOrBytes.length === "number") {
      this.byteLength = dataOrBytes.byteLength || dataOrBytes.length * 4;
      this._id = _ensureFloatBuf(dataOrBytes);
    } else {
      this.byteLength = 0;
      this._id = 0;
    }
  }
  write(data: any) {
    if (data instanceof Uint32Array) {
      this.byteLength = data.byteLength;
      this._id = _ensureUint32Buf(data);
    } else if (data && typeof data.length === "number") {
      this.byteLength = data.byteLength || data.length * 4;
      this._id = _ensureFloatBuf(data);
    }
  }
}
export function buffer(dataOrBytes: any, opts?: any): GPUBuffer { return new GPUBuffer(dataOrBytes, opts); }

export class Mesh {
  _id: number;
  _inputs: string[];
  _bound: (Target | undefined)[];
  constructor(opts: any) {
    const src = String(opts?.source || "");
    const uObj = opts?.uniforms ? opts.uniforms : {};
    const fields = Object.keys(uObj).map((k) => ({ name: k, type: String(uObj[k]) }));
    this._inputs = Array.isArray(opts?.inputs) ? opts.inputs.map(String) : [];
    this._bound = this._inputs.map(() => undefined);
    const res = (globalThis as any).__vvGPUCompileMesh
      ? (globalThis as any).__vvGPUCompileMesh(src, JSON.stringify(fields), JSON.stringify(this._inputs))
      : 0;
    if (typeof res === "string" && res.startsWith("ERR:")) {
      throw new SyntaxError(res.slice(4));
    }
    this._id = Number(res) || 0;
  }
  draw(into: Target, opts: any) {
    if (!into || into._id <= 0 || this._id <= 0 || !(globalThis as any).__vvGPUDrawMesh) return;
    const vBufID = _ensureFloatBuf(opts?.vertices);
    const vCount = Number(opts?.vertexCount) || 0;
    const idxBufID = opts?.indices ? _ensureUint32Buf(opts.indices) : 0;
    const idxCount = opts?.indices ? (Number(opts?.indexCount) || (opts.indices instanceof GPUBuffer ? Math.floor(opts.indices.byteLength / 4) : opts.indices.length || 0)) : 0;
    const iBufID = opts?.instances ? _ensureFloatBuf(opts.instances) : 0;
    const iCount = Number(opts?.instanceCount) || 1;
    const uVals: { name: string; nums: number[] }[] = [];
    if (opts && opts.uniforms) {
      for (const k of Object.keys(opts.uniforms)) {
        uVals.push({ name: k, nums: _flatNums(opts.uniforms[k]) });
      }
    }
    if (opts && opts.inputs) {
      for (let i = 0; i < this._inputs.length; i++) {
        const t = opts.inputs[this._inputs[i]];
        if (t) this._bound[i] = t;
      }
    }
    const inIDs = this._bound.map((t) => (t && t._id ? Number(t._id) : 0));
    const blend = String(opts?.blend || "replace");
    const depthWrite = opts?.depthWrite === false ? false : true;
    (globalThis as any).__vvGPUDrawMesh(
      this._id, into._id, vBufID, vCount, idxBufID, idxCount, iBufID, iCount,
      JSON.stringify(uVals), JSON.stringify(inIDs), blend, depthWrite,
    );
  }
}
export function mesh(opts: any): Mesh { return new Mesh(opts); }
export function dot(a: [number, number, number], b: [number, number, number]): number {
  return a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
}
export function sub(a: [number, number, number], b: [number, number, number]): [number, number, number] {
  return [a[0] - b[0], a[1] - b[1], a[2] - b[2]];
}
export function perspective(fovDeg: number, aspect: number, near: number, far: number): number[] {
  const f = 1 / Math.tan((fovDeg * Math.PI) / 360), nf = 1 / (near - far);
  return [f / aspect, 0, 0, 0, 0, f, 0, 0, 0, 0, (far + near) * nf, -1, 0, 0, 2 * far * near * nf, 0];
}
export function cross(a: [number, number, number], b: [number, number, number]): [number, number, number] {
  return [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
}
export function unit(v: [number, number, number]): [number, number, number] {
  const l = Math.hypot(v[0], v[1], v[2]) || 1;
  return [v[0] / l, v[1] / l, v[2] / l];
}
export function lookAt(eye: [number, number, number], at: [number, number, number], up: [number, number, number]): number[] {
  const f = unit(sub(at, eye));
  const s = unit(cross(f, up));
  const u = cross(s, f);
  return [
    s[0], u[0], -f[0], 0,
    s[1], u[1], -f[1], 0,
    s[2], u[2], -f[2], 0,
    -dot(s, eye), -dot(u, eye), dot(f, eye), 1,
  ];
}
export function linearColor(hexOrR: any, g?: number, b?: number): [number, number, number] {
  if (typeof hexOrR === "string") {
    const s = hexOrR.trim();
    const h = s.startsWith("#") ? s.slice(1) : s;
    const toLin = (c: number) => c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
    if (h.length === 3) {
      return [toLin(parseInt(h[0] + h[0], 16) / 255), toLin(parseInt(h[1] + h[1], 16) / 255), toLin(parseInt(h[2] + h[2], 16) / 255)];
    }
    return [toLin(parseInt(h.slice(0, 2), 16) / 255), toLin(parseInt(h.slice(2, 4), 16) / 255), toLin(parseInt(h.slice(4, 6), 16) / 255)];
  }
  return [Number(hexOrR) || 0, Number(g) || 0, Number(b) || 0];
}
export function adaptive(v: any) { return v; }
export function adaptiveFrames(h: any) { return h && typeof h.whole === "function" ? (arg: any) => h.whole(arg) : h; }
export function adaptivePhase() { return { phase: "whole", dt: 0 }; }
`

// dollyAudioModuleTS implements "@dolly/audio" as a zero-overhead no-op stub
// (master.wav is symlinked directly into assets/master.wav for audio playback).
const dollyAudioModuleTS = `
const noop = (..._args: any[]) => ({});
export function createStage(_opts?: any) {
  return {
    track: noop, add: noop, render: () => new Float32Array(0),
    mix: noop, gain: noop, duck: noop,
  };
}
export const duckToVoice = noop;
export const voices = noop;
export const sfx = new Proxy({}, { get: () => noop });
export const foley = new Proxy({}, { get: () => noop });
export const feltPiano = noop;
export const marimba = noop;
export const pad = noop;
export const kick = noop;
export const snare = noop;
export const hat = noop;
export const bass = noop;
export const bell = noop;
export const celesta = noop;
export const clap = noop;
export const lead = noop;
export const pluck = noop;
export const revCymbal = noop;
export const shaker = noop;
`
