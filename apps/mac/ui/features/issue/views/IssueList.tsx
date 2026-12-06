import { computed, List, Scroll, signal, Text, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import { isClosedIssueStatus, type ActorRef, type Issue } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { OrchestratorFace } from "../../../design/domain/Face";
import { FilterEmptyArt, IssueBoardArt } from "../../../design/EmptyArt";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { ActiveBar, Empty } from "../../../design/layout";
import { motionClass, motionDuration, motionOff } from "../../../design/motion";
import { CountPill } from "../../../design/Tag";
import { Bubble } from "../../../design/Tip";
import { mix, tone } from "../../../design/tone";
import { useOrchestrators } from "../../../infra/agents";
import { useNow } from "../../../infra/base/dom";
import { ago } from "../../../infra/base/format";
import { createSelector } from "../../../infra/base/selector";
import { createEffect } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import { type BoardCard, cardAgent, cardLivePulse, cardLook, cardRepo, closedShown, laneLabel, laneStatus } from "../model/cards";
import {
  type BoardDensity,
  defaultFields,
  formatCompactDateLabel,
  type GroupBy,
  groupCards,
  type Grouping,
  groupRows,
  type HierarchyMode,
  type IssueFieldVisibility,
  laneOrder,
  type Ordering,
  orderRows,
  type RowGroup,
  rowKeys,
} from "../model/display";
import { useIssues, useNameOf } from "../model/history";
import { buildIssueIndex, indexedBlockersOf, indexedChildrenOf, type IssueIndex } from "../model/meta";
import { EmptyNote, OlderLink } from "./Board";
import { BlockedByChips, CardChildRows, IssueGroupHeader, OwnerMark, ParentBadge, TagPills, useGroupLabel } from "./IssueMetaControls";
import { useLiveIssueWorkers } from "./liveWorkers";
import { AcceptanceMark, AgentFaceOf, CardFace, FlagChip, LiveWorkingFaces, NoFaceMark, PriorityMark, ProgressMark, StatusMark } from "./Marks";
import type { NewIssueAt } from "./NewIssue";
import { useWidth } from "./Sheet";

/** The quick add, with the group's repo or helper when grouped by one. */
export type ListAdd = (where: NewIssueAt) => void;

interface ListGroupSection {
  key: string;
  lane?: RowGroup<BoardCard>["lane"];
  rows: BoardCard[];
  owner?: ActorRef | undefined;
  priority?: Issue["priority"] | undefined;
  parent?: Issue | undefined;
}

/** The issues as rows, grouped as the user picked: Linear's list. A row opens the issue as a card does. */
export function IssueList(props: {
  cards: BoardCard[];
  allIssues?: readonly Issue[] | undefined;
  filtered?: boolean | undefined;
  loading: boolean;
  selected?: string | undefined;
  older: boolean;
  grouping: Grouping;
  groupBy?: GroupBy | undefined;
  hierarchy?: HierarchyMode | undefined;
  ordering: Ordering;
  density?: BoardDensity | undefined;
  fields?: IssueFieldVisibility | undefined;
  onOlder: () => void;
  onOpen: (id: string) => void;
  onAdd: ListAdd;
  onClearFilter?: (() => void) | undefined;
}) {
  useVdpNode({ testId: "issue-list", role: "region" });
  const folded = signal<ReadonlySet<string>>(new Set());
  const issues = useIssues();
  const resolvedIssues = computed(() => props.allIssues ?? issues());
  const issueIndex = computed(() => buildIssueIndex(resolvedIssues()));
  const isSelected = createSelector(() => props.selected);
  const nameOf = useNameOf();
  const groupLabel = useGroupLabel();
  const orchestrators = useOrchestrators();
  const orchestratorIds = computed(() => new Set(orchestrators().map((a) => a.id)));
  const isOrchestrator = (id: string) => orchestratorIds().has(id);
  const box = useWidth();
  const wide = computed(() => box.width() === 0 || box.width() >= 640);
  const compact = computed(() => props.density === "compact");
  const activeGroupBy = computed<GroupBy>(() => props.groupBy ?? "none");
  const groups = computed<ListGroupSection[]>(() => {
    const gb = activeGroupBy();
    if (gb !== "none") {
      return groupCards(props.cards, gb, resolvedIssues()).map((g) => ({
        key: g.key,
        rows: g.cards,
        owner: g.owner,
        priority: g.priority,
        parent: g.parent,
      }));
    }
    return groupRows(props.cards, props.grouping, rowKeys);
  });

  // Only where a new todo belongs: the backlog/todo group, a repo's, a helper's (not the orchestrator's), or the one group.
  const canAdd = (g: ListGroupSection) => {
    const gb = activeGroupBy();
    if (gb !== "none") {
      if (gb === "agent") return g.key !== "" && !isOrchestrator(g.key);
      return true;
    }
    return props.grouping === "status" ? g.lane === "backlog" || g.lane === "todo" : props.grouping === "agent" ? !isOrchestrator(g.key) : true;
  };
  const add = (g: ListGroupSection) => {
    const gb = activeGroupBy();
    if (gb !== "none") {
      props.onAdd(
        gb === "repo"
          ? { repo: g.key }
          : gb === "agent"
            ? { agent: g.key }
            : gb === "owner" && g.owner
              ? { owner: g.owner }
              : gb === "priority" && g.priority
                ? { priority: g.priority }
                : gb === "parent" && g.key
                  ? { parent: g.key }
                  : {},
      );
      return;
    }
    props.onAdd(
      props.grouping === "repo"
        ? { repo: g.key }
        : props.grouping === "agent"
          ? { agent: g.key }
          : props.grouping === "status" && g.lane
            ? { status: g.lane }
            : {},
    );
  };
  const fold = (key: string) => {
    const n = new Set(folded());
    if (n.has(key)) n.delete(key);
    else n.add(key);
    folded.set(n);
  };

  return (
    <If when={!props.loading} else={<EmptyNote>{t("web.issue.reading")}</EmptyNote>}>
      <Scroll testID="issue-list" class="min-h-0 flex-1" onLayout={box.onLayout}>
        <If
          when={props.cards.length > 0}
          else={
            <View class="min-h-72 flex-1 items-center justify-center p-6">
              <Empty
                testid="issue-list-empty"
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
                      <Button size="compact" tone="primary" icon="add" testID="issue-list-empty-new" onPress={() => props.onAdd({})}>
                        {t("web.issue.new.card")}
                      </Button>
                    }
                  >
                    {(clear) => (
                      <Button size="compact" icon="close" testID="issue-list-clear-filter" onPress={() => clear()()}>
                        {t("web.issue.page.clear")}
                      </Button>
                    )}
                  </If>
                }
              />
            </View>
          }
        >
          <View testID="issue-list-column" class={`w-full max-w-5xl self-center ${compact() ? "p-3" : "p-4"}`}>
            <Each of={groups()} key={(g) => g.key}>
              {(g) => {
                const groupLane = computed(() => g().lane);
                const ordered = computed(() => {
                  const l = groupLane();
                  return l ? laneOrder(l, g().rows, props.ordering) : orderRows(g().rows, props.ordering, rowKeys);
                });
                const isClosed = computed(() => {
                  const l = groupLane();
                  return l !== undefined && isClosedIssueStatus(l);
                });
                const folding = computed(() => isClosed() && !props.older && ordered().length > closedShown);
                const rows = computed(() => (folding() ? ordered().slice(0, closedShown) : ordered()));
                const hidden = computed(() => (folding() ? ordered().length - closedShown : 0));
                const isFolded = computed(() => folded().has(g().key));
                const showOlder = computed(() => hidden() > 0 || (isClosed() && props.older && g().rows.length > closedShown));
                const isEmpty = computed(() => rows().length === 0 && !showOlder());
                const showBody = computed(() => !isFolded() && !isEmpty());
                const label = computed(() => {
                  const gb = activeGroupBy();
                  if (gb !== "none") return groupLabel()(gb, g().key, g().parent, g().owner);
                  const l = groupLane();
                  return props.grouping === "status" && l
                    ? laneLabel[l]
                    : props.grouping === "repo"
                      ? g().key || t("web.issue.list.noRepo")
                      : props.grouping === "agent"
                        ? g().key
                          ? nameOf()(g().key)
                          : t("web.issue.noHelper")
                        : t("web.issue.list.all");
                });
                return (
                  <View
                    accessibilityLabel={label()}
                    testID="issue-group"
                    class={`${compact() ? "mb-2" : "mb-3"} overflow-hidden rounded-lg border border-line bg-page ${isEmpty() ? "opacity-75" : ""}`}
                  >
                    <View
                      class={`${compact() ? "h-7" : "h-8.5"} flex-row items-center pr-1.5 ${
                        isEmpty() ? "rounded-lg bg-page" : showBody() ? "border-b border-line bg-side" : "rounded-lg bg-side"
                      }`}
                    >
                      <If
                        when={activeGroupBy() !== "none"}
                        else={
                          <View
                            role="button"
                            testID={`issue-group-${g().key || "none"}`}
                            onPress={() => fold(g().key)}
                            accessibilityLabel={isFolded() ? t("web.issue.list.unfold", { group: label() }) : t("web.issue.list.fold", { group: label() })}
                            accessibilityState={{ expanded: showBody() }}
                            class="h-full min-w-0 flex-1 flex-row items-center gap-2 px-2.5 hover:bg-hover"
                          >
                            <View
                              class="w-4 shrink-0 items-center justify-center"
                              style={{
                                transform: [{ rotate: showBody() ? "90deg" : "0deg" }],
                                ...(motionOff() ? {} : { transitionProperty: "transform", transitionDuration: motionDuration(120) }),
                              }}
                            >
                              <Icon name="expand" size={10} tone="muted" />
                            </View>
                            <If when={props.grouping !== "none"}>
                              <View class="w-4 shrink-0 items-center justify-center">
                                <If when={props.grouping === "status" ? groupLane() : undefined}>{(l) => <StatusMark status={laneStatus[l()]} size={14} />}</If>
                                <If when={props.grouping === "repo"}>
                                  <Icon name="folder" size={14} tone="muted" />
                                </If>
                                <If when={props.grouping === "agent"}>
                                  <If when={g().key} else={<NoFaceMark size={14} />}>
                                    {(key) => (
                                      <If when={isOrchestrator(key())} else={<AgentFaceOf agent={key()} size={16} />}>
                                        <OrchestratorFace size={16} agent={key()} />
                                      </If>
                                    )}
                                  </If>
                                </If>
                              </View>
                            </If>
                            <Text class={`truncate text-xs font-semibold ${isEmpty() ? "text-muted" : "text-ink"}`}>{label()}</Text>
                            <CountPill count={g().rows.length} />
                          </View>
                        }
                      >
                        <IssueGroupHeader
                          testid={`issue-group-${g().key || "none"}`}
                          label={label()}
                          count={g().rows.length}
                          expanded={showBody()}
                          empty={isEmpty()}
                          groupBy={activeGroupBy()}
                          groupKey={g().key}
                          owner={g().owner}
                          priority={g().priority}
                          onToggle={() => fold(g().key)}
                        />
                      </If>
                      <If when={canAdd(g())}>
                        <IconButton
                          testid="issue-group-add"
                          icon="add"
                          size={14}
                          label={t("web.issue.list.writeIn", { group: label() })}
                          onClick={() => add(g())}
                        />
                      </If>
                    </View>
                    <If when={showBody()}>
                      <View testID="issue-group-body">
                        <List viewport="parent" each={rows()} keyExtractor={(c) => c.id} estimatedItemSize={compact() ? 32 : 40}>
                          {(c, i) => (
                            <Row
                              card={c()}
                              issueIndex={issueIndex()}
                              hierarchy={props.hierarchy}
                              density={props.density}
                              fields={props.fields}
                              wide={wide()}
                              selected={isSelected(c().id)}
                              showRepo={activeGroupBy() !== "repo" && props.grouping !== "repo"}
                              divider={i() < rows().length - 1 || showOlder()}
                              onOpen={props.onOpen}
                              nameOf={nameOf()}
                            />
                          )}
                        </List>
                        <If when={showOlder()}>
                          <View class="py-1.5">
                            <OlderLink hidden={hidden()} onClick={props.onOlder} />
                          </View>
                        </If>
                      </View>
                    </If>
                  </View>
                );
              }}
            </Each>
          </View>
        </If>
      </Scroll>
    </If>
  );
}

function Row(props: {
  card: BoardCard;
  issueIndex: IssueIndex;
  hierarchy?: HierarchyMode | undefined;
  density?: BoardDensity | undefined;
  fields?: IssueFieldVisibility | undefined;
  wide: boolean;
  selected: boolean;
  showRepo: boolean;
  divider: boolean;
  onOpen: (id: string) => void;
  nameOf: (id: string) => string;
}) {
  const now = useNow(30_000);
  const look = computed(() => cardLook(props.card, props.nameOf, props.issueIndex.byId, now()));
  const pulse = computed(() => cardLivePulse(props.card, now()));
  const repo = computed(() => cardRepo(props.card));
  const fields = computed(() => props.fields ?? defaultFields);
  const compact = computed(() => props.density === "compact");
  const shownFlags = computed(() => (props.wide ? look().flags : look().flags.slice(0, 1)));
  const parentIssue = computed(() => (props.card.issue.parent ? props.issueIndex.byId.get(props.card.issue.parent) : undefined));
  const blockerIssues = computed(() => indexedBlockersOf(props.issueIndex, props.card.issue.id));
  const childIssues = computed(() =>
    props.hierarchy === "top_level" || props.hierarchy === "parents_only" ? indexedChildrenOf(props.issueIndex, props.card.issue.id) : [],
  );
  const tags = computed(() => (fields().tags ? (props.card.issue.tags ?? []) : []));
  const showProgress = computed(() => (fields().progress ? look().progress : undefined));
  const dateLabel = computed(() => (fields().dates ? formatCompactDateLabel(props.card.issue) : undefined));
  const liveWorkers = useLiveIssueWorkers(() => props.card.issue);
  const hasLiveWorkers = computed(() => fields().agent && liveWorkers().length > 0);
  const assignedCoveredByLive = computed(() => {
    const assigned = cardAgent(props.card);
    return Boolean(assigned && liveWorkers().some((w) => w.agent === assigned));
  });
  const showAgent = computed(() => fields().agent && !assignedCoveredByLive() && (Boolean(cardAgent(props.card)) || props.card.kind === "orchestrator"));
  const showOwner = computed(() => {
    if (!fields().owner || props.card.issue.owner === undefined) return false;
    if ((showAgent() || assignedCoveredByLive()) && props.card.issue.owner.kind === "agent" && props.card.issue.owner.id === cardAgent(props.card))
      return false;
    return true;
  });
  const attachmentCount = computed(() => props.card.issue.attachments?.length ?? 0);
  let rowEl: ViewRef | undefined;
  createEffect(
    () => props.selected,
    (sel) => {
      if (sel && rowEl) {
        requestAnimationFrame(() => {
          rowEl?.reveal({ vertical: "nearest" });
        });
      }
    },
    { defer: true },
  );
  return (
    <View class={props.divider ? "border-b" : undefined} style={props.divider ? { borderColor: mix("line", 0.55) } : undefined}>
      <View
        role="button"
        testID="issue-card"
        ref={(el) => {
          rowEl = el;
          if (props.selected)
            requestAnimationFrame(() => {
              el.reveal({ vertical: "nearest" });
              el.focus();
            });
        }}
        accessibilityLabel={look().title}
        accessibilityState={{ selected: props.selected }}
        onPress={() => {
          props.onOpen(props.card.id);
        }}
        class={`group relative flex-row items-center ${compact() ? "min-h-7.5 gap-2 px-2 py-1" : "min-h-9.5 gap-2.5 px-2.5 py-1.5"} focus-visible:outline-2 focus-visible:outline-focus ${
          props.selected ? "bg-selected" : "hover:bg-hover"
        }`}
      >
        <If when={props.selected}>
          <ActiveBar />
        </If>
        <If when={fields().priority}>
          <View class="w-4 shrink-0 items-center justify-center">
            <If when={look().priority === "urgent" || look().priority === "high" ? look().priority : undefined}>
              {(pr) => <PriorityMark priority={pr()} size={13} />}
            </If>
          </View>
        </If>
        <View class="w-4 shrink-0 items-center justify-center">
          <StatusMark status={look().status} tone={look().statusTone} size={13} />
        </View>
        <If when={props.wide && fields().number}>
          <Text class="w-11 shrink-0 truncate text-xs text-faint tabular-nums">{look().number ?? ""}</Text>
        </If>
        <View class="min-w-0 flex-1 gap-0.5 overflow-hidden">
          <View class="min-w-0 flex-row items-center gap-1.5 overflow-hidden">
            <Text class={`min-w-0 shrink truncate ${compact() ? "text-xs" : "text-sm"} font-medium text-ink`}>{look().title}</Text>
            <If when={parentIssue()}>{(p) => <ParentBadge parent={p()} onOpen={props.onOpen} testid="row-parent-badge" />}</If>
            <If when={props.wide}>
              <>
                <Each of={shownFlags()} key={(f) => `${f.tone}:${f.text}`}>
                  {(f) => <FlagChip text={f().text} tone={f().tone} />}
                </Each>
                <BlockedByChips blockers={blockerIssues()} max={2} onOpen={props.onOpen} testid="row-blocked-by" />
                <If when={showProgress()}>{(pg) => <ProgressMark done={pg().done} inReview={pg().inReview} total={pg().total} />}</If>
                <If when={fields().progress ? look().acceptance : undefined}>{(acc) => <AcceptanceMark progress={acc()} />}</If>
                <If when={attachmentCount() > 0}>
                  <View
                    testID="row-attachments"
                    accessibilityLabel={t("web.issue.attachments.count", { n: attachmentCount() })}
                    tooltip={<Bubble text={t("web.issue.attachments.count", { n: attachmentCount() })} />}
                    class="shrink-0 flex-row items-center gap-0.5"
                  >
                    <Icon name="attach" size={12} tone="muted" />
                    <Text class="text-2xs text-muted tabular-nums">{String(attachmentCount())}</Text>
                  </View>
                </If>
              </>
            </If>
          </View>
          <If when={pulse()} else={<If when={look().wait}>{(wait) => <Text class="truncate text-xs text-water">{wait()}</Text>}</If>}>
            {(p) => (
              <View testID="list-live-pulse" class="min-w-0 flex-row items-center gap-1.5">
                <View
                  class={`size-1.5 shrink-0 rounded-full ${p().kind === "working" ? motionClass("animate-pulse") : ""}`}
                  style={{ backgroundColor: tone(p().tone) }}
                />
                <Text
                  class={`min-w-0 flex-1 truncate text-2xs ${
                    p().tone === "wheat"
                      ? "text-warn-ink"
                      : p().tone === "berry"
                        ? "text-berry"
                        : p().tone === "leaf"
                          ? "text-ok-ink"
                          : p().tone === "water"
                            ? "text-water"
                            : "text-muted"
                  }`}
                >
                  {p().text}
                </Text>
              </View>
            )}
          </If>
        </View>
        {/* Fixed columns from here on, empty cells keep their width, so the rows compare top to bottom. */}
        <If when={props.wide && fields().tags}>
          <View testID="row-tags-cell" class="w-40 shrink-0 flex-row overflow-hidden">
            <TagPills tags={tags()} max={2} testid="row-tags" />
          </View>
        </If>
        <If when={props.wide && fields().dates}>
          <View class="w-14 shrink-0 flex-row items-center gap-1">
            <If when={dateLabel()}>
              {(dt) => (
                <View testID="row-date" class="flex-row items-center gap-1">
                  <Icon name="calendar" size={10} tone="muted" />
                  <Text class="text-2xs leading-3.5 text-faint tabular-nums">{dt()}</Text>
                </View>
              )}
            </If>
          </View>
        </If>
        <If when={props.showRepo && props.wide && fields().repo}>
          <View testID="row-repo-cell" class="w-28 shrink-0 flex-row">
            <If when={repo()}>{(r) => <Text class="min-w-0 truncate text-2xs leading-3.5 text-muted">{r()}</Text>}</If>
          </View>
        </If>
        <If when={fields().agent || fields().owner}>
          <View testID="row-who-cell" class="w-20 shrink-0 flex-row items-center gap-1">
            <If when={showOwner() ? props.card.issue.owner : undefined}>
              {(owner) => (
                <View testID="row-owner" class="shrink-0">
                  <OwnerMark owner={owner()} size={15} showIdentity={owner().kind === "agent" && !showAgent()} showName={false} />
                </View>
              )}
            </If>
            <If when={hasLiveWorkers()}>
              <LiveWorkingFaces workers={liveWorkers()} size={18} testid="row-live-workers" />
            </If>
            <If when={showAgent()}>
              <CardFace card={props.card} size={18} showIdentity showName={false} modeCorner />
            </If>
          </View>
        </If>
        <If when={props.wide && fields().dates}>
          <Text testID="row-updated-at" class="w-14 shrink-0 text-right text-2xs text-faint tabular-nums">
            {ago(rowKeys(props.card).updatedAt, now())}
          </Text>
        </If>
      </View>
      <If when={childIssues().length > 0}>
        <View class="px-2.5 pb-2">
          <CardChildRows children={childIssues()} onOpenChild={props.onOpen} />
        </View>
      </If>
    </View>
  );
}
