//! Shared API refusal helpers (`LookIn`, `missing`, `refused`, `internal`, `ApiResultExt`).

use vibevalley_i18n::{Params, t};
use vibevalley_protocol::{ApiError, BizCode, Next};

/// Hint listing where a missing resource can be inspected, and the `BizCode` a miss returns.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum LookIn {
    Issue,
    Session,
    Repo,
    Runtime,
    Agent,
    Skill,
    Template,
    Cron,
    Channel,
    Note,
    Library,
}

impl LookIn {
    fn parts(self) -> (&'static str, BizCode, Option<[&'static str; 2]>) {
        match self {
            LookIn::Issue => ("issue", BizCode::IssueNotFound, Some(["issue", "list"])),
            LookIn::Session => ("session", BizCode::SessionNotFound, Some(["session", "list"])),
            LookIn::Repo => ("repo", BizCode::RepoNotFound, Some(["repo", "list"])),
            LookIn::Runtime => ("runtime", BizCode::RuntimeNotFound, Some(["runtime", "list"])),
            LookIn::Agent => ("agent", BizCode::AgentNotFound, Some(["agent", "list"])),
            LookIn::Skill => ("skill", BizCode::AgentNotFound, None),
            LookIn::Template => ("template", BizCode::AgentNotFound, None),
            LookIn::Cron => ("cron", BizCode::CronNotFound, Some(["cron", "list"])),
            LookIn::Channel => ("channel", BizCode::ChannelNotFound, Some(["channel", "list"])),
            LookIn::Note => ("note", BizCode::NoteNotFound, Some(["note", "list"])),
            LookIn::Library => ("library", BizCode::LibraryNotFound, None),
        }
    }

    pub fn next(self) -> Next {
        let (key, _, run) = self.parts();
        let run = match self {
            LookIn::Library => Some(vec!["library".into(), "item".into(), "list".into()]),
            _ => run.map(|r| r.iter().map(|s| s.to_string()).collect()),
        };
        Next {
            say: t(&format!("server.lookIn.{key}"), &[]),
            run,
        }
    }
}

/// Refusal for a missing resource with its [`LookIn`] follow-up hint.
pub fn missing(what: impl Into<String>, look: LookIn) -> ApiError {
    ApiError::new(look.parts().1, what.into()).with_next(vec![look.next()])
}

pub fn refused(code: BizCode, text: impl Into<String>) -> ApiError {
    ApiError::new(code, text.into())
}

pub fn refused_t(code: BizCode, key: &str, params: Params) -> ApiError {
    ApiError::new(code, t(key, params))
}

pub fn internal(e: impl std::fmt::Display) -> ApiError {
    ApiError::new(BizCode::InternalError, e.to_string())
}

pub fn internal_ctx(ctx: &str, e: impl std::fmt::Display) -> ApiError {
    ApiError::new(BizCode::InternalError, format!("{ctx}: {e}"))
}

/// Extension methods for mapping `Result<T, E: Display>` into `Result<T, ApiError>`
/// without repeating `map_err(|e| ApiError::new(BizCode::InternalError, ...))`.
pub trait ApiResultExt<T> {
    fn map_internal(self) -> Result<T, ApiError>;
    fn internal_ctx(self, ctx: &str) -> Result<T, ApiError>;
    fn map_refused(self, code: BizCode) -> Result<T, ApiError>;
}

impl<T, E: std::fmt::Display> ApiResultExt<T> for Result<T, E> {
    fn map_internal(self) -> Result<T, ApiError> {
        self.map_err(internal)
    }

    fn internal_ctx(self, ctx: &str) -> Result<T, ApiError> {
        self.map_err(|e| internal_ctx(ctx, e))
    }

    fn map_refused(self, code: BizCode) -> Result<T, ApiError> {
        self.map_err(|e| ApiError::new(code, e.to_string()))
    }
}
