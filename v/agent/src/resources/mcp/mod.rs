//! MCP servers an agent profile attaches, their tools offered to the model
//! as `server__tool`: stdio and streamable HTTP servers, 120 s for connecting
//! and for each call, an unreachable server reported (not fatal), results
//! flattened to text.
mod client;

use std::collections::BTreeMap;
use std::sync::Arc;

use serde::Deserialize;
use serde_json::Value;

use self::client::Client;
use crate::ToolSpec;
use crate::ai::CancelToken;
use crate::tools::{Tool, ToolContext, ToolOutput};
use v_core::core::fault::{ErrorClass, Reportable};
use v_oar::BoxFuture;

#[derive(Debug, thiserror::Error)]
pub enum McpError {
    #[error("aborted by the user")]
    Cancelled,
    #[error("timed out")]
    TimedOut,
    #[error("{path}: {source}")]
    ReadConfig {
        path: String,
        #[source]
        source: std::io::Error,
    },
    #[error("{message}")]
    InvalidConfig {
        message: String,
        #[source]
        source: serde_json::Error,
    },
    #[error("invalid MCP header name: {0}")]
    InvalidHeaderName(String),
    #[error("invalid MCP header value for {0}")]
    InvalidHeaderValue(String),
    #[error(transparent)]
    Spawn(#[from] std::io::Error),
    #[error(transparent)]
    Initialize(#[from] Box<rmcp::service::ClientInitializeError>),
    #[error(transparent)]
    Service(#[from] rmcp::ServiceError),
}

impl Reportable for McpError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::Cancelled | Self::TimedOut | Self::Initialize(_) | Self::Service(_) => ErrorClass::Unavailable,
            Self::InvalidConfig { .. } | Self::InvalidHeaderName(_) | Self::InvalidHeaderValue(_) => ErrorClass::InvalidInput,
            Self::ReadConfig { source, .. } | Self::Spawn(source) => ErrorClass::from_io_kind(source.kind()),
        }
    }
}

/// `mcp.json` as VibeValley and Claude Code write it.
#[derive(Debug, Clone, Default, Deserialize)]
pub struct McpConfig {
    #[serde(rename = "mcpServers", default)]
    pub servers: BTreeMap<String, McpServerConfig>,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(untagged)]
pub enum McpServerConfig {
    Stdio {
        command: String,
        #[serde(default)]
        args: Vec<String>,
        #[serde(default)]
        env: BTreeMap<String, String>,
        #[serde(default)]
        cwd: Option<String>,
    },
    Http {
        url: String,
        #[serde(default)]
        headers: BTreeMap<String, String>,
    },
}

impl McpConfig {
    pub fn read(path: &std::path::Path) -> Result<McpConfig, McpError> {
        let text = std::fs::read_to_string(path).map_err(|source| McpError::ReadConfig {
            path: path.display().to_string(),
            source,
        })?;
        serde_json::from_str(&text).map_err(|source| {
            let path_str = path.display().to_string();
            let err_str = source.to_string();
            let message = crate::prompts::render(&crate::prompts::prompts().mcp.invalid_config, &[("path", &path_str), ("err", &err_str)]);
            McpError::InvalidConfig { message, source }
        })
    }
}

/// The server's name first, only characters function names allow.
pub fn tool_name(server: &str, tool: &str) -> String {
    format!("{server}__{tool}")
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() || c == '_' || c == '-' { c } else { '_' })
        .take(64)
        .collect()
}

/// Text of an MCP result's content blocks.
pub fn content_text(content: &[Value]) -> String {
    let parts: Vec<String> = content
        .iter()
        .map(|block| match block["type"].as_str().unwrap_or_default() {
            "text" => block["text"].as_str().unwrap_or_default().to_string(),
            "image" => "[image]".into(),
            "audio" => "[audio]".into(),
            "resource_link" => "[resource_link]".into(),
            "resource" => match (block.pointer("/resource/text"), block.pointer("/resource/uri")) {
                (Some(Value::String(t)), _) if !t.is_empty() => t.clone(),
                (_, Some(Value::String(u))) => format!("[{u}]"),
                _ => crate::prompts::prompts().mcp.resource_placeholder.clone(),
            },
            _ => String::new(),
        })
        .collect();
    parts.join("\n").trim().to_string()
}

/// Connected servers. Dropping it and its tools closes them.
pub struct McpHub {
    tools: Vec<McpTool>,
    /// Servers that could not offer their tools, with why.
    pub failures: Vec<(String, String)>,
}

impl McpHub {
    /// Each configured server connects and enumerates independently on the Tokio runtime.
    pub async fn connect(config: &McpConfig) -> McpHub {
        if config.servers.is_empty() {
            return McpHub {
                tools: vec![],
                failures: vec![],
            };
        }
        let entries: Vec<(usize, String, McpServerConfig)> = config
            .servers
            .iter()
            .enumerate()
            .map(|(idx, (name, cfg))| (idx, name.clone(), cfg.clone()))
            .collect();
        let mut set = tokio::task::JoinSet::new();
        for (idx, name, cfg) in entries {
            set.spawn(async move {
                let outcome = async {
                    let client = Arc::new(Client::connect(cfg).await?);
                    let mut tools = Vec::new();
                    for tool in client.tools().await? {
                        let remote = tool.name.into_owned();
                        if remote.is_empty() {
                            continue;
                        }
                        let description = tool.description.as_deref().unwrap_or_default();
                        tools.push(McpTool {
                            spec: ToolSpec {
                                name: tool_name(&name, &remote),
                                description: format!("（{name}）{description}"),
                                parameters: Value::Object((*tool.input_schema).clone()),
                            },
                            server: name.clone(),
                            remote,
                            read_only: tool.annotations.and_then(|a| a.read_only_hint).unwrap_or(false),
                            client: client.clone(),
                        });
                    }
                    Ok::<_, McpError>(tools)
                }
                .await;
                (idx, name, outcome)
            });
        }
        let mut results: Vec<(usize, String, Result<Vec<McpTool>, McpError>)> = Vec::new();
        while let Some(joined) = set.join_next().await {
            if let Ok(item) = joined {
                results.push(item);
            }
        }
        results.sort_by_key(|(idx, _, _)| *idx);
        let mut hub = McpHub {
            tools: vec![],
            failures: vec![],
        };
        for (_, name, outcome) in results {
            match outcome {
                Ok(tools) => hub.tools.extend(tools),
                Err(why) => {
                    let why_str = why.to_string();
                    hub.failures.push((
                        name.clone(),
                        crate::prompts::render(&crate::prompts::prompts().mcp.connect_failed, &[("name", &name), ("why", &why_str)]),
                    ));
                }
            }
        }
        hub
    }

    pub fn tools(&self) -> Vec<Box<dyn Tool>> {
        self.tools.iter().cloned().map(|tool| Box::new(tool) as Box<dyn Tool>).collect()
    }
}

#[derive(Clone)]
struct McpTool {
    spec: ToolSpec,
    server: String,
    remote: String,
    read_only: bool,
    client: Arc<Client>,
}

impl Tool for McpTool {
    fn is_mcp(&self) -> bool {
        true
    }

    fn spec(&self) -> ToolSpec {
        self.spec.clone()
    }

    fn replay_safe(&self) -> bool {
        self.read_only
    }

    fn execute<'a>(&'a self, args: &'a Value) -> BoxFuture<'a, ToolOutput> {
        Box::pin(async move {
            let never = CancelToken::never();
            self.call(args, &never).await
        })
    }

    fn execute_with_context<'a>(&'a self, args: &'a Value, ctx: &'a ToolContext) -> BoxFuture<'a, ToolOutput> {
        Box::pin(self.call(args, &ctx.cancel))
    }
}

impl McpTool {
    async fn call(&self, args: &Value, cancel: &CancelToken) -> ToolOutput {
        let arguments = args.as_object().cloned().unwrap_or_default();
        match self.client.call(self.remote.clone(), arguments, cancel).await {
            Err(e) => {
                let err_str = e.to_string();
                ToolOutput::error(crate::prompts::render(
                    &crate::prompts::prompts().mcp.call_failed,
                    &[("server", &self.server), ("remote", &self.remote), ("err", &err_str)],
                ))
            }
            Ok(result) => {
                let content: Vec<_> = match result.content.iter().map(serde_json::to_value).collect::<Result<_, _>>() {
                    Ok(blocks) => blocks,
                    Err(e) => return ToolOutput::error(e.to_string()),
                };
                let mut text = content_text(&content);
                if text.is_empty() {
                    text = result
                        .structured_content
                        .as_ref()
                        .map(Value::to_string)
                        .unwrap_or_else(|| crate::prompts::prompts().mcp.empty_content.clone());
                }
                if result.is_error == Some(true) {
                    ToolOutput::error(text)
                } else {
                    ToolOutput::ok(text)
                }
            }
        }
    }
}
