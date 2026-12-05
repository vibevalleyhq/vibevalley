// Data chart view backed by native Rust `vibevalley/rich` (`VvChart`).
import { Text } from "nsh";

import { useDesignHost } from "../host";

export interface ChartProps {
  spec: string;
  title?: string | undefined;
  showTitle?: boolean | undefined;
  class?: string | undefined;
}

export function Chart(props: ChartProps) {
  const native = useDesignHost().rich();
  if (!native) return <Text class="font-mono text-xs text-muted">{props.spec}</Text>;
  const VvChart = native.VvChart;
  return <VvChart spec={props.spec} title={props.showTitle === false ? null : (props.title ?? null)} class={props.class} />;
}
