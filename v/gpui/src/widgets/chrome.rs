//! Shared native GPUI pane chrome: unified 34px header bar, document loading
//! skeleton, centered error card, and display path splitting.

use std::path::{Path, PathBuf};

use gpui::{AnyElement, Div, FontWeight, Hsla, IntoElement as _, ParentElement as _, SharedString, Styled as _, div, px};

use crate::components::ThemePalette;

/// Unified 34px native pane header bar shared by viewer, markdown, and detail panes.
pub fn pane_header(colors: &ThemePalette) -> Div {
    div()
        .h(px(34.0))
        .flex_none()
        .flex()
        .flex_row()
        .items_center()
        .justify_between()
        .gap(px(8.0))
        .px(px(12.0))
        .bg(colors.surface)
        .border_b_1()
        .border_color(colors.border)
}

/// Document loading skeleton matching the rich markdown reading column.
pub fn doc_skeleton(colors: &ThemePalette) -> AnyElement {
    div()
        .size_full()
        .flex()
        .flex_col()
        .items_center()
        .px(px(40.0))
        .py(px(32.0))
        .child(
            div()
                .w_full()
                .max_w(px(820.0))
                .flex()
                .flex_col()
                .gap(px(18.0))
                .child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(10.0))
                        .child(div().w(px(320.0)).h(px(26.0)).rounded(px(6.0)).bg(colors.hover))
                        .child(div().w_full().h(px(1.0)).bg(colors.border)),
                )
                .child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(10.0))
                        .child(div().w_full().h(px(13.0)).rounded(px(4.0)).bg(colors.surface))
                        .child(div().w(px(640.0)).max_w_full().h(px(13.0)).rounded(px(4.0)).bg(colors.surface))
                        .child(div().w(px(480.0)).max_w_full().h(px(13.0)).rounded(px(4.0)).bg(colors.hover)),
                )
                .child(div().w_full().h(px(160.0)).rounded(px(8.0)).bg(colors.surface))
                .child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(10.0))
                        .child(div().w(px(240.0)).h(px(18.0)).rounded(px(5.0)).bg(colors.hover))
                        .child(div().w_full().h(px(13.0)).rounded(px(4.0)).bg(colors.surface))
                        .child(div().w(px(540.0)).max_w_full().h(px(13.0)).rounded(px(4.0)).bg(colors.surface)),
                ),
        )
        .into_any_element()
}

/// Centered error card with danger accent border.
pub fn error_card(title: impl Into<SharedString>, detail: impl Into<SharedString>, colors: &ThemePalette) -> AnyElement {
    div()
        .size_full()
        .flex()
        .items_center()
        .justify_center()
        .p(px(24.0))
        .child(
            div()
                .max_w(px(460.0))
                .px(px(20.0))
                .py(px(16.0))
                .rounded(px(8.0))
                .border_1()
                .border_color(Hsla { a: 0.35, ..colors.danger })
                .bg(colors.removed_bg)
                .flex()
                .flex_col()
                .items_center()
                .gap(px(6.0))
                .child(
                    div()
                        .text_size(px(13.0))
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_color(colors.danger)
                        .child(title.into()),
                )
                .child(div().text_size(px(12.0)).text_color(colors.text).child(detail.into())),
        )
        .into_any_element()
}

/// Splits a filesystem path into `(file_name, compact_parent_dir)` with `~` home compaction.
pub fn split_display_path(path: &Path) -> (String, Option<String>) {
    let name = path
        .file_name()
        .map(|n| n.to_string_lossy().into_owned())
        .unwrap_or_else(|| path.to_string_lossy().into_owned());
    let home = std::env::var_os("HOME").map(PathBuf::from);
    let parent = path.parent().filter(|p| !p.as_os_str().is_empty()).map(|p| match &home {
        Some(h) if p == h => "~".to_string(),
        Some(h) => match p.strip_prefix(h) {
            Ok(rel) => format!("~/{}", rel.display()),
            Err(_) => p.to_string_lossy().into_owned(),
        },
        None => p.to_string_lossy().into_owned(),
    });
    (name, parent)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn split_display_path_separates_file_name_and_parent() {
        let (name, parent) = split_display_path(Path::new("/tmp/repo/docs/guide.md"));
        assert_eq!(name, "guide.md");
        assert_eq!(parent.as_deref(), Some("/tmp/repo/docs"));
    }
}
