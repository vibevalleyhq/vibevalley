import { cleanup, keymap } from "nsh";

import { onHostEvent } from "../../infra/bridge";
import { createEffect, createSignal } from "../../infra/solid";
import { playSound } from "../../infra/sound";

type Sound = Parameters<typeof playSound>[0];

export type PadButton = "left" | "right" | "up" | "down" | "a" | "b";
type Listener = (button: PadButton, down: boolean) => void;
const keys: Record<string, PadButton> = { left: "left", right: "right", up: "up", down: "down", x: "b", space: "a", enter: "a", z: "a" };
let current: Listener | undefined;

export function press(button: PadButton, down: boolean) {
  current?.(button, down);
}
export function usePad(listen: Listener) {
  current = listen;
  for (const [key, button] of Object.entries(keys)) {
    const repeat = button === "left" || button === "right" || button === "down";
    cleanup(keymap.bind(key, () => listen(button, true), { when: "notEditing", repeat }));
  }
  cleanup(
    onHostEvent("farm-key-up", (key) => {
      if (typeof key !== "string") return;
      const button = keys[key];
      if (button) listen(button, false);
    }),
  );
  cleanup(() => {
    if (current === listen) current = undefined;
  });
}
export function kept<T>(initial: T) {
  const [get, set] = createSignal(initial);
  return { get, use: () => [get, set] as const };
}
export function useTicks(on: () => boolean, tick: (ms: number) => void) {
  createEffect(on, (running) => {
    if (!running) return;
    let last: number | undefined;
    let id = requestAnimationFrame(function next(now) {
      if (last !== undefined) tick(now - last);
      last = now;
      id = requestAnimationFrame(next);
    });
    return () => cancelAnimationFrame(id);
  });
}

export interface ArcadeSessionOptions<S> {
  readonly game: ReturnType<typeof kept<S | undefined>>;
  readonly best: ReturnType<typeof kept<number>>;
  readonly create: (seed: number) => S;
  readonly isOver: (state: S) => boolean;
  readonly scoreOf: (state: S) => number;
  readonly overSound: Sound;
  readonly stepMs: (state: S) => number;
  readonly step: (state: S) => S;
  readonly onTransition?: ((prev: S | undefined, next: S) => void) | undefined;
  readonly onActiveInput: (button: Exclude<PadButton, "b">, state: S, resetElapsed: () => void) => void;
}

/** Shared LCD game loop for stepped handheld games (`BlocksGame`, `BugSnakeGame`): pause/resume, high-score, tick accumulator, and D-pad/A/B routing. */
export function useArcadeSession<S>(options: ArcadeSessionOptions<S>) {
  const [state, setState] = options.game.use();
  const [top, setTop] = options.best.use();
  const [playing, setPlaying] = createSignal(false);
  let since = 0;

  const resetElapsed = () => {
    since = 0;
  };

  const start = () => {
    setState(options.create(Math.floor(Math.random() * 2 ** 31)));
    since = 0;
    setPlaying(true);
    playSound("plant");
  };

  const apply = (next: S) => {
    const was = options.game.get();
    options.onTransition?.(was, next);
    if (options.isOver(next) && (was === undefined || !options.isOver(was))) {
      playSound(options.overSound);
      setPlaying(false);
      const nextScore = options.scoreOf(next);
      if (nextScore > options.best.get()) setTop(nextScore);
    }
    setState(next);
  };

  useTicks(
    () => {
      const cur = state();
      return playing() && cur !== undefined && !options.isOver(cur);
    },
    (ms) => {
      const now = options.game.get();
      if (now === undefined) return;
      since += ms;
      if (since >= options.stepMs(now)) {
        since = 0;
        apply(options.step(now));
      }
    },
  );

  usePad((button, down) => {
    if (!down) return;
    const now = options.game.get();
    if (now === undefined || options.isOver(now)) {
      if (button === "a") start();
      return;
    }
    if (!playing()) {
      if (button === "a") setPlaying(true);
      return;
    }
    if (button === "b") {
      setPlaying(false);
      return;
    }
    options.onActiveInput(button, now, resetElapsed);
  });

  return { state, setState, top, playing, apply };
}
