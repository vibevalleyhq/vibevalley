import { cleanup, computed, effect, type JSX, keymap, Scroll, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  type ActorRef,
  type Attachment,
  isClosedIssueStatus,
  type IssueStatus,
  IssueStatusValues,
  type Priority,
  PriorityValues,
  type RuntimeInfo,
} from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Dialog } from "../../../design/Dialog";
import { AgentReadinessNote, AgentSelect } from "../../../design/domain/AgentSelect";
import { Select, TextArea } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { Banner, Kbd } from "../../../design/layout";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { verb } from "../../../design/verbs";
import { useManagedWorkAgents, useWorkAgentReadiness } from "../../../infra/agents";
import { newSendKey } from "../../../infra/api";
import { useSessionsSlice } from "../../../infra/frame";
import { ready, useRepos, useRuntimes } from "../../../infra/query";
import { useRouter } from "../../../infra/router";
import { prefsNow } from "../../../infra/state/prefs";
import { canSubmitDraft, type DraftSubmitEvent, type DraftSubmitState, draftSubmitTransition, initialDraftSubmit } from "../model/draftSubmit";
import { useIssues } from "../model/history";
import { createAttachmentUploader, IssueAttachmentStrip } from "./IssueAttachments";
import { DatePropertyEditor, OwnerPicker, ParentPicker, TagEditor } from "./IssueMetaControls";
import { PriorityMark, StatusMark } from "./Marks";
import { Pick } from "./Sheet";

const isRuntimeReady = (runtime: RuntimeInfo) => runtime.installation.status === "available" && runtime.settings.enabled;

/** The repo, helper, owner, optional execution machine, parent issue, starter template text, tags, attachment ids, schedule dates, or board lane for a new issue. */
export interface NewIssueAt {
  readonly repo?: string;
  readonly agent?: string;
  readonly owner?: ActorRef | undefined;
  readonly machineId?: string;
  readonly parent?: string;
  readonly text?: string;
  readonly attachments?: readonly string[];
  readonly attachmentFiles?: readonly Attachment[];
  readonly tags?: readonly string[];
  readonly priority?: Priority;
  readonly startAt?: number;
  readonly dueAt?: number;
  readonly originChannelId?: string;
  /** The board lane it was started from; the issue is moved there right after it is made. */
  readonly status?: IssueStatus;
}

export function NewIssue(props: { at: NewIssueAt; onKeep: (words: string, where: NewIssueAt, requestKey: string) => Promise<boolean>; onClose: () => void }) {
  const router = useRouter();
  const last = prefsNow();
  const initAt = untracked(() => props.at);
  const flow = signal<DraftSubmitState>(
    initialDraftSubmit({
      text: initAt.text ?? "",
      repo: initAt.repo ?? last.repo,
      agent: initAt.agent ?? (last.pick === "auto" ? "" : last.pick),
      attachments: [...(initAt.attachmentFiles ?? [])],
    }),
  );
  const machineId = signal(initAt.machineId ?? "");
  const owner = signal<ActorRef | undefined>(initAt.owner ?? { kind: "user", id: "self" });
  const parent = signal(initAt.parent ?? "");
  const tags = signal<string[]>([...(initAt.tags ?? [])]);
  const priority = signal<Priority>(initAt.priority ?? "medium");
  // A lane's "+" presets its status; the dialog shows it and lets it change before the issue is made.
  const status = signal<IssueStatus>(initAt.status ?? "backlog");
  const statusOptions = IssueStatusValues.filter((s) => !isClosedIssueStatus(s)).map((v) => ({ value: v, label: t(`shared.status.${v}`) }));
  const priorityOptions = PriorityValues.map((v) => ({ value: v, label: t(`shared.priority.${v}`) }));
  const startAt = signal<number | undefined>(initAt.startAt);
  const dueAt = signal<number | undefined>(initAt.dueAt);
  const hasSchedule = computed(() => startAt() !== undefined || dueAt() !== undefined);
  const allIssues = useIssues();
  const dispatch = (event: DraftSubmitEvent): DraftSubmitState => {
    const next = draftSubmitTransition(untracked(flow), event, newSendKey);
    flow.set(next);
    return next;
  };
  const uploader = createAttachmentUploader((file) => {
    dispatch({ kind: "addAttachment", file });
  });
  const draft = () => flow().draft;
  const agents = useManagedWorkAgents(true);
  const agentReadiness = useWorkAgentReadiness(true);
  const repoList = useRepos();
  const runtimeList = useRuntimes();
  const repos = computed(() => ready(repoList, []).map((p) => p.name));
  const sessions = useSessionsSlice();
  const machines = computed(() => sessions()?.machines ?? []);
  const hasMultipleMachines = computed(() => machines().length > 1 || machines().some((m) => !m.here));
  const noRepos = computed(() => repoList.status() === "success" && repos().length === 0);
  const noReadyRuntimes = computed(() => runtimeList.status() === "success" && ready(runtimeList, []).filter(isRuntimeReady).length === 0);
  const canSubmit = computed(() => canSubmitDraft(flow()));
  const repoOptions = computed(() => [...new Set([...repos(), ...(draft().repo ? [draft().repo] : [])])].map((p) => ({ value: p, label: p })));
  const machineOptions = computed(() => machines().map((m) => ({ value: m.id, label: m.name })));
  const goTo = (path: string) => {
    props.onClose();
    router.navigate(path);
  };
  const textFocused = signal(true);
  let mounted = true;
  cleanup(() => {
    mounted = false;
  });
  const keep = async () => {
    if (!canSubmitDraft(untracked(flow))) return;
    const started = dispatch({ kind: "submit" });
    if (started.kind !== "submitting") return;
    const { submitted, requestKey } = started;
    const pickedMachine = untracked(machineId);
    const pickedOwner = untracked(owner);
    const pickedParent = untracked(parent);
    const pickedTags = untracked(tags);
    const pickedPriority = untracked(priority);
    const pickedStartAt = untracked(startAt);
    const pickedDueAt = untracked(dueAt);
    let kept = false;
    try {
      kept = await props.onKeep(
        submitted.words,
        {
          ...(submitted.repo ? { repo: submitted.repo } : {}),
          ...(submitted.agent ? { agent: submitted.agent } : {}),
          ...(pickedOwner ? { owner: pickedOwner } : {}),
          ...(pickedMachine ? { machineId: pickedMachine } : {}),
          ...(pickedParent ? { parent: pickedParent } : {}),
          ...(submitted.attachments.length > 0 ? { attachments: submitted.attachments.map((file) => file.id) } : {}),
          ...(pickedTags.length > 0 ? { tags: pickedTags } : {}),
          ...(pickedPriority !== "medium" ? { priority: pickedPriority } : {}),
          ...(pickedStartAt !== undefined ? { startAt: pickedStartAt } : {}),
          ...(pickedDueAt !== undefined ? { dueAt: pickedDueAt } : {}),
          ...(initAt.originChannelId ? { originChannelId: initAt.originChannelId } : {}),
          ...(untracked(status) !== "backlog" ? { status: untracked(status) } : {}),
        },
        requestKey,
      );
    } catch (error) {
      if (mounted) dispatch({ kind: "rejected" });
      throw error;
    }
    if (!mounted) return;
    const settled = dispatch({ kind: kept ? "accepted" : "rejected" });
    switch (settled.kind) {
      case "committed":
        props.onClose();
        break;
      case "retainedDirty":
        toast(t("web.issue.new.editsKept"));
        break;
      case "editing":
      case "submitting":
      case "rejected":
        break;
    }
  };
  keymap.bind("mod+enter", () => void keep(), { when: "always" });
  // Escape and backdrop clicks are easy to hit by accident; a non-empty draft needs a second press within 2s.
  let discardArmedAt = 0;
  const softClose = () => {
    const cur = untracked(draft);
    const hasDraft =
      cur.text.trim() !== "" ||
      cur.attachments.length > 0 ||
      untracked(tags).length > (initAt.tags?.length ?? 0) ||
      untracked(parent) !== (initAt.parent ?? "") ||
      untracked(priority) !== (initAt.priority ?? "medium") ||
      untracked(startAt) !== initAt.startAt ||
      untracked(dueAt) !== initAt.dueAt;
    const sinceArmed = Date.now() - discardArmedAt;
    // One Escape can reach both the keymap and the Dialog's own cancel handler.
    if (hasDraft && sinceArmed < 150) return;
    if (!hasDraft || sinceArmed < 2000) {
      props.onClose();
      return;
    }
    discardArmedAt = Date.now();
    toast(t("web.issue.new.discardAgain"));
  };
  effect(() => {
    if (textFocused()) return keymap.bind("escape", softClose, { when: "always" });
  });
  return (
    <Dialog open onClose={softClose} title={t("web.issue.new.title")} size="md" height="auto" scroll={false} testid="issue-new-dialog">
      <View class="min-h-0 shrink">
        <Scroll class="min-h-0 shrink" contentClass="gap-3 px-5 py-4">
          <TextArea
            testID="issue-new-text"
            accessibilityLabel={t("web.issue.new.words")}
            placeholder={t("web.issue.new.placeholder")}
            rows={4}
            value={draft().text}
            autoFocus
            onInput={(text) => dispatch({ kind: "setText", text })}
            onFocus={() => textFocused.set(true)}
            onBlur={() => textFocused.set(false)}
          />
          <IssueAttachmentStrip
            files={draft().attachments}
            uploading={uploader.uploading()}
            onRemove={(id) => dispatch({ kind: "removeAttachment", id })}
            testid="issue-new-attachments"
          />
          <View class="flex-row flex-wrap items-center gap-1">
            <FieldPill label={t("web.issue.detail.status")} icon={<StatusMark status={status()} size={13} />}>
              <Pick
                label={t("web.issue.detail.status")}
                testid="issue-new-status"
                value={status()}
                options={statusOptions}
                optionMark={(s) => <StatusMark status={s} size={13} />}
                onChange={(s) => status.set(s)}
              />
            </FieldPill>
            <FieldPill label={t("web.issue.detail.priority")} icon={<PriorityMark priority={priority()} size={13} />}>
              <Pick
                label={t("web.issue.detail.priority")}
                testid="issue-new-priority"
                value={priority()}
                options={priorityOptions}
                optionMark={(p) => <PriorityMark priority={p} size={13} />}
                onChange={(p) => priority.set(p)}
              />
            </FieldPill>
            <If when={!noRepos()}>
              <FieldPill label={t("web.issue.task.repo")} icon={<Icon name="folder" size={13} tone="muted" />}>
                <Select
                  quiet
                  size="control"
                  searchable
                  searchPlaceholder={t("web.shell.palette.mode.search")}
                  emptyText={t("web.base.table.empty")}
                  label={t("web.issue.task.repo")}
                  testid="issue-new-repo"
                  value={draft().repo}
                  placeholder={t("web.issue.todo.whichRepo")}
                  onChange={(repo) => dispatch({ kind: "setRepo", repo })}
                  options={repoOptions()}
                />
              </FieldPill>
            </If>
            <If when={!noReadyRuntimes()}>
              <FieldPill label={t("web.issue.detail.helper")} icon={<Icon name="agents" size={13} tone="muted" />}>
                <AgentSelect
                  quiet
                  size="control"
                  label={t("web.issue.detail.helper")}
                  testid="issue-new-helper"
                  value={draft().agent}
                  agents={agents()}
                  readiness={agentReadiness}
                  placeholder={t("web.issue.todo.pickForMe")}
                  onChange={(agent) => dispatch({ kind: "setAgent", agent })}
                />
              </FieldPill>
            </If>
            <FieldPill label={t("web.issue.owner.label")}>
              <OwnerPicker
                owner={owner()}
                allIssues={allIssues()}
                testid="issue-new-owner"
                showLeadingMark
                clearable={false}
                class="min-w-32 shrink-0"
                onChange={(next) => owner.set(next)}
              />
            </FieldPill>
            <If when={hasMultipleMachines()}>
              <FieldPill label={t("web.issue.new.machine")} icon={<Icon name="devices" size={13} tone="muted" />}>
                <Select
                  quiet
                  size="control"
                  label={t("web.issue.new.machine")}
                  testid="issue-new-machine"
                  value={machineId()}
                  placeholder={t("web.issue.new.machineAuto")}
                  onChange={(id) => machineId.set(id)}
                  options={machineOptions()}
                />
              </FieldPill>
            </If>
          </View>
          <If when={!noReadyRuntimes() && draft().agent !== ""}>
            <AgentReadinessNote agentId={draft().agent} readiness={agentReadiness} testid="issue-new-helper-status" onNavigate={goTo} />
          </If>
          <View class="flex-row flex-wrap items-center gap-1">
            <If when={allIssues().length > 0}>
              <FieldPill label={t("web.issue.family.parent")} icon={<Icon name="indent" size={13} tone="muted" />} class="w-56">
                <View class="min-w-0 flex-1">
                  <ParentPicker issueId="" parentId={parent()} allIssues={allIssues()} testid="issue-new-parent" onChange={(next) => parent.set(next)} />
                </View>
              </FieldPill>
            </If>
            <View testID={hasSchedule() ? "issue-new-dates" : undefined} class="flex-row flex-wrap items-center gap-1">
              <FieldPill label={t("web.issue.dates.startAt")} class="w-40">
                <View class="min-w-0 flex-1">
                  <DatePropertyEditor
                    label={t("web.issue.dates.startAt")}
                    placeholder={t("web.issue.dates.startAt")}
                    value={startAt()}
                    testid="issue-new-start-at"
                    showIcon
                    maxMs={dueAt()}
                    onCommit={(ms) => startAt.set(ms > 0 ? ms : undefined)}
                  />
                </View>
              </FieldPill>
              <FieldPill label={t("web.issue.dates.dueAt")} class="w-40">
                <View class="min-w-0 flex-1">
                  <DatePropertyEditor
                    label={t("web.issue.dates.dueAt")}
                    placeholder={t("web.issue.dates.dueAt")}
                    value={dueAt()}
                    testid="issue-new-due-at"
                    showIcon
                    minMs={startAt()}
                    onCommit={(ms) => dueAt.set(ms > 0 ? ms : undefined)}
                  />
                </View>
              </FieldPill>
            </View>
          </View>
          <View class="gap-1">
            <Text class="text-xs font-medium text-muted">{t("web.issue.tags.label")}</Text>
            <TagEditor compact tags={tags()} onChange={(next) => tags.set(next)} testid="issue-new-tags" />
          </View>
          <If when={noRepos() || noReadyRuntimes()}>
            <View class="gap-2">
              <If when={noRepos()}>
                <Banner tone="warn" size="sm" icon="repos">
                  <View testID="issue-new-missing-repo" class="flex-row items-center justify-between gap-2">
                    <Text class="min-w-0 flex-1 text-xs leading-snug text-warn-ink">{t("web.issue.new.missingRepo")}</Text>
                    <Button size="compact" icon="repos" testID="issue-new-go-repos" onPress={() => goTo("/repos")}>
                      {t("web.issue.new.goRepos")}
                    </Button>
                  </View>
                </Banner>
              </If>
              <If when={noReadyRuntimes()}>
                <Banner tone="warn" size="sm" icon="runtimes">
                  <View testID="issue-new-missing-runtime" class="flex-row items-center justify-between gap-2">
                    <Text class="min-w-0 flex-1 text-xs leading-snug text-warn-ink">{t("web.issue.new.missingRuntime")}</Text>
                    <Button size="compact" icon="runtimes" testID="issue-new-go-runtimes" onPress={() => goTo("/runtimes")}>
                      {t("web.issue.new.goRuntimes")}
                    </Button>
                  </View>
                </Banner>
              </If>
            </View>
          </If>
        </Scroll>
        <View class="shrink-0 flex-row items-center justify-end gap-2 border-t border-line px-5 py-3">
          <View class="mr-auto">
            <IconButton icon="attach" size={14} label={t("web.issue.attachments.attachFile")} onClick={() => void uploader.pick()} testid="issue-new-attach" />
          </View>
          <Button tone="quiet" testID="issue-new-dialog-never" onPress={softClose}>
            {verb("cancel")}
          </Button>
          <Kbd>⌘↵</Kbd>
          <Button tone="primary" testID="issue-new-keep" disabled={!canSubmit()} onPress={() => void keep()}>
            {verb("create")}
          </Button>
        </View>
      </View>
    </Dialog>
  );
}

function FieldPill(props: { label: string; icon?: JSX.Element; class?: string; children: JSX.Element }) {
  return (
    <View tooltip={<Bubble text={props.label} />} class={`min-w-0 flex-row items-center ${props.class ?? ""}`}>
      <If when={props.icon}>
        <View class="w-5 shrink-0 items-center justify-center">{props.icon}</View>
      </If>
      {props.children}
    </View>
  );
}
