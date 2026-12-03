pub mod db;
pub mod icons;
pub mod layout;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::ArchitectureDb;
pub use render::render_architecture;

impl_diagram_spec!(
    ArchitectureDiagram,
    DiagramType::Architecture,
    parse = |src, ctx| {
        let mut db = ArchitectureDb::new();
        if let Some(title) = ctx.title
            && !title.is_empty()
        {
            db.title = Some(title.to_string());
        }
        let ast = parser::parse_architecture(src, ctx.origin)?;
        db::populate(ast, &mut db)?;
        Ok(ParsedModel::Architecture(db))
    }
);
