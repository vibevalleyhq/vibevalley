import { Clipboard, computed, Image, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  isClosedIssueStatus,
  type Attachment,
  type DeliveryReceipt,
  type Issue,
  type IssueAction,
  type IssueAnswer,
  type Note as ProtocolNote,
  type Question as QuestionItem,
} from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Checkbox } from "../../../design/Checkbox";
import { splitMarkdownCompareBlocks } from "../../../design/compareModel";
import { fileKind } from "../../../design/domain/AttachmentTile";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import type { IconName } from "../../../design/icons";
import { Lightbox, type Picture } from "../../../design/Lightbox";
import { extractInlineAttachmentIds, Markdown } from "../../../design/Markdown";
import { Tag, type TagTone } from "../../../design/Tag";
import { TextLink } from "../../../design/TextLink";
import { toast } from "../../../design/toasts";
import { mix } from "../../../design/tone";
import { createAct } from "../../../infra/act";
import { api, background } from "../../../infra/api";
import { fileUrl, useAttachmentFile } from "../../../infra/attachmentFile";
import { useNow } from "../../../infra/base/dom";
import { shortMomentText, tookText } from "../../../infra/base/format";
import { perform } from "../../../infra/issueActions";
import { ready } from "../../../infra/query";
import { Link as A } from "../../../infra/router";
import { useIntents } from "../../../infra/state/intent";
import { InlineRichText, IssueBodyEditor } from "../../note";
import { SubagentProgress } from "../../session";
import { useIssueRuns } from "../model/history";
import { issueTag, runText, tagOpen, tagText } from "../model/issue";
import { localizeIssueError } from "../model/issueError";
import { issueMove, issueMoveOf, sendMove } from "../model/moves";
import type { CriterionRow } from "../model/overview";
import { updateIssueAttachments } from "../model/write";
import { ActLines } from "./ActLines";
import { IssueAttachments } from "./IssueAttachments";
import { StatusMark } from "./Marks";
import { IssueSheet, Note, Property, ReadOnlyValue, SheetLabel, useIssueDanger } from "./Sheet";
import { parseCriterion } from "./TodoSections";

/** A question of the helper's: its options are replies as they are, one click each. */
export function Question(props: { ask: QuestionItem; busy: boolean; onPick: (words: string) => void }) {
  return (
    <View class="mt-2.5">
      <Text class="text-sm text-ink">{props.ask.question}</Text>
      <If when={props.ask.options.length}>
        <View class="mt-1.5 flex-row flex-wrap gap-1.5" accessibilityLabel={t("web.issue.detail.answerTo", { question: props.ask.question })}>
          <Each of={props.ask.options} key={(o) => o}>
            {(o) => (
              <Button testID="answer-option" disabled={props.busy} onPress={() => props.onPick(o())}>
                {o()}
              </Button>
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}

const resultMark: Record<NonNullable<CriterionRow["result"]>, { icon: IconName; tone: TagTone; label: string }> = {
  met: { icon: "check", tone: "ok", label: t("web.issue.detail.result.met") },
  unmet: { icon: "cross", tone: "bad", label: t("web.issue.detail.result.unmet") },
  unsure: { icon: "warn", tone: "wait", label: t("web.issue.detail.result.unsure") },
};

export function Criteria(props: {
  rows: CriterionRow[];
  checking: boolean;
  editable?: boolean | undefined;
  busy?: boolean | undefined;
  issues?: readonly Issue[] | undefined;
  notes?: readonly ProtocolNote[] | undefined;
  onToggle?: ((index: number, nextChecked: boolean) => Promise<boolean | void> | void) | undefined;
  onOpenIssue?: ((id: string) => void) | undefined;
  onOpenNote?: ((id: string) => void) | undefined;
}) {
  const pendingTicks = signal<ReadonlyMap<number, boolean>>(new Map());
  const toggleRow = async (index: number, nextChecked: boolean) => {
    if (props.busy === true || !props.onToggle) return;
    const prevMap = new Map(untracked(pendingTicks));
    prevMap.set(index, nextChecked);
    pendingTicks.set(prevMap);
    try {
      await props.onToggle(index, nextChecked);
    } finally {
      const cleanupMap = new Map(untracked(pendingTicks));
      cleanupMap.delete(index);
      pendingTicks.set(cleanupMap);
    }
  };
  const canToggle = () => (props.checking || props.editable === true) && props.onToggle !== undefined;
  return (
    <View class="overflow-hidden rounded-lg border border-line bg-page">
      <View class="flex-row items-center border-b border-line bg-side">
        <View
          accessibilityLabel={t("web.issue.todo.criteriaTable.colCheck")}
          class="w-9 shrink-0 items-center justify-center border-r border-line py-1.5"
          style={{ borderColor: mix("line", 0.55) }}
        >
          <If when={canToggle()} else={<Text class="text-2xs text-muted">#</Text>}>
            <Icon name="ticked" size={11} tone="muted" />
          </If>
        </View>
        <View class="min-w-0 flex-1 flex-row items-center gap-1.5 border-r border-line px-3 py-1.5" style={{ borderColor: mix("line", 0.55) }}>
          <Icon name="issues" size={11} tone="muted" />
          <Text class="text-2xs font-medium text-muted">{t("web.issue.todo.criteriaTable.colItem")}</Text>
        </View>
        <View class="w-32 shrink-0 flex-row items-center gap-1 border-r border-line px-2.5 py-1.5" style={{ borderColor: mix("line", 0.55) }}>
          <Icon name="check" size={11} tone="muted" />
          <Text class="text-2xs font-medium text-muted">{t("web.issue.todo.criteriaTable.colStatus")}</Text>
        </View>
        <View class="w-44 shrink-0 flex-row items-center gap-1 px-3 py-1.5">
          <Icon name="notes" size={11} tone="muted" />
          <Text class="text-2xs font-medium text-muted">{t("web.issue.todo.criteriaTable.colProof")}</Text>
        </View>
      </View>
      <Each of={props.rows} key={(_, idx) => String(idx)}>
        {(r, i) => {
          const parsed = () => parseCriterion(r().text);
          const isChecked = () => pendingTicks().get(i()) ?? parsed().checked;
          const basisText = () => r().proof || parsed().proof;
          return (
            <View
              testID="criterion"
              class={`flex-row items-stretch ${i() < props.rows.length - 1 ? "border-b" : ""}`}
              style={i() < props.rows.length - 1 ? { borderColor: mix("line", 0.55) } : undefined}
            >
              <View class="w-9 shrink-0 items-center justify-center border-r border-line py-2" style={{ borderColor: mix("line", 0.55) }}>
                <If when={canToggle()} else={<Text class="text-2xs text-muted tabular-nums">{i() + 1}</Text>}>
                  <Checkbox
                    testid="criterion-tick"
                    label={t("web.issue.detail.ticked", { criterion: parsed().text })}
                    checked={isChecked()}
                    disabled={props.busy === true}
                    onChange={(next) => void toggleRow(i(), next)}
                  />
                </If>
              </View>
              <View class="min-w-0 flex-1 justify-center border-r border-line px-3 py-2" style={{ borderColor: mix("line", 0.55) }}>
                <InlineRichText
                  text={parsed().text}
                  notes={props.notes ?? []}
                  issues={props.issues ?? []}
                  containerClass="px-0"
                  textClass="text-sm"
                  toneClass={isChecked() ? "text-muted line-through" : "text-ink"}
                  onOpenNote={(nid) => props.onOpenNote?.(nid)}
                  onOpenIssue={(iid) => props.onOpenIssue?.(iid)}
                />
              </View>
              <View class="w-32 shrink-0 justify-center gap-1 border-r border-line px-2.5 py-2" style={{ borderColor: mix("line", 0.55) }}>
                <If
                  when={r().result}
                  else={
                    <View testID="criterion-unsaid" accessibilityLabel={t("web.issue.detail.unsaid")}>
                      <Tag
                        tone={isChecked() ? "ok" : "neutral"}
                        icon={isChecked() ? "check" : undefined}
                        label={isChecked() ? t("web.issue.todo.criteriaTable.statusDone") : t("web.issue.detail.unsaid")}
                      />
                    </View>
                  }
                >
                  {(res) => (
                    <View class="gap-1">
                      <Tag icon={resultMark[res()].icon} tone={resultMark[res()].tone} label={resultMark[res()].label} />
                      <Text class="text-2xs text-faint">{t("web.issue.detail.reviewed")}</Text>
                      <If when={isChecked()}>
                        <View testID="criterion-human-verified">
                          <Tag tone="ok" icon="check" label={t("web.issue.todo.criteriaTable.statusDone")} />
                        </View>
                      </If>
                    </View>
                  )}
                </If>
              </View>
              <View class="w-44 shrink-0 justify-center px-3 py-2">
                <If when={basisText()} else={<Text class="text-xs leading-snug text-faint">{t("web.issue.todo.criteriaTable.proofEmpty")}</Text>}>
                  {(proof) => (
                    <InlineRichText
                      text={proof()}
                      notes={props.notes ?? []}
                      issues={props.issues ?? []}
                      containerClass="px-0"
                      textClass="text-xs"
                      toneClass="text-muted"
                      onOpenNote={(nid) => props.onOpenNote?.(nid)}
                      onOpenIssue={(iid) => props.onOpenIssue?.(iid)}
                    />
                  )}
                </If>
              </View>
            </View>
          );
        }}
      </Each>
    </View>
  );
}

function receiptKindMeta(kind: DeliveryReceipt["kind"]): { readonly icon: IconName; readonly tone: TagTone; readonly label: string } {
  switch (kind) {
    case "pull_request":
      return { icon: "branch", tone: "info", label: t("web.issue.receipt.kinds.pull_request") };
    case "commit":
      return { icon: "diff", tone: "ok", label: t("web.issue.receipt.kinds.commit") };
    case "note":
      return { icon: "notes", tone: "wait", label: t("web.issue.receipt.kinds.note") };
    case "answer":
      return { icon: "chat", tone: "neutral", label: t("web.issue.receipt.kinds.answer") };
  }
}

function ReceiptGalleryThumb(props: { readonly file: Attachment; readonly onKnown: (id: string, path: string) => void; readonly onOpen: () => void }) {
  const fileRes = useAttachmentFile(() => props.file.id);
  const src = computed(() => {
    const f = fileRes();
    if (f) {
      props.onKnown(props.file.id, f.path);
      return fileUrl(f.path);
    }
    return undefined;
  });

  return (
    <If when={src()}>
      {(url) => (
        <View
          role="button"
          testID={`delivery-receipt-gallery-item-${props.file.id}`}
          accessibilityLabel={props.file.name}
          onPress={props.onOpen}
          class="w-28 overflow-hidden rounded-md border border-line bg-side hover:border-faint hover:opacity-90"
        >
          <Image testID="delivery-receipt-gallery-thumb" src={url()} class="h-16 w-28 object-cover" />
          <View class="border-t border-line px-1.5 py-0.5">
            <Text class="truncate text-2xs text-ink">{props.file.name}</Text>
          </View>
        </View>
      )}
    </If>
  );
}

const COMPARE_FENCE_RE = /(?:^|\n)[ \t]{0,3}(?:`{3,}|~{3,})compare\b/iu;

export function DeliveryReceiptCard(props: { receipt: DeliveryReceipt; attachments?: readonly Attachment[] | undefined; class?: string }) {
  const meta = computed(() => receiptKindMeta(props.receipt.kind));
  const summaryText = computed(() => props.receipt.summary ?? "");
  const hasVisualDiff = computed(() => COMPARE_FENCE_RE.test(summaryText()) || splitMarkdownCompareBlocks(summaryText()).some((seg) => seg.kind === "compare"));
  const inlineAttachmentIds = computed(() => extractInlineAttachmentIds(summaryText()));
  const galleryAttachments = computed(() => (props.attachments ?? []).filter((a) => fileKind(a.type) === "image" && !inlineAttachmentIds().has(a.id)));
  const knownPaths = signal<ReadonlyMap<string, string>>(new Map());
  const galleryAt = signal<number | undefined>(undefined);
  const pictures = computed((): readonly Picture[] =>
    galleryAttachments().flatMap((att) => {
      const path = knownPaths().get(att.id);
      return path !== undefined ? [{ src: fileUrl(path), name: att.name, path }] : [];
    }),
  );
  const copySha = (sha: string) => {
    void Clipboard.writeText(sha).then(
      () => toast(t("web.base.rich.copied")),
      () => undefined,
    );
  };
  return (
    <View testID="delivery-receipt" class={`gap-2 rounded-lg border border-line bg-page p-3.5 ${props.class ?? ""}`}>
      <View class="flex-row flex-wrap items-center justify-between gap-2">
        <View class="flex-row items-center gap-2">
          <Text class="text-xs font-semibold text-muted">{t("web.issue.receipt.title")}</Text>
          <Tag icon={meta().icon} tone={meta().tone} label={meta().label} />
          <If when={hasVisualDiff()}>
            <View testID="delivery-receipt-visual-diff-badge">
              <Tag icon="diff" tone="info" label={t("web.base.compare.title")} />
            </View>
          </If>
        </View>
        <If when={props.receipt.kind === "pull_request" && props.receipt.branch ? props.receipt.branch : undefined}>
          {(branch) => (
            <View class="rounded-sm bg-side px-1.5 py-0.5">
              <Text class="font-mono text-2xs text-muted">{branch()}</Text>
            </View>
          )}
        </If>
        <If when={props.receipt.kind === "commit" && props.receipt.branch ? props.receipt.branch : undefined}>
          {(branch) => (
            <View class="rounded-sm bg-side px-1.5 py-0.5">
              <Text class="font-mono text-2xs text-muted">{branch()}</Text>
            </View>
          )}
        </If>
      </View>

      <If when={props.receipt.kind === "pull_request" ? props.receipt : undefined}>
        {(pr) => (
          <View class="gap-1.5">
            <View
              role="link"
              testID="delivery-receipt-pr-link"
              onPress={() => background(api.host.openUrl({ url: pr().url }))}
              class="flex-row items-center gap-1.5 self-start rounded-md border border-line bg-side px-2.5 py-1 hover:bg-hover"
            >
              <Icon name="branch" size={12} tone="water" />
              <Text class="text-xs font-medium text-ink underline">{pr().number !== undefined ? `PR #${pr().number}` : t("web.issue.receipt.openPr")}</Text>
              <Text class="max-w-72 truncate font-mono text-2xs text-muted">{pr().url}</Text>
            </View>
            <If when={pr().summary}>{(summary) => <Markdown size="sm" text={summary()} />}</If>
          </View>
        )}
      </If>

      <If when={props.receipt.kind === "commit" ? props.receipt : undefined}>
        {(commit) => (
          <View class="gap-1.5">
            <View class="flex-row items-center gap-1.5">
              <View class="rounded-sm bg-side px-2 py-0.5">
                <Text testID="delivery-receipt-commit-sha" class="font-mono text-xs font-medium text-ink">
                  {commit().sha.slice(0, 12)}
                </Text>
              </View>
              <IconButton icon="copy" size={14} label={t("web.base.rich.copy")} onClick={() => copySha(commit().sha)} />
            </View>
            <If when={commit().summary}>{(summary) => <Markdown size="sm" text={summary()} />}</If>
          </View>
        )}
      </If>

      <If when={props.receipt.kind === "note" ? props.receipt : undefined}>
        {(note) => (
          <View class="gap-1.5">
            <A
              href={`/notes/${encodeURIComponent(note().noteId)}`}
              testID="delivery-receipt-note-link"
              class="flex-row items-center gap-1.5 self-start rounded-md border border-line bg-side px-2.5 py-1 hover:bg-hover"
            >
              <Icon name="notes" size={12} tone="water" />
              <Text class="text-xs font-medium text-ink underline">{note().title || note().noteId}</Text>
              <Text class="text-2xs text-muted">{t("web.issue.receipt.openNote")}</Text>
            </A>
            <If when={note().summary}>{(summary) => <Markdown size="sm" text={summary()} />}</If>
          </View>
        )}
      </If>

      <If when={props.receipt.kind === "answer" ? props.receipt : undefined}>
        {(ans) => (
          <View testID="delivery-receipt-answer" class="min-w-0">
            <Markdown size="sm" text={ans().summary} />
          </View>
        )}
      </If>

      <If when={galleryAttachments().length > 0}>
        <View testID="delivery-receipt-gallery" class="gap-1.5 border-t border-line pt-2">
          <Text class="text-2xs font-semibold text-muted">{t("web.note.base.gallery")}</Text>
          <View class="flex-row flex-wrap gap-2">
            <Each of={galleryAttachments()} key={(a) => a.id}>
              {(att) => (
                <ReceiptGalleryThumb
                  file={att()}
                  onKnown={(id, path) => {
                    const prev = untracked(knownPaths);
                    if (prev.get(id) !== path) {
                      const next = new Map(prev);
                      next.set(id, path);
                      knownPaths.set(next);
                    }
                  }}
                  onOpen={() => {
                    const idx = galleryAttachments().findIndex((item) => item.id === att().id);
                    if (idx >= 0) galleryAt.set(idx);
                  }}
                />
              )}
            </Each>
          </View>
          <Lightbox pictures={pictures()} at={galleryAt()} onAt={(at) => galleryAt.set(at)} />
        </View>
      </If>
    </View>
  );
}

function Runs(props: { issue: string; version: string }) {
  const query = useIssueRuns(
    () => props.issue,
    () => props.version,
  );
  const runs = computed(() => ready(query, []));
  const reversedRuns = computed(() => runs().toReversed());
  const now = useNow();
  return (
    <If when={runs().length > 0} else={<Text class="text-xs text-faint">{t("web.issue.detail.noRuns")}</Text>}>
      <View>
        <Text class="mb-2 text-xs text-muted tabular-nums">{t("web.issue.detail.runCount", { n: runs().length })}</Text>
        <Each of={reversedRuns()} key={(run) => run.id}>
          {(r) => (
            <View class="flex-row items-baseline gap-3 pb-2">
              <Text class="w-24 shrink-0 text-xs text-muted tabular-nums">{shortMomentText(r().startedAt, now())}</Text>
              <View class="min-w-0 flex-1">
                <Text class="text-sm text-ink">{runText(r(), now(), tookText)}</Text>
                <If when={r().summary}>
                  {(summary) => (
                    <View class="mt-0.5 gap-1">
                      <Text class="line-clamp-2 text-xs text-muted">{localizeIssueError(summary()).text}</Text>
                      <If when={localizeIssueError(summary()).settingsHref}>
                        {(href) => (
                          <TextLink href={href()} testid="run-error-settings">
                            {t("web.issue.error.goSettings")}
                          </TextLink>
                        )}
                      </If>
                    </View>
                  )}
                </If>
                <If when={r().subagents}>{(progress) => <SubagentProgress session={r().session} progress={progress()} now={now()} />}</If>
              </View>
            </View>
          )}
        </Each>
      </View>
    </If>
  );
}

/** An issue for the orchestrator: what it was asked, and its runs; the answers are in its channel. */
export function OrchestratorIssueDetail(props: { issue: Issue }) {
  const tag = computed(() => issueTag(props.issue));
  const now = useNow();
  const act = createAct();
  const moves = useIntents(issueMove);
  const move = computed(() => issueMoveOf(props.issue.id, moves.list()));
  const busy = computed(() => act.busy() || move()?.state === "moving");
  const open = computed(() => !isClosedIssueStatus(props.issue.status));
  const attachAct = createAct();
  const addAttachment = (file: Attachment) => {
    const current = (props.issue.attachments ?? []).map((a) => a.id);
    if (current.includes(file.id)) return;
    return attachAct.run(() => updateIssueAttachments(props.issue.id, [...current, file.id]));
  };
  const removeAttachment = (id: string) => {
    const next = (props.issue.attachments ?? []).filter((a) => a.id !== id).map((a) => a.id);
    return attachAct.run(() => updateIssueAttachments(props.issue.id, next));
  };
  // The orchestrator's answer is the user's to take as done or put away; one that did not end well can only be put away.
  const go = (a: IssueAction) => {
    const issue = props.issue;
    if (a.does === "move") void sendMove(moves, { id: issue.id, status: a.status });
    else void act.run(() => perform(issue, a));
  };

  const heading = (
    <View>
      <View class="mb-2 flex-row flex-wrap items-center gap-1.5">
        <View class="flex-row items-center gap-1 rounded-md bg-side px-1.5 py-0.5">
          <Icon name="agents" size={12} tone="muted" />
          <Text class="text-xs font-medium text-muted">{t("web.issue.orchestrator")}</Text>
        </View>
      </View>
      <Text role="header" class="text-2xl leading-snug font-semibold text-ink">
        {props.issue.title}
      </Text>
    </View>
  );

  const hasAboveRuns = () => true;
  const main = (
    <>
      <ActLines issue={props.issue.id} />
      <If when={props.issue.stage.state === "stuck"}>
        <Note tone="berry" class="mb-5">
          <Text class="text-sm text-ink">{t("web.issue.detail.orchestratorStuck")}</Text>
        </Note>
      </If>
      <View class="mb-4">
        <IssueBodyEditor testid="orchestrator-issue-body" issue={props.issue} editable={false} sectionTitle={t("web.issue.detail.job")} />
      </View>
      <IssueAttachments
        files={props.issue.attachments ?? []}
        editable={open()}
        busy={attachAct.busy()}
        first={false}
        onAdd={addAttachment}
        onRemove={removeAttachment}
      />
      <If when={props.issue.deliveryReceipt}>
        {(receipt) => (
          <View class="mt-4">
            <DeliveryReceiptCard receipt={receipt()} attachments={props.issue.attachments} />
          </View>
        )}
      </If>
      <View class={hasAboveRuns() || Boolean(props.issue.deliveryReceipt) ? "mt-7 border-t border-line pt-5" : ""}>
        <SheetLabel first>{t("web.issue.detail.runs")}</SheetLabel>
        <Runs issue={props.issue.id} version={`${props.issue.status}:${props.issue.closedAt}:${tagOpen(tag())}`} />
      </View>
    </>
  );

  // Putting the answer away is destructive: it sits in the top bar's more menu behind a confirm, not among the panel's acts.
  const panelActs = computed(() => props.issue.stage.acts.filter((a) => a.act !== "close"));
  useIssueDanger(() => {
    const close = props.issue.stage.acts.find((a) => a.act === "close");
    return close
      ? {
          label: t("web.issue.detail.discardIssue"),
          testid: "issue-discard",
          question: t("web.issue.detail.discardQuestion", { n: props.issue.number }),
          disabled: busy(),
          run: () => go(close),
        }
      : undefined;
  });
  const side = (
    <>
      <SheetLabel first>{t("web.issue.detail.properties")}</SheetLabel>
      <Property label={t("web.issue.detail.status")} icon={<StatusMark status={props.issue.status} size={13} />}>
        <ReadOnlyValue>{tagText(props.issue)}</ReadOnlyValue>
      </Property>
      <Property label={t("web.issue.detail.who")} icon={<Icon name="agents" size={13} tone="muted" />}>
        {t("web.issue.orchestrator")}
      </Property>
      <If when={props.issue.cron}>
        <Property align="start" label={t("web.issue.detail.from")} icon={<Icon name="clock" size={13} tone="muted" />}>
          {t("web.issue.detail.fromCron")}
        </Property>
      </If>
      <Property label={t("web.issue.detail.answer")} icon={<Icon name="chat" size={13} tone="muted" />}>
        {t("web.issue.detail.answered")}
      </Property>
      <SheetLabel divider>{t("web.issue.detail.time")}</SheetLabel>
      <Property label={t("web.issue.detail.opened")} icon={<Icon name="clock" size={13} tone="muted" />}>
        <Text class="text-sm text-ink tabular-nums">{shortMomentText(props.issue.createdAt, now())}</Text>
      </Property>
      <If when={props.issue.closedAt}>
        {(at) => (
          <Property label={t("web.issue.detail.closedAt")} icon={<Icon name="clock" size={13} tone="muted" />}>
            <Text class="text-sm text-ink tabular-nums">{shortMomentText(at(), now())}</Text>
          </Property>
        )}
      </If>
      <If when={panelActs().length > 0}>
        <View class="mt-4 flex-row flex-wrap items-center gap-2 border-t border-line pt-4">
          <Each of={panelActs()} key={(a) => a.act}>
            {(a) => (
              <Button tone={a().act === props.issue.stage.lead ? "primary" : "plain"} disabled={busy()} onPress={() => go(a())}>
                {t(`shared.act.${a().act}`)}
              </Button>
            )}
          </Each>
        </View>
      </If>
    </>
  );

  return (
    <View testID="issue-orchestrator" class="min-h-0 flex-1">
      <IssueSheet heading={heading} main={main} side={side} />
    </View>
  );
}

/** An answer issue's conclusion: the answer, what it rests on, what it is unsure of, what to do next. */
export function AnswerView(props: { answer: IssueAnswer }) {
  const list = (head: string, lines: readonly string[]) => (
    <If when={lines.length > 0}>
      <View class="mt-2.5 gap-1">
        <Text class="text-xs font-medium text-muted">{head}</Text>
        <Each of={lines} key="index">
          {(l) => (
            <View class="flex-row items-start gap-1.5">
              <Text class="pt-0.5 text-xs text-muted">·</Text>
              <View class="min-w-0 flex-1">
                <Markdown size="sm" text={l()} />
              </View>
            </View>
          )}
        </Each>
      </View>
    </If>
  );
  return (
    <View testID="issue-answer" class="min-w-0 gap-1">
      <Markdown size="base" text={props.answer.conclusion} />
      {list(t("web.issue.detail.evidence"), props.answer.evidence)}
      {list(t("web.issue.detail.unsure"), props.answer.unsure)}
      {list(t("web.issue.detail.next"), props.answer.next)}
    </View>
  );
}
