import { computed, effect, Scroll, Text, View, type ScrollRef, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import { ISSUE_STATUS_TONES, type Issue, type Note } from "@vibevalley/protocol";

import { Icon } from "../../../design/Icon";
import { FloatingPanel } from "../../../design/Layer";
import { Dot } from "../../../design/Tag";
import { matches } from "../../../infra/base/search";
import { noteTypeIcon, noteTypeLabel } from "../NoteCard";
import { useFloatingListNav } from "./blockEditorShared";
import type { WikilinkMode } from "./docOps";

export type WikilinkSuggestion =
  | { readonly key: string; readonly kind: "note"; readonly note: Note }
  | { readonly key: string; readonly kind: "issue"; readonly issue: Issue };

interface WikilinkMenuProps {
  readonly open: boolean;
  readonly mode: WikilinkMode;
  readonly query: string;
  readonly placement?: "bottom" | "top" | undefined;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly testID?: string | undefined;
  readonly onSelect: (item: WikilinkSuggestion) => void;
  readonly onClose: () => void;
}

function filterWikilinkSuggestions(mode: WikilinkMode, query: string, notes: readonly Note[], issues: readonly Issue[]): readonly WikilinkSuggestion[] {
  const q = query.trim().toLowerCase();
  const out: WikilinkSuggestion[] = [];
  if (mode !== "issue") {
    for (const note of notes) {
      if (mode === "embed" && note.noteType !== "base") continue;
      if (!q || matches(q, [note.title, note.id, note.noteType])) {
        out.push({ key: `note:${note.id}`, kind: "note", note });
      }
      if (out.length >= 12) break;
    }
  }
  for (const issue of issues) {
    const numStr = `#${issue.number}`;
    if (!q || matches(q, [issue.title, numStr, String(issue.number), issue.repo, issue.id])) {
      out.push({ key: `issue:${issue.id}`, kind: "issue", issue });
    }
    if (out.length >= 20) break;
  }
  return out;
}

function asIssue(item: WikilinkSuggestion): Issue | undefined {
  return item.kind === "issue" ? item.issue : undefined;
}

function asNote(item: WikilinkSuggestion): Note | undefined {
  return item.kind === "note" ? item.note : undefined;
}

export function WikilinkMenu(props: WikilinkMenuProps) {
  const suggestions = computed(() => filterWikilinkSuggestions(props.mode, props.query, props.notes, props.issues));
  const activeIndex = useFloatingListNav({
    open: () => props.open,
    items: suggestions,
    resetKey: () => `${props.mode}\0${props.query}`,
    onSelect: (chosen) => props.onSelect(chosen),
    onClose: () => props.onClose(),
  });

  const headerLabel = () => {
    switch (props.mode) {
      case "embed":
        return t("web.note.doc.embedMenuTitle");
      case "issue":
        return t("web.note.doc.referenceIssueTitle");
      case "wikilink":
        return t("web.note.doc.link");
    }
  };

  let anchor: ViewRef | undefined;
  let listScroll: ScrollRef | undefined;
  const itemOffsets = new Map<string, number>();

  effect(() => {
    if (!props.open) return;
    const active = suggestions()[activeIndex()];
    if (active === undefined || listScroll === undefined) return;
    const y = itemOffsets.get(active.key);
    if (y !== undefined) {
      listScroll.scrollTo({ y: Math.max(0, y - 48), animated: false });
    }
  });
  return (
    <>
      {/* Where the panel hangs: under the block, or over it near the window's bottom. */}
      <View
        ref={(el) => {
          anchor = el;
        }}
        class={props.placement === "top" ? "absolute top-0 left-0 size-0" : "absolute top-full left-0 size-0"}
      />
      <FloatingPanel
        open={props.open}
        name="doc-wikilink-menu"
        anchor={() => anchor}
        placement={props.placement === "top" ? "top" : "bottom"}
        align="start"
        offset={4}
        onClose={() => props.onClose()}
      >
        <View testID={props.testID ?? "doc-wikilink-menu"} class="w-80 overflow-hidden rounded-lg border border-line-strong bg-elevated shadow-float">
          <View class="flex-row items-center justify-between border-b border-line px-2.5 py-1.5">
            <Text class="text-2xs font-semibold text-muted">{headerLabel()}</Text>
            <If when={props.query.trim().length > 0}>
              <Text class="font-mono text-2xs text-accent">{props.query}</Text>
            </If>
          </View>
          <Scroll
            ref={(el) => {
              listScroll = el;
            }}
            class="max-h-64"
            contentClass="gap-0.5 p-1.5"
          >
            <If
              when={suggestions().length > 0}
              else={
                <View class="items-center px-3 py-4">
                  <Text class="text-xs text-faint">{t("web.runtime.library.noMatch")}</Text>
                </View>
              }
            >
              <Each of={suggestions()} key={(item) => item.key}>
                {(item, idx) => {
                  const isActive = () => activeIndex() === idx();
                  return (
                    <View
                      role="button"
                      focusable={false}
                      testID={`doc-wikilink-item-${item().key}`}
                      accessibilityState={{ selected: isActive() }}
                      onLayout={(e) => {
                        itemOffsets.set(item().key, e.bounds.origin.y);
                      }}
                      onPress={() => props.onSelect(item())}
                      class={`flex-row items-center gap-2 rounded-md px-2 py-1.5 hover:bg-hover ${isActive() ? "bg-selected" : ""}`}
                    >
                      <If
                        when={asNote(item())}
                        else={
                          <If when={asIssue(item())}>
                            {(found) => (
                              <>
                                <Dot tone={ISSUE_STATUS_TONES[found().status]} size={9} ring={false} />
                                <Text class="shrink-0 text-2xs text-muted tabular-nums">{`#${found().number}`}</Text>
                                <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{found().title}</Text>
                              </>
                            )}
                          </If>
                        }
                      >
                        {(found) => (
                          <>
                            <View class="size-5 shrink-0 items-center justify-center rounded-xs bg-side">
                              <Icon name={noteTypeIcon[found().noteType]} size={12} tone="muted" />
                            </View>
                            <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{found().title}</Text>
                            <Text class="shrink-0 text-2xs text-faint">{noteTypeLabel(found().noteType)}</Text>
                          </>
                        )}
                      </If>
                    </View>
                  );
                }}
              </Each>
            </If>
          </Scroll>
        </View>
      </FloatingPanel>
    </>
  );
}
