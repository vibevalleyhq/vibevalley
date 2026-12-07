pub use crate::core::tool::{
    ReplayPolicy, Tool, ToolContext, ToolError, ToolOutput, ToolUpdate, TypedTool, TypedToolAdapter, TypedToolOutput, typed_execute, typed_spec,
};

pub mod bash;
pub mod deep_search;
pub mod edit;
pub mod fetch;
pub mod find;
pub mod grep;
pub mod ls;
pub mod read;
pub mod search;
pub mod truncate;
pub mod workspace;
pub mod write;

#[cfg(test)]
mod tests;

pub use bash::Bash;
pub use deep_search::{DeepSearchArgs, DeepSearchDetails, DeepSearchSource, DeepSearchTool};
pub use edit::EditFile;
pub use fetch::{FetchedDocument, WebFetchArgs, WebFetchDetails, WebFetchTool, extract_readable_markdown};
pub use find::Find;
pub use grep::Grep;
pub use ls::Ls;
pub use read::ReadFile;
pub use search::{SearchProviderKind, SearchResolver, SearchResultItem, SearchSettings, WebSearchArgs, WebSearchDetails, WebSearchTool};
pub use workspace::Workspace;
pub use write::WriteFile;

/// read, write, edit, bash, grep, find and ls in one workspace.
pub fn coding_tools(ws: &Workspace) -> Vec<Box<dyn Tool>> {
    vec![
        Box::new(TypedToolAdapter(ReadFile(ws.clone()))),
        Box::new(TypedToolAdapter(WriteFile(ws.clone()))),
        Box::new(TypedToolAdapter(EditFile(ws.clone()))),
        Box::new(TypedToolAdapter(Bash(ws.clone()))),
        Box::new(TypedToolAdapter(Grep(ws.clone()))),
        Box::new(TypedToolAdapter(Find(ws.clone()))),
        Box::new(TypedToolAdapter(Ls(ws.clone()))),
    ]
}

/// read, grep, find and ls in one workspace.
pub fn read_only_tools(ws: &Workspace) -> Vec<Box<dyn Tool>> {
    vec![
        Box::new(TypedToolAdapter(ReadFile(ws.clone()))),
        Box::new(TypedToolAdapter(Grep(ws.clone()))),
        Box::new(TypedToolAdapter(Find(ws.clone()))),
        Box::new(TypedToolAdapter(Ls(ws.clone()))),
    ]
}

/// web_search, web_fetch, and deep_search sharing TTL caches.
pub fn web_tools(resolver: SearchResolver) -> Vec<Box<dyn Tool>> {
    let search = WebSearchTool::new(resolver);
    let fetch = WebFetchTool::new();
    let deep = DeepSearchTool::new(search.clone(), fetch.clone());
    vec![
        Box::new(TypedToolAdapter(search)),
        Box::new(TypedToolAdapter(fetch)),
        Box::new(TypedToolAdapter(deep)),
    ]
}
