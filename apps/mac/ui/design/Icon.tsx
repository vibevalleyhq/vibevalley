import { Canvas, colorScheme, Path2D } from "nsh";

import { mixHexColor, resolveIconColorHex, resolveIconTone } from "@vibevalley/protocol/ui";

import { useDesignHost } from "./host";
import { createIconPathCache, drawIconShapes, ICON_PATHS } from "./iconPaths.gen";
import type { IconName } from "./icons";
import { tone as toneOf } from "./tone";

// The size ladder (docs/design/01-philosophy-and-tokens.md).
export type IconSize = 10 | 12 | 14 | 16 | 20 | 24 | 48;

const cachedPath = createIconPathCache((d) => new Path2D(d));

/** Resolves an icon's hex color: explicit `color`, explicit `tone`, status fallback, or `"ink"`. */
export function iconColorOf(props: { name: IconName; color?: string; tone?: string }): string {
  // Read colorScheme so theme switches redraw the Canvas fallback.
  colorScheme();
  return resolveIconColorHex(props, toneOf);
}

/**
 * A workbench icon. `tone` names a theme color and `alpha` (0..1) fades it; prefer them over a
 * `color` derived from the theme, because native `VvIcon` resolves a tone itself on a light/dark
 * switch, while a theme-derived `color` pushed from JS during the switch can stay unpainted.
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
  const color = () => (alpha() === 1 ? iconColorOf(props) : mixHexColor(iconColorOf(props), alpha()));
  return (
    <Canvas
      testID={props.testID}
      accessible={props.label !== undefined}
      role={props.label ? "image" : undefined}
      accessibilityLabel={props.label}
      class="shrink-0"
      style={{ width: size(), height: size() }}
      draw={(cx) => drawIconShapes(cx, ICON_PATHS[props.name], size(), color(), cachedPath)}
    />
  );
}
