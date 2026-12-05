// Fenced code block backed by native Rust `vibevalley/rich` (`VvCodeBlock` via v-shiki).
import { Text } from "nsh";

import { useDesignHost, type DesignCodeCopyEvent } from "../host";

export interface CodeBlockProps {
  code: string;
  language?: string | undefined;
  foldLines?: number;
  selectable?: boolean;
  wrap?: boolean;
  onCopy?: (event: DesignCodeCopyEvent) => void;
  class?: string | undefined;
}

export function CodeBlock(props: CodeBlockProps) {
  const native = useDesignHost().rich();
  if (!native) return <Text class="font-mono text-xs text-ink">{props.code}</Text>;
  const VvCodeBlock = native.VvCodeBlock;
  return (
    <VvCodeBlock
      code={props.code}
      language={props.language ?? null}
      foldLines={props.foldLines}
      selectable={props.selectable}
      wrap={props.wrap}
      onCopy={props.onCopy}
      class={props.class}
    />
  );
}
