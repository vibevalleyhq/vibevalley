pub mod db;
pub mod outline;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{MindmapModel, MindmapNode};

impl_diagram_spec!(
    MindmapDiagram,
    DiagramType::Mindmap,
    supports_math = true,
    parse = |src, ctx| {
        let mut db = db::MindmapDb::new(ctx.title.map(str::to_string));
        parser::parse_mindmap(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::Mindmap(db.finish()))
    }
);
