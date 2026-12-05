pub mod db;
pub mod lexer;
pub mod parser;
pub mod render;
pub mod ticks;
pub mod tokens;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{DataPoint, Orientation, Plot, PlotKind, XyAxis, XyChartModel, XyText, XyTextKind};

impl_diagram_spec!(
    XyChartDiagram,
    DiagramType::XyChart,
    section = "xyChart",
    parse = |src, ctx| {
        let mut model = XyChartModel::new();
        model.title = ctx.title.map(str::to_string);
        parser::parse_xychart(src, &mut model, ctx.origin)?;
        Ok(ParsedModel::XyChart(model))
    }
);
