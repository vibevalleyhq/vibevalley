use indexmap::IndexMap;

use crate::detect::DiagramType;
use crate::error::{Edit, PeleError, SourceMap, input_offset, syntax_error};
use crate::util::chars::is_space_char;

use super::lexer::{FlowDialect, tokenize, tokenize_agentflow};
use super::tokens::FlowToken;
use super::types::{FlowText, LabelType};

pub const TEXT_TOKENS: &str = "'UNICODE_TEXT', 'TEXT', 'TAGSTART'";
pub const AGENT_SEPARATORS: &str = "'COMMENT', 'SEMI', 'NEWLINE', 'EOF'";

pub fn is_id_token(t: FlowToken) -> bool {
    matches!(
        t,
        FlowToken::Num
            | FlowToken::NodeString
            | FlowToken::Down
            | FlowToken::Minus
            | FlowToken::Default
            | FlowToken::Comma
            | FlowToken::Colon
            | FlowToken::Amp
            | FlowToken::Brkt
            | FlowToken::Mult
            | FlowToken::UnicodeText
    )
}

pub fn is_alphanum_token(t: FlowToken) -> bool {
    matches!(
        t,
        FlowToken::Num
            | FlowToken::UnicodeText
            | FlowToken::NodeString
            | FlowToken::Dir
            | FlowToken::Down
            | FlowToken::Minus
            | FlowToken::Comma
            | FlowToken::Colon
            | FlowToken::Amp
            | FlowToken::Brkt
            | FlowToken::Mult
    )
}

pub fn is_no_tags_token(t: FlowToken, dialect: FlowDialect) -> bool {
    match t {
        FlowToken::Num
        | FlowToken::NodeString
        | FlowToken::Space
        | FlowToken::Minus
        | FlowToken::Amp
        | FlowToken::UnicodeText
        | FlowToken::Colon
        | FlowToken::Mult
        | FlowToken::Brkt
        | FlowToken::Style
        | FlowToken::LinkStyle
        | FlowToken::ClassDef
        | FlowToken::Class
        | FlowToken::Click
        | FlowToken::Graph
        | FlowToken::Dir
        | FlowToken::EndKw
        | FlowToken::Down
        | FlowToken::Up
        | FlowToken::StartLink => true,
        FlowToken::Subgraph => dialect == FlowDialect::Flowchart,
        FlowToken::Flow | FlowToken::Connector | FlowToken::Global => dialect == FlowDialect::Agentflow,
        _ => false,
    }
}

pub fn is_style_part(t: FlowToken) -> bool {
    matches!(
        t,
        FlowToken::Num | FlowToken::NodeString | FlowToken::Colon | FlowToken::Space | FlowToken::Brkt | FlowToken::Style
    )
}

pub fn is_separator(t: FlowToken, dialect: FlowDialect) -> bool {
    matches!(t, FlowToken::Newline | FlowToken::Semi | FlowToken::Eof) || (dialect == FlowDialect::Agentflow && t == FlowToken::Comment)
}

fn is_trailing(t: FlowToken) -> bool {
    matches!(t, FlowToken::Comment | FlowToken::Newline | FlowToken::Space | FlowToken::Eof)
}

/// Replaces `}\s*\n` (when `fold_blank_lines`) or `}[^\S\n]*\n` with `}\n`, recording edits for error offsets.
pub fn strip_brace_trail(source: &str, fold_blank_lines: bool) -> Option<(String, Vec<Edit>)> {
    if !source.contains('}') {
        return None;
    }
    let mut out = String::with_capacity(source.len());
    let mut edits = Vec::new();
    let bytes = source.as_bytes();
    let n = bytes.len();
    let mut i = 0;
    let mut changed = false;

    while i < n {
        if bytes[i] == b'}' {
            let mut j = i + 1;
            let mut last_nl: Option<usize> = None;
            while j < n {
                let b = bytes[j];
                if b == b'\n' {
                    if fold_blank_lines {
                        last_nl = Some(j);
                        j += 1;
                    } else {
                        last_nl = Some(j);
                        break;
                    }
                } else if b < 128 {
                    if matches!(b, b' ' | b'\t' | b'\r' | 0x0b | 0x0c) {
                        j += 1;
                    } else {
                        break;
                    }
                } else {
                    let ch = source[j..].chars().next().unwrap();
                    if is_space_char(ch) {
                        j += ch.len_utf8();
                    } else {
                        break;
                    }
                }
            }
            if let Some(nl_pos) = last_nl {
                let match_end = nl_pos + 1;
                if match_end - i != 2 {
                    changed = true;
                }
                out.push_str("}\n");
                edits.push(Edit::new(i, match_end, 2));
                i = match_end;
                continue;
            }
        }
        let ch = source[i..].chars().next().unwrap();
        out.push(ch);
        i += ch.len_utf8();
    }

    if changed { Some((out, edits)) } else { None }
}

pub struct ParsedVertex {
    pub id: String,
    pub label: Option<FlowText>,
    pub node_type: Option<&'static str>,
    pub props: Option<IndexMap<String, String>>,
}

pub struct ParsedLinkStyle {
    pub positions: Vec<String>,
    pub interpolate: Option<String>,
    pub styles: Option<Vec<String>>,
}

pub enum ParsedClick {
    Callback {
        id: String,
        name: Option<String>,
        args: Option<String>,
        tooltip: Option<String>,
    },
    Link {
        id: String,
        url: String,
        target: Option<String>,
        tooltip: Option<String>,
    },
}

pub struct ParsedRawLink {
    pub id: Option<String>,
    pub end: String,
    pub start: Option<String>,
    pub text: Option<FlowText>,
}

pub struct FlowParser<'a> {
    pub dialect: FlowDialect,
    pub diagram: DiagramType,
    pub source: &'a str,
    pub src_storage: Option<String>,
    pub brace_edits: Option<Vec<Edit>>,
    pub origin: Option<&'a SourceMap<'a>>,
    pub types: Vec<FlowToken>,
    pub texts: Vec<String>,
    pub starts: Vec<usize>,
    pub locs: Vec<usize>,
    pub i: usize,
    pub pending_data: Option<String>,
    pub data_from: usize,
    pub data_to: usize,
}

impl<'a> FlowParser<'a> {
    pub fn new(source: &'a str, dialect: FlowDialect, raw: bool, origin: Option<&'a SourceMap<'a>>) -> Self {
        let (src_storage, brace_edits) = if !raw {
            match strip_brace_trail(source, dialect == FlowDialect::Flowchart) {
                Some((s, edits)) => (Some(s), Some(edits)),
                None => (None, None),
            }
        } else {
            (None, None)
        };
        let lex_src = src_storage.as_deref().unwrap_or(source);
        let (types, texts, starts, locs) = match dialect {
            FlowDialect::Flowchart => {
                let t = tokenize(lex_src);
                (t.types, t.texts, t.starts, Vec::new())
            }
            FlowDialect::Agentflow => {
                let t = tokenize_agentflow(lex_src);
                (t.types, t.texts, t.starts, t.locs)
            }
        };
        Self {
            dialect,
            diagram: if dialect == FlowDialect::Agentflow {
                DiagramType::Agentflow
            } else {
                DiagramType::Flowchart
            },
            source,
            src_storage,
            brace_edits,
            origin,
            types,
            texts,
            starts,
            locs,
            i: 0,
            pending_data: None,
            data_from: 0,
            data_to: 0,
        }
    }

    pub fn src(&self) -> &str {
        self.src_storage.as_deref().unwrap_or(self.source)
    }

    pub fn fail(&self, expected: &str) -> PeleError {
        let t = self.types[self.i];
        let mut from = self.starts[self.i];
        if self.dialect == FlowDialect::Agentflow && matches!(t, FlowToken::Eof | FlowToken::End) {
            let mut k = self.i;
            while k > 0 && is_trailing(self.types[k - 1]) {
                k -= 1;
            }
            from = self.src()[..self.starts[k]].trim_end().len();
        }
        let at = match &self.brace_edits {
            Some(edits) => input_offset(std::slice::from_ref(edits), from),
            None => from,
        };
        if t == FlowToken::Error {
            return syntax_error(self.diagram, self.source, at, "", true, self.origin);
        }
        syntax_error(
            self.diagram,
            self.source,
            at,
            &format!("Expecting {expected}, got '{}'", t.name()),
            false,
            self.origin,
        )
    }

    pub fn expect(&mut self, token: FlowToken, also: &str) -> Result<String, PeleError> {
        if self.types[self.i] != token {
            let exp = if also.is_empty() {
                format!("'{}'", token.name())
            } else {
                format!("'{}', {also}", token.name())
            };
            return Err(self.fail(&exp));
        }
        let s = self.texts[self.i].clone();
        self.i += 1;
        Ok(s)
    }

    pub fn separator(&mut self) -> Result<(), PeleError> {
        if !is_separator(self.types[self.i], self.dialect) {
            let exp = if self.dialect == FlowDialect::Agentflow {
                AGENT_SEPARATORS
            } else {
                "'SEMI', 'NEWLINE', 'EOF'"
            };
            return Err(self.fail(exp));
        }
        self.i += 1;
        Ok(())
    }

    pub fn id_string(&mut self) -> Result<String, PeleError> {
        if !is_id_token(self.types[self.i]) {
            return Err(self.fail("'NODE_STRING'"));
        }
        let mut s = self.texts[self.i].clone();
        self.i += 1;
        while is_id_token(self.types[self.i]) {
            s.push_str(&self.texts[self.i]);
            self.i += 1;
        }
        Ok(s)
    }

    pub fn alpha_num(&mut self) -> Result<String, PeleError> {
        if !is_alphanum_token(self.types[self.i]) {
            return Err(self.fail("'NODE_STRING'"));
        }
        let mut s = self.texts[self.i].clone();
        self.i += 1;
        while is_alphanum_token(self.types[self.i]) {
            s.push_str(&self.texts[self.i]);
            self.i += 1;
        }
        Ok(s)
    }

    pub fn text(&mut self) -> Result<FlowText, PeleError> {
        let label_type = match self.types[self.i] {
            FlowToken::Str => LabelType::String,
            FlowToken::MdStr => LabelType::Markdown,
            FlowToken::Text | FlowToken::TagStart | FlowToken::TagEnd | FlowToken::UnicodeText => LabelType::Text,
            _ => return Err(self.fail(&format!("{TEXT_TOKENS}, 'TAGEND', 'STR', 'MD_STR'"))),
        };
        let mut s = self.texts[self.i].clone();
        self.i += 1;
        while matches!(
            self.types[self.i],
            FlowToken::Text | FlowToken::TagStart | FlowToken::TagEnd | FlowToken::UnicodeText
        ) {
            s.push_str(&self.texts[self.i]);
            self.i += 1;
        }
        Ok(FlowText { text: s, label_type })
    }

    pub fn closed(&mut self, token: FlowToken) -> Result<(), PeleError> {
        self.expect(token, TEXT_TOKENS)?;
        Ok(())
    }

    pub fn edge_text(&mut self) -> Result<FlowText, PeleError> {
        let label_type = match self.types[self.i] {
            FlowToken::Str => LabelType::String,
            FlowToken::MdStr => LabelType::Markdown,
            FlowToken::EdgeText | FlowToken::UnicodeText => LabelType::Text,
            _ => return Err(self.fail("'EDGE_TEXT', 'STR', 'MD_STR'")),
        };
        let mut s = self.texts[self.i].clone();
        self.i += 1;
        while matches!(self.types[self.i], FlowToken::EdgeText | FlowToken::UnicodeText) {
            s.push_str(&self.texts[self.i]);
            self.i += 1;
        }
        Ok(FlowText { text: s, label_type })
    }

    pub fn text_no_tags(&mut self) -> Result<FlowText, PeleError> {
        let t = self.types[self.i];
        let label_type = if t == FlowToken::Str {
            LabelType::Text
        } else if t == FlowToken::MdStr {
            LabelType::Markdown
        } else if is_no_tags_token(t, self.dialect) {
            LabelType::Text
        } else {
            return Err(self.fail("'NODE_STRING', 'STR', 'MD_STR'"));
        };
        let mut s = self.texts[self.i].clone();
        self.i += 1;
        while is_no_tags_token(self.types[self.i], self.dialect) {
            s.push_str(&self.texts[self.i]);
            self.i += 1;
        }
        Ok(FlowText { text: s, label_type })
    }

    pub fn shape_data(&mut self) -> String {
        self.data_from = self.i;
        let mut s = self.texts[self.i].clone();
        self.i += 1;
        while self.types[self.i] == FlowToken::ShapeData {
            s.push_str(&self.texts[self.i]);
            self.i += 1;
        }
        self.data_to = self.i - 1;
        s
    }

    pub fn parse_vertex_spec(&mut self) -> Result<ParsedVertex, PeleError> {
        let id = self.id_string()?;
        let mut label: Option<FlowText> = None;
        let mut node_type: Option<&'static str> = None;
        let mut props: Option<IndexMap<String, String>> = None;

        match self.types[self.i] {
            FlowToken::Sqs => {
                self.i += 1;
                label = Some(self.text()?);
                self.closed(FlowToken::Sqe)?;
                node_type = Some("square");
            }
            FlowToken::DoubleCircleStart => {
                self.i += 1;
                label = Some(self.text()?);
                self.closed(FlowToken::DoubleCircleEnd)?;
                node_type = Some("doublecircle");
            }
            FlowToken::Ps => {
                self.i += 1;
                if self.types[self.i] == FlowToken::Ps {
                    self.i += 1;
                    label = Some(self.text()?);
                    self.closed(FlowToken::Pe)?;
                    self.expect(FlowToken::Pe, "")?;
                    node_type = Some("circle");
                } else {
                    label = Some(self.text()?);
                    self.closed(FlowToken::Pe)?;
                    node_type = Some("round");
                }
            }
            FlowToken::EllipseStart => {
                self.i += 1;
                label = Some(self.text()?);
                self.closed(FlowToken::EllipseEnd)?;
                node_type = Some("ellipse");
            }
            FlowToken::StadiumStart => {
                self.i += 1;
                label = Some(self.text()?);
                self.closed(FlowToken::StadiumEnd)?;
                node_type = Some("stadium");
            }
            FlowToken::SubroutineStart => {
                self.i += 1;
                label = Some(self.text()?);
                self.closed(FlowToken::SubroutineEnd)?;
                node_type = Some("subroutine");
            }
            FlowToken::VertexWithPropsStart => {
                self.i += 1;
                let field = self.expect(FlowToken::NodeString, "")?;
                self.expect(FlowToken::Colon, "")?;
                let value = self.expect(FlowToken::NodeString, "")?;
                self.expect(FlowToken::Pipe, "")?;
                label = Some(self.text()?);
                self.closed(FlowToken::Sqe)?;
                node_type = Some("rect");
                let mut map = IndexMap::new();
                map.insert(field, value);
                props = Some(map);
            }
            FlowToken::CylinderStart => {
                self.i += 1;
                label = Some(self.text()?);
                self.closed(FlowToken::CylinderEnd)?;
                node_type = Some("cylinder");
            }
            FlowToken::DiamondStart => {
                self.i += 1;
                if self.types[self.i] == FlowToken::DiamondStart {
                    self.i += 1;
                    label = Some(self.text()?);
                    self.closed(FlowToken::DiamondStop)?;
                    self.expect(FlowToken::DiamondStop, "")?;
                    node_type = Some("hexagon");
                } else {
                    label = Some(self.text()?);
                    self.closed(FlowToken::DiamondStop)?;
                    node_type = Some("diamond");
                }
            }
            FlowToken::TagEnd => {
                self.i += 1;
                label = Some(self.text()?);
                self.closed(FlowToken::Sqe)?;
                node_type = Some("odd");
            }
            FlowToken::TrapStart => {
                self.i += 1;
                label = Some(self.text()?);
                if self.types[self.i] == FlowToken::InvTrapEnd {
                    self.i += 1;
                    node_type = Some("lean_right");
                } else {
                    self.closed(FlowToken::TrapEnd)?;
                    node_type = Some("trapezoid");
                }
            }
            FlowToken::InvTrapStart => {
                self.i += 1;
                label = Some(self.text()?);
                if self.types[self.i] == FlowToken::TrapEnd {
                    self.i += 1;
                    node_type = Some("lean_left");
                } else {
                    self.closed(FlowToken::InvTrapEnd)?;
                    node_type = Some("inv_trapezoid");
                }
            }
            _ => {}
        }

        Ok(ParsedVertex { id, label, node_type, props })
    }

    pub fn parse_raw_link(&mut self) -> Result<ParsedRawLink, PeleError> {
        let mut id: Option<String> = None;
        if self.types[self.i] == FlowToken::LinkId {
            id = Some(self.texts[self.i].clone());
            self.i += 1;
        }
        if self.types[self.i] == FlowToken::Link {
            let end = self.texts[self.i].clone();
            self.i += 1;
            let mut text = None;
            if self.types[self.i] == FlowToken::Pipe {
                self.i += 1;
                text = Some(self.text()?);
                self.closed(FlowToken::Pipe)?;
                if self.types[self.i] == FlowToken::Space {
                    self.i += 1;
                }
            }
            return Ok(ParsedRawLink { id, end, start: None, text });
        }
        if self.types[self.i] == FlowToken::StartLink {
            let start = self.texts[self.i].clone();
            self.i += 1;
            let label = self.edge_text()?;
            let end = self.expect(FlowToken::Link, "'EDGE_TEXT'")?;
            return Ok(ParsedRawLink {
                id,
                end,
                start: Some(start),
                text: Some(label),
            });
        }
        Err(self.fail("'LINK', 'START_LINK'"))
    }

    pub fn style(&mut self) -> Result<String, PeleError> {
        if !is_style_part(self.types[self.i]) {
            return Err(self.fail("'NODE_STRING', 'NUM', 'COLON', 'BRKT'"));
        }
        let mut s = self.texts[self.i].clone();
        self.i += 1;
        while is_style_part(self.types[self.i]) {
            s.push_str(&self.texts[self.i]);
            self.i += 1;
        }
        Ok(s)
    }

    pub fn styles_opt(&mut self) -> Result<Vec<String>, PeleError> {
        let mut out = vec![self.style()?];
        while self.types[self.i] == FlowToken::Comma {
            self.i += 1;
            out.push(self.style()?);
        }
        Ok(out)
    }

    pub fn parse_link_style(&mut self) -> Result<ParsedLinkStyle, PeleError> {
        self.i += 1;
        self.expect(FlowToken::Space, "")?;
        let positions = if self.types[self.i] == FlowToken::Default {
            let s = self.texts[self.i].clone();
            self.i += 1;
            vec![s]
        } else {
            let mut pos = vec![self.expect(FlowToken::Num, "'DEFAULT'")?];
            while self.types[self.i] == FlowToken::Comma {
                self.i += 1;
                pos.push(self.expect(FlowToken::Num, "")?);
            }
            pos
        };
        self.expect(FlowToken::Space, "")?;
        if self.types[self.i] != FlowToken::Interpolate {
            return Ok(ParsedLinkStyle {
                positions,
                interpolate: None,
                styles: Some(self.styles_opt()?),
            });
        }
        self.i += 1;
        self.expect(FlowToken::Space, "")?;
        let interpolate = self.alpha_num()?;
        let styles = if self.types[self.i] == FlowToken::Space {
            self.i += 1;
            Some(self.styles_opt()?)
        } else {
            None
        };
        Ok(ParsedLinkStyle {
            positions,
            interpolate: Some(interpolate),
            styles,
        })
    }

    fn parse_link_tail(&mut self, id: String, url: String) -> Result<ParsedClick, PeleError> {
        if self.types[self.i] != FlowToken::Space {
            return Ok(ParsedClick::Link {
                id,
                url,
                target: None,
                tooltip: None,
            });
        }
        self.i += 1;
        if self.types[self.i] == FlowToken::LinkTarget {
            let target = self.texts[self.i].clone();
            self.i += 1;
            return Ok(ParsedClick::Link {
                id,
                url,
                target: Some(target),
                tooltip: None,
            });
        }
        let tooltip = self.expect(FlowToken::Str, "'LINK_TARGET'")?;
        let target = if self.types[self.i] == FlowToken::Space {
            self.i += 1;
            Some(self.expect(FlowToken::LinkTarget, "")?)
        } else {
            None
        };
        Ok(ParsedClick::Link {
            id,
            url,
            target,
            tooltip: Some(tooltip),
        })
    }

    pub fn parse_click(&mut self) -> Result<ParsedClick, PeleError> {
        let id = self.texts[self.i].clone();
        self.i += 1;
        match self.types[self.i] {
            FlowToken::CallbackName => {
                let name = self.texts[self.i].clone();
                self.i += 1;
                let args = if self.types[self.i] == FlowToken::CallbackArgs {
                    let a = self.texts[self.i].clone();
                    self.i += 1;
                    Some(a)
                } else {
                    None
                };
                let tooltip = if self.types[self.i] == FlowToken::Space {
                    self.i += 1;
                    Some(self.expect(FlowToken::Str, "")?)
                } else {
                    None
                };
                Ok(ParsedClick::Callback {
                    id,
                    name: Some(name),
                    args,
                    tooltip,
                })
            }
            FlowToken::Href => {
                self.i += 1;
                let url = self.expect(FlowToken::Str, "")?;
                self.parse_link_tail(id, url)
            }
            FlowToken::Str => {
                let url = self.texts[self.i].clone();
                self.i += 1;
                self.parse_link_tail(id, url)
            }
            _ => {
                let name = self.alpha_num()?;
                let tooltip = if self.types[self.i] == FlowToken::Space {
                    self.i += 1;
                    Some(self.expect(FlowToken::Str, "")?)
                } else {
                    None
                };
                Ok(ParsedClick::Callback {
                    id,
                    name: Some(name),
                    args: None,
                    tooltip,
                })
            }
        }
    }

    pub fn parse_header_direction(&mut self) -> Result<String, PeleError> {
        let agent = self.dialect == FlowDialect::Agentflow;
        while matches!(self.types[self.i], FlowToken::Space | FlowToken::Newline) || (agent && self.types[self.i] == FlowToken::Comment) {
            self.i += 1;
        }
        let exp_graph = if agent { "'SPACE', 'NEWLINE', 'COMMENT'" } else { "'SPACE', 'NEWLINE'" };
        self.expect(FlowToken::Graph, exp_graph)?;
        if self.types[self.i] == FlowToken::NoDir {
            self.i += 1;
            return Ok("TB".to_string());
        }
        let dir = self.expect(FlowToken::Dir, "'NODIR'")?;
        let mut t = self.types[self.i];
        if t == FlowToken::Space {
            while self.types[self.i] == FlowToken::Space {
                self.i += 1;
            }
            t = self.types[self.i];
            if t != FlowToken::Newline {
                return Err(self.fail("'NEWLINE', 'SPACE'"));
            }
        } else if !matches!(t, FlowToken::Semi | FlowToken::Newline) && !(agent && t == FlowToken::Comment) {
            let exp = if agent {
                "'COMMENT', 'SEMI', 'NEWLINE', 'SPACE'"
            } else {
                "'SEMI', 'NEWLINE', 'SPACE'"
            };
            return Err(self.fail(exp));
        }
        self.i += 1;
        Ok(dir)
    }
}
