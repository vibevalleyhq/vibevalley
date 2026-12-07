use std::net::{IpAddr, Ipv4Addr, SocketAddr};
use std::sync::Arc;
use std::time::Duration;

use hmac::{Hmac, KeyInit, Mac};
use tokio::sync::Mutex as AsyncMutex;
use v_core::cache::Cache;
use v_core::core::time::SharedClock;
use v_core::core::{OptionStrExt, constant_time_eq};
use v_core::crypt::{Sha256, hex_encode};
use v_core::sync::Mutex;
use v_net::net::gateway::remote::{PairingConfig, PairingError, PairingStore, build_pair_deep_link, generate_prefixed_token, hash_token, verify_token_format};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ApiError, BizCode, Caller, Millis, RemoteDeviceRevokeRequest, RemoteDeviceRotateResult, RemoteDeviceSummary, RemoteEnableRequest, RemoteMediaSignRequest,
    RemoteMediaSignResult, RemotePairCode, RemotePairExchangeRequest, RemotePairExchangeResult, RemoteStatus, RemoteWhoami,
};

use super::lan;
use super::tailscale::{self, TailscaleInfo};
use crate::gateway::api::{
    BoxFuture, CallerPrincipal, GatewayAction, RemoteAccessConfig, RemoteAuth, RemoteConfigStore, RemoteDeviceIdentity, RemoteScope, Server, authorize_api,
    principal_context,
};
use crate::gateway::http::{Listener, RemoteServeOptions, is_allowed_remote_ip_with_lan, is_remote_allow_all, is_remote_allow_lan, serve_remote_with};
use crate::service::Service;

pub(super) const TOKEN_PREFIX: &str = "vv_dev_";
pub(super) const DEVICE_TOKEN_TTL_MS: Millis = 90 * 24 * 60 * 60 * 1000;
pub(super) const MEDIA_URL_TTL_MS: Millis = 5 * 60 * 1000;
const MEDIA_URL_MAX_SKEW_MS: Millis = 60 * 1000;
#[cfg(test)]
pub(super) const CODE_ALPHABET: &[u8; 32] = v_net::net::gateway::remote::DEFAULT_PAIR_CODE_ALPHABET;
pub(super) const PAIR_CODE_LEN: usize = 6;
pub(super) const PAIR_CODE_TTL_MS: Millis = 5 * 60 * 1000;
const EXPIRED_CODE_RETENTION_MS: Millis = 30 * 60 * 1000;
pub(super) const MAX_ACTIVE_PAIR_CODES: usize = 8;
const MAX_RETAINED_EXPIRED_CODES: usize = 16;
pub(super) const RATE_LIMIT_WINDOW_MS: Millis = 60 * 1000;
const MAX_FAILED_ATTEMPTS: usize = 10;
pub(super) const LAST_SEEN_THROTTLE_MS: Millis = 60 * 1000;
const LAST_SEEN_CACHE_CAP: usize = 512;
const MAX_DEVICE_NAME_CHARS: usize = 128;

const PAIRING_CONFIG: PairingConfig = PairingConfig {
    code_len: PAIR_CODE_LEN,
    ttl_ms: PAIR_CODE_TTL_MS,
    expired_retention_ms: EXPIRED_CODE_RETENTION_MS,
    max_active_codes: MAX_ACTIVE_PAIR_CODES,
    max_retained_expired: MAX_RETAINED_EXPIRED_CODES,
    rate_limit_window_ms: RATE_LIMIT_WINDOW_MS,
    max_failed_attempts: MAX_FAILED_ATTEMPTS,
};

pub fn default_remote_port() -> u16 {
    vibevalley_env::home::default_port().saturating_add(100)
}

fn normalize_scope(scope: Option<&str>) -> Result<Option<RemoteScope>, ApiError> {
    match scope.trimmed_non_empty() {
        Some(s) => RemoteScope::parse(s)
            .map(Some)
            .ok_or_else(|| ApiError::new(BizCode::InvalidInput, format!("unsupported remote scope {s:?}"))),
        None => Ok(None),
    }
}

#[cfg(test)]
pub(super) fn default_scope_for_platform(platform: vibevalley_protocol::RemotePlatform) -> &'static str {
    RemoteScope::for_platform(platform).as_str()
}

fn env_bind_addr() -> Option<String> {
    vibevalley_env::env::var_trimmed("VIBEVALLEY_REMOTE_BIND")
}

enum RemoteState {
    Disabled,
    EnabledOffline,
    Listening(Listener),
}

impl RemoteState {
    fn is_enabled(&self) -> bool {
        !matches!(self, Self::Disabled)
    }

    fn listener(&self) -> Option<&Listener> {
        match self {
            Self::Listening(listener) => Some(listener),
            Self::Disabled | Self::EnabledOffline => None,
        }
    }

    fn take_listener_keep_enabled(&mut self) -> Option<Listener> {
        match std::mem::replace(self, Self::EnabledOffline) {
            Self::Listening(listener) => Some(listener),
            other => {
                *self = other;
                None
            }
        }
    }

    fn replace_listener(&mut self, next: Listener) -> Option<Listener> {
        match std::mem::replace(self, Self::Listening(next)) {
            Self::Listening(old) => Some(old),
            Self::Disabled | Self::EnabledOffline => None,
        }
    }

    fn disable(&mut self) -> Option<Listener> {
        match std::mem::replace(self, Self::Disabled) {
            Self::Listening(old) => Some(old),
            Self::Disabled | Self::EnabledOffline => None,
        }
    }
}

/// Narrow dependencies required by [`Remote`] (decoupled from fat `Context`).
#[derive(Clone)]
pub struct RemoteEnv {
    pub service: Arc<Service>,
    pub clock: SharedClock,
}

impl RemoteEnv {
    pub fn new(service: Arc<Service>, clock: SharedClock) -> Self {
        Self { service, clock }
    }

    pub fn now(&self) -> Millis {
        self.clock.now_ms()
    }
}

/// Manages the optional remote HTTP listener, one-time pairing codes, and paired device tokens.
pub struct Remote {
    env: RemoteEnv,
    config_store: Arc<dyn RemoteConfigStore>,
    version: String,
    lifecycle: AsyncMutex<()>,
    state: Mutex<RemoteState>,
    pairing: Mutex<PairingStore<Option<RemoteScope>>>,
    last_seen_cache: Cache<String, ()>,
    media_signing_key: Vec<u8>,
}

#[cfg(test)]
#[derive(Default)]
pub(super) struct MemoryRemoteConfigStore(Mutex<Option<RemoteAccessConfig>>);

#[cfg(test)]
impl RemoteConfigStore for MemoryRemoteConfigStore {
    fn get_remote_config(&self) -> Option<RemoteAccessConfig> {
        self.0.lock().clone()
    }

    fn save_remote_config<'a>(&'a self, cfg: RemoteAccessConfig) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            *self.0.lock() = Some(cfg);
            Ok(())
        })
    }
}

fn generate_device_token() -> String {
    generate_prefixed_token(TOKEN_PREFIX).expose().to_string()
}

fn server_name() -> String {
    vibevalley_env::home::computer_name()
}

fn bind_failed(addr: &str, why: impl std::fmt::Display) -> ApiError {
    ApiError::new(
        BizCode::Refused,
        t("server.remote.bindFailed", &[("addr", addr.into()), ("why", why.to_string().into())]),
    )
}

fn build_pair_url(url: &str, code: &str, scope: Option<&str>) -> String {
    build_pair_deep_link("vibevalley://pair", url, code, scope).expect("valid pair url scheme")
}

#[derive(Debug, Clone, Default)]
pub(super) struct NetworkProbe {
    pub(super) tailscale: TailscaleInfo,
    pub(super) lan_ip: Option<String>,
}

async fn probe_network() -> NetworkProbe {
    let tailscale = tailscale::probe().await;
    let lan_ip = lan::detect_lan_ipv4();
    NetworkProbe { tailscale, lan_ip }
}

fn hmac_sha256_hex(key: &[u8], message: &str) -> String {
    let mut mac = Hmac::<Sha256>::new_from_slice(key).expect("HMAC-SHA256 accepts any key length");
    mac.update(message.as_bytes());
    hex_encode(mac.finalize().into_bytes())
}

fn is_valid_segment(seg: &str) -> bool {
    !seg.is_empty() && seg != "." && seg != ".." && !seg.contains('/') && !seg.contains('\\') && !seg.bytes().any(|b| b.is_ascii_control() || b == b' ')
}

/// Returns `true` only for the 5 binary media/attachment HTTP routes that support short-lived signed URLs.
pub(super) fn is_signable_media_path(path: &str) -> bool {
    if path.contains('?') || path.contains('#') {
        return false;
    }
    let normalized = path.trim_end_matches('/');
    let Some(rest) = normalized.strip_prefix("/api/v1/") else {
        return false;
    };
    let parts: Vec<&str> = rest.split('/').collect();
    match parts.as_slice() {
        ["attachment", id] => is_valid_segment(id),
        ["note", id, "cover" | "export.html"] => is_valid_segment(id),
        ["media", "input", id, "content"] | ["media", "speech", id, "stream"] => is_valid_segment(id),
        _ => false,
    }
}

fn is_device_expired(device: &RemoteDeviceSummary, now: Millis) -> bool {
    let expires_at = device.expires_at.unwrap_or_else(|| device.created_at.saturating_add(DEVICE_TOKEN_TTL_MS));
    now >= expires_at
}

pub(super) fn resolve_auto_bind_ip(ts: &TailscaleInfo, lan_ip: Option<&str>, allow_lan: bool) -> IpAddr {
    if ts.online
        && let Some(ip) = ts.ipv4.as_deref().and_then(|s| s.parse::<IpAddr>().ok())
    {
        ip
    } else if allow_lan && let Some(ip) = lan_ip.and_then(|s| s.parse::<IpAddr>().ok()) {
        ip
    } else {
        IpAddr::V4(Ipv4Addr::LOCALHOST)
    }
}

/// Gracefully stops a running remote listener asynchronously without blocking Tokio workers.
async fn stop_listener(listener: Option<Listener>) {
    if let Some(live) = listener {
        live.shutdown().await;
    }
}

impl Remote {
    pub async fn open(env: RemoteEnv, config_store: Arc<dyn RemoteConfigStore>, version: String) -> Result<Arc<Self>, ApiError> {
        let persisted_enabled = config_store.get_remote_config().is_some_and(|cfg| cfg.enabled);
        let media_signing_key = generate_prefixed_token("vv_sig_").expose().as_bytes().to_vec();
        let last_seen_cache = v_core::cache::builder(LAST_SEEN_CACHE_CAP)
            .ttl(Duration::from_millis(LAST_SEEN_THROTTLE_MS as u64))
            .clock(env.clock.clone())
            .build();
        let initial_state = if persisted_enabled {
            RemoteState::EnabledOffline
        } else {
            RemoteState::Disabled
        };
        Ok(Arc::new(Self {
            env,
            config_store,
            version,
            lifecycle: AsyncMutex::new(()),
            state: Mutex::new(initial_state),
            pairing: Mutex::new(PairingStore::new(PAIRING_CONFIG)),
            last_seen_cache,
            media_signing_key,
        }))
    }

    #[cfg(test)]
    pub(super) fn pair_code_count(&self) -> usize {
        self.pairing.lock().len()
    }

    /// Starts the remote listener on boot only when persisted config has `enabled == true`.
    /// Failures (e.g. an offline Tailscale interface) log a warning without failing server boot.
    pub async fn restore_if_enabled(&self, server: Arc<dyn Server>) {
        let _guard = self.lifecycle.lock().await;
        let Some(cfg) = self.config_store.get_remote_config().filter(|c| c.enabled) else {
            return;
        };
        let requested_bind = cfg.bind_addr.trimmed_non_empty().map(String::from).or_else(env_bind_addr);
        let allow_lan = cfg.allow_lan || is_remote_allow_lan();
        let ip = match requested_bind {
            Some(raw) => match raw.parse::<IpAddr>() {
                Ok(ip) => ip,
                Err(err) => {
                    tracing::warn!(bind_addr = raw, error = %err, "ignoring invalid persisted remote bind address");
                    return;
                }
            },
            None => {
                let probe = probe_network().await;
                resolve_auto_bind_ip(&probe.tailscale, probe.lan_ip.as_deref(), allow_lan)
            }
        };
        let port = if cfg.port == 0 { default_remote_port() } else { cfg.port };
        let addr = SocketAddr::new(ip, port);
        match serve_remote_with(
            server,
            addr,
            RemoteServeOptions {
                allow_lan,
                ..Default::default()
            },
        ) {
            Ok(listener) => {
                *self.state.lock() = RemoteState::Listening(listener);
            }
            Err(err) => {
                tracing::warn!(%addr, error = %err, "remote listener could not bind on boot; staying enabled but not listening");
            }
        }
    }

    /// Stops the live remote listener without mutating persisted config.
    pub async fn close(&self) {
        let _guard = self.lifecycle.lock().await;
        let live = self.state.lock().take_listener_keep_enabled();
        stop_listener(live).await;
    }

    pub async fn status(&self) -> Result<RemoteStatus, ApiError> {
        self.status_with_probe(probe_network().await).await
    }

    pub(super) async fn status_with_probe(&self, probe: NetworkProbe) -> Result<RemoteStatus, ApiError> {
        let cfg = self.config_store.get_remote_config();
        let devices = self.env.service.remote.list_devices().await?;
        let (enabled, live_addr) = {
            let state = self.state.lock();
            (state.is_enabled(), state.listener().map(|l| (l.addr, l.url())))
        };
        let (listening, bind_addr, port, url) = match live_addr {
            Some((addr, url)) => (true, Some(addr.ip().to_string()), addr.port(), Some(url)),
            None => {
                let bind_addr = cfg.as_ref().and_then(|c| c.bind_addr.clone());
                let port = cfg.as_ref().map(|c| c.port).filter(|&p| p != 0).unwrap_or_else(default_remote_port);
                (false, bind_addr, port, None)
            }
        };
        Ok(RemoteStatus {
            enabled,
            listening,
            bind_addr,
            port,
            lan_ip: probe.lan_ip,
            tailscale_ip: probe.tailscale.ipv4,
            tailscale_host: probe.tailscale.host,
            tailscale_online: probe.tailscale.online,
            url,
            devices,
        })
    }

    pub async fn enable(&self, req: RemoteEnableRequest, server: Arc<dyn Server>) -> Result<RemoteStatus, ApiError> {
        self.enable_with_probe(req, server, probe_network().await).await
    }

    pub(super) async fn enable_with_probe(&self, req: RemoteEnableRequest, server: Arc<dyn Server>, probe: NetworkProbe) -> Result<RemoteStatus, ApiError> {
        let _guard = self.lifecycle.lock().await;
        let stored = self.config_store.get_remote_config();
        let requested_bind = req.bind_addr.trimmed_non_empty().map(String::from).or_else(env_bind_addr);
        let allow_lan = req.allow_lan.unwrap_or(false) || is_remote_allow_lan();
        let ip = match requested_bind {
            Some(raw) => raw.parse::<IpAddr>().map_err(|e| bind_failed(&raw, e))?,
            None => resolve_auto_bind_ip(&probe.tailscale, probe.lan_ip.as_deref(), allow_lan),
        };
        let port = req
            .port
            .unwrap_or_else(|| stored.as_ref().map(|c| c.port).filter(|&p| p != 0).unwrap_or_else(default_remote_port));
        let target = SocketAddr::new(ip, port);
        if !is_allowed_remote_ip_with_lan(target.ip(), allow_lan) && !is_remote_allow_all() {
            return Err(bind_failed(
                &target.to_string(),
                "address must be loopback or Tailscale (set allowLan or VIBEVALLEY_REMOTE_ALLOW_LAN=1 for plaintext LAN)",
            ));
        }

        let current_addr = self.state.lock().listener().map(|l| l.addr);
        if port != 0 && current_addr == Some(target) {
            self.config_store
                .save_remote_config(RemoteAccessConfig {
                    enabled: true,
                    bind_addr: Some(target.ip().to_string()),
                    port: target.port(),
                    allow_lan,
                    updated_at: self.env.now(),
                })
                .await?;
            return self.status_with_probe(probe).await;
        }

        // Release an existing listener first if it holds the same port so re-binding does not collide.
        let need_drop_first = current_addr.is_some_and(|addr| addr.port() == port);
        if need_drop_first {
            let old = self.state.lock().take_listener_keep_enabled();
            stop_listener(old).await;
        }

        let next = match serve_remote_with(
            server,
            target,
            RemoteServeOptions {
                allow_lan,
                ..Default::default()
            },
        ) {
            Ok(listener) => listener,
            Err(err) => {
                if need_drop_first {
                    *self.state.lock() = RemoteState::Disabled;
                    if let Err(save_err) = self
                        .config_store
                        .save_remote_config(RemoteAccessConfig {
                            enabled: false,
                            bind_addr: stored.as_ref().and_then(|c| c.bind_addr.clone()),
                            port: stored.as_ref().map(|c| c.port).unwrap_or_else(default_remote_port),
                            allow_lan: stored.as_ref().is_some_and(|c| c.allow_lan),
                            updated_at: self.env.now(),
                        })
                        .await
                    {
                        tracing::warn!(error = %save_err, "remote.service failed to persist disabled config after bind error");
                    }
                }
                return Err(bind_failed(&target.to_string(), err));
            }
        };

        let actual = next.addr;
        self.config_store
            .save_remote_config(RemoteAccessConfig {
                enabled: true,
                bind_addr: Some(actual.ip().to_string()),
                port: actual.port(),
                allow_lan,
                updated_at: self.env.now(),
            })
            .await?;
        let old = self.state.lock().replace_listener(next);
        stop_listener(old).await;
        self.status_with_probe(probe).await
    }

    pub async fn disable(&self) -> Result<RemoteStatus, ApiError> {
        let _guard = self.lifecycle.lock().await;
        let old = self.state.lock().disable();
        stop_listener(old).await;
        self.pairing.lock().clear_codes();
        let stored = self.config_store.get_remote_config();
        let bind_addr = stored.as_ref().and_then(|c| c.bind_addr.clone());
        let port = stored.as_ref().map(|c| c.port).filter(|&p| p != 0).unwrap_or_else(default_remote_port);
        let allow_lan = stored.as_ref().is_some_and(|c| c.allow_lan);
        self.config_store
            .save_remote_config(RemoteAccessConfig {
                enabled: false,
                bind_addr,
                port,
                allow_lan,
                updated_at: self.env.now(),
            })
            .await?;
        self.status().await
    }

    pub fn pair_create(&self) -> Result<RemotePairCode, ApiError> {
        self.pair_create_with_scope(None)
    }

    pub fn pair_create_with_scope(&self, scope: Option<&str>) -> Result<RemotePairCode, ApiError> {
        let Some(url) = self.state.lock().listener().map(Listener::url) else {
            return Err(ApiError::new(BizCode::Refused, t("server.remote.disabled", &[])));
        };
        let normalized_scope = normalize_scope(scope)?;

        let issued = self.pairing.lock().issue(self.env.now(), normalized_scope);
        let pair_url = build_pair_url(&url, &issued.code, normalized_scope.map(RemoteScope::as_str));
        Ok(RemotePairCode {
            code: issued.code,
            pair_url,
            url,
            expires_at: issued.expires_at,
            scope: Some(normalized_scope.unwrap_or(RemoteScope::Client).as_str().into()),
        })
    }

    pub async fn pair_exchange(&self, req: RemotePairExchangeRequest) -> Result<RemotePairExchangeResult, ApiError> {
        if !self.state.lock().is_enabled() {
            return Err(ApiError::new(BizCode::Refused, t("server.remote.disabled", &[])));
        }

        let requested_scope = normalize_scope(req.scope.as_deref())?;

        let now = self.env.now();
        let entry_scope = self.pairing.lock().redeem(now, &req.code).map_err(|err| match err {
            PairingError::RateLimited => ApiError::new(BizCode::Refused, t("server.remote.rateLimited", &[])),
            PairingError::InvalidCode => ApiError::new(BizCode::AuthRefused, t("server.remote.invalidCode", &[])),
            PairingError::ExpiredCode => ApiError::new(BizCode::AuthRefused, t("server.remote.expiredCode", &[])),
        })?;

        authorize_api(
            &principal_context(&CallerPrincipal::RemotePairing),
            &GatewayAction::PairDevice {
                bound: entry_scope,
                requested: requested_scope,
            },
        )?;
        let effective_scope = entry_scope.or(requested_scope).unwrap_or_else(|| RemoteScope::for_platform(req.platform));

        let trimmed_name = req.device_name.trim();
        let name: String = if trimmed_name.is_empty() {
            "Remote Device".into()
        } else {
            trimmed_name.chars().take(MAX_DEVICE_NAME_CHARS).collect()
        };

        let token = generate_device_token();
        let token_hash = hash_token(&token);
        let device = RemoteDeviceSummary {
            id: format!("dev_{}", uuid::Uuid::now_v7().simple()),
            name,
            platform: req.platform,
            scope: effective_scope.as_str().into(),
            created_at: now,
            last_seen_at: None,
            expires_at: Some(now.saturating_add(DEVICE_TOKEN_TTL_MS)),
            revoked_at: None,
        };
        self.env.service.remote.insert_device(&device, &token_hash).await.map_err(|err| {
            if err.is_unique_violation() {
                ApiError::new(BizCode::Refused, err.to_string())
            } else {
                err.into_api_error()
            }
        })?;

        Ok(RemotePairExchangeResult {
            device,
            token,
            server_name: server_name(),
            version: self.version.clone(),
        })
    }

    pub async fn revoke_device(&self, req: RemoteDeviceRevokeRequest) -> Result<(), ApiError> {
        let id = req.id.trim();
        if id.is_empty() || !self.env.service.remote.revoke_device(id, self.env.now()).await? {
            return Err(ApiError::new(BizCode::NotFound, t("server.remote.deviceNotFound", &[])));
        }
        self.last_seen_cache.forget(id);
        Ok(())
    }

    /// Silently rotates the calling paired device's Bearer token and extends its expiration window.
    pub async fn rotate_device_token(&self, principal: &CallerPrincipal) -> Result<RemoteDeviceRotateResult, ApiError> {
        authorize_api(&principal_context(principal), &GatewayAction::RotateDeviceToken)?;
        let device_id = match principal {
            CallerPrincipal::RemoteDevice { device_id, .. } => device_id.as_str(),
            _ => "",
        };
        if device_id.is_empty() {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.unauthorized", &[])));
        }
        let now = self.env.now();
        let new_token = generate_device_token();
        let new_hash = hash_token(&new_token);
        let new_expires_at = now.saturating_add(DEVICE_TOKEN_TTL_MS);
        let Some(device) = self.env.service.remote.rotate_device_token(device_id, &new_hash, new_expires_at, now).await? else {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.revoked", &[])));
        };
        Ok(RemoteDeviceRotateResult { device, token: new_token })
    }

    /// Mints a short-lived, resource-scoped HMAC-SHA256 signed URL (`<path>?did=...&exp=...&sig=...`)
    /// so media/attachment tags never embed long-lived Bearer tokens in URLs.
    pub async fn sign_media_url(&self, principal: &CallerPrincipal, req: RemoteMediaSignRequest) -> Result<RemoteMediaSignResult, ApiError> {
        let path = req.path.trim().trim_end_matches('/');
        if !is_signable_media_path(path) {
            return Err(ApiError::new(BizCode::InvalidInput, "path is not a signable media or attachment route"));
        }
        authorize_api(&principal_context(principal), &GatewayAction::SignMedia)?;
        let did = match principal {
            CallerPrincipal::RemoteDevice { device_id, .. } => device_id.as_str(),
            _ => "local",
        };
        let expires_at = self.env.now().saturating_add(MEDIA_URL_TTL_MS);
        let sig = hmac_sha256_hex(&self.media_signing_key, &format!("{did}\n{path}\n{expires_at}"));
        Ok(RemoteMediaSignResult {
            url: format!("{path}?did={did}&exp={expires_at}&sig={sig}"),
            expires_at,
        })
    }

    pub async fn whoami(&self, principal: &CallerPrincipal, caller: Caller) -> Result<RemoteWhoami, ApiError> {
        let device = match principal {
            CallerPrincipal::RemoteDevice { device_id, .. } if !device_id.is_empty() => self.env.service.remote.find_device_by_id(device_id).await?,
            CallerPrincipal::LocalOwner
            | CallerPrincipal::LocalAnonymous
            | CallerPrincipal::RemotePairing
            | CallerPrincipal::RemoteDevice { .. }
            | CallerPrincipal::Connector { .. } => None,
        };
        Ok(RemoteWhoami {
            device,
            caller: caller.as_str().to_string(),
            server_name: server_name(),
            version: self.version.clone(),
            channel: vibevalley_env::home::current_channel().as_str().to_string(),
            contract_hash: Some(vibevalley_protocol::contract_fingerprint()),
        })
    }

    fn verify_active_device(
        &self,
        device: Option<RemoteDeviceSummary>,
        now: Millis,
        required_scope: Option<RemoteScope>,
        distinguish_revoked: bool,
    ) -> Result<RemoteDeviceIdentity, ApiError> {
        let Some(device) = device else {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.unauthorized", &[])));
        };
        if device.revoked_at.is_some() {
            let key = if distinguish_revoked {
                "server.remote.revoked"
            } else {
                "server.remote.unauthorized"
            };
            return Err(ApiError::new(BizCode::Unauthorized, t(key, &[])));
        }
        if is_device_expired(&device, now) {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.unauthorized", &[])));
        }
        if let Some(expected) = required_scope {
            let action = match expected {
                RemoteScope::Client => GatewayAction::ClientScope,
                RemoteScope::Machine => GatewayAction::MachineScope,
            };
            let ctx = principal_context(&CallerPrincipal::RemoteDevice {
                device_id: device.id.clone(),
                scope: device.scope.clone(),
            });
            authorize_api(&ctx, &action)?;
        } else if RemoteScope::parse(&device.scope).is_none() {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.unauthorized", &[])));
        }
        Ok(RemoteDeviceIdentity {
            device_id: device.id,
            name: device.name,
            scope: device.scope,
        })
    }

    async fn verify_bearer_inner(&self, token: &str) -> Result<RemoteDeviceIdentity, ApiError> {
        if !self.state.lock().is_enabled() {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.disabled", &[])));
        }
        if !verify_token_format(token, TOKEN_PREFIX, 1) {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.unauthorized", &[])));
        }
        let hash = hash_token(token);
        let device = self.env.service.remote.find_device_by_token_hash(&hash).await?;
        let now = self.env.now();
        let identity = self.verify_active_device(device, now, None, true)?;

        let mut should_touch = false;
        self.last_seen_cache.get_or_insert(identity.device_id.clone(), || {
            should_touch = true;
        });
        if should_touch && let Err(err) = self.env.service.remote.touch_device_last_seen(&identity.device_id, now).await {
            tracing::warn!(device_id = %identity.device_id, error = %err, "failed to persist remote device last_seen_at");
        }

        Ok(identity)
    }

    async fn verify_signed_media_url_inner(&self, path: &str, device_id: &str, expires_at: Millis, signature: &str) -> Result<RemoteDeviceIdentity, ApiError> {
        let normalized = path.trim_end_matches('/');
        if !is_signable_media_path(normalized) {
            return Err(ApiError::new(BizCode::Forbidden, "invalid signed media path"));
        }
        let now = self.env.now();
        if now > expires_at || expires_at > now.saturating_add(MEDIA_URL_TTL_MS).saturating_add(MEDIA_URL_MAX_SKEW_MS) {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.unauthorized", &[])));
        }
        let expected = hmac_sha256_hex(&self.media_signing_key, &format!("{device_id}\n{normalized}\n{expires_at}"));
        if !constant_time_eq(signature.as_bytes(), expected.as_bytes()) {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.unauthorized", &[])));
        }
        if device_id == "local" {
            return Ok(RemoteDeviceIdentity {
                device_id: "local".into(),
                name: "Local".into(),
                scope: RemoteScope::Client.as_str().into(),
            });
        }
        if !self.state.lock().is_enabled() {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.disabled", &[])));
        }
        let device = self.env.service.remote.find_device_by_id(device_id).await?;
        self.verify_active_device(device, now, Some(RemoteScope::Client), false)
    }
}

impl RemoteAuth for Remote {
    fn is_enabled(&self) -> bool {
        self.state.lock().is_enabled()
    }

    fn verify_bearer(self: Arc<Self>, token: String) -> BoxFuture<'static, Result<RemoteDeviceIdentity, ApiError>> {
        Box::pin(async move { self.verify_bearer_inner(&token).await })
    }

    fn verify_signed_media_url(
        self: Arc<Self>,
        path: String,
        device_id: String,
        expires_at: Millis,
        signature: String,
    ) -> BoxFuture<'static, Result<RemoteDeviceIdentity, ApiError>> {
        Box::pin(async move { self.verify_signed_media_url_inner(&path, &device_id, expires_at, &signature).await })
    }
}
