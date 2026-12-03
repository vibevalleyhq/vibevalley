pub mod boundaries;
pub mod model;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use model::{CynefinDomain, CynefinItem, CynefinModel, CynefinTransition, DomainName};

impl_diagram_spec!(
    CynefinDiagram,
    DiagramType::Cynefin,
    parse = |src, ctx| {
        let ast = parser::parse_cynefin(src, ctx.origin)?;
        let model = model::build_cynefin(ast, ctx.title);
        Ok(ParsedModel::Cynefin(model))
    }
);
