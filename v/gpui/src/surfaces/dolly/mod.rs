//! Full Dolly Studio native GPUI subsystem.
//!
//! Provides all 4 native GPUI components (`DollyViewport`, `DollyTimeline`, `DollyScrubCard`,
//! `DollyMiniWave`), the async 60fps `PlaybackEngine` with host-injected `PreviewAudioPlayer`
//! sync and lookahead `PrefetchBuffer`, and `dolly.*` RPC handlers over an `nsh` `HostChannel`.

pub mod error;
pub mod host_api;
pub mod media;
pub mod playback;
pub mod timeline;
pub mod viewport;

pub use error::DollySurfaceError;

use std::path::{Path, PathBuf};
use std::rc::Rc;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use nsh_engine::HostChannel;
use nsh_platform_gpui::AppView;
use serde_json::{Value, json};
use v_core::sync::Mutex;
use v_dolly::engine::DollyEngine;

use media::{DollyMiniWave, DollyScrubCard, MiniWaveStore};
use playback::PlaybackEngine;
use timeline::{DollyTimeline, TimelineData};
use viewport::{DollyViewport, ViewportState};

pub const DOLLY_VIEWPORT_COMPONENT: &str = "vv.dolly-viewport";
pub const DOLLY_TIMELINE_COMPONENT: &str = "vv.dolly-timeline";
pub const DOLLY_SCRUB_CARD_COMPONENT: &str = "vv.dolly-scrub-card";
pub const DOLLY_MINI_WAVE_COMPONENT: &str = "vv.dolly-mini-wave";

/// Platform-supplied preview audio player synced with [`PlaybackEngine`].
pub trait PreviewAudioPlayer: Send + Sync {
    fn prepare(&self, wav_path: &Path) -> Result<(), DollySurfaceError>;
    fn play(&self, at_seconds: f64);
    fn pause(&self);
    fn stop(&self);
    fn set_muted(&self, muted: bool);
    fn is_muted(&self) -> bool;
    fn position(&self) -> Option<f64>;
}

/// Fallback silent audio player for hosts without native preview audio.
#[derive(Default)]
pub struct NoopPreviewAudio {
    muted: AtomicBool,
}

impl PreviewAudioPlayer for NoopPreviewAudio {
    fn prepare(&self, _wav_path: &Path) -> Result<(), DollySurfaceError> {
        Ok(())
    }

    fn play(&self, _at_seconds: f64) {}
    fn pause(&self) {}
    fn stop(&self) {}

    fn set_muted(&self, muted: bool) {
        self.muted.store(muted, Ordering::Relaxed);
    }

    fn is_muted(&self) -> bool {
        self.muted.load(Ordering::Relaxed)
    }

    fn position(&self) -> Option<f64> {
        None
    }
}

/// Host environment hooks injected by the desktop application (`apps/mac`, etc.).
pub trait DollyHost: Send + Sync {
    /// Directory storing standalone local Dolly projects and studio preferences.
    fn videos_root(&self) -> PathBuf;

    /// Returns a performance snapshot payload for `dolly.perfSnapshot`.
    fn perf_snapshot(&self) -> Value {
        json!({})
    }

    /// Creates a platform preview audio player instance for [`PlaybackEngine`].
    fn create_preview_audio(&self) -> Arc<dyn PreviewAudioPlayer> {
        Arc::new(NoopPreviewAudio::default())
    }
}

struct LoadedEngine {
    backend: Arc<DollyEngine>,
    playback: Arc<PlaybackEngine>,
}

/// Lazily-booted Dolly Studio runtime shared across the 4 native GPUI components and `dolly.*` RPCs.
pub struct DollyStudioRuntime {
    pub viewport: Arc<Mutex<ViewportState>>,
    pub timeline: Arc<Mutex<TimelineData>>,
    pub mini_waves: Arc<Mutex<MiniWaveStore>>,
    pub dolly_host: Arc<dyn DollyHost>,
    host: HostChannel,
    loaded: Mutex<Option<LoadedEngine>>,
}

impl DollyStudioRuntime {
    pub fn new(host: HostChannel, dolly_host: Arc<dyn DollyHost>) -> Self {
        Self {
            viewport: Arc::new(Mutex::new(ViewportState::default())),
            timeline: Arc::new(Mutex::new(TimelineData::default())),
            mini_waves: Arc::new(Mutex::new(MiniWaveStore::default())),
            dolly_host,
            host,
            loaded: Mutex::new(None),
        }
    }

    pub fn repo_root(&self) -> Option<PathBuf> {
        if let Some(loaded) = self.loaded.lock().as_ref() {
            return Some(loaded.backend.repo_root.clone());
        }
        v_dolly::engine::find_dolly_repo_root(None)
    }

    pub fn ensure_engine(&self, hint_project: Option<&Path>) -> Result<(Arc<DollyEngine>, Arc<PlaybackEngine>), DollySurfaceError> {
        {
            let guard = self.loaded.lock();
            if let Some(loaded) = guard.as_ref() {
                return Ok((Arc::clone(&loaded.backend), Arc::clone(&loaded.playback)));
            }
        }
        let backend = v_dolly::engine::shared_dolly_engine(hint_project)?;
        let mut guard = self.loaded.lock();
        if let Some(loaded) = guard.as_ref() {
            return Ok((Arc::clone(&loaded.backend), Arc::clone(&loaded.playback)));
        }
        let audio = self.dolly_host.create_preview_audio();
        let playback = Arc::new(PlaybackEngine::new(
            Arc::clone(&backend),
            Arc::clone(&self.viewport),
            Arc::clone(&self.timeline),
            Arc::clone(&self.mini_waves),
            audio,
            self.host.clone(),
        ));
        *guard = Some(LoadedEngine {
            backend: Arc::clone(&backend),
            playback: Arc::clone(&playback),
        });
        Ok((backend, playback))
    }
}

/// Registers all 4 Dolly Studio native GPUI components and installs `dolly.*` RPC handlers on `app_view`.
pub fn register_dolly_studio(app_view: &AppView, dolly_host: Arc<dyn DollyHost>) {
    let host = app_view.host();
    let runtime = Arc::new(DollyStudioRuntime::new(host.clone(), dolly_host));
    host_api::install_dolly_host_handlers(&host, Arc::clone(&runtime));

    let vp_state = Arc::clone(&runtime.viewport);
    app_view.register_component(
        DOLLY_VIEWPORT_COMPONENT,
        Rc::new(move |ctx| Box::new(DollyViewport::new(ctx, Arc::clone(&vp_state)))),
    );

    let tl_state = Arc::clone(&runtime.timeline);
    app_view.register_component(
        DOLLY_TIMELINE_COMPONENT,
        Rc::new(move |ctx| Box::new(DollyTimeline::new(ctx, Arc::clone(&tl_state)))),
    );

    app_view.register_component(DOLLY_SCRUB_CARD_COMPONENT, Rc::new(|ctx| Box::new(DollyScrubCard::new(ctx))));

    let mw_state = Arc::clone(&runtime.mini_waves);
    app_view.register_component(
        DOLLY_MINI_WAVE_COMPONENT,
        Rc::new(move |ctx| Box::new(DollyMiniWave::new(ctx, Arc::clone(&mw_state)))),
    );
}
