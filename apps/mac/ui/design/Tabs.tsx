import { Text, View, type ViewRef } from "nsh";

import { useDesignHost, useDesignProbe } from "./host";
import { Icon } from "./Icon";
import type { IconName } from "./icons";

interface TabItem<T extends string> {
  readonly value: T;
  readonly label: string;
  readonly icon?: IconName | undefined;
  readonly href?: string;
}

export type TabsLook = "pills" | "line";

const looks: Record<TabsLook, { list: string; tab: (on: boolean) => string; text: string }> = {
  pills: { list: "flex-row items-center gap-0.5", tab: (on) => `h-6 rounded-md px-2 ${on ? "bg-selected" : "hover:bg-hover"}`, text: "text-xs" },
  line: { list: "flex-row gap-1", tab: (on) => `-mb-px h-8 border-b-2 px-2.5 ${on ? "border-ink" : "border-transparent hover:border-line"}`, text: "text-sm" },
};

export function Tabs<T extends string>(props: {
  label: string;
  value: T;
  onChange?: (v: T) => void;
  items: readonly TabItem<T>[];
  look?: TabsLook;
  class?: string | undefined;
}) {
  const designHost = useDesignHost();
  const look = () => looks[props.look ?? "pills"];
  return (
    <View role="tablist" accessibilityLabel={props.label} class={`${look().list} ${props.class ?? ""}`}>
      <Each of={props.items} key={(item) => item.value}>
        {(item) => {
          const on = () => item().value === props.value;
          const activate = () => {
            const href = item().href;
            if (href !== undefined) designHost.navigate(href);
            props.onChange?.(item().value);
          };
          let tabRef: ViewRef | undefined;
          const probed = useDesignProbe(
            () => `tab-${item().value}`,
            () => ({
              role: "tab",
              text: () => item().label,
              getRef: () => tabRef,
              onPress: activate,
            }),
          );
          return (
            <View
              ref={
                probed
                  ? (el) => {
                      tabRef = el;
                    }
                  : undefined
              }
              role="tab"
              testID={`tab-${item().value}`}
              accessibilityState={{ selected: on() }}
              onPress={activate}
              class={`group flex-row items-center gap-1.5 focus-visible:outline-2 focus-visible:outline-focus ${look().tab(on())}`}
            >
              <If when={item().icon}>{(icon) => <Icon name={icon()} size={props.look === "line" ? 16 : 13} tone={on() ? "ink" : "muted"} />}</If>
              <Text class={`${look().text} font-medium ${on() ? "text-ink" : "text-muted group-hover:text-ink"}`}>{item().label}</Text>
            </View>
          );
        }}
      </Each>
    </View>
  );
}
