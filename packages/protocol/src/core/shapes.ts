import type { SliceBundle, SliceKind } from "./shapes.gen";

export * from "./shapes.gen";

/** Each slice kind's payload, as pushed by the server: the generated SliceBundle without its seq. */
export type SliceMap = Readonly<Omit<SliceBundle, "seq">>;

// A slice kind added in Rust without a field in SliceBundle, or the reverse, fails here.
const _everyKindHasASlice: [Exclude<SliceKind, keyof SliceMap>, Exclude<keyof SliceMap, SliceKind>] extends [never, never] ? true : never = true;
void _everyKindHasASlice;

/** Every endpoint is a POST at its op, named as in api.ts. */
export const pathOf = (op: string) => "/api/v1/" + op.replaceAll(".", "/");
