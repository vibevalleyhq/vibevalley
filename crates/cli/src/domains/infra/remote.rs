//! `remote status|enable|disable|code|revoke`: manage the server's remote access listener, pairing codes, and paired devices.

use clap::Subcommand;
use serde_json::json;
use vibevalley_protocol::{RemoteDeviceRevokeRequest, RemoteDeviceSummary, RemoteEnableRequest, RemotePairCode, RemoteStatus, ops};

use crate::client::{Client, Done, decode_failure, no_dry_run};
use crate::output::{call_op_empty, line, minute_of, mutate_msg, mutate_op, non_empty_opt, subcommand_group};

subcommand_group!(RemoteCmd => RemoteAction);

#[derive(Debug, Subcommand)]
pub enum RemoteAction {
    /// Show remote listener status, LAN / Tailscale addresses, and paired devices
    #[command(after_help = "Examples:\n  vibevalley remote status\n  vibevalley remote status --json")]
    Status,
    /// Enable and start the authenticated remote HTTP listener
    #[command(after_help = "Examples:\n  vibevalley remote enable\n  vibevalley remote enable --bind 127.0.0.1 --port 8890")]
    Enable {
        /// Optional bind IP address (defaults to Tailscale IPv4, detected LAN IPv4, or 127.0.0.1)
        #[arg(long)]
        bind: Option<String>,
        /// Optional listening port
        #[arg(long)]
        port: Option<u16>,
    },
    /// Disable and stop the remote HTTP listener
    #[command(after_help = "Examples:\n  vibevalley remote disable")]
    Disable,
    /// Mint a one-time 6-character pairing code and deep-link pair URL
    #[command(after_help = "Examples:\n  vibevalley remote code\n  vibevalley remote code --scope remote:runtime --json")]
    Code {
        /// Optional requested Bearer token scope (e.g. remote:default or remote:runtime)
        #[arg(long)]
        scope: Option<String>,
    },
    /// Revoke a paired remote device by id
    #[command(after_help = "Examples:\n  vibevalley remote revoke dev_01abc...")]
    Revoke {
        /// Paired device id to revoke
        device_id: String,
    },
}

fn device_line(dev: &RemoteDeviceSummary) -> String {
    let state = if dev.revoked_at.is_some() { "revoked" } else { "active" };
    line(&[&dev.id, &dev.name, dev.platform.as_str(), &dev.scope, state])
}

fn status_text(status: &RemoteStatus) -> String {
    let mut lines = vec![line(&[
        "remote",
        if status.enabled { "enabled" } else { "disabled" },
        if status.listening { "listening" } else { "stopped" },
        status.url.as_deref().unwrap_or(""),
    ])];
    if let Some(addr) = &status.bind_addr {
        lines.push(line(&["bind", &format!("{addr}:{}", status.port)]));
    }
    if let Some(lan_ip) = &status.lan_ip {
        lines.push(line(&["lan", lan_ip]));
    }
    if status.tailscale_online {
        lines.push(line(&[
            "tailscale",
            "online",
            status.tailscale_ip.as_deref().unwrap_or(""),
            status.tailscale_host.as_deref().unwrap_or(""),
        ]));
    } else {
        lines.push(line(&["tailscale", "offline"]));
    }
    lines.extend(status.devices.iter().map(|dev| format!("  {}", device_line(dev))));
    lines.join("\n")
}

fn pair_code_text(code: &RemotePairCode) -> String {
    let expires = minute_of(code.expires_at);
    let mut lines = vec![
        line(&["code", &code.code]),
        line(&["expires", &expires]),
        line(&["url", &code.url]),
        line(&["pair-url", &code.pair_url]),
    ];
    if let Some(scope) = &code.scope {
        lines.push(line(&["scope", scope]));
    }
    lines.join("\n")
}

pub async fn run(client: &Client, cmd: RemoteCmd) -> Done {
    match cmd.action {
        RemoteAction::Status => call_op_empty::<ops::RemoteStatus>(client, status_text).await,
        RemoteAction::Enable { bind, port } => {
            let req = RemoteEnableRequest {
                bind_addr: bind,
                port,
                allow_lan: None,
            };
            mutate_op::<ops::RemoteEnable>(client, "remote enable", &req, status_text).await
        }
        RemoteAction::Disable => mutate_op::<ops::RemoteDisable>(client, "remote disable", &(), status_text).await,
        RemoteAction::Code { scope } => {
            if client.dry_run {
                return Err(no_dry_run("remote code"));
            }
            let code: RemotePairCode = match non_empty_opt(scope, "--scope")? {
                Some(scope) => {
                    let raw_val = client.ask_raw("remote.pair.create", &json!({ "scope": scope })).await?;
                    serde_json::from_value(raw_val).map_err(decode_failure)?
                }
                None => client.ask::<ops::RemotePairCreate>(&()).await?,
            };
            client.output.show(&code, pair_code_text);
            Ok(())
        }
        RemoteAction::Revoke { device_id } => {
            let id = non_empty_opt(Some(device_id), "DEVICE_ID")?.unwrap_or_default();
            let msg = format!("revoked {id}");
            mutate_msg::<ops::RemoteDeviceRevoke>(client, "remote revoke", &RemoteDeviceRevokeRequest { id }, msg).await
        }
    }
}
