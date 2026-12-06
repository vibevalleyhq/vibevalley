import { Scroll, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { HostVideoProject } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Popover } from "../../design/Popover";
import type { DollyZoomMode } from "./dollyClient";
import { HitchMonitorBadge } from "./HitchMonitorBadge";
import type { RecentVideoProject } from "./model";

const ZOOM_MODES: readonly DollyZoomMode[] = ["fit", "fill", "50%", "100%", "200%"];

export interface VideoTopBarProps {
  readonly active: boolean;
  readonly project: HostVideoProject | null;
  readonly recent: readonly RecentVideoProject[];
  readonly activeFile: string | null;
  readonly dirty: boolean;
  readonly saving: boolean;
  readonly exporting: boolean;
  readonly editorOpen: boolean;
  readonly zoomMode: DollyZoomMode;
  readonly showBoxes: boolean;
  readonly showSafe: boolean;
  readonly onBackToGallery: () => void;
  readonly onOpenFolder: () => void;
  readonly onNewProject: () => void;
  readonly onInitManifest: () => void;
  readonly onSelectRecent: (root: string) => void;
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
  const pickerOpen = signal(false);
  const zoomOpen = signal(false);

  return (
    <View testID="video-topbar" class="h-11 shrink-0 flex-row items-center justify-between border-b border-line bg-elevated">
      <View class="min-w-0 flex-1 flex-row items-center">
        <View class="h-11 w-64 shrink-0">
          <Popover
            layer="video-project-picker"
            triggerTestId="video-project-trigger"
            open={pickerOpen()}
            onOpenChange={({ open }) => pickerOpen.set(open)}
            placement="bottom"
            align="start"
            trigger={
              <View class="h-full w-full min-w-0 cursor-pointer flex-row items-center gap-2 overflow-hidden border-r border-line px-3 hover:bg-hover">
                <View class="shrink-0">
                  <Icon name="video" size={15} tone="accent" />
                </View>
                <View class="min-w-0 flex-1 overflow-hidden">
                  <Text class="truncate text-2xs leading-tight text-faint">{t("web.video.title")}</Text>
                  <Text class="truncate text-xs leading-tight font-semibold text-ink">{props.project?.name ?? t("web.video.gallery.title")}</Text>
                </View>
                <View class="shrink-0">
                  <Icon name="choose" size={12} tone="faint" />
                </View>
              </View>
            }
          >
            <View testID="video-project-popover" class="w-80 gap-2 p-2">
              <View class="flex-row flex-wrap items-center gap-1.5">
                <If when={props.project !== null}>
                  <Button
                    size="compact"
                    tone="quiet"
                    icon="catalog"
                    testID="video-popover-gallery"
                    onPress={() => {
                      pickerOpen.set(false);
                      props.onBackToGallery();
                    }}
                  >
                    {t("web.video.topBar.gallery")}
                  </Button>
                </If>
                <Button
                  size="compact"
                  tone="plain"
                  icon="add"
                  testID="video-popover-new"
                  onPress={() => {
                    pickerOpen.set(false);
                    props.onNewProject();
                  }}
                >
                  {t("web.video.topBar.newProject")}
                </Button>
                <Button
                  size="compact"
                  tone="quiet"
                  icon="folder"
                  testID="video-popover-open"
                  onPress={() => {
                    pickerOpen.set(false);
                    props.onOpenFolder();
                  }}
                >
                  {t("web.video.topBar.openFolder")}
                </Button>
              </View>
              <If when={props.recent.length > 0}>
                <View class="gap-1 border-t border-line pt-2">
                  <Text class="px-1.5 text-2xs font-medium text-faint">{t("web.video.empty.recent")}</Text>
                  <Scroll class="max-h-48">
                    <View class="gap-0.5">
                      <Each of={props.recent} key={(item) => item.root}>
                        {(item) => (
                          <View
                            role="button"
                            testID={`video-recent-${item().name}`}
                            onPress={() => {
                              pickerOpen.set(false);
                              props.onSelectRecent(item().root);
                            }}
                            class={`cursor-pointer rounded px-2 py-1.5 hover:bg-hover ${props.project?.root === item().root ? "bg-selected" : ""}`}
                          >
                            <Text class="truncate text-xs font-medium text-ink">{item().name}</Text>
                            <Text class="truncate font-mono text-2xs text-faint">{item().root}</Text>
                          </View>
                        )}
                      </Each>
                    </View>
                  </Scroll>
                </View>
              </If>
            </View>
          </Popover>
        </View>

        <If when={props.project}>
          {(proj) => (
            <View class="min-w-0 flex-1 flex-row items-center gap-2 overflow-hidden px-3">
              <Button size="compact" tone="quiet" icon="back" testID="video-gallery-btn" onPress={props.onBackToGallery}>
                {t("web.video.topBar.gallery")}
              </Button>
              <Text testID="video-active-file" class="min-w-0 truncate font-mono text-xs font-medium text-ink">
                {props.activeFile ?? proj().name}
              </Text>
              <View class="shrink-0 rounded bg-side px-1.5 py-0.5">
                <Text class="font-mono text-2xs text-muted tabular-nums">{`${proj().width}×${proj().height} · ${Math.round(proj().fps)}fps`}</Text>
              </View>
              <If when={proj().engineKind === "dollyTsx"}>
                <View testID="video-metal-badge" class="shrink-0 rounded bg-ok-soft px-1.5 py-0.5">
                  <Text class="font-mono text-2xs font-medium text-accent">Metal</Text>
                </View>
              </If>
              <If when={props.dirty}>
                <View testID="video-dirty-badge" class="shrink-0 rounded bg-warn-soft px-1.5 py-0.5">
                  <Text class="text-2xs font-medium text-wheat">{t("web.video.topBar.unsaved")}</Text>
                </View>
              </If>
              <If when={!proj().hasManifest}>
                <Button size="compact" tone="quiet" testID="video-init-manifest" onPress={props.onInitManifest}>
                  {t("web.video.topBar.initManifest")}
                </Button>
              </If>
            </View>
          )}
        </If>
      </View>

      <View class="shrink-0 flex-row items-center gap-1.5 pr-3">
        <If when={props.project?.engineKind === "dollyTsx"}>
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
                class="h-7 cursor-pointer flex-row items-center gap-1 rounded-md border border-line bg-side px-2 hover:bg-hover"
              >
                <Text class="font-mono text-2xs font-medium text-ink uppercase">{props.zoomMode}</Text>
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

          <Button size="compact" tone={props.showBoxes ? "plain" : "quiet"} testID="video-toggle-boxes-btn" onPress={props.onToggleBoxes}>
            {t("web.video.studio.boxes")}
          </Button>
          <Button size="compact" tone={props.showSafe ? "plain" : "quiet"} testID="video-toggle-safe-btn" onPress={props.onToggleSafe}>
            {t("web.video.studio.safe")}
          </Button>
          <IconButton testid="video-copy-frame-btn" icon="copy" label={t("web.video.studio.copyFrame")} size={14} onClick={props.onCopyFramePng} />
          <IconButton testid="video-save-frame-btn" icon="image" label={t("web.video.studio.saveFrame")} size={14} onClick={props.onSaveFramePng} />
        </If>

        <If when={props.project !== null}>
          <IconButton testid="video-refresh-btn" icon="refresh" label={t("web.video.topBar.refresh")} size={14} onClick={props.onRefresh} />
          <IconButton testid="video-reveal-btn" icon="folder" label={t("web.video.topBar.reveal")} size={14} onClick={props.onReveal} />
          <If when={props.project?.engineKind !== "dollyTsx"}>
            <IconButton testid="video-export-svg-btn" icon="media" label={t("web.video.topBar.exportSvg")} size={14} onClick={props.onExportSvg} />
            <Button
              size="compact"
              tone={props.dirty ? "plain" : "quiet"}
              testID="video-save-btn"
              disabled={!props.dirty || props.saving}
              onPress={props.onSave}
            >
              {props.dirty ? t("web.video.topBar.save") : t("web.video.topBar.saved")}
            </Button>
          </If>
          <Button size="compact" tone="plain" icon="download" testID="video-export-mp4-btn" disabled={props.exporting} onPress={props.onExportMp4}>
            {props.exporting ? t("web.video.topBar.exporting") : t("web.video.topBar.exportMp4")}
          </Button>
          <Button
            size="compact"
            tone={props.editorOpen ? "plain" : "quiet"}
            icon="sidebarRight"
            testID="video-toggle-editor-btn"
            onPress={props.onToggleEditor}
          >
            {props.project?.engineKind === "dollyTsx" ? t("web.video.studio.inspectorBtn") : t("web.video.topBar.toggleEditor")}
          </Button>
        </If>

        <HitchMonitorBadge active={props.active} />
      </View>
    </View>
  );
}
