import { Canvas, colorScheme, effect, Image, Path2D, signal, Text, View, type StyleProp, type ViewRef, type ViewStyle } from "nsh";

import { ownerPortraitUrl, roleAvatarUrl } from "../../design/art";
import { defaultWorkerAvatar } from "../../design/domain/avatar";
import { useDesignHost } from "../../design/host";
import { Icon } from "../../design/Icon";
import { motionClass } from "../../design/motion";
import { mix, tone } from "../../design/tone";
import { useVdpNode } from "../../infra/vdpProbe";

export interface PresenceBadgePeer {
  readonly id: string;
  readonly name: string;
  readonly avatar?: string | undefined;
  readonly color?: string | undefined;
  readonly status?: string | undefined;
  readonly offset?: number | undefined;
}

export function filterRemotePresences<T extends { readonly id: string }>(peers: readonly T[], localId?: string): T[] {
  return peers.filter((p) => p.id !== localId && !p.id.startsWith("ui:"));
}

const CURSOR_ARROW_PATH = "M1.5,1.2 L1.5,15.2 L5.3,11.6 L8.0,16.6 L10.3,15.4 L7.6,10.5 L12.8,10.5 Z";
type PeerTone = "water" | "leaf" | "wheat" | "berry" | "accent";

function resolvePeerTone(raw: string | undefined): PeerTone {
  switch (raw?.trim().toLowerCase()) {
    case "water":
    case "blue":
    case "teal":
      return "water";
    case "leaf":
    case "green":
      return "leaf";
    case "wheat":
    case "amber":
    case "sun":
      return "wheat";
    case "berry":
    case "coral":
    case "peach":
    case "red":
      return "berry";
    default:
      return "accent";
  }
}

export function CollaboratorCaretLine(props: {
  readonly peer: PresenceBadgePeer;
  readonly testIdPrefix: string;
  readonly height?: number | undefined;
  readonly class?: string | undefined;
  readonly style?: StyleProp<ViewStyle> | undefined;
}) {
  const peerTone = () => resolvePeerTone(props.peer.color);
  const lineHeight = () => Math.max(14, Math.round(props.height ?? 20));
  let rootRef: ViewRef | undefined;
  useVdpNode({
    testId: `${props.testIdPrefix}-caret-${props.peer.id}`,
    role: "status",
    getRef: () => rootRef,
  });
  return (
    <View
      ref={(el) => {
        rootRef = el;
      }}
      testID={`${props.testIdPrefix}-caret-${props.peer.id}`}
      class={`pointer-events-none w-0.5 rounded-full ${props.class ?? ""}`}
      style={[{ height: lineHeight(), backgroundColor: tone(peerTone()) }, props.style]}
    />
  );
}

export function CollaboratorCursor(props: {
  readonly peer: PresenceBadgePeer;
  readonly testIdPrefix: string;
  readonly variant?: "arrow" | "margin-pill" | undefined;
  readonly class?: string | undefined;
  readonly style?: StyleProp<ViewStyle> | undefined;
}) {
  const designHost = useDesignHost();
  const assetsDir = designHost.useAssetsDir();
  const peerTone = () => resolvePeerTone(props.peer.color);
  const isMarginPill = () => props.variant === "margin-pill";
  const avatarSrc = () => {
    const dir = assetsDir();
    if (dir === undefined) return undefined;
    if (props.peer.avatar === "user") return ownerPortraitUrl(dir);
    return roleAvatarUrl(dir, props.peer.avatar) ?? roleAvatarUrl(dir, defaultWorkerAvatar(props.peer.id, props.peer.name));
  };
  const statusText = () => {
    const raw = props.peer.status?.trim();
    return raw !== undefined && raw !== "" ? raw : undefined;
  };
  let rootRef: ViewRef | undefined;
  useVdpNode({
    testId: `${props.testIdPrefix}-${props.peer.id}`,
    role: "status",
    text: () => {
      const st = statusText();
      return st !== undefined ? `${props.peer.name}: ${st}` : props.peer.name;
    },
    getRef: () => rootRef,
  });

  return (
    <View
      ref={(el) => {
        rootRef = el;
      }}
      testID={`${props.testIdPrefix}-${props.peer.id}`}
      class={`items-start ${props.class ?? ""}`}
      style={props.style}
    >
      <If when={!isMarginPill()}>
        <Canvas
          class="h-4.5 w-4 shrink-0"
          draw={(cx) => {
            colorScheme();
            const fill = tone(peerTone());
            const outline = tone("page");
            const pointer = new Path2D(CURSOR_ARROW_PATH);
            cx.lineJoin = "round";
            cx.lineWidth = 1.6;
            cx.strokeStyle = outline;
            cx.stroke(pointer);
            cx.fillStyle = fill;
            cx.fill(pointer);
          }}
        />
      </If>
      <View
        class={
          isMarginPill()
            ? "max-w-36 flex-row items-center gap-1 rounded-full border bg-elevated py-0.5 pr-2 pl-1 shadow-float"
            : "ml-2 -mt-0.5 flex-row items-center gap-1.5 rounded-full border bg-elevated py-0.5 pr-2.5 pl-1 shadow-float"
        }
        style={{ borderColor: mix(peerTone(), 0.5) }}
      >
        <If when={avatarSrc()} else={<Icon name="agents" size={isMarginPill() ? 12 : 14} tone={peerTone()} />}>
          {(src) => (
            <Image src={src()} class={isMarginPill() ? "size-4 shrink-0 rounded-full bg-avatar-paper" : "size-5 shrink-0 rounded-full bg-avatar-paper"} />
          )}
        </If>
        <Text class={isMarginPill() ? "min-w-0 truncate text-2xs font-semibold text-ink" : "text-xs font-semibold text-ink"}>{props.peer.name}</Text>
        <If when={!isMarginPill() && statusText()}>
          {(st) => (
            <Text class="text-xs font-medium" style={{ color: tone(peerTone()) }}>
              {st()}
            </Text>
          )}
        </If>
      </View>
    </View>
  );
}

/** A margin-pill label is 16px avatar + 2px padding each side + 1px border each side. */
export const CARET_LABEL_HEIGHT = 22;
/** How long a remote caret may sit still before its name label settles into a thin colored bar. */
export const CARET_LABEL_IDLE_MS = 3000;

/** Places a remote caret's name label just above the caret, flipping below it when there is no room above. */
export function caretLabelPlacement(caret: { readonly top: number; readonly left: number; readonly height: number }): {
  top: number;
  left: number;
  below: boolean;
} {
  const above = caret.top - CARET_LABEL_HEIGHT - 2;
  const left = Math.max(0, caret.left - 1);
  return above >= 0 ? { top: above, left, below: false } : { top: caret.top + caret.height + 2, left, below: true };
}

/**
 * A remote caret's name label that sits above the caret and, after `CARET_LABEL_IDLE_MS` without movement,
 * fades into a thin bar in the peer's color so a parked collaborator does not cover the text being read.
 * `motionKey` changes whenever the caret moves (block, offset, selection end).
 */
export function CollaboratorCaretLabel(props: {
  readonly peer: PresenceBadgePeer;
  readonly testIdPrefix: string;
  readonly motionKey: string;
  /** The label hangs below the caret, so its settled bar hugs the label's top edge instead of its bottom. */
  readonly below?: boolean | undefined;
  readonly style?: StyleProp<ViewStyle> | undefined;
}) {
  const idle = signal(false);
  effect(() => {
    void props.motionKey;
    idle.set(false);
    const timer = setTimeout(() => idle.set(true), CARET_LABEL_IDLE_MS);
    return () => clearTimeout(timer);
  });
  const fade = () => motionClass("transition-opacity duration-280 ease-out");
  return (
    <View class="pointer-events-none absolute" style={props.style}>
      <CollaboratorCursor
        peer={props.peer}
        testIdPrefix={props.testIdPrefix}
        variant="margin-pill"
        class={`${fade()} ${idle() ? "opacity-0" : "opacity-100"}`}
      />
      <View
        testID={`${props.testIdPrefix}-bar-${props.peer.id}`}
        class={`absolute left-0 h-0.5 w-4 ${props.below === true ? "top-0" : "bottom-0"} rounded-full ${fade()} ${idle() ? "opacity-100" : "opacity-0"}`}
        style={{ backgroundColor: tone(resolvePeerTone(props.peer.color)) }}
      />
    </View>
  );
}
