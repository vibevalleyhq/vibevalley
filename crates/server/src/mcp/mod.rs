//! The helpers' MCP door (`gateway/mcp`): JSON-RPC over `POST /mcp` backed by
//! `vibevalley-mcp` (SEP-2575 stateless core, SEP-2640 Skills over MCP, and
//! legacy `initialize` compatibility).

mod door;
mod skills;

pub use door::Mcp;
