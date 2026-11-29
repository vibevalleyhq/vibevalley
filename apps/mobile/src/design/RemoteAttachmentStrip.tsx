import { computed, Image, openUrl, View } from "nsh";

import type { Attachment } from "@vibevalley/protocol";
import { resolveResourceUri } from "@vibevalley/protocol/rules";

import { Icon } from "./Icon";
import { StatusTag } from "./ui";

function isImageAttachment(att: Attachment): boolean {
  return att.type.toLowerCase().startsWith("image/");
}

/**
 * Renders message/issue attachments for authenticated remote mobile clients via
 * `resolveResourceUri(..., { kind: "remote" })` without emitting desktop-only `file://` URLs.
 */
export function RemoteAttachmentStrip(props: {
  readonly attachments: readonly Attachment[] | undefined;
  readonly baseUrl: () => string | undefined;
  readonly token: () => string | undefined;
  readonly testIDPrefix: string;
}) {
  const items = computed(() => props.attachments ?? []);
  const remoteUriFor = (att: Attachment): string | undefined => {
    const baseUrl = props.baseUrl()?.trim() ?? "";
    if (baseUrl === "") return undefined;
    return resolveResourceUri(`/api/v1/attachment/${att.id}`, {
      kind: "remote",
      baseUrl,
      token: props.token(),
    });
  };

  return (
    <If when={items().length > 0}>
      <View testID={`${props.testIDPrefix}-attachments`} class="flex-row flex-wrap gap-2 pt-1">
        <Each of={items()} key={(att) => att.id}>
          {(att) => {
            const uri = computed(() => remoteUriFor(att()));
            const isImg = computed(() => isImageAttachment(att()));
            const imgSrc = computed(() => (isImg() ? uri() : undefined));
            return (
              <View
                role={uri() ? "button" : undefined}
                testID={`${props.testIDPrefix}-attachment-${att().id}`}
                accessibilityLabel={att().name}
                onPress={() => {
                  const target = uri();
                  if (target) void openUrl(target);
                }}
                class="flex-row items-center gap-1.5 overflow-hidden rounded-lg border border-line bg-side px-2 py-1"
              >
                <If when={imgSrc()} else={<Icon name={isImg() ? "image" : "attach"} size={13} tone="muted" />}>
                  {(src) => (
                    <Image
                      testID={`${props.testIDPrefix}-attachment-img-${att().id}`}
                      src={src()}
                      accessibilityLabel={att().name}
                      class="size-7 rounded-sm bg-page object-cover"
                    />
                  )}
                </If>
                <StatusTag label={att().name} tone="neutral" />
              </View>
            );
          }}
        </Each>
      </View>
    </If>
  );
}
