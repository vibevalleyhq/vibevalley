export { type Act, createActCore } from "./act";
export {
  type BoundAction,
  createActionCore,
  createReactiveAction,
  createReactiveForm,
  type FormController,
  type RunnerAction,
  type SharedActionOptions,
  type SharedFormOptions,
} from "./action";
export {
  bySeq,
  createIntentRunner,
  type Intent,
  type IntentFault,
  intentFaultOf,
  type IntentLink,
  type Intents,
  normalizeIntentKind,
  type NormalizedIntentKind,
  sendReplacing,
  type Sent,
  type SliceIntentKind,
  type WatchIntentKind,
} from "./intent";
export { attachmentResourceUri, extractAttachmentIdFromSrc, extractNoteAssetFromSrc, normalizeNoteAssetPath, resolveResourceUri } from "./media";

export type UiLogLevel = "debug" | "info" | "warn" | "error";

/** Formats an arbitrary console or error argument for structured UI logging across desktop and mobile. */
export function formatLogArg(value: unknown): string {
  if (value instanceof Error) {
    return value.stack ? `${value.name}: ${value.message}\n${value.stack}` : `${value.name}: ${value.message}`;
  }
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean" || typeof value === "bigint" || typeof value === "symbol") {
    return String(value);
  }
  if (value === undefined) return "undefined";
  if (value === null) return "null";
  try {
    return JSON.stringify(value) ?? "[object]";
  } catch {
    return "[unserializable]";
  }
}

/** Shared tiered motion durations (ms) enforced across desktop (`apps/mac/ui`) and mobile (`apps/mobile`). */
export type MotionTier = "fast" | "normal" | "slow";

export const MOTION_DURATIONS: Readonly<Record<MotionTier, number>> = {
  fast: 120,
  normal: 180,
  slow: 280,
};

export const MOTION_ENTER_CLASSES: Readonly<Record<MotionTier, string>> = {
  fast: "transition-transform duration-120 ease-out",
  normal: "transition-opacity duration-180 ease-out",
  slow: "transition-opacity duration-280 ease-out",
};

/** Shared tactile press transition class (always gated through `motionClass`). */
export const TACTILE_PRESS_CLASS = "transition-transform duration-120 ease-out active:scale-95";

/** Canonical vector icon names shared across desktop (`apps/mac/ui`) and mobile (`apps/mobile`); geometry lives in `v/component/src/icon.rs`. */
export const ICON_NAMES = [
  "chat",
  "issues",
  "artifacts",
  "media",
  "notes",
  "agents",
  "runtimes",
  "repos",
  "catalog",
  "settings",
  "farm",
  "add",
  "edit",
  "delete",
  "close",
  "search",
  "filter",
  "copy",
  "play",
  "stop",
  "send",
  "attach",
  "download",
  "upload",
  "generate",
  "understand",
  "mention",
  "command",
  "reply",
  "back",
  "open",
  "refresh",
  "retry",
  "shuffle",
  "more",
  "show",
  "hide",
  "undo",
  "expand",
  "choose",
  "previous",
  "next",
  "enlarge",
  "present",
  "presenter",
  "pdf",
  "collapse",
  "thread",
  "pin",
  "archive",
  "react",
  "record",
  "folder",
  "file",
  "image",
  "audio",
  "video",
  "clock",
  "calendar",
  "inbox",
  "link",
  "moveUp",
  "moveDown",
  "indent",
  "log",
  "info",
  "spend",
  "bug",
  "check",
  "ticked",
  "partly",
  "cross",
  "warn",
  "wait",
  "terminal",
  "web",
  "plug",
  "idea",
  "bolt",
  "appearance",
  "key",
  "memory",
  "skill",
  "call",
  "realtime",
  "devices",
  "themeLight",
  "themeDark",
  "themeSystem",
  "update",
  "minus",
  "branch",
  "diff",
  "collapseAll",
  "expandAll",
  "lock",
  "sidebar",
  "sidebarRight",
] as const;

export type IconName = (typeof ICON_NAMES)[number];

const ICON_NAME_SET: ReadonlySet<string> = new Set(ICON_NAMES);

export function isIconName(name: string): name is IconName {
  return ICON_NAME_SET.has(name);
}

/** Default semantic tones for status icons when callers omit both `color` and `tone`. */
const DEFAULT_ICON_TONES: Readonly<Record<string, string>> = {
  check: "leaf",
  cross: "berry",
  warn: "wheat",
};

/** Tints a `#RRGGBB` or `#RRGGBBAA` hex color at `part` (0..1) over transparent (`rgba(...)`). */
export function mixHexColor(color: string, part: number): string {
  const hex = color.startsWith("#") ? color.slice(1) : "";
  if (hex.length !== 6 && hex.length !== 8) return color;
  const rgb = Number.parseInt(hex.slice(0, 6), 16);
  const alpha = hex.length === 8 ? Number.parseInt(hex.slice(6), 16) / 255 : 1;
  return `rgba(${(rgb >> 16) & 255},${(rgb >> 8) & 255},${rgb & 255},${(alpha * part).toFixed(3)})`;
}

/** The theme color an icon without an explicit `color` paints with: explicit `tone`, semantic fallback (`DEFAULT_ICON_TONES`), or `"ink"`. */
export function resolveIconTone(opts: { readonly name: string; readonly tone?: string | undefined }): string {
  return opts.tone ?? DEFAULT_ICON_TONES[opts.name] ?? "ink";
}

/** Resolves an icon's hex color: explicit `color`, else the theme color of `resolveIconTone`. */
export function resolveIconColorHex(
  opts: { readonly name: string; readonly color?: string | undefined; readonly tone?: string | undefined },
  lookupTone: (name: string) => string,
): string {
  return opts.color ?? lookupTone(resolveIconTone(opts));
}
