pub mod db;
pub mod layout;
pub mod lexer;
pub mod parser;
pub mod render;
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{VennDb, normalize_text};
pub use types::{VennModel, VennStyle, VennSubset, VennText};

impl_diagram_spec!(
    VennDiagram,
    DiagramType::Venn,
    parse = |src, ctx| {
        let mut db = VennDb::new();
        if let Some(title) = ctx.title
            && !title.is_empty()
        {
            db.set_diagram_title(title.to_string());
        }
        parser::parse_venn(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::Venn(db.into_model()))
    }
);
