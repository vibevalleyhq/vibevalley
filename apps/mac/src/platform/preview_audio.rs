use std::{
    ffi::{c_char, c_int, c_void},
    fmt,
    path::{Path, PathBuf},
    sync::OnceLock,
};

#[derive(Debug)]
pub enum PreviewAudioError {
    FrameworkLoadFailed,
    ClassUnavailable,
    NonUtf8Path(PathBuf),
    InitFailed { path: PathBuf, detail: String },
    PrepareFailed(PathBuf),
}

impl fmt::Display for PreviewAudioError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::FrameworkLoadFailed => f.write_str("failed to load AVFoundation.framework"),
            Self::ClassUnavailable => f.write_str("AVAudioPlayer Objective-C class unavailable"),
            Self::NonUtf8Path(path) => write!(f, "non-UTF-8 audio path: {}", path.display()),
            Self::InitFailed { path, detail } => write!(f, "AVAudioPlayer init failed for {}: {detail}", path.display()),
            Self::PrepareFailed(path) => write!(f, "AVAudioPlayer could not prepare audio output for {}", path.display()),
        }
    }
}

impl std::error::Error for PreviewAudioError {}
use v_core::sync::Mutex;

use objc2::{
    msg_send,
    rc::{Allocated, Retained, autoreleasepool},
    runtime::{AnyClass, AnyObject},
};
use objc2_foundation::{NSError, NSString, NSURL};

const AVFOUNDATION_PATH: &[u8] = b"/System/Library/Frameworks/AVFoundation.framework/AVFoundation\0";
const RTLD_LAZY: c_int = 0x1;

unsafe extern "C" {
    fn dlopen(filename: *const c_char, flags: c_int) -> *mut c_void;
}

static AVFOUNDATION_LOADED: OnceLock<bool> = OnceLock::new();

fn ensure_avfoundation_loaded() -> bool {
    *AVFOUNDATION_LOADED.get_or_init(|| {
        // SAFETY: `AVFOUNDATION_PATH` is a static NUL-terminated ASCII path; system framework handles stay loaded.
        let handle = unsafe { dlopen(AVFOUNDATION_PATH.as_ptr().cast::<c_char>(), RTLD_LAZY) };
        !handle.is_null() || AnyClass::get(c"AVAudioPlayer").is_some()
    })
}

struct PlayerHandle(Retained<AnyObject>);

// SAFETY: `PlayerHandle` is exclusively accessed while holding `PreviewAudio::state` (`Mutex<AudioState>`).
unsafe impl Send for PlayerHandle {}

struct AudioState {
    player: Option<PlayerHandle>,
    muted: bool,
}

/// Thread-safe `AVAudioPlayer` wrapper loaded dynamically from `AVFoundation.framework`.
/// Safely no-ops when unprepared or when no audio output device is present.
pub struct PreviewAudio {
    state: Mutex<AudioState>,
}

impl Default for PreviewAudio {
    fn default() -> Self {
        Self::new()
    }
}

impl PreviewAudio {
    pub fn new() -> Self {
        Self {
            state: Mutex::new(AudioState { player: None, muted: false }),
        }
    }

    /// Loads `wav_path` into a fresh `AVAudioPlayer` and prepares audio buffers for playback.
    pub fn prepare(&self, wav_path: &Path) -> Result<(), PreviewAudioError> {
        if !ensure_avfoundation_loaded() {
            return Err(PreviewAudioError::FrameworkLoadFailed);
        }
        let Some(cls) = AnyClass::get(c"AVAudioPlayer") else {
            return Err(PreviewAudioError::ClassUnavailable);
        };
        let path_str = wav_path.to_str().ok_or_else(|| PreviewAudioError::NonUtf8Path(wav_path.to_path_buf()))?;

        let (muted, old_player) = {
            let mut guard = self.state.lock();
            (guard.muted, guard.player.take())
        };
        if let Some(prev) = old_player {
            // SAFETY: `prev.0` is a valid `AVAudioPlayer` instance protected by serialization above.
            unsafe {
                let _: () = msg_send![&*prev.0, stop];
            }
        }

        let player = autoreleasepool(|_| -> Result<Retained<AnyObject>, PreviewAudioError> {
            let ns_path = NSString::from_str(path_str);
            let url = NSURL::fileURLWithPath(&ns_path);

            // SAFETY: `cls` is `AVAudioPlayer`; `alloc` returns `Allocated<AnyObject>`, consumed by `initWithContentsOfURL:error:`.
            let alloc: Allocated<AnyObject> = unsafe { msg_send![cls, alloc] };
            let init_result: Result<Retained<AnyObject>, Retained<NSError>> = unsafe { msg_send![alloc, initWithContentsOfURL: &*url, error: _] };
            let player = init_result.map_err(|err| PreviewAudioError::InitFailed {
                path: wav_path.to_path_buf(),
                detail: err.localizedDescription().to_string(),
            })?;

            let volume: f32 = if muted { 0.0 } else { 1.0 };
            // SAFETY: `player` is a live `AVAudioPlayer`; `setVolume:` takes C `float` (`f32`) and `prepareToPlay` returns `BOOL`.
            let prepared: bool = unsafe {
                let _: () = msg_send![&*player, setVolume: volume];
                msg_send![&*player, prepareToPlay]
            };
            if !prepared {
                return Err(PreviewAudioError::PrepareFailed(wav_path.to_path_buf()));
            }
            Ok(player)
        })?;

        let mut guard = self.state.lock();
        let volume: f32 = if guard.muted { 0.0 } else { 1.0 };
        // SAFETY: Apply any mute change made while `prepare` was constructing the player.
        unsafe {
            let _: () = msg_send![&*player, setVolume: volume];
        }
        guard.player = Some(PlayerHandle(player));
        Ok(())
    }

    /// Starts or seeks playback to `at_seconds`. No-ops if unprepared or past duration.
    pub fn play(&self, at_seconds: f64) {
        let guard = self.state.lock();
        let Some(ref handle) = guard.player else {
            return;
        };
        autoreleasepool(|_| {
            // SAFETY: `handle.0` is an `AVAudioPlayer`; `duration` is `f64`, `setCurrentTime:` takes `f64`, `setVolume:` takes `f32`.
            unsafe {
                let duration: f64 = msg_send![&*handle.0, duration];
                if !at_seconds.is_finite() || at_seconds < 0.0 || (duration > 0.0 && at_seconds >= duration) {
                    let _: () = msg_send![&*handle.0, pause];
                    return;
                }
                let volume: f32 = if guard.muted { 0.0 } else { 1.0 };
                let _: () = msg_send![&*handle.0, setVolume: volume];
                let _: () = msg_send![&*handle.0, setCurrentTime: at_seconds];
                let _: bool = msg_send![&*handle.0, play];
            }
        });
    }

    pub fn pause(&self) {
        let guard = self.state.lock();
        let Some(ref handle) = guard.player else {
            return;
        };
        // SAFETY: `handle.0` is an `AVAudioPlayer`.
        unsafe {
            let _: () = msg_send![&*handle.0, pause];
        }
    }

    pub fn set_muted(&self, muted: bool) {
        let mut guard = self.state.lock();
        guard.muted = muted;
        if let Some(ref handle) = guard.player {
            let volume: f32 = if muted { 0.0 } else { 1.0 };
            // SAFETY: `handle.0` is an `AVAudioPlayer`; `setVolume:` expects `f32`.
            unsafe {
                let _: () = msg_send![&*handle.0, setVolume: volume];
            }
        }
    }

    pub fn is_muted(&self) -> bool {
        self.state.lock().muted
    }

    #[cfg(test)]
    pub fn is_playing(&self) -> bool {
        let guard = self.state.lock();
        let Some(ref handle) = guard.player else {
            return false;
        };
        // SAFETY: `handle.0` is an `AVAudioPlayer`; `isPlaying` returns `BOOL`.
        unsafe { msg_send![&*handle.0, isPlaying] }
    }

    /// Current audio playback position in seconds while actively playing, or `None` when stopped/unprepared.
    pub fn position(&self) -> Option<f64> {
        let guard = self.state.lock();
        let handle = guard.player.as_ref()?;
        // SAFETY: `handle.0` is an `AVAudioPlayer`; `isPlaying` returns `BOOL`, `currentTime` returns `f64`.
        unsafe {
            let playing: bool = msg_send![&*handle.0, isPlaying];
            if !playing {
                return None;
            }
            let pos: f64 = msg_send![&*handle.0, currentTime];
            Some(pos)
        }
    }

    pub fn stop(&self) {
        let guard = self.state.lock();
        if let Some(ref handle) = guard.player {
            // SAFETY: `handle.0` is an `AVAudioPlayer`.
            unsafe {
                let _: () = msg_send![&*handle.0, stop];
            }
        }
    }
}

impl v_gpui::dolly::PreviewAudioPlayer for PreviewAudio {
    fn prepare(&self, wav_path: &Path) -> Result<(), v_gpui::dolly::DollySurfaceError> {
        PreviewAudio::prepare(self, wav_path).map_err(|err| v_gpui::dolly::DollySurfaceError::Audio(err.to_string()))
    }

    fn play(&self, at_seconds: f64) {
        PreviewAudio::play(self, at_seconds)
    }

    fn pause(&self) {
        PreviewAudio::pause(self)
    }

    fn stop(&self) {
        PreviewAudio::stop(self)
    }

    fn set_muted(&self, muted: bool) {
        PreviewAudio::set_muted(self, muted)
    }

    fn is_muted(&self) -> bool {
        PreviewAudio::is_muted(self)
    }

    fn position(&self) -> Option<f64> {
        PreviewAudio::position(self)
    }
}

impl Drop for PreviewAudio {
    fn drop(&mut self) {
        let mut guard = self.state.lock();
        if let Some(handle) = guard.player.take() {
            // SAFETY: Stop playback before releasing `Retained<AnyObject>`.
            unsafe {
                let _: () = msg_send![&*handle.0, stop];
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::fs;
    use std::time::{SystemTime, UNIX_EPOCH};

    fn write_silent_wav(path: &Path) {
        let sample_rate: u32 = 48_000;
        let channels: u16 = 1;
        let bits_per_sample: u16 = 16;
        let num_samples: u32 = 4_800; // 100 ms
        let data_bytes = num_samples * u32::from(channels) * u32::from(bits_per_sample / 8);
        let byte_rate = sample_rate * u32::from(channels) * u32::from(bits_per_sample / 8);
        let block_align = channels * (bits_per_sample / 8);
        let riff_size = 36 + data_bytes;

        let mut wav = Vec::with_capacity((44 + data_bytes) as usize);
        wav.extend_from_slice(b"RIFF");
        wav.extend_from_slice(&riff_size.to_le_bytes());
        wav.extend_from_slice(b"WAVE");
        wav.extend_from_slice(b"fmt ");
        wav.extend_from_slice(&16u32.to_le_bytes());
        wav.extend_from_slice(&1u16.to_le_bytes()); // PCM
        wav.extend_from_slice(&channels.to_le_bytes());
        wav.extend_from_slice(&sample_rate.to_le_bytes());
        wav.extend_from_slice(&byte_rate.to_le_bytes());
        wav.extend_from_slice(&block_align.to_le_bytes());
        wav.extend_from_slice(&bits_per_sample.to_le_bytes());
        wav.extend_from_slice(b"data");
        wav.extend_from_slice(&data_bytes.to_le_bytes());
        wav.resize(44 + data_bytes as usize, 0);
        fs::write(path, wav).unwrap();
    }

    #[test]
    fn safe_construction_mute_and_stop_when_unprepared() {
        let audio = PreviewAudio::new();
        assert!(!audio.is_playing());
        assert!(!audio.is_muted());
        assert_eq!(audio.position(), None);

        audio.set_muted(true);
        assert!(audio.is_muted());
        audio.play(0.0);
        assert!(!audio.is_playing());
        audio.pause();
        audio.stop();
        assert_eq!(audio.position(), None);

        audio.set_muted(false);
        assert!(!audio.is_muted());

        let err = audio
            .prepare(Path::new("/nonexistent/dolly-core-rs-missing.wav"))
            .expect_err("missing wav file must fail prepare cleanly");
        assert!(!err.to_string().is_empty());
        assert!(!audio.is_playing());
    }

    #[test]
    fn prepares_and_stops_valid_wav_safely() {
        let nanos = SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_nanos();
        let wav_path = std::env::temp_dir().join(format!("dolly-core-rs-audio-{}-{nanos}.wav", std::process::id()));
        write_silent_wav(&wav_path);

        let audio = PreviewAudio::new();
        audio.set_muted(true);
        // On systems without an active audio output device, prepareToPlay may return an error;
        // either way, construction/stop/muted state must remain consistent and never panic.
        if audio.prepare(&wav_path).is_ok() {
            audio.play(0.01);
            audio.pause();
            audio.stop();
        }
        assert!(audio.is_muted());
        assert!(!audio.is_playing());
        assert_eq!(audio.position(), None);

        drop(audio);
        let _ = fs::remove_file(&wav_path);
    }
}
