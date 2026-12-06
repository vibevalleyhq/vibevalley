//! Injectable UI string catalog for `v-component` views.
//!
//! Ships English defaults so `v-component` works standalone with zero product i18n dependencies.
//! Host applications (such as `vibevalley-rich`) install their locale resolver once at startup via
//! [`set_string_resolver`].

use std::sync::OnceLock;

/// Every user-visible string emitted by `v-component` views.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ComponentString<'a> {
    /// Line count badge in code block header (e.g. `"{n} lines"`).
    Lines(usize),
    /// Toggle button label to enable soft line wrapping.
    Wrap,
    /// Toggle button label to disable soft line wrapping.
    Unwrap,
    /// Copy button label.
    Copy,
    /// Copy confirmation feedback label.
    Copied,
    /// Expand folded code block button label.
    More,
    /// Collapse expanded code block button label.
    Less,
    /// Default accessible label for a diagram block.
    Diagram,
    /// Expand diagram modal button label.
    Expand,
    /// Diagram render error banner (`reason` describes the parse/layout failure).
    DiagramFailed(&'a str),
    /// Tooltip hint on interactive chart legend items.
    ChartLegendSolo,
    /// Default accessible label for an interactive SVG stage.
    SvgLabel,
}

impl ComponentString<'_> {
    /// Default English fallback used when no host resolver is installed.
    pub fn default_text(self) -> String {
        match self {
            Self::Lines(n) => format!("{n} lines"),
            Self::Wrap => "Wrap".to_owned(),
            Self::Unwrap => "Unwrap".to_owned(),
            Self::Copy => "Copy".to_owned(),
            Self::Copied => "Copied".to_owned(),
            Self::More => "More".to_owned(),
            Self::Less => "Less".to_owned(),
            Self::Diagram => "Diagram".to_owned(),
            Self::Expand => "Expand".to_owned(),
            Self::DiagramFailed(why) => format!("Diagram error: {why}"),
            Self::ChartLegendSolo => "Click to solo".to_owned(),
            Self::SvgLabel => "SVG".to_owned(),
        }
    }
}

/// Host-supplied translation callback for [`ComponentString`].
pub type StringResolver = fn(ComponentString<'_>) -> String;

static STRING_RESOLVER: OnceLock<StringResolver> = OnceLock::new();

/// Installs the process-wide string resolver for `v-component` views.
///
/// Subsequent calls are ignored once a resolver has been installed.
pub fn set_string_resolver(resolver: StringResolver) {
    let _ = STRING_RESOLVER.set(resolver);
}

/// Resolves a [`ComponentString`] using the installed host resolver or English fallback.
pub(crate) fn tr(key: ComponentString<'_>) -> String {
    match STRING_RESOLVER.get() {
        Some(resolver) => resolver(key),
        None => key.default_text(),
    }
}
