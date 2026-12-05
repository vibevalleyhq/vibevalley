use crate::error::{PeleError, SourceMap};

use super::db::FlowDb;
use super::lexer::FlowDialect;
use super::parser_core::{FlowParser, ParsedClick, is_id_token};
use super::tokens::FlowToken;
use super::types::{DocItem, FlowLinkInfo, FlowText};

const STATEMENT_START: &str = "'SEMI', 'NEWLINE', 'SPACE', 'EOF', 'subgraph', 'acc_title', 'acc_descr', 'acc_descr_multiline_value', 'STYLE', 'LINKSTYLE', 'CLASSDEF', 'CLASS', 'CLICK', 'NODE_STRING'";

struct Frame {
    id: Option<FlowText>,
    title: Option<FlowText>,
    same_id_and_title: bool,
    list: Vec<DocItem>,
    collect: bool,
}

fn styled_vertex(p: &mut FlowParser<'_>, db: &mut FlowDb) -> Result<String, PeleError> {
    let v = p.parse_vertex_spec()?;
    db.add_vertex(&v.id, v.label, v.node_type, None, None, None, v.props, None)?;
    if p.types[p.i] == FlowToken::StyleSeparator {
        p.i += 1;
        let cls = p.id_string()?;
        db.set_class(&v.id, &cls);
    }
    Ok(v.id)
}

fn node(p: &mut FlowParser<'_>, db: &mut FlowDb) -> Result<Vec<String>, PeleError> {
    let mut ids = vec![styled_vertex(p, db)?];
    p.pending_data = None;
    loop {
        let data = (p.types[p.i] == FlowToken::ShapeData).then(|| p.shape_data());
        if p.types[p.i] != FlowToken::Space {
            p.pending_data = data;
            return Ok(ids);
        }
        while p.types[p.i] == FlowToken::Space {
            p.i += 1;
        }
        if p.types[p.i] != FlowToken::Amp {
            if data.is_some() {
                return Err(p.fail("'AMP'"));
            }
            return Ok(ids);
        }
        p.i += 1;
        if p.types[p.i] != FlowToken::Space {
            return Err(p.fail("'SPACE'"));
        }
        while p.types[p.i] == FlowToken::Space {
            p.i += 1;
        }
        let next = styled_vertex(p, db)?;
        if let Some(meta) = data {
            let last_id = ids.last().unwrap().clone();
            db.add_vertex(&last_id, None, None, None, None, None, None, Some(&meta))?;
        }
        ids.push(next);
    }
}

fn link(p: &mut FlowParser<'_>, db: &FlowDb) -> Result<FlowLinkInfo, PeleError> {
    let raw = p.parse_raw_link()?;
    let mut info = db.destruct_link(&raw.end, raw.start.as_deref());
    info.id = raw.id;
    if raw.text.is_some() {
        info.text = raw.text;
    }
    Ok(info)
}

fn vertex_statement(p: &mut FlowParser<'_>, db: &mut FlowDb, collect: bool) -> Result<Vec<String>, PeleError> {
    let mut stmt = node(p, db)?;
    if let Some(meta) = p.pending_data.take() {
        let last_id = stmt.last().unwrap().clone();
        db.add_vertex(&last_id, None, None, None, None, None, None, Some(&meta))?;
    }
    let mut nodes = stmt.clone();
    loop {
        if !matches!(p.types[p.i], FlowToken::Link | FlowToken::StartLink | FlowToken::LinkId) {
            return Ok(nodes);
        }
        let info = link(p, db)?;
        let next = node(p, db)?;
        if let Some(meta) = p.pending_data.take() {
            let last_id = next.last().unwrap().clone();
            db.add_vertex(&last_id, None, None, None, None, None, None, Some(&meta))?;
        }
        db.add_link(&stmt, &next, Some(&info))?;
        if collect {
            let mut combined = next.clone();
            combined.extend(nodes);
            nodes = combined;
        }
        stmt = next;
    }
}

fn subgraph_header(p: &mut FlowParser<'_>) -> Result<Frame, PeleError> {
    p.i += 1;
    let t = p.types[p.i];
    if matches!(t, FlowToken::Newline | FlowToken::Semi | FlowToken::Eof) {
        p.i += 1;
        return Ok(Frame {
            id: None,
            title: None,
            same_id_and_title: false,
            list: Vec::new(),
            collect: false,
        });
    }
    p.expect(FlowToken::Space, "'SEMI', 'NEWLINE', 'EOF'")?;
    let id = p.text_no_tags()?;
    let (title, same) = if p.types[p.i] == FlowToken::Sqs {
        p.i += 1;
        let t_val = p.text()?;
        p.closed(FlowToken::Sqe)?;
        (t_val, false)
    } else {
        (id.clone(), true)
    };
    if !matches!(p.types[p.i], FlowToken::Newline | FlowToken::Semi | FlowToken::Eof) {
        return Err(p.fail("'SEMI', 'NEWLINE', 'EOF', 'SQS'"));
    }
    p.i += 1;
    Ok(Frame {
        id: Some(id),
        title: Some(title),
        same_id_and_title: same,
        list: Vec::new(),
        collect: false,
    })
}

fn statement(p: &mut FlowParser<'_>, db: &mut FlowDb, collect: bool) -> Result<Option<DocItem>, PeleError> {
    let t = p.types[p.i];
    match t {
        FlowToken::Style => {
            p.i += 1;
            p.expect(FlowToken::Space, "")?;
            let id = p.id_string()?;
            p.expect(FlowToken::Space, "")?;
            let styles = p.styles_opt()?;
            db.add_vertex(&id, None, None, Some(styles), None, None, None, None)?;
            p.separator()?;
            Ok(None)
        }
        FlowToken::LinkStyle => {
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
        FlowToken::ClassDef => {
            p.i += 1;
            p.expect(FlowToken::Space, "")?;
            let id = p.id_string()?;
            p.expect(FlowToken::Space, "")?;
            let styles = p.styles_opt()?;
            db.add_class(&id, &styles);
            p.separator()?;
            Ok(None)
        }
        FlowToken::Class => {
            p.i += 1;
            p.expect(FlowToken::Space, "")?;
            let ids = p.id_string()?;
            p.expect(FlowToken::Space, "")?;
            let cls = p.id_string()?;
            db.set_class(&ids, &cls);
            p.separator()?;
            Ok(None)
        }
        FlowToken::Click => {
            match p.parse_click()? {
                ParsedClick::Callback { id, tooltip, .. } => {
                    db.set_click_event(&id);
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
        FlowToken::DirectionTb => {
            p.i += 1;
            Ok(Some(DocItem::Dir("TB".to_string())))
        }
        FlowToken::DirectionBt => {
            p.i += 1;
            Ok(Some(DocItem::Dir("BT".to_string())))
        }
        FlowToken::DirectionRl => {
            p.i += 1;
            Ok(Some(DocItem::Dir("RL".to_string())))
        }
        FlowToken::DirectionLr => {
            p.i += 1;
            Ok(Some(DocItem::Dir("LR".to_string())))
        }
        FlowToken::DirectionTd => {
            p.i += 1;
            Ok(Some(DocItem::Dir("TD".to_string())))
        }
        FlowToken::AccTitle => {
            p.i += 1;
            let value = p.expect(FlowToken::AccTitleValue, "")?.trim().to_string();
            db.set_acc_title(&value);
            Ok(Some(DocItem::Single(value)))
        }
        FlowToken::AccDescr => {
            p.i += 1;
            let value = p.expect(FlowToken::AccDescrValue, "")?.trim().to_string();
            db.set_acc_description(&value);
            Ok(Some(DocItem::Single(value)))
        }
        FlowToken::AccDescrMultilineValue => {
            let value = p.texts[p.i].trim().to_string();
            p.i += 1;
            db.set_acc_description(&value);
            Ok(Some(DocItem::Single(value)))
        }
        _ => {
            if !is_id_token(t) {
                return Err(p.fail(STATEMENT_START));
            }
            let nodes = vertex_statement(p, db, collect)?;
            p.separator()?;
            if nodes.is_empty() { Ok(None) } else { Ok(Some(DocItem::Many(nodes))) }
        }
    }
}

fn document(p: &mut FlowParser<'_>, db: &mut FlowDb) -> Result<(), PeleError> {
    let mut open: Vec<Frame> = Vec::new();
    let mut list: Vec<DocItem> = Vec::new();
    let mut collect = false;
    loop {
        let t = p.types[p.i];
        if t == FlowToken::End {
            break;
        }
        if t == FlowToken::EndKw {
            let Some(frame) = open.pop() else {
                break;
            };
            p.i += 1;
            let id = db.add_subgraph(frame.id.as_ref(), &list, frame.title.as_ref(), frame.same_id_and_title);
            list = frame.list;
            collect = frame.collect;
            if collect {
                list.push(DocItem::Single(id));
            }
        } else if matches!(t, FlowToken::Semi | FlowToken::Newline | FlowToken::Space | FlowToken::Eof) {
            if collect {
                list.push(DocItem::Single(p.texts[p.i].clone()));
            }
            p.i += 1;
        } else if t == FlowToken::Subgraph {
            let mut frame = subgraph_header(p)?;
            frame.list = list;
            frame.collect = collect;
            open.push(frame);
            list = Vec::new();
            collect = true;
        } else if let Some(item) = statement(p, db, collect)?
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

pub fn parse_flowchart(source: &str, db: &mut FlowDb, origin: Option<&SourceMap<'_>>) -> Result<(), PeleError> {
    let mut p = FlowParser::new(source, FlowDialect::Flowchart, false, origin);
    let dir = p.parse_header_direction()?;
    db.set_direction(&dir);
    document(&mut p, db)?;
    if p.types[p.i] != FlowToken::End {
        return Err(p.fail(STATEMENT_START));
    }
    Ok(())
}
