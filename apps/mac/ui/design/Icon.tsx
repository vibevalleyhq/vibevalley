import { View } from "nsh";

import { resolveIconTone } from "@vibevalley/protocol/ui";

import { useDesignHost } from "./host";
import type { IconName } from "./icons";

// The size ladder (docs/design/01-philosophy-and-tokens.md).
export type IconSize = 10 | 12 | 14 | 16 | 20 | 24 | 48;

/**
 * A workbench icon rendered natively via Rust `VvIcon` (`crates/rich/src/icon.rs`).
 * `tone` names a theme color and `alpha` (0..1) fades it; prefer them over a `color` derived from
 * the theme so light/dark switches repaint natively without JS round-trips.
 */
export function Icon(props: { name: IconName; size?: number; label?: string; color?: string; tone?: string; alpha?: number; testID?: string }) {
  const host = useDesignHost();
  const size = () => props.size ?? 16;
  const alpha = () => props.alpha ?? 1;
  const VvIcon = host.rich()?.VvIcon;
  if (VvIcon) {
    return (
      <VvIcon
        name={props.name}
        size={size()}
        color={props.color ?? ""}
        tone={resolveIconTone(props)}
        alpha={alpha()}
        label={props.label ?? null}
        testID={props.testID}
      />
    );
  }
  return (
    <View
      testID={props.testID}
      accessible={props.label !== undefined}
      role={props.label ? "image" : undefined}
      accessibilityLabel={props.label}
      class="shrink-0"
      style={{ width: size(), height: size() }}
    />
  );
}
