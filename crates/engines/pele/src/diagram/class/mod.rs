pub mod db;
pub mod graph;
pub mod lexer;
pub mod markers;
pub mod members;
pub mod parser;
pub mod render;
pub mod tokens;
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::ClassDb;
pub use render::render_class;

impl_diagram_spec!(
    ClassDiagram,
    DiagramType::Class,
    supports_math = true,
    parse = |src, ctx| {
        let mut db = ClassDb::new();
        if let Some(title) = ctx.title
            && !title.is_empty()
        {
            db.title = Some(title.to_string());
        }
        parser::parse_class_diagram(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::Class(db))
    }
);
