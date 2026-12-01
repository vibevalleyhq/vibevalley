import "../infra/polyfill";
import { expect, test } from "nsh/test";

import { endpoints } from "@vibevalley/protocol/api";
import { SliceBundle as SliceBundleSchema } from "@vibevalley/protocol/schema";

import { realNow } from "./fixedClock";
import { scenarios } from "./scenarios";
import { responses, state } from "./workbench";

// The fixture modules above have read the pinned clock; everything after them runs on the real one.
Date.now = realNow;

test("workbench fixture as JSON", () => {
  expect(state.board.issues.length).toBe(7);
  console.log(`@@state.json ${JSON.stringify(state)}`);
  // host.assetsDir is this checkout's absolute path and the app answers it natively; committing it would make the
  // file differ in every other checkout.
  const { "host.assetsDir": _checkoutPath, ...committed } = responses;
  console.log(`@@responses.json ${JSON.stringify(committed)}`);
});

test("scenario bundles and workbench responses match protocol schemas", () => {
  expect(() => SliceBundleSchema.parse(state)).not.toThrow();

  for (const [density, entry] of Object.entries(scenarios)) {
    expect(() => SliceBundleSchema.parse(entry.state)).not.toThrow();
    expect(entry.state.seq).toBeGreaterThanOrEqual(0);
    expect(density.length).toBeGreaterThan(0);
  }

  const byOp = new Map(endpoints.map((ep) => [ep.op, ep]));
  let validatedOps = 0;

  for (const [op, raw] of Object.entries(responses)) {
    const endpoint = byOp.get(op as (typeof endpoints)[number]["op"]);
    if (!endpoint) continue;

    let sample: unknown = raw;
    if (typeof raw === "function") {
      if ("toJSON" in raw && typeof raw.toJSON === "function") {
        sample = (raw as { toJSON: () => unknown }).toJSON();
      } else {
        continue;
      }
    }

    if (sample !== null && typeof sample === "object" && "bizCode" in sample) {
      continue;
    }

    if (endpoint.result !== undefined) {
      const parsed = endpoint.result.safeParse(sample);
      if (!parsed.success) {
        throw new Error(`fixture response "${op}" failed schema validation: ${JSON.stringify(parsed.error.issues)}`);
      }
    } else {
      expect(sample === null || sample === undefined).toBe(true);
    }
    validatedOps++;
  }

  expect(validatedOps).toBeGreaterThan(20);
});
