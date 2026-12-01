import { split } from "nsh";
import { Menu as BaseMenu, type MenuProps } from "nsh/base";

import { FloatingLayer, useOpenState } from "./Layer";
import { layers } from "./layerStack";

export { MenuItem, MenuSeparator, Submenu } from "nsh/base";

/**
 * The workbench's menu: `nsh/base`'s, registered on the layer stack while open. Its popup closes itself on a press
 * outside, Escape or a choice; the backdrop under it keeps that press from reaching what is underneath.
 */
export function Menu(props: MenuProps & { readonly layer?: string | undefined }) {
  const [own, rest] = split(props, ["open", "defaultOpen", "onOpenChange", "layer"]);
  const state = useOpenState({
    open: () => own.open ?? undefined,
    defaultOpen: () => own.defaultOpen,
    onOpenChange: (e) => own.onOpenChange?.(e),
  });
  return (
    <>
      <If when={state.open()}>
        <FloatingLayer name={own.layer ?? "menu"} onDismiss={() => state.change({ open: false, reason: "pressOutside" })} />
      </If>
      <BaseMenu
        {...rest}
        open={state.open()}
        onOpenChange={(e) => {
          if (!e.open && e.reason === "pressOutside") layers.spendPress();
          state.change(e);
        }}
      />
    </>
  );
}
