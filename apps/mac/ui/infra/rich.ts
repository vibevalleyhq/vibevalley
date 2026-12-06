// Lazy accessor for the native Rust `vibevalley/rich` UI set registered by apps/mac.
// Stock `nsh test` loads only `nsh/base`, where `nativeModule("vibevalley/rich")` throws
// ReferenceError; catching once lets declarative TS wrappers fall back cleanly in tests.
import { nativeModule, type JSX } from "nsh";

import { setTranslator } from "@vibevalley/i18n";
import type { DocBlock, WikiSegment } from "@vibevalley/protocol";

import type {
  VvCoreModule,
  VvDocTableProps,
  VvI18nModule,
  VvImageDiffMask,
  VvInlineSpan,
  VvMotionInspectResult,
  VvMotionStageProps,
  VvPinyinModule,
  VvRichComponents,
  VvRichExportModule,
  VvTimelineProps,
  VvTrajectoryProps,
} from "./rich.gen";

export type * from "./rich.gen";

/** `VvCore` helpers as TS sees them: each may be missing (older hosts, headless test stubs). */
export type VvCoreBridge = Partial<VvCoreModule>;

export interface VvRichModule extends VvRichComponents, VvPinyinModule, VvCoreBridge, Partial<VvI18nModule>, Partial<VvRichExportModule> {}

let cached: VvRichModule | null | undefined;
let testCoreBridge: Partial<VvCoreBridge> | undefined;

export function richNative(): VvRichModule | undefined {
  if (cached !== undefined) return cached ?? undefined;
  try {
    cached = nativeModule<VvRichModule>("vibevalley/rich");
  } catch {
    cached = null;
  }
  return cached ?? undefined;
}

/** Returns the synchronous Rust `VvCore` native bridge (or test override in headless tests). */
export function coreBridge(): VvCoreBridge | undefined {
  return testCoreBridge ?? richNative();
}

/** Resolves a required synchronous `VvCore` method, checking any test stub first and falling back to the native bridge. */
export function requireCore<K extends keyof VvCoreModule>(name: K): VvCoreModule[K] {
  const override = coreBridge()?.[name];
  if (override !== undefined) return override;
  const nativeBridge: VvCoreBridge | undefined = richNative();
  const native = nativeBridge?.[name];
  if (native !== undefined) return native;
  throw new Error(`VvCore.${name} unavailable`);
}

/** Markdown read as plain words on one line, by Rust; a host without `VvCore` (headless tests) gets the text on one line. */
export function plainText(markdown: string): string {
  return coreBridge()?.plainText?.(markdown) ?? markdown.replace(/\s+/gu, " ").trim();
}

/** The repository name of a GitHub home URL the user typed, by Rust; none for anything else or without `VvCore`. */
export function githubRepositoryName(input: string): string | undefined {
  return coreBridge()?.githubRepositoryName?.(input) ?? undefined;
}

/** Cuts `text` at wikilinks via Rust (`VvCore.wikilinkSegments`); headless tests without `VvCore` keep text whole. */
export function wikilinkSegments(text: string): readonly WikiSegment[] {
  if (!text) return [];
  if (!text.includes("[[")) return [{ kind: "text", text }];
  return coreBridge()?.wikilinkSegments?.(text) ?? [{ kind: "text", text }];
}

/** Parses inline Markdown into structured spans via Rust (`VvCore.parseInlineSpans`); undefined when `VvCore` is absent (headless tests). */
export function parseInlineSpans(text: string): readonly VvInlineSpan[] | undefined {
  if (!text) return [];
  return coreBridge()?.parseInlineSpans?.(text);
}

/** Each sibling's number in a numbered list, counted by Rust (`VvCore.docListOrdinals`); 0 for a block that is not numbered. */
export function docListOrdinals(siblings: readonly DocBlock[]): readonly number[] {
  return coreBridge()?.docListOrdinals?.(siblings.map((b) => b.type === "numbered")) ?? [];
}

/** The difference mask of a before and an after screenshot, computed by Rust off the UI thread (`VvRichExport.imageDiffMask`); none without it. */
export function imageDiffMask(before: string, after: string, maxWidth: number): Promise<VvImageDiffMask> | undefined {
  return richNative()?.imageDiffMask?.(before, after, maxWidth);
}

/** Installs a synchronous `VvCore` stub for headless `nsh test` runs; returns a cleanup callback. */
export function setCoreBridgeForTest(override: Partial<VvCoreBridge> | undefined): () => void {
  const prev = testCoreBridge;
  testCoreBridge = override;
  return () => {
    testCoreBridge = prev;
  };
}

/** Returns the native Rust `VvDocTable` component when `vibevalley/rich` is available, else undefined (headless tests). */
export function nativeDocTableComponent(): ((props: VvDocTableProps) => JSX.Element) | undefined {
  return richNative()?.VvDocTable;
}

/** Returns the native Rust `VvTimeline` component when `vibevalley/rich` is available, else undefined (headless tests). */
export function nativeTimelineComponent(): ((props: VvTimelineProps) => JSX.Element) | undefined {
  return richNative()?.VvTimeline;
}

/** Returns the native Rust `VvTrajectory` component when `vibevalley/rich` is available, else undefined (headless tests). */
export function nativeTrajectoryComponent(): ((props: VvTrajectoryProps) => JSX.Element) | undefined {
  return richNative()?.VvTrajectory;
}

/** Returns the native Rust `VvMotionStage` component backed by `v-dolly` (zero WebView/HTML). */
export function nativeMotionStageComponent(): ((props: VvMotionStageProps) => JSX.Element) | undefined {
  return richNative()?.VvMotionStage;
}

/** Validates and inspects a Dolly scene source via pure-Rust `v-dolly`. */
export function inspectDolly(source: string, timeSecs: number, dark: boolean): VvMotionInspectResult | undefined {
  return richNative()?.inspectDolly?.(source, timeSecs, dark);
}

/** Routes `@vibevalley/i18n` through native Rust `VvI18n` when the host registers it. */
export function installNativeI18n(): void {
  const translate = richNative()?.translate;
  if (!translate) return;
  setTranslator((locale, key, params) => translate(locale, key, params));
}
