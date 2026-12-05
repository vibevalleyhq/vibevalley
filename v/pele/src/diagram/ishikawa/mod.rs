pub mod db;
pub mod lexer;
pub mod parser;
pub mod render;
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use types::{IshikawaModel, IshikawaNode};

impl_diagram_spec!(
    IshikawaDiagram,
    DiagramType::Ishikawa,
    parse = |src, ctx| {
        let mut db = db::IshikawaDb::new(ctx.title.map(str::to_string));
        parser::parse_ishikawa(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::Ishikawa(db.finish()))
    }
);
