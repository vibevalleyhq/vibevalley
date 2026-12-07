use std::time::Duration;

use serde_json::{Value, json};
use tokio::net::TcpListener;
use v_core::core::Secret;
use v_core::sync::CancellationToken;
use v_net::ws::{WsFrame, WsStream};
use vibevalley_media::moss::{Closed, Effect, Incoming, LiveModel, Session, Setup, connect};

async fn next_text(ws: &mut WsStream) -> Value {
    loop {
        match ws.recv().await.unwrap().unwrap() {
            WsFrame::Text(t) => return serde_json::from_str(&t).unwrap(),
            WsFrame::Binary(_) => {}
            other => panic!("unexpected {other:?}"),
        }
    }
}

/// A scripted MOSS Live on loopback: checks the setup order and the receipts a real socket carries.
#[tokio::test]
async fn a_call_over_a_real_socket_sets_up_plays_and_reports_receipts() {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = listener.local_addr().unwrap();
    let server = v_core::task::spawn(async move {
        let (tcp, _) = listener.accept().await.unwrap();
        let mut ws = v_net::ws::accept_with_headers(tcp, |headers| {
            assert!(headers.iter().any(|(k, v)| k == "authorization" && v == "Bearer sk-test"));
        })
        .await
        .unwrap();
        let mut actions = Vec::new();
        actions.push(next_text(&mut ws).await["action"].clone());
        ws.send_text(json!({ "action": "session_attached", "data": { "session_id": "s1", "memory_scope": "session", "delegation": "none" } }).to_string())
            .await
            .unwrap();
        actions.push(next_text(&mut ws).await["action"].clone());
        ws.send_text(r#"{"action":"session.updated","data":{"error":""}}"#).await.unwrap();
        actions.push(next_text(&mut ws).await["action"].clone());
        ws.send_text(r#"{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":16000}}}"#)
            .await
            .unwrap();
        actions.push(next_text(&mut ws).await["action"].clone());
        actions.push(next_text(&mut ws).await["action"].clone());
        ws.send_text(r#"{"action":"response.audio.context","data":{"run_id":"r","turn_id":"t","chunk_id":"c"}}"#)
            .await
            .unwrap();
        ws.send_binary(vec![0u8; 640]).await.unwrap();
        ws.send_text(r#"{"action":"response.audio.done","data":{"run_id":"r","turn_id":"t"}}"#)
            .await
            .unwrap();
        actions.push(next_text(&mut ws).await["action"].clone());
        actions.push(next_text(&mut ws).await["action"].clone());
        ws.close_with(1013, "Session limit").await.unwrap();
        actions
    });

    let (mut session, first) = Session::new(Setup::call(LiveModel::Live)).unwrap();
    let cancel = CancellationToken::new();
    let (mut writer, mut reader) = connect(&format!("ws://{address}"), &Secret::new("sk-test"), &cancel).await.unwrap();
    writer.send(&first).await.unwrap();
    let mut played = Duration::ZERO;
    let closed = loop {
        let effects = match v_core::task::timeout(Duration::from_secs(5), reader.recv()).await.unwrap().unwrap() {
            Incoming::Text(raw) => session.on_text(&raw).unwrap(),
            Incoming::Audio(audio) => session.on_binary(&audio).unwrap(),
            Incoming::Closed(c) => break c,
        };
        for effect in effects {
            match effect {
                Effect::Send(event) => writer.send(&event).await.unwrap(),
                Effect::Play { length, .. } => {
                    played += length;
                    for receipt in session.on_played(played) {
                        writer.send(&receipt).await.unwrap();
                    }
                }
                Effect::Ready { .. }
                | Effect::Flush
                | Effect::ToolCall(_)
                | Effect::ToolCancelled { .. }
                | Effect::DelegationEvent(_)
                | Effect::InputTranscript { .. }
                | Effect::OutputTranscript { .. }
                | Effect::Warning { .. }
                | Effect::SpeechStarted
                | Effect::ResponseEnded { .. }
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
