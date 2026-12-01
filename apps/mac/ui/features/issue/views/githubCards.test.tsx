import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { GitHubRef, Issue, IssueId, Session, SessionId, SliceBundle } from "@vibevalley/protocol";

import { sampleBoardSlice } from "../../../fixtures/board";
import { fakeHost } from "../../../fixtures/fakeHost";
import { movesFrom } from "../../../fixtures/issueMoves";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";

const session: Session = {
  id: "s-gh" as SessionId,
  controller: "issueBoard",
  role: "worker",
  name: "老周",
  profile: "laozhou",
  runtime: "vibevalley",
  policy: { kind: "sandboxDir" },
  bindings: [],
  phase: { _tag: "resting" },
  hiredAt: SCENARIO_NOW - 300_000,
  brief: "Ship the gateway fix",
  runs: 1,
};

function reviewIssue(overrides: Partial<Issue> = {}): Issue {
  return {
    id: "i-gh" as IssueId,
    number: 12,
    title: "Ship the gateway fix",
    bodyNoteId: "note_i-gh" as Issue["bodyNoteId"],
    description: "",
    mandate: { strength: "explicit", maxBotReviewRounds: 0, autoSubmitPr: false },
    status: "in_review",
    moves: movesFrom("in_review", ["todo", "done", "canceled"], true),
    priority: "medium",
    deliver: "change",
    criteria: [],
    checks: [],
    questions: [],
    findings: [],
    assignments: [
      {
        id: "assign-gh",
        issue: "i-gh" as IssueId,
        agent: "laozhou",
        assignedAt: SCENARIO_NOW - 300_000,
        executions: [{ kind: "worker", session: session.id, startedAt: SCENARIO_NOW - 300_000 }],
      },
    ],
    assignedAgent: "laozhou",
    sessions: [session.id],
    blockedBy: [],
    createdAt: SCENARIO_NOW - 600_000,
    stage: { state: "reviewing", acts: [{ act: "complete", does: "move", status: "done", words: "none" }], lead: "complete" },
    ...overrides,
  };
}

const filledPr: GitHubRef = {
  kind: "pull_request",
  origin: "delivery",
  url: "https://github.com/acme/demo/pull/7",
  repo: "acme/demo",
  number: 7,
  title: "Rotate refresh tokens under a tenant lock",
  state: "merged",
  head: "fix/refresh-lock",
  base: "main",
  additions: 42,
  deletions: 5,
  checks: { passed: 3, failed: 1, pending: 0 },
};

async function mount(issue: Issue, refs: readonly GitHubRef[]) {
  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([issue], 30),
    sessions: { ...scenarios.empty.state.sessions, sessions: [{ ...session, phase: { _tag: "resting" }, phaseText: "resting" }] },
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${issue.id}`, locale: "zh" });
  fake.respond("issue.history.list", [{ issue, sessions: [session], missingSessions: [] }]);
  fake.respond("issue.timeline.get", { milestones: [] });
  fake.respond("issue.github.list", () => refs);
  fake.respond("host.openUrl", null);
  const app = await open("../../../app/main.tsx", {
    width: 1440,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-made") === 1 && fake.calls.some((c) => c.op === "issue.github.list"));
  return { app, fake };
}

test("a delivered PR shows as one GitHub card with its title and state words, and opens on GitHub when pressed", async () => {
  setLocale("zh");
  const issue = reviewIssue({
    pullRequest: { url: filledPr.url, number: 7, state: "merged" },
    deliveryReceipt: { kind: "pull_request", url: filledPr.url, number: 7, branch: "fix/refresh-lock", summary: "Locks the refresh per tenant." },
  });
  const { app, fake } = await mount(issue, [filledPr]);
  await fake.pumpUntil(app, () => app.count("id:issue-made >> id:github-card") === 1);

  expect(app.shows(`id:github-card >> text:${filledPr.title}`)).toBe(true);
  expect(app.shows(`id:github-card-meta >> text:${t("web.issue.github.states.merged")}`)).toBe(true);
  expect(app.count("id:github-card-checks")).toBe(1);
  // The receipt's PR is the card: no receipt box and no second PR link, only the receipt's words.
  expect(app.count("id:delivery-receipt")).toBe(0);
  expect(app.count("id:delivery-receipt-pr-link")).toBe(0);
  expect(app.shows("id:issue-made-pr-summary >> text:Locks the refresh per tenant.")).toBe(true);
  expect(app.count("id:issue-github")).toBe(0);

  await app.press("id:issue-made >> id:github-card");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "host.openUrl"));
  expect(fake.calls.findLast((c) => c.op === "host.openUrl")?.payload).toEqual({ url: filledPr.url });
});

test("a card gh could not fill reads repo #N with its kind and no empty slots", async () => {
  setLocale("zh");
  const bare: GitHubRef = { kind: "pull_request", origin: "delivery", url: "https://github.com/acme/demo/pull/12", repo: "acme/demo", number: 12 };
  const { app, fake } = await mount(reviewIssue({ pullRequest: { url: bare.url, number: 12, state: "open" } }), [bare]);
  await fake.pumpUntil(app, () => app.count("id:github-card") === 1);

  expect(app.shows("id:github-card >> text:acme/demo #12")).toBe(true);
  expect(app.shows(`id:github-card-meta >> text:${t("web.issue.github.kinds.pull_request")}`)).toBe(true);
  expect(app.count("id:github-card-state")).toBe(0);
  expect(app.count("id:github-card-checks")).toBe(0);
});

test("GitHub links mentioned in the issue sit in their own GitHub group after what was made", async () => {
  setLocale("zh");
  const mentioned: GitHubRef = {
    kind: "issue",
    origin: "mention",
    url: "https://github.com/acme/demo/issues/3",
    repo: "acme/demo",
    number: 3,
    title: "Tokens are revoked on concurrent refresh",
    state: "open",
  };
  const { app, fake } = await mount(reviewIssue(), [mentioned]);
  await fake.pumpUntil(app, () => app.count("id:issue-github >> id:github-card") === 1);

  expect(app.count("id:issue-made >> id:github-card")).toBe(0);
  expect(app.shows(`id:issue-github >> text:${t("web.issue.github.group")}`)).toBe(true);
  const made = app.layout("id:issue-made")!;
  const group = app.layout("id:issue-github")!;
  expect(group.y).toBeGreaterThanOrEqual(made.y + made.height);
});
