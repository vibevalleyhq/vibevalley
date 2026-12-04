import { computed, effect, Image, PanResponder, signal, untracked, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";

import type { CompareAnnotationSide, CompareAnnotationTone, CompareImage } from "../compareModel";
import { fileUrl, useDesignHost } from "../host";

export type CompareMode = "side" | "slider";
export type OverlaySide = "before" | "after" | "single";
type SemanticToken = "berry" | "leaf" | "water";

export const SPLIT_PRESETS = [25, 50, 75] as const;

export function annotationToken(kind: CompareAnnotationTone | undefined): SemanticToken {
  switch (kind) {
    case "issue":
      return "berry";
    case "fixed":
      return "leaf";
    case "note":
    case undefined:
      return "water";
  }
}

export function sideLabel(side: CompareAnnotationSide | undefined): string {
  switch (side) {
    case "before":
      return t("web.base.compare.before");
    case "after":
      return t("web.base.compare.after");
    case "both":
    case undefined:
      return t("web.base.compare.sideBoth");
  }
}

function clamp(v: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, v));
}

export function defaultAnnotationRect(index: number): [number, number, number, number] {
  const row = index % 4;
  const col = Math.floor(index / 4) % 2;
  const x = Number((0.08 + col * 0.44).toFixed(2));
  const y = Number((0.1 + row * 0.2).toFixed(2));
  return [x, y, 0.36, 0.16];
}

export function useResolvedImage(image: () => CompareImage | undefined) {
  const file = useDesignHost().useAttachmentFile(() => image()?.attachment ?? "");
  const src = computed(() => {
    const img = image();
    if (!img) return undefined;
    if (img.url !== undefined && img.url !== "") return img.url;
    const f = file();
    return f ? fileUrl(f.path) : undefined;
  });
  const path = computed(() => file()?.path);
  return { src, path };
}

/** Tracks an image's decoded pixel size via `Image.getSize`, cancelling stale async loads. */
export function useImageNaturalSize(src: () => string | undefined) {
  const natural = signal<{ readonly src: string; readonly width: number; readonly height: number } | undefined>(undefined);
  effect(() => {
    const uri = src();
    if (!uri) {
      natural.set(undefined);
      return;
    }
    let active = true;
    void Image.getSize(uri).then(
      (sz) => active && natural.set({ src: uri, width: sz.width, height: sz.height }),
      () => active && natural.set(undefined),
    );
    return () => {
      active = false;
    };
  });
  return natural;
}

/** Shared horizontal split-stage pointer drag & layout measurement controller (0..100%). */
export function useSplitStageDrag(getSplit: () => number, onSplit: (percent: number) => void) {
  const stageWidth = signal(0);
  const stageHeight = signal(0);
  let stageRef: ViewRef | undefined;
  let stageLeft = 0;
  let stageSpan = 0;

  const emitAtX = (pageX: number) => {
    const w = stageSpan > 0 ? stageSpan : untracked(stageWidth);
    if (w <= 0) return;
    const next = Math.round(clamp((pageX - stageLeft) / w, 0, 1) * 100);
    if (next !== untracked(getSplit)) onSplit(next);
  };

  const refreshBounds = (after?: () => void) => {
    void stageRef?.measure().then(
      (measured) => {
        if (measured) {
          stageLeft = measured.pagePosition.x;
          stageSpan = measured.bounds.size.width;
          after?.();
        }
      },
      () => {},
    );
  };

  const pan = PanResponder.create({
    onStartShouldSetPanResponder: () => true,
    onMoveShouldSetPanResponder: () => true,
    onPanResponderGrant: (_e, g) => {
      if (stageSpan > 0) emitAtX(g.x0);
      refreshBounds(() => emitAtX(g.x0));
    },
    onPanResponderMove: (_e, g) => {
      emitAtX(g.moveX);
    },
  });

  return {
    stageWidth,
    stageHeight,
    panHandlers: pan.panHandlers,
    setRef: (ref: ViewRef | undefined) => {
      stageRef = ref;
    },
    onLayout: (e: { readonly bounds: { readonly size: { readonly width: number; readonly height: number } } }) => {
      stageWidth.set(e.bounds.size.width);
      stageHeight.set(e.bounds.size.height);
      refreshBounds();
    },
  };
}
