import type { SemanticTone, ThemeTone } from "./tokens";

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
  "wbCursor",
  "wbHand",
  "wbText",
  "wbFrame",
  "wbCard",
  "wbSticky",
  "wbRect",
  "wbArrow",
  "wbTimeline",
  "wbTable",
  "wbPen",
  "wbHighlighter",
  "wbEraser",
  "wbSticker",
  "wbFit",
  "wbMinimap",
] as const;

export type IconName = (typeof ICON_NAMES)[number];

/** Canonical icon size ladder (points). */
export type IconSize = 10 | 12 | 14 | 16 | 20 | 24 | 48;

const ICON_NAME_SET: ReadonlySet<string> = new Set(ICON_NAMES);

export function isIconName(name: string): name is IconName {
  return ICON_NAME_SET.has(name);
}

/** Default semantic tones for status icons when callers omit both `color` and `tone`. */
const DEFAULT_ICON_TONES: Readonly<Partial<Record<IconName, SemanticTone>>> = {
  check: "leaf",
  cross: "berry",
  warn: "wheat",
};

/** The theme color an icon without an explicit `color` paints with: explicit `tone`, semantic fallback (`DEFAULT_ICON_TONES`), or `"ink"`. */
export function resolveIconTone(opts: { readonly name: IconName; readonly tone?: ThemeTone | undefined }): ThemeTone {
  return opts.tone ?? DEFAULT_ICON_TONES[opts.name] ?? "ink";
}

/** Resolves an icon's hex color: explicit `color`, else the theme color of `resolveIconTone`. */
export function resolveIconColorHex(
  opts: { readonly name: IconName; readonly color?: string | undefined; readonly tone?: ThemeTone | undefined },
  lookupTone: (name: ThemeTone) => string,
): string {
  return opts.color ?? lookupTone(resolveIconTone(opts));
}
