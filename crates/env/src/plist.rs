//! Single XML-safe Apple `Info.plist` dictionary parser shared by `vibevalley-env`
//! and desktop binaries (`apps/mac`).

use std::collections::HashMap;

use quick_xml::Reader;
use quick_xml::events::Event;

pub fn xml_escape(raw: &str) -> String {
    quick_xml::escape::escape(raw).into_owned()
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PlistValue {
    String(String),
    Bool(bool),
}

#[derive(Debug, Default, Clone, PartialEq, Eq)]
pub struct PlistDict(HashMap<String, PlistValue>);

enum ParsedEntry<'a> {
    String { raw: &'a str, unescaped: String },
    Bool(bool),
}

fn walk_plist<'a>(xml: &'a str, mut on_entry: impl FnMut(&str, ParsedEntry<'a>) -> bool) {
    let mut reader = Reader::from_str(xml);
    let mut current_key: Option<String> = None;
    let mut in_key = false;
    let mut string_start: Option<usize> = None;
    let mut buf = String::new();
    let mut dict_depth = 0usize;

    loop {
        let pos_before = reader.buffer_position() as usize;
        let in_text = in_key || string_start.is_some();
        match reader.read_event() {
            Ok(Event::Start(e)) => match e.name().as_ref() {
                "dict" => dict_depth += 1,
                "key" if dict_depth <= 1 => {
                    in_key = true;
                    buf.clear();
                }
                "string" if dict_depth <= 1 && current_key.is_some() => {
                    string_start = Some(reader.buffer_position() as usize);
                    buf.clear();
                }
                _ if dict_depth <= 1 && current_key.is_some() => {
                    current_key = None;
                }
                _ => {}
            },
            Ok(Event::Empty(e)) if dict_depth <= 1 => {
                if let Some(key) = current_key.take() {
                    let entry = match e.name().as_ref() {
                        "true" => Some(ParsedEntry::Bool(true)),
                        "false" => Some(ParsedEntry::Bool(false)),
                        "string" => Some(ParsedEntry::String {
                            raw: "",
                            unescaped: String::new(),
                        }),
                        _ => None,
                    };
                    if let Some(entry) = entry
                        && !on_entry(&key, entry)
                    {
                        break;
                    }
                }
            }
            Ok(Event::Text(e)) if in_text => buf.push_str(e.as_ref()),
            Ok(Event::CData(e)) if in_text => buf.push_str(e.as_ref()),
            Ok(Event::GeneralRef(e)) if in_text => {
                if let Ok(Some(ch)) = e.resolve_char_ref() {
                    buf.push(ch);
                } else {
                    let name = e.as_ref();
                    if let Some(resolved) = quick_xml::escape::resolve_xml_entity(name) {
                        buf.push_str(resolved);
                    } else {
                        buf.push('&');
                        buf.push_str(name);
                        buf.push(';');
                    }
                }
            }
            Ok(Event::End(e)) => match e.name().as_ref() {
                "dict" => dict_depth = dict_depth.saturating_sub(1),
                "key" if in_key => {
                    in_key = false;
                    current_key = Some(buf.trim().to_string());
                    buf.clear();
                }
                "string" if string_start.is_some() => {
                    let start = string_start.take().unwrap_or(pos_before);
                    if let Some(key) = current_key.take()
                        && !on_entry(
                            &key,
                            ParsedEntry::String {
                                raw: &xml[start..pos_before],
                                unescaped: std::mem::take(&mut buf),
                            },
                        )
                    {
                        break;
                    }
                }
                _ => {}
            },
            Ok(Event::Eof) | Err(_) => break,
            _ => {}
        }
    }
}

impl PlistDict {
    pub fn parse(xml: &str) -> Self {
        let mut fields = HashMap::new();
        walk_plist(xml, |key, entry| {
            let value = match entry {
                ParsedEntry::String { unescaped, .. } => PlistValue::String(unescaped),
                ParsedEntry::Bool(b) => PlistValue::Bool(b),
            };
            fields.insert(key.to_owned(), value);
            true
        });
        Self(fields)
    }

    pub fn string(&self, key: &str) -> Option<&str> {
        match self.0.get(key) {
            Some(PlistValue::String(v)) => Some(v.as_str()),
            _ => None,
        }
    }

    pub fn bool(&self, key: &str) -> bool {
        matches!(self.0.get(key), Some(PlistValue::Bool(true)))
    }
}

pub fn plist_string<'a>(xml: &'a str, key: &str) -> Option<&'a str> {
    let mut found = None;
    walk_plist(xml, |k, entry| {
        if k == key
            && let ParsedEntry::String { raw, .. } = entry
        {
            found = Some(raw.trim());
            return false;
        }
        true
    });
    found
}

pub fn plist_version(xml: &str) -> Option<&str> {
    plist_string(xml, "VibeValleyVersion").or_else(|| plist_string(xml, "CFBundleShortVersionString"))
}
