use vibevalley_core::error::{LookIn, missing};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ApiError, BizCode};

use crate::runtime::RuntimeError;

pub(super) fn helper_ref(id: &str) -> ApiError {
    missing(t("server.helperRef", &[("id", id.into())]), LookIn::Session)
}

pub(crate) fn session_error(e: RuntimeError) -> ApiError {
    match e {
        RuntimeError::Api(e) => e,
        RuntimeError::Agent(err) => match err {
            v_oar::AgentError::UnknownRuntime(_) | v_oar::AgentError::NotAvailable(_) | v_oar::AgentError::Unsupported { .. } => {
                ApiError::new(BizCode::RuntimeRefused, err.to_string())
            }
            v_oar::AgentError::Rejected(_) | v_oar::AgentError::Io(_) | v_oar::AgentError::Protocol(_) => {
                ApiError::new(BizCode::SessionRefused, err.to_string())
            }
        },
        RuntimeError::Store(e) => ApiError::new(BizCode::InternalError, e.to_string()),
        other => ApiError::new(BizCode::SessionRefused, other.to_string()),
    }
}
