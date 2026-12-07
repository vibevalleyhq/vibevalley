/** Valid `#RRGGBB` or `#RRGGBBAA` hex color string. */
export type HexColor = `#${string}`;

const HEX6_OR_8_RE = /^#[0-9a-f]{6}([0-9a-f]{2})?$/iu;

function isHexColor(value: string): value is HexColor {
  return HEX6_OR_8_RE.test(value);
}

/** Tints a `#RRGGBB` or `#RRGGBBAA` hex color at `part` (0..1) over transparent (`rgba(...)`). */
export function mixHexColor(color: string, part: number): string {
  const hex = color.startsWith("#") ? color.slice(1) : "";
  if (hex.length !== 6 && hex.length !== 8) return color;
  const rgb = Number.parseInt(hex.slice(0, 6), 16);
  const alpha = hex.length === 8 ? Number.parseInt(hex.slice(6), 16) / 255 : 1;
  return `rgba(${(rgb >> 16) & 255},${(rgb >> 8) & 255},${rgb & 255},${(alpha * part).toFixed(3)})`;
}

/** Moves a `#RRGGBB` color `part` (0..1) of the way toward pure white (`#ffffff`). */
export function towardWhite(hex: HexColor, part: number): HexColor {
  const n = Number.parseInt(hex.slice(1, 7), 16);
  const blend = (channel: number) =>
    Math.round(channel + (255 - channel) * part)
      .toString(16)
      .padStart(2, "0");
  return `#${blend((n >> 16) & 255)}${blend((n >> 8) & 255)}${blend(n & 255)}`;
}

/** Validates a `#RRGGBB` swatch, falling back to warm parchment (`#f1e8d8`). */
export function hexColor(hex: string): HexColor {
  return hex.length === 7 && isHexColor(hex) ? hex : "#f1e8d8";
}

/** First uppercase character of a display name for avatar fallback badges. */
export function initialOf(name: string): string {
  return ([...name.trim()][0] ?? "?").toUpperCase();
}
