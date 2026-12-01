import { Clipboard, colorScheme, computed, effect, PanResponder, Scroll, signal, Text, untracked, View, windowSize } from "nsh";
import { Dialog as Base } from "nsh/base";

import { t } from "@vibevalley/i18n";

import { Button } from "./Button";
import { Chart } from "./code/Chart";
import { CodeBlock } from "./code/CodeBlock";
import { Diagram } from "./code/Diagram";
import { dialogDimensions, useModalOverlay } from "./Dialog";
import { useDesignHost } from "./host";
import { IconButton } from "./IconButton";
import { asDesignJsonObject, designJsonArr, parseDesignJsonObject } from "./json";
import { fadeAnimation } from "./motion";
import { Segmented } from "./Segmented";
import { Bubble } from "./Tip";

export interface ChartPreviewSeries {
  readonly name: string;
  readonly data: readonly number[];
}

export type RichPreviewPayload =
  | {
      readonly kind: "mermaid";
      readonly source: string;
      readonly title?: string | undefined;
    }
  | {
      readonly kind: "chart";
      readonly spec: string;
      readonly title?: string | undefined;
      readonly chartKind?: string | undefined;
      readonly labels?: readonly string[] | undefined;
      readonly series?: readonly ChartPreviewSeries[] | undefined;
    };

type RichPreviewMode = "diagram" | "source";

const DEFAULT_ZOOM_MIN = 50;
const DEFAULT_ZOOM_MAX = 200;
const ZOOM_STEP = 25;
const ZOOM_DEFAULT = 100;

function escapeCsvCell(value: string): string {
  if (/[",\n\r]/u.test(value)) {
    return `"${value.replaceAll('"', '""')}"`;
  }
  return value;
}

function formatChartCsv(labels: readonly string[], series: readonly ChartPreviewSeries[]): string {
  const header = ["Category", ...series.map((s) => s.name)].map(escapeCsvCell).join(",");
  const rows = labels.map((label, idx) => [label, ...series.map((s) => String(s.data[idx] ?? ""))].map(escapeCsvCell).join(","));
  return [header, ...rows].join("\n");
}

function parseChartTableFallback(
  item: Extract<RichPreviewPayload, { kind: "chart" }>,
  nativeTableFn?: (spec: string) => { readonly labels: readonly string[]; readonly series: readonly ChartPreviewSeries[] } | null,
): {
  readonly labels: readonly string[];
  readonly series: readonly ChartPreviewSeries[];
} {
  if (item.labels && item.series) {
    return { labels: item.labels, series: item.series };
  }
  const nativeTable = nativeTableFn?.(item.spec);
  if (nativeTable) {
    return { labels: nativeTable.labels, series: nativeTable.series };
  }
  const raw = parseDesignJsonObject(item.spec);
  if (!raw) return { labels: [], series: [] };
  const categories = designJsonArr(raw, "categories") ?? [];
  const labels = categories.filter((v): v is string | number => typeof v === "string" || typeof v === "number").map(String);
  const rawSeries = designJsonArr(raw, "series") ?? [];
  const series: ChartPreviewSeries[] = rawSeries.flatMap((entry, idx) => {
    const obj = asDesignJsonObject(entry);
    if (!obj) return [];
    const nameVal = obj.name;
    const name = typeof nameVal === "string" || typeof nameVal === "number" ? String(nameVal) : `Series ${idx + 1}`;
    const dataRaw = designJsonArr(obj, "data") ?? [];
    const data = dataRaw.map((n) => (typeof n === "number" && Number.isFinite(n) ? n : 0));
    return [{ name, data }];
  });
  return { labels, series };
}

function ChartTableView(props: { readonly chart: Extract<RichPreviewPayload, { kind: "chart" }> }) {
  const host = useDesignHost();
  const table = computed(() => parseChartTableFallback(props.chart, host.rich()?.chartTableData));
  return (
    <View>
      <View class="flex-row border-b border-line bg-side px-3 py-2">
        <Text class="w-40 shrink-0 text-xs font-semibold text-ink">{t("web.note.doc.chartLabels")}</Text>
        <Each of={table().series} key={(s, idx) => `${s.name}-${idx}`}>
          {(s) => <Text class="w-28 shrink-0 text-right text-xs font-semibold text-ink">{s().name}</Text>}
        </Each>
      </View>
      <Each of={table().labels} key={(_, idx) => String(idx)}>
        {(label, rowIdx) => (
          <View class={`flex-row border-b border-line px-3 py-1.5 ${rowIdx() % 2 === 1 ? "bg-side" : "bg-page"}`}>
            <Text class="w-40 shrink-0 truncate text-xs text-ink">{label()}</Text>
            <Each of={table().series} key={(_, sIdx) => String(sIdx)}>
              {(s) => <Text class="w-28 shrink-0 text-right text-xs text-ink tabular-nums">{String(s().data[rowIdx()] ?? 0)}</Text>}
            </Each>
          </View>
        )}
      </Each>
    </View>
  );
}

export interface RichPreviewModalProps {
  payload: RichPreviewPayload | undefined;
  onClose: () => void;
  minZoom?: number | undefined;
  maxZoom?: number | undefined;
}

function RichPreviewProbe() {
  const host = useDesignHost();
  if (host.isProbeEnabled()) {
    host.useProbe({ testId: "rich-preview-modal", role: "dialog" });
  }
  return null;
}

/** Modal viewer for rich previews (Mermaid diagram + pan/zoom + SVG/PNG export, or Chart + table + SVG/PNG/CSV export). */
export function RichPreviewModal(props: RichPreviewModalProps) {
  const designHost = useDesignHost();
  useModalOverlay(() => props.payload !== undefined);
  const mode = signal<RichPreviewMode>("diagram");
  const minZoom = () => Math.max(10, props.minZoom ?? DEFAULT_ZOOM_MIN);
  const maxZoom = () => Math.max(minZoom(), props.maxZoom ?? DEFAULT_ZOOM_MAX);
  const zoom = signal(ZOOM_DEFAULT);
  const pan = signal<{ readonly x: number; readonly y: number }>({ x: 0, y: 0 });
  const viewportSize = signal<{ readonly width: number; readonly height: number }>({ width: 800, height: 520 });
  // The drawn diagram at the current zoom; the first layout after opening fits it to the window.
  let diagramBox: { readonly width: number; readonly height: number } | undefined;
  let viewportMeasured = false;
  let fitOnLayout = true;
  const fitOnceLaidOut = () => {
    if (!fitOnLayout || !viewportMeasured || diagramBox === undefined || diagramBox.height <= 0) return;
    fitOnLayout = false;
    fitView();
  };
  const copied = signal(false);
  const statusNotice = signal<string | undefined>(undefined);
  let copySeq = 0;
  let panAnchor = { x: 0, y: 0 };

  effect(() => {
    const _current = props.payload;
    void _current;
    mode.set("diagram");
    zoom.set(ZOOM_DEFAULT);
    pan.set({ x: 0, y: 0 });
    diagramBox = undefined;
    viewportMeasured = false;
    fitOnLayout = true;
    copied.set(false);
    statusNotice.set(undefined);
  });

  const dims = computed(() => dialogDimensions("xl", "fixed", windowSize()));
  const clampZoom = (next: number) => Math.max(minZoom(), Math.min(maxZoom(), Math.round(next)));
  const maxDiagramWidth = computed(() => Math.max(240, Math.round((dims().width - 64) * (zoom() / 100))));
  const canZoomOut = computed(() => zoom() > minZoom());
  const canZoomIn = computed(() => zoom() < maxZoom());
  const zoomLabel = computed(() => `${zoom()}%`);

  const zoomOut = () => zoom.set(clampZoom(zoom() - ZOOM_STEP));
  const zoomIn = () => zoom.set(clampZoom(zoom() + ZOOM_STEP));
  const zoomReset = () => {
    zoom.set(ZOOM_DEFAULT);
    pan.set({ x: 0, y: 0 });
  };
  /** The whole diagram in the window: at most the full width (100%), smaller when it is taller than the window. */
  const fitView = () => {
    const vp = untracked(viewportSize);
    const box = diagramBox;
    const current = untracked(zoom);
    const ratio = box && box.width > 0 && box.height > 0 ? Math.min((vp.width - 40) / box.width, (vp.height - 40) / box.height) : 1;
    zoom.set(clampZoom(Math.min(ZOOM_DEFAULT, current * ratio)));
    pan.set({ x: 0, y: 0 });
  };

  const panResponder = PanResponder.create({
    onStartShouldSetPanResponder: () => mode() === "diagram" && props.payload?.kind === "mermaid",
    onMoveShouldSetPanResponder: (_e, g) => mode() === "diagram" && props.payload?.kind === "mermaid" && (Math.abs(g.dx) > 2 || Math.abs(g.dy) > 2),
    onPanResponderGrant: () => {
      panAnchor = pan();
    },
    onPanResponderMove: (_e, g) => {
      pan.set({ x: Math.round(panAnchor.x + g.dx), y: Math.round(panAnchor.y + g.dy) });
    },
  });

  const writeClipboardWithFeedback = (content: string, notice?: string) => {
    void Clipboard.writeText(content).then(
      () => {
        const seq = ++copySeq;
        copied.set(true);
        statusNotice.set(notice ?? t("web.base.rich.copied"));
        setTimeout(() => {
          if (copySeq === seq) {
            copied.set(false);
            statusNotice.set(undefined);
          }
        }, 1500);
      },
      () => undefined,
    );
  };

  const exportAsset = (item: RichPreviewPayload, format: "svg" | "png") => {
    const mod = designHost.rich();
    const isDark = colorScheme() === "dark";
    const includePng = format === "png";
    const result = item.kind === "chart" ? mod?.exportChart?.(item.spec, isDark, includePng) : mod?.exportDiagram?.(item.source, isDark, includePng);
    if (!result) {
      if (item.kind === "chart") writeClipboardWithFeedback(item.spec);
      else writeClipboardWithFeedback(item.source);
      return;
    }
    if (!result.ok) {
      statusNotice.set(result.error ?? undefined);
      return;
    }
    if (format === "png" && result.pngDataUrl) {
      writeClipboardWithFeedback(result.pngDataUrl, t("web.note.doc.chartExportPng"));
    } else if (result.svg) {
      writeClipboardWithFeedback(result.svg, format === "svg" ? t("web.note.doc.chartExportSvg") : t("web.base.rich.copied"));
    }
  };

  const headerTitle = (item: RichPreviewPayload) => {
    if (item.title && item.title.trim() !== "") return item.title;
    return item.kind === "chart" ? t("web.note.doc.chartTabChart") : t("web.base.rich.diagram");
  };

  return (
    <Base
      open={props.payload !== undefined}
      testID="rich-preview-modal"
      accessibilityLabel={props.payload ? headerTitle(props.payload) : t("web.base.rich.diagram")}
      animation={fadeAnimation()}
      onOpenChange={(e) => !e.open && props.onClose()}
      backdropClass="bg-scrim"
      class="mx-auto flex-col overflow-hidden rounded-lg border border-line bg-elevated shadow-float"
      style={dims()}
    >
      <If when={props.payload}>
        {(item) => (
          <>
            <RichPreviewProbe />
            <View class="min-h-12 shrink-0 flex-row flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2.5">
              <View class="min-w-0 flex-row items-center gap-3">
                <Text role="header" class="truncate text-base font-semibold text-ink">
                  {headerTitle(item())}
                </Text>
                <Segmented
                  testid="rich-preview-tab"
                  label={headerTitle(item())}
                  value={mode()}
                  onChange={(next) => mode.set(next)}
                  options={
                    item().kind === "chart"
                      ? [
                          { value: "diagram", label: t("web.note.doc.chartTabChart") },
                          { value: "source", label: t("web.note.doc.chartTabTable") },
                        ]
                      : [
                          { value: "diagram", label: t("web.base.rich.viewDiagram") },
                          { value: "source", label: t("web.base.rich.viewSource") },
                        ]
                  }
                />
              </View>
              <View class="shrink-0 flex-row items-center gap-1">
                <If when={statusNotice()}>
                  {(notice) => (
                    <Text testID="rich-preview-status" class="mr-1 rounded-xs bg-ok-soft px-1.5 py-0.5 text-2xs font-medium text-ok-ink">
                      {notice()}
                    </Text>
                  )}
                </If>
                <If when={mode() === "diagram" && item().kind === "mermaid"}>
                  <View class="mr-1 flex-row items-center gap-0.5 rounded-md border border-line bg-side p-0.5">
                    <IconButton
                      icon="minus"
                      size={12}
                      label={t("web.base.rich.zoomOut")}
                      disabled={!canZoomOut()}
                      onClick={zoomOut}
                      testid="rich-preview-zoom-out"
                    />
                    <View
                      role="button"
                      testID="rich-preview-zoom-reset"
                      accessibilityLabel={t("web.base.rich.zoomReset")}
                      tooltip={<Bubble text={t("web.base.rich.zoomReset")} />}
                      onPress={zoomReset}
                      class="h-7 min-w-12 items-center justify-center rounded-sm px-1.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                    >
                      <Text testID="rich-preview-zoom-label" class="text-xs font-medium text-ink tabular-nums">
                        {zoomLabel()}
                      </Text>
                    </View>
                    <IconButton icon="add" size={12} label={t("web.base.rich.zoomIn")} disabled={!canZoomIn()} onClick={zoomIn} testid="rich-preview-zoom-in" />
                    <Button size="compact" tone="quiet" testID="rich-preview-fit-view" onPress={fitView}>
                      {t("web.note.doc.diagramFitView")}
                    </Button>
                  </View>
                </If>
                <Button size="compact" tone="quiet" testID="rich-preview-export-svg" onPress={() => exportAsset(item(), "svg")}>
                  {t("web.note.doc.chartExportSvg")}
                </Button>
                <Button size="compact" tone="quiet" testID="rich-preview-export-png" onPress={() => exportAsset(item(), "png")}>
                  {t("web.note.doc.chartExportPng")}
                </Button>
                <If when={item().kind === "chart"}>
                  <Button
                    size="compact"
                    tone="quiet"
                    testID="rich-preview-export-csv"
                    onPress={() => {
                      const cur = item();
                      if (cur.kind !== "chart") return;
                      const table = parseChartTableFallback(cur);
                      writeClipboardWithFeedback(formatChartCsv(table.labels, table.series), t("web.note.doc.chartExportCsv"));
                    }}
                  >
                    {t("web.note.doc.chartExportCsv")}
                  </Button>
                </If>
                <IconButton
                  icon={copied() ? "check" : "copy"}
                  size={14}
                  label={copied() ? t("web.base.rich.copied") : item().kind === "mermaid" ? t("web.base.rich.copy") : t("web.note.doc.diagramCopySource")}
                  onClick={() => {
                    const cur = item();
                    writeClipboardWithFeedback(cur.kind === "mermaid" ? cur.source : cur.spec);
                  }}
                  testid="rich-preview-copy"
                />
                <IconButton icon="close" size={14} label={t("web.base.lightbox.close")} onClick={() => props.onClose()} testid="rich-preview-close" />
              </View>
            </View>
            <If
              when={(() => {
                const cur = item();
                return cur.kind === "chart" ? cur : undefined;
              })()}
              else={
                <If
                  when={(() => {
                    const cur = item();
                    return mode() === "diagram" && cur.kind === "mermaid" ? cur : undefined;
                  })()}
                  else={
                    <Scroll class="min-h-0 flex-1" contentClass="p-5">
                      <View testID="rich-preview-source-pane">
                        <If
                          when={(() => {
                            const cur = item();
                            return cur.kind === "mermaid" ? cur : undefined;
                          })()}
                        >
                          {(m) => <CodeBlock code={m().source} language="mermaid" foldLines={0} />}
                        </If>
                      </View>
                    </Scroll>
                  }
                >
                  {(m) => (
                    <View
                      class="min-h-0 flex-1 overflow-hidden"
                      onLayout={(e) => {
                        viewportSize.set({ width: e.bounds.size.width, height: e.bounds.size.height });
                        viewportMeasured = true;
                        fitOnceLaidOut();
                      }}
                      onWheel={(e) => {
                        if (Math.abs(e.delta.y) > 0) {
                          const factor = e.deltaMode === "lines" ? -6 : -0.35;
                          zoom.set(clampZoom(zoom() + e.delta.y * factor));
                        }
                      }}
                      onPinch={(e) => {
                        if (e.phase === "move") {
                          zoom.set(clampZoom(zoom() * (1 + e.delta)));
                        }
                      }}
                      {...panResponder.panHandlers}
                    >
                      <Scroll class="min-h-0 flex-1" contentClass="grow items-center justify-center p-5">
                        <View
                          testID="rich-preview-diagram-pane"
                          class="max-w-full cursor-grab"
                          style={{ translate: [pan().x, pan().y] }}
                          onLayout={(e) => {
                            diagramBox = { width: e.bounds.size.width, height: e.bounds.size.height };
                            fitOnceLaidOut();
                          }}
                        >
                          <Scroll horizontal class="max-w-full" contentClass="flex-row">
                            <Diagram source={m().source} maxWidth={maxDiagramWidth()} interactive={false} />
                          </Scroll>
                        </View>
                      </Scroll>
                    </View>
                  )}
                </If>
              }
            >
              {(c) => (
                <If
                  when={mode() === "diagram"}
                  else={
                    <Scroll class="min-h-0 flex-1" contentClass="p-5">
                      <View testID="rich-preview-source-pane" class="overflow-hidden rounded-md border border-line bg-page">
                        <ChartTableView chart={c()} />
                      </View>
                    </Scroll>
                  }
                >
                  <Scroll class="min-h-0 flex-1" contentClass="items-center justify-center p-5">
                    <View testID="rich-preview-diagram-pane" class="w-full items-center">
                      <Chart spec={c().spec} title={c().title} showTitle={false} class="my-0 w-full" />
                    </View>
                  </Scroll>
                </If>
              )}
            </If>
          </>
        )}
      </If>
    </Base>
  );
}
