use crate::util::chars::is_word;

pub(super) use crate::diagram::common::{
    find_line_end, is_space_at, match_acc_header, match_dir, match_empty_call, match_kw_space, match_nodir, next_char, replace_nl_spaces, skip_hspaces,
    skip_spaces,
};

use super::super::tokens::FlowToken;
use super::FlowTokens;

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

pub(super) fn match_direction_stmt(src: &str, p: usize, line_end: usize) -> Option<(FlowToken, usize)> {
    const DIRS: [(&str, FlowToken); 5] = [
        ("TB", FlowToken::DirectionTb),
        ("BT", FlowToken::DirectionBt),
        ("RL", FlowToken::DirectionRl),
        ("LR", FlowToken::DirectionLr),
        ("TD", FlowToken::DirectionTd),
    ];
    let slice = &src[p..line_end];
    for (code, tok) in DIRS {
        let mut search = 0;
        while let Some(rel) = slice[search..].find("direction") {
            let after_kw = p + search + rel + 9;
            let after_ws = skip_spaces(src, after_kw);
            if after_ws > after_kw && src[after_ws..].starts_with(code) {
                let end = src[p..].find('\n').map_or(src.len(), |r| p + r);
                return Some((tok, end));
            }
            search += rel + 9;
        }
    }
    None
}

pub(super) struct Lexer<'a> {
    pub(super) src: &'a str,
    pub(super) bytes: &'a [u8],
    pub(super) types: Vec<FlowToken>,
    pub(super) texts: Vec<String>,
    pub(super) starts: Vec<usize>,
    pub(super) stack: Vec<State>,
    pub(super) state: State,
    pub(super) p: usize,
    pub(super) first_graph: bool,
    pub(super) dir_next: Option<usize>,
    pub(super) at_next: Option<usize>,
    pub(super) line_end: usize,
    pub(super) line_end_valid: bool,
    pub(super) dir_failed: usize,
    pub(super) run_end: usize,
    pub(super) run_at: Option<usize>,
    pub(super) ws_from: usize,
    pub(super) ws_to: usize,
}

impl<'a> Lexer<'a> {
    pub(super) fn new(src: &'a str) -> Self {
        Self {
            src,
            bytes: src.as_bytes(),
            types: Vec::new(),
            texts: Vec::new(),
            starts: Vec::new(),
            stack: Vec::new(),
            state: State::Initial,
            p: 0,
            first_graph: true,
            dir_next: src.find("direction"),
            at_next: src.find('@'),
            line_end: 0,
            line_end_valid: false,
            dir_failed: 0,
            run_end: 0,
            run_at: None,
            ws_from: usize::MAX,
            ws_to: 0,
        }
    }

    pub(super) fn run(mut self) -> FlowTokens {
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
                self.types.push(FlowToken::Error);
                self.texts.push(String::new());
                self.starts.push(self.p);
                return FlowTokens {
                    types: self.types,
                    texts: self.texts,
                    starts: self.starts,
                };
            }
        }
        self.types.push(FlowToken::End);
        self.texts.push(String::new());
        self.starts.push(n);
        FlowTokens {
            types: self.types,
            texts: self.texts,
            starts: self.starts,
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
        if let Some(t) = eof_tok {
            self.types.push(t);
            self.texts.push(String::new());
            self.starts.push(self.bytes.len());
        }
    }

    #[inline]
    pub(super) fn emit(&mut self, t: FlowToken, s: usize, e: usize) {
        self.types.push(t);
        self.texts.push(self.src[s..e].to_string());
        self.starts.push(s);
        self.p = e;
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

    #[inline]
    pub(super) fn push_quote(&mut self, d: u8) {
        if d == b'`' {
            self.push_state(State::MdString);
            self.p += 2;
        } else {
            self.push_state(State::StringLit);
            self.p += 1;
        }
    }

    #[inline]
    pub(super) fn kw(&self, p: usize, word: &str) -> bool {
        self.src[p..].starts_with(word) && !self.bytes.get(p + word.len()).is_some_and(|&b| is_word(b as u32))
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
        self.emit(tok, p0, p0 + len);
        true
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
        self.emit(FlowToken::NodeString, p0, q);
        true
    }
}
