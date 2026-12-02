//! `memory list|search|create|delete`.

use clap::Subcommand;
use vibevalley_protocol::{Memory, MemoryCreateInput, MemoryDeleteInput, MemoryListInput, MemorySearchInput, ops};

use crate::client::{Client, Done};
use crate::output::{call_op, line, lines_of, mutate_msg, mutate_op, one_line, subcommand_group};

subcommand_group!(MemoryCmd => MemoryAction);

#[derive(Debug, Subcommand)]
pub enum MemoryAction {
    /// List memories stored for an agent
    #[command(after_help = "Examples:\n  vibevalley memory list docs")]
    List {
        /// Agent profile id
        agent: String,
    },
    /// Search memories across agents
    #[command(after_help = "Examples:\n  vibevalley memory search release checklist --agent docs")]
    Search {
        /// Search terms
        #[arg(required = true, num_args = 1..)]
        words: Vec<String>,
        /// Filter by agent profile id
        #[arg(long)]
        agent: Option<String>,
        /// Filter by repository name
        #[arg(long)]
        repo: Option<String>,
    },
    /// Record a new memory for an agent
    #[command(after_help = "Examples:\n  vibevalley memory create docs 'write docs in plain English'")]
    Create {
        /// Agent profile id
        agent: String,
        /// Memory text
        #[arg(required = true, num_args = 1..)]
        words: Vec<String>,
        /// Scope memory to a repository
        #[arg(long)]
        repo: Option<String>,
        /// Idempotency key
        #[arg(long)]
        key: Option<String>,
    },
    /// Delete a stored memory
    #[command(after_help = "Examples:\n  vibevalley memory delete docs m1 --dry-run")]
    Delete {
        /// Agent profile id
        agent: String,
        /// Memory id
        memory: String,
    },
}

fn format_memory_line(id: &str, agent: &str, kind: &str, repo: Option<&str>, text: &str) -> String {
    let repo = repo.map(|r| format!("[{r}]")).unwrap_or_default();
    line(&[id, &format!("@{agent}"), kind, &repo, &one_line(text)])
}

fn memory_line(memory: &Memory) -> String {
    format_memory_line(&memory.id, &memory.agent, memory.kind.as_str(), memory.repo.as_deref(), &memory.text)
}

pub async fn run(client: &Client, cmd: MemoryCmd) -> Done {
    match cmd.action {
        MemoryAction::List { agent } => call_op::<ops::MemoryList>(client, &MemoryListInput { agent }, |list| lines_of(&list.memories, memory_line)).await,
        MemoryAction::Search { words, agent, repo } => {
            let input = MemorySearchInput {
                text: Some(words.join(" ")),
                agent,
                repo,
            };
            call_op::<ops::MemorySearch>(client, &input, |hits| {
                lines_of(&hits.found, |m| {
                    format_memory_line(&m.id, &m.agent, m.kind.as_str(), m.repo.as_deref(), &m.text)
                })
            })
            .await
        }
        MemoryAction::Create { agent, words, repo, key } => {
            let request = MemoryCreateInput {
                agent,
                text: words.join(" "),
                repo,
                request_key: key,
                ..Default::default()
            };
            mutate_op::<ops::MemoryCreate>(client, "memory create", &request, memory_line).await
        }
        MemoryAction::Delete { agent, memory } => {
            let msg = format!("deleted {memory}");
            mutate_msg::<ops::MemoryDelete>(client, "memory delete", &MemoryDeleteInput { agent, memory }, msg).await
        }
    }
}
