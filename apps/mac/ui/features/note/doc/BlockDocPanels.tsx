import { Scroll, Text, View } from "nsh";
import { MenuItem } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { EntityKind, EntityLink, IssueId, NoteId, RelationKind } from "@vibevalley/protocol";
import { issueId, noteId } from "@vibevalley/protocol/schema";

import { Button } from "../../../design/Button";
import { Icon } from "../../../design/Icon";
import { Pressable } from "../../../design/layout";
import { Menu } from "../../../design/Menu";
import { menuRowClass } from "../../../design/MenuRow";
import { motionClass, popupTransition } from "../../../design/motion";
import { slashCommandLabel, TURN_INTO_OPTIONS, type turnSelectedBlocksInto } from "./docOps";

function relationLabel(rel: RelationKind): string {
  switch (rel) {
    case "link":
      return t("web.note.links.relation.link");
    case "embed":
      return t("web.note.links.relation.embed");
    case "mentions":
      return t("web.note.links.relation.mentions");
    case "primary_thread":
      return t("web.note.links.relation.primary_thread");
    case "discusses":
      return t("web.note.links.relation.discusses");
    case "primary_project":
      return t("web.note.links.relation.primary_project");
    case "in_project":
      return t("web.note.links.relation.in_project");
    case "related":
      return t("web.note.links.relation.related");
    case "duplicate":
      return t("web.note.links.relation.duplicate");
    case "helper_session":
      return t("web.note.links.relation.helper_session");
  }
}

/** What a link row says when the server found no title for its other end: that end was deleted. Never its raw id. */
function missingEntityLabel(kind: EntityKind): string {
  switch (kind) {
    case "note":
      return t("web.note.links.missingNote");
    case "issue":
      return t("web.note.links.missingIssue");
    case "channel":
    case "project":
    case "message":
    case "session":
    case "pull":
      return t("web.note.links.missingEntity");
  }
}

function LinkRowItem(props: {
  readonly link: EntityLink;
  readonly idPrefix: string;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
}) {
  const isOutgoing = () => props.idPrefix === "outgoing";
  const entityKind = () => (isOutgoing() ? props.link.targetKind : props.link.sourceKind);
  const entityId = () => (isOutgoing() ? props.link.targetId : props.link.sourceId);

  return (
    <View
      role="button"
      testID={`doc-link-${props.idPrefix}-${props.link.id}`}
      onPress={() => {
        if (entityKind() === "note") props.onOpenNote(noteId(entityId()));
        else if (entityKind() === "issue") props.onOpenIssue(issueId(entityId()));
      }}
      class="flex-row items-center gap-2 rounded-md px-2 py-1 hover:bg-hover"
    >
      <Icon name={entityKind() === "note" ? "notes" : entityKind() === "channel" ? "chat" : "issues"} size={13} tone="muted" />
      <Text class={`min-w-0 flex-1 truncate text-xs font-medium ${props.link.title ? "text-ink" : "text-faint"}`}>
        {props.link.title || missingEntityLabel(entityKind())}
      </Text>
      <If when={props.link.origin === "agent" ? props.link.reason : undefined}>
        {(reason) => (
          <View class="shrink-0 rounded-xs bg-side px-1.5 py-px">
            <Text class="text-2xs text-muted">{t("web.note.links.agentDiscovered", { reason: reason() })}</Text>
          </View>
        )}
      </If>
      <Text class="shrink-0 text-2xs text-faint">{relationLabel(props.link.kind)}</Text>
    </View>
  );
}

export function DocBatchBar(props: {
  readonly selectedCount: number;
  readonly insetClass: string;
  readonly onMove: (direction: "up" | "down") => void;
  readonly onDuplicate: () => void;
  readonly onTurnInto: (type: Parameters<typeof turnSelectedBlocksInto>[2], opts?: Parameters<typeof turnSelectedBlocksInto>[3]) => void;
  readonly onCopyMarkdown: () => void;
  readonly onDelete: () => void;
  readonly onClear: () => void;
}) {
  return (
    <If when={props.selectedCount > 0}>
      <View
        testID="doc-batch-bar"
        class={`flex-row flex-wrap items-center justify-between gap-2 rounded-lg border border-line-strong bg-elevated px-2.5 py-1.5 shadow-float ${props.insetClass}`}
      >
        <View class="flex-row items-center gap-2">
          <Text testID="doc-batch-count" class="text-xs font-semibold text-ink">
            {t("web.note.doc.batchSelected", { n: props.selectedCount })}
          </Text>
        </View>
        <View class="flex-row flex-wrap items-center gap-1">
          <Button size="compact" tone="quiet" icon="moveUp" testID="doc-batch-move-up" onPress={() => props.onMove("up")}>
            {t("web.note.doc.batchMoveUp")}
          </Button>
          <Button size="compact" tone="quiet" icon="moveDown" testID="doc-batch-move-down" onPress={() => props.onMove("down")}>
            {t("web.note.doc.batchMoveDown")}
          </Button>
          <Button size="compact" tone="quiet" icon="copy" testID="doc-batch-duplicate" onPress={props.onDuplicate}>
            {t("web.note.doc.batchDuplicate")}
          </Button>
          <Menu
            placement="bottom"
            align="start"
            offset={4}
            popupClass={`min-w-44 gap-0.5 rounded-lg border border-line-strong bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`}
            popupStartingClass={popupTransition("opacity-0")}
            popupEndingClass={popupTransition("opacity-0")}
            trigger={
              <View
                role="button"
                testID="doc-batch-turn-into"
                class="h-6 flex-row items-center gap-1 rounded-md border border-line bg-page px-2 hover:bg-hover"
              >
                <Icon name="edit" size={12} tone="muted" />
                <Text class="text-xs text-ink">{t("web.note.doc.turnInto")}</Text>
              </View>
            }
          >
            <Scroll class="max-h-72" contentClass="gap-0.5">
              <Each of={TURN_INTO_OPTIONS} key={(opt) => opt.key}>
                {(opt) => (
                  <MenuItem
                    testID={`doc-batch-turn-${opt().key}`}
                    onSelect={() =>
                      props.onTurnInto(opt().type, {
                        ...(opt().headingLevel !== undefined ? { headingLevel: opt().headingLevel } : {}),
                      })
                    }
                    class={menuRowClass}
                  >
                    <Icon name={opt().icon} size={13} tone="muted" />
                    <Text class="min-w-0 flex-1 truncate text-xs text-ink">{slashCommandLabel(opt().key)}</Text>
                  </MenuItem>
                )}
              </Each>
            </Scroll>
          </Menu>
          <Button size="compact" tone="quiet" icon="copy" testID="doc-batch-copy-md" onPress={props.onCopyMarkdown}>
            {t("web.note.doc.batchCopyMd")}
          </Button>
          <Button size="compact" tone="danger" icon="delete" testID="doc-batch-delete" onPress={props.onDelete}>
            {t("web.note.doc.batchDelete")}
          </Button>
          <Button size="compact" tone="quiet" icon="close" testID="doc-batch-clear" onPress={props.onClear} />
        </View>
      </View>
    </If>
  );
}

export function DocLinksPanel(props: {
  readonly links: { readonly backlinks: readonly EntityLink[]; readonly outgoing: readonly EntityLink[] } | undefined;
  readonly open: boolean;
  readonly embedded: boolean;
  readonly insetClass: string;
  readonly onToggle: () => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
}) {
  const backlinksCount = () => props.links?.backlinks.length ?? 0;
  const outgoingCount = () => props.links?.outgoing.length ?? 0;
  return (
    <If when={backlinksCount() > 0 || outgoingCount() > 0}>
      <View class={`pr-1 ${props.insetClass}`}>
        <Pressable role="region" testID="doc-links-panel" class={`${props.embedded ? "mt-5 pt-4" : "mt-10 pt-6"} gap-3 border-t border-line`}>
          <View
            role="button"
            testID="doc-links-toggle"
            accessibilityState={{ expanded: props.open }}
            onPress={props.onToggle}
            class="flex-row items-center gap-2"
          >
            <Icon name={props.open ? "choose" : "expand"} size={12} tone="faint" />
            <Text class="text-xs font-semibold text-muted">{t("web.note.links.backlinks", { n: backlinksCount() })}</Text>
            <Text class="text-xs text-faint">·</Text>
            <Text class="text-xs font-medium text-faint">{t("web.note.links.outgoing", { n: outgoingCount() })}</Text>
          </View>
          <If when={props.open}>
            <View class="gap-4 md:flex-row">
              <If when={backlinksCount() > 0}>
                <View class="min-w-0 flex-1 gap-0.5">
                  <Each of={props.links?.backlinks ?? []} key={(l) => l.id}>
                    {(l) => <LinkRowItem link={l()} idPrefix="backlink" onOpenNote={props.onOpenNote} onOpenIssue={props.onOpenIssue} />}
                  </Each>
                </View>
              </If>
              <If when={outgoingCount() > 0}>
                <View class="min-w-0 flex-1 gap-0.5">
                  <Each of={props.links?.outgoing ?? []} key={(l) => l.id}>
                    {(l) => <LinkRowItem link={l()} idPrefix="outgoing" onOpenNote={props.onOpenNote} onOpenIssue={props.onOpenIssue} />}
                  </Each>
                </View>
              </If>
            </View>
          </If>
        </Pressable>
      </View>
    </If>
  );
}

export function DocOutlineRail(props: {
  readonly entries: readonly { readonly blockId: string; readonly level: number; readonly text: string }[];
  readonly highlightedBlockId?: string | undefined;
  readonly focusedBlockId?: string | undefined;
  readonly onSelect: (blockId: string) => void;
}) {
  return (
    <View testID="doc-outline-rail" class="absolute top-0 right-0 w-44 pt-10 pr-4">
      <View class="w-full min-w-0 gap-1 border-l border-line pl-3">
        <Text class="mb-1 text-2xs font-semibold text-faint">{t("web.note.doc.outline")}</Text>
        <Each of={props.entries} key={(entry) => entry.blockId}>
          {(entry) => {
            const active = () => props.highlightedBlockId === entry().blockId || props.focusedBlockId === entry().blockId;
            return (
              <Pressable
                role="button"
                testID={`doc-outline-item-${entry().blockId}`}
                onPress={() => props.onSelect(entry().blockId)}
                class="w-full min-w-0 rounded-sm py-0.5 pr-1 hover:bg-hover"
                style={{ paddingLeft: Math.max(0, entry().level - 1) * 10 }}
              >
                <Text class={`w-full truncate text-2xs font-medium ${active() ? "text-accent" : "text-faint hover:text-ink"}`}>{entry().text}</Text>
              </Pressable>
            );
          }}
        </Each>
      </View>
    </View>
  );
}
