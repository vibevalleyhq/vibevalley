import { Image, View } from "nsh";

import { t } from "@vibevalley/i18n";
import { runtimeName } from "@vibevalley/ui/agent";
import { initialOf } from "@vibevalley/ui/components";

import { engineLogoUrl, useAssetsDir } from "../art";
import { useDesignHost } from "../host";
import { Icon } from "../Icon";
import { Bubble } from "../Tip";

export { initialOf, runtimeName };

/** The execution engine badge stamped on a profile or session portrait. */
export function RuntimeBadge(props: { runtime: string; size: number }) {
  const runtimes = useDesignHost().useRuntimes();
  const assetsDir = useAssetsDir();
  const name = () => runtimeName(runtimes(), props.runtime);
  const label = () => t("web.base.runtime", { name: name() });
  const logo = () => {
    const dir = assetsDir();
    return dir ? engineLogoUrl(dir, props.runtime) : undefined;
  };
  return (
    <View
      role="image"
      accessibilityLabel={label()}
      tooltip={<Bubble text={label()} />}
      class="absolute -right-0.5 -bottom-0.5 z-10 items-center justify-center rounded-xs border border-line-strong bg-paper p-px shadow-raise"
      style={{ width: props.size, height: props.size }}
    >
      <If when={logo()} else={<Icon name="runtimes" size={Math.max(8, props.size - 4)} tone="bark" />}>
        {(src) => <Image src={src()} style={{ width: props.size - 3, height: props.size - 3, objectFit: "contain" }} />}
      </If>
    </View>
  );
}
