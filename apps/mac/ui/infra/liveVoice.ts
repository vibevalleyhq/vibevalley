import { cleanup, effect, signal, untracked, type Accessor } from "nsh";

import type { HostLiveVoiceState } from "@vibevalley/protocol";

import { api, reasonOf } from "./api";
import { openVoiceHud, setVoiceHudState, voiceHudState } from "./state/voiceHud";
import { reportIgnored } from "./uiLogger";

export interface UseLiveVoiceOptions {
  /** Stable owner ID (or accessor when tied to a reactive note/session ID). */
  readonly id: string | Accessor<string>;
  /** Legacy option kept optional; polling is owned by the global voice HUD singleton. */
  readonly pollMs?: number | undefined;
  /** Legacy option kept optional; polling is owned by the global voice HUD singleton. */
  readonly pollWhile?: (() => boolean) | undefined;
  /** Called whenever a voice RPC fails. */
  readonly onError?: ((reason: string) => void) | undefined;
  /** Called on every applied snapshot. */
  readonly onSnapshot?: ((snap: HostLiveVoiceState) => void) | undefined;
}

export interface LiveVoiceController {
  readonly state: Accessor<HostLiveVoiceState>;
  readonly busy: Accessor<boolean>;
  readonly active: () => boolean;
  readonly start: () => Promise<void>;
  readonly stop: () => Promise<void>;
  readonly setMuted: (muted: boolean) => Promise<void>;
  readonly toggleMute: () => Promise<void>;
  readonly say: (text: string) => Promise<void>;
}

const globalBusy = signal(false);
let globalStarting = false;

/**
 * Shared global MOSS Live voice call controller used by WhiteboardView, ChatPage, NativeCall, and FarmPhone.
 *
 * Calls live at app scope (not component scope): navigating across pages or whiteboards keeps the call alive
 * and hands off scene context seamlessly without duplicate per-component polling intervals.
 */
export function useLiveVoice(options: UseLiveVoiceOptions): LiveVoiceController {
  const resolveId = () => (typeof options.id === "function" ? options.id() : options.id);
  let disposed = false;

  if (options.onSnapshot) {
    const notify = options.onSnapshot;
    effect(() => {
      const snap = voiceHudState();
      if (!disposed) notify(snap);
    });
  }

  cleanup(() => {
    disposed = true;
  });

  const active = () => voiceHudState().phase !== "idle";

  const start = async () => {
    if (globalBusy() || globalStarting) return;
    // Seamless cross-surface handoff: if a call is already active on another surface, surface its HUD instead of failing.
    if (untracked(voiceHudState).phase !== "idle") {
      openVoiceHud();
      return;
    }
    const id = resolveId();
    globalBusy.set(true);
    globalStarting = true;
    try {
      const next = await api.host.voiceStart({ id });
      setVoiceHudState(next);
      if (next.phase !== "idle") openVoiceHud();
    } catch (err) {
      if (!disposed) options.onError?.(reasonOf(err));
    } finally {
      globalStarting = false;
      globalBusy.set(false);
    }
  };

  const stop = async () => {
    if (!globalStarting && !active()) return;
    globalBusy.set(true);
    try {
      const next = await api.host.voiceStop({});
      setVoiceHudState(next);
    } catch (err) {
      reportIgnored("live-voice-stop", err);
    } finally {
      globalBusy.set(false);
    }
  };

  const setMuted = async (muted: boolean) => {
    if (globalBusy() || untracked(voiceHudState).phase !== "live") return;
    globalBusy.set(true);
    try {
      const next = await api.host.voiceMute({ muted });
      setVoiceHudState(next);
    } catch (err) {
      if (!disposed) options.onError?.(reasonOf(err));
    } finally {
      globalBusy.set(false);
    }
  };

  const toggleMute = () => setMuted(!untracked(voiceHudState).muted);

  const say = async (text: string) => {
    const trimmed = text.trim();
    if (!trimmed || untracked(voiceHudState).phase !== "live") return;
    try {
      const next = await api.host.voiceSay({ text: trimmed });
      setVoiceHudState(next);
    } catch (err) {
      if (!disposed) options.onError?.(reasonOf(err));
    }
  };

  return { state: voiceHudState, busy: globalBusy, active, start, stop, setMuted, toggleMute, say };
}
