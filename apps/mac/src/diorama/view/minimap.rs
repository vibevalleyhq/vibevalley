use gpui::{AnyElement, Bounds, Context, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, Pixels, Styled as _, div, px};

use super::hud::{HudPalette, hud_surface};
use super::{DioramaView, SceneState};

/// Live interactive corner minimap for the grand `20.0 × 17.5` Jiangnan water-town island.
/// Clicking anywhere inside the map glides the camera smoothly to that world location.
#[allow(clippy::too_many_arguments)]
pub(super) fn render_minimap(
    palette: &HudPalette,
    bounds: Option<Bounds<Pixels>>,
    vw: f32,
    vh: f32,
    plots: Vec<(f32, f32, v_diorama::PlotStage)>,
    helpers: Vec<(f32, f32)>,
    cam_norm: (f32, f32),
    cx: &mut Context<DioramaView>,
) -> AnyElement {
    let map_w = 136.0_f32;
    let map_h = 104.0_f32;
    let pad = 5.0_f32;
    let inner_w = map_w - pad * 2.0;
    let inner_h = map_h - pad * 2.0;
    let origin_x = bounds.map_or(0.0, |b| f32::from(b.origin.x)) + vw - 14.0 - map_w + pad;
    let origin_y = bounds.map_or(0.0, |b| f32::from(b.origin.y)) + vh - 14.0 - map_h + pad;

    let grass_col = if palette.dark { gpui::rgb(0x2c4730) } else { gpui::rgb(0x6fa159) };
    let terrace_col = if palette.dark { gpui::rgb(0x3a543c) } else { gpui::rgb(0x88b36d) };
    let canal_col = if palette.dark { gpui::rgb(0x215268) } else { gpui::rgb(0x4b99ac) };
    let bridge_col = if palette.dark { gpui::rgb(0x8e8b82) } else { gpui::rgb(0xd8ccb4) };
    let roof_col = if palette.dark { gpui::rgb(0x52647e) } else { gpui::rgb(0x3a4b66) };
    let cam_border = if palette.dark { gpui::rgb(0xffe696) } else { gpui::rgb(0x2f2318) };

    let mut inner = div()
        .relative()
        .w(px(inner_w))
        .h(px(inner_h))
        .rounded(px(6.0))
        .overflow_hidden()
        .bg(grass_col)
        // North courtyard & east upper terraces
        .child(
            div()
                .absolute()
                .left(px(0.0))
                .top(px(0.0))
                .w(px(inner_w * 0.53))
                .h(px(inner_h * 0.36))
                .bg(terrace_col),
        )
        .child(
            div()
                .absolute()
                .left(px(inner_w * 0.67))
                .top(px(0.0))
                .w(px(inner_w * 0.33))
                .h(px(inner_h * 0.40))
                .bg(terrace_col),
        )
        // Central Jiangnan Grand Canal + twin arched stone bridges
        .child(
            div()
                .absolute()
                .left(px(inner_w * 0.53))
                .top(px(0.0))
                .w(px(inner_w * 0.14))
                .h(px(inner_h))
                .bg(canal_col),
        )
        .child(
            div()
                .absolute()
                .left(px(inner_w * 0.51))
                .top(px(inner_h * 0.27))
                .w(px(inner_w * 0.18))
                .h(px(5.0))
                .rounded(px(1.5))
                .bg(bridge_col),
        )
        .child(
            div()
                .absolute()
                .left(px(inner_w * 0.51))
                .top(px(inner_h * 0.68))
                .w(px(inner_w * 0.18))
                .h(px(5.0))
                .rounded(px(1.5))
                .bg(bridge_col),
        )
        // Miniature landmark silhouettes (Study, Library, Workshop, Guild, Warehouse, Pavilion)
        .child(
            div()
                .absolute()
                .left(px(inner_w * 0.06))
                .top(px(inner_h * 0.07))
                .w(px(18.0))
                .h(px(11.0))
                .rounded(px(2.0))
                .bg(roof_col),
        )
        .child(
            div()
                .absolute()
                .left(px(inner_w * 0.27))
                .top(px(inner_h * 0.08))
                .w(px(15.0))
                .h(px(10.0))
                .rounded(px(2.0))
                .bg(roof_col),
        )
        .child(
            div()
                .absolute()
                .left(px(inner_w * 0.71))
                .top(px(inner_h * 0.07))
                .w(px(17.0))
                .h(px(11.0))
                .rounded(px(2.0))
                .bg(roof_col),
        )
        .child(
            div()
                .absolute()
                .left(px(inner_w * 0.71))
                .top(px(inner_h * 0.27))
                .w(px(15.0))
                .h(px(10.0))
                .rounded(px(2.0))
                .bg(roof_col),
        )
        .child(
            div()
                .absolute()
                .left(px(inner_w * 0.84))
                .top(px(inner_h * 0.47))
                .w(px(12.0))
                .h(px(9.0))
                .rounded(px(2.0))
                .bg(roof_col),
        )
        .child(
            div()
                .absolute()
                .left(px(inner_w * 0.76))
                .top(px(inner_h * 0.77))
                .w(px(11.0))
                .h(px(10.0))
                .rounded(px(2.0))
                .bg(roof_col),
        );

    // Live plot status dots
    for (nx, ny, stage) in plots {
        let col = match stage {
            v_diorama::PlotStage::Reviewing => gpui::rgb(0xf4c446),
            v_diorama::PlotStage::Asking | v_diorama::PlotStage::Conflict | v_diorama::PlotStage::Failed => gpui::rgb(0xe85a4f),
            v_diorama::PlotStage::Empty | v_diorama::PlotStage::Weeds => gpui::rgb(0x8a6443),
            _ => gpui::rgb(0x9ee260),
        };
        inner = inner.child(
            div()
                .absolute()
                .left(px((nx * inner_w - 2.5).clamp(1.0, inner_w - 6.0)))
                .top(px((ny * inner_h - 2.5).clamp(1.0, inner_h - 6.0)))
                .w(px(5.0))
                .h(px(5.0))
                .rounded(px(1.5))
                .bg(col),
        );
    }

    // Live moving animal teammate dots
    for (hx, hy) in helpers {
        inner = inner.child(
            div()
                .absolute()
                .left(px((hx * inner_w - 2.5).clamp(1.0, inner_w - 6.0)))
                .top(px((hy * inner_h - 2.5).clamp(1.0, inner_h - 6.0)))
                .w(px(5.0))
                .h(px(5.0))
                .rounded_full()
                .bg(gpui::rgb(0xfff9e6))
                .border_1()
                .border_color(gpui::rgb(0x2f2318)),
        );
    }

    // Active camera viewport indicator box
    let cam_w = 34.0_f32;
    let cam_h = 24.0_f32;
    inner = inner.child(
        div()
            .absolute()
            .left(px((cam_norm.0 * inner_w - cam_w * 0.5).clamp(1.0, inner_w - cam_w - 1.0)))
            .top(px((cam_norm.1 * inner_h - cam_h * 0.5).clamp(1.0, inner_h - cam_h - 1.0)))
            .w(px(cam_w))
            .h(px(cam_h))
            .rounded(px(3.0))
            .border_1()
            .border_color(cam_border)
            .bg(gpui::rgba(0xfff4c822)),
    );

    hud_surface(palette, 10.0)
        .absolute()
        .right(px(14.0))
        .bottom(px(14.0))
        .w(px(map_w))
        .h(px(map_h))
        .p(px(pad))
        .cursor_pointer()
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .on_mouse_down(
            MouseButton::Left,
            cx.listener(move |v, e: &gpui::MouseDownEvent, _, cx| {
                cx.stop_propagation();
                let nu = ((f32::from(e.position.x) - origin_x) / inner_w).clamp(0.0, 1.0);
                let nv = ((f32::from(e.position.y) - origin_y) / inner_h).clamp(0.0, 1.0);
                if let SceneState::Ready(d) = &mut v.scene {
                    d.pan_to_minimap(nu, nv);
                    cx.notify();
                }
            }),
        )
        .child(inner)
        .into_any_element()
}
