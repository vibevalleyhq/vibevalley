import { computed, Text, untracked, View, type PressEvent } from "nsh";

import { ISSUE_STATUS_TONES, type Issue, type IssueId, type Note, type NoteId } from "@vibevalley/protocol";
import { issueId, noteId } from "@vibevalley/protocol/schema";

import { Icon } from "../../../design/Icon";
import { Pressable } from "../../../design/layout";
import { Dot } from "../../../design/Tag";
import type { VvInlineMark } from "../../../infra/rich";
import { estimateInlineRichTextOffset, type InlineSegment, resolveIssueRef } from "./docOps";
import { parseDocInlineSpans } from "./richInlineCodec";
import { RICH_INLINE_MARK_CLASSES } from "./RichInlineRead";

type InlineDisplayItem =
  | { readonly kind: "text"; readonly value: string }
  | { readonly kind: "pill"; readonly segment: Exclude<InlineSegment, { readonly kind: "text" }>; readonly trailingPunct: string };

type InlineRenderedItem =
  | { readonly kind: "text"; readonly value: string; readonly marks: readonly VvInlineMark[] }
  | {
      readonly kind: "pill";
      readonly segment: Exclude<InlineSegment, { readonly kind: "text" }>;
      readonly marks: readonly VvInlineMark[];
      readonly trailingPunct: string;
    };

const ENTITY_REF_PILL_CLASS =
  "min-w-0 max-w-full flex-row items-center gap-1 overflow-hidden rounded-sm border border-line bg-side px-1.5 py-px hover:border-faint hover:bg-hover";
const ENTITY_REF_TEXT_CLASS = "min-w-0 truncate text-xs font-medium text-ink";

const TRAILING_PUNCT_RE = /^([，。、；：！？,.!?;:)\]）】」』》"”’]+)/u;

/** Attaches immediate trailing punctuation to link pills so punctuation never wraps to an orphan line. */
export function groupInlineDisplayRuns(segments: readonly InlineSegment[]): readonly InlineDisplayItem[] {
  const out: InlineDisplayItem[] = [];
  for (let i = 0; i < segments.length; i++) {
    const seg = segments[i];
    if (seg === undefined) continue;
    if (seg.kind === "text") {
      if (seg.value.length > 0) out.push({ kind: "text", value: seg.value });
      continue;
    }
    let trailingPunct = "";
    const next = segments[i + 1];
    if (next !== undefined && next.kind === "text") {
      const m = TRAILING_PUNCT_RE.exec(next.value);
      if (m?.[1] !== undefined && m[1].length > 0) {
        trailingPunct = m[1];
        const rest = next.value.slice(m[1].length);
        out.push({ kind: "pill", segment: seg, trailingPunct });
        if (rest.length > 0) out.push({ kind: "text", value: rest });
        i += 1;
        continue;
      }
    }
    out.push({ kind: "pill", segment: seg, trailingPunct: "" });
  }
  return out;
}

/** Parses inline text through Rust `VvCore.parseInlineSpans` (with headless fallback) and attaches trailing punctuation to pills. */
export function buildInlineRenderedItems(text: string): readonly InlineRenderedItem[] {
  if (!text) return [];
  const raw: InlineRenderedItem[] = [];
  for (const span of parseDocInlineSpans(text)) {
    if (span.kind === "hardBreak") {
      raw.push({ kind: "text", value: "\n", marks: [] });
      continue;
    }
    if (span.kind === "ref" && span.target != null) {
      const t = span.target;
      if (t.kind === "note") {
        raw.push({ kind: "pill", segment: { kind: "note", id: t.id, label: t.label || t.id, embed: t.embed }, marks: span.marks, trailingPunct: "" });
      } else if (t.kind === "issue") {
        raw.push({ kind: "pill", segment: { kind: "issue", id: t.id, label: t.label || `#${t.id}`, embed: t.embed }, marks: span.marks, trailingPunct: "" });
      } else if (t.kind === "issueNumber") {
        raw.push({ kind: "pill", segment: { kind: "issueNumber", number: Number.parseInt(t.id, 10) }, marks: span.marks, trailingPunct: "" });
      } else {
        raw.push({ kind: "text", value: t.raw, marks: span.marks });
      }
      continue;
    }
    if (span.kind === "text" && typeof span.text === "string" && span.text.length > 0) {
      raw.push({ kind: "text", value: span.text, marks: span.marks });
    }
  }

  const out: InlineRenderedItem[] = [];
  for (let i = 0; i < raw.length; i++) {
    const item = raw[i];
    if (item === undefined) continue;
    if (item.kind === "text") {
      out.push(item);
      continue;
    }
    const next = raw[i + 1];
    if (next !== undefined && next.kind === "text" && next.marks.length === 0) {
      const m = TRAILING_PUNCT_RE.exec(next.value);
      if (m?.[1] !== undefined && m[1].length > 0) {
        const rest = next.value.slice(m[1].length);
        out.push({ ...item, trailingPunct: m[1] });
        if (rest.length > 0) out.push({ kind: "text", value: rest, marks: [] });
        i += 1;
        continue;
      }
    }
    out.push(item);
  }
  return out;
}

interface InlineRichTextProps {
  readonly text: string;
  readonly placeholder?: string | undefined;
  readonly textClass?: string | undefined;
  readonly toneClass?: string | undefined;
  readonly containerClass?: string | undefined;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onPressText?: ((estimatedCaret?: number) => void) | undefined;
  readonly testID?: string | undefined;
}

function spanMarksClass(marks: readonly VvInlineMark[], baseSizeClass: string, toneClass: string): string {
  const classes: string[] = [];
  let hasCode = false;
  let hasLink = false;
  let hasStrike = false;
  for (const m of marks) {
    if (m.kind === "code") {
      hasCode = true;
      classes.push(RICH_INLINE_MARK_CLASSES.code);
    } else if (m.kind === "link") {
      hasLink = true;
      classes.push(RICH_INLINE_MARK_CLASSES.link);
    } else if (m.kind === "bold") {
      classes.push(RICH_INLINE_MARK_CLASSES.bold);
    } else if (m.kind === "italic") {
      classes.push(RICH_INLINE_MARK_CLASSES.italic);
    } else if (m.kind === "strike") {
      hasStrike = true;
      classes.push(RICH_INLINE_MARK_CLASSES.strike);
    }
  }
  if (hasCode) {
    return ["mx-0.5 leading-5", ...classes].join(" ");
  }
  const resolvedTone = hasLink ? "" : hasStrike ? "text-muted" : toneClass;
  return ["leading-6", resolvedTone, baseSizeClass, ...classes].filter(Boolean).join(" ");
}

export function InlineRichText(props: InlineRichTextProps) {
  const items = computed(() => buildInlineRenderedItems(props.text));
  const notesById = computed(() => new Map(props.notes.map((n) => [n.id, n])));
  const noteTitlesByRawId = computed(() => new Map<string, string>(props.notes.map((n) => [String(n.id), n.title])));
  let lastWidth = 620;

  const handlePressContainer = (e?: PressEvent) => {
    if (!props.onPressText) return;
    if (!e) {
      props.onPressText(undefined);
      return;
    }
    const textSnap = untracked(() => props.text);
    const titlesSnap = untracked(noteTitlesByRawId);
    const offset = estimateInlineRichTextOffset(textSnap, e.position.x, e.position.y, lastWidth, titlesSnap, 24);
    props.onPressText(offset);
  };

  return (
    <If
      when={props.text.length > 0}
      else={
        <Pressable
          role="button"
          testID={props.testID}
          text={() => props.text}
          onLayout={(e) => {
            if (e.bounds.size.width > 0) lastWidth = e.bounds.size.width;
          }}
          onPress={props.onPressText ? () => props.onPressText?.(0) : undefined}
          class="min-h-6 w-full justify-center px-1"
        >
          <Text class={`leading-6 text-faint ${props.textClass ?? "text-sm"}`}>{props.placeholder ?? ""}</Text>
        </Pressable>
      }
    >
      <Pressable
        role={props.onPressText ? "button" : "text"}
        testID={props.testID}
        text={() => props.text}
        onLayout={(e) => {
          if (e.bounds.size.width > 0) lastWidth = e.bounds.size.width;
        }}
        onPress={props.onPressText ? (e) => handlePressContainer(e) : undefined}
        class={`min-h-6 w-full flex-row flex-wrap items-center gap-y-0.5 ${props.containerClass ?? "px-1"}`}
      >
        <Each of={items()} key={(_, idx) => String(idx)}>
          {(item) => (
            <If
              when={item().kind === "text"}
              else={
                <If when={item().kind === "pill" ? item() : undefined}>
                  {(pillItem) => {
                    const seg = () => {
                      const r = pillItem();
                      return r.kind === "pill" ? r.segment : undefined;
                    };
                    const punct = () => {
                      const r = pillItem();
                      return r.kind === "pill" ? r.trailingPunct : "";
                    };
                    return (
                      <View class="max-w-full flex-row items-center">
                        <If
                          when={seg()?.kind === "note"}
                          else={
                            <If when={seg()?.kind === "issue" || seg()?.kind === "issueNumber"}>
                              <View
                                role="button"
                                testID={(() => {
                                  const s = seg();
                                  if (!s) return undefined;
                                  if (s.kind === "issue") return `doc-inline-issue-${s.id}`;
                                  if (s.kind === "issueNumber") return `doc-inline-issue-${s.number}`;
                                  return undefined;
                                })()}
                                onPress={() => {
                                  const s = seg();
                                  if (!s) return;
                                  const raw = s.kind === "issue" ? s.id : s.kind === "issueNumber" ? String(s.number) : "";
                                  const found = resolveIssueRef(props.issues, raw);
                                  if (found) props.onOpenIssue(found.id);
                                  else if (s.kind === "issue") props.onOpenIssue(issueId(s.id));
                                }}
                                class={ENTITY_REF_PILL_CLASS}
                              >
                                <If
                                  when={(() => {
                                    const s = seg();
                                    if (!s) return undefined;
                                    const raw = s.kind === "issue" ? s.id : s.kind === "issueNumber" ? String(s.number) : "";
                                    return resolveIssueRef(props.issues, raw);
                                  })()}
                                  else={<Icon name="issues" size={11} tone="accent" />}
                                >
                                  {(found) => <Dot tone={ISSUE_STATUS_TONES[found().status]} size={8} ring={false} />}
                                </If>
                                <Text class={ENTITY_REF_TEXT_CLASS}>
                                  {(() => {
                                    const s = seg();
                                    if (!s) return "";
                                    if (s.kind === "issueNumber") {
                                      const found = resolveIssueRef(props.issues, String(s.number));
                                      return found ? `#${found.number}` : `#${s.number}`;
                                    }
                                    if (s.kind === "issue") {
                                      const found = resolveIssueRef(props.issues, s.id);
                                      return found ? `#${found.number}` : s.label;
                                    }
                                    return "";
                                  })()}
                                </Text>
                              </View>
                            </If>
                          }
                        >
                          <View
                            role="button"
                            testID={(() => {
                              const s = seg();
                              return s?.kind === "note" ? `doc-inline-note-${s.id}` : undefined;
                            })()}
                            onPress={() => {
                              const s = seg();
                              if (s?.kind === "note") props.onOpenNote(noteId(s.id));
                            }}
                            class={ENTITY_REF_PILL_CLASS}
                          >
                            <Icon name="notes" size={11} tone="accent" />
                            <Text class={ENTITY_REF_TEXT_CLASS}>
                              {(() => {
                                const s = seg();
                                if (s?.kind !== "note") return "";
                                return notesById().get(noteId(s.id))?.title ?? s.label;
                              })()}
                            </Text>
                          </View>
                        </If>
                        <If when={punct().length > 0}>
                          <Text class={`leading-6 ${props.toneClass ?? "text-ink"} ${props.textClass ?? "text-sm"}`}>{punct()}</Text>
                        </If>
                      </View>
                    );
                  }}
                </If>
              }
            >
              <Text class={spanMarksClass(item().marks, props.textClass ?? "text-sm", props.toneClass ?? "text-ink")}>
                {(() => {
                  const r = item();
                  return r.kind === "text" ? r.value : "";
                })()}
              </Text>
            </If>
          )}
        </Each>
      </Pressable>
    </If>
  );
}
