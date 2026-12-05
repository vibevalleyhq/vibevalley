use crate::util::chars::is_word;

pub(super) use crate::diagram::common::{
    find_line_end, is_space_at, match_acc_header, match_dir, match_empty_call, match_kw_space, match_nodir, next_char, replace_nl_spaces, skip_hspaces,
    skip_spaces,
};

use super::super::tokens::FlowToken;
use super::{AgentTokens, FlowDialect};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum State {
    Initial,
    StringLit,
    MdString,
    AccTitle,
    AccDescr,
    AccDescrMultiline,
    Dir,
    Text,
    EllipseText,
    TrapText,
    EdgeText,
    ThickEdgeText,
    DottedEdgeText,
    Click,
    CallbackName,
    CallbackArgs,
    ShapeData,
    ShapeDataStr,
}

const NODE_CHAR: [bool; 128] = {
    let mut t = [false; 128];
    let allowed = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789!\"#$%&'*+.`?\\_/".as_slice();
    let mut i = 0;
    while i < allowed.len() {
        t[allowed[i] as usize] = true;
        i += 1;
    }
    t
};

fn utf16_len(s: &str) -> usize {
    if s.is_ascii() { s.len() } else { s.chars().map(char::len_utf16).sum() }
}

pub(super) fn match_newline(src: &str, p: usize) -> Option<usize> {
    let bytes = src.as_bytes();
    let mut q = p;
    while q < bytes.len() {
        if bytes[q] == b'\r' && bytes.get(q + 1) == Some(&b'\n') {
            q += 2;
        } else if bytes[q] == b'\n' {
            q += 1;
        } else {
            break;
        }
    }
    (q > p).then_some(q)
}

pub(super) struct Lexer<'a> {
    pub(super) dialect: FlowDialect,
    pub(super) src: &'a str,
    pub(super) bytes: &'a [u8],
    pub(super) types: Vec<FlowToken>,
    pub(super) texts: Vec<String>,
    pub(super) starts: Vec<usize>,
    pub(super) locs: Vec<usize>,
    pub(super) stack: Vec<State>,
    pub(super) state: State,
    pub(super) p: usize,
    pub(super) line: usize,
    pub(super) col: usize,
    pub(super) first_graph: bool,
    pub(super) dir_next: Option<usize>,
    pub(super) at_next: Option<usize>,
    pub(super) line_end: Option<usize>,
    pub(super) dir_failed: usize,
    pub(super) run_end: usize,
    pub(super) run_at: Option<usize>,
    pub(super) ws_from: usize,
    pub(super) ws_to: usize,
    pub(super) blank_from: usize,
    pub(super) blank_to: usize,
    pub(super) no_link: Option<usize>,
    pub(super) no_arrow: Option<usize>,
}

impl<'a> Lexer<'a> {
    pub(super) fn new(src: &'a str, dialect: FlowDialect) -> Self {
        Self {
            dialect,
            src,
            bytes: src.as_bytes(),
            types: Vec::new(),
            texts: Vec::new(),
            starts: Vec::new(),
            locs: Vec::new(),
            stack: Vec::new(),
            state: State::Initial,
            p: 0,
            line: 1,
            col: 0,
            first_graph: true,
            dir_next: src.find("direction"),
            at_next: src.find('@'),
            line_end: None,
            dir_failed: 0,
            run_end: 0,
            run_at: None,
            ws_from: usize::MAX,
            ws_to: 0,
            blank_from: usize::MAX,
            blank_to: 0,
            no_link: None,
            no_arrow: None,
        }
    }

    #[inline]
    pub(super) fn is_agent(&self) -> bool {
        self.dialect == FlowDialect::Agentflow
    }

    fn push_empty_token(&mut self, tok: FlowToken, at: usize) {
        self.types.push(tok);
        self.texts.push(String::new());
        self.starts.push(at);
        if self.is_agent() {
            self.locs.extend_from_slice(&[self.line, self.col, self.line, self.col]);
        }
    }

    pub(super) fn run(mut self) -> AgentTokens {
        let n = self.bytes.len();
        loop {
            if self.p >= n {
                self.emit_eof();
                break;
            }
            let c = self.bytes[self.p];
            let d = self.bytes.get(self.p + 1).copied().unwrap_or(0);
            let ok = match self.state {
                State::Initial => self.step_initial(c, d),
                State::StringLit => self.step_string_lit(c, d),
                State::MdString => self.step_md_string(c, d),
                State::AccTitle | State::AccDescr => self.step_acc_single(),
                State::AccDescrMultiline => self.step_acc_multiline(c),
                State::Dir => self.step_dir(c, d),
                State::Text => self.step_text(c, d),
                State::EllipseText => self.step_ellipse_text(c, d),
                State::TrapText => self.step_trap_text(c, d),
                State::EdgeText | State::ThickEdgeText | State::DottedEdgeText => self.step_edge_text(c, d),
                State::Click => self.step_click(c, d),
                State::CallbackName => self.step_callback_name(c),
                State::CallbackArgs => self.step_callback_args(c),
                State::ShapeData => self.step_shape_data(c),
                State::ShapeDataStr => self.step_shape_data_str(c),
            };
            if !ok {
                let at = self.p;
                self.push_empty_token(FlowToken::Error, at);
                return AgentTokens {
                    types: self.types,
                    texts: self.texts,
                    starts: self.starts,
                    locs: self.locs,
                };
            }
        }
        self.push_empty_token(FlowToken::End, n);
        AgentTokens {
            types: self.types,
            texts: self.texts,
            starts: self.starts,
            locs: self.locs,
        }
    }

    fn emit_eof(&mut self) {
        let eof_tok = match self.state {
            State::Initial => Some(FlowToken::Eof),
            State::AccTitle => Some(FlowToken::AccTitleValue),
            State::AccDescr => Some(FlowToken::AccDescrValue),
            State::AccDescrMultiline => Some(FlowToken::AccDescrMultilineValue),
            State::Click => Some(FlowToken::Click),
            State::CallbackName => Some(FlowToken::CallbackName),
            State::CallbackArgs => Some(FlowToken::CallbackArgs),
            State::StringLit
            | State::MdString
            | State::Dir
            | State::Text
            | State::EllipseText
            | State::TrapText
            | State::EdgeText
            | State::ThickEdgeText
            | State::DottedEdgeText
            | State::ShapeData
            | State::ShapeDataStr => None,
        };
        if let Some(tok) = eof_tok {
            let n = self.bytes.len();
            self.push_empty_token(tok, n);
        }
    }

    pub(super) fn advance(&mut self, e: usize) {
        if !self.is_agent() {
            self.p = e;
            return;
        }
        let start = self.p;
        let mut brk: Option<usize> = None;
        let mut k = start;
        while k < e {
            let b = self.bytes[k];
            if b == b'\n' {
                self.line += 1;
                brk = Some(k);
                k += 1;
            } else if b == b'\r' {
                if k + 1 < e && self.bytes[k + 1] == b'\n' {
                    k += 1;
                }
                self.line += 1;
                brk = Some(k);
                k += 1;
            } else {
                k += 1;
            }
        }
        match brk {
            None => self.col += utf16_len(&self.src[start..e]),
            Some(b_idx) => {
                let mut units = 0usize;
                for ch in self.src[b_idx + 1..e].chars() {
                    if ch == '\u{2028}' || ch == '\u{2029}' {
                        break;
                    }
                    units += ch.len_utf16();
                }
                self.col = units;
            }
        }
        self.p = e;
    }

    #[inline]
    pub(super) fn emit(&mut self, tok: FlowToken, end: usize) {
        self.types.push(tok);
        self.texts.push(self.src[self.p..end].to_string());
        self.starts.push(self.p);
        if self.is_agent() {
            self.locs.push(self.line);
            self.locs.push(self.col);
            self.advance(end);
            self.locs.push(self.line);
            self.locs.push(self.col);
        } else {
            self.p = end;
        }
    }

    #[inline]
    pub(super) fn emit_flat(&mut self, tok: FlowToken, end: usize) {
        self.types.push(tok);
        self.texts.push(self.src[self.p..end].to_string());
        self.starts.push(self.p);
        if self.is_agent() {
            self.locs.push(self.line);
            self.locs.push(self.col);
            self.col += utf16_len(&self.src[self.p..end]);
            self.p = end;
            self.locs.push(self.line);
            self.locs.push(self.col);
        } else {
            self.p = end;
        }
    }

    pub(super) fn emit_chars(&mut self, tok: FlowToken, end: usize) {
        self.types.push(tok);
        self.texts.push(self.src[self.p..end].to_string());
        self.starts.push(self.p);
        if self.is_agent() {
            self.locs.push(self.line);
            self.locs.push(self.col);
            for ch in self.src[self.p..end].chars() {
                if ch == '\n' || ch == '\r' {
                    self.line += 1;
                    self.col = 0;
                } else {
                    self.col += ch.len_utf16();
                }
            }
            self.p = end;
            self.locs.push(self.line);
            self.locs.push(self.col);
        } else {
            self.p = end;
        }
    }

    pub(super) fn emit_text(&mut self, tok: FlowToken, text: String, end: usize) {
        self.types.push(tok);
        self.texts.push(text);
        self.starts.push(self.p);
        if self.is_agent() {
            self.locs.push(self.line);
            self.locs.push(self.col);
            self.advance(end);
            self.locs.push(self.line);
            self.locs.push(self.col);
        } else {
            self.p = end;
        }
    }

    #[inline]
    pub(super) fn push_state(&mut self, s: State) {
        self.stack.push(self.state);
        self.state = s;
    }

    #[inline]
    pub(super) fn pop_state(&mut self) {
        if let Some(prev) = self.stack.pop() {
            self.state = prev;
        }
    }

    pub(super) fn ws_end(&mut self, q: usize) -> usize {
        if q >= self.ws_from && q <= self.ws_to {
            self.ws_to
        } else {
            let end = skip_spaces(self.src, q);
            self.ws_from = q;
            self.ws_to = end;
            end
        }
    }

    pub(super) fn blank_end(&mut self, q: usize) -> usize {
        if q >= self.blank_from && q <= self.blank_to {
            self.blank_to
        } else {
            let j = self.blanks(q);
            self.blank_from = q;
            self.blank_to = j;
            j
        }
    }

    pub(super) fn blanks(&self, from: usize) -> usize {
        let n = self.bytes.len();
        let mut e = from;
        while e < n && matches!(self.bytes[e], b' ' | b'\t') {
            e += 1;
        }
        e
    }

    #[inline]
    pub(super) fn push_quote(&mut self, d: u8) {
        if d == b'`' {
            self.push_state(State::MdString);
            let next = self.p + 2;
            self.advance(next);
        } else {
            self.push_state(State::StringLit);
            let next = self.p + 1;
            self.advance(next);
        }
    }

    #[inline]
    pub(super) fn kw(&self, p: usize, word: &str) -> bool {
        self.src[p..].starts_with(word) && !self.bytes.get(p + word.len()).is_some_and(|&b| is_word(b as u32))
    }

    pub(super) fn comment_end(&self, q: usize) -> Option<usize> {
        if self.bytes.get(q) != Some(&b'%') || self.bytes.get(q + 1) != Some(&b'%') || self.bytes.get(q + 2) == Some(&b'{') {
            return None;
        }
        Some(self.src[q + 2..].find('\n').map_or(self.bytes.len(), |rel| q + 2 + rel))
    }

    pub(super) fn try_opener(&mut self, c: u8, d: u8) -> bool {
        let p0 = self.p;
        let (next_state, tok, len) = match c {
            b'(' => {
                if d == b'-' {
                    (State::EllipseText, FlowToken::EllipseStart, 2)
                } else if d == b'[' {
                    (State::Text, FlowToken::StadiumStart, 2)
                } else if d == b'(' && self.bytes.get(p0 + 2) == Some(&b'(') {
                    (State::Text, FlowToken::DoubleCircleStart, 3)
                } else {
                    (State::Text, FlowToken::Ps, 1)
                }
            }
            b'[' => {
                if d == b'[' {
                    (State::Text, FlowToken::SubroutineStart, 2)
                } else if d == b'(' {
                    (State::Text, FlowToken::CylinderStart, 2)
                } else if d == b'/' {
                    (State::TrapText, FlowToken::TrapStart, 2)
                } else if d == b'\\' {
                    (State::TrapText, FlowToken::InvTrapStart, 2)
                } else {
                    (State::Text, FlowToken::Sqs, 1)
                }
            }
            b'|' => (State::Text, FlowToken::Pipe, 1),
            b'{' => (State::Text, FlowToken::DiamondStart, 1),
            _ => return false,
        };
        self.push_state(next_state);
        self.emit_flat(tok, p0 + len);
        true
    }

    pub(super) fn arrow_end(&mut self, q: usize) -> Option<usize> {
        let j = self.ws_end(q);
        if self.no_arrow == Some(j) || self.bytes.get(j) != Some(&b'-') || self.bytes.get(j + 1) != Some(&b'-') {
            None
        } else {
            let mut k = j + 2;
            while self.bytes.get(k) == Some(&b'-') {
                k += 1;
            }
            if matches!(self.bytes.get(k), Some(b'x' | b'>')) {
                Some(self.ws_end(k + 1))
            } else {
                self.no_arrow = Some(j);
                None
            }
        }
    }

    pub(super) fn try_agent_link(&mut self) -> bool {
        let j = self.ws_end(self.p);
        if self.no_link == Some(j) || self.bytes.get(j) != Some(&b'-') {
            return false;
        }
        let d = self.bytes.get(j + 1).copied();
        let mut k = j + 2;
        if d == Some(b'-') {
            while self.bytes.get(k) == Some(&b'-') {
                k += 1;
            }
            if matches!(self.bytes.get(k), Some(b'x' | b'>')) {
                let end = self.ws_end(k + 1);
                self.emit(FlowToken::Link, end);
            } else {
                self.push_state(State::EdgeText);
                let end = self.ws_end(j + 2);
                self.emit(FlowToken::StartLink, end);
            }
            true
        } else if d == Some(b'.') {
            while self.bytes.get(k) == Some(&b'.') {
                k += 1;
            }
            if self.bytes.get(k) == Some(&b'-') {
                let end = self.ws_end(k + 1);
                self.emit(FlowToken::Link, end);
                true
            } else {
                self.no_link = Some(j);
                false
            }
        } else {
            self.no_link = Some(j);
            false
        }
    }

    pub(super) fn try_node_string(&mut self) -> bool {
        let p0 = self.p;
        let n = self.bytes.len();
        let mut q = p0;
        while q < n {
            let ch = self.bytes[q];
            if ch < 128 && NODE_CHAR[ch as usize] {
                q += 1;
            } else if ch == b'-' && q + 1 < n {
                let nb = self.bytes[q + 1];
                if nb == b'>' || nb == b'-' || nb == b'.' {
                    break;
                }
                q += 1;
            } else {
                break;
            }
        }
        if q == p0 {
            return false;
        }
        self.emit_flat(FlowToken::NodeString, q);
        true
    }
}
