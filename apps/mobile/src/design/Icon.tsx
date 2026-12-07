import { Canvas, colorScheme, Path2D } from "nsh";

import { type IconName, resolveIconColorHex, type ThemeTone } from "@vibevalley/ui/components";

import { createIconPathCache, drawIconShapes, ICON_PATHS } from "../../design/iconPaths.gen";
import { tone as toneOf } from "./tone";

const cachedPath = createIconPathCache((d) => new Path2D(d));

/** Resolves an icon's hex color: explicit `color`, explicit `tone`, status fallback, or `"ink"`. */
function iconColorOf(props: { readonly name: IconName; readonly color?: string; readonly tone?: ThemeTone }): string {
  // Track colorScheme so light/dark switches redraw the canvas with the updated token hex.
  colorScheme();
  return resolveIconColorHex(props, toneOf);
}

export function Icon(props: {
  readonly name: IconName;
  readonly size?: number;
  readonly label?: string;
  readonly color?: string;
  readonly tone?: ThemeTone;
  readonly testID?: string;
}) {
  const size = () => props.size ?? 16;
  const color = () => iconColorOf(props);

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
