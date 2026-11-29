import { Text, View, type JSX } from "nsh";

import { followDesignHref, useDesignHost } from "./host";

/**
 * A quiet underlined word: a page to open, or onClick. The one link style: body ink plus underline, never a colour of its own.
 * `size` matches the sentence it sits in; given one, the link centres on that line instead of pinning to the row's top.
 */
export function TextLink(props: { children: JSX.Element; href?: string; onClick?: () => void; danger?: boolean; testid?: string; size?: "xs" | "sm" }) {
  const designHost = useDesignHost();
  const go = () => {
    const href = props.href;
    if (href === undefined) return props.onClick?.();
    followDesignHref(designHost, href);
  };
  return (
    <View
      role={props.href === undefined ? "button" : "link"}
      testID={props.testid}
      onPress={go}
      class={props.size === undefined ? "self-start" : "self-center"}
    >
      <Text class={`${props.size === "sm" ? "text-sm" : "text-xs"} underline hover:text-ink ${props.danger === true ? "text-berry" : "text-muted"}`}>
        {props.children}
      </Text>
    </View>
  );
}
