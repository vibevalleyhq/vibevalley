import { computed, View } from "nsh";

import type { DocBlock, NotePresence } from "@vibevalley/protocol";

import { caretLabelPlacement, CollaboratorCaretLabel, CollaboratorCaretLine, filterRemotePresences } from "../PresenceBadges";
import type { LayoutBox } from "./blockDocDropTarget";
import type { BlockEditorCaretRect } from "./blockEditorShared";
import { collectBlockIds } from "./docOps";

export function BlockDocPresenceOverlay(props: {
  readonly presences?: readonly NotePresence[] | undefined;
  readonly visibleBlocks: readonly DocBlock[];
  readonly blockLayouts: ReadonlyMap<string, LayoutBox>;
  readonly nestedBlockLayouts: ReadonlyMap<string, LayoutBox>;
  readonly caretResolvers: ReadonlyMap<string, (offset: number) => BlockEditorCaretRect | undefined>;
  readonly caretResolversRevision: number;
  readonly listPageOrigin?: { readonly x: number; readonly y: number } | undefined;
  readonly embedded: boolean;
  readonly hasOpenPopups: boolean;
}) {
  return (
    <View class="pointer-events-none absolute inset-0 overflow-visible">
      <Each
        of={filterRemotePresences(props.presences ?? []).filter((p) => {
          const targetId = p.nodeId ?? p.selector;
          return targetId !== undefined && collectBlockIds(props.visibleBlocks).has(targetId);
        })}
        key={(p) => p.id}
      >
        {(p) => {
          const resolvedPlacement = computed(() => {
            const targetId = p().nodeId ?? p().selector ?? "";
            const box = props.blockLayouts.get(targetId) ?? props.nestedBlockLayouts.get(targetId);
            void props.caretResolversRevision;
            const resolver = props.caretResolvers.get(targetId);
            const glyphRect = resolver?.(p().offset ?? 0);
            const listOrigin = props.listPageOrigin;

            let caretTop = box ? Math.round(box.y + Math.min(20, Math.max(6, box.height * 0.25))) : 16;
            let caretLeft = (box?.x ?? 0) + (props.embedded ? 0 : 44);
            let caretHeight = 20;

            if (glyphRect && listOrigin && glyphRect.y >= listOrigin.y - 4) {
              caretTop = Math.max(0, Math.round(glyphRect.y - listOrigin.y));
              caretLeft = Math.max(0, Math.round(glyphRect.x - listOrigin.x));
              caretHeight = Math.max(14, Math.round(glyphRect.height));
            } else if (glyphRect && box) {
              caretTop = Math.max(0, Math.round(box.y + glyphRect.y));
              caretLeft = Math.max(0, Math.round(box.x + (props.embedded ? 0 : 44) + glyphRect.x));
              caretHeight = Math.max(14, Math.round(glyphRect.height));
            }

            return { caretTop, caretLeft, caretHeight };
          });
          const labelPlacement = computed(() =>
            caretLabelPlacement({ top: resolvedPlacement().caretTop, left: resolvedPlacement().caretLeft, height: resolvedPlacement().caretHeight }),
          );
          return (
            <>
              <CollaboratorCaretLine
                peer={p()}
                testIdPrefix="doc-presence"
                height={resolvedPlacement().caretHeight}
                class="pointer-events-none absolute"
                style={{ top: resolvedPlacement().caretTop, left: resolvedPlacement().caretLeft }}
              />
              <If when={!props.hasOpenPopups}>
                <CollaboratorCaretLabel
                  peer={p()}
                  testIdPrefix="doc-presence-badge"
                  motionKey={`${p().nodeId ?? p().selector ?? ""}:${p().offset ?? 0}:${p().endOffset ?? ""}`}
                  below={labelPlacement().below}
                  style={{ top: labelPlacement().top, left: labelPlacement().left }}
                />
              </If>
            </>
          );
        }}
      </Each>
    </View>
  );
}
