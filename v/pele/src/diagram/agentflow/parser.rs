use crate::diagram::flowchart::lexer::FlowDialect;
use crate::diagram::flowchart::parser_core::{AGENT_SEPARATORS, FlowParser, ParsedClick, is_id_token, is_separator};
use crate::error::{PeleError, SourceMap};

use super::db::{AgentflowDb, ErrorSource};
use super::tokens::AgentToken;
use super::types::{DocItem, FlowText, LabelType, LinkInfo, Loc};

const STATEMENT_START: &str = "'COMMENT', 'SEMI', 'NEWLINE', 'SPACE', 'EOF', 'flow', 'global', 'connector', 'acc_title', 'acc_descr', 'acc_descr_multiline_value', 'STYLE', 'LINKSTYLE', 'CLASSDEF', 'CLASS', 'CLICK', 'NODE_STRING'";

struct Frame {
    global: bool,
    at: usize,
    id: Option<FlowText>,
    title: Option<FlowText>,
    data: Option<String>,
    data_from: usize,
    data_to: usize,
    list: Vec<DocItem>,
    collect: bool,
}

fn error_source<'a>(p: &'a FlowParser<'a>) -> ErrorSource<'a> {
    ErrorSource {
        source: p.source,
        brace_edits: p.brace_edits.as_deref(),
        origin: p.origin,
    }
}

fn span(p: &FlowParser<'_>, a: usize, b: usize) -> Loc {
    Loc {
        first_line: p.locs[4 * a],
        first_column: p.locs[4 * a + 1],
        last_line: p.locs[4 * b + 2],
        last_column: p.locs[4 * b + 3],
        start_byte: p.starts[a],
    }
}

fn attach(p: &FlowParser<'_>, db: &mut AgentflowDb, id: &str, data: &str, from: usize, to: usize) -> Result<(), PeleError> {
    let loc = span(p, from, to);
    let es = error_source(p);
    db.add_vertex(id, None, None, None, None, None, None, Some(data), Some(loc), Some(&es))?;
    db.extend_vertex_mapping(id, Some(loc));
    Ok(())
}

fn attach_data(p: &FlowParser<'_>, db: &mut AgentflowDb, id: &str, frame: &Frame) -> Result<(), PeleError> {
    let Some(ref data) = frame.data else {
        return Ok(());
    };
    let loc = span(p, frame.data_from, frame.data_to);
    let es = error_source(p);
    db.add_vertex(id, None, None, None, None, None, None, Some(data), Some(loc), Some(&es))
}

fn styled_vertex(p: &mut FlowParser<'_>, db: &mut AgentflowDb) -> Result<String, PeleError> {
    let from = p.i;
    let v = p.parse_vertex_spec()?;
    let es = error_source(p);
    db.add_vertex(&v.id, v.label.as_ref(), v.node_type, None, None, None, v.props, None, None, Some(&es))?;
    db.add_vertex_mapping(&v.id, v.node_type.is_some(), Some(span(p, from, p.i - 1)));
    if p.types[p.i] == AgentToken::StyleSeparator {
        p.i += 1;
        let cls = p.id_string()?;
        db.set_class(&v.id, &cls);
    }
    Ok(v.id)
}

fn node(p: &mut FlowParser<'_>, db: &mut AgentflowDb) -> Result<Vec<String>, PeleError> {
    let mut ids = vec![styled_vertex(p, db)?];
    p.pending_data = None;
    loop {
        let data = (p.types[p.i] == AgentToken::ShapeData).then(|| p.shape_data());
        let from = p.data_from;
        let to = p.data_to;
        if p.types[p.i] != AgentToken::Space {
            p.pending_data = data;
            return Ok(ids);
        }
        while p.types[p.i] == AgentToken::Space {
            p.i += 1;
        }
        if p.types[p.i] != AgentToken::Amp {
            if data.is_some() {
                return Err(p.fail("'AMP'"));
            }
            return Ok(ids);
        }
        p.i += 1;
        if p.types[p.i] != AgentToken::Space {
            return Err(p.fail("'SPACE'"));
        }
        while p.types[p.i] == AgentToken::Space {
            p.i += 1;
        }
        let next = styled_vertex(p, db)?;
        if let Some(ref d) = data {
            let prev = ids.last().unwrap().clone();
            attach(p, db, &prev, d, from, to)?;
        }
        ids.push(next);
    }
}

fn link(p: &mut FlowParser<'_>) -> Result<LinkInfo, PeleError> {
    let raw = p.parse_raw_link()?;
    let mut info = AgentflowDb::destruct_link(&raw.end, raw.start.as_deref());
    if let Some(uid) = raw.id {
        info.id = Some(uid);
    }
    if raw.text.is_some() {
        info.text = raw.text;
    }
    Ok(info)
}

fn vertex_statement(p: &mut FlowParser<'_>, db: &mut AgentflowDb) -> Result<Vec<String>, PeleError> {
    let from = p.i;
    let mut stmt = node(p, db)?;
    if let Some(data) = p.pending_data.take() {
        let last = stmt.last().unwrap().clone();
        attach(p, db, &last, &data, p.data_from, p.data_to)?;
    }
    let mut nodes = stmt.clone();
    loop {
        if !matches!(p.types[p.i], AgentToken::Link | AgentToken::StartLink | AgentToken::LinkId) {
            return Ok(nodes);
        }
        let info = link(p)?;
        let next = node(p, db)?;
        if let Some(data) = p.pending_data.take() {
            let last = next.last().unwrap().clone();
            attach(p, db, &last, &data, p.data_from, p.data_to)?;
        }
        db.add_link(&stmt, &next, Some(&info))?;
        db.add_edge_mapping(&next, Some(span(p, from, p.i - 1)));
        let mut combined = next.clone();
        combined.extend(nodes);
        nodes = combined;
        stmt = next;
    }
}

fn header(p: &mut FlowParser<'_>, at: usize) -> Result<Frame, PeleError> {
    let _ = p.expect(AgentToken::Space, AGENT_SEPARATORS)?;
    let id = p.text_no_tags()?;
    let mut title = FlowText {
        text: String::new(),
        label_type: LabelType::Text,
    };
    if p.types[p.i] == AgentToken::Sqs {
        p.i += 1;
        title = p.text()?;
        p.closed(AgentToken::Sqe)?;
    }
    let data = (p.types[p.i] == AgentToken::ShapeData).then(|| p.shape_data());
    if !is_separator(p.types[p.i], FlowDialect::Agentflow) {
        return Err(p.fail(&format!("{AGENT_SEPARATORS}, 'SHAPE_DATA'")));
    }
    Ok(Frame {
        global: false,
        at,
        id: Some(id),
        title: Some(title),
        data,
        data_from: p.data_from,
        data_to: p.data_to,
        list: Vec::new(),
        collect: false,
    })
}

fn statement(p: &mut FlowParser<'_>, db: &mut AgentflowDb) -> Result<Option<DocItem>, PeleError> {
    let t = p.types[p.i];
    match t {
        AgentToken::Style => {
            p.i += 1;
            let _ = p.expect(AgentToken::Space, "")?;
            let id = p.id_string()?;
            let _ = p.expect(AgentToken::Space, "")?;
            let styles = p.styles_opt()?;
            let es = error_source(p);
            db.add_vertex(&id, None, None, Some(&styles), None, None, None, None, None, Some(&es))?;
            p.separator()?;
            Ok(None)
        }
        AgentToken::LinkStyle => {
            let ls = p.parse_link_style()?;
            if let Some(interp) = ls.interpolate {
                db.update_link_interpolate(&ls.positions, &interp)?;
            }
            if let Some(styles) = ls.styles {
                db.update_link(&ls.positions, styles)?;
            }
            p.separator()?;
            Ok(None)
        }
        AgentToken::ClassDef => {
            p.i += 1;
            let _ = p.expect(AgentToken::Space, "")?;
            let id = p.id_string()?;
            let _ = p.expect(AgentToken::Space, "")?;
            let styles = p.styles_opt()?;
            db.add_class(&id, &styles);
            p.separator()?;
            Ok(None)
        }
        AgentToken::Class => {
            p.i += 1;
            let _ = p.expect(AgentToken::Space, "")?;
            let ids = p.id_string()?;
            let _ = p.expect(AgentToken::Space, "")?;
            let cls = p.id_string()?;
            db.set_class(&ids, &cls);
            p.separator()?;
            Ok(None)
        }
        AgentToken::Click => {
            match p.parse_click()? {
                ParsedClick::Callback { id, name, args, tooltip } => {
                    db.set_click_event(&id, name.as_deref(), args.as_deref());
                    if let Some(tip) = tooltip {
                        db.set_tooltip(&id, Some(&tip));
                    }
                }
                ParsedClick::Link { id, url, target, tooltip } => {
                    db.set_link(&id, &url, target.as_deref());
                    if let Some(tip) = tooltip {
                        db.set_tooltip(&id, Some(&tip));
                    }
                }
            }
            p.separator()?;
            Ok(None)
        }
        AgentToken::Connector => {
            let at = p.i;
            p.i += 1;
            let frame = header(p, at)?;
            let sep = p.i;
            p.i += 1;
            let id = db.add_connector(frame.id.as_ref(), frame.title.as_ref());
            attach_data(p, db, &id, &frame)?;
            db.add_connector_mapping(frame.id.as_ref(), Some(span(p, frame.at, frame.at)), Some(span(p, sep, sep)));
            Ok(Some(DocItem::Single(id)))
        }
        AgentToken::DirectionTb => {
            p.i += 1;
            Ok(Some(DocItem::Dir("TB".to_string())))
        }
        AgentToken::DirectionBt => {
            p.i += 1;
            Ok(Some(DocItem::Dir("BT".to_string())))
        }
        AgentToken::DirectionRl => {
            p.i += 1;
            Ok(Some(DocItem::Dir("RL".to_string())))
        }
        AgentToken::DirectionLr => {
            p.i += 1;
            Ok(Some(DocItem::Dir("LR".to_string())))
        }
        AgentToken::DirectionTd => {
            p.i += 1;
            Ok(Some(DocItem::Dir("TD".to_string())))
        }
        AgentToken::AccTitle => {
            p.i += 1;
            let value = p.expect(AgentToken::AccTitleValue, "")?.trim().to_string();
            db.set_acc_title(&value);
            Ok(Some(DocItem::Single(value)))
        }
        AgentToken::AccDescr => {
            p.i += 1;
            let value = p.expect(AgentToken::AccDescrValue, "")?.trim().to_string();
            db.set_acc_description(&value);
            Ok(Some(DocItem::Single(value)))
        }
        AgentToken::AccDescrMultilineValue => {
            let value = p.texts[p.i].trim().to_string();
            p.i += 1;
            db.set_acc_description(&value);
            Ok(Some(DocItem::Single(value)))
        }
        _ => {
            if !is_id_token(t) {
                return Err(p.fail(STATEMENT_START));
            }
            let nodes = vertex_statement(p, db)?;
            p.separator()?;
            Ok(if nodes.is_empty() { None } else { Some(DocItem::List(nodes)) })
        }
    }
}

fn document(p: &mut FlowParser<'_>, db: &mut AgentflowDb) -> Result<(), PeleError> {
    let mut open: Vec<Frame> = Vec::new();
    let mut list: Vec<DocItem> = Vec::new();
    let mut collect = false;

    loop {
        let t = p.types[p.i];
        if t == AgentToken::End {
            break;
        }
        if t == AgentToken::EndKw {
            let Some(frame) = open.pop() else {
                break;
            };
            let at = p.i;
            p.i += 1;
            if frame.global {
                db.add_global(&list);
                list = frame.list;
                collect = frame.collect;
                continue;
            }
            let id = db.add_subgraph(frame.id.as_ref(), &list, frame.title.as_ref(), false);
            attach_data(p, db, &id, &frame)?;
            db.add_subgraph_mapping(
                frame.id.as_ref().map(|f| f.text.as_str()),
                Some(span(p, frame.at, frame.at)),
                Some(span(p, at, at)),
            );
            list = frame.list;
            collect = frame.collect;
            if collect {
                list.push(DocItem::Single(id));
            }
        } else if matches!(t, AgentToken::Semi | AgentToken::Newline | AgentToken::Space | AgentToken::Eof) {
            if collect {
                list.push(DocItem::Single(p.texts[p.i].clone()));
            }
            p.i += 1;
        } else if t == AgentToken::Comment {
            p.i += 1;
        } else if t == AgentToken::Flow || t == AgentToken::Global {
            let at = p.i;
            p.i += 1;
            let frame = if t == AgentToken::Global || is_separator(p.types[p.i], FlowDialect::Agentflow) {
                p.separator()?;
                Frame {
                    global: t == AgentToken::Global,
                    at,
                    id: None,
                    title: None,
                    data: None,
                    data_from: 0,
                    data_to: 0,
                    list,
                    collect,
                }
            } else {
                let mut f = header(p, at)?;
                f.list = list;
                f.collect = collect;
                p.i += 1;
                f
            };
            open.push(frame);
            list = Vec::new();
            collect = true;
        } else if let Some(item) = statement(p, db)?
            && collect
        {
            list.push(item);
        }
    }
    if !open.is_empty() {
        return Err(p.fail("'end'"));
    }
    Ok(())
}

pub fn parse_agentflow(source: &str, db: &mut AgentflowDb, raw: bool, origin: Option<&SourceMap<'_>>) -> Result<(), PeleError> {
    let mut p = FlowParser::new(source, FlowDialect::Agentflow, raw, origin);
    let dir = p.parse_header_direction()?;
    db.set_direction(&dir);
    document(&mut p, db)?;
    if p.types[p.i] != AgentToken::End {
        return Err(p.fail(STATEMENT_START));
    }
    Ok(())
}
