import { Scroll, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import type { SlashItem } from "./slash";

/** The `/` commands matching what is typed, above the box; the active one is what Enter picks. */
export function SlashMenu(props: { readonly items: readonly SlashItem[]; readonly active: number; readonly onPick: (item: SlashItem) => void }) {
  return (
    <View testID="chat-slash-menu" accessibilityLabel={t("web.shell.chat.slashTitle")} class="border-b border-line px-1.5 pt-1.5 pb-1">
      <If when={props.items.length > 0} else={<Text class="px-2 py-1.5 text-xs text-muted">{t("web.shell.chat.slashEmpty")}</Text>}>
        <Scroll class="max-h-52" contentClass="gap-px">
          <Each of={props.items} key={(item) => item.name}>
            {(item, i) => (
              <View
                role="button"
                testID={`chat-slash-${item().name}`}
                accessibilityState={{ selected: i() === props.active }}
                onPress={() => props.onPick(item())}
                class={`h-7 flex-row items-center gap-2 rounded-md px-2 ${i() === props.active ? "bg-selected" : "hover:bg-hover"}`}
              >
                <Text class="shrink-0 font-mono text-xs text-ink">{`/${item().name}`}</Text>
                <If when={item().argumentHint}>{(hint) => <Text class="shrink-0 font-mono text-2xs text-faint">{hint()}</Text>}</If>
                <Text class="min-w-0 flex-1 truncate text-xs text-muted">{item().description}</Text>
              </View>
            )}
          </Each>
        </Scroll>
      </If>
    </View>
  );
}
