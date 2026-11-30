import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

import { describe, expect, it } from "vite-plus/test";

import { parseRichMetadata, renderRichGenTs, RICH_GEN_HEADER, RICH_GEN_TS, runRichGen, type RichMetadata } from "./rich.ts";

const sampleMeta: RichMetadata = {
  specifier: "vibevalley/rich",
  typeDeclarations: [
    "/** External type from nsh/base should be imported, not re-declared. */\nexport interface TextViewLinks {\n  mode?: string;\n}",
    '/** Primary tone preset. */\nexport type Tone = "primary" | "main" | "muted";',
    "/** Demo payload. */\nexport interface DemoEventPayload {\n  type: string;\n  detail?: string | null;\n  tags?: (string)[] | null;\n}",
  ],
  components: [
    {
      name: "Demo",
      doc: "Demo component backed by `crate::Demo`.",
      props: [
        { name: "label", tsType: "string", optional: false, doc: "Visible label." },
        { name: "tone", tsType: "Tone", optional: true, doc: "Color tone." },
        { name: "mods", tsType: "Modifiers", optional: false, doc: "Key modifiers." },
        { name: "links", tsType: "TextViewLinks", optional: true, doc: "Link mode." },
        { name: "state", tsType: "Readonly<Record<string, unknown>> | null", optional: true, doc: "State object." },
      ],
      events: [
        { name: "tap", arg: "event", dataTsType: "DemoEventPayload", doc: "Triggered on tap." },
        { name: "close", arg: "event", dataTsType: "void", doc: "Triggered on close." },
      ],
    },
  ],
  modules: [
    {
      name: "Bridge",
      doc: "Bridge helpers.",
      flat: true,
      functions: [
        {
          name: "run",
          doc: "Runs with optional parameters.",
          params: [
            { name: "a", tsType: "string", optional: false },
            { name: "mid", tsType: "string | null", optional: false },
            { name: "b", tsType: "number", optional: false },
            { name: "tail", tsType: "number | null", optional: true },
          ],
          returns: "string | null",
        },
        {
          name: "tokens",
          doc: "Wire contract types.",
          params: [
            { name: "text", tsType: "string", optional: false },
            { name: "spec", tsType: "CompareSpec", optional: false },
          ],
          returns: "BoardTextToken[]",
        },
      ],
    },
  ],
};

describe("crates/rich Rust-emitted metadata renderer", () => {
  it("parses Rust metadata JSON and renders nsh-compatible TS declarations", () => {
    const parsed = parseRichMetadata(JSON.stringify(sampleMeta));
    const out = renderRichGenTs(parsed);

    expect(out).toContain(RICH_GEN_HEADER);
    expect(out).toContain('import type { ComponentHostProps, JSX, Modifiers } from "nsh";');
    expect(out).toContain('import type { TextViewLinks } from "nsh/base";');
    expect(out).toContain('import type { BoardTextToken, CompareSpec } from "@vibevalley/protocol";');
    expect(out).not.toContain("export interface TextViewLinks");
    expect(out).toContain('export type Tone = "primary" | "main" | "muted";');
    expect(out).toContain("tags?: string[] | null;");
    expect(out).toContain("/** Demo component backed by `Demo`. */");
    expect(out).toContain("onTap?: (event: DemoEventPayload) => void;");
    expect(out).toContain("onClose?: () => void;");
    expect(out).toContain("state?: Readonly<Record<string, unknown>> | null;");
    expect(out).toContain("run: (a: string, mid: string | null | undefined, b: number, tail?: number | null) => string | null;");
    expect(out).toContain("tokens: (text: string, spec: CompareSpec) => BoardTextToken[];");
  });

  it("detects drift in --check mode and writes fresh output when checkOnly is false", () => {
    const tmp = mkdtempSync(join(tmpdir(), "vv-rich-gen-"));
    try {
      const tinyMeta: RichMetadata = {
        specifier: "vibevalley/rich",
        typeDeclarations: [],
        components: [
          {
            name: "Tiny",
            doc: "Tiny component.",
            props: [{ name: "value", tsType: "string", optional: false, doc: "Text value." }],
            events: [],
          },
        ],
        modules: [],
      };
      const expectedPath = resolve(tmp, RICH_GEN_TS);
      expect(runRichGen(tinyMeta, true, tmp)).toEqual([expectedPath]);
      expect(runRichGen(tinyMeta, false, tmp)).toEqual([expectedPath]);
      expect(runRichGen(tinyMeta, true, tmp)).toEqual([]);
      expect(readFileSync(expectedPath, "utf8")).toContain("export interface TinyProps extends ComponentHostProps");
    } finally {
      rmSync(tmp, { recursive: true, force: true });
    }
  });
});
