import { computed, Scroll, signal, Text, View, type JSX } from "nsh";

import type { BaseRow, NoteId } from "@vibevalley/protocol";

import { Popover } from "../../design/Popover";
import { ready, useQuery } from "../../infra/query";
import { noteBaseQuery } from "./store";
import { baseCellAsText } from "./views/baseModel";

/** A popover listing a Base's rows by their title column, for putting something onto one of them. */
export function BaseRowPicker(props: {
  readonly noteId: NoteId;
  readonly title: string;
  readonly trigger: JSX.Element;
  readonly testid?: string | undefined;
  readonly onPick: (row: BaseRow) => void;
}) {
  const open = signal(false);
  const snap = useQuery(() => noteBaseQuery({ id: props.noteId, sheetId: undefined, viewId: "v_table", query: "" }), { enabled: () => open() });
  const current = computed(() => ready(snap, undefined));
  const titleOf = (row: BaseRow) => {
    const col = current()?.primaryColumnId;
    const text = col !== undefined ? baseCellAsText(row.cells[col]).trim() : "";
    return text === "" ? row.id : text;
  };
  return (
    <Popover
      open={open()}
      onOpenChange={(e) => open.set(e.open)}
      placement="bottom"
      align="start"
      offset={4}
      popupClass="w-72 gap-1 rounded-lg border border-line bg-elevated p-2 shadow-float"
      trigger={props.trigger}
    >
      <View testID={props.testid} class="gap-1">
        <Text class="px-1 text-2xs font-semibold text-muted">{props.title}</Text>
        <Scroll class="max-h-60">
          <Each of={current()?.rows ?? []} key={(r) => r.id}>
            {(row) => (
              <View
                role="button"
                testID={`base-row-pick-${row().id}`}
                onPress={() => {
                  open.set(false);
                  props.onPick(row());
                }}
                class="flex-row items-center gap-2 rounded-sm px-2 py-1 hover:bg-hover"
              >
                <Text class="w-8 shrink-0 font-mono text-2xs text-faint">{row().id}</Text>
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">{titleOf(row())}</Text>
              </View>
            )}
          </Each>
        </Scroll>
      </View>
    </Popover>
  );
}
