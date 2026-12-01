import { computed, effect, keymap, signal, Text, untracked, View } from "nsh";
import { Button as Press } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { BaseCellValue, ComparePair, NoteId } from "@vibevalley/protocol";

import { Icon } from "../../../design/Icon";
import { Pressable } from "../../../design/layout";
import { VvResolvedMedia } from "../../../design/VvResolvedMedia";
import { useResolvedNoteMediaSrc } from "../doc/resolveMediaSrc";

const SPACE_RELEASE_MS = 600;

/** The before/after pairs a `compare` cell holds. */
export const compareShotsOf = (cell: BaseCellValue | undefined): readonly ComparePair[] => (cell?._tag === "compare" ? cell.shots : []);

function Shot(props: { readonly src: string; readonly noteId: NoteId | undefined; readonly label: string; readonly class: string; readonly testID?: string }) {
  const resolved = useResolvedNoteMediaSrc(
    () => props.src,
    () => props.noteId,
  );
  return (
    <VvResolvedMedia
      testID={props.testID}
      src={() => resolved() ?? (props.src.trim() !== "" ? props.src.trim() : undefined)}
      accessibilityLabel={props.label}
      class={props.class}
      imageClass="object-cover"
      fallback={
        <View class="h-full w-full items-center justify-center bg-side">
          <Icon name="image" size={11} tone="faint" />
        </View>
      }
    />
  );
}

/** A compare cell in the grid: the first pair's before and after side by side, larger on hover; a press opens the reviewer. */
export function CompareThumbs(props: {
  readonly rowId: string;
  readonly colId: string;
  readonly cell: BaseCellValue | undefined;
  readonly noteId: NoteId | undefined;
  readonly dense?: boolean | undefined;
  readonly onOpen?: (() => void) | undefined;
}) {
  const shots = computed(() => compareShotsOf(props.cell));
  const first = computed(() => shots()[0]);
  return (
    <If when={first()} else={<Text class="px-1.5 text-xs text-faint">{props.dense === true ? "" : "—"}</Text>}>
      {(pair) => (
        <Pressable
          testID={`base-cell-compare-${props.rowId}-${props.colId}`}
          accessibilityLabel={t("web.note.compareReview.shots", { n: shots().length })}
          onPress={() => props.onOpen?.()}
          tooltip={
            <View class="flex-row gap-2 rounded-lg border border-line bg-elevated p-2 shadow-float">
              <View class="gap-1">
                <Text class="text-2xs text-muted">{t("web.note.compareReview.before")}</Text>
                <Shot src={pair().before ?? ""} noteId={props.noteId} label={t("web.note.compareReview.before")} class="h-36 w-56 rounded-md" />
              </View>
              <View class="gap-1">
                <Text class="text-2xs text-ok-ink">{t("web.note.compareReview.after")}</Text>
                <Shot src={pair().after} noteId={props.noteId} label={t("web.note.compareReview.after")} class="h-36 w-56 rounded-md" />
              </View>
            </View>
          }
          class={`flex-row items-center gap-1 px-1 ${props.dense === true ? "h-7" : "h-8"}`}
        >
          <Shot src={pair().before ?? ""} noteId={props.noteId} label={t("web.note.compareReview.before")} class="h-6 w-9 rounded-sm border border-line" />
          <Icon name="next" size={10} tone="faint" />
          <Shot src={pair().after} noteId={props.noteId} label={t("web.note.compareReview.after")} class="h-6 w-9 rounded-sm border border-line" />
          <If when={shots().length > 1}>
            <Text class="text-2xs text-muted tabular-nums">{`+${shots().length - 1}`}</Text>
          </If>
        </Pressable>
      )}
    </If>
  );
}

/** A gallery card's cover from a compare cell: the after shot, the before while the card is held down. */
export function CompareHoldCover(props: {
  readonly rowId: string;
  readonly pair: ComparePair;
  readonly noteId: NoteId | undefined;
  readonly onPress: () => void;
}) {
  const holding = signal(false);
  const focused = signal(false);
  const before = computed(() => props.pair.before ?? "");
  // The keyboard reports no key-up: a held Space repeats, so the before stays while repeats keep coming and goes once
  // they stop for longer than the first repeat's delay.
  let release: ReturnType<typeof setTimeout> | undefined;
  effect(() => {
    if (!focused()) return;
    const unbind = keymap.bind(
      "space",
      () => {
        if (untracked(before) === "") return;
        holding.set(true);
        if (release !== undefined) clearTimeout(release);
        release = setTimeout(() => holding.set(false), SPACE_RELEASE_MS);
      },
      { forFocus: true, repeat: true },
    );
    return () => {
      unbind();
      if (release !== undefined) clearTimeout(release);
      holding.set(false);
    };
  });
  return (
    <View
      focusable
      testID={`base-gallery-compare-focus-${props.rowId}`}
      onFocus={() => focused.set(true)}
      onBlur={() => focused.set(false)}
      class="absolute inset-0"
    >
      <Press
        testID={`base-gallery-compare-${props.rowId}`}
        accessibilityLabel={t("web.note.compareReview.holdHint")}
        onPress={() => props.onPress()}
        onPressDown={() => holding.set(before() !== "")}
        onPressUp={() => holding.set(false)}
        class="absolute inset-0"
      >
        <View class="absolute inset-0">
          <Shot src={props.pair.after} noteId={props.noteId} label={t("web.note.compareReview.after")} class="h-full w-full" />
        </View>
        <If when={holding()}>
          <View testID={`base-gallery-compare-before-${props.rowId}`} class="absolute inset-0">
            <Shot src={before()} noteId={props.noteId} label={t("web.note.compareReview.before")} class="h-full w-full" />
          </View>
        </If>
        <View class="pointer-events-none absolute top-2 left-2 rounded-sm bg-ink/70 px-1.5 py-px">
          <Text class="text-2xs font-semibold text-paper">{holding() ? t("web.note.compareReview.before") : t("web.note.compareReview.after")}</Text>
        </View>
        <View class="pointer-events-none absolute bottom-2 left-2 rounded-sm bg-ink/70 px-1.5 py-px">
          <Text class="text-2xs text-paper">{props.pair.label}</Text>
        </View>
      </Press>
    </View>
  );
}
