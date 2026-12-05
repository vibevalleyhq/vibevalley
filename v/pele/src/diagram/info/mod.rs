pub mod model;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use model::InfoModel;

impl_diagram_spec!(
    InfoDiagram,
    DiagramType::Info,
    parse = |src, ctx| {
        let ast = parser::parse_info(src, ctx.origin)?;
        let model = model::build_info(ast, ctx.title);
        Ok(ParsedModel::Info(model))
    }
);
