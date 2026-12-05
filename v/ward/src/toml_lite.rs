//! Minimal deterministic TOML -> `serde_json::Value` parser for `ward.toml` and `ward.lock`.
//!
//! Supports `#` comments, `[table.path]`, `[[array.of.tables]]`, inline tables `{ k = v }`,
//! multiline arrays `[...]`, basic/literal strings, booleans, integers (`_`), and floats
//! with zero external crate dependencies beyond `serde_json`.

use serde_json::{Map, Number, Value};

pub fn parse_toml_to_json(input: &str) -> Result<Value, String> {
    let mut parser = Parser::new(input);
    parser.parse_document()
}

struct Parser<'a> {
    src: &'a str,
    bytes: &'a [u8],
    pos: usize,
    line: usize,
}

impl<'a> Parser<'a> {
    fn new(src: &'a str) -> Self {
        Self {
            src,
            bytes: src.as_bytes(),
            pos: 0,
            line: 1,
        }
    }

    fn err<T>(&self, msg: impl Into<String>) -> Result<T, String> {
        Err(format!("line {}: {}", self.line, msg.into()))
    }

    fn peek(&self) -> Option<u8> {
        self.bytes.get(self.pos).copied()
    }

    fn bump(&mut self) -> Option<u8> {
        let b = self.bytes.get(self.pos).copied()?;
        self.pos += 1;
        if b == b'\n' {
            self.line += 1;
        }
        Some(b)
    }

    fn skip_ws_and_comments(&mut self, allow_newlines: bool) {
        while let Some(b) = self.peek() {
            if b == b' ' || b == b'\t' || b == b'\r' || (allow_newlines && b == b'\n') {
                self.bump();
            } else if b == b'#' {
                while let Some(c) = self.peek() {
                    if c == b'\n' {
                        break;
                    }
                    self.bump();
                }
                if !allow_newlines {
                    break;
                }
            } else {
                break;
            }
        }
    }

    fn parse_document(&mut self) -> Result<Value, String> {
        let mut root = Map::new();
        let mut current_path: Vec<String> = Vec::new();
        let mut current_is_array = false;

        loop {
            self.skip_ws_and_comments(true);
            let Some(b) = self.peek() else {
                break;
            };
            if b == b'[' {
                self.bump();
                if self.peek() == Some(b'[') {
                    self.bump();
                    let path = self.parse_key_path()?;
                    self.skip_ws_and_comments(false);
                    if self.bump() != Some(b']') || self.bump() != Some(b']') {
                        return self.err("expected `]]` closing array-of-tables header");
                    }
                    ensure_array_table(&mut root, &path)?;
                    current_path = path;
                    current_is_array = true;
                } else {
                    let path = self.parse_key_path()?;
                    self.skip_ws_and_comments(false);
                    if self.bump() != Some(b']') {
                        return self.err("expected `]` closing table header");
                    }
                    ensure_table(&mut root, &path)?;
                    current_path = path;
                    current_is_array = false;
                }
                self.skip_line_end()?;
                continue;
            }

            let key_path = self.parse_key_path()?;
            self.skip_ws_and_comments(false);
            if self.bump() != Some(b'=') {
                return self.err("expected `=` after key");
            }
            self.skip_ws_and_comments(false);
            let val = self.parse_value()?;
            let target = resolve_target_map(&mut root, &current_path, current_is_array)?;
            insert_dotted(target, &key_path, val)?;
            self.skip_line_end()?;
        }

        Ok(Value::Object(root))
    }

    fn skip_line_end(&mut self) -> Result<(), String> {
        self.skip_ws_and_comments(false);
        match self.peek() {
            None => Ok(()),
            Some(b'\n') => {
                self.bump();
                Ok(())
            }
            Some(other) => self.err(format!("unexpected trailing character `{}`", other as char)),
        }
    }

    fn parse_key_path(&mut self) -> Result<Vec<String>, String> {
        let mut parts = Vec::new();
        loop {
            self.skip_ws_and_comments(false);
            parts.push(self.parse_single_key()?);
            self.skip_ws_and_comments(false);
            if self.peek() == Some(b'.') {
                self.bump();
            } else {
                break;
            }
        }
        Ok(parts)
    }

    fn parse_single_key(&mut self) -> Result<String, String> {
        match self.peek() {
            Some(b'"') => self.parse_basic_string(),
            Some(b'\'') => self.parse_literal_string(),
            Some(b) if is_bare_key_char(b) => {
                let start = self.pos;
                while let Some(c) = self.peek() {
                    if is_bare_key_char(c) {
                        self.bump();
                    } else {
                        break;
                    }
                }
                Ok(self.src[start..self.pos].to_owned())
            }
            _ => self.err("expected key"),
        }
    }

    fn parse_value(&mut self) -> Result<Value, String> {
        self.skip_ws_and_comments(false);
        match self.peek() {
            Some(b'"') => self.parse_basic_string().map(Value::String),
            Some(b'\'') => self.parse_literal_string().map(Value::String),
            Some(b'[') => self.parse_array(),
            Some(b'{') => self.parse_inline_table(),
            Some(_) => self.parse_scalar(),
            None => self.err("unexpected EOF expecting value"),
        }
    }

    fn parse_basic_string(&mut self) -> Result<String, String> {
        self.bump(); // '"'
        if self.peek() == Some(b'"') && self.bytes.get(self.pos + 1) == Some(&b'"') {
            self.bump();
            self.bump();
            if self.peek() == Some(b'\n') {
                self.bump();
            }
            let mut out = String::new();
            loop {
                let Some(b) = self.peek() else {
                    return self.err("unterminated multiline string");
                };
                if b == b'"' && self.bytes.get(self.pos + 1) == Some(&b'"') && self.bytes.get(self.pos + 2) == Some(&b'"') {
                    self.bump();
                    self.bump();
                    self.bump();
                    return Ok(out);
                }
                if b == b'\\' {
                    self.bump();
                    out.push(self.parse_escape()?);
                } else {
                    let ch = self.src[self.pos..].chars().next().unwrap();
                    for _ in 0..ch.len_utf8() {
                        self.bump();
                    }
                    out.push(ch);
                }
            }
        }

        let mut out = String::new();
        loop {
            let Some(b) = self.peek() else {
                return self.err("unterminated string");
            };
            if b == b'\n' {
                return self.err("newline inside single-line string");
            }
            if b == b'"' {
                self.bump();
                return Ok(out);
            }
            if b == b'\\' {
                self.bump();
                out.push(self.parse_escape()?);
            } else {
                let ch = self.src[self.pos..].chars().next().unwrap();
                for _ in 0..ch.len_utf8() {
                    self.bump();
                }
                out.push(ch);
            }
        }
    }

    fn parse_escape(&mut self) -> Result<char, String> {
        let Some(esc) = self.bump() else {
            return self.err("unterminated escape sequence");
        };
        match esc {
            b'n' => Ok('\n'),
            b'r' => Ok('\r'),
            b't' => Ok('\t'),
            b'\\' => Ok('\\'),
            b'"' => Ok('"'),
            b'u' => {
                let start = self.pos;
                for _ in 0..4 {
                    if self.bump().is_none() {
                        return self.err("short \\u escape");
                    }
                }
                let code = u32::from_str_radix(&self.src[start..self.pos], 16).map_err(|_| format!("line {}: bad \\u escape", self.line))?;
                char::from_u32(code).ok_or_else(|| format!("line {}: invalid unicode scalar", self.line))
            }
            other => self.err(format!("unsupported escape `\\{}`", other as char)),
        }
    }

    fn parse_literal_string(&mut self) -> Result<String, String> {
        self.bump(); // '\''
        let start = self.pos;
        while let Some(b) = self.peek() {
            if b == b'\'' {
                let s = self.src[start..self.pos].to_owned();
                self.bump();
                return Ok(s);
            }
            if b == b'\n' {
                return self.err("newline inside literal string");
            }
            self.bump();
        }
        self.err("unterminated literal string")
    }

    fn parse_array(&mut self) -> Result<Value, String> {
        self.bump(); // '['
        let mut items = Vec::new();
        loop {
            self.skip_ws_and_comments(true);
            if self.peek() == Some(b']') {
                self.bump();
                return Ok(Value::Array(items));
            }
            items.push(self.parse_value()?);
            self.skip_ws_and_comments(true);
            if self.peek() == Some(b',') {
                self.bump();
            } else if self.peek() == Some(b']') {
                self.bump();
                return Ok(Value::Array(items));
            } else {
                return self.err("expected `,` or `]` in array");
            }
        }
    }

    fn parse_inline_table(&mut self) -> Result<Value, String> {
        self.bump(); // '{'
        let mut map = Map::new();
        loop {
            self.skip_ws_and_comments(true);
            if self.peek() == Some(b'}') {
                self.bump();
                return Ok(Value::Object(map));
            }
            let key_path = self.parse_key_path()?;
            self.skip_ws_and_comments(false);
            if self.bump() != Some(b'=') {
                return self.err("expected `=` in inline table");
            }
            self.skip_ws_and_comments(false);
            let val = self.parse_value()?;
            insert_dotted(&mut map, &key_path, val)?;
            self.skip_ws_and_comments(true);
            if self.peek() == Some(b',') {
                self.bump();
            } else if self.peek() == Some(b'}') {
                self.bump();
                return Ok(Value::Object(map));
            } else {
                return self.err("expected `,` or `}` in inline table");
            }
        }
    }

    fn parse_scalar(&mut self) -> Result<Value, String> {
        let start = self.pos;
        while let Some(b) = self.peek() {
            if matches!(b, b' ' | b'\t' | b'\r' | b'\n' | b',' | b']' | b'}' | b'#') {
                break;
            }
            self.bump();
        }
        let raw = &self.src[start..self.pos];
        if raw == "true" {
            return Ok(Value::Bool(true));
        }
        if raw == "false" {
            return Ok(Value::Bool(false));
        }
        let clean = raw.replace('_', "");
        if let Ok(int_val) = clean.parse::<i64>() {
            return Ok(Value::Number(Number::from(int_val)));
        }
        if let Ok(uint_val) = clean.parse::<u64>() {
            return Ok(Value::Number(Number::from(uint_val)));
        }
        if let Ok(float_val) = clean.parse::<f64>()
            && let Some(num) = Number::from_f64(float_val)
        {
            return Ok(Value::Number(num));
        }
        self.err(format!("invalid scalar value `{raw}`"))
    }
}

fn is_bare_key_char(b: u8) -> bool {
    b.is_ascii_alphanumeric() || b == b'_' || b == b'-'
}

fn ensure_table<'a>(root: &'a mut Map<String, Value>, path: &[String]) -> Result<&'a mut Map<String, Value>, String> {
    let mut cur = root;
    for seg in path {
        let entry = cur.entry(seg.clone()).or_insert_with(|| Value::Object(Map::new()));
        cur = match entry {
            Value::Object(m) => m,
            Value::Array(arr) => arr
                .last_mut()
                .and_then(Value::as_object_mut)
                .ok_or_else(|| format!("invalid table path at `{seg}`"))?,
            _ => return Err(format!("key `{seg}` conflicts with non-table value")),
        };
    }
    Ok(cur)
}

fn ensure_array_table(root: &mut Map<String, Value>, path: &[String]) -> Result<(), String> {
    let (last, parents) = path.split_last().ok_or_else(|| "empty array table path".to_owned())?;
    let parent = ensure_table(root, parents)?;
    let entry = parent.entry(last.clone()).or_insert_with(|| Value::Array(Vec::new()));
    let Value::Array(arr) = entry else {
        return Err(format!("key `{last}` is not an array of tables"));
    };
    arr.push(Value::Object(Map::new()));
    Ok(())
}

fn resolve_target_map<'a>(root: &'a mut Map<String, Value>, path: &[String], is_array: bool) -> Result<&'a mut Map<String, Value>, String> {
    if path.is_empty() {
        return Ok(root);
    }
    if is_array {
        let (last, parents) = path.split_last().expect("non-empty");
        let parent = ensure_table(root, parents)?;
        parent
            .get_mut(last)
            .and_then(Value::as_array_mut)
            .and_then(|a| a.last_mut())
            .and_then(Value::as_object_mut)
            .ok_or_else(|| "missing active array table".to_owned())
    } else {
        ensure_table(root, path)
    }
}

fn insert_dotted(map: &mut Map<String, Value>, path: &[String], val: Value) -> Result<(), String> {
    let (last, parents) = path.split_last().ok_or_else(|| "empty key".to_owned())?;
    let target = ensure_table(map, parents)?;
    if target.contains_key(last) {
        return Err(format!("duplicate key `{last}`"));
    }
    target.insert(last.clone(), val);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_tables_arrays_of_tables_and_inline_tables() {
        let raw = r#"
            # comment
            [workspace]
            ignore = ["target/**", "node_modules/**"]

            [doctor.budgets]
            mod_rs_lines = 200
            default_rust = { warn = 600, deny = 900 }

            [[guard.rules]]
            id = "no-dbg"
            in = ["crates/**"]
            patterns = ["dbg!("]

            [[guard.rules]]
            id = "no-todo"
            in = ["v/**"]
            patterns = ["todo!("]
        "#;
        let v = parse_toml_to_json(raw).unwrap();
        assert_eq!(v["doctor"]["budgets"]["mod_rs_lines"], 200);
        assert_eq!(v["doctor"]["budgets"]["default_rust"]["deny"], 900);
        assert_eq!(v["guard"]["rules"].as_array().unwrap().len(), 2);
        assert_eq!(v["guard"]["rules"][1]["id"], "no-todo");
    }
}
