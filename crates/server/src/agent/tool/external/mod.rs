//! External MCP tool definitions and dispatch (`vv_*` tools on `POST /mcp`).

#[macro_use]
mod util;
mod agent;
mod issue;
mod media;
mod note;
mod note_defs;
mod vdp;

pub(in crate::agent::tool) use util::{call_external_tool, external_tool_definitions, is_external_tool};

#[cfg(test)]
mod tests {
    use std::collections::HashSet;

    use serde_json::Value;
    use vibevalley_protocol::{AgentExecutionMode, AgentRole, BaseMutateOp, EntityKind, IssueStatus, MediaImageFormat, NoteType, Priority};

    use super::util::EXTERNAL_TOOLS;
    use super::{external_tool_definitions, is_external_tool};

    fn collect_enum_values<'a>(schema: &'a Value, root: &'a Value, prop: &str) -> Vec<&'a str> {
        let Some(prop_val) = schema.get("properties").and_then(|p| p.get(prop)) else {
            return Vec::new();
        };
        if let Some(arr) = prop_val.get("enum").and_then(Value::as_array) {
            return arr.iter().filter_map(Value::as_str).collect();
        }
        if let Some(ref_path) = prop_val.get("$ref").and_then(Value::as_str)
            && let Some(def_name) = ref_path.strip_prefix("#/$defs/")
            && let Some(arr) = root
                .get("$defs")
                .and_then(|d| d.get(def_name))
                .and_then(|s| s.get("enum"))
                .and_then(Value::as_array)
        {
            return arr.iter().filter_map(Value::as_str).collect();
        }
        for key in ["anyOf", "oneOf"] {
            if let Some(variants) = prop_val.get(key).and_then(Value::as_array) {
                for v in variants {
                    if let Some(arr) = v.get("enum").and_then(Value::as_array) {
                        return arr.iter().filter_map(Value::as_str).collect();
                    }
                    if let Some(ref_path) = v.get("$ref").and_then(Value::as_str)
                        && let Some(def_name) = ref_path.strip_prefix("#/$defs/")
                        && let Some(arr) = root
                            .get("$defs")
                            .and_then(|d| d.get(def_name))
                            .and_then(|s| s.get("enum"))
                            .and_then(Value::as_array)
                    {
                        return arr.iter().filter_map(Value::as_str).collect();
                    }
                }
            }
        }
        Vec::new()
    }

    #[test]
    fn all_tools_declare_unique_name_op_and_object_schema() {
        assert_eq!(EXTERNAL_TOOLS.len(), 52);
        let mut names = HashSet::new();
        for tool in EXTERNAL_TOOLS.iter() {
            assert!(tool.name.starts_with("vv_"), "unexpected tool name: {}", tool.name);
            assert!(names.insert(tool.name), "duplicate tool name: {}", tool.name);
            assert!(!tool.op.is_empty(), "tool {} must declare an op", tool.name);
            assert!(!tool.description.is_empty(), "tool {} must have a description", tool.name);
            assert!(is_external_tool(tool.name));
            let schema = (tool.schema)();
            assert_eq!(
                schema.get("type").and_then(Value::as_str),
                Some("object"),
                "tool {} schema must be object",
                tool.name
            );
            assert!(schema.get("properties").is_some(), "tool {} schema must have properties", tool.name);
        }
        assert_eq!(external_tool_definitions().len(), 52);
    }

    #[test]
    fn derived_enum_values_match_protocol_all_variants() {
        let defs = external_tool_definitions();
        let find = |name: &str| defs.iter().find(|d| d.name == name).unwrap();

        let issue_list = &find("vv_issue_list").input_schema;
        let expected_statuses: Vec<&str> = IssueStatus::ALL.into_iter().map(IssueStatus::as_str).collect();
        assert_eq!(collect_enum_values(issue_list, issue_list, "status"), expected_statuses);

        let issue_create = &find("vv_issue_create").input_schema;
        let expected_priorities: Vec<&str> = Priority::ALL.into_iter().map(Priority::as_str).collect();
        assert_eq!(collect_enum_values(issue_create, issue_create, "priority"), expected_priorities);

        let agent_list = &find("vv_agent_list").input_schema;
        let expected_roles: Vec<&str> = AgentRole::ALL.into_iter().map(AgentRole::as_str).collect();
        let expected_modes: Vec<&str> = AgentExecutionMode::ALL.into_iter().map(AgentExecutionMode::as_str).collect();
        assert_eq!(collect_enum_values(agent_list, agent_list, "role"), expected_roles);
        assert_eq!(collect_enum_values(agent_list, agent_list, "mode"), expected_modes);

        let media_create = &find("vv_media_image_create").input_schema;
        assert_eq!(
            collect_enum_values(media_create, media_create, "format"),
            vec![MediaImageFormat::Text.as_str(), MediaImageFormat::Layout.as_str()]
        );

        let note_create = &find("vv_note_create").input_schema;
        let expected_note_types: Vec<&str> = NoteType::ALL.into_iter().map(NoteType::as_str).collect();
        assert_eq!(collect_enum_values(note_create, note_create, "noteType"), expected_note_types);

        let link_list = &find("vv_entity_link_list").input_schema;
        let expected_entities: Vec<&str> = EntityKind::ALL.into_iter().map(EntityKind::as_str).collect();
        assert_eq!(collect_enum_values(link_list, link_list, "entityKind"), expected_entities);

        let base_row_mutate = &find("vv_base_row_mutate").input_schema;
        let expected_ops: Vec<&str> = BaseMutateOp::ALL
            .into_iter()
            .map(|o| match o {
                BaseMutateOp::Add => "add",
                BaseMutateOp::Update => "update",
                BaseMutateOp::Delete => "delete",
                BaseMutateOp::Reorder => "reorder",
                BaseMutateOp::Upsert => "upsert",
            })
            .collect();
        assert_eq!(collect_enum_values(base_row_mutate, base_row_mutate, "op"), expected_ops);
    }

    #[test]
    fn list_tools_expose_pagination_and_patch_rejects_stringified_json() {
        let defs = external_tool_definitions();
        for name in [
            "vv_issue_list",
            "vv_note_list",
            "vv_agent_list",
            "vv_note_suggest",
            "vv_note_read",
            "vv_entity_link_list",
            "vv_note_link_list",
        ] {
            let props = defs
                .iter()
                .find(|d| d.name == name)
                .unwrap()
                .input_schema
                .get("properties")
                .and_then(Value::as_object)
                .unwrap();
            assert!(props.contains_key("limit"), "{name} missing limit");
            assert!(props.contains_key("offset"), "{name} missing offset");
        }

        let (p1, m1) = crate::agent::tool::shared::paginate_vec(
            vec![1, 2, 3, 4, 5],
            crate::agent::tool::shared::PageArgs {
                limit: Some(2),
                offset: Some(0),
            },
            50,
            200,
        );
        assert_eq!(p1, vec![1, 2]);
        assert_eq!(m1.total, 5);
        assert!(m1.has_more);
        assert_eq!(m1.next_offset, Some(2));

        let (p2, m2) = crate::agent::tool::shared::paginate_vec(
            vec![1, 2, 3, 4, 5],
            crate::agent::tool::shared::PageArgs {
                limit: Some(2),
                offset: Some(4),
            },
            50,
            200,
        );
        assert_eq!(p2, vec![5]);
        assert!(!m2.has_more);
        assert_eq!(m2.next_offset, None);

        assert!(serde_json::from_value::<super::note_defs::JsonMergePatch>(serde_json::json!({"a": 1})).is_ok());
        assert!(serde_json::from_value::<super::note_defs::JsonMergePatch>(serde_json::json!("{\"a\":1}")).is_err());
        assert!(serde_json::from_value::<super::note_defs::JsonMergePatch>(serde_json::json!([1, 2])).is_err());
    }
}
