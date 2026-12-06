//! Scene tree inspection (`dolly outline`) and `--set` override target resolution.

use std::collections::HashSet;

use crate::core::easing::Easing;

use crate::scene::motion::{PropKey, TrackKey};
use crate::scene::nodes_generated::{NodeKind, Prop};
use crate::scene::paint::RectF64;
use crate::scene::state::SceneState;
use crate::scene::values::{PropKind, SceneError, ScenePaint, SceneValue, json_escape_string, shadows_json};

#[derive(Debug, Clone)]
pub struct SceneInspectedProp {
    pub name: String,
    pub value: String,
    pub source: String,
    pub timeline: Option<String>,
}

#[derive(Debug, Clone)]
pub struct SceneInspectedNode {
    pub id: usize,
    pub parent: Option<usize>,
    pub depth: usize,
    pub kind: String,
    pub key: Option<String>,
    pub bounds: RectF64,
    pub props: Vec<SceneInspectedProp>,
}

fn easing_swift_name(e: Easing) -> &'static str {
    match e {
        Easing::Linear => "linear",
        Easing::InQuad => "inQuad",
        Easing::OutQuad => "outQuad",
        Easing::InOutQuad => "inOutQuad",
        Easing::InCubic => "inCubic",
        Easing::OutCubic => "outCubic",
        Easing::InOutCubic => "inOutCubic",
        Easing::InQuart => "inQuart",
        Easing::OutQuart => "outQuart",
        Easing::InOutQuart => "inOutQuart",
        Easing::InQuint => "inQuint",
        Easing::OutQuint => "outQuint",
        Easing::InOutQuint => "inOutQuint",
        Easing::InSine => "inSine",
        Easing::OutSine => "outSine",
        Easing::InOutSine => "inOutSine",
        Easing::InExpo => "inExpo",
        Easing::OutExpo => "outExpo",
        Easing::InOutExpo => "inOutExpo",
        Easing::InCirc => "inCirc",
        Easing::OutCirc => "outCirc",
        Easing::InOutCirc => "inOutCirc",
        Easing::InBack => "inBack",
        Easing::OutBack => "outBack",
        Easing::InOutBack => "inOutBack",
        Easing::InElastic => "inElastic",
        Easing::OutElastic => "outElastic",
        Easing::InOutElastic => "inOutElastic",
        Easing::OutBounce => "outBounce",
        Easing::Smooth => "smooth",
    }
}

pub fn format_inspect_num(x: f64) -> String {
    if x.is_finite() {
        if x == x.trunc() && x.abs() < 1e15 {
            format!("{}", x as i64)
        } else {
            format!("{x}")
        }
    } else {
        "null".to_string()
    }
}

pub fn value_json(v: &SceneValue, kind: &PropKind) -> String {
    let n = format_inspect_num;
    let q = json_escape_string;
    match v {
        SceneValue::Number(x) => n(*x),
        SceneValue::Length(crate::scene::values::SceneLength::Px(x)) => n(*x),
        SceneValue::Length(crate::scene::values::SceneLength::Percent(x)) => q(&format!("{}%", n(*x))),
        SceneValue::Length(crate::scene::values::SceneLength::Auto) => q("auto"),
        SceneValue::Edges(e) => {
            let parts: Vec<String> = e.iter().map(|&x| n(x)).collect();
            format!("[{}]", parts.join(","))
        }
        SceneValue::Numbers(e) => {
            let parts: Vec<String> = e.iter().map(|&x| n(x)).collect();
            format!("[{}]", parts.join(","))
        }
        SceneValue::Vec2(x, y) => format!("[{},{}]", n(*x), n(*y)),
        SceneValue::Color(c) => ScenePaint::Color(*c).to_json(),
        SceneValue::Paint(p) => p.to_json(),
        SceneValue::Filters(filters) => {
            let items: Vec<String> = filters
                .iter()
                .map(|f| format!("{{\"name\":{},\"value\":{}}}", q(f.kind.name()), n(f.value)))
                .collect();
            format!("[{}]", items.join(","))
        }
        SceneValue::Shadows(ss) => shadows_json(ss),
        SceneValue::String(s) => q(s),
        SceneValue::Bool(b) => (if *b { "true" } else { "false" }).to_string(),
        SceneValue::OptionalBool(b) => match b {
            Some(true) => "true".to_string(),
            Some(false) => "false".to_string(),
            None => "null".to_string(),
        },
        SceneValue::Choice(i) => {
            if matches!(kind, PropKind::TextWrap) {
                return match i {
                    2 => q("pre"),
                    1 => "true".to_string(),
                    _ => "false".to_string(),
                };
            }
            if let Some(s) = kind.choice_str(*i) {
                return q(s);
            }
            n(*i as f64)
        }
        SceneValue::Points(ps) => {
            let items: Vec<String> = ps.iter().map(|(x, y)| format!("[{},{}]", n(*x), n(*y))).collect();
            format!("[{}]", items.join(","))
        }
    }
}

fn inspectable_props(kind: NodeKind) -> Vec<Prop> {
    Prop::ALL.iter().copied().filter(|&p| kind.has_prop(p) && !p.is_internal()).collect()
}

impl SceneState {
    pub fn inspect(&self, all: bool) -> Vec<SceneInspectedNode> {
        let Some((root, _, _)) = self.root else {
            return Vec::new();
        };
        let mut out = Vec::new();
        let props_by_kind: Vec<Vec<Prop>> = NodeKind::ALL.iter().copied().map(inspectable_props).collect();

        let inspect_code = |id: usize, code: usize, is_set: bool, name: &str, kind: &PropKind, props: &mut Vec<SceneInspectedProp>| {
            let k = PropKey { node: id, prop: code };
            let driven = !self.driven.is_empty() && self.driven.contains(&k);
            let mut timed = self.motion.has_track(k);
            let mut set = is_set;
            if timed && self.motion.track_count(k) == 1 && matches!(self.motion.track_key_at(k, f64::INFINITY), Some((_, TrackKey::Set(_)))) {
                timed = false;
                set = true;
            }
            let source = if driven {
                "code"
            } else if timed {
                "timeline"
            } else if set {
                "set"
            } else {
                "default"
            };
            if !all && source == "default" {
                return;
            }
            let Some(value) = self.document.get_code(code, id) else {
                return;
            };
            let timeline = if timed {
                self.motion.track_key_at(k, self.shown_at).map(|(time, key)| match key {
                    TrackKey::Set(v) => {
                        format!("{{\"set\":{},\"at\":{time}}}", value_json(&v, kind))
                    }
                    TrackKey::Unset => format!("{{\"unset\":true,\"at\":{time}}}"),
                    TrackKey::Tween { to, duration, easing } => format!(
                        "{{\"tween\":{},\"at\":{time},\"seconds\":{duration},\"easing\":\"{}\"}}",
                        value_json(&to, kind),
                        easing_swift_name(easing)
                    ),
                    TrackKey::Spring {
                        to,
                        duration,
                        mass,
                        stiffness,
                        damping,
                    } => format!(
                        "{{\"spring\":{},\"at\":{time},\"seconds\":{duration},\"mass\":{mass},\"stiffness\":{stiffness},\"damping\":{damping}}}",
                        value_json(&to, kind)
                    ),
                })
            } else {
                None
            };
            props.push(SceneInspectedProp {
                name: name.to_string(),
                value: value_json(&value, kind),
                source: source.to_string(),
                timeline,
            });
        };

        fn walk(
            state: &SceneState,
            props_by_kind: &[Vec<Prop>],
            inspect_code: &dyn Fn(usize, usize, bool, &str, &PropKind, &mut Vec<SceneInspectedProp>),
            id: usize,
            parent: Option<usize>,
            depth: usize,
            out: &mut Vec<SceneInspectedNode>,
        ) {
            let Some(n) = state.document.node(id) else {
                return;
            };
            let mut props = Vec::new();
            for &p in &props_by_kind[n.kind as usize] {
                inspect_code(id, p as usize, n.values[p as usize].is_some(), p.name(), &p.kind(), &mut props);
            }
            for &code in state.document.custom_codes(id) {
                if let Some((name, kind)) = state.document.prop_info(code) {
                    inspect_code(id, code, state.document.is_set(code, id), &name, &kind, &mut props);
                }
            }
            let key_str = state.document.node_value(n, Prop::Key);
            let key = key_str.as_str();
            out.push(SceneInspectedNode {
                id,
                parent,
                depth,
                kind: state.document.kind_name(id).to_string(),
                key: if key.is_empty() { None } else { Some(key.to_string()) },
                bounds: state.document.frame_of(id),
                props,
            });
            for &c in &n.children {
                walk(state, props_by_kind, inspect_code, c, Some(id), depth + 1, out);
            }
        }

        walk(self, &props_by_kind, &inspect_code, root, None, 0, &mut out);
        for id in 1..self.document.nodes.len() {
            if id == root {
                continue;
            }
            if let Some(n) = self.document.node(id)
                && n.parent == 0
                && !self.document.node_value(n, Prop::Key).as_str().is_empty()
            {
                walk(self, &props_by_kind, &inspect_code, id, None, 0, &mut out);
            }
        }
        out
    }

    pub fn override_target(&self, key: &str) -> Result<(usize, Vec<usize>), SceneError> {
        let mut named: Vec<(usize, String)> = Vec::new();
        for id in 1..self.document.nodes.len() {
            if let Some(n) = self.document.node(id) {
                let s = self.document.node_value(n, Prop::Key);
                let s = s.as_str();
                if !s.is_empty() {
                    named.push((id, s.to_string()));
                }
            }
        }
        let hit = named
            .iter()
            .filter(|(_, name)| key.starts_with(&format!("{name}.")))
            .max_by(|a, b| a.1.len().cmp(&b.1.len()).then_with(|| b.0.cmp(&a.0)));
        let Some((id, name)) = hit else {
            let mut names: Vec<String> = named.into_iter().map(|(_, s)| s).collect::<HashSet<_>>().into_iter().collect();
            names.sort();
            let preview: Vec<&str> = names.iter().take(30).map(String::as_str).collect();
            return Err(SceneError(format!("--set {key}: no node with that key; keyed nodes: {}", preview.join(", "))));
        };
        let id = *id;
        let target_node = self.document.node(id).unwrap();
        let asked = &key[name.len() + 1..];
        let prop_name = if asked == "value" && target_node.parent == 0 && target_node.kind == NodeKind::Node {
            "x"
        } else {
            asked
        };
        if let Some(vector) = Prop::vector_view(prop_name)
            && vector.iter().all(|&p| target_node.kind.has_prop(p))
        {
            return Ok((id, vector.iter().map(|&p| p as usize).collect()));
        }
        let component = if let Some((head, tail)) = prop_name.split_once('.')
            && !tail.contains('.')
            && let Some(vec) = Prop::vector_view(head)
        {
            match tail {
                "x" => Some(vec[0]),
                "y" => Some(vec[1]),
                _ => None,
            }
        } else {
            None
        };
        let mut codes: Vec<usize> = inspectable_props(target_node.kind).into_iter().map(|p| p as usize).collect();
        codes.extend_from_slice(self.document.custom_codes(id));

        for code in codes {
            let matches = match component {
                Some(comp) => code == comp as usize,
                None => self.document.prop_info(code).is_some_and(|(n, _)| n == prop_name),
            };
            if matches {
                return Ok((id, vec![code]));
            }
        }
        Err(SceneError(format!(
            "--set {key}: a {} has no property {prop_name}",
            self.document.kind_name(id)
        )))
    }
}
