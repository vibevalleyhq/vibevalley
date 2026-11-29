// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const InboxKind = z.enum(T.InboxKindValues) satisfies Codec<T.InboxKind>;
