// The subscriptions the page follows, over the current transport's `subscribe`. A refusal or a broken stream ends one;
// one the transport could not open at all is asked for again after reconnectDelayMs.
import { BizCode, type ChannelEvent, type NoteEvent, type NoteId, type NotePresenceEvent, type SuggestionEvent } from "@vibevalley/protocol";
import type { SubscriptionName, SubscriptionTypes } from "@vibevalley/protocol/api";

import { transport } from "./transport";

/** The wait before connecting again after a connection could not be opened: 500 ms, growing by half each time, at most 5 s. */
const reconnectDelayMs = (attempt: number) => Math.min(500 * 1.5 ** attempt, 5000);

/** VibeValley's ServiceUnavailable: the bridge had no server to ask. */
const unreachable = BizCode.ServiceUnavailable;

/** Each event of one subscription until stop() is called, or until the server ends or refuses it. A subscription that
 * could not be opened is tried again, with the same payload, after reconnectDelayMs. Events come typed by the transport
 * (trusted over the bridge, decoded by `validated` over a remote link). */
function subscribe<N extends SubscriptionName>(
  name: N,
  payload: SubscriptionTypes[N]["payload"],
  on: (e: SubscriptionTypes[N]["event"]) => void,
  ended?: () => void,
): () => void {
  let stopped = false;
  let stop: (() => void) | undefined;
  let again: ReturnType<typeof setTimeout> | undefined;
  const open = (attempt: number) => {
    let done = false;
    const finish = (retry: boolean) => {
      if (done) return;
      done = true;
      stop?.();
      stop = undefined;
      if (stopped) return;
      if (retry) again = setTimeout(() => !stopped && open(attempt + 1), reconnectDelayMs(attempt));
      else ended?.();
    };
    stop = transport().subscribe(
      name,
      payload,
      (event) => {
        if (!done && !stopped) on(event);
      },
      (why) => finish(why?.bizCode === unreachable),
    );
  };
  open(0);
  return () => {
    stopped = true;
    clearTimeout(again);
    stop?.();
    stop = undefined;
  };
}

export const followChannel = (id: string, after: number, on: (e: ChannelEvent) => void, ended: () => void) =>
  subscribe("channel.follow", { id, after }, on, ended);

/** A note directory's file changes after this seq, then each committed batch from now on. */
export const followNote = (id: NoteId, after: number, on: (e: NoteEvent) => void, ended?: () => void) => subscribe("note.follow", { id, after }, on, ended);

/** A note's suggestions as they now are, then the whole list after each change. */
export const followSuggestions = (id: NoteId, on: (e: SuggestionEvent) => void, ended?: () => void) => subscribe("note.suggestion.follow", { id }, on, ended);

/** A note's ephemeral live presence peers as a snapshot, then incremental upserts and removals. */
export const followNotePresence = (id: NoteId, on: (e: NotePresenceEvent) => void, ended?: () => void) => subscribe("note.presence.follow", { id }, on, ended);
