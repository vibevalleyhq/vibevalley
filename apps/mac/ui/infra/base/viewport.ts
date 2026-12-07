import { computed, untracked, windowSize, type Accessor } from "nsh";

import { isAlwaysActive, useActive } from "./activity";

export interface ViewportSize {
  readonly width: number;
  readonly height: number;
}

/** Non-reactive point-in-time viewport read (for imperative event handlers / popup open positioning). */
export function readViewport(): ViewportSize {
  return untracked(windowSize);
}

/**
 * Activity-gated reactive viewport size.
 *
 * Inside a hidden `keepAlive` route (`!useActive()`), freezes the last seen viewport dimensions so
 * off-screen routes perform zero style/layout recomputation during window drag-resize, and snaps
 * immediately to the live viewport size on return.
 */
export function useViewport(): Accessor<ViewportSize> {
  const active = useActive();
  if (isAlwaysActive(active)) return windowSize;
  let frozen: ViewportSize | undefined;
  return computed(() => {
    if (!active()) {
      frozen ??= untracked(windowSize);
      return frozen;
    }
    const next = windowSize();
    frozen = next;
    return next;
  });
}

/** Threshold-memoized width check (`width >= minPx`), frozen while hidden in `keepAlive`. */
export function useMinWidth(minPx: number): Accessor<boolean> {
  const vp = useViewport();
  return computed(() => vp().width >= minPx);
}

/** Threshold-memoized width check (`width < maxPx`), frozen while hidden in `keepAlive`. */
export function useWidthBelow(maxPx: number): Accessor<boolean> {
  const vp = useViewport();
  return computed(() => vp().width < maxPx);
}

/** Threshold-memoized height check (`height < maxPx`), frozen while hidden in `keepAlive`. */
export function useHeightBelow(maxPx: number): Accessor<boolean> {
  const vp = useViewport();
  return computed(() => vp().height < maxPx);
}
