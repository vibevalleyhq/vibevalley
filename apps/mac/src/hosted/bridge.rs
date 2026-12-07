//! The Rust <-> TSX protocol, free of GPUI so it can be tested.
//!
//! Rust pushes one state frame per topic as the event `frame:<topic>` with
//! `{ "rev": n, "data": ... }` (`ui/bridge.ts` keeps the latest per topic).
//! Views send intent back with `host.post("action", { "type": ..., ... })`,
//! parsed here into [`Action`].

use std::collections::HashMap;
use std::collections::hash_map::DefaultHasher;
use std::hash::{Hash, Hasher};

use serde::Deserialize;
use serde_json::{Value, json};
pub use vibevalley_protocol::{HostAction as Action, HostPanel as Panel};

/// Pre-serialized host frame + structural digest shared across views in a fan-out.
/// Serializing and hashing once avoids repeating `serde_json::to_value` + tree hash
/// per target `HostedView`, and skips cloning `data` completely for unchanged views.
#[derive(Debug, Clone)]
pub struct EncodedFrame {
    topic: &'static str,
    digest: u64,
    data: Value,
}

impl EncodedFrame {
    pub fn encode<F: vibevalley_protocol::HostFrame>(data: &F::Data) -> Self {
        let value = serde_json::to_value(data).expect("a host frame serializes");
        let digest = hash_value(&value);
        Self {
            topic: F::NAME,
            digest,
            data: value,
        }
    }
}

/// Frames already sent, per topic: a frame with the same structural digest as
/// the last one is not sent again, without retaining a full clone of every JSON
/// payload in memory.
#[derive(Debug, Default)]
pub struct Outbox {
    last: HashMap<String, (u64, u64)>,
}

impl Outbox {
    /// The envelope to send for `data` on `topic`, or `None` when the view
    /// already has an identical frame (avoiding re-serialization and bridge sends).
    pub fn envelope(&mut self, topic: &str, data: Value) -> Option<(String, Value)> {
        let digest = hash_value(&data);
        if let Some((rev, last_digest)) = self.last.get_mut(topic) {
            if *last_digest == digest {
                return None;
            }
            *rev += 1;
            *last_digest = digest;
            return Some((format!("frame:{topic}"), json!({ "rev": *rev, "data": data })));
        }
        self.last.insert(topic.to_string(), (1, digest));
        Some((format!("frame:{topic}"), json!({ "rev": 1, "data": data })))
    }

    /// Like [`Self::envelope`], but reuses a pre-serialized and pre-hashed [`EncodedFrame`].
    /// Avoids cloning `frame.data` completely when the target view already holds the same digest.
    pub fn envelope_encoded(&mut self, frame: &EncodedFrame) -> Option<(String, Value)> {
        if let Some((rev, last_digest)) = self.last.get_mut(frame.topic) {
            if *last_digest == frame.digest {
                return None;
            }
            *rev += 1;
            *last_digest = frame.digest;
            return Some((format!("frame:{}", frame.topic), json!({ "rev": *rev, "data": frame.data.clone() })));
        }
        self.last.insert(frame.topic.to_string(), (1, frame.digest));
        Some((format!("frame:{}", frame.topic), json!({ "rev": 1, "data": frame.data.clone() })))
    }

    /// Forget what was sent (the view reloaded and starts empty).
    pub fn reset(&mut self) {
        self.last.clear();
    }

    pub fn rev(&self, topic: &str) -> u64 {
        self.last.get(topic).map_or(0, |e| e.0)
    }
}

fn hash_value(value: &Value) -> u64 {
    let mut hasher = DefaultHasher::new();
    write_value_hash(value, &mut hasher);
    hasher.finish()
}

fn write_value_hash<H: Hasher>(value: &Value, state: &mut H) {
    match value {
        Value::Null => 0u8.hash(state),
        Value::Bool(b) => {
            1u8.hash(state);
            b.hash(state);
        }
        Value::Number(n) => {
            if let Some(u) = n.as_u64() {
                2u8.hash(state);
                u.hash(state);
            } else if let Some(i) = n.as_i64() {
                3u8.hash(state);
                i.hash(state);
            } else if let Some(f) = n.as_f64() {
                4u8.hash(state);
                let bits = if f == 0.0 { 0.0f64.to_bits() } else { f.to_bits() };
                bits.hash(state);
            } else {
                5u8.hash(state);
                n.to_string().hash(state);
            }
        }
        Value::String(s) => {
            6u8.hash(state);
            s.hash(state);
        }
        Value::Array(items) => {
            7u8.hash(state);
            items.len().hash(state);
            for item in items {
                write_value_hash(item, state);
            }
        }
        Value::Object(map) => {
            8u8.hash(state);
            map.len().hash(state);
            for (k, v) in map {
                k.hash(state);
                write_value_hash(v, state);
            }
        }
    }
}

#[derive(Debug)]
pub struct ActionParseError {
    value: Value,
    source: serde_json::Error,
}

impl std::fmt::Display for ActionParseError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "bad action {}: {}", self.value, self.source)
    }
}

impl std::error::Error for ActionParseError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        Some(&self.source)
    }
}

pub fn parse_action(value: &Value) -> Result<Action, ActionParseError> {
    Action::deserialize(value).map_err(|source| ActionParseError { value: value.clone(), source })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn same_frame_is_sent_once() {
        let mut out = Outbox::default();
        let (name, env) = out.envelope("rail", json!({"a": 1})).unwrap();
        assert_eq!(name, "frame:rail");
        assert_eq!(env["rev"], 1);
        assert_eq!(env["data"]["a"], 1);
        assert!(out.envelope("rail", json!({"a": 1})).is_none());
        let (_, env) = out.envelope("rail", json!({"a": 2})).unwrap();
        assert_eq!(env["rev"], 2);
        assert_eq!(out.rev("rail"), 2);
    }

    #[test]
    fn topics_are_independent_and_reset_resends() {
        let mut out = Outbox::default();
        assert!(out.envelope("a", json!(1)).is_some());
        assert!(out.envelope("b", json!(1)).is_some());
        assert!(out.envelope("a", json!(1)).is_none());
        out.reset();
        assert_eq!(out.envelope("a", json!(1)).unwrap().1["rev"], 1);
    }

    #[test]
    fn empty_frame_is_still_sent_first() {
        let mut out = Outbox::default();
        assert!(out.envelope("t", Value::Null).is_some());
        assert!(out.envelope("t", Value::Null).is_none());
    }

    #[test]
    fn structural_hash_distinguishes_types_and_boundaries() {
        let mut out = Outbox::default();
        for payload in [
            Value::Null,
            json!(false),
            json!(0),
            json!(-1),
            json!(0.5),
            json!(""),
            json!([]),
            json!({}),
            json!(["ab", "c"]),
            json!(["a", "bc"]),
        ] {
            assert!(out.envelope("t", payload).is_some());
        }
    }

    #[test]
    fn actions_parse_and_round_trip() {
        let cases = vec![
            (json!({"type": "activate_project", "id": 3}), Action::ActivateProject { id: 3 }),
            (
                json!({"type": "activate_path", "path": "/tmp/repo"}),
                Action::ActivatePath { path: "/tmp/repo".into() },
            ),
            (
                json!({"type": "stage", "paths": ["a.rs", "b/c.rs"]}),
                Action::Stage {
                    paths: vec!["a.rs".into(), "b/c.rs".into()],
                },
            ),
            (
                json!({"type": "search", "query": "fn"}),
                Action::Search {
                    query: "fn".into(),
                    regex: false,
                    case_sensitive: false,
                },
            ),
            (
                json!({"type": "applied", "topic": "slice:board", "rev": 4}),
                Action::Applied {
                    topic: "slice:board".into(),
                    rev: 4,
                },
            ),
            (json!({"type": "show_panel", "panel": "git"}), Action::ShowPanel { panel: Panel::Git }),
            (
                json!({"type": "new_chat_at", "path": "/tmp/repo", "runtime": "antigravity"}),
                Action::NewChatAt {
                    path: "/tmp/repo".into(),
                    runtime: Some("antigravity".into()),
                    session_id: None,
                },
            ),
            (
                json!({"type": "open_file_adjacent", "path": "src/lib.rs", "line": 42}),
                Action::OpenFileAdjacent {
                    path: "src/lib.rs".into(),
                    line: Some(42),
                },
            ),
            (
                json!({"type": "open_diff_adjacent", "path": "src/lib.rs", "staged": true}),
                Action::OpenDiffAdjacent {
                    path: Some("src/lib.rs".into()),
                    staged: true,
                },
            ),
            (
                json!({"type": "bind_chat_session", "tab_id": 7, "session_id": "s1", "runtime": "claude"}),
                Action::BindChatSession {
                    tab_id: 7,
                    session_id: "s1".into(),
                    runtime: Some("claude".into()),
                },
            ),
            (
                json!({"type": "openFarm", "repo": "vibevalley"}),
                Action::OpenFarm { repo: "vibevalley".into() },
            ),
            (json!({"type": "openRepoMap"}), Action::OpenRepoMap),
            (json!({"type": "openTree"}), Action::OpenTree),
            (json!({"type": "toggle_devtools"}), Action::ToggleDevtools),
            (json!({"type": "detach_devtools"}), Action::DetachDevtools),
            (json!({"type": "close_devtools"}), Action::CloseDevtools),
        ];
        for (raw, expected) in cases {
            let parsed = parse_action(&raw).unwrap();
            assert_eq!(parsed, expected);
            let encoded = serde_json::to_value(&parsed).unwrap();
            assert_eq!(parse_action(&encoded).unwrap(), expected);
        }
        assert!(parse_action(&json!({"type": "show_panel", "panel": "unknown"})).is_err());
    }

    #[test]
    fn host_op_from_wire_round_trips_representative_ops_and_errors() {
        use vibevalley_protocol::{
            HostCaptureWebViewPayload, HostFontPayload, HostIslandPayload, HostMotionChoice, HostOp, HostPlaySoundPayload, HostQrPayload, HostSoundName,
            HostThemeChoice, Locale,
        };
        use vibevalley_server::gateway::bridge::BizCode;

        let cases = vec![
            ("host.info", json!(null), HostOp::Info),
            ("host.updateState", json!({}), HostOp::UpdateState),
            ("host.updateCheck", json!(null), HostOp::UpdateCheck),
            ("host.updateInstall", json!({}), HostOp::UpdateInstall),
            ("host.assetsDir", json!({}), HostOp::AssetsDir),
            ("host.locale", json!("en"), HostOp::Locale(Locale::En)),
            ("host.theme", json!("dark"), HostOp::Theme(HostThemeChoice::Dark)),
            ("host.motion", json!("off"), HostOp::Motion(HostMotionChoice::Off)),
            (
                "host.island",
                json!({ "enabled": false }),
                HostOp::Island(HostIslandPayload {
                    enabled: Some(false),
                    ..Default::default()
                }),
            ),
            (
                "host.font",
                json!({ "monoFont": "Menlo", "uiFontSize": 14.0 }),
                HostOp::Font(HostFontPayload {
                    mono_font: Some("Menlo".into()),
                    terminal_font_size: None,
                    ui_font_size: Some(14.0),
                }),
            ),
            (
                "host.playSound",
                json!({ "name": "tap" }),
                HostOp::PlaySound(HostPlaySoundPayload { name: HostSoundName::Tap }),
            ),
            (
                "host.qr",
                json!({ "text": "https://vibevalley.dev", "border": 2 }),
                HostOp::Qr(HostQrPayload {
                    text: "https://vibevalley.dev".into(),
                    border: Some(2),
                }),
            ),
            (
                "host.captureWebView",
                json!({ "width": 640, "height": 400 }),
                HostOp::CaptureWebView(HostCaptureWebViewPayload {
                    width: Some(640),
                    height: Some(400),
                }),
            ),
        ];

        for (wire_op, payload, expected) in cases {
            let decoded = crate::platform::host::decode_host_op(wire_op, payload).unwrap_or_else(|e| panic!("{wire_op}: {}", e.message));
            assert_eq!(decoded, expected);
            assert_eq!(decoded.op_name(), wire_op);
            let encoded = serde_json::to_value(&decoded).unwrap();
            assert_eq!(encoded["op"], wire_op);
        }

        let unknown = crate::platform::host::decode_host_op("host.unknownOp", json!({})).unwrap_err();
        assert_eq!(unknown.biz_code, BizCode::RouteNotFound.code());
        let bad_payload = crate::platform::host::decode_host_op("host.theme", json!("neon")).unwrap_err();
        assert_eq!(bad_payload.biz_code, BizCode::InvalidInput.code());
    }

    #[test]
    fn bad_actions_are_errors() {
        assert!(parse_action(&json!({"type": "nope"})).is_err());
        assert!(parse_action(&json!({"type": "activate_project"})).is_err());
        assert!(parse_action(&json!("activate_project")).is_err());
    }

    #[test]
    fn outbox_dedup_skips_identical_payloads_forwards_changes_and_replays_on_ready() {
        let mut out = Outbox::default();
        let rail_v1 = json!({
            "projects": [{ "id": 1, "name": "vibevalley", "active": true, "tabs": [{ "id": 10, "title": "Chat" }] }],
            "panel": "files",
            "inspectorOpen": true
        });
        let files_v1 = json!({ "root": "/repo", "items": [{ "id": "src", "tone": "clean" }] });
        let git_v1 = json!({ "repo": true, "branch": "main", "changes": [] });
        let palette_v1 = json!({ "mode": "commands", "query": "", "items": ["a", "b"] });

        // First push for each topic emits rev 1.
        for (topic, payload) in [
            ("rail", rail_v1.clone()),
            ("files", files_v1.clone()),
            ("git", git_v1.clone()),
            ("palette", palette_v1.clone()),
        ] {
            let (event, env) = out.envelope(topic, payload.clone()).expect("initial frame must send");
            assert_eq!(event, format!("frame:{topic}"));
            assert_eq!(env["rev"], 1);
            assert_eq!(env["data"], payload);
            assert!(out.envelope(topic, payload).is_none(), "identical consecutive {topic} payload must be skipped");
        }

        // Changed payload emits rev 2; reverting back to v1 emits rev 3.
        let rail_v2 = json!({
            "projects": [{ "id": 1, "name": "vibevalley", "active": true, "tabs": [{ "id": 10, "title": "Updated" }] }],
            "panel": "git",
            "inspectorOpen": true
        });
        let (_, env2) = out.envelope("rail", rail_v2.clone()).expect("changed rail must send");
        assert_eq!(env2["rev"], 2);
        assert!(out.envelope("rail", rail_v2).is_none());
        let (_, env3) = out.envelope("rail", rail_v1.clone()).expect("reverted rail must send");
        assert_eq!(env3["rev"], 3);

        // Ready reload clears outbox so replayed frames send cleanly from rev 1.
        out.reset();
        assert_eq!(out.rev("rail"), 0);
        let (_, replayed) = out.envelope("rail", rail_v1).expect("replay after Ready must send");
        assert_eq!(replayed["rev"], 1);
    }

    #[test]
    fn encoded_frame_shares_digest_across_multiple_outboxes() {
        use vibevalley_protocol::{HostPanel, HostRailFrame, host_frames};

        let frame = EncodedFrame::encode::<host_frames::Rail>(&HostRailFrame {
            projects: vec![],
            panel: HostPanel::Files,
            inspector_open: Some(true),
        });
        let mut sidebar = Outbox::default();
        let mut workbench = Outbox::default();

        let (ev1, env1) = sidebar.envelope_encoded(&frame).expect("first sidebar push");
        let (ev2, env2) = workbench.envelope_encoded(&frame).expect("first workbench push");
        assert_eq!(ev1, "frame:rail");
        assert_eq!(ev2, "frame:rail");
        assert_eq!(env1["rev"], 1);
        assert_eq!(env2["rev"], 1);
        assert_eq!(env1["data"], env2["data"]);

        // Subsequent pushes with the same pre-encoded frame skip both views without cloning.
        assert!(sidebar.envelope_encoded(&frame).is_none());
        assert!(workbench.envelope_encoded(&frame).is_none());
    }
}
