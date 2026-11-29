/**
 * Callbacks handed to a rich editor's plugins (`captureKeys`, `handlePaste`) and node views (`addNodeView`)
 * stay rooted in nsh's native hook table for as long as any copy of the editor's session lives, and the
 * mounted `<RichEditor>` view holds one until it is dropped. A callback that closes over a component's
 * props reaches the parent's scope and its elements, so the view is never dropped and every visit of a
 * page leaks its editors and views. `wrap` hands the editor a forwarder that forgets the real function
 * on `release()` (call it in the field's `cleanup`), which breaks that cycle.
 */
export interface EditorCallbackRelease {
  /** A forwarder to `fn` that returns `idle` once released. */
  wrap<A extends unknown[], R>(fn: (...args: A) => R, idle: R): (...args: A) => R;
  /** Forgets every wrapped function. */
  release(): void;
}

export function createEditorCallbackRelease(): EditorCallbackRelease {
  const releases: (() => void)[] = [];
  return {
    wrap: (fn, idle) => forwarder(fn, idle, releases),
    release: () => {
      for (const release of releases.splice(0)) release();
    },
  };
}

// Module level, so the forwarder closes over `target` and `idle` only, never the caller's scope.
function forwarder<A extends unknown[], R>(fn: (...args: A) => R, idle: R, releases: (() => void)[]): (...args: A) => R {
  let target: ((...args: A) => R) | undefined = fn;
  releases.push(() => {
    target = undefined;
  });
  return (...args) => (target === undefined ? idle : target(...args));
}
