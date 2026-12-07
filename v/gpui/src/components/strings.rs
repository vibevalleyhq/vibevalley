//! Process-wide i18n and locale hooks injected by the host application (`apps/mac`, etc.)
//! so `v-gpui` views stay 100% free of product i18n crates.

use std::sync::OnceLock;

type LocaleFn = fn() -> String;
type TranslateFn = fn(&str) -> String;

static LOCALE_FN: OnceLock<LocaleFn> = OnceLock::new();
static TRANSLATE_FN: OnceLock<TranslateFn> = OnceLock::new();

/// Installs host locale and translation resolvers once at startup.
pub fn install_i18n(locale: LocaleFn, translate: TranslateFn) {
    let _ = LOCALE_FN.set(locale);
    let _ = TRANSLATE_FN.set(translate);
}

/// Returns the active BCP-47 / short locale tag (defaults to `"en"`).
pub fn locale() -> String {
    LOCALE_FN.get().map_or_else(|| "en".to_owned(), |f| f())
}

/// Returns `true` when the active locale starts with `"en"`.
pub fn is_en() -> bool {
    locale().starts_with("en")
}

/// Resolves a translation key via the installed host resolver, falling back to `default_text`.
pub fn tr(key: &str, default_text: &str) -> String {
    if let Some(f) = TRANSLATE_FN.get() {
        let out = f(key);
        if !out.is_empty() && out != key {
            return out;
        }
    }
    default_text.to_owned()
}
