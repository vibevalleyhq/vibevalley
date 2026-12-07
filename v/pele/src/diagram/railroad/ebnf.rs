use crate::detect::DiagramType;
use crate::diagram::common::{TokenBuilder, TokenReader, TokenStream, define_tok_enum, scan_yaml_block};
use crate::error::{PeleError, SourceMap, syntax_error};
use crate::util::chars::is_space_char;

use super::common::{
    AltFrame, GrammarToks, ParsedGrammar, RrLexState, nonterminal, optional, parse_grammar, repetition, scan_rr_id, special, terminal,
    try_scan_rr_id_or_string, unescape,
};
use super::types::RailroadNode;

define_tok_enum!(enum Tok, tok_name {
    Keyword => "railroad-ebnf-beta",
    Defines => "::=",
    Equals => "=",
    Semicolon => ";",
    Bar => "|",
    Comma => ",",
    Group => "(",
    GroupEnd => ")",
    Option => "[",
    OptionEnd => "]",
    Repeat => "{",
    RepeatEnd => "}",
    Question => "?",
    Star => "*",
    Plus => "+",
    Minus => "-",
    Title => "TITLE",
    AccTitle => "ACC_TITLE",
    AccDescr => "ACC_DESCR",
    Id => "EBNF_ID",
    String => "EBNF_STRING",
    Special => "EBNF_SPECIAL_SEQUENCE",
});

/// Scans `? ... ?` containing at least one non-space char and no `?` or `;`.
fn scan_special_sequence(src: &str, at: usize) -> Option<usize> {
    if src.as_bytes().get(at) != Some(&b'?') {
        return None;
    }
    let mut solid = false;
    let mut i = at + 1;
    while i < src.len() {
        let Some(ch) = src[i..].chars().next() else {
            break;
        };
        if ch == '?' {
            return solid.then_some(i + 1);
        }
        if ch == ';' {
            return None;
        }
        if !is_space_char(ch) {
            solid = true;
        }
        i += ch.len_utf8();
    }
    None
}

fn scan_iso_comment(src: &str, at: usize, dead: &mut bool) -> Option<usize> {
    if *dead || !src[at..].starts_with("(*") {
        return None;
    }
    match src[at + 2..].find("*)") {
        Some(rel) => Some(at + 2 + rel + 2),
        None => {
            *dead = true;
            None
        }
    }
}

fn tokenize<'a>(src: &'a str, origin: Option<&'a SourceMap<'a>>) -> Result<TokenStream<'a, Tok>, PeleError> {
    let mut tb: TokenBuilder<'_, Tok> = TokenBuilder::new(src);
    let mut st = RrLexState::default();
    let mut dead_iso = false;

    let bytes = src.as_bytes();
    let n = bytes.len();
    let mut p = 0usize;

    while p < n {
        let b = bytes[p];
        if b == b'r' && RrLexState::try_keyword(&mut tb, src, &mut p, "railroad-ebnf-beta", (Tok::Keyword, Tok::Id), scan_rr_id) {
            continue;
        }
        if b == b':' && src[p..].starts_with("::=") {
            tb.push(Tok::Defines, p, p + 3);
            p += 3;
            continue;
        }
        if b == b'(' {
            if let Some(end) = scan_iso_comment(src, p, &mut dead_iso)
                && end > p + 1
            {
                p = end;
                continue;
            }
            tb.push(Tok::Group, p, p + 1);
            p += 1;
            continue;
        }
        if b == b'?' {
            if let Some(end) = scan_special_sequence(src, p)
                && end > p + 1
            {
                tb.push(Tok::Special, p, end);
                p = end;
                continue;
            }
            tb.push(Tok::Question, p, p + 1);
            p += 1;
            continue;
        }
        if b == b'-' {
            if let Some(end) = scan_yaml_block(src, p, &mut st.dead_yaml)
                && end > p + 1
            {
                p = end;
                continue;
            }
            tb.push(Tok::Minus, p, p + 1);
            p += 1;
            continue;
        }
        let single = match b {
            b'=' => Some(Tok::Equals),
            b';' => Some(Tok::Semicolon),
            b'|' => Some(Tok::Bar),
            b',' => Some(Tok::Comma),
            b')' => Some(Tok::GroupEnd),
            b'[' => Some(Tok::Option),
            b']' => Some(Tok::OptionEnd),
            b'{' => Some(Tok::Repeat),
            b'}' => Some(Tok::RepeatEnd),
            b'*' => Some(Tok::Star),
            b'+' => Some(Tok::Plus),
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

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum BracketKind {
    Group,
    Optional,
    Repetition,
}

struct EbnfMeta {
    term: Option<RailroadNode>,
    bracket: Option<(BracketKind, Tok)>,
    except: bool,
}

type Frame = AltFrame<EbnfMeta>;

fn new_frame(bracket: Option<(BracketKind, Tok)>, except: bool) -> Frame {
    AltFrame::new(EbnfMeta { term: None, bracket, except })
}

fn flush_term(f: &mut Frame) {
    if let Some(t) = f.meta.term.take() {
        f.elements.push(t);
    }
}

fn finish_frame(mut f: Frame) -> RailroadNode {
    flush_term(&mut f);
    let bracket = f.meta.bracket;
    let inner = f.finish_choice();
    match bracket {
        None | Some((BracketKind::Group, _)) => inner,
        Some((BracketKind::Optional, _)) => optional(inner),
        Some((BracketKind::Repetition, _)) => repetition(inner, 0.0, f64::INFINITY),
    }
}

fn definition(r: &mut TokenReader<'_, Tok>) -> Result<RailroadNode, PeleError> {
    let mut stack: Vec<Frame> = Vec::new();
    let mut top = new_frame(None, false);
    let mut except = false;

    loop {
        let mut primary = match r.kind() {
            Some(Tok::String) => terminal(unescape(r.take())),
            Some(Tok::Id) => nonterminal(r.take().to_string()),
            Some(Tok::Special) => {
                let raw = r.take();
                special(raw[1..raw.len() - 1].trim().to_string())
            }
            Some(Tok::Group) => {
                r.i += 1;
                stack.push(top);
                top = new_frame(Some((BracketKind::Group, Tok::GroupEnd)), except);
                except = false;
                continue;
            }
            Some(Tok::Option) => {
                r.i += 1;
                stack.push(top);
                top = new_frame(Some((BracketKind::Optional, Tok::OptionEnd)), except);
                except = false;
                continue;
            }
            Some(Tok::Repeat) => {
                r.i += 1;
                stack.push(top);
                top = new_frame(Some((BracketKind::Repetition, Tok::RepeatEnd)), except);
                except = false;
                continue;
            }
            _ => return Err(r.fail("a terminal, a name, or an opening bracket")),
        };

        loop {
            if except {
                let Some(prev) = top.meta.term.take() else {
                    return Err(r.fail("a term before '-'"));
                };
                top.meta.term = Some(RailroadNode::Sequence(vec![prev, terminal("-".to_string()), primary]));
                except = false;
            } else {
                flush_term(&mut top);
                top.meta.term = Some(primary);
            }

            loop {
                match r.kind() {
                    Some(Tok::Question) => {
                        r.i += 1;
                        if let Some(t) = top.meta.term.take() {
                            top.meta.term = Some(optional(t));
                        }
                    }
                    Some(Tok::Star) => {
                        r.i += 1;
                        if let Some(t) = top.meta.term.take() {
                            top.meta.term = Some(repetition(t, 0.0, f64::INFINITY));
                        }
                    }
                    Some(Tok::Plus) => {
                        r.i += 1;
                        if let Some(t) = top.meta.term.take() {
                            top.meta.term = Some(repetition(t, 1.0, f64::INFINITY));
                        }
                    }
                    _ => break,
                }
            }

            if let Some((_, close_tok)) = top.meta.bracket
                && r.kind() == Some(close_tok)
            {
                r.i += 1;
                let was_except = top.meta.except;
                primary = finish_frame(top);
                except = was_except;
                top = stack.pop().expect("invariant: bracketed frame has parent frame on stack");
                continue;
            }

            match r.kind() {
                Some(Tok::Minus) => {
                    r.i += 1;
                    except = true;
                }
                Some(Tok::Comma) => {
                    r.i += 1;
                }
                Some(Tok::Bar) => {
                    r.i += 1;
                    flush_term(&mut top);
                    top.flush_sequence();
                }
                Some(Tok::String | Tok::Id | Tok::Special | Tok::Group | Tok::Option | Tok::Repeat) => {}
                _ => {
                    if stack.is_empty() {
                        return Ok(finish_frame(top));
                    }
                    if let Some((_, close_tok)) = top.meta.bracket {
                        return Err(r.fail(&format!("token of type '{}'", tok_name(close_tok))));
                    }
                    return Err(r.fail("closing bracket"));
                }
            }
            break;
        }
    }
}

pub fn parse_ebnf(src: &str, origin: Option<&SourceMap<'_>>) -> Result<ParsedGrammar, PeleError> {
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
        |r| {
            if !r.accept(Tok::Equals) {
                r.expect(Tok::Defines)?;
            }
            Ok(())
        },
        definition,
    )
}
