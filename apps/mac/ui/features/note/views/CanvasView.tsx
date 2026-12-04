import { View } from "nsh";

import type { Note, NoteId } from "@vibevalley/protocol";

import { useVdpNode } from "../../../infra/vdpProbe";
import { WhiteboardView } from "../WhiteboardView";

interface CanvasViewProps {
  readonly note: Note;
  readonly version?: number | undefined;
  readonly onRefresh?: (() => void) | undefined;
  readonly onOpenChat?: (() => void) | undefined;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly hideMeetingBar?: boolean | undefined;
  readonly onCanvasMeta?:
    | ((meta: { readonly elementCount: number; readonly selectedIds: readonly string[]; readonly selectedLabels: readonly string[] }) => void)
    | undefined;
  readonly frameClass?: string | undefined;
}

/** Spatial canvas view backed by `structure/board.json` via `note.file.*` APIs. */
export function CanvasView(props: CanvasViewProps) {
  useVdpNode({ testId: "note-canvas-view", role: "region" });
  return (
    <View testID="note-canvas-view" class="min-h-0 min-w-0 flex-1">
      <WhiteboardView
        note={props.note}
        version={props.version}
        onOpenChat={props.onOpenChat}
        onOpenNote={props.onOpenNote}
        hideMeetingBar={props.hideMeetingBar}
        onCanvasMeta={props.onCanvasMeta}
        onRefresh={props.onRefresh}
        frameClass={props.frameClass}
      />
    </View>
  );
}
