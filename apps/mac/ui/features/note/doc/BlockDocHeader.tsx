import { signal, Text, untracked, View, type InputRef } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { DocBlock, Issue, IssueId, MediaAnnotation, Note, NoteCover } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { IconButton } from "../../../design/IconButton";
import { EditSession } from "../../../design/Layer";
import type { Picture } from "../../../design/Lightbox";
import { AiImageCard } from "./AiImageCard";
import { DocCoverBanner } from "./DocCoverBanner";
import { findBlockById } from "./docOps";
import { MediaAnnotationOverlay } from "./MediaAnnotationOverlay";

export function DocCoverTitleHeader(props: {
  readonly note: Note;
  readonly effectiveNote: Note;
  readonly embedded: boolean;
  readonly contentInsetClass: string;
  readonly titleDraft: string;
  readonly onTitleDraftChange: (next: string) => void;
  readonly onCommitTitleRename: () => void;
  readonly saveError?: string | undefined;
  readonly dirty: boolean;
  readonly saving: boolean;
  readonly onFlushSave: () => void;
  readonly slideCount: number;
  readonly onOpenPresenter?: (() => void) | undefined;
  readonly aiImagePromptState?: { readonly afterBlockId?: string | undefined; readonly defaultSetAsCover?: boolean | undefined } | undefined;
  readonly onOpenAiCover: () => void;
  readonly onDismissAiImage: () => void;
  readonly onCoverUpdated: (next: NoteCover | undefined) => void;
}) {
  const titleFocused = signal(false);
  let titleInput: InputRef | undefined;

  return (
    <>
      <If when={!props.embedded}>
        <DocCoverBanner note={props.effectiveNote} onOpenAiImage={props.onOpenAiCover} onCoverUpdated={props.onCoverUpdated} />

        <View class="mb-2 flex-row items-center justify-between gap-3 pl-11 pr-1">
          <EditSession
            active={titleFocused()}
            name="doc-title"
            inside={() => titleInput}
            onCommit={() => {
              props.onCommitTitleRename();
              titleInput?.blur();
            }}
            onCancel={() => {
              props.onTitleDraftChange(untracked(() => props.note.title));
              titleInput?.blur();
            }}
          />
          <Input
            ref={(el) => {
              titleInput = el;
            }}
            testID="doc-title-input"
            accessibilityLabel={t("web.note.page.title")}
            value={props.titleDraft}
            placeholder={t("web.note.page.title")}
            multiline
            scrollbar={false}
            submitBehavior="submit"
            onChange={(e) => props.onTitleDraftChange(e.value)}
            onSubmit={props.onCommitTitleRename}
            onFocus={() => titleFocused.set(true)}
            onBlur={() => titleFocused.set(false)}
            class="min-w-0 flex-1 bg-transparent px-0 text-3xl font-bold leading-tight text-ink placeholder:text-faint"
          />
          <View class="shrink-0 flex-row items-center gap-2">
            <If
              when={props.saveError}
              else={
                <If when={props.dirty || props.saving}>
                  <Text testID="doc-save-status" class="text-2xs text-faint">
                    {props.saving ? t("web.note.page.syncing") : t("web.note.page.syncPending")}
                  </Text>
                </If>
              }
            >
              {(err) => (
                <View testID="doc-save-error" class="flex-row items-center gap-1.5">
                  <Text class="max-w-44 truncate text-2xs text-berry">{err()}</Text>
                  <Button size="compact" icon="retry" testID="doc-save-retry" onPress={props.onFlushSave}>
                    {t("web.base.dashboard.retro.retry")}
                  </Button>
                </View>
              )}
            </If>
            <If when={props.slideCount > 1 && props.onOpenPresenter !== undefined}>
              <IconButton icon="present" size={16} label={t("web.note.doc.presenter")} testid="doc-presenter-btn" onClick={() => props.onOpenPresenter?.()} />
            </If>
          </View>
        </View>
      </If>

      <If when={props.aiImagePromptState}>
        {(aiState) => (
          <View class={`pr-1 ${props.contentInsetClass}`}>
            <AiImageCard
              note={props.effectiveNote}
              afterBlockId={aiState().afterBlockId}
              defaultSetAsCover={aiState().defaultSetAsCover}
              onImported={(res) => {
                if (res.cover !== undefined) props.onCoverUpdated(res.cover);
              }}
              onDismiss={props.onDismissAiImage}
            />
          </View>
        )}
      </If>
    </>
  );
}

export function buildDocLightboxPictures(params: {
  readonly mediaBlockId: string | undefined;
  readonly resolvedSrc: string | undefined;
  readonly fallbackPicture: Picture | undefined;
  readonly blocks: () => readonly DocBlock[];
  readonly selectedAnnotationId: () => string | undefined;
  readonly issues: () => readonly Issue[];
  readonly canCreateIssue: boolean;
  readonly onSelectAnnotation: (blockId: string, annId: string | undefined, baseRowId?: string) => void;
  readonly onUpdateBlock: (id: string, next: DocBlock) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onCreateIssueFromAnnotation: (ann: MediaAnnotation, blockId: string) => Promise<IssueId | undefined>;
  readonly onJumpToBaseRow: (rowId: string, annId: string) => void;
  readonly onCloseMediaLightbox: () => void;
}): readonly Picture[] {
  const { mediaBlockId } = params;
  if (mediaBlockId !== undefined) {
    const blk = findBlockById(params.blocks(), mediaBlockId);
    if (blk !== undefined && blk.type === "media" && blk.src.trim() !== "") {
      const resolved = params.resolvedSrc ?? blk.src;
      return [
        {
          src: resolved,
          name: blk.caption || blk.src,
          renderOverlay: (frame) => {
            const liveBlk = () => {
              const found = findBlockById(params.blocks(), mediaBlockId);
              return found?.type === "media" ? found : undefined;
            };
            const liveAnns = () => liveBlk()?.annotations ?? [];
            return (
              <MediaAnnotationOverlay
                scopeId={`lb-${mediaBlockId}`}
                annotations={liveAnns()}
                containerWidth={frame().width}
                containerHeight={frame().height}
                naturalWidth={frame().naturalWidth}
                naturalHeight={frame().naturalHeight}
                showOverlay
                unresolvedOnly={false}
                selectedId={params.selectedAnnotationId()}
                issues={params.issues()}
                onSelect={(annId) => {
                  const found = annId !== undefined ? liveAnns().find((a) => a.id === annId) : undefined;
                  params.onSelectAnnotation(mediaBlockId, annId, found?.baseRowId);
                }}
                onChange={(next) => {
                  const current = liveBlk();
                  if (current !== undefined) params.onUpdateBlock(mediaBlockId, { ...current, annotations: [...next] });
                }}
                onOpenIssue={params.onOpenIssue}
                onCreateIssue={params.canCreateIssue ? (ann) => params.onCreateIssueFromAnnotation(ann, mediaBlockId) : undefined}
                onJumpToBaseRow={(rowId, annId) => {
                  params.onCloseMediaLightbox();
                  params.onJumpToBaseRow(rowId, annId);
                }}
              />
            );
          },
        },
      ];
    }
  }
  return params.fallbackPicture !== undefined ? [params.fallbackPicture] : [];
}
