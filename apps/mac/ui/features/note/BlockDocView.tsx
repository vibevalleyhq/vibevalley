import { cleanup, Clipboard, computed, effect, host, keymap, Scroll, signal, Text, untracked, View, type InputRef, type ScrollRef, type ViewRef } from "nsh";
import { Input, MenuItem } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type {
  DocBlock,
  DocView,
  EntityKind,
  EntityLink,
  EntityLinkListResult,
  Issue,
  IssueId,
  MediaAnnotation,
  Note,
  NoteCover,
  NoteId,
  NotePresence,
  RelationKind,
  Suggestion,
  SuggestionId,
} from "@vibevalley/protocol";
import { issueId, noteId } from "@vibevalley/protocol/schema";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { EditSession, SelectionLayer } from "../../design/Layer";
import { Pressable } from "../../design/layout";
import { Lightbox, type Picture } from "../../design/Lightbox";
import { Menu } from "../../design/Menu";
import { menuRowClass } from "../../design/MenuRow";
import { motionClass, motionOff, popupTransition } from "../../design/motion";
import { SkeletonLines } from "../../design/Skeleton";
import { toast } from "../../design/toasts";
import { api } from "../../infra/api";
import { useTimeout } from "../../infra/base/timer";
import { docListOrdinals } from "../../infra/rich";
import { reportIgnored } from "../../infra/uiLogger";
import { isVdpEnabled, useVdpNode } from "../../infra/vdpProbe";
import { AiImageCard } from "./doc/AiImageCard";
import type { BlockEditorCaretRect, RegisterCaretResolver } from "./doc/blockEditorShared";
import { BlockItem, type BlockEditorProbeSnapshot, type BlockEditorTelemetryPatch, type FocusRequest } from "./doc/BlockItem";
import { DocCoverBanner } from "./doc/DocCoverBanner";
import {
  type BlockDropTarget,
  type BlockFocusTarget,
  type BlockSuggestionDiff,
  blocksToMarkdown,
  collectBlockIds,
  collectBlocksByIdSet,
  columnsOf,
  computeDocMutationOps,
  computeDocStats,
  computeSlideIndices,
  deleteBlockById,
  deleteSelectedBlocks,
  duplicateBlockById,
  duplicateSelectedBlocks,
  extractBlockSuggestions,
  extractTocEntries,
  findBlockById,
  indentBlock,
  insertBlockAfter,
  insertBlockBefore,
  LocalDocUndoStack,
  makeBlockId,
  mergeBlockBackward,
  moveBlockById,
  moveBlockToDropTarget,
  moveSelectedBlocks,
  neighborBlockId,
  outdentBlock,
  removeColumnAt,
  replaceBlockById,
  replaceBlockWithManyById,
  selectContiguousBlockIds,
  slashCommandLabel,
  splitBlockAtSelection,
  splitListItem,
  TURN_INTO_OPTIONS,
  turnSelectedBlocksInto,
  unstackColumnsById,
} from "./doc/docOps";
import { buildDocAnnotationIndex, type DocAnnotationRef } from "./doc/mediaAnnotationModel";
import { MediaAnnotationOverlay } from "./doc/MediaAnnotationOverlay";
import { NoteMediaProvider, useResolvedNoteMediaSrc } from "./doc/resolveMediaSrc";
import { caretLabelPlacement, CollaboratorCaretLabel, CollaboratorCaretLine, filterRemotePresences } from "./PresenceBadges";
import { useNoteSuggestions } from "./store";

interface BlockBoxLayout {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

interface BlockDocViewProps {
  readonly note: Note;
  readonly docView?: DocView | undefined;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly links?: EntityLinkListResult | undefined;
  readonly presences?: readonly NotePresence[] | undefined;
  readonly suggestions?: readonly Suggestion[] | undefined;
  readonly busy?: boolean | undefined;
  readonly savedAt?: number | undefined;
  readonly embedded?: boolean | undefined;
  readonly autoFocusTrigger?: number | undefined;
  readonly onSaveDoc: (doc: { readonly version: number; readonly blocks: readonly DocBlock[] }) => Promise<void> | void;
  readonly onAppendBlock?: (block: DocBlock, afterBlockId?: string) => Promise<void> | void;
  readonly onRenameTitle?: (title: string) => Promise<void> | void;
  readonly onCreateIssueFromBlock?: (title: string, blockId: string) => Promise<IssueId | undefined>;
  readonly onAcceptSuggestion?: ((id: SuggestionId) => Promise<void> | void) | undefined;
  readonly onRejectSuggestion?: ((id: SuggestionId) => Promise<void> | void) | undefined;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onOpenPresenter?: () => void;
}

const SAVE_DEBOUNCE_MS = 350;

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

export function BlockDocView(props: BlockDocViewProps) {
  const blocks = signal<readonly DocBlock[]>(untracked(() => props.docView?.blocks ?? []));
  const titleDraft = signal(untracked(() => props.note.title));
  const focusedBlockId = signal<string | undefined>(undefined);
  const focusRequest = signal<FocusRequest | undefined>(undefined);
  const highlightedBlockId = signal<string | undefined>(undefined);
  const selectedBlockIds = signal<ReadonlySet<string>>(new Set());
  const selectionAnchorId = signal<string | undefined>(undefined);
  const pointerSelecting = signal<{ readonly anchorId: string; readonly active: boolean; readonly startY: number } | undefined>(undefined);
  const draggingBlock = signal<{ readonly draggedId: string; readonly startX: number; readonly startY: number; readonly active: boolean } | undefined>(
    undefined,
  );
  const dropTarget = signal<BlockDropTarget | undefined>(undefined);
  const listPageOrigin = signal<{ readonly x: number; readonly y: number } | undefined>(undefined);
  const enteringStartIds = signal<ReadonlySet<string>>(new Set());
  const blockLayouts = signal<ReadonlyMap<string, BlockBoxLayout>>(new Map());
  const nestedBlockLayouts = signal<ReadonlyMap<string, BlockBoxLayout>>(new Map());
  const columnLayouts = signal<ReadonlyMap<string, BlockBoxLayout>>(new Map());
  const dirty = signal(false);
  const saving = signal(false);
  const linksOpen = signal(true);
  // Blocks whose slash or link menu is open: collaborators' name labels step aside so they never sit on a menu.
  const openPopups = signal<ReadonlySet<string>>(new Set());
  const handlePopupOpen = (id: string, open: boolean) => {
    const cur = untracked(openPopups);
    if (cur.has(id) === open) return;
    const next = new Set(cur);
    if (open) next.add(id);
    else next.delete(id);
    openPopups.set(next);
  };
  const coverOverride = signal<{ readonly cover?: NoteCover | undefined } | undefined>(undefined);
  const aiImagePromptState = signal<{ readonly afterBlockId?: string | undefined; readonly defaultSetAsCover?: boolean | undefined } | undefined>(undefined);
  const lightboxPicture = signal<Picture | undefined>(undefined);
  const lightboxMediaBlockId = signal<string | undefined>(undefined);
  const activeAnnotationLink = signal<
    { readonly annotationId?: string | undefined; readonly baseRowId?: string | undefined; readonly mediaBlockId?: string | undefined } | undefined
  >(undefined);
  const scheduleSaveTimer = useTimeout();
  const entranceTimers = new Set<ReturnType<typeof setTimeout>>();
  const undoStack = new LocalDocUndoStack();
  const caretResolvers = new Map<string, (charOffset: number) => BlockEditorCaretRect | undefined>();
  // A block registers its resolver when its editor mounts, which can be after a collaborator's caret arrived.
  const caretResolversRevision = signal(0);
  const ownedSuggestions = untracked(() => props.suggestions === undefined) && host.available() ? useNoteSuggestions(() => props.note.id) : undefined;

  cleanup(() => {
    for (const timer of entranceTimers) clearTimeout(timer);
    entranceTimers.clear();
  });

  const triggerEntrance = (addedIds: readonly string[]) => {
    if (addedIds.length === 0 || motionOff()) return;
    enteringStartIds.set(new Set([...untracked(enteringStartIds), ...addedIds]));

    const t1 = setTimeout(() => {
      entranceTimers.delete(t1);
      const next = new Set(untracked(enteringStartIds));
      for (const id of addedIds) next.delete(id);
      enteringStartIds.set(next);
    }, 60);
    entranceTimers.add(t1);
  };

  let focusSeq = 0;
  let probeSnapshot: BlockEditorProbeSnapshot = {
    focusedBlockId: null,
    activeTestId: null,
    value: "",
    selection: null,
    caretBounds: null,
    caretPageBounds: null,
  };

  const requestFocus = (target: BlockFocusTarget) => {
    focusSeq += 1;
    focusedBlockId.set(target.blockId);
    focusRequest.set({
      blockId: target.blockId,
      caret: target.caret,
      itemIndex: target.itemIndex,
      seq: focusSeq,
    });
  };

  const handleNativeFocusBlock = (id: string) => {
    focusedBlockId.set(id);
    probeSnapshot = { ...probeSnapshot, focusedBlockId: id };
  };

  const handleEditorTelemetry = (patch: BlockEditorTelemetryPatch) => {
    probeSnapshot = {
      focusedBlockId: patch.focusedBlockId ?? probeSnapshot.focusedBlockId,
      activeTestId: patch.activeTestId ?? probeSnapshot.activeTestId,
      value: patch.value ?? probeSnapshot.value,
      selection: patch.selection ?? probeSnapshot.selection,
      caretBounds: patch.caretBounds ?? probeSnapshot.caretBounds,
      caretPageBounds: patch.caretPageBounds ?? probeSnapshot.caretPageBounds,
    };
  };

  const telemetryHandler = handleEditorTelemetry;

  const isReviewSlashIntent = (text: string): boolean => /\/(?:review(?:-table)?|zoucha|duibi|走查表?|对照)/iu.test(text);

  const materializeReviewTableForBlock = (targetBlockId: string) => {
    void api.note.base
      .create({ title: t("web.note.doc.reviewTemplateTitle"), template: "ui_review", parentId: props.note.id, announce: false })
      .then(({ note: made, snapshot }) => {
        const cur = untracked(blocks);
        const found = findBlockById(cur, targetBlockId);
        if (found?.type === "baseEmbed" && found.noteId === "") {
          commitBlocks(
            replaceBlockById(cur, targetBlockId, () => ({
              ...found,
              noteId: made.id,
              sheetId: snapshot.activeSheetId,
              viewId: "v_table",
            })),
          );
        }
      })
      .catch((err) => reportIgnored("blockDoc.op", err));
  };

  let syncedNoteId = untracked(() => props.note.id);
  let syncedDocRef: readonly DocBlock[] | undefined = untracked(() => props.docView?.blocks);
  let syncedSnapshot: readonly DocBlock[] = untracked(() => props.docView?.blocks ?? []);
  let knownBlockIds = new Set<string>(collectBlockIds(syncedSnapshot));
  let inFlightSaveCount = 0;

  effect(() => {
    const incomingNoteId = props.note.id;
    const incomingTitle = props.note.title;
    const incomingBlocks = props.docView?.blocks;
    if (incomingNoteId !== syncedNoteId) {
      syncedNoteId = incomingNoteId;
      syncedDocRef = incomingBlocks;
      syncedSnapshot = incomingBlocks ?? [];
      knownBlockIds = new Set(collectBlockIds(syncedSnapshot));
      inFlightSaveCount = 0;
      undoStack.clear();
      caretResolvers.clear();
      selectedBlockIds.set(new Set());
      selectionAnchorId.set(undefined);
      pointerSelecting.set(undefined);
      draggingBlock.set(undefined);
      dropTarget.set(undefined);
      enteringStartIds.set(new Set());
      blockLayouts.set(new Map());
      nestedBlockLayouts.set(new Map());
      columnLayouts.set(new Map());
      titleDraft.set(incomingTitle);
      blocks.set(incomingBlocks ?? []);
      dirty.set(false);
      coverOverride.set(undefined);
      aiImagePromptState.set(undefined);
      focusedBlockId.set(undefined);
      focusRequest.set(undefined);
      probeSnapshot = {
        focusedBlockId: null,
        activeTestId: null,
        value: "",
        selection: null,
        caretBounds: null,
        caretPageBounds: null,
      };
      return;
    }
    if (incomingBlocks !== undefined && incomingBlocks !== syncedDocRef && !untracked(dirty) && inFlightSaveCount === 0) {
      const prevBlocks = untracked(blocks);
      const sameContent = prevBlocks.length === incomingBlocks.length && JSON.stringify(prevBlocks) === JSON.stringify(incomingBlocks);
      const hadPrevDoc = syncedDocRef !== undefined;
      const incomingIds = collectBlockIds(incomingBlocks);
      const addedIds = hadPrevDoc && !sameContent ? [...incomingIds].filter((id) => !knownBlockIds.has(id)) : [];
      knownBlockIds = new Set(incomingIds);
      syncedDocRef = incomingBlocks;
      syncedSnapshot = incomingBlocks;
      if (!sameContent) {
        blocks.set(incomingBlocks);
        if (addedIds.length > 0) triggerEntrance(addedIds);
      }
    }
  });

  const redundantLeadingH1Id = computed((): string | undefined => {
    if (props.embedded === true) return undefined;
    const first = blocks()[0];
    if (first?.type !== "heading" || first.level !== 1) return undefined;
    if (focusedBlockId() === first.id) return undefined;
    const noteTitle = props.note.title.trim();
    if (!noteTitle) return undefined;
    return first.text.trim() === noteTitle ? first.id : undefined;
  });
  const visibleBlocks = computed(() => {
    const skipId = redundantLeadingH1Id();
    return skipId !== undefined ? blocks().filter((b) => b.id !== skipId) : blocks();
  });
  const topLevelOrdinals = computed(() => docListOrdinals(visibleBlocks()));
  const stats = computed(() => computeDocStats(blocks()));
  const slideIndices = computed(() => computeSlideIndices(blocks()));
  const annotationIndex = computed(() => buildDocAnnotationIndex(blocks()));
  const outlineEntries = computed(() => extractTocEntries(visibleBlocks(), 3));
  const docAreaWidth = signal(0);
  // The rail floats over the right margin so the body column stays centred whether or not it shows. It may overlap the column's 48px right padding, never its text: 768 + 2 × (176 − 48).
  const showOutlineRail = computed(() => outlineEntries().length >= 2 && docAreaWidth() >= 1024);
  const activeSuggestions = computed(() => props.suggestions ?? ownedSuggestions?.suggestions() ?? []);
  const blockSuggestions = computed(() => extractBlockSuggestions(blocks(), activeSuggestions()));
  const suggestionByBlockId = computed(() => {
    const map = new Map<string, BlockSuggestionDiff>();
    for (const item of blockSuggestions()) {
      map.set(item.blockId, item);
    }
    return map;
  });
  const effectiveNote = computed((): Note => {
    const ov = coverOverride();
    if (ov === undefined) return props.note;
    if (ov.cover === undefined) {
      const { cover: _removed, ...rest } = props.note;
      return rest;
    }
    return { ...props.note, cover: ov.cover };
  });

  const flushSave = async () => {
    if (!untracked(dirty)) return;
    const snapshot = untracked(blocks);
    const ops = computeDocMutationOps(syncedSnapshot, snapshot);
    dirty.set(false);
    inFlightSaveCount += 1;
    saving.set(true);
    try {
      let persistedViaOps = false;
      if (ops.length > 0 && host.available()) {
        try {
          await api.note.doc.applyOps({ id: props.note.id, ops });
          persistedViaOps = true;
        } catch {
          persistedViaOps = false;
        }
      }
      if (!persistedViaOps) {
        await props.onSaveDoc({ version: 1, blocks: snapshot });
      }
      syncedDocRef = snapshot;
      syncedSnapshot = snapshot;
      knownBlockIds = new Set(collectBlockIds(snapshot));
    } finally {
      inFlightSaveCount -= 1;
      saving.set(false);
    }
  };

  const commitBlocks = (next: readonly DocBlock[], opts?: { readonly skipUndoPush?: boolean | undefined }) => {
    const prev = untracked(blocks);
    if (opts?.skipUndoPush !== true) {
      undoStack.record(prev, next);
    }
    blocks.set(next);
    dirty.set(true);
    scheduleSaveTimer(() => {
      void flushSave();
    }, SAVE_DEBOUNCE_MS);
  };

  let handledAutoFocusTrigger = 0;
  effect(() => {
    const trigger = props.autoFocusTrigger ?? 0;
    if (trigger <= handledAutoFocusTrigger) return;
    if (props.docView === undefined) return;
    handledAutoFocusTrigger = trigger;
    const cur = untracked(blocks);
    const first = cur[0];
    if (first !== undefined) {
      requestFocus({ blockId: first.id, caret: "end" });
      return;
    }
    const fresh: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
    commitBlocks([fresh]);
    requestFocus({ blockId: fresh.id, caret: 0 });
  });

  cleanup(() => {
    if (untracked(dirty)) {
      void flushSave();
    }
  });

  const canKeymapSave = computed(() => dirty() && !saving());
  effect(() => {
    if (!canKeymapSave()) return;
    return keymap.bind("mod+s", () => void flushSave(), { when: "always" });
  });

  const handleAcceptSuggestion = (id: SuggestionId) => {
    if (props.onAcceptSuggestion) {
      void props.onAcceptSuggestion(id);
      return;
    }
    if (ownedSuggestions) {
      void ownedSuggestions.accept(id);
    }
  };

  const handleRejectSuggestion = (id: SuggestionId) => {
    if (props.onRejectSuggestion) {
      void props.onRejectSuggestion(id);
      return;
    }
    if (ownedSuggestions) {
      void ownedSuggestions.reject(id);
    }
  };

  const handleUndo = (): boolean => {
    const cur = untracked(blocks);
    const res = undoStack.undo(cur);
    if (!res) return false;
    commitBlocks(res.blocks, { skipUndoPush: true });
    if (res.focus) requestFocus(res.focus);
    return true;
  };

  const handleRedo = (): boolean => {
    const cur = untracked(blocks);
    const res = undoStack.redo(cur);
    if (!res) return false;
    commitBlocks(res.blocks, { skipUndoPush: true });
    if (res.focus) requestFocus(res.focus);
    return true;
  };

  effect(() => {
    const activeId = focusedBlockId();
    const selSize = selectedBlockIds().size;
    if (!activeId && selSize === 0) return;
    return keymap.bind(
      {
        ...(activeId
          ? {
              "mod+shift+up": () => handleMoveBlock(activeId, "up"),
              "mod+shift+down": () => handleMoveBlock(activeId, "down"),
            }
          : {}),
        "mod+z": () => {
          void handleUndo();
        },
        "mod+shift+z": () => {
          void handleRedo();
        },
      },
      { when: "notEditing" },
    );
  });

  effect(() => {
    const firstSug = blockSuggestions()[0];
    if (firstSug === undefined) return;
    return keymap.bind(
      {
        // Not bare Tab/Escape: Escape also dismisses menus and leaves editing, and this would
        // silently reject the doc's first suggestion, which may not even be on screen.
        "alt+enter": () => handleAcceptSuggestion(firstSug.suggestion.id),
        "alt+backspace": () => handleRejectSuggestion(firstSug.suggestion.id),
      },
      { when: "notEditing" },
    );
  });

  const handleRegisterCaretResolver: RegisterCaretResolver = (blockId, resolver) => {
    caretResolvers.set(blockId, resolver);
    caretResolversRevision.set(untracked(caretResolversRevision) + 1);
    return () => {
      if (caretResolvers.get(blockId) !== resolver) return;
      caretResolvers.delete(blockId);
      caretResolversRevision.set(untracked(caretResolversRevision) + 1);
    };
  };

  const getGapFromPrevBlockBottom = (blockId: string): number => {
    const vis = untracked(visibleBlocks);
    const idx = vis.findIndex((b) => b.id === blockId);
    if (idx <= 0) return 0;
    const prevId = vis[idx - 1]?.id;
    if (prevId === undefined) return 0;
    const layouts = untracked(blockLayouts);
    const curBox = layouts.get(blockId);
    const prevBox = layouts.get(prevId);
    if (!curBox || !prevBox) return 0;
    return Math.max(0, curBox.y - (prevBox.y + prevBox.height));
  };

  const handlePasteMarkdownBlocks = (blockId: string, pastedBlocks: readonly DocBlock[], beforeText: string, afterText: string) => {
    const cur = untracked(blocks);
    const next = replaceBlockWithManyById(cur, blockId, pastedBlocks, { beforeText, afterText });
    commitBlocks(next.blocks);
    const targetFocusId = next.focusBlockId ?? pastedBlocks.at(-1)?.id ?? blockId;
    requestFocus({ blockId: targetFocusId, caret: "end" });
  };

  const handleExtendSelection = (blockId: string, dir: "prev" | "next") => {
    const cur = untracked(blocks);
    const target = neighborBlockId(cur, blockId, dir);
    if (target === undefined) return;
    const anchor = untracked(selectionAnchorId) ?? blockId;
    selectionAnchorId.set(anchor);
    selectedBlockIds.set(selectContiguousBlockIds(cur, anchor, target));
    requestFocus({ blockId: target, caret: dir === "prev" ? "end" : "start" });
  };

  const handleSelectBlockPress = (blockId: string, shiftKey: boolean) => {
    const cur = untracked(blocks);
    if (shiftKey) {
      const anchor = untracked(selectionAnchorId) ?? untracked(focusedBlockId) ?? blockId;
      selectionAnchorId.set(anchor);
      selectedBlockIds.set(selectContiguousBlockIds(cur, anchor, blockId));
      return;
    }
    const existing = untracked(selectedBlockIds);
    if (existing.size === 1 && existing.has(blockId)) {
      selectedBlockIds.set(new Set());
      selectionAnchorId.set(undefined);
      return;
    }
    selectionAnchorId.set(blockId);
    selectedBlockIds.set(new Set([blockId]));
  };

  const handleBatchMove = (direction: "up" | "down") => {
    const sel = untracked(selectedBlockIds);
    if (sel.size === 0) return;
    commitBlocks(moveSelectedBlocks(untracked(blocks), sel, direction));
  };

  const handleBatchDuplicate = () => {
    const sel = untracked(selectedBlockIds);
    if (sel.size === 0) return;
    commitBlocks(duplicateSelectedBlocks(untracked(blocks), sel));
  };

  const handleBatchDelete = () => {
    const sel = untracked(selectedBlockIds);
    if (sel.size === 0) return;
    const before = untracked(blocks);
    const next = deleteSelectedBlocks(before, sel);
    selectedBlockIds.set(new Set());
    selectionAnchorId.set(undefined);
    let after: readonly DocBlock[];
    if (next.length === 0) {
      const fresh: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
      requestFocus({ blockId: fresh.id, caret: 0 });
      after = [fresh];
    } else {
      after = next;
    }
    commitBlocks(after);
    // Undo only while nothing else has changed the doc; a later edit makes the toast's snapshot stale.
    toast(t("web.note.doc.batchDeleted", { n: sel.size }), "info", {
      undo: () => {
        if (untracked(blocks) === after) commitBlocks(before);
      },
    });
  };

  const handleBatchTurnInto = (type: Parameters<typeof turnSelectedBlocksInto>[2], opts?: Parameters<typeof turnSelectedBlocksInto>[3]) => {
    const sel = untracked(selectedBlockIds);
    if (sel.size === 0) return;
    commitBlocks(turnSelectedBlocksInto(untracked(blocks), sel, type, opts));
  };

  const handleBatchCopyMarkdown = () => {
    const sel = untracked(selectedBlockIds);
    if (sel.size === 0) return;
    const picked = collectBlocksByIdSet(untracked(blocks), sel);
    const md = blocksToMarkdown(picked);
    if (!md) return;
    void Clipboard.write({ text: md });
    toast(t("web.note.doc.batchCopyMd"));
  };

  const handleRemoveColumn = (columnsBlockId: string, colIdx: number) => {
    commitBlocks(removeColumnAt(untracked(blocks), columnsBlockId, colIdx));
  };

  const handleUnstackColumns = (columnsBlockId: string) => {
    commitBlocks(unstackColumnsById(untracked(blocks), columnsBlockId));
  };

  const refreshListPageOrigin = () => {
    void blocksListRef?.measure().then((m) => {
      if (!m) return;
      const prev = untracked(listPageOrigin);
      if (prev && Math.abs(prev.x - m.pagePosition.x) <= 0.5 && Math.abs(prev.y - m.pagePosition.y) <= 0.5) return;
      listPageOrigin.set({ x: m.pagePosition.x, y: m.pagePosition.y });
    });
  };

  const resolveListLocalPoint = (pagePosition: { readonly x: number; readonly y: number }): { readonly x: number; readonly y: number } | undefined => {
    const origin = untracked(listPageOrigin);
    if (!origin) return undefined;
    return { x: pagePosition.x - origin.x, y: pagePosition.y - origin.y };
  };

  const findBlockAtLocalY = (ly: number): DocBlock | undefined => {
    const vis = untracked(visibleBlocks);
    if (vis.length === 0) return undefined;
    const layouts = untracked(blockLayouts);
    for (const b of vis) {
      const box = layouts.get(b.id);
      if (box && ly >= box.y && ly <= box.y + box.height) return b;
    }
    const first = vis[0];
    const firstBox = first !== undefined ? layouts.get(first.id) : undefined;
    if (first !== undefined && firstBox && ly < firstBox.y) return first;
    return vis.at(-1);
  };

  const computeDropTargetAtPoint = (draggedId: string, pagePos: { readonly x: number; readonly y: number }): BlockDropTarget | undefined => {
    const local = resolveListLocalPoint(pagePos);
    if (!local) return undefined;
    const vis = untracked(visibleBlocks);
    const layouts = untracked(blockLayouts);
    let draggedIsColumns = false;
    const draggedFound = findBlockById(untracked(blocks), draggedId);
    if (draggedFound?.type === "columns") draggedIsColumns = true;
    const childMap = untracked(nestedBlockLayouts);
    // Each child's box is relative to its parent's children list (`<id>:children`), which sits in the parent's own box.
    const hitChildList = (children: readonly DocBlock[], listTop: number): BlockDropTarget | undefined => {
      for (const child of children) {
        if (child.id === draggedId) continue;
        const childBox = childMap.get(child.id);
        if (!childBox) continue;
        const childTop = listTop + childBox.y;
        if (local.y < childTop || local.y > childTop + childBox.height) continue;
        return (
          hitNestedChildren(child, childTop) ??
          (local.y < childTop + childBox.height * 0.5 ? { kind: "before", targetBlockId: child.id } : { kind: "after", targetBlockId: child.id })
        );
      }
      return undefined;
    };
    const hitNestedChildren = (parent: DocBlock, parentTop: number): BlockDropTarget | undefined => {
      if (parent.collapsed === true || parent.type === "columns") return undefined;
      const list = childMap.get(`${parent.id}:children`);
      return list ? hitChildList(parent.children ?? [], parentTop + list.y) : undefined;
    };

    for (const b of vis) {
      const box = layouts.get(b.id);
      if (!box) continue;
      if (local.y < box.y - 4 || local.y > box.y + box.height + 4) continue;
      if (b.id === draggedId) return undefined;

      if (b.type === "columns" && !draggedIsColumns) {
        if (local.y <= box.y + 8) return { kind: "before", targetBlockId: b.id };
        if (local.y >= box.y + box.height - 8) return { kind: "after", targetBlockId: b.id };
        const cols = columnsOf(b);
        const ratioOf = (col: DocBlock) => Math.max(0.2, col.type === "column" ? (col.widthRatio ?? 1) : 1);
        const contentLeft = box.x + (embedded() ? 0 : 44);
        const contentWidth = Math.max(120, box.width - (embedded() ? 0 : 44));
        const totalRatio = cols.reduce((acc, c) => acc + ratioOf(c), 0);
        const colMap = untracked(columnLayouts);
        let cursorX = contentLeft;
        for (let i = 0; i < cols.length; i += 1) {
          const col = cols[i];
          if (col === undefined) continue;
          const w = (contentWidth * ratioOf(col)) / Math.max(0.2, totalRatio);
          if (local.x <= cursorX + w || i === cols.length - 1) {
            const colBox = colMap.get(col.id);
            if (colBox) {
              const hit = hitChildList(col.children ?? [], box.y + colBox.y);
              if (hit) return hit;
            }
            return { kind: "into-column", columnId: col.id };
          }
          cursorX += w;
        }
      }

      if (b.type !== "columns" && (b.children ?? []).length > 0) {
        const hit = hitNestedChildren(b, box.y);
        if (hit) return hit;
      }

      if (!draggedIsColumns && b.type !== "columns") {
        const contentLeft = box.x + (embedded() ? 0 : 36);
        const rightEdge = box.x + box.width;
        if (local.x >= contentLeft && local.x <= contentLeft + 24) {
          return { kind: "column-left", targetBlockId: b.id };
        }
        if (local.x >= rightEdge - 24 && local.x <= rightEdge + 8) {
          return { kind: "column-right", targetBlockId: b.id };
        }
      }

      return local.y < box.y + box.height * 0.5 ? { kind: "before", targetBlockId: b.id } : { kind: "after", targetBlockId: b.id };
    }

    const first = vis[0];
    const last = vis.at(-1);
    const firstBox = first !== undefined ? layouts.get(first.id) : undefined;
    if (first !== undefined && firstBox && local.y < firstBox.y && first.id !== draggedId) {
      return { kind: "before", targetBlockId: first.id };
    }
    if (last !== undefined && last.id !== draggedId) {
      return { kind: "after", targetBlockId: last.id };
    }
    return undefined;
  };

  const handleStartDragBlock = (blockId: string, pagePosition: { readonly x: number; readonly y: number }, shiftKey: boolean) => {
    if (shiftKey) {
      handleSelectBlockPress(blockId, true);
      return;
    }
    refreshListPageOrigin();
    draggingBlock.set({ draggedId: blockId, startX: pagePosition.x, startY: pagePosition.y, active: false });
    dropTarget.set(undefined);
  };

  const handleUpdateBlock = (id: string, next: DocBlock) => {
    const cur = untracked(blocks);
    const prevBlock = findBlockById(cur, id);
    const typeChanged = prevBlock !== undefined && prevBlock.type !== next.type;
    commitBlocks(replaceBlockById(cur, id, () => next));
    if (prevBlock?.type === "prose" && next.type === "baseEmbed" && next.noteId === "" && isReviewSlashIntent(prevBlock.text)) {
      materializeReviewTableForBlock(next.id);
    }
    if (typeChanged && untracked(focusedBlockId) === id) {
      requestFocus({ blockId: next.id, caret: "end" });
    }
  };

  const handleInsertBefore = (beforeId: string, newBlock: DocBlock) => {
    const next = insertBlockBefore(untracked(blocks), beforeId, newBlock);
    requestFocus({ blockId: newBlock.id, caret: "start" });
    commitBlocks(next);
  };

  const handleInsertAfter = (afterId: string, newBlock: DocBlock) => {
    const cur = untracked(blocks);
    const afterBlock = findBlockById(cur, afterId);
    const next = insertBlockAfter(cur, afterId, newBlock);
    requestFocus({ blockId: newBlock.id, caret: "start" });
    commitBlocks(next);
    if (afterBlock?.type === "prose" && newBlock.type === "baseEmbed" && newBlock.noteId === "" && isReviewSlashIntent(afterBlock.text)) {
      materializeReviewTableForBlock(newBlock.id);
    }
  };

  const handleSplitBlock = (id: string, selStart: number, selEnd: number) => {
    const res = splitBlockAtSelection(untracked(blocks), id, selStart, selEnd);
    if (!res) return;
    requestFocus(res.focus);
    commitBlocks(res.blocks);
  };

  const handleSplitListItem = (id: string, beforeMarkdown: string, afterMarkdown: string) => {
    const res = splitListItem(untracked(blocks), id, beforeMarkdown, afterMarkdown);
    if (!res) return;
    requestFocus(res.focus);
    commitBlocks(res.blocks);
  };

  const handleIndentBlock = (id: string, outdent: boolean) => {
    const cur = untracked(blocks);
    const next = outdent ? outdentBlock(cur, id) : indentBlock(cur, id);
    if (!next) return;
    requestFocus({ blockId: id, caret: "end" });
    commitBlocks(next);
  };

  const handleMergeBackward = (id: string) => {
    const res = mergeBlockBackward(untracked(blocks), id);
    if (!res) return;
    if (res.blocks.length === 0) {
      const fresh: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
      requestFocus({ blockId: fresh.id, caret: 0 });
      commitBlocks([fresh]);
      return;
    }
    commitBlocks(res.blocks);
    requestFocus(res.focus);
  };

  const handleAppendTail = () => {
    const cur = untracked(blocks);
    const tailId = cur.at(-1)?.id;
    const newBlock: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
    const next = insertBlockAfter(cur, tailId, newBlock);
    requestFocus({ blockId: newBlock.id, caret: "start" });
    blocks.set(next);
    if (props.onAppendBlock && !untracked(dirty)) {
      void props.onAppendBlock(newBlock, tailId);
    } else {
      commitBlocks(next);
    }
  };

  const handleMoveBlock = (id: string, direction: "up" | "down") => {
    commitBlocks(moveBlockById(untracked(blocks), id, direction));
  };

  const handleDuplicateBlock = (id: string) => {
    commitBlocks(duplicateBlockById(untracked(blocks), id));
  };

  const handleDeleteBlock = (id: string) => {
    const cur = untracked(blocks);
    const prevId = neighborBlockId(cur, id, "prev");
    const next = deleteBlockById(cur, id);
    if (next.length === 0) {
      const fresh: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
      requestFocus({ blockId: fresh.id, caret: 0 });
      commitBlocks([fresh]);
      return;
    }
    commitBlocks(next);
    if (prevId !== undefined) requestFocus({ blockId: prevId, caret: "end" });
  };

  const handleFocusAdjacent = (id: string, dir: "prev" | "next") => {
    const target = neighborBlockId(untracked(blocks), id, dir);
    if (target !== undefined) {
      requestFocus({ blockId: target, caret: dir === "prev" ? "end" : "start" });
    }
  };

  const titleFocused = signal(false);
  let titleInput: InputRef | undefined;
  const commitTitleRename = () => {
    const trimmed = untracked(titleDraft).trim();
    if (trimmed && trimmed !== props.note.title) {
      void props.onRenameTitle?.(trimmed);
    }
  };

  const handleSelectAnnotation = (blockId: string, annId: string | undefined, baseRowId?: string) => {
    if (annId === undefined) {
      activeAnnotationLink.set(undefined);
      return;
    }
    activeAnnotationLink.set({ annotationId: annId, baseRowId, mediaBlockId: blockId });
  };

  const handleJumpToBaseRow = (rowId: string, annId: string) => {
    const baseBlock = untracked(visibleBlocks).find((b) => b.type === "baseEmbed");
    const curRef = untracked(annotationIndex).byAnnotationId.get(annId);
    activeAnnotationLink.set({
      annotationId: annId,
      baseRowId: rowId,
      mediaBlockId: curRef?.blockId,
    });
    if (baseBlock !== undefined) {
      highlightedBlockId.set(baseBlock.id);
    }
  };

  const handleSelectReviewRow = (rowId: string, ref?: DocAnnotationRef) => {
    const resolved = ref ?? untracked(annotationIndex).byBaseRowId.get(rowId);
    if (resolved !== undefined) {
      activeAnnotationLink.set({
        annotationId: resolved.annotation.id,
        baseRowId: rowId,
        mediaBlockId: resolved.blockId,
      });
      highlightedBlockId.set(resolved.blockId);
    } else {
      activeAnnotationLink.set({ baseRowId: rowId });
    }
  };

  const handleCreateIssueFromAnnotation = async (ann: MediaAnnotation, blockId: string): Promise<IssueId | undefined> => {
    if (!props.onCreateIssueFromBlock) return undefined;
    return props.onCreateIssueFromBlock(`[#${ann.number}] ${ann.title}`, blockId);
  };

  const outgoingCount = () => props.links?.outgoing.length ?? 0;
  const backlinksCount = () => props.links?.backlinks.length ?? 0;
  let docRootRef: ViewRef | undefined;
  let blocksListRef: ViewRef | undefined;
  useVdpNode({ testId: "note-block-doc-view", role: "region", getRef: () => docRootRef });
  useVdpNode({ testId: "doc-blocks-list", role: "list", getRef: () => blocksListRef });
  useVdpNode({
    testId: "doc-editor-probe",
    role: "status",
    text: () => JSON.stringify(probeSnapshot),
  });
  const lightboxMediaRawSrc = computed(() => {
    const mediaId = lightboxMediaBlockId();
    if (mediaId === undefined) return "";
    const blk = findBlockById(blocks(), mediaId);
    return blk !== undefined && blk.type === "media" ? blk.src : "";
  });
  const lightboxMediaResolvedSrc = useResolvedNoteMediaSrc(lightboxMediaRawSrc, () => props.note.id);
  const lightboxPictures = computed((): readonly Picture[] => {
    const mediaId = lightboxMediaBlockId();
    if (mediaId !== undefined) {
      const blk = findBlockById(blocks(), mediaId);
      if (blk !== undefined && blk.type === "media" && blk.src.trim() !== "") {
        const resolved = lightboxMediaResolvedSrc() ?? blk.src;
        return [
          {
            src: resolved,
            name: blk.caption || blk.src,
            renderOverlay: (frame) => {
              const liveBlk = () => {
                const found = findBlockById(blocks(), mediaId);
                return found?.type === "media" ? found : undefined;
              };
              const liveAnns = () => liveBlk()?.annotations ?? [];
              return (
                <MediaAnnotationOverlay
                  scopeId={`lb-${mediaId}`}
                  annotations={liveAnns()}
                  containerWidth={frame().width}
                  containerHeight={frame().height}
                  naturalWidth={frame().naturalWidth}
                  naturalHeight={frame().naturalHeight}
                  showOverlay
                  unresolvedOnly={false}
                  selectedId={activeAnnotationLink()?.annotationId}
                  issues={props.issues}
                  onSelect={(annId) => {
                    const found = annId !== undefined ? liveAnns().find((a) => a.id === annId) : undefined;
                    handleSelectAnnotation(mediaId, annId, found?.baseRowId);
                  }}
                  onChange={(next) => {
                    const current = liveBlk();
                    if (current !== undefined) handleUpdateBlock(mediaId, { ...current, annotations: [...next] });
                  }}
                  onOpenIssue={props.onOpenIssue}
                  onCreateIssue={props.onCreateIssueFromBlock ? (ann) => handleCreateIssueFromAnnotation(ann, mediaId) : undefined}
                  onJumpToBaseRow={(rowId, annId) => {
                    lightboxMediaBlockId.set(undefined);
                    handleJumpToBaseRow(rowId, annId);
                  }}
                />
              );
            },
          },
        ];
      }
    }
    const pic = lightboxPicture();
    return pic !== undefined ? [pic] : [];
  });

  const embedded = () => props.embedded === true;
  // Blocks start their text 44px in (BlockItem's pl-11, the drag gutter); the title and the rows around them start there too.
  const contentInsetClass = () => (embedded() ? "" : "pl-11");
  const bodyContent = (
    <>
      <If when={!embedded()}>
        <DocCoverBanner
          note={effectiveNote()}
          onOpenAiImage={() => aiImagePromptState.set({ afterBlockId: undefined, defaultSetAsCover: true })}
          onCoverUpdated={(next) => coverOverride.set({ cover: next })}
        />

        <View class="mb-2 flex-row items-center justify-between gap-3 pl-11 pr-1">
          <EditSession
            active={titleFocused()}
            name="doc-title"
            inside={() => titleInput}
            onCommit={() => {
              commitTitleRename();
              titleInput?.blur();
            }}
            onCancel={() => {
              titleDraft.set(untracked(() => props.note.title));
              titleInput?.blur();
            }}
          />
          <Input
            ref={(el) => {
              titleInput = el;
            }}
            testID="doc-title-input"
            accessibilityLabel={t("web.note.page.title")}
            value={titleDraft()}
            placeholder={t("web.note.page.title")}
            multiline
            scrollbar={false}
            submitBehavior="submit"
            onChange={(e) => titleDraft.set(e.value)}
            onSubmit={commitTitleRename}
            onFocus={() => titleFocused.set(true)}
            onBlur={() => titleFocused.set(false)}
            class="min-w-0 flex-1 bg-transparent px-0 text-3xl font-bold leading-tight text-ink placeholder:text-faint"
          />
          <View class="shrink-0 flex-row items-center gap-2">
            <If when={dirty() || saving()}>
              <Text testID="doc-save-status" class="text-2xs text-faint">
                {saving() ? t("web.note.page.syncing") : t("web.note.page.syncPending")}
              </Text>
            </If>
            <If when={stats().slideCount > 1 && props.onOpenPresenter !== undefined}>
              {/* An icon, not a labelled button: a label here pushed the title's last character onto a line of its own. */}
              <IconButton icon="present" size={16} label={t("web.note.doc.presenter")} testid="doc-presenter-btn" onClick={() => props.onOpenPresenter?.()} />
            </If>
          </View>
        </View>
      </If>

      <If when={aiImagePromptState()}>
        {(aiState) => (
          <View class={`pr-1 ${contentInsetClass()}`}>
            <AiImageCard
              note={effectiveNote()}
              afterBlockId={aiState().afterBlockId}
              defaultSetAsCover={aiState().defaultSetAsCover}
              onImported={(res) => {
                if (res.cover !== undefined) coverOverride.set({ cover: res.cover });
              }}
              onDismiss={() => aiImagePromptState.set(undefined)}
            />
          </View>
        )}
      </If>

      <If when={selectedBlockIds().size > 0}>
        <View
          testID="doc-batch-bar"
          class={`flex-row flex-wrap items-center justify-between gap-2 rounded-lg border border-line-strong bg-elevated px-2.5 py-1.5 shadow-float ${contentInsetClass()}`}
        >
          <View class="flex-row items-center gap-2">
            <Text testID="doc-batch-count" class="text-xs font-semibold text-ink">
              {t("web.note.doc.batchSelected", { n: selectedBlockIds().size })}
            </Text>
          </View>
          <View class="flex-row flex-wrap items-center gap-1">
            <Button size="compact" tone="quiet" icon="moveUp" testID="doc-batch-move-up" onPress={() => handleBatchMove("up")}>
              {t("web.note.doc.batchMoveUp")}
            </Button>
            <Button size="compact" tone="quiet" icon="moveDown" testID="doc-batch-move-down" onPress={() => handleBatchMove("down")}>
              {t("web.note.doc.batchMoveDown")}
            </Button>
            <Button size="compact" tone="quiet" icon="copy" testID="doc-batch-duplicate" onPress={handleBatchDuplicate}>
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
                        handleBatchTurnInto(opt().type, {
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
            <Button size="compact" tone="quiet" icon="copy" testID="doc-batch-copy-md" onPress={handleBatchCopyMarkdown}>
              {t("web.note.doc.batchCopyMd")}
            </Button>
            <Button size="compact" tone="danger" icon="delete" testID="doc-batch-delete" onPress={handleBatchDelete}>
              {t("web.note.doc.batchDelete")}
            </Button>
            <Button
              size="compact"
              tone="quiet"
              icon="close"
              testID="doc-batch-clear"
              onPress={() => {
                selectedBlockIds.set(new Set());
                selectionAnchorId.set(undefined);
              }}
            />
          </View>
        </View>
      </If>

      <If
        when={visibleBlocks().length > 0}
        else={
          // Until the structure loads an empty list means "not here yet", not "empty"; an add button here would insert into a full doc.
          <If when={props.docView !== undefined} else={<SkeletonLines testID="doc-loading" rows={4} gap="md" class={`py-4 ${contentInsetClass()}`} />}>
            <Pressable
              testID="doc-empty-add-btn"
              accessibilityLabel={t("web.note.doc.addBlock")}
              onPress={handleAppendTail}
              class={`py-2 ${contentInsetClass()}`}
            >
              <Text class="text-base text-faint">{t("web.note.doc.emptyHint")}</Text>
            </Pressable>
          </If>
        }
      >
        <View
          class="relative w-full min-w-0"
          onPressDown={(e) => {
            if (untracked(draggingBlock)) return;
            refreshListPageOrigin();
            const local = resolveListLocalPoint(e.pagePosition);
            if (!local) return;
            const hit = findBlockAtLocalY(local.y);
            if (!hit) return;
            if (e.modifiers.shift) {
              handleSelectBlockPress(hit.id, true);
              return;
            }
            pointerSelecting.set({ anchorId: hit.id, active: false, startY: e.pagePosition.y });
          }}
          onMouseMove={(e) => {
            const drag = untracked(draggingBlock);
            if (drag) {
              const movedDist = Math.hypot(e.pagePosition.x - drag.startX, e.pagePosition.y - drag.startY);
              if (!drag.active && movedDist >= 4) {
                draggingBlock.set({ ...drag, active: true });
              }
              if (drag.active || movedDist >= 4) {
                dropTarget.set(computeDropTargetAtPoint(drag.draggedId, e.pagePosition));
              }
              return;
            }
            const selDrag = untracked(pointerSelecting);
            if (selDrag) {
              if (!selDrag.active && Math.abs(e.pagePosition.y - selDrag.startY) >= 12) {
                pointerSelecting.set({ ...selDrag, active: true });
              }
              if (selDrag.active || Math.abs(e.pagePosition.y - selDrag.startY) >= 12) {
                const local = resolveListLocalPoint(e.pagePosition);
                if (!local) return;
                const hit = findBlockAtLocalY(local.y);
                if (hit) {
                  selectionAnchorId.set(selDrag.anchorId);
                  selectedBlockIds.set(selectContiguousBlockIds(untracked(blocks), selDrag.anchorId, hit.id));
                }
              }
            }
          }}
          onMouseUp={(e) => {
            const drag = untracked(draggingBlock);
            if (drag) {
              const target = untracked(dropTarget) ?? (drag.active ? computeDropTargetAtPoint(drag.draggedId, e.pagePosition) : undefined);
              draggingBlock.set(undefined);
              dropTarget.set(undefined);
              if (drag.active && target) {
                commitBlocks(moveBlockToDropTarget(untracked(blocks), drag.draggedId, target));
              }
              return;
            }
            if (untracked(pointerSelecting)) {
              pointerSelecting.set(undefined);
            }
          }}
          onMouseLeave={() => {
            if (untracked(pointerSelecting)) pointerSelecting.set(undefined);
          }}
        >
          <SelectionLayer
            active={selectedBlockIds().size > 0}
            name="doc-blocks"
            inside={() => blocksListRef}
            onClear={() => {
              selectedBlockIds.set(new Set());
              selectionAnchorId.set(undefined);
            }}
          />
          <View
            ref={(el) => {
              blocksListRef = el;
            }}
            onLayout={() => {
              refreshListPageOrigin();
            }}
            testID="doc-blocks-list"
            class="w-full min-w-0 gap-0"
          >
            <Each of={visibleBlocks()} key={(b) => b.id}>
              {(b, idx) => {
                const ordinal = () => topLevelOrdinals()[idx()] ?? 0;
                const isEnteringStart = () => enteringStartIds().has(b().id);
                const wrapperTransform = () => (isEnteringStart() ? "translate-y-1 opacity-0" : "translate-y-0 opacity-100");
                return (
                  <View
                    onLayout={(e) => {
                      const id = b().id;
                      const x = e.bounds.origin.x;
                      const y = e.bounds.origin.y;
                      const width = e.bounds.size.width;
                      const height = e.bounds.size.height;
                      const prev = untracked(blockLayouts).get(id);
                      if (
                        prev &&
                        Math.abs(prev.x - x) <= 0.5 &&
                        Math.abs(prev.y - y) <= 0.5 &&
                        Math.abs(prev.width - width) <= 0.5 &&
                        Math.abs(prev.height - height) <= 0.5
                      )
                        return;
                      const next = new Map(untracked(blockLayouts));
                      next.set(id, { x, y, width, height });
                      blockLayouts.set(next);
                      refreshListPageOrigin();
                    }}
                    // The focused block's slash and link menus hang over the blocks below it, so it paints above its later siblings.
                    class={`min-w-0 ${focusedBlockId() === b().id ? "z-20" : ""} ${motionClass("transition-opacity duration-200 ease-out")} ${wrapperTransform()}`}
                  >
                    <BlockItem
                      block={b()}
                      prevBlock={visibleBlocks()[idx() - 1]}
                      ordinal={ordinal()}
                      allBlocks={visibleBlocks()}
                      slideIndices={slideIndices()}
                      note={props.note}
                      notes={props.notes}
                      issues={props.issues}
                      focusedBlockId={focusedBlockId()}
                      focusRequest={focusRequest()}
                      highlighted={highlightedBlockId() === b().id}
                      selected={selectedBlockIds().has(b().id)}
                      dropTarget={dropTarget()}
                      blockSuggestion={suggestionByBlockId().get(b().id)}
                      presences={props.presences}
                      embedded={embedded()}
                      compactGutter={embedded()}
                      isSelectedFn={(id) => selectedBlockIds().has(id)}
                      suggestionForFn={(id) => suggestionByBlockId().get(id)}
                      getGapFromPrevBlockBottom={getGapFromPrevBlockBottom}
                      onFocusBlock={handleNativeFocusBlock}
                      onRequestFocus={requestFocus}
                      onFocusAdjacent={handleFocusAdjacent}
                      onExtendSelection={handleExtendSelection}
                      onSplitBlock={handleSplitBlock}
                      onMergeBackward={handleMergeBackward}
                      onSplitListItem={handleSplitListItem}
                      onIndentBlock={handleIndentBlock}
                      onPopupOpen={handlePopupOpen}
                      titleEchoBlockId={props.docView?.titleEchoBlockId}
                      onUpdateBlock={handleUpdateBlock}
                      onInsertBefore={handleInsertBefore}
                      onInsertAfter={handleInsertAfter}
                      onMoveBlock={handleMoveBlock}
                      onDuplicateBlock={handleDuplicateBlock}
                      onDeleteBlock={handleDeleteBlock}
                      onPasteMarkdownBlocks={handlePasteMarkdownBlocks}
                      onRegisterCaretResolver={handleRegisterCaretResolver}
                      onUndoFallback={handleUndo}
                      onRedoFallback={handleRedo}
                      onStartDragBlock={handleStartDragBlock}
                      onSelectBlockPress={handleSelectBlockPress}
                      onRemoveColumn={handleRemoveColumn}
                      onUnstackColumns={handleUnstackColumns}
                      onBlockLayout={(id, bounds) => {
                        const prev = untracked(nestedBlockLayouts).get(id);
                        if (
                          prev &&
                          Math.abs(prev.x - bounds.x) <= 0.5 &&
                          Math.abs(prev.y - bounds.y) <= 0.5 &&
                          Math.abs(prev.width - bounds.width) <= 0.5 &&
                          Math.abs(prev.height - bounds.height) <= 0.5
                        ) {
                          return;
                        }
                        const next = new Map(untracked(nestedBlockLayouts));
                        next.set(id, bounds);
                        nestedBlockLayouts.set(next);
                      }}
                      onColumnLayout={(columnId, bounds) => {
                        const key = columnId;
                        const prev = untracked(columnLayouts).get(key);
                        if (
                          prev &&
                          Math.abs(prev.x - bounds.x) <= 0.5 &&
                          Math.abs(prev.y - bounds.y) <= 0.5 &&
                          Math.abs(prev.width - bounds.width) <= 0.5 &&
                          Math.abs(prev.height - bounds.height) <= 0.5
                        ) {
                          return;
                        }
                        const next = new Map(untracked(columnLayouts));
                        next.set(key, bounds);
                        columnLayouts.set(next);
                      }}
                      onAcceptSuggestion={handleAcceptSuggestion}
                      onRejectSuggestion={handleRejectSuggestion}
                      onCreateIssueFromBlock={props.onCreateIssueFromBlock}
                      onOpenNote={props.onOpenNote}
                      onOpenIssue={props.onOpenIssue}
                      outlineShown={!embedded() && showOutlineRail()}
                      onScrollToBlock={(targetId) => {
                        highlightedBlockId.set(targetId);
                        requestFocus({ blockId: targetId, caret: "end" });
                      }}
                      onOpenLightbox={(pic) => {
                        lightboxMediaBlockId.set(undefined);
                        lightboxPicture.set(pic);
                      }}
                      onOpenMediaLightbox={(blockId) => {
                        lightboxPicture.set(undefined);
                        lightboxMediaBlockId.set(blockId);
                      }}
                      annotationIndex={annotationIndex()}
                      selectedAnnotationId={activeAnnotationLink()?.annotationId}
                      highlightedBaseRowId={activeAnnotationLink()?.baseRowId}
                      onSelectAnnotation={handleSelectAnnotation}
                      onJumpToBaseRow={handleJumpToBaseRow}
                      onSelectReviewRow={handleSelectReviewRow}
                      onCreateIssueFromAnnotation={props.onCreateIssueFromBlock ? handleCreateIssueFromAnnotation : undefined}
                      onRequestAiImage={(afterId) => aiImagePromptState.set({ afterBlockId: afterId, defaultSetAsCover: false })}
                      onEditorTelemetry={telemetryHandler}
                    />
                  </View>
                );
              }}
            </Each>
          </View>
          <View class="pointer-events-none absolute inset-0 overflow-visible">
            <Each
              of={filterRemotePresences(props.presences ?? []).filter((p) => {
                const targetId = p.nodeId ?? p.selector;
                return targetId !== undefined && collectBlockIds(visibleBlocks()).has(targetId);
              })}
              key={(p) => p.id}
            >
              {(p) => {
                const resolvedPlacement = computed(() => {
                  const targetId = p().nodeId ?? p().selector ?? "";
                  const box = blockLayouts().get(targetId) ?? nestedBlockLayouts().get(targetId);
                  caretResolversRevision();
                  const resolver = caretResolvers.get(targetId);
                  const glyphRect = resolver?.(p().offset ?? 0);
                  const listOrigin = listPageOrigin();

                  let caretTop = box ? Math.round(box.y + Math.min(20, Math.max(6, box.height * 0.25))) : 16;
                  let caretLeft = (box?.x ?? 0) + (embedded() ? 0 : 44);
                  let caretHeight = 20;

                  if (glyphRect && listOrigin && glyphRect.y >= listOrigin.y - 4) {
                    caretTop = Math.max(0, Math.round(glyphRect.y - listOrigin.y));
                    caretLeft = Math.max(0, Math.round(glyphRect.x - listOrigin.x));
                    caretHeight = Math.max(14, Math.round(glyphRect.height));
                  } else if (glyphRect && box) {
                    caretTop = Math.max(0, Math.round(box.y + glyphRect.y));
                    caretLeft = Math.max(0, Math.round(box.x + (embedded() ? 0 : 44) + glyphRect.x));
                    caretHeight = Math.max(14, Math.round(glyphRect.height));
                  }

                  return { caretTop, caretLeft, caretHeight };
                });
                const labelPlacement = computed(() =>
                  caretLabelPlacement({ top: resolvedPlacement().caretTop, left: resolvedPlacement().caretLeft, height: resolvedPlacement().caretHeight }),
                );
                return (
                  <>
                    <CollaboratorCaretLine
                      peer={p()}
                      testIdPrefix="doc-presence"
                      height={resolvedPlacement().caretHeight}
                      class="pointer-events-none absolute"
                      style={{ top: resolvedPlacement().caretTop, left: resolvedPlacement().caretLeft }}
                    />
                    <If when={openPopups().size === 0}>
                      <CollaboratorCaretLabel
                        peer={p()}
                        testIdPrefix="doc-presence-badge"
                        motionKey={`${p().nodeId ?? p().selector ?? ""}:${p().offset ?? 0}:${p().endOffset ?? ""}`}
                        below={labelPlacement().below}
                        style={{ top: labelPlacement().top, left: labelPlacement().left }}
                      />
                    </If>
                  </>
                );
              }}
            </Each>
          </View>
        </View>
      </If>

      <View class={`flex-row items-center justify-between gap-2 pr-1 ${contentInsetClass()}`}>
        <View
          role="button"
          testID="doc-append-block-btn"
          accessibilityLabel={t("web.note.doc.addBlock")}
          onPress={handleAppendTail}
          class="group relative h-6 flex-1"
        >
          <View class="absolute top-0.5 -left-1 flex-row items-center gap-1 rounded-sm px-1 py-0.5 opacity-0 hover:bg-hover group-hover:opacity-100 focus:opacity-100">
            <Icon name="add" size={12} tone="faint" />
            <Text class="text-xs text-faint">{t("web.note.doc.addBlock")}</Text>
          </View>
        </View>
        <If when={embedded() && (dirty() || saving())}>
          <Text testID="doc-save-status" class="shrink-0 text-2xs text-faint">
            {saving() ? t("web.note.page.syncing") : t("web.note.page.syncPending")}
          </Text>
        </If>
      </View>

      <If when={backlinksCount() > 0 || outgoingCount() > 0}>
        <>
          <View class={`pr-1 ${contentInsetClass()}`}>
            <Pressable role="region" testID="doc-links-panel" class={`${embedded() ? "mt-5 pt-4" : "mt-10 pt-6"} gap-3 border-t border-line`}>
              <View
                role="button"
                testID="doc-links-toggle"
                accessibilityState={{ expanded: linksOpen() }}
                onPress={() => linksOpen.set(!linksOpen())}
                class="flex-row items-center gap-2"
              >
                <Icon name={linksOpen() ? "choose" : "expand"} size={12} tone="faint" />
                <Text class="text-xs font-semibold text-muted">{t("web.note.links.backlinks", { n: backlinksCount() })}</Text>
                <Text class="text-xs text-faint">·</Text>
                <Text class="text-xs font-medium text-faint">{t("web.note.links.outgoing", { n: outgoingCount() })}</Text>
              </View>
              <If when={linksOpen()}>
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
        </>
      </If>
    </>
  );

  let docScrollRef: ScrollRef | undefined;
  const scrollToOutlineBlock = (blockId: string) => {
    highlightedBlockId.set(blockId);
    const box = untracked(blockLayouts).get(blockId);
    if (box) {
      docScrollRef?.scrollTo({ y: Math.max(0, box.y - 24), animated: false });
    }
    requestFocus({ blockId, caret: "end" });
  };

  return (
    <NoteMediaProvider noteId={() => props.note.id}>
      <View
        ref={
          isVdpEnabled()
            ? (el) => {
                docRootRef = el;
              }
            : undefined
        }
        testID="note-block-doc-view"
        onLayout={(e) => {
          const w = Math.floor(e.bounds.size.width);
          if (w !== untracked(docAreaWidth)) docAreaWidth.set(w);
        }}
        class={embedded() ? "w-full min-w-0" : "relative min-h-0 flex-1 flex-row bg-page"}
      >
        <If
          when={embedded()}
          else={
            <Scroll
              ref={(el) => {
                docScrollRef = el;
              }}
              class="min-h-0 flex-1"
              contentClass="mx-auto w-full max-w-3xl gap-3 pr-12 pl-4 pt-10 pb-24"
            >
              {bodyContent}
            </Scroll>
          }
        >
          <View class="w-full min-w-0 gap-2">{bodyContent}</View>
        </If>

        <If when={!embedded() && showOutlineRail()}>
          <View testID="doc-outline-rail" class="absolute top-0 right-0 w-44 pt-10 pr-4">
            <View class="w-full min-w-0 gap-1 border-l border-line pl-3">
              <Text class="mb-1 text-2xs font-semibold text-faint">{t("web.note.doc.outline")}</Text>
              <Each of={outlineEntries()} key={(entry) => entry.blockId}>
                {(entry) => {
                  const active = () => highlightedBlockId() === entry().blockId || focusedBlockId() === entry().blockId;
                  return (
                    <Pressable
                      role="button"
                      testID={`doc-outline-item-${entry().blockId}`}
                      onPress={() => scrollToOutlineBlock(entry().blockId)}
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
        </If>

        <Lightbox
          pictures={lightboxPictures()}
          at={lightboxPictures().length > 0 ? 0 : undefined}
          onAt={(at) => {
            if (at === undefined) {
              lightboxPicture.set(undefined);
              lightboxMediaBlockId.set(undefined);
            }
          }}
        />
      </View>
    </NoteMediaProvider>
  );
}
