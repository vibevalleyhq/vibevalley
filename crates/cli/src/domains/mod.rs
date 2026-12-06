//! Top-level CLI parser and exhaustive domain dispatcher.

pub mod collab;
pub mod content;
pub mod debug;
pub mod infra;
pub mod team;
pub mod work;

use clap::{Parser, Subcommand};

use crate::auth::Secret;
use crate::client::{Client, Done};

/// Local CLI for the VibeValley workbench server.
#[derive(Debug, Parser)]
#[command(
    name = "vibevalley",
    version,
    arg_required_else_help = true,
    subcommand_required = true,
    propagate_version = false,
    disable_help_subcommand = true
)]
pub struct Cli {
    /// Server base URL (defaults to VIBEVALLEY_SERVER, <home>/auth.json, <home>/server.json, or the channel port)
    #[arg(long, global = true, value_name = "URL")]
    pub server: Option<String>,
    /// Bearer token for remote authentication (defaults to VIBEVALLEY_REMOTE_TOKEN or <home>/auth.json)
    #[arg(long, global = true, value_name = "TOKEN")]
    pub token: Option<Secret>,
    /// Preview what a mutating command would do without changing state
    #[arg(long, global = true)]
    pub dry_run: bool,
    /// Print raw protocol JSON instead of human-readable text
    #[arg(long, global = true)]
    pub json: bool,
    #[command(subcommand)]
    pub command: Command,
}

macro_rules! domain_commands {
    ($($(#[$meta:meta])* $variant:ident($cmd_ty:ty) => $runner:path),* $(,)?) => {
        #[derive(Debug, Subcommand)]
        pub enum Command {
            $($(#[$meta])* $variant($cmd_ty),)*
        }

        pub async fn run(client: &Client, command: Command) -> Done {
            match command {
                $(Command::$variant(cmd) => $runner(client, cmd).await,)*
            }
        }
    };
}

domain_commands!(
    /// Manage issues, transitions, reviews, diffs, and watches
    Issue(work::issue::IssueCmd) => work::issue::run,
    /// Inspect and stop worker execution sessions
    Session(work::session::SessionCmd) => work::session::run,
    /// Manage repositories and submit pull requests
    Repo(work::repo::RepoCmd) => work::repo::run,
    /// Schedule recurring or one-shot jobs
    Cron(work::cron::CronCmd) => work::cron::run,
    /// Manage worker and orchestrator agent profiles
    Agent(team::agent::AgentCmd) => team::agent::run,
    /// Inspect and refresh coding runtimes
    Runtime(team::runtime::RuntimeCmd) => team::runtime::run,
    /// Manage agent memories
    Memory(team::memory::MemoryCmd) => team::memory::run,
    /// List, create, pin, and message channels
    Channel(collab::channel::ChannelCmd) => collab::channel::run,
    /// Talk to the server orchestrator in a channel
    Chat(collab::chat::ChatCmd) => collab::chat::run,
    /// Manage notes, block docs, multi-dimensional bases, canvases, and media
    Note(content::note::NoteCmd) => content::note::run,
    /// Inspect and render local Dolly motion scenes via v-dolly
    Dolly(content::dolly::DollyCmd) => content::dolly::run,
    /// Manage media library items
    Library(content::library::LibraryCmd) => content::library::run,
    /// Inspect media jobs and upload binary media inputs
    Media(content::media::MediaCmd) => content::media::run,
    /// Upload and download raw attachments
    Attachment(content::attachment::AttachmentCmd) => content::attachment::run,
    /// Snapshot or stream state slices from /api/v1/slice/<name>
    State(infra::state::StateCmd) => infra::state::run,
    /// Read, validate, and update server settings
    Setting(infra::setting::SettingCmd) => infra::setting::run,
    /// Manage CLI authentication credentials and active server identity
    Auth(infra::auth::AuthCmd) => infra::auth::run,
    /// Manage remote access listener, pairing codes, and paired devices
    Remote(infra::remote::RemoteCmd) => infra::remote::run,
    /// List execution machines and run the outbound machine daemon
    Machine(infra::machine::MachineCmd) => infra::machine::run,
    /// Verify home, server, SSE slice stream, runtimes, and model key
    Doctor(infra::doctor::DoctorCmd) => infra::doctor::run,
    /// Discover and live-debug running VibeValley instances over VDP
    Debug(debug::DebugCmd) => debug::run,
);
