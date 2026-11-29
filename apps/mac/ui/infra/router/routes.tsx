import { computed, context, untracked, View, type Accessor, type JSX } from "nsh";

import { ActivityContext, useActive } from "../base/activity";
import { createMemo } from "../solid";
import { ScopedRouter, useLocation } from "./context";
import type { Location } from "./history";
import { emptyKeepAlive, type KeepAlive, showKept } from "./keepAlive";
import { ambiguousRoutes, compareRoutes, pathSegments, route, type RoutePath } from "./matching";

type Pattern = Pick<RoutePath, "path" | "segments" | "resolve">;
type ViewFn = () => JSX.Element;

export type RouteDefinition = {
  readonly meta?: Readonly<Record<string, string | boolean>>;
} & (
  | { readonly path: string | Pattern; readonly component: ViewFn; readonly layout?: never; readonly children?: never }
  | { readonly layout: ViewFn; readonly children: readonly RouteDefinition[]; readonly path?: never; readonly component?: never }
);

interface Branch {
  readonly pattern: Pattern;
  readonly chain: readonly RouteDefinition[];
}

function branchesOf(definitions: readonly RouteDefinition[], parents: readonly RouteDefinition[] = []): Branch[] {
  return definitions.flatMap((definition) => {
    const chain = [...parents, definition];
    return definition.layout
      ? branchesOf(definition.children, chain)
      : [{ pattern: typeof definition.path === "string" ? route(definition.path) : definition.path, chain }];
  });
}

const RoutesContext = context<Accessor<Branch | undefined>>(() => undefined);
const DepthContext = context(0);

export function useMatches(): Accessor<readonly RouteDefinition[]> {
  const branch = RoutesContext();
  return () => branch()?.chain ?? [];
}

export function Routes(props: { routes: readonly RouteDefinition[]; fallback: ViewFn; invalid: ViewFn }) {
  const branches = untracked(() => branchesOf(props.routes));
  const Fallback = untracked(() => props.fallback);
  const Invalid = untracked(() => props.invalid);
  for (const [index, branch] of branches.entries()) {
    for (const other of branches.slice(index + 1)) {
      if (ambiguousRoutes(branch.pattern, other.pattern)) throw new Error(`Ambiguous routes: ${branch.pattern.path}, ${other.pattern.path}`);
    }
  }
  branches.sort((a, b) => compareRoutes(a.pattern, b.pattern));
  const location = useLocation();
  const selected = createMemo<{ valid: boolean; branch: Branch | undefined }>(() => {
    const current = location();
    if (!pathSegments(current.pathname)) return { valid: false, branch: undefined };
    for (const candidate of branches) {
      const result = candidate.pattern.resolve(current.pathname, current.search);
      if (result !== "missing") return { valid: result === "matched", branch: result === "matched" ? candidate : undefined };
    }
    return { valid: true, branch: undefined };
  });
  const valid = () => selected().valid;
  const branch = createMemo(() => selected().branch);
  return (
    <RoutesContext.Provider value={branch}>
      <DepthContext.Provider value={0}>
        <If when={valid()} else={<Invalid />}>
          <If when={branch()} else={<Fallback />}>
            <Outlet />
          </If>
        </If>
      </DepthContext.Provider>
    </RoutesContext.Provider>
  );
}

/**
 * The matched route at this depth. With `keepAlive`, the last `keepAlive` routes shown whose `meta.keepAlive` is
 * `true` stay mounted while another shows: hidden, frozen at the place they were last shown at (their location and
 * matched branch stop following the address) and inactive (`useActive()` is `false`, so their clocks stop). Routes
 * without the flag (a redirect, a native surface) mount and unmount as before.
 */
export function Outlet(props: { keepAlive?: number }) {
  const branch = RoutesContext();
  const depth = DepthContext();
  const node = createMemo(() => branch()?.chain[depth]);
  const max = untracked(() => props.keepAlive ?? 0);
  if (max > 1) return <KeptOutlet branch={branch} depth={depth} node={node} max={max} />;
  const rows = () => {
    const n = node();
    return n ? [n] : [];
  };
  return (
    <Each of={rows()} key={(d) => d}>
      {(definition) => {
        const d = untracked(definition);
        const Page = d.layout ?? d.component;
        return (
          <DepthContext.Provider value={depth + 1}>
            <Page />
          </DepthContext.Provider>
        );
      }}
    </Each>
  );
}

function KeptOutlet(props: { branch: Accessor<Branch | undefined>; depth: number; node: Accessor<RouteDefinition | undefined>; max: number }) {
  const { branch, depth, node, max } = untracked(() => ({ branch: props.branch, depth: props.depth, node: props.node, max: props.max }));
  const location = useLocation();
  const parentActive = useActive();
  const kept = computed<KeepAlive<RouteDefinition>>((previous) => {
    const shown = node();
    const state = previous ?? emptyKeepAlive;
    return shown?.meta?.keepAlive === true ? showKept(state, shown, max) : state;
  });
  const rows = computed(() => {
    const shown = node();
    const mounted = kept().mounted;
    return shown === undefined || mounted.includes(shown) ? mounted : [...mounted, shown];
  });
  return (
    <Each of={rows()} key={(d) => d}>
      {(definition) => {
        const d = untracked(definition);
        const Page = d.layout ?? d.component;
        const shown = createMemo(() => node() === d);
        const active = createMemo(() => shown() && parentActive());
        const scopedBranch = computed<Branch | undefined>((previous) => (shown() ? branch() : previous));
        const scopedLocation = computed<Location>((previous) => (shown() || previous === undefined ? location() : previous));
        return (
          <ActivityContext.Provider value={active}>
            <ScopedRouter location={scopedLocation}>
              <RoutesContext.Provider value={scopedBranch}>
                <DepthContext.Provider value={depth + 1}>
                  <View class={shown() ? "min-h-0 min-w-0 flex-1" : "hidden"}>
                    <Page />
                  </View>
                </DepthContext.Provider>
              </RoutesContext.Provider>
            </ScopedRouter>
          </ActivityContext.Provider>
        );
      }}
    </Each>
  );
}
