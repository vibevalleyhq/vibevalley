import { computed, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import { isClosedIssueStatus, type Look } from "@vibevalley/protocol";

import { Button, ButtonLink } from "../../../../design/Button";
import { ConfirmButton } from "../../../../design/ConfirmButton";
import { useCopy } from "../../../../design/copy";
import { AgentFace, OrchestratorFace } from "../../../../design/domain/Face";
import { TextInput } from "../../../../design/Field";
import { Icon } from "../../../../design/Icon";
import { Quiet } from "../../../../design/layout";
import { MoreMenu, type MoreItem } from "../../../../design/MoreMenu";
import { Dot } from "../../../../design/Tag";
import { Bubble } from "../../../../design/Tip";
import { toast } from "../../../../design/toasts";
import { createAct } from "../../../../infra/act";
import { api, background } from "../../../../infra/api";
import { Keyed } from "../../../../infra/base/dom";
import { spentText, formatTokens } from "../../../../infra/base/format";
import { encodePrettyJson } from "../../../../infra/base/json";
import { useLink } from "../../../../infra/frame";
import { mutateEndpoint, ready, resourceTag, useQueryClient, useRuntimes } from "../../../../infra/query";
import { createEffect, createMemo } from "../../../../infra/solid";
import { createSessionTrajectory } from "../events";
import { DEFAULT_RECENT_RUNS } from "../runs";
import { isRecoverableRun, type RunEntry, runStatusOf, runTelemetryOf, supportsCodeMode, supportsManualCompaction } from "../runsView";
import { SubagentProgress } from "../SubagentProgress";
import { Trajectory } from "../Trajectory";
import { entryName, entryTiming, lastUserPromptOf, markWrongOf, type RunApprovals, statusMeta } from "./presentation";
import { CodeModeDialog, RerunDialog } from "./RunDialogs";
import { ContextSaturationMeter } from "./RunListRow";

export function RunDetail(props: {
  entry: RunEntry;
  look?: Look | undefined;
  now: number;
  showBack: boolean;
  onBack: () => void;
  onOpenSession: (id: string) => void;
  approvals?: RunApprovals;
}) {
  const client = useQueryClient();
  const link = useLink();
  const rerunOpen = signal(false);
  const codeModeOpen = signal(false);
  const errorJumpNonce = signal(0);
  const steerText = signal("");
  const resumeAct = createAct((msg) => toast(msg, "bad"));
  const compactAct = createAct((msg) => toast(msg, "bad"));
  const stopAct = createAct((msg) => toast(msg, "bad"));
  const steerAct = createAct((msg) => toast(msg, "bad"));
  const stopRun = () => {
    if (stopAct.busy()) return;
    return stopAct.run(async () => {
      await mutateEndpoint(client, "session.stop", { id: props.entry.id });
      await client.invalidateTags([resourceTag.sessions()]);
    });
  };
  const { state: proj, loadOlder } = createSessionTrajectory(
    () => props.entry.id,
    () => true,
  );
  const steps = () => proj().steps;
  createEffect(
    () => props.entry.id,
    () => {
      rerunOpen.set(false);
      codeModeOpen.set(false);
      steerText.set("");
      errorJumpNonce.set(0);
    },
    { defer: true },
  );
  const { copy } = useCopy({ toast: true });
  const copyRunId = () => copy(props.entry.id);
  const runStatus = computed(() => runStatusOf(props.entry));
  const status = computed(() => statusMeta(runStatus()));
  const pillStyle = () => {
    const bg = status().pillBg;
    return bg ? { backgroundColor: bg() } : undefined;
  };
  const profileId = () => (props.entry.kind === "orchestrator" ? props.entry.agent.id : (props.entry.session.profile ?? ""));
  const workerIssueId = () => (props.entry.kind === "worker" ? props.entry.issue?.id : undefined);
  const workerIssueNumber = () => (props.entry.kind === "worker" ? props.entry.issue?.number : undefined);
  const timing = () => entryTiming(props.entry, props.now);
  const repo = () => (props.entry.kind === "worker" ? props.entry.repo : undefined);
  const rollup = createMemo(() => runTelemetryOf(props.entry, proj().trajectory?.telemetry));
  const recoverable = createMemo(() => isRecoverableRun(props.entry));
  const runtimes = useRuntimes();
  const canCompact = createMemo(() => supportsManualCompaction(props.entry, ready(runtimes, [])));
  const canRunCode = createMemo(() => supportsCodeMode(props.entry, ready(runtimes, [])));
  const compactContext = () => {
    if (compactAct.busy()) return;
    void compactAct.run(async () => {
      const res = await mutateEndpoint(client, "session.compact", { id: props.entry.id });
      toast(res.compacted ? t("web.session.hub.compact.compacted") : (res.reason ?? t("web.session.hub.compact.skipped")));
    });
  };
  const copyTraceJson = () => {
    copy(encodePrettyJson({ id: props.entry.id, steps: steps(), telemetry: rollup() }));
  };
  const copyTraceMarkdown = () => {
    const lines = [`# ${entryName(props.entry)} (\`${props.entry.id}\`)`, ""];
    for (const s of steps()) {
      const toolTag = s.type === "tool/call" ? ` (${s.tool})` : "";
      const errTag = (s.type === "tool/call" && s.ok === false) || s.type === "run/error" ? " [ERROR]" : "";
      const head = `## #${s.seq} ${s.type}${toolTag}${errTag}`;
      lines.push(head, s.text.slice(0, 1_200), "");
    }
    copy(lines.join("\n"));
  };
  const sendSteer = () => {
    const text = steerText().trim();
    if (!text || steerAct.busy()) return;
    void steerAct.run(async () => {
      await mutateEndpoint(client, "session.send", { id: props.entry.id, text });
      steerText.set("");
    });
  };
  const moreItems = computed<MoreItem[]>(() => [
    ...(props.entry.kind === "worker"
      ? [{ key: "rerun-other", label: t("web.session.hub.recovery.rerunOther"), icon: "shuffle" as const, onSelect: () => rerunOpen.set(true) }]
      : []),
    ...(canCompact()
      ? [
          {
            key: "compact-context",
            label: t("web.session.hub.compact.button"),
            icon: "collapse" as const,
            onSelect: compactContext,
          },
        ]
      : []),
    ...(canRunCode()
      ? [{ key: "codemode-open", label: t("web.session.hub.codemode.button"), icon: "bolt" as const, onSelect: () => codeModeOpen.set(true) }]
      : []),
    { key: "copy-trace-md", label: `${t("web.base.rich.copy")} Markdown`, icon: "copy", onSelect: copyTraceMarkdown },
    { key: "copy-trace-json", label: `${t("web.base.rich.copy")} JSON`, icon: "copy", onSelect: copyTraceJson },
    { key: "copy-id", label: t("web.session.hub.copyId"), icon: "copy", onSelect: copyRunId },
  ]);
  const terminalCwd = () => {
    if (props.entry.kind !== "worker") return undefined;
    const s = props.entry.live ?? props.entry.session;
    return s.cwd;
  };
  const cacheHitPct = computed(() => {
    const denom = rollup().inputTokens + rollup().cacheReadTokens;
    return denom > 0 && rollup().cacheReadTokens > 0 ? Math.round((rollup().cacheReadTokens / denom) * 100) : undefined;
  });
  const hasTelemetryBar = createMemo(
    () =>
      rollup().spent !== undefined ||
      rollup().hasContext ||
      rollup().llmRetries > 0 ||
      rollup().runErrors > 0 ||
      recoverable() ||
      terminalCwd() !== undefined ||
      link() !== "open",
  );
  const tokenBreakdownText = () =>
    t("web.session.hub.telemetry.tokenBreakdown", {
      input: formatTokens(rollup().inputTokens),
      cached: formatTokens(rollup().cacheReadTokens),
      output: formatTokens(rollup().outputTokens),
    });

  const resumeSameConfig = () => {
    if (props.entry.kind !== "worker" || resumeAct.busy()) return;
    const worker = props.entry;
    const issueId = worker.issue?.id;
    const prompt = lastUserPromptOf(steps()) ?? t("web.session.hub.recovery.resumePrompt");
    void resumeAct.run(async () => {
      if (issueId !== undefined) {
        if (worker.issue?.stage.state === "stuck" || runStatus() === "failed" || runStatus() === "interrupted") {
          await api.issue.status.update({ id: issueId, status: "todo" });
        } else if (worker.issue && !isClosedIssueStatus(worker.issue.status)) {
          await api.issue.comment.create({ id: issueId, text: t("web.session.hub.recovery.resumePrompt") });
        } else {
          await api.issue.status.update({ id: issueId, status: "todo", text: t("web.session.hub.recovery.resumePrompt") });
        }
      } else {
        await mutateEndpoint(client, "session.send", { id: worker.id, text: prompt });
      }
      await client.invalidateTags([resourceTag.sessions()]);
      toast(t("web.session.hub.recovery.resumedToast"));
    });
  };

  const subLine = computed(() => {
    const parts: string[] = [];
    if (props.entry.kind === "orchestrator") {
      parts.push(t("web.session.hub.orchestratorRole"));
      if (props.entry.agent.duty) parts.push(props.entry.agent.duty);
    } else {
      if (repo()) parts.push(repo() ?? "");
      if (timing()) parts.push(timing());
    }
    return parts.join(" · ");
  });

  return (
    <View class="h-full min-h-0 flex-1 bg-page">
      <View desktop={{ windowDrag: true }} testID="run-detail-header" class="shrink-0 border-b border-line bg-page">
        <View class="min-h-11 flex-row items-center gap-2.5 px-4">
          <If when={props.showBack}>
            <View
              role="button"
              testID="runs-back"
              onPress={props.onBack}
              class="-ml-1 flex-row items-center gap-1 rounded-md px-1.5 py-0.5 focus-visible:outline-2 focus-visible:outline-focus hover:bg-hover"
            >
              <Icon name="back" size={12} tone="muted" />
              <Text class="text-xs font-medium text-muted">{t("web.session.hub.back")}</Text>
            </View>
          </If>
          <View class="shrink-0">
            <If
              when={props.entry.kind === "orchestrator"}
              else={
                <If when={props.entry.kind === "worker" ? props.entry : undefined}>
                  {(w) => <AgentFace agentId={w().session.profile ?? ""} name={w().session.name} runtime={w().session.runtime} look={props.look} size={24} />}
                </If>
              }
            >
              <OrchestratorFace size={24} agent={props.entry.id} />
            </If>
          </View>
          <View class="min-w-0 flex-1 flex-row items-center gap-2">
            <Text role="header" class="min-w-0 shrink truncate text-sm font-semibold text-ink">
              {entryName(props.entry)}
            </Text>
            <View class={`h-5 shrink-0 flex-row items-center gap-1 rounded-sm px-1.5 ${status().pillClass}`} style={pillStyle()}>
              <Dot tone={status().dot} size={6} ring={false} />
              <Text class={`whitespace-nowrap text-2xs font-medium ${status().textClass}`}>{status().label}</Text>
            </View>
            <If when={subLine()}>
              <Text tooltip={<Bubble text={subLine()} />} class="min-w-0 flex-1 truncate text-xs text-muted">
                {subLine()}
              </Text>
            </If>
          </View>
          <View class="shrink-0 flex-row items-center gap-1.5">
            <If when={runStatus() === "working"}>
              <ConfirmButton tone="danger" icon="stop" label={t("web.base.stop")} testid="run-stop" disabled={stopAct.busy()} onConfirm={stopRun} />
            </If>
            <If when={workerIssueId()}>
              {(issueId) => (
                <ButtonLink size="compact" href={`/issues/${encodeURIComponent(issueId())}`} icon="issues" testID="run-open-issue">
                  {workerIssueNumber() !== undefined ? `#${workerIssueNumber()} ${t("web.session.hub.openIssue")}` : t("web.session.hub.openIssue")}
                </ButtonLink>
              )}
            </If>
            <If when={profileId().length > 0}>
              <ButtonLink size="compact" href={`/agents/${encodeURIComponent(profileId())}`} icon="agents" testID="run-open-profile">
                {t("web.session.hub.openProfile")}
              </ButtonLink>
            </If>
            <MoreMenu label={t("web.session.hub.more")} testid="run-detail-more" items={moreItems()} />
          </View>
        </View>
        <If when={hasTelemetryBar()}>
          <View testID="run-detail-telemetry" class="flex-row flex-wrap items-center justify-between gap-2 border-t border-line bg-side px-4 py-1.5">
            <View class="flex-row flex-wrap items-center gap-2">
              <If when={rollup().spent}>
                {(s) => (
                  <View
                    testID="run-detail-spent"
                    tooltip={
                      <If when={rollup().inputTokens + rollup().cacheReadTokens + rollup().outputTokens > 0}>
                        <Bubble text={tokenBreakdownText()} />
                      </If>
                    }
                    class="h-5 flex-row items-center gap-1 rounded-sm border border-line bg-page px-1.5"
                  >
                    <Icon name="spend" size={11} tone="muted" />
                    <Text class="whitespace-nowrap text-2xs font-medium text-ink tabular-nums">{spentText(s())}</Text>
                  </View>
                )}
              </If>
              <If when={cacheHitPct()}>
                {(pct) => (
                  <View testID="run-detail-cache-hit" class="h-5 flex-row items-center rounded-sm border border-line bg-page px-1.5">
                    <Text class="whitespace-nowrap text-2xs font-medium text-muted tabular-nums">{t("web.session.trajectory.cacheHit", { pct: pct() })}</Text>
                  </View>
                )}
              </If>
              <If when={rollup().hasContext}>
                <View class="flex-row items-center gap-1.5">
                  <ContextSaturationMeter rollup={rollup()} testID="run-detail-context-meter" />
                  <If when={rollup().contextPct >= 80 && canCompact()}>
                    <Button size="compact" icon="collapse" testID="run-detail-compact-inline" disabled={compactAct.busy()} onPress={compactContext}>
                      {t("web.session.hub.compact.button")}
                    </Button>
                  </If>
                </View>
              </If>
              <If when={rollup().llmRetries > 0}>
                <View testID="run-detail-retry-badge" class="h-5 flex-row items-center gap-1 rounded-sm bg-warn-soft px-1.5">
                  <Icon name="retry" size={11} tone="warn-ink" />
                  <Text class="whitespace-nowrap text-2xs font-medium text-warn-ink tabular-nums">
                    {t("web.session.hub.telemetry.retries", { n: rollup().llmRetries })}
                  </Text>
                </View>
              </If>
              <If when={rollup().runErrors > 0}>
                <View
                  role="button"
                  testID="run-detail-error-badge"
                  accessibilityLabel={t("web.session.trajectory.jumpError")}
                  tooltip={<Bubble text={t("web.session.trajectory.jumpError")} />}
                  onPress={() => errorJumpNonce.set(errorJumpNonce() + 1)}
                  class="h-5 flex-row items-center gap-1 rounded-sm bg-bad-soft px-1.5 hover:opacity-90 focus-visible:outline-2 focus-visible:outline-focus"
                >
                  <Icon name="cross" size={11} tone="berry" />
                  <Text class="whitespace-nowrap text-2xs font-medium text-berry tabular-nums">
                    {t("web.session.hub.telemetry.errors", { n: rollup().runErrors })}
                  </Text>
                </View>
              </If>
              <If when={link() !== "open"}>
                <View testID="run-detail-link-status" class="h-5 flex-row items-center gap-1 rounded-sm bg-warn-soft px-1.5">
                  <Dot tone="wheat" size={6} ring={false} />
                  <Text class="whitespace-nowrap text-2xs font-medium text-warn-ink">{link()}</Text>
                </View>
              </If>
            </View>
            <View testID="run-detail-recovery" class="flex-row flex-wrap items-center gap-1.5">
              <If when={recoverable()}>
                <>
                  <Button size="compact" tone="primary" icon="retry" testID="run-resume-same" disabled={resumeAct.busy()} onPress={resumeSameConfig}>
                    {runStatus() === "failed" ? t("web.session.hub.recovery.retrySame") : t("web.session.hub.recovery.resumeSame")}
                  </Button>
                  <Button size="compact" icon="shuffle" testID="run-rerun-other" onPress={() => rerunOpen.set(true)}>
                    {t("web.session.hub.recovery.rerunOther")}
                  </Button>
                </>
              </If>
              <If when={terminalCwd() !== undefined || recoverable()}>
                <Button
                  size="compact"
                  icon="terminal"
                  testID="run-open-worktree-terminal"
                  disabled={terminalCwd() === undefined}
                  tooltip={
                    <If when={terminalCwd() === undefined}>
                      <Bubble text={t("web.session.hub.recovery.noWorktree")} />
                    </If>
                  }
                  onPress={() => {
                    const cwd = terminalCwd();
                    if (cwd !== undefined) background(api.host.openTerminal({ cwd, title: entryName(props.entry) }));
                  }}
                >
                  {t("web.session.hub.recovery.openWorktree")}
                </Button>
              </If>
            </View>
          </View>
        </If>
      </View>
      <CodeModeDialog open={codeModeOpen()} sessionId={props.entry.id} onClose={() => codeModeOpen.set(false)} />
      <If when={props.entry.kind === "worker" ? props.entry : undefined}>
        {(worker) => (
          <RerunDialog
            open={rerunOpen()}
            onClose={() => rerunOpen.set(false)}
            entry={worker()}
            lastPrompt={lastUserPromptOf(steps())}
            onRerunDone={(newId) => {
              if (newId !== undefined) props.onOpenSession(newId);
            }}
          />
        )}
      </If>
      <View class="min-h-0 flex-1 px-4 pt-2.5 pb-3">
        <View class="min-h-0 w-full max-w-6xl flex-1 gap-2.5">
          <If when={props.entry.kind === "orchestrator" ? props.approvals : undefined}>
            {(Approvals) => {
              const ViewApprovals = untracked(Approvals);
              return <ViewApprovals id={props.entry.id} />;
            }}
          </If>
          <View class="min-h-0 flex-1">
            <If when={props.entry.kind === "worker" ? (props.entry.live ?? props.entry.session).subagents : undefined}>
              {(progress) => <SubagentProgress session={props.entry.id} progress={progress()} now={props.now} />}
            </If>
            <If
              when={steps().length > 0}
              else={
                <View class="py-4">
                  <Quiet>{props.entry.kind === "orchestrator" ? t("web.orchestrator.orchestrator.quiet") : t("web.session.trajectory.quiet")}</Quiet>
                </View>
              }
            >
              <Keyed key={props.entry.id}>
                {() => (
                  <Trajectory
                    trajectory={proj().trajectory}
                    hasMore={proj().hasMore}
                    loadingMore={proj().loadingMore}
                    onLoadOlder={() => loadOlder(DEFAULT_RECENT_RUNS)}
                    now={props.now}
                    asked={props.entry.kind === "orchestrator" ? t("web.orchestrator.orchestrator.heard") : undefined}
                    working={props.entry.active}
                    sessionCwd={terminalCwd()}
                    errorJumpNonce={errorJumpNonce()}
                    onMarkWrong={props.entry.kind === "orchestrator" ? markWrongOf(props.entry.id) : undefined}
                  />
                )}
              </Keyed>
            </If>
          </View>
          <If when={runStatus() === "working"}>
            <View testID="run-quick-steer" class="shrink-0 flex-row items-center gap-2 border-t border-line pt-2">
              <TextInput
                testID="run-quick-steer-input"
                accessibilityLabel={t("web.session.hub.recovery.resumePrompt")}
                placeholder={t("web.session.hub.recovery.rerunNotePlaceholder")}
                value={steerText()}
                onInput={(v) => steerText.set(v)}
                onSubmit={sendSteer}
                class="min-w-0 flex-1"
              />
              <Button
                size="compact"
                tone="primary"
                icon="send"
                testID="run-quick-steer-send"
                disabled={!steerText().trim() || steerAct.busy()}
                onPress={sendSteer}
              >
                {t("web.channel.composer.send")}
              </Button>
            </View>
          </If>
        </View>
      </View>
    </View>
  );
}
