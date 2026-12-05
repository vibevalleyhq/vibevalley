use crate::detect::DiagramType;
use crate::diagram::common::{
    TokenBuilder, TokenReader, TokenStream, acc_descr_value, acc_title_value, define_tok_enum, scan_acc_descr, scan_acc_title, scan_directive, scan_keyword,
    scan_newline, scan_single_line_comment, scan_string, scan_title, scan_whitespace, scan_yaml_block, string_value, title_value,
};
use crate::error::{PeleError, SourceMap, syntax_error};

define_tok_enum!(enum Tok, tok_name {
    PacketBeta => "packet-beta",
    Packet => "packet",
    Dash => "-",
    Plus => "+",
    Colon => ":",
    AccDescr => "ACC_DESCR",
    AccTitle => "ACC_TITLE",
    Title => "TITLE",
    Int => "INT",
    String => "STRING",
    Newline => "NEWLINE",
});

#[derive(Debug, Clone, Default, PartialEq)]
pub struct PacketBlockAst {
    pub start: Option<f64>,
    pub end: Option<f64>,
    pub bits: Option<f64>,
    pub label: String,
}

#[derive(Debug, Clone, Default, PartialEq)]
pub struct PacketAst {
    pub title: Option<String>,
    pub acc_title: Option<String>,
    pub acc_descr: Option<String>,
    pub blocks: Vec<PacketBlockAst>,
}

/// Matches `/0|[1-9][0-9]*(?!\.)/y` verbatim.
fn scan_int(src: &str, at: usize) -> Option<usize> {
    let bytes = src.as_bytes();
    let first = *bytes.get(at)?;
    if first == b'0' {
        return Some(at + 1);
    }
    if !(b'1'..=b'9').contains(&first) {
        return None;
    }
    let mut end = at + 1;
    while end < bytes.len() && bytes[end].is_ascii_digit() {
        end += 1;
    }
    if bytes.get(end) == Some(&b'.') {
        if end > at + 1 { Some(end - 1) } else { None }
    } else {
        Some(end)
    }
}

fn tokenize<'a>(src: &'a str, origin: Option<&'a SourceMap<'a>>) -> Result<TokenStream<'a, Tok>, PeleError> {
    let mut tb: TokenBuilder<'_, Tok> = TokenBuilder::new(src);

    let mut unclosed_descr = false;
    let mut dead_yaml = false;
    let mut dead_dir = false;

    let bytes = src.as_bytes();
    let n = bytes.len();
    let mut p = 0usize;

    while p < n {
        let b = bytes[p];
        if b == b'p' {
            if src[p..].starts_with("packet-beta") {
                let end = p + 11;
                tb.push(Tok::PacketBeta, p, end);
                p = end;
                continue;
            }
            if tb.try_push(Tok::Packet, scan_keyword(src, p, "packet"), &mut p) {
                continue;
            }
        }
        if b == b'-' {
            // Front matter starts with dashes, so YAML wins as LONGER_ALT over '-'.
            if let Some(end) = scan_yaml_block(src, p, &mut dead_yaml)
                && end > p + 1
            {
                p = end;
                continue;
            }
            tb.push(Tok::Dash, p, p + 1);
            p += 1;
            continue;
        }
        if b == b'+' {
            tb.push(Tok::Plus, p, p + 1);
            p += 1;
            continue;
        }
        if b == b':' {
            tb.push(Tok::Colon, p, p + 1);
            p += 1;
            continue;
        }
        if matches!(b, b'\t' | b' ' | b'a') {
            if tb.try_push(Tok::AccDescr, scan_acc_descr(src, p, &mut unclosed_descr), &mut p) {
                continue;
            }
            if tb.try_push(Tok::AccTitle, scan_acc_title(src, p), &mut p) {
                continue;
            }
        }
        if matches!(b, b'\t' | b' ' | b't') && tb.try_push(Tok::Title, scan_title(src, p), &mut p) {
            continue;
        }
        if b.is_ascii_digit() && tb.try_push(Tok::Int, scan_int(src, p), &mut p) {
            continue;
        }
        if matches!(b, b'"' | b'\'') && tb.try_push(Tok::String, scan_string(src, p), &mut p) {
            continue;
        }
        if matches!(b, b'\r' | b'\n') && tb.try_push(Tok::Newline, scan_newline(src, p), &mut p) {
            continue;
        }
        if matches!(b, b'\t' | b' ')
            && let Some(end) = scan_whitespace(src, p)
        {
            p = end;
            continue;
        }
        if matches!(b, b'\t' | b' ' | b'%') {
            if let Some(end) = scan_directive(src, p, &mut dead_dir) {
                p = end;
                continue;
            }
            if let Some(end) = scan_single_line_comment(src, p) {
                p = end;
                continue;
            }
        }
        return Err(syntax_error(DiagramType::Packet, src, p, "", true, origin));
    }

    Ok(tb.finish())
}

fn end_of_line(r: &mut TokenReader<'_, Tok>) -> Result<(), PeleError> {
    if r.kind().is_none() {
        return Ok(());
    }
    if r.kind() != Some(Tok::Newline) {
        return Err(r.fail("a line break or the end of input"));
    }
    while r.kind() == Some(Tok::Newline) {
        r.i += 1;
    }
    Ok(())
}

pub fn parse_packet(src: &str, origin: Option<&SourceMap<'_>>) -> Result<PacketAst, PeleError> {
    let tokens = tokenize(src, origin)?;
    let mut r = TokenReader::new(tokens, DiagramType::Packet, origin, tok_name);
    let mut ast = PacketAst::default();

    while r.kind() == Some(Tok::Newline) {
        r.i += 1;
    }
    if !r.accept(Tok::PacketBeta) {
        r.expect(Tok::Packet)?;
    }
    while let Some(kind) = r.kind() {
        match kind {
            Tok::Newline => {
                r.i += 1;
            }
            Tok::AccDescr => {
                ast.acc_descr = Some(acc_descr_value(r.take()));
                end_of_line(&mut r)?;
            }
            Tok::AccTitle => {
                ast.acc_title = Some(acc_title_value(r.take()));
                end_of_line(&mut r)?;
            }
            Tok::Title => {
                ast.title = Some(title_value(r.take()));
                end_of_line(&mut r)?;
            }
            Tok::Int | Tok::Plus => {
                let mut block = PacketBlockAst::default();
                if r.accept(Tok::Plus) {
                    block.bits = Some(r.expect(Tok::Int)?.parse::<f64>().unwrap_or(f64::INFINITY));
                } else {
                    block.start = Some(r.take().parse::<f64>().unwrap_or(f64::INFINITY));
                    if r.accept(Tok::Dash) {
                        block.end = Some(r.expect(Tok::Int)?.parse::<f64>().unwrap_or(f64::INFINITY));
                    }
                }
                r.expect(Tok::Colon)?;
                block.label = string_value(r.expect(Tok::String)?);
                ast.blocks.push(block);
                end_of_line(&mut r)?;
            }
            Tok::PacketBeta | Tok::Packet | Tok::Dash | Tok::Colon | Tok::String => {
                return Err(r.fail("a field, a title, or a line break"));
            }
        }
    }
    Ok(ast)
}
