use std::collections::HashMap;
use std::path::Path;
use std::sync::{Arc, OnceLock};

use v_core::sync::Mutex;

use crate::platform::audio_ffi;

pub use vibevalley_protocol::HostSoundName as SoundName;

v_core::mirror_enum!(
    fn to_ui_sound(SoundName) -> v_audio::synth::UiSound {
        Tap, Nope, Pick, Open, Close, Water, Spray, Weed, Harvest, Shovel, Plant, Ripe, Bug, Coin,
        LevelUp, Achievement, Arrive, Rustle, Splash, Thud, Woof, Yip, Pant, Meow, Mew, Purr,
        VoiceOn, Ring, VoiceOff
    }
);

type AudioWork = Box<dyn FnOnce() + Send>;

pub(super) fn worker() -> &'static std::sync::mpsc::SyncSender<AudioWork> {
    static WORKER: std::sync::OnceLock<std::sync::mpsc::SyncSender<AudioWork>> = std::sync::OnceLock::new();
    WORKER.get_or_init(|| {
        let (send, receive) = std::sync::mpsc::sync_channel::<AudioWork>(64);
        std::thread::Builder::new()
            .name("audio-commands".into())
            .spawn(move || {
                for work in receive {
                    work();
                }
            })
            .expect("start audio command worker");
        send
    })
}

static CAPTURE_RESERVED: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(false);
static OUTPUT_RESERVED: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(false);

pub struct CaptureAudio;
impl Drop for CaptureAudio {
    fn drop(&mut self) {
        capture_stop();
        CAPTURE_RESERVED.store(false, std::sync::atomic::Ordering::Release);
    }
}

pub struct OutputAudio;
impl Drop for OutputAudio {
    fn drop(&mut self) {
        stop();
        OUTPUT_RESERVED.store(false, std::sync::atomic::Ordering::Release);
    }
}

pub struct CallAudio {
    _capture: CaptureAudio,
    _output: OutputAudio,
}

fn flush_worker() -> Result<(), String> {
    let (sent, received) = std::sync::mpsc::sync_channel(1);
    worker()
        .send(Box::new(move || {
            let _ = sent.send(());
        }))
        .map_err(|_| "audio worker stopped")?;
    received.recv().map_err(|_| "audio worker stopped")?;
    Ok(())
}

pub fn reserve_capture() -> Result<CaptureAudio, String> {
    use std::sync::atomic::Ordering;
    if CAPTURE_RESERVED.swap(true, Ordering::AcqRel) {
        return Err("microphone capture is already active".into());
    }
    Ok(CaptureAudio)
}

pub fn reserve_output() -> Result<OutputAudio, String> {
    use std::sync::atomic::Ordering;
    if OUTPUT_RESERVED.swap(true, Ordering::AcqRel) {
        return Err("audio is already reserved by a call".into());
    }
    let lease = OutputAudio;
    flush_worker()?;
    Ok(lease)
}

pub fn reserve_for_call() -> Result<CallAudio, String> {
    let _output = reserve_output()?;
    let _capture = reserve_capture()?;
    Ok(CallAudio { _capture, _output })
}

pub fn capture_reserved() -> bool {
    CAPTURE_RESERVED.load(std::sync::atomic::Ordering::Acquire)
}

pub fn output_reserved() -> bool {
    OUTPUT_RESERVED.load(std::sync::atomic::Ordering::Acquire)
}

pub use vibevalley_media::voice::PcmFormat;
#[cfg(test)]
pub use vibevalley_media::voice::pcm16_rms_level;

pub fn dispatch<O: vibevalley_protocol::Op>(reply: crate::platform::host::types::Replier, run: impl FnOnce() -> Result<O::Result, String> + Send + 'static)
where
    O::Result: 'static,
{
    use vibevalley_server::gateway::bridge::{BizCode, Envelope, refusal};
    let answer = reply.clone();
    if worker()
        .try_send(Box::new(move || {
            answer.send(
                match if OUTPUT_RESERVED.load(std::sync::atomic::Ordering::Acquire) {
                    Err("audio is reserved by the voice call".into())
                } else {
                    run()
                } {
                    Ok(value) => Envelope::answer::<O>(value),
                    Err(error) => refusal(BizCode::InvalidInput, error),
                },
            )
        }))
        .is_err()
    {
        reply.send(refusal(BizCode::Refused, "audio command queue is full"));
    }
}

pub fn stop_queued() {
    let stop_if_unreserved = || {
        if !OUTPUT_RESERVED.load(std::sync::atomic::Ordering::Acquire) {
            stop();
        }
    };
    if worker().send(Box::new(stop_if_unreserved)).is_err() {
        stop_if_unreserved();
    }
}

#[derive(Debug)]
pub struct Playback {
    #[cfg_attr(not(test), expect(dead_code))]
    pub playing: bool,
    pub queued_seconds: f64,
}

struct CoreAudioVoiceHost;

impl vibevalley_media::voice::VoiceAudioHost for CoreAudioVoiceHost {
    fn reserve_output(&self) -> Result<vibevalley_media::voice::AudioLease, String> {
        reserve_output().map(|l| Box::new(l) as vibevalley_media::voice::AudioLease)
    }

    fn reserve_capture(&self) -> Result<vibevalley_media::voice::AudioLease, String> {
        reserve_capture().map(|l| Box::new(l) as vibevalley_media::voice::AudioLease)
    }

    fn reserve_for_call(&self) -> Result<vibevalley_media::voice::AudioLease, String> {
        reserve_for_call().map(|l| Box::new(l) as vibevalley_media::voice::AudioLease)
    }

    fn output_reserved(&self) -> bool {
        output_reserved()
    }

    fn capture_reserved(&self) -> bool {
        capture_reserved()
    }

    fn start_pcm(&self, format: PcmFormat) -> Result<(), String> {
        start_pcm(format)
    }

    fn append_bytes(&self, bytes: &[u8]) -> Result<(), String> {
        append_bytes(bytes)
    }

    fn queued_seconds(&self) -> f64 {
        state().queued_seconds
    }

    fn completed_frames(&self) -> u64 {
        completed_frames()
    }

    fn stop_output(&self) {
        stop();
    }

    fn capture_start(&self) -> Result<(), String> {
        capture_start()
    }

    fn capture_read(&self) -> Result<Vec<u8>, String> {
        capture_read()
    }

    fn capture_stop(&self) {
        capture_stop();
    }
}

pub fn install_voice_audio_host() {
    vibevalley_media::voice::install_audio_host(Arc::new(CoreAudioVoiceHost));
}

pub(super) fn position(seconds: f64) -> Result<f64, String> {
    if seconds.is_finite() && seconds >= 0.0 {
        Ok(seconds)
    } else {
        Err("audio position must be finite and non-negative".into())
    }
}

pub fn play(path: &Path, seconds: f64) -> Result<(), String> {
    let seconds = position(seconds)?;
    if !path.is_absolute() || !path.is_file() {
        return Err("audio requires an absolute path to a regular file".into());
    }
    audio_ffi::play_file(path, seconds)
}

pub fn state() -> Playback {
    let (playing, queued_seconds) = audio_ffi::playback_state();
    Playback { playing, queued_seconds }
}

pub fn stop() {
    audio_ffi::stop();
}

pub fn start_pcm(format: PcmFormat) -> Result<(), String> {
    format.validate()?;
    audio_ffi::pcm_start(format.sample_rate, format.channels)
}

pub fn append_bytes(bytes: &[u8]) -> Result<(), String> {
    audio_ffi::pcm_append(bytes)
}

pub fn completed_frames() -> u64 {
    audio_ffi::pcm_completed_frames()
}

pub fn capture_start() -> Result<(), String> {
    audio_ffi::capture_start()
}

pub fn capture_read() -> Result<Vec<u8>, String> {
    let mut bytes = vec![0; 640 * 10];
    let read = audio_ffi::capture_read(&mut bytes);
    if read < 0 {
        return Err("microphone audio overflowed or its format changed".into());
    }
    bytes.truncate(read as usize);
    Ok(bytes)
}

pub fn capture_stop() {
    audio_ffi::capture_stop();
}

/// Plays a named synthesized UI sound from the in-memory WAV cache without disk I/O.
pub fn play_sound(name: SoundName) -> Result<(), String> {
    let bytes = cached_sound_wav(name);
    audio_ffi::play_data(&bytes)
}

pub(super) fn cached_sound_wav(name: SoundName) -> Arc<[u8]> {
    static CACHE: OnceLock<Mutex<HashMap<SoundName, Arc<[u8]>>>> = OnceLock::new();
    let cache = CACHE.get_or_init(|| Mutex::new(HashMap::new()));
    if let Some(existing) = cache.lock().get(&name).cloned() {
        return existing;
    }
    let seed = (name as u32 + 1).wrapping_mul(2_654_435_761);
    let wav: Arc<[u8]> = v_audio::synth::render_wav(to_ui_sound(name), seed).into();
    let mut guard = cache.lock();
    guard.entry(name).or_insert_with(|| wav.clone()).clone()
}
