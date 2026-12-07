import { computed, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { HostVideoProject } from "@vibevalley/protocol";

import { SearchField } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { type MoreItem, MoreMenu } from "../../design/MoreMenu";
import { Popover } from "../../design/Popover";
import { CountPill, Dot } from "../../design/Tag";
import type { DollyZoomMode } from "./dollyClient";

const ZOOM_MODES: readonly DollyZoomMode[] = ["fit", "fill", "50%", "100%", "200%"];

export interface VideoTopBarProps {
  readonly project: HostVideoProject | null;
  readonly catalogCount: number;
  readonly galleryQuery: string;
  readonly loading: boolean;
  readonly activeFile: string | null;
  readonly dirty: boolean;
  readonly saving: boolean;
  readonly exporting: boolean;
  readonly editorOpen: boolean;
  readonly zoomMode: DollyZoomMode;
  readonly showBoxes: boolean;
  readonly showSafe: boolean;
  readonly onGalleryQueryChange: (q: string) => void;
  readonly onBackToGallery: () => void;
  readonly onOpenFolder: () => void;
  readonly onNewProject: () => void;
  readonly onInitManifest: () => void;
  readonly onRefresh: () => void;
  readonly onReveal: () => void;
  readonly onSave: () => void;
  readonly onExportMp4: () => void;
  readonly onExportSvg: () => void;
  readonly onSaveFramePng: () => void;
  readonly onCopyFramePng: () => void;
  readonly onZoomModeChange: (mode: DollyZoomMode) => void;
  readonly onToggleBoxes: () => void;
  readonly onToggleSafe: () => void;
  readonly onToggleEditor: () => void;
}

export function VideoTopBar(props: VideoTopBarProps) {
  const zoomOpen = signal(false);

  const moreItems = computed<readonly MoreItem[]>(() => {
    const proj = props.project;
    if (!proj) return [];
    if (proj.engineKind === "dollyTsx") {
      return [
        { key: "copy-frame", label: t("web.video.studio.copyFrame"), icon: "copy", onSelect: props.onCopyFramePng },
        { key: "save-frame", label: t("web.video.studio.saveFrame"), icon: "image", onSelect: props.onSaveFramePng },
        { key: "refresh", label: t("web.video.topBar.refresh"), icon: "refresh", onSelect: props.onRefresh },
        { key: "reveal", label: t("web.video.topBar.reveal"), icon: "folder", onSelect: props.onReveal },
      ];
    }
    return [
      { key: "export-svg", label: t("web.video.topBar.exportSvg"), icon: "media", onSelect: props.onExportSvg },
      { key: "refresh", label: t("web.video.topBar.refresh"), icon: "refresh", onSelect: props.onRefresh },
      { key: "reveal", label: t("web.video.topBar.reveal"), icon: "folder", onSelect: props.onReveal },
    ];
  });

  return (
    <View
      testID="video-topbar"
      desktop={{ windowDrag: true }}
      class="h-11 shrink-0 flex-row items-center justify-between gap-2 border-b border-line bg-page px-3"
    >
      <If
        when={props.project}
        else={
          <>
            <View class="min-w-0 flex-1 flex-row items-center gap-2 overflow-hidden">
              <Icon name="video" size={15} tone="accent" />
              <Text role="header" class="min-w-0 truncate text-sm font-semibold text-ink">
                {t("web.video.gallery.title")}
              </Text>
              <If when={props.catalogCount > 0}>
                <CountPill count={props.catalogCount} />
              </If>
            </View>
            <View class="shrink-0 flex-row items-center gap-1">
              <SearchField
                quiet
                testid="video-gallery-search"
                value={props.galleryQuery}
                placeholder={t("web.video.gallery.searchPlaceholder")}
                label={t("web.video.gallery.searchPlaceholder")}
                onInput={props.onGalleryQueryChange}
                class="w-48"
              />
              <IconButton
                testid="video-gallery-refresh-btn"
                icon="refresh"
                label={t("web.video.topBar.refresh")}
                size={14}
                disabled={props.loading}
                onClick={props.onRefresh}
              />
              <IconButton
                testid="video-empty-open-btn"
                icon="folder"
                label={t("web.video.empty.openFolder")}
                size={14}
                disabled={props.loading}
                onClick={props.onOpenFolder}
              />
              <IconButton
                testid="video-empty-new-btn"
                icon="add"
                label={t("web.video.empty.newProject")}
                size={14}
                disabled={props.loading}
                onClick={props.onNewProject}
              />
            </View>
          </>
        }
      >
        {(proj) => (
          <>
            <View class="min-w-0 flex-1 flex-row items-center gap-2 overflow-hidden">
              <IconButton testid="video-gallery-btn" icon="back" label={t("web.video.topBar.backToGallery")} size={14} onClick={props.onBackToGallery} />
              <Text role="header" testID="video-project-name" class="min-w-0 truncate text-sm font-semibold text-ink">
                {proj().name}
              </Text>
              <If when={proj().engineKind !== "dollyTsx" && Boolean(props.activeFile)}>
                <Text testID="video-active-file" class="min-w-0 truncate font-mono text-xs text-muted">
                  {props.activeFile ?? ""}
                </Text>
              </If>
              <Text class="shrink-0 text-2xs text-faint tabular-nums">{`${proj().width}×${proj().height} · ${Math.round(proj().fps)}fps`}</Text>
              <If when={props.dirty}>
                <View testID="video-dirty-badge" accessibilityLabel={t("web.video.topBar.unsaved")}>
                  <Dot tone="wheat" size={6} ring={false} />
                </View>
              </If>
              <If when={!proj().hasManifest}>
                <IconButton testid="video-init-manifest" icon="settings" label={t("web.video.topBar.initManifest")} size={14} onClick={props.onInitManifest} />
              </If>
            </View>

            <View class="shrink-0 flex-row items-center gap-1">
              <If when={proj().engineKind === "dollyTsx"}>
                <Popover
                  layer="video-zoom-menu"
                  triggerTestId="video-zoom-trigger"
                  open={zoomOpen()}
                  onOpenChange={({ open }) => zoomOpen.set(open)}
                  placement="bottom"
                  align="end"
                  trigger={
                    <View
                      testID="video-zoom-trigger"
                      role="button"
                      class="h-7 cursor-pointer flex-row items-center gap-1 rounded-md px-2 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                    >
                      <Icon name="wbFit" size={13} tone="muted" />
                      <Text class="font-mono text-2xs font-medium text-muted uppercase tabular-nums">{props.zoomMode}</Text>
                      <Icon name="choose" size={10} tone="faint" />
                    </View>
                  }
                >
                  <View class="w-28 gap-0.5 p-1">
                    <Each of={ZOOM_MODES} key={(mode) => mode}>
                      {(mode) => (
                        <View
                          role="button"
                          testID={`video-zoom-${mode()}`}
                          onPress={() => {
                            zoomOpen.set(false);
                            props.onZoomModeChange(mode());
                          }}
                          class={`cursor-pointer rounded px-2 py-1 hover:bg-hover ${props.zoomMode === mode() ? "bg-selected" : ""}`}
                        >
                          <Text class="font-mono text-xs text-ink uppercase">{mode()}</Text>
                        </View>
                      )}
                    </Each>
                  </View>
                </Popover>

                <IconButton
                  testid="video-toggle-boxes-btn"
                  icon="wbRect"
                  pressed={props.showBoxes}
                  label={t("web.video.studio.boxes")}
                  size={14}
                  onClick={props.onToggleBoxes}
                />
                <IconButton
                  testid="video-toggle-safe-btn"
                  icon="wbFrame"
                  pressed={props.showSafe}
                  label={t("web.video.studio.safe")}
                  size={14}
                  onClick={props.onToggleSafe}
                />
                <View class="mx-0.5 h-3.5 w-px bg-line" />
              </If>

              <If when={proj().engineKind !== "dollyTsx"}>
                <IconButton
                  testid="video-save-btn"
                  icon="check"
                  label={props.dirty ? t("web.video.topBar.save") : t("web.video.topBar.saved")}
                  size={14}
                  disabled={!props.dirty || props.saving}
                  onClick={props.onSave}
                />
              </If>

              <MoreMenu testid="video-more-menu" label={t("web.video.topBar.more")} items={moreItems()} />

              <IconButton
                testid="video-export-mp4-btn"
                icon="download"
                label={props.exporting ? t("web.video.topBar.exporting") : t("web.video.topBar.exportMp4")}
                size={14}
                disabled={props.exporting}
                onClick={props.onExportMp4}
              />

              <IconButton
                testid="video-toggle-editor-btn"
                icon="sidebarRight"
                pressed={props.editorOpen}
                label={proj().engineKind === "dollyTsx" ? t("web.video.studio.inspectorBtn") : t("web.video.topBar.toggleEditor")}
                size={14}
                onClick={props.onToggleEditor}
              />
            </View>
          </>
        )}
      </If>
    </View>
  );
}
