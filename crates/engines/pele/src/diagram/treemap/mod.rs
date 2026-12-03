pub mod format;
pub mod layout;
pub mod model;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use model::{TreemapItem, TreemapModel, TreemapNode};

impl_diagram_spec!(
    TreemapDiagram,
    DiagramType::Treemap,
    parse = |src, ctx| {
        let ast = parser::parse_treemap(src, ctx.origin)?;
        let model = model::build_treemap(ast, ctx.title);
        Ok(ParsedModel::Treemap(model))
    }
);
