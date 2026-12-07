/** Semantic design-system color tokens (light/dark adaptive, aligned with `design/tokens.json`). */
export const SEMANTIC_TONES = [
  "page",
  "side",
  "elevated",
  "ink",
  "muted",
  "faint",
  "line",
  "line-strong",
  "hover",
  "selected",
  "focus",
  "accent",
  "accent-hover",
  "leaf",
  "wheat",
  "berry",
  "water",
  "link",
  "bark",
  "ok-soft",
  "ok-ink",
  "bad-soft",
  "warn-soft",
  "warn-ink",
  "scrim",
  "rail",
  "on-rail",
  "idle",
  "code-bg",
  "code-ink",
  "float",
  "raise",
] as const;

export type SemanticTone = (typeof SEMANTIC_TONES)[number];

/** Fixed Papertrails palette tokens defined in `theme.json#cssVars.theme`. */
export const PAPER_TONES = [
  "white",
  "ink-950",
  "paper",
  "cream-50",
  "cream-100",
  "cream-200",
  "cream-300",
  "bark-400",
  "bark-500",
  "bark-600",
  "bark-800",
  "bark-900",
  "bark-950",
  "leaf-300",
  "leaf-500",
  "leaf-700",
  "wheat-hover",
  "water-500",
  "berry-500",
  "avatar-paper",
  "avatar-soft-paper",
  "avatar-leaf",
  "avatar-sky",
  "agent-stage-center",
  "agent-stage-middle",
  "agent-stage-edge",
  "lcd-panel",
  "lcd-paper",
  "lcd-light",
  "lcd-dark",
  "lcd-ink",
  "lcd-pale",
  "phone-failed",
] as const;

export type PaperTone = (typeof PAPER_TONES)[number];

/** Exhaustive strongly-typed union of all design-system theme color tokens. */
export type ThemeTone = SemanticTone | PaperTone;

const THEME_TONE_SET: ReadonlySet<string> = new Set<string>([...SEMANTIC_TONES, ...PAPER_TONES]);

export function isThemeTone(name: string): name is ThemeTone {
  return THEME_TONE_SET.has(name);
}

/** Semantic status pill / tag tone shared across desktop and mobile surfaces. */
export type TagTone = "ok" | "bad" | "wait" | "info" | "neutral";
