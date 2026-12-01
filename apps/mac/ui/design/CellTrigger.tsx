import { untracked, View, type JSX, type ViewRef } from "nsh";

import { useDesignHost } from "./host";
import { Popover } from "./Popover";

export interface CellTriggerProps {
  readonly open: boolean;
  readonly onOpenChange: (next: { readonly open: boolean }) => void;
  /** Returns true when the press was spent selecting the cell, so the picker stays closed. */
  readonly selectFirst?: (() => boolean) | undefined;
  readonly triggerTestId?: string | undefined;
  readonly containerId?: string | undefined;
  readonly accessibilityLabel?: string | undefined;
  readonly triggerClass?: string | undefined;
  readonly popupClass?: string | undefined;
  readonly placement?: "top" | "bottom" | "left" | "right" | undefined;
  readonly align?: "start" | "center" | "end" | undefined;
  readonly offset?: number | undefined;
  readonly trigger: JSX.Element;
  readonly children: JSX.Element;
}

/**
 * Quiet narrow-cell trigger + root `<Popover>` contract (`Plane D`):
 * keeps idle table/grid cells free of heavy solid borders and registers clipping containment for VDP audits.
 */
export function CellTrigger(props: CellTriggerProps) {
  const designHost = useDesignHost();
  const changeOpen = (next: { readonly open: boolean }) => {
    if (next.open && props.selectFirst?.() === true) return;
    props.onOpenChange(next);
  };
  let triggerRef: ViewRef | undefined;

  if (designHost.isProbeEnabled()) {
    const triggerTestId = untracked(() => props.triggerTestId);
    const containerId = untracked(() => props.containerId);
    if (triggerTestId) {
      designHost.useProbe({
        testId: triggerTestId,
        role: "button",
        ...(containerId !== undefined ? { parentId: containerId } : {}),
        clipsChildren: true,
        getRef: () => triggerRef,
        onPress: () => changeOpen({ open: !props.open }),
      });
    }
  }

  return (
    <Popover
      layer="cell-picker"
      open={props.open}
      onOpenChange={changeOpen}
      placement={props.placement ?? "bottom"}
      align={props.align ?? "start"}
      offset={props.offset ?? 4}
      popupClass={props.popupClass ?? "min-w-52 max-h-72 gap-1 rounded-lg border border-line bg-elevated p-1.5 shadow-float"}
      trigger={
        <View
          ref={(el) => {
            triggerRef = el;
          }}
          role="button"
          testID={props.triggerTestId}
          accessibilityLabel={props.accessibilityLabel}
          class={props.triggerClass ?? "h-7 w-full min-w-0 flex-row items-center overflow-hidden rounded-sm px-1.5 hover:bg-hover"}
        >
          {props.trigger}
        </View>
      }
    >
      {props.children}
    </Popover>
  );
}
