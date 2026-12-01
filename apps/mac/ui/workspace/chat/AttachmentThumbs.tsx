import { Image, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { useDesignAttachmentUrl, useDesignHost } from "../../design/host";

function Thumb(props: { id: string; size: number }) {
  const host = useDesignHost();
  const url = useDesignAttachmentUrl(() => props.id);
  return (
    <View
      role="button"
      testID={`chat-thumb-${props.id}`}
      accessibilityLabel={t("web.shell.chat.pastedImage")}
      onPress={() => void host.openAttachment(props.id)}
      class="overflow-hidden rounded-md border border-line bg-side hover:border-faint"
      style={{ width: props.size, height: props.size }}
    >
      <If when={url()}>{(src) => <Image src={src()} class="h-full w-full object-cover" />}</If>
    </View>
  );
}

/** The images a message or a tool result carries, as small tiles; a tile opens the image. */
export function AttachmentThumbs(props: { ids: readonly string[]; size?: number | undefined }) {
  return (
    <View testID="chat-thumbs" class="flex-row flex-wrap gap-1.5">
      <Each of={props.ids} key={(id) => id}>
        {(id) => <Thumb id={id()} size={props.size ?? 64} />}
      </Each>
    </View>
  );
}
