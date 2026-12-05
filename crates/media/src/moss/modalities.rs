//! Extended MOSS Live protocol modalities (#388):
//! - Realtime video stream negotiation (`VideoCodec`, `VideoStreamConfig`, `VideoStateGuard`, `VideoStreamFocus`)
//! - Low-bitrate Opus profile (`AudioProfile`)
//! - Server-managed sandbox delegation (`delegation.type = server`: `session.files.attach/attached`,
//!   `session.delegation.{submit,submitted,list,listed,updated,cancel}`)
//! - Simultaneous interpretation (`/v1/realtime/interpret` endpoint & `InterpretEvent`)

use serde::{Deserialize, Serialize};

use super::error::Limit;
use super::frame::VideoSource;
use super::model::{LIVE_URL, LiveModel};

/// Negotiated audio bitrate profile on `media.configure` / `media.configured`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum AudioProfile {
    #[default]
    Default,
    /// Low-bitrate Opus mode using MLD1 packet tables.
    Low,
}

/// Supported realtime video codecs negotiated via `media.configure` / `media.configured`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum VideoCodec {
    Vp8,
    Vp9,
    H264,
}

/// Video stream parameters requested in `media.configure` and echoed in `media.configured`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct VideoStreamConfig {
    pub codec: VideoCodec,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub width: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub height: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub fps: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub bitrate: Option<u32>,
}

impl VideoStreamConfig {
    pub fn check(&self) -> Result<(), Limit> {
        if let Some(fps) = self.fps {
            Limit::range("video fps", fps, 1, 60)?;
        }
        if let Some(w) = self.width {
            Limit::range("video width", w, 64, 3840)?;
        }
        if let Some(h) = self.height {
            Limit::range("video height", h, 64, 2160)?;
        }
        Ok(())
    }
}

/// Outbound `video.state` / `video.stream_focus` control frames.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(tag = "action")]
pub enum VideoControlFrame {
    #[serde(rename = "video.state")]
    State { source: VideoSource, enabled: bool },
    #[serde(rename = "video.stream_focus")]
    StreamFocus { source: VideoSource },
}

impl VideoControlFrame {
    pub fn to_json(&self) -> String {
        serde_json::to_string(self).expect("video control frame serializes")
    }
}

/// Server-managed sandbox delegation (`delegation.type = server`) outbound control frames.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(tag = "action")]
pub enum ServerSandboxFrame {
    #[serde(rename = "session.files.attach")]
    FilesAttach { files: Vec<SandboxFileRef> },
    #[serde(rename = "session.delegation.submit")]
    DelegationSubmit {
        objective: String,
        #[serde(skip_serializing_if = "Option::is_none")]
        event_id: Option<String>,
    },
    #[serde(rename = "session.delegation.list")]
    DelegationList,
    #[serde(rename = "session.delegation.cancel")]
    DelegationCancel { delegation_id: String },
}

impl ServerSandboxFrame {
    pub fn to_json(&self) -> String {
        serde_json::to_string(self).expect("server sandbox frame serializes")
    }
}

/// One file reference submitted via `session.files.attach`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SandboxFileRef {
    pub file_id: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub name: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub mime: Option<String>,
}

/// Status of one server-managed delegation snapshot.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ServerDelegationSnapshot {
    pub delegation_id: String,
    pub status: String,
    #[serde(default)]
    pub objective: Option<String>,
    #[serde(default)]
    pub progress: Option<String>,
    #[serde(default)]
    pub summary: Option<String>,
    #[serde(default)]
    pub heartbeat_at_ms: Option<u64>,
}

/// Inbound server-managed sandbox events (`session.files.attached`, `session.delegation.{submitted,listed,updated}`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(tag = "action", content = "data")]
pub enum ServerSandboxEvent {
    #[serde(rename = "session.files.attached")]
    FilesAttached {
        #[serde(default)]
        files: Vec<SandboxFileRef>,
    },
    #[serde(rename = "session.delegation.submitted")]
    DelegationSubmitted {
        delegation_id: String,
        #[serde(default)]
        client_event_id: Option<String>,
    },
    #[serde(rename = "session.delegation.listed")]
    DelegationListed {
        #[serde(default)]
        delegations: Vec<ServerDelegationSnapshot>,
    },
    #[serde(rename = "session.delegation.updated")]
    DelegationUpdated(ServerDelegationSnapshot),
}

pub fn decode_server_sandbox_event(raw: &str) -> Result<ServerSandboxEvent, serde_json::Error> {
    serde_json::from_str(raw)
}

/// Endpoint builder for simultaneous interpretation (`wss://api.mosi.cn/v1/realtime/interpret`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct InterpretEndpoint {
    pub model: LiveModel,
    pub source: String,
    pub target: String,
    pub bidirectional: bool,
    pub voice: Option<String>,
}

impl InterpretEndpoint {
    pub fn new(model: LiveModel, source: impl Into<String>, target: impl Into<String>) -> Self {
        Self {
            model,
            source: source.into(),
            target: target.into(),
            bidirectional: false,
            voice: None,
        }
    }

    pub fn with_bidirectional(mut self, bidirectional: bool) -> Self {
        self.bidirectional = bidirectional;
        self
    }

    pub fn with_voice(mut self, voice: impl Into<String>) -> Self {
        self.voice = Some(voice.into());
        self
    }

    pub fn url(&self) -> Result<String, Limit> {
        Limit::chars("interpret source language", &self.source, 2, 32)?;
        Limit::chars("interpret target language", &self.target, 2, 32)?;
        let base = format!("{LIVE_URL}/interpret");
        let mut url = url::Url::parse(&base).expect("LIVE_URL/interpret parses");
        {
            let mut q = url.query_pairs_mut();
            q.append_pair("model", self.model.as_str());
            q.append_pair("source", &self.source);
            q.append_pair("target", &self.target);
            if self.bidirectional {
                q.append_pair("bidirectional", "true");
            }
            if let Some(voice) = self.voice.as_deref().filter(|v| !v.trim().is_empty()) {
                q.append_pair("voice", voice);
            }
        }
        Ok(url.into())
    }
}

/// Streamlined event set emitted by `/v1/realtime/interpret`.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(tag = "action", content = "data")]
pub enum InterpretEvent {
    #[serde(rename = "stable_text")]
    StableText {
        text: String,
        #[serde(default)]
        turn_id: Option<String>,
        #[serde(default)]
        lang: Option<String>,
    },
    #[serde(rename = "source_turn")]
    SourceTurn {
        text: String,
        #[serde(default)]
        turn_id: Option<String>,
        #[serde(default)]
        is_final: bool,
    },
    #[serde(rename = "error")]
    Error {
        #[serde(default)]
        code: Option<String>,
        #[serde(default)]
        message: Option<String>,
    },
    #[serde(rename = "session.closing")]
    Closing {
        #[serde(default)]
        code: Option<String>,
        #[serde(default)]
        reason: Option<String>,
    },
}

pub fn decode_interpret_event(raw: &str) -> Result<InterpretEvent, serde_json::Error> {
    serde_json::from_str(raw)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn video_control_and_server_sandbox_frames_round_trip() {
        let focus = VideoControlFrame::StreamFocus { source: VideoSource::Screen };
        let parsed: serde_json::Value = serde_json::from_str(&focus.to_json()).unwrap();
        assert_eq!(parsed["action"], "video.stream_focus");
        assert_eq!(parsed["source"], "screen");

        let attach = ServerSandboxFrame::FilesAttach {
            files: vec![SandboxFileRef {
                file_id: "f_1".into(),
                name: Some("spec.md".into()),
                mime: Some("text/markdown".into()),
            }],
        };
        assert!(attach.to_json().contains("\"action\":\"session.files.attach\""));

        let submit = ServerSandboxFrame::DelegationSubmit {
            objective: "Run audit".into(),
            event_id: Some("ev_1".into()),
        };
        assert!(submit.to_json().contains("\"action\":\"session.delegation.submit\""));

        let updated = decode_server_sandbox_event(
            r#"{"action":"session.delegation.updated","data":{"delegation_id":"d1","status":"running","progress":"step 2","heartbeat_at_ms":1700000001000}}"#,
        )
        .unwrap();
        assert!(matches!(
            updated,
            ServerSandboxEvent::DelegationUpdated(ServerDelegationSnapshot {
                delegation_id,
                heartbeat_at_ms: Some(1700000001000),
                ..
            }) if delegation_id == "d1"
        ));

        let listed = decode_server_sandbox_event(
            r#"{"action":"session.delegation.listed","data":{"delegations":[{"delegation_id":"d1","status":"completed","summary":"ok"}]}}"#,
        )
        .unwrap();
        assert!(matches!(listed, ServerSandboxEvent::DelegationListed { delegations } if delegations.len() == 1));
    }

    #[test]
    fn interpret_endpoint_builds_query_and_decodes_events() {
        let url = InterpretEndpoint::new(LiveModel::Live, "zh", "en")
            .with_bidirectional(true)
            .with_voice("xiaogu")
            .url()
            .unwrap();
        assert_eq!(
            url,
            "wss://api.mosi.cn/v1/realtime/interpret?model=moss-live-1.0&source=zh&target=en&bidirectional=true&voice=xiaogu"
        );
        assert!(InterpretEndpoint::new(LiveModel::Live, "", "en").url().is_err());

        let stable = decode_interpret_event(r#"{"action":"stable_text","data":{"text":"Hello world","turn_id":"t1","lang":"en"}}"#).unwrap();
        assert_eq!(
            stable,
            InterpretEvent::StableText {
                text: "Hello world".into(),
                turn_id: Some("t1".into()),
                lang: Some("en".into()),
            }
        );

        let src = decode_interpret_event(r#"{"action":"source_turn","data":{"text":"你好世界","turn_id":"t1","is_final":true}}"#).unwrap();
        assert_eq!(
            src,
            InterpretEvent::SourceTurn {
                text: "你好世界".into(),
                turn_id: Some("t1".into()),
                is_final: true,
            }
        );
    }
}
