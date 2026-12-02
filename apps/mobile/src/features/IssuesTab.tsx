import { Clipboard, computed, effect, List, platform, Scroll, signal, Text, untracked, View } from "nsh";
import { isAvailable as mobileAvailable, SegmentedControl } from "nsh/mobile";

import { t } from "@vibevalley/i18n";
import {
  ISSUE_SCOPE_STATUSES,
  ISSUE_STATUS_TONES,
  IssueScopeValues,
  newSendKey,
  type DeliveryReceipt,
  type Issue,
  type IssueScope,
  type IssueStatus,
  type IssueStatusTone,
} from "@vibevalley/protocol";

import type { MobileLayout } from "../design/layout";
import { RemoteAttachmentStrip } from "../design/RemoteAttachmentStrip";
import { EmptyPanel, FieldInput, PillButton, SearchInput, SectionCard, SplitPane, StatusTag, TopBar, useTimeout, type TagTone } from "../design/ui";
import { WidgetMarkdownText } from "../design/WidgetCard";
import { createAction } from "../infra/action";
import { createMobileIssueStatusIntents } from "../infra/intent";
import { hapticImpact, hapticNotification, hapticSelection, type RemoteSession } from "../infra/session";

const FILTERS = IssueScopeValues;

function matchesIssueSearch(issue: Issue, query: string): boolean {
  const hay = [`#${String(issue.number)}`, issue.id, issue.title, issue.description, issue.repo, issue.status].join(" ").toLowerCase();
  return hay.includes(query);
}

function receiptTone(kind: DeliveryReceipt["kind"]): TagTone {
  switch (kind) {
    case "pull_request":
      return "info";
    case "commit":
      return "ok";
    case "note":
      return "wait";
    case "answer":
      return "neutral";
  }
}

function receiptHeadline(receipt: DeliveryReceipt): string {
  switch (receipt.kind) {
    case "pull_request":
      return receipt.number !== undefined ? `PR #${String(receipt.number)} · ${receipt.url}` : receipt.url;
    case "commit":
      return receipt.branch ? `${receipt.sha.slice(0, 12)} · ${receipt.branch}` : receipt.sha.slice(0, 12);
    case "note":
      return receipt.title ?? receipt.noteId;
    case "answer":
      return receipt.summary;
  }
}

function receiptSummary(receipt: DeliveryReceipt): string | undefined {
  switch (receipt.kind) {
    case "pull_request":
    case "commit":
    case "note":
      return receipt.summary;
    case "answer":
      return undefined;
  }
}

const TAG_TONE_OF: Readonly<Record<IssueStatusTone, TagTone>> = { leaf: "ok", wheat: "wait", water: "info", muted: "neutral", faint: "neutral" };

const statusTone = (status: IssueStatus): TagTone => TAG_TONE_OF[ISSUE_STATUS_TONES[status]];

export function IssuesTab(props: {
  readonly session: RemoteSession;
  readonly layout: () => MobileLayout;
  readonly selectedIssueId: () => string | undefined;
  readonly onSelectIssue: (id: string | undefined) => void;
}) {
  const filter = signal<IssueScope>("all");
  const searchQuery = signal("");
  const commentDrafts = signal<Readonly<Record<string, string>>>({});
  const actionError = signal<string | undefined>(undefined);
  const act = createAction({
    isOffline: () => props.session.connectionState() !== "connected",
    onError: (msg) => {
      actionError.set(msg);
      hapticNotification("error");
    },
  });
  const busy = act.pending;
  const statusIntents = createMobileIssueStatusIntents(() => props.session);
  const copiedIssueId = signal<string | undefined>(undefined);
  const resetCopied = useTimeout();
  const isDual = computed(() => props.layout().mode === "dual_pane");
  // `SegmentedControl` in nsh/mobile maps to UISegmentedControl (iOS only); Android uses the pill filter bar.
  const useNativeSegmented = mobileAvailable && platform.os === "ios";

  const allIssues = computed(() => props.session.board()?.issues ?? []);
  const filteredIssues = computed(() => {
    const q = searchQuery().trim().toLowerCase();
    return allIssues().filter((issue) => ISSUE_SCOPE_STATUSES[filter()].includes(issue.status) && (q === "" || matchesIssueSearch(issue, q)));
  });
  const hasFilteredIssues = computed(() => filteredIssues().length > 0);
  const hasActiveFilter = computed(() => filter() !== "all" || searchQuery().trim() !== "");
  const clearFilters = () => {
    hapticSelection();
    filter.set("all");
    searchQuery.set("");
  };
  const copyIssueRef = (issue: Issue) => {
    void Clipboard.writeText(`#${String(issue.number)}`).then(
      () => {
        hapticImpact("light");
        copiedIssueId.set(issue.id);
        resetCopied(() => {
          if (untracked(copiedIssueId) === issue.id) copiedIssueId.set(undefined);
        }, 1500);
      },
      () => undefined,
    );
  };
  const selectedIssue = computed(() => {
    const id = props.selectedIssueId();
    if (id === undefined) return undefined;
    return allIssues().find((issue) => issue.id === id);
  });
  const currentCommentDraft = computed(() => {
    const id = props.selectedIssueId();
    return id !== undefined ? (commentDrafts()[id] ?? "") : "";
  });
  const hasCommentDraft = computed(() => currentCommentDraft().trim() !== "");
  const canSend = computed(() => !busy() && hasCommentDraft());
  const filterItems = computed(() => FILTERS.map((kind) => ({ title: t(`shared.scope.${kind}`) })));
  const selectedFilterIndex = computed(() => FILTERS.indexOf(filter()));

  const setCommentDraft = (issueId: string, value: string) => {
    if ((untracked(commentDrafts)[issueId] ?? "") === value) return;
    commentDrafts.update((prev) => ({ ...prev, [issueId]: value }));
  };

  effect(() => {
    if (!isDual()) return;
    const list = filteredIssues();
    const current = props.selectedIssueId();
    if (list.length > 0 && (current === undefined || !list.some((issue) => issue.id === current))) {
      props.onSelectIssue(list[0]?.id);
    }
  });

  const updateStatus = async (issueId: string, status: IssueStatus) => {
    if (untracked(busy)) return;
    actionError.set(undefined);
    await act.run(async () => {
      const end = await statusIntents.send({ id: issueId, status }).done;
      if (end?.phase === "failed") {
        statusIntents.drop(end.key);
        actionError.set(end.fault.reason);
        hapticNotification("error");
        return;
      }
      hapticImpact("light");
    });
  };

  const submitReview = async (issueId: string, pass: boolean) => {
    if (untracked(busy)) return;
    actionError.set(undefined);
    await act.run(async (abortSignal) => {
      const notes = (untracked(commentDrafts)[issueId] ?? "").trim();
      const payload = notes ? { id: issueId, pass, text: notes } : { id: issueId, pass };
      await props.session.api.issue.review(payload, { signal: abortSignal });
      if (notes) setCommentDraft(issueId, "");
      hapticNotification(pass ? "success" : "warning");
    });
  };

  const submitComment = async (issueId: string) => {
    const text = (untracked(commentDrafts)[issueId] ?? "").trim();
    if (text === "" || untracked(busy)) return;
    setCommentDraft(issueId, "");
    actionError.set(undefined);
    const sendKey = newSendKey();
    const ok = await act.run(async (abortSignal) => {
      await props.session.api.issue.comment.create({ id: issueId, text, sendKey }, { signal: abortSignal });
      return true;
    });
    if (ok === true) {
      hapticImpact("light");
    } else if ((untracked(commentDrafts)[issueId] ?? "") === "") {
      setCommentDraft(issueId, text);
    }
  };

  const renderMaster = () => (
    <View class="min-h-0 flex-1">
      <View class="gap-2 border-b border-line bg-side px-3.5 py-2.5">
        <SearchInput
          testID="issue-search-input"
          clearTestID="issue-search-clear"
          value={searchQuery()}
          onInput={(v) => searchQuery.set(v)}
          placeholder={t("web.issue.page.find")}
          clearLabel={t("web.session.hub.clear")}
        />
        <If
          when={useNativeSegmented}
          else={
            <View testID="issue-filter-bar" class="flex-row items-center gap-1.5">
              <Each of={FILTERS} key={(kind) => kind}>
                {(kind) => (
                  <PillButton
                    testID={`issue-filter-${kind()}`}
                    size="sm"
                    tone={filter() === kind() ? "primary" : "plain"}
                    label={t(`shared.scope.${kind()}`)}
                    onPress={() => {
                      hapticSelection();
                      filter.set(kind());
                    }}
                    class="flex-1"
                  />
                )}
              </Each>
            </View>
          }
        >
          <SegmentedControl
            testID="issue-filter-segmented"
            class="w-full"
            items={filterItems()}
            selectedIndex={selectedFilterIndex()}
            onChange={(e) => {
              const next = FILTERS[e.index];
              if (next !== undefined) {
                hapticSelection();
                filter.set(next);
              }
            }}
          />
        </If>
      </View>

      <If
        when={hasFilteredIssues()}
        else={
          <EmptyPanel
            testID="issues-empty"
            icon={hasActiveFilter() ? "search" : "issues"}
            message={t("web.remote.issue.empty")}
            actionLabel={hasActiveFilter() ? t("web.session.hub.clearFilter") : undefined}
            actionIcon="refresh"
            actionTestID="issues-clear-filters"
            onAction={clearFilters}
          />
        }
      >
        <List
          testID="issues-list"
          each={filteredIssues()}
          keyExtractor={(issue) => issue.id}
          estimatedItemSize={96}
          class="min-h-0 flex-1"
          contentClass="gap-2.5 p-3.5"
        >
          {(issue) => {
            const active = computed(() => isDual() && props.selectedIssueId() === issue().id);
            return (
              <SectionCard
                testID={`issue-row-${issue().id}`}
                onPress={() => {
                  hapticImpact("light");
                  actionError.set(undefined);
                  props.onSelectIssue(issue().id);
                }}
                class={`gap-2 ${active() ? "border-focus bg-selected" : ""}`}
              >
                <View class="flex-row items-center justify-between gap-2">
                  <Text class="font-mono text-xs text-muted">#{String(issue().number)}</Text>
                  <View class="flex-row items-center gap-1.5">
                    <If when={props.session.machineLabel(issue().machineId)}>
                      {(label) => <StatusTag testID={`issue-machine-${issue().id}`} label={label()} icon="devices" tone="info" />}
                    </If>
                    <StatusTag label={t(`shared.status.${issue().status}`)} tone={statusTone(issue().status)} />
                  </View>
                </View>
                <Text class="text-sm font-semibold text-ink">{issue().title}</Text>
                <If when={issue().description}>{(desc) => <Text class="truncate text-xs text-muted">{desc()}</Text>}</If>
              </SectionCard>
            );
          }}
        </List>
      </If>
    </View>
  );

  const renderDetail = () => (
    <If when={selectedIssue()}>
      {(issue) => (
        <View testID="issue-detail" class="min-h-0 flex-1">
          <TopBar
            testID="issue-detail-bar"
            backTestID="issue-back"
            title={`#${String(issue().number)} ${issue().title}`}
            subtitle={issue().repo}
            onBack={isDual() ? undefined : () => props.onSelectIssue(undefined)}
            right={
              <PillButton
                testID="issue-copy-id"
                size="sm"
                tone={copiedIssueId() === issue().id ? "ok" : "plain"}
                icon={copiedIssueId() === issue().id ? "check" : "copy"}
                label={copiedIssueId() === issue().id ? t("web.base.rich.copied") : `#${String(issue().number)}`}
                onPress={() => copyIssueRef(issue())}
              />
            }
          />

          <If when={actionError()}>
            {(msg) => (
              <View testID="issue-error" class="mx-4 mt-2 rounded-lg border border-berry bg-bad-soft px-3 py-2">
                <Text class="text-xs font-medium text-berry">{msg()}</Text>
              </View>
            )}
          </If>

          <Scroll class="flex-1" contentClass="gap-3.5 p-4">
            <SectionCard class="gap-2.5">
              <View class="flex-row items-center justify-between gap-2">
                <Text class="text-xs font-semibold text-muted">{t("web.remote.issue.status")}</Text>
                <View class="flex-row items-center gap-1.5">
                  <If when={props.session.machineLabel(issue().machineId)}>
                    {(label) => <StatusTag testID="issue-detail-machine" label={label()} icon="devices" tone="info" />}
                  </If>
                  <StatusTag testID="issue-detail-status" label={t(`shared.status.${issue().status}`)} tone={statusTone(issue().status)} />
                </View>
              </View>
              <If when={issue().description}>{(desc) => <WidgetMarkdownText testID="issue-detail-description" text={desc()} size="sm" />}</If>
              <RemoteAttachmentStrip
                attachments={issue().attachments}
                baseUrl={() => props.session.credentials()?.baseUrl}
                signMediaUrl={props.session.signMediaUrl}
                testIDPrefix="issue-detail"
              />
              <If when={issue().moves.length > 0}>
                <View class="flex-row flex-wrap gap-2 pt-1">
                  <Each of={issue().moves} key={(move) => move.to}>
                    {(move) => (
                      <PillButton
                        testID={`issue-move-${move().to}`}
                        size="sm"
                        tone="plain"
                        label={move().to}
                        disabled={busy()}
                        onPress={() => {
                          void updateStatus(issue().id, move().to);
                        }}
                      />
                    )}
                  </Each>
                </View>
              </If>
            </SectionCard>

            <If when={issue().deliveryReceipt}>
              {(receipt) => (
                <SectionCard testID="issue-detail-receipt" class="gap-2">
                  <View class="flex-row items-center justify-between gap-2">
                    <Text class="text-xs font-semibold text-muted">{t("web.issue.receipt.title")}</Text>
                    <StatusTag label={t(`web.issue.receipt.kinds.${receipt().kind}`)} tone={receiptTone(receipt().kind)} />
                  </View>
                  <If when={receipt().kind === "answer"} else={<Text class="font-mono text-xs text-ink">{receiptHeadline(receipt())}</Text>}>
                    <WidgetMarkdownText text={receiptHeadline(receipt())} size="sm" />
                  </If>
                  <If when={receiptSummary(receipt())}>{(summary) => <Text class="text-xs text-muted">{summary()}</Text>}</If>
                </SectionCard>
              )}
            </If>

            <SectionCard class="gap-2.5">
              <View class="flex-row items-center gap-2">
                <PillButton
                  testID="issue-review-approve"
                  tone="ok"
                  size="sm"
                  icon="check"
                  label={t("web.remote.issue.approve")}
                  disabled={busy()}
                  onPress={() => {
                    void submitReview(issue().id, true);
                  }}
                  class="flex-1"
                />
                <PillButton
                  testID="issue-review-changes"
                  tone="danger"
                  size="sm"
                  icon="cross"
                  label={t("web.remote.issue.changes")}
                  disabled={busy()}
                  onPress={() => {
                    void submitReview(issue().id, false);
                  }}
                  class="flex-1"
                />
              </View>
            </SectionCard>
          </Scroll>

          <View class="flex-row items-center gap-2 border-t border-line bg-side px-3.5 py-2.5">
            <FieldInput
              testID="issue-comment-input"
              placeholder={t("web.remote.issue.comment")}
              value={currentCommentDraft()}
              onInput={(v) => setCommentDraft(issue().id, v)}
              onSubmit={() => {
                void submitComment(issue().id);
              }}
              class="min-w-0 flex-1"
            />
            <PillButton
              testID="issue-comment-send"
              tone="primary"
              size="sm"
              icon="send"
              label={t("web.remote.issue.comment")}
              disabled={!canSend()}
              onPress={() => {
                void submitComment(issue().id);
              }}
            />
          </View>
        </View>
      )}
    </If>
  );

  return (
    <SplitPane
      testID="issues-tab"
      layout={props.layout}
      hasSelection={() => selectedIssue() !== undefined}
      master={renderMaster}
      detail={renderDetail}
      emptyDetail={() => <EmptyPanel testID="issue-detail-empty" icon="issues" message={t("web.remote.issue.empty")} />}
    />
  );
}
