import { Clipboard, computed, List, signal, Text, untracked, View } from "nsh";
import { Input, MenuItem, MenuSeparator, Submenu } from "nsh/base";

import { t } from "@vibevalley/i18n";
import { type Note, NOTE_TYPES, type NoteId, type NoteType } from "@vibevalley/protocol";

import { SearchField } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { ContextMenu, Menu } from "../../design/Menu";
import { menuRowClass } from "../../design/MenuRow";
import { motionClass, popupTransition } from "../../design/motion";
import { Bubble } from "../../design/Tip";
import { toast } from "../../design/toasts";
import { spelled } from "../../infra/base/search";
import { createSelector } from "../../infra/base/selector";
import { useEndpointMutation } from "../../infra/query";
import { useRouter } from "../../infra/router";
import { noteIcon, noteTypeIcon, noteTypeLabel } from "./NoteCard";

interface PageTreeProps {
  readonly notes: readonly Note[];
  readonly activeId?: NoteId | undefined;
  readonly noteTypeFilter?: NoteType | undefined;
  readonly embedded?: boolean | undefined;
  readonly onSelect: (id: NoteId) => void;
  readonly onCreated?: ((note: Note) => void) | undefined;
  readonly onMoved?: ((note: Note) => void) | undefined;
  readonly class?: string | undefined;
}

interface TreeRow {
  readonly note: Note;
  readonly depth: number;
  readonly hasChildren: boolean;
  readonly expanded: boolean;
  readonly siblingIndex: number;
  readonly siblingCount: number;
}

const menuPopupClass = `min-w-44 gap-0.5 rounded-lg border border-line bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;
const menuSeparatorClass = "my-1 h-px bg-line";

function sortNotes(list: readonly Note[]): Note[] {
  return [...list].toSorted((a, b) =>
    a.sortOrder !== b.sortOrder ? a.sortOrder - b.sortOrder : b.updated !== a.updated ? b.updated - a.updated : a.id.localeCompare(b.id),
  );
}

function isDescendant(byId: ReadonlyMap<string, Note>, candidateId: string, ancestorId: string): boolean {
  let cur: string | undefined = candidateId;
  const visited = new Set<string>();
  while (cur !== undefined) {
    if (cur === ancestorId) return true;
    if (visited.has(cur)) break;
    visited.add(cur);
    cur = byId.get(cur)?.parentId;
  }
  return false;
}

/** Collapsible hierarchical PageTree with search, 3+1 root/subpage creation, and cycle-safe `note.tree.move`. */
/** The same inset as the sidebar's other rows, so tree icons line up with "All recent". */
const TREE_INSET = 8;
const TREE_STEP = 12;

export function PageTree(props: PageTreeProps) {
  const createNoteMut = useEndpointMutation("note.create");
  const moveNoteMut = useEndpointMutation("note.tree.move");
  const updateNoteMut = useEndpointMutation("note.update");
  const busy = computed(() => createNoteMut.pending() || moveNoteMut.pending() || updateNoteMut.pending());
  const search = signal("");
  const collapsed = signal<ReadonlySet<string>>(new Set());
  const addMenuOpen = signal(false);
  const openMenuNoteId = signal<string | undefined>(undefined);
  const isActive = createSelector(() => props.activeId);
  const isRowMenuOpen = createSelector(() => openMenuNoteId());

  const visibleNotes = computed(() => props.notes.filter((n) => n.inTree !== false || n.id === props.activeId));

  const byId = computed(() => new Map(visibleNotes().map((n) => [String(n.id), n])));

  const childrenMap = computed(() => {
    const known = byId();
    const map = new Map<string, Note[]>();
    const roots: Note[] = [];
    for (const n of visibleNotes()) {
      const pid = n.parentId !== undefined && known.has(n.parentId) && n.parentId !== n.id ? n.parentId : undefined;
      if (pid === undefined) {
        roots.push(n);
      } else {
        const list = map.get(pid);
        if (list) list.push(n);
        else map.set(pid, [n]);
      }
    }
    const sorted = new Map<string, readonly Note[]>();
    sorted.set("", sortNotes(roots));
    for (const [k, list] of map) sorted.set(k, sortNotes(list));
    return sorted;
  });

  const matchingIds = computed((): ReadonlySet<string> | undefined => {
    const q = search().trim().toLowerCase();
    const typeFilter = props.noteTypeFilter;
    if (!q && typeFilter === undefined) return undefined;
    const known = byId();
    const keep = new Set<string>();
    for (const n of visibleNotes()) {
      if (typeFilter !== undefined && n.noteType !== typeFilter) continue;
      if (q && !spelled(n.title, q) && !spelled(noteTypeLabel(n.noteType), q) && !n.noteType.toLowerCase().includes(q)) continue;
      let cur: Note | undefined = n;
      const seen = new Set<string>();
      while (cur !== undefined) {
        if (seen.has(cur.id)) break;
        seen.add(cur.id);
        keep.add(cur.id);
        cur = cur.parentId !== undefined ? known.get(cur.parentId) : undefined;
      }
    }
    return keep;
  });

  const rows = computed((): readonly TreeRow[] => {
    const cmap = childrenMap();
    const filterSet = matchingIds();
    const hidden = collapsed();
    const out: TreeRow[] = [];
    const visited = new Set<string>();

    const walk = (parentKey: string, depth: number) => {
      const list = (cmap.get(parentKey) ?? []).filter((n) => filterSet === undefined || filterSet.has(n.id));
      for (let i = 0; i < list.length; i++) {
        const n = list[i];
        if (n === undefined || visited.has(n.id)) continue;
        visited.add(n.id);
        const kids = (cmap.get(n.id) ?? []).filter((k) => filterSet === undefined || filterSet.has(k.id));
        const hasChildren = kids.length > 0;
        const expanded = filterSet !== undefined ? true : !hidden.has(n.id);
        out.push({
          note: n,
          depth,
          hasChildren,
          expanded,
          siblingIndex: i,
          siblingCount: list.length,
        });
        if (hasChildren && expanded) {
          walk(n.id, depth + 1);
        }
      }
    };

    walk("", 0);
    return out;
  });

  const toggleExpand = (id: string) => {
    const next = new Set(untracked(collapsed));
    if (next.has(id)) next.delete(id);
    else next.add(id);
    collapsed.set(next);
  };

  const createPage = (noteType: NoteType, parentId?: NoteId) => {
    if (busy()) return;
    const siblings = childrenMap().get(parentId ?? "") ?? [];
    const sortOrder = siblings.length > 0 ? Math.max(...siblings.map((s) => s.sortOrder)) + 1 : 0;
    const title = noteTypeLabel(noteType);
    void createNoteMut
      .mutate({
        title,
        noteType,
        sortOrder,
        ...(parentId !== undefined ? { parentId } : {}),
      })
      .then((created) => {
        if (created === undefined) return;
        if (parentId !== undefined) {
          const nextCollapsed = new Set(untracked(collapsed));
          nextCollapsed.delete(parentId);
          collapsed.set(nextCollapsed);
        }
        props.onCreated?.(created);
        props.onSelect(created.id);
      });
  };

  const moveNote = (id: NoteId, targetParentId: NoteId | undefined, sortOrder: number) => {
    if (busy()) return;
    void moveNoteMut
      .mutate({
        id,
        sortOrder,
        ...(targetParentId !== undefined ? { parentId: targetParentId } : {}),
      })
      .then((moved) => {
        if (moved === undefined) return;
        if (targetParentId !== undefined) {
          const nextCollapsed = new Set(untracked(collapsed));
          nextCollapsed.delete(targetParentId);
          collapsed.set(nextCollapsed);
        }
        props.onMoved?.(moved);
      });
  };

  const renameNote = (id: NoteId, title: string) => {
    const trimmed = title.trim();
    if (!trimmed || busy()) return;
    void updateNoteMut.mutate({ id, title: trimmed });
  };

  const reorderSibling = (row: TreeRow, delta: -1 | 1) => {
    const pid = row.note.parentId !== undefined && byId().has(row.note.parentId) ? row.note.parentId : undefined;
    const siblings = childrenMap().get(pid ?? "") ?? [];
    const targetIdx = row.siblingIndex + delta;
    const neighbor = siblings[targetIdx];
    if (neighbor === undefined || busy()) return;
    // Normalize sibling order when sortOrders collide (e.g., default 0) so a single step always swaps strictly 1 slot.
    const reordered = [...siblings];
    reordered[row.siblingIndex] = neighbor;
    reordered[targetIdx] = row.note;
    void (async () => {
      for (let i = 0; i < reordered.length; i++) {
        const item = reordered[i];
        if (item === undefined) continue;
        const desired = (i + 1) * 10;
        if (item.sortOrder !== desired || item.id === row.note.id || item.id === neighbor.id) {
          const moved = await moveNoteMut.mutate({
            id: item.id,
            sortOrder: desired,
            ...(pid !== undefined ? { parentId: pid } : {}),
          });
          if (moved !== undefined && item.id === row.note.id) {
            props.onMoved?.(moved);
          }
        }
      }
    })();
  };

  const embedded = () => props.embedded === true;

  const treeBody = (
    <View class={embedded() ? "gap-1" : "min-h-0 flex-1"}>
      <View
        class={
          embedded()
            ? "h-7 shrink-0 flex-row items-center justify-between gap-1.5 px-2"
            : "h-10 shrink-0 flex-row items-center justify-between gap-1.5 border-b border-line px-2.5"
        }
      >
        <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-muted">{t("web.note.tree.title")}</Text>
        <Menu
          open={addMenuOpen()}
          onOpenChange={(e) => addMenuOpen.set(e.open)}
          placement="bottom"
          align="end"
          offset={4}
          popupClass={menuPopupClass}
          popupStartingClass={popupTransition("opacity-0")}
          popupEndingClass={popupTransition("opacity-0")}
          trigger={
            <View
              role="button"
              testID="page-tree-add-root"
              accessibilityLabel={t("web.note.tree.newRoot")}
              tooltip={<Bubble text={t("web.note.tree.newRoot")} />}
              class="size-6 shrink-0 items-center justify-center rounded-md hover:bg-hover aria-expanded:bg-selected focus-visible:outline-2 focus-visible:outline-focus"
            >
              <Icon name="add" size={14} tone="muted" />
            </View>
          }
        >
          <Each of={NOTE_TYPES} key={(nt) => nt}>
            {(nt) => (
              <MenuItem testID={`page-tree-add-root-${nt()}`} onSelect={() => createPage(nt())} class={menuRowClass}>
                <Icon name={noteTypeIcon[nt()]} size={13} tone="muted" />
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">{noteTypeLabel(nt())}</Text>
              </MenuItem>
            )}
          </Each>
        </Menu>
      </View>

      <If when={!embedded()}>
        <View class="shrink-0 px-2 pt-2 pb-1">
          <SearchField
            testid="page-tree-search"
            value={search()}
            onInput={(v) => search.set(v)}
            placeholder={t("web.note.issue.linkPlaceholder")}
            label={t("web.note.issue.linkPlaceholder")}
            class="w-full"
          />
        </View>
      </If>

      <If
        when={props.embedded}
        else={
          <List
            testID="page-tree-list"
            each={rows()}
            keyExtractor={(r) => r.note.id}
            estimatedItemSize={28}
            class="min-h-0 flex-1"
            contentClass="gap-0.5 p-1.5 pb-4"
            empty={
              <Text testID="page-tree-empty" class="px-2 py-4 text-center text-xs text-faint">
                {t("web.note.tree.empty")}
              </Text>
            }
          >
            {(row) => (
              <PageTreeRow
                row={row()}
                active={isActive(row().note.id)}
                menuOpen={isRowMenuOpen(row().note.id)}
                onMenuOpenChange={(open) =>
                  openMenuNoteId.set(open ? row().note.id : untracked(openMenuNoteId) === row().note.id ? undefined : untracked(openMenuNoteId))
                }
                allNotes={visibleNotes()}
                byId={byId()}
                busy={busy()}
                onSelect={props.onSelect}
                onToggleExpand={toggleExpand}
                onCreateChild={(parentId, nt) => createPage(nt, parentId)}
                onMoveToRoot={(id) => moveNote(id, undefined, 0)}
                onMoveUnder={(id, targetId) => moveNote(id, targetId, 0)}
                onReorder={(r, delta) => reorderSibling(r, delta)}
                onRename={renameNote}
              />
            )}
          </List>
        }
      >
        <List
          testID="page-tree-list"
          viewport="parent"
          each={rows()}
          keyExtractor={(r) => r.note.id}
          estimatedItemSize={28}
          contentClass="gap-0.5"
          empty={
            <Text testID="page-tree-empty" class="px-2 py-3 text-center text-xs text-faint">
              {t("web.note.tree.empty")}
            </Text>
          }
        >
          {(row) => (
            <PageTreeRow
              row={row()}
              active={isActive(row().note.id)}
              menuOpen={isRowMenuOpen(row().note.id)}
              onMenuOpenChange={(open) =>
                openMenuNoteId.set(open ? row().note.id : untracked(openMenuNoteId) === row().note.id ? undefined : untracked(openMenuNoteId))
              }
              allNotes={visibleNotes()}
              byId={byId()}
              busy={busy()}
              onSelect={props.onSelect}
              onToggleExpand={toggleExpand}
              onCreateChild={(parentId, nt) => createPage(nt, parentId)}
              onMoveToRoot={(id) => moveNote(id, undefined, 0)}
              onMoveUnder={(id, targetId) => moveNote(id, targetId, 0)}
              onReorder={(r, delta) => reorderSibling(r, delta)}
              onRename={renameNote}
            />
          )}
        </List>
      </If>
    </View>
  );

  return (
    <View
      testID="page-tree"
      accessibilityLabel={t("web.note.tree.title")}
      class={embedded() ? `shrink-0 ${props.class ?? ""}` : `h-full w-48 shrink-0 border-r border-line bg-side ${props.class ?? ""}`}
    >
      {treeBody}
    </View>
  );
}

function PageTreeRow(props: {
  readonly row: TreeRow;
  readonly active: boolean;
  readonly menuOpen: boolean;
  readonly onMenuOpenChange: (open: boolean) => void;
  readonly allNotes: readonly Note[];
  readonly byId: ReadonlyMap<string, Note>;
  readonly busy: boolean;
  readonly onSelect: (id: NoteId) => void;
  readonly onToggleExpand: (id: string) => void;
  readonly onCreateChild: (parentId: NoteId, noteType: NoteType) => void;
  readonly onMoveToRoot: (id: NoteId) => void;
  readonly onMoveUnder: (id: NoteId, targetParentId: NoteId) => void;
  readonly onReorder: (row: TreeRow, delta: -1 | 1) => void;
  readonly onRename: (id: NoteId, title: string) => void;
}) {
  const renaming = signal(false);
  const renameDraft = signal("");
  const startRename = () => {
    renameDraft.set(props.row.note.title);
    renaming.set(true);
  };
  const commitRename = () => {
    const next = untracked(renameDraft).trim();
    renaming.set(false);
    if (next && next !== props.row.note.title) {
      props.onRename(props.row.note.id, next);
    }
  };
  const reparentCandidates = computed(() => {
    const ownId = props.row.note.id;
    const ownParentId = props.row.note.parentId;
    return props.allNotes.filter((candidate) => {
      if (candidate.id === ownId || candidate.id === ownParentId) return false;
      return !isDescendant(props.byId, candidate.id, ownId);
    });
  });

  const router = useRouter();
  const renderActions = (prefix: string) => (
    <>
      <MenuItem testID={`${prefix}-rename-${props.row.note.id}`} disabled={props.busy} onSelect={startRename} class={menuRowClass}>
        <Icon name="edit" size={13} tone="muted" />
        <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.tree.rename")}</Text>
      </MenuItem>
      <Submenu
        offset={4}
        trigger={
          <View testID={`${prefix}-add-child-${props.row.note.id}`} class={menuRowClass}>
            <Icon name="add" size={13} tone="muted" />
            <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.tree.newChild")}</Text>
            <Icon name="expand" size={10} tone="muted" />
          </View>
        }
      >
        <Each of={NOTE_TYPES} key={(nt) => nt}>
          {(nt) => (
            <MenuItem
              testID={`${prefix}-add-child-${props.row.note.id}-${nt()}`}
              disabled={props.busy}
              onSelect={() => props.onCreateChild(props.row.note.id, nt())}
              class={menuRowClass}
            >
              <Icon name={noteTypeIcon[nt()]} size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{noteTypeLabel(nt())}</Text>
            </MenuItem>
          )}
        </Each>
      </Submenu>

      <If when={props.row.note.parentId !== undefined}>
        <MenuItem
          testID={`${prefix}-move-root-${props.row.note.id}`}
          disabled={props.busy}
          onSelect={() => props.onMoveToRoot(props.row.note.id)}
          class={menuRowClass}
        >
          <Icon name="back" size={13} tone="muted" />
          <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.tree.moveToRoot")}</Text>
        </MenuItem>
      </If>

      <If when={reparentCandidates().length > 0}>
        <Submenu
          offset={4}
          trigger={
            <View testID={`${prefix}-reparent-${props.row.note.id}`} class={menuRowClass}>
              <Icon name="indent" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.tree.moveUnder")}</Text>
              <Icon name="expand" size={10} tone="muted" />
            </View>
          }
        >
          <Each of={reparentCandidates()} key={(c) => c.id}>
            {(cand) => (
              <MenuItem
                testID={`${prefix}-reparent-${props.row.note.id}-${cand().id}`}
                disabled={props.busy}
                onSelect={() => props.onMoveUnder(props.row.note.id, cand().id)}
                class={menuRowClass}
              >
                <Icon name={noteIcon(cand())} size={12} tone="muted" />
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">{cand().title}</Text>
              </MenuItem>
            )}
          </Each>
        </Submenu>
      </If>

      <If when={props.row.siblingCount > 1}>
        <>
          <MenuSeparator class={menuSeparatorClass} />
          <If when={props.row.siblingIndex > 0}>
            <MenuItem
              testID={`${prefix}-move-up-${props.row.note.id}`}
              disabled={props.busy}
              onSelect={() => props.onReorder(props.row, -1)}
              class={menuRowClass}
            >
              <Icon name="moveUp" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.tree.moveUp")}</Text>
            </MenuItem>
          </If>
          <If when={props.row.siblingIndex < props.row.siblingCount - 1}>
            <MenuItem
              testID={`${prefix}-move-down-${props.row.note.id}`}
              disabled={props.busy}
              onSelect={() => props.onReorder(props.row, 1)}
              class={menuRowClass}
            >
              <Icon name="moveDown" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.tree.moveDown")}</Text>
            </MenuItem>
          </If>
        </>
      </If>

      <MenuSeparator class={menuSeparatorClass} />
      <MenuItem
        testID={`${prefix}-chat-${props.row.note.id}`}
        onSelect={() => router.navigate(`/chat?note=${encodeURIComponent(props.row.note.id)}`)}
        class={menuRowClass}
      >
        <Icon name="chat" size={13} tone="muted" />
        <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.farm.helper.openChat")}</Text>
      </MenuItem>
      <MenuItem
        testID={`${prefix}-copy-${props.row.note.id}`}
        onSelect={() => {
          const link = `[[note:${props.row.note.id}|${props.row.note.title}]]`;
          void Clipboard.writeText(link);
          toast(props.row.note.title);
        }}
        class={menuRowClass}
      >
        <Icon name="copy" size={13} tone="muted" />
        <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.base.rich.copy")}</Text>
      </MenuItem>
    </>
  );

  return (
    <ContextMenu
      popupClass="min-w-44 rounded-lg border border-line bg-elevated p-1 shadow-float"
      trigger={
        <View
          testID={`page-tree-row-${props.row.note.id}`}
          class={`group relative h-7 flex-row items-center gap-1 rounded-md pr-7 ${props.active ? "bg-selected" : "hover:bg-hover"}`}
          style={{ paddingLeft: TREE_INSET + props.row.depth * TREE_STEP }}
        >
          {/* On a parent the disclosure takes the icon's place on hover instead of reserving a column. */}
          <If when={props.row.hasChildren}>
            <View
              role="button"
              testID={`page-tree-toggle-${props.row.note.id}`}
              accessibilityLabel={props.row.note.title}
              tooltip={<Bubble text={props.row.note.title} />}
              accessibilityState={{ expanded: props.row.expanded }}
              onPress={() => props.onToggleExpand(props.row.note.id)}
              class={`absolute top-1.5 z-10 size-4 shrink-0 items-center justify-center rounded-sm opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 ${
                props.active ? "bg-selected" : "bg-hover"
              }`}
              style={{ left: TREE_INSET + props.row.depth * TREE_STEP }}
            >
              <Icon name={props.row.expanded ? "choose" : "expand"} size={11} tone="muted" />
            </View>
          </If>
          <If
            when={renaming()}
            else={
              <View
                role="button"
                testID={`page-tree-item-${props.row.note.id}`}
                accessibilityLabel={props.row.note.title}
                accessibilityState={{ selected: props.active }}
                onPress={() => props.onSelect(props.row.note.id)}
                class="min-w-0 flex-1 flex-row items-center gap-2 py-0.5 focus-visible:outline-2 focus-visible:outline-focus"
              >
                <View class="size-4 shrink-0 items-center justify-center">
                  <Icon name={noteIcon(props.row.note)} size={13} tone={props.active ? "ink" : "muted"} />
                </View>
                <Text class={`min-w-0 flex-1 truncate text-xs font-medium ${props.active ? "text-ink" : "text-muted"}`}>{props.row.note.title}</Text>
              </View>
            }
          >
            <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
              <View class="size-4 shrink-0 items-center justify-center">
                <Icon name={noteIcon(props.row.note)} size={13} tone="ink" />
              </View>
              <Input
                testID={`page-tree-rename-input-${props.row.note.id}`}
                value={renameDraft()}
                autoFocus
                onChange={(e) => renameDraft.set(e.value)}
                onSubmit={commitRename}
                onBlur={commitRename}
                onKeyDown={(e) => {
                  if (e.key === "Escape") renaming.set(false);
                }}
                class="h-6 min-w-0 flex-1 rounded-sm border border-accent bg-page px-1.5 text-xs text-ink"
              />
            </View>
          </If>

          <Menu
            open={props.menuOpen}
            onOpenChange={(e) => props.onMenuOpenChange(e.open)}
            placement="bottom"
            align="end"
            offset={4}
            popupClass={menuPopupClass}
            popupStartingClass={popupTransition("opacity-0")}
            popupEndingClass={popupTransition("opacity-0")}
            trigger={
              <View
                role="button"
                testID={`page-tree-more-${props.row.note.id}`}
                accessibilityLabel={t("web.note.page.more")}
                tooltip={<Bubble text={t("web.note.page.more")} />}
                class="absolute top-1 right-1 size-5 shrink-0 items-center justify-center rounded-sm opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100 aria-expanded:bg-selected aria-expanded:opacity-100 hover:bg-selected"
              >
                <Icon name="more" size={12} tone="muted" />
              </View>
            }
          >
            <If when={props.menuOpen}>{renderActions("page-tree")}</If>
          </Menu>
        </View>
      }
    >
      {renderActions("page-tree-ctx")}
    </ContextMenu>
  );
}
