import { computed, PanResponder, Scroll, signal, Text, untracked, View, type JSX } from "nsh";
import { MenuItem } from "nsh/base";

import { t } from "@vibevalley/i18n";
import { BASE_DATE_RANGE_SEPARATORS, type BaseCellValue, type BaseColumn, type BaseRow, type BaseSheetMeta, type BaseViewSnapshot } from "@vibevalley/protocol";

import { Icon } from "../../../design/Icon";
import { Empty } from "../../../design/layout";
import { Menu } from "../../../design/Menu";
import { Segmented } from "../../../design/Segmented";
import type { DotTone } from "../../../design/Tag";
import { estimateLabelWidth } from "../../../design/textOverflow";
import { Bubble } from "../../../design/Tip";
import { mix, tone } from "../../../design/tone";
import { nativeTimelineComponent, type VvTimelineProps } from "../../../infra/rich";
import { findSelectOption, optionToneLook, timelineViewOf } from "./baseModel";
import { buildShiftedTimelineCell, toVvTimelineProps } from "./baseTimelineAdapter";

const DAY_MS = 86_400_000;
const TIMELINE_TRACK_PADDING = 12;
const TIMELINE_TRACK_RIGHT = 12;
const TIMELINE_TITLE_MIN = 140;
const TIMELINE_TITLE_MAX = 480;
const TIMELINE_TITLE_DEFAULT = 224;

function formatUtcIsoDay(ms: number): string {
  const d = new Date(ms);
  const y = d.getUTCFullYear();
  const m = String(d.getUTCMonth() + 1).padStart(2, "0");
  const day = String(d.getUTCDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

function NativeTimelineHost(props: {
  readonly component: (p: VvTimelineProps) => JSX.Element;
  readonly items: VvTimelineProps["items"];
  readonly ticks: VvTimelineProps["ticks"];
  readonly dayWidth: number;
  readonly labelWidth: number;
  readonly todayDay: number | null;
  readonly readOnly: boolean;
  readonly onSelectItem: NonNullable<VvTimelineProps["onSelectItem"]>;
  readonly onShiftItem: NonNullable<VvTimelineProps["onShiftItem"]>;
}) {
  const Comp = untracked(() => props.component);
  return (
    <Comp
      testID="base-timeline-native"
      items={props.items}
      ticks={props.ticks}
      dayWidth={props.dayWidth}
      labelWidth={props.labelWidth}
      todayDay={props.todayDay}
      readOnly={props.readOnly}
      onSelectItem={props.onSelectItem}
      onShiftItem={props.onShiftItem}
      class="min-h-80 w-full flex-1 overflow-hidden rounded-lg border border-line bg-page"
    />
  );
}

/** The sheet's name beside the view switch; with more than one sheet it opens a list to change to another. */
export function SheetPicker(props: { readonly sheets: readonly BaseSheetMeta[]; readonly active: BaseSheetMeta; readonly onPick: (id: string) => void }) {
  const title = () => (
    <View testID="base-sheet-picker" class="h-7 flex-row items-center gap-1.5 rounded-md px-2 hover:bg-hover aria-expanded:bg-selected">
      <Text class="text-sm font-semibold text-ink">{props.active.name}</Text>
      <Text class="text-2xs text-faint tabular-nums">{String(props.active.rowCount)}</Text>
      <If when={props.sheets.length > 1}>
        <Icon name="expand" size={10} tone="muted" />
      </If>
    </View>
  );
  return (
    <If when={props.sheets.length > 1} else={title()}>
      <Menu
        placement="bottom"
        align="start"
        offset={4}
        popupClass="min-w-44 max-h-80 gap-0.5 rounded-lg border border-line bg-elevated p-1 shadow-float"
        trigger={title()}
      >
        <Each of={props.sheets} key={(sh) => sh.id}>
          {(sh) => (
            <MenuItem
              testID={`base-sheet-${sh().id}`}
              onSelect={() => props.onPick(sh().id)}
              class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover focus:bg-hover"
            >
              <Text class={`min-w-0 flex-1 truncate text-sm ${sh().id === props.active.id ? "text-ink" : "text-muted"}`}>{sh().name}</Text>
              <Text class="text-2xs text-faint tabular-nums">{String(sh().rowCount)}</Text>
            </MenuItem>
          )}
        </Each>
      </Menu>
    </If>
  );
}

export function BaseTimelineView(props: {
  readonly timelineProjection?: BaseViewSnapshot["timeline"];
  readonly rowsById: ReadonlyMap<string, BaseRow>;
  readonly columns: readonly BaseColumn[];
  readonly columnsById: ReadonlyMap<string, BaseColumn>;
  readonly titleColumnId: string;
  readonly groupColumn?: BaseColumn | undefined;
  readonly isRowSelected: (rowId: string) => boolean;
  readonly onSelectRow: (rowId: string) => void;
  readonly onCommitCell: (row: BaseRow, colId: string, next: BaseCellValue | undefined) => void;
  readonly timelineComponent?: ((timelineProps: VvTimelineProps) => JSX.Element) | null | undefined;
}) {
  const timelineScale = signal<"week" | "month">("week");
  const timelineTrackWidth = signal(640);
  const timelineTitleWidth = signal(TIMELINE_TITLE_DEFAULT);
  const timelineDraft = signal<{ readonly rowId: string; readonly leftPct: number; readonly widthPct: number } | undefined>(undefined);
  let titleResizeStart = TIMELINE_TITLE_DEFAULT;
  const timelineTitleResizePan = PanResponder.create({
    onStartShouldSetPanResponder: () => true,
    onMoveShouldSetPanResponder: () => true,
    onPanResponderGrant: () => {
      titleResizeStart = untracked(timelineTitleWidth);
    },
    onPanResponderMove: (_, g) => {
      timelineTitleWidth.set(Math.max(TIMELINE_TITLE_MIN, Math.min(TIMELINE_TITLE_MAX, Math.round(titleResizeStart + g.dx))));
    },
  });

  const timelineData = computed(() => timelineViewOf(props.timelineProjection?.[timelineScale()], props.rowsById, props.titleColumnId));
  const timelineStageColumn = computed(() => {
    const grouped = props.groupColumn;
    return grouped?.kind === "select" ? grouped : props.columns.find((c) => c.kind === "select");
  });
  const timelineBarTone = (row: BaseRow): DotTone => {
    const col = timelineStageColumn();
    const cell = col === undefined ? undefined : row.cells[col.id];
    if (col === undefined || cell?._tag !== "text") return "idle";
    const look = optionToneLook(findSelectOption(col, cell.value)?.color);
    return look.dot === "muted" || look.dot === "faint" ? "idle" : look.dot;
  };
  const timelineTodayPct = computed((): number | undefined => {
    const tl = timelineData();
    const span = tl.maxMs - tl.minMs;
    if (span <= 0) return undefined;
    const pct = ((Date.now() - tl.minMs) / span) * 100;
    return pct >= 0 && pct <= 100 ? pct : undefined;
  });
  const nativeTimeline = computed(() => (props.timelineComponent !== undefined ? (props.timelineComponent ?? undefined) : nativeTimelineComponent()));
  const nativeTimelinePayload = computed(() =>
    toVvTimelineProps(timelineData(), {
      scale: timelineScale(),
      barTone: timelineBarTone,
      isSelected: props.isRowSelected,
    }),
  );
  const handleNativeTimelineShift = (id: string, deltaDays: number) => {
    const tl = timelineData();
    const dateColId = tl.dateColumnId;
    if (dateColId === undefined) return;
    const bar = tl.bars.find((b) => b.row.id === id);
    if (bar === undefined) return;
    const nextCell = buildShiftedTimelineCell(bar, deltaDays, dateColId, props.columnsById.get(dateColId));
    if (nextCell !== undefined) props.onCommitCell(bar.row, dateColId, nextCell);
  };

  return (
    <Scroll testID="base-timeline-view" class="min-h-0 flex-1" contentClass="gap-3 p-3">
      <View class="flex-row items-center justify-between gap-2">
        <Text class="text-xs font-medium text-muted">
          {timelineData().dateColumnId
            ? (props.columnsById.get(timelineData().dateColumnId ?? "")?.name ?? t("web.note.base.timeline"))
            : t("web.note.base.timeline")}
        </Text>
        <Segmented
          testid="base-timeline-scale"
          label={t("web.issue.timeline.scale.label")}
          value={timelineScale()}
          onChange={(s) => timelineScale.set(s)}
          options={[
            { value: "week", label: t("web.issue.timeline.scale.week") },
            { value: "month", label: t("web.issue.timeline.scale.month") },
          ]}
        />
      </View>

      <If when={timelineData().bars.length > 0} else={<Empty icon="clock">{t("web.note.base.empty")}</Empty>}>
        <If
          when={nativeTimeline()}
          else={
            <View class="relative overflow-hidden rounded-lg border border-line bg-page">
              <View class="flex-row items-center border-b border-line bg-side px-3 py-2">
                <View class="relative shrink-0 flex-row items-center pr-3" style={{ width: timelineTitleWidth() }}>
                  <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-muted">{t("web.note.page.title")}</Text>
                  <View
                    testID="base-timeline-title-resize"
                    {...timelineTitleResizePan.panHandlers}
                    class="absolute top-0 right-0 bottom-0 w-1.5 hover:bg-accent"
                  />
                </View>
                <View
                  class="relative h-5 min-w-0 flex-1 flex-row items-center"
                  onLayout={(e) => {
                    const w = Math.floor(e.bounds.size.width);
                    if (w > 40) timelineTrackWidth.set(w);
                  }}
                >
                  <Each of={timelineData().ticks} key={(tk) => tk.key}>
                    {(tk) => (
                      <Text class="absolute text-2xs text-faint tabular-nums" style={{ left: `${tk().leftPct}%` }}>
                        {tk().label}
                      </Text>
                    )}
                  </Each>
                </View>
              </View>

              <Each of={timelineData().bars} key={(b) => b.row.id}>
                {(bar) => {
                  const selected = () => props.isRowSelected(bar().row.id);
                  const activeDraft = () => {
                    const d = timelineDraft();
                    return d && d.rowId === bar().row.id ? d : undefined;
                  };
                  const barLeft = () => activeDraft()?.leftPct ?? bar().leftPct;
                  const barWidth = () => activeDraft()?.widthPct ?? bar().widthPct;
                  const barTone = () => timelineBarTone(bar().row);
                  const titleFitsInBar = () => estimateLabelWidth(bar().title) + 16 <= (barWidth() / 100) * timelineTrackWidth();
                  const labelOnLeft = () => barLeft() + barWidth() > 70;
                  const barTip = () => `${bar().title} · ${bar().dateLabel}`;

                  const makeTimelinePan = (mode: "move" | "start" | "end") =>
                    PanResponder.create({
                      onStartShouldSetPanResponder: () => mode !== "move" && timelineData().dateColumnId !== undefined,
                      onMoveShouldSetPanResponder: (_, g) => timelineData().dateColumnId !== undefined && Math.abs(g.dx) > 4,
                      onPanResponderMove: (_, g) => {
                        const w = Math.max(100, untracked(timelineTrackWidth));
                        const deltaPct = (g.dx / w) * 100;
                        const b = bar();
                        if (mode === "move") {
                          const leftPct = Math.max(0, Math.min(100 - b.widthPct, b.leftPct + deltaPct));
                          timelineDraft.set({ rowId: b.row.id, leftPct, widthPct: b.widthPct });
                        } else if (mode === "start") {
                          const maxLeft = b.leftPct + b.widthPct - 4;
                          const leftPct = Math.max(0, Math.min(maxLeft, b.leftPct + deltaPct));
                          timelineDraft.set({ rowId: b.row.id, leftPct, widthPct: b.leftPct + b.widthPct - leftPct });
                        } else {
                          const widthPct = Math.max(4, Math.min(100 - b.leftPct, b.widthPct + deltaPct));
                          timelineDraft.set({ rowId: b.row.id, leftPct: b.leftPct, widthPct });
                        }
                      },
                      onPanResponderRelease: (_, g) => {
                        timelineDraft.set(undefined);
                        const dateColId = timelineData().dateColumnId;
                        if (!dateColId) return;
                        const tl = timelineData();
                        const w = Math.max(100, untracked(timelineTrackWidth));
                        const spanMs = Math.max(DAY_MS, tl.maxMs - tl.minMs);
                        const deltaDays = Math.round((g.dx / w) * (spanMs / DAY_MS));
                        if (deltaDays === 0) return;

                        const b = bar();
                        let nextStart = b.startMs;
                        let nextEnd = b.endMs - DAY_MS;
                        if (mode === "move") {
                          nextStart += deltaDays * DAY_MS;
                          nextEnd += deltaDays * DAY_MS;
                        } else if (mode === "start") {
                          nextStart = Math.min(nextEnd, nextStart + deltaDays * DAY_MS);
                        } else {
                          nextEnd = Math.max(nextStart, nextEnd + deltaDays * DAY_MS);
                        }
                        const sStr = formatUtcIsoDay(nextStart);
                        const eStr = formatUtcIsoDay(nextEnd);
                        const col = props.columnsById.get(dateColId);
                        if (col?.constraints?.isRange === true || b.row.cells[dateColId]?._tag === "dateRange") {
                          props.onCommitCell(b.row, dateColId, { _tag: "dateRange", start: sStr, end: eStr });
                        } else {
                          const serialized = sStr === eStr ? sStr : `${sStr} ${BASE_DATE_RANGE_SEPARATORS[0]} ${eStr}`;
                          props.onCommitCell(b.row, dateColId, { _tag: "text", value: serialized });
                        }
                      },
                    });

                  const movePan = makeTimelinePan("move");
                  const startPan = makeTimelinePan("start");
                  const endPan = makeTimelinePan("end");

                  return (
                    <View
                      role="button"
                      testID={`base-timeline-row-${bar().row.id}`}
                      onPress={() => props.onSelectRow(bar().row.id)}
                      class={`flex-row items-center border-t border-line px-3 py-2 ${selected() ? "bg-selected" : "bg-page hover:bg-hover"}`}
                    >
                      <View class="shrink-0 flex-row items-center gap-1.5 pr-3" style={{ width: timelineTitleWidth() }}>
                        <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{bar().title}</Text>
                        <If when={bar().row.noteId}>
                          <Icon name="notes" size={11} tone="accent" />
                        </If>
                      </View>
                      <View class="relative h-7 min-w-0 flex-1 justify-center">
                        <View
                          {...movePan.panHandlers}
                          testID={`base-timeline-bar-${bar().row.id}`}
                          tooltip={<Bubble text={barTip()} />}
                          class="absolute h-5 flex-row items-center overflow-hidden rounded-sm border px-2"
                          style={{
                            left: `${barLeft()}%`,
                            width: `${barWidth()}%`,
                            borderColor: selected() ? tone("accent") : barTone() === "idle" ? tone("line-strong") : mix(barTone(), 0.6),
                            backgroundColor: mix(barTone(), barTone() === "idle" ? 0.18 : 0.22),
                          }}
                        >
                          <View testID={`base-timeline-resize-start-${bar().row.id}`} {...startPan.panHandlers} class="absolute top-0 bottom-0 left-0 w-1.5" />
                          <If when={titleFitsInBar()}>
                            <Text class="min-w-0 flex-1 truncate text-2xs font-medium text-ink">{bar().title}</Text>
                          </If>
                          <View testID={`base-timeline-resize-end-${bar().row.id}`} {...endPan.panHandlers} class="absolute top-0 right-0 bottom-0 w-1.5" />
                        </View>
                        <If when={!titleFitsInBar() && activeDraft() === undefined}>
                          <Text
                            testID={`base-timeline-label-${bar().row.id}`}
                            class={`pointer-events-none absolute truncate text-2xs text-muted ${labelOnLeft() ? "pr-1.5 text-right" : "pl-1.5"}`}
                            style={
                              labelOnLeft()
                                ? { right: `${100 - barLeft()}%`, maxWidth: `${barLeft()}%` }
                                : { left: `${barLeft() + barWidth()}%`, maxWidth: `${100 - barLeft() - barWidth()}%` }
                            }
                          >
                            {bar().title}
                          </Text>
                        </If>
                      </View>
                    </View>
                  );
                }}
              </Each>
              <If when={timelineTodayPct()}>
                {(pct) => (
                  <View
                    class="pointer-events-none absolute top-0 bottom-0"
                    style={{ left: TIMELINE_TRACK_PADDING + timelineTitleWidth(), right: TIMELINE_TRACK_RIGHT }}
                  >
                    <View testID="base-timeline-today" class="absolute top-0 bottom-0 w-px bg-accent" style={{ left: `${pct()}%` }} />
                  </View>
                )}
              </If>
            </View>
          }
        >
          {(NativeTimeline) => (
            <NativeTimelineHost
              component={NativeTimeline()}
              items={nativeTimelinePayload().items}
              ticks={nativeTimelinePayload().ticks}
              dayWidth={nativeTimelinePayload().dayWidth}
              labelWidth={timelineTitleWidth()}
              todayDay={nativeTimelinePayload().todayDay}
              readOnly={timelineData().dateColumnId === undefined}
              onSelectItem={(ev) => props.onSelectRow(ev.id)}
              onShiftItem={(ev) => handleNativeTimelineShift(ev.id, ev.deltaDays)}
            />
          )}
        </If>
      </If>
    </Scroll>
  );
}
