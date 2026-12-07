use std::collections::HashMap;
use std::fmt;
use std::path::Path;
use std::sync::{Arc, OnceLock};

use v_core::sync::Mutex;
use vibevalley_media::voice::AudioDeviceError;

use crate::platform::audio_ffi::{self, AudioFfiError};

pub use vibevalley_protocol::HostSoundName as SoundName;

#[derive(Debug)]
pub enum AudioError {
    WorkerStopped,
    CaptureAlreadyActive,
    OutputReservedByCall,
    InvalidPosition,
    InvalidFilePath,
    CaptureOverflow,
    Device(AudioDeviceError),
    Ffi(AudioFfiError),
}

impl fmt::Display for AudioError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::WorkerStopped => f.write_str("audio worker stopped"),
            Self::CaptureAlreadyActive => f.write_str("microphone capture is already active"),
            Self::OutputReservedByCall => f.write_str("audio is already reserved by a call"),
            Self::InvalidPosition => f.write_str("audio position must be finite and non-negative"),
            Self::InvalidFilePath => f.write_str("audio requires an absolute path to a regular file"),
            Self::CaptureOverflow => f.write_str("microphone audio overflowed or its format changed"),
            Self::Device(err) => write!(f, "{err}"),
            Self::Ffi(err) => write!(f, "{err}"),
        }
    }
}

impl std::error::Error for AudioError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Device(err) => Some(err),
            Self::Ffi(err) => Some(err),
            _ => None,
        }
    }
}

impl From<AudioDeviceError> for AudioError {
    fn from(err: AudioDeviceError) -> Self {
        Self::Device(err)
    }
}

impl From<AudioFfiError> for AudioError {
    fn from(err: AudioFfiError) -> Self {
        Self::Ffi(err)
    }
}

impl From<AudioError> for AudioDeviceError {
    fn from(err: AudioError) -> Self {
        match err {
            AudioError::Device(inner) => inner,
            other => AudioDeviceError::device(other.to_string()),
        }
    }
}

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

fn flush_worker() -> Result<(), AudioError> {
    let (sent, received) = std::sync::mpsc::sync_channel(1);
    worker()
        .send(Box::new(move || {
            let _ = sent.send(());
        }))
        .map_err(|_| AudioError::WorkerStopped)?;
    received.recv().map_err(|_| AudioError::WorkerStopped)?;
    Ok(())
}

pub fn reserve_capture() -> Result<CaptureAudio, AudioError> {
    use std::sync::atomic::Ordering;
    if CAPTURE_RESERVED.swap(true, Ordering::AcqRel) {
        return Err(AudioError::CaptureAlreadyActive);
    }
    Ok(CaptureAudio)
}

pub fn reserve_output() -> Result<OutputAudio, AudioError> {
    use std::sync::atomic::Ordering;
    if OUTPUT_RESERVED.swap(true, Ordering::AcqRel) {
        return Err(AudioError::OutputReservedByCall);
    }
    let lease = OutputAudio;
    flush_worker()?;
    Ok(lease)
}

pub fn reserve_for_call() -> Result<CallAudio, AudioError> {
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

pub fn dispatch<O: vibevalley_protocol::Op>(reply: crate::platform::host::types::Replier, run: impl FnOnce() -> Result<O::Result, AudioError> + Send + 'static)
where
    O::Result: 'static,
{
    use vibevalley_server::gateway::bridge::{BizCode, Envelope, refusal};
    let answer = reply.clone();
    if worker()
        .try_send(Box::new(move || {
            let envelope = if OUTPUT_RESERVED.load(std::sync::atomic::Ordering::Acquire) {
                refusal(BizCode::InvalidInput, "audio is reserved by the voice call")
            } else {
                match run() {
                    Ok(value) => Envelope::answer::<O>(value),
                    Err(error) => refusal(BizCode::InvalidInput, error.to_string()),
                }
            };
            answer.send(envelope);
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
    fn reserve_output(&self) -> Result<vibevalley_media::voice::AudioLease, AudioDeviceError> {
        reserve_output().map(|l| Box::new(l) as vibevalley_media::voice::AudioLease).map_err(Into::into)
    }

    fn reserve_capture(&self) -> Result<vibevalley_media::voice::AudioLease, AudioDeviceError> {
        reserve_capture()
            .map(|l| Box::new(l) as vibevalley_media::voice::AudioLease)
            .map_err(Into::into)
    }

    fn reserve_for_call(&self) -> Result<vibevalley_media::voice::AudioLease, AudioDeviceError> {
        reserve_for_call()
            .map(|l| Box::new(l) as vibevalley_media::voice::AudioLease)
            .map_err(Into::into)
    }

    fn output_reserved(&self) -> bool {
        output_reserved()
    }

    fn capture_reserved(&self) -> bool {
        capture_reserved()
    }

    fn start_pcm(&self, format: PcmFormat) -> Result<(), AudioDeviceError> {
        start_pcm(format).map_err(Into::into)
    }

    fn start_call_duplex(&self, format: PcmFormat) -> Result<(), AudioDeviceError> {
        start_call_duplex(format).map_err(Into::into)
    }

    fn append_bytes(&self, bytes: &[u8]) -> Result<(), AudioDeviceError> {
        append_bytes(bytes).map_err(Into::into)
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

    fn capture_start(&self) -> Result<(), AudioDeviceError> {
        capture_start().map_err(Into::into)
    }

    fn capture_read(&self) -> Result<Vec<u8>, AudioDeviceError> {
        capture_read().map_err(Into::into)
    }

    fn capture_stop(&self) {
        capture_stop();
    }
}

pub fn install_voice_audio_host() {
    vibevalley_media::voice::install_audio_host(Arc::new(CoreAudioVoiceHost));
}

pub(super) fn position(seconds: f64) -> Result<f64, AudioError> {
    if seconds.is_finite() && seconds >= 0.0 {
        Ok(seconds)
    } else {
        Err(AudioError::InvalidPosition)
    }
}

pub fn play(path: &Path, seconds: f64) -> Result<(), AudioError> {
    let seconds = position(seconds)?;
    if !path.is_absolute() || !path.is_file() {
        return Err(AudioError::InvalidFilePath);
    }
    audio_ffi::play_file(path, seconds)?;
    Ok(())
}

pub fn state() -> Playback {
    let (playing, queued_seconds) = audio_ffi::playback_state();
    Playback { playing, queued_seconds }
}

pub fn stop() {
    audio_ffi::stop();
}

pub fn start_pcm(format: PcmFormat) -> Result<(), AudioError> {
    format.validate()?;
    audio_ffi::pcm_start(format.sample_rate, format.channels)?;
    Ok(())
}

pub fn start_call_duplex(format: PcmFormat) -> Result<(), AudioError> {
    format.validate()?;
    audio_ffi::call_audio_start(format.sample_rate, format.channels)?;
    Ok(())
}

pub fn append_bytes(bytes: &[u8]) -> Result<(), AudioError> {
    audio_ffi::pcm_append(bytes)?;
    Ok(())
}

pub fn completed_frames() -> u64 {
    audio_ffi::pcm_completed_frames()
}

pub fn capture_start() -> Result<(), AudioError> {
    audio_ffi::capture_start()?;
    Ok(())
}

pub fn capture_read() -> Result<Vec<u8>, AudioError> {
    let mut bytes = vec![0; 640 * 10];
    let read = audio_ffi::capture_read(&mut bytes);
    if read < 0 {
        return Err(AudioError::CaptureOverflow);
    }
    bytes.truncate(read as usize);
    Ok(bytes)
}

pub fn capture_stop() {
    audio_ffi::capture_stop();
}

/// Plays a named synthesized UI sound from the in-memory WAV cache without disk I/O.
pub fn play_sound(name: SoundName) -> Result<(), AudioError> {
    let bytes = cached_sound_wav(name);
    audio_ffi::play_data(&bytes)?;
    Ok(())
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
