import "../../../infra/polyfill";
import "./withBaseCellBridgeStub";
import { mount, signal, Text, View } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { BaseCellValue, BaseColumn, BaseRow, NoteId } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { createSlices, SlicesContext } from "../../../infra/frame";
import { QueryProvider } from "../../../infra/query";
import { pageRegistry, RegistryContext } from "../../../infra/state/atom";
import { setLink } from "../../../infra/transport";
import { CompareReviewer } from "./CompareReviewer";
import { CompareHoldCover, CompareThumbs } from "./CompareShots";

setLocale("en");

const NOW = 1_764_250_000_000;
const NOTE = "note-acc-1" as NoteId;
const PNG = (rgb: string) =>
  `data:image/svg+xml;utf8,${encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect width="40" height="20" fill="${rgb}"/></svg>`)}`;

const columns: BaseColumn[] = [
  { id: "c_standard", name: "Standard", kind: "text", isPrimary: true },
  {
    id: "c_result",
    name: "Result",
    kind: "select",
    options: [
      { value: "pending", label: "Pending", color: "stone" },
      { value: "pass", label: "Pass", color: "green" },
      { value: "fail", label: "Fail", color: "berry" },
    ],
  },
  { id: "c_proof", name: "Evidence", kind: "text" },
  { id: "c_compare", name: "Compare", kind: "compare" },
  { id: "c_kind", name: "Kind", kind: "select" },
];

const pair = (label: string) => ({ label, before: PNG("#222"), after: PNG("#eee") });
const row = (id: string, standard: string, result: string, labels: string[]): BaseRow => ({
  id,
  noteId: "" as NoteId,
  createdAt: NOW,
  updatedAt: NOW,
  cells: {
    c_standard: { _tag: "text", value: standard },
    c_result: { _tag: "text", value: result },
    ...(labels.length > 0 ? { c_compare: { _tag: "compare", shots: labels.map(pair) } } : {}),
  },
});

setLink({
  call: async () => ({ bizCode: 0, message: "ok", data: null }),
  slice: () => () => {},
  live: () => () => {},
  subscribe: () => () => {},
});

function Bench() {
  const rows = signal<BaseRow[]>([
    row("r1", "Card spacing", "pass", ["Light"]),
    row("r2", "Dark borders", "pending", ["Light", "Dark"]),
    row("r3", "No shots", "pending", []),
  ]);
  const open = signal(false);
  const log = signal("none");
  const setCells = (rowId: string, cells: Readonly<Record<string, BaseCellValue>>) => {
    rows.set(rows().map((r) => (r.id === rowId ? { ...r, cells: { ...r.cells, ...cells } } : r)));
    log.set(
      `set:${rowId}:${Object.entries(cells)
        .map(([k, v]) => `${k}=${v._tag === "text" ? v.value : v._tag}`)
        .join(",")}`,
    );
  };
  return (
    <SlicesContext.Provider value={createSlices()}>
      <RegistryContext.Provider value={pageRegistry}>
        <QueryProvider>
          <View class="flex-1 gap-2 bg-page p-3">
            <Text testID="bench-log">{log()}</Text>
            <Text testID="bench-rows">{`rows:${rows()
              .map((r) => r.id)
              .join(",")}`}</Text>
            <Text testID="bench-linked">{`linked:${
              rows()
                .flatMap((r) => (r.cells.c_compare?._tag === "compare" ? r.cells.c_compare.shots : []))
                .flatMap((p) => p.annotations ?? [])
                .filter((a) => a.baseRowId?.startsWith("f_") === true).length
            }`}</Text>
            <View class="w-48">
              <CompareThumbs rowId="r2" colId="c_compare" cell={rows()[1]?.cells.c_compare} noteId={NOTE} onOpen={() => open.set(true)} />
            </View>
            <View class="relative h-28 w-48">
              <CompareHoldCover rowId="r2" pair={pair("Light")} noteId={NOTE} onPress={() => log.set("card:r2")} />
            </View>
            <Button testID="bench-open" onPress={() => open.set(true)}>
              open
            </Button>
            <CompareReviewer
              open={open()}
              rows={rows()}
              columns={columns}
              noteId={NOTE}
              writes={{
                setCells,
                addRow: (cells, rowId) => {
                  const next = row(rowId ?? `r${rows().length + 1}`, "", "", []);
                  rows.set([...rows(), { ...next, cells: { ...cells } }]);
                  const standard = cells.c_standard;
                  log.set(`add:${standard?._tag === "text" ? standard.value : ""}:${cells.c_compare?._tag ?? "none"}`);
                },
              }}
              onClose={() => open.set(false)}
            />
          </View>
        </QueryProvider>
      </RegistryContext.Provider>
    </SlicesContext.Provider>
  );
}

mount(() => <Bench />);
