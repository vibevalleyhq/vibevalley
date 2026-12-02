//! `runtime list|refresh`.

use clap::Subcommand;
use vibevalley_protocol::{Installation, RuntimeInfo, RuntimeRefreshInput, ops};

use crate::client::{Client, Done};
use crate::output::{list_op_empty, mutate_op, subcommand_group};

subcommand_group!(RuntimeCmd => RuntimeAction);

#[derive(Debug, Subcommand)]
pub enum RuntimeAction {
    /// List available coding runtimes and installation status
    #[command(after_help = "Examples:\n  vibevalley runtime list")]
    List,
    /// Re-probe a runtime's installation and capabilities
    #[command(after_help = "Examples:\n  vibevalley runtime refresh claude")]
    Refresh {
        /// Runtime id
        runtime: String,
    },
}

fn runtime_line(runtime: &RuntimeInfo) -> String {
    let state = match &runtime.installation {
        Installation::Available(a) => format!("{} {}", a.version.as_deref().unwrap_or_default(), a.command).trim().to_string(),
        Installation::Unsupported(failure) if failure.sign_in_command.is_some() => "login_required".into(),
        Installation::NotFound(_) => "not_found".into(),
        Installation::Checking(_) => "checking".into(),
        Installation::Unsupported(_) => "unsupported".into(),
    };
    format!("{}  {state}", runtime.id)
}

pub async fn run(client: &Client, cmd: RuntimeCmd) -> Done {
    match cmd.action {
        RuntimeAction::List => list_op_empty::<ops::RuntimeList, _>(client, "", runtime_line).await,
        RuntimeAction::Refresh { runtime } => {
            mutate_op::<ops::RuntimeRefresh>(client, "runtime refresh", &RuntimeRefreshInput { id: runtime }, runtime_line).await
        }
    }
}
