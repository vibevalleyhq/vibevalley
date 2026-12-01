import { computed, signal, Text, View, type InputRef, type ViewRef } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";

import { Button } from "../../../design/Button";
import { TextInput } from "../../../design/Field";
import { EditSession } from "../../../design/Layer";
import { Bubble } from "../../../design/Tip";
import { createAct } from "../../../infra/act";
import { api } from "../../../infra/api";
import { useQueryClient } from "../../../infra/query";
import { untrack } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";

/** Preview-first wrapping draft title with isomorphic view/edit box model (0px vertical shift). */
export function TodoTitle(props: { value: string; editable: boolean; onCommit: (title: string) => void }) {
  const editing = signal(false);
  let titleTrigger: ViewRef | undefined;
  useVdpNode({ testId: "issue-title-trigger", role: "button", getRef: () => titleTrigger });
  let typed = "";
  const finish = (keep: boolean) => {
    if (!editing()) return;
    editing.set(false);
    const next = typed.replace(/[\r\n]+/gu, " ").trim();
    if (keep && next !== "" && next !== props.value) props.onCommit(next);
  };
  return (
    <If
      when={editing()}
      else={
        <If
          when={props.editable}
          else={
            <View class="-mx-2 w-full rounded-md border border-transparent px-2 py-1">
              <Text role="header" testID="issue-title" class="text-2xl leading-snug font-semibold text-ink">
                {props.value}
              </Text>
            </View>
          }
        >
          <View
            ref={(el) => {
              titleTrigger = el;
            }}
            role="button"
            testID="issue-title-trigger"
            accessibilityLabel={t("web.issue.detail.rename")}
            tooltip={<Bubble text={t("web.issue.detail.rename")} />}
            onPress={() => {
              typed = props.value;
              editing.set(true);
            }}
            class="-mx-2 w-full rounded-md border border-transparent px-2 py-1 hover:border-line hover:bg-hover"
          >
            <Text role="header" testID="issue-title" class="text-2xl leading-snug font-semibold text-ink">
              {props.value || t("web.issue.todo.titleHint")}
            </Text>
          </View>
        </If>
      }
    >
      <TodoTitleInput initial={props.value} onInput={(v) => (typed = v)} onFinish={finish} />
    </If>
  );
}

function TodoTitleInput(props: { initial: string; onInput: (v: string) => void; onFinish: (keep: boolean) => void }) {
  const draft = signal(untrack(() => props.initial));
  let input: InputRef | undefined;
  return (
    <>
      <EditSession active name="todo-title" inside={() => input} onCommit={() => props.onFinish(true)} onCancel={() => props.onFinish(false)} />
      <Input
        ref={(el) => {
          input = el;
        }}
        multiline
        submitBehavior="submit"
        autoFocus
        testID="issue-title-input"
        value={draft()}
        onChange={(e) => {
          const clean = e.value.replace(/[\r\n]+/gu, " ");
          draft.set(clean);
          props.onInput(clean);
        }}
        onSubmit={() => props.onFinish(true)}
        placeholder={t("web.issue.todo.titleHint")}
        accessibilityLabel={t("web.issue.todo.title")}
        class="-mx-2 w-full rounded-md border border-focus bg-page px-2 py-1 text-2xl leading-snug font-semibold text-ink placeholder:text-faint"
      />
    </>
  );
}

export function NewRepoPopoverBody(props: { onClose: () => void; onMade: (name: string) => void }) {
  const queries = useQueryClient();
  const name = signal("");
  const act = createAct();
  const canCreate = computed(() => Boolean(name().trim()) && !act.busy());
  const make = async () => {
    const wanted = name().trim();
    if (!wanted) return;
    const made = await act.run(() => api.repo.create({ name: wanted }));
    if (!made) return;
    await queries.invalidate({ prefix: ["repos"] });
    props.onMade(made.name);
  };
  return (
    <View testID="new-repo-dialog" class="gap-2.5">
      <Text class="text-xs font-semibold text-ink">{t("web.issue.todo.newRepo")}</Text>
      <TextInput
        autoFocus
        value={name()}
        onInput={(v) => name.set(v)}
        onSubmit={() => void make()}
        placeholder={t("web.issue.todo.repoHint")}
        accessibilityLabel={t("web.issue.todo.repoName")}
      />
      <View class="flex-row justify-end gap-1.5">
        <Button size="compact" tone="quiet" onPress={() => props.onClose()}>
          {t("web.issue.never")}
        </Button>
        <Button size="compact" tone="primary" disabled={!canCreate()} onPress={() => void make()}>
          {t("web.issue.todo.create")}
        </Button>
      </View>
    </View>
  );
}
