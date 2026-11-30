// The link inside the app: the bridge to the Rust server (ui/bridge.ts). Entries that run in the app call `useBridge()`
// once before mounting; stories and tests set a link of their own.
import { call, onLive, subscribe, watchSlice } from "./bridge";
import { type Link, setLink } from "./transport";

const bridged: Link = {
  call: (op, payload, options) => call(op, payload ?? null, options),
  slice: watchSlice,
  live: onLive,
  subscribe,
};

export function useBridge(): void {
  setLink(bridged);
}
