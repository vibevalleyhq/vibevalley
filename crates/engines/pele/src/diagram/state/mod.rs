pub mod db;
pub mod graph;
pub mod lexer;
pub mod parser;
pub mod render;
pub mod tokens;
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::StateDb;
pub use graph::{EdgePattern, StateEdge, StateGraph, StateNode, StateNodeShape, StateNodeType};
pub use render::render_state;

impl_diagram_spec!(
    StateDiagram,
    DiagramType::State,
    supports_math = true,
    parse = |src, ctx| {
        let mut db = StateDb::new();
        if let Some(title) = ctx.title
            && !title.is_empty()
        {
            db.title = Some(title.to_string());
        }
        parser::parse_state(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::State(db))
    }
);
