import { t } from "@vibevalley/i18n";
import type { NoteId } from "@vibevalley/protocol";

import { tone } from "../../design/tone";
import { api } from "../../infra/api";

export interface MeetingTranscriptEntry {
  readonly id: string;
  readonly act: number;
  readonly speakerId: string;
  readonly speakerName: string;
  readonly speakerAvatar?: string | undefined;
  readonly tone: "idle" | "water" | "leaf" | "wheat" | "berry";
  readonly text: string;
  readonly timestampLabel: string;
}

export interface MeetingDemoProgress {
  readonly running: boolean;
  readonly paused: boolean;
  readonly stepIndex: number;
  readonly totalSteps: number;
  readonly act: number;
  readonly actTitle: string;
  readonly transcript: readonly MeetingTranscriptEntry[];
}

interface DemoPeer {
  readonly id: string;
  readonly name: () => string;
  readonly avatar: string;
  readonly color: string;
  readonly tone: "idle" | "water" | "leaf" | "wheat" | "berry";
}

const PEER_HOST: DemoPeer = {
  id: "user:host",
  name: () => t("web.note.whiteboard.meeting.demo.hostName"),
  avatar: "a_cat",
  color: tone("muted"),
  tone: "wheat",
};
const PEER_MOSS: DemoPeer = {
  id: "agent:moss-live",
  name: () => "MOSS Live",
  avatar: "a_owl",
  color: tone("water"),
  tone: "water",
};
const PEER_ANTIGRAVITY: DemoPeer = {
  id: "agent:antigravity",
  name: () => "Antigravity",
  avatar: "a_bear",
  color: tone("berry"),
  tone: "berry",
};
const PEER_CLAUDE: DemoPeer = {
  id: "agent:claude-code",
  name: () => "Claude Code",
  avatar: "a_fox",
  color: tone("leaf"),
  tone: "leaf",
};

interface DemoStep {
  readonly act: number;
  readonly actTitle: () => string;
  readonly timestampLabel: string;
  readonly speaker: DemoPeer;
  readonly transcript: () => string;
  readonly delayAfterMs: number;
  readonly cursor?: {
    readonly peer: DemoPeer;
    readonly x: number;
    readonly y: number;
    readonly status: () => string;
    readonly selector?: string;
  };
  readonly run?: (noteId: NoteId) => Promise<void>;
}

async function movePeer(noteId: NoteId, peer: DemoPeer, x: number, y: number, status: string, selector?: string): Promise<void> {
  await api.note.presence.update({
    id: noteId,
    presence: {
      id: peer.id,
      name: peer.name(),
      avatar: peer.avatar,
      color: peer.color,
      kind: selector ? "highlight" : "cursor",
      x,
      y,
      ...(selector ? { nodeId: selector, selector } : {}),
      status,
      path: "structure/board.json",
      updatedAt: Date.now(),
    },
  });
}

async function clearDemoPeers(noteId: NoteId): Promise<void> {
  for (const peer of [PEER_MOSS, PEER_ANTIGRAVITY, PEER_CLAUDE]) {
    try {
      await api.note.presence.update({ id: noteId, peerId: peer.id });
    } catch {
      // Best-effort cleanup when demo ends or cancels.
    }
  }
}

const DEMO_STEPS: readonly DemoStep[] = [
  {
    act: 1,
    actTitle: () => t("web.note.whiteboard.meeting.demo.act1"),
    timestampLabel: "00:02",
    speaker: PEER_HOST,
    transcript: () => t("web.note.whiteboard.meeting.demo.s1Text"),
    delayAfterMs: 1400,
    cursor: { peer: PEER_MOSS, x: 160, y: 120, status: () => t("web.note.whiteboard.meeting.demo.s1Status") },
    run: async (id) => {
      await api.note.canvas.addSticky({
        id,
        stickyId: "demo_stk_incident",
        category: "risk",
        title: t("web.note.whiteboard.meeting.demo.s1Title"),
        body: t("web.note.whiteboard.meeting.demo.s1Body"),
        x: 100,
        y: 120,
      });
    },
  },
  {
    act: 1,
    actTitle: () => t("web.note.whiteboard.meeting.demo.act1"),
    timestampLabel: "00:06",
    speaker: PEER_MOSS,
    transcript: () => t("web.note.whiteboard.meeting.demo.s2Text"),
    delayAfterMs: 1400,
    cursor: { peer: PEER_MOSS, x: 420, y: 120, status: () => t("web.note.whiteboard.meeting.demo.s2Status") },
    run: async (id) => {
      await api.note.canvas.addSticky({
        id,
        stickyId: "demo_stk_goal",
        category: "topic",
        title: t("web.note.whiteboard.meeting.demo.s2Title"),
        body: t("web.note.whiteboard.meeting.demo.s2Body"),
        x: 380,
        y: 120,
      });
    },
  },
  {
    act: 2,
    actTitle: () => t("web.note.whiteboard.meeting.demo.act2"),
    timestampLabel: "00:11",
    speaker: PEER_ANTIGRAVITY,
    transcript: () => t("web.note.whiteboard.meeting.demo.s3Text"),
    delayAfterMs: 1600,
    cursor: { peer: PEER_ANTIGRAVITY, x: 460, y: 310, status: () => t("web.note.whiteboard.meeting.demo.s3Status") },
    run: async (id) => {
      await api.note.canvas.drawFlowchart({
        id,
        frameId: "demo_flow_frame",
        direction: "lr",
        nodes: [
          {
            id: "demo_n_client",
            title: t("web.note.whiteboard.meeting.demo.nClient"),
            body: t("web.note.whiteboard.meeting.demo.nClientBody"),
            badge: "Edge",
            fill: "leaf",
          },
          {
            id: "demo_n_gw",
            title: t("web.note.whiteboard.meeting.demo.nGw"),
            body: t("web.note.whiteboard.meeting.demo.nGwBody"),
            badge: "Gateway",
            fill: "water",
          },
          {
            id: "demo_n_lock",
            title: t("web.note.whiteboard.meeting.demo.nLock"),
            body: t("web.note.whiteboard.meeting.demo.nLockBody"),
            badge: "Mutex",
            fill: "wheat",
          },
        ],
        edges: [
          { id: "demo_e_client_gw", from: "demo_n_client", to: "demo_n_gw", label: t("web.note.whiteboard.meeting.demo.eClientGw") },
          { id: "demo_e_gw_lock", from: "demo_n_gw", to: "demo_n_lock", label: t("web.note.whiteboard.meeting.demo.eGwLock") },
        ],
      });
    },
  },
  {
    act: 2,
    actTitle: () => t("web.note.whiteboard.meeting.demo.act2"),
    timestampLabel: "00:16",
    speaker: PEER_ANTIGRAVITY,
    transcript: () => t("web.note.whiteboard.meeting.demo.s4Text"),
    delayAfterMs: 1800,
    cursor: { peer: PEER_ANTIGRAVITY, x: 900, y: 330, status: () => t("web.note.whiteboard.meeting.demo.s4Status") },
    run: async (id) => {
      await api.note.canvas.drawFlowchart({
        id,
        frameId: "demo_flow_frame",
        direction: "lr",
        nodes: [
          {
            id: "demo_n_client",
            title: t("web.note.whiteboard.meeting.demo.nClient"),
            body: t("web.note.whiteboard.meeting.demo.nClientBody"),
            badge: "Edge",
            fill: "leaf",
          },
          {
            id: "demo_n_gw",
            title: t("web.note.whiteboard.meeting.demo.nGw"),
            body: t("web.note.whiteboard.meeting.demo.nGwBody"),
            badge: "Gateway",
            fill: "water",
          },
          {
            id: "demo_n_lock",
            title: t("web.note.whiteboard.meeting.demo.nLock"),
            body: t("web.note.whiteboard.meeting.demo.nLockBody"),
            badge: "Mutex",
            fill: "wheat",
          },
          {
            id: "demo_n_idp",
            title: t("web.note.whiteboard.meeting.demo.nIdp"),
            body: t("web.note.whiteboard.meeting.demo.nIdpBody"),
            badge: "Auth",
            fill: "violet",
          },
          {
            id: "demo_n_queue",
            title: t("web.note.whiteboard.meeting.demo.nQueue"),
            body: t("web.note.whiteboard.meeting.demo.nQueueBody"),
            fill: "wheat",
          },
          {
            id: "demo_n_store",
            title: t("web.note.whiteboard.meeting.demo.nStore"),
            body: t("web.note.whiteboard.meeting.demo.nStoreBody"),
            badge: "Store",
            fill: "water",
          },
        ],
        edges: [
          { id: "demo_e_client_gw", from: "demo_n_client", to: "demo_n_gw", label: t("web.note.whiteboard.meeting.demo.eClientGw") },
          { id: "demo_e_gw_lock", from: "demo_n_gw", to: "demo_n_lock", label: t("web.note.whiteboard.meeting.demo.eGwLock") },
          { id: "demo_e_lock_idp", from: "demo_n_lock", to: "demo_n_idp", label: t("web.note.whiteboard.meeting.demo.eLockIdp") },
          { id: "demo_e_idp_store", from: "demo_n_idp", to: "demo_n_store", label: t("web.note.whiteboard.meeting.demo.eIdpStore") },
          { id: "demo_e_gw_queue", from: "demo_n_gw", to: "demo_n_queue", label: t("web.note.whiteboard.meeting.demo.eGwQueue") },
          { id: "demo_e_queue_store", from: "demo_n_queue", to: "demo_n_store", label: t("web.note.whiteboard.meeting.demo.eQueueStore") },
        ],
      });
    },
  },
  {
    act: 3,
    actTitle: () => t("web.note.whiteboard.meeting.demo.act3"),
    timestampLabel: "00:22",
    speaker: PEER_CLAUDE,
    transcript: () => t("web.note.whiteboard.meeting.demo.s5Text"),
    delayAfterMs: 1600,
    cursor: { peer: PEER_CLAUDE, x: 240, y: 620, status: () => t("web.note.whiteboard.meeting.demo.s5Status") },
    run: async (id) => {
      await api.note.canvas.addSticky({
        id,
        stickyId: "demo_stk_risk_lock",
        category: "risk",
        title: t("web.note.whiteboard.meeting.demo.s5Title"),
        body: t("web.note.whiteboard.meeting.demo.s5Body"),
        x: 100,
        y: 620,
      });
      await api.note.canvas.addSticky({
        id,
        stickyId: "demo_stk_risk_replay",
        category: "risk",
        title: t("web.note.whiteboard.meeting.demo.s5Title2"),
        body: t("web.note.whiteboard.meeting.demo.s5Body2"),
        x: 380,
        y: 620,
      });
      await api.note.canvas.addSticky({
        id,
        stickyId: "demo_stk_risk_bp",
        category: "risk",
        title: t("web.note.whiteboard.meeting.demo.s5Title3"),
        body: t("web.note.whiteboard.meeting.demo.s5Body3"),
        x: 660,
        y: 620,
      });
    },
  },
  {
    act: 4,
    actTitle: () => t("web.note.whiteboard.meeting.demo.act4"),
    timestampLabel: "00:29",
    speaker: PEER_HOST,
    transcript: () => t("web.note.whiteboard.meeting.demo.s6Text"),
    delayAfterMs: 1800,
    cursor: { peer: PEER_MOSS, x: 960, y: 620, status: () => t("web.note.whiteboard.meeting.demo.s6Status") },
    run: async (id) => {
      await api.note.canvas.addSticky({
        id,
        stickyId: "demo_stk_dec_1",
        category: "decision",
        title: t("web.note.whiteboard.meeting.demo.s6Dec"),
        body: t("web.note.whiteboard.meeting.demo.s6DecBody"),
        x: 660,
        y: 120,
      });
      await api.note.canvas.addSticky({
        id,
        stickyId: "demo_stk_todo_1",
        category: "todo",
        title: t("web.note.whiteboard.meeting.demo.s6Todo1"),
        body: t("web.note.whiteboard.meeting.demo.s6Todo1Body"),
        x: 940,
        y: 620,
      });
      await api.note.canvas.addSticky({
        id,
        stickyId: "demo_stk_todo_2",
        category: "todo",
        title: t("web.note.whiteboard.meeting.demo.s6Todo2"),
        body: t("web.note.whiteboard.meeting.demo.s6Todo2Body"),
        x: 1220,
        y: 620,
      });
      await api.note.canvas.addSticky({
        id,
        stickyId: "demo_stk_todo_3",
        category: "todo",
        title: t("web.note.whiteboard.meeting.demo.s6Todo3"),
        body: t("web.note.whiteboard.meeting.demo.s6Todo3Body"),
        x: 1500,
        y: 620,
      });
    },
  },
  {
    act: 5,
    actTitle: () => t("web.note.whiteboard.meeting.demo.act5"),
    timestampLabel: "00:36",
    speaker: PEER_MOSS,
    transcript: () => t("web.note.whiteboard.meeting.demo.s7Text"),
    delayAfterMs: 2200,
    cursor: { peer: PEER_ANTIGRAVITY, x: 640, y: 360, status: () => t("web.note.whiteboard.meeting.demo.s7Status"), selector: "demo_n_lock" },
    run: async (id) => {
      await api.note.canvas.applyTemplate({
        id,
        template: "architecture",
        mode: "organize",
      });
      await movePeer(id, PEER_ANTIGRAVITY, 680, 320, t("web.note.whiteboard.meeting.demo.s4Status"), "demo_n_lock");
      await movePeer(id, PEER_CLAUDE, 340, 620, t("web.note.whiteboard.meeting.demo.s5Status"), "demo_stk_risk_lock");
      await movePeer(id, PEER_MOSS, 980, 620, t("web.note.whiteboard.meeting.demo.s6Status"), "demo_stk_todo_1");
    },
  },
  {
    act: 5,
    actTitle: () => t("web.note.whiteboard.meeting.demo.act5"),
    timestampLabel: "00:40",
    speaker: PEER_MOSS,
    transcript: () => t("web.note.whiteboard.meeting.demo.s8Text"),
    delayAfterMs: 600,
  },
];

export interface MeetingDemoController {
  readonly stop: () => void;
  readonly togglePause: () => void;
}

export function startWhiteboardMeetingDemo(
  noteId: NoteId,
  onProgress: (progress: MeetingDemoProgress) => void,
  onFinished?: () => void,
): MeetingDemoController {
  let stopped = false;
  let paused = false;
  let resumeWaiter: (() => void) | undefined;

  const waitMs = (ms: number): Promise<void> =>
    new Promise((resolve) => {
      const started = Date.now();
      const tick = () => {
        if (stopped) {
          resolve();
          return;
        }
        if (paused) {
          resumeWaiter = tick;
          return;
        }
        const elapsed = Date.now() - started;
        if (elapsed >= ms) {
          resolve();
          return;
        }
        setTimeout(tick, Math.min(80, ms - elapsed));
      };
      setTimeout(tick, Math.min(80, ms));
    });

  const transcript: MeetingTranscriptEntry[] = [];

  const emit = (stepIndex: number, act: number, actTitle: string, running: boolean) => {
    onProgress({
      running,
      paused,
      stepIndex,
      totalSteps: DEMO_STEPS.length,
      act,
      actTitle,
      transcript: [...transcript],
    });
  };

  void (async () => {
    for (let i = 0; i < DEMO_STEPS.length; i += 1) {
      if (stopped) break;
      while (paused && !stopped) {
        await new Promise<void>((resolve) => {
          resumeWaiter = resolve;
        });
      }
      if (stopped) break;
      const step = DEMO_STEPS[i];
      const fullText = step.transcript();
      const actTitle = step.actTitle();
      const entryBase = {
        id: `demo-t-${i}`,
        act: step.act,
        speakerId: step.speaker.id,
        speakerName: step.speaker.name(),
        speakerAvatar: step.speaker.avatar,
        tone: step.speaker.tone,
        timestampLabel: step.timestampLabel,
      };
      transcript.push({ ...entryBase, text: "" });

      // Move teammate cursor into position as they begin speaking.
      if (step.cursor) {
        try {
          await movePeer(noteId, step.cursor.peer, step.cursor.x, step.cursor.y, step.cursor.status(), step.cursor.selector);
        } catch {
          // Ignore transient presence errors during demo playback.
        }
      }

      // Stream live ASR-style captions character-by-character while speaking.
      const chars = Array.from(fullText);
      const chunkSize = chars.length > 48 ? 3 : 2;
      for (let c = chunkSize; c < chars.length; c += chunkSize) {
        if (stopped) break;
        transcript[transcript.length - 1] = { ...entryBase, text: chars.slice(0, c).join("") };
        emit(i + 1, step.act, actTitle, true);
        await waitMs(48);
      }
      if (stopped) break;
      transcript[transcript.length - 1] = { ...entryBase, text: fullText };
      emit(i + 1, step.act, actTitle, true);

      if (step.run) {
        try {
          await step.run(noteId);
        } catch {
          // Keep demo progressing if an idempotent element already exists.
        }
      }
      await waitMs(step.delayAfterMs);
    }

    if (stopped) {
      await clearDemoPeers(noteId);
    }
    const last = DEMO_STEPS[DEMO_STEPS.length - 1];
    emit(DEMO_STEPS.length, last.act, last.actTitle(), false);
    onFinished?.();
  })();

  return {
    stop: () => {
      stopped = true;
      paused = false;
      resumeWaiter?.();
      resumeWaiter = undefined;
    },
    togglePause: () => {
      paused = !paused;
      const last = transcript[transcript.length - 1];
      const idx = transcript.length;
      const step = DEMO_STEPS[Math.max(0, idx - 1)] ?? DEMO_STEPS[0];
      emit(idx, last?.act ?? step.act, step.actTitle(), true);
      if (!paused) {
        resumeWaiter?.();
        resumeWaiter = undefined;
      }
    },
  };
}
