pub mod db;
pub mod lexer;
pub mod parser;
pub mod render;
pub(crate) mod scan;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{TimelineDirection, TimelineModel, TimelinePeriod};

impl_diagram_spec!(
    TimelineDiagram,
    DiagramType::Timeline,
    parse = |src, ctx| {
        let mut db = TimelineModel::new();
        db.title = ctx.title.map(str::to_string);
        parser::parse_timeline(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::Timeline(db))
    }
);
