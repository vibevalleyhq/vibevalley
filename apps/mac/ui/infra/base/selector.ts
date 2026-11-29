import { effect, signal, untracked, type Signal } from "nsh";

/**
 * Solid's `createSelector`: `isSelected(key)` is true while `source()` equals `key`, and a change of `source` wakes
 * only the readers of the old and the new key, not every row that asks. Rows read it once per binding; a focused cell
 * or a hovered drop target moving across a 1 000-row table then touches two rows instead of all of them.
 *
 * Call it in a component or effect: the effect that follows `source` lives as long as that owner. Key signals are made
 * on first read and kept, so keys should be stable ids (a row id, `${row}:${col}`), not values made per render.
 */
export function createSelector<K>(source: () => K | undefined): (key: K) => boolean {
  const flags = new Map<K, Signal<boolean>>();
  let current = untracked(source);
  effect(() => {
    const next = source();
    if (Object.is(next, current)) return;
    const previous = current;
    current = next;
    if (previous !== undefined) flags.get(previous)?.set(false);
    if (next !== undefined) flags.get(next)?.set(true);
  });
  return (key) => {
    let flag = flags.get(key);
    if (flag === undefined) {
      flag = signal(Object.is(current, key));
      flags.set(key, flag);
    }
    return flag();
  };
}
