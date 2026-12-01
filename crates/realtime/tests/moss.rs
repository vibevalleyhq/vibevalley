use std::sync::Arc;
use std::time::Duration;

use futures_util::{SinkExt, StreamExt};
use serde_json::{Value, json};
use tokio::net::TcpListener;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::handshake::server::{ErrorResponse, Request, Response};
use tokio_util::sync::CancellationToken;
use vibevalley_kit::core::Secret;
use vibevalley_kit::net::outbound::{MemoryFetch, MemoryResponse};
use vibevalley_realtime::moss::http::{AudioFormat, Source, Speech, SpeechChunk, TaskState, TranscriptChunk, Transcription};
use vibevalley_realtime::moss::{Closed, Effect, Error, ErrorCode, Incoming, LiveModel, Moss, Session, Setup, SpeechModel, TranscribeModel};

fn moss() -> (Arc<MemoryFetch>, Moss) {
    let fetch = Arc::new(MemoryFetch::new());
    (fetch.clone(), Moss::with_fetch(fetch, Secret::new("sk-test")))
}

fn sse(events: &[Value]) -> MemoryResponse {
    let body: String = events.iter().map(|e| format!("data: {e}\n\n")).collect();
    MemoryResponse {
        status: 200,
        headers: vec![("content-type".into(), "text/event-stream".into())],
        body: body.into_bytes(),
    }
}

#[tokio::test]
async fn synthesis_sends_the_key_as_a_header_and_reads_the_hosted_audio() {
    let (fetch, moss) = moss();
    fetch.enqueue_ok(MemoryResponse::ok_json(
        json!({ "id": "a1", "object": "audio.speech", "status": "SUCCESS", "url": "https://cdn/a1.mp3",
            "response_format": "mp3", "content_type": "audio/mpeg", "usage": { "input_characters": 2 } })
        .to_string(),
    ));
    let audio = moss
        .speech_url_async(&Speech::new(SpeechModel::Flash15, "你好", "v1"), &CancellationToken::new())
        .await
        .unwrap();
    assert_eq!((audio.url.as_str(), audio.usage.unwrap().input_characters), ("https://cdn/a1.mp3", Some(2)));
    let sent = &fetch.requests()[0];
    assert_eq!((sent.method, sent.url.as_str()), ("POST", "https://api.mosi.cn/v1/audio/speech"));
    assert!(sent.headers.contains(&("authorization".into(), "Bearer sk-test".into())));
    assert!(!sent.url.contains("sk-test"));
    let body: Value = serde_json::from_slice(&sent.body.as_ref().unwrap().1).unwrap();
    assert_eq!((body["delivery_method"].clone(), body["async"].clone()), (json!("url"), json!(false)));
}

#[tokio::test]
async fn a_refused_request_comes_back_typed_and_a_bad_one_never_leaves() {
    let (fetch, moss) = moss();
    fetch.enqueue_ok(MemoryResponse {
        status: 404,
        headers: vec![],
        body: br#"{"error":{"code":"voice_not_found","message":"no such voice"}}"#.to_vec(),
    });
    let err = moss
        .speech_async(&Speech::new(SpeechModel::Pro10, "hi", "gone"), &CancellationToken::new())
        .await
        .unwrap_err();
    assert!(matches!(err, Error::Api(e) if e.code == ErrorCode::VoiceNotFound && !e.retryable()));
    let err = moss
        .speech_async(&Speech::new(SpeechModel::Pro10, "", "v"), &CancellationToken::new())
        .await
        .unwrap_err();
    assert!(matches!(err, Error::Limit(_)));
    assert_eq!(fetch.requests().len(), 1);
}

#[tokio::test]
async fn streamed_synthesis_yields_format_audio_and_done() {
    let (fetch, moss) = moss();
    fetch.enqueue_ok(sse(&[
        json!({ "type": "speech.created", "format": "pcm", "sample_rate": 24000, "channels": 1, "bit_depth": 16 }),
        json!({ "type": "speech.audio.delta", "audio": "AAECAw==" }),
        json!({ "type": "speech.audio.done", "usage": { "input_characters": 2 } }),
    ]));
    let mut speech = Speech::new(SpeechModel::Flash15, "你好", "v1");
    speech.format = AudioFormat::Pcm;
    let mut rx = moss.speech_stream_async(&speech, &CancellationToken::new()).await.unwrap();
    let mut chunks = Vec::new();
    while let Some(c) = rx.recv().await {
        chunks.push(c.unwrap());
    }
    assert_eq!(chunks.len(), 3);
    assert_eq!(chunks[1], SpeechChunk::Audio(vec![0, 1, 2, 3]));
    assert!(matches!(chunks[2], SpeechChunk::Done { .. }));
}

#[tokio::test]
async fn a_stream_cut_before_its_final_event_ends_in_an_error() {
    let (fetch, moss) = moss();
    fetch.enqueue_ok(sse(&[json!({ "type": "transcript.text.delta", "delta": "你" })]));
    let request = Transcription::new(TranscribeModel::DiarizePro, Source::FileId("file-1".into()));
    let mut rx = moss.transcribe_stream_async(request, &CancellationToken::new()).await.unwrap();
    assert_eq!(rx.recv().await.unwrap().unwrap(), TranscriptChunk::Delta("你".into()));
    assert!(matches!(rx.recv().await.unwrap(), Err(Error::Decode(_))));
    assert!(rx.recv().await.is_none());
}

#[tokio::test]
async fn tasks_poll_to_a_typed_result_and_gone_files_delete_cleanly() {
    let (fetch, moss) = moss();
    fetch.enqueue_ok(MemoryResponse::ok_json(
        json!({ "id": "t1", "object": "audio.transcription", "status": "SUCCESS", "text": "好", "segments": [] }).to_string(),
    ));
    let task = moss.task_async("t1", &CancellationToken::new()).await.unwrap();
    assert!(matches!(task.state, TaskState::Transcript(t) if t.text == "好"));
    fetch.enqueue_ok(MemoryResponse {
        status: 404,
        headers: vec![],
        body: vec![],
    });
    moss.delete_file_async("file-1", &CancellationToken::new()).await.unwrap();
    assert!(moss.delete_file_async("../etc", &CancellationToken::new()).await.is_err());
    let urls: Vec<_> = fetch.requests().into_iter().map(|r| r.url).collect();
    assert_eq!(urls, ["https://api.mosi.cn/v1/audio/tasks/t1", "https://api.mosi.cn/v1/files/file-1"]);
}

#[allow(clippy::result_large_err, reason = "tungstenite's handshake callback signature")]
fn key_in_header(req: &Request, res: Response) -> Result<Response, ErrorResponse> {
    assert_eq!(req.headers()["authorization"], "Bearer sk-test");
    Ok(res)
}

async fn next_text(ws: &mut tokio_tungstenite::WebSocketStream<tokio::net::TcpStream>) -> Value {
    loop {
        match ws.next().await.unwrap().unwrap() {
            Message::Text(t) => return serde_json::from_str(t.as_str()).unwrap(),
            Message::Binary(_) => {}
            other => panic!("unexpected {other:?}"),
        }
    }
}

/// A scripted MOSS Live on loopback: checks the setup order and the receipts a real socket carries.
#[tokio::test]
async fn a_call_over_a_real_socket_sets_up_plays_and_reports_receipts() {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = listener.local_addr().unwrap();
    let server = tokio::spawn(async move {
        let (tcp, _) = listener.accept().await.unwrap();
        let mut ws = tokio_tungstenite::accept_hdr_async(tcp, key_in_header).await.unwrap();
        let mut actions = Vec::new();
        actions.push(next_text(&mut ws).await["action"].clone());
        ws.send(Message::text(
            json!({ "action": "session_attached", "data": { "session_id": "s1", "memory_scope": "session", "delegation": "none" } }).to_string(),
        ))
        .await
        .unwrap();
        actions.push(next_text(&mut ws).await["action"].clone());
        ws.send(Message::text(r#"{"action":"session.updated","data":{"error":""}}"#)).await.unwrap();
        actions.push(next_text(&mut ws).await["action"].clone());
        ws.send(Message::text(
            r#"{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":16000}}}"#,
        ))
        .await
        .unwrap();
        actions.push(next_text(&mut ws).await["action"].clone());
        actions.push(next_text(&mut ws).await["action"].clone());
        ws.send(Message::text(
            r#"{"action":"response.audio.context","data":{"run_id":"r","turn_id":"t","chunk_id":"c"}}"#,
        ))
        .await
        .unwrap();
        ws.send(Message::binary(vec![0u8; 640])).await.unwrap();
        ws.send(Message::text(r#"{"action":"response.audio.done","data":{"run_id":"r","turn_id":"t"}}"#))
            .await
            .unwrap();
        actions.push(next_text(&mut ws).await["action"].clone());
        actions.push(next_text(&mut ws).await["action"].clone());
        ws.send(Message::Close(Some(tokio_tungstenite::tungstenite::protocol::CloseFrame {
            code: 1013u16.into(),
            reason: "Session limit".into(),
        })))
        .await
        .unwrap();
        actions
    });

    let moss = Moss::with_fetch(Arc::new(MemoryFetch::new()), Secret::new("sk-test"));
    let (mut session, first) = Session::new(Setup::call(LiveModel::Live)).unwrap();
    let cancel = CancellationToken::new();
    let (mut writer, mut reader) = moss.connect_live_async(&format!("ws://{address}"), &cancel).await.unwrap();
    writer.send_async(&first).await.unwrap();
    let mut played = Duration::ZERO;
    let closed = loop {
        let effects = match tokio::time::timeout(Duration::from_secs(5), reader.recv_async()).await.unwrap().unwrap() {
            Incoming::Text(raw) => session.on_text(&raw).unwrap(),
            Incoming::Audio(audio) => session.on_binary(&audio).unwrap(),
            Incoming::Closed(c) => break c,
        };
        for effect in effects {
            match effect {
                Effect::Send(event) => writer.send_async(&event).await.unwrap(),
                Effect::Play { length, .. } => {
                    played += length;
                    for receipt in session.on_played(played) {
                        writer.send_async(&receipt).await.unwrap();
                    }
                }
                Effect::Ready { .. }
                | Effect::Flush
                | Effect::ToolCall(_)
                | Effect::ToolCancelled { .. }
                | Effect::InputTranscript { .. }
                | Effect::OutputTranscript { .. }
                | Effect::Warning { .. }
                | Effect::Closing { .. } => {}
            }
        }
    };
    assert_eq!(played, Duration::from_millis(20));
    assert!(matches!(closed, Closed::RetryLater { reason } if reason == "Session limit"));
    let actions = server.await.unwrap();
    assert_eq!(
        actions,
        [
            "attach_session",
            "session.update",
            "media.configure",
            "media.mode",
            "mic_state",
            "playback.chunk.completed",
            "playback.completed"
        ]
    );
}
