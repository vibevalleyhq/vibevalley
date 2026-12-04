//! The runtimes the profiles run on: what is installed, its models, and
//! what stops it taking work.
//!
//! VibeValley's runtime ids are kept on the wire; one that `vibevalley-oar`
//! registers as `acp:<id>` (opencode) is found under it. Runtimes the
//! registry has beyond VibeValley's list (for example `scripted` in tests)
//! are listed after them under their own ids.

use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::Duration;

use vibevalley_i18n::t;
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::sync::Mutex;
use vibevalley_machine::{MachineRegistry, MachineStatus as RtMachineStatus};
use vibevalley_oar::mcp_install::HostMcpTransport;
use vibevalley_oar::{HostMcpServer, Registry, Runtime};
use vibevalley_protocol::{
    Agent, AgentProblem, AgentProblemLevel, ApiError, BizCode, Installation, InstallationAvailable, InstallationChecking, InstallationNotFound,
    InstallationUnsupported, InventoryEntry, JsNumber, LOCAL_MACHINE_ID, McpHostId, McpServerEntry, McpServerTransportKind, Missing, ModelEntry, NoticeLevel,
    RuntimeInfo, RuntimeRef, RuntimeSettings, Via,
};

use super::preset::{
    Candidate, agent_problems, choose_agent, money_stop, preset_of, quota_of, runtime_ids, runtime_label, runtime_reports_model_efforts, session_options,
    support_of,
};
use super::profile::ProfileStore;
use vibevalley_core::error::refused as core_refused;
use vibevalley_kit::task::TaskGroup;

/// Narrow host port decoupling [`RuntimeFleet`] from `Context` and `LiveState`.
pub trait ProfileHost: Send + Sync + 'static {
    fn now(&self) -> i64;
    fn task(&self) -> &TaskGroup;
    fn publish_runtime(&self, at: i64, info: RuntimeInfo);
    fn publish_notice(&self, at: i64, level: NoticeLevel, message: String);
}

const PROBE_TIMEOUT: Duration = Duration::from_secs(10);
const PROBE_CONCURRENCY: usize = 4;

fn refused(text: String) -> ApiError {
    core_refused(BizCode::RuntimeRefused, text)
}

/// What a session on a profile is opened with (`Resolved`).
pub struct Resolved {
    pub runtime: Arc<dyn Runtime>,
    pub machine_id: String,
    pub is_local: bool,
    pub bin_path: String,
    pub model: String,
    pub effort: String,
    pub env: BTreeMap<String, String>,
}

/// A profile against what its runtime was last seen as.
pub struct Assessment {
    pub agent: Agent,
    pub info: Option<RuntimeInfo>,
    pub problems: Vec<AgentProblem>,
    pub blocking: Vec<AgentProblem>,
}

impl Assessment {
    pub fn usable(&self) -> bool {
        self.agent.enabled && self.blocking.is_empty()
    }
}

/// Why a runtime is probed. Background probes (boot, listing, the usage poll) must not start an
/// agent that could ask the user to sign in; explicit ones (a refresh, saved settings) may.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum ProbeIntent {
    Background,
    Explicit,
}

#[derive(Clone)]
struct Observation {
    info: RuntimeInfo,
    locale: String,
    read: u64,
}

/// Per-runtime CNY spend accumulated during the current local calendar day.
struct DailySpend {
    day: jiff::civil::Date,
    by_runtime: HashMap<String, f64>,
}

impl DailySpend {
    fn today() -> jiff::civil::Date {
        jiff::ZonedDateTime::now().date()
    }

    fn new() -> Self {
        Self {
            day: Self::today(),
            by_runtime: HashMap::new(),
        }
    }

    fn sync_day(&mut self) {
        let today = Self::today();
        if self.day != today {
            self.day = today;
            self.by_runtime.clear();
        }
    }

    fn add(&mut self, runtime: &str, cny: f64) -> f64 {
        self.sync_day();
        let key = runtime.strip_prefix("acp:").unwrap_or(runtime);
        let entry = self.by_runtime.entry(key.to_string()).or_insert(0.0);
        *entry += cny;
        *entry
    }

    fn get(&mut self, runtime: &str) -> Option<JsNumber> {
        self.sync_day();
        let key = runtime.strip_prefix("acp:").unwrap_or(runtime);
        self.by_runtime.get(key).copied().filter(|v| *v > 0.0).map(JsNumber::from)
    }
}

const HELD_OBSERVATION_CACHE_CAPACITY: std::num::NonZeroUsize = std::num::NonZeroUsize::new(128).expect("non-zero capacity");
const EGRESS_COUNTRY_TTL: Duration = Duration::from_secs(5 * 60);
#[cfg(not(test))]
const EGRESS_PROBE_TIMEOUT: Duration = Duration::from_secs(3);
#[cfg(not(test))]
const EGRESS_TRACE_URL: &str = "https://www.cloudflare.com/cdn-cgi/trace";

fn needs_overseas_quota_guard(runtime_id: &str) -> bool {
    let bare = runtime_id.strip_prefix("acp:").unwrap_or(runtime_id);
    matches!(bare, "antigravity" | "claude" | "codex" | "grok")
}

fn parse_trace_country(body: &str) -> Option<String> {
    body.lines()
        .find_map(|line| line.trim().strip_prefix("loc="))
        .map(str::trim)
        .filter(|cc| cc.len() == 2 && cc.bytes().all(|b| b.is_ascii_alphabetic()))
        .map(|cc| cc.to_ascii_uppercase())
}

fn is_restricted_quota_country(code: &str) -> bool {
    matches!(code.trim().to_ascii_uppercase().as_str(), "CN" | "HK" | "MO")
}

struct FleetState {
    held: vibevalley_kit::cache::LruCache<String, Observation>,
    spend: DailySpend,
    probing: HashSet<String>,
    egress_country: Option<(std::time::Instant, Option<String>)>,
}

/// Probed runtime fleet backing agent profiles across local and remote machines.
pub struct RuntimeFleet {
    registry: Arc<Registry>,
    machines: Arc<MachineRegistry>,
    profiles: Arc<ProfileStore>,
    host: Arc<dyn ProfileHost>,
    background: bool,
    state: Mutex<FleetState>,
    reads: AtomicU64,
    cancel: CancellationToken,
}

/// Runs an async OAR trait probe with a hard `PROBE_TIMEOUT` and immediate wakeup on `cancel`.
async fn probe_with_timeout<T>(cancel: &CancellationToken, fut: impl std::future::Future<Output = T>) -> Option<T> {
    if cancel.is_cancelled() {
        return None;
    }
    tokio::select! {
        biased;
        _ = cancel.cancelled() => None,
        res = vibevalley_kit::task::timeout(PROBE_TIMEOUT, fut) => res.ok(),
    }
}

/// A runtime's usage is read again this often, and this long after a
/// session on it reports.
const USAGE_EVERY: Duration = Duration::from_secs(5 * 60);
const USAGE_AFTER_RUN: Duration = Duration::from_secs(20);

fn format_stdio_target(command: &str, args: &[String]) -> String {
    if args.is_empty() {
        format!("stdio · {command}")
    } else {
        format!("stdio · {command} {}", args.join(" "))
    }
}

fn inventory_entry_from_host_mcp(server: HostMcpServer) -> InventoryEntry {
    let description = match &server.transport {
        HostMcpTransport::Stdio { command, args, .. } => format_stdio_target(command, args),
        HostMcpTransport::StreamableHttp { url, .. } => format!("streamableHttp · {url}"),
    };
    InventoryEntry {
        name: server.name,
        description,
        source: server.config_path.to_string_lossy().into_owned(),
        enabled: server.enabled,
    }
}

fn inventory_entry_from_mcp_entry(server: &McpServerEntry) -> InventoryEntry {
    let description = match server.transport {
        McpServerTransportKind::Stdio => format_stdio_target(server.command.as_deref().unwrap_or_default(), &server.args),
        McpServerTransportKind::StreamableHttp => format!("streamableHttp · {}", server.url.as_deref().unwrap_or_default()),
    };
    InventoryEntry {
        name: server.name.clone(),
        description,
        source: server.config_path.clone(),
        enabled: server.enabled,
    }
}

/// `fromOar`: oar's account usage as VibeValley shows it.
pub fn usage_from_oar(usage: vibevalley_oar::AccountUsage) -> vibevalley_protocol::AccountUsage {
    use vibevalley_protocol::{AccountUsage as U, AccountUsageLoginRequired, AccountUsageOk, AccountUsageUnavailable, UsageWindow};
    match usage {
        vibevalley_oar::AccountUsage::ReauthRequired { .. } => U::LoginRequired(AccountUsageLoginRequired {}),
        vibevalley_oar::AccountUsage::Unsupported { reason } => U::Unavailable(AccountUsageUnavailable {
            reason: if reason.is_empty() { t("server.runtime.noUsage", &[]) } else { reason },
        }),
        vibevalley_oar::AccountUsage::Available { plan, windows, .. } => U::Ok(AccountUsageOk {
            subscription: plan.filter(|p| !p.is_empty()),
            windows: windows
                .into_iter()
                .map(|w| UsageWindow {
                    label: w.label,
                    used_percent: ((w.used_ratio * 100.0).round()).into(),
                    resets_at: w.resets_at.and_then(|at| at.parse::<jiff::Timestamp>().ok()).map(|at| at.as_millisecond()),
                })
                .collect(),
        }),
    }
}

impl RuntimeFleet {
    /// The fleet over `registry`. With `background`, every runtime is
    /// probed now, off the caller's thread.
    pub fn new(registry: Arc<Registry>, profiles: Arc<ProfileStore>, host: Arc<dyn ProfileHost>, background: bool) -> Arc<RuntimeFleet> {
        let machines = Arc::new(MachineRegistry::with_local(registry.clone()));
        Self::new_with_machines(registry, machines, profiles, host, background)
    }

    /// The fleet backed by a shared `MachineRegistry` for local and remote dispatch.
    pub fn new_with_machines(
        registry: Arc<Registry>,
        machines: Arc<MachineRegistry>,
        profiles: Arc<ProfileStore>,
        host: Arc<dyn ProfileHost>,
        background: bool,
    ) -> Arc<RuntimeFleet> {
        let cancel = host.task().child_token();
        let fleet = Arc::new(RuntimeFleet {
            registry,
            machines,
            profiles,
            host,
            background,
            state: Mutex::new(FleetState {
                held: vibevalley_kit::cache::LruCache::new(HELD_OBSERVATION_CACHE_CAPACITY),
                spend: DailySpend::new(),
                probing: HashSet::new(),
                egress_country: None,
            }),
            reads: AtomicU64::new(0),
            cancel,
        });
        if background {
            let ids = fleet.ids();
            let startup_fleet = Arc::downgrade(&fleet);
            fleet.host.task().spawn_named("agent.fleet.probe_all", async move {
                let Some(fleet) = startup_fleet.upgrade() else { return };
                fleet.probe_all(ids).await;
            });
            let f = Arc::downgrade(&fleet);
            let cancel = fleet.cancel.clone();
            fleet.host.task().spawn_named("agent.fleet.usage_poll", async move {
                let mut tick = vibevalley_kit::task::Ticker::periodic_delayed(USAGE_EVERY).with_delay_behavior();
                loop {
                    tokio::select! {
                        biased;
                        _ = cancel.cancelled() => break,
                        _ = tick.tick() => {}
                    }
                    let Some(fleet) = f.upgrade() else { break };
                    fleet.refresh_all_usage().await;
                }
            });
        }
        fleet
    }

    /// Records CNY spend reported by a finished session and schedules usage refresh when `background`.
    pub fn on_session_reported(self: &Arc<Self>, runtime_id: &str, cny: Option<f64>) {
        if let Some(cny) = cny
            && cny.is_finite()
            && cny > 0.0
        {
            self.record_spend(runtime_id, cny);
        }
        if self.background {
            self.usage_soon(runtime_id);
        }
    }

    async fn probe_all(self: &Arc<Self>, ids: Vec<String>) {
        let mut targets = Vec::new();
        for id in ids {
            if !self.cancel.is_cancelled() && self.state.lock().probing.insert(id.clone()) {
                targets.push(id);
            }
        }
        if targets.is_empty() {
            return;
        }
        let fleet = self.clone();
        vibevalley_kit::task::map_bounded(PROBE_CONCURRENCY, targets, move |id| {
            let fleet = fleet.clone();
            async move {
                if !fleet.cancel.is_cancelled() {
                    fleet.lookup(&id, ProbeIntent::Background).await;
                }
                fleet.state.lock().probing.remove(&id);
            }
        })
        .await;
    }

    fn record_spend(&self, runtime: &str, cny: f64) {
        let key = runtime.strip_prefix("acp:").unwrap_or(runtime);
        let (hit, spent_today) = {
            let mut state = self.state.lock();
            state.spend.add(key, cny);
            let hit = state.held.get(key).cloned();
            let spent_today = state.spend.get(key);
            (hit, spent_today)
        };
        let updated = hit.map(|hit| {
            let settings = self.profiles.settings(key);
            Self::shown_with_spend(RuntimeInfo { settings, ..hit.info }, spent_today)
        });
        if let Some(info) = updated {
            self.host.publish_runtime(self.host.now(), info);
        }
    }

    /// `usageSoon`: the runtime's usage read again 20 s from now (several
    /// runs share one read).
    pub fn usage_soon(self: &Arc<Self>, id: &str) {
        let key = format!("usage:{id}");
        if self.cancel.is_cancelled() || !self.state.lock().probing.insert(key.clone()) {
            return;
        }
        let fleet = Arc::downgrade(self);
        let cancel = self.cancel.clone();
        let id = id.to_string();
        self.host.task().spawn_named("agent.fleet.usage_soon", async move {
            let completed = vibevalley_kit::core::sleep_cancelable(USAGE_AFTER_RUN, &cancel).await;
            let Some(fleet) = fleet.upgrade() else { return };
            fleet.state.lock().probing.remove(&key);
            if completed {
                fleet.refresh_usage(&id).await;
            }
        });
    }

    async fn detect_egress_country(&self) -> Option<String> {
        {
            let state = self.state.lock();
            if let Some((at, ref cached)) = state.egress_country
                && at.elapsed() < EGRESS_COUNTRY_TTL
            {
                return cached.clone();
            }
        }
        #[cfg(test)]
        let detected: Option<String> = None;
        #[cfg(not(test))]
        let detected: Option<String> = {
            if self.cancel.is_cancelled() {
                return None;
            }
            let fut = async {
                let client = vibevalley_kit::net::outbound::client::pooled_client().ok()?;
                let resp = client.get(EGRESS_TRACE_URL).timeout(EGRESS_PROBE_TIMEOUT).send().await.ok()?;
                if !resp.status().is_success() {
                    return None;
                }
                let body = resp.text().await.ok()?;
                parse_trace_country(&body)
            };
            tokio::select! {
                biased;
                _ = self.cancel.cancelled() => return None,
                res = vibevalley_kit::task::timeout(EGRESS_PROBE_TIMEOUT, fut) => res.ok().flatten(),
            }
        };
        self.state.lock().egress_country = Some((std::time::Instant::now(), detected.clone()));
        detected
    }

    async fn probe_usage_guarded(&self, id: &str, runtime: &dyn Runtime) -> Option<vibevalley_protocol::AccountUsage> {
        if needs_overseas_quota_guard(id)
            && let Some(country) = self.detect_egress_country().await
            && is_restricted_quota_country(&country)
        {
            return Some(vibevalley_protocol::AccountUsage::Unavailable(vibevalley_protocol::AccountUsageUnavailable {
                reason: t("server.runtime.quota.regionSkipped", &[("country", country.into())]),
            }));
        }
        probe_with_timeout(&self.cancel, runtime.account_usage())
            .await
            .and_then(Result::ok)
            .map(usage_from_oar)
    }

    pub async fn refresh_usage(&self, id: &str) {
        let Some(before) = self.held(id) else { return };
        if !matches!(before.info.installation, Installation::Available(_)) || self.cancel.is_cancelled() {
            return;
        }
        let Some(runtime) = self.runtime(id) else { return };
        let Some(usage) = self.probe_usage_guarded(id, runtime.as_ref()).await else {
            return;
        };
        let info = {
            let mut state = self.state.lock();
            let Some(now_held) = state.held.get_mut(id) else { return };
            if now_held.read != before.read || now_held.info.usage.as_ref() == Some(&usage) {
                return;
            }
            now_held.info.usage = Some(usage);
            now_held.info.checked_at = self.host.now();
            let raw = now_held.info.clone();
            let spent_today = state.spend.get(&raw.id);
            Self::shown_with_spend(raw, spent_today)
        };
        self.host.publish_runtime(self.host.now(), info);
    }

    /// Refreshes usage across all available runtimes in parallel with bounded concurrency.
    async fn refresh_all_usage(self: &Arc<Self>) {
        if self.cancel.is_cancelled() {
            return;
        }
        let targets: Vec<String> = self
            .ids()
            .into_iter()
            // The poll is a background probe: agents that sign in to read usage refresh only after a session ran.
            .filter(|id| !self.runtime(id).is_some_and(|r| r.probes_start_agent()))
            .collect();
        if targets.is_empty() {
            return;
        }
        let fleet = self.clone();
        vibevalley_kit::task::map_bounded(PROBE_CONCURRENCY, targets, move |id| {
            let fleet = fleet.clone();
            async move {
                if !fleet.cancel.is_cancelled() {
                    fleet.refresh_usage(&id).await;
                }
            }
        })
        .await;
    }

    /// Stops answering with new probes (`close`).
    pub fn close(&self) {
        self.cancel.cancel();
    }

    /// The registry's runtime for a wire id.
    pub fn runtime(&self, id: &str) -> Option<Arc<dyn Runtime>> {
        self.registry.get(id).or_else(|| self.registry.get(&format!("acp:{id}")))
    }

    /// VibeValley's runtimes, then the registry's others.
    pub fn ids(&self) -> Vec<String> {
        let mut ids = runtime_ids();
        for r in self.registry.list() {
            let id = r.id();
            let covered = ids.iter().any(|known| known == id || format!("acp:{known}") == id);
            if !covered {
                ids.push(id.to_string());
            }
        }
        ids
    }

    fn known(&self, id: &str) -> bool {
        self.ids().iter().any(|k| k == id)
    }

    fn placeholder(&self, id: &str, checked_at: i64) -> RuntimeInfo {
        RuntimeInfo {
            id: id.into(),
            machine_id: None,
            preset: preset_of(id),
            support: support_of(id),
            installation: Installation::Checking(InstallationChecking {}),
            models: None,
            usage: None,
            skills: None,
            mcp_servers: None,
            tools: None,
            settings: self.profiles.settings(id),
            spent_today: self.state.lock().spend.get(id),
            quota: None,
            stop: String::new(),
            checked_at,
        }
    }

    fn shown_with_spend(info: RuntimeInfo, spent_today: Option<JsNumber>) -> RuntimeInfo {
        let mut out = RuntimeInfo { spent_today, ..info };
        out.stop = money_stop(Some(&out));
        out.quota = Some(quota_of(out.usage.as_ref()));
        out
    }

    /// `withSpend`: the stop, daily spend, and quota from what is known now.
    fn shown(&self, info: RuntimeInfo) -> RuntimeInfo {
        let spent_today = self.state.lock().spend.get(&info.id);
        Self::shown_with_spend(info, spent_today)
    }

    /// Points the runtime's binary at the saved `binPath`; empty searches
    /// PATH (`probeInstallation`).
    fn use_binary(id: &str, bin_path: &str) {
        let bare = id.strip_prefix("acp:").unwrap_or(id);
        let command = vibevalley_oar::runtime_spec(bare).and_then(|s| s.binary).unwrap_or(bare);
        let path = Some(bin_path.trim()).filter(|p| !p.is_empty()).map(std::path::PathBuf::from);
        vibevalley_oar::set_binary(command, path);
    }

    /// One probe of the machine (async; probes models and account usage in parallel).
    async fn probe(&self, id: &str, intent: ProbeIntent) -> RuntimeInfo {
        let mut info = self.placeholder(id, self.host.now());
        Self::use_binary(id, &info.settings.bin_path);
        let Some(runtime) = self.runtime(id) else {
            let reason = if id == "cursor" {
                t("server.runtime.cursor", &[])
            } else {
                t("server.runtime.oarUnknown", &[])
            };
            info.installation = Installation::Unsupported(InstallationUnsupported {
                reason,
                sign_in_command: None,
                fix: None,
            });
            return info;
        };
        let installation = probe_with_timeout(&self.cancel, runtime.installation())
            .await
            .unwrap_or_else(|| vibevalley_oar::Installation::Unusable {
                reason: t("server.runtime.probeTimeout", &[]),
            });
        info.installation = match installation {
            vibevalley_oar::Installation::LoginRequired { path } => Installation::Unsupported(InstallationUnsupported {
                reason: t("server.runtime.signInRequired", &[("runtime", info.preset.label.clone().into())]),
                sign_in_command: Some(path.to_string_lossy().into_owned()),
                fix: None,
            }),
            vibevalley_oar::Installation::MissingApiKey => Installation::Unsupported(InstallationUnsupported {
                reason: t("server.runtime.missingDeepseekKey", &[]),
                sign_in_command: None,
                fix: Some(Missing::DeepseekKey),
            }),
            vibevalley_oar::Installation::NotInstalled => Installation::NotFound(InstallationNotFound {}),
            vibevalley_oar::Installation::Unusable { reason } => Installation::Unsupported(InstallationUnsupported {
                reason,
                sign_in_command: None,
                fix: None,
            }),
            vibevalley_oar::Installation::Available { version, path } => {
                if info.support.in_process || path.as_os_str() == "(built in)" {
                    Installation::Available(InstallationAvailable {
                        via: Via::Bundled,
                        command: id.into(),
                        // A built-in engine ships with this binary, so its version is the app's.
                        version: Some(env!("CARGO_PKG_VERSION").into()),
                    })
                } else {
                    Installation::Available(InstallationAvailable {
                        via: Via::Executable,
                        command: path.to_string_lossy().into_owned(),
                        version: version.filter(|v| !v.is_empty()),
                    })
                }
            }
        };
        if !matches!(info.installation, Installation::Available(_)) {
            return info;
        }
        if intent == ProbeIntent::Background && runtime.probes_start_agent() {
            // Keep what an explicit probe already read; only installation is re-checked here.
            if let Some(held) = self.held(id) {
                info.models = held.info.models;
                info.usage = held.info.usage;
            }
            info.mcp_servers = match probe_with_timeout(&self.cancel, runtime.list_mcp_servers()).await {
                Some(Ok(Some(servers))) => Some(servers.into_iter().map(inventory_entry_from_host_mcp).collect()),
                _ => None,
            };
            return info;
        }
        let (models_res, usage, mcp_res) = tokio::join!(
            probe_with_timeout(&self.cancel, runtime.list_models()),
            self.probe_usage_guarded(id, runtime.as_ref()),
            probe_with_timeout(&self.cancel, runtime.list_mcp_servers()),
        );
        info.models = models_res.and_then(Result::ok).map(|models| {
            models
                .into_iter()
                .map(|m| ModelEntry {
                    name: if m.display_name.is_empty() { m.id.clone() } else { m.display_name },
                    id: m.id,
                    effort_levels: m.effort_levels,
                    default_effort: m.default_effort,
                    is_default: m.is_default,
                })
                .collect()
        });
        info.usage = usage;
        info.mcp_servers = match mcp_res {
            Some(Ok(Some(servers))) => Some(servers.into_iter().map(inventory_entry_from_host_mcp).collect()),
            Some(Ok(None)) | None => None,
            Some(Err(err)) => {
                tracing::warn!(runtime = %id, error = %err, "failed to probe host MCP servers");
                None
            }
        };
        info
    }

    /// Updates cached `RuntimeInfo.mcp_servers` after a host MCP mutation and publishes a live update.
    pub fn sync_host_mcp_servers(&self, host: McpHostId, servers: &[McpServerEntry]) {
        let runtime_id = match host {
            McpHostId::Antigravity => "antigravity",
            McpHostId::Claude => "claude",
            McpHostId::Codex => "codex",
            McpHostId::Cursor => "cursor",
        };
        let entries: Vec<InventoryEntry> = servers.iter().map(inventory_entry_from_mcp_entry).collect();
        let info = {
            let mut state = self.state.lock();
            let Some(obs) = state.held.get_mut(runtime_id) else {
                return;
            };
            obs.info.mcp_servers = Some(entries);
            obs.info.checked_at = self.host.now();
            let raw = obs.info.clone();
            let spent_today = state.spend.get(&raw.id);
            Self::shown_with_spend(raw, spent_today)
        };
        self.host.publish_runtime(self.host.now(), info);
    }

    /// A new lookup, kept and told on the live stream.
    async fn lookup(&self, id: &str, intent: ProbeIntent) -> RuntimeInfo {
        let read = self.reads.fetch_add(1, Ordering::Relaxed) + 1;
        let info = self.shown(self.probe(id, intent).await);
        {
            let mut state = self.state.lock();
            // A slower older lookup does not overwrite a newer one.
            if state.held.get(id).is_none_or(|o| o.read < read) {
                state.held.insert(
                    id.into(),
                    Observation {
                        info: info.clone(),
                        locale: vibevalley_i18n::locale(),
                        read,
                    },
                );
            }
        }
        self.host.publish_runtime(self.host.now(), info.clone());
        info
    }

    fn probe_later(self: &Arc<Self>, id: &str) {
        if self.cancel.is_cancelled() || !self.state.lock().probing.insert(id.to_string()) {
            return;
        }
        let fleet = self.clone();
        let id = id.to_string();
        self.host.task().spawn_named("agent.fleet.probe_one", async move {
            fleet.lookup(&id, ProbeIntent::Background).await;
            fleet.state.lock().probing.remove(&id);
        });
    }

    fn held(&self, id: &str) -> Option<Observation> {
        self.state.lock().held.get(id).cloned()
    }

    /// Active (available and enabled) runtimes sort ahead of disabled or
    /// unavailable ones, preserving preset order within each group.
    fn runtime_order(info: &RuntimeInfo) -> u8 {
        match info.installation {
            Installation::Available(_) if info.settings.enabled => 0,
            Installation::Available(_) => 1,
            _ => 2,
        }
    }

    /// `runtimes`: at once, with `checking` for the ones not probed yet
    /// while they are probed in the background.
    pub fn runtimes(self: &Arc<Self>) -> Vec<RuntimeInfo> {
        let locale = vibevalley_i18n::locale();
        let mut out: Vec<RuntimeInfo> = self
            .ids()
            .into_iter()
            .map(|id| match self.held(&id) {
                Some(hit) => {
                    if hit.locale != locale {
                        self.probe_later(&id);
                    }
                    let settings = self.profiles.settings(&id);
                    self.shown(RuntimeInfo { settings, ..hit.info })
                }
                None => {
                    self.probe_later(&id);
                    self.placeholder(&id, 0)
                }
            })
            .collect();
        out.sort_by_key(Self::runtime_order);
        out
    }

    /// Pure read-only view of cached runtime probes without spawning background probes.
    pub fn cached_runtimes(&self) -> Vec<RuntimeInfo> {
        let mut out: Vec<RuntimeInfo> = self
            .ids()
            .into_iter()
            .map(|id| match self.held(&id) {
                Some(hit) => {
                    let settings = self.profiles.settings(&id);
                    self.shown(RuntimeInfo { settings, ..hit.info })
                }
                None => self.placeholder(&id, 0),
            })
            .collect();
        out.sort_by_key(Self::runtime_order);
        out
    }

    pub async fn refresh(&self, id: &str) -> Option<RuntimeInfo> {
        if !self.known(id) || self.cancel.is_cancelled() {
            return None;
        }
        Some(self.lookup(id, ProbeIntent::Explicit).await)
    }

    /// What is kept in the farm's language, else a new probe.
    pub async fn info(&self, id: &str) -> Option<RuntimeInfo> {
        match self.held(id) {
            Some(hit) if hit.locale == vibevalley_i18n::locale() => Some(self.shown(hit.info)),
            _ => self.refresh(id).await,
        }
    }

    /// Cached runtime probe in the current locale without blocking on a fresh probe.
    pub fn cached_info(&self, id: &str) -> Option<RuntimeInfo> {
        self.held(id).map(|hit| self.shown(hit.info))
    }

    pub async fn update(&self, id: &str, settings: RuntimeSettings) -> Result<Option<RuntimeInfo>, ApiError> {
        if !self.known(id) {
            return Ok(None);
        }
        let _ = self
            .profiles
            .save_settings(id, settings)
            .await
            .map_err(|e| refused(t("server.runtime.notSaved", &[("id", id.into()), ("why", e.message.into())])))?;
        Ok(self.refresh(id).await)
    }

    /// The probe with the settings saved now laid over it.
    async fn configuration(&self, id: &str) -> (RuntimeSettings, Option<RuntimeInfo>) {
        let observed = self.info(id).await;
        let settings = self.profiles.settings(id);
        (settings.clone(), observed.map(|i| self.shown(RuntimeInfo { settings, ..i })))
    }

    /// Cached probe with current settings overlaid, without blocking on I/O.
    fn configuration_cached(&self, id: &str) -> (RuntimeSettings, Option<RuntimeInfo>) {
        let observed = self.cached_info(id);
        let settings = self.profiles.settings(id);
        (settings.clone(), observed.map(|i| self.shown(RuntimeInfo { settings, ..i })))
    }

    pub async fn assess(&self, agent: &Agent) -> Assessment {
        let (_, info) = self.configuration(&agent.runtime).await;
        let problems = agent_problems(agent, info.as_ref());
        let blocking = problems.iter().filter(|p| p.level == AgentProblemLevel::Error).cloned().collect();
        Assessment {
            agent: agent.clone(),
            info,
            problems,
            blocking,
        }
    }

    pub async fn assess_from_cache(&self, agent: &Agent) -> Assessment {
        let (settings, cached) = self.configuration_cached(&agent.runtime);
        let info = match cached {
            Some(c) => Some(c),
            None => match self.runtime(&agent.runtime) {
                None => None,
                Some(runtime) => {
                    let mut info = self.placeholder(&agent.runtime, 0);
                    info.settings = settings;
                    info.installation = match runtime.installation().await {
                        vibevalley_oar::Installation::Available { version, path } => Installation::Available(InstallationAvailable {
                            via: if info.support.in_process || path.as_os_str() == "(built in)" {
                                Via::Bundled
                            } else {
                                Via::Executable
                            },
                            command: path.to_string_lossy().into_owned(),
                            version: version.filter(|v| !v.is_empty()),
                        }),
                        vibevalley_oar::Installation::NotInstalled => Installation::NotFound(InstallationNotFound {}),
                        vibevalley_oar::Installation::LoginRequired { path } => Installation::Unsupported(InstallationUnsupported {
                            reason: t("server.runtime.signInRequired", &[("runtime", info.preset.label.clone().into())]),
                            sign_in_command: Some(path.to_string_lossy().into_owned()),
                            fix: None,
                        }),
                        vibevalley_oar::Installation::MissingApiKey => Installation::Unsupported(InstallationUnsupported {
                            reason: t("server.runtime.missingDeepseekKey", &[]),
                            sign_in_command: None,
                            fix: Some(Missing::DeepseekKey),
                        }),
                        vibevalley_oar::Installation::Unusable { reason } => Installation::Unsupported(InstallationUnsupported {
                            reason,
                            sign_in_command: None,
                            fix: None,
                        }),
                    };
                    Some(self.shown(info))
                }
            },
        };
        let problems = agent_problems(agent, info.as_ref());
        let blocking = problems.iter().filter(|p| p.level == AgentProblemLevel::Error).cloned().collect();
        Assessment {
            agent: agent.clone(),
            info,
            problems,
            blocking,
        }
    }

    pub async fn problems_of(&self, agent: &Agent) -> Vec<AgentProblem> {
        self.assess(agent).await.problems
    }

    pub async fn candidates(&self) -> Vec<Candidate> {
        let agents = self.profiles.managed_workers();
        let mut out = Vec::with_capacity(agents.len());
        for agent in agents {
            let usable = self.assess(&agent).await.usable();
            out.push(Candidate { agent, usable });
        }
        out
    }

    pub async fn candidates_from_cache(&self) -> Vec<Candidate> {
        let agents = self.profiles.managed_workers();
        let mut out = Vec::with_capacity(agents.len());
        for agent in agents {
            let usable = self.assess_from_cache(&agent).await.usable();
            out.push(Candidate { agent, usable });
        }
        out
    }

    pub async fn choose(&self, brief: &str, named: &str, picked: &str) -> Option<Agent> {
        let candidates = self.candidates().await;
        choose_agent(&candidates, brief, named, picked)
    }

    pub async fn choose_from_cache(&self, brief: &str, named: &str, picked: &str) -> Option<Agent> {
        let candidates = self.candidates_from_cache().await;
        choose_agent(&candidates, brief, named, picked)
    }

    /// Shared execution-layer `MachineRegistry` for resolving local and remote runtimes.
    pub fn machines(&self) -> &Arc<MachineRegistry> {
        &self.machines
    }

    /// Resolves an explicit non-local `(machine_id, runtime_id)` pair from `MachineRegistry`.
    async fn resolve_remote_target(&self, machine_id: &str, runtime_id: &str) -> Result<(Arc<dyn Runtime>, bool), ApiError> {
        let machine = self
            .machines
            .get(machine_id)
            .ok_or_else(|| refused(format!("execution machine `{machine_id}` is not registered")))?;
        let desc = machine.descriptor();
        if desc.status != RtMachineStatus::Online {
            return Err(refused(format!("execution machine `{machine_id}` is currently {:?}", desc.status)));
        }
        let runtime = machine
            .runtime(runtime_id)
            .ok_or_else(|| refused(format!("runtime `{runtime_id}` is not available on execution machine `{machine_id}`")))?;
        match runtime.installation().await {
            vibevalley_oar::Installation::Available { .. } => Ok((runtime, desc.local)),
            vibevalley_oar::Installation::NotInstalled => Err(refused(format!("runtime `{runtime_id}` is not installed on machine `{machine_id}`"))),
            vibevalley_oar::Installation::LoginRequired { .. } => Err(refused(format!("runtime `{runtime_id}` requires sign-in on machine `{machine_id}`"))),
            vibevalley_oar::Installation::MissingApiKey => Err(refused(t("server.runtime.missingDeepseekKey", &[])).with_fix(Missing::DeepseekKey)),
            vibevalley_oar::Installation::Unusable { reason } => {
                Err(refused(format!("runtime `{runtime_id}` on machine `{machine_id}` is unusable: {reason}")))
            }
        }
    }

    /// What a session on `agent` opens with (async probe if uncached); refused
    /// when its options cannot be honoured.
    pub async fn resolve(&self, agent: &Agent) -> Result<Resolved, ApiError> {
        self.resolve_on_machine(agent, None).await
    }

    /// Async resolution of `agent` against an explicit `machine_override`.
    pub async fn resolve_on_machine(&self, agent: &Agent, machine_override: Option<&str>) -> Result<Resolved, ApiError> {
        let (ref_machine, bare_runtime) = match RuntimeRef::parse(agent.runtime.trim()) {
            Ok(parsed) => (Some(parsed.machine_id), parsed.runtime_id),
            Err(_) => (None, agent.runtime.trim().to_string()),
        };
        let target_machine = machine_override
            .map(str::trim)
            .filter(|m| !m.is_empty())
            .or_else(|| agent.machine_id.as_deref().map(str::trim).filter(|m| !m.is_empty()))
            .or(ref_machine.as_deref())
            .unwrap_or(LOCAL_MACHINE_ID);

        if target_machine != LOCAL_MACHINE_ID {
            return self.resolve_remote_agent(agent, target_machine, &bare_runtime).await;
        }

        let (settings, info) = self.configuration(&bare_runtime).await;
        self.resolve_local_agent(agent, &bare_runtime, settings, info)
    }

    /// Non-blocking resolution of `agent` using cached runtime metadata.
    pub async fn resolve_from_cache(&self, agent: &Agent) -> Result<Resolved, ApiError> {
        self.resolve_on_machine_from_cache(agent, None).await
    }

    /// Non-blocking resolution of `agent` against an explicit `machine_override`
    /// (`Issue.machine_id`), falling back to `agent.machine_id`, any `RuntimeRef`
    /// machine prefix on `agent.runtime`, and finally `"local"`.
    pub async fn resolve_on_machine_from_cache(&self, agent: &Agent, machine_override: Option<&str>) -> Result<Resolved, ApiError> {
        let (ref_machine, bare_runtime) = match RuntimeRef::parse(agent.runtime.trim()) {
            Ok(parsed) => (Some(parsed.machine_id), parsed.runtime_id),
            Err(_) => (None, agent.runtime.trim().to_string()),
        };
        let target_machine = machine_override
            .map(str::trim)
            .filter(|m| !m.is_empty())
            .or_else(|| agent.machine_id.as_deref().map(str::trim).filter(|m| !m.is_empty()))
            .or(ref_machine.as_deref())
            .unwrap_or(LOCAL_MACHINE_ID);

        if target_machine != LOCAL_MACHINE_ID {
            return self.resolve_remote_agent(agent, target_machine, &bare_runtime).await;
        }

        let (settings, info) = self.configuration_cached(&bare_runtime);
        self.resolve_local_agent(agent, &bare_runtime, settings, info)
    }

    async fn resolve_remote_agent(&self, agent: &Agent, target_machine: &str, bare_runtime: &str) -> Result<Resolved, ApiError> {
        let (runtime, is_local) = self.resolve_remote_target(target_machine, bare_runtime).await?;
        let settings = self.profiles.settings(bare_runtime);
        let model = if !agent.model.trim().is_empty() {
            agent.model.trim().to_string()
        } else {
            settings.default_model
        };
        let effort = if !agent.effort.trim().is_empty() {
            agent.effort.trim().to_string()
        } else {
            settings.default_effort
        };
        let mut env = settings.env;
        env.extend(agent.env.clone());
        Ok(Resolved {
            runtime,
            machine_id: target_machine.to_string(),
            is_local,
            bin_path: String::new(),
            model,
            effort,
            env,
        })
    }

    fn resolve_local_agent(&self, agent: &Agent, bare_runtime: &str, settings: RuntimeSettings, info: Option<RuntimeInfo>) -> Result<Resolved, ApiError> {
        let runtime = self
            .machines
            .get(LOCAL_MACHINE_ID)
            .and_then(|m| m.runtime(bare_runtime))
            .or_else(|| self.runtime(bare_runtime))
            .ok_or_else(|| refused(t("server.runtime.cannotDrive", &[("runtime", bare_runtime.to_string().into())])))?;
        let mut local_agent = agent.clone();
        local_agent.runtime = bare_runtime.to_string();
        Self::use_binary(bare_runtime, &settings.bin_path);
        let options = session_options(&local_agent, Some(&settings), info.as_ref());
        if let Some(problem) = options.problems.iter().find(|p| p.level == AgentProblemLevel::Error) {
            let mut err = refused(t(
                "server.runtime.cannotSend",
                &[("name", agent.name.clone().into()), ("why", problem.text.clone().into())],
            ));
            if let Some(fix) = problem.fix {
                err = err.with_fix(fix);
            }
            return Err(err);
        }
        if !options.missing_model.is_empty() {
            self.host.publish_notice(
                self.host.now(),
                NoticeLevel::Warn,
                t(
                    "server.runtime.defaultModel",
                    &[
                        ("runtime", runtime_label(bare_runtime).into()),
                        ("model", options.missing_model.clone().into()),
                        ("name", agent.name.clone().into()),
                    ],
                ),
            );
        }
        Ok(Resolved {
            runtime,
            machine_id: LOCAL_MACHINE_ID.to_string(),
            is_local: true,
            bin_path: settings.bin_path,
            model: options.model,
            effort: options.effort,
            env: options.env,
        })
    }

    /// What a direct workspace session on `runtime_id` opens with, using
    /// saved runtime settings (binary path, env, defaults) without blocking on
    /// a full background model probe. Accepts either `<runtime_id>` (local) or
    /// `<machine_id>/<runtime_id>` (`RuntimeRef`).
    pub async fn resolve_runtime(&self, runtime_id: &str, model: Option<&str>, effort: Option<&str>) -> Result<Resolved, ApiError> {
        if let Ok(parsed) = RuntimeRef::parse(runtime_id.trim())
            && !parsed.is_local()
        {
            let (runtime, is_local) = self.resolve_remote_target(&parsed.machine_id, &parsed.runtime_id).await?;
            let settings = self.profiles.settings(&parsed.runtime_id);
            let model = model
                .map(str::trim)
                .filter(|m| !m.is_empty())
                .map(String::from)
                .unwrap_or(settings.default_model);
            let effort = effort
                .map(str::trim)
                .filter(|e| !e.is_empty())
                .map(String::from)
                .unwrap_or(settings.default_effort);
            return Ok(Resolved {
                runtime,
                machine_id: parsed.machine_id,
                is_local,
                bin_path: String::new(),
                model,
                effort,
                env: settings.env,
            });
        }

        let bare_id = RuntimeRef::parse(runtime_id.trim())
            .map(|r| r.runtime_id)
            .unwrap_or_else(|_| runtime_id.trim().to_string());
        let runtime_id = bare_id.as_str();
        let runtime = self
            .machines
            .get(LOCAL_MACHINE_ID)
            .and_then(|m| m.runtime(runtime_id))
            .or_else(|| self.runtime(runtime_id))
            .ok_or_else(|| refused(t("server.runtime.cannotDrive", &[("runtime", runtime_id.into())])))?;
        let settings = self.profiles.settings(runtime_id);
        Self::use_binary(runtime_id, &settings.bin_path);
        let held = self
            .held(runtime_id)
            .or_else(|| runtime_id.strip_prefix("acp:").and_then(|wire| self.held(wire)));
        if let Some(obs) = &held {
            match &obs.info.installation {
                Installation::NotFound(_) => {
                    return Err(refused(t(
                        "server.runtime.cannotSend",
                        &[
                            ("name", runtime_label(runtime_id).into()),
                            ("why", format!("{runtime_id} is not installed").into()),
                        ],
                    )));
                }
                Installation::Unsupported(u) => {
                    let mut err = refused(t(
                        "server.runtime.cannotSend",
                        &[("name", runtime_label(runtime_id).into()), ("why", u.reason.clone().into())],
                    ));
                    if let Some(fix) = u.fix {
                        err = err.with_fix(fix);
                    }
                    return Err(err);
                }
                Installation::Available(_) | Installation::Checking(_) => {}
            }
        }
        let cached_models = held.and_then(|obs| obs.info.models);
        let model = model
            .map(str::trim)
            .filter(|m| !m.is_empty())
            .map(String::from)
            .unwrap_or_else(|| settings.default_model.clone());
        let mut effort = effort
            .map(str::trim)
            .filter(|e| !e.is_empty())
            .map(String::from)
            .unwrap_or_else(|| settings.default_effort.clone());
        if let Some(models) = cached_models.as_deref()
            && !effort.is_empty()
            && runtime_reports_model_efforts(models)
        {
            let found = models.iter().find(|m| if model.is_empty() { m.is_default } else { m.id == model });
            if let Some(m) = found
                && !m.effort_levels.contains(&effort)
            {
                effort.clear();
            }
        }
        Ok(Resolved {
            runtime,
            machine_id: LOCAL_MACHINE_ID.to_string(),
            is_local: true,
            bin_path: settings.bin_path,
            model,
            effort,
            env: settings.env,
        })
    }
}

#[cfg(test)]
mod usage_tests {
    use super::*;
    use vibevalley_kit::core::Clock as _;
    use vibevalley_kit::core::time::SystemClock;

    struct FakeProfileHost {
        task: TaskGroup,
    }

    impl FakeProfileHost {
        fn new() -> Arc<Self> {
            Arc::new(Self { task: TaskGroup::new() })
        }
    }

    impl ProfileHost for FakeProfileHost {
        fn now(&self) -> i64 {
            SystemClock.now_ms()
        }

        fn task(&self) -> &TaskGroup {
            &self.task
        }

        fn publish_runtime(&self, _at: i64, _info: RuntimeInfo) {}

        fn publish_notice(&self, _at: i64, _level: NoticeLevel, _message: String) {}
    }

    #[test]
    fn oar_usage_reads_as_vibevalley_shows_it() {
        let ok = usage_from_oar(vibevalley_oar::AccountUsage::Available {
            plan: Some("max".into()),
            email: None,
            rate_limited: false,
            windows: vec![vibevalley_oar::UsageWindow {
                label: "5 hours".into(),
                used_ratio: 0.426,
                resets_at: Some("2026-11-13T10:00:00Z".into()),
                id: None,
                duration_ms: None,
            }],
        });
        assert_eq!(
            serde_json::to_value(&ok).unwrap(),
            serde_json::json!({ "status": "ok", "subscription": "max", "windows": [{ "label": "5 hours", "usedPercent": 43, "resetsAt": 1_794_564_000_000_i64 }] })
        );
        let login = usage_from_oar(vibevalley_oar::AccountUsage::ReauthRequired {
            reason: "not_authenticated".into(),
        });
        assert_eq!(serde_json::to_value(&login).unwrap(), serde_json::json!({ "status": "login_required" }));
        let none = usage_from_oar(vibevalley_oar::AccountUsage::Unsupported {
            reason: "capability_unavailable".into(),
        });
        assert_eq!(serde_json::to_value(&none).unwrap()["reason"], "capability_unavailable");
    }

    #[tokio::test]
    async fn spent_today_accumulates_reported_cny_and_enforces_daily_budget() {
        let home = tempfile::tempdir().unwrap();
        let mut registry = Registry::new();
        registry.register(Arc::new(vibevalley_oar::scripted::ScriptedRuntime::demo()));
        let profiles = ProfileStore::open(home.path(), &[]).await.unwrap();
        let fleet = RuntimeFleet::new(Arc::new(registry), profiles, FakeProfileHost::new(), false);
        fleet
            .update(
                "scripted",
                RuntimeSettings {
                    daily_budget: Some(5.0.into()),
                    ..super::super::preset::default_settings()
                },
            )
            .await
            .unwrap();
        let before = fleet.refresh("scripted").await.unwrap();
        assert_eq!(before.spent_today, None);
        assert!(before.stop.is_empty());

        fleet.on_session_reported("scripted", Some(3.5));
        fleet.on_session_reported("scripted", Some(2.0));

        let after = fleet.refresh("scripted").await.unwrap();
        assert!((after.spent_today.map(JsNumber::get).unwrap_or(0.0) - 5.5).abs() < 1e-6);
        assert!(!after.stop.is_empty(), "daily budget stop should trigger at 5.5 >= 5.0");
        fleet.close();
    }

    /// regression: the Antigravity CLI asked the user to sign in again on every app launch, because boot,
    /// runtime listing and the usage poll opened `agy` sessions just to read models and usage.
    #[tokio::test]
    async fn background_probes_never_start_an_agent_that_may_ask_to_sign_in() {
        use std::sync::atomic::{AtomicUsize, Ordering as AtomicOrdering};
        struct SignInAgent {
            started: Arc<AtomicUsize>,
        }
        impl Runtime for SignInAgent {
            fn id(&self) -> &str {
                "acp:antigravity"
            }
            fn display_name(&self) -> &str {
                "Antigravity"
            }
            fn capabilities(&self) -> vibevalley_oar::Capabilities {
                vibevalley_oar::Capabilities::default()
            }
            fn installation(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Installation> {
                Box::pin(async {
                    vibevalley_oar::Installation::Available {
                        version: Some("1.5.0".into()),
                        path: std::path::PathBuf::from("/usr/local/bin/agy"),
                    }
                })
            }
            fn probes_start_agent(&self) -> bool {
                true
            }
            fn list_models(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Vec<vibevalley_oar::ModelInfo>>> {
                self.started.fetch_add(1, AtomicOrdering::SeqCst);
                Box::pin(async {
                    Ok(vec![vibevalley_oar::ModelInfo {
                        id: "gemini-3-pro".into(),
                        display_name: "Gemini 3 Pro".into(),
                        effort_levels: Vec::new(),
                        default_effort: None,
                        is_default: true,
                    }])
                })
            }
            fn account_usage(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<vibevalley_oar::AccountUsage>> {
                self.started.fetch_add(1, AtomicOrdering::SeqCst);
                Box::pin(async { Ok(vibevalley_oar::AccountUsage::Unsupported { reason: "stub".into() }) })
            }
            fn open(&self, _opts: vibevalley_oar::SessionOptions) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Arc<dyn vibevalley_oar::Session>>> {
                Box::pin(async { Err(vibevalley_oar::AgentError::NotAvailable("stub".into())) })
            }
        }

        let home = tempfile::tempdir().unwrap();
        let started = Arc::new(AtomicUsize::new(0));
        let mut registry = Registry::new();
        registry.register(Arc::new(SignInAgent { started: started.clone() }));
        let profiles = ProfileStore::open(home.path(), &[]).await.unwrap();
        let fleet = RuntimeFleet::new(Arc::new(registry), profiles, FakeProfileHost::new(), false);

        let listed = fleet.lookup("antigravity", ProbeIntent::Background).await;
        assert!(matches!(listed.installation, Installation::Available(_)), "installation is still checked");
        assert_eq!(started.load(AtomicOrdering::SeqCst), 0, "a background probe must not start the agent");
        fleet.refresh_all_usage().await;
        assert_eq!(started.load(AtomicOrdering::SeqCst), 0, "the usage poll must not start the agent");

        let refreshed = fleet.refresh("antigravity").await.unwrap();
        assert_eq!(started.load(AtomicOrdering::SeqCst), 2, "an explicit refresh reads models and usage");
        assert_eq!(refreshed.models.as_ref().map(Vec::len), Some(1));

        let relisted = fleet.lookup("antigravity", ProbeIntent::Background).await;
        assert_eq!(started.load(AtomicOrdering::SeqCst), 2);
        assert_eq!(
            relisted.models.as_ref().map(Vec::len),
            Some(1),
            "a later background probe keeps the models already read"
        );
        fleet.close();
    }

    #[tokio::test]
    async fn probe_async_populates_mcp_servers_from_oar_and_syncs_updates() {
        struct AntigravityMcpStub;
        impl Runtime for AntigravityMcpStub {
            fn id(&self) -> &str {
                "acp:antigravity"
            }
            fn display_name(&self) -> &str {
                "Antigravity"
            }
            fn capabilities(&self) -> vibevalley_oar::Capabilities {
                vibevalley_oar::Capabilities::default()
            }
            fn installation(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Installation> {
                Box::pin(async {
                    vibevalley_oar::Installation::Available {
                        version: Some("1.0.0".into()),
                        path: std::path::PathBuf::from("/usr/local/bin/agy"),
                    }
                })
            }
            fn list_models(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Vec<vibevalley_oar::ModelInfo>>> {
                Box::pin(async { Ok(Vec::new()) })
            }
            fn open(&self, _opts: vibevalley_oar::SessionOptions) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Arc<dyn vibevalley_oar::Session>>> {
                Box::pin(async { Err(vibevalley_oar::AgentError::NotAvailable("stub".into())) })
            }
            fn list_mcp_servers(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Option<Vec<HostMcpServer>>>> {
                Box::pin(async {
                    Ok(Some(vec![
                        HostMcpServer {
                            host: vibevalley_oar::McpHostId::Antigravity,
                            name: "github".into(),
                            transport: HostMcpTransport::Stdio {
                                command: "npx".into(),
                                args: vec!["-y".into(), "@modelcontextprotocol/server-github".into()],
                                env: BTreeMap::new(),
                            },
                            enabled: true,
                            config_path: std::path::PathBuf::from("/Users/test/.gemini/config/mcp_config.json"),
                        },
                        HostMcpServer {
                            host: vibevalley_oar::McpHostId::Antigravity,
                            name: "linear".into(),
                            transport: HostMcpTransport::StreamableHttp {
                                url: "https://mcp.linear.app/mcp".into(),
                                headers: BTreeMap::new(),
                                stateless: false,
                            },
                            enabled: false,
                            config_path: std::path::PathBuf::from("/Users/test/.gemini/config/mcp_config.json"),
                        },
                    ]))
                })
            }
        }

        let home = tempfile::tempdir().unwrap();
        let mut registry = Registry::new();
        registry.register(Arc::new(AntigravityMcpStub));
        let profiles = ProfileStore::open(home.path(), &[]).await.unwrap();
        let fleet = RuntimeFleet::new(Arc::new(registry), profiles, FakeProfileHost::new(), false);

        let probed = fleet.refresh("antigravity").await.unwrap();
        let entries = probed.mcp_servers.expect("mcp_servers populated instead of None/unreported");
        assert_eq!(entries.len(), 2);
        assert_eq!(entries[0].name, "github");
        assert_eq!(entries[0].description, "stdio · npx -y @modelcontextprotocol/server-github");
        assert_eq!(entries[0].source, "/Users/test/.gemini/config/mcp_config.json");
        assert!(entries[0].enabled);
        assert_eq!(entries[1].name, "linear");
        assert_eq!(entries[1].description, "streamableHttp · https://mcp.linear.app/mcp");
        assert!(!entries[1].enabled);

        // sync_host_mcp_servers updates cached RuntimeInfo without re-running subprocess probes.
        fleet.sync_host_mcp_servers(
            McpHostId::Antigravity,
            &[McpServerEntry {
                host: McpHostId::Antigravity,
                name: "context7".into(),
                transport: McpServerTransportKind::Stdio,
                command: Some("npx".into()),
                args: vec!["-y".into(), "@upstash/context7-mcp".into()],
                env: BTreeMap::new(),
                url: None,
                headers: BTreeMap::new(),
                enabled: true,
                config_path: "/Users/test/.gemini/config/mcp_config.json".into(),
            }],
        );
        let updated = fleet.cached_info("antigravity").unwrap();
        let updated_entries = updated.mcp_servers.unwrap();
        assert_eq!(updated_entries.len(), 1);
        assert_eq!(updated_entries[0].name, "context7");

        fleet.close();
    }

    #[test]
    fn egress_country_parsing_and_quota_guard() {
        assert_eq!(parse_trace_country("fl=123\nloc=CN\ntls=TLSv1.3\n"), Some("CN".into()));
        assert_eq!(parse_trace_country("loc=us\n"), Some("US".into()));
        assert_eq!(parse_trace_country("loc=invalid\n"), None);

        assert!(is_restricted_quota_country("CN"));
        assert!(is_restricted_quota_country("hk"));
        assert!(!is_restricted_quota_country("US"));

        assert!(needs_overseas_quota_guard("antigravity"));
        assert!(needs_overseas_quota_guard("acp:antigravity"));
        assert!(needs_overseas_quota_guard("claude"));
        assert!(needs_overseas_quota_guard("codex"));
        assert!(!needs_overseas_quota_guard("kimi"));
        assert!(!needs_overseas_quota_guard("qwen"));
        assert!(!needs_overseas_quota_guard("vibevalley"));
    }

    #[tokio::test]
    async fn restricted_egress_skips_overseas_quota_probe() {
        use std::sync::atomic::AtomicUsize;

        struct UsageCountingStub {
            usage_calls: Arc<AtomicUsize>,
        }
        impl Runtime for UsageCountingStub {
            fn id(&self) -> &str {
                "acp:antigravity"
            }
            fn display_name(&self) -> &str {
                "Antigravity"
            }
            fn capabilities(&self) -> vibevalley_oar::Capabilities {
                vibevalley_oar::Capabilities::default()
            }
            fn probes_start_agent(&self) -> bool {
                true
            }
            fn installation(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Installation> {
                Box::pin(async {
                    vibevalley_oar::Installation::Available {
                        version: Some("1.5.23".into()),
                        path: std::path::PathBuf::from("/usr/local/bin/agy"),
                    }
                })
            }
            fn account_usage(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<vibevalley_oar::AccountUsage>> {
                let calls = self.usage_calls.clone();
                Box::pin(async move {
                    calls.fetch_add(1, Ordering::Relaxed);
                    Ok(vibevalley_oar::AccountUsage::Unsupported { reason: "stub".into() })
                })
            }
            fn list_models(&self) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Vec<vibevalley_oar::ModelInfo>>> {
                Box::pin(async { Ok(Vec::new()) })
            }
            fn open(&self, _opts: vibevalley_oar::SessionOptions) -> vibevalley_oar::BoxFuture<'_, vibevalley_oar::Result<Arc<dyn vibevalley_oar::Session>>> {
                Box::pin(async { Err(vibevalley_oar::AgentError::Io("unused".into())) })
            }
        }

        let home = tempfile::tempdir().unwrap();
        let calls = Arc::new(AtomicUsize::new(0));
        let mut registry = Registry::new();
        registry.register(Arc::new(UsageCountingStub { usage_calls: calls.clone() }));
        let profiles = ProfileStore::open(home.path(), &[]).await.unwrap();
        let fleet = RuntimeFleet::new(Arc::new(registry), profiles, FakeProfileHost::new(), false);

        fleet.state.lock().egress_country = Some((std::time::Instant::now(), Some("CN".into())));
        let probed = fleet.refresh("antigravity").await.unwrap();
        assert_eq!(calls.load(Ordering::Relaxed), 0, "overseas quota probe must be skipped in CN");
        assert!(matches!(probed.usage, Some(vibevalley_protocol::AccountUsage::Unavailable(_))));

        fleet.close();
    }
}
