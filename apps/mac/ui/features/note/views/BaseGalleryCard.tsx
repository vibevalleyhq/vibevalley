import { computed, Image, PanResponder, signal, Text, untracked, View } from "nsh";

import type { Agent, BaseCellValue, BaseColumn, BaseDecoration, BaseGalleryConfig, BaseRow, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";
import { noteId as toNoteId } from "@vibevalley/protocol/schema";

import { Icon } from "../../../design/Icon";
import { Pressable, Region } from "../../../design/layout";
import { Bubble } from "../../../design/Tip";
import { VvResolvedMedia } from "../../../design/VvResolvedMedia";
import { useResolvedNoteMediaSrc } from "../doc/resolveMediaSrc";
import { BaseCellControl } from "./BaseCell";
import { baseCardShowsCell, firstMediaOfRow, ratingRangeOf, rowTitleOf } from "./baseModel";
import { CompareHoldCover, compareShotsOf } from "./CompareShots";

/** Collapsible Base decoration banner with accent surface, subtitle, icon, and vertical cover focal-Y drag. */
export function BaseDecorationBanner(props: {
  readonly baseNoteId: NoteId;
  readonly title: string;
  readonly decoration: BaseDecoration | undefined;
  readonly canMutate: boolean;
  readonly onUpdateDecoration?: ((next: BaseDecoration) => void) | undefined;
}) {
  const collapsed = signal(false);
  const draggingFocal = signal<number | undefined>(undefined);
  const startFocalY = signal(50);

  const coverPath = computed(() => props.decoration?.coverAsset?.trim() ?? "");
  const resolvedCover = useResolvedNoteMediaSrc(
    () => coverPath(),
    () => props.baseNoteId,
  );
  const coverSrc = computed(() => resolvedCover() ?? (coverPath() !== "" ? coverPath() : undefined));
  const focalY = computed(() => draggingFocal() ?? props.decoration?.coverFocalY ?? 50);

  const focalPan = PanResponder.create({
    onStartShouldSetPanResponder: () => props.canMutate && coverSrc() !== undefined,
    onMoveShouldSetPanResponder: (_, g) => props.canMutate && coverSrc() !== undefined && Math.abs(g.dy) > 4,
    onPanResponderGrant: () => {
      startFocalY.set(untracked(focalY));
    },
    onPanResponderMove: (_, g) => {
      const next = Math.max(0, Math.min(100, Math.round(untracked(startFocalY) - g.dy * 0.4)));
      draggingFocal.set(next);
    },
    onPanResponderRelease: () => {
      const finalY = untracked(draggingFocal);
      draggingFocal.set(undefined);
      if (finalY !== undefined && props.onUpdateDecoration !== undefined) {
        props.onUpdateDecoration({ ...props.decoration, coverFocalY: finalY });
      }
    },
  });

  // Only a cover earns its own band: a subtitle strip under the title bar read as a taller title bar.
  return (
    <If when={coverSrc() !== undefined}>
      <View testID="base-decoration-banner" class="relative shrink-0 overflow-hidden border-b border-line">
        <If when={!collapsed()} else={<View class="h-2 w-full bg-side" />}>
          <View testID="base-decoration-cover" {...focalPan.panHandlers} class="relative h-28 w-full overflow-hidden bg-side">
            <Image src={coverSrc() ?? ""} class="h-full w-full object-cover" style={{ objectPosition: `50% ${focalY()}%` }} />
          </View>
        </If>
        <View
          role="button"
          testID="base-decoration-toggle"
          accessibilityLabel={props.title}
          tooltip={<Bubble text={props.title} />}
          onPress={() => collapsed.set(!untracked(collapsed))}
          class="absolute top-1.5 right-2 size-6 items-center justify-center rounded-sm bg-elevated/80 hover:bg-hover"
        >
          <Icon name={collapsed() ? "expand" : "choose"} size={12} tone="muted" />
        </View>
      </View>
    </If>
  );
}

/** Styled Gallery card with 2:3 book spine crease, 16:9 game capsule, or 1:1 / auto aspect cover using `<Image>`. */
export function BaseGalleryCard(props: {
  readonly baseNoteId: NoteId;
  readonly row: BaseRow;
  readonly columns: readonly BaseColumn[];
  readonly titleColumnId: string | undefined;
  readonly gallery?: BaseGalleryConfig | undefined;
  /** The view draws fields with no value too. */
  readonly showEmptyFields?: boolean | undefined;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly agents: readonly Agent[];
  readonly notesById: ReadonlyMap<string, Note>;
  readonly issuesById: ReadonlyMap<string, Issue>;
  readonly agentsById: ReadonlyMap<string, Agent>;
  readonly busy: boolean;
  readonly onPeekRow: () => void;
  readonly onCommitCell: (colId: string, next: BaseCellValue | undefined) => void;
  readonly onRunAgentRow: (colId: string, rowId: string) => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onOpenMedia?: ((rowId: string, colId: string) => void) | undefined;
  /** Width the gallery grid assigned; falls back to the configured card size. */
  readonly width?: number | undefined;
}) {
  const aspect = computed(() => props.gallery?.aspectRatio ?? "16:9");
  const fitClass = computed(() => (props.gallery?.fit === "contain" ? "object-contain" : "object-cover"));
  const isBookAspect = computed(() => aspect() === "2:3");

  /** A compare column as the cover: the card shows its first pair, the before while held down. */
  const compareCover = computed(() => {
    const explicit = props.gallery?.coverColumnId;
    const col = props.columns.find((c) => c.kind === "compare" && (explicit === undefined || explicit === "" || c.id === explicit));
    const pair = col ? compareShotsOf(props.row.cells[col.id])[0] : undefined;
    return col && pair ? { colId: col.id, pair } : undefined;
  });

  const rawCover = computed(() => {
    const explicitCol = props.gallery?.coverColumnId;
    if (explicitCol !== undefined && explicitCol !== "") {
      const cell = props.row.cells[explicitCol];
      if (cell?._tag === "text" && cell.value.trim() !== "") return cell.value.trim();
      if (cell?._tag === "strings" && cell.items[0] !== undefined && cell.items[0] !== "") return cell.items[0];
    }
    return firstMediaOfRow(props.row, props.columns, props.notesById);
  });

  const resolvedCover = useResolvedNoteMediaSrc(
    () => rawCover() ?? "",
    () => props.baseNoteId ?? toNoteId(""),
  );
  const coverUrl = computed(() => resolvedCover() ?? rawCover());

  const title = computed(() => rowTitleOf(props.row, props.titleColumnId));

  const visiblePreviewColumns = computed(() => {
    const primary = props.columns.find((c) => c.isPrimary === true) ?? props.columns.find((c) => c.kind === "text");
    const allowSet = props.gallery?.visibleColumns !== undefined ? new Set(props.gallery.visibleColumns) : undefined;
    // Unless the view asks for them, a card leaves out the fields this row has nothing in: an empty one would only draw a name over a blank.
    return props.columns
      .filter(
        (c) =>
          c.kind !== "media" &&
          c.kind !== "compare" &&
          c.kind !== "agentAction" &&
          c.id !== primary?.id &&
          (allowSet === undefined || allowSet.has(c.id)) &&
          (props.showEmptyFields === true || baseCardShowsCell(c, props.row.cells[c.id])),
      )
      .slice(0, 4);
  });

  const hasCover = computed(() => rawCover() !== undefined || compareCover() !== undefined);

  const coverBoxClass = computed(() => {
    // Without a cover a full-height placeholder only repeats the title; a short strip keeps cards scannable.
    if (!hasCover()) return "relative h-12 w-full overflow-hidden rounded-t-md bg-side";
    switch (aspect()) {
      case "2:3":
        return "relative aspect-[2/3] w-full overflow-hidden rounded-t-md bg-side";
      case "1:1":
        return "relative aspect-square w-full overflow-hidden rounded-t-md bg-side";
      case "16:9":
      case "auto":
        return "relative aspect-video w-full overflow-hidden rounded-t-md bg-side";
    }
  });

  const cardWidthClass = computed(() => {
    switch (props.gallery?.cardSize) {
      case "sm":
        return isBookAspect() ? "w-44" : "w-56";
      case "lg":
        return isBookAspect() ? "w-60" : "w-80";
      case "md":
      case undefined:
        return isBookAspect() ? "w-52" : "w-68";
    }
  });

  const ratingSummary = computed(() => {
    const ratingCol = props.columns.find((c) => c.kind === "rating");
    if (!ratingCol) return undefined;
    const cell = props.row.cells[ratingCol.id];
    if (cell?._tag !== "number" || cell.value <= 0) return undefined;
    return `${cell.value}/${ratingRangeOf(ratingCol).max}`;
  });

  return (
    <Region
      testID={`base-gallery-card-${props.row.id}`}
      class={`${props.width === undefined ? cardWidthClass() : ""} overflow-hidden rounded-lg border border-line bg-page hover:border-faint`}
      style={props.width === undefined ? undefined : { width: props.width }}
    >
      <Pressable testID={`base-gallery-cover-${props.row.id}`} onPress={props.onPeekRow} class={coverBoxClass()}>
        <If when={compareCover()}>
          {(cover) => (
            <CompareHoldCover
              rowId={props.row.id}
              pair={cover().pair}
              noteId={props.baseNoteId}
              onPress={() => props.onOpenMedia?.(props.row.id, cover().colId)}
            />
          )}
        </If>
        <VvResolvedMedia
          testID={`base-gallery-img-${props.row.id}`}
          src={() => coverUrl()}
          accessibilityLabel={title()}
          class="h-full w-full"
          imageClass={fitClass()}
          fallback={
            <View class="h-full w-full items-center justify-center bg-side">
              <Icon name={props.row.noteId !== undefined ? "notes" : "image"} size={16} tone="faint" />
            </View>
          }
        />

        <If when={isBookAspect()}>
          <View class="pointer-events-none absolute top-0 bottom-0 left-0 w-2 border-r border-paper/25 bg-ink/15" />
        </If>

        <If when={ratingSummary()}>
          {(badge) => (
            <View class="pointer-events-none absolute right-2 bottom-2 flex-row items-center gap-0.5 rounded-full bg-ink/80 px-2 py-0.5">
              <Icon name="react" size={10} tone="warn-ink" />
              <Text class="text-2xs font-semibold text-paper tabular-nums">{badge()}</Text>
            </View>
          )}
        </If>
      </Pressable>

      <View class="gap-1.5 p-3">
        <View role="button" onPress={props.onPeekRow} class="flex-row items-center justify-between gap-2">
          <Text class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">{title()}</Text>
          <Icon name="open" size={12} tone="faint" />
        </View>
        <View class={visiblePreviewColumns().length > 0 ? "gap-0.5" : "hidden"}>
          <Each of={visiblePreviewColumns()} key={(c) => c.id}>
            {(col) => (
              <View class="flex-row items-center gap-2">
                <Text class="w-16 shrink-0 truncate text-2xs text-muted">{col().name}</Text>
                <View class="min-w-0 flex-1 overflow-hidden">
                  <BaseCellControl
                    dense
                    rowId={props.row.id}
                    col={col()}
                    cell={props.row.cells[col().id]}
                    baseNoteId={props.baseNoteId}
                    notesById={props.notesById}
                    issuesById={props.issuesById}
                    agentsById={props.agentsById}
                    notes={props.notes}
                    issues={props.issues}
                    agents={props.agents}
                    busy={props.busy}
                    onCommitCell={props.onCommitCell}
                    onRunAgentRow={props.onRunAgentRow}
                    onOpenNote={props.onOpenNote}
                    onOpenIssue={props.onOpenIssue}
                    onOpenMedia={props.onOpenMedia}
                  />
                </View>
              </View>
            )}
          </Each>
        </View>
      </View>
    </Region>
  );
}
