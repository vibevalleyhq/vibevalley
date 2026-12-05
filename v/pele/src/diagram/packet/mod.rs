pub mod model;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use model::{PacketBlock, PacketModel};

impl_diagram_spec!(
    PacketDiagram,
    DiagramType::Packet,
    parse = |src, ctx| {
        let ast = parser::parse_packet(src, ctx.origin)?;
        let model = model::build_packet(ast, ctx.config, ctx.title)?;
        Ok(ParsedModel::Packet(model))
    }
);
