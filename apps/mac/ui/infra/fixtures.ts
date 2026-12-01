// `responses` are read as crates/server/src/gateway/bridge/fake.rs reads them: change them there and here together.
import { type Op, type OpInput, type OpResult, type SliceBundle, type SliceKind, SliceKindValues } from "@vibevalley/protocol";

import type { Envelope, Link, SliceMap } from "./transport";

export type FixtureAnswer<O extends Op> = OpResult<O> extends undefined ? null : OpResult<O>;

export type FixtureResponse<O extends Op> =
  | FixtureAnswer<O>
  | Envelope<FixtureAnswer<O>>
  | ((payload: OpInput<O>) => FixtureAnswer<O> | Envelope<FixtureAnswer<O>>);

export type FixtureResponses = {
  [K in Op]?: FixtureResponse<K>;
};

function isEnvelope(value: unknown): value is Envelope {
  return typeof value === "object" && value !== null && "bizCode" in value && typeof value.bizCode === "number";
}

/** A link served from memory, as the bridge would serve it. `subscriptions`: the events each subscription (by name)
 * sends at once; it then stays open, as a quiet stream would. */
export function fixtureTransport(fixture: { state: SliceBundle; responses: FixtureResponses; subscriptions?: Record<string, readonly unknown[]> }): Link & {
  setState: (s: SliceBundle) => void;
  setSlice: <K extends SliceKind>(kind: K, data: SliceMap[K]) => void;
} {
  let state = fixture.state;
  const responseMap = new Map<string, unknown>(Object.entries(fixture.responses));
  const watchers = new Map<SliceKind, Set<(raw: unknown) => void>>(SliceKindValues.map((kind) => [kind, new Set()]));
  const watchersOf = (kind: SliceKind) => watchers.get(kind) ?? new Set();
  const notify = (kind: SliceKind) => {
    for (const watcher of [...watchersOf(kind)]) watcher(state[kind]);
  };

  return {
    call: (op, payload) => {
      const r = responseMap.get(op);
      // A function answers by the payload (a vault served in memory).
      // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- fixture response functions accept one payload argument
      const v = typeof r === "function" ? (r as (p: unknown) => unknown)(payload) : r;
      const envelope: Envelope =
        op === "health"
          ? { bizCode: 0, message: "ok", data: null }
          : !responseMap.has(op)
            ? { bizCode: 100005, message: `the fixture has no answer for ${op}` }
            : isEnvelope(v)
              ? v
              : { bizCode: 0, message: "ok", data: v };
      return Promise.resolve(envelope);
    },
    slice: (kind, listener) => {
      const set = watchersOf(kind);
      set.add(listener);
      queueMicrotask(() => set.has(listener) && listener(state[kind]));
      return () => void set.delete(listener);
    },
    live: () => () => {},
    subscribe: (name, _payload, on) => {
      let open = true;
      queueMicrotask(() => {
        for (const e of fixture.subscriptions?.[name] ?? []) if (open) on(e);
      });
      return () => {
        open = false;
      };
    },
    setState: (next) => {
      state = next;
      for (const kind of SliceKindValues) notify(kind);
    },
    setSlice: (kind, data) => {
      state = { ...state, [kind]: data };
      notify(kind);
    },
  };
}
