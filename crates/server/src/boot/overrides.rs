//! Domain-level dependency injection overrides for tests and embedding hosts.

use std::sync::Arc;

use vibevalley_agent::ModelClient;
use vibevalley_kit::core::time::SharedClock;
use vibevalley_oar::Registry;

use crate::config::Config;
use crate::connector::Options as ConnectorOptions;
use crate::context::Fetch;
use crate::issue::Publisher;
use crate::log::SharedInvokeObserver;
use crate::orchestration::NotifyOptions;
use crate::voice::moss::{Realtime, Transcriber};

/// Domain-level test and embedding dependency-injection overrides supplied at
/// server composition time (via [`crate::app::create_app_with_overrides`]).
#[derive(Clone, Default)]
pub struct TestOverrides {
    /// Override runtime registry (tests inject `ScriptedRuntime` here).
    pub registry: Option<Arc<Registry>>,
    /// Shared offline model client for orchestrator and built-in workers.
    pub model_client: Option<Arc<dyn ModelClient>>,
    /// Explicit vendor + download fetchers overriding the network.
    pub media_network: Option<(Arc<dyn Fetch>, Arc<dyn Fetch>)>,
    /// Answers MOSS media/voice vendors offline (`crate::fake::moss::network()`).
    pub offline_media: bool,
    /// Optional RPC invoke observer override for telemetry tests.
    pub invoke_observer: Option<SharedInvokeObserver>,
    /// Optional wall clock override for domain timers/TTLs (`cron`, `remote`, `media`, `issue`, `game`).
    pub clock: Option<SharedClock>,
    pub publisher: Option<Arc<Publisher>>,
    pub connector: Option<ConnectorOptions>,
    pub connector_notify: Option<NotifyOptions>,
    pub voice_realtime: Option<Arc<dyn Realtime>>,
    pub voice_transcriber: Option<Arc<dyn Transcriber>>,
    /// Optional explicit [`crate::storage::StorageConfig`] overriding `StorageConfig::from_env`.
    pub storage: Option<crate::storage::StorageConfig>,
}

/// Compatibility alias for [`TestOverrides`].
pub type Overrides = TestOverrides;

impl TestOverrides {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn with_registry(mut self, registry: Arc<Registry>) -> Self {
        self.registry = Some(registry);
        self
    }

    pub fn with_model_client(mut self, model_client: Arc<dyn ModelClient>) -> Self {
        self.model_client = Some(model_client);
        self
    }

    pub fn with_media_network(mut self, http: Arc<dyn Fetch>, download: Arc<dyn Fetch>) -> Self {
        self.media_network = Some((http, download));
        self
    }

    pub fn offline_media(mut self) -> Self {
        self.offline_media = true;
        self
    }

    pub fn with_invoke_observer(mut self, observer: SharedInvokeObserver) -> Self {
        self.invoke_observer = Some(observer);
        self
    }

    pub fn with_clock(mut self, clock: SharedClock) -> Self {
        self.clock = Some(clock);
        self
    }

    pub fn with_publisher(mut self, publisher: Arc<Publisher>) -> Self {
        self.publisher = Some(publisher);
        self
    }

    pub fn with_storage(mut self, storage: crate::storage::StorageConfig) -> Self {
        self.storage = Some(storage);
        self
    }

    pub fn with_connector(mut self, connector: ConnectorOptions) -> Self {
        self.connector = Some(connector);
        self
    }

    pub fn with_connector_notify(mut self, notify: NotifyOptions) -> Self {
        self.connector_notify = Some(notify);
        self
    }

    pub fn with_voice_realtime(mut self, realtime: Arc<dyn Realtime>) -> Self {
        self.voice_realtime = Some(realtime);
        self
    }

    pub fn with_voice_transcriber(mut self, transcriber: Arc<dyn Transcriber>) -> Self {
        self.voice_transcriber = Some(transcriber);
        self
    }
}

pub(crate) fn apply_env_overrides(config: &mut Config, overrides: &mut TestOverrides) {
    if overrides.registry.is_some() || overrides.model_client.is_some() || !vibevalley_env::env::var_flag("VIBEVALLEY_TEST_RUNTIMES") {
        return;
    }
    #[cfg(any(test, feature = "fake"))]
    crate::fake::runtime::configure(config, overrides, vibevalley_env::env::var_trimmed("VIBEVALLEY_TEST_MODEL_PORT").as_deref());
    #[cfg(not(any(test, feature = "fake")))]
    {
        let _ = config;
        tracing::warn!("VIBEVALLEY_TEST_RUNTIMES=1 ignored (built without `fake` feature)");
    }
}
