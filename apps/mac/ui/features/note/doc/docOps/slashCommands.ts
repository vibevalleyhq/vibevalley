import { t } from "@vibevalley/i18n";
import type { CalloutTone, DocBlock, DocKpiItem } from "@vibevalley/protocol";
import { issueId, noteId } from "@vibevalley/protocol/schema";
import type { ThemeTone } from "@vibevalley/ui/components";

import type { IconName } from "../../../../design/icons";
import { matches } from "../../../../infra/base/search";

export type BlockType = DocBlock["type"];
export type BlockFamily = "text" | "layout" | "render" | "link" | "media" | "entity";
export const SLASH_FAMILIES: readonly BlockFamily[] = ["text", "layout", "link", "render", "media", "entity"];

/** Maps every `BlockKind` into its `#332` UI family without altering wire schema. */
export function blockFamilyOf(type: BlockType): BlockFamily {
  switch (type) {
    case "prose":
    case "heading":
    case "bulleted":
    case "numbered":
    case "todo":
    case "quote":
    case "divider":
      return "text";
    case "toggle":
    case "callout":
    case "code":
    case "table":
    case "toc":
    case "columns":
    case "column":
    case "pageBreak":
      return "layout";
    case "diagram":
    case "chart":
    case "math":
    case "svgArtifact":
    case "motionScene":
    case "widget":
    case "preview":
    case "kpi":
      return "render";
    case "bookmark":
    case "embed":
      return "link";
    case "media":
    case "compare":
      return "media";
    case "baseEmbed":
    case "issueCard":
    case "issueList":
      return "entity";
  }
}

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
  | "svgArtifact"
  | "embed"
  | "motionScene"
  | "widget"
  | "columns"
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
  readonly family: BlockFamily;
  readonly secondary?: boolean;
  readonly action?: "aiImage";
  readonly headingLevel?: 1 | 2 | 3;
  readonly columnCount?: 2 | 3 | 4;
  readonly labelKey: `web.note.doc.slash.${SlashI18nId}.label`;
  readonly descKey: `web.note.doc.slash.${SlashI18nId}.desc`;
  readonly shortcut?: string;
  readonly icon: IconName;
  readonly keywords: readonly string[];
}

export const SLASH_COMMANDS: readonly SlashCommandItem[] = [
  {
    key: "prose",
    type: "prose",
    family: "text",
    labelKey: "web.note.doc.slash.prose.label",
    descKey: "web.note.doc.slash.prose.desc",
    icon: "edit",
    keywords: ["paragraph", "text", "prose", "p", "wenben", "duanluo"],
  },
  {
    key: "heading-1",
    type: "heading",
    family: "text",
    headingLevel: 1,
    labelKey: "web.note.doc.slash.heading1.label",
    descKey: "web.note.doc.slash.heading1.desc",
    shortcut: "#",
    icon: "notes",
    keywords: ["h1", "heading", "title", "biaoti"],
  },
  {
    key: "heading-2",
    type: "heading",
    family: "text",
    headingLevel: 2,
    labelKey: "web.note.doc.slash.heading2.label",
    descKey: "web.note.doc.slash.heading2.desc",
    shortcut: "##",
    icon: "notes",
    keywords: ["h2", "heading", "subtitle", "erjibiaoti"],
  },
  {
    key: "heading-3",
    type: "heading",
    family: "text",
    headingLevel: 3,
    labelKey: "web.note.doc.slash.heading3.label",
    descKey: "web.note.doc.slash.heading3.desc",
    shortcut: "###",
    icon: "notes",
    keywords: ["h3", "heading", "sanjibiaoti"],
  },
  {
    key: "list-bullet",
    type: "bulleted",
    family: "text",
    labelKey: "web.note.doc.slash.listBullet.label",
    descKey: "web.note.doc.slash.listBullet.desc",
    shortcut: "-",
    icon: "indent",
    keywords: ["ul", "bullet", "list", "liebiao"],
  },
  {
    key: "list-ordered",
    type: "numbered",
    family: "text",
    labelKey: "web.note.doc.slash.listOrdered.label",
    descKey: "web.note.doc.slash.listOrdered.desc",
    shortcut: "1.",
    icon: "log",
    keywords: ["ol", "ordered", "numbered", "list", "youxuliebiao"],
  },
  {
    key: "todo",
    type: "todo",
    family: "text",
    labelKey: "web.note.doc.slash.todo.label",
    descKey: "web.note.doc.slash.todo.desc",
    shortcut: "[]",
    icon: "ticked",
    keywords: ["todo", "task", "checkbox", "daiban"],
  },
  {
    key: "quote",
    type: "quote",
    family: "text",
    labelKey: "web.note.doc.slash.quote.label",
    descKey: "web.note.doc.slash.quote.desc",
    shortcut: ">",
    icon: "reply",
    keywords: ["quote", "blockquote", "citation", "yinyong"],
  },
  {
    key: "divider",
    type: "divider",
    family: "text",
    labelKey: "web.note.doc.slash.divider.label",
    descKey: "web.note.doc.slash.divider.desc",
    shortcut: "---",
    icon: "minus",
    keywords: ["divider", "hr", "line", "separator", "fengexian"],
  },
  {
    key: "callout",
    type: "callout",
    family: "layout",
    labelKey: "web.note.doc.slash.callout.label",
    descKey: "web.note.doc.slash.callout.desc",
    icon: "info",
    keywords: ["callout", "notice", "alert", "tip", "tishi"],
  },
  {
    key: "toggle",
    type: "toggle",
    family: "layout",
    labelKey: "web.note.doc.slash.toggle.label",
    descKey: "web.note.doc.slash.toggle.desc",
    icon: "expand",
    keywords: ["toggle", "collapse", "details", "zhedie"],
  },
  {
    key: "code",
    type: "code",
    family: "layout",
    labelKey: "web.note.doc.slash.code.label",
    descKey: "web.note.doc.slash.code.desc",
    shortcut: "```",
    icon: "terminal",
    keywords: ["code", "fence", "snippet", "daima"],
  },
  {
    key: "table",
    type: "table",
    family: "layout",
    labelKey: "web.note.doc.slash.table.label",
    descKey: "web.note.doc.slash.table.desc",
    icon: "catalog",
    keywords: ["table", "grid", "biaoge"],
  },
  {
    key: "toc",
    type: "toc",
    family: "layout",
    labelKey: "web.note.doc.slash.toc.label",
    descKey: "web.note.doc.slash.toc.desc",
    icon: "sidebarRight",
    keywords: ["toc", "outline", "contents", "mulu"],
  },
  {
    key: "columns",
    type: "columns",
    family: "layout",
    columnCount: 2,
    labelKey: "web.note.doc.slash.columns.label",
    descKey: "web.note.doc.slash.columns.desc",
    shortcut: "/2col",
    icon: "sidebar",
    keywords: ["columns", "col", "2col", "columns2", "two", "grid", "layout", "2lan", "fenlan"],
  },
  {
    key: "columns3",
    type: "columns",
    family: "layout",
    secondary: true,
    columnCount: 3,
    labelKey: "web.note.doc.slash.columns3.label",
    descKey: "web.note.doc.slash.columns3.desc",
    shortcut: "/3col",
    icon: "sidebar",
    keywords: ["3col", "columns3", "three", "columns", "3lan", "fenlan"],
  },
  {
    key: "columns4",
    type: "columns",
    family: "layout",
    secondary: true,
    columnCount: 4,
    labelKey: "web.note.doc.slash.columns4.label",
    descKey: "web.note.doc.slash.columns4.desc",
    shortcut: "/4col",
    icon: "sidebar",
    keywords: ["4col", "columns4", "four", "columns", "4lan", "fenlan"],
  },
  {
    key: "pageBreak",
    type: "pageBreak",
    family: "layout",
    labelKey: "web.note.doc.slash.pageBreak.label",
    descKey: "web.note.doc.slash.pageBreak.desc",
    icon: "present",
    keywords: ["pagebreak", "slide", "presenter", "fenye"],
  },
  {
    key: "bookmark",
    type: "bookmark",
    family: "link",
    labelKey: "web.note.doc.slash.bookmark.label",
    descKey: "web.note.doc.slash.bookmark.desc",
    icon: "link",
    keywords: ["bookmark", "url", "link", "shuqian"],
  },
  {
    key: "embed",
    type: "embed",
    family: "link",
    labelKey: "web.note.doc.slash.embed.label",
    descKey: "web.note.doc.slash.embed.desc",
    icon: "web",
    keywords: ["embed", "youtube", "bilibili", "twitter", "x", "figma", "github", "video", "qianru"],
  },
  {
    key: "diagram",
    type: "diagram",
    family: "render",
    labelKey: "web.note.doc.slash.diagram.label",
    descKey: "web.note.doc.slash.diagram.desc",
    icon: "branch",
    keywords: ["diagram", "mermaid", "flowchart", "jiagoutu"],
  },
  {
    key: "chart",
    type: "chart",
    family: "render",
    labelKey: "web.note.doc.slash.chart.label",
    descKey: "web.note.doc.slash.chart.desc",
    icon: "realtime",
    keywords: ["chart", "graph", "bar", "line", "tubiao"],
  },
  {
    key: "math",
    type: "math",
    family: "render",
    labelKey: "web.note.doc.slash.math.label",
    descKey: "web.note.doc.slash.math.desc",
    shortcut: "$$",
    icon: "understand",
    keywords: ["math", "latex", "formula", "equation", "gongshi"],
  },
  {
    key: "svgArtifact",
    type: "svgArtifact",
    family: "render",
    secondary: true,
    labelKey: "web.note.doc.slash.svgArtifact.label",
    descKey: "web.note.doc.slash.svgArtifact.desc",
    shortcut: "```svg-artifact",
    icon: "understand",
    keywords: ["svg", "artifact", "architecture", "stage", "interactive", "widget", "jiagou"],
  },
  {
    key: "motionScene",
    type: "motionScene",
    family: "render",
    secondary: true,
    labelKey: "web.note.doc.slash.motionScene.label",
    descKey: "web.note.doc.slash.motionScene.desc",
    shortcut: "```dolly",
    icon: "play",
    keywords: ["dolly", "motion", "2d", "animation", "svg", "dongxiao"],
  },
  {
    key: "widget",
    type: "widget",
    family: "render",
    secondary: true,
    labelKey: "web.note.doc.slash.widget.label",
    descKey: "web.note.doc.slash.widget.desc",
    shortcut: "```widget",
    icon: "command",
    keywords: ["widget", "applet", "quickjs", "miniapp", "xiaochengxu", "sandbox"],
  },
  {
    key: "preview",
    type: "preview",
    family: "render",
    secondary: true,
    labelKey: "web.note.doc.slash.preview.label",
    descKey: "web.note.doc.slash.preview.desc",
    icon: "web",
    keywords: ["preview", "html", "prototype", "yulan"],
  },
  {
    key: "kpi",
    type: "kpi",
    family: "render",
    labelKey: "web.note.doc.slash.kpi.label",
    descKey: "web.note.doc.slash.kpi.desc",
    icon: "spend",
    keywords: ["kpi", "metric", "stat", "zhibiao"],
  },
  {
    key: "media",
    type: "media",
    family: "media",
    labelKey: "web.note.doc.slash.media.label",
    descKey: "web.note.doc.slash.media.desc",
    icon: "image",
    keywords: ["media", "image", "audio", "video", "tupian"],
  },
  {
    key: "ai-image",
    type: "media",
    family: "media",
    action: "aiImage",
    labelKey: "web.note.doc.slash.aiImage.label",
    descKey: "web.note.doc.slash.aiImage.desc",
    icon: "generate",
    keywords: ["ai", "image", "generate", "shengtu", "tupian", "peitu"],
  },
  {
    key: "compare",
    type: "compare",
    family: "media",
    labelKey: "web.note.doc.slash.compare.label",
    descKey: "web.note.doc.slash.compare.desc",
    icon: "diff",
    keywords: ["compare", "diff", "before", "after", "duibi"],
  },
  {
    key: "baseEmbed",
    type: "baseEmbed",
    family: "entity",
    labelKey: "web.note.doc.slash.baseEmbed.label",
    descKey: "web.note.doc.slash.baseEmbed.desc",
    icon: "catalog",
    keywords: ["base", "embed", "database", "duoweiku"],
  },
  {
    key: "reviewTable",
    type: "baseEmbed",
    family: "entity",
    labelKey: "web.note.doc.slash.reviewTable.label",
    descKey: "web.note.doc.slash.reviewTable.desc",
    icon: "diff",
    keywords: ["review-table", "review", "visual", "compare", "zoucha", "duibi", "before", "after"],
  },
  {
    key: "issueCard",
    type: "issueCard",
    family: "entity",
    labelKey: "web.note.doc.slash.issueCard.label",
    descKey: "web.note.doc.slash.issueCard.desc",
    icon: "issues",
    keywords: ["issue", "card", "gongdan"],
  },
  {
    key: "issueList",
    type: "issueList",
    family: "entity",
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

export function makeColumn(id = makeBlockId("col"), children: readonly DocBlock[] = [{ id: makeBlockId(), type: "prose", text: "" }]): DocBlock {
  return { id, type: "column", widthRatio: 1, children: [...children] };
}

export function createDefaultBlock(
  type: BlockType,
  opts?: { readonly id?: string; readonly headingLevel?: 1 | 2 | 3; readonly columnCount?: 2 | 3 | 4 },
): DocBlock {
  const id = opts?.id ?? makeBlockId();
  switch (type) {
    case "prose":
      return { id, type: "prose", text: "" };
    case "heading":
      return { id, type: "heading", level: opts?.headingLevel ?? 1, text: "" };
    case "bulleted":
      return { id, type: "bulleted", text: "" };
    case "numbered":
      return { id, type: "numbered", text: "" };
    case "todo":
      return { id, type: "todo", checked: false, text: "" };
    case "quote":
      return { id, type: "quote", text: "" };
    case "divider":
      return { id, type: "divider" };
    case "toggle":
      return { id, type: "toggle", title: "", collapsed: false, children: [{ id: makeBlockId(), type: "prose", text: "" }] };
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
      return { id, type: "columns", children: Array.from({ length: colCount }, () => makeColumn()) };
    }
    case "column":
      return makeColumn(id);
    case "pageBreak":
      return { id, type: "pageBreak", title: "Next Slide", speakerNotes: "" };
    case "kpi":
      return {
        id,
        type: "kpi",
        items: [{ label: "Metric", value: "0" }],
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

function slashFamilyLabel(family: BlockFamily): string {
  switch (family) {
    case "text":
      return t("web.note.doc.slashFamily.text");
    case "layout":
      return t("web.note.doc.slashFamily.layout");
    case "link":
      return t("web.note.doc.slashFamily.link");
    case "render":
      return t("web.note.doc.slashFamily.render");
    case "media":
      return t("web.note.doc.slashFamily.media");
    case "entity":
      return t("web.note.doc.slashFamily.entity");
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

export function partitionSlashCommands(
  items: readonly SlashCommandItem[],
  opts: { readonly query: string; readonly expanded: boolean },
): { readonly visible: readonly SlashCommandItem[]; readonly hiddenCount: number } {
  if (opts.expanded || opts.query.trim().length > 0) {
    return { visible: items, hiddenCount: 0 };
  }
  const visible: SlashCommandItem[] = [];
  let hiddenCount = 0;
  for (const item of items) {
    if (item.secondary === true) {
      hiddenCount += 1;
    } else {
      visible.push(item);
    }
  }
  return { visible, hiddenCount };
}

export function groupSlashCommands(
  items: readonly SlashCommandItem[],
): readonly { readonly family: BlockFamily; readonly label: string; readonly items: readonly SlashCommandItem[] }[] {
  const out: { family: BlockFamily; label: string; items: SlashCommandItem[] }[] = [];
  for (const family of SLASH_FAMILIES) {
    const matched = items.filter((item) => item.family === family);
    if (matched.length > 0) {
      out.push({ family, label: slashFamilyLabel(family), items: matched });
    }
  }
  return out;
}

export interface TurnIntoOption {
  readonly key: string;
  readonly type: BlockType;
  readonly headingLevel?: 1 | 2 | 3;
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

/** Code, math and toggles stay in the gutter menu. */
export const FORMAT_BAR_TURN_INTO_OPTIONS: readonly TurnIntoOption[] = TURN_INTO_OPTIONS.filter((opt) => FORMAT_BAR_TURN_INTO_KEYS.has(opt.key));

export function extractBlockText(block: DocBlock): string {
  switch (block.type) {
    case "prose":
    case "heading":
    case "bulleted":
    case "numbered":
    case "todo":
    case "quote":
    case "callout":
      return block.text;
    case "toggle":
      return block.title;
    case "code":
      return block.code;
    case "math":
      return block.expression;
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
    case "column":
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

export function turnBlockInto(block: DocBlock, targetType: BlockType, opts?: { readonly headingLevel?: 1 | 2 | 3 }): DocBlock {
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
    case "bulleted":
      return { id: block.id, type: "bulleted", text: text.replaceAll("\n", " "), ...extra };
    case "numbered":
      return { id: block.id, type: "numbered", text: text.replaceAll("\n", " "), ...extra };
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
    case "toggle": {
      if (block.type === "toggle") return block;
      const [title = "", ...rest] = text.split(/\r?\n/u);
      const body = rest.join("\n");
      const bodyBlocks: DocBlock[] = body !== "" ? [{ id: makeBlockId(), type: "prose", text: body }] : [];
      return { id: block.id, type: "toggle", title, collapsed: block.collapsed ?? false, children: [...bodyBlocks, ...(block.children ?? [])] };
    }
    case "callout":
      return { id: block.id, type: "callout", tone: block.type === "callout" ? block.tone : "info", text, ...extra };
    case "code":
      return { id: block.id, type: "code", language: block.type === "code" ? block.language : "plaintext", code: text, ...extra };
    case "math":
      return { id: block.id, type: "math", expression: text, display: true, ...extra };
    case "diagram":
      return { id: block.id, type: "diagram", source: text || "flowchart LR\n  A --> B", ...extra };
    default:
      return createDefaultBlock(targetType, { id: block.id });
  }
}

export function buildChartSpecJson(block: Extract<DocBlock, { type: "chart" }>, width = 640): string {
  const kind = block.kind;
  return JSON.stringify({
    type: kind,
    width,
    height: 240,
    categories: block.labels,
    series: block.series,
    ...(kind === "line" ? { interpolation: "smooth", showPoints: true } : { cornerRadius: 4 }),
  });
}

interface CalloutVisual {
  readonly tone: CalloutTone;
  readonly label: string;
  readonly icon: IconName;
  readonly iconTone: ThemeTone;
  /** The 3px rule on the callout's left edge. */
  readonly barClass: string;
  /** The theme color tinting the callout's ground, and how much of it; none leaves the page showing. */
  readonly tint?: { readonly token: ThemeTone; readonly part: number } | undefined;
}

// Water is reserved for "in progress" (docs/design/01-philosophy-and-tokens.md), so plain information stays neutral.
export function calloutVisualOf(tone: CalloutTone): CalloutVisual {
  switch (tone) {
    case "tip":
      return { tone, label: t("web.note.doc.calloutTones.tip"), icon: "check", iconTone: "leaf", barClass: "bg-leaf", tint: { token: "leaf", part: 0.07 } };
    case "warn":
      return {
        tone,
        label: t("web.note.doc.calloutTones.warn"),
        icon: "warn",
        iconTone: "warn-ink",
        barClass: "bg-wheat",
        tint: { token: "wheat", part: 0.08 },
      };
    case "danger":
      return {
        tone,
        label: t("web.note.doc.calloutTones.danger"),
        icon: "cross",
        iconTone: "berry",
        barClass: "bg-berry",
        tint: { token: "berry", part: 0.06 },
      };
    case "note":
      return { tone, label: t("web.note.doc.calloutTones.note"), icon: "notes", iconTone: "faint", barClass: "bg-line-strong" };
    case "info":
      return { tone, label: t("web.note.doc.calloutTones.info"), icon: "info", iconTone: "muted", barClass: "bg-idle", tint: { token: "ink", part: 0.03 } };
  }
}

export function calloutToneLabel(tone: CalloutTone): string {
  return calloutVisualOf(tone).label;
}

export function isTurnIntoActive(block: DocBlock, opt: TurnIntoOption): boolean {
  if (block.type !== opt.type) return false;
  if (block.type === "heading") return block.level === opt.headingLevel;
  return true;
}

export function updateKpiItem(items: readonly DocKpiItem[], idx: number, patch: Partial<DocKpiItem>): DocKpiItem[] {
  return items.map((item, i) => (i === idx ? { ...item, ...patch } : item));
}
