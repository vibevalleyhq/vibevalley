import { Canvas, colorScheme, Path2D, type CanvasRenderingContext2D } from "nsh";

import { t } from "@vibevalley/i18n";
import type { NoteType } from "@vibevalley/protocol";

import { mix, tone } from "./tone";

interface ArtPalette {
  readonly page: string;
  readonly side: string;
  readonly line: string;
  readonly ink: string;
  readonly muted: string;
  readonly accent: string;
  readonly water: string;
  readonly wheat: string;
  readonly leaf: string;
  readonly berry: string;
}

interface CardBox {
  readonly x: number;
  readonly y: number;
  readonly w: number;
  readonly h: number;
  readonly r: number;
}

function readPalette(): ArtPalette {
  void colorScheme();
  return {
    page: tone("page"),
    side: tone("side"),
    line: tone("line"),
    ink: tone("ink"),
    muted: tone("muted"),
    accent: tone("accent"),
    water: tone("water"),
    wheat: tone("wheat"),
    leaf: tone("leaf"),
    berry: tone("berry"),
  };
}

function roundedRectPath(x: number, y: number, w: number, h: number, r: number): Path2D {
  const rad = Math.max(0, Math.min(r, w / 2, h / 2));
  return new Path2D(
    `M${x + rad},${y} L${x + w - rad},${y} Q${x + w},${y} ${x + w},${y + rad} L${x + w},${y + h - rad} Q${x + w},${y + h} ${x + w - rad},${y + h} L${x + rad},${y + h} Q${x},${y + h} ${x},${y + h - rad} L${x},${y + rad} Q${x},${y} ${x + rad},${y} Z`,
  );
}

function foldedCardPath(x: number, y: number, w: number, h: number, r: number, fold: number): Path2D {
  const rad = Math.max(0, Math.min(r, w / 2, h / 2));
  return new Path2D(
    `M${x + rad},${y} L${x + w - fold},${y} L${x + w},${y + fold} L${x + w},${y + h - rad} Q${x + w},${y + h} ${x + w - rad},${y + h} L${x + rad},${y + h} Q${x},${y + h} ${x},${y + h - rad} L${x},${y + rad} Q${x},${y} ${x + rad},${y} Z`,
  );
}

function drawDotMat(cx: CanvasRenderingContext2D, x0: number, y0: number, cols: number, rows: number, step: number, dotColor: string) {
  cx.fillStyle = dotColor;
  for (let r = 0; r < rows; r += 1) {
    for (let c = 0; c < cols; c += 1) {
      cx.beginPath();
      cx.arc(x0 + c * step, y0 + r * step, 1, 0, Math.PI * 2);
      cx.fill();
    }
  }
}

function drawFillBar(cx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, color: string) {
  cx.fillStyle = color;
  cx.fill(roundedRectPath(x, y, w, h, h / 2));
}

function drawCard(
  cx: CanvasRenderingContext2D,
  box: CardBox,
  opts: { readonly fill: string; readonly stroke?: string | undefined; readonly lineWidth?: number | undefined; readonly dashed?: boolean | undefined },
) {
  const path = roundedRectPath(box.x, box.y, box.w, box.h, box.r);
  cx.fillStyle = opts.fill;
  cx.fill(path);
  if (opts.stroke !== undefined) {
    if (opts.dashed === true) cx.setLineDash([4, 3]);
    cx.lineWidth = opts.lineWidth ?? 1.2;
    cx.strokeStyle = opts.stroke;
    cx.stroke(path);
    if (opts.dashed === true) cx.setLineDash([]);
  }
}

function drawFoldedCard(cx: CanvasRenderingContext2D, box: CardBox, fold: number, p: ArtPalette, borderColor: string) {
  drawCard(cx, { x: box.x + 4, y: box.y + 4, w: box.w, h: box.h, r: box.r }, { fill: mix("ink", 0.06) });
  const card = foldedCardPath(box.x, box.y, box.w, box.h, box.r, fold);
  cx.fillStyle = p.page;
  cx.fill(card);
  cx.lineWidth = 1.25;
  cx.strokeStyle = borderColor;
  cx.stroke(card);

  const earX = box.x + box.w - fold;
  const ear = new Path2D(`M${earX},${box.y} L${earX},${box.y + fold} L${box.x + box.w},${box.y + fold} Z`);
  cx.fillStyle = p.side;
  cx.fill(ear);
  cx.strokeStyle = p.line;
  cx.stroke(ear);
}

function drawCircle(
  cx: CanvasRenderingContext2D,
  x: number,
  y: number,
  r: number,
  opts: { readonly fill?: string | undefined; readonly stroke?: string | undefined; readonly lineWidth?: number | undefined },
) {
  cx.beginPath();
  cx.arc(x, y, r, 0, Math.PI * 2);
  if (opts.fill !== undefined) {
    cx.fillStyle = opts.fill;
    cx.fill();
  }
  if (opts.stroke !== undefined) {
    cx.lineWidth = opts.lineWidth ?? 1.5;
    cx.strokeStyle = opts.stroke;
    cx.stroke();
  }
}

function drawStrokePath(cx: CanvasRenderingContext2D, d: string, color: string, lineWidth: number) {
  cx.lineWidth = lineWidth;
  cx.lineCap = "round";
  cx.lineJoin = "round";
  cx.strokeStyle = color;
  cx.stroke(new Path2D(d));
}

function EmptyArtCanvas(props: {
  readonly label: string;
  readonly sizeClass: string;
  readonly class?: string | undefined;
  readonly paint: (cx: CanvasRenderingContext2D, p: ArtPalette) => void;
}) {
  return (
    <Canvas
      accessible
      role="image"
      accessibilityLabel={props.label}
      class={`${props.sizeClass} shrink-0 ${props.class ?? ""}`}
      draw={(cx) => props.paint(cx, readPalette())}
    />
  );
}

/** Handcrafted Papertrails cardstock composition for empty issue lists and grouped boards. */
export function IssueBoardArt(props: { readonly class?: string | undefined }) {
  return (
    <EmptyArtCanvas
      label={t("web.issue.new.title")}
      sizeClass="h-24 w-38"
      class={props.class}
      paint={(cx, p) => {
        drawDotMat(cx, 12, 12, 13, 8, 10, mix("line", 0.55));
        drawCard(cx, { x: 18, y: 22, w: 92, h: 58, r: 9 }, { fill: mix("wheat", 0.14), stroke: mix("wheat", 0.55), lineWidth: 1.25, dashed: true });
        drawFoldedCard(cx, { x: 32, y: 12, w: 94, h: 64, r: 9 }, 13, p, p.line);
        drawCircle(cx, 47, 29, 5.5, { stroke: p.accent, lineWidth: 1.6 });
        drawFillBar(cx, 58, 26, 36, 4.5, mix("ink", 0.65));
        drawFillBar(cx, 42, 42, 68, 3.5, mix("line", 0.9));
        drawFillBar(cx, 42, 51, 52, 3.5, mix("line", 0.65));
        drawFillBar(cx, 42, 61, 24, 5, mix("water", 0.25));
        drawFillBar(cx, 70, 61, 30, 5, mix("wheat", 0.25));
        drawCircle(cx, 124, 68, 12, { fill: p.page });
        drawCircle(cx, 124, 68, 9.5, { fill: p.leaf });
        drawStrokePath(cx, "M119.5,68 L122.5,71.2 L128.8,64.8", p.page, 1.8);
      }}
    />
  );
}

export type EmptyLaneArtKind = "backlog" | "todo" | "in_progress" | "in_review" | "done" | "canceled" | "filtered";

/** Compact Papertrails cardstock slot illustration tailored to each Kanban lane or filtered state. */
export function LaneSlotArt(props: { readonly lane: EmptyLaneArtKind; readonly class?: string | undefined }) {
  return (
    <EmptyArtCanvas
      label={props.lane}
      sizeClass="h-15 w-27"
      class={props.class}
      paint={(cx, p) => {
        const lane = props.lane;
        drawCard(cx, { x: 8, y: 6, w: 92, h: 48, r: 8 }, { fill: p.side, stroke: mix("line", 0.85), lineWidth: 1.1, dashed: true });
        if (lane === "filtered") {
          drawCircle(cx, 50, 27, 9, { stroke: p.muted, lineWidth: 1.6 });
          drawStrokePath(cx, "M56.5,33.5 L63,40 M45,27 L55,27", p.muted, 1.6);
          return;
        }
        drawCard(cx, { x: 19, y: 13, w: 70, h: 34, r: 6 }, { fill: p.page, stroke: p.line, lineWidth: 1.1 });
        switch (lane) {
          case "backlog":
            drawFillBar(cx, 27, 21, 34, 3.5, mix("ink", 0.45));
            drawFillBar(cx, 27, 29, 48, 3, mix("line", 0.85));
            drawFillBar(cx, 27, 36, 22, 3, mix("wheat", 0.45));
            break;
          case "todo":
            drawCircle(cx, 31, 25, 4.5, { stroke: p.accent, lineWidth: 1.5 });
            drawFillBar(cx, 40, 23, 38, 4, mix("ink", 0.6));
            drawFillBar(cx, 26, 35, 28, 3, mix("accent", 0.35));
            break;
          case "in_progress":
            drawCircle(cx, 31, 25, 4.5, { stroke: p.water, lineWidth: 1.5 });
            cx.fillStyle = p.water;
            cx.fill(new Path2D("M31,25 L31,20.5 A4.5,4.5 0 0 1 31,29.5 Z"));
            drawFillBar(cx, 40, 23, 38, 4, mix("water", 0.45));
            drawFillBar(cx, 26, 35, 44, 3, mix("water", 0.25));
            break;
          case "in_review":
            drawFillBar(cx, 26, 21, 32, 3.5, mix("leaf", 0.55));
            drawFillBar(cx, 26, 29, 44, 3.5, mix("wheat", 0.55));
            drawCircle(cx, 78, 25, 4, { fill: p.wheat });
            break;
          case "done":
            drawCircle(cx, 31, 30, 6, { fill: p.leaf });
            drawStrokePath(cx, "M28.2,30 L30.2,32 L34,27.8", p.page, 1.4);
            drawFillBar(cx, 42, 24, 36, 3.5, mix("ink", 0.45));
            drawFillBar(cx, 42, 32, 24, 3, mix("leaf", 0.4));
            break;
          case "canceled":
            drawStrokePath(cx, "M28,26 L34,32 M34,26 L28,32", p.muted, 1.4);
            drawFillBar(cx, 42, 27.5, 34, 3, mix("line", 0.85));
            break;
        }
      }}
    />
  );
}

/** Layered Papertrails 3+1 note primitives illustration (Block Doc, Base table, Canvas stickies, Media reel). */
export function NoteStudioArt(props: { readonly focus?: NoteType | undefined; readonly class?: string | undefined }) {
  return (
    <EmptyArtCanvas
      label={t("web.library.content.title")}
      sizeClass="h-24 w-39"
      class={props.class}
      paint={(cx, p) => {
        const focus = props.focus;
        drawDotMat(cx, 12, 12, 14, 8, 10, mix("line", 0.5));

        drawCard(
          cx,
          { x: 12, y: 22, w: 48, h: 60, r: 7 },
          { fill: focus === "canvas" ? mix("wheat", 0.28) : mix("wheat", 0.16), stroke: focus === "canvas" ? p.wheat : mix("wheat", 0.5), lineWidth: 1.15 },
        );
        drawFillBar(cx, 20, 34, 24, 3.5, mix("wheat", 0.7));
        drawFillBar(cx, 20, 42, 18, 3, mix("ink", 0.25));

        drawCard(
          cx,
          { x: 96, y: 22, w: 48, h: 60, r: 7 },
          { fill: focus === "base" ? mix("water", 0.24) : mix("water", 0.12), stroke: focus === "base" ? p.water : mix("water", 0.45), lineWidth: 1.15 },
        );
        drawFillBar(cx, 104, 33, 30, 3.5, mix("water", 0.65));
        drawFillBar(cx, 104, 42, 14, 3, mix("line", 0.9));
        drawFillBar(cx, 122, 42, 12, 3, mix("leaf", 0.55));
        drawFillBar(cx, 104, 50, 14, 3, mix("line", 0.8));
        drawFillBar(cx, 122, 50, 12, 3, mix("line", 0.65));

        drawFoldedCard(cx, { x: 40, y: 11, w: 68, h: 70, r: 8 }, 12, p, focus !== undefined ? p.accent : p.line);

        if (focus === "media") {
          drawCard(cx, { x: 50, y: 26, w: 48, h: 28, r: 5 }, { fill: mix("accent", 0.14) });
          cx.fillStyle = p.accent;
          cx.fill(new Path2D("M70,34 L81,40 L70,46 Z"));
          drawFillBar(cx, 50, 62, 48, 3.5, mix("line", 0.9));
          drawFillBar(cx, 50, 62, 22, 3.5, p.wheat);
        } else if (focus === "base") {
          drawFillBar(cx, 50, 24, 44, 4, p.accent);
          for (const [y, rightFill] of [
            [35, mix("water", 0.45)],
            [45, mix("leaf", 0.45)],
            [55, mix("wheat", 0.45)],
          ] as const) {
            drawFillBar(cx, 50, y, 18, 4, y === 35 ? mix("ink", 0.45) : mix("line", 0.8));
            drawFillBar(cx, 72, y, 22, 4, rightFill);
          }
        } else if (focus === "canvas") {
          drawCard(cx, { x: 48, y: 26, w: 22, h: 15, r: 4 }, { fill: mix("leaf", 0.25), stroke: p.leaf });
          drawCard(cx, { x: 76, y: 46, w: 22, h: 15, r: 4 }, { fill: mix("water", 0.22), stroke: p.water });
          drawStrokePath(cx, "M70,34 C78,34 78,42 84,46", p.accent, 1.4);
        } else {
          drawFillBar(cx, 50, 24, 34, 4.5, p.accent);
          drawFillBar(cx, 50, 35, 48, 3.5, mix("ink", 0.35));
          drawFillBar(cx, 50, 44, 42, 3.5, mix("line", 0.9));
          drawFillBar(cx, 50, 53, 46, 3.5, mix("line", 0.75));
          drawCard(cx, { x: 50, y: 62, w: 8, h: 8, r: 2 }, { fill: p.leaf });
          drawFillBar(cx, 62, 64, 28, 3.5, mix("ink", 0.55));
        }
      }}
    />
  );
}

/** Tactile cardstock + loupe illustration when filters/search return no items. */
export function FilterEmptyArt(props: { readonly class?: string | undefined }) {
  return (
    <EmptyArtCanvas
      label={t("web.library.nothingShown")}
      sizeClass="h-19.5 w-30"
      class={props.class}
      paint={(cx, p) => {
        drawDotMat(cx, 12, 10, 10, 6, 10, mix("line", 0.45));
        drawCard(cx, { x: 18, y: 14, w: 72, h: 50, r: 8 }, { fill: p.page, stroke: p.line, dashed: true });
        drawFillBar(cx, 28, 26, 36, 4, mix("line", 0.85));
        drawFillBar(cx, 28, 35, 48, 3.5, mix("line", 0.6));
        drawFillBar(cx, 28, 44, 28, 3.5, mix("line", 0.6));
        drawCircle(cx, 82, 46, 16, { fill: p.side });
        drawCircle(cx, 82, 46, 12.5, { stroke: p.accent, lineWidth: 2 });
        drawStrokePath(cx, "M91.5,55.5 L101,65", p.muted, 2.6);
      }}
    />
  );
}

/** Papertrails standalone macOS app window illustration for empty installed-apps view. */
export function AppletEmptyArt(props: { readonly class?: string | undefined }) {
  return (
    <EmptyArtCanvas
      label={t("web.library.content.installedApps")}
      sizeClass="h-20.5 w-32"
      class={props.class}
      paint={(cx, p) => {
        drawCard(cx, { x: 16, y: 10, w: 96, h: 62, r: 9 }, { fill: p.page, stroke: p.line, lineWidth: 1.25 });
        drawCard(cx, { x: 17, y: 11, w: 94, h: 16, r: 8 }, { fill: p.side });
        for (const [x, fill] of [
          [28, p.berry],
          [36, p.wheat],
          [44, p.leaf],
        ] as const) {
          drawCircle(cx, x, 19, 2.5, { fill });
        }
        drawCard(cx, { x: 28, y: 35, w: 72, h: 28, r: 6 }, { fill: mix("accent", 0.12), stroke: mix("accent", 0.55), lineWidth: 1.1, dashed: true });
        drawFillBar(cx, 38, 43, 36, 4, p.accent);
        drawFillBar(cx, 38, 52, 50, 3, mix("ink", 0.35));
      }}
    />
  );
}

/** Pushpin board illustration when no notes or media items are pinned yet. */
export function PinboardEmptyArt(props: { readonly class?: string | undefined }) {
  return (
    <EmptyArtCanvas
      label={t("web.library.content.pinned")}
      sizeClass="h-19.5 w-30"
      class={props.class}
      paint={(cx, p) => {
        drawCard(cx, { x: 14, y: 10, w: 92, h: 58, r: 8 }, { fill: mix("wheat", 0.1), stroke: mix("wheat", 0.5), dashed: true });
        drawCard(cx, { x: 28, y: 22, w: 64, h: 36, r: 6 }, { fill: p.page, stroke: p.line, lineWidth: 1.15 });
        drawFillBar(cx, 38, 36, 40, 3.5, mix("ink", 0.45));
        drawFillBar(cx, 38, 44, 28, 3, mix("line", 0.85));
        drawCircle(cx, 60, 20, 5.5, { fill: p.wheat });
        drawCircle(cx, 58.5, 18.5, 1.5, { fill: p.page });
      }}
    />
  );
}
