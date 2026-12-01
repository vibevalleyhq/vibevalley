import { computed, effect, Image, signal, untracked, View, type ImageProps, type JSX, type ViewRef } from "nsh";

import { useDesignHost } from "./host";

export interface VvResolvedMediaProps {
  readonly src: () => string | undefined;
  readonly testID?: string | undefined;
  readonly probeId?: string | undefined;
  readonly parentId?: string | undefined;
  readonly accessibilityLabel?: string | undefined;
  readonly class?: string | undefined;
  readonly imageClass?: string | undefined;
  readonly style?: ImageProps["style"];
  readonly fallback?: JSX.Element;
  readonly onDimensions?: ((dims: { readonly width: number; readonly height: number }) => void) | undefined;
}

/**
 * Shared image surface across Note/Base/Issue cards that tracks decoded pixel dimensions
 * (`onLoad` / `onError`) and registers an inspectable VDP `role: "image"` probe node.
 */
export function VvResolvedMedia(props: VvResolvedMediaProps) {
  const designHost = useDesignHost();
  const naturalSize = signal<{ readonly src: string; readonly width: number; readonly height: number } | undefined>(undefined);
  const failedInfo = signal<{ readonly src: string; readonly detail: string } | undefined>(undefined);
  let viewRef: ViewRef | undefined;

  effect(() => {
    const uri = props.src();
    if (!uri) {
      naturalSize.set(undefined);
      failedInfo.set(undefined);
      return;
    }
    const prevNat = untracked(naturalSize);
    if (prevNat && prevNat.src !== uri) naturalSize.set(undefined);
    const prevErr = untracked(failedInfo);
    if (prevErr && prevErr.src !== uri) failedInfo.set(undefined);

    let active = true;
    if (typeof Image.getSize === "function") {
      void Image.getSize(uri).then(
        (size) => {
          if (!active) return;
          if (untracked(failedInfo)?.src === uri) failedInfo.set(undefined);
          naturalSize.set({ src: uri, width: size.width, height: size.height });
        },
        () => {
          // Offscreen/synthetic test URIs rely on `<Image onError>` to report load failures.
        },
      );
    }
    return () => {
      active = false;
    };
  });

  if (designHost.isProbeEnabled()) {
    const probeKey = untracked(() => props.probeId ?? props.testID);
    const parentId = untracked(() => props.parentId);
    if (probeKey) {
      designHost.useProbe({
        testId: probeKey,
        role: "image",
        ...(parentId !== undefined ? { parentId } : {}),
        getRef: () => viewRef,
        text: () => {
          const uri = props.src();
          const err = failedInfo();
          return uri && err && err.src === uri ? err.detail : undefined;
        },
        getNaturalWidth: () => {
          const uri = props.src();
          const nat = naturalSize();
          if (uri && nat && nat.src === uri) return nat.width;
          return undefined;
        },
        getNaturalHeight: () => {
          const uri = props.src();
          const nat = naturalSize();
          if (uri && nat && nat.src === uri) return nat.height;
          return undefined;
        },
        getImageError: () => {
          const uri = props.src();
          return Boolean(uri && failedInfo()?.src === uri);
        },
      });
    }
  }

  // A picture that failed to load shows the caller's fallback (its kind and name), not a broken frame.
  const shown = computed(() => {
    const uri = props.src();
    return uri && failedInfo()?.src !== uri ? uri : undefined;
  });

  return (
    <If when={shown()} else={props.fallback ?? null}>
      {(uri) => (
        <View
          ref={(el) => {
            viewRef = el;
          }}
          class={props.class}
        >
          <Image
            testID={props.testID}
            src={uri()}
            accessibilityLabel={props.accessibilityLabel}
            class={`h-full w-full ${props.imageClass ?? ""}`}
            style={props.style}
            onLoad={(e) => {
              const cur = untracked(props.src);
              if (cur) {
                if (failedInfo()?.src === cur) failedInfo.set(undefined);
                naturalSize.set({ src: cur, width: e.size.width, height: e.size.height });
                props.onDimensions?.({ width: e.size.width, height: e.size.height });
              }
            }}
            onError={(e) => {
              const cur = untracked(props.src);
              if (cur) {
                failedInfo.set({
                  src: cur,
                  detail: `${e.code ?? "ERR"}: ${e.message} (src=${cur.slice(0, 64)})`,
                });
              }
            }}
          />
        </View>
      )}
    </If>
  );
}
