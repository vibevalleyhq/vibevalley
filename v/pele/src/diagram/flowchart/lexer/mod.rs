mod initial;
mod links;
mod scan;
mod states;

use super::tokens::FlowToken;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum FlowDialect {
    Flowchart,
    Agentflow,
}

pub type FlowTokens = crate::diagram::common::OwnedTokens<FlowToken>;

pub struct AgentTokens {
    pub types: Vec<FlowToken>,
    pub texts: Vec<String>,
    pub starts: Vec<usize>,
    /// Four numbers per token matching Jison: first_line, first_col, last_line, last_col.
    /// Lines start at 1, columns at 0.
    pub locs: Vec<usize>,
}

pub fn tokenize(src: &str) -> FlowTokens {
    let out = scan::Lexer::new(src, FlowDialect::Flowchart).run();
    FlowTokens {
        types: out.types,
        texts: out.texts,
        starts: out.starts,
    }
}

pub fn tokenize_agentflow(src: &str) -> AgentTokens {
    scan::Lexer::new(src, FlowDialect::Agentflow).run()
}
