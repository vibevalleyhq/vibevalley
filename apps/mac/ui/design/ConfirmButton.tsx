import { effect, keymap, signal, Text, untracked, View, type JSX } from "nsh";

import { t } from "@vibevalley/i18n";

import { Button } from "./Button";
import { Dialog } from "./Dialog";
import { Icon } from "./Icon";
import type { IconName } from "./icons";
import { motionClass } from "./motion";
import { Popover } from "./Popover";
import { Bubble } from "./Tip";
import { mix, tone as toneColor } from "./tone";
import { verb } from "./verbs";

/** Danger asks in a dialog with the confirm bottom-right, away from the trigger so a double click cannot fall through; other tones ask in a bubble under the trigger. */
export function ConfirmButton(props: {
  label: string;
  question?: string;
  /** What else goes with it (3 sub-issues lose their parent, 1 attachment, the note); danger only. */
  consequences?: readonly string[];
  confirm?: string;
  tone?: "danger" | "primary";
  icon?: IconName;
  title?: string;
  disabled?: boolean;
  /** The first press's test id; the confirming one's is it with -sure. */
  testid?: string;
  onConfirm: () => unknown;
}) {
  const armed = signal(false);
  const primary = () => props.tone === "primary";
  const danger = () => props.tone === "danger";
  const disabled = () => props.disabled === true;
  const confirm = () => {
    armed.set(false);
    void props.onConfirm();
  };
  return (
    <If
      when={danger()}
      else={
        <BubbleConfirm
          armed={armed()}
          primary={primary()}
          disabled={disabled()}
          question={props.question}
          confirmLabel={props.confirm ?? props.label}
          testid={props.testid}
          onArm={(open) => {
            if (!disabled()) armed.set(open);
          }}
          onConfirm={confirm}
          trigger={
            <ConfirmTrigger
              label={props.label}
              icon={props.icon}
              title={props.title}
              danger={false}
              disabled={disabled()}
              testid={props.testid}
              onPress={undefined}
            />
          }
        />
      }
    >
      <View>
        <ConfirmTrigger
          label={props.label}
          icon={props.icon}
          title={props.title}
          danger
          disabled={disabled()}
          testid={props.testid}
          onPress={() => armed.set(true)}
        />
        <ConfirmDialog
          open={armed()}
          onClose={() => armed.set(false)}
          question={props.question ?? props.label}
          consequences={props.consequences}
          confirm={props.confirm ?? props.label}
          busy={props.disabled}
          testid={props.testid}
          onConfirm={() => props.onConfirm()}
        />
      </View>
    </If>
  );
}

/** For a trigger of your own (a "···" item, an icon): confirming closes it (onClose) and then runs onConfirm. Test ids: `${testid}-dialog`, `${testid}-sure`. */
export function ConfirmDialog(props: {
  open: boolean;
  onClose: () => void;
  question: string;
  consequences?: readonly string[] | undefined;
  confirm: string;
  busy?: boolean | undefined;
  testid?: string | undefined;
  onConfirm: () => unknown;
}) {
  const running = signal(false);
  const isBusy = () => props.busy === true || running();
  return (
    <Dialog
      open={props.open}
      onClose={() => {
        if (!running()) props.onClose();
      }}
      title={props.question}
      testid={props.testid && `${props.testid}-dialog`}
      footer={
        <View class="flex-row items-center justify-end gap-2">
          <Button disabled={isBusy()} onPress={() => props.onClose()}>
            {verb("cancel")}
          </Button>
          <Button
            tone="destructive"
            disabled={isBusy()}
            testID={props.testid && `${props.testid}-sure`}
            onPress={() => {
              if (untracked(running)) return;
              running.set(true);
              void Promise.resolve(props.onConfirm())
                .then(() => {
                  running.set(false);
                  props.onClose();
                })
                .catch(() => {
                  running.set(false);
                });
            }}
          >
            {props.confirm}
          </Button>
        </View>
      }
    >
      <View class="gap-2">
        <If when={(props.consequences?.length ?? 0) > 0}>
          <View class="gap-1">
            <Each of={props.consequences ?? []} key={(line) => line}>
              {(line) => (
                <View class="flex-row items-start gap-2">
                  <View class="mt-2 size-1 shrink-0 rounded-full bg-faint" />
                  <Text class="min-w-0 flex-1 text-sm leading-relaxed text-ink">{line()}</Text>
                </View>
              )}
            </Each>
          </View>
        </If>
        <Text class="text-sm text-muted">{t("web.base.confirm.final")}</Text>
      </View>
    </Dialog>
  );
}

function ConfirmTrigger(props: {
  label: string;
  icon: IconName | undefined;
  title: string | undefined;
  danger: boolean;
  disabled: boolean;
  testid: string | undefined;
  onPress: (() => void) | undefined;
}) {
  return (
    <View
      role="button"
      testID={props.testid}
      accessibilityLabel={props.title}
      tooltip={<If when={props.title}>{(title) => <Bubble text={title()} />}</If>}
      disabled={props.disabled}
      onPress={props.onPress}
      class={[
        `h-7 flex-row items-center justify-center gap-1.5 rounded-md border px-2.5 ${motionClass("transition-transform duration-120 ease-out")}`,
        props.danger ? "bg-page" : "border-line bg-page",
        props.disabled
          ? "opacity-50"
          : `${props.danger ? "" : "hover:border-faint hover:bg-hover"} active:translate-y-px aria-expanded:border-focus focus-visible:outline-2 focus-visible:outline-focus`,
      ].join(" ")}
      style={props.danger ? { borderColor: mix("berry", 0.35) } : undefined}
      hoverStyle={!props.disabled && props.danger ? { borderColor: toneColor("berry"), backgroundColor: toneColor("bad-soft") } : undefined}
    >
      <If when={props.icon}>{(name) => <Icon name={name()} size={14} tone={props.danger ? "berry" : "ink"} />}</If>
      <Text class={`min-w-0 truncate text-sm ${props.danger ? "text-berry" : "text-ink"}`}>{props.label}</Text>
    </View>
  );
}

function BubbleConfirm(props: {
  armed: boolean;
  primary: boolean;
  disabled: boolean;
  question: string | undefined;
  confirmLabel: string;
  testid: string | undefined;
  onArm: (open: boolean) => void;
  onConfirm: () => void;
  trigger: JSX.Element;
}) {
  effect(() => {
    if (props.armed) return keymap.bind("escape", () => props.onArm(false));
  });
  return (
    <Popover
      open={props.armed}
      onOpenChange={(e) => props.onArm(e.open)}
      placement="bottom"
      align="end"
      offset={6}
      popupClass="max-w-80 rounded-lg border bg-elevated px-3 py-2 shadow-float"
      popupStyle={{ borderColor: mix(props.primary ? "accent" : "berry", 0.35) }}
      trigger={props.trigger}
    >
      <If when={props.armed}>
        <View role="group" class="flex-row flex-wrap items-center gap-2">
          <If when={props.question}>
            <Text class={`w-full text-sm leading-snug ${props.primary ? "text-ok-ink" : "text-berry"}`}>{props.question}</Text>
          </If>
          <View class="ml-auto flex-row items-center gap-2">
            <Button size="compact" tone="quiet" onPress={() => props.onArm(false)}>
              {verb("cancel")}
            </Button>
            <Button
              size="compact"
              tone={props.primary ? "primary" : "danger"}
              disabled={props.disabled}
              testID={props.testid && `${props.testid}-sure`}
              onPress={props.onConfirm}
            >
              {props.confirmLabel}
            </Button>
          </View>
        </View>
      </If>
    </Popover>
  );
}
