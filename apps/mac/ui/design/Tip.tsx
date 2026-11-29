import { signal, Text, View, type JSX } from "nsh";
import { Tooltip, type Placement } from "nsh/base";

import { Icon } from "./Icon";
import type { IconName } from "./icons";
import { motionClass, popupTransition } from "./motion";
import { mix } from "./tone";

/**
 * Every tooltip waits this long under a resting pointer; moving on to a neighbour within 300 ms shows its tooltip at once (nsh's Tooltip does that).
 * Tooltip rules (#232):
 * - A button that shows its words gets no tooltip saying the same words (lint: vibevalley/tooltip-repeats-label);
 *   an icon-only button gets one, naming it and its shortcut (lint: vibevalley/icon-button-needs-tooltip).
 * - What the user needs (a date, a full title) is shown, not hidden in a tooltip; tooltips add, they do not carry.
 * - A control revealed on hover is a secondary action on a row; a frequent one stays visible but faint. Every hover-only
 *   control also has a keyboard path or a context-menu entry (audit: hover-reveal-needs-focus in scripts/audit/ui-tokens.ts).
 */
export const TOOLTIP_DELAY_MS = 500;

const held = signal(false);

/** Hold every tooltip back while a drag runs (a splitter, a card, a scrubber): passing over buttons then is not asking about them. */
export function holdTooltips(on: boolean) {
  held.set(on);
}

export function Bubble(props: { text: string; placement?: Placement | undefined }) {
  return (
    <Tooltip
      delay={TOOLTIP_DELAY_MS}
      disabled={held()}
      offset={6}
      margin={8}
      placement={props.placement}
      class={`max-w-72 rounded-md border bg-ink px-2.5 py-1.5 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`}
      style={{ borderColor: mix("page", 0.14) }}
      startingClass={popupTransition("opacity-0")}
      endingClass={popupTransition("opacity-0")}
    >
      <Text class="min-w-0 text-xs leading-snug text-page">{props.text}</Text>
    </Tooltip>
  );
}

export function Tip(props: { text: string; placement?: Placement | undefined; children: JSX.Element }) {
  return <View tooltip={<Bubble text={props.text} placement={props.placement} />}>{props.children}</View>;
}

/** An info icon that says `text` on hover or focus; it describes, it does not label (a field's label stays its own). */
/** icon: info for what a thing is; another for a fact of another kind beside it (where the settings are kept). */
export function Hint(props: { text: string; icon?: IconName; placement?: Placement | undefined }) {
  return (
    <View
      focusable
      accessibilityLabel={props.text}
      tooltip={<Bubble text={props.text} placement={props.placement} />}
      // A form of ten fields should not read as ten marks: help stays out of the way.
      class={`size-4 shrink-0 items-center justify-center rounded-sm opacity-60 ${motionClass("transition-opacity duration-120 ease-out")} hover:bg-hover hover:opacity-100 focus:bg-hover focus:opacity-100`}
    >
      <Icon name={props.icon ?? "info"} size={12} tone="faint" />
    </View>
  );
}
