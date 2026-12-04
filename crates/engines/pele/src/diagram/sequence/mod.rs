pub mod actors;
pub mod colors;
pub mod db;
pub mod lexer;
pub mod parser;
pub mod render;
pub mod tokens;
pub mod types;

use crate::detect::DiagramType;
use crate::diagram::{ParsedModel, impl_diagram_spec};

pub use db::{SeqDb, SeqDbOptions};
pub use render::{is_line_message, number_messages, render_sequence};

impl_diagram_spec!(
    SequenceDiagram,
    DiagramType::Sequence,
    supports_math = true,
    parse = |src, ctx| {
        let mut db = SeqDb::new(SeqDbOptions {
            wrap: ctx.config.wrap,
            sequence_wrap: ctx.config.sequence.wrap,
        });
        if let Some(title) = ctx.title
            && !title.is_empty()
        {
            db.set_diagram_title(title);
        }
        parser::parse_sequence(src, &mut db, ctx.origin)?;
        Ok(ParsedModel::Sequence(db))
    }
);
