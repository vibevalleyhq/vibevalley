import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, test } from "vite-plus/test";

import { BizCode } from "../api";
import { VibeValleyApiError } from "../client";
import {
  formatLogArg,
  intentFaultOf,
  mixHexColor,
  MOTION_DURATIONS,
  MOTION_ENTER_CLASSES,
  resolveIconColorHex,
  resolveIconTone,
  TACTILE_PRESS_CLASS,
} from "./index";

const root = join(import.meta.dirname, "../../../..");
const uiDirs = ["apps/mac/ui/app", "apps/mac/ui/design", "apps/mac/ui/workspace", "apps/mac/ui/features", "apps/mac/ui/farm", "apps/mac/ui/infra"];

function walkTs(dir: string): string[] {
  let names: string[];
  try {
    names = readdirSync(dir);
  } catch {
    return [];
  }
  return names.flatMap((f) => {
    const p = join(dir, f);
    if (f === "node_modules") return [];
    return statSync(p).isDirectory() ? walkTs(p) : /\.tsx?$/u.test(f) ? [p] : [];
  });
}

describe("shared UI primitives (@vibevalley/protocol/ui)", () => {
  test("mixHexColor blends 6-digit and 8-digit hex tokens accurately", () => {
    expect(mixHexColor("#ff8000", 0.5)).toBe("rgba(255,128,0,0.500)");
    expect(mixHexColor("#ff800080", 0.5)).toBe("rgba(255,128,0,0.251)");
    expect(mixHexColor("transparent", 0.5)).toBe("transparent");
  });

  test("resolveIconColorHex follows color -> tone -> default semantic tone -> ink precedence", () => {
    const lookup = (name: string) => `hex:${name}`;
    expect(resolveIconColorHex({ name: "check", color: "#112233", tone: "accent" }, lookup)).toBe("#112233");
    expect(resolveIconColorHex({ name: "check", tone: "accent" }, lookup)).toBe("hex:accent");
    expect(resolveIconColorHex({ name: "check" }, lookup)).toBe("hex:leaf");
    expect(resolveIconColorHex({ name: "cross" }, lookup)).toBe("hex:berry");
    expect(resolveIconColorHex({ name: "warn" }, lookup)).toBe("hex:wheat");
    expect(resolveIconColorHex({ name: "notes" }, lookup)).toBe("hex:ink");
  });

  test("resolveIconTone names the theme color without resolving it", () => {
    expect(resolveIconTone({ name: "check" })).toBe("leaf");
    expect(resolveIconTone({ name: "check", tone: "on-rail" })).toBe("on-rail");
    expect(resolveIconTone({ name: "notes" })).toBe("ink");
  });

  test("motion constants match tiered 120/180/280ms ladder", () => {
    expect(MOTION_DURATIONS).toEqual({ fast: 120, normal: 180, slow: 280 });
    expect(MOTION_ENTER_CLASSES.fast).toContain("duration-120");
    expect(TACTILE_PRESS_CLASS).toContain("duration-120");
  });

  test("no desktop page writes raw iframe sandbox tokens", () => {
    const copies = uiDirs
      .flatMap((d) => walkTs(join(root, d)))
      .filter((p) => !p.endsWith(".test.ts") && !p.endsWith(".test.tsx") && /allow-(?:scripts|popups|same-origin)/u.test(readFileSync(p, "utf8")));
    expect(copies.map((p) => p.slice(root.length + 1))).toEqual([]);
  });

  test("intentFaultOf maps VibeValleyApiError and plain errors consistently", () => {
    const apiErr = new VibeValleyApiError(400, "InvalidInput", "Bad title", undefined, undefined, BizCode.InvalidInput, "trc_abc");
    expect(intentFaultOf(apiErr)).toEqual({
      bizCode: BizCode.InvalidInput,
      tag: "InvalidInput",
      reason: "Bad title",
      traceId: "trc_abc",
      retryable: false,
    });
    expect(intentFaultOf(new Error("boom"))).toEqual({
      tag: "Client",
      reason: "boom",
      retryable: false,
    });
  });

  test("formatLogArg handles primitives, objects, errors, and cycles", () => {
    expect(formatLogArg("hi")).toBe("hi");
    expect(formatLogArg(42)).toBe("42");
    expect(formatLogArg(undefined)).toBe("undefined");
    expect(formatLogArg(null)).toBe("null");
    expect(formatLogArg({ a: 1 })).toBe('{"a":1}');
    expect(formatLogArg(new Error("oops"))).toContain("Error: oops");
    const cycle: Record<string, unknown> = {};
    cycle.self = cycle;
    expect(formatLogArg(cycle)).toBe("[unserializable]");
  });
});
