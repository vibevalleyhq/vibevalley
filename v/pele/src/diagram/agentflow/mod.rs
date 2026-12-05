pub mod color_slots;
pub mod db;
pub mod diagnostics;
pub mod graph;
pub mod lexer {
    pub use crate::diagram::flowchart::lexer::{AgentTokens, tokenize_agentflow as tokenize};
}
pub mod parser;
pub mod render;
pub mod shapes;
pub mod tokens {
    pub use crate::diagram::flowchart::tokens::FlowToken as AgentToken;
}
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{AgentflowDb, AgentflowDbOptions, is_tool_definition};
pub use graph::{AgentGraph, GraphEdge, GraphNode, build_agent_graph};
pub use render::{PALETTE, render_agentflow};

impl_diagram_spec!(
    AgentflowDiagram,
    DiagramType::Agentflow,
    keep_comments = true,
    parse = |src, ctx| {
        let mut db = AgentflowDb::new(AgentflowDbOptions {
            max_edges: Some(ctx.max_edges),
            inherit_dir: ctx.config.flowchart.inherit_dir,
            direction: None,
            line_offset: ctx.line_offset,
        });
        if let Some(title) = ctx.title
            && !title.is_empty()
        {
            db.title = Some(title.to_string());
        }
        parser::parse_agentflow(src, &mut db, false, ctx.origin)?;
        let graph = build_agent_graph(&mut db, PALETTE, ctx.config.flowchart.curve.as_deref());
        db.cached_graph = Some(graph);
        Ok(ParsedModel::Agentflow(Box::new(db)))
    }
);
