import "../../../infra/polyfill";
import { mount, signal, Text, View } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { BaseCellValue, BaseColumn, BaseRow } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import type { VvBaseGridProps } from "../../../infra/rich";
import { BaseTableGrid } from "./BaseTableGrid";

setLocale("en");

function StubVvBaseGrid(props: VvBaseGridProps) {
  return (
    <View testID="vv-base-grid">
      <Text testID="stub-grid-meta">{`frozen:${props.frozenCount ?? 0};rowH:${props.rowHeight ?? 0};cols:${props.columns.length};rows:${props.rows.length}`}</Text>
      <Each of={props.columns} key={(c) => c.id}>
        {(col, idx) => (
          <View
            role="button"
            testID={`vv-base-grid-col-${col().id}`}
            onPress={() => props.onPressHeader?.({ colId: col().id, anchorX: 40 + idx() * 160, anchorW: col().width })}
          >
            <Text>{`${col().name}:${col().width}:${col().summary ?? ""}`}</Text>
          </View>
        )}
      </Each>
      <View role="button" testID="stub-resize-status" onPress={() => props.onResizeColumn?.({ colId: "c_status", width: 210 })}>
        <Text>resize</Text>
      </View>
      <Each of={props.rows} key={(r) => r.id}>
        {(row) => (
          <View testID={`vv-base-grid-row-${row().id}`} class="flex-row">
            <View role="button" testID={`vv-base-grid-gutter-${row().id}`} onPress={() => props.onToggleRowSelect?.({ rowId: row().id })}>
              <Text>{`${row().index + 1}:${row().selected === true ? "sel" : "idle"}`}</Text>
            </View>
            <Each of={row().cells} key={(c) => c.colId}>
              {(cell, cIdx) => (
                <View
                  role="button"
                  testID={`vv-base-grid-cell-${row().id}-${cell().colId}`}
                  onPress={() =>
                    props.onPressCell?.({
                      rowId: row().id,
                      colId: cell().colId,
                      rowIndex: row().index,
                      colIndex: cIdx(),
                      anchorX: 40 + cIdx() * 160,
                      anchorY: 32 + row().index * 36,
                      anchorW: 160,
                      anchorH: 36,
                    })
                  }
                >
                  <Text>{`${cell().text}:${cell().tone ?? "none"}`}</Text>
                </View>
              )}
            </Each>
          </View>
        )}
      </Each>
    </View>
  );
}

const COLUMNS: BaseColumn[] = [
  { id: "c_title", name: "Title", kind: "text", width: 220, isPrimary: true },
  {
    id: "c_status",
    name: "Status",
    kind: "select",
    width: 140,
    options: [
      { value: "todo", label: "To do", color: "wheat" },
      { value: "done", label: "Done", color: "leaf" },
    ],
  },
];

function BaseNativeGridStory() {
  const rows = signal<readonly BaseRow[]>([
    {
      id: "r1",
      noteId: noteId("note-1"),
      createdAt: 1,
      updatedAt: 2,
      cells: {
        c_title: { _tag: "text", value: "Alpha" },
        c_status: { _tag: "text", value: "done" },
      },
    },
  ]);
  const selectedRowId = signal<string | undefined>(undefined);
  const focusedCell = signal<{ readonly rowId: string; readonly colId: string } | undefined>(undefined);
  const editRequestKey = signal<string | undefined>(undefined);
  const log = signal<readonly string[]>([]);
  const pushLog = (entry: string) => log.set([...log(), entry]);

  return (
    <View class="h-full min-h-0 flex-1 bg-page">
      <BaseTableGrid
        gridComponent={StubVvBaseGrid}
        noteId={noteId("note-base-1")}
        sheetId="sheet1"
        columns={COLUMNS}
        rows={rows()}
        summaries={[{ columnId: "c_title", op: "count", value: "1" }]}
        summaryByCol={new Map([["c_title", { columnId: "c_title", op: "count", value: "1" }]])}
        rowHeight={36}
        busy={false}
        runningColumnId={undefined}
        selectedRowId={selectedRowId()}
        focusedCell={focusedCell()}
        editRequestKey={editRequestKey()}
        cellErrors={new Map()}
        notes={[]}
        issues={[]}
        agents={[]}
        notesById={new Map()}
        issuesById={new Map()}
        agentsById={new Map()}
        resolveGridCell={(_row, col, raw) => {
          if (col.id === "c_status" && raw?._tag === "text" && raw.value === "done") {
            return { text: "Done", tone: "ok" };
          }
          return { text: raw?._tag === "text" ? raw.value : "" };
        }}
        quickActionsFor={(col) => ({
          onSort: (desc) => pushLog(`sort:${col.id}:${desc ? "desc" : "asc"}`),
        })}
        onSelectRow={(rid) => selectedRowId.set(rid)}
        onFocusCell={(cell) => focusedCell.set(cell)}
        onNavigateCell={() => {}}
        onCellEditingChange={() => {}}
        onRequestEditCell={(key) => editRequestKey.set(key)}
        onCommitCell={(row, colId, next: BaseCellValue | undefined) => {
          rows.set(
            rows().map((r) => {
              if (r.id !== row.id) return r;
              const cells = { ...r.cells };
              if (next === undefined) delete cells[colId];
              else cells[colId] = next;
              return { ...r, cells };
            }),
          );
          pushLog(`commit:${row.id}:${colId}`);
        }}
        onAddRow={() => pushLog("addRow")}
        onReorderRow={() => {}}
        onRunAgentColumn={() => {}}
        onSetColumnSummaryOp={() => {}}
        onMutateColumn={(req) => {
          pushLog(`mutateCol:${req.op}:${req.columnId ?? req.column?.id ?? ""}:${req.column?.width ?? ""}`);
        }}
        onMutateViewDefined
        onOpenNote={() => {}}
        onOpenIssue={() => {}}
        onOpenMedia={() => {}}
      />
      <Text testID="native-grid-log">{log().join("|")}</Text>
    </View>
  );
}

mount(() => <BaseNativeGridStory />);
