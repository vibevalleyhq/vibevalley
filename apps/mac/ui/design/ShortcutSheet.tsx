import { keymap, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Dialog } from "./Dialog";
import { Kbd } from "./layout";
import { keyCap, shortcutPlaces, shortcuts } from "./shortcuts";

const open = signal(false);

/** Opens the shortcut sheet, as ? does: for a "keyboard shortcuts" entry in a page's menu or empty state. */
export function openShortcutSheet() {
  open.set(true);
}

export function ShortcutSheet() {
  keymap.bind("shift+/", () => open.set(true), { when: "notEditing" });
  return (
    <Dialog open={open()} onClose={() => open.set(false)} title={t("web.base.shortcuts.title")} testid="shortcuts">
      <Shortcuts />
    </Dialog>
  );
}

function Shortcuts() {
  return (
    <View class="gap-4">
      <Each of={shortcutPlaces} key={(place) => place}>
        {(place, index) => (
          <View
            accessibilityLabel={t(`web.base.shortcuts.place.${place()}`)}
            testID="shortcut-place"
            class={`gap-1 ${index() > 0 ? "border-t border-line pt-3.5" : ""}`}
          >
            <Text class="px-1.5 pb-0.5 text-xs font-semibold text-muted">{t(`web.base.shortcuts.place.${place()}`)}</Text>
            <Each of={shortcuts.filter((s) => s.place === place())} key={(s) => s.id}>
              {(s) => (
                <View class="min-h-7 flex-row items-center justify-between gap-4 rounded-sm px-1.5 py-1 hover:bg-hover">
                  <Text class="min-w-0 flex-1 text-sm text-ink">{t(`web.base.shortcuts.say.${s().id}`)}</Text>
                  <View class="shrink-0 flex-row items-center justify-end gap-1">
                    <Each of={s().keys} key={(key) => key}>
                      {(key) => <Kbd size="md">{keyCap(key())}</Kbd>}
                    </Each>
                  </View>
                </View>
              )}
            </Each>
          </View>
        )}
      </Each>
    </View>
  );
}
