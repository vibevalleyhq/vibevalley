import { Text, View, type JSX } from "nsh";

import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { Link as A } from "../../infra/router";

/** Splits "12 min" / "3 秒" into number and unit so the unit can sit small beside it; compound spans stay whole. */
function splitKpiValue(text: string): {
  readonly figure: string;
  readonly unit: string | undefined;
} {
  const m = /^([\d.,]+)\s*(\D+)$/u.exec(text.trim());
  if (!m || m[2] === "%") return { figure: text, unit: undefined };
  return { figure: m[1] ?? text, unit: m[2]?.trim() || undefined };
}

const CARD = "min-w-44 flex-1 rounded-xl border border-line bg-elevated px-3.5 py-3";

function toneBorderClass(alert: boolean | undefined, tone: "default" | "ok" | "warn" | "bad" | undefined): string {
  if (tone === "bad" || alert === true) return "border-berry/40 bg-bad-soft/30";
  if (tone === "warn") return "border-wheat/50 bg-warn-soft/30";
  if (tone === "ok") return "border-leaf/40 bg-ok-soft/20";
  return "";
}

function KpiBody(props: {
  testid: string;
  icon: IconName;
  label: string;
  value: string;
  alert?: boolean | undefined;
  tone?: "default" | "ok" | "warn" | "bad" | undefined;
  delta?: string | undefined;
  sparkline?: readonly number[] | undefined;
  extra?: string | undefined;
  sub?: string | undefined;
}) {
  const parts = () => splitKpiValue(props.value);
  const missing = () => props.value === "—";
  const figureClass = () =>
    missing() ? "text-faint" : props.tone === "bad" || props.alert === true ? "text-berry" : props.tone === "warn" ? "text-warn-ink" : "text-ink";
  const sparkMax = () => Math.max(1, ...(props.sparkline ?? [1]));
  return (
    <>
      <View class="flex-row items-center justify-between gap-2">
        <Text class="truncate text-xs font-medium text-muted">{props.label}</Text>
        <Icon name={props.icon} size={14} tone="muted" />
      </View>
      <View class="mt-1.5 flex-row items-baseline justify-between gap-2">
        <View testID={`${props.testid}-value`} class="min-w-0 flex-row items-baseline gap-1">
          <Text class={`text-xl font-semibold tabular-nums ${figureClass()}`}>{parts().figure}</Text>
          <If when={parts().unit}>{(unit) => <Text class="text-xs font-medium text-muted">{unit()}</Text>}</If>
          <If when={props.delta}>{(delta) => <Text class="rounded-sm bg-side px-1 py-px text-2xs font-medium text-muted tabular-nums">{delta()}</Text>}</If>
        </View>
        <If when={props.extra}>{(extra) => <Text class="truncate text-2xs font-medium text-muted tabular-nums">{extra()}</Text>}</If>
      </View>
      <If when={(props.sparkline?.length ?? 0) > 1}>
        <View class="mt-1.5 h-3 flex-row items-end gap-0.5">
          <Each of={props.sparkline ?? []} key="index">
            {(pt) => (
              <View
                class={`min-h-0.5 flex-1 rounded-xs ${props.alert === true ? "bg-berry/70" : "bg-accent/70"}`}
                style={{ height: `${Math.max(12, Math.round((pt() / sparkMax()) * 100))}%` }}
              />
            )}
          </Each>
        </View>
      </If>
      <If when={props.sub}>{(sub) => <Text class="mt-1 line-clamp-2 text-xs text-muted tabular-nums">{sub()}</Text>}</If>
    </>
  );
}

export function KpiCard(props: {
  testid: string;
  icon: IconName;
  label: string;
  value: string;
  alert?: boolean | undefined;
  tone?: "default" | "ok" | "warn" | "bad" | undefined;
  delta?: string | undefined;
  sparkline?: readonly number[] | undefined;
  extra?: string | undefined;
  sub?: string | undefined;
  href?: string | undefined;
}): JSX.Element {
  const cardClass = () => `${CARD} ${toneBorderClass(props.alert, props.tone)}`;
  const body = () => (
    <KpiBody
      testid={props.testid}
      icon={props.icon}
      label={props.label}
      value={props.value}
      alert={props.alert}
      tone={props.tone}
      delta={props.delta}
      sparkline={props.sparkline}
      extra={props.extra}
      sub={props.sub}
    />
  );
  return (
    <If
      when={props.href}
      else={
        <View testID={props.testid} class={cardClass()}>
          {body()}
        </View>
      }
    >
      {(href) => (
        <A
          href={href()}
          testID={props.testid}
          accessibilityLabel={`${props.label} ${props.value}`}
          class={`${cardClass()} hover:border-faint hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus`}
        >
          {body()}
        </A>
      )}
    </If>
  );
}
