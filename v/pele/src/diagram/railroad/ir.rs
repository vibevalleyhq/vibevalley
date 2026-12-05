use crate::detect::DiagramType;
use crate::diagram::common::{TokenBuilder, TokenReader, TokenStream, define_tok_enum};
use crate::error::{PeleError, SourceMap, syntax_error};

use super::common::{
    GrammarToks, ParsedGrammar, RrLexState, choice, nonterminal, optional, parse_grammar, repetition, scan_rr_id, sequence, special, terminal,
    try_scan_rr_id_or_string, unescape,
};
use super::types::RailroadNode;

define_tok_enum!(enum Tok, tok_name {
    Keyword => "railroad-beta",
    Nonterminal => "nonterminal",
    ZeroOrMore => "zeroOrMore",
    OneOrMore => "oneOrMore",
    Sequence => "sequence",
    Optional => "optional",
    Terminal => "terminal",
    Special => "special",
    Choice => "choice",
    Equals => "=",
    Semicolon => ";",
    Open => "(",
    Comma => ",",
    Close => ")",
    Title => "TITLE",
    AccTitle => "ACC_TITLE",
    AccDescr => "ACC_DESCR",
    Id => "RR_ID",
    String => "RR_STRING",
});

const KEYWORDS: [(&str, Tok); 8] = [
    ("nonterminal", Tok::Nonterminal),
    ("zeroOrMore", Tok::ZeroOrMore),
    ("oneOrMore", Tok::OneOrMore),
    ("sequence", Tok::Sequence),
    ("optional", Tok::Optional),
    ("terminal", Tok::Terminal),
    ("special", Tok::Special),
    ("choice", Tok::Choice),
];

fn tokenize<'a>(src: &'a str, origin: Option<&'a SourceMap<'a>>) -> Result<TokenStream<'a, Tok>, PeleError> {
    let mut tb: TokenBuilder<'_, Tok> = TokenBuilder::new(src);
    let mut st = RrLexState::default();

    let bytes = src.as_bytes();
    let n = bytes.len();
    let mut p = 0usize;

    while p < n {
        let b = bytes[p];
        if b == b'r' && RrLexState::try_keyword(&mut tb, src, &mut p, "railroad-beta", (Tok::Keyword, Tok::Id), scan_rr_id) {
            continue;
        }
        let mut matched_kw = false;
        for &(word, tok) in &KEYWORDS {
            if b == word.as_bytes()[0] && src[p..].starts_with(word) {
                let w_end = p + word.len();
                let id_end = scan_rr_id(src, p).unwrap_or(0);
                let (actual_tok, actual_end) = if id_end > w_end { (Tok::Id, id_end) } else { (tok, w_end) };
                tb.push(actual_tok, p, actual_end);
                p = actual_end;
                matched_kw = true;
                break;
            }
        }
        if matched_kw {
            continue;
        }
        let single = match b {
            b'=' => Some(Tok::Equals),
            b';' => Some(Tok::Semicolon),
            b'(' => Some(Tok::Open),
            b',' => Some(Tok::Comma),
            b')' => Some(Tok::Close),
            _ => None,
        };
        if let Some(tok) = single {
            tb.push(tok, p, p + 1);
            p += 1;
            continue;
        }
        if st.try_meta(&mut tb, src, &mut p, true, (Tok::Title, Tok::AccTitle, Tok::AccDescr))
            || try_scan_rr_id_or_string(&mut tb, src, &mut p, Tok::Id, Tok::String)
            || st.try_hidden(src, &mut p, true)
        {
            continue;
        }
        return Err(syntax_error(DiagramType::Railroad, src, p, "", true, origin));
    }

    Ok(tb.finish())
}

fn argument(r: &mut TokenReader<'_, Tok>) -> Result<String, PeleError> {
    r.i += 1;
    r.expect(Tok::Open)?;
    let val = unescape(r.expect(Tok::String)?);
    r.expect(Tok::Close)?;
    Ok(val)
}

enum OpenFrame {
    Sequence(Vec<RailroadNode>),
    Choice(Vec<RailroadNode>),
    Optional,
    OneOrMore,
    ZeroOrMore,
}

fn expression(r: &mut TokenReader<'_, Tok>) -> Result<RailroadNode, PeleError> {
    let mut open: Vec<OpenFrame> = Vec::new();
    loop {
        let mut value = match r.kind() {
            Some(Tok::Terminal) => terminal(argument(r)?),
            Some(Tok::Nonterminal) => nonterminal(argument(r)?),
            Some(Tok::Special) => special(argument(r)?),
            Some(Tok::Sequence) => {
                r.i += 1;
                r.expect(Tok::Open)?;
                open.push(OpenFrame::Sequence(Vec::new()));
                continue;
            }
            Some(Tok::Choice) => {
                r.i += 1;
                r.expect(Tok::Open)?;
                open.push(OpenFrame::Choice(Vec::new()));
                continue;
            }
            Some(Tok::Optional) => {
                r.i += 1;
                r.expect(Tok::Open)?;
                open.push(OpenFrame::Optional);
                continue;
            }
            Some(Tok::OneOrMore) => {
                r.i += 1;
                r.expect(Tok::Open)?;
                open.push(OpenFrame::OneOrMore);
                continue;
            }
            Some(Tok::ZeroOrMore) => {
                r.i += 1;
                r.expect(Tok::Open)?;
                open.push(OpenFrame::ZeroOrMore);
                continue;
            }
            _ => return Err(r.fail("an expression")),
        };

        loop {
            let Some(frame) = open.last_mut() else {
                return Ok(value);
            };
            match frame {
                OpenFrame::Sequence(elems) | OpenFrame::Choice(elems) => {
                    elems.push(value);
                    if r.accept(Tok::Comma) {
                        break;
                    }
                    r.expect(Tok::Close)?;
                    let finished = open.pop().unwrap();
                    value = match finished {
                        OpenFrame::Sequence(list) => sequence(list),
                        OpenFrame::Choice(list) => choice(list),
                        OpenFrame::Optional | OpenFrame::OneOrMore | OpenFrame::ZeroOrMore => unreachable!(),
                    };
                }
                OpenFrame::Optional | OpenFrame::OneOrMore | OpenFrame::ZeroOrMore => {
                    r.expect(Tok::Close)?;
                    value = match open.pop().unwrap() {
                        OpenFrame::Optional => optional(value),
                        OpenFrame::OneOrMore => repetition(value, 1.0, f64::INFINITY),
                        OpenFrame::ZeroOrMore => repetition(value, 0.0, f64::INFINITY),
                        OpenFrame::Sequence(_) | OpenFrame::Choice(_) => unreachable!(),
                    };
                }
            }
        }
    }
}

pub fn parse_ir(src: &str, origin: Option<&SourceMap<'_>>) -> Result<ParsedGrammar, PeleError> {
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
        |r| r.expect(Tok::Equals).map(|_| ()),
        expression,
    )
}
