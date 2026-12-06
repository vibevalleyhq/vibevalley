import { effect, keymap, Scroll, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Button } from "../../design/Button";
import { TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { mix } from "../../design/tone";
import type { VvDiagramPressEvent, VvGenUiActionEvent } from "../../infra/rich";
import type { SessionPermissionRequest } from "../chatSession";
import { ChatMarkdown, onKeyChange } from "./ChatPrimitives";

/** A plan the agent proposes in plan mode: approving it leaves plan mode, "keep planning" sends the words back. */
export function PlanCard(props: {
  readonly permission: SessionPermissionRequest;
  readonly plan: string;
  readonly busy: boolean;
  readonly isPrimary?: boolean | undefined;
  readonly baseDir?: string | undefined;
  readonly issueRevision?: number | undefined;
  readonly onDiagramPress?: ((ev: VvDiagramPressEvent) => void) | undefined;
  readonly onGenUiAction?: ((ev: VvGenUiActionEvent) => void) | undefined;
  readonly onApprove: () => void;
  readonly onKeepPlanning: (message: string) => void;
}) {
  const words = signal("");
  onKeyChange(
    () => props.permission.requestId,
    () => words.set(""),
  );
  const keep = () => props.onKeepPlanning(words().trim());

  effect(() => {
    if (props.isPrimary === false || props.busy) return;
    return keymap.bind(
      {
        y: () => props.onApprove(),
        "cmd+enter": () => props.onApprove(),
        escape: () => keep(),
      },
      { when: "notEditing" },
    );
  });

  return (
    <View
      testID={`chat-plan-${props.permission.requestId}`}
      class="gap-2.5 rounded-lg border border-line bg-elevated p-3 shadow-raise"
      style={{ borderColor: mix("wheat", 0.55) }}
    >
      <View class="flex-row items-center gap-2">
        <View class="h-5 flex-row items-center gap-1 rounded-sm bg-warn-soft px-2">
          <Icon name="log" size={12} tone="warn-ink" />
          <Text class="text-2xs font-semibold text-warn-ink">{t("web.shell.chat.planBadge")}</Text>
        </View>
        <Text class="min-w-0 flex-1 truncate text-xs text-muted">{props.permission.summary}</Text>
      </View>
      <Scroll testID={`chat-plan-body-${props.permission.requestId}`} class="max-h-96" contentClass="px-1">
        <ChatMarkdown
          text={props.plan}
          baseDir={props.baseDir}
          issueRevision={props.issueRevision}
          onDiagramPress={props.onDiagramPress}
          onGenUiAction={props.onGenUiAction}
        />
      </Scroll>
      <View class="flex-row items-center gap-2">
        <TextInput
          testID={`chat-plan-words-${props.permission.requestId}`}
          value={words()}
          onInput={(v) => words.set(v)}
          onSubmit={keep}
          placeholder={t("web.shell.chat.planKeepPlaceholder")}
          accessibilityLabel={t("web.shell.chat.planKeepPlaceholder")}
          class="min-w-0 flex-1"
          wide={false}
        />
        <Button testID={`chat-plan-keep-${props.permission.requestId}`} disabled={props.busy} onPress={keep}>
          {t("web.shell.chat.planKeep")}
        </Button>
        <Button tone="primary" testID={`chat-plan-approve-${props.permission.requestId}`} disabled={props.busy} onPress={props.onApprove}>
          <Text class="text-sm text-page">{t("web.shell.chat.planApprove")}</Text>
          <Text class="font-mono text-2xs text-page opacity-75">Y</Text>
        </Button>
      </View>
    </View>
  );
}
