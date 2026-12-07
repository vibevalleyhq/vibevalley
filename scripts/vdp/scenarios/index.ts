import type { VdpScenario } from "@vibevalley/vdp";

import { acceptanceScenario } from "./acceptance.ts";
import { agentPlayScenario } from "./agent-play.ts";
import { baseInteractionScenario } from "./base-interaction.ts";
import { chatSessionScenario } from "./chat-session.ts";
import { chatScenario } from "./chat.ts";
import { codeScenario } from "./code.ts";
import { dashboardScenario } from "./dashboard.ts";
import { dismissLayersScenario } from "./dismiss-layers.ts";
import { docEditorScenario } from "./doc-editor.ts";
import { docInteractionScenario } from "./doc-interaction.ts";
import { docTreeScenario } from "./doc-tree.ts";
import { issueActivityScenario } from "./issue-activity.ts";
import { issuesScenario } from "./issues.ts";
import { leaksScenario } from "./leaks.ts";
import { libraryScenario } from "./library.ts";
import { noteScenario } from "./note.ts";
import { perfBaselineScenario } from "./perf-baseline.ts";
import { routeSwitchScenario } from "./route-switch.ts";
import { settingsScenario } from "./settings.ts";
import { videoScenario } from "./video.ts";
import { whiteboardCollabScenario } from "./whiteboard-collab.ts";
import { whiteboardInteractionScenario } from "./whiteboard-interaction.ts";
import { whiteboardMeetingScenario } from "./whiteboard-meeting.ts";

export const SCENARIOS: Readonly<Record<string, VdpScenario>> = {
  [noteScenario.id]: noteScenario,
  [docEditorScenario.id]: docEditorScenario,
  [docInteractionScenario.id]: docInteractionScenario,
  [docTreeScenario.id]: docTreeScenario,
  [baseInteractionScenario.id]: baseInteractionScenario,
  [dismissLayersScenario.id]: dismissLayersScenario,
  [issuesScenario.id]: issuesScenario,
  [issueActivityScenario.id]: issueActivityScenario,
  [acceptanceScenario.id]: acceptanceScenario,
  [chatScenario.id]: chatScenario,
  [chatSessionScenario.id]: chatSessionScenario,
  [codeScenario.id]: codeScenario,
  [libraryScenario.id]: libraryScenario,
  [dashboardScenario.id]: dashboardScenario,
  [settingsScenario.id]: settingsScenario,
  [videoScenario.id]: videoScenario,
  [agentPlayScenario.id]: agentPlayScenario,
  [leaksScenario.id]: leaksScenario,
  [perfBaselineScenario.id]: perfBaselineScenario,
  [routeSwitchScenario.id]: routeSwitchScenario,
  [whiteboardCollabScenario.id]: whiteboardCollabScenario,
  [whiteboardInteractionScenario.id]: whiteboardInteractionScenario,
  [whiteboardMeetingScenario.id]: whiteboardMeetingScenario,
};

export function listScenarios(): readonly VdpScenario[] {
  return Object.values(SCENARIOS);
}
