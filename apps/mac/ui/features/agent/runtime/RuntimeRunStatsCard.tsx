import { computed, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { SessionView } from "@vibevalley/protocol";

import { SettingsGroup } from "../../../design/domain/settings";
import { Icon } from "../../../design/Icon";
import { Quiet } from "../../../design/layout";
import { yuan, formatTokens } from "../../../infra/base/format";
import { Link as A } from "../../../infra/router";

interface RuntimeSessionSummary {
  sessionsCount: number;
  recentRunsCount: number;
  failedCount: number;
  totalErrors: number;
  retriedCount: number;
  totalRetries: number;
  failureRatePct: number;
  retryRatePct: number;
  totalTokens: number;
  totalCny: number;
  hasCost: boolean;
}

function summarizeRuntimeSessions(sessions: readonly SessionView[]): RuntimeSessionSummary {
  let recentRunsCount = 0;
  let failedCount = 0;
  let totalErrors = 0;
  let retriedCount = 0;
  let totalRetries = 0;
  let totalTokens = 0;
  let totalCny = 0;
  let hasCost = false;

  for (const s of sessions) {
    recentRunsCount += Math.max(s.runs, s.lastRun !== undefined ? 1 : 0);
    const failed = s.phase._tag === "failed" || s.lastRun?.outcome === "failed";
    if (failed) failedCount += 1;
    // The server settles telemetry against the phase (`settled_session_telemetry`): a failure or live retry is counted.
    totalErrors += s.telemetry?.runErrors ?? 0;

    const retries = s.telemetry?.llmRetries ?? 0;
    if (retries > 0) retriedCount += 1;
    totalRetries += retries;

    const telTokens = s.telemetry
      ? s.telemetry.inputTokens +
        s.telemetry.cacheReadTokens +
        (s.telemetry.cacheWriteTokens ?? 0) +
        s.telemetry.outputTokens +
        (s.telemetry.reasoningTokens ?? 0)
      : 0;
    totalTokens += Math.max(s.spent?.tokens ?? 0, s.lastRun?.spent?.tokens ?? 0, telTokens);

    const cny = s.spent?.cny ?? s.lastRun?.spent?.cny;
    if (cny !== undefined) {
      totalCny += cny;
      hasCost = true;
    }
  }

  const sessionsCount = sessions.length;
  return {
    sessionsCount,
    recentRunsCount,
    failedCount,
    totalErrors,
    retriedCount,
    totalRetries,
    failureRatePct: sessionsCount > 0 ? Math.round((failedCount / sessionsCount) * 100) : 0,
    retryRatePct: sessionsCount > 0 ? Math.round((retriedCount / sessionsCount) * 100) : 0,
    totalTokens,
    totalCny,
    hasCost,
  };
}

export function RuntimeRunStatsCard(props: { sessions: readonly SessionView[]; runtimeId?: string | undefined }) {
  const summary = computed(() => summarizeRuntimeSessions(props.sessions));
  return (
    <SettingsGroup
      title={t("web.runtime.stats.title")}
      testid="runtime-run-stats"
      note={summary().sessionsCount > 0 ? t("web.runtime.stats.sessions", { n: summary().sessionsCount }) : undefined}
      action={
        props.runtimeId ? (
          <A
            href={`/dashboard/runs?runtime=${encodeURIComponent(props.runtimeId)}`}
            testID="runtime-stats-open-runs"
            class="group flex-row items-center gap-1 rounded-md px-1.5 py-0.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
          >
            <Text class="text-xs font-medium text-muted group-hover:text-ink">{t("web.base.dashboard.pulse.openRuns")}</Text>
            <Icon name="next" size={12} tone="muted" />
          </A>
        ) : undefined
      }
    >
      <If
        when={summary().sessionsCount > 0}
        else={
          <View class="px-4 py-3.5">
            <Quiet>{t("web.runtime.stats.empty")}</Quiet>
          </View>
        }
      >
        <View class="grid grid-cols-2 gap-2.5 p-3">
          <View class="gap-0.5 rounded-lg border border-line bg-page px-3 py-2">
            <Text class="text-2xs font-medium text-muted">{t("web.runtime.stats.runs")}</Text>
            <Text testID="runtime-stats-runs" class="text-base font-semibold text-ink tabular-nums">
              {String(summary().recentRunsCount)}
            </Text>
          </View>
          <View class="gap-0.5 rounded-lg border border-line bg-page px-3 py-2">
            <Text class="text-2xs font-medium text-muted">{t("web.runtime.stats.failureRate")}</Text>
            <Text testID="runtime-stats-failure-rate" class={`text-base font-semibold tabular-nums ${summary().failedCount > 0 ? "text-berry" : "text-ink"}`}>
              {`${summary().failureRatePct}%`}
            </Text>
            <Text class="truncate text-2xs text-faint">
              {t("web.runtime.stats.failuresDetail", { failed: summary().failedCount, errors: summary().totalErrors })}
            </Text>
          </View>
          <View class="gap-0.5 rounded-lg border border-line bg-page px-3 py-2">
            <Text class="text-2xs font-medium text-muted">{t("web.runtime.stats.retryRate")}</Text>
            <Text testID="runtime-stats-retry-rate" class={`text-base font-semibold tabular-nums ${summary().retriedCount > 0 ? "text-warn-ink" : "text-ink"}`}>
              {`${summary().retryRatePct}%`}
            </Text>
            <Text class="truncate text-2xs text-faint">
              {t("web.runtime.stats.retriesDetail", { retried: summary().retriedCount, retries: summary().totalRetries })}
            </Text>
          </View>
          <View class="gap-0.5 rounded-lg border border-line bg-page px-3 py-2">
            <Text class="text-2xs font-medium text-muted">{t("web.runtime.stats.cumulativeSpend")}</Text>
            <View testID="runtime-stats-usage" class="flex-row flex-wrap items-baseline gap-1.5">
              <If when={summary().hasCost}>
                <Text class="text-base font-semibold text-ink tabular-nums">{yuan(summary().totalCny)}</Text>
              </If>
              <If when={summary().totalTokens > 0}>
                <Text class="text-xs text-muted tabular-nums">{`${formatTokens(summary().totalTokens)} tok`}</Text>
              </If>
              <If when={summary().totalTokens === 0 && !summary().hasCost}>
                <Text class="text-base font-semibold text-muted tabular-nums">—</Text>
              </If>
            </View>
          </View>
        </View>
      </If>
    </SettingsGroup>
  );
}
