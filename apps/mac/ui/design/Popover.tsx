import { split } from "nsh";
import { Popover as BasePopover, type PopoverProps } from "nsh/base";

import { useDesignProbe } from "./host";
import { FloatingLayer, useOpenState } from "./Layer";

/**
 * The workbench's popover: `nsh/base`'s, registered on the layer stack while open. A press outside closes it and is
 * swallowed (the platform's own would also press what is under the pointer); Escape closes it.
 * `layer` names it for tests and VDP; `triggerTestId` registers the trigger with VDP, pressing it as the trigger does.
 */
export function Popover(props: PopoverProps & { readonly layer?: string | undefined; readonly triggerTestId?: string | undefined }) {
  const [own, rest] = split(props, ["open", "defaultOpen", "onOpenChange", "closeOnPressOutside", "layer", "triggerTestId"]);
  const state = useOpenState({
    open: () => own.open ?? undefined,
    defaultOpen: () => own.defaultOpen,
    onOpenChange: (e) => own.onOpenChange?.(e),
  });
  useDesignProbe(
    () => own.triggerTestId,
    () => ({ role: "button", onPress: () => state.change({ open: !state.open(), reason: "triggerPress" }) }),
  );
  return (
    <>
      <If when={state.open() && own.closeOnPressOutside !== false}>
        <FloatingLayer name={own.layer ?? "popover"} onDismiss={() => state.change({ open: false, reason: "pressOutside" })} />
      </If>
      <BasePopover {...rest} open={state.open()} closeOnPressOutside={false} onOpenChange={state.change} />
    </>
  );
}
