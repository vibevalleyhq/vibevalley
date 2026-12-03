pub mod abnf;
pub mod common;
pub mod db;
pub mod ebnf;
pub mod ir;
pub mod peg;
pub mod render;
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use types::{Notation, RailroadModel, RailroadNode, RailroadRule};

impl_diagram_spec!(
    RailroadDiagram,
    DiagramType::Railroad,
    parse = |src, ctx| {
        let model = db::parse_railroad(src, ctx.title, ctx.origin)?;
        Ok(ParsedModel::Railroad(model))
    }
);
