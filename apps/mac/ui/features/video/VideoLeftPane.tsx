import { computed, Scroll, Text, View } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { HostVideoProjectFile } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { formatBytes, groupProjectFiles } from "./model";

export interface VideoLeftPaneProps {
  readonly files: readonly HostVideoProjectFile[];
  readonly activeFile: string | null;
  readonly query: string;
  readonly onQueryChange: (q: string) => void;
  readonly onSelectFile: (file: HostVideoProjectFile) => void;
  readonly onNewScene: () => void;
}

function iconForKind(kind: HostVideoProjectFile["kind"]): IconName {
  switch (kind) {
    case "Manifest":
      return "settings";
    case "Script":
      return "terminal";
    case "Spec":
      return "play";
    case "Audio":
      return "audio";
    case "Asset":
      return "media";
    case "Other":
      return "file";
  }
}

function FileSection(props: {
  readonly title: string;
  readonly items: readonly HostVideoProjectFile[];
  readonly activeFile: string | null;
  readonly onSelectFile: (file: HostVideoProjectFile) => void;
}) {
  return (
    <If when={props.items.length > 0}>
      <View class="gap-0.5 pb-2">
        <View class="flex-row items-center justify-between px-2.5 py-1">
          <Text class="text-2xs font-semibold text-faint">{props.title}</Text>
          <Text class="text-2xs text-faint tabular-nums">{String(props.items.length)}</Text>
        </View>
        <Each of={props.items} key={(f) => f.path}>
          {(file) => {
            const active = () => props.activeFile === file().path;
            return (
              <View
                role="button"
                testID={`video-file-${file().path}`}
                onPress={() => props.onSelectFile(file())}
                class={`mx-1.5 cursor-pointer flex-row items-center gap-2 rounded-md px-2 py-1.5 ${active() ? "bg-selected" : "hover:bg-hover"}`}
              >
                <View class="shrink-0">
                  <Icon name={iconForKind(file().kind)} size={13} tone={active() ? "accent" : "muted"} />
                </View>
                <Text class={`min-w-0 flex-1 truncate font-mono text-xs ${active() ? "font-semibold text-ink" : "text-ink"}`}>{file().path}</Text>
                <Text class="shrink-0 text-2xs text-faint tabular-nums">{formatBytes(file().bytes)}</Text>
              </View>
            );
          }}
        </Each>
      </View>
    </If>
  );
}

export function VideoLeftPane(props: VideoLeftPaneProps) {
  const grouped = computed(() => groupProjectFiles(props.files, props.query));
  const totalVisible = computed(() => {
    const g = grouped();
    return g.manifest.length + g.scenes.length + g.audio.length + g.assets.length;
  });

  return (
    <View testID="video-left-pane" class="h-full w-64 shrink-0 flex-col border-r border-line bg-side">
      <View class="flex-row items-center gap-1.5 border-b border-line p-2">
        <View class="min-w-0 flex-1">
          <Input
            testID="video-file-filter"
            value={props.query}
            placeholder={t("web.video.left.filterPlaceholder")}
            onChange={(e) => props.onQueryChange(e.value)}
            class="h-7 w-full rounded-md border border-line bg-page px-2 text-xs text-ink"
          />
        </View>
        <Button size="compact" tone="quiet" icon="add" testID="video-new-scene-btn" onPress={props.onNewScene}>
          {t("web.video.left.newScene")}
        </Button>
      </View>

      <Scroll class="min-h-0 flex-1 py-1.5">
        <If
          when={totalVisible() > 0}
          else={
            <View class="items-center justify-center px-4 py-8">
              <Text class="text-center text-xs text-muted">{props.query.trim() ? t("web.video.left.noMatches") : t("web.video.left.emptyFiles")}</Text>
            </View>
          }
        >
          <FileSection title={t("web.video.left.scenes")} items={grouped().scenes} activeFile={props.activeFile} onSelectFile={props.onSelectFile} />
          <FileSection title={t("web.video.left.manifest")} items={grouped().manifest} activeFile={props.activeFile} onSelectFile={props.onSelectFile} />
          <FileSection title={t("web.video.left.audio")} items={grouped().audio} activeFile={props.activeFile} onSelectFile={props.onSelectFile} />
          <FileSection title={t("web.video.left.assets")} items={grouped().assets} activeFile={props.activeFile} onSelectFile={props.onSelectFile} />
        </If>
      </Scroll>
    </View>
  );
}
