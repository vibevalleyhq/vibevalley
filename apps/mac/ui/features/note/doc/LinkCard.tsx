import { Image, signal, Text, View, type JSX } from "nsh";

import { Icon } from "../../../design/Icon";

/**
 * The one look of a link pasted into a doc (bookmark, embed card): icon, title and domain on one line, at most two
 * lines of description, the caption inside the same hairline. `actions` is a JSX slot shown on hover or focus.
 */
export function LinkCard(props: {
  readonly testID: string;
  readonly pressTestID: string;
  readonly title: string;
  readonly domain?: string | undefined;
  readonly description?: string | undefined;
  readonly faviconUrl?: string | undefined;
  readonly thumbnailUrl?: string | undefined;
  readonly caption?: string | undefined;
  readonly onOpen: () => void;
  readonly actions?: JSX.Element | undefined;
}) {
  // A favicon that does not load falls back to the link icon instead of leaving a gap before the title.
  const faviconFailed = signal<string | undefined>(undefined);
  const favicon = () => (props.faviconUrl !== undefined && props.faviconUrl !== faviconFailed() ? props.faviconUrl : undefined);
  return (
    <View testID={props.testID} class="group relative min-w-0">
      <View
        role="button"
        testID={props.pressTestID}
        accessibilityLabel={props.title}
        onPress={props.onOpen}
        class="min-w-0 flex-row items-start gap-3 rounded-lg border border-line px-3 py-2.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
      >
        <View class="min-w-0 flex-1 gap-0.5">
          <View class="min-w-0 flex-row items-center gap-2 pr-16">
            <If when={favicon()} else={<Icon name="link" size={14} tone="muted" />}>
              {(fav) => (
                <Image
                  src={fav()}
                  accessibilityLabel={props.domain ?? props.title}
                  onError={() => faviconFailed.set(fav())}
                  class="size-3.5 shrink-0 rounded-xs object-contain"
                />
              )}
            </If>
            <Text class="min-w-0 shrink truncate text-sm font-medium text-ink">{props.title}</Text>
            <If when={props.domain}>{(domain) => <Text class="max-w-48 shrink-0 truncate text-xs text-faint">{domain()}</Text>}</If>
          </View>
          <If when={props.description}>{(desc) => <Text class="line-clamp-2 pl-5.5 text-xs text-muted">{desc()}</Text>}</If>
          <If when={props.caption}>{(cap) => <Text class="pt-1 pl-5.5 text-2xs text-faint">{cap()}</Text>}</If>
        </View>
        <If when={props.thumbnailUrl}>
          {(thumb) => <Image src={thumb()} accessibilityLabel={props.title} class="h-14 w-20 shrink-0 rounded-sm object-cover" />}
        </If>
      </View>
      <View class="absolute top-1.5 right-1.5 z-10 flex-row items-center gap-0.5 rounded-md border border-line bg-elevated px-0.5 py-0.5 opacity-0 shadow-float group-hover:opacity-100 focus-within:opacity-100">
        {props.actions}
      </View>
    </View>
  );
}
