import { Scroll, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { HostVideoProject } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Popover } from "../../design/Popover";
import type { RecentVideoProject } from "./model";

export interface VideoTopBarProps {
  readonly project: HostVideoProject | null;
  readonly recent: readonly RecentVideoProject[];
  readonly activeFile: string | null;
  readonly dirty: boolean;
  readonly saving: boolean;
  readonly exporting: boolean;
  readonly editorOpen: boolean;
  readonly onOpenFolder: () => void;
  readonly onNewProject: () => void;
  readonly onInitManifest: () => void;
  readonly onSelectRecent: (root: string) => void;
  readonly onRefresh: () => void;
  readonly onReveal: () => void;
  readonly onSave: () => void;
  readonly onExportMp4: () => void;
  readonly onExportSvg: () => void;
  readonly onToggleEditor: () => void;
}

export function VideoTopBar(props: VideoTopBarProps) {
  const pickerOpen = signal(false);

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
                  <Text class="truncate text-xs leading-tight font-semibold text-ink">{props.project?.name ?? t("web.video.topBar.newProject")}</Text>
                </View>
                <View class="shrink-0">
                  <Icon name="choose" size={12} tone="faint" />
                </View>
              </View>
            }
          >
            <View testID="video-project-popover" class="w-80 gap-2 p-2">
              <View class="flex-row items-center gap-1.5">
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
              <Text testID="video-active-file" class="min-w-0 truncate font-mono text-xs font-medium text-ink">
                {props.activeFile ?? proj().root}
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

      <If when={props.project}>
        <View class="shrink-0 flex-row items-center gap-1.5 pr-3">
          <IconButton testid="video-refresh-btn" icon="refresh" label={t("web.video.topBar.refresh")} size={14} onClick={props.onRefresh} />
          <IconButton testid="video-reveal-btn" icon="folder" label={t("web.video.topBar.reveal")} size={14} onClick={props.onReveal} />
          <If when={props.project?.engineKind !== "dollyTsx"}>
            <IconButton testid="video-export-svg-btn" icon="media" label={t("web.video.topBar.exportSvg")} size={14} onClick={props.onExportSvg} />
          </If>
          <Button size="compact" tone={props.dirty ? "plain" : "quiet"} testID="video-save-btn" disabled={!props.dirty || props.saving} onPress={props.onSave}>
            {props.dirty ? t("web.video.topBar.save") : t("web.video.topBar.saved")}
          </Button>
          <Button size="compact" tone="plain" icon="download" testID="video-export-mp4-btn" disabled={props.exporting} onPress={props.onExportMp4}>
            {props.exporting ? t("web.video.topBar.exporting") : t("web.video.topBar.exportMp4")}
          </Button>
          <Button size="compact" tone={props.editorOpen ? "plain" : "quiet"} icon="terminal" testID="video-toggle-editor-btn" onPress={props.onToggleEditor}>
            {t("web.video.topBar.toggleEditor")}
          </Button>
        </View>
      </If>
    </View>
  );
}
