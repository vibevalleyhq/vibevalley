use std::sync::LazyLock;

use serde::Deserialize;

#[derive(Deserialize)]
pub(crate) struct TodoStatePrompts {
    pub(crate) waiting: String,
    pub(crate) working: String,
    pub(crate) done: String,
    pub(crate) failed: String,
    pub(crate) skipped: String,
}

#[derive(Deserialize)]
pub(crate) struct GraderPrompts {
    pub(crate) eval_system: String,
    pub(crate) extension_system: String,
}

#[derive(Deserialize)]
pub(crate) struct MemoryPrompts {
    pub(crate) remember_description: String,
    pub(crate) empty_note: String,
    pub(crate) remembered: String,
    pub(crate) rewrite_description: String,
    pub(crate) rewritten: String,
    pub(crate) section_heading: String,
}

#[derive(Deserialize)]
pub(crate) struct SubagentPrompts {
    pub(crate) spawn_description: String,
    pub(crate) helper_system: String,
    pub(crate) empty_brief: String,
    pub(crate) empty_output: String,
    pub(crate) failed: String,
}

#[derive(Deserialize)]
pub(crate) struct TodoPrompts {
    pub(crate) dup_id: String,
    pub(crate) self_wait: String,
    pub(crate) missing_dep: String,
    pub(crate) cycle: String,
    pub(crate) list_sep: String,
    pub(crate) empty: String,
    pub(crate) summary_head: String,
    pub(crate) ready: String,
    pub(crate) waiting: String,
    pub(crate) after_suffix: String,
    pub(crate) none_given: String,
    pub(crate) bad_id: String,
    pub(crate) empty_brief_for: String,
    pub(crate) too_many: String,
    pub(crate) missing_task: String,
    pub(crate) cannot_edit_closed: String,
    pub(crate) empty_brief: String,
    pub(crate) bad_transition: String,
    pub(crate) add_description: String,
    pub(crate) rejected: String,
    pub(crate) update_description: String,
    pub(crate) all_done_suffix: String,
    pub(crate) list_description: String,
}

#[derive(Deserialize)]
pub(crate) struct McpPrompts {
    pub(crate) invalid_config: String,
    pub(crate) resource_placeholder: String,
    pub(crate) connect_failed: String,
    pub(crate) call_failed: String,
    pub(crate) empty_content: String,
}

#[derive(Deserialize)]
pub(crate) struct SkillsPrompts {
    pub(crate) none: String,
    pub(crate) list_sep: String,
    pub(crate) not_found: String,
    pub(crate) unreadable: String,
    pub(crate) loaded: String,
    pub(crate) load_description: String,
    pub(crate) section_heading: String,
}

#[derive(Deserialize)]
pub(crate) struct AgentPrompts {
    pub(crate) todo_state: TodoStatePrompts,
    pub(crate) grader: GraderPrompts,
    pub(crate) memory: MemoryPrompts,
    pub(crate) subagent: SubagentPrompts,
    pub(crate) todo: TodoPrompts,
    pub(crate) mcp: McpPrompts,
    pub(crate) skills: SkillsPrompts,
}

static PROMPTS: LazyLock<AgentPrompts> = LazyLock::new(|| serde_json::from_str(include_str!("../assets/prompts.json")).expect("valid agent prompts.json"));

pub(crate) fn prompts() -> &'static AgentPrompts {
    &PROMPTS
}

pub(crate) fn render(template: &str, vars: &[(&str, &str)]) -> String {
    let mut out = template.to_owned();
    for (k, v) in vars {
        out = out.replace(&format!("{{{k}}}"), v);
    }
    out
}
