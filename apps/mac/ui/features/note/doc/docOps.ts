import { t } from "@vibevalley/i18n";
import type { BaseColumn, BaseViewKind, DocBlock, DocColumn, DocKpiItem, DocMutationOp, Issue, IssueStatus, Suggestion } from "@vibevalley/protocol";
import { collectBlockIds, findBlockById, mapBlocks, visitBlocks } from "@vibevalley/protocol/rules";
import { issueId, noteId } from "@vibevalley/protocol/schema";

export { collectBlockIds, findBlockById };

import type { IconName } from "../../../design/icons";
import type { DotTone } from "../../../design/Tag";
import { matches } from "../../../infra/base/search";
import { isValidHashIssueBoundary } from "./richInlineCodec";

export const ISSUE_STATUS_DOT_TONE: Record<IssueStatus, DotTone> = {
  backlog: "faint",
  todo: "muted",
  in_progress: "water",
  in_review: "wheat",
  done: "leaf",
  canceled: "faint",
};

export type BlockType = DocBlock["type"];
type SlashCategory = "basic" | "structure" | "data";
type CalloutTone = "info" | "tip" | "warn" | "danger" | "note";
type TableAlignment = "left" | "center" | "right" | "";

type SlashI18nId =
  | "prose"
  | "heading1"
  | "heading2"
  | "heading3"
  | "listBullet"
  | "listOrdered"
  | "todo"
  | "quote"
  | "divider"
  | "toggle"
  | "callout"
  | "code"
  | "table"
  | "bookmark"
  | "toc"
  | "math"
  | "typst"
  | "svgArtifact"
  | "embed"
  | "motionScene"
  | "widget"
  | "columns"
  | "columns2"
  | "columns3"
  | "columns4"
  | "pageBreak"
  | "kpi"
  | "chart"
  | "diagram"
  | "compare"
  | "media"
  | "aiImage"
  | "preview"
  | "baseEmbed"
  | "reviewTable"
  | "issueCard"
  | "issueList";

export interface SlashCommandItem {
  readonly key: string;
  readonly type: BlockType;
  readonly action?: "aiImage";
  readonly headingLevel?: 1 | 2 | 3;
  readonly listOrdered?: boolean;
  readonly columnCount?: 2 | 3 | 4;
  readonly category: SlashCategory;
  readonly labelKey: `web.note.doc.slash.${SlashI18nId}.label`;
  readonly descKey: `web.note.doc.slash.${SlashI18nId}.desc`;
  readonly shortcut?: string;
  readonly icon: IconName;
  readonly keywords: readonly string[];
}

const SLASH_CATEGORIES: readonly SlashCategory[] = ["basic", "structure", "data"];

export const SLASH_COMMANDS: readonly SlashCommandItem[] = [
  {
    key: "prose",
    type: "prose",
    category: "basic",
    labelKey: "web.note.doc.slash.prose.label",
    descKey: "web.note.doc.slash.prose.desc",
    icon: "edit",
    keywords: ["paragraph", "text", "prose", "p", "wenben", "duanluo"],
  },
  {
    key: "heading-1",
    type: "heading",
    headingLevel: 1,
    category: "basic",
    labelKey: "web.note.doc.slash.heading1.label",
    descKey: "web.note.doc.slash.heading1.desc",
    shortcut: "#",
    icon: "notes",
    keywords: ["h1", "heading", "title", "biaoti"],
  },
  {
    key: "heading-2",
    type: "heading",
    headingLevel: 2,
    category: "basic",
    labelKey: "web.note.doc.slash.heading2.label",
    descKey: "web.note.doc.slash.heading2.desc",
    shortcut: "##",
    icon: "notes",
    keywords: ["h2", "heading", "subtitle", "erjibiaoti"],
  },
  {
    key: "heading-3",
    type: "heading",
    headingLevel: 3,
    category: "basic",
    labelKey: "web.note.doc.slash.heading3.label",
    descKey: "web.note.doc.slash.heading3.desc",
    shortcut: "###",
    icon: "notes",
    keywords: ["h3", "heading", "sanjibiaoti"],
  },
  {
    key: "list-bullet",
    type: "list",
    listOrdered: false,
    category: "basic",
    labelKey: "web.note.doc.slash.listBullet.label",
    descKey: "web.note.doc.slash.listBullet.desc",
    shortcut: "-",
    icon: "log",
    keywords: ["ul", "bullet", "list", "liebiao"],
  },
  {
    key: "list-ordered",
    type: "list",
    listOrdered: true,
    category: "basic",
    labelKey: "web.note.doc.slash.listOrdered.label",
    descKey: "web.note.doc.slash.listOrdered.desc",
    shortcut: "1.",
    icon: "log",
    keywords: ["ol", "ordered", "numbered", "list", "youxuliebiao"],
  },
  {
    key: "todo",
    type: "todo",
    category: "basic",
    labelKey: "web.note.doc.slash.todo.label",
    descKey: "web.note.doc.slash.todo.desc",
    shortcut: "[]",
    icon: "ticked",
    keywords: ["todo", "task", "checkbox", "daiban"],
  },
  {
    key: "quote",
    type: "quote",
    category: "basic",
    labelKey: "web.note.doc.slash.quote.label",
    descKey: "web.note.doc.slash.quote.desc",
    shortcut: ">",
    icon: "reply",
    keywords: ["quote", "blockquote", "citation", "yinyong"],
  },
  {
    key: "divider",
    type: "divider",
    category: "basic",
    labelKey: "web.note.doc.slash.divider.label",
    descKey: "web.note.doc.slash.divider.desc",
    shortcut: "---",
    icon: "minus",
    keywords: ["divider", "hr", "line", "separator", "fengexian"],
  },
  {
    key: "toggle",
    type: "toggle",
    category: "structure",
    labelKey: "web.note.doc.slash.toggle.label",
    descKey: "web.note.doc.slash.toggle.desc",
    icon: "expand",
    keywords: ["toggle", "collapse", "details", "zhedie"],
  },
  {
    key: "callout",
    type: "callout",
    category: "structure",
    labelKey: "web.note.doc.slash.callout.label",
    descKey: "web.note.doc.slash.callout.desc",
    icon: "info",
    keywords: ["callout", "notice", "alert", "tip", "tishi"],
  },
  {
    key: "code",
    type: "code",
    category: "structure",
    labelKey: "web.note.doc.slash.code.label",
    descKey: "web.note.doc.slash.code.desc",
    shortcut: "```",
    icon: "terminal",
    keywords: ["code", "fence", "snippet", "daima"],
  },
  {
    key: "table",
    type: "table",
    category: "structure",
    labelKey: "web.note.doc.slash.table.label",
    descKey: "web.note.doc.slash.table.desc",
    icon: "catalog",
    keywords: ["table", "grid", "biaoge"],
  },
  {
    key: "bookmark",
    type: "bookmark",
    category: "structure",
    labelKey: "web.note.doc.slash.bookmark.label",
    descKey: "web.note.doc.slash.bookmark.desc",
    icon: "link",
    keywords: ["bookmark", "url", "link", "shuqian"],
  },
  {
    key: "toc",
    type: "toc",
    category: "structure",
    labelKey: "web.note.doc.slash.toc.label",
    descKey: "web.note.doc.slash.toc.desc",
    icon: "sidebarRight",
    keywords: ["toc", "outline", "contents", "mulu"],
  },
  {
    key: "math",
    type: "math",
    category: "structure",
    labelKey: "web.note.doc.slash.math.label",
    descKey: "web.note.doc.slash.math.desc",
    shortcut: "$$",
    icon: "understand",
    keywords: ["math", "latex", "formula", "equation", "gongshi"],
  },
  {
    key: "typst",
    type: "typst",
    category: "structure",
    labelKey: "web.note.doc.slash.typst.label",
    descKey: "web.note.doc.slash.typst.desc",
    shortcut: "```typst",
    icon: "notes",
    keywords: ["typst", "pdf", "typeset", "latex", "paiban"],
  },
  {
    key: "svgArtifact",
    type: "svgArtifact",
    category: "structure",
    labelKey: "web.note.doc.slash.svgArtifact.label",
    descKey: "web.note.doc.slash.svgArtifact.desc",
    shortcut: "```svg-artifact",
    icon: "branch",
    keywords: ["svg", "artifact", "architecture", "stage", "interactive", "widget", "jiagou"],
  },
  {
    key: "embed",
    type: "embed",
    category: "structure",
    labelKey: "web.note.doc.slash.embed.label",
    descKey: "web.note.doc.slash.embed.desc",
    icon: "link",
    keywords: ["embed", "youtube", "bilibili", "twitter", "x", "figma", "github", "video", "qianru"],
  },
  {
    key: "motionScene",
    type: "motionScene",
    category: "structure",
    labelKey: "web.note.doc.slash.motionScene.label",
    descKey: "web.note.doc.slash.motionScene.desc",
    shortcut: "```dolly",
    icon: "present",
    keywords: ["dolly", "motion", "2d", "animation", "svg", "dongxiao"],
  },
  {
    key: "widget",
    type: "widget",
    category: "structure",
    labelKey: "web.note.doc.slash.widget.label",
    descKey: "web.note.doc.slash.widget.desc",
    shortcut: "```widget",
    icon: "bolt",
    keywords: ["widget", "applet", "quickjs", "miniapp", "xiaochengxu", "sandbox"],
  },
  {
    key: "columns",
    type: "columns",
    columnCount: 2,
    category: "structure",
    labelKey: "web.note.doc.slash.columns.label",
    descKey: "web.note.doc.slash.columns.desc",
    shortcut: "/col",
    icon: "sidebar",
    keywords: ["columns", "col", "grid", "layout", "fenlan"],
  },
  {
    key: "columns2",
    type: "columns",
    columnCount: 2,
    category: "structure",
    labelKey: "web.note.doc.slash.columns2.label",
    descKey: "web.note.doc.slash.columns2.desc",
    shortcut: "/2col",
    icon: "sidebar",
    keywords: ["2col", "columns2", "two", "columns", "2lan", "fenlan"],
  },
  {
    key: "columns3",
    type: "columns",
    columnCount: 3,
    category: "structure",
    labelKey: "web.note.doc.slash.columns3.label",
    descKey: "web.note.doc.slash.columns3.desc",
    shortcut: "/3col",
    icon: "sidebar",
    keywords: ["3col", "columns3", "three", "columns", "3lan", "fenlan"],
  },
  {
    key: "columns4",
    type: "columns",
    columnCount: 4,
    category: "structure",
    labelKey: "web.note.doc.slash.columns4.label",
    descKey: "web.note.doc.slash.columns4.desc",
    shortcut: "/4col",
    icon: "sidebar",
    keywords: ["4col", "columns4", "four", "columns", "4lan", "fenlan"],
  },
  {
    key: "pageBreak",
    type: "pageBreak",
    category: "structure",
    labelKey: "web.note.doc.slash.pageBreak.label",
    descKey: "web.note.doc.slash.pageBreak.desc",
    icon: "present",
    keywords: ["pagebreak", "slide", "presenter", "fenye"],
  },
  {
    key: "kpi",
    type: "kpi",
    category: "data",
    labelKey: "web.note.doc.slash.kpi.label",
    descKey: "web.note.doc.slash.kpi.desc",
    icon: "spend",
    keywords: ["kpi", "metric", "stat", "zhibiao"],
  },
  {
    key: "chart",
    type: "chart",
    category: "data",
    labelKey: "web.note.doc.slash.chart.label",
    descKey: "web.note.doc.slash.chart.desc",
    icon: "generate",
    keywords: ["chart", "graph", "bar", "line", "tubiao"],
  },
  {
    key: "diagram",
    type: "diagram",
    category: "data",
    labelKey: "web.note.doc.slash.diagram.label",
    descKey: "web.note.doc.slash.diagram.desc",
    icon: "branch",
    keywords: ["diagram", "mermaid", "flowchart", "jiagoutu"],
  },
  {
    key: "compare",
    type: "compare",
    category: "data",
    labelKey: "web.note.doc.slash.compare.label",
    descKey: "web.note.doc.slash.compare.desc",
    icon: "diff",
    keywords: ["compare", "diff", "before", "after", "duibi"],
  },
  {
    key: "media",
    type: "media",
    category: "data",
    labelKey: "web.note.doc.slash.media.label",
    descKey: "web.note.doc.slash.media.desc",
    icon: "image",
    keywords: ["media", "image", "audio", "video", "tupian"],
  },
  {
    key: "ai-image",
    type: "media",
    action: "aiImage",
    category: "data",
    labelKey: "web.note.doc.slash.aiImage.label",
    descKey: "web.note.doc.slash.aiImage.desc",
    icon: "generate",
    keywords: ["ai", "image", "generate", "shengtu", "tupian", "peitu"],
  },
  {
    key: "preview",
    type: "preview",
    category: "data",
    labelKey: "web.note.doc.slash.preview.label",
    descKey: "web.note.doc.slash.preview.desc",
    icon: "web",
    keywords: ["preview", "html", "prototype", "yulan"],
  },
  {
    key: "baseEmbed",
    type: "baseEmbed",
    category: "data",
    labelKey: "web.note.doc.slash.baseEmbed.label",
    descKey: "web.note.doc.slash.baseEmbed.desc",
    icon: "folder",
    keywords: ["base", "embed", "database", "duoweiku"],
  },
  {
    key: "reviewTable",
    type: "baseEmbed",
    category: "data",
    labelKey: "web.note.doc.slash.reviewTable.label",
    descKey: "web.note.doc.slash.reviewTable.desc",
    icon: "diff",
    keywords: ["review-table", "review", "visual", "compare", "zoucha", "duibi", "before", "after"],
  },
  {
    key: "issueCard",
    type: "issueCard",
    category: "data",
    labelKey: "web.note.doc.slash.issueCard.label",
    descKey: "web.note.doc.slash.issueCard.desc",
    icon: "issues",
    keywords: ["issue", "card", "gongdan"],
  },
  {
    key: "issueList",
    type: "issueList",
    category: "data",
    labelKey: "web.note.doc.slash.issueList.label",
    descKey: "web.note.doc.slash.issueList.desc",
    icon: "filter",
    keywords: ["issue", "list", "query", "gongdanliebiao"],
  },
];

const SLASH_COMMAND_BY_KEY = new Map(SLASH_COMMANDS.map((item) => [item.key, item]));

let blockIdCounter = 0;
let pendingSlashColumnCount: 2 | 3 | 4 | undefined;

export function setPendingSlashColumnCount(count: 2 | 3 | 4 | undefined): void {
  pendingSlashColumnCount = count;
}

function consumePendingSlashColumnCount(): 2 | 3 | 4 | undefined {
  const val = pendingSlashColumnCount;
  pendingSlashColumnCount = undefined;
  return val;
}

export function makeBlockId(prefix = "blk"): string {
  blockIdCounter += 1;
  return `${prefix}_${Date.now().toString(36)}_${blockIdCounter}`;
}

export function createDefaultBlock(
  type: BlockType,
  opts?: { readonly id?: string; readonly headingLevel?: 1 | 2 | 3; readonly listOrdered?: boolean; readonly columnCount?: 2 | 3 | 4 },
): DocBlock {
  const id = opts?.id ?? makeBlockId();
  switch (type) {
    case "prose":
      return { id, type: "prose", text: "" };
    case "heading":
      return { id, type: "heading", level: opts?.headingLevel ?? 1, text: "" };
    case "list":
      return { id, type: "list", ordered: opts?.listOrdered === true, items: [""] };
    case "todo":
      return { id, type: "todo", checked: false, text: "" };
    case "quote":
      return { id, type: "quote", text: "" };
    case "divider":
      return { id, type: "divider" };
    case "toggle":
      return { id, type: "toggle", title: "", text: "", collapsed: false, children: [] };
    case "callout":
      return { id, type: "callout", tone: "info", text: "" };
    case "code":
      return { id, type: "code", language: "typescript", code: "" };
    case "table":
      return {
        id,
        type: "table",
        headers: ["Column 1", "Column 2"],
        rows: [
          ["", ""],
          ["", ""],
        ],
        alignments: ["left", "left"],
      };
    case "bookmark":
      return { id, type: "bookmark", url: "https://vibevalley.dev", title: "VibeValley" };
    case "toc":
      return { id, type: "toc", maxLevel: 3 };
    case "math":
      return { id, type: "math", expression: "E = mc^2", display: true };
    case "typst":
      return {
        id,
        type: "typst",
        title: "Typst",
        source: "= Typst\n$ sum_(k=1)^n k = (n(n+1)) / 2 $",
      };
    case "svgArtifact":
      return {
        id,
        type: "svgArtifact",
        title: "Interactive Architecture Stage",
        svgMarkup:
          '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 200"><rect data-node="gateway" data-step="1" x="32" y="70" width="140" height="58" rx="10" fill="var(--vv-surface)" stroke="var(--vv-line)" stroke-width="1.5"/><text x="102" y="104" text-anchor="middle" fill="var(--vv-ink)" font-size="14">Gateway</text><path data-edge-from="gateway" data-edge-to="outbox" d="M 172 99 L 250 99" stroke="var(--vv-line)" stroke-width="1.5" fill="none"/><rect data-node="outbox" data-step="2" x="250" y="70" width="150" height="58" rx="10" fill="var(--vv-surface)" stroke="var(--vv-accent)" stroke-width="2"/><text x="325" y="104" text-anchor="middle" fill="var(--vv-ink)" font-size="14">Service + Outbox</text><path data-edge-from="outbox" data-edge-to="feed" d="M 400 99 L 478 99" stroke="var(--vv-line)" stroke-width="1.5" fill="none"/><rect data-node="feed" data-step="3" x="478" y="70" width="130" height="58" rx="10" fill="var(--vv-surface)" stroke="var(--vv-line)" stroke-width="1.5"/><text x="543" y="104" text-anchor="middle" fill="var(--vv-ink)" font-size="14">StateFeed</text></svg>',
        steps: [
          { step: 1, title: "Request Ingress", summary: "Typed validation at gateway", focusNodes: ["gateway"] },
          { step: 2, title: "Atomic Outbox Tx", summary: "Single transaction + outbox enqueue", focusNodes: ["outbox"] },
          { step: 3, title: "Slice Projection", summary: "Dirty mask pushes incremental slices", focusNodes: ["feed"] },
        ],
        annotations: [
          { nodeId: "gateway", title: "Gateway", detail: "Validates inputs once at the boundary and mints request trace.", badge: "HTTP/IPC" },
          { nodeId: "outbox", title: "Service + Outbox", detail: "Persists DB mutation and outbox item atomically.", badge: "SQLite WAL" },
          { nodeId: "feed", title: "StateFeed", detail: "Broadcasts minimal dirty-slice delta to subscribers.", badge: "6 Slices" },
        ],
      };
    case "embed":
      return {
        id,
        type: "embed",
        url: "https://vibevalley.dev",
        mode: "card",
      };
    case "motionScene":
      return {
        id,
        type: "motionScene",
        title: "Dolly 2D Flow",
        durationSecs: 3,
        posterTimeSecs: 1.2,
        height: 240,
        loopPlayback: true,
        source: JSON.stringify(
          {
            version: 1,
            width: 640,
            height: 220,
            duration: 3,
            root: {
              kind: "layout",
              direction: "row",
              gap: 24,
              padding: 28,
              align: "center",
              justify: "center",
              children: [
                { id: "n1", kind: "rect", width: 140, height: 64, radius: 10, fill: "var(--vv-surface)", stroke: "var(--vv-line)", label: "Input" },
                {
                  id: "n2",
                  kind: "rect",
                  width: 150,
                  height: 64,
                  radius: 10,
                  fill: "var(--vv-accent-soft)",
                  stroke: "var(--vv-accent)",
                  label: "Dolly 2D",
                },
                { id: "n3", kind: "rect", width: 140, height: 64, radius: 10, fill: "var(--vv-surface)", stroke: "var(--vv-ok)", label: "SVG Frame" },
              ],
            },
          },
          null,
          2,
        ),
      };
    case "widget":
      return {
        id,
        type: "widget",
        widgetId: `w_${id}`,
        title: "QuickJS Widget",
        source:
          "export function render(state, ctx) {\n  const count = state.get('count', 0);\n  return vv.ui.Card({ children: [vv.ui.Metric({ label: 'Count', value: String(count) }), vv.ui.Button({ label: '+1', onPress: () => state.set('count', count + 1) })] });\n}\n",
        height: 180,
      };
    case "columns": {
      const colCount = opts?.columnCount ?? consumePendingSlashColumnCount() ?? 2;
      const columns: DocColumn[] = Array.from({ length: colCount }, () => ({
        blocks: [{ id: makeBlockId("col"), type: "prose", text: "" }],
        widthRatio: 1,
      }));
      return { id, type: "columns", columns };
    }
    case "pageBreak":
      return { id, type: "pageBreak", title: "Next Slide", speakerNotes: "" };
    case "kpi":
      return {
        id,
        type: "kpi",
        items: [{ label: "Metric", value: "0", delta: "+0%", tone: "ok" }],
      };
    case "chart":
      return {
        id,
        type: "chart",
        title: "Metrics",
        kind: "bar",
        labels: ["Mon", "Tue", "Wed"],
        series: [{ name: "Series 1", data: [12, 18, 24] }],
      };
    case "diagram":
      return {
        id,
        type: "diagram",
        title: "Flow",
        source: "flowchart LR\n  A[Start] --> B[Done]",
      };
    case "compare":
      return {
        id,
        type: "compare",
        title: "Visual Compare",
        beforeLabel: "Before",
        afterLabel: "After",
        beforeAsset: "",
        afterAsset: "",
      };
    case "media":
      return { id, type: "media", mediaKind: "image", src: "", caption: "" };
    case "preview":
      return { id, type: "preview", entry: "structure/index.html", height: 280, title: "Preview" };
    case "baseEmbed":
      return { id, type: "baseEmbed", noteId: noteId("") };
    case "issueCard":
      return { id, type: "issueCard", issueId: issueId("") };
    case "issueList":
      return { id, type: "issueList", limit: 10 };
  }
}

function slashCategoryLabel(category: SlashCategory): string {
  switch (category) {
    case "basic":
      return t("web.note.doc.slashCat.basic");
    case "structure":
      return t("web.note.doc.slashCat.structure");
    case "data":
      return t("web.note.doc.slashCat.data");
  }
}

export function slashCommandLabel(key: string): string {
  const item = SLASH_COMMAND_BY_KEY.get(key);
  return item ? t(item.labelKey) : key;
}

export function slashCommandDesc(key: string): string {
  const item = SLASH_COMMAND_BY_KEY.get(key);
  return item ? t(item.descKey) : "";
}

export function filterSlashCommands(query: string): readonly SlashCommandItem[] {
  const q = query.trim().toLowerCase();
  if (!q) return SLASH_COMMANDS;
  return SLASH_COMMANDS.filter((item) => matches(q, [t(item.labelKey), t(item.descKey), item.type, item.shortcut, ...item.keywords]));
}

export function groupSlashCommands(
  items: readonly SlashCommandItem[],
): readonly { readonly category: SlashCategory; readonly label: string; readonly items: readonly SlashCommandItem[] }[] {
  const out: { category: SlashCategory; label: string; items: SlashCommandItem[] }[] = [];
  for (const cat of SLASH_CATEGORIES) {
    const matched = items.filter((item) => item.category === cat);
    if (matched.length > 0) {
      out.push({ category: cat, label: slashCategoryLabel(cat), items: matched });
    }
  }
  return out;
}

interface MarkdownRuleResult {
  readonly block: DocBlock;
}

/** Matches Notion-style Markdown prefix shortcuts in a `prose` block. */
export function matchMarkdownInputRule(text: string, blockId: string, onEnter = false): MarkdownRuleResult | undefined {
  if (/^###\s(.*)$/u.test(text)) {
    const m = /^###\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "heading", level: 3, text: m?.[1] ?? "" } };
  }
  if (/^##\s(.*)$/u.test(text)) {
    const m = /^##\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "heading", level: 2, text: m?.[1] ?? "" } };
  }
  if (/^#\s(.*)$/u.test(text)) {
    const m = /^#\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "heading", level: 1, text: m?.[1] ?? "" } };
  }
  if (/^-\s\[x\]\s(.*)$/iu.test(text)) {
    const m = /^-\s\[x\]\s(.*)$/iu.exec(text);
    return { block: { id: blockId, type: "todo", checked: true, text: m?.[1] ?? "" } };
  }
  if (/^(?:-\s)?\[\s?\]\s(.*)$/u.test(text)) {
    const m = /^(?:-\s)?\[\s?\]\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "todo", checked: false, text: m?.[1] ?? "" } };
  }
  if (/^[-*]\s(.*)$/u.test(text)) {
    const m = /^[-*]\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "list", ordered: false, items: [m?.[1] ?? ""] } };
  }
  if (/^1\.\s(.*)$/u.test(text)) {
    const m = /^1\.\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "list", ordered: true, items: [m?.[1] ?? ""] } };
  }
  if (/^>\s(.*)$/u.test(text)) {
    const m = /^>\s(.*)$/u.exec(text);
    return { block: { id: blockId, type: "quote", text: m?.[1] ?? "" } };
  }
  if (text === "---" || text === "***") {
    return { block: { id: blockId, type: "divider" } };
  }
  if (text === "$$" || text === "$$ ") {
    return { block: { id: blockId, type: "math", expression: "", display: true } };
  }
  const fenceMatch = onEnter ? /^```([a-zA-Z0-9_-]*)$/u.exec(text.trim()) : /^```([a-zA-Z0-9_-]*)\s$/u.exec(text);
  if (fenceMatch || text === "```") {
    const lang = (fenceMatch?.[1] ?? "").trim();
    if (lang.toLowerCase() === "mermaid") {
      return { block: { id: blockId, type: "diagram", source: "flowchart LR\n  A --> B" } };
    }
    if (lang.toLowerCase() === "typst") {
      return { block: { id: blockId, type: "typst", source: "" } };
    }
    if (lang.toLowerCase() === "svg-artifact" || lang.toLowerCase() === "svgartifact") {
      return { block: createDefaultBlock("svgArtifact", { id: blockId }) };
    }
    if (lang.toLowerCase() === "dolly") {
      return { block: createDefaultBlock("motionScene", { id: blockId }) };
    }
    if (lang.toLowerCase() === "embed") {
      return { block: createDefaultBlock("embed", { id: blockId }) };
    }
    return { block: { id: blockId, type: "code", language: lang || "plaintext", code: "" } };
  }
  return undefined;
}

interface SlashTrigger {
  readonly query: string;
  readonly triggerIndex: number;
}

export function detectSlashTrigger(text: string, caretOffset?: number): SlashTrigger | undefined {
  const head = caretOffset !== undefined ? text.slice(0, Math.max(0, Math.min(text.length, caretOffset))) : text;
  const m = /(?:^|\s)\/([^\s/]*)$/u.exec(head);
  if (!m) return undefined;
  const full = m[0];
  const slashOffset = full.indexOf("/");
  return {
    query: m[1] ?? "",
    triggerIndex: m.index + slashOffset,
  };
}

export function stripSlashTrigger(text: string, triggerIndex: number, endIndex?: number): string {
  const before = text.slice(0, triggerIndex);
  if (endIndex === undefined || endIndex >= text.length) {
    return before.trimEnd();
  }
  const after = text.slice(Math.max(triggerIndex, endIndex));
  if (after.length === 0) return before.trimEnd();
  if (before.endsWith(" ") && after.startsWith(" ")) {
    return `${before.slice(0, -1)}${after}`;
  }
  return `${before}${after}`.trim();
}

export type WikilinkMode = "wikilink" | "embed" | "issue";

interface WikilinkTrigger {
  readonly mode: WikilinkMode;
  readonly query: string;
  readonly startIndex: number;
}

export function detectWikilinkTrigger(text: string, caretOffset?: number): WikilinkTrigger | undefined {
  const head = caretOffset !== undefined ? text.slice(0, Math.max(0, Math.min(text.length, caretOffset))) : text;
  const embed = /!\[\[([^[\]]*)$/u.exec(head);
  if (embed) {
    return { mode: "embed", query: embed[1] ?? "", startIndex: embed.index };
  }
  const wiki = /\[\[([^[\]]*)$/u.exec(head);
  if (wiki) {
    return { mode: "wikilink", query: wiki[1] ?? "", startIndex: wiki.index };
  }
  const issue = /(?:^|[\s([,:;])#([a-zA-Z0-9_-]*)$/u.exec(head);
  if (issue) {
    const hashOffset = issue[0].lastIndexOf("#");
    return { mode: "issue", query: issue[1] ?? "", startIndex: issue.index + hashOffset };
  }
  return undefined;
}

export function formatWikilinkToken(kind: "note" | "issue", id: string, label: string, embed = false): string {
  const cleanLabel = label.replaceAll("|", "/").replaceAll("]]", "").trim();
  const prefix = embed ? "![[" : "[[";
  return cleanLabel ? `${prefix}${kind}:${id}|${cleanLabel}]]` : `${prefix}${kind}:${id}]]`;
}

function applyWikilinkReplacementWithCaret(
  text: string,
  startIndex: number,
  token: string,
  endIndex?: number,
): { readonly text: string; readonly caret: number } {
  const before = text.slice(0, startIndex);
  const after = endIndex !== undefined ? text.slice(Math.max(startIndex, endIndex)) : "";
  const needsLeadingSpace = before.length > 0 && !/\s$/u.test(before) && !before.endsWith("(") && !before.endsWith("[");
  const needsTrailingSpace = after.length === 0 || (!/^\s/u.test(after) && !/^[.,!?;:)\]，。、；：！？）】」』》]/u.test(after));
  const inserted = `${needsLeadingSpace ? " " : ""}${token}${needsTrailingSpace ? " " : ""}`;
  return {
    text: `${before}${inserted}${after}`,
    caret: before.length + inserted.length,
  };
}

export function applyWikilinkReplacement(text: string, startIndex: number, token: string, endIndex?: number): string {
  return applyWikilinkReplacementWithCaret(text, startIndex, token, endIndex).text;
}

export type InlineSegment =
  | { readonly kind: "text"; readonly value: string }
  | { readonly kind: "note"; readonly id: string; readonly label: string; readonly embed: boolean }
  | { readonly kind: "issue"; readonly id: string; readonly label: string; readonly embed: boolean }
  | { readonly kind: "issueNumber"; readonly number: number };

export type InlineStyleKind = "plain" | "bold" | "italic" | "code" | "strike";

interface InlineStyleRun {
  readonly kind: InlineStyleKind;
  readonly value: string;
}

const INLINE_TOKEN_RE = /(!?\[\[(?:(note|issue):([^\]|]+?)|#(\d+))(?:\|([^\]]*))?\]\])|((?:^|[\s([,:;/，。、；：！？（【「『《])#(\d+)(?![a-zA-Z0-9_]))/gu;
const INLINE_MARKDOWN_RE = /(\*\*([^*\n]+?)\*\*)|(`([^`\n]+?)`)|(~~([^~\n]+?)~~)|(\*([^*\n]+?)\*)/gu;

export function hasInlineRichTokens(text: string): boolean {
  if (!text) return false;
  if (text.includes("[[")) return true;
  if (/(?:^|[\s([,:;，。、；：！？（【「『《])#\d+/u.test(text) || /#\d+\/#\d+/u.test(text)) return true;
  return /\*\*[^*\n]+?\*\*|`[^`\n]+?`|~~[^~\n]+?~~/u.test(text);
}

export function parseInlineMarkdownRuns(text: string): readonly InlineStyleRun[] {
  if (!text) return [];
  const out: InlineStyleRun[] = [];
  let cursor = 0;
  INLINE_MARKDOWN_RE.lastIndex = 0;
  for (;;) {
    const m = INLINE_MARKDOWN_RE.exec(text);
    if (!m) break;
    if (m.index > cursor) {
      out.push({ kind: "plain", value: text.slice(cursor, m.index) });
    }
    if (m[2] !== undefined) {
      out.push({ kind: "bold", value: m[2] });
    } else if (m[4] !== undefined) {
      out.push({ kind: "code", value: m[4] });
    } else if (m[6] !== undefined) {
      out.push({ kind: "strike", value: m[6] });
    } else if (m[8] !== undefined) {
      out.push({ kind: "italic", value: m[8] });
    }
    cursor = m.index + m[0].length;
  }
  if (cursor < text.length) {
    out.push({ kind: "plain", value: text.slice(cursor) });
  }
  return out;
}

export function parseInlineLinkSegments(text: string): readonly InlineSegment[] {
  if (!text) return [];
  const out: InlineSegment[] = [];
  let cursor = 0;
  INLINE_TOKEN_RE.lastIndex = 0;
  for (;;) {
    const m = INLINE_TOKEN_RE.exec(text);
    if (!m) break;
    if (m[1] !== undefined) {
      if (m.index > cursor) {
        out.push({ kind: "text", value: text.slice(cursor, m.index) });
      }
      const embed = m[1].startsWith("!");
      const alias = m[5]?.trim() ?? "";
      if (m[4] !== undefined) {
        out.push({ kind: "issueNumber", number: Number.parseInt(m[4], 10) });
      } else {
        const kind = m[2] === "note" ? "note" : "issue";
        const rawId = (m[3] ?? "").trim();
        const id = kind === "issue" ? rawId.replace(/^#/u, "") : rawId;
        out.push({
          kind,
          id,
          label: alias || (kind === "issue" ? `#${id}` : id),
          embed,
        });
      }
      cursor = m.index + m[1].length;
    } else if (m[6] !== undefined && m[7] !== undefined) {
      const hashPos = m[6].lastIndexOf("#");
      const tokenStart = m.index + hashPos;
      if (!isValidHashIssueBoundary(text.slice(0, tokenStart), true)) {
        continue;
      }
      if (tokenStart > cursor) {
        out.push({ kind: "text", value: text.slice(cursor, tokenStart) });
      }
      const num = Number.parseInt(m[7], 10);
      out.push({ kind: "issueNumber", number: num });
      cursor = tokenStart + 1 + m[7].length;
    }
  }
  if (cursor < text.length) {
    out.push({ kind: "text", value: text.slice(cursor) });
  }
  return out;
}

interface TurnIntoOption {
  readonly key: string;
  readonly type: BlockType;
  readonly headingLevel?: 1 | 2 | 3;
  readonly listOrdered?: boolean;
  readonly icon: IconName;
}

const TURN_INTO_KEYS: readonly string[] = [
  "prose",
  "heading-1",
  "heading-2",
  "heading-3",
  "list-bullet",
  "list-ordered",
  "todo",
  "quote",
  "toggle",
  "callout",
  "code",
  "math",
];

export const TURN_INTO_OPTIONS: readonly TurnIntoOption[] = TURN_INTO_KEYS.flatMap((key) => {
  const item = SLASH_COMMAND_BY_KEY.get(key);
  if (!item) return [];
  return [
    {
      key: item.key,
      type: item.type,
      ...(item.headingLevel !== undefined ? { headingLevel: item.headingLevel } : {}),
      ...(item.listOrdered !== undefined ? { listOrdered: item.listOrdered } : {}),
      icon: item.icon,
    },
  ];
});

const FORMAT_BAR_TURN_INTO_KEYS: ReadonlySet<string> = new Set([
  "prose",
  "heading-1",
  "heading-2",
  "heading-3",
  "list-bullet",
  "list-ordered",
  "todo",
  "quote",
  "callout",
]);

/** The text blocks the inline format bar converts between; code, math and toggles stay in the gutter menu. */
export const FORMAT_BAR_TURN_INTO_OPTIONS: readonly TurnIntoOption[] = TURN_INTO_OPTIONS.filter((opt) => FORMAT_BAR_TURN_INTO_KEYS.has(opt.key));

function extractBlockText(block: DocBlock): string {
  switch (block.type) {
    case "prose":
    case "heading":
    case "todo":
    case "quote":
    case "callout":
      return block.text;
    case "list":
      return block.items.join("\n");
    case "toggle":
      return block.title || block.text;
    case "code":
      return block.code;
    case "math":
      return block.expression;
    case "typst":
      return block.source;
    case "svgArtifact":
      return block.title ?? "";
    case "embed":
      return block.meta?.title || block.url;
    case "motionScene":
      return block.title ?? block.source;
    case "widget":
      return block.title ?? block.widgetId;
    case "diagram":
      return block.source;
    case "bookmark":
      return block.title || block.url;
    case "pageBreak":
      return block.title ?? "";
    case "table":
      return block.headers.join(" | ");
    case "kpi":
      return block.items.map((i) => `${i.label}: ${i.value}`).join(", ");
    case "chart":
    case "compare":
    case "preview":
      return block.title ?? "";
    case "media":
      return block.caption ?? "";
    case "divider":
    case "toc":
    case "columns":
    case "baseEmbed":
    case "issueCard":
    case "issueList":
      return "";
  }
}

export function extractBlockTitle(block: DocBlock): string {
  const raw = extractBlockText(block).split(/\r?\n/u)[0]?.trim() ?? "";
  return raw || `Block ${block.type}`;
}

export function turnBlockInto(block: DocBlock, targetType: BlockType, opts?: { readonly headingLevel?: 1 | 2 | 3; readonly listOrdered?: boolean }): DocBlock {
  const text = extractBlockText(block);
  const extra = block.children !== undefined && block.children.length > 0 ? { children: block.children } : {};
  switch (targetType) {
    case "prose":
      return { id: block.id, type: "prose", text, ...extra };
    case "heading":
      return {
        id: block.id,
        type: "heading",
        level: opts?.headingLevel ?? (block.type === "heading" ? block.level : 1),
        text: text.replaceAll("\n", " "),
        ...extra,
      };
    case "list": {
      const items = text ? text.split(/\r?\n/u) : [""];
      return { id: block.id, type: "list", ordered: opts?.listOrdered === true, items, ...extra };
    }
    case "todo":
      return { id: block.id, type: "todo", checked: block.type === "todo" ? block.checked : false, text: text.replaceAll("\n", " "), ...extra };
    case "quote":
      return {
        id: block.id,
        type: "quote",
        text,
        ...(block.type === "quote" && block.attribution !== undefined ? { attribution: block.attribution } : {}),
        ...extra,
      };
    case "toggle":
      return {
        id: block.id,
        type: "toggle",
        title: block.type === "toggle" ? block.title : (text.split(/\r?\n/u)[0] ?? ""),
        text: block.type === "toggle" ? block.text : text.split(/\r?\n/u).slice(1).join("\n"),
        collapsed: block.collapsed ?? false,
        children: block.children ?? [],
      };
    case "callout":
      return { id: block.id, type: "callout", tone: block.type === "callout" ? block.tone : "info", text, ...extra };
    case "code":
      return { id: block.id, type: "code", language: block.type === "code" ? block.language : "plaintext", code: text, ...extra };
    case "math":
      return { id: block.id, type: "math", expression: text, display: true, ...extra };
    case "typst":
      return { id: block.id, type: "typst", source: text || "= Typst\n", ...extra };
    case "diagram":
      return { id: block.id, type: "diagram", source: text || "flowchart LR\n  A --> B", ...extra };
    default:
      return createDefaultBlock(targetType, { id: block.id });
  }
}

function cloneBlockWithFreshIds(block: DocBlock): DocBlock {
  const id = makeBlockId();
  const children = block.children?.map(cloneBlockWithFreshIds);
  if (block.type === "columns") {
    return {
      ...block,
      id,
      columns: block.columns.map((col) => ({ ...col, blocks: col.blocks.map(cloneBlockWithFreshIds) })),
      ...(children !== undefined ? { children } : {}),
    };
  }
  return {
    ...block,
    id,
    ...(children !== undefined ? { children } : {}),
  };
}

function mapColumnBlocks(columns: readonly DocColumn[], fn: (blocks: readonly DocBlock[]) => DocBlock[]): DocColumn[] {
  return columns.map((col) => ({ ...col, blocks: fn(col.blocks) }));
}

export function insertBlockAfter(blocks: readonly DocBlock[], afterId: string | undefined, newBlock: DocBlock): DocBlock[] {
  if (afterId === undefined) return [...blocks, newBlock];
  const res = insertBlockAfterRec(blocks, afterId, newBlock);
  return res.inserted ? res.blocks : [...res.blocks, newBlock];
}

export function insertBlockBefore(blocks: readonly DocBlock[], beforeId: string | undefined, newBlock: DocBlock): DocBlock[] {
  if (beforeId === undefined) return [newBlock, ...blocks];
  const res = insertBlockBeforeRec(blocks, beforeId, newBlock);
  return res.inserted ? res.blocks : [newBlock, ...res.blocks];
}

function insertBlockBeforeRec(blocks: readonly DocBlock[], beforeId: string, newBlock: DocBlock): { readonly blocks: DocBlock[]; readonly inserted: boolean } {
  let inserted = false;
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (!inserted && b.id === beforeId) {
      out.push(newBlock);
      inserted = true;
    }
    let next = b;
    if (!inserted && b.children && b.children.length > 0) {
      const childRes = insertBlockBeforeRec(b.children, beforeId, newBlock);
      if (childRes.inserted) {
        inserted = true;
        next = { ...b, children: childRes.blocks };
      }
    }
    if (!inserted && b.type === "columns") {
      let colMatched = false;
      const cols: DocColumn[] = [];
      for (const col of b.columns) {
        if (!inserted) {
          const colRes = insertBlockBeforeRec(col.blocks, beforeId, newBlock);
          if (colRes.inserted) {
            inserted = true;
            colMatched = true;
          }
          cols.push({ ...col, blocks: colRes.blocks });
        } else {
          cols.push(col);
        }
      }
      if (colMatched) next = { ...b, columns: cols };
    }
    out.push(next);
  }
  return { blocks: out, inserted };
}

function insertBlockAfterRec(blocks: readonly DocBlock[], afterId: string, newBlock: DocBlock): { readonly blocks: DocBlock[]; readonly inserted: boolean } {
  let inserted = false;
  const out: DocBlock[] = [];
  for (const b of blocks) {
    let next = b;
    if (!inserted && b.children && b.children.length > 0) {
      const childRes = insertBlockAfterRec(b.children, afterId, newBlock);
      if (childRes.inserted) {
        inserted = true;
        next = { ...b, children: childRes.blocks };
      }
    }
    if (!inserted && b.type === "columns") {
      let colMatched = false;
      const cols: DocColumn[] = [];
      for (const col of b.columns) {
        if (!inserted) {
          const colRes = insertBlockAfterRec(col.blocks, afterId, newBlock);
          if (colRes.inserted) {
            inserted = true;
            colMatched = true;
          }
          cols.push({ ...col, blocks: colRes.blocks });
        } else {
          cols.push(col);
        }
      }
      if (colMatched) next = { ...b, columns: cols };
    }
    out.push(next);
    if (!inserted && b.id === afterId) {
      out.push(newBlock);
      inserted = true;
    }
  }
  return { blocks: out, inserted };
}

export function replaceBlockById(blocks: readonly DocBlock[], id: string, updater: (block: DocBlock) => DocBlock): DocBlock[] {
  return mapBlocks(blocks, (b) => (b.id === id ? updater(b) : b));
}

export function deleteBlockById(blocks: readonly DocBlock[], id: string): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.id === id) continue;
    let next = b;
    if (next.children) {
      next = { ...next, children: deleteBlockById(next.children, id) };
    }
    if (next.type === "columns") {
      next = { ...next, columns: mapColumnBlocks(next.columns, (colBlocks) => deleteBlockById(colBlocks, id)) };
    }
    out.push(next);
  }
  return out;
}

export function moveBlockById(blocks: readonly DocBlock[], id: string, direction: "up" | "down"): DocBlock[] {
  const idx = blocks.findIndex((b) => b.id === id);
  if (idx !== -1) {
    const target = direction === "up" ? idx - 1 : idx + 1;
    if (target < 0 || target >= blocks.length) return [...blocks];
    const next = [...blocks];
    const a = next[idx];
    const b = next[target];
    if (a !== undefined && b !== undefined) {
      next[idx] = b;
      next[target] = a;
    }
    return next;
  }
  return blocks.map((b) => {
    let next = b;
    if (next.children) {
      next = { ...next, children: moveBlockById(next.children, id, direction) };
    }
    if (next.type === "columns") {
      next = { ...next, columns: mapColumnBlocks(next.columns, (colBlocks) => moveBlockById(colBlocks, id, direction)) };
    }
    return next;
  });
}

export function duplicateBlockById(blocks: readonly DocBlock[], id: string): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.id === id) {
      out.push(b, cloneBlockWithFreshIds(b));
      continue;
    }
    let next = b;
    if (next.children) {
      next = { ...next, children: duplicateBlockById(next.children, id) };
    }
    if (next.type === "columns") {
      next = { ...next, columns: mapColumnBlocks(next.columns, (colBlocks) => duplicateBlockById(colBlocks, id)) };
    }
    out.push(next);
  }
  return out;
}

export function appendChildToToggle(blocks: readonly DocBlock[], toggleId: string, child: DocBlock): DocBlock[] {
  return replaceBlockById(blocks, toggleId, (b) => ({
    ...b,
    collapsed: false,
    children: [...(b.children ?? []), child],
  }));
}

export type ColumnsBlock = Extract<DocBlock, { type: "columns" }>;

export function setColumnsCount(block: ColumnsBlock, count: 2 | 3 | 4): ColumnsBlock {
  const cols = block.columns.map((c) => ({ ...c }));
  while (cols.length < count) {
    cols.push({ blocks: [{ id: makeBlockId("col"), type: "prose", text: "" }], widthRatio: 1 });
  }
  if (cols.length > count) {
    const trimmed = cols.slice(0, count);
    const overflow = cols.slice(count).flatMap((c) => c.blocks);
    const last = trimmed[count - 1];
    if (last !== undefined && overflow.length > 0) {
      trimmed[count - 1] = { ...last, blocks: [...last.blocks, ...overflow] };
    }
    return { ...block, columns: trimmed };
  }
  return { ...block, columns: cols };
}

export function insertColumnAt(block: ColumnsBlock, index: number): ColumnsBlock {
  if (block.columns.length >= 4) return block;
  const clamped = Math.max(0, Math.min(block.columns.length, index));
  const nextCols = [...block.columns];
  nextCols.splice(clamped, 0, { blocks: [{ id: makeBlockId("col"), type: "prose", text: "" }], widthRatio: 1 });
  return { ...block, columns: nextCols };
}

export function removeColumnAt(blocks: readonly DocBlock[], columnsBlockId: string, colIndex: number): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.id === columnsBlockId && b.type === "columns") {
      if (colIndex < 0 || colIndex >= b.columns.length) {
        out.push(b);
        continue;
      }
      if (b.columns.length <= 2) {
        const remaining = b.columns.flatMap((c) => c.blocks);
        out.push(...remaining);
        continue;
      }
      const removedBlocks = b.columns[colIndex]?.blocks ?? [];
      const nextCols = b.columns.filter((_, idx) => idx !== colIndex);
      const mergeIdx = Math.min(colIndex, nextCols.length - 1);
      if (removedBlocks.length > 0 && nextCols[mergeIdx] !== undefined) {
        const target = nextCols[mergeIdx];
        nextCols[mergeIdx] = { ...target, blocks: [...target.blocks, ...removedBlocks] };
      }
      out.push({ ...b, columns: nextCols });
      continue;
    }
    let next = b;
    if (next.children) {
      next = { ...next, children: removeColumnAt(next.children, columnsBlockId, colIndex) };
    }
    out.push(next);
  }
  return out;
}

export function setColumnsRatioPreset(block: ColumnsBlock, ratios: readonly number[]): ColumnsBlock {
  const nextCols = block.columns.map((col, idx) => {
    const ratio = ratios[idx] ?? 1;
    return { ...col, widthRatio: ratio };
  });
  return { ...block, columns: nextCols };
}

export function resetColumnsRatio(block: ColumnsBlock): ColumnsBlock {
  return {
    ...block,
    columns: block.columns.map((col) => {
      const { widthRatio: _removed, ...rest } = col;
      return rest;
    }),
  };
}

export function updateColumnWidthRatios(block: ColumnsBlock, ratios: readonly number[]): ColumnsBlock {
  return {
    ...block,
    columns: block.columns.map((col, idx) => {
      const nextRatio = ratios[idx];
      return nextRatio !== undefined && Number.isFinite(nextRatio) && nextRatio > 0 ? { ...col, widthRatio: Math.round(nextRatio * 100) / 100 } : col;
    }),
  };
}

export function unstackColumnsById(blocks: readonly DocBlock[], columnsBlockId: string): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.id === columnsBlockId && b.type === "columns") {
      const flat = b.columns.flatMap((c) => c.blocks);
      if (flat.length > 0) {
        out.push(...flat);
      }
      continue;
    }
    let next = b;
    if (next.children) {
      next = { ...next, children: unstackColumnsById(next.children, columnsBlockId) };
    }
    out.push(next);
  }
  return out;
}

function findAndRemoveBlock(blocks: readonly DocBlock[], targetId: string): { readonly blocks: DocBlock[]; readonly removed?: DocBlock | undefined } {
  let removed: DocBlock | undefined;
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.id === targetId) {
      removed = b;
      continue;
    }
    let next = b;
    if (removed === undefined && next.children) {
      const res = findAndRemoveBlock(next.children, targetId);
      if (res.removed !== undefined) {
        removed = res.removed;
        next = { ...next, children: res.blocks };
      }
    }
    if (removed === undefined && next.type === "columns") {
      const cols: DocColumn[] = [];
      let colMatched = false;
      for (const col of next.columns) {
        if (removed === undefined) {
          const res = findAndRemoveBlock(col.blocks, targetId);
          if (res.removed !== undefined) {
            removed = res.removed;
            colMatched = true;
          }
          cols.push({ ...col, blocks: res.blocks });
        } else {
          cols.push(col);
        }
      }
      if (colMatched) {
        next = { ...next, columns: cols };
      }
    }
    out.push(next);
  }
  return { blocks: out, removed };
}

function pruneEmptyColumnsContainers(blocks: readonly DocBlock[]): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.type === "columns") {
      const totalInner = b.columns.reduce((acc, col) => acc + col.blocks.length, 0);
      if (totalInner === 0) continue;
    }
    let next = b;
    if (next.children) {
      next = { ...next, children: pruneEmptyColumnsContainers(next.children) };
    }
    out.push(next);
  }
  return out;
}

export type BlockDropTarget =
  | { readonly kind: "before"; readonly targetBlockId: string }
  | { readonly kind: "after"; readonly targetBlockId: string }
  | { readonly kind: "column-left"; readonly targetBlockId: string }
  | { readonly kind: "column-right"; readonly targetBlockId: string }
  | { readonly kind: "into-column"; readonly columnsBlockId: string; readonly colIndex: number };

function findBlockShallowOrNested(blocks: readonly DocBlock[], id: string): DocBlock | undefined {
  let found: DocBlock | undefined;
  visitBlocks(blocks, (b) => {
    if (found === undefined && b.id === id) found = b;
  });
  return found;
}

function isDescendantBlock(container: DocBlock, targetId: string): boolean {
  let matched = false;
  if (container.type === "columns") {
    for (const col of container.columns) {
      visitBlocks(col.blocks, (b) => {
        if (b.id === targetId) matched = true;
      });
    }
  }
  if (container.children) {
    visitBlocks(container.children, (b) => {
      if (b.id === targetId) matched = true;
    });
  }
  return matched;
}

/** Moves `draggedId` onto `target`, creating 2-column layouts on `column-left`/`column-right` and preventing nested `Columns`. */
export function moveBlockToDropTarget(blocks: readonly DocBlock[], draggedId: string, target: BlockDropTarget): DocBlock[] {
  const draggedBlock = findBlockShallowOrNested(blocks, draggedId);
  if (!draggedBlock) return [...blocks];

  if (target.kind === "before" || target.kind === "after") {
    if (draggedId === target.targetBlockId) return [...blocks];
    if (isDescendantBlock(draggedBlock, target.targetBlockId)) return [...blocks];
    const removedRes = findAndRemoveBlock(blocks, draggedId);
    if (!removedRes.removed) return [...blocks];
    const inserted =
      target.kind === "before"
        ? insertBlockBefore(removedRes.blocks, target.targetBlockId, removedRes.removed)
        : insertBlockAfter(removedRes.blocks, target.targetBlockId, removedRes.removed);
    return pruneEmptyColumnsContainers(inserted);
  }

  if (draggedBlock.type === "columns") {
    return [...blocks];
  }

  if (target.kind === "into-column") {
    if (draggedId === target.columnsBlockId) return [...blocks];
    const removedRes = findAndRemoveBlock(blocks, draggedId);
    if (!removedRes.removed) return [...blocks];
    const moved = removedRes.removed;
    const updated = replaceBlockById(removedRes.blocks, target.columnsBlockId, (colBlock) => {
      if (colBlock.type !== "columns") return colBlock;
      const clampedIdx = Math.max(0, Math.min(colBlock.columns.length - 1, target.colIndex));
      return {
        ...colBlock,
        columns: colBlock.columns.map((col, idx) => (idx === clampedIdx ? { ...col, blocks: [...col.blocks, moved] } : col)),
      };
    });
    return pruneEmptyColumnsContainers(updated);
  }

  if (draggedId === target.targetBlockId) return [...blocks];
  const targetBlock = findBlockShallowOrNested(blocks, target.targetBlockId);
  if (!targetBlock || targetBlock.type === "columns") return [...blocks];
  // Do not synthesize a nested Columns inside an existing Columns container.
  const targetInsideColumns = blocks.some((b) => b.type === "columns" && isDescendantBlock(b, target.targetBlockId));
  if (targetInsideColumns) {
    const hostColumns = blocks.find((b) => b.type === "columns" && isDescendantBlock(b, target.targetBlockId));
    if (hostColumns && hostColumns.type === "columns") {
      if (hostColumns.columns.length >= 4) return [...blocks];
      const removedRes = findAndRemoveBlock(blocks, draggedId);
      if (!removedRes.removed) return [...blocks];
      const moved = removedRes.removed;
      const targetColIdx = hostColumns.columns.findIndex((c) => c.blocks.some((cb) => cb.id === target.targetBlockId));
      const insertColIdx = target.kind === "column-left" ? Math.max(0, targetColIdx) : Math.max(0, targetColIdx) + 1;
      const updated = replaceBlockById(removedRes.blocks, hostColumns.id, (colBlock) => {
        if (colBlock.type !== "columns") return colBlock;
        const nextCols = [...colBlock.columns];
        nextCols.splice(insertColIdx, 0, { blocks: [moved], widthRatio: 1 });
        return { ...colBlock, columns: nextCols };
      });
      return pruneEmptyColumnsContainers(updated);
    }
    return [...blocks];
  }

  const removedRes = findAndRemoveBlock(blocks, draggedId);
  if (!removedRes.removed) return [...blocks];
  const moved = removedRes.removed;
  const synthesized = replaceBlockById(removedRes.blocks, target.targetBlockId, (tb) => {
    const leftBlocks = target.kind === "column-left" ? [moved] : [tb];
    const rightBlocks = target.kind === "column-left" ? [tb] : [moved];
    return {
      id: makeBlockId("cols"),
      type: "columns",
      columns: [
        { blocks: leftBlocks, widthRatio: 1 },
        { blocks: rightBlocks, widthRatio: 1 },
      ],
    };
  });
  return pruneEmptyColumnsContainers(synthesized);
}

type TableBlock = Extract<DocBlock, { type: "table" }>;

export const DEFAULT_TABLE_COL_WIDTH = 180;
export const MIN_TABLE_COL_WIDTH = 96;
export const DEFAULT_TABLE_ROW_HEIGHT = 34;
export const MIN_TABLE_ROW_HEIGHT = 28;

function distributeProportionalWidths(weights: readonly number[], targetTotal: number, minColWidth: number): number[] {
  const count = weights.length;
  if (count === 0) return [];
  const effectiveMin = targetTotal >= count * minColWidth ? minColWidth : Math.max(1, Math.floor(targetTotal / count));
  const rawSum = weights.reduce((acc, w) => acc + w, 0);
  if (rawSum <= 0) {
    const base = Math.floor(targetTotal / count);
    const rem = targetTotal - base * count;
    return weights.map((_, idx) => base + (idx < rem ? 1 : 0));
  }

  // Iteratively lock columns that would fall below effectiveMin so remaining columns share remaining budget proportionally.
  const locked: (number | undefined)[] = Array.from({ length: count }, () => undefined);
  let remainingBudget = targetTotal;
  let unlockedWeightSum = rawSum;

  for (;;) {
    let newlyLocked = false;
    for (let i = 0; i < count; i += 1) {
      if (locked[i] !== undefined) continue;
      const w = weights[i] ?? 0;
      const share = (w / unlockedWeightSum) * remainingBudget;
      if (share < effectiveMin) {
        locked[i] = effectiveMin;
        remainingBudget -= effectiveMin;
        unlockedWeightSum -= w;
        newlyLocked = true;
      }
    }
    if (!newlyLocked || unlockedWeightSum <= 0) break;
  }

  const out: number[] = Array.from({ length: count }, () => 0);
  const remainders: { readonly idx: number; readonly frac: number }[] = [];
  let allocated = 0;

  for (let i = 0; i < count; i += 1) {
    const fixed = locked[i];
    if (fixed !== undefined) {
      out[i] = fixed;
      allocated += fixed;
    } else {
      const w = weights[i] ?? 0;
      const exact = unlockedWeightSum > 0 ? (w / unlockedWeightSum) * remainingBudget : effectiveMin;
      const floored = Math.max(effectiveMin, Math.floor(exact));
      out[i] = floored;
      allocated += floored;
      remainders.push({ idx: i, frac: exact - floored });
    }
  }

  let leftover = targetTotal - allocated;
  remainders.sort((a, b) => b.frac - a.frac);
  for (let k = 0; k < leftover && remainders.length > 0; k += 1) {
    const target = remainders[k % remainders.length];
    out[target.idx] = (out[target.idx] ?? 0) + 1;
  }
  if (leftover < 0) {
    for (let i = count - 1; i >= 0 && leftover < 0; i -= 1) {
      const canDrop = Math.max(0, (out[i] ?? 0) - effectiveMin);
      const drop = Math.min(canDrop, -leftover);
      out[i] = (out[i] ?? 0) - drop;
      leftover += drop;
    }
  }

  return out;
}

/** Computes rendered table column widths: fills containerWidth proportionally when unset/smaller, preserving horizontal scroll when explicit widths exceed container. */
export function computeTableColumnWidths(
  colCount: number,
  explicitWidths: readonly number[] | undefined,
  containerWidth: number,
  minColWidth = MIN_TABLE_COL_WIDTH,
  defaultColWidth = DEFAULT_TABLE_COL_WIDTH,
): number[] {
  if (colCount <= 0) return [];
  const baseWidths = Array.from({ length: colCount }, (_, idx) => {
    const w = explicitWidths?.[idx];
    return typeof w === "number" && Number.isFinite(w) && w >= minColWidth ? Math.round(w) : defaultColWidth;
  });
  const avail = Math.round(containerWidth);
  if (avail <= 0) return baseWidths;

  const hasExplicit = explicitWidths !== undefined && explicitWidths.length > 0;
  const rawTotal = baseWidths.reduce((sum, w) => sum + w, 0);
  if (hasExplicit && rawTotal > avail) {
    return baseWidths;
  }

  const minTotal = colCount * minColWidth;
  if (avail < minTotal) {
    return hasExplicit ? baseWidths.map((w) => Math.max(minColWidth, w)) : Array.from({ length: colCount }, () => minColWidth);
  }

  const weights = hasExplicit ? baseWidths : Array.from({ length: colCount }, () => 1);
  return distributeProportionalWidths(weights, avail, minColWidth);
}

/** Computes updated persisted columnWidths while dragging column `colIdx` right border by `deltaX`. */
export function computeTableDraggedColumnWidths(
  displayedWidths: readonly number[],
  colIdx: number,
  deltaX: number,
  containerWidth: number,
  minColWidth = MIN_TABLE_COL_WIDTH,
): number[] {
  const count = displayedWidths.length;
  if (colIdx < 0 || colIdx >= count) return [...displayedWidths];
  const rounded = displayedWidths.map((w) => Math.max(minColWidth, Math.round(w)));
  const currentTotal = rounded.reduce((sum, w) => sum + w, 0);
  const avail = Math.round(containerWidth);
  const nextLeft = Math.max(minColWidth, Math.round((rounded[colIdx] ?? DEFAULT_TABLE_COL_WIDTH) + deltaX));

  if (avail > 0 && currentTotal <= avail + 1 && colIdx < count - 1) {
    const leftBase = rounded[colIdx] ?? DEFAULT_TABLE_COL_WIDTH;
    const rightBase = rounded[colIdx + 1] ?? DEFAULT_TABLE_COL_WIDTH;
    const actualDelta = nextLeft - leftBase;
    const nextRight = Math.max(minColWidth, rightBase - actualDelta);
    return rounded.map((w, idx) => {
      if (idx === colIdx) return nextLeft;
      if (idx === colIdx + 1) return nextRight;
      return w;
    });
  }

  return rounded.map((w, idx) => (idx === colIdx ? nextLeft : w));
}

function normalizedRowHeights(block: TableBlock): number[] | undefined {
  if (block.rowHeights === undefined) return undefined;
  const headerH =
    typeof block.rowHeights[0] === "number" && block.rowHeights[0] >= MIN_TABLE_ROW_HEIGHT ? Math.round(block.rowHeights[0]) : DEFAULT_TABLE_ROW_HEIGHT;
  const body = block.rows.map((_, idx) => {
    const h = block.rowHeights?.[idx + 1];
    return typeof h === "number" && h >= MIN_TABLE_ROW_HEIGHT ? Math.round(h) : DEFAULT_TABLE_ROW_HEIGHT;
  });
  return [headerH, ...body];
}

export function addTableRow(block: TableBlock): TableBlock {
  const emptyRow = block.headers.map(() => "");
  const heights = normalizedRowHeights(block);
  return {
    ...block,
    rows: [...block.rows, emptyRow],
    ...(heights !== undefined ? { rowHeights: [...heights, DEFAULT_TABLE_ROW_HEIGHT] } : {}),
  };
}

export function insertTableRowAt(block: TableBlock, index: number): TableBlock {
  const clamped = Math.max(0, Math.min(block.rows.length, index));
  const emptyRow = block.headers.map(() => "");
  const heights = normalizedRowHeights(block);
  return {
    ...block,
    rows: [...block.rows.slice(0, clamped), emptyRow, ...block.rows.slice(clamped)],
    ...(heights !== undefined ? { rowHeights: [...heights.slice(0, clamped + 1), DEFAULT_TABLE_ROW_HEIGHT, ...heights.slice(clamped + 1)] } : {}),
  };
}

export function moveTableRow(block: TableBlock, fromIndex: number, toIndex: number): TableBlock {
  if (fromIndex === toIndex || fromIndex < 0 || toIndex < 0 || fromIndex >= block.rows.length || toIndex >= block.rows.length) {
    return block;
  }
  const next = [...block.rows];
  const [moved] = next.splice(fromIndex, 1);
  if (moved === undefined) return block;
  next.splice(toIndex, 0, moved);
  const heights = normalizedRowHeights(block);
  let nextHeights: number[] | undefined;
  if (heights !== undefined) {
    const bodyHeights = heights.slice(1);
    const [movedH] = bodyHeights.splice(fromIndex, 1);
    if (movedH !== undefined) bodyHeights.splice(toIndex, 0, movedH);
    nextHeights = [heights[0] ?? DEFAULT_TABLE_ROW_HEIGHT, ...bodyHeights];
  }
  return { ...block, rows: next, ...(nextHeights !== undefined ? { rowHeights: nextHeights } : {}) };
}

export function removeTableRow(block: TableBlock, rowIndex: number): TableBlock {
  if (block.rows.length <= 1) return block;
  const heights = normalizedRowHeights(block);
  return {
    ...block,
    rows: block.rows.filter((_, idx) => idx !== rowIndex),
    ...(heights !== undefined ? { rowHeights: [heights[0] ?? DEFAULT_TABLE_ROW_HEIGHT, ...heights.slice(1).filter((_, idx) => idx !== rowIndex)] } : {}),
  };
}

export function addTableColumn(block: TableBlock): TableBlock {
  const colNum = block.headers.length + 1;
  return {
    ...block,
    headers: [...block.headers, `Column ${colNum}`],
    rows: block.rows.map((row) => [...row, ""]),
    alignments: [...(block.alignments ?? block.headers.map(() => "left")), "left"],
    ...(block.columnWidths !== undefined ? { columnWidths: [...block.columnWidths, 180] } : {}),
  };
}

export function insertTableColumnAt(block: TableBlock, index: number): TableBlock {
  const clamped = Math.max(0, Math.min(block.headers.length, index));
  const colNum = block.headers.length + 1;
  const baseAligns = block.headers.map((_, idx) => block.alignments?.[idx] ?? "left");
  const nextWidths = block.columnWidths ? [...block.columnWidths.slice(0, clamped), 180, ...block.columnWidths.slice(clamped)] : undefined;
  return {
    ...block,
    headers: [...block.headers.slice(0, clamped), `Column ${colNum}`, ...block.headers.slice(clamped)],
    rows: block.rows.map((row) => [...row.slice(0, clamped), "", ...row.slice(clamped)]),
    alignments: [...baseAligns.slice(0, clamped), "left", ...baseAligns.slice(clamped)],
    ...(nextWidths !== undefined ? { columnWidths: nextWidths } : {}),
  };
}

export function moveTableColumn(block: TableBlock, fromIndex: number, toIndex: number): TableBlock {
  const count = block.headers.length;
  if (fromIndex === toIndex || fromIndex < 0 || toIndex < 0 || fromIndex >= count || toIndex >= count) {
    return block;
  }
  const reorder = <T>(arr: readonly T[]): T[] => {
    const next = [...arr];
    const [moved] = next.splice(fromIndex, 1);
    if (moved === undefined) return [...arr];
    next.splice(toIndex, 0, moved);
    return next;
  };
  const baseAligns = block.headers.map((_, idx) => block.alignments?.[idx] ?? "left");
  const baseWidths = block.columnWidths ? block.headers.map((_, idx) => block.columnWidths?.[idx] ?? 180) : undefined;
  return {
    ...block,
    headers: reorder(block.headers),
    rows: block.rows.map((row) => reorder(row)),
    alignments: reorder(baseAligns),
    ...(baseWidths !== undefined ? { columnWidths: reorder(baseWidths) } : {}),
  };
}

export interface TableCellNavTarget {
  readonly row: number;
  readonly col: number;
  readonly addRow?: boolean;
}

/** Computes next table cell target for Tab / Shift+Tab / Enter navigation (`row === -1` denotes header row). */
export function nextTableCellTarget(
  rowCount: number,
  colCount: number,
  row: number,
  col: number,
  dir: "next" | "prev" | "down" | "up",
): TableCellNavTarget | undefined {
  if (colCount <= 0 || rowCount <= 0) return undefined;
  if (dir === "next") {
    if (col + 1 < colCount) return { row, col: col + 1 };
    if (row + 1 < rowCount) return { row: row + 1, col: 0 };
    return { row: rowCount, col: 0, addRow: true };
  }
  if (dir === "prev") {
    if (col - 1 >= 0) return { row, col: col - 1 };
    if (row - 1 >= 0) return { row: row - 1, col: colCount - 1 };
    return undefined;
  }
  if (dir === "down") {
    if (row + 1 < rowCount) return { row: row + 1, col };
    return { row: rowCount, col, addRow: true };
  }
  if (row - 1 >= 0) return { row: row - 1, col };
  return undefined;
}

export function removeTableColumn(block: TableBlock, colIndex: number): TableBlock {
  if (block.headers.length <= 1) return block;
  return {
    ...block,
    headers: block.headers.filter((_, idx) => idx !== colIndex),
    rows: block.rows.map((row) => row.filter((_, idx) => idx !== colIndex)),
    alignments: block.alignments?.filter((_, idx) => idx !== colIndex),
    ...(block.columnWidths !== undefined ? { columnWidths: block.columnWidths.filter((_, idx) => idx !== colIndex) } : {}),
  };
}

export function updateTableHeader(block: TableBlock, colIndex: number, value: string): TableBlock {
  return {
    ...block,
    headers: block.headers.map((h, idx) => (idx === colIndex ? value : h)),
  };
}

export function updateTableCell(block: TableBlock, rowIndex: number, colIndex: number, value: string): TableBlock {
  return {
    ...block,
    rows: block.rows.map((row, rIdx) => (rIdx === rowIndex ? row.map((cell, cIdx) => (cIdx === colIndex ? value : cell)) : row)),
  };
}

export function cycleTableAlignment(block: TableBlock, colIndex: number): TableBlock {
  const order: readonly TableAlignment[] = ["left", "center", "right"];
  const current = block.alignments?.[colIndex] ?? "left";
  const curIdx = order.findIndex((a) => a === current);
  const nextAlign = order[(curIdx + 1) % order.length] ?? "left";
  const base = block.headers.map((_, idx) => block.alignments?.[idx] ?? "left");
  base[colIndex] = nextAlign;
  return { ...block, alignments: base };
}

interface TocEntry {
  readonly blockId: string;
  readonly level: number;
  readonly text: string;
}

export function extractTocEntries(blocks: readonly DocBlock[], maxLevel = 3): readonly TocEntry[] {
  const clampedMax = Math.max(1, Math.min(6, maxLevel));
  const out: TocEntry[] = [];
  visitBlocks(blocks, (b) => {
    if (b.type === "heading" && b.level <= clampedMax && b.text.trim() !== "") {
      out.push({ blockId: b.id, level: b.level, text: b.text.trim() });
    }
  });
  return out;
}

interface DocStats {
  readonly blockCount: number;
  readonly wordCount: number;
  readonly slideCount: number;
}

function countTextWords(text: string | undefined): number {
  if (!text) return 0;
  const trimmed = text.trim();
  if (!trimmed) return 0;
  return trimmed.split(/\s+/u).length;
}

export function computeDocStats(blocks: readonly DocBlock[]): DocStats {
  let blockCount = 0;
  let wordCount = 0;
  let pageBreaks = 0;

  visitBlocks(blocks, (b) => {
    blockCount += 1;
    switch (b.type) {
      case "prose":
      case "heading":
      case "todo":
        wordCount += countTextWords(b.text);
        break;
      case "quote":
        wordCount += countTextWords(b.text) + countTextWords(b.attribution);
        break;
      case "toggle":
        wordCount += countTextWords(b.title) + countTextWords(b.text);
        break;
      case "callout":
        wordCount += countTextWords(b.title) + countTextWords(b.text);
        break;
      case "list":
        for (const item of b.items) wordCount += countTextWords(item);
        break;
      case "code":
        wordCount += countTextWords(b.code);
        break;
      case "table":
        for (const h of b.headers) wordCount += countTextWords(h);
        for (const row of b.rows) {
          for (const cell of row) wordCount += countTextWords(cell);
        }
        break;
      case "bookmark":
        wordCount += countTextWords(b.title) + countTextWords(b.description);
        break;
      case "math":
        wordCount += countTextWords(b.expression);
        break;
      case "typst":
        wordCount += countTextWords(b.source);
        break;
      case "svgArtifact":
        wordCount += countTextWords(b.title);
        break;
      case "embed":
        wordCount += countTextWords(b.meta?.title) + countTextWords(b.meta?.description) + countTextWords(b.caption);
        break;
      case "motionScene":
      case "widget":
        wordCount += countTextWords(b.title);
        break;
      case "pageBreak":
        pageBreaks += 1;
        break;
      case "columns":
      case "divider":
      case "toc":
      case "kpi":
      case "chart":
      case "diagram":
      case "compare":
      case "media":
      case "preview":
      case "baseEmbed":
      case "issueCard":
      case "issueList":
        break;
    }
  });

  return { blockCount, wordCount, slideCount: pageBreaks + 1 };
}

/** Computes 1-based slide index after each `pageBreak` block in document order. */
export function computeSlideIndices(blocks: readonly DocBlock[]): ReadonlyMap<string, number> {
  const map = new Map<string, number>();
  let slide = 1;
  visitBlocks(blocks, (b) => {
    if (b.type === "pageBreak") {
      slide += 1;
      map.set(b.id, slide);
    }
  });
  return map;
}

export function buildChartSpecJson(block: Extract<DocBlock, { type: "chart" }>, width = 640): string {
  const kind = block.kind === "line" || block.kind === "area" ? block.kind : "bar";
  return JSON.stringify({
    type: kind,
    width,
    height: 240,
    categories: block.labels,
    series: block.series,
    ...(kind === "line" ? { interpolation: "smooth", showPoints: true } : { cornerRadius: 4 }),
  });
}

export function resolveIssueRef(issues: readonly Issue[], idOrNumber: string): Issue | undefined {
  const clean = idOrNumber.trim().replace(/^#/u, "");
  if (!clean) return undefined;
  const direct = issues.find((i) => i.id === idOrNumber || i.id === clean);
  if (direct) return direct;
  const match = /^(?:i|issue[-_:]?)?(\d+)$/iu.exec(clean);
  if (match?.[1]) {
    const num = Number.parseInt(match[1], 10);
    return issues.find((i) => i.number === num);
  }
  return undefined;
}

export function filterIssuesForList(
  issues: readonly Issue[],
  filter: { readonly repo?: string | undefined; readonly status?: string | undefined; readonly tag?: string | undefined; readonly limit?: number | undefined },
): readonly Issue[] {
  const repo = filter.repo?.trim() ?? "";
  const status = filter.status?.trim() ?? "";
  const tag = filter.tag?.trim() ?? "";
  const limit = filter.limit !== undefined && filter.limit > 0 ? filter.limit : 10;
  return issues
    .filter((issue) => {
      if (repo && issue.repo !== repo) return false;
      if (status && issue.status !== status) return false;
      if (tag && !(issue.tags ?? []).includes(tag)) return false;
      return true;
    })
    .slice(0, limit);
}

export const CALLOUT_TONES: readonly CalloutTone[] = ["info", "tip", "warn", "danger", "note"];

function normalizeCalloutTone(tone: string): CalloutTone {
  switch (tone) {
    case "tip":
    case "ok":
      return "tip";
    case "warn":
      return "warn";
    case "danger":
    case "bad":
      return "danger";
    case "note":
      return "note";
    default:
      return "info";
  }
}

interface CalloutVisual {
  readonly tone: CalloutTone;
  readonly label: string;
  readonly icon: IconName;
  readonly iconTone: string;
  readonly bgClass: string;
  readonly textClass: string;
  readonly mixToken?: string;
}

export function calloutVisualOf(rawTone: string): CalloutVisual {
  const tone = normalizeCalloutTone(rawTone);
  switch (tone) {
    case "tip":
      return { tone, label: t("web.note.doc.calloutTones.tip"), icon: "check", iconTone: "ok-ink", bgClass: "bg-ok-soft", textClass: "text-ok-ink" };
    case "warn":
      return { tone, label: t("web.note.doc.calloutTones.warn"), icon: "warn", iconTone: "warn-ink", bgClass: "bg-warn-soft", textClass: "text-warn-ink" };
    case "danger":
      return { tone, label: t("web.note.doc.calloutTones.danger"), icon: "cross", iconTone: "berry", bgClass: "bg-bad-soft", textClass: "text-berry" };
    case "note":
      return { tone, label: t("web.note.doc.calloutTones.note"), icon: "notes", iconTone: "muted", bgClass: "bg-side", textClass: "text-ink" };
    case "info":
      return { tone, label: t("web.note.doc.calloutTones.info"), icon: "info", iconTone: "water", bgClass: "", textClass: "text-ink", mixToken: "water" };
  }
}

export function calloutToneLabel(rawTone: CalloutTone): string {
  return calloutVisualOf(rawTone).label;
}

export function isTurnIntoActive(block: DocBlock, opt: TurnIntoOption): boolean {
  if (block.type !== opt.type) return false;
  if (block.type === "heading") return block.level === opt.headingLevel;
  if (block.type === "list") return block.ordered === (opt.listOrdered === true);
  return true;
}

export type InlineMarkdownMarker = "**" | "*" | "`" | "~~";

interface MarkdownWrapResult {
  readonly text: string;
  readonly start: number;
  readonly end: number;
}

export function wrapInlineMarkdownSelection(text: string, marker: InlineMarkdownMarker, rawStart: number, rawEnd = rawStart): MarkdownWrapResult {
  const mLen = marker.length;
  const a = Math.max(0, Math.min(text.length, rawStart));
  const b = Math.max(0, Math.min(text.length, rawEnd));
  const selStart = Math.min(a, b);
  const selEnd = Math.max(a, b);

  if (selEnd > selStart) {
    const selected = text.slice(selStart, selEnd);
    if (selStart >= mLen && selEnd + mLen <= text.length && text.slice(selStart - mLen, selStart) === marker && text.slice(selEnd, selEnd + mLen) === marker) {
      return {
        text: `${text.slice(0, selStart - mLen)}${selected}${text.slice(selEnd + mLen)}`,
        start: selStart - mLen,
        end: selEnd - mLen,
      };
    }
    if (selected.startsWith(marker) && selected.endsWith(marker) && selected.length >= mLen * 2) {
      const inner = selected.slice(mLen, selected.length - mLen);
      return {
        text: `${text.slice(0, selStart)}${inner}${text.slice(selEnd)}`,
        start: selStart,
        end: selStart + inner.length,
      };
    }
    return {
      text: `${text.slice(0, selStart)}${marker}${selected}${marker}${text.slice(selEnd)}`,
      start: selStart + mLen,
      end: selEnd + mLen,
    };
  }

  let wStart = selStart;
  while (wStart > 0 && !/\s/u.test(text[wStart - 1] ?? "")) {
    wStart -= 1;
  }
  let wEnd = selStart;
  while (wEnd < text.length && !/\s/u.test(text[wEnd] ?? "")) {
    wEnd += 1;
  }

  if (wStart === wEnd) {
    return {
      text: `${text.slice(0, selStart)}${marker}${marker}${text.slice(selStart)}`,
      start: selStart + mLen,
      end: selStart + mLen,
    };
  }

  const word = text.slice(wStart, wEnd);
  const rel = selStart - wStart;
  if (word.startsWith(marker) && word.endsWith(marker) && word.length >= mLen * 2) {
    const inner = word.slice(mLen, word.length - mLen);
    const nextCaret = wStart + Math.max(0, Math.min(inner.length, rel - mLen));
    return {
      text: `${text.slice(0, wStart)}${inner}${text.slice(wEnd)}`,
      start: nextCaret,
      end: nextCaret,
    };
  }
  const nextCaret = wStart + mLen + rel;
  return {
    text: `${text.slice(0, wStart)}${marker}${word}${marker}${text.slice(wEnd)}`,
    start: nextCaret,
    end: nextCaret,
  };
}

export function wrapInlineMarkdown(text: string, marker: InlineMarkdownMarker): string {
  const trimmed = text.trimEnd();
  const suffix = text.slice(trimmed.length);
  if (!trimmed) return `${marker}${marker}`;
  const m = /^(.*?)(\S+)$/su.exec(trimmed);
  if (!m) return `${text}${marker}${marker}`;
  const head = m[1] ?? "";
  const tail = m[2] ?? "";
  if (tail.startsWith(marker) && tail.endsWith(marker) && tail.length >= marker.length * 2) {
    return `${head}${tail.slice(marker.length, tail.length - marker.length)}${suffix}`;
  }
  return `${head}${marker}${tail}${marker}${suffix}`;
}

export interface BlockFocusTarget {
  readonly blockId: string;
  readonly caret?: "start" | "end" | number | undefined;
  readonly itemIndex?: number | undefined;
}

export function isCaretOnFirstLine(text: string, caret: number): boolean {
  const clamped = Math.max(0, Math.min(text.length, caret));
  return !text.slice(0, clamped).includes("\n");
}

export function isCaretOnLastLine(text: string, caret: number): boolean {
  const clamped = Math.max(0, Math.min(text.length, caret));
  return !text.slice(clamped).includes("\n");
}

function estimateCharAdvancePx(ch: string): number {
  const cp = ch.codePointAt(0) ?? 0;
  if (cp >= 0x2e80) return 14;
  return 7.6;
}

/**
 * Estimates a UTF-16 caret offset in `text` when pressing an unfocused `<InlineRichText>` view.
 * Accounts for `[[note:...]]` / `[[issue:...]]` pills whose raw syntax is wider than their rendered pill.
 */
export function estimateInlineRichTextOffset(
  text: string,
  relX: number,
  relY: number,
  contentWidth: number,
  notesById?: ReadonlyMap<string, string>,
  lineHeight = 24,
): number {
  if (!text) return 0;
  const maxWidth = Math.max(120, contentWidth - 8);
  const targetX = Math.max(0, relX - 4);
  const targetLine = Math.max(0, Math.floor(Math.max(0, relY) / Math.max(12, lineHeight)));

  interface VisualAtom {
    readonly rawStart: number;
    readonly rawEnd: number;
    readonly widthPx: number;
    readonly isNewline: boolean;
  }

  const atoms: VisualAtom[] = [];
  let cursor = 0;
  INLINE_TOKEN_RE.lastIndex = 0;
  const pushPlainRange = (start: number, end: number) => {
    for (let i = start; i < end; i++) {
      const ch = text[i] ?? " ";
      if (ch === "\n") {
        atoms.push({ rawStart: i, rawEnd: i + 1, widthPx: 0, isNewline: true });
      } else {
        atoms.push({ rawStart: i, rawEnd: i + 1, widthPx: estimateCharAdvancePx(ch), isNewline: false });
      }
    }
  };

  for (;;) {
    const m = INLINE_TOKEN_RE.exec(text);
    if (!m) break;
    if (m[1] !== undefined) {
      if (m.index > cursor) pushPlainRange(cursor, m.index);
      const kind = m[2] === "note" ? "note" : "issue";
      const rawId = (m[3] ?? "").trim();
      const alias = m[4]?.trim() ?? "";
      const displayLabel = alias || (kind === "note" ? (notesById?.get(rawId) ?? rawId) : rawId);
      let pillTextWidth = 24;
      for (const ch of displayLabel) pillTextWidth += estimateCharAdvancePx(ch) * 0.88;
      atoms.push({
        rawStart: m.index,
        rawEnd: m.index + m[1].length,
        widthPx: pillTextWidth,
        isNewline: false,
      });
      cursor = m.index + m[1].length;
    } else if (m[5] !== undefined && m[6] !== undefined) {
      const hashOffset = m[5].lastIndexOf("#");
      const tokenStart = m.index + hashOffset;
      if (tokenStart > cursor) pushPlainRange(cursor, tokenStart);
      const tokenEnd = m.index + m[5].length;
      const pillWidth = 22 + (m[6].length + 1) * 7.2;
      atoms.push({ rawStart: tokenStart, rawEnd: tokenEnd, widthPx: pillWidth, isNewline: false });
      cursor = tokenEnd;
    }
  }
  if (cursor < text.length) pushPlainRange(cursor, text.length);

  const lines: VisualAtom[][] = [[]];
  let lineWidth = 0;
  for (const atom of atoms) {
    if (atom.isNewline) {
      lines.push([]);
      lineWidth = 0;
      continue;
    }
    const currentLine = lines[lines.length - 1];
    if (currentLine.length > 0 && lineWidth + atom.widthPx > maxWidth) {
      lines.push([atom]);
      lineWidth = atom.widthPx;
    } else {
      currentLine.push(atom);
      lineWidth += atom.widthPx;
    }
  }

  const chosenIdx = Math.min(lines.length - 1, targetLine);
  const chosenLine = lines[chosenIdx] ?? [];
  if (chosenLine.length === 0) {
    const prevLine = chosenIdx > 0 ? lines[chosenIdx - 1] : undefined;
    return prevLine && prevLine.length > 0 ? prevLine[prevLine.length - 1].rawEnd : 0;
  }

  let xAcc = 0;
  for (const atom of chosenLine) {
    const mid = xAcc + atom.widthPx / 2;
    if (targetX <= mid) return atom.rawStart;
    xAcc += atom.widthPx;
  }
  return chosenLine[chosenLine.length - 1].rawEnd;
}

function splitBlocksInList(
  blocks: readonly DocBlock[],
  blockId: string,
  selStart: number,
  selEnd: number,
  newId: string,
): { readonly blocks: DocBlock[]; readonly focus?: BlockFocusTarget | undefined } {
  const out: DocBlock[] = [];
  let focus: BlockFocusTarget | undefined;

  for (const b of blocks) {
    if (focus === undefined && b.id === blockId) {
      if (b.type === "prose" || b.type === "heading" || b.type === "todo") {
        const s = Math.max(0, Math.min(b.text.length, Math.min(selStart, selEnd)));
        const e = Math.max(0, Math.min(b.text.length, Math.max(selStart, selEnd)));
        const before = b.text.slice(0, s);
        const after = b.text.slice(e);

        if (b.type === "todo" && b.text === "") {
          out.push({ id: b.id, type: "prose", text: "" });
          focus = { blockId: b.id, caret: 0 };
          continue;
        }
        if (b.type === "heading" && s === 0 && b.text.length > 0) {
          out.push({ id: b.id, type: "prose", text: "" }, { ...b, id: newId, text: after });
          focus = { blockId: newId, caret: 0 };
          continue;
        }
        if (b.type === "heading") {
          out.push({ ...b, text: before }, { id: newId, type: "prose", text: after });
          focus = { blockId: newId, caret: 0 };
          continue;
        }
        if (b.type === "todo") {
          out.push({ ...b, text: before }, { id: newId, type: "todo", checked: false, text: after });
          focus = { blockId: newId, caret: 0 };
          continue;
        }
        out.push({ ...b, text: before }, { id: newId, type: "prose", text: after });
        focus = { blockId: newId, caret: 0 };
        continue;
      }
    }

    let next = b;
    if (focus === undefined && next.children && next.children.length > 0) {
      const childRes = splitBlocksInList(next.children, blockId, selStart, selEnd, newId);
      if (childRes.focus !== undefined) {
        focus = childRes.focus;
        next = { ...next, children: childRes.blocks };
      }
    }
    if (focus === undefined && next.type === "columns") {
      let colMatched = false;
      const cols: DocColumn[] = [];
      for (const col of next.columns) {
        if (focus === undefined) {
          const colRes = splitBlocksInList(col.blocks, blockId, selStart, selEnd, newId);
          if (colRes.focus !== undefined) {
            focus = colRes.focus;
            colMatched = true;
          }
          cols.push({ ...col, blocks: colRes.blocks });
        } else {
          cols.push(col);
        }
      }
      if (colMatched) next = { ...next, columns: cols };
    }
    out.push(next);
  }

  return { blocks: out, focus };
}

export function splitBlockAtSelection(
  blocks: readonly DocBlock[],
  blockId: string,
  selStart: number,
  selEnd = selStart,
  newId = makeBlockId(),
): { readonly blocks: DocBlock[]; readonly focus: BlockFocusTarget } | undefined {
  const res = splitBlocksInList(blocks, blockId, selStart, selEnd, newId);
  if (res.focus === undefined) return undefined;
  return { blocks: res.blocks, focus: res.focus };
}

function mergeBackwardInList(blocks: readonly DocBlock[], blockId: string): { readonly blocks: DocBlock[]; readonly focus?: BlockFocusTarget | undefined } {
  const idx = blocks.findIndex((b) => b.id === blockId);
  if (idx !== -1) {
    const cur = blocks[idx];
    if (cur.type === "heading" || cur.type === "todo" || cur.type === "quote") {
      const next = [...blocks];
      next[idx] = {
        id: cur.id,
        type: "prose",
        text: cur.text,
        ...(cur.children !== undefined ? { children: cur.children } : {}),
      };
      return { blocks: next, focus: { blockId: cur.id, caret: 0 } };
    }
    if (cur.type === "prose" && idx > 0) {
      const prev = blocks[idx - 1];
      if (prev.type === "prose" || prev.type === "heading" || prev.type === "todo" || prev.type === "quote") {
        const joinOffset = prev.text.length;
        const mergedPrev: DocBlock = {
          ...prev,
          text: `${prev.text}${cur.text}`,
          ...(cur.children !== undefined && cur.children.length > 0 ? { children: [...(prev.children ?? []), ...cur.children] } : {}),
        };
        const next = [...blocks.slice(0, idx - 1), mergedPrev, ...blocks.slice(idx + 1)];
        return { blocks: next, focus: { blockId: prev.id, caret: joinOffset } };
      }
      if (prev.type === "list" && prev.items.length > 0) {
        const lastIdx = prev.items.length - 1;
        const lastItem = prev.items[lastIdx] ?? "";
        const nextItems = [...prev.items];
        nextItems[lastIdx] = `${lastItem}${cur.text}`;
        const mergedPrev: DocBlock = { ...prev, items: nextItems };
        const next = [...blocks.slice(0, idx - 1), mergedPrev, ...blocks.slice(idx + 1)];
        return { blocks: next, focus: { blockId: prev.id, itemIndex: lastIdx, caret: lastItem.length } };
      }
      if (cur.text === "") {
        const next = [...blocks.slice(0, idx), ...blocks.slice(idx + 1)];
        return { blocks: next, focus: { blockId: prev.id, caret: "end" } };
      }
    }
    return { blocks: [...blocks] };
  }

  let focus: BlockFocusTarget | undefined;
  const out = blocks.map((b) => {
    let next = b;
    if (focus === undefined && next.children && next.children.length > 0) {
      const childRes = mergeBackwardInList(next.children, blockId);
      if (childRes.focus !== undefined) {
        focus = childRes.focus;
        next = { ...next, children: childRes.blocks };
      }
    }
    if (focus === undefined && next.type === "columns") {
      let colMatched = false;
      const cols: DocColumn[] = [];
      for (const col of next.columns) {
        if (focus === undefined) {
          const colRes = mergeBackwardInList(col.blocks, blockId);
          if (colRes.focus !== undefined) {
            focus = colRes.focus;
            colMatched = true;
          }
          cols.push({ ...col, blocks: colRes.blocks });
        } else {
          cols.push(col);
        }
      }
      if (colMatched) next = { ...next, columns: cols };
    }
    return next;
  });
  return { blocks: out, focus };
}

export function mergeBlockBackward(
  blocks: readonly DocBlock[],
  blockId: string,
): { readonly blocks: DocBlock[]; readonly focus: BlockFocusTarget } | undefined {
  const res = mergeBackwardInList(blocks, blockId);
  if (res.focus === undefined) return undefined;
  return { blocks: res.blocks, focus: res.focus };
}

export function neighborBlockId(blocks: readonly DocBlock[], currentId: string, dir: "prev" | "next"): string | undefined {
  const flat: string[] = [];
  visitBlocks(blocks, (b) => flat.push(b.id));
  const idx = flat.indexOf(currentId);
  if (idx === -1) return undefined;
  return dir === "prev" ? flat[idx - 1] : flat[idx + 1];
}

export function updateKpiItem(items: readonly DocKpiItem[], idx: number, patch: Partial<DocKpiItem>): DocKpiItem[] {
  return items.map((item, i) => (i === idx ? { ...item, ...patch } : item));
}

/** Builds a pre-configured `structure/base.json` payload for the `/review-table` Problem-Solution-3-Stage Visual Compare Base. */
export function buildVisualReviewBaseDocument(): {
  readonly version: 1;
  readonly sheets: readonly [
    {
      readonly id: string;
      readonly name: string;
      readonly columns: readonly BaseColumn[];
      readonly rows: readonly [];
      readonly views: readonly { readonly id: string; readonly name: string; readonly kind: BaseViewKind; readonly groupBy?: string }[];
    },
  ];
} {
  const columns: readonly BaseColumn[] = [
    { id: "c_issue", name: t("web.note.doc.reviewDefaultColIssue"), kind: "text", width: 220 },
    { id: "c_solution", name: t("web.note.doc.reviewDefaultColSolution"), kind: "text", width: 220 },
    {
      id: "c_module",
      name: t("web.note.doc.reviewDefaultColModule"),
      kind: "select",
      width: 128,
      options: [
        { value: "ui", label: "UI", color: "blue" },
        { value: "core", label: "Core", color: "green" },
        { value: "server", label: "Server", color: "amber" },
        { value: "docs", label: "Docs", color: "stone" },
      ],
    },
    { id: "c_before", name: t("web.note.doc.reviewDefaultColBefore"), kind: "media", width: 136 },
    { id: "c_proposed", name: t("web.note.doc.reviewDefaultColProposed"), kind: "media", width: 136 },
    { id: "c_after", name: t("web.note.doc.reviewDefaultColAfter"), kind: "media", width: 136 },
    {
      id: "c_status",
      name: t("web.note.doc.reviewDefaultColStatus"),
      kind: "select",
      width: 112,
      options: [
        { value: "open", label: t("web.library.content.templates.seed.sheetUiReviewStOpen"), color: "amber" },
        { value: "in_progress", label: t("web.library.content.templates.seed.sheetUiReviewStFixing"), color: "blue" },
        { value: "resolved", label: t("web.library.content.templates.seed.sheetUiReviewStResolved"), color: "green" },
      ],
    },
  ];
  const views: readonly { readonly id: string; readonly name: string; readonly kind: BaseViewKind; readonly groupBy?: string }[] = [
    { id: "v_table", name: t("web.note.base.table"), kind: "table" },
    { id: "v_board", name: t("web.note.base.board"), kind: "board", groupBy: "c_status" },
    { id: "v_gallery", name: t("web.note.base.gallery"), kind: "gallery" },
  ];
  return {
    version: 1,
    sheets: [
      {
        id: "sheet_review",
        name: t("web.note.doc.reviewTemplateTitle"),
        columns,
        rows: [],
        views,
      },
    ],
  };
}

export function computeFormatBarPlacement(opts: {
  readonly caretLocalY: number;
  readonly gapFromPrevBlockBottom: number;
  readonly barHeight?: number;
  readonly safeGap?: number;
}): "top" | "bottom" {
  // Below the selection the bar covers the very next line, which is what the reader is looking at;
  // overlapping the whitespace and tail of the previous block is the smaller cost, so only a cramped
  // first line (less than half a bar of room) flips it below.
  const barHeight = opts.barHeight ?? 34;
  const availableAbove = opts.gapFromPrevBlockBottom + opts.caretLocalY;
  return availableAbove >= Math.ceil(barHeight / 2) - 1 ? "top" : "bottom";
}

function formatColumnRatio(ratio: number): string {
  const rounded = Math.round(ratio * 100) / 100;
  return Number.isInteger(rounded) ? String(rounded) : String(rounded);
}

function blockToMarkdown(block: DocBlock): string {
  switch (block.type) {
    case "prose":
      return block.text;
    case "heading":
      return `${"#".repeat(Math.max(1, Math.min(6, block.level)))} ${block.text}`;
    case "list":
      return block.items.map((item, idx) => (block.ordered ? `${idx + 1}. ${item}` : `- ${item}`)).join("\n");
    case "todo":
      return `- [${block.checked ? "x" : " "}] ${block.text}`;
    case "quote": {
      const lines = (block.text || "").split("\n").map((l) => `> ${l}`);
      if (block.attribution?.trim()) lines.push(`> — ${block.attribution.trim()}`);
      return lines.join("\n");
    }
    case "callout":
      return block.title ? `> **${block.title}**\n> ${block.text}` : `> ${block.text}`;
    case "code":
      return `\`\`\`${block.language ?? ""}\n${block.code}\n\`\`\``;
    case "divider":
    case "pageBreak":
      return "---";
    case "math":
      return block.display !== false ? `$$\n${block.expression}\n$$` : `$${block.expression}$`;
    case "typst":
      return block.title?.trim() ? `\`\`\`typst ${block.title.trim()}\n${block.source}\n\`\`\`` : `\`\`\`typst\n${block.source}\n\`\`\``;
    case "diagram":
      return `\`\`\`mermaid\n${block.source}\n\`\`\``;
    case "table": {
      if (block.headers.length === 0) return "";
      const formatCell = (raw: string): string => raw.replace(/\r?\n/gu, "<br>").replace(/(?<!\\)\|/gu, "\\|");
      const head = `| ${block.headers.map(formatCell).join(" | ")} |`;
      const sep = `| ${block.headers
        .map((_, idx) => {
          const align = block.alignments?.[idx];
          if (align === "left") return ":---";
          if (align === "center") return ":---:";
          if (align === "right") return "---:";
          return "---";
        })
        .join(" | ")} |`;
      const rows = block.rows.map((r) => `| ${block.headers.map((_, idx) => formatCell(r[idx] ?? "")).join(" | ")} |`);
      return [head, sep, ...rows].join("\n");
    }
    case "bookmark": {
      const label = block.title || block.url;
      return block.description ? `[${label}](${block.url}) — ${block.description}` : `[${label}](${block.url})`;
    }
    case "toggle": {
      const body = block.text.trim();
      const childMd = block.children && block.children.length > 0 ? `\n\n${blocksToMarkdown(block.children)}` : "";
      return `<details>\n<summary>${block.title}</summary>\n\n${body}${childMd}\n</details>`;
    }
    case "columns": {
      const lines: string[] = ["::: columns"];
      for (const col of block.columns) {
        lines.push(col.widthRatio !== undefined ? `::: column width=${formatColumnRatio(col.widthRatio)}` : "::: column");
        const inner = blocksToMarkdown(col.blocks);
        if (inner) lines.push(inner);
        lines.push(":::");
      }
      lines.push(":::");
      return lines.join("\n");
    }
    case "media":
      return `![${block.caption ?? ""}](${block.src})`;
    case "baseEmbed":
      return `![[note:${block.noteId}]]`;
    case "issueCard":
      return `![[issue:${block.issueId}]]`;
    case "toc":
      return "<!-- toc -->";
    case "kpi":
      return block.items.map((it) => `- **${it.label}**: ${it.value}`).join("\n");
    case "chart":
      return `<!-- chart:${block.title ?? "chart"} -->`;
    case "compare":
      return `<!-- compare:${block.title ?? "diff"} (${block.beforeLabel} vs ${block.afterLabel}) -->`;
    case "preview":
      return `<!-- preview:${block.title ?? "preview"} (${block.entry}) -->`;
    case "issueList":
      return `<!-- issue-list:${block.repo ?? "all"} -->`;
    case "svgArtifact":
      return `\`\`\`svg-artifact${block.title ? ` ${block.title}` : ""}\n${block.svgMarkup}\n\`\`\``;
    case "embed":
      return `\`\`\`embed\n${block.url}\n\`\`\``;
    case "motionScene":
      return `\`\`\`dolly${block.title ? ` ${block.title}` : ""}\n${block.source}\n\`\`\``;
    case "widget":
      return `\`\`\`widget\n${JSON.stringify(block, null, 2)}\n\`\`\``;
  }
}

export function blocksToMarkdown(blocks: readonly DocBlock[]): string {
  const parts: string[] = [];
  for (const b of blocks) {
    const rendered = blockToMarkdown(b);
    if (rendered.trim() !== "") parts.push(rendered);
  }
  return parts.join("\n\n");
}

function parsePipeCells(line: string): string[] | undefined {
  const trimmed = line.trim();
  if (!trimmed.includes("|")) return undefined;

  let inner = trimmed;
  if (inner.startsWith("|")) inner = inner.slice(1);
  if (inner.endsWith("|") && !inner.endsWith("\\|")) inner = inner.slice(0, -1);

  const cells: string[] = [];
  let cur = "";
  let inBackticks = false;

  for (let i = 0; i < inner.length; i += 1) {
    const ch = inner[i] ?? "";
    if (ch === "\\" && inner[i + 1] === "|") {
      cur += "|";
      i += 1;
      continue;
    }
    if (ch === "`") {
      if (inBackticks) {
        inBackticks = false;
      } else if (inner.indexOf("`", i + 1) !== -1) {
        inBackticks = true;
      }
      cur += ch;
      continue;
    }
    if (ch === "|" && !inBackticks) {
      cells.push(cur.trim().replace(/<br\s*\/?>/giu, "\n"));
      cur = "";
      continue;
    }
    cur += ch;
  }
  cells.push(cur.trim().replace(/<br\s*\/?>/giu, "\n"));
  return cells.length > 0 ? cells : undefined;
}

function parseTableSeparatorLine(line: string, colCount: number): string[] | undefined {
  const cells = parsePipeCells(line);
  if (!cells || cells.length !== colCount) return undefined;
  const aligns: string[] = [];
  for (const cell of cells) {
    const c = cell.trim();
    const dashes = c.replace(/^:+/u, "").replace(/:+$/u, "");
    if (dashes.length < 3 || !/^-+$/u.test(dashes)) return undefined;
    if (c.startsWith(":") && c.endsWith(":")) aligns.push("center");
    else if (c.startsWith(":")) aligns.push("left");
    else if (c.endsWith(":")) aligns.push("right");
    else aligns.push("");
  }
  return aligns;
}

function parseColRatioHeader(line: string): number | undefined {
  const m = /width\s*=\s*["']?([0-9]+(?:\.[0-9]+)?)["']?/u.exec(line);
  if (!m?.[1]) return undefined;
  const n = Number.parseFloat(m[1]);
  return Number.isFinite(n) && n > 0 ? n : undefined;
}

export function shouldAutoSplitPasteMarkdown(text: string): boolean {
  const normalized = text.replace(/\r\n/gu, "\n").trim();
  if (!normalized) return false;
  if (!normalized.includes("\n")) {
    return /^#{1,3}\s+|^```|^\$\$|^:::\s*columns\b/u.test(normalized);
  }
  if (/\n\s*\n/u.test(normalized)) return true;
  const lines = normalized.split("\n");
  return lines.some((l) => /^(?:#{1,3}\s+|```|\$\$|:::\s*columns|[-*]\s+|1\.\s+|-\s+\[[ xX]\]\s+|>\s+|---$|\*\*\*$|\|.+\|)/u.test(l.trim()));
}

export function parseMarkdownToBlocks(md: string): DocBlock[] {
  const lines = md.replace(/\r\n/gu, "\n").split("\n");
  const blocks: DocBlock[] = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i] ?? "";
    const trimmed = line.trim();
    if (!trimmed) {
      i += 1;
      continue;
    }

    if (trimmed === "::: columns" || trimmed.startsWith("::: columns ")) {
      i += 1;
      const columns: DocColumn[] = [];
      while (i < lines.length) {
        const cur = (lines[i] ?? "").trim();
        if (!cur) {
          i += 1;
          continue;
        }
        if (cur === ":::") {
          i += 1;
          break;
        }
        if (cur === "::: column" || cur.startsWith("::: column ") || cur.startsWith("::: column{")) {
          const widthRatio = parseColRatioHeader(cur);
          i += 1;
          const colLines: string[] = [];
          let inFence = false;
          while (i < lines.length) {
            const inner = lines[i] ?? "";
            const innerTrimmed = inner.trim();
            if (innerTrimmed.startsWith("```")) inFence = !inFence;
            if (!inFence && innerTrimmed === ":::") {
              i += 1;
              break;
            }
            colLines.push(inner);
            i += 1;
          }
          columns.push({
            blocks: parseMarkdownToBlocks(colLines.join("\n")),
            ...(widthRatio !== undefined ? { widthRatio } : {}),
          });
          continue;
        }
        i += 1;
      }
      if (columns.length > 0) {
        blocks.push({ id: makeBlockId("cols"), type: "columns", columns });
      }
      continue;
    }

    if (trimmed === "---" || trimmed === "***") {
      blocks.push({ id: makeBlockId(), type: "divider" });
      i += 1;
      continue;
    }

    if (trimmed.startsWith("$$")) {
      const rest = trimmed.slice(2);
      if (rest.endsWith("$$") && rest.length > 2) {
        blocks.push({ id: makeBlockId(), type: "math", expression: rest.slice(0, -2).trim(), display: true });
        i += 1;
      } else {
        i += 1;
        const exprLines: string[] = [];
        while (i < lines.length && !(lines[i] ?? "").trim().startsWith("$$")) {
          exprLines.push(lines[i] ?? "");
          i += 1;
        }
        if (i < lines.length) i += 1;
        blocks.push({ id: makeBlockId(), type: "math", expression: exprLines.join("\n").trim(), display: true });
      }
      continue;
    }

    if (trimmed.startsWith("```")) {
      const rawLang = trimmed.slice(3).trim();
      i += 1;
      const codeLines: string[] = [];
      while (i < lines.length && !(lines[i] ?? "").trimStart().startsWith("```")) {
        codeLines.push(lines[i] ?? "");
        i += 1;
      }
      if (i < lines.length) i += 1;
      const code = codeLines.join("\n");
      const lower = rawLang.toLowerCase();
      if (lower === "mermaid") {
        blocks.push({ id: makeBlockId(), type: "diagram", source: code });
      } else if (lower.startsWith("typst")) {
        const title = rawLang.slice(5).trim();
        blocks.push({ id: makeBlockId(), type: "typst", source: code, ...(title ? { title } : {}) });
      } else {
        blocks.push({ id: makeBlockId(), type: "code", language: rawLang || "plaintext", code });
      }
      continue;
    }

    const headers = parsePipeCells(trimmed);
    const nextLine = lines[i + 1];
    if (headers && nextLine !== undefined) {
      const aligns = parseTableSeparatorLine(nextLine, headers.length);
      if (aligns) {
        i += 2;
        const rows: string[][] = [];
        while (i < lines.length && (lines[i] ?? "").trim() !== "") {
          const row = parsePipeCells(lines[i] ?? "");
          if (!row) break;
          rows.push(headers.map((_, colIdx) => row[colIdx] ?? ""));
          i += 1;
        }
        blocks.push({
          id: makeBlockId(),
          type: "table",
          headers,
          rows,
          ...(aligns.some((a) => a !== "") ? { alignments: aligns } : {}),
        });
        continue;
      }
    }

    if (trimmed.startsWith("> ") || trimmed === ">") {
      const quoteLines: string[] = [];
      while (i < lines.length) {
        const t = (lines[i] ?? "").trim();
        if (t.startsWith("> ")) {
          quoteLines.push(t.slice(2));
          i += 1;
        } else if (t === ">") {
          quoteLines.push("");
          i += 1;
        } else {
          break;
        }
      }
      const last = quoteLines.at(-1);
      const attrMatch = last ? /^(?:—|--)\s*(.+)$/u.exec(last) : null;
      const attribution = attrMatch?.[1]?.trim();
      if (attribution) quoteLines.pop();
      blocks.push({
        id: makeBlockId(),
        type: "quote",
        text: quoteLines.join("\n"),
        ...(attribution ? { attribution } : {}),
      });
      continue;
    }

    const headingMatch = /^(#{1,3})\s+(.+)$/u.exec(trimmed);
    if (headingMatch) {
      const rawLen = headingMatch[1].length;
      const level: 1 | 2 | 3 = rawLen === 1 ? 1 : rawLen === 2 ? 2 : 3;
      blocks.push({ id: makeBlockId(), type: "heading", level, text: headingMatch[2].trim() });
      i += 1;
      continue;
    }

    const todoChecked = /^-\s+\[[xX]\]\s+(.*)$/u.exec(trimmed);
    if (todoChecked) {
      blocks.push({ id: makeBlockId(), type: "todo", checked: true, text: todoChecked[1].trim() });
      i += 1;
      continue;
    }
    const todoUnchecked = /^-\s+\[\s\]\s+(.*)$/u.exec(trimmed);
    if (todoUnchecked) {
      blocks.push({ id: makeBlockId(), type: "todo", checked: false, text: todoUnchecked[1].trim() });
      i += 1;
      continue;
    }

    if (/^[-*]\s+/u.test(trimmed)) {
      const items: string[] = [];
      while (i < lines.length) {
        const t = (lines[i] ?? "").trim();
        const m = /^[-*]\s+(.*)$/u.exec(t);
        if (!m || /^\[[ xX]\]\s+/u.test(m[1])) break;
        items.push(m[1].trim());
        i += 1;
      }
      blocks.push({ id: makeBlockId(), type: "list", ordered: false, items });
      continue;
    }

    if (/^\d+\.\s+/u.test(trimmed)) {
      const items: string[] = [];
      while (i < lines.length) {
        const t = (lines[i] ?? "").trim();
        const m = /^\d+\.\s+(.*)$/u.exec(t);
        if (!m) break;
        items.push(m[1].trim());
        i += 1;
      }
      blocks.push({ id: makeBlockId(), type: "list", ordered: true, items });
      continue;
    }

    const imgMatch = /^!\[([^\]]*)\]\(([^)\s]+)\)$/u.exec(trimmed);
    if (imgMatch) {
      const caption = imgMatch[1].trim();
      blocks.push({
        id: makeBlockId(),
        type: "media",
        mediaKind: "image",
        src: imgMatch[2],
        ...(caption ? { caption } : {}),
      });
      i += 1;
      continue;
    }

    const paraLines: string[] = [line.trimEnd()];
    i += 1;
    while (i < lines.length) {
      const t = (lines[i] ?? "").trim();
      if (
        !t ||
        /^#{1,3}\s+/u.test(t) ||
        t.startsWith("```") ||
        t.startsWith("$$") ||
        t === "::: columns" ||
        t.startsWith("::: columns ") ||
        t.startsWith("> ") ||
        t === ">" ||
        /^[-*]\s+/u.test(t) ||
        /^\d+\.\s+/u.test(t) ||
        t === "---" ||
        t === "***"
      ) {
        break;
      }
      paraLines.push((lines[i] ?? "").trimEnd());
      i += 1;
    }
    blocks.push({ id: makeBlockId(), type: "prose", text: paraLines.join("\n") });
  }

  return blocks;
}

export function replaceBlockWithManyById(
  blocks: readonly DocBlock[],
  targetId: string,
  inserted: readonly DocBlock[],
  opts?: { readonly beforeText?: string; readonly afterText?: string },
): { readonly blocks: DocBlock[]; readonly focusBlockId?: string | undefined } {
  if (inserted.length === 0) return { blocks: [...blocks], focusBlockId: targetId };
  const beforeText = opts?.beforeText ?? "";
  const afterText = opts?.afterText ?? "";
  let focusBlockId: string | undefined;

  const buildReplacement = (original: DocBlock): DocBlock[] => {
    const out: DocBlock[] = [];
    if (beforeText !== "") {
      out.push(
        original.type === "heading"
          ? { id: original.id, type: "heading", level: original.level, text: beforeText }
          : { id: original.id, type: "prose", text: beforeText },
      );
      out.push(...inserted);
    } else {
      const [first, ...rest] = inserted;
      out.push({ ...first, id: original.id });
      out.push(...rest);
    }
    if (afterText !== "") {
      const tail: DocBlock = { id: makeBlockId(), type: "prose", text: afterText };
      out.push(tail);
      focusBlockId = tail.id;
    } else {
      focusBlockId = out.at(-1)?.id;
    }
    return out;
  };

  const walk = (list: readonly DocBlock[]): { readonly list: DocBlock[]; readonly done: boolean } => {
    const out: DocBlock[] = [];
    let done = false;
    for (const b of list) {
      if (!done && b.id === targetId) {
        out.push(...buildReplacement(b));
        done = true;
        continue;
      }
      let next = b;
      if (!done && next.children) {
        const res = walk(next.children);
        if (res.done) {
          done = true;
          next = { ...next, children: res.list };
        }
      }
      if (!done && next.type === "columns") {
        const cols: DocColumn[] = [];
        for (const col of next.columns) {
          if (!done) {
            const res = walk(col.blocks);
            if (res.done) done = true;
            cols.push({ ...col, blocks: res.list });
          } else {
            cols.push(col);
          }
        }
        if (done) next = { ...next, columns: cols };
      }
      out.push(next);
    }
    return { list: out, done };
  };

  const res = walk(blocks);
  return { blocks: res.list, focusBlockId };
}

function flattenSelectableBlockIds(blocks: readonly DocBlock[]): string[] {
  const ids: string[] = [];
  visitBlocks(blocks, (b) => ids.push(b.id));
  return ids;
}

export function selectContiguousBlockIds(blocks: readonly DocBlock[], anchorId: string, focusId: string): ReadonlySet<string> {
  const flat = flattenSelectableBlockIds(blocks);
  const a = flat.indexOf(anchorId);
  const b = flat.indexOf(focusId);
  if (a === -1 && b === -1) return new Set();
  if (a === -1) return new Set([focusId]);
  if (b === -1) return new Set([anchorId]);
  const lo = Math.min(a, b);
  const hi = Math.max(a, b);
  return new Set(flat.slice(lo, hi + 1));
}

export function collectBlocksByIdSet(blocks: readonly DocBlock[], selectedIds: ReadonlySet<string>): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (selectedIds.has(b.id)) {
      out.push(b);
      continue;
    }
    if (b.type === "columns") {
      for (const col of b.columns) {
        out.push(...collectBlocksByIdSet(col.blocks, selectedIds));
      }
    }
    if (b.children) {
      out.push(...collectBlocksByIdSet(b.children, selectedIds));
    }
  }
  return out;
}

export function moveSelectedBlocks(blocks: readonly DocBlock[], selectedIds: ReadonlySet<string>, direction: "up" | "down"): DocBlock[] {
  if (selectedIds.size === 0) return [...blocks];
  const moveInList = (list: readonly DocBlock[]): DocBlock[] => {
    const next = list.map((b) => {
      let cur = b;
      if (cur.children) cur = { ...cur, children: moveInList(cur.children) };
      if (cur.type === "columns") cur = { ...cur, columns: mapColumnBlocks(cur.columns, moveInList) };
      return cur;
    });
    if (direction === "up") {
      for (let i = 1; i < next.length; i++) {
        if (selectedIds.has(next[i].id) && !selectedIds.has(next[i - 1].id)) {
          const tmp = next[i - 1];
          next[i - 1] = next[i];
          next[i] = tmp;
        }
      }
    } else {
      for (let i = next.length - 2; i >= 0; i--) {
        if (selectedIds.has(next[i].id) && !selectedIds.has(next[i + 1].id)) {
          const tmp = next[i + 1];
          next[i + 1] = next[i];
          next[i] = tmp;
        }
      }
    }
    return next;
  };
  return moveInList(blocks);
}

export function duplicateSelectedBlocks(blocks: readonly DocBlock[], selectedIds: ReadonlySet<string>): DocBlock[] {
  if (selectedIds.size === 0) return [...blocks];
  const walk = (list: readonly DocBlock[]): DocBlock[] => {
    const out: DocBlock[] = [];
    for (const b of list) {
      if (selectedIds.has(b.id)) {
        out.push(b, cloneBlockWithFreshIds(b));
        continue;
      }
      let next = b;
      if (next.children) next = { ...next, children: walk(next.children) };
      if (next.type === "columns") next = { ...next, columns: mapColumnBlocks(next.columns, walk) };
      out.push(next);
    }
    return out;
  };
  return walk(blocks);
}

export function deleteSelectedBlocks(blocks: readonly DocBlock[], selectedIds: ReadonlySet<string>): DocBlock[] {
  if (selectedIds.size === 0) return [...blocks];
  const walk = (list: readonly DocBlock[]): DocBlock[] => {
    const out: DocBlock[] = [];
    for (const b of list) {
      if (selectedIds.has(b.id)) continue;
      let next = b;
      if (next.children) next = { ...next, children: walk(next.children) };
      if (next.type === "columns") next = { ...next, columns: mapColumnBlocks(next.columns, walk) };
      out.push(next);
    }
    return out;
  };
  return pruneEmptyColumnsContainers(walk(blocks));
}

export function turnSelectedBlocksInto(
  blocks: readonly DocBlock[],
  selectedIds: ReadonlySet<string>,
  targetType: BlockType,
  opts?: { readonly headingLevel?: 1 | 2 | 3; readonly listOrdered?: boolean },
): DocBlock[] {
  if (selectedIds.size === 0) return [...blocks];
  const walk = (list: readonly DocBlock[]): DocBlock[] =>
    list.map((b) => {
      if (selectedIds.has(b.id) && b.type !== "columns") {
        return turnBlockInto(b, targetType, opts);
      }
      let next = b;
      if (next.children) next = { ...next, children: walk(next.children) };
      if (next.type === "columns") next = { ...next, columns: mapColumnBlocks(next.columns, walk) };
      return next;
    });
  return walk(blocks);
}

export interface BlockSuggestionDiff {
  readonly suggestion: Suggestion;
  readonly blockId: string;
  readonly beforeText: string;
  readonly afterText: string;
  readonly isDelete: boolean;
}

function isDocBlockCandidate(v: unknown): v is DocBlock {
  return typeof v === "object" && v !== null && "id" in v && typeof v.id === "string" && "type" in v && typeof v.type === "string";
}

function parseDocBlocksFromSuggestionJson(raw: string): readonly DocBlock[] | undefined {
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== "object" || parsed === null || !("blocks" in parsed) || !Array.isArray(parsed.blocks)) {
      return undefined;
    }
    return parsed.blocks.filter(isDocBlockCandidate);
  } catch {
    return undefined;
  }
}

export function extractBlockSuggestions(blocks: readonly DocBlock[], suggestions: readonly Suggestion[]): readonly BlockSuggestionDiff[] {
  const open = suggestions.filter((s) => s.status === "open" && s.path === "structure/doc.json");
  if (open.length === 0 || blocks.length === 0) return [];
  const byId = new Map<string, DocBlock>();
  visitBlocks(blocks, (b) => byId.set(b.id, b));
  const out: BlockSuggestionDiff[] = [];

  for (const sug of open) {
    const target = sug.change.target?.trim();
    if (target !== undefined && target !== "" && byId.has(target)) {
      const blk = byId.get(target)!;
      out.push({
        suggestion: sug,
        blockId: target,
        beforeText: extractBlockText(blk),
        afterText: sug.change.delete === true ? "" : (sug.change.content ?? sug.change.patch ?? ""),
        isDelete: sug.change.delete === true,
      });
      continue;
    }
    if (sug.change.content !== undefined && sug.change.content !== "") {
      const parsedBlocks = parseDocBlocksFromSuggestionJson(sug.change.content);
      if (parsedBlocks !== undefined) {
        const matched = parsedBlocks.find((pb) => {
          const orig = byId.get(pb.id);
          return orig !== undefined && JSON.stringify(orig) !== JSON.stringify(pb);
        });
        if (matched !== undefined) {
          const orig = byId.get(matched.id)!;
          out.push({
            suggestion: sug,
            blockId: matched.id,
            beforeText: extractBlockText(orig),
            afterText: extractBlockText(matched),
            isDelete: false,
          });
          continue;
        }
      }
    }
    const fallbackBlock = blocks[0];
    if (fallbackBlock !== undefined) {
      out.push({
        suggestion: sug,
        blockId: fallbackBlock.id,
        beforeText: extractBlockText(fallbackBlock),
        afterText: sug.change.delete === true ? "" : (sug.change.summary ?? sug.change.content ?? sug.change.patch ?? ""),
        isDelete: sug.change.delete === true,
      });
    }
  }
  return out;
}

interface IndexedBlockLoc {
  readonly block: DocBlock;
  readonly parentId: string | undefined;
  readonly columnIndex: number | undefined;
  readonly afterBlockId: string | undefined;
}

function indexBlocks(blocks: readonly DocBlock[]): { readonly map: Map<string, IndexedBlockLoc>; readonly order: string[] } {
  const map = new Map<string, IndexedBlockLoc>();
  const order: string[] = [];

  const walk = (list: readonly DocBlock[], parentId: string | undefined, columnIndex: number | undefined) => {
    let prevId: string | undefined;
    for (const b of list) {
      map.set(b.id, { block: b, parentId, columnIndex, afterBlockId: prevId });
      order.push(b.id);
      prevId = b.id;
      if (b.type === "columns") {
        for (let c = 0; c < b.columns.length; c++) {
          walk(b.columns[c].blocks, b.id, c);
        }
      }
      if (b.children) {
        walk(b.children, b.id, undefined);
      }
    }
  };
  walk(blocks, undefined, undefined);
  return { map, order };
}

function primaryTextOfBlock(block: DocBlock): string | undefined {
  switch (block.type) {
    case "prose":
    case "heading":
    case "todo":
    case "quote":
    case "callout":
    case "toggle":
      return block.text;
    case "code":
      return block.code;
    case "math":
      return block.expression;
    case "typst":
    case "diagram":
      return block.source;
    default:
      return undefined;
  }
}

function stripNestedChildrenForCompare(block: DocBlock): string {
  if (block.type === "columns") {
    return JSON.stringify({
      ...block,
      columns: block.columns.map((c) => ({ ...c, blocks: [] })),
      children: undefined,
    });
  }
  return JSON.stringify({ ...block, children: undefined });
}

function computeUnicodeTextDiff(blockId: string, prevText: string, nextText: string): Extract<DocMutationOp, { op: "textDiff" }> | undefined {
  if (prevText === nextText) return undefined;
  const prevChars = [...prevText];
  const nextChars = [...nextText];
  let prefix = 0;
  while (prefix < prevChars.length && prefix < nextChars.length && prevChars[prefix] === nextChars[prefix]) {
    prefix += 1;
  }
  let suffix = 0;
  while (
    suffix < prevChars.length - prefix &&
    suffix < nextChars.length - prefix &&
    prevChars[prevChars.length - 1 - suffix] === nextChars[nextChars.length - 1 - suffix]
  ) {
    suffix += 1;
  }
  const deleteCount = prevChars.length - prefix - suffix;
  const insert = nextChars.slice(prefix, nextChars.length - suffix).join("");
  return { op: "textDiff", blockId, offset: prefix, deleteCount, insert };
}

function withPrimaryText(block: DocBlock, text: string): DocBlock {
  switch (block.type) {
    case "prose":
    case "heading":
    case "todo":
    case "quote":
    case "callout":
    case "toggle":
      return { ...block, text };
    case "code":
      return { ...block, code: text };
    case "math":
      return { ...block, expression: text };
    case "typst":
    case "diagram":
      return { ...block, source: text };
    default:
      return block;
  }
}

export function computeDocMutationOps(prevBlocks: readonly DocBlock[], nextBlocks: readonly DocBlock[]): DocMutationOp[] {
  const prevIdx = indexBlocks(prevBlocks);
  const nextIdx = indexBlocks(nextBlocks);
  const ops: DocMutationOp[] = [];

  for (const prevId of prevIdx.order) {
    if (!nextIdx.map.has(prevId)) {
      const loc = prevIdx.map.get(prevId)!;
      if (loc.parentId === undefined || nextIdx.map.has(loc.parentId)) {
        ops.push({ op: "deleteBlock", blockId: prevId });
      }
    }
  }

  for (const nextId of nextIdx.order) {
    const nextLoc = nextIdx.map.get(nextId)!;
    const prevLoc = prevIdx.map.get(nextId);
    if (!prevLoc) {
      // Only emit InsertBlock if parent isn't also newly inserted (newly inserted parent carries its children).
      if (nextLoc.parentId !== undefined && !prevIdx.map.has(nextLoc.parentId)) {
        continue;
      }
      ops.push({
        op: "insertBlock",
        block: nextLoc.block,
        ...(nextLoc.parentId !== undefined ? { parentId: nextLoc.parentId } : {}),
        ...(nextLoc.columnIndex !== undefined ? { columnIndex: nextLoc.columnIndex } : {}),
        ...(nextLoc.afterBlockId !== undefined ? { afterBlockId: nextLoc.afterBlockId } : {}),
      });
      continue;
    }

    if (prevLoc.parentId !== nextLoc.parentId || prevLoc.columnIndex !== nextLoc.columnIndex || prevLoc.afterBlockId !== nextLoc.afterBlockId) {
      ops.push({
        op: "moveBlock",
        blockId: nextId,
        ...(nextLoc.parentId !== undefined ? { parentId: nextLoc.parentId } : {}),
        ...(nextLoc.columnIndex !== undefined ? { columnIndex: nextLoc.columnIndex } : {}),
        ...(nextLoc.afterBlockId !== undefined ? { afterBlockId: nextLoc.afterBlockId } : {}),
      });
    }

    if (stripNestedChildrenForCompare(prevLoc.block) !== stripNestedChildrenForCompare(nextLoc.block)) {
      const prevPrimary = primaryTextOfBlock(prevLoc.block);
      const nextPrimary = primaryTextOfBlock(nextLoc.block);
      if (
        prevLoc.block.type === nextLoc.block.type &&
        prevPrimary !== undefined &&
        nextPrimary !== undefined &&
        stripNestedChildrenForCompare(withPrimaryText(prevLoc.block, "")) === stripNestedChildrenForCompare(withPrimaryText(nextLoc.block, ""))
      ) {
        const diff = computeUnicodeTextDiff(nextId, prevPrimary, nextPrimary);
        if (diff) ops.push(diff);
      } else {
        ops.push({ op: "updateBlock", block: nextLoc.block });
      }
    }
  }

  return ops;
}

function applyDocMutationOpsToBlocks(blocks: readonly DocBlock[], ops: readonly DocMutationOp[]): DocBlock[] {
  let cur: DocBlock[] = [...blocks];
  for (const op of ops) {
    switch (op.op) {
      case "insertBlock": {
        const cleaned = findAndRemoveBlock(cur, op.block.id).blocks;
        if (op.parentId !== undefined) {
          cur = replaceBlockById(cleaned, op.parentId, (parent) => {
            if (parent.type === "columns") {
              const cIdx = Math.max(0, Math.min(parent.columns.length - 1, op.columnIndex ?? 0));
              const cols = parent.columns.map((col, idx) => {
                if (idx !== cIdx) return col;
                const list = [...col.blocks];
                if (op.afterBlockId !== undefined) {
                  const pos = list.findIndex((b) => b.id === op.afterBlockId);
                  list.splice(pos >= 0 ? pos + 1 : list.length, 0, op.block);
                } else {
                  list.unshift(op.block);
                }
                return { ...col, blocks: list };
              });
              return { ...parent, columns: cols };
            }
            const children = [...(parent.children ?? [])];
            if (op.afterBlockId !== undefined) {
              const pos = children.findIndex((b) => b.id === op.afterBlockId);
              children.splice(pos >= 0 ? pos + 1 : children.length, 0, op.block);
            } else {
              children.unshift(op.block);
            }
            return { ...parent, children };
          });
        } else {
          cur = op.afterBlockId !== undefined ? insertBlockAfter(cleaned, op.afterBlockId, op.block) : [op.block, ...cleaned];
        }
        break;
      }
      case "updateBlock":
        cur = replaceBlockById(cur, op.block.id, () => op.block);
        break;
      case "moveBlock": {
        const removedRes = findAndRemoveBlock(cur, op.blockId);
        if (!removedRes.removed) break;
        const moved = removedRes.removed;
        cur = applyDocMutationOpsToBlocks(removedRes.blocks, [
          {
            op: "insertBlock",
            block: moved,
            ...(op.parentId !== undefined ? { parentId: op.parentId } : {}),
            ...(op.columnIndex !== undefined ? { columnIndex: op.columnIndex } : {}),
            ...(op.afterBlockId !== undefined ? { afterBlockId: op.afterBlockId } : {}),
          },
        ]);
        break;
      }
      case "deleteBlock":
        cur = deleteBlockById(cur, op.blockId);
        break;
      case "textDiff":
        cur = replaceBlockById(cur, op.blockId, (b) => {
          const curText = primaryTextOfBlock(b);
          if (curText === undefined) return b;
          const chars = [...curText];
          const start = Math.max(0, Math.min(chars.length, op.offset));
          const end = Math.max(start, Math.min(chars.length, start + op.deleteCount));
          const updated = `${chars.slice(0, start).join("")}${op.insert}${chars.slice(end).join("")}`;
          return withPrimaryText(b, updated);
        });
        break;
    }
  }
  return cur;
}

interface UndoEntry {
  readonly undoOps: readonly DocMutationOp[];
  readonly redoOps: readonly DocMutationOp[];
  readonly beforeFocus?: BlockFocusTarget | undefined;
  readonly afterFocus?: BlockFocusTarget | undefined;
}

/** Typing within this window of the previous keystroke in the same block undoes as one step, as ProseMirror's history groups it. */
const UNDO_TYPING_GROUP_MS = 500;

function typingBlockIdOf(ops: readonly DocMutationOp[]): string | undefined {
  let blockId: string | undefined;
  for (const op of ops) {
    if (op.op !== "textDiff" || (blockId !== undefined && op.blockId !== blockId)) return undefined;
    blockId = op.blockId;
  }
  return blockId;
}

/** The doc's one undo history: text fields route Mod-z here instead of keeping their own, so a field's undo is never recorded back as a new edit. */
export class LocalDocUndoStack {
  private undoStack: UndoEntry[] = [];
  private redoStack: UndoEntry[] = [];
  private readonly maxEntries = 100;
  private typingGroup: { readonly blockId: string; readonly at: number } | undefined;

  constructor(private readonly now: () => number = Date.now) {}

  clear(): void {
    this.undoStack = [];
    this.redoStack = [];
    this.typingGroup = undefined;
  }

  canUndo(): boolean {
    return this.undoStack.length > 0;
  }

  canRedo(): boolean {
    return this.redoStack.length > 0;
  }

  record(
    prevBlocks: readonly DocBlock[],
    nextBlocks: readonly DocBlock[],
    focus?: { readonly before?: BlockFocusTarget | undefined; readonly after?: BlockFocusTarget | undefined },
  ): void {
    const redoOps = computeDocMutationOps(prevBlocks, nextBlocks);
    if (redoOps.length === 0) return;
    const undoOps = computeDocMutationOps(nextBlocks, prevBlocks);
    this.redoStack = [];
    const at = this.now();
    const typingBlockId = typingBlockIdOf(redoOps);
    const group = this.typingGroup;
    const last = this.undoStack.at(-1);
    this.typingGroup = typingBlockId !== undefined ? { blockId: typingBlockId, at } : undefined;
    if (last !== undefined && group !== undefined && group.blockId === typingBlockId && at - group.at <= UNDO_TYPING_GROUP_MS) {
      this.undoStack[this.undoStack.length - 1] = {
        undoOps: [...undoOps, ...last.undoOps],
        redoOps: [...last.redoOps, ...redoOps],
        beforeFocus: last.beforeFocus,
        afterFocus: focus?.after ?? last.afterFocus,
      };
      return;
    }
    this.undoStack.push({
      undoOps,
      redoOps,
      beforeFocus: focus?.before,
      afterFocus: focus?.after,
    });
    if (this.undoStack.length > this.maxEntries) {
      this.undoStack.shift();
    }
  }

  undo(currentBlocks: readonly DocBlock[]): { readonly blocks: DocBlock[]; readonly focus?: BlockFocusTarget | undefined } | undefined {
    this.typingGroup = undefined;
    const entry = this.undoStack.pop();
    if (!entry) return undefined;
    this.redoStack.push(entry);
    return {
      blocks: applyDocMutationOpsToBlocks(currentBlocks, entry.undoOps),
      focus: entry.beforeFocus,
    };
  }

  redo(currentBlocks: readonly DocBlock[]): { readonly blocks: DocBlock[]; readonly focus?: BlockFocusTarget | undefined } | undefined {
    this.typingGroup = undefined;
    const entry = this.redoStack.pop();
    if (!entry) return undefined;
    this.undoStack.push(entry);
    return {
      blocks: applyDocMutationOpsToBlocks(currentBlocks, entry.redoOps),
      focus: entry.afterFocus,
    };
  }
}
