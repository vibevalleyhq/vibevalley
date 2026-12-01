import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { NoteId } from "@vibevalley/protocol";

import { installBaseCellBridgeStub } from "../views/baseCellBridgeStub";
import { aggregateBaseRowsToChart, parseChartCsvTsv } from "./ChartDiagramBlocks";

installBaseCellBridgeStub();

setLocale("en");
const rowNote = (s: string) => s as NoteId;

test("parseChartCsvTsv parses CSV and TSV with optional header row", () => {
  const csv = parseChartCsvTsv("Week,Latency,Throughput\nW1,12.5,240\nW2,9.2,310");
  expect(csv).toEqual({
    labels: ["W1", "W2"],
    series: [
      { name: "Latency", data: [12.5, 9.2] },
      { name: "Throughput", data: [240, 310] },
    ],
  });

  const tsv = parseChartCsvTsv("Q1\t10\nQ2\t25");
  expect(tsv).toEqual({
    labels: ["Q1", "Q2"],
    series: [{ name: "Series 1", data: [10, 25] }],
  });
});

test("aggregateBaseRowsToChart groups by category and sums numeric columns", () => {
  const agg = aggregateBaseRowsToChart(
    [
      { id: "c_team", name: "Team", kind: "select" },
      { id: "c_pts", name: "Points", kind: "number" },
    ],
    [
      {
        id: "r1",
        noteId: rowNote("n-r1"),
        cells: { c_team: { _tag: "text", value: "Core" }, c_pts: { _tag: "number", value: 5 } },
        createdAt: 0,
        updatedAt: 0,
      },
      {
        id: "r2",
        noteId: rowNote("n-r2"),
        cells: { c_team: { _tag: "text", value: "Core" }, c_pts: { _tag: "number", value: 8 } },
        createdAt: 0,
        updatedAt: 0,
      },
      { id: "r3", noteId: rowNote("n-r3"), cells: { c_team: { _tag: "text", value: "UI" }, c_pts: { _tag: "number", value: 4 } }, createdAt: 0, updatedAt: 0 },
    ],
  );
  expect(agg).toEqual({
    labels: ["Core", "UI"],
    series: [{ name: "Points", data: [13, 4] }],
  });
});

test("ChartBlockView and DiagramBlockView interactive quick-bars, split editor, and 25%-400% RichPreviewModal work in doc story", async () => {
  const app = await open("./doc.story.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
  });

  expect(app.count("id:doc-chart-b_chart")).toBe(1);
  // The chart draws its own title; the title field lives in the editor, not as a second header above the chart.
  expect(app.count("id:doc-chart-title-b_chart")).toBe(0);
  expect(app.count("id:doc-chart-kind-b_chart-line")).toBe(0);
  await app.press("id:doc-chart-edit-b_chart");
  expect(app.count("id:doc-chart-editor-b_chart")).toBe(1);
  expect(app.count("id:doc-chart-title-b_chart")).toBe(1);
  await app.press("id:doc-chart-kind-b_chart-line");
  await app.press("id:doc-chart-add-series-b_chart");
  await app.press("id:doc-chart-expand-b_chart");
  expect(app.count("id:rich-preview-modal")).toBe(1);
  expect(app.texts()).toContain(t("web.note.doc.chartTabChart"));
  expect(app.texts()).toContain(t("web.note.doc.chartTabTable"));
  await app.press("id:rich-preview-tab-source");
  expect(app.count("id:rich-preview-source-pane")).toBe(1);
  await app.press("id:rich-preview-close");
  expect(app.count("id:rich-preview-modal")).toBe(0);

  // DiagramBlockView wires onPress to RichPreviewModal (25%-400% + Fit view) and opens live split editor.
  await app.press("id:doc-diagram-expand-b_diagram");
  expect(app.count("id:rich-preview-modal")).toBe(1);
  expect(app.count("id:rich-preview-fit-view")).toBe(1);

  await app.press("id:rich-preview-zoom-out");
  await app.press("id:rich-preview-zoom-out");
  await app.press("id:rich-preview-zoom-out");
  expect(app.texts()).toContain("25%");
  await app.press("id:rich-preview-fit-view");
  expect(app.texts()).toContain("100%");
  await app.press("id:rich-preview-close");
  expect(app.count("id:rich-preview-modal")).toBe(0);

  await app.press("id:doc-diagram-edit-b_diagram");
  expect(app.count("id:doc-diagram-split-b_diagram")).toBe(1);
});
