export * from "./shapes.gen";

import type { ParticipantId } from "./shapes.gen";

export const agentParticipant = (profile: string): ParticipantId => `agent:${profile}`;

export const isHumanParticipant = (id: string): boolean => id.startsWith("user:");
export const participantRawId = (id: string): string => {
  const idx = id.indexOf(":");
  return idx >= 0 ? id.slice(idx + 1) : id;
};

/** Times are Unix milliseconds. */
export const dayMs = 86400000;
