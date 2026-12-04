import { signal, Text, View, type JSX } from "nsh";

import { t } from "@vibevalley/i18n";

import { Button } from "../../../../design/Button";
import { TextInput } from "../../../../design/Field";
import { Icon } from "../../../../design/Icon";
import { motionClass } from "../../../../design/motion";
import { Bubble } from "../../../../design/Tip";
import { mix } from "../../../../design/tone";
import { verb } from "../../../../design/verbs";
import { createAct } from "../../../../infra/act";
import { createEffect, createMemo } from "../../../../infra/solid";
import type { MarkWrong } from "./model";

/** `row` gets the width the button needs while it shows, so the row can make room and ellipsize instead of being covered. */
export function Markable(props: {
  step: number;
  send: MarkWrong;
  file?: string | undefined;
  onMarked: (file: string) => void;
  row: (reserve: () => number) => JSX.Element;
}) {
  const writing = signal(false);
  const over = signal(false);
  const focused = signal(false);
  const buttonWidth = signal(0);
  const reserve = () => (!props.file && !writing() && (over() || focused()) ? buttonWidth() : 0);
  const act = createAct();
  const busy = act.busy;
  const want = signal("");
  createEffect(
    () => props.step,
    () => {
      writing.set(false);
      over.set(false);
      focused.set(false);
      want.set("");
    },
    { defer: true },
  );
  const canSubmit = createMemo(() => !busy() && Boolean(want().trim()));
  const submit = async () => {
    const w = want().trim();
    if (!w || busy()) return;
    const step = props.step;
    const send = props.send;
    const got = await act.run(() => send(step, w));
    if (!got) return;
    writing.set(false);
    props.onMarked(got.file);
  };
  return (
    <View testID="round" onMouseEnter={() => over.set(true)} onMouseLeave={() => over.set(false)}>
      {props.row(reserve)}
      <If when={!props.file && !writing()}>
        <View
          role="button"
          testID="mark-wrong"
          onPress={() => writing.set(true)}
          onFocus={() => focused.set(true)}
          onBlur={() => focused.set(false)}
          onLayout={(e) => buttonWidth.set(e.bounds.size.width)}
          class={`absolute top-1 right-20 flex-row items-center gap-1 rounded-md border border-line bg-page px-2 py-0.5 shadow-raise ${motionClass("transition-transform duration-120 ease-out")} focus-visible:outline-2 focus-visible:outline-focus hover:bg-hover active:translate-y-px`}
          style={{ opacity: over() ? 1 : 0 }}
          focusStyle={{ opacity: 1 }}
        >
          <Icon name="bug" size={12} tone="berry" />
          <Text class="text-xs font-medium text-ink">{t("web.session.trajectory.wrong")}</Text>
        </View>
      </If>
      <If when={props.file}>
        <View
          testID="marked"
          tooltip={<Bubble text={props.file ?? ""} />}
          class="mx-3 my-1.5 ml-8 flex-row items-center gap-1.5 rounded-md border px-2.5 py-1.5"
          style={{ backgroundColor: mix("bad-soft", 0.85), borderColor: mix("berry", 0.25) }}
        >
          <Icon name="bug" size={12} tone="berry" />
          <Text class="text-xs font-medium text-berry">{t("web.session.trajectory.marked")}</Text>
        </View>
      </If>
      <If when={writing()}>
        <View class="mx-3 my-1.5 ml-8 flex-row items-center gap-1.5">
          <TextInput
            autoFocus
            testID="mark-want"
            accessibilityLabel={t("web.session.trajectory.want")}
            disabled={busy()}
            placeholder={t("web.session.trajectory.wantHint")}
            value={want()}
            onInput={(v) => want.set(v)}
            onSubmit={() => void submit()}
            class="flex-1"
          />
          <Button tone="primary" testID="mark-submit" disabled={!canSubmit()} onPress={() => void submit()}>
            {t("web.base.write")}
          </Button>
          <Button tone="quiet" disabled={busy()} onPress={() => writing.set(false)}>
            {verb("cancel")}
          </Button>
        </View>
      </If>
    </View>
  );
}
