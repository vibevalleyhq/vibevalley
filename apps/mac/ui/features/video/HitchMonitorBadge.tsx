import { computed, effect, Scroll, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import { Popover } from "../../design/Popover";
import { useInterval } from "../../infra/base/timer";
import { dollyClient, type DollyPerfSnapshot, type PerfHitchOffender } from "./dollyClient";

export interface HitchMonitorBadgeProps {
  readonly active: boolean;
}

function formatMs(ms: number | undefined): string {
  if (ms === undefined || !Number.isFinite(ms)) return "0ms";
  return ms >= 100 ? `${Math.round(ms)}ms` : `${ms.toFixed(1)}ms`;
}

function offenderKindLabel(kind: string): string {
  switch (kind) {
    case "input_to_paint":
      return t("web.video.perf.kindInput");
    case "main_thread_heartbeat":
      return t("web.video.perf.kindHeartbeat");
    case "sync_host_op":
      return t("web.video.perf.kindHostOp");
    default:
      return kind;
  }
}

export function HitchMonitorBadge(props: HitchMonitorBadgeProps) {
  const open = signal(false);
  const snapshot = signal<DollyPerfSnapshot | null>(null);
  const refreshing = signal(false);

  const refresh = async () => {
    if (untracked(refreshing)) return;
    refreshing.set(true);
    try {
      const res = await dollyClient.perfSnapshot();
      if (res) snapshot.set(res);
    } finally {
      refreshing.set(false);
    }
  };

  effect(() => {
    if (!props.active) return;
    void refresh();
  });
  useInterval(
    () => {
      void refresh();
    },
    2_500,
    () => props.active && open(),
  );

  const resp = computed(() => snapshot()?.responsiveness ?? null);
  const status = computed(() => resp()?.status ?? "healthy");
  const hitches = computed(() => resp()?.hitchCount50ms ?? 0);
  const freezes = computed(() => resp()?.severeFreezeCount200ms ?? 0);
  const offenders = computed<readonly PerfHitchOffender[]>(() => (resp()?.recentOffenders ?? []).toReversed());

  const badgeClass = computed(() => {
    switch (status()) {
      case "stalled":
        return "border-berry bg-bad-soft text-berry";
      case "degraded":
        return "border-wheat bg-warn-soft text-wheat";
      default:
        return "border-line bg-side text-muted";
    }
  });

  const badgeLabel = computed(() => {
    if (status() === "stalled") {
      return t("web.video.perf.stalledBadge", { n: freezes() });
    }
    if (status() === "degraded") {
      return t("web.video.perf.degradedBadge", { n: hitches() });
    }
    const p95 = resp()?.inputToPaint.p95Ms;
    if (p95 !== undefined && p95 > 0) {
      return `${t("web.video.perf.healthyBadge")} · ${formatMs(p95)}`;
    }
    return t("web.video.perf.healthyBadge");
  });

  return (
    <Popover
      layer="video-hitch-monitor"
      triggerTestId="video-perf-badge"
      open={open()}
      onOpenChange={({ open: next }) => {
        open.set(next);
        if (next) void refresh();
      }}
      placement="bottom"
      align="end"
      trigger={
        <View
          testID="video-perf-badge"
          role="button"
          class={`h-7 cursor-pointer flex-row items-center gap-1.5 rounded-md border px-2 hover:bg-hover ${badgeClass()}`}
        >
          <Icon
            name={status() === "healthy" ? "bolt" : "warn"}
            size={12}
            tone={status() === "stalled" ? "berry" : status() === "degraded" ? "wheat" : "accent"}
          />
          <Text class="font-mono text-2xs font-medium tabular-nums">{badgeLabel()}</Text>
        </View>
      }
    >
      <View testID="video-perf-popover" class="w-96 gap-3 p-3">
        <View class="flex-row items-center justify-between gap-2">
          <View class="min-w-0 flex-1">
            <Text class="text-xs font-semibold text-ink">{t("web.video.perf.title")}</Text>
            <Text class="text-2xs text-faint">{t("web.video.perf.subtitle")}</Text>
          </View>
          <Button size="compact" tone="quiet" icon="refresh" testID="video-perf-refresh-btn" disabled={refreshing()} onPress={() => void refresh()}>
            {t("web.video.perf.refresh")}
          </Button>
        </View>

        <View class="flex-row gap-2">
          <View class="flex-1 rounded-md border border-line bg-side px-2.5 py-2">
            <Text class="text-2xs text-faint">{t("web.video.perf.inputLatency")}</Text>
            <Text class="font-mono text-xs font-semibold text-ink tabular-nums">{formatMs(resp()?.inputToPaint.p95Ms)}</Text>
            <Text class="font-mono text-2xs text-muted tabular-nums">{`max ${formatMs(resp()?.inputToPaint.maxMs)}`}</Text>
          </View>
          <View class="flex-1 rounded-md border border-line bg-side px-2.5 py-2">
            <Text class="text-2xs text-faint">{t("web.video.perf.mainThreadStalls")}</Text>
            <Text class="font-mono text-xs font-semibold text-ink tabular-nums">{`${hitches()} / ${freezes()}`}</Text>
            <Text class="font-mono text-2xs text-muted tabular-nums">{`max ${formatMs(resp()?.heartbeatStalls.maxMs)}`}</Text>
          </View>
          <View class="flex-1 rounded-md border border-line bg-side px-2.5 py-2">
            <Text class="text-2xs text-faint">{t("web.video.perf.slowHostOps")}</Text>
            <Text class="font-mono text-xs font-semibold text-ink tabular-nums">{`${resp()?.slowHostOps.count ?? 0}`}</Text>
            <Text class="font-mono text-2xs text-muted tabular-nums">{`max ${formatMs(resp()?.slowHostOps.maxMs)}`}</Text>
          </View>
        </View>

        <View class="gap-1.5 border-t border-line pt-2">
          <Text class="text-2xs font-medium text-faint">{t("web.video.perf.recentOffenders")}</Text>
          <If
            when={offenders().length > 0}
            else={
              <View class="rounded-md bg-side px-2.5 py-3">
                <Text class="text-center text-2xs text-muted">{t("web.video.perf.noOffenders")}</Text>
              </View>
            }
          >
            <Scroll class="max-h-48">
              <View class="gap-1">
                <Each of={offenders()} key={(item) => String(item.seq)}>
                  {(item) => (
                    <View class="flex-row items-center justify-between gap-2 rounded border border-line bg-page px-2 py-1.5">
                      <View class="min-w-0 flex-1">
                        <Text class="truncate text-2xs font-medium text-ink">{`${offenderKindLabel(item().kind)} · ${item().label}`}</Text>
                        <Text class="truncate font-mono text-2xs text-faint">{item().route || "/video"}</Text>
                      </View>
                      <View class={`shrink-0 rounded px-1.5 py-0.5 ${item().severe ? "bg-bad-soft" : "bg-warn-soft"}`}>
                        <Text class={`font-mono text-2xs font-semibold tabular-nums ${item().severe ? "text-berry" : "text-wheat"}`}>
                          {formatMs(item().ms)}
                        </Text>
                      </View>
                    </View>
                  )}
                </Each>
              </View>
            </Scroll>
          </If>
        </View>
      </View>
    </Popover>
  );
}
