import { computed, effect, nativeModule, signal, Text, untracked, View } from "nsh";
import { Editor, Input, Popover } from "nsh/base";
import { z } from "zod";

import { t } from "@vibevalley/i18n";
import type { BaseColumn, BaseRow, DocBlock } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Chart } from "../../../design/code/Chart";
import { Diagram, type DiagramNodePressEvent } from "../../../design/code/Diagram";
import { TextInput } from "../../../design/Field";
import { useDesignHost } from "../../../design/host";
import { IconButton } from "../../../design/IconButton";
import { RichPreviewModal, type RichPreviewPayload } from "../../../design/RichPreviewModal";
import { ready, useQuery } from "../../../infra/query";
import { VdpAnchor } from "../../../infra/vdpProbe";
import { useNotes } from "../NoteCard";
import { noteBaseQuery } from "../store";
import { baseCellAsText } from "../views/baseModel";
import { buildChartSpecJson, updateKpiItem } from "./docOps";

type KpiBlockData = Extract<DocBlock, { type: "kpi" }>;
type ChartBlockData = Extract<DocBlock, { type: "chart" }>;
type DiagramBlockData = Extract<DocBlock, { type: "diagram" }>;

const CHART_KINDS = ["bar", "line", "area"] as const;
const KPI_TONE_OPTIONS = ["good", "warn", "bad", "neutral"] as const;

const DiagramPreviewCheckSchema = z.object({
  ok: z.boolean(),
  error: z.string().optional(),
});

interface RichPreviewNative {
  readonly renderDiagramPreview?: ((source: string, dark: boolean) => string) | undefined;
}

let cachedRichPreviewNative: RichPreviewNative | undefined;
let richPreviewNativeLoaded = false;

function getRichPreviewNative(): RichPreviewNative | undefined {
  if (richPreviewNativeLoaded) return cachedRichPreviewNative;
  richPreviewNativeLoaded = true;
  try {
    cachedRichPreviewNative = nativeModule<RichPreviewNative>("vibevalley/rich");
  } catch {
    cachedRichPreviewNative = undefined;
  }
  return cachedRichPreviewNative;
}

/** Parses pasted CSV or TSV text into chart category labels and numeric series. */
export function parseChartCsvTsv(raw: string):
  | {
      readonly labels: string[];
      readonly series: Array<{ readonly name: string; readonly data: number[] }>;
    }
  | undefined {
  const lines = raw
    .split(/\r?\n/u)
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
  if (lines.length === 0) return undefined;

  const delim = lines.some((l) => l.includes("\t")) ? "\t" : ",";
  const splitLine = (line: string) => line.split(delim).map((cell) => cell.trim());
  const rows = lines.map(splitLine).filter((r) => r.length >= 2);
  if (rows.length === 0) return undefined;

  const firstRow = rows[0] ?? [];
  const firstRowHasNumericData = firstRow.slice(1).every((cell) => cell !== "" && Number.isFinite(Number(cell)));
  const hasHeader = rows.length >= 2 && !firstRowHasNumericData;
  const dataRows = hasHeader ? rows.slice(1) : rows;
  if (dataRows.length === 0) return undefined;

  const colCount = Math.max(...rows.map((r) => r.length));
  const labels = dataRows.map((r, idx) => r[0] || `Item ${idx + 1}`);
  const series: Array<{ readonly name: string; readonly data: number[] }> = [];
  for (let col = 1; col < colCount; col += 1) {
    const name = hasHeader ? firstRow[col] || `Series ${col}` : `Series ${col}`;
    const data = dataRows.map((r) => {
      const parsed = Number(r[col] ?? "");
      return Number.isFinite(parsed) ? parsed : 0;
    });
    series.push({ name, data });
  }
  return series.length > 0 ? { labels, series } : undefined;
}

/** Aggregates a Base view's rows by category column into chart labels and series (counts + numeric columns). */
export function aggregateBaseRowsToChart(
  columns: readonly BaseColumn[],
  rows: readonly BaseRow[],
): { readonly labels: string[]; readonly series: Array<{ readonly name: string; readonly data: number[] }> } | undefined {
  if (rows.length === 0 || columns.length === 0) return undefined;
  const labelCol = columns.find((c) => c.kind === "select" || c.kind === "text") ?? columns[0];
  if (labelCol === undefined) return undefined;
  const numericCols = columns.filter((c) => c.id !== labelCol.id && c.kind === "number");

  const order: string[] = [];
  const counts = new Map<string, number>();
  const sums = new Map<string, number[]>();

  for (const row of rows) {
    const rawLabel = baseCellAsText(row.cells[labelCol.id]).trim() || "—";
    if (!counts.has(rawLabel)) {
      order.push(rawLabel);
      counts.set(rawLabel, 0);
      sums.set(
        rawLabel,
        numericCols.map(() => 0),
      );
    }
    counts.set(rawLabel, (counts.get(rawLabel) ?? 0) + 1);
    const acc = sums.get(rawLabel);
    if (acc) {
      numericCols.forEach((col, i) => {
        const val = Number(baseCellAsText(row.cells[col.id]));
        if (Number.isFinite(val)) {
          acc[i] = (acc[i] ?? 0) + val;
        }
      });
    }
  }

  if (order.length === 0) return undefined;
  if (numericCols.length > 0) {
    return {
      labels: order,
      series: numericCols.map((col, i) => ({
        name: col.name,
        data: order.map((k) => Number((sums.get(k)?.[i] ?? 0).toFixed(2))),
      })),
    };
  }
  return {
    labels: order,
    series: [{ name: labelCol.name, data: order.map((k) => counts.get(k) ?? 0) }],
  };
}

function kpiToneLook(tone: string | undefined): { readonly bg: string; readonly text: string } {
  switch (tone) {
    case "ok":
    case "good":
      return { bg: "bg-ok-soft", text: "text-ok-ink" };
    case "bad":
    case "danger":
      return { bg: "bg-bad-soft", text: "text-berry" };
    case "warn":
      return { bg: "bg-warn-soft", text: "text-warn-ink" };
    case "info":
      return { bg: "bg-selected", text: "text-accent" };
    default:
      return { bg: "bg-page", text: "text-muted" };
  }
}

function chartKindLabel(kind: string): string {
  switch (kind) {
    case "line":
      return t("web.note.doc.chartKindLine");
    case "area":
      return t("web.note.doc.chartKindArea");
    default:
      return t("web.note.doc.chartKindBar");
  }
}

export function KpiBlockView(props: { readonly block: KpiBlockData; readonly onUpdate: (next: KpiBlockData) => void }) {
  const gridClass = () => {
    const len = props.block.items.length;
    if (len <= 1) return "grid grid-cols-1 gap-2.5";
    if (len === 2 || len === 4) return "grid grid-cols-1 gap-2.5 sm:grid-cols-2";
    return "grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3";
  };

  return (
    <View testID={`doc-kpi-${props.block.id}`} class="relative min-w-0 py-1">
      <View class={gridClass()}>
        <Each of={props.block.items} key={(_, idx) => String(idx)}>
          {(item, idx) => {
            const deltaLook = () => kpiToneLook(item().tone);
            return (
              <View class="min-w-0 gap-1 overflow-hidden rounded-md border border-line bg-side p-2.5">
                <Input
                  value={item().label}
                  placeholder={t("web.note.doc.titleOptional")}
                  multiline
                  scrollbar={false}
                  submitBehavior="submit"
                  onChange={(e) => props.onUpdate({ ...props.block, items: updateKpiItem(props.block.items, idx(), { label: e.value }) })}
                  class="min-w-0 w-full bg-transparent px-0 py-0 text-2xs font-medium text-muted placeholder:text-faint"
                />
                <View class="min-w-0 max-w-full flex-row flex-wrap items-baseline gap-1.5">
                  <Input
                    value={item().value}
                    placeholder="0"
                    multiline
                    scrollbar={false}
                    submitBehavior="submit"
                    onChange={(e) => props.onUpdate({ ...props.block, items: updateKpiItem(props.block.items, idx(), { value: e.value }) })}
                    class="min-w-12 shrink-0 bg-transparent px-0 py-0 text-xl font-semibold text-ink tabular-nums placeholder:text-faint"
                  />
                  <Popover
                    placement="bottom"
                    align="end"
                    offset={4}
                    popupClass="w-56 gap-2 rounded-lg border border-line bg-elevated p-2.5 shadow-float"
                    trigger={
                      <View
                        role="button"
                        testID={`doc-kpi-delta-${props.block.id}-${idx()}`}
                        class={`min-w-0 max-w-full shrink rounded-xs px-1.5 py-0.5 hover:opacity-85 ${deltaLook().bg}`}
                      >
                        <Text class={`text-2xs font-medium tabular-nums ${deltaLook().text}`}>{item().delta || "+0%"}</Text>
                      </View>
                    }
                  >
                    <TextInput
                      value={item().delta ?? ""}
                      placeholder="+0%"
                      onInput={(v) => props.onUpdate({ ...props.block, items: updateKpiItem(props.block.items, idx(), { delta: v || undefined }) })}
                    />
                    <View class="flex-row flex-wrap gap-1">
                      <Each of={KPI_TONE_OPTIONS} key={(toneKey) => toneKey}>
                        {(toneKey) => (
                          <Button
                            size="compact"
                            tone={(item().tone ?? "neutral") === toneKey() ? "primary" : "quiet"}
                            onPress={() => props.onUpdate({ ...props.block, items: updateKpiItem(props.block.items, idx(), { tone: toneKey() }) })}
                          >
                            {toneKey()}
                          </Button>
                        )}
                      </Each>
                    </View>
                    <If when={props.block.items.length > 1}>
                      <Button
                        size="compact"
                        tone="quiet"
                        icon="delete"
                        onPress={() =>
                          props.onUpdate({
                            ...props.block,
                            items: props.block.items.filter((_, i) => i !== idx()),
                          })
                        }
                      >
                        {t("web.note.page.delete")}
                      </Button>
                    </If>
                  </Popover>
                </View>
              </View>
            );
          }}
        </Each>
      </View>
    </View>
  );
}

export function ChartBlockView(props: { readonly block: ChartBlockData; readonly onUpdate: (next: ChartBlockData) => void }) {
  const editing = signal(false);
  const preview = signal<RichPreviewPayload | undefined>(undefined);
  const csvDraft = signal("");
  const boundBaseId = signal<string>("");
  const notesQuery = useNotes(() => ({ noteType: "base" }));
  const baseNotes = computed(() => ready(notesQuery, []).filter((n) => n.noteType === "base"));
  const baseSnapQuery = useQuery(() => noteBaseQuery({ id: boundBaseId() }), {
    enabled: () => editing() && boundBaseId() !== "",
  });
  const baseSnap = computed(() => ready(baseSnapQuery, undefined));
  const specJson = computed(() => buildChartSpecJson(props.block));

  const openModal = () => {
    preview.set({
      kind: "chart",
      spec: specJson(),
      title: props.block.title,
      chartKind: props.block.kind,
      labels: props.block.labels,
      series: props.block.series,
    });
  };

  const applyCsvPaste = () => {
    const parsed = parseChartCsvTsv(csvDraft());
    if (!parsed) return;
    props.onUpdate({
      ...props.block,
      labels: parsed.labels,
      series: parsed.series,
    });
    csvDraft.set("");
  };

  const updateCell = (seriesIdx: number, labelIdx: number, rawVal: string) => {
    const num = Number(rawVal);
    const val = Number.isFinite(num) ? num : 0;
    props.onUpdate({
      ...props.block,
      series: props.block.series.map((s, si) =>
        si === seriesIdx
          ? {
              ...s,
              data: props.block.labels.map((_, li) => (li === labelIdx ? val : (s.data[li] ?? 0))),
            }
          : s,
      ),
    });
  };

  const updateSeriesName = (seriesIdx: number, name: string) => {
    props.onUpdate({
      ...props.block,
      series: props.block.series.map((s, si) => (si === seriesIdx ? { ...s, name } : s)),
    });
  };

  const addSeries = () => {
    const nextIdx = props.block.series.length + 1;
    props.onUpdate({
      ...props.block,
      series: [
        ...props.block.series,
        {
          name: `Series ${nextIdx}`,
          data: props.block.labels.map(() => 0),
        },
      ],
    });
  };

  const removeSeries = (seriesIdx: number) => {
    if (props.block.series.length <= 1) return;
    props.onUpdate({
      ...props.block,
      series: props.block.series.filter((_, si) => si !== seriesIdx),
    });
  };

  const syncFromBase = (noteIdValue: string) => {
    boundBaseId.set(noteIdValue);
  };

  effect(() => {
    const snap = baseSnap();
    const id = boundBaseId();
    if (!editing() || !snap || id === "") return;
    const agg = aggregateBaseRowsToChart(snap.columns, snap.rows);
    if (!agg) return;
    const prev = untracked(() => props.block);
    const sameLabels = prev.labels.length === agg.labels.length && prev.labels.every((l, i) => l === agg.labels[i]);
    const sameSeries =
      prev.series.length === agg.series.length &&
      prev.series.every((s, i) => s.name === agg.series[i]?.name && s.data.every((v, j) => v === agg.series[i]?.data[j]));
    if (!sameLabels || !sameSeries) {
      props.onUpdate({ ...prev, labels: agg.labels, series: agg.series });
    }
  });

  return (
    <View testID={`doc-chart-${props.block.id}`} class="group relative min-w-0 gap-1.5 rounded-lg border border-line bg-side p-2.5">
      <VdpAnchor testId={`doc-chart-${props.block.id}`} role="figure" />
      <View class="min-w-0 flex-row items-center justify-between gap-2 pr-44">
        <Input
          testID={`doc-chart-title-${props.block.id}`}
          value={props.block.title ?? ""}
          placeholder={t("web.note.doc.titleOptional")}
          submitBehavior="submit"
          onChange={(e) => props.onUpdate({ ...props.block, title: e.value.trim() ? e.value : undefined })}
          class="min-w-0 flex-1 bg-transparent px-1 py-0.5 text-xs font-semibold text-ink placeholder:text-faint"
        />
      </View>
      <View class="absolute top-2 right-2 z-10 flex-row items-center gap-1 rounded-md border border-line bg-elevated px-1 py-0.5 opacity-0 shadow-float group-hover:opacity-100 focus-within:opacity-100">
        <IconButton icon="enlarge" size={14} label={t("web.base.rich.expand")} onClick={openModal} testid={`doc-chart-expand-${props.block.id}`} />
        <IconButton
          icon="edit"
          size={14}
          label={t("web.note.doc.chartTabTable")}
          onClick={() => editing.set(!editing())}
          testid={`doc-chart-edit-${props.block.id}`}
        />
      </View>

      <Chart spec={specJson()} title={props.block.title} showTitle={false} class="my-0" />

      <If when={editing()}>
        <View testID={`doc-chart-editor-${props.block.id}`} class="gap-2.5 border-t border-line pt-2.5">
          <View class="flex-row items-center gap-1">
            <Each of={CHART_KINDS} key={(kind) => kind}>
              {(kind) => (
                <Button
                  size="compact"
                  tone={props.block.kind === kind() ? "primary" : "quiet"}
                  testID={`doc-chart-kind-${props.block.id}-${kind()}`}
                  onPress={() => props.onUpdate({ ...props.block, kind: kind() })}
                >
                  {chartKindLabel(kind())}
                </Button>
              )}
            </Each>
          </View>
          <View class="flex-row flex-wrap items-center gap-2">
            <Text class="text-2xs font-medium text-muted">{t("web.note.doc.chartLabels")}</Text>
            <View class="min-w-48 flex-1">
              <TextInput
                value={props.block.labels.join(", ")}
                placeholder="W1, W2, W3"
                onInput={(v) => {
                  const nextLabels = v
                    .split(",")
                    .map((s) => s.trim())
                    .filter(Boolean);
                  props.onUpdate({
                    ...props.block,
                    labels: nextLabels,
                    series: props.block.series.map((s) => ({
                      ...s,
                      data: nextLabels.map((_, idx) => s.data[idx] ?? 0),
                    })),
                  });
                }}
              />
            </View>
            <Button size="compact" tone="quiet" icon="add" testID={`doc-chart-add-series-${props.block.id}`} onPress={addSeries}>
              {t("web.note.doc.chartAddSeries")}
            </Button>
          </View>

          <View class="overflow-hidden rounded-md border border-line bg-page">
            <View class="flex-row items-center border-b border-line bg-side px-2 py-1">
              <Text class="w-28 shrink-0 text-2xs font-semibold text-muted">{t("web.note.doc.chartSeriesName")}</Text>
              <Each of={props.block.labels} key={(_, idx) => String(idx)}>
                {(label) => <Text class="w-16 shrink-0 truncate px-1 text-right text-2xs font-semibold text-muted">{label()}</Text>}
              </Each>
            </View>
            <Each of={props.block.series} key={(_, sIdx) => String(sIdx)}>
              {(series, sIdx) => (
                <View class="flex-row items-center border-t border-line px-2 py-1">
                  <View class="w-28 shrink-0 pr-1">
                    <Input
                      value={series().name}
                      submitBehavior="submit"
                      onChange={(e) => updateSeriesName(sIdx(), e.value)}
                      class="w-full rounded-xs border border-line bg-page px-1.5 py-0.5 text-2xs text-ink"
                    />
                  </View>
                  <Each of={props.block.labels} key={(_, lIdx) => String(lIdx)}>
                    {(_, lIdx) => (
                      <View class="w-16 shrink-0 px-0.5">
                        <Input
                          value={String(series().data[lIdx()] ?? 0)}
                          submitBehavior="submit"
                          onChange={(e) => updateCell(sIdx(), lIdx(), e.value)}
                          class="w-full rounded-xs border border-line bg-page px-1 py-0.5 text-right font-mono text-2xs text-ink tabular-nums"
                        />
                      </View>
                    )}
                  </Each>
                  <If when={props.block.series.length > 1}>
                    <IconButton
                      icon="delete"
                      size={12}
                      label={t("web.note.page.delete")}
                      onClick={() => removeSeries(sIdx())}
                      testid={`doc-chart-del-series-${props.block.id}-${sIdx()}`}
                    />
                  </If>
                </View>
              )}
            </Each>
          </View>

          <View class="flex-row items-start gap-2">
            <View class="min-w-0 flex-1">
              <Editor
                value={csvDraft()}
                language="plaintext"
                placeholder={t("web.note.doc.chartPasteCsv")}
                minRows={2}
                maxRows={4}
                lineNumbers={false}
                folding={false}
                scrollBeyondLastLine={false}
                onChange={(e) => csvDraft.set(e.value)}
                class="w-full rounded-sm border border-line bg-page"
              />
            </View>
            <Button size="compact" tone="primary" testID={`doc-chart-apply-csv-${props.block.id}`} onPress={applyCsvPaste}>
              {t("web.note.doc.chartPasteCsv")}
            </Button>
          </View>

          <View class="flex-row flex-wrap items-center gap-1.5">
            <Text class="text-2xs font-medium text-muted">{t("web.note.doc.chartBindBase")}</Text>
            <If when={baseNotes().length > 0} else={<Text class="text-2xs text-faint">{t("web.note.doc.chartNoBase")}</Text>}>
              <Each of={baseNotes()} key={(n) => n.id}>
                {(n) => (
                  <Button
                    size="compact"
                    tone={boundBaseId() === n().id ? "primary" : "quiet"}
                    onPress={() => syncFromBase(boundBaseId() === n().id ? "" : n().id)}
                  >
                    {n().title || n().id}
                  </Button>
                )}
              </Each>
            </If>
          </View>
        </View>
      </If>

      <RichPreviewModal payload={preview()} onClose={() => preview.set(undefined)} minZoom={25} maxZoom={400} />
    </View>
  );
}

export function DiagramBlockView(props: { readonly block: DiagramBlockData; readonly onUpdate: (next: DiagramBlockData) => void }) {
  const host = useDesignHost();
  const editing = signal(false);
  const preview = signal<RichPreviewPayload | undefined>(undefined);
  const lastValidSource = signal(untracked(() => props.block.source));
  const previewError = signal<string | undefined>(undefined);

  const titleText = computed(() => {
    const raw = props.block.title?.trim();
    return raw ? raw : undefined;
  });

  effect(() => {
    const src = props.block.source;
    const mod = getRichPreviewNative();
    if (!mod?.renderDiagramPreview) {
      lastValidSource.set(src);
      previewError.set(undefined);
      return;
    }
    try {
      const parsed = DiagramPreviewCheckSchema.safeParse(JSON.parse(mod.renderDiagramPreview(src, false)));
      if (parsed.success && parsed.data.ok) {
        lastValidSource.set(src);
        previewError.set(undefined);
      } else if (parsed.success) {
        previewError.set(parsed.data.error ?? t("web.note.doc.diagramPreviewError"));
      }
    } catch {
      lastValidSource.set(src);
      previewError.set(undefined);
    }
  });

  const openModal = () => preview.set({ kind: "mermaid", source: props.block.source, title: titleText() });

  const handleNodePress = (ev: DiagramNodePressEvent) => {
    if (ev.linkKind === "issue" && ev.linkTarget) {
      host.navigate(`/issues/${ev.linkTarget}`);
      return;
    }
    if (ev.linkKind === "note" && ev.linkTarget) {
      host.navigate(`/notes/${ev.linkTarget}`);
      return;
    }
    if (ev.linkKind === "url" && ev.linkTarget) {
      void host.openExternal(ev.linkTarget);
      return;
    }
    openModal();
  };

  return (
    <View testID={`doc-diagram-${props.block.id}`} class="group relative min-w-0 gap-1.5 py-0.5">
      <VdpAnchor testId={`doc-diagram-${props.block.id}`} role="figure" />
      <If when={titleText()}>{(title) => <Text class="truncate pr-20 text-xs font-medium text-muted">{title()}</Text>}</If>
      <View class="absolute top-0.5 right-0.5 z-10 flex-row items-center gap-1 rounded-md border border-line bg-elevated px-1 py-0.5 opacity-0 shadow-float group-hover:opacity-100 focus-within:opacity-100">
        <IconButton icon="enlarge" size={14} label={t("web.base.rich.expand")} onClick={openModal} testid={`doc-diagram-expand-${props.block.id}`} />
        <IconButton
          icon="edit"
          size={14}
          label={t("web.note.doc.diagramEditSplit")}
          onClick={() => editing.set(!editing())}
          testid={`doc-diagram-edit-${props.block.id}`}
        />
      </View>

      <If when={editing()} else={<Diagram source={props.block.source} interactive onPress={openModal} onNodePress={handleNodePress} class="my-0" />}>
        <View testID={`doc-diagram-split-${props.block.id}`} class="gap-2 rounded-lg border border-line bg-side p-2.5">
          <View class="flex-row items-center justify-between gap-2">
            <View class="min-w-0 flex-1">
              <TextInput
                value={props.block.title ?? ""}
                placeholder={t("web.note.doc.titleOptional")}
                onInput={(v) => props.onUpdate({ ...props.block, title: v || undefined })}
              />
            </View>
            <Button size="compact" tone="quiet" onPress={() => editing.set(false)}>
              {t("web.base.lightbox.close")}
            </Button>
          </View>
          <View class="flex-row flex-wrap gap-2.5">
            <View class="min-w-60 flex-1 gap-1.5">
              <Editor
                testID={`doc-diagram-editor-${props.block.id}`}
                value={props.block.source}
                language="markdown"
                placeholder="flowchart LR..."
                minRows={6}
                maxRows={16}
                lineNumbers={false}
                folding={false}
                scrollBeyondLastLine={false}
                softWrap
                onChange={(e) => props.onUpdate({ ...props.block, source: e.value })}
                class="w-full rounded-sm border border-line bg-page"
              />
              <If when={previewError()}>
                {(err) => (
                  <Text testID={`doc-diagram-preview-error-${props.block.id}`} class="rounded-sm bg-bad-soft px-2 py-1 text-2xs text-berry">
                    {`${t("web.note.doc.diagramPreviewError")}: ${err()}`}
                  </Text>
                )}
              </If>
            </View>
            <View class={`min-w-60 flex-1 rounded-md border border-line bg-page p-2 ${previewError() ? "opacity-50" : "opacity-100"}`}>
              <Diagram
                source={previewError() ? lastValidSource() : props.block.source}
                interactive
                onPress={openModal}
                onNodePress={handleNodePress}
                class="my-0"
              />
            </View>
          </View>
        </View>
      </If>

      <RichPreviewModal payload={preview()} onClose={() => preview.set(undefined)} minZoom={25} maxZoom={400} />
    </View>
  );
}
