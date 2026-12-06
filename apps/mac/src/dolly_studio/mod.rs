//! Full Dolly Studio native GPUI subsystem integrated into VibeValley's `/video` workbench.
//!
//! Provides all 4 native GPUI components (`DollyViewport`, `DollyTimeline`, `DollyScrubCard`,
//! `DollyMiniWave`), the async 60fps `PlaybackEngine` with `PreviewAudio` sync and lookahead
//! `PrefetchBuffer`, and `dolly.*` RPC handlers over VibeValley's workbench `HostChannel`.

pub mod audio;
pub mod host_api;
pub mod media;
pub mod playback;
pub mod timeline;
pub mod viewport;

use std::path::{Path, PathBuf};
use std::rc::Rc;
use std::sync::Arc;

use gpui::{App, Entity};
use nsh_engine::HostChannel;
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

struct LoadedEngine {
    backend: Arc<DollyEngine>,
    playback: Arc<PlaybackEngine>,
}

/// Lazily-booted Dolly Studio runtime shared across the 4 native GPUI components and `dolly.*` RPCs.
pub struct DollyStudioRuntime {
    pub viewport: Arc<Mutex<ViewportState>>,
    pub timeline: Arc<Mutex<TimelineData>>,
    pub mini_waves: Arc<Mutex<MiniWaveStore>>,
    host: HostChannel,
    loaded: Mutex<Option<LoadedEngine>>,
}

impl DollyStudioRuntime {
    pub fn new(host: HostChannel) -> Self {
        Self {
            viewport: Arc::new(Mutex::new(ViewportState::default())),
            timeline: Arc::new(Mutex::new(TimelineData::default())),
            mini_waves: Arc::new(Mutex::new(MiniWaveStore::default())),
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

    pub fn ensure_engine(&self, hint_project: Option<&Path>) -> Result<(Arc<DollyEngine>, Arc<PlaybackEngine>), String> {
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
        let playback = Arc::new(PlaybackEngine::new(
            Arc::clone(&backend),
            Arc::clone(&self.viewport),
            Arc::clone(&self.timeline),
            Arc::clone(&self.mini_waves),
            self.host.clone(),
        ));
        *guard = Some(LoadedEngine {
            backend: Arc::clone(&backend),
            playback: Arc::clone(&playback),
        });
        Ok((backend, playback))
    }
}

/// Registers all 4 Dolly Studio native GPUI components and installs `dolly.*` RPC handlers on `workbench`.
pub fn register_dolly_studio(workbench: &Entity<crate::hosted::HostedView>, cx: &App) {
    let host = workbench.read(cx).host_channel(cx);
    let runtime = Arc::new(DollyStudioRuntime::new(host.clone()));
    host_api::install_dolly_host_handlers(&host, Arc::clone(&runtime));

    let vp_state = Arc::clone(&runtime.viewport);
    workbench.read(cx).register_component(
        DOLLY_VIEWPORT_COMPONENT,
        Rc::new(move |ctx| Box::new(DollyViewport::new(ctx, Arc::clone(&vp_state)))),
        cx,
    );

    let tl_state = Arc::clone(&runtime.timeline);
    workbench.read(cx).register_component(
        DOLLY_TIMELINE_COMPONENT,
        Rc::new(move |ctx| Box::new(DollyTimeline::new(ctx, Arc::clone(&tl_state)))),
        cx,
    );

    workbench
        .read(cx)
        .register_component(DOLLY_SCRUB_CARD_COMPONENT, Rc::new(|ctx| Box::new(DollyScrubCard::new(ctx))), cx);

    let mw_state = Arc::clone(&runtime.mini_waves);
    workbench.read(cx).register_component(
        DOLLY_MINI_WAVE_COMPONENT,
        Rc::new(move |ctx| Box::new(DollyMiniWave::new(ctx, Arc::clone(&mw_state)))),
        cx,
    );
}
