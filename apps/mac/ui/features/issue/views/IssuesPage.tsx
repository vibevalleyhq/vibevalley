import { cleanup, effect, keymap, signal, Text, untracked, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";

import { hasOpenModal } from "../../../design/Dialog";
import { SelectionLayer } from "../../../design/Layer";
import { layers } from "../../../design/layerStack";
import { motionDuration } from "../../../design/motion";
import { isShortcutSheetOpen, openShortcutSheet } from "../../../design/ShortcutSheet";
import { toast } from "../../../design/toasts";
import { createAct } from "../../../infra/act";
import { api, reasonOf } from "../../../infra/api";
import { useActive } from "../../../infra/base/activity";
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
import { type BoardCard, type BoardFilter, buildCards, cardMove, cardRepo, filterAny, filterShows, type Lane, noFilter } from "../model/cards";
import { boardLook, type GroupBy, type HierarchyMode, hierarchyShows } from "../model/display";
import { useIssueHistory } from "../model/history";
import { issueIs } from "../model/issue";
import { issueMove, movedCards, type PendingPlacement, placedCards, sendMove } from "../model/moves";
import { issueSearch } from "../model/navigation";
import { orderedVisibleCardIds, stepFocusId } from "../model/triage";
import { issueSet, labeledIssue, sendLabel } from "../model/write";
import { IssueBoard } from "./Board";
import { CloseIssueDialog, ReopenDialog } from "./CloseDialog";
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
  const visibleCards = createMemo(() => shown().filter((c) => hierarchyShows(effectiveHierarchy(), c, allIssues())));
  const orderedIds = createMemo(() => orderedVisibleCardIds(visibleCards(), look(), allIssues(), older(), board()?.boardSummary.schedule));
  // The keyboard's row (j/k): a press outside the cards lets it go.
  const focusedId = signal<string | undefined>(undefined);
  let cardsRegion: ViewRef | undefined;
  createEffect(
    () =>
      allIssues()
        .map((i) => i.id)
        .join("\0"),
    () => {
      const known = new Set<string>(allIssues().map((i) => i.id));
      const focus = untracked(focusedId);
      if (focus !== undefined && !known.has(focus)) {
        focusedId.set(undefined);
      }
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
  const closingOverlay = createMemo(() => {
    const cur = activeOverlay();
    return cur.kind === "closing" ? cur : undefined;
  });
  const reopeningOverlay = createMemo(() => {
    const cur = activeOverlay();
    return cur.kind === "reopening" ? cur : undefined;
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
      case "drop":
        // Asked first: children, a live session, or completing sent work (which may need a delivery receipt). Anything else just lands.
        if (c.kind === "family") dispatchOverlay({ kind: "openClose", issue: c.issue, session: undefined, review: false, lane: to });
        else if (c.kind === "issue" && (c.session !== undefined || move === "complete"))
          dispatchOverlay({ kind: "openClose", issue: c.issue, session: c.session, review: false, lane: to });
        else await sendMove(moves, { id: c.id, status: to, lane: to }).done;
        return;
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
            <If when={history.error()}>
              <Text class="px-3 pt-2 text-sm text-berry">
                {t("web.issue.page.historyUnread")}
                {reasonOf(history.error())}
              </Text>
            </If>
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
            />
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
                            filtered={filterAny(filter()) || effectiveHierarchy() !== "all"}
                            loading={history.loading()}
                            selected={returnTo()}
                            density={look().density}
                            fields={look().fields}
                            onOpen={peek}
                            onNew={startNew}
                            onClearFilter={() => setFilter(noFilter)}
                          />
                        }
                      >
                        <IssueTimeline
                          cards={visibleCards()}
                          allIssues={allIssues()}
                          summary={board()?.boardSummary}
                          filtered={filterAny(filter()) || effectiveHierarchy() !== "all"}
                          loading={history.loading()}
                          selected={activeFocusId()}
                          density={look().density}
                          fields={look().fields}
                          onOpen={peek}
                          onUpdateDates={updateScheduleDates}
                          onNew={startNew}
                          onClearFilter={() => setFilter(noFilter)}
                        />
                      </If>
                    }
                  >
                    <IssueList
                      cards={visibleCards()}
                      allIssues={allIssues()}
                      filtered={filterAny(filter()) || effectiveHierarchy() !== "all"}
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
                      onClearFilter={() => setFilter(noFilter)}
                    />
                  </If>
                }
              >
                <IssueBoard
                  cards={visibleCards()}
                  allIssues={allIssues()}
                  summary={board()?.boardSummary}
                  filtered={filterAny(filter()) || effectiveHierarchy() !== "all"}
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
                  onClearFilter={() => setFilter(noFilter)}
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
                <Detail
                  id={at()}
                  cards={all}
                  known={!history.loading() && history.rows() !== undefined}
                  open={open}
                  onClose={(issue, session, review) => dispatchOverlay({ kind: "openClose", issue, session, review })}
                />
              </IssueView>
            );
          }}
        </Each>
      </If>
      <If when={peekCard()}>
        {(c) => (
          <IssuePeekModal
            card={c()}
            blocked={() => activeOverlay().kind !== "peeking"}
            instantClose={instantPeekClose()}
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
                  onClose={(issue, session, review) => dispatchOverlay({ kind: "openClose", issue, session, review })}
                />
              )}
            </Each>
          </IssuePeekModal>
        )}
      </If>
      <If when={newDraftAt()}>{(at) => <NewIssue at={at()} onKeep={keepNew} onClose={closeDraft} />}</If>
      <If when={closingOverlay()}>
        {(c) => (
          <CloseIssueDialog issue={c().issue} session={c().session} review={c().review} lane={c().lane} onClose={() => dispatchOverlay({ kind: "dismiss" })} />
        )}
      </If>
      <If when={reopeningOverlay()}>
        {(r) => <ReopenDialog issue={r().issue} lane={r().lane} onClose={() => dispatchOverlay({ kind: "dismiss" })} onReopened={() => open(r().issue.id)} />}
      </If>
    </View>
  );
}
