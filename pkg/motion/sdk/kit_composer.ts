// ============================================================================
// 6. Design Composer Primitives (CodeMorph · SplitText · CursorRig · StageCamera · MorphSurface)
//    100% pure userland TSX built strictly on top of public "vv:motion" APIs.
// ============================================================================

function clamp01Kit(v: number): number {
  return v < 0 ? 0 : v > 1 ? 1 : v;
}

function minJerk(u: number): number {
  const t = clamp01Kit(u);
  return t * t * t * (10 + t * (-15 + 6 * t));
}

function evalSpringUnit(
  dt: number,
  opts: { mass?: number; stiffness?: number; damping?: number } = {},
): number {
  if (dt <= 0) return 0;
  const m = Math.max(0.01, opts.mass ?? 1);
  const k = Math.max(1, opts.stiffness ?? 210);
  const c = Math.max(0.1, opts.damping ?? 23);
  const w0 = Math.sqrt(k / m);
  const zeta = c / (2 * Math.sqrt(k * m));
  if (zeta < 1) {
    const wd = w0 * Math.sqrt(1 - zeta * zeta);
    const env = Math.exp(-zeta * w0 * dt);
    return 1 - env * (Math.cos(wd * dt) + ((zeta * w0) / wd) * Math.sin(wd * dt));
  }
  const env = Math.exp(-w0 * dt);
  return 1 - env * (1 + w0 * dt);
}

function resolveStepProgress(
  count: number,
  stepProp: number | (() => number) | undefined,
  atTimes: number[] | undefined,
  springOpts?: { mass?: number; stiffness?: number; damping?: number },
): number {
  if (count <= 1) return 0;
  if (stepProp !== undefined) {
    return Math.max(0, Math.min(count - 1, Number(rv(stepProp)) || 0));
  }
  const times = Array.isArray(atTimes) ? atTimes : [];
  const t = useTime();
  let acc = 0;
  for (let i = 0; i < Math.min(count - 1, times.length); i++) {
    acc += evalSpringUnit(t - Number(times[i] || 0), springOpts);
  }
  return Math.max(0, Math.min(count - 1.0001 + 0.0001, acc));
}

function parseHexRGBKit(c: string): [number, number, number] | null {
  const s = String(c || "").trim();
  if (!s.startsWith("#")) return null;
  const h = s.slice(1);
  if (h.length === 6) {
    const n = parseInt(h, 16);
    if (!Number.isNaN(n)) return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
  }
  if (h.length === 3) {
    const r = parseInt(h[0] + h[0], 16);
    const g = parseInt(h[1] + h[1], 16);
    const b = parseInt(h[2] + h[2], 16);
    if (!Number.isNaN(r) && !Number.isNaN(g) && !Number.isNaN(b)) return [r, g, b];
  }
  return null;
}

function mixCssColor(a: string, b: string, u: number): string {
  if (a === b || u <= 0.01) return a;
  if (u >= 0.99) return b;
  const ca = parseHexRGBKit(a);
  const cb = parseHexRGBKit(b);
  if (!ca || !cb) return u < 0.5 ? a : b;
  const t = clamp01Kit(u);
  const r = Math.round(ca[0] + (cb[0] - ca[0]) * t);
  const g = Math.round(ca[1] + (cb[1] - ca[1]) * t);
  const bl = Math.round(ca[2] + (cb[2] - ca[2]) * t);
  return `rgb(${r}, ${g}, ${bl})`;
}

// ----------------------------------------------------------------------------
// 6A. <SplitText> — Kerning-Preserving Word / Character Kinetic Typography
// ----------------------------------------------------------------------------
export function SplitText(props: {
  text: string;
  mode?: "word" | "char";
  start?: number;
  stagger?: number;
  dur?: number;
  rise?: number;
  blur?: number;
  scaleFrom?: number;
  spring?: boolean | { mass?: number; stiffness?: number; damping?: number };
  size?: number;
  weight?: number;
  font?: string;
  color?: string | ((index: number, token: string) => string);
  maxWidth?: number;
  lineHeight?: number;
  tracking?: number;
  align?: "left" | "center" | "right";
  x?: any;
  y?: any;
  opacity?: any;
}) {
  const mode = props.mode || "word";
  const size = props.size || 64;
  const weight = props.weight || 800;
  const font = props.font || "Inter";
  const lh = props.lineHeight || Math.round(size * 1.24);
  const align = props.align || "center";
  const start = props.start ?? 0;
  const step = props.stagger ?? (mode === "char" ? 0.018 : 0.048);
  const dur = Math.max(0.08, props.dur ?? 0.55);
  const rise = props.rise ?? 28;
  const maxBlur = props.blur ?? 10;
  const scaleFrom = props.scaleFrom ?? 0.94;
  const useSpring = props.spring !== false;
  const springCfg = typeof props.spring === "object" ? props.spring : { mass: 1, stiffness: 220, damping: 22 };

  const layout = layoutTextRuns(props.text || "", {
    size,
    weight,
    font,
    mode,
    maxWidth: props.maxWidth,
    lineHeight: lh,
    tracking: props.tracking,
  });

  const blockW = Math.max(1, layout.width);
  const blockH = Math.max(lh, layout.height);

  const nodes = layout.runs.map((run) => {
    let lineOffset = -run.lineW * 0.5;
    if (align === "left") lineOffset = -blockW * 0.5;
    else if (align === "right") lineOffset = blockW * 0.5 - run.lineW;

    const baseX = lineOffset + run.x + run.w * 0.5;
    const baseY = -blockH * 0.5 + run.y + run.h * 0.5;
    const t0 = start + run.index * step;

    const prog = () => {
      const dt = useTime() - t0;
      if (dt <= 0) return 0;
      if (useSpring) return evalSpringUnit(dt, springCfg);
      return ease.outCubic(clamp01Kit(dt / dur));
    };

    const col = typeof props.color === "function"
      ? props.color(run.index, run.text)
      : (props.color || "#F8FAFC");

    const nodeProps: any = {
      pos: "absolute",
      x: baseX,
      y: () => baseY + (1 - prog()) * rise,
      opacity: () => clamp01Kit(prog() * 1.15),
      scale: () => scaleFrom + (1 - scaleFrom) * prog(),
    };
    if (maxBlur > 0.2) {
      nodeProps.effect = () => {
        const b = maxBlur * Math.max(0, 1 - clamp01Kit(prog()));
        return b > 0.35 ? [fx.blur(b)] : [];
      };
    }

    return __jsx(
      Box,
      nodeProps,
      __jsx(Text, {
        text: run.text,
        size,
        weight,
        font,
        color: col,
        lineHeight: lh,
      }),
    );
  });

  return __jsx(
    Box,
    {
      w: blockW,
      h: blockH,
      x: props.x,
      y: props.y,
      opacity: props.opacity,
    },
    ...nodes,
  );
}

// ----------------------------------------------------------------------------
// 6B. <CodeMorph> — Shiki Token-Diff Magic-Move Code Transitions
// ----------------------------------------------------------------------------
type PositionedCodeToken = {
  text: string;
  color: string;
  x: number;
  y: number;
  w: number;
  line: number;
};

type CodeSnapshotLayout = {
  tokens: PositionedCodeToken[];
  lineCount: number;
  contentW: number;
  contentH: number;
  insertedLines: Set<number>;
};

type MorphPairOp =
  | { kind: "keep"; a: PositionedCodeToken; b: PositionedCodeToken }
  | { kind: "remove"; a: PositionedCodeToken }
  | { kind: "insert"; b: PositionedCodeToken; order: number };

function layoutCodeSnapshot(
  code: string,
  lang: string,
  theme: string,
  fs: number,
  lh: number,
  gutterChars: number,
): CodeSnapshotLayout {
  const lines = tokenizeCode(code || "", lang, theme);
  const charW = fs * 0.602;
  const gutterW = gutterChars > 0 ? (gutterChars + 2) * charW : 0;
  const tokens: PositionedCodeToken[] = [];
  let maxRight = gutterW + charW * 8;

  for (let li = 0; li < lines.length; li++) {
    const ln = lines[li];
    let colX = gutterW;
    const y = li * lh;
    for (let ti = 0; ti < ln.tokens.length; ti++) {
      const raw = ln.tokens[ti].text;
      const color = ln.tokens[ti].color;
      // Split composite tokens into atomic words/symbols so unchanged identifiers morph cleanly.
      const sub = raw.match(/\s+|[A-Za-z0-9_$]+|[^\sA-Za-z0-9_$]/g) || [raw];
      for (let si = 0; si < sub.length; si++) {
        const piece = sub[si];
        const pw = piece.length * charW;
        if (!/^\s+$/.test(piece)) {
          tokens.push({ text: piece, color, x: colX, y, w: pw, line: li + 1 });
        }
        colX += pw;
      }
    }
    if (colX > maxRight) maxRight = colX;
  }

  return {
    tokens,
    lineCount: Math.max(1, lines.length),
    contentW: maxRight,
    contentH: Math.max(1, lines.length) * lh,
    insertedLines: new Set<number>(),
  };
}

function diffCodeSnapshots(a: CodeSnapshotLayout, b: CodeSnapshotLayout): { ops: MorphPairOp[]; addedLines: number[] } {
  const ta = a.tokens;
  const tb = b.tokens;
  const n = ta.length;
  const m = tb.length;
  const ops: MorphPairOp[] = [];
  const addedLineSet = new Set<number>();
  const keptBLine = new Set<number>();

  // Bounded LCS DP matrix (fast for typical 5..350 token code cards; greedy fallback if huge).
  if (n * m <= 160000) {
    const dp = new Int32Array((n + 1) * (m + 1));
    const stride = m + 1;
    for (let i = n - 1; i >= 0; i--) {
      for (let j = m - 1; j >= 0; j--) {
        if (ta[i].text === tb[j].text) {
          dp[i * stride + j] = dp[(i + 1) * stride + (j + 1)] + 1;
        } else {
          const d1 = dp[(i + 1) * stride + j];
          const d2 = dp[i * stride + (j + 1)];
          dp[i * stride + j] = d1 >= d2 ? d1 : d2;
        }
      }
    }
    let i = 0, j = 0, insOrder = 0;
    while (i < n && j < m) {
      if (ta[i].text === tb[j].text) {
        ops.push({ kind: "keep", a: ta[i], b: tb[j] });
        keptBLine.add(tb[j].line);
        i++; j++;
      } else if (dp[(i + 1) * stride + j] >= dp[i * stride + (j + 1)]) {
        ops.push({ kind: "remove", a: ta[i++] });
      } else {
        addedLineSet.add(tb[j].line);
        ops.push({ kind: "insert", b: tb[j++], order: insOrder++ });
      }
    }
    while (i < n) ops.push({ kind: "remove", a: ta[i++] });
    while (j < m) {
      addedLineSet.add(tb[j].line);
      ops.push({ kind: "insert", b: tb[j++], order: insOrder++ });
    }
  } else {
    let insOrder = 0;
    const limit = Math.min(n, m);
    for (let k = 0; k < limit; k++) {
      if (ta[k].text === tb[k].text) {
        ops.push({ kind: "keep", a: ta[k], b: tb[k] });
        keptBLine.add(tb[k].line);
      } else {
        ops.push({ kind: "remove", a: ta[k] });
        addedLineSet.add(tb[k].line);
        ops.push({ kind: "insert", b: tb[k], order: insOrder++ });
      }
    }
    for (let i = limit; i < n; i++) ops.push({ kind: "remove", a: ta[i] });
    for (let j = limit; j < m; j++) {
      addedLineSet.add(tb[j].line);
      ops.push({ kind: "insert", b: tb[j], order: insOrder++ });
    }
  }

  const pureAddedLines: number[] = [];
  addedLineSet.forEach((ln) => {
    if (!keptBLine.has(ln)) pureAddedLines.push(ln);
  });
  return { ops, addedLines: pureAddedLines };
}

export function CodeMorph(props: {
  steps: string[];
  lang?: string;
  theme?: string;
  step?: number | (() => number);
  at?: number[];
  spring?: { mass?: number; stiffness?: number; damping?: number };
  fontSize?: number;
  pad?: number;
  radius?: number;
  fill?: string;
  stroke?: string;
  title?: string;
  w?: number;
  h?: number;
  lineNumbers?: boolean;
  tl?: any;
  sfx?: boolean;
  x?: any;
  y?: any;
  opacity?: any;
  scale?: any;
  rotateX?: any;
  rotateY?: any;
  effect?: any;
}) {
  const rawSteps = Array.isArray(props.steps) && props.steps.length > 0 ? props.steps : [""];
  const lang = props.lang || "ts";
  const theme = props.theme || "vitesse-dark";
  const isLight = theme.includes("light");
  const fs = props.fontSize || 21;
  const lh = Math.round(fs * 1.54);
  const pad = props.pad ?? 26;
  const showLines = props.lineNumbers !== false;
  const headerH = props.title ? 42 : 0;

  if (props.tl && props.sfx !== false && Array.isArray(props.at)) {
    for (let i = 0; i < props.at.length; i++) {
      const t0 = Number(props.at[i]) || 0;
      props.tl.sfx("pop", { gain: 0.42, pitch: 1 + i * 0.08 }, t0);
      props.tl.sfx("key", { gain: 0.32, pitch: 1.06 }, t0 + 0.14);
    }
  }

  const snaps = rawSteps.map((code) => layoutCodeSnapshot(code, lang, theme, fs, lh, showLines ? 2 : 0));
  const diffs = [];
  let maxLines = 1;
  for (let i = 0; i < snaps.length; i++) {
    if (snaps[i].lineCount > maxLines) maxLines = snaps[i].lineCount;
    if (i + 1 < snaps.length) diffs.push(diffCodeSnapshots(snaps[i], snaps[i + 1]));
  }

  const springCfg = props.spring || { mass: 1, stiffness: 195, damping: 24 };
  const progress = () => resolveStepProgress(snaps.length, props.step, props.at, springCfg);

  const curW = () => {
    if (props.w) return props.w;
    const p = progress();
    const idx = Math.min(snaps.length - 1, Math.max(0, Math.floor(p)));
    const next = Math.min(snaps.length - 1, idx + 1);
    const u = clamp01Kit(p - idx);
    const w0 = snaps[idx].contentW + pad * 2;
    const w1 = snaps[next].contentW + pad * 2;
    return Math.max(320, w0 + (w1 - w0) * u);
  };

  const curH = () => {
    if (props.h) return props.h;
    const p = progress();
    const idx = Math.min(snaps.length - 1, Math.max(0, Math.floor(p)));
    const next = Math.min(snaps.length - 1, idx + 1);
    const u = clamp01Kit(p - idx);
    const h0 = snaps[idx].contentH + pad * 2 + headerH;
    const h1 = snaps[next].contentH + pad * 2 + headerH;
    return Math.max(120, h0 + (h1 - h0) * u);
  };

  const gutterCol = isLight ? "#94A3B8" : "#484F58";
  const bgFill = props.fill || (isLight ? "#FFFFFF" : "#0D1117");
  const borderCol = props.stroke || (isLight ? "#E2E8F0" : "#30363D");

  const children: any[] = [];

  if (props.title) {
    children.push(
      __jsx(
        Box,
        {
          pos: "absolute",
          y: () => -curH() * 0.5 + headerH * 0.5,
          w: curW,
          h: headerH,
          dir: "row",
          pad: [0, 18],
          gap: 8,
          align: "center",
          fill: isLight ? "#F1F5F9" : "#161B22",
        },
        __jsx(Vector, { circle: 5.5, fill: "#FF5F56" }),
        __jsx(Vector, { circle: 5.5, fill: "#FFBD2E" }),
        __jsx(Vector, { circle: 5.5, fill: "#27C93F" }),
        __jsx(Box, { w: 10 }),
        __jsx(Text, {
          text: props.title,
          size: 14,
          weight: 600,
          font: "JetBrains Mono",
          color: isLight ? "#475569" : "#94A3B8",
        }),
      ),
    );
  }

  // Insertion line highlight bars
  diffs.forEach((d, segIdx) => {
    d.addedLines.forEach((lnNo) => {
      const pulseOp = () => {
        const p = progress();
        if (p < segIdx + 0.15 || p > segIdx + 1.35) return 0;
        if (p <= segIdx + 0.85) return clamp01Kit((p - (segIdx + 0.15)) / 0.45) * 0.22;
        return Math.max(0, 1 - (p - (segIdx + 0.85)) / 0.5) * 0.22;
      };
      children.push(
        __jsx(Box, {
          pos: "absolute",
          x: 0,
          y: () => -curH() * 0.5 + headerH + pad + (lnNo - 0.5) * lh,
          w: () => Math.max(40, curW() - 16),
          h: lh - 2,
          radius: 6,
          fill: "#10B981",
          opacity: pulseOp,
        }),
      );
    });
  });

  // Gutter line numbers
  if (showLines) {
    const charW = fs * 0.602;
    for (let ln = 1; ln <= maxLines; ln++) {
      const lineIdx = ln;
      const lnOp = () => {
        const p = progress();
        const idx = Math.min(snaps.length - 1, Math.max(0, Math.floor(p)));
        const next = Math.min(snaps.length - 1, idx + 1);
        const u = clamp01Kit(p - idx);
        const vis0 = lineIdx <= snaps[idx].lineCount ? 1 : 0;
        const vis1 = lineIdx <= snaps[next].lineCount ? 1 : 0;
        return vis0 + (vis1 - vis0) * u;
      };
      children.push(
        __jsx(Text, {
          pos: "absolute",
          text: String(lineIdx).padStart(2, " "),
          size: fs,
          weight: 500,
          font: "JetBrains Mono",
          color: gutterCol,
          lineHeight: lh,
          x: () => -curW() * 0.5 + pad + charW,
          y: () => -curH() * 0.5 + headerH + pad + (lineIdx - 0.5) * lh,
          opacity: lnOp,
        }),
      );
    }
  }

  // Single-step static case
  if (snaps.length === 1) {
    snaps[0].tokens.forEach((tk) => {
      children.push(
        __jsx(Text, {
          pos: "absolute",
          text: tk.text,
          size: fs,
          weight: 500,
          font: "JetBrains Mono",
          color: tk.color,
          lineHeight: lh,
          x: () => -curW() * 0.5 + pad + tk.x + tk.w * 0.5,
          y: () => -curH() * 0.5 + headerH + pad + tk.y + lh * 0.5,
        }),
      );
    });
  } else {
    // Render each transition segment [segIdx, segIdx + 1] cleanly so zero duplicate tokens ever overlap.
    diffs.forEach((diff, segIdx) => {
      const isFirst = segIdx === 0;
      const isLast = segIdx === diffs.length - 1;
      const totalInserts = Math.max(1, diff.ops.filter((o) => o.kind === "insert").length);

      const inSeg = (p: number) => {
        if (isFirst && p < 0) return true;
        if (isLast && p >= segIdx) return true;
        return p >= segIdx && p < segIdx + 1;
      };

      diff.ops.forEach((op) => {
        if (op.kind === "keep") {
          children.push(
            __jsx(Text, {
              pos: "absolute",
              text: op.a.text,
              size: fs,
              weight: 500,
              font: "JetBrains Mono",
              lineHeight: lh,
              color: () => {
                const u = clamp01Kit(progress() - segIdx);
                return mixCssColor(op.a.color, op.b.color, u);
              },
              x: () => {
                const u = clamp01Kit(progress() - segIdx);
                const lx = op.a.x + (op.b.x - op.a.x) * u;
                return -curW() * 0.5 + pad + lx + op.a.w * 0.5;
              },
              y: () => {
                const u = clamp01Kit(progress() - segIdx);
                const ly = op.a.y + (op.b.y - op.a.y) * u;
                return -curH() * 0.5 + headerH + pad + ly + lh * 0.5;
              },
              opacity: () => (inSeg(progress()) ? 1 : 0),
            }),
          );
        } else if (op.kind === "remove") {
          children.push(
            __jsx(Text, {
              pos: "absolute",
              text: op.a.text,
              size: fs,
              weight: 500,
              font: "JetBrains Mono",
              color: op.a.color,
              lineHeight: lh,
              x: () => -curW() * 0.5 + pad + op.a.x + op.a.w * 0.5,
              y: () => {
                const u = clamp01Kit((progress() - segIdx) / 0.45);
                return -curH() * 0.5 + headerH + pad + op.a.y + lh * 0.5 - u * 6;
              },
              scale: () => 1 - 0.12 * clamp01Kit((progress() - segIdx) / 0.45),
              opacity: () => {
                const p = progress();
                if (!inSeg(p)) return 0;
                return 1 - clamp01Kit((p - segIdx) / 0.42);
              },
            }),
          );
        } else {
          const delay = 0.24 + (op.order / totalInserts) * 0.34;
          const span = Math.max(0.22, 1 - delay);
          children.push(
            __jsx(Text, {
              pos: "absolute",
              text: op.b.text,
              size: fs,
              weight: 500,
              font: "JetBrains Mono",
              color: op.b.color,
              lineHeight: lh,
              x: () => -curW() * 0.5 + pad + op.b.x + op.b.w * 0.5,
              y: () => {
                const u = ease.outCubic(clamp01Kit((progress() - segIdx - delay) / span));
                return -curH() * 0.5 + headerH + pad + op.b.y + lh * 0.5 + (1 - u) * 10;
              },
              scale: () => 0.92 + 0.08 * ease.outCubic(clamp01Kit((progress() - segIdx - delay) / span)),
              opacity: () => {
                const p = progress();
                if (!inSeg(p)) return 0;
                return ease.outCubic(clamp01Kit((p - segIdx - delay) / span));
              },
            }),
          );
        }
      });
    });
  }

  return __jsx(
    Box,
    {
      w: curW,
      h: curH,
      x: props.x,
      y: props.y,
      radius: props.radius ?? 16,
      fill: bgFill,
      stroke: borderCol,
      lineWidth: 1.5,
      clip: true,
      opacity: props.opacity,
      scale: props.scale,
      rotateX: props.rotateX,
      rotateY: props.rotateY,
      effect: props.effect ?? [fx.shadow({ blur: 28, color: "rgba(0,0,0,0.42)", offset: [0, 14] })],
    },
    ...children,
  );
}

// ----------------------------------------------------------------------------
// 6C. <CursorRig> — Biomechanical Minimum-Jerk macOS Pointer & Click Theater
// ----------------------------------------------------------------------------
const CURSOR_ARROW_D = "M 0 0 L 0 27 L 6.8 20.6 L 11.6 31.2 L 16.0 29.2 L 11.2 18.8 L 19.8 18.8 Z";
const CURSOR_POINTER_D = "M 6 0 C 7.6 0 8.8 1.3 8.8 3 L 8.8 12 L 18.5 12 C 20.5 12 22 13.6 22 15.6 L 21 25.5 C 20.6 29 17.8 31 14 31 L 7.5 31 C 4.2 31 1.8 28.8 0.8 25.6 L -2.2 17.5 C -2.8 16 -1.8 14.4 -0.2 14.4 C 0.9 14.4 1.9 15 2.5 16 L 3.2 17.2 L 3.2 3 C 3.2 1.3 4.4 0 6 0 Z";
const CURSOR_IBEAM_D = "M -5 0 L 5 0 M 0 0 L 0 28 M -5 28 L 5 28";

export interface CursorWaypoint {
  to: [number, number];
  at: number;
  dur?: number;
  arc?: number;
  cursor?: "arrow" | "pointer" | "ibeam";
  action?: "none" | "click" | "doubleClick" | "drag";
  dragTo?: [number, number];
  dragDur?: number;
}

export function CursorRig(props: {
  from?: [number, number];
  steps: CursorWaypoint[];
  size?: number;
  fill?: string;
  stroke?: string;
  accent?: string;
  tl?: any;
  sfx?: boolean;
  opacity?: any;
}) {
  const startPt: [number, number] = props.from || [540, 340];
  const steps = Array.isArray(props.steps) ? props.steps.slice().sort((a, b) => a.at - b.at) : [];
  const scaleMul = props.size ?? 1.0;
  const accent = props.accent || "#38BDF8";

  type ClickEvent = { at: number; x: number; y: number; double?: boolean };
  type DragEvent = { start: number; end: number; from: [number, number]; to: [number, number] };
  const clicks: ClickEvent[] = [];
  const drags: DragEvent[] = [];

  for (let i = 0; i < steps.length; i++) {
    const st = steps[i];
    const moveDur = Math.max(0.08, st.dur ?? 0.56);
    const arriveAt = st.at + moveDur;
    if (props.tl && props.sfx !== false && moveDur >= 0.35) {
      props.tl.sfx("whoosh", { gain: 0.22, pitch: 1.25 }, st.at + moveDur * 0.2);
    }
    if (st.action === "click" || st.action === "doubleClick") {
      clicks.push({ at: arriveAt + 0.03, x: st.to[0], y: st.to[1], double: st.action === "doubleClick" });
      if (props.tl && props.sfx !== false) {
        props.tl.sfx(st.action, { gain: 0.65 }, arriveAt + 0.03);
      }
    } else if (st.action === "drag" && Array.isArray(st.dragTo)) {
      const dd = Math.max(0.15, st.dragDur ?? 0.65);
      drags.push({ start: arriveAt + 0.05, end: arriveAt + 0.05 + dd, from: st.to, to: st.dragTo });
      if (props.tl && props.sfx !== false) {
        props.tl.sfx("click", { gain: 0.5, pitch: 0.92 }, arriveAt + 0.04);
        props.tl.sfx("pop", { gain: 0.38, pitch: 1.12 }, arriveAt + 0.05 + dd);
      }
    }
  }

  const evalCursorState = () => {
    const t = useTime();
    let cx = startPt[0];
    let cy = startPt[1];
    let mode: "arrow" | "pointer" | "ibeam" = "arrow";
    let bankDeg = 0;

    for (let i = 0; i < steps.length; i++) {
      const st = steps[i];
      const dur = Math.max(0.08, st.dur ?? 0.56);
      if (t < st.at) break;
      const p0: [number, number] = [cx, cy];
      const p1 = st.to;
      if (t <= st.at + dur) {
        const raw = clamp01Kit((t - st.at) / dur);
        const u = minJerk(raw);
        const dx = p1[0] - p0[0];
        const dy = p1[1] - p0[1];
        const dist = Math.hypot(dx, dy) || 1;
        const arc = st.arc ?? Math.min(44, dist * 0.12);
        const nx = -dy / dist;
        const ny = dx / dist;
        const bulge = 4 * u * (1 - u) * arc;
        cx = p0[0] + dx * u + nx * bulge;
        cy = p0[1] + dy * u + ny * bulge;
        const vel = 30 * raw * raw * (1 - raw) * (1 - raw);
        bankDeg = clamp01Kit(dist / 500) * (dx >= 0 ? 1 : -1) * vel * 3.2;
        if (st.cursor && raw > 0.65) mode = st.cursor;
        break;
      }
      cx = p1[0];
      cy = p1[1];
      if (st.cursor) mode = st.cursor;
      if (st.action === "drag" && Array.isArray(st.dragTo)) {
        const dStart = st.at + dur + 0.05;
        const dd = Math.max(0.15, st.dragDur ?? 0.65);
        if (t > dStart) {
          const du = minJerk(clamp01Kit((t - dStart) / dd));
          cx = p1[0] + (st.dragTo[0] - p1[0]) * du;
          cy = p1[1] + (st.dragTo[1] - p1[1]) * du;
          if (t <= dStart + dd) break;
        }
      }
    }

    let press = 0;
    for (let i = 0; i < clicks.length; i++) {
      const dt = t - clicks[i].at;
      if (dt >= 0 && dt <= 0.16) {
        press = Math.max(press, Math.sin((dt / 0.16) * Math.PI));
      }
      if (clicks[i].double) {
        const dt2 = t - (clicks[i].at + 0.09);
        if (dt2 >= 0 && dt2 <= 0.16) {
          press = Math.max(press, Math.sin((dt2 / 0.16) * Math.PI));
        }
      }
    }
    for (let i = 0; i < drags.length; i++) {
      if (t >= drags[i].start && t <= drags[i].end) press = Math.max(press, 0.8);
    }

    return { cx, cy, mode, bankDeg, press };
  };

  const dragOverlays = drags.map((dr) => {
    const active = () => {
      const t = useTime();
      return t >= dr.start && t <= dr.end + 0.28;
    };
    const rectMetrics = () => {
      const t = useTime();
      const u = minJerk(clamp01Kit((t - dr.start) / Math.max(0.05, dr.end - dr.start)));
      const ex = dr.from[0] + (dr.to[0] - dr.from[0]) * u;
      const ey = dr.from[1] + (dr.to[1] - dr.from[1]) * u;
      return {
        x: (dr.from[0] + ex) * 0.5,
        y: (dr.from[1] + ey) * 0.5,
        w: Math.max(4, Math.abs(ex - dr.from[0])),
        h: Math.max(4, Math.abs(ey - dr.from[1])),
      };
    };
    return __jsx(Box, {
      pos: "absolute",
      x: () => rectMetrics().x,
      y: () => rectMetrics().y,
      w: () => rectMetrics().w,
      h: () => rectMetrics().h,
      radius: 6,
      fill: "rgba(56,189,248,0.16)",
      stroke: accent,
      lineWidth: 1.8,
      opacity: () => {
        if (!active()) return 0;
        const t = useTime();
        if (t <= dr.end) return 1;
        return Math.max(0, 1 - (t - dr.end) / 0.28);
      },
    });
  });

  const rippleNodes: any[] = [];
  clicks.forEach((cl) => {
    const pulses = cl.double ? [cl.at, cl.at + 0.09] : [cl.at];
    pulses.forEach((t0) => {
      const ripProg = () => clamp01Kit((useTime() - t0) / 0.42);
      rippleNodes.push(
        __jsx(Vector, {
          pos: "absolute",
          x: cl.x,
          y: cl.y,
          circle: () => 8 + ease.outCubic(ripProg()) * 36 * scaleMul,
          stroke: accent,
          width: () => 3 * (1 - ripProg()),
          opacity: () => {
            const dt = useTime() - t0;
            if (dt < 0 || dt > 0.42) return 0;
            return (1 - ripProg()) * 0.9;
          },
        }),
      );
    });
  });

  return __jsx(
    Box,
    { pos: "absolute", opacity: props.opacity },
    ...dragOverlays,
    ...rippleNodes,
    __jsx(
      Box,
      {
        pos: "absolute",
        x: () => evalCursorState().cx,
        y: () => evalCursorState().cy,
        rotate: () => evalCursorState().bankDeg,
        scale: () => scaleMul * (1 - 0.16 * evalCursorState().press),
        effect: [fx.shadow({ blur: 14, color: "rgba(0,0,0,0.45)", offset: [0, 5] })],
      },
      __jsx(Vector, {
        pos: "absolute",
        d: CURSOR_ARROW_D,
        fill: props.fill || "#0F172A",
        stroke: props.stroke || "#FFFFFF",
        width: 2.2,
        strokeFirst: true,
        join: "round",
        opacity: () => (evalCursorState().mode === "arrow" ? 1 : 0),
      }),
      __jsx(Vector, {
        pos: "absolute",
        d: CURSOR_POINTER_D,
        fill: props.stroke || "#FFFFFF",
        stroke: props.fill || "#0F172A",
        width: 2.0,
        join: "round",
        opacity: () => (evalCursorState().mode === "pointer" ? 1 : 0),
      }),
      __jsx(Vector, {
        pos: "absolute",
        d: CURSOR_IBEAM_D,
        stroke: accent,
        width: 2.6,
        cap: "round",
        opacity: () => (evalCursorState().mode === "ibeam" ? 1 : 0),
      }),
    ),
  );
}

// ----------------------------------------------------------------------------
// 6D. <StageCamera> — 2.5D Optical Perspective, Keyframed Shots & Rack Focus
// ----------------------------------------------------------------------------
export interface CameraShot {
  at: number;
  x?: number;
  y?: number;
  zoom?: number;
  rotate?: number;
  tiltX?: number;
  tiltY?: number;
  dofBlur?: number;
}

export function StageCamera(props: {
  x?: number | (() => number);
  y?: number | (() => number);
  zoom?: number | (() => number);
  rotate?: number | (() => number);
  tiltX?: number | (() => number);
  tiltY?: number | (() => number);
  perspective?: number;
  dofBlur?: number | (() => number);
  vignette?: number | (() => number);
  grain?: number | (() => number);
  shots?: CameraShot[];
  spring?: { mass?: number; stiffness?: number; damping?: number };
  children?: any;
}, ...children: any[]) {
  const stage = useStage();
  const kids = children.length > 0 ? children : (props.children ? [props.children] : []);
  const shots = Array.isArray(props.shots) ? props.shots.slice().sort((a, b) => a.at - b.at) : null;
  const sp = props.spring || { mass: 1.1, stiffness: 145, damping: 22 };

  const sampleShotProp = (key: keyof CameraShot, fallback: number): number => {
    if (!shots || shots.length === 0) return fallback;
    const t = useTime();
    let valCur = Number(shots[0][key] ?? fallback);
    for (let i = 1; i < shots.length; i++) {
      const dt = t - shots[i].at;
      if (dt <= 0) break;
      const target = Number(shots[i][key] ?? valCur);
      const u = evalSpringUnit(dt, sp);
      valCur = valCur + (target - valCur) * u;
    }
    return valCur;
  };

  const zoom = () => (props.zoom !== undefined ? Number(rv(props.zoom)) || 1 : sampleShotProp("zoom", 1));
  const panX = () => (props.x !== undefined ? Number(rv(props.x)) || 0 : sampleShotProp("x", 0));
  const panY = () => (props.y !== undefined ? Number(rv(props.y)) || 0 : sampleShotProp("y", 0));
  const rotZ = () => (props.rotate !== undefined ? Number(rv(props.rotate)) || 0 : sampleShotProp("rotate", 0));
  const tiltX = () => (props.tiltX !== undefined ? Number(rv(props.tiltX)) || 0 : sampleShotProp("tiltX", 0));
  const tiltY = () => (props.tiltY !== undefined ? Number(rv(props.tiltY)) || 0 : sampleShotProp("tiltY", 0));
  const dof = () => (props.dofBlur !== undefined ? Number(rv(props.dofBlur)) || 0 : sampleShotProp("dofBlur", 0));

  const outerFx = () => {
    const list: any[] = [];
    const b = dof();
    if (b > 0.35) list.push(fx.blur(b));
    const g = props.grain !== undefined ? Number(rv(props.grain)) || 0 : 0;
    if (g > 0.001) list.push(fx.grain(g));
    const v = props.vignette !== undefined ? Number(rv(props.vignette)) || 0 : 0;
    if (v > 0.005) list.push(fx.vignette(v));
    return list;
  };

  return __jsx(
    Box,
    { w: stage.width, h: stage.height, clip: true, effect: outerFx },
    __jsx(
      Box,
      {
        w: stage.width,
        h: stage.height,
        x: () => -panX() * zoom(),
        y: () => -panY() * zoom(),
        scale: zoom,
        rotate: () => -rotZ(),
        rotateX: tiltX,
        rotateY: tiltY,
        perspective: props.perspective ?? 1250,
      },
      ...kids,
    ),
  );
}

// ----------------------------------------------------------------------------
// 6E. <MorphSurface> — Shared-Layout Spring FLIP Multi-State Surface
// ----------------------------------------------------------------------------
export interface SurfaceStateSpec {
  id?: string;
  x?: number;
  y?: number;
  w: number;
  h: number;
  radius?: number;
  fill?: string;
  stroke?: string;
  rotateX?: number;
  rotateY?: number;
  scale?: number;
  render?: () => any;
}

export function MorphSurface(props: {
  states: SurfaceStateSpec[];
  state?: number | (() => number);
  at?: number[];
  spring?: { mass?: number; stiffness?: number; damping?: number };
  glass?: boolean | { blur?: number; tint?: string; sheen?: number };
  tl?: any;
  sfx?: boolean;
  opacity?: any;
}) {
  const states = Array.isArray(props.states) && props.states.length > 0
    ? props.states
    : [{ w: 320, h: 80, radius: 40, fill: "#0F172A" }];
  const sp = props.spring || { mass: 1, stiffness: 210, damping: 23 };

  if (props.tl && props.sfx !== false && Array.isArray(props.at)) {
    for (let i = 0; i < props.at.length; i++) {
      props.tl.sfx("pop", { gain: 0.45, pitch: 0.95 + i * 0.1 }, Number(props.at[i]) || 0);
    }
  }

  const prog = () => resolveStepProgress(states.length, props.state, props.at, sp);

  const interpNum = (getter: (s: SurfaceStateSpec) => number) => () => {
    const p = prog();
    const i0 = Math.min(states.length - 1, Math.max(0, Math.floor(p)));
    const i1 = Math.min(states.length - 1, i0 + 1);
    const u = p - i0;
    const v0 = getter(states[i0]);
    const v1 = getter(states[i1]);
    return v0 + (v1 - v0) * u;
  };

  const interpColor = (getter: (s: SurfaceStateSpec) => string) => () => {
    const p = prog();
    const i0 = Math.min(states.length - 1, Math.max(0, Math.floor(p)));
    const i1 = Math.min(states.length - 1, i0 + 1);
    return mixCssColor(getter(states[i0]), getter(states[i1]), clamp01Kit(p - i0));
  };

  const effects: any[] = [];
  if (props.glass) {
    const gOpts = typeof props.glass === "object" ? props.glass : {};
    effects.push(fx.glass(gOpts));
  }
  effects.push(fx.shadow({ blur: 28, color: "rgba(0,0,0,0.40)", offset: [0, 12] }));

  const stateLayers = states.map((st, idx) => {
    if (typeof st.render !== "function") return null;
    const layerOpacity = () => {
      const dist = Math.abs(prog() - idx);
      if (dist >= 0.85) return 0;
      return ease.outCubic(clamp01Kit(1 - dist / 0.85));
    };
    const layerScale = () => {
      const dist = prog() - idx;
      return 1 - Math.min(0.12, Math.abs(dist) * 0.08);
    };
    return __jsx(
      Box,
      {
        pos: "absolute",
        w: st.w,
        h: st.h,
        align: "center",
        justify: "center",
        opacity: layerOpacity,
        scale: layerScale,
      },
      st.render(),
    );
  }).filter(Boolean);

  return __jsx(
    Box,
    {
      pos: "absolute",
      x: interpNum((s) => s.x ?? 0),
      y: interpNum((s) => s.y ?? 0),
      w: interpNum((s) => s.w),
      h: interpNum((s) => s.h),
      radius: interpNum((s) => s.radius ?? 20),
      scale: interpNum((s) => s.scale ?? 1),
      rotateX: interpNum((s) => s.rotateX ?? 0),
      rotateY: interpNum((s) => s.rotateY ?? 0),
      fill: interpColor((s) => s.fill || (props.glass ? "rgba(15,23,42,0.38)" : "#111827")),
      stroke: interpColor((s) => s.stroke || "#334155"),
      lineWidth: 1.5,
      clip: true,
      align: "center",
      justify: "center",
      opacity: props.opacity,
      effect: effects,
    },
    ...stateLayers,
  );
}
