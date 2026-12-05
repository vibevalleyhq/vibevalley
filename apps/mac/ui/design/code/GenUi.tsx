// Interactive generative UI view backed by native Rust `vibevalley/rich` (`VvGenUi`).
import { Text } from "nsh";

import { useDesignHost, type DesignGenUiActionEvent } from "../host";

/** Formats a GenUI action event into a concise human-readable line for toasts or channel feedback. */
export function formatGenUiAction(event: DesignGenUiActionEvent): string {
  const action = event.action.trim();
  const payload = event.payload.trim();
  if (action === "state_change") return payload;
  if (!action) return payload;
  return payload ? `${action}: ${payload}` : action;
}

export interface GenUiProps {
  spec: string;
  streaming?: boolean;
  onAction?: (event: DesignGenUiActionEvent) => void;
  class?: string | undefined;
}

export function GenUi(props: GenUiProps) {
  const native = useDesignHost().rich();
  if (!native) return <Text class="font-mono text-xs text-muted">{props.spec}</Text>;
  const VvGenUi = native.VvGenUi;
  return <VvGenUi spec={props.spec} streaming={props.streaming} onAction={props.onAction} class={props.class} />;
}
