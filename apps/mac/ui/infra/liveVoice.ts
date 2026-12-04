import { cleanup, signal, type Accessor } from "nsh";

import type { HostLiveVoiceState } from "@vibevalley/protocol";

import { api, reasonOf } from "./api";
import { useInterval } from "./base/timer";
import { reportIgnored } from "./uiLogger";

const IDLE_VOICE_STATE: HostLiveVoiceState = {
  phase: "idle",
  muted: false,
  micLevel: 0,
  problem: null,
  heard: "",
  said: "",
};

export interface UseLiveVoiceOptions {
  /** Stable owner ID (or accessor when tied to a reactive note/session ID). */
  readonly id: string | Accessor<string>;
  /** Polling interval in ms while a call is active (default 200ms). */
  readonly pollMs?: number | undefined;
  /** Also poll when idle (e.g. to detect an already-active call owned by the same ID). */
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
}

/** Shared MOSS Live voice call controller used by WhiteboardMeetingBar, NativeCall, and FarmPhone. */
export function useLiveVoice(options: UseLiveVoiceOptions): LiveVoiceController {
  const state = signal<HostLiveVoiceState>(IDLE_VOICE_STATE);
  const busy = signal(false);
  const resolveId = () => (typeof options.id === "function" ? options.id() : options.id);

  let polling = false;
  let disposed = false;
  let starting = false;

  const apply = (snap: HostLiveVoiceState) => {
    if (disposed) return;
    state.set(snap);
    options.onSnapshot?.(snap);
  };

  const active = () => state().phase !== "idle";

  const start = async () => {
    if (busy() || starting || active()) return;
    const id = resolveId();
    busy.set(true);
    starting = true;
    try {
      const next = await api.host.voiceStart({ id });
      if (disposed) {
        await api.host.voiceStop({ id }).catch((err) => reportIgnored("live-voice-stop-after-dispose", err));
        return;
      }
      apply(next);
    } catch (err) {
      if (!disposed) options.onError?.(reasonOf(err));
    } finally {
      starting = false;
      if (!disposed) busy.set(false);
    }
  };

  const stop = async () => {
    if (!starting && !active()) return;
    const id = resolveId();
    busy.set(true);
    try {
      const next = await api.host.voiceStop({ id });
      apply(next);
    } catch (err) {
      reportIgnored("live-voice-stop", err);
    } finally {
      if (!disposed) busy.set(false);
    }
  };

  const setMuted = async (muted: boolean) => {
    if (busy() || state().phase !== "live") return;
    const id = resolveId();
    busy.set(true);
    try {
      const next = await api.host.voiceMute({ id, muted });
      apply(next);
    } catch (err) {
      if (!disposed) options.onError?.(reasonOf(err));
    } finally {
      if (!disposed) busy.set(false);
    }
  };

  const toggleMute = () => setMuted(!state().muted);

  useInterval(() => {
    const shouldPoll = active() || (options.pollWhile?.() ?? false);
    if (!shouldPoll || polling || disposed) return;
    polling = true;
    void api.host
      .voiceState({ id: resolveId() })
      .then((snap) => apply(snap))
      .catch((err) => {
        if (!disposed && active()) options.onError?.(reasonOf(err));
        else reportIgnored("live-voice-poll", err);
      })
      .finally(() => {
        polling = false;
      });
  }, options.pollMs ?? 200);

  cleanup(() => {
    disposed = true;
    if (starting || active()) {
      void api.host.voiceStop({ id: resolveId() }).catch((err) => reportIgnored("live-voice-cleanup", err));
    }
  });

  return { state, busy, active, start, stop, setMuted, toggleMute };
}
