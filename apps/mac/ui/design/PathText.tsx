import { Text, View } from "nsh";

import { homeRelativePath, middleEllipsis } from "./textOverflow";
import { Bubble } from "./Tip";

/** A local path on one line: `~` for home, cut in the middle so the last folders stay, the full path on hover. Code and paths are the only mono text. */
export function PathText(props: { path: string; testid?: string | undefined; class?: string | undefined }) {
  return (
    <View class="min-w-0 shrink" tooltip={<Bubble text={props.path} />}>
      <Text testID={props.testid} style={middleEllipsis} class={`line-clamp-1 min-w-0 font-mono ${props.class ?? "text-xs text-muted"}`}>
        {homeRelativePath(props.path)}
      </Text>
    </View>
  );
}
