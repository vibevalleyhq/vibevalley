//! Central auditable authorization policy for the server gateway.
//!
//! Unifies `CallerContext`, `CallerPrincipal`, `RemoteScope`, endpoint/subscription `can`
//! allowlists, and remote/media actions under one [`GatewayPolicy`] implementing
//! [`vibevalley_kit::auth::Policy`].

use vibevalley_kit::auth::{AuthDenied, Decision, Gate, Policy};
use vibevalley_protocol::{ApiError, BizCode, Caller, Envelope, RemotePlatform, SCOPE_REMOTE_CLIENT, SCOPE_REMOTE_MACHINE};

use crate::context::api::{CallerContext, CallerPrincipal, refusal};

/// Typed scope carried by paired remote devices.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RemoteScope {
    Client,
    Machine,
}

impl RemoteScope {
    pub fn parse(raw: &str) -> Option<Self> {
        match raw {
            SCOPE_REMOTE_CLIENT => Some(Self::Client),
            SCOPE_REMOTE_MACHINE => Some(Self::Machine),
            _ => None,
        }
    }

    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Client => SCOPE_REMOTE_CLIENT,
            Self::Machine => SCOPE_REMOTE_MACHINE,
        }
    }

    pub const fn for_platform(platform: RemotePlatform) -> Self {
        match platform {
            RemotePlatform::Machine | RemotePlatform::Sandbox => Self::Machine,
            RemotePlatform::Ios | RemotePlatform::Android | RemotePlatform::Cli | RemotePlatform::Other => Self::Client,
        }
    }
}

/// Every principal/scope-gated action evaluated by [`GatewayPolicy`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum GatewayAction<'a> {
    /// Invoke an RPC endpoint (`EndpointId` or `NativeEndpointId`) with its `can` caller allowlist.
    InvokeEndpoint { op: &'a str, can: &'a [Caller] },
    /// Open a streaming subscription with its `can` caller allowlist.
    Subscribe { name: &'a str, can: &'a [Caller] },
    /// Access client-scoped HTTP routes (slices, live SSE, signed media/attachments).
    ClientScope,
    /// Access the machine-scoped WebSocket tunnel (`/api/v1/machine/ws`).
    MachineScope,
    /// Manage remote access lifecycle (enable, disable, create pairing code, revoke device).
    ManageRemote,
    /// Exchange a one-time pairing code for a device token, enforcing any bound scope.
    PairDevice {
        bound: Option<RemoteScope>,
        requested: Option<RemoteScope>,
    },
    /// Rotate the calling paired remote device's bearer token.
    RotateDeviceToken,
    /// Mint a short-lived HMAC-signed media URL.
    SignMedia,
}

/// Single fail-closed authorization policy for all gateway entry points.
#[derive(Debug, Default, Clone, Copy)]
pub struct GatewayPolicy;

impl GatewayPolicy {
    fn check_endpoint(ctx: &CallerContext, op: &str, can: &[Caller]) -> Decision {
        if matches!(ctx.principal, CallerPrincipal::LocalAnonymous) {
            return if op == "server.health.get" {
                Decision::allow()
            } else {
                Decision::deny(format!("{op} requires a local authentication token"))
            };
        }
        if ctx.caller != Caller::User && !can.contains(&ctx.caller) {
            return Decision::deny(format!("{op} is not for the {:?}", ctx.caller));
        }
        if ctx.caller != Caller::Remote {
            return Decision::allow();
        }
        match &ctx.principal {
            CallerPrincipal::RemotePairing => {
                if op == "remote.pair.exchange" {
                    Decision::allow()
                } else {
                    Decision::deny(format!("{op} requires an authenticated remote device"))
                }
            }
            CallerPrincipal::RemoteDevice { scope, .. } => match RemoteScope::parse(scope) {
                Some(RemoteScope::Client) => Decision::allow(),
                Some(RemoteScope::Machine) => {
                    if matches!(op, "remote.whoami" | "remote.device.rotate" | "server.health.get") {
                        Decision::allow()
                    } else {
                        Decision::deny(format!("remote scope `{scope}` does not permit {op}"))
                    }
                }
                None => Decision::deny(format!("unknown remote scope `{scope}` for {op}")),
            },
            CallerPrincipal::LocalOwner | CallerPrincipal::LocalAnonymous | CallerPrincipal::Connector { .. } => {
                Decision::deny(format!("invalid remote principal for {op}"))
            }
        }
    }

    fn has_client_scope(ctx: &CallerContext) -> bool {
        if matches!(ctx.principal, CallerPrincipal::LocalAnonymous | CallerPrincipal::RemotePairing) {
            return false;
        }
        ctx.caller != Caller::Remote
            || matches!(&ctx.principal, CallerPrincipal::RemoteDevice { scope, .. } if RemoteScope::parse(scope) == Some(RemoteScope::Client))
    }

    fn check_subscribe(ctx: &CallerContext, name: &str, can: &[Caller]) -> Decision {
        if ctx.caller != Caller::User && !can.contains(&ctx.caller) {
            return Decision::deny(format!("{name} is not for the {:?}", ctx.caller));
        }
        if !Self::has_client_scope(ctx) {
            return Decision::deny(format!("remote scope does not permit subscription {name}"));
        }
        Decision::allow()
    }
}

impl Policy<CallerContext, GatewayAction<'_>> for GatewayPolicy {
    fn check(&self, ctx: &CallerContext, action: &GatewayAction<'_>) -> Decision {
        match action {
            GatewayAction::InvokeEndpoint { op, can } => Self::check_endpoint(ctx, op, can),
            GatewayAction::Subscribe { name, can } => Self::check_subscribe(ctx, name, can),
            GatewayAction::ClientScope => {
                if Self::has_client_scope(ctx) {
                    Decision::allow()
                } else {
                    Decision::deny("forbidden")
                }
            }
            GatewayAction::MachineScope => match &ctx.principal {
                CallerPrincipal::RemoteDevice { scope, .. } if RemoteScope::parse(scope) == Some(RemoteScope::Machine) => Decision::allow(),
                _ => Decision::deny(format!("machine WebSocket requires `{SCOPE_REMOTE_MACHINE}` scope")),
            },
            GatewayAction::ManageRemote => {
                if ctx.caller == Caller::User && matches!(ctx.principal, CallerPrincipal::LocalOwner) {
                    Decision::allow()
                } else {
                    Decision::deny("remote management requires local owner")
                }
            }
            GatewayAction::PairDevice { bound, requested } => {
                if !matches!(ctx.principal, CallerPrincipal::RemotePairing | CallerPrincipal::LocalOwner) {
                    return Decision::deny("pairing exchange requires a pairing or local owner principal");
                }
                match (bound, requested) {
                    (Some(b), Some(r)) if b != r => Decision::deny(format!("requested scope {:?} is not allowed for this pairing code", r.as_str())),
                    _ => Decision::allow(),
                }
            }
            GatewayAction::RotateDeviceToken => match &ctx.principal {
                CallerPrincipal::RemoteDevice { .. } => Decision::allow(),
                _ => Decision::deny("device token rotation requires a paired remote device"),
            },
            GatewayAction::SignMedia => match &ctx.principal {
                CallerPrincipal::LocalOwner => Decision::allow(),
                CallerPrincipal::RemoteDevice { device_id, scope } if !device_id.is_empty() && RemoteScope::parse(scope) == Some(RemoteScope::Client) => {
                    Decision::allow()
                }
                _ => Decision::deny("caller cannot sign media URLs"),
            },
        }
    }
}

/// Maps a Ring-0 [`AuthDenied`] into a protocol [`ApiError`] with [`BizCode::Forbidden`].
pub fn auth_denied_to_api_error(denied: AuthDenied) -> ApiError {
    ApiError::new(BizCode::Forbidden, denied.0.into_owned())
}

/// Authorizes `action` for `ctx` via [`GatewayPolicy`], returning a [`BizCode::Forbidden`] [`ApiError`] on denial.
pub fn authorize_api(ctx: &CallerContext, action: &GatewayAction<'_>) -> Result<(), ApiError> {
    Gate::authorize(&GatewayPolicy, ctx, action).map_err(auth_denied_to_api_error)
}

/// Authorizes `action` for `ctx` via [`GatewayPolicy`], returning a refusal [`Envelope`] on denial.
pub fn authorize_envelope(ctx: &CallerContext, action: &GatewayAction<'_>) -> Option<Envelope> {
    Gate::authorize(&GatewayPolicy, ctx, action)
        .err()
        .map(|err| refusal(BizCode::Forbidden, err.0.into_owned()))
}

/// Builds a minimal [`CallerContext`] from a [`CallerPrincipal`] for service methods that only receive the principal.
pub fn principal_context(principal: &CallerPrincipal) -> CallerContext {
    let caller = match principal {
        CallerPrincipal::RemotePairing | CallerPrincipal::RemoteDevice { .. } => Caller::Remote,
        CallerPrincipal::LocalOwner | CallerPrincipal::LocalAnonymous | CallerPrincipal::Connector { .. } => Caller::User,
    };
    CallerContext {
        caller,
        principal: principal.clone(),
        client: None,
        trace_id: String::new(),
    }
}

#[cfg(test)]
mod tests {
    use vibevalley_kit::auth::Gate;
    use vibevalley_protocol::{Caller, EndpointId, SCOPE_REMOTE_CLIENT, SCOPE_REMOTE_MACHINE, SubscriptionId};

    use super::*;

    fn ctx(caller: Caller, principal: CallerPrincipal) -> CallerContext {
        CallerContext {
            caller,
            principal,
            client: None,
            trace_id: String::new(),
        }
    }

    fn all_principals() -> [(&'static str, CallerContext); 8] {
        [
            ("local_owner", ctx(Caller::User, CallerPrincipal::LocalOwner)),
            ("local_anon", ctx(Caller::User, CallerPrincipal::LocalAnonymous)),
            ("remote_pairing", ctx(Caller::Remote, CallerPrincipal::RemotePairing)),
            (
                "remote_client",
                ctx(
                    Caller::Remote,
                    CallerPrincipal::RemoteDevice {
                        device_id: "dev-1".into(),
                        scope: SCOPE_REMOTE_CLIENT.into(),
                    },
                ),
            ),
            (
                "remote_client_empty_id",
                ctx(
                    Caller::Remote,
                    CallerPrincipal::RemoteDevice {
                        device_id: String::new(),
                        scope: SCOPE_REMOTE_CLIENT.into(),
                    },
                ),
            ),
            (
                "remote_machine",
                ctx(
                    Caller::Remote,
                    CallerPrincipal::RemoteDevice {
                        device_id: "mach-1".into(),
                        scope: SCOPE_REMOTE_MACHINE.into(),
                    },
                ),
            ),
            (
                "remote_unknown_scope",
                ctx(
                    Caller::Remote,
                    CallerPrincipal::RemoteDevice {
                        device_id: "bad-1".into(),
                        scope: "remote:admin".into(),
                    },
                ),
            ),
            ("connector_local", ctx(Caller::User, CallerPrincipal::Connector { app: "slack".into() })),
        ]
    }

    #[test]
    fn matrix_client_machine_manage_rotate_sign_media() {
        let principals = all_principals();

        let cases: &[(&str, GatewayAction<'_>, &[&str])] = &[
            (
                "client_scope",
                GatewayAction::ClientScope,
                &["local_owner", "remote_client", "remote_client_empty_id", "connector_local"],
            ),
            ("machine_scope", GatewayAction::MachineScope, &["remote_machine"]),
            ("manage_remote", GatewayAction::ManageRemote, &["local_owner"]),
            (
                "rotate_device_token",
                GatewayAction::RotateDeviceToken,
                &["remote_client", "remote_client_empty_id", "remote_machine", "remote_unknown_scope"],
            ),
            ("sign_media", GatewayAction::SignMedia, &["local_owner", "remote_client"]),
            (
                "pair_device_unbound",
                GatewayAction::PairDevice {
                    bound: None,
                    requested: Some(RemoteScope::Client),
                },
                &["local_owner", "remote_pairing"],
            ),
            (
                "pair_device_bound_match",
                GatewayAction::PairDevice {
                    bound: Some(RemoteScope::Machine),
                    requested: Some(RemoteScope::Machine),
                },
                &["local_owner", "remote_pairing"],
            ),
            (
                "pair_device_bound_mismatch",
                GatewayAction::PairDevice {
                    bound: Some(RemoteScope::Client),
                    requested: Some(RemoteScope::Machine),
                },
                &[],
            ),
        ];

        for (case_name, action, expected_allowed) in cases {
            for (principal_name, caller_ctx) in &principals {
                let allowed = Gate::allows(&GatewayPolicy, caller_ctx, action);
                let should_allow = expected_allowed.contains(principal_name);
                assert_eq!(
                    allowed, should_allow,
                    "policy mismatch for action={case_name} principal={principal_name}: expected allow={should_allow}"
                );
                if !should_allow {
                    let err = authorize_api(caller_ctx, action).unwrap_err();
                    assert_eq!(err.biz_code, BizCode::Forbidden);
                }
            }
        }
    }

    #[test]
    fn matrix_invoke_endpoint_and_subscribe() {
        let principals = all_principals();
        let issue_list = EndpointId::IssueList.spec();
        let setting_update = EndpointId::SettingUpdate.spec();
        let whoami = EndpointId::RemoteWhoami.spec();
        let health = EndpointId::ServerHealthGet.spec();
        let pair_exchange = EndpointId::RemotePairExchange.spec();
        let sub_channel = SubscriptionId::ChannelReports.spec();

        let cases: &[(&str, GatewayAction<'_>, &[&str])] = &[
            (
                "ep_issue_list",
                GatewayAction::InvokeEndpoint {
                    op: issue_list.op,
                    can: issue_list.can,
                },
                &["local_owner", "remote_client", "remote_client_empty_id", "connector_local"],
            ),
            (
                "ep_setting_update",
                GatewayAction::InvokeEndpoint {
                    op: setting_update.op,
                    can: setting_update.can,
                },
                &["local_owner", "connector_local"],
            ),
            (
                "ep_remote_whoami",
                GatewayAction::InvokeEndpoint {
                    op: whoami.op,
                    can: whoami.can,
                },
                &["local_owner", "remote_client", "remote_client_empty_id", "remote_machine", "connector_local"],
            ),
            (
                "ep_server_health",
                GatewayAction::InvokeEndpoint {
                    op: health.op,
                    can: health.can,
                },
                &[
                    "local_owner",
                    "local_anon",
                    "remote_client",
                    "remote_client_empty_id",
                    "remote_machine",
                    "connector_local",
                ],
            ),
            (
                "ep_pair_exchange",
                GatewayAction::InvokeEndpoint {
                    op: pair_exchange.op,
                    can: pair_exchange.can,
                },
                &["local_owner", "remote_pairing", "remote_client", "remote_client_empty_id", "connector_local"],
            ),
            (
                "sub_channel_reports",
                GatewayAction::Subscribe {
                    name: sub_channel.name,
                    can: sub_channel.can,
                },
                &["local_owner", "remote_client", "remote_client_empty_id", "connector_local"],
            ),
        ];

        for (case_name, action, expected_allowed) in cases {
            for (principal_name, caller_ctx) in &principals {
                let allowed = Gate::allows(&GatewayPolicy, caller_ctx, action);
                let should_allow = expected_allowed.contains(principal_name);
                assert_eq!(
                    allowed, should_allow,
                    "policy mismatch for action={case_name} principal={principal_name}: expected allow={should_allow}"
                );
                if !should_allow {
                    let env = authorize_envelope(caller_ctx, action).expect("must return refusal envelope");
                    assert_eq!(env.biz_code, BizCode::Forbidden.code());
                }
            }
        }
    }

    #[test]
    fn remote_caller_with_non_remote_principal_is_rejected_fail_closed() {
        let issue_list = EndpointId::IssueList.spec();
        let action = GatewayAction::InvokeEndpoint {
            op: issue_list.op,
            can: issue_list.can,
        };
        for bad_principal in [
            CallerPrincipal::LocalOwner,
            CallerPrincipal::LocalAnonymous,
            CallerPrincipal::Connector { app: "slack".into() },
        ] {
            let bad = ctx(Caller::Remote, bad_principal);
            assert!(Gate::denies(&GatewayPolicy, &bad, &action));
            assert!(Gate::denies(&GatewayPolicy, &bad, &GatewayAction::ClientScope));
            assert!(Gate::denies(&GatewayPolicy, &bad, &GatewayAction::ManageRemote));
        }
    }

    #[test]
    fn remote_scope_roundtrip_and_platform_defaults() {
        assert_eq!(RemoteScope::parse(SCOPE_REMOTE_CLIENT), Some(RemoteScope::Client));
        assert_eq!(RemoteScope::parse(SCOPE_REMOTE_MACHINE), Some(RemoteScope::Machine));
        assert_eq!(RemoteScope::parse(""), None);
        assert_eq!(RemoteScope::parse("remote:admin"), None);

        assert_eq!(RemoteScope::for_platform(RemotePlatform::Machine), RemoteScope::Machine);
        assert_eq!(RemoteScope::for_platform(RemotePlatform::Sandbox), RemoteScope::Machine);
        assert_eq!(RemoteScope::for_platform(RemotePlatform::Ios), RemoteScope::Client);
        assert_eq!(RemoteScope::for_platform(RemotePlatform::Android), RemoteScope::Client);
        assert_eq!(RemoteScope::for_platform(RemotePlatform::Cli), RemoteScope::Client);
        assert_eq!(RemoteScope::for_platform(RemotePlatform::Other), RemoteScope::Client);
    }
}
