// Declarative Markdown wrapper backed by native Rust `vibevalley/rich` (`VvMarkdown`).
// Issue numbers (#12), @mentions, Shiki code blocks, Mermaid diagrams,
// JSON Canvas, SVG Charts, reactive GenUI, and LaTeX math are all handled natively in Rust.
import { cleanup, Clipboard, computed, effect, Image, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { formatGenUiAction } from "./code/GenUi";
import { Compare } from "./Compare";
import { splitMarkdownCompareBlocks, type CompareSpec } from "./compareModel";
import { fileKind, kindIcon } from "./domain/AttachmentTile";
import {
  fileUrl,
  followDesignHref,
  getDesignCoreBridge,
  useDesignHost,
  type DesignCodeCopyEvent,
  type DesignDiagramPressEvent,
  type DesignGenUiActionEvent,
  type DesignIssuePressEvent,
  type DesignMentionPressEvent,
  type DesignTaskPressEvent,
} from "./host";
import { Icon } from "./Icon";
import { Lightbox, type Picture } from "./Lightbox";
import { RichPreviewModal, type RichPreviewPayload } from "./RichPreviewModal";

interface MarkdownAttachmentImageSpec {
  readonly key: string;
  readonly id: string;
  readonly alt: string;
  readonly rawUrl: string;
}

type MarkdownSegment =
  | { readonly kind: "markdown"; readonly text: string }
  | { readonly kind: "compare"; readonly raw: string; readonly spec: CompareSpec }
  | { readonly kind: "images"; readonly items: readonly MarkdownAttachmentImageSpec[] };

/** Extracts a VibeValley attachment id via native Rust `VvCore`. */
function extractAttachmentId(rawUrl: string): string | undefined {
  return getDesignCoreBridge()?.extractAttachmentId?.(rawUrl) ?? undefined;
}

function appendMarkdownText(out: MarkdownSegment[], text: string): void {
  const normalized = text.replace(/^(?:[ \t]*\n)+|(?:\n[ \t]*)+$/gu, "");
  if (normalized.trim() === "") return;
  const last = out.at(-1);
  if (last?.kind === "markdown") out[out.length - 1] = { kind: "markdown", text: `${last.text}\n${normalized}` };
  else out.push({ kind: "markdown", text: normalized });
}

/** Splits Markdown around inline attachment images via native Rust `VvCore`. */
function splitMarkdownAttachmentImages(text: string, counter: { next: number }): MarkdownSegment[] {
  if (text === "") return [];
  if (!text.includes("/api/v1/attachment/")) return [{ kind: "markdown", text }];
  const native = getDesignCoreBridge()?.splitAttachmentImages;
  if (!native) return [{ kind: "markdown", text }];
  return native(text).flatMap<MarkdownSegment>((seg) => {
    if (seg.kind === "images" && seg.items.length > 0) {
      return [{ kind: "images", items: seg.items.map((it) => ({ key: `img:${counter.next++}`, id: it.id, alt: it.alt, rawUrl: it.rawUrl })) }];
    }
    return seg.text ? [{ kind: "markdown", text: seg.text }] : [];
  });
}

function splitMarkdownSegments(text: string): MarkdownSegment[] {
  const base = splitMarkdownCompareBlocks(text);
  const counter = { next: 0 };
  const out: MarkdownSegment[] = [];
  for (const seg of base) {
    if (seg.kind === "compare") {
      out.push(seg);
      continue;
    }
    for (const piece of splitMarkdownAttachmentImages(seg.text, counter)) {
      if (piece.kind === "markdown") {
        appendMarkdownText(out, piece.text);
      } else if (piece.kind === "images") {
        const last = out.at(-1);
        if (last?.kind === "images") {
          out[out.length - 1] = { kind: "images", items: [...last.items, ...piece.items] };
        } else {
          out.push(piece);
        }
      }
    }
  }
  return out;
}

/** Returns attachment IDs embedded as inline markdown images outside fenced/inline code blocks. */
export function extractInlineAttachmentIds(text: string): ReadonlySet<string> {
  if (!text.includes("/api/v1/attachment/")) return new Set();
  const ids = new Set<string>();
  for (const seg of splitMarkdownSegments(text)) {
    if (seg.kind !== "images") continue;
    for (const item of seg.items) ids.add(item.id);
  }
  return ids;
}

export interface MarkdownProps {
  text: string;
  class?: string | undefined;
  size?: "base" | "sm" | "doc";
  baseDir?: string | null;
  issueRevision?: number | undefined;
  mentions?: boolean;
  streaming?: boolean;
  selectable?: boolean;
  onLinkPress?: ((url: string) => void) | undefined;
  onIssuePress?: (event: DesignIssuePressEvent) => void;
  onMentionPress?: (event: DesignMentionPressEvent) => void;
  onTaskPress?: (event: DesignTaskPressEvent) => void;
  onCodeCopy?: (event: DesignCodeCopyEvent) => void;
  onGenUiAction?: (event: DesignGenUiActionEvent) => void;
  onDiagramPress?: (event: DesignDiagramPressEvent) => void;
}

interface MarkdownChunkProps {
  readonly text: string;
  readonly class?: string | undefined;
  readonly size: "base" | "sm" | "doc";
  readonly baseDir?: string | undefined;
  readonly issueRevision?: number | undefined;
  readonly mentions?: boolean | undefined;
  readonly streaming?: boolean | undefined;
  readonly selectable?: boolean | undefined;
  readonly onIssuePress?: ((event: DesignIssuePressEvent) => void) | undefined;
  readonly onMentionPress?: ((event: DesignMentionPressEvent) => void) | undefined;
  readonly onTaskPress?: ((event: DesignTaskPressEvent) => void) | undefined;
  readonly onCodeCopy?: ((event: DesignCodeCopyEvent) => void) | undefined;
  readonly onGenUiAction: (event: DesignGenUiActionEvent) => void;
  readonly onDiagramPress: (event: DesignDiagramPressEvent) => void;
  readonly onOpenLink: (url: string) => void;
  readonly onDefaultIssuePress: (number: number) => void;
}

function MarkdownAttachmentImage(props: {
  readonly item: MarkdownAttachmentImageSpec;
  readonly onPicture: (key: string, pic: Picture | undefined) => void;
  readonly onOpen: (key: string) => void;
}) {
  const designHost = useDesignHost();
  const file = designHost.useAttachmentFile(() => props.item.id);
  const resolved = computed(() => {
    const f = file();
    const label = props.item.alt || f?.name || props.item.id;
    if (f) {
      const kind = fileKind(f.type);
      if (kind === "image") {
        const pic: Picture = { src: fileUrl(f.path), name: label, path: f.path };
        return { kind: "image" as const, picture: pic };
      }
      return { kind: "file" as const, name: label, fileKind: kind };
    }
    if (/^https?:\/\//iu.test(props.item.rawUrl)) {
      const pic: Picture = { src: props.item.rawUrl, name: label };
      return { kind: "image" as const, picture: pic };
    }
    return { kind: "missing" as const, name: label };
  });

  effect(() => {
    const res = resolved();
    untracked(() => props.onPicture(props.item.key, res.kind === "image" ? res.picture : undefined));
  });
  cleanup(() => {
    const key = untracked(() => props.item.key);
    props.onPicture(key, undefined);
  });

  return (
    <If
      when={(() => {
        const r = resolved();
        return r.kind === "image" ? r.picture : undefined;
      })()}
      else={
        <View
          role="button"
          testID={`markdown-attachment-${props.item.id}`}
          accessibilityLabel={resolved().name}
          onPress={() => void designHost.openAttachment(props.item.id).catch((e: unknown) => designHost.toast(designHost.formatError(e), "bad"))}
          class="max-w-full flex-row items-center gap-1.5 rounded-md border border-line bg-side px-2.5 py-1.5 hover:bg-hover"
        >
          <Icon
            name={(() => {
              const r = resolved();
              return r.kind === "file" ? kindIcon[r.fileKind] : "image";
            })()}
            size={14}
            tone="muted"
          />
          <Text class="min-w-0 truncate text-xs font-medium text-ink">{resolved().name}</Text>
        </View>
      }
    >
      {(pic) => (
        <View
          role="button"
          testID={`markdown-image-${props.item.id}`}
          accessibilityLabel={pic().name}
          onPress={() => props.onOpen(props.item.key)}
          class="max-w-full self-start overflow-hidden rounded-md border border-line bg-side hover:border-faint hover:opacity-90"
        >
          <Image testID="markdown-image-thumb" src={pic().src} accessibilityLabel={pic().name} class="h-44 w-72 max-w-full bg-side object-contain" />
        </View>
      )}
    </If>
  );
}

// The `VvCore.setIssueDirectory` revision every native Markdown draws its `#12` chips from: the app sets it when it hands
// the board's issues to Rust, and the chips redraw.
const issueChipRevision = signal(0);

/** The revision `VvCore.setIssueDirectory` returned, for every Markdown's `#12` chips. */
export function setMarkdownIssueRevision(revision: number): void {
  if (revision !== untracked(issueChipRevision)) issueChipRevision.set(revision);
}

function MarkdownChunk(props: MarkdownChunkProps) {
  const native = useDesignHost().rich();
  if (!native) return <Text class={`text-ink ${props.class ?? ""}`}>{props.text}</Text>;
  const VvMarkdown = native.VvMarkdown;
  return (
    <VvMarkdown
      text={props.text}
      size={props.size}
      baseDir={props.baseDir ?? null}
      mentions={props.mentions === true}
      issueRevision={props.issueRevision ?? issueChipRevision()}
      streaming={props.streaming === true}
      selectable={props.selectable ?? true}
      class={props.class}
      onLinkPress={(e) => props.onOpenLink(e.url)}
      onIssuePress={(e) => {
        if (props.onIssuePress) props.onIssuePress(e);
        else props.onDefaultIssuePress(e.number);
      }}
      onMentionPress={props.onMentionPress}
      onTaskPress={props.onTaskPress}
      onCodeCopy={props.onCodeCopy}
      onGenUiAction={props.onGenUiAction}
      onDiagramPress={props.onDiagramPress}
    />
  );
}

/** Chat text, descriptions, notes, and reports. */
export function Markdown(props: MarkdownProps) {
  const designHost = useDesignHost();
  const preview = signal<RichPreviewPayload | undefined>(undefined);
  const knownPictures = signal<ReadonlyMap<string, Picture>>(new Map());
  const lightboxAt = signal<number | undefined>(undefined);
  const size = () => props.size ?? "base";
  const openLink = (url: string) => {
    if (props.onLinkPress) {
      props.onLinkPress(url);
      return;
    }
    const attachmentId = extractAttachmentId(url);
    if (attachmentId !== undefined) {
      void designHost.openAttachment(attachmentId).catch((e: unknown) => designHost.toast(designHost.formatError(e), "bad"));
      return;
    }
    if (/^file:\/\//iu.test(url)) {
      const stripped = url
        .replace(/^file:\/\/(?:localhost)?/iu, "")
        .split("#")[0]
        .split("?")[0]
        .replace(/:\d+(?::\d+)?$/u, "");
      let localPath = stripped;
      try {
        localPath = decodeURIComponent(stripped);
      } catch {
        // Keep raw path if percent sequences are malformed.
      }
      if (localPath) {
        void designHost.openFile(localPath);
        return;
      }
    }
    followDesignHref(designHost, url);
  };
  const openIssue = (number: number) => designHost.navigate(`/issues/${number}`);
  const handleDiagramPress = (event: DesignDiagramPressEvent) => {
    if (props.onDiagramPress) {
      props.onDiagramPress(event);
      return;
    }
    preview.set({ kind: "mermaid", source: event.source });
  };
  const handleGenUiAction = (event: DesignGenUiActionEvent) => {
    if (props.onGenUiAction) {
      props.onGenUiAction(event);
      return;
    }
    const action = event.action.trim();
    const payload = event.payload.trim();
    if (action === "navigate" && payload.startsWith("/")) {
      designHost.navigate(payload);
      return;
    }
    if (action === "copy" && payload) {
      void Clipboard.writeText(payload).then(
        () => designHost.toast(t("web.base.rich.copied")),
        () => undefined,
      );
      return;
    }
    const summary = formatGenUiAction(event);
    if (summary) designHost.toast(summary);
  };
  const segments = computed(() => splitMarkdownSegments(props.text));
  const hasRichSegments = computed(() => segments().some((seg) => seg.kind !== "markdown"));
  const keyedSegments = computed(() => {
    let mdIdx = 0;
    let cmpIdx = 0;
    let imgsIdx = 0;
    return segments().map((seg) => {
      switch (seg.kind) {
        case "compare":
          return { ...seg, key: `cmp:${cmpIdx++}` };
        case "images":
          return { ...seg, key: `imgs:${imgsIdx++}` };
        case "markdown":
          return { ...seg, key: `md:${mdIdx++}` };
      }
    });
  });

  const imageItems = computed(() => segments().flatMap((seg) => (seg.kind === "images" ? seg.items : [])));
  const lightboxEntries = computed(() => {
    const map = knownPictures();
    return imageItems().flatMap((item) => {
      const pic = map.get(item.key);
      return pic ? [{ key: item.key, picture: pic }] : [];
    });
  });
  const lightboxPictures = computed(() => lightboxEntries().map((e) => e.picture));

  const setKnownPicture = (key: string, pic: Picture | undefined) => {
    const prev = untracked(knownPictures);
    const existing = prev.get(key);
    if (existing?.src === pic?.src && existing?.name === pic?.name && existing?.path === pic?.path) {
      return;
    }
    const next = new Map(prev);
    if (pic) next.set(key, pic);
    else next.delete(key);
    knownPictures.set(next);
  };

  const openLightboxFor = (key: string) => {
    const idx = untracked(lightboxEntries).findIndex((e) => e.key === key);
    if (idx >= 0) lightboxAt.set(idx);
  };

  const Chunk = (p: { readonly text: string; readonly class?: string | undefined }) => (
    <MarkdownChunk
      text={p.text}
      class={p.class}
      size={size()}
      baseDir={props.baseDir ?? undefined}
      issueRevision={props.issueRevision}
      mentions={props.mentions}
      streaming={props.streaming}
      selectable={props.selectable}
      onIssuePress={props.onIssuePress}
      onMentionPress={props.onMentionPress}
      onTaskPress={props.onTaskPress}
      onCodeCopy={props.onCodeCopy}
      onGenUiAction={handleGenUiAction}
      onDiagramPress={handleDiagramPress}
      onOpenLink={openLink}
      onDefaultIssuePress={openIssue}
    />
  );

  return (
    <>
      <If when={hasRichSegments()} else={<Chunk text={props.text} class={props.class} />}>
        <View testID="markdown-compare-flow" class={`min-w-0 gap-2 ${props.class ?? ""}`}>
          <Each of={keyedSegments()} key={(seg) => seg.key}>
            {(seg) => (
              <If
                when={(() => {
                  const s = seg();
                  return s.kind === "compare" ? s.spec : undefined;
                })()}
                else={
                  <If
                    when={(() => {
                      const s = seg();
                      return s.kind === "images" ? s.items : undefined;
                    })()}
                    else={
                      <Chunk
                        text={(() => {
                          const s = seg();
                          return s.kind === "markdown" ? s.text : "";
                        })()}
                      />
                    }
                  >
                    {(items) => (
                      <View testID="markdown-image-strip" class="flex-row flex-wrap items-start gap-2">
                        <Each of={items()} key={(item) => item.key}>
                          {(item) => <MarkdownAttachmentImage item={item()} onPicture={setKnownPicture} onOpen={openLightboxFor} />}
                        </Each>
                      </View>
                    )}
                  </If>
                }
              >
                {(spec) => <Compare spec={spec()} />}
              </If>
            )}
          </Each>
        </View>
      </If>
      <Lightbox pictures={lightboxPictures()} at={lightboxAt()} onAt={(at) => lightboxAt.set(at)} />
      <RichPreviewModal payload={preview()} onClose={() => preview.set(undefined)} />
    </>
  );
}
