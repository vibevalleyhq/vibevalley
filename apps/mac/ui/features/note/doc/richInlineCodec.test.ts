import "../../../infra/polyfill";
import { Bold, Code, createRichEditor, Document, HardBreak, Italic, Paragraph, richExtension, RichLink, Strike, type RichNodeJSON } from "nsh/base";
import { afterEach, describe, expect, test } from "nsh/test";

import { setCoreBridgeForTest, type VvInlineSpan } from "../../../infra/rich";
import { parseInlineLinkSegments, parseInlineMarkdownRuns } from "./docOps/inlineMarkdown";
import { buildInlineRenderedItems } from "./InlineRichText";
import {
  createVvRefNode,
  labelVvRefs,
  markdownToRichDoc,
  markdownToRichNodes,
  parseDocInlineSpans,
  richDocToMarkdown,
  splitRichDocToParagraphMarkdowns,
} from "./richInlineCodec";
import { RICH_INLINE_MARK_CLASSES, richInlineReadSegments } from "./RichInlineRead";

describe("richInlineCodec", () => {
  test("round-trips plain text, empty text, and hardBreaks losslessly", () => {
    const samples = ["", "Hello VibeValley", "Line 1\nLine 2", "First\n\nThird", "中文混排 English 123 与标点，。！"];
    for (const s of samples) {
      const doc = markdownToRichDoc(s);
      expect(doc.type).toBe("doc");
      expect(richDocToMarkdown(doc)).toBe(s);
    }
  });

  test("never produces empty text nodes in ProseMirror output", () => {
    const doc = markdownToRichDoc("a\n\nb");
    const para = doc.content?.[0];
    expect(para?.content?.map((n) => n.type)).toEqual(["text", "hardBreak", "hardBreak", "text"]);
    for (const n of para?.content ?? []) {
      if (n.type === "text") {
        expect((n.text ?? "").length).toBeGreaterThan(0);
      }
    }
  });

  test("round-trips inline marks and links without mangling adjacent runs", () => {
    const samples = [
      "统一 **Block Doc** 与 `bg-page` 及 ~~旧版~~ 和 *斜体*",
      "**bold *nested italic* end**",
      "Read [design doc](https://vibevalley.dev/docs#top) before shipping",
      "Keep **[[note:n1|Spec]]** bold",
    ];
    for (const s of samples) {
      expect(richDocToMarkdown(markdownToRichDoc(s))).toBe(s);
    }
  });

  test("labelVvRefs fills the drawn text of references without changing what is saved", () => {
    const input = "See [[note:n1|Spec]] and #42.";
    const labelled = labelVvRefs(markdownToRichDoc(input), (attrs) => (attrs.kind === "note" ? "Spec v2" : `#${attrs.id ?? ""} Ship it`));
    const refs = (labelled.content?.[0]?.content ?? []).filter((n) => n.type === "vvRef");
    expect(refs.map((n) => n.attrs?.["display"])).toEqual(["Spec v2", "#42 Ship it"]);
    expect(richDocToMarkdown(labelled)).toBe(input);
  });

  test("parses vvRef atom nodes for notes, embedded issues, [[#N]], and CJK/slash-delimited #N refs while ignoring URL hashes", () => {
    const input = "Open [[note:n1|Spec]], ![[issue:i2|Bug]], [[#42]], （#54）, #166/#169, and #172、#173 at https://x.dev/#99.";
    const nodes = markdownToRichNodes(input);
    const refs = nodes.filter((n) => n.type === "vvRef");
    expect(refs.map((n) => n.attrs)).toEqual([
      { kind: "note", id: "n1", label: "Spec", embed: false, raw: "[[note:n1|Spec]]" },
      { kind: "issue", id: "i2", label: "Bug", embed: true, raw: "![[issue:i2|Bug]]" },
      { kind: "issueNumber", id: "42", label: "#42", embed: false, raw: "[[#42]]" },
      { kind: "issueNumber", id: "54", label: "#54", embed: false, raw: "#54" },
      { kind: "issueNumber", id: "166", label: "#166", embed: false, raw: "#166" },
      { kind: "issueNumber", id: "169", label: "#169", embed: false, raw: "#169" },
      { kind: "issueNumber", id: "172", label: "#172", embed: false, raw: "#172" },
      { kind: "issueNumber", id: "173", label: "#173", embed: false, raw: "#173" },
    ]);
    expect(richDocToMarkdown({ type: "doc", content: [{ type: "paragraph", content: nodes }] })).toBe(input);
  });

  test("preserves code spans literally without parsing inline links or #N inside backticks", () => {
    const input = "Use `[[note:id|title]]` and `#99` inside **code**.";
    const nodes = markdownToRichNodes(input);
    expect(nodes.some((n) => n.type === "vvRef")).toBe(false);
    expect(richDocToMarkdown(markdownToRichDoc(input))).toBe(input);
  });

  test("serializes freshly constructed vvRef nodes without raw attr", () => {
    const node = createVvRefNode({ kind: "note", id: "n7", label: "Architecture" });
    const doc: RichNodeJSON = {
      type: "doc",
      content: [{ type: "paragraph", content: [{ type: "text", text: "See " }, node] }],
    };
    expect(richDocToMarkdown(doc)).toBe("See [[note:n7|Architecture]]");
  });

  test("splits multi-paragraph ProseMirror docs into block markdown lines cleanly", () => {
    const doc: RichNodeJSON = {
      type: "doc",
      content: [
        {
          type: "paragraph",
          content: [
            { type: "text", text: "First " },
            { type: "text", text: "para", marks: [{ type: "bold" }] },
          ],
        },
        { type: "paragraph", content: [{ type: "text", text: "Second line 1" }, { type: "hardBreak" }, { type: "text", text: "Second line 2" }] },
      ],
    };
    expect(splitRichDocToParagraphMarkdowns(doc)).toEqual(["First **para**", "Second line 1\nSecond line 2"]);
    expect(richDocToMarkdown(doc)).toBe("First **para**\nSecond line 1\nSecond line 2");
  });

  test("allows inline code inside bold, italic, strike, and link marks in RichEditor without schema errors", () => {
    const samples = [
      "**机器 1 条命令退出码 `0`**：`build` / 启进程 / 请求核心接口返回 200",
      "**use `a * b` here**",
      "*italic `code` text*",
      "~~strike `code` text~~",
      "[docs `api`](https://vibevalley.dev)",
    ];
    const InlineCode = Code.extend({ mark: { excludes: "" } });
    for (const sample of samples) {
      const doc = markdownToRichDoc(sample);
      const ed = createRichEditor({
        extensions: [Document, Paragraph, richExtension("text"), HardBreak, Bold, Italic, InlineCode, Strike, RichLink],
        doc,
      });
      expect(richDocToMarkdown(ed.doc)).toBe(sample);
      ed.dispose();
    }
  });

  describe("#333 Rust inline span bridge & edge cases", () => {
    let restore: (() => void) | undefined;
    afterEach(() => {
      restore?.();
      restore = undefined;
    });

    test("handles #333 unclosed bold + nested italic/bold and triple emphasis without mis-splitting", () => {
      const src = "**未闭合的粗体、*斜体里有 **粗体** 嵌套*";
      const spans = parseDocInlineSpans(src);
      expect(spans).toEqual([
        { kind: "text", text: "**未闭合的粗体、", target: null, marks: [] },
        { kind: "text", text: "斜体里有 ", target: null, marks: [{ kind: "italic", href: null }] },
        {
          kind: "text",
          text: "粗体",
          target: null,
          marks: [
            { kind: "bold", href: null },
            { kind: "italic", href: null },
          ],
        },
        { kind: "text", text: " 嵌套", target: null, marks: [{ kind: "italic", href: null }] },
      ]);

      const readSegs = richInlineReadSegments(src, () => "");
      expect(readSegs).toEqual([
        { text: "**未闭合的粗体、", class: "" },
        { text: "斜体里有 ", class: RICH_INLINE_MARK_CLASSES.italic },
        { text: "粗体", class: `${RICH_INLINE_MARK_CLASSES.bold} ${RICH_INLINE_MARK_CLASSES.italic}` },
        { text: " 嵌套", class: RICH_INLINE_MARK_CLASSES.italic },
      ]);

      expect(parseDocInlineSpans("***粗斜体***")).toEqual([
        {
          kind: "text",
          text: "粗斜体",
          target: null,
          marks: [
            { kind: "bold", href: null },
            { kind: "italic", href: null },
          ],
        },
      ]);
      expect(parseDocInlineSpans("***bold** and italic*")).toEqual([
        {
          kind: "text",
          text: "bold",
          target: null,
          marks: [
            { kind: "bold", href: null },
            { kind: "italic", href: null },
          ],
        },
        { kind: "text", text: " and italic", target: null, marks: [{ kind: "italic", href: null }] },
      ]);
    });

    test("keeps 中文后紧跟#1 plain while recognizing (#1), #166/#169, and bold-wrapped refs", () => {
      const spans = parseDocInlineSpans("中文后紧跟#1、(#1)、#166/#169、**#42** 与 [Rust](https://en.wikipedia.org/wiki/Rust_(programming_language))");
      const refs = spans.filter((s) => s.kind === "ref").map((s) => s.target?.id);
      expect(refs).toEqual(["1", "166", "169", "42"]);
      expect(spans.find((s) => s.kind === "ref" && s.target?.id === "42")?.marks).toEqual([{ kind: "bold", href: null }]);
      expect(spans.find((s) => s.kind === "text" && s.text === "Rust")?.marks).toEqual([
        { kind: "link", href: "https://en.wikipedia.org/wiki/Rust_(programming_language)" },
      ]);
    });

    test("delegates markdownToRichNodes, parseInlineLinkSegments, parseInlineMarkdownRuns, and buildInlineRenderedItems to VvCore.parseInlineSpans", () => {
      const calls: string[] = [];
      const stubSpans: VvInlineSpan[] = [
        { kind: "text", text: "FromRust ", marks: [{ kind: "bold" }] },
        { kind: "text", text: "docs", marks: [{ kind: "link", href: "https://vibevalley.dev" }] },
        {
          kind: "ref",
          target: { kind: "note", id: "n9", label: "Spec", embed: false, raw: "[[note:n9|Spec]]" },
          marks: [{ kind: "bold" }],
        },
        { kind: "text", text: "。", marks: [] },
      ];
      restore = setCoreBridgeForTest({
        parseInlineSpans: (raw) => {
          calls.push(raw);
          return stubSpans;
        },
      });

      const nodes = markdownToRichNodes("ignored-by-stub");
      expect(nodes).toEqual([
        { type: "text", text: "FromRust ", marks: [{ type: "bold" }] },
        { type: "text", text: "docs", marks: [{ type: "link", attrs: { href: "https://vibevalley.dev" } }] },
        {
          type: "vvRef",
          attrs: { kind: "note", id: "n9", label: "Spec", embed: false, raw: "[[note:n9|Spec]]" },
          marks: [{ type: "bold" }],
        },
        { type: "text", text: "。" },
      ]);

      expect(parseInlineLinkSegments("ignored-by-stub")).toEqual([
        { kind: "text", value: "FromRust docs" },
        { kind: "note", id: "n9", label: "Spec", embed: false },
        { kind: "text", value: "。" },
      ]);

      expect(parseInlineMarkdownRuns("ignored-by-stub")).toEqual([
        { kind: "bold", value: "FromRust " },
        { kind: "plain", value: "docs" },
        { kind: "bold", value: "[[note:n9|Spec]]" },
        { kind: "plain", value: "。" },
      ]);

      expect(buildInlineRenderedItems("ignored-by-stub")).toEqual([
        { kind: "text", value: "FromRust ", marks: [{ kind: "bold" }] },
        { kind: "text", value: "docs", marks: [{ kind: "link", href: "https://vibevalley.dev" }] },
        {
          kind: "pill",
          segment: { kind: "note", id: "n9", label: "Spec", embed: false },
          marks: [{ kind: "bold" }],
          trailingPunct: "。",
        },
      ]);

      expect(calls).toHaveLength(4);
    });
  });
});
