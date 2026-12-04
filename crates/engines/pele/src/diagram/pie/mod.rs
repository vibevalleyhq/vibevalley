pub mod model;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use model::PieModel;

impl_diagram_spec!(
    PieDiagram,
    DiagramType::Pie,
    parse = |src, ctx| {
        let ast = parser::parse_pie(src, ctx.origin)?;
        let model = model::build_pie(ast, ctx.title)?;
        Ok(ParsedModel::Pie(model))
    }
);
