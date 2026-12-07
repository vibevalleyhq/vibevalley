import { signal, untracked } from "nsh";

import type { HostLiveVoiceState } from "@vibevalley/protocol";

const IDLE_VOICE_STATE: HostLiveVoiceState = {
  phase: "idle",
  muted: false,
  micLevel: 0,
  problem: null,
  heard: "",
  said: "",
  turnPhase: "idle",
  reconnectAttempt: 0,
  micSilentWarning: false,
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

function sameVoiceSnapshot(a: HostLiveVoiceState, b: HostLiveVoiceState): boolean {
  if (
    a.phase !== b.phase ||
    a.muted !== b.muted ||
    a.micLevel !== b.micLevel ||
    a.problem !== b.problem ||
    a.heard !== b.heard ||
    a.said !== b.said ||
    a.turnPhase !== b.turnPhase ||
    a.reconnectAttempt !== b.reconnectAttempt ||
    a.micSilentWarning !== b.micSilentWarning
  ) {
    return false;
  }
  const aSteps = a.trajectory?.shown;
  const bSteps = b.trajectory?.shown;
  if (aSteps === bSteps) return true;
  if (!aSteps || !bSteps || aSteps.length !== bSteps.length) return false;
  if (aSteps.length === 0) return true;
  const aLast = aSteps[aSteps.length - 1];
  const bLast = bSteps[bSteps.length - 1];
  return aLast?.seq === bLast?.seq && aLast?.text === bLast?.text;
}

export function setVoiceHudState(next: HostLiveVoiceState): void {
  if (sameVoiceSnapshot(untracked(voiceHudState), next)) return;
  voiceHudState.set(next);
}
