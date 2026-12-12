// Pure userland batteries-included kit built 100% on top of "vv:motion".
// Contains zero privileged host calls.
import {
  defineMotion,
  scene,
  Box,
  Text,
  Vector,
  useTime,
  useStage,
  at,
  springAt,
  ease,
  fx,
  tokenizeCode,
  layoutTextRuns,
  __jsx,
} from "vv:motion";

function rv<T>(v: T | (() => T)): T {
  return typeof v === "function" ? (v as () => T)() : v;
}

// ============================================================================
// 1. Story & Subtitles
// ============================================================================
export function story(cfg: {
  name?: string;
  width?: number;
  height?: number;
  fps?: number;
  background?: string;
  audio?: string;
  shots?: { id?: string; duration: number; render: (ctx: { tl: any; stage: any }) => any }[];
  voice?: { from: number; to: number; text: string }[];
}) {
  const shots = Array.isArray(cfg.shots) ? cfg.shots : [];
  const cues = Array.isArray(cfg.voice) ? cfg.voice : [];
  let cursor = 0;
  const scenes = shots.map((sh, i) => {
    const startAt = cursor;
    const dur = Math.max(0.2, Number(sh.duration) || 3);
    cursor += dur;
    const localCues = cues
      .filter((c) => c.to > startAt && c.from < startAt + dur)
      .map((c) => ({ from: c.from - startAt, to: c.to - startAt, text: c.text }));
    return scene(sh.id || `shot-${i + 1}`, { duration: dur }, (ctx: any) => {
      const content = typeof sh.render === "function" ? sh.render(ctx) : null;
      const kids: any[] = [];
      if (content) kids.push(content);
      if (localCues.length > 0) kids.push(Subtitles({ cues: localCues }));
      return __jsx(Box, { w: ctx.stage.width, h: ctx.stage.height }, ...kids);
    });
  });
  return defineMotion({
    name: cfg.name || "story",
    width: cfg.width || 1920,
    height: cfg.height || 1080,
    fps: cfg.fps || 60,
    background: cfg.background || "#0B0F17",
    audio: cfg.audio,
    scenes,
  });
}

export function Subtitles(props: {
  cues: { from: number; to: number; text: string }[];
  bottom?: number;
  size?: number;
  color?: string;
  bg?: string;
}) {
  const cues = Array.isArray(props.cues) ? props.cues : [];
  const stage = useStage();
  const activeText = () => {
    const t = useTime();
    for (let i = 0; i < cues.length; i++) {
      if (t >= cues[i].from && t <= cues[i].to) return cues[i].text;
    }
    return "";
  };
  const activeOpacity = () => (activeText() ? 1 : 0);
  const yPos = stage.height * 0.5 - (props.bottom ?? 84);
  return __jsx(
    Box,
    {
      pos: "absolute",
      y: yPos,
      pad: [12, 24],
      radius: 12,
      fill: props.bg || "rgba(11,15,23,0.78)",
      opacity: activeOpacity,
      align: "center",
      justify: "center",
    },
    __jsx(Text, {
      text: activeText,
      size: props.size || 32,
      weight: 600,
      color: props.color || "#F8FAFC",
      align: "center",
    }),
  );
}

// ============================================================================
// 2. CodeView & WindowFrame
// ============================================================================
export function WindowFrame(props: any = {}, ...children: any[]) {
  const w = props.w ?? props.width ?? 920;
  const h = props.h ?? props.height ?? 560;
  const dark = (props.theme || "dark") !== "light";
  const bg = props.fill || (dark ? "#0D1117" : "#FFFFFF");
  const border = dark ? "#30363D" : "#E2E8F0";
  const barBg = dark ? "#161B22" : "#F1F5F9";
  const titleColor = dark ? "#94A3B8" : "#475569";
  const kids = children.length > 0 ? children : (props.children ? [props.children] : []);

  return __jsx(
    Box,
    {
      dir: "col",
      w,
      h,
      x: props.x,
      y: props.y,
      fill: bg,
      stroke: border,
      lineWidth: 1.5,
      radius: props.radius ?? 16,
      clip: true,
      opacity: props.opacity,
      scale: props.scale,
      effect: props.effect,
    },
    __jsx(
      Box,
      { dir: "row", w, h: 42, pad: [0, 16], gap: 8, align: "center", fill: barBg },
      __jsx(Vector, { circle: 6, fill: "#FF5F56" }),
      __jsx(Vector, { circle: 6, fill: "#FFBD2E" }),
      __jsx(Vector, { circle: 6, fill: "#27C93F" }),
      __jsx(Box, { w: 12 }),
      __jsx(Text, { text: props.title || "workspace", size: 15, weight: 600, color: titleColor }),
    ),
    __jsx(Box, { dir: "col", grow: 1, w, pad: props.pad ?? 20 }, ...kids),
  );
}

export function CodeView(props: {
  code: string;
  lang?: string;
  focus?: [number, number] | (() => [number, number] | null);
  fontSize?: number;
  w?: number;
  h?: number;
  pad?: number;
  radius?: number;
  fill?: string;
}) {
  const lines = tokenizeCode(props.code || "", props.lang || "ts");
  const fs = props.fontSize || 22;
  const lh = Math.round(fs * 1.5);
  const rows = lines.map((ln) => {
    const lineOpacity = () => {
      const f = rv(props.focus);
      if (!Array.isArray(f) || f.length < 2) return 1;
      return ln.line >= f[0] && ln.line <= f[1] ? 1 : 0.32;
    };
    const merged: { text: string; color: string }[] = [];
    let pendingSpace = "";
    for (const tk of ln.tokens) {
      if (/^\s+$/.test(tk.text)) {
        pendingSpace += tk.text;
      } else {
        merged.push({ text: pendingSpace + tk.text, color: tk.color });
        pendingSpace = "";
      }
    }
    if (pendingSpace && merged.length > 0) merged[merged.length - 1].text += pendingSpace;
    const tokNodes = merged.length > 0
      ? merged.map((tk) => __jsx(Text, { text: tk.text, size: fs, font: "JetBrains Mono", weight: 500, color: tk.color, lineHeight: lh }))
      : [__jsx(Text, { text: " ", size: fs, font: "JetBrains Mono", lineHeight: lh })];
    return __jsx(
      Box,
      { dir: "row", gap: 0, align: "center", opacity: lineOpacity },
      __jsx(Text, { text: String(ln.line).padStart(2, " ") + "  ", size: fs, font: "JetBrains Mono", color: "#484F58", lineHeight: lh }),
      ...tokNodes,
    );
  });
  return __jsx(
    Box,
    {
      dir: "col",
      w: props.w,
      h: props.h,
      pad: props.pad ?? 24,
      gap: 2,
      radius: props.radius ?? 14,
      fill: props.fill ?? "#0D1117",
    },
    ...rows,
  );
}

// ============================================================================
// 3. Camera2D
// ============================================================================
export function Camera2D(props: any = {}, ...children: any[]) {
  const stage = useStage();
  const kids = children.length > 0 ? children : (props.children ? [props.children] : []);
  const sx = () => Number(rv(props.zoom)) || 1;
  const tx = () => -(Number(rv(props.x)) || 0) * sx();
  const ty = () => -(Number(rv(props.y)) || 0) * sx();
  const rot = () => -(Number(rv(props.rotate)) || 0);

  return __jsx(
    Box,
    { w: stage.width, h: stage.height, clip: true, effect: props.effect },
    __jsx(Box, { x: tx, y: ty, scale: sx, rotate: rot }, ...kids),
  );
}

// ============================================================================
// 4. Sketch & Hand-drawn
// ============================================================================
function seededRand(seed: number) {
  let s = (seed | 0) || 1337;
  return () => {
    s = (s * 1664525 + 1013904223) >>> 0;
    return s / 4294967296;
  };
}

export const sketch = {
  wobblePath(pts: [number, number][], opts: { roughness?: number; seed?: number; closed?: boolean } = {}): string {
    if (!Array.isArray(pts) || pts.length < 2) return "";
    const rough = opts.roughness ?? 1.8;
    const rng = seededRand(opts.seed ?? 42);
    const j = () => (rng() - 0.5) * 2 * rough;
    const segs: string[] = [`M ${(pts[0][0] + j()).toFixed(1)} ${(pts[0][1] + j()).toFixed(1)}`];
    const count = opts.closed ? pts.length : pts.length - 1;
    for (let i = 0; i < count; i++) {
      const a = pts[i];
      const b = pts[(i + 1) % pts.length];
      const mx = (a[0] + b[0]) * 0.5 + j() * 1.4;
      const my = (a[1] + b[1]) * 0.5 + j() * 1.4;
      segs.push(`Q ${mx.toFixed(1)} ${my.toFixed(1)} ${(b[0] + j()).toFixed(1)} ${(b[1] + j()).toFixed(1)}`);
    }
    return segs.join(" ");
  },
  hatchRect(w: number, h: number, opts: { step?: number; seed?: number } = {}): string {
    const step = Math.max(6, opts.step ?? 14);
    const rng = seededRand(opts.seed ?? 99);
    const hw = w * 0.5, hh = h * 0.5;
    const segs: string[] = [];
    for (let d = -h; d < w; d += step) {
      const x0 = Math.max(-hw, -hw + d);
      const y0 = Math.min(hh, hh - Math.max(0, -d));
      const x1 = Math.min(hw, -hw + d + h);
      const y1 = Math.max(-hh, hh - (h - Math.max(0, d + h - w)));
      segs.push(`M ${(x0 + (rng() - 0.5) * 2).toFixed(1)} ${(y0 + (rng() - 0.5) * 2).toFixed(1)} L ${(x1 + (rng() - 0.5) * 2).toFixed(1)} ${(y1 + (rng() - 0.5) * 2).toFixed(1)}`);
    }
    return segs.join(" ");
  },
};

export function RoughBox(props: any = {}, ...children: any[]) {
  const w = Number(props.w ?? props.width) || 320;
  const h = Number(props.h ?? props.height) || 140;
  const hw = w * 0.5, hh = h * 0.5;
  const d = sketch.wobblePath(
    [[-hw, -hh], [hw, -hh], [hw, hh], [-hw, hh]],
    { roughness: props.roughness ?? 2.2, seed: props.seed ?? 7, closed: true },
  );
  const kids = children.length > 0 ? children : (props.children ? [props.children] : []);
  return __jsx(
    Box,
    { w, h, x: props.x, y: props.y, align: "center", justify: "center", opacity: props.opacity },
    __jsx(Vector, { pos: "absolute", d, fill: props.fill || "rgba(255,250,240,0.08)", stroke: props.stroke || "#F59E0B", width: props.lineWidth ?? 2.5, cap: "round", join: "round" }),
    ...kids,
  );
}

export function WriteOn(props: {
  d: string;
  start?: number;
  end?: number;
  progress?: number | (() => number);
  stroke?: string;
  width?: number;
  x?: number;
  y?: number;
}) {
  const trim = () => {
    const p = props.progress !== undefined
      ? rv(props.progress)
      : at(props.start ?? 0, props.end ?? 1.2, ease.outCubic);
    return [0, Math.max(0, Math.min(1, Number(p) || 0))];
  };
  return __jsx(Vector, {
    d: props.d,
    x: props.x,
    y: props.y,
    stroke: props.stroke || "#38BDF8",
    width: props.width ?? 4,
    cap: "round",
    join: "round",
    trim,
  });
}

// ============================================================================
// 5. Charts & HUD
// ============================================================================
export function NumberTicker(props: {
  value: number | (() => number);
  decimals?: number;
  prefix?: string;
  suffix?: string;
  size?: number;
  color?: string;
  weight?: number;
  x?: number;
  y?: number;
}) {
  const dec = props.decimals ?? 0;
  const pre = props.prefix || "";
  const suf = props.suffix || "";
  const formatted = () => {
    const n = Number(rv(props.value)) || 0;
    return pre + n.toFixed(dec) + suf;
  };
  return __jsx(Text, {
    text: formatted,
    size: props.size || 56,
    weight: props.weight || 800,
    color: props.color || "#F8FAFC",
    font: "JetBrains Mono",
    x: props.x,
    y: props.y,
  });
}

export function LineChart(props: {
  data: number[];
  w?: number;
  h?: number;
  stroke?: string;
  width?: number;
  progress?: number | (() => number);
  x?: number;
  y?: number;
}) {
  const data = Array.isArray(props.data) && props.data.length > 1 ? props.data : [0, 1];
  const w = props.w || 640;
  const h = props.h || 280;
  const minV = Math.min(...data);
  const maxV = Math.max(...data);
  const span = Math.max(1e-6, maxV - minV);
  const pts: [number, number][] = data.map((v, i) => [
    -w * 0.5 + (i / (data.length - 1)) * w,
    h * 0.5 - ((v - minV) / span) * h,
  ]);
  const d = pts.map((p, i) => `${i === 0 ? "M" : "L"} ${p[0].toFixed(1)} ${p[1].toFixed(1)}`).join(" ");
  const trim = () => {
    const p = props.progress !== undefined ? Number(rv(props.progress)) : 1;
    return [0, Math.max(0, Math.min(1, p))];
  };
  return __jsx(
    Box,
    { w, h, x: props.x, y: props.y, align: "center", justify: "center" },
    __jsx(Vector, { d, stroke: props.stroke || "#38BDF8", width: props.width ?? 4, cap: "round", join: "round", trim }),
  );
}

export function BarGroup(props: {
  data: { label?: string; value: number; color?: string }[];
  w?: number;
  h?: number;
  gap?: number;
  radius?: number;
  color?: string;
  progress?: number | (() => number);
  x?: number;
  y?: number;
}) {
  const items = Array.isArray(props.data) ? props.data : [];
  const w = props.w || 640;
  const h = props.h || 280;
  const gap = props.gap ?? 18;
  const maxV = Math.max(1e-6, ...items.map((it) => Number(it.value) || 0));
  const barW = items.length > 0 ? Math.max(12, (w - gap * (items.length - 1)) / items.length) : 32;

  const bars = items.map((it) => {
    const barH = () => {
      const p = props.progress !== undefined ? Number(rv(props.progress)) : 1;
      return Math.max(2, (Number(it.value) / maxV) * (h - 36) * Math.max(0, Math.min(1, p)));
    };
    return __jsx(
      Box,
      { dir: "col", gap: 8, align: "center", justify: "end", h },
      __jsx(Box, { w: barW, h: barH, fill: it.color || props.color || "#60A5FA", radius: props.radius ?? 8 }),
      it.label ? __jsx(Text, { text: it.label, size: 16, weight: 600, color: "#94A3B8" }) : null,
    );
  });

  return __jsx(Box, { dir: "row", w, h, gap, align: "end", justify: "center", x: props.x, y: props.y }, ...bars);
}

export function Callout(props: {
  from: [number, number];
  to: [number, number];
  label: string;
  color?: string;
  progress?: number | (() => number);
}) {
  const color = props.color || "#38BDF8";
  const [x0, y0] = props.from || [0, 0];
  const [x1, y1] = props.to || [120, -60];
  const trim = () => [0, props.progress !== undefined ? Number(rv(props.progress)) : 1];
  return __jsx(
    Box,
    { pos: "absolute" },
    __jsx(Vector, { points: [[x0, y0], [x1, y1]], stroke: color, width: 2.5, endArrow: true, trim }),
    __jsx(
      Box,
      { pos: "absolute", x: x1, y: y1 - 28, pad: [6, 12], radius: 8, fill: "rgba(15,23,42,0.88)", stroke: color, lineWidth: 1.5 },
      __jsx(Text, { text: props.label || "", size: 16, weight: 600, color: "#F8FAFC" }),
    ),
  );
}
