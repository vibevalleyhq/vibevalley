pub mod db;
pub mod parser;
pub mod render;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{BranchDb, CherryPickDb, CommitDb, CommitType, GitCommit, GitDbParseProvider, GitModel, MergeDb, build_git, parse_statement, populate};
pub use parser::{CommitTypeName, GitDirection, GitGraphAst, StatementAst, parse_git};

impl_diagram_spec!(
    GitGraphDiagram,
    DiagramType::GitGraph,
    parse = |src, ctx| {
        let ast = parser::parse_git(src, ctx.origin)?;
        let model = db::build_git(&ast, ctx.config, ctx.title)?;
        Ok(ParsedModel::GitGraph(model))
    }
);
