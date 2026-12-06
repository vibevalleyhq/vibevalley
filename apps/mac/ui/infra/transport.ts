import { BizCode, type Envelope, type Link, type SliceMap, trusted, type Transport } from "@vibevalley/protocol";

export type { Envelope, Link, SliceMap, Transport };

/** No server: every call fails as an unreachable one would, no frame comes. */
const offline: Link = {
  call: () => Promise.reject(new TypeError("no server")),
  slice: () => () => {},
  live: () => () => {},
  subscribe: (_name, _payload, _on, ended) => {
    queueMicrotask(() => ended({ bizCode: BizCode.ServiceUnavailable, message: "no server" }));
    return () => {};
  },
};

let currentLink: Link = offline;
let current: Transport = trusted(offline);
const changed = new Set<() => void>();

/** The typed transport over the current link; every link here is in-process or a fixture, so it is trusted. */
export const transport = (): Transport => current;

/** The raw link under the transport: only for host ops, which the contract does not type yet (#255 1c). */
export const link = (): Link => currentLink;

/** Swaps the link (at start-up: the bridge, or a story's fixtures). */
export function setLink(next: Link): void {
  currentLink = next;
  current = trusted(next);
  for (const fn of changed) fn();
}

export function onTransportChange(fn: () => void): () => void {
  changed.add(fn);
  return () => void changed.delete(fn);
}
