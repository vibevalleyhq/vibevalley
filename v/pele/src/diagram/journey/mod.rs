pub mod db;
pub mod lexer;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{JourneyModel, JourneyTask, journey_actors};

impl_diagram_spec!(
    JourneyDiagram,
    DiagramType::Journey,
    parse = |src, ctx| {
        let mut db = JourneyModel::new();
        db.title = ctx.title.map(str::to_string);
        parser::parse_journey(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::Journey(db))
    }
);
