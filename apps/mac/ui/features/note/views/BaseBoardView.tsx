import { computed, PanResponder, Scroll, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { BaseCellValue, BaseColumn, BaseGroupSnapshot, BaseRow } from "@vibevalley/protocol";

import { Icon } from "../../../design/Icon";
import { Pressable } from "../../../design/layout";
import { Dot } from "../../../design/Tag";
import { mix } from "../../../design/tone";
import { findSelectOption, optionToneLook, rowTitleOf } from "./baseModel";

interface BoxBounds {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

const BOARD_LANE_WIDTH = 256;
const BOARD_GAP = 12;

export function BaseBoardView(props: {
  readonly groups: readonly BaseGroupSnapshot[];
  readonly groupColumnId?: string | undefined;
  readonly groupColumn?: BaseColumn | undefined;
  readonly rowsById: ReadonlyMap<string, BaseRow>;
  readonly titleColumnId: string | undefined;
  readonly isRowSelected: (rowId: string) => boolean;
  readonly isGlobalBusy: () => boolean;
  readonly previewColumnsOf: (row: BaseRow) => readonly BaseColumn[];
  readonly formatPreviewCell: (row: BaseRow, col: BaseColumn) => string;
  readonly onSelectRow: (rowId: string) => void;
  readonly onCommitCell: (row: BaseRow, colId: string, next: BaseCellValue | undefined) => void;
  readonly onAddRow: (initialCells?: Readonly<Record<string, BaseCellValue>>) => void;
}) {
  const boardViewportWidth = signal(0);
  const draggingCard = signal<{ readonly rowId: string; readonly fromLane: string } | undefined>(undefined);
  const dropLaneKey = signal<string | undefined>(undefined);
  const laneLayouts = new Map<string, BoxBounds>();
  const laneLabel = (g: BaseGroupSnapshot) => (g.uncategorized === true ? t("web.note.base.uncategorized") : g.label);

  const boardOverflows = computed(() => {
    const avail = boardViewportWidth();
    const need = props.groups.length * (BOARD_LANE_WIDTH + BOARD_GAP) - BOARD_GAP + 2 * BOARD_GAP;
    return avail > 0 && need > avail + 2;
  });

  return (
    <Pressable
      role="region"
      testID="base-board-view"
      class="relative min-h-0 min-w-0 w-full flex-1"
      onLayout={(e) => {
        const w = Math.floor(e.bounds.size.width);
        if (w !== untracked(boardViewportWidth)) boardViewportWidth.set(w);
      }}
    >
      <Scroll horizontal testID="base-board-scroll" class="min-h-0 min-w-0 w-full flex-1" contentClass="min-h-full flex-row items-start gap-3 p-3">
        <Each of={props.groups} key={(g) => g.key}>
          {(group) => {
            const opt = () => {
              const col = props.groupColumn;
              return col ? findSelectOption(col, group().key) : undefined;
            };
            const toneLook = () => optionToneLook(opt()?.color);
            return (
              <View
                testID={`base-board-lane-${group().key}`}
                onLayout={(e) => {
                  laneLayouts.set(group().key, {
                    x: e.bounds.origin.x,
                    y: e.bounds.origin.y,
                    width: e.bounds.size.width,
                    height: e.bounds.size.height,
                  });
                }}
                class={`w-64 min-w-64 shrink-0 gap-2 rounded-lg p-1.5 ${dropLaneKey() === group().key ? "bg-selected" : "bg-side"}`}
                style={{ width: BOARD_LANE_WIDTH, minWidth: BOARD_LANE_WIDTH }}
              >
                <View class="h-6 flex-row items-center gap-1.5 px-1.5">
                  <If when={props.groupColumn !== undefined}>
                    <Dot tone={toneLook().dot} size={7} ring={false} />
                  </If>
                  <Text class="min-w-0 shrink truncate text-xs font-semibold text-ink">{laneLabel(group())}</Text>
                  <Text class="text-2xs text-faint tabular-nums">{String(group().count)}</Text>
                </View>

                <View class="gap-2">
                  <Each of={group().rowIds} key={(id) => id}>
                    {(rowId) => {
                      const row = () => props.rowsById.get(rowId());
                      const cardPan = PanResponder.create({
                        onStartShouldSetPanResponder: () => false,
                        onMoveShouldSetPanResponder: (_, g) => Math.hypot(g.dx, g.dy) > 8,
                        onPanResponderGrant: () => {
                          draggingCard.set({ rowId: rowId(), fromLane: group().key });
                          dropLaneKey.set(group().key);
                        },
                        onPanResponderMove: (_, g) => {
                          const ownLane = laneLayouts.get(group().key);
                          if (!ownLane) return;
                          const px = ownLane.x + ownLane.width / 2 + g.dx;
                          let hitLane = group().key;
                          for (const [lKey, b] of laneLayouts) {
                            if (px >= b.x && px <= b.x + b.width) {
                              hitLane = lKey;
                              break;
                            }
                          }
                          dropLaneKey.set(hitLane);
                        },
                        onPanResponderRelease: () => {
                          const drag = untracked(draggingCard);
                          const targetLane = untracked(dropLaneKey);
                          draggingCard.set(undefined);
                          dropLaneKey.set(undefined);
                          const targetRow = props.rowsById.get(rowId());
                          const gid = props.groupColumnId;
                          const lane = targetLane === undefined ? undefined : props.groups.find((g) => g.key === targetLane);
                          if (drag && lane && targetLane !== drag.fromLane && targetRow && gid !== undefined) {
                            if (lane.uncategorized === true) props.onCommitCell(targetRow, gid, undefined);
                            else if (lane.cell) props.onCommitCell(targetRow, gid, lane.cell);
                          }
                        },
                      });

                      return (
                        <If when={row()}>
                          {(r) => (
                            <View
                              role="button"
                              testID={`base-board-card-${r().id}`}
                              {...cardPan.panHandlers}
                              onPress={() => props.onSelectRow(r().id)}
                              class={`gap-1.5 rounded-md border p-2.5 ${
                                props.isRowSelected(r().id) ? "border-accent bg-selected" : "border-line bg-page hover:border-faint"
                              }`}
                            >
                              <View class="flex-row items-center justify-between gap-2">
                                <Text class="min-w-0 flex-1 truncate text-sm font-medium text-ink">{rowTitleOf(r(), props.titleColumnId)}</Text>
                                <If when={r().noteId}>
                                  <Icon name="notes" size={12} tone="accent" />
                                </If>
                              </View>
                              <If when={props.previewColumnsOf(r()).length > 0}>
                                <View class="gap-1">
                                  <Each of={props.previewColumnsOf(r())} key={(c) => c.id}>
                                    {(col) => (
                                      <View class="flex-row items-center gap-2">
                                        <Text class="w-16 shrink-0 truncate text-2xs text-faint">{col().name}</Text>
                                        <Text class="min-w-0 flex-1 truncate text-xs text-ink">{props.formatPreviewCell(r(), col()) || "—"}</Text>
                                      </View>
                                    )}
                                  </Each>
                                </View>
                              </If>
                            </View>
                          )}
                        </If>
                      );
                    }}
                  </Each>
                </View>
                <View
                  role="button"
                  testID={`base-board-add-${group().key}`}
                  accessibilityLabel={t("web.note.base.addRow")}
                  onPress={() => {
                    if (props.isGlobalBusy()) return;
                    const gid = props.groupColumnId;
                    const cell = group().cell;
                    props.onAddRow(gid !== undefined && cell ? { [gid]: cell } : undefined);
                  }}
                  class="h-7 flex-row items-center gap-1.5 rounded-md px-1.5 hover:bg-hover"
                >
                  <Icon name="add" size={12} tone="faint" />
                  <Text class="text-xs text-faint">{t("web.note.base.addRowInline")}</Text>
                </View>
              </View>
            );
          }}
        </Each>
      </Scroll>
      <If when={boardOverflows()}>
        <View
          testID="base-board-overflow-hint"
          class="pointer-events-none absolute top-0 right-0 bottom-0 w-10 items-center justify-center"
          style={{ backgroundColor: mix("page", 0.7) }}
        >
          <Icon name="next" size={14} tone="faint" />
        </View>
      </If>
    </Pressable>
  );
}
