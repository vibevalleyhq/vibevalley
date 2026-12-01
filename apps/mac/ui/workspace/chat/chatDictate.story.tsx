import "../../infra/polyfill";
import { mount, signal } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { EMPTY_CHAT } from "@vibevalley/protocol/store";

import { dictateSlot } from "../../features/voice";
import { scenarios } from "../../fixtures/scenarios";
import { fixtureTransport } from "../../infra/fixtures";
import { setLink } from "../../infra/transport";
import { ChatComposer } from "./ChatComposer";

setLocale("en");

// The host's recognizer: it hears "check" then "the logs" while listening, and settles on both when stopped.
let active = false;
const listening = { phase: "listening" as const, micLevel: 0.6, text: "check", partial: "the logs", problem: null };
const settled = { phase: "idle" as const, micLevel: 0, text: "check the logs", partial: "", problem: null };
setLink(
  fixtureTransport({
    state: scenarios.typical.state,
    responses: {
      ...scenarios.typical.responses,
      "host.asrStart": () => {
        active = true;
        return { ...listening, text: "", partial: "check" };
      },
      "host.asrState": () => (active ? listening : settled),
      "host.asrStop": () => {
        active = false;
        return settled;
      },
    },
  }),
);

const draft = signal("");
const focused = signal(false);
const noop = () => {};

mount(() => (
  <ChatComposer
    dictate={dictateSlot}
    errorText={undefined}
    onClearError={noop}
    latestTodos={undefined}
    effectivePhase="ready"
    composerFocused={focused()}
    onComposerFocusChange={(v) => focused.set(v)}
    attachedFiles={[]}
    onRemoveAttachment={noop}
    onPickAttachment={noop}
    onPasteFiles={noop}
    draft={draft()}
    onDraftChange={(v) => draft.set(v)}
    canSend={draft().trim() !== ""}
    onSend={() => draft.set("")}
    onStop={noop}
    sessionId="sess-dictate"
    runtime="claude"
    runtimes={[]}
    currentRuntime={undefined}
    currentRuntimeLabel="Claude Code"
    model=""
    currentModels={[]}
    modelTriggerLabel="Model"
    effortOptions={[]}
    effectiveThoughtLevel={undefined}
    onSelectRuntime={noop}
    onSelectModel={noop}
    onSelectEffort={noop}
    swarm={undefined}
    swarmOpen={false}
    onToggleSwarm={noop}
    telemetry={EMPTY_CHAT.telemetry}
    telemetryOpen={false}
    onTelemetryOpenChange={noop}
    permissionMode="acceptEdits"
    onSelectPermissionMode={noop}
    commands={[]}
    onSlashAction={noop}
  />
));
