pub mod db;
pub mod lexer;
pub mod parser;
pub mod render;
pub mod tokens;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{PointStyle, QuadrantModel, QuadrantPoint, QuadrantText, QuadrantTextKind};

impl_diagram_spec!(
    QuadrantDiagram,
    DiagramType::QuadrantChart,
    parse = |src, ctx| {
        let mut model = QuadrantModel::new();
        model.title = ctx.title.map(str::to_string);
        parser::parse_quadrant(src, &mut model, ctx.origin)?;
        Ok(ParsedModel::QuadrantChart(model))
    }
);
