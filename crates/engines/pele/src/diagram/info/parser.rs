use crate::detect::DiagramType;
use crate::diagram::common::{
    TokenBuilder, TokenReader, TokenStream, acc_descr_value, acc_title_value, define_tok_enum, scan_acc_descr, scan_acc_title, scan_hidden, scan_keyword,
    scan_newline, scan_title, title_value,
};
use crate::error::{PeleError, SourceMap, syntax_error};

define_tok_enum!(enum Tok, tok_name {
    ShowInfo => "showInfo",
    Info => "info",
    AccDescr => "ACC_DESCR",
    AccTitle => "ACC_TITLE",
    Title => "TITLE",
    Newline => "NEWLINE",
});

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct InfoAst {
    pub title: Option<String>,
    pub acc_title: Option<String>,
    pub acc_descr: Option<String>,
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
        if b == b's' && tb.try_push(Tok::ShowInfo, scan_keyword(src, p, "showInfo"), &mut p) {
            continue;
        }
        if b == b'i' && tb.try_push(Tok::Info, scan_keyword(src, p, "info"), &mut p) {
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
        if matches!(b, b'\r' | b'\n') && tb.try_push(Tok::Newline, scan_newline(src, p), &mut p) {
            continue;
        }
        if let Some(end) = scan_hidden(src, p, &mut dead_yaml, &mut dead_dir) {
            p = end;
            continue;
        }
        return Err(syntax_error(DiagramType::Info, src, p, "", true, origin));
    }

    Ok(tb.finish())
}

pub fn parse_info(src: &str, origin: Option<&SourceMap<'_>>) -> Result<InfoAst, PeleError> {
    let tokens = tokenize(src, origin)?;
    let mut r = TokenReader::new(tokens, DiagramType::Info, origin, tok_name);
    let mut ast = InfoAst::default();

    while r.kind() == Some(Tok::Newline) {
        r.i += 1;
    }
    r.expect(Tok::Info)?;
    while r.kind() == Some(Tok::Newline) {
        r.i += 1;
    }
    if r.accept(Tok::ShowInfo) {
        while r.kind() == Some(Tok::Newline) {
            r.i += 1;
        }
    }
    while let Some(kind) = r.kind() {
        match kind {
            Tok::AccDescr => ast.acc_descr = Some(acc_descr_value(r.take())),
            Tok::AccTitle => ast.acc_title = Some(acc_title_value(r.take())),
            Tok::Title => ast.title = Some(title_value(r.take())),
            Tok::ShowInfo | Tok::Info | Tok::Newline => return Err(r.fail("a title or the end of input")),
        }
        if r.kind().is_none() {
            break;
        }
        if r.kind() != Some(Tok::Newline) {
            return Err(r.fail("a line break or the end of input"));
        }
        while r.kind() == Some(Tok::Newline) {
            r.i += 1;
        }
    }
    Ok(ast)
}
