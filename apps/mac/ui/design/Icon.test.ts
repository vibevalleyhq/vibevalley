import "../infra/polyfill";
import { describe, expect, test } from "nsh/test";

import { iconColorOf } from "./Icon";
import { tone } from "./tone";

describe("design/Icon", () => {
  test("explicit tone overrides iconTone fallback for status icons", () => {
    expect(tone("page")).not.toBe(tone("leaf"));
    expect(tone("page")).not.toBe(tone("berry"));
    expect(tone("page")).not.toBe(tone("wheat"));

    expect(iconColorOf({ name: "check", tone: "page" })).toBe(tone("page"));
    expect(iconColorOf({ name: "cross", tone: "page" })).toBe(tone("page"));
    expect(iconColorOf({ name: "warn", tone: "page" })).toBe(tone("page"));
  });

  test("explicit color takes precedence over tone and iconTone", () => {
    const custom = tone("accent");
    expect(iconColorOf({ name: "check", color: custom })).toBe(custom);
    expect(iconColorOf({ name: "cross", color: custom, tone: "page" })).toBe(custom);
  });

  test("omitting tone and color keeps iconTone fallback and defaults others to ink", () => {
    expect(iconColorOf({ name: "check" })).toBe(tone("leaf"));
    expect(iconColorOf({ name: "cross" })).toBe(tone("berry"));
    expect(iconColorOf({ name: "warn" })).toBe(tone("wheat"));
    expect(iconColorOf({ name: "copy" })).toBe(tone("ink"));
    expect(iconColorOf({ name: "copy", tone: "muted" })).toBe(tone("muted"));
  });
});
