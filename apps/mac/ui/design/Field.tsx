import { computed, signal, Text, View, type InputRef, type JSX, type ViewRef } from "nsh";
import { Input, Select as Base } from "nsh/base";

import { t } from "@vibevalley/i18n";

import { useDesignProbe } from "./host";
import { Icon } from "./Icon";
import { EditSession, usePlatformPopup } from "./Layer";
import { motionClass, popupTransition } from "./motion";
import { Bubble, Hint } from "./Tip";
import { mix } from "./tone";

const box = "rounded-md border border-line bg-page px-2.5 py-1.5 text-ink placeholder:text-faint";

type ControlAppearance = {
  /** Placement only: margins, grow, a width when `wide` is false. */
  class?: string | undefined;
  /** true (default): as wide as its container; false: the caller's class gives the width. */
  wide?: boolean;
  /** The words' size: sm (default), or lg for a title being renamed. */
  text?: "sm" | "lg";
};

export type TextInputProps = ControlAppearance & {
  value?: string;
  placeholder?: string | undefined;
  onInput?: (value: string) => void;
  onSubmit?: (value: string) => void;
  onKeyPress?: (key: string) => void;
  masked?: boolean;
  autoFocus?: boolean;
  disabled?: boolean;
  testID?: string | undefined;
  accessibilityLabel?: string | undefined;
  onFocus?: () => void;
  onBlur?: () => void;
  /** A field that saves as you leave it: a press outside it while it has the focus commits (as Return does), Escape cancels; both give the focus up. */
  onCommit?: () => void;
  onCancel?: () => void;
  ref?: (node: InputRef) => void;
};

export function TextInput(props: TextInputProps) {
  const focused = signal(false);
  let input: InputRef | undefined;
  const leave = (done: (() => void) | undefined) => {
    done?.();
    input?.blur();
  };
  return (
    <>
      <EditSession
        active={focused() && props.onCommit !== undefined}
        name={props.testID ?? "text-input"}
        inside={() => input}
        onCommit={() => leave(props.onCommit)}
        onCancel={() => leave(props.onCancel)}
      />
      <Input
        testID={props.testID}
        accessibilityLabel={props.accessibilityLabel}
        value={props.value}
        placeholder={props.placeholder}
        masked={props.masked}
        autoFocus={props.autoFocus}
        readonly={props.disabled}
        onChange={(e) => props.onInput?.(e.value)}
        onSubmit={(e) => props.onSubmit?.(e.text)}
        onKeyPress={(e) => props.onKeyPress?.(e.key)}
        onFocus={() => {
          focused.set(true);
          props.onFocus?.();
        }}
        onBlur={() => {
          focused.set(false);
          props.onBlur?.();
        }}
        ref={(node) => {
          input = node;
          props.ref?.(node);
        }}
        class={[
          box,
          props.disabled === true ? "bg-side opacity-50" : "hover:border-faint focus:border-focus",
          props.wide !== false ? "w-full" : "",
          props.text === "lg" ? "text-lg font-semibold" : "text-sm",
          "h-8",
          props.class ?? "",
        ].join(" ")}
      />
    </>
  );
}

/** `submit`: Return sends (onSubmit), Shift+Return breaks the line, as VibeValley's boxes that send on Enter. */
export function TextArea(props: TextInputProps & { rows?: number; submit?: boolean }) {
  return (
    <Input
      multiline
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel}
      value={props.value}
      placeholder={props.placeholder}
      autoFocus={props.autoFocus}
      readonly={props.disabled}
      onChange={(e) => props.onInput?.(e.value)}
      onKeyPress={(e) => props.onKeyPress?.(e.key)}
      submitBehavior={props.submit === true ? "submit" : "newline"}
      onSubmit={(e) => props.onSubmit?.(e.text)}
      onFocus={props.onFocus}
      onBlur={props.onBlur}
      ref={props.ref}
      style={{ minHeight: (props.rows ?? 3) * 20 + 14 }}
      class={[
        box,
        props.disabled === true ? "bg-side opacity-50" : "hover:border-faint focus:border-focus",
        props.wide !== false ? "w-full" : "",
        props.text === "lg" ? "text-lg font-semibold" : "text-sm",
        props.class ?? "",
      ].join(" ")}
    />
  );
}

export function SearchField(props: {
  value: string;
  onInput: (value: string) => void;
  onSubmit?: (() => void) | undefined;
  onKeyPress?: ((key: string) => void) | undefined;
  /** The field took or lost the keyboard focus: bind keys of your own (↑↓ through results) only while it has it. */
  onFocusChange?: ((focused: boolean) => void) | undefined;
  autoFocus?: boolean | undefined;
  placeholder?: string | undefined;
  label: string;
  testid?: string | undefined;
  clearTestid?: string | undefined;
  clearLabel?: string | undefined;
  /** No frame until hovered or focused: for a search among a toolbar's frameless controls. */
  quiet?: boolean | undefined;
  class?: string | undefined;
}) {
  const clearLabel = () => props.clearLabel ?? t("web.issue.page.clear");
  return (
    <View
      class={`h-7 flex-row items-center gap-1.5 rounded-md border px-2 focus-within:border-focus ${
        props.quiet === true ? "border-transparent bg-transparent hover:bg-hover focus-within:bg-page" : "border-line bg-page hover:border-faint"
      } ${props.class ?? ""}`}
    >
      <Icon name="search" size={14} tone="faint" />
      <Input
        testID={props.testid}
        accessibilityLabel={props.label}
        placeholder={props.placeholder}
        autoFocus={props.autoFocus}
        value={props.value}
        submitBehavior={props.onSubmit ? "submit" : undefined}
        onChange={(e) => props.onInput(e.value)}
        onKeyPress={(e) => props.onKeyPress?.(e.key)}
        onFocus={() => props.onFocusChange?.(true)}
        onBlur={() => props.onFocusChange?.(false)}
        onSubmit={() => props.onSubmit?.()}
        class="min-w-0 flex-1 bg-transparent text-sm text-ink placeholder:text-faint"
      />
      <If when={props.value.length > 0}>
        <View
          role="button"
          testID={props.clearTestid}
          accessibilityLabel={clearLabel()}
          tooltip={<Bubble text={clearLabel()} />}
          onPress={() => props.onInput("")}
          class="size-4.5 shrink-0 items-center justify-center rounded-sm hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
        >
          <Icon name="close" size={10} tone="muted" />
        </View>
      </If>
    </View>
  );
}

/** A label over its control; what it means is behind an info icon beside the label. */
export function Field(props: { label: string; hint?: string | undefined; children: JSX.Element }) {
  return (
    <View class="gap-1">
      <View class="min-h-4 flex-row items-center gap-1.5">
        <Text class="text-xs font-medium text-muted">{props.label}</Text>
        <If when={props.hint}>{(hint) => <Hint text={hint()} />}</If>
      </View>
      {props.children}
    </View>
  );
}

/** value "" is the placeholder, and choosing it is choosing none (a placeholder needs a value type that holds ""). */
export function Select<V extends string>(props: {
  value: V;
  onChange: (v: V) => void;
  options: readonly { value: V; label: string; disabled?: boolean | undefined; group?: string | undefined }[];
  placeholder?: ("" extends V ? string : never) | undefined;
  label: string;
  /** Placement only: width, margins. */
  class?: string | undefined;
  testid?: string | undefined;
  quiet?: boolean;
  /** A filter that narrows: tinted while a value other than "" is chosen. */
  filter?: boolean;
  /** control: 28px, for a toolbar row; field (default): 32px, beside inputs. */
  size?: "control" | "field";
  /** The words' size: sm (default), or xs in a dense row. */
  text?: "sm" | "xs";
  disabled?: boolean | undefined;
  /** A choice on its way to the server (shown already) or refused (the value is the server's again). */
  state?: "pending" | "failed" | undefined;
  searchable?: boolean | undefined;
  searchPlaceholder?: string | undefined;
  emptyText?: string | undefined;
  popupClass?: string | undefined;
  itemClass?: string | undefined;
  renderOption?:
    | ((entry: { readonly value: string; readonly title: string; readonly disabled: boolean; readonly group?: string | undefined }) => JSX.Element)
    | undefined;
  renderValue?: ((item: { readonly value: () => V; readonly label: () => string }) => JSX.Element) | undefined;
  /** Open (controlled) with `onOpenChange`; left out, the select keeps its own. */
  open?: boolean | undefined;
  onOpenChange?: ((open: boolean) => void) | undefined;
}) {
  const all = computed(() => [
    ...(props.placeholder !== undefined ? [{ value: "", label: props.placeholder, disabled: false, group: undefined }] : []),
    ...props.options,
  ]);
  const offered = (v: string): v is V => all().some((o) => o.value === v);
  const shown = computed(() => all().find((o) => o.value === props.value)?.label ?? props.placeholder ?? "");
  const tinted = computed(() => props.filter === true && props.value !== "");
  const selectItems = computed(() =>
    all().map((o) => ({
      value: o.value,
      title: o.label,
      disabled: o.disabled === true,
      ...(o.group !== undefined ? { group: o.group } : {}),
    })),
  );
  const disabled = () => props.disabled === true;
  const textClass = () => (props.text === "xs" ? "text-xs" : "text-sm");
  const triggerSurface = () => {
    if (props.state === "failed") return "border-berry bg-bad-soft";
    if (props.state === "pending" || tinted()) return "";
    if (props.quiet === true) {
      return disabled() ? "border-transparent bg-transparent" : "border-transparent bg-transparent hover:border-line hover:bg-page aria-expanded:bg-page";
    }
    return disabled() ? "border-line bg-page" : "border-line bg-page hover:border-faint hover:bg-hover aria-expanded:bg-page";
  };
  const triggerStyle = () => {
    if (props.state === "pending") return { borderColor: mix("wheat", 0.55), backgroundColor: mix("wheat", 0.1) };
    if (props.state !== "failed" && tinted()) return { borderColor: mix("accent", 0.45), backgroundColor: mix("accent", 0.1) };
    return undefined;
  };
  const labelColor = () => {
    if (props.value === "") return "text-faint";
    if (props.state === "failed") return "text-berry";
    if (props.state === "pending") return "text-warn-ink";
    if (tinted()) return "font-medium text-ok-ink";
    return "text-ink";
  };
  let selectTrigger: ViewRef | undefined;
  useDesignProbe(
    () => (props.testid ? `${props.testid}-trigger` : undefined),
    () => ({ role: "button", getRef: () => selectTrigger }),
  );
  const popup = usePlatformPopup(() => "select", { open: () => props.open, defaultOpen: () => undefined, onOpenChange: (e) => props.onOpenChange?.(e.open) });
  return (
    <>
      {popup.layer}
      <Base
        open={popup.open()}
        onOpenChange={popup.onOpenChange}
        testID={props.testid}
        accessibilityLabel={props.label}
        value={props.value}
        disabled={props.disabled}
        items={selectItems()}
        searchable={props.searchable}
        searchPlaceholder={props.searchPlaceholder ?? (props.searchable === true ? t("web.shell.palette.mode.search") : undefined)}
        searchAccessibilityLabel={props.searchPlaceholder ?? props.label}
        searchTestID={props.testid ? `${props.testid}-search` : undefined}
        searchClass="mb-1 h-7 rounded-md border border-line bg-page px-2 text-xs text-ink placeholder:text-faint hover:border-faint focus:border-focus"
        groupClass="px-2 pt-1.5 pb-0.5 text-2xs font-semibold text-faint"
        empty={
          <If when={props.emptyText ?? (props.searchable === true ? t("web.base.table.empty") : undefined)}>
            {(msg) => (
              <View class="items-center px-2 py-3">
                <Text class="text-xs text-muted">{msg()}</Text>
              </View>
            )}
          </If>
        }
        onChange={(e) => {
          const v = e.value ?? "";
          if (offered(v)) props.onChange(v);
        }}
        cover={false}
        placement="bottom"
        offset={4}
        align="start"
        popupClass={`min-w-40 max-h-72 rounded-lg border border-line-strong bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")} ${props.popupClass ?? ""}`}
        popupStartingClass={popupTransition("opacity-0 scale-95")}
        popupEndingClass={popupTransition("opacity-0 scale-95")}
        listClass="gap-0.5"
        itemClass={
          props.itemClass ??
          "group min-h-7 flex-row items-center gap-2 rounded-md px-2 py-1 focus:bg-hover hover:bg-hover selected:bg-selected disabled:opacity-50"
        }
        renderItem={(entry) => (
          <View class="min-w-0 flex-1 flex-row items-center gap-2">
            <If
              when={props.renderOption !== undefined}
              else={<Text class={`min-w-0 flex-1 truncate ${textClass()} text-ink group-selected:font-medium group-disabled:text-faint`}>{entry.title}</Text>}
            >
              <View class="min-w-0 flex-1">
                {props.renderOption?.({ value: entry.value, title: entry.title, disabled: entry.disabled, group: entry.group ?? undefined })}
              </View>
            </If>
            <View class="size-3.5 shrink-0 items-center justify-center opacity-0 group-selected:opacity-100">
              <Icon name="ticked" size={12} tone="accent" />
            </View>
          </View>
        )}
        class={props.class}
        trigger={
          <View
            ref={(el) => {
              selectTrigger = el;
            }}
            testID={props.testid ? `${props.testid}-trigger` : undefined}
            accessibilityState={{ busy: props.state === "pending", invalid: props.state === "failed" }}
            class={[
              "min-w-0 flex-row items-center gap-1.5 rounded-md border",
              props.size === "control" ? "h-7 px-2" : "h-8 px-2.5",
              triggerSurface(),
              disabled() ? "opacity-50" : "aria-expanded:border-focus focus-visible:outline-2 focus-visible:outline-focus",
            ].join(" ")}
            style={triggerStyle()}
          >
            <If when={props.renderValue !== undefined} else={<Text class={`min-w-0 flex-1 truncate ${textClass()} ${labelColor()}`}>{shown()}</Text>}>
              <View class="min-w-0 flex-1">{props.renderValue?.({ value: () => props.value, label: shown })}</View>
            </If>
            <If when={props.state === "pending"}>
              <Icon name="wait" size={12} tone="warn-ink" />
            </If>
            <If when={props.state === "failed"}>
              <Icon name="cross" size={12} />
            </If>
            <Icon name="choose" size={12} tone={props.state === "failed" ? "berry" : tinted() ? "ok-ink" : "muted"} />
          </View>
        }
      />
    </>
  );
}
