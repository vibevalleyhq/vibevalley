//! `agent list|create|update|delete`.

use clap::{ArgAction, Subcommand, ValueEnum};
use vibevalley_protocol::{
    Agent, AgentDeleteInput, AgentExecutionMode, AgentRole, Build, Head, Look, OrchestratorLook, Outfit, PersonaMode, Species, Toolset, ops,
};

use crate::client::{Client, Done, Failure, exit};
use crate::output::{line, list_op_empty, mutate_msg, mutate_op, subcommand_group};

#[derive(Debug, Clone, Copy, ValueEnum)]
pub enum RoleArg {
    Worker,
    Orchestrator,
}

vibevalley_kit::mirror_enum!(impl From<RoleArg> for AgentRole { Worker, Orchestrator });
subcommand_group!(AgentCmd => AgentAction);

#[derive(Debug, Subcommand)]
pub enum AgentAction {
    /// List agent profiles
    #[command(after_help = "Examples:\n  vibevalley agent list")]
    List,
    /// Create a new agent profile
    #[command(after_help = "Examples:\n  vibevalley agent create fox --runtime claude")]
    Create {
        /// Display name for the agent
        name: String,
        /// Coding runtime id
        #[arg(long, default_value = "vibevalley")]
        runtime: String,
        /// Agent role
        #[arg(long, value_enum, default_value_t = RoleArg::Worker)]
        role: RoleArg,
        /// One-sentence responsibility summary
        #[arg(long, default_value = "")]
        duty: String,
        /// Model name override
        #[arg(long, default_value = "")]
        model: String,
        /// Reasoning effort override
        #[arg(long, default_value = "")]
        effort: String,
    },
    /// Update fields on an existing agent profile
    #[command(after_help = "Examples:\n  vibevalley agent update docs --duty 'Maintain docs' --enabled true")]
    Update {
        /// Agent profile id
        agent: String,
        /// New display name
        #[arg(long)]
        name: Option<String>,
        /// New coding runtime id
        #[arg(long)]
        runtime: Option<String>,
        /// New responsibility summary
        #[arg(long)]
        duty: Option<String>,
        /// New model override
        #[arg(long)]
        model: Option<String>,
        /// New reasoning effort override
        #[arg(long)]
        effort: Option<String>,
        /// Enable or disable the profile (true or false)
        #[arg(long, action = ArgAction::Set)]
        enabled: Option<bool>,
    },
    /// Delete an agent profile
    #[command(after_help = "Examples:\n  vibevalley agent delete docs --dry-run")]
    Delete {
        /// Agent profile id
        agent: String,
    },
}

fn agent_line(agent: &Agent) -> String {
    line(&[
        &agent.code,
        &agent.id,
        &agent.name,
        agent.role.as_str(),
        agent.mode.as_str(),
        &agent.runtime,
        if agent.enabled { "" } else { "off" },
    ])
}

fn default_look(role: AgentRole) -> Look {
    Look {
        orchestrator: (role == AgentRole::Orchestrator).then_some(OrchestratorLook::Farmer),
        species: (role == AgentRole::Worker).then_some(Species::Fox),
        outfit: (role == AgentRole::Worker).then_some(Outfit::Farmer),
        build: Build::Biped,
        head: Head::Rounded,
        body: String::new(),
        trim: String::new(),
        hat: String::new(),
        eye: String::new(),
        avatar: None,
    }
}

pub async fn run(client: &Client, cmd: AgentCmd) -> Done {
    match cmd.action {
        AgentAction::List => list_op_empty::<ops::AgentList, _>(client, "", agent_line).await,
        AgentAction::Create {
            name,
            runtime,
            role,
            duty,
            model,
            effort,
        } => {
            let role: AgentRole = role.into();
            let profile = Agent {
                id: String::new(),
                code: String::new(),
                name,
                role,
                mode: AgentExecutionMode::Managed,
                duty,
                enabled: true,
                runtime,
                machine_id: None,
                model,
                effort,
                persona: String::new(),
                persona_mode: PersonaMode::Append,
                skills: vec![],
                toolsets: Toolset::defaults_for(role),
                mcp_servers: vec![],
                disallowed_tools: vec![],
                env: Default::default(),
                workdir: String::new(),
                tags: vec![],
                look: default_look(role),
                voice: None,
                from: None,
            };
            mutate_op::<ops::AgentCreate>(client, "agent create", &profile, agent_line).await
        }
        AgentAction::Update {
            agent,
            name,
            runtime,
            duty,
            model,
            effort,
            enabled,
        } => {
            if name.is_none() && runtime.is_none() && duty.is_none() && model.is_none() && effort.is_none() && enabled.is_none() {
                return Err(Failure::usage("MissingArgument", "provide at least one field to update"));
            }
            let mut profile = client
                .ask::<ops::AgentList>(&())
                .await?
                .into_iter()
                .find(|a| a.id == agent)
                .ok_or_else(|| Failure::new(exit::MISSING, "Missing", format!("agent {agent:?} not found")))?;
            profile.name = name.unwrap_or(profile.name);
            profile.runtime = runtime.unwrap_or(profile.runtime);
            profile.duty = duty.unwrap_or(profile.duty);
            profile.model = model.unwrap_or(profile.model);
            profile.effort = effort.unwrap_or(profile.effort);
            profile.enabled = enabled.unwrap_or(profile.enabled);
            mutate_op::<ops::AgentUpdate>(client, "agent update", &profile, agent_line).await
        }
        AgentAction::Delete { agent } => {
            let msg = format!("deleted {agent}");
            mutate_msg::<ops::AgentDelete>(client, "agent delete", &AgentDeleteInput { id: agent }, msg).await
        }
    }
}
