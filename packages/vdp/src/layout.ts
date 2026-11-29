import { z } from "zod";

export interface VdpUiBounds {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export const VdpUiBoundsSchema: z.ZodType<VdpUiBounds> = z.object({
  x: z.number(),
  y: z.number(),
  width: z.number(),
  height: z.number(),
});

export interface VdpNodeStyle {
  readonly backgroundColor?: string | undefined;
  readonly color?: string | undefined;
}

export interface VdpLayoutNode {
  readonly id: string;
  readonly role: string;
  readonly surface?: string | undefined;
  readonly text?: string | undefined;
  readonly bounds?: VdpUiBounds | undefined;
  readonly localBounds?: VdpUiBounds | undefined;
  readonly lineCount?: number | undefined;
  readonly focused?: boolean | undefined;
  readonly naturalWidth?: number | undefined;
  readonly naturalHeight?: number | undefined;
  readonly imageError?: boolean | undefined;
  readonly clipsChildren?: boolean | undefined;
  readonly backgroundColor?: string | undefined;
  readonly color?: string | undefined;
  readonly style?: VdpNodeStyle | undefined;
  readonly pressable: boolean;
  readonly children?: readonly VdpLayoutNode[] | undefined;
}

const optString = z
  .string()
  .nullish()
  .transform((v) => v ?? undefined);
const optBounds = VdpUiBoundsSchema.nullish().transform((v) => v ?? undefined);
const optLineCount = z
  .number()
  .int()
  .nonnegative()
  .nullish()
  .transform((v) => v ?? undefined);
const optPositiveDim = z
  .number()
  .nonnegative()
  .nullish()
  .transform((v) => v ?? undefined);
const optBool = z
  .boolean()
  .nullish()
  .transform((v) => v ?? undefined);
const optNodeStyle = z
  .object({
    backgroundColor: optString,
    color: optString,
  })
  .nullish()
  .transform((v) => v ?? undefined);

const VdpLayoutNodeSchema: z.ZodType<VdpLayoutNode> = z.lazy(() =>
  z.object({
    id: z.string(),
    role: z.string(),
    surface: optString,
    text: optString,
    bounds: optBounds,
    localBounds: optBounds,
    lineCount: optLineCount,
    focused: optBool,
    naturalWidth: optPositiveDim,
    naturalHeight: optPositiveDim,
    imageError: optBool,
    clipsChildren: optBool,
    backgroundColor: optString,
    color: optString,
    style: optNodeStyle,
    pressable: z.boolean().default(false),
    children: z
      .array(VdpLayoutNodeSchema)
      .nullish()
      .transform((v) => v ?? undefined),
  }),
);

export interface VdpLayoutDump {
  readonly viewport: VdpUiBounds;
  readonly scaleFactor: number;
  readonly themeDark: boolean;
  readonly route?: string | undefined;
  readonly surfaces: readonly VdpLayoutNode[];
}

export const VdpLayoutDumpSchema: z.ZodType<VdpLayoutDump> = z.object({
  viewport: VdpUiBoundsSchema,
  scaleFactor: z.number(),
  themeDark: z.boolean().default(false),
  route: optString,
  surfaces: z.array(VdpLayoutNodeSchema).default([]),
});

export interface FlattenedLayoutNode {
  readonly key: string;
  readonly id: string;
  readonly surface: string;
  readonly role: string;
  readonly path: string;
  readonly bounds: VdpUiBounds | undefined;
  readonly lineCount: number | undefined;
  readonly focused: boolean | undefined;
  readonly pressable: boolean;
  readonly text: string | undefined;
}

export interface NodeBoundsDelta {
  readonly key: string;
  readonly id: string;
  readonly dx: number;
  readonly dy: number;
  readonly dWidth: number;
  readonly dHeight: number;
  readonly maxDelta: number;
  readonly before: VdpUiBounds;
  readonly after: VdpUiBounds;
}

export interface LayoutDiffResult {
  readonly shiftedNodes: readonly NodeBoundsDelta[];
  readonly maxDeltaPx: number;
  readonly addedIds: readonly string[];
  readonly removedIds: readonly string[];
}

export interface InlineStabilityOptions {
  readonly targetId: string;
  readonly tolerancePx?: number | undefined;
  readonly allowTargetWidthChange?: boolean | undefined;
  readonly ignoreIdPrefixes?: readonly string[] | undefined;
}

const DEFAULT_TRANSIENT_OVERLAY_PREFIXES = ["doc-format-bar-", "doc-presence-badge-", "whiteboard-presence-badge-", "doc-slash-menu-", "doc-wikilink-menu-"];

/** Keyed by `<surface>::<id>`; first occurrence wins per surface. */
export function flattenLayoutDump(dump: VdpLayoutDump): Map<string, FlattenedLayoutNode> {
  const out = new Map<string, FlattenedLayoutNode>();
  const walk = (node: VdpLayoutNode, surface: string, parentPath: string) => {
    const path = parentPath ? `${parentPath}/${node.id}` : node.id;
    const key = `${surface}::${node.id}`;
    if (!out.has(key)) {
      out.set(key, {
        key,
        id: node.id,
        surface,
        role: node.role,
        path,
        bounds: node.bounds ?? undefined,
        lineCount: node.lineCount ?? undefined,
        focused: node.focused ?? undefined,
        pressable: node.pressable,
        text: node.text ?? undefined,
      });
    }
    for (const child of node.children ?? []) {
      walk(child, surface, path);
    }
  };
  for (const surfaceRoot of dump.surfaces) {
    const surfaceName = surfaceRoot.surface ?? surfaceRoot.id.replace(/^view:/u, "");
    walk(surfaceRoot, surfaceName, "");
  }
  return out;
}

function findNodeById(map: ReadonlyMap<string, FlattenedLayoutNode>, id: string): FlattenedLayoutNode | undefined {
  for (const entry of map.values()) {
    if (entry.id === id) return entry;
  }
  return undefined;
}

function shouldIgnoreOverlay(id: string, prefixes: readonly string[]): boolean {
  return prefixes.some((prefix) => id.startsWith(prefix));
}

function computeDelta(before: FlattenedLayoutNode, after: FlattenedLayoutNode): NodeBoundsDelta | undefined {
  if (!before.bounds || !after.bounds) return undefined;
  const dx = Math.round((after.bounds.x - before.bounds.x) * 100) / 100;
  const dy = Math.round((after.bounds.y - before.bounds.y) * 100) / 100;
  const dWidth = Math.round((after.bounds.width - before.bounds.width) * 100) / 100;
  const dHeight = Math.round((after.bounds.height - before.bounds.height) * 100) / 100;
  const maxDelta = Math.max(Math.abs(dx), Math.abs(dy), Math.abs(dWidth), Math.abs(dHeight));
  return { key: before.key, id: before.id, dx, dy, dWidth, dHeight, maxDelta, before: before.bounds, after: after.bounds };
}

export function diffLayoutDumps(
  before: VdpLayoutDump,
  after: VdpLayoutDump,
  options?: { readonly tolerancePx?: number | undefined; readonly ignoreIdPrefixes?: readonly string[] | undefined },
): LayoutDiffResult {
  const tol = options?.tolerancePx ?? 0.5;
  const prefixes = options?.ignoreIdPrefixes ?? DEFAULT_TRANSIENT_OVERLAY_PREFIXES;
  const beforeMap = flattenLayoutDump(before);
  const afterMap = flattenLayoutDump(after);
  const shiftedNodes: NodeBoundsDelta[] = [];
  const addedIds: string[] = [];
  const removedIds: string[] = [];
  let maxDeltaPx = 0;

  for (const [key, prev] of beforeMap) {
    if (shouldIgnoreOverlay(prev.id, prefixes)) continue;
    const next = afterMap.get(key);
    if (!next) {
      removedIds.push(prev.id);
      continue;
    }
    const delta = computeDelta(prev, next);
    if (delta) {
      if (delta.maxDelta > maxDeltaPx) maxDeltaPx = delta.maxDelta;
      if (delta.maxDelta > tol) {
        shiftedNodes.push(delta);
      }
    }
  }
  for (const [key, next] of afterMap) {
    if (shouldIgnoreOverlay(next.id, prefixes)) continue;
    if (!beforeMap.has(key)) {
      addedIds.push(next.id);
    }
  }
  return { shiftedNodes, maxDeltaPx, addedIds, removedIds };
}

export function assertInlineLayoutStable(before: VdpLayoutDump, after: VdpLayoutDump, opts: InlineStabilityOptions): LayoutDiffResult {
  const tol = opts.tolerancePx ?? 0.5;
  const prefixes = opts.ignoreIdPrefixes ?? DEFAULT_TRANSIENT_OVERLAY_PREFIXES;
  const beforeMap = flattenLayoutDump(before);
  const afterMap = flattenLayoutDump(after);

  const prevTarget = findNodeById(beforeMap, opts.targetId);
  const nextTarget = findNodeById(afterMap, opts.targetId);
  if (!prevTarget || !nextTarget) {
    throw new Error(`inline layout target "${opts.targetId}" missing (before=${prevTarget !== undefined}, after=${nextTarget !== undefined})`);
  }
  if (!prevTarget.bounds || !nextTarget.bounds) {
    throw new Error(`inline layout target "${opts.targetId}" lacks measured bounds`);
  }
  if (prevTarget.lineCount !== undefined && nextTarget.lineCount !== undefined && prevTarget.lineCount !== nextTarget.lineCount) {
    throw new Error(
      `inline layout target "${opts.targetId}" changed lineCount (${prevTarget.lineCount} -> ${nextTarget.lineCount}); non-wrapping edit violated`,
    );
  }

  const targetDelta = computeDelta(prevTarget, nextTarget);
  if (targetDelta) {
    const heightShifted = Math.abs(targetDelta.dy) > tol || Math.abs(targetDelta.dHeight) > tol;
    const widthShifted = opts.allowTargetWidthChange !== true && (Math.abs(targetDelta.dx) > tol || Math.abs(targetDelta.dWidth) > tol);
    if (heightShifted || widthShifted) {
      throw new Error(
        `inline layout target "${opts.targetId}" shifted during non-wrapping edit: Δ=(x:${targetDelta.dx}, y:${targetDelta.dy}, w:${targetDelta.dWidth}, h:${targetDelta.dHeight})`,
      );
    }
  }

  const diff = diffLayoutDumps(before, after, { tolerancePx: tol, ignoreIdPrefixes: prefixes });
  const unexpectedShifts = diff.shiftedNodes.filter((n) => {
    if (n.id === opts.targetId && opts.allowTargetWidthChange === true) {
      return Math.abs(n.dy) > tol || Math.abs(n.dHeight) > tol;
    }
    return true;
  });
  if (unexpectedShifts.length > 0) {
    const sample = unexpectedShifts
      .slice(0, 6)
      .map((s) => `${s.id}(dx=${s.dx},dy=${s.dy},dw=${s.dWidth},dh=${s.dHeight})`)
      .join(", ");
    throw new Error(`non-wrapping edit on "${opts.targetId}" shifted ${unexpectedShifts.length} node(s): ${sample}`);
  }
  return diff;
}

export interface BrokenImageIssue {
  readonly id: string;
  readonly surface: string;
  readonly reason: string;
}

export interface ClippingOverflowIssue {
  readonly childId: string;
  readonly clipperId: string;
  readonly surface: string;
  readonly overflowPx: number;
  readonly edge: "left" | "right" | "top" | "bottom";
  readonly childBounds: VdpUiBounds;
  readonly clipBounds: VdpUiBounds;
}

/** Finds any `role: "image"` nodes whose image failed (`imageError`) or lacks `naturalWidth > 0`. */
export function findBrokenImages(dump: VdpLayoutDump): BrokenImageIssue[] {
  const broken: BrokenImageIssue[] = [];
  const walk = (node: VdpLayoutNode, surface: string) => {
    if (node.role === "image") {
      if (node.imageError === true) {
        broken.push({ id: node.id, surface, reason: node.text ? `imageError=true: ${node.text}` : "imageError=true" });
      } else if (node.naturalWidth !== undefined && node.naturalWidth <= 0) {
        broken.push({ id: node.id, surface, reason: `naturalWidth=${node.naturalWidth}` });
      } else if (node.bounds !== undefined && node.bounds.width > 0 && node.bounds.height > 0 && node.naturalWidth === undefined) {
        broken.push({ id: node.id, surface, reason: "naturalWidth=undefined on mounted image bounds" });
      }
    }
    for (const child of node.children ?? []) {
      walk(child, surface);
    }
  };
  for (const surfaceRoot of dump.surfaces) {
    const surfaceName = surfaceRoot.surface ?? surfaceRoot.id.replace(/^view:/u, "");
    walk(surfaceRoot, surfaceName);
  }
  return broken;
}

/** Asserts every rendered image node in the layout dump loaded with `naturalWidth > 0`. */
export function assertImagesLoaded(dump: VdpLayoutDump): void {
  const broken = findBrokenImages(dump);
  if (broken.length > 0) {
    const detail = broken
      .slice(0, 8)
      .map((item) => `${item.surface}::${item.id}(${item.reason})`)
      .join(", ");
    throw new Error(`found ${broken.length} unloaded/broken image node(s): ${detail}`);
  }
}

/** Finds descendant nodes whose `bounds` extend beyond any enclosing `clipsChildren` ancestor bounds. */
function findClippingOverflows(
  dump: VdpLayoutDump,
  opts?: { readonly tolerancePx?: number | undefined; readonly ignoreIdPrefixes?: readonly string[] | undefined },
): ClippingOverflowIssue[] {
  const tol = opts?.tolerancePx ?? 2;
  const prefixes = opts?.ignoreIdPrefixes ?? DEFAULT_TRANSIENT_OVERLAY_PREFIXES;
  const issues: ClippingOverflowIssue[] = [];

  const checkAgainstClipper = (
    child: VdpLayoutNode,
    childBounds: VdpUiBounds,
    clipper: { readonly id: string; readonly bounds: VdpUiBounds },
    surface: string,
  ) => {
    const left = clipper.bounds.x - childBounds.x;
    const right = childBounds.x + childBounds.width - (clipper.bounds.x + clipper.bounds.width);
    const top = clipper.bounds.y - childBounds.y;
    const bottom = childBounds.y + childBounds.height - (clipper.bounds.y + clipper.bounds.height);
    const edges: readonly { readonly edge: ClippingOverflowIssue["edge"]; readonly px: number }[] = [
      { edge: "left", px: left },
      { edge: "right", px: right },
      { edge: "top", px: top },
      { edge: "bottom", px: bottom },
    ];
    for (const item of edges) {
      if (item.px > tol) {
        issues.push({
          childId: child.id,
          clipperId: clipper.id,
          surface,
          overflowPx: Math.round(item.px * 100) / 100,
          edge: item.edge,
          childBounds,
          clipBounds: clipper.bounds,
        });
        return;
      }
    }
  };

  const walk = (node: VdpLayoutNode, surface: string, clippers: readonly { readonly id: string; readonly bounds: VdpUiBounds }[]) => {
    if (!shouldIgnoreOverlay(node.id, prefixes) && node.bounds !== undefined && node.bounds.width > 0 && node.bounds.height > 0) {
      for (const clipper of clippers) {
        checkAgainstClipper(node, node.bounds, clipper, surface);
      }
    }
    const nextClippers =
      node.clipsChildren === true && node.bounds !== undefined && node.bounds.width > 0 && node.bounds.height > 0
        ? [...clippers, { id: node.id, bounds: node.bounds }]
        : clippers;
    for (const child of node.children ?? []) {
      walk(child, surface, nextClippers);
    }
  };

  for (const surfaceRoot of dump.surfaces) {
    const surfaceName = surfaceRoot.surface ?? surfaceRoot.id.replace(/^view:/u, "");
    walk(surfaceRoot, surfaceName, []);
  }
  return issues;
}

/** Asserts no descendant node protrudes beyond an enclosing clipping container's bounds. */
export function assertNoClippingOverflow(
  dump: VdpLayoutDump,
  opts?: { readonly tolerancePx?: number | undefined; readonly ignoreIdPrefixes?: readonly string[] | undefined },
): void {
  const issues = findClippingOverflows(dump, opts);
  if (issues.length > 0) {
    const detail = issues
      .slice(0, 8)
      .map((item) => `${item.surface}::${item.childId} > ${item.clipperId} (${item.edge} +${item.overflowPx}px)`)
      .join(", ");
    throw new Error(`detected ${issues.length} clipping overflow violation(s): ${detail}`);
  }
}

const CONTROL_ROLES = new Set(["button", "menuitem", "tab", "link", "checkbox", "switch", "radio", "option", "menuitemcheckbox", "menuitemradio"]);
const DUPLICATE_GLYPH_PREFIX_RE = /^([+×✕✖−•✓✔▸▾►▼])\s+\1(?:\s|$|[^\d])/u;
const DOC_TABLE_CHILD_PREFIXES = [
  "doc-table-header-",
  "doc-table-resize-",
  "doc-table-align-",
  "doc-table-ins-col-",
  "doc-table-col-",
  "doc-table-del-col-",
  "doc-table-cell-",
  "doc-table-ins-row-",
  "doc-table-row-",
  "doc-table-del-row-",
  "doc-table-add-row-",
  "doc-table-add-col-",
] as const;
const DOC_TABLE_CELL_MENU_PREFIXES = ["doc-table-cell-align-", "doc-table-cell-ins-col-", "doc-table-cell-del-col-"] as const;

function surfaceNameOf(surfaceRoot: VdpLayoutNode): string {
  return surfaceRoot.surface ?? surfaceRoot.id.replace(/^view:/u, "");
}

function isControlNode(node: VdpLayoutNode): boolean {
  const role = node.role.toLowerCase();
  return CONTROL_ROLES.has(role) || (node.pressable && role !== "textbox");
}

function isCodeSnippetNode(node: VdpLayoutNode): boolean {
  const role = node.role.toLowerCase();
  return role === "code" || node.id === "code-block" || node.id.startsWith("code-block-") || node.id.startsWith("doc-code-") || node.id.startsWith("doc-math-");
}

function stripMarkdownCodeSnippets(raw: string): string {
  return raw.replace(/```[\s\S]*?```/gu, " ").replace(/`[^`\n]*`/gu, " ");
}

function findDuplicateGlyphPrefixMatch(node: VdpLayoutNode): string | undefined {
  if (node.text === undefined) return undefined;
  const control = isControlNode(node);
  if (!control && isCodeSnippetNode(node)) return undefined;

  const role = node.role.toLowerCase();
  const candidate = !control && role === "textbox" ? stripMarkdownCodeSnippets(node.text) : node.text;
  for (const rawLine of candidate.split(/\r?\n/u)) {
    const trimmed = rawLine.trim();
    if (!trimmed) continue;
    if (!control && /^`[^`]+`$/u.test(trimmed)) continue;
    if (DUPLICATE_GLYPH_PREFIX_RE.test(trimmed)) {
      return trimmed;
    }
  }
  return undefined;
}

/** Rejects visible UI text matching repeated symbol prefixes such as `+ +` or `× ×`. */
export function assertNoDuplicateGlyphPrefix(dump: VdpLayoutDump, opts?: { readonly ignoreIdPrefixes?: readonly string[] | undefined }): void {
  const prefixes = opts?.ignoreIdPrefixes ?? DEFAULT_TRANSIENT_OVERLAY_PREFIXES;
  const hits: string[] = [];

  const walk = (node: VdpLayoutNode, surface: string) => {
    if (!shouldIgnoreOverlay(node.id, prefixes)) {
      const matched = findDuplicateGlyphPrefixMatch(node);
      if (matched !== undefined) {
        hits.push(`${surface}::${node.id}(role=${node.role}, text=${JSON.stringify(matched.slice(0, 48))})`);
      }
    }
    for (const child of node.children ?? []) {
      walk(child, surface);
    }
  };

  for (const surfaceRoot of dump.surfaces) {
    walk(surfaceRoot, surfaceNameOf(surfaceRoot));
  }
  if (hits.length > 0) {
    throw new Error(`detected ${hits.length} duplicate glyph prefix label(s): ${hits.slice(0, 8).join(", ")}`);
  }
}

export interface TableFillOptions {
  readonly minRatio?: number | undefined;
  readonly tableIdPrefix?: string | undefined;
  readonly containerId?: string | undefined;
}

function isDocTableRootId(id: string, prefix: string): boolean {
  if (!id.startsWith(prefix)) return false;
  if (prefix === "doc-table-") {
    return !DOC_TABLE_CHILD_PREFIXES.some((childPrefix) => id.startsWith(childPrefix));
  }
  return true;
}

function horizontallyEncloses(container: VdpUiBounds, child: VdpUiBounds): boolean {
  return container.width >= child.width - 2 && container.x <= child.x + 2 && container.x + container.width >= child.x + child.width - 2;
}

/** Asserts rendered `doc-table-*` nodes span at least `minRatio` (default 0.9) of their enclosing container width. */
export function assertTableFillsContainer(dump: VdpLayoutDump, opts?: TableFillOptions): void {
  const minRatio = opts?.minRatio ?? 0.9;
  const tableIdPrefix = opts?.tableIdPrefix ?? "doc-table-";
  const violations: string[] = [];

  for (const surfaceRoot of dump.surfaces) {
    const surface = surfaceNameOf(surfaceRoot);
    const allNodes: { readonly node: VdpLayoutNode; readonly ancestors: readonly VdpLayoutNode[] }[] = [];

    const collect = (node: VdpLayoutNode, ancestors: readonly VdpLayoutNode[]) => {
      allNodes.push({ node, ancestors });
      const nextAncestors = [...ancestors, node];
      for (const child of node.children ?? []) {
        collect(child, nextAncestors);
      }
    };
    collect(surfaceRoot, []);

    const findContainerFor = (tableNode: VdpLayoutNode, ancestors: readonly VdpLayoutNode[]): VdpLayoutNode | undefined => {
      const tableBounds = tableNode.bounds;
      if (!tableBounds) return undefined;
      if (opts?.containerId !== undefined) {
        return allNodes.find((entry) => entry.node.id === opts.containerId && entry.node.bounds !== undefined && entry.node.bounds.width > 0)?.node;
      }

      for (let i = ancestors.length - 1; i >= 0; i -= 1) {
        const anc = ancestors[i]!;
        const role = anc.role.toLowerCase();
        if (role !== "surface" && role !== "root" && anc.bounds !== undefined && anc.bounds.width > 0) {
          return anc;
        }
      }

      const blockId = tableNode.id.slice(tableIdPrefix.length);
      if (blockId) {
        const pairedBlock = allNodes.find(
          (entry) => entry.node.id === `doc-block-${blockId}` && entry.node.bounds !== undefined && entry.node.bounds.width > 0,
        )?.node;
        if (pairedBlock) return pairedBlock;
      }

      const enclosingContainers = allNodes
        .map((entry) => entry.node)
        .filter((candidate) => {
          if (candidate.id === tableNode.id || !candidate.bounds || candidate.bounds.width <= 0) return false;
          const role = candidate.role.toLowerCase();
          if (role === "surface" || role === "root") return false;
          return horizontallyEncloses(candidate.bounds, tableBounds);
        })
        .toSorted((a, b) => a.bounds!.width - b.bounds!.width);
      if (enclosingContainers.length > 0) {
        return enclosingContainers[0];
      }

      return ancestors.find((anc) => anc.bounds !== undefined && anc.bounds.width > 0);
    };

    for (const { node, ancestors } of allNodes) {
      if (!isDocTableRootId(node.id, tableIdPrefix)) continue;
      if (!node.bounds || node.bounds.width <= 0 || node.bounds.height <= 0) continue;
      const container = findContainerFor(node, ancestors);
      if (!container?.bounds || container.bounds.width <= 0) continue;
      const ratio = node.bounds.width / container.bounds.width;
      if (ratio < minRatio) {
        violations.push(
          `${surface}::${node.id} width=${node.bounds.width}px < ${Math.round(minRatio * 100)}% of ${container.id}(${container.bounds.width}px) [${(ratio * 100).toFixed(1)}%]`,
        );
      }
    }
  }

  if (violations.length > 0) {
    throw new Error(`detected ${violations.length} undersized doc table(s): ${violations.slice(0, 6).join(", ")}`);
  }
}

function hasVisibleNodeText(node: VdpLayoutNode): boolean {
  if (node.text !== undefined && node.text.trim().length > 0) return true;
  for (const child of node.children ?? []) {
    if (hasVisibleNodeText(child)) return true;
  }
  return false;
}

/** Asserts fixture table cells matching `testIdPrefix` (default `doc-table-cell-`) render non-empty visible text. */
export function assertNoBlankFixtureCells(dump: VdpLayoutDump, testIdPrefix = "doc-table-cell-"): void {
  const blanks: string[] = [];

  for (const surfaceRoot of dump.surfaces) {
    const surface = surfaceNameOf(surfaceRoot);
    const byId = new Map<string, VdpLayoutNode>();
    const allNodes: VdpLayoutNode[] = [];

    const collect = (node: VdpLayoutNode) => {
      allNodes.push(node);
      if (!byId.has(node.id)) byId.set(node.id, node);
      for (const child of node.children ?? []) {
        collect(child);
      }
    };
    collect(surfaceRoot);

    for (const node of allNodes) {
      if (!node.id.startsWith(testIdPrefix)) continue;
      if (testIdPrefix.startsWith("doc-table-cell-") && DOC_TABLE_CELL_MENU_PREFIXES.some((p) => node.id.startsWith(p))) {
        continue;
      }
      if (node.bounds !== undefined && (node.bounds.width <= 0 || node.bounds.height <= 0)) {
        continue;
      }
      if (hasVisibleNodeText(node)) continue;
      if (node.id.startsWith("doc-table-cell-") && !node.id.startsWith("doc-table-cell-input-")) {
        const pairedInput = byId.get(`doc-table-cell-input-${node.id.slice("doc-table-cell-".length)}`);
        if (pairedInput !== undefined && hasVisibleNodeText(pairedInput)) {
          continue;
        }
      }
      blanks.push(`${surface}::${node.id}`);
    }
  }

  if (blanks.length > 0) {
    throw new Error(`detected ${blanks.length} blank fixture table cell(s): ${blanks.slice(0, 8).join(", ")}`);
  }
}

export interface SurfaceContrastOptions {
  readonly idPrefixes?: readonly string[] | undefined;
  readonly maxDarkLuminanceInLight?: number | undefined;
  readonly minLightLuminanceInDark?: number | undefined;
  readonly minContrastRatio?: number | undefined;
}

interface ParsedRgba {
  readonly r: number;
  readonly g: number;
  readonly b: number;
  readonly a: number;
}

function parseCssColor(raw: string): ParsedRgba | undefined {
  const s = raw.trim().toLowerCase();
  if (s.startsWith("#")) {
    const hex = s.slice(1);
    if (/^[0-9a-f]{3,4}$/u.test(hex)) {
      const r = Number.parseInt(hex[0]! + hex[0]!, 16);
      const g = Number.parseInt(hex[1]! + hex[1]!, 16);
      const b = Number.parseInt(hex[2]! + hex[2]!, 16);
      const a = hex.length === 4 ? Number.parseInt(hex[3]! + hex[3]!, 16) / 255 : 1;
      return { r, g, b, a };
    }
    if (/^[0-9a-f]{6}$/u.test(hex) || /^[0-9a-f]{8}$/u.test(hex)) {
      const r = Number.parseInt(hex.slice(0, 2), 16);
      const g = Number.parseInt(hex.slice(2, 4), 16);
      const b = Number.parseInt(hex.slice(4, 6), 16);
      const a = hex.length === 8 ? Number.parseInt(hex.slice(6, 8), 16) / 255 : 1;
      return { r, g, b, a };
    }
    return undefined;
  }
  const m = /^rgba?\(\s*([0-9.]+)\s*[,\s]\s*([0-9.]+)\s*[,\s]\s*([0-9.]+)(?:\s*[,/]\s*([0-9.]+%?))?\s*\)$/u.exec(s);
  if (!m) return undefined;
  const r = Math.min(255, Math.max(0, Number(m[1])));
  const g = Math.min(255, Math.max(0, Number(m[2])));
  const b = Math.min(255, Math.max(0, Number(m[3])));
  let a = 1;
  if (m[4] !== undefined) {
    a = m[4].endsWith("%") ? Number(m[4].slice(0, -1)) / 100 : Number(m[4]);
  }
  if (!Number.isFinite(r) || !Number.isFinite(g) || !Number.isFinite(b) || !Number.isFinite(a)) return undefined;
  return { r, g, b, a: Math.min(1, Math.max(0, a)) };
}

function relativeLuminance(rgb: ParsedRgba): number {
  const channel = (v: number): number => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * channel(rgb.r) + 0.7152 * channel(rgb.g) + 0.0722 * channel(rgb.b);
}

function contrastRatio(l1: number, l2: number): number {
  const hi = Math.max(l1, l2);
  const lo = Math.min(l1, l2);
  return (hi + 0.05) / (lo + 0.05);
}

const DEFAULT_CONTRAST_ID_PREFIXES = ["code-block", "doc-code-"] as const;

/** Sanity-checks light/dark surface background and contrast when style colors are present in `VdpLayoutDump` (e.g. native `VvCodeBlock`). */
export function assertSurfaceContrast(dump: VdpLayoutDump, opts?: SurfaceContrastOptions): void {
  const prefixes = opts?.idPrefixes ?? DEFAULT_CONTRAST_ID_PREFIXES;
  const maxDarkInLight = opts?.maxDarkLuminanceInLight ?? 0.15;
  const minLightInDark = opts?.minLightLuminanceInDark ?? 0.65;
  const minRatio = opts?.minContrastRatio ?? 3.0;
  const issues: string[] = [];

  const matchesTarget = (node: VdpLayoutNode): boolean =>
    node.role.toLowerCase() === "code" || prefixes.some((prefix) => node.id === prefix || node.id.startsWith(prefix));

  const walk = (node: VdpLayoutNode, surface: string) => {
    if (matchesTarget(node)) {
      const rawBg = node.backgroundColor ?? node.style?.backgroundColor;
      const bg = rawBg !== undefined ? parseCssColor(rawBg) : undefined;
      if (bg !== undefined && bg.a >= 0.1) {
        const bgLum = relativeLuminance(bg);
        if (!dump.themeDark && bgLum < maxDarkInLight) {
          issues.push(`${surface}::${node.id} near-black background ${rawBg} (L=${bgLum.toFixed(3)}) in light theme`);
        } else if (dump.themeDark && bgLum > minLightInDark) {
          issues.push(`${surface}::${node.id} near-white background ${rawBg} (L=${bgLum.toFixed(3)}) in dark theme`);
        }

        const rawFg = node.color ?? node.style?.color;
        const fg = rawFg !== undefined ? parseCssColor(rawFg) : undefined;
        if (fg !== undefined && fg.a >= 0.1) {
          const ratio = contrastRatio(bgLum, relativeLuminance(fg));
          if (ratio < minRatio) {
            issues.push(`${surface}::${node.id} low contrast ${ratio.toFixed(2)}:1 (fg=${rawFg}, bg=${rawBg})`);
          }
        }
      }
    }
    for (const child of node.children ?? []) {
      walk(child, surface);
    }
  };

  for (const surfaceRoot of dump.surfaces) {
    walk(surfaceRoot, surfaceNameOf(surfaceRoot));
  }

  if (issues.length > 0) {
    throw new Error(`detected ${issues.length} surface contrast violation(s): ${issues.slice(0, 6).join(", ")}`);
  }
}
