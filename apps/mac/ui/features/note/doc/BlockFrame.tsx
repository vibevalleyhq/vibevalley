import { Text, View, type JSX, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";

import { useDesignProbe } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import type { IconName } from "../../../design/icons";
import { Popover } from "../../../design/Popover";
import { Bubble } from "../../../design/Tip";

/** Why the content could not be drawn; the frame shows it in place of the content. */
export interface BlockFrameFault {
  readonly title: string;
  readonly detail?: string | undefined;
}

/**
 * The one shell of blocks that draw a source (diagram, SVG stage, widget, sandbox preview): a single hairline, a head
 * row (icon, title, source tag, actions shown on hover or focus) and the content. A fault or an empty source replaces
 * the content inside the same frame instead of nesting a second card.
 *
 * `actions` and `faultActions` are JSX slots read once each: a slot read twice would build its elements twice.
 */
export function BlockFrame(props: {
  readonly testID: string;
  /** Left out by error-boundary fallbacks: an icon is drawn by the native module whose fault they report. */
  readonly icon?: IconName | undefined;
  readonly title: string;
  readonly source?: string | undefined;
  readonly headerPressTestID?: string | undefined;
  readonly onHeaderPress?: (() => void) | undefined;
  readonly headerMeta?: JSX.Element | undefined;
  readonly actions?: JSX.Element | undefined;
  readonly fault?: BlockFrameFault | undefined;
  readonly faultTestID?: string | undefined;
  readonly faultActions?: JSX.Element | undefined;
  readonly empty?: string | undefined;
  /** Content runs to the frame's edges (a WebView, an image): no inner padding. */
  readonly flush?: boolean | undefined;
  readonly children?: JSX.Element;
}) {
  let frameRef: ViewRef | undefined;
  const probed = useDesignProbe(
    () => props.testID,
    () => ({
      role: "figure",
      text: () => props.title,
      getRef: () => frameRef,
    }),
  );
  return (
    <View
      ref={
        probed
          ? (el) => {
              frameRef = el;
            }
          : undefined
      }
      testID={props.testID}
      class="group relative min-w-0 overflow-hidden rounded-lg border border-line"
    >
      <View class="min-h-8 min-w-0 flex-row items-center gap-2 px-3 py-1">
        <If
          when={props.onHeaderPress}
          else={
            <>
              <If when={props.icon}>{(name) => <Icon name={name()} size={14} tone="muted" />}</If>
              <Text class="min-w-0 shrink truncate text-xs font-medium text-ink">{props.title}</Text>
            </>
          }
        >
          {(onPress) => (
            <View
              role="button"
              testID={props.headerPressTestID}
              onPress={() => onPress()()}
              class="min-w-0 shrink flex-row items-center gap-2 rounded-sm hover:opacity-80"
            >
              <If when={props.icon}>{(name) => <Icon name={name()} size={14} tone="accent" />}</If>
              <Text class="min-w-0 shrink truncate text-xs font-medium text-ink">{props.title}</Text>
            </View>
          )}
        </If>
        <If when={props.source}>{(source) => <Text class="min-w-0 shrink truncate font-mono text-2xs text-faint">{source()}</Text>}</If>
        {props.headerMeta}
      </View>
      <View class="absolute top-0.5 right-1.5 z-10 flex-row items-center gap-0.5 rounded-md bg-page pl-1 opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-within:opacity-100">
        {props.actions}
      </View>
      <If
        when={props.fault}
        else={
          <If when={props.empty} else={<View class={props.flush === true ? "min-w-0" : "min-w-0 px-3 pt-0.5 pb-3"}>{props.children}</View>}>
            {(empty) => (
              <View testID={`${props.testID}-empty`} class="min-w-0 items-center px-3 py-6">
                <Text class="text-center text-xs text-faint">{empty()}</Text>
              </View>
            )}
          </If>
        }
      >
        {(fault) => (
          <View testID={props.faultTestID ?? `${props.testID}-fault`} class="min-w-0 gap-1.5 px-3 pt-1 pb-3">
            <View class="min-w-0 flex-row items-center gap-2">
              <View class="mx-1 size-1.5 shrink-0 rounded-full bg-berry" />
              <Text class="min-w-0 flex-1 text-xs font-medium text-ink">{fault().title}</Text>
            </View>
            <If when={fault().detail}>{(detail) => <Text class="pl-4.5 font-mono text-2xs text-berry">{detail()}</Text>}</If>
            <View class="flex-row flex-wrap items-center gap-1.5 pl-4.5">{props.faultActions}</View>
          </View>
        )}
      </If>
    </View>
  );
}

export function BlockEditPopover(props: {
  readonly open: boolean;
  readonly onOpenChange: (open: boolean) => void;
  readonly testID: string;
  readonly label?: string | undefined;
  readonly icon?: "edit" | "filter" | undefined;
  readonly framedTrigger?: boolean | undefined;
  readonly popupClass?: string | undefined;
  readonly children: JSX.Element;
}) {
  const label = () => props.label ?? t("web.note.doc.blockEdit");
  return (
    <Popover
      open={props.open}
      onOpenChange={(e) => props.onOpenChange(e.open)}
      placement="bottom"
      align="end"
      offset={6}
      popupClass={props.popupClass ?? "w-80 gap-2 rounded-lg border border-line bg-elevated p-3 shadow-float"}
      trigger={
        <View
          role="button"
          testID={props.testID}
          accessibilityLabel={label()}
          tooltip={<Bubble text={label()} />}
          class={
            props.framedTrigger === true
              ? "rounded-md border border-line bg-elevated p-1 shadow-float hover:bg-hover"
              : "rounded-xs border border-transparent p-1 hover:bg-hover"
          }
        >
          <Icon name={props.icon ?? "edit"} size={13} tone="muted" />
        </View>
      }
    >
      {props.children}
    </Popover>
  );
}
