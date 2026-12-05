pub mod db;
pub mod layout;
pub mod lexer;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{SankeyLink, SankeyModel, SankeyNode};
pub use layout::{Alignment, LayoutOptions, PlacedLink, PlacedNode, SankeyLayout, layout_sankey};

impl_diagram_spec!(
    SankeyDiagram,
    DiagramType::Sankey,
    parse = |src, ctx| {
        let mut model = SankeyModel::new();
        if let Some(title) = ctx.title
            && !title.is_empty()
        {
            model.title = Some(title.to_string());
        }
        let prepared = parser::prepare_text_for_parsing(src, None);
        parser::parse_sankey(&prepared, &mut model, Some(src), ctx.origin)?;
        Ok(ParsedModel::Sankey(model))
    }
);
