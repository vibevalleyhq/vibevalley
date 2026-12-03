import { computed, effect, PanResponder, signal, Text, untracked, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import type { LibraryItem, Note, NoteCover } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { fileUrl } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import { Pressable } from "../../../design/layout";
import { Popover } from "../../../design/Popover";
import { Slider } from "../../../design/Slider";
import { toast } from "../../../design/toasts";
import { VvResolvedMedia } from "../../../design/VvResolvedMedia";
import { createAct } from "../../../infra/act";
import { api } from "../../../infra/api";
import { pickFile } from "../../../infra/attachmentFile";
import { libraryQuery } from "../../../infra/libraryQuery";
import { ready, resourceTag, useQuery, useQueryClient } from "../../../infra/query";
import { useVdpNode } from "../../../infra/vdpProbe";
import { useResolvedNoteMediaSrc } from "./resolveMediaSrc";

export interface DocCoverBannerProps {
  readonly note: Note;
  readonly onOpenAiImage: () => void;
  readonly onCoverUpdated?: ((cover: NoteCover | undefined) => void) | undefined;
}

const COVER_PRESETS = [
  { key: "preset:morning", id: "morning", labelKey: "web.note.cover.presetMorning", swatch: "bg-warn-soft" },
  { key: "preset:day", id: "day", labelKey: "web.note.cover.presetDay", swatch: "bg-ok-soft" },
  { key: "preset:evening", id: "evening", labelKey: "web.note.cover.presetEvening", swatch: "bg-bad-soft" },
  { key: "preset:night", id: "night", labelKey: "web.note.cover.presetNight", swatch: "bg-selected" },
  { key: "preset:paper", id: "paper", labelKey: "web.note.cover.presetPaper", swatch: "bg-side" },
] as const;

function coverUrlOf(note: { readonly cover?: NoteCover | undefined }): string | undefined {
  const cover = note.cover;
  if (!cover) return undefined;
  if (cover.path !== "") return fileUrl(cover.path);
  return cover.url !== "" ? cover.url : undefined;
}

function clampFocal(v: number): number {
  return Math.min(1, Math.max(0, Number.isFinite(v) ? v : 0.5));
}

/**
 * Interactive cover banner and picker (`asset/cover.<hash>.<ext>`, Papertrails presets,
 * file upload, media library, AI generation, vertical focalY repositioning, and clear).
 */
export function DocCoverBanner(props: DocCoverBannerProps) {
  const queries = useQueryClient();
  const pickerOpen = signal(false);
  const libraryPickerOpen = signal(false);
  const repositioning = signal(false);
  const coverAct = createAct((msg) => toast(msg, "bad"));
  const busy = coverAct.busy;
  const optimisticCover = signal<{ readonly cover?: NoteCover | undefined } | undefined>(undefined);
  const draftFocalY = signal(0.5);
  let stripRef: ViewRef | undefined;
  let dragStartY = 0;
  let dragStartFocal = 0.5;
  let stripHeight = 160;

  let lastPropNoteId = untracked(() => props.note.id);
  let lastPropCover = untracked(() => props.note.cover);
  effect(() => {
    const nextId = props.note.id;
    const nextCover = props.note.cover;
    const noteChanged = nextId !== lastPropNoteId;
    if (!noteChanged && nextCover === lastPropCover) return;
    lastPropNoteId = nextId;
    lastPropCover = nextCover;
    optimisticCover.set(undefined);
    if (noteChanged) {
      pickerOpen.set(false);
      libraryPickerOpen.set(false);
      repositioning.set(false);
    }
  });

  const effectiveCover = computed((): NoteCover | undefined => {
    const opt = optimisticCover();
    return opt !== undefined ? opt.cover : props.note.cover;
  });

  const directCoverSrc = computed(() => coverUrlOf({ cover: effectiveCover() }));
  const assetRelPath = computed(() => {
    if (directCoverSrc() !== undefined) return "";
    return effectiveCover()?.assetPath ?? "";
  });
  const resolvedAssetSrc = useResolvedNoteMediaSrc(assetRelPath, () => props.note.id);
  const coverSrc = computed(() => directCoverSrc() ?? resolvedAssetSrc());

  const activeFocalY = computed(() => {
    if (repositioning()) return draftFocalY();
    return clampFocal(effectiveCover()?.focalY ?? 0.5);
  });

  const libraryRes = useQuery(() => libraryQuery({ text: "", sort: "recent" }), {
    enabled: () => pickerOpen() && libraryPickerOpen(),
  });
  const libraryImages = computed((): readonly LibraryItem[] => ready(libraryRes, []).filter((item) => item.attachment.type.startsWith("image/")));

  const applyCoverResult = (next: NoteCover | undefined) => {
    optimisticCover.set({ cover: next });
    props.onCoverUpdated?.(next);
    void queries.invalidateTags([resourceTag.note(props.note.id), resourceTag.notes(), resourceTag.noteDoc(props.note.id)]);
  };

  const runCoverAction = async (work: () => Promise<void>) => {
    if (untracked(busy)) return;
    await coverAct.run(work);
  };

  const handleSelectPreset = (presetKey: string) => {
    pickerOpen.set(false);
    libraryPickerOpen.set(false);
    void runCoverAction(async () => {
      const saved = await api.note.cover.set({
        id: props.note.id,
        assetPath: presetKey,
        source: "preset",
        focalY: 0.5,
      });
      applyCoverResult(saved ?? undefined);
      toast(t("web.note.cover.saved"));
    });
  };

  const handleUpload = () => {
    pickerOpen.set(false);
    libraryPickerOpen.set(false);
    void runCoverAction(async () => {
      const picked = await pickFile();
      if (!picked) return;
      const res = await api.note.asset.import({
        id: props.note.id,
        sourcePath: picked.path,
        setAsCover: true,
        source: "upload",
        focalY: 0.5,
      });
      applyCoverResult(res.cover);
      toast(t("web.note.cover.saved"));
    });
  };

  const handlePickLibraryItem = (item: LibraryItem) => {
    pickerOpen.set(false);
    libraryPickerOpen.set(false);
    void runCoverAction(async () => {
      const res = await api.note.asset.import({
        id: props.note.id,
        attachmentId: item.attachment.id,
        setAsCover: true,
        source: "library",
        focalY: 0.5,
      });
      applyCoverResult(res.cover);
      toast(t("web.note.cover.saved"));
    });
  };

  const handleStartReposition = () => {
    draftFocalY.set(clampFocal(effectiveCover()?.focalY ?? 0.5));
    repositioning.set(true);
    void stripRef?.measure().then(
      (m) => {
        if (m && m.bounds.size.height > 0) stripHeight = m.bounds.size.height;
      },
      () => {},
    );
  };

  const handleDoneReposition = () => {
    const nextY = clampFocal(untracked(draftFocalY));
    repositioning.set(false);
    void runCoverAction(async () => {
      const saved = await api.note.cover.set({
        id: props.note.id,
        focalY: nextY,
      });
      applyCoverResult(saved ?? undefined);
      toast(t("web.note.cover.saved"));
    });
  };

  const handleRemove = () => {
    repositioning.set(false);
    pickerOpen.set(false);
    void runCoverAction(async () => {
      await api.note.cover.set({
        id: props.note.id,
        clear: true,
      });
      applyCoverResult(undefined);
      toast(t("web.note.cover.removed"));
    });
  };

  const dragPan = PanResponder.create({
    onStartShouldSetPanResponder: () => untracked(repositioning),
    onMoveShouldSetPanResponder: () => untracked(repositioning),
    onPanResponderGrant: (_e, g) => {
      dragStartY = g.y0;
      dragStartFocal = untracked(draftFocalY);
    },
    onPanResponderMove: (_e, g) => {
      if (!untracked(repositioning)) return;
      const dy = g.moveY - dragStartY;
      const delta = -dy / Math.max(80, stripHeight);
      draftFocalY.set(clampFocal(Number((dragStartFocal + delta).toFixed(2))));
    },
  });

  const renderPickerContent = () => (
    <View testID="doc-cover-picker" class="w-72 gap-2.5">
      <Text class="text-xs font-semibold text-muted">{t("web.note.cover.presets")}</Text>
      <View class="flex-row flex-wrap gap-1.5">
        <Each of={COVER_PRESETS} key={(p) => p.key}>
          {(p) => (
            <View
              role="button"
              testID={`doc-cover-preset-${p().id}`}
              onPress={() => handleSelectPreset(p().key)}
              class={`flex-row items-center gap-1.5 rounded-md border border-line px-2 py-1 hover:border-accent hover:bg-hover ${p().swatch}`}
            >
              <Text class="text-xs font-medium text-ink">{t(p().labelKey)}</Text>
            </View>
          )}
        </Each>
      </View>
      <View class="h-px bg-line" />
      <View class="flex-row flex-wrap gap-1.5">
        <Button size="compact" icon="upload" testID="doc-cover-upload" disabled={busy()} onPress={handleUpload}>
          {t("web.note.cover.upload")}
        </Button>
        <Button size="compact" icon="artifacts" testID="doc-cover-from-library" disabled={busy()} onPress={() => libraryPickerOpen.set(!libraryPickerOpen())}>
          {t("web.note.cover.fromLibrary")}
        </Button>
        <Button
          size="compact"
          tone="primary"
          icon="generate"
          testID="doc-cover-from-ai"
          disabled={busy()}
          onPress={() => {
            pickerOpen.set(false);
            libraryPickerOpen.set(false);
            props.onOpenAiImage();
          }}
        >
          {t("web.note.cover.fromAi")}
        </Button>
      </View>
      <If when={libraryPickerOpen()}>
        <View testID="doc-cover-library-list" class="max-h-40 gap-1 overflow-hidden rounded-md border border-line bg-side p-1.5">
          <If when={libraryImages().length > 0} else={<Text class="px-1 py-2 text-2xs text-faint">{t("web.library.empty")}</Text>}>
            <Each of={libraryImages().slice(0, 8)} key={(item) => item.attachment.id}>
              {(item) => (
                <View
                  role="button"
                  testID={`doc-cover-library-item-${item().attachment.id}`}
                  onPress={() => handlePickLibraryItem(item())}
                  class="flex-row items-center gap-2 rounded-sm px-2 py-1 hover:bg-hover"
                >
                  <Icon name="image" size={12} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{item().attachment.name}</Text>
                </View>
              )}
            </Each>
          </If>
        </View>
      </If>
    </View>
  );

  return (
    <View class="pl-9">
      <If
        when={coverSrc()}
        else={
          <View class="mb-1 flex-row items-center">
            <Popover
              open={pickerOpen()}
              onOpenChange={(e) => {
                pickerOpen.set(e.open);
                if (!e.open) libraryPickerOpen.set(false);
              }}
              placement="bottom"
              align="start"
              offset={6}
              popupClass="rounded-lg border border-line bg-elevated p-3 shadow-float"
              trigger={
                <Pressable
                  role="button"
                  testID="doc-cover-add"
                  accessibilityLabel={t("web.note.cover.add")}
                  onPress={() => pickerOpen.set(!untracked(pickerOpen))}
                  class="flex-row items-center gap-1.5 rounded-md px-2 py-1 hover:bg-hover"
                >
                  <Icon name="image" size={13} tone="faint" />
                  <Text class="text-xs font-medium text-muted">{t("web.note.cover.add")}</Text>
                </Pressable>
              }
            >
              {renderPickerContent()}
            </Popover>
          </View>
        }
      >
        {(src) => {
          // Registered for VDP: a scenario waits for the cover itself, not only for its image.
          useVdpNode({ testId: "doc-cover-strip", role: "img", getRef: () => stripRef });
          return (
            <View
              ref={(el) => {
                stripRef = el;
              }}
              {...dragPan.panHandlers}
              testID="doc-cover-strip"
              class="group relative mb-2 h-40 overflow-hidden rounded-xl border border-line bg-side"
            >
              <VvResolvedMedia
                testID={`doc-cover-img-${props.note.id}`}
                parentId="doc-cover-strip"
                src={() => src()}
                accessibilityLabel={props.note.title}
                class="h-40 w-full"
                style={{ objectFit: "cover", objectPosition: `50% ${Math.round(activeFocalY() * 100)}%` }}
              />
              <View class="absolute top-2 right-2 z-10 flex-row items-center gap-1.5 rounded-lg border border-line bg-elevated/90 p-1 shadow-float opacity-0 group-hover:opacity-100 focus-within:opacity-100">
                <If
                  when={repositioning()}
                  else={
                    <>
                      <Popover
                        open={pickerOpen()}
                        onOpenChange={(e) => {
                          pickerOpen.set(e.open);
                          if (!e.open) libraryPickerOpen.set(false);
                        }}
                        placement="bottom"
                        align="end"
                        offset={6}
                        popupClass="rounded-lg border border-line bg-elevated p-3 shadow-float"
                        trigger={
                          <View role="button" testID="doc-cover-change" class="flex-row items-center gap-1 rounded-md px-2 py-1 hover:bg-hover">
                            <Icon name="image" size={12} tone="muted" />
                            <Text class="text-xs font-medium text-ink">{t("web.note.cover.change")}</Text>
                          </View>
                        }
                      >
                        {renderPickerContent()}
                      </Popover>
                      <View
                        role="button"
                        testID="doc-cover-reposition"
                        onPress={handleStartReposition}
                        class="flex-row items-center gap-1 rounded-md px-2 py-1 hover:bg-hover"
                      >
                        <Icon name="moveUp" size={12} tone="muted" />
                        <Text class="text-xs font-medium text-ink">{t("web.note.cover.reposition")}</Text>
                      </View>
                      <View
                        role="button"
                        testID="doc-cover-remove"
                        onPress={handleRemove}
                        class="flex-row items-center gap-1 rounded-md px-2 py-1 hover:bg-bad-soft"
                      >
                        <Icon name="delete" size={12} tone="berry" />
                        <Text class="text-xs font-medium text-berry">{t("web.note.cover.remove")}</Text>
                      </View>
                    </>
                  }
                >
                  <View class="flex-row items-center gap-2 px-1">
                    <View class="w-28">
                      <Slider
                        value={draftFocalY()}
                        min={0}
                        max={1}
                        step={0.05}
                        label={t("web.note.cover.reposition")}
                        testid="doc-cover-focal-slider"
                        onChange={(v) => draftFocalY.set(clampFocal(v))}
                      />
                    </View>
                    <Button size="compact" tone="primary" testID="doc-cover-reposition-done" onPress={handleDoneReposition}>
                      {t("web.note.cover.repositionDone")}
                    </Button>
                  </View>
                </If>
              </View>
            </View>
          );
        }}
      </If>
    </View>
  );
}
