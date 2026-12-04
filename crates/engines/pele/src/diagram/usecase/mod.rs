pub mod db;
pub mod graph;
pub mod json;
pub mod lexer;
pub mod parser;
pub mod render;
pub mod tokens;
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use render::render_usecase;
pub use types::UsecaseModel;

impl_diagram_spec!(
    UsecaseDiagram,
    DiagramType::Usecase,
    supports_math = true,
    parse = |src, ctx| {
        let model = parser::parse_usecase(src, ctx.title, ctx.origin)?;
        Ok(ParsedModel::Usecase(model))
    }
);
