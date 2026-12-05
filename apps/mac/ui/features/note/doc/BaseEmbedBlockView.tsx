import { computed, Scroll, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  type BaseCellValue,
  type BaseColumn,
  type BaseRow,
  type DocBlock,
  type Issue,
  type IssueId,
  type MediaAnnotation,
  type Note,
  type NoteId,
} from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { SearchField } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { Pressable } from "../../../design/layout";
import { toast } from "../../../design/toasts";
import { createAction } from "../../../infra/action";
import { reasonOf } from "../../../infra/api";
import { mutateEndpoint, ready, useQuery, useQueryClient } from "../../../infra/query";
import { noteBaseQuery } from "../store";
import { BaseMediaThumb, SelectPill, urlDomainOf } from "../views/baseCellPrimitives";
import { baseCellItems, baseCellAsText, columnWidthPx, findSelectOption, ratingRangeOf } from "../views/baseModel";
import { BlockEditPopover, BlockFrame } from "./BlockFrame";
import { resolveIssueRef } from "./docOps";
import { type DocAnnotationRef, severityVisualOf } from "./mediaAnnotationModel";
import { VisualReviewLightbox } from "./VisualReviewLightbox";

type BaseEmbedBlockData = Extract<DocBlock, { type: "baseEmbed" }>;

function renderBaseEmbedCell(
  col: BaseColumn,
  cell: BaseCellValue | undefined,
  row: BaseRow,
  ctx: {
    readonly baseNoteId: NoteId;
    readonly notes: readonly Note[];
    readonly issues: readonly Issue[];
    readonly runningKey: string | undefined;
    readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
    readonly onRunAgentRow?: ((colId: string, rowId: string) => void) | undefined;
    readonly onOpenMediaRow?: ((rowId: string) => void) | undefined;
  },
) {
  const raw = baseCellAsText(cell);
  if (col.kind === "media") {
    const items = baseCellItems(cell);
    const primarySrc = items[0] ?? "";
    if (primarySrc.trim() === "") return <Text class="truncate text-2xs text-faint">—</Text>;
    return (
      <BaseMediaThumb
        testID={`doc-base-embed-media-${row.id}-${col.id}`}
        imgTestID={`doc-base-embed-media-img-${row.id}-${col.id}`}
        sizeClass="h-8 w-12"
        rawSrc={primarySrc}
        extraCount={Math.max(0, items.length - 1)}
        baseNoteId={ctx.baseNoteId}
        label={col.name}
        onOpen={() => ctx.onOpenMediaRow?.(row.id)}
      />
    );
  }
  if (col.kind === "rating") {
    const val = cell?._tag === "number" ? Math.max(0, Math.round(cell.value)) : 0;
    const { max } = ratingRangeOf(col);
    return (
      <View class="flex-row items-center gap-0.5">
        <Text class="text-2xs font-semibold text-warn-ink tabular-nums">{"★".repeat(Math.min(val, max))}</Text>
        <Text class="text-2xs text-faint tabular-nums">{`(${val}/${max})`}</Text>
      </View>
    );
  }
  if (col.kind === "progress") {
    const pct =
      cell?._tag === "progress"
        ? cell.total !== undefined && cell.total > 0
          ? Math.round((cell.current / cell.total) * 100)
          : Math.round(cell.current)
        : cell?._tag === "number"
          ? Math.round(cell.value)
          : 0;
    const clamped = Math.max(0, Math.min(100, pct));
    return (
      <View class="flex-row items-center gap-1.5">
        <View class="h-1.5 flex-1 overflow-hidden rounded-full bg-hover">
          <View class="h-full rounded-full bg-accent" style={{ width: `${clamped}%` }} />
        </View>
        <Text class="shrink-0 text-2xs text-muted tabular-nums">{`${clamped}%`}</Text>
      </View>
    );
  }
  if (col.kind === "url") {
    return <Text class="truncate text-2xs text-ink underline">{urlDomainOf(raw) || "—"}</Text>;
  }
  if (col.kind === "select") {
    if (!raw) return <Text class="truncate text-2xs text-faint">—</Text>;
    const opt = findSelectOption(col, raw);
    return <SelectPill label={opt?.label ?? raw} color={opt?.color} class="self-start" />;
  }
  if (col.kind === "multiSelect") {
    const items = baseCellItems(cell).map((val) => findSelectOption(col, val)?.label ?? val);
    return <Text class="truncate text-2xs text-ink">{items.join(", ") || "—"}</Text>;
  }
  if (col.kind === "checkbox") {
    const checked = cell?._tag === "bool" && cell.value;
    return <Icon name={checked ? "ticked" : "minus"} size={12} tone={checked ? "ok-ink" : "faint"} />;
  }
  if (col.kind === "issueRef" && cell?._tag === "issueRef" && cell.issueId !== "") {
    const iss = resolveIssueRef(ctx.issues, cell.issueId);
    return (
      <View
        role="button"
        onPress={() => ctx.onOpenIssue?.(iss?.id ?? cell.issueId)}
        class="h-5 max-w-full flex-row items-center gap-1 self-start rounded-sm bg-side px-1.5 hover:bg-hover"
      >
        <Icon name="issues" size={10} tone="accent" />
        <Text class="truncate tabular-nums text-2xs font-medium text-ink">{iss ? `#${iss.number}` : cell.issueId}</Text>
      </View>
    );
  }
  if (col.kind === "agentAction") {
    const spawnedId = cell?._tag === "agentRun" ? cell.spawnedIssueId : undefined;
    const summary = cell?._tag === "agentRun" ? cell.summary : undefined;
    const isRunning = ctx.runningKey === `${col.id}:${row.id}`;
    if (spawnedId !== undefined && spawnedId !== "") {
      const iss = resolveIssueRef(ctx.issues, spawnedId);
      return (
        <View
          role="button"
          onPress={() => ctx.onOpenIssue?.(iss?.id ?? spawnedId)}
          class="h-5 max-w-full flex-row items-center gap-1 self-start rounded-sm bg-ok-soft px-1.5 hover:opacity-85"
        >
          <Icon name="issues" size={10} tone="ok-ink" />
          <Text class="truncate tabular-nums text-2xs font-medium text-ok-ink">{iss ? `#${iss.number}` : spawnedId}</Text>
        </View>
      );
    }
    return (
      <View class="flex-row items-center gap-1">
        <If when={ctx.onRunAgentRow !== undefined}>
          <Button
            size="compact"
            tone="quiet"
            icon="play"
            disabled={isRunning}
            testID={`doc-base-embed-agent-${row.id}-${col.id}`}
            onPress={() => ctx.onRunAgentRow?.(col.id, row.id)}
          >
            {isRunning ? t("web.note.base.runningAgentColumn") : t("web.note.base.runAgentColumn")}
          </Button>
        </If>
        <If when={summary !== undefined && summary !== ""}>
          <Text class="min-w-0 flex-1 truncate text-2xs text-muted">{summary}</Text>
        </If>
      </View>
    );
  }
  if (col.kind === "noteRef" && cell?._tag === "noteRef") {
    const found = ctx.notes.find((n) => n.id === cell.noteId);
    return <Text class="truncate text-2xs text-ink">{found?.title ?? (raw || "—")}</Text>;
  }
  return <Text class="truncate text-2xs text-ink">{raw || "—"}</Text>;
}

export function BaseEmbedBlockView(props: {
  readonly block: BaseEmbedBlockData;
  readonly notes: readonly Note[];
  readonly issues?: readonly Issue[] | undefined;
  readonly highlightedRowId?: string | undefined;
  readonly annotationByRowId?: ReadonlyMap<string, DocAnnotationRef> | undefined;
  readonly annotationById?: ReadonlyMap<string, DocAnnotationRef> | undefined;
  readonly onUpdate: (next: BaseEmbedBlockData) => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onSelectReviewRow?: ((rowId: string, ref?: DocAnnotationRef) => void) | undefined;
}) {
  const queries = useQueryClient();
  const baseNotes = computed(() => props.notes.filter((n) => n.noteType === "base"));
  const target = computed(() => props.notes.find((n) => n.id === props.block.noteId));
  const liveSnap = useQuery(
    () =>
      noteBaseQuery({
        id: props.block.noteId,
        ...(props.block.sheetId !== undefined ? { sheetId: props.block.sheetId } : {}),
        ...(props.block.viewId !== undefined ? { viewId: props.block.viewId } : {}),
      }),
    {
      enabled: () => props.block.noteId !== "",
    },
  );
  const editing = signal(false);
  const createReviewAct = createAction(
    async (abortSignal) => {
      const made = await mutateEndpoint(
        queries,
        "note.base.create",
        { title: t("web.note.doc.reviewTemplateTitle"), template: "ui_review", announce: false },
        { signal: abortSignal, awaitInvalidation: false },
      );
      props.onUpdate({ ...props.block, noteId: made.note.id, sheetId: made.snapshot.activeSheetId, viewId: "v_table" });
    },
    { toastError: true },
  );
  const runningKey = signal<string | undefined>(undefined);
  const filterText = signal("");
  const sortState = signal<{ readonly colId: string; readonly desc: boolean } | undefined>(undefined);
  const showAllRows = signal(true);
  const lightboxRowId = signal<string | undefined>(undefined);
  const snapData = computed(() => ready(liveSnap, undefined));

  const linkedRefOfRow = (row: BaseRow): DocAnnotationRef | undefined => {
    if (row.annotationRef !== undefined) {
      const direct = props.annotationById?.get(row.annotationRef.annotationId);
      if (direct !== undefined) return direct;
    }
    return props.annotationByRowId?.get(row.id);
  };

  const runAgentRow = (columnId: string, rowId: string) => {
    const snap = untracked(snapData);
    const key = `${columnId}:${rowId}`;
    runningKey.set(key);
    void mutateEndpoint(
      queries,
      "note.base.runAgentColumn",
      {
        id: props.block.noteId,
        ...(snap?.activeSheetId ? { sheetId: snap.activeSheetId } : {}),
        columnId,
        rowIds: [rowId],
        origin: "user",
      },
      { awaitInvalidation: false },
    )
      .then((res) => {
        toast(t("web.note.base.agentRanToast", { n: res.executed }));
      })
      .catch((e) => toast(reasonOf(e), "bad"))
      .finally(() => {
        if (untracked(runningKey) === key) runningKey.set(undefined);
      });
  };

  return (
    <BlockFrame
      testID={`doc-base-embed-${props.block.id}`}
      icon="catalog"
      title={target()?.title ?? (props.block.noteId !== "" ? props.block.noteId : t("web.note.doc.selectBase"))}
      headerPressTestID={`doc-base-embed-open-${props.block.id}`}
      onHeaderPress={() => {
        if (props.block.noteId !== "") props.onOpenNote(props.block.noteId);
      }}
      flush
      actions={
        <BlockEditPopover
          open={editing()}
          onOpenChange={(open) => editing.set(open)}
          testID={`doc-base-embed-edit-${props.block.id}`}
          popupClass="w-64 max-h-60 gap-1 rounded-lg border border-line bg-elevated p-2 shadow-float"
        >
          <Each of={baseNotes()} key={(n) => n.id}>
            {(n) => (
              <View
                role="button"
                onPress={() => {
                  props.onUpdate({ ...props.block, noteId: n().id });
                  editing.set(false);
                }}
                class="flex-row items-center justify-between rounded-sm px-2 py-1 hover:bg-hover"
              >
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">{n().title}</Text>
                <If when={n().id === props.block.noteId}>
                  <Icon name="check" size={12} tone="accent" />
                </If>
              </View>
            )}
          </Each>
        </BlockEditPopover>
      }
    >
      <If
        when={snapData()}
        else={
          <If
            when={props.block.noteId === ""}
            else={
              <If when={target()?.preview?._tag === "base" ? target()?.preview : undefined}>
                {(preview) => {
                  const basePreview = () => {
                    const p = preview();
                    return p._tag === "base" ? p : undefined;
                  };
                  return (
                    <If when={basePreview()}>
                      {(bp) => (
                        <View class="min-w-0 border-t border-line bg-page">
                          <Scroll horizontal scrollbar={false} class="w-full" contentClass="min-w-full flex-row">
                            <View class="min-w-full flex-1">
                              <View class="w-full flex-row border-b border-line bg-side px-2.5 py-1.5">
                                <Each of={bp().columns} key={(col) => col}>
                                  {(col) => (
                                    <View class="w-40 shrink-0 min-w-0 overflow-hidden pr-2">
                                      <Text class="truncate text-2xs font-semibold text-muted">{col()}</Text>
                                    </View>
                                  )}
                                </Each>
                              </View>
                              <Each of={bp().rows} key={(_, idx) => String(idx)}>
                                {(row) => (
                                  <View class="w-full flex-row border-t border-line px-2.5 py-1.5">
                                    <Each of={row()} key={(_, cIdx) => String(cIdx)}>
                                      {(cell) => (
                                        <View class="w-40 shrink-0 min-w-0 overflow-hidden pr-2">
                                          <Text class="truncate text-2xs text-ink">{cell() || "—"}</Text>
                                        </View>
                                      )}
                                    </Each>
                                  </View>
                                )}
                              </Each>
                            </View>
                          </Scroll>
                        </View>
                      )}
                    </If>
                  );
                }}
              </If>
            }
          >
            <View class="flex-row flex-wrap items-center justify-between gap-2 border-t border-line bg-side px-3 py-2.5">
              <Text class="text-xs text-muted">{t("web.note.doc.selectBase")}</Text>
              <Button
                size="compact"
                tone="primary"
                icon="diff"
                disabled={createReviewAct.pending()}
                testID={`doc-base-embed-create-review-${props.block.id}`}
                onPress={() => void createReviewAct.run()}
              >
                {t("web.note.doc.slash.reviewTable.label")}
              </Button>
            </View>
          </If>
        }
      >
        {(snap) => {
          const visibleCols = () => snap().columns;
          const processedRows = computed(() => {
            const cols = visibleCols();
            const q = filterText().trim().toLowerCase();
            let list = q ? snap().rows.filter((row) => cols.some((col) => baseCellAsText(row.cells[col.id]).toLowerCase().includes(q))) : [...snap().rows];
            const sort = sortState();
            if (sort) {
              list = [...list].toSorted((a, b) => {
                const cmp = baseCellAsText(a.cells[sort.colId]).localeCompare(baseCellAsText(b.cells[sort.colId]));
                return sort.desc ? -cmp : cmp;
              });
            }
            return list;
          });
          const displayedRows = computed(() => (showAllRows() ? processedRows() : processedRows().slice(0, 6)));
          const hasAnyLinkedPin = () => snap().rows.some((r) => linkedRefOfRow(r) !== undefined);
          const colWidth = (col: BaseColumn) => Math.max(112, Math.min(240, columnWidthPx(col)));
          const annotationsByRowId = computed(() => {
            const map = new Map<string, readonly MediaAnnotation[]>();
            for (const row of snap().rows) {
              const ref = linkedRefOfRow(row);
              if (ref) map.set(row.id, [ref.annotation]);
            }
            return map;
          });
          const lightboxRowIdx = computed(() => {
            const targetId = lightboxRowId();
            if (targetId === undefined) return undefined;
            const idx = processedRows().findIndex((r) => r.id === targetId);
            return idx >= 0 ? idx : undefined;
          });
          const toggleSort = (colId: string) => {
            const cur = untracked(sortState);
            if (!cur || cur.colId !== colId) sortState.set({ colId, desc: false });
            else if (!cur.desc) sortState.set({ colId, desc: true });
            else sortState.set(undefined);
          };

          return (
            <View class="min-w-0 border-t border-line">
              <View class="flex-row flex-wrap items-center justify-between gap-2 border-b border-line px-2.5 py-1.5">
                <SearchField
                  testid={`doc-base-embed-filter-${props.block.id}`}
                  value={filterText()}
                  onInput={(v) => filterText.set(v)}
                  placeholder={t("web.note.base.filterPlaceholder")}
                  label={t("web.note.base.filterPlaceholder")}
                  class="w-44"
                />
                <View class="flex-row items-center gap-1.5">
                  <Text class="text-2xs text-muted tabular-nums">{t("web.note.base.rowsCount", { n: processedRows().length })}</Text>
                  <If when={processedRows().length > 6}>
                    <Button
                      size="compact"
                      tone="quiet"
                      testID={`doc-base-embed-rows-toggle-${props.block.id}`}
                      onPress={() => showAllRows.set(!untracked(showAllRows))}
                    >
                      {showAllRows() ? t("web.note.doc.baseRowsLimit", { n: 6 }) : t("web.note.doc.baseRowsAll")}
                    </Button>
                  </If>
                </View>
              </View>
              <View class="min-w-0 bg-page">
                <Scroll horizontal scrollbar={false} class="w-full" contentClass="min-w-full flex-row">
                  <View class="min-w-full flex-1">
                    <View class="w-full flex-row items-center gap-2 border-b border-line bg-side px-2.5 py-1.5">
                      <If when={hasAnyLinkedPin()}>
                        <View class="w-16 shrink-0">
                          <Text class="font-mono text-2xs font-semibold text-faint">#</Text>
                        </View>
                      </If>
                      <Each of={visibleCols()} key={(col) => col.id}>
                        {(col) => {
                          const activeSort = () => (sortState()?.colId === col().id ? sortState() : undefined);
                          return (
                            <View
                              role="button"
                              testID={`doc-base-embed-col-${props.block.id}-${col().id}`}
                              onPress={() => toggleSort(col().id)}
                              class="shrink-0 min-w-0 flex-row items-center gap-1 overflow-hidden rounded-xs py-0.5 hover:bg-hover"
                              style={{ width: colWidth(col()) }}
                            >
                              <Text class="min-w-0 flex-1 truncate text-2xs font-semibold text-muted">{col().name}</Text>
                              <If when={activeSort()}>{(s) => <Text class="font-mono text-2xs text-accent">{s().desc ? "↓" : "↑"}</Text>}</If>
                            </View>
                          );
                        }}
                      </Each>
                    </View>
                    <Scroll class="max-h-96" contentClass="min-w-full">
                      <Each of={displayedRows()} key={(row) => row.id}>
                        {(row) => {
                          const linked = () => linkedRefOfRow(row());
                          const isHighlighted = () => props.highlightedRowId === row().id;
                          const pinVisual = () => {
                            const ref = linked();
                            return ref ? severityVisualOf(ref.annotation.severity) : undefined;
                          };
                          const pinResolved = () => linked()?.annotation.status === "resolved";
                          return (
                            <Pressable
                              role="button"
                              testID={`doc-base-embed-row-${props.block.id}-${row().id}`}
                              accessibilityState={{ selected: isHighlighted() }}
                              onPress={() => props.onSelectReviewRow?.(row().id, linked())}
                              class={`relative flex-row items-center gap-2 border-t border-line px-2.5 py-1.5 ${isHighlighted() ? "bg-selected" : "hover:bg-hover"}`}
                            >
                              <If when={isHighlighted()}>
                                <View class="pointer-events-none absolute top-0 bottom-0 left-0 w-0.5 bg-focus" />
                              </If>
                              <If when={hasAnyLinkedPin()}>
                                <View class="w-16 shrink-0 flex-row items-center">
                                  <If when={linked()} else={<Text class="font-mono text-2xs text-faint">—</Text>}>
                                    {(ref) => (
                                      <View
                                        testID={`doc-base-embed-pin-${row().id}`}
                                        class={`h-5 flex-row items-center gap-1 rounded-full px-1.5 ${
                                          pinResolved() ? "bg-leaf" : (pinVisual()?.badgeBgClass ?? "bg-accent")
                                        }`}
                                      >
                                        <Text
                                          class={`text-2xs font-bold tabular-nums ${
                                            pinResolved() ? "text-paper" : (pinVisual()?.badgeTextClass ?? "text-paper")
                                          }`}
                                        >
                                          {t("web.note.annotation.jumpToPin", { n: ref().annotation.number })}
                                        </Text>
                                      </View>
                                    )}
                                  </If>
                                </View>
                              </If>
                              <Each of={visibleCols()} key={(col) => col.id}>
                                {(col) => (
                                  <View class="shrink-0 min-w-0 overflow-hidden" style={{ width: colWidth(col()) }}>
                                    {renderBaseEmbedCell(col(), row().cells[col().id], row(), {
                                      baseNoteId: props.block.noteId,
                                      notes: props.notes,
                                      issues: props.issues ?? [],
                                      runningKey: runningKey(),
                                      onOpenIssue: props.onOpenIssue,
                                      onRunAgentRow: runAgentRow,
                                      onOpenMediaRow: (rId) => lightboxRowId.set(rId),
                                    })}
                                  </View>
                                )}
                              </Each>
                            </Pressable>
                          );
                        }}
                      </Each>
                    </Scroll>
                  </View>
                </Scroll>
              </View>
              <VisualReviewLightbox
                rows={processedRows()}
                columns={visibleCols()}
                rowIndex={lightboxRowIdx()}
                noteId={props.block.noteId}
                annotationsByRowId={annotationsByRowId()}
                issues={props.issues}
                onRowIndex={(nextIdx) => {
                  if (nextIdx === undefined) {
                    lightboxRowId.set(undefined);
                    return;
                  }
                  const targetRow = processedRows().at(nextIdx);
                  if (targetRow) lightboxRowId.set(targetRow.id);
                }}
                onOpenIssue={props.onOpenIssue}
              />
            </View>
          );
        }}
      </If>
    </BlockFrame>
  );
}
