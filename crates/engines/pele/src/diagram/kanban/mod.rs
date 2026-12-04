pub mod db;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{KanbanModel, KanbanNode, KanbanSection};

impl_diagram_spec!(
    KanbanDiagram,
    DiagramType::Kanban,
    supports_math = true,
    parse = |src, ctx| {
        let mut db = db::KanbanDb::new(ctx.title.map(str::to_string));
        parser::parse_kanban(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::Kanban(db.finish()))
    }
);
