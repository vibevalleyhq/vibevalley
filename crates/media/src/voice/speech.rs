use std::sync::OnceLock;
use std::time::Duration;

use crate::{SharedSpeechStreams, SpeechClaim};
use base64::Engine as _;
use v_core::sync::CancellationToken;
#[cfg(test)]
use v_core::sync::Mutex;
use vibevalley_protocol::HostSpeechAudioPhase as Phase;
pub use vibevalley_protocol::HostSpeechAudioState as State;
use vibevalley_protocol::MediaSpeechEvent;

use super::audio_device::{AudioDeviceError, PcmFormat, audio_host, output_reserved};
use super::session::{OwnerSlot, VoiceSessionError};

fn playback() -> &'static OwnerSlot<State> {
    static PLAYBACK: OnceLock<OwnerSlot<State>> = OnceLock::new();
    PLAYBACK.get_or_init(OwnerSlot::new)
}

pub fn state(owner: &str) -> State {
    playback().state(owner)
}

struct Claim(SpeechClaim);
impl Drop for Claim {
    fn drop(&mut self) {
        let gone = std::mem::replace(&mut self.0.gone, Box::new(|| {}));
        gone();
    }
}

pub fn start(streams: SharedSpeechStreams, id: &str) -> Result<State, VoiceSessionError> {
    playback().try_start(
        id.to_string(),
        "speech playback is already active",
        |s| s.phase == Phase::Idle,
        || streams.claim(id).map(Claim).map_err(VoiceSessionError::Host),
        || State {
            phase: Phase::Playing,
            problem: None,
        },
        |claim, cancel| async move {
            let reserved = v_core::task::try_blocking(
                || audio_host()?.reserve_output().map_err(VoiceSessionError::Audio),
                || VoiceSessionError::TaskCancelled("audio reserve task cancelled"),
            )
            .await;
            match reserved {
                Ok(lease) => {
                    let outcome = play(claim, cancel.abort, &mut Native, || {
                        playback().with_state(|s| s.phase = Phase::Draining);
                    })
                    .await;
                    // Release CoreAudio lease off the Tokio worker thread.
                    let _ = v_core::task::spawn_blocking(move || drop(lease)).await;
                    outcome
                }
                Err(err) => Err(err),
            }
        },
        |s, result| {
            *s = State {
                phase: Phase::Idle,
                problem: result.err().map(|e| e.to_string()),
            };
        },
    )
}

pub fn stop(owner: Option<&str>) -> State {
    playback().stop(owner, |s| s.phase = Phase::Stopping)
}

/// Cancels any background TTS report playback and awaits output lease release so a MOSS Live call can start unblocked.
pub async fn preempt_for_call() {
    let mut rx = playback().subscribe_idle();
    if playback().is_idle(|s| s.phase == Phase::Idle) {
        return;
    }
    let _ = stop(None);
    let deadline = v_core::task::sleep(Duration::from_secs(1));
    tokio::pin!(deadline);
    loop {
        if playback().is_idle(|s| s.phase == Phase::Idle) && !output_reserved() {
            break;
        }
        tokio::select! {
            biased;
            _ = &mut deadline => break,
            res = rx.changed() => {
                if res.is_err() {
                    break;
                }
            }
        }
    }
}

trait Output {
    fn format(&mut self, rate: u32, channels: u32) -> Result<(), AudioDeviceError>;
    fn queued_seconds(&self) -> Result<f64, AudioDeviceError>;
    fn append(&mut self, bytes: &[u8]) -> Result<(), AudioDeviceError>;
}
struct Native;
impl Output for Native {
    fn format(&mut self, rate: u32, channels: u32) -> Result<(), AudioDeviceError> {
        audio_host()?.start_pcm(PcmFormat { sample_rate: rate, channels })
    }
    fn queued_seconds(&self) -> Result<f64, AudioDeviceError> {
        let seconds = audio_host()?.queued_seconds();
        if seconds < 0.0 { Err(AudioDeviceError::OutputStopped) } else { Ok(seconds) }
    }
    fn append(&mut self, bytes: &[u8]) -> Result<(), AudioDeviceError> {
        audio_host()?.append_bytes(bytes)
    }
}

async fn wait_capacity(cancel: &CancellationToken, output: &impl Output, seconds: f64) -> Result<bool, AudioDeviceError> {
    while output.queued_seconds()? + seconds > 5.0 {
        tokio::select! {
            biased;
            _ = cancel.cancelled() => return Ok(false),
            _ = v_core::task::sleep(Duration::from_millis(20)) => {}
        }
    }
    Ok(!cancel.is_cancelled())
}
async fn play(mut claim: Claim, cancel: CancellationToken, output: &mut impl Output, draining: impl Fn()) -> Result<(), VoiceSessionError> {
    let mut format = None;
    let mut sequence = 0;
    loop {
        if cancel.is_cancelled() {
            return Ok(());
        }
        let event = tokio::select! {
            biased;
            _ = cancel.cancelled() => return Ok(()),
            res = claim.0.events.recv() => match res {
                Some(ev) => ev,
                None => {
                    return if cancel.is_cancelled() {
                        Ok(())
                    } else {
                        Err(VoiceSessionError::SpeechStreamEnded)
                    };
                }
            },
        };
        match serde_json::from_value::<MediaSpeechEvent>(event)? {
            MediaSpeechEvent::Format {
                sample_rate,
                channels,
                bit_depth,
            } => {
                if format.is_some() || bit_depth != 16 {
                    return Err(VoiceSessionError::InvalidSpeechFormat);
                }
                let rate = u32::try_from(sample_rate)?;
                let channels = u32::try_from(channels)?;
                PcmFormat { sample_rate: rate, channels }.validate()?;
                output.format(rate, channels)?;
                format = Some((rate, channels));
            }
            MediaSpeechEvent::Audio { sequence: next, audio } => {
                let (rate, channels) = format.ok_or(VoiceSessionError::AudioBeforeFormat)?;
                if next != sequence || audio.len() > 2 << 20 {
                    return Err(VoiceSessionError::InvalidSpeechAudio);
                }
                sequence += 1;
                let bytes = base64::engine::general_purpose::STANDARD.decode(audio)?;
                let block = channels as usize * 2;
                if bytes.is_empty() || bytes.len() % block != 0 {
                    return Err(VoiceSessionError::IncompleteSampleFrame);
                }
                // A provider chunk may exceed the playback window; feed it in 100 ms pieces.
                let size = (rate as usize / 10) * block;
                for piece in bytes.chunks(size) {
                    let seconds = piece.len() as f64 / (f64::from(rate) * block as f64);
                    if !wait_capacity(&cancel, output, seconds).await? {
                        return Ok(());
                    }
                    output.append(piece)?;
                }
            }
            MediaSpeechEvent::Done {} => {
                if format.is_none() {
                    return Err(VoiceSessionError::SpeechDoneWithoutFormat);
                }
                draining();
                while output.queued_seconds()? > 0.0 {
                    tokio::select! {
                        biased;
                        _ = cancel.cancelled() => return Ok(()),
                        _ = v_core::task::sleep(Duration::from_millis(20)) => {}
                    }
                }
                return Ok(());
            }
            MediaSpeechEvent::Failed {} => return Err(VoiceSessionError::SpeechGenerationFailed),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;
    use std::sync::{
        Arc,
        atomic::{AtomicBool, AtomicUsize, Ordering},
    };
    struct OutputProbe {
        queued: Mutex<f64>,
        bytes: usize,
        drain: Arc<AtomicBool>,
        full: Option<tokio::sync::mpsc::Sender<()>>,
    }
    impl Output for OutputProbe {
        fn format(&mut self, _: u32, _: u32) -> Result<(), AudioDeviceError> {
            Ok(())
        }
        fn queued_seconds(&self) -> Result<f64, AudioDeviceError> {
            let mut slot = self.queued.lock();
            let queued = *slot;
            if queued >= 4.99
                && let Some(full) = &self.full
            {
                let _ = full.try_send(());
            }
            if self.drain.load(Ordering::SeqCst) || (self.full.is_none() && queued >= 4.99) {
                *slot = (queued - 1.0).max(0.0);
            }
            Ok(queued)
        }
        fn append(&mut self, bytes: &[u8]) -> Result<(), AudioDeviceError> {
            let mut slot = self.queued.lock();
            assert!(*slot + bytes.len() as f64 / 16000.0 <= 5.000001);
            *slot += bytes.len() as f64 / 16000.0;
            self.bytes += bytes.len();
            Ok(())
        }
    }
    fn claim() -> (Claim, tokio::sync::mpsc::Sender<serde_json::Value>, Arc<AtomicBool>) {
        let (send, events) = tokio::sync::mpsc::channel(16);
        let gone = Arc::new(AtomicBool::new(false));
        let receipt = gone.clone();
        (
            Claim(SpeechClaim {
                events,
                gone: Box::new(move || {
                    receipt.store(true, Ordering::SeqCst);
                }),
            }),
            send,
            gone,
        )
    }
    #[test]
    fn regression_a_ten_second_burst_waits_for_playback_capacity_then_drains() {
        v_core::rt::block_on(async {
            let (claim, send, gone) = claim();
            let cancel = CancellationToken::new();
            send.send(json!({"type":"format","sampleRate":8000,"channels":1,"bitDepth":16})).await.unwrap();
            send.send(json!({"type":"audio","sequence":0,"audio":base64::engine::general_purpose::STANDARD.encode(vec![0;160000])}))
                .await
                .unwrap();
            send.send(json!({"type":"done"})).await.unwrap();
            let mut output = OutputProbe {
                queued: Mutex::new(0.0),
                bytes: 0,
                drain: Arc::new(AtomicBool::new(false)),
                full: None,
            };
            let drain = output.drain.clone();
            let drained = AtomicUsize::new(0);
            play(claim, cancel, &mut output, || {
                drain.store(true, Ordering::SeqCst);
                drained.fetch_add(1, Ordering::SeqCst);
            })
            .await
            .unwrap();
            assert_eq!(output.bytes, 160000);
            assert_eq!(*output.queued.lock(), 0.0);
            assert_eq!(drained.load(Ordering::SeqCst), 1);
            assert!(gone.load(Ordering::SeqCst));
        });
    }
    #[test]
    fn regression_stop_interrupts_a_full_playback_window_and_releases_the_claim() {
        v_core::rt::block_on(async {
            let (claim, send, gone) = claim();
            let cancel = CancellationToken::new();
            send.send(json!({"type":"format","sampleRate":8000,"channels":1,"bitDepth":16})).await.unwrap();
            send.send(json!({"type":"audio","sequence":0,"audio":"AAAAAA=="})).await.unwrap();
            let (full, mut reached) = tokio::sync::mpsc::channel(1);
            let task_cancel = cancel.clone();
            let worker = v_core::task::spawn(async move {
                let mut output = OutputProbe {
                    queued: Mutex::new(5.0),
                    bytes: 0,
                    drain: Arc::new(AtomicBool::new(false)),
                    full: Some(full),
                };
                play(claim, task_cancel, &mut output, || {}).await.unwrap();
                output.bytes
            });
            v_core::task::timeout(Duration::from_secs(5), reached.recv()).await.unwrap().unwrap();
            cancel.cancel();
            assert_eq!(worker.await.unwrap(), 0);
            assert!(gone.load(Ordering::SeqCst));
        });
    }
}
