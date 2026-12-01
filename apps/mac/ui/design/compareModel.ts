import type { CompareAnnotation, CompareAnnotationSide, CompareAnnotationTone, CompareImage, CompareMarkdownSegment, CompareSpec } from "@vibevalley/protocol";

import { getDesignCoreBridge } from "./host";

export type { CompareAnnotation, CompareAnnotationSide, CompareAnnotationTone, CompareImage, CompareMarkdownSegment, CompareSpec };

/** Parses and validates raw JSON from a fenced `compare` block via Rust `VvCore`. */
export function parseCompareSpec(raw: string): CompareSpec | undefined {
  return getDesignCoreBridge()?.parseCompareSpec?.(raw) ?? undefined;
}

/** Splits Markdown text around valid fenced ` ```compare ` blocks via Rust `VvCore`. */
export function splitMarkdownCompareBlocks(text: string): CompareMarkdownSegment[] {
  if (text === "") return [];
  if (!text.includes("compare")) return [{ kind: "markdown", text }];
  return getDesignCoreBridge()?.splitCompareBlocks?.(text) ?? [{ kind: "markdown", text }];
}

/** Serializes a validated `CompareSpec` into a fenced ` ```compare ` Markdown block via Rust `VvCore` (or plain fence in headless `nsh test`). */
export function formatCompareBlock(spec: CompareSpec): string {
  return getDesignCoreBridge()?.formatCompareBlock?.(spec) ?? `\`\`\`compare\n${JSON.stringify(spec, null, 2)}\n\`\`\``;
}

/** Returns true when a spec has both Before and After images for dual comparison via Rust `VvCore`. */
export function isDualCompare(spec: CompareSpec): boolean {
  return getDesignCoreBridge()?.isDualCompare?.(spec) ?? (spec.before !== undefined && spec.after !== undefined);
}
