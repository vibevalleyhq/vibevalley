import "../../../infra/polyfill";
import { describe, expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { LOCAL_USER_PARTICIPANT, type BaseViewSnapshot, type DocBlock, type Note } from "@vibevalley/protocol";
import { noteId as toNoteId } from "@vibevalley/protocol/schema";

import { fakeHost } from "../../../fixtures/fakeHost";
import { responses as noteResponses } from "../../../fixtures/notes";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";
import { setCoreBridgeForTest } from "../../../infra/rich";
import {
  addTableColumn,
  addTableRow,
  blockFamilyOf,
  buildChartSpecJson,
  computeDocMutationOps,
  computeDocStats,
  computeFormatBarPlacement,
  computeSlideIndices,
  computeTableColumnWidths,
  computeTableDraggedColumnWidths,
  columnRatios,
  columnsOf,
  createDefaultBlock,
  cycleTableAlignment,
  DEFAULT_TABLE_ROW_HEIGHT,
  deleteBlockById,
  deleteSelectedBlocks,
  detectSlashTrigger,
  detectWikilinkTrigger,
  duplicateBlockById,
  duplicateSelectedBlocks,
  estimateInlineRichTextOffset,
  extractTocEntries,
  filterSlashCommands,
  formatWikilinkToken,
  groupSlashCommands,
  insertBlockAfter,
  insertTableRowAt,
  isTurnIntoActive,
  LocalDocUndoStack,
  matchMarkdownInputRule,
  mergeBlockBackward,
  moveBlockById,
  moveBlockToDropTarget,
  moveSelectedBlocks,
  moveTableRow,
  neighborBlockId,
  parseInlineLinkSegments,
  parseInlineMarkdownRuns,
  parseMarkdownToBlocks,
  partitionSlashCommands,
  removeTableColumn,
  removeTableRow,
  replaceBlockWithManyById,
  resetColumnsRatio,
  selectContiguousBlockIds,
  setColumnsCount,
  setColumnsRatioPreset,
  shouldAutoSplitPasteMarkdown,
  SLASH_COMMANDS,
  SLASH_FAMILIES,
  splitBlockAtSelection,
  stripSlashTrigger,
  TURN_INTO_OPTIONS,
  turnBlockInto,
  turnSelectedBlocksInto,
  unstackColumnsById,
  updateColumnWidthRatios,
  updateTableCell,
  updateTableHeader,
} from "./docOps";
import { extractAttachmentIdFromSrc, normalizeNoteAssetPath, resolveNoteMediaSrcSync } from "./resolveMediaSrc";
import { caretOffsetAtPoint, richInlineReadSegments } from "./RichInlineRead";

const ALL_24_BLOCK_TYPES: readonly DocBlock["type"][] = [
  "prose",
  "heading",
  "bulleted",
  "numbered",
  "todo",
  "quote",
  "divider",
  "toggle",
  "callout",
  "code",
  "table",
  "bookmark",
  "toc",
  "math",
  "columns",
  "pageBreak",
  "kpi",
  "chart",
  "diagram",
  "compare",
  "media",
  "preview",
  "baseEmbed",
  "issueCard",
  "issueList",
];

describe("docOps: 24 BlockKinds, Markdown rules, Turn Into, Slash & Wikilink ops", () => {
  test("covers all 24 BlockKinds in SLASH_COMMANDS and createDefaultBlock", () => {
    const slashTypes = new Set(SLASH_COMMANDS.map((c) => c.type));
    for (const type of ALL_24_BLOCK_TYPES) {
      expect(slashTypes.has(type)).toBe(true);
      const created = createDefaultBlock(type, { id: `id_${type}` });
      expect(created.id).toBe(`id_${type}`);
      expect(created.type).toBe(type);
    }
    const groups = groupSlashCommands(SLASH_COMMANDS);
    expect(groups.map((g) => g.family)).toEqual([...SLASH_FAMILIES]);
    for (const group of groups) {
      expect(group.items.length).toBeGreaterThanOrEqual(2);
    }
  });

  test("filterSlashCommands filters by label, shortcut, and pinyin alias", () => {
    expect(filterSlashCommands("").length).toBe(SLASH_COMMANDS.length);
    expect(filterSlashCommands("##").some((c) => c.key === "heading-2")).toBe(true);
    expect(filterSlashCommands("gongshi").some((c) => c.type === "math")).toBe(true);
    expect(filterSlashCommands("kpi").some((c) => c.type === "kpi")).toBe(true);
    expect(filterSlashCommands("2col").some((c) => c.key === "columns" && c.columnCount === 2)).toBe(true);
    expect(filterSlashCommands("nonexistent-xyz").length).toBe(0);
  });

  test("#332 slash commands fix heading/list/block icons, drop duplicate 2-col entry, and assign block families", () => {
    const keys = SLASH_COMMANDS.map((c) => c.key);
    expect(new Set(keys).size).toBe(keys.length);
    expect(keys).not.toContain("columns2");
    expect(SLASH_COMMANDS.filter((c) => c.type === "columns" && c.columnCount === 2)).toHaveLength(1);

    const byKey = new Map(SLASH_COMMANDS.map((c) => [c.key, c]));
    for (const hKey of ["heading-1", "heading-2", "heading-3"]) {
      expect(byKey.get(hKey)?.icon).toBe("notes");
    }
    expect(byKey.get("list-bullet")?.icon).toBe("indent");
    expect(byKey.get("list-ordered")?.icon).toBe("log");
    expect(byKey.get("motionScene")?.icon).toBe("play");
    expect(byKey.get("svgArtifact")?.icon).toBe("understand");
    expect(byKey.get("widget")?.icon).toBe("command");
    expect(byKey.get("preview")?.icon).toBe("web");
    expect(byKey.get("baseEmbed")?.icon).toBe("catalog");
    expect(byKey.get("embed")?.icon).toBe("web");

    for (const item of SLASH_COMMANDS) {
      expect(item.family).toBe(blockFamilyOf(item.type));
    }
    expect(blockFamilyOf("diagram")).toBe("render");
    expect(blockFamilyOf("motionScene")).toBe("render");
    expect(blockFamilyOf("widget")).toBe("render");
    expect(blockFamilyOf("bookmark")).toBe("link");
    expect(blockFamilyOf("embed")).toBe("link");
    expect(blockFamilyOf("issueCard")).toBe("entity");
    expect(blockFamilyOf("issueList")).toBe("entity");
    expect(blockFamilyOf("baseEmbed")).toBe("entity");
  });

  test("#332 slash menu folds low-frequency items on empty query while keeping them searchable", () => {
    const expectedFolded = ["columns3", "columns4", "svgArtifact", "motionScene", "widget", "preview"];
    const collapsed = partitionSlashCommands(SLASH_COMMANDS, { query: "", expanded: false });
    expect(collapsed.hiddenCount).toBe(expectedFolded.length);
    const visibleKeys = new Set(collapsed.visible.map((c) => c.key));
    for (const key of expectedFolded) {
      expect(visibleKeys.has(key)).toBe(false);
    }

    const expanded = partitionSlashCommands(SLASH_COMMANDS, { query: "", expanded: true });
    expect(expanded.hiddenCount).toBe(0);
    expect(expanded.visible.length).toBe(SLASH_COMMANDS.length);

    for (const [query, key] of [
      ["3col", "columns3"],
      ["4col", "columns4"],
      ["svg", "svgArtifact"],
      ["dolly", "motionScene"],
      ["widget", "widget"],
      ["preview", "preview"],
    ] as const) {
      const searched = partitionSlashCommands(filterSlashCommands(query), { query, expanded: false });
      expect(searched.hiddenCount).toBe(0);
      expect(searched.visible.some((c) => c.key === key)).toBe(true);
    }
  });

  test("matchMarkdownInputRule converts all prose prefixes accurately", () => {
    expect(matchMarkdownInputRule("# Title", "b1")?.block).toEqual({ id: "b1", type: "heading", level: 1, text: "Title" });
    expect(matchMarkdownInputRule("## Sub", "b1")?.block).toEqual({ id: "b1", type: "heading", level: 2, text: "Sub" });
    expect(matchMarkdownInputRule("### Deep", "b1")?.block).toEqual({ id: "b1", type: "heading", level: 3, text: "Deep" });
    expect(matchMarkdownInputRule("- item", "b1")?.block).toEqual({ id: "b1", type: "bulleted", text: "item" });
    expect(matchMarkdownInputRule("1. first", "b1")?.block).toEqual({ id: "b1", type: "numbered", text: "first" });
    expect(matchMarkdownInputRule("[] task", "b1")?.block).toEqual({ id: "b1", type: "todo", checked: false, text: "task" });
    expect(matchMarkdownInputRule("- [x] done", "b1")?.block).toEqual({ id: "b1", type: "todo", checked: true, text: "done" });
    expect(matchMarkdownInputRule("> quote me", "b1")?.block).toEqual({ id: "b1", type: "quote", text: "quote me" });
    expect(matchMarkdownInputRule("---", "b1")?.block).toEqual({ id: "b1", type: "divider" });
    expect(matchMarkdownInputRule("$$", "b1")?.block).toEqual({ id: "b1", type: "math", expression: "", display: true });
    expect(matchMarkdownInputRule("```rust ", "b1")?.block).toEqual({ id: "b1", type: "code", language: "rust", code: "" });
    expect(matchMarkdownInputRule("```mermaid", "b1", true)?.block).toEqual({
      id: "b1",
      type: "diagram",
      source: "flowchart LR\n  A --> B",
    });
    expect(matchMarkdownInputRule("plain text", "b1")).toBeUndefined();
  });

  test("turnBlockInto converts across text-compatible blocks while preserving text and id", () => {
    const prose: DocBlock = { id: "blk_1", type: "prose", text: "Ship note editor" };
    const asHeading = turnBlockInto(prose, "heading", { headingLevel: 2 });
    expect(asHeading).toEqual({ id: "blk_1", type: "heading", level: 2, text: "Ship note editor" });

    const asQuote = turnBlockInto(asHeading, "quote");
    expect(asQuote).toEqual({ id: "blk_1", type: "quote", text: "Ship note editor" });

    const asTodo = turnBlockInto(asQuote, "todo");
    expect(asTodo).toEqual({ id: "blk_1", type: "todo", checked: false, text: "Ship note editor" });

    const asToggle = turnBlockInto(asTodo, "toggle");
    expect(asToggle.type).toBe("toggle");
    if (asToggle.type === "toggle") {
      expect(asToggle.title).toBe("Ship note editor");
    }

    const asCode = turnBlockInto(asToggle, "code");
    expect(asCode).toEqual({ id: "blk_1", type: "code", language: "plaintext", code: "Ship note editor" });

    const asList = turnBlockInto({ id: "blk_2", type: "prose", text: "One\nTwo" }, "numbered");
    expect(asList).toEqual({ id: "blk_2", type: "numbered", text: "One Two" });
  });

  test("slash trigger, wikilink trigger, formatting, and inline link segment parsing", () => {
    const slash = detectSlashTrigger("Hello /tab");
    expect(slash).toEqual({ query: "tab", triggerIndex: 6 });
    expect(stripSlashTrigger("Hello /tab", slash!.triggerIndex)).toBe("Hello");

    const wiki = detectWikilinkTrigger("See [[arch");
    expect(wiki).toEqual({ mode: "wikilink", query: "arch", startIndex: 4 });
    const token = formatWikilinkToken("note", "n1", "Architecture");
    expect(token).toBe("[[note:n1|Architecture]]");

    expect(detectWikilinkTrigger("![[base")).toEqual({ mode: "embed", query: "base", startIndex: 0 });
    expect(detectWikilinkTrigger("Fix #42")).toEqual({ mode: "issue", query: "42", startIndex: 4 });

    const segs = parseInlineLinkSegments("Open [[note:n1|Spec]], ![[issue:i2|Bug]], and #42 at https://x.dev/#99.");
    expect(segs).toEqual([
      { kind: "text", value: "Open " },
      { kind: "note", id: "n1", label: "Spec", embed: false },
      { kind: "text", value: ", " },
      { kind: "issue", id: "i2", label: "Bug", embed: true },
      { kind: "text", value: ", and " },
      { kind: "issueNumber", number: 42 },
      { kind: "text", value: " at https://x.dev/#99." },
    ]);

    expect(parseInlineMarkdownRuns("统一 **Block Doc** 与 `bg-page` 及 ~~旧版~~")).toEqual([
      { kind: "plain", value: "统一 " },
      { kind: "bold", value: "Block Doc" },
      { kind: "plain", value: " 与 " },
      { kind: "code", value: "bg-page" },
      { kind: "plain", value: " 及 " },
      { kind: "strike", value: "旧版" },
    ]);

    const h2: DocBlock = { id: "h2", type: "heading", level: 2, text: "Sub" };
    const activeTurnInto = TURN_INTO_OPTIONS.filter((opt) => isTurnIntoActive(h2, opt)).map((o) => o.key);
    expect(activeTurnInto).toEqual(["heading-2"]);

    expect(neighborBlockId([{ id: "a", type: "prose", text: "" }, h2], "h2", "prev")).toBe("a");
  });

  test("supports mid-text triggers, split at caret, merge backward, and inline offset estimation", () => {
    // Mid-text slash & wikilink triggers preserve suffix after caret
    const midSlash = detectSlashTrigger("Before /cal after", 11);
    expect(midSlash).toEqual({ query: "cal", triggerIndex: 7 });
    expect(stripSlashTrigger("Before /cal after", midSlash!.triggerIndex, 11)).toBe("Before after");

    const midWiki = detectWikilinkTrigger("Read [[spec before shipping", 11);
    expect(midWiki).toEqual({ mode: "wikilink", query: "spec", startIndex: 5 });

    // Split prose, heading, and todo at arbitrary selection
    const initial: DocBlock[] = [
      { id: "h1", type: "heading", level: 2, text: "Section Title" },
      { id: "p1", type: "prose", text: "First halfSecond half" },
      { id: "t1", type: "todo", checked: true, text: "Buy milk" },
    ];
    const splitProse = splitBlockAtSelection(initial, "p1", 10, 10, "p2")!;
    expect(splitProse.focus).toEqual({ blockId: "p2", caret: 0 });
    expect(splitProse.blocks[1]).toEqual({ id: "p1", type: "prose", text: "First half" });
    expect(splitProse.blocks[2]).toEqual({ id: "p2", type: "prose", text: "Second half" });

    // Merge p2 backward into p1 restores exact join offset
    const mergedProse = mergeBlockBackward(splitProse.blocks, "p2")!;
    expect(mergedProse.focus).toEqual({ blockId: "p1", caret: 10 });
    expect(mergedProse.blocks[1]).toEqual({ id: "p1", type: "prose", text: "First halfSecond half" });

    // Merge heading at 0 unwraps heading to prose first
    const unwrappedHeading = mergeBlockBackward(initial, "h1")!;
    expect(unwrappedHeading.focus).toEqual({ blockId: "h1", caret: 0 });
    expect(unwrappedHeading.blocks[0]).toEqual({ id: "h1", type: "prose", text: "Section Title" });

    // Inline rich text click offset accounts for [[note:...]] pill token length
    const rich = "See [[note:note_long_uuid_1234567890|Spec]] end";
    const leftOff = estimateInlineRichTextOffset(rich, 6, 8, 500);
    const rightOff = estimateInlineRichTextOffset(rich, 260, 8, 500);
    expect(leftOff).toBeLessThan(4);
    expect(rightOff).toBeGreaterThanOrEqual(rich.indexOf(" end"));
  });

  test("table, toggle, columns, TOC, stats, and recursive tree CRUD operations", () => {
    let table = createDefaultBlock("table", { id: "t1" });
    if (table.type !== "table") throw new Error("expected table");
    table = addTableRow(table);
    expect(table.rows.length).toBe(3);
    table = removeTableRow(table, 0);
    expect(table.rows.length).toBe(2);
    table = addTableColumn(table);
    expect(table.headers.length).toBe(3);
    expect(table.rows[0]?.length).toBe(3);
    table = updateTableHeader(table, 2, "Score");
    table = updateTableCell(table, 0, 2, "99");
    table = cycleTableAlignment(table, 2);
    expect(table.headers[2]).toBe("Score");
    expect(table.rows[0]?.[2]).toBe("99");
    expect(table.alignments?.[2]).toBe("center");
    table = removeTableColumn(table, 2);
    expect(table.headers.length).toBe(2);

    let cols = createDefaultBlock("columns", { id: "c1" });
    if (cols.type !== "columns") throw new Error("expected columns");
    cols = setColumnsCount(cols, 3);
    expect(columnsOf(cols).length).toBe(3);
    cols = setColumnsCount(cols, 2);
    expect(columnsOf(cols).length).toBe(2);

    const tree: DocBlock[] = [
      { id: "h1", type: "heading", level: 1, text: "Intro" },
      {
        id: "tg1",
        type: "toggle",
        title: "Details",
        collapsed: true,
        children: [{ id: "h2", type: "heading", level: 2, text: "Nested Heading" }],
      },
      { id: "pb1", type: "pageBreak", title: "Slide Two" },
      { id: "h3", type: "heading", level: 3, text: "Deep Heading" },
    ];

    expect(extractTocEntries(tree, 2)).toEqual([
      { blockId: "h1", level: 1, text: "Intro" },
      { blockId: "h2", level: 2, text: "Nested Heading" },
    ]);
    expect(extractTocEntries(tree, 3).length).toBe(3);

    const stats = computeDocStats(tree);
    expect(stats.blockCount).toBe(5);
    expect(stats.slideCount).toBe(2);
    expect(stats.wordCount).toBeGreaterThanOrEqual(6);
    expect(computeSlideIndices(tree).get("pb1")).toBe(2);

    const inserted = insertBlockAfter(tree, "h2", { id: "p_after", type: "prose", text: "After nested" });
    expect(inserted[1]?.children?.map((c) => c.id)).toEqual(["h2", "p_after"]);

    const moved = moveBlockById(tree, "h1", "down");
    expect(moved[0]?.id).toBe("tg1");
    expect(moved[1]?.id).toBe("h1");

    const duped = duplicateBlockById(tree, "h1");
    expect(duped.length).toBe(5);
    expect(duped[1]?.id).not.toBe("h1");

    const deleted = deleteBlockById(tree, "h2");
    expect(deleted[1]?.children?.length).toBe(0);

    const chart = createDefaultBlock("chart", { id: "ch1" });
    if (chart.type !== "chart") throw new Error("expected chart");
    const parsedChart = JSON.parse(buildChartSpecJson(chart, 500)) as { type: string; width: number; categories: string[] };
    expect(parsedChart.type).toBe("bar");
    expect(parsedChart.width).toBe(500);
    expect(parsedChart.categories).toEqual(["Mon", "Tue", "Wed"]);
  });
});

describe("BlockDocView UI: 24 blocks, slash menu, wikilink, markdown rules, gutter, backlinks, debounced save", () => {
  test("renders all 24 blocks, header stats, presenter button, inline links, TOC, and backlinks", async () => {
    setLocale("en");
    const app = await open("./doc.story.tsx", {
      width: 1100,
      height: 860,
      colorScheme: "light",
      platform: "macos",
    });

    expect(app.count("id:note-block-doc-view")).toBe(1);
    expect(app.count("id:doc-cover-strip")).toBe(1);
    expect(app.count("id:doc-presenter-btn")).toBe(1);
    expect(app.count("id:doc-toc-b_toc")).toBe(1);
    expect(app.count("id:doc-heading-b_h1")).toBe(1);
    expect(app.count("id:doc-prose-rich-b_prose")).toBe(1);
    expect(app.count("id:doc-list-item-b_list")).toBe(1);
    expect(app.count("id:doc-children-b_list")).toBe(1);
    expect(app.count("id:doc-list-item-b_list_nested")).toBe(1);
    expect(app.count("id:doc-todo-b_todo")).toBe(1);
    expect(app.count("id:doc-quote-b_quote")).toBe(1);
    expect(app.count("id:doc-divider-b_div")).toBe(1);
    expect(app.count("id:doc-toggle-b_toggle")).toBe(1);
    expect(app.count("id:doc-callout-b_callout")).toBe(1);
    expect(app.count("id:doc-code-b_code")).toBe(1);
    expect(app.count("id:doc-table-b_table")).toBe(1);
    expect(app.count("id:doc-bookmark-b_bookmark")).toBe(1);
    expect(app.count("id:doc-math-b_math")).toBe(1);
    expect(app.count("id:doc-columns-b_cols")).toBe(1);
    expect(app.count("id:doc-page-break-b_pb")).toBe(1);
    expect(app.count("id:doc-kpi-b_kpi")).toBe(1);
    expect(app.count("id:doc-chart-b_chart")).toBe(1);
    expect(app.count("id:doc-diagram-b_diagram")).toBe(1);
    expect(app.count("id:doc-compare-b_compare")).toBe(1);
    expect(app.count("id:doc-media-b_media")).toBe(1);
    expect(app.count("id:doc-preview-b_preview")).toBe(1);
    expect(app.count("id:doc-base-embed-b_base")).toBe(1);
    expect(app.count("id:doc-issue-card-b_issue_card")).toBe(1);
    expect(app.count("id:doc-issue-list-b_issue_list")).toBe(1);

    // Beside the outline rail the in-doc TOC starts folded; opening it shows its entries.
    if (app.count("id:doc-outline-rail") > 0) {
      expect(app.count("id:doc-toc-entry-b_h1")).toBe(0);
      await app.press("id:doc-toc-fold-b_toc");
    }
    // TOC respects maxLevel=2 (shows Overview, hides H3 Deep Subsection until switched to H3).
    expect(app.count("id:doc-toc-entry-b_h1")).toBe(1);
    expect(app.count("id:doc-toc-entry-b_h3")).toBe(0);
    await app.press("id:doc-toc-level-3-b_toc");
    await app.waitFor("id:doc-toc-entry-b_h3");

    // Presenter button triggers onOpenPresenter.
    await app.press("id:doc-presenter-btn");
    await app.waitFor("text:openPresenter");

    await app.press("text:Design Guild Notes");
    await app.waitFor("text:openNote:note-ref-2");
    await app.press("text:#42 Ship 24-block Doc editor");
    await app.waitFor("text:openIssue:issue-101");

    // Clicking BaseEmbed and IssueCard triggers navigation callbacks.
    await app.press("id:doc-base-embed-open-b_base");
    await app.waitFor("text:openNote:note-base-1");
    await app.press("id:doc-issue-card-open-issue-101");
    await app.waitFor("text:openIssue:issue-101");

    // Backlinks & Outgoing Links panel triggers navigation callbacks.
    expect(app.count("id:doc-links-panel")).toBe(1);
    await app.press("id:doc-link-backlink-l_back_1");
    await app.waitFor("text:openNote:note-ref-2");
    await app.press("id:doc-link-outgoing-l_out_1");
    await app.waitFor("text:openIssue:issue-101");
  });

  test("supports Markdown input rules, Slash menu keyboard/click, Wikilink menu, Table/Toggle/Math ops, Gutter Turn Into, and debounced save", async () => {
    setLocale("en");
    const app = await open("./doc.story.tsx", {
      width: 1100,
      height: 860,
      colorScheme: "light",
      platform: "macos",
    });

    // Initially zero saves.
    expect(app.texts()).toContain("saves:0");

    // 1. Markdown rule: typing "# " into empty prose block b_prose_edit converts it to a heading!
    await app.press("id:doc-block-input-b_prose_edit");
    await app.type("id:doc-block-input-b_prose_edit", "# ");
    await app.waitFor("id:doc-heading-b_prose_edit");
    await app.type("id:doc-block-input-b_prose_edit", "Instant Heading");
    await app.waitFor("text:saves:1");

    // 2. Toggle collapse / expand and add child block.
    expect(app.count("id:doc-toggle-body-b_toggle")).toBe(1);
    await app.press("id:doc-toggle-btn-b_toggle");
    await app.waitFor("id:doc-toggle-body-b_toggle", { state: "gone" });
    await app.press("id:doc-toggle-btn-b_toggle");
    await app.waitFor("id:doc-toggle-body-b_toggle");

    // 3. Table add row / add col via block gutter menu (no permanent right/bottom clutter icons).
    expect(app.count("id:doc-table-add-row-b_table")).toBe(0);
    expect(app.count("id:doc-table-add-col-b_table")).toBe(0);
    await app.press("id:doc-gutter-menu-b_table");
    await app.waitFor("id:doc-table-add-row-b_table");
    await app.press("id:doc-table-add-row-b_table");
    await app.waitFor("id:doc-table-b_table >> id:vv-doc-table-cell-1-0");
    await app.press("id:doc-gutter-menu-b_table");
    await app.waitFor("id:doc-table-add-col-b_table");
    await app.press("id:doc-table-add-col-b_table");
    await app.waitFor("id:doc-table-b_table >> id:vv-doc-table-header-2");

    // 4. Math edit/render toggle.
    await app.press("id:doc-math-edit-b_math");
    await app.waitFor("id:doc-math-input-b_math");
    await app.press("id:doc-math-edit-b_math");
    await app.waitFor("id:doc-math-preview-b_math");

    // 5. Gutter menu (single more trigger, grouped items): Turn Into + Convert to Issue.
    expect(app.count("id:doc-gutter-add-b_prose_edit")).toBe(0);
    await app.press("id:doc-gutter-menu-b_prose_edit");
    await app.waitFor("id:doc-menu-insert-after-b_prose_edit");
    await app.waitFor("id:doc-turn-into-quote-b_prose_edit");
    await app.press("id:doc-turn-into-quote-b_prose_edit");
    await app.waitFor("id:doc-quote-b_prose_edit");

    await app.press("id:doc-gutter-menu-b_prose_edit");
    await app.waitFor("id:doc-menu-issue-b_prose_edit");
    await app.press("id:doc-menu-issue-b_prose_edit");
    await app.waitFor("text:createIssue:b_prose_edit:Instant Heading");

    // 6. Slash Menu with '/', fuzzy filter, Enter keyboard selection, and conversion.
    await app.press("id:doc-block-input-b_prose_slash");
    await app.type("id:doc-block-input-b_prose_slash", "/call");
    await app.waitFor("id:doc-slash-menu-b_prose_slash");
    await app.waitFor("id:doc-slash-item-callout");
    await app.keyboard.press("enter");
    await app.waitFor("id:doc-callout-b_prose_slash");

    // 7. Wikilink Menu with '[[', filter, and insert note link pill.
    await app.press("id:doc-block-input-b_prose_wiki");
    await app.type("id:doc-block-input-b_prose_wiki", "Check [[Guild");
    await app.waitFor("id:doc-wikilink-menu-b_prose_wiki");
    await app.waitFor("id:doc-wikilink-item-note:note-ref-2");
    await app.press("id:doc-wikilink-item-note:note-ref-2");
    await app.waitFor("id:doc-wikilink-menu-b_prose_wiki", { state: "gone" });

    // 8. Title rename + Append block + debounced save.
    await app.type("id:doc-title-input", " v2");
    await app.keyboard.press("enter");
    await app.waitFor("text:renamed:Architecture Spec v2");

    await app.press("id:doc-append-block-btn");
    await app.waitFor("text:savedBlocks:32");
  });

  test("resolveNoteMediaSrcSync, /review-table template schema, BaseEmbed media columns, and VisualReviewLightbox", async () => {
    setLocale("zh");
    expect(extractAttachmentIdFromSrc("/api/v1/attachment/att-99")).toBe("att-99");
    expect(extractAttachmentIdFromSrc("https://127.0.0.1:8790/api/v1/attachment/att-99?token=x")).toBe("att-99");
    expect(normalizeNoteAssetPath("./asset/before.png")).toBe("asset/before.png");
    expect(normalizeNoteAssetPath("/api/v1/attachment/att-99")).toBeUndefined();
    expect(resolveNoteMediaSrcSync("/api/v1/attachment/att-99", { attachmentPath: "/tmp/att-99.png" })).toBe("file:///tmp/att-99.png");
    expect(
      resolveNoteMediaSrcSync("asset/shot.png", {
        noteFile: { path: "asset/shot.png", mime: "image/png", encoding: "base64", content: "AQID" },
      }),
    ).toBe("data:image/png;base64,AQID");
    expect(
      resolveNoteMediaSrcSync("asset/icon.svg", {
        noteFile: { path: "asset/icon.svg", mime: "image/svg+xml", encoding: "utf8", content: "<svg></svg>" },
      }),
    ).toContain("data:image/svg+xml;charset=utf-8,");

    // Slash command and review base schema
    expect(filterSlashCommands("review-table").some((c) => c.key === "reviewTable")).toBe(true);
    expect(filterSlashCommands("走查").some((c) => c.key === "reviewTable")).toBe(true);

    // Embedded Base with media columns renders thumbnails and opens VisualReviewLightbox on thumbnail press
    const docId = toNoteId("note-doc-review");
    const baseId = toNoteId("note-base-review");
    const reviewDocNote: Note = {
      id: docId,
      title: "Review Doc",
      noteType: "doc",
      sortOrder: 0,
      by: LOCAL_USER_PARTICIPANT,
      byName: "You",
      version: 1,
      seq: 1,
      versions: [],
      at: SCENARIO_NOW - 60_000,
      updated: SCENARIO_NOW - 30_000,
    };
    const reviewBaseNote: Note = {
      id: baseId,
      title: "Visual Review Table",
      noteType: "base",
      sortOrder: 1,
      by: LOCAL_USER_PARTICIPANT,
      byName: "You",
      version: 1,
      seq: 1,
      versions: [],
      at: SCENARIO_NOW - 60_000,
      updated: SCENARIO_NOW - 30_000,
    };
    const snapshot: BaseViewSnapshot = {
      noteId: baseId,
      sheets: [{ id: "sheet_review", name: "UI Review", rowCount: 1 }],
      activeSheetId: "sheet_review",
      activeViewId: "v_table",
      activeViewKind: "table",
      activeView: { id: "v_table", name: "UI Review", kind: "table" },
      views: [{ id: "v_table", name: "UI Review", kind: "table" }],
      columns: [
        { id: "c_issue", name: "问题描述", kind: "text" },
        { id: "c_solution", name: "建议解法", kind: "text" },
        { id: "c_before", name: "现状 Before 图", kind: "media" },
        { id: "c_after", name: "改后 After 验收图", kind: "media" },
      ],
      primaryColumnId: "c_issue",
      rows: [
        {
          id: "r1",
          noteId: docId,
          createdAt: SCENARIO_NOW - 50_000,
          updatedAt: SCENARIO_NOW - 20_000,
          cells: {
            c_issue: { _tag: "text", value: "Peek ghosting" },
            c_solution: { _tag: "text", value: "Skip exit fade on expand" },
            c_before: {
              _tag: "text",
              value: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
            },
            c_after: {
              _tag: "text",
              value: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
            },
          },
        },
      ],
      groups: [],
      summaries: [],
      totalRows: 1,
    };
    const fake = fakeHost(scenarios.typical, { route: `/notes/${docId}`, locale: "zh" });
    for (const [op, answer] of Object.entries(noteResponses)) {
      fake.respond(op, answer);
    }
    fake.respond("note.list", () => [reviewDocNote, reviewBaseNote]);
    fake.respond("note.get", (payload: unknown) => {
      const id = (payload as { id?: string } | undefined)?.id;
      return id === baseId ? reviewBaseNote : reviewDocNote;
    });
    fake.respond("note.doc.view", () => ({
      noteId: docId,
      title: reviewDocNote.title,
      blocks: [
        { id: "b1", type: "heading", level: 1, text: reviewDocNote.title },
        { id: "b_base", type: "baseEmbed", noteId: baseId },
      ],
      slideCount: 1,
      wordCount: 3,
      extractedLinks: [],
    }));
    fake.respond("note.file.list", () => ({ noteId: docId, seq: 1, files: [] }));
    fake.respond("note.link.list", () => ({ outgoing: [], backlinks: [] }));
    fake.respond("entity.link.list", () => ({ outgoing: [], backlinks: [] }));
    fake.respond("note.base.view", () => snapshot);

    const app = await open("../../../app/main.tsx", {
      width: 1280,
      height: 920,
      colorScheme: "light",
      platform: "macos",
      clock: { time: SCENARIO_NOW },
      host: fake.options,
    });
    await fake.pumpUntil(app, () => app.count("id:doc-base-embed-media-r1-c_before") === 1);
    await app.press("id:doc-base-embed-media-r1-c_before");
    await fake.pumpUntil(app, () => app.count("id:visual-review-lightbox") === 1);
    expect(app.count("id:visual-review-side-by-side")).toBe(1);
    await app.press("id:visual-review-mode-slider");
    await fake.pumpUntil(app, () => app.count("id:visual-review-slider") === 1);
    await app.press("id:visual-review-close");
    await fake.pumpUntil(app, () => app.count("id:visual-review-lightbox") === 0);
  });

  test("zero-occlusion format bar placement, cross-block ops, multi-column drop/ratios & isolated undo stack", () => {
    // 1. Format bar collision avoidance flips below when previous block gap is tight or on line 1.
    expect(computeFormatBarPlacement({ caretLocalY: 2, gapFromPrevBlockBottom: 8 })).toBe("bottom");
    expect(computeFormatBarPlacement({ caretLocalY: 48, gapFromPrevBlockBottom: 8 })).toBe("top");

    // 2. Cross-block selection, Markdown paste auto-splitting & batch ops.
    const doc: DocBlock[] = [
      { id: "b1", type: "prose", text: "First" },
      { id: "b2", type: "prose", text: "Second" },
      { id: "b3", type: "prose", text: "Third" },
    ];
    const sel = selectContiguousBlockIds(doc, "b1", "b2");
    expect([...sel]).toEqual(["b1", "b2"]);
    expect(moveSelectedBlocks(doc, sel, "down").map((b) => b.id)).toEqual(["b3", "b1", "b2"]);
    expect(duplicateSelectedBlocks(doc, sel).length).toBe(5);
    expect(deleteSelectedBlocks(doc, sel).map((b) => b.id)).toEqual(["b3"]);
    expect(
      turnSelectedBlocksInto(doc, sel, "todo")
        .slice(0, 2)
        .every((b) => b.type === "todo"),
    ).toBe(true);

    const pasted = "## Heading\n\n- Item A\n- Item B\n\n```ts\nconst x = 1;\n```";
    expect(shouldAutoSplitPasteMarkdown(pasted)).toBe(true);
    const restore = setCoreBridgeForTest({
      markdownToBlocks: () => [
        { id: "b1", type: "heading", level: 2, text: "Heading" },
        { id: "b2", type: "bulleted", text: "Item A" },
        { id: "b2b", type: "bulleted", text: "Item B" },
        { id: "b3", type: "code", language: "ts", code: "const x = 1;" },
      ],
    });
    const parsed = parseMarkdownToBlocks(pasted);
    restore();
    expect(parsed.map((b) => b.type)).toEqual(["heading", "bulleted", "bulleted", "code"]);
    expect(parsed.some((b) => doc.some((d) => d.id === b.id))).toBe(false);
    const afterPaste = replaceBlockWithManyById(doc, "b2", parsed, { beforeText: "Pre", afterText: "Post" });
    expect(afterPaste.blocks.length).toBe(8);

    // 3. Multi-column layout engine (2-4 cols, ratio presets, drag to side zone, prevent nested Columns, unstack).
    const twoCols = moveBlockToDropTarget(doc, "b2", { kind: "column-right", targetBlockId: "b1" });
    const colsBlock = twoCols.find((b) => b.type === "columns");
    expect(colsBlock?.type).toBe("columns");
    if (colsBlock?.type === "columns") {
      expect(columnsOf(colsBlock).length).toBe(2);
      const threeCols = setColumnsCount(colsBlock, 3);
      const fourCols = setColumnsCount(threeCols, 4);
      expect(columnsOf(fourCols).length).toBe(4);
      const preset = setColumnsRatioPreset(colsBlock, [1, 2]);
      expect(columnRatios(preset)).toEqual([1, 2]);
      const resized = updateColumnWidthRatios(colsBlock, [1.4, 0.6]);
      expect(columnRatios(resized)[0]).toBe(1.4);
      const reset = resetColumnsRatio(resized);
      expect(columnsOf(reset).map((c) => (c.type === "column" ? c.widthRatio : undefined))).toEqual([undefined, undefined]);

      // Refuses dragging Columns inside another Columns.
      const docWithNestedAttempt: DocBlock[] = [
        colsBlock,
        {
          id: "c_other",
          type: "columns",
          children: [
            { id: "c_other_1", type: "column" },
            { id: "c_other_2", type: "column" },
          ],
        },
      ];
      const firstColumnId = columnsOf(colsBlock)[0]?.id ?? "";
      const refused = moveBlockToDropTarget(docWithNestedAttempt, "c_other", { kind: "into-column", columnId: firstColumnId });
      expect(refused.filter((b) => b.type === "columns").length).toBe(2);

      // Unstack flattens column children back to top-level.
      const unstacked = unstackColumnsById(twoCols, colsBlock.id);
      expect(unstacked.some((b) => b.type === "columns")).toBe(false);
      expect(unstacked.map((b) => b.id)).toEqual(["b1", "b2", "b3"]);
    }

    // 4. LocalDocUndoStack isolates local undo/redo from concurrent remote block additions.
    const stack = new LocalDocUndoStack();
    const afterLocalEdit = doc.map((b) => (b.id === "b1" && b.type === "prose" ? { ...b, text: "First edited" } : b));
    expect(computeDocMutationOps(doc, afterLocalEdit).length).toBe(1);
    stack.record(doc, afterLocalEdit);
    const withRemoteBlock: DocBlock[] = [...afterLocalEdit, { id: "b_remote", type: "prose", text: "From agent" }];
    const undone = stack.undo(withRemoteBlock);
    expect(undone).toBeDefined();
    expect(undone?.blocks.find((b) => b.id === "b1")).toEqual({ id: "b1", type: "prose", text: "First" });
    expect(undone?.blocks.find((b) => b.id === "b_remote")).toEqual({ id: "b_remote", type: "prose", text: "From agent" });
    const redone = stack.redo(undone!.blocks);
    expect(redone?.blocks.find((b) => b.id === "b1")).toEqual({ id: "b1", type: "prose", text: "First edited" });
  });

  test("UI: table menu omits duplicate '+ +' prefix, 2-4 column controls & batch multi-select bar", async () => {
    setLocale("en");
    const app = await open("./doc.story.tsx", {
      width: 1100,
      height: 860,
      colorScheme: "light",
      platform: "macos",
    });

    // Check table gutter menu labels have no '+ +' duplication.
    await app.press("id:doc-gutter-menu-b_table");
    await app.waitFor("id:doc-table-add-row-b_table");
    await app.waitFor("id:doc-table-add-col-b_table");
    const texts = app.texts();
    expect(texts.some((txt) => txt.includes("+ +"))).toBe(false);

    // Multi-column preset, equalize, and 3/4-column controls on b_cols.
    expect(app.count("id:doc-column-pane-b_cols-0")).toBe(1);
    expect(app.count("id:doc-column-pane-b_cols-1")).toBe(1);
    await app.press("id:doc-columns-preset-1-2-b_cols");
    await app.press("id:doc-columns-equalize-b_cols");
    await app.press("id:doc-gutter-menu-b_cols");
    await app.waitFor("id:doc-columns-3-b_cols");
    await app.press("id:doc-columns-3-b_cols");
    await app.waitFor("id:doc-column-pane-b_cols-2");

    // Batch bar appears when a block is selected via Shift+press on its drag handle.
    await app.keyboard.down("shift");
    await app.press("id:doc-drag-handle-b_h1");
    await app.keyboard.up("shift");
    await app.waitFor("id:doc-batch-bar");
    expect(app.count("id:doc-batch-copy-md")).toBe(1);
    await app.press("id:doc-batch-clear");
    await app.waitFor("id:doc-batch-bar", { state: "gone" });
  });

  test("table full-width distribution, column/row resize persistence, and backtick/Markdown pipe parsing", () => {
    expect(computeTableColumnWidths(3, undefined, 720)).toEqual([240, 240, 240]);
    const uneven = computeTableColumnWidths(3, undefined, 700);
    expect(uneven).toEqual([234, 233, 233]);
    expect(uneven.reduce((a, b) => a + b, 0)).toBe(700);

    expect(computeTableColumnWidths(2, [240, 120], 720)).toEqual([480, 240]);

    expect(computeTableColumnWidths(3, [400, 400, 300], 720)).toEqual([400, 400, 300]);

    expect(computeTableDraggedColumnWidths([240, 240, 240], 0, -60, 720)).toEqual([180, 300, 240]);
    expect(computeTableDraggedColumnWidths([240, 240, 240], 0, 200, 720)).toEqual([440, 96, 240]);

    let tbl: Extract<DocBlock, { type: "table" }> = {
      id: "t_heights",
      type: "table",
      headers: ["A", "B"],
      rows: [
        ["r0", "0"],
        ["r1", "1"],
      ],
      rowHeights: [36, 52, 64],
    };
    tbl = addTableRow(tbl);
    expect(tbl.rowHeights).toEqual([36, 52, 64, DEFAULT_TABLE_ROW_HEIGHT]);
    tbl = insertTableRowAt(tbl, 1);
    expect(tbl.rowHeights).toEqual([36, 52, DEFAULT_TABLE_ROW_HEIGHT, 64, DEFAULT_TABLE_ROW_HEIGHT]);
    tbl = moveTableRow(tbl, 0, 2);
    expect(tbl.rowHeights).toEqual([36, DEFAULT_TABLE_ROW_HEIGHT, 64, 52, DEFAULT_TABLE_ROW_HEIGHT]);
    tbl = removeTableRow(tbl, 1);
    expect(tbl.rowHeights).toEqual([36, DEFAULT_TABLE_ROW_HEIGHT, 52, DEFAULT_TABLE_ROW_HEIGHT]);
  });

  test("UI: TableBlockView fills container width, persists column/row drag resize, adds via hover edge, and renders backtick + Markdown cells", async () => {
    setLocale("zh");
    const docId = toNoteId("note-table-ux");
    const tableNote: Note = {
      id: docId,
      title: "Table UX Spec",
      noteType: "doc",
      sortOrder: 0,
      by: LOCAL_USER_PARTICIPANT,
      byName: "You",
      version: 1,
      seq: 1,
      versions: [],
      at: SCENARIO_NOW - 60_000,
      updated: SCENARIO_NOW - 30_000,
    };
    const initialBlocks: DocBlock[] = [
      {
        id: "b_md_table",
        type: "table",
        headers: ["可简单验收的步骤", "`核心校验项`", "**极简验收方式**"],
        rows: [
          ["**1. 意图与文档步**", "Plain check", "**人类 10 秒扫 Diff**"],
          ["**2. 存活与连通步**", "`cargo xtask check`", "**机器 1 条命令退出码 `0`**：`build` / [文档](https://vibevalley.dev) *italic* ~~drop~~"],
        ],
        alignments: ["left", "left", "left"],
      },
    ];
    let lastReplacedBlocks: DocBlock[] | undefined;

    const fake = fakeHost(scenarios.typical, { route: `/notes/${docId}`, locale: "zh" });
    for (const [op, answer] of Object.entries(noteResponses)) {
      fake.respond(op, answer);
    }
    fake.respond("note.list", () => [tableNote]);
    fake.respond("note.get", () => tableNote);
    fake.respond("note.doc.view", () => ({
      noteId: docId,
      title: tableNote.title,
      blocks: initialBlocks,
      slideCount: 1,
      wordCount: 20,
      extractedLinks: [],
    }));
    fake.respond("note.file.list", () => ({ noteId: docId, seq: 1, files: [] }));
    fake.respond("note.link.list", () => ({ outgoing: [], backlinks: [] }));
    fake.respond("entity.link.list", () => ({ outgoing: [], backlinks: [] }));
    fake.respond("note.doc.applyOps", () => ({ bizCode: 100005, message: "fallback to note.file.write" }));
    fake.respond("note.file.write", (payload: unknown) => {
      const p = payload as { files?: readonly { path?: string; content?: string }[] } | undefined;
      const docFile = p?.files?.find((f) => f.path === "structure/doc.json");
      if (docFile?.content) {
        const parsedDoc = JSON.parse(docFile.content) as { blocks?: DocBlock[] };
        if (Array.isArray(parsedDoc.blocks)) {
          lastReplacedBlocks = parsedDoc.blocks;
        }
      }
      return { id: docId, seq: 2, files: [] };
    });

    const app = await open("../../../app/main.tsx", {
      width: 1200,
      height: 860,
      colorScheme: "light",
      platform: "macos",
      clock: { time: SCENARIO_NOW },
      host: fake.options,
    });

    await fake.pumpUntil(app, () => app.count("id:doc-table-b_md_table") === 1);

    expect(app.texts().some((txt) => txt.includes("+ +"))).toBe(false);
    expect(app.count("id:doc-table-add-row-b_md_table")).toBe(0);
    expect(app.count("id:doc-table-add-col-b_md_table")).toBe(0);

    const blockLayout = app.layout("id:doc-block-b_md_table");
    const tableLayout = app.layout("id:doc-table-b_md_table");
    expect(blockLayout).not.toBeNull();
    expect(tableLayout).not.toBeNull();
    expect(tableLayout!.width / blockLayout!.width).toBeGreaterThanOrEqual(0.9);

    // Clicking a cell on native VvDocTable enters inline editing mode for resize, hover-edge add, and cell editing.
    await app.press("id:doc-table-b_md_table >> id:vv-doc-table-cell-1-2");
    await app.waitFor("id:doc-table-cell-input-b_md_table-1-2");

    const backtickCellLayout = app.layout("id:doc-table-cell-input-b_md_table-1-2");
    expect(backtickCellLayout).not.toBeNull();
    expect(backtickCellLayout!.height).toBeGreaterThan(0);

    const initialRowLayout = app.layout("id:doc-table-cell-b_md_table-1-0");
    await app.drag("id:doc-table-resize-b_md_table-0", { x: 48, y: 0 });
    await app.drag("id:doc-table-row-resize-b_md_table-2", { x: 0, y: 40 });

    await app.hover("id:doc-table-b_md_table");
    await app.press("id:doc-table-add-row-edge-b_md_table");
    await app.waitFor("id:doc-table-cell-b_md_table-2-0");
    await app.hover("id:doc-table-b_md_table");
    await app.press("id:doc-table-add-col-edge-b_md_table");
    await app.waitFor("id:doc-table-header-b_md_table-3");

    await app.press("id:doc-table-cell-input-b_md_table-2-0");
    await app.type("id:doc-table-cell-input-b_md_table-2-0", "Added `inline` **cell**");

    await app.clock?.runFor(700);
    await fake.pumpUntil(app, () => lastReplacedBlocks !== undefined);
    const savedTable = lastReplacedBlocks?.find((b) => b.type === "table");
    expect(savedTable?.type).toBe("table");
    if (savedTable?.type === "table") {
      expect(savedTable.headers).toHaveLength(4);
      expect(savedTable.rows).toHaveLength(3);
      expect(savedTable.columnWidths).toHaveLength(4);
      expect((savedTable.columnWidths?.[0] ?? 0) > (savedTable.columnWidths?.[1] ?? 0)).toBe(true);
      expect(savedTable.rowHeights).toHaveLength(4);
      expect(savedTable.rowHeights?.[2] ?? 0).toBeGreaterThan(initialRowLayout?.height ?? 30);
      expect(savedTable.rows[1]?.[2]).toContain("`0`");
      expect(savedTable.rows[2]?.[0]).toContain("`inline`");
    }
  });
});

describe("BlockDocView UI: undo inside a focused text field", () => {
  test("regression: mod+z after typing '/' reverts only the slash, and a second mod+z never re-applies it", async () => {
    setLocale("en");
    const app = await open("./doc.story.tsx", {
      width: 1100,
      height: 860,
      colorScheme: "light",
      platform: "macos",
      clock: { time: SCENARIO_NOW },
    });
    const field = "id:doc-block-input-b_prose_slash";
    // `app.value` keeps the last typed input; the rendered texts follow the doc after an undo.
    const shows = (text: string) => app.texts().includes(text);

    await app.press(field);
    await app.type(field, "ab ");
    await app.clock?.runFor(1000);
    await app.keyboard.press("/");
    await app.waitFor("id:doc-slash-menu-b_prose_slash");
    expect(app.value(field)).toBe("ab /");

    await app.keyboard.press("mod+z");
    await app.waitFor("id:doc-slash-menu-b_prose_slash", { state: "gone" });
    await app.waitUntil(() => shows("ab ") && !shows("ab /"));

    await app.keyboard.press("mod+z");
    await app.waitUntil(() => !shows("ab ") && !shows("ab /"));

    await app.keyboard.press("mod+z");
    await app.wait(50);
    expect(shows("ab ") || shows("ab /")).toBe(false);

    await app.keyboard.press("mod+shift+z");
    await app.waitUntil(() => shows("ab "));
  });

  test("regression: mod+z groups quick typing in one block into one step", async () => {
    setLocale("en");
    const app = await open("./doc.story.tsx", {
      width: 1100,
      height: 860,
      colorScheme: "light",
      platform: "macos",
    });
    const field = "id:doc-block-input-b_prose_edit";

    await app.press(field);
    await app.type(field, "dr");
    await app.type(field, "aft");
    expect(app.value(field)).toBe("draft");

    await app.keyboard.press("mod+z");
    await app.waitUntil(() => !app.texts().includes("draft"));
  });
});

describe("BlockDocView UI: format bar turn into", () => {
  test("format bar converts the selected text's block and keeps its text", async () => {
    setLocale("en");
    const app = await open("./doc.story.tsx", {
      width: 1100,
      height: 860,
      colorScheme: "light",
      platform: "macos",
    });

    await app.press("id:doc-block-input-b_prose_edit");
    await app.type("id:doc-block-input-b_prose_edit", "Shipping notes");
    await app.keyboard.press("shift+home");
    await app.waitFor("id:doc-format-bar-b_prose_edit");
    expect(app.count("id:doc-fmt-bold-b_prose_edit")).toBe(1);

    await app.press("id:doc-fmt-turn-into-b_prose_edit");
    await app.waitFor("id:doc-fmt-turn-into-menu-b_prose_edit");
    expect(app.count("id:doc-fmt-turn-into-code-b_prose_edit")).toBe(0);
    await app.press("id:doc-fmt-turn-into-heading-2-b_prose_edit");
    await app.waitFor("id:doc-heading-b_prose_edit");
    expect(app.texts()).toContain("Shipping notes");
  });
});

describe("BlockDocView UI: text blocks read until they are edited", () => {
  const EDITORS = "id:doc-rich-editor";
  const openDoc = async () => {
    setLocale("en");
    return open("./doc.story.tsx", { width: 1100, height: 860, colorScheme: "light", platform: "macos" });
  };

  test("read segments carry the editor's marks and references, and a press maps to the editor's caret offset", () => {
    const segments = richInlineReadSegments("See **bold** [[note:n1|Guide]] `x`\nnext", (attrs) => `<${attrs.label ?? ""}>`);
    expect(segments.map((s) => s.text)).toEqual(["See ", "bold", " ", "<Guide>", " ", "x", "\n", "next"]);
    expect(segments[1]?.class).toBe("font-bold");
    expect(segments[3]?.ref?.id).toBe("n1");
    expect(segments[5]?.class).toContain("font-mono");
    expect(richInlineReadSegments("plain text", () => "")).toEqual([{ text: "plain text", class: "" }]);

    const line = (text: string, y: number) => ({
      text,
      bounds: { origin: { x: 0, y }, size: { width: 400, height: 24 } },
      ascender: 18,
      descender: 6,
      capHeight: 10,
      xHeight: 7,
    });
    // The layout marks a reference span with U+FFFC on both sides.
    const lines = [line("See bold \uFFFC<Guide>\uFFFC x", 0), line("next", 24)];
    expect(caretOffsetAtPoint(segments, [], { x: 10, y: 10 })).toBeUndefined();
    expect(caretOffsetAtPoint(segments, lines, { x: 0, y: 10 })).toBe(0);
    // "See" is 3.25 x-heights wide: a press past its last letter lands after it.
    expect(caretOffsetAtPoint(segments, lines, { x: 23, y: 10 })).toBe(3);
    expect(caretOffsetAtPoint(segments, lines, { x: 390, y: 10 })).toBe(12);
    expect(caretOffsetAtPoint(segments, lines, { x: 0, y: 30 })).toBe(13);
    expect(caretOffsetAtPoint(segments, lines, { x: 390, y: 300 })).toBe(17);
  });

  test("a freshly opened doc mounts no editor; a press mounts the block's editor at the same place and typing works", async () => {
    const app = await openDoc();
    expect(app.count(EDITORS)).toBeLessThanOrEqual(2);
    expect(app.count(EDITORS)).toBe(0);

    const fields = [
      "id:doc-block-input-b_h1",
      "id:doc-block-input-b_prose",
      "id:doc-block-input-b_todo",
      "id:doc-block-input-b_list",
      "id:doc-quote-text-b_quote",
      "id:doc-toggle-title-b_toggle",
    ];
    for (const field of fields) {
      expect(app.value(field)).toBeNull();
      const read = app.layout(field);
      await app.press(field);
      await app.waitUntil(() => app.value(field) !== null);
      expect(app.layout(field)).toEqual(read);
      expect(app.count(EDITORS)).toBeLessThanOrEqual(2);
    }

    const prose = "id:doc-block-input-b_prose_edit";
    await app.press(prose);
    await app.type(prose, "typed in place");
    expect(app.texts()).toContain("typed in place");

    await app.type("id:doc-title-input", "!");
    await app.waitUntil(() => app.count(EDITORS) === 0);
    expect(app.texts()).toContain("typed in place");

    await app.keyboard.press("enter");
    await app.waitFor("text:renamed:Architecture Spec!");
  });

  test("arrow keys walk across read blocks, mounting only the editor they land on", async () => {
    const app = await openDoc();
    const h3 = "id:doc-block-input-b_h3";
    const prose = "id:doc-block-input-b_prose";
    const next = "id:doc-block-input-b_prose_edit";

    await app.press(h3);
    await app.waitUntil(() => app.value(h3) !== null);
    await app.keyboard.press("down");
    await app.waitUntil(() => app.value(prose) !== null);
    await app.keyboard.press("down");
    await app.waitUntil(() => app.value(next) !== null);
    await app.keyboard.press("w");
    await app.waitUntil(() => app.texts().includes("w"));

    await app.keyboard.press("up");
    await app.waitUntil(() => app.value(prose) !== null && app.value(h3) === null);
    await app.waitUntil(() => app.count(EDITORS) === 1);
  });

  test("read and edit draw the same typography: text, placeholder, heading, quote and reference chip", async () => {
    const app = await openDoc();
    const spans: readonly (readonly [field: string, text: string])[] = [
      ["id:doc-block-input-b_h1", "Overview"],
      ["id:doc-block-input-b_prose", "See"],
      ["id:doc-block-input-b_prose", "Design Guild Notes"],
      ["id:doc-block-input-b_prose_edit", "Start writing"],
      ["id:doc-block-input-b_todo", "Verify"],
      ["id:doc-quote-text-b_quote", "Clarity"],
    ];
    const read = spans.map(([field, text]) => app.spanStyle(`${field} >> text:${text}`));
    expect(app.spanStyle("id:doc-inline-note-note-ref-2")).toEqual(read[2]);

    for (const [index, [field, text]] of spans.entries()) {
      if (app.value(field) === null) {
        await app.press(field, { position: { x: 2, y: 4 } });
        await app.waitUntil(() => app.value(field) !== null);
      }
      expect(app.spanStyle(`${field} >> text:${text}`)).toEqual(read[index]);
    }
  });
});

describe("BlockDocView UI: the slash menu in every text block", () => {
  test("regression: '/' in a todo inserts the pick below and keeps the item; in an emptied heading it turns the heading into the pick", async () => {
    setLocale("en");
    const app = await open("./doc.story.tsx", { width: 1100, height: 860, colorScheme: "light", platform: "macos" });
    // The bench prints how many top-level blocks the last save held: the story starts with 31.
    await app.press("id:doc-block-input-b_todo");
    await app.keyboard.press("end");
    await app.type("id:doc-block-input-b_todo", " /divi");
    await app.waitFor("id:doc-slash-menu-b_todo");
    await app.keyboard.press("enter");
    await app.waitFor("id:doc-slash-menu-b_todo", { state: "gone" });
    await app.waitFor("text:savedBlocks:32");
    expect(app.count("id:doc-todo-b_todo")).toBe(1);

    await app.press("id:doc-block-input-b_h3");
    await app.keyboard.press("mod+a");
    await app.keyboard.press("backspace");
    await app.type("id:doc-block-input-b_h3", "/quote");
    await app.waitFor("id:doc-slash-menu-b_h3");
    await app.keyboard.press("enter");
    await app.waitFor("id:doc-quote-b_h3");
    expect(app.count("id:doc-heading-b_h3")).toBe(0);
  });

  test("groups by family, folds secondary blocks behind More toggle on empty query, and reaches them via search", async () => {
    setLocale("en");
    const app = await open("./doc.story.tsx", { width: 1100, height: 860, colorScheme: "light", platform: "macos" });

    // CompareBlockView uses BlockFrame shell (single-layer border, no bg-side card fill).
    const compareStyle = app.viewStyle("id:doc-compare-b_compare");
    expect(compareStyle?.backgroundColor).toBeUndefined();
    expect(app.texts()).toContain("UI Diff");
    expect(app.texts()).toContain("No before asset");
    await app.press("id:doc-compare-b_compare >> text:After");
    await app.waitFor("text:No before asset", { state: "gone" });
    await app.press("id:doc-compare-b_compare >> text:Side by side");
    await app.waitFor("text:No before asset");

    await app.press("id:doc-block-input-b_prose_slash");
    await app.type("id:doc-block-input-b_prose_slash", "/");
    await app.waitFor("id:doc-slash-menu-b_prose_slash");

    for (const family of SLASH_FAMILIES) {
      expect(app.count(`id:doc-slash-group-${family}`)).toBe(1);
    }
    expect(app.count("id:doc-slash-item-widget")).toBe(0);
    expect(app.count("id:doc-slash-item-columns3")).toBe(0);
    expect(app.count("id:doc-slash-more")).toBe(1);

    await app.press("id:doc-slash-more");
    await app.waitFor("id:doc-slash-item-widget");
    expect(app.count("id:doc-slash-item-columns3")).toBe(1);
    expect(app.count("id:doc-slash-item-preview")).toBe(1);

    await app.press("id:doc-slash-more");
    await app.waitFor("id:doc-slash-item-widget", { state: "gone" });

    await app.type("id:doc-block-input-b_prose_slash", "wid");
    await app.waitFor("id:doc-slash-item-widget");
    expect(app.count("id:doc-slash-more")).toBe(0);
  });

  test("regression: DollyMotionBlockView renders via native Rust VvMotionStage without WebView across JSON and QuickJS-JIT templates", async () => {
    setLocale("zh");
    const docId = toNoteId("note-dolly-native");
    const dollyNote: Note = {
      id: docId,
      title: "Native Dolly Motion",
      noteType: "doc",
      sortOrder: 0,
      by: LOCAL_USER_PARTICIPANT,
      byName: "You",
      version: 1,
      seq: 1,
      versions: [],
      at: SCENARIO_NOW - 60_000,
      updated: SCENARIO_NOW - 30_000,
    };
    const initialBlocks: DocBlock[] = [
      {
        id: "b_dolly",
        type: "motionScene",
        title: "Pure Rust Dolly",
        source: JSON.stringify({
          version: 1,
          width: 640,
          height: 220,
          duration: 3,
          root: {
            kind: "rect",
            id: "hero",
            x: 40,
            y: 40,
            width: 180,
            height: 90,
            radius: 12,
            fill: "var(--vv-accent)",
            label: "v-dolly",
          },
        }),
        durationSecs: 3,
        posterTimeSecs: 0.5,
        autoplay: false,
        loopPlayback: true,
      },
    ];

    const fake = fakeHost(scenarios.typical, { route: `/notes/${docId}`, locale: "zh" });
    for (const [op, answer] of Object.entries(noteResponses)) {
      fake.respond(op, answer);
    }
    fake.respond("note.list", () => [dollyNote]);
    fake.respond("note.get", () => dollyNote);
    fake.respond("note.doc.view", () => ({
      noteId: docId,
      title: dollyNote.title,
      blocks: initialBlocks,
      slideCount: 1,
      wordCount: 5,
      extractedLinks: [],
    }));
    fake.respond("note.file.list", () => ({ noteId: docId, seq: 1, files: [] }));
    fake.respond("note.link.list", () => ({ outgoing: [], backlinks: [] }));
    fake.respond("entity.link.list", () => ({ outgoing: [], backlinks: [] }));

    const app = await open("../../../app/main.tsx", {
      width: 1200,
      height: 860,
      colorScheme: "light",
      platform: "macos",
      clock: { time: SCENARIO_NOW },
      host: fake.options,
    });

    await fake.pumpUntil(app, () => app.count("id:doc-dolly-stage-b_dolly") === 1);
    expect(app.count("id:doc-dolly-webview-b_dolly")).toBe(0);
    expect(app.count("id:motion-stage-image")).toBe(1);
    expect(app.count("id:doc-dolly-invalid-b_dolly")).toBe(0);

    // Open editor panel and switch to the QuickJS-JIT `spring` DSL template and `svgDraw` template.
    await app.press("id:doc-dolly-toggle-edit-b_dolly");
    await fake.pumpUntil(app, () => app.count("id:doc-dolly-template-spring-b_dolly") === 1);
    await app.press("id:doc-dolly-template-spring-b_dolly");
    await fake.pumpUntil(app, () => app.count("id:motion-stage-image") === 1 && app.count("id:motion-stage-error") === 0);

    await app.press("id:doc-dolly-template-svgDraw-b_dolly");
    await fake.pumpUntil(app, () => app.count("id:motion-stage-image") === 1 && app.count("id:motion-stage-error") === 0);

    // Cycle playback rate and toggle play natively without WebView IPC.
    await app.press("id:doc-dolly-rate-b_dolly");
    await fake.pumpUntil(app, () => app.texts().includes("2x"));
    await app.press("id:doc-dolly-play-b_dolly");
    await app.clock?.runFor(200);
    await app.press("id:doc-dolly-play-b_dolly");
    expect(app.count("id:motion-stage-image")).toBe(1);
  });
});
