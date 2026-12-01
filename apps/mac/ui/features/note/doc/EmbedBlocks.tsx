import { computed, effect, Scroll, signal, Text, untracked, View, WebView, type InputRef } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import {
  type BaseCellValue,
  type BaseColumn,
  type BaseRow,
  type DocBlock,
  type Issue,
  type IssueId,
  ISSUE_STATUS_TONES,
  type IssueStatus,
  IssueStatusValues,
  type MediaAnnotation,
  MediaInputKindValues,
  type Note,
  type NoteId,
} from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import { Button } from "../../../design/Button";
import { Combobox } from "../../../design/Combobox";
import { SearchField, TextInput } from "../../../design/Field";
import { useDesignHost } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import { EditSession } from "../../../design/Layer";
import { Pressable } from "../../../design/layout";
import type { Picture } from "../../../design/Lightbox";
import { Popover } from "../../../design/Popover";
import { Segmented } from "../../../design/Segmented";
import { Dot } from "../../../design/Tag";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { mix } from "../../../design/tone";
import { VvResolvedMedia } from "../../../design/VvResolvedMedia";
import { api, reasonOf } from "../../../infra/api";
import { currentHost } from "../../../infra/host";
import { ready, useQuery, useQueryClient } from "../../../infra/query";
import { coreBridge } from "../../../infra/rich";
import { noteBaseQuery } from "../store";
import { baseCellItems, baseCellAsText, columnWidthPx, findSelectOption, optionToneLook, ratingRangeOf } from "../views/baseModel";
import { buildSandboxedHtml, SANDBOX_CSP, useNoteDirectory } from "../views/noteFiles";
import { BlockFrame } from "./BlockFrame";
import { resolveIssueRef } from "./docOps";
import { type DocAnnotationRef, severityVisualOf } from "./mediaAnnotationModel";
import { MediaAnnotationStage } from "./MediaAnnotationOverlay";
import { useResolvedNoteMediaSrc } from "./resolveMediaSrc";
import { VisualReviewLightbox } from "./VisualReviewLightbox";

export { ChartBlockView, DiagramBlockView, KpiBlockView } from "./ChartDiagramBlocks";

type CompareBlockData = Extract<DocBlock, { type: "compare" }>;
type MediaBlockData = Extract<DocBlock, { type: "media" }>;
type PreviewBlockData = Extract<DocBlock, { type: "preview" }>;
type BaseEmbedBlockData = Extract<DocBlock, { type: "baseEmbed" }>;
type IssueCardBlockData = Extract<DocBlock, { type: "issueCard" }>;
type IssueListBlockData = Extract<DocBlock, { type: "issueList" }>;

function mediaKindLabel(kind: (typeof MediaInputKindValues)[number]): string {
  switch (kind) {
    case "image":
      return t("web.note.doc.mediaKind.image");
    case "video":
      return t("web.note.doc.mediaKind.video");
    case "audio":
      return t("web.note.doc.mediaKind.audio");
  }
}

function sandboxHtmlForPreview(entry: string, title?: string): string {
  const safeEntry = entry.replaceAll("<", "&lt;").replaceAll(">", "&gt;");
  const safeTitle = (title || "Preview").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
  return `<!doctype html><html><head><meta charset="utf-8" /><meta http-equiv="Content-Security-Policy" content="${SANDBOX_CSP}" /></head><body style="font-family:system-ui;padding:16px;margin:0;"><div style="font-weight:600;margin-bottom:6px;">${safeTitle}</div><div style="font-family:monospace;font-size:12px;opacity:0.75;">${safeEntry}</div></body></html>`;
}

const statusLabel = (status: IssueStatus): string => t(`shared.status.${status}`);

export function CompareBlockView(props: {
  readonly block: CompareBlockData;
  readonly issues?: readonly Issue[] | undefined;
  readonly selectedAnnotationId?: string | undefined;
  readonly onUpdate: (next: CompareBlockData) => void;
  readonly onSelectAnnotation?: ((annId: string | undefined, baseRowId?: string) => void) | undefined;
  readonly onJumpToBaseRow?: ((rowId: string, annId: string) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onCreateIssueFromAnnotation?: ((ann: MediaAnnotation, blockId: string) => Promise<IssueId | undefined>) | undefined;
  readonly onOpenLightbox?: ((pic: Picture) => void) | undefined;
}) {
  const editing = signal(false);
  const mode = signal<"side" | "focus">("side");
  const allAnnotations = computed(() => props.block.annotations ?? []);
  const beforeAnnotations = computed(() => allAnnotations().filter((a) => a.side === "before"));
  const afterAnnotations = computed(() => allAnnotations().filter((a) => a.side !== "before"));
  const resolvedBefore = useResolvedNoteMediaSrc(() => props.block.beforeAsset);
  const resolvedAfter = useResolvedNoteMediaSrc(() => props.block.afterAsset);

  const updateSideAnnotations = (side: "before" | "after", nextSide: readonly MediaAnnotation[]) => {
    const tagged = nextSide.map((a) => ({ ...a, side }));
    const others = allAnnotations().filter((a) => (side === "before" ? a.side !== "before" : a.side === "before"));
    props.onUpdate({ ...props.block, annotations: [...others, ...tagged] });
  };

  const handleSelect = (annId: string | undefined) => {
    const found = annId !== undefined ? allAnnotations().find((a) => a.id === annId) : undefined;
    props.onSelectAnnotation?.(annId, found?.baseRowId);
  };

  return (
    <View testID={`doc-compare-${props.block.id}`} class="group relative min-w-0 gap-2 overflow-hidden rounded-lg border border-line bg-side p-3">
      <View class="min-w-0 flex-row items-center gap-1.5 pr-40">
        <Icon name="diff" size={14} tone="muted" />
        <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">{props.block.title || t("web.base.compare.title")}</Text>
      </View>
      <View class="absolute top-2 right-2 z-10 flex-row items-center gap-1.5 rounded-md border border-line bg-elevated px-1 py-0.5 opacity-0 shadow-float group-hover:opacity-100 focus-within:opacity-100">
        <Segmented
          label={t("web.base.compare.modeLabel")}
          value={mode()}
          onChange={(m) => mode.set(m)}
          options={[
            { value: "side", label: t("web.base.compare.sideBySide") },
            { value: "focus", label: t("web.base.compare.after") },
          ]}
        />
        <Popover
          open={editing()}
          onOpenChange={(e) => editing.set(e.open)}
          placement="bottom"
          align="end"
          offset={6}
          popupClass="w-80 gap-2 rounded-lg border border-line bg-elevated p-3 shadow-float"
          trigger={
            <View
              role="button"
              testID={`doc-compare-edit-${props.block.id}`}
              accessibilityLabel={t("web.note.doc.blockEdit")}
              tooltip={<Bubble text={t("web.note.doc.blockEdit")} />}
              class="rounded-xs p-1 hover:bg-hover"
            >
              <Icon name="edit" size={13} tone="muted" />
            </View>
          }
        >
          <TextInput
            value={props.block.title ?? ""}
            placeholder={t("web.note.doc.titleOptional")}
            onInput={(v) => props.onUpdate({ ...props.block, title: v || undefined })}
          />
          <View class="flex-row gap-2">
            <TextInput
              wide={false}
              class="flex-1"
              value={props.block.beforeLabel}
              placeholder={t("web.base.compare.before")}
              onInput={(v) => props.onUpdate({ ...props.block, beforeLabel: v })}
            />
            <TextInput
              wide={false}
              class="flex-1"
              value={props.block.beforeAsset}
              placeholder="asset/before.png"
              onInput={(v) => props.onUpdate({ ...props.block, beforeAsset: v })}
            />
          </View>
          <View class="flex-row gap-2">
            <TextInput
              wide={false}
              class="flex-1"
              value={props.block.afterLabel}
              placeholder={t("web.base.compare.after")}
              onInput={(v) => props.onUpdate({ ...props.block, afterLabel: v })}
            />
            <TextInput
              wide={false}
              class="flex-1"
              value={props.block.afterAsset}
              placeholder="asset/after.png"
              onInput={(v) => props.onUpdate({ ...props.block, afterAsset: v })}
            />
          </View>
        </Popover>
      </View>
      <View class="flex-row gap-2">
        <If when={mode() === "side"}>
          <View class="min-w-0 flex-1 gap-1 rounded-md border border-line bg-page p-2">
            <Text class="text-2xs font-semibold text-muted">{props.block.beforeLabel || t("web.base.compare.before")}</Text>
            <If when={props.block.beforeAsset.trim().length > 0} else={<Text class="text-2xs text-faint">{t("web.note.doc.noBeforeAsset")}</Text>}>
              <MediaAnnotationStage
                scopeId={`${props.block.id}-before`}
                src={props.block.beforeAsset}
                caption={props.block.beforeLabel}
                annotations={beforeAnnotations()}
                stageClass="h-40"
                selectedAnnotationId={props.selectedAnnotationId}
                issues={props.issues}
                onSelectAnnotation={handleSelect}
                onChangeAnnotations={(next) => updateSideAnnotations("before", next)}
                onOpenLightbox={
                  props.onOpenLightbox
                    ? () =>
                        props.onOpenLightbox?.({
                          src: resolvedBefore() ?? props.block.beforeAsset,
                          name: props.block.beforeLabel || props.block.beforeAsset,
                        })
                    : undefined
                }
                onOpenIssue={props.onOpenIssue}
                onCreateIssue={props.onCreateIssueFromAnnotation ? (ann) => props.onCreateIssueFromAnnotation?.(ann, props.block.id) : undefined}
                onJumpToBaseRow={props.onJumpToBaseRow}
              />
            </If>
          </View>
        </If>
        <View class="min-w-0 flex-1 gap-1 rounded-md border border-line bg-page p-2">
          <Text class="text-2xs font-semibold text-ok-ink">{props.block.afterLabel || t("web.base.compare.after")}</Text>
          <If when={props.block.afterAsset.trim().length > 0} else={<Text class="text-2xs text-faint">{t("web.note.doc.noAfterAsset")}</Text>}>
            <MediaAnnotationStage
              scopeId={`${props.block.id}-after`}
              src={props.block.afterAsset}
              caption={props.block.afterLabel}
              annotations={afterAnnotations()}
              stageClass="h-40"
              selectedAnnotationId={props.selectedAnnotationId}
              issues={props.issues}
              onSelectAnnotation={handleSelect}
              onChangeAnnotations={(next) => updateSideAnnotations("after", next)}
              onOpenLightbox={
                props.onOpenLightbox
                  ? () =>
                      props.onOpenLightbox?.({
                        src: resolvedAfter() ?? props.block.afterAsset,
                        name: props.block.afterLabel || props.block.afterAsset,
                      })
                  : undefined
              }
              onOpenIssue={props.onOpenIssue}
              onCreateIssue={props.onCreateIssueFromAnnotation ? (ann) => props.onCreateIssueFromAnnotation?.(ann, props.block.id) : undefined}
              onJumpToBaseRow={props.onJumpToBaseRow}
            />
          </If>
        </View>
      </View>
    </View>
  );
}

export function MediaBlockView(props: {
  readonly block: MediaBlockData;
  readonly issues?: readonly Issue[] | undefined;
  readonly selectedAnnotationId?: string | undefined;
  readonly onUpdate: (next: MediaBlockData) => void;
  readonly onSelectAnnotation?: ((annId: string | undefined, baseRowId?: string) => void) | undefined;
  readonly onJumpToBaseRow?: ((rowId: string, annId: string) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onCreateIssueFromAnnotation?: ((ann: MediaAnnotation, blockId: string) => Promise<IssueId | undefined>) | undefined;
  readonly onOpenMediaLightbox?: ((blockId: string) => void) | undefined;
  readonly onOpenLightbox?: ((pic: Picture) => void) | undefined;
}) {
  const host = useDesignHost();
  const editing = signal(false);
  const editingCaption = signal(false);
  let captionInput: InputRef | undefined;
  const captionDraft = signal("");
  const annotations = computed(() => props.block.annotations ?? []);
  const resolvedSrc = useResolvedNoteMediaSrc(() => props.block.src);
  const isImageKind = computed(() => props.block.mediaKind === "image");
  const hasSrc = computed(() => props.block.src.trim().length > 0);
  const hasCaption = computed(() => (props.block.caption ?? "").trim().length > 0);
  const showCaptionRow = computed(() => hasCaption() || editingCaption());

  const startCaptionEdit = () => {
    captionDraft.set(untracked(() => props.block.caption ?? ""));
    editingCaption.set(true);
  };

  const commitCaption = (raw: string) => {
    const trimmed = raw.trim();
    editingCaption.set(false);
    const prev = (untracked(() => props.block.caption) ?? "").trim();
    if (trimmed !== prev) {
      props.onUpdate({ ...props.block, caption: trimmed || undefined });
    }
  };

  const renderEditPopover = () => (
    <Popover
      open={editing()}
      onOpenChange={(e) => editing.set(e.open)}
      placement="bottom"
      align="end"
      offset={6}
      popupClass="w-80 gap-2 rounded-lg border border-line bg-elevated p-3 shadow-float"
      trigger={
        <View
          role="button"
          testID={`doc-media-edit-${props.block.id}`}
          accessibilityLabel={t("web.channel.tools.edit")}
          tooltip={<Bubble text={t("web.channel.tools.edit")} />}
          class="rounded-xs p-1 hover:bg-hover"
        >
          <Icon name="edit" size={13} tone="muted" />
        </View>
      }
    >
      <View class="flex-row gap-1">
        <Each of={MediaInputKindValues} key={(mk) => mk}>
          {(mk) => (
            <Button
              size="compact"
              tone={props.block.mediaKind === mk() ? "primary" : "plain"}
              onPress={() => props.onUpdate({ ...props.block, mediaKind: mk() })}
            >
              {mediaKindLabel(mk())}
            </Button>
          )}
        </Each>
      </View>
      <TextInput value={props.block.src} placeholder="asset/hero.png or https://..." onInput={(v) => props.onUpdate({ ...props.block, src: v })} />
      <TextInput
        value={props.block.caption ?? ""}
        placeholder={t("web.note.doc.descOptional")}
        onInput={(v) => props.onUpdate({ ...props.block, caption: v || undefined })}
      />
    </Popover>
  );

  const renderStageTrailingActions = () => (
    <>
      <If when={!showCaptionRow()}>
        <View
          role="button"
          testID={`doc-media-caption-add-${props.block.id}`}
          accessibilityLabel={t("web.note.doc.descOptional")}
          tooltip={<Bubble text={t("web.note.doc.descOptional")} />}
          onPress={startCaptionEdit}
          class="rounded-xs p-1 hover:bg-hover"
        >
          <Icon name="notes" size={13} tone="muted" />
        </View>
      </If>
      {renderEditPopover()}
    </>
  );

  return (
    <View testID={`doc-media-${props.block.id}`} class="group relative min-w-0">
      <If
        when={hasSrc() && isImageKind()}
        else={
          <View class="relative min-w-0">
            <View
              class={`absolute top-1.5 right-1.5 z-10 flex-row items-center gap-0.5 rounded-md border border-line bg-elevated/95 p-0.5 shadow-float ${
                editing() ? "opacity-100" : "opacity-0 group-hover:opacity-100 focus-within:opacity-100"
              }`}
            >
              <If when={!showCaptionRow()}>
                <View
                  role="button"
                  testID={`doc-media-caption-add-${props.block.id}`}
                  accessibilityLabel={t("web.note.doc.descOptional")}
                  tooltip={<Bubble text={t("web.note.doc.descOptional")} />}
                  onPress={startCaptionEdit}
                  class="rounded-xs p-1 hover:bg-hover"
                >
                  <Icon name="notes" size={13} tone="muted" />
                </View>
              </If>
              {renderEditPopover()}
            </View>
            <If
              when={hasSrc()}
              else={
                <View
                  role="button"
                  testID={`doc-media-empty-${props.block.id}`}
                  onPress={() => editing.set(true)}
                  class="flex-row items-center gap-2 rounded-md border border-dashed border-line bg-side px-3 py-2.5 pr-16 hover:bg-hover"
                >
                  <Icon name={props.block.mediaKind === "audio" ? "audio" : props.block.mediaKind === "video" ? "video" : "image"} size={15} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-xs text-muted">{t("web.note.doc.slash.media.label")}</Text>
                </View>
              }
            >
              <View
                role="button"
                onPress={() => void host.openExternal(props.block.src)}
                class="flex-row items-center gap-2 rounded-md border border-line bg-page px-3 py-2 pr-16 hover:bg-hover"
              >
                <Icon name={props.block.mediaKind === "audio" ? "audio" : "video"} size={16} tone="accent" />
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">{props.block.caption || props.block.src}</Text>
                <Icon name="open" size={12} tone="muted" />
              </View>
            </If>
          </View>
        }
      >
        <MediaAnnotationStage
          scopeId={props.block.id}
          src={props.block.src}
          caption={props.block.caption}
          annotations={annotations()}
          selectedAnnotationId={props.selectedAnnotationId}
          issues={props.issues}
          keepActionsVisible={editing()}
          renderTrailingActions={renderStageTrailingActions}
          onSelectAnnotation={(annId) => {
            const found = annId !== undefined ? annotations().find((a) => a.id === annId) : undefined;
            props.onSelectAnnotation?.(annId, found?.baseRowId);
          }}
          onChangeAnnotations={(next) => props.onUpdate({ ...props.block, annotations: [...next] })}
          onOpenLightbox={() => {
            if (props.onOpenMediaLightbox) props.onOpenMediaLightbox(props.block.id);
            else props.onOpenLightbox?.({ src: resolvedSrc() ?? props.block.src, name: props.block.caption || props.block.src });
          }}
          onOpenIssue={props.onOpenIssue}
          onCreateIssue={props.onCreateIssueFromAnnotation ? (ann) => props.onCreateIssueFromAnnotation?.(ann, props.block.id) : undefined}
          onJumpToBaseRow={props.onJumpToBaseRow}
        />
      </If>
      <If when={showCaptionRow()}>
        <If
          when={editingCaption()}
          else={
            <View
              role="button"
              testID={`doc-media-caption-${props.block.id}`}
              onPress={startCaptionEdit}
              class="mt-1.5 self-start rounded-xs px-0.5 py-0.5 hover:bg-hover"
            >
              <Text class="text-xs leading-relaxed text-muted">{props.block.caption ?? ""}</Text>
            </View>
          }
        >
          <>
            <EditSession
              active
              name="doc-media-caption"
              inside={() => captionInput}
              onCommit={() => commitCaption(untracked(captionDraft))}
              onCancel={() => editingCaption.set(false)}
            />
            <Input
              ref={(el) => {
                captionInput = el;
              }}
              testID={`doc-media-caption-input-${props.block.id}`}
              autoFocus
              value={captionDraft()}
              placeholder={t("web.note.doc.descOptional")}
              onChange={(e) => captionDraft.set(e.value)}
              onSubmit={(e) => commitCaption(e.text)}
              class="mt-1.5 h-7 w-full rounded-xs border border-line bg-page px-1.5 py-0.5 text-xs text-ink placeholder:text-faint focus:border-focus"
            />
          </>
        </If>
      </If>
    </View>
  );
}

const COVER_CAPTURE_DELAY_MS = 800;
const COVER_CAPTURE_WIDTH = 640;
const COVER_CAPTURE_HEIGHT = 400;

/** Tracks `${noteId}:${seq}` pairs already attempted this session so failed or no-op captures do not loop. */
const attemptedCoverCaptures = new Set<string>();

export function PreviewBlockView(props: {
  readonly block: PreviewBlockData;
  readonly note?: Note | undefined;
  readonly onUpdate: (next: PreviewBlockData) => void;
}) {
  return (
    <If
      when={props.note}
      else={
        <PreviewBlockFrame
          block={props.block}
          html={sandboxHtmlForPreview(props.block.entry, props.block.title)}
          dirLoading={false}
          entryMissing
          onUpdate={props.onUpdate}
        />
      }
    >
      {(n) => <PreviewWithDirectory block={props.block} note={n()} onUpdate={props.onUpdate} />}
    </If>
  );
}

function PreviewWithDirectory(props: { readonly block: PreviewBlockData; readonly note: Note; readonly onUpdate: (next: PreviewBlockData) => void }) {
  const { snapshot } = useNoteDirectory(() => props.note.id);
  const html = computed(() => {
    const contents = snapshot().contents;
    if (!contents.has(props.block.entry)) {
      return sandboxHtmlForPreview(props.block.entry, props.block.title);
    }
    const map = new Map<string, string>();
    for (const [path, file] of contents) {
      map.set(path, file.content);
    }
    return buildSandboxedHtml(map, props.block.entry);
  });
  const entryMissing = computed(() => !snapshot().loading && !snapshot().contents.has(props.block.entry));
  return (
    <PreviewBlockFrame
      block={props.block}
      note={props.note}
      html={html()}
      dirLoading={snapshot().loading}
      entryMissing={entryMissing()}
      onUpdate={props.onUpdate}
    />
  );
}

function PreviewBlockFrame(props: {
  readonly block: PreviewBlockData;
  readonly note?: Note | undefined;
  readonly html: string;
  readonly dirLoading: boolean;
  /** No file at the entry path: the frame says so instead of showing a blank sandbox. */
  readonly entryMissing: boolean;
  readonly onUpdate: (next: PreviewBlockData) => void;
}) {
  const queries = useQueryClient();
  const editing = signal(false);
  const frameHeight = () => Math.max(120, Math.min(720, props.block.height ?? 260));

  effect(() => {
    const n = props.note;
    if (!n || props.dirLoading || props.entryMissing) return;
    if (n.cover?.seq === n.seq) return;
    const capture = currentHost().captureWebView;
    if (capture === undefined) return;

    const attemptKey = `${n.id}:${n.seq}`;
    if (attemptedCoverCaptures.has(attemptKey)) return;

    let cancelled = false;
    const timer = setTimeout(() => {
      if (cancelled) return;
      attemptedCoverCaptures.add(attemptKey);
      void (async () => {
        try {
          const captured = await capture({ width: COVER_CAPTURE_WIDTH, height: COVER_CAPTURE_HEIGHT });
          if (cancelled || captured === null) return;
          await api.note.cover.set({
            id: noteId(n.id),
            seq: n.seq,
            mime: captured.mime,
            data: captured.data,
            width: captured.width,
            height: captured.height,
          });
          if (!cancelled) {
            void queries.invalidate({ prefix: ["notes"] });
          }
        } catch {
          // Background auto-cover capture is silent best-effort; never surface errors to the user.
        }
      })();
    }, COVER_CAPTURE_DELAY_MS);

    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  });

  return (
    <BlockFrame
      testID={`doc-preview-${props.block.id}`}
      icon="web"
      title={props.block.title || t("web.note.doc.previewTitle")}
      source={props.block.entry}
      flush
      empty={props.entryMissing ? t("web.note.doc.previewEmpty", { entry: props.block.entry || "index.html" }) : undefined}
      actions={
        <Popover
          open={editing()}
          onOpenChange={(e) => editing.set(e.open)}
          placement="bottom"
          align="end"
          offset={6}
          popupClass="w-72 gap-2 rounded-lg border border-line bg-elevated p-3 shadow-float"
          trigger={
            <View
              role="button"
              testID={`doc-preview-edit-${props.block.id}`}
              accessibilityLabel={t("web.note.doc.blockEdit")}
              tooltip={<Bubble text={t("web.note.doc.blockEdit")} />}
              class="rounded-sm p-1 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
            >
              <Icon name="edit" size={13} tone="muted" />
            </View>
          }
        >
          <TextInput
            value={props.block.title ?? ""}
            placeholder={t("web.note.doc.titleOptional")}
            onInput={(v) => props.onUpdate({ ...props.block, title: v || undefined })}
          />
          <TextInput value={props.block.entry} placeholder="structure/index.html" onInput={(v) => props.onUpdate({ ...props.block, entry: v })} />
        </Popover>
      }
    >
      <WebView
        testID={`doc-preview-webview-${props.block.id}`}
        accessibilityLabel={props.block.title || props.block.entry}
        html={props.html}
        incognito
        class="w-full border-t border-line bg-page"
        style={{ height: frameHeight() }}
      />
    </BlockFrame>
  );
}

function BaseEmbedMediaThumb(props: {
  readonly rawSrc: string;
  readonly extraCount?: number | undefined;
  readonly baseNoteId: NoteId;
  readonly rowId: string;
  readonly colId: string;
  readonly label: string;
  readonly onOpen: () => void;
}) {
  const resolved = useResolvedNoteMediaSrc(
    () => props.rawSrc,
    () => props.baseNoteId,
  );
  const src = computed(() => resolved() ?? (props.rawSrc.trim() !== "" ? props.rawSrc.trim() : undefined));

  return (
    <If when={props.rawSrc.trim() !== ""} else={<Text class="truncate text-2xs text-faint">—</Text>}>
      <View
        role="button"
        testID={`doc-base-embed-media-${props.rowId}-${props.colId}`}
        accessibilityLabel={props.label}
        onPress={() => props.onOpen()}
        class="relative h-8 w-12 shrink-0 items-center justify-center overflow-hidden rounded-md border border-line bg-side hover:border-faint hover:opacity-90"
      >
        <VvResolvedMedia
          testID={`doc-base-embed-media-img-${props.rowId}-${props.colId}`}
          src={() => src()}
          accessibilityLabel={props.label}
          class="h-8 w-12"
          imageClass="object-cover"
          fallback={<Icon name="image" size={14} tone="muted" />}
        />
        <If when={(props.extraCount ?? 0) > 0}>
          <View class="pointer-events-none absolute right-0.5 bottom-0.5 rounded-xs bg-ink/80 px-1">
            <Text class="text-2xs font-semibold text-paper tabular-nums">{`+${props.extraCount ?? 0}`}</Text>
          </View>
        </If>
      </View>
    </If>
  );
}

function renderBaseEmbedCell(
  col: BaseColumn,
  cell: BaseCellValue | undefined,
  row: BaseRow,
  ctx: {
    readonly baseNoteId: NoteId;
    readonly notes: readonly Note[];
    readonly issues: readonly Issue[];
    readonly runningKey: string | undefined;
    readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
    readonly onRunAgentRow?: ((colId: string, rowId: string) => void) | undefined;
    readonly onOpenMediaRow?: ((rowId: string) => void) | undefined;
  },
) {
  const raw = baseCellAsText(cell);
  if (col.kind === "media") {
    const items = baseCellItems(cell);
    const primarySrc = items[0] ?? "";
    const extraCount = Math.max(0, items.length - 1);
    return (
      <BaseEmbedMediaThumb
        rawSrc={primarySrc}
        extraCount={extraCount}
        baseNoteId={ctx.baseNoteId}
        rowId={row.id}
        colId={col.id}
        label={col.name}
        onOpen={() => ctx.onOpenMediaRow?.(row.id)}
      />
    );
  }
  if (col.kind === "rating") {
    const val = cell?._tag === "number" ? Math.max(0, Math.round(cell.value)) : 0;
    const { max } = ratingRangeOf(col);
    return (
      <View class="flex-row items-center gap-0.5">
        <Text class="text-2xs font-semibold text-warn-ink tabular-nums">{"★".repeat(Math.min(val, max))}</Text>
        <Text class="text-2xs text-faint tabular-nums">{`(${val}/${max})`}</Text>
      </View>
    );
  }
  if (col.kind === "progress") {
    const pct =
      cell?._tag === "progress"
        ? cell.total !== undefined && cell.total > 0
          ? Math.round((cell.current / cell.total) * 100)
          : Math.round(cell.current)
        : cell?._tag === "number"
          ? Math.round(cell.value)
          : 0;
    const clamped = Math.max(0, Math.min(100, pct));
    return (
      <View class="flex-row items-center gap-1.5">
        <View class="h-1.5 flex-1 overflow-hidden rounded-full bg-hover">
          <View class="h-full rounded-full bg-accent" style={{ width: `${clamped}%` }} />
        </View>
        <Text class="shrink-0 text-2xs text-muted tabular-nums">{`${clamped}%`}</Text>
      </View>
    );
  }
  if (col.kind === "url") {
    const trimmed = raw.trim();
    const label = trimmed.replace(/^https?:\/\//iu, "").split("/")[0] ?? trimmed;
    return <Text class="truncate text-2xs text-ink underline">{label || "—"}</Text>;
  }
  if (col.kind === "select") {
    const opt = findSelectOption(col, raw);
    const look = optionToneLook(opt?.color);
    if (!raw) return <Text class="truncate text-2xs text-faint">—</Text>;
    return (
      <View
        class={`h-5 max-w-full flex-row items-center self-start rounded-sm px-1.5 ${look.bgClass}`}
        style={look.mixToken !== undefined ? { backgroundColor: mix(look.mixToken ?? "water", 0.14) } : undefined}
      >
        <Text class={`truncate text-2xs font-medium ${look.textClass}`}>{opt?.label ?? raw}</Text>
      </View>
    );
  }
  if (col.kind === "multiSelect") {
    const items = baseCellItems(cell).map((val) => findSelectOption(col, val)?.label ?? val);
    return <Text class="truncate text-2xs text-ink">{items.join(", ") || "—"}</Text>;
  }
  if (col.kind === "checkbox") {
    const checked = cell?._tag === "bool" && cell.value;
    return <Icon name={checked ? "ticked" : "minus"} size={12} tone={checked ? "ok-ink" : "faint"} />;
  }
  if (col.kind === "issueRef" && cell?._tag === "issueRef" && cell.issueId !== "") {
    const iss = resolveIssueRef(ctx.issues, cell.issueId);
    return (
      <View
        role="button"
        onPress={() => ctx.onOpenIssue?.(iss?.id ?? cell.issueId)}
        class="h-5 max-w-full flex-row items-center gap-1 self-start rounded-sm bg-side px-1.5 hover:bg-hover"
      >
        <Icon name="issues" size={10} tone="accent" />
        <Text class="truncate tabular-nums text-2xs font-medium text-ink">{iss ? `#${iss.number}` : cell.issueId}</Text>
      </View>
    );
  }
  if (col.kind === "agentAction") {
    const spawnedId = cell?._tag === "agentRun" ? cell.spawnedIssueId : undefined;
    const summary = cell?._tag === "agentRun" ? cell.summary : undefined;
    const isRunning = ctx.runningKey === `${col.id}:${row.id}`;
    if (spawnedId !== undefined && spawnedId !== "") {
      const iss = resolveIssueRef(ctx.issues, spawnedId);
      return (
        <View
          role="button"
          onPress={() => ctx.onOpenIssue?.(iss?.id ?? spawnedId)}
          class="h-5 max-w-full flex-row items-center gap-1 self-start rounded-sm bg-ok-soft px-1.5 hover:opacity-85"
        >
          <Icon name="issues" size={10} tone="ok-ink" />
          <Text class="truncate tabular-nums text-2xs font-medium text-ok-ink">{iss ? `#${iss.number}` : spawnedId}</Text>
        </View>
      );
    }
    return (
      <View class="flex-row items-center gap-1">
        <If when={ctx.onRunAgentRow !== undefined}>
          <Button
            size="compact"
            tone="quiet"
            icon="play"
            disabled={isRunning}
            testID={`doc-base-embed-agent-${row.id}-${col.id}`}
            onPress={() => ctx.onRunAgentRow?.(col.id, row.id)}
          >
            {isRunning ? t("web.note.base.runningAgentColumn") : t("web.note.base.runAgentColumn")}
          </Button>
        </If>
        <If when={summary !== undefined && summary !== ""}>
          <Text class="min-w-0 flex-1 truncate text-2xs text-muted">{summary}</Text>
        </If>
      </View>
    );
  }
  if (col.kind === "noteRef" && cell?._tag === "noteRef") {
    const found = ctx.notes.find((n) => n.id === cell.noteId);
    return <Text class="truncate text-2xs text-ink">{found?.title ?? (raw || "—")}</Text>;
  }
  return <Text class="truncate text-2xs text-ink">{raw || "—"}</Text>;
}

export function BaseEmbedBlockView(props: {
  readonly block: BaseEmbedBlockData;
  readonly notes: readonly Note[];
  readonly issues?: readonly Issue[] | undefined;
  readonly highlightedRowId?: string | undefined;
  readonly annotationByRowId?: ReadonlyMap<string, DocAnnotationRef> | undefined;
  readonly annotationById?: ReadonlyMap<string, DocAnnotationRef> | undefined;
  readonly onUpdate: (next: BaseEmbedBlockData) => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  readonly onSelectReviewRow?: ((rowId: string, ref?: DocAnnotationRef) => void) | undefined;
}) {
  const queries = useQueryClient();
  const baseNotes = computed(() => props.notes.filter((n) => n.noteType === "base"));
  const target = computed(() => props.notes.find((n) => n.id === props.block.noteId));
  const liveSnap = useQuery(
    () =>
      noteBaseQuery({
        id: props.block.noteId,
        ...(props.block.sheetId !== undefined ? { sheetId: props.block.sheetId } : {}),
        ...(props.block.viewId !== undefined ? { viewId: props.block.viewId } : {}),
      }),
    {
      enabled: () => props.block.noteId !== "",
    },
  );
  const editing = signal(false);
  const creatingReview = signal(false);
  const runningKey = signal<string | undefined>(undefined);
  const filterText = signal("");
  const sortState = signal<{ readonly colId: string; readonly desc: boolean } | undefined>(undefined);
  const showAllRows = signal(true);
  const lightboxRowId = signal<string | undefined>(undefined);
  const snapData = computed(() => ready(liveSnap, undefined));

  const createReviewBaseHere = () => {
    if (untracked(creatingReview)) return;
    creatingReview.set(true);
    void api.note.base
      .create({ title: t("web.note.doc.reviewTemplateTitle"), template: "ui_review", announce: false })
      .then((made) => {
        void queries.invalidate({ prefix: ["notes"] });
        props.onUpdate({ ...props.block, noteId: made.note.id, sheetId: made.snapshot.activeSheetId, viewId: "v_table" });
      })
      .catch((e) => toast(reasonOf(e), "bad"))
      .finally(() => {
        creatingReview.set(false);
      });
  };

  const linkedRefOfRow = (row: BaseRow): DocAnnotationRef | undefined => {
    if (row.annotationRef !== undefined) {
      const direct = props.annotationById?.get(row.annotationRef.annotationId);
      if (direct !== undefined) return direct;
    }
    return props.annotationByRowId?.get(row.id);
  };

  const runAgentRow = (columnId: string, rowId: string) => {
    const snap = untracked(snapData);
    const key = `${columnId}:${rowId}`;
    runningKey.set(key);
    void api.note.base
      .runAgentColumn({
        id: props.block.noteId,
        ...(snap?.activeSheetId ? { sheetId: snap.activeSheetId } : {}),
        columnId,
        rowIds: [rowId],
        origin: "user",
      })
      .then((res) => {
        toast(t("web.note.base.agentRanToast", { n: res.executed }));
        void queries.invalidate({ prefix: ["note-base", props.block.noteId] });
      })
      .catch((e) => toast(reasonOf(e), "bad"))
      .finally(() => {
        if (untracked(runningKey) === key) runningKey.set(undefined);
      });
  };

  return (
    <View testID={`doc-base-embed-${props.block.id}`} class="group relative min-w-0 gap-1.5 py-1">
      <View class="min-w-0 flex-row items-center gap-2 pr-8">
        <View
          role="button"
          testID={`doc-base-embed-open-${props.block.id}`}
          onPress={() => {
            if (props.block.noteId !== "") props.onOpenNote(props.block.noteId);
          }}
          class="min-w-0 flex-1 flex-row items-center gap-2 rounded-sm hover:opacity-80"
        >
          <Icon name="catalog" size={14} tone="accent" />
          <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">
            {target()?.title ?? (props.block.noteId !== "" ? props.block.noteId : t("web.note.doc.selectBase"))}
          </Text>
        </View>
      </View>
      <View class="absolute top-0.5 right-0.5 z-10 opacity-0 group-hover:opacity-100 focus-within:opacity-100">
        <Popover
          open={editing()}
          onOpenChange={(e) => editing.set(e.open)}
          placement="bottom"
          align="end"
          offset={6}
          popupClass="w-64 max-h-60 gap-1 rounded-lg border border-line bg-elevated p-2 shadow-float"
          trigger={
            <View
              role="button"
              testID={`doc-base-embed-edit-${props.block.id}`}
              accessibilityLabel={t("web.note.doc.blockEdit")}
              tooltip={<Bubble text={t("web.note.doc.blockEdit")} />}
              class="rounded-md border border-line bg-elevated p-1 shadow-float hover:bg-hover"
            >
              <Icon name="edit" size={13} tone="muted" />
            </View>
          }
        >
          <Each of={baseNotes()} key={(n) => n.id}>
            {(n) => (
              <View
                role="button"
                onPress={() => {
                  props.onUpdate({ ...props.block, noteId: n().id });
                  editing.set(false);
                }}
                class="flex-row items-center justify-between rounded-sm px-2 py-1 hover:bg-hover"
              >
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">{n().title}</Text>
                <If when={n().id === props.block.noteId}>
                  <Icon name="check" size={12} tone="accent" />
                </If>
              </View>
            )}
          </Each>
        </Popover>
      </View>
      <If
        when={snapData()}
        else={
          <If
            when={props.block.noteId === ""}
            else={
              <If when={target()?.preview?._tag === "base" ? target()?.preview : undefined}>
                {(preview) => {
                  const basePreview = () => {
                    const p = preview();
                    return p._tag === "base" ? p : undefined;
                  };
                  return (
                    <If when={basePreview()}>
                      {(bp) => (
                        <View class="min-w-0 overflow-hidden rounded-md border border-line bg-page">
                          <Scroll horizontal scrollbar={false} class="w-full" contentClass="flex-row">
                            <View class="min-w-full">
                              <View class="flex-row border-b border-line bg-side px-2.5 py-1.5">
                                <Each of={bp().columns} key={(col) => col}>
                                  {(col) => (
                                    <View class="w-40 shrink-0 min-w-0 overflow-hidden pr-2">
                                      <Text class="truncate text-2xs font-semibold text-muted">{col()}</Text>
                                    </View>
                                  )}
                                </Each>
                              </View>
                              <Each of={bp().rows} key={(_, idx) => String(idx)}>
                                {(row) => (
                                  <View class="flex-row border-t border-line px-2.5 py-1.5">
                                    <Each of={row()} key={(_, cIdx) => String(cIdx)}>
                                      {(cell) => (
                                        <View class="w-40 shrink-0 min-w-0 overflow-hidden pr-2">
                                          <Text class="truncate text-2xs text-ink">{cell() || "—"}</Text>
                                        </View>
                                      )}
                                    </Each>
                                  </View>
                                )}
                              </Each>
                            </View>
                          </Scroll>
                        </View>
                      )}
                    </If>
                  );
                }}
              </If>
            }
          >
            <View class="flex-row flex-wrap items-center justify-between gap-2 rounded-md border border-dashed border-line bg-side px-3 py-2.5">
              <Text class="text-xs text-muted">{t("web.note.doc.selectBase")}</Text>
              <Button
                size="compact"
                tone="primary"
                icon="diff"
                disabled={creatingReview()}
                testID={`doc-base-embed-create-review-${props.block.id}`}
                onPress={createReviewBaseHere}
              >
                {t("web.note.doc.slash.reviewTable.label")}
              </Button>
            </View>
          </If>
        }
      >
        {(snap) => {
          const visibleCols = () => snap().columns;
          const processedRows = computed(() => {
            const cols = visibleCols();
            const q = filterText().trim().toLowerCase();
            let list = q ? snap().rows.filter((row) => cols.some((col) => baseCellAsText(row.cells[col.id]).toLowerCase().includes(q))) : [...snap().rows];
            const sort = sortState();
            if (sort) {
              list = [...list].toSorted((a, b) => {
                const cmp = baseCellAsText(a.cells[sort.colId]).localeCompare(baseCellAsText(b.cells[sort.colId]));
                return sort.desc ? -cmp : cmp;
              });
            }
            return list;
          });
          const displayedRows = computed(() => (showAllRows() ? processedRows() : processedRows().slice(0, 6)));
          const hasAnyLinkedPin = () => snap().rows.some((r) => linkedRefOfRow(r) !== undefined);
          const colWidth = (col: BaseColumn) => Math.max(112, Math.min(240, columnWidthPx(col)));
          const annotationsByRowId = computed(() => {
            const map = new Map<string, readonly MediaAnnotation[]>();
            for (const row of snap().rows) {
              const ref = linkedRefOfRow(row);
              if (ref) map.set(row.id, [ref.annotation]);
            }
            return map;
          });
          const lightboxRowIdx = computed(() => {
            const targetId = lightboxRowId();
            if (targetId === undefined) return undefined;
            const idx = processedRows().findIndex((r) => r.id === targetId);
            return idx >= 0 ? idx : undefined;
          });
          const toggleSort = (colId: string) => {
            const cur = untracked(sortState);
            if (!cur || cur.colId !== colId) sortState.set({ colId, desc: false });
            else if (!cur.desc) sortState.set({ colId, desc: true });
            else sortState.set(undefined);
          };

          return (
            <View class="min-w-0 gap-1.5">
              <View class="flex-row flex-wrap items-center justify-between gap-2">
                <SearchField
                  testid={`doc-base-embed-filter-${props.block.id}`}
                  value={filterText()}
                  onInput={(v) => filterText.set(v)}
                  placeholder={t("web.note.base.filterPlaceholder")}
                  label={t("web.note.base.filterPlaceholder")}
                  class="w-44"
                />
                <View class="flex-row items-center gap-1.5">
                  <Text class="text-2xs text-muted tabular-nums">{t("web.note.base.rowsCount", { n: processedRows().length })}</Text>
                  <If when={processedRows().length > 6}>
                    <Button
                      size="compact"
                      tone="quiet"
                      testID={`doc-base-embed-rows-toggle-${props.block.id}`}
                      onPress={() => showAllRows.set(!untracked(showAllRows))}
                    >
                      {showAllRows() ? t("web.note.doc.baseRowsLimit", { n: 6 }) : t("web.note.doc.baseRowsAll")}
                    </Button>
                  </If>
                </View>
              </View>
              <View class="min-w-0 overflow-hidden rounded-md border border-line bg-page">
                <Scroll horizontal scrollbar={false} class="w-full" contentClass="min-w-full flex-row">
                  <View class="min-w-full flex-1">
                    <View class="flex-row items-center gap-2 border-b border-line bg-side px-2.5 py-1.5">
                      <If when={hasAnyLinkedPin()}>
                        <View class="w-16 shrink-0">
                          <Text class="font-mono text-2xs font-semibold text-faint">#</Text>
                        </View>
                      </If>
                      <Each of={visibleCols()} key={(col) => col.id}>
                        {(col) => {
                          const activeSort = () => (sortState()?.colId === col().id ? sortState() : undefined);
                          return (
                            <View
                              role="button"
                              testID={`doc-base-embed-col-${props.block.id}-${col().id}`}
                              onPress={() => toggleSort(col().id)}
                              class="shrink-0 min-w-0 flex-row items-center gap-1 overflow-hidden rounded-xs py-0.5 hover:bg-hover"
                              style={{ width: colWidth(col()) }}
                            >
                              <Text class="min-w-0 flex-1 truncate text-2xs font-semibold text-muted">{col().name}</Text>
                              <If when={activeSort()}>{(s) => <Text class="font-mono text-2xs text-accent">{s().desc ? "↓" : "↑"}</Text>}</If>
                            </View>
                          );
                        }}
                      </Each>
                    </View>
                    <Scroll class="max-h-96" contentClass="min-w-full">
                      <Each of={displayedRows()} key={(row) => row.id}>
                        {(row) => {
                          const linked = () => linkedRefOfRow(row());
                          const isHighlighted = () => props.highlightedRowId === row().id;
                          const pinVisual = () => {
                            const ref = linked();
                            return ref ? severityVisualOf(ref.annotation.severity) : undefined;
                          };
                          const pinResolved = () => linked()?.annotation.status === "resolved";
                          return (
                            <Pressable
                              role="button"
                              testID={`doc-base-embed-row-${props.block.id}-${row().id}`}
                              accessibilityState={{ selected: isHighlighted() }}
                              onPress={() => props.onSelectReviewRow?.(row().id, linked())}
                              class={`relative flex-row items-center gap-2 border-t border-line px-2.5 py-1.5 ${isHighlighted() ? "bg-selected" : "hover:bg-hover"}`}
                            >
                              <If when={isHighlighted()}>
                                <View class="pointer-events-none absolute top-0 bottom-0 left-0 w-0.5 bg-focus" />
                              </If>
                              <If when={hasAnyLinkedPin()}>
                                <View class="w-16 shrink-0 flex-row items-center">
                                  <If when={linked()} else={<Text class="font-mono text-2xs text-faint">—</Text>}>
                                    {(ref) => (
                                      <View
                                        testID={`doc-base-embed-pin-${row().id}`}
                                        class={`h-5 flex-row items-center gap-1 rounded-full px-1.5 ${
                                          pinResolved() ? "bg-leaf" : (pinVisual()?.badgeBgClass ?? "bg-accent")
                                        }`}
                                      >
                                        <Text
                                          class={`text-2xs font-bold tabular-nums ${
                                            pinResolved() ? "text-paper" : (pinVisual()?.badgeTextClass ?? "text-paper")
                                          }`}
                                        >
                                          {t("web.note.annotation.jumpToPin", { n: ref().annotation.number })}
                                        </Text>
                                      </View>
                                    )}
                                  </If>
                                </View>
                              </If>
                              <Each of={visibleCols()} key={(col) => col.id}>
                                {(col) => (
                                  <View class="shrink-0 min-w-0 overflow-hidden" style={{ width: colWidth(col()) }}>
                                    {renderBaseEmbedCell(col(), row().cells[col().id], row(), {
                                      baseNoteId: props.block.noteId,
                                      notes: props.notes,
                                      issues: props.issues ?? [],
                                      runningKey: runningKey(),
                                      onOpenIssue: props.onOpenIssue,
                                      onRunAgentRow: runAgentRow,
                                      onOpenMediaRow: (rId) => lightboxRowId.set(rId),
                                    })}
                                  </View>
                                )}
                              </Each>
                            </Pressable>
                          );
                        }}
                      </Each>
                    </Scroll>
                  </View>
                </Scroll>
              </View>
              <VisualReviewLightbox
                rows={processedRows()}
                columns={visibleCols()}
                rowIndex={lightboxRowIdx()}
                noteId={props.block.noteId}
                annotationsByRowId={annotationsByRowId()}
                issues={props.issues}
                onRowIndex={(nextIdx) => {
                  if (nextIdx === undefined) {
                    lightboxRowId.set(undefined);
                    return;
                  }
                  const targetRow = processedRows().at(nextIdx);
                  if (targetRow) lightboxRowId.set(targetRow.id);
                }}
                onOpenIssue={props.onOpenIssue}
              />
            </View>
          );
        }}
      </If>
    </View>
  );
}

export function IssueCardBlockView(props: {
  readonly block: IssueCardBlockData;
  readonly issues: readonly Issue[];
  readonly onUpdate: (next: IssueCardBlockData) => void;
  readonly onOpenIssue: (id: IssueId) => void;
}) {
  const resolved = computed(() => resolveIssueRef(props.issues, props.block.issueId));
  const picking = signal(false);

  return (
    <View testID={`doc-issue-card-${props.block.id}`} class="group relative min-w-0 py-0.5">
      <View class="flex-row items-center gap-2 rounded-md border border-line bg-page px-3 py-2 pr-10 hover:border-faint">
        <If
          when={resolved()}
          else={
            <View role="button" onPress={() => picking.set(true)} class="min-w-0 flex-1 flex-row items-center gap-2">
              <Icon name="issues" size={14} tone="muted" />
              <Text class="truncate text-xs text-muted">{props.block.issueId !== "" ? `#${props.block.issueId}` : t("web.note.doc.selectIssue")}</Text>
            </View>
          }
        >
          {(issue) => (
            <View
              role="button"
              testID={`doc-issue-card-open-${issue().id}`}
              onPress={() => props.onOpenIssue(issue().id)}
              class="min-w-0 flex-1 flex-row items-center gap-2 rounded-sm hover:opacity-80"
            >
              <Dot tone={ISSUE_STATUS_TONES[issue().status]} size={9} ring={false} />
              <Text class="shrink-0 text-xs text-muted tabular-nums">{`#${issue().number}`}</Text>
              <Text class="min-w-0 flex-1 truncate text-sm font-medium text-ink">{issue().title}</Text>
              <View class="shrink-0 rounded-sm bg-side px-1.5 py-0.5">
                <Text class="text-2xs font-medium text-muted">{statusLabel(issue().status)}</Text>
              </View>
            </View>
          )}
        </If>
      </View>
      <View class="absolute top-2 right-2 z-10 opacity-0 group-hover:opacity-100 focus-within:opacity-100">
        <Popover
          open={picking()}
          onOpenChange={(e) => picking.set(e.open)}
          placement="bottom"
          align="end"
          offset={6}
          popupClass="w-72 max-h-52 gap-0.5 rounded-lg border border-line bg-elevated p-1.5 shadow-float"
          trigger={
            <View
              role="button"
              testID={`doc-issue-card-edit-${props.block.id}`}
              accessibilityLabel={t("web.note.doc.blockEdit")}
              tooltip={<Bubble text={t("web.note.doc.blockEdit")} />}
              class="rounded-md border border-line bg-elevated p-1 shadow-float hover:bg-hover"
            >
              <Icon name="edit" size={13} tone="muted" />
            </View>
          }
        >
          <Each of={props.issues.slice(0, 12)} key={(iss) => iss.id}>
            {(iss) => (
              <View
                role="button"
                onPress={() => {
                  props.onUpdate({ ...props.block, issueId: iss().id });
                  picking.set(false);
                }}
                class="flex-row items-center gap-2 rounded-sm px-2 py-1 hover:bg-hover"
              >
                <Dot tone={ISSUE_STATUS_TONES[iss().status]} size={8} ring={false} />
                <Text class="tabular-nums text-2xs text-muted">{`#${iss().number}`}</Text>
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">{iss().title}</Text>
              </View>
            )}
          </Each>
        </Popover>
      </View>
    </View>
  );
}

export function IssueListBlockView(props: {
  readonly block: IssueListBlockData;
  readonly issues: readonly Issue[];
  readonly onUpdate: (next: IssueListBlockData) => void;
  readonly onOpenIssue: (id: IssueId) => void;
}) {
  const editing = signal(false);
  const matched = computed(
    () => coreBridge()?.issueListIssues?.([...props.issues], props.block.repo, props.block.status, props.block.tag, props.block.limit) ?? [],
  );

  return (
    <View testID={`doc-issue-list-${props.block.id}`} class="group relative min-w-0 gap-1.5 py-1">
      <View class="min-w-0 flex-row items-center gap-1.5 pr-8">
        <Icon name="issues" size={14} tone="muted" />
        <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">{t("web.note.doc.issuesTitle", { n: matched().length })}</Text>
        <If when={props.block.repo}>{(r) => <Text class="truncate font-mono text-2xs text-faint">{r()}</Text>}</If>
        <If when={props.block.status}>{(s) => <Text class="truncate text-2xs text-faint">{s()}</Text>}</If>
        <If when={props.block.tag}>{(tg) => <Text class="truncate text-2xs text-faint">{`#${tg()}`}</Text>}</If>
      </View>
      <View class="absolute top-0.5 right-0.5 z-10 opacity-0 group-hover:opacity-100 focus-within:opacity-100">
        <Popover
          open={editing()}
          onOpenChange={(e) => editing.set(e.open)}
          placement="bottom"
          align="end"
          offset={6}
          popupClass="w-72 gap-2 rounded-lg border border-line bg-elevated p-3 shadow-float"
          trigger={
            <View
              role="button"
              testID={`doc-issue-list-edit-${props.block.id}`}
              accessibilityLabel={t("web.note.doc.issueListFilter")}
              tooltip={<Bubble text={t("web.note.doc.issueListFilter")} />}
              class="rounded-md border border-line bg-elevated p-1 shadow-float hover:bg-hover"
            >
              <Icon name="filter" size={13} tone="muted" />
            </View>
          }
        >
          <TextInput
            value={props.block.repo ?? ""}
            placeholder={t("web.note.doc.repoFilter")}
            onInput={(v) => props.onUpdate({ ...props.block, repo: v || undefined })}
          />
          <Combobox<IssueStatus | "">
            label={t("web.note.doc.statusFilter")}
            placeholder={t("web.note.doc.statusFilter")}
            size="control"
            text="xs"
            clearable
            options={IssueStatusValues.map((s) => ({ value: s, label: t(`shared.status.${s}`) }))}
            value={props.block.status ?? ""}
            onChange={(v) => props.onUpdate({ ...props.block, status: v === "" ? undefined : v })}
            onClear={() => props.onUpdate({ ...props.block, status: undefined })}
          />
          <TextInput
            value={props.block.tag ?? ""}
            placeholder={t("web.note.doc.tagFilter")}
            onInput={(v) => props.onUpdate({ ...props.block, tag: v || undefined })}
          />
        </Popover>
      </View>
      <If when={matched().length > 0} else={<Text class="text-xs text-faint">{t("web.base.table.empty")}</Text>}>
        <View class="overflow-hidden rounded-md border border-line bg-page">
          <Each of={matched()} key={(iss) => iss.id}>
            {(iss) => (
              <View
                role="button"
                testID={`doc-issue-list-row-${iss().id}`}
                onPress={() => props.onOpenIssue(iss().id)}
                class="flex-row items-center gap-2 border-b border-line px-2.5 py-1.5 last:border-b-0 hover:bg-hover"
              >
                <Dot tone={ISSUE_STATUS_TONES[iss().status]} size={8} ring={false} />
                <Text class="shrink-0 text-2xs text-muted tabular-nums">{`#${iss().number}`}</Text>
                <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{iss().title}</Text>
                <Text class="shrink-0 text-2xs text-faint">{statusLabel(iss().status)}</Text>
              </View>
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}
