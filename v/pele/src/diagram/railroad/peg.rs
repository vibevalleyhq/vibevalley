use crate::detect::DiagramType;
use crate::diagram::common::{TokenBuilder, TokenReader, TokenStream, define_tok_enum};
use crate::error::{PeleError, SourceMap, syntax_error};

use super::common::{
    AltFrame, GrammarToks, ParsedGrammar, RrLexState, nonterminal, optional, parse_grammar, repetition, scan_rr_id, special, terminal,
    try_scan_rr_id_or_string, unescape,
};
use super::types::RailroadNode;

define_tok_enum!(enum Tok, tok_name {
    Keyword => "railroad-peg-beta",
    Arrow => "<-",
    Semicolon => ";",
    Slash => "/",
    And => "&",
    Not => "!",
    Question => "?",
    Star => "*",
    Plus => "+",
    Group => "(",
    GroupEnd => ")",
    Dot => ".",
    Title => "TITLE",
    AccTitle => "ACC_TITLE",
    AccDescr => "ACC_DESCR",
    Id => "PEG_ID",
    String => "PEG_STRING",
});

fn tokenize<'a>(src: &'a str, origin: Option<&'a SourceMap<'a>>) -> Result<TokenStream<'a, Tok>, PeleError> {
    let mut tb: TokenBuilder<'_, Tok> = TokenBuilder::new(src);
    let mut st = RrLexState::default();

    let bytes = src.as_bytes();
    let n = bytes.len();
    let mut p = 0usize;

    while p < n {
        let b = bytes[p];
        if b == b'r' && RrLexState::try_keyword(&mut tb, src, &mut p, "railroad-peg-beta", (Tok::Keyword, Tok::Id), scan_rr_id) {
            continue;
        }
        if b == b'<' && bytes.get(p + 1) == Some(&b'-') {
            tb.push(Tok::Arrow, p, p + 2);
            p += 2;
            continue;
        }
        let single = match b {
            b';' => Some(Tok::Semicolon),
            b'/' => Some(Tok::Slash),
            b'&' => Some(Tok::And),
            b'!' => Some(Tok::Not),
            b'?' => Some(Tok::Question),
            b'*' => Some(Tok::Star),
            b'+' => Some(Tok::Plus),
            b'(' => Some(Tok::Group),
            b')' => Some(Tok::GroupEnd),
            b'.' => Some(Tok::Dot),
            _ => None,
        };
        if let Some(tok) = single {
            tb.push(tok, p, p + 1);
            p += 1;
            continue;
        }
        if st.try_meta(&mut tb, src, &mut p, true, (Tok::Title, Tok::AccTitle, Tok::AccDescr))
            || try_scan_rr_id_or_string(&mut tb, src, &mut p, Tok::Id, Tok::String)
            || st.try_hidden(src, &mut p, false)
        {
            continue;
        }
        if b == b'#' {
            p += 1;
            while p < n && !matches!(bytes[p], b'\n' | b'\r') {
                p += 1;
            }
            continue;
        }
        return Err(syntax_error(DiagramType::Railroad, src, p, "", true, origin));
    }

    Ok(tb.finish())
}

fn predicate_label(node: &RailroadNode) -> String {
    match node {
        RailroadNode::Terminal(v) => format!("\"{v}\""),
        RailroadNode::NonTerminal(name) => name.clone(),
        RailroadNode::Special(text) => text.clone(),
        RailroadNode::Sequence(_) | RailroadNode::Choice(_) | RailroadNode::Optional(_) | RailroadNode::Repetition { .. } => "(...)".to_string(),
    }
}

type Frame<'a> = AltFrame<Option<&'a str>>;

fn definition(r: &mut TokenReader<'_, Tok>) -> Result<RailroadNode, PeleError> {
    let mut stack: Vec<Frame<'_>> = Vec::new();
    let mut top = Frame::new(None);

    loop {
        let mut operator = if matches!(r.kind(), Some(Tok::And | Tok::Not)) {
            Some(r.take())
        } else {
            None
        };
        let mut primary = match r.kind() {
            Some(Tok::String) => terminal(unescape(r.take())),
            Some(Tok::Id) => nonterminal(r.take().to_string()),
            Some(Tok::Dot) => special(r.take().to_string()),
            Some(Tok::Group) => {
                r.i += 1;
                stack.push(top);
                top = Frame::new(operator);
                continue;
            }
            _ => return Err(r.fail("a literal, a name, a dot, or an opening parenthesis")),
        };

        loop {
            let suffixed = match r.kind() {
                Some(Tok::Question) => {
                    r.i += 1;
                    optional(primary)
                }
                Some(Tok::Star) => {
                    r.i += 1;
                    repetition(primary, 0.0, f64::INFINITY)
                }
                Some(Tok::Plus) => {
                    r.i += 1;
                    repetition(primary, 1.0, f64::INFINITY)
                }
                _ => primary,
            };
            let prefixed = match operator {
                Some(op) => special(format!("{op}{}", predicate_label(&suffixed))),
                None => suffixed,
            };
            top.elements.push(prefixed);

            if r.kind() == Some(Tok::GroupEnd) && !stack.is_empty() {
                r.i += 1;
                operator = top.meta;
                primary = top.finish_choice();
                top = stack.pop().unwrap();
                continue;
            }
            match r.kind() {
                Some(Tok::Slash) => {
                    r.i += 1;
                    top.flush_sequence();
                }
                Some(Tok::And | Tok::Not | Tok::String | Tok::Id | Tok::Dot | Tok::Group) => {}
                _ => {
                    if stack.is_empty() {
                        return Ok(top.finish_choice());
                    }
                    return Err(r.fail("token of type ')'"));
                }
            }
            break;
        }
    }
}

pub fn parse_peg(src: &str, origin: Option<&SourceMap<'_>>) -> Result<ParsedGrammar, PeleError> {
    parse_grammar(
        tokenize(src, origin)?,
        origin,
        tok_name,
        GrammarToks {
            keyword: Tok::Keyword,
            title: Tok::Title,
            acc_title: Tok::AccTitle,
            acc_descr: Tok::AccDescr,
            name: Tok::Id,
            semicolon: Tok::Semicolon,
            unescape_title: true,
        },
        |r| r.expect(Tok::Arrow).map(|_| ()),
        definition,
    )
}
