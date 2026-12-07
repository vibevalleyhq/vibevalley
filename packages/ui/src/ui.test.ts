import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, test } from "vite-plus/test";

import { VibeValleyApiError } from "@vibevalley/protocol";
import { BizCode } from "@vibevalley/protocol/api";

import {
  assignWorkerAvatars,
  defaultWorkerAvatar,
  engineLogoUrl,
  formatLogArg,
  intentFaultOf,
  isThemeTone,
  mixHexColor,
  MOTION_DURATIONS,
  MOTION_ENTER_CLASSES,
  resolveIconColorHex,
  resolveIconTone,
  ROLE_AVATARS,
  roleAvatarUrl,
  stepEventIcon,
  stepKindBadge,
  stepKindOf,
  stepToneOf,
  TACTILE_PRESS_CLASS,
} from "./index";

const root = join(import.meta.dirname, "../../..");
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

describe("shared 3-tier UI library (@vibevalley/ui)", () => {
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

  test("strongly-typed theme tones, avatar urls, and engine logos reject invalid values", () => {
    expect(isThemeTone("accent")).toBe(true);
    expect(isThemeTone("avatar-paper")).toBe(true);
    expect(isThemeTone("not-a-real-token")).toBe(false);

    expect(roleAvatarUrl("/assets", "avatar-architect")).toBe("file:///assets/avatars/avatar-architect.png");
    expect(roleAvatarUrl("/assets", "avatar-unknown")).toBeUndefined();

    expect(engineLogoUrl("/assets", "claude")).toBe("file:///assets/engines/claude.png");
    expect(engineLogoUrl("/assets", "unknown-engine")).toBeUndefined();
  });

  test("Tier 3 agent avatars assign deterministic distinct role avatars", () => {
    const picked = defaultWorkerAvatar("w1", "Worker 1");
    expect(ROLE_AVATARS).toContain(picked);
    expect(picked).not.toBe("avatar-orchestrator");

    const map = assignWorkerAvatars([
      {
        id: "w1",
        name: "A",
        look: {
          species: "cat",
          outfit: "farmer",
          orchestrator: null,
          build: "biped",
          head: "rounded",
          body: "#f3e9da",
          trim: "#d9774f",
          hat: "#f2b53a",
          eye: "#ffffff",
        },
      },
      {
        id: "w2",
        name: "B",
        look: {
          species: "fox",
          outfit: "farmer",
          orchestrator: null,
          build: "biped",
          head: "rounded",
          body: "#f3e9da",
          trim: "#d9774f",
          hat: "#f2b53a",
          eye: "#ffffff",
        },
      },
    ]);
    expect(map.size).toBe(2);
    expect(map.get("w1")).not.toBe(map.get("w2"));
  });

  test("Tier 3 trajectory classification returns strongly-typed kinds, tones, and IconNames", () => {
    const toolStep = { seq: 1, revision: 0, time: 1000, type: "tool/call" as const, text: "", tool: "edit_file", action: "edit_file" as const, ok: true };
    expect(stepKindOf(toolStep)).toBe("tool");
    expect(stepToneOf(toolStep)).toBe("leaf");
    expect(stepEventIcon(toolStep)).toBe("file");
    expect(stepKindBadge(toolStep).icon).toBe("file");

    const failedTool = {
      seq: 2,
      revision: 0,
      time: 2000,
      type: "tool/call" as const,
      text: "",
      tool: "run_command",
      action: "run_command" as const,
      ok: false,
    };
    expect(stepToneOf(failedTool)).toBe("bad");
    expect(stepEventIcon(failedTool)).toBe("cross");
    expect(stepKindBadge(failedTool).icon).toBe("cross");
  });
});
