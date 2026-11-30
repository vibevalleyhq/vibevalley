//! Checks the step graph against the justfile before anything runs. The justfile owns the command lines and the
//! flow owns the composition; these rules keep the two from drifting or quietly doing the same work twice.

use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;
use std::process::Command;

use serde::Deserialize;
use serde_json::Value;

use super::step::{ALL, StepId};

/// Groups whose recipes are gate atoms: each one is exactly one flow step.
pub const GATE_GROUPS: &[&str] = &["rust", "audit", "gen", "ts", "mac", "mobile", "docs", "site", "fix"];
/// Recipes in this group are views: they hand over to `cargo xtask flow` and are not atoms.
const FLOW_GROUP: &str = "flow";

#[derive(Deserialize)]
struct Dump {
    recipes: BTreeMap<String, DumpRecipe>,
}

#[derive(Deserialize)]
struct DumpRecipe {
    #[serde(default)]
    attributes: Vec<Value>,
    #[serde(default)]
    body: Vec<Vec<Value>>,
    #[serde(default)]
    dependencies: Vec<Value>,
}

pub struct Recipe {
    pub group: Option<String>,
    pub body: String,
    pub dependencies: usize,
}

pub fn load(root: &Path) -> Result<BTreeMap<String, Recipe>, String> {
    let out = Command::new("just")
        .args(["--dump", "--dump-format", "json"])
        .current_dir(root)
        .output()
        .map_err(|err| format!("flow: cannot run `just --dump` ({err}); install just (brew install just)"))?;
    if !out.status.success() {
        return Err(format!("flow: `just --dump` failed:\n{}", String::from_utf8_lossy(&out.stderr)));
    }
    let dump: Dump = serde_json::from_slice(&out.stdout).map_err(|err| format!("flow: cannot read `just --dump` output: {err}"))?;
    Ok(dump
        .recipes
        .into_iter()
        .map(|(name, r)| {
            let group = r.attributes.iter().find_map(|a| a.get("group").and_then(Value::as_str).map(str::to_owned));
            let body = r
                .body
                .iter()
                .map(|line| line.iter().map(fragment).collect::<String>())
                .collect::<Vec<_>>()
                .join("\n");
            // Where it runs is part of what an atom does: `nsh check` in apps/mac/ui and in apps/mobile are two jobs.
            let place: String = r.attributes.iter().filter(|a| a.get("group").is_none()).map(Value::to_string).collect();
            let body = if place.is_empty() { body } else { format!("{place} {body}") };
            (
                name,
                Recipe {
                    group,
                    body,
                    dependencies: r.dependencies.len(),
                },
            )
        })
        .collect())
}

fn fragment(v: &Value) -> String {
    match v {
        Value::String(s) => s.clone(),
        other => other.to_string(),
    }
}

/// Every rule that fails, as one line each; empty when the graph is sound.
pub fn violations(recipes: &BTreeMap<String, Recipe>) -> Vec<String> {
    let mut out = Vec::new();
    let is_gate = |r: &Recipe| r.group.as_deref().is_some_and(|g| GATE_GROUPS.contains(&g));

    for (name, r) in recipes {
        if is_gate(r) && StepId::from_recipe(name).is_none() {
            out.push(format!(
                "recipe `{name}` is a gate atom (group {:?}) but no flow step names it: add it to xtask/src/flow/step.rs",
                r.group.as_deref().unwrap_or("")
            ));
        }
    }
    for id in ALL {
        match recipes.get(id.recipe()) {
            None => out.push(format!("step {id:?} names recipe `{}`, which the justfile does not have", id.recipe())),
            Some(r) if !is_gate(r) => out.push(format!(
                "step {id:?} names recipe `{}`, which is not in a gate group ({})",
                id.recipe(),
                GATE_GROUPS.join(", ")
            )),
            Some(_) => {}
        }
    }

    let mut bodies: BTreeMap<&str, Vec<&str>> = BTreeMap::new();
    for (name, r) in recipes {
        if r.group.as_deref() == Some(FLOW_GROUP) || name == "default" {
            continue;
        }
        if r.dependencies > 0 {
            out.push(format!(
                "atom `{name}` depends on other recipes: composing atoms is the flow's job, not a recipe's"
            ));
        }
        if calls_just(&r.body) {
            out.push(format!("atom `{name}` runs `just`: an atom is one command, and the flow composes atoms"));
        }
        bodies.entry(r.body.trim()).or_default().push(name);
    }
    for (body, names) in bodies {
        if names.len() > 1 {
            out.push(format!("atoms {} run the same command `{body}`: keep one", names.join(", ")));
        }
    }

    out.extend(dep_violations());
    out
}

fn calls_just(body: &str) -> bool {
    body.split(['\n', ';', '&', '|']).any(|cmd| cmd.split_whitespace().next() == Some("just"))
}

/// A dep may not sit in a later stage than its dependent, and deps may not form a cycle.
fn dep_violations() -> Vec<String> {
    let mut out = Vec::new();
    for id in ALL {
        for dep in id.spec().deps {
            if dep.spec().stage > id.spec().stage {
                out.push(format!("step {id:?} depends on {dep:?}, which runs in a later stage"));
            }
        }
    }
    let mut done = BTreeSet::new();
    for id in ALL {
        let mut path = Vec::new();
        if let Some(cycle) = find_cycle(*id, &mut path, &mut done) {
            out.push(format!("steps depend on each other in a cycle: {cycle}"));
            break;
        }
    }
    out
}

fn find_cycle(id: StepId, path: &mut Vec<StepId>, done: &mut BTreeSet<StepId>) -> Option<String> {
    if let Some(pos) = path.iter().position(|p| *p == id) {
        let cycle: Vec<String> = path[pos..].iter().chain([&id]).map(|s| format!("{s:?}")).collect();
        return Some(cycle.join(" -> "));
    }
    if done.contains(&id) {
        return None;
    }
    path.push(id);
    for dep in id.spec().deps {
        if let Some(c) = find_cycle(*dep, path, done) {
            return Some(c);
        }
    }
    path.pop();
    done.insert(id);
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    fn recipe(group: &str, body: &str) -> Recipe {
        Recipe {
            group: Some(group.to_owned()),
            body: body.to_owned(),
            dependencies: 0,
        }
    }

    fn sound() -> BTreeMap<String, Recipe> {
        ALL.iter()
            .map(|id| (id.recipe().to_owned(), recipe("rust", &format!("run {}", id.recipe()))))
            .collect()
    }

    #[test]
    fn the_step_table_is_acyclic_and_in_stage_order() {
        assert_eq!(dep_violations(), Vec::<String>::new());
    }

    #[test]
    fn a_justfile_matching_the_steps_passes() {
        assert_eq!(violations(&sound()), Vec::<String>::new());
    }

    #[test]
    fn a_gate_atom_without_a_step_fails() {
        let mut r = sound();
        r.insert("rust-new".to_owned(), recipe("rust", "cargo new-thing"));
        assert!(violations(&r)[0].contains("`rust-new` is a gate atom"));
    }

    #[test]
    fn a_step_without_its_recipe_fails() {
        let mut r = sound();
        r.remove("rust-clippy");
        assert!(violations(&r)[0].contains("RustClippy names recipe `rust-clippy`"));
    }

    #[test]
    fn atoms_that_compose_or_repeat_fail() {
        let mut r = sound();
        r.insert("tool-a".to_owned(), recipe("tool", "just rust-fmt rust-clippy"));
        r.insert(
            "tool-b".to_owned(),
            Recipe {
                dependencies: 1,
                ..recipe("tool", "echo b")
            },
        );
        r.insert("tool-c".to_owned(), recipe("tool", "run rust-fmt"));
        let v = violations(&r).join("\n");
        assert!(v.contains("atom `tool-a` runs `just`"), "{v}");
        assert!(v.contains("atom `tool-b` depends on other recipes"), "{v}");
        assert!(v.contains("run the same command `run rust-fmt`"), "{v}");
    }

    #[test]
    fn views_may_hand_over_to_the_flow() {
        let mut r = sound();
        r.insert("check".to_owned(), recipe("flow", "cargo xtask flow check"));
        r.insert("pr".to_owned(), recipe("flow", "cargo xtask flow pr"));
        assert_eq!(violations(&r), Vec::<String>::new());
    }
}
