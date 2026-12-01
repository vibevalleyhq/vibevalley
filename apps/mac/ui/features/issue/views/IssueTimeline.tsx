import { cleanup, computed, List, PanResponder, Scroll, signal, Text, untracked, View, type ScrollRef } from "nsh";

import { t } from "@vibevalley/i18n";
import { isClosedIssueStatus, DAY_MS, ISSUE_STATUS_SPECS, type BoardSchedule, type BoardSummary, type Issue } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { FilterEmptyArt, IssueBoardArt } from "../../../design/EmptyArt";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { Empty } from "../../../design/layout";
import { motionClass } from "../../../design/motion";
import { Segmented } from "../../../design/Segmented";
import { CountPill } from "../../../design/Tag";
import { Bubble } from "../../../design/Tip";
import { mix, tone } from "../../../design/tone";
import { createSelector } from "../../../infra/base/selector";
import { useVdpNode } from "../../../infra/vdpProbe";
import { type BoardCard, cardAgent, type Tone } from "../model/cards";
import { type BoardDensity, defaultFields, type IssueFieldVisibility } from "../model/display";
import { buildIssueIndex, formatIsoDate, indexedBlockersOf } from "../model/meta";
import {
  buildScheduleForCards,
  computeTimelineDrag,
  daysFrom,
  type ScheduledCardRow,
  type ScheduledSpan,
  type TimelineDragMode,
  type TimelineScale,
  timelineScales,
  timelineScaleSpec,
} from "../model/schedule";
import { EmptyNote } from "./Board";
import { OwnerMark } from "./IssueMetaControls";
import { CardFace, PriorityMark, StatusMark } from "./Marks";
import type { NewIssueAt } from "./NewIssue";

const HEADER_HEIGHT = 42;
const MONTH_LABEL_RESERVE = 104;
const DRAG_ACTIVATION_PX = 4;
/** Keeps the horizontal scrollbar off the last lane. */
const GRID_BOTTOM_GUTTER = 14;
/** A bar at least this wide keeps a truncated title inside instead of moving it to the right. */
const BAR_TITLE_INSIDE_MIN = 160;
const BAR_INNER_PADDING = 16;
const BAR_INNER_GAP = 6;
const TODAY_CHIP_HALF = 20;
const TICK_WINDOW_OVERSCAN = 6;
const ROW_WINDOW_OVERSCAN = 6;
const SCROLL_THROTTLE_MS = 32;

export interface ViewportWindow {
  readonly start: number;
  readonly end: number;
}

/** Half-open `[start, end)` slice covering `[offset, offset + viewportSize]` plus `overscan` items on each side. */
export function computeViewportWindow(offset: number, viewportSize: number, itemSize: number, totalCount: number, overscan: number): ViewportWindow {
  if (totalCount <= 0) return { start: 0, end: 0 };
  if (viewportSize <= 0 || itemSize <= 0) return { start: 0, end: totalCount };
  const clampedOffset = Math.max(0, offset);
  const start = Math.max(0, Math.floor(clampedOffset / itemSize) - overscan);
  const end = Math.min(totalCount, Math.ceil((clampedOffset + viewportSize) / itemSize) + overscan);
  return { start, end };
}

/** Day-tick label step per scale, so labels stay evenly spaced; month starts and today get their own markers. */
const tickLabelStep: Record<TimelineScale, number> = { week: 1, month: 2, quarter: 7 };
const tickLabelHalfWidth: Record<TimelineScale, number> = { week: 22, month: 8, quarter: 8 };

/** Rough `text-2xs` (11px) advance width; only decides whether a bar title fits inside its bar. */
export function estimateLabelWidth(text: string): number {
  let w = 0;
  for (const ch of text) {
    const code = ch.codePointAt(0) ?? 0;
    w += code >= 0x2e80 ? 11 : 6.6;
  }
  return Math.ceil(w);
}

/** Rows arrive in depth-first order with `depth` set. */
export function visibleTreeRows<R extends { readonly issue: { readonly id: string }; readonly depth: number; readonly isParent: boolean }>(
  rows: readonly R[],
  collapsed: ReadonlySet<string>,
): R[] {
  const out: R[] = [];
  let hideBelow: number | undefined;
  for (const row of rows) {
    if (hideBelow !== undefined) {
      if (row.depth > hideBelow) continue;
      hideBelow = undefined;
    }
    out.push(row);
    if (row.isParent && collapsed.has(row.issue.id)) hideBelow = row.depth;
  }
  return out;
}

const weekdayKeys = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] as const;

const scaleOptions = (): { value: TimelineScale; label: string }[] =>
  timelineScales.map((s) => ({
    value: s,
    label: t(`web.issue.timeline.scale.${s}`),
  }));

function barToneOf(row: ScheduledCardRow): Tone {
  const spec = ISSUE_STATUS_SPECS[row.issue.status];
  if (spec.closed) return spec.tone;
  if (row.span.overdue) return "berry";
  // Work under way keeps its status tone; queued and draft bars take their priority's.
  if (spec.tone === "wheat" || spec.tone === "water") return spec.tone;
  if (row.issue.priority === "urgent") return "berry";
  if (row.issue.priority === "high") return "wheat";
  return "muted";
}

function barFillColor(tName: Tone): string {
  switch (tName) {
    case "leaf":
      return mix("leaf", 0.22);
    case "wheat":
      return mix("wheat", 0.22);
    case "berry":
      return mix("berry", 0.2);
    case "water":
      return mix("water", 0.2);
    case "muted":
    case "faint":
      return mix("idle", 0.18);
  }
}

function barBorderColor(tName: Tone, selected: boolean): string {
  if (selected) return tone("accent");
  switch (tName) {
    case "leaf":
      return mix("leaf", 0.65);
    case "wheat":
      return mix("wheat", 0.65);
    case "berry":
      return mix("berry", 0.65);
    case "water":
      return mix("water", 0.6);
    case "muted":
    case "faint":
      return tone("line-strong");
  }
}

function formatDateSpan(startMs: number, endMs: number): string {
  const start = formatIsoDate(startMs);
  const end = formatIsoDate(endMs);
  return start === end ? start : `${start} -> ${end}`;
}

function barTooltipText(row: ScheduledCardRow): string {
  const parts = [`#${row.issue.number} ${row.issue.title}`, `${t(`shared.status.${row.issue.status}`)} · ${formatDateSpan(row.span.startMs, row.span.endMs)}`];
  if (row.span.overdue) parts.push(t("web.issue.timeline.overdue"));
  if (row.span.rolledUp) parts.push(t("web.issue.timeline.rolledUp"));
  return parts.join("\n");
}

/** Tracks pending `requestAnimationFrame` callbacks under the active reactive owner and cancels them on cleanup. */
export function createFrameQueue() {
  let disposed = false;
  const pending = new Set<number>();
  const schedule = (fn: () => void) => {
    if (disposed) return;
    const id = requestAnimationFrame(() => {
      pending.delete(id);
      if (!disposed) fn();
    });
    pending.add(id);
  };
  const cancelAll = () => {
    disposed = true;
    for (const id of pending) cancelAnimationFrame(id);
    pending.clear();
  };
  cleanup(cancelAll);
  return { schedule, cancelAll };
}

/** Leading + trailing scroll throttle backed by `createFrameQueue` and `setTimeout`; cancels both on cleanup. */
export function createScrollThrottle(
  frames: ReturnType<typeof createFrameQueue>,
  onFlush: (value: number) => void,
  intervalMs = SCROLL_THROTTLE_MS,
  now: () => number = () => Date.now(),
) {
  let disposed = false;
  let pending: number | undefined;
  let frameQueued = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let lastFlushAt: number | undefined;

  const clearTimer = () => {
    if (timer !== undefined) {
      clearTimeout(timer);
      timer = undefined;
    }
  };

  const queueFrame = () => {
    if (disposed || frameQueued) return;
    frameQueued = true;
    frames.schedule(() => {
      frameQueued = false;
      if (disposed) return;
      const target = pending;
      pending = undefined;
      if (target !== undefined) {
        lastFlushAt = now();
        onFlush(target);
      }
    });
  };

  const push = (next: number) => {
    if (disposed) return;
    pending = Math.max(0, next);
    if (frameQueued || timer !== undefined) return;
    const elapsed = lastFlushAt === undefined ? intervalMs : now() - lastFlushAt;
    if (elapsed >= intervalMs) {
      queueFrame();
    } else {
      timer = setTimeout(() => {
        timer = undefined;
        if (!disposed && pending !== undefined) queueFrame();
      }, intervalMs - elapsed);
    }
  };

  const reset = () => {
    pending = undefined;
    clearTimer();
  };

  const cancel = () => {
    disposed = true;
    pending = undefined;
    frameQueued = false;
    clearTimer();
  };

  cleanup(cancel);
  return { push, reset, cancel };
}

interface ActiveDragState {
  readonly issueId: string;
  readonly mode: TimelineDragMode;
  readonly deltaDays: number;
}

/** Interactive Gantt / Timeline view with zoom scales, parent-child rollup, today marker, sticky month labels, and direct drag/resize bars. */
export function IssueTimeline(props: {
  cards: BoardCard[];
  allIssues: readonly Issue[];
  summary?: BoardSummary | undefined;
  filtered?: boolean | undefined;
  loading: boolean;
  selected?: string | undefined;
  density?: BoardDensity | undefined;
  fields?: IssueFieldVisibility | undefined;
  onOpen: (id: string) => void;
  onUpdateDates: (id: string, dates: { startAt?: number; dueAt?: number }) => Promise<void> | void;
  onNew: (at: NewIssueAt) => void;
  onClearFilter?: (() => void) | undefined;
}) {
  useVdpNode({ testId: "issue-timeline", role: "region" });
  const scale = signal<TimelineScale>("month");
  const showUnscheduled = signal(false);
  const collapsedParents = signal<ReadonlySet<string>>(new Set());
  const gridViewportWidth = signal(0);
  const gridViewportHeight = signal(0);
  const scrollX = signal(0);
  const scrollY = signal(0);
  const activeDrag = signal<ActiveDragState | undefined>(undefined);
  const compact = computed(() => props.density === "compact");
  const fields = computed(() => props.fields ?? defaultFields);
  const rowHeight = () => (compact() ? 30 : 38);
  const barHeight = () => (compact() ? 20 : 24);
  const leftColWidth = () => (compact() ? 240 : 272);
  let timelineScroll: ScrollRef | undefined;
  let disposed = false;
  const frames = createFrameQueue();
  const scrollXThrottle = createScrollThrottle(frames, (target) => {
    if (target !== untracked(scrollX)) scrollX.set(target);
  });
  const scrollYThrottle = createScrollThrottle(frames, (target) => {
    if (target !== untracked(scrollY)) scrollY.set(target);
  });
  const scheduleScrollX = scrollXThrottle.push;
  const scheduleScrollY = scrollYThrottle.push;

  const issueIndex = computed(() => buildIssueIndex(props.allIssues));
  const isSelected = createSelector(() => props.selected);
  // Spans the user dragged, kept over the schedule they were dragged on until the server sends the next one.
  const landed = signal<{ readonly over: BoardSchedule | undefined; readonly spans: ReadonlyMap<string, ScheduledSpan> }>({
    over: undefined,
    spans: new Map(),
  });
  const timeline = computed(() => {
    const schedule = props.summary?.schedule;
    const grid = buildScheduleForCards(props.cards, scale(), schedule);
    const { over, spans } = landed();
    if (over !== schedule || spans.size === 0) return grid;
    return { ...grid, rows: grid.rows.map((row) => ({ ...row, span: spans.get(row.issue.id) ?? row.span })) };
  });
  const land = (issueId: string, span: ScheduledSpan) => {
    const schedule = untracked(() => props.summary?.schedule);
    const prev = untracked(landed);
    const spans = new Map(prev.over === schedule ? prev.spans : []);
    spans.set(issueId, span);
    landed.set({ over: schedule, spans });
  };
  const dayWidth = computed(() => timelineScaleSpec[scale()].dayWidth);
  const totalGridWidth = computed(() => timeline().totalDays * dayWidth());
  const todayIndex = computed(() => daysFrom(timeline().rangeStartMs, timeline().todayDayMs));
  const todayX = computed(() => todayIndex() * dayWidth());
  const rows = computed(() => visibleTreeRows(timeline().rows, collapsedParents()));
  const tickWindow = computed(() => computeViewportWindow(scrollX(), gridViewportWidth(), dayWidth(), timeline().ticks.length, TICK_WINDOW_OVERSCAN));
  const tickStart = computed(() => tickWindow().start);
  const tickEnd = computed(() => tickWindow().end);
  const visibleTicks = computed(() => {
    const all = timeline().ticks;
    const start = tickStart();
    const end = tickEnd();
    const out: { readonly tick: (typeof all)[number]; readonly idx: number }[] = [];
    for (let i = start; i < end; i++) {
      const tick = all[i];
      if (tick !== undefined) out.push({ tick, idx: i });
    }
    return out;
  });
  const rowWindow = computed(() =>
    computeViewportWindow(Math.max(0, scrollY() - HEADER_HEIGHT), gridViewportHeight(), rowHeight(), rows().length, ROW_WINDOW_OVERSCAN),
  );
  const rowStart = computed(() => rowWindow().start);
  const rowEnd = computed(() => rowWindow().end);
  const visibleRows = computed(() => {
    const all = rows();
    const start = rowStart();
    const end = rowEnd();
    const dragId = activeDrag()?.issueId;
    const out: { readonly row: ScheduledCardRow; readonly idx: number }[] = [];
    let dragIncluded = dragId === undefined;
    for (let i = start; i < end; i++) {
      const row = all[i];
      if (row === undefined) continue;
      if (row.issue.id === dragId) dragIncluded = true;
      out.push({ row, idx: i });
    }
    if (!dragIncluded && dragId !== undefined) {
      const draggedIdx = all.findIndex((item) => item.issue.id === dragId);
      const draggedRow = draggedIdx >= 0 ? all[draggedIdx] : undefined;
      if (draggedRow) out.push({ row: draggedRow, idx: draggedIdx });
    }
    return out;
  });
  const topRowSpacer = computed(() => rowStart() * rowHeight());
  const bottomRowSpacer = computed(() => Math.max(0, rows().length - rowEnd()) * rowHeight());
  const toggleCollapsed = (id: string) => {
    const next = new Set(collapsedParents());
    if (next.has(id)) next.delete(id);
    else next.add(id);
    collapsedParents.set(next);
  };
  /** `centerX` is in grid coordinates; `half` is half the label's width. */
  const labelInView = (centerX: number, half: number) => {
    const vw = gridViewportWidth();
    if (vw <= 0) return true;
    return centerX - half >= scrollX() && centerX + half <= scrollX() + vw;
  };
  const todayCenterX = computed(() => todayX() + dayWidth() / 2);

  const scrollToToday = (animated = true) => {
    if (disposed || !timelineScroll) return;
    const w = gridViewportWidth();
    const vw = w > 0 ? w : 720;
    const maxScroll = Math.max(0, totalGridWidth() - vw);
    const x = Math.min(maxScroll, Math.max(0, todayX() - Math.round(vw * 0.32)));
    scrollXThrottle.reset();
    scrollX.set(x);
    timelineScroll.scrollTo({ x, animated });
  };

  const scheduleScrollToToday = (animated = false) => {
    frames.schedule(() => scrollToToday(animated));
  };

  cleanup(() => {
    disposed = true;
    timelineScroll = undefined;
  });

  const scheduleToday = (issue: Issue) => {
    const startAt = timeline().todayDayMs;
    const dueAt = startAt + 2 * DAY_MS;
    void props.onUpdateDates(issue.id, { startAt, dueAt });
  };

  const unscheduledVisible = computed(() => showUnscheduled() || (timeline().rows.length === 0 && timeline().unscheduled.length > 0));

  return (
    <If when={!props.loading} else={<EmptyNote>{t("web.issue.reading")}</EmptyNote>}>
      <View testID="issue-timeline" class="min-h-0 flex-1 bg-page">
        <View
          testID="timeline-header"
          class={`${compact() ? "h-9" : "h-10"} shrink-0 flex-row items-center justify-between gap-2 border-b border-line bg-side px-4`}
        >
          <View class="flex-row items-center gap-2">
            <Segmented
              label={t("web.issue.timeline.scale.label")}
              testid="timeline-scale"
              value={scale()}
              onChange={(next) => {
                scale.set(next);
                scheduleScrollToToday(false);
              }}
              options={scaleOptions()}
            />
            <Button tone="plain" icon="calendar" testID="timeline-today" onPress={() => scrollToToday(true)}>
              {t("web.issue.timeline.today")}
            </Button>
          </View>
          <If
            when={timeline().unscheduled.length > 0}
            else={
              <Text testID="timeline-scheduled-count" class="text-xs text-faint tabular-nums">
                {t("web.issue.timeline.scheduledCount", { n: timeline().rows.length })}
              </Text>
            }
          >
            <Segmented
              label={t("web.issue.timeline.scheduleFilter")}
              testid="timeline-schedule-filter"
              value={unscheduledVisible() ? "unscheduled" : "scheduled"}
              onChange={(next) => showUnscheduled.set(next === "unscheduled")}
              options={[
                { value: "scheduled", label: t("web.issue.timeline.scheduled"), count: timeline().rows.length },
                { value: "unscheduled", label: t("web.issue.timeline.unscheduled"), count: timeline().unscheduled.length },
              ]}
            />
          </If>
        </View>

        <If
          when={props.cards.length > 0}
          else={
            <View class="min-h-72 flex-1 items-center justify-center p-6">
              <Empty
                testid="timeline-empty"
                icon={props.filtered === true ? "search" : "issues"}
                variant={props.filtered === true ? "filtered" : "firstRun"}
                illustration={
                  <If when={props.filtered === true} else={<IssueBoardArt />}>
                    <FilterEmptyArt />
                  </If>
                }
                title={props.filtered === true ? t("web.issue.list.emptyFilteredTitle") : t("web.issue.list.emptyTitle")}
                description={props.filtered === true ? t("web.issue.list.emptyFiltered") : t("web.issue.list.empty")}
                shortcut={props.filtered === true ? undefined : "C"}
                action={
                  <If
                    when={props.filtered === true ? props.onClearFilter : undefined}
                    else={
                      <Button size="compact" tone="primary" icon="add" testID="timeline-empty-new" onPress={() => props.onNew({})}>
                        {t("web.issue.new.card")}
                      </Button>
                    }
                  >
                    {(clear) => (
                      <Button size="compact" icon="close" testID="timeline-clear-filter" onPress={() => clear()()}>
                        {t("web.issue.page.clear")}
                      </Button>
                    )}
                  </If>
                }
              />
            </View>
          }
        >
          <View class="min-h-0 flex-1">
            <If
              when={timeline().rows.length > 0}
              else={
                <View testID="timeline-no-scheduled" class="items-start gap-1.5 border-b border-line bg-page px-5 py-5">
                  <Text class="text-sm font-medium text-ink">{t("web.issue.timeline.emptyScheduled")}</Text>
                  <Text class="text-xs text-muted">{t("web.issue.timeline.emptyScheduledHint")}</Text>
                </View>
              }
            >
              <Scroll
                class="min-h-0 flex-1"
                onScroll={(e) => scheduleScrollY(e.offset.y)}
                onLayout={(e) => {
                  const h = Math.floor(e.bounds.size.height);
                  if (h > 0 && h !== untracked(gridViewportHeight)) gridViewportHeight.set(h);
                }}
              >
                <View class="min-w-0 flex-row items-start">
                  {/* Fixed left issue column synchronized vertically via outer Scroll */}
                  <View class="shrink-0 border-r border-line bg-page" style={{ width: leftColWidth() }}>
                    <View class="flex-row items-center justify-between border-b border-line bg-side px-3" style={{ height: HEADER_HEIGHT }}>
                      <Text class="text-xs font-semibold text-muted">{t("web.issue.timeline.issuesColumn")}</Text>
                      <CountPill count={timeline().rows.length} />
                    </View>
                    <If when={topRowSpacer() > 0}>
                      <View style={{ height: topRowSpacer() }} />
                    </If>
                    <Each of={visibleRows()} key={(entry) => entry.row.card.id}>
                      {(entry) => {
                        const r = () => entry().row;
                        const selected = () => isSelected(r().card.id);
                        const blockers = computed(() => indexedBlockersOf(issueIndex(), r().issue.id));
                        const activeBlockers = computed(() => blockers().filter((b) => !isClosedIssueStatus(b.status)));
                        const collapsed = () => collapsedParents().has(r().issue.id);
                        const showAgent = computed(() => fields().agent && (Boolean(cardAgent(r().card)) || r().card.kind === "orchestrator"));
                        const showOwner = computed(() => {
                          const owner = r().issue.owner;
                          if (!fields().owner || owner === undefined) return false;
                          if (showAgent() && owner.kind === "agent" && owner.id === cardAgent(r().card)) return false;
                          return true;
                        });
                        return (
                          <View
                            role="button"
                            testID="timeline-row"
                            accessibilityLabel={`#${r().issue.number} ${r().issue.title}`}
                            accessibilityState={{ selected: selected() }}
                            onPress={() => {
                              props.onOpen(r().card.id);
                            }}
                            class={`flex-row items-center gap-1.5 border-b pr-2.5 ${selected() ? "bg-selected" : "hover:bg-hover"}`}
                            style={{
                              height: rowHeight(),
                              paddingLeft: 10 + r().depth * 14,
                              borderColor: mix("line", 0.55),
                            }}
                          >
                            <View class="size-3.5 shrink-0 items-center justify-center">
                              <If when={r().isParent}>
                                <View
                                  role="button"
                                  testID="timeline-row-toggle"
                                  accessibilityLabel={collapsed() ? t("web.issue.timeline.expandChildren") : t("web.issue.timeline.collapseChildren")}
                                  tooltip={<Bubble text={collapsed() ? t("web.issue.timeline.expandChildren") : t("web.issue.timeline.collapseChildren")} />}
                                  accessibilityState={{ expanded: !collapsed() }}
                                  onPress={() => toggleCollapsed(r().issue.id)}
                                  class="size-3.5 items-center justify-center rounded-sm hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                                >
                                  <Icon name={collapsed() ? "next" : "choose"} size={11} tone="muted" />
                                </View>
                              </If>
                            </View>
                            <StatusMark status={r().issue.status} size={13} />
                            <If when={fields().number}>
                              <Text class="shrink-0 text-2xs text-faint tabular-nums">{`#${r().issue.number}`}</Text>
                            </If>
                            <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{r().issue.title}</Text>
                            <If when={blockers()[0]}>
                              {(first) => (
                                <View
                                  role="button"
                                  testID={`timeline-blocked-by-${first().id}`}
                                  accessibilityLabel={blockers()
                                    .map((b) => t("web.issue.deps.blockedByChip", { n: b.number }))
                                    .join(", ")}
                                  tooltip={
                                    <Bubble
                                      text={blockers()
                                        .map((b) => `${t("web.issue.deps.blockedByChip", { n: b.number })} · ${b.title}`)
                                        .join("\n")}
                                    />
                                  }
                                  onPress={() => props.onOpen(first().id)}
                                  class="size-4 shrink-0 items-center justify-center rounded-sm hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                                >
                                  <Icon name="lock" size={11} tone={activeBlockers().length > 0 ? "warn-ink" : "faint"} />
                                </View>
                              )}
                            </If>
                            <If when={r().span.overdue}>
                              <View class="size-1.5 shrink-0 rounded-full bg-berry" />
                            </If>
                            <If when={fields().priority && (r().issue.priority === "urgent" || r().issue.priority === "high") ? r().issue.priority : undefined}>
                              {(pr) => <PriorityMark priority={pr()} size={11} />}
                            </If>
                            <If when={showOwner() ? r().issue.owner : undefined}>{(owner) => <OwnerMark owner={owner()} size={14} />}</If>
                            <If when={showAgent()}>
                              <CardFace card={r().card} size={14} />
                            </If>
                          </View>
                        );
                      }}
                    </Each>
                    <If when={bottomRowSpacer() > 0}>
                      <View style={{ height: bottomRowSpacer() }} />
                    </If>
                  </View>

                  {/* Horizontally scrollable time header + Gantt bars */}
                  <Scroll
                    horizontal
                    testID="timeline-grid-scroll"
                    class="min-w-0 flex-1"
                    contentClass="flex-row"
                    onScroll={(e) => scheduleScrollX(e.offset.x)}
                    onLayout={(e) => {
                      const w = e.bounds.size.width;
                      if (w > 0 && gridViewportWidth() === 0) {
                        gridViewportWidth.set(w);
                        scheduleScrollToToday(false);
                      } else {
                        gridViewportWidth.set(w);
                      }
                    }}
                    ref={(r) => {
                      timelineScroll = r;
                    }}
                  >
                    <View class="relative" style={{ width: totalGridWidth(), paddingBottom: GRID_BOTTOM_GUTTER }}>
                      {/* Time axis header */}
                      <View class="border-b border-line bg-side" style={{ height: HEADER_HEIGHT, width: totalGridWidth() }}>
                        {/* Top month band with sticky-clamped labels */}
                        <View class="relative h-5 flex-row items-center border-b" style={{ borderColor: mix("line", 0.5) }}>
                          <Each of={timeline().months} key={(m) => m.key}>
                            {(m) => {
                              const bandLeft = () => m().startIndex * dayWidth();
                              const bandWidth = () => m().spanDays * dayWidth();
                              const stickyOffset = () => {
                                const w = bandWidth();
                                const reserve = Math.min(w, MONTH_LABEL_RESERVE);
                                return Math.max(0, Math.min(scrollX() - bandLeft(), w - reserve));
                              };
                              return (
                                <View
                                  class="absolute top-0 bottom-0 flex-row items-center overflow-hidden border-r"
                                  style={{
                                    left: bandLeft(),
                                    width: bandWidth(),
                                    borderColor: mix("line", 0.65),
                                  }}
                                >
                                  <View class="h-full flex-row items-center px-2" style={{ marginLeft: stickyOffset() }}>
                                    <Text testID="timeline-month-label" class="truncate text-2xs font-semibold text-muted tabular-nums">
                                      {t("web.issue.calendar.monthTitle", { year: m().year, month: m().month })}
                                    </Text>
                                  </View>
                                </View>
                              );
                            }}
                          </Each>
                        </View>
                        {/* Bottom day / week ticks */}
                        <View class="relative flex-1 flex-row items-center">
                          <Each of={visibleTicks()} key={(entry) => entry.tick.dateKey}>
                            {(entry) => {
                              const tk = () => entry().tick;
                              const idx = () => entry().idx;
                              const centerX = () => idx() * dayWidth() + dayWidth() / 2;
                              const onStep = () =>
                                scale() === "quarter"
                                  ? tk().isMonday
                                  : (((idx() - todayIndex()) % tickLabelStep[scale()]) + tickLabelStep[scale()]) % tickLabelStep[scale()] === 0;
                              const clearOfToday = () => Math.abs(centerX() - todayCenterX()) >= TODAY_CHIP_HALF + tickLabelHalfWidth[scale()] + 2;
                              const showTickLabel = () => !tk().isToday && onStep() && clearOfToday() && labelInView(centerX(), tickLabelHalfWidth[scale()]);
                              const labelText = () =>
                                scale() === "week"
                                  ? `${t(`web.issue.timeline.weekday.${weekdayKeys[tk().weekdayIndex] ?? "mon"}`)} ${tk().dayOfMonth}`
                                  : String(tk().dayOfMonth);
                              return (
                                <View
                                  class="absolute top-0 bottom-0 items-center justify-center border-r"
                                  style={{
                                    left: idx() * dayWidth(),
                                    width: dayWidth(),
                                    borderColor: mix("line", 0.45),
                                    backgroundColor: tk().isWeekend ? mix("line", 0.18) : undefined,
                                  }}
                                >
                                  <If when={showTickLabel()}>
                                    <Text class={`text-2xs tabular-nums ${tk().isWeekend ? "text-faint" : "text-muted"}`}>{labelText()}</Text>
                                  </If>
                                </View>
                              );
                            }}
                          </Each>
                          <If when={labelInView(todayCenterX(), TODAY_CHIP_HALF)}>
                            <View
                              testID="timeline-today-chip"
                              class="pointer-events-none absolute top-0 bottom-0 z-10 items-center justify-center"
                              style={{ left: todayCenterX() - TODAY_CHIP_HALF, width: TODAY_CHIP_HALF * 2 }}
                            >
                              <View class="rounded-sm bg-accent px-1">
                                <Text class="text-2xs font-semibold text-page">{t("web.issue.timeline.today")}</Text>
                              </View>
                            </View>
                          </If>
                        </View>
                      </View>

                      {/* Grid body + vertical Today marker + schedule bars */}
                      <View class="relative" style={{ height: rows().length * rowHeight(), width: totalGridWidth() }}>
                        {/* Day/week vertical lines */}
                        <Each of={visibleTicks()} key={(entry) => entry.tick.dateKey}>
                          {(entry) => {
                            const tk = () => entry().tick;
                            const idx = () => entry().idx;
                            return (
                              <If when={scale() !== "quarter" || tk().isMonday || tk().isFirstOfMonth || tk().isToday}>
                                <View
                                  class="pointer-events-none absolute top-0 bottom-0 border-r"
                                  style={{
                                    left: idx() * dayWidth(),
                                    width: dayWidth(),
                                    borderColor: mix("line", tk().isMonday ? 0.55 : 0.28),
                                    backgroundColor: tk().isWeekend && scale() !== "quarter" ? mix("line", 0.14) : undefined,
                                  }}
                                />
                              </If>
                            );
                          }}
                        </Each>

                        {/* Today vertical marker line (strictly behind schedule bars so it never cuts across bar text) */}
                        <View
                          testID="timeline-today-line"
                          class="pointer-events-none absolute top-0 bottom-0 z-0 w-0.5 bg-accent"
                          style={{ left: todayX() + Math.floor(dayWidth() / 2) }}
                        />

                        {/* Schedule rows */}
                        <Each of={visibleRows()} key={(entry) => entry.row.card.id}>
                          {(entry) => {
                            const r = () => entry().row;
                            const rowIdx = () => entry().idx;
                            let suppressNextPress = false;
                            let dragOrigin: ScheduledCardRow | undefined;
                            const beginDrag = (mode: TimelineDragMode) => {
                              suppressNextPress = true;
                              dragOrigin = untracked(r);
                              activeDrag.set({ issueId: dragOrigin.issue.id, mode, deltaDays: 0 });
                            };
                            const updateDrag = (mode: TimelineDragMode, dx: number) => {
                              if (!dragOrigin) return;
                              const deltaDays = Math.round(dx / untracked(dayWidth));
                              const current = untracked(activeDrag);
                              if (current?.issueId === dragOrigin.issue.id && current.mode === mode && current.deltaDays === deltaDays) return;
                              activeDrag.set({ issueId: dragOrigin.issue.id, mode, deltaDays });
                            };
                            const endDrag = (mode: TimelineDragMode, dx: number, commit: boolean) => {
                              const origin = dragOrigin;
                              dragOrigin = undefined;
                              frames.schedule(() => {
                                suppressNextPress = false;
                              });
                              activeDrag.set(undefined);
                              if (!commit || !origin) return;
                              const deltaDays = Math.round(dx / untracked(dayWidth));
                              const next = computeTimelineDrag(origin.span, mode, deltaDays);
                              if (next.startMs !== origin.span.startMs || next.endMs !== origin.span.endMs) {
                                land(origin.issue.id, next.span);
                                void props.onUpdateDates(origin.issue.id, next.dates);
                              }
                            };

                            const bodyPan = PanResponder.create({
                              onMoveShouldSetPanResponder: (_e, g) => Math.abs(g.dx) >= DRAG_ACTIVATION_PX,
                              onPanResponderTerminationRequest: () => false,
                              onPanResponderGrant: () => beginDrag("move"),
                              onPanResponderMove: (_e, g) => updateDrag("move", g.dx),
                              onPanResponderRelease: (_e, g) => endDrag("move", g.dx, true),
                              onPanResponderTerminate: (_e, g) => endDrag("move", g.dx, false),
                            });

                            const makeResizePan = (mode: "resize-start" | "resize-end") =>
                              PanResponder.create({
                                onStartShouldSetPanResponder: () => true,
                                onMoveShouldSetPanResponder: () => true,
                                onPanResponderTerminationRequest: () => false,
                                onPanResponderGrant: () => beginDrag(mode),
                                onPanResponderMove: (_e, g) => updateDrag(mode, g.dx),
                                onPanResponderRelease: (_e, g) => endDrag(mode, g.dx, true),
                                onPanResponderTerminate: (_e, g) => endDrag(mode, g.dx, false),
                              });

                            const startResizePan = makeResizePan("resize-start");
                            const endResizePan = makeResizePan("resize-end");

                            const draggingThis = () => {
                              const d = activeDrag();
                              return d !== undefined && d.issueId === r().issue.id ? d : undefined;
                            };
                            const preview = computed(() => {
                              const d = draggingThis();
                              return d ? computeTimelineDrag(r().span, d.mode, d.deltaDays) : undefined;
                            });
                            const shownStartMs = () => preview()?.startMs ?? r().span.startMs;
                            const shownDurationDays = () => preview()?.durationDays ?? r().span.durationDays;
                            const barStartIdx = () => daysFrom(timeline().rangeStartMs, shownStartMs());
                            const barLeft = () => barStartIdx() * dayWidth() + 2;
                            const barWidth = () => Math.max(Math.max(18, dayWidth() - 4), shownDurationDays() * dayWidth() - 4);
                            const barTone = () => barToneOf(r());
                            const selected = () => isSelected(r().card.id) || preview() !== undefined;
                            const showCompactNumber = () => barWidth() >= 36;
                            const titleFitsInside = () => {
                              const numberW = fields().number ? estimateLabelWidth(`#${r().issue.number}`) + BAR_INNER_GAP : 0;
                              return BAR_INNER_PADDING + numberW + estimateLabelWidth(r().issue.title) <= barWidth();
                            };
                            const showFullTitle = () => barWidth() >= BAR_TITLE_INSIDE_MIN || titleFitsInside();

                            const barTop = () => Math.floor((rowHeight() - barHeight()) / 2);

                            return (
                              <View
                                testID={`timeline-lane-${r().issue.id}`}
                                class="absolute right-0 left-0 z-10 flex-row items-center border-b"
                                style={{
                                  top: rowIdx() * rowHeight(),
                                  height: rowHeight(),
                                  borderColor: mix("line", 0.45),
                                }}
                              >
                                <View
                                  {...bodyPan.panHandlers}
                                  role="button"
                                  testID="timeline-bar"
                                  accessibilityLabel={`#${r().issue.number} ${r().issue.title}`}
                                  tooltip={<Bubble text={barTooltipText(r())} />}
                                  onPress={() => {
                                    if (suppressNextPress || untracked(activeDrag) !== undefined) {
                                      suppressNextPress = false;
                                      return;
                                    }
                                    props.onOpen(r().card.id);
                                  }}
                                  class={`group absolute flex-row items-center overflow-hidden rounded-md border bg-page ${showFullTitle() ? "gap-1.5 px-2" : "justify-center px-1.5"} ${
                                    r().span.rolledUp && !r().span.hasExplicitStart && !r().span.hasExplicitDue ? "border-dashed" : ""
                                  } ${motionClass("transition-transform duration-120 ease-out")} focus-visible:outline-2 focus-visible:outline-focus`}
                                  style={{
                                    left: barLeft(),
                                    top: barTop(),
                                    width: barWidth(),
                                    height: barHeight(),
                                    borderColor: barBorderColor(barTone(), selected()),
                                  }}
                                >
                                  <View class="pointer-events-none absolute inset-0" style={{ backgroundColor: barFillColor(barTone()) }} />
                                  <View
                                    {...startResizePan.panHandlers}
                                    testID="timeline-resize-start"
                                    class="absolute top-0 bottom-0 left-0 z-10 w-1.5 cursor-col-resize items-center justify-center rounded-l-md"
                                  >
                                    <View
                                      class={`h-3 w-0.5 rounded-full ${
                                        draggingThis()?.mode === "resize-start" ? "bg-accent" : "bg-transparent group-hover:bg-line-strong"
                                      }`}
                                    />
                                  </View>

                                  <If when={showCompactNumber() && fields().number}>
                                    <Text class="shrink-0 text-2xs font-medium text-ink tabular-nums">{`#${r().issue.number}`}</Text>
                                  </If>
                                  <If when={showFullTitle()}>
                                    <Text class="min-w-0 flex-1 truncate text-2xs font-medium text-ink">{r().issue.title}</Text>
                                  </If>

                                  <View
                                    {...endResizePan.panHandlers}
                                    testID="timeline-resize-end"
                                    class="absolute top-0 right-0 bottom-0 z-10 w-1.5 cursor-col-resize items-center justify-center rounded-r-md"
                                  >
                                    <View
                                      class={`h-3 w-0.5 rounded-full ${
                                        draggingThis()?.mode === "resize-end" ? "bg-accent" : "bg-transparent group-hover:bg-line-strong"
                                      }`}
                                    />
                                  </View>
                                </View>

                                <If when={!showFullTitle() && !preview()}>
                                  <View
                                    role="button"
                                    testID="timeline-bar-external-label"
                                    accessibilityLabel={`#${r().issue.number} ${r().issue.title}`}
                                    tooltip={<Bubble text={barTooltipText(r())} />}
                                    onPress={() => props.onOpen(r().card.id)}
                                    class="absolute flex-row items-center gap-1 rounded-sm bg-page px-1.5 hover:bg-hover"
                                    style={{
                                      left: barLeft() + barWidth() + 6,
                                      top: barTop(),
                                      height: barHeight(),
                                      maxWidth: Math.max(96, totalGridWidth() - (barLeft() + barWidth() + 14)),
                                    }}
                                  >
                                    <If when={!showCompactNumber() && fields().number}>
                                      <Text class="shrink-0 text-2xs font-medium text-faint tabular-nums">{`#${r().issue.number}`}</Text>
                                    </If>
                                    <Text class="min-w-0 shrink truncate text-2xs font-medium text-ink">{r().issue.title}</Text>
                                  </View>
                                </If>

                                <If when={preview()}>
                                  {(p) => (
                                    <View
                                      testID="timeline-drag-pill"
                                      class="pointer-events-none absolute z-20 rounded-md border border-accent bg-elevated px-1.5 py-0.5 shadow-float"
                                      style={{ left: barLeft() + barWidth() + 6 }}
                                    >
                                      <Text class="text-2xs font-medium text-ink tabular-nums">{formatDateSpan(p().startMs, p().endMs)}</Text>
                                    </View>
                                  )}
                                </If>
                              </View>
                            );
                          }}
                        </Each>
                      </View>
                    </View>
                  </Scroll>
                </View>
              </Scroll>
            </If>

            {/* Collapsible Unscheduled Issues Drawer */}
            <If when={unscheduledVisible() && timeline().unscheduled.length > 0}>
              <View testID="timeline-unscheduled-list" class="max-h-52 shrink-0 border-t border-line bg-side">
                <View class="h-8 flex-row items-center justify-between border-b border-line px-4">
                  <View class="flex-row items-center gap-1.5">
                    <Text class="text-xs font-semibold text-muted">{t("web.issue.timeline.unscheduledTitle")}</Text>
                    <CountPill count={timeline().unscheduled.length} />
                  </View>
                  <If when={timeline().rows.length > 0}>
                    <IconButton
                      testid="timeline-unscheduled-close"
                      icon="close"
                      size={12}
                      label={t("web.issue.sheet.less")}
                      onClick={() => showUnscheduled.set(false)}
                    />
                  </If>
                </View>
                <Scroll class="min-h-0 max-h-44 shrink" contentClass="px-2 py-1">
                  <List viewport="parent" each={timeline().unscheduled} keyExtractor={(c) => c.id} estimatedItemSize={32}>
                    {(c) => (
                      <View testID="timeline-unscheduled-item" class="flex-row items-center justify-between gap-2 rounded-md px-2 py-1.5 hover:bg-hover">
                        <View role="button" onPress={() => props.onOpen(c().id)} class="min-w-0 flex-1 flex-row items-center gap-2">
                          <StatusMark status={c().issue.status} size={13} />
                          <Text class="shrink-0 text-2xs text-faint tabular-nums">{`#${c().issue.number}`}</Text>
                          <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{c().issue.title}</Text>
                        </View>
                        <Button
                          size="compact"
                          tone="plain"
                          icon="calendar"
                          testID={`timeline-schedule-today-${c().issue.id}`}
                          onPress={() => scheduleToday(c().issue)}
                        >
                          {t("web.issue.timeline.scheduleToday")}
                        </Button>
                      </View>
                    )}
                  </List>
                </Scroll>
              </View>
            </If>
          </View>
        </If>
      </View>
    </If>
  );
}
