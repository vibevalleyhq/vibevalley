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

export function toggleVoiceHud(): void {
  voiceHudOpen.set(!voiceHudOpen());
}

export function voiceHudStepCount(): number {
  return voiceHudState().trajectory?.shown.length ?? 0;
}

export function setVoiceHudState(next: HostLiveVoiceState): void {
  voiceHudState.set(next);
}

const activeCanvasTokens = signal<ReadonlySet<string>>(new Set());

/** Ref-counted tracker for mounted native Metal whiteboard viewports (safe across keep-alive tabs). */
export function setNativeCanvasLease(token: string, active: boolean): void {
  const prev = activeCanvasTokens();
  if (active === prev.has(token)) return;
  const next = new Set(prev);
  if (active) next.add(token);
  else next.delete(token);
  activeCanvasTokens.set(next);
}

/** True while at least one native Metal whiteboard viewport is active on screen. */
export function nativeCanvasActive(): boolean {
  return activeCanvasTokens().size > 0;
}
