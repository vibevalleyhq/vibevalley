import { computed, effect, Image, List, signal, Text, untracked, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import { isHumanParticipant, type Issue, type LibraryItem, type MediaJob, type Note, type NoteAppletInfo } from "@vibevalley/protocol";

import { ConfirmDialog } from "../../design/ConfirmButton";
import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { MoreMenu, type MoreItem } from "../../design/MoreMenu";
import { Bubble } from "../../design/Tip";
import { verb } from "../../design/verbs";
import { useAttachmentUrl } from "../../infra/attachmentFile";
import { useNow } from "../../infra/base/dom";
import { ago } from "../../infra/base/format";
import { createSelector } from "../../infra/base/selector";
import { isVdpEnabled, VdpAnchor } from "../../infra/vdpProbe";
import { kindLabel, noteIcon } from "../note";
import { durationText, extOf, justify, kindOf, type Placed } from "./items";
import { NotePreview } from "./NotePreview";

export interface Seen {
  readonly ratio?: number;
  readonly width?: number;
  readonly height?: number;
  readonly seconds?: number;
}

export const knows = ({ had, learnt }: { readonly had: Seen; readonly learnt: Seen }) =>
  (learnt.ratio === undefined || had.ratio === learnt.ratio) &&
  (learnt.width === undefined || had.width === learnt.width) &&
  (learnt.height === undefined || had.height === learnt.height) &&
  (learnt.seconds === undefined || had.seconds === learnt.seconds);

export const tileGap = 12;
const captionPx = 22;

const kindIcon: Record<"audio" | "video" | "other", IconName> = { audio: "audio", video: "video", other: "file" };

export const ratioOf = ({ item, seen }: { readonly item: LibraryItem; readonly seen: Seen | undefined }): number => {
  if (seen?.ratio !== undefined) return seen.ratio;
  switch (kindOf(item.attachment.type)) {
    case "image":
      return 1;
    case "video":
      return 16 / 9;
    case "audio":
      return 1.5;
    case "other":
      return 0.8;
  }
};

function CardPinButton(props: { testid: string; pinned: boolean; elevated?: boolean | undefined; onToggle: () => void }) {
  const label = () => (props.pinned ? t("web.library.content.unpin") : t("web.library.content.pin"));
  return (
    <View
      role="button"
      testID={props.testid}
      accessibilityLabel={label()}
      accessibilityState={{ selected: props.pinned }}
      tooltip={<Bubble text={label()} />}
      onPress={() => props.onToggle()}
      class={`size-6 shrink-0 items-center justify-center rounded-sm focus-visible:outline-2 focus-visible:outline-focus ${
        props.pinned
          ? "border border-line bg-warn-soft"
          : props.elevated === true
            ? "border border-line bg-elevated shadow-raise hover:bg-selected"
            : "border border-transparent bg-transparent hover:bg-selected"
      }`}
    >
      <Icon name="pin" size={12} tone={props.pinned ? "warn-ink" : "muted"} />
    </View>
  );
}

export function MakingTiles(props: { jobs: readonly MediaJob[]; width: number; height: number; label: (job: MediaJob) => string }) {
  const rows = computed(() => justify({ ratios: props.jobs.map(() => 1), width: props.width, height: props.height, gap: tileGap }));
  return (
    <View class="gap-3">
      <Each of={rows()} key={(_, i) => String(i)}>
        {(row) => (
          <View class="flex-row gap-3">
            <Each of={row()} key={(p) => p.index}>
              {(p) => (
                <If when={props.jobs[p().index]}>
                  {(job) => (
                    <View testID="library-making" class="shrink-0 min-w-0" style={{ width: p().width, height: p().height + captionPx }}>
                      <View class="flex-1 min-h-0 items-center justify-center gap-2 rounded-md border border-dashed border-wheat bg-side p-2">
                        <Icon name="wait" size={20} tone="wheat" />
                        <Text class="text-center text-xs text-ink">{job().phaseText}</Text>
                      </View>
                      <Text class="pt-1.5 truncate text-xs text-muted">{props.label(job())}</Text>
                    </View>
                  )}
                </If>
              )}
            </Each>
          </View>
        )}
      </Each>
    </View>
  );
}

interface TileRowEntry {
  readonly item: LibraryItem;
  readonly placed: Placed;
}

interface TileRow {
  readonly key: string;
  readonly height: number;
  readonly cells: readonly TileRowEntry[];
}

export function Tiles(props: {
  items: readonly LibraryItem[];
  rows: readonly Placed[][];
  picked: readonly string[];
  active: string | undefined;
  isPinned?: ((id: string) => boolean) | undefined;
  onTogglePin?: ((id: string) => void) | undefined;
  seen: (id: string) => Seen | undefined;
  onSeen: (id: string, seen: Seen) => void;
  onPick: (id: string, how: { readonly add: boolean; readonly range: boolean }) => void;
  onLook: (id: string) => void;
}) {
  const pickedSet = computed(() => new Set(props.picked));
  const isActive = createSelector(() => props.active);
  const tileRows = computed((): readonly TileRow[] => {
    const out: TileRow[] = [];
    for (const row of props.rows) {
      const cells: TileRowEntry[] = [];
      for (const placed of row) {
        const item = props.items[placed.index];
        if (item !== undefined) cells.push({ item, placed });
      }
      if (cells.length === 0) continue;
      out.push({
        key: cells.map((c) => c.item.attachment.id).join("|"),
        height: row[0]?.height ?? 160,
        cells,
      });
    }
    return out;
  });
  const estimatedRowHeight = computed(() => (tileRows()[0]?.height ?? 160) + captionPx);
  return (
    <List
      testID="library-media-list"
      viewport="parent"
      each={tileRows()}
      keyExtractor={(row) => row.key}
      estimatedItemSize={estimatedRowHeight()}
      contentClass="gap-3"
    >
      {(row) => (
        <View class="flex-row gap-3" style={{ height: row().height + captionPx }}>
          <Each of={row().cells} key={(cell) => cell.item.attachment.id}>
            {(cell) => (
              <Tile
                item={cell().item}
                width={cell().placed.width}
                height={cell().placed.height}
                picked={pickedSet().has(cell().item.attachment.id)}
                active={isActive(cell().item.attachment.id)}
                pinned={props.isPinned?.(cell().item.attachment.id) === true}
                onTogglePin={props.onTogglePin ? () => props.onTogglePin?.(cell().item.attachment.id) : undefined}
                seen={props.seen(cell().item.attachment.id)}
                onSeen={(s) => props.onSeen(cell().item.attachment.id, s)}
                onPick={(how) => props.onPick(cell().item.attachment.id, how)}
                onLook={() => props.onLook(cell().item.attachment.id)}
              />
            )}
          </Each>
        </View>
      )}
    </List>
  );
}

function Tile(props: {
  item: LibraryItem;
  width: number;
  height: number;
  picked: boolean;
  active: boolean;
  pinned: boolean;
  onTogglePin?: (() => void) | undefined;
  seen: Seen | undefined;
  onSeen: (seen: Seen) => void;
  onPick: (how: { readonly add: boolean; readonly range: boolean }) => void;
  onLook: () => void;
}) {
  const file = () => props.item.attachment;
  const kind = () => kindOf(file().type);
  const url = useAttachmentUrl(() => file().id);

  effect(() => {
    const src = url();
    if (kind() === "image" && src && props.seen?.width === undefined) {
      void Image.getSize(src).then(
        (sz) => {
          if (sz.width > 0 && sz.height > 0) {
            props.onSeen({ ratio: sz.width / sz.height, width: sz.width, height: sz.height });
          }
        },
        () => {},
      );
    }
  });

  return (
    <View
      role="button"
      testID="library-item"
      accessibilityLabel={file().name}
      tooltip={<Bubble text={file().name} />}
      onPress={(e) => {
        if (kind() === "image" && e.clickCount >= 2) {
          props.onLook();
          return;
        }
        props.onPick({ add: e.modifiers.platform || e.modifiers.control, range: e.modifiers.shift });
      }}
      class="group shrink-0 min-w-0"
      style={{ width: props.width, height: props.height + captionPx }}
    >
      <View
        class={`relative flex-1 min-h-0 items-center justify-center overflow-hidden rounded-md border bg-side ${
          props.active || props.picked ? "border-accent" : "border-line hover:border-faint"
        }`}
      >
        <If
          when={kind() === "image" ? url() : undefined}
          else={
            <View class="items-center justify-center gap-1">
              <Icon name={kindIcon[kind() === "audio" ? "audio" : kind() === "video" ? "video" : "other"]} size={24} tone="muted" />
              <If when={extOf(file().name)}>{(ext) => <Text class="font-mono text-2xs font-medium text-ink">{ext()}</Text>}</If>
              <If when={props.seen?.seconds}>{(s) => <Text class="text-2xs text-faint tabular-nums">{durationText(s())}</Text>}</If>
            </View>
          }
        >
          {(src) => <Image src={src()} style={{ width: props.width, height: props.height, objectFit: "cover" }} />}
        </If>
        <If
          when={props.onTogglePin}
          else={
            <If when={props.pinned}>
              <View class="pointer-events-none absolute top-1.5 right-1.5 size-5 items-center justify-center rounded-sm border border-line bg-warn-soft">
                <Icon name="pin" size={10} tone="warn-ink" />
              </View>
            </If>
          }
        >
          {(toggle) => (
            <View class={`absolute top-1.5 right-1.5 ${props.pinned ? "opacity-100" : "opacity-0 group-hover:opacity-100 focus-within:opacity-100"}`}>
              <CardPinButton testid={`library-media-pin-${file().id}`} pinned={props.pinned} elevated onToggle={() => toggle()()} />
            </View>
          )}
        </If>
        <If when={props.active || props.picked}>
          <View class="pointer-events-none absolute inset-0 rounded-sm border border-accent" />
        </If>
      </View>
      <Text class={`pt-1.5 truncate text-xs font-medium ${props.picked ? "text-ink" : "text-muted"}`}>{file().name}</Text>
    </View>
  );
}

const noteCardMinWidth = 256;

export function noteMetaLine(note: Note, nowMs: number): string {
  const parts: string[] = [kindLabel(note)];
  const trimmedName = note.byName.trim();
  if (isHumanParticipant(note.by) || note.by === "user") {
    parts.push(t("web.note.blocks.user"));
  } else if (trimmedName !== "") {
    parts.push(trimmedName);
  }
  if (note.version > 1) parts.push(t("web.library.inspector.versionBadge", { version: note.version }));
  parts.push(ago(note.updated, nowMs));
  return parts.join(" · ");
}

interface NoteTileRow {
  readonly key: string;
  readonly notes: readonly Note[];
}

export function NoteTiles(props: {
  notes: readonly Note[];
  notesById?: ReadonlyMap<string, Pick<Note, "title">> | undefined;
  issuesById?: ReadonlyMap<string, Pick<Issue, "number" | "title">> | undefined;
  width?: number | undefined;
  onOpen: (id: string) => void;
  isPinned: (id: string) => boolean;
  onTogglePin: (id: string) => void;
  onDelete?: ((note: Note) => void) | undefined;
  installedApplets?: ReadonlyMap<string, NoteAppletInfo> | undefined;
  canInstallApplet?: boolean | undefined;
  onInstallApplet?: ((note: Note) => void) | undefined;
  onOpenApplet?: ((noteId: string) => void) | undefined;
}) {
  const now = useNow();
  const menuNoteId = signal<string | undefined>(undefined);
  const deletingNoteId = signal<string | undefined>(undefined);
  const isMenuOpen = createSelector(() => menuNoteId());
  const deletingNote = computed(() => {
    const id = deletingNoteId();
    return id === undefined ? undefined : props.notes.find((n) => n.id === id);
  });

  const cols = computed(() => {
    const w = props.width;
    if (w === undefined || w <= 0) return 1;
    return Math.max(1, Math.floor((w + tileGap) / (noteCardMinWidth + tileGap)));
  });
  const cardWidth = computed(() => {
    const w = props.width;
    if (w === undefined || w <= 0) return noteCardMinWidth;
    const c = cols();
    return Math.floor((w - tileGap * (c - 1)) / c);
  });
  const stageWidth = computed(() => Math.max(0, cardWidth() - 2));
  const stageHeight = computed(() => Math.round((stageWidth() * 10) / 16));
  const noteRows = computed((): readonly NoteTileRow[] => {
    const c = cols();
    const list = props.notes;
    const out: NoteTileRow[] = [];
    for (let i = 0; i < list.length; i += c) {
      const slice = list.slice(i, i + c);
      out.push({ key: slice.map((n) => n.id).join("|"), notes: slice });
    }
    return out;
  });

  return (
    <View testID="library-notes">
      <List
        testID="library-notes-list"
        viewport="parent"
        each={noteRows()}
        keyExtractor={(row) => row.key}
        estimatedItemSize={stageHeight() + 68}
        contentClass="gap-3"
      >
        {(row) => (
          <View class="flex-row gap-3">
            <Each of={row().notes} key={(n) => n.id}>
              {(n) => (
                <NoteCardTile
                  note={n()}
                  cardWidth={cardWidth()}
                  stageWidth={stageWidth()}
                  stageHeight={stageHeight()}
                  nowMs={now()}
                  pinned={props.isPinned(n().id)}
                  installed={props.installedApplets?.get(n().id)}
                  canInstallApplet={props.canInstallApplet === true}
                  hasDelete={props.onDelete !== undefined}
                  menuOpen={isMenuOpen(n().id)}
                  notesById={props.notesById}
                  issuesById={props.issuesById}
                  onOpen={() => props.onOpen(n().id)}
                  onTogglePin={() => props.onTogglePin(n().id)}
                  onInstallApplet={() => props.onInstallApplet?.(n())}
                  onOpenApplet={() => props.onOpenApplet?.(n().id)}
                  onMenuOpenChange={(open) => menuNoteId.set(open ? n().id : untracked(menuNoteId) === n().id ? undefined : untracked(menuNoteId))}
                  onRequestDelete={() => deletingNoteId.set(n().id)}
                />
              )}
            </Each>
          </View>
        )}
      </List>
      <If when={props.onDelete !== undefined ? deletingNote() : undefined}>
        {(target) => (
          <ConfirmDialog
            open
            onClose={() => deletingNoteId.set(undefined)}
            question={t("web.note.page.deleteAsk", { title: target().title })}
            confirm={verb("delete")}
            testid="library-note-delete"
            onConfirm={() => {
              const note = target();
              deletingNoteId.set(undefined);
              props.onDelete?.(note);
            }}
          />
        )}
      </If>
    </View>
  );
}

function NoteCardTile(props: {
  readonly note: Note;
  readonly cardWidth: number;
  readonly stageWidth: number;
  readonly stageHeight: number;
  readonly nowMs: number;
  readonly pinned: boolean;
  readonly installed: NoteAppletInfo | undefined;
  readonly canInstallApplet: boolean;
  readonly hasDelete: boolean;
  readonly menuOpen: boolean;
  readonly notesById?: ReadonlyMap<string, Pick<Note, "title">> | undefined;
  readonly issuesById?: ReadonlyMap<string, Pick<Issue, "number" | "title">> | undefined;
  readonly onOpen: () => void;
  readonly onTogglePin: () => void;
  readonly onInstallApplet: () => void;
  readonly onOpenApplet: () => void;
  readonly onMenuOpenChange: (open: boolean) => void;
  readonly onRequestDelete: () => void;
}) {
  let cardRef: ViewRef | undefined;
  const moreItems = computed((): readonly MoreItem[] => {
    if (!props.hasDelete) return [];
    return [
      {
        key: "delete",
        label: t("web.note.page.delete"),
        icon: "delete",
        danger: true,
        onSelect: () => props.onRequestDelete(),
      },
    ];
  });
  return (
    <View
      ref={
        isVdpEnabled()
          ? (el) => {
              cardRef = el;
            }
          : undefined
      }
      role="button"
      testID={`library-note-${props.note.id}`}
      accessibilityLabel={props.note.title}
      tooltip={<Bubble text={props.note.title} />}
      onPress={() => props.onOpen()}
      style={{ width: props.cardWidth }}
      class="group relative shrink-0 overflow-hidden rounded-lg border border-line bg-page hover:border-faint focus-visible:outline-2 focus-visible:outline-focus"
    >
      <VdpAnchor testId={`library-card-${props.note.id}`} role="button" text={() => props.note.title} getRef={() => cardRef} onPress={() => props.onOpen()} />
      <View class="relative overflow-hidden border-b border-line bg-side" style={{ width: props.stageWidth, height: props.stageHeight }}>
        <NotePreview note={props.note} width={props.stageWidth} height={props.stageHeight} notesById={props.notesById} issuesById={props.issuesById} />
        <View
          testID={`library-note-actions-${props.note.id}`}
          class={`absolute top-2 right-2 flex-row items-center gap-0.5 rounded-md border border-line bg-elevated p-0.5 shadow-raise ${
            props.pinned || props.menuOpen ? "opacity-100" : "opacity-0 group-hover:opacity-100 focus-within:opacity-100"
          }`}
        >
          <If
            when={props.installed}
            else={
              <If when={props.canInstallApplet}>
                <View
                  role="button"
                  testID={`library-note-install-app-${props.note.id}`}
                  accessibilityLabel={t("web.note.applet.button")}
                  tooltip={<Bubble text={t("web.note.applet.button")} />}
                  onPress={() => props.onInstallApplet()}
                  class="size-6 shrink-0 items-center justify-center rounded-xs hover:bg-selected focus-visible:outline-2 focus-visible:outline-focus"
                >
                  <Icon name="devices" size={12} tone="muted" />
                </View>
              </If>
            }
          >
            {(info) => (
              <View
                role="button"
                testID={`library-note-manage-app-${props.note.id}`}
                accessibilityLabel={t("web.note.applet.manageApp")}
                tooltip={<Bubble text={`${info().appName} · ${t("web.note.applet.manageApp")}`} />}
                onPress={() => props.onInstallApplet()}
                class="size-6 shrink-0 items-center justify-center rounded-xs hover:bg-selected focus-visible:outline-2 focus-visible:outline-focus"
              >
                <Icon name="devices" size={12} tone="ok-ink" />
              </View>
            )}
          </If>
          <CardPinButton testid={`library-note-pin-${props.note.id}`} pinned={props.pinned} onToggle={() => props.onTogglePin()} />
          <If when={moreItems().length > 0}>
            <MoreMenu
              label={t("web.note.page.more")}
              testid={`library-note-more-${props.note.id}`}
              items={moreItems()}
              open={props.menuOpen}
              onOpenChange={(open) => props.onMenuOpenChange(open)}
            />
          </If>
        </View>
      </View>
      <View class="gap-1 px-3 py-2.5">
        <View testID={`library-note-title-row-${props.note.id}`} class="flex-row items-center gap-1.5">
          <Text testID={`library-note-title-${props.note.id}`} class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">
            {props.note.title}
          </Text>
          <If when={props.installed}>
            <View
              role="button"
              testID={`library-note-open-app-${props.note.id}`}
              accessibilityLabel={t("web.note.applet.openApp")}
              tooltip={<Bubble text={t("web.note.applet.openApp")} />}
              onPress={() => props.onOpenApplet()}
              class="size-6 shrink-0 items-center justify-center rounded-sm border border-line bg-ok-soft hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
            >
              <Icon name="open" size={12} tone="ok-ink" />
            </View>
          </If>
        </View>
        <View class="flex-row items-center gap-1.5">
          <Icon name={noteIcon(props.note)} size={12} tone="faint" />
          <Text class="min-w-0 flex-1 truncate text-xs text-muted tabular-nums">{noteMetaLine(props.note, props.nowMs)}</Text>
        </View>
      </View>
    </View>
  );
}
