import { Clipboard, effect, signal } from "nsh";

import { t } from "@vibevalley/i18n";

import { Button } from "./Button";
import { IconButton } from "./IconButton";
import { toast } from "./toasts";

export interface UseCopyOptions {
  readonly durationMs?: number;
  readonly toast?: string | boolean;
  readonly onCopied?: () => void;
}

function notifyCopied(options?: UseCopyOptions): void {
  options?.onCopied?.();
  if (options?.toast === true) toast(t("web.base.rich.copied"));
  else if (typeof options?.toast === "string") toast(options.toast);
}

function createCopyTimer(): (fn: () => void, ms: number) => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  effect(() => () => clearTimeout(timer));
  return (fn, ms) => {
    clearTimeout(timer);
    timer = setTimeout(fn, ms);
  };
}

/** Shared clipboard write + timed `copied()` feedback state (with optional toast). */
export function useCopy(options?: UseCopyOptions) {
  const copied = signal(false);
  const schedule = createCopyTimer();
  const ms = options?.durationMs ?? 1500;
  const copy = (text: string) => {
    void Clipboard.writeText(text).then(
      () => {
        copied.set(true);
        notifyCopied(options);
        schedule(() => copied.set(false), ms);
      },
      () => undefined,
    );
  };
  return { copied, copy, reset: () => copied.set(false) };
}

/** Shared clipboard write + timed `copied()` slot key (for components with multiple copy targets). */
export function useCopySlot<K>(options?: UseCopyOptions) {
  const copied = signal<K | undefined>(undefined);
  const schedule = createCopyTimer();
  const ms = options?.durationMs ?? 1500;
  const copy = (slot: K, text: string) => {
    void Clipboard.writeText(text).then(
      () => {
        copied.set(slot);
        notifyCopied(options);
        schedule(() => copied.set(undefined), ms);
      },
      () => undefined,
    );
  };
  return { copied, copy, reset: () => copied.set(undefined) };
}

export function CopyButton(props: { readonly text: string; readonly label?: string | undefined; readonly testID?: string | undefined }) {
  const { copied, copy } = useCopy();
  return (
    <If
      when={props.label !== undefined}
      else={
        <IconButton
          icon={copied() ? "check" : "copy"}
          size={14}
          label={copied() ? t("web.devtools.actions.copied") : t("web.devtools.actions.copy")}
          testid={props.testID}
          onClick={() => copy(props.text)}
        />
      }
    >
      <Button size="compact" tone="quiet" icon={copied() ? "check" : "copy"} testID={props.testID} onPress={() => copy(props.text)}>
        {copied() ? t("web.devtools.actions.copied") : (props.label ?? "")}
      </Button>
    </If>
  );
}
