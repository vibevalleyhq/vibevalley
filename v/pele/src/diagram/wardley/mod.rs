pub mod builder;
pub mod model;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use builder::{
    Flow, SourceStrategy, WardleyAnnotation, WardleyAxesConfig, WardleyBuildResult, WardleyBuilder, WardleyCoord, WardleyForce, WardleyLink, WardleyNode,
    WardleyNodeClass, WardleyNote, WardleyPipeline, WardleySize, WardleyTrend,
};
pub use model::WardleyModel;

impl_diagram_spec!(
    WardleyDiagram,
    DiagramType::Wardley,
    section = "wardley-beta",
    parse = |src, ctx| {
        let ast = parser::parse_wardley(src, ctx.origin)?;
        let model = model::build_wardley(ast, ctx.title)?;
        Ok(ParsedModel::Wardley(model))
    }
);
