use std::net::{IpAddr, Ipv4Addr, SocketAddr};
use std::num::NonZeroUsize;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use parking_lot::Mutex;
use tokio::sync::Mutex as AsyncMutex;
use vibevalley_i18n::t;
use vibevalley_kit::cache::LruCache;
use vibevalley_kit::net::gateway::remote::{
    PairingConfig, PairingError, PairingStore, build_pair_deep_link, generate_prefixed_token, hash_token, verify_token_format,
};
use vibevalley_protocol::{
    ApiError, BizCode, Caller, Millis, RemoteDeviceRevokeRequest, RemoteDeviceSummary, RemoteEnableRequest, RemotePairCode, RemotePairExchangeRequest,
    RemotePairExchangeResult, RemotePlatform, RemoteStatus, RemoteWhoami, SCOPE_REMOTE_CLIENT, SCOPE_REMOTE_MACHINE,
};

use super::lan;
use super::tailscale::{self, TailscaleInfo};
use crate::context::Context;
use crate::gateway::api::{BoxFuture, CallerPrincipal, RemoteAccessConfig, RemoteAuth, RemoteConfigStore, RemoteDeviceIdentity, Server};
use crate::gateway::http::{Listener, is_allowed_remote_ip, is_remote_allow_all, serve_remote};

pub(super) const TOKEN_PREFIX: &str = "vv_dev_";
#[cfg(test)]
pub(super) const CODE_ALPHABET: &[u8; 32] = vibevalley_kit::net::gateway::remote::DEFAULT_PAIR_CODE_ALPHABET;
pub(super) const PAIR_CODE_LEN: usize = 6;
pub(super) const PAIR_CODE_TTL_MS: Millis = 5 * 60 * 1000;
const EXPIRED_CODE_RETENTION_MS: Millis = 30 * 60 * 1000;
pub(super) const MAX_ACTIVE_PAIR_CODES: usize = 8;
const MAX_RETAINED_EXPIRED_CODES: usize = 16;
pub(super) const RATE_LIMIT_WINDOW_MS: Millis = 60 * 1000;
const MAX_FAILED_ATTEMPTS: usize = 10;
pub(super) const LAST_SEEN_THROTTLE_MS: Millis = 60 * 1000;
const LAST_SEEN_CACHE_CAP: NonZeroUsize = NonZeroUsize::new(512).unwrap();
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
    vibevalley_protocol::home::default_port().saturating_add(100)
}

fn is_valid_scope(scope: &str) -> bool {
    matches!(scope, SCOPE_REMOTE_CLIENT | SCOPE_REMOTE_MACHINE)
}

pub(super) fn default_scope_for_platform(platform: RemotePlatform) -> &'static str {
    match platform {
        RemotePlatform::Machine | RemotePlatform::Sandbox => SCOPE_REMOTE_MACHINE,
        RemotePlatform::Ios | RemotePlatform::Android | RemotePlatform::Cli | RemotePlatform::Other => SCOPE_REMOTE_CLIENT,
    }
}

fn env_bind_addr() -> Option<String> {
    std::env::var("VIBEVALLEY_REMOTE_BIND")
        .ok()
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty())
}

/// Manages the optional remote HTTP listener, one-time pairing codes, and paired device tokens.
pub struct Remote {
    ctx: Arc<Context>,
    config_store: Arc<dyn RemoteConfigStore>,
    version: String,
    enabled: AtomicBool,
    lifecycle: AsyncMutex<()>,
    listener: Mutex<Option<Listener>>,
    pairing: Mutex<PairingStore<Option<String>>>,
    last_seen_cache: Mutex<LruCache<String, Millis>>,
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
    vibevalley_protocol::home::computer_name()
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

async fn probe_network_async() -> NetworkProbe {
    let tailscale = tailscale::probe_async().await;
    let lan_ip = lan::detect_lan_ipv4();
    NetworkProbe { tailscale, lan_ip }
}

pub(super) fn resolve_auto_bind_ip(ts: &TailscaleInfo, lan_ip: Option<&str>) -> IpAddr {
    if ts.online
        && let Some(ip) = ts.ipv4.as_deref().and_then(|s| s.parse::<IpAddr>().ok())
    {
        ip
    } else if let Some(ip) = lan_ip.and_then(|s| s.parse::<IpAddr>().ok()) {
        ip
    } else {
        IpAddr::V4(Ipv4Addr::LOCALHOST)
    }
}

/// Gracefully stops a running remote listener asynchronously without blocking Tokio workers.
async fn stop_listener_async(listener: Option<Listener>) {
    if let Some(live) = listener {
        live.shutdown().await;
    }
}

impl Remote {
    pub async fn open(ctx: Arc<Context>, config_store: Arc<dyn RemoteConfigStore>, version: String) -> Result<Arc<Self>, ApiError> {
        let persisted_enabled = config_store.get_remote_config().is_some_and(|cfg| cfg.enabled);
        Ok(Arc::new(Self {
            ctx,
            config_store,
            version,
            enabled: AtomicBool::new(persisted_enabled),
            lifecycle: AsyncMutex::new(()),
            listener: Mutex::new(None),
            pairing: Mutex::new(PairingStore::new(PAIRING_CONFIG)),
            last_seen_cache: Mutex::new(LruCache::new(LAST_SEEN_CACHE_CAP)),
        }))
    }

    #[cfg(test)]
    pub(super) fn pair_code_count(&self) -> usize {
        self.pairing.lock().len()
    }

    /// Starts the remote listener on boot only when persisted config has `enabled == true`.
    /// Failures (e.g. an offline Tailscale interface) log a warning without failing server boot.
    pub async fn restore_if_enabled_async(&self, server: Arc<dyn Server>) {
        let _guard = self.lifecycle.lock().await;
        let Some(cfg) = self.config_store.get_remote_config().filter(|c| c.enabled) else {
            return;
        };
        let requested_bind = cfg
            .bind_addr
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(String::from)
            .or_else(env_bind_addr);
        let ip = match requested_bind {
            Some(raw) => match raw.parse::<IpAddr>() {
                Ok(ip) => ip,
                Err(err) => {
                    tracing::warn!(bind_addr = raw, error = %err, "ignoring invalid persisted remote bind address");
                    return;
                }
            },
            None => {
                let probe = probe_network_async().await;
                resolve_auto_bind_ip(&probe.tailscale, probe.lan_ip.as_deref())
            }
        };
        let port = if cfg.port == 0 { default_remote_port() } else { cfg.port };
        let addr = SocketAddr::new(ip, port);
        match serve_remote(server, addr) {
            Ok(listener) => {
                *self.listener.lock() = Some(listener);
                self.enabled.store(true, Ordering::Release);
            }
            Err(err) => {
                tracing::warn!(%addr, error = %err, "remote listener could not bind on boot; staying enabled but not listening");
            }
        }
    }

    /// Stops the live remote listener without mutating persisted config.
    pub async fn close_async(&self) {
        let _guard = self.lifecycle.lock().await;
        let live = self.listener.lock().take();
        stop_listener_async(live).await;
    }

    pub async fn status_async(&self) -> Result<RemoteStatus, ApiError> {
        self.status_with_probe_async(probe_network_async().await).await
    }

    pub(super) async fn status_with_probe_async(&self, probe: NetworkProbe) -> Result<RemoteStatus, ApiError> {
        let cfg = self.config_store.get_remote_config();
        let devices = self.ctx.service.remote.list_devices().await?;
        let live_addr = self.listener.lock().as_ref().map(|l| (l.addr, l.url()));
        let enabled = self.enabled.load(Ordering::Acquire);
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

    pub async fn enable_async(&self, req: RemoteEnableRequest, server: Arc<dyn Server>) -> Result<RemoteStatus, ApiError> {
        self.enable_with_probe_async(req, server, probe_network_async().await).await
    }

    pub(super) async fn enable_with_probe_async(
        &self,
        req: RemoteEnableRequest,
        server: Arc<dyn Server>,
        probe: NetworkProbe,
    ) -> Result<RemoteStatus, ApiError> {
        let _guard = self.lifecycle.lock().await;
        let stored = self.config_store.get_remote_config();
        let requested_bind = req
            .bind_addr
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(String::from)
            .or_else(env_bind_addr);
        let ip = match requested_bind {
            Some(raw) => raw.parse::<IpAddr>().map_err(|e| bind_failed(&raw, e))?,
            None => resolve_auto_bind_ip(&probe.tailscale, probe.lan_ip.as_deref()),
        };
        let port = req
            .port
            .unwrap_or_else(|| stored.as_ref().map(|c| c.port).filter(|&p| p != 0).unwrap_or_else(default_remote_port));
        let target = SocketAddr::new(ip, port);
        if !is_allowed_remote_ip(target.ip()) && !is_remote_allow_all() {
            return Err(bind_failed(&target.to_string(), "address must be loopback, Tailscale, or private LAN"));
        }

        let current_addr = self.listener.lock().as_ref().map(|l| l.addr);
        if port != 0 && current_addr == Some(target) {
            self.config_store
                .save_remote_config(RemoteAccessConfig {
                    enabled: true,
                    bind_addr: Some(target.ip().to_string()),
                    port: target.port(),
                    updated_at: self.ctx.now(),
                })
                .await?;
            self.enabled.store(true, Ordering::Release);
            return self.status_with_probe_async(probe).await;
        }

        // Release an existing listener first if it holds the same port so re-binding does not collide.
        let need_drop_first = current_addr.is_some_and(|addr| addr.port() == port);
        if need_drop_first {
            let old = self.listener.lock().take();
            stop_listener_async(old).await;
        }

        let next = match serve_remote(server, target) {
            Ok(listener) => listener,
            Err(err) => {
                if need_drop_first {
                    self.enabled.store(false, Ordering::Release);
                    if let Err(save_err) = self
                        .config_store
                        .save_remote_config(RemoteAccessConfig {
                            enabled: false,
                            bind_addr: stored.as_ref().and_then(|c| c.bind_addr.clone()),
                            port: stored.as_ref().map(|c| c.port).unwrap_or_else(default_remote_port),
                            updated_at: self.ctx.now(),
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
                updated_at: self.ctx.now(),
            })
            .await?;
        let old = self.listener.lock().replace(next);
        stop_listener_async(old).await;
        self.enabled.store(true, Ordering::Release);
        self.status_with_probe_async(probe).await
    }

    pub async fn disable_async(&self) -> Result<RemoteStatus, ApiError> {
        let _guard = self.lifecycle.lock().await;
        let old = self.listener.lock().take();
        stop_listener_async(old).await;
        self.enabled.store(false, Ordering::Release);
        self.pairing.lock().clear_codes();
        let stored = self.config_store.get_remote_config();
        let bind_addr = stored.as_ref().and_then(|c| c.bind_addr.clone());
        let port = stored.as_ref().map(|c| c.port).filter(|&p| p != 0).unwrap_or_else(default_remote_port);
        self.config_store
            .save_remote_config(RemoteAccessConfig {
                enabled: false,
                bind_addr,
                port,
                updated_at: self.ctx.now(),
            })
            .await?;
        self.status_async().await
    }

    pub fn pair_create(&self) -> Result<RemotePairCode, ApiError> {
        self.pair_create_with_scope(None)
    }

    pub fn pair_create_with_scope(&self, scope: Option<&str>) -> Result<RemotePairCode, ApiError> {
        if !self.enabled.load(Ordering::Acquire) {
            return Err(ApiError::new(BizCode::Refused, t("server.remote.disabled", &[])));
        }
        let Some(url) = self.listener.lock().as_ref().map(Listener::url) else {
            return Err(ApiError::new(BizCode::Refused, t("server.remote.disabled", &[])));
        };
        let normalized_scope = match scope.map(str::trim).filter(|s| !s.is_empty()) {
            Some(s) if is_valid_scope(s) => Some(s.to_string()),
            Some(other) => {
                return Err(ApiError::new(BizCode::InvalidInput, format!("unsupported remote scope {other:?}")));
            }
            None => None,
        };

        let issued = self.pairing.lock().issue(self.ctx.now(), normalized_scope.clone());
        let pair_url = build_pair_url(&url, &issued.code, normalized_scope.as_deref());
        Ok(RemotePairCode {
            code: issued.code,
            pair_url,
            url,
            expires_at: issued.expires_at,
            scope: normalized_scope.or_else(|| Some(SCOPE_REMOTE_CLIENT.into())),
        })
    }

    pub async fn pair_exchange_async(&self, req: RemotePairExchangeRequest) -> Result<RemotePairExchangeResult, ApiError> {
        if !self.enabled.load(Ordering::Acquire) {
            return Err(ApiError::new(BizCode::Refused, t("server.remote.disabled", &[])));
        }

        let requested_scope = match req.scope.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            Some(s) if is_valid_scope(s) => Some(s.to_string()),
            Some(other) => {
                return Err(ApiError::new(BizCode::InvalidInput, format!("unsupported remote scope {other:?}")));
            }
            None => None,
        };

        let now = self.ctx.now();
        let entry_scope = self.pairing.lock().redeem(now, &req.code).map_err(|err| match err {
            PairingError::RateLimited => ApiError::new(BizCode::Refused, t("server.remote.rateLimited", &[])),
            PairingError::InvalidCode => ApiError::new(BizCode::AuthRefused, t("server.remote.invalidCode", &[])),
            PairingError::ExpiredCode => ApiError::new(BizCode::AuthRefused, t("server.remote.expiredCode", &[])),
        })?;

        let effective_scope = match (entry_scope, requested_scope) {
            (Some(bound), Some(requested)) if bound != requested => {
                return Err(ApiError::new(
                    BizCode::Forbidden,
                    format!("requested scope {requested:?} is not allowed for this pairing code"),
                ));
            }
            (Some(bound), _) => bound,
            (None, Some(requested)) => requested,
            (None, None) => default_scope_for_platform(req.platform).into(),
        };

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
            scope: effective_scope,
            created_at: now,
            last_seen_at: None,
            revoked_at: None,
        };
        self.ctx.service.remote.insert_device(&device, &token_hash).await.map_err(|err| {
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

    pub async fn revoke_device_async(&self, req: RemoteDeviceRevokeRequest) -> Result<(), ApiError> {
        let id = req.id.trim();
        if id.is_empty() || !self.ctx.service.remote.revoke_device(id, self.ctx.now()).await? {
            return Err(ApiError::new(BizCode::NotFound, t("server.remote.deviceNotFound", &[])));
        }
        self.last_seen_cache.lock().remove(id);
        Ok(())
    }

    pub async fn whoami_async(&self, principal: &CallerPrincipal, caller: Caller) -> Result<RemoteWhoami, ApiError> {
        let device = match principal {
            CallerPrincipal::RemoteDevice { device_id, .. } if !device_id.is_empty() => self.ctx.service.remote.find_device_by_id(device_id).await?,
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
            channel: vibevalley_protocol::home::current_channel().as_str().to_string(),
        })
    }

    async fn verify_bearer_inner_async(&self, token: &str) -> Result<RemoteDeviceIdentity, ApiError> {
        if !self.enabled.load(Ordering::Acquire) {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.disabled", &[])));
        }
        if !verify_token_format(token, TOKEN_PREFIX, 1) {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.unauthorized", &[])));
        }
        let hash = hash_token(token);
        let Some(device) = self.ctx.service.remote.find_device_by_token_hash(&hash).await? else {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.unauthorized", &[])));
        };
        if device.revoked_at.is_some() {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.revoked", &[])));
        }
        if !is_valid_scope(&device.scope) {
            return Err(ApiError::new(BizCode::Unauthorized, t("server.remote.unauthorized", &[])));
        }

        let now = self.ctx.now();
        let should_touch = {
            let mut cache = self.last_seen_cache.lock();
            match cache.get(&device.id) {
                Some(&prev) if now.saturating_sub(prev) < LAST_SEEN_THROTTLE_MS => false,
                _ => {
                    cache.insert(device.id.clone(), now);
                    true
                }
            }
        };
        if should_touch && let Err(err) = self.ctx.service.remote.touch_device_last_seen(&device.id, now).await {
            tracing::warn!(device_id = %device.id, error = %err, "failed to persist remote device last_seen_at");
        }

        Ok(RemoteDeviceIdentity {
            device_id: device.id,
            name: device.name,
            scope: device.scope,
        })
    }
}

impl RemoteAuth for Remote {
    fn is_enabled(&self) -> bool {
        self.enabled.load(Ordering::Acquire)
    }

    fn verify_bearer_async(self: Arc<Self>, token: String) -> BoxFuture<'static, Result<RemoteDeviceIdentity, ApiError>> {
        Box::pin(async move { self.verify_bearer_inner_async(&token).await })
    }
}
