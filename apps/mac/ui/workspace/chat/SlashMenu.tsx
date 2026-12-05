import { Scroll, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import type { SlashItem } from "./slash";

function slashIcon(item: SlashItem): IconName {
  switch (item.action) {
    case "compact":
      return "collapse";
    case "clear":
      return "add";
    case "model":
      return "bolt";
    case "plan":
      return "log";
    case undefined:
      return "idea";
  }
}

/** The `/` commands and skills matching what is typed, above the box; the active one is what Enter picks. */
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
                <View class="size-5 shrink-0 items-center justify-center rounded-xs bg-side">
                  <Icon name={slashIcon(item())} size={12} tone={item().action === undefined ? "accent" : "muted"} />
                </View>
                <Text class="shrink-0 font-mono text-xs text-ink">{`/${item().name}`}</Text>
                <If when={item().argumentHint}>{(hint) => <Text class="shrink-0 font-mono text-2xs text-faint">{hint()}</Text>}</If>
                <Text class="min-w-0 flex-1 truncate text-xs text-muted">{item().description}</Text>
                <If when={item().action === undefined}>
                  <View class="shrink-0 rounded-xs bg-selected px-1.5 py-px">
                    <Text class="font-mono text-2xs font-medium text-accent">Skill</Text>
                  </View>
                </If>
              </View>
            )}
          </Each>
        </Scroll>
      </If>
    </View>
  );
}
