//! Asynchronous audio work: the receipt of a submit and the polled state of `GET /audio/tasks/{id}`.

use std::time::Duration;

use serde::Deserialize;

use super::error::Error;
use super::speech::{AudioFormat, AudioUrl, Usage};
use super::transcribe::{Segment, Transcript};

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Submitted {
    pub task_id: String,
    /// MOSS's hint for the first poll.
    pub retry_after: Option<Duration>,
}

#[derive(Deserialize)]
pub(crate) struct SubmittedWire {
    #[serde(default)]
    task_id: Option<String>,
    #[serde(default)]
    id: Option<String>,
    #[serde(default)]
    retry_after: Option<u64>,
}

impl SubmittedWire {
    pub(crate) fn checked(self) -> Result<Submitted, Error> {
        let task_id = self
            .task_id
            .or(self.id)
            .filter(|id| task_id_ok(id))
            .ok_or_else(|| Error::decode("the task receipt has no usable task id"))?;
        Ok(Submitted {
            task_id,
            retry_after: self.retry_after.map(Duration::from_secs),
        })
    }
}

/// Ids go into the request path.
pub(crate) fn task_id_ok(id: &str) -> bool {
    !id.is_empty() && id.len() <= 256 && id.chars().all(|c| c.is_ascii_alphanumeric() || "-_.".contains(c))
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
pub enum TaskKind {
    #[serde(rename = "audio.speech")]
    Speech,
    #[serde(rename = "audio.voice_generation")]
    VoiceGeneration,
    #[serde(rename = "audio.transcription")]
    Transcription,
}

#[derive(Debug, Clone, PartialEq)]
pub enum TaskState {
    Waiting,
    /// Speech, dialogue and voice design.
    Audio(AudioUrl),
    Transcript(Transcript),
    Failed {
        message: Option<String>,
    },
}

#[derive(Debug, Clone, PartialEq)]
pub struct Task {
    pub id: String,
    pub kind: TaskKind,
    pub state: TaskState,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "UPPERCASE")]
enum Status {
    Pending,
    Processing,
    Success,
    Failed,
    #[serde(other)]
    Other,
}

#[derive(Deserialize)]
struct FailureWire {
    #[serde(default)]
    message: Option<String>,
}

#[derive(Deserialize)]
pub(crate) struct TaskWire {
    id: String,
    object: TaskKind,
    status: Status,
    #[serde(default)]
    url: Option<String>,
    #[serde(default)]
    response_format: Option<AudioFormat>,
    #[serde(default)]
    content_type: Option<String>,
    #[serde(default)]
    voice_id: Option<String>,
    #[serde(default)]
    text: Option<String>,
    #[serde(default)]
    segments: Vec<Segment>,
    #[serde(default)]
    usage: Option<Usage>,
    #[serde(default)]
    error: Option<FailureWire>,
}

impl TaskWire {
    pub(crate) fn checked(self, asked: &str) -> Result<Task, Error> {
        if self.id != asked {
            return Err(Error::decode("MOSS answered for a different task"));
        }
        let state = match (self.status, self.object) {
            (Status::Pending | Status::Processing, _) => TaskState::Waiting,
            (Status::Other, _) => {
                tracing::warn!(task = %self.id, "MOSS task status this client does not know; still waiting");
                TaskState::Waiting
            }
            (Status::Failed, _) => TaskState::Failed {
                message: self.error.and_then(|e| e.message),
            },
            (Status::Success, TaskKind::Transcription) => TaskState::Transcript(
                Transcript {
                    text: self.text.ok_or_else(|| Error::decode("a finished transcription has no text"))?,
                    duration: None,
                    segments: self.segments,
                    usage: self.usage,
                }
                .checked()?,
            ),
            (Status::Success, TaskKind::Speech | TaskKind::VoiceGeneration) => {
                let (Some(url), Some(response_format), Some(content_type)) = (self.url, self.response_format, self.content_type) else {
                    return Err(Error::decode("finished audio has no url, format or content type"));
                };
                TaskState::Audio(
                    AudioUrl {
                        id: self.id.clone(),
                        url,
                        response_format,
                        content_type,
                        usage: self.usage,
                        voice_id: self.voice_id,
                    }
                    .checked()?,
                )
            }
        };
        Ok(Task {
            id: self.id,
            kind: self.object,
            state,
        })
    }
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;

    fn task(v: serde_json::Value) -> Result<Task, Error> {
        serde_json::from_value::<TaskWire>(v).unwrap().checked("t1")
    }

    #[test]
    fn task_states_follow_status_and_kind() {
        let waiting = task(json!({ "id": "t1", "object": "audio.speech", "status": "PROCESSING" })).unwrap();
        assert_eq!(waiting.state, TaskState::Waiting);
        let new_status = task(json!({ "id": "t1", "object": "audio.speech", "status": "QUEUED" })).unwrap();
        assert_eq!(new_status.state, TaskState::Waiting);
        let audio = task(json!({ "id": "t1", "object": "audio.voice_generation", "status": "SUCCESS",
            "url": "https://cdn/x.wav", "response_format": "wav", "content_type": "audio/wav" }))
        .unwrap();
        assert!(matches!(audio.state, TaskState::Audio(a) if a.url == "https://cdn/x.wav"));
        let text = task(json!({ "id": "t1", "object": "audio.transcription", "status": "SUCCESS", "text": "你好",
            "segments": [{ "speaker": "S01", "text": "你好", "start": 0, "end": 1 }] }))
        .unwrap();
        assert!(matches!(text.state, TaskState::Transcript(t) if t.segments.len() == 1));
        let failed = task(json!({ "id": "t1", "object": "audio.speech", "status": "FAILED", "error": { "message": "boom" } })).unwrap();
        assert_eq!(failed.state, TaskState::Failed { message: Some("boom".into()) });
        assert!(task(json!({ "id": "t2", "object": "audio.speech", "status": "PENDING" })).is_err());
        assert!(
            task(
                json!({ "id": "t1", "object": "audio.speech", "status": "SUCCESS", "url": "http://x", "response_format": "mp3", "content_type": "audio/mpeg" })
            )
            .is_err()
        );
    }

    #[test]
    fn receipts_need_a_path_safe_id() {
        let ok: SubmittedWire = serde_json::from_value(json!({ "task_id": "abc-1", "retry_after": 3 })).unwrap();
        assert_eq!(ok.checked().unwrap().retry_after, Some(Duration::from_secs(3)));
        let bad: SubmittedWire = serde_json::from_value(json!({ "task_id": "../x" })).unwrap();
        assert!(bad.checked().is_err());
    }
}
