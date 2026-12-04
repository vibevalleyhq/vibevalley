import { effect, Overlay, signal, untracked, View, type JSX, type ViewRef } from "nsh";
import type { OpenChangeReason } from "nsh/base";

import { useModalOverlay } from "./Dialog";
import { useDesignHost } from "./host";
import { layers, type LayerHandle, type LayerKind, type LayerSpec } from "./layerStack";

/**
 * A layer on the stack while its surface is on screen: a page the router keeps alive while another one shows takes
 * its layers off, so a hidden grid's selection never takes the presses of the page in front.
 */
function useLayer(spec: LayerSpec): Pick<LayerHandle, "pressOutside" | "escape"> {
  const shown = useDesignHost().useActive();
  let handle: LayerHandle | undefined;
  effect(() => {
    if (!shown()) return;
    // Untracked: opening reads the stack, and an effect that re-ran on every stack change would move this layer to the top.
    const open = untracked(() => layers.open(spec));
    handle = open;
    return () => {
      open.close();
      if (handle === open) handle = undefined;
    };
  });
  return { pressOutside: () => handle?.pressOutside() ?? false, escape: () => handle?.escape() ?? false };
}

/**
 * A press outside `inside` (and outside the overlays opened under the sentinel) and Escape, reported natively by a
 * zero-size `<Overlay>` anchored to it: it sees presses on the page and in other overlays alike, which a root listener
 * does not (an overlay's presses never reach the page's views).
 */
function OutsideSentinel(props: {
  readonly kind: LayerKind;
  readonly name: string;
  readonly inside: () => ViewRef | undefined;
  readonly onOutside: (() => void) | undefined;
  readonly onEscape: () => void;
}) {
  const hearsPresses = untracked(() => props.onOutside !== undefined);
  const handle = useLayer({
    kind: untracked(() => props.kind),
    name: untracked(() => props.name),
    outside: hearsPresses ? () => props.onOutside?.() : undefined,
    escape: () => props.onEscape(),
  });
  return (
    <Overlay anchor={props.inside() ?? null} onPressOutside={() => handle.pressOutside()} onCancel={() => handle.escape()}>
      <View class="size-0" />
    </Overlay>
  );
}

/**
 * An inline edit (a title, a cell, a todo, a rename): while `active`, a press outside `inside` commits it and goes on to
 * what is under the pointer, and Escape cancels it. Use it instead of committing on `onBlur`: a press on a view that
 * takes no focus never blurs an input.
 */
export function EditSession(props: {
  readonly active: boolean;
  readonly name: string;
  readonly inside: () => ViewRef | undefined;
  readonly onCommit: () => void;
  readonly onCancel: () => void;
}) {
  return (
    <If when={props.active}>
      <OutsideSentinel kind="edit" name={props.name} inside={props.inside} onOutside={() => props.onCommit()} onEscape={() => props.onCancel()} />
    </If>
  );
}

/**
 * A selection (a cell, rows, blocks, a message): while `active`, a press outside `inside` clears it and goes on to what
 * is under the pointer (pressing another cell selects that one), and Escape clears it.
 */
export function SelectionLayer(props: {
  readonly active: boolean;
  readonly name: string;
  readonly inside: () => ViewRef | undefined;
  readonly onClear: () => void;
}) {
  return (
    <If when={props.active}>
      <OutsideSentinel kind="selection" name={props.name} inside={props.inside} onOutside={() => props.onClear()} onEscape={() => props.onClear()} />
    </If>
  );
}

/**
 * A drawer or side panel laid out beside the page (not over it): while `active`, Escape closes it when it is the top
 * layer; presses go on to the page and to the layers under it, since its toggle usually sits outside it.
 */
export function PaneLayer(props: { readonly active: boolean; readonly name: string; readonly onClose: () => void }) {
  return (
    <If when={props.active}>
      <OutsideSentinel kind="pane" name={props.name} inside={() => undefined} onOutside={undefined} onEscape={() => props.onClose()} />
    </If>
  );
}

/**
 * The transparent shield under an open floating layer: it takes the press that dismisses the layer so the press does
 * not reach what is underneath. Mount it before the layer's own overlay so the layer stays above it.
 */
function Backdrop(props: { readonly testID?: string | undefined; readonly onPress: () => void; readonly onEscape?: (() => void) | undefined }) {
  return (
    <Overlay class="absolute inset-0" onCancel={props.onEscape}>
      <View testID={props.testID} focusable={false} accessible={false} class="flex-1" onPress={() => props.onPress()} />
    </Overlay>
  );
}

/**
 * Registers an open floating layer whose popup the platform draws (`Popover`, `Menu`): the backdrop swallows the press
 * outside and dismisses it; Escape stays the popup's own. Render it right before the popup's component.
 */
export function FloatingLayer(props: { readonly name: string; readonly onDismiss: () => void }) {
  // Raise the hosted workbench above any native GPUI/WebView slot while a Popover/Menu is open.
  useModalOverlay(() => true);
  const handle = useLayer({
    kind: "floating",
    name: untracked(() => props.name),
    outside: () => props.onDismiss(),
    escape: () => props.onDismiss(),
  });
  return <Backdrop testID={`layer-backdrop-${props.name}`} onPress={() => handle.pressOutside()} />;
}

/**
 * A floating panel the app draws itself (a slash menu, a mention list, a filter panel), placed against `anchor`:
 * while `open`, a press outside it closes it and is swallowed, and Escape closes it.
 */
export function FloatingPanel(props: {
  readonly open: boolean;
  readonly name: string;
  readonly anchor: () => ViewRef | undefined;
  readonly placement?: "top" | "bottom" | "left" | "right" | undefined;
  readonly align?: "start" | "center" | "end" | undefined;
  readonly offset?: number | undefined;
  readonly onClose: () => void;
  readonly children: JSX.Element;
}) {
  return (
    <If when={props.open}>
      <FloatingPanelBody {...props} />
    </If>
  );
}

function FloatingPanelBody(props: {
  readonly name: string;
  readonly anchor: () => ViewRef | undefined;
  readonly placement?: "top" | "bottom" | "left" | "right" | undefined;
  readonly align?: "start" | "center" | "end" | undefined;
  readonly offset?: number | undefined;
  readonly onClose: () => void;
  readonly children: JSX.Element;
}) {
  useModalOverlay(() => true);
  const handle = useLayer({ kind: "floating", name: untracked(() => props.name), outside: () => props.onClose(), escape: () => props.onClose() });
  return (
    <Overlay class="absolute inset-0" onCancel={() => handle.escape()}>
      <View testID={`layer-backdrop-${props.name}`} focusable={false} accessible={false} class="flex-1" onPress={() => handle.pressOutside()} />
      <Overlay anchor={props.anchor() ?? null} placement={props.placement ?? "bottom"} align={props.align ?? "start"} offset={props.offset ?? 4} margin={8}>
        {props.children}
      </Overlay>
    </Overlay>
  );
}

export type OpenChange = { open: boolean; reason: OpenChangeReason };

/** Open state of a popup that may be controlled (`open`) or not (`defaultOpen`), told to the app through `onOpenChange`. */
export function useOpenState(given: {
  /** The controlled value; `undefined` leaves the state to the popup. */
  readonly open: () => boolean | undefined;
  readonly defaultOpen: () => boolean | undefined;
  readonly onOpenChange: (e: OpenChange) => void;
}) {
  const local = signal(untracked(() => given.defaultOpen() ?? false));
  const open = () => given.open() ?? local();
  const change = (e: OpenChange) => {
    local.set(e.open);
    given.onOpenChange(e);
  };
  return { open, change };
}

/**
 * A popup the platform opens and closes itself (`Menu`, `ContextMenu`, `Select`, `Combobox`, `DatePicker`): its open
 * state, and the layer that goes right before it while it is open. The backdrop swallows the press that closes it;
 * a press the popup took itself is spent, so the layer under it does not hear the same press.
 */
export function usePlatformPopup(
  name: () => string,
  given: { readonly open: () => boolean | undefined; readonly defaultOpen: () => boolean | undefined; readonly onOpenChange: (e: OpenChange) => void },
) {
  const state = useOpenState(given);
  const onOpenChange = (e: OpenChange) => {
    if (!e.open && e.reason === "pressOutside") layers.spendPress();
    state.change(e);
  };
  const layer = (
    <If when={state.open()}>
      <FloatingLayer name={name()} onDismiss={() => state.change({ open: false, reason: "pressOutside" })} />
    </If>
  );
  return { open: state.open, onOpenChange, layer };
}
