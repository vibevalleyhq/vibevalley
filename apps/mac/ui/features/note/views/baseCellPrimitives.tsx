import { computed, Text, View } from "nsh";

import type { NoteId } from "@vibevalley/protocol";
import { noteId as toNoteId } from "@vibevalley/protocol/schema";

import { Icon } from "../../../design/Icon";
import { mix } from "../../../design/tone";
import { VvResolvedMedia } from "../../../design/VvResolvedMedia";
import { useResolvedNoteMediaSrc } from "../doc/resolveMediaSrc";
import { optionToneLook } from "./baseModel";

/** Extracts a clean display host from a URL string (falls back to stripping protocol/path). */
export function urlDomainOf(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return "";
  try {
    return new URL(trimmed).hostname.replace(/^www\./iu, "");
  } catch {
    return trimmed.replace(/^https?:\/\//iu, "").split("/")[0] ?? trimmed;
  }
}

/** Shared tinted pill badge for Base `select` / `multiSelect` option values. */
export function SelectPill(props: { readonly label: string; readonly color?: string | undefined; readonly class?: string | undefined }) {
  const look = () => optionToneLook(props.color);
  return (
    <View
      class={`h-5 max-w-full flex-row items-center rounded-sm px-1.5 ${look().bgClass}${props.class ? ` ${props.class}` : ""}`}
      style={look().mixToken !== undefined ? { backgroundColor: mix(look().mixToken ?? "water", 0.14) } : undefined}
    >
      <Text class={`truncate text-2xs font-medium ${look().textClass}`}>{props.label}</Text>
    </View>
  );
}

/** Shared resolved media thumbnail tile with `+N` overflow badge (used in Base grid & Doc embedded Base). */
export function BaseMediaThumb(props: {
  readonly testID: string;
  readonly imgTestID: string;
  readonly sizeClass: string;
  readonly rawSrc: string;
  readonly extraCount?: number | undefined;
  readonly baseNoteId?: NoteId | undefined;
  readonly label: string;
  readonly onOpen: () => void;
}) {
  const resolved = useResolvedNoteMediaSrc(
    () => props.rawSrc,
    () => props.baseNoteId ?? toNoteId(""),
  );
  const src = computed(() => resolved() ?? (props.rawSrc.trim() !== "" ? props.rawSrc.trim() : undefined));

  return (
    <View
      role="button"
      testID={props.testID}
      accessibilityLabel={props.label}
      onPress={() => props.onOpen()}
      class={`relative shrink-0 items-center justify-center overflow-hidden rounded-md border border-line bg-side hover:border-faint hover:opacity-90 ${props.sizeClass}`}
    >
      <VvResolvedMedia
        testID={props.imgTestID}
        src={() => src()}
        accessibilityLabel={props.label}
        class={props.sizeClass}
        imageClass="object-cover"
        fallback={<Icon name="image" size={14} tone="muted" />}
      />
      <If when={(props.extraCount ?? 0) > 0}>
        <View class="pointer-events-none absolute right-0.5 bottom-0.5 rounded-xs bg-ink/80 px-1">
          <Text class="text-2xs font-semibold text-paper tabular-nums">{`+${props.extraCount ?? 0}`}</Text>
        </View>
      </If>
    </View>
  );
}
