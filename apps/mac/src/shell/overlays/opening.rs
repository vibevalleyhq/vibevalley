//! Procedural pixel-art launch splash screen rendered directly via `v_pixel` + GPUI
//! (zero external `.webp` files on disk, matching the live 2:1 isometric pixel courtyard).

use std::collections::HashMap;
use std::sync::{Arc, OnceLock, Weak};
use std::time::Instant;

use gpui::{
    Context, FocusHandle, Focusable, InteractiveElement as _, IntoElement, ObjectFit, ParentElement as _, Render, RenderImage, Styled as _, StyledImage as _,
    Window, div, img, px, relative,
};
use smallvec::SmallVec;
use v_core::sync::Mutex;
use v_pixel::TimeOfDay;

/// Boot phases displayed while the embedded server and workbench initialize.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Phase {
    Starting,
    Ready,
    Failed,
}

impl Phase {
    pub fn words(self) -> &'static str {
        match self {
            Phase::Starting => "正在叫醒像素农庄…",
            Phase::Ready => "到了",
            Phase::Failed => "农庄没能开起来",
        }
    }
}

pub fn scene_of_hour(hour: u32) -> &'static str {
    match hour {
        5..=9 => "morning",
        10..=16 => "day",
        17..=19 => "dusk",
        _ => "night",
    }
}

fn time_of_day_for_variant(which: &str) -> TimeOfDay {
    match which {
        "morning" => TimeOfDay::Dawn,
        "day" => TimeOfDay::Noon,
        "dusk" => TimeOfDay::Dusk,
        _ => TimeOfDay::Night,
    }
}

fn local_hour() -> u32 {
    u32::try_from(jiff::ZonedDateTime::now().hour()).unwrap_or(12)
}

struct OpeningArt {
    image: Option<Arc<RenderImage>>,
}

type OpeningArtCache = HashMap<&'static str, Weak<OpeningArt>>;

fn opening_art_cache() -> &'static Mutex<OpeningArtCache> {
    static CACHE: OnceLock<Mutex<OpeningArtCache>> = OnceLock::new();
    CACHE.get_or_init(|| Mutex::new(HashMap::new()))
}

fn prune_dead_art_cache() {
    opening_art_cache().lock().retain(|_, weak| weak.strong_count() > 0);
}

fn render_pixel_opening_image(which: &str) -> Option<Arc<RenderImage>> {
    // 2× crisp nearest-neighbor upscale of the canonical 480×270 pixel courtyard (BGRA8 ready for GPUI).
    const W: u32 = 960;
    const H: u32 = 540;
    let bgra = v_pixel::render_opening_bgra(time_of_day_for_variant(which), W, H).ok()?;
    let buf = image::RgbaImage::from_raw(W, H, bgra)?;
    Some(Arc::new(RenderImage::new(SmallVec::from_elem(image::Frame::new(buf), 1))))
}

fn load_opening_art(which: &'static str) -> Arc<OpeningArt> {
    if let Some(art) = opening_art_cache().lock().get(&which).and_then(Weak::upgrade) {
        return art;
    }
    let image = render_pixel_opening_image(which);
    let art = Arc::new(OpeningArt { image });
    opening_art_cache().lock().insert(which, Arc::downgrade(&art));
    art
}

pub struct OpeningView {
    art: Option<Arc<OpeningArt>>,
    pub phase: Phase,
    pub progress: f32,
    shown: f32,
    last_tick: Instant,
    focus: FocusHandle,
}

impl Drop for OpeningView {
    fn drop(&mut self) {
        drop(self.art.take());
        prune_dead_art_cache();
    }
}

impl Focusable for OpeningView {
    fn focus_handle(&self, _: &gpui::App) -> FocusHandle {
        self.focus.clone()
    }
}

impl OpeningView {
    pub fn new(cx: &mut Context<Self>) -> Self {
        let which = scene_of_hour(local_hour());
        let task = cx.background_executor().spawn(async move { load_opening_art(which) });
        cx.spawn(async move |this, cx| {
            let art = task.await;
            let _ = this.update(cx, |view, cx| {
                view.art = Some(art);
                crate::platform::perf::mark_opening_art_ready();
                cx.notify();
            });
        })
        .detach();
        Self {
            art: None,
            phase: Phase::Starting,
            progress: 12.0,
            shown: 0.0,
            last_tick: Instant::now(),
            focus: cx.focus_handle(),
        }
    }

    pub fn set_phase(&mut self, phase: Phase, progress: f32) {
        self.phase = phase;
        self.progress = progress.clamp(0.0, 100.0);
    }

    /// Drops the splash backdrop from GPUI's Metal sprite atlas when the opening overlay closes.
    pub fn release_art(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if let Some(art) = self.art.take()
            && let Some(image) = art.image.clone()
        {
            cx.drop_image(image, Some(window));
        }
    }

    fn step(&mut self) -> bool {
        let now = Instant::now();
        let dt = now.duration_since(self.last_tick).as_secs_f32().clamp(0.0, 0.1);
        self.last_tick = now;
        let target = if self.phase == Phase::Ready { 100.0 } else { self.progress.clamp(0.0, 100.0) };
        let delta = target - self.shown;
        if delta.abs() < 0.25 {
            self.shown = target;
            false
        } else {
            self.shown += delta * (dt * 8.0).min(1.0);
            true
        }
    }
}

impl Render for OpeningView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let allow_animation = cx
            .try_global::<crate::platform::theme::Ui>()
            .is_none_or(|ui| ui.settings.effective_motion() != crate::platform::theme::MotionChoice::Off);
        if allow_animation && self.step() && window.is_window_active() {
            window.request_animation_frame();
        } else if !allow_animation {
            self.shown = if self.phase == Phase::Ready { 100.0 } else { self.progress.clamp(0.0, 100.0) };
        }

        let backdrop = self
            .art
            .as_ref()
            .and_then(|a| a.image.clone())
            .map(|image| img(image).size_full().object_fit(ObjectFit::Cover));

        let fill_color = if self.phase == Phase::Failed {
            gpui::rgb(0xd24c4a)
        } else {
            gpui::rgb(0x7cb458)
        };
        let fill_ratio = (self.shown / 100.0).clamp(0.0, 1.0);

        div()
            .id("opening-splash")
            .relative()
            .size_full()
            .overflow_hidden()
            .bg(gpui::rgb(0x111c34))
            .children(backdrop)
            .child(div().absolute().left_0().right_0().bottom_0().h(px(230.0)).bg(gpui::rgba(0x101828c0)))
            .child(
                div()
                    .absolute()
                    .left_0()
                    .right_0()
                    .bottom(px(52.0))
                    .flex()
                    .flex_col()
                    .items_center()
                    .gap(px(14.0))
                    .child(
                        div()
                            .text_size(px(34.0))
                            .font_weight(gpui::FontWeight::SEMIBOLD)
                            .text_color(gpui::rgb(0xf6f2e8))
                            .child("VibeValley"),
                    )
                    .child(
                        div()
                            .w(px(320.0))
                            .h(px(12.0))
                            .p(px(2.0))
                            .rounded(px(2.0))
                            .bg(gpui::rgba(0x181e2ce6))
                            .border_2()
                            .border_color(gpui::rgb(0x98acc6))
                            .child(div().h_full().w(relative(fill_ratio)).bg(fill_color)),
                    )
                    .child(div().text_size(px(12.5)).text_color(gpui::rgb(0xffe696)).child(self.phase.words())),
            )
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn scene_follows_the_hour() {
        assert_eq!(scene_of_hour(6), "morning");
        assert_eq!(scene_of_hour(12), "day");
        assert_eq!(scene_of_hour(18), "dusk");
        assert_eq!(scene_of_hour(22), "night");
        assert_eq!(scene_of_hour(3), "night");
        assert!(local_hour() < 24);
    }

    #[test]
    fn opening_art_cache_shares_while_open_and_evicts_on_close() {
        let first = load_opening_art("day");
        assert!(first.image.is_some(), "procedural pixel opening backdrop should render into RenderImage");
        let weak = Arc::downgrade(&first);
        {
            let second = load_opening_art("day");
            assert!(Arc::ptr_eq(&first, &second));
        }
        assert!(weak.upgrade().is_some(), "art remains live while splash handle is held");
        drop(first);
        prune_dead_art_cache();
        assert!(weak.upgrade().is_none(), "opening splash buffers must be freed once overlay closes");
    }
}
