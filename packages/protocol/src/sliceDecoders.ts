import type { z } from "zod";

import type { SliceKind, SliceMap } from "./core/shapes";
import { BoardSlice, CollabSlice, FarmFrame, InboxSlice, OpsSlice, SessionsSlice } from "./schema.gen";

export type SliceDecoderMap = { readonly [K in SliceKind]: z.ZodType<SliceMap[K]> };

/** Each slice's codec, by kind: the mapped type makes a kind added in Rust fail to compile until it is listed here. */
export const sliceDecoders: SliceDecoderMap = {
  board: BoardSlice,
  sessions: SessionsSlice,
  collab: CollabSlice,
  inbox: InboxSlice,
  ops: OpsSlice,
  farm: FarmFrame,
};
