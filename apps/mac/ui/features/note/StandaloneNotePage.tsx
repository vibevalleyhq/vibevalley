import { signal, Text, View } from "nsh";
import { MenuItem } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { Note } from "@vibevalley/protocol";

import { Icon } from "../../design/Icon";
import { Banner, Empty } from "../../design/layout";
import { Menu } from "../../design/Menu";
import { menuRowClass } from "../../design/MenuRow";
import { motionClass, popupTransition } from "../../design/motion";
import { SkeletonBar, SkeletonLines, useDelayedBusy } from "../../design/Skeleton";
import { Bubble } from "../../design/Tip";
import { reasonOf } from "../../infra/api";
import { ready } from "../../infra/query";
import { useSearch } from "../../infra/router";
import { kindLabel, noteIcon, useNote } from "./NoteCard";
import { NoteSurfaceContent, useNoteSurface } from "./NoteSurface";

const menuPopupClass = `min-w-44 gap-0.5 rounded-lg border border-line bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;

function StandaloneNoteSkeleton() {
  return (
    <View testID="standalone-note-skeleton" accessibilityState={{ busy: true }} class="min-h-0 flex-1 bg-page">
      <View class="mx-auto w-full max-w-3xl gap-4 px-6 py-7">
        <SkeletonBar class="h-7 w-64 rounded-md" />
        <SkeletonLines rows={["92%", "78%", "85%", "60%", "88%", "45%"]} gap="md" />
      </View>
    </View>
  );
}

/** Chromeless standalone note surface rendered at `/standalone/note/:id` for local macOS applets. */
export function StandaloneNotePage(props: { id: string }) {
  const note = useNote(() => props.id);
  const search = useSearch();
  const askedVersion = () => {
    const raw = search().get("v");
    const parsed = raw ? Number(raw) : Number.NaN;
    return Number.isInteger(parsed) && parsed > 0 ? parsed : undefined;
  };
  const shown = () => ready(note, undefined);
  const displayVersion = () => askedVersion() ?? shown()?.version;
  const showSkeleton = useDelayedBusy(() => shown() === undefined && note.status() !== "error" && note.status() !== "success");

  return (
    <View testID="standalone-note-page" class="h-full min-h-0 min-w-0 flex-1 bg-page">
      <If when={!shown()}>
        <View
          testID="standalone-note-header"
          desktop={{ windowDrag: true }}
          class="h-11 shrink-0 flex-row items-center gap-2 border-b border-line bg-page pr-3 pl-20"
        >
          <If when={showSkeleton()}>
            <View class="min-w-0 flex-1 flex-row items-center gap-2">
              <SkeletonBar class="size-5 rounded-sm" />
              <SkeletonBar class="h-4 w-40 rounded-sm" />
              <SkeletonBar class="h-4 w-16 rounded-sm" />
            </View>
          </If>
        </View>
      </If>

      <If when={note.error()}>
        <Banner testID="standalone-note-error" class="m-3">
          {reasonOf(note.error())}
        </Banner>
      </If>

      <If
        when={shown()}
        else={
          <If
            when={note.status() === "error" || (note.status() === "success" && note.data() === undefined)}
            else={
              <If when={showSkeleton()}>
                <StandaloneNoteSkeleton />
              </If>
            }
          >
            <Empty testid="standalone-note-empty" icon="notes">
              {t("web.note.standalone.missing")}
            </Empty>
          </If>
        }
      >
        {(n) => <StandaloneBody note={n()} version={askedVersion()} displayVersion={displayVersion()} />}
      </If>
    </View>
  );
}

function StandaloneBody(props: { note: Note; version: number | undefined; displayVersion: number | undefined }) {
  const surface = useNoteSurface(() => props.note);
  const menuOpen = signal(false);

  return (
    <View class="min-h-0 min-w-0 flex-1">
      <View
        testID="standalone-note-header"
        desktop={{ windowDrag: true }}
        class="h-11 shrink-0 flex-row items-center gap-2 border-b border-line bg-page pr-3 pl-20"
      >
        <View class="size-5 shrink-0 items-center justify-center rounded-sm bg-side">
          <Icon name={noteIcon(props.note)} size={12} tone="muted" />
        </View>
        <Text testID="standalone-note-title" class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">
          {props.note.title}
        </Text>
        <View testID="standalone-note-type" class="h-5 shrink-0 items-center justify-center rounded-sm bg-selected px-1.5">
          <Text class="text-2xs font-medium text-ink">{kindLabel(props.note)}</Text>
        </View>
        <View testID="standalone-note-version" class="h-5 shrink-0 items-center justify-center rounded-sm border border-line bg-side px-1.5">
          <Text class="text-2xs font-medium text-muted tabular-nums">
            {(props.displayVersion ?? 0) > 0 ? t("web.note.standalone.version", { version: props.displayVersion ?? 0 }) : t("web.note.standalone.live")}
          </Text>
        </View>
        <Menu
          open={menuOpen()}
          onOpenChange={(e) => menuOpen.set(e.open)}
          placement="bottom"
          align="end"
          offset={4}
          popupClass={menuPopupClass}
          popupStartingClass={popupTransition("opacity-0")}
          popupEndingClass={popupTransition("opacity-0")}
          trigger={
            <View
              role="button"
              testID="standalone-note-more"
              accessibilityLabel={t("web.note.page.more")}
              tooltip={<Bubble text={t("web.note.page.more")} />}
              class="size-7 shrink-0 items-center justify-center rounded-md hover:bg-hover aria-expanded:bg-selected"
            >
              <Icon name="more" size={16} tone="muted" />
            </View>
          }
        >
          <MenuItem testID="note-view-mode" onSelect={() => surface.showFiles.set(!surface.showFiles())} class={menuRowClass}>
            <Icon name={surface.showFiles() ? "show" : "folder"} size={14} tone="muted" />
            <Text class="min-w-0 flex-1 truncate text-sm text-ink">{surface.showFiles() ? t("web.note.page.previewTab") : t("web.note.page.filesTab")}</Text>
          </MenuItem>
        </Menu>
      </View>

      <NoteSurfaceContent note={props.note} version={props.version} surface={surface} />
    </View>
  );
}
