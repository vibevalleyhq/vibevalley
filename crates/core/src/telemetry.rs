//! Pure session telemetry folding and settlement rules shared by core state
//! rendering, slice projections, and trajectory summaries.

use vibevalley_protocol::{EventTokens, Outcome, Phase, Session, SessionEvent, SessionEventType, SessionTelemetry};

/// Folds token usage and context window metrics from a single [`EventTokens`] record into [`SessionTelemetry`].
pub fn merge_session_telemetry_usage(dst: &mut SessionTelemetry, tok: &EventTokens) {
    let input = tok.input.max(0);
    let cache_read = tok.cache_read.max(0);
    let output = tok.output.max(0);
    dst.input_tokens += input;
    dst.cache_read_tokens += cache_read;
    dst.output_tokens += output;
    if let Some(cw) = tok.cache_write.filter(|&v| v > 0) {
        dst.cache_write_tokens = Some(dst.cache_write_tokens.unwrap_or(0) + cw);
    }
    if let Some(r) = tok.reasoning.filter(|&v| v > 0) {
        dst.reasoning_tokens = Some(dst.reasoning_tokens.unwrap_or(0) + r);
    }
    if let Some(used) = tok.context_used.filter(|&v| v > 0) {
        dst.context_used = Some(used);
    } else {
        let fallback = input.max(cache_read);
        if fallback > 0 {
            dst.context_used = Some(fallback);
        }
    }
    if let Some(win) = tok.context_window.filter(|&v| v > 0) {
        dst.context_window = Some(win);
    }
}

/// Applies one trajectory [`SessionEvent`] onto a [`SessionTelemetry`] accumulator.
pub fn apply_session_telemetry(dst: &mut SessionTelemetry, event: &SessionEvent) -> bool {
    let mut touched = false;
    match event.event_type() {
        SessionEventType::LlmRetry => {
            dst.llm_retries += 1;
            touched = true;
        }
        SessionEventType::RunError => {
            dst.run_errors += 1;
            touched = true;
        }
        _ => {}
    }
    if let Some(tok) = event.tokens() {
        merge_session_telemetry_usage(dst, tok);
        touched = true;
    }
    touched
}

/// Aggregates token usage, context saturation, retries, and errors across ordered session events.
pub fn fold_session_telemetry(events: &[SessionEvent]) -> Option<SessionTelemetry> {
    let mut dst = SessionTelemetry::default();
    let mut any = false;
    for event in events {
        if apply_session_telemetry(&mut dst, event) {
            any = true;
        }
    }
    any.then_some(dst)
}

/// The one telemetry a session is shown with: its folded log, raised to what its phase already says.
/// A working retry counts as at least `max(1, attempt)` retries, and a failed phase or failed last run
/// as at least one error, before the log has recorded them.
pub fn settled_session_telemetry(session: &Session) -> Option<SessionTelemetry> {
    let retry_floor = match &session.phase {
        Phase::Working(p) => p.retry.as_ref().map_or(0, |r| r.attempt.max(1)),
        _ => 0,
    };
    let failed = matches!(session.phase, Phase::Failed(_)) || session.last_run.as_ref().is_some_and(|r| r.outcome == Outcome::Failed);
    let error_floor = i64::from(failed);
    if retry_floor == 0 && error_floor == 0 {
        return session.telemetry.clone();
    }
    let mut tel = session.telemetry.clone().unwrap_or_default();
    tel.llm_retries = tel.llm_retries.max(retry_floor);
    tel.run_errors = tel.run_errors.max(error_floor);
    Some(tel)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn settled_session_telemetry_counts_what_the_phase_already_says() {
        let session = |phase: serde_json::Value, telemetry: Option<SessionTelemetry>| -> Session {
            let mut s: Session = serde_json::from_value(serde_json::json!({
                "bindings": [], "brief": "", "controller": "issueBoard", "hiredAt": 1, "id": "w1", "name": "w1",
                "phase": phase, "policy": {"kind": "directCwd", "permissionMode": "bypass", "repo": "demo"},
                "runs": 1, "runtime": "claude"
            }))
            .expect("session");
            s.telemetry = telemetry;
            s
        };
        let resting = serde_json::json!({"_tag": "resting"});
        assert_eq!(settled_session_telemetry(&session(resting.clone(), None)), None);

        let logged = SessionTelemetry {
            input_tokens: 10,
            llm_retries: 3,
            run_errors: 2,
            ..SessionTelemetry::default()
        };
        assert_eq!(settled_session_telemetry(&session(resting, Some(logged.clone()))), Some(logged.clone()));

        let failed = settled_session_telemetry(&session(serde_json::json!({"_tag": "failed"}), None)).expect("a failure counts");
        assert_eq!((failed.run_errors, failed.llm_retries), (1, 0));

        let retrying = serde_json::json!({
            "_tag": "working", "since": 1, "retry": {"attempt": 0},
            "doing": {"action": "run_command", "label": "vp test"}
        });
        let live = settled_session_telemetry(&session(retrying.clone(), Some(logged))).expect("telemetry");
        assert_eq!(
            (live.llm_retries, live.run_errors, live.input_tokens),
            (3, 2, 10),
            "never lowers what the log counted"
        );
        assert_eq!(settled_session_telemetry(&session(retrying, None)).map(|t| t.llm_retries), Some(1));
    }

    #[test]
    fn fold_session_telemetry_aggregates_usage_context_retries_and_errors() {
        let base_event = |seq: i64, r#type: SessionEventType| {
            let mut ev = SessionEvent::new(
                seq,
                1,
                seq * 1000,
                vibevalley_protocol::SessionEventKind::from_type_and_text(r#type, String::new()),
            );
            ev.run = Some("r1".into());
            ev
        };

        assert_eq!(fold_session_telemetry(&[base_event(1, SessionEventType::UserMessage)]), None);

        let mut u1 = SessionEvent::new(
            2,
            1,
            2000,
            vibevalley_protocol::SessionEventKind::LlmUsage {
                text: String::new(),
                tokens: Some(EventTokens {
                    input: 10_000,
                    cache_read: 4_000,
                    output: 1_200,
                    cache_write: Some(500),
                    reasoning: Some(300),
                    context_used: Some(14_000),
                    context_window: Some(200_000),
                    cost_micros: None,
                }),
            },
        );
        u1.run = Some("r1".into());
        let retry = base_event(3, SessionEventType::LlmRetry);
        let err = base_event(4, SessionEventType::RunError);
        let mut u2 = SessionEvent::new(
            5,
            1,
            5000,
            vibevalley_protocol::SessionEventKind::LlmUsage {
                text: String::new(),
                tokens: Some(EventTokens {
                    input: 20_000,
                    cache_read: 12_000,
                    output: 800,
                    cache_write: None,
                    reasoning: Some(200),
                    context_used: Some(32_000),
                    context_window: Some(200_000),
                    cost_micros: None,
                }),
            },
        );
        u2.run = Some("r1".into());

        let got = fold_session_telemetry(&[u1, retry, err, u2]).expect("telemetry");
        assert_eq!(got.input_tokens, 30_000);
        assert_eq!(got.cache_read_tokens, 16_000);
        assert_eq!(got.output_tokens, 2_000);
        assert_eq!(got.cache_write_tokens, Some(500));
        assert_eq!(got.reasoning_tokens, Some(500));
        assert_eq!(got.context_used, Some(32_000));
        assert_eq!(got.context_window, Some(200_000));
        assert_eq!(got.llm_retries, 1);
        assert_eq!(got.run_errors, 1);
    }
}
