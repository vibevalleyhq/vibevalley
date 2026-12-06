import { cleanup, effect, keymap, signal, Text, untracked, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import { IssueStatusValues, type IssueStatus } from "@vibevalley/protocol";

import { hasOpenModal } from "../../../design/Dialog";
import { Icon } from "../../../design/Icon";
import { SelectionLayer } from "../../../design/Layer";
import { layers } from "../../../design/layerStack";
import { motionDuration } from "../../../design/motion";
import { isShortcutSheetOpen, openShortcutSheet } from "../../../design/ShortcutSheet";
import { toast } from "../../../design/toasts";
import { mix, tone } from "../../../design/tone";
import { createAct } from "../../../infra/act";
import { api, reasonOf } from "../../../infra/api";
import { useActive } from "../../../infra/base/activity";
import { useNow } from "../../../infra/base/dom";
import { omitUndefined } from "../../../infra/base/omit";
import { useBoardSlice, useRefreshSlice, useSessionsSlice } from "../../../infra/frame";
import { writeIssue } from "../../../infra/issueActions";
import { mutateEndpoint, resourceTag, useQueryClient } from "../../../infra/query";
import { useRouter, useSearchValues } from "../../../infra/router";
import { createEffect, createMemo } from "../../../infra/solid";
import { useIntents } from "../../../infra/state/intent";
import { pendingNewIssue } from "../../../infra/state/issueDraft";
import { rememberPick } from "../../../infra/state/prefs";
import { useVdpNode } from "../../../infra/vdpProbe";
import { BacklogTriagePanel } from "../../dashboard";
import {
  type BoardCard,
  type BoardFilter,
  buildCards,
  cardMatchesPulseFilter,
  cardMove,
  cardRepo,
  filterAny,
  filterShows,
  type Lane,
  noFilter,
  type PulseFocusFilter,
  pulseSummary,
  type Tone,
} from "../model/cards";
import { boardLook, boardViews, type GroupBy, type HierarchyMode, hierarchyShows } from "../model/display";
import { useIssueHistory, useNameOf } from "../model/history";
import { issueIs } from "../model/issue";
import { issueMove, movedCards, type PendingPlacement, placedCards, sendMove } from "../model/moves";
import { issueSearch } from "../model/navigation";
import { orderedVisibleCardIds, stepFocusId } from "../model/triage";
import { issueSet, labeledIssue, sendLabel } from "../model/write";
import { IssueBoard } from "./Board";
import { changedToast } from "./changeToast";
import { IssueCalendar } from "./IssueCalendar";
import { IssueList, type ListAdd } from "./IssueList";
import { IssuePeekModal } from "./IssuePeekModal";
import { Detail, IssueView } from "./issues/IssueDetailView";
import { IssuesToolbar } from "./issues/IssuesToolbar";
import {
  effectiveIssueOverlay,
  initialIssueOverlay,
  isIssueOverlayBlocking,
  type IssueOverlay,
  type IssueOverlayEvent,
  issueOverlayTransition,
} from "./issues/overlay";
import { IssueTimeline } from "./IssueTimeline";
import { NewIssue, type NewIssueAt } from "./NewIssue";
import { ReopenDialog } from "./ReopenDialog";
import { dispatchedNotice } from "./TodoDetail";

export { effectiveIssueOverlay, initialIssueOverlay, isIssueOverlayBlocking, type IssueOverlay, type IssueOverlayEvent, issueOverlayTransition };

/** `rest` is the path after /issues/. */
export function IssuesPage(props: { rest: string }) {
  useVdpNode({ testId: "issues-page", role: "region" });
  const router = useRouter();
  const board = useBoardSlice();
  const refreshBoard = useRefreshSlice("board");
  const queries = useQueryClient();
  const sessions = useSessionsSlice();
  const refreshing = signal(false);
  let refreshToken = 0;
  let refreshTimer: ReturnType<typeof setTimeout> | undefined;
  let resolveMinWait: (() => void) | undefined;
  const finishMinWait = () => {
    if (refreshTimer !== undefined) {
      clearTimeout(refreshTimer);
      refreshTimer = undefined;
    }
    if (resolveMinWait !== undefined) {
      const done = resolveMinWait;
      resolveMinWait = undefined;
      done();
    }
  };
  cleanup(finishMinWait);
  const refreshIssues = () => {
    const token = ++refreshToken;
    finishMinWait();
    refreshing.set(true);
    refreshBoard();
    const minWait = new Promise<void>((resolve) => {
      const ms = motionDuration(360);
      if (ms <= 0) {
        resolve();
        return;
      }
      resolveMinWait = resolve;
      refreshTimer = setTimeout(() => {
        refreshTimer = undefined;
        resolveMinWait = undefined;
        resolve();
      }, ms);
    });
    void Promise.allSettled([queries.invalidateTags([resourceTag.issues()]), minWait]).finally(() => {
      if (refreshToken === token) refreshing.set(false);
    });
  };
  const id = () => (props.rest && props.rest !== "new" ? props.rest : undefined);
  // The repo and the helper are in the address, so a reload or a link keeps the board as filtered; the words typed
  // are not, being half a thought.
  const [searchValues, setSearchValues] = useSearchValues(issueSearch);
  const repo = () => searchValues().repo ?? "";
  const agent = () => searchValues().agent ?? "";
  const tag = () => searchValues().tag ?? "";
  const scope = () => searchValues().scope ?? "all";
  const status = () => searchValues().status ?? "";
  const owner = () => searchValues().owner ?? "";
  const query = signal("");
  const filter = (): BoardFilter => ({ query: query(), repo: repo(), agent: agent(), tag: tag(), scope: scope(), status: status(), owner: owner() });
  const setFilter = (f: BoardFilter) => {
    query.set(f.query);
    setSearchValues(
      () => ({
        repo: f.repo || undefined,
        agent: f.agent || undefined,
        tag: f.tag || undefined,
        scope: f.scope === "all" ? undefined : f.scope,
        status: f.status || undefined,
        owner: f.owner || undefined,
      }),
      { replace: true },
    );
  };
  const older = signal(false);
  const instantPeekClose = signal(false);
  const overlay = signal<IssueOverlay>(initialIssueOverlay());
  const dispatchOverlay = (event: IssueOverlayEvent) => {
    overlay.set(issueOverlayTransition(untracked(overlay), event));
  };
  const routeActive = useActive();
  effect(() => {
    if (!routeActive()) dispatchOverlay({ kind: "clear" });
  });
  const history = useIssueHistory(older);

  const look = boardLook.get;
  const setLook = boardLook.set;
  effect(() => {
    const asked = searchValues().view;
    if (asked === undefined) return;
    if (untracked(look).view !== asked) setLook({ ...untracked(look), view: asked });
    setSearchValues((v) => ({ ...v, view: undefined }), { replace: true });
  });
  // The filter's part of the address goes along, so closing an issue comes back to the board as filtered.
  const kept = () => {
    const search = new URLSearchParams(
      Object.entries({ repo: repo(), agent: agent(), tag: tag(), scope: scope() === "all" ? "" : scope(), status: status(), owner: owner() }).filter(
        ([, v]) => v !== "",
      ),
    ).toString();
    return search ? `?${search}` : "";
  };
  const fromScene = () => {
    if (!router.location().pathname.startsWith("/issues/")) return;
    const path = router.history.previous()?.pathname;
    if (path === "/farm" || path?.startsWith("/farm/") === true) return t("web.base.farm");
  };
  const returnTo = signal<string>();
  const open = (to: string | undefined) => {
    if (to !== undefined) dispatchOverlay({ kind: "clear" });
    if (!to && fromScene()) {
      router.history.back();
      return;
    }
    if (to && !id()) returnTo.set(to);
    if (!to && !returnTo()) returnTo.set(card()?.id ?? id());
    router.navigate((to === undefined ? "/issues" : `/issues/${encodeURIComponent(to)}`) + kept());
  };
  const peek = (to: string) => {
    instantPeekClose.set(false);
    returnTo.set(to);
    dispatchOverlay({ kind: "peek", id: to });
  };
  const closePeek = () => {
    instantPeekClose.set(false);
    dispatchOverlay({ kind: "clear" });
  };
  const expandPeek = (to: string) => {
    instantPeekClose.set(true);
    dispatchOverlay({ kind: "clear" });
    open(to);
  };
  const notice = dispatchedNotice(open);

  const moves = useIntents(issueMove);
  const pendingPlacements = signal<readonly PendingPlacement[]>([]);
  const labelSets = useIntents(issueSet);
  const act = createAct();
  const now = useNow(30_000);
  const nameOf = useNameOf();
  const pulseFocus = signal<PulseFocusFilter>("all");
  const all = createMemo(() => {
    const base = buildCards(history.rows() ?? [], sessions()?.sessions);
    const cards = placedCards(movedCards(base, moves.list()), pendingPlacements());
    const pendingLabels = labelSets.list();
    if (pendingLabels.length === 0) return cards;
    return cards.map((c) => ({ ...c, issue: labeledIssue(c.issue, pendingLabels).issue }));
  });
  const allIssues = createMemo(() => all().map((c) => c.issue));
  const shown = createMemo(() => all().filter((c) => filterShows(filter(), c)));
  const effectiveGroupBy = (): GroupBy => look().groupBy ?? "none";
  const effectiveHierarchy = (): HierarchyMode => look().hierarchy ?? "all";
  const hierarchyFiltered = createMemo(() => shown().filter((c) => hierarchyShows(effectiveHierarchy(), c, allIssues())));
  const livePulseCounts = createMemo(() => pulseSummary(hierarchyFiltered(), now()));
  const visibleCards = createMemo(() =>
    pulseFocus() === "all" ? hierarchyFiltered() : hierarchyFiltered().filter((c) => cardMatchesPulseFilter(c, pulseFocus(), now())),
  );
  const orderedIds = createMemo(() => orderedVisibleCardIds(visibleCards(), look(), allIssues(), older(), board()?.boardSummary.schedule));
  // The keyboard's row (j/k): a press outside the cards lets it go.
  const focusedId = signal<string | undefined>(undefined);
  let cardsRegion: ViewRef | undefined;
  let lastOrderedIds: readonly string[] = [];
  createEffect(
    () => orderedIds().join("\0"),
    () => {
      const ids = orderedIds();
      const focus = untracked(focusedId);
      if (focus !== undefined && !ids.includes(focus)) {
        const prevIdx = lastOrderedIds.indexOf(focus);
        const next = prevIdx >= 0 ? (ids[prevIdx] ?? ids[prevIdx - 1]) : undefined;
        focusedId.set(next);
      }
      lastOrderedIds = ids;
    },
    { defer: true },
  );
  const activeFocusId = () => {
    const cur = focusedId();
    if (cur !== undefined && orderedIds().includes(cur)) return cur;
    return returnTo();
  };
  const card = createMemo(() => {
    const at = id();
    return at === undefined ? undefined : all().find((c) => c.id === at || (c.kind === "issue" && issueIs(c.issue, at)));
  });
  const activeOverlay = createMemo(() => {
    const promoted = props.rest === "new" ? pendingNewIssue.get() : undefined;
    const effectiveRepo = promoted?.repo ?? (repo() || undefined);
    const routeDefaults: NewIssueAt = {
      ...(promoted ? { text: promoted.text, attachmentFiles: promoted.attachmentFiles, originChannelId: promoted.originChannelId } : {}),
      ...(effectiveRepo ? { repo: effectiveRepo } : {}),
      ...(agent() ? { agent: agent() } : {}),
    };
    return effectiveIssueOverlay(overlay(), props.rest, routeDefaults, id());
  });
  const peekCard = createMemo(() => {
    const cur = activeOverlay();
    if (cur.kind !== "peeking") return undefined;
    return all().find((c) => c.id === cur.id || (c.kind === "issue" && issueIs(c.issue, cur.id)));
  });
  const newDraftAt = createMemo(() => {
    const cur = activeOverlay();
    return cur.kind === "new" ? cur.at : undefined;
  });
  const reopeningOverlay = createMemo(() => {
    const cur = activeOverlay();
    return cur.kind === "reopening" ? cur : undefined;
  });
  const clearAllFilters = () => {
    setFilter(noFilter);
    pulseFocus.set("all");
    if (effectiveHierarchy() !== "all") setLook({ ...untracked(look), hierarchy: "all" });
  };
  const activeFilterChips = createMemo(() => {
    const f = filter();
    const chips: { key: string; label: string; remove: () => void }[] = [];
    if (f.scope !== "all") chips.push({ key: "scope", label: t(`shared.scope.${f.scope}`), remove: () => setFilter({ ...filter(), scope: "all" }) });
    if (f.repo) chips.push({ key: "repo", label: f.repo, remove: () => setFilter({ ...filter(), repo: "" }) });
    if (f.agent) chips.push({ key: "agent", label: nameOf()(f.agent), remove: () => setFilter({ ...filter(), agent: "" }) });
    if (f.tag) chips.push({ key: "tag", label: `#${f.tag}`, remove: () => setFilter({ ...filter(), tag: "" }) });
    if (f.owner) {
      const ownerText = f.owner === "me" ? t("web.issue.owner.mine") : f.owner;
      chips.push({ key: "owner", label: ownerText, remove: () => setFilter({ ...filter(), owner: "" }) });
    }
    if (f.status) {
      const knownStatus = IssueStatusValues.find((st): st is IssueStatus => st === f.status);
      const statusText =
        f.status === "todo,in_progress" ? t("web.issue.page.todoAndInProgress") : knownStatus !== undefined ? t(`shared.status.${knownStatus}`) : f.status;
      chips.push({ key: "status", label: statusText, remove: () => setFilter({ ...filter(), status: "" }) });
    }
    if (effectiveHierarchy() !== "all") {
      chips.push({
        key: "hierarchy",
        label: t(`web.issue.hierarchy.${effectiveHierarchy()}`),
        remove: () => setLook({ ...untracked(look), hierarchy: "all" }),
      });
    }
    return chips;
  });
  const togglePulseFocus = (next: Exclude<PulseFocusFilter, "all">) => {
    pulseFocus.set(untracked(pulseFocus) === next ? "all" : next);
  };
  const pulseItems = createMemo(() => {
    const c = livePulseCounts();
    const items: { key: Exclude<PulseFocusFilter, "all">; count: number; label: string; tone: Tone }[] = [];
    if (c.asking > 0) items.push({ key: "asking", count: c.asking, label: t("shared.stage.asking"), tone: "wheat" });
    if (c.stuck > 0) items.push({ key: "stuck", count: c.stuck, label: t("shared.stage.stuck"), tone: "berry" });
    if (c.prMerged > 0) items.push({ key: "pr_merged", count: c.prMerged, label: t("web.issue.github.states.merged"), tone: "leaf" });
    if (c.working > 0) items.push({ key: "working", count: c.working, label: t("shared.stage.working"), tone: "water" });
    return items;
  });

  const place = async (c: BoardCard, before: string | undefined) => {
    if (c.id === before) return;
    const laneCards = visibleCards().filter((item) => item.lane === c.lane);
    const curIdx = laneCards.findIndex((item) => item.id === c.id);
    if (curIdx !== -1) {
      if (before === undefined && curIdx === laneCards.length - 1) return;
      if (before !== undefined && laneCards[curIdx + 1]?.id === before) return;
    }
    const targetBefore = before ?? "";
    const entry: PendingPlacement = { id: c.id, before: targetBefore };
    pendingPlacements.set([...untracked(pendingPlacements).filter((p) => p.id !== c.id), entry]);
    try {
      await act.run(() => api.issue.update({ id: c.id, before: targetBefore }));
    } finally {
      pendingPlacements.set(untracked(pendingPlacements).filter((p) => p !== entry));
    }
  };

  /** Asked about first where it cannot be undone. Cross-lane drops forward `before` so rank persists with status. */
  const drop = async (c: BoardCard, to: Lane, before?: string) => {
    if (c.kind === "todo" && c.lane === to) return place(c, before === "" ? undefined : before);
    const move = cardMove(c, to);
    if (move === undefined || c.kind === "orchestrator") return;
    const rankEdit = c.kind === "todo" && before !== undefined ? { before } : undefined;
    const send = (status: Lane) => sendMove(moves, { id: c.id, status, lane: to, ...(rankEdit ? { before: rankEdit.before, edit: rankEdit } : {}) }).done;
    switch (move) {
      case "start": {
        const done = await send("todo");
        if (done?.replied) notice(done.replied.reply);
        return;
      }
      case "unqueue":
      case "track":
        await send(to);
        return;
      case "revive":
        await send("backlog");
        return;
      case "complete":
      case "cancel":
      case "drop": {
        const before = c.issue.status;
        const done = await sendMove(moves, { id: c.id, status: to, lane: to }).done;
        if (done && done.phase !== "failed") {
          changedToast(t("web.issue.detail.status"), t(`shared.status.${to}`), () => {
            void sendMove(moves, { id: c.id, status: before, lane: before });
          });
        }
        return;
      }
      case "round":
      case "reopen":
        // Both take the user's words; an unsent todo card has none to give and goes straight back.
        if (c.kind === "todo") await send(to);
        else dispatchOverlay({ kind: "openReopen", issue: c.issue, lane: to });
        return;
    }
  };

  const closeDraft = () => {
    pendingNewIssue.set(undefined);
    dispatchOverlay({ kind: "clear" });
    if (props.rest === "new") open(undefined);
  };
  const startNew = (where: NewIssueAt) => {
    const f = filter();
    const repo = where.repo || f.repo;
    const agent = where.agent || f.agent;
    const text = where.text;
    const machineId = where.machineId;
    dispatchOverlay({
      kind: "openNew",
      at: {
        ...(repo ? { repo } : {}),
        ...(agent ? { agent } : {}),
        ...(text ? { text } : {}),
        ...(machineId ? { machineId } : {}),
        ...(where.parent ? { parent: where.parent } : {}),
        ...(where.startAt !== undefined ? { startAt: where.startAt } : {}),
        ...(where.dueAt !== undefined ? { dueAt: where.dueAt } : {}),
        ...(where.originChannelId ? { originChannelId: where.originChannelId } : {}),
        ...(where.status ? { status: where.status } : {}),
        ...(where.priority ? { priority: where.priority } : {}),
        ...(where.owner ? { owner: where.owner } : {}),
      },
    });
  };
  const updateScheduleDates = async (issueId: string, dates: { startAt?: number; dueAt?: number }) => {
    await sendLabel(labelSets, omitUndefined({ id: issueId, startAt: dates.startAt, dueAt: dates.dueAt })).done;
  };
  const addInList: ListAdd = (where) => startNew(where);
  const dialogUp = () => {
    const cur = activeOverlay();
    return cur.kind === "peeking" ? peekCard() !== undefined : isIssueOverlayBlocking(cur);
  };
  // Board navigation shortcuts: active only when on the board surface with no modal, popover, or detail open.
  const canNavigateBoard = () =>
    id() === undefined && !dialogUp() && !isShortcutSheetOpen() && !hasOpenModal() && layers.entries().every((l) => l.kind === "selection");
  createEffect(() => {
    if (!canNavigateBoard()) return;
    return keymap.bind(
      {
        c: () => startNew({}),
        j: () => {
          const next = stepFocusId(orderedIds(), untracked(focusedId), 1);
          if (next !== undefined) focusedId.set(next);
        },
        down: () => {
          const next = stepFocusId(orderedIds(), untracked(focusedId), 1);
          if (next !== undefined) focusedId.set(next);
        },
        k: () => {
          const next = stepFocusId(orderedIds(), untracked(focusedId), -1);
          if (next !== undefined) focusedId.set(next);
        },
        up: () => {
          const next = stepFocusId(orderedIds(), untracked(focusedId), -1);
          if (next !== undefined) focusedId.set(next);
        },
        enter: () => {
          const target = untracked(focusedId);
          if (target !== undefined && orderedIds().includes(target)) peek(target);
        },
        e: () => {
          const target = untracked(focusedId);
          if (target !== undefined && orderedIds().includes(target)) open(target);
        },
        "1": () => setLook({ ...untracked(look), view: boardViews[0] }),
        "2": () => setLook({ ...untracked(look), view: boardViews[1] }),
        "3": () => setLook({ ...untracked(look), view: boardViews[2] }),
        "4": () => setLook({ ...untracked(look), view: boardViews[3] }),
      },
      { when: "notEditing" },
    );
  });
  const keepNew = async (words: string, where: NewIssueAt, requestKey: string) => {
    const made = await act.run(() =>
      writeIssue(words, where.agent ?? "", where.repo ?? "", requestKey, where.machineId ?? "", where.attachments, where.tags, {
        parent: where.parent,
        owner: where.owner,
        startAt: where.startAt,
        dueAt: where.dueAt,
      }),
    );
    if (!made) return false;
    // writeIssue (infra) does not take a priority yet; a priority other than the default is set right after.
    if (where.priority) await act.run(() => api.issue.update({ id: made.issue.id, priority: where.priority }));
    // issue.create has no status; a "+" on a lane header moves the new issue into that lane as a drop would.
    const lane = where.status;
    if (lane && lane !== made.issue.status) await act.run(() => api.issue.status.update({ id: made.issue.id, status: lane }));
    if (where.originChannelId) {
      await mutateEndpoint(queries, "entity.link.upsert", {
        source: { kind: "channel", id: where.originChannelId },
        kind: "discusses",
        target: { kind: "issue", id: made.issue.id },
      });
    }
    rememberPick(where.agent ?? "", where.repo ?? "");
    if (made.refused) toast(t("web.issue.page.notDrafted", { why: made.refused }));
    return true;
  };
  const retry = async (c: BoardCard) => {
    if (c.move?.state !== "failed") return;
    const done = await moves.retry(c.move.key);
    if (done?.replied) notice(done.replied.reply);
  };

  return (
    <View testID="issues-page" class="min-h-0 min-w-0 flex-1">
      <If
        when={id()}
        else={
          <>
            <IssuesToolbar
              filter={filter()}
              cards={all()}
              shown={visibleCards().length}
              onFilter={setFilter}
              look={look()}
              onLook={setLook}
              refreshing={refreshing()}
              onRefresh={refreshIssues}
              onNew={() => startNew({})}
              onShortcuts={() => openShortcutSheet("issues")}
              onSearchSubmit={() => {
                const first = orderedIds()[0];
                if (first) peek(first);
              }}
            />
            <If when={pulseItems().length > 0 || activeFilterChips().length > 0}>
              <View testID="issues-pulse-bar" class="shrink-0 flex-row flex-wrap items-center justify-between gap-2 border-b border-line bg-side px-4 py-1.5">
                <View class="min-w-0 flex-1 flex-row flex-wrap items-center gap-1.5">
                  <Each of={pulseItems()} key={(item) => item.key}>
                    {(item) => {
                      const active = () => pulseFocus() === item().key;
                      return (
                        <View
                          role="button"
                          testID={`pulse-filter-${item().key}`}
                          accessibilityState={{ selected: active() }}
                          onPress={() => togglePulseFocus(item().key)}
                          class="h-6 flex-row items-center gap-1.5 rounded-full border px-2.5 hover:bg-hover"
                          style={{
                            borderColor: active() ? tone(item().tone) : mix(item().tone, 0.3),
                            backgroundColor: active() ? mix(item().tone, 0.18) : mix(item().tone, 0.07),
                          }}
                        >
                          <View class="size-1.5 rounded-full" style={{ backgroundColor: tone(item().tone) }} />
                          <Text class="text-2xs font-semibold text-ink tabular-nums">{String(item().count)}</Text>
                          <Text class="text-2xs font-medium text-muted">{item().label}</Text>
                        </View>
                      );
                    }}
                  </Each>
                  <If when={pulseItems().length > 0 && activeFilterChips().length > 0}>
                    <View class="mx-1 h-3.5 w-px bg-line" />
                  </If>
                  <Each of={activeFilterChips()} key={(chip) => chip.key}>
                    {(chip) => (
                      <View testID={`active-filter-${chip().key}`} class="h-6 flex-row items-center gap-1 rounded-md border border-line bg-page px-2">
                        <Text class="text-2xs font-medium text-ink">{chip().label}</Text>
                        <View
                          role="button"
                          testID={`active-filter-remove-${chip().key}`}
                          onPress={() => chip().remove()}
                          class="rounded-sm p-0.5 hover:bg-hover"
                        >
                          <Icon name="close" size={10} tone="muted" />
                        </View>
                      </View>
                    )}
                  </Each>
                </View>
                <If when={filterAny(filter()) || effectiveHierarchy() !== "all" || pulseFocus() !== "all"}>
                  <View class="shrink-0 flex-row items-center gap-2">
                    <Text class="text-2xs text-muted tabular-nums">{t("web.issue.page.shown", { shown: visibleCards().length, of: all().length })}</Text>
                    <View role="button" testID="pulse-bar-clear" onPress={clearAllFilters} class="rounded-sm px-1.5 py-0.5 hover:bg-hover">
                      <Text class="text-2xs font-medium text-muted underline">{t("web.issue.page.clear")}</Text>
                    </View>
                  </View>
                </If>
              </View>
            </If>
            <If when={history.error()}>
              <View class="flex-row items-center justify-between gap-2 border-b border-line bg-bad-soft px-3.5 py-2">
                <Text class="min-w-0 flex-1 text-xs text-berry">
                  {t("shared.join.labeled", { label: t("web.issue.page.historyUnread"), text: reasonOf(history.error()) })}
                </Text>
                <View role="button" onPress={refreshIssues} class="shrink-0 rounded-md px-2 py-0.5 hover:bg-hover">
                  <Text class="text-xs font-medium text-berry">{t("web.issue.page.refresh")}</Text>
                </View>
              </View>
            </If>
            <If when={filter().scope === "backlog"}>
              <BacklogTriagePanel />
            </If>
            <SelectionLayer
              active={focusedId() !== undefined && canNavigateBoard()}
              name="issue-rows"
              inside={() => cardsRegion}
              onClear={() => focusedId.set(undefined)}
            />
            <View
              ref={(el) => {
                cardsRegion = el;
              }}
              class="min-h-0 min-w-0 flex-1"
            >
              <If
                when={look().view === "board"}
                else={
                  <If
                    when={look().view === "list"}
                    else={
                      <If
                        when={look().view === "timeline"}
                        else={
                          <IssueCalendar
                            cards={visibleCards()}
                            allIssues={allIssues()}
                            summary={board()?.boardSummary}
                            filtered={filterAny(filter()) || effectiveHierarchy() !== "all" || pulseFocus() !== "all"}
                            loading={history.loading()}
                            selected={activeFocusId()}
                            density={look().density}
                            fields={look().fields}
                            onOpen={peek}
                            onNew={startNew}
                            onClearFilter={clearAllFilters}
                          />
                        }
                      >
                        <IssueTimeline
                          cards={visibleCards()}
                          allIssues={allIssues()}
                          summary={board()?.boardSummary}
                          filtered={filterAny(filter()) || effectiveHierarchy() !== "all" || pulseFocus() !== "all"}
                          loading={history.loading()}
                          selected={activeFocusId()}
                          density={look().density}
                          fields={look().fields}
                          onOpen={peek}
                          onUpdateDates={updateScheduleDates}
                          onNew={startNew}
                          onClearFilter={clearAllFilters}
                        />
                      </If>
                    }
                  >
                    <IssueList
                      cards={visibleCards()}
                      allIssues={allIssues()}
                      filtered={filterAny(filter()) || effectiveHierarchy() !== "all" || pulseFocus() !== "all"}
                      loading={history.loading()}
                      selected={activeFocusId()}
                      older={older()}
                      grouping={look().grouping}
                      groupBy={effectiveGroupBy()}
                      hierarchy={effectiveHierarchy()}
                      ordering={look().ordering}
                      density={look().density}
                      fields={look().fields}
                      onOlder={() => older.set(!older())}
                      onOpen={peek}
                      onAdd={addInList}
                      onClearFilter={clearAllFilters}
                    />
                  </If>
                }
              >
                <IssueBoard
                  cards={visibleCards()}
                  allIssues={allIssues()}
                  summary={board()?.boardSummary}
                  filtered={filterAny(filter()) || effectiveHierarchy() !== "all" || pulseFocus() !== "all"}
                  loading={history.loading()}
                  selected={activeFocusId()}
                  older={older()}
                  ordering={look().ordering}
                  groupBy={effectiveGroupBy()}
                  hierarchy={effectiveHierarchy()}
                  density={look().density}
                  fields={look().fields}
                  onOlder={() => older.set(!older())}
                  onOpen={peek}
                  onDrop={(c, to, before) => void drop(c, to, before)}
                  onRetry={(c) => void retry(c)}
                  onPutBack={(c) => c.move && moves.drop(c.move.key)}
                  onPlace={(c, before) => void place(c, before)}
                  onNew={(lane) => startNew(lane ? { status: lane } : {})}
                  onClearFilter={clearAllFilters}
                />
              </If>
            </View>
          </>
        }
      >
        {/* Keyed by the id, a plain value; the detail keeps the card it last found (see Detail). */}
        <Each
          of={(() => {
            const cur = id();
            return cur === undefined ? [] : [cur];
          })()}
          key={(cur) => cur}
        >
          {(at) => {
            const cur = () => all().find((c) => c.id === at() || issueIs(c.issue, at()) || String(c.issue.number) === at());
            return (
              <IssueView
                onBack={() => open(undefined)}
                backLabel={fromScene() ?? t("web.issue.page.backToBoard")}
                issueNumber={cur()?.issue.number}
                repo={cur() ? cardRepo(cur()!) : undefined}
                blocked={dialogUp}
              >
                <Detail id={at()} cards={all} known={!history.loading() && history.rows() !== undefined} open={open} />
              </IssueView>
            );
          }}
        </Each>
      </If>
      <If when={peekCard()}>
        {(c) => {
          const pos = () => {
            const ids = orderedIds();
            const index = ids.indexOf(c().id);
            return index >= 0 ? { index, total: ids.length } : undefined;
          };
          const stepPeek = (delta: -1 | 1) => {
            const ids = orderedIds();
            const index = ids.indexOf(c().id);
            const nextId = index >= 0 ? ids[index + delta] : undefined;
            if (nextId !== undefined) peek(nextId);
          };
          return (
            <IssuePeekModal
              card={c()}
              blocked={() => activeOverlay().kind !== "peeking"}
              instantClose={instantPeekClose()}
              position={pos()}
              onStep={stepPeek}
              onExpand={expandPeek}
              onClose={closePeek}
            >
              <Each of={[c().id]} key={(cur) => cur}>
                {(at) => (
                  <Detail
                    id={at()}
                    cards={all}
                    known={!history.loading() && history.rows() !== undefined}
                    open={(to) => (to === undefined ? closePeek() : dispatchOverlay({ kind: "peek", id: to }))}
                  />
                )}
              </Each>
            </IssuePeekModal>
          );
        }}
      </If>
      <If when={newDraftAt()}>{(at) => <NewIssue at={at()} onKeep={keepNew} onClose={closeDraft} />}</If>
      <If when={reopeningOverlay()}>
        {(r) => <ReopenDialog issue={r().issue} lane={r().lane} onClose={() => dispatchOverlay({ kind: "dismiss" })} onReopened={() => open(r().issue.id)} />}
      </If>
    </View>
  );
}
