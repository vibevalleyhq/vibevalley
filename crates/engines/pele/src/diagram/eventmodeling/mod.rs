pub mod model;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use model::{EmBox, EmLane, EmNote, EmRelation, EmSpecification, EntityKind, EventModelingModel, LaneGroup};

impl_diagram_spec!(
    EventModelingDiagram,
    DiagramType::EventModeling,
    keep_comments = true,
    parse = |src, ctx| {
        let ast = parser::parse_event_model(src, ctx.origin)?;
        let model = model::build_event_model(ast, src, ctx.title, ctx.origin)?;
        Ok(ParsedModel::EventModeling(model))
    }
);
