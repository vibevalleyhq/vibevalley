import { Text, View, type JSX, type ViewRef } from "nsh";

import { followDesignHref, useDesignHost, useDesignProbe } from "./host";

/** Given `size`, the link centres on that line instead of pinning to the row's top. */
export function TextLink(props: { children: JSX.Element; href?: string; onClick?: () => void; danger?: boolean; testid?: string; size?: "xs" | "sm" }) {
  const designHost = useDesignHost();
  const go = () => {
    const href = props.href;
    if (href === undefined) return props.onClick?.();
    followDesignHref(designHost, href);
  };
  let linkRef: ViewRef | undefined;
  const probed = useDesignProbe(
    () => props.testid,
    () => ({
      role: props.href === undefined ? "button" : "link",
      text: () => (typeof props.children === "string" || typeof props.children === "number" ? String(props.children) : undefined),
      getRef: () => linkRef,
      onPress: go,
    }),
  );
  return (
    <View
      ref={
        probed
          ? (el) => {
              linkRef = el;
            }
          : undefined
      }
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
