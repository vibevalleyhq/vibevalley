//! Pure, agent-agnostic MCP server configuration specification types.
//!
//! Coding-agent-specific installation and probing live outside this crate (in OAR).

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};

/// Transport configuration describing how an MCP client reaches a server.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "camelCase")]
pub enum McpTransportSpec {
    #[serde(rename_all = "camelCase")]
    StreamableHttp {
        url: String,
        #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
        headers: BTreeMap<String, String>,
        #[serde(default)]
        stateless: bool,
    },
}

/// Named MCP server configuration entry.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct McpServerConfig {
    pub name: String,
    pub transport: McpTransportSpec,
}

impl McpServerConfig {
    pub fn streamable_http(name: impl Into<String>, url: impl Into<String>, stateless: bool) -> Self {
        Self {
            name: name.into(),
            transport: McpTransportSpec::StreamableHttp {
                url: url.into(),
                headers: BTreeMap::new(),
                stateless,
            },
        }
    }

    pub fn with_header(mut self, key: impl Into<String>, value: impl Into<String>) -> Self {
        let McpTransportSpec::StreamableHttp { ref mut headers, .. } = self.transport;
        headers.insert(key.into(), value.into());
        self
    }
}
