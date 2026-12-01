import { split } from "nsh";
import { ContextMenu as BaseContextMenu, Menu as BaseMenu, type ContextMenuProps, type MenuProps } from "nsh/base";

import { usePlatformPopup } from "./Layer";

export { MenuItem, MenuSeparator, Submenu } from "nsh/base";

/**
 * The workbench's menu: `nsh/base`'s, registered on the layer stack while open. Its popup closes itself on a press
 * outside, Escape or a choice; the backdrop under it keeps that press from reaching what is underneath.
 */
export function Menu(props: MenuProps & { readonly layer?: string | undefined }) {
  const [own, rest] = split(props, ["open", "defaultOpen", "onOpenChange", "layer"]);
  const popup = usePlatformPopup(() => own.layer ?? "menu", {
    open: () => own.open ?? undefined,
    defaultOpen: () => own.defaultOpen,
    onOpenChange: (e) => own.onOpenChange?.(e),
  });
  return (
    <>
      {popup.layer}
      <BaseMenu {...rest} open={popup.open()} onOpenChange={popup.onOpenChange} />
    </>
  );
}

/** The workbench's right-click menu: `nsh/base`'s `ContextMenu` on the layer stack, as `Menu`. */
export function ContextMenu(props: ContextMenuProps & { readonly layer?: string | undefined }) {
  const [own, rest] = split(props, ["open", "onOpenChange", "layer"]);
  const popup = usePlatformPopup(() => own.layer ?? "context-menu", {
    open: () => own.open ?? undefined,
    defaultOpen: () => undefined,
    onOpenChange: (e) => own.onOpenChange?.(e),
  });
  return (
    <>
      {popup.layer}
      <BaseContextMenu {...rest} open={popup.open()} onOpenChange={popup.onOpenChange} />
    </>
  );
}
