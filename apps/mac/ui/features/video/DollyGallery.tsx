import { computed, Scroll, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Button } from "../../design/Button";
import { TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { type DollyCatalogProject, NativeDollyScrubCard } from "./dollyClient";
import type { RecentVideoProject } from "./model";

const GALLERY_PAGE_SIZE = 12;

export interface DollyGalleryProps {
  readonly projects: readonly DollyCatalogProject[];
  readonly recent: readonly RecentVideoProject[];
  readonly activeRoot: string | null;
  readonly dark: boolean;
  readonly loading: boolean;
  readonly onOpenCatalogProject: (project: DollyCatalogProject, atSecs?: number) => void;
  readonly onOpenRecentRoot: (root: string) => void;
  readonly onNewProject: () => void;
  readonly onOpenFolder: () => void;
  readonly onRefreshCatalog: () => void;
}

function formatDuration(secs: number | null | undefined): string {
  if (secs === null || secs === undefined || !Number.isFinite(secs) || secs <= 0) return "--:--";
  const total = Math.round(secs);
  const mins = Math.floor(total / 60);
  const rem = total % 60;
  return `${mins}:${String(rem).padStart(2, "0")}`;
}

export function DollyGallery(props: DollyGalleryProps) {
  const query = signal("");
  const visibleLimit = signal(GALLERY_PAGE_SIZE);

  const filtered = computed(() => {
    const q = query().trim().toLowerCase();
    if (!q) return props.projects;
    return props.projects.filter((p) => p.name.toLowerCase().includes(q) || p.project.toLowerCase().includes(q) || (p.blurb ?? "").toLowerCase().includes(q));
  });

  const visibleProjects = computed(() => filtered().slice(0, visibleLimit()));
  const remainingCount = computed(() => Math.max(0, filtered().length - visibleProjects().length));

  return (
    <View testID="video-gallery" class="min-h-0 flex-1 flex-col bg-page">
      <View class="shrink-0 flex-row items-center justify-between gap-3 border-b border-line bg-elevated px-6 py-4">
        <View class="min-w-0 flex-1 gap-0.5">
          <Text class="text-base font-semibold text-ink">{t("web.video.gallery.title")}</Text>
          <Text class="text-xs text-muted">{t("web.video.gallery.subtitle")}</Text>
        </View>
        <View class="flex-row items-center gap-2">
          <View class="w-56">
            <TextInput
              testID="video-gallery-search"
              value={query()}
              placeholder={t("web.video.gallery.searchPlaceholder")}
              onInput={(v) => {
                query.set(v);
                visibleLimit.set(GALLERY_PAGE_SIZE);
              }}
            />
          </View>
          <Button size="compact" tone="quiet" icon="refresh" testID="video-gallery-refresh-btn" disabled={props.loading} onPress={props.onRefreshCatalog}>
            {t("web.video.topBar.refresh")}
          </Button>
          <Button size="compact" tone="quiet" icon="folder" testID="video-empty-open-btn" disabled={props.loading} onPress={props.onOpenFolder}>
            {t("web.video.empty.openFolder")}
          </Button>
          <Button size="compact" tone="plain" icon="add" testID="video-empty-new-btn" disabled={props.loading} onPress={props.onNewProject}>
            {t("web.video.empty.newProject")}
          </Button>
        </View>
      </View>

      <If
        when={filtered().length > 0}
        else={
          <View testID="video-empty-state" class="min-h-0 flex-1 items-center justify-center p-8">
            <View class="w-full max-w-lg items-center gap-4 rounded-xl border border-line bg-elevated p-8">
              <View class="h-12 w-12 items-center justify-center rounded-xl bg-ok-soft">
                <Icon name="video" size={22} tone="accent" />
              </View>
              <View class="items-center gap-1.5">
                <Text class="text-center text-base font-semibold text-ink">{t("web.video.empty.title")}</Text>
                <Text class="text-center text-xs leading-relaxed text-muted">{t("web.video.empty.body")}</Text>
              </View>
              <View class="flex-row flex-wrap items-center justify-center gap-2 pt-1">
                <Button size="compact" tone="plain" icon="add" testID="video-empty-card-new-btn" disabled={props.loading} onPress={props.onNewProject}>
                  {t("web.video.empty.newProject")}
                </Button>
                <Button size="compact" tone="quiet" icon="folder" testID="video-empty-card-open-btn" disabled={props.loading} onPress={props.onOpenFolder}>
                  {t("web.video.empty.openFolder")}
                </Button>
              </View>
              <If when={props.recent.length > 0}>
                <View class="mt-2 w-full gap-1.5 border-t border-line pt-4">
                  <Text class="text-2xs font-medium text-faint">{t("web.video.empty.recent")}</Text>
                  <Each of={props.recent} key={(item) => item.root}>
                    {(item) => (
                      <View
                        role="button"
                        testID={`video-empty-recent-${item().name}`}
                        onPress={() => props.onOpenRecentRoot(item().root)}
                        class="cursor-pointer flex-row items-center gap-2 rounded-md border border-line bg-page px-3 py-2 hover:bg-hover"
                      >
                        <Icon name="folder" size={14} tone="muted" />
                        <View class="min-w-0 flex-1">
                          <Text class="truncate text-xs font-medium text-ink">{item().name}</Text>
                          <Text class="truncate font-mono text-2xs text-faint">{item().root}</Text>
                        </View>
                      </View>
                    )}
                  </Each>
                </View>
              </If>
            </View>
          </View>
        }
      >
        <Scroll class="min-h-0 flex-1">
          <View class="flex-col gap-4 p-6">
            <View class="flex-row flex-wrap gap-4">
              <Each of={visibleProjects()} key={(item) => item.root}>
                {(item) => {
                  const isCurrent = () => props.activeRoot === item().root;
                  const times = () => item().thumbsTimes ?? [];
                  const cols = () => item().thumbsColumns ?? 1;
                  const rows = () => item().thumbsRows ?? 1;
                  const hasScrubMedia = () => Boolean(item().posterPath || item().atlasPath);
                  return (
                    <View
                      testID={`video-gallery-card-${item().name}`}
                      class={`w-72 overflow-hidden rounded-xl border bg-elevated ${isCurrent() ? "border-accent" : "border-line"}`}
                    >
                      <If
                        when={hasScrubMedia()}
                        else={
                          <View
                            role="button"
                            onPress={() => props.onOpenCatalogProject(item())}
                            class="h-40 w-full cursor-pointer items-center justify-center bg-side hover:bg-hover"
                          >
                            <Icon name="video" size={24} tone="muted" />
                          </View>
                        }
                      >
                        <NativeDollyScrubCard
                          posterPath={item().posterPath ?? ""}
                          atlasPath={item().atlasPath ?? ""}
                          columns={cols()}
                          rows={rows()}
                          count={times().length}
                          times={times()}
                          duration={item().duration ?? 0}
                          current={isCurrent()}
                          dark={props.dark}
                          onPick={({ moved, time }) => props.onOpenCatalogProject(item(), moved ? time : undefined)}
                          class="h-40 w-full cursor-pointer bg-side"
                        />
                      </If>

                      <View
                        role="button"
                        testID={`video-empty-recent-${item().name}`}
                        onPress={() => props.onOpenCatalogProject(item())}
                        class="cursor-pointer gap-1.5 p-3 hover:bg-hover"
                      >
                        <View class="flex-row items-center justify-between gap-2">
                          <Text class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">{item().name}</Text>
                          <View class={`shrink-0 rounded px-1.5 py-0.5 ${item().engineKind === "dollyTsx" ? "bg-ok-soft" : "bg-side"}`}>
                            <Text class={`font-mono text-2xs font-medium ${item().engineKind === "dollyTsx" ? "text-accent" : "text-muted"}`}>
                              {item().engineKind === "dollyTsx" ? "Metal" : "DSL"}
                            </Text>
                          </View>
                        </View>
                        <If when={Boolean(item().blurb)}>
                          <Text class="line-clamp-2 text-xs leading-snug text-muted">{item().blurb ?? ""}</Text>
                        </If>
                        <View class="flex-row items-center justify-between pt-0.5">
                          <Text class="font-mono text-2xs text-faint tabular-nums">{`${item().width}×${item().height} · ${item().fps}fps`}</Text>
                          <Text class="font-mono text-2xs text-faint tabular-nums">{formatDuration(item().duration)}</Text>
                        </View>
                      </View>
                    </View>
                  );
                }}
              </Each>
            </View>
            <If when={remainingCount() > 0}>
              <View class="items-center pt-2">
                <Button size="compact" tone="quiet" testID="video-gallery-load-more-btn" onPress={() => visibleLimit.set(visibleLimit() + GALLERY_PAGE_SIZE)}>
                  {t("web.video.gallery.loadMore", { n: remainingCount() })}
                </Button>
              </View>
            </If>
          </View>
        </Scroll>
      </If>
    </View>
  );
}
