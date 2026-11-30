/** The routes an outlet keeps mounted: `mounted` in the order they were first shown (so a switch never moves views), `recency` newest first. */
export interface KeepAlive<K> {
  readonly mounted: readonly K[];
  readonly recency: readonly K[];
}

export const emptyKeepAlive: KeepAlive<never> = { mounted: [], recency: [] };

/**
 * Shows `key`: it becomes the newest, and once more than `max` are kept the least recently shown ones are dropped.
 * Returns `state` itself when `key` is already the newest, so a navigation inside the shown route changes nothing.
 */
export function showKept<K>(state: KeepAlive<K>, key: K, max: number): KeepAlive<K> {
  if (state.recency[0] === key) return state;
  const ordered = [key, ...state.recency.filter((k) => k !== key)];
  const recency = ordered.slice(0, Math.max(1, max));
  const kept = new Set(recency);
  const mounted = state.mounted.filter((k) => kept.has(k));
  return { mounted: mounted.includes(key) ? mounted : [...mounted, key], recency };
}
