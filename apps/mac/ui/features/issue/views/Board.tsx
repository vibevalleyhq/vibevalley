import { computed, effect, Scroll, signal, Text, untracked, View, windowSize, type ScrollRef } from "nsh";

import { t } from "@vibevalley/i18n";
import { isClosedIssueStatus } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { FilterEmptyArt, IssueBoardArt } from "../../../design/EmptyArt";
import { Icon } from "../../../design/Icon";
import { Empty } from "../../../design/layout";
import { mix } from "../../../design/tone";
import { createSelector } from "../../../infra/base/selector";
import { type BoardCard, type Lane, laneCountOf, laneLabel, lanes } from "../model/cards";
import { type GroupBy, groupCards } from "../model/display";
import { useIssues } from "../model/history";
import { buildIssueIndex } from "../model/meta";
import { CardSurface } from "./board/CardView";
import {
  BOARD_COLLAPSED_LANE_WIDTH,
  BOARD_LANE_GAP,
  BOARD_PAD_X,
  boardLaneWidth,
  type BoardProps,
  createDrag,
  type DragGhost,
  type DragState,
  type DragTargets,
  dragDropOutcome,
  dragTransition,
  initialDragState,
  isNewLane,
} from "./board/dragFsm";
import { EmptyNote, LaneHeader, LaneView, OlderLink, SwimlaneCell } from "./board/LaneView";
import { IssueGroupHeader, useGroupLabel } from "./IssueMetaControls";

export {
  BOARD_LANE_GAP,
  BOARD_PAD_X,
  boardLaneWidth,
  type BoardProps,
  type DragGhost,
  type DragState,
  type DragTargets,
  dragDropOutcome,
  dragTransition,
  EmptyNote,
  initialDragState,
  OlderLink,
};

/** Six lanes to drag between; narrower than 700, one lane at a time behind tabs. */
export function IssueBoard(props: BoardProps) {
  const lane = signal<Lane>(
    untracked(() => {
      const selectedLane = props.cards.find((card) => card.id === props.selected)?.lane;
      if (selectedLane) return selectedLane;
      return lanes.find((l) => props.cards.some((c) => c.lane === l)) ?? "todo";
    }),
  );
  const narrow = computed(() => windowSize().width < 700);
  const scrollWidth = signal<number | undefined>(undefined);
  const folded = signal<ReadonlySet<string>>(new Set());
  const toggledLanes = signal<ReadonlySet<Lane>>(new Set());
  const issues = useIssues();
  const issueIndex = computed(() => buildIssueIndex(props.allIssues ?? issues()));
  const isSelected = createSelector(() => props.selected);
  const groupLabel = useGroupLabel();
  const effectiveGroupBy = computed<GroupBy>(() => props.groupBy ?? "none");
  const compact = computed(() => props.density === "compact");
  const fold = (key: string) => {
    const next = new Set(folded());
    if (next.has(key)) next.delete(key);
    else next.add(key);
    folded.set(next);
  };
  const toggleLaneCollapse = (l: Lane) => {
    const next = new Set(toggledLanes());
    if (next.has(l)) next.delete(l);
    else next.add(l);
    toggledLanes.set(next);
  };
  const availableBoardWidth = computed(() => {
    const measured = scrollWidth();
    if (measured !== undefined && measured > 0) return measured;
    const w = windowSize().width;
    const railW = w < 640 ? 68 : 76;
    return Math.max(240, w - railW - BOARD_PAD_X * 2);
  });
  const scrollOffsetX = signal(0);
  let boardScrollRef: ScrollRef | undefined;
  let scrolledInitialLane = false;
  const drag = createDrag(() => props);
  const bindBoardScroll = (el: ScrollRef) => {
    boardScrollRef = el;
    drag.setScroll(
      el,
      () => untracked(scrollOffsetX),
      () => untracked(scrollWidth) ?? windowSize().width,
    );
  };
  const cardsByLane = computed<Record<Lane, BoardCard[]>>(() => {
    const grouped: Record<Lane, BoardCard[]> = { backlog: [], todo: [], in_progress: [], in_review: [], done: [], canceled: [] };
    for (const c of props.cards) grouped[c.lane].push(c);
    return grouped;
  });
  const groups = computed(() => (effectiveGroupBy() === "none" ? [] : groupCards(props.cards, effectiveGroupBy(), props.allIssues ?? issues())));
  const laneCounts = computed<Record<Lane, number>>(() => ({
    backlog: laneCountOf("backlog", props.cards, props.summary, props.filtered === true, props.older),
    todo: laneCountOf("todo", props.cards, props.summary, props.filtered === true, props.older),
    in_progress: laneCountOf("in_progress", props.cards, props.summary, props.filtered === true, props.older),
    in_review: laneCountOf("in_review", props.cards, props.summary, props.filtered === true, props.older),
    done: laneCountOf("done", props.cards, props.summary, props.filtered === true, props.older),
    canceled: laneCountOf("canceled", props.cards, props.summary, props.filtered === true, props.older),
  }));
  const primaryEmptyLane = computed<Lane | undefined>(() => {
    const byLane = cardsByLane();
    if (byLane.todo.length === 0) return "todo";
    return lanes.find((l) => byLane[l].length === 0);
  });
  const laneCollapsed = computed<Record<Lane, boolean>>(() => {
    const toggled = toggledLanes();
    const byLane = cardsByLane();
    const counts = laneCounts();
    const allEmpty = props.cards.length === 0;
    const hasOpenCards = lanes.some((l) => !isClosedIssueStatus(l) && byLane[l].length > 0);
    const primary = primaryEmptyLane();
    const result: Record<Lane, boolean> = { backlog: false, todo: false, in_progress: false, in_review: false, done: false, canceled: false };
    for (const l of lanes) {
      if (narrow() || props.loading) {
        result[l] = false;
        continue;
      }
      if (allEmpty) {
        result[l] = l !== primary && !toggled.has(l);
        continue;
      }
      const isEmptyLane = byLane[l].length === 0 && counts[l] === 0;
      const defaultCollapsed = isEmptyLane || (hasOpenCards && isClosedIssueStatus(l));
      result[l] = toggled.has(l) ? !defaultCollapsed : defaultCollapsed;
    }
    return result;
  });
  const collapsedCount = computed(() => lanes.filter((l) => laneCollapsed()[l]).length);
  const expandedCount = computed(() => lanes.length - collapsedCount());
  const laneWidth = computed(() => {
    const exp = expandedCount();
    const col = collapsedCount();
    if (exp <= 0) return boardLaneWidth(availableBoardWidth(), lanes.length);
    const remaining = Math.max(240, availableBoardWidth() - col * (BOARD_COLLAPSED_LANE_WIDTH + BOARD_LANE_GAP));
    return boardLaneWidth(remaining, exp);
  });
  const totalContentWidth = computed(() => {
    if (effectiveGroupBy() !== "none") {
      return lanes.length * laneWidth() + (lanes.length - 1) * BOARD_LANE_GAP + 16;
    }
    return collapsedCount() * BOARD_COLLAPSED_LANE_WIDTH + expandedCount() * laneWidth() + (lanes.length - 1) * BOARD_LANE_GAP + 16;
  });
  const hasMoreRight = computed(() => !narrow() && totalContentWidth() - scrollOffsetX() - availableBoardWidth() > 4);
  effect(() => {
    if (narrow() || props.loading || scrolledInitialLane || !boardScrollRef) return;
    if (totalContentWidth() <= availableBoardWidth()) return;
    const byLane = cardsByLane();
    const firstNonEmptyIdx = lanes.findIndex((l) => byLane[l].length > 0);
    if (firstNonEmptyIdx <= 0) {
      scrolledInitialLane = true;
      return;
    }
    const collapsed = laneCollapsed();
    const lw = laneWidth();
    let offsetX = 0;
    for (let i = 0; i < firstNonEmptyIdx; i++) {
      const l = lanes[i];
      if (l !== undefined) offsetX += (collapsed[l] ? BOARD_COLLAPSED_LANE_WIDTH : lw) + BOARD_LANE_GAP;
    }
    if (offsetX > 0) {
      boardScrollRef.scrollTo({ x: offsetX, animated: false });
      scrollOffsetX.set(offsetX);
    }
    scrolledInitialLane = true;
  });
  return (
    <View testID="issue-board" ref={drag.setRoot} class={`min-h-0 min-w-0 flex-1 overflow-hidden py-3 ${narrow() ? "px-4" : "px-3"}`}>
      <If when={narrow()}>
        <View accessibilityLabel={t("web.issue.board.whichLane")} class="mb-2.5 flex-row gap-0.5 rounded-md border border-line bg-side p-0.5">
          <Each of={lanes} key={(l) => l}>
            {(l) => (
              <View
                testID={`board-lane-tab-${l()}`}
                onPress={() => lane.set(l())}
                role="tab"
                accessibilityState={{ selected: lane() === l() }}
                class={`h-7 flex-1 flex-row items-center justify-center gap-1 rounded-sm px-1.5 ${lane() === l() ? "bg-elevated shadow-raise" : "hover:bg-hover"}`}
              >
                <Text class={`truncate text-xs font-medium ${lane() === l() ? "text-ink" : "text-muted"}`}>{laneLabel[l()]}</Text>
                <Text
                  testID={`board-lane-tab-count-${l()}`}
                  class={`text-2xs ${lane() === l() ? "text-muted" : "text-faint"}`}
                  style={{ fontVariant: ["tabular-nums"] }}
                >
                  {String(laneCounts()[l()])}
                </Text>
              </View>
            )}
          </Each>
        </View>
      </If>
      <If
        when={effectiveGroupBy() !== "none"}
        else={
          <If
            when={narrow()}
            else={
              <View class="relative min-h-0 min-w-0 flex-1">
                <Scroll
                  ref={bindBoardScroll}
                  testID="board-scroll"
                  horizontal
                  onScroll={(e) => scrollOffsetX.set(e.offset.x)}
                  onLayout={(e) => {
                    const w = Math.floor(e.bounds.size.width);
                    if (w > 0 && w !== untracked(scrollWidth)) scrollWidth.set(w);
                  }}
                  class="min-h-0 min-w-0 w-full flex-1"
                  // The extra left point lines the first lane up with the toolbar without narrowing the measured width the lanes are sized by.
                  contentClass="min-h-full flex-row gap-2.5 pr-3 pl-1"
                >
                  <Each of={lanes} key={(l) => l}>
                    {(l) => (
                      <LaneView
                        board={props}
                        lane={l()}
                        narrow={false}
                        laneWidth={laneWidth()}
                        cards={cardsByLane()[l()]}
                        count={laneCounts()[l()]}
                        collapsed={laneCollapsed()[l()]}
                        onToggleCollapse={() => toggleLaneCollapse(l())}
                        emptyMode={l() === primaryEmptyLane() ? "full" : "quiet"}
                        showClear={props.filtered === true && props.cards.length === 0 && props.onClearFilter !== undefined && l() === primaryEmptyLane()}
                        drag={drag}
                        issueIndex={issueIndex()}
                        isSelected={isSelected}
                      />
                    )}
                  </Each>
                </Scroll>
                <If when={hasMoreRight()}>
                  <View testID="board-scroll-right-hint" class="pointer-events-none absolute top-0 right-0 bottom-0 w-9 flex-row items-center">
                    <View class="h-full flex-1" style={{ backgroundColor: mix("page", 0.15) }} />
                    <View class="h-full flex-1" style={{ backgroundColor: mix("page", 0.45) }} />
                    <View class="h-full flex-1" style={{ backgroundColor: mix("page", 0.78) }} />
                    <View class="h-full w-4 items-center justify-center" style={{ backgroundColor: mix("page", 0.94) }}>
                      <Icon name="next" size={12} tone="muted" />
                    </View>
                  </View>
                </If>
              </View>
            }
          >
            <View class="min-h-0 flex-1 flex-row gap-2.5">
              <Each of={lanes} key={(l) => l}>
                {(l) => (
                  <If when={l() === lane()}>
                    <LaneView
                      board={props}
                      lane={l()}
                      narrow
                      laneWidth={laneWidth()}
                      cards={cardsByLane()[l()]}
                      count={laneCounts()[l()]}
                      showClear={props.filtered === true && props.cards.length === 0 && props.onClearFilter !== undefined && l() === lane()}
                      drag={drag}
                      issueIndex={issueIndex()}
                      isSelected={isSelected}
                    />
                  </If>
                )}
              </Each>
            </View>
          </If>
        }
      >
        <Scroll
          ref={bindBoardScroll}
          testID="board-scroll"
          horizontal={!narrow()}
          onScroll={(e) => scrollOffsetX.set(e.offset.x)}
          onLayout={(e) => {
            const w = Math.floor(e.bounds.size.width);
            if (w > 0 && w !== untracked(scrollWidth)) scrollWidth.set(w);
          }}
          class="min-h-0 min-w-0 w-full flex-1"
          contentClass={narrow() ? "min-h-full flex-col gap-2" : "min-h-full flex-row pr-3 pl-1"}
        >
          <View class="min-h-full flex-1 flex-col gap-2">
            <If when={!narrow()}>
              <View class="shrink-0 flex-row gap-2.5">
                <Each of={lanes} key={(l) => l}>
                  {(l) => (
                    <View class="rounded-lg bg-side px-2.5 py-0.5" style={{ width: laneWidth() }}>
                      <LaneHeader
                        lane={l()}
                        count={laneCounts()[l()]}
                        showNew={isNewLane(l())}
                        newButtonTestId={l() === "todo" ? "issue-new" : `issue-new-${l()}`}
                        onNew={() => props.onNew(l())}
                      />
                    </View>
                  )}
                </Each>
              </View>
            </If>
            <Scroll testID="board-grouped-scroll" class="min-h-0 flex-1" contentClass="gap-2.5 pb-2">
              <If when={!props.loading} else={<Text class="px-1 text-xs text-faint">{t("web.issue.reading")}</Text>}>
                <If
                  when={groups().length > 0}
                  else={
                    <View class="py-4">
                      <Empty
                        testid="board-grouped-empty"
                        icon={props.filtered === true ? "search" : "issues"}
                        variant={props.filtered === true ? "filtered" : "firstRun"}
                        illustration={
                          <If when={props.filtered === true} else={<IssueBoardArt />}>
                            <FilterEmptyArt />
                          </If>
                        }
                        title={props.filtered === true ? t("web.issue.list.emptyFilteredTitle") : t("web.issue.list.emptyTitle")}
                        description={props.filtered === true ? t("web.issue.board.emptyGuide.filtered") : t("web.issue.list.empty")}
                        action={
                          <If when={props.filtered === true && props.onClearFilter !== undefined}>
                            <Button size="compact" tone="plain" icon="close" testID="board-clear-filter" onPress={() => props.onClearFilter?.()}>
                              {t("web.issue.page.clear")}
                            </Button>
                          </If>
                        }
                      />
                    </View>
                  }
                >
                  <Each of={groups()} key={(g) => g.key}>
                    {(g) => {
                      const isFolded = computed(() => folded().has(g().key));
                      const label = computed(() => groupLabel()(effectiveGroupBy(), g().key, g().parent, g().owner));
                      const groupByLane = computed<Record<Lane, BoardCard[]>>(() => {
                        const map: Record<Lane, BoardCard[]> = { backlog: [], todo: [], in_progress: [], in_review: [], done: [], canceled: [] };
                        for (const c of g().cards) map[c.lane].push(c);
                        return map;
                      });
                      return (
                        <View testID="issue-group" accessibilityLabel={label()} class="overflow-hidden rounded-xl border border-line bg-page">
                          <View class={`h-8.5 flex-row items-center ${!isFolded() ? "border-b border-line bg-side" : "rounded-xl bg-side"}`}>
                            <IssueGroupHeader
                              testid={`issue-group-${g().key || "none"}`}
                              label={label()}
                              count={g().cards.length}
                              expanded={!isFolded()}
                              empty={g().cards.length === 0}
                              groupBy={effectiveGroupBy()}
                              groupKey={g().key}
                              owner={g().owner}
                              priority={g().priority}
                              onToggle={() => fold(g().key)}
                            />
                          </View>
                          <If when={!isFolded()}>
                            <View testID="issue-group-body" class="flex-row gap-2.5 py-2">
                              <If
                                when={narrow()}
                                else={
                                  <Each of={lanes} key={(l) => l}>
                                    {(l) => (
                                      <SwimlaneCell
                                        board={props}
                                        groupKey={g().key}
                                        lane={l()}
                                        narrow={false}
                                        laneWidth={laneWidth()}
                                        cards={groupByLane()[l()]}
                                        drag={drag}
                                        issueIndex={issueIndex()}
                                        isSelected={isSelected}
                                      />
                                    )}
                                  </Each>
                                }
                              >
                                <SwimlaneCell
                                  board={props}
                                  groupKey={g().key}
                                  lane={lane()}
                                  narrow
                                  laneWidth={laneWidth()}
                                  cards={groupByLane()[lane()]}
                                  drag={drag}
                                  issueIndex={issueIndex()}
                                  isSelected={isSelected}
                                />
                              </If>
                            </View>
                          </If>
                        </View>
                      );
                    }}
                  </Each>
                </If>
              </If>
            </Scroll>
          </View>
        </Scroll>
      </If>
      <If when={drag.ghost()}>
        {(g) => (
          <View
            testID="drag-ghost"
            class={`absolute overflow-hidden rounded-lg border border-accent bg-elevated shadow-float ${compact() ? "px-2.5 py-1.5" : "px-3 py-2.5"}`}
            style={{
              left: g().at.x - g().origin.x - g().dx,
              top: g().at.y - g().origin.y - g().dy,
              width: g().w,
              minHeight: g().h,
              opacity: 0.96,
              pointerEvents: "none",
            }}
          >
            <CardSurface
              card={g().card}
              hierarchy={props.hierarchy}
              density={props.density}
              fields={props.fields}
              allIssues={props.allIssues}
              issueIndex={issueIndex()}
              interactive={false}
            />
          </View>
        )}
      </If>
    </View>
  );
}
