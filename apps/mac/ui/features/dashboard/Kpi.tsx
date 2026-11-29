import { Text, View, type JSX } from "nsh";

import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { Link as A } from "../../infra/router";

/** Splits "12 min" / "3 秒" into number and unit so the unit can sit small beside it; compound spans stay whole. */
export function splitKpiValue(text: string): {
  readonly figure: string;
  readonly unit: string | undefined;
} {
  const m = /^([\d.,]+)\s*(\D+)$/u.exec(text.trim());
  if (!m || m[2] === "%") return { figure: text, unit: undefined };
  return { figure: m[1] ?? text, unit: m[2]?.trim() || undefined };
}

const CARD = "min-w-40 flex-1 rounded-xl border border-line bg-elevated px-3.5 py-3";

function KpiBody(props: { icon: IconName; label: string; value: string; alert?: boolean | undefined; extra?: string | undefined; sub?: string | undefined }) {
  const parts = () => splitKpiValue(props.value);
  const missing = () => props.value === "—";
  const figureClass = () => (missing() ? "text-faint" : props.alert === true ? "text-berry" : "text-ink");
  return (
    <>
      <View class="flex-row items-center justify-between gap-2">
        <Text class="truncate text-xs font-medium text-muted">{props.label}</Text>
        <Icon name={props.icon} size={14} tone="muted" />
      </View>
      <View class="mt-1.5 flex-row items-baseline justify-between gap-2">
        <View testID="kpi-value" class="min-w-0 flex-row items-baseline gap-0.5">
          <Text class={`text-xl font-semibold tabular-nums ${figureClass()}`}>{parts().figure}</Text>
          <If when={parts().unit}>{(unit) => <Text class="text-xs font-medium text-muted">{unit()}</Text>}</If>
        </View>
        <If when={props.extra}>{(extra) => <Text class="truncate text-2xs font-medium text-muted tabular-nums">{extra()}</Text>}</If>
      </View>
      <If when={props.sub}>{(sub) => <Text class="mt-1 line-clamp-2 text-xs text-muted tabular-nums">{sub()}</Text>}</If>
    </>
  );
}

/**
 * One metric card for every dashboard tab: body-font tabular figure in neutral ink, berry only when `alert`
 * says a threshold is crossed, unit set small right after the number. With `href` the whole card is a link.
 */
export function KpiCard(props: {
  testid: string;
  icon: IconName;
  label: string;
  value: string;
  alert?: boolean | undefined;
  extra?: string | undefined;
  sub?: string | undefined;
  href?: string | undefined;
}): JSX.Element {
  const body = () => <KpiBody icon={props.icon} label={props.label} value={props.value} alert={props.alert} extra={props.extra} sub={props.sub} />;
  return (
    <If
      when={props.href}
      else={
        <View testID={props.testid} class={CARD}>
          {body()}
        </View>
      }
    >
      {(href) => (
        <A
          href={href()}
          testID={props.testid}
          accessibilityLabel={`${props.label} ${props.value}`}
          class={`${CARD} hover:border-faint hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus`}
        >
          {body()}
        </A>
      )}
    </If>
  );
}
