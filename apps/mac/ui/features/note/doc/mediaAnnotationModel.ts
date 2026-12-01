import {
  type DocBlock,
  type MediaAnnotation,
  type MediaAnnotationRect,
  type MediaAnnotationSeverity,
  MediaAnnotationSeverityValues,
  type MediaAnnotationStatus,
} from "@vibevalley/protocol";

import { walkBlocks } from "../../../infra/docBlocks";
import { coreBridge } from "../../../infra/rich";

export interface ContainedImageFrame {
  readonly offsetX: number;
  readonly offsetY: number;
  readonly width: number;
  readonly height: number;
}

export interface PixelRect {
  readonly left: number;
  readonly top: number;
  readonly width: number;
  readonly height: number;
}

export interface SeverityVisual {
  readonly severity: MediaAnnotationSeverity;
  readonly token: "berry" | "wheat" | "water" | "accent";
  readonly badgeBgClass: string;
  readonly badgeTextClass: string;
  readonly pillBgClass: string;
  readonly pillTextClass: string;
  readonly mixToken?: "water" | undefined;
}

export interface DocAnnotationRef {
  readonly blockId: string;
  readonly annotation: MediaAnnotation;
}

export interface DocAnnotationIndex {
  readonly byAnnotationId: ReadonlyMap<string, DocAnnotationRef>;
  readonly byBaseRowId: ReadonlyMap<string, DocAnnotationRef>;
}

export const ANNOTATION_SEVERITIES: readonly MediaAnnotationSeverity[] = MediaAnnotationSeverityValues;

const MIN_NORM_SIZE = 0.025;
const DEFAULT_PIN_SIZE = 0.06;
const CLICK_DRAG_THRESHOLD_PX = 8;

let annotationCounter = 0;

export function makeAnnotationId(prefix = "ann"): string {
  annotationCounter += 1;
  return `${prefix}_${Date.now().toString(36)}_${annotationCounter}`;
}

function clamp01(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(1, value));
}

/**
 * Fits a rect being drawn or dragged inside the image: it keeps its size while it moves and never shrinks below a
 * legible box. The server's `normalize_rect` clamps it again on save (see `storedAnnotationRect`).
 */
function fitDraggedRect(rect: MediaAnnotationRect): MediaAnnotationRect {
  const w = Math.max(MIN_NORM_SIZE, Math.min(1, Number.isFinite(rect.w) ? rect.w : DEFAULT_PIN_SIZE));
  const h = Math.max(MIN_NORM_SIZE, Math.min(1, Number.isFinite(rect.h) ? rect.h : DEFAULT_PIN_SIZE));
  const x = Math.max(0, Math.min(1 - w, Number.isFinite(rect.x) ? rect.x : 0));
  const y = Math.max(0, Math.min(1 - h, Number.isFinite(rect.y) ? rect.y : 0));
  return {
    x: Number(x.toFixed(4)),
    y: Number(y.toFixed(4)),
    w: Number(w.toFixed(4)),
    h: Number(h.toFixed(4)),
  };
}

/**
 * Computes the rendered image sub-box inside a container using `objectFit: "contain"`.
 * Guarantees normalized [0..1] coordinates stay pixel-locked across 1x/2x Retina, Lightbox zoom, and resizes.
 */
export function computeContainedImageFrame(
  containerWidth: number,
  containerHeight: number,
  naturalWidth?: number,
  naturalHeight?: number,
): ContainedImageFrame {
  const cw = Math.max(1, containerWidth);
  const ch = Math.max(1, containerHeight);
  if (naturalWidth === undefined || naturalHeight === undefined || naturalWidth <= 0 || naturalHeight <= 0) {
    return { offsetX: 0, offsetY: 0, width: cw, height: ch };
  }
  const scale = Math.min(cw / naturalWidth, ch / naturalHeight);
  const width = naturalWidth * scale;
  const height = naturalHeight * scale;
  return {
    offsetX: (cw - width) / 2,
    offsetY: (ch - height) / 2,
    width,
    height,
  };
}

/** Converts a normalized [0..1] rect to pixel coordinates inside the container. */
export function normalizedRectToPixels(rect: MediaAnnotationRect, frame: ContainedImageFrame): PixelRect {
  const safe = fitDraggedRect(rect);
  return {
    left: Math.round(frame.offsetX + safe.x * frame.width),
    top: Math.round(frame.offsetY + safe.y * frame.height),
    width: Math.max(18, Math.round(safe.w * frame.width)),
    height: Math.max(18, Math.round(safe.h * frame.height)),
  };
}

/** Converts two container-local drag points into a normalized [0..1] rect relative to the image frame. */
export function rectFromDragPoints(startX: number, startY: number, endX: number, endY: number, frame: ContainedImageFrame): MediaAnnotationRect {
  const dx = Math.abs(endX - startX);
  const dy = Math.abs(endY - startY);
  const fw = Math.max(1, frame.width);
  const fh = Math.max(1, frame.height);

  if (dx < CLICK_DRAG_THRESHOLD_PX && dy < CLICK_DRAG_THRESHOLD_PX) {
    const cx = clamp01((startX - frame.offsetX) / fw);
    const cy = clamp01((startY - frame.offsetY) / fh);
    return fitDraggedRect({
      x: cx - DEFAULT_PIN_SIZE / 2,
      y: cy - DEFAULT_PIN_SIZE / 2,
      w: DEFAULT_PIN_SIZE,
      h: DEFAULT_PIN_SIZE,
    });
  }

  const x0 = clamp01((Math.min(startX, endX) - frame.offsetX) / fw);
  const y0 = clamp01((Math.min(startY, endY) - frame.offsetY) / fh);
  const x1 = clamp01((Math.max(startX, endX) - frame.offsetX) / fw);
  const y1 = clamp01((Math.max(startY, endY) - frame.offsetY) / fh);

  return fitDraggedRect({
    x: x0,
    y: y0,
    w: Math.max(MIN_NORM_SIZE, x1 - x0),
    h: Math.max(MIN_NORM_SIZE, y1 - y0),
  });
}

/** Translates a normalized rect by a pixel delta within the contained image frame, clamped to [0..1]. */
export function translateNormalizedRect(rect: MediaAnnotationRect, dxPx: number, dyPx: number, frame: ContainedImageFrame): MediaAnnotationRect {
  const safe = fitDraggedRect(rect);
  const fw = Math.max(1, frame.width);
  const fh = Math.max(1, frame.height);
  return fitDraggedRect({
    x: safe.x + dxPx / fw,
    y: safe.y + dyPx / fh,
    w: safe.w,
    h: safe.h,
  });
}

function rectIntersectionArea(a: PixelRect, b: PixelRect): number {
  const x0 = Math.max(a.left, b.left);
  const y0 = Math.max(a.top, b.top);
  const x1 = Math.min(a.left + a.width, b.left + b.width);
  const y1 = Math.min(a.top + a.height, b.top + b.height);
  if (x1 <= x0 || y1 <= y0) return 0;
  return (x1 - x0) * (y1 - y0);
}

/** Computes a non-overlapping popover anchor inside the container beside the selected annotation rect. */
export function popoverPositionForRect(
  rectPx: PixelRect,
  containerWidth: number,
  containerHeight: number,
  popoverWidth = 264,
  popoverHeight = 168,
  avoidRects?: readonly PixelRect[],
): { readonly left: number; readonly top: number } {
  const pad = 8;
  const cw = Math.max(popoverWidth + pad * 2, containerWidth);
  const ch = Math.max(popoverHeight + pad * 2, containerHeight);
  const clampLeft = (l: number) => Math.max(pad, Math.min(cw - popoverWidth - pad, l));
  const clampTop = (t: number) => Math.max(pad, Math.min(ch - popoverHeight - pad, t));

  const rightSpace = cw - (rectPx.left + rectPx.width) - pad;
  const leftSpace = rectPx.left - pad;
  const bottomSpace = ch - (rectPx.top + rectPx.height) - pad;
  const topSpace = rectPx.top - pad;

  const candidates: { readonly left: number; readonly top: number; readonly fits: boolean }[] = [
    { left: rectPx.left + rectPx.width + pad, top: clampTop(rectPx.top), fits: rightSpace >= popoverWidth },
    { left: rectPx.left - popoverWidth - pad, top: clampTop(rectPx.top), fits: leftSpace >= popoverWidth },
    { left: clampLeft(rectPx.left), top: rectPx.top + rectPx.height + pad, fits: bottomSpace >= popoverHeight },
    { left: clampLeft(rectPx.left), top: rectPx.top - popoverHeight - pad, fits: topSpace >= popoverHeight },
  ];

  const obstacles = avoidRects && avoidRects.length > 0 ? avoidRects : [rectPx];
  let best: { readonly left: number; readonly top: number } | undefined;
  let bestScore = Number.POSITIVE_INFINITY;

  for (const cand of candidates) {
    if (!cand.fits) continue;
    const box: PixelRect = { left: cand.left, top: cand.top, width: popoverWidth, height: popoverHeight };
    let overlap = 0;
    for (const obs of obstacles) {
      overlap += rectIntersectionArea(box, obs);
    }
    if (overlap === 0) {
      return { left: Math.round(cand.left), top: Math.round(cand.top) };
    }
    if (overlap < bestScore) {
      bestScore = overlap;
      best = { left: cand.left, top: cand.top };
    }
  }

  if (best !== undefined) {
    return { left: Math.round(best.left), top: Math.round(best.top) };
  }

  return {
    left: Math.round(clampLeft(rectPx.left)),
    top: Math.round(clampTop(rectPx.top + rectPx.height + pad)),
  };
}

export function severityVisualOf(severity: MediaAnnotationSeverity): SeverityVisual {
  switch (severity) {
    case "p0":
      return {
        severity,
        token: "berry",
        badgeBgClass: "bg-berry",
        badgeTextClass: "text-paper",
        pillBgClass: "bg-bad-soft",
        pillTextClass: "text-berry",
      };
    case "p1":
      return {
        severity,
        token: "wheat",
        badgeBgClass: "bg-wheat",
        badgeTextClass: "text-bark-950",
        pillBgClass: "bg-warn-soft",
        pillTextClass: "text-warn-ink",
      };
    case "p2":
      return {
        severity,
        token: "water",
        badgeBgClass: "bg-water",
        badgeTextClass: "text-paper",
        pillBgClass: "",
        pillTextClass: "text-water",
        mixToken: "water",
      };
    case "ux":
      return {
        severity,
        token: "accent",
        badgeBgClass: "bg-accent",
        badgeTextClass: "text-paper",
        pillBgClass: "bg-ok-soft",
        pillTextClass: "text-ok-ink",
      };
  }
}

/** A stored annotation's rect clamped into the image as the server keeps it (Rust `normalize_rect`). */
export function storedAnnotationRect(rect: MediaAnnotationRect): MediaAnnotationRect {
  return coreBridge()?.normalizeAnnotationRect?.(rect) ?? rect;
}

/** The number a new annotation takes (Rust `next_annotation_number`). */
export function nextAnnotationNumber(annotations: readonly MediaAnnotation[]): number {
  return coreBridge()?.nextAnnotationNumber?.([...annotations]) ?? 1;
}

export function filterVisibleAnnotations<T extends { readonly status: MediaAnnotationStatus }>(
  annotations: readonly T[],
  showOverlay: boolean,
  unresolvedOnly: boolean,
): readonly T[] {
  if (!showOverlay) return [];
  if (!unresolvedOnly) return annotations;
  return annotations.filter((a) => a.status !== "resolved");
}

/** Builds O(1) lookup maps from annotation ID and linked Base row ID to owning block & annotation across a Doc. */
export function buildDocAnnotationIndex(blocks: readonly DocBlock[]): DocAnnotationIndex {
  const byAnnotationId = new Map<string, DocAnnotationRef>();
  const byBaseRowId = new Map<string, DocAnnotationRef>();

  walkBlocks(blocks, (block) => {
    if ((block.type === "media" || block.type === "compare") && block.annotations !== undefined) {
      for (const annotation of block.annotations) {
        const ref: DocAnnotationRef = { blockId: block.id, annotation };
        byAnnotationId.set(annotation.id, ref);
        if (annotation.baseRowId !== undefined && annotation.baseRowId !== "") {
          byBaseRowId.set(annotation.baseRowId, ref);
        }
      }
    }
  });

  return { byAnnotationId, byBaseRowId };
}
