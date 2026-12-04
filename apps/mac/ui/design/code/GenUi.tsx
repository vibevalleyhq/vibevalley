// Interactive generative UI view backed by native Rust `vibevalley/rich` (`VvGenUi`
// via vibevalley-genui + native nsh elements), with a lightweight interactive fallback
// for stock `nsh test` where the native rich UI set is unavailable.
import { computed, signal, Text, untracked, View } from "nsh";

import { useDesignHost, type DesignGenUiActionEvent } from "../host";
import { asDesignJsonObject, designJsonArr, designJsonStr, parseDesignJsonObject, type DesignJsonRecord } from "../json";

/** Formats a GenUI action event into a concise human-readable line for toasts or channel feedback. */
export function formatGenUiAction(event: DesignGenUiActionEvent): string {
  const action = event.action.trim();
  const payload = event.payload.trim();
  if (action === "state_change") return payload;
  if (!action) return payload;
  return payload ? `${action}: ${payload}` : action;
}

export interface GenUiProps {
  spec: string;
  streaming?: boolean;
  onAction?: (event: DesignGenUiActionEvent) => void;
  class?: string | undefined;
}

type FallbackControl =
  | { readonly id: string; readonly kind: "switch"; readonly bind: string; readonly label: string }
  | {
      readonly id: string;
      readonly kind: "select";
      readonly bind: string;
      readonly label: string;
      readonly options: readonly { readonly value: string; readonly label: string }[];
    }
  | {
      readonly id: string;
      readonly kind: "tabs";
      readonly bind: string;
      readonly tabs: readonly { readonly id: string; readonly label: string }[];
    };

function parseFallbackControl(raw: DesignJsonRecord[string]): FallbackControl | undefined {
  const node = asDesignJsonObject(raw);
  const id = node ? designJsonStr(node, "id") : undefined;
  const bind = node ? designJsonStr(node, "bind") : undefined;
  const kind = node ? designJsonStr(node, "kind") : undefined;
  if (!node || id === undefined || bind === undefined || kind === undefined) return undefined;
  if (kind === "switch") {
    const label = designJsonStr(node, "label");
    return label !== undefined ? { id, kind: "switch", bind, label } : undefined;
  }
  if (kind === "select") {
    const label = designJsonStr(node, "label");
    const rawOptions = designJsonArr(node, "options");
    if (label === undefined || !rawOptions) return undefined;
    const options: { value: string; label: string }[] = [];
    for (const item of rawOptions) {
      const opt = asDesignJsonObject(item);
      const value = opt ? designJsonStr(opt, "value") : undefined;
      const optLabel = opt ? designJsonStr(opt, "label") : undefined;
      if (value === undefined || optLabel === undefined) return undefined;
      options.push({ value, label: optLabel });
    }
    return { id, kind: "select", bind, label, options };
  }
  if (kind === "tabs") {
    const rawTabs = designJsonArr(node, "tabs");
    if (!rawTabs) return undefined;
    const tabs: { id: string; label: string }[] = [];
    for (const item of rawTabs) {
      const tab = asDesignJsonObject(item);
      const tabId = tab ? designJsonStr(tab, "id") : undefined;
      const tabLabel = tab ? designJsonStr(tab, "label") : undefined;
      if (tabId === undefined || tabLabel === undefined) return undefined;
      tabs.push({ id: tabId, label: tabLabel });
    }
    return { id, kind: "tabs", bind, tabs };
  }
  return undefined;
}

function parseFallbackSpec(spec: string): { title?: string; state: DesignJsonRecord; controls: FallbackControl[] } {
  let title: string | undefined;
  const state: DesignJsonRecord = {};
  const controls: FallbackControl[] = [];
  for (const rawLine of spec.split(/\r?\n/u)) {
    const line = rawLine.trim();
    if (!line.startsWith("{")) continue;
    const patch = parseDesignJsonObject(line);
    const op = patch ? designJsonStr(patch, "op") : undefined;
    if (!patch || op === undefined) continue;
    switch (op) {
      case "title": {
        const t = designJsonStr(patch, "title");
        if (t !== undefined) title = t;
        break;
      }
      case "state_init": {
        const init = asDesignJsonObject(patch.state);
        if (init) Object.assign(state, init);
        break;
      }
      case "set_node": {
        const ctrl = parseFallbackControl(patch.node);
        if (ctrl) controls.push(ctrl);
        break;
      }
    }
  }
  return { ...(title !== undefined ? { title } : {}), state, controls };
}

export function GenUi(props: GenUiProps) {
  const native = useDesignHost().rich();
  if (native) {
    const VvGenUi = native.VvGenUi;
    return <VvGenUi spec={props.spec} streaming={props.streaming} onAction={props.onAction} class={props.class} />;
  }
  return <GenUiFallback spec={props.spec} onAction={props.onAction} class={props.class} />;
}

function formatStateValue(value: unknown): string {
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  return "";
}

function asSwitch(c: FallbackControl) {
  return c.kind === "switch" ? c : undefined;
}

function asSelect(c: FallbackControl) {
  return c.kind === "select" ? c : undefined;
}

function asTabs(c: FallbackControl) {
  return c.kind === "tabs" ? c : undefined;
}

function GenUiFallback(props: { spec: string; onAction?: ((event: DesignGenUiActionEvent) => void) | undefined; class?: string | undefined }) {
  const parsed = computed(() => parseFallbackSpec(props.spec));
  const overrides = signal<Record<string, unknown>>({});
  const stateOf = (bind: string): unknown => {
    const current = overrides();
    return Object.hasOwn(current, bind) ? current[bind] : parsed().state[bind];
  };
  const setState = (bind: string, value: string | boolean) => {
    overrides.set({ ...untracked(overrides), [bind]: value });
    props.onAction?.({ action: "state_change", payload: `${bind}=${String(value)}` });
  };
  return (
    <View testID="genui" accessibilityLabel="GenUI" class={`my-2 max-w-full gap-2 rounded-md border border-line bg-side p-3 ${props.class ?? ""}`}>
      <If when={parsed().title}>{(title) => <Text class="text-sm font-semibold text-ink">{title()}</Text>}</If>
      <If when={parsed().controls.length > 0} else={<Text class="font-mono text-xs text-muted">{props.spec}</Text>}>
        <View class="gap-2">
          <Each of={parsed().controls} key={(c) => c.id}>
            {(ctrl) => (
              <>
                <If when={asSwitch(ctrl())}>
                  {(sw) => {
                    const checked = () => Boolean(stateOf(sw().bind));
                    return (
                      <View
                        role="button"
                        testID={`genui-switch-${sw().id}`}
                        accessibilityLabel={sw().label}
                        accessibilityState={{ checked: checked() }}
                        onPress={() => setState(sw().bind, !checked())}
                        class="flex-row items-center gap-2 self-start rounded-md border border-line bg-page px-2.5 py-1 hover:bg-hover"
                      >
                        <Text class="text-xs font-medium text-ink">{`${sw().label}: ${checked() ? "on" : "off"}`}</Text>
                      </View>
                    );
                  }}
                </If>
                <If when={asSelect(ctrl())}>
                  {(sel) => (
                    <View class="flex-row flex-wrap items-center gap-1.5">
                      <Text class="text-xs text-muted">{sel().label}</Text>
                      <Each of={sel().options} key={(o) => o.value}>
                        {(opt) => {
                          const selected = () => formatStateValue(stateOf(sel().bind)) === opt().value;
                          return (
                            <View
                              role="button"
                              testID={`genui-select-${sel().id}-${opt().value}`}
                              accessibilityState={{ selected: selected() }}
                              onPress={() => setState(sel().bind, opt().value)}
                              class={`rounded-sm border px-2 py-0.5 ${selected() ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"}`}
                            >
                              <Text class="text-xs text-ink">{opt().label}</Text>
                            </View>
                          );
                        }}
                      </Each>
                    </View>
                  )}
                </If>
                <If when={asTabs(ctrl())}>
                  {(tabs) => (
                    <View class="flex-row flex-wrap items-center gap-1.5">
                      <Each of={tabs().tabs} key={(tab) => tab.id}>
                        {(tab) => {
                          const active = () => (formatStateValue(stateOf(tabs().bind)) || tabs().tabs[0]?.id || "") === tab().id;
                          return (
                            <View
                              role="tab"
                              testID={`genui-tab-${tabs().id}-${tab().id}`}
                              accessibilityState={{ selected: active() }}
                              onPress={() => setState(tabs().bind, tab().id)}
                              class={`rounded-sm border px-2 py-0.5 ${active() ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"}`}
                            >
                              <Text class="text-xs text-ink">{tab().label}</Text>
                            </View>
                          );
                        }}
                      </Each>
                    </View>
                  )}
                </If>
              </>
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}
