import { Scroll, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Icon } from "../../design/Icon";
import type { HashRefItem } from "./chatHelpers";

/** Issues and notes matching `#query`, shown above the composer input. */
export function HashRefMenu(props: { readonly items: readonly HashRefItem[]; readonly active: number; readonly onPick: (item: HashRefItem) => void }) {
  return (
    <View testID="chat-hash-menu" accessibilityLabel={t("web.shell.chat.mentionTitle")} class="border-b border-line px-1.5 pt-1.5 pb-1">
      <If when={props.items.length > 0} else={<Text class="px-2 py-1.5 text-xs text-muted">{t("web.runtime.library.noMatch")}</Text>}>
        <Scroll class="max-h-52" contentClass="gap-px">
          <Each of={props.items} key={(item) => item.key}>
            {(item, i) => (
              <View
                role="button"
                focusable={false}
                testID={`chat-hash-${item().key}`}
                accessibilityState={{ selected: i() === props.active }}
                onPress={() => props.onPick(item())}
                class={`h-7 flex-row items-center gap-2 rounded-md px-2 ${i() === props.active ? "bg-selected" : "hover:bg-hover"}`}
              >
                <Icon name={item().kind === "issue" ? "issues" : "notes"} size={12} tone={item().kind === "issue" ? "accent" : "muted"} />
                <Text class="shrink-0 font-mono text-xs text-ink">{item().token}</Text>
                <Text class="min-w-0 flex-1 truncate text-xs text-muted">{item().title}</Text>
                <If when={item().subtitle}>
                  {(sub) => (
                    <View class="shrink-0 rounded-xs bg-hover px-1.5 py-px">
                      <Text class="text-2xs text-faint">{sub()}</Text>
                    </View>
                  )}
                </If>
              </View>
            )}
          </Each>
        </Scroll>
      </If>
    </View>
  );
}
