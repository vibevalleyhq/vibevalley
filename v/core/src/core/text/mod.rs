//! UTF-16 code-unit safe text truncation, whitespace normalization, and optional string helpers.

mod utf16;

pub use utf16::{clip_utf16, collapse_whitespace, head, within};

/// Extension methods for optional string values (`Option<String>`, `Option<&str>`, `Option<&String>`, etc.).
pub trait OptionStrExt {
    /// Returns the trimmed string slice when present and non-empty after trimming.
    fn trimmed_non_empty(&self) -> Option<&str>;
}

impl<S: AsRef<str>> OptionStrExt for Option<S> {
    fn trimmed_non_empty(&self) -> Option<&str> {
        self.as_ref().map(AsRef::as_ref).map(str::trim).filter(|s| !s.is_empty())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn option_str_ext_trims_and_filters_empty() {
        let owned = Some("  hello  ".to_owned());
        assert_eq!(owned.trimmed_non_empty(), Some("hello"));
        assert_eq!(Some("   ".to_owned()).trimmed_non_empty(), None);
        assert_eq!(None::<String>.trimmed_non_empty(), None);

        let slice: Option<&str> = Some("\t world \n");
        assert_eq!(slice.trimmed_non_empty(), Some("world"));
        assert_eq!(Some("").trimmed_non_empty(), None);

        let borrowed_ref: Option<&String> = owned.as_ref();
        assert_eq!(borrowed_ref.trimmed_non_empty(), Some("hello"));
    }
}
