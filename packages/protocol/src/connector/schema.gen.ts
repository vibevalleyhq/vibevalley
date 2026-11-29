// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const ConnectorID = z.enum(T.ConnectorIDValues) satisfies Codec<T.ConnectorID>;
export const ConnectorState = z.enum(T.ConnectorStateValues) satisfies Codec<T.ConnectorState>;
