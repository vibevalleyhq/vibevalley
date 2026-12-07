import { context, effect, keymap, type Accessor } from "nsh";

const alwaysActive: Accessor<boolean> = () => true;

/**
 * Whether the subtree is on screen. A route the router keeps alive while another one shows provides `false`, so the
 * clocks and intervals inside it (`useNow`, `useInterval`) stop and its shortcuts come off until it shows again.
 * Outside such a route it is always `true`.
 */
export const ActivityContext = context<Accessor<boolean>>(alwaysActive);

export const useActive = (): Accessor<boolean> => ActivityContext();

/** True when the current reactive scope is not inside a `keepAlive` activity boundary (e.g. root `Shell`, modals, unit tests). */
export const isAlwaysActive = (active: Accessor<boolean>): boolean => active === alwaysActive;

type Bind = typeof keymap.bind;

/**
 * nsh runs the newest binding of a keystroke whether or not its view shows, so a hidden kept-alive page bound after
 * the shown one would take its keys. Every binding made under an activity scope is therefore bound only while the
 * scope is active, and bound anew (as the newest) when it shows again; bindings elsewhere go straight to nsh.
 */
function scopeKeymapToActivity(): void {
  const raw: Bind = keymap.bind.bind(keymap);
  const scoped = (...args: Parameters<Bind>): (() => void) => {
    const active = ActivityContext();
    if (active === alwaysActive) return Reflect.apply(raw, keymap, args);
    let removed = false;
    let off: (() => void) | undefined;
    effect(() => {
      if (removed || !active()) return;
      off = Reflect.apply(raw, keymap, args);
      return () => {
        off?.();
        off = undefined;
      };
    });
    return () => {
      removed = true;
      off?.();
      off = undefined;
    };
  };
  Object.defineProperty(keymap, "bind", { value: scoped, configurable: true, writable: true });
}

scopeKeymapToActivity();
