//! Deterministic multi-density scenario builder backed by `Core::apply` and `reduce`.
//!
//! Used by UI acceptance suites and fake-server fixture exporters so every
//! test frame carries genuine derived `status`, `stage`, `moves`, `inbox`,
//! `phaseText`, and `view.plots` from `vibevalley-core`.

use std::collections::BTreeMap;
use std::sync::LazyLock;

use serde::Deserialize;
use vibevalley_protocol::*;

use crate::Core;

/// Fixed epoch used across Rust scenarios and JS virtual-clock tests (2026-11-20 UTC).
pub const SCENARIO_NOW: Millis = 1_795_194_443_624;

const MIN_MS: Millis = 60_000;
const HOUR_MS: Millis = 60 * MIN_MS;

const LONG_EN: &str =
    "Keep scrollback anchored during rapid window resize while streaming multi-kilobyte tool output and Shiki code blocks at 120fps without main-thread stalls";
const LONG_SHA: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
const LONG_PR_URL: &str = "https://github.com/vibevalley/vibevalley/pull/4242/commits/0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

#[derive(Deserialize)]
struct ScenarioNames {
    you: String,
    laozhou: String,
    xiaolin: String,
    ajie: String,
    drafter: String,
    orchestrator: String,
    farm_helper: String,
    conflict_hunter: String,
}

#[derive(Deserialize)]
struct MinimalCopy {
    issue_title: String,
    issue_desc: String,
    msg_user: String,
    msg_worker: String,
    channel_desc: String,
    cron_name: String,
}

#[derive(Deserialize)]
struct TypicalCopy {
    sub_step_1: String,
    sub_step_2: String,
    sub_task_1: String,
    sub_activity_1: String,
    sub_task_2: String,
    ask_summary: String,
    review_summary: String,
    fail_summary: String,
    i21_title: String,
    i22_title: String,
    i18_title: String,
    i18_desc: String,
    i33_title: String,
    i33_question: String,
    i33_opt_1: String,
    i33_opt_2: String,
    i31_title: String,
    i34_title: String,
    i40_title: String,
    i41_title: String,
    i42_title: String,
    i12_title: String,
    i10_title: String,
    general_desc: String,
    general_last: String,
    design_desc: String,
    thread_title: String,
    mention_text: String,
    cron_daily: String,
    cron_weekly: String,
}

#[derive(Deserialize)]
struct DenseCopy {
    call_connecting: String,
    worker_name_tpl: String,
    module_pass_tpl: String,
    issue_title_tpl: String,
    cron_name_tpl: String,
}

#[derive(Deserialize)]
struct ExtremeCopy {
    call_error: String,
    conflict_summary: String,
    conflict_finding: String,
}

#[derive(Deserialize)]
struct EdgeCopy {
    call_ending: String,
    general_desc: String,
    general_last_tpl: String,
    thread_title: String,
    mention_tpl: String,
    pending_cron_name: String,
    orch_issue_title: String,
    ask_summary: String,
    ask_title: String,
    ask_question: String,
    ask_opt_1: String,
    ask_opt_2: String,
    pr_summary_tpl: String,
    pr_title_tpl: String,
    rev_summary: String,
    rev_title: String,
    hand_conclusion: String,
    hand_summary: String,
    hand_title: String,
    conf_summary: String,
    conf_title: String,
    fail_summary: String,
    fail_title: String,
    int_summary: String,
    int_title: String,
    quiet_title: String,
    unk_summary: String,
    unk_title: String,
    fam_title: String,
    fam_1_title: String,
    fam_2_title: String,
    fam_3_title: String,
    fam_4_title: String,
    fam_5_title: String,
    fam_6_title: String,
    land_merged_title: String,
    land_pr_title: String,
    land_sub_title: String,
    land_kept_title: String,
    land_none_title: String,
    canceled_title: String,
    draft_title: String,
    budget_text: String,
    budget_label: String,
    budget_title: String,
    media_image_tpl: String,
    media_speech_tpl: String,
    media_understanding_prompt: String,
}

#[derive(Deserialize)]
struct CommonCopy {
    cron_text_tpl: String,
    default_image_prompt: String,
    default_speech_prompt: String,
    media_ready_text: String,
}

#[derive(Deserialize)]
struct EventsCopy {
    run1_user: String,
    run1_thinking: String,
    run1_assistant: String,
    dense_step_tpl: String,
    run2_user: String,
}

#[derive(Deserialize)]
struct ScenarioCopy {
    long_zh: String,
    names: ScenarioNames,
    minimal: MinimalCopy,
    typical: TypicalCopy,
    dense: DenseCopy,
    extreme: ExtremeCopy,
    edge: EdgeCopy,
    common: CommonCopy,
    events: EventsCopy,
}

static COPY: LazyLock<ScenarioCopy> = LazyLock::new(|| serde_json::from_str(include_str!("../assets/scenario.json")).expect("valid scenario.json"));

fn copy() -> &'static ScenarioCopy {
    &COPY
}

/// Preset data densities spanning empty onboarding to high-density and exhaustive edge cases.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Density {
    Empty,
    Minimal,
    Typical,
    Dense,
    Extreme,
    Edge,
}

impl Density {
    pub const ALL: [Density; 6] = [
        Density::Empty,
        Density::Minimal,
        Density::Typical,
        Density::Dense,
        Density::Extreme,
        Density::Edge,
    ];

    pub fn slug(self) -> &'static str {
        match self {
            Density::Empty => "empty",
            Density::Minimal => "minimal",
            Density::Typical => "typical",
            Density::Dense => "dense",
            Density::Extreme => "extreme",
            Density::Edge => "edge",
        }
    }
}

/// Fluent builder that applies real `Fact` batches through `Core`.
pub struct ScenarioBuilder {
    core: Core,
    now: Millis,
    effects: Vec<GameEffect>,
}

impl ScenarioBuilder {
    pub fn new(now: Millis) -> Self {
        Self {
            core: Core::default(),
            now,
            effects: Vec::new(),
        }
    }

    pub fn now(&self) -> Millis {
        self.now
    }

    pub fn advance_ms(&mut self, delta_ms: Millis) {
        self.now += delta_ms;
    }

    pub fn apply(&mut self, facts: Vec<Fact>) {
        let applied = self.core.apply(facts);
        self.effects.extend(applied.effects);
    }

    pub fn bundle(&self) -> SliceBundle {
        self.core.slice_bundle(self.effects.clone())
    }
}

/// Builds the canonical `SliceBundle` for `density` at `SCENARIO_NOW`.
pub fn preset(density: Density) -> SliceBundle {
    let mut b = ScenarioBuilder::new(SCENARIO_NOW);
    match density {
        Density::Empty => {
            b.apply(vec![
                Fact::CallChanged(FactCallChanged {
                    at: b.now(),
                    state: CallState::Idle,
                    reason: String::new(),
                }),
                Fact::ChannelChanged(FactChannelChanged {
                    at: b.now(),
                    channel: channel("general", ChannelType::Channel, true, Some("general"), "", b.now()),
                }),
                Fact::MediaChanged(FactMediaChanged { at: b.now(), jobs: vec![] }),
            ]);
        }
        Density::Minimal => {
            let c = copy();
            let mut s = worker("w1", &c.names.laozhou, "laozhou", "claude", b.now() - 8 * MIN_MS);
            bind_worker_issue(&mut s, "i1", Some("~/vibevalley"), Some("issue-1-init"), None, false);
            s.phase = Phase::working(b.now() - 2 * MIN_MS, SessionAction::EditFile, "session.ts");
            s.spent = Some(spent(42_000, 0.08));

            let mut i = issue("i1", 1, &c.minimal.issue_title, Priority::High, b.now() - HOUR_MS);
            i.repo = Some("~/vibevalley".into());
            i.description = c.minimal.issue_desc.clone();
            acceptance(&mut i, 0, 0, 1);
            assign(&mut i, "laozhou", &s.id, b.now() - 3 * MIN_MS);

            let msg1 = message(
                "general",
                1,
                Actor::User {
                    id: ParticipantId::local_user().to_string(),
                    name: Some(c.names.you.clone()),
                },
                MessageKind::Chat,
                &c.minimal.msg_user,
                b.now() - 10 * MIN_MS,
            );
            let mut msg2 = message(
                "general",
                2,
                Actor::Agent {
                    id: "laozhou".into(),
                    role: AgentRole::Worker,
                    name: Some(c.names.laozhou.clone()),
                    for_user: None,
                },
                MessageKind::Report,
                &c.minimal.msg_worker,
                b.now() - 2 * MIN_MS,
            );
            msg2.from = "w1".into();
            msg2.session = Some("w1".into());
            msg2.run = Some("run-1".into());
            msg2.spent = Some(spent(42_000, 0.08));

            b.apply(vec![
                Fact::CallChanged(FactCallChanged {
                    at: b.now(),
                    state: CallState::Live,
                    reason: String::new(),
                }),
                Fact::SessionChanged(FactSessionChanged { at: b.now(), session: s }),
                Fact::IssueChanged(FactIssueChanged { at: b.now(), issue: i }),
                Fact::ChannelChanged(FactChannelChanged {
                    at: b.now(),
                    channel: channel("general", ChannelType::Channel, true, Some("general"), &c.minimal.channel_desc, b.now()),
                }),
                Fact::MessageChanged(FactMessageChanged {
                    at: msg1.at,
                    message: msg1,
                    thread: None,
                    answers: None,
                }),
                Fact::MessageChanged(FactMessageChanged {
                    at: msg2.at,
                    message: msg2,
                    thread: None,
                    answers: None,
                }),
                Fact::CronChanged(FactCronChanged {
                    at: b.now(),
                    cron: cron(
                        "c1",
                        &c.minimal.cron_name,
                        CronWhen::Daily(CronWhenDaily { time: "09:30".into() }),
                        true,
                        b.now() - HOUR_MS,
                    ),
                }),
            ]);
        }
        Density::Typical => build_typical(&mut b),
        Density::Dense => build_dense(&mut b),
        Density::Extreme => build_extreme(&mut b),
        Density::Edge => return build_edge(&mut b),
    }
    b.bundle()
}

fn build_typical(b: &mut ScenarioBuilder) {
    let now = b.now();
    let mut facts = Vec::new();

    facts.push(Fact::CallChanged(FactCallChanged {
        at: now,
        state: CallState::Live,
        reason: String::new(),
    }));
    facts.push(Fact::MachineChanged(FactMachineChanged {
        at: now,
        machine: Machine {
            id: "local".into(),
            name: "Mac Studio".into(),
            here: true,
            online: true,
            joined_at: now - 48 * HOUR_MS,
            ..Machine::default()
        },
    }));
    facts.push(Fact::ProgressChanged(FactProgressChanged {
        at: now,
        progress: Some(Progress {
            coins: 1280,
            streak: 4,
            best_streak: 9,
            counts: BTreeMap::from([("harvested".into(), 14), ("reviewed".into(), 11)]),
            unlocked: vec![Unlock {
                id: "first_harvest".into(),
                tier: 1,
                at: now - 24 * HOUR_MS,
            }],
            title: Some(ProgressTitle {
                id: "first_harvest".into(),
                tier: 1,
            }),
            agents: BTreeMap::from([(
                "laozhou".into(),
                AgentTally {
                    hired: 8,
                    harvested: 6,
                    failed: 1,
                },
            )]),
            multiplier: Some(JsNumber::from(1.2)),
            ..Progress::default()
        }),
        news: None,
        commits: Some(CommitCount { total: 42, repos: vec![] }),
        station: None,
    }));

    // Sessions covering Working, Resting, Done, Failed, and Refining.
    let c = copy();
    let t = &c.typical;
    let mut w_work = worker("w1", &c.names.laozhou, "laozhou", "codex", now - 20 * MIN_MS);
    bind_worker_issue(
        &mut w_work,
        "i18",
        Some("vibevalley"),
        Some("issue-18-login"),
        Some("/tmp/vibevalley/.worktrees/i18"),
        false,
    );
    w_work.runs = 2;
    w_work.spent = Some(spent(182_400, 0.42));
    w_work.phase = Phase::working(now - 3 * MIN_MS, SessionAction::EditFile, "session.ts");
    w_work.subagents = Some(SessionSubagents {
        run: "run-2".into(),
        root_thread_id: "main".into(),
        disconnected_at: None,
        threads: vec![
            SubagentThread {
                thread_id: "sub-check".into(),
                agent_name: Some("reviewer".into()),
                parent_thread_id: Some("main".into()),
                turn_id: Some("t-1".into()),
                steps: Some(vec![
                    SubagentStep {
                        step: t.sub_step_1.clone(),
                        status: SubagentStepStatus::Completed,
                    },
                    SubagentStep {
                        step: t.sub_step_2.clone(),
                        status: SubagentStepStatus::InProgress,
                    },
                ]),
                task: Some(t.sub_task_1.clone()),
                status: Some(SubagentStatus::Running),
                last_activity: Some(t.sub_activity_1.clone()),
                last_action: Some(ToolAction::RunCommand),
                updated_at: now - MIN_MS,
            },
            SubagentThread {
                thread_id: "sub-done".into(),
                agent_name: Some("scout".into()),
                parent_thread_id: Some("main".into()),
                turn_id: None,
                steps: None,
                task: Some(t.sub_task_2.clone()),
                status: Some(SubagentStatus::Completed),
                last_activity: None,
                last_action: Some(ToolAction::ReadFile),
                updated_at: now - 2 * MIN_MS,
            },
        ],
        waits: vec![SubagentWait {
            thread_id: "main".into(),
            call_id: "wait-1".into(),
            targets: vec!["sub-check".into()],
        }],
    });
    w_work.tool_connections = Some(vec![ToolConnection {
        server: "vibevalley-mcp".into(),
        status: ToolConnectionStatus::Ready,
        reason: None,
    }]);

    let mut w_ask = worker("w2", &c.names.xiaolin, "xiaolin", "claude", now - 40 * MIN_MS);
    bind_worker_issue(&mut w_ask, "i33", Some("vibevalley"), Some("issue-33-shell"), None, false);
    w_ask.runs = 1;
    w_ask.phase = Phase::resting();
    w_ask.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Completed,
        summary: t.ask_summary.clone(),
        at: now - 5 * MIN_MS,
        spent: Some(spent(64_000, 0.14)),
        answer: None,
        fix: None,
    });

    let mut w_review = worker("w3", &c.names.laozhou, "laozhou", "claude", now - 2 * HOUR_MS);
    bind_worker_issue(&mut w_review, "i31", Some("vibevalley"), Some("issue-31-board"), None, false);
    w_review.runs = 2;
    w_review.phase = Phase::done();
    w_review.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Completed,
        summary: t.review_summary.clone(),
        at: now - 15 * MIN_MS,
        spent: Some(spent(120_000, 0.29)),
        answer: None,
        fix: None,
    });

    let mut w_fail = worker("w4", &c.names.ajie, "ajie", "claude", now - 90 * MIN_MS);
    bind_worker_issue(&mut w_fail, "i34", Some("vibevalley"), None, None, false);
    w_fail.runs = 1;
    w_fail.phase = Phase::failed();
    w_fail.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Failed,
        summary: t.fail_summary.clone(),
        at: now - 12 * MIN_MS,
        spent: Some(spent(33_000, 0.06)),
        answer: None,
        fix: None,
    });

    let mut w_refine = worker("w5", &c.names.drafter, "laozhou", "claude", now - 10 * MIN_MS);
    bind_worker_issue(&mut w_refine, "i21", None, None, None, true);
    w_refine.phase = Phase::working(now - 4 * MIN_MS, SessionAction::ReadFile, "App.tsx");

    for s in [w_work, w_ask, w_review, w_fail, w_refine] {
        facts.push(Fact::SessionChanged(FactSessionChanged { at: now, session: s }));
    }

    // Issues covering all statuses, priorities, asking, conflict, family, and closed.
    let mut i21 = issue("i21", 21, &t.i21_title, Priority::Low, now - 4 * HOUR_MS);
    i21.refining = Some(IssueRefining {
        session: "w5".into(),
        name: c.names.drafter.clone(),
    });

    let mut i22 = issue("i22", 22, &t.i22_title, Priority::High, now - 3 * HOUR_MS);
    i22.repo = Some("vibevalley".into());
    i22.queued_at = Some(now - 25 * MIN_MS);
    assign_pending(&mut i22, "laozhou", now - 25 * MIN_MS);

    let mut i18 = issue("i18", 18, &t.i18_title, Priority::Urgent, now - 5 * HOUR_MS);
    i18.repo = Some("vibevalley".into());
    i18.description = t.i18_desc.clone();
    acceptance(&mut i18, 1, 0, 2);
    assign(&mut i18, "laozhou", "w1", now - 20 * MIN_MS);

    let mut i33 = issue("i33", 33, &t.i33_title, Priority::Medium, now - 6 * HOUR_MS);
    i33.repo = Some("vibevalley".into());
    i33.questions = vec![Question {
        question: t.i33_question.clone(),
        options: vec![t.i33_opt_1.clone(), t.i33_opt_2.clone()],
    }];
    assign(&mut i33, "xiaolin", "w2", now - 40 * MIN_MS);

    let mut i31 = issue("i31", 31, &t.i31_title, Priority::High, now - 7 * HOUR_MS);
    i31.repo = Some("vibevalley".into());
    acceptance(&mut i31, 2, 0, 0);
    assign(&mut i31, "laozhou", "w3", now - 2 * HOUR_MS);

    let mut i34 = issue("i34", 34, &t.i34_title, Priority::Low, now - 8 * HOUR_MS);
    i34.repo = Some("vibevalley".into());
    assign(&mut i34, "ajie", "w4", now - 90 * MIN_MS);

    let mut i40 = issue("i40", 40, &t.i40_title, Priority::High, now - 10 * HOUR_MS);
    i40.repo = Some("vibevalley".into());

    let mut i41 = issue("i41", 41, &t.i41_title, Priority::Medium, now - 9 * HOUR_MS);
    i41.parent = Some("i40".into());
    i41.repo = Some("vibevalley".into());
    i41.delivered = Some(Landing::Merged);
    i41.closed_at = Some(now - HOUR_MS);

    let mut i42 = issue("i42", 42, &t.i42_title, Priority::Medium, now - 8 * HOUR_MS);
    i42.parent = Some("i40".into());
    i42.blocked_by = vec!["i41".into()];
    i42.repo = Some("vibevalley".into());
    i42.queued_at = Some(now - 30 * MIN_MS);

    let mut i12 = issue("i12", 12, &t.i12_title, Priority::Medium, now - 24 * HOUR_MS);
    i12.repo = Some("vibevalley".into());
    i12.delivered = Some(Landing::Merged);
    i12.reviewed_at = Some(now - 5 * HOUR_MS);
    i12.closed_at = Some(now - 5 * HOUR_MS);

    let mut i10 = issue("i10", 10, &t.i10_title, Priority::Low, now - 36 * HOUR_MS);
    i10.canceled = Some(IssueCanceled::Dismissed);
    i10.closed_at = Some(now - 20 * HOUR_MS);

    for item in [i21, i22, i18, i33, i31, i34, i40, i41, i42, i12, i10] {
        facts.push(Fact::IssueChanged(FactIssueChanged { at: now, issue: item }));
    }

    // Chat channels, thread, DM, and mentions.
    let mut general = channel("general", ChannelType::Channel, true, Some("general"), &t.general_desc, now - 2 * MIN_MS);
    general.last_number = Some(3);
    general.unread = Some(1);
    general.last = Some(ChannelLast {
        from: "w1".into(),
        name: c.names.laozhou.clone(),
        text: t.general_last.clone(),
        at: now - 2 * MIN_MS,
    });

    let design = channel("design", ChannelType::Channel, false, Some("design"), &t.design_desc, now - HOUR_MS);
    let mut thread = channel("t-login", ChannelType::Thread, false, None, "", now - 5 * MIN_MS);
    thread.parent = Some("general".into());
    thread.root_number = Some(1);
    thread.replies = 4;
    thread.subject_kind = Some(SubjectKind::Issue);
    thread.subject_id = Some("i18".into());
    thread.title = t.thread_title.clone();

    let mut dm = channel("dm-laozhou", ChannelType::Direct, false, Some(&c.names.laozhou), "", now - 10 * MIN_MS);
    dm.peer = Some("profile:laozhou".into());

    for ch in [general, design, thread, dm] {
        facts.push(Fact::ChannelChanged(FactChannelChanged { at: now, channel: ch }));
    }

    let mut mention_msg = message(
        "general",
        3,
        Actor::Agent {
            id: "xiaolin".into(),
            role: AgentRole::Worker,
            name: Some(c.names.xiaolin.clone()),
            for_user: None,
        },
        MessageKind::Chat,
        &t.mention_text,
        now - 3 * MIN_MS,
    );
    mention_msg.id = "m-mention".into();
    mention_msg.from = "w2".into();
    facts.push(Fact::UserMentionsChanged(FactUserMentionsChanged {
        at: now,
        mentions: vec![UserMention {
            message: mention_msg,
            channel: "general".into(),
            address: "#general".into(),
        }],
    }));

    for cr in [
        cron(
            "c1",
            &t.cron_daily,
            CronWhen::Daily(CronWhenDaily { time: "09:30".into() }),
            true,
            now - 48 * HOUR_MS,
        ),
        cron(
            "c2",
            &t.cron_weekly,
            CronWhen::Weekly(CronWhenWeekly {
                days: vec![5],
                time: "17:00".into(),
            }),
            true,
            now - 72 * HOUR_MS,
        ),
    ] {
        facts.push(Fact::CronChanged(FactCronChanged { at: now, cron: cr }));
    }

    for st in [
        connector(
            ConnectorID::Weixin,
            ConnectorState::Connected,
            Some("general"),
            Some(&c.names.farm_helper),
            0,
            now - HOUR_MS,
        ),
        connector(ConnectorID::Feishu, ConnectorState::Waiting, Some("design"), None, 2, now - 10 * MIN_MS),
        connector(ConnectorID::Qq, ConnectorState::Paused, None, None, 0, now - 20 * MIN_MS),
    ] {
        facts.push(Fact::ConnectorChanged(FactConnectorChanged { at: now, status: st }));
    }

    facts.push(Fact::MediaChanged(FactMediaChanged {
        at: now,
        jobs: default_media_jobs(now),
    }));

    b.apply(facts);
}

fn build_dense(b: &mut ScenarioBuilder) {
    build_typical(b);
    let d = &copy().dense;
    let now = b.now();
    let mut facts = Vec::new();

    facts.push(Fact::CallChanged(FactCallChanged {
        at: now,
        state: CallState::Connecting,
        reason: d.call_connecting.clone(),
    }));
    facts.push(Fact::ConnectorChanged(FactConnectorChanged {
        at: now,
        status: connector(ConnectorID::Qq, ConnectorState::Off, None, None, 0, now - 25 * MIN_MS),
    }));

    // Expand to 12 workers and 65 total issues spanning all lanes (including 17 closed > closedShown 15 for OlderLink folding).
    for idx in 6..=12 {
        let sid = format!("w{idx}");
        let issue_id = format!("i-d{idx}");
        let mut s = worker(
            &sid,
            &d.worker_name_tpl.replace("{idx}", &idx.to_string()),
            if idx % 2 == 0 { "laozhou" } else { "xiaolin" },
            "claude",
            now - idx as i64 * MIN_MS,
        );
        bind_worker_issue(&mut s, issue_id, Some("vibevalley"), None, None, false);
        s.phase = if idx <= 9 {
            Phase::working(now - idx as i64 * MIN_MS, SessionAction::RunCommand, format!("cargo test module_{idx}"))
        } else {
            Phase::done()
        };
        if idx > 9 {
            s.last_run = Some(LastRun {
                needs_reconciliation: false,
                outcome: Outcome::Completed,
                summary: d.module_pass_tpl.replace("{idx}", &idx.to_string()),
                at: now - idx as i64 * MIN_MS,
                spent: Some(spent(20_000, 0.05)),
                answer: None,
                fix: None,
            });
        }
        facts.push(Fact::SessionChanged(FactSessionChanged { at: now, session: s }));
    }

    for n in 100..154 {
        let iid = format!("i-d{n}");
        let p = match n % 4 {
            0 => Priority::Urgent,
            1 => Priority::High,
            2 => Priority::Medium,
            _ => Priority::Low,
        };
        let mut t = issue(&iid, n, &d.issue_title_tpl.replace("{n}", &n.to_string()), p, now - n * 5 * MIN_MS);
        t.repo = Some("vibevalley".into());
        match n % 4 {
            0 => {
                // Closed (triggers OlderLink when > 5)
                t.delivered = Some(Landing::Merged);
                t.closed_at = Some(now - n * MIN_MS);
            }
            1 => {
                t.queued_at = Some(now - n * MIN_MS);
            }
            2 => {
                let sidx = 6 + ((n - 100) % 4);
                let sid = format!("w{sidx}");
                assign(&mut t, "laozhou", &sid, now - MIN_MS);
            }
            _ => {
                assign(&mut t, "xiaolin", "w10", now - 2 * MIN_MS);
            }
        }
        facts.push(Fact::IssueChanged(FactIssueChanged { at: now, issue: t }));
    }

    for n in 3..=10 {
        facts.push(Fact::CronChanged(FactCronChanged {
            at: now,
            cron: cron(
                &format!("c{n}"),
                &d.cron_name_tpl.replace("{n}", &n.to_string()),
                CronWhen::Every(CronWhenEvery { minutes: (n as i64) * 15 }),
                n % 2 == 0,
                now - (n as i64) * HOUR_MS,
            ),
        }));
    }

    b.apply(facts);
}

fn build_extreme(b: &mut ScenarioBuilder) {
    build_typical(b);
    let c = copy();
    let ex = &c.extreme;
    let now = b.now();
    let mut facts = Vec::new();

    facts.push(Fact::CallChanged(FactCallChanged {
        at: now,
        state: CallState::Error,
        reason: ex.call_error.clone(),
    }));

    // Conflict + urgent + long CJK/EN/URL title.
    let mut w_conf = worker("w-ext-1", &c.names.conflict_hunter, "laozhou", "codex", now - 30 * MIN_MS);
    bind_worker_issue(
        &mut w_conf,
        "i-ext-conflict",
        Some("vibevalley"),
        None,
        Some("/tmp/vibevalley/.worktrees/i-ext-conflict"),
        false,
    );
    w_conf.phase = Phase::done();
    w_conf.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Completed,
        summary: ex.conflict_summary.clone(),
        at: now - 4 * MIN_MS,
        spent: Some(spent(990_000, 3.85)),
        answer: None,
        fix: None,
    });
    facts.push(Fact::SessionChanged(FactSessionChanged { at: now, session: w_conf }));

    let mut i_conf = issue("i-ext-conflict", 901, &c.long_zh, Priority::Urgent, now - 4 * HOUR_MS);
    i_conf.repo = Some("vibevalley".into());
    i_conf.description = format!("{LONG_EN}\n\n{}", c.long_zh);
    i_conf.conflict = Some(Conflict {
        base: "main".into(),
        files: vec![
            "crates/vibevalley-core/src/core.rs".into(),
            "apps/mac/ui/vv/web/features/issue/views/Board.tsx".into(),
        ],
    });
    i_conf.findings = vec![Finding {
        id: "f1".into(),
        text: ex.conflict_finding.clone(),
        at: now - 3 * MIN_MS,
        resolved: false,
    }];
    i_conf.delivery_evidence = Some(DeliveryEvidence {
        reviews: vec![],
        check: Some(ProjectCheckReceipt {
            target_branch: "main".into(),
            target_commit: "abc1234".into(),
            source_tree: "tree-src".into(),
            candidate_commit: "def5678".into(),
            candidate_tree: "tree-cand".into(),
            status: ProjectCheckStatus::Failed,
            command: Some("vp run rust:check".into()),
            output: Some("error[E0599]: method not found in `BoardCard`".into()),
        }),
        merged_commit: None,
    });
    assign(&mut i_conf, "laozhou", "w-ext-1", now - 30 * MIN_MS);
    facts.push(Fact::IssueChanged(FactIssueChanged { at: now, issue: i_conf }));

    let mut i_long_en = issue("i-ext-en", 902, LONG_EN, Priority::High, now - 2 * HOUR_MS);
    i_long_en.repo = Some("vibevalley".into());
    i_long_en.queued_at = Some(now - 2 * MIN_MS);
    facts.push(Fact::IssueChanged(FactIssueChanged { at: now, issue: i_long_en }));

    b.apply(facts);
}

fn build_edge(b: &mut ScenarioBuilder) -> SliceBundle {
    let c = copy();
    let e = &c.edge;
    let now = b.now();
    let mut facts = Vec::new();

    facts.push(Fact::CallChanged(FactCallChanged {
        at: now,
        state: CallState::Ending,
        reason: e.call_ending.clone(),
    }));

    facts.push(Fact::MachineChanged(FactMachineChanged {
        at: now,
        machine: Machine {
            id: "local".into(),
            name: "Mac Studio".into(),
            here: true,
            online: true,
            joined_at: now - 72 * HOUR_MS,
            ..Machine::default()
        },
    }));

    // Remaining connector states: Scanned, Verify, Pairing (with Off/Waiting/Connected/Paused in Typical/Dense).
    for st in [
        connector(ConnectorID::Weixin, ConnectorState::Scanned, Some("general"), None, 0, now - 5 * MIN_MS),
        connector(ConnectorID::Feishu, ConnectorState::Verify, Some("general"), None, 1, now - 4 * MIN_MS),
        connector(ConnectorID::Qq, ConnectorState::Pairing, None, None, 0, now - 3 * MIN_MS),
    ] {
        facts.push(Fact::ConnectorChanged(FactConnectorChanged { at: now, status: st }));
    }

    // 999+ unread across parent channel + thread + direct channel, plus user mention.
    let mut general = channel("general", ChannelType::Channel, true, Some("general"), &e.general_desc, now - MIN_MS);
    general.last_number = Some(1500);
    general.unread = Some(1248);
    general.last = Some(ChannelLast {
        from: "w-edge-pr".into(),
        name: c.names.laozhou.clone(),
        text: e.general_last_tpl.replace("{sha}", LONG_SHA),
        at: now - MIN_MS,
    });
    let mut thread = channel("t-edge-burst", ChannelType::Thread, false, None, "", now - 2 * MIN_MS);
    thread.parent = Some("general".into());
    thread.root_number = Some(1400);
    thread.replies = 37;
    thread.unread = Some(37);
    thread.subject_kind = Some(SubjectKind::Issue);
    thread.subject_id = Some("i-edge-pr-open".into());
    thread.title = e.thread_title.clone();
    let mut dm = channel("dm-orch", ChannelType::Direct, false, Some(&c.names.orchestrator), "", now - 3 * MIN_MS);
    dm.peer = Some(format!("profile:{DEFAULT_ORCHESTRATOR}"));
    dm.unread = Some(2);
    for ch in [general, thread, dm] {
        facts.push(Fact::ChannelChanged(FactChannelChanged { at: now, channel: ch }));
    }

    let mut mention_msg = message(
        "general",
        1500,
        Actor::Agent {
            id: "xiaolin".into(),
            role: AgentRole::Worker,
            name: Some(c.names.xiaolin.clone()),
            for_user: None,
        },
        MessageKind::Chat,
        &e.mention_tpl.replace("{url}", LONG_PR_URL),
        now - MIN_MS,
    );
    mention_msg.id = "m-edge-mention".into();
    mention_msg.from = "w-edge-ask".into();
    facts.push(Fact::UserMentionsChanged(FactUserMentionsChanged {
        at: now,
        mentions: vec![UserMention {
            message: mention_msg,
            channel: "general".into(),
            address: "#general".into(),
        }],
    }));

    // Pending cron triggers InboxKind::CronAsk.
    let mut pending_cron = cron(
        "c-edge-ask",
        &e.pending_cron_name,
        CronWhen::Cron(CronWhenExpr { expr: "0 9 * * 1-5".into() }),
        true,
        now - 15 * MIN_MS,
    );
    pending_cron.pending = true;
    facts.push(Fact::CronChanged(FactCronChanged { at: now, cron: pending_cron }));

    // Media jobs covering all 8 MediaPhase::ALL plus an active understanding job (excluded by MediaSummary).
    facts.push(Fact::MediaChanged(FactMediaChanged {
        at: now,
        jobs: edge_media_jobs(now),
    }));

    // Standing orchestrator session + issue (exercises IssueCardKind::Orchestrator and verifies running_slots excludes orchestrators).
    let mut s_orch = Session::new(
        "orch-1",
        SessionController::Daemon,
        &c.names.orchestrator,
        ORCHESTRATOR_RUNTIME,
        ExecutionPolicy::SandboxDir,
        now - 2 * HOUR_MS,
    );
    s_orch.profile = Some(DEFAULT_ORCHESTRATOR.into());
    s_orch.phase = Phase::working(now - MIN_MS, SessionAction::Search, "issue_list");
    s_orch.attach_binding(ContextRef::Channel { id: "general".into() });
    facts.push(Fact::SessionChanged(FactSessionChanged { at: now, session: s_orch }));

    let mut i_orch = issue("i-edge-orch", 810, &e.orch_issue_title, Priority::Medium, now - 30 * MIN_MS);
    i_orch.deliver = Deliverable::Answer;
    i_orch.assignments.push(Assignment {
        id: "as-i-edge-orch".into(),
        issue: "i-edge-orch".into(),
        agent: DEFAULT_ORCHESTRATOR.into(),
        assigned_at: now - 20 * MIN_MS,
        ended_at: None,
        executions: vec![Execution::Orchestrator {
            session: "orch-1".into(),
            started_at: now - 20 * MIN_MS,
        }],
    });
    i_orch.last_run = Some(IssueLastRun {
        started_at: now - 20 * MIN_MS,
        ended_at: None,
        outcome: None,
    });
    facts.push(Fact::IssueChanged(FactIssueChanged { at: now, issue: i_orch }));

    // 1. Asking -> IssuePromptKind::Asking + InboxKind::Ask
    let mut w_ask = worker("w-edge-ask", &c.names.xiaolin, "xiaolin", "claude", now - 45 * MIN_MS);
    bind_worker_issue(&mut w_ask, "i-edge-ask", Some("vibevalley"), None, None, false);
    w_ask.phase = Phase::resting();
    w_ask.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Completed,
        summary: e.ask_summary.clone(),
        at: now - 10 * MIN_MS,
        spent: Some(spent(50_000, 0.12)),
        answer: None,
        fix: None,
    });
    let mut i_ask = issue("i-edge-ask", 811, &e.ask_title, Priority::High, now - 50 * MIN_MS);
    i_ask.repo = Some("vibevalley".into());
    i_ask.questions = vec![Question {
        question: e.ask_question.clone(),
        options: vec![e.ask_opt_1.clone(), e.ask_opt_2.clone()],
    }];
    assign(&mut i_ask, "xiaolin", "w-edge-ask", now - 45 * MIN_MS);

    // 2. Open PR + failed check + huge ¥1,234.56 spent + long unbroken SHA/URL -> ReviewAfterFailedCheck + Deliverable::PullRequest
    let mut w_pr = worker("w-edge-pr", &c.names.laozhou, "laozhou", "codex", now - 3 * HOUR_MS);
    bind_worker_issue(
        &mut w_pr,
        "i-edge-pr-open",
        Some("vibevalley"),
        Some("issue-812-pr-check"),
        Some("/tmp/vibevalley/.worktrees/i-edge-pr-open"),
        false,
    );
    w_pr.runs = 7;
    w_pr.phase = Phase::done();
    w_pr.spent = Some(spent(48_500_000, 1234.56));
    w_pr.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Completed,
        summary: e.pr_summary_tpl.replace("{sha}", LONG_SHA),
        at: now - 6 * MIN_MS,
        spent: Some(spent(48_500_000, 1234.56)),
        answer: None,
        fix: None,
    });
    let mut i_pr = issue(
        "i-edge-pr-open",
        812,
        &e.pr_title_tpl.replace("{url}", LONG_PR_URL),
        Priority::Urgent,
        now - 4 * HOUR_MS,
    );
    i_pr.repo = Some("vibevalley".into());
    i_pr.description = format!("Commit SHA: {LONG_SHA}\nURL: {LONG_PR_URL}\n{LONG_EN}");
    i_pr.deliver = Deliverable::PullRequest;
    i_pr.pull_request = Some(PullRequest {
        url: LONG_PR_URL.into(),
        number: 4242,
        state: PullRequestState::Open,
    });
    i_pr.delivery_evidence = Some(DeliveryEvidence {
        reviews: vec![],
        check: Some(ProjectCheckReceipt {
            target_branch: "main".into(),
            target_commit: LONG_SHA.into(),
            source_tree: "abcdef0123456789abcdef0123456789abcdef01".into(),
            candidate_commit: "fedcba9876543210fedcba9876543210fedcba98".into(),
            candidate_tree: "9876543210fedcba9876543210fedcba98765432".into(),
            status: ProjectCheckStatus::Failed,
            command: Some("vp run release:verify".into()),
            output: Some("FAIL pr-check: clippy warning in crates/vibevalley-core/src/scenario.rs".into()),
        }),
        merged_commit: None,
    });
    assign(&mut i_pr, "laozhou", "w-edge-pr", now - 3 * HOUR_MS);

    // 3. Reviewed + Deliverable::Branch -> IssuePromptKind::Reviewed
    let mut w_rev = worker("w-edge-rev", &c.names.laozhou, "laozhou", "claude", now - 90 * MIN_MS);
    bind_worker_issue(&mut w_rev, "i-edge-reviewed", Some("vibevalley"), None, None, false);
    w_rev.phase = Phase::done();
    w_rev.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Completed,
        summary: e.rev_summary.clone(),
        at: now - 9 * MIN_MS,
        spent: Some(spent(91_000, 0.21)),
        answer: None,
        fix: None,
    });
    let mut i_rev = issue("i-edge-reviewed", 813, &e.rev_title, Priority::Medium, now - 2 * HOUR_MS);
    i_rev.repo = Some("vibevalley".into());
    i_rev.deliver = Deliverable::Branch;
    i_rev.reviewed_at = Some(now - 8 * MIN_MS);
    assign(&mut i_rev, "laozhou", "w-edge-rev", now - 90 * MIN_MS);

    // 4. HandedBack + Deliverable::Answer -> IssuePromptKind::HandedBack
    let answer = IssueAnswer {
        conclusion: e.hand_conclusion.clone(),
        evidence: vec!["crates/vibevalley-core/src/status.rs".into()],
        unsure: vec![],
        next: vec![],
    };
    let mut w_hand = worker("w-edge-hand", &c.names.xiaolin, "xiaolin", "claude", now - 70 * MIN_MS);
    bind_worker_issue(&mut w_hand, "i-edge-handed", Some("vibevalley"), None, None, false);
    w_hand.phase = Phase::done();
    w_hand.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Completed,
        summary: e.hand_summary.clone(),
        at: now - 11 * MIN_MS,
        spent: Some(spent(60_000, 0.15)),
        answer: Some(answer.clone()),
        fix: None,
    });
    let mut i_hand = issue("i-edge-handed", 814, &e.hand_title, Priority::Low, now - 80 * MIN_MS);
    i_hand.repo = Some("vibevalley".into());
    i_hand.deliver = Deliverable::Answer;
    i_hand.answer = Some(answer);
    assign(&mut i_hand, "xiaolin", "w-edge-hand", now - 70 * MIN_MS);

    // 5. StuckConflict -> StuckReason::Conflict + IssuePromptKind::StuckConflict + InboxKind::Conflict
    let mut w_conf = worker("w-edge-conf", &c.names.ajie, "ajie", "codex", now - 60 * MIN_MS);
    bind_worker_issue(&mut w_conf, "i-edge-conflict", Some("vibevalley"), None, None, false);
    w_conf.phase = Phase::done();
    w_conf.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Completed,
        summary: e.conf_summary.clone(),
        at: now - 12 * MIN_MS,
        spent: Some(spent(72_000, 0.18)),
        answer: None,
        fix: None,
    });
    let mut i_conf = issue("i-edge-conflict", 815, &e.conf_title, Priority::Urgent, now - 65 * MIN_MS);
    i_conf.repo = Some("vibevalley".into());
    i_conf.conflict = Some(Conflict {
        base: "main".into(),
        files: vec!["crates/vibevalley-core/src/core.rs".into(), "packages/protocol/src/core/schema.ts".into()],
    });
    assign(&mut i_conf, "ajie", "w-edge-conf", now - 60 * MIN_MS);

    // 6. StuckFailed -> StuckReason::Failed + IssuePromptKind::StuckFailed + InboxKind::Fix
    let mut w_fail = worker("w-edge-fail", &c.names.ajie, "ajie", "claude", now - 55 * MIN_MS);
    bind_worker_issue(&mut w_fail, "i-edge-failed", Some("vibevalley"), None, None, false);
    w_fail.phase = Phase::failed();
    w_fail.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Failed,
        summary: e.fail_summary.clone(),
        at: now - 13 * MIN_MS,
        spent: Some(spent(40_000, 0.09)),
        answer: None,
        fix: None,
    });
    let mut i_fail = issue("i-edge-failed", 816, &e.fail_title, Priority::High, now - 60 * MIN_MS);
    i_fail.repo = Some("vibevalley".into());
    assign(&mut i_fail, "ajie", "w-edge-fail", now - 55 * MIN_MS);

    // 7. StuckInterrupted + needs_reconciliation -> StuckReason::Interrupted + IssuePromptKind::StuckInterrupted + needs_worktree_check + InboxKind::Interrupted
    let mut w_int = worker("w-edge-int", &c.names.laozhou, "laozhou", "claude", now - 50 * MIN_MS);
    bind_worker_issue(
        &mut w_int,
        "i-edge-interrupted",
        Some("vibevalley"),
        None,
        Some("/tmp/vibevalley/.worktrees/i-edge-interrupted"),
        false,
    );
    w_int.phase = Phase::resting();
    w_int.last_run = Some(LastRun {
        needs_reconciliation: true,
        outcome: Outcome::Interrupted,
        summary: e.int_summary.clone(),
        at: now - 14 * MIN_MS,
        spent: Some(spent(88_000, 0.19)),
        answer: None,
        fix: None,
    });
    let mut i_int = issue("i-edge-interrupted", 817, &e.int_title, Priority::High, now - 55 * MIN_MS);
    i_int.repo = Some("vibevalley".into());
    assign(&mut i_int, "laozhou", "w-edge-int", now - 50 * MIN_MS);

    // 8. StuckQuiet -> StuckReason::Quiet + IssuePromptKind::StuckQuiet + InboxKind::Quiet
    let mut w_quiet = worker("w-edge-quiet", &c.names.xiaolin, "xiaolin", "codex", now - 40 * MIN_MS);
    bind_worker_issue(&mut w_quiet, "i-edge-quiet", Some("vibevalley"), None, None, false);
    w_quiet.phase = Phase::Working(PhaseWorking {
        since: now - 35 * MIN_MS,
        quiet_since: Some(now - 25 * MIN_MS),
        retry: None,
        doing: Doing {
            action: SessionAction::RunCommand,
            label: "cargo test --workspace".into(),
        },
    });
    let mut i_quiet = issue("i-edge-quiet", 818, &e.quiet_title, Priority::Medium, now - 45 * MIN_MS);
    i_quiet.repo = Some("vibevalley".into());
    assign(&mut i_quiet, "xiaolin", "w-edge-quiet", now - 40 * MIN_MS);

    // 9. Defensive StuckUnknown issue (stage.stuck cleared right before frame_of)
    let mut w_unk = worker("w-edge-unk", &c.names.ajie, "ajie", "claude", now - 38 * MIN_MS);
    bind_worker_issue(&mut w_unk, "i-edge-stuck-unknown", Some("vibevalley"), None, None, false);
    w_unk.phase = Phase::failed();
    w_unk.last_run = Some(LastRun {
        needs_reconciliation: false,
        outcome: Outcome::Failed,
        summary: e.unk_summary.clone(),
        at: now - 15 * MIN_MS,
        spent: None,
        answer: None,
        fix: None,
    });
    let mut i_unk = issue("i-edge-stuck-unknown", 819, &e.unk_title, Priority::Low, now - 42 * MIN_MS);
    i_unk.repo = Some("vibevalley".into());
    assign(&mut i_unk, "ajie", "w-edge-unk", now - 38 * MIN_MS);

    // 10. Deep 1-parent-6-child family with chained blocked_by dependencies
    let mut i_fam = issue("i-edge-family", 800, &e.fam_title, Priority::High, now - 6 * HOUR_MS);
    i_fam.repo = Some("vibevalley".into());

    let mut f1 = issue("i-edge-fam-1", 801, &e.fam_1_title, Priority::High, now - 5 * HOUR_MS);
    f1.parent = Some("i-edge-family".into());
    f1.repo = Some("vibevalley".into());
    f1.delivered = Some(Landing::Merged);
    f1.closed_at = Some(now - 4 * HOUR_MS);

    let mut f2 = issue("i-edge-fam-2", 802, &e.fam_2_title, Priority::High, now - 5 * HOUR_MS + MIN_MS);
    f2.parent = Some("i-edge-family".into());
    f2.blocked_by = vec!["i-edge-fam-1".into()];
    f2.repo = Some("vibevalley".into());
    f2.delivered = Some(Landing::Merged);
    f2.closed_at = Some(now - 3 * HOUR_MS);

    let mut f3 = issue("i-edge-fam-3", 803, &e.fam_3_title, Priority::Low, now - 5 * HOUR_MS + 2 * MIN_MS);
    f3.parent = Some("i-edge-family".into());
    f3.blocked_by = vec!["i-edge-fam-2".into()];
    f3.repo = Some("vibevalley".into());
    f3.canceled = Some(IssueCanceled::Dismissed);
    f3.closed_at = Some(now - 2 * HOUR_MS);

    let mut w_fam4 = worker("w-edge-fam4", &c.names.laozhou, "laozhou", "codex", now - 20 * MIN_MS);
    bind_worker_issue(&mut w_fam4, "i-edge-fam-4", Some("vibevalley"), None, None, false);
    w_fam4.phase = Phase::working(now - 10 * MIN_MS, SessionAction::EditFile, "status.rs");

    let mut f4 = issue("i-edge-fam-4", 804, &e.fam_4_title, Priority::High, now - 5 * HOUR_MS + 3 * MIN_MS);
    f4.parent = Some("i-edge-family".into());
    f4.blocked_by = vec!["i-edge-fam-2".into(), "i-edge-fam-3".into()];
    f4.repo = Some("vibevalley".into());
    assign(&mut f4, "laozhou", "w-edge-fam4", now - 20 * MIN_MS);

    let mut f5 = issue("i-edge-fam-5", 805, &e.fam_5_title, Priority::Medium, now - 5 * HOUR_MS + 4 * MIN_MS);
    f5.parent = Some("i-edge-family".into());
    f5.blocked_by = vec!["i-edge-fam-4".into()];
    f5.repo = Some("vibevalley".into());
    f5.queued_at = Some(now - 18 * MIN_MS);

    let mut f6 = issue("i-edge-fam-6", 806, &e.fam_6_title, Priority::Medium, now - 5 * HOUR_MS + 5 * MIN_MS);
    f6.parent = Some("i-edge-family".into());
    f6.blocked_by = vec!["i-edge-fam-4".into(), "i-edge-fam-5".into()];
    f6.repo = Some("vibevalley".into());

    // 11. Closed issues covering all remaining Landing::ALL + PullRequestState::{Merged, Closed} + CanceledReopenable
    let mut i_merged = issue("i-edge-land-merged", 820, &e.land_merged_title, Priority::Medium, now - 10 * HOUR_MS);
    i_merged.repo = Some("vibevalley".into());
    i_merged.delivered = Some(Landing::Merged);
    i_merged.closed_at = Some(now - 9 * HOUR_MS);

    let mut i_land_pr = issue("i-edge-land-pr", 821, &e.land_pr_title, Priority::Medium, now - 11 * HOUR_MS);
    i_land_pr.repo = Some("vibevalley".into());
    i_land_pr.deliver = Deliverable::PullRequest;
    i_land_pr.pull_request = Some(PullRequest {
        url: "https://github.com/vibevalley/vibevalley/pull/4201".into(),
        number: 4201,
        state: PullRequestState::Merged,
    });
    i_land_pr.delivered = Some(Landing::PullRequest);
    i_land_pr.closed_at = Some(now - 8 * HOUR_MS);

    let mut i_land_sub = issue("i-edge-land-submitted", 822, &e.land_sub_title, Priority::Low, now - 12 * HOUR_MS);
    i_land_sub.repo = Some("vibevalley".into());
    i_land_sub.deliver = Deliverable::Branch;
    i_land_sub.delivered = Some(Landing::Submitted);
    i_land_sub.closed_at = Some(now - 7 * HOUR_MS);

    let mut i_land_kept = issue("i-edge-land-kept", 823, &e.land_kept_title, Priority::Low, now - 13 * HOUR_MS);
    i_land_kept.repo = Some("vibevalley".into());
    i_land_kept.delivered = Some(Landing::Kept);
    i_land_kept.closed_at = Some(now - 6 * HOUR_MS);

    let mut i_land_none = issue("i-edge-land-none", 824, &e.land_none_title, Priority::Low, now - 14 * HOUR_MS);
    i_land_none.deliver = Deliverable::Answer;
    i_land_none.delivered = Some(Landing::None);
    i_land_none.closed_at = Some(now - 5 * HOUR_MS);

    let mut i_canceled = issue("i-edge-canceled", 825, &e.canceled_title, Priority::Low, now - 15 * HOUR_MS);
    i_canceled.repo = Some("vibevalley".into());
    i_canceled.deliver = Deliverable::PullRequest;
    i_canceled.pull_request = Some(PullRequest {
        url: "https://github.com/vibevalley/vibevalley/pull/4199".into(),
        number: 4199,
        state: PullRequestState::Closed,
    });
    i_canceled.canceled = Some(IssueCanceled::Lost);
    i_canceled.closed_at = Some(now - 4 * HOUR_MS);

    let i_draft = issue("i-edge-draft", 826, &e.draft_title, Priority::Low, now - 3 * MIN_MS);

    for s in [w_ask, w_pr, w_rev, w_hand, w_conf, w_fail, w_int, w_quiet, w_unk, w_fam4] {
        facts.push(Fact::SessionChanged(FactSessionChanged { at: now, session: s }));
    }
    for item in [
        i_ask,
        i_pr,
        i_rev,
        i_hand,
        i_conf,
        i_fail,
        i_int,
        i_quiet,
        i_unk,
        i_fam,
        f1,
        f2,
        f3,
        f4,
        f5,
        f6,
        i_merged,
        i_land_pr,
        i_land_sub,
        i_land_kept,
        i_land_none,
        i_canceled,
        i_draft,
    ] {
        facts.push(Fact::IssueChanged(FactIssueChanged { at: now, issue: item }));
    }

    let budget_alert = InboxItem {
        id: "durable:budget_reached:task-edge-budget:1795194383624:0".into(),
        kind: InboxKind::BudgetReached,
        from: InboxFrom::Runtime(InboxFromRuntime {}),
        who: "Runtime".into(),
        text: e.budget_text.clone(),
        at: now - MIN_MS,
        target: InboxTarget::Runtime(InboxTargetRuntime {
            task_id: "task-edge-budget".into(),
            session_id: Some("w-edge-pr".into()),
        }),
        words: InboxWords {
            label: e.budget_label.clone(),
            title: e.budget_title.clone(),
            body: e.budget_text.clone(),
            tray: e.budget_title.clone(),
        },
    };
    facts.push(Fact::runtime_inbox_changed(now - MIN_MS, vec![budget_alert]));

    b.apply(facts);

    // Exercise the defensive wire case where a stuck stage carries no stuck reason (IssuePromptKind::StuckUnknown).
    let mut state = b.core.state().clone();
    if let Some(unknown) = state.issues.iter_mut().find(|i| i.id == "i-edge-stuck-unknown") {
        unknown.stage.state = IssueStageKind::Stuck;
        unknown.stage.stuck = None;
        unknown.stage.prompt = crate::status::issue_prompt_of(unknown);
    }
    let seq = b.core.seq();
    crate::slice_bundle(&state, b.effects.clone(), seq)
}

fn edge_image_job(id: &str, phase: MediaPhase, problem: &str, now: Millis) -> MediaJob {
    MediaJob::MediaImageJob(MediaImageJob {
        kind: MediaImageJobKind::Image,
        id: id.into(),
        prompt: copy().edge.media_image_tpl.replace("{phase}", phase.as_str()),
        model: "moss-image-1".into(),
        connection: "moss-main".into(),
        revision: 1,
        source: MediaSource::User {},
        usage: (phase == MediaPhase::Ready).then_some(MediaImageUsage {
            images: 1,
            width: 1024,
            height: 1024,
        }),
        phase,
        phase_text: phase.as_str().into(),
        problem: problem.into(),
        attachment: (phase == MediaPhase::Ready).then(|| Attachment {
            id: "lib-edge-img".into(),
            name: "edge-poster.png".into(),
            r#type: "image/png".into(),
            size: 256_000,
            width: None,
            height: None,
        }),
        can_cancel: matches!(phase, MediaPhase::Queued | MediaPhase::Generating | MediaPhase::Downloading),
        can_retry_download: phase == MediaPhase::DownloadFailed,
        created_at: now - 10 * MIN_MS,
        updated_at: now - MIN_MS,
    })
}

fn edge_speech_job(id: &str, phase: MediaPhase, problem: &str, now: Millis) -> MediaJob {
    MediaJob::MediaSpeechJob(MediaSpeechJob {
        kind: MediaSpeechJobKind::Speech,
        id: id.into(),
        prompt: copy().edge.media_speech_tpl.replace("{phase}", phase.as_str()),
        model: "moss-tts-1.5-flash".into(),
        connection: "moss-main".into(),
        revision: 1,
        source: MediaSource::Orchestrator {
            agent: DEFAULT_ORCHESTRATOR.into(),
            channel: "general".into(),
        },
        voice: "voice-warm".into(),
        format: MediaAudioFormat::Wav,
        content_type: Some("audio/wav".into()),
        metadata: None,
        usage: None,
        can_resume: Some(false),
        can_release: phase == MediaPhase::Ready,
        phase,
        phase_text: phase.as_str().into(),
        problem: problem.into(),
        attachment: None,
        result_input: None,
        can_cancel: matches!(phase, MediaPhase::Queued | MediaPhase::Generating | MediaPhase::Downloading),
        can_retry_download: phase == MediaPhase::DownloadFailed,
        created_at: now - 8 * MIN_MS,
        updated_at: now - MIN_MS,
    })
}

fn edge_media_jobs(now: Millis) -> Vec<MediaJob> {
    vec![
        edge_image_job("job-edge-queued", MediaPhase::Queued, "", now),
        edge_image_job("job-edge-generating", MediaPhase::Generating, "", now),
        edge_speech_job("job-edge-downloading", MediaPhase::Downloading, "", now),
        edge_image_job("job-edge-ready", MediaPhase::Ready, "", now),
        edge_image_job("job-edge-failed", MediaPhase::Failed, "provider quota exceeded", now),
        edge_speech_job("job-edge-unknown", MediaPhase::Unknown, "remote poll timed out", now),
        edge_image_job("job-edge-canceled", MediaPhase::Canceled, "", now),
        edge_speech_job("job-edge-dl-failed", MediaPhase::DownloadFailed, "connection reset while saving audio", now),
        MediaJob::MediaUnderstandingJob(MediaUnderstandingJob {
            kind: MediaUnderstandingJobKind::Understanding,
            id: "job-edge-understanding".into(),
            prompt: copy().edge.media_understanding_prompt.clone(),
            inputs: vec![MediaInputReference {
                id: "in-edge-1".into(),
                kind: MediaInputKind::Image,
                name: "edge-trace.png".into(),
                mime: "image/png".into(),
                size: 120_000,
                hash: LONG_SHA.into(),
            }],
            model: "moss-vision-1".into(),
            connection: "moss-main".into(),
            revision: 1,
            source: MediaSource::User {},
            authorization: None,
            phase: MediaUnderstandingPhase::Generating,
            phase_text: "generating".into(),
            problem: String::new(),
            result: None,
            cleanup: MediaCleanup::Pending,
            cleanup_text: String::new(),
            can_cancel: true,
            can_cleanup: false,
            can_retry_download: LitFalse,
            created_at: now - 2 * MIN_MS,
            updated_at: now - MIN_MS,
        }),
    ]
}

fn spent(tokens: i64, cny: f64) -> Spent {
    Spent {
        tokens,
        cny: Some(JsNumber::from(cny)),
    }
}

/// Gives a scenario issue an acceptance table tallied as `passed`, `failed` and `pending` rows.
fn acceptance(issue: &mut Issue, passed: i64, failed: i64, pending: i64) {
    issue.acceptance_note_id = Some(format!("note_acc_{}", issue.id));
    issue.acceptance = Some(vibevalley_protocol::AcceptanceProgress {
        passed,
        failed,
        pending,
        not_applicable: 0,
        total: passed + failed + pending,
    });
}

fn issue(id: &str, number: i64, title: &str, priority: Priority, created_at: Millis) -> Issue {
    let mut t = Issue::new(id, number, title, created_at);
    t.priority = priority;
    t
}

fn worker(id: &str, name: &str, agent: &str, runtime: &str, hired_at: Millis) -> Session {
    let mut s = Session::new(
        id,
        SessionController::IssueBoard,
        name,
        runtime,
        ExecutionPolicy::DirectCwd {
            repo: Some("vibevalley".into()),
            permission_mode: SessionPermissionMode::Bypass,
        },
        hired_at,
    );
    s.profile = (!agent.is_empty()).then(|| agent.into());
    s.runs = 1;
    s
}

fn bind_worker_issue(s: &mut Session, _issue_id: impl Into<IssueId>, repo: Option<&str>, _branch: Option<&str>, cwd: Option<&str>, _refining: bool) {
    if let Some(cwd) = cwd {
        s.cwd = Some(cwd.into());
    }
    if let Some(repo) = repo {
        s.policy = ExecutionPolicy::DirectCwd {
            repo: Some(repo.into()),
            permission_mode: SessionPermissionMode::Bypass,
        };
    }
}

fn assign(t: &mut Issue, agent: &str, session: &str, at: Millis) {
    t.assignments.push(Assignment {
        id: format!("as-{}", t.id),
        issue: t.id.clone(),
        agent: agent.into(),
        assigned_at: at,
        ended_at: None,
        executions: vec![Execution::Worker {
            session: session.into(),
            started_at: at,
        }],
    });
    t.queued_at = Some(at);
}

fn assign_pending(t: &mut Issue, agent: &str, at: Millis) {
    t.assignments.push(Assignment {
        id: format!("as-{}", t.id),
        issue: t.id.clone(),
        agent: agent.into(),
        assigned_at: at,
        ended_at: None,
        executions: vec![],
    });
}

fn channel(id: &str, r#type: ChannelType, default: bool, name: Option<&str>, description: &str, at: Millis) -> Channel {
    Channel {
        id: id.into(),
        r#type,
        default,
        peer: None,
        orchestrator: Some("orchestrator".into()),
        members: None,
        parent: None,
        category: String::new(),
        position: Some(1),
        archived: None,
        notify: Notify::All,
        root: None,
        root_number: None,
        name: name.map(str::to_string),
        description: description.into(),
        repo: None,
        subject_kind: None,
        subject_id: None,
        last_number: None,
        replies: 0,
        read: None,
        unread: None,
        title: name.unwrap_or(id).into(),
        last: None,
        at,
    }
}

fn message(channel: &str, number: i64, actor: Actor, kind: MessageKind, text: &str, at: Millis) -> ChatMessage {
    let (from, name) = match &actor {
        Actor::User { id, name } | Actor::Agent { id, name, .. } | Actor::System { id, name } => (id.clone(), name.clone().unwrap_or_else(|| id.clone())),
    };
    ChatMessage {
        id: format!("m-{channel}-{number}"),
        number,
        channel: channel.into(),
        from,
        actor,
        name,
        agent: None,
        kind,
        text: text.into(),
        mentions: vec![],
        session: None,
        run: None,
        outcome: None,
        spent: None,
        spoken: false,
        send_key: None,
        at,
        revision: 1,
        reply_to: None,
        edited: None,
        deleted: None,
        pinned: None,
        reactions: vec![],
        attachments: vec![],
        embeds: vec![],
        note: None,
        view_context: None,
    }
}

fn cron(id: &str, name: &str, when: CronWhen, enabled: bool, created: Millis) -> Cron {
    Cron {
        id: id.into(),
        name: name.into(),
        text: copy().common.cron_text_tpl.replace("{name}", name),
        channel: "general".into(),
        agent: Some("orchestrator".into()),
        repo: Some("vibevalley".into()),
        when,
        tz: "Asia/Shanghai".into(),
        enabled,
        created,
        last_run: Some(created + HOUR_MS),
        by: ActorKind::User,
        pending: false,
    }
}

fn connector(id: ConnectorID, state: ConnectorState, channel: Option<&str>, user: Option<&str>, pending: i64, since: Millis) -> ConnectorStatus {
    ConnectorStatus {
        id,
        state,
        qr: String::new(),
        pair_code: String::new(),
        channel: channel.map(str::to_string),
        user: user.map(str::to_string),
        since: Some(since),
        last_inbound: Some(since + MIN_MS),
        paused_until: if state == ConnectorState::Paused { Some(since + HOUR_MS) } else { None },
        pending,
        error: String::new(),
    }
}

fn default_media_jobs(now: Millis) -> Vec<MediaJob> {
    let cm = &copy().common;
    vec![
        MediaJob::MediaImageJob(MediaImageJob {
            kind: MediaImageJobKind::Image,
            id: "job-img-ready".into(),
            prompt: cm.default_image_prompt.clone(),
            model: "moss-image-1".into(),
            connection: "moss-main".into(),
            revision: 1,
            source: MediaSource::User {},
            usage: Some(MediaImageUsage {
                images: 1,
                width: 1024,
                height: 1024,
            }),
            phase: MediaPhase::Ready,
            phase_text: cm.media_ready_text.clone(),
            problem: String::new(),
            attachment: Some(Attachment {
                id: "lib-poster".into(),
                name: "farm-poster.png".into(),
                r#type: "image/png".into(),
                size: 482_113,
                width: None,
                height: None,
            }),
            can_cancel: false,
            can_retry_download: false,
            created_at: now - 30 * MIN_MS,
            updated_at: now - 29 * MIN_MS,
        }),
        MediaJob::MediaSpeechJob(MediaSpeechJob {
            kind: MediaSpeechJobKind::Speech,
            id: "job-speech-ready".into(),
            prompt: cm.default_speech_prompt.clone(),
            model: "moss-tts-1.5-flash".into(),
            connection: "moss-main".into(),
            revision: 1,
            source: MediaSource::Orchestrator {
                agent: "orchestrator".into(),
                channel: "general".into(),
            },
            voice: "voice-warm".into(),
            format: MediaAudioFormat::Wav,
            content_type: Some("audio/wav".into()),
            metadata: None,
            usage: Some(MediaAudioUsage {
                input_characters: Some(12),
                prompt_tokens: None,
                completion_tokens: None,
                total_tokens: None,
                input_audio_seconds: None,
            }),
            can_resume: Some(false),
            can_release: true,
            phase: MediaPhase::Ready,
            phase_text: cm.media_ready_text.clone(),
            problem: String::new(),
            attachment: Some(Attachment {
                id: "lib-speech".into(),
                name: "speech.wav".into(),
                r#type: "audio/wav".into(),
                size: 115_244,
                width: None,
                height: None,
            }),
            result_input: None,
            can_cancel: false,
            can_retry_download: false,
            created_at: now - 20 * MIN_MS,
            updated_at: now - 19 * MIN_MS,
        }),
    ]
}

fn session_event(seq: i64, time: Millis, r#type: SessionEventType, run: &str, text: &str) -> SessionEvent {
    let mut ev = SessionEvent::new(seq, 1, time, vibevalley_protocol::SessionEventKind::from_type_and_text(r#type, text.into()));
    ev.run = Some(run.into());
    ev
}

fn tool_call(seq: i64, time: Millis, run: &str, action: ToolAction, tool: &str, input: &str) -> SessionEvent {
    let mut ev = SessionEvent::new(
        seq,
        1,
        time,
        vibevalley_protocol::SessionEventKind::ToolCall {
            text: String::new(),
            action: Some(action),
            action_text: Some(input.into()),
            tool: Some(tool.into()),
            input: Some(input.into()),
            output: None,
            ok: None,
            attachments: None,
            connection: None,
        },
    );
    ev.run = Some(run.into());
    ev
}

/// The log of the session a scenario's run views read (`session.event.list`): one finished run, then for every density
/// but `minimal` a second run still working; `dense` adds fifty-odd steps to the first run.
pub fn session_events(density: Density) -> Vec<SessionEvent> {
    use SessionEventType as T;
    if density == Density::Empty {
        return Vec::new();
    }
    let ev = &copy().events;
    let now = SCENARIO_NOW;
    let t0 = now - 3 * MIN_MS;
    let mut events = vec![
        session_event(1, t0, T::RunStart, "run-1", ""),
        session_event(2, t0 + 1_000, T::UserMessage, "run-1", &ev.run1_user),
        session_event(3, t0 + 2_000, T::AssistantThinking, "run-1", &ev.run1_thinking),
        tool_call(4, t0 + 4_000, "run-1", ToolAction::ReadFile, "read", "session.ts"),
        {
            let mut ev = SessionEvent::new(
                5,
                1,
                t0 + 5_000,
                vibevalley_protocol::SessionEventKind::ToolResult {
                    call: Some(4),
                    text: String::new(),
                    output: Some("export function isExpired() {}".into()),
                    ok: Some(true),
                    attachments: None,
                },
            );
            ev.run = Some("run-1".into());
            ev
        },
        session_event(6, t0 + 12_000, T::AssistantMessage, "run-1", &ev.run1_assistant),
    ];
    if density == Density::Dense {
        for i in 7..=58 {
            let time = t0 + i * 2_000;
            events.push(if i % 2 == 0 {
                session_event(i, time, T::AssistantMessage, "run-1", &ev.dense_step_tpl.replace("{i}", &i.to_string()))
            } else {
                tool_call(i, time, "run-1", ToolAction::RunCommand, "bash", &format!("step-{i}"))
            });
        }
    }
    let next = events.len() as i64 + 1;
    if density == Density::Minimal {
        events.push(session_event(next, now - 30_000, T::RunEnd, "run-1", ""));
    } else {
        events.extend([
            session_event(next, now - 45_000, T::RunStart, "run-2", ""),
            session_event(next + 1, now - 44_000, T::UserMessage, "run-2", &ev.run2_user),
            tool_call(next + 2, now - 30_000, "run-2", ToolAction::RunCommand, "bash", "vp test run"),
        ]);
    }
    events
}

/// The `session.event.list` page the server answers for [`session_events`]: the whole log and its trajectory
/// projection, as `SessionJournal::events_page_async` builds it.
pub fn session_event_page(density: Density) -> SessionEventPage {
    let events = session_events(density);
    let end_ms = events.last().map_or(0, |e| e.time);
    let trajectory = crate::trajectory::project_trajectory(&events, end_ms);
    SessionEventPage {
        oldest_seq: events.first().map(|e| e.seq),
        newest_seq: events.last().map(|e| e.seq),
        has_more: false,
        events,
        trajectory,
    }
}

/// The fixture files a scenario writes under `apps/mac/ui/fixtures/`: each path and its pretty JSON, fields in
/// contract order. The slice bundle goes to `scenarios/<slug>/state.json` and its run's `session.event.list` page to
/// `trajectory/<slug>.json`.
pub fn fixture_files(density: Density) -> [(String, String); 2] {
    let slug = density.slug();
    [
        (
            format!("scenarios/{slug}/state.json"),
            serde_json::to_string_pretty(&preset(density)).expect("serialize scenario state"),
        ),
        (
            format!("trajectory/{slug}.json"),
            serde_json::to_string_pretty(&session_event_page(density)).expect("serialize scenario event page"),
        ),
    ]
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::HashSet;

    #[test]
    fn all_densities_roundtrip_and_cover_contract_space() {
        let mut statuses = HashSet::new();
        let mut priorities = HashSet::new();
        let mut phases = HashSet::new();
        let mut calls = HashSet::new();
        let mut saw_inbox = false;
        let mut saw_plots = false;
        let mut saw_crons = false;
        let mut saw_connectors = false;
        let mut saw_media = false;
        let mut saw_chat = false;
        let mut saw_blocked = false;
        let mut saw_family = false;
        let mut saw_subagents = false;
        let mut saw_tools = false;

        for d in Density::ALL {
            let bundle = preset(d);
            let json = serde_json::to_string(&bundle).unwrap();
            let decoded: SliceBundle = serde_json::from_str(&json).unwrap();
            assert_eq!(decoded, bundle, "roundtrip mismatch for {:?}", d);
            assert!(bundle.seq > 0, "density {:?} did not apply facts cleanly", d);

            calls.insert(bundle.inbox.call.as_str());
            for item in &bundle.board.issues {
                statuses.insert(item.status.as_str());
                priorities.insert(item.priority.as_str());
                if !item.blocked_by.is_empty() {
                    saw_blocked = true;
                }
                if item.parent.is_some() {
                    saw_family = true;
                }
            }
            for s in &bundle.sessions.sessions {
                let tag = match s.phase {
                    PhaseView::Working(_) => "working",
                    PhaseView::Resting(_) => "resting",
                    PhaseView::Done(_) => "done",
                    PhaseView::Failed(_) => "failed",
                    PhaseView::Closed(_) => "closed",
                };
                phases.insert(tag);
                if s.subagents.is_some() {
                    saw_subagents = true;
                }
                if s.tool_connections.as_ref().is_some_and(|v| !v.is_empty()) {
                    saw_tools = true;
                }
            }
            saw_inbox |= !bundle.inbox.items.is_empty();
            saw_plots |= !bundle.farm.view.plots.is_empty();
            saw_crons |= !bundle.ops.crons.is_empty();
            saw_connectors |= !bundle.collab.connectors.is_empty();
            saw_media |= bundle.ops.media.as_ref().is_some_and(|m| !m.is_empty());
            saw_chat |= bundle.collab.chat.as_ref().is_some_and(|c| !c.channels.is_empty());
        }

        for status in IssueStatus::ALL {
            assert!(statuses.contains(status.as_str()), "missing status {}", status.as_str());
        }
        for pr in Priority::ALL {
            assert!(priorities.contains(pr.as_str()), "missing priority {}", pr.as_str());
        }
        for ph in ["working", "resting", "done", "failed"] {
            assert!(phases.contains(ph), "missing phase {ph}");
        }
        for cs in ["idle", "live", "error"] {
            assert!(calls.contains(cs), "missing call state {cs}");
        }
        assert!(saw_inbox, "expected non-empty inbox");
        assert!(saw_plots, "expected non-empty farm plots");
        assert!(saw_crons, "expected non-empty crons");
        assert!(saw_connectors, "expected non-empty connectors");
        assert!(saw_media, "expected non-empty media jobs");
        assert!(saw_chat, "expected non-empty chat");
        assert!(saw_blocked, "expected blocked_by dependency");
        assert!(saw_family, "expected parent/child family");
        assert!(saw_subagents, "expected subagents on session");
        assert!(saw_tools, "expected tool_connections on session");

        // Dense guarantees >= 60 issues including >15 closed for OlderLink coverage.
        let dense = preset(Density::Dense);
        assert!(dense.board.issues.len() >= 60);
        assert!(dense.board.issues.iter().filter(|i| i.status.is_closed()).count() > 15);
    }

    #[test]
    fn scenarios_enforce_exhaustive_protocol_enum_and_edge_coverage() {
        let mut stuck_reasons = HashSet::new();
        let mut deliverables = HashSet::new();
        let mut pr_states = HashSet::new();
        let mut landings = HashSet::new();
        let mut media_phases = HashSet::new();
        let mut connector_states = HashSet::new();
        let mut call_states = HashSet::new();
        let mut inbox_kinds = HashSet::new();
        let mut lanes = HashSet::new();
        let mut card_kinds = HashSet::new();
        let mut prompt_kinds = HashSet::new();

        let mut saw_needs_reconciliation = false;
        let mut saw_999_unread = false;
        let mut saw_deep_family = false;
        let mut saw_huge_spent = false;
        let mut saw_long_sha = false;
        let mut saw_failed_pr_check = false;

        for density in Density::ALL {
            let bundle = preset(density);
            call_states.insert(bundle.inbox.call);

            for conn in &bundle.collab.connectors {
                connector_states.insert(conn.state);
            }
            for item in &bundle.inbox.items {
                inbox_kinds.insert(item.kind);
            }
            if let Some(jobs) = &bundle.ops.media {
                for job in jobs {
                    match job {
                        MediaJob::MediaImageJob(j) => {
                            media_phases.insert(j.phase);
                        }
                        MediaJob::MediaSpeechJob(j) => {
                            media_phases.insert(j.phase);
                        }
                        MediaJob::MediaAudioJob(j) => {
                            let phase = match j {
                                MediaAudioJob::Speakers { phase, .. }
                                | MediaAudioJob::VoiceDesign { phase, .. }
                                | MediaAudioJob::Clone { phase, .. }
                                | MediaAudioJob::Transcription { phase, .. } => *phase,
                            };
                            media_phases.insert(phase);
                        }
                        MediaJob::MediaUnderstandingJob(_) => {}
                    }
                }
            }
            for s in &bundle.sessions.sessions {
                if s.last_run.as_ref().is_some_and(|r| r.needs_reconciliation) {
                    saw_needs_reconciliation = true;
                }
                if s.spent.as_ref().and_then(|sp| sp.cny).is_some_and(|cny| cny.get() >= 1234.56) {
                    saw_huge_spent = true;
                }
            }
            for item in &bundle.board.issues {
                deliverables.insert(item.deliver);
                if let Some(reason) = item.stage.stuck {
                    stuck_reasons.insert(reason);
                }
                if let Some(pr) = &item.pull_request {
                    pr_states.insert(pr.state);
                    if item
                        .delivery_evidence
                        .as_ref()
                        .and_then(|e| e.check.as_ref())
                        .is_some_and(|c| c.status == ProjectCheckStatus::Failed)
                    {
                        saw_failed_pr_check = true;
                    }
                }
                if let Some(landing) = item.delivered {
                    landings.insert(landing);
                }
                if item.description.contains(LONG_SHA) && item.title.contains(LONG_PR_URL) {
                    saw_long_sha = true;
                }
            }

            let board = &bundle.board.board_summary;
            assert_eq!(board.max_running, MAX_RUNNING as i64);
            assert_eq!(
                board.lane_counts.backlog
                    + board.lane_counts.todo
                    + board.lane_counts.in_progress
                    + board.lane_counts.in_review
                    + board.lane_counts.done
                    + board.lane_counts.canceled,
                bundle.board.issues.len() as i64,
                "lane_counts must equal issue count for {:?}",
                density
            );
            assert_eq!(board.by_issue.len(), bundle.board.issues.len());
            for summary in board.by_issue.values() {
                lanes.insert(summary.lane);
                card_kinds.insert(summary.card_kind);
                if summary.family_total >= 6 {
                    saw_deep_family = true;
                }
            }
            prompt_kinds.extend(bundle.board.issues.iter().filter_map(|i| i.stage.prompt));

            let channel_summary = &bundle.collab.channel_summary;
            if channel_summary.unread_total >= 999 {
                saw_999_unread = true;
            }
        }

        for r in StuckReason::ALL {
            assert!(stuck_reasons.contains(&r), "missing StuckReason::{}", r.as_str());
        }
        for d in Deliverable::ALL {
            assert!(deliverables.contains(&d), "missing Deliverable::{}", d.as_str());
        }
        for p in PullRequestState::ALL {
            assert!(pr_states.contains(&p), "missing PullRequestState::{}", p.as_str());
        }
        for l in Landing::ALL {
            assert!(landings.contains(&l), "missing Landing::{}", l.as_str());
        }
        for m in MediaPhase::ALL {
            assert!(media_phases.contains(&m), "missing MediaPhase::{}", m.as_str());
        }
        for c in ConnectorState::ALL {
            assert!(connector_states.contains(&c), "missing ConnectorState::{}", c.as_str());
        }
        for cs in CallState::ALL {
            assert!(call_states.contains(&cs), "missing CallState::{}", cs.as_str());
        }
        for ik in InboxKind::ALL {
            assert!(inbox_kinds.contains(&ik), "missing InboxKind::{}", ik.as_str());
        }
        for lane in IssueLane::ALL {
            assert!(lanes.contains(&lane), "missing IssueLane::{}", lane.as_str());
        }
        for kind in IssueCardKind::ALL {
            assert!(card_kinds.contains(&kind), "missing IssueCardKind::{}", kind.as_str());
        }
        for prompt in IssuePromptKind::ALL {
            assert!(prompt_kinds.contains(&prompt), "missing IssuePromptKind::{}", prompt.as_str());
        }

        assert!(saw_needs_reconciliation, "expected Interrupted session with needs_reconciliation");
        assert!(saw_999_unread, "expected 999+ unread count");
        assert!(saw_deep_family, "expected 1-parent-6-child family");
        assert!(saw_huge_spent, "expected >= 1234.56 spent");
        assert!(saw_long_sha, "expected long unbroken SHA and URL");
        assert!(saw_failed_pr_check, "expected open PR with failed check receipt");

        // Verify Edge-specific summaries deterministically.
        let edge = preset(Density::Edge);
        let media = &edge.ops.media_summary;
        assert_eq!(media.active_count, 3);
        assert_eq!(media.active_ids, vec!["job-edge-queued", "job-edge-generating", "job-edge-downloading"]);
        let chat = &edge.collab.channel_summary;
        assert_eq!(chat.unread_total, 1287);
        assert_eq!(chat.unread_under.get("general"), Some(&1285));
        assert_eq!(chat.unread_under.get("t-edge-burst"), Some(&37));
        assert_eq!(chat.unread_under.get("dm-orch"), Some(&2));
        let board = &edge.board.board_summary;
        // Running worker slots in Edge: w-edge-quiet (Working) + w-edge-fam4 (Working) = 2; orch-1 (Orchestrator) is excluded.
        assert_eq!(board.running_slots, 2);
        let fam = board.by_issue.get("i-edge-family").expect("edge family summary");
        assert_eq!(fam.card_kind, IssueCardKind::Family);
        assert_eq!((fam.family_done, fam.family_total), (3, 6));
        assert_eq!(board.by_issue.get("i-edge-orch").map(|s| s.card_kind), Some(IssueCardKind::Orchestrator));
    }

    #[test]
    fn builder_transitions_step_todo_working_asking_review_done_monotonically() {
        let mut b = ScenarioBuilder::new(SCENARIO_NOW);
        let mut item = issue("i-step", 50, "端到端状态流转工单", Priority::Medium, b.now());
        item.repo = Some("vibevalley".into());
        item.queued_at = Some(b.now());
        b.apply(vec![Fact::IssueChanged(FactIssueChanged {
            at: b.now(),
            issue: item.clone(),
        })]);
        assert_eq!(b.bundle().board.issues[0].status, IssueStatus::Todo);
        let seq1 = b.bundle().seq;

        b.advance_ms(MIN_MS);
        let mut sess = worker("w-step", "老周", "laozhou", "claude", b.now());
        bind_worker_issue(&mut sess, "i-step", Some("vibevalley"), None, None, false);
        sess.phase = Phase::working(b.now(), SessionAction::EditFile, "lib.rs");
        assign(&mut item, "laozhou", "w-step", b.now());
        b.apply(vec![
            Fact::SessionChanged(FactSessionChanged {
                at: b.now(),
                session: sess.clone(),
            }),
            Fact::IssueChanged(FactIssueChanged {
                at: b.now(),
                issue: item.clone(),
            }),
        ]);
        let f2 = b.bundle();
        assert!(f2.seq > seq1);
        assert_eq!(f2.board.issues[0].status, IssueStatus::InProgress);
        assert_eq!(f2.board.issues[0].stage.state, IssueStageKind::Working);

        b.advance_ms(2 * MIN_MS);
        item.questions = vec![Question {
            question: "确认继续合并吗？".into(),
            options: vec!["确认".into()],
        }];
        b.apply(vec![
            Fact::SessionReported(FactSessionReported {
                at: b.now(),
                id: "w-step".into(),
                run: Some("r1".into()),
                outcome: Outcome::Completed,
                phase: None,
                summary: "等待确认".into(),
                runs: 1,
                spent: None,
                questions: item.questions.clone(),
                answer: None,
            }),
            Fact::IssueChanged(FactIssueChanged {
                at: b.now(),
                issue: item.clone(),
            }),
        ]);
        let f3 = b.bundle();
        assert!(f3.seq > f2.seq);
        assert_eq!(f3.board.issues[0].stage.state, IssueStageKind::Asking);
        assert!(!f3.inbox.items.is_empty());

        b.advance_ms(MIN_MS);
        item.questions.clear();
        b.apply(vec![Fact::IssueChanged(FactIssueChanged {
            at: b.now(),
            issue: item.clone(),
        })]);
        let f4 = b.bundle();
        assert!(f4.seq > f3.seq);
        assert_eq!(f4.board.issues[0].status, IssueStatus::InReview);
        assert_eq!(f4.board.issues[0].stage.state, IssueStageKind::Reviewing);

        b.advance_ms(MIN_MS);
        item.delivered = Some(Landing::Merged);
        item.closed_at = Some(b.now());
        b.apply(vec![Fact::IssueChanged(FactIssueChanged { at: b.now(), issue: item })]);
        let f5 = b.bundle();
        assert!(f5.seq > f4.seq);
        assert_eq!(f5.board.issues[0].status, IssueStatus::Done);
    }

    #[test]
    fn scenario_event_pages_project_their_whole_log() {
        assert!(session_event_page(Density::Empty).events.is_empty());
        let minimal = session_event_page(Density::Minimal);
        assert_eq!(minimal.trajectory.runs.len(), 1);
        let typical = session_event_page(Density::Typical);
        assert_eq!(typical.trajectory.runs.len(), 2);
        assert_eq!(typical.newest_seq, typical.events.last().map(|e| e.seq));
        let dense = session_event_page(Density::Dense);
        assert!(dense.events.len() > 50);
        assert!(
            dense.trajectory.shown.len() < dense.events.len(),
            "run bounds and tool results fold into the steps they belong to"
        );
    }

    #[test]
    fn committed_scenario_fixtures_match_presets() {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../../apps/mac/ui/fixtures");
        for (name, expected) in Density::ALL.into_iter().flat_map(fixture_files) {
            let target = root.join(name);
            let raw =
                std::fs::read_to_string(&target).unwrap_or_else(|e| panic!("missing scenario fixture {} ({e}); run `just gen-scenarios`", target.display()));
            let actual: serde_json::Value =
                serde_json::from_str(&raw).unwrap_or_else(|e| panic!("invalid scenario fixture {} ({e}); run `just gen-scenarios`", target.display()));
            let expected: serde_json::Value = serde_json::from_str(&expected).expect("reparse scenario fixture");
            assert_eq!(
                actual,
                expected,
                "scenario fixture {} is out of date; run `just gen-scenarios`",
                target.display()
            );
        }
    }
}
