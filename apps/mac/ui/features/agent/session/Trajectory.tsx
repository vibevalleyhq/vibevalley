import { effect, keymap, signal, Text, untracked, View, type JSX } from "nsh";

import { t } from "@vibevalley/i18n";
import type { SessionTrajectoryProjection, TrajectoryStepMeta } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { useCopy } from "../../../design/copy";
import { Dialog, hasOpenModal } from "../../../design/Dialog";
import { Field, SearchField, TextArea } from "../../../design/Field";
import { PaneLayer } from "../../../design/Layer";
import { layers } from "../../../design/layerStack";
import { toast } from "../../../design/toasts";
import { tone } from "../../../design/tone";
import { createAct } from "../../../infra/act";
import { useActive } from "../../../infra/base/activity";
import { ago } from "../../../infra/base/format";
import { nativeTrajectoryComponent, type VvTrajectoryProps } from "../../../infra/rich";
import { createEffect, createMemo } from "../../../infra/solid";
import { collapsedStepSummary, collapsedSummaryText, DEFAULT_RECENT_RUNS, EMPTY_TRAJECTORY, secondsText, spanTone, tagOf, tokensText } from "./runs";
import {
  haystack,
  isErrorStep,
  isToolStep,
  type MarkWrong,
  matchesStepFilter,
  type RowSpec,
  type RunGroup,
  type StepFilter,
  stepFilterLabel,
  stepFilters,
  stepTextOf,
  summaryText,
} from "./trajectory/model";
import { StepInspector } from "./trajectory/StepInspector";
import { copyTextOfStep, toVvTrajectorySteps } from "./trajectory/trajectoryAdapter";
import { WaterfallView } from "./trajectory/WaterfallView";
import { WorkLog } from "./WorkLog";

function NativeTrajectoryHost(props: {
  readonly component: (p: VvTrajectoryProps) => JSX.Element;
  readonly steps: VvTrajectoryProps["steps"];
  readonly totalDurationMs: number | null;
  readonly onSelectStep: NonNullable<VvTrajectoryProps["onSelectStep"]>;
  readonly onToggleExpand: NonNullable<VvTrajectoryProps["onToggleExpand"]>;
  readonly onToggleGroup: NonNullable<VvTrajectoryProps["onToggleGroup"]>;
  readonly onCopyDetail: NonNullable<VvTrajectoryProps["onCopyDetail"]>;
  readonly onMarkWrong: NonNullable<VvTrajectoryProps["onMarkWrong"]>;
}) {
  const Comp = untracked(() => props.component);
  return (
    <Comp
      testID="trajectory-native"
      steps={props.steps}
      totalDurationMs={props.totalDurationMs}
      rowHeight={28}
      showWaterfall={false}
      onSelectStep={props.onSelectStep}
      onToggleExpand={props.onToggleExpand}
      onToggleGroup={props.onToggleGroup}
      onCopyDetail={props.onCopyDetail}
      onMarkWrong={props.onMarkWrong}
      class="h-full min-h-60 w-full flex-1"
    />
  );
}

export function Trajectory(props: {
  trajectory?: SessionTrajectoryProjection | undefined;
  hasMore?: boolean;
  loadingMore?: boolean;
  onLoadOlder?: (() => void) | undefined;
  now: number;
  asked?: string | undefined;
  working?: boolean;
  sessionCwd?: string | undefined;
  errorJumpNonce?: number | undefined;
  onMarkWrong?: MarkWrong | undefined;
  head?: JSX.Element;
  /** Optional native `VvTrajectory` component override for stories/tests; defaults to `vibevalley/rich`. */
  trajectoryComponent?: ((trajectoryProps: VvTrajectoryProps) => JSX.Element) | undefined;
}) {
  const pageActive = useActive();
  const query = signal("");
  const stepFilter = signal<StepFilter>("all");
  const showTimeline = signal(true);
  const inspectorOpen = signal(false);
  const open = signal<ReadonlySet<number>>(new Set());
  /** Explicit user expand/collapse overrides per group key (`true` = collapsed, `false` = expanded). */
  const groupOverrides = signal<ReadonlyMap<string, boolean>>(new Map());
  const marked = signal<number>();
  const markWrongSeq = signal<number | undefined>(undefined);
  const markWrongWant = signal("");
  const markAct = createAct((msg) => toast(msg));
  const { copy } = useCopy({ toast: true });

  const activeProj = createMemo(() => props.trajectory ?? EMPTY_TRAJECTORY);
  const shown = createMemo(() => activeProj()?.shown ?? []);
  const totalCount = createMemo(() => shown().length);
  const toolCount = createMemo(() => shown().filter(isToolStep).length);
  const errorCount = createMemo(() => shown().filter(isErrorStep).length);
  const hasActiveFilter = createMemo(() => query().trim().length > 0 || stepFilter() !== "all");
  const clearFilters = () => {
    query.set("");
    stepFilter.set("all");
  };
  const bySeq = createMemo(() => new Map(shown().map((s) => [s.seq, s])));
  const metaBySeq = createMemo((): ReadonlyMap<number, TrajectoryStepMeta> => new Map((activeProj()?.stepMeta ?? []).map((m) => [m.seq, m])));
  const durations = createMemo(() => new Map((activeProj()?.stepDurations ?? []).map((d) => [d.seq, d.durationMs])));
  const summary = createMemo(() => summaryText(activeProj().summary));
  const nativeTrajectory = createMemo(() => props.trajectoryComponent ?? nativeTrajectoryComponent());

  // Build newest-first turn groups so the most recent turn lands immediately at the top.
  const groups = createMemo((): readonly RunGroup[] => {
    const firstAsked = shown().find((s) => s.type === "user/message" && s.under === undefined)?.seq;
    const filter = stepFilter();
    const q = query().trim().toLowerCase();
    const views = activeProj()?.runs ?? [];
    const durationMap = durations();
    const metaMap = metaBySeq();
    const nowMs = props.now;
    const out: RunGroup[] = [];
    let n = 0;
    views.forEach((view, idx) => {
      if (view.run !== undefined) n++;
      const allSteps = view.asked ? [view.asked, ...view.steps] : view.steps;
      const rows: RowSpec[] = [];
      for (const step of allSteps) {
        if (!matchesStepFilter(step, filter)) continue;
        const tag = tagOf(step, props.asked, step.seq === firstAsked);
        const meta = metaMap.get(step.seq);
        if (q) {
          const extra = [meta?.toolName, meta?.argSummary, meta?.resultSummary, meta?.collapsedSummary, `#${step.seq}`]
            .filter((v): v is string => v !== undefined && v.length > 0)
            .join(" ")
            .toLowerCase();
          if (!haystack(step, tag).includes(q) && !extra.includes(q)) continue;
        }
        rows.push({
          step,
          tag,
          when: "",
          durationMs: durationMap.get(step.seq),
          readableInput: meta?.readableInput,
          collapsedSummary: meta?.collapsedSummary,
          toolName: meta?.toolName,
          argSummary: meta?.argSummary,
          resultSummary: meta?.resultSummary,
          target: meta?.target,
          markable: !!props.onMarkWrong && step.type === "user/message" && step.under === undefined,
        });
      }
      if (rows.length === 0) return;
      const isLast = idx === views.length - 1;
      const isLive = props.working === true && isLast;
      const firstStep = allSteps.at(0);
      const toolsCount = allSteps.filter((s) => s.type === "tool/call").length;
      const runSummary = view.summary;
      const tokIn = runSummary.input + runSummary.cacheRead;
      const tokOut = runSummary.output;
      const askStep = view.asked ?? allSteps.find((s) => s.type === "user/message" && s.under === undefined);
      const askMeta = askStep !== undefined ? metaMap.get(askStep.seq)?.collapsedSummary : undefined;
      const askPreview =
        askStep !== undefined ? (askMeta !== undefined ? collapsedSummaryText(askMeta) : collapsedStepSummary(askStep, stepTextOf(askStep))).trim() : "";
      out.push({
        key: view.run ?? `earlier-${firstStep?.seq ?? idx}`,
        label: view.run !== undefined ? t("web.session.trajectory.run", { n }) : t("web.session.trajectory.earlier"),
        summary: askPreview.length > 0 ? askPreview : undefined,
        when: firstStep !== undefined ? ago(firstStep.time, nowMs) : "",
        took: secondsText(runSummary.modelMs + runSummary.toolMs),
        stepsCount: runSummary.steps,
        toolsCount,
        tokens: tokIn + tokOut > 0 ? `${tokensText(tokIn)}/${tokensText(tokOut)}` : undefined,
        live: isLive,
        hasError: allSteps.some(isErrorStep),
        rows,
      });
    });
    return out.toReversed();
  });

  const rowBySeq = createMemo(() => {
    const map = new Map<number, { readonly row: RowSpec; readonly groupLabel: string; readonly live: boolean }>();
    for (const g of groups()) {
      for (const r of g.rows) map.set(r.step.seq, { row: r, groupLabel: g.label, live: g.live });
    }
    return map;
  });

  // Default: latest turn (index 0 in newest-first order) expanded; earlier turns collapsed as 1-line summaries.
  const collapsedRuns = createMemo((): ReadonlySet<string> => {
    const overrides = groupOverrides();
    const collapsed = new Set<string>();
    groups().forEach((g, idx) => {
      const explicit = overrides.get(g.key);
      const isCollapsed = explicit ?? idx > 0;
      if (isCollapsed) collapsed.add(g.key);
    });
    return collapsed;
  });

  const visibleEntries = createMemo(() => {
    const closed = collapsedRuns();
    const filtered = hasActiveFilter();
    const out: { readonly row: RowSpec; readonly groupLabel: string }[] = [];
    for (const g of groups()) {
      if (!filtered && closed.has(g.key)) continue;
      for (const r of g.rows) out.push({ row: r, groupLabel: g.label });
    }
    return out;
  });

  const allExpanded = createMemo(() => {
    const gs = groups();
    if (gs.length === 0) return false;
    const closed = collapsedRuns();
    return gs.every((g) => hasActiveFilter() || !closed.has(g.key));
  });

  const toggleAll = () => {
    if (allExpanded()) {
      open.set(new Set());
      const next = new Map<string, boolean>();
      groups().forEach((g, idx) => next.set(g.key, idx > 0));
      groupOverrides.set(next);
      return;
    }
    const next = new Map<string, boolean>();
    for (const g of groups()) next.set(g.key, false);
    groupOverrides.set(next);
  };

  const setGroupCollapsed = (key: string, collapsed: boolean) => {
    const next = new Map(groupOverrides());
    next.set(key, collapsed);
    groupOverrides.set(next);
  };

  const selectStep = (seq: number) => {
    marked.set(seq);
    inspectorOpen.set(true);
  };

  const toggle = (seq: number) => {
    marked.set(seq);
    const o = open();
    open.set(o.has(seq) ? new Set([...o].filter((x) => x !== seq)) : new Set([...o, seq]));
  };

  const jumpToSeq = (seq: number, resetFilterIfHidden: boolean) => {
    let targetGroup = groups().find((g) => g.rows.some((r) => r.step.seq === seq));
    if (!targetGroup && resetFilterIfHidden) {
      clearFilters();
      targetGroup = groups().find((g) => g.rows.some((r) => r.step.seq === seq));
    }
    if (targetGroup) setGroupCollapsed(targetGroup.key, false);
    marked.set(seq);
    inspectorOpen.set(true);
  };

  const stepSelection = (delta: 1 | -1): boolean => {
    const entries = visibleEntries();
    if (entries.length === 0) return false;
    const cur = marked();
    const idx = cur !== undefined ? entries.findIndex((e) => e.row.step.seq === cur) : -1;
    const nextIdx = idx < 0 ? (delta > 0 ? 0 : entries.length - 1) : Math.max(0, Math.min(entries.length - 1, idx + delta));
    const next = entries[nextIdx];
    if (next === undefined) return false;
    marked.set(next.row.step.seq);
    inspectorOpen.set(true);
    return true;
  };

  const selectedInspectorEntry = createMemo(() => {
    if (!inspectorOpen()) return undefined;
    const seq = marked();
    if (seq === undefined) return undefined;
    const found = rowBySeq().get(seq);
    if (!found) return undefined;
    const entries = visibleEntries();
    const idx = entries.findIndex((e) => e.row.step.seq === seq);
    return {
      row: found.row,
      groupLabel: found.groupLabel,
      live: found.live,
      hasPrev: idx > 0,
      hasNext: idx >= 0 && idx + 1 < entries.length,
    };
  });

  // Visual order (newest turn first) so `e` / `Shift+E` steps down the visible list instead of bottom-to-top.
  const errorSeqs = createMemo(() => {
    const filteredErrs = groups().flatMap((g) => g.rows.filter((r) => isErrorStep(r.step)).map((r) => r.step.seq));
    if (filteredErrs.length > 0) return filteredErrs;
    return (activeProj()?.runs ?? [])
      .toReversed()
      .flatMap((v) => (v.asked ? [v.asked, ...v.steps] : v.steps))
      .filter(isErrorStep)
      .map((s) => s.seq);
  });

  const stepError = (delta: 1 | -1) => {
    const errs = errorSeqs();
    if (errs.length === 0) return false;
    const cur = marked();
    const idx = cur !== undefined ? errs.indexOf(cur) : -1;
    const nextIdx = idx < 0 ? (delta > 0 ? 0 : errs.length - 1) : (idx + delta + errs.length) % errs.length;
    const seq = errs[nextIdx];
    if (seq === undefined) return false;
    jumpToSeq(seq, true);
    return true;
  };

  const jumpToFirstError = () => {
    if (stepError(1)) return;
    if (props.hasMore === true && props.onLoadOlder !== undefined) {
      props.onLoadOlder();
    }
  };

  createEffect(
    () => props.errorJumpNonce,
    (nonce) => {
      if (nonce !== undefined && nonce > 0) jumpToFirstError();
    },
    { defer: true },
  );

  // Error jump (`e` / `Shift+E`) stays active on Trajectory without hijacking RunsPage's `j`/`k`/`up`/`down`.
  effect(() => {
    const hasBlockingLayer = layers.entries().some((l) => l.kind !== "pane");
    if (!pageActive() || hasOpenModal() || hasBlockingLayer) return;
    return keymap.bind(
      {
        e: () => {
          stepError(1);
        },
        "shift+e": () => {
          stepError(-1);
        },
      },
      { when: "notEditing" },
    );
  });

  // Step-scanning keys (`j`/`k`/`up`/`down`) bind ONLY while the StepInspector drawer is visible,
  // so closed or filter-hidden Inspector never swallows RunsPage navigation keys.
  effect(() => {
    const hasBlockingLayer = layers.entries().some((l) => l.kind !== "pane");
    if (!pageActive() || selectedInspectorEntry() === undefined || hasOpenModal() || hasBlockingLayer) return;
    return keymap.bind(
      {
        j: () => {
          stepSelection(1);
        },
        k: () => {
          stepSelection(-1);
        },
        down: () => {
          stepSelection(1);
        },
        up: () => {
          stepSelection(-1);
        },
      },
      { when: "notEditing" },
    );
  });

  const toggleRun = (key: string) => {
    const currentlyCollapsed = collapsedRuns().has(key);
    setGroupCollapsed(key, !currentlyCollapsed);
  };

  const copyStepDetail = (seq: number) => {
    const entry = rowBySeq().get(seq);
    if (!entry) return;
    copy(copyTextOfStep(entry.row));
  };

  const submitMarkWrong = () => {
    const seq = markWrongSeq();
    const want = markWrongWant().trim();
    if (seq === undefined || !want || !props.onMarkWrong || markAct.busy()) return;
    const handler = props.onMarkWrong;
    void markAct.run(async () => {
      await handler(seq, want);
      markWrongSeq.set(undefined);
      markWrongWant.set("");
      toast(t("web.session.trajectory.markWrongSaved"));
    });
  };

  const filterCountOf = (kind: StepFilter): number => {
    switch (kind) {
      case "all":
        return totalCount();
      case "tools":
        return toolCount();
      case "errors":
        return errorCount();
    }
  };

  return (
    <View testID="trajectory" class="min-h-0 flex-1">
      <PaneLayer active={selectedInspectorEntry() !== undefined} name="trajectory-inspector" onClose={() => inspectorOpen.set(false)} />
      <View class="flex-row flex-wrap items-center gap-2 pb-2">
        <If when={props.head}>
          <View class="min-w-0 shrink">{props.head}</View>
        </If>
        <View testID="trajectory-filters" class="flex-row items-center gap-0.5 rounded-md border border-line bg-side p-0.5">
          <Each of={stepFilters} key={(f) => f}>
            {(f) => {
              const active = () => stepFilter() === f();
              const count = () => filterCountOf(f());
              const hasErrors = () => f() === "errors" && count() > 0;
              const label = () => (count() > 0 ? `${stepFilterLabel(f())} ${count()}` : stepFilterLabel(f()));
              return (
                <View
                  role="button"
                  testID={`trajectory-filter-${f()}`}
                  accessibilityState={{ selected: active() }}
                  onPress={() => stepFilter.set(f())}
                  class={`h-6 flex-row items-center rounded-sm px-2 focus-visible:outline-2 focus-visible:outline-focus ${
                    active() ? "bg-page shadow-raise" : "hover:bg-hover"
                  }`}
                >
                  <Text
                    class={`text-xs tabular-nums ${active() ? (hasErrors() ? "font-medium text-berry" : "font-medium text-ink") : hasErrors() ? "text-berry" : "text-muted"}`}
                  >
                    {label()}
                  </Text>
                </View>
              );
            }}
          </Each>
        </View>
        <If when={errorCount() > 0}>
          <Button size="compact" tone="danger" icon="warn" testID="trajectory-jump-error" onPress={jumpToFirstError}>
            {t("web.session.trajectory.jumpError")}
          </Button>
        </If>
        <View class="flex-1" />
        <If when={(activeProj()?.waterfall.spans.length ?? 0) > 0}>
          <Button
            size="compact"
            tone={showTimeline() ? "primary" : undefined}
            icon="clock"
            testID="trajectory-toggle-timeline"
            onPress={() => showTimeline.set(!showTimeline())}
          >
            {t("web.session.trajectory.timeline")}
          </Button>
        </If>
        <If when={!hasActiveFilter() && groups().length > 1}>
          <Button size="compact" testID="trajectory-toggle-all" icon={allExpanded() ? "collapseAll" : "expandAll"} onPress={toggleAll}>
            {allExpanded() ? t("web.session.trajectory.collapseAll") : t("web.session.trajectory.expandAll")}
          </Button>
        </If>
        <SearchField
          testid="trajectory-search"
          clearTestid="trajectory-search-clear"
          clearLabel={t("web.session.hub.clear")}
          value={query()}
          onInput={(v) => query.set(v)}
          placeholder={t("web.session.trajectory.searchHint")}
          label={t("web.session.trajectory.search")}
          class="w-44"
        />
      </View>
      <If when={showTimeline()}>
        <View class="pb-2">
          <WaterfallView
            waterfall={activeProj()?.waterfall}
            selectedSeq={marked()}
            colorOf={(seq, spanLane) => {
              const s = bySeq().get(seq);
              if (spanLane === "asked") return tone("water");
              if (spanLane === "tool") {
                if (s !== undefined && isErrorStep(s)) return tone("berry");
                return tone("wheat");
              }
              if (s !== undefined && s.type === "run/error") return tone("berry");
              return s !== undefined ? tone(spanTone(s)) : tone("bark-400");
            }}
            summaryOf={(seq) => {
              const s = bySeq().get(seq);
              if (!s) return "";
              const meta = metaBySeq().get(seq);
              if (s.type === "tool/call") {
                const parts = [meta?.toolName ?? s.tool, meta?.argSummary, meta?.resultSummary ? `→ ${meta.resultSummary}` : undefined].filter(
                  (v): v is string => v !== undefined && v.length > 0,
                );
                if (parts.length > 0) return parts.join(" ");
              }
              const pre = meta?.collapsedSummary;
              if (pre !== undefined) return collapsedSummaryText(pre);
              return collapsedStepSummary(s, stepTextOf(s));
            }}
            onPick={(seq) => jumpToSeq(seq, true)}
          />
        </View>
      </If>
      <If
        when={groups().length > 0}
        else={
          <View class="min-h-0 flex-1">
            <View class="items-start gap-2 rounded-lg border border-line bg-elevated px-3.5 py-4">
              <Text testID="steps-empty" class="text-sm text-muted">
                {t("web.session.trajectory.noMatch")}
              </Text>
              <If when={hasActiveFilter()}>
                <Button size="compact" icon="refresh" testID="trajectory-clear-filters" onPress={clearFilters}>
                  {t("web.session.hub.clearFilter")}
                </Button>
              </If>
            </View>
          </View>
        }
      >
        <View class="min-h-0 flex-1 flex-row gap-2">
          <If
            when={nativeTrajectory()}
            else={
              <WorkLog
                steps={shown()}
                trajectory={activeProj()}
                now={props.now}
                {...(props.asked !== undefined ? { asked: props.asked } : {})}
                {...(props.working !== undefined ? { working: props.working } : {})}
                class="min-h-0 min-w-0 flex-1"
              />
            }
          >
            {(NativeTrajectory) => {
              const payload = createMemo(() =>
                toVvTrajectorySteps(groups(), {
                  openSeqs: open(),
                  collapsedGroups: collapsedRuns(),
                  selectedSeq: marked(),
                  hasActiveFilter: hasActiveFilter(),
                }),
              );
              return (
                <View class="min-h-0 min-w-0 flex-1">
                  <NativeTrajectoryHost
                    component={NativeTrajectory()}
                    steps={payload().steps}
                    totalDurationMs={payload().totalDurationMs}
                    onSelectStep={(ev) => selectStep(ev.seq)}
                    onToggleExpand={(ev) => toggle(ev.seq)}
                    onToggleGroup={(ev) => toggleRun(ev.groupId)}
                    onCopyDetail={(ev) => copyStepDetail(ev.seq)}
                    onMarkWrong={(ev) => {
                      markWrongSeq.set(ev.seq);
                      markWrongWant.set("");
                    }}
                  />
                </View>
              );
            }}
          </If>
          <If when={selectedInspectorEntry()}>
            {(entry) => (
              <StepInspector
                row={entry().row}
                groupLabel={entry().groupLabel}
                live={entry().live}
                sessionCwd={props.sessionCwd}
                hasPrev={entry().hasPrev}
                hasNext={entry().hasNext}
                onPrev={() => stepSelection(-1)}
                onNext={() => stepSelection(1)}
                onClose={() => inspectorOpen.set(false)}
                onMarkWrong={
                  props.onMarkWrong
                    ? (seq) => {
                        markWrongSeq.set(seq);
                        markWrongWant.set("");
                      }
                    : undefined
                }
              />
            )}
          </If>
        </View>
      </If>
      <View class="shrink-0 flex-row items-center justify-between gap-2 border-t border-line pt-2">
        <View class="min-w-0 flex-1 flex-row items-center gap-2">
          <Text testID="trajectory-summary" class="truncate text-xs text-muted tabular-nums">
            {summary()}
          </Text>
          <If when={props.hasMore === true}>
            <View class="shrink-0 rounded-sm bg-hover px-1.5 py-px">
              <Text class="text-2xs text-muted tabular-nums">{t("web.session.trajectory.recentHint", { n: activeProj().runs.length })}</Text>
            </View>
          </If>
        </View>
        <If when={props.hasMore === true && props.onLoadOlder !== undefined}>
          <Button size="compact" icon="clock" testID="trajectory-load-older" disabled={props.loadingMore === true} onPress={() => props.onLoadOlder?.()}>
            {props.loadingMore === true ? t("web.session.trajectory.loadingOlder") : t("web.session.trajectory.loadOlder", { n: DEFAULT_RECENT_RUNS })}
          </Button>
        </If>
      </View>
      <Dialog
        open={markWrongSeq() !== undefined}
        onClose={() => markWrongSeq.set(undefined)}
        title={t("web.session.trajectory.markWrongTitle")}
        testid="trajectory-mark-wrong-dialog"
      >
        <View class="gap-3">
          <Field label={t("web.session.trajectory.markWrong")}>
            <TextArea
              testID="trajectory-mark-wrong-input"
              value={markWrongWant()}
              onInput={(v) => markWrongWant.set(v)}
              placeholder={t("web.session.trajectory.markWrongHint")}
              rows={4}
            />
          </Field>
          <View class="flex-row justify-end gap-2">
            <Button size="compact" onPress={() => markWrongSeq.set(undefined)}>
              {t("web.base.verb.cancel")}
            </Button>
            <Button
              size="compact"
              tone="primary"
              testID="trajectory-mark-wrong-submit"
              disabled={markAct.busy() || markWrongWant().trim().length === 0}
              onPress={submitMarkWrong}
            >
              {t("web.base.verb.save")}
            </Button>
          </View>
        </View>
      </Dialog>
    </View>
  );
}
