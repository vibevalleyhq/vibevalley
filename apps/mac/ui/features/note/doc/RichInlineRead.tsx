import { computed, Text, View, type JSX, type PressEvent, type TextLayoutLine, type ViewRef } from "nsh";

import type { Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";
import { issueId, noteId } from "@vibevalley/protocol/schema";

import { resolveIssueRef } from "./docOps";
import { markdownToRichNodes, type VvRefAttrs } from "./richInlineCodec";

/**
 * The classes of a text block's parts. The editor (`RichInlineField`) and the read view below both draw
 * from them, so a block keeps its layout when it swaps one for the other.
 */
export const RICH_INLINE_CONTENT_CLASS = "px-0 py-0";
export const RICH_INLINE_TEXT_CLASS = "w-full min-w-0 text-sm leading-6 text-ink";
export const RICH_INLINE_REF_CLASS = "rounded-sm bg-side px-1 text-xs font-medium text-ink underline";
export const RICH_INLINE_MARK_CLASSES = {
  bold: "font-bold",
  italic: "italic",
  strike: "line-through",
  code: "rounded-xs border border-line/70 bg-side px-1 py-px font-mono text-xs text-ink",
  link: "text-accent underline",
} as const;

/** Shared with the editor's view of a reference: change both together. */
export function vvRefDisplay(attrs: Partial<VvRefAttrs>, notes: readonly Note[], issues: readonly Issue[]): string {
  const refId = attrs.id ?? "";
  const customLabel = typeof attrs.label === "string" && attrs.label.length > 0 ? attrs.label : undefined;
  const prefix = attrs.embed === true ? "! " : "";
  if (attrs.kind === "note") {
    const note = notes.find((n) => n.id === refId);
    return `${prefix}${note?.title ?? customLabel ?? refId}`;
  }
  const issue = resolveIssueRef(issues, refId);
  return issue ? `${prefix}#${issue.number} ${issue.title}` : `${prefix}${customLabel ?? `#${refId}`}`;
}

export function openVvRef(
  attrs: Partial<VvRefAttrs>,
  issues: readonly Issue[],
  onOpenNote: ((id: NoteId) => void) | undefined,
  onOpenIssue: ((id: IssueId) => void) | undefined,
): void {
  const refId = attrs.id ?? "";
  if (attrs.kind === "note") {
    onOpenNote?.(noteId(refId));
    return;
  }
  const issue = resolveIssueRef(issues, refId);
  if (issue) onOpenIssue?.(issue.id);
  else if (attrs.kind === "issue") onOpenIssue?.(issueId(refId));
}

/** `text` is what is drawn; a reference counts as one caret position in the editor. */
export interface RichInlineReadSegment {
  readonly text: string;
  readonly class: string;
  readonly ref?: Partial<VvRefAttrs> | undefined;
}

const MARKUP_CHAR_RE = /[*`~[#]/u;

function markClass(type: string): string {
  switch (type) {
    case "bold":
      return RICH_INLINE_MARK_CLASSES.bold;
    case "italic":
      return RICH_INLINE_MARK_CLASSES.italic;
    case "strike":
      return RICH_INLINE_MARK_CLASSES.strike;
    case "code":
      return RICH_INLINE_MARK_CLASSES.code;
    case "link":
      return RICH_INLINE_MARK_CLASSES.link;
    default:
      return "";
  }
}

export function richInlineReadSegments(markdown: string, displayOf: (attrs: Partial<VvRefAttrs>) => string): readonly RichInlineReadSegment[] {
  if (markdown.length === 0) return [];
  if (!MARKUP_CHAR_RE.test(markdown)) return [{ text: markdown, class: "" }];
  const out: RichInlineReadSegment[] = [];
  for (const node of markdownToRichNodes(markdown)) {
    const marks = (node.marks ?? []).map((m) => markClass(m.type)).filter((c) => c.length > 0);
    if (node.type === "hardBreak") {
      out.push({ text: "\n", class: "" });
    } else if (node.type === "vvRef") {
      const attrs: Partial<VvRefAttrs> = node.attrs ?? {};
      out.push({ text: displayOf(attrs), class: [RICH_INLINE_REF_CLASS, ...marks].join(" "), ref: attrs });
    } else if (node.type === "text" && node.text) {
      out.push({ text: node.text, class: marks.join(" ") });
    }
  }
  return out;
}

function isWideChar(ch: string): boolean {
  const code = ch.codePointAt(0) ?? 0;
  return (
    code >= 0x1100 &&
    (code <= 0x115f ||
      (code >= 0x2e80 && code <= 0xa4cf) ||
      (code >= 0xac00 && code <= 0xd7a3) ||
      (code >= 0xf900 && code <= 0xfaff) ||
      (code >= 0xfe30 && code <= 0xfe4f) ||
      (code >= 0xff00 && code <= 0xff60) ||
      (code >= 0xffe0 && code <= 0xffe6))
  );
}

const NARROW_CHARS = " iljtfrI.,:;'|!()[]`";
const BROAD_CHARS = "mwMW@%";

/** A character's width in x-heights, roughly: a layout line reports its font's metrics, not where its glyphs sit. */
function charWidth(ch: string): number {
  if (isWideChar(ch)) return 2;
  if (NARROW_CHARS.includes(ch)) return 0.55;
  if (BROAD_CHARS.includes(ch)) return 1.5;
  return ch >= "A" && ch <= "Z" ? 1.25 : 1;
}

/** The character boundary of `line` nearest to `x` points from its start. */
function boundaryAtX(line: string, x: number, xHeight: number): number {
  if (x <= 0 || xHeight <= 0) return 0;
  let walked = 0;
  let index = 0;
  for (const ch of line) {
    const width = charWidth(ch) * xHeight;
    if (walked + width / 2 >= x) return index;
    walked += width;
    index += ch.length;
  }
  return line.length;
}

// A layout line marks the spans that are views of their own (a pressable reference) with this character.
const SPAN_MARKER_RE = /\uFFFC/gu;

/**
 * The caret offset (the unit of `FocusRequest.caret`) a press at `point` of the read view lands on. The
 * line is exact, from the text's own layout; the place in the line is an estimate from the characters'
 * usual widths, good for left-aligned text.
 */
export function caretOffsetAtPoint(
  segments: readonly RichInlineReadSegment[],
  lines: readonly TextLayoutLine[],
  point: { readonly x: number; readonly y: number },
): number | undefined {
  if (lines.length === 0) return undefined;
  const drawn = segments.map((s) => s.text).join("");
  let drawnOffset = drawn.length;
  let cursor = 0;
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (line === undefined) continue;
    const text = line.text.replace(SPAN_MARKER_RE, "");
    const found = drawn.indexOf(text, cursor);
    const start = found === -1 ? cursor : found;
    if (point.y < line.bounds.origin.y + line.bounds.size.height || i === lines.length - 1) {
      drawnOffset = start + boundaryAtX(text, point.x - line.bounds.origin.x, line.xHeight);
      break;
    }
    cursor = start + text.length;
  }
  let caret = 0;
  let remaining = drawnOffset;
  for (const seg of segments) {
    const len = seg.text.length;
    if (remaining <= len) {
      if (seg.ref === undefined) return caret + remaining;
      return caret + (remaining * 2 >= len ? 1 : 0);
    }
    remaining -= len;
    caret += seg.ref === undefined ? len : 1;
  }
  return caret;
}

export function RichInlineRead(props: {
  readonly testID: string;
  readonly accessibilityLabel?: string | undefined;
  readonly value: string;
  readonly placeholder?: string | undefined;
  readonly notes?: readonly Note[] | undefined;
  readonly issues?: readonly Issue[] | undefined;
  readonly class?: string | undefined;
  readonly contentClass?: string | undefined;
  readonly textClass?: string | undefined;
  readonly hostRef?: ((el: ViewRef) => void) | undefined;
  /** Drawn over the text, in the view's box: nothing that takes presses. */
  readonly overlay?: JSX.Element;
  readonly onPressText: (caret: "end" | number) => void;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
}) {
  const segments = computed(() => richInlineReadSegments(props.value, (attrs) => vvRefDisplay(attrs, props.notes ?? [], props.issues ?? [])));
  let lines: readonly TextLayoutLine[] = [];
  let refPressed = false;

  const handlePress = (e: PressEvent) => {
    if (refPressed) return;
    // A keyboard or assistive press has no place in the text.
    if (e.clickCount === 0) {
      props.onPressText("end");
      return;
    }
    // The estimate measures from the line's left edge: centered and right-aligned text gets the caret at its end.
    const leftAligned = !/\btext-(?:center|right)\b/u.test(props.textClass ?? "");
    props.onPressText((leftAligned ? caretOffsetAtPoint(segments(), lines, e.position) : undefined) ?? "end");
  };

  return (
    <View
      ref={(el) => props.hostRef?.(el)}
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel ?? props.placeholder}
      onPress={handlePress}
      class={`relative cursor-text ${props.class ?? "w-full min-w-0"} ${props.contentClass ?? RICH_INLINE_CONTENT_CLASS}`}
    >
      <Text
        class={props.textClass ?? RICH_INLINE_TEXT_CLASS}
        onTextLayout={(e) => {
          lines = e.lines;
        }}
      >
        <If when={props.value.length > 0} else={<Text class="text-faint">{props.placeholder || "​"}</Text>}>
          <Each of={segments()} key={(_, idx) => String(idx)}>
            {(seg) => (
              <If when={seg().ref} else={<Text class={seg().class}>{seg().text}</Text>}>
                {(ref) => (
                  <Text
                    testID={`doc-inline-${ref().kind === "note" ? "note" : "issue"}-${ref().id ?? ""}`}
                    class={seg().class}
                    onPress={() => {
                      // The paragraph around the reference hears the same press: it must not start editing.
                      refPressed = true;
                      queueMicrotask(() => {
                        refPressed = false;
                      });
                      openVvRef(ref(), props.issues ?? [], props.onOpenNote, props.onOpenIssue);
                    }}
                  >
                    {seg().text}
                  </Text>
                )}
              </If>
            )}
          </Each>
        </If>
      </Text>
      {props.overlay}
    </View>
  );
}
