pub mod db;
pub mod graph;
pub mod lexer;
pub mod parser;
pub(crate) mod parser_core;
pub mod render;
pub mod shapes;
pub mod tokens;
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{FlowDb, FlowDbOptions};
pub use render::{FlowVariant, render_flowchart};
pub use shapes::{canonical_shape, is_valid_shape};

impl_diagram_spec!(
    FlowchartDiagram,
    DiagramType::Flowchart,
    supports_math = true,
    parse = |src, ctx| {
        let mut db = FlowDb::new(FlowDbOptions {
            max_edges: Some(ctx.max_edges),
            inherit_dir: ctx.config.flowchart.inherit_dir,
            direction: None,
        });
        if let Some(title) = ctx.title
            && !title.is_empty()
        {
            db.title = Some(title.to_string());
        }
        parser::parse_flowchart(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::Flowchart(db))
    }
);
