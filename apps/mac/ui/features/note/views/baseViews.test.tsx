import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { BaseColumnKindValues, type BaseRow, type NoteId } from "@vibevalley/protocol";

import { parseBoardDocument } from "../WhiteboardView";
import { installBaseCellBridgeStub } from "./baseCellBridgeStub";
import { columnKindIcon, formatCompactDateCell, timelineViewOf } from "./baseModel";
import { buildSandboxedHtml } from "./noteFiles";

installBaseCellBridgeStub();

test("baseModel covers all 16 BaseColumnKinds, joins the server timeline to rows, and builds sandboxed HTML", () => {
  expect(BaseColumnKindValues).toHaveLength(16);
  for (const kind of BaseColumnKindValues) expect(columnKindIcon(kind)).toBeTruthy();

  const firstRow: BaseRow = {
    id: "r1",
    noteId: "note-p1" as NoteId,
    createdAt: 1_764_200_000_000,
    updatedAt: 1_764_250_000_000,
    cells: {
      c_title: { _tag: "text", value: "Alpha" },
      c_due: { _tag: "text", value: "2026-12-01 -> 2026-12-04" },
    },
  };
  const rows: BaseRow[] = [firstRow];
  const tl = timelineViewOf(
    {
      dateColumnId: "c_due",
      minMs: 0,
      maxMs: 7 * 86_400_000,
      ticks: [],
      bars: [
        { rowId: "r1", startMs: 0, endMs: 86_400_000, leftPct: 0, widthPct: 14 },
        { rowId: "gone", startMs: 0, endMs: 86_400_000, leftPct: 0, widthPct: 14 },
      ],
    },
    new Map(rows.map((r) => [r.id, r])),
    "c_title",
  );
  expect(tl.dateColumnId).toBe("c_due");
  expect(tl.bars.map((b) => [b.row.id, b.title, b.dateLabel])).toEqual([["r1", "Alpha", "12/1–12/4"]]);
  expect(formatCompactDateCell("2026-12-29 -> 2027-01-03")).toBe("26/12/29–27/1/3");
  expect(formatCompactDateCell("2026-11-23")).toBe("2026-11-23");

  const board = parseBoardDocument(
    JSON.stringify({ version: 1, grid: "architectural", viewport: { x: 10, y: 20, zoom: 1.5 }, elements: { a: { id: "a", type: "text", label: "Hi" } } }),
  );
  expect(board.viewport).toEqual({ x: 10, y: 20, zoom: 1.5 });
  expect(Object.keys(board.elements)).toEqual(["a"]);

  const html = buildSandboxedHtml(new Map([["structure/index.html", "<!doctype html><html><head></head><body>Hi</body></html>"]]));
  expect(html).toContain("connect-src 'none'");
});

test("BaseView switches all 4 views, renders all 15 columns, runs agentAction, and opens 3-mode Row=Page drawer", async () => {
  setLocale("en");
  const app = await open("./baseViews.story.tsx", {
    width: 1280,
    height: 840,
    colorScheme: "light",
    platform: "macos",
  });

  await app.waitFor("id:note-base-view");
  expect(app.count("id:base-table-view")).toBe(1);
  expect(app.count("id:base-decoration-banner")).toBe(0);
  expect(app.count("id:base-decoration-subtitle")).toBe(1);
  expect(app.count("id:base-table-summary")).toBe(1);
  expect(app.count("id:base-summary-strip")).toBe(0);
  expect(app.texts()).toContain("Sum: 30");
  expect(app.count("id:base-cell-formula-r1-c_formula")).toBe(1);
  expect(app.count("id:base-cell-rating-r1-c_rating")).toBe(1);
  expect(app.count("id:base-cell-progress-r1-c_progress")).toBe(1);
  expect(app.count("id:base-cell-url-r1-c_url")).toBe(1);
  expect(app.count("id:base-add-column")).toBe(1);
  expect(app.count("id:base-toolbar-filter")).toBe(1);
  expect(app.count("id:base-toolbar-sort")).toBe(1);
  expect(app.count("id:base-toolbar-group")).toBe(1);
  expect(app.count("id:base-toolbar-fields")).toBe(1);
  expect(app.texts()).toContain("42");

  // Click noteRef link and issueRef link in Table view.
  await app.press("id:base-cell-note-link-r1-c_note");
  await app.waitFor("text:openNote:note-page-1");

  await app.press("id:base-cell-issue-link-r1-c_issue");
  await app.waitFor("text:openIssue:iss-101");

  // Trigger per-row and header batch agentAction.
  await app.press("id:base-run-row-r1-c_action");
  await app.waitFor("text:run:c_action:r1");

  await app.press("id:base-run-column-c_action");
  await app.waitFor("text:run:c_action:all");

  // The table adds a row from its last line; the toolbar has no second way.
  expect(app.count("id:base-add-row")).toBe(0);
  await app.press("id:base-add-row-inline");
  await app.waitFor("text:upsert:new");
  expect(app.count("id:base-table-row-r-3")).toBe(1);

  // The search goes to the server once typing settles (BaseViewRequest.query); the page does not filter rows itself.
  await app.type("id:base-filter-input", "auth");
  await app.waitFor("text:search:auth");
  expect(app.count("id:base-table-row-r2")).toBe(1);

  // Switch across Board, Gallery, Timeline, and back to Table.
  await app.press("id:base-view-switcher-board");
  await app.waitFor("id:base-board-view");
  expect(app.texts()).toContain("selectView:sheet1:board");
  expect(app.count("id:base-board-lane-todo")).toBe(1);
  expect(app.layout("id:base-board-lane-todo")!.width).toBe(256);
  expect(app.layout("id:base-board-lane-doing")!.width).toBe(256);

  await app.press("id:base-view-switcher-gallery");
  await app.waitFor("id:base-gallery-view");
  expect(app.texts()).toContain("selectView:sheet1:gallery");
  expect(app.count("id:base-gallery-card-r1")).toBe(1);

  await app.press("id:base-view-switcher-timeline");
  await app.waitFor("id:base-timeline-view");
  expect(app.texts()).toContain("selectView:sheet1:timeline");
  expect(app.count("id:base-timeline-row-r1")).toBe(1);
  // The story's timeline spans the days around today, so its line is drawn, and the title column has a resize handle.
  expect(app.count("id:base-timeline-today")).toBe(1);
  expect(app.count("id:base-timeline-title-resize")).toBe(1);

  await app.press("id:base-view-switcher-table");
  await app.waitFor("id:base-table-view");

  await app.press("id:base-row-peek-r1");
  await app.waitFor("id:base-row-drawer");
  expect(app.count("id:base-row-mode-cycle")).toBe(1);
  expect(app.count("id:base-row-drawer-close")).toBe(1);
  for (let i = 0; i < 3; i++) {
    await app.press("id:base-row-mode-cycle");
    await app.waitFor("id:base-row-mode-cycle");
  }
  expect(app.count("id:base-row-open-page")).toBe(1);
  await app.press("id:base-row-open-page");
  await app.waitFor("text:openNote:note-page-1");

  await app.press("id:base-row-peek-r2");
  await app.waitFor("id:base-row-create-page");
  await app.press("id:base-row-create-page");
  await app.waitFor("text:createPage:r2:note-page-r2");
  await app.waitFor("id:base-row-open-page");
  await app.press("id:base-row-drawer-close");
  await app.waitFor("id:base-table-view");
});

test("CanvasView, MediaView, CollabToolbar, HistoryPanel, and NoteDirectoryView operate over Note APIs", async () => {
  setLocale("en");
  const app = await open("./baseViews.story.tsx", {
    width: 1280,
    height: 840,
    colorScheme: "light",
    platform: "macos",
  });

  // CollabToolbar: presence peer + suggestions popover accept/reject + History panel.
  await app.waitFor("id:note-collab-toolbar");
  expect(app.count("id:collab-peer-agent-arch")).toBe(1);
  await app.press("id:collab-suggestions-toggle");
  await app.waitFor("id:collab-suggestions-popover");
  await app.press("id:collab-suggestion-accept-sug-1");
  await app.waitFor("text:accept:sug-1");

  await app.press("id:collab-toggle-history");
  await app.waitFor("id:note-history-panel");
  await app.waitFor("id:history-commit-1");
  await app.press("id:history-commit-1");
  await app.waitFor("id:history-preview-files");
  await app.press("id:history-close");

  // CanvasView / WhiteboardView (no redundant header or internal seq badge).
  await app.press("id:bench-tab-canvas");
  await app.waitFor("id:note-canvas-view");
  await app.waitFor("id:wb-node-t1");
  expect(app.texts().some((txt) => /^seq \d+$/u.test(txt))).toBe(false);
  await app.press("id:wb-add-node");
  await app.waitFor("text:2 elements");

  // MediaView: audio + transcript + storyboard + motion + assets (no raw data URI or duplicate header).
  await app.press("id:bench-tab-media");
  await app.waitFor("id:note-media-view");
  await app.waitFor("id:media-item-m1");
  await app.waitFor("id:media-transcript-m1");
  expect(app.texts().some((txt) => txt.startsWith("data:"))).toBe(false);
  await app.press("id:media-mode-tabs-storyboard");
  await app.waitFor("id:media-storyboard-panel");
  await app.press("id:media-mode-tabs-motion");
  await app.waitFor("id:media-motion-panel");
  await app.press("id:media-mode-tabs-assets");
  await app.waitFor("id:media-assets-panel");

  // NoteDirectoryView: directory listing & file edit.
  await app.press("id:bench-tab-files");
  await app.waitFor("id:note-directory-view");
  await app.waitFor("id:note-file-row-structure/base.json");
  await app.press("id:note-file-row-manifest.json");
  await app.waitFor("text:manifest.json");
});

test("Base grid selects before editing, column headers open a quick menu, kind changes confirm, and a new row opens its title", async () => {
  setLocale("en");
  const app = await open("./baseViews.story.tsx", { width: 1280, height: 840, colorScheme: "light", platform: "macos" });
  await app.waitFor("id:note-base-view");

  await app.press("id:base-cell-select-r1-c_status");
  expect(app.count("id:base-cell-select-opt-r1-c_status-todo")).toBe(0);
  await app.press("id:base-cell-select-r1-c_status");
  await app.waitFor("id:base-cell-select-opt-r1-c_status-todo");
  expect(app.count("id:base-cell-select-clear-r1-c_status")).toBe(1);
  await app.press("id:base-cell-select-opt-r1-c_status-done");

  await app.press("id:base-col-header-c_score");
  await app.waitFor("id:base-col-menu-c_score");
  await app.press("id:base-col-menu-desc-c_score");
  await app.waitFor("text:Sort · Score descending");

  await app.press("id:base-col-header-c_score");
  await app.press("id:base-col-menu-edit-c_score");
  await app.waitFor("id:base-schema-popover-c_score");
  expect(app.count("id:base-schema-kind-warning-c_score")).toBe(0);

  await app.press("id:base-col-header-c_url");
  await app.press("id:base-col-menu-delete-c_url");
  await app.waitFor("id:base-col-delete-c_url-dialog");
  expect(app.texts()).toContain(t("web.note.base.deleteColumnDetail"));
  await app.press(`id:base-col-delete-c_url-dialog >> text:${t("web.base.verb.cancel")}`);
  expect(app.count("id:base-col-delete-c_url-dialog")).toBe(0);

  await app.press("id:base-add-row-inline");
  await app.waitFor("text:upsert:new");
  await app.waitFor("id:base-cell-input-r-3-c_title");

  await app.press("id:base-col-header-c_url");
  await app.press("id:base-col-menu-delete-c_url");
  await app.press("id:base-col-delete-c_url-sure");
  await app.waitFor("text:mutateCol:delete:c_url");

  await app.press("id:base-row-peek-r1");
  await app.waitFor("id:base-row-drawer");
  expect(app.count("id:base-row-delete")).toBe(0);
  await app.press("id:base-row-more");
  await app.press("id:more-row-delete");
  await app.waitFor("id:base-row-delete-dialog");
  expect(app.texts()).toContain(t("web.note.base.deleteRowConfirm"));
  await app.press("id:base-row-delete-sure");
  await app.waitFor("text:mutateRow:delete:r1");
});

test("Base row height and cards' empty fields are saved on the view, not on this machine", async () => {
  setLocale("en");
  const app = await open("./baseViews.story.tsx", { width: 1280, height: 840, colorScheme: "light", platform: "macos" });
  await app.waitFor("id:base-table-row-r1");
  expect(app.layout("id:base-table-row-r1")!.height).toBe(32);

  await app.press("id:base-toolbar-fields");
  await app.waitFor("id:base-row-density-compact");
  expect(app.count("id:base-show-empty-fields")).toBe(0);
  await app.press("id:base-row-density-comfortable");
  await app.waitFor("text:mutateView:update:v_table");
  await app.waitUntil(() => app.layout("id:base-table-row-r1")?.height === 40);
  // The open popover is a layer: close it before switching views, as a press outside would only close it.
  await app.press("id:base-toolbar-fields");
  await app.waitUntil(() => app.count("id:base-row-density-compact") === 0);

  await app.press("id:base-view-switcher-board");
  await app.waitFor("id:base-board-view");
  await app.press("id:base-toolbar-fields");
  await app.waitFor("id:base-show-empty-fields");
  expect(app.count("id:base-row-density-compact")).toBe(0);
  await app.press("id:base-show-empty-fields");
  await app.waitFor("text:mutateView:update:board");
});

test("Base row number is the drag handle: a press selects the row, a hover shows the grip, a drag reorders", async () => {
  setLocale("en");
  const app = await open("./baseViews.story.tsx", { width: 1280, height: 840, colorScheme: "light", platform: "macos" });
  await app.waitFor("id:base-table-row-r1");
  expect(app.layout("id:base-row-drag-r1")!.width).toBe(32);
  expect(app.count("id:base-row-grip")).toBe(2);

  await app.press("id:base-row-open-r1");
  await app.waitFor("id:base-row-drawer");
  await app.press("id:base-row-drawer-close");
  await app.waitFor("id:base-table-view");

  await app.drag("id:base-row-drag-r1", { x: 0, y: 40 });
  await app.waitFor("text:mutateRow:reorder:r2,r1");
});
