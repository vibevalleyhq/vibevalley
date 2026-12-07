import { computed, effect, signal, Text, untracked, View } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import {
  isClosedIssueStatus,
  type BaseRow,
  type Issue,
  type IssueComment,
  type IssueTimeline,
  type Milestone,
  type Note,
  type Run,
} from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { UserAvatar } from "../../../design/domain/Face";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import type { IconName } from "../../../design/icons";
import { Banner } from "../../../design/layout";
import { Markdown } from "../../../design/Markdown";
import { TextLink } from "../../../design/TextLink";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { verb } from "../../../design/verbs";
import { createAct } from "../../../infra/act";
import { api, newSendKey, reasonOf } from "../../../infra/api";
import { useNow } from "../../../infra/base/dom";
import { momentText, shortMomentText, tookText } from "../../../infra/base/format";
import { defineEndpointQuery, mutateEndpoint, ready, retryRead, useAgents, useEndpointMutation, useQuery, useQueryClient } from "../../../infra/query";
import { fixHrefOf } from "../../../infra/readiness";
import { plainText } from "../../../infra/rich";
import { RunSteps, runsHref } from "../../agent";
import { Attachments } from "../../channel";
import { BaseRowPicker, NoteLinkPills, resolveDescriptionNoteLinks, useNotes } from "../../note";
import { DictateButton, useDictateInto } from "../../voice";
import { type ActivityItem, type ActivityRow, arrangeActivity, mergeIssueActivity, remainingMessageAttachments } from "../model/activity";
import { useIssueRuns, useIssueTimeline, useNameOf } from "../model/history";
import {
  expandPickedMentions,
  filterIssueMentions,
  formatCommentMentionsForDisplay,
  insertIssueMention,
  issueMentionOptions,
  type IssueMentionOption,
  type PickedIssueMention,
  typedIssueMention,
} from "../model/mentions";
import { AgentFaceOf } from "./Marks";
import { IssueChromeContext } from "./Sheet";

const commentsEndpoint = defineEndpointQuery("issue.comment.list", retryRead);
const commentsQuery = (id: string) => commentsEndpoint({ id });

const MILESTONE_ICON: Record<Milestone["kind"], IconName> = {
  opened: "add",
  refined: "edit",
  started: "play",
  reported: "check",
  asked: "chat",
  failed: "warn",
  stopped: "stop",
  rejected: "undo",
  accepted: "ticked",
  closed: "check",
  status_changed: "partly",
  dates_changed: "calendar",
  assignee_changed: "agents",
  owner_changed: "agents",
  priority_changed: "bolt",
  tags_changed: "filter",
  parent_changed: "indent",
  dependencies_changed: "lock",
  relations_changed: "link",
  title_changed: "edit",
  repo_changed: "repos",
  mention_dispatched: "mention",
};

const milestoneTone = (kind: Milestone["kind"]) =>
  kind === "failed" || kind === "rejected"
    ? "berry"
    : kind === "asked"
      ? "wheat"
      : kind === "closed" || kind === "accepted"
        ? "leaf"
        : kind === "status_changed" || kind === "priority_changed" || kind === "started" || kind === "reported"
          ? "muted"
          : "faint";

function runMeta(run: Run, now: number): string {
  const parts = [tookText((run.endedAt ?? now) - run.startedAt)];
  if (run.spent?.cny !== undefined) parts.push(`¥${run.spent.cny.toFixed(2)}`);
  return parts.join(" · ");
}

function MilestoneRow(props: { item: Extract<ActivityItem, { kind: "milestone" }>; hasNext: boolean; headSessionId: string | undefined; now: number }) {
  const m = () => props.item.milestone;
  const saidInfo = computed(() => {
    const raw = m().said;
    if (!raw) return undefined;
    const settingsHref = fixHrefOf(m().fix);
    return { text: plainText(raw), ...(settingsHref !== undefined ? { settingsHref } : {}) };
  });
  const stepsSession = computed(() => props.item.run?.session ?? props.headSessionId);
  const runId = computed(() => (props.item.attachRunSteps ? m().run : undefined));

  return (
    <View testID="milestone" class="flex-row items-stretch gap-2.5">
      <View class="w-5 shrink-0 items-center">
        <View class="h-5 w-5 items-center justify-center rounded-full bg-side">
          <Icon name={MILESTONE_ICON[m().kind]} size={11} tone={milestoneTone(m().kind)} />
        </View>
        <If when={props.hasNext}>
          <View class="mt-1 w-px flex-1 bg-line" />
        </If>
      </View>
      <View class={`min-w-0 flex-1 ${props.hasNext ? "pb-3" : "pb-0.5"}`}>
        <View class="min-h-5 flex-row flex-wrap items-center gap-x-1.5 gap-y-0.5">
          <If when={m().who}>
            <Text class="min-w-0 truncate text-xs font-medium text-ink">{m().who}</Text>
          </If>
          <Text
            class={[
              "min-w-0 shrink text-xs leading-snug",
              m().kind === "failed" || m().kind === "rejected" ? "font-medium text-berry" : "text-ink",
              m().kind === "asked" ? "font-semibold" : "",
            ].join(" ")}
          >
            {plainText(m().text)}
          </Text>
          <If when={props.item.attachRunSteps ? props.item.run : undefined}>
            {(run) => <Text class="shrink-0 text-2xs text-faint tabular-nums">{runMeta(run(), props.now)}</Text>}
          </If>
          <View tooltip={<Bubble text={momentText(m().at)} />} class="ml-auto shrink-0">
            <Text class="text-2xs text-faint tabular-nums">{shortMomentText(m().at, props.now)}</Text>
          </View>
        </View>
        <If when={saidInfo()}>
          {(info) => (
            <View testID="milestone-said" class="mt-1 gap-0.5 rounded-md bg-side px-2.5 py-1.5">
              <Text class="text-xs leading-snug text-muted">{info().text}</Text>
              <If when={info().settingsHref}>
                {(href) => (
                  <TextLink href={href()} testid="activity-error-settings">
                    {t("web.issue.error.goSettings")}
                  </TextLink>
                )}
              </If>
            </View>
          )}
        </If>
        <If when={stepsSession() && runId() ? ([stepsSession()!, runId()!] as const) : undefined}>
          {(target) => <RunSteps session={target()[0]} run={target()[1]} />}
        </If>
      </View>
    </View>
  );
}

/** An image posted in an issue comment can become the before shot of an acceptance row. */
function BeforeShotPicker(props: { issue: Issue; attachmentId: string }) {
  const attach = (row: BaseRow) =>
    void api.issue.evidence
      .attach({ id: props.issue.id, row: row.id, side: "before", attachmentId: props.attachmentId })
      .then(() => toast(t("web.issue.acceptance.beforeSet", { row: row.id })))
      .catch((e: Error) => toast(reasonOf(e), "bad"));
  return (
    <If when={props.issue.acceptanceNoteId}>
      {(nid) => (
        <BaseRowPicker
          noteId={nid()}
          title={t("web.issue.acceptance.pickRow")}
          testid={`issue-evidence-rows-${props.attachmentId}`}
          onPick={attach}
          trigger={
            <View
              role="button"
              testID={`issue-evidence-before-${props.attachmentId}`}
              class="h-6 flex-row items-center gap-1 self-start rounded-sm px-1.5 hover:bg-hover"
            >
              <Icon name="diff" size={11} tone="muted" />
              <Text class="text-2xs text-muted">{t("web.issue.acceptance.setBefore")}</Text>
            </View>
          }
        />
      )}
    </If>
  );
}

function CommentRow(props: {
  comment: IssueComment;
  issue: Issue;
  notes: readonly Note[];
  authorName: string;
  nameOf: (agentId: string) => string;
  canDelete: boolean;
  deleting: boolean;
  onDelete: (commentId: string) => void;
  hasNext: boolean;
  now: number;
}) {
  const images = computed(() => props.comment.attachments.filter((a) => a.type.startsWith("image/")));
  const resolved = computed(() => resolveDescriptionNoteLinks(formatCommentMentionsForDisplay(props.comment.body, props.nameOf), props.notes));
  const agentId = () => (props.comment.author.kind === "agent" ? props.comment.author.id : undefined);
  const mentions = () => props.comment.mentions ?? [];
  return (
    <View testID={`issue-comment-${props.comment.id}`} class="group min-w-0 flex-row items-stretch gap-2.5">
      <View class="w-5 shrink-0 items-center">
        <View class="mt-1">
          <If when={agentId()} else={<UserAvatar size={20} rounded="full" />}>
            {(id) => <AgentFaceOf agent={id()} size={20} />}
          </If>
        </View>
        <If when={props.hasNext}>
          <View class="mt-1.5 w-px flex-1 bg-line" />
        </If>
      </View>
      <View class={`min-w-0 flex-1 ${props.hasNext ? "pb-3" : "pb-0.5"}`}>
        <View class="min-w-0 gap-1.5 rounded-lg border border-line bg-side px-3 py-2">
          <View class="flex-row items-center gap-2">
            <Text class="min-w-0 shrink truncate text-xs font-semibold text-ink">{props.authorName}</Text>
            <View class="ml-auto flex-row items-center gap-1.5 shrink-0">
              <If when={props.canDelete}>
                <View class="opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-within:opacity-100">
                  <IconButton
                    icon="delete"
                    size={12}
                    label={verb("delete")}
                    testid={`issue-comment-delete-${props.comment.id}`}
                    disabled={props.deleting}
                    onClick={() => props.onDelete(props.comment.id)}
                  />
                </View>
              </If>
              <View tooltip={<Bubble text={momentText(props.comment.createdAt)} />} class="shrink-0">
                <Text class="text-2xs text-faint tabular-nums">{shortMomentText(props.comment.createdAt, props.now)}</Text>
              </View>
            </View>
          </View>
          <If when={mentions().length > 0}>
            <View testID="issue-comment-mentions" class="flex-row flex-wrap items-center gap-1">
              <Each of={mentions()} key={(m) => `${m.kind}:${m.id}`}>
                {(m) => {
                  const isAgent = () => m().kind === "agent";
                  const label = () => (isAgent() ? props.nameOf(m().id) : t("web.note.blocks.user"));
                  return (
                    <View testID={`issue-comment-mention-chip-${m().id}`} class="flex-row items-center gap-1 rounded-sm bg-selected px-1.5 py-0.5">
                      <If when={isAgent()} else={<UserAvatar size={12} rounded="full" />}>
                        <AgentFaceOf agent={m().id} size={12} />
                      </If>
                      <Text class="text-2xs font-medium text-ink">{`@${label()}`}</Text>
                    </View>
                  );
                }}
              </Each>
            </View>
          </If>
          <If when={props.comment.body.trim() !== "" || props.comment.attachments.length === 0}>
            <View testID="issue-message-body" class="min-w-0">
              <Markdown size="sm" text={resolved().markdown} />
              <NoteLinkPills links={resolved().links} />
            </View>
          </If>
          <If when={remainingMessageAttachments({ text: props.comment.body, attachments: props.comment.attachments })}>
            {(files) => <Attachments files={files()} />}
          </If>
          <If when={images().length > 0}>
            <View class="flex-row flex-wrap gap-1">
              <Each of={images()} key={(a) => a.id}>
                {(a) => <BeforeShotPicker issue={props.issue} attachmentId={a().id} />}
              </Each>
            </View>
          </If>
        </View>
      </View>
    </View>
  );
}

function QuietMilestoneRow(props: { item: Extract<ActivityItem, { kind: "milestone" }>; hasNext: boolean; now: number }) {
  const m = () => props.item.milestone;
  return (
    <View testID="milestone" class="flex-row items-stretch gap-2.5">
      <View class="w-5 shrink-0 items-center">
        <View class="h-5 w-5 items-center justify-center rounded-full bg-side">
          <Icon name={MILESTONE_ICON[m().kind]} size={11} tone={milestoneTone(m().kind)} />
        </View>
        <If when={props.hasNext}>
          <View class="mt-0.5 w-px flex-1 bg-line" />
        </If>
      </View>
      <View class={`min-h-5 min-w-0 flex-1 flex-row flex-wrap items-center gap-x-1.5 gap-y-0.5 ${props.hasNext ? "pb-2" : "pb-0.5"}`}>
        <If when={m().who}>
          <Text class="shrink-0 text-xs font-medium text-ink">{m().who}</Text>
        </If>
        <Text class="min-w-0 shrink text-xs text-muted">{plainText(m().text)}</Text>
        <View tooltip={<Bubble text={momentText(m().at)} />} class="ml-auto shrink-0">
          <Text class="text-2xs text-faint tabular-nums">{shortMomentText(m().at, props.now)}</Text>
        </View>
      </View>
    </View>
  );
}

function dayLabel(at: number, now: number): string {
  const d = new Date(Math.round(at));
  const n = new Date(Math.round(now));
  const midnight = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const days = Math.round((midnight(n) - midnight(d)) / 86_400_000);
  if (days === 0) return t("web.issue.activity.today");
  if (days === 1) return t("web.issue.activity.yesterday");
  return d.getFullYear() === n.getFullYear()
    ? t("web.issue.activity.date", { m: d.getMonth() + 1, d: d.getDate() })
    : t("web.issue.activity.dateYear", { y: d.getFullYear(), m: d.getMonth() + 1, d: d.getDate() });
}

const asMilestone = (entry: ActivityItem) => (entry.kind === "milestone" ? entry : undefined);
const asComment = (entry: ActivityItem) => (entry.kind === "comment" ? entry : undefined);
const asItemRow = (row: ActivityRow) => (row.kind === "item" ? row : undefined);
const asFoldRow = (row: ActivityRow) => (row.kind === "fold" ? row : undefined);
const asDayRow = (row: ActivityRow) => (row.kind === "day" ? row : undefined);

/** Unified chronological activity stream merging milestones, standalone comments, and expandable per-run steps. */
export function IssueActivity(props: {
  issue: Issue;
  headSessionId?: string | undefined;
  timeline?: IssueTimeline | undefined;
  timelinePending?: boolean | undefined;
  rounds?: number | undefined;
  runsVersion?: string | undefined;
}) {
  const now = useNow();
  const queries = useQueryClient();
  const nameOf = useNameOf();
  const allAgents = useAgents();
  const act = createAct((msg) => toast(msg, "bad"));
  const deleteCommentMut = useEndpointMutation("issue.comment.delete");
  const notesQuery = useNotes(() => ({}));
  const allNotes = computed(() => ready(notesQuery, []));
  const commentDraft = signal("");
  const commentCaret = signal(0);
  const pickedMentions = signal<readonly PickedIssueMention[]>([]);
  const mentionIdx = signal(0);
  const mentionDismissed = signal(false);
  const dictate = useDictateInto(commentDraft, (next) => {
    commentDraft.set(next);
    commentCaret.set(next.length);
  });
  const mentionCandidates = computed(() => issueMentionOptions(ready(allAgents, [])));
  const activeTypedMention = computed(() => (mentionDismissed() ? undefined : typedIssueMention(commentDraft(), commentCaret())));
  const offeredMentions = computed(() => {
    const typed = activeTypedMention();
    return typed ? filterIssueMentions(mentionCandidates(), typed.query) : [];
  });
  const pickMention = (opt: IssueMentionOption) => {
    const typed = untracked(activeTypedMention);
    if (!typed) return;
    const inserted = insertIssueMention(untracked(commentDraft), untracked(commentCaret), typed.start, opt.shown);
    commentDraft.set(inserted.text);
    commentCaret.set(inserted.caret);
    pickedMentions.update((prev) => [...prev.filter((p) => p.shown !== opt.shown), { shown: opt.shown, token: opt.token }]);
    mentionIdx.set(0);
    mentionDismissed.set(false);
  };
  // The server refuses comments on closed issues; say so up front instead of after the user typed one.
  const closedForComments = () => isClosedIssueStatus(props.issue.status);

  const ownTimelineQuery = useIssueTimeline(
    () => props.issue,
    () => props.rounds ?? (props.issue.refining ? 1 : 0),
    () => props.timeline === undefined,
  );
  const timeline = computed(() => props.timeline ?? ready(ownTimelineQuery, undefined));
  const runsVersion = computed(
    () => props.runsVersion ?? `${props.issue.stage.state}:${props.issue.refining?.session ?? ""}:${props.issue.findings.length}:${props.issue.closedAt ?? ""}`,
  );
  const runsQuery = useIssueRuns(() => props.issue.id, runsVersion);
  const runs = computed(() => ready(runsQuery, []));

  const commentsRes = useQuery(() => commentsQuery(props.issue.id));
  const commentsError = computed(() => {
    const err = commentsRes.error();
    return err !== undefined ? reasonOf(err) : undefined;
  });

  const items = computed(() => mergeIssueActivity(timeline()?.milestones ?? [], ready(commentsRes, []), runs()));
  const filter = signal<"all" | "comments">("all");
  const expandedFolds = signal<ReadonlySet<string>>(new Set());
  const rows = computed(() => {
    const raw = arrangeActivity(items(), { filter: filter(), expanded: expandedFolds() });
    return raw.map((row, idx) => ({
      row,
      hasNext: idx + 1 < raw.length && raw[idx + 1].kind !== "day",
    }));
  });
  const commentCount = computed(() => items().filter((i) => i.kind === "comment").length);
  const timelineLoading = computed(() => (props.timeline === undefined ? ownTimelineQuery.status() === "pending" : props.timelinePending === true));
  const chrome = IssueChromeContext();

  effect(() => {
    const sid = props.headSessionId;
    chrome?.setTrajectoryHref(sid ? runsHref({ session: sid, issue: props.issue.id }) : undefined);
    return () => chrome?.setTrajectoryHref(undefined);
  });

  // act.busy() only flips after the first await, so one keystroke reaching both onSubmit and the button
  // could post twice; the synchronous flag plus a per-draft sendKey lets the server drop the duplicate.
  let sending = false;
  const sendComment = () => {
    const raw = untracked(commentDraft);
    const picked = untracked(pickedMentions);
    const text = expandPickedMentions(raw, picked).trim();
    if (!text || sending || act.busy() || untracked(closedForComments)) return;
    sending = true;
    const sendKey = newSendKey();
    commentDraft.set("");
    commentCaret.set(0);
    pickedMentions.set([]);
    mentionIdx.set(0);
    mentionDismissed.set(false);
    void act
      .run(async () => {
        await mutateEndpoint(queries, "issue.comment.create", { id: props.issue.id, text, sendKey });
        return true;
      })
      .then((ok) => {
        if (ok !== true && untracked(commentDraft) === "") {
          commentDraft.set(raw);
          commentCaret.set(raw.length);
          pickedMentions.set(picked);
        }
      })
      .finally(() => {
        sending = false;
      });
  };

  return (
    <View testID="issue-activity" accessibilityLabel={t("web.issue.activity.title")} class="mt-7 border-t border-line pt-5">
      <View class="mb-3 min-h-6 flex-row items-center gap-2">
        <Text class="text-xs font-semibold text-muted">{t("web.issue.activity.title")}</Text>
        <View class="ml-auto flex-row items-center gap-0.5 rounded-lg bg-side p-0.5">
          <Each of={["all", "comments"] as const} key={(f) => f}>
            {(f) => (
              <View
                role="button"
                testID={`issue-activity-filter-${f()}`}
                onPress={() => filter.set(f())}
                class={`h-6 flex-row items-center gap-1 rounded-md px-2 ${filter() === f() ? "bg-page" : "hover:bg-hover"}`}
              >
                <Text class={`text-2xs ${filter() === f() ? "font-medium text-ink" : "text-muted"}`}>
                  {f() === "all" ? t("web.issue.activity.filterAll") : t("web.issue.activity.filterComments")}
                </Text>
                <Text class="text-2xs text-faint tabular-nums">{f() === "all" ? items().length : commentCount()}</Text>
              </View>
            )}
          </Each>
        </View>
      </View>
      <If when={commentsError()}>{(error) => <Banner class="mb-3">{error()}</Banner>}</If>
      <If
        when={rows().length > 0}
        else={
          <View testID="issue-activity-empty" class="flex-row items-center gap-2 rounded-lg border border-line bg-side px-3.5 py-2.5">
            <Icon name="chat" size={14} tone="faint" />
            <Text class="min-w-0 flex-1 text-xs text-muted">
              {filter() === "comments" && items().length > 0
                ? t("web.issue.activity.emptyComments")
                : timelineLoading()
                  ? t("web.issue.reading")
                  : t("web.issue.activity.empty")}
            </Text>
          </View>
        }
      >
        <View class="gap-0">
          <Each of={rows()} key={(entry) => entry.row.key}>
            {(entry) => (
              <If
                when={asItemRow(entry().row)}
                else={
                  <If
                    when={asFoldRow(entry().row)}
                    else={
                      <If when={asDayRow(entry().row)}>
                        {(d) => <Text class="pt-2.5 pb-1.5 text-2xs font-medium text-faint">{dayLabel(d().at, now())}</Text>}
                      </If>
                    }
                  >
                    {(f) => (
                      <View
                        role="button"
                        testID="issue-activity-fold"
                        onPress={() => expandedFolds.set(new Set([...untracked(expandedFolds), f().key]))}
                        class="flex-row items-stretch gap-2.5 rounded-md hover:bg-hover"
                      >
                        <View class="w-5 shrink-0 items-center">
                          <View class="h-5 w-5 items-center justify-center rounded-full bg-side">
                            <Icon name="more" size={11} tone="faint" />
                          </View>
                          <If when={entry().hasNext}>
                            <View class="mt-0.5 w-px flex-1 bg-line" />
                          </If>
                        </View>
                        <View class={`min-h-5 flex-1 justify-center ${entry().hasNext ? "pb-2" : "pb-0.5"}`}>
                          <Text class="text-2xs text-faint">{t("web.issue.activity.folded", { n: f().items.length })}</Text>
                        </View>
                      </View>
                    )}
                  </If>
                }
              >
                {(r) => (
                  <If
                    when={asMilestone(r().item)}
                    else={
                      <If when={asComment(r().item)}>
                        {(cmt) => (
                          <CommentRow
                            comment={cmt().comment}
                            issue={props.issue}
                            notes={allNotes()}
                            authorName={cmt().comment.author.kind === "agent" ? nameOf()(cmt().comment.author.id) : t("web.note.blocks.user")}
                            nameOf={nameOf()}
                            canDelete={cmt().comment.author.kind === "user" && !closedForComments()}
                            deleting={deleteCommentMut.pending()}
                            onDelete={(commentId) => void deleteCommentMut.mutate({ id: props.issue.id, commentId })}
                            hasNext={entry().hasNext}
                            now={now()}
                          />
                        )}
                      </If>
                    }
                  >
                    {(ms) => (
                      <If when={!r().quiet} else={<QuietMilestoneRow item={ms()} hasNext={entry().hasNext} now={now()} />}>
                        <MilestoneRow item={ms()} hasNext={entry().hasNext} headSessionId={props.headSessionId} now={now()} />
                      </If>
                    )}
                  </If>
                )}
              </If>
            )}
          </Each>
        </View>
      </If>
      <If when={offeredMentions().length > 0 && !closedForComments()}>
        <View testID="issue-mention-menu" class="mt-3 gap-0.5 rounded-lg border border-line bg-elevated p-1 shadow-float">
          <Each of={offeredMentions()} key={(o) => o.key}>
            {(opt, idx) => {
              const selected = () => idx() === Math.min(mentionIdx(), Math.max(0, offeredMentions().length - 1));
              return (
                <View
                  role="button"
                  testID={`issue-mention-opt-${opt().actor.kind === "agent" ? opt().actor.id : "user"}`}
                  onPress={() => pickMention(opt())}
                  class={`cursor-pointer flex-row items-center gap-2 rounded-md px-2 py-1.5 ${selected() ? "bg-selected" : "hover:bg-hover"}`}
                >
                  <If when={opt().actor.kind === "agent"} else={<UserAvatar size={16} rounded="full" />}>
                    <AgentFaceOf agent={opt().actor.id} size={16} />
                  </If>
                  <Text class="text-xs font-medium text-ink">{opt().name}</Text>
                  <Text class="min-w-0 flex-1 truncate text-2xs text-faint">{opt().note}</Text>
                </View>
              );
            }}
          </Each>
        </View>
      </If>
      <View testID="issue-comment-composer" class="mt-4 overflow-hidden rounded-xl border border-line bg-page focus-within:border-focus">
        <Input
          multiline
          testID="issue-comment-input"
          accessibilityLabel={t("web.issue.conversation.placeholder")}
          placeholder={closedForComments() ? t("web.issue.conversation.closedPlaceholder") : t("web.issue.conversation.placeholder")}
          value={commentDraft()}
          readonly={act.busy() || closedForComments()}
          submitBehavior="submit"
          onChange={(e) => {
            commentDraft.set(e.value);
            commentCaret.set(e.value.length);
            mentionDismissed.set(false);
            mentionIdx.set(0);
          }}
          onSelectionChange={(e) => {
            dictate.select(e);
            commentCaret.set(e.end);
          }}
          onKeyPress={(e) => {
            const list = untracked(offeredMentions);
            if (list.length === 0) return;
            if (e.key === "ArrowDown") {
              mentionIdx.set((untracked(mentionIdx) + 1) % list.length);
            } else if (e.key === "ArrowUp") {
              mentionIdx.set((untracked(mentionIdx) + list.length - 1) % list.length);
            } else if (e.key === "Escape") {
              mentionDismissed.set(true);
            } else if (e.key === "Tab") {
              pickMention(list[Math.min(untracked(mentionIdx), list.length - 1)]);
            }
          }}
          onSubmit={() => {
            const list = untracked(offeredMentions);
            if (list.length > 0) {
              pickMention(list[Math.min(untracked(mentionIdx), list.length - 1)]);
              return;
            }
            sendComment();
          }}
          class="min-h-17 max-h-40 w-full bg-transparent px-3.5 pt-2.5 pb-1.5 text-sm leading-relaxed text-ink placeholder:text-faint"
        />
        <View class="flex-row items-center justify-between border-t border-line bg-side px-3 py-2">
          <Text class="text-2xs text-faint">{closedForComments() ? t("web.issue.conversation.closedHint") : t("web.issue.conversation.sendHint")}</Text>
          <DictateButton dictate={dictate} testid="issue-comment-dictate" class="mr-1 ml-auto" disabled={act.busy() || closedForComments()} />
          <Button
            size="compact"
            tone="primary"
            icon="send"
            testID="issue-comment-send"
            disabled={act.busy() || closedForComments() || commentDraft().trim() === ""}
            onPress={sendComment}
          >
            {t("web.issue.conversation.postComment")}
          </Button>
        </View>
      </View>
    </View>
  );
}
