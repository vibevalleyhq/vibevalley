//! JSON-RPC MCP handler (`Mcp`) serving helper tools, `vv://` resources, and SEP-2640 skills.

use std::borrow::Cow;
use std::path::PathBuf;
use std::sync::Arc;

use serde_json::Value;
use v_oar::mcp::{
    McpHandler, RequestContext, ResourceContent, ResourceDef, ResourceTemplateDef, RpcError, ServerCapabilities, ServerInfo, SkillCatalog, ToolCallResult,
    ToolDef, dispatch_json, error_code, scrub_resource_content, scrub_tool_result,
};

use super::skills;
use crate::BoxFuture;
use crate::agent::tool::{ToolRegistry, run_mode_label_zh, tool_allowed_in_mode};
use crate::context::api::Mcp as McpGateway;

fn unknown_caller() -> &'static str {
    &crate::agent::profile::prompts::runtime_prompts().mcp.unknown_caller
}

/// JSON-RPC MCP endpoint serving helper tools, `vv://` resources, and SEP-2640 skills over `POST /mcp`.
pub struct Mcp {
    dispatch: Arc<ToolRegistry>,
    tools: Vec<ToolDef>,
    version: String,
    home: Option<PathBuf>,
}

impl Mcp {
    pub fn with_home(dispatch: Arc<ToolRegistry>, version: String, home: PathBuf) -> Arc<Mcp> {
        let tools = dispatch.helper_tool_defs(None, None);
        Arc::new(Mcp {
            dispatch,
            tools,
            version,
            home: Some(home),
        })
    }

    async fn tools_for_token(&self, bearer_token: Option<&str>) -> Option<Vec<ToolDef>> {
        let token = bearer_token.unwrap_or("");
        if token.is_empty() {
            let external = self.dispatch.external_tools();
            return Some(if external.is_empty() { self.tools.clone() } else { external });
        }
        let me = self.dispatch.session_for_token(token).await?;
        let mode = self.dispatch.session_mode(&me).await;
        Some(self.dispatch.helper_tool_defs(Some(&me), Some(mode)))
    }

    async fn dispatch_tool_for_token(&self, bearer_token: Option<&str>, name: &str, args_json: &str) -> Result<String, String> {
        let token = bearer_token.unwrap_or("");
        if token.is_empty() {
            if !matches!(name, "issue_list" | "issue_get") {
                return Err(unknown_caller().to_string());
            }
            return self.dispatch.call_readonly_issue_tool(name, args_json).await;
        }
        let Some(me) = self.dispatch.session_for_token(token).await else {
            return Err(unknown_caller().to_string());
        };
        let mode = self.dispatch.session_mode(&me).await;
        if !tool_allowed_in_mode(name, mode) {
            return Err(crate::agent::profile::prompts::render(
                &crate::agent::profile::prompts::runtime_prompts().mcp.mode_read_only_err,
                &[("mode", run_mode_label_zh(mode)), ("name", name)],
            ));
        }
        self.dispatch.call_helper(me, name, args_json).await
    }
}

impl McpHandler for Mcp {
    fn server_info(&self) -> ServerInfo {
        ServerInfo::new("vibevalley", self.version.clone())
    }

    fn capabilities(&self) -> ServerCapabilities {
        ServerCapabilities::default().with_tools().with_resources().with_skills_extension(true)
    }

    fn skills(&self) -> Option<&SkillCatalog> {
        Some(&skills::NOTE_SKILLS)
    }

    fn resolve_skills_async<'a>(&'a self, _ctx: &'a RequestContext) -> v_oar::mcp::BoxFuture<'a, Option<Cow<'a, SkillCatalog>>> {
        Box::pin(async move { Some(skills::catalog_for_home(self.home.as_deref()).await) })
    }

    fn authorize_read<'a>(&'a self, ctx: &'a RequestContext) -> v_oar::mcp::BoxFuture<'a, Result<(), RpcError>> {
        Box::pin(async move {
            let token = ctx.bearer_token.as_deref().unwrap_or("");
            if !token.is_empty() && self.dispatch.session_for_token(token).await.is_none() {
                return Err(RpcError::unauthorized(unknown_caller()));
            }
            Ok(())
        })
    }

    fn list_tools<'a>(&'a self, ctx: &'a RequestContext) -> v_oar::mcp::BoxFuture<'a, Result<Vec<ToolDef>, RpcError>> {
        Box::pin(async move {
            self.tools_for_token(ctx.bearer_token.as_deref())
                .await
                .ok_or_else(|| RpcError::unauthorized(unknown_caller()))
        })
    }

    fn call_tool<'a>(&'a self, ctx: &'a RequestContext, name: &'a str, arguments: Value) -> v_oar::mcp::BoxFuture<'a, Result<ToolCallResult, RpcError>> {
        Box::pin(async move {
            let token = ctx.bearer_token.as_deref().unwrap_or("");
            let args_json = serde_json::to_string(&arguments).unwrap_or_else(|_| "{}".to_string());
            let mut result = if token.is_empty() && self.dispatch.is_external_tool(name) {
                self.dispatch
                    .call_external(self.home.as_deref(), name, &args_json, ctx.caller_hint.as_deref())
                    .await
            } else {
                let called = self.dispatch_tool_for_token(ctx.bearer_token.as_deref(), name, &args_json).await;
                let mcp_p = &crate::agent::profile::prompts::runtime_prompts().mcp;
                match called {
                    Ok(text) => ToolCallResult::text(text),
                    Err(why) if why == unknown_caller() || why.starts_with(mcp_p.failed_prefix.as_str()) => ToolCallResult::error(why),
                    Err(why) => ToolCallResult::error(mcp_p.failed_wrap.replace("{why}", &why)),
                }
            };
            if !token.is_empty() {
                scrub_tool_result(&mut result, &[token]);
            }
            Ok(result)
        })
    }

    fn list_resources<'a>(&'a self, ctx: &'a RequestContext) -> v_oar::mcp::BoxFuture<'a, Result<Vec<ResourceDef>, RpcError>> {
        Box::pin(async move {
            self.authorize_read(ctx).await?;
            let resources = self
                .dispatch
                .list_mcp_resources()
                .await
                .into_iter()
                .map(|r| ResourceDef {
                    uri: r.uri,
                    name: r.name,
                    description: r.description,
                    mime_type: Some(r.mime_type),
                })
                .collect();
            Ok(resources)
        })
    }

    fn list_resource_templates<'a>(&'a self, ctx: &'a RequestContext) -> v_oar::mcp::BoxFuture<'a, Result<Vec<ResourceTemplateDef>, RpcError>> {
        Box::pin(async move {
            self.authorize_read(ctx).await?;
            let templates = self
                .dispatch
                .list_mcp_resource_templates()
                .into_iter()
                .map(|t| ResourceTemplateDef {
                    uri_template: t.uri_template,
                    name: t.name,
                    description: t.description,
                    mime_type: Some(t.mime_type),
                })
                .collect();
            Ok(templates)
        })
    }

    fn read_resource<'a>(&'a self, ctx: &'a RequestContext, uri: &'a str) -> v_oar::mcp::BoxFuture<'a, Result<ResourceContent, RpcError>> {
        Box::pin(async move {
            let token = ctx.bearer_token.as_deref().unwrap_or("");
            let session = if token.is_empty() {
                None
            } else {
                let Some(me) = self.dispatch.session_for_token(token).await else {
                    return Err(RpcError::unauthorized(unknown_caller()));
                };
                Some(me)
            };
            let wire = self.dispatch.read_mcp_resource(session, uri).await.map_err(RpcError::resource_not_found)?;
            let mut content = ResourceContent::text(wire.uri, wire.mime_type, wire.text);
            if !token.is_empty() {
                scrub_resource_content(&mut content, &[token]);
            }
            Ok(content)
        })
    }
}

impl McpGateway for Mcp {
    fn message_json(&self, _token: &str, message_json: &str) -> Option<String> {
        let req: v_oar::mcp::RpcRequest = serde_json::from_str(message_json).ok()?;
        let id = req.id.filter(|id| !id.is_null())?;
        let resp = v_oar::mcp::RpcResponse::err(
            id,
            RpcError::new(error_code::INTERNAL_ERROR, "sync Mcp::message_json is unsupported; use Mcp::message_json_async"),
        );
        serde_json::to_string(&resp).ok()
    }

    fn message_json_async(self: Arc<Self>, token: String, message_json: String) -> BoxFuture<'static, Option<String>> {
        Box::pin(async move {
            let ctx = RequestContext {
                protocol_version: None,
                meta: Default::default(),
                bearer_token: (!token.is_empty()).then_some(token),
                caller_hint: None,
            };
            dispatch_json(self.as_ref(), &ctx, &message_json).await.ok().flatten()
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use v_oar::mcp::{EXT_SKILLS, HttpHeaders, PROTOCOL_STATELESS, dispatch_http, error_code};

    #[tokio::test]
    async fn server_mcp_exposes_discover_and_all_4_note_skills() {
        let dir = tempfile::tempdir().unwrap();
        let app = crate::app::create_app(crate::Config::for_test(dir.path())).await.unwrap();
        let mcp = app.test_internals().agent.mcp.clone();

        // SEP-2575 server/discover without initialize.
        let discover_req = r#"{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{}}"#;
        let reply = dispatch_http(mcp.as_ref(), &HttpHeaders::default(), None, discover_req).await;
        assert_eq!(reply.status, 200);
        assert_eq!(reply.headers.protocol_version, PROTOCOL_STATELESS);
        let body: Value = serde_json::from_str(reply.body.as_deref().unwrap()).unwrap();
        assert_eq!(body["result"]["stateless"], true);
        assert_eq!(body["result"]["capabilities"]["extensions"][EXT_SKILLS]["directoryRead"], true);

        // SEP-2640 skills/list exposes all 5 embedded note skills (`doc`, `base`, `canvas`, `media`, `widget`).
        let list_req = r#"{"jsonrpc":"2.0","id":2,"method":"skills/list","params":{}}"#;
        let list_reply = dispatch_http(mcp.as_ref(), &HttpHeaders::default(), None, list_req).await;
        let list_body: Value = serde_json::from_str(list_reply.body.as_deref().unwrap()).unwrap();
        let skills = list_body["result"]["skills"].as_array().unwrap();
        let note_skills: Vec<_> = skills
            .iter()
            .filter(|s| s["uri"].as_str().is_some_and(|u| u.starts_with("skill://note/")))
            .collect();
        assert_eq!(note_skills.len(), 5, "{skills:?}");
        for slug in ["doc", "base", "canvas", "media", "widget"] {
            let expected_uri = format!("skill://note/{slug}");
            assert!(skills.iter().any(|s| s["uri"] == expected_uri), "missing {expected_uri}");
        }

        // SEP-2640 skills/get + supporting file + resources/read on skill://.
        let get_req = r#"{"jsonrpc":"2.0","id":3,"method":"skills/get","params":{"uri":"skill://note/doc"}}"#;
        let get_reply = dispatch_http(mcp.as_ref(), &HttpHeaders::default(), None, get_req).await;
        let get_body: Value = serde_json::from_str(get_reply.body.as_deref().unwrap()).unwrap();
        assert_eq!(get_body["result"]["uri"], "skill://note/doc");
        assert!(get_body["result"]["content"].as_str().unwrap().contains("doc"));

        let read_ref = r#"{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"skill://note/doc/references/format.md"}}"#;
        let read_reply = dispatch_http(mcp.as_ref(), &HttpHeaders::default(), None, read_ref).await;
        let read_body: Value = serde_json::from_str(read_reply.body.as_deref().unwrap()).unwrap();
        assert_eq!(read_body["result"]["contents"][0]["uri"], "skill://note/doc/references/format.md");
        assert_eq!(read_body["result"]["contents"][0]["mimeType"], "text/markdown");
        assert!(!read_body["result"]["contents"][0]["text"].as_str().unwrap().is_empty());

        // SEP-2243 header mismatch returns -32020.
        let bad_headers = HttpHeaders {
            protocol_version: Some(PROTOCOL_STATELESS.into()),
            method: Some("tools/call".into()),
            name: None,
            caller_hint: None,
        };
        let mismatch = dispatch_http(mcp.as_ref(), &bad_headers, None, list_req).await;
        assert_eq!(mismatch.status, 400);
        let mismatch_body: Value = serde_json::from_str(mismatch.body.as_deref().unwrap()).unwrap();
        assert_eq!(mismatch_body["error"]["code"], error_code::HEADER_MISMATCH);
        app.close().await;
    }
}
