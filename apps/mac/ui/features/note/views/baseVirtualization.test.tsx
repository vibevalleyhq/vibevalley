import "../../../infra/polyfill";
import { effect, signal } from "nsh";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { createSelector } from "../../../infra/base/selector";

function countMountedRows(app: Awaited<ReturnType<typeof open>>, total: number): number {
  let n = 0;
  for (let i = 0; i < total; i++) {
    if (app.count(`id:vv-base-grid-row-r-${i}`) > 0) n++;
  }
  return n;
}

test("BaseView virtualizes table rows and mounts deeper rows on scroll", async () => {
  setLocale("en");
  const app = await open("./baseVirtualization.story.tsx", {
    width: 1000,
    height: 600,
    colorScheme: "light",
    platform: "macos",
  });

  await app.waitFor("id:vv-base-grid-row-r-0");
  const initialMounted = countMountedRows(app, 200);
  expect(initialMounted).toBeGreaterThan(0);
  expect(initialMounted).toBeLessThan(60);
  expect(app.count("id:vv-base-grid-row-r-199")).toBe(0);

  // Clicking a cell focuses it in the native virtualized VvBaseGrid.
  await app.press("id:vv-base-grid-cell-r-0-c_title");
  await app.press("id:vv-base-grid-cell-r-1-c_title");
  expect(app.count("id:vv-base-grid-row-r-1")).toBe(1);

  // Scrolling the native grid body recycles top rows and mounts rows deeper in the table.
  await app.scroll("id:vv-base-grid-body", 3200);
  const afterScrollMounted = countMountedRows(app, 200);
  expect(afterScrollMounted).toBeGreaterThan(0);
  expect(afterScrollMounted).toBeLessThan(70);
  expect(app.count("id:vv-base-grid-row-r-0")).toBe(0);
  expect(app.count("id:vv-base-grid-row-r-100")).toBe(1);
});

test("createSelector isolates focusedCell and dropRowTargetId updates to 2 affected cells/rows", () => {
  const rowCount = 100;
  const colIds = ["c0", "c1", "c2", "c3"] as const;
  const focusedCell = signal<{ readonly rowId: string; readonly colId: string } | undefined>(undefined);
  const draggingRowId = signal<string | undefined>(undefined);
  const dropRowTargetId = signal<string | undefined>(undefined);
  const alive = signal(true);

  const cellRuns = new Map<string, number>();
  const rowDropRuns = new Map<string, number>();

  effect(() => {
    if (!alive()) return;
    const isCellFocused = createSelector(() => {
      const f = focusedCell();
      return f === undefined ? undefined : `${f.rowId}:${f.colId}`;
    });
    const isRowDropTarget = createSelector(() => {
      const dst = dropRowTargetId();
      const src = draggingRowId();
      return dst !== undefined && dst !== src ? dst : undefined;
    });

    for (let r = 0; r < rowCount; r++) {
      const rowId = `r-${r}`;
      effect(() => {
        isRowDropTarget(rowId);
        rowDropRuns.set(rowId, (rowDropRuns.get(rowId) ?? 0) + 1);
      });
      for (const colId of colIds) {
        const key = `${rowId}:${colId}`;
        effect(() => {
          isCellFocused(key);
          cellRuns.set(key, (cellRuns.get(key) ?? 0) + 1);
        });
      }
    }
  });

  const totalCellRuns = () => [...cellRuns.values()].reduce((a, b) => a + b, 0);
  const totalRowDropRuns = () => [...rowDropRuns.values()].reduce((a, b) => a + b, 0);

  expect(totalCellRuns()).toBe(rowCount * colIds.length);
  expect(totalRowDropRuns()).toBe(rowCount);

  // Focusing one cell wakes only that 1 cell.
  const beforeFocus = totalCellRuns();
  focusedCell.set({ rowId: "r-0", colId: "c0" });
  expect(totalCellRuns() - beforeFocus).toBe(1);

  // Moving focus from r-0:c0 to r-42:c2 wakes only those 2 cells (not 400).
  const beforeMove = totalCellRuns();
  focusedCell.set({ rowId: "r-42", colId: "c2" });
  expect(totalCellRuns() - beforeMove).toBe(2);
  expect(cellRuns.get("r-0:c0")).toBe(3);
  expect(cellRuns.get("r-42:c2")).toBe(2);
  expect(cellRuns.get("r-10:c1")).toBe(1);

  // Moving dropRowTargetId from r-5 to r-15 wakes only those 2 rows (not 100).
  draggingRowId.set("r-1");
  dropRowTargetId.set("r-5");
  const beforeHoverMove = totalRowDropRuns();
  dropRowTargetId.set("r-15");
  expect(totalRowDropRuns() - beforeHoverMove).toBe(2);
  expect(rowDropRuns.get("r-5")).toBe(3);
  expect(rowDropRuns.get("r-15")).toBe(2);
  expect(rowDropRuns.get("r-50")).toBe(1);

  alive.set(false);
});
