import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

import { describe, expect, it } from "vite-plus/test";

import { RICH_GEN_HEADER, RICH_GEN_TS, camel, generateRichGenTs, parseRichContract, readRichSources, renderRichGenTs, runRichGen } from "./rich.ts";

const root = resolve(import.meta.dirname, "../..");

describe("crates/rich/src SSOT rich contract generator", () => {
  const files = readRichSources(root);
  const contract = parseRichContract(files);

  it("extracts all registered components, modules, props, events, and prop enums from crates/rich/src", () => {
    expect(contract.registry.components).toEqual([
      "VvMarkdown",
      "VvCodeBlock",
      "VvDiagram",
      "VvCanvas",
      "VvChart",
      "VvGenUi",
      "VvIcon",
      "VvSvgStage",
      "VvWhiteboard",
      "VvWidget",
    ]);
    expect(contract.registry.modules).toEqual(["VvI18n", "VvPinyin", "VvCore", "VvRichExport"]);

    const propEnums = new Map(contract.propEnums.map((e) => [e.name, e.values]));
    expect(propEnums.get("VvMarkdownSize")).toEqual(["base", "sm", "doc"]);

    const propsByName = new Map(contract.props.map((p) => [p.name, p]));
    const codeBlock = propsByName.get("VvCodeBlockProps");
    expect(codeBlock?.fields.map((f) => [f.name, f.rustType, f.optional])).toEqual([
      ["code", "SharedString", false],
      ["language", "Option<SharedString>", true],
      ["foldLines", "u32", true],
      ["selectable", "bool", true],
      ["wrap", "bool", true],
    ]);

    const markdown = propsByName.get("VvMarkdownProps");
    expect(markdown?.fields.find((f) => f.name === "baseDir")).toMatchObject({
      rustType: "Option<SharedString>",
      optional: true,
    });
    expect(markdown?.fields.find((f) => f.name === "links")).toMatchObject({
      rustType: "TextViewLinks",
      optional: true,
    });

    const eventsByName = new Map(contract.events.map((e) => [e.name, e.variants]));
    expect(eventsByName.get("VvCodeBlockEvent")).toEqual([expect.objectContaining({ name: "Copy", payload: "VvCodeCopyEvent" })]);
    expect(eventsByName.get("VvMarkdownEvent")?.map((v) => [v.name, v.payload])).toEqual([
      ["LinkPress", "VvLinkPressEvent"],
      ["IssuePress", "VvIssuePressEvent"],
      ["MentionPress", "VvMentionPressEvent"],
      ["TaskPress", "VvTaskPressEvent"],
      ["CodeCopy", "VvCodeCopyEvent"],
      ["GenUiAction", "VvGenUiActionEvent"],
      ["DiagramPress", "VvDiagramPressEvent"],
      ["WidgetStateChange", "VvWidgetStateEvent"],
      ["WidgetAction", "VvWidgetActionEvent"],
    ]);

    const objectsByName = new Map(contract.objects.map((o) => [o.name, o]));
    expect(objectsByName.get("VvGenUiActionEvent")?.fields.map((f) => [f.name, f.rustType, f.optional])).toEqual([
      ["action", "SharedString", false],
      ["payload", "SharedString", false],
      ["stateJson", "SharedString", false],
    ]);
    expect(objectsByName.get("VvLinkPressEvent")?.fields.map((f) => [f.name, f.rustType, f.optional])).toEqual([
      ["url", "SharedString", false],
      ["modifiers", "Modifiers", false],
    ]);

    const core = contract.modules.find((m) => m.name === "VvCore");
    expect(core?.fns.find((f) => f.name === "collapsedStepSummary")).toMatchObject({
      params: [
        { name: "stepType", rustType: "String" },
        { name: "body", rustType: "String" },
      ],
      ret: "String",
    });
    expect(core?.fns.find((f) => f.name === "parseCompareSpec")).toMatchObject({
      params: [{ name: "raw", rustType: "String" }],
      ret: "Option<Wire<CompareSpec>>",
    });
  });

  it("renders nsh-compatible TS declarations from synthetic Rust sources", () => {
    const out = renderRichGenTs(
      parseRichContract([
        {
          path: "crates/rich/src/lib.rs",
          source: `
            #[derive(PropEnum)]
            pub enum Tone {
                /// Primary tone.
                #[prop(alias = "main")]
                Primary,
                Muted,
            }

            /// Demo payload.
            #[derive(JsObject)]
            pub struct DemoEventPayload {
                pub r#type: SharedString,
                pub detail: Option<SharedString>,
            }

            #[derive(Event)]
            pub enum DemoEvent {
                /// Triggered on tap.
                #[args(event)]
                Tap(DemoEventPayload),
                Close,
            }

            #[derive(Props)]
            pub struct DemoProps {
                pub label: Prop<SharedString>,
                #[prop(default)]
                pub tone: Prop<Tone>,
                pub mods: Prop<Modifiers>,
                #[prop(default)]
                pub state: Prop<Option<JsonObject>>,
            }

            #[component]
            pub fn Demo(props: DemoProps, cx: Scope<DemoEvent>) -> impl IntoElement { todo!() }

            /// Bridge helpers.
            #[module]
            pub struct Bridge;

            #[module(flat)]
            impl Bridge {
                pub fn run(a: String, mid: Option<String>, b: f64, tail: Option<u32>) -> Option<String> { todo!() }
                pub fn tokens(text: String, spec: Wire<CompareSpec>) -> Wire<Vec<BoardTextToken>> { todo!() }
            }

            pub fn registry() -> Registry {
                let mut set = Registry::ui_set("test");
                set.register::<Demo>().module::<Bridge>();
                set
            }
          `,
        },
      ]),
    );

    expect(out).toContain(RICH_GEN_HEADER);
    expect(out).toContain('import type { ComponentHostProps, JSX, Modifiers } from "nsh";');
    expect(out).toContain('export type Tone = "primary" | "main" | "muted";');
    expect(out).toContain("type: string;");
    expect(out).toContain("detail?: string | null;");
    expect(out).toContain("onTap?: (event: DemoEventPayload) => void;");
    expect(out).toContain("onClose?: () => void;");
    expect(out).toContain("state?: Readonly<Record<string, unknown>> | null;");
    expect(out).toContain("run: (a: string, mid: string | null | undefined, b: number, tail?: number | null) => string | null;");
    // A Wire<…> is the generated contract type of the same name, imported from the protocol package.
    expect(out).toContain("tokens: (text: string, spec: CompareSpec) => BoardTextToken[];");
    expect(out).toContain('import type { BoardTextToken, CompareSpec } from "@vibevalley/protocol";');
    expect(camel("r#type")).toBe("type");
    expect(camel("state_json")).toBe("stateJson");
  });

  it("matches committed apps/mac/ui/infra/rich.gen.ts (freshness check)", () => {
    const generated = generateRichGenTs(root);
    const committed = readFileSync(resolve(root, RICH_GEN_TS), "utf8");
    expect(committed).toBe(generated);
    expect(runRichGen(true, root)).toEqual([]);
  });

  it("detects drift in --check mode and writes fresh output when checkOnly is false", () => {
    const tmp = mkdtempSync(join(tmpdir(), "vv-rich-gen-"));
    try {
      const srcDir = join(tmp, "crates/rich/src");
      mkdirSync(srcDir, { recursive: true });
      writeFileSync(
        join(srcDir, "lib.rs"),
        `
          #[derive(Props)]
          pub struct TinyProps {
              pub value: Prop<SharedString>,
          }
          #[component]
          pub fn Tiny(props: TinyProps) -> impl IntoElement { todo!() }
          pub fn registry() -> Registry {
              let mut set = Registry::ui_set("test");
              set.register::<Tiny>();
              set
          }
        `,
        "utf8",
      );

      const expectedPath = resolve(tmp, RICH_GEN_TS);
      expect(runRichGen(true, tmp)).toEqual([expectedPath]);
      expect(runRichGen(false, tmp)).toEqual([expectedPath]);
      expect(runRichGen(true, tmp)).toEqual([]);
      expect(readFileSync(expectedPath, "utf8")).toContain("export interface TinyProps extends ComponentHostProps");
    } finally {
      rmSync(tmp, { recursive: true, force: true });
    }
  });
});
