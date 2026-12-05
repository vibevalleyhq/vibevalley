// Mermaid diagram view backed by native Rust `vibevalley/rich` (`VvDiagram` via v-pele).
import { Text } from "nsh";

import { useDesignHost, type DesignDiagramPressEvent } from "../host";

export interface DiagramNodePressEvent {
  readonly nodeId: string;
  readonly label: string;
  readonly linkKind: string;
  readonly linkTarget: string;
  readonly source: string;
}

export interface DiagramProps {
  source: string;
  maxWidth?: number;
  interactive?: boolean;
  onPress?: (event: DesignDiagramPressEvent) => void;
  onNodePress?: (event: DiagramNodePressEvent) => void;
  class?: string | undefined;
}

export function Diagram(props: DiagramProps) {
  const native = useDesignHost().rich();
  if (!native) return <Text class="font-mono text-xs text-muted">{props.source}</Text>;
  const VvDiagram = native.VvDiagram;
  return (
    <VvDiagram
      source={props.source}
      maxWidth={props.maxWidth ?? null}
      interactive={props.interactive === true}
      onPress={props.onPress}
      class={props.class}
      {...(props.onNodePress !== undefined ? { onNodePress: props.onNodePress } : {})}
    />
  );
}
