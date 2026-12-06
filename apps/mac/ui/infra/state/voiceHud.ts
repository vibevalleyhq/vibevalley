import { signal } from "nsh";

import type { HostLiveVoiceState } from "@vibevalley/protocol";

const IDLE_VOICE_STATE: HostLiveVoiceState = {
  phase: "idle",
  muted: false,
  micLevel: 0,
  problem: null,
  heard: "",
  said: "",
};

/** Global floating voice trajectory HUD open state. */
export const voiceHudOpen = signal(false);

/** Latest live voice snapshot observed globally across all surfaces. */
export const voiceHudState = signal<HostLiveVoiceState>(IDLE_VOICE_STATE);

export function openVoiceHud(): void {
  voiceHudOpen.set(true);
}

export function closeVoiceHud(): void {
  voiceHudOpen.set(false);
}

export function voiceHudStepCount(): number {
  return voiceHudState().trajectory?.shown.length ?? 0;
}

export function setVoiceHudState(next: HostLiveVoiceState): void {
  voiceHudState.set(next);
}
