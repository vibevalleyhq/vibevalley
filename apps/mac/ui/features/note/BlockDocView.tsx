import { cleanup, computed, effect, host, keymap, Scroll, signal, Text, untracked, View, type ScrollRef, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import type {
  DocBlock,
  DocView,
  EntityLinkListResult,
  Issue,
  IssueId,
  MediaAnnotation,
  Note,
  NoteCover,
  NoteId,
  NotePresence,
  Suggestion,
  SuggestionId,
} from "@vibevalley/protocol";

import { Icon } from "../../design/Icon";
import { SelectionLayer } from "../../design/Layer";
import { Pressable } from "../../design/layout";
import { Lightbox, type Picture } from "../../design/Lightbox";
import { motionClass, motionOff } from "../../design/motion";
import { SkeletonLines } from "../../design/Skeleton";
import { api, reasonOf } from "../../infra/api";
import { encodeCompactJson } from "../../infra/base/json";
import { useTimeout } from "../../infra/base/timer";
import { deepEqual } from "../../infra/query/cache";
import { docListOrdinals } from "../../infra/rich";
import { reportIgnored } from "../../infra/uiLogger";
import { isVdpEnabled, useVdpNode } from "../../infra/vdpProbe";
import type { BlockEditorCaretRect, RegisterCaretResolver } from "./doc/blockEditorShared";
import { BlockDocContext, BlockItem, type BlockEditorProbeSnapshot, type BlockEditorTelemetryPatch, type FocusRequest } from "./doc/BlockItem";
import {
  type BlockFocusTarget,
  type BlockSuggestionDiff,
  collectBlockIds,
  computeDocMutationOps,
  computeDocStats,
  computeSlideIndices,
  extractBlockSuggestions,
  extractTocEntries,
  findBlockById,
  LocalDocUndoStack,
  makeBlockId,
  replaceBlockById,
} from "./doc/docOps";
import { buildDocAnnotationIndex, type DocAnnotationRef } from "./doc/mediaAnnotationModel";
import { NoteMediaProvider, useResolvedNoteMediaSrc } from "./doc/resolveMediaSrc";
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
  readonly readOnly?: boolean | undefined;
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

import { createBlockDocPointerController, updateLayoutMap } from "./doc/blockDocDropTarget";
import { createBlockDocMutations } from "./doc/blockDocHandlers";
import { buildDocLightboxPictures, DocCoverTitleHeader } from "./doc/BlockDocHeader";
import { DocBatchBar, DocLinksPanel, DocOutlineRail } from "./doc/BlockDocPanels";
import { BlockDocPresenceOverlay } from "./doc/BlockDocPresenceOverlay";

const SAVE_DEBOUNCE_MS = 350;

const EMPTY_BLOCK_LAYOUTS: ReadonlyMap<string, BlockBoxLayout> = new Map();

export function BlockDocView(props: BlockDocViewProps) {
  const blocks = signal<readonly DocBlock[]>(untracked(() => props.docView?.blocks ?? []));
  const titleDraft = signal(untracked(() => props.note.title));
  const focusedBlockId = signal<string | undefined>(undefined);
  const focusRequest = signal<FocusRequest | undefined>(undefined);
  const highlightedBlockId = signal<string | undefined>(undefined);
  const selectedBlockIds = signal<ReadonlySet<string>>(new Set());
  const selectionAnchorId = signal<string | undefined>(undefined);
  const enteringStartIds = signal<ReadonlySet<string>>(new Set());
  const blockLayouts = signal<ReadonlyMap<string, BlockBoxLayout>>(EMPTY_BLOCK_LAYOUTS);
  const nestedBlockLayouts = signal<ReadonlyMap<string, BlockBoxLayout>>(EMPTY_BLOCK_LAYOUTS);
  const columnLayouts = signal<ReadonlyMap<string, BlockBoxLayout>>(EMPTY_BLOCK_LAYOUTS);
  let blocksListRef: ViewRef | undefined;
  const embedded = () => props.embedded === true;
  const isReadOnly = () => props.readOnly === true;
  const pointer = createBlockDocPointerController({
    blocks,
    visibleBlocks: () => visibleBlocks(),
    blockLayouts,
    nestedBlockLayouts,
    columnLayouts,
    embedded,
    getListRef: () => blocksListRef,
    selectedBlockIds,
    selectionAnchorId,
    onSelectBlockPress: (blockId, shiftKey) => handleSelectBlockPress(blockId, shiftKey),
    commitBlocks: (next) => commitBlocks(next),
  });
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
  let syncedSeq = untracked(() => props.note.seq);
  let syncedDocRef: readonly DocBlock[] | undefined = untracked(() => props.docView?.blocks);
  let syncedSnapshot: readonly DocBlock[] = untracked(() => props.docView?.blocks ?? []);
  let knownBlockIds = new Set<string>(collectBlockIds(syncedSnapshot));
  let inFlightSaveCount = 0;

  effect(() => {
    const incomingNoteId = props.note.id;
    const incomingSeq = props.note.seq;
    const incomingTitle = props.note.title;
    const incomingBlocks = props.docView?.blocks;
    if (incomingNoteId !== syncedNoteId) {
      if (untracked(dirty)) {
        const prevNoteId = syncedNoteId;
        const prevSnapshot = untracked(blocks);
        const prevOps = computeDocMutationOps(syncedSnapshot, prevSnapshot);
        if (prevOps.length > 0 && host.available()) {
          void api.note.doc.applyOps({ id: prevNoteId, ops: prevOps }).catch((err: unknown) => reportIgnored("blockDoc.flushOnSwitch", err));
        } else {
          void Promise.resolve(props.onSaveDoc({ version: 1, blocks: prevSnapshot })).catch((err: unknown) => reportIgnored("blockDoc.flushOnSwitch", err));
        }
      }
      syncedNoteId = incomingNoteId;
      syncedSeq = incomingSeq;
      syncedDocRef = incomingBlocks;
      syncedSnapshot = incomingBlocks ?? [];
      knownBlockIds = new Set(collectBlockIds(syncedSnapshot));
      inFlightSaveCount = 0;
      undoStack.clear();
      caretResolvers.clear();
      selectedBlockIds.set(new Set());
      selectionAnchorId.set(undefined);
      pointer.reset();
      enteringStartIds.set(new Set());
      blockLayouts.set(EMPTY_BLOCK_LAYOUTS);
      nestedBlockLayouts.set(EMPTY_BLOCK_LAYOUTS);
      columnLayouts.set(EMPTY_BLOCK_LAYOUTS);
      titleDraft.set(incomingTitle);
      blocks.set(incomingBlocks ?? []);
      dirty.set(false);
      saveError.set(undefined);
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
      const sameContent =
        syncedDocRef !== undefined && incomingSeq === syncedSeq && prevBlocks.length === incomingBlocks.length
          ? true
          : prevBlocks.length === incomingBlocks.length && deepEqual(prevBlocks, incomingBlocks);
      const hadPrevDoc = syncedDocRef !== undefined;
      const incomingIds = collectBlockIds(incomingBlocks);
      const addedIds = hadPrevDoc && !sameContent ? [...incomingIds].filter((id) => !knownBlockIds.has(id)) : [];
      knownBlockIds = new Set(incomingIds);
      syncedSeq = incomingSeq;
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

  const saveError = signal<string | undefined>(undefined);

  const flushSave = async () => {
    if (isReadOnly() || !untracked(dirty)) return;
    const snapshot = untracked(blocks);
    const ops = computeDocMutationOps(syncedSnapshot, snapshot);
    inFlightSaveCount += 1;
    saving.set(true);
    saveError.set(undefined);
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
      if (untracked(blocks) === snapshot) {
        dirty.set(false);
      }
    } catch (err) {
      dirty.set(true);
      saveError.set(reasonOf(err));
    } finally {
      inFlightSaveCount -= 1;
      saving.set(false);
    }
  };

  const commitBlocks = (next: readonly DocBlock[], opts?: { readonly skipUndoPush?: boolean | undefined }) => {
    if (isReadOnly()) return;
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

  const {
    handlePasteMarkdownBlocks,
    handleExtendSelection,
    handleSelectBlockPress,
    handleBatchMove,
    handleBatchDuplicate,
    handleBatchDelete,
    handleBatchTurnInto,
    handleBatchCopyMarkdown,
    handleRemoveColumn,
    handleUnstackColumns,
    handleUpdateBlock,
    handleInsertBefore,
    handleInsertAfter,
    handleSplitBlock,
    handleSplitListItem,
    handleIndentBlock,
    handleMergeBackward,
    handleAppendTail,
    handleMoveBlock,
    handleDuplicateBlock,
    handleDeleteBlock,
    handleFocusAdjacent,
  } = createBlockDocMutations({
    blocks,
    dirty,
    focusedBlockId,
    selectedBlockIds,
    selectionAnchorId,
    commitBlocks,
    requestFocus,
    materializeReviewTableForBlock,
    onAppendBlock: props.onAppendBlock,
  });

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

  let docRootRef: ViewRef | undefined;
  useVdpNode({ testId: "note-block-doc-view", role: "region", getRef: () => docRootRef });
  useVdpNode({ testId: "doc-blocks-list", role: "list", getRef: () => blocksListRef });
  useVdpNode({
    testId: "doc-editor-probe",
    role: "status",
    text: () => encodeCompactJson(probeSnapshot),
  });
  const lightboxMediaRawSrc = computed(() => {
    const mediaId = lightboxMediaBlockId();
    if (mediaId === undefined) return "";
    const blk = findBlockById(blocks(), mediaId);
    return blk !== undefined && blk.type === "media" ? blk.src : "";
  });
  const lightboxMediaResolvedSrc = useResolvedNoteMediaSrc(lightboxMediaRawSrc, () => props.note.id);
  const lightboxPictures = computed((): readonly Picture[] =>
    buildDocLightboxPictures({
      mediaBlockId: lightboxMediaBlockId(),
      resolvedSrc: lightboxMediaResolvedSrc(),
      fallbackPicture: lightboxPicture(),
      blocks,
      selectedAnnotationId: () => activeAnnotationLink()?.annotationId,
      issues: () => props.issues,
      canCreateIssue: props.onCreateIssueFromBlock !== undefined,
      onSelectAnnotation: handleSelectAnnotation,
      onUpdateBlock: handleUpdateBlock,
      onOpenIssue: props.onOpenIssue,
      onCreateIssueFromAnnotation: handleCreateIssueFromAnnotation,
      onJumpToBaseRow: handleJumpToBaseRow,
      onCloseMediaLightbox: () => lightboxMediaBlockId.set(undefined),
    }),
  );

  // Blocks start their text 44px in (BlockItem's pl-11, the drag gutter); the title and the rows around them start there too.
  const contentInsetClass = () => (embedded() ? "" : "pl-11");
  const bodyContent = (
    <>
      <DocCoverTitleHeader
        note={props.note}
        effectiveNote={effectiveNote()}
        embedded={embedded()}
        contentInsetClass={contentInsetClass()}
        titleDraft={titleDraft()}
        onTitleDraftChange={(next) => titleDraft.set(next)}
        onCommitTitleRename={commitTitleRename}
        saveError={saveError()}
        dirty={dirty()}
        saving={saving()}
        onFlushSave={() => void flushSave()}
        slideCount={stats().slideCount}
        onOpenPresenter={props.onOpenPresenter}
        aiImagePromptState={aiImagePromptState()}
        onOpenAiCover={() => aiImagePromptState.set({ afterBlockId: undefined, defaultSetAsCover: true })}
        onDismissAiImage={() => aiImagePromptState.set(undefined)}
        onCoverUpdated={(next) => coverOverride.set({ cover: next })}
      />

      <DocBatchBar
        selectedCount={selectedBlockIds().size}
        insetClass={contentInsetClass()}
        onMove={handleBatchMove}
        onDuplicate={handleBatchDuplicate}
        onTurnInto={handleBatchTurnInto}
        onCopyMarkdown={handleBatchCopyMarkdown}
        onDelete={handleBatchDelete}
        onClear={() => {
          selectedBlockIds.set(new Set());
          selectionAnchorId.set(undefined);
        }}
      />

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
          onPressDown={pointer.handlePressDown}
          onMouseMove={pointer.handleMouseMove}
          onMouseUp={pointer.handleMouseUp}
          onMouseLeave={pointer.handleMouseLeave}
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
              pointer.refreshListPageOrigin();
            }}
            testID="doc-blocks-list"
            class="w-full min-w-0 gap-0"
          >
            <BlockDocContext.Provider
              value={{
                allBlocks: visibleBlocks,
                slideIndices,
                note: () => props.note,
                notes: () => props.notes,
                issues: () => props.issues,
                focusedBlockId,
                focusRequest,
                highlightedBlockId,
                isSelected: (id) => selectedBlockIds().has(id),
                dropTarget: pointer.dropTarget,
                suggestionFor: (id) => suggestionByBlockId().get(id),
                presences: () => props.presences,
                compactGutter: embedded,
                titleEchoBlockId: () => props.docView?.titleEchoBlockId,
                outlineShown: () => !embedded() && showOutlineRail(),
                annotationIndex,
                selectedAnnotationId: () => activeAnnotationLink()?.annotationId,
                highlightedBaseRowId: () => activeAnnotationLink()?.baseRowId,
                getGapFromPrevBlockBottom,
                onFocusBlock: handleNativeFocusBlock,
                onRequestFocus: requestFocus,
                onFocusAdjacent: handleFocusAdjacent,
                onExtendSelection: handleExtendSelection,
                onSplitBlock: handleSplitBlock,
                onMergeBackward: handleMergeBackward,
                onSplitListItem: handleSplitListItem,
                onIndentBlock: handleIndentBlock,
                onPopupOpen: handlePopupOpen,
                onUpdateBlock: handleUpdateBlock,
                onInsertBefore: handleInsertBefore,
                onInsertAfter: handleInsertAfter,
                onMoveBlock: handleMoveBlock,
                onDuplicateBlock: handleDuplicateBlock,
                onDeleteBlock: handleDeleteBlock,
                onPasteMarkdownBlocks: handlePasteMarkdownBlocks,
                onRegisterCaretResolver: handleRegisterCaretResolver,
                onUndoFallback: handleUndo,
                onRedoFallback: handleRedo,
                onStartDragBlock: pointer.handleStartDragBlock,
                onSelectBlockPress: handleSelectBlockPress,
                onRemoveColumn: handleRemoveColumn,
                onUnstackColumns: handleUnstackColumns,
                onBlockLayout: (id, bounds) => {
                  updateLayoutMap(nestedBlockLayouts, id, bounds);
                },
                onColumnLayout: (columnId, bounds) => {
                  updateLayoutMap(columnLayouts, columnId, bounds);
                },
                onAcceptSuggestion: handleAcceptSuggestion,
                onRejectSuggestion: handleRejectSuggestion,
                hasCreateIssueFromBlock: () => props.onCreateIssueFromBlock !== undefined,
                onCreateIssueFromBlock: (title, blockId) => props.onCreateIssueFromBlock?.(title, blockId) ?? Promise.resolve(undefined),
                onOpenNote: (id) => props.onOpenNote(id),
                onOpenIssue: (id) => props.onOpenIssue(id),
                onScrollToBlock: (targetId) => {
                  highlightedBlockId.set(targetId);
                  requestFocus({ blockId: targetId, caret: "end" });
                },
                onOpenLightbox: (pic) => {
                  lightboxMediaBlockId.set(undefined);
                  lightboxPicture.set(pic);
                },
                onOpenMediaLightbox: (blockId) => {
                  lightboxPicture.set(undefined);
                  lightboxMediaBlockId.set(blockId);
                },
                onSelectAnnotation: handleSelectAnnotation,
                onJumpToBaseRow: handleJumpToBaseRow,
                onSelectReviewRow: handleSelectReviewRow,
                onCreateIssueFromAnnotation: handleCreateIssueFromAnnotation,
                onRequestAiImage: (afterId) => aiImagePromptState.set({ afterBlockId: afterId, defaultSetAsCover: false }),
                onEditorTelemetry: telemetryHandler,
              }}
            >
              <Each of={visibleBlocks()} key={(b) => b.id}>
                {(b, idx) => {
                  const ordinal = () => topLevelOrdinals()[idx()] ?? 0;
                  const isEnteringStart = () => enteringStartIds().has(b().id);
                  const wrapperTransform = () => (isEnteringStart() ? "translate-y-1 opacity-0" : "translate-y-0 opacity-100");
                  return (
                    <View
                      onLayout={(e) => {
                        updateLayoutMap(blockLayouts, b().id, {
                          x: e.bounds.origin.x,
                          y: e.bounds.origin.y,
                          width: e.bounds.size.width,
                          height: e.bounds.size.height,
                        });
                      }}
                      // The focused block's slash and link menus hang over the blocks below it, so it paints above its later siblings.
                      class={`min-w-0 ${focusedBlockId() === b().id ? "z-20" : ""} ${motionClass("transition-opacity duration-200 ease-out")} ${wrapperTransform()}`}
                    >
                      <BlockItem block={b()} prevBlock={visibleBlocks()[idx() - 1]} ordinal={ordinal()} embedded={embedded()} />
                    </View>
                  );
                }}
              </Each>
            </BlockDocContext.Provider>
          </View>
          <BlockDocPresenceOverlay
            presences={props.presences}
            visibleBlocks={visibleBlocks()}
            blockLayouts={blockLayouts()}
            nestedBlockLayouts={nestedBlockLayouts()}
            caretResolvers={caretResolvers}
            caretResolversRevision={caretResolversRevision()}
            listPageOrigin={pointer.listPageOrigin()}
            embedded={embedded()}
            hasOpenPopups={openPopups().size > 0}
          />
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

      <DocLinksPanel
        links={props.links}
        open={linksOpen()}
        embedded={embedded()}
        insetClass={contentInsetClass()}
        onToggle={() => linksOpen.set(!linksOpen())}
        onOpenNote={props.onOpenNote}
        onOpenIssue={props.onOpenIssue}
      />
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
          <DocOutlineRail
            entries={outlineEntries()}
            highlightedBlockId={highlightedBlockId()}
            focusedBlockId={focusedBlockId()}
            onSelect={scrollToOutlineBlock}
          />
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
