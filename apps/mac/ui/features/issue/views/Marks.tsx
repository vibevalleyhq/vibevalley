import { Canvas, colorScheme, Path2D, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import { type AcceptanceProgress, type Agent, DEFAULT_ORCHESTRATOR, ISSUE_STATUS_TONES, type IssueStatus, type Priority } from "@vibevalley/protocol";

import { withDefaultWorkerAvatar, assignWorkerAvatars } from "../../../design/domain/avatar";
import { AgentCodeBadge, AgentFace, AgentModeBadge, OrchestratorFace } from "../../../design/domain/Face";
import { Icon } from "../../../design/Icon";
import { motionClass } from "../../../design/motion";
import { Bubble } from "../../../design/Tip";
import { mix, tone } from "../../../design/tone";
import { useAgent } from "../../../infra/agents";
import { ready, useAgents } from "../../../infra/query";
import { useRouter } from "../../../infra/router";
import type { BoardCard, Tone } from "../model/cards";
import { cardAgent } from "../model/cards";
import type { LiveIssueWorker } from "./liveWorkers";

/** A ring that fills as the work goes on, as Linear draws it. */
export function StatusMark(props: { status: IssueStatus; size?: number; tone?: Tone | undefined; label?: string }) {
  const size = () => props.size ?? 14;
  const color = () => tone(props.tone ?? ISSUE_STATUS_TONES[props.status]);
  const page = () => tone("page");
  return (
    <Canvas
      accessible
      role="image"
      accessibilityLabel={props.label ?? t(`shared.status.${props.status}`)}
      style={{ width: size(), height: size(), flexShrink: 0 }}
      draw={(cx) => {
        void colorScheme();
        const s = size();
        const status = props.status;
        const col = color();
        const pg = page();
        const c = s / 2;
        const r = s / 2 - 1;
        const u = r / 2.2;
        cx.lineWidth = 1.5;
        cx.lineCap = "round";
        cx.lineJoin = "round";
        if (status === "backlog" || status === "todo" || status === "in_progress" || status === "in_review") {
          cx.strokeStyle = col;
          if (status === "backlog") cx.setLineDash([(Math.PI * r) / 4, (Math.PI * r) / 4]);
          cx.beginPath();
          cx.arc(c, c, r, 0, Math.PI * 2);
          cx.stroke();
          cx.setLineDash([]);
          if (status === "in_progress" || status === "in_review") {
            const part = status === "in_progress" ? 0.5 : 0.75;
            const pr = r - 2.5;
            const a = -Math.PI / 2 + 2 * Math.PI * part;
            cx.fillStyle = col;
            cx.fill(new Path2D(`M${c},${c} L${c},${c - pr} A${pr},${pr} 0 ${part > 0.5 ? 1 : 0} 1 ${c + pr * Math.cos(a)},${c + pr * Math.sin(a)} Z`));
          }
          return;
        }
        cx.fillStyle = col;
        cx.beginPath();
        cx.arc(c, c, r + 0.75, 0, Math.PI * 2);
        cx.fill();
        cx.strokeStyle = pg;
        cx.stroke(
          new Path2D(
            status === "done"
              ? `M${c - u},${c} L${c - u * 0.25},${c + u * 0.75} L${c + u},${c - u * 0.6}`
              : `M${c - u * 0.7},${c - u * 0.7} L${c + u * 0.7},${c + u * 0.7} M${c + u * 0.7},${c - u * 0.7} L${c - u * 0.7},${c + u * 0.7}`,
          ),
        );
      }}
    />
  );
}

/** Bars that rise with the priority; urgent is a filled berry square with a bang, so it stands out on a busy lane. */
export function PriorityMark(props: { priority: Priority; size?: number }) {
  const s = () => props.size ?? 14;
  const label = () => t("web.issue.marks.priority", { word: t(`shared.priority.${props.priority}`) });
  const lit = () => (props.priority === "high" ? 3 : props.priority === "medium" ? 2 : 1);
  return (
    <Canvas
      accessible
      role="image"
      accessibilityLabel={label()}
      tooltip={<Bubble text={label()} />}
      style={{ width: s(), height: s(), flexShrink: 0 }}
      draw={(cx) => {
        void colorScheme();
        const size = s();
        const priority = props.priority;
        const bars = lit();
        const page = tone("page");
        const berry = tone("berry");
        const muted = tone("muted");
        const line = tone("line");
        if (priority === "urgent") {
          cx.fillStyle = berry;
          cx.beginPath();
          cx.roundRect(1, 1, size - 2, size - 2, 3);
          cx.fill();
          cx.fillStyle = page;
          cx.beginPath();
          cx.roundRect(size / 2 - 0.9, size * 0.24, 1.8, size * 0.34, 0.9);
          cx.fill();
          cx.beginPath();
          cx.arc(size / 2, size * 0.72, 1.1, 0, Math.PI * 2);
          cx.fill();
          return;
        }
        const w = size / 5;
        for (const i of [0, 1, 2]) {
          const h = size * (0.35 + 0.25 * i);
          cx.fillStyle = i < bars ? muted : line;
          cx.beginPath();
          cx.roundRect(1 + i * (w + w / 2), size - 1.5 - h, w, h, 1);
          cx.fill();
        }
      }}
    />
  );
}

/** An acceptance table's tally: the ring over what passed or does not apply, and what failed in red. */
export function AcceptanceMark(props: { progress: AcceptanceProgress }) {
  return (
    <View testID="card-acceptance" class="flex-row items-center gap-1">
      <ProgressMark done={props.progress.passed + props.progress.notApplicable} total={props.progress.total} />
      <If when={props.progress.failed > 0}>
        <Text class="text-2xs text-berry" style={{ fontVariant: ["tabular-nums"] }}>
          {t("web.issue.acceptance.failed", { n: props.progress.failed })}
        </Text>
      </If>
    </View>
  );
}

/** A task's steps: a 3-tone ring (leaf=done, wheat=in review, line=remaining) and the count. */
export function ProgressMark(props: { done: number; inReview?: number | undefined; total: number }) {
  const donePart = () => (props.total === 0 ? 0 : Math.min(1, props.done / props.total));
  const reviewPart = () => {
    if (props.total === 0) return 0;
    const review = props.inReview ?? 0;
    return review <= 0 ? 0 : Math.min(1 - donePart(), review / props.total);
  };
  return (
    <View class="flex-row items-center gap-1">
      <Canvas
        class="h-[13px] w-[13px] shrink-0"
        draw={(cx) => {
          void colorScheme();
          const doneFrac = donePart();
          const reviewFrac = reviewPart();
          const line = tone("line");
          const leaf = tone("leaf");
          const wheat = tone("wheat");
          const start = -Math.PI / 2;
          cx.lineWidth = 2;
          cx.strokeStyle = line;
          cx.beginPath();
          cx.arc(6.5, 6.5, 5.5, 0, Math.PI * 2);
          cx.stroke();
          if (doneFrac > 0) {
            cx.strokeStyle = leaf;
            cx.beginPath();
            cx.arc(6.5, 6.5, 5.5, start, start + Math.PI * 2 * doneFrac);
            cx.stroke();
          }
          if (reviewFrac > 0) {
            const reviewStart = start + Math.PI * 2 * doneFrac;
            cx.strokeStyle = wheat;
            cx.beginPath();
            cx.arc(6.5, 6.5, 5.5, reviewStart, reviewStart + Math.PI * 2 * reviewFrac);
            cx.stroke();
          }
        }}
      />
      <Text class="text-2xs text-muted" style={{ fontVariant: ["tabular-nums"] }}>{`${props.done}/${props.total}`}</Text>
    </View>
  );
}

/** Nobody picked yet: Linear's unassigned, a dashed ring round a small person. */
export function NoFaceMark(props: { size?: number }) {
  const s = () => props.size ?? 16;
  return (
    <Canvas
      accessible
      role="image"
      accessibilityLabel={t("web.issue.noHelper")}
      style={{ width: s(), height: s(), flexShrink: 0 }}
      draw={(cx) => {
        void colorScheme();
        const size = s();
        const faint = tone("faint");
        const c = size / 2;
        const r = size / 2 - 1;
        cx.strokeStyle = faint;
        cx.lineWidth = 1.2;
        cx.setLineDash([(Math.PI * r) / 4, (Math.PI * r) / 4]);
        cx.beginPath();
        cx.arc(c, c, r, 0, Math.PI * 2);
        cx.stroke();
        cx.setLineDash([]);
        cx.fillStyle = faint;
        cx.beginPath();
        cx.arc(c, c - size * 0.12, size * 0.13, 0, Math.PI * 2);
        cx.fill();
        cx.fill(new Path2D(`M${c - size * 0.25},${c + size * 0.3} A${size * 0.25},${size * 0.2} 0 0 1 ${c + size * 0.25},${c + size * 0.3} Z`));
      }}
    />
  );
}

const flagStyles: Record<Tone, { boxClass: string; bgStyle?: () => string; text: string }> = {
  leaf: { boxClass: "border border-transparent bg-ok-soft", text: "text-ok-ink" },
  berry: { boxClass: "border border-transparent bg-bad-soft", text: "text-berry" },
  wheat: { boxClass: "border border-transparent bg-warn-soft", text: "text-warn-ink" },
  water: { boxClass: "border border-transparent", bgStyle: () => mix("water", 0.14), text: "text-water" },
  muted: { boxClass: "border border-line bg-transparent", text: "text-faint" },
  faint: { boxClass: "border border-line bg-transparent", text: "text-faint" },
};

/** A small flag on a card or row: only the things the user should notice. */
export function FlagChip(props: { text: string; tone: Tone }) {
  const look = () => flagStyles[props.tone];
  const bgStyle = () => {
    const bg = look().bgStyle;
    return bg ? { backgroundColor: bg() } : undefined;
  };
  return (
    <View class={`rounded-sm px-1.5 ${look().boxClass}`} style={bgStyle()}>
      <Text class={`line-clamp-1 text-2xs leading-4 font-medium ${look().text}`}>{props.text}</Text>
    </View>
  );
}

function teammateTooltip(found: Agent | undefined, fallbackId: string, runtimeOverride?: string): string {
  if (!found) return fallbackId;
  const rt = runtimeOverride ?? found.runtime;
  const mode = found.mode === "external" ? t("web.agent.mode.external") : t("web.agent.mode.managed");
  return [found.code, found.name, rt, mode].filter(Boolean).join(" · ");
}

/** A helper's face, or the orchestrator's head when the profile is one. */
export function AgentFaceOf(props: {
  agent: string;
  runtime?: string | undefined;
  size?: number;
  showIdentity?: boolean | undefined;
  showName?: boolean | undefined;
  showMode?: boolean | undefined;
  /** An externally connected teammate gets a small plug on the face's corner; the tooltip names the mode. */
  modeCorner?: boolean | undefined;
}) {
  const found = useAgent(() => props.agent);
  const allAgents = useAgents();
  const size = () => props.size ?? 18;
  const resolvedLook = () => {
    const a = found();
    if (!a || a.role === "orchestrator") return a?.look;
    const workers = ready(allAgents, []).filter((x) => x.role === "worker");
    const assigned = assignWorkerAvatars(workers);
    return withDefaultWorkerAvatar(a, assigned.get(a.id));
  };
  const tooltipText = () => teammateTooltip(found(), props.agent, props.runtime);
  const external = () => props.modeCorner === true && found()?.mode === "external";
  const face = () => (
    <View class="relative shrink-0">
      <If when={found()?.role !== "orchestrator"} else={<OrchestratorFace size={size()} agent={props.agent} />}>
        <AgentFace agentId={props.agent} name={found()?.name} runtime={props.runtime ?? found()?.runtime} look={resolvedLook()} size={size()} />
      </If>
      <If when={external()}>
        <View testID="agent-mode-corner" class="absolute -right-1 -bottom-1 size-3 items-center justify-center rounded-full border border-line bg-elevated">
          <Icon name="plug" size={8} tone="muted" />
        </View>
      </If>
    </View>
  );
  return (
    <If
      when={props.showIdentity === true ? found() : undefined}
      else={
        <View accessible accessibilityLabel={tooltipText()} tooltip={<Bubble text={tooltipText()} />}>
          {face()}
        </View>
      }
    >
      {(agent) => (
        <View accessible accessibilityLabel={tooltipText()} tooltip={<Bubble text={tooltipText()} />} class="min-w-0 flex-row items-center gap-1">
          {face()}
          <AgentCodeBadge code={agent().code} external={agent().mode === "external"} compact />
          <If when={props.showName !== false}>
            <Text class="min-w-0 shrink truncate text-2xs text-ink">{agent().name}</Text>
          </If>
          <If when={props.showMode === true}>
            <AgentModeBadge mode={agent().mode} compact />
          </If>
        </View>
      )}
    </If>
  );
}

/** Who works it: the helper's face, the orchestrator's head, or a dashed circle for nobody yet. A task has none. */
export function CardFace(props: {
  card: BoardCard;
  size?: number;
  showIdentity?: boolean | undefined;
  showName?: boolean | undefined;
  showMode?: boolean | undefined;
  modeCorner?: boolean | undefined;
}) {
  const size = () => props.size ?? 18;
  return (
    <If
      when={props.card.kind === "orchestrator"}
      else={
        <If when={cardAgent(props.card)} else={<NoFaceMark size={size() - 2} />}>
          {(agent) => (
            <AgentFaceOf
              agent={agent()}
              runtime={props.card.kind === "issue" ? (props.card.session ?? props.card.sessions.at(-1))?.runtime : undefined}
              size={size()}
              showIdentity={props.showIdentity}
              showName={props.showName}
              showMode={props.showMode}
              modeCorner={props.modeCorner}
            />
          )}
        </If>
      }
    >
      <AgentFaceOf agent={DEFAULT_ORCHESTRATOR} size={size()} showIdentity={props.showIdentity} showName={props.showName} showMode={props.showMode} />
    </If>
  );
}

/** Real-time working agent avatar(s) from Workspace Chat UI or local terminals, with a live breathing dot and click-to-jump. */
export function LiveWorkingFaces(props: { workers: readonly LiveIssueWorker[]; size?: number; testid?: string | undefined }) {
  const allAgents = useAgents();
  const router = useRouter();
  const size = () => props.size ?? 18;
  const shown = () => props.workers.slice(0, 3);
  const extra = () => Math.max(0, props.workers.length - shown().length);
  return (
    <If when={shown().length > 0}>
      <View testID={props.testid ?? "live-working-faces"} class="shrink-0 flex-row items-center gap-1">
        <Each of={shown()} key={(w) => w.key}>
          {(w) => {
            const agent = () => {
              const id = w().agent;
              return id ? ready(allAgents, []).find((a) => a.id === id) : undefined;
            };
            const resolvedLook = () => {
              const a = agent();
              if (!a || a.role === "orchestrator") return a?.look;
              const workers = ready(allAgents, []).filter((x) => x.role === "worker");
              const assigned = assignWorkerAvatars(workers);
              return withDefaultWorkerAvatar(a, assigned.get(a.id));
            };
            const displayName = () => agent()?.name ?? w().label;
            const tip = () =>
              w().source === "terminal" ? t("web.issue.card.liveTerminal", { name: displayName() }) : t("web.issue.card.liveChat", { name: displayName() });
            const jumpHref = () => (w().sessionId ? `/runs?session=${encodeURIComponent(w().sessionId!)}` : undefined);
            return (
              <View
                testID={`live-worker-${w().key}`}
                role={jumpHref() ? "button" : undefined}
                accessible
                accessibilityLabel={tip()}
                tooltip={<Bubble text={tip()} />}
                onPress={
                  jumpHref()
                    ? () => {
                        router.navigate(jumpHref()!);
                      }
                    : undefined
                }
                class="relative shrink-0"
                style={{ width: size(), height: size() }}
              >
                <AgentFace
                  agentId={w().agent ?? w().runtime ?? w().key}
                  name={displayName()}
                  runtime={w().runtime ?? agent()?.runtime}
                  look={resolvedLook()}
                  size={size()}
                />
                <View class={`absolute -right-0.5 -bottom-0.5 size-2 rounded-full border border-page bg-leaf ${motionClass("animate-pulse")}`} />
              </View>
            );
          }}
        </Each>
        <If when={extra() > 0}>
          <View class="h-4 min-w-4 items-center justify-center rounded-full bg-hover px-1">
            <Text class="text-2xs font-medium text-muted tabular-nums">{`+${extra()}`}</Text>
          </View>
        </If>
      </View>
    </If>
  );
}
