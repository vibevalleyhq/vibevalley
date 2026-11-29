import { computed, effect, keymap, Overlay, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { latestUndo, runToastAction, toasts } from "./toasts";
import { mix } from "./tone";

export function ToastHost() {
  const list = () => toasts.get();
  const showing = computed(() => list().length > 0);
  const undoable = computed(() => latestUndo() !== undefined);
  effect(() => {
    if (!undoable()) return;
    return keymap.bind(
      "mod+z",
      () => {
        const id = untracked(latestUndo);
        if (id !== undefined) runToastAction(id);
      },
      { when: "notEditing" },
    );
  });
  return (
    <If when={showing()}>
      <Overlay style={{ left: 0, right: 0, bottom: 16, alignItems: "center", pointerEvents: "box-none" }}>
        <View accessibilityLabel={t("web.base.toasts")} testID="toasts" class="z-40 items-center gap-2 px-4">
          <Each of={list()} key={(item) => item.id}>
            {(toast) => (
              <View
                testID="toast"
                class={`max-w-md flex-row items-center gap-3 rounded-lg border py-2 pl-3.5 shadow-float ${toast().action ? "pr-1.5" : "pr-3.5"} ${toast().tone === "bad" ? "bg-berry" : "bg-ink"}`}
                style={{ borderColor: mix("page", 0.14) }}
              >
                <Text class="min-w-0 shrink text-sm font-medium text-page">{toast().text}</Text>
                <If when={toast().action}>
                  {(action) => (
                    <View
                      role="button"
                      testID={action().undo ? "toast-undo" : "toast-action"}
                      accessibilityLabel={action().undo ? t("web.base.form.undo") : action().label}
                      onPress={() => runToastAction(toast().id)}
                      class={`h-6 shrink-0 flex-row items-center gap-1.5 rounded-md px-2 focus-visible:outline-2 focus-visible:outline-focus`}
                      style={{ backgroundColor: mix("page", 0.12) }}
                      hoverStyle={{ backgroundColor: mix("page", 0.22) }}
                    >
                      <Text class="text-sm font-semibold text-page">{action().undo ? t("web.base.form.undo") : action().label}</Text>
                      <If when={action().undo}>
                        <Text class="text-xs text-page opacity-60">⌘Z</Text>
                      </If>
                    </View>
                  )}
                </If>
              </View>
            )}
          </Each>
        </View>
      </Overlay>
    </If>
  );
}
