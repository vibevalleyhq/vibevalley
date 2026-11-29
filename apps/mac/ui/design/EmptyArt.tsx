import { Canvas, colorScheme, Path2D, type CanvasRenderingContext2D } from "nsh";

import { t } from "@vibevalley/i18n";
import type { NoteType } from "@vibevalley/protocol";

import { mix, tone } from "./tone";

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

/** Handcrafted Papertrails cardstock composition for empty issue lists and grouped boards. */
export function IssueBoardArt(props: { readonly class?: string | undefined }) {
  return (
    <Canvas
      accessible
      role="image"
      accessibilityLabel={t("web.issue.new.title")}
      class={`h-24 w-38 shrink-0 ${props.class ?? ""}`}
      draw={(cx) => {
        void colorScheme();
        const page = tone("page");
        const side = tone("side");
        const line = tone("line");
        const ink = tone("ink");
        const accent = tone("accent");
        const wheat = tone("wheat");
        const leaf = tone("leaf");

        drawDotMat(cx, 12, 12, 13, 8, 10, mix("line", 0.55));

        const backCard = roundedRectPath(18, 22, 92, 58, 9);
        cx.fillStyle = mix("wheat", 0.14);
        cx.fill(backCard);
        cx.setLineDash([4, 3]);
        cx.lineWidth = 1.25;
        cx.strokeStyle = mix("wheat", 0.55);
        cx.stroke(backCard);
        cx.setLineDash([]);

        const shadowCard = roundedRectPath(36, 17, 94, 64, 9);
        cx.fillStyle = mix("ink", 0.06);
        cx.fill(shadowCard);

        const mainCard = foldedCardPath(32, 12, 94, 64, 9, 13);
        cx.fillStyle = page;
        cx.fill(mainCard);
        cx.lineWidth = 1.25;
        cx.strokeStyle = line;
        cx.stroke(mainCard);

        const ear = new Path2D("M113,12 L113,25 L126,25 Z");
        cx.fillStyle = side;
        cx.fill(ear);
        cx.strokeStyle = line;
        cx.stroke(ear);

        cx.lineWidth = 1.6;
        cx.strokeStyle = accent;
        cx.beginPath();
        cx.arc(47, 29, 5.5, 0, Math.PI * 2);
        cx.stroke();

        drawFillBar(cx, 58, 26, 36, 4.5, mix("ink", 0.65));
        drawFillBar(cx, 42, 42, 68, 3.5, mix("line", 0.9));
        drawFillBar(cx, 42, 51, 52, 3.5, mix("line", 0.65));
        drawFillBar(cx, 42, 61, 24, 5, mix("water", 0.25));

        cx.fillStyle = mix("wheat", 0.25);
        cx.fill(roundedRectPath(70, 61, 30, 5, 2.5));
        void ink;
        void wheat;

        cx.fillStyle = page;
        cx.beginPath();
        cx.arc(124, 68, 12, 0, Math.PI * 2);
        cx.fill();
        cx.fillStyle = leaf;
        cx.beginPath();
        cx.arc(124, 68, 9.5, 0, Math.PI * 2);
        cx.fill();
        cx.lineWidth = 1.8;
        cx.lineCap = "round";
        cx.lineJoin = "round";
        cx.strokeStyle = page;
        cx.stroke(new Path2D("M119.5,68 L122.5,71.2 L128.8,64.8"));
      }}
    />
  );
}

export type EmptyLaneArtKind = "backlog" | "todo" | "in_progress" | "in_review" | "done" | "canceled" | "filtered";

/** Compact Papertrails cardstock slot illustration tailored to each Kanban lane or filtered state. */
export function LaneSlotArt(props: { readonly lane: EmptyLaneArtKind; readonly class?: string | undefined }) {
  return (
    <Canvas
      accessible
      role="image"
      accessibilityLabel={props.lane}
      class={`h-15 w-27 shrink-0 ${props.class ?? ""}`}
      draw={(cx) => {
        void colorScheme();
        const lane = props.lane;
        const page = tone("page");
        const side = tone("side");
        const line = tone("line");
        const accent = tone("accent");
        const water = tone("water");
        const wheat = tone("wheat");
        const leaf = tone("leaf");
        const muted = tone("muted");

        const slot = roundedRectPath(8, 6, 92, 48, 8);
        cx.fillStyle = side;
        cx.fill(slot);
        cx.setLineDash([4, 3]);
        cx.lineWidth = 1.1;
        cx.strokeStyle = mix("line", 0.85);
        cx.stroke(slot);
        cx.setLineDash([]);

        if (lane === "filtered") {
          cx.lineWidth = 1.6;
          cx.strokeStyle = muted;
          cx.beginPath();
          cx.arc(50, 27, 9, 0, Math.PI * 2);
          cx.stroke();
          cx.lineCap = "round";
          cx.stroke(new Path2D("M56.5,33.5 L63,40 M45,27 L55,27"));
          return;
        }

        const mini = roundedRectPath(19, 13, 70, 34, 6);
        cx.fillStyle = page;
        cx.fill(mini);
        cx.lineWidth = 1.1;
        cx.strokeStyle = line;
        cx.stroke(mini);

        if (lane === "backlog") {
          drawFillBar(cx, 27, 21, 34, 3.5, mix("ink", 0.45));
          drawFillBar(cx, 27, 29, 48, 3, mix("line", 0.85));
          drawFillBar(cx, 27, 36, 22, 3, mix("wheat", 0.45));
        } else if (lane === "todo") {
          cx.lineWidth = 1.5;
          cx.strokeStyle = accent;
          cx.beginPath();
          cx.arc(31, 25, 4.5, 0, Math.PI * 2);
          cx.stroke();
          drawFillBar(cx, 40, 23, 38, 4, mix("ink", 0.6));
          drawFillBar(cx, 26, 35, 28, 3, mix("accent", 0.35));
        } else if (lane === "in_progress") {
          cx.lineWidth = 1.5;
          cx.strokeStyle = water;
          cx.beginPath();
          cx.arc(31, 25, 4.5, 0, Math.PI * 2);
          cx.stroke();
          cx.fillStyle = water;
          cx.fill(new Path2D("M31,25 L31,20.5 A4.5,4.5 0 0 1 31,29.5 Z"));
          drawFillBar(cx, 40, 23, 38, 4, mix("water", 0.45));
          drawFillBar(cx, 26, 35, 44, 3, mix("water", 0.25));
        } else if (lane === "in_review") {
          drawFillBar(cx, 26, 21, 32, 3.5, mix("leaf", 0.55));
          drawFillBar(cx, 26, 29, 44, 3.5, mix("wheat", 0.55));
          cx.fillStyle = wheat;
          cx.beginPath();
          cx.arc(78, 25, 4, 0, Math.PI * 2);
          cx.fill();
        } else if (lane === "done") {
          cx.fillStyle = leaf;
          cx.beginPath();
          cx.arc(31, 30, 6, 0, Math.PI * 2);
          cx.fill();
          cx.lineWidth = 1.4;
          cx.lineCap = "round";
          cx.lineJoin = "round";
          cx.strokeStyle = page;
          cx.stroke(new Path2D("M28.2,30 L30.2,32 L34,27.8"));
          drawFillBar(cx, 42, 24, 36, 3.5, mix("ink", 0.45));
          drawFillBar(cx, 42, 32, 24, 3, mix("leaf", 0.4));
        } else {
          cx.lineWidth = 1.4;
          cx.lineCap = "round";
          cx.strokeStyle = muted;
          cx.stroke(new Path2D("M28,26 L34,32 M34,26 L28,32"));
          drawFillBar(cx, 42, 27.5, 34, 3, mix("line", 0.85));
        }
      }}
    />
  );
}

/** Layered Papertrails 3+1 note primitives illustration (Block Doc, Base table, Canvas stickies, Media reel). */
export function NoteStudioArt(props: { readonly focus?: NoteType | undefined; readonly class?: string | undefined }) {
  return (
    <Canvas
      accessible
      role="image"
      accessibilityLabel={t("web.library.content.title")}
      class={`h-24 w-39 shrink-0 ${props.class ?? ""}`}
      draw={(cx) => {
        void colorScheme();
        const focus = props.focus;
        const page = tone("page");
        const side = tone("side");
        const line = tone("line");
        const accent = tone("accent");
        const water = tone("water");
        const wheat = tone("wheat");
        const leaf = tone("leaf");

        drawDotMat(cx, 12, 12, 14, 8, 10, mix("line", 0.5));

        const leftSheet = roundedRectPath(12, 22, 48, 60, 7);
        cx.fillStyle = focus === "canvas" ? mix("wheat", 0.28) : mix("wheat", 0.16);
        cx.fill(leftSheet);
        cx.lineWidth = 1.15;
        cx.strokeStyle = focus === "canvas" ? wheat : mix("wheat", 0.5);
        cx.stroke(leftSheet);
        drawFillBar(cx, 20, 34, 24, 3.5, mix("wheat", 0.7));
        drawFillBar(cx, 20, 42, 18, 3, mix("ink", 0.25));

        const rightSheet = roundedRectPath(96, 22, 48, 60, 7);
        cx.fillStyle = focus === "base" ? mix("water", 0.24) : mix("water", 0.12);
        cx.fill(rightSheet);
        cx.lineWidth = 1.15;
        cx.strokeStyle = focus === "base" ? water : mix("water", 0.45);
        cx.stroke(rightSheet);
        drawFillBar(cx, 104, 33, 30, 3.5, mix("water", 0.65));
        drawFillBar(cx, 104, 42, 14, 3, mix("line", 0.9));
        drawFillBar(cx, 122, 42, 12, 3, mix("leaf", 0.55));
        drawFillBar(cx, 104, 50, 14, 3, mix("line", 0.8));
        drawFillBar(cx, 122, 50, 12, 3, mix("line", 0.65));

        const shadow = roundedRectPath(44, 15, 68, 70, 8);
        cx.fillStyle = mix("ink", 0.06);
        cx.fill(shadow);

        const center = foldedCardPath(40, 11, 68, 70, 8, 12);
        cx.fillStyle = page;
        cx.fill(center);
        cx.lineWidth = 1.25;
        cx.strokeStyle = focus !== undefined ? accent : line;
        cx.stroke(center);

        const ear = new Path2D("M96,11 L96,23 L108,23 Z");
        cx.fillStyle = side;
        cx.fill(ear);
        cx.strokeStyle = line;
        cx.stroke(ear);

        if (focus === "media") {
          const frame = roundedRectPath(50, 26, 48, 28, 5);
          cx.fillStyle = mix("accent", 0.14);
          cx.fill(frame);
          cx.fillStyle = accent;
          cx.fill(new Path2D("M70,34 L81,40 L70,46 Z"));
          drawFillBar(cx, 50, 62, 48, 3.5, mix("line", 0.9));
          drawFillBar(cx, 50, 62, 22, 3.5, wheat);
        } else if (focus === "base") {
          drawFillBar(cx, 50, 24, 44, 4, accent);
          drawFillBar(cx, 50, 35, 18, 4, mix("ink", 0.45));
          drawFillBar(cx, 72, 35, 22, 4, mix("water", 0.45));
          drawFillBar(cx, 50, 45, 18, 4, mix("line", 0.8));
          drawFillBar(cx, 72, 45, 22, 4, mix("leaf", 0.45));
          drawFillBar(cx, 50, 55, 18, 4, mix("line", 0.8));
          drawFillBar(cx, 72, 55, 22, 4, mix("wheat", 0.45));
        } else if (focus === "canvas") {
          const nodeA = roundedRectPath(48, 26, 22, 15, 4);
          const nodeB = roundedRectPath(76, 46, 22, 15, 4);
          cx.fillStyle = mix("leaf", 0.25);
          cx.fill(nodeA);
          cx.strokeStyle = leaf;
          cx.stroke(nodeA);
          cx.fillStyle = mix("water", 0.22);
          cx.fill(nodeB);
          cx.strokeStyle = water;
          cx.stroke(nodeB);
          cx.lineWidth = 1.4;
          cx.strokeStyle = accent;
          cx.stroke(new Path2D("M70,34 C78,34 78,42 84,46"));
        } else {
          drawFillBar(cx, 50, 24, 34, 4.5, accent);
          drawFillBar(cx, 50, 35, 48, 3.5, mix("ink", 0.35));
          drawFillBar(cx, 50, 44, 42, 3.5, mix("line", 0.9));
          drawFillBar(cx, 50, 53, 46, 3.5, mix("line", 0.75));
          const check = roundedRectPath(50, 62, 8, 8, 2);
          cx.fillStyle = leaf;
          cx.fill(check);
          drawFillBar(cx, 62, 64, 28, 3.5, mix("ink", 0.55));
        }
      }}
    />
  );
}

/** Tactile cardstock + loupe illustration when filters/search return no items. */
export function FilterEmptyArt(props: { readonly class?: string | undefined }) {
  return (
    <Canvas
      accessible
      role="image"
      accessibilityLabel={t("web.library.nothingShown")}
      class={`h-19.5 w-30 shrink-0 ${props.class ?? ""}`}
      draw={(cx) => {
        void colorScheme();
        const page = tone("page");
        const side = tone("side");
        const line = tone("line");
        const accent = tone("accent");
        const muted = tone("muted");

        drawDotMat(cx, 12, 10, 10, 6, 10, mix("line", 0.45));

        const card = roundedRectPath(18, 14, 72, 50, 8);
        cx.fillStyle = page;
        cx.fill(card);
        cx.setLineDash([4, 3]);
        cx.lineWidth = 1.2;
        cx.strokeStyle = line;
        cx.stroke(card);
        cx.setLineDash([]);

        drawFillBar(cx, 28, 26, 36, 4, mix("line", 0.85));
        drawFillBar(cx, 28, 35, 48, 3.5, mix("line", 0.6));
        drawFillBar(cx, 28, 44, 28, 3.5, mix("line", 0.6));

        cx.fillStyle = side;
        cx.beginPath();
        cx.arc(82, 46, 16, 0, Math.PI * 2);
        cx.fill();
        cx.lineWidth = 2;
        cx.strokeStyle = accent;
        cx.beginPath();
        cx.arc(82, 46, 12.5, 0, Math.PI * 2);
        cx.stroke();

        cx.lineCap = "round";
        cx.lineWidth = 2.6;
        cx.strokeStyle = muted;
        cx.stroke(new Path2D("M91.5,55.5 L101,65"));
      }}
    />
  );
}

/** Papertrails standalone macOS app window illustration for empty installed-apps view. */
export function AppletEmptyArt(props: { readonly class?: string | undefined }) {
  return (
    <Canvas
      accessible
      role="image"
      accessibilityLabel={t("web.library.content.installedApps")}
      class={`h-20.5 w-32 shrink-0 ${props.class ?? ""}`}
      draw={(cx) => {
        void colorScheme();
        const page = tone("page");
        const side = tone("side");
        const line = tone("line");
        const accent = tone("accent");
        const berry = tone("berry");
        const wheat = tone("wheat");
        const leaf = tone("leaf");

        const win = roundedRectPath(16, 10, 96, 62, 9);
        cx.fillStyle = page;
        cx.fill(win);
        cx.lineWidth = 1.25;
        cx.strokeStyle = line;
        cx.stroke(win);

        const bar = roundedRectPath(17, 11, 94, 16, 8);
        cx.fillStyle = side;
        cx.fill(bar);

        cx.fillStyle = berry;
        cx.beginPath();
        cx.arc(28, 19, 2.5, 0, Math.PI * 2);
        cx.fill();
        cx.fillStyle = wheat;
        cx.beginPath();
        cx.arc(36, 19, 2.5, 0, Math.PI * 2);
        cx.fill();
        cx.fillStyle = leaf;
        cx.beginPath();
        cx.arc(44, 19, 2.5, 0, Math.PI * 2);
        cx.fill();

        const inner = roundedRectPath(28, 35, 72, 28, 6);
        cx.fillStyle = mix("accent", 0.12);
        cx.fill(inner);
        cx.setLineDash([4, 3]);
        cx.lineWidth = 1.1;
        cx.strokeStyle = mix("accent", 0.55);
        cx.stroke(inner);
        cx.setLineDash([]);

        drawFillBar(cx, 38, 43, 36, 4, accent);
        drawFillBar(cx, 38, 52, 50, 3, mix("ink", 0.35));
      }}
    />
  );
}

/** Pushpin board illustration when no notes or media items are pinned yet. */
export function PinboardEmptyArt(props: { readonly class?: string | undefined }) {
  return (
    <Canvas
      accessible
      role="image"
      accessibilityLabel={t("web.library.content.pinned")}
      class={`h-19.5 w-30 shrink-0 ${props.class ?? ""}`}
      draw={(cx) => {
        void colorScheme();
        const page = tone("page");
        const line = tone("line");
        const wheat = tone("wheat");

        const board = roundedRectPath(14, 10, 92, 58, 8);
        cx.fillStyle = mix("wheat", 0.1);
        cx.fill(board);
        cx.setLineDash([4, 3]);
        cx.lineWidth = 1.2;
        cx.strokeStyle = mix("wheat", 0.5);
        cx.stroke(board);
        cx.setLineDash([]);

        const card = roundedRectPath(28, 22, 64, 36, 6);
        cx.fillStyle = page;
        cx.fill(card);
        cx.lineWidth = 1.15;
        cx.strokeStyle = line;
        cx.stroke(card);

        drawFillBar(cx, 38, 36, 40, 3.5, mix("ink", 0.45));
        drawFillBar(cx, 38, 44, 28, 3, mix("line", 0.85));

        cx.fillStyle = wheat;
        cx.beginPath();
        cx.arc(60, 20, 5.5, 0, Math.PI * 2);
        cx.fill();
        cx.fillStyle = page;
        cx.beginPath();
        cx.arc(58.5, 18.5, 1.5, 0, Math.PI * 2);
        cx.fill();
      }}
    />
  );
}
