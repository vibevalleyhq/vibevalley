import { effect, signal, untracked, View } from "nsh";

import type { HostLiveVoicePhase } from "@vibevalley/protocol";

import { Icon } from "../../../design/Icon";
import { motionClass, motionOff } from "../../../design/motion";
import { mix, tone } from "../../../design/tone";
import { useInterval } from "../../../infra/base/timer";

type ToneKey = "accent" | "leaf" | "water" | "wheat" | "berry" | "idle" | "ink";

const ORB_TONES: Record<HostLiveVoicePhase, ToneKey> = {
  idle: "idle",
  connecting: "water",
  live: "leaf",
  stopping: "wheat",
};

const CORE_BG_CLASSES: Record<ToneKey, string> = {
  accent: "bg-accent",
  leaf: "bg-leaf",
  water: "bg-water",
  wheat: "bg-wheat",
  berry: "bg-berry",
  idle: "bg-side",
  ink: "bg-ink",
};

const clampLevel = (value: number): number => (Number.isFinite(value) ? Math.max(0, Math.min(1, value)) : 0);

/**
 * Ambient breathing orb for MOSS Live voice calls, driven by call phase and live mic amplitude
 * and strictly quantized when reduced motion is enabled.
 */
export function VoiceOrb(props: { phase: HostLiveVoicePhase; muted: boolean; micLevel: number; size?: number }) {
  const reduced = () => motionOff();
  const level = () => (props.phase === "live" && !props.muted ? clampLevel(props.micLevel) : 0);
  const orbTone = (): ToneKey => (props.phase === "live" && props.muted ? "berry" : ORB_TONES[props.phase]);
  const baseSize = () => props.size ?? 88;
  const ringScale = () => (reduced() ? 1 : props.phase === "live" ? 1 + level() * 0.24 : props.phase === "connecting" ? 1.08 : 0.96);
  const haloOpacity = () => {
    if (props.phase === "idle") return 0.14;
    if (props.phase === "live" && props.muted) return 0.2;
    return props.phase === "live" ? 0.2 + level() * 0.34 : 0.22;
  };
  const iconName = () => {
    if (props.phase === "live") return props.muted ? "stop" : "realtime";
    if (props.phase === "connecting") return "call";
    return "audio";
  };
  const iconTone = () => (props.phase === "idle" ? "muted" : "page");

  return (
    <View
      testID="voice-orb"
      accessibilityLabel={`voice orb ${props.phase}${props.muted ? " muted" : ""}`}
      class="items-center justify-center"
      style={{ width: baseSize() + 28, height: baseSize() + 28 }}
    >
      <View
        class={`absolute inset-0 items-center justify-center rounded-full ${motionClass("transition-transform duration-150")}`}
        style={{
          backgroundColor: mix(orbTone(), haloOpacity()),
          transform: reduced() ? undefined : [{ scale: ringScale() }],
        }}
      />
      <View
        class="absolute rounded-full border border-line"
        style={{
          width: baseSize() + 12,
          height: baseSize() + 12,
          backgroundColor: mix(orbTone(), props.phase === "idle" ? 0.08 : 0.14 + level() * 0.18),
        }}
      />
      <View
        class={`items-center justify-center rounded-full border border-line-strong ${CORE_BG_CLASSES[orbTone()]}`}
        style={{
          width: baseSize() - 16,
          height: baseSize() - 16,
          backgroundColor: props.phase === "idle" ? tone("elevated") : tone(orbTone()),
        }}
      >
        <Icon name={iconName()} size={22} tone={iconTone()} />
      </View>
    </View>
  );
}

export type WaveformVariant = "default" | "compact" | "strip";

/**
 * Live microphone amplitude bars showing a rolling historical energy window (`0..1`),
 * resting as low dots on silence and respecting semantic theme tokens and `reduceMotion`.
 */
export function MicWaveform(props: {
  level: number;
  active: boolean;
  muted?: boolean;
  compact?: boolean;
  variant?: WaveformVariant;
  bars?: number;
  tone?: ToneKey;
  testid?: string;
  label?: string;
}) {
  const mode = (): WaveformVariant => props.variant ?? (props.compact === true ? "compact" : "default");
  const count = () => {
    if (props.bars !== undefined) return Math.max(3, props.bars);
    switch (mode()) {
      case "strip":
        return 32;
      case "compact":
        return 12;
      case "default":
        return 16;
    }
  };
  const items = () => Array.from({ length: count() }, (_, i) => i);
  const energy = () => (props.active && props.muted !== true ? clampLevel(props.level) : 0);
  const reduced = () => motionOff();
  const history = signal<readonly number[]>([]);
  let peakSinceTick = 0;

  const pushSample = () => {
    const current = clampLevel(untracked(() => props.level));
    const sample = Math.max(peakSinceTick, current);
    peakSinceTick = 0;
    const total = untracked(count);
    const prev = untracked(history);
    const next = prev.length >= total ? [...prev.slice(prev.length - total + 1), sample] : [...prev, sample];
    history.set(next);
  };

  effect(() => {
    const active = props.active && props.muted !== true && !reduced();
    const lvl = clampLevel(props.level);
    if (!active) {
      peakSinceTick = 0;
      if (untracked(history).length > 0) history.set([]);
      return;
    }
    if (lvl > peakSinceTick) peakSinceTick = lvl;
    if (untracked(history).length === 0) {
      pushSample();
    }
  });

  useInterval(() => {
    if (!untracked(() => props.active && props.muted !== true && !reduced())) return;
    pushSample();
  }, 70);

  const barTone = (): ToneKey => {
    if (props.muted === true) return "berry";
    if (!props.active) return "idle";
    return props.tone ?? (mode() === "strip" ? "ink" : "leaf");
  };

  const barMetrics = (index: number): { height: number; opacity: number } => {
    const total = count();
    const variant = mode();
    const min = variant === "default" ? 4 : 3;
    const span = variant === "compact" ? 12 : variant === "strip" ? 21 : 24;
    if (!props.active || props.muted === true) {
      return { height: min, opacity: props.muted === true ? 0.6 : 0.45 };
    }
    if (reduced()) {
      const lvl = energy();
      if (lvl <= 0.015) return { height: min, opacity: 0.45 };
      const shape = 0.35 + 0.65 * Math.sin((Math.PI * (index + 0.5)) / total);
      const level = Math.min(1, lvl * shape);
      return {
        height: Math.round(min + span * level),
        opacity: 0.55 + level * 0.45,
      };
    }
    const hist = history();
    const offset = total - hist.length;
    const sample = index < offset ? 0 : (hist[index - offset] ?? 0);
    if (sample <= 0.015) {
      return { height: min, opacity: 0.45 };
    }
    const shaped = Math.min(1, Math.max(0.08, Math.pow(sample, 0.85)));
    return {
      height: Math.round(min + span * shaped),
      opacity: 0.6 + shaped * 0.4,
    };
  };

  const containerClass = () => {
    switch (mode()) {
      case "compact":
        return "h-4 gap-0.5";
      case "strip":
        return "h-7 gap-1";
      case "default":
        return "h-8 gap-1";
    }
  };

  const barWidthClass = () => (mode() === "default" ? "w-1" : "w-0.5");

  return (
    <View testID={props.testid ?? "mic-waveform"} accessibilityLabel={props.label} class={`flex-row items-center ${containerClass()}`}>
      <Each of={items()} key={(i) => i}>
        {(i) => {
          const metrics = () => barMetrics(i());
          return (
            <View
              testID={`${props.testid ?? "mic-waveform"}-bar-${i()}`}
              class={`rounded-full ${barWidthClass()} ${motionClass("transition-opacity duration-75")}`}
              style={{
                height: metrics().height,
                backgroundColor: tone(barTone()),
                opacity: metrics().opacity,
              }}
            />
          );
        }}
      </Each>
    </View>
  );
}
