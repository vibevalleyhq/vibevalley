import { Canvas, colorScheme, computed, Scroll, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { ChatTelemetry } from "@vibevalley/protocol";

import { motionClass, popupTransition } from "../../design/motion";
import { Popover } from "../../design/Popover";
import { Bubble } from "../../design/Tip";
import { tone } from "../../design/tone";
import { useViewport } from "../../infra/base/viewport";
import { formatHumanDuration, formatTokens, formatUsd, type WorkspaceRuntimeOption } from "../chatSession";

interface QuotaRow {
  readonly key: string;
  readonly label: string;
  readonly value?: string | undefined;
}

/** Splits comma-separated runtime quota summaries (e.g. `Gemini · 5h 剩 100%，...`) into scannable rows. */
function parseQuotaRows(raw: string | undefined): readonly QuotaRow[] {
  if (!raw) return [];
  const parts = raw
    .split(/[,，]/u)
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
  if (parts.length <= 1) {
    return parts.map((label, idx) => ({ key: String(idx), label }));
  }
  return parts.map((part, idx) => {
    const match = /^(.*?)[\s]+((?:剩\s*)?\d+%.*)$/u.exec(part);
    if (match?.[1] && match[2]) {
      return { key: String(idx), label: match[1].trim(), value: match[2].trim() };
    }
    return { key: String(idx), label: part };
  });
}

function MetricCell(props: { readonly label: string; readonly value: string }) {
  return (
    <View class="min-w-0 flex-1 flex-row items-center justify-between gap-2">
      <Text class="truncate text-2xs text-faint">{props.label}</Text>
      <Text class="shrink-0 font-mono text-2xs font-medium text-ink tabular-nums">{props.value}</Text>
    </View>
  );
}

export function TelemetryPopover(props: {
  readonly telemetry: ChatTelemetry;
  readonly currentRuntime: WorkspaceRuntimeOption | undefined;
  readonly lastTurnDurationMs?: number | undefined;
  readonly open: boolean;
  readonly onOpenChange: (open: boolean) => void;
}) {
  const vp = useViewport();
  const hasSessionTelemetry = computed(() => props.telemetry.turns > 0 || props.telemetry.contextUsed > 0);
  const hasTelemetry = computed(() => hasSessionTelemetry() || props.currentRuntime?.quotaPct !== undefined);
  const quotaPct = computed(() => {
    const q = props.currentRuntime?.quotaPct;
    return q === undefined ? undefined : Math.max(0, Math.min(100, Math.round(q)));
  });
  const showQuotaPill = computed(() => props.telemetry.contextUsed === 0 && quotaPct() !== undefined);
  const contextPct = computed(() => Math.max(0, Math.min(100, Math.round(props.telemetry.contextPct))));
  const telemetryWarn = computed(() => {
    const q = quotaPct();
    return contextPct() >= 85 || (q !== undefined && q <= 15);
  });
  const telemetryTooltip = computed(() => {
    const parts: string[] = [];
    if (props.telemetry.contextUsed > 0 || props.telemetry.turns > 0) {
      parts.push(t("web.shell.chat.telemetryContext", { pct: contextPct() }));
    }
    const q = quotaPct();
    if (q !== undefined) {
      parts.push(t("web.shell.chat.telemetryQuota", { pct: q }));
    }
    return parts.join(" · ") || t("web.shell.chat.telemetryDetails");
  });

  const displayPct = computed(() => Math.max(0, Math.min(100, showQuotaPill() ? (quotaPct() ?? 0) : contextPct())));
  const contextFillClass = computed(() => (contextPct() >= 90 ? "bg-berry" : contextPct() >= 75 ? "bg-wheat" : "bg-accent"));
  const quotaRows = computed(() => parseQuotaRows(props.currentRuntime?.quotaText));
  const lastDuration = computed(() => formatHumanDuration(props.lastTurnDurationMs));

  return (
    <If when={hasTelemetry()}>
      <Popover
        open={props.open}
        onOpenChange={(e) => props.onOpenChange(e.open)}
        placement="top"
        align="end"
        offset={8}
        popupClass={`w-80 flex-col overflow-hidden rounded-xl border border-line bg-elevated shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`}
        popupStyle={{ maxHeight: Math.min(440, Math.max(200, Math.round(vp().height * 0.7))) }}
        popupStartingClass={popupTransition("opacity-0")}
        trigger={
          <View
            role="button"
            testID="chat-telemetry-toggle"
            tooltip={
              <If when={!props.open}>
                <Bubble text={telemetryTooltip()} />
              </If>
            }
            accessibilityLabel={props.open ? t("web.shell.chat.telemetryHide") : t("web.shell.chat.telemetryDetails")}
            accessibilityState={{ expanded: props.open }}
            class={`size-7 shrink-0 items-center justify-center rounded-full hover:bg-hover/60 focus-visible:outline-2 focus-visible:outline-focus ${
              props.open ? "bg-selected opacity-100" : telemetryWarn() ? "opacity-95 hover:opacity-100" : "opacity-75 hover:opacity-100"
            }`}
          >
            <Canvas
              class="shrink-0"
              style={{ width: 14, height: 14 }}
              draw={(cx) => {
                colorScheme();
                const frac = displayPct() / 100;
                const start = -Math.PI / 2;
                cx.lineWidth = 1.75;
                cx.lineCap = "round";
                cx.strokeStyle = tone("line");
                cx.beginPath();
                cx.arc(7, 7, 5, 0, Math.PI * 2);
                cx.stroke();
                if (frac > 0) {
                  cx.strokeStyle = telemetryWarn() ? tone("wheat") : tone("muted");
                  cx.beginPath();
                  cx.arc(7, 7, 5, start, start + Math.PI * 2 * frac);
                  cx.stroke();
                }
              }}
            />
          </View>
        }
      >
        <Scroll class="min-h-0 shrink">
          <View testID="chat-telemetry-drawer">
            <If when={hasSessionTelemetry()}>
              <View class="gap-2 px-3.5 py-3">
                <View class="flex-row items-baseline justify-between gap-2">
                  <Text class="min-w-0 truncate text-xs font-medium text-muted">{t("web.shell.chat.telemetryContextTitle")}</Text>
                  <View class="shrink-0 flex-row items-baseline gap-1.5">
                    <Text class="text-xs font-semibold text-ink tabular-nums">{`${contextPct()}%`}</Text>
                    <Text class="text-2xs text-faint tabular-nums">
                      {`${formatTokens(props.telemetry.contextUsed)} / ${formatTokens(props.telemetry.contextWindow)}`}
                    </Text>
                  </View>
                </View>

                <View class="h-1 overflow-hidden rounded-full bg-selected">
                  <View class={`h-full rounded-full ${contextFillClass()}`} style={{ width: `${contextPct()}%` }} />
                </View>

                <View class="gap-1 pt-0.5">
                  <View class="flex-row items-center gap-4">
                    <MetricCell label={t("web.shell.chat.telemetryCached")} value={formatTokens(props.telemetry.cachedRead)} />
                    <MetricCell label={t("web.shell.chat.telemetryUncached")} value={formatTokens(props.telemetry.uncachedInput)} />
                  </View>
                  <View class="flex-row items-center gap-4">
                    <MetricCell label={t("web.shell.chat.telemetryOutput")} value={formatTokens(props.telemetry.output)} />
                    <If when={props.telemetry.reasoning > 0} else={<View class="flex-1" />}>
                      <MetricCell label={t("web.shell.chat.telemetryReasoning")} value={formatTokens(props.telemetry.reasoning)} />
                    </If>
                  </View>
                </View>
              </View>
            </If>

            <View class={`gap-2 px-3.5 py-2.5 ${hasSessionTelemetry() ? "border-t border-line" : ""}`}>
              <View class="flex-row items-center justify-between gap-2">
                <Text class="min-w-0 truncate text-xs font-medium text-muted">{t("web.shell.chat.telemetryQuotaTitle")}</Text>
                <If when={quotaPct() !== undefined}>
                  <Text class={`shrink-0 text-xs font-medium tabular-nums ${(quotaPct() ?? 100) <= 15 ? "text-warn-ink" : "text-ink"}`}>
                    {t("web.shell.chat.telemetryQuota", { pct: quotaPct() ?? 0 })}
                  </Text>
                </If>
              </View>
              <If when={quotaPct() !== undefined} else={<Text class="text-2xs text-faint">{t("web.shell.chat.telemetryQuotaUnavailable")}</Text>}>
                <View class="gap-1.5">
                  <View class="h-1 overflow-hidden rounded-full bg-selected">
                    <View class={`h-full rounded-full ${(quotaPct() ?? 100) <= 15 ? "bg-wheat" : "bg-accent"}`} style={{ width: `${quotaPct() ?? 0}%` }} />
                  </View>
                  <If when={quotaRows().length > 0}>
                    <View class="gap-0.5 pt-0.5">
                      <Each of={quotaRows()} key={(row) => row.key}>
                        {(row) => (
                          <View class="flex-row items-center justify-between gap-2">
                            <Text class="min-w-0 truncate text-2xs text-faint">{row().label}</Text>
                            <If when={row().value}>{(val) => <Text class="shrink-0 font-mono text-2xs text-muted tabular-nums">{val()}</Text>}</If>
                          </View>
                        )}
                      </Each>
                    </View>
                  </If>
                </View>
              </If>
            </View>

            <If when={hasSessionTelemetry()}>
              <View class="gap-1.5 border-t border-line bg-side/50 px-3.5 py-2.5">
                <If when={props.telemetry.lastTurnCostMicros}>
                  {(last) => (
                    <View testID="chat-telemetry-cost" class="flex-row items-center justify-between gap-2">
                      <Text class="text-2xs text-faint">{t("web.shell.chat.telemetryCost")}</Text>
                      <Text class="shrink-0 font-mono text-2xs font-medium text-ink tabular-nums">
                        {t("web.shell.chat.telemetryCostValue", { total: formatUsd(props.telemetry.costMicros ?? 0), last: formatUsd(last()) })}
                      </Text>
                    </View>
                  )}
                </If>

                <View class="flex-row items-center justify-between gap-2">
                  <Text class="min-w-0 truncate text-2xs font-medium text-faint">{t("web.shell.chat.telemetryCacheTitle")}</Text>
                  <Text class="shrink-0 text-2xs font-medium text-ok-ink tabular-nums">
                    {t("web.shell.chat.telemetryCache", { pct: props.telemetry.cacheHitPct })}
                  </Text>
                </View>

                <View class="flex-row items-center justify-between gap-2">
                  <Text class="min-w-0 truncate text-2xs text-muted tabular-nums">
                    {t("web.shell.chat.telemetryTurns", { turns: props.telemetry.turns, tools: props.telemetry.toolCount })}
                  </Text>
                  <If when={lastDuration()}>
                    {(dur) => <Text class="shrink-0 text-2xs text-faint tabular-nums">{t("web.shell.chat.turnDuration", { duration: dur() })}</Text>}
                  </If>
                </View>
              </View>
            </If>
          </View>
        </Scroll>
      </Popover>
    </If>
  );
}
