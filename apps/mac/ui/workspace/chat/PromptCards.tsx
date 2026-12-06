import { computed, effect, keymap, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Button } from "../../design/Button";
import { TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { mix } from "../../design/tone";
import { coreBridge } from "../../infra/rich";
import type { InteractionAnswer, SessionInteractionRequest, SessionPermissionDecision, SessionPermissionRequest } from "../chatSession";
import { classifyPermissionRisk, formatPermissionScope } from "./chatHelpers";
import { onKeyChange } from "./ChatPrimitives";
import { PermissionPreview } from "./ToolPreviews";

export function InteractionCard(props: {
  interaction: SessionInteractionRequest;
  busy: boolean;
  isPrimary?: boolean | undefined;
  onRespond: (decision: InteractionAnswer) => void;
}) {
  const multi = () => props.interaction.multiSelect === true;
  const defaultPicked = () => (props.interaction.multiSelect === true ? new Set<string>() : new Set(props.interaction.options.slice(0, 1).map((o) => o.id)));
  const picked = signal<ReadonlySet<string>>(untracked(defaultPicked));
  const custom = signal("");
  onKeyChange(
    () => props.interaction.requestId,
    () => {
      picked.set(defaultPicked());
      custom.set("");
    },
  );
  const canConfirm = () => custom().trim().length > 0 || picked().size > 0;
  const toggle = (id: string) => {
    if (!multi()) {
      picked.set(new Set([id]));
      return;
    }
    const next = new Set(picked());
    if (next.has(id)) next.delete(id);
    else next.add(id);
    picked.set(next);
  };
  const submit = () => {
    const trimmed = custom().trim();
    if (trimmed.length > 0) {
      props.onRespond({ kind: "custom", text: trimmed });
      return;
    }
    // In option order, as the question listed them.
    const ids = props.interaction.options.map((o) => o.id).filter((id) => picked().has(id));
    if (ids.length === 0) return;
    if (multi()) props.onRespond({ kind: "selectMany", optionIds: ids });
    else props.onRespond({ kind: "select", optionId: ids[0] ?? "" });
  };

  effect(() => {
    if (props.isPrimary === false || props.busy) return;
    const bindings: Record<string, () => void> = {
      "cmd+enter": () => {
        if (canConfirm()) submit();
      },
      escape: () => props.onRespond({ kind: "cancel" }),
    };
    const count = Math.min(9, props.interaction.options.length);
    for (let i = 0; i < count; i += 1) {
      const opt = props.interaction.options[i];
      if (opt === undefined) continue;
      bindings[String(i + 1)] = () => toggle(opt.id);
    }
    return keymap.bind(bindings, { when: "notEditing" });
  });

  return (
    <View
      testID={`chat-interaction-${props.interaction.requestId}`}
      class="gap-2.5 rounded-lg border border-line bg-elevated p-3 shadow-raise"
      style={{ borderColor: mix("water", 0.45) }}
    >
      <View class="flex-row flex-wrap items-center gap-2">
        <View class="h-5 flex-row items-center gap-1 rounded-sm px-2" style={{ backgroundColor: mix("water", 0.14) }}>
          <Icon name="chat" size={12} tone="water" />
          <Text class="text-2xs font-semibold text-water">{props.interaction.header ?? t("web.shell.chat.interactionBadge")}</Text>
        </View>
        <If when={multi()}>
          <Text class="text-2xs text-faint">{t("web.shell.chat.interactionMulti")}</Text>
        </If>
      </View>
      <Text class="text-sm font-semibold text-ink">{props.interaction.question}</Text>
      <If when={props.interaction.options.length > 0}>
        <View class="gap-1.5">
          <Each of={props.interaction.options} key={(o) => o.id}>
            {(opt, idx) => {
              const chosen = () => custom().trim().length === 0 && picked().has(opt().id);
              return (
                <View
                  role={multi() ? "checkbox" : "button"}
                  testID={`chat-interaction-option-${opt().id}`}
                  accessibilityState={multi() ? { checked: chosen() } : { selected: chosen() }}
                  onPress={() => toggle(opt().id)}
                  class={`gap-0.5 rounded-md border px-2.5 py-2 focus-visible:outline-2 focus-visible:outline-focus ${
                    chosen() ? "border-accent bg-ok-soft" : "border-line bg-page hover:bg-hover"
                  }`}
                >
                  <View class="flex-row items-center gap-2">
                    <Icon name={chosen() ? "ticked" : "choose"} size={12} tone={chosen() ? "accent" : "muted"} />
                    <Text class="min-w-0 flex-1 text-sm font-medium text-ink">{opt().label}</Text>
                    <If when={idx() < 9}>
                      <Text class="shrink-0 font-mono text-2xs text-faint">{String(idx() + 1)}</Text>
                    </If>
                  </View>
                  <If when={opt().description}>{(desc) => <Text class="pl-5 text-xs text-muted">{desc()}</Text>}</If>
                  <If when={opt().warning}>
                    {(warn) => (
                      <View class="mt-1 ml-5 flex-row items-center gap-1 rounded-sm bg-warn-soft px-1.5 py-0.5">
                        <Icon name="warn" size={12} tone="warn-ink" />
                        <Text class="min-w-0 flex-1 text-2xs text-warn-ink">{warn()}</Text>
                      </View>
                    )}
                  </If>
                </View>
              );
            }}
          </Each>
        </View>
      </If>
      <View class="flex-row items-center gap-2">
        <If when={props.interaction.allowCustom}>
          <TextInput
            testID={`chat-interaction-custom-${props.interaction.requestId}`}
            value={custom()}
            onInput={(v) => custom.set(v)}
            onSubmit={submit}
            placeholder={t("web.shell.chat.interactionCustomPlaceholder")}
            accessibilityLabel={t("web.shell.chat.interactionCustomPlaceholder")}
            class="min-w-0 flex-1"
            wide={false}
          />
        </If>
        <Button testID={`chat-interaction-decline-${props.interaction.requestId}`} disabled={props.busy} onPress={() => props.onRespond({ kind: "cancel" })}>
          {t("web.shell.chat.interactionDecline")}
        </Button>
        <Button tone="primary" testID={`chat-interaction-confirm-${props.interaction.requestId}`} disabled={props.busy || !canConfirm()} onPress={submit}>
          {t("web.shell.chat.interactionConfirm")}
        </Button>
      </View>
    </View>
  );
}

export function PermissionCard(props: {
  permission: SessionPermissionRequest;
  busy: boolean;
  isPrimary?: boolean | undefined;
  onRespond: (decision: SessionPermissionDecision, message?: string) => void;
}) {
  const reason = signal("");
  onKeyChange(
    () => props.permission.requestId,
    () => reason.set(""),
  );
  // Rust reads the input (`permission_preview`); the card never shows the raw JSON.
  const preview = computed(() => coreBridge()?.permissionPreview?.(props.permission.tool, props.permission.input ?? null) ?? undefined);
  const risk = computed(() => classifyPermissionRisk(props.permission.tool, props.permission.summary, props.permission.input));
  const highRisk = computed(() => risk() === "high");
  const scopeHint = computed(() => formatPermissionScope(props.permission.tool, props.permission.summary, props.permission.input));

  effect(() => {
    if (props.isPrimary === false || props.busy) return;
    return keymap.bind(
      {
        y: () => {
          if (!highRisk()) props.onRespond("allowOnce");
        },
        "cmd+enter": () => props.onRespond("allowOnce"),
        a: () => {
          if (!highRisk()) props.onRespond("allowAlways");
        },
        n: () => props.onRespond("deny", untracked(reason).trim() || undefined),
        escape: () => props.onRespond("deny", untracked(reason).trim() || undefined),
      },
      { when: "notEditing" },
    );
  });

  return (
    <View
      testID={`chat-permission-${props.permission.requestId}`}
      class="gap-2 rounded-lg border border-line bg-elevated p-3 shadow-raise"
      style={{ borderColor: mix(highRisk() ? "berry" : "wheat", highRisk() ? 0.7 : 0.55) }}
    >
      <View class="flex-row flex-wrap items-center gap-2">
        <View class={`h-5 flex-row items-center gap-1 rounded-sm px-2 ${highRisk() ? "bg-bad-soft" : "bg-warn-soft"}`}>
          <Icon name={highRisk() ? "warn" : "lock"} size={12} tone={highRisk() ? "berry" : "warn-ink"} />
          <Text class={`text-2xs font-semibold ${highRisk() ? "text-berry" : "text-warn-ink"}`}>
            {highRisk() ? t("web.shell.chat.permissionRiskHigh") : t("web.shell.chat.permissionBadge")}
          </Text>
        </View>
        <Text class="font-mono text-xs font-semibold text-ink">{props.permission.tool}</Text>
      </View>
      <If when={props.permission.summary}>
        <Text class="text-sm text-ink">{props.permission.summary}</Text>
      </If>
      <If when={preview()}>{(p) => <PermissionPreview preview={p()} />}</If>
      <Text testID={`chat-permission-scope-${props.permission.requestId}`} class="truncate font-mono text-2xs text-faint">
        {t("web.shell.chat.permissionScopeHint", { scope: scopeHint() })}
      </Text>
      <TextInput
        testID={`chat-permission-reason-${props.permission.requestId}`}
        value={reason()}
        onInput={(v) => reason.set(v)}
        placeholder={t("web.shell.chat.permissionDenyReasonPlaceholder")}
        accessibilityLabel={t("web.shell.chat.permissionDenyReasonPlaceholder")}
        wide={false}
      />
      <View class="flex-row items-center justify-end gap-1.5">
        <Button
          tone="danger"
          size="compact"
          testID={`chat-permission-deny-${props.permission.requestId}`}
          disabled={props.busy}
          onPress={() => props.onRespond("deny", reason().trim() || undefined)}
        >
          <Text class="text-xs text-berry">{t("web.shell.chat.permissionDeny")}</Text>
          <Text class="font-mono text-2xs text-berry opacity-75">N</Text>
        </Button>
        <Button
          size="compact"
          testID={`chat-permission-session-${props.permission.requestId}`}
          disabled={props.busy}
          onPress={() => props.onRespond("allowAlways")}
        >
          <Text class="text-xs text-ink">{t("web.shell.chat.permissionAllowSession")}</Text>
          <If when={!highRisk()}>
            <Text class="font-mono text-2xs text-muted">A</Text>
          </If>
        </Button>
        <Button
          tone={highRisk() ? undefined : "primary"}
          size="compact"
          testID={`chat-permission-once-${props.permission.requestId}`}
          disabled={props.busy}
          onPress={() => props.onRespond("allowOnce")}
        >
          <Text class={`text-xs ${highRisk() ? "text-ink" : "text-page"}`}>{t("web.shell.chat.permissionAllowOnce")}</Text>
          <If when={!highRisk()}>
            <Text class="font-mono text-2xs text-page opacity-75">Y</Text>
          </If>
        </Button>
      </View>
    </View>
  );
}
