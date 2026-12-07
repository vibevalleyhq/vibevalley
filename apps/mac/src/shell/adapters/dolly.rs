//! macOS [`DollyHost`] implementation wiring [`v_gpui::dolly`] to `platform::env`,
//! `platform::perf`, and `platform::preview_audio`.

use std::path::PathBuf;
use std::sync::Arc;

use serde_json::Value;
use v_gpui::dolly::{DollyHost, PreviewAudioPlayer};

pub(super) struct MacDollyHost;

impl DollyHost for MacDollyHost {
    fn videos_root(&self) -> PathBuf {
        crate::platform::env::videos_root()
    }

    fn perf_snapshot(&self) -> Value {
        crate::platform::perf::snapshot()
    }

    fn create_preview_audio(&self) -> Arc<dyn PreviewAudioPlayer> {
        Arc::new(crate::platform::preview_audio::PreviewAudio::new())
    }
}
