use crate::util::chars::is_word;
use crate::util::unicode::is_unicode_letter;

use super::super::tokens::FlowToken;
use super::scan::{Lexer, State, find_line_end, is_space_at, match_acc_header, match_kw_space, match_newline, next_char, skip_hspaces, skip_spaces};

impl Lexer<'_> {
    pub(super) fn step_initial(&mut self, c: u8, d: u8) -> bool {
        if self.try_initial_keyword(c, d) || self.try_direction_stmt() || self.try_link_id(c) {
            return true;
        }
        if c.is_ascii_digit() {
            let n = self.bytes.len();
            let mut q = self.p + 1;
            while q < n && self.bytes[q].is_ascii_digit() {
                q += 1;
            }
            self.emit_flat(FlowToken::Num, q);
            return true;
        }
        if let Some(ok) = self.try_initial_punct(c, d) {
            return ok;
        }
        self.step_initial_fallback(c)
    }

    fn emit_graph_header(&mut self, len: usize) -> bool {
        if self.first_graph {
            self.first_graph = false;
            self.push_state(State::Dir);
        }
        let end = self.p + len;
        self.emit_flat(FlowToken::Graph, end);
        true
    }

    fn try_initial_keyword(&mut self, c: u8, d: u8) -> bool {
        let p = self.p;
        let agent = self.is_agent();
        match c {
            b'a' => {
                if self.src[p..].starts_with("acc") {
                    if let Some(e) = match_acc_header(self.src, p, "accTitle", b':') {
                        self.push_state(State::AccTitle);
                        self.emit(FlowToken::AccTitle, e);
                        return true;
                    }
                    if let Some(e) = match_acc_header(self.src, p, "accDescr", b':') {
                        self.push_state(State::AccDescr);
                        self.emit(FlowToken::AccDescr, e);
                        return true;
                    }
                    if let Some(e) = match_acc_header(self.src, p, "accDescr", b'{') {
                        self.push_state(State::AccDescrMultiline);
                        self.advance(e);
                        return true;
                    }
                }
                if agent && self.kw(p, "agentflow-beta") {
                    return self.emit_graph_header(14);
                }
            }
            b'@' if d == b'{' => {
                self.push_state(State::ShapeData);
                self.emit_text(FlowToken::ShapeData, String::new(), p + 2);
                return true;
            }
            b'c' => {
                if let Some(e) = match_kw_space(self.src, p, "call") {
                    self.push_state(State::CallbackName);
                    self.advance(e);
                    return true;
                }
                if self.kw(p, "classDef") {
                    self.emit_flat(FlowToken::ClassDef, p + 8);
                    return true;
                }
                if self.kw(p, "class") {
                    self.emit_flat(FlowToken::Class, p + 5);
                    return true;
                }
                if let Some(e) = match_kw_space(self.src, p, "click") {
                    self.push_state(State::Click);
                    self.advance(e);
                    return true;
                }
                if agent && self.kw(p, "connector") {
                    self.emit_flat(FlowToken::Connector, p + 9);
                    return true;
                }
            }
            b'"' => {
                self.push_quote(d);
                return true;
            }
            b's' => {
                if self.kw(p, "style") {
                    self.emit_flat(FlowToken::Style, p + 5);
                    return true;
                }
                if !agent && self.kw(p, "swimlane-beta") {
                    return self.emit_graph_header(13);
                }
                if !agent && self.kw(p, "subgraph") {
                    self.emit_flat(FlowToken::Subgraph, p + 8);
                    return true;
                }
            }
            b'd' if self.kw(p, "default") => {
                self.emit_flat(FlowToken::Default, p + 7);
                return true;
            }
            b'l' if self.kw(p, "linkStyle") => {
                self.emit_flat(FlowToken::LinkStyle, p + 9);
                return true;
            }
            b'i' if self.kw(p, "interpolate") => {
                self.emit_flat(FlowToken::Interpolate, p + 11);
                return true;
            }
            b'h' if self.src[p..].starts_with("href") && is_space_at(self.src, p + 4) => {
                let (_, slen) = next_char(self.src, p + 4).unwrap();
                self.emit(FlowToken::Href, p + 4 + slen);
                return true;
            }
            b'f' => {
                if agent {
                    if self.kw(p, "flow") {
                        self.emit_flat(FlowToken::Flow, p + 4);
                        return true;
                    }
                } else if self.kw(p, "flowchart-elk") {
                    return self.emit_graph_header(13);
                } else if self.kw(p, "flowchart") {
                    return self.emit_graph_header(9);
                }
            }
            b'g' => {
                if agent {
                    if self.kw(p, "global") {
                        let end = self.blanks(p + 6);
                        self.emit_flat(FlowToken::Global, end);
                        return true;
                    }
                } else if self.kw(p, "graph") {
                    return self.emit_graph_header(5);
                }
            }
            b'e' if self.kw(p, "end") => {
                if agent {
                    let end = self.blanks(p + 3);
                    self.emit_flat(FlowToken::EndKw, end);
                } else {
                    let end = skip_spaces(self.src, p + 3);
                    self.emit(FlowToken::EndKw, end);
                }
                return true;
            }
            b'_' => {
                for word in ["_self", "_blank", "_parent", "_top"] {
                    if self.kw(p, word) {
                        self.emit_flat(FlowToken::LinkTarget, p + word.len());
                        return true;
                    }
                }
            }
            _ => {}
        }
        false
    }

    fn try_direction_stmt(&mut self) -> bool {
        let p = self.p;
        if self.dir_next.is_none() || p < self.dir_failed {
            return false;
        }
        if self.dir_next.is_some_and(|dn| dn < p) {
            self.dir_next = self.src[p..].find("direction").map(|r| p + r);
        }
        if let Some(dn) = self.dir_next {
            let le = match self.line_end {
                Some(cur) if cur >= p => cur,
                _ => {
                    let found = find_line_end(self.src, p);
                    self.line_end = Some(found);
                    found
                }
            };
            if dn < le {
                const DIRS: [(&str, FlowToken); 5] = [
                    ("TB", FlowToken::DirectionTb),
                    ("BT", FlowToken::DirectionBt),
                    ("RL", FlowToken::DirectionRl),
                    ("LR", FlowToken::DirectionLr),
                    ("TD", FlowToken::DirectionTd),
                ];
                let n = self.bytes.len();
                let mut dir_match: Option<(FlowToken, usize)> = None;
                for (code, tok) in DIRS {
                    let mut search = 0;
                    while let Some(rel) = self.src[p + search..le].find("direction") {
                        let after_kw = p + search + rel + 9;
                        let after_ws = self.ws_end(after_kw);
                        if after_ws > after_kw && self.src[after_ws..].starts_with(code) {
                            let from = if self.is_agent() { after_ws + 2 } else { p };
                            let end = self.src[from..].find('\n').map_or(n, |r| from + r);
                            dir_match = Some((tok, end));
                            break;
                        }
                        search += rel + 9;
                    }
                    if dir_match.is_some() {
                        break;
                    }
                }
                if let Some((tok, end)) = dir_match {
                    self.emit(tok, end);
                    return true;
                }
                self.dir_failed = le;
            }
        }
        false
    }

    fn try_link_id(&mut self, c: u8) -> bool {
        let p = self.p;
        let n = self.bytes.len();
        if self.at_next.is_none() || c == b'"' || is_space_at(self.src, p) {
            return false;
        }
        if p >= self.run_end {
            if self.at_next.is_some_and(|an| an < p) {
                self.at_next = self.src[p..].find('@').map(|r| p + r);
            }
            let mut q = p;
            while q < n {
                let ch = self.bytes[q];
                if ch == b'"' || is_space_at(self.src, q) {
                    break;
                }
                if ch < 128 {
                    q += 1;
                } else {
                    q += next_char(self.src, q).unwrap().1;
                }
            }
            self.run_end = q;
            self.run_at = None;
            if let Some(an) = self.at_next
                && an < q
            {
                let limit = q.min(n.saturating_sub(1));
                let mut k = limit;
                while k > an {
                    k -= 1;
                    if self.bytes[k] == b'@' {
                        let after = self.bytes.get(k + 1).copied().unwrap_or(0);
                        if after != b'{' && after != b'"' {
                            self.run_at = Some(k);
                            break;
                        }
                    }
                }
                if !self.is_agent() && self.run_at.is_none() && an < limit && self.bytes[an] == b'@' {
                    let after = self.bytes.get(an + 1).copied().unwrap_or(0);
                    if after != b'{' && after != b'"' {
                        self.run_at = Some(an);
                    }
                }
            }
        }
        if let Some(ra) = self.run_at
            && ra > p
        {
            self.emit_flat(FlowToken::LinkId, ra + 1);
            return true;
        }
        false
    }

    fn try_initial_punct(&mut self, c: u8, d: u8) -> Option<bool> {
        let p = self.p;
        let agent = self.is_agent();
        let ok = match c {
            b'#' => {
                self.emit_flat(FlowToken::Brkt, p + 1);
                true
            }
            b':' => {
                if d == b':' && self.bytes.get(p + 2) == Some(&b':') {
                    self.emit_flat(FlowToken::StyleSeparator, p + 3);
                } else {
                    self.emit_flat(FlowToken::Colon, p + 1);
                }
                true
            }
            b'&' => {
                self.emit_flat(FlowToken::Amp, p + 1);
                true
            }
            b';' => {
                self.emit_flat(FlowToken::Semi, p + 1);
                true
            }
            b',' => {
                self.emit_flat(FlowToken::Comma, p + 1);
                true
            }
            b'*' => {
                self.emit_flat(FlowToken::Mult, p + 1);
                true
            }
            b'x' | b'o' if !agent => self.try_link(c) || self.try_node_string(),
            b'<' => {
                if agent || !self.try_link(c) {
                    self.emit_flat(FlowToken::TagStart, p + 1);
                }
                true
            }
            b'-' => {
                let linked = if agent { self.try_agent_link() } else { self.try_link(c) };
                if !linked && !self.try_node_string() {
                    self.emit_flat(FlowToken::Minus, p + 1);
                }
                true
            }
            b'=' if !agent => self.try_link(c),
            b'.' if !agent => self.try_link(c) || self.try_node_string(),
            b'~' if !agent => self.try_invis(),
            b'(' | b'|' | b'{' => self.try_opener(c, d),
            b'[' => {
                if d == b'|' {
                    self.emit_flat(FlowToken::VertexWithPropsStart, p + 2);
                    true
                } else {
                    self.try_opener(c, d)
                }
            }
            b'>' => {
                self.push_state(State::Text);
                self.emit_flat(FlowToken::TagEnd, p + 1);
                true
            }
            b'^' => {
                self.emit_flat(FlowToken::Up, p + 1);
                true
            }
            b'\\' => {
                if d == b'|' {
                    self.emit_flat(FlowToken::Sep, p + 2);
                    true
                } else {
                    self.try_node_string()
                }
            }
            b'v' => {
                if !is_word(d as u32) {
                    self.emit_flat(FlowToken::Down, p + 1);
                    true
                } else {
                    self.try_node_string()
                }
            }
            b'%' if agent => {
                if let Some(e) = self.comment_end(p) {
                    self.emit(FlowToken::Comment, e);
                    true
                } else {
                    self.try_node_string()
                }
            }
            _ => return None,
        };
        Some(ok)
    }

    fn step_initial_fallback(&mut self, c: u8) -> bool {
        let p = self.p;
        if is_space_at(self.src, p) {
            if self.is_agent() {
                if self.try_agent_link() {
                    return true;
                }
                if matches!(c, b' ' | b'\t') {
                    let be = self.blank_end(p);
                    if let Some(e) = self.comment_end(be) {
                        self.emit(FlowToken::Comment, e);
                        return true;
                    }
                }
                if let Some(e) = match_newline(self.src, p) {
                    self.emit(FlowToken::Newline, e);
                } else {
                    let step = if c < 128 { 1 } else { next_char(self.src, p).map_or(1, |(_, l)| l) };
                    self.emit(FlowToken::Space, p + step);
                }
                return true;
            }
            if self.try_link(c) {
                true
            } else if let Some(e) = match_newline(self.src, p) {
                self.emit(FlowToken::Newline, e);
                true
            } else {
                let e = skip_hspaces(self.src, p);
                if e > p {
                    self.emit(FlowToken::Space, e);
                    true
                } else {
                    false
                }
            }
        } else if c < 128 {
            self.try_node_string()
        } else if let Some((ch, len)) = next_char(self.src, p)
            && is_unicode_letter(ch as u32)
        {
            self.emit_flat(FlowToken::UnicodeText, p + len);
            true
        } else {
            false
        }
    }
}
