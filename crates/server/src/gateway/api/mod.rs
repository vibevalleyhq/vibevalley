//! The in-process server contract. `gateway::bridge` and `gateway::http`
//! serve views and external clients through [`Server`] and [`GatewayPorts`].
//! Payloads, slices, and events are VibeValley's protocol JSON.

pub use crate::context::api::*;
pub use crate::log::{InvokeObserver, SharedInvokeObserver};

mod dispatch;
pub mod media;
pub mod policy;
pub mod rpc;

pub use dispatch::{BridgeRpc, ClientRpc, Server, ServerExt};
pub(crate) use dispatch::{GatewayMeta, flush_and_snapshot_json, flush_and_subscribe_slice, open_subscription_channel};
pub use policy::{GatewayAction, GatewayPolicy, RemoteScope, authorize_api, authorize_envelope, principal_context};
pub use rpc::{decode, handle, handle_sync, handle_void, ok_json};
pub(crate) use rpc::{handle_boxed, handle_sync_boxed, handle_void_boxed, ok_boxed, ok_fut_boxed, ok_try_boxed, run_rpc};
