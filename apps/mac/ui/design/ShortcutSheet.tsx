import { keymap, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Dialog } from "./Dialog";
import { Kbd } from "./layout";
import { keyCap, type ShortcutPlace, shortcutPlaces, shortcuts } from "./shortcuts";

const open = signal(false);
const focusPlace = signal<ShortcutPlace | undefined>(undefined);

export function isShortcutSheetOpen(): boolean {
  return open();
}

export function openShortcutSheet(place?: ShortcutPlace) {
  focusPlace.set(place);
  open.set(true);
}

export function ShortcutSheet() {
  keymap.bind(
    "shift+/",
    () => {
      if (open()) {
        open.set(false);
        focusPlace.set(undefined);
      } else {
        openShortcutSheet();
      }
    },
    { when: "notEditing" },
  );
  return (
    <Dialog
      open={open()}
      onClose={() => {
        open.set(false);
        focusPlace.set(undefined);
      }}
      title={t("web.base.shortcuts.title")}
      testid="shortcuts"
    >
      <Shortcuts />
    </Dialog>
  );
}

function Shortcuts() {
  const orderedPlaces = () => {
    const target = focusPlace();
    return target === undefined ? shortcutPlaces : [target, ...shortcutPlaces.filter((p) => p !== target)];
  };
  return (
    <View class="gap-4">
      <Each of={orderedPlaces()} key={(place) => place}>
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
