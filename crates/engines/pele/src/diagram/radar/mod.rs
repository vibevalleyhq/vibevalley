pub mod model;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use model::{Graticule, RadarAxis, RadarCurve, RadarModel, RadarOptions};

impl_diagram_spec!(
    RadarDiagram,
    DiagramType::Radar,
    parse = |src, ctx| {
        let ast = parser::parse_radar(src, ctx.origin)?;
        let model = model::build_radar(ast, ctx.title)?;
        Ok(ParsedModel::Radar(model))
    }
);
