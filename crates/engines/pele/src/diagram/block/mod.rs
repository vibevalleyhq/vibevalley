pub mod arrows;
pub mod db;
pub mod layout;
pub mod lexer;
pub mod parser;
pub mod render;
pub mod tokens;
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::BlockDb;
pub use render::render_block;

impl_diagram_spec!(
    BlockDiagram,
    DiagramType::Block,
    supports_math = true,
    parse = |src, ctx| {
        let mut db = BlockDb::new();
        if let Some(title) = ctx.title
            && !title.is_empty()
        {
            db.title = Some(title.to_string());
        }
        parser::parse_block(src, &mut db, ctx.origin)?;
        db.validate_columns()?;
        Ok(ParsedModel::Block(db))
    }
);
