pub mod box_drawing;
pub mod icons;
pub mod model;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use model::{NodeType, TreeNode, TreeViewModel};

impl_diagram_spec!(
    TreeViewDiagram,
    DiagramType::TreeView,
    parse = |src, ctx| {
        let ast = model::read_tree_view(src, ctx.origin)?;
        let model = model::build_tree_view(ast, ctx.title);
        Ok(ParsedModel::TreeView(model))
    }
);
