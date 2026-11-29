import { computed, effect, Image, signal, Text, untracked, View, WebView } from "nsh";

import { t } from "@vibevalley/i18n";
import type { DocBlock, EmbedKind, EmbedMeta } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { useDesignHost } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { api, reasonOf } from "../../../infra/api";
import { onCleanup } from "../../../infra/solid";
import { VdpAnchor } from "../../../infra/vdpProbe";

type EmbedBlockData = Extract<DocBlock, { type: "embed" }>;

const MAX_ACTIVE_PLAYERS = 2;
const activePlayerIds = signal<readonly string[]>([]);

function activateEmbedPlayer(blockId: string): void {
  activePlayerIds.update((prev) => {
    const next = [...prev.filter((id) => id !== blockId), blockId];
    return next.length > MAX_ACTIVE_PLAYERS ? next.slice(next.length - MAX_ACTIVE_PLAYERS) : next;
  });
}

function deactivateEmbedPlayer(blockId: string): void {
  activePlayerIds.update((prev) => (prev.includes(blockId) ? prev.filter((id) => id !== blockId) : prev));
}

function inferEmbedProvider(rawUrl: string): EmbedKind {
  const lower = rawUrl.trim().toLowerCase();
  if (lower.includes("youtube.com") || lower.includes("youtu.be")) return "youtube";
  if (lower.includes("bilibili.com") || lower.includes("b23.tv")) return "bilibili";
  if (lower.includes("://x.com/") || lower.includes(".x.com/") || lower.includes("twitter.com")) return "twitter";
  if (lower.includes("github.com")) return "github";
  if (lower.includes("figma.com")) return "figma";
  return "web";
}

function domainOf(rawUrl: string): string {
  const m = /^https?:\/\/([^/?#]+)/iu.exec(rawUrl.trim());
  return m?.[1] ?? rawUrl;
}

function providerLabel(provider: EmbedKind): string {
  switch (provider) {
    case "youtube":
      return "YouTube";
    case "bilibili":
      return "Bilibili";
    case "twitter":
      return "X";
    case "github":
      return "GitHub";
    case "figma":
      return "Figma";
    case "web":
      return "Web";
  }
}

function formatDuration(secs: number | undefined): string | undefined {
  if (secs === undefined || secs <= 0) return undefined;
  const mins = Math.floor(secs / 60);
  const rem = secs % 60;
  return `${mins}:${String(rem).padStart(2, "0")}`;
}

function buildOfflineEmbedUrl(provider: EmbedKind, rawUrl: string): string | undefined {
  if (provider === "youtube") {
    const shortMatch = /youtu\.be\/([A-Za-z0-9_-]+)/u.exec(rawUrl);
    const watchMatch = /[?&]v=([A-Za-z0-9_-]+)/u.exec(rawUrl);
    const vid = shortMatch?.[1] ?? watchMatch?.[1];
    return vid ? `https://www.youtube-nocookie.com/embed/${vid}` : undefined;
  }
  if (provider === "bilibili") {
    const bvMatch = /\b(BV[0-9A-Za-z]{8,16})\b/u.exec(rawUrl);
    return bvMatch?.[1] ? `https://player.bilibili.com/player.html?bvid=${bvMatch[1]}&page=1&t=0&high_quality=1&autoplay=0` : undefined;
  }
  return undefined;
}

export function RichEmbedBlockView(props: { readonly block: EmbedBlockData; readonly onUpdate: (next: EmbedBlockData) => void }) {
  const host = useDesignHost();
  const loading = signal(false);
  const errorText = signal<string | undefined>(undefined);
  const attemptedAutoUnfurlFor = signal<string | undefined>(undefined);

  onCleanup(() => deactivateEmbedPlayer(props.block.id));

  effect(() => {
    if (props.block.collapsed === true) {
      deactivateEmbedPlayer(props.block.id);
    }
  });

  const refreshMetadata = async () => {
    const raw = props.block.url.trim();
    if (!raw || untracked(loading)) return;
    loading.set(true);
    errorText.set(undefined);
    try {
      const fetched: EmbedMeta = await api.note.embed.unfurl({ url: raw });
      props.onUpdate({ ...props.block, meta: fetched });
    } catch (err) {
      errorText.set(reasonOf(err));
    } finally {
      loading.set(false);
    }
  };

  effect(() => {
    const raw = props.block.url.trim();
    if (!raw || props.block.meta !== undefined) return;
    if (untracked(attemptedAutoUnfurlFor) === raw) return;
    attemptedAutoUnfurlFor.set(raw);
    void refreshMetadata();
  });

  const provider = computed<EmbedKind>(() => props.block.meta?.provider ?? inferEmbedProvider(props.block.url));
  const canonicalUrl = computed(() => props.block.meta?.canonicalUrl ?? props.block.url);
  const embedUrl = computed(() => props.block.meta?.embedUrl ?? buildOfflineEmbedUrl(provider(), props.block.url));
  const isVideoProvider = computed(() => provider() === "youtube" || provider() === "bilibili");
  const isPlayerLoaded = computed(
    () => isVideoProvider() && props.block.collapsed !== true && embedUrl() !== undefined && activePlayerIds().includes(props.block.id),
  );
  const durationBadge = computed(() => formatDuration(props.block.meta?.durationSecs));

  const openExternalLink = () => {
    const target = canonicalUrl().trim();
    if (target) void host.openExternal(target);
  };

  return (
    <View testID={`doc-embed-${props.block.id}`} class="group relative min-w-0 gap-2 overflow-hidden rounded-lg border border-line bg-side p-3">
      <VdpAnchor testId={`doc-embed-${props.block.id}`} role="region" />

      <If when={loading()}>
        <View class="flex-row items-center gap-1.5">
          <Text class="text-2xs text-muted">{t("web.note.embed.loadingMeta")}</Text>
        </View>
      </If>

      <If when={provider() === "twitter"}>
        <View testID={`doc-embed-twitter-${props.block.id}`} class="min-w-0 gap-2 rounded-md border border-line bg-page p-3">
          <View class="flex-row items-center justify-between gap-2">
            <View class="min-w-0 flex-1 flex-row items-center gap-2">
              <If
                when={props.block.meta?.avatarUrl}
                else={
                  <View class="h-7 w-7 shrink-0 items-center justify-center rounded-full bg-selected">
                    <Text class="text-xs font-semibold text-ink">X</Text>
                  </View>
                }
              >
                {(avatar) => (
                  <Image src={avatar()} accessibilityLabel={props.block.meta?.authorName ?? "X"} class="h-7 w-7 shrink-0 rounded-full object-cover" />
                )}
              </If>
              <View class="min-w-0 flex-1">
                <Text class="truncate text-xs font-semibold text-ink">{props.block.meta?.authorName ?? props.block.meta?.authorHandle ?? "X"}</Text>
                <If when={props.block.meta?.authorHandle}>{(handle) => <Text class="truncate font-mono text-2xs text-muted">{handle()}</Text>}</If>
              </View>
            </View>
            <View class="shrink-0 flex-row items-center gap-1">
              <View class="rounded-sm bg-side px-1.5 py-0.5">
                <Text class="font-mono text-2xs font-medium text-muted">X</Text>
              </View>
              <IconButton
                icon="refresh"
                size={12}
                label={t("web.note.embed.refreshMeta")}
                onClick={() => void refreshMetadata()}
                testid={`doc-embed-refresh-${props.block.id}`}
              />
              <VdpAnchor testId={`doc-embed-open-${props.block.id}`} role="button" />
              <IconButton
                icon="open"
                size={12}
                label={t("web.note.embed.openExternal")}
                onClick={openExternalLink}
                testid={`doc-embed-open-${props.block.id}`}
              />
            </View>
          </View>
          <Text class="text-sm leading-5 text-ink">{props.block.meta?.description ?? props.block.meta?.title ?? canonicalUrl()}</Text>
          <If when={props.block.meta?.publishedAt || props.block.meta?.statsLabel}>
            <View class="flex-row flex-wrap items-center gap-2 pt-0.5">
              <If when={props.block.meta?.statsLabel}>
                {(stats) => (
                  <View class="rounded-sm bg-side px-1.5 py-0.5">
                    <Text class="font-mono text-2xs text-muted">{stats()}</Text>
                  </View>
                )}
              </If>
              <If when={props.block.meta?.publishedAt}>{(ts) => <Text class="font-mono text-2xs text-faint">{ts()}</Text>}</If>
            </View>
          </If>
        </View>
      </If>

      <If when={isVideoProvider()}>
        <View testID={`doc-embed-video-${props.block.id}`} class="min-w-0 gap-2">
          <If
            when={isPlayerLoaded()}
            else={
              <View testID={`doc-embed-facade-${props.block.id}`} class="min-w-0 overflow-hidden rounded-md border border-line bg-page">
                <If
                  when={props.block.meta?.thumbnailUrl}
                  else={
                    <View class="h-36 items-center justify-center gap-1.5 bg-side px-4">
                      <Icon name="play" size={24} tone="accent" />
                      <Text class="text-xs font-medium text-muted">{providerLabel(provider())}</Text>
                    </View>
                  }
                >
                  {(thumb) => (
                    <Image src={thumb()} accessibilityLabel={props.block.meta?.title ?? providerLabel(provider())} class="h-44 w-full object-cover" />
                  )}
                </If>
                <View class="gap-2 p-2.5">
                  <View class="flex-row items-start justify-between gap-2">
                    <View class="min-w-0 flex-1 gap-0.5">
                      <View class="flex-row flex-wrap items-center gap-1.5">
                        <View class="rounded-sm bg-ok-soft px-1.5 py-0.5">
                          <Text class="font-mono text-2xs font-medium text-ok-ink">{providerLabel(provider())}</Text>
                        </View>
                        <If when={props.block.meta?.bvid}>
                          {(bvid) => (
                            <View class="rounded-sm bg-side px-1.5 py-0.5">
                              <Text class="font-mono text-2xs text-muted">{bvid()}</Text>
                            </View>
                          )}
                        </If>
                        <If when={durationBadge()}>
                          {(dur) => (
                            <View class="rounded-sm bg-side px-1.5 py-0.5">
                              <Text class="font-mono text-2xs text-muted">{dur()}</Text>
                            </View>
                          )}
                        </If>
                      </View>
                      <Text class="truncate text-sm font-semibold text-ink">{props.block.meta?.title ?? canonicalUrl()}</Text>
                      <If when={props.block.meta?.authorName}>{(author) => <Text class="truncate text-2xs text-muted">{author()}</Text>}</If>
                    </View>
                  </View>
                  <View class="flex-row flex-wrap items-center justify-between gap-2 border-t border-line pt-2">
                    <Text class="text-2xs text-faint">{t("web.note.embed.facadeNotice")}</Text>
                    <View class="flex-row items-center gap-1.5">
                      <IconButton
                        icon="refresh"
                        size={12}
                        label={t("web.note.embed.refreshMeta")}
                        onClick={() => void refreshMetadata()}
                        testid={`doc-embed-refresh-${props.block.id}`}
                      />
                      <VdpAnchor testId={`doc-embed-open-${props.block.id}`} role="button" />
                      <Button size="compact" tone="quiet" testID={`doc-embed-open-${props.block.id}`} onPress={openExternalLink}>
                        {t("web.note.embed.openExternal")}
                      </Button>
                      <If when={embedUrl() !== undefined}>
                        <VdpAnchor testId={`doc-embed-load-${props.block.id}`} role="button" />
                        <Button
                          size="compact"
                          tone="primary"
                          icon="play"
                          testID={`doc-embed-load-${props.block.id}`}
                          onPress={() => activateEmbedPlayer(props.block.id)}
                        >
                          {t("web.note.embed.loadPlayer")}
                        </Button>
                      </If>
                    </View>
                  </View>
                </View>
              </View>
            }
          >
            <View testID={`doc-embed-player-${props.block.id}`} class="min-w-0 overflow-hidden rounded-md border border-line bg-page">
              <View class="flex-row items-center justify-between gap-2 border-b border-line px-2.5 py-1.5">
                <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">{props.block.meta?.title ?? providerLabel(provider())}</Text>
                <View class="shrink-0 flex-row items-center gap-1.5">
                  <VdpAnchor testId={`doc-embed-open-${props.block.id}`} role="button" />
                  <Button size="compact" tone="quiet" testID={`doc-embed-open-${props.block.id}`} onPress={openExternalLink}>
                    {t("web.note.embed.openExternal")}
                  </Button>
                  <Button size="compact" tone="quiet" testID={`doc-embed-unload-${props.block.id}`} onPress={() => deactivateEmbedPlayer(props.block.id)}>
                    {t("web.note.embed.unloadPlayer")}
                  </Button>
                </View>
              </View>
              <WebView
                testID={`doc-embed-webview-${props.block.id}`}
                accessibilityLabel={props.block.meta?.title ?? providerLabel(provider())}
                src={embedUrl() ?? canonicalUrl()}
                incognito
                class="h-80 w-full bg-page"
              />
            </View>
          </If>
        </View>
      </If>

      <If when={provider() !== "twitter" && !isVideoProvider()}>
        <View testID={`doc-embed-card-${props.block.id}`} class="min-w-0 gap-2 rounded-md border border-line bg-page p-2.5">
          <View class="flex-row items-start gap-2.5">
            <View class="min-w-0 flex-1 gap-1">
              <View class="flex-row items-center gap-1.5">
                <If when={props.block.meta?.faviconUrl} else={<Icon name="web" size={13} tone="accent" />}>
                  {(fav) => <Image src={fav()} accessibilityLabel={providerLabel(provider())} class="h-3.5 w-3.5 shrink-0 rounded-xs object-contain" />}
                </If>
                <Text class="truncate font-mono text-2xs text-muted">{props.block.meta?.siteName ?? domainOf(canonicalUrl())}</Text>
              </View>
              <Text class="truncate text-sm font-semibold text-ink">{props.block.meta?.title ?? canonicalUrl()}</Text>
              <If when={props.block.meta?.description}>{(desc) => <Text class="line-clamp-2 text-xs text-muted">{desc()}</Text>}</If>
            </View>
            <If when={props.block.meta?.thumbnailUrl}>
              {(thumb) => (
                <Image
                  src={thumb()}
                  accessibilityLabel={props.block.meta?.title ?? canonicalUrl()}
                  class="h-16 w-24 shrink-0 rounded-sm border border-line object-cover"
                />
              )}
            </If>
          </View>
          <View class="flex-row items-center justify-between gap-2 border-t border-line pt-1.5">
            <Text class="min-w-0 flex-1 truncate font-mono text-2xs text-faint">{canonicalUrl()}</Text>
            <View class="shrink-0 flex-row items-center gap-1">
              <Button size="compact" tone="quiet" testID={`doc-embed-refresh-${props.block.id}`} onPress={() => void refreshMetadata()}>
                {t("web.note.embed.refreshMeta")}
              </Button>
              <VdpAnchor testId={`doc-embed-open-${props.block.id}`} role="button" />
              <Button size="compact" tone="quiet" testID={`doc-embed-open-${props.block.id}`} onPress={openExternalLink}>
                {t("web.note.embed.openExternal")}
              </Button>
            </View>
          </View>
        </View>
      </If>

      <If when={errorText()}>{(err) => <Text class="text-2xs text-berry">{err()}</Text>}</If>
      <If when={props.block.caption}>{(cap) => <Text class="text-2xs text-muted">{cap()}</Text>}</If>
    </View>
  );
}
