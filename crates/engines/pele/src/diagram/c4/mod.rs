pub mod db;
pub mod layout;
pub mod lexer;
pub mod parser;
pub mod render;
pub mod route;
pub mod tokens;
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::C4Db;
pub use types::{C4Attr, C4Boundary, C4Element, C4ElementRef, C4Named, C4Rel, C4RelKind, C4Shape};

impl_diagram_spec!(
    C4Diagram,
    DiagramType::C4,
    parse = |src, ctx| {
        let mut db = C4Db::new();
        if let Some(title) = ctx.title
            && !title.is_empty()
        {
            db.title = Some(title.to_string());
        }
        parser::parse_c4(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::C4(db))
    }
);
