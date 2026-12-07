import { computed, effect, Scroll, signal, Text, untracked, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import type { ChatTelemetry, IssueStatus, SessionSwarmState, TodoChecklist } from "@vibevalley/protocol";

import { Icon } from "../../design/Icon";
import { PaneLayer } from "../../design/Layer";
import { motionClass } from "../../design/motion";
import { Dot } from "../../design/Tag";
import { Bubble } from "../../design/Tip";
import { mix } from "../../design/tone";
import { act } from "../../infra/bridge";
import { isVdpEnabled, useVdpNode } from "../../infra/vdpProbe";
import { ShellIconButton } from "../chrome";
import { DurationPill, LiveDurationPill, TodoChecklistRows, WorkingSpinner } from "./ChatPrimitives";
import type { HudEditedFileItem, HudIssueItem, HudSubagentItem, TaskHudSummary } from "./taskHudModel";

const MAX_VISIBLE_FILES = 5;

function HudVdpProbe(props: {
  readonly testId: string;
  readonly role: string;
  readonly getRef?: (() => ViewRef | undefined) | undefined;
  readonly onPress?: (() => void) | undefined;
}) {
  if (!isVdpEnabled()) return null;
  useVdpNode({
    testId: untracked(() => props.testId),
    role: props.role,
    ...(props.getRef !== undefined ? { getRef: props.getRef } : {}),
    ...(props.onPress !== undefined ? { onPress: props.onPress } : {}),
  });
  return null;
}

function issueStatusTone(status: IssueStatus): "water" | "leaf" | "wheat" | "berry" | "idle" {
  switch (status) {
    case "in_progress":
      return "water";
    case "done":
      return "leaf";
    case "in_review":
      return "wheat";
    case "canceled":
      return "berry";
    default:
      return "idle";
  }
}

function basenameOf(path: string): string {
  const clean = path.replace(/\/+$/u, "");
  const slash = clean.lastIndexOf("/");
  return slash >= 0 ? clean.slice(slash + 1) : clean;
}

function CompactDiffCounts(props: { readonly added: number; readonly removed: number }) {
  return (
    <If when={props.added > 0 || props.removed > 0}>
      <View class="shrink-0 flex-row items-center gap-1">
        <If when={props.added > 0}>
          <Text class="font-mono text-2xs font-medium text-ok-ink tabular-nums">{`+${props.added}`}</Text>
        </If>
        <If when={props.removed > 0}>
          <Text class="font-mono text-2xs font-medium text-berry tabular-nums">{`−${props.removed}`}</Text>
        </If>
      </View>
    </If>
  );
}

export interface FloatingTaskHudProps {
  readonly sessionId?: string | undefined;
  readonly layerActive?: boolean | undefined;
  readonly summary: TaskHudSummary;
  readonly todos: TodoChecklist | undefined;
  readonly subagents: readonly HudSubagentItem[];
  readonly swarm: SessionSwarmState | undefined;
  readonly issues: readonly HudIssueItem[];
  readonly editedFiles: readonly HudEditedFileItem[];
  readonly telemetry: ChatTelemetry;
  readonly working: boolean;
  readonly narrow: boolean;
  readonly onJumpToPending: () => void;
  readonly onFocusSubagent: (seq: number) => void;
  readonly onOpenSwarm: () => void;
  readonly onCompact?: (() => void) | undefined;
}

/**
 * Middle-right floating task radar HUD for `WorkspaceChatPane`.
 *
 * Renders nothing during casual chat; morphs between a sleek vertical micro-pill
 * and a compact elevated card showing bound/referenced issues, steps checklist,
 * subagents/swarm status, changed files, pending approvals, and context usage.
 */
export function FloatingTaskHud(props: FloatingTaskHudProps) {
  const userOpen = signal<boolean | undefined>(undefined);
  const pinned = signal(false);

  let lastSessionId = untracked(() => props.sessionId);
  effect(() => {
    const sid = props.sessionId;
    if (sid !== lastSessionId) {
      lastSessionId = sid;
      userOpen.set(undefined);
      pinned.set(false);
    }
  });

  const expanded = computed(() => {
    if (!props.summary.hasContent) return false;
    if (pinned()) return true;
    const manual = userOpen();
    if (manual !== undefined) return manual;
    if (props.narrow || props.summary.pendingCount > 0) return false;
    return props.summary.hasActiveWork;
  });

  const activeAgentCount = computed(() => props.summary.runningSubagents + props.summary.workingSwarmMembers);
  const totalAgentCount = computed(() => props.summary.totalSubagents + props.summary.totalSwarmMembers);
  const contextPct = computed(() => {
    const win = props.telemetry.contextWindow;
    if (win <= 0 || (!props.telemetry.hasData && props.telemetry.contextUsed <= 0)) return undefined;
    return Math.min(100, Math.round((props.telemetry.contextUsed / win) * 100));
  });
  const visibleFiles = computed(() => props.editedFiles.slice(0, MAX_VISIBLE_FILES));
  const hiddenFilesCount = computed(() => Math.max(0, props.editedFiles.length - MAX_VISIBLE_FILES));
  const primaryIssue = computed(() => props.issues[0]);

  const collapse = () => {
    pinned.set(false);
    userOpen.set(false);
  };
  const expand = () => {
    userOpen.set(true);
  };
  const togglePin = () => {
    const next = !pinned();
    pinned.set(next);
    if (next) userOpen.set(true);
  };

  let pillRef: ViewRef | undefined;
  let cardRef: ViewRef | undefined;

  return (
    <If when={props.summary.hasContent}>
      <PaneLayer active={props.layerActive !== false && expanded() && !pinned()} name="task-hud" onClose={collapse} />
      <View testID="chat-task-hud" style={{ pointerEvents: "box-none" }} class="absolute inset-y-0 right-3 z-20 justify-center">
        <If
          when={expanded()}
          else={
            <View
              ref={(r) => (pillRef = r)}
              role="button"
              testID="chat-task-hud-pill"
              accessibilityLabel={t("web.shell.chat.taskHudExpand")}
              tooltip={<Bubble text={t("web.shell.chat.taskHudExpand")} />}
              onPress={expand}
              class={`min-w-12 items-center gap-1.5 rounded-2xl border border-line bg-elevated px-2 py-2 shadow-float hover:border-line-strong hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus ${motionClass(
                "transition-transform duration-120 ease-out",
              )} active:scale-95`}
            >
              <HudVdpProbe testId="chat-task-hud-pill" role="button" getRef={() => pillRef} onPress={expand} />
              <If when={props.summary.pendingCount > 0}>
                <View testID="chat-task-hud-pill-pending" class="flex-row items-center gap-1 rounded-full bg-warn-soft px-1.5 py-0.5">
                  <Icon name="warn" size={11} tone="warn-ink" />
                  <Text class="text-2xs font-semibold text-warn-ink tabular-nums">{String(props.summary.pendingCount)}</Text>
                </View>
              </If>

              <If when={props.summary.todoTotal > 0}>
                <View class="items-center gap-1">
                  <View class="flex-row items-center gap-1">
                    <If
                      when={props.summary.todoActive}
                      else={
                        <If
                          when={props.summary.todoFailed}
                          else={
                            <Icon
                              name={props.summary.todoDone === props.summary.todoTotal ? "ticked" : "partly"}
                              size={11}
                              tone={props.summary.todoDone === props.summary.todoTotal ? "ok-ink" : "muted"}
                            />
                          }
                        >
                          <Icon name="cross" size={11} tone="berry" />
                        </If>
                      }
                    >
                      <WorkingSpinner size={10} />
                    </If>
                    <Text testID="chat-task-hud-pill-fraction" class="text-2xs font-semibold text-ink tabular-nums">
                      {`${props.summary.todoDone}/${props.summary.todoTotal}`}
                    </Text>
                  </View>
                  <View class="h-1 w-9 overflow-hidden rounded-full bg-selected">
                    <View class="h-full bg-accent" style={{ width: `${props.summary.todoPct}%` }} />
                  </View>
                </View>
              </If>

              <If when={totalAgentCount() > 0}>
                <View class="flex-row items-center gap-1">
                  <Dot tone={activeAgentCount() > 0 ? "leaf" : "idle"} size={6} ring={false} />
                  <Icon name="agents" size={11} tone={activeAgentCount() > 0 ? "ink" : "muted"} />
                  <Text class="text-2xs font-medium text-muted tabular-nums">
                    {activeAgentCount() > 0 ? `${activeAgentCount()}/${totalAgentCount()}` : String(totalAgentCount())}
                  </Text>
                </View>
              </If>

              <If when={primaryIssue()}>
                {(issue) => (
                  <View class="flex-row items-center gap-1 rounded-sm bg-side px-1.5 py-px">
                    <Dot tone={issueStatusTone(issue().status)} size={5} ring={false} />
                    <Text class="font-mono text-2xs font-medium text-ink">{`#${issue().number}`}</Text>
                  </View>
                )}
              </If>

              <If when={props.editedFiles.length > 0 && props.summary.todoTotal === 0 && totalAgentCount() === 0 && primaryIssue() === undefined}>
                <View class="flex-row items-center gap-1">
                  <Icon name="diff" size={11} tone="muted" />
                  <Text class="text-2xs font-medium text-muted tabular-nums">{String(props.editedFiles.length)}</Text>
                </View>
              </If>
            </View>
          }
        >
          <View
            ref={(r) => (cardRef = r)}
            testID="chat-task-hud-card"
            class="w-64 overflow-hidden rounded-xl border border-line bg-elevated shadow-float"
            style={{ maxHeight: "72%" }}
          >
            <HudVdpProbe testId="chat-task-hud-card" role="region" getRef={() => cardRef} />
            {/* Header */}
            <View class="h-9 shrink-0 flex-row items-center justify-between gap-1.5 border-b border-line bg-side/70 px-2.5">
              <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
                <If
                  when={props.summary.hasActiveWork && props.working}
                  else={
                    <If
                      when={props.summary.todoFailed}
                      else={
                        <Icon
                          name={props.summary.todoTotal > 0 && props.summary.todoDone === props.summary.todoTotal ? "ticked" : "partly"}
                          size={12}
                          tone={props.summary.todoTotal > 0 && props.summary.todoDone === props.summary.todoTotal ? "ok-ink" : "muted"}
                        />
                      }
                    >
                      <Icon name="cross" size={12} tone="berry" />
                    </If>
                  }
                >
                  <WorkingSpinner size={11} />
                </If>
                <Text class="truncate text-xs font-semibold text-ink">{t("web.shell.chat.todoTitle")}</Text>
              </View>
              <View class="shrink-0 flex-row items-center gap-0.5">
                <ShellIconButton
                  compact
                  testID="chat-task-hud-pin"
                  icon="pin"
                  size={11}
                  tone={pinned() ? "accent" : "muted"}
                  label={pinned() ? t("web.shell.chat.taskHudUnpin") : t("web.shell.chat.taskHudPin")}
                  onPress={togglePin}
                />
                <ShellIconButton
                  compact
                  testID="chat-task-hud-collapse"
                  icon="close"
                  size={10}
                  label={t("web.shell.chat.taskHudCollapse")}
                  onPress={collapse}
                />
              </View>
            </View>

            {/* Pending approvals / questions alert */}
            <If when={props.summary.pendingCount > 0}>
              <View
                role="button"
                testID="chat-task-hud-pending"
                onPress={props.onJumpToPending}
                class="shrink-0 flex-row items-center gap-1.5 border-b border-line bg-warn-soft px-2.5 py-1.5 hover:opacity-90 focus-visible:outline-2 focus-visible:outline-focus"
              >
                <Icon name="warn" size={12} tone="warn-ink" />
                <Text class="min-w-0 flex-1 truncate text-2xs font-medium text-warn-ink">
                  {t("web.shell.chat.taskHudPending", { n: props.summary.pendingCount })}
                </Text>
                <Icon name="moveDown" size={10} tone="warn-ink" />
              </View>
            </If>

            {/* Scrollable sections */}
            <Scroll class="min-h-0 max-h-96 shrink" contentClass="gap-2.5 p-2.5">
              {/* Related / Bound Issues */}
              <If when={props.issues.length > 0}>
                <View testID="chat-task-hud-issues" class="gap-1">
                  <View class="flex-row items-center justify-between px-0.5">
                    <Text class="text-2xs font-semibold text-muted">{t("web.shell.chat.taskHudIssues")}</Text>
                    <Text class="text-2xs text-faint tabular-nums">{String(props.issues.length)}</Text>
                  </View>
                  <Each of={props.issues} key={(i) => i.id}>
                    {(issue) => (
                      <View
                        role="button"
                        testID={`chat-task-hud-issue-${issue().number}`}
                        onPress={() => act({ type: "open_route", path: `/issues/${issue().id}` })}
                        class="gap-0.5 rounded-lg border border-line bg-page px-2 py-1.5 hover:border-line-strong hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                      >
                        <HudVdpProbe
                          testId={`chat-task-hud-issue-${issue().number}`}
                          role="button"
                          onPress={() => act({ type: "open_route", path: `/issues/${issue().id}` })}
                        />
                        <View class="flex-row items-center gap-1.5">
                          <Dot tone={issueStatusTone(issue().status)} size={6} ring={false} />
                          <Text class="shrink-0 font-mono text-2xs font-semibold text-ink">{`#${issue().number}`}</Text>
                          <Text class="min-w-0 flex-1 truncate text-xs text-ink">{issue().title}</Text>
                        </View>
                        <If when={issue().isBound || issue().openQuestions > 0 || issue().openFindings > 0 || issue().hasPr}>
                          <View class="flex-row flex-wrap items-center gap-1 pl-3">
                            <If when={issue().isBound}>
                              <View class="rounded-xs px-1 py-px" style={{ backgroundColor: mix("water", 0.14) }}>
                                <Text class="text-2xs font-medium text-water">{t("web.shell.chat.taskHudBoundIssue")}</Text>
                              </View>
                            </If>
                            <If when={issue().hasPr}>
                              <View class="rounded-xs bg-ok-soft px-1 py-px">
                                <Text class="font-mono text-2xs font-medium text-ok-ink">PR</Text>
                              </View>
                            </If>
                            <If when={issue().openQuestions > 0}>
                              <View class="flex-row items-center gap-0.5 rounded-xs bg-warn-soft px-1 py-px">
                                <Icon name="info" size={10} tone="warn-ink" />
                                <Text class="text-2xs font-medium text-warn-ink tabular-nums">{String(issue().openQuestions)}</Text>
                              </View>
                            </If>
                            <If when={issue().openFindings > 0}>
                              <View class="flex-row items-center gap-0.5 rounded-xs bg-bad-soft px-1 py-px">
                                <Icon name="warn" size={10} tone="berry" />
                                <Text class="text-2xs font-medium text-berry tabular-nums">{String(issue().openFindings)}</Text>
                              </View>
                            </If>
                          </View>
                        </If>
                      </View>
                    )}
                  </Each>
                </View>
              </If>

              {/* Execution Steps Checklist */}
              <If when={props.todos}>
                {(todo) => (
                  <View testID="chat-todo-panel" class="gap-1">
                    <View class="flex-row items-center gap-1.5 px-0.5">
                      <Text class="min-w-0 flex-1 text-2xs font-semibold text-muted">{t("web.shell.chat.todoTitle")}</Text>
                      <View class="h-1.5 w-12 shrink-0 overflow-hidden rounded-full bg-selected">
                        <View class="h-full bg-accent" style={{ width: `${props.summary.todoPct}%` }} />
                      </View>
                      <Text testID="chat-todo-fraction" class="shrink-0 text-2xs font-medium text-muted tabular-nums">
                        {`${todo().doneCount}/${todo().totalCount}`}
                      </Text>
                    </View>
                    <Scroll testID="chat-todo-list" class="max-h-40 rounded-lg border border-line bg-page" contentClass="gap-0.5 px-1 py-1">
                      <TodoChecklistRows steps={todo().steps} />
                    </Scroll>
                  </View>
                )}
              </If>

              {/* Subagents & Swarm */}
              <If when={props.subagents.length > 0 || (props.swarm?.members.length ?? 0) > 0}>
                <View testID="chat-task-hud-subagents" class="gap-1">
                  <View class="flex-row items-center justify-between px-0.5">
                    <Text class="text-2xs font-semibold text-muted">{t("web.shell.chat.taskHudSubagents")}</Text>
                    <Text class="text-2xs text-faint tabular-nums">{String(totalAgentCount())}</Text>
                  </View>
                  <If when={props.swarm && props.swarm.members.length > 0}>
                    <View
                      role="button"
                      testID="chat-task-hud-swarm"
                      onPress={props.onOpenSwarm}
                      class="flex-row items-center gap-1.5 rounded-lg border border-line bg-page px-2 py-1.5 hover:border-line-strong hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                    >
                      <Dot tone={props.summary.workingSwarmMembers > 0 ? "leaf" : "idle"} size={6} ring={false} />
                      <Icon name="agents" size={12} tone="muted" />
                      <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{props.swarm?.title || t("web.shell.chat.taskHudSwarm")}</Text>
                      <Text class="shrink-0 text-2xs text-muted tabular-nums">{`${props.summary.workingSwarmMembers}/${props.summary.totalSwarmMembers}`}</Text>
                    </View>
                  </If>
                  <Each of={props.subagents} key={(s) => s.seq}>
                    {(sub) => (
                      <View
                        role="button"
                        testID={`chat-task-hud-subagent-${sub().seq}`}
                        onPress={() => props.onFocusSubagent(sub().seq)}
                        class="gap-0.5 rounded-lg border border-line bg-page px-2 py-1.5 hover:border-line-strong hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                      >
                        <View class="flex-row items-center gap-1.5">
                          <If
                            when={sub().status === "running"}
                            else={<Icon name={sub().status === "failed" ? "cross" : "check"} size={11} tone={sub().status === "failed" ? "berry" : "ok-ink"} />}
                          >
                            <WorkingSpinner size={10} />
                          </If>
                          <Text class="min-w-0 flex-1 truncate text-xs text-ink">{sub().title}</Text>
                        </View>
                        <View class="flex-row items-center justify-between gap-1.5 pl-4">
                          <View class="min-w-0 flex-1 flex-row items-center gap-1">
                            <If when={sub().agent}>
                              {(ag) => (
                                <View class="rounded-xs bg-hover px-1 py-px">
                                  <Text class="truncate text-2xs text-muted">{ag()}</Text>
                                </View>
                              )}
                            </If>
                            <Text class="text-2xs text-faint tabular-nums">{t("web.shell.chat.activitySteps", { n: sub().stepCount })}</Text>
                          </View>
                          <If when={sub().status === "running"} else={<DurationPill durationMs={sub().durationMs} />}>
                            <LiveDurationPill startedAt={sub().startedAt} />
                          </If>
                        </View>
                      </View>
                    )}
                  </Each>
                </View>
              </If>

              {/* Changed Files */}
              <If when={props.editedFiles.length > 0}>
                <View testID="chat-task-hud-files" class="gap-1">
                  <View class="flex-row items-center justify-between px-0.5">
                    <Text class="text-2xs font-semibold text-muted">{t("web.shell.chat.taskHudFiles")}</Text>
                    <Text class="text-2xs text-faint tabular-nums">{String(props.editedFiles.length)}</Text>
                  </View>
                  <View class="rounded-lg border border-line bg-page p-1">
                    <Each of={visibleFiles()} key={(f) => f.path}>
                      {(file) => (
                        <View
                          role="button"
                          testID={`chat-task-hud-file-${basenameOf(file().path)}`}
                          tooltip={<Bubble text={file().path} />}
                          onPress={() => {
                            const f = file();
                            if (f.canDiff) {
                              act({ type: "open_diff_adjacent", path: f.path, staged: false });
                            } else {
                              act({ type: "open_file_adjacent", path: f.path, ...(f.line !== undefined ? { line: f.line } : {}) });
                            }
                          }}
                          class="min-h-6 flex-row items-center gap-1.5 rounded-sm px-1.5 py-0.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                        >
                          <Icon name={file().canDiff ? "diff" : "file"} size={11} tone="muted" />
                          <Text class="min-w-0 flex-1 truncate font-mono text-2xs text-ink">{basenameOf(file().path)}</Text>
                          <CompactDiffCounts added={file().added} removed={file().removed} />
                        </View>
                      )}
                    </Each>
                    <If when={hiddenFilesCount() > 0}>
                      <Text class="px-1.5 pt-0.5 text-2xs text-faint tabular-nums">{t("web.shell.chat.taskHudMoreFiles", { n: hiddenFilesCount() })}</Text>
                    </If>
                  </View>
                </View>
              </If>
            </Scroll>

            {/* Compact Context Footer */}
            <If when={contextPct() !== undefined}>
              <View class="shrink-0 flex-row items-center gap-2 border-t border-line bg-side/50 px-2.5 py-1.5">
                <View class="h-1 flex-1 overflow-hidden rounded-full bg-selected">
                  <View
                    class={`h-full ${(contextPct() ?? 0) >= 90 ? "bg-berry" : (contextPct() ?? 0) >= 75 ? "bg-wheat" : "bg-accent"}`}
                    style={{ width: `${contextPct() ?? 0}%` }}
                  />
                </View>
                <Text class="shrink-0 text-2xs text-muted tabular-nums">{t("web.shell.chat.telemetryContext", { pct: contextPct() ?? 0 })}</Text>
                <If when={(contextPct() ?? 0) >= 75 && props.onCompact !== undefined}>
                  <View
                    role="button"
                    testID="chat-task-hud-compact"
                    onPress={() => props.onCompact?.()}
                    class="rounded-sm bg-hover px-1.5 py-0.5 hover:bg-selected focus-visible:outline-2 focus-visible:outline-focus"
                  >
                    <Text class="text-2xs font-medium text-accent">{t("web.shell.chat.taskHudCompact")}</Text>
                  </View>
                </If>
              </View>
            </If>
          </View>
        </If>
      </View>
    </If>
  );
}
