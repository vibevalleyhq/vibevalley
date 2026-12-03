import { computed, effect, keymap, Scroll, signal, Text, untracked, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";

import { Icon } from "../../../design/Icon";
import { FloatingPanel } from "../../../design/Layer";
import { Kbd } from "../../../design/layout";
import { useVdpNode } from "../../../infra/vdpProbe";
import {
  filterSlashCommands,
  groupSlashCommands,
  partitionSlashCommands,
  setPendingSlashColumnCount,
  slashCommandDesc,
  slashCommandLabel,
  type SlashCommandItem,
} from "./docOps";

interface SlashMenuProps {
  readonly open: boolean;
  readonly query: string;
  readonly placement?: "bottom" | "top" | undefined;
  readonly excludeColumns?: boolean | undefined;
  readonly testID?: string | undefined;
  readonly onSelect: (item: SlashCommandItem) => void;
  readonly onClose: () => void;
}

export function SlashMenu(props: SlashMenuProps) {
  const activeIndex = signal(0);
  const showMore = signal(false);

  const hasQuery = computed(() => props.query.trim().length > 0);
  const filtered = computed(() => {
    const base = filterSlashCommands(props.query);
    return props.excludeColumns === true ? base.filter((item) => item.type !== "columns") : base;
  });
  const hasSecondary = computed(() => filtered().some((item) => item.secondary === true));
  const partitioned = computed(() => partitionSlashCommands(filtered(), { query: props.query, expanded: showMore() }));
  const grouped = computed(() => groupSlashCommands(partitioned().visible));
  const flatItems = computed(() => grouped().flatMap((g) => g.items));

  effect(() => {
    if (!props.open) {
      showMore.set(false);
      setPendingSlashColumnCount(undefined);
      return;
    }
    const active = flatItems()[activeIndex()];
    setPendingSlashColumnCount(active?.columnCount);
  });

  effect(() => {
    const len = flatItems().length;
    if (len === 0) {
      activeIndex.set(0);
    } else if (untracked(activeIndex) >= len) {
      activeIndex.set(0);
    }
  });

  effect(() => {
    const _q = props.query;
    void _q;
    activeIndex.set(0);
  });

  const isNavActive = computed(() => props.open && flatItems().length > 0);
  effect(() => {
    if (!isNavActive()) return;
    return keymap.bind(
      {
        up: () => {
          const list = untracked(flatItems);
          if (list.length === 0) return;
          activeIndex.set((untracked(activeIndex) - 1 + list.length) % list.length);
        },
        down: () => {
          const list = untracked(flatItems);
          if (list.length === 0) return;
          activeIndex.set((untracked(activeIndex) + 1) % list.length);
        },
        enter: () => {
          const list = untracked(flatItems);
          const chosen = list[untracked(activeIndex)];
          if (chosen !== undefined) {
            setPendingSlashColumnCount(chosen.columnCount);
            props.onSelect(chosen);
          }
        },
        escape: () => props.onClose(),
      },
      { when: "always" },
    );
  });

  const isOpenOnly = computed(() => props.open && flatItems().length === 0);
  effect(() => {
    if (!isOpenOnly()) return;
    return keymap.bind({ escape: () => props.onClose() }, { when: "always" });
  });

  let anchor: ViewRef | undefined;
  let surface: ViewRef | undefined;
  useVdpNode({ testId: untracked(() => props.testID ?? "doc-slash-menu"), role: "menu", getRef: () => surface });
  return (
    <>
      {/* Where the panel hangs: under the block, or over it near the window's bottom. */}
      <View
        ref={(el) => {
          anchor = el;
        }}
        class={props.placement === "top" ? "absolute top-0 left-0 size-0" : "absolute top-full left-0 size-0"}
      />
      <FloatingPanel
        open={props.open}
        name="doc-slash-menu"
        anchor={() => anchor}
        placement={props.placement === "top" ? "top" : "bottom"}
        align="start"
        offset={4}
        onClose={() => props.onClose()}
      >
        <View
          ref={(el) => {
            surface = el;
          }}
          testID={props.testID ?? "doc-slash-menu"}
          class="w-96 overflow-hidden rounded-lg border border-line-strong bg-elevated shadow-float"
        >
          <View class="flex-row items-center justify-between border-b border-line px-2.5 py-1.5">
            <Text class="text-2xs font-semibold text-muted">{t("web.note.doc.addBlock")}</Text>
            <If when={props.query.trim().length > 0}>
              <Text class="font-mono text-2xs text-accent">{`/${props.query}`}</Text>
            </If>
          </View>
          <Scroll class="max-h-72" contentClass="gap-1 p-1.5">
            <If
              when={grouped().length > 0}
              else={
                <View class="items-center px-3 py-4">
                  <Text class="text-xs text-faint">{t("web.base.table.empty")}</Text>
                </View>
              }
            >
              <Each of={grouped()} key={(group) => group.family}>
                {(group) => (
                  <View testID={`doc-slash-group-${group().family}`} class="gap-0.5">
                    <Text class="px-2 pt-1 pb-0.5 text-2xs font-semibold text-faint">{group().label}</Text>
                    <Each of={group().items} key={(item) => item.key}>
                      {(item) => {
                        const isActive = computed(() => flatItems()[activeIndex()]?.key === item().key);
                        return (
                          <View
                            role="button"
                            focusable={false}
                            testID={`doc-slash-item-${item().key}`}
                            accessibilityState={{ selected: isActive() }}
                            onPress={() => {
                              setPendingSlashColumnCount(item().columnCount);
                              props.onSelect(item());
                            }}
                            class={`flex-row items-center gap-2.5 rounded-md px-2 py-1.5 hover:bg-hover ${isActive() ? "bg-selected" : ""}`}
                          >
                            <View class="size-7 shrink-0 items-center justify-center rounded-sm border border-line bg-page">
                              <If when={item().headingLevel} else={<Icon name={item().icon} size={14} tone={isActive() ? "accent" : "muted"} />}>
                                {(lvl) => <Text class={`font-mono text-2xs font-bold ${isActive() ? "text-accent" : "text-muted"}`}>{`H${lvl()}`}</Text>}
                              </If>
                            </View>
                            <View class="min-w-0 flex-1 gap-0.5">
                              <Text class="truncate text-xs font-medium text-ink">{slashCommandLabel(item().key)}</Text>
                              <Text class="line-clamp-2 text-2xs text-faint">{slashCommandDesc(item().key)}</Text>
                            </View>
                            <If when={item().shortcut}>{(sc) => <Kbd size="sm">{sc()}</Kbd>}</If>
                          </View>
                        );
                      }}
                    </Each>
                  </View>
                )}
              </Each>
              <If when={!hasQuery() && hasSecondary()}>
                <View
                  role="button"
                  focusable={false}
                  testID="doc-slash-more"
                  onPress={() => showMore.set(!untracked(showMore))}
                  class="mt-0.5 flex-row items-center justify-center gap-1.5 rounded-md border border-line px-2 py-1.5 hover:bg-hover"
                >
                  <Icon name={showMore() ? "collapse" : "expand"} size={12} tone="muted" />
                  <Text class="text-2xs font-medium text-muted">
                    {showMore() ? t("web.note.doc.slashLess") : t("web.note.doc.slashMore", { n: partitioned().hiddenCount })}
                  </Text>
                </View>
              </If>
            </If>
          </Scroll>
        </View>
      </FloatingPanel>
    </>
  );
}
