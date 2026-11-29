/** A callback that closes over a component's props keeps its view mounted and leaks it on every visit; `wrap` hands the editor a forwarder that `release()` empties, to be called in the field's cleanup. */
export interface EditorCallbackRelease {
  wrap<A extends unknown[], R>(fn: (...args: A) => R, idle: R): (...args: A) => R;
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
