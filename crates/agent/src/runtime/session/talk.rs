//! A helper profile talking with the user in its direct channel: a session
//! with no issue, in a folder of its own that it keeps from round to round.
//! Each round's answer is reported whole, and the watch posts it in the
//! channel.

use std::path::PathBuf;

use v_oar::{SessionOptions, StopReason};
use vibevalley_protocol::{ContextRef, ExecutionPolicy, Issue, Outcome, Phase, Session, SessionAction, SessionController};

use super::driver::Persona;
use super::engine::{SessionEngine, text};
use crate::runtime::{Result, RuntimeError, Step, io};

impl SessionEngine {
    /// The session talking for `agent` in `channel`, still on the board.
    pub async fn talker(&self, agent: &str, channel: &str) -> Option<Session> {
        let sessions = self.sessions().await.ok()?;
        sessions
            .into_iter()
            .filter(|h| h.is_direct_talker() && h.profile_id() == Some(agent) && h.channel_id() == Some(channel))
            .max_by_key(|h| h.hired_at)
    }

    /// The user's words to `agent` in `channel`: its talking session's next
    /// round, hiring one the first time.
    pub async fn talk(&self, agent: &str, channel: &str, words: &str) -> Result<String> {
        let _talking = self.0.talking.lock((agent.to_owned(), channel.to_owned())).await;
        if let Some(session) = self.talker(agent, channel).await {
            if let Some(live) = self.live_agent(&session.id) {
                let words = self.with_recall(&session, words.to_string()).await;
                self.record(
                    &session.id,
                    Step::Asked {
                        text: words.clone(),
                        attachments: vec![],
                        send_key: None,
                    },
                )
                .await;
                if session.phase.is_working() {
                    let blocks = text(&words);
                    if live.steer(blocks.clone()).await.is_err() {
                        live.queue(blocks).await?;
                    }
                    return Ok(session.id);
                }
                let phase = Phase::working(self.0.host.now(), SessionAction::Thinking, "");
                self.persist_phase_change(&session.id, phase, None, None).await?;
                live.prompt(text(&words)).await?;
                return Ok(session.id);
            }
            return self.open_talk(agent, channel, words, Some(session)).await;
        }
        self.open_talk(agent, channel, words, None).await
    }

    async fn open_talk(&self, agent: &str, channel: &str, words: &str, again: Option<Session>) -> Result<String> {
        let now = self.0.host.now();
        let drive = self.0.drivers.drive(Some(agent), &Issue::new("", 0, words, now)).await?;
        let resuming = again.is_some();
        let mut session = match again {
            Some(s) => s,
            None => {
                let number = {
                    let _write = self.0.write_lock.lock().await;
                    self.0.host.next_seq("session", 0).await.map_err(RuntimeError::Store)?
                };
                let id = format!("w{number}");
                let mut s = Session::new(
                    &id,
                    SessionController::Channel,
                    drive.name.clone(),
                    drive.runtime_id.clone(),
                    ExecutionPolicy::SandboxDir,
                    now,
                );
                s.profile = Some(drive.agent.clone());
                s.machine = (!drive.is_local).then(|| drive.machine_id.clone());
                s.cwd = drive
                    .is_local
                    .then(|| self.0.config.data_dir.join("talk").join(&id).to_string_lossy().into_owned());
                s.attach_binding(ContextRef::Channel { id: channel.to_string() });
                s
            }
        };
        session.brief = vibevalley_core::text::clip(words, 120);
        let cwd = PathBuf::from(session.cwd.clone().unwrap_or_default());
        if drive.is_local {
            tokio::fs::create_dir_all(&cwd).await.map_err(io)?;
        }
        let resume = if resuming && drive.runtime.capabilities().resume {
            self.extra(&session.id).agent_session
        } else {
            None
        };
        let rules = self.0.drivers.talk_rules(&cwd.to_string_lossy(), channel, &session.id);
        let (rules, prompt) = match &drive.persona {
            Some(Persona::System(persona)) => (format!("{persona}\n\n{rules}"), words.to_string()),
            Some(Persona::Prompt(persona)) if resume.is_none() => (rules, format!("{persona}\n\n---\n\n{words}")),
            _ => (rules, words.to_string()),
        };
        let system_prompt = match &drive.persona {
            Some(Persona::Replace(persona)) => Some(persona.clone()),
            _ => None,
        };
        let mut mcp_servers: Vec<_> = self.door_for(&session.id).into_iter().collect();
        mcp_servers.extend(drive.mcp_servers.iter().cloned());
        let (append_system_prompt, prompt) = drive.work_instructions(rules, prompt);
        let env = drive.env.clone();
        let remote_dispatch = (!drive.is_local).then(|| v_oar::RemoteDispatchMeta {
            session_id: Some(session.id.clone()),
            repo_ref: None,
            branch: None,
            base_ref: None,
            mcp_session_token: Some(self.mcp_token_for(&session.id)),
        });
        let trace_id = Some(v_telemetry::current_trace_id().unwrap_or_else(vibevalley_protocol::new_trace_id));
        let opts = SessionOptions {
            cwd,
            model: drive.model.clone(),
            resume,
            permission_mode: self.0.config.permission,
            append_system_prompt,
            env,
            record_to: Some(self.record_path(&session.id)),
            effort: drive.effort.clone(),
            mcp_servers,
            disallowed_tools: drive.disallowed_tools.clone(),
            system_prompt,
            remote_dispatch,
            trace_id,
            ..Default::default()
        };
        let agent = self.open_runtime_for_session(drive.runtime.as_ref(), &session, opts).await?;
        session.phase = Phase::working(self.0.host.now(), SessionAction::Thinking, "");
        self.go_live(agent.clone(), session.clone(), None).await?;
        let prompt = self.with_recall(&session, prompt).await;
        self.record(
            &session.id,
            Step::Asked {
                text: prompt.clone(),
                attachments: vec![],
                send_key: None,
            },
        )
        .await;
        agent.prompt(text(&prompt)).await.map_err(RuntimeError::from)?;
        Ok(session.id)
    }

    /// A talking round's end: what it said, whole, as its report.
    pub(super) async fn finish_talk(&self, session: &Session, reason: StopReason, said: &str, spent: Option<vibevalley_protocol::Spent>) {
        let outcome = super::stop_reason_to_outcome(reason);
        let said = said.trim();
        let summary = if !said.is_empty() {
            said.to_string()
        } else if outcome == Outcome::Completed {
            "Done.".into()
        } else {
            "Did not finish.".into()
        };
        if let Err(err) = self.settle_report(session, super::engine::ReportSettlement::new(outcome, summary, spent)).await {
            tracing::warn!(session_id = %session.id, error = %err, "failed to settle talk turn report");
        }
    }
}
